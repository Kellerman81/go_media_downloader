package api

import (
	"encoding/json"
	"hash/crc32"
	"math"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/musicdj"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
	"github.com/gin-gonic/gin"
)

// DJ playlists: an account says which songs it wants (genres, years,
// keywords, tempo, mood) and how they follow each other (the styles of
// package musicdj); the songs come from the analysed ones (track_analysis).
// The rules are kept in the account's settings by the page, like saved
// views. The apps show each style of each as a playlist.

const (
	djSetting    = "lib-dj-playlists"
	djMaxLists   = 100
	djMaxSongs   = 500
	djSongs      = 100
	djPool       = 4000 // songs a mix chooses from
	djGuests     = 1500
	djCacheSize  = 200
	djSparseTime = 30 * time.Minute
)

// djList are the rules of a DJ playlist.
type djList struct {
	Name     string   `json:"name"`
	Group    string   `json:"group,omitempty"` // "" all music groups
	Genres   []string `json:"genres,omitempty"`
	YearFrom int      `json:"year_from,omitempty"`
	YearTo   int      `json:"year_to,omitempty"`
	Keywords string   `json:"keywords,omitempty"` // as the Library's search
	BPMFrom  int      `json:"bpm_from,omitempty"`
	BPMTo    int      `json:"bpm_to,omitempty"`
	MoodFrom int      `json:"mood_from,omitempty"` // 1 calm .. 5 party
	MoodTo   int      `json:"mood_to,omitempty"`
	Styles   []string `json:"styles,omitempty"`
	Course   string   `json:"course,omitempty"`
	Count    int      `json:"count,omitempty"`
	Renew    string   `json:"renew,omitempty"` // day (default), week, never
	Round    int      `json:"round,omitempty"` // "New mix" counts it up
	Shared   bool     `json:"shared,omitempty"`
	Owner    string   `json:"owner,omitempty"`
}

// djMoodEnergy are the energies between which moods 1 to 5 lie: about a
// fifth of a library each.
var djMoodEnergy = [6]float64{0, 40, 53, 64, 74, 101}

var djMoods = [5]string{t("Calm"), t("Relaxed"), t("Medium"), t("Lively"), t("Party")}

var djStyleNames = map[string]string{
	musicdj.StyleFlow:     t("Smooth flow"),
	musicdj.StyleGenre:    t("Stay in one genre"),
	musicdj.StyleEra:      t("Stay in the same years"),
	musicdj.StyleBeat:     t("Same beat"),
	musicdj.StyleSound:    t("Similar sound"),
	musicdj.StyleContrast: t("Every other song a little different"),
	musicdj.StyleSurprise: t("Every fifth song a surprise"),
	musicdj.StyleBlocks:   t("Genre blocks"),
	musicdj.StyleDecades:  t("Decade blocks"),
	musicdj.StyleTimeline: t("From old to new"),
}

var djStyleHelp = map[string]string{
	musicdj.StyleFlow:     t("Each song fits the one before in tempo, energy, genre, years, key and sound."),
	musicdj.StyleGenre:    t("The whole mix stays in the genre of its first song."),
	musicdj.StyleEra:      t("The whole mix stays in the years around its first song."),
	musicdj.StyleBeat:     t("Neighbours have nearly the same tempo and matching keys, as for dancing or running."),
	musicdj.StyleSound:    t("Songs that sound alike, whatever their genre tag says."),
	musicdj.StyleContrast: t("Every other song is from a related genre or other years; the songs between them go on with the main line."),
	musicdj.StyleSurprise: t("Every fifth song comes from quite another genre, at a similar tempo."),
	musicdj.StyleBlocks:   t("Five songs of a genre, then five of another."),
	musicdj.StyleDecades:  t("Five songs of a decade, then five of another."),
	musicdj.StyleTimeline: t("Through the years from the oldest song to the newest."),
}

var djCourseNames = map[string]string{
	musicdj.CourseSteady: t("Steady"),
	musicdj.CourseUp:     t("Slowly building up"),
	musicdj.CourseDown:   t("Winding down"),
	musicdj.CourseWave:   t("In waves"),
}

var djKeyNames = [12]string{"C", "C♯", "D", "E♭", "E", "F", "F♯", "G", "A♭", "A", "B♭", "B"}

