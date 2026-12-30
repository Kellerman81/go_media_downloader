package api

import (
	"crypto/md5" //nolint:gosec // the Subsonic token login is defined with MD5
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"net/http"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// The Subsonic API (/subsonic/rest/<method>.view) serves the music of the
// account's music groups to Subsonic apps: artists (the album's first
// artist), albums (list entries with files) and songs (album_files).
// IDs: "ar" + dbartists.id, "al" + albums.id, "tr" + album_files.id.

const (
	subsonicVersion = "1.16.1"
	subsonicXmlns   = "http://subsonic.org/restapi"
)

// Subsonic error codes.
const (
	subErrGeneric  = 0
	subErrMissing  = 10
	subErrLogin    = 40
	subErrTokenLDA = 41
	subErrNoAccess = 50 // user is not authorized for the given operation
	subErrNotFound = 70
)

type subResp struct {
	XMLName       xml.Name `json:"-"             xml:"subsonic-response"`
	Xmlns         string   `json:"-"             xml:"xmlns,attr"`
	Status        string   `json:"status"        xml:"status,attr"`
	Version       string   `json:"version"       xml:"version,attr"`
	Type          string   `json:"type"          xml:"type,attr"`
	ServerVersion string   `json:"serverVersion" xml:"serverVersion,attr"`
	OpenSubsonic  bool     `json:"openSubsonic"  xml:"openSubsonic,attr"`

	Error         *subError      `json:"error,omitempty"                  xml:"error,omitempty"`
	License       *subLicense    `json:"license,omitempty"                xml:"license,omitempty"`
	Extensions    []subExtension `json:"openSubsonicExtensions,omitempty" xml:"openSubsonicExtensions,omitempty"`
	MusicFolders  *subFolders    `json:"musicFolders,omitempty"           xml:"musicFolders,omitempty"`
	Indexes       *subIndexes    `json:"indexes,omitempty"                xml:"indexes,omitempty"`
	Artists       *subIndexes    `json:"artists,omitempty"                xml:"artists,omitempty"`
	Artist        *subArtist     `json:"artist,omitempty"                 xml:"artist,omitempty"`
	ArtistInfo    *subArtistInfo `json:"artistInfo,omitempty"             xml:"artistInfo,omitempty"`
	ArtistInfo2   *subArtistInfo `json:"artistInfo2,omitempty"            xml:"artistInfo2,omitempty"`
	Album         *subAlbum      `json:"album,omitempty"                  xml:"album,omitempty"`
	AlbumInfo     *subAlbumInfo  `json:"albumInfo,omitempty"              xml:"albumInfo,omitempty"`
	Song          *subChild      `json:"song,omitempty"                   xml:"song,omitempty"`
	Directory     *subDirectory  `json:"directory,omitempty"              xml:"directory,omitempty"`
	AlbumList     *subChildList  `json:"albumList,omitempty"              xml:"albumList,omitempty"`
	AlbumList2    *subAlbumList  `json:"albumList2,omitempty"             xml:"albumList2,omitempty"`
	RandomSongs   *subSongs      `json:"randomSongs,omitempty"            xml:"randomSongs,omitempty"`
	SongsByGenre  *subSongs      `json:"songsByGenre,omitempty"           xml:"songsByGenre,omitempty"`
	TopSongs      *subSongs      `json:"topSongs,omitempty"               xml:"topSongs,omitempty"`
	SimilarSongs  *subSongs      `json:"similarSongs,omitempty"           xml:"similarSongs,omitempty"`
	SimilarSongs2 *subSongs      `json:"similarSongs2,omitempty"          xml:"similarSongs2,omitempty"`
	Genres        *subGenres     `json:"genres,omitempty"                 xml:"genres,omitempty"`
	SearchResult2 *subSearch     `json:"searchResult2,omitempty"          xml:"searchResult2,omitempty"`
	SearchResult3 *subSearch     `json:"searchResult3,omitempty"          xml:"searchResult3,omitempty"`
	Starred       *subSearch     `json:"starred,omitempty"                xml:"starred,omitempty"`
	Starred2      *subSearch     `json:"starred2,omitempty"               xml:"starred2,omitempty"`
	Playlists     *subPlaylists  `json:"playlists,omitempty"              xml:"playlists,omitempty"`
	Playlist      *subPlaylist   `json:"playlist,omitempty"               xml:"playlist,omitempty"`
	NowPlaying    *subEmptyList  `json:"nowPlaying,omitempty"             xml:"nowPlaying,omitempty"`
	ScanStatus    *subScanStatus `json:"scanStatus,omitempty"             xml:"scanStatus,omitempty"`
	User          *subUser       `json:"user,omitempty"                   xml:"user,omitempty"`
	Bookmarks     *subEmptyList  `json:"bookmarks,omitempty"              xml:"bookmarks,omitempty"`
	Lyrics        *subLyrics     `json:"lyrics,omitempty"                 xml:"lyrics,omitempty"`
	LyricsList    *subLyricsList `json:"lyricsList,omitempty"             xml:"lyricsList,omitempty"`
	Podcasts      *subEmptyList  `json:"podcasts,omitempty"               xml:"podcasts,omitempty"`
	RadioStations *subEmptyList  `json:"internetRadioStations,omitempty"  xml:"internetRadioStations,omitempty"`
}

type subError struct {
	Code    int    `json:"code"    xml:"code,attr"`
	Message string `json:"message" xml:"message,attr"`
}

type subLicense struct {
	Valid bool `json:"valid" xml:"valid,attr"`
}

type subExtension struct {
	Name     string `json:"name"     xml:"name,attr"`
	Versions []int  `json:"versions" xml:"versions"`
}

type subFolder struct {
	ID   int    `json:"id"   xml:"id,attr"`
	Name string `json:"name" xml:"name,attr"`
}

type subFolders struct {
	Folders []subFolder `json:"musicFolder" xml:"musicFolder"`
}

type subIndexes struct {
	LastModified    int64      `json:"lastModified,omitempty" xml:"lastModified,attr,omitempty"`
	IgnoredArticles string     `json:"ignoredArticles"        xml:"ignoredArticles,attr"`
	Index           []subIndex `json:"index"                  xml:"index"`
}

type subIndex struct {
	Name    string      `json:"name"   xml:"name,attr"`
	Artists []subArtist `json:"artist" xml:"artist"`
}

type subArtist struct {
	ID         string     `json:"id"                   xml:"id,attr"`
	Name       string     `json:"name"                 xml:"name,attr"`
	CoverArt   string     `json:"coverArt,omitempty"   xml:"coverArt,attr,omitempty"`
	AlbumCount int        `json:"albumCount,omitempty" xml:"albumCount,attr,omitempty"`
	Albums     []subAlbum `json:"album,omitempty"      xml:"album,omitempty"`
}

type subArtistInfo struct {
	Biography      string `json:"biography,omitempty"      xml:"biography,omitempty"`
	LargeImageURL  string `json:"largeImageUrl,omitempty"  xml:"largeImageUrl,omitempty"`
	MediumImageURL string `json:"mediumImageUrl,omitempty" xml:"mediumImageUrl,omitempty"`
}

type subAlbumInfo struct {
	Notes string `json:"notes,omitempty" xml:"notes,omitempty"`
}

type subAlbum struct {
	ID        string     `json:"id"                  xml:"id,attr"`
	Name      string     `json:"name"                xml:"name,attr"`
	Title     string     `json:"title,omitempty"     xml:"title,attr,omitempty"`
	Artist    string     `json:"artist,omitempty"    xml:"artist,attr,omitempty"`
	ArtistID  string     `json:"artistId,omitempty"  xml:"artistId,attr,omitempty"`
	CoverArt  string     `json:"coverArt,omitempty"  xml:"coverArt,attr,omitempty"`
	SongCount int        `json:"songCount"           xml:"songCount,attr"`
	Duration  int        `json:"duration"            xml:"duration,attr"`
	Created   string     `json:"created,omitempty"   xml:"created,attr,omitempty"`
	Year      int        `json:"year,omitempty"      xml:"year,attr,omitempty"`
	Genre     string     `json:"genre,omitempty"     xml:"genre,attr,omitempty"`
	PlayCount int        `json:"playCount,omitempty" xml:"playCount,attr,omitempty"`
	Songs     []subChild `json:"song,omitempty"      xml:"song,omitempty"`
}

type subChild struct {
	ID          string `json:"id"                    xml:"id,attr"`
	Parent      string `json:"parent,omitempty"      xml:"parent,attr,omitempty"`
	IsDir       bool   `json:"isDir"                 xml:"isDir,attr"`
	Title       string `json:"title"                 xml:"title,attr"`
	Album       string `json:"album,omitempty"       xml:"album,attr,omitempty"`
	Artist      string `json:"artist,omitempty"      xml:"artist,attr,omitempty"`
	Track       int    `json:"track,omitempty"       xml:"track,attr,omitempty"`
	Year        int    `json:"year,omitempty"        xml:"year,attr,omitempty"`
	Genre       string `json:"genre,omitempty"       xml:"genre,attr,omitempty"`
	CoverArt    string `json:"coverArt,omitempty"    xml:"coverArt,attr,omitempty"`
	Size        int64  `json:"size,omitempty"        xml:"size,attr,omitempty"`
	ContentType string `json:"contentType,omitempty" xml:"contentType,attr,omitempty"`
	Suffix      string `json:"suffix,omitempty"      xml:"suffix,attr,omitempty"`
	Duration    int    `json:"duration,omitempty"    xml:"duration,attr,omitempty"`
	BitRate     int    `json:"bitRate,omitempty"     xml:"bitRate,attr,omitempty"`
	Path        string `json:"path,omitempty"        xml:"path,attr,omitempty"`
	PlayCount   int    `json:"playCount,omitempty"   xml:"playCount,attr,omitempty"`
	DiscNumber  int    `json:"discNumber,omitempty"  xml:"discNumber,attr,omitempty"`
	Created     string `json:"created,omitempty"     xml:"created,attr,omitempty"`
	AlbumID     string `json:"albumId,omitempty"     xml:"albumId,attr,omitempty"`
	ArtistID    string `json:"artistId,omitempty"    xml:"artistId,attr,omitempty"`
	Type        string `json:"type,omitempty"        xml:"type,attr,omitempty"`
	MediaType   string `json:"mediaType,omitempty"   xml:"mediaType,attr,omitempty"`
	SongCount   int    `json:"songCount,omitempty"   xml:"songCount,attr,omitempty"`
}

type subDirectory struct {
	ID       string     `json:"id"               xml:"id,attr"`
	Parent   string     `json:"parent,omitempty" xml:"parent,attr,omitempty"`
	Name     string     `json:"name"             xml:"name,attr"`
	Children []subChild `json:"child"            xml:"child"`
}

type subChildList struct {
	Albums []subChild `json:"album" xml:"album"`
}

type subAlbumList struct {
	Albums []subAlbum `json:"album" xml:"album"`
}

type subSongs struct {
	Songs []subChild `json:"song" xml:"song"`
}

type subGenre struct {
	Name       string `json:"value"      xml:",chardata"`
	SongCount  int    `json:"songCount"  xml:"songCount,attr"`
	AlbumCount int    `json:"albumCount" xml:"albumCount,attr"`
}

type subGenres struct {
	Genres []subGenre `json:"genre" xml:"genre"`
}

type subSearch struct {
	Artists []subArtist `json:"artist" xml:"artist"`
	Albums  []subAlbum  `json:"album"  xml:"album"`
	Songs   []subChild  `json:"song"   xml:"song"`
}

type subEmptyList struct{}

type subLyrics struct {
	Artist string `json:"artist,omitempty" xml:"artist,attr,omitempty"`
	Title  string `json:"title,omitempty"  xml:"title,attr,omitempty"`
	Text   string `json:"value"            xml:",chardata"`
}

type subLyricsLine struct {
	Value string `json:"value" xml:",chardata"`
}

type subStructuredLyrics struct {
	Lang          string          `json:"lang"                    xml:"lang,attr"`
	Synced        bool            `json:"synced"                  xml:"synced,attr"`
	DisplayArtist string          `json:"displayArtist,omitempty" xml:"displayArtist,attr,omitempty"`
	DisplayTitle  string          `json:"displayTitle,omitempty"  xml:"displayTitle,attr,omitempty"`
	Lines         []subLyricsLine `json:"line"                    xml:"line"`
}

type subLyricsList struct {
	Structured []subStructuredLyrics `json:"structuredLyrics" xml:"structuredLyrics"`
}

type subPlaylist struct {
	ID        string     `json:"id"                 xml:"id,attr"`
	Name      string     `json:"name"               xml:"name,attr"`
	Owner     string     `json:"owner"              xml:"owner,attr"`
	Public    bool       `json:"public"             xml:"public,attr"`
	SongCount int        `json:"songCount"          xml:"songCount,attr"`
	Duration  int        `json:"duration"           xml:"duration,attr"`
	Created   string     `json:"created"            xml:"created,attr"`
	Changed   string     `json:"changed"            xml:"changed,attr"`
	CoverArt  string     `json:"coverArt,omitempty" xml:"coverArt,attr,omitempty"`
	Entries   []subChild `json:"entry,omitempty"    xml:"entry,omitempty"`
}

type subPlaylists struct {
	Playlists []subPlaylist `json:"playlist" xml:"playlist"`
}

type subScanStatus struct {
	Scanning bool `json:"scanning" xml:"scanning,attr"`
	Count    int  `json:"count"    xml:"count,attr"`
}

type subUser struct {
	Username          string `json:"username"          xml:"username,attr"`
	ScrobblingEnabled bool   `json:"scrobblingEnabled" xml:"scrobblingEnabled,attr"`
	AdminRole         bool   `json:"adminRole"         xml:"adminRole,attr"`
	SettingsRole      bool   `json:"settingsRole"      xml:"settingsRole,attr"`
	DownloadRole      bool   `json:"downloadRole"      xml:"downloadRole,attr"`
	UploadRole        bool   `json:"uploadRole"        xml:"uploadRole,attr"`
	PlaylistRole      bool   `json:"playlistRole"      xml:"playlistRole,attr"`
	CoverArtRole      bool   `json:"coverArtRole"      xml:"coverArtRole,attr"`
	CommentRole       bool   `json:"commentRole"       xml:"commentRole,attr"`
	PodcastRole       bool   `json:"podcastRole"       xml:"podcastRole,attr"`
	StreamRole        bool   `json:"streamRole"        xml:"streamRole,attr"`
	JukeboxRole       bool   `json:"jukeboxRole"       xml:"jukeboxRole,attr"`
	ShareRole         bool   `json:"shareRole"         xml:"shareRole,attr"`
	Folders           []int  `json:"folder"            xml:"folder"`
}

// subParam reads a parameter from the query or a posted form.
func subParam(c *gin.Context, name string) string {
	if v, ok := c.GetQuery(name); ok {
		return v
	}

	return c.PostForm(name)
}

func subInt(c *gin.Context, name string, def int) int {
	if n, err := strconv.Atoi(subParam(c, name)); err == nil {
		return n
	}

	return def
}

func newSubResp() *subResp {
	return &subResp{
		Xmlns: subsonicXmlns, Status: "ok", Version: subsonicVersion, Type: "gomediadownloader",
		ServerVersion: "1", OpenSubsonic: true,
	}
}

// writeSub sends the response as XML, or as JSON with f=json.
func writeSub(c *gin.Context, r *subResp) {
	switch subParam(c, "f") {
	case "json", "jsonp":
		out, err := json.Marshal(map[string]*subResp{"subsonic-response": r})
		if err != nil {
			c.AbortWithStatus(http.StatusInternalServerError)

			return
		}

		if cb := subParam(
			c,
			"callback",
		); subParam(c, "f") == "jsonp" &&
			subCallbackRe.MatchString(cb) {
			c.Data(
				http.StatusOK,
				"text/javascript; charset=utf-8",
				[]byte(logger.JoinStrings(cb, "(", string(out), ");")),
			)

			return
		}

		c.Data(http.StatusOK, "application/json; charset=utf-8", out)

	default:
		out, err := xml.Marshal(r)
		if err != nil {
			c.AbortWithStatus(http.StatusInternalServerError)

			return
		}

		c.Data(http.StatusOK, "text/xml; charset=utf-8", append([]byte(xml.Header), out...))
	}
}

var subCallbackRe = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$.]{0,63}$`)

func subFail(c *gin.Context, code int, msg string) {
	r := newSubResp()

	r.Status, r.Error = "failed", &subError{Code: code, Message: msg}
	writeSub(c, r)
}

// subAuth logs the app in: u with p (plain or "enc:" hex), or t and s
// (md5(password + salt)), which only works for the admin login: the
// accounts' passwords are stored as hashes.
func subAuth(c *gin.Context) bool {
	user := subParam(c, "u")
	if user == "" {
		subFail(c, subErrMissing, "Required parameter is missing: u")

		return false
	}

	if tok := subParam(c, "t"); tok != "" {
		if user != DefaultUsername {
			subFail(
				c,
				subErrTokenLDA,
				"Token login is not supported for this account, use the password login",
			)

			return false
		}

		// As every other login: the built-in admin is off once an admin
		// account exists, and failed attempts count toward the IP's block.
		ip, now := c.ClientIP(), time.Now()
		if loginLimiter.blockedFor(ip, now) > 0 || !builtinAdminLoginEnabled() {
			subFail(c, subErrLogin, "Wrong username or password")

			return false
		}

		salt := subParam(c, "s")
		sum := md5.Sum(
			[]byte(logger.JoinStrings(webPassword(), salt)),
		)

		if salt == "" ||
			subtle.ConstantTimeCompare(
				[]byte(strings.ToLower(tok)),
				[]byte(hex.EncodeToString(sum[:])),
			) != 1 {
			loginLimiter.fail(ip, now)
			subFail(c, subErrLogin, "Wrong username or password")

			return false
		}

		loginLimiter.reset(ip)
		setClientSession(c, adminAccess)

		return true
	}

	pass := subParam(c, "p")
	if enc, ok := strings.CutPrefix(pass, "enc:"); ok {
		b, err := hex.DecodeString(enc)
		if err != nil {
			subFail(c, subErrLogin, "Wrong username or password")

			return false
		}

		pass = string(b)
	}

	acc, err := clientAuthenticate(c, user, pass)
	if errors.Is(err, errClientNoApps) {
		subFail(
			c,
			subErrNoAccess,
			"This account may not use apps and devices: an admin can allow it under Users",
		)

		return false
	}

	if err != nil {
		subFail(c, subErrLogin, "Wrong username or password")

		return false
	}

	setClientSession(c, acc)

	return true
}

// HandleSubsonic dispatches a Subsonic call (/subsonic/rest/:method).
func HandleSubsonic(c *gin.Context) {
	method := strings.TrimSuffix(strings.TrimPrefix(c.Param("method"), "/"), ".view")

	if !subAuth(c) {
		return
	}

	h, ok := subsonicMethods[method]
	if !ok {
		subFail(c, subErrNotFound, logger.JoinStrings("Unknown method: ", method))

		return
	}

	h(c)
}

// HandleSubsonicRoot answers the API's address itself (/subsonic) like a
// ping, without a login: apps check that the address is reachable before
// they log in.
func HandleSubsonicRoot(c *gin.Context) {
	writeSub(c, newSubResp())
}

var subsonicMethods map[string]func(*gin.Context)

func init() {
	ok := func(c *gin.Context) { writeSub(c, newSubResp()) }
	with := func(set func(*subResp)) func(*gin.Context) {
		return func(c *gin.Context) {
			r := newSubResp()
			set(r)
			writeSub(c, r)
		}
	}

	subsonicMethods = map[string]func(*gin.Context){
		"ping":       ok,
		"getLicense": with(func(r *subResp) { r.License = &subLicense{Valid: true} }),
		"getOpenSubsonicExtensions": with(func(r *subResp) {
			r.Extensions = []subExtension{
				{Name: "formPost", Versions: []int{1}},
				{Name: "songLyrics", Versions: []int{1}},
			}
		}),
		"getMusicFolders":   subMusicFolders,
		"getIndexes":        func(c *gin.Context) { subArtistIndex(c, false) },
		"getArtists":        func(c *gin.Context) { subArtistIndex(c, true) },
		"getArtist":         subGetArtist,
		"getArtistInfo":     func(c *gin.Context) { subGetArtistInfo(c, false) },
		"getArtistInfo2":    func(c *gin.Context) { subGetArtistInfo(c, true) },
		"getAlbum":          subGetAlbum,
		"getAlbumInfo":      with(func(r *subResp) { r.AlbumInfo = &subAlbumInfo{} }),
		"getAlbumInfo2":     with(func(r *subResp) { r.AlbumInfo = &subAlbumInfo{} }),
		"getSong":           subGetSong,
		"getMusicDirectory": subGetDirectory,
		"getAlbumList":      func(c *gin.Context) { subGetAlbumList(c, false) },
		"getAlbumList2":     func(c *gin.Context) { subGetAlbumList(c, true) },
		"getRandomSongs":    subGetRandomSongs,
		"getSongsByGenre":   subGetSongsByGenre,
		"getGenres":         subGetGenres,
		"search2":           func(c *gin.Context) { subSearchAll(c, false) },
		"search3":           func(c *gin.Context) { subSearchAll(c, true) },
		"getCoverArt":       subGetCoverArt,
		"stream":            subStream,
		"download":          subDownload,
		"scrobble":          subScrobble,
		"getStarred":        func(c *gin.Context) { subGetStarred(c, false) },
		"getStarred2":       func(c *gin.Context) { subGetStarred(c, true) },
		"star":              func(c *gin.Context) { subStar(c, true) },
		"unstar":            func(c *gin.Context) { subStar(c, false) },
		"setRating":         ok,
		"getPlaylists":      subGetPlaylists,
		"getPlaylist":       subGetPlaylist,
		"createPlaylist":    subCreatePlaylist,
		"updatePlaylist":    subUpdatePlaylist,
		"deletePlaylist":    subDeletePlaylist,
		"getNowPlaying":     with(func(r *subResp) { r.NowPlaying = &subEmptyList{} }),
		"getScanStatus":     with(func(r *subResp) { r.ScanStatus = &subScanStatus{} }),
		"getTopSongs":       with(func(r *subResp) { r.TopSongs = &subSongs{} }),
		"getSimilarSongs": func(c *gin.Context) {
			r := newSubResp()

			r.SimilarSongs = &subSongs{Songs: subSimilarSongs(c)}
			writeSub(c, r)
		},
		"getSimilarSongs2": func(c *gin.Context) {
			r := newSubResp()

			r.SimilarSongs2 = &subSongs{Songs: subSimilarSongs(c)}
			writeSub(c, r)
		},
		"getBookmarks":      with(func(r *subResp) { r.Bookmarks = &subEmptyList{} }),
		"getLyrics":         subGetLyrics,
		"getLyricsBySongId": subGetLyricsBySongID,
		"getPodcasts":       with(func(r *subResp) { r.Podcasts = &subEmptyList{} }),
		"getInternetRadioStations": with(func(r *subResp) {
			r.RadioStations = &subEmptyList{}
		}),
		"getUser":       subGetUser,
		"savePlayQueue": ok,
	}
}

// subGroups are the account's music groups, or the one musicFolderId
// names (1-based).
func subGroups(c *gin.Context) []libGroup {
	groups := groupsOf(accessOf(c), "album")

	if n := subInt(c, "musicFolderId", 0); n > 0 {
		if n > len(groups) {
			return nil
		}

		return groups[n-1 : n]
	}

	return groups
}

func subMusicFolders(c *gin.Context) {
	lang := requestLanguage(c)
	r := newSubResp()

	r.MusicFolders = &subFolders{Folders: make([]subFolder, 0)}

	groups := groupsOf(accessOf(c), "album")
	for groupIndex := range groups {
		r.MusicFolders.Folders = append(
			r.MusicFolders.Folders,
			subFolder{ID: groupIndex + 1, Name: groupTitle(&groups[groupIndex], lang)},
		)
	}

	writeSub(c, r)
}

func subGetUser(c *gin.Context) {
	acc := accessOf(c)
	r := newSubResp()

	r.User = &subUser{
		Username:          acc.Name,
		ScrobblingEnabled: true,
		AdminRole:         acc.Admin(),
		DownloadRole:      acc.CanDownload(),
		CoverArtRole:      true,
		StreamRole:        true,
		Folders:           make([]int, 0),
	}

	for elementIndex := range groupsOf(acc, "album") {
		r.User.Folders = append(r.User.Folders, elementIndex+1)
	}

	writeSub(c, r)
}

// --- artists ----------------------------------------------------------------

// subArticles are skipped when sorting artists into the index.
const subArticles = "The El La Los Las Le Les Die Der Das"

// The music of a request: the artists, albums and songs of the Jellyfin
// item queries (jfRows), so both APIs show the same. Conditions and orders
// are on the query's columns (x.).

// subQuery runs an item query of the account's music groups without a
// total.
func subQuery(
	c *gin.Context,
	code byte,
	cond string,
	args []any,
	order string,
	start, limit int,
) ([]jfRow, []jfItem) {
	k := jfKinds[code]
	rows, _ := jfRows(
		k,
		jfQuery{
			Groups:  subGroups(c),
			Cond:    cond,
			Args:    args,
			Order:   order,
			Start:   start,
			Limit:   limit,
			NoTotal: true,
		},
	)

	return rows, jfItems(k, rows, "", requestLanguage(c))
}

func subArtistID(n uint64) string { return logger.JoinStrings("ar", strconv.FormatUint(n, 10)) }
func subAlbumID(n uint64) string  { return logger.JoinStrings("al", strconv.FormatUint(n, 10)) }
func subSongID(n uint64) string   { return logger.JoinStrings("tr", strconv.FormatUint(n, 10)) }

// subArtists returns artists (ID 0: the albums without one).
func subArtists(c *gin.Context, cond string, args []any, start, limit int) []subArtist {
	rows, items := subQuery(c, jfArtist, cond, args, "", start, limit)

	out := make([]subArtist, 0, len(rows))
	for rowIndex := range rows {
		id := subArtistID(rows[rowIndex].ID)

		out = append(
			out,
			subArtist{
				ID:         id,
				Name:       items[rowIndex].Name,
				CoverArt:   id,
				AlbumCount: rows[rowIndex].Children,
			},
		)
	}

	return out
}

// subIndexKey is the index letter of an artist name ("#" for the rest).
func subIndexKey(name string) string {
	for art := range strings.FieldsSeq(subArticles) {
		if rest, ok := strings.CutPrefix(name, logger.JoinStrings(art, " ")); ok && rest != "" {
			name = rest
			break
		}
	}

	// The first character: a letter, else "#".
	if r, _ := utf8.DecodeRuneInString(name); unicode.IsLetter(r) {
		return strings.ToUpper(string(r))
	}

	return "#"
}

func subArtistIndex(c *gin.Context, id3 bool) {
	idx := &subIndexes{IgnoredArticles: subArticles, Index: make([]subIndex, 0)}
	if !id3 {
		idx.LastModified = time.Now().UnixMilli()
	}

	byKey := make(map[string]int)

	items := subArtists(c, "", nil, 0, 0)
	for itemIndex := range items {
		a := items[itemIndex]
		if !id3 {
			a.AlbumCount, a.CoverArt = 0, ""
		}

		key := subIndexKey(a.Name)

		i, ok := byKey[key]
		if !ok {
			i = len(idx.Index)
			byKey[key] = i
			idx.Index = append(idx.Index, subIndex{Name: key})
		}

		idx.Index[i].Artists = append(idx.Index[i].Artists, a)
	}

	slices.SortFunc(idx.Index, func(a, b subIndex) int { return strings.Compare(a.Name, b.Name) })

	r := newSubResp()
	if id3 {
		r.Artists = idx
	} else {
		r.Indexes = idx
	}

	writeSub(c, r)
}

// subID returns the number of an ID with the prefix.
func subID(c *gin.Context, prefix string) (uint64, bool) {
	s, ok := strings.CutPrefix(subParam(c, "id"), prefix)
	if !ok {
		return 0, false
	}

	n, err := strconv.ParseUint(s, 10, 64)

	return n, err == nil
}

func subGetArtist(c *gin.Context) {
	id, ok := subID(c, "ar")
	if !ok {
		subFail(c, subErrNotFound, "Artist not found")

		return
	}

	art, albums, ok := subArtistAlbums(c, id)
	if !ok {
		subFail(c, subErrNotFound, "Artist not found")

		return
	}

	art.Albums = albums

	r := newSubResp()

	r.Artist = art
	writeSub(c, r)
}

// subArtistAlbums returns an artist with the albums of it the account may
// see; false when there are none.
func subArtistAlbums(c *gin.Context, id uint64) (*subArtist, []subAlbum, bool) {
	albums := subAlbums(c, " AND x.artist_id = ?", []any{id}, "x.year, x.name COLLATE NOCASE", 0, 0)
	if len(albums) == 0 {
		return nil, nil, false
	}

	return &subArtist{
		ID:         subArtistID(id),
		Name:       albums[0].Artist,
		CoverArt:   subArtistID(id),
		AlbumCount: len(albums),
	}, albums, true
}

func subGetArtistInfo(c *gin.Context, id3 bool) {
	id, ok := subID(c, "ar")
	if !ok {
		subFail(c, subErrNotFound, "Artist not found")

		return
	}

	bio := database.Getdatarow[string](
		false,
		"SELECT COALESCE(bio, '') FROM dbartists WHERE id = ?",
		&id,
	)
	info := &subArtistInfo{Biography: bio}

	r := newSubResp()
	if id3 {
		r.ArtistInfo2 = info
	} else {
		r.ArtistInfo = info
	}

	writeSub(c, r)
}

// --- albums -----------------------------------------------------------------

// subAlbums returns albums (cond and order on the album query).
func subAlbums(c *gin.Context, cond string, args []any, order string, start, limit int) []subAlbum {
	rows, items := subQuery(c, jfAlbum, cond, args, order, start, limit)

	out := make([]subAlbum, 0, len(rows))
	for rowIndex := range rows {
		r := &rows[rowIndex]
		id := subAlbumID(r.ID)

		out = append(out, subAlbum{
			ID:        id,
			Name:      items[rowIndex].Name,
			Artist:    r.Artist,
			ArtistID:  subArtistID(r.ArtistID),
			CoverArt:  id,
			SongCount: r.Children,
			Duration: int(
				r.Runtime,
			),
			Created: subTime(r.Created),
			Year:    r.Year,
			Genre:   firstGenre(r.Genres),
		})
	}

	return out
}

// child is the album as a folder (the non-ID3 calls).
func (a *subAlbum) child() subChild {
	return subChild{
		ID:        a.ID,
		Parent:    a.ArtistID,
		IsDir:     true,
		Title:     a.Name,
		Album:     a.Name,
		Artist:    a.Artist,
		Year:      a.Year,
		Genre:     a.Genre,
		CoverArt:  a.CoverArt,
		Created:   a.Created,
		Duration:  a.Duration,
		SongCount: a.SongCount,
		AlbumID:   a.ID,
		ArtistID:  a.ArtistID,
	}
}

func firstGenre(genres string) string {
	g, _, _ := strings.Cut(genres, ",")
	return strings.TrimSpace(g)
}

// subTime turns a database time into ISO 8601.
func subTime(s string) string {
	if s == "" {
		return ""
	}

	return opdsTime(s)
}

func subGetAlbum(c *gin.Context) {
	id, ok := subID(c, "al")
	if !ok {
		subFail(c, subErrNotFound, "Album not found")

		return
	}

	albums := subAlbums(c, " AND x.id = ?", []any{id}, "", 0, 1)
	if len(albums) == 0 {
		subFail(c, subErrNotFound, "Album not found")

		return
	}

	a := albums[0]

	a.Songs = subSongList(c, " AND x.parent_id = ?", []any{id}, subTrackOrder, 0, 0)

	r := newSubResp()

	r.Album = &a
	writeSub(c, r)
}

// subGenreCond matches albums and songs of a genre in their comma
// separated list.
const subGenreCond = " AND (',' || replace(x.genres, ', ', ',') || ',') LIKE ?"

// The account's plays of an album x (the user as argument).
const (
	subPlaysExpr = "(SELECT COALESCE(sum(h.plays), 0) FROM play_history h INNER JOIN album_files f ON f.id = h.file_id " +
		"WHERE h.username = ? AND h.kind = 'track' AND f.album_id = x.id)"
	subLastPlayedExpr = "(SELECT max(h.updated_at) FROM play_history h INNER JOIN album_files f ON f.id = h.file_id " +
		"WHERE h.username = ? AND h.kind = 'track' AND f.album_id = x.id AND h.plays > 0)"
)

// subAlbumListOrder returns the ORDER BY and extra condition of an album
// list type, with their arguments (the condition's first).
func subAlbumListOrder(c *gin.Context) (order, cond string, args []any, ok bool) {
	user := accName(accessOf(c))

	switch subParam(c, "type") {
	case "random":
		return "random()", "", nil, true
	case "newest":
		return "x.id DESC", "", nil, true
	case "alphabeticalByName":
		return "x.name COLLATE NOCASE", "", nil, true
	case "alphabeticalByArtist":
		return "x.artist COLLATE NOCASE, x.year, x.name COLLATE NOCASE", "", nil, true
	case "byYear":
		from, to := subInt(c, "fromYear", 0), subInt(c, "toYear", 9999)
		if from > to {
			return "x.year DESC", " AND x.year BETWEEN ? AND ?", []any{to, from}, true
		}

		return "x.year", " AND x.year BETWEEN ? AND ?", []any{from, to}, true

	case "byGenre":
		return "x.name COLLATE NOCASE", subGenreCond, []any{
			logger.JoinStrings("%,", subParam(c, "genre"), ",%"),
		}, true

	case "frequent", "highest":
		return subPlaysExpr + " DESC", " AND " + subPlaysExpr + " > 0", []any{user, user}, true
	case "recent":
		return subLastPlayedExpr + " DESC", " AND " + subLastPlayedExpr + " IS NOT NULL", []any{
			user,
			user,
		}, true

	case "starred":
		cond, args := favoriteCond(user, "album", "x.id")
		return "x.name COLLATE NOCASE", logger.JoinStrings(" AND ", cond), args, true
	}

	return "", "", nil, false
}

func subGetAlbumList(c *gin.Context, id3 bool) {
	order, cond, args, ok := subAlbumListOrder(c)
	if !ok {
		subFail(c, subErrMissing, "Required parameter is missing or unknown: type")

		return
	}

	albums := subAlbums(
		c,
		cond,
		args,
		order,
		max(subInt(c, "offset", 0), 0),
		min(max(subInt(c, "size", 10), 1), 500),
	)

	r := newSubResp()

	if id3 {
		r.AlbumList2 = &subAlbumList{Albums: albums}
	} else {
		r.AlbumList = &subChildList{Albums: make([]subChild, 0)}
		for albumIndex := range albums {
			r.AlbumList.Albums = append(r.AlbumList.Albums, albums[albumIndex].child())
		}
	}

	writeSub(c, r)
}

func subGetGenres(c *gin.Context) {
	cond, args := groupsCond(subGroups(c), "e")

	rows := database.StructscanT[struct {
		Genres string `db:"genres"`
		Songs  int    `db:"songs"`
	}](false, 1024, logger.JoinStrings(
		"SELECT d.genres, (SELECT count() FROM album_files f WHERE f.album_id = e.id) AS songs FROM albums e ",
		"INNER JOIN dbalbums d ON d.id = e.dbalbum_id WHERE COALESCE(d.genres, '') != '' AND ",
		cond,
		" AND EXISTS (SELECT 1 FROM album_files f WHERE f.album_id = e.id)",
	), args...)

	counts := make(map[string]*subGenre)

	for rowIndex := range rows {
		r := rows[rowIndex]
		for g := range strings.SplitSeq(r.Genres, ",") {
			g = strings.TrimSpace(g)
			if g == "" {
				continue
			}

			if counts[g] == nil {
				counts[g] = &subGenre{Name: g}
			}

			counts[g].AlbumCount++

			counts[g].SongCount += r.Songs
		}
	}

	out := make([]subGenre, 0, len(counts))
	for _, g := range counts {
		out = append(out, *g)
	}

	slices.SortFunc(
		out,
		func(a, b subGenre) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) },
	)

	r := newSubResp()

	r.Genres = &subGenres{Genres: out}
	writeSub(c, r)
}

// --- songs ------------------------------------------------------------------

const subTrackOrder = "x.pidx, x.idx, x.loc"

// subTrackNumberRe is the track number in front of a file name.
var subTrackNumberRe = regexp.MustCompile(`^(\d{1,2}[-.])?\d{1,3}\s*[-._)]?\s+`)

// subSongList returns songs (cond and order on the track query).
func subSongList(
	c *gin.Context,
	cond string,
	args []any,
	order string,
	start, limit int,
) []subChild {
	rows, items := subQuery(c, jfTrack, cond, args, order, start, limit)

	out := make([]subChild, 0, len(rows))
	for rowIndex := range rows {
		out = append(out, subSong(&rows[rowIndex], &items[rowIndex]))
	}

	return out
}

func subSong(r *jfRow, it *jfItem) subChild {
	album := subAlbumID(r.ParentID)

	s := subChild{
		ID: subSongID(
			r.ID,
		),
		Parent: album,
		Title:  it.Name,
		Album:  r.ParentName,
		Artist: r.Artist,
		Track:  r.Idx,
		Year:   r.Year,
		Genre: firstGenre(
			r.Genres,
		),
		CoverArt:    album,
		Size:        r.Size,
		ContentType: mediaContentType(r.Location),
		Suffix: strings.TrimPrefix(
			strings.ToLower(path.Ext(r.Location)),
			".",
		),
		Duration: int(r.Runtime),
		BitRate:  r.Bitrate,
		Path: strings.TrimPrefix(
			strings.ReplaceAll(r.Location, "\\", "/"),
			"/",
		),
		DiscNumber: r.Pidx,
		Created:    subTime(r.Created),
		AlbumID:    album,
		ArtistID:   subArtistID(r.ArtistID),
		Type:       "music",
		MediaType:  "song",
	}

	if s.BitRate == 0 && r.Runtime > 0 {
		s.BitRate = int(float64(r.Size*8) / r.Runtime / 1000)
	}

	return s
}

func subGetSong(c *gin.Context) {
	id, ok := subID(c, "tr")
	if !ok {
		subFail(c, subErrNotFound, "Song not found")

		return
	}

	songs := subSongList(c, " AND x.id = ?", []any{id}, "", 0, 1)
	if len(songs) == 0 {
		subFail(c, subErrNotFound, "Song not found")

		return
	}

	r := newSubResp()

	r.Song = &songs[0]
	writeSub(c, r)
}

func subGetRandomSongs(c *gin.Context) {
	cond, args := "", make([]any, 0)

	if g := subParam(c, "genre"); g != "" {
		cond = logger.JoinStrings(cond, subGenreCond)

		args = append(args, logger.JoinStrings("%,", g, ",%"))
	}

	if y := subInt(c, "fromYear", 0); y > 0 {
		cond = logger.JoinStrings(cond, " AND x.year >= ?")

		args = append(args, y)
	}

	if y := subInt(c, "toYear", 0); y > 0 {
		cond = logger.JoinStrings(cond, " AND x.year <= ?")

		args = append(args, y)
	}

	r := newSubResp()

	r.RandomSongs = &subSongs{
		Songs: subSongList(c, cond, args, "random()", 0, min(max(subInt(c, "size", 10), 1), 500)),
	}
	writeSub(c, r)
}

func subGetSongsByGenre(c *gin.Context) {
	r := newSubResp()

	r.SongsByGenre = &subSongs{
		Songs: subSongList(
			c,
			subGenreCond,
			[]any{logger.JoinStrings("%,", subParam(c, "genre"), ",%")},
			"x.parent_name, "+subTrackOrder,
			max(subInt(c, "offset", 0), 0),
			min(max(subInt(c, "count", 10), 1), 500),
		),
	}
	writeSub(c, r)
}

// subGetDirectory browses by folders: an artist's albums or an album's
// songs.
func subGetDirectory(c *gin.Context) {
	r := newSubResp()

	if id, ok := subID(c, "ar"); ok {
		art, albums, ok := subArtistAlbums(c, id)
		if !ok {
			subFail(c, subErrNotFound, "Directory not found")

			return
		}

		r.Directory = &subDirectory{
			ID:       art.ID,
			Name:     art.Name,
			Children: make([]subChild, 0, len(albums)),
		}
		for albumIndex := range albums {
			r.Directory.Children = append(r.Directory.Children, albums[albumIndex].child())
		}

		writeSub(c, r)

		return
	}

	if id, ok := subID(c, "al"); ok {
		albums := subAlbums(c, " AND x.id = ?", []any{id}, "", 0, 1)
		if len(albums) == 0 {
			subFail(c, subErrNotFound, "Directory not found")

			return
		}

		a := albums[0]

		r.Directory = &subDirectory{
			ID:       a.ID,
			Parent:   a.ArtistID,
			Name:     a.Name,
			Children: subSongList(c, " AND x.parent_id = ?", []any{id}, subTrackOrder, 0, 0),
		}

		writeSub(c, r)

		return
	}

	subFail(c, subErrNotFound, "Directory not found")
}

func subSearchAll(c *gin.Context, id3 bool) {
	q := strings.Trim(strings.TrimSpace(subParam(c, "query")), `"*`)
	like := logger.JoinStrings("%", q, "%")

	page := func(count, offset string) (int, int) {
		return max(subInt(c, offset, 0), 0), min(max(subInt(c, count, 20), 0), 500)
	}

	res := &subSearch{
		Artists: make([]subArtist, 0),
		Albums:  make([]subAlbum, 0),
		Songs:   make([]subChild, 0),
	}

	if start, n := page("artistCount", "artistOffset"); n > 0 {
		res.Artists = subArtists(c, " AND x.name LIKE ?", []any{like}, start, n)
	}

	if start, n := page("albumCount", "albumOffset"); n > 0 {
		res.Albums = subAlbums(
			c,
			" AND (x.name LIKE ? OR x.artist LIKE ?)",
			[]any{like, like},
			"x.name COLLATE NOCASE",
			start,
			n,
		)
	}

	if start, n := page("songCount", "songOffset"); n > 0 {
		res.Songs = subSongList(
			c,
			" AND (x.name LIKE ? OR x.loc LIKE ? OR x.artist LIKE ?)",
			[]any{like, like, like},
			"x.parent_name, "+subTrackOrder,
			start,
			n,
		)
	}

	r := newSubResp()
	if id3 {
		r.SearchResult3 = res
	} else {
		r.SearchResult2 = res
	}

	writeSub(c, r)
}

