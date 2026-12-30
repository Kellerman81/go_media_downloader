package api

import (
	"cmp"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/suggest"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// "Suggested for you" (Library): titles of a media group the account has
// and hasn't watched yet, scored against what it watched, played and
// rated (package suggest). Only for accounts that switched it on in My
// Account (settingSuggestions).

// settingSuggestions: "1" the account wants suggestions.
const settingSuggestions = "suggestions"

// suggestionsOn reports whether the account switched suggestions on.
func suggestionsOn(user string) bool {
	return user != "" && database.GetUserSetting(new(user), new(string(settingSuggestions))) == "1"
}

// settingSuggestHidden are the titles the account dismissed from its
// suggestions: {"movie": [dbmovies ids], ...}, at most suggestHiddenMax
// per kind (the oldest go).
const settingSuggestHidden = "sug_hidden"

const suggestHiddenMax = 500

// suggestHidden is the account's dismissed titles of a kind (metadata ids).
func suggestHidden(user, kind string) []uint {
	var all map[string][]uint

	if s := database.GetUserSetting(new(user), new(string(settingSuggestHidden))); s != "" {
		_ = json.Unmarshal([]byte(s), &all)
	}

	return all[kind]
}

// hideSuggestion dismisses a title from the account's suggestions.
func hideSuggestion(user *string, kind string, dbID uint) error {
	var all map[string][]uint

	if s := database.GetUserSetting(user, new(string(settingSuggestHidden))); s != "" {
		_ = json.Unmarshal([]byte(s), &all)
	}

	if all == nil {
		all = make(map[string][]uint)
	}

	if !slices.Contains(all[kind], dbID) {
		all[kind] = append(all[kind], dbID)
		if n := len(all[kind]); n > suggestHiddenMax {
			all[kind] = all[kind][n-suggestHiddenMax:]
		}
	}

	b, err := json.Marshal(all)
	if err != nil {
		return err
	}

	return database.SetUserSetting(user, new(settingSuggestHidden), new(string(b)))
}

// suggestDislike is the seed weight of a dismissed title: against its
// genres and cast like a weak rating.
const suggestDislike = -1.0

// HandleLibrarySuggestDrop dismisses a suggestion
// (/library/suggest-drop: type, id = the list entry).
func HandleLibrarySuggestDrop(c *gin.Context) {
	k := libKindByType(c.PostForm("type"))
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)

	if k == nil || err != nil || !accessOf(c).allowsEntry(k, &id) {
		c.JSON(http.StatusNotFound, gin.H{"error": "unknown entry"})

		return
	}

	dbID := database.Getdatarow[uint](
		false,
		logger.JoinStrings("SELECT ", k.dbColumn(), " FROM ", k.entryTable(), " WHERE id = ?"),
		&id,
	)

	user := accName(accessOf(c))
	if err := hideSuggestion(&user, k.Type, dbID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	suggestionDropEntry(user, k.Type, id)

	c.AbortWithStatus(http.StatusNoContent)
}

// suggestMinSeeds is how many titles the account must have watched or
// rated before anything is suggested.
const suggestMinSeeds = 3

// suggestCount is how many titles the row shows.
const suggestCount = 12

// suggestion is a suggested list entry.
type suggestion struct {
	Row     libRow
	Score   float64
	Reasons []string
}

// suggestCache keeps an account's suggestions of a group a while: the
// scoring reads every unwatched title of the group.
var suggestCache sync.Map // user + "\x00" + group -> suggestCached

type suggestCached struct {
	at   time.Time
	typ  string // the group's library type
	rows []suggestion
	note string
}

const suggestCacheTTL = 30 * time.Minute

// suggestionsChanged drops an account's cached suggestions (a new rating).
func suggestionsChanged(user string) {
	prefix := logger.JoinStrings(strings.ToLower(user), "\x00")

	suggestCache.Range(func(k, _ any) bool {
		if s, ok := k.(string); ok && strings.HasPrefix(s, prefix) {
			suggestCache.Delete(k)
		}

		return true
	})
}

// suggestSeedQuery is the watched titles of a kind (db id, files and plays
// of them), for an account: username, play kind.
func suggestSeedQuery(k *libKind) string {
	return logger.JoinStrings(
		"SELECT e.",
		k.dbColumn(),
		" AS db_id, COUNT(DISTINCT ph.file_id) AS files, MAX(ph.plays) AS plays FROM play_history ph ",
		"INNER JOIN ",
		k.Files,
		" f ON f.id = ph.file_id INNER JOIN ",
		k.entryTable(),
		" e ON e.id = f.",
		k.FilesFK,
		" WHERE ph.username = ? AND ph.kind = ? AND ph.completion >= ",
		strconv.FormatFloat(
			database.Watched,
			'f',
			2,
			64,
		),
		" GROUP BY 1",
	)
}

// suggestPartRatings averages the account's ratings of episodes or tracks
// per series or album (db id).
var suggestPartRatings = map[string]string{
	"series": "SELECT de.dbserie_id AS db_id, AVG(r.rating) AS rating FROM ratings r INNER JOIN dbserie_episodes de ON de.id = r.item_id " +
		"WHERE r.username = ? AND r.kind = 'episode' GROUP BY 1",
	"album": "SELECT t.dbalbum_id AS db_id, AVG(r.rating) AS rating FROM ratings r INNER JOIN dbtracks t ON t.id = r.item_id " +
		"WHERE r.username = ? AND r.kind = 'track' GROUP BY 1",
}

// suggestPersonKind is the rating kind of a library type's people.
var suggestPersonKind = map[string]string{
	"movie":     "person",
	"series":    "person",
	"album":     "artist",
	"audiobook": "author",
	"book":      "author",
}

// userSeeds are the account's titles of a kind with their weight: watched
// (more for more episodes, tracks or plays), rated (instead: 5 stars
// liked most, 1 star disliked), its episodes or tracks rated (half as
// much), favorites.
func userSeeds(user *string, k *libKind) map[uint]float64 {
	seeds := make(map[uint]float64)

	if kind := watchKinds[k.Type]; kind != "" {
		items := database.StructscanT[struct {
			DbID  uint `db:"db_id"`
			Files int  `db:"files"`
			Plays int  `db:"plays"`
		}](false, 0, suggestSeedQuery(k), user, &kind)
		for itemIndex := range items {
			r := items[itemIndex]
			switch {
			case k.is(episodic):
				seeds[r.DbID] = min(0.4+0.2*float64(r.Files), 2)
			case k.Type == "album":
				seeds[r.DbID] = min(0.5+0.1*float64(r.Files), 2)
			default:
				seeds[r.DbID] = suggest.PlayWeight(r.Plays)
			}
		}
	}

	if q := suggestPartRatings[k.Type]; q != "" {
		values := database.StructscanT[struct {
			DbID   uint    `db:"db_id"`
			Rating float64 `db:"rating"`
		}](false, 0, q, user)
		for valueIndex := range values {
			r := values[valueIndex]

			seeds[r.DbID] += (r.Rating - 2.5) / 2
		}
	}

	if favs := favoriteSet(*user)[k.Type]; len(favs) > 0 {
		ids := make([]any, 0, len(favs))
		for id := range favs {
			ids = append(ids, id)
		}

		dbList := database.GetrowsN[uint](false, uint(len(ids)), logger.JoinStrings(
			"SELECT ",
			k.dbColumn(),
			" FROM ",
			k.entryTable(),
			" WHERE id IN (?",
			strings.Repeat(", ?", len(ids)-1),
			")",
		), ids...)
		for dbIndex := range dbList {
			seeds[dbList[dbIndex]]++
		}
	}

	idList := suggestHidden(*user, k.Type)
	for idIndex := range idList {
		if _, seen := seeds[idList[idIndex]]; !seen {
			seeds[idList[idIndex]] = suggestDislike
		}
	}

	for id, stars := range database.RatingsOf(user, &k.Type) {
		seeds[id] = suggest.RatingWeight(stars)
	}

	return seeds
}

// userProfile builds the account's profile of a kind; nil with too few
// seeds.
func userProfile(user *string, k *libKind) (*suggest.Profile, map[uint]float64) {
	seeds := userSeeds(user, k)
	if len(seeds) < suggestMinSeeds {
		return nil, seeds
	}

	p := suggest.NewProfile()
	ids := make([]uint, 0, len(seeds))

	for id := range seeds {
		ids = append(ids, id)
	}

	feats := suggest.Load(&k.Type, ids, p)
	for id, w := range seeds {
		p.Add(feats[id], w)
	}

	if pk := suggestPersonKind[k.Type]; pk != "" {
		for id, stars := range database.RatingsOf(user, &pk) {
			p.AddPerson(int(id), suggest.RatingWeight(stars))
		}
	}

	return p, seeds
}

// userSuggestions scores the group's unwatched titles for the account
// (cached); note says why there are none.
func userSuggestions(q libQuery, g *libGroup) ([]suggestion, string) {
	key := logger.JoinStrings(strings.ToLower(q.User), "\x00", g.Name, "\x00", q.Lang)
	if v, ok := suggestCache.Load(key); ok {
		if c, ok := v.(suggestCached); ok && time.Since(c.at) < suggestCacheTTL {
			return c.rows, c.note
		}
	}

	rows, note := scoreUserSuggestions(q, g)
	suggestCache.Store(key, suggestCached{at: time.Now(), typ: g.Kind.Type, rows: rows, note: note})

	return rows, note
}

// cachedSuggestions are the account's cached suggestions of a group (ok
// false: none, they are made on request).
func cachedSuggestions(q libQuery, g *libGroup) ([]suggestion, string, bool) {
	v, ok := suggestCache.Load(
		logger.JoinStrings(strings.ToLower(q.User), "\x00", g.Name, "\x00", q.Lang),
	)
	if !ok {
		return nil, "", false
	}

	c, ok := v.(suggestCached)
	if !ok || time.Since(c.at) >= suggestCacheTTL {
		return nil, "", false
	}

	return c.rows, c.note, true
}

// suggestionDropEntry takes a list entry (watched, dismissed) out of the
// account's cached suggestions, which stay shown without being made again.
func suggestionDropEntry(user, typ string, entryID uint64) {
	prefix := logger.JoinStrings(strings.ToLower(user), "\x00")

	suggestCache.Range(func(k, v any) bool {
		key, _ := k.(string)
		c, ok := v.(suggestCached)

		if !ok || c.typ != typ || !strings.HasPrefix(key, prefix) {
			return true
		}

		c.rows = slices.DeleteFunc(
			slices.Clone(c.rows),
			func(s suggestion) bool { return uint64(s.Row.ID) == entryID },
		)
		suggestCache.Store(k, c)

		return true
	})
}

func scoreUserSuggestions(q libQuery, g *libGroup) ([]suggestion, string) {
	k := g.Kind

	user := q.User
	p, seeds := userProfile(&user, k)

	if p == nil {
		return nil, tf(
			"Suggestions start once you have watched, heard or rated %d titles here.",
			suggestMinSeeds,
		)
	}

	cq := libQuery{User: q.User, Lang: q.Lang, shares: q.shares, Filter: "unwatched"}
	where, args := libWhere(g, cq)

	cands := database.StructscanT[libRow](
		false,
		0,
		logger.JoinStrings(
			"SELECT id, db_id, title, sub, year, overview, listname, missing, have, genre, dont_search FROM (",
			libInner(
				k,
				"0",
				"",
			),
			") e WHERE ",
			where,
		),
		args...)

	// Started ones are in Continue already.
	if kind := continueKinds[k.Type]; kind != "" {
		started := make(map[uint]bool)
		its := database.ContinuePlaying(&user, &kind, g.Lists, 100)

		for itIndex := range its {
			it := its[itIndex]

			started[it.EntryID] = true
		}

		cands = slices.DeleteFunc(cands, func(r libRow) bool { return started[r.ID] })
	}

	cands = slices.DeleteFunc(cands, func(r libRow) bool { _, seen := seeds[r.DbID]; return seen })
	if len(cands) == 0 {
		return nil, t("You have watched everything here that suggestions could come from.")
	}

	ids := make([]uint, len(cands))
	for candIndex := range cands {
		ids[candIndex] = cands[candIndex].DbID
	}

	feats := suggest.Load(&k.Type, ids, p)

	all := make([]suggest.Features, 0, len(feats))
	for _, f := range feats {
		all = append(all, *f)
	}

	p.SetBase(all)

	out := make([]suggestion, 0, len(cands))

	for candIndex2 := range cands {
		f := feats[cands[candIndex2].DbID]
		if f == nil {
			continue
		}

		res := p.Score(f)
		if len(res.Reasons) == 0 {
			continue // nothing in common with what the account likes
		}

		out = append(
			out,
			suggestion{Row: cands[candIndex2], Score: res.Score, Reasons: res.Reasons},
		)
	}

	slices.SortFunc(out, func(a, b suggestion) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Row.ID, b.Row.ID))
	})

	out = out[:min(len(out), suggestCount)]

	rows := make([]libRow, len(out))
	for outIndex := range out {
		rows[outIndex] = out[outIndex].Row
	}

	libFillTitles(k, rows)
	libTranslate(k, rows, q.Lang)

	for outIndex2 := range out {
		out[outIndex2].Row = rows[outIndex2]
	}

	if len(out) == 0 {
		return nil, t("Nothing here matches what you like yet.")
	}

	return out, ""
}