// normalize puts what is missing or wrong to the defaults.
func (l *djList) normalize() {
	l.Name = strings.TrimSpace(l.Name)
	l.Styles = slices.DeleteFunc(slices.Clone(l.Styles), func(s string) bool {
		return !slices.Contains(musicdj.Styles, s)
	})

	if len(l.Styles) == 0 {
		l.Styles = []string{musicdj.StyleFlow}
	}

	if l.Count <= 0 {
		l.Count = djSongs
	}

	l.Count = min(l.Count, djMaxSongs)

	if l.MoodFrom < 1 || l.MoodFrom > 5 {
		l.MoodFrom = 1
	}

	if l.MoodTo < 1 || l.MoodTo > 5 {
		l.MoodTo = 5
	}

	if l.MoodFrom > l.MoodTo {
		l.MoodFrom, l.MoodTo = l.MoodTo, l.MoodFrom
	}
}

// accountDJLists are the DJ playlists kept in an account's settings.
func accountDJLists(settingsJSON string) []djList {
	var settings map[string]any

	if json.Unmarshal([]byte(settingsJSON), &settings) != nil {
		return nil
	}

	raw, _ := settings[djSetting].(string)

	var lists []djList

	if json.Unmarshal([]byte(raw), &lists) != nil {
		return nil
	}

	lists = slices.DeleteFunc(lists, func(l djList) bool { return strings.TrimSpace(l.Name) == "" })
	lists = lists[:min(len(lists), djMaxLists)]

	for i := range lists {
		lists[i].normalize()

		lists[i].Owner = ""
	}

	return lists
}

// sharedDJLists are the DJ playlists other accounts share. They play only
// what the account itself may see.
func sharedDJLists(acc *userAccess) []djList {
	var out []djList

	settings := sharingSettings(acc)
	for i := range settings {
		lists := accountDJLists(settings[i].Settings)

		for listIndex := range lists {
			l := lists[listIndex]
			if !l.Shared || l.Group != "" && !acc.AllowsGroup(l.Group) {
				continue
			}

			l.Owner = settings[i].Username
			out = append(out, l)
		}
	}

	return out
}

// djPlaylist is a DJ playlist in one style, as the apps list it.
type djPlaylist struct {
	ID    uint64
	Name  string
	Style string
	List  *djList
}

// djPlaylists are the account's DJ playlists and the shared ones, one per
// style; none without a music group.
func djPlaylists(acc *userAccess, lang string) []djPlaylist {
	if len(groupsOf(acc, "album")) == 0 {
		return nil
	}

	user := accName(acc)
	lists := append(accountDJLists(database.GetUserSettings(&user)), sharedDJLists(acc)...)
	out := make([]djPlaylist, 0, len(lists))

	for i := range lists {
		l := &lists[i]

		for _, style := range l.Styles {
			p := djPlaylist{Name: l.Name, Style: style, List: l}

			p.ID = uint64(crc32.ChecksumIEEE([]byte(logger.JoinStrings(l.Owner, "/", l.Name, "/", style))))
			if len(l.Styles) > 1 {
				p.Name = logger.JoinStrings(p.Name, " – ", trText(lang, djStyleNames[style]))
			}

			if l.Owner != "" {
				p.Name = logger.JoinStrings(p.Name, " (", l.Owner, ")")
			}

			out = append(out, p)
		}
	}

	return out
}

// djMixAll makes the mixes of a list of playlists that aren't made yet, a
// few at once: an app waits for the whole list.
func djMixAll(acc *userAccess, lists []djPlaylist) {
	var wg sync.WaitGroup

	slots := make(chan struct{}, 4)

	for i := range lists {
		wg.Go(func() {
			slots <- struct{}{}

			djMix(acc, lists[i].List, lists[i].Style)

			<-slots
		})
	}

	wg.Wait()
}

// djPlaylistByID is one of the account's djPlaylists.
func djPlaylistByID(acc *userAccess, lang string, id uint64) (*djPlaylist, bool) {
	lists := djPlaylists(acc, lang)
	for i := range lists {
		if lists[i].ID == id {
			return &lists[i], true
		}
	}

	return nil, false
}

// djGroups are the music groups a DJ playlist takes songs from.
func djGroups(acc *userAccess, group string) []libGroup {
	groups := groupsOf(acc, "album")
	if group != "" {
		groups = slices.DeleteFunc(groups, func(g libGroup) bool { return g.Name != group })
	}

	return groups
}