// --- files ------------------------------------------------------------------

func subGetCoverArt(c *gin.Context) {
	id := subParam(c, "id")
	full := subInt(c, "size", 0) == 0 || subInt(c, "size", 0) > 400

	var albumID uint64

	switch {
	case strings.HasPrefix(id, "al"):
		albumID, _ = strconv.ParseUint(id[2:], 10, 64)
	case strings.HasPrefix(id, "tr"):
		n, _ := strconv.ParseUint(id[2:], 10, 64)

		albumID = database.Getdatarow[uint64](
			false,
			"SELECT album_id FROM album_files WHERE id = ?",
			&n,
		)

	case strings.HasPrefix(id, "ar"):
		n, _ := strconv.ParseUint(id[2:], 10, 64)
		if subArtistImage(c, &n, full) {
			return
		}

		cond, args := groupsCond(subGroups(c), "e")

		albumID = database.Getdatarow[uint64](
			false,
			logger.JoinStrings(
				"SELECT e.id FROM albums e INNER JOIN dbalbums d ON d.id = e.dbalbum_id WHERE ",
				"COALESCE(",
				jfAlbumArtist,
				", 0) = ? AND EXISTS (SELECT 1 FROM album_files f WHERE f.album_id = e.id) AND ",
				cond,
				" LIMIT 1",
			),
			append([]any{n}, args...)...)
	}

	k := libKindByType("album")
	if albumID == 0 || !accessOf(c).allowsEntry(k, &albumID) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	dbID := database.Getdatarow[uint64](
		false,
		"SELECT dbalbum_id FROM albums WHERE id = ?",
		&albumID,
	)
	serveCover(c, "album", dbID, full)
}

