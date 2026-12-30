package api

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

const sharePlayerMode = "player"

// sharePlaylistKind: a player link of such an entry plays all its files
// (episodes, tracks, parts); recipients choose where to start.
func sharePlaylistKind(k *libKind) bool {
	return k.is(episodic) || k.is(numbered)
}

// mediaShareSelection is what a media link shares beyond its entry. Entries
// makes it a collection link: those movies (in the collection's order), as
// the sharing account saw them when the link was made.
type mediaShareSelection struct {
	Mode    string `json:"mode"`
	FileID  uint   `json:"file_id"`
	Entries []uint `json:"entries,omitempty"`
}

func (sel *mediaShareSelection) playlist(k *libKind) bool {
	return sharePlaylistKind(k) || len(sel.Entries) > 0
}

// plays: the link's page can play or read. Download links play the kinds of
// the player too: who may save a file may as well watch or hear it.
func (sel *mediaShareSelection) plays(k *libKind) bool {
	return k != nil && (sel.Mode == sharePlayerMode || libPlayKinds[k.Type] != "")
}

// downloads: the link's page offers the files themselves.
func (sel *mediaShareSelection) downloads() bool { return sel.Mode != sharePlayerMode }

func shareEntries(s *database.ShareLink, sel *mediaShareSelection) []uint {
	if len(sel.Entries) > 0 {
		return sel.Entries
	}

	return []uint{s.EntryID}
}

func mediaShareOf(s *database.ShareLink) (mediaShareSelection, bool) {
	var selection mediaShareSelection

	if s.Selection == "" {
		return selection, true
	}

	if err := json.Unmarshal([]byte(s.Selection), &selection); err != nil {
		return selection, false
	}

	if selection.Mode == sharePlayerMode {
		k := libKindByType(s.Kind)
		return selection, k != nil && (selection.FileID != 0 || selection.playlist(k))
	}

	return selection, selection.Mode == "download" &&
		(selection.FileID != 0 || len(selection.Entries) > 0)
}

func selectedShareFiles(
	k *libKind,
	s *database.ShareLink,
	selection mediaShareSelection,
) []shareFile {
	if selection.FileID == 0 {
		var files []shareFile

		for _, id := range shareEntries(s, &selection) {
			files = append(files, shareFiles(k, &id)...)
		}

		return files
	}

	for _, id := range shareEntries(s, &selection) {
		if f := database.StructscanT[shareFile](false, 1, logger.JoinStrings(
			"SELECT id, location FROM ",
			k.Files,
			" WHERE id = ? AND ",
			k.FilesFK,
			" = ? AND location != ''",
		), &selection.FileID, &id); len(f) > 0 {
			return f
		}
	}

	return nil
}

type shareFileChoice struct {
	ID       uint   `json:"id"`
	Label    string `json:"label"`
	Playable bool   `json:"playable"`
}

func shareChoice(k *libKind, id uint, loc string) shareFileChoice {
	return shareFileChoice{id, filepath.Base(loc), libPlayKinds[k.Type] != "" ||
		(k.Type == "book" || k.Type == "comic") && readerKind(loc) != "" ||
		k.Type == "comic" && comicArchive(loc)}
}

type sharePlayback struct {
	link *database.ShareLink
	kind *libKind
	file shareFile
	base string
}

const sharePlaybackContext = "sharePlayback"

func currentSharePlayback(c *gin.Context) *sharePlayback {
	v, _ := c.Get(sharePlaybackContext)
	p, _ := v.(*sharePlayback)
	return p
}

// sharedFileAllowed is only used by delegated file handlers. Public routes
// supply the file ID from the validated share, and ordinary routes continue
// to enforce the account's library ACL.
func sharedFileAllowed(c *gin.Context, k *libKind, id uint64) bool {
	if p := currentSharePlayback(c); p != nil {
		return p.kind == k && uint64(p.file.ID) == id
	}

	return accessOf(c).allowsFile(k, new(id))
}

func (p *sharePlayback) owner() string {
	return logger.JoinStrings("share:", strconv.FormatUint(uint64(p.link.ID), 10))
}

func (p *sharePlayback) fileID() string { return strconv.FormatUint(uint64(p.file.ID), 10) }

