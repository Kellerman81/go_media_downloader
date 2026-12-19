package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestCastToken: a cast token opens one file of one account until it
// expires; another file, an expired or altered token don't.
func TestCastToken(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)

	now := time.Now()
	tok := newCastToken(DefaultUsername, "movie", "12", now.Add(time.Hour))

	if tok == "" {
		t.Fatal("no token for the admin")
	}

	if acc := castTokenAccess(
		tok,
		"movie",
		"12",
		now,
	); acc == nil || acc.Name != DefaultUsername ||
		!acc.Admin() {
		t.Fatalf("valid token: %+v", acc)
	}

	// A different last character: "0" would sometimes be the same.
	last := "0"
	if strings.HasSuffix(tok, last) {
		last = "1"
	}

	for name, tc := range map[string]struct {
		token, kind, id string
		at              time.Time
	}{
		"other file":    {tok, "movie", "13", now},
		"other kind":    {tok, "episode", "12", now},
		"expired":       {tok, "movie", "12", now.Add(2 * time.Hour)},
		"altered":       {tok[:len(tok)-1] + last, "movie", "12", now},
		"no signature":  {strings.Split(tok, ".")[0], "movie", "12", now},
		"longer expiry": {strings.Replace(tok, ".", ".9", 1), "movie", "12", now},
	} {
		castTokens.Clear()

		if acc := castTokenAccess(tc.token, tc.kind, tc.id, tc.at); acc != nil {
			t.Errorf("%s: accepted", name)
		}
	}

	if newCastToken("nobody-here", "movie", "12", now.Add(time.Hour)) != "" {
		t.Error("token for an unknown account")
	}
}

// TestCastRoutesNeedToken: the device's URLs answer 404 without a valid
// token, and the receiver's CORS preflight is allowed.
func TestCastRoutesNeedToken(t *testing.T) {
	gin.SetMode(gin.TestMode)

	r := gin.New()
	g := r.Group("")
	g.GET("/cast/:token/:kind/:id/stream", HandleCastStream)
	g.GET("/cast/:token/:kind/:id/sub/:sid", HandleCastSub)
	g.OPTIONS("/cast/*path", HandleCastOptions)

	paths := []string{"/cast/x.1.ab/movie/1/stream", "/cast/x.1.ab/movie/1/sub/s0"}
	for pathIndex := range paths {
		path := paths[pathIndex]
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

		if w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodOptions, "/cast/x/movie/1/stream", nil))

	if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("preflight: %d %v", w.Code, w.Header())
	}
}

func TestWebVTT(t *testing.T) {
	cues := []playCue{
		{Start: 1, End: 2.5, Text: "gone"},
		{Start: 9.5, End: 12, Text: "first\n\nline"},
		{Start: 3725.25, End: 3726, Text: "late"},
	}

	want := "WEBVTT\n\n00:00:00.000 --> 00:00:02.000\nfirst\nline\n\n01:01:55.250 --> 01:01:56.000\nlate\n\n"
	if got := webVTT(cues, 10); got != want {
		t.Errorf("got %q", got)
	}
}

// TestCastDirect: only what every Chromecast decodes goes as it is.
func TestCastDirect(t *testing.T) {
	video, audio := playKinds["movie"], playKinds["track"]

	tcs := []struct {
		path string
		pk   playKind
		p    playProbe
		want bool
	}{
		{"a.mp4", video, playProbe{VCodec: "h264", ACodec: "aac", Height: 1080}, true},
		{"a.mp4", video, playProbe{VCodec: "h264", ACodec: "aac", Height: 2160}, false},
		{"a.mp4", video, playProbe{VCodec: "h264", ACodec: "aac", Height: 1080, HDR: true}, false},
		{"a.webm", video, playProbe{VCodec: "vp9", ACodec: "opus", Height: 720}, false},
		{"a.mkv", video, playProbe{VCodec: "h264", ACodec: "aac", Height: 720}, false},
		{"a.flac", audio, playProbe{ACodec: "flac"}, true},
		{"a.m4a", audio, playProbe{ACodec: "alac"}, false},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if got := castDirect(tc.path, tc.pk, tc.p); got != tc.want {
			t.Errorf("%s %+v: %v", tc.path, tc.p, got)
		}
	}
}

// TestCastQuality: the original above 1080p is cast with the largest
// profile up to 1080p.
func TestCastQuality(t *testing.T) {
	useTestConfig(
		t,
		config.MainConfig{General: config.GeneralConfig{LibrarySettings: config.LibrarySettings{
			PlayerVideoProfiles: []string{
				"2160p|2160|20000|192",
				"1080p|1080|8000|192",
				"720p|720|4000|160",
			},
		}}, Media: config.MediaConfig{Movies: mediaGroup("EN")}},
	)

	tcs := []struct {
		quality string
		height  int
		video   bool
		want    string
	}{
		{"original", 2160, true, "1080p"},
		{"original", 1080, true, "original"},
		{"720p", 2160, true, "720p"},
		{"original", 0, false, "original"},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if got := castQuality(playProbe{Height: tc.height}, tc.quality, tc.video); got != tc.want {
			t.Errorf("%s %d: %s, want %s", tc.quality, tc.height, got, tc.want)
		}
	}
}
