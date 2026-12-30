package api

import (
	"cmp"
	"context"
	"encoding/base64"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/importfeed"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"rsc.io/qr"
)

// A party: the music player of an account (the host) lets guests request
// songs from their phones. The guests' page (/party/<token>, party_guest.go)
// needs no login and works only while the party runs: the host's player
// asks for news every few seconds (/library/party/poll) and puts the
// requests into its playlist. Parties live in memory only.

const (
	partyMaxAge   = 12 * time.Hour
	partySilence  = 5 * time.Minute // without a poll the player is gone
	partyGuests   = 200
	partyRequests = 1000
	partyRepeat   = time.Hour // a played song can't be requested again before
	partyNameMax  = 30
)

// The states of a request.
const (
	partyWaits   = "wait"  // for the host's approval
	partyQueued  = "queue" // in the host's playlist
	partyPlays   = "play"
	partyDone    = "done"
	partyRemoved = "no"
)

type partySong struct {
	ID     uint   `json:"id"` // album_files.id
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Album  string `json:"album,omitempty"`

	entry  uint64 // albums.id
	db     uint64 // dbalbums.id, of the cover
	year   int
	run    float64 // seconds, 0 unknown
	loc    string  // the file
	unread bool    // the artist in the file's tag isn't stored yet
}

type partyGuest struct {
	no      int // what the host sees instead of the guest's secret
	name    string
	blocked bool
	seen    time.Time // the phone asked for news
}

type partyRequest struct {
	partySong
	no    int
	sing  bool   // karaoke: the guest sings it
	guest string // the guest's secret
	name  string
	votes map[string]bool
	state string
	at    time.Time
	ended time.Time
	stem  string // a singer's song: its instrumental and its lyrics (party_karaoke.go)
	words string
}

type partySettings struct {
	Groups  []string `json:"groups"`
	Limit   int      `json:"limit"` // open requests per guest, 0: any number
	Approve bool     `json:"approve"`
	Karaoke bool     `json:"karaoke"`
}

type partyNow struct {
	File    uint   `json:"file"`    // the album file, 0 for anything else
	Request int    `json:"request"` // the request it was
	Title   string `json:"title"`
	Artist  string `json:"artist"`
}

type party struct {
	token   string
	acc     *userAccess // the host's rights, refreshed with every poll
	set     partySettings
	made    time.Time
	seen    time.Time
	now     partyNow
	guests  map[string]*partyGuest
	list    []*partyRequest
	counter int
	quiz    *partyQuiz

	separating, finding bool // the workers of prepare run
}

// parties are the running ones by token; the mutex guards their contents,
// too.
var parties = struct {
	sync.Mutex
	m map[string]*party
}{m: make(map[string]*party)}

// partyByToken returns a running party; the lock is held by the caller.
func partyByToken(token string, now time.Time) *party {
	p := parties.m[token]
	if p != nil && p.over(now) {
		delete(parties.m, token)

		return nil
	}

	return p
}

func (p *party) over(now time.Time) bool {
	return now.Sub(p.made) > partyMaxAge || now.Sub(p.seen) > partySilence
}

// partyOfHost returns the account's running party; the lock is held by the
// caller.
func partyOfHost(name string, now time.Time) *party {
	for token, p := range parties.m {
		if p.over(now) {
			delete(parties.m, token)

			continue
		}

		if p.acc.Name == name {
			return p
		}
	}

	return nil
}

func (p *party) request(no int) *partyRequest {
	for _, r := range p.list {
		if r.no == no {
			return r
		}
	}

	return nil
}

func (r *partyRequest) open() bool {
	return r.state == partyWaits || r.state == partyQueued
}

// queue are the open requests in the order they play: songs by votes, then
// the first come; the singers after each other as they signed up.
func (p *party) queue(sing bool) []*partyRequest {
	out := make([]*partyRequest, 0, len(p.list))

	for _, r := range p.list {
		if r.sing == sing && r.open() {
			out = append(out, r)
		}
	}

	if !sing {
		slices.SortStableFunc(out, func(a, b *partyRequest) int {
			return cmp.Or(cmp.Compare(len(b.votes), len(a.votes)), cmp.Compare(a.no, b.no))
		})
	}

	return out
}