// subArtistImage sends an artist's own image, if it has one.
func subArtistImage(c *gin.Context, id *uint64, full bool) bool {
	img := database.Getdatarow[string](
		false,
		"SELECT COALESCE(image_url, '') FROM dbartists WHERE id = ?",
		id,
	)
	if !strings.HasPrefix(img, "http") ||
		len(subArtists(c, " AND x.id = ?", []any{*id}, 0, 1)) == 0 {
		return false
	}

	p, err := cachedCover("artist", *id, img, img)
	if err != nil {
		return false
	}

	if !full {
		p = coverThumb(p)
	}

	c.Header("Cache-Control", "public, max-age=604800")
	c.File(p)

	return true
}

// subStream plays a song: the file as it is, or converted to MP3 when the
// app asks for a lower bitrate or another format.
func subStream(c *gin.Context) {
	id, ok := subID(c, "tr")
	if !ok {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	format := subParam(c, "format")
	maxRate := subInt(c, "maxBitRate", 0)

	// Apps rarely report what they play: the stream shows it in Now Playing.
	subNowPlaying(c, id)

	loc := database.Getdatarow[string](false, "SELECT location FROM album_files WHERE id = ?", &id)
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(loc)), ".")

	rate := database.Getdatarow[int](
		false,
		"SELECT COALESCE(bitrate, 0) FROM album_files WHERE id = ?",
		&id,
	)
	if rate == 0 {
		size := database.Getdatarow[int64](
			false,
			"SELECT CASE WHEN runtime_ms > 0 THEN file_size * 8 / runtime_ms ELSE 0 END FROM album_files WHERE id = ?",
			&id,
		)

		rate = int(size)
	}

	if format == "raw" ||
		((format == "" || format == ext) && (maxRate == 0 || (rate > 0 && rate <= maxRate))) {
		serveMediaFile(c, "track", id)

		return
	}

	kbps := maxRate
	if kbps <= 0 || kbps > 320 {
		kbps = 320
	}

	c.Params = gin.Params{
		{Key: "kind", Value: "track"},
		{Key: "id", Value: strconv.FormatUint(id, 10)},
	}
	streamPlayFile(c, strconv.Itoa(kbps))
}