const djFrom = ` FROM track_analysis a INNER JOIN album_files f ON f.id = a.file_id
	INNER JOIN albums e ON e.id = f.album_id INNER JOIN dbalbums d ON d.id = e.dbalbum_id WHERE e.listname`

const djYear = "COALESCE(NULLIF(d.year, 0), a.year)"

// where is the condition of the rules' songs (after djFrom's group
// condition).
func (l *djList) where() (string, []any) {
	var (
		cond strings.Builder
		args []any
	)

	add := func(sql string, values ...any) {
		cond.WriteString(" AND ")
		cond.WriteString(sql)

		args = append(args, values...)
	}

	add("a.status = 0")

	genres := musicdj.ParseGenres(l.Genres)
	if genres != 0 {
		add("(a.genres & ?) <> 0", int64(genres))
	}

	// Christmas songs, children's songs and spoken word only when asked for.
	special := musicdj.Christmas | musicdj.Kids | musicdj.Spoken
	if special &^= genres; musicdj.IsChristmas(l.Keywords) {
		special &^= musicdj.Christmas
	}

	if special != 0 {
		add("(a.genres & ?) = 0", int64(special))
	}

	if l.YearFrom > 0 {
		add(djYear+" >= ?", &l.YearFrom)
	}

	if l.YearTo > 0 {
		add(djYear+" BETWEEN 1 AND ?", &l.YearTo)
	}

	if l.BPMFrom > 0 {
		add("a.bpm >= ?", &l.BPMFrom)
	}

	if l.BPMTo > 0 {
		add("a.bpm <= ?", &l.BPMTo)
	}

	if l.MoodFrom > 1 {
		add("a.energy >= ?", &djMoodEnergy[l.MoodFrom-1])
	}

	if l.MoodTo < 5 {
		add("a.energy < ?", &djMoodEnergy[l.MoodTo])
	}

	if sql, values := djKeywords(l.Keywords); sql != "" {
		add(sql, values...)
	}

	return cond.String(), args
}

// djKeywords searches title, artist, genre and album with the Library's
// search syntax.
func djKeywords(search string) (string, []any) {
	var args []any

	groups := libSearchGroups(search)
	alts := make([]string, 0, len(groups))

	for i := range groups {
		terms := make([]string, 0, len(groups[i]))

		for termIndex := range groups[i] {
			like := logger.JoinStrings("%", groups[i][termIndex].text, "%")
			cond := "(a.title LIKE ? OR a.artist LIKE ? OR a.genre LIKE ? OR COALESCE(d.title, '') LIKE ?)"

			if groups[i][termIndex].not {
				cond = logger.JoinStrings("NOT ", cond)
			}

			terms = append(terms, cond)
			args = append(args, like, like, like, like)
		}

		alts = append(alts, logger.JoinStrings("(", strings.Join(terms, " AND "), ")"))
	}

	if len(alts) == 0 {
		return "", nil
	}

	return logger.JoinStrings("(", strings.Join(alts, " OR "), ")"), args
}

// guests are the rules of the different songs of the styles that mix some
// in: related genres and years close by, or any genre.
func (l *djList) guests(style string) djList {
	g := *l
	years := 8

	switch style {
	case musicdj.StyleContrast:
		if genres := musicdj.ParseGenres(l.Genres); genres != 0 {
			g.Genres = genres.Near().IDs()
		}

	case musicdj.StyleSurprise:
		// "Christmas" stays Christmas.
		if musicdj.ParseGenres(l.Genres)&musicdj.Christmas == 0 {
			g.Genres = nil
		}

		years = 15
	}

	if g.YearFrom > 0 {
		g.YearFrom -= years
	}

	if g.YearTo > 0 {
		g.YearTo += years
	}

	return g
}

// djSongsOf loads up to limit songs that meet the condition, picked by rng.
func djSongsOf(groups []libGroup, cond string, args []any, limit int, rng *rand.Rand) []musicdj.Song {
	if len(groups) == 0 {
		return nil
	}

	sql, groupArgs := withGroups(djFrom, groups)
	ids := database.GetrowsN[uint](
		false,
		1000,
		logger.JoinStrings("SELECT a.file_id", sql, cond, " ORDER BY a.file_id"),
		append(groupArgs, args...)...)

	rng.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })

	return djLoad(ids[:min(len(ids), limit)])
}

