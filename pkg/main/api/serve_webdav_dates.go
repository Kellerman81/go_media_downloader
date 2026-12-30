package api

import (
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
	"github.com/gin-gonic/gin"
)

// Sync apps send the date a photo was taken as the file's date: plain WebDAV
// can't, so they use the extensions of other servers (PhotoSync's "Preserve
// File Dates"). A picture without its own date (no EXIF, as saved from a
// messenger) is sorted by that file date; without it, by the upload time.
// Understood here: the header X-OC-Mtime on PUT (Nextcloud, ownCloud,
// SFTPGo) and a PROPPATCH of a date property after the upload (IIS and
// Windows' Win32*Time, DAV:getlastmodified, Nextcloud's lastmodified,
// WebDrive's srt_*time).

// davDateProps are the local names of the properties that carry a file
// date, in any namespace.
var davDateProps = map[string]bool{
	"getlastmodified":       true,
	"lastmodified":          true,
	"creationdate":          true,
	"Win32LastModifiedTime": true,
	"Win32CreationTime":     true,
	"srt_modifiedtime":      true,
	"srt_creationtime":      true,
}

// davParseDate reads a date as the clients send it: an HTTP date (RFC
// 1123, the Win32 properties), RFC 3339, or Unix seconds (X-OC-Mtime,
// fractions allowed). Dates before 1970 or more than a day ahead are no
// date.
func davParseDate(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}

	t, err := http.ParseTime(s)
	if err != nil {
		t, err = time.Parse(time.RFC3339Nano, s)
	}

	if err != nil {
		f, ferr := strconv.ParseFloat(s, 64)
		if ferr != nil {
			return time.Time{}, false
		}

		t = time.Unix(int64(f), 0)
	}

	if t.Unix() <= 0 || t.After(time.Now().Add(24*time.Hour)) {
		return time.Time{}, false
	}

	return t, true
}

// davRequestMtime is the file date of a PUT's X-OC-Mtime header (zero:
// none). A client sending it learns from the answer header that it was
// taken.
func davRequestMtime(c *gin.Context) time.Time {
	t, ok := davParseDate(c.GetHeader("X-OC-Mtime"))
	if !ok {
		return time.Time{}
	}

	c.Header("X-OC-MTime", "accepted")
	c.Set(
		logger.RequestNoteKey,
		logger.JoinStrings("file date ", t.UTC().Format(time.RFC3339), " (X-OC-Mtime)"),
	)

	return t
}

// davSetMtime gives an uploaded file the client's date (zero: keeps it).
func davSetMtime(file string, t time.Time) {
	if t.IsZero() {
		return
	}

	if err := os.Chtimes(file, t, t); err != nil {
		logger.Logtype("debug", 1).Err(err).Str("file", file).Msg("WebDAV: file date not set")
	}
}

// davSetEarlierMtime gives file the date t when it is earlier than the
// file's date, and reports whether it did. A copy of a skipped upload gets
// it this way: its own date is at best as old as its upload, the photo's
// date from the phone only moves it back.
func davSetEarlierMtime(file string, t time.Time) bool {
	st, err := os.Stat(file)
	if t.IsZero() || err != nil || !t.Before(st.ModTime()) {
		return false
	}

	davSetMtime(file, t)

	return true
}

// davDateDuplicate passes the date of an upload skipped as a copy of dup
// on to dup, now and for the client's PROPPATCH that follows.
func davDateDuplicate(target, dup string, t time.Time) {
	davRememberSaved(target, davSaved{file: dup, earlierOnly: true})

	if davSetEarlierMtime(dup, t) {
		davDateChanged(new(dup))
	}
}

// davDateChanged brings a new file date into the library: straight into
// the row of a picture already there, otherwise by the upload scan (which
// would read the file again and make its thumbnails anew, and waits for
// the analysis of the scan before it).
func davDateChanged(file *string) {
	if !photos.SetFileDate(file) {
		queueUploadScan()
	}
}

// davSavedAs remembers for a while where an upload ended up when not at
// the address it was sent to (under a free name, or skipped as a copy of
// another file), so the client's date PROPPATCH that follows doesn't date
// another file of the same name.
var davSavedAs = struct {
	sync.Mutex
	m map[string]davSaved
}{m: make(map[string]davSaved)}

type davSaved struct {
	at   time.Time
	file string
	// earlierOnly: file is a copy of the upload; a date only moves it back.
	earlierOnly bool
}

const davSavedAsTTL = 10 * time.Minute

func davRememberSavedAs(target, file string) {
	davRememberSaved(target, davSaved{file: file})
}

func davRememberSaved(target string, saved davSaved) {
	now := time.Now()

	saved.at = now

	davSavedAs.Lock()
	defer davSavedAs.Unlock()

	for k, v := range davSavedAs.m {
		if now.Sub(v.at) > davSavedAsTTL {
			delete(davSavedAs.m, k)
		}
	}

	davSavedAs.m[target] = saved
}

// davSavedFile is the file an upload to target went to.
func davSavedFile(target string) davSaved {
	davSavedAs.Lock()
	defer davSavedAs.Unlock()

	if v, ok := davSavedAs.m[target]; ok && time.Since(v.at) <= davSavedAsTTL {
		return v
	}

	return davSaved{file: target}
}

