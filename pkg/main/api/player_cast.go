package api

import (
	"crypto/hmac"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// Chromecast: the player in the browser starts a Cast session (Google's
// Cast SDK with the Default Media Receiver) and hands the device a URL of
// the file. The device has no login, so those URLs carry a token signed for
// one account and one file (/cast/<token>/<kind>/<id>/...). Files the
// device plays as they are go direct (range requests, so it seeks itself);
// everything else is the player's converted stream, restarted at the wanted
// position like in the browser. Not HLS: the conversion's growing EVENT
// playlist looks live to the receiver, which would start at its end.

// castTokenTTL is how long a cast URL works: long enough for a long movie
// paused for a while.
const castTokenTTL = 12 * time.Hour

// castCheckedTTL is how long a checked token is trusted without asking the
// database again (every HLS segment is a request).
const castCheckedTTL = time.Minute

type castChecked struct {
	acc   *userAccess
	until time.Time
}

var castTokens sync.Map // token|kind|id -> castChecked

// newCastToken returns "base64(user).expiryUnix.hexMAC" for one file of an
// account, signed with the account's remember-me key (a new password ends
// it); "" for an unknown account.
func newCastToken(user, kind, id string, expires time.Time) string {
	key, ok := rememberKeyFor(user)
	if !ok {
		return ""
	}

	u := base64.RawURLEncoding.EncodeToString([]byte(user))
	exp := strconv.FormatInt(expires.Unix(), 10)

	return logger.JoinStrings(
		u,
		".",
		exp,
		".",
		hex.EncodeToString(rememberMAC(key, "cast", u, kind, id, exp)),
	)
}

// castTokenAccess is the account of a token valid for the file kind/id at
// now; nil otherwise.
func castTokenAccess(token, kind, id string, now time.Time) *userAccess {
	cacheKey := logger.JoinStrings(token, "|", kind, "|", id)
	if v, ok := castTokens.Load(cacheKey); ok {
		if e, ok := v.(castChecked); ok && now.Before(e.until) {
			return e.acc
		}

		castTokens.Delete(cacheKey)
	}

	u, rest, ok := strings.Cut(token, ".")
	if !ok {
		return nil
	}

	exp, mac, ok := strings.Cut(rest, ".")
	if !ok {
		return nil
	}

	unix, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || !now.Before(time.Unix(unix, 0)) {
		return nil
	}

	userBytes, err := base64.RawURLEncoding.DecodeString(u)
	if err != nil {
		return nil
	}

	user := string(userBytes)

	key, ok := rememberKeyFor(user)
	if !ok {
		return nil
	}

	got, err := hex.DecodeString(mac)
	if err != nil || !hmac.Equal(got, rememberMAC(key, "cast", u, kind, id, exp)) {
		return nil
	}

	acc := castAccountAccess(user)
	if acc == nil {
		return nil
	}

	until := now.Add(castCheckedTTL)
	if expiry := time.Unix(unix, 0); expiry.Before(until) {
		until = expiry
	}

	castTokens.Store(cacheKey, castChecked{acc: acc, until: until})

	return acc
}

// castAccountAccess is the access of an account by name.
func castAccountAccess(user string) *userAccess {
	if user == DefaultUsername {
		return adminAccess
	}

	name := user

	u, err := database.GetUserByName(&name)
	if err != nil || u.ID == 0 {
		return nil
	}

	return accessOfUser(u)
}

// castAuth checks the token of a cast URL for the route's :kind/:id and
// makes its account the request's. The receiver runs on Google's origin
// and reads subtitles with XHR: CORS is open (the token is
// the login).
func castAuth(c *gin.Context) bool {
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Allow-Headers", "Content-Type, Range")
	c.Header("Access-Control-Expose-Headers", "Content-Length, Content-Range")

	acc := castTokenAccess(c.Param("token"), c.Param("kind"), c.Param("id"), time.Now())
	if acc == nil {
		c.AbortWithStatus(http.StatusNotFound)

		return false
	}

	setClientSession(c, acc)

	return true
}

// HandleCastOptions answers the receiver's CORS preflight.
func HandleCastOptions(c *gin.Context) {
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
	c.Header("Access-Control-Allow-Headers", "Content-Type, Range")
	c.Status(http.StatusNoContent)
}

// HandleCastStream is the player's stream for the device
// (/cast/:token/:kind/:id/stream).
func HandleCastStream(c *gin.Context) {
	if castAuth(c) {
		HandlePlayerStream(c)
	}
}

// HandleCastHLS serves the files of the file's HLS conversion to an Apple
// TV (/cast/:token/:kind/:id/hls/:sid/:file); the player in the
// browser stops it over its own route.
func HandleCastHLS(c *gin.Context) {
	if !castAuth(c) {
		return
	}

	v, ok := hlsSessions.Load(c.Param("sid"))
	if !ok || v.(*hlsSession).kind != c.Param("kind") || v.(*hlsSession).id != c.Param("id") ||
		c.Param("file") == "stop" {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	HandlePlayerHLSFile(c)
}

// HandleCastSub is a text subtitle as WebVTT, its times shifted by -shift
// seconds for a stream that starts there
// (/cast/:token/:kind/:id/sub/:sid?shift=).
func HandleCastSub(c *gin.Context) {
	if !castAuth(c) {
		return
	}

	cues, status, msg := playerSubCues(c)
	if status != http.StatusOK {
		c.String(status, msg)

		return
	}

	shift, _ := strconv.ParseFloat(c.Query("shift"), 64)

	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "text/vtt; charset=utf-8", []byte(webVTT(cues, shift)))
}

// HandleCastCover is an entry's cover for the device
// (/castcover/:token/:kind/:id/:type/:cid): the token names the file
// being cast, the account's access decides the cover.
func HandleCastCover(c *gin.Context) {
	if !castAuth(c) {
		return
	}

	c.Params = gin.Params{{Key: "type", Value: c.Param("type")}, {Key: "id", Value: c.Param("cid")}}
	HandleLibraryCover(c)
}

// webVTT writes cues (seconds of the file) as WebVTT for a stream that
// starts at shift; cues that ended before it are left out.
func webVTT(cues []playCue, shift float64) string {
	var b strings.Builder

	b.WriteString("WEBVTT\n\n")

	for cueIndex := range cues {
		cue := cues[cueIndex]
		start, end := cue.Start-shift, cue.End-shift

		if end <= 0 {
			continue
		}

		b.WriteString(vttTime(max(start, 0)))
		b.WriteString(" --> ")
		b.WriteString(vttTime(end))
		b.WriteString("\n")
		// A blank line would end the cue.
		b.WriteString(
			strings.ReplaceAll(
				strings.ReplaceAll(strings.TrimSpace(cue.Text), "\r", ""),
				"\n\n",
				"\n",
			),
		)
		b.WriteString("\n\n")
	}

	return b.String()
}

// vttTime is hh:mm:ss.mmm.
func vttTime(t float64) string {
	ms := int64(t*1000 + 0.5)
	h, ms := ms/3600000, ms%3600000
	m, ms := ms/60000, ms%60000
	s, ms := ms/1000, ms%1000

	pad := func(n int64, w int) string {
		v := strconv.FormatInt(n, 10)
		for len(v) < w {
			v = logger.JoinStrings("0", v)
		}

		return v
	}

	return logger.JoinStrings(pad(h, 2), ":", pad(m, 2), ":", pad(s, 2), ".", pad(ms, 3))
}

// castVideoCodecs and castAudioCodecs are what every Chromecast decodes
// (the first models: H.264 up to 1080p, no HDR); other video is converted.
var (
	castVideoCodecs = map[string]bool{"h264": true, "vp8": true}
	castAudioCodecs = map[string]bool{
		"aac":    true,
		"mp3":    true,
		"opus":   true,
		"vorbis": true,
		"flac":   true,
	}
)

// castDirect reports whether a Chromecast plays the file as it is.
func castDirect(path string, pk playKind, p playProbe) bool {
	if playMode(path, pk, p) != "direct" {
		return false
	}

	if pk.Audio || p.VCodec == "" {
		return p.ACodec == "" || castAudioCodecs[p.ACodec]
	}

	return castVideoCodecs[p.VCodec] && (p.ACodec == "" || castAudioCodecs[p.ACodec]) &&
		p.Height <= 1080 && !p.HDR && !p.Interlaced
}

// airplayDirect reports whether an Apple TV plays the file as it is: MP4
// with H.264 (HEVC isn't played by every browser, so the server converts it
// anyway), audio that Apple's players decode.
func airplayDirect(path string, pk playKind, p playProbe) bool {
	if playMode(path, pk, p) != "direct" {
		return false
	}

	ext := strings.ToLower(filepath.Ext(path))

	if pk.Audio || p.VCodec == "" {
		return ext != ".ogg" && ext != ".oga" && ext != ".opus" && ext != ".webm"
	}

	return (ext == ".mp4" || ext == ".m4v") && p.VCodec == "h264" &&
		(p.ACodec == "" || p.ACodec == "aac" || p.ACodec == "mp3")
}

// castQuality is the quality a converted video is cast with: the original
// above 1080p becomes the largest video profile up to 1080p, which every
// Chromecast decodes.
func castQuality(p playProbe, quality string, video bool) string {
	if !video || quality != "original" || p.Height <= 1080 {
		return quality
	}

	best, bestHeight := quality, 0

	vps := videoProfiles()
	for vpIndex := range vps {
		vp := vps[vpIndex]
		if vp.Height <= 1080 && vp.Height > bestHeight {
			best, bestHeight = vp.Name, vp.Height
		}
	}

	return best
}

// castContentType is the MIME type of a file the device plays as it is.
func castContentType(path string, video bool) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".webm":
		if video {
			return "video/webm"
		}

		return "audio/webm"

	case ".mp3":
		return "audio/mpeg"
	case ".flac":
		return "audio/flac"
	case ".ogg", ".oga", ".opus":
		return "audio/ogg"
	case ".wav":
		return "audio/wav"
	case ".m4a", ".m4b", ".aac":
		return "audio/mp4"
	}

	return "video/mp4"
}

