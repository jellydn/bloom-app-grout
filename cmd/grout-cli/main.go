// grout-cli is the headless half of Grout for Bloom. app.sh draws every
// screen with Bloom's own verbs and asks this binary for data, so the output
// is plain lines a POSIX shell can read:
//
//	grout-cli pair <server-url> <qr.png>       writes the approval QR, prints
//	                                           "<code>\t<url>", waits, prints the username
//	grout-cli login <server-url> <pair-code>   prints the username
//	grout-cli status                           prints "<username>\t<server-url>"
//	grout-cli logout
//	grout-cli platforms [--bios]               prints "<id>\t<label>" per platform
//	grout-cli roms [--platform ID] [--search TEXT] [--offset N] [--limit N]
//	                                           prints the total, then "<id>\t<label>"
//	grout-cli download <rom-id>...             prints percentages, one per line, for
//	                                           all the games together
//	grout-cli mappings                         prints "<slug>\t<Name>: <where games go>"
//	grout-cli folders                          prints Bloom's system folders, one per line
//	grout-cli map <slug> <folder>|auto|skip    sets where a platform's games go
//	grout-cli bios <platform-id>               prints "<id>\t<label>" per BIOS file
//	grout-cli bios-download <platform-id> [<bios-id>]
//	                                           prints percentages; without an id it
//	                                           fetches every file not on the card
//	grout-cli setting box-art [on|off]         prints the setting, or sets it
//	grout-cli box-art [--summary FILE]         fetches covers for games on the card that
//	                                           have none, prints percentages
//	grout-cli sync [--summary FILE]            syncs battery saves, prints percentages,
//	                                           writes what it did to FILE
//	grout-cli version                          prints this build's version
//	grout-cli update-check                     prints the newest release tag when it is
//	                                           newer than this build, else nothing
//	grout-cli update <app-dir>                 replaces the app with the newest release,
//	                                           prints percentages
//
// Errors go to stderr as one sentence a player can read. The exit code is 0
// on success, 3 when there is no valid sign-in, 4 when the server is too old
// for pairing (use login), 5 when save sync needs a new QR pairing, and 1 for
// anything else.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/jellydn/bloom-app-grout/internal/bloom"
	"github.com/jellydn/bloom-app-grout/internal/config"
	"github.com/jellydn/bloom-app-grout/internal/install"
	"github.com/jellydn/bloom-app-grout/internal/picture"
	"github.com/jellydn/bloom-app-grout/internal/romm"
	"github.com/jellydn/bloom-app-grout/internal/update"

	// Bloom's root filesystem cannot be trusted to carry a CA bundle, so an
	// https RomM server needs roots built in. Go uses these only when the
	// system has none.
	_ "golang.org/x/crypto/x509roots/fallback"
)

const (
	exitError           = 1
	exitNeedLogin       = 3
	exitNoDevicePairing = 4
	exitNeedPairing     = 5
)

// version is set at build time from the release tag.
var version = "dev"

var (
	errNeedLogin       = errors.New("not signed in")
	errNoDevicePairing = errors.New("this RomM server is older than 5.0, so it pairs with a code instead")
	errNeedPairing     = errors.New("save sync needs this handheld paired by QR code with RomM 5.0 or newer; sign in again")
)

func main() {
	err := run(context.Background(), os.Args[1:], os.Stdout)
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, err)
	switch {
	case errors.Is(err, errNeedLogin) || romm.IsUnauthorized(err):
		os.Exit(exitNeedLogin)
	case errors.Is(err, errNoDevicePairing):
		os.Exit(exitNoDevicePairing)
	case errors.Is(err, errNeedPairing):
		os.Exit(exitNeedPairing)
	}
	os.Exit(exitError)
}

// env carries the paths Bloom exports to apps, with the defaults Bloom uses.
type env struct {
	configFile string
	romsPath   string
	biosPath   string
	savesPath  string
	sdcardPath string
	// platform is Bloom's short device name, such as "brick". It names the
	// handheld in RomM's device list.
	platform string
}

