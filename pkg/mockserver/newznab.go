package main

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// The indexer: Newznab under any "<name>.mock" host registered here
// (indexer.mock, newznab.mock), Torznab (magnet links) under torznab.mock.
// It answers t=caps, t=movie (imdbid), t=tvsearch (tvdbid, season, ep),
// t=search (q) and /rss with releases of the catalog in several
// qualities; a query that fits no catalog title gets releases named after
// the query, so book, music and comic searches find something too. NZB
// links point back here (/getnzb/<guid>.nzb).

func init() {
	register("indexer", func(m *mock, w http.ResponseWriter, r *request) { newznab(m, w, r, false) })
	register("newznab", func(m *mock, w http.ResponseWriter, r *request) { newznab(m, w, r, false) })
	register("torznab", func(m *mock, w http.ResponseWriter, r *request) { newznab(m, w, r, true) })
}

type release struct {
	Name     string
	Size     int64
	Category int
	IMDb     string
	TVDB     int
	Season   int
	Episode  int
}

var qualities = []struct {
	tag  string
	size int64
}{
	{"2160p.UHD.BluRay.x265-MOCK", 22_000_000_000},
	{"1080p.BluRay.x264-MOCK", 9_000_000_000},
	{"1080p.WEB-DL.DDP5.1.H.264-MOCK", 6_000_000_000},
	{"720p.HDTV.x264-MOCK", 3_000_000_000},
	{"German.DL.1080p.WEB.h264-MOCK", 7_000_000_000},
}

func movieReleases(mv *movie) []release {
	out := make([]release, 0, len(qualities))
	for _, q := range qualities {
		out = append(out, release{
			Name: fmt.Sprintf("%s.%d.%s", dotted(mv.Title), mv.Year, q.tag),
			Size: q.size, Category: 2040, IMDb: mv.IMDb,
		})
	}

	return out
}

func episodeReleases(e *episode) []release {
	out := make([]release, 0, len(qualities))
	for _, q := range qualities {
		out = append(out, release{
			Name: fmt.Sprintf("%s.S%02dE%02d.%s", dotted(e.Serie.Title), e.Season, e.Episode, q.tag),
			Size: q.size / 6, Category: 5040, IMDb: e.Serie.IMDb, TVDB: e.Serie.TVDB, Season: e.Season, Episode: e.Episode,
		})
	}

	return out
}

// queryReleases are releases named after a search text in the category
// asked for: one per format of the kind.
func queryReleases(q string, cat int) []release {
	name := dotted(strings.Join(strings.Fields(strings.Trim(q, `"`)), " "))
	if name == "" {
		return nil
	}

	var tags []string

	switch {
	case cat >= 3000 && cat < 4000 && cat != 3030:
		tags = []string{"FLAC-MOCK", "MP3.320-MOCK"}
	case cat == 3030:
		tags = []string{"Audiobook.M4B-MOCK", "Audiobook.MP3-MOCK"}
	case cat == 7030:
		tags = []string{"CBZ-MOCK", "Digital.CBR-MOCK"}
	case cat >= 7000 && cat < 8000:
		tags = []string{"EPUB-MOCK", "PDF-MOCK"}
	case cat >= 1000 && cat < 2000 || cat >= 4000 && cat < 5000:
		tags = []string{"MULTi-MOCK"}
	default:
		tags = []string{"1080p.WEB-DL.H264-MOCK"}
	}

	out := make([]release, 0, len(tags))
	for _, t := range tags {
		out = append(out, release{Name: name + "." + t, Size: 400_000_000, Category: cat})
	}

	return out
}

func newznab(_ *mock, w http.ResponseWriter, r *request, torrent bool) {
	q := r.URL.Query()

	if strings.HasPrefix(r.URL.Path, "/getnzb/") {
		w.Header().Set("Content-Type", "application/x-nzb")
		_, _ = fmt.Fprintf(w, nzbTemplate, esc(q.Get("name")), esc(q.Get("name")))

		return
	}

	cat := 0
	if c := strings.Split(q.Get("cat"), ","); len(c) > 0 {
		cat = atoi(c[0])
	}

	var rels []release

	switch {
	case strings.HasSuffix(r.URL.Path, "/rss"):
		for _, mv := range movies {
			rels = append(rels, movieReleases(mv)[1])
		}

		for _, s := range seriesList {
			eps := s.episodes()
			rels = append(rels, episodeReleases(&eps[len(eps)-1])[1])
		}
	case q.Get("t") == "caps":
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(capsXML))

		return
	case q.Get("t") == "movie" && q.Get("imdbid") != "":
		if mv := movieByIMDb(q.Get("imdbid")); mv != nil {
			rels = movieReleases(mv)
		}
	case q.Get("t") == "tvsearch":
		s := seriesBy(func(s *series) bool { return itoa(s.TVDB) == q.Get("tvdbid") })
		if s == nil && q.Get("q") != "" {
			s = seriesBy(func(s *series) bool { return matches(s.Title, q.Get("q")) })
		}

		if s != nil {
			for _, e := range s.episodes() {
				if (q.Get("season") == "" || atoi(q.Get("season")) == e.Season) &&
					(q.Get("ep") == "" || atoi(q.Get("ep")) == e.Episode) {
					rels = append(rels, episodeReleases(&e)...)
				}
			}
		}
	default:
		text := q.Get("q")

		for _, mv := range movies {
			if text != "" && matches(mv.Title, text) {
				rels = append(rels, movieReleases(mv)...)
			}
		}

		for _, s := range seriesList {
			if text != "" && matches(s.Title, text) {
				for _, e := range s.episodes() {
					rels = append(rels, episodeReleases(&e)[1])
				}
			}
		}

		if len(rels) == 0 && text != "" {
			rels = queryReleases(text, cat)
		}
	}

	if limit := atoi(q.Get("limit")); limit > 0 && len(rels) > limit {
		rels = rels[:limit]
	}

	host := r.Header.Get(hostHeader)
	if host == "" {
		host = r.Host
	}

	w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
	_, _ = w.Write([]byte(rssXML(rels, host, torrent)))
}