func withSharePlayback(c *gin.Context, p *sharePlayback) {
	c.Set(sharePlaybackContext, p)
	setClientSession(c, &userAccess{Name: p.owner()})

	c.Params = append(c.Params, gin.Param{Key: "kind", Value: libPlayKinds[p.kind.Type]},
		gin.Param{Key: "id", Value: p.fileID()})
	c.Header("Cache-Control", "private, no-store")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("X-Robots-Tag", "noindex, nofollow")
	c.Header("X-Content-Type-Options", "nosniff")
}

func loadSharePlayback(
	s *database.ShareLink,
	k *libKind,
	selection mediaShareSelection,
) *sharePlayback {
	if selection.FileID == 0 {
		return nil
	}

	files := selectedShareFiles(k, s, selection)
	if len(files) != 1 || !shareChoice(k, files[0].ID, files[0].Location).Playable {
		return nil
	}

	f := files[0]
	if st, err := os.Stat(f.Location); err != nil || !st.Mode().IsRegular() {
		return nil
	}

	return &sharePlayback{s, k, f, logger.JoinStrings("/share/", s.Token)}
}

// playables for a series follow the episode numbers, including shows with
// unpadded filenames. The other playlists follow disc and track/part order.
func sharePlaylistFiles(k *libKind, s *database.ShareLink, sel mediaShareSelection) []shareFile {
	if !k.is(episodic) || sel.FileID != 0 {
		return selectedShareFiles(k, s, sel)
	}

	entryID := s.EntryID

	return database.StructscanT[shareFile](false, 16, `SELECT f.id, f.location
		FROM serie_episode_files f
		LEFT JOIN serie_episodes se ON se.id = f.serie_episode_id
		LEFT JOIN dbserie_episodes e ON e.id = COALESCE(NULLIF(f.dbserie_episode_id, 0), se.dbserie_episode_id)
		WHERE f.serie_id = ? AND f.location != ''
		ORDER BY CAST(e.season AS INTEGER), CAST(e.episode AS INTEGER), f.location, f.id`, &entryID)
}

func sharedPlayerDock(base, settings string) gomponents.Node {
	return gomponents.Group{
		playerDock(),
		html.StyleEl(gomponents.Raw(playerCSS)),
		html.Script(
			gomponents.Raw(
				logger.JoinStrings(
					"window.lpShareRoot=",
					jsString(logger.JoinStrings(base, "/player")),
					";\n"+"window.lpShareProgress=",
					jsString(logger.JoinStrings(base, "/progress")),
					";\n",
					settings,
					playerJS,
				),
			),
		),
	}
}

// sharePlaylist is what a link's page plays: its files in the order listed.
type sharePlaylist struct {
	base  string // the link's address
	items []sharePlayItem
}

type sharePlayItem struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Label string `json:"label"`
}

// add makes a listed file play from itself on.
func (p *sharePlaylist) add(k *libKind, f *shareListedFile, label, title, cover string) {
	f.click = logger.JoinStrings("lpPlayList(lpShareItems,", strconv.Itoa(len(p.items)), ",",
		jsString(title), ",", jsString(cover), ")")
	p.items = append(p.items, sharePlayItem{libPlayKinds[k.Type], strconv.FormatUint(uint64(f.id), 10), label})
}

// dock is the player; nil without anything to play.
func (p *sharePlaylist) dock() gomponents.Node {
	if len(p.items) == 0 {
		return nil
	}

	return gomponents.Group{
		pageScripts(),
		sharedPlayerDock(p.base, logger.JoinStrings(
			"window.lpShareFileRoot=", jsString(logger.JoinStrings(p.base, "/play/")),
			";\nwindow.lpShareItems=", string(jsonValue(p.items)), ";\n",
		)),
	}
}

func sharePlayButton(click string) gomponents.Node {
	return html.Button(html.Type("button"), html.Class("btn btn-primary"),
		gomponents.Attr("onclick", click),
		html.I(html.Class("fa-solid fa-play me-2")), gomponents.Text(t("Play")))
}