// libSuggestRow is the "Suggested for you" row of a group (nil when the
// account didn't switch suggestions on or the kind has none).
func libSuggestRow(q libQuery, g *libGroup, load bool) gomponents.Node {
	if !suggestionsOn(q.User) || !suggest.Supported(g.Kind.Type) || watchKinds[g.Kind.Type] == "" {
		return nil
	}

	head := html.H6(
		html.Class("text-muted mb-2"),
		html.I(html.Class("fa-solid fa-wand-magic-sparkles me-1")),
		gomponents.Text(t("Suggested for you")),
	)

	// Scoring reads every unwatched title of the group: only on request
	// (or while cached), not with every Library page.
	rows, note, cached := cachedSuggestions(q, g)
	if !cached && !load {
		return html.Div(
			html.Class("mb-4 lib-cont-sec lib-suggest"),
			head,
			html.Button(
				html.Type("button"),
				html.Class("btn btn-sm btn-outline-secondary"),
				hx.Get(logger.JoinStrings("/library/suggest-row?group=", url.QueryEscape(g.Name))),
				hx.Target("closest .lib-suggest"),
				hx.Swap("outerHTML"),
				html.I(html.Class("fa-solid fa-wand-magic-sparkles me-1")),
				gomponents.Text(t("Show suggestions")),
				html.Span(html.Class("htmx-indicator spinner-border spinner-border-sm ms-2")),
			),
			html.StyleEl(
				gomponents.Raw(
					".lib-suggest .htmx-indicator{display:none}.lib-suggest .htmx-request .htmx-indicator{display:inline-block}",
				),
			),
		)
	}

	if !cached {
		rows, note = userSuggestions(q, g)
	}

	if len(rows) == 0 {
		return html.Div(
			html.Class("mb-4 lib-cont-sec lib-suggest"),
			head,
			html.P(html.Class("small text-muted mb-0"), gomponents.Text(note)),
		)
	}

	k := g.Kind
	cards := make([]gomponents.Node, 0, len(rows))

	for rowIndex := range rows {
		s := &rows[rowIndex]
		why := tf("Because you like %s", logger.JoinStringsSep(s.Reasons, ", "))

		cards = append(cards, html.Div(
			html.Class("lib-continue-card"),
			html.Title(logger.JoinStrings(s.Row.Title, " - ", why)),
			libOpenAttrs(k, &s.Row),
			html.Div(
				html.Class(
					logger.JoinStrings(
						"lib-cover",
						map[bool]string{true: " lib-continue-square"}[k.Square],
					),
				),
				html.Img(
					html.Src(libCoverURL(k, &s.Row)),
					html.Alt(""),
					gomponents.Attr("loading", "lazy"),
				),
				libWatchToggle(k, &s.Row),
				html.Button(
					html.Type("button"),
					html.Class("lib-continue-drop"),
					html.Title(t("Not interested: don’t suggest it again")),
					html.Aria("label", t("Not interested: don’t suggest it again")),
					gomponents.Attr(
						"onclick",
						logger.JoinStrings(
							"event.stopPropagation(); libSuggestDrop(this, ",
							jsString(k.Type),
							", ",
							strconv.FormatUint(uint64(s.Row.ID), 10),
							")",
						),
					),
					html.I(html.Class("fa-solid fa-xmark")),
				),
			),
			html.Div(html.Class("lib-title text-truncate"), gomponents.Text(s.Row.Title)),
			html.Div(
				html.Class("lib-sub text-truncate"),
				gomponents.Text(logger.JoinStringsSep(s.Reasons, " · ")),
			),
		))
	}

	return html.Div(
		html.Class("mb-4 lib-cont-sec lib-suggest"),
		head,
		html.Div(html.Class("lib-continue"), gomponents.Group(cards)),
		html.StyleEl(
			gomponents.Raw(libContinueCSS+".lib-continue-card:hover .lib-watch{opacity:1}"),
		),
	)
}

