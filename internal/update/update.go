// Package update finds the newest Grout release on GitHub and puts it in
// place of the running app.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jellydn/bloom-app-grout/internal/install"
)

// ReleasesURL lists the newest releases first. Every release so far is a
// pre-release, and GitHub's /releases/latest skips those.
const ReleasesURL = "https://api.github.com/repos/jellydn/bloom-app-grout/releases?per_page=20"

// AssetName is the zip the release job publishes.
const AssetName = "Grout.app.zip"

// Release is a published version with its app zip.
type Release struct {
	Tag string
	URL string
}

type githubRelease struct {
	TagName string `json:"tag_name"`
	Draft   bool   `json:"draft"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// Latest returns the highest released version that has the app zip.
func Latest(ctx context.Context, releasesURL string) (Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, releasesURL, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return Release{}, fmt.Errorf("could not reach GitHub: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Release{}, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var releases []githubRelease
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return Release{}, fmt.Errorf("could not read the release list: %w", err)
	}

	var best Release
	for _, r := range releases {
		if r.Draft {
			continue
		}
		for _, asset := range r.Assets {
			if asset.Name == AssetName && (best.Tag == "" || Newer(r.TagName, best.Tag)) {
				best = Release{Tag: r.TagName, URL: asset.URL}
			}
		}
	}
	if best.Tag == "" {
		return Release{}, errors.New("no release has " + AssetName)
	}
	return best, nil
}

// Newer reports whether version a is after version b. Versions look like
// v1.2.3 or v1.2.3-rc.1; a version with a suffix comes before the same one
// without. A version that does not parse, such as a local "dev" build, is
// older than any release.
func Newer(a, b string) bool {
	aNums, aSuffix, aOK := parse(a)
	bNums, bSuffix, bOK := parse(b)
	if !aOK || !bOK {
		return aOK && !bOK
	}
	for i := range aNums {
		if aNums[i] != bNums[i] {
			return aNums[i] > bNums[i]
		}
	}
	if (aSuffix == "") != (bSuffix == "") {
		return aSuffix == ""
	}
	return aSuffix > bSuffix
}

func parse(version string) (nums [3]int, suffix string, ok bool) {
	core, suffix, _ := strings.Cut(strings.TrimPrefix(version, "v"), "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return nums, "", false
	}
	for i, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nums, "", false
		}
		nums[i] = n
	}
	return nums, suffix, true
}

// Install downloads the release zip and swaps it in for appDir. The old app
// stays in place until the new one is unpacked and checked, so a failed
// download or a bad zip leaves Grout as it was.
func Install(ctx context.Context, r Release, appDir string, onProgress func(done, total int64)) error {
	appDir = filepath.Clean(appDir)
	// The folder is replaced whole, so make sure it is the app and not some
	// other folder passed by mistake.
	if _, err := os.Stat(filepath.Join(appDir, "app.sh")); err != nil {
		return fmt.Errorf("%s is not the Grout app folder", appDir)
	}
	parent := filepath.Dir(appDir)
	// These names do not end in .app, so Bloom never lists them as apps.
	partial := filepath.Join(parent, ".grout-update.part")
	staging := filepath.Join(parent, ".grout-update")
	old := filepath.Join(parent, ".grout-old")
	defer os.Remove(partial)
	defer os.RemoveAll(staging)

	err := install.WriteSynced(partial, func(w io.Writer) error {
		return download(ctx, r.URL, w, onProgress)
	})
	if err != nil {
		return err
	}
	if err := install.ExtractZip(partial, staging); err != nil {
		return fmt.Errorf("the update is not a valid app zip: %w", err)
	}
	newApp := filepath.Join(staging, filepath.Base(appDir))
	for _, need := range []string{"app.sh", "bin/arm64/grout-cli"} {
		if _, err := os.Stat(filepath.Join(newApp, need)); err != nil {
			return fmt.Errorf("the update is missing %s", need)
		}
	}

	if err := os.RemoveAll(old); err != nil {
		return err
	}
	// Linux keeps the running app.sh and grout-cli open through a rename, so
	// the app can replace its own folder.
	if err := os.Rename(appDir, old); err != nil {
		return err
	}
	if err := os.Rename(newApp, appDir); err != nil {
		if restoreErr := os.Rename(old, appDir); restoreErr != nil {
			return fmt.Errorf("could not put the update in place (%v), and the old app is now at %s: %w", err, old, restoreErr)
		}
		return err
	}
	return os.RemoveAll(old)
}

func download(ctx context.Context, url string, w io.Writer, onProgress func(done, total int64)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach GitHub: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var done int64
	buf := make([]byte, 64*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			done += int64(n)
			onProgress(done, resp.ContentLength)
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return fmt.Errorf("the download stopped: %w", readErr)
		}
	}
}
