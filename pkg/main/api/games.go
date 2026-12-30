package api

import (
	"archive/zip"
	"compress/flate"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"github.com/gin-gonic/gin"
)

// The Games page: the game collections ([[media.games]]) an account may
// see (game_<name> among its media groups), played in the browser with
// EmulatorJS where the system has a core, else listed for download.

// gameDefaultPageSize is the games of a page unless the account chose
// another size (libPageSizes; 0 all).
const gameDefaultPageSize = 100

// gameGroups are the game groups of the account.
func gameGroups(acc *userAccess) []string {
	var out []string

	items := config.GetSettingsGameAll()
	for itemIndex := range items {
		g := items[itemIndex]
		if g.Name != "" && acc.wholeGroup(logger.JoinStrings(config.GamePrefix, g.Name)) {
			out = append(out, g.Name)
		}
	}

	return out
}

// gameQuery is the grid's filter.
type gameQuery struct {
	Group, Search, Sort string
	System, Genre       []string // several: any of them
	YearFrom, YearTo    int      // release year, 0 open
	Age                 int      // highest age rating, -1 any
	Variants            bool     // every file, not the best one per title
	Hidden              bool     // bad dumps, hacks, pirate copies too
	Fav                 bool
	User                string // whose favorites
	Page                int    // from 1
	Size                int    // games per page, 0 all
	Lang                string
}

// gameAges are the age filter's choices.
var gameAges = []int{0, 6, 12, 16, 18}

// gameReleaseYear is a game's year: of its release date, else of its file
// name.
const gameReleaseYear = "coalesce(nullif(cast(substr(g.release_date, 1, 4) as integer), 0), g.year)"

func gameQueryOf(v url.Values, lang string) gameQuery {
	q := gameQuery{
		Group: v.Get(
			"group",
		),
		System: filterValues(v["system"]),
		Search: strings.TrimSpace(v.Get("q")),
		Sort:   v.Get("sort"),
		Variants: v.Get(
			"variants",
		) == "1",
		Hidden: v.Get("hidden") == "1",
		Fav:    v.Get("fav") == "1",
		Lang:   lang,
		Genre:  filterValues(v["genre"]),
		Age:    -1,
	}

	q.Page, _ = strconv.Atoi(v.Get("page"))
	if q.Page < 1 {
		q.Page = 1
	}

	// Any size up to 1000 works; the page offers libPageSizes.
	q.Size = gameDefaultPageSize
	if v.Get("size") == "all" {
		q.Size = 0
	} else if n, err := strconv.Atoi(v.Get("size")); err == nil && n > 0 && n <= 1000 {
		q.Size = n
	}

	q.YearFrom, _ = strconv.Atoi(v.Get("year_from"))
	q.YearTo, _ = strconv.Atoi(v.Get("year_to"))

	if a, err := strconv.Atoi(v.Get("age")); err == nil && slices.Contains(gameAges, a) {
		q.Age = a
	}

	return q
}

func (q gameQuery) values() url.Values {
	v := url.Values{}

	for mapKey, s := range map[string]string{"group": q.Group, "q": q.Search, "sort": q.Sort} {
		if s != "" {
			v.Set(mapKey, s)
		}
	}

	for mapKey2, s := range map[string][]string{"system": q.System, "genre": q.Genre} {
		if len(s) > 0 {
			v[mapKey2] = s
		}
	}

	for mapKey3, n := range map[string]int{"year_from": q.YearFrom, "year_to": q.YearTo} {
		if n > 0 {
			v.Set(mapKey3, strconv.Itoa(n))
		}
	}

	if q.Age >= 0 {
		v.Set("age", strconv.Itoa(q.Age))
	}

	for mapKey4, b := range map[string]bool{"variants": q.Variants, "hidden": q.Hidden, "fav": q.Fav} {
		if b {
			v.Set(mapKey4, "1")
		}
	}

	if q.Page > 1 {
		v.Set("page", strconv.Itoa(q.Page))
	}

	if q.Size != gameDefaultPageSize {
		v.Set("size", q.sizeParam())
	}

	return v
}

func (q gameQuery) sizeParam() string {
	if q.Size == 0 {
		return "all"
	}

	return strconv.Itoa(q.Size)
}

