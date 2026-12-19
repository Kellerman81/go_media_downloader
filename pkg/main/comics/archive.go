package comics

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/nwaples/rardecode/v2"
)

// The archives of a collection: CBZ (zip), CBR (rar) and CB7 (7-Zip, with
// the 7z tool of [general]). The kind comes from the file's first bytes:
// many CBR files are zips and the other way round.

// ErrNoPage: the archive has no such page.
var ErrNoPage = errors.New("no such page")

// maxPage caps one page read into memory.
const maxPage = 64 << 20

var pageExts = []string{".jpg", ".jpeg", ".png", ".gif", ".webp", ".avif", ".bmp", ".jxl"}

// isPage reports whether an archive entry is a page (an image, not in a
// hidden or macOS folder).
func isPage(name string) bool {
	n := strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	if strings.HasPrefix(n, "__macosx/") || strings.Contains(n, "/.") ||
		strings.HasPrefix(path.Base(n), ".") {
		return false
	}

	return slices.Contains(pageExts, path.Ext(n))
}

// kindOf is the archive kind by its first bytes ("" none of them).
func kindOf(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()

	head := make([]byte, 6)
	if _, err := io.ReadFull(f, head); err != nil {
		return ""
	}

	switch {
	case bytes.HasPrefix(head, []byte("PK")):
		return "cbz"
	case bytes.HasPrefix(head, []byte("Rar!")):
		return "cbr"
	case bytes.HasPrefix(head, []byte{'7', 'z', 0xBC, 0xAF, 0x27, 0x1C}):
		return "cb7"
	}

	return ""
}

// naturalLess sorts page names with their numbers as numbers (page2
// before page10).
func naturalLess(a, b string) int {
	for a != "" && b != "" {
		ra, rb := []rune(a), []rune(b)
		if unicode.IsDigit(ra[0]) && unicode.IsDigit(rb[0]) {
			na, ia := leadingNumber(a)
			nb, ib := leadingNumber(b)

			if na != nb {
				if na < nb {
					return -1
				}

				return 1
			}

			a, b = a[ia:], b[ib:]

			continue
		}

		ca, cb := unicode.ToLower(ra[0]), unicode.ToLower(rb[0])
		if ca != cb {
			if ca < cb {
				return -1
			}

			return 1
		}

		a, b = a[len(string(ra[0])):], b[len(string(rb[0])):]
	}

	return len(a) - len(b)
}

func leadingNumber(s string) (uint64, int) {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}

	n, _ := strconv.ParseUint(s[:min(i, 18)], 10, 64)

	return n, i
}

// pageCache keeps the page lists of the archives read lately.
var pageCache struct {
	sync.Mutex
	m map[string]pageList
}

type pageList struct {
	mtime time.Time
	pages []string
}

// Pages are the pages of an archive in reading order.
func Pages(ctx context.Context, file string) ([]string, error) {
	st, err := os.Stat(file)
	if err != nil {
		return nil, err
	}

	pageCache.Lock()

	if l, ok := pageCache.m[file]; ok && l.mtime.Equal(st.ModTime()) {
		pageCache.Unlock()

		return l.pages, nil
	}

	pageCache.Unlock()

	var pages []string

	switch kindOf(file) {
	case "cbz":
		pages, err = zipPages(file)
	case "cbr":
		pages, err = rarPages(file)
	case "cb7":
		pages, err = sevenZipPages(ctx, file)
	default:
		return nil, fmt.Errorf("%s: not a comic archive", path.Base(file))
	}

	if err != nil {
		return nil, err
	}

	slices.SortFunc(pages, naturalLess)

	pageCache.Lock()

	if pageCache.m == nil || len(pageCache.m) > 200 {
		pageCache.m = make(map[string]pageList)
	}

	pageCache.m[file] = pageList{mtime: st.ModTime(), pages: pages}
	pageCache.Unlock()

	return pages, nil
}

// Page reads page n (0-based) of an archive.
func Page(ctx context.Context, file string, n int) ([]byte, string, error) {
	pages, err := Pages(ctx, file)
	if err != nil {
		return nil, "", err
	}

	if n < 0 || n >= len(pages) {
		return nil, "", ErrNoPage
	}

	name := pages[n]

	var b []byte

	switch kindOf(file) {
	case "cbz":
		b, err = zipPage(file, name)
	case "cbr":
		b, err = rarPage(file, name)
	case "cb7":
		b, err = sevenZipPage(ctx, file, name)
	}

	return b, name, err
}

func zipPages(file string) ([]string, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, err
	}
	defer z.Close()

	var out []string

	items := z.File
	for itemIndex := range items {
		f := items[itemIndex]
		if !f.FileInfo().IsDir() && isPage(f.Name) {
			out = append(out, f.Name)
		}
	}

	return out, nil
}

func zipPage(file, name string) ([]byte, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, err
	}
	defer z.Close()

	items := z.File
	for itemIndex := range items {
		f := items[itemIndex]
		if f.Name != name {
			continue
		}

		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()

		return io.ReadAll(io.LimitReader(r, maxPage))
	}

	return nil, ErrNoPage
}

func rarPages(file string) ([]string, error) {
	r, err := rardecode.OpenReader(file)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	var out []string

	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return out, nil
		}

		if err != nil {
			return out, err
		}

		if !h.IsDir && isPage(h.Name) {
			out = append(out, h.Name)
		}
	}
}

func rarPage(file, name string) ([]byte, error) {
	r, err := rardecode.OpenReader(file)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil, ErrNoPage
		}

		if err != nil {
			return nil, err
		}

		if h.Name == name {
			return io.ReadAll(io.LimitReader(r, maxPage))
		}
	}
}

// sevenZip is the 7z tool of [general] (archive extraction).
func sevenZip() (string, error) {
	if g := config.GetSettingsGeneral(); g != nil && g.SevenZipPath != "" {
		return g.SevenZipPath, nil
	}

	if p, err := exec.LookPath("7z"); err == nil {
		return p, nil
	}

	return "", errors.New("CB7 comics need the 7z tool (seven_zip_path)")
}

func sevenZipPages(ctx context.Context, file string) ([]string, error) {
	tool, err := sevenZip()
	if err != nil {
		return nil, err
	}

	out, err := exec.CommandContext(ctx, tool, "l", "-slt", "-ba", file).Output()
	if err != nil {
		return nil, fmt.Errorf("7z: %w", err)
	}

	var pages []string

	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		if p, ok := strings.CutPrefix(sc.Text(), "Path = "); ok && isPage(p) {
			pages = append(pages, p)
		}
	}

	return pages, nil
}

func sevenZipPage(ctx context.Context, file, name string) ([]byte, error) {
	tool, err := sevenZip()
	if err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, tool, "e", "-so", file, name)

	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("7z: %w", err)
	}

	return out[:min(len(out), maxPage)], nil
}