// add makes a request of a guest, or a vote when the song waits already;
// it returns why it can't.
func (p *party) add(secret string, s partySong, sing bool, now time.Time) string {
	g := p.guests[secret]
	if g == nil || g.blocked {
		return t("You can't request songs any more.")
	}

	if sing && !p.set.Karaoke {
		return t("There is no karaoke at this party.")
	}

	mine := 0

	for _, r := range p.list {
		if r.guest == secret && r.open() && r.sing == sing {
			mine++
		}

		if r.ID != s.ID || r.sing != sing {
			continue
		}

		switch {
		case sing && r.open() && r.guest == secret:
			return t("You signed up for this song already.")
		case sing:
		case r.open():
			r.votes[secret] = true

			return ""
		case r.state == partyPlays, r.state == partyDone && now.Sub(r.ended) < partyRepeat:
			return t("This song just played.")
		case r.state == partyRemoved:
			return t("The host took this song out.")
		}
	}

	limit := p.set.Limit
	if sing {
		// Everyone gets a turn on the stage before the second one.
		limit = 1
	}

	if limit > 0 && mine >= limit {
		if sing {
			return t("You are signed up already: sing that one first.")
		}

		return tf("You have %d songs waiting: let them play first.", mine)
	}

	if len(p.list) >= partyRequests {
		return t("The list is full.")
	}

	p.counter++

	r := &partyRequest{
		partySong: s, no: p.counter, sing: sing, guest: secret, name: g.name,
		votes: map[string]bool{secret: true}, state: partyQueued, at: now,
	}
	if p.set.Approve {
		r.state = partyWaits
	}

	p.list = append(p.list, r)

	return ""
}

// playing notes what the host's player plays: the request it was goes on
// to be played, the one before is done.
func (p *party) playing(n partyNow, now time.Time) {
	p.now = n

	for _, r := range p.list {
		switch {
		case r.no == n.Request && r.state != partyRemoved:
			r.state = partyPlays
		case r.state == partyPlays:
			r.state, r.ended = partyDone, now
		}
	}
}

func (p *party) block(no int) {
	for secret, g := range p.guests {
		if g.no != no {
			continue
		}

		g.blocked = true

		// Others may still want the songs.
		p.list = slices.DeleteFunc(p.list, func(r *partyRequest) bool { return r.guest == secret && r.open() })
	}
}

// songs finds songs by file id, or by the words of a search in title,
// artist and album.
func (s *partySettings) songs(acc *userAccess, id uint, search string, limit int) []partySong {
	q := jfQuery{Limit: limit}

	if id > 0 {
		q.Cond, q.Args = " AND x.id = ?", []any{&id}

		return s.find(acc, q)
	}

	words := strings.Fields(search)
	for i := range words[:min(len(words), 8)] {
		like := logger.JoinStrings("%", words[i], "%")

		q.Cond = logger.JoinStrings(q.Cond,
			" AND (x.name LIKE ? OR x.artist LIKE ? OR x.parent_name LIKE ? OR (x.name = '' AND x.loc LIKE ?))")
		q.Args = append(q.Args, &like, &like, &like, &like)
	}

	return s.find(acc, q)
}

// find runs a query on the songs of the party's music groups the host may
// see.
func (s *partySettings) find(acc *userAccess, q jfQuery) []partySong {
	out := findSongs(slices.DeleteFunc(groupsOf(acc, "album"), func(g libGroup) bool {
		return !slices.Contains(s.Groups, g.Name)
	}), q)
	had := make(map[string]bool, len(out))

	// The same song from another album.
	return slices.DeleteFunc(out, func(x partySong) bool {
		key := strings.ToLower(logger.JoinStrings(x.Artist, "\x00", x.Title))
		if had[key] {
			return true
		}

		had[key] = true

		return false
	})
}

// findSongs runs a query on the songs of music groups. The artist is the
// song's own, not the one of its album.
func findSongs(groups []libGroup, q jfQuery) []partySong {
	if len(groups) == 0 {
		return nil
	}

	q.Groups, q.NoTotal = groups, true

	rows, _ := jfRows(jfKinds[jfTrack], q)
	out := make([]partySong, 0, len(rows))

	for i := range rows {
		r := &rows[i]
		title := r.Name

		if title == "" {
			title = subTrackNumberRe.ReplaceAllString(fileTitle(r.Location), "")
		}

		out = append(out, partySong{
			ID: uint(r.ID), Title: title, Artist: r.Artist, Album: r.ParentName, entry: r.ParentID, db: r.Db2,
			year: r.Year, run: r.Runtime, loc: r.Location, unread: r.Unread,
		})
	}

	songArtists(out)

	return out
}

