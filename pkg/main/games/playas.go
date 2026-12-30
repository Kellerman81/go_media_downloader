package games

import (
	"archive/zip"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// Collections of other systems (ScummVM, DREAMM) often hold the DOS
// release of a game: its zip, whole, starts in DOSBox Pure like a DOS
// one. A few hold another system's release (C64 disk images): EmulatorJS
// unpacks that zip in the browser. The same goes for an unpacked game's
// folder. ScummVM games without a DOS program play in ScummVM's browser
// build, Windows programs in Boxedwine; Apple IIGS has no browser player.

// dosHosted are the systems whose zips are played with DOSBox when they hold
// a DOS program.
var dosHosted = map[string]bool{"scummvm": true, "dreamm": true}

// maxDOSZip caps a zip played in DOSBox: the browser holds it in memory.
const maxDOSZip = 768 << 20

// maxWindowsGame caps a game played in Boxedwine, which loads it whole.
const maxWindowsGame = 1 << 30

// notPrograms are DOS programs that aren't the game.
var notPrograms = []string{"install", "setup", "uninst", "dos4gw", "pkunzip", "unzip", "config"}

// imageSystems are the systems recognized by their images in a zip.
var imageSystems = map[string]string{
	".d64": "c64", ".d71": "c64", ".d81": "c64", ".g64": "c64",
	".t64": "c64", ".tap": "c64", ".crt": "c64", ".prg": "c64",
}

var contentSystemCache sync.Map // location|size|mtime -> system id ("" none)

// PlayAs is the system a game is played as in the browser: its own, or DOS
// for a zip or unpacked folder with a DOS program of the dosHosted systems
// (C64 for one with C64 images, Windows for a DREAMM one with a Windows
// program). It isn't Playable when the game can't be played.
func PlayAs(g *database.Game) System {
	sys := SystemByID(g.System)

	// A Windows 3.x game its collection starts in DOSBox: one that doesn't
	// start Windows plays there like DOS games. Windows 3.1 itself crashes
	// EmulatorJS's DOSBox Pure (enhanced mode), so one that does plays in
	// Boxedwine with the program its commands start (without its CD, which
	// Boxedwine can't mount: many only need it to install).
	if l := LaunchOf(g); g.System == "windows" && l != nil {
		switch {
		case !l.Windows && g.FileSize <= maxDOSZip:
			return SystemByID("dos")
		case l.Windows && l.Program != "" && g.FileSize <= maxWindowsGame:
			return sys
		}

		sys.Player = ""

		return sys
	}

	if sys.Player == PlayerBoxedwine && g.FileSize > maxWindowsGame {
		sys.Player = ""
	}

	if sys.EJS != "" || !dosHosted[g.System] {
		return sys
	}

	var (
		name        string
		size, mtime int64
		read        func() contentKinds
	)

	if strings.EqualFold(path.Ext(g.Location), ".zip") {
		st, err := os.Stat(g.Location)
		if err != nil {
			return sys
		}

		name = strings.TrimSuffix(filepath.Base(g.Location), filepath.Ext(g.Location))
		size, mtime = st.Size(), st.ModTime().UnixNano()
		read = func() contentKinds { return zipSystem(g.Location) }
	} else {
		dir := GameDir(g.Location)
		if dir == "" {
			return sys
		}

		name, size, mtime = filepath.Base(dir), g.FileSize, g.FileMtime
		read = func() contentKinds { return dirSystem(dir) }
	}

	// The file name tells the release: "Title (CD Windows).zip" holds DOS
	// installers and tools, not the game.
	tag := platformTag(name)
	notDOS := !strings.Contains(tag, "dos") &&
		(strings.Contains(tag, "windows") || strings.Contains(tag, "macintosh"))

	if notDOS && sys.Player != "" {
		return sys // its own player plays it, no need to look inside
	}

	key := fmt.Sprintf("%s|%d|%d", g.Location, size, mtime)

	v, ok := contentSystemCache.Load(key)
	if !ok {
		v = read()
		contentSystemCache.Store(key, v)
	}

	kinds, _ := v.(contentKinds)
	if notDOS {
		kinds.dos = false
	}

	switch {
	case kinds.dos && size <= maxDOSZip:
		return SystemByID("dos")
	case kinds.images != "":
		return SystemByID(kinds.images)
	case kinds.windows && sys.Player == "":
		// ScummVM plays the Windows releases of its games itself.
		return PlayAs(&database.Game{System: "windows", FileSize: size})
	}

	return sys
}

// playHosts are the systems whose games may also be tried in DOSBox or
// Boxedwine (PlayOptions): their releases are often DOS or Windows ones.
var playHosts = map[string]bool{"windows": true, "dos": true, "scummvm": true, "dreamm": true}

// PlayOptions are the ways a game can be played in the browser: PlayAs
// first (when it plays), then the other players it may start in - DOSBox
// for a zip or unpacked folder, Boxedwine for a Windows-like system,
// ScummVM for a ScummVM game. A choice other than the first is the
// player's own risk: the game may not start there.
func PlayOptions(g *database.Game) []System {
	var out []System

	add := func(s System) {
		if s.Playable() &&
			!slices.ContainsFunc(out, func(o System) bool { return o.Key() == s.Key() }) {
			out = append(out, s)
		}
	}

	add(PlayAs(g))

	if !playHosts[g.System] {
		return out
	}

	zipped := strings.EqualFold(filepath.Ext(g.Location), ".zip")
	if (zipped || GameDir(g.Location) != "") && g.FileSize <= maxDOSZip {
		add(SystemByID("dos"))
	}

	if g.System != "dos" && g.FileSize <= maxWindowsGame {
		add(SystemByID("windows"))
	}

	if g.System == "scummvm" {
		add(SystemByID("scummvm"))
	}

	return out
}

// PlayWith is the game played as the option key as (a PlayOptions Key); ""
// or one not offered is PlayAs.
func PlayWith(g *database.Game, as string) System {
	if as != "" {
		items := PlayOptions(g)
		for itemIndex := range items {
			s := items[itemIndex]
			if s.Key() == as {
				return s
			}
		}
	}

	return PlayAs(g)
}

// contentFile is a file of a zip or folder whose system is looked for.
type contentFile struct {
	name string
	size int64
	open func() (io.ReadCloser, error)
}

// contentKinds is what a game's files hold: a DOS program (a .com or a DOS
// .exe that isn't an installer or a DOS extender), images of a system
// (imageSystems), a Windows program.
type contentKinds struct {
	dos, windows bool
	images       string
}

func contentSystem(files []contentFile) contentKinds {
	var k contentKinds

	for fileIndex := range files {
		f := files[fileIndex]
		name := strings.ToLower(path.Base(f.name))
		ext := path.Ext(name)

		if k.images == "" {
			k.images = imageSystems[ext]
		}

		if !dosProgramName(name) || k.dos && k.windows {
			continue
		}

		if ext == ".com" {
			k.dos = true

			continue
		}

		switch exeKind(f.open) {
		case "dos":
			k.dos = true
		case "windows":
			k.windows = true
		}
	}

	return k
}

func zipSystem(file string) contentKinds {
	z, err := zip.OpenReader(file)
	if err != nil {
		return contentKinds{}
	}
	defer z.Close()

	files := make([]contentFile, 0, len(z.File))
	items := z.File

	for itemIndex := range items {
		f := items[itemIndex]

		files = append(
			files,
			contentFile{name: f.Name, size: int64(f.UncompressedSize64), open: f.Open},
		)
	}

	return contentSystem(files)
}

func dirSystem(dir string) contentKinds {
	paths := gameFiles(dir)

	files := make([]contentFile, 0, len(paths))
	for pathIndex := range paths {
		p := paths[pathIndex]

		files = append(files, contentFile{
			name: filepath.ToSlash(p),
			open: func() (io.ReadCloser, error) { return os.Open(p) },
		})
	}

	return contentSystem(files)
}

// dosProgramName: a lower-case .exe or .com name that may be the game (not
// an installer, extender or hidden file).
func dosProgramName(name string) bool {
	ext := path.Ext(name)

	return (ext == ".exe" || ext == ".com") &&
		!strings.HasPrefix(name, "_") && !strings.HasPrefix(name, "._") &&
		!hasAnyPrefix(name, notPrograms)
}

// platformTag is the lower-case last "(...)" of a name without extension.
func platformTag(name string) string {
	if !strings.HasSuffix(name, ")") {
		return ""
	}

	if i := strings.LastIndex(name, "("); i >= 0 {
		return strings.ToLower(name[i+1 : len(name)-1])
	}

	return ""
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for prefixeIndex := range prefixes {
		p := prefixes[prefixeIndex]
		if strings.HasPrefix(s, p) {
			return true
		}
	}

	return false
}

func isDOSExeFile(p string) bool {
	return exeKind(func() (io.ReadCloser, error) { return os.Open(p) }) == "dos"
}

// exeKind is "windows" for an MZ program with a Windows (PE, NE) header,
// "dos" for another MZ program (LE/LX: DOS extender programs, DOS/4GW),
// else "".
func exeKind(open func() (io.ReadCloser, error)) string {
	r, err := open()
	if err != nil {
		return ""
	}
	defer r.Close()

	head := make([]byte, 64<<10)

	n, _ := io.ReadFull(r, head)

	head = head[:n]

	if n < 0x40 || string(head[:2]) != "MZ" && string(head[:2]) != "ZM" {
		return ""
	}

	off := int(binary.LittleEndian.Uint32(head[0x3c:]))
	if off <= 0 || off+2 > n {
		return "dos" // no new header: plain DOS
	}

	switch string(head[off : off+2]) {
	case "PE", "NE":
		return "windows"
	}

	return "dos"
}
