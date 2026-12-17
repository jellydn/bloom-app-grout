package main

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const stubToken = "rmm_test_token"

// stubRomM answers the endpoints grout-cli uses with the shapes RomM returns,
// and refuses any authenticated call without the token the pair code yields.
type stubRomM struct {
	*httptest.Server
	romsQueries []string
	content     map[int][]byte
	version     string
	// pollAnswers are the device-token answers in order; "" means approved.
	pollAnswers []string
	pairings    []map[string]any

	coverRequests int

	// platforms replaces the default platform list when set.
	platforms string

	// syncOperations is the JSON list negotiate answers with.
	syncOperations string
	negotiations   []map[string]any
	uploads        []*http.Request
	uploadedFiles  []string
	saveContent    map[int][]byte
	confirms       []map[string]any
	completions    []map[string]any
}

func newStubRomM(t *testing.T) *stubRomM {
	s := &stubRomM{version: "5.0.0", content: map[int][]byte{
		1: []byte("pokemon-emerald-rom"),
		3: zipBytes(t, map[string][]byte{"Game (Disc 1).cue": []byte("cue1"), "Game.m3u": []byte("Game (Disc 1).cue\n")}),
	}}
	roms := map[int]map[string]any{
		1: {"id": 1, "platform_id": 10, "platform_slug": "gba", "name": "Pokemon Emerald", "fs_name": "Pokemon Emerald.gba", "fs_size_bytes": 19,
			// RomM's real shape: a timestamp with a space in the query.
			"path_cover_large": "/assets/romm/resources/roms/10/1/cover/big.png?ts=2026-12-12 12:26:20",
			"files":            []map[string]any{{"id": 100, "file_name": "Pokemon Emerald.gba", "file_size_bytes": 19}}},
		2: {"id": 2, "platform_id": 11, "platform_slug": "n64", "name": "Mario 64", "fs_name": "Mario 64.z64", "fs_size_bytes": 8 << 20,
			"files": []map[string]any{{"id": 200, "file_name": "Mario 64.z64"}}},
		3: {"id": 3, "platform_id": 12, "platform_slug": "psx", "name": "Game", "fs_name": "Game", "has_multiple_files": true,
			"files": []map[string]any{{"id": 300, "file_name": "Game (Disc 1).cue"}, {"id": 301, "file_name": "Game.m3u"}}},
	}

	mux := http.NewServeMux()
	authed := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+stubToken {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"detail":"Not authenticated"}`)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /api/heartbeat", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"SYSTEM":{"VERSION":%q}}`, s.version)
	})
	mux.HandleFunc("POST /api/auth/device/init", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.pairings = append(s.pairings, body)
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"device_code":"dev-secret","user_code":"K7QX2M9P","verification_path":"/pair/device",
			"verification_path_complete":"/pair/device?user_code=K7QX2M9P","expires_in":600,"interval":5}`)
	})
	mux.HandleFunc("POST /api/auth/device/token", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			DeviceCode string `json:"device_code"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		answer := "expired_token"
		if body.DeviceCode == "dev-secret" && len(s.pollAnswers) > 0 {
			answer, s.pollAnswers = s.pollAnswers[0], s.pollAnswers[1:]
		}
		if answer != "" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprintf(w, `{"detail":%q}`, answer)
			return
		}
		fmt.Fprintf(w, `{"id":1,"access_token":%q,"device_id":"d1","scopes":["roms.read"]}`, stubToken)
	})
	mux.HandleFunc("GET /api/firmware", authed(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("platform_id") {
		case "14":
			fmt.Fprint(w, `[
				{"id":41,"platform_id":14,"file_name":"neocd_f.rom","file_size_bytes":3},
				{"id":42,"platform_id":14,"file_name":"neocd_z.rom","file_size_bytes":3},
				{"id":43,"platform_id":14,"file_name":"lost.rom","file_size_bytes":3,"missing_from_fs":true}
			]`)
		case "10":
			fmt.Fprint(w, `[{"id":51,"platform_id":10,"file_name":"../../escape.bin","file_size_bytes":1}]`)
		default:
			fmt.Fprint(w, `[]`)
		}
	}))
	mux.HandleFunc("GET /api/firmware/{id}/content/{name}", authed(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "new"+r.PathValue("id")[1:])
	}))
	mux.HandleFunc("POST /api/client-tokens/exchange", func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Code string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Code != "ABCD-1234" {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"detail":"Invalid or expired code"}`)
			return
		}
		fmt.Fprintf(w, `{"raw_token":%q,"name":"grout","scopes":["roms.read"]}`, stubToken)
	})
	mux.HandleFunc("GET /api/users/me", authed(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"username":"dung"}`)
	}))
	mux.HandleFunc("GET /api/platforms", authed(func(w http.ResponseWriter, r *http.Request) {
		if s.platforms != "" {
			fmt.Fprint(w, s.platforms)
			return
		}
		fmt.Fprint(w, `[
			{"id":10,"slug":"gba","name":"Game Boy Advance","rom_count":1,"firmware_count":1},
			{"id":11,"slug":"n64","name":"Nintendo 64","rom_count":1,"firmware_count":2},
			{"id":12,"slug":"psx","name":"PlayStation","custom_name":"PS1","rom_count":1},
			{"id":13,"slug":"gb","name":"Game Boy","rom_count":0},
			{"id":14,"slug":"neo-geo-cd","name":"Neo Geo CD","rom_count":0,"firmware_count":3}
		]`)
	}))
	mux.HandleFunc("GET /api/roms", authed(func(w http.ResponseWriter, r *http.Request) {
		s.romsQueries = append(s.romsQueries, r.URL.RawQuery)
		// List items carry no files, like RomM's SimpleRomSchema.
		items := []map[string]any{}
		for _, id := range []int{1, 2, 3} {
			item := map[string]any{}
			for k, v := range roms[id] {
				if k != "files" {
					item[k] = v
				}
			}
			items = append(items, item)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "total": 120, "limit": 50, "offset": 0})
	}))
	mux.HandleFunc("GET /api/roms/{id}", authed(func(w http.ResponseWriter, r *http.Request) {
		var id int
		fmt.Sscan(r.PathValue("id"), &id)
		rom, ok := roms[id]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(rom)
	}))
	mux.HandleFunc("GET /api/roms/{id}/content/{name}", authed(func(w http.ResponseWriter, r *http.Request) {
		var id int
		fmt.Sscan(r.PathValue("id"), &id)
		w.Header().Set("Content-Length", fmt.Sprint(len(s.content[id])))
		w.Write(s.content[id])
	}))
	mux.HandleFunc("POST /api/sync/negotiate", authed(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.negotiations = append(s.negotiations, body)
		fmt.Fprintf(w, `{"session_id":77,"operations":%s}`, cmp.Or(s.syncOperations, "[]"))
	}))
	mux.HandleFunc("POST /api/saves", authed(func(w http.ResponseWriter, r *http.Request) {
		file, _, err := r.FormFile("saveFile")
		if err != nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			return
		}
		data, _ := io.ReadAll(file)
		s.uploads = append(s.uploads, r)
		s.uploadedFiles = append(s.uploadedFiles, string(data))
		fmt.Fprint(w, `{"id":500}`)
	}))
	mux.HandleFunc("GET /api/saves/{id}/content", authed(func(w http.ResponseWriter, r *http.Request) {
		var id int
		fmt.Sscan(r.PathValue("id"), &id)
		if r.URL.Query().Get("optimistic") != "false" || r.URL.Query().Get("device_id") != "d1" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Write(s.saveContent[id])
	}))
	mux.HandleFunc("POST /api/saves/{id}/downloaded", authed(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		body["save_id"] = r.PathValue("id")
		s.confirms = append(s.confirms, body)
		fmt.Fprint(w, `{}`)
	}))
	mux.HandleFunc("POST /api/sync/sessions/{id}/complete", authed(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		body["session"] = r.PathValue("id")
		s.completions = append(s.completions, body)
		fmt.Fprint(w, `{"session":{}}`)
	}))
	// Covers need no sign-in on RomM.
	mux.HandleFunc("GET /assets/romm/resources/roms/10/1/cover/big.png", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ts") != "2026-12-12 12:26:20" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		s.coverRequests++
		// A wide JPEG, larger than a handheld needs, like a real cover.
		var buf bytes.Buffer
		_ = jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1000, 400)), nil)
		w.Write(buf.Bytes())
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func zipBytes(t *testing.T, files map[string][]byte) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range files {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		f.Write(data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// newCard lays out a card the way Bloom ships it: GBA and PSX folders, no N64.
func newCard(t *testing.T) (romsPath string) {
	root := t.TempDir()
	romsPath = filepath.Join(root, "roms")
	for _, dir := range []string{"Game Boy Advance (GBA)", "PlayStation (PSX)", "Game Boy (GB)", "Neo Geo CD (NEOGEOCD)"} {
		if err := os.MkdirAll(filepath.Join(romsPath, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CONFIG_PATH", filepath.Join(root, "config"))
	t.Setenv("ROMS_PATH", romsPath)
	t.Setenv("BIOS_PATH", filepath.Join(root, "bios"))
	t.Setenv("PLATFORM", "brick")
	t.Setenv("GROUT_CONFIG", "")
	return romsPath
}

func cli(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	err := run(context.Background(), args, &out)
	return out.String(), err
}

func signIn(t *testing.T, server *stubRomM) {
	t.Helper()
	// A bare host:port and stray spaces, as typed on a handheld, must work.
	out, err := cli(t, "login", strings.TrimPrefix(server.URL, "http://")+"/", " ABCD-1234 ")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	if out != "dung\n" {
		t.Fatalf("login printed %q, want the username", out)
	}
}

func TestCommandsNeedSignInFirst(t *testing.T) {
	newCard(t)
	_, err := cli(t, "platforms")
	if err != errNeedLogin {
		t.Fatalf("got %v, want errNeedLogin", err)
	}
}

func TestLoginRejectsWrongCode(t *testing.T) {
	server := newStubRomM(t)
	newCard(t)
	_, err := cli(t, "login", server.URL, "WRONG")
	if err == nil || !strings.Contains(err.Error(), "wrong or has expired") {
		t.Fatalf("got %v, want a wrong-code error", err)
	}
	if _, err := cli(t, "status"); err != errNeedLogin {
		t.Fatalf("a failed login must not save a sign-in, got %v", err)
	}
}

func TestPlatformsListsOnlyWhatBloomCanPlay(t *testing.T) {
	server := newStubRomM(t)
	newCard(t)
	signIn(t, server)

	out, err := cli(t, "platforms")
	if err != nil {
		t.Fatal(err)
	}
	// N64 has no Bloom folder; Game Boy has a folder but no games.
	want := "10\tGame Boy Advance (1)\n12\tPS1 (1)\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func TestRomsSearchSendsQueryAndLabelsResults(t *testing.T) {
	server := newStubRomM(t)
	romsPath := newCard(t)
	signIn(t, server)
	os.WriteFile(filepath.Join(romsPath, "Game Boy Advance (GBA)", "Pokemon Emerald.gba"), []byte("x"), 0o644)

	out, err := cli(t, "roms", "--search", "poke mon", "--offset", "50")
	if err != nil {
		t.Fatal(err)
	}
	query := server.romsQueries[len(server.romsQueries)-1]
	for _, part := range []string{"search_term=poke+mon", "offset=50", "limit=50", "order_by=name"} {
		if !strings.Contains(query, part) {
			t.Errorf("query %q is missing %q", query, part)
		}
	}
	if strings.Contains(query, "platform_ids") {
		t.Errorf("a search across platforms must not filter by platform: %q", query)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	want := []string{
		"120",
		"1\t* [GBA] Pokemon Emerald - 1 KB",
		"2\tMario 64 - 8.0 MB",
		"3\t[PSX] Game - 0 KB",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestDownloadSingleFileReportsProgressAndLandsInBloomFolder(t *testing.T) {
	server := newStubRomM(t)
	romsPath := newCard(t)
	signIn(t, server)

	out, err := cli(t, "download", "1")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(out)
	if lines[0] != "0" || lines[len(lines)-1] != "100" {
		t.Fatalf("progress must run 0 to 100, got %q", out)
	}
	got, err := os.ReadFile(filepath.Join(romsPath, "Game Boy Advance (GBA)", "Pokemon Emerald.gba"))
	if err != nil || string(got) != "pokemon-emerald-rom" {
		t.Fatalf("rom not installed: %q, %v", got, err)
	}
	leftovers, _ := filepath.Glob(filepath.Join(romsPath, "*", ".grout-*"))
	if len(leftovers) != 0 {
		t.Fatalf("temporary files left behind: %v", leftovers)
	}
}

func TestDownloadMultiFileUnpacksIntoGameFolder(t *testing.T) {
	server := newStubRomM(t)
	romsPath := newCard(t)
	signIn(t, server)

	if _, err := cli(t, "download", "3"); err != nil {
		t.Fatal(err)
	}
	m3u, err := os.ReadFile(filepath.Join(romsPath, "PlayStation (PSX)", "Game", "Game.m3u"))
	if err != nil || string(m3u) != "Game (Disc 1).cue\n" {
		t.Fatalf("multi-file game not unpacked: %q, %v", m3u, err)
	}
}

func TestDownloadRefusesPlatformWithoutBloomFolder(t *testing.T) {
	server := newStubRomM(t)
	newCard(t)
	signIn(t, server)

	_, err := cli(t, "download", "2")
	if err == nil || !strings.Contains(err.Error(), "no folder for n64") {
		t.Fatalf("got %v, want a missing-folder error", err)
	}
}

func TestRevokedTokenIsReportedAsUnauthorized(t *testing.T) {
	server := newStubRomM(t)
	newCard(t)
	signIn(t, server)
	cfgPath := filepath.Join(os.Getenv("CONFIG_PATH"), "Grout", "config.json")
	data, _ := os.ReadFile(cfgPath)
	os.WriteFile(cfgPath, bytes.ReplaceAll(data, []byte(stubToken), []byte("revoked")), 0o644)

	_, err := cli(t, "platforms")
	if err == nil || !strings.Contains(err.Error(), "sign in again") {
		t.Fatalf("got %v, want an unauthorized error", err)
	}
}

// instantPolls makes pairing polls run without waiting and records the
// intervals the client asked for.
func instantPolls(t *testing.T) *[]time.Duration {
	var waits []time.Duration
	original := pollWait
	pollWait = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		return nil
	}
	t.Cleanup(func() { pollWait = original })
	return &waits
}

func TestPairShowsQRWaitsForApprovalAndSignsIn(t *testing.T) {
	server := newStubRomM(t)
	newCard(t)
	waits := instantPolls(t)
	server.pollAnswers = []string{"authorization_pending", "slow_down", "authorization_pending", ""}
	qrPath := filepath.Join(t.TempDir(), "qr.png")

	out, err := cli(t, "pair", strings.TrimPrefix(server.URL, "http://"), qrPath)
	if err != nil {
		t.Fatalf("pair: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	wantFirst := "K7QX2M9P\t" + server.URL + "/pair/device?user_code=K7QX2M9P"
	if len(lines) != 2 || lines[0] != wantFirst || lines[1] != "dung" {
		t.Fatalf("got %q, want the code and link, then the username", out)
	}
	// The QR must hold the approval link, and be big enough to scan.
	img, err := png.Decode(mustOpen(t, qrPath))
	if err != nil {
		t.Fatalf("QR is not a PNG: %v", err)
	}
	// Bloom draws a 1-bit grayscale PNG as a blank box; its own icons are
	// 8-bit RGBA. The IHDR chunk holds bit depth and color type at bytes 24-25.
	raw, _ := os.ReadFile(qrPath)
	if len(raw) < 26 || raw[24] != 8 || raw[25] != 6 {
		t.Errorf("QR is not an 8-bit RGBA PNG like Bloom's icons")
	}
	// A 4:3 picture fills Bloom's screen; its corners stay see-through, so
	// the title and button hints Bloom draws there are not covered.
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if d := w*3 - h*4; d < -3 || d > 3 {
		t.Errorf("QR picture is %dx%d, want 4:3", w, h)
	}
	if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
		t.Error("QR picture corner is not transparent")
	}
	// The modules must be drawn large, about 400 px and most of the height,
	// not small in one corner.
	darkMinX, darkMaxX := w, 0
	for y := range h {
		for x := range w {
			if r, _, _, a := img.At(x, y).RGBA(); a > 0x8000 && r < 0x8000 {
				darkMinX, darkMaxX = min(darkMinX, x), max(darkMaxX, x)
			}
		}
	}
	if span := darkMaxX - darkMinX; span < h/2 || span > h*3/4 {
		t.Errorf("QR modules span %d px of a %d px tall picture", span, h)
	}
	// The server's interval is kept until slow_down lengthens every wait after it.
	wantWaits := []time.Duration{5 * time.Second, 5 * time.Second, 10 * time.Second, 10 * time.Second}
	if fmt.Sprint(*waits) != fmt.Sprint(wantWaits) {
		t.Errorf("waited %v, want %v", *waits, wantWaits)
	}
	req := server.pairings[0]
	if req["name"] != "Bloom (brick)" || fmt.Sprint(req["requested_scopes"]) != "[me.read platforms.read roms.read firmware.read assets.read assets.write devices.read devices.write]" {
		t.Errorf("pairing request was %v", req)
	}
	if status, err := cli(t, "status"); err != nil || status != "dung\t"+server.URL+"\n" {
		t.Fatalf("status after pairing: %q, %v", status, err)
	}

	// Pairing again must present the same device, so RomM updates its entry.
	server.pollAnswers = []string{""}
	if _, err := cli(t, "pair", server.URL, qrPath); err != nil {
		t.Fatal(err)
	}
	if server.pairings[0]["client_device_identifier"] != server.pairings[1]["client_device_identifier"] {
		t.Errorf("device id changed between pairings: %v", server.pairings)
	}
}

func TestPairDeclinedSavesNoSignIn(t *testing.T) {
	server := newStubRomM(t)
	newCard(t)
	instantPolls(t)
	server.pollAnswers = []string{"authorization_pending", "access_denied"}

	_, err := cli(t, "pair", server.URL, filepath.Join(t.TempDir(), "qr.png"))
	if err == nil || !strings.Contains(err.Error(), "declined") {
		t.Fatalf("got %v, want a declined error", err)
	}
	if _, err := cli(t, "status"); err != errNeedLogin {
		t.Fatalf("a declined pairing must not sign in, got %v", err)
	}
}

func TestPairOnOldServerAsksForACode(t *testing.T) {
	server := newStubRomM(t)
	newCard(t)
	server.version = "4.4.1"

	_, err := cli(t, "pair", server.URL, filepath.Join(t.TempDir(), "qr.png"))
	if err != errNoDevicePairing {
		t.Fatalf("got %v, want errNoDevicePairing", err)
	}
	if len(server.pairings) != 0 {
		t.Fatal("must not start a pairing the server cannot do")
	}
}

func TestBiosPlatformsListOnlyPlayableOnesWithFiles(t *testing.T) {
	server := newStubRomM(t)
	newCard(t)
	signIn(t, server)

	out, err := cli(t, "platforms", "--bios")
	if err != nil {
		t.Fatal(err)
	}
	// N64 has files but no Bloom folder; PS1 has a folder but no files.
	want := "10\tGame Boy Advance (1 files)\n14\tNeo Geo CD (3 files)\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
}

func TestBiosDownloadFetchesOnlyMissingFilesIntoBloomSubfolder(t *testing.T) {
	server := newStubRomM(t)
	newCard(t)
	signIn(t, server)
	neocd := filepath.Join(os.Getenv("BIOS_PATH"), "neocd")
	os.MkdirAll(neocd, 0o755)
	os.WriteFile(filepath.Join(neocd, "neocd_f.rom"), []byte("old"), 0o644)

	out, err := cli(t, "bios", "14")
	if err != nil {
		t.Fatal(err)
	}
	// The file RomM lost from its disk is not offered.
	if want := "41\t* neocd_f.rom - 1 KB\n42\tneocd_z.rom - 1 KB\n"; out != want {
		t.Fatalf("got %q, want %q", out, want)
	}

	out, err = cli(t, "bios-download", "14")
	if err != nil {
		t.Fatal(err)
	}
	if fields := strings.Fields(out); fields[0] != "0" || fields[len(fields)-1] != "100" {
		t.Fatalf("progress must run 0 to 100, got %q", out)
	}
	if got, _ := os.ReadFile(filepath.Join(neocd, "neocd_z.rom")); string(got) != "new2" {
		t.Errorf("missing file not fetched: %q", got)
	}
	if got, _ := os.ReadFile(filepath.Join(neocd, "neocd_f.rom")); string(got) != "old" {
		t.Errorf("a file already on the card was replaced: %q", got)
	}

	// Naming one file replaces it even when it is there.
	if _, err := cli(t, "bios-download", "14", "41"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(neocd, "neocd_f.rom")); string(got) != "new1" {
		t.Errorf("named file not replaced: %q", got)
	}
}

func TestBiosDownloadRefusesPathInFileName(t *testing.T) {
	server := newStubRomM(t)
	newCard(t)
	signIn(t, server)

	_, err := cli(t, "bios-download", "10")
	if err == nil || !strings.Contains(err.Error(), "unsafe name") {
		t.Fatalf("got %v, want the unsafe name refused", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(os.Getenv("BIOS_PATH")), "escape.bin")); err == nil {
		t.Fatal("a BIOS file escaped the bios folder")
	}
}

func mustOpen(t *testing.T, path string) *os.File {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestMappingAPlatformMakesItsGamesDownloadable(t *testing.T) {
	server := newStubRomM(t)
	romsPath := newCard(t)
	signIn(t, server)

	out, err := cli(t, "mappings")
	if err != nil {
		t.Fatal(err)
	}
	// Every platform with games, including N64, which browsing hides.
	want := "gba\tGame Boy Advance: GBA\nn64\tNintendo 64: no folder\npsx\tPS1: PSX\n"
	if out != want {
		t.Fatalf("got %q, want %q", out, want)
	}
	folders, _ := cli(t, "folders")
	if !strings.Contains(folders, "Game Boy Advance (GBA)\n") {
		t.Fatalf("folders: %q", folders)
	}

	if _, err := cli(t, "map", "n64", "Downloads"); err == nil {
		t.Fatal("mapping to a folder Bloom does not have must fail")
	}
	if _, err := cli(t, "map", "n64", "PlayStation (PSX)"); err != nil {
		t.Fatal(err)
	}
	if _, err := cli(t, "map", "psx", "skip"); err != nil {
		t.Fatal(err)
	}
	out, _ = cli(t, "mappings")
	want = "gba\tGame Boy Advance: GBA\nn64\tNintendo 64: PSX (mapped)\npsx\tPS1: not downloaded\n"
	if out != want {
		t.Fatalf("after mapping got %q, want %q", out, want)
	}

	// N64 now browses and downloads into its folder; PS1 is gone from browsing.
	out, _ = cli(t, "platforms")
	if out != "10\tGame Boy Advance (1)\n11\tNintendo 64 (1)\n" {
		t.Fatalf("platforms after mapping: %q", out)
	}
	if _, err := cli(t, "download", "2"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(romsPath, "PlayStation (PSX)", "Mario 64.z64")); err != nil {
		t.Fatalf("game not in the mapped folder: %v", err)
	}
	if _, err := cli(t, "download", "3"); err == nil {
		t.Fatal("a skipped platform must not download")
	}

	// Automatic puts it back, and a re-sign-in keeps the card's mappings.
	if _, err := cli(t, "map", "psx", "auto"); err != nil {
		t.Fatal(err)
	}
	signIn(t, server)
	out, _ = cli(t, "mappings")
	if !strings.Contains(out, "psx\tPS1: PSX\n") || !strings.Contains(out, "n64\tNintendo 64: PSX (mapped)\n") {
		t.Fatalf("mappings after re-sign-in: %q", out)
	}
}

// pairIn signs in by QR pairing, the only sign-in that gives a device id.
func pairIn(t *testing.T, server *stubRomM) {
	t.Helper()
	instantPolls(t)
	server.pollAnswers = []string{""}
	if _, err := cli(t, "pair", server.URL, filepath.Join(t.TempDir(), "qr.png")); err != nil {
		t.Fatalf("pair: %v", err)
	}
}

// newSaveCard adds what save sync reads to a card: the saves folder, and the
// core Bloom runs a system on, named as Bloom recorded it once it ran.
func newSaveCard(t *testing.T) (romsPath, savesPath string) {
	romsPath = newCard(t)
	root := filepath.Dir(romsPath)
	savesPath = filepath.Join(root, "saves")
	t.Setenv("SDCARD_PATH", root)
	t.Setenv("SAVES_PATH", savesPath)
	writeFile(t, filepath.Join(root, "_system", "emus", "PSX.cfg"), "# PSX\ncore=pcsx_rearmed\ncores=pcsx_rearmed\n")
	writeFile(t, filepath.Join(root, "config", "core_names.txt"), "gpsp=gpSP\npcsx_rearmed=PCSX-ReARMed\n")
	writeFile(t, filepath.Join(romsPath, "Game Boy Advance (GBA)", "Pokemon Emerald.gba"), "rom")
	writeFile(t, filepath.Join(romsPath, "PlayStation (PSX)", "Game", "Game.m3u"), "Game (Disc 1).cue\n")
	return romsPath, savesPath
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func md5Hex(data string) string {
	sum := md5.Sum([]byte(data))
	return hex.EncodeToString(sum[:])
}

func TestSyncSendsCardSavesAndWritesServerSavesWhereBloomReadsThem(t *testing.T) {
	server := newStubRomM(t)
	_, savesPath := newSaveCard(t)
	pairIn(t, server)
	writeFile(t, filepath.Join(savesPath, "gpSP", "Pokemon Emerald.srm"), "emerald-save")
	writeFile(t, filepath.Join(savesPath, "gpSP", "Homebrew.srm"), "not a RomM game")
	server.saveContent = map[int][]byte{9: []byte("psx-save-from-phone")}
	server.syncOperations = `[
		{"action":"upload","rom_id":1,"file_name":"Pokemon Emerald.srm","slot":"autosave"},
		{"action":"download","rom_id":3,"save_id":9,"file_name":"Game [2026-12-01].srm","slot":"autosave"},
		{"action":"conflict","rom_id":2,"save_id":8,"file_name":"Mario 64.srm"}
	]`
	summary := filepath.Join(t.TempDir(), "summary")

	out, err := cli(t, "sync", "--summary", summary)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if !strings.HasSuffix(out, "100\n") {
		t.Errorf("sync printed %q, want percentages ending at 100", out)
	}

	// Only the save of a game RomM knows is sent, named by the core folder.
	n := server.negotiations[0]
	saves, _ := n["saves"].([]any)
	if n["device_id"] != "d1" || len(saves) != 1 {
		t.Fatalf("negotiated %v, want this device and one save", n)
	}
	save := saves[0].(map[string]any)
	if save["rom_id"] != 1.0 || save["slot"] != "autosave" || save["emulator"] != "gpSP" ||
		save["content_hash"] != md5Hex("emerald-save") || save["file_size_bytes"] != 12.0 {
		t.Errorf("sent save %v", save)
	}
	if fmt.Sprint(n["rom_ids"]) != "[1 3]" && fmt.Sprint(n["rom_ids"]) != "[3 1]" {
		t.Errorf("scoped to %v, want the two games on the card", n["rom_ids"])
	}

	if len(server.uploads) != 1 || server.uploadedFiles[0] != "emerald-save" {
		t.Fatalf("uploaded %q", server.uploadedFiles)
	}
	q := server.uploads[0].URL.Query()
	if q.Get("rom_id") != "1" || q.Get("slot") != "autosave" || q.Get("device_id") != "d1" || q.Get("session_id") != "77" {
		t.Errorf("upload query %v", q)
	}

	// PSX never saved here, so its save goes in the folder of the core Bloom
	// runs it on, named after the game's folder.
	got, err := os.ReadFile(filepath.Join(savesPath, "PCSX-ReARMed", "Game.srm"))
	if err != nil || string(got) != "psx-save-from-phone" {
		t.Fatalf("downloaded save: %q, %v", got, err)
	}
	if len(server.confirms) != 1 || server.confirms[0]["save_id"] != "9" || server.confirms[0]["content_hash"] != md5Hex("psx-save-from-phone") {
		t.Errorf("confirmed %v", server.confirms)
	}

	if len(server.completions) != 1 || server.completions[0]["session"] != "77" ||
		server.completions[0]["operations_completed"] != 2.0 || server.completions[0]["operations_failed"] != 0.0 {
		t.Errorf("completed %v", server.completions)
	}
	text, _ := os.ReadFile(summary)
	want := "Sent 1, received 1.\n1 changed on two devices. Pick one in RomM.\n"
	if string(text) != want {
		t.Errorf("summary %q, want %q", text, want)
	}
}

func TestSyncBacksUpASaveBeforeReplacingIt(t *testing.T) {
	server := newStubRomM(t)
	_, savesPath := newSaveCard(t)
	pairIn(t, server)
	local := filepath.Join(savesPath, "gpSP", "Pokemon Emerald.srm")
	writeFile(t, local, "old-save")
	server.saveContent = map[int][]byte{4: []byte("newer-save")}
	server.syncOperations = `[{"action":"download","rom_id":1,"save_id":4,"file_name":"x.srm"}]`

	if _, err := cli(t, "sync"); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got, _ := os.ReadFile(local); string(got) != "newer-save" {
		t.Errorf("save is %q, want the server's", got)
	}
	backups, _ := filepath.Glob(filepath.Join(savesPath, "gpSP", ".backup", `Pokemon Emerald \[*\].srm`))
	if len(backups) != 1 {
		t.Fatalf("backups: %v", backups)
	}
	if got, _ := os.ReadFile(backups[0]); string(got) != "old-save" {
		t.Errorf("backup holds %q, want the old save", got)
	}
}

func TestSyncNeedsAPairedDevice(t *testing.T) {
	server := newStubRomM(t)
	newSaveCard(t)
	signIn(t, server) // a pairing code gives a token without a device
	if _, err := cli(t, "sync"); err != errNeedPairing {
		t.Fatalf("got %v, want errNeedPairing", err)
	}
	if len(server.negotiations) != 0 {
		t.Error("sync must not start without a device")
	}
}

// RomM 5.5 gives FBNeo and MAME sets the same slug, "arcade", and the same
// name; only fs_slug tells them apart. This is a real server's answer.
func TestPlatformsSharingASlugKeepTheirOwnFoldersAndNames(t *testing.T) {
	server := newStubRomM(t)
	romsPath := newCard(t)
	for _, dir := range []string{"Arcade (ARCADE)", "FinalBurn Neo (FBN)"} {
		if err := os.MkdirAll(filepath.Join(romsPath, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	server.platforms = `[
		{"id":2,"slug":"arcade","fs_slug":"fbneo","name":"Arcade","custom_name":"","rom_count":9,"firmware_count":12},
		{"id":6,"slug":"arcade","fs_slug":"mame","name":"Arcade","custom_name":"","rom_count":117,"firmware_count":4},
		{"id":10,"slug":"neogeoaes","fs_slug":"neogeo","name":"Neo Geo AES","rom_count":93}
	]`
	signIn(t, server)

	out, err := cli(t, "platforms")
	if err != nil {
		t.Fatal(err)
	}
	if want := "2\tArcade (FBNeo) (9)\n6\tArcade (MAME) (117)\n"; out != want {
		t.Errorf("platforms printed %q, want %q", out, want)
	}
	out, _ = cli(t, "mappings")
	if want := "fbneo\tArcade (FBNeo): FBN\nmame\tArcade (MAME): ARCADE\nneogeo\tNeo Geo AES: no folder\n"; out != want {
		t.Errorf("mappings printed %q, want %q", out, want)
	}

	// Mapping one of them leaves the other where it was.
	if _, err := cli(t, "map", "mame", "skip"); err != nil {
		t.Fatal(err)
	}
	out, _ = cli(t, "platforms")
	if out != "2\tArcade (FBNeo) (9)\n" {
		t.Errorf("after skipping mame, platforms printed %q", out)
	}
}

func TestDownloadSeveralGamesShowsOneBarAndKeepsTheOnesThatWorked(t *testing.T) {
	server := newStubRomM(t)
	romsPath := newCard(t)
	signIn(t, server)

	out, err := cli(t, "download", "1", "3")
	if err != nil {
		t.Fatalf("download: %v", err)
	}
	last := -1
	for _, line := range strings.Fields(out) {
		var pct int
		fmt.Sscan(line, &pct)
		if pct < last {
			t.Fatalf("progress went back from %d to %d: %q", last, pct, out)
		}
		last = pct
	}
	if last != 100 {
		t.Errorf("progress ended at %d, want 100", last)
	}
	for _, path := range []string{"Game Boy Advance (GBA)/Pokemon Emerald.gba", "PlayStation (PSX)/Game/Game.m3u"} {
		if _, err := os.Stat(filepath.Join(romsPath, path)); err != nil {
			t.Errorf("%s is not on the card: %v", path, err)
		}
	}
	if server.coverRequests != 0 {
		t.Error("box art is off by default, but a cover was fetched")
	}

	// N64 has no folder on this card: that game fails, the other still lands.
	os.Remove(filepath.Join(romsPath, "Game Boy Advance (GBA)", "Pokemon Emerald.gba"))
	_, err = cli(t, "download", "2", "1")
	if err == nil || !strings.Contains(err.Error(), "1 of 2 games failed") {
		t.Fatalf("got %v, want one of two failed", err)
	}
	if _, err := os.Stat(filepath.Join(romsPath, "Game Boy Advance (GBA)", "Pokemon Emerald.gba")); err != nil {
		t.Errorf("the game that worked is not on the card: %v", err)
	}
}

func TestBoxArtSettingSavesACoverWhereBloomLooks(t *testing.T) {
	server := newStubRomM(t)
	romsPath := newCard(t)
	signIn(t, server)
	if out, _ := cli(t, "setting", "box-art"); out != "off\n" {
		t.Fatalf("box art starts %q, want off", out)
	}
	if out, err := cli(t, "setting", "box-art", "on"); err != nil || out != "on\n" {
		t.Fatalf("setting box art on: %q, %v", out, err)
	}

	if _, err := cli(t, "download", "1"); err != nil {
		t.Fatalf("download: %v", err)
	}
	cover := filepath.Join(romsPath, "Game Boy Advance (GBA)", "images", "Pokemon Emerald.png")
	img, err := png.Decode(mustOpen(t, cover))
	if err != nil {
		t.Fatalf("cover: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 500 || b.Dy() != 200 {
		t.Errorf("cover is %v, want 1000x400 shrunk to 500x200", b.Size())
	}
	raw, _ := os.ReadFile(cover)
	if raw[24] != 8 || raw[25] != 6 {
		t.Error("cover is not an 8-bit RGBA PNG, the form Bloom draws")
	}

	// A game without a cover in RomM still downloads.
	if _, err := cli(t, "download", "3"); err != nil {
		t.Fatalf("a game without a cover must still download: %v", err)
	}
}

func TestMissingBoxArtFetchesCoversOnlyForGamesWithout(t *testing.T) {
	server := newStubRomM(t)
	romsPath := newCard(t)
	signIn(t, server)
	writeFile(t, filepath.Join(romsPath, "Game Boy Advance (GBA)", "Pokemon Emerald.gba"), "rom")
	writeFile(t, filepath.Join(romsPath, "PlayStation (PSX)", "Game", "Game.m3u"), "Game (Disc 1).cue\n")
	summary := filepath.Join(t.TempDir(), "summary")

	if _, err := cli(t, "box-art", "--summary", summary); err != nil {
		t.Fatalf("box-art: %v", err)
	}
	cover := filepath.Join(romsPath, "Game Boy Advance (GBA)", "images", "Pokemon Emerald.png")
	if _, err := png.Decode(mustOpen(t, cover)); err != nil {
		t.Fatalf("cover: %v", err)
	}
	// Game (PSX) has no cover in RomM; Mario 64 is not on the card.
	text, _ := os.ReadFile(summary)
	if want := "Covers saved: 1.\nNo cover in RomM: 1.\n"; string(text) != want {
		t.Errorf("summary %q, want %q", text, want)
	}

	// A second run leaves the cover it already has alone.
	if _, err := cli(t, "box-art"); err != nil {
		t.Fatal(err)
	}
	if server.coverRequests != 1 {
		t.Errorf("fetched %d covers, want only the first run's one", server.coverRequests)
	}
}

// newReleaseServer answers like GitHub's release list, with the app zip at
// /Grout.app.zip.
func newReleaseServer(t *testing.T, appZip []byte) string {
	t.Helper()
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Grout.app.zip" {
			w.Write(appZip)
			return
		}
		asset := fmt.Sprintf(`[{"name":"Grout.app.zip","browser_download_url":%q}]`, server.URL+"/Grout.app.zip")
		// Newest first, as GitHub sends them. v0.10.0 is after v0.9.0 only
		// when compared as numbers; the draft and the release without the
		// zip must be skipped.
		fmt.Fprintf(w, `[
			{"tag_name":"v1.0.0","draft":true,"assets":%[1]s},
			{"tag_name":"v0.12.0","assets":[]},
			{"tag_name":"v0.10.0","assets":%[1]s},
			{"tag_name":"v0.10.0-rc.1","assets":%[1]s},
			{"tag_name":"v0.9.0","assets":%[1]s}]`, asset)
	}))
	t.Cleanup(server.Close)
	t.Setenv("GROUT_RELEASES_URL", server.URL)
	return server.URL
}

func TestUpdateCheckOffersOnlyANewerRelease(t *testing.T) {
	newCard(t)
	newReleaseServer(t, nil)
	for current, want := range map[string]string{
		"v0.9.0":       "v0.10.0\n",
		"v0.10.0-rc.1": "v0.10.0\n",
		"v0.10.0":      "",
		"dev":          "v0.10.0\n",
	} {
		version = current
		out, err := cli(t, "update-check")
		if err != nil || out != want {
			t.Errorf("as %s: got %q, %v; want %q", current, out, err, want)
		}
	}
	version = "dev"
}

func TestUpdateReplacesTheAppFolder(t *testing.T) {
	newCard(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, mode := range map[string]os.FileMode{"Grout.app/app.sh": 0o644, "Grout.app/bin/arm64/grout-cli": 0o755} {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(mode)
		f, err := zw.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		f.Write([]byte("new " + name))
	}
	zw.Close()
	newReleaseServer(t, buf.Bytes())

	apps := t.TempDir()
	appDir := filepath.Join(apps, "Grout.app")
	writeFile(t, filepath.Join(appDir, "app.sh"), "old")
	writeFile(t, filepath.Join(appDir, "stale.txt"), "old")

	out, err := cli(t, "update", appDir)
	if err != nil {
		t.Fatal(err)
	}
	// Every line goes to Bloom's progress bar, so nothing but percentages.
	if !strings.HasPrefix(out, "0\n") || !strings.HasSuffix(out, "\n100\n") {
		t.Errorf("printed %q, want percentages from 0 to 100", out)
	}
	if data, _ := os.ReadFile(filepath.Join(appDir, "app.sh")); string(data) != "new Grout.app/app.sh" {
		t.Errorf("app.sh is %q", data)
	}
	if info, err := os.Stat(filepath.Join(appDir, "bin/arm64/grout-cli")); err != nil || info.Mode()&0o100 == 0 {
		t.Errorf("grout-cli is not executable: %v %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(appDir, "stale.txt")); err == nil {
		t.Error("files of the old app are still there")
	}
	if entries, _ := os.ReadDir(apps); len(entries) != 1 {
		t.Errorf("left scratch folders next to the app: %v", entries)
	}
}

func TestUpdateWithABadZipKeepsTheOldApp(t *testing.T) {
	newCard(t)
	newReleaseServer(t, []byte("not a zip"))
	appDir := filepath.Join(t.TempDir(), "Grout.app")
	writeFile(t, filepath.Join(appDir, "app.sh"), "old")

	if _, err := cli(t, "update", appDir); err == nil {
		t.Fatal("a bad zip was accepted")
	}
	if data, _ := os.ReadFile(filepath.Join(appDir, "app.sh")); string(data) != "old" {
		t.Errorf("app.sh is %q, want the old app", data)
	}
}