// songArtists takes the artists the datafull job hasn't stored yet from the
// files' tags: without them there is only the album's artist, which is
// "Various Artists" or the DJ on a compilation. A song that has no other one
// is without artist.
func songArtists(songs []partySong) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	var wg sync.WaitGroup

	slots := make(chan struct{}, 8)

	for i := range songs {
		s := &songs[i]

		if !s.unread {
			if isVarious(s.Artist) {
				s.Artist = ""
			}

			continue
		}

		slots <- struct{}{}

		wg.Go(func() {
			defer func() { <-slots }()

			if p, err := probeMedia(ctx, s.loc); err == nil && strings.TrimSpace(p.Tags["artist"]) != "" {
				s.Artist = strings.TrimSpace(p.Tags["artist"])
			}

			if isVarious(s.Artist) {
				s.Artist = ""
			}
		})
	}

	wg.Wait()
}

// isVarious reports a placeholder instead of an artist.
func isVarious(artist string) bool {
	switch strings.ToLower(strings.TrimSpace(artist)) {
	case "verschiedene interpreten", "verschiedene künstler", "unknown artist":
		return true
	}

	return importfeed.IsVariousArtists(artist)
}

// hostState is what the host's player shows and plays. The lock is held.
func (p *party) hostState() gin.H {
	type request struct {
		partySong
		No    int    `json:"no"`
		Name  string `json:"name"`
		Guest int    `json:"guest"`
		Votes int    `json:"votes"`
		State string `json:"state"`
		Entry uint64 `json:"entry"`
		Cover uint64 `json:"cover"`
		Prep  string `json:"prep,omitempty"`
	}

	list := func(sing bool) []request {
		out := make([]request, 0)
		for _, r := range p.queue(sing) {
			x := request{
				partySong: r.partySong, No: r.no, Name: r.name, Guest: p.guests[r.guest].no,
				Votes: len(r.votes), State: r.state, Entry: r.entry, Cover: r.db,
			}
			if sing {
				x.Prep = r.prep()
			}

			out = append(out, x)
		}

		return out
	}

	type guest struct {
		No      int    `json:"no"`
		Name    string `json:"name"`
		Blocked bool   `json:"blocked"`
	}

	guests := make([]guest, 0, len(p.guests))
	for _, g := range p.guests {
		guests = append(guests, guest{g.no, g.name, g.blocked})
	}

	slices.SortFunc(guests, func(a, b guest) int { return a.No - b.No })

	return gin.H{
		"token": p.token, "requests": list(false), "singers": list(true), "guests": guests, "settings": p.set,
		"quiz": p.quizState("", time.Now()),
	}
}

// partyLink is the address of the guests' page and its QR code.
func partyLink(c *gin.Context, token string) (string, string) {
	link := adminPageURL(c, logger.JoinStrings("/party/", token))

	code, err := qr.Encode(link, qr.M)
	if err != nil {
		return link, ""
	}

	code.Scale = 8

	return link, logger.JoinStrings("data:image/png;base64,", base64.StdEncoding.EncodeToString(code.PNG()))
}

// HandlePartyInfo tells whether the account may have guests, the music
// groups it can offer, and its running party (/library/party): the player
// takes that up again after the page was reloaded.
func HandlePartyInfo(c *gin.Context) {
	acc := accessOf(c)
	lang := requestLanguage(c)
	groups := groupsOf(acc, "album")

	type group struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}

	list := make([]group, 0, len(groups))
	for i := range groups {
		list = append(list, group{groups[i].Name, groupTitle(&groups[i], lang)})
	}

	out := gin.H{"allowed": acc.CanShare() && len(groups) > 0, "groups": list}

	parties.Lock()

	if p := partyOfHost(acc.Name, time.Now()); p != nil {
		out["party"] = p.hostState()
		out["url"], out["qr"] = partyLink(c, p.token)
	}

	parties.Unlock()

	c.JSON(http.StatusOK, out)
}

