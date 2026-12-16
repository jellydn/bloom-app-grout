package bloom

import "path/filepath"

// biosSubdirs lists the platforms whose cores look for BIOS files in a
// subfolder of bios/. Everything else goes flat into bios/, which works like
// RetroArch's system folder. Source: bios/README.txt in the Bloom preview.
var biosSubdirs = map[string]string{
	"neo-geo-cd":   "neocd",
	"sharp-x68000": "keropi",
	"pico":         "PICO8",
}

// BiosDir is the folder a platform's BIOS files go in, by its keys.
func BiosDir(biosRoot string, keys ...string) string {
	for _, key := range keys {
		if sub, ok := biosSubdirs[key]; ok {
			return filepath.Join(biosRoot, sub)
		}
	}
	return biosRoot
}
