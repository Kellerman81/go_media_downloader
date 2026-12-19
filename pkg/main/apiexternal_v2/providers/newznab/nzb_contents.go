package newznab

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"golang.org/x/text/encoding/htmlindex"
)

// NZBContents is what an NZB file holds: its total size (the segments'
// bytes) and the names of its files (from their subjects).
type NZBContents struct {
	Size  int64
	Files []string
}

// subjectNameRe finds the quoted file name of an NZB file subject
// (`[01/10] - "name.part01.rar" yEnc (1/50)`).
var subjectNameRe = regexp.MustCompile(`"([^"]+\.[A-Za-z0-9]{1,5})"`)

// ParseNZBContents reads an NZB document.
func ParseNZBContents(r io.Reader) (NZBContents, error) {
	var out NZBContents

	dec := xml.NewDecoder(r)

	dec.Strict = false
	// NZBs often declare ISO-8859-1 (or windows-1252).
	dec.CharsetReader = func(label string, in io.Reader) (io.Reader, error) {
		if e, err := htmlindex.Get(label); err == nil {
			return e.NewDecoder().Reader(in), nil
		}

		return in, nil
	}

	sawNZB := false

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return out, err
		}

		el, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}

		switch el.Name.Local {
		case "nzb":
			sawNZB = true
		case "file":
			items := el.Attr
			for itemIndex := range items {
				a := items[itemIndex]
				if a.Name.Local == "subject" {
					out.Files = append(out.Files, subjectFileName(a.Value))
				}
			}

		case "segment":
			values := el.Attr
			for valueIndex := range values {
				a := values[valueIndex]
				if a.Name.Local == "bytes" {
					var n int64

					for _, c := range a.Value {
						if c < '0' || c > '9' {
							n = 0
							break
						}

						n = n*10 + int64(c-'0')
					}

					out.Size += n
				}
			}
		}
	}

	if !sawNZB {
		return out, errors.New("not an NZB document")
	}

	return out, nil
}

// subjectFileName is the file name an NZB subject names (the subject when
// it quotes none).
func subjectFileName(subject string) string {
	if m := subjectNameRe.FindStringSubmatch(subject); m != nil {
		return m[1]
	}

	return strings.TrimSpace(subject)
}

// FetchNZB downloads an NZB of the indexer and reads its contents.
func (p *Provider) FetchNZB(ctx context.Context, requestURL string) (NZBContents, error) {
	var (
		out  NZBContents
		perr error
	)

	err := p.DownloadClient.MakeRequestWithGracePeriod(ctx, http.MethodGet, requestURL, nil, nil,
		func(resp *http.Response) error {
			out, perr = ParseNZBContents(io.LimitReader(resp.Body, 64<<20))

			return perr
		}, 60*time.Second)

	return out, err
}