// djLoad loads analysed songs by their file IDs, in that order.
func djLoad(ids []uint) []musicdj.Song {
	byID := make(map[uint]musicdj.Song, len(ids))

	for chunk := range slices.Chunk(ids, 500) {
		args := make([]any, len(chunk))
		for i := range chunk {
			args[i] = &chunk[i]
		}

		rows := database.StructscanT[database.TrackAnalysis](false, uint(len(chunk)), logger.JoinStrings(
			"SELECT a.file_id, a.title, a.artist, a.genres, a.bpm, a.energy, a.music_key, a.profile, ", djYear, ` AS year
			FROM track_analysis a INNER JOIN album_files f ON f.id = a.file_id INNER JOIN albums e ON e.id = f.album_id
			INNER JOIN dbalbums d ON d.id = e.dbalbum_id WHERE a.status = 0 AND a.file_id IN (?`,
			strings.Repeat(", ?", len(chunk)-1), ")"), args...)
		for i := range rows {
			byID[rows[i].FileID] = djSong(&rows[i])
		}
	}

	out := make([]musicdj.Song, 0, len(ids))

	for i := range ids {
		if s, ok := byID[ids[i]]; ok {
			out = append(out, s)
		}
	}

	return out
}

func djSong(a *database.TrackAnalysis) musicdj.Song {
	s := musicdj.Song{
		ID: a.FileID, Title: a.Title, Artist: a.Artist, Year: a.Year, Genre: musicdj.Genre(a.Genres),
		Sound: musicdj.Sound{BPM: a.BPM, Energy: a.Energy, Key: a.MusicKey},
	}

	copy(s.Profile[:], a.Profile)

	return s
}

// djMixes keeps the mixes: an app asks for a playlist's list and then for
// its songs, and both must be the same songs. A mix with fewer songs than
// asked for is made again after djSparseTime (more songs may be analysed).
var djMixes struct {
	sync.Mutex
	mixes map[string]djMixed
}

type djMixed struct {
	ids  []uint
	made time.Time
}

// djMix returns the file IDs of a DJ playlist's songs, in order: the same
// until the playlist's next renewal.
func djMix(acc *userAccess, l *djList, style string) []uint {
	now := logger.TimeGetNow()

	var period string

	switch l.Renew {
	case "never":
	case "week":
		year, week := now.ISOWeek()

		period = logger.JoinStrings(strconv.Itoa(year), "w", strconv.Itoa(week))
	default:
		period = now.Format("2006-01-02")
	}

	// Shared or not and in the page or an app: the same mix.
	plain := *l

	plain.Owner, plain.Shared = "", false

	rules, err := json.Marshal(plain)
	if err != nil {
		return nil
	}

	key := logger.JoinStrings(accName(acc), "\x00", style, "\x00", period, "\x00", string(rules))

	djMixes.Lock()

	mixed, ok := djMixes.mixes[key]

	djMixes.Unlock()

	if ok && (len(mixed.ids) >= l.Count || now.Sub(mixed.made) < djSparseTime) {
		return mixed.ids
	}

	seed := uint64(crc32.ChecksumIEEE([]byte(key)))
	rng := rand.New(rand.NewPCG(seed, 1))
	groups := djGroups(acc, l.Group)
	cond, args := l.where()
	opt := musicdj.Options{Style: style, Course: l.Course, Count: l.Count, Seed: seed}

	pool := djSongsOf(groups, cond, args, djPool, rng)
	if len(pool) > 0 && (style == musicdj.StyleContrast || style == musicdj.StyleSurprise) {
		guests := l.guests(style)

		cond, args = guests.where()
		opt.Guests = djSongsOf(groups, cond, args, djGuests, rng)
	}

	songs := musicdj.Mix(pool, opt)
	ids := make([]uint, 0, len(songs))

	for i := range songs {
		ids = append(ids, songs[i].ID)
	}

	// An empty one isn't kept: the first songs may be analysed any moment.
	if len(ids) > 0 {
		djMixes.Lock()
		defer djMixes.Unlock()

		if djMixes.mixes == nil || len(djMixes.mixes) >= djCacheSize {
			djMixes.mixes = make(map[string]djMixed)
		}

		djMixes.mixes[key] = djMixed{ids: ids, made: now}
	}

	return ids
}

