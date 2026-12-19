package api

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

type absProgress struct {
	ID                        string  `json:"id"`
	UserID                    string  `json:"userId"`
	LibraryItemID             string  `json:"libraryItemId"`
	MediaItemID               string  `json:"mediaItemId"`
	MediaItemType             string  `json:"mediaItemType"`
	Duration                  float64 `json:"duration"`
	CurrentTime               float64 `json:"currentTime"`
	Progress                  float64 `json:"progress"`
	IsFinished                bool    `json:"isFinished"`
	HideFromContinueListening bool    `json:"hideFromContinueListening"`
	LastUpdate                int64   `json:"lastUpdate"`
	StartedAt                 int64   `json:"startedAt"`
	FinishedAt                *int64  `json:"finishedAt"`
}

type absProgressUpdate struct {
	CurrentTime  *float64 `json:"currentTime"`
	IsFinished   *bool    `json:"isFinished"`
	TimeListened float64  `json:"timeListened"`
}

func absHistoryRows(g libGroup, user string) []jfRow {
	rows, _ := jfRows(jfKinds[jfBook], jfQuery{
		Groups:  []libGroup{g},
		NoTotal: true,
		Cond: " AND EXISTS (SELECT 1 FROM audiobook_files f JOIN play_history h ON h.file_id = f.id " +
			"WHERE f.audiobook_id = x.id AND h.kind = 'audiobook' AND h.username = ?)",
		Args: []any{user, user},
		Order: "(SELECT max(h.updated_at) FROM audiobook_files f JOIN play_history h ON h.file_id = f.id " +
			"WHERE f.audiobook_id = x.id AND h.kind = 'audiobook' AND h.username = ?) DESC",
	})

	return rows
}

func absProgressOf(user *string, id string, parts []jfRow) (absProgress, bool) {
	p := absProgress{
		ID:            id,
		UserID:        jfUserID(*user),
		LibraryItemID: id,
		MediaItemID:   id,
		MediaItemType: "book",
	}
	if len(parts) == 0 {
		return p, false
	}

	rows := database.StructscanT[database.PlayHistory](
		false,
		uint(len(parts)),
		"SELECT h.file_id, h.position, h.duration, h.completion, h.started_at, h.updated_at FROM play_history h "+
			"JOIN audiobook_files f ON h.file_id = f.id WHERE h.username = ? AND h.kind = 'audiobook' "+
			"AND f.audiobook_id = ? ORDER BY h.updated_at DESC, h.id DESC",
		user,
		&parts[0].ParentID,
	)
	history := make(map[uint]database.PlayHistory, len(rows))

	for rowIndex := range rows {
		row := rows[rowIndex]
		history[row.FileID] = row
		if startedAt := absTimestamp(
			row.StartedAt,
		); startedAt > 0 &&
			(p.StartedAt == 0 || startedAt < p.StartedAt) {
			p.StartedAt = startedAt
		}
	}

	finished := len(rows) > 0
	for partIndex := range parts {
		part := parts[partIndex]
		h := history[uint(part.ID)]
		duration := part.Runtime

		if duration <= 0 {
			duration = h.Duration
		}

		if len(rows) > 0 && rows[0].FileID == uint(part.ID) {
			p.CurrentTime = p.Duration + h.Position
		}

		finished = finished && h.Completion >= database.Watched

		p.Duration += duration
	}

	if len(rows) == 0 {
		return p, false
	}

	p.LastUpdate = absTimestamp(rows[0].UpdatedAt)
	p.IsFinished = finished

	if finished {
		p.CurrentTime = p.Duration
		p.Progress = 1
		p.FinishedAt = &p.LastUpdate
	} else if p.Duration > 0 {
		p.CurrentTime = min(p.CurrentTime, p.Duration)
		p.Progress = p.CurrentTime / p.Duration
	}

	return p, true
}