// gameFlagSQL is true for games with one of the flags.
func gameFlagSQL(flags []string) string {
	parts := make([]string, len(flags))
	for flagIndex := range flags {
		parts[flagIndex] = logger.JoinStrings(
			"instr(',' || g.flags || ',', ',",
			flags[flagIndex],
			",') > 0",
		)
	}

	return logger.JoinStrings("(", logger.JoinStringsSep(parts, " or "), ")")
}

func (q gameQuery) where() (string, []any) {
	conds := []string{"g.media_group = ? collate nocase"}
	args := []any{q.Group}

	if len(q.System) > 0 {
		conds = append(
			conds,
			logger.JoinStrings("g.system in (?", strings.Repeat(",?", len(q.System)-1), ")"),
		)

		items := q.System

		for itemIndex := range items {
			s := items[itemIndex]

			args = append(args, s)
		}
	}

	if !q.Hidden {
		conds = append(conds, logger.JoinStrings("not ", gameFlagSQL(games.Hidden)))
	}

	// The account's favorites (settings fav_games).
	if q.Fav {
		conds = append(conds, "g.id in (select value from json_each(?))")

		user := q.User

		args = append(args, itemFavoritesJSON(&user, new(favGamesKey)))
	}

	values := strings.Fields(q.Search)
	for valueIndex := range values {
		w := values[valueIndex]

		conds = append(
			conds,
			`(g.title like ? escape '\' or g.location like ? escape '\' or g.summary like ? escape '\')`,
		)

		like := logger.JoinStrings("%", likeEscape(w), "%")

		args = append(args, like, like, like)
	}

	if len(q.Genre) > 0 {
		genre := make([]string, len(q.Genre))
		for genreIndex := range q.Genre {
			genre[genreIndex] = "instr(', ' || lower(g.genres) || ', ', ', ' || lower(?) || ', ') > 0"

			args = append(args, q.Genre[genreIndex])
		}

		conds = append(conds, logger.JoinStrings("(", logger.JoinStringsSep(genre, " or "), ")"))
	}

	if q.YearFrom > 0 {
		conds = append(conds, gameReleaseYear+" >= ?")
		args = append(args, q.YearFrom)
	}

	if q.YearTo > 0 {
		conds = append(conds, gameReleaseYear+" between 1 and ?")
		args = append(args, q.YearTo)
	}

	// Games without a rating stay.
	if q.Age >= 0 {
		conds = append(conds, "g.age_min <= ?")
		args = append(args, q.Age)
	}

	return logger.JoinStringsSep(conds, " and "), args
}

// variantRank orders the files of one title: complete dumps first, then
// verified ones, then by region (the page language's first).
func (q gameQuery) variantRank() string {
	regions := []string{"USA", "World", "USA, Europe", "Europe", "Germany"}
	if q.Lang == "de" {
		regions = []string{"Germany", "Europe", "World", "USA, Europe", "USA"}
	}

	rank := "case g.region"
	for regionIndex := range regions {
		rank = logger.JoinStrings(
			rank,
			" when '",
			regions[regionIndex],
			"' then ",
			strconv.Itoa(regionIndex),
		)
	}

	rank = logger.JoinStrings(rank, " else 9 end")

	return logger.JoinStrings(gameFlagSQL(
		games.Hidden,
	), ", ", gameFlagSQL(
		[]string{"beta", "proto", "demo", "translation"},
	), ", instr(',' || g.flags || ',', ',verified,') = 0, ", rank, ", g.id")
}

func (q gameQuery) order() string {
	switch q.Sort {
	case "added":
		return " order by id desc"
	case "year":
		return " order by coalesce(nullif(cast(substr(release_date, 1, 4) as integer), 0), year) = 0, " +
			"coalesce(nullif(release_date, ''), year), title collate nocase"
	}

	return " order by title collate nocase, system"
}

// from is the games of the query: every file, or the best one per system
// and title.
func (q gameQuery) from() (string, []any) {
	where, args := q.where()
	if q.Variants {
		return logger.JoinStrings("(select g.* from games g where ", where, ")"), args
	}

	return logger.JoinStrings(
		"(select * from (select g.*, row_number() over (partition by g.system, lower(g.title) order by ",
		q.variantRank(),
		") as rn from games g where ",
		where,
		") where rn = 1)",
	), args
}