func loadEnv() env {
	configRoot := os.Getenv("CONFIG_PATH")
	if configRoot == "" {
		configRoot = "/mnt/SDCARD/config"
	}
	e := env{
		configFile: filepath.Join(configRoot, "Grout", "config.json"),
		romsPath:   os.Getenv("ROMS_PATH"),
		biosPath:   os.Getenv("BIOS_PATH"),
		platform:   os.Getenv("PLATFORM"),
		// The guest profile keeps its own saves under CONFIG_PATH, and Bloom
		// exports SAVES_PATH for whichever profile is active.
		savesPath:  os.Getenv("SAVES_PATH"),
		sdcardPath: os.Getenv("SDCARD_PATH"),
	}
	if path := os.Getenv("GROUT_CONFIG"); path != "" {
		e.configFile = path
	}
	if e.romsPath == "" {
		e.romsPath = "/mnt/SDCARD/roms"
	}
	if e.biosPath == "" {
		e.biosPath = "/mnt/SDCARD/bios"
	}
	if e.savesPath == "" {
		e.savesPath = "/mnt/SDCARD/saves"
	}
	if e.sdcardPath == "" {
		e.sdcardPath = "/mnt/SDCARD"
	}
	return e
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: grout-cli pair|login|status|logout|platforms|roms|download|mappings|folders|map|bios|bios-download|sync|version|update-check|update")
	}
	// An update needs no sign-in or settings, so it still works when those
	// are broken.
	switch args[0] {
	case "version":
		fmt.Fprintln(out, version)
		return nil
	case "update-check":
		return checkUpdate(ctx, out)
	case "update":
		return selfUpdate(ctx, args[1:], out)
	}
	e := loadEnv()
	cfg, err := config.Load(e.configFile)
	if err != nil {
		return fmt.Errorf("could not read the saved settings: %w", err)
	}

	command, rest := args[0], args[1:]
	switch command {
	case "login":
		return login(ctx, e, rest, out)
	case "pair":
		return pair(ctx, e, rest, out)
	}
	if !cfg.SignedIn() {
		return errNeedLogin
	}
	client := romm.NewClient(cfg.ServerURL, cfg.Token)

	switch command {
	case "status":
		fmt.Fprintf(out, "%s\t%s\n", cfg.Username, cfg.ServerURL)
		return nil
	case "logout":
		cfg.Token, cfg.Username = "", ""
		return config.Save(e.configFile, cfg)
	case "platforms":
		return listPlatforms(ctx, client, e, cfg, rest, out)
	case "roms":
		return listRoms(ctx, client, e, cfg, rest, out)
	case "download":
		return download(ctx, client, e, cfg, rest, out)
	case "mappings":
		return listMappings(ctx, client, e, cfg, out)
	case "folders":
		return listFolders(e, cfg, out)
	case "map":
		return setMapping(e, cfg, rest)
	case "bios":
		return listBios(ctx, client, e, cfg, rest, out)
	case "bios-download":
		return downloadBios(ctx, client, e, cfg, rest, out)
	case "sync":
		return syncSaves(ctx, client, e, cfg, rest, out)
	case "setting":
		return setting(e, cfg, rest, out)
	case "box-art":
		return missingBoxArt(ctx, client, e, cfg, rest, out)
	}
	return fmt.Errorf("unknown command %q", command)
}

func releasesURL() string {
	if url := os.Getenv("GROUT_RELEASES_URL"); url != "" {
		return url
	}
	return update.ReleasesURL
}

func checkUpdate(ctx context.Context, out io.Writer) error {
	latest, err := update.Latest(ctx, releasesURL())
	if err != nil {
		return err
	}
	if update.Newer(latest.Tag, version) {
		fmt.Fprintln(out, latest.Tag)
	}
	return nil
}

func selfUpdate(ctx context.Context, args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: grout-cli update <app-dir>")
	}
	latest, err := update.Latest(ctx, releasesURL())
	if err != nil {
		return err
	}
	if err := update.Install(ctx, latest, args[0], newPercentPrinter(out)); err != nil {
		return err
	}
	fmt.Fprintln(out, 100)
	return nil
}