// djSimilar returns songs that sound like a song (file ID) and follow each
// other well, without the song itself. A song that isn't analysed yet is
// analysed now.
func djSimilar(c *gin.Context, id uint, count int) []uint {
	acc := accessOf(c)
	groups := groupsOf(acc, "album")

	if rows := djTracks(acc, []uint{id}); len(rows) == 0 {
		return nil
	}

	songs := djLoad([]uint{id})
	if len(songs) == 0 {
		ffmpeg, err := tags.ResolveFFmpeg()
		if err != nil {
			return nil
		}

		track := database.TrackByID(&id)
		if a, err := analyzeTrack(c.Request.Context(), ffmpeg, &track); err != nil || a.Status != database.TrackAnalyzed {
			return nil
		}

		if songs = djLoad([]uint{id}); len(songs) == 0 {
			return nil
		}
	}

	song := &songs[0]
	seed := rand.Uint64()
	near := djList{Genres: song.Genre.Near().IDs()}

	near.normalize()

	cond, args := near.where()

	cond = logger.JoinStrings(cond, " AND a.energy BETWEEN ? AND ?")

	args = append(args, song.Energy-25, song.Energy+25)

	ids := musicdj.Mix(
		djSongsOf(groups, cond, args, djPool, rand.New(rand.NewPCG(seed, 1))),
		musicdj.Options{Style: musicdj.StyleSound, Count: min(count, djMaxSongs), Seed: seed, Start: song},
	)
	out := make([]uint, 0, len(ids))

	for i := range ids {
		out = append(out, ids[i].ID)
	}

	return out
}

// djTrackOf is a random track of an album or artist the account may see, 0
// for none.
func djTrackOf(acc *userAccess, code byte, id uint64) uint64 {
	column := "x.parent_id"
	if code == jfArtist {
		column = "x.artist_id"
	}

	rows, _ := jfRows(jfKinds[jfTrack], jfQuery{
		Groups:  groupsOf(acc, "album"),
		Cond:    logger.JoinStrings(" AND ", column, " = ?"),
		Args:    []any{&id},
		Order:   "random()",
		Limit:   1,
		NoTotal: true,
	})
	if len(rows) == 0 {
		return 0
	}

	return rows[0].ID
}

// djTracks loads the tracks of file IDs the account may see, in that order.
func djTracks(acc *userAccess, ids []uint) []jfRow {
	if len(ids) == 0 {
		return nil
	}

	args := make([]any, len(ids))
	order := make(map[uint64]int, len(ids))

	for i := range ids {
		args[i] = &ids[i]
		order[uint64(ids[i])] = i
	}

	rows, _ := jfRows(jfKinds[jfTrack], jfQuery{
		Groups:  groupsOf(acc, "album"),
		Cond:    logger.JoinStrings(" AND x.id IN (?", strings.Repeat(", ?", len(ids)-1), ")"),
		Args:    args,
		NoTotal: true,
	})

	slices.SortFunc(rows, func(a, b jfRow) int { return order[a.ID] - order[b.ID] })

	return rows
}

// djItem is a song of a mix, for the page.
type djItem struct {
	Kind   string `json:"kind"`
	ID     uint   `json:"id"`
	Entry  uint64 `json:"entry"` // the album
	Label  string `json:"label"`
	Album  string `json:"album"`
	Year   int    `json:"year,omitempty"`
	Genres string `json:"genres"`
	BPM    int    `json:"bpm"`
	Key    string `json:"key"`
	Mood   string `json:"mood"`
}

func djItems(acc *userAccess, ids []uint) []djItem {
	songs := djLoad(ids)
	byID := make(map[uint]*musicdj.Song, len(songs))

	for i := range songs {
		byID[songs[i].ID] = &songs[i]
	}

	rows := djTracks(acc, ids)
	out := make([]djItem, 0, len(rows))

	for i := range rows {
		s := byID[uint(rows[i].ID)]
		if s == nil {
			continue
		}

		names := s.Genre.Names()
		for n := range names {
			names[n] = djGenreName(names[n])
		}

		it := djItem{
			Kind: "track", ID: s.ID, Entry: rows[i].ParentID, Label: s.Title, Album: rows[i].ParentName,
			Year: s.Year, Genres: strings.Join(names, ", "), BPM: int(math.Round(s.BPM)), Key: djKeyName(s.Key),
			Mood: djMoods[djMood(s.Energy)-1],
		}
		if s.Artist != "" {
			it.Label = logger.JoinStrings(s.Artist, " – ", s.Title)
		}

		out = append(out, it)
	}

	return out
}

