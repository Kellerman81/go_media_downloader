package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype/mtstrings"
	"github.com/gin-gonic/gin"
)

// TestRequestable: a requesting user's addition is stored as a request,
// nothing is added; an admin's is added. Approve runs the stored call into
// the chosen list and quality, reject drops the request (and an older
// request's held entry).
func TestRequestable(t *testing.T) {
	gin.SetMode(gin.TestMode)

	// A second list in the DE group, to move a request within its group.
	de := mediaGroup("DE")
	de[0].Lists = append(
		de[0].Lists,
		config.MediaListsConfig{
			Name:            "DE Wishes",
			TemplateList:    "listA",
			TemplateQuality: "HD",
			Enabled:         true,
		},
	)
	accessTestDataWith(
		t,
		config.MediaConfig{Movies: append(mediaGroup("EN"), de...), Series: mediaGroup("X")},
	)

	if err := database.ExecNErr("insert or ignore into dbmovies (id) values (99)"); err != nil {
		t.Fatal(err)
	}

	// Stands in for an Add Media handler: adds dbmovie 99 to the list once.
	add := func(c *gin.Context) {
		list, quality := c.PostForm("movie_list"), c.PostForm("movie_quality_profile")
		if database.Getdatarow[bool](
			false,
			"select exists(select 1 from movies where dbmovie_id = 99 and listname = ?)",
			&list,
		) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Movie already exists in " + list})

			return
		}

		database.ExecN(
			"insert into movies (dbmovie_id, listname, quality_profile) values (99, ?, ?)",
			&list,
			&quality,
		)
		c.JSON(http.StatusOK, gin.H{"success": "Movie added successfully to " + list})
	}

	const route = "/add/movie"

	requestHandlers[route] = add

	t.Cleanup(func() { delete(requestHandlers, route) })

	movies := func() uint { return database.Getdatarow[uint](false, "select count() from movies") }

	call := func(setSession func(*gin.Context), form string) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		setSession(c)
		c.Request = httptest.NewRequest(http.MethodPost, route, strings.NewReader(form))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		requestable("movie", route, add)(c)

		return string(translateOutput(w.Body.Bytes(), "en"))
	}

	user := func(c *gin.Context) { asUser(c, database.RoleRequestingUser, "movie_DE") }
	form := "tmdb_id=603&request_title=Deutsch&request_year=2001&movie_list=DE+List&movie_quality_profile=&csrf_token=x"
	before := movies()

	body := call(user, form)
	if !strings.Contains(body, "Requested: Deutsch") || !strings.Contains(body, "approve") ||
		movies() != before {
		t.Fatalf("request reply: %s, %d entries (was %d)", body, movies(), before)
	}

	reqs := database.GetMediaRequests()
	if len(reqs) != 1 || reqs[0].Username != "anna" || reqs[0].Kind != "movie" ||
		reqs[0].Listname != "DE List" || !reqs[0].Pending() || reqs[0].Year != 2001 ||
		reqs[0].ExternalID != "tmdb:603" || strings.Contains(reqs[0].AddForm, "csrf") {
		t.Fatalf("requests: %+v", reqs)
	}

	if body := call(user, form); !strings.Contains(body, "requested already") {
		t.Errorf("second request: %s", body)
	}

	// An admin's addition is added at once.
	if body := call(asAdmin, form); !strings.Contains(body, "added successfully") ||
		database.CountMediaRequests() != 1 || movies() != before+1 {
		t.Errorf("admin addition: %s, %d requests", body, database.CountMediaRequests())
	}

	post := func(h gin.HandlerFunc, id uint, extra ...string) string {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		asAdmin(c)

		form := url.Values{"id": {itoa(int(id))}}
		for iteration := 0; iteration+1 < len(extra); iteration += 2 {
			form.Set(extra[iteration], extra[iteration+1])
		}

		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(form.Encode()))
		c.Request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		h(c)

		return w.Body.String()
	}

	// A request stored before the pages left /api names its route below
	// /admin; it is approved all the same.
	database.ExecN("update media_requests set add_route = '/admin/add/movie'")

	// The requests page offers the lists of the request's group only, the
	// quality profiles, and links the title's TMDB page.
	if page := renderComponentToString(
		renderRequests("tok", ""),
	); !strings.Contains(page, `<option value="DE List" selected>`) ||
		!strings.Contains(page, `"DE Wishes"`) || strings.Contains(page, `"EN List"`) ||
		!strings.Contains(page, `name="quality"`) ||
		!strings.Contains(page, `href="https://www.themoviedb.org/movie/603"`) ||
		!strings.Contains(page, "Deutsch (2001)") {
		t.Errorf("requests page: %s", page)
	}

	// DE List has this movie already (the admin added it): the call's error.
	if body := post(
		HandleRequestApprove,
		reqs[0].ID,
		"list",
		"DE List",
	); !strings.Contains(
		body,
		"already exists",
	) ||
		database.CountMediaRequests() != 1 {
		t.Errorf("duplicate approve: %s", body)
	}

	// Another group's list wouldn't be searched by this group.
	if body := post(
		HandleRequestApprove,
		reqs[0].ID,
		"list",
		"EN List",
	); !strings.Contains(
		body,
		"not a list of the media group",
	) {
		t.Errorf("other group's list: %s", body)
	}

	if body := post(
		HandleRequestApprove, reqs[0].ID, "list", "DE Wishes", "quality", "HD",
	); !strings.Contains(body, "moved to DE Wishes") {
		t.Fatalf("approve: %s", body)
	}

	r, _ := database.GetMediaRequest(&reqs[0].ID)
	if r.EntryID == 0 || r.Status != "approved" || r.Listname != "DE Wishes" ||
		database.CountMediaRequests() != 0 {
		t.Fatalf("approved request: %+v", r)
	}

	if got := database.Getdatarow[string](
		false,
		"select listname || '/' || quality_profile || '/' || dont_search from movies where id = ?",
		&r.EntryID,
	); got != "DE Wishes/HD/0" {
		t.Errorf("approved entry: %s", got)
	}

	// Reject drops the request; nothing was added.
	before = movies()
	call(user, "tmdb_id=604&request_title=Other&movie_list=DE+List&movie_quality_profile=HD")
	reqs = database.GetMediaRequests()

	if body := post(HandleRequestReject, reqs[0].ID); !strings.Contains(body, "Other rejected.") ||
		database.CountMediaRequests() != 0 || movies() != before {
		t.Fatalf("reject: %s", body)
	}

	// A request from before migration 57 has its entry, held back: reject
	// removes it.
	database.ExecN(
		"insert into movies (dbmovie_id, listname, dont_search) values (2, 'EN List', 1)",
	)
	held := database.MediaRequest{
		Username: "anna",
		Kind:     "movie",
		EntryID:  database.MaxEntryID("movie"),
		Listname: "EN List",
		Title:    "Old",
	}
	if err := database.AddMediaRequest(&held); err != nil {
		t.Fatal(err)
	}

	if body := post(
		HandleRequestReject,
		held.ID,
	); !strings.Contains(
		body,
		"removed from EN List",
	) ||
		database.Getdatarow[uint](
			false,
			"select count() from movies where id = ?",
			&held.EntryID,
		) != 0 {
		t.Errorf("reject of an older request: %s", body)
	}
}

