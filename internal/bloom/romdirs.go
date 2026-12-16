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
	"slices"
)

// platformTags maps RomM platform slugs to Bloom tags, best first. Several
// RomM platforms share an emulator in Bloom (Famicom Disk System runs on the
// Famicom core), and Bloom keeps regional twins of some systems (GEN and MD),
// so the first tag with a folder on the card wins.
//
// A RomM platform is looked up by its keys, most specific first: its fs_slug,
// then its slug. RomM can give two platforms one slug, such as both "arcade"
// platforms of a server with FBNeo and MAME sets; only fs_slug tells them apart.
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
	// names lists the system folders, in the order the card returns them.
	names []string
	// overrides maps a RomM slug to a folder the player chose, for systems
	// the table does not know or games kept elsewhere. An empty name means
	// the player chose not to download that platform.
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
		// Only tagged folders: the tag picks the emulator, so Bloom cannot
		// play a game in any other folder.
		if m := tagPattern.FindStringSubmatch(entry.Name()); m != nil {
			dirs.byTag[m[1]] = entry.Name()
			dirs.names = append(dirs.names, entry.Name())
		}
	}
	return dirs, nil
}

// Folders lists the system folders a platform can be mapped to.
func (d *RomDirs) Folders() []string {
	return d.names
}

// Has reports whether name is one of the system folders.
func (d *RomDirs) Has(name string) bool {
	return slices.Contains(d.names, name)
}

// For returns the folder a platform's games go in, or "" when they have no
// place on the card. Folders are never created here: Bloom ships a folder for
// every system it can play, so a missing one means a game would not run.
func (d *RomDirs) For(keys ...string) string {
	if name, mapped := d.Mapped(keys...); mapped {
		// A mapped folder renamed or deleted since is not silently swapped
		// for another; the mapping screen shows it as missing.
		if d.Has(name) {
			return filepath.Join(d.root, name)
		}
		return ""
	}
	if name := d.Automatic(keys...); name != "" {
		return filepath.Join(d.root, name)
	}
	return ""
}

// Automatic is the folder a platform gets without a mapping, or "". The
// first key the table knows decides, even when none of its folders exist.
func (d *RomDirs) Automatic(keys ...string) string {
	for _, key := range keys {
		tags, known := platformTags[key]
		if !known {
			continue
		}
		for _, tag := range tags {
			if name, ok := d.byTag[tag]; ok {
				return name
			}
		}
		return ""
	}
	return ""
}

// Mapped returns the player's choice for a platform: a folder name, "" for
// "don't download", and ok false when the platform uses Automatic. Mappings
// saved before fs_slug keys were used are found by slug.
func (d *RomDirs) Mapped(keys ...string) (name string, ok bool) {
	for _, key := range keys {
		if name, ok = d.overrides[key]; ok {
			return name, true
		}
	}
	return "", false
}

// Tag returns the tag of the folder a platform maps to, for short labels.
func (d *RomDirs) Tag(keys ...string) string {
	dir := d.For(keys...)
	if dir == "" {
		return ""
	}
	if tag := TagOf(dir); tag != "" {
		return tag
	}
	return filepath.Base(dir)
}