// djMood is the mood of an energy, 1 to 5.
func djMood(energy float64) int {
	mood := 1
	for mood < 5 && energy >= djMoodEnergy[mood] {
		mood++
	}

	return mood
}

func djKeyName(key int) string {
	switch {
	case key < 0 || key > 23:
		return ""
	case key >= 12:
		return logger.JoinStrings(djKeyNames[key-12], "m")
	}

	return djKeyNames[key]
}

// HandleDJInfo is what the DJ playlist dialog offers (/library/dj/info):
// the music groups, genres, styles, courses, the lists others share and how
// many songs are analysed.
func HandleDJInfo(c *gin.Context) {
	type option struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		Help  string `json:"help,omitempty"`
		Songs int    `json:"songs,omitempty"`
	}

	acc := accessOf(c)
	groups := groupsOf(acc, "album")

	if len(groups) == 0 {
		c.JSON(http.StatusOK, gin.H{"groups": []string{}})

		return
	}

	lang := requestLanguage(c)
	groupList := make([]option, 0, len(groups))

	for i := range groups {
		groupList = append(groupList, option{ID: groups[i].Name, Name: groupTitle(&groups[i], lang)})
	}

	sql, args := withGroups(djFrom, groups)
	sets := database.StructscanT[struct {
		Genres int64 `db:"genres"`
		Songs  int   `db:"songs"`
	}](false, 100, logger.JoinStrings("SELECT a.genres, count() AS songs", sql, " AND a.status = 0 GROUP BY a.genres"), args...)

	analysed := 0
	for i := range sets {
		analysed += sets[i].Songs
	}

	genres := make([]option, 0, len(musicdj.Families))

	for i := range musicdj.Families {
		f := &musicdj.Families[i]
		o := option{ID: f.ID, Name: djGenreName(f.Name)}

		for setIndex := range sets {
			if musicdj.Genre(sets[setIndex].Genres)&f.Genre != 0 {
				o.Songs += sets[setIndex].Songs
			}
		}

		if o.Songs > 0 {
			genres = append(genres, o)
		}
	}

	styles := make([]option, 0, len(musicdj.Styles))
	for _, s := range musicdj.Styles {
		styles = append(styles, option{ID: s, Name: djStyleNames[s], Help: djStyleHelp[s]})
	}

	courses := make([]option, 0, len(musicdj.Courses))
	for _, s := range musicdj.Courses {
		courses = append(courses, option{ID: s, Name: djCourseNames[s]})
	}

	sql, args = withGroups(
		"FROM album_files f INNER JOIN albums e ON e.id = f.album_id WHERE e.listname", groups)

	c.JSON(http.StatusOK, gin.H{
		"groups": groupList, "genres": genres, "styles": styles, "courses": courses, "moods": djMoods,
		"shared":   append(make([]djList, 0), sharedDJLists(acc)...),
		"analysed": analysed,
		"songs":    database.Getdatarow[int](false, logger.JoinStrings("SELECT count() ", sql), args...),
		"enabled":  config.GetSettingsGeneral().MusicAnalysis,
		"admin":    acc.Admin(),
	})
}

// djGenreName is the marked (translatable) name of a genre family.
func djGenreName(name string) string { return t(name) }

// HandleDJMix makes a mix (POST /library/dj/mix: list = the rules as JSON,
// style). The rules come from the page, so an unsaved one can be tried.
func HandleDJMix(c *gin.Context) {
	var l djList

	if err := json.Unmarshal([]byte(c.PostForm("list")), &l); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	l.normalize()

	style := c.PostForm("style")
	if !slices.Contains(l.Styles, style) {
		style = l.Styles[0]
	}

	acc := accessOf(c)
	c.JSON(http.StatusOK, gin.H{"list": djItems(acc, djMix(acc, &l, style)), "entry": l.Name})
}

// HandleDJSimilar returns songs that sound like a track
// (/library/dj/similar?id=<file>).
func HandleDJSimilar(c *gin.Context) {
	id, err := strconv.ParseUint(c.Query("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	acc := accessOf(c)
	c.JSON(http.StatusOK, gin.H{"list": djItems(acc, djSimilar(c, uint(id), 50))})
}