func gameRows(q gameQuery) []database.Game {
	from, args := q.from()

	// All: no limit (-1).
	limit, offset := -1, 0
	if q.Size > 0 {
		limit, offset = q.Size, (max(q.Page, 1)-1)*q.Size
	}

	args = append(args, limit, offset)

	rows := database.StructscanT[database.Game](
		false,
		uint(max(limit, 0)),
		logger.JoinStrings(
			"select ",
			database.GameColumns,
			" from ",
			from,
			q.order(),
			" limit ? offset ?",
		),
		args...)

	// Favorite is the account's.
	user := q.User
	favs := itemFavoriteSet(&user, new(favGamesKey))

	for rowIndex := range rows {
		rows[rowIndex].Favorite = favs[rows[rowIndex].ID]
	}

	return rows
}

func gameCount(q gameQuery) int {
	from, args := q.from()

	return database.Getdatarow[int](
		false,
		logger.JoinStrings("select count() from ", from),
		args...)
}

// gameGenres are the genres of the games matching the query's other
// filters (search, system, years, age, ...), sorted.
func gameGenres(q gameQuery) []photoFacet {
	q.Genre = nil

	where, args := q.where()

	rows := database.StructscanT[photoFacet](false, 0,
		logger.JoinStrings(
			"select g.genres as value, count(distinct g.system || lower(g.title)) as n from games g ",
			"where ",
			where,
			" and g.genres <> '' group by g.genres",
		), args...)

	counts := make(map[string]int)

	for rowIndex := range rows {
		r := rows[rowIndex]
		for g := range strings.SplitSeq(r.Value, ",") {
			if g = strings.TrimSpace(g); g != "" {
				counts[g] += r.Count
			}
		}
	}

	out := make([]photoFacet, 0, len(counts))
	for g, n := range counts {
		out = append(out, photoFacet{Value: g, Count: n})
	}

	sortFacets(out, nil)

	return out
}

// gameSystems are the systems of the games matching the query's other
// filters, sorted by name.
func gameSystems(q gameQuery) []photoFacet {
	q.System = nil

	where, args := q.where()

	out := database.StructscanT[photoFacet](
		false,
		64,
		logger.JoinStrings(
			"select g.system as value, count(distinct lower(g.title)) as n from games g where ",
			where,
			" group by g.system",
		),
		args...)

	sortFacets(out, func(v string) string { return games.SystemByID(v).Title })

	return out
}

// gameOf is the request's :id game when the account may see its group.
func gameOf(c *gin.Context) *database.Game {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return nil
	}

	g, err := database.GetGame(new(uint(id)))
	if err != nil || g == nil || g.ID == 0 ||
		!accessOf(c).wholeGroup(logger.JoinStrings(config.GamePrefix, g.MediaGroup)) {
		c.AbortWithStatus(http.StatusNotFound)

		return nil
	}

	return g
}

// HandleGameCover sends a game's cover (/games/cover/:id).
func HandleGameCover(c *gin.Context) {
	g := gameOf(c)
	if g == nil {
		return
	}

	path, err := games.CoverThumb(c.Request.Context(), g)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	c.Header("Cache-Control", "private, max-age=604800")
	c.File(path)
}