// shareFilesPage is a link of one entry's files: its details with the files
// to play, and for a download link to save (each, or a ZIP of all).
func shareFilesPage(c *gin.Context, s *database.ShareLink, k *libKind, sel mediaShareSelection) {
	base := logger.JoinStrings("/share/", s.Token)
	playlist := sharePlaylist{base: base}
	files, total := shareListFiles(c, k, s.EntryID, sharePlaylistFiles(k, s, sel))

	c.Header("Cache-Control", "private, no-store")

	if len(files) == 0 {
		sharePage(
			c,
			http.StatusNotFound,
			s.Title,
			html.P(gomponents.Text(t("The files are no longer there."))),
		)

		return
	}

	for i := range files {
		if sel.plays(k) {
			playlist.add(k, &files[i], files[i].label, s.Title, logger.JoinStrings(base, "/cover"))
		}

		if sel.downloads() {
			files[i].href = shareFileURL(base, files[i].id)
		}
	}

	var episode gomponents.Node

	if k.Type == "series" && sel.FileID != 0 {
		episode = shareEpisodeBox(shareEpisodes(c, s.EntryID, sel.FileID)[sel.FileID], nil)
	}

	sharePageWide(c, http.StatusOK, s.Title, "60rem", gomponents.Group{
		shareEntryBody(c, s, k, gomponents.Group{
			shareAvailable(s, "", len(files), total),
			episode,
			html.Div(html.Class("d-flex flex-wrap gap-2 mt-3"),
				gomponents.If(files[0].click != "", sharePlayButton(files[0].click)),
				gomponents.If(sel.downloads() && len(files) > 1, shareZipButton(base, files[0].click != "")),
			),
			shareFileList(files),
		}),
		playlist.dock(),
	}, shareHead())
}

func sharePlayerPage(c *gin.Context, p *sharePlayback) {
	withSharePlayback(c, p)

	if p.kind.Type == "comic" && comicArchive(p.file.Location) && c.Query("closed") == "" {
		HandleLibraryComic(c)

		return
	}

	name := filepath.Base(p.file.Location)

	var ep *shareEpisode

	if p.kind.Type == "series" {
		ep = shareEpisodes(c, p.link.EntryID, p.file.ID)[p.file.ID]
	}

	var player gomponents.Node

	action, icon := t("Play"), "fa-play"

	if kind := libPlayKinds[p.kind.Type]; kind != "" {
		player = sharedPlayerDock(p.base, "")
	} else if p.kind.Type == "comic" && comicArchive(p.file.Location) {
		sharePageWide(c, http.StatusOK, p.link.Title, "60rem", shareEntryBody(c, p.link, p.kind,
			html.A(
				html.Class("btn btn-primary mt-3"),
				html.Href(p.base),
				html.I(
					html.Class("fa-solid fa-book-open me-2"),
				),
				gomponents.Text(t("Start reading")),
			)), shareHead())

		return
	} else {
		player = gomponents.Group{
			renderReaderModal(),
			html.StyleEl(gomponents.Raw(readerCSS)),
			html.Script(
				gomponents.Raw(
					logger.JoinStrings(
						"window.libShareReaderURL=",
						jsString(logger.JoinStrings(p.base, "/player/content")),
						";\n"+"function libNotify(kind, msg) { if (typeof showToaster === 'function') { showToaster(kind, msg); } else { alert(msg); } }\n"+readerJS,
					),
				),
			),
		}
		action, icon = t("Start reading"), "fa-book-open"
	}

	title := p.link.Title
	if ep != nil && ep.Ident != "" {
		title = logger.JoinStrings(title, " - ", ep.label(name))
	}

	click := logger.JoinStrings("lpPlayList([{kind:", jsString(
		libPlayKinds[p.kind.Type],
	), ",id:", jsString(
		p.fileID(),
	), ",label:", jsString(
		ep.label(name),
	), "}],0,", jsString(
		title,
	), ",", jsString(
		logger.JoinStrings(p.base, "/cover"),
	), ")")
	if libPlayKinds[p.kind.Type] == "" {
		click = logger.JoinStrings("libRead(", jsString(
			p.fileID(),
		), ",", jsString(
			readerKind(p.file.Location),
		), ",", jsString(
			p.link.Title,
		), ",0,", jsString(
			name,
		), ")")
	}

	var size int64

	if st, err := os.Stat(p.file.Location); err == nil {
		size = st.Size()
	}

	button := html.Button(
		html.Class("btn btn-primary"),
		html.Type("button"),
		gomponents.Attr("onclick", click),
		html.I(html.Class(logger.JoinStrings("fa-solid ", icon, " me-2"))),
		gomponents.Text(action),
	)

	sharePageWide(c, http.StatusOK, p.link.Title, "60rem", gomponents.Group{
		pageScripts(),
		shareEntryBody(c, p.link, p.kind, gomponents.Group{
			shareAvailable(p.link, name, 0, size),
			html.Div(html.Class("mt-3"), shareEpisodeBox(ep, button)),
		}),
		player,
	}, shareHead())
}

