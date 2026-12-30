package games

import (
	"archive/zip"
	"bufio"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Collections of Windows 3.x games that run each game in DOSBox (a C:
// drive with Windows 3.1 installed, the CD as an image or a folder) keep a
// game's start commands in a launch folder beside the zips:
// !<name>/<the zip's top folder>/dosbox.conf. Such a game plays in DOSBox
// Pure with those commands: its zip goes as C: with a DOSBOX.CONF made of
// them (core option dosbox_pure_conf=inside); a CD folder goes as a zip in
// it, mounted as the CD drive (DOSBox Pure registers a zip on D: and later
// with MSCDEX).

// dosboxCDZip is the CD folder of a game, packed for DOSBox Pure.
const dosboxCDZip = "GMDCD.ZIP"

// DOSBoxLaunch is a game's DOSBox start: the commands of its launch folder.
type DOSBoxLaunch struct {
	Conf string // the launch folder's dosbox.conf
	Top  string // the zip's top folder (the game's C:)
	// Windows: the commands start Windows 3.1 (win), Program the game in it
	// (a C: path, "/"-separated; "" Windows alone). CD: they mount a CD.
	Windows bool
	Program string
	CD      bool
}

var (
	launchCache     sync.Map // location|size|mtime -> *DOSBoxLaunch (nil: none)
	launchDirsCache sync.Map // collection folder -> launchDirs
)

// launchDirs are the launch folders of a collection folder, read again
// after a while.
type launchDirs struct {
	dirs []string
	read time.Time
}

// LaunchOf is the DOSBox start of a zipped or unpacked game, nil when its
// collection has none for it.
func LaunchOf(g *database.Game) *DOSBoxLaunch {
	src := GameDir(g.Location)
	if src == "" {
		if !strings.EqualFold(filepath.Ext(g.Location), ".zip") {
			return nil
		}

		src = g.Location
	}

	key := fmt.Sprintf("%s|%d|%d", src, g.FileSize, g.FileMtime)
	if v, ok := launchCache.Load(key); ok {
		if l, ok := v.(*DOSBoxLaunch); ok {
			return l
		}
	}

	l := findLaunch(src)
	launchCache.Store(key, l)

	return l
}

// launchFolders are the launch folders (!name) of a collection folder.
func launchFolders(dir string) []string {
	if v, ok := launchDirsCache.Load(dir); ok && time.Since(v.(launchDirs).read) < 10*time.Minute {
		return v.(launchDirs).dirs
	}

	var dirs []string

	entries, _ := os.ReadDir(dir)
	for entryIndex := range entries {
		e := entries[entryIndex]
		if e.IsDir() && strings.HasPrefix(e.Name(), "!") {
			dirs = append(dirs, filepath.Join(dir, e.Name()))
		}
	}

	launchDirsCache.Store(dir, launchDirs{dirs: dirs, read: time.Now()})

	return dirs
}

// findLaunch finds the launch config of a zip or unpacked folder (src) by
// the zip's top folder: read from the zip, from the unpacked folder's
// marker, else by the name of the launch folder's .bat (the zip's name).
func findLaunch(src string) *DOSBoxLaunch {
	launchDirs := launchFolders(filepath.Dir(src))
	if len(launchDirs) == 0 {
		return nil
	}

	top := ""

	if strings.EqualFold(filepath.Ext(src), ".zip") {
		z, err := zip.OpenReader(src)
		if err != nil {
			return nil
		}

		if len(z.File) > 0 {
			top, _, _ = strings.Cut(strings.ReplaceAll(z.File[0].Name, `\`, "/"), "/")
		}

		z.Close()
	} else {
		top = unpackedTop(src)
		if top == "" {
			top = launchByBat(launchDirs, filepath.Base(src))
		}
	}

	if top == "" {
		return nil
	}

	for launchDirIndex := range launchDirs {
		d := launchDirs[launchDirIndex]
		conf := filepath.Join(d, top, "dosbox.conf")

		if !fileExists(conf) {
			continue
		}

		l := &DOSBoxLaunch{Conf: conf, Top: top}
		if s, err := readLaunch(l); err == nil {
			files := launchFileIndex(src, top)
			l.analyze(s.autoexec, "", files, 0)
			files.close()
		}

		return l
	}

	return nil
}

var batIndex sync.Map // launch folder -> batNames

// batNames maps a launch folder's .bat names (lower case, without .bat) to
// their game folders, read again after a while.
type batNames struct {
	names map[string]string
	read  time.Time
}

// launchByBat is the game folder whose .bat is named name (an unpacked
// folder is named like its zip, the .bat too).
func launchByBat(launchDirs []string, name string) string {
	for launchDirIndex := range launchDirs {
		d := launchDirs[launchDirIndex]
		v, ok := batIndex.Load(d)

		if !ok || time.Since(v.(batNames).read) > time.Hour {
			idx := batNames{names: make(map[string]string), read: time.Now()}

			games, _ := os.ReadDir(d)
			for gameIndex := range games {
				gd := games[gameIndex]
				if !gd.IsDir() {
					continue
				}

				files, _ := os.ReadDir(filepath.Join(d, gd.Name()))
				for fileIndex := range files {
					f := files[fileIndex]
					if n := f.Name(); strings.EqualFold(filepath.Ext(n), ".bat") &&
						!strings.EqualFold(n, "install.bat") {
						idx.names[strings.ToLower(strings.TrimSuffix(n, filepath.Ext(n)))] = gd.Name()
					}
				}
			}

			batIndex.Store(d, idx)

			v = idx
		}

		if top := v.(batNames).names[strings.ToLower(name)]; top != "" {
			return top
		}
	}

	return ""
}

// analyze notes from the commands whether they start Windows (and which
// program in it, the first one) and mount a CD. It follows the game's
// batch files the commands call (a menu: "call run", whose choices start
// Windows), from the C: folder cwd; it returns the folder they end in.
func (l *DOSBoxLaunch) analyze(lines []string, cwd string, files *launchFiles, depth int) string {
	for lineIndex := range lines {
		line := lines[lineIndex]
		cmd := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "@"))
		low := strings.ToLower(cmd)
		fields := strings.Fields(cmd)

		switch {
		case len(fields) == 0:
		case strings.HasPrefix(low, "imgmount "):
			l.CD = true
		case low == "c:" || low == `cd \` || low == "cd\\":
			cwd = ""
		case (strings.EqualFold(fields[0], "cd") || strings.EqualFold(fields[0], "chdir")) && len(fields) == 2:
			// A folder that isn't there leaves DOS where it was.
			if dir := joinDOSPath(cwd, fields[1]); files == nil || files.hasDir(dir) {
				cwd = dir
			}

		case strings.EqualFold(fields[0], "win"):
			l.Windows = true

			items := fields[1:]
			for itemIndex := range items {
				a := items[itemIndex]
				if strings.HasPrefix(a, "/") || strings.EqualFold(a, "runexit") {
					continue
				}

				if l.Program == "" {
					l.Program = joinDOSPath(cwd, a)
					if path.Ext(l.Program) == "" {
						l.Program = logger.JoinStrings(l.Program, ".exe")
					}
				}

				break
			}

		case depth < 3 && files != nil:
			name := fields[0]
			if strings.EqualFold(name, "call") && len(fields) > 1 {
				name = fields[1]
			}

			if path.Ext(name) == "" {
				name = logger.JoinStrings(name, ".bat")
			}

			if !strings.EqualFold(path.Ext(name), ".bat") {
				continue
			}

			if b := files.read(joinDOSPath(cwd, name)); b != nil {
				cwd = l.analyze(
					strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n"),
					cwd,
					files,
					depth+1,
				)
			}
		}
	}

	return cwd
}

// launchFiles are the files of a zipped or unpacked game by their C: path
// (lower case, "/"-separated, without the zip's top folder).
type launchFiles struct {
	zip   *zip.ReadCloser
	files map[string]func() (io.ReadCloser, error)
	dirs  map[string]bool
}

// launchFileIndex lists a game's files (nil when they can't be read).
func launchFileIndex(src, top string) *launchFiles {
	g := &launchFiles{
		files: make(map[string]func() (io.ReadCloser, error)),
		dirs:  map[string]bool{"": true},
	}
	prefix := logger.JoinStrings(strings.ToLower(top), "/")

	add := func(name string, open func() (io.ReadCloser, error)) {
		rel := strings.TrimPrefix(strings.ToLower(strings.ReplaceAll(name, `\`, "/")), prefix)

		g.files[rel] = open

		for d := path.Dir(rel); d != "." && d != "/" && !g.dirs[d]; d = path.Dir(d) {
			g.dirs[d] = true
		}
	}

	if strings.EqualFold(filepath.Ext(src), ".zip") {
		z, err := zip.OpenReader(src)
		if err != nil {
			return nil
		}

		g.zip = z

		items := z.File
		for itemIndex := range items {
			f := items[itemIndex]
			if !f.FileInfo().IsDir() {
				add(f.Name, f.Open)
			}
		}

		return g
	}

	_ = filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil //nolint:nilerr // an unreadable entry is skipped
		}

		if rel, err := filepath.Rel(src, p); err == nil {
			add(filepath.ToSlash(rel), func() (io.ReadCloser, error) { return os.Open(p) })
		}

		return nil
	})

	return g
}

func (g *launchFiles) close() {
	if g != nil && g.zip != nil {
		g.zip.Close()
	}
}

func (g *launchFiles) hasDir(dir string) bool { return g.dirs[strings.ToLower(dir)] }

// read is a small file of the game (a batch file); nil when it isn't there.
func (g *launchFiles) read(name string) []byte {
	open := g.files[strings.ToLower(name)]
	if open == nil {
		return nil
	}

	r, err := open()
	if err != nil {
		return nil
	}
	defer r.Close()

	b, _ := io.ReadAll(io.LimitReader(r, 64<<10))

	return b
}

// joinDOSPath is p (absolute C:\..., or relative) from the C: folder cwd,
// "/"-separated without a leading slash.
func joinDOSPath(cwd, p string) string {
	p = strings.ReplaceAll(p, `\`, "/")

	if low := strings.ToLower(p); strings.HasPrefix(low, "c:") {
		return strings.Trim(path.Clean(logger.JoinStrings("/", p[2:])), "/")
	}

	if strings.HasPrefix(p, "/") {
		return strings.Trim(path.Clean(p), "/")
	}

	return strings.Trim(path.Clean(logger.JoinStrings("/", cwd, "/", p)), "/")
}

// dosboxSetup is a launch config made for DOSBox Pure.
type dosboxSetup struct {
	memsize  string
	autoexec []string
	cdDir    string // the game's CD folder ("" none), mounted from dosboxCDZip
}

// readLaunch reads the launch config: memsize and the autoexec lines, with
// the host paths of the game's files made C: paths. Its own C: mount and
// the final exit are left out (C: is the zip; exit would end the
// emulator).
func readLaunch(l *DOSBoxLaunch) (*dosboxSetup, error) {
	f, err := os.Open(l.Conf)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	s := &dosboxSetup{}
	section := ""
	sc := bufio.NewScanner(f)

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		low := strings.ToLower(line)

		if strings.HasPrefix(low, "[") && strings.HasSuffix(low, "]") {
			section = low

			continue
		}

		switch section {
		case "[dosbox]":
			if k, v, ok := strings.Cut(
				line,
				"=",
			); ok &&
				strings.EqualFold(strings.TrimSpace(k), "memsize") {
				s.memsize = strings.TrimSpace(v)
			}

		case "[autoexec]":
			if out, ok := s.autoexecLine(line, l.Top); ok {
				s.autoexec = append(s.autoexec, out)
			}
		}
	}

	return s, sc.Err()
}

// autoexecLine is a launch config's autoexec line for DOSBox Pure (false:
// left out).
func (s *dosboxSetup) autoexecLine(line, top string) (string, bool) {
	cmd := strings.TrimPrefix(line, "@")
	low := strings.ToLower(cmd)
	fields := splitArgs(cmd)

	switch {
	case line == "" || strings.HasPrefix(line, "#") || low == "exit":
		return "", false
	case strings.HasPrefix(low, "mount c ") || strings.HasPrefix(low, "imgmount c "):
		return "", false
	case strings.HasPrefix(low, "mount ") && len(fields) >= 3:
		// A folder as CD: it travels as a zip in the game's zip.
		s.cdDir = strings.Trim(gameRelPath(fields[2], top), `\`)

		return logger.JoinStrings("IMGMOUNT ", fields[1], " C:\\"+dosboxCDZip+" -t zip"), true

	case strings.HasPrefix(low, "imgmount ") && len(fields) >= 3:
		out := []string{"IMGMOUNT", fields[1]}
		opts := false

		items := fields[2:]
		for itemIndex := range items {
			a := items[itemIndex]
			if strings.HasPrefix(a, "-") {
				opts = true
			}

			if !opts {
				a = quoteArg(logger.JoinStrings(`C:\`, strings.TrimLeft(gameRelPath(a, top), `\`)))
			}

			out = append(out, a)
		}

		return logger.JoinStringsSep(out, " "), true
	}

	return line, true
}

// splitArgs splits a command line at spaces, keeping "quoted parts"
// together (without the quotes).
func splitArgs(cmd string) []string {
	var (
		out   []string
		cur   strings.Builder
		quote bool
		inArg bool
	)

	for _, r := range cmd {
		switch {
		case r == '"':
			quote, inArg = !quote, true
		case (r == ' ' || r == '\t') && !quote:
			if !inArg {
				break
			}

			out = append(out, cur.String())
			cur.Reset()

			inArg = false

		default:
			cur.WriteRune(r)

			inArg = true
		}
	}

	if inArg {
		out = append(out, cur.String())
	}

	return out
}

// quoteArg quotes an argument with spaces.
func quoteArg(a string) string {
	if strings.ContainsAny(a, " \t") {
		return logger.JoinStrings(`"`, a, `"`)
	}

	return a
}

// gameRelPath is a host path of the launch config inside the game's
// folder (…\<top>\cd\x.img), relative to it (cd\x.img).
func gameRelPath(p, top string) string {
	p = strings.Trim(strings.ReplaceAll(p, "/", `\`), `"`)

	marker := logger.JoinStrings(`\`, strings.ToLower(top), `\`)
	if i := strings.Index(strings.ToLower(p), marker); i >= 0 {
		return p[i+len(marker):]
	}

	return strings.TrimPrefix(p, `.\`)
}

// conf is the DOSBOX.CONF for DOSBox Pure.
func (s *dosboxSetup) conf() []byte {
	var b strings.Builder

	if s.memsize != "" {
		b.WriteString(logger.JoinStrings("[dosbox]\r\nmemsize=", s.memsize, "\r\n"))
	}

	b.WriteString("[autoexec]\r\n")

	items := s.autoexec
	for itemIndex := range items {
		l := items[itemIndex]
		b.WriteString(logger.JoinStrings(l, "\r\n"))
	}

	return []byte(b.String())
}

// WriteDOSBoxGame writes a game with a launch config as the zip DOSBox Pure
// loads as C: its files, its CD folder (also) as dosboxCDZip, and
// DOSBOX.CONF.
func WriteDOSBoxGame(w io.Writer, g *database.Game, l *DOSBoxLaunch) error {
	setup, err := readLaunch(l)
	if err != nil {
		return err
	}

	t, err := OpenWebTree(g)
	if err != nil {
		return err
	}
	defer t.Close()

	// C: is the zip's top folder; the tree may have taken off more.
	extra := strings.TrimPrefix(t.top, logger.JoinStrings(l.Top, "/"))
	files := make(map[string]contentFile, len(t.files))
	names := make([]string, 0, len(t.files))

	for name, f := range t.files {
		files[logger.JoinStrings(extra, name)] = f
		names = append(names, logger.JoinStrings(extra, name))
	}

	slices.Sort(names)

	zw := zip.NewWriter(w)

	var cd []string

	cdPrefix := logger.JoinStrings(strings.ToLower(strings.ReplaceAll(setup.cdDir, `\`, "/")), "/")

	for nameIndex := range names {
		name := names[nameIndex]
		// The CD folder stays on C: too: start commands use it there.
		if setup.cdDir != "" && strings.HasPrefix(strings.ToLower(name), cdPrefix) {
			cd = append(cd, name)
		}

		if err := copyToZip(zw, name, files[name]); err != nil {
			return err
		}
	}

	if setup.cdDir != "" {
		cw, err := zw.CreateHeader(
			&zip.FileHeader{Name: dosboxCDZip, Method: zip.Store, Modified: time.Now()},
		)
		if err != nil {
			return err
		}

		inner := zip.NewWriter(cw)
		for cdIndex := range cd {
			name := cd[cdIndex]
			if err := copyToZip(inner, name[len(cdPrefix):], files[name]); err != nil {
				return err
			}
		}

		if err := inner.Close(); err != nil {
			return err
		}
	}

	cw, err := zw.CreateHeader(
		&zip.FileHeader{Name: "DOSBOX.CONF", Method: zip.Store, Modified: time.Now()},
	)
	if err != nil {
		return err
	}

	if _, err := cw.Write(setup.conf()); err != nil {
		return err
	}

	return zw.Close()
}

func copyToZip(zw *zip.Writer, name string, f contentFile) error {
	w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store, Modified: time.Now()})
	if err != nil {
		return err
	}

	r, err := f.open()
	if err != nil {
		return err
	}
	defer r.Close()

	_, err = io.Copy(w, r)

	return err
}
