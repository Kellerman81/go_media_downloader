package listsources

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// RSSMapping says where an RSS or Atom item keeps what a list needs. A
// field is an element of the item by its name without namespace prefix
// ("title", "link", "guid", "id" for imdb:id), "element@attribute" for an
// attribute ("enclosure@url"); several are separated by commas.
type RSSMapping struct {
	TitleField string // default "title"
	TitleRegex string // on the title: groups "title" and "year" (else group 1 is the title)
	YearField  string // empty: a year in brackets at the end of the title
	ImdbField  string // searched for an IMDb id (tt…); empty: the whole item
	TvdbField  string // its first number is the TVDB id
}

var (
	rssImdbRe      = regexp.MustCompile(`tt\d{7,9}`)
	rssYearRe      = regexp.MustCompile(`\b(1[89]\d\d|20\d\d)\b`)
	rssTitleYearRe = regexp.MustCompile(`^(.*?)\s*[(\[](1[89]\d\d|20\d\d)[)\]]\s*$`)
	rssNumberRe    = regexp.MustCompile(`\d+`)
)

// RSS reads the items of an RSS or Atom feed as list items by the mapping.
func RSS(ctx context.Context, feedURL string, m RSSMapping) ([]Item, error) {
	if strings.TrimSpace(feedURL) == "" {
		return nil, errors.New("rss: the list needs url")
	}

	var titleRe *regexp.Regexp

	if m.TitleRegex != "" {
		var err error

		if titleRe, err = regexp.Compile(m.TitleRegex); err != nil {
			return nil, fmt.Errorf("rss: rss_title_regex: %w", err)
		}
	}

	var items []map[string]string

	err := client("rss").MakeRequestWithHeaders(ctx, http.MethodGet, feedURL, nil, nil,
		func(resp *http.Response) error {
			var err error

			items, err = rssItems(resp.Body)

			return err
		},
		map[string]string{
			"Accept": "application/rss+xml, application/atom+xml, application/xml, text/xml, */*",
		})
	if err != nil {
		return nil, err
	}

	out := make([]Item, 0, len(items))
	for fieldsIndex := range items {
		out = append(out, rssItem(items[fieldsIndex], m, titleRe))
	}

	return out, nil
}

// rssItem maps the fields of one item.
func rssItem(fields map[string]string, m RSSMapping, titleRe *regexp.Regexp) Item {
	var it Item

	title := rssField(fields, m.TitleField, "title")

	switch {
	case titleRe != nil:
		sm := titleRe.FindStringSubmatch(title)
		if sm == nil {
			break
		}

		if i := titleRe.SubexpIndex("title"); i > 0 {
			title = sm[i]
		} else if len(sm) > 1 {
			title = sm[1]
		}

		if i := titleRe.SubexpIndex("year"); i > 0 {
			it.Year, _ = strconv.Atoi(sm[i])
		}

	case m.YearField == "":
		if sm := rssTitleYearRe.FindStringSubmatch(title); sm != nil {
			title = sm[1]
			it.Year, _ = strconv.Atoi(sm[2])
		}
	}

	it.Title = strings.TrimSpace(title)

	if m.YearField != "" {
		if y := rssYearRe.FindString(rssField(fields, m.YearField, "")); y != "" {
			it.Year, _ = strconv.Atoi(y)
		}
	}

	if m.ImdbField != "" {
		it.ImdbID = rssImdbRe.FindString(rssField(fields, m.ImdbField, ""))
	} else {
		for _, v := range fields {
			if id := rssImdbRe.FindString(v); id != "" {
				it.ImdbID = id

				break
			}
		}
	}

	if m.TvdbField != "" {
		it.TvdbID, _ = strconv.Atoi(rssNumberRe.FindString(rssField(fields, m.TvdbField, "")))
	}

	return it
}

// rssField is the first non-empty of the comma-separated fields (def when
// names is empty).
func rssField(fields map[string]string, names, def string) string {
	if strings.TrimSpace(names) == "" {
		names = def
	}

	for name := range strings.SplitSeq(names, ",") {
		name = strings.ToLower(strings.TrimSpace(name))
		if _, local, ok := strings.Cut(name, ":"); ok && !strings.Contains(name, "@") {
			name = local
		}

		if v := strings.TrimSpace(fields[name]); v != "" {
			return v
		}
	}

	return ""
}

// rssItems reads the <item> (RSS) or <entry> (Atom) elements as fields:
// every element below the item by its lower-case local name (with its
// text, the first one counts) and its attributes as "name@attr".
func rssItems(r io.Reader) ([]map[string]string, error) {
	dec := xml.NewDecoder(r)

	dec.Strict = false
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }

	type open struct {
		name string
		text strings.Builder
	}

	var (
		items []map[string]string
		cur   map[string]string
		stack []*open
	)

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			if len(items) > 0 {
				break
			}

			return nil, fmt.Errorf("rss: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			name := strings.ToLower(t.Name.Local)
			if cur == nil {
				if name == "item" || name == "entry" {
					cur = make(map[string]string)
					stack = stack[:0]
				}

				continue
			}

			stack = append(stack, &open{name: name})

			values := t.Attr
			for valueIndex := range values {
				a := values[valueIndex]
				key := logger.JoinStrings(name, "@", strings.ToLower(a.Name.Local))

				if _, ok := cur[key]; !ok {
					cur[key] = a.Value
				}
			}

		case xml.CharData:
			for stackIndex := range stack {
				o := stack[stackIndex]
				o.text.Write(t)
			}

		case xml.EndElement:
			if cur == nil {
				continue
			}

			if len(stack) == 0 {
				items = append(items, cur)
				cur = nil

				continue
			}

			o := stack[len(stack)-1]

			stack = stack[:len(stack)-1]

			v := strings.TrimSpace(o.text.String())
			if v == "" {
				break
			}

			if _, ok := cur[o.name]; !ok {
				cur[o.name] = v
			}
		}
	}

	return items, nil
}
