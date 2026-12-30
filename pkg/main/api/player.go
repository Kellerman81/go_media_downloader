package api

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	mrand "math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
	"github.com/gin-gonic/gin"
)

// The Library player streams a file by its files-table ID (never a path):
//   - direct: the browser can play the file as it is (HTTP range requests);
//   - remux: H.264 video in another container is copied into fragmented MP4
//     with AAC audio, cheap enough for any machine;
//   - transcode: ffmpeg encodes to the chosen quality (player_video_profiles,
//     player_audio_bitrates), at most player_max_transcodes at a time.
// Remuxed and transcoded streams can't be seeked by the browser; the player
// restarts them at the wanted position (start=seconds).

// playKind is a files table the player streams from.
type playKind struct {
	Table string
	Audio bool
}

var playKinds = map[string]playKind{
	"movie":     {"movie_files", false},
	"episode":   {"serie_episode_files", false},
	"track":     {"album_files", true},
	"audiobook": {"audiobook_files", true},
	// Videos of picture folders, played in the photo viewer.
	"picture": {"pictures", false},
}

var (
	directVideoExts = map[string]bool{".mp4": true, ".m4v": true, ".webm": true}
	directAudioExts = map[string]bool{
		".mp3": true, ".m4a": true, ".m4b": true, ".aac": true, ".flac": true,
		".ogg": true, ".oga": true, ".opus": true, ".wav": true,
	}
	browserVideoCodecs = map[string]bool{"h264": true, "vp8": true, "vp9": true, "av1": true}
	browserAudioCodecs = map[string]bool{
		"aac":    true,
		"mp3":    true,
		"opus":   true,
		"vorbis": true,
		"flac":   true,
	}
)

// losslessAudio reports whether an audio codec is lossless: such files the
// browser can't play are converted to FLAC for "original", not to MP3.
func losslessAudio(codec string) bool {
	switch codec {
	case "flac", "alac", "ape", "wavpack", "tta", "mlp", "truehd":
		return true
	}

	return strings.HasPrefix(codec, "pcm_") || strings.HasPrefix(codec, "dsd_")
}

// flacStream reports whether the audio stream of an audio file is lossless
// FLAC (else MP3).
func flacStream(audioOnly bool, p playProbe, quality string, sel playSel) bool {
	return audioOnly && quality == "original" && !sel.KaraokeVideo && losslessAudio(p.ACodec)
}

// playFile returns the location of a file of a play kind.
func playFile(kind, id string) (string, playKind, bool) {
	pk, ok := playKinds[kind]
	if !ok {
		return "", pk, false
	}

	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return "", pk, false
	}

	loc := database.Getdatarow[string](false, logger.JoinStrings(
		"SELECT location FROM ",
		pk.Table,
		" WHERE id = ?",
	), &n)
	if loc == "" {
		return "", pk, false
	}

	return loc, pk, true
}

// playProbe is what the player needs to know about a file.
type playProbe struct {
	Duration float64 `json:"duration"`
	VCodec   string  `json:"vcodec"`
	ACodec   string  `json:"acodec"`
	Height   int     `json:"height"`
	Width    int     `json:"width"`
	Kbps     int     `json:"kbps"` // overall bitrate of the file
	// HDR: PQ (HDR10, smpte2084) or HLG (arib-std-b67) transfer, its name in
	// Transfer; Interlaced: fields, not frames.
	HDR        bool   `json:"hdr"`
	Transfer   string `json:"-"`
	Interlaced bool   `json:"interlaced"`
	// AudioTracks and SubTracks of videos, in stream order.
	AudioTracks []playTrack `json:"-"`
	SubTracks   []playTrack `json:"-"`
	// Tags are the file's own tags (title, artist, album, ...), keys in lower case.
	Tags map[string]string `json:"-"`
}

type probeCacheEntry struct {
	modTime time.Time
	probe   playProbe
}

var probeCache sync.Map // path -> probeCacheEntry

// playerThrottleRate is the read speed after the throttle's head start
// (player_throttle_seconds), in multiples of playback speed.
const playerThrottleRate = "1.5"

// probeMedia reads duration and codecs of a file with ffprobe (cached by
// path and modification time).
func probeMedia(ctx context.Context, path string) (playProbe, error) {
	st, err := os.Stat(path)
	if err != nil {
		return playProbe{}, err
	}

	if e, ok := probeCache.Load(path); ok && e.(probeCacheEntry).modTime.Equal(st.ModTime()) {
		return e.(probeCacheEntry).probe, nil
	}

	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, config.FfprobeExecutable(), "-v", "error", "-print_format", "json",
		"-show_format", "-show_streams", path).
		Output()
	if err != nil {
		// ffprobe says why on stderr ("<path>: Invalid data found when
		// processing input"); the path is left out, the caller has it.
		if ee, ok := errors.AsType[*exec.ExitError](err); ok {
			if msg := strings.TrimSpace(
				strings.TrimPrefix(
					strings.TrimSpace(string(ee.Stderr)),
					logger.JoinStrings(path, ":"),
				),
			); msg != "" {
				return playProbe{}, fmt.Errorf("ffprobe: %s (%w)", msg, err)
			}
		}

		return playProbe{}, fmt.Errorf("ffprobe: %w", err)
	}

	type rawFormat struct {
		Duration string            `json:"duration"`
		BitRate  string            `json:"bit_rate"`
		Tags     map[string]string `json:"tags"`
	}

	type rawStreamsDisposition struct {
		AttachedPic int `json:"attached_pic"`
		Default     int `json:"default"`
		Forced      int `json:"forced"`
	}

	type rawStreamsTags struct {
		Language string `json:"language"`
		Title    string `json:"title"`
		Rotate   string `json:"rotate"` // older muxers
	}

	type rawSideData struct {
		Rotation float64 `json:"rotation"` // display matrix
	}

	type rawStreams struct {
		CodecType     string                `json:"codec_type"`
		CodecName     string                `json:"codec_name"`
		Height        int                   `json:"height"`
		Width         int                   `json:"width"`
		ColorTransfer string                `json:"color_transfer"`
		FieldOrder    string                `json:"field_order"`
		Channels      int                   `json:"channels"`
		Disposition   rawStreamsDisposition `json:"disposition"`
		Tags          rawStreamsTags        `json:"tags"`
		SideData      []rawSideData         `json:"side_data_list"`
	}

	var raw struct {
		Format  rawFormat    `json:"format"`
		Streams []rawStreams `json:"streams"`
	}

	if err := json.Unmarshal(out, &raw); err != nil {
		return playProbe{}, err
	}

	var p playProbe

	// Vorbis/FLAC tags come in upper case (TITLE), others in lower case.
	p.Tags = make(map[string]string, len(raw.Format.Tags))
	for tagKey, v := range raw.Format.Tags {
		if v = strings.TrimSpace(v); v != "" {
			p.Tags[strings.ToLower(tagKey)] = v
		}
	}

	p.Duration, _ = strconv.ParseFloat(raw.Format.Duration, 64)
	if bps, err := strconv.Atoi(raw.Format.BitRate); err == nil {
		p.Kbps = bps / 1000
	}

	items := raw.Streams
	for itemIndex := range items {
		s := items[itemIndex]
		switch {
		case s.CodecType == "video" && s.Disposition.AttachedPic == 0 && p.VCodec == "":
			p.VCodec, p.Height, p.Width = s.CodecName, s.Height, s.Width

			// Phone videos stored sideways with a rotation: ffmpeg turns the
			// frames upright, so the picture is as wide as the stored one is
			// high (quality class, scaling).
			rot, _ := strconv.ParseFloat(s.Tags.Rotate, 64)
			sds := s.SideData

			for sdIndex := range sds {
				sd := sds[sdIndex]
				if sd.Rotation != 0 {
					rot = sd.Rotation
				}
			}

			if r := int(math.Abs(rot)) % 180; r == 90 {
				p.Width, p.Height = p.Height, p.Width
			}

			p.HDR = s.ColorTransfer == "smpte2084" || s.ColorTransfer == "arib-std-b67"
			p.Transfer = s.ColorTransfer
			p.Interlaced = slices.Contains([]string{"tt", "bb", "tb", "bt"}, s.FieldOrder)

		case s.CodecType == "audio" && p.ACodec == "":
			p.ACodec = s.CodecName
		}

		t := playTrack{
			Lang: langCode(
				s.Tags.Language,
			),
			Title:    strings.TrimSpace(s.Tags.Title),
			Codec:    s.CodecName,
			Channels: s.Channels,
			Default:  s.Disposition.Default == 1,
			Forced:   s.Disposition.Forced == 1,
		}

		switch s.CodecType {
		case "audio":
			t.Index = len(p.AudioTracks)
			p.AudioTracks = append(p.AudioTracks, t)

		case "subtitle":
			t.Index = len(p.SubTracks)
			p.SubTracks = append(p.SubTracks, t)
		}
	}

	probeCache.Store(path, probeCacheEntry{modTime: st.ModTime(), probe: p})

	return p, nil
}

// playMeta is what the player shows of a file: Title (the track, part,
// movie or episode) and Sub (artist · album, author · book, year · genres,
// series · S01E02); Artist and Album go to the media session.
type playMeta struct {
	Title  string `json:"title"`
	Sub    string `json:"sub"`
	Artist string `json:"artist"`
	Album  string `json:"album"`
	// Cover of the album, audiobook, movie or series the file belongs to.
	Cover string `json:"cover,omitempty"`

	// For the player's Info panel: the movie, series, album or audiobook,
	// and for episodes the episode.
	Year            string `json:"year,omitempty"`
	Overview        string `json:"overview,omitempty"`
	Rating          string `json:"rating,omitempty"`
	EpisodeTitle    string `json:"episodeTitle,omitempty"`
	Aired           string `json:"aired,omitempty"`
	EpisodeOverview string `json:"episodeOverview,omitempty"`

	// The Library entry the file belongs to, for the Info panel's link to
	// its details.
	EntryType string `json:"entryType,omitempty"`
	EntryID   uint   `json:"entryId,omitempty"`
}