// HandleSharePlayProgress takes the reports of a link's player (POST
// /share/:token/progress): Now Playing, the play history and
// statistics under share:<the link's account>, and the link's plays.
func HandleSharePlayProgress(c *gin.Context) {
	s, k := shareOf(c)
	if s == nil {
		return
	}

	selection, ok := mediaShareOf(s)
	fileID, err := strconv.ParseUint(c.PostForm("id"), 10, strconv.IntSize)
	state, sid := c.PostForm("state"), c.PostForm("sid")

	if !ok || !selection.plays(k) || !shareUnlocked(c, s) || err != nil ||
		!playerSIDRe.MatchString(sid) || c.PostForm("kind") != libPlayKinds[k.Type] ||
		!slices.Contains([]string{"start", "play", "pause", "end", "stop"}, state) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid progress"})

		return
	}

	if selection.FileID == 0 {
		selection.FileID = uint(fileID)
	}

	files := selectedShareFiles(k, s, selection)
	if len(files) != 1 || uint64(files[0].ID) != fileID {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid progress"})

		return
	}

	pos, _ := strconv.ParseFloat(c.PostForm("pos"), 64)
	dur, _ := strconv.ParseFloat(c.PostForm("dur"), 64)

	stopMsg, err := recordPlayProgress(
		new(logger.JoinStrings(database.SharePlayUser, s.CreatedBy)),
		playReport{
			SID:     logger.JoinStrings("share", sid),
			Kind:    c.PostForm("kind"),
			FileID:  fileID,
			State:   state,
			Pos:     pos,
			Dur:     dur,
			Title:   c.PostForm("title"),
			Mode:    c.PostForm("mode"),
			Quality: c.PostForm("quality"),
			Client:  c.ClientIP(),
			Shared:  true,
			OnPlay:  func() { database.CountSharePlay(&s.ID) },
		},
	)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid progress"})

		return
	}

	c.JSON(http.StatusOK, gin.H{"stop": stopMsg != "", "message": stopMsg})
}

func HandleSharePlayer(c *gin.Context) {
	s, k := shareOf(c)
	if s == nil {
		return
	}

	if k == nil || !shareUnlocked(c, s) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	selection, ok := mediaShareOf(s)
	if !ok || !selection.plays(k) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	// Links to one file keep that file. Playlist requests select an
	// entry member by ID, or recover the file from the share's HLS session.
	action := c.Param("action")
	fid := c.Param("fid")
	sid := c.Param("part")

	if action == "segment" {
		v, found := hlsSessions.Load(sid)
		if !found || v.(*hlsSession).shareID != s.ID {
			c.AbortWithStatus(http.StatusNotFound)

			return
		}

		if selection.FileID == 0 {
			fid = v.(*hlsSession).id
		}
	}

	if selection.FileID == 0 {
		id, err := strconv.ParseUint(fid, 10, strconv.IntSize)
		if err != nil || id == 0 {
			c.AbortWithStatus(http.StatusNotFound)

			return
		}

		selection.FileID = uint(id)
	} else if fid != "" && fid != strconv.FormatUint(uint64(selection.FileID), 10) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	p := loadSharePlayback(s, k, selection)
	if p == nil {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	withSharePlayback(c, p)

	if libPlayKinds[k.Type] != "" {
		switch action {
		case "info":
			HandlePlayerInfo(c)
		case "stream":
			HandlePlayerStream(c)
		case "hls":
			HandlePlayerHLSStart(c)
		case "segment":
			c.Params = append(c.Params, gin.Param{Key: "sid", Value: sid})
			HandlePlayerHLSFile(c)

		case "sprite":
			HandlePlayerSprite(c)
		case "sub":
			c.Params = append(c.Params, gin.Param{Key: "sid", Value: c.Param("part")})
			HandlePlayerSub(c)

		default:
			c.AbortWithStatus(http.StatusNotFound)
		}

		return
	}

	if k.Type == "comic" && comicArchive(p.file.Location) {
		switch c.Param("action") {
		case "pages":
			HandleLibraryComicPages(c)
		case "page":
			c.Params = append(c.Params, gin.Param{Key: "n", Value: c.Param("part")})
			HandleLibraryComicPage(c)

		default:
			c.AbortWithStatus(http.StatusNotFound)
		}

		return
	}

	if c.Param("action") == "content" && readerKind(p.file.Location) != "" {
		serveBookReaderFile(c, p.file.Location)

		return
	}

	c.AbortWithStatus(http.StatusNotFound)
}
