// Package romm is a small client for the RomM REST API: just the calls a
// handheld needs to sign in, browse, and download. The endpoints and their
// shapes follow rommapp/grout's romm package (MIT), which cannot be imported
// directly because its module path is the bare name "grout".
package romm

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// RequestTimeout bounds every API call. The UI blocks while one runs, so a
// server that stops answering must turn into an error the user can read.
const RequestTimeout = 30 * time.Second

// StallTimeout is how long a download may go without receiving a byte. Large
// ROMs take minutes, so the whole transfer cannot have a fixed deadline.
const StallTimeout = 60 * time.Second

type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

func NewClient(baseURL, token string) *Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	transport.ResponseHeaderTimeout = RequestTimeout
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    &http.Client{Transport: transport},
	}
}

type Platform struct {
	ID            int    `json:"id"`
	Slug          string `json:"slug"`
	FSSlug        string `json:"fs_slug"`
	Name          string `json:"name"`
	CustomName    string `json:"custom_name"`
	ROMCount      int    `json:"rom_count"`
	FirmwareCount int    `json:"firmware_count"`
}

// Keys name the platform for folder lookups, most specific first. RomM can
// give two platforms one slug (FBNeo and MAME are both "arcade"), but each
// has its own fs_slug, the folder RomM keeps its games in.
func (p Platform) Keys() []string {
	return platformKeys(p.FSSlug, p.Slug)
}

// Key is the one name that tells this platform apart from every other.
func (p Platform) Key() string {
	return p.Keys()[0]
}

func platformKeys(fsSlug, slug string) []string {
	if fsSlug == "" || fsSlug == slug {
		return []string{slug}
	}
	return []string{fsSlug, slug}
}

func (p Platform) DisplayName() string {
	if p.CustomName != "" {
		return p.CustomName
	}
	return p.Name
}

type Rom struct {
	ID               int       `json:"id"`
	PlatformID       int       `json:"platform_id"`
	PlatformSlug     string    `json:"platform_slug"`
	PlatformFSSlug   string    `json:"platform_fs_slug"`
	Name             string    `json:"name"`
	FsName           string    `json:"fs_name"`
	FsNameNoExt      string    `json:"fs_name_no_ext"`
	FsSizeBytes      int64     `json:"fs_size_bytes"`
	HasMultipleFiles bool      `json:"has_multiple_files"`
	Files            []RomFile `json:"files"`
	// The cover paths are on the RomM server, such as
	// "/assets/romm/resources/roms/4/118/cover/big.png?ts=2026-12-12 12:26:20".
	PathCoverSmall string `json:"path_cover_small"`
	PathCoverLarge string `json:"path_cover_large"`
}

// PlatformKeys are the Keys of the ROM's platform.
func (r Rom) PlatformKeys() []string {
	return platformKeys(r.PlatformFSSlug, r.PlatformSlug)
}

// ContentName is the name RomM serves the content under: the file itself for
// a single-file ROM, and the game's folder name (as a zip) for a multi-file one.
func (r Rom) ContentName() string {
	if !r.HasMultipleFiles && len(r.Files) == 1 {
		return r.Files[0].FileName
	}
	return r.FsName
}

type RomFile struct {
	ID            int    `json:"id"`
	FileName      string `json:"file_name"`
	FileSizeBytes int64  `json:"file_size_bytes"`
}

type RomPage struct {
	Items  []Rom `json:"items"`
	Total  int   `json:"total"`
	Limit  int   `json:"limit"`
	Offset int   `json:"offset"`
}

type RomQuery struct {
	PlatformID int
	Search     string
	Offset     int
	Limit      int
}

// StatusError is a non-2xx answer from the server.
type StatusError struct {
	Code   int
	Detail string
}