// playDetailQueries select the Info panel's details of a file: year,
// overview, rating, and the episode's title, air date and overview.
var playDetailQueries = map[string]string{
	"movie": `SELECT COALESCE(f.movie_id, 0) AS entry_id, COALESCE(CAST(d.year AS TEXT), '') AS year, COALESCE(d.overview, '') AS overview,
		COALESCE(CAST(NULLIF(d.vote_average, 0) AS TEXT), '') AS rating, '' AS ep_title, '' AS aired, '' AS ep_overview
		FROM movie_files f INNER JOIN dbmovies d ON d.id = f.dbmovie_id WHERE f.id = ?`,
	"episode": `SELECT COALESCE(f.serie_id, 0) AS entry_id, COALESCE(substr(d.firstaired, 1, 4), '') AS year, COALESCE(d.overview, '') AS overview,
		COALESCE(d.rating, '') AS rating, COALESCE(de.title, '') AS ep_title, COALESCE(substr(de.first_aired, 1, 10), '') AS aired,
		COALESCE(de.overview, '') AS ep_overview
		FROM serie_episode_files f INNER JOIN dbseries d ON d.id = f.dbserie_id
		LEFT JOIN dbserie_episodes de ON de.id = f.dbserie_episode_id WHERE f.id = ?`,
	"track": `SELECT COALESCE(f.album_id, 0) AS entry_id, COALESCE(CAST(NULLIF(d.year, 0) AS TEXT), '') AS year, '' AS overview, '' AS rating,
		'' AS ep_title, COALESCE(d.release_date, '') AS aired, '' AS ep_overview
		FROM album_files f INNER JOIN dbalbums d ON d.id = f.dbalbum_id WHERE f.id = ?`,
	"audiobook": `SELECT COALESCE(f.audiobook_id, 0) AS entry_id, COALESCE(CAST(NULLIF(d.year, 0) AS TEXT), '') AS year, COALESCE(d.description, '') AS overview,
		'' AS rating, '' AS ep_title, '' AS aired, '' AS ep_overview
		FROM audiobook_files f INNER JOIN dbaudiobooks d ON d.id = f.dbaudiobook_id WHERE f.id = ?`,
}

// addPlayDetails fills the Info panel's details of a file into m.
func addPlayDetails(m *playMeta, kind string, id *string) {
	q, ok := playDetailQueries[kind]
	if !ok {
		return
	}

	rows := database.StructscanT[struct {
		Year       string `db:"year"`
		Overview   string `db:"overview"`
		Rating     string `db:"rating"`
		EpTitle    string `db:"ep_title"`
		Aired      string `db:"aired"`
		EpOverview string `db:"ep_overview"`
		EntryID    uint   `db:"entry_id"`
	}](false, 1, q, id)
	if len(rows) == 0 {
		return
	}

	r := rows[0]

	m.Year, m.Overview, m.EpisodeTitle, m.Aired, m.EpisodeOverview = r.Year, r.Overview, r.EpTitle, r.Aired, r.EpOverview

	if r.EntryID > 0 {
		m.EntryType, m.EntryID = playEntryTypes[kind], r.EntryID
	}

	if v, err := strconv.ParseFloat(r.Rating, 64); err == nil && v > 0 {
		m.Rating = strconv.FormatFloat(v, 'f', 1, 64)
	}
}

// playMetaOf takes the metadata from the database and the file's own tags:
// for music the tags name the track and its performer (compilations list
// "Various Artists" for the album), the database the album.
func playMetaOf(kind string, id *string, path string, lang string, p playProbe) playMeta {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	join := func(parts ...string) string {
		out := make([]string, 0, len(parts))
		for partIndex := range parts {
			s := parts[partIndex]
			if s = strings.TrimSpace(s); s != "" && s != "0" {
				out = append(out, s)
			}
		}

		return logger.JoinStringsSep(out, " · ")
	}

	type row struct {
		A string `db:"a"`
		B string `db:"b"`
		C string `db:"c"`
		D string `db:"d"` // id of the db* row with the cover
		E string `db:"e"` // episode: the dbserie_episodes id
	}

	one := func(query string) row {
		if rows := database.StructscanT[row](false, 1, query, id); len(rows) > 0 {
			return rows[0]
		}

		return row{}
	}

	var (
		m    playMeta
		dbID string
		epID string
	)

	switch kind {
	case "track":
		r := one(`SELECT COALESCE(t.title, '') AS a, COALESCE(d.title, '') AS b,
			COALESCE((SELECT ar.name FROM dbalbum_artists daa INNER JOIN dbartists ar ON ar.id = daa.dbartist_id
				WHERE daa.dbalbum_id = f.dbalbum_id ORDER BY daa.position LIMIT 1), '') AS c,
			COALESCE(CAST(f.dbalbum_id AS TEXT), '') AS d, '' AS e
			FROM album_files f LEFT JOIN dbtracks t ON t.id = f.dbtrack_id LEFT JOIN dbalbums d ON d.id = f.dbalbum_id WHERE f.id = ?`)

		m.Title = cmp.Or(p.Tags["title"], r.A, stem)
		m.Artist = cmp.Or(p.Tags["artist"], r.C, p.Tags["album_artist"])
		m.Album = cmp.Or(r.B, p.Tags["album"])
		m.Sub = join(m.Artist, m.Album)
		m.Cover = playCover("album", r.D)

	case "audiobook":
		r := one(`SELECT COALESCE(d.title, '') AS a,
			COALESCE((SELECT au.name FROM dbaudiobook_authors daa INNER JOIN dbauthors au ON au.id = daa.dbauthor_id
				WHERE daa.dbaudiobook_id = f.dbaudiobook_id ORDER BY daa.position LIMIT 1), '') AS b, '' AS c,
			COALESCE(CAST(f.dbaudiobook_id AS TEXT), '') AS d, '' AS e
			FROM audiobook_files f LEFT JOIN dbaudiobooks d ON d.id = f.dbaudiobook_id WHERE f.id = ?`)

		m.Title = cmp.Or(p.Tags["title"], stem)
		m.Artist = cmp.Or(r.B, p.Tags["artist"], p.Tags["album_artist"])
		m.Album = cmp.Or(r.A, p.Tags["album"])
		m.Sub = join(m.Artist, m.Album)
		m.Cover = playCover("audiobook", r.D)
		dbID = r.D

	case "movie":
		r := one(
			`SELECT COALESCE(d.title, '') AS a, COALESCE(CAST(d.year AS TEXT), '') AS b, COALESCE(d.genres, '') AS c,
			COALESCE(CAST(f.dbmovie_id AS TEXT), '') AS d, '' AS e
			FROM movie_files f LEFT JOIN dbmovies d ON d.id = f.dbmovie_id WHERE f.id = ?`,
		)

		m.Title = cmp.Or(r.A, stem)
		m.Sub = join(
			r.B,
			logger.JoinStringsSep(strings.Fields(strings.ReplaceAll(r.C, ",", ", ")), " "),
		)
		m.Album = r.B
		m.Cover = playCover("movie", r.D)
		dbID = r.D

	case "episode":
		r := one(
			`SELECT COALESCE(ds.seriename, '') AS a, COALESCE(dse.title, '') AS b, COALESCE(dse.identifier, '') AS c,
			COALESCE(CAST(f.dbserie_id AS TEXT), '') AS d, COALESCE(CAST(f.dbserie_episode_id AS TEXT), '') AS e
			FROM serie_episode_files f LEFT JOIN dbserie_episodes dse ON dse.id = f.dbserie_episode_id
			LEFT JOIN dbseries ds ON ds.id = f.dbserie_id WHERE f.id = ?`,
		)

		m.Title = cmp.Or(r.B, r.C, stem)
		m.Sub = join(r.A, r.C)
		m.Artist, m.Album = r.A, r.C
		m.Cover = playCover("series", r.D)
		dbID, epID = r.D, r.E

	default:
		m.Title = stem
	}

	addPlayDetails(&m, kind, id)
	translatePlayMeta(&m, kind, lang, dbID, epID)

	return m
}

// playCover is the library cover URL of a db* row ("" without one).
func playCover(typ, dbID string) string {
	if dbID == "" || dbID == "0" {
		return ""
	}

	return logger.JoinStrings("/library/cover/", typ, "/", dbID)
}

// playMode decides how the original quality is played.
func playMode(path string, pk playKind, p playProbe) string {
	ext := strings.ToLower(filepath.Ext(path))

	if pk.Audio {
		if directAudioExts[ext] && (p.ACodec == "" || browserAudioCodecs[p.ACodec]) {
			return "direct"
		}

		return "transcode"
	}

	if directVideoExts[ext] && browserVideoCodecs[p.VCodec] &&
		(p.ACodec == "" || browserAudioCodecs[p.ACodec]) {
		return "direct"
	}

	// Without video conversion, every video is repackaged (the browser
	// may not know its codec).
	if p.VCodec == "h264" || config.GetSettingsGeneral().PlayerNoVideoTranscode {
		return "remux"
	}

	return "transcode"
}

// videoProfile is one entry of player_video_profiles.
type videoProfile struct {
	Name                 string
	Height, VKbps, AKbps int
}

func videoProfiles() []videoProfile {
	var out []videoProfile

	entries := config.GetSettingsGeneral().PlayerVideoProfiles
	for entryIndex := range entries {
		entry := entries[entryIndex]
		parts := strings.Split(entry, "|")

		if len(parts) != 4 {
			continue
		}

		p := videoProfile{Name: strings.TrimSpace(parts[0])}

		p.Height, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
		p.VKbps, _ = strconv.Atoi(strings.TrimSpace(parts[2]))
		p.AKbps, _ = strconv.Atoi(strings.TrimSpace(parts[3]))

		if p.Name != "" && p.Height > 0 && p.VKbps > 0 && p.AKbps > 0 {
			out = append(out, p)
		}
	}

	return out
}