func subDownload(c *gin.Context) {
	id, ok := subID(c, "tr")
	if !ok || !accessOf(c).CanDownload() || fileDisables("track", id, groupDownload) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	serveMediaFile(c, "track", id)
}

// subScrobble records a song played to the end (submission) in the
// account's history and the statistics; "now playing" reports show it in
// Now Playing.
func subScrobble(c *gin.Context) {
	acc := accessOf(c)

	ids := c.QueryArray("id")
	if len(ids) == 0 {
		ids = c.PostFormArray("id")
	}

	submission := subParam(c, "submission") != "false"

	for idIndex := range ids {
		s := ids[idIndex]

		n, err := strconv.ParseUint(strings.TrimPrefix(s, "tr"), 10, 64)
		if err != nil {
			continue
		}

		rows, items := subQuery(c, jfTrack, " AND x.id = ?", []any{n}, "", 0, 1)
		if len(rows) == 0 {
			continue
		}

		song := subSong(&rows[0], &items[0])
		title := logger.JoinStrings(song.Artist, " - ", song.Title)
		dur := fileSeconds(c, "track", &n, rows[0].Location)
		sid := subPlayerSID(c)

		if !submission {
			subNowPlaying(c, n)

			continue
		}

		fid := uint(n)
		h := database.PlayHistory{
			Username: acc.Name,
			Kind:     "track",
			FileID:   fid,
			Title:    title,
			Position: dur,
			Duration: dur,
		}

		if err := database.PlayProgress(&h, true); err == nil {
			session := database.StartPlaySession(
				&acc.Name,
				new("track"),
				&fid,
				&title,
				new("direct"),
				new("original"),
				new(false),
			)
			database.AddPlaySeconds(&session, &dur, new("direct"))
		}

		endNowPlaying(sid, "track", strconv.FormatUint(n, 10))
	}

	writeSub(c, newSubResp())
}