func absGetProgress(c *gin.Context) {
	g, row, ok := absFindBook(c, c.Param("id"))
	if !ok {
		return
	}

	if p, exists := absProgressOf(
		new(accName(accessOf(c))),
		absBookID(row.ID),
		absParts(g, row.ID),
	); exists {
		c.JSON(http.StatusOK, p)

		return
	}

	c.AbortWithStatus(http.StatusNotFound)
}

func absSetFinished(user *string, row jfRow, finished bool) error {
	return database.SetEntryWatched(
		user,
		new("audiobook"),
		"audiobook_files",
		"audiobook_id",
		&row.ID,
		finished,
	)
}

func absDeleteProgress(c *gin.Context) {
	_, row, ok := absFindBook(c, c.Param("id"))
	if !ok {
		return
	}

	absProgressResult(c, absSetFinished(new(accName(accessOf(c))), row, false))
}

func absPatchProgress(c *gin.Context) {
	absUpdateProgress(c, c.Param("id"), "", false)
}

func absSync(c *gin.Context, allowEmpty bool) {
	key, ok := absKey(accName(accessOf(c)), "playback")
	id, valid := absSessionBook(key, c.Param("id"))

	if !ok || !valid {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	absUpdateProgress(c, id, c.Param("id"), allowEmpty)
}

// absUpdateProgress saves a book's position. session is the playback
// session's id when a player reports (sync, close): that report also
// counts the play and shows it in Now Playing.
func absUpdateProgress(c *gin.Context, id, session string, allowEmpty bool) {
	g, row, ok := absFindBook(c, id)
	if !ok {
		return
	}

	var update absProgressUpdate

	if err := c.ShouldBindJSON(&update); err != nil && (!allowEmpty || !errors.Is(err, io.EOF)) {
		c.AbortWithStatus(http.StatusBadRequest)

		return
	}

	user := accName(accessOf(c))
	switch {
	case update.IsFinished != nil && *update.IsFinished:
		absProgressResult(c, absSetFinished(&user, row, true))
	case update.CurrentTime != nil:
		parts := absPlaybackParts(c, g, row)
		position := max(*update.CurrentTime, 0)
		err := absSavePosition(&user, row, parts, &position, update.IsFinished, session != "")

		if err == nil && session != "" {
			absReportPlay(c, &user, session, row, parts, position, update.TimeListened, allowEmpty)
		}

		absProgressResult(c, err)

	case update.IsFinished != nil:
		absProgressResult(c, absSetFinished(&user, row, false))
	default:
		absProgressResult(c, nil)
	}
}

// absSavePosition saves the position in a book. fromPlayer: a playback
// session reports it, whose play absReportPlay counts from 5% on; a new
// file then starts without a play of its own.
func absSavePosition(
	user *string,
	book jfRow,
	parts []jfRow,
	bookPosition *float64,
	isFinished *bool,
	fromPlayer bool,
) error {
	position := *bookPosition
	if p, _ := absProgressOf(user, absBookID(book.ID), parts); p.IsFinished {
		// A replay from the beginning needs fresh per-file progress.
		if position >= p.Duration && isFinished == nil {
			return nil
		}

		if err := absSetFinished(user, book, false); err != nil {
			return err
		}
	}

	for partIndex, part := range parts {
		if partIndex < len(parts)-1 && position >= part.Runtime {
			position -= part.Runtime
			continue
		}

		if part.Runtime > 0 && position >= part.Runtime {
			if isFinished == nil {
				return absSetFinished(user, book, true)
			}

			position = part.Runtime
		}

		fid := uint(part.ID)
		if fromPlayer {
			if err := database.ImportPlayPosition(
				user,
				new("audiobook"),
				&fid,
				&position,
				&part.Runtime,
			); err != nil {
				return err
			}
		}

		return database.PlayProgress(&database.PlayHistory{
			Username: *user, Kind: "audiobook", FileID: fid, Title: book.Name,
			Position: position, Duration: part.Runtime,
		}, false)
	}

	return nil
}

// absReportPlay hands a playback session's report to the player
// statistics: the play counts from 5% of a file listened, the listening
// time goes to the statistics, and Now Playing shows the book until the
// session closes.
func absReportPlay(
	c *gin.Context,
	user *string, session string,
	book jfRow,
	parts []jfRow,
	position, listened float64,
	closed bool,
) {
	part, pos, ok := absPartAt(parts, position)
	if !ok {
		return
	}

	state := "play"
	if closed {
		state = "stop"
	}

	sum := sha1.Sum([]byte(session)) //nolint:gosec // only an ID
	client := c.ClientIP()

	if ua := c.GetHeader("User-Agent"); ua != "" {
		client = logger.JoinStrings(ua, " (", client, ")")
	}

	_, err := recordPlayProgress(user, playReport{
		SID:      logger.JoinStrings("abs", hex.EncodeToString(sum[:])[:24]),
		Kind:     "audiobook",
		FileID:   uint64(part.ID),
		State:    state,
		Pos:      pos,
		Dur:      part.Runtime,
		Title:    book.Name,
		Mode:     "direct",
		Quality:  "original",
		Client:   client,
		Listened: listened,
	})
	if err != nil {
		logger.Logtype("debug", 0).Err(err).Msg("Audiobookshelf playback report")
	}
}

// absPartAt is the file of a book at a position of the whole book, and the
// position inside that file.
func absPartAt(parts []jfRow, position float64) (jfRow, float64, bool) {
	for partIndex := range parts {
		part := &parts[partIndex]

		if partIndex < len(parts)-1 && position >= part.Runtime {
			position -= part.Runtime
			continue
		}

		if part.Runtime > 0 {
			position = min(position, part.Runtime)
		}

		return *part, position, true
	}

	return jfRow{}, 0, false
}

func absProgressResult(c *gin.Context, err error) {
	if err != nil {
		c.AbortWithStatus(http.StatusInternalServerError)

		return
	}

	c.JSON(http.StatusOK, gin.H{"success": true})
}

func absInProgress(c *gin.Context, g libGroup) []gin.H {
	user := accName(accessOf(c))
	items := make([]gin.H, 0)

	rows := absHistoryRows(g, user)
	for rowIndex := range rows {
		row := rows[rowIndex]
		p, ok := absProgressOf(&user, absBookID(row.ID), absParts(g, row.ID))
		if !ok || p.IsFinished || p.CurrentTime <= 0 {
			continue
		}

		item := absItemOf(g, row, requestLanguage(c))

		item["userMediaProgress"] = p
		items = append(items, item)

		if len(items) == 25 {
			break
		}
	}

	return items
}

func absItemsInProgress(c *gin.Context) {
	items := make([]gin.H, 0)
	values := absGroups(c)
	for valueIndex := range values {
		g := values[valueIndex]
		items = append(items, absInProgress(c, g)...)
	}

	c.JSON(http.StatusOK, gin.H{"libraryItems": items})
}

func absPersonalized(c *gin.Context) {
	g := absLibraryGroup(c)
	if g == nil {
		return
	}

	rows, _ := jfRows(jfKinds[jfBook], jfQuery{
		Groups: []libGroup{*g}, NoTotal: true, Limit: 25, Order: "x.created DESC",
	})
	shelves := make([]gin.H, 0, 2)

	if items := absInProgress(c, *g); len(items) > 0 {
		shelves = append(
			shelves,
			gin.H{
				"id":             "continue-listening",
				"label":          "Continue Listening",
				"labelStringKey": "LabelContinueListening",
				"type":           "book",
				"entities":       items,
			},
		)
	}

	shelves = append(
		shelves,
		gin.H{
			"id":             "recently-added",
			"label":          "Recently Added",
			"labelStringKey": "LabelRecentlyAdded",
			"type":           "book",
			"entities":       absItemsOf(c, *g, rows),
		},
	)
	c.JSON(http.StatusOK, shelves)
}

// absLocalSession is what an app sends of a session it played offline.
type absLocalSession struct {
	ID            string
	LibraryItemID string
	CurrentTime   float64
	UpdatedAt     int64 // Unix ms; 0: unknown
}

// swiftEpoch is Swift's reference date (2001-01-01) in Unix seconds.
const swiftEpoch = 978307200

// UnmarshalJSON reads a session leniently: apps send ids as numbers,
// times as strings or with fractions, and Swift apps dates in seconds.
func (s *absLocalSession) UnmarshalJSON(b []byte) error {
	var raw map[string]any

	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}

	text := func(k string) string {
		switch v := raw[k].(type) {
		case string:
			return v
		case float64:
			return strconv.FormatFloat(v, 'f', -1, 64)
		}

		return ""
	}
	number := func(k string) float64 {
		f, _ := strconv.ParseFloat(text(k), 64)
		return f
	}

	s.ID, s.LibraryItemID, s.CurrentTime = text("id"), text("libraryItemId"), number("currentTime")
	// Unix milliseconds, Unix seconds or Swift's seconds since 2001.
	switch at := number("updatedAt"); {
	case at >= 1e12:
		s.UpdatedAt = int64(at)
	case at >= 1e9:
		s.UpdatedAt = int64(at * 1000)
	case at > 0:
		s.UpdatedAt = int64((at + swiftEpoch) * 1000)
	}

	return nil
}

