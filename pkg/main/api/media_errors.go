package api

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// Errors the pages see while playing or viewing media (a video the browser
// can't decode, a picture or book that doesn't load, a game that doesn't
// start) are reported here and written to the media logs with the file's
// path (logger.Media).

const mediaReportsPerHour = 60

var mediaReports = struct {
	sync.Mutex
	m map[string][]time.Time // account -> report times
}{m: make(map[string][]time.Time)}

// mediaReportAllowed counts a report of the account; false beyond
// mediaReportsPerHour in the last hour.
func mediaReportAllowed(user string, now time.Time) bool {
	mediaReports.Lock()
	defer mediaReports.Unlock()

	var recent []time.Time

	ats := mediaReports.m[user]
	for atIndex := range ats {
		at := ats[atIndex]
		if now.Sub(at) < time.Hour {
			recent = append(recent, at)
		}
	}

	ok := len(recent) < mediaReportsPerHour
	if ok {
		recent = append(recent, now)
	}

	mediaReports.m[user] = recent

	return ok
}

// mediaReportFile is the location of the file a report names ("" unknown).
func mediaReportFile(area, kind, id string) string {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return ""
	}

	switch area {
	case logger.MediaPlayer:
		loc, _, _ := playFile(kind, id)
		return loc

	case logger.MediaPhotos:
		if p, err := database.GetPicture(new(uint(n))); err == nil && p != nil {
			return p.Location
		}

	case logger.MediaBooks:
		table := map[string]string{"book": "book_files", "comic": "comic_files"}[kind]
		if table != "" {
			return database.Getdatarow[string](
				false,
				logger.JoinStrings("SELECT location FROM ", table, " WHERE id = ?"),
				&n,
			)
		}

	case logger.MediaGames:
		if g, err := database.GetGame(new(uint(n))); err == nil && g != nil {
			return g.Location
		}
	}

	return ""
}

// HandleMediaErrorReport logs an error a page saw
// (/account/media-error: area, kind, id, message).
func HandleMediaErrorReport(c *gin.Context) {
	area, kind, id := c.PostForm("area"), c.PostForm("kind"), c.PostForm("id")

	known := false
	items := logger.MediaAreas

	for itemIndex := range items {
		a := items[itemIndex]

		known = known || a == area
	}

	user := accName(accessOf(c))
	if !known || !mediaReportAllowed(user, time.Now()) {
		c.Status(http.StatusNoContent)

		return
	}

	msg := strings.TrimSpace(c.PostForm("message"))
	if len(msg) > 1000 {
		msg = msg[:1000]
	}

	logger.Media(area).
		Str("file", mediaReportFile(area, kind, id)).
		Str("kind", kind).
		Str("id", id).
		Str("account", user).
		Str("browser", c.GetHeader("User-Agent")).
		Str("error", msg).
		Msg("seen in the browser")

	c.Status(http.StatusNoContent)
}