// HandlePartyStart opens a party (POST /library/party/start:
// partySettings); one the account still had ends.
func HandlePartyStart(c *gin.Context) {
	acc := accessOf(c)
	if !acc.CanShare() {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Your account can't share.")})

		return
	}

	var set partySettings

	if err := c.ShouldBindJSON(&set); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	set.Limit = max(0, min(set.Limit, 50))
	set.Groups = partyGroupNames(acc, set.Groups)

	if len(set.Groups) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Choose the music the guests can request.")})

		return
	}

	now := time.Now()
	p := &party{
		token: newShareToken(), acc: acc, set: set, made: now, seen: now, guests: make(map[string]*partyGuest),
	}

	parties.Lock()
	defer parties.Unlock()

	if old := partyOfHost(acc.Name, now); old != nil {
		delete(parties.m, old.token)
	}

	parties.m[p.token] = p

	out := p.hostState()

	out["url"], out["qr"] = partyLink(c, p.token)

	c.JSON(http.StatusOK, out)
}

// partyGroupNames are the asked-for groups that are music groups of the
// account.
func partyGroupNames(acc *userAccess, asked []string) []string {
	groups := groupsOf(acc, "album")
	out := make([]string, 0, len(groups))

	for i := range groups {
		if slices.Contains(asked, groups[i].Name) {
			out = append(out, groups[i].Name)
		}
	}

	return out
}

// HandlePartyPoll is the host's player asking for news (POST
// /library/party/poll): it says what plays, which requests are done
// and which the host took out of the playlist.
func HandlePartyPoll(c *gin.Context) {
	var in struct {
		Token   string   `json:"token"`
		Now     partyNow `json:"now"`
		Done    []int    `json:"done"`    // played since the last time
		Removed []int    `json:"removed"` // taken out by the host
	}

	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	partyHost(c, in.Token, func(p *party, now time.Time) {
		p.seen = now

		for _, no := range in.Done {
			if r := p.request(no); r != nil && r.state != partyRemoved {
				r.state, r.ended = partyDone, now
			}
		}

		p.playing(in.Now, now)

		for _, no := range in.Removed {
			if r := p.request(no); r != nil && r.open() {
				r.state = partyRemoved
			}
		}
	})
}

// HandlePartyAct is a decision of the host (POST /library/party/act): do =
// accept or remove a request (id), prepare a singer's song again (id), block a guest (id), or change the
// settings.
func HandlePartyAct(c *gin.Context) {
	var in struct {
		Token    string         `json:"token"`
		Do       string         `json:"do"`
		ID       int            `json:"id"`
		Settings *partySettings `json:"settings"`
	}

	if err := c.ShouldBindJSON(&in); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	partyHost(c, in.Token, func(p *party, _ time.Time) {
		switch in.Do {
		case "accept":
			if r := p.request(in.ID); r != nil && r.state == partyWaits {
				r.state = partyQueued

				p.prepare()
			}

		case "again":
			// A singer's song that couldn't be prepared.
			if r := p.request(in.ID); r != nil && r.open() && r.sing {
				if r.stem == singFailed {
					r.stem = singAgain
				}

				if r.words == singFailed {
					r.words = singAgain
				}

				p.prepare()
			}

		case "remove":
			if r := p.request(in.ID); r != nil && r.open() {
				r.state = partyRemoved
			}

		case "block":
			p.block(in.ID)

		case "settings":
			if in.Settings == nil {
				return
			}

			p.set.Limit = max(0, min(in.Settings.Limit, 50))
			p.set.Approve = in.Settings.Approve
			p.set.Karaoke = in.Settings.Karaoke
		}
	})
}

// partyHost runs do on the account's own party and answers with its state.
func partyHost(c *gin.Context, token string, do func(*party, time.Time)) {
	acc, now := accessOf(c), time.Now()

	parties.Lock()
	defer parties.Unlock()

	p := partyByToken(token, now)
	if p == nil || p.acc.Name != acc.Name || !acc.CanShare() {
		c.JSON(http.StatusNotFound, gin.H{"error": t("The party is over.")})

		return
	}

	p.acc = acc
	do(p, now)

	c.JSON(http.StatusOK, p.hostState())
}

// HandlePartyEnd ends the account's party (POST /library/party/end): the
// guests' link stops working at once.
func HandlePartyEnd(c *gin.Context) {
	parties.Lock()
	defer parties.Unlock()

	if p := partyOfHost(accessOf(c).Name, time.Now()); p != nil {
		delete(parties.m, p.token)
	}

	c.Status(http.StatusNoContent)
}