// playUpscale is what an account allows the player beyond a file's own
// quality (My Account): video up to a profile height, audio above the
// file's bitrate.
type playUpscale struct {
	Video int
	Audio bool
}

// Account settings of the player's upscaling and of the video quality it
// starts with (My Account; the player reads them from gmdSettings).
const (
	settingUpscaleVideo = "upscale_video"
	// settingWatchedGroups: "1" share the watched state across media groups,
	// "0" don't, "" as the server's watched_across_groups.
	settingWatchedGroups = "watched_groups"
	settingUpscaleAudio  = "upscale_audio"
	// q_auto: the best quality the connection carries, a step down when it
	// stalls; q_internet / q_home: at most this profile ("" the original);
	// q_small_original: the original when it is smaller than that.
	settingQualityAuto     = "q_auto"
	settingQualityInternet = "q_internet"
	settingQualityHome     = "q_home"
	settingQualitySmall    = "q_small_original"
	// tracks_auto: audio and subtitles by the languages below (else the
	// ones last picked); sub_mode: off, foreign (when the audio isn't in
	// audio_lang), always or forced.
	settingTracksAuto = "tracks_auto"
	settingAudioLang  = "audio_lang"
	settingSubLang    = "sub_lang"
	settingSubMode    = "sub_mode"

	// player_size: the size a video opens in (mini, expanded, fullwin,
	// fullscreen; "" expanded); skip_intro: "1" leaves the media group's
	// intro video out.
	settingPlayerSize = "player_size"
	settingSkipIntro  = "skip_intro"

	// photo_stopped: "1" loads videos and live photos in the photo viewer
	// stopped instead of starting them when shown.
	settingPhotoStopped = "photo_stopped"

	// photo_full: "1" loads the original in the photo viewer right away, not
	// only when zoomed in.
	settingPhotoFull = "photo_full"
)

// playerSizes are the choices of player_size.
var playerSizes = []string{"mini", "expanded", "fullwin", "fullscreen"}

// subModes are the values of sub_mode.
var subModes = []string{"off", "foreign", "always", "forced"}

// playerLocal reports whether the player runs in the home network: the
// browser's address is private, also behind a reverse proxy in that
// network (its X-Real-Ip or first X-Forwarded-For).
func playerLocal(r *http.Request) bool {
	private := func(s string) bool {
		ip := net.ParseIP(strings.TrimSpace(s))
		return ip != nil && (ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast())
	}

	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !private(host) {
		return false
	}

	if v := r.Header.Get("X-Real-Ip"); v != "" {
		return private(v)
	}

	if v := r.Header.Get("X-Forwarded-For"); v != "" {
		first, _, _ := strings.Cut(v, ",")
		return private(first)
	}

	return true
}

func playUpscaleOf(acc *userAccess) playUpscale {
	name := accName(acc)
	h, _ := strconv.Atoi(database.GetUserSetting(&name, new(string(settingUpscaleVideo))))

	return playUpscale{
		Video: h,
		Audio: database.GetUserSetting(&name, new(string(settingUpscaleAudio))) == "1",
	}
}

// upscaleHeights are the heights an account can upscale to: those of the
// video profiles, ascending.
func upscaleHeights() []int {
	var out []int

	vps := videoProfiles()
	for vpIndex := range vps {
		vp := vps[vpIndex]
		if !slices.Contains(out, vp.Height) {
			out = append(out, vp.Height)
		}
	}

	slices.Sort(out)

	return out
}

// videoFilters is the filter chain of converted video: deinterlacing
// (interlaced sources), HDR to SDR tone mapping (player_tonemap) and the
// scaling to the quality: down at most to its height, up only for an
// account that upscales, then with Lanczos and, on request, sharpened
// (player_upscale_sharpen).
func videoFilters(p playProbe, vp videoProfile, sel playSel) string {
	g := config.GetSettingsGeneral()

	var chain []string

	if p.Interlaced && g.PlayerDeinterlace != "off" {
		mode := 0
		if g.PlayerDeinterlaceDouble {
			mode = 1 // a frame per field
		}

		chain = append(chain, fmt.Sprintf("%s=mode=%d", cmp.Or(g.PlayerDeinterlace, "yadif"), mode))
	}

	// The frames get the source's colour properties first (BT.2020 with its
	// transfer): without them zscale stops ("no path between colorspaces").
	if p.HDR && g.PlayerToneMap {
		chain = append(
			chain,
			logger.JoinStrings("setparams=color_primaries=bt2020:color_trc=", cmp.Or(
				p.Transfer,
				"smpte2084",
			), ":colorspace=bt2020nc:range=tv,"+"zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=", cmp.Or(
				g.PlayerToneMapAlgorithm,
				"hable",
			), ":desat=0,zscale=t=bt709:m=bt709:r=tv,format=yuv420p"),
		)
	}

	scale := fmt.Sprintf("scale=-2:'min(%d,ih)'", vp.Height)

	// Upscaled to the profile's class, the aspect kept (1920×800 to 4K is
	// 3840×1600).
	if class := videoClass(p); upscales(vp, class) && vp.Height <= sel.UpscaleTo && p.Height > 0 {
		scale = fmt.Sprintf("scale=-2:%d:flags=lanczos", (p.Height*vp.Height/class+1)/2*2)
		if g.PlayerUpscaleSharpen {
			scale = logger.JoinStrings(scale, ",unsharp=5:5:0.6:5:5:0.0")
		}
	}

	return logger.JoinStringsSep(append(chain, scale), ",")
}

// downmixFilter is the audio filter of converted audio: the timestamps kept
// continuous, and surround sound mixed down to stereo made louder by
// the account's choice, else player_downmix_boost.
func downmixFilter(p playProbe, sel playSel) string {
	boost := cmp.Or(sel.Boost, config.GetSettingsGeneral().PlayerDownmixBoost)
	if sel.Audio < len(p.AudioTracks) && p.AudioTracks[sel.Audio].Channels > 2 && boost > 0 &&
		boost != 1 {
		return logger.JoinStrings(audioResync+",volume=", strconv.FormatFloat(boost, 'f', -1, 64))
	}

	return audioResync
}

// videoClass is the resolution class of a file, the profile height it
// fills: by its height, or by its width for wide films (1920×800 is
// 1080p), at least the class the file detection gives it (a 720×300
// file is 480p, like its row in the library).
func videoClass(p playProbe) int {
	return max(p.Height, p.Width*9/16, database.ResolutionClass(p.Width, p.Height))
}

// fitsVideo reports whether a profile is offered for a file: not above
// its own resolution (a 352-line file isn't "1080p"), unless the account
// upscales to at least the profile's height. A little tolerance keeps a
// 1916×1076 file 1080p.
func fitsVideo(vp videoProfile, class, upscaleTo int) bool {
	return class == 0 || vp.Height <= class*21/20 || vp.Height <= upscaleTo
}

// upscales reports whether a profile scales the file up.
func upscales(vp videoProfile, class int) bool {
	return class > 0 && vp.Height > class*21/20
}

// baseProfile is the profile the original is converted with: the largest
// one the file fills, the smallest when it fills none.
func baseProfile(profiles []videoProfile, class int) videoProfile {
	best := -1

	for profileIndex := range profiles {
		vp := &profiles[profileIndex]

		if !upscales(*vp, class) && (best == -1 || vp.Height > profiles[best].Height) {
			best = profileIndex
		}
	}

	if best == -1 {
		for profileIndex2 := range profiles {
			vp := &profiles[profileIndex2]

			if best == -1 || vp.Height < profiles[best].Height {
				best = profileIndex2
			}
		}
	}

	return profiles[best]
}

// playQuality is a quality the player offers. Kbps is the bitrate the
// browser has to receive; Speed is how fast the server last converted this
// quality (1 = real time, 0 = not measured yet), for marking the qualities
// that play without stalls.
type playQuality struct {
	Value     string  `json:"value"`
	Label     string  `json:"label"`
	Kbps      int     `json:"kbps"`
	Converted bool    `json:"converted"`
	Speed     float64 `json:"speed,omitempty"`
}

type playChapter struct {
	Title string  `json:"title"`
	Start float64 `json:"start"`
}

