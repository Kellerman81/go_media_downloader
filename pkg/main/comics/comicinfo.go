package comics

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/nwaples/rardecode/v2"
)

// ComicInfo.xml, the metadata comic tools (ComicTagger, Mylar, Kavita,
// Komga) write into an archive: series, number, year and often the Comic
// Vine issue, so a tagged file is matched by what it says it is rather
// than by its name.

// ComicInfo is the part of ComicInfo.xml the matching reads.
type ComicInfo struct {
	Series    string `xml:"Series"`
	Number    string `xml:"Number"`
	Volume    string `xml:"Volume"` // a volume number or its start year
	Year      int    `xml:"Year"`
	Publisher string `xml:"Publisher"`
	Web       string `xml:"Web"`
	Notes     string `xml:"Notes"`
	// Manga: "Yes", "YesAndRightToLeft", "No".
	Manga string `xml:"Manga"`
}

// maxComicInfo caps the file read.
const maxComicInfo = 1 << 20

var ErrNoComicInfo = errors.New("no ComicInfo.xml")

// ReadComicInfo reads the ComicInfo.xml of an archive (CBZ, CBR; CB7 with
// the 7z tool).
func ReadComicInfo(ctx context.Context, file string) (*ComicInfo, error) {
	var (
		data []byte
		err  error
	)

	switch kindOf(file) {
	case "cbz":
		data, err = zipComicInfo(file)
	case "cbr":
		data, err = rarComicInfo(file)
	case "cb7":
		data, err = sevenZipPage(ctx, file, "ComicInfo.xml")
	default:
		return nil, ErrNoComicInfo
	}

	if err != nil {
		return nil, err
	}

	if len(data) == 0 {
		return nil, ErrNoComicInfo
	}

	var ci ComicInfo

	if err := xml.Unmarshal(data, &ci); err != nil {
		return nil, err
	}

	ci.Series = strings.TrimSpace(ci.Series)
	ci.Number = strings.TrimSpace(ci.Number)

	return &ci, nil
}

func isComicInfo(name string) bool {
	return strings.EqualFold(path.Base(strings.ReplaceAll(name, "\\", "/")), "ComicInfo.xml")
}

func zipComicInfo(file string) ([]byte, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, err
	}
	defer z.Close()

	items := z.File
	for itemIndex := range items {
		f := items[itemIndex]
		if !isComicInfo(f.Name) {
			continue
		}

		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()

		return io.ReadAll(io.LimitReader(r, maxComicInfo))
	}

	return nil, ErrNoComicInfo
}

func rarComicInfo(file string) ([]byte, error) {
	r, err := rardecode.OpenReader(file)
	if err != nil {
		return nil, err
	}
	defer r.Close()

	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil, ErrNoComicInfo
		}

		if err != nil {
			return nil, err
		}

		if !h.IsDir && isComicInfo(h.Name) {
			return io.ReadAll(io.LimitReader(r, maxComicInfo))
		}
	}
}

var (
	// cvWebRe: "https://comicvine.gamespot.com/batman-1/4000-123456/".
	cvWebRe = regexp.MustCompile(`comicvine\.gamespot\.com/.*?/4000-(\d+)`)
	// cvNotesRe: ComicTagger's "[Issue ID 123456]", Mylar's "[CVDB123456]".
	cvNotesRe = regexp.MustCompile(`(?i)(?:CVDB|Issue ID)\s*(\d+)`)
)

// ComicVineIssueID is the Comic Vine issue the file was tagged from ("" not
// known).
func (ci *ComicInfo) ComicVineIssueID() string {
	if m := cvWebRe.FindStringSubmatch(ci.Web); m != nil {
		return m[1]
	}

	// "Issue ID" only counts when the notes name Comic Vine as the source
	// (ComicTagger also tags from Metron, with other ids).
	notes := strings.ToLower(ci.Notes)
	if m := cvNotesRe.FindStringSubmatch(
		ci.Notes,
	); m != nil &&
		(strings.Contains(notes, "comic vine") || strings.Contains(notes, "cvdb")) {
		return m[1]
	}

	return ""
}

// VolumeYear is the volume's start year when Volume holds one (taggers
// write Comic Vine's start year there), else 0.
func (ci *ComicInfo) VolumeYear() int {
	if y, err := strconv.Atoi(strings.TrimSpace(ci.Volume)); err == nil && y >= 1900 && y <= 2100 {
		return y
	}

	return 0
}