// subPlayerSID is the Now Playing entry of an account's app (the c
// parameter names the app): its next song replaces the last one.
func subPlayerSID(c *gin.Context) string {
	app := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}

		return r
	}, subParam(c, "c"))

	return logger.JoinStrings(
		"subsonic:",
		strings.ToLower(accessOf(c).Name),
		":",
		apiexternal_v2.TruncateRunes(app, 40),
	)
}

// subNowPlaying shows a song an app streams or announces in Now Playing;
// more requests for the same song (ranges, the scrobble) keep its start.
func subNowPlaying(c *gin.Context, trackID uint64) {
	acc := accessOf(c)
	if acc.Name == "" {
		return
	}

	rows, items := subQuery(c, jfTrack, " AND x.id = ?", []any{trackID}, "", 0, 1)
	if len(rows) == 0 {
		return
	}

	song := subSong(&rows[0], &items[0])
	sid, id := subPlayerSID(c), strconv.FormatUint(trackID, 10)

	state := "start"
	if kind, cur := nowPlayingFile(sid); kind == "track" && cur == id {
		state = "play"
	}

	client := subParam(c, "c")
	if client == "" {
		client = c.ClientIP()
	}

	_, _ = recordPlayProgress(&acc.Name, playReport{
		SID:     sid,
		Kind:    "track",
		FileID:  trackID,
		State:   state,
		Dur:     fileSeconds(c, "track", new(trackID), rows[0].Location),
		Title:   logger.JoinStrings(song.Artist, " - ", song.Title),
		Mode:    "direct",
		Quality: "original",
		Client:  client,
		Passive: true,
	})
}