func (e *StatusError) Error() string {
	switch e.Code {
	case http.StatusUnauthorized:
		return "the server did not accept the saved sign-in; sign in again"
	case http.StatusForbidden:
		return "the sign-in is missing a permission this needs"
	case http.StatusNotFound:
		return "the server has no such item"
	case http.StatusTooManyRequests:
		return "too many attempts; wait a minute and try again"
	}
	if e.Detail != "" {
		return fmt.Sprintf("server error %d: %s", e.Code, e.Detail)
	}
	return fmt.Sprintf("server error %d", e.Code)
}

func IsUnauthorized(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Code == http.StatusUnauthorized
}

// Heartbeat checks that the address answers like a RomM server and returns
// its version. It needs no sign-in, so it tells "wrong address" apart from
// "wrong code".
func (c *Client) Heartbeat(ctx context.Context) (version string, err error) {
	var body struct {
		System struct {
			Version string `json:"VERSION"`
		} `json:"SYSTEM"`
	}
	err = c.call(ctx, http.MethodGet, "/api/heartbeat", nil, nil, &body)
	return body.System.Version, err
}

// SupportsDevicePairing reports whether a server version has the device
// pairing flow, which arrived in RomM 5.0. A version that does not parse is
// treated as older, so those servers still get the pairing-code fallback.
func SupportsDevicePairing(version string) bool {
	major, _, _ := strings.Cut(strings.TrimPrefix(version, "v"), ".")
	major, _, _ = strings.Cut(major, "-")
	n, err := strconv.Atoi(major)
	return err == nil && n >= 5
}

// ExchangePairCode turns a pairing code made in RomM's web UI (Client API
// Tokens) into an API token. It works with every login setup, OIDC included.
func (c *Client) ExchangePairCode(ctx context.Context, code string) (string, error) {
	var resp struct {
		RawToken string `json:"raw_token"`
	}
	err := c.call(ctx, http.MethodPost, "/api/client-tokens/exchange", nil, map[string]string{"code": code}, &resp)
	if err != nil {
		var se *StatusError
		if errors.As(err, &se) && (se.Code == http.StatusBadRequest || se.Code == http.StatusNotFound) {
			return "", errors.New("the pairing code is wrong or has expired")
		}
		return "", err
	}
	if resp.RawToken == "" {
		return "", errors.New("the server answered without a token")
	}
	return resp.RawToken, nil
}

func (c *Client) CurrentUser(ctx context.Context) (string, error) {
	var user struct {
		Username string `json:"username"`
	}
	err := c.call(ctx, http.MethodGet, "/api/users/me", nil, nil, &user)
	return user.Username, err
}

func (c *Client) Platforms(ctx context.Context) ([]Platform, error) {
	var platforms []Platform
	err := c.call(ctx, http.MethodGet, "/api/platforms", nil, nil, &platforms)
	return platforms, err
}

func (c *Client) Roms(ctx context.Context, q RomQuery) (RomPage, error) {
	params := url.Values{}
	if q.PlatformID > 0 {
		params.Set("platform_ids", strconv.Itoa(q.PlatformID))
	}
	if q.Search != "" {
		params.Set("search_term", q.Search)
	}
	params.Set("offset", strconv.Itoa(q.Offset))
	params.Set("limit", strconv.Itoa(q.Limit))
	params.Set("order_by", "name")
	params.Set("order_dir", "asc")
	var page RomPage
	err := c.call(ctx, http.MethodGet, "/api/roms", params, nil, &page)
	return page, err
}

func (c *Client) Rom(ctx context.Context, id int) (Rom, error) {
	var rom Rom
	err := c.call(ctx, http.MethodGet, "/api/roms/"+strconv.Itoa(id), nil, nil, &rom)
	return rom, err
}

// DownloadContent streams a ROM's content to w. RomM sends a single-file ROM
// as that file and a multi-file ROM as a zip. onProgress gets the bytes
// written so far and the expected total (0 when unknown).
func (c *Client) DownloadContent(ctx context.Context, rom Rom, w io.Writer, onProgress func(done, total int64)) error {
	path := "/api/roms/" + strconv.Itoa(rom.ID) + "/content/" + url.PathEscape(rom.ContentName())
	return c.download(ctx, path, rom.FsSizeBytes, w, onProgress)
}

