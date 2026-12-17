// Package install puts a downloaded ROM into its Bloom folder.
//
// Bloom lists whatever is in a system folder, so a half-written file would
// show up as a broken game. Everything is written under a hidden temporary
// name first and moved into place only once it is complete.
package install

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jellydn/bloom-app-grout/internal/picture"
	"github.com/jellydn/bloom-app-grout/internal/romm"
)

// Downloader is the part of the RomM client an install needs.
type Downloader interface {
	DownloadContent(ctx context.Context, rom romm.Rom, w io.Writer, onProgress func(done, total int64)) error
}

// Target is where a ROM lands: a file for a single-file ROM, a folder for a
// multi-file one (RomM zips those, with an .m3u when there are discs).
func Target(rom romm.Rom, dir string) string {
	return filepath.Join(dir, rom.ContentName())
}

// Installed reports whether a ROM from a list page is already on the card.
// List pages carry no file list, so this goes by the ROM's file name.
func Installed(rom romm.Rom, dir string) bool {
	if dir == "" || rom.FsName == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, rom.FsName))
	return err == nil
}

// Install downloads rom into dir and returns the path it ended up at.
func Install(ctx context.Context, d Downloader, rom romm.Rom, dir string, onProgress func(done, total int64)) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	target := Target(rom, dir)
	partial := filepath.Join(dir, ".grout-"+strconv.Itoa(rom.ID)+".part")
	defer os.Remove(partial)

	err := WriteSynced(partial, func(w io.Writer) error {
		return d.DownloadContent(ctx, rom, w, onProgress)
	})
	if err != nil {
		return "", err
	}

	if !rom.HasMultipleFiles {
		if err := os.Rename(partial, target); err != nil {
			return "", err
		}
		return target, nil
	}

	staging := filepath.Join(dir, ".grout-"+strconv.Itoa(rom.ID)+".unpack")
	defer os.RemoveAll(staging)
	if err := ExtractZip(partial, staging); err != nil {
		return "", fmt.Errorf("could not unpack the multi-file game: %w", err)
	}
	// A re-download replaces the old copy only once the new one is complete.
	if err := os.RemoveAll(target); err != nil {
		return "", err
	}
	if err := os.Rename(staging, target); err != nil {
		return "", err
	}
	return target, nil
}

// FirmwareDownloader is the part of the RomM client a BIOS install needs.
type FirmwareDownloader interface {
	DownloadFirmware(ctx context.Context, fw romm.Firmware, w io.Writer, onProgress func(done, total int64)) error
}

// FirmwarePath is where a BIOS file lands, or "" when its name is not a plain
// file name. The name comes from the server, and a path in it would write
// outside the BIOS folder.
func FirmwarePath(fw romm.Firmware, dir string) string {
	name := fw.FileName
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		return ""
	}
	return filepath.Join(dir, name)
}

// InstallFirmware downloads one BIOS file into dir. A file already there is
// replaced only once the new copy is complete.
func InstallFirmware(ctx context.Context, d FirmwareDownloader, fw romm.Firmware, dir string, onProgress func(done, total int64)) (string, error) {
	target := FirmwarePath(fw, dir)
	if target == "" {
		return "", fmt.Errorf("the server sent a BIOS file with an unsafe name: %q", fw.FileName)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	partial := filepath.Join(dir, ".grout-bios-"+strconv.Itoa(fw.ID)+".part")
	defer os.Remove(partial)
	err := WriteSynced(partial, func(w io.Writer) error {
		return d.DownloadFirmware(ctx, fw, w, onProgress)
	})
	if err != nil {
		return "", err
	}
	return target, os.Rename(partial, target)
}

// CoverDownloader is the part of the RomM client a cover needs.
type CoverDownloader interface {
	DownloadCover(ctx context.Context, rom romm.Rom, w io.Writer) error
}

// coverSide is the longest side of a saved cover. Bloom draws box art in
// half of a 640 to 1024 pixel wide screen.
const coverSide = 500

// InstallCover saves a game's cover where Bloom's game list looks for box
// art: <system folder>/images/<game>.png. Bloom tries images/<style>/ first,
// for the art style a theme picks, then falls back to images/, so one file
// shows in every style. <game> is the name Bloom lists: the ROM file name
// without its extension, or a multi-file game's folder.
func InstallCover(ctx context.Context, d CoverDownloader, rom romm.Rom, dir string) error {
	var raw bytes.Buffer
	if err := d.DownloadCover(ctx, rom, &raw); err != nil {
		return err
	}
	data, err := picture.Cover(raw.Bytes(), coverSide)
	if err != nil {
		return err
	}
	target := CoverPath(rom, dir)
	imagesDir := filepath.Dir(target)
	if err := os.MkdirAll(imagesDir, 0o755); err != nil {
		return err
	}
	partial := filepath.Join(imagesDir, ".grout-"+strconv.Itoa(rom.ID)+".part")
	defer os.Remove(partial)
	err = WriteSynced(partial, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
	if err != nil {
		return err
	}
	return os.Rename(partial, target)
}

// CoverPath is where InstallCover puts a game's cover. A list-page ROM has no
// file list, so a single-file game is named by fs_name, its file name.
func CoverPath(rom romm.Rom, dir string) string {
	name := rom.FsName
	if !rom.HasMultipleFiles {
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	return filepath.Join(dir, "images", name+".png")
}

// WriteSynced fills a new file and flushes it to the card before closing it.
func WriteSynced(path string, fill func(io.Writer) error) error {
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := fill(file); err != nil {
		file.Close()
		return err
	}
	// FAT cards lose unsynced data on a power cut, and handhelds get switched
	// off right after a download finishes.
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

// ExtractZip unpacks archive into dest, replacing whatever dest held.
func ExtractZip(archive, dest string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()

	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	for _, entry := range reader.File {
		path, err := safeJoin(dest, entry.Name)
		if err != nil {
			return err
		}
		if entry.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := extractFile(entry, path); err != nil {
			return err
		}
	}
	return nil
}

// safeJoin keeps every entry inside dest, so a crafted archive cannot write
// over other files on the card.
func safeJoin(dest, name string) (string, error) {
	path := filepath.Join(dest, name)
	if path != dest && !strings.HasPrefix(path, dest+string(os.PathSeparator)) {
		return "", fmt.Errorf("the archive has an entry outside its folder: %q", name)
	}
	return path, nil
}

func extractFile(entry *zip.File, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	src, err := entry.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	// Keeps the exec bit, which an app update needs for grout-cli on a card
	// that stores file modes.
	dst, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644|entry.Mode().Perm()&0o111)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}