// HandleGameROM sends a game's file to the emulator
// (/games/rom/:id/*name; the name gives EmulatorJS the extension).
func HandleGameROM(c *gin.Context) {
	g := gameOf(c)
	if g == nil {
		return
	}

	c.Header("Content-Type", "application/octet-stream")
	c.Header("Cache-Control", "private, max-age=86400")

	// EmulatorJS unpacks archives and starts their first file; DOSBox Pure
	// needs the game's ZIP whole (it finds the program itself): the ZIP goes
	// inside another one as .dosz. An unpacked game's folder is packed too
	// (its main file first).
	dir := games.GameDir(g.Location)
	zipped := strings.EqualFold(filepath.Ext(g.Location), ".zip")
	sys := games.PlayWith(g, c.Query("as"))
	dos := sys.ID == "dos"

	if !(dos && (zipped || dir != "")) && !games.ServesFolder(g, sys) {
		c.File(g.Location)

		return
	}

	// Packed once into the cache and sent from there, with its size (HEAD
	// too: EmulatorJS asks first, which builds it).
	launch := games.LaunchOf(g)

	conf := ""
	if launch != nil && dos {
		conf = launch.Conf
	}

	key := games.PackKey(g.Location, g.FileSize, g.FileMtime, sys.Key(), conf)

	pack, err := games.CachedPack(key, func(out io.Writer) error {
		return writeGamePack(out, g, sys, launch, dir, zipped)
	})
	if err != nil {
		logger.Logtype("warn", 0).
			Err(err).
			Str("file", g.Location).
			Msg("Games: packing the game failed")
		logger.Media(logger.MediaGames).
			Err(err).
			Str("file", g.Location).
			Msg("packing the game failed")
		c.AbortWithStatus(http.StatusInternalServerError)

		return
	}

	c.File(pack)
}

// writeGamePack writes what EmulatorJS gets for a game it can't take as it
// is: an unpacked folder as a zip; for DOSBox Pure the game (the
// collection's start: C: with DOSBOX.CONF; a zip; a folder) as .dosz in a
// zip. The outer zip is compressed for the way (EmulatorJS unpacks it); the
// .dosz stays stored, as DOSBox Pure reads in it.
func writeGamePack(
	out io.Writer,
	g *database.Game,
	sys games.System,
	launch *games.DOSBoxLaunch,
	dir string,
	zipped bool,
) error {
	if sys.ID != "dos" {
		return games.WriteDirZip(out, dir, g.Location)
	}

	zw := zip.NewWriter(out)
	zw.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(w, flate.BestSpeed)
	})

	base := strings.TrimSuffix(filepath.Base(g.Location), filepath.Ext(g.Location))

	var err error

	switch {
	case launch != nil:
		var w io.Writer

		if w, err = zw.CreateHeader(
			&zip.FileHeader{Name: logger.JoinStrings(base, ".dosz"), Method: zip.Deflate},
		); err == nil {
			err = games.WriteDOSBoxGame(w, g, launch)
		}

	case zipped:
		// Already compressed: stored.
		err = zipFile(zw, g.Location, logger.JoinStrings(base, ".dosz"))

	default:
		var w io.Writer

		if w, err = zw.CreateHeader(
			&zip.FileHeader{
				Name:   logger.JoinStrings(filepath.Base(dir), ".dosz"),
				Method: zip.Deflate,
			},
		); err == nil {
			err = games.WriteDirZip(w, dir, "")
		}
	}

	if err != nil {
		return err
	}

	return zw.Close()
}

// HandleGameDownload sends a game's file as download
// (/games/download/:id), for accounts that may download.
func HandleGameDownload(c *gin.Context) {
	g := gameOf(c)
	if g == nil || refuseGroupDownload(c, logger.JoinStrings(config.GamePrefix, g.MediaGroup)) {
		return
	}

	// An unpacked game or a console dump of several files: its folder as a zip.
	dir := games.GameDir(g.Location)
	if st, err := os.Stat(g.Location); err == nil && st.IsDir() {
		dir = g.Location
	}

	if dir != "" {
		c.Header("Content-Type", "application/zip")
		c.Header("Content-Disposition", attachment(logger.JoinStrings(filepath.Base(dir), ".zip")))

		if err := games.WriteDirZip(c.Writer, dir, ""); err != nil {
			logger.Logtype("warn", 0).Err(err).Str("folder", dir).Msg("Games: download failed")
		}

		return
	}

	c.Header("Content-Disposition", attachment(filepath.Base(g.Location)))
	c.File(g.Location)
}

