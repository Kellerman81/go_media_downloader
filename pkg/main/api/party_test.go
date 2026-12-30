package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
	"github.com/gin-gonic/gin"
)

// partyFixture is a host's player and the phones of the guests.
type partyFixture struct {
	t     *testing.T
	r     *gin.Engine
	host  *Session
	token string
}

type partyReply struct {
	Token    string
	Error    string
	Over     bool
	Join     bool
	Blocked  bool
	Now      partyNow
	Requests []struct {
		ID, No, Votes, Guest int
		Name, State, Title   string
		Voted, Mine, Waits   bool
	}
	Singers []struct {
		No   int
		Name string
	}
	Guests []struct {
		No   int
		Name string
	}
	Songs []partySong
}

func (r *partyReply) order() string {
	ids := make([]string, 0, len(r.Requests))
	for i := range r.Requests {
		ids = append(ids, fmt.Sprint(r.Requests[i].ID))
	}

	return strings.Join(ids, " ")
}

func newPartyFixture(t *testing.T) *partyFixture {
	t.Helper()
	clientTestData(t)

	for _, q := range []string{
		"insert into dbtracks (id, dbalbum_id, title, track_number, disc_number) values (71, 1, 'First', 1, 1), (72, 1, 'Second', 2, 1), (73, 1, 'Third', 3, 1)",
		"insert into album_files (id, album_id, dbalbum_id, dbtrack_id, location, file_size) values (32, 1, 1, 71, '/m/1.mp3', 5), (33, 1, 1, 72, '/m/2.mp3', 5), (34, 1, 1, 73, '/m/3.mp3', 5)",
	} {
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	f := &partyFixture{t: t, r: gin.New(), host: &Session{
		UserID: "anna", Role: database.RoleUser, Groups: []string{"music_M"}, Features: []string{database.FeatureShare},
	}}
	host := f.r.Group("", func(c *gin.Context) { c.Set("session", f.host) })
	host.GET("/library/party", HandlePartyInfo)
	host.POST("/library/party/start", HandlePartyStart)
	host.POST("/library/party/poll", HandlePartyPoll)
	host.POST("/library/party/act", HandlePartyAct)
	host.POST("/library/party/end", HandlePartyEnd)
	f.r.GET("/party/:token", HandlePartyPage)
	f.r.POST("/party/:token/join", HandlePartyJoin)
	f.r.GET("/party/:token/state", HandlePartyState)
	f.r.GET("/party/:token/search", HandlePartySearch)
	f.r.POST("/party/:token/request", HandlePartyRequest)
	f.r.POST("/party/:token/vote", HandlePartyVote)
	f.r.GET("/party/:token/cover/:id", HandlePartyCover)

	t.Cleanup(func() {
		parties.Lock()
		clear(parties.m)
		parties.Unlock()
	})

	return f
}

func (f *partyFixture) send(req *http.Request) (int, partyReply, *http.Response) {
	f.t.Helper()

	w := httptest.NewRecorder()
	f.r.ServeHTTP(w, req)

	var d partyReply

	_ = json.Unmarshal(w.Body.Bytes(), &d)

	return w.Code, d, w.Result()
}

func (f *partyFixture) hostDo(path, body string) (int, partyReply) {
	f.t.Helper()

	code, d, _ := f.send(httptest.NewRequest(http.MethodPost, "/library/party/"+path, strings.NewReader(body)))

	return code, d
}

func (f *partyFixture) start(settings string) {
	f.t.Helper()

	code, d := f.hostDo("start", settings)
	if code != http.StatusOK || d.Token == "" {
		f.t.Fatalf("start: %d %s", code, d.Error)
	}

	f.token = d.Token
}

func (f *partyFixture) poll(more string) partyReply {
	f.t.Helper()

	code, d := f.hostDo("poll", `{"token":"`+f.token+`"`+more+`}`)
	if code != http.StatusOK {
		f.t.Fatalf("poll: %d %s", code, d.Error)
	}

	return d
}

// guest joins and returns the phone: it sends a form, or gets a path.
func (f *partyFixture) guest(name string) func(path string, form ...string) (int, partyReply) {
	f.t.Helper()

	var cookies []*http.Cookie

	do := func(path string, form ...string) (int, partyReply) {
		f.t.Helper()

		req := httptest.NewRequest(http.MethodGet, "/party/"+f.token+"/"+path, nil)

		if len(form) > 0 {
			v := url.Values{}
			for i := 0; i < len(form); i += 2 {
				v.Set(form[i], form[i+1])
			}

			req = httptest.NewRequest(http.MethodPost, "/party/"+f.token+"/"+path, strings.NewReader(v.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}

		for _, c := range cookies {
			req.AddCookie(c)
		}

		code, d, res := f.send(req)
		cookies = append(cookies, res.Cookies()...)

		return code, d
	}

	if code, d := do("join", "name", name); code != http.StatusNoContent {
		f.t.Fatalf("join: %d %s", code, d.Error)
	}

	if len(cookies) != 1 || !cookies[0].HttpOnly || cookies[0].Path != "/party/"+f.token {
		f.t.Fatalf("the guest's cookie: %v", cookies)
	}

	return do
}

const partyOfM = `{"groups":["music_M"],"limit":2,"karaoke":true}`

// TestPartyRequests: guests request songs, vote, and the host's player gets
// them in the order of the votes; played songs don't come back.
func TestPartyRequests(t *testing.T) {
	f := newPartyFixture(t)
	f.start(partyOfM)

	anna, ben := f.guest("Anna"), f.guest("anna")

	if d := f.poll(""); len(d.Guests) != 2 || d.Guests[1].Name != "anna 2" {
		t.Errorf("a name twice: %v", d.Guests)
	}

	if _, d := anna("search?q=band+sec"); len(d.Songs) != 1 || d.Songs[0].ID != 33 || d.Songs[0].Title != "Second" {
		t.Errorf("search: %v", d.Songs)
	}

	if _, d := anna("search?q=song"); len(d.Songs) != 1 || d.Songs[0].Title != "Song" {
		t.Errorf("a file without a track: %v", d.Songs)
	}

	anna("request", "id", "32")
	anna("request", "id", "33")

	if code, d := anna("request", "id", "34"); code != http.StatusConflict || d.Error == "" {
		t.Errorf("over the limit: %d %v", code, d)
	}

	// Ben wants the second one, too; asking for it is a vote.
	if code, d := ben("request", "id", "33"); code != http.StatusOK || d.order() != "33 32" || d.Requests[0].Votes != 2 || !d.Requests[0].Voted || d.Requests[0].Mine {
		t.Errorf("a vote by request: %d %+v", code, d.Requests)
	}

	no := func(i int) string { return fmt.Sprint(f.poll("").Requests[i].No) }
	first, second := no(1), no(0)

	ben("vote", "no", first, "do", "up")
	ben("vote", "no", first, "do", "up")

	if _, d := ben("vote", "no", second, "do", "down"); d.order() != "32 33" || d.Requests[0].Votes != 2 {
		t.Errorf("votes: %+v", d.Requests)
	}

	// Nobody else's request is taken back.
	if _, d := ben("vote", "no", second, "do", "drop"); len(d.Requests) != 2 {
		t.Errorf("Ben took Anna's song back: %+v", d.Requests)
	}

	d := f.poll(`,"now":{"file":32,"request":` + first + `,"title":"First","artist":"Band"}`)
	if d.order() != "33" {
		t.Errorf("after the first began: %+v", d.Requests)
	}

	if _, d := ben("state"); d.Now.Title != "First" || d.order() != "33" {
		t.Errorf("Ben sees: %+v", d)
	}

	if code, _ := ben("request", "id", "32"); code != http.StatusConflict {
		t.Error("the playing song was requested again")
	}

	// Skipped between two polls.
	f.poll(`,"done":[` + first + `,` + second + `]`)

	if d := f.poll(""); len(d.Requests) != 0 {
		t.Errorf("done songs wait still: %+v", d.Requests)
	}

	if code, _ := ben("request", "id", "33"); code != http.StatusConflict {
		t.Error("a song that just played was requested again")
	}

	// What the host takes out stays out.
	ben("request", "id", "34")
	f.poll(`,"removed":[` + no(0) + `]`)

	if code, _ := anna("request", "id", "34"); code != http.StatusConflict {
		t.Error("a removed song came back")
	}
}

// TestPartyApprovalAndBlock: a wish waits for the host when wanted, and a
// blocked guest's songs go.
func TestPartyApprovalAndBlock(t *testing.T) {
	f := newPartyFixture(t)
	f.start(`{"groups":["music_M"],"approve":true}`)

	anna, ben := f.guest("Anna"), f.guest("Ben")
	anna("request", "id", "32")

	d := f.poll("")
	if len(d.Requests) != 1 || d.Requests[0].State != partyWaits {
		t.Fatalf("the host sees: %+v", d.Requests)
	}

	if _, b := ben("state"); len(b.Requests) != 0 {
		t.Errorf("Ben sees a song that waits for the host: %+v", b.Requests)
	}

	if _, a := anna("state"); len(a.Requests) != 1 || !a.Requests[0].Waits {
		t.Errorf("Anna sees: %+v", a.Requests)
	}

	f.hostDo("act", fmt.Sprintf(`{"token":%q,"do":"accept","id":%d}`, f.token, d.Requests[0].No))

	if _, b := ben("state"); len(b.Requests) != 1 {
		t.Errorf("Ben after it was accepted: %+v", b.Requests)
	}

	if code, _ := anna("request", "id", "33", "sing", "1"); code != http.StatusConflict {
		t.Error("signed up to sing without karaoke")
	}

	_, d = f.hostDo("act", fmt.Sprintf(`{"token":%q,"do":"block","id":%d}`, f.token, d.Requests[0].Guest))
	if len(d.Requests) != 0 {
		t.Errorf("the blocked guest's songs: %+v", d.Requests)
	}

	if code, _ := anna("request", "id", "33"); code != http.StatusConflict {
		t.Error("a blocked guest requested")
	}

	if code, _ := anna("search?q=first"); code != http.StatusForbidden {
		t.Error("a blocked guest searched")
	}

	if code, _ := ben("request", "id", "32"); code != http.StatusOK {
		t.Error("the blocked guest's song is lost for the others")
	}
}

// TestPartySingers: one turn each, in the order of the sign-up.
func TestPartySingers(t *testing.T) {
	f := newPartyFixture(t)
	f.start(partyOfM)

	anna, ben := f.guest("Anna"), f.guest("Ben")
	anna("request", "id", "32", "sing", "1")

	if code, _ := anna("request", "id", "33", "sing", "1"); code != http.StatusConflict {
		t.Error("a second turn before the first")
	}

	if code, _ := ben("request", "id", "32", "sing", "1"); code != http.StatusOK {
		t.Error("two may sing the same song")
	}

	d := f.poll("")
	if len(d.Singers) != 2 || d.Singers[0].Name != "Anna" || len(d.Requests) != 0 {
		t.Errorf("singers: %+v, requests %+v", d.Singers, d.Requests)
	}
}

// TestPartyAccess: only a running party answers, only with songs of its
// groups, and only the host's account steers it.
func TestPartyAccess(t *testing.T) {
	f := newPartyFixture(t)

	if code, _ := f.hostDo("start", `{"groups":["movie_EN","music_X"]}`); code != http.StatusBadRequest {
		t.Error("a party without a music group of the account")
	}

	f.start(partyOfM)

	anna := f.guest("Anna")
	stranger := httptest.NewRequest(http.MethodGet, "/party/"+f.token+"/search?q=first", nil)

	if code, d, _ := f.send(stranger); code != http.StatusUnauthorized || !d.Join || len(d.Songs) != 0 {
		t.Errorf("a search without joining: %d %+v", code, d)
	}

	if code, _ := anna("cover/999"); code != http.StatusNotFound {
		t.Error("the cover of an unknown song")
	}

	host := f.host

	f.host = &Session{UserID: "bob", Role: database.RoleUser, Groups: []string{"music_M"}, Features: []string{database.FeatureShare}}
	if code, _ := f.hostDo("poll", `{"token":"`+f.token+`"}`); code != http.StatusNotFound {
		t.Error("another account polled the party")
	}

	f.hostDo("end", "")

	f.host = &Session{UserID: "anna", Role: database.RoleUser, Groups: []string{"music_M"}}
	if code, _ := f.hostDo("start", partyOfM); code != http.StatusForbidden {
		t.Error("a party without the right to share")
	}

	f.host = host

	// The host loses the group while the party runs.
	f.host.Groups = []string{"movie_EN"}
	f.poll("")

	if _, d := anna("search?q=first"); len(d.Songs) != 0 {
		t.Errorf("songs of a group the host lost: %v", d.Songs)
	}

	f.hostDo("end", "")

	if code, d := anna("state"); code != http.StatusNotFound || !d.Over {
		t.Errorf("after the end: %d", code)
	}

	if code, _, _ := f.send(httptest.NewRequest(http.MethodGet, "/party/"+f.token, nil)); code != http.StatusNotFound {
		t.Errorf("the page after the end: %d", code)
	}
}

func TestPartyOver(t *testing.T) {
	now := time.Now()

	for _, tc := range []struct {
		name       string
		made, seen time.Duration
		over       bool
	}{
		{"running", time.Hour, time.Second, false},
		{"the player is gone", time.Hour, 6 * time.Minute, true},
		{"12 hours", 12*time.Hour + time.Second, 0, true},
	} {
		p := &party{made: now.Add(-tc.made), seen: now.Add(-tc.seen)}
		if p.over(now) != tc.over {
			t.Errorf("%s: over is %v", tc.name, !tc.over)
		}
	}
}

func TestPartyName(t *testing.T) {
	for raw, want := range map[string]string{
		"  Anna   B ":                 "Anna B",
		"\u202eevil\n":                "evil",
		"...":                         "",
		"":                            "",
		strings.Repeat("ä", 40):       strings.Repeat("ä", 30),
		"<b>x</b>":                    "<b>x</b>",
		strings.Repeat("a ", 20) + "": strings.TrimSpace(strings.Repeat("a ", 15)),
	} {
		if got := partyName(raw); got != want {
			t.Errorf("%q gave %q, not %q", raw, got, want)
		}
	}
}

// TestPartyPaths: the host's calls need the right to share; the guests'
// page is part of the web interface.
func TestPartyPaths(t *testing.T) {
	plain := &userAccess{Name: "bob", Role: database.RoleUser}
	host := &userAccess{Name: "anna", Role: database.RoleUser, Features: []string{database.FeatureShare}}

	if plain.allowsPath(http.MethodPost, "/library/party/start") || !host.allowsPath(http.MethodPost, "/library/party/start") {
		t.Error("who may start a party")
	}

	if !isWebPortalPath("/party/abc") || !slices.Contains(webPortalPrefixes, "/party") {
		t.Error("/party is no web path")
	}
}

// TestSongArtists: the artist of a compilation's song comes from the file's
// tag; "Various Artists" is none.
func TestSongArtists(t *testing.T) {
	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		t.Skip("no ffmpeg")
	}

	dir := t.TempDir()
	file := func(name, artist string) string {
		path := filepath.Join(dir, name)
		if out, err := exec.CommandContext(t.Context(), ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "sine=duration=1",
			"-metadata", "artist="+artist, "-metadata", "album_artist=Various Artists", path).CombinedOutput(); err != nil {
			t.Skipf("ffmpeg: %v %s", err, out)
		}

		return path
	}

	songs := []partySong{
		{Artist: "Various Artists", loc: file("a.flac", "Cher"), unread: true},
		{Artist: "Some DJ", loc: file("b.mp3", "Cascada"), unread: true},
		{Artist: "Various", loc: file("c.flac", "Various Artists"), unread: true},
		{Artist: "Band", loc: file("d.flac", ""), unread: true},
		{Artist: "Verschiedene Interpreten", loc: filepath.Join(dir, "gone.mp3"), unread: true},
		// Stored by the datafull job: the file isn't read.
		{Artist: "Stored", loc: file("e.flac", "Tag")},
		{Artist: "Various Artists", loc: file("f.flac", "Tag")},
	}
	songArtists(songs)

	for i, want := range []string{"Cher", "Cascada", "", "Band", "", "Stored", ""} {
		if songs[i].Artist != want {
			t.Errorf("song %d: %q, not %q", i, songs[i].Artist, want)
		}
	}
}