// TestHeldSeries: a held series holds back its episodes from every
// search: the episode search refuses them, and the missing search and the
// RSS check read the series' flag too.
func TestHeldSeries(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestData(t)

	series := mediatype.Get(config.MediaTypeSeries)

	disabled := func() bool {
		var entry apiexternal_v2.Nzbwithprio
		return errors.Is(series.FillSearchVar(&entry, 5), logger.ErrDisabled)
	}

	r := database.MediaRequest{
		Username: "anna",
		Kind:     "series",
		EntryID:  1,
		Listname: "X List",
		Title:    "Show",
	}
	if err := database.AddMediaRequest(&r); err != nil {
		t.Fatal(err)
	}

	database.ExecN("update series set dont_search = 1 where id = 1")

	if !disabled() {
		t.Error("episode of a held series is searched")
	}

	// The RSS search reads the flags with GetRSSData; its filter rejects
	// releases of entries without files while dont_search is set.
	var dontSearch, dontUpgrade bool

	var list, quality, title string

	database.GetdatarowArgs(
		mtstrings.GetStringsMap(config.MediaTypeSeries, "GetRSSData"),
		new(uint(5)),
		&dontSearch,
		&dontUpgrade,
		&list,
		&quality,
		&title,
	)

	if !dontSearch {
		t.Error("RSS sees the episode of a held series as searchable")
	}

	if n := database.Getdatarow[uint](
		false,
		"select count() from serie_episodes where serie_id = 1 and dont_search = 1",
	); n != 0 {
		t.Errorf("holding the series changed %d episodes", n)
	}

	if err := database.ApproveMediaRequest(&r, new(""), new("")); err != nil {
		t.Fatal(err)
	}

	if disabled() {
		t.Error("episode still held after approval")
	}
}

// TestSearchSelectionSkipsHeld: the selection of the missing search
// (jobsearchmedia) leaves out entries and series held back from searching.
func TestSearchSelectionSkipsHeld(t *testing.T) {
	gin.SetMode(gin.TestMode)
	accessTestData(t)

	database.ExecN("update movies set missing = 1")
	database.ExecN("update dbmovies set year = 2020")

	missing := func(isType uint, list string) []uint {
		q := mtstrings.GetStringsMap(
			isType,
			logger.SearchGenSelect,
		) + mtstrings.GetStringsMap(
			isType,
			logger.SearchGenTable,
		) +
			mtstrings.GetStringsMap(
				isType,
				logger.SearchGenMissing,
			) + mtstrings.GetStringsMap(
			isType,
			logger.SearchGenMissingEnd,
		)

		return database.GetrowsN[uint](false, 10, "select id from ("+q+")", new(list))
	}

	if got := missing(config.MediaTypeMovie, "DE List"); len(got) != 1 {
		t.Fatalf("missing DE movies: %v", got)
	}

	database.ExecN("update movies set dont_search = 1 where id = 2")

	if got := missing(config.MediaTypeMovie, "DE List"); len(got) != 0 {
		t.Errorf("held movie selected: %v", got)
	}

	if got := missing(config.MediaTypeSeries, "X List"); len(got) != 1 {
		t.Fatalf("missing episodes: %v", got)
	}

	database.ExecN("update series set dont_search = 1 where id = 1")

	if got := missing(config.MediaTypeSeries, "X List"); len(got) != 0 {
		t.Errorf("episode of a held series selected: %v", got)
	}
}