// davPropertyUpdate is a PROPPATCH body.
type davPropertyUpdate struct {
	Set    []davPatchPart `xml:"DAV: set"`
	Remove []davPatchPart `xml:"DAV: remove"`
}

// davPatchPart is a set or remove part: its DAV:prop elements.
type davPatchPart struct {
	Any []davPatchProp `xml:",any"`
}

type davPatchProp struct {
	XMLName xml.Name
	Value   string         `xml:",chardata"`
	Inner   []davPatchProp `xml:",any"`
}

// davProps are the properties of the set and remove parts, and the
// earliest file date among the set ones (a photo's creation date comes
// before a later modification).
func (u *davPropertyUpdate) davProps() ([]xml.Name, time.Time) {
	var (
		names []xml.Name
		date  time.Time
	)

	collect := func(props []davPatchProp, set bool) {
		for propIndex := range props {
			p := &props[propIndex]
			if p.XMLName.Local != "prop" || p.XMLName.Space != "DAV:" {
				continue
			}

			for innerIndex := range p.Inner {
				in := &p.Inner[innerIndex]

				names = append(names, in.XMLName)

				if t, ok := davParseDate(
					in.Value,
				); set && ok &&
					davDateProps[in.XMLName.Local] &&
					(date.IsZero() || t.Before(date)) {
					date = t
				}
			}
		}
	}

	for setIndex := range u.Set {
		collect(u.Set[setIndex].Any, true)
	}

	for removeIndex := range u.Remove {
		collect(u.Remove[removeIndex].Any, false)
	}

	return names, date
}

// davProppatchDate answers a PROPPATCH that sets a file date of an
// uploaded file and reports whether it did: anything else goes on to the
// WebDAV handler (which refuses it). The other properties of the request
// (Windows sends its attributes and access time along) are acknowledged
// without being stored.
func davProppatchDate(c *gin.Context, fsys *davFS, name string) bool {
	target := fsys.writableTarget(name)
	if target == "" {
		return false
	}

	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 64<<10))
	if err != nil {
		return false
	}

	var u davPropertyUpdate

	if xml.Unmarshal(body, &u) != nil {
		c.Request.Body = io.NopCloser(strings.NewReader(string(body)))

		return false
	}

	names, date := u.davProps()
	if date.IsZero() {
		c.Set(
			logger.RequestNoteKey,
			logger.JoinStrings("PROPPATCH without a file date: ", u.davPropValues()),
		)

		// An upload skipped as a copy (its date, if any, came with the PUT)
		// has no file of its own for the WebDAV handler: acknowledged here.
		if saved := davSavedFile(target); saved.earlierOnly {
			davProppatchOK(c, names)

			return true
		}

		c.Request.Body = io.NopCloser(strings.NewReader(string(body)))

		return false
	}

	saved := davSavedFile(target)
	if _, err := os.Stat(saved.file); err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return true
	}

	c.Set(
		logger.RequestNoteKey,
		logger.JoinStrings("file date ", date.UTC().Format(time.RFC3339), " (PROPPATCH)"),
	)

	switch {
	case saved.earlierOnly:
		if davSetEarlierMtime(saved.file, date) {
			davDateChanged(&saved.file)
		}

	default:
		davSetMtime(saved.file, date)
		davDateChanged(&saved.file)
	}

	davProppatchOK(c, names)

	return true
}

// davProppatchOK acknowledges the properties of a PROPPATCH.
func davProppatchOK(c *gin.Context, names []xml.Name) {
	var b strings.Builder

	b.WriteString(
		`<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>`,
	)

	_ = xml.EscapeText(&b, []byte((&url.URL{Path: c.Request.URL.Path}).EscapedPath()))
	b.WriteString(`</D:href><D:propstat><D:prop>`)

	for nameIndex := range names {
		n := &names[nameIndex]
		if n.Space == "" {
			b.WriteString(`<`)

			_ = xml.EscapeText(&b, []byte(n.Local))
			b.WriteString(`/>`)

			continue
		}

		b.WriteString(`<x:`)

		_ = xml.EscapeText(&b, []byte(n.Local))
		b.WriteString(` xmlns:x="`)

		_ = xml.EscapeText(&b, []byte(n.Space))
		b.WriteString(`"/>`)
	}

	b.WriteString(
		`</D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response></D:multistatus>`,
	)

	c.Data(http.StatusMultiStatus, "application/xml; charset=utf-8", []byte(b.String()))
}

// davPropValues lists the properties of the set and remove parts with
// their values (shortened) for the request log.
func (u *davPropertyUpdate) davPropValues() string {
	var parts []string

	collect := func(props []davPatchProp) {
		for propIndex := range props {
			p := &props[propIndex]
			if p.XMLName.Local != "prop" || p.XMLName.Space != "DAV:" {
				continue
			}

			for innerIndex := range p.Inner {
				in := &p.Inner[innerIndex]

				value := strings.TrimSpace(in.Value)
				if len(value) > 64 {
					value = value[:64]
				}

				parts = append(
					parts,
					logger.JoinStrings(
						in.XMLName.Space,
						" ",
						in.XMLName.Local,
						"=",
						strconv.Quote(value),
					),
				)
			}
		}
	}

	for setIndex := range u.Set {
		collect(u.Set[setIndex].Any)
	}

	for removeIndex := range u.Remove {
		collect(u.Remove[removeIndex].Any)
	}

	return logger.JoinStringsSep(parts, ", ")
}
