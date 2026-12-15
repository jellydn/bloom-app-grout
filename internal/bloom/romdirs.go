// Package bloom knows how Bloom lays out its ROM folders.
//
// Bloom ships one folder per system it can run, named "<Name> (<TAG>)", such
// as "roms/Game Boy Advance (GBA)". The tag in brackets picks the emulator; the
// name is only for people and may be renamed. So a RomM platform maps to a tag,
// and the folder is found by its tag, never by its full name.
package bloom

import (
	"os"
	"path/filepath"
	"regexp"
)

// platformTags maps RomM platform slugs to Bloom tags, best first. Several
// RomM platforms share an emulator in Bloom (Famicom Disk System runs on the
// Famicom core), and Bloom keeps regional twins of some systems (GEN and MD),
// so the first tag with a folder on the card wins.
//
// The tags are the folders shipped in the 2026-12-06 Bloom preview images.
var platformTags = map[string][]string{
	"acpc":                 {"CPC"},
	"amiga":                {"AMIGA"},
	"arcade":               {"ARCADE", "FBN", "MAME"},
	"atari2600":            {"A26"},
	"atari5200":            {"A52"},
	"atari7800":            {"A78"},
	"atari800":             {"A800"},
	"colecovision":         {"COLECO"},
	"doom":                 {"DOOM"},
	"dos":                  {"DOS"},
	"famicom":              {"FC", "NES"},
	"fbneo":                {"FBN", "ARCADE"},
	"fds":                  {"FC", "NES"},
	"g-and-w":              {"GW"},
	"gamegear":             {"GG"},
	"gb":                   {"GB"},
	"gba":                  {"GBA"},
	"gbc":                  {"GBC"},
	"genesis":              {"GEN", "MD"},
	"intellivision":        {"INT"},
	"lynx":                 {"LYNX"},
	"mame":                 {"MAME", "ARCADE"},
	"msx":                  {"MSX"},
	"nds":                  {"NDS"},
	"neo-geo-cd":           {"NEOGEOCD"},
	"neo-geo-pocket":       {"NGP"},
	"neo-geo-pocket-color": {"NGPC"},
	"neogeoaes":            {"NEOGEO"},
	"neogeomvs":            {"NEOGEO"},
	"nes":                  {"NES", "FC"},
	"pico":                 {"PICO8"},
	"pokemon-mini":         {"PKM"},
	"psx":                  {"PSX"},
	"sega32":               {"32X"},
	"segacd":               {"SEGACD", "MEGACD"},
	"sfam":                 {"SFC", "SNES"},
	"sg1000":               {"SG1000"},
	"sharp-x68000":         {"X68"},
	"sms":                  {"SMS"},
	"snes":                 {"SNES", "SFC"},
	"supergrafx":           {"SGFX"},
	"supervision":          {"WSV"},
	"tg16":                 {"TG16", "PCE"},
	"turbografx-cd":        {"TGCD", "PCECD"},
	"vectrex":              {"VEC"},
	"virtualboy":           {"VB"},
	"wonderswan":           {"WS"},
	"wonderswan-color":     {"WSC"},
	"zxs":                  {"ZXS"},
}

var tagPattern = regexp.MustCompile(`\(([^()]+)\)\s*$`)

// RomDirs is the set of system folders found under one roms path.
type RomDirs struct {
	root  string
	byTag map[string]string
	// overrides maps a RomM slug to a folder name under root, for systems the
	// table does not know or a user who keeps games elsewhere.
	overrides map[string]string
}

// ScanRomDirs reads the system folders under root. A missing root is not an
// error: it only means no platform has a folder yet.
func ScanRomDirs(root string, overrides map[string]string) (*RomDirs, error) {
	dirs := &RomDirs{root: root, byTag: map[string]string{}, overrides: overrides}
	entries, err := os.ReadDir(root)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if m := tagPattern.FindStringSubmatch(entry.Name()); m != nil {
			dirs.byTag[m[1]] = entry.Name()
		}
	}
	return dirs, nil
}

// For returns the folder a platform's games go in, or "" when Bloom has no
// folder for it. Folders are never created here: Bloom ships a folder for
// every system it can play, so a missing one means a game would not run.
func (d *RomDirs) For(slug string) string {
	if name, ok := d.overrides[slug]; ok && name != "" {
		return filepath.Join(d.root, name)
	}
	for _, tag := range platformTags[slug] {
		if name, ok := d.byTag[tag]; ok {
			return filepath.Join(d.root, name)
		}
	}
	return ""
}

// Tag returns the tag of the folder a platform maps to, for short labels.
func (d *RomDirs) Tag(slug string) string {
	dir := d.For(slug)
	if dir == "" {
		return ""
	}
	if m := tagPattern.FindStringSubmatch(filepath.Base(dir)); m != nil {
		return m[1]
	}
	return filepath.Base(dir)
}
