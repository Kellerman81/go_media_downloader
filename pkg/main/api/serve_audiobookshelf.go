package api

import (
	"cmp"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
	"github.com/gin-gonic/gin"
)

// absVersion is the Audiobookshelf version the API answers as. Apps such
// as NovelWave refuse servers below 2.26, which brought the access and
// refresh tokens (absJWT); the legacy user token still works.
const absVersion = "2.38.0"

const (
	absAccessLife  = 12 * time.Hour
	absRefreshLife = 30 * 24 * time.Hour
)

func addAudiobookshelfRoutes(router *gin.Engine) {
	app := router.Group("/audiobookshelf", serveEnabled(func(g *config.GeneralConfig) bool {
		return g.ServeAudiobookshelf
	}))
	app.GET("", absStatus)
	app.GET("/", absStatus)
	app.GET("/status", absStatus)
	app.GET("/ping", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"success": true}) })
	app.POST("/login", absLogin)
	app.POST("/auth/refresh", absRefresh)
	app.POST("/logout", absLogout)

	app.GET("/public/session/:id/track/:index", absPublicTrack)
	app.HEAD("/public/session/:id/track/:index", absPublicTrack)

	stream := app.Group("/s/item", absAuthenticate)
	stream.GET("/:id/:file", absStream)
	stream.HEAD("/:id/:file", absStream)

	api := app.Group("/api", absAuthenticate)
	api.POST("/authorize", absAuthorize)
	api.GET("/me", func(c *gin.Context) { c.JSON(http.StatusOK, absUser(c, "")) })
	api.GET("/me/items-in-progress", absItemsInProgress)
	api.GET("/me/listening-sessions", absListeningSessions)
	api.GET("/me/progress/:id", absGetProgress)
	api.PATCH("/me/progress/:id", absPatchProgress)
	api.DELETE("/me/progress/:id", absDeleteProgress)
	api.GET("/libraries", absLibraries)
	api.GET("/libraries/:id", absLibrary)
	api.GET("/libraries/:id/items", absLibraryItems)
	api.GET("/libraries/:id/personalized", absPersonalized)
	api.GET("/libraries/:id/search", absSearch)
	api.GET(
		"/libraries/:id/filterdata",
		func(c *gin.Context) { c.JSON(http.StatusOK, absFilterData()) },
	)
	api.POST("/items/batch/get", absBatchGet)
	api.GET("/items/:id", absItem)
	api.GET("/items/:id/download", absDownload)
	api.GET("/items/:id/cover", absCover)
	api.GET("/items/:id/file/:file", absStream)
	api.HEAD("/items/:id/file/:file", absStream)
	api.POST("/items/:id/play", absPlay)
	api.POST("/session/:id/sync", func(c *gin.Context) { absSync(c, false) })
	api.POST("/session/:id/close", func(c *gin.Context) { absSync(c, true) })
	api.POST("/session/local", absSyncLocal)
	api.POST("/session/local-all", absSyncLocalAll)
}

// absStatus answers like Audiobookshelf's /status: apps such as NovelWave
// accept the server only when app names it.
func absStatus(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"app": "audiobookshelf", "isInit": true, "serverVersion": absVersion, "language": "en-us",
		"authMethods": []string{"local"}, "authFormData": gin.H{"authLoginCustomMessage": nil},
	})
}

func absKey(name, purpose string) ([]byte, bool) {
	key, ok := rememberKeyFor(name)
	if !ok {
		return nil, false
	}

	return rememberMAC(key, "audiobookshelf", purpose), true
}

func absLogin(c *gin.Context) {
	var credentials struct {
		Username string `form:"username" json:"username"`
		Password string `form:"password" json:"password"`
	}

	if c.ShouldBind(&credentials) != nil {
		c.AbortWithStatus(http.StatusBadRequest)

		return
	}

	acc, err := clientAuthenticate(c, credentials.Username, credentials.Password)
	if err != nil {
		status := http.StatusUnauthorized
		if errors.Is(err, errClientNoApps) {
			status = http.StatusForbidden
		}

		c.AbortWithStatusJSON(status, gin.H{"message": err.Error()})

		return
	}

	legacy, ok := absLegacyToken(acc.Name)
	if !ok {
		c.AbortWithStatus(http.StatusUnauthorized)

		return
	}

	setClientSession(c, acc)
	c.Header("Cache-Control", "private, no-store")
	absAuthResponse(c, legacy, true)
}

// absLegacyToken is the user token of servers below 2.26 (30 days).
func absLegacyToken(name string) (string, bool) {
	key, ok := absKey(name, "account")
	if !ok {
		return "", false
	}

	return newRememberToken(key, name, time.Now().Add(30*24*time.Hour)), true
}