// --- favorites and playlists ------------------------------------------------

// subParams are all values of a parameter (query and form).
func subParams(c *gin.Context, name string) []string {
	if v := c.QueryArray(name); len(v) > 0 {
		return v
	}

	return c.PostFormArray(name)
}

// subTrackItem is the playlist item of a song ID.
func subTrackItem(id string) (database.PlaylistItem, bool) {
	n, err := strconv.ParseUint(strings.TrimPrefix(id, "tr"), 10, 64)
	if err != nil {
		return database.PlaylistItem{}, false
	}

	album := database.Getdatarow[uint](false, "SELECT album_id FROM album_files WHERE id = ?", &n)

	return database.PlaylistItem{Kind: "track", EntryID: album, ItemID: uint(n)}, album != 0
}

// subStar stars (adds to the favorites) songs and albums, or unstars them.
// Artists can't be favorites.
func subStar(c *gin.Context, on bool) {
	acc := accessOf(c)

	ids := append(subParams(c, "id"), subParams(c, "albumId")...)
	for idIndex := range ids {
		id := ids[idIndex]
		if n, ok := strings.CutPrefix(id, "al"); ok {
			if e, err := strconv.ParseUint(n, 10, 64); err == nil {
				_ = setFavorite(acc, new(string("album")), uint(e), 0, on)
			}

			continue
		}

		if it, ok := subTrackItem(id); ok {
			_ = setFavorite(acc, new(string("track")), it.EntryID, it.ItemID, on)
		}
	}

	writeSub(c, newSubResp())
}