// HandlePlayerInfo describes a file for the player (/library/play/:kind/:id/info).
func HandlePlayerInfo(c *gin.Context) {
	path, pk, ok := playFileFor(c)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": t("file not found")})

		return
	}

	p, err := probeMedia(c.Request.Context(), path)
	if err != nil {
		if c.Request.Context().Err() == nil {
			logger.Media(logger.MediaPlayer).
				Err(err).
				Str("file", path).
				Msg("file can't be read (ffprobe)")
		}

		msg := logger.JoinStrings(t("the file can't be read: "), err.Error())
		if strings.Contains(err.Error(), "Invalid data found") {
			// No container ffprobe knows: a broken or encrypted download,
			// not something another quality could play.
			msg = logger.JoinStrings(t(
				"the file is damaged or isn't a video file: download it again.",
			), " (", err.Error(), ")")
		}

		if currentSharePlayback(c) != nil {
			msg = t("The shared file could not be played.")
		}

		c.JSON(http.StatusInternalServerError, gin.H{"error": msg})

		return
	}

	mode := playMode(path, pk, p)
	audioOnly := pk.Audio || p.VCodec == ""

	// The original as it is sent: the file itself, the file repackaged
	// (about its own bitrate), or converted like the first profile.
	orig := playQuality{Value: "original", Kbps: p.Kbps, Converted: mode != "direct"}

	switch {
	case mode == "transcode" && audioOnly && losslessAudio(p.ACodec):
		orig.Kbps = p.Kbps
	case mode == "transcode" && audioOnly:
		orig.Kbps = 192
	case mode == "transcode":
		if vps := videoProfiles(); len(vps) > 0 {
			vp := baseProfile(vps, videoClass(p))

			orig.Kbps = vp.VKbps + vp.AKbps
		}
	}

	up := playUpscaleOf(accessOf(c))

	orig.Label = logger.JoinStrings(
		map[string]string{"direct": t("Original"), "remux": t("Original (repackaged)"), "transcode": t("Original (converted)")}[mode],
		kbpsLabel(
			orig.Kbps,
		),
	)

	qualities := []playQuality{orig}

	if audioOnly {
		kbpsList := config.GetSettingsGeneral().PlayerAudioBitrates
		for kbpsIndex := range kbpsList {
			// Not above the file's own bitrate: that adds nothing, unless
			// the account wants it.
			if kbpsList[kbpsIndex] > 0 &&
				(up.Audio || p.Kbps <= 0 || kbpsList[kbpsIndex] <= p.Kbps) {
				qualities = append(
					qualities,
					playQuality{
						Value:     strconv.Itoa(kbpsList[kbpsIndex]),
						Label:     logger.JoinStrings(strconv.Itoa(kbpsList[kbpsIndex]), " kbit/s"),
						Kbps:      kbpsList[kbpsIndex],
						Converted: true,
					},
				)
			}
		}
	} else {
		class := videoClass(p)

		items := videoProfiles()
		for itemIndex := range items {
			vp := items[itemIndex]
			if config.GetSettingsGeneral().PlayerNoVideoTranscode ||
				!fitsVideo(vp, class, up.Video) {
				continue
			}

			label := fmt.Sprintf("%s (%.1f Mbit/s)", vp.Name, float64(vp.VKbps+vp.AKbps)/1000)
			if upscales(vp, class) {
				label = fmt.Sprintf(
					"%s (%s, %.1f Mbit/s)",
					vp.Name,
					t("upscaled"),
					float64(vp.VKbps+vp.AKbps)/1000,
				)
			}

			qualities = append(
				qualities,
				playQuality{
					Value:     vp.Name,
					Label:     label,
					Kbps:      vp.VKbps + vp.AKbps,
					Converted: true,
				},
			)
		}
	}

	for qualityIndex := range qualities {
		if !qualities[qualityIndex].Converted {
			continue
		}

		if v, ok := conversionSpeeds.Load(
			speedKey(audioOnly, p, qualities[qualityIndex].Value, playerHWAccel()),
		); ok {
			qualities[qualityIndex].Speed, _ = v.(float64)
		}
	}

	var chapters []playChapter

	// Chapters belong to the whole audiobook; they only map onto a single file.
	if c.Param("kind") == "audiobook" {
		dbID := database.Getdatarow[uint](
			false,
			"SELECT dbaudiobook_id FROM audiobook_files WHERE id = ?",
			c.Param("id"),
		)
		if database.Getdatarow[int](
			false,
			"SELECT count() FROM audiobook_files WHERE dbaudiobook_id = ?",
			&dbID,
		) == 1 {
			ches := database.StructscanT[struct {
				Title string `db:"title"`
				Start int64  `db:"start_time_ms"`
			}](false, 50, "SELECT COALESCE(title, '') AS title, COALESCE(start_time_ms, 0) AS start_time_ms FROM dbaudiobook_chapters WHERE dbaudiobook_id = ? ORDER BY position, chapter_number", &dbID)
			for chIndex := range ches {
				ch := ches[chIndex]

				chapters = append(
					chapters,
					playChapter{Title: ch.Title, Start: float64(ch.Start) / 1000},
				)
			}
		}
	}

	fileID, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	resume := 0.0
	shared := currentSharePlayback(c)

	if shared == nil && c.Param("kind") != "track" {
		fid := uint(fileID)

		resume = database.PlayResume(new(accName(accessOf(c))), new(c.Param("kind")), &fid)
	}

	meta := playMetaOf(c.Param("kind"), new(c.Param("id")), path, requestLanguage(c), p)
	if shared != nil {
		meta.Cover, meta.EntryType, meta.EntryID = logger.JoinStrings(shared.base, "/cover"), "", 0
	}

	res := gin.H{
		"resume": resume, "serverKbps": serverShareKbps(), "local": playerLocal(c.Request),
		"duration": p.Duration, "mode": mode, "audio": audioOnly,
		"qualities": qualities, "chapters": chapters, "name": filepath.Base(path),
		"meta": meta,
	}

	if !audioOnly {
		res["audioTracks"] = audioInfos(p)
		res["subtitles"] = subInfos(path, p)

		if shared == nil {
			if fx := mediaFxOf(c, c.Param("kind"), uint(fileID)); fx != "" {
				res["fx"] = json.RawMessage(fx)
			}
		}

		if cfg := playFileGroup(c.Param("kind"), new(uint(fileID))); cfg != nil && shared == nil {
			if picks := playIntroPicks(cfg); len(picks) > 0 {
				urls := make([]string, len(picks))
				for pickIndex := range picks {
					urls[pickIndex] = logger.JoinStrings("/library/play/intro/", url.PathEscape(
						cfg.NamePrefix,
					), "?n=", strconv.Itoa(
						picks[pickIndex],
					))
				}

				res["intros"] = urls
			}
		}
	}

	c.JSON(http.StatusOK, res)
}

// playFileGroup is the media group of a played file (nil: none).
func playFileGroup(kind string, fileID *uint) *config.MediaTypeConfig {
	k := libKindByType(playLibKinds[kind])
	if k == nil {
		return nil
	}

	listname := database.Getdatarow[string](
		false,
		logger.JoinStrings(
			"SELECT e.listname FROM ",
			k.entryTable(),
			" e INNER JOIN ",
			k.Files,
			" f ON f.",
			k.FilesFK,
			" = e.id WHERE f.id = ?",
		),
		fileID,
	)

	return mediaConfigOfList(listname)
}

// introCandidates are the paths of a group's intro_video in their order:
// "," separates the videos played one after another, "|" the alternatives
// one of which is picked at random.
func introCandidates(cfg *config.MediaTypeConfig) [][]string {
	var parts [][]string

	items := strings.Split(cfg.IntroVideo, ",")
	for itemIndex := range items {
		part := items[itemIndex]

		var alts []string

		values := strings.Split(part, "|")
		for valueIndex := range values {
			p := values[valueIndex]
			if p = strings.TrimSpace(p); p != "" {
				alts = append(alts, p)
			}
		}

		if len(alts) > 0 {
			parts = append(parts, alts)
		}
	}

	return parts
}

// introFileOK reports whether an intro video file is there.
func introFileOK(p string) bool {
	st, err := os.Stat(p)

	return err == nil && !st.IsDir()
}

// playIntroPicks picks the intro videos of one play: per ","-part one of
// its existing "|" alternatives at random; the numbers count every path of
// intro_video from 0 (what HandlePlayerIntro's n takes).
func playIntroPicks(cfg *config.MediaTypeConfig) []int {
	var (
		picks []int
		base  int
	)

	altsList := introCandidates(cfg)
	for altsIndex := range altsList {
		var ok []int

		for altIndex := range altsList[altsIndex] {
			if introFileOK(altsList[altsIndex][altIndex]) {
				ok = append(ok, base+altIndex)
			}
		}

		if len(ok) > 0 {
			picks = append(picks, ok[mrand.IntN(len(ok))]) //nolint:gosec // not security relevant
		}

		base += len(altsList[altsIndex])
	}

	return picks
}

// playIntroFile is the intro video number n of the group (its paths
// counted from 0), "" when it isn't there.
func playIntroFile(cfg *config.MediaTypeConfig, n int) string {
	i := 0

	altsList := introCandidates(cfg)
	for altsIndex := range altsList {
		for altIndex := range altsList[altsIndex] {
			p := altsList[altsIndex][altIndex]
			if i == n {
				if introFileOK(p) {
					return p
				}

				return ""
			}

			i++
		}
	}

	return ""
}