// absJWT is an access or refresh token as Audiobookshelf 2.26 gives them: a
// JWT (HS256) signed with the account's key, whose exp apps read to refresh
// in time. A password change invalidates it.
func absJWT(name, kind string, life time.Duration) string {
	key, ok := absKey(name, "jwt")
	if !ok {
		return ""
	}

	now := time.Now()
	payload, _ := json.Marshal(map[string]any{
		"userId": jfUserID(
			name,
		),
		"username": name,
		"type":     kind,
		"iat":      now.Unix(),
		"exp":      now.Add(life).Unix(),
	})
	msg := logger.JoinStrings(
		base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`)),
		".",
		base64.RawURLEncoding.EncodeToString(payload),
	)

	return logger.JoinStrings(
		msg,
		".",
		base64.RawURLEncoding.EncodeToString(absJWTSignature(key, msg)),
	)
}

func absJWTSignature(key []byte, msg string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(msg))

	return m.Sum(nil)
}

// absParseJWT is the account of a correctly signed, unexpired token of the
// kind (access or refresh).
func absParseJWT(token, kind string) (string, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", false
	}

	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", false
	}

	var claims struct {
		Username string `json:"username"`
		Type     string `json:"type"`
		Exp      int64  `json:"exp"`
	}

	if json.Unmarshal(raw, &claims) != nil || claims.Type != kind ||
		time.Now().Unix() >= claims.Exp {
		return "", false
	}

	key, ok := absKey(claims.Username, "jwt")
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])

	if !ok || err != nil ||
		!hmac.Equal(sig, absJWTSignature(key, logger.JoinStrings(parts[0], ".", parts[1]))) {
		return "", false
	}

	return claims.Username, true
}

// absRefresh (POST /auth/refresh) trades a refresh token, from the
// x-refresh-token header or the refresh_token cookie, for new tokens.
func absRefresh(c *gin.Context) {
	token := c.GetHeader("x-refresh-token")
	if token == "" {
		token, _ = c.Cookie("refresh_token")
	}

	name, valid := absParseJWT(token, "refresh")
	if !valid {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Invalid refresh token"})

		return
	}

	if !absUseAccount(c, name) {
		return
	}

	legacy, ok := absLegacyToken(name)
	if !ok {
		c.AbortWithStatus(http.StatusUnauthorized)

		return
	}

	c.Header("Cache-Control", "private, no-store")
	absAuthResponse(c, legacy, true)
}

// absLogout drops the refresh cookie; the tokens are stateless and run out.
func absLogout(c *gin.Context) {
	c.SetCookie("refresh_token", "", -1, "/", "", c.Request.TLS != nil, true)
	c.JSON(http.StatusOK, gin.H{"redirect_url": nil})
}

func absAuthenticate(c *gin.Context) {
	token := c.Query("token")
	if scheme, value, ok := strings.Cut(
		c.GetHeader("Authorization"),
		" ",
	); ok &&
		strings.EqualFold(scheme, "Bearer") {
		token = strings.TrimSpace(value)
	}

	name, valid := absParseJWT(token, "access")
	if !valid {
		name = rememberTokenUser(token)

		key, ok := absKey(name, "account")

		if _, valid := parseRememberToken(key, token, time.Now()); !ok || !valid {
			c.AbortWithStatus(http.StatusUnauthorized)

			return
		}
	}

	if !absUseAccount(c, name) {
		return
	}

	c.Set("absToken", token)
	c.Header("Cache-Control", "private, no-store")
	c.Next()
}

// absUseAccount makes the account the request's; false (answered) for an
// unknown or pending account or one without app access.
func absUseAccount(c *gin.Context, name string) bool {
	acc := adminAccess
	if name != DefaultUsername {
		account := name

		user, err := database.GetUserByName(&account)
		if err != nil || user.ID == 0 || user.Role == database.RolePending {
			c.AbortWithStatus(http.StatusUnauthorized)

			return false
		}

		acc = accessOfUser(user)
	}

	if !acc.CanUseApps() {
		c.AbortWithStatus(http.StatusForbidden)

		return false
	}

	setClientSession(c, acc)

	return true
}

// absSessionID is a playback session's id: a token signed with the
// account's playback key for "<book id>:<account>", so the session alone
// names its account (the public track route has no login).
func absSessionID(key []byte, bookID, user string, expires time.Time) string {
	return newRememberToken(key, logger.JoinStrings(bookID, ":", user), expires)
}

// absSessionBook is the book of a session id valid for the account (ids
// made before they named the account hold the book id only).
func absSessionBook(key []byte, session string) (string, bool) {
	payload, valid := parseRememberToken(key, session, time.Now())
	book, _, _ := strings.Cut(payload, ":")

	return book, valid
}

// absPublicTrack streams a track of a playback session (GET
// /public/session/:id/track/:index, index from 1): the route newer
// Audiobookshelf servers give and apps such as BookPlayer build
// themselves. The session id is the login.
func absPublicTrack(c *gin.Context) {
	session := c.Param("id")
	_, user, _ := strings.Cut(rememberTokenUser(session), ":")
	key, ok := absKey(user, "playback")
	book, valid := absSessionBook(key, session)

	if user == "" || !ok || !valid {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	if !absUseAccount(c, user) {
		return
	}

	g, row, ok := absFindBook(c, book)
	if !ok {
		return
	}

	parts := absParts(g, row.ID)
	index, err := strconv.Atoi(c.Param("index"))

	if err != nil || index < 1 || index > len(parts) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	c.Header("Cache-Control", "private, no-store")
	serveMediaFile(c, "audiobook", parts[index-1].ID)
}

func absAuthorize(c *gin.Context) {
	absAuthResponse(c, c.GetString("absToken"), false)
}

// absAuthResponse answers a login, refresh or authorize with the user, its
// legacy token and an access token. A login or refresh also gives a
// refresh token: in the answer when the app asks for it (x-return-tokens,
// x-refresh-token), else as the refresh_token cookie.
func absAuthResponse(c *gin.Context, token string, refresh bool) {
	var defaultLibrary string

	if groups := absGroups(c); len(groups) > 0 {
		defaultLibrary = jfGroupID(groups[0].Name)
	}

	name := accessOf(c).Name
	user := absUser(c, token)

	user["accessToken"], user["refreshToken"] = absJWT(name, "access", absAccessLife), nil

	if refresh {
		if rt := absJWT(
			name,
			"refresh",
			absRefreshLife,
		); c.GetHeader(
			"x-return-tokens",
		) == "true" ||
			c.GetHeader("x-refresh-token") != "" {
			user["refreshToken"] = rt
		} else {
			c.SetSameSite(http.SameSiteLaxMode)
			c.SetCookie(
				"refresh_token",
				rt,
				int(absRefreshLife.Seconds()),
				"/",
				"",
				c.Request.TLS != nil,
				true,
			)
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"user": user, "userDefaultLibraryId": defaultLibrary,
		"serverSettings": gin.H{
			"id":                    "server-settings",
			"version":               absVersion,
			"serverName":            serverName(),
			"language":              "en-us",
			"chromecastEnabled":     false,
			"sortingIgnorePrefix":   false,
			"sortingPrefixes":       make([]string, 0),
			"authActiveAuthMethods": []string{"local"},
		},
		"ereaderDevices": make([]any, 0), "Source": "gmd",
	})
}

func absTimestamp(value string) int64 {
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return t.UnixMilli()
	}

	t, err := time.ParseInLocation(time.DateTime, value, time.Local)
	if err != nil {
		return 0
	}

	return t.UnixMilli()
}

func absUser(c *gin.Context, token string) gin.H {
	acc := accessOf(c)
	groups := absGroups(c)
	ids := make([]string, 0, len(groups))

	for groupIndex2 := range groups {
		g := groups[groupIndex2]

		ids = append(ids, jfGroupID(g.Name))
	}

	progress := make([]absProgress, 0)
	for groupIndex := range groups {
		g := groups[groupIndex]
		rows := absHistoryRows(g, acc.Name)

		for rowIndex := range rows {
			row := rows[rowIndex]
			if p, ok := absProgressOf(&acc.Name, absBookID(row.ID), absParts(g, row.ID)); ok {
				progress = append(progress, p)
			}
		}
	}

	var createdAt, lastSeen int64

	if acc.Name != DefaultUsername {
		if u, err := database.GetUserByName(&acc.Name); err == nil {
			createdAt, lastSeen = absTimestamp(u.CreatedAt), absTimestamp(u.LastLogin)
		}
	}

	user := gin.H{
		"id":                              jfUserID(acc.Name),
		"username":                        acc.Name,
		"type":                            "user",
		"isActive":                        true,
		"isLocked":                        false,
		"createdAt":                       createdAt,
		"lastSeen":                        lastSeen,
		"hasOpenIDLink":                   false,
		"mediaProgress":                   progress,
		"bookmarks":                       make([]any, 0),
		"librariesAccessible":             ids,
		"seriesHideFromContinueListening": make([]string, 0),
		"itemTagsSelected":                make([]string, 0),
		"itemTagsAccessible":              make([]string, 0),
		"permissions": gin.H{
			"download": false, "update": false, "delete": false, "upload": false,
			"accessAllLibraries": false, "accessAllTags": true, "accessExplicitContent": true,
		},
	}
	if token != "" {
		user["token"] = token
	}

	return user
}

func absGroups(c *gin.Context) []libGroup {
	return groupsOf(accessOf(c), "audiobook")
}

func absLibraryOf(g libGroup, lang string) gin.H {
	id := jfGroupID(g.Name)
	name := groupTitle(&g, lang)
	// Every field of Audiobookshelf's library JSON: plappa's decoder drops
	// the list (and keeps loading) when one is missing.
	return gin.H{
		"id":        id,
		"name":      name,
		"mediaType": "book",
		"provider":  "audible",
		"icon":      "audiobookshelf",
		"folders": []gin.H{
			{"id": id, "libraryId": id, "fullPath": logger.JoinStrings("/", name), "addedAt": 0},
		},
		"displayOrder":    1,
		"createdAt":       0,
		"lastUpdate":      0,
		"lastScan":        nil,
		"lastScanVersion": nil,
		"settings": gin.H{
			"coverAspectRatio":                   1,
			"disableWatcher":                     true,
			"autoScanCronExpression":             nil,
			"skipMatchingMediaWithAsin":          false,
			"skipMatchingMediaWithIsbn":          false,
			"audiobooksOnly":                     false,
			"epubsAllowScriptedContent":          false,
			"hideSingleBookSeries":               false,
			"onlyShowLaterBooksInContinueSeries": false,
			"metadataPrecedence": []string{
				"folderStructure", "audioMetatags", "nfoFile", "txtFiles", "opfFile", "absMetadata",
			},
			"markAsFinishedPercentComplete": nil,
			"markAsFinishedTimeRemaining":   10,
		},
	}
}

// absListeningSessions answers /api/me/listening-sessions with no sessions:
// plappa asks for them after syncing and waits for the answer.
func absListeningSessions(c *gin.Context) {
	perPage := max(1, cmp.Or(absIntQuery(c, "itemsPerPage"), 10))
	c.JSON(http.StatusOK, gin.H{
		"total":        0,
		"numPages":     0,
		"page":         absIntQuery(c, "page"),
		"itemsPerPage": perPage,
		"sessions":     make([]any, 0),
	})
}

func absIntQuery(c *gin.Context, name string) int {
	n, _ := strconv.Atoi(c.Query(name))
	return n
}

func absLibraries(c *gin.Context) {
	items := absGroups(c)
	libraries := make([]gin.H, 0, len(items))

	for itemIndex := range items {
		g := items[itemIndex]

		libraries = append(libraries, absLibraryOf(g, requestLanguage(c)))
	}

	c.JSON(http.StatusOK, gin.H{"libraries": libraries})
}

func absLibraryGroup(c *gin.Context) *libGroup {
	g := jfGroupOf(absGroups(c), c.Param("id"))
	if g == nil {
		c.AbortWithStatus(http.StatusNotFound)
	}

	return g
}

func absLibrary(c *gin.Context) {
	g := absLibraryGroup(c)
	if g == nil {
		return
	}

	library := absLibraryOf(*g, requestLanguage(c))
	if !strings.Contains(c.Query("include"), "filterdata") {
		c.JSON(http.StatusOK, library)

		return
	}

	c.JSON(
		http.StatusOK,
		gin.H{
			"library":          library,
			"issues":           0,
			"numUserPlaylists": 0,
			"filterdata":       absFilterData(),
		},
	)
}

func absFilterData() gin.H {
	return gin.H{
		"authors": make(
			[]any,
			0,
		),
		"narrators":  make([]any, 0),
		"genres":     make([]any, 0),
		"tags":       make([]any, 0),
		"series":     make([]any, 0),
		"publishers": make([]any, 0),
		"languages":  make([]any, 0),
	}
}

func absBookID(id uint64) string { return jfID(jfBook, id) }

func absFindBook(c *gin.Context, id string) (libGroup, jfRow, bool) {
	g, row, ok := absLookupBook(c, id)
	if !ok {
		c.AbortWithStatus(http.StatusNotFound)
	}

	return g, row, ok
}

// absLookupBook finds a book of the account's libraries without answering.
func absLookupBook(c *gin.Context, id string) (libGroup, jfRow, bool) {
	code, n, valid := parseJFID(id)
	if valid && code == jfBook {
		items := absGroups(c)
		for itemIndex := range items {
			g := items[itemIndex]
			rows, _ := jfRows(jfKinds[jfBook], jfQuery{
				Groups: []libGroup{
					g,
				},
				Cond:    " AND x.id = ?",
				Args:    []any{n},
				Limit:   1,
				NoTotal: true,
			})

			if len(rows) > 0 {
				return g, rows[0], true
			}
		}
	}

	return libGroup{}, jfRow{}, false
}

func absItemOf(g libGroup, r jfRow, lang string) gin.H {
	id := absBookID(r.ID)
	date, _ := time.Parse(time.RFC3339, jfCreated(r.Created))
	title, description := r.Name, r.Overview

	if lang != "" && lang != "en" {
		tr := database.TranslationsIn("dbaudiobook", lang, []uint{uint(r.DbID)})[uint(r.DbID)]

		title, description = firstText(tr["title"], title), firstText(tr["overview"], description)
	}

	metadata := gin.H{
		"title":             title,
		"titleIgnorePrefix": title,
		"subtitle":          nil,
		"authorName":        r.Artist,
		"authorNameLF":      r.Artist,
		"authors":           make([]absName, 0),
		"narrators":         make([]string, 0),
		"narratorName":      "",
		"seriesName":        "",
		"description":       description,
		"genres":            make([]string, 0),
		"series":            make([]any, 0),
		"publishedYear":     nil,
		"publishedDate":     nil,
		"publisher":         nil,
		"isbn":              nil,
		"asin":              nil,
		"language":          nil,
		"explicit":          false,
	}
	if r.Year > 0 {
		metadata["publishedYear"] = strconv.Itoa(r.Year)
	}

	added := int64(0)
	if !date.IsZero() {
		added = date.UnixMilli()
	}

	library := jfGroupID(g.Name)

	return gin.H{
		"id":          id,
		"ino":         id,
		"libraryId":   library,
		"folderId":    library,
		"path":        title,
		"relPath":     title,
		"addedAt":     added,
		"updatedAt":   added,
		"mtimeMs":     added,
		"ctimeMs":     added,
		"birthtimeMs": added,
		"lastScan":    added,
		"scanVersion": absVersion,
		"mediaType":   "book",
		"isFile":      r.Children == 1,
		"isMissing":   false,
		"isInvalid":   false,
		"numFiles":    r.Children,
		"size":        r.Size,
		"media": gin.H{
			"id":            id,
			"libraryItemId": id,
			"metadata":      metadata,
			"coverPath":     logger.JoinStrings("/api/items/", id, "/cover"),
			"duration":      r.Runtime,
			"numTracks":     r.Children,
			"numAudioFiles": r.Children,
			"numChapters":   0,
			"tags":          make([]string, 0),
			"ebookFile":     nil,
			"ebookFormat":   nil,
			"size":          r.Size,
		},
	}
}

func absItemsOf(c *gin.Context, g libGroup, rows []jfRow) []gin.H {
	items := make([]gin.H, 0, len(rows))
	lang := requestLanguage(c)

	for rowIndex := range rows {
		row := rows[rowIndex]

		items = append(items, absItemOf(g, row, lang))
	}

	return items
}

func absLibraryItems(c *gin.Context) {
	g := absLibraryGroup(c)
	if g == nil {
		return
	}

	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))

	page, limit = min(max(page, 0), 1_000_000), min(max(limit, 0), 1000)

	order := map[string]string{
		"addedAt": "x.created", "updatedAt": "x.created", "media.duration": "x.runtime",
		"media.metadata.authorName": "x.artist COLLATE NOCASE", "media.metadata.authorNameLF": "x.artist COLLATE NOCASE",
		"media.metadata.publishedYear": "x.year",
	}[c.Query("sort")]

	if order == "" {
		order = "x.name COLLATE NOCASE"
	}

	if c.Query("desc") == "1" || c.Query("sortDesc") == "1" || c.Query("sortDesc") == "true" ||
		c.Query("desc") == "true" {
		order = logger.JoinStrings(order, " DESC")
	}

	rows, total := jfRows(
		jfKinds[jfBook],
		jfQuery{Groups: []libGroup{*g}, Start: page * limit, Limit: limit, Order: order},
	)
	c.JSON(http.StatusOK, gin.H{
		"results": absItemsOf(c, *g, rows), "total": total, "limit": limit, "page": page,
		"sortBy": c.Query("sort"), "sortDesc": strings.HasSuffix(order, " DESC"), "filterBy": "",
		"mediaType": "book", "minified": true, "collapseseries": false, "include": "",
	})
}

func absSearch(c *gin.Context) {
	g := absLibraryGroup(c)
	if g == nil {
		return
	}

	q := strings.ToLower(strings.TrimSpace(c.Query("q")))
	results := make([]gin.H, 0)

	if q != "" {
		rows, _ := jfRows(jfKinds[jfBook], jfQuery{
			Groups: []libGroup{
				*g,
			},
			Cond:    " AND (instr(lower(x.name), ?) > 0 OR instr(lower(x.artist), ?) > 0)",
			Args:    []any{q, q},
			NoTotal: true,
			Limit:   30,
		})
		for rowIndex := range rows {
			row := rows[rowIndex]
			key, value := "title", row.Name

			if !strings.Contains(strings.ToLower(value), q) {
				key, value = "author", row.Artist
			}

			results = append(results, gin.H{
				"libraryItem": absItemOf(
					*g,
					row,
					requestLanguage(c),
				),
				"matchKey":  key,
				"matchText": value,
			})
		}
	}

	c.JSON(
		http.StatusOK,
		gin.H{
			"book":      results,
			"authors":   make([]any, 0),
			"narrators": make([]any, 0),
			"series":    make([]any, 0),
			"tags":      make([]any, 0),
		},
	)
}

func absCover(c *gin.Context) {
	_, row, ok := absFindBook(c, c.Param("id"))
	if !ok {
		return
	}

	dbID := row.DbID
	if path, err := libraryCoverFile("audiobook", &dbID); err == nil {
		c.File(path)

		return
	}

	c.AbortWithStatus(http.StatusNotFound)
}

func absStream(c *gin.Context) {
	_, row, ok := absFindBook(c, c.Param("id"))
	if !ok {
		return
	}

	part, err := strconv.ParseUint(c.Param("file"), 10, 64)
	if err != nil ||
		database.Getdatarow[uint64](
			false,
			"SELECT audiobook_id FROM audiobook_files WHERE id = ?",
			&part,
		) != row.ID {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	serveMediaFile(c, "audiobook", part)
}

type absTrack struct {
	Index       int     `json:"index"`
	Ino         string  `json:"ino"`
	StartOffset float64 `json:"startOffset"`
	Duration    float64 `json:"duration"`
	Title       string  `json:"title"`
	ContentURL  string  `json:"contentUrl"`
	MIMEType    string  `json:"mimeType"`
	Metadata    gin.H   `json:"metadata"`
}

// absFileMetadata is an Audiobookshelf file's metadata.
func absFileMetadata(part jfRow) gin.H {
	name := filepath.Base(part.Location)

	var changed int64

	if st, err := os.Stat(part.Location); err == nil {
		changed = st.ModTime().UnixMilli()
	}

	return gin.H{
		"filename":    name,
		"ext":         filepath.Ext(name),
		"path":        name,
		"relPath":     name,
		"size":        part.Size,
		"mtimeMs":     changed,
		"ctimeMs":     changed,
		"birthtimeMs": changed,
	}
}

type absChapter struct {
	ID    int     `json:"id"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
	Title string  `json:"title"`
}

func absParts(g libGroup, id uint64) []jfRow {
	rows, _ := jfRows(jfKinds[jfBookPart], jfQuery{
		Groups: []libGroup{g}, Cond: " AND x.parent_id = ?", Args: []any{id},
		Order: "x.pidx, x.idx, x.loc", NoTotal: true,
	})

	return rows
}

func absPlaybackParts(c *gin.Context, g libGroup, book jfRow) []jfRow {
	parts := absParts(g, book.ID)
	for partIndex := range parts {
		if parts[partIndex].Runtime > 0 {
			continue
		}

		probe, err := probeMedia(c.Request.Context(), parts[partIndex].Location)
		if err == nil {
			parts[partIndex].Runtime = probe.Duration
		} else if len(parts) == 1 {
			parts[partIndex].Runtime = book.Runtime
		}
	}

	return parts
}

// absTracks are the book's audio tracks. A track's contentUrl is the
// file route with its ino (as Audiobookshelf 2.18+ answers): apps such as
// BookPlayer stream by the ino and find it there.
func absTracks(bookID string, parts []jfRow) ([]absTrack, float64) {
	tracks := make([]absTrack, 0, len(parts))
	offset := 0.0

	for partIndex := range parts {
		part := &parts[partIndex]

		ino := strconv.FormatUint(part.ID, 10)

		tracks = append(tracks, absTrack{
			Index: partIndex + 1, Ino: ino, StartOffset: offset, Duration: part.Runtime,
			Title:      fileTitle(filepath.Base(part.Location)),
			ContentURL: logger.JoinStrings("/api/items/", bookID, "/file/", ino),
			MIMEType:   mediaContentType(part.Location),
			Metadata:   absFileMetadata(*part),
		})

		offset += part.Runtime
	}

	return tracks, offset
}

func absChapters(book jfRow, parts []jfRow, tracks []absTrack, duration float64) []absChapter {
	dbID := book.DbID // &book.DbID would move the whole row to the heap
	rows := database.StructscanT[database.DbaudiobookChapter](
		false,
		32,
		"SELECT title, start_time_ms, end_time_ms, runtime_ms FROM dbaudiobook_chapters "+
			"WHERE dbaudiobook_id = ? ORDER BY chapter_number, id",
		&dbID,
	)

	chapters := make([]absChapter, 0, max(len(tracks), len(rows)))
	for rowIndex := range rows {
		row := rows[rowIndex]
		start, end := float64(row.StartTimeMs)/1000, float64(row.EndTimeMs)/1000

		if end <= start {
			end = start + float64(row.RuntimeMs)/1000
		}

		if start >= 0 && end > start && end <= duration+1 {
			chapters = append(
				chapters,
				absChapter{len(chapters), start, min(end, duration), row.Title},
			)
		}
	}

	if len(chapters) == len(rows) && len(rows) > 0 {
		return chapters
	}

	chapters = chapters[:0]
	if len(parts) == 1 {
		ext := strings.ToLower(filepath.Ext(parts[0].Location))
		if ext == ".m4b" || ext == ".m4a" || ext == ".mp4" {
			embedded, _ := tags.ReadMP4Chapters(parts[0].Location)
			for embeddedIndex := range embedded {
				row := embedded[embeddedIndex]
				start, end := float64(
					row.StartMS,
				)/1000, min(
					float64(row.StartMS+row.RuntimeMS)/1000,
					duration,
				)

				if start >= 0 && end > start {
					chapters = append(chapters, absChapter{len(chapters), start, end, row.Title})
				}
			}

			if len(chapters) > 0 {
				return chapters
			}
		}
	}

	for trackIndex := range tracks {
		track := tracks[trackIndex]

		chapters = append(
			chapters,
			absChapter{
				len(chapters),
				track.StartOffset,
				track.StartOffset + track.Duration,
				track.Title,
			},
		)
	}

	return chapters
}

// absMediaMeta returns the "media" map of an item and its "metadata" map,
// creating them when missing.
func absMediaMeta(item gin.H) (media, meta gin.H) {
	media, ok := item["media"].(gin.H)
	if !ok {
		media = gin.H{}
		item["media"] = media
	}

	meta, ok = media["metadata"].(gin.H)
	if !ok {
		meta = gin.H{}
		media["metadata"] = meta
	}

	return media, meta
}

func absExpand(c *gin.Context, g libGroup, row jfRow, parts []jfRow) gin.H {
	dbID := row.DbID // &row.DbID would move the whole row to the heap
	item := absItemOf(g, row, requestLanguage(c))
	id := absBookID(row.ID)
	tracks, duration := absTracks(id, parts)
	media, meta := absMediaMeta(item)

	meta["authors"] = database.StructscanT[absName](
		false,
		4,
		"SELECT CAST(a.id AS TEXT) AS id, a.name FROM dbaudiobook_authors r JOIN dbauthors a ON a.id = r.dbauthor_id "+
			"WHERE r.dbaudiobook_id = ? ORDER BY r.position",
		&dbID,
	)

	narrators := database.GetrowsN[string](false, 4,
		"SELECT a.name FROM dbaudiobook_narrators r JOIN dbnarrators a ON a.id = r.dbnarrator_id "+
			"WHERE r.dbaudiobook_id = ? ORDER BY r.position", &dbID)

	meta["narrators"], meta["narratorName"] = narrators, logger.JoinStringsSep(narrators, ", ")

	chapters := absChapters(row, parts, tracks, duration)

	media["tracks"], media["duration"], media["chapters"], media["numChapters"] = tracks, duration, chapters, len(
		chapters,
	)

	audioFiles := make([]gin.H, 0, len(parts))
	libraryFiles := make([]gin.H, 0, len(parts))

	var size int64

	for partIndex := range parts {
		part := &parts[partIndex]

		ino := strconv.FormatUint(part.ID, 10)
		track := tracks[partIndex]
		format := strings.ToUpper(strings.TrimPrefix(filepath.Ext(part.Location), "."))
		changed := track.Metadata["mtimeMs"]

		audioFiles = append(audioFiles, gin.H{
			"ino":                  ino,
			"index":                track.Index,
			"metadata":             track.Metadata,
			"addedAt":              changed,
			"updatedAt":            changed,
			"trackNumFromMeta":     track.Index,
			"discNumFromMeta":      nil,
			"trackNumFromFilename": nil,
			"discNumFromFilename":  nil,
			"manuallyVerified":     false,
			"exclude":              false,
			"error":                nil,
			"format":               format,
			"duration":             track.Duration,
			"bitRate":              part.Bitrate * 1000,
			"language":             nil,
			"codec": strings.ToLower(
				format,
			),
			"timeBase":         "",
			"channels":         2,
			"channelLayout":    "stereo",
			"chapters":         make([]absChapter, 0),
			"embeddedCoverArt": nil,
			"metaTags":         gin.H{},
			"mimeType":         track.MIMEType,
		})
		libraryFiles = append(libraryFiles, gin.H{
			"ino":       ino,
			"metadata":  track.Metadata,
			"addedAt":   changed,
			"updatedAt": changed,
			"fileType":  "audio",
		})

		size += part.Size
	}

	media["audioFiles"], media["size"] = audioFiles, size
	item["libraryFiles"], item["size"] = libraryFiles, size

	return item
}

type absName struct {
	ID   string `db:"id"   json:"id"`
	Name string `db:"name" json:"name"`
}

func absItem(c *gin.Context) {
	g, row, ok := absFindBook(c, c.Param("id"))
	if !ok {
		return
	}

	parts := absPlaybackParts(c, g, row)
	item := absExpand(c, g, row, parts)

	if strings.Contains(c.Query("include"), "progress") {
		if progress, found := absProgressOf(
			new(accName(accessOf(c))),
			absBookID(row.ID),
			parts,
		); found {
			item["userMediaProgress"] = progress
		}
	}

	c.JSON(http.StatusOK, item)
}

func absPlay(c *gin.Context) {
	g, row, ok := absFindBook(c, c.Param("id"))
	if !ok {
		return
	}

	name := accName(accessOf(c))
	key, ok := absKey(name, "playback")

	if !ok {
		c.AbortWithStatus(http.StatusUnauthorized)

		return
	}

	var body struct {
		MediaPlayer string         `json:"mediaPlayer"`
		DeviceInfo  map[string]any `json:"deviceInfo"`
	}

	_ = c.ShouldBindJSON(&body) // all optional

	if body.DeviceInfo == nil {
		body.DeviceInfo = make(map[string]any)
	}

	body.DeviceInfo["ipAddress"], body.DeviceInfo["serverVersion"] = c.ClientIP(), absVersion

	parts := absPlaybackParts(c, g, row)
	id := absBookID(row.ID)
	item := absExpand(c, g, row, parts)
	media, meta := absMediaMeta(item)
	now := time.Now()
	progress, _ := absProgressOf(&name, id, parts)

	if progress.IsFinished {
		progress.CurrentTime = 0
	}

	c.JSON(http.StatusOK, gin.H{
		"id":            absSessionID(key, id, name, now.Add(48*time.Hour)),
		"userId":        jfUserID(name),
		"libraryId":     item["libraryId"],
		"libraryItemId": id,
		"libraryItem":   item,
		"episodeId":     nil,
		"mediaType":     "book",
		"mediaMetadata": meta,
		"chapters":      media["chapters"],
		"coverPath":     media["coverPath"],
		"displayTitle":  meta["title"],
		"displayAuthor": meta["authorName"],
		"duration":      media["duration"],
		"playMethod":    0,
		"mediaPlayer":   cmp.Or(body.MediaPlayer, "unknown"),
		"deviceInfo":    body.DeviceInfo,
		"date":          now.Format("2006-01-02"),
		"dayOfWeek":     now.Weekday().String(),
		"timeListening": 0,
		"serverVersion": absVersion,
		"startTime":     progress.CurrentTime,
		"currentTime":   progress.CurrentTime,
		"startedAt":     now.UnixMilli(),
		"updatedAt":     now.UnixMilli(),
		"audioTracks":   media["tracks"],
		"videoTrack":    nil,
	})
}

// absBatchGet answers the expanded items of the ids (POST
// /api/items/batch/get {libraryItemIds}), leaving out unknown ones.
func absBatchGet(c *gin.Context) {
	var body struct {
		IDs []string `json:"libraryItemIds"`
	}

	if err := c.ShouldBindJSON(&body); err != nil {
		c.AbortWithStatus(http.StatusBadRequest)

		return
	}

	items := make([]gin.H, 0, len(body.IDs))
	ids := body.IDs

	for idIndex := range ids {
		id := ids[idIndex]
		if g, row, ok := absLookupBook(c, id); ok {
			items = append(items, absExpand(c, g, row, absPlaybackParts(c, g, row)))
		}
	}

	c.JSON(http.StatusOK, gin.H{"libraryItems": items})
}

// absDownload sends all files of a book as a ZIP (GET /api/items/:id/download),
// for accounts with the download right.
func absDownload(c *gin.Context) {
	_, row, ok := absFindBook(c, c.Param("id"))
	if !ok {
		return
	}

	c.Params = append(
		c.Params[:0],
		gin.Param{
			Key:   "type",
			Value: "audiobook",
		},
		gin.Param{Key: "id", Value: strconv.FormatUint(row.ID, 10)},
	)
	HandleLibraryDownloadEntry(c)
}
