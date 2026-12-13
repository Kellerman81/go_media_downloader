package main

import (
	"crypto/sha1"
	"encoding/hex"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// download is a download a client was given. It is downloading until
// opt.complete has passed, then complete; complete downloads are written
// to opt.downloads once.
type download struct {
	ID       string    `json:"id"`     // the client's id: nzo_id, NZBID, hash, gid, ...
	Client   string    `json:"client"` // sabnzbd, qbittorrent, ...
	Name     string    `json:"name"`
	Category string    `json:"category"`
	Source   string    `json:"source"` // URL, magnet or "upload"
	Hash     string    `json:"hash"`   // torrent info hash (40 hex)
	Num      int       `json:"num"`    // numeric id (nzbget, transmission)
	Size     int64     `json:"size"`
	Added    time.Time `json:"added"`
	Paused   bool      `json:"paused"`
	Path     string    `json:"path"` // folder of the finished files ("" until written)
	written  bool
}

type downloads struct {
	opt  mockOptions
	mu   sync.Mutex
	list []*download
	next int
}

func newDownloads(opt mockOptions) *downloads { return &downloads{opt: opt, next: 1} }

// add registers a download; name may be empty (taken from the source).
func (d *downloads) add(client, name, category, source string, size int64) *download {
	if name == "" {
		name = nameOfSource(source)
	}

	if size <= 0 {
		size = 1_500_000_000
	}

	d.mu.Lock()
	defer d.mu.Unlock()

	n := d.next
	d.next++

	h := sha1.Sum([]byte(client + "|" + source + "|" + name + "|" + time.Now().String()))
	if ih := infoHashOf(source); ih != "" {
		h = [20]byte{}
		b, _ := hex.DecodeString(ih)
		copy(h[:], b)
	}

	dl := &download{
		Client: client, Name: name, Category: category, Source: source,
		Hash: hex.EncodeToString(h[:]), Num: n, Size: size, Added: time.Now(),
	}
	dl.ID = dl.Hash

	d.list = append(d.list, dl)
	log.Printf("%-12s download added: %s (%s)", client, name, category)

	return dl
}

var btih = regexp.MustCompile(`(?i)urn:btih:([0-9a-f]{40})`)

func infoHashOf(source string) string {
	if m := btih.FindStringSubmatch(source); m != nil {
		return strings.ToLower(m[1])
	}

	return ""
}

// nameOfSource is a release name from a URL or magnet: its dn, title or
// file name.
func nameOfSource(source string) string {
	for _, key := range []string{"dn=", "title=", "name="} {
		if i := strings.Index(source, key); i >= 0 {
			v := source[i+len(key):]
			if j := strings.IndexByte(v, '&'); j >= 0 {
				v = v[:j]
			}

			if v = unescape(v); v != "" {
				return v
			}
		}
	}

	base := source
	if i := strings.IndexByte(base, '?'); i >= 0 {
		base = base[:i]
	}

	base = strings.TrimSuffix(strings.TrimSuffix(filepath.Base(base), ".nzb"), ".torrent")
	if base == "" || base == "." || base == "/" {
		return "Mock.Download"
	}

	return unescape(base)
}

// of returns the downloads of a client, newest last.
func (d *downloads) of(client string) []*download {
	d.mu.Lock()
	defer d.mu.Unlock()

	var out []*download

	for _, dl := range d.list {
		if dl.Client == client {
			out = append(out, dl)
		}
	}

	return out
}

// find is a client's download by id, hash or number.
func (d *downloads) find(client, id string) *download {
	for _, dl := range d.of(client) {
		if strings.EqualFold(dl.ID, id) || strings.EqualFold(dl.Hash, id) || itoa(dl.Num) == id {
			return dl
		}
	}

	return nil
}

// remove drops a client's download.
func (d *downloads) remove(client, id string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()

	for i, dl := range d.list {
		if dl.Client == client &&
			(strings.EqualFold(dl.ID, id) || strings.EqualFold(dl.Hash, id) || itoa(dl.Num) == id) {
			d.list = append(d.list[:i], d.list[i+1:]...)

			return true
		}
	}

	return false
}

// progress is the share done (0..1); a finished download is written out.
func (d *downloads) progress(dl *download) float64 {
	if dl.Paused {
		return 0
	}

	p := float64(time.Since(dl.Added)) / float64(d.opt.complete)
	if p < 1 {
		return p
	}

	d.finish(dl)

	return 1
}

func (d *downloads) done(dl *download) bool { return d.progress(dl) >= 1 }

// left is the bytes still to load, eta the seconds.
func (d *downloads) left(dl *download) (int64, int) {
	p := d.progress(dl)
	rest := time.Duration(float64(d.opt.complete) * (1 - p))

	return int64(float64(dl.Size) * (1 - p)), int(rest.Seconds())
}

// root is the folder the clients report as their download folder.
func (d *downloads) root() string {
	if d.opt.downloads == "" {
		return "/downloads"
	}

	return d.opt.downloads
}

// folder is where a download's files go: <root>/<name>, or
// <root>/<category>/<name> with a category, as the real clients do. A media
// config's data_import path points at <root> or <root>/<category>.
func (d *downloads) folder(dl *download) string {
	if dl.Category == "" {
		return filepath.Join(d.root(), safe(dl.Name))
	}

	return filepath.Join(d.root(), safe(dl.Category), safe(dl.Name))
}

// finish writes the files of a download once: one file named like the
// release, of the kind its name suggests.
func (d *downloads) finish(dl *download) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if dl.written {
		return
	}

	dl.written = true
	dl.Path = d.folder(dl)

	if d.opt.downloads == "" {
		return
	}

	if err := os.MkdirAll(dl.Path, 0o755); err != nil {
		log.Printf("download %s: %v", dl.Name, err)

		return
	}

	ext := extensionFor(dl.Name, dl.Category)
	file := filepath.Join(dl.Path, safe(dl.Name)+ext)

	var err error
	if ext == ".mkv" && d.opt.sample != "" {
		err = copyFile(d.opt.sample, file)
	}

	if ext != ".mkv" || d.opt.sample == "" || err != nil {
		err = os.WriteFile(file, []byte("go_media_downloader mock download: "+dl.Name+"\n"), 0o644)
	}

	if err != nil {
		log.Printf("download %s: %v", dl.Name, err)

		return
	}

	d.backdate(file)
	log.Printf("%-12s download finished: %s", dl.Client, file)
}