// HandlePlayerIntro sends a media group's intro video
// (/library/play/intro/:group), to accounts that see the group.
func HandlePlayerIntro(c *gin.Context) {
	name := c.Param("group")

	cfg := config.GetSettingsMedia(name)
	if cfg == nil || !accessOf(c).AllowsGroup(name) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	n, _ := strconv.Atoi(c.Query("n"))

	p := playIntroFile(cfg, n)
	if p == "" {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	c.Header("Cache-Control", "private, max-age=3600")

	if ct := mediaContentType(p); ct != "" {
		c.Header("Content-Type", ct)
	}

	c.File(p)
}

var (
	transcodeMu    sync.Mutex
	transcodeCount int
)

func acquireTranscode() bool {
	transcodeMu.Lock()
	defer transcodeMu.Unlock()

	if transcodeCount >= config.GetSettingsGeneral().PlayerMaxTranscodes {
		return false
	}

	transcodeCount++

	return true
}

func releaseTranscode() {
	transcodeMu.Lock()

	transcodeCount--
	transcodeMu.Unlock()
}

// transcodeWait is how long a stream waits for a free conversion: a stream
// the player just left frees its slot only once the server noticed and
// ffmpeg ended.
const transcodeWait = 3 * time.Second

// acquireTranscodeWait is acquireTranscode, retried for up to wait.
func acquireTranscodeWait(ctx context.Context, wait time.Duration) bool {
	deadline := time.Now().Add(wait)

	for {
		if acquireTranscode() {
			return true
		}

		if time.Now().After(deadline) {
			return false
		}

		select {
		case <-ctx.Done():
			return false
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// playerStream is the stream a player (?pid=, one per page) is receiving.
type playerStream struct {
	cancel context.CancelFunc
	done   chan struct{}
}

var (
	playerStreamsMu sync.Mutex
	playerStreams   = make(map[string]*playerStream)
)

// claimPlayerStream makes this request the player's only stream: one it
// started before (a jump that left the buffered part, several in a row) is
// stopped, and its conversion slot waited for. The returned function ends
// the claim; it must run after the slot is released.
func claimPlayerStream(pid string, cancel context.CancelFunc) func() {
	if pid == "" {
		return func() {}
	}

	mine := &playerStream{cancel: cancel, done: make(chan struct{})}

	playerStreamsMu.Lock()

	old := playerStreams[pid]

	playerStreams[pid] = mine
	playerStreamsMu.Unlock()

	if old != nil {
		old.cancel()

		select {
		case <-old.done:
		case <-time.After(transcodeWait):
		}
	}

	return func() {
		playerStreamsMu.Lock()

		if playerStreams[pid] == mine {
			delete(playerStreams, pid)
		}

		playerStreamsMu.Unlock()
		close(mine.done)
	}
}

// kbpsLabel is " (12.3 Mbit/s)" or " (320 kbit/s)"; empty when unknown.
func kbpsLabel(kbps int) string {
	switch {
	case kbps <= 0:
		return ""
	case kbps >= 1000:
		return fmt.Sprintf(" (%.1f Mbit/s)", float64(kbps)/1000)
	}

	return fmt.Sprintf(" (%d kbit/s)", kbps)
}

// conversionSpeeds holds the last measured conversion speed per quality and
// source size (speedKey), as a multiple of real time.
var conversionSpeeds sync.Map

// speedKey groups conversions that cost about the same: the quality and,
// for video, the source height.
func speedKey(audioOnly bool, p playProbe, quality, hw string) string {
	if audioOnly {
		return logger.JoinStrings("audio|", quality)
	}

	return fmt.Sprintf("video|%s|%d|%s|%s", quality, p.Height, p.VCodec, hw)
}

// ffmpegArgs builds the ffmpeg arguments of a remux or transcode to
// fragmented MP4 (video) or MP3 (audio; FLAC for lossless originals) on stdout. quality is "original" or
// a profile/bitrate; sel picks the audio track and a subtitle to burn in.
// hw is "none", "vaapi", "qsv" or "nvenc"; usedHW reports whether the GPU encodes
// (only video conversions use it).
func ffmpegArgs(
	path string,
	pk playKind,
	p playProbe,
	quality string,
	start float64,
	hw string,
	sel playSel,
) (args []string, usedHW bool, err error) {
	// -progress reports the conversion speed on stderr (ffmpegStderr).
	args = []string{"-hide_banner", "-loglevel", "error", "-nostats", "-progress", "pipe:2"}

	audioOnly := pk.Audio || p.VCodec == ""
	copyVideo := copiesVideo(pk, p, quality, sel)

	usedHW = hw != "none" && !audioOnly && !copyVideo

	hwInit, hwUpload, hwCodec := hwEncoder(hw, config.GetSettingsGeneral().PlayerHWDevice)
	if usedHW {
		args = append(args, hwInit...)
	}

	if start > 0 {
		// Copied video starts at a keyframe: the audio must start there too,
		// not trimmed to the start (streamStart).
		if copyVideo {
			args = append(args, "-noaccurate_seek")
		}

		args = append(args, "-ss", strconv.FormatFloat(start, 'f', 3, 64))
	}

	// Some containers (AVI with packed B-frames) carry no timestamp on every
	// other frame; ffmpeg 7 then writes broken ones (negative, or a frame
	// lasting seconds), which leaves browsers stuck seeking or buffering.
	// The throttle: a head start, then the file is read at 1.5 times
	// playback speed. At 1.0 the lead could only shrink: every jump forward
	// within the buffer used some of it up for good, until a few seconds
	// were left. Faster, the lead grows back; the player stops reading at
	// lpFeedAhead, which pauses the conversion until it needs more.
	if g := config.GetSettingsGeneral(); g.PlayerThrottleSeconds > 0 {
		args = append(
			args,
			"-readrate",
			playerThrottleRate,
			"-readrate_initial_burst",
			strconv.Itoa(g.PlayerThrottleSeconds),
		)
	}

	// Karaoke: the separated instrumental when there is one, else the
	// filter takes the vocals out.
	in := path
	if sel.Karaoke && (pk.Audio || p.VCodec == "") {
		if stem, _ := karaokeStem(path, false); stem != "" {
			in = stem
			// cache_keep_days counts an instrumental from its last play.
			now := time.Now()

			_ = os.Chtimes(stem, now, now)
		}
	}

	args = append(args, "-fflags", "+genpts", "-i", in)

	if audioOnly {
		kbps := 192
		if quality != "original" {
			n, err := strconv.Atoi(quality)
			if err != nil || n <= 0 {
				return nil, false, fmt.Errorf("unknown audio quality %q", quality)
			}

			kbps = n

			// Not above the file's own bitrate unless the account wants it.
			if !sel.AudioAbove && p.Kbps > 0 {
				kbps = min(kbps, p.Kbps)
			}
		}

		// Plain MP3, not fragmented MP4: browsers play an audio-only fMP4
		// stream badly (Chrome re-requests it and gives up).
		af := ""
		if sel.Karaoke && in == path && karaokeStereo(p) {
			af = karaokeFilter
		}

		if sel.KaraokeVideo {
			return karaokeVideoArgs(args, path, start, kbps, af)
		}

		if af != "" {
			args = append(args, "-af", af)
		}

		// Lossless files the browser can't play (ALAC, APE, WavPack, AIFF,
		// DSD) stay lossless; DSD is brought down to a rate browsers play.
		if flacStream(audioOnly, p, quality, sel) {
			args = append(args, "-vn", "-map", "0:a:0", "-c:a", "flac", "-ac", "2")
			if strings.HasPrefix(p.ACodec, "dsd_") {
				args = append(args, "-ar", "88200")
			}

			return append(args, "-f", "flac", "pipe:1"), false, nil
		}

		return append(
			args,
			"-vn",
			"-map",
			"0:a:0",
			"-c:a",
			"libmp3lame",
			"-b:a",
			logger.JoinStrings(strconv.Itoa(min(kbps, 320)), "k"),
			"-ar",
			"44100",
			"-ac",
			"2",
			"-f",
			"mp3",
			"pipe:1",
		), false, nil
	} else {
		audioMap := logger.JoinStrings("0:a:", strconv.Itoa(sel.Audio), "?")

		if copyVideo {
			args = append(args, "-map", "0:v:0", "-map", audioMap, "-sn")
			args = append(
				args,
				"-c:v",
				"copy",
				"-c:a",
				"aac",
				"-b:a",
				"192k",
				"-ac",
				"2",
				"-af",
				downmixFilter(p, sel),
			)
		} else {
			profiles := videoProfiles()
			if len(profiles) == 0 {
				return nil, false, errors.New("no player_video_profiles configured")
			}

			vp := baseProfile(profiles, videoClass(p))

			if quality != "original" {
				found := false

				for profileIndex := range profiles {
					cand := profiles[profileIndex]
					if cand.Name == quality {
						vp, found = cand, true
					}
				}

				if !found {
					return nil, false, fmt.Errorf("unknown video quality %q", quality)
				}
			}

			rate := []string{
				"-b:v",
				logger.JoinStrings(strconv.Itoa(vp.VKbps), "k"),
				"-maxrate",
				logger.JoinStrings(strconv.Itoa(vp.VKbps), "k"),
				"-bufsize",
				logger.JoinStrings(strconv.Itoa(2*vp.VKbps), "k"),
			}
			chain := videoFilters(p, vp, sel)

			// A text subtitle drawn in before the scaling (its size follows
			// the picture).
			if sel.BurnSub != "" {
				ass, err := burnSubFile(path, sel, start)
				if err != nil {
					return nil, false, err
				}

				chain = logger.JoinStrings("ass=", ffFilterPath(ass), ",", chain)
			}

			// The GPU only encodes: decoding and scaling stay on the CPU,
			// which works for every source codec.
			var codec []string

			switch {
			case usedHW:
				chain = logger.JoinStrings(chain, hwUpload)

				codec = hwCodec

			default:
				codec = []string{
					"-c:v",
					"libx264",
					"-preset",
					config.GetSettingsGeneral().PlayerX264Preset,
					"-pix_fmt",
					"yuv420p",
				}

				// Constant quality, the quality's bitrate the ceiling.
				if crf := config.GetSettingsGeneral().PlayerCRF; crf > 0 {
					rate = []string{
						"-crf",
						strconv.Itoa(crf),
						"-maxrate",
						logger.JoinStrings(strconv.Itoa(vp.VKbps), "k"),
						"-bufsize",
						logger.JoinStrings(strconv.Itoa(2*vp.VKbps), "k"),
					}
				}
			}

			if n := config.GetSettingsGeneral().PlayerThreads; n > 0 {
				codec = append(codec, "-threads", strconv.Itoa(n))
			}

			if sel.Burn >= 0 {
				// The picture subtitle is laid over the video before scaling,
				// centred at the bottom when its canvas differs.
				args = append(
					args,
					"-filter_complex",
					logger.JoinStrings("[0:v:0][0:s:", strconv.Itoa(
						sel.Burn,
					), "]overlay=x=(W-w)/2:y=H-h:eof_action=pass,", chain, "[v]"),
					"-map",
					"[v]",
					"-map",
					audioMap,
					"-sn",
				)
			} else {
				args = append(args, "-map", "0:v:0", "-map", audioMap, "-sn", "-vf", chain)
			}

			args = append(args, codec...)

			args = append(args, rate...)
			args = append(
				args,
				"-c:a",
				"aac",
				"-b:a",
				logger.JoinStrings(strconv.Itoa(vp.AKbps), "k"),
				"-ac",
				"2",
				"-af",
				downmixFilter(p, sel),
			)
		}
	}

	return append(
		args,
		"-f",
		"mp4",
		"-movflags",
		"frag_keyframe+empty_moov+default_base_moof",
		"pipe:1",
	), usedHW, nil
}

// audioResync keeps the converted audio continuous with its timestamps:
// gaps (a broken first packet after a seek, damaged sources) are filled with
// silence and overlaps dropped. Browsers otherwise report "Failed to
// reconcile encoded audio times" and stall on such a stream.
const audioResync = "aresample=async=1"

// copiesVideo: the stream repackages the video as it is (original h264);
// a burned-in subtitle means converting, like any other quality.
func copiesVideo(pk playKind, p playProbe, quality string, sel playSel) bool {
	if !pk.Audio && config.GetSettingsGeneral().PlayerNoVideoTranscode {
		return true
	}

	return !pk.Audio && p.VCodec == "h264" && quality == "original" && sel.Burn < 0 &&
		sel.BurnSub == ""
}

// keyframeStart is where a repackaged stream asked to start at t begins:
// copied video can only start at a keyframe, so the stream starts at the
// keyframe at or before t, audio included. Started at t instead, the audio
// begins later than the video, the MP4 marks that gap as one long first
// audio frame, and browsers play the audio that much early (1-3 s).
func keyframeStart(ctx context.Context, path string, t float64) float64 {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	// ffprobe seeks like ffmpeg (to the keyframe before t) and lists the
	// video packets from there.
	out, err := exec.CommandContext(ctx, config.FfprobeExecutable(), "-v", "error", "-read_intervals", logger.JoinStrings(strconv.FormatFloat(t, 'f', 3, 64), "%+#50"),
		"-select_streams", "v:0", "-show_entries", "packet=pts_time,flags", "-of", "csv=p=0", path).
		Output()
	if err != nil {
		return t
	}

	for line := range strings.SplitSeq(string(out), "\n") {
		pts, flags, ok := strings.Cut(strings.TrimSpace(line), ",")
		if !ok || !strings.HasPrefix(flags, "K") {
			continue
		}

		if k, err := strconv.ParseFloat(pts, 64); err == nil && k <= t && k > t-60 {
			return k
		}

		break
	}

	return t
}

// streamStart moves the start of a repackaged stream to its keyframe
// (keyframeStart). ffmpeg gets a start 0.2 s after it: it seeks to the
// keyframe before (start - 0.13 s with B-frames), which is this one, and
// with -noaccurate_seek (ffmpegArgs) keeps the audio from there too.
func streamStart(
	ctx context.Context,
	path string,
	pk playKind,
	p playProbe,
	quality string,
	sel playSel,
	start float64,
) (shown, seek float64) {
	if start <= 0 || !copiesVideo(pk, p, quality, sel) {
		return start, start
	}

	k := keyframeStart(ctx, path, start)

	return k, k + 0.2
}

var (
	hwFailMu    sync.Mutex
	hwFailedAt  time.Time
	hwRetryWait = 10 * time.Minute
)

// playerHWAccel is the configured GPU encoding ("auto": the one found to
// work, see detectHWAccel), or "none" while it failed in the last
// hwRetryWait.
func playerHWAccel() string {
	hw := config.GetSettingsGeneral().PlayerHWAccel
	if hw == "auto" {
		hw = autoHWAccel()
	}

	if !slices.Contains(hwEncoders, hw) {
		return "none"
	}

	hwFailMu.Lock()
	defer hwFailMu.Unlock()

	if !hwFailedAt.IsZero() && time.Since(hwFailedAt) < hwRetryWait {
		return "none"
	}

	return hw
}

func markHWFailed() {
	hwFailMu.Lock()

	hwFailedAt = time.Now()
	hwFailMu.Unlock()
}

// HandlePlayerStream streams a file (/library/play/:kind/:id/stream?q=&start=).
func HandlePlayerStream(c *gin.Context) {
	streamPlayFile(c, c.DefaultQuery("q", "original"))
}

// streamPlayFile streams the file of the kind and id parameters in a
// quality ("original", a video profile, an audio bitrate).
func streamPlayFile(c *gin.Context, quality string) {
	path, pk, ok := playFileFor(c)
	if !ok {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	done, ok := streamGuard(c, c.Param("kind"), c.Param("id"))
	if !ok {
		return
	}

	defer done()

	p, err := probeMedia(c.Request.Context(), path)
	if err != nil {
		c.String(http.StatusInternalServerError, t("the file can't be read"))

		return
	}

	sel, err := selFromQuery(c, p)
	if err != nil {
		c.String(http.StatusBadRequest, err.Error())

		return
	}

	// convert=1: a Chromecast that can't decode what the browser can.
	if quality == "original" && playMode(path, pk, p) == "direct" && sel.isDefault() &&
		c.Query("convert") == "" {
		// ServeFile handles range requests, so the browser can seek.
		c.File(path)

		return
	}

	start, _ := strconv.ParseFloat(c.Query("start"), 64)
	shown, start := streamStart(c.Request.Context(), path, pk, p, quality, sel, start)

	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		c.String(http.StatusServiceUnavailable, err.Error())

		return
	}

	// A newer stream of the same player cancels this one (claimPlayerStream).
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()

	defer claimPlayerStream(c.Query("pid"), cancel)()

	if !acquireTranscodeWait(ctx, transcodeWait) {
		c.String(
			http.StatusServiceUnavailable,
			t("too many streams are converted right now (player_max_transcodes)"),
		)

		return
	}

	defer releaseTranscode()

	buf := newStreamBuffer(streamBufferBytes)

	// Cancelled: stop sending what is still buffered.
	stop := context.AfterFunc(ctx, buf.Close)
	defer stop()

	hw := playerHWAccel()

	var (
		cmd    *exec.Cmd
		stdout io.ReadCloser
		stderr *ffmpegStderr
		first  = make([]byte, 64<<10)
		n      int
	)

	// A GPU encoder that fails (no device, unsupported) ends ffmpeg before
	// any output: then the same request is served by the CPU.
	for {
		args, usedHW, err := ffmpegArgs(path, pk, p, quality, start, hw, sel)
		if err != nil {
			c.String(http.StatusBadRequest, err.Error())

			return
		}

		if !usedHW {
			hw = "none"
		}

		// Bound to the request: closing the player stops ffmpeg.
		cmd = exec.CommandContext(ctx, ffmpeg, args...)

		stdout, err = cmd.StdoutPipe()
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())

			return
		}

		stderr = &ffmpegStderr{buf: buf}
		cmd.Stderr = stderr

		if err := cmd.Start(); err != nil {
			c.String(http.StatusInternalServerError, err.Error())

			return
		}

		n, _ = io.ReadAtLeast(stdout, first, 1)
		if n > 0 || hw == "none" || ctx.Err() != nil {
			break
		}

		_ = cmd.Wait()

		markHWFailed()
		logger.Logtype("warn", 0).
			Str("hwaccel", hw).
			Str("ffmpeg", strings.TrimSpace(stderr.messages())).
			Msg("Player: GPU encoding failed, using the CPU (GPU retried in 10 minutes)")

		hw = "none"
	}

	contentType := "video/mp4"
	if (pk.Audio || p.VCodec == "") && !sel.KaraokeVideo {
		contentType = "audio/mpeg"
		if flacStream(true, p, quality, sel) {
			contentType = "audio/flac"
		}
	}

	c.Header("Content-Type", contentType)
	c.Header("Cache-Control", "no-store")
	// Where in the file the stream begins (the player's offset).
	c.Header("X-Stream-Start", strconv.FormatFloat(shown, 'f', 3, 64))
	c.Status(http.StatusOK)

	// ffmpeg writes into a buffer instead of the connection, so it keeps
	// converting ahead while the network is slow, and the backlog goes out
	// as soon as the connection is fast again.
	filled := make(chan struct{})

	go func() {
		defer close(filled)

		if _, err := buf.Write(first[:n]); err != nil {
			buf.CloseWrite(err)

			return
		}

		_, err := io.Copy(buf, stdout)
		buf.CloseWrite(err)
	}()

	_, copyErr := io.Copy(c.Writer, buf)

	// The client is gone (or got everything): stop ffmpeg if it still runs,
	// and let the reader goroutine end before Wait closes the pipe.
	buf.Close()

	if copyErr != nil {
		_ = cmd.Process.Kill()
	}

	<-filled

	waitErr := cmd.Wait()

	if speed := stderr.measured(); speed > 0 {
		conversionSpeeds.Store(speedKey(pk.Audio || p.VCodec == "", p, quality, hw), speed)
	}

	if copyErr == nil && waitErr != nil && ctx.Err() == nil {
		logger.Logtype("error", 0).
			Err(waitErr).
			Str("file", path).
			Str("ffmpeg", strings.TrimSpace(stderr.messages())).
			Msg("Player: ffmpeg failed")
		logger.Media(logger.MediaPlayer).
			Err(waitErr).
			Str("file", path).
			Str("quality", quality).
			Str("ffmpeg", strings.TrimSpace(stderr.messages())).
			Msg("stream conversion failed")
	}
}

// streamBufferBytes is how far ffmpeg may run ahead of the client.
const streamBufferBytes = 64 << 20

var errStreamClosed = errors.New("stream closed")

// streamBuffer is a bounded in-memory pipe: Write blocks while it holds max
// bytes, Read blocks while it is empty and the writer isn't done.
//
// It holds the data in fixed blocks from streamBlockPool rather than a
// bytes.Buffer: a buffer written and read at the same time keeps
// reallocating and copying (a 64 MB stream peaked at ~180 MB of heap, and
// every seek starts a new stream). Blocks are taken as the backlog grows and
// returned once sent, so memory follows the backlog and is reused across
// streams.
type streamBuffer struct {
	mu     sync.Mutex
	cond   *sync.Cond
	blocks []*[]byte // queued data; the last block may still be filling
	off    int       // read position in blocks[0]
	size   int       // bytes queued
	max    int
	full   bool  // was full at least once
	done   bool  // writer finished
	err    error // writer's error
	closed bool  // reader gone
}

const streamBlockSize = 256 << 10

var streamBlockPool = sync.Pool{New: func() any {
	b := make([]byte, 0, streamBlockSize)
	return &b
}}

func newStreamBuffer(maxBytes int) *streamBuffer {
	b := &streamBuffer{max: maxBytes}

	b.cond = sync.NewCond(&b.mu)

	return b
}

func (b *streamBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	written := 0

	for len(p) > 0 {
		for b.size >= b.max && !b.closed {
			b.full = true
			b.cond.Wait()
		}

		if b.closed {
			return written, errStreamClosed
		}

		if len(b.blocks) == 0 || len(*b.blocks[len(b.blocks)-1]) == streamBlockSize {
			blk, ok := streamBlockPool.Get().(*[]byte)
			if !ok {
				blk = new([]byte)
			}

			*blk = (*blk)[:0]
			b.blocks = append(b.blocks, blk)
		}

		last := b.blocks[len(b.blocks)-1]
		n := min(len(p), streamBlockSize-len(*last), b.max-b.size)

		*last = append(*last, p[:n]...)
		p = p[n:]

		b.size += n
		written += n

		b.cond.Broadcast()
	}

	return written, nil
}

func (b *streamBuffer) Read(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	for b.size == 0 && !b.done && !b.closed {
		b.cond.Wait()
	}

	if b.size == 0 {
		if b.err != nil {
			return 0, b.err
		}

		return 0, io.EOF
	}

	first := b.blocks[0]
	n := copy(p, (*first)[b.off:])

	b.off += n

	b.size -= n

	// A block read to its end goes back to the pool; the block the writer
	// is still filling is reused in place.
	if b.off == len(*first) {
		b.off = 0
		if len(b.blocks) > 1 || len(*first) == streamBlockSize {
			b.blocks[0] = nil
			b.blocks = b.blocks[1:]

			streamBlockPool.Put(first)
		} else {
			*first = (*first)[:0]
		}
	}

	b.cond.Broadcast()

	return n, nil
}

// CloseWrite marks the end of the data; err is passed on to the reader.
func (b *streamBuffer) CloseWrite(err error) {
	b.mu.Lock()

	b.done, b.err = true, err
	b.cond.Broadcast()
	b.mu.Unlock()
}

// Close ends the stream from the reader's side; a blocked Write returns.
func (b *streamBuffer) Close() {
	b.mu.Lock()

	b.closed = true

	for _, blk := range b.blocks {
		streamBlockPool.Put(blk)
	}

	b.blocks, b.off, b.size = nil, 0, 0
	b.cond.Broadcast()
	b.mu.Unlock()
}

// ffmpegStderr splits ffmpeg's stderr into -progress lines (key=value) and
// messages. It keeps the reported speed while ffmpeg could run freely: once
// the stream buffer was full, ffmpeg waits for the client and its speed only
// shows the playback rate.
type ffmpegStderr struct {
	buf *streamBuffer

	mu      sync.Mutex
	line    []byte
	msgs    strings.Builder
	outTime float64 // seconds converted
	speed   float64
}

func (w *ffmpegStderr) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.line = append(w.line, p...)

	for {
		i := bytes.IndexByte(w.line, '\n')
		if i < 0 {
			break
		}

		w.handle(strings.TrimSpace(string(w.line[:i])))

		w.line = w.line[i+1:]
	}

	return len(p), nil
}

func (w *ffmpegStderr) handle(line string) {
	key, value, ok := strings.Cut(line, "=")
	if !ok || strings.ContainsAny(key, " \t") || strings.Contains(value, " ") {
		if line != "" && w.msgs.Len() < 4096 {
			w.msgs.WriteString(line)
			w.msgs.WriteString("\n")
		}

		return
	}

	switch key {
	case "out_time_us":
		if us, err := strconv.ParseInt(value, 10, 64); err == nil {
			w.outTime = float64(us) / 1e6
		}

	case "speed":
		// The first seconds are dominated by the start-up; a full buffer
		// means ffmpeg was held back by the client.
		if v, err := strconv.ParseFloat(
			strings.TrimSuffix(value, "x"),
			64,
		); err == nil && w.outTime >= 10 &&
			!w.buf.wasFull() {
			w.speed = v
		}
	}
}

func (w *ffmpegStderr) messages() string {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.msgs.String()
}

// measured is the conversion speed, 0 when it couldn't be measured.
func (w *ffmpegStderr) measured() float64 {
	w.mu.Lock()
	defer w.mu.Unlock()

	return w.speed
}

// speedTestBlock is incompressible data for the player's connection test.
var speedTestBlock = func() []byte {
	b := make([]byte, 1<<20)

	_, _ = rand.Read(b)

	return b
}()

// HandlePlayerSpeedTest sends kb kilobytes of random data
// (/library/play/speedtest?kb=), so the player can measure the
// connection and mark the qualities that play without stalls.
func HandlePlayerSpeedTest(c *gin.Context) {
	kb, _ := strconv.Atoi(c.Query("kb"))

	kb = min(max(kb, 64), 32<<10)

	// Within the total bandwidth: the result is what a stream would get now.
	done, _ := streamGuard(c, "speedtest", "")
	defer done()

	c.Header("Content-Type", "application/octet-stream")
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Length", strconv.Itoa(kb<<10))
	c.Status(http.StatusOK)

	for left := kb << 10; left > 0; {
		n := min(left, len(speedTestBlock))
		if _, err := c.Writer.Write(speedTestBlock[:n]); err != nil {
			return
		}

		left -= n
	}
}

func (b *streamBuffer) wasFull() bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.full
}