func guidOf(name string) string {
	h := sha1.Sum([]byte(name))

	return hex.EncodeToString(h[:])
}

func rssXML(rels []release, host string, torrent bool) string {
	var b strings.Builder

	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:atom="http://www.w3.org/2005/Atom" xmlns:newznab="http://www.newznab.com/DTD/2010/feeds/attributes/" xmlns:torznab="http://torznab.com/schemas/2015/feed">
<channel><title>go_media_downloader mock</title><newznab:response offset="0" total="`)
	b.WriteString(itoa(len(rels)))
	b.WriteString(`"/>`)

	pub := nowFunc().UTC()

	for i, rel := range rels {
		guid := guidOf(rel.Name)
		link := "http://" + host + "/getnzb/" + guid + ".nzb?name=" + url.QueryEscape(rel.Name)
		typ := "application/x-nzb"

		if torrent {
			link = "magnet:?xt=urn:btih:" + guid + "&dn=" + url.QueryEscape(rel.Name)
			typ = "application/x-bittorrent"
		}

		fmt.Fprintf(&b, `<item><title>%s</title><guid isPermaLink="false">%s</guid><link>%s</link><size>%d</size>`+
			`<category>%d</category><pubDate>%s</pubDate><enclosure url="%s" length="%d" type="%s"/>`,
			esc(rel.Name), guid, esc(link), rel.Size, rel.Category,
			pub.Add(-timeHours(i)).Format("Mon, 02 Jan 2006 15:04:05 -0700"), esc(link), rel.Size, typ)

		attr := func(name, value string) {
			fmt.Fprintf(&b, `<newznab:attr name="%s" value="%s"/>`, name, esc(value))
		}

		attr("category", itoa(rel.Category))
		attr("size", fmt.Sprint(rel.Size))

		if rel.IMDb != "" {
			attr("imdb", strings.TrimPrefix(rel.IMDb, "tt"))
		}

		if rel.TVDB != 0 {
			attr("tvdbid", itoa(rel.TVDB))
			attr("season", itoa(rel.Season))
			attr("episode", itoa(rel.Episode))
		}

		if torrent {
			attr("seeders", "42")
			attr("peers", "50")
			attr("infohash", guid)
		}

		b.WriteString("</item>")
	}

	b.WriteString("</channel></rss>")

	return b.String()
}

const capsXML = `<?xml version="1.0" encoding="UTF-8"?>
<caps>
<server version="1.0" title="go_media_downloader mock"/>
<limits max="100" default="100"/>
<apilimits apimax="10000" apicurrent="0" grabmax="10000" grabcurrent="0"/>
<searching>
<search available="yes" supportedParams="q"/>
<tv-search available="yes" supportedParams="q,tvdbid,season,ep"/>
<movie-search available="yes" supportedParams="q,imdbid"/>
<audio-search available="yes" supportedParams="q"/>
<book-search available="yes" supportedParams="q"/>
</searching>
<categories>
<category id="2000" name="Movies"><subcat id="2030" name="SD"/><subcat id="2040" name="HD"/><subcat id="2045" name="UHD"/></category>
<category id="3000" name="Audio"><subcat id="3010" name="MP3"/><subcat id="3030" name="Audiobook"/><subcat id="3040" name="Lossless"/></category>
<category id="5000" name="TV"><subcat id="5030" name="SD"/><subcat id="5040" name="HD"/><subcat id="5045" name="UHD"/></category>
<category id="7000" name="Books"><subcat id="7020" name="Ebook"/><subcat id="7030" name="Comics"/></category>
<category id="1000" name="Console"/><category id="4000" name="PC"/>
</categories>
</caps>`

const nzbTemplate = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE nzb PUBLIC "-//newzBin//DTD NZB 1.1//EN" "http://www.newzbin.com/DTD/nzb/nzb-1.1.dtd">
<nzb xmlns="http://www.newzbin.com/DTD/2003/nzb">
<head><meta type="name">%s</meta></head>
<file poster="mock@example.invalid" date="1700000000" subject="&quot;%s.mkv&quot; yEnc (1/1)">
<groups><group>alt.binaries.mock</group></groups>
<segments><segment bytes="500000" number="1">mock-segment-1@example.invalid</segment></segments>
</file>
</nzb>`
