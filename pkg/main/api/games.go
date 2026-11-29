package api

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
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

const gamePageSize = 120

// gameGroups are the game groups of the account.
func gameGroups(acc *userAccess) []string {
	var out []string

	for _, g := range config.GetSettingsGameAll() {
		if g.Name != "" && acc.wholeGroup(config.GamePrefix+g.Name) {
			out = append(out, g.Name)
		}
	}

	return out
}

// gameQuery is the grid's filter.
type gameQuery struct {
	Group, System, Search, Sort string
	Variants                    bool // every file, not the best one per title
	Hidden                      bool // bad dumps, hacks, pirate copies too
	Fav                         bool
	Page                        int
	Lang                        string
}

func gameQueryOf(v url.Values, lang string) gameQuery {
	q := gameQuery{
		Group: v.Get(
			"group",
		),
		System: v.Get("system"),
		Search: strings.TrimSpace(v.Get("q")),
		Sort:   v.Get("sort"),
		Variants: v.Get(
			"variants",
		) == "1",
		Hidden: v.Get("hidden") == "1",
		Fav:    v.Get("fav") == "1",
		Lang:   lang,
	}

	q.Page, _ = strconv.Atoi(v.Get("page"))

	return q
}

func (q gameQuery) values() url.Values {
	v := url.Values{}

	for k, s := range map[string]string{"group": q.Group, "system": q.System, "q": q.Search, "sort": q.Sort} {
		if s != "" {
			v.Set(k, s)
		}
	}

	for k, b := range map[string]bool{"variants": q.Variants, "hidden": q.Hidden, "fav": q.Fav} {
		if b {
			v.Set(k, "1")
		}
	}

	return v
}

// gameFlagSQL is true for games with one of the flags.
func gameFlagSQL(flags []string) string {
	parts := make([]string, len(flags))
	for i, f := range flags {
		parts[i] = "instr(',' || g.flags || ',', '," + f + ",') > 0"
	}

	return "(" + strings.Join(parts, " or ") + ")"
}

func (q gameQuery) where() (string, []any) {
	conds := []string{"g.media_group = ? collate nocase"}
	args := []any{q.Group}

	if q.System != "" {
		conds = append(conds, "g.system = ?")
		args = append(args, q.System)
	}

	if !q.Hidden {
		conds = append(conds, "not "+gameFlagSQL(games.Hidden))
	}

	if q.Fav {
		conds = append(conds, "g.favorite = 1")
	}

	for _, w := range strings.Fields(q.Search) {
		conds = append(conds, `(g.title like ? escape '\' or g.location like ? escape '\')`)

		like := "%" + likeEscape(w) + "%"

		args = append(args, like, like)
	}

	return strings.Join(conds, " and "), args
}

// variantRank orders the files of one title: complete dumps first, then
// verified ones, then by region (the page language's first).
func (q gameQuery) variantRank() string {
	regions := []string{"USA", "World", "USA, Europe", "Europe", "Germany"}
	if q.Lang == "de" {
		regions = []string{"Germany", "Europe", "World", "USA, Europe", "USA"}
	}

	rank := "case g.region"
	for i, r := range regions {
		rank += " when '" + r + "' then " + strconv.Itoa(i)
	}

	rank += " else 9 end"

	return gameFlagSQL(
		games.Hidden,
	) + ", " + gameFlagSQL(
		[]string{"beta", "proto", "demo", "translation"},
	) +
		", instr(',' || g.flags || ',', ',verified,') = 0, " + rank + ", g.id"
}

func (q gameQuery) order() string {
	switch q.Sort {
	case "added":
		return " order by id desc"
	case "year":
		return " order by year = 0, year, title collate nocase"
	}

	return " order by title collate nocase, system"
}

// from is the games of the query: every file, or the best one per system
// and title.
func (q gameQuery) from() (string, []any) {
	where, args := q.where()
	if q.Variants {
		return "(select g.* from games g where " + where + ")", args
	}

	return "(select * from (select g.*, row_number() over (partition by g.system, lower(g.title) order by " + q.variantRank() +
		") as rn from games g where " + where + ") where rn = 1)", args
}

func gameRows(q gameQuery) []database.Game {
	from, args := q.from()

	args = append(args, gamePageSize, q.Page*gamePageSize)

	return database.StructscanT[database.Game](
		false,
		gamePageSize,
		"select "+database.GameColumns+" from "+from+q.order()+" limit ? offset ?",
		args...)
}

func gameCount(q gameQuery) int {
	from, args := q.from()
	return database.Getdatarow[int](false, "select count() from "+from, args...)
}

// gameSystems are the systems of a group with their number of titles.
func gameSystems(group string) []photoFacet {
	return database.StructscanT[photoFacet](
		false,
		64,
		"select system as value, count(distinct lower(title)) as n from games "+
			"where media_group = ? collate nocase group by system order by system collate nocase",
		group,
	)
}

// gameOf is the request's :id game when the account may see its group.
func gameOf(c *gin.Context) *database.Game {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil {
		c.AbortWithStatus(http.StatusNotFound)

		return nil
	}

	g, err := database.GetGame(uint(id))
	if err != nil || g == nil || g.ID == 0 ||
		!accessOf(c).wholeGroup(config.GamePrefix+g.MediaGroup) {
		c.AbortWithStatus(http.StatusNotFound)

		return nil
	}

	return g
}