func subGetStarred(c *gin.Context, id3 bool) {
	user := accName(accessOf(c))
	res := &subSearch{Artists: make([]subArtist, 0)}

	cond, args := favoriteCond(user, "album", "x.id")

	res.Albums = subAlbums(
		c,
		logger.JoinStrings(" AND ", cond),
		args,
		"x.name COLLATE NOCASE",
		0,
		0,
	)

	cond, args = favoriteCond(user, "track", "x.id")
	res.Songs = subSongList(
		c,
		logger.JoinStrings(" AND ", cond),
		args,
		"x.parent_name, "+subTrackOrder,
		0,
		0,
	)

	r := newSubResp()
	if id3 {
		r.Starred2 = res
	} else {
		r.Starred = res
	}

	writeSub(c, r)
}

// subPlaylistSongs returns the songs a playlist plays, in its order, with
// the playlist item of each.
func subPlaylistSongs(c *gin.Context, id uint) ([]subChild, []uint, int) {
	files := playlistFiles(accessOf(c), id, libPlayAllMax)

	var ids []any

	for fileIndex := range files {
		f := files[fileIndex]
		if f.Kind == "track" {
			ids = append(ids, f.ID)
		}
	}

	if len(ids) == 0 {
		return nil, nil, len(files)
	}

	rows, items := subQuery(
		c,
		jfTrack,
		logger.JoinStrings(" AND x.id IN (?", strings.Repeat(", ?", len(ids)-1), ")"),
		ids,
		"",
		0,
		0,
	)

	byID := make(map[uint64]subChild)
	for rowIndex := range rows {
		byID[rows[rowIndex].ID] = subSong(&rows[rowIndex], &items[rowIndex])
	}

	var (
		songs []subChild
		from  []uint
	)

	for fileIndex2 := range files {
		f := files[fileIndex2]
		if s, ok := byID[uint64(f.ID)]; ok && f.Kind == "track" {
			songs = append(songs, s)
			from = append(from, f.Item)
		}
	}

	return songs, from, len(files)
}

// subPlaylistOf describes a playlist; ok is false for a playlist with
// other media only (music apps show music).
func subPlaylistOf(c *gin.Context, p *database.Playlist, entries bool) (subPlaylist, bool) {
	songs, _, files := subPlaylistSongs(c, p.ID)

	out := subPlaylist{
		ID: strconv.FormatUint(
			uint64(p.ID),
			10,
		),
		Name:      p.Name,
		Owner:     p.Username,
		Public:    p.Shared,
		SongCount: len(songs),
		Created:   subTime(p.Updated),
		Changed:   subTime(p.Updated),
	}

	for songIndex := range songs {
		s := songs[songIndex]

		out.Duration += s.Duration
	}

	if len(songs) > 0 {
		out.CoverArt = songs[0].CoverArt
	}

	if entries {
		out.Entries = songs
		if out.Entries == nil {
			out.Entries = make([]subChild, 0)
		}
	}

	return out, len(songs) > 0 || files == 0
}

func subGetPlaylists(c *gin.Context) {
	r := newSubResp()

	r.Playlists = &subPlaylists{Playlists: make([]subPlaylist, 0)}

	items := database.GetPlaylists(new(accName(accessOf(c))))
	for itemIndex := range items {
		p := items[itemIndex]
		if pl, ok := subPlaylistOf(c, &p, false); ok {
			r.Playlists.Playlists = append(r.Playlists.Playlists, pl)
		}
	}

	values := savedViews(accessOf(c))
	for valueIndex := range values {
		v := values[valueIndex]
		if pl, ok := subSmartPlaylist(c, &v, false); ok {
			r.Playlists.Playlists = append(r.Playlists.Playlists, pl)
		}
	}

	mixes := djPlaylists(accessOf(c), requestLanguage(c))
	djMixAll(accessOf(c), mixes)

	for mixIndex := range mixes {
		r.Playlists.Playlists = append(r.Playlists.Playlists, subDJPlaylist(c, &mixes[mixIndex], false))
	}

	writeSub(c, r)
}