// ErrNoCover means RomM has no cover of its own for the game.
var ErrNoCover = errors.New("RomM has no cover for this game")

// DownloadCover streams the game's cover from RomM to w. The large cover is
// asked for because the small one is too blurry once Bloom scales it up. A
// cover only scraped elsewhere (url_cover) is left out: those hosts want keys.
func (c *Client) DownloadCover(ctx context.Context, rom Rom, w io.Writer) error {
	path := cmp.Or(rom.PathCoverLarge, rom.PathCoverSmall)
	if path == "" {
		return ErrNoCover
	}
	// RomM puts a timestamp with a space in the query; a raw space makes the
	// request line invalid.
	path = strings.ReplaceAll(path, " ", "%20")
	return c.download(ctx, path, 0, w, func(int64, int64) {})
}

type Firmware struct {
	ID            int    `json:"id"`
	PlatformID    int    `json:"platform_id"`
	FileName      string `json:"file_name"`
	FileSizeBytes int64  `json:"file_size_bytes"`
	MissingFromFS bool   `json:"missing_from_fs"`
}

// Firmware lists a platform's BIOS files.
func (c *Client) Firmware(ctx context.Context, platformID int) ([]Firmware, error) {
	var firmware []Firmware
	params := url.Values{"platform_id": {strconv.Itoa(platformID)}}
	err := c.call(ctx, http.MethodGet, "/api/firmware", params, nil, &firmware)
	return firmware, err
}

func (c *Client) DownloadFirmware(ctx context.Context, fw Firmware, w io.Writer, onProgress func(done, total int64)) error {
	path := "/api/firmware/" + strconv.Itoa(fw.ID) + "/content/" + url.PathEscape(fw.FileName)
	return c.download(ctx, path, fw.FileSizeBytes, w, onProgress)
}

func (c *Client) download(ctx context.Context, path string, expectedSize int64, w io.Writer, onProgress func(done, total int64)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	req, err := c.newRequest(ctx, http.MethodGet, path, nil, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return connectionError(err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return err
	}

	total := resp.ContentLength
	if total <= 0 {
		total = expectedSize
	}
	stall := time.AfterFunc(StallTimeout, func() { cancel(errStalled) })
	defer stall.Stop()

	var done int64
	buf := make([]byte, 256*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			stall.Reset(StallTimeout)
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			done += int64(n)
			onProgress(done, total)
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			if cause := context.Cause(ctx); errors.Is(cause, errStalled) {
				return cause
			}
			return connectionError(readErr)
		}
	}
}

var errStalled = errors.New("the download stopped receiving data")

func (c *Client) call(ctx context.Context, method, path string, params url.Values, body, result any) error {
	ctx, cancel := context.WithTimeout(ctx, RequestTimeout)
	defer cancel()
	req, err := c.newRequest(ctx, method, path, params, body)
	if err != nil {
		return err
	}
	return c.send(req, result)
}

// send runs a request and decodes its JSON answer into result.
func (c *Client) send(req *http.Request, result any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		return connectionError(err)
	}
	defer resp.Body.Close()
	if err := checkStatus(resp); err != nil {
		return err
	}
	if err := json.NewDecoder(resp.Body).Decode(result); err != nil {
		return fmt.Errorf("the server's answer was not understood (is this a RomM server?): %w", err)
	}
	return nil
}

func (c *Client) newRequest(ctx context.Context, method, path string, params url.Values, body any) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	target := c.baseURL + path
	if len(params) > 0 {
		target += "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return nil, fmt.Errorf("the server address is not valid: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	req.Header.Set("User-Agent", "grout-for-bloom")
	return req, nil
}

func checkStatus(resp *http.Response) error {
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	var detail struct {
		Detail any `json:"detail"`
	}
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = json.Unmarshal(data, &detail)
	text, _ := detail.Detail.(string)
	return &StatusError{Code: resp.StatusCode, Detail: text}
}

func connectionError(err error) error {
	return fmt.Errorf("could not reach the server: %w", err)
}
