// Package games is the games category: it scans the [[media.games]]
// collections (a ROM folder with one subfolder per system, and folders of
// zipped DOS, Windows and other games) into the games table, reads title,
// region, year and flags from the file names, and finds covers.
package games

import "strings"

// System is a game system: its folder names, what plays it in the browser
// (an EmulatorJS core or another player; neither: download only) and its
// title.
type System struct {
	ID    string // the games.system value
	Title string
	EJS   string // EmulatorJS EJS_core ("" none)
	// Player is a browser player other than EmulatorJS: PlayerScummVM or
	// PlayerBoxedwine ("" none).
	Player string
	// Threads: the core needs SharedArrayBuffer (cross-origin isolated page).
	Threads bool
}

// The browser players besides EmulatorJS (webplayers.go).
const (
	PlayerScummVM   = "scummvm"
	PlayerBoxedwine = "boxedwine"
)

// Playable reports whether the system plays in the browser.
func (s System) Playable() bool { return s.EJS != "" || s.Player != "" }

// systems are the known systems; aliases maps other folder names to them.
var systems = []System{
	{ID: "nes", Title: "Nintendo Entertainment System", EJS: "nes"},
	{ID: "snes", Title: "Super Nintendo", EJS: "snes"},
	{ID: "n64", Title: "Nintendo 64", EJS: "n64"},
	{ID: "gb", Title: "Game Boy", EJS: "gb"},
	{ID: "gbc", Title: "Game Boy Color", EJS: "gb"},
	{ID: "gba", Title: "Game Boy Advance", EJS: "gba"},
	{ID: "nds", Title: "Nintendo DS", EJS: "nds"},
	{ID: "vb", Title: "Virtual Boy", EJS: "vb"},
	{ID: "psx", Title: "PlayStation", EJS: "psx"},
	{ID: "psp", Title: "PlayStation Portable", EJS: "psp", Threads: true},
	{ID: "segaMS", Title: "Sega Master System", EJS: "segaMS"},
	{ID: "segaSG", Title: "Sega SG-1000", EJS: "segaMS"},
	{ID: "segaMD", Title: "Sega Mega Drive / Genesis", EJS: "segaMD"},
	{ID: "segaGG", Title: "Sega Game Gear", EJS: "segaGG"},
	{ID: "segaCD", Title: "Sega Mega-CD", EJS: "segaCD"},
	{ID: "sega32x", Title: "Sega 32X", EJS: "sega32x"},
	{ID: "segaSaturn", Title: "Sega Saturn", EJS: "segaSaturn"},
	{ID: "atari2600", Title: "Atari 2600", EJS: "atari2600"},
	{ID: "atari5200", Title: "Atari 5200", EJS: "atari5200"},
	{ID: "atari7800", Title: "Atari 7800", EJS: "atari7800"},
	{ID: "lynx", Title: "Atari Lynx", EJS: "lynx"},
	{ID: "jaguar", Title: "Atari Jaguar", EJS: "jaguar"},
	{ID: "3do", Title: "3DO", EJS: "3do"},
	{ID: "arcade", Title: "Arcade", EJS: "arcade"},
	{ID: "pce", Title: "PC Engine / TurboGrafx-16", EJS: "pce"},
	{ID: "pcfx", Title: "PC-FX", EJS: "pcfx"},
	{ID: "ngp", Title: "Neo Geo Pocket", EJS: "ngp"},
	{ID: "ws", Title: "WonderSwan", EJS: "ws"},
	{ID: "coleco", Title: "ColecoVision", EJS: "coleco"},
	{ID: "amiga", Title: "Amiga", EJS: "amiga"},
	{ID: "c64", Title: "Commodore 64", EJS: "c64"},
	{ID: "dos", Title: "DOS", EJS: "dos", Threads: true},
	{ID: "msx", Title: "MSX"},
	{ID: "vectrex", Title: "Vectrex"},
	{ID: "odyssey2", Title: "Magnavox Odyssey²"},
	{ID: "doom", Title: "Doom (WADs)"},
	{ID: "windows", Title: "Windows", Player: PlayerBoxedwine, Threads: true},
	{ID: "scummvm", Title: "ScummVM", Player: PlayerScummVM},
}

var aliases = map[string]string{
	"famicom":        "nes",
	"sfc":            "snes",
	"supernintendo":  "snes",
	"gameboy":        "gb",
	"gameboycolor":   "gbc",
	"gameboyadvance": "gba",
	"ps1":            "psx",
	"playstation":    "psx",
	"mastersystem":   "segaMS",
	"sms":            "segaMS",
	"sg1000":         "segaSG",
	"megadrive":      "segaMD",
	"genesis":        "segaMD",
	"md":             "segaMD",
	"gamegear":       "segaGG",
	"gg":             "segaGG",
	"segacd":         "segaCD",
	"megacd":         "segaCD",
	"32x":            "sega32x",
	"saturn":         "segaSaturn",
	"fbneo":          "arcade",
	"mame":           "arcade",
	"pcengine":       "pce",
	"tg16":           "pce",
	"turbografx16":   "pce",
	"ngpc":           "ngp",
	"wonderswan":     "ws",
	"wsc":            "ws",
	"colecovision":   "coleco",
	"virtualboy":     "vb",
	"win3x":          "windows",
	"win9x":          "windows",
	"exowin3x":       "windows",
	"exowin9x":       "windows",
	"exodos":         "dos",
	"exoscummvm":     "scummvm",
}

// SystemOf is the system of a folder name ("" for an unknown one).
func SystemOf(folder string) *System {
	key := strings.ToLower(strings.NewReplacer(" ", "", "-", "", "_", "").Replace(folder))
	if a, ok := aliases[key]; ok {
		key = strings.ToLower(a)
	}

	for i := range systems {
		if strings.ToLower(systems[i].ID) == key {
			return &systems[i]
		}
	}

	return nil
}

// SystemByID is a system by its games.system value; an unknown one is
// returned as a download-only system of that name.
func SystemByID(id string) System {
	for _, s := range systems {
		if s.ID == id {
			return s
		}
	}

	return System{ID: id, Title: id}
}

// Systems are the known systems.
func Systems() []System { return systems }