// HandleGameUnpack unpacks a game's zip into a folder beside it, deletes the
// zip and scans the game's group (/games/unpack/:id, admins; in the
// background: the scan status tells when it's done).
func HandleGameUnpack(c *gin.Context) {
	if !accessOf(c).Admin() {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Only admins can unpack games.")})

		return
	}

	g := gameOf(c)
	if g == nil {
		return
	}

	if !games.CanUnpack(g) {
		c.JSON(
			http.StatusBadRequest,
			gin.H{"error": t("This game isn't a zip, or a folder of its name exists already.")},
		)

		return
	}

	if games.Scanning() {
		c.JSON(
			http.StatusConflict,
			gin.H{"error": t("A scan or unpack is running: try again when it's done.")},
		)

		return
	}

	go games.UnpackAndScan(context.Background(), g)

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandleGameDelete deletes a game's file (an unpacked game's folder) and
// its row (/games/delete/:id, admins).
func HandleGameDelete(c *gin.Context) {
	if !accessOf(c).Admin() {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Only admins can delete games.")})

		return
	}

	g := gameOf(c)
	if g == nil {
		return
	}

	if games.Scanning() {
		c.JSON(
			http.StatusConflict,
			gin.H{"error": t("A scan or unpack is running: try again when it's done.")},
		)

		return
	}

	if err := games.DeleteGame(g); err != nil {
		logger.Logtype("error", 0).Err(err).Str("file", g.Location).Msg("Games: delete")
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	logger.Logtype("info", 0).
		Str("file", g.Location).
		Str("user", accessOf(c).Name).
		Msg("Games: deleted")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandleGameDeleteMany deletes the chosen games like HandleGameDelete
// (/games/delete: id repeated, admins); unknown ids and failures are
// skipped. Answers the deleted ids and the number skipped.
func HandleGameDeleteMany(c *gin.Context) {
	acc := accessOf(c)
	if !acc.Admin() {
		c.JSON(http.StatusForbidden, gin.H{"error": t("Only admins can delete games.")})

		return
	}

	if games.Scanning() {
		c.JSON(
			http.StatusConflict,
			gin.H{"error": t("A scan or unpack is running: try again when it's done.")},
		)

		return
	}

	deleted := make([]uint, 0)
	skipped := 0

	var lastErr error

	items := c.PostFormArray("id")
	for itemIndex := range items {
		s := items[itemIndex]

		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			continue
		}

		g, err := database.GetGame(new(uint(n)))
		if err != nil || g == nil || g.ID == 0 {
			skipped++

			continue
		}

		if err := games.DeleteGame(g); err != nil {
			logger.Logtype("error", 0).Err(err).Str("file", g.Location).Msg("Games: delete")

			lastErr = err
			skipped++

			continue
		}

		logger.Logtype("info", 0).
			Str("file", g.Location).
			Str("user", acc.Name).
			Msg("Games: deleted")

		deleted = append(deleted, g.ID)
	}

	if len(deleted) == 0 && lastErr != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": lastErr.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"deleted": deleted, "skipped": skipped})
}

// HandleGameBios sends the BIOS archive of a game's system
// (/games/bios/:id).
func HandleGameBios(c *gin.Context) {
	g := gameOf(c)
	if g == nil {
		return
	}

	bios := games.BiosFile(g.Location)
	if bios == "" {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	c.Header("Content-Type", "application/octet-stream")
	c.File(bios)
}

// HandleGameEJS serves EmulatorJS's files (/games/ejs/*path),
// fetched from its CDN on first use.
func HandleGameEJS(c *gin.Context) {
	rel := strings.TrimPrefix(c.Param("path"), "/")

	path, err := games.EJSFile(c.Request.Context(), rel)
	if err != nil {
		if errors.Is(err, games.ErrNoFile) {
			c.AbortWithStatus(http.StatusNotFound)
		} else {
			c.String(http.StatusBadGateway, err.Error())
		}

		return
	}

	// The cross-origin isolated player page needs it marked same-origin.
	c.Header("Cross-Origin-Resource-Policy", "same-origin")
	c.Header("Cache-Control", "private, max-age=2592000")

	switch {
	case strings.HasSuffix(rel, ".js"):
		c.Header("Content-Type", "text/javascript; charset=utf-8")
	case strings.HasSuffix(rel, ".data"), strings.HasSuffix(rel, ".wasm"):
		c.Header("Content-Type", "application/octet-stream")
	}

	c.File(path)
}

// HandleGamePlayed records a play (/games/played: id, session,
// seconds): a new session starts a play, later calls add the time.
func HandleGamePlayed(c *gin.Context) {
	acc := accessOf(c)

	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown game")})

		return
	}

	g, err := database.GetGame(new(uint(id)))
	if err != nil || g == nil || g.ID == 0 ||
		!acc.wholeGroup(logger.JoinStrings(config.GamePrefix, g.MediaGroup)) {
		c.JSON(http.StatusNotFound, gin.H{"error": t("Unknown game")})

		return
	}

	title := logger.JoinStrings(g.Title, " (", games.SystemByID(g.System).Title, ")")

	if session, err := strconv.ParseUint(c.PostForm("session"), 10, 64); err == nil && session > 0 {
		seconds, _ := strconv.ParseFloat(c.PostForm("seconds"), 64)
		database.AddPlaySeconds(new(uint(session)), new(min(max(seconds, 0), 600)), new(""))
		c.JSON(http.StatusOK, gin.H{"session": session})

		return
	}

	_ = database.PlayProgress(
		&database.PlayHistory{Username: acc.Name, Kind: "game", FileID: g.ID, Title: title},
		true,
	)

	session := database.StartPlaySession(
		&acc.Name,
		new("game"),
		&g.ID,
		&title,
		new("browser"),
		&g.System,
		new(false),
	)
	c.JSON(http.StatusOK, gin.H{"session": session})
}

// HandleGameFavorite marks a game as a favorite of the account
// (/games/favorite: id, on=1), of a group it sees.
func HandleGameFavorite(c *gin.Context) {
	acc := accessOf(c)

	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown game")})

		return
	}

	g, err := database.GetGame(new(uint(id)))
	if err != nil || g == nil || g.ID == 0 ||
		!acc.wholeGroup(logger.JoinStrings(config.GamePrefix, g.MediaGroup)) {
		c.JSON(http.StatusNotFound, gin.H{"error": t("Unknown game")})

		return
	}

	if err := setItemFavorites(
		new(accName(acc)),
		new(favGamesKey),
		[]uint{g.ID},
		c.PostForm("on") == "1",
	); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandleGameScan starts a scan of the game groups (/games/scan),
// admins only; GET answers the state.
func HandleGameScan(c *gin.Context) {
	if c.Request.Method == http.MethodPost {
		if !accessOf(c).Admin() {
			c.JSON(http.StatusForbidden, gin.H{"error": "admins only"})

			return
		}

		if !games.Scanning() {
			go games.ScanAll(context.Background())
		}
	}

	c.JSON(
		http.StatusOK,
		gin.H{"running": games.Scanning(), "last": games.LastScan(), "unpack": games.LastUnpack()},
	)
}

// gameVariants are the other files of a game's title on its system.
func gameVariants(g *database.Game) []database.Game {
	all := database.StructscanT[database.Game](false, 16, "select "+database.GameColumns+
		" from games where media_group = ? and system = ? and lower(title) = lower(?) order by region, flags, location limit 200",
		&g.MediaGroup, &g.System, &g.Title)

	return slices.DeleteFunc(all, func(x database.Game) bool { return x.ID == g.ID })
}

// The game jobs (Scheduled Jobs): "Scan Games" every interval_game_scan, and
// "Games: Downloads and Covers" every 30 minutes: finished downloads of
// wanted games are imported, wanted games searched and ROM covers looked up.
const (
	gameScanJob      = "ScanGames"
	gameDownloadsJob = "GameDownloads"
)

func init() {
	utils.RegisterGlobalJob(gameScanJob, func(ctx context.Context) error {
		if len(config.GetSettingsGameAll()) > 0 {
			games.ScanAll(ctx)
		}

		return nil
	})
	utils.RegisterGlobalJob(gameDownloadsJob, func(ctx context.Context) error {
		if len(config.GetSettingsGameAll()) == 0 {
			return nil
		}

		ctx, cancel := context.WithTimeout(ctx, 25*time.Minute)
		defer cancel()

		games.ImportFinished(ctx)
		games.SearchWanted(ctx, 0, "")
		games.LookupMetadata(ctx) // first: its covers save ScreenScraper lookups
		games.LookupCovers(ctx)

		return nil
	})
}