// bookPart is one file of a multi-part audiobook on the book's timeline.
type bookPart struct {
	ID       uint    `json:"id"`
	Start    float64 `json:"start"`
	Duration float64 `json:"duration"`
}

// HandlePlayerBook lays the given audiobook files end to end
// (/library/play/book?ids=1,2,3, in playing order) and returns the
// book's chapters on that timeline, so the player shows one timeline and
// chapter list across all parts.
func HandlePlayerBook(c *gin.Context) {
	var ids []uint

	items := strings.Split(c.Query("ids"), ",")
	for itemIndex := range items {
		f := items[itemIndex]
		if n, err := strconv.ParseUint(
			strings.TrimSpace(f),
			10,
			64,
		); err == nil &&
			len(ids) < 1000 {
			ids = append(ids, uint(n))
		}
	}

	if acc := accessOf(c); !acc.Admin() {
		ak := libKindByType("audiobook")
		for idIndex := range ids {
			if !acc.allowsFile(ak, &ids[idIndex]) {
				ids = nil
				break
			}
		}
	}

	if len(ids) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "no files"})

		return
	}

	parts := make([]bookPart, len(ids))

	// The first probe of a long book takes a moment; four at a time.
	var wg sync.WaitGroup

	sem := make(chan struct{}, 4)

	for idIndex2, id := range ids {
		parts[idIndex2].ID = id

		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			loc := database.Getdatarow[string](
				false,
				"SELECT location FROM audiobook_files WHERE id = ?",
				&id,
			)
			if loc == "" {
				return
			}

			if p, err := probeMedia(c.Request.Context(), loc); err == nil {
				parts[idIndex2].Duration = p.Duration
			}
		})
	}

	wg.Wait()

	total := 0.0
	for partIndex := range parts {
		parts[partIndex].Start = total

		total += parts[partIndex].Duration
	}

	dbID := database.Getdatarow[uint](
		false,
		"SELECT dbaudiobook_id FROM audiobook_files WHERE id = ?",
		&ids[0],
	)

	chapters := make([]playChapter, 0)
	ches := database.StructscanT[struct {
		Title string `db:"title"`
		Start int64  `db:"start_time_ms"`
	}](false, 100, "SELECT COALESCE(title, '') AS title, COALESCE(start_time_ms, 0) AS start_time_ms FROM dbaudiobook_chapters WHERE dbaudiobook_id = ? ORDER BY position, chapter_number", &dbID)

	for chIndex := range ches {
		ch := ches[chIndex]
		if start := float64(ch.Start) / 1000; start < total {
			chapters = append(chapters, playChapter{Title: ch.Title, Start: start})
		}
	}

	c.JSON(http.StatusOK, gin.H{"parts": parts, "chapters": chapters, "duration": total})
}