func login(ctx context.Context, e env, args []string, out io.Writer) error {
	if len(args) != 2 {
		return errors.New("usage: grout-cli login <server-url> <pair-code>")
	}
	server := normalizeServerURL(args[0])
	code := strings.TrimSpace(args[1])
	client := romm.NewClient(server, "")
	if _, err := client.Heartbeat(ctx); err != nil {
		return fmt.Errorf("%s does not answer like a RomM server: %w", server, err)
	}
	token, err := client.ExchangePairCode(ctx, code)
	if err != nil {
		return err
	}
	cfg, _ := config.Load(e.configFile)
	// A code-made token belongs to no device, so an older pairing's device
	// must not be named with it.
	cfg.DeviceID = ""
	return saveSignIn(ctx, e, cfg, server, token, out)
}

// saveSignIn checks a new token, stores it, and prints whose it is. Folder
// overrides from an earlier sign-in stay: they describe the card, not the
// account.
func saveSignIn(ctx context.Context, e env, cfg config.Config, server, token string, out io.Writer) error {
	username, err := romm.NewClient(server, token).CurrentUser(ctx)
	if err != nil {
		return err
	}
	cfg.ServerURL, cfg.Token, cfg.Username = server, token, username
	if err := config.Save(e.configFile, cfg); err != nil {
		return fmt.Errorf("signed in, but could not save it to the card: %w", err)
	}
	fmt.Fprintln(out, username)
	return nil
}

// pollWait sleeps between pairing polls. Tests replace it to run instantly.
var pollWait = func(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// pair runs the whole device pairing in one process, so app.sh can start it
// in the background, show the QR code once the first line appears, and read
// the result when it exits.
func pair(ctx context.Context, e env, args []string, out io.Writer) error {
	if len(args) != 2 {
		return errors.New("usage: grout-cli pair <server-url> <qr.png>")
	}
	server, qrPath := normalizeServerURL(args[0]), args[1]
	client := romm.NewClient(server, "")
	version, err := client.Heartbeat(ctx)
	if err != nil {
		return fmt.Errorf("%s does not answer like a RomM server: %w", server, err)
	}
	if !romm.SupportsDevicePairing(version) {
		return errNoDevicePairing
	}

	cfg, _ := config.Load(e.configFile)
	if cfg.ClientDeviceID == "" {
		cfg.ClientDeviceID = newDeviceID()
	}
	name := "Bloom"
	if e.platform != "" {
		name += " (" + e.platform + ")"
	}
	p, err := client.StartPairing(ctx, romm.PairingRequest{
		ClientDeviceIdentifier: cfg.ClientDeviceID,
		Name:                   name,
		Client:                 "grout-bloom",
		Platform:               "bloom",
		RequestedScopes:        romm.PairingScopes,
	})
	if err != nil {
		return err
	}
	link := client.VerificationURL(p)
	if err := writeQR(qrPath, link); err != nil {
		return fmt.Errorf("could not draw the QR code: %w", err)
	}
	fmt.Fprintf(out, "%s\t%s\n", p.UserCode, link)

	interval := time.Duration(p.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	lifetime := time.Duration(p.ExpiresIn) * time.Second
	if lifetime <= 0 {
		lifetime = 10 * time.Minute
	}
	deadline := time.Now().Add(lifetime)
	// A handheld's Wi-Fi drops a request now and then; only a run of failures
	// ends the wait.
	failures := 0
	for time.Now().Before(deadline) {
		if err := pollWait(ctx, interval); err != nil {
			return err
		}
		paired, err := client.PollPairing(ctx, p.DeviceCode)
		switch {
		case err == nil:
			cfg.DeviceID = paired.DeviceID
			return saveSignIn(ctx, e, cfg, server, paired.AccessToken, out)
		case errors.Is(err, romm.ErrPairingPending):
			failures = 0
		case errors.Is(err, romm.ErrPairingSlowDown):
			interval += 5 * time.Second
		case errors.Is(err, romm.ErrPairingDenied), errors.Is(err, romm.ErrPairingExpired):
			return err
		default:
			failures++
			if failures >= 3 {
				return err
			}
		}
	}
	return romm.ErrPairingExpired
}

func newDeviceID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// writeQR draws the link as a code about 400 pixels wide, in the middle of a
// transparent 4:3 picture. Bloom's image verb scales a picture to fill the
// screen and draws its title and button hints on top; the empty bands above
// and below the code keep those readable.
// It draws the modules itself: qr's Image ignores Scale and the quiet zone,
// and its PNG is 1-bit grayscale, which Bloom shows as a blank box.
func writeQR(path, text string) error {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return err
	}
	const quietModules = 4
	scale := max(1, 400/(code.Size+2*quietModules))
	side := (code.Size + 2*quietModules) * scale
	height := side * 100 / 72
	width := height * 4 / 3
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	offset := image.Pt((width-side)/2, (height-side)/2)
	draw.Draw(img, image.Rect(0, 0, side, side).Add(offset), image.White, image.Point{}, draw.Src)
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) {
				left := offset.X + (x+quietModules)*scale
				top := offset.Y + (y+quietModules)*scale
				module := image.Rect(left, top, left+scale, top+scale)
				draw.Draw(img, module, image.Black, image.Point{}, draw.Src)
			}
		}
	}
	data, err := picture.EncodePNG(img)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

