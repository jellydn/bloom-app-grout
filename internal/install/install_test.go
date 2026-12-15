package install

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/jellydn/bloom-app-grout/internal/romm"
)

type fakeDownloader struct {
	data []byte
	err  error
}

func (f fakeDownloader) DownloadContent(_ context.Context, _ romm.Rom, w io.Writer, onProgress func(int64, int64)) error {
	half := len(f.data) / 2
	w.Write(f.data[:half])
	onProgress(int64(half), int64(len(f.data)))
	if f.err != nil {
		return f.err
	}
	w.Write(f.data[half:])
	onProgress(int64(len(f.data)), int64(len(f.data)))
	return nil
}

func noProgress(int64, int64) {}

func TestFailedDownloadKeepsOldCopyAndLeavesNoPartialFile(t *testing.T) {
	dir := t.TempDir()
	rom := romm.Rom{ID: 7, FsName: "a.gb", Files: []romm.RomFile{{FileName: "a.gb"}}}
	os.WriteFile(filepath.Join(dir, "a.gb"), []byte("old"), 0o644)

	_, err := Install(context.Background(), fakeDownloader{data: []byte("newdata"), err: errors.New("cut")}, rom, dir, noProgress)
	if err == nil {
		t.Fatal("want the download error")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("want only the old file, got %v", entries)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a.gb")); string(got) != "old" {
		t.Fatalf("old copy changed to %q", got)
	}
}

func TestZipEntryOutsideFolderIsRefused(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(t.TempDir(), "evil.zip")
	f, _ := os.Create(archive)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("../../escaped.txt")
	w.Write([]byte("x"))
	zw.Close()
	f.Close()
	data, _ := os.ReadFile(archive)

	rom := romm.Rom{ID: 8, FsName: "Evil", HasMultipleFiles: true, Files: []romm.RomFile{{FileName: "a"}, {FileName: "b"}}}
	if _, err := Install(context.Background(), fakeDownloader{data: data}, rom, dir, noProgress); err == nil {
		t.Fatal("want the archive refused")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escaped.txt")); err == nil {
		t.Fatal("an entry escaped the game folder")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("want nothing left behind, got %v", entries)
	}
}