// absSyncSession saves the position of an offline session unless the
// server's progress is newer; progressSynced reports whether it was saved.
func absSyncSession(c *gin.Context, session absLocalSession) gin.H {
	g, row, ok := absLookupBook(c, session.LibraryItemID)
	if !ok {
		return gin.H{"id": session.ID, "success": false, "error": "Media item not found"}
	}

	user := accName(accessOf(c))
	parts := absPlaybackParts(c, g, row)

	if p, found := absProgressOf(
		&user,
		absBookID(row.ID),
		parts,
	); found && session.UpdatedAt > 0 &&
		p.LastUpdate > session.UpdatedAt {
		return gin.H{"id": session.ID, "success": true, "progressSynced": false}
	}

	if err := absSavePosition(
		&user,
		row,
		parts,
		new(max(session.CurrentTime, 0)),
		nil,
		false,
	); err != nil {
		return gin.H{"id": session.ID, "success": false, "error": err.Error()}
	}

	return gin.H{"id": session.ID, "success": true, "progressSynced": true}
}

// absSyncLocal syncs one offline session (POST /api/session/local).
func absSyncLocal(c *gin.Context) {
	var session absLocalSession

	if err := c.ShouldBindJSON(&session); err != nil {
		c.AbortWithStatus(http.StatusBadRequest)

		return
	}

	if result := absSyncSession(c, session); result["success"] == false {
		c.String(http.StatusInternalServerError, "%v", result["error"])

		return
	}

	c.Status(http.StatusOK)
}

// absSyncLocalAll syncs the offline sessions of an app (POST
// /api/session/local-all {sessions}): always 200 with a result per session.
func absSyncLocalAll(c *gin.Context) {
	var body struct {
		Sessions []absLocalSession `json:"sessions"`
	}

	data, err := io.ReadAll(io.LimitReader(c.Request.Body, 8<<20))

	if trimmed := bytes.TrimSpace(data); err == nil && len(trimmed) > 0 {
		// {sessions: [...]}, or the sessions alone.
		if trimmed[0] == '[' {
			err = json.Unmarshal(trimmed, &body.Sessions)
		} else {
			err = json.Unmarshal(trimmed, &body)
		}
	}

	if err != nil {
		logger.Logtype("warn", 0).Err(err).Str("client", c.GetHeader("User-Agent")).
			Msg("Audiobookshelf: offline sessions not readable")
		c.AbortWithStatus(http.StatusBadRequest)

		return
	}

	results := make([]gin.H, 0, len(body.Sessions))
	sessions := body.Sessions
	for sessionIndex := range sessions {
		session := sessions[sessionIndex]
		results = append(results, absSyncSession(c, session))
	}

	c.JSON(http.StatusOK, gin.H{"results": results})
}