// normalizeServerURL accepts what people type on a handheld keyboard: a bare
// host or host:port means plain http, which is how most home servers run.
func normalizeServerURL(raw string) string {
	server := strings.TrimRight(strings.TrimSpace(raw), "/")
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	return server
}

func listPlatforms(ctx context.Context, client *romm.Client, e env, cfg config.Config, args []string, out io.Writer) error {
	withBios := len(args) == 1 && args[0] == "--bios"
	platforms, err := client.Platforms(ctx)
	if err != nil {
		return err
	}
	dirs, err := bloom.ScanRomDirs(e.romsPath, cfg.PlatformDirs)
	if err != nil {
		return err
	}
	names := uniqueNames(platforms)
	// Only platforms Bloom can play: a game downloaded to a folder Bloom does
	// not have would never show up in its menus, and its BIOS would be unused.
	for _, p := range platforms {
		if dirs.For(p.Keys()...) == "" {
			continue
		}
		switch {
		case withBios && p.FirmwareCount > 0:
			fmt.Fprintf(out, "%d\t%s (%d files)\n", p.ID, names[p.ID], p.FirmwareCount)
		case !withBios && p.ROMCount > 0:
			fmt.Fprintf(out, "%d\t%s (%d)\n", p.ID, names[p.ID], p.ROMCount)
		}
	}
	return nil
}

// listMappings shows where each RomM platform's games go, including the
// platforms the browse list hides because they have nowhere to go.
func listMappings(ctx context.Context, client *romm.Client, e env, cfg config.Config, out io.Writer) error {
	platforms, err := client.Platforms(ctx)
	if err != nil {
		return err
	}
	dirs, err := bloom.ScanRomDirs(e.romsPath, cfg.PlatformDirs)
	if err != nil {
		return err
	}
	names := uniqueNames(platforms)
	for _, p := range platforms {
		if p.ROMCount == 0 {
			continue
		}
		fmt.Fprintf(out, "%s\t%s: %s\n", p.Key(), names[p.ID], mappingState(dirs, p.Keys()))
	}
	return nil
}

// shortNames replace RomM's names that do not fit a handheld's list row or
// header, and name the two arcade sets RomM calls just "Arcade". Keyed like
// folders, fs_slug before slug. A custom name the player set in RomM wins.
var shortNames = map[string]string{
	"fbneo":                "Arcade (FBNeo)",
	"mame":                 "Arcade (MAME)",
	"nes":                  "NES",
	"snes":                 "SNES",
	"sfam":                 "Super Famicom",
	"genesis":              "Mega Drive",
	"sega32":               "32X",
	"segacd":               "Sega CD",
	"tg16":                 "PC Engine",
	"turbografx-cd":        "PC Engine CD",
	"neo-geo-pocket-color": "Neo Geo Pocket Color",
	"sharp-x68000":         "X68000",
	"g-and-w":              "Game & Watch",
}

func platformName(p romm.Platform) string {
	if p.CustomName == "" {
		for _, key := range p.Keys() {
			if name, ok := shortNames[key]; ok {
				return name
			}
		}
	}
	return oneLine(p.DisplayName())
}

// uniqueNames gives each platform a name no other platform in the list
// has. app.sh finds the chosen row by its label, so two rows both called
// "Arcade" would always open the first; the platform's key tells them apart.
func uniqueNames(platforms []romm.Platform) map[int]string {
	seen := map[string]int{}
	for _, p := range platforms {
		seen[platformName(p)]++
	}
	names := map[int]string{}
	for _, p := range platforms {
		name := platformName(p)
		if seen[name] > 1 {
			name += " (" + p.Key() + ")"
		}
		names[p.ID] = name
	}
	return names
}