// backdate sets a finished file and its folders up to the download root an
// hour back: the organizer skips folders with files modified in the last
// minutes (still being written), which would only delay a test.
func (d *downloads) backdate(file string) {
	old := time.Now().Add(-time.Hour)
	root := filepath.Clean(d.root())

	for p := file; strings.HasPrefix(p, root) && p != root; p = filepath.Dir(p) {
		_ = os.Chtimes(p, old, old)
	}
}

// extensionFor guesses the file type of a release.
func extensionFor(name, category string) string {
	s := strings.ToLower(name + " " + category)

	switch {
	case strings.Contains(s, "audiobook") || strings.Contains(s, "m4b"):
		return ".m4b"
	case strings.Contains(s, "flac"):
		return ".flac"
	case strings.Contains(s, "mp3") || strings.Contains(s, "music") || strings.Contains(s, "audio"):
		return ".mp3"
	case strings.Contains(s, "epub") || strings.Contains(s, "ebook") || strings.Contains(s, "book"):
		return ".epub"
	case strings.Contains(s, "cbz") || strings.Contains(s, "comic"):
		return ".cbz"
	}

	return ".mkv"
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close()

		return err
	}

	return out.Close()
}

var unsafeChars = strings.NewReplacer("/", "_", "\\", "_", "\x00", "", ":", "_")

func safe(s string) string {
	s = strings.TrimSpace(unsafeChars.Replace(s))
	if s == "" || s == "." || s == ".." {
		return "_"
	}

	return s
}