// HandleGameCover sends a game's cover (/admin/games/cover/:id).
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
// (/admin/games/rom/:id/*name; the name gives EmulatorJS the extension).
func HandleGameROM(c *gin.Context) {
	g := gameOf(c)
	if g == nil {
		return
	}

	c.Header("Content-Type", "application/octet-stream")
	c.Header("Cache-Control", "private, max-age=86400")

	// EmulatorJS unpacks archives and starts their first file; DOSBox Pure
	// needs the game's ZIP whole (it finds the program itself): the ZIP goes
	// inside another one as .dosz. An unpacked game's folder is packed on
	// the way (its main file first).
	dir := games.GameDir(g.Location)
	zipped := strings.EqualFold(filepath.Ext(g.Location), ".zip")
	dos := games.PlayAs(g).ID == "dos"

	if !(dos && (zipped || dir != "")) && !games.ServesFolder(g) {
		c.File(g.Location)

		return
	}

	if c.Request.Method == http.MethodHead {
		return // EmulatorJS asks first; the size is unknown before packing
	}

	var err error

	launch := games.LaunchOf(g)

	switch {
	case !dos:
		err = games.WriteDirZip(c.Writer, dir, g.Location)
	case launch != nil:
		// The collection's start: C: with DOSBOX.CONF, inside as .dosz.
		zw := zip.NewWriter(c.Writer)

		var w io.Writer

		name := strings.TrimSuffix(filepath.Base(g.Location), filepath.Ext(g.Location)) + ".dosz"
		if w, err = zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store}); err == nil {
			if err = games.WriteDOSBoxGame(w, g, launch); err == nil {
				err = zw.Close()
			}
		}

	case zipped:
		zw := zip.NewWriter(c.Writer)
		if err = zipFile(
			zw,
			g.Location,
			strings.TrimSuffix(filepath.Base(g.Location), filepath.Ext(g.Location))+".dosz",
		); err == nil {
			err = zw.Close()
		}

	default:
		zw := zip.NewWriter(c.Writer)

		var w io.Writer

		if w, err = zw.CreateHeader(
			&zip.FileHeader{Name: filepath.Base(dir) + ".dosz", Method: zip.Store},
		); err == nil {
			if err = games.WriteDirZip(w, dir, ""); err == nil {
				err = zw.Close()
			}
		}
	}

	if err != nil {
		logger.Logtype("warn", 0).
			Err(err).
			Str("file", g.Location).
			Msg("Games: sending the game failed")
		c.AbortWithStatus(http.StatusInternalServerError)
	}
}

// HandleGameDownload sends a game's file as download
// (/admin/games/download/:id), for accounts that may download.
func HandleGameDownload(c *gin.Context) {
	if !accessOf(c).CanDownload() {
		c.String(http.StatusForbidden, t("downloads are not enabled for this account"))

		return
	}

	g := gameOf(c)
	if g == nil {
		return
	}

	// An unpacked game: its folder as a zip.
	if dir := games.GameDir(g.Location); dir != "" {
		c.Header("Content-Type", "application/zip")
		c.Header("Content-Disposition", attachment(filepath.Base(dir)+".zip"))

		if err := games.WriteDirZip(c.Writer, dir, ""); err != nil {
			logger.Logtype("warn", 0).Err(err).Str("folder", dir).Msg("Games: download failed")
		}

		return
	}

	c.Header("Content-Disposition", attachment(filepath.Base(g.Location)))
	c.File(g.Location)
}

// HandleGameUnpack unpacks a game's zip into a folder beside it, deletes the
// zip and scans the game's group (/admin/games/unpack/:id, admins; in the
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

// HandleGameBios sends the BIOS archive of a game's system
// (/admin/games/bios/:id).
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

// HandleGameEJS serves EmulatorJS's files (/admin/games/ejs/*path),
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

// HandleGamePlayed records a play (/admin/games/played: id, session,
// seconds): a new session starts a play, later calls add the time.
func HandleGamePlayed(c *gin.Context) {
	acc := accessOf(c)

	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown game")})

		return
	}

	g, err := database.GetGame(uint(id))
	if err != nil || g == nil || g.ID == 0 || !acc.wholeGroup(config.GamePrefix+g.MediaGroup) {
		c.JSON(http.StatusNotFound, gin.H{"error": t("Unknown game")})

		return
	}

	title := g.Title + " (" + games.SystemByID(g.System).Title + ")"

	if session, err := strconv.ParseUint(c.PostForm("session"), 10, 64); err == nil && session > 0 {
		seconds, _ := strconv.ParseFloat(c.PostForm("seconds"), 64)
		database.AddPlaySeconds(uint(session), min(max(seconds, 0), 600), "")
		c.JSON(http.StatusOK, gin.H{"session": session})

		return
	}

	_ = database.PlayProgress(
		&database.PlayHistory{Username: acc.Name, Kind: "game", FileID: g.ID, Title: title},
		true,
	)

	session := database.StartPlaySession(acc.Name, "game", g.ID, title, "browser", g.System, false)
	c.JSON(http.StatusOK, gin.H{"session": session})
}

// HandleGameFavorite marks a game as favorite (/admin/games/favorite: id,
// on=1), admins only.
func HandleGameFavorite(c *gin.Context) {
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	if err != nil || !accessOf(c).Admin() {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Unknown game")})

		return
	}

	database.SetGameFavorite(uint(id), c.PostForm("on") == "1")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// HandleGameScan starts a scan of the game groups (/admin/games/scan),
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

// The game jobs (Scheduled Jobs): "Scan Games" every game_scan_hours, and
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
		games.SearchWanted(ctx, 0)
		games.LookupCovers(ctx)

		return nil
	})
}