func mappingState(dirs *bloom.RomDirs, keys []string) string {
	name, mapped := dirs.Mapped(keys...)
	switch {
	case mapped && name == "":
		return "not downloaded"
	case mapped && !dirs.Has(name):
		return "folder missing"
	case mapped:
		return dirs.Tag(keys...) + " (mapped)"
	case dirs.Automatic(keys...) != "":
		return dirs.Tag(keys...)
	}
	return "no folder"
}

func listFolders(e env, cfg config.Config, out io.Writer) error {
	dirs, err := bloom.ScanRomDirs(e.romsPath, cfg.PlatformDirs)
	if err != nil {
		return err
	}
	for _, name := range dirs.Folders() {
		fmt.Fprintln(out, name)
	}
	return nil
}

// Values of "grout-cli map" that are not folder names.
const (
	mapAutomatic = "auto"
	mapSkip      = "skip"
)

// setMapping records where a platform's games go: a Bloom system folder,
// "auto" for the built-in table, or "skip" to leave the platform off the card.
func setMapping(e env, cfg config.Config, args []string) error {
	if len(args) != 2 {
		return errors.New("usage: grout-cli map <platform-key> <folder>|auto|skip")
	}
	slug, target := args[0], args[1]
	if cfg.PlatformDirs == nil {
		cfg.PlatformDirs = map[string]string{}
	}
	switch target {
	case mapAutomatic:
		delete(cfg.PlatformDirs, slug)
	case mapSkip:
		cfg.PlatformDirs[slug] = ""
	default:
		dirs, err := bloom.ScanRomDirs(e.romsPath, nil)
		if err != nil {
			return err
		}
		// Only Bloom's own system folders: the tag in the name picks the
		// emulator, so a game anywhere else would never run.
		if !dirs.Has(target) {
			return fmt.Errorf("Bloom has no system folder named %q", target)
		}
		cfg.PlatformDirs[slug] = target
	}
	return config.Save(e.configFile, cfg)
}

// platformBios finds the platform and its downloadable BIOS files.
func platformBios(ctx context.Context, client *romm.Client, e env, arg string) (dir string, files []romm.Firmware, err error) {
	id, err := strconv.Atoi(arg)
	if err != nil {
		return "", nil, fmt.Errorf("not a platform id: %q", arg)
	}
	platforms, err := client.Platforms(ctx)
	if err != nil {
		return "", nil, err
	}
	var keys []string
	for _, p := range platforms {
		if p.ID == id {
			keys = p.Keys()
		}
	}
	if keys == nil {
		return "", nil, errors.New("the server has no such platform")
	}
	all, err := client.Firmware(ctx, id)
	if err != nil {
		return "", nil, err
	}
	// RomM still lists a file it has lost from its own disk, and fetching it
	// would only fail.
	for _, fw := range all {
		if !fw.MissingFromFS {
			files = append(files, fw)
		}
	}
	return bloom.BiosDir(e.biosPath, keys...), files, nil
}

