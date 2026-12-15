package bloom

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRomDirsFindsFoldersByTagAndHonoursMappings(t *testing.T) {
	root := t.TempDir()
	// A renamed folder keeps its tag; a folder without a tag is ignored.
	for _, dir := range []string{"My Genesis Games (GEN)", "Famicom (FC)", "Super Nintendo (SNES)", "Game Boy Advance (GBA)", "Downloads"} {
		os.MkdirAll(filepath.Join(root, dir), 0o755)
	}
	os.WriteFile(filepath.Join(root, "Game Boy (GB)"), nil, 0o644) // a file, not a folder

	dirs, err := ScanRomDirs(root, map[string]string{
		"gb-hacks": "Game Boy Advance (GBA)", // a platform the table does not know
		"snes":     "",                       // the player chose not to download it
		"gbc":      "Game Boy Color (GBC)",   // mapped to a folder since deleted
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"genesis":  "My Genesis Games (GEN)",
		"nes":      "Famicom (FC)",          // NES is missing, so its twin is used
		"sfam":     "Super Nintendo (SNES)", // SFC is missing
		"gb-hacks": "Game Boy Advance (GBA)",
		"snes":     "", // skipped, though its folder exists
		"gbc":      "", // not swapped for another folder
		"gb":       "",
		"unknown":  "",
	}
	for slug, want := range cases {
		got := dirs.For(slug)
		if want != "" {
			want = filepath.Join(root, want)
		}
		if got != want {
			t.Errorf("For(%q) = %q, want %q", slug, got, want)
		}
	}
	if tag := dirs.Tag("nes"); tag != "FC" {
		t.Errorf("Tag(nes) = %q, want FC", tag)
	}
	if dirs.Has("Downloads") || !dirs.Has("Famicom (FC)") {
		t.Errorf("only tagged folders can be mapped to: %v", dirs.Folders())
	}
}

func TestRomDirsMissingRootIsEmpty(t *testing.T) {
	dirs, err := ScanRomDirs(filepath.Join(t.TempDir(), "nope"), nil)
	if err != nil || dirs.For("gba") != "" {
		t.Fatalf("got %v, %q", err, dirs.For("gba"))
	}
}
