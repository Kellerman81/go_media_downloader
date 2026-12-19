package games

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// launchGame writes a collection folder with a zipped game (top folder top)
// and its launch config, and returns the game.
func launchGame(
	t *testing.T,
	dir, name, top, autoexec string,
	files map[string][]byte,
) *database.Game {
	t.Helper()

	z := filepath.Join(dir, name+".zip")
	in := make(map[string][]byte, len(files))
	for n, b := range files {
		in[top+"/"+n] = b
	}

	writeZip(t, z, in)

	conf := filepath.Join(dir, "!win3x", top, "dosbox.conf")
	if err := os.MkdirAll(filepath.Dir(conf), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(
		conf,
		[]byte("[dosbox]\r\nmemsize=32\r\n[autoexec]\r\n"+autoexec),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	st, _ := os.Stat(z)

	return &database.Game{
		System:    "windows",
		Location:  z,
		FileSize:  st.Size(),
		FileMtime: st.ModTime().Unix(),
	}
}

// TestLaunchOf: the launch config of a game is found by its zip's top
// folder; it tells whether Windows starts (and which program), and whether
// a CD is mounted. A DOS start plays in DOSBox, a Windows one in Boxedwine
// with that program first (also with a CD); an unpacked game is found by
// its marker's top folder, or by the launch folder's .bat name.
func TestLaunchOf(t *testing.T) {
	dir := t.TempDir()

	dos := launchGame(
		t,
		dir,
		"Dalmatians (1997)",
		"101Dalma",
		"mount c .\\eXoWin3x\\101Dalma\\\r\n@imgmount d .\\eXoWin3x\\101Dalma\\cd\\101.img -t iso\r\n@c:\r\n@cd disney\\escape\r\n@101\r\nexit\r\n",
		map[string][]byte{"DISNEY/ESCAPE/101.EXE": exe(""), "cd/101.img": {1}},
	)
	win := launchGame(
		t,
		dir,
		"3D Maze (1991)",
		"3DMaze",
		"mount c .\\eXoWin3x\\3DMaze \r\n#imgmount d .\\eXoWin3x\\3DMaze\\cd\\cd.cue -t cdrom\r\nc:\r\n@cd 3DMaze\r\n@win runexit .\\cd\\3dmaze\r\nexit\r\n",
		map[string][]byte{
			"WINDOWS/WIN.COM":             exe(""),
			"WINDOWS/SYSTEM/WAVMIX16.DLL": {1},
			"cd/3DMAZE.EXE":               exe("NE"),
			"cd/HELP.EXE":                 exe("NE"),
		},
	)
	cd := launchGame(
		t,
		dir,
		"Arcade (1994)",
		"aliarca",
		"mount c .\\eXoWin3x\\aliarca\r\nimgmount d .\\eXoWin3x\\aliarca\\cd\\cd.cue -t cdrom\r\nc:\r\n@win runexit c:\\aarcade\\aarcade.exe\r\nexit\r\n",
		map[string][]byte{"WINDOWS/WIN.COM": exe(""), "aarcade/aarcade.exe": exe("NE")},
	)

	// The commands call a menu (run.bat) whose choices start Windows: the
	// first one's program; the conf's "cd SimC23x" fails in DOS (C: is that
	// folder).
	menu := launchGame(
		t,
		dir,
		"SimCity 2000 - CD Collection (1993)",
		"SimC23x",
		"mount c .\\eXoWin3x\\SimC23x \r\nimgmount d .\\eXoWin3x\\SimC23x\\cd\\SC2KSEPC.iso -t cdrom \r\nc: \r\n@cd SimC23x \r\n@cls \r\n@call run \r\nexit\r\n",
		map[string][]byte{
			"WINDOWS/WIN.COM":      exe(""),
			"SC2K4WIN/SC2000W.EXE": exe("NE"),
			"SC2K4WIN/SCURKW.EXE":  exe("NE"),
			"cd/SC2KSEPC.iso":      {1},
			"run.bat": []byte(
				"@echo off\r\nchoice /C:123 /N Please Choose:\r\nif errorlevel = 2 goto epi2\r\n:epi1\r\ncd SC2K4WIN\r\nwin sc2000W\r\nCD ..\r\ngoto menu\r\n:epi2\r\ncd SC2K4WIN\r\nwin SCURKW\r\nCD ..\r\n",
			),
		},
	)

	if l := LaunchOf(
		menu,
	); l == nil || !l.Windows || !l.CD ||
		!strings.EqualFold(l.Program, "sc2k4win/sc2000w.exe") {
		t.Fatalf("Windows start from a menu: %+v", l)
	}

	if got := PlayAs(menu); got.Player != PlayerBoxedwine {
		t.Errorf("Windows start from a menu plays as %+v", got)
	}

	if progs := WindowsPrograms(
		menu,
	); len(progs) == 0 ||
		progs[0] != "SimC23x/SC2K4WIN/SC2000W.EXE" {
		t.Errorf("menu programs %v", progs)
	}

	l := LaunchOf(dos)
	if l == nil || l.Top != "101Dalma" || l.Windows || !l.CD {
		t.Fatalf("DOS start: %+v", l)
	}

	if l := LaunchOf(win); l == nil || !l.Windows || l.CD || l.Program != "cd/3dmaze.exe" {
		t.Fatalf("Windows start: %+v", l)
	}

	if l := LaunchOf(cd); l == nil || !l.CD || l.Program != "aarcade/aarcade.exe" {
		t.Fatalf("Windows start with CD: %+v", l)
	}

	if got := PlayAs(dos).ID; got != "dos" {
		t.Errorf("DOS start plays as %q", got)
	}

	if got := PlayAs(win); got.Player != PlayerBoxedwine {
		t.Errorf("Windows start plays as %+v", got)
	}

	if got := PlayAs(cd); got.Player != PlayerBoxedwine {
		t.Errorf("Windows start with CD plays as %+v", got)
	}

	if dirs := WindowsDirs(
		win,
	); !slices.Equal(
		dirs,
		[]string{"3DMaze/WINDOWS/SYSTEM", "3DMaze/WINDOWS"},
	) {
		t.Errorf("Windows folders %v", dirs)
	}

	// Unpacked: by the marker, and (an older marker) by the .bat name.
	markers := []string{"top=aliarca\n", ""}
	for markerIndex := range markers {
		marker := markers[markerIndex]
		u := filepath.Join(dir, "Arcade (1994)")
		os.RemoveAll(u)
		touch(t, filepath.Join(u, "aarcade", "aarcade.exe"))

		if err := os.WriteFile(
			filepath.Join(u, unpackedMarker),
			[]byte(marker),
			0o644,
		); err != nil {
			t.Fatal(err)
		}

		if marker == "" {
			touch(t, filepath.Join(dir, "!win3x", "aliarca", "Arcade (1994).bat"))
		}

		ug := &database.Game{
			System:   "windows",
			Location: filepath.Join(u, "aarcade", "aarcade.exe"),
			FileSize: int64(len(marker)) + 1,
		}
		if l := LaunchOf(ug); l == nil || l.Top != "aliarca" {
			t.Errorf("unpacked (marker %q): %+v", marker, l)
		}
	}

	if progs := WindowsPrograms(win); len(progs) == 0 || progs[0] != "3DMaze/cd/3DMAZE.EXE" {
		t.Errorf("programs %v: the started one first", progs)
	}

	if LaunchOf(
		&database.Game{System: "windows", Location: filepath.Join(t.TempDir(), "x.zip")},
	) != nil {
		t.Error("a launch config without a collection")
	}
}

// TestWriteDOSBoxGame: C: is the zip's top folder, DOSBOX.CONF has the
// commands with C: paths (no C: mount, no exit), a CD folder is (also)
// packed as the zip mounted as D:.
func TestWriteDOSBoxGame(t *testing.T) {
	g := launchGame(
		t,
		t.TempDir(),
		"Hollywood (1997)",
		"Hollywoo",
		"mount c .\\eXoWin3x\\Hollywoo\\\r\nmount d .\\eXoWin3x\\Hollywoo\\cd\\ -t cdrom\r\nc:\r\n@cd mogul\r\n@mogul\r\nexit\r\n",
		map[string][]byte{"MOGUL/MOGUL.EXE": exe(""), "cd/DATA/A.DAT": {1, 2}},
	)

	var buf bytes.Buffer
	if err := WriteDOSBoxGame(&buf, g, LaunchOf(g)); err != nil {
		t.Fatal(err)
	}

	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}

	var names []string

	read := func(f *zip.File) []byte {
		r, _ := f.Open()
		defer r.Close()

		b, _ := io.ReadAll(r)

		return b
	}

	var conf, cd []byte

	items := z.File
	for itemIndex := range items {
		f := items[itemIndex]
		names = append(names, f.Name)

		switch f.Name {
		case "DOSBOX.CONF":
			conf = read(f)
		case dosboxCDZip:
			cd = read(f)
		}
	}

	if !slices.Equal(
		names,
		[]string{"MOGUL/MOGUL.EXE", "cd/DATA/A.DAT", dosboxCDZip, "DOSBOX.CONF"},
	) {
		t.Errorf("files %v", names)
	}

	want := "[dosbox]\r\nmemsize=32\r\n[autoexec]\r\nIMGMOUNT d C:\\GMDCD.ZIP -t zip\r\nc:\r\n@cd mogul\r\n@mogul\r\n"
	if string(conf) != want {
		t.Errorf("conf %q, want %q", conf, want)
	}

	inner, err := zip.NewReader(bytes.NewReader(cd), int64(len(cd)))
	if err != nil || len(inner.File) != 1 || inner.File[0].Name != "DATA/A.DAT" {
		t.Errorf("CD zip: %v", err)
	}
}

// TestAutoexecLine: host paths of the game become C: paths; options and
// other commands stay.
func TestAutoexecLine(t *testing.T) {
	s := &dosboxSetup{}

	cases := map[string]string{
		`@imgmount d ".\eXoWin3x\Game\cd\Disc 1.cue" .\eXoWin3x\Game\cd\d2.cue -t cdrom`: `IMGMOUNT d "C:\cd\Disc 1.cue" C:\cd\d2.cue -t cdrom`,
		`imgmount d .\eXoWin3x\Game\cd\cd.cue -t cdrom`:                                  `IMGMOUNT d C:\cd\cd.cue -t cdrom`,
		`path=C:\;z:\;c:\windows\`:                                                       `path=C:\;z:\;c:\windows\`,
	}

	for in, want := range cases {
		got, ok := s.autoexecLine(in, "Game")
		if !ok || got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}

	if _, ok := s.autoexecLine("exit", "Game"); ok {
		t.Error("exit kept")
	}
}