func onCard(fw romm.Firmware, dir string) bool {
	path := install.FirmwarePath(fw, dir)
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

func listBios(ctx context.Context, client *romm.Client, e env, cfg config.Config, args []string, out io.Writer) error {
	if len(args) != 1 {
		return errors.New("usage: grout-cli bios <platform-id>")
	}
	dir, files, err := platformBios(ctx, client, e, args[0])
	if err != nil {
		return err
	}
	for _, fw := range files {
		label := oneLine(fw.FileName)
		if onCard(fw, dir) {
			label = "* " + label
		}
		fmt.Fprintf(out, "%d\t%s - %s\n", fw.ID, label, humanSize(fw.FileSizeBytes))
	}
	return nil
}

func downloadBios(ctx context.Context, client *romm.Client, e env, cfg config.Config, args []string, out io.Writer) error {
	if len(args) < 1 || len(args) > 2 {
		return errors.New("usage: grout-cli bios-download <platform-id> [<bios-id>]")
	}
	dir, files, err := platformBios(ctx, client, e, args[0])
	if err != nil {
		return err
	}
	// One named file is fetched even when it is on the card, so a bad copy
	// can be replaced. Without a name, only what is missing.
	var wanted []romm.Firmware
	for _, fw := range files {
		if len(args) == 2 && strconv.Itoa(fw.ID) == args[1] {
			wanted = append(wanted, fw)
		}
		if len(args) == 1 && !onCard(fw, dir) {
			wanted = append(wanted, fw)
		}
	}
	if len(args) == 2 && len(wanted) == 0 {
		return errors.New("the server has no such BIOS file for this platform")
	}

	var total, before int64
	for _, fw := range wanted {
		total += fw.FileSizeBytes
	}
	progress := newPercentPrinter(out)
	for _, fw := range wanted {
		_, err := install.InstallFirmware(ctx, client, fw, dir, func(done, _ int64) {
			progress(before+done, total)
		})
		if err != nil {
			return fmt.Errorf("%s: %w", fw.FileName, err)
		}
		before += fw.FileSizeBytes
	}
	fmt.Fprintln(out, 100)
	return nil
}

// newPercentPrinter prints 0 now and then each new percentage up to 99.
// It holds back 100 until the files are in place: Bloom's bar reads 100 as
// done.
func newPercentPrinter(out io.Writer) func(done, total int64) {
	last := 0
	fmt.Fprintln(out, 0)
	return func(done, total int64) {
		if total <= 0 {
			return
		}
		pct := min(int(done*99/total), 99)
		if pct > last {
			last = pct
			fmt.Fprintln(out, pct)
		}
	}
}

func listRoms(ctx context.Context, client *romm.Client, e env, cfg config.Config, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("roms", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	platformID := flags.Int("platform", 0, "")
	search := flags.String("search", "", "")
	offset := flags.Int("offset", 0, "")
	limit := flags.Int("limit", 50, "")
	if err := flags.Parse(args); err != nil {
		return err
	}

	page, err := client.Roms(ctx, romm.RomQuery{PlatformID: *platformID, Search: *search, Offset: *offset, Limit: *limit})
	if err != nil {
		return err
	}
	dirs, err := bloom.ScanRomDirs(e.romsPath, cfg.PlatformDirs)
	if err != nil {
		return err
	}

	fmt.Fprintln(out, page.Total)
	for _, rom := range page.Items {
		label := oneLine(rom.Name)
		if label == "" {
			label = oneLine(rom.FsNameNoExt)
		}
		// A search spans platforms, so say which one each result is for.
		if *platformID == 0 {
			if tag := dirs.Tag(rom.PlatformKeys()...); tag != "" {
				label = "[" + tag + "] " + label
			}
		}
		if install.Installed(rom, dirs.For(rom.PlatformKeys()...)) {
			label = "* " + label
		}
		// ASCII only: the separator must survive any font a Bloom theme ships,
		// and app.sh strips the size back off by this exact " - ".
		fmt.Fprintf(out, "%d\t%s - %s\n", rom.ID, label, humanSize(rom.FsSizeBytes))
	}
	return nil
}

func download(ctx context.Context, client *romm.Client, e env, cfg config.Config, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: grout-cli download <rom-id>...")
	}
	ids := make([]int, len(args))
	for i, arg := range args {
		id, err := strconv.Atoi(arg)
		if err != nil {
			return fmt.Errorf("not a ROM id: %q", arg)
		}
		ids[i] = id
	}
	dirs, err := bloom.ScanRomDirs(e.romsPath, cfg.PlatformDirs)
	if err != nil {
		return err
	}

	// One bar for the whole batch: each game takes an equal share of it.
	printPercent := newPercentPrinter(out)
	var failed []error
	for i, id := range ids {
		share := func(done, total int64) {
			if total > 0 {
				printPercent(int64(i)*total+done, int64(len(ids))*total)
			}
		}
		if err := downloadOne(ctx, client, dirs, cfg.BoxArt, id, share); err != nil {
			failed = append(failed, err)
		}
		printPercent(int64(i+1), int64(len(ids)))
	}
	switch {
	case len(failed) == 0:
		fmt.Fprintln(out, 100)
		return nil
	case len(ids) == 1:
		return failed[0]
	}
	// The games that worked stay on the card; the player needs to know how
	// many did not, and why at least one of them failed.
	return fmt.Errorf("%d of %d games failed: %w", len(failed), len(ids), failed[0])
}

func downloadOne(ctx context.Context, client *romm.Client, dirs *bloom.RomDirs, boxArt bool, id int, onProgress func(done, total int64)) error {
	// The list endpoint leaves out the file list, which decides between a
	// single file and a zipped multi-file game, so fetch the full record.
	rom, err := client.Rom(ctx, id)
	if err != nil {
		return err
	}
	dir := dirs.For(rom.PlatformKeys()...)
	if dir == "" {
		return fmt.Errorf("Bloom has no folder for %s games", rom.PlatformSlug)
	}
	if _, err := install.Install(ctx, client, rom, dir, onProgress); err != nil {
		return fmt.Errorf("%s: %w", rom.Name, err)
	}
	if boxArt {
		// The game is on the card and playable; a missing cover only means
		// Bloom shows its default art, so it never fails the download.
		_ = install.InstallCover(ctx, client, rom, dir)
	}
	return nil
}

// missingBoxArt gives every RomM game already on the card the cover it lacks,
// for games downloaded before box art was turned on or with another tool.
func missingBoxArt(ctx context.Context, client *romm.Client, e env, cfg config.Config, args []string, out io.Writer) error {
	flags := flag.NewFlagSet("box-art", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	summaryPath := flags.String("summary", "", "")
	if err := flags.Parse(args); err != nil {
		return err
	}
	dirs, err := bloom.ScanRomDirs(e.romsPath, cfg.PlatformDirs)
	if err != nil {
		return err
	}
	games, err := gamesOnCard(ctx, client, dirs)
	if err != nil {
		return err
	}
	var missing []cardGame
	for _, game := range games {
		if _, err := os.Stat(install.CoverPath(game.rom, game.dir)); err != nil {
			missing = append(missing, game)
		}
	}

	printPercent := newPercentPrinter(out)
	saved, noCover := 0, 0
	var firstErr error
	for i, game := range missing {
		err := install.InstallCover(ctx, client, game.rom, game.dir)
		switch {
		case err == nil:
			saved++
		case errors.Is(err, romm.ErrNoCover):
			noCover++
		case firstErr == nil:
			firstErr = err
		}
		printPercent(int64(i+1), int64(len(missing)))
	}
	fmt.Fprintln(out, 100)

	summary := fmt.Sprintf("Covers saved: %d.\n", saved)
	if len(missing) == 0 {
		summary = "Every game already has box art.\n"
	}
	if noCover > 0 {
		summary += fmt.Sprintf("No cover in RomM: %d.\n", noCover)
	}
	if failed := len(missing) - saved - noCover; failed > 0 {
		summary += fmt.Sprintf("Failed: %d. %v\n", failed, firstErr)
	}
	if *summaryPath != "" {
		return os.WriteFile(*summaryPath, []byte(summary), 0o644)
	}
	return nil
}

// setting reads or changes one of the player's settings.
func setting(e env, cfg config.Config, args []string, out io.Writer) error {
	if len(args) == 0 || args[0] != "box-art" || len(args) > 2 {
		return errors.New("usage: grout-cli setting box-art [on|off]")
	}
	if len(args) == 2 {
		switch args[1] {
		case "on":
			cfg.BoxArt = true
		case "off":
			cfg.BoxArt = false
		default:
			return errors.New("usage: grout-cli setting box-art [on|off]")
		}
		if err := config.Save(e.configFile, cfg); err != nil {
			return err
		}
	}
	if cfg.BoxArt {
		fmt.Fprintln(out, "on")
	} else {
		fmt.Fprintln(out, "off")
	}
	return nil
}

// oneLine keeps a name from breaking the one-item-per-line output.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func humanSize(bytes int64) string {
	const mb = 1024 * 1024
	switch {
	case bytes >= 1024*mb:
		return fmt.Sprintf("%.1f GB", float64(bytes)/(1024*mb))
	case bytes >= mb:
		return fmt.Sprintf("%.1f MB", float64(bytes)/mb)
	default:
		return fmt.Sprintf("%d KB", (bytes+1023)/1024)
	}
}