// HandleLibrarySuggestRow makes and renders the account's suggestions of
// a group (/library/suggest-row?group=).
func HandleLibrarySuggestRow(c *gin.Context) {
	q := libQueryFrom(c)

	g := libGroupByName(q.Group)
	if g == nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	c.String(http.StatusOK, renderComponentToString(libSuggestRow(q, q.shared(g), true)))
}

// renderSuggestionsSetting is the account's switch for suggestions (My
// Account).
func renderSuggestionsSetting(on bool, save string) gomponents.Node {
	return gomponents.Group([]gomponents.Node{
		html.H6(
			html.Class("mt-4 pb-1 border-bottom fw-semibold"),
			gomponents.Text(t("Suggestions")),
		),
		html.Div(
			html.Class("form-check"),
			html.Input(
				html.Type("checkbox"),
				html.Class("form-check-input"),
				html.ID("acc_"+settingSuggestions),
				html.Name(settingSuggestions),
				gomponents.If(on, html.Checked()),
				gomponents.Attr("onchange", save),
			),
			html.Label(
				html.Class("form-check-label"),
				html.For("acc_"+settingSuggestions),
				gomponents.Text(t("Suggest what to watch, hear or read next")),
			),
		),
		html.Div(
			html.Class("form-text mb-3"),
			gomponents.Text(
				t(
					"The Library shows a row Suggested for you (its button makes them, they are kept for half an hour): titles you haven’t watched yet that share genres, years, cast, studios, artists or authors with what you watched and rated well. Rate titles, episodes, tracks, cast, artists and authors with the star button to improve them. Only you see your suggestions and ratings.",
				),
			),
		),
	})
}