// ---- HLS for Apple's WebKit ----
// iPhones and iPads (every browser there is WebKit) and Safari only play
// video they can fetch with byte ranges, which a stream converted on the fly
// can't offer. For them ffmpeg writes an HLS event playlist with 4 s
// segments into hlsRoot, which WebKit plays natively and can seek in.
// Audio stays a plain MP3 stream, which WebKit plays.

const (
	hlsIdle    = 3 * time.Minute // a session nobody asks for is stopped and deleted
	hlsSegment = 4               // seconds
)

var hlsFileRe = regexp.MustCompile(`^(index\.m3u8|seg\d{5}\.ts)$`)

type hlsSession struct {
	shareID uint
	owner   string // library account or the share's stream identity
	kind    string // the file it converts (player kind and id)
	id      string
	dir     string
	cancel  context.CancelFunc
	done    chan struct{}
	last    atomic.Int64 // unix seconds of the last request
}

var (
	hlsSessions sync.Map // id -> *hlsSession
	hlsJanitor  sync.Once
)

// hlsRoot is next to the cover cache (a mapped volume in Docker, not the
// container's /tmp).
func hlsRoot() string {
	// A subfolder of its own: the janitor empties it on every start.
	if dir := config.GetSettingsGeneral().PlayerTranscodeDir; dir != "" {
		return filepath.Join(filepath.Clean(dir), "gmd-hls")
	}

	return filepath.Join(filepath.Dir(filepath.Clean(coverCacheDir())), "hls")
}