// subSmartPlaylist describes a saved view of music as a playlist (ID
// "sv" + its ID) of the songs of the albums it finds; false for other
// views.
func subSmartPlaylist(c *gin.Context, v *savedView, entries bool) (subPlaylist, bool) {
	acc := accessOf(c)

	albums, ok := smartAlbums(acc, requestLanguage(c), v)
	if !ok {
		return subPlaylist{}, false
	}

	out := subPlaylist{
		ID:     logger.JoinStrings("sv", strconv.FormatUint(smartID(v), 10)),
		Name:   v.Name,
		Owner:  v.Owner,
		Public: v.Shared,
	}

	var seconds float64

	out.SongCount, seconds = smartTotals(albums)
	out.Duration = int(seconds)

	if len(albums) > 0 {
		out.CoverArt = subAlbumID(albums[0].ID)
	}

	if entries {
		out.Entries = subEntries(c, smartSongs(acc, albums))
	}

	subMadeNow(c, &out)

	return out, true
}

// subMadeNow fills in the owner and dates of a playlist whose songs are
// looked up now: apps that keep a copy of unchanged ones load it again.
func subMadeNow(c *gin.Context, p *subPlaylist) {
	if p.Owner == "" {
		p.Owner = accName(accessOf(c))
	}

	p.Created = time.Now().UTC().Format(time.RFC3339)
	p.Changed = p.Created
}

// subEntries are the songs of track rows.
func subEntries(c *gin.Context, rows []jfRow) []subChild {
	items := jfItems(jfKinds[jfTrack], rows, "", requestLanguage(c))
	out := make([]subChild, 0, len(rows))

	for rowIndex := range rows {
		out = append(out, subSong(&rows[rowIndex], &items[rowIndex]))
	}

	return out
}

// subDJPlaylist describes a DJ playlist (ID "dj" + its ID).
func subDJPlaylist(c *gin.Context, p *djPlaylist, entries bool) subPlaylist {
	acc := accessOf(c)
	rows := djTracks(acc, djMix(acc, p.List, p.Style))

	out := subPlaylist{
		ID:        logger.JoinStrings("dj", strconv.FormatUint(p.ID, 10)),
		Name:      p.Name,
		Owner:     p.List.Owner,
		Public:    p.List.Shared,
		SongCount: len(rows),
	}

	var seconds float64
	for rowIndex := range rows {
		seconds += rows[rowIndex].Runtime
	}

	out.Duration = int(seconds)

	if len(rows) > 0 {
		out.CoverArt = subAlbumID(rows[0].ParentID)
	}

	if entries {
		out.Entries = subEntries(c, rows)
	}

	subMadeNow(c, &out)

	return out
}

// subSimilarSongs returns songs that sound like a song, an album's or an
// artist's (one of theirs): getSimilarSongs(2).
func subSimilarSongs(c *gin.Context) []subChild {
	acc := accessOf(c)
	track := uint64(0)

	if n, ok := subID(c, "tr"); ok {
		track = n
	} else if n, ok := subID(c, "al"); ok {
		track = djTrackOf(acc, jfAlbum, n)
	} else if n, ok := subID(c, "ar"); ok {
		track = djTrackOf(acc, jfArtist, n)
	}

	if track == 0 {
		return nil
	}

	return subEntries(c, djTracks(acc, djSimilar(c, uint(track), subInt(c, "count", 50))))
}

// subPlaylistParam is the playlist a parameter names that the account may
// see.
func subPlaylistParam(c *gin.Context, name string) (*database.Playlist, bool) {
	n, err := strconv.ParseUint(subParam(c, name), 10, 64)
	if err != nil {
		return nil, false
	}

	id := uint(n)

	p, err := database.GetPlaylist(new(accName(accessOf(c))), &id)

	return p, err == nil && p.ID != 0
}

func subGetPlaylist(c *gin.Context) {
	if n, ok := subID(c, "dj"); ok {
		p, ok := djPlaylistByID(accessOf(c), requestLanguage(c), n)
		if !ok {
			subFail(c, subErrNotFound, "Playlist not found")

			return
		}

		r := newSubResp()

		r.Playlist = new(subDJPlaylist(c, p, true))
		writeSub(c, r)

		return
	}

	if n, ok := subID(c, "sv"); ok {
		if v, ok := smartView(accessOf(c), n); ok {
			if pl, ok := subSmartPlaylist(c, v, true); ok {
				r := newSubResp()

				r.Playlist = &pl
				writeSub(c, r)

				return
			}
		}

		subFail(c, subErrNotFound, "Playlist not found")

		return
	}

	p, ok := subPlaylistParam(c, "id")
	if !ok {
		subFail(c, subErrNotFound, "Playlist not found")

		return
	}

	pl, _ := subPlaylistOf(c, p, true)

	r := newSubResp()

	r.Playlist = &pl
	writeSub(c, r)
}

// subAddSongs appends songs to one of the account's playlists.
func subAddSongs(c *gin.Context, id uint, songIDs []string) error {
	var in []database.PlaylistItem

	for songIDIndex := range songIDs {
		s := songIDs[songIDIndex]
		if it, ok := subTrackItem(s); ok {
			in = append(in, it)
		}
	}

	acc := accessOf(c)
	_, err := database.AddPlaylistItems(new(accName(acc)), new(id), playlistItemsFor(acc, in))

	return err
}

// subCreatePlaylist makes a playlist of songs, or with playlistId replaces
// the songs of one.
func subCreatePlaylist(c *gin.Context) {
	user := accName(accessOf(c))

	p := &database.Playlist{Username: user, Name: subParam(c, "name")}

	if old, ok := subPlaylistParam(c, "playlistId"); ok {
		p = old
		if old.Username != user {
			subFail(c, 50, "Not your playlist")

			return
		}

		its := database.GetPlaylistItems(&p.ID)
		for itIndex := range its {
			it := its[itIndex]

			_ = database.RemovePlaylistItem(&user, &p.ID, &it.ID)
		}
	} else if err := database.SavePlaylist(p); err != nil {
		subFail(c, subErrGeneric, err.Error())

		return
	}

	if err := subAddSongs(c, p.ID, subParams(c, "songId")); err != nil {
		subFail(c, subErrGeneric, err.Error())

		return
	}

	pl, _ := subPlaylistOf(c, p, true)

	r := newSubResp()

	r.Playlist = &pl
	writeSub(c, r)
}

// subUpdatePlaylist renames, shares, adds songs to and removes entries
// from one of the account's playlists. An entry is removed only when its
// playlist item is that one song (not a whole album).
func subUpdatePlaylist(c *gin.Context) {
	user := accName(accessOf(c))

	p, ok := subPlaylistParam(c, "playlistId")
	if !ok || p.Username != user {
		subFail(c, subErrNotFound, "Playlist not found")

		return
	}

	if name, public := subParam(c, "name"), subParam(c, "public"); name != "" || public != "" {
		if name != "" {
			p.Name = name
		}

		if public != "" {
			p.Shared = public == "true"
		}

		if err := database.SavePlaylist(p); err != nil {
			subFail(c, subErrGeneric, err.Error())

			return
		}
	}

	if remove := subParams(c, "songIndexToRemove"); len(remove) > 0 {
		_, from, _ := subPlaylistSongs(c, p.ID)
		kinds := make(map[uint]string)

		its := database.GetPlaylistItems(&p.ID)
		for itIndex := range its {
			it := its[itIndex]

			kinds[it.ID] = it.Kind
		}

		for removeIndex := range remove {
			s := remove[removeIndex]
			if i, err := strconv.Atoi(
				s,
			); err == nil && i >= 0 && i < len(from) &&
				kinds[from[i]] == "track" {
				_ = database.RemovePlaylistItem(&user, &p.ID, &from[i])
			}
		}
	}

	if err := subAddSongs(c, p.ID, subParams(c, "songIdToAdd")); err != nil {
		subFail(c, subErrGeneric, err.Error())

		return
	}

	writeSub(c, newSubResp())
}

func subDeletePlaylist(c *gin.Context) {
	p, ok := subPlaylistParam(c, "id")
	if !ok || database.DeletePlaylist(new(accName(accessOf(c))), &p.ID) != nil {
		subFail(c, subErrNotFound, "Playlist not found")

		return
	}

	writeSub(c, newSubResp())
}