// HandlePlayerCast prepares a file for a Chromecast, or with target=airplay
// for an Apple TV (/library/play/:kind/:id/cast?q=&start=&a=&burn=&sub=&pid=&target=&prev=): the
// URL the device loads (relative to base, empty: the page's address), its
// type, where in the file it starts, the subtitle as WebVTT and the cover
// prefix. pid names the cast's stream: its next one replaces it. AirPlay
// gets converted video as HLS (session), prev stops the one before.
func HandlePlayerCast(c *gin.Context) {
	path, pk, ok := playFileFor(c)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": t("file not found")})

		return
	}

	kind, id, acc := c.Param("kind"), c.Param("id"), accessOf(c)

	if streamBlocked(acc.Name, kind, id) {
		c.JSON(http.StatusGone, gin.H{"error": t("stopped by an admin")})

		return
	}

	p, err := probeMedia(c.Request.Context(), path)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": t("the file can't be read")})

		return
	}

	sel, err := selFromQuery(c, p)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	token := newCastToken(acc.Name, kind, id, time.Now().Add(castTokenTTL))
	if token == "" {
		c.JSON(http.StatusForbidden, gin.H{"error": t("unknown account")})

		return
	}

	base := logger.JoinStrings("/cast/", token, "/", kind, "/", id)
	quality := c.DefaultQuery("q", "original")
	start, _ := strconv.ParseFloat(c.Query("start"), 64)
	video := !pk.Audio && p.VCodec != ""

	out := gin.H{
		"base":  strings.TrimRight(config.GetSettingsGeneral().CastURL, "/"),
		"cover": logger.JoinStrings("/castcover/", token, "/", kind, "/", id, "/"),
	}

	airplay := c.Query("target") == "airplay"

	if airplay {
		if prev := c.Query("prev"); prev != "" && hlsOwnedBy(c, prev) {
			hlsStop(prev)
		}
	}

	switch {
	case quality == "original" && sel.isDefault() && (airplay && airplayDirect(path, pk, p) || !airplay && castDirect(path, pk, p)):
		out["url"], out["type"], out["start"], out["direct"] = logger.JoinStrings(
			base,
			"/stream?q=original",
		), castContentType(
			path,
			video,
		), 0.0, true

	case airplay && video:
		// Apple TVs play HLS natively; they start a growing (EVENT)
		// playlist at its beginning.
		sid, shown, status, err := startHLS(
			c.Request.Context(),
			acc.Name,
			kind,
			id,
			path,
			pk,
			p,
			quality,
			start,
			sel,
			0,
		)
		if err != nil {
			c.JSON(status, gin.H{"error": err.Error()})

			return
		}

		out["url"], out["type"], out["start"], out["session"] = logger.JoinStrings(
			base,
			"/hls/",
			sid,
			"/index.m3u8",
		), "application/x-mpegURL", shown, sid

	default:
		// The converted stream starts at the keyframe before start; the
		// device can't read X-Stream-Start, so it is worked out here.
		quality = castQuality(p, quality, video)

		shown, _ := streamStart(c.Request.Context(), path, pk, p, quality, sel, start)

		q := url.Values{
			"q":       {quality},
			"start":   {strconv.FormatFloat(start, 'f', 3, 64)},
			"pid":     {c.Query("pid")},
			"convert": {"1"},
		}
		items := []string{"a", "burn", "burnsub", "karaoke"}

		for itemIndex := range items {
			k := items[itemIndex]
			if v := c.Query(k); v != "" {
				q.Set(k, v)
			}
		}

		typ := "video/mp4"
		if !video {
			typ = "audio/mpeg"
			if flacStream(true, p, quality, sel) {
				typ = "audio/flac"
			}
		}

		// Karaoke music on a Chromecast: a video with the lyrics, for the TV.
		if !video && !airplay && pk.Audio && c.Query("karaoke") == "1" {
			q.Set("kvideo", "1")

			typ = "video/mp4"

			// The picture draws the lyrics from the cache: loaded first.
			loadKaraokeLyrics(
				c.Request.Context(),
				path,
				playMetaOf(kind, &id, path, requestLanguage(c), p),
				p.Duration,
			)
		}

		out["url"], out["type"], out["start"] = logger.JoinStrings(
			base,
			"/stream?",
			q.Encode(),
		), typ, shown
	}

	if sub := c.Query("sub"); sub != "" && video {
		out["sub"] = logger.JoinStrings(base, "/sub/", url.PathEscape(
			sub,
		), "?shift=", strconv.FormatFloat(
			out["start"].(float64),
			'f',
			3,
			64,
		))
	}

	c.JSON(http.StatusOK, out)
}
