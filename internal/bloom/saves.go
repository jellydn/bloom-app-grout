package bloom

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// Bloom keeps a game's battery save at <saves>/<library>/<game>.srm, where
// <library> is the libretro core's own name (such as "gpSP" or "mGBA") and
// <game> is the ROM's file name without its last extension. The library name
// is known only once Bloom has loaded the core: it records it in
// config/core_names.txt as "<core>=<library>".

// SaveFile is a battery save found on the card.
type SaveFile struct {
	Path string
	// Stem is the ROM file name the save belongs to, without its extension.
	Stem string
	// Library is the core that wrote it, from its folder name.
	Library string
}

var saveExtensions = map[string]bool{".srm": true, ".sav": true}

// ScanSaves lists the battery saves in every core folder under root. A
// missing root only means no game has saved yet.
func ScanSaves(root string) ([]SaveFile, error) {
	cores, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var saves []SaveFile
	for _, core := range cores {
		if !core.IsDir() || strings.HasPrefix(core.Name(), ".") {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, core.Name()))
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			ext := filepath.Ext(file.Name())
			if file.IsDir() || !saveExtensions[strings.ToLower(ext)] {
				continue
			}
			saves = append(saves, SaveFile{
				Path:    filepath.Join(root, core.Name(), file.Name()),
				Stem:    strings.TrimSuffix(file.Name(), ext),
				Library: core.Name(),
			})
		}
	}
	return saves, nil
}

// SaveDir is the folder a system's new saves go in: its default core from
// _system/emus/<TAG>.cfg, named as Bloom recorded it. It returns "" when the
// core has never run, because only Bloom knows its library name until then.
func SaveDir(sdcard, savesRoot, tag string) string {
	core := readKey(filepath.Join(sdcard, "_system", "emus", tag+".cfg"), "core")
	if core == "" {
		return ""
	}
	library := readKey(filepath.Join(sdcard, "config", "core_names.txt"), core)
	if library == "" || strings.ContainsAny(library, `/\`) {
		return ""
	}
	return filepath.Join(savesRoot, library)
}

// readKey returns the value of key in a "key=value" file, or "".
func readKey(path, key string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		k, v, ok := strings.Cut(scanner.Text(), "=")
		if ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// TagOf returns the tag of a system folder, such as "GBA".
func TagOf(dir string) string {
	if m := tagPattern.FindStringSubmatch(filepath.Base(dir)); m != nil {
		return m[1]
	}
	return ""
}
