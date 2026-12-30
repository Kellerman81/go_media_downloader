package api

import (
	"net/http"
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The account's own ratings (1 to 5 stars) of titles, episodes, tracks,
// cast, artists and authors: a star button with a menu in the Library,
// saved by metadata id (database.SetRating). The suggestions weigh by them.

// libRateButton is the star button that rates an item (kind of
// database.RatingKinds, its metadata id); cur is the account's rating;
// small for the rows of episodes and tracks; label names what is rated
// ("" for the title itself).
func libRateButton(kind string, id uint, cur int, small bool, label string) gomponents.Node {
	if id == 0 {
		return nil
	}

	title := t("Rate it")
	if label != "" {
		title = tf("Rate %s", label)
	}

	class := logger.JoinStrings(
		"btn btn-sm dropdown-toggle lib-rate ",
		map[bool]string{true: "btn-warning", false: "btn-outline-warning"}[cur > 0],
	)
	if small {
		class = logger.JoinStrings(class, " py-0 me-1")
	}

	items := make([]gomponents.Node, 0, database.MaxRating+2)
	for n := database.MaxRating; n >= 1; n-- {
		items = append(items, html.Li(html.Button(
			html.Type("button"),
			html.Class(
				logger.JoinStrings(
					"dropdown-item text-warning",
					map[bool]string{true: " active"}[n == cur],
				),
			),
			html.Aria("label", tf("%d of 5 stars", n)),
			gomponents.Attr("onclick", logger.JoinStrings("libRate(this, ", strconv.Itoa(n), ")")),
			gomponents.Text(libStars(n)),
		)))
	}

	items = append(items,
		html.Li(html.Hr(html.Class("dropdown-divider"))),
		html.Li(html.Button(
			html.Type("button"),
			html.Class("dropdown-item small"),
			gomponents.If(cur == 0, html.Disabled()),
			gomponents.Attr("onclick", "libRate(this, 0)"),
			gomponents.Text(t("Remove my rating")),
		)),
	)

	return html.Div(
		html.Class("btn-group lib-rate-group"),
		html.Data("kind", kind),
		html.Data("id", strconv.FormatUint(uint64(id), 10)),
		html.Button(
			html.Type("button"),
			html.Class(class),
			html.Title(title),
			html.Aria("label", title),
			gomponents.Attr("data-bs-toggle", "dropdown"),
			html.Aria("expanded", "false"),
			html.I(
				html.Class(
					logger.JoinStrings(
						map[bool]string{true: "fa-solid", false: "fa-regular"}[cur > 0],
						" fa-star",
					),
				),
			),
			html.Span(
				html.Class("lib-rate-n ms-1"),
				gomponents.If(cur > 0, gomponents.Text(strconv.Itoa(cur))),
			),
			gomponents.If(
				label != "" && !small,
				html.Span(html.Class("ms-1"), gomponents.Text(label)),
			),
		),
		html.Ul(html.Class("dropdown-menu"), gomponents.Group(items)),
	)
}

// libStars draws n of 5 stars as text.
func libStars(n int) string {
	s := ""
	for maxRatingIndex := 1; maxRatingIndex <= database.MaxRating; maxRatingIndex++ {
		s = logger.JoinStrings(s, map[bool]string{true: "★", false: "☆"}[maxRatingIndex <= n])
	}

	return s
}

// ratingJS saves a rating from a libRateButton menu.
const ratingJS = `
function libRate(item, n) {
	var g = item.closest('.lib-rate-group');
	libPlaylistPost('/library/rate', { kind: g.dataset.kind, id: g.dataset.id, rating: n })
		.then(function () {
			var btn = g.querySelector('.lib-rate');
			btn.classList.toggle('btn-warning', n > 0);
			btn.classList.toggle('btn-outline-warning', n === 0);
			btn.querySelector('i').className = (n > 0 ? 'fa-solid' : 'fa-regular') + ' fa-star';
			btn.querySelector('.lib-rate-n').textContent = n > 0 ? n : '';
			g.querySelectorAll('.dropdown-item.text-warning').forEach(function (b, i) { b.classList.toggle('active', 5 - i === n); });
			g.querySelector('.dropdown-item.small').disabled = n === 0;
		})
		.catch(function (e) { libNotify('error', e.message); });
}`

// HandleLibraryRate saves the account's rating of an item
// (/library/rate: kind, id, rating 0-5; 0 removes it).
func HandleLibraryRate(c *gin.Context) {
	kind := c.PostForm("kind")
	id, _ := strconv.ParseUint(c.PostForm("id"), 10, 64)
	rating, err := strconv.Atoi(c.PostForm("rating"))

	table, ok := database.RatingKinds[kind]
	if !ok || err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid rating"})

		return
	}

	// A title kind is rated only when the account sees the title.
	if k := libKindByType(kind); k != nil && !accessOf(c).allowsDB(k, &id) ||
		table != "" &&
			!database.Getdatarow[bool](
				false,
				logger.JoinStrings("SELECT EXISTS (SELECT 1 FROM ", table, " WHERE id = ?)"),
				&id,
			) {
		c.JSON(http.StatusNotFound, gin.H{"error": t("entry not found")})

		return
	}

	if err := database.SetRating(
		new(accName(accessOf(c))),
		&kind,
		new(uint(id)),
		&rating,
	); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	suggestionsChanged(accName(accessOf(c)))

	c.JSON(http.StatusOK, gin.H{"rating": rating})
}

// libItemRatings is the account's ratings the detail dialog of a kind
// shows: the title's kind and its author or artist, the episodes of a
// series, the tracks of an album.
func libItemRatings(user *string, k *libKind) map[string]map[uint]int {
	kinds := []string{k.Type}

	switch k.Type {
	case "series":
		kinds = append(kinds, "episode")
	case "album":
		kinds = append(kinds, "track", "artist")
	case "book", "audiobook":
		kinds = append(kinds, "author")
	}

	out := make(map[string]map[uint]int, len(kinds))
	for kindIndex := range kinds {
		kind := kinds[kindIndex]

		out[kind] = database.RatingsOf(user, &kind)
	}

	return out
}

// libCreatorQuery finds the first artist of an album or author of a book
// or audiobook (by metadata id), with the rating kind.
var libCreatorQuery = map[string][2]string{
	"album": {
		"artist",
		"SELECT ar.id, ar.name FROM dbalbum_artists daa INNER JOIN dbartists ar ON ar.id = daa.dbartist_id " +
			"WHERE daa.dbalbum_id = ? ORDER BY daa.position LIMIT 1",
	},
	"audiobook": {
		"author",
		"SELECT au.id, au.name FROM dbaudiobook_authors daa INNER JOIN dbauthors au ON au.id = daa.dbauthor_id " +
			"WHERE daa.dbaudiobook_id = ? ORDER BY daa.position LIMIT 1",
	},
	"book": {
		"author",
		"SELECT au.id, au.name FROM dbbooks d INNER JOIN dbauthors au ON au.id = d.dbauthor_id WHERE d.id = ?",
	},
}

// libCreatorRating rates the artist of an album or author of a book or
// audiobook in its detail dialog.
func libCreatorRating(it *libItem) gomponents.Node {
	q, ok := libCreatorQuery[it.Kind.Type]
	if !ok {
		return nil
	}

	r := database.StructscanT[struct {
		ID   uint   `db:"id"`
		Name string `db:"name"`
	}](false, 1, q[1], &it.DbID)
	if len(r) == 0 || r[0].Name == "" {
		return nil
	}

	return libRateButton(q[0], r[0].ID, it.Ratings[q[0]][r[0].ID], false, r[0].Name)
}