// hlsArgs turns the stream arguments into an HLS conversion into dir.
func hlsArgs(
	path string,
	pk playKind,
	p playProbe,
	quality string,
	start float64,
	hw, dir string,
	sel playSel,
) ([]string, bool, error) {
	args, usedHW, err := ffmpegArgs(path, pk, p, quality, start, hw, sel)
	if err != nil {
		return nil, false, err
	}

	// Drop the fragmented MP4 output (-f mp4 -movflags ... pipe:1).
	args = args[:len(args)-5]

	// Read the file at twice real time after a minute's head start: the
	// segments stay on disk, so converting far ahead only fills the disk.
	if i := slices.Index(args, "-i"); i >= 0 {
		args = slices.Insert(args, i, "-readrate", "2", "-readrate_initial_burst", "60")
	}

	// Converted video gets a keyframe at every segment start.
	if !slices.Contains(args, "copy") {
		args = append(
			args,
			"-force_key_frames",
			logger.JoinStrings("expr:gte(t,n_forced*", strconv.Itoa(hlsSegment), ")"),
		)
	}

	return append(
		args,
		"-f",
		"hls",
		"-hls_time",
		strconv.Itoa(hlsSegment),
		"-hls_playlist_type",
		"event",
		"-hls_segment_type",
		"mpegts",
		"-hls_segment_filename",
		filepath.Join(dir, "seg%05d.ts"),
		filepath.Join(dir, "index.m3u8"),
	), usedHW, nil
}

func hlsStop(id string) {
	v, ok := hlsSessions.LoadAndDelete(id)
	if !ok {
		return
	}

	s, ok := v.(*hlsSession)
	if !ok {
		return
	}

	s.cancel()
	<-s.done
	os.RemoveAll(s.dir)
}

// hlsStartJanitor removes what an earlier run left and then stops idle
// sessions.
func hlsStartJanitor() {
	hlsJanitor.Do(func() {
		os.RemoveAll(hlsRoot())

		go func() {
			for range time.Tick(30 * time.Second) {
				hlsSessions.Range(func(k, v any) bool {
					if time.Since(time.Unix(v.(*hlsSession).last.Load(), 0)) > hlsIdle {
						hlsStop(k.(string))
					}

					return true
				})
			}
		}()
	})
}

// hlsPlaylistReady waits until the playlist lists a segment, or ffmpeg ended.
func hlsPlaylistReady(dir string, done <-chan struct{}) bool {
	deadline := time.After(45 * time.Second)

	for {
		if b, err := os.ReadFile(
			filepath.Join(dir, "index.m3u8"),
		); err == nil &&
			strings.Contains(string(b), "#EXTINF") {
			return true
		}

		select {
		case <-done:
			b, err := os.ReadFile(filepath.Join(dir, "index.m3u8"))
			return err == nil && strings.Contains(string(b), "#EXTINF")

		case <-deadline:
			return false
		case <-time.After(150 * time.Millisecond):
		}
	}
}

// HandlePlayerHLSStart starts an HLS conversion of a video
// (/library/play/:kind/:id/hls?q=&start=&prev=) and returns the
// playlist URL once the first segment is ready; prev stops the session the
// player used before. direct=1 (the photo viewer): a file browsers play as
// it is isn't converted, the answer is {"direct": true}.
func HandlePlayerHLSStart(c *gin.Context) {
	path, pk, ok := playFileFor(c)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": t("file not found")})

		return
	}

	if prev := c.Query("prev"); prev != "" && hlsOwnedBy(c, prev) {
		hlsStop(prev)
	}

	if streamBlocked(accessOf(c).Name, c.Param("kind"), c.Param("id")) {
		c.JSON(http.StatusGone, gin.H{"error": t("stopped by an admin")})

		return
	}

	p, err := probeMedia(c.Request.Context(), path)
	if err != nil || pk.Audio || p.VCodec == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("no video to convert")})

		return
	}

	if c.Query("direct") == "1" && playMode(path, pk, p) == "direct" {
		c.JSON(http.StatusOK, gin.H{"direct": true})

		return
	}

	quality := c.DefaultQuery("q", "original")
	start, _ := strconv.ParseFloat(c.Query("start"), 64)

	sel, err := selFromQuery(c, p)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})

		return
	}

	shareID := uint(0)
	base := "/library/play/hls/"

	if p := currentSharePlayback(c); p != nil {
		shareID = p.link.ID
		base = logger.JoinStrings(p.base, "/player/segment/")
	}

	id, shown, status, err := startHLS(
		c.Request.Context(),
		accessOf(c).Name,
		c.Param("kind"),
		c.Param("id"),
		path,
		pk,
		p,
		quality,
		start,
		sel,
		shareID,
	)
	if err != nil {
		c.JSON(status, gin.H{"error": err.Error()})

		return
	}

	c.JSON(
		http.StatusOK,
		gin.H{
			"session": id,
			"url":     logger.JoinStrings(base, id, "/index.m3u8"),
			"start":   shown,
		},
	)
}

// startHLS starts an HLS conversion of a file for an account (kind and id
// name the file for Now Playing and the admin's stop); it returns the
// session, the position it really starts at, and the HTTP status of an
// error.
func startHLS(
	ctx context.Context,
	owner, kind, fileID, path string,
	pk playKind,
	p playProbe,
	quality string,
	start float64,
	sel playSel,
	shareID uint,
) (string, float64, int, error) {
	ffmpeg, err := tags.ResolveFFmpeg()
	if err != nil {
		return "", 0, http.StatusServiceUnavailable, err
	}

	hlsStartJanitor()

	shown, start := streamStart(ctx, path, pk, p, quality, sel, start)

	if !acquireTranscode() {
		return "", 0, http.StatusServiceUnavailable, errors.New(
			t("too many streams are converted right now (player_max_transcodes)"),
		)
	}

	idBytes := make([]byte, 12)

	_, _ = rand.Read(idBytes)

	id := hex.EncodeToString(idBytes)
	dir := filepath.Join(hlsRoot(), id)

	if err := os.MkdirAll(dir, 0o755); err != nil {
		releaseTranscode()

		return "", 0, http.StatusInternalServerError, err
	}

	hw := playerHWAccel()

	// Like the stream: a GPU encoder that fails before the first segment is
	// replaced by the CPU.
	for {
		args, usedHW, err := hlsArgs(path, pk, p, quality, start, hw, dir, sel)
		if err != nil {
			releaseTranscode()
			os.RemoveAll(dir)

			return "", 0, http.StatusBadRequest, err
		}

		if !usedHW {
			hw = "none"
		}

		ctx, cancel := context.WithCancel(context.Background())
		cmd := exec.CommandContext(ctx, ffmpeg, args...)
		stderr := &ffmpegStderr{buf: newStreamBuffer(1)}

		cmd.Stderr = stderr

		if err := cmd.Start(); err != nil {
			cancel()
			releaseTranscode()
			os.RemoveAll(dir)

			return "", 0, http.StatusInternalServerError, err
		}

		s := &hlsSession{
			shareID: shareID,
			owner:   owner,
			kind:    kind,
			id:      fileID,
			dir:     dir,
			cancel:  cancel,
			done:    make(chan struct{}),
		}
		s.last.Store(time.Now().Unix())

		go func() {
			waitErr := cmd.Wait()
			if waitErr != nil && ctx.Err() == nil {
				logger.Logtype("error", 0).
					Err(waitErr).
					Str("file", path).
					Str("ffmpeg", strings.TrimSpace(stderr.messages())).
					Msg("Player: HLS conversion failed")
				logger.Media(logger.MediaPlayer).
					Err(waitErr).
					Str("file", path).
					Str("ffmpeg", strings.TrimSpace(stderr.messages())).
					Msg("HLS conversion failed")
			}

			close(s.done)
		}()

		if hlsPlaylistReady(dir, s.done) {
			// The transcode slot is held until the session is stopped.
			go func() { <-s.done; releaseTranscode() }()

			hlsSessions.Store(id, s)

			return id, shown, http.StatusOK, nil
		}

		cancel()
		<-s.done

		if hw == "none" {
			releaseTranscode()
			os.RemoveAll(dir)

			return "", 0, http.StatusInternalServerError, errors.New(
				logger.JoinStrings(
					t("the conversion didn't start: "),
					strings.TrimSpace(stderr.messages()),
				),
			)
		}

		markHWFailed()
		logger.Logtype("warn", 0).
			Str("hwaccel", hw).
			Str("ffmpeg", strings.TrimSpace(stderr.messages())).
			Msg("Player: GPU encoding failed, using the CPU (GPU retried in 10 minutes)")

		hw = "none"

		os.RemoveAll(dir)

		_ = os.MkdirAll(dir, 0o755)
	}
}

// hlsOwnedBy checks access to the HLS session. Stopping an unknown session
// is a no-op.
func hlsOwnedBy(c *gin.Context, id string) bool {
	v, ok := hlsSessions.Load(id)
	if !ok {
		return true
	}

	acc := accessOf(c)

	session, ok := v.(*hlsSession)
	if !ok {
		return true
	}

	if p := currentSharePlayback(c); p != nil {
		return session.shareID == p.link.ID && session.kind == libPlayKinds[p.kind.Type] &&
			session.id == p.fileID()
	}

	return session.shareID == 0 && (acc.Admin() || strings.EqualFold(session.owner, acc.Name))
}

func HandlePlayerHLSFile(c *gin.Context) {
	id, file := c.Param("sid"), c.Param("file")

	if !hlsOwnedBy(c, id) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	if file == "stop" {
		hlsStop(id)
		c.Status(http.StatusNoContent)

		return
	}

	v, _ := hlsSessions.Load(id)

	s, ok := v.(*hlsSession)
	if !ok || !hlsFileRe.MatchString(file) {
		c.AbortWithStatus(http.StatusNotFound)

		return
	}

	s.last.Store(time.Now().Unix())

	done, ok := streamGuard(c, s.kind, s.id)
	if !ok {
		return
	}

	defer done()

	if file == "index.m3u8" {
		c.Header("Content-Type", "application/vnd.apple.mpegurl")
		c.Header("Cache-Control", "no-store")
	} else {
		c.Header("Content-Type", "video/mp2t")
	}

	c.File(filepath.Join(s.dir, file))
}
