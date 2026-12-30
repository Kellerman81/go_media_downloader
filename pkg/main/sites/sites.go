// Package sites searches external sites ([[sites]]) and downloads from them
// with yt-dlp into a media group's import folder. A site is either searched
// by yt-dlp itself (a search URL with {query}) or is a music catalog
// (iTunes, Deezer, Spotify) that gives the metadata, with the audio then
// searched by yt-dlp (audio_search) and tagged with it. yt-dlp refuses DRM
// protected streams, and nothing here asks it otherwise.
package sites

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/deezer"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/itunes"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/spotify"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/tags"
)

// Result is a search hit: a video or track of the site, or a catalog
// track (Artist, Album, ... set, URL empty).
type Result struct {
	URL      string `json:"url,omitempty"`
	Title    string `json:"title"`
	By       string `json:"by,omitempty"` // channel, uploader or artist
	Thumb    string `json:"thumb,omitempty"`
	Duration int    `json:"duration,omitempty"` // seconds

	Artist string `json:"artist,omitempty"`
	Album  string `json:"album,omitempty"`
	Year   int    `json:"year,omitempty"`
	Track  int    `json:"track,omitempty"`
	Disc   int    `json:"disc,omitempty"`
	Genre  string `json:"genre,omitempty"`

	// Name: the file and folder name of a video or audio download (the
	// Library's entry, "Title (Year)"), so the import finds what it is.
	Name string `json:"-"`

	// Short: shorter than the length searched for (MinLength).
	Short bool `json:"short,omitempty"`
}

// MinLength is the shortest result that can be the whole entry: 70 % of
// its length (seconds), else an hour for a movie site. 0: no limit.
func MinLength(s *config.SiteConfig, length int) int {
	if length > 0 {
		return length * 7 / 10
	}

	if s.Metadata == "" && (s.MediaType == "" || s.MediaType == "movie") {
		return 3600
	}

	return 0
}

// MoveShort marks the results with a known duration below minimum as
// Short and moves them behind the others, keeping the site's order
// within both. Trailers, reviews and clips go down that way.
func MoveShort(res []Result, minimum int) {
	if minimum <= 0 {
		return
	}

	for i := range res {
		res[i].Short = res[i].Duration > 0 && res[i].Duration < minimum
	}

	slices.SortStableFunc(res, func(a, b Result) int {
		switch {
		case a.Short == b.Short:
			return 0
		case a.Short:
			return 1
		}

		return -1
	})
}

var (
	ErrNoImport  = errors.New("the media group has no import folder (data_import)")
	ErrNoGroup   = errors.New("the site's media group doesn't exist")
	ErrBadResult = errors.New("nothing to download")
)

// Find is the site of that name (nil: none).
func Find(name string) *config.SiteConfig {
	items := config.GetSettingsSiteAll()
	for i := range items {
		if strings.EqualFold(items[i].Name, name) {
			return &items[i]
		}
	}

	return nil
}

// Group is the site's media group and its first import folder.
func Group(s *config.SiteConfig) (*config.MediaTypeConfig, string, error) {
	cfgp := config.GetSettingsMedia(logger.JoinStrings(config.SiteGroupPrefix[s.MediaType], s.MediaGroup))
	if cfgp == nil {
		return nil, "", ErrNoGroup
	}

	for i := range cfgp.DataImport {
		if p := cfgp.DataImport[i].CfgPath; p != nil && p.Path != "" {
			return cfgp, p.Path, nil
		}
	}

	return cfgp, "", ErrNoImport
}

func ytdlp() string {
	if g := config.GetSettingsGeneral(); g != nil && g.YtdlpPath != "" {
		return g.YtdlpPath
	}

	return "yt-dlp"
}

// run calls yt-dlp; the target always comes after "--", so a search text
// or URL can't pass options.
func run(ctx context.Context, s *config.SiteConfig, args []string, target string) ([]byte, error) {
	progress := progressFunc(ctx)

	all := make([]string, 0, len(args)+len(s.Args)+len(progressArgs)+11)

	all = append(all, "--ignore-config", "--no-warnings")

	if progress != nil {
		all = append(all, progressArgs...)
	} else {
		all = append(all, "--no-progress")
	}

	all = append(all, loginArgs(s)...)
	all = append(all, args...)
	// The extra arguments come last: an advanced setting there wins.
	all = append(all, s.Args...)
	all = append(all, "--", target)

	cmd := exec.CommandContext(ctx, ytdlp(), all...)

	var (
		stdout, stderr bytes.Buffer
		pw             *progressWriter
	)

	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	if progress != nil {
		pw = &progressWriter{fn: progress}
		cmd.Stdout = pw
	}

	err := cmd.Run()

	out := stdout.Bytes()
	if pw != nil {
		pw.flush()

		out = pw.out.Bytes()
	}

	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if i := strings.LastIndex(msg, "ERROR:"); i >= 0 {
			msg = msg[i:]
		}

		if len(msg) > 500 {
			msg = msg[len(msg)-500:]
		}

		return out, fmt.Errorf("yt-dlp: %w: %s", err, msg)
	}

	return out, nil
}

// loginArgs are the site's login: a cookies file, an account.
func loginArgs(s *config.SiteConfig) []string {
	var out []string

	if s.CookiesFile != "" {
		out = append(out, "--cookies", s.CookiesFile)
	}

	if s.Username != "" {
		out = append(out, "--username", s.Username, "--password", s.Password)
	}

	return out
}

// videoCodecSort are yt-dlp's -S names of the video_codec choices.
var videoCodecSort = map[string]string{
	"h264": "vcodec:h264",
	"h265": "vcodec:h265",
	"vp9":  "vcodec:vp9",
	"av1":  "vcodec:av01",
}

// videoArgs are the format, sound track, file type and subtitle arguments
// of a video download.
func videoArgs(s *config.SiteConfig) []string {
	var sorts []string

	if s.MaxResolution > 0 {
		sorts = append(sorts, logger.JoinStrings("res:", strconv.Itoa(s.MaxResolution)))
	}

	if v := videoCodecSort[s.VideoCodec]; v != "" {
		sorts = append(sorts, v)
	}

	if s.AudioCodec != "" {
		sorts = append(sorts, logger.JoinStrings("acodec:", s.AudioCodec))
	}

	container := cmp.Or(s.Container, "mkv")
	if container == "mp4" {
		sorts = append(sorts, "ext:mp4:m4a")
	}

	var args []string

	if len(sorts) > 0 {
		args = append(args, "-S", logger.JoinStringsSep(sorts, ","))
	}

	format := s.Format

	switch {
	case format != "":
	case s.AudioTracks == "languages" && len(s.AudioLanguages) > 0:
		format = languagesFormat(s.AudioLanguages)

		args = append(args, "--audio-multistreams")

	case s.AudioTracks == "language" && len(s.AudioLanguages) > 0:
		alts := make([]string, 0, len(s.AudioLanguages)+1)
		for i := range s.AudioLanguages {
			alts = append(
				alts,
				logger.JoinStrings(
					"bv*+ba[language^=",
					strings.TrimSpace(s.AudioLanguages[i]),
					"]",
				),
			)
		}

		format = logger.JoinStrings(logger.JoinStringsSep(alts, "/"), "/bv*+ba/b")

	default:
		format = "bv*+ba/b"
	}

	args = append(
		args,
		"-f",
		format,
		"--merge-output-format",
		container,
		"--remux-video",
		container,
		"--embed-metadata",
	)

	switch s.Subtitles {
	case "none":
	case "languages":
		langs := make([]string, 0, len(s.SubtitleLanguages))
		for i := range s.SubtitleLanguages {
			if l := strings.TrimSpace(s.SubtitleLanguages[i]); l != "" {
				langs = append(langs, logger.JoinStrings(l, ".*"))
			}
		}

		if len(langs) > 0 {
			args = append(
				args,
				"--write-subs",
				"--embed-subs",
				"--sub-langs",
				logger.JoinStringsSep(langs, ","),
			)
		}

	default:
		args = append(args, "--write-subs", "--embed-subs", "--sub-langs", "all,-live_chat")
	}

	if s.AutoSubtitles && s.Subtitles != "none" {
		args = append(args, "--write-auto-subs")
	}

	// The main track's language is what the uploader claims (a dubbed
	// re-upload says hi, an English one often nothing true): it is marked
	// unknown, so the import's allowed_languages and detect_audio_language
	// decide, not the tag. Chosen tracks keep the language they were
	// chosen by.
	if s.AudioTracks == "" {
		args = append(args, "--postprocessor-args", "Metadata+ffmpeg_o:-metadata:s:a language=und")
	}

	return args
}

// maxTrackLanguages caps audio_tracks = languages: the format tries every
// combination of them.
const maxTrackLanguages = 4

// languagesFormat downloads a track of each language the video has: the
// combinations of the languages, the most first, in their order, then the
// main track.
func languagesFormat(languages []string) string {
	langs := make([]string, 0, maxTrackLanguages)
	for i := range languages {
		if l := strings.TrimSpace(languages[i]); l != "" && len(langs) < maxTrackLanguages {
			langs = append(langs, l)
		}
	}

	var alts []string

	for size := len(langs); size > 0; size-- {
		for mask := (1 << len(langs)) - 1; mask > 0; mask-- {
			if bits.OnesCount(uint(mask)) != size {
				continue
			}

			parts := []string{"bv*"}

			for i := range langs {
				if mask&(1<<(len(langs)-1-i)) != 0 {
					parts = append(parts, logger.JoinStrings("ba[language^=", langs[i], "]"))
				}
			}

			alts = append(alts, logger.JoinStringsSep(parts, "+"))
		}
	}

	return logger.JoinStrings(logger.JoinStringsSep(alts, "/"), "/bv*+ba/b")
}

// audioArgs are the format and file type arguments of a music or
// audiobook download.
func audioArgs(s *config.SiteConfig) []string {
	f := s.Format
	if f == "" {
		f = "bestaudio/best"
		if cmp.Or(s.AudioFormat, "m4a") == "m4a" {
			f = "bestaudio[ext=m4a]/bestaudio/best"
		}
	}

	args := []string{"-f", f, "-x"}
	if af := cmp.Or(s.AudioFormat, "m4a"); af != "best" {
		args = append(args, "--audio-format", af)
	}

	switch s.AudioQuality {
	case "":
	case "best":
		args = append(args, "--audio-quality", "0")
	default:
		args = append(args, "--audio-quality", s.AudioQuality)
	}

	return append(
		args,
		"--embed-metadata",
		"--postprocessor-args",
		"Metadata+ffmpeg_o:-metadata:s:a language=und",
	)
}

// fill puts values into a template; in a URL they are query-escaped.
func fill(tmpl string, values map[string]string) string {
	isURL := strings.HasPrefix(tmpl, "http://") || strings.HasPrefix(tmpl, "https://")

	pairs := make([]string, 0, len(values)*2)
	for k, v := range values {
		if isURL {
			v = url.QueryEscape(v)
		}

		pairs = append(pairs, logger.JoinStrings("{", k, "}"), v)
	}

	return strings.NewReplacer(pairs...).Replace(tmpl)
}

type searchListEntriesThumbnails struct {
	URL string `json:"url"`
}

type searchListEntries struct {
	URL        string                        `json:"url"`
	WebpageURL string                        `json:"webpage_url"`
	Title      string                        `json:"title"`
	Channel    string                        `json:"channel"`
	Uploader   string                        `json:"uploader"`
	Duration   float64                       `json:"duration"`
	Thumbnail  string                        `json:"thumbnail"`
	Thumbnails []searchListEntriesThumbnails `json:"thumbnails"`
}

// Search lists what the site (or its catalog) has for the query.
func Search(ctx context.Context, s *config.SiteConfig, query string, limit int) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}

	if s.Metadata != "" {
		return searchCatalog(ctx, s, query, limit)
	}

	out, err := run(
		ctx,
		s,
		[]string{"--flat-playlist", "-J"},
		fill(s.SearchURL, map[string]string{"query": query}),
	)
	if err != nil {
		return nil, err
	}

	var list struct {
		Entries []searchListEntries `json:"entries"`
	}

	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("yt-dlp answer: %w", err)
	}

	res := make([]Result, 0, len(list.Entries))
	for i := range list.Entries {
		e := &list.Entries[i]

		u := cmp.Or(e.WebpageURL, e.URL)
		if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
			continue
		}

		thumb := e.Thumbnail
		if thumb == "" && len(e.Thumbnails) > 0 {
			thumb = e.Thumbnails[len(e.Thumbnails)-1].URL
		}

		res = append(
			res,
			Result{
				URL:      u,
				Title:    e.Title,
				By:       cmp.Or(e.Channel, e.Uploader),
				Thumb:    thumb,
				Duration: int(e.Duration),
			},
		)
		if limit > 0 && len(res) >= limit {
			break
		}
	}

	return res, nil
}

func searchCatalog(
	ctx context.Context,
	s *config.SiteConfig,
	query string,
	limit int,
) ([]Result, error) {
	var (
		tracks []apiexternal_v2.TrackSearchResult
		err    error
	)

	switch s.Metadata {
	case "itunes":
		tracks, err = itunes.NewProvider().SearchTracks(ctx, query, limit)
	case "deezer":
		tracks, err = deezer.NewProvider().SearchTracks(ctx, query, limit)
	case "spotify":
		g := config.GetSettingsGeneral()
		if g.SpotifyClientID == "" || g.SpotifyClientSecret == "" {
			return nil, errors.New("set spotify_client_id and spotify_client_secret in [general]")
		}

		tracks, err = spotifyClient(
			g.SpotifyClientID,
			g.SpotifyClientSecret,
		).SearchTracks(ctx, query, limit)

	default:
		return nil, fmt.Errorf("unknown metadata %q", s.Metadata)
	}

	if err != nil {
		return nil, err
	}

	res := make([]Result, 0, len(tracks))
	for i := range tracks {
		t := &tracks[i]
		artist := strings.Join(t.Artists, ", ")

		res = append(res, Result{
			Title:    t.Title,
			By:       artist,
			Artist:   artist,
			Album:    t.Album,
			Year:     t.ReleaseYear,
			Track:    t.TrackNumber,
			Disc:     t.DiscNumber,
			Genre:    t.Genre,
			Thumb:    t.CoverURL,
			Duration: t.DurationMs / 1000,
		})
	}

	return res, nil
}

var spotifyCache struct {
	sync.Mutex
	id string
	p  *spotify.Provider
}

// spotifyClient keeps one client (and its token) per app.
func spotifyClient(id, secret string) *spotify.Provider {
	spotifyCache.Lock()
	defer spotifyCache.Unlock()

	if spotifyCache.p == nil || spotifyCache.id != logger.JoinStrings(id, ":", secret) {
		spotifyCache.id, spotifyCache.p = logger.JoinStrings(
			id,
			":",
			secret,
		), spotify.NewProvider(
			id,
			secret,
		)
	}

	return spotifyCache.p
}

// releaseSuffix is the part of a video's file name after the title: its
// height (when yt-dlp knows it), WEB-DL and the site as release group.
func releaseSuffix(site string) string {
	group := strings.Map(func(r rune) rune {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
			return r
		}

		return -1
	}, site)

	return logger.JoinStrings(" %(height&{}p |)sWEB-DL-", cmp.Or(group, "Web"))
}

// Info is what a video's page says beyond the search: its audio
// languages (ISO codes as the site gives them) and its best height.
type Info struct {
	Languages []string `json:"languages"`
	Height    int      `json:"height"`
}

var infoCache struct {
	mu   sync.Mutex
	list map[string]infoEntry
}

type infoEntry struct {
	at   time.Time
	info Info
}

// VideoInfo asks yt-dlp about one result (a few seconds: the page is read
// with its formats); answers are kept for an hour.
func VideoInfo(ctx context.Context, s *config.SiteConfig, u string) (Info, error) {
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return Info{}, ErrBadResult
	}

	infoCache.mu.Lock()

	if e, ok := infoCache.list[u]; ok && time.Since(e.at) < time.Hour {
		infoCache.mu.Unlock()

		return e.info, nil
	}

	infoCache.mu.Unlock()

	out, err := run(ctx, s, []string{"-J", "--no-playlist"}, u)
	if err != nil {
		return Info{}, err
	}

	info, err := parseInfo(out)
	if err != nil {
		return Info{}, err
	}

	infoCache.mu.Lock()

	if infoCache.list == nil || len(infoCache.list) > 2000 {
		infoCache.list = make(map[string]infoEntry)
	}

	infoCache.list[u] = infoEntry{at: time.Now(), info: info}
	infoCache.mu.Unlock()

	return info, nil
}

type parseInfoVFormats struct {
	Language string `json:"language"`
	Acodec   string `json:"acodec"`
	Height   int    `json:"height"`
}

// parseInfo reads yt-dlp's -J answer: the languages of the audio formats
// (else the video's), the best height.
func parseInfo(b []byte) (Info, error) {
	var v struct {
		Language string              `json:"language"`
		Height   int                 `json:"height"`
		Formats  []parseInfoVFormats `json:"formats"`
	}

	if err := json.Unmarshal(b, &v); err != nil {
		return Info{}, fmt.Errorf("yt-dlp answer: %w", err)
	}

	info := Info{Height: v.Height}

	for i := range v.Formats {
		f := &v.Formats[i]

		info.Height = max(info.Height, f.Height)

		if f.Language != "" && f.Acodec != "" && f.Acodec != "none" &&
			!slices.Contains(info.Languages, f.Language) {
			info.Languages = append(info.Languages, f.Language)
		}
	}

	if len(info.Languages) == 0 && v.Language != "" {
		info.Languages = []string{v.Language}
	}

	return info, nil
}

// safeName makes a file or folder name of a text.
func safeName(s string) string {
	s = strings.TrimSpace(s)
	logger.Path(&s, false)

	s = strings.Trim(s, ". ")
	if len(s) > 120 {
		s = strings.TrimSpace(s[:120])
	}

	return cmp.Or(s, "Unknown")
}

// Download fetches a result into the site's import folder and returns the
// files written.
func Download(ctx context.Context, s *config.SiteConfig, r *Result) ([]string, error) {
	_, dir, err := Group(s)
	if err != nil {
		return nil, err
	}

	audio := s.MediaType == "music" || s.MediaType == "audiobook"

	var args []string

	target := r.URL

	var out string

	switch {
	case r.URL == "" && s.Metadata != "" && r.Title != "":
		target = fill(cmp.Or(s.AudioSearch, "ytsearch1:{artist} - {title} audio"),
			map[string]string{"artist": r.Artist, "title": r.Title, "album": r.Album})

		name := safeName(r.Title)

		if r.Track > 0 {
			name = logger.JoinStrings(fmt.Sprintf("%02d", r.Track), " - ", name)
		}

		out = filepath.Join(
			dir,
			safeName(r.Artist),
			safeName(cmp.Or(r.Album, r.Title)),
			logger.JoinStrings(name, ".%(ext)s"),
		)

		args = append(args, "--playlist-items", "1")

	case strings.HasPrefix(r.URL, "http://") || strings.HasPrefix(r.URL, "https://"):
		args = append(args, "--no-playlist")

		// Videos are named like a release, so the import sees their
		// resolution, quality and source: "Title (2026) 1080p WEB-DL-YouTube".
		release := ""
		if !audio {
			release = releaseSuffix(s.Name)
		}

		switch {
		case r.Name != "":
			name := safeName(r.Name)

			out = filepath.Join(dir, name, logger.JoinStrings(name, release, ".%(ext)s"))

		case s.MediaType == "music":
			out = filepath.Join(dir, "%(uploader,channel|Unknown)s", "%(title)s.%(ext)s")
		default:
			out = filepath.Join(
				dir,
				"%(title)s",
				logger.JoinStrings("%(title)s [%(id)s]", release, ".%(ext)s"),
			)
		}

	default:
		return nil, ErrBadResult
	}

	if audio {
		args = append(args, audioArgs(s)...)
	} else {
		args = append(args, videoArgs(s)...)
	}

	// Relative to home, so the unfinished files go to temp: a cancelled or
	// failed download leaves no .part file for the import to find.
	rel, err := filepath.Rel(dir, out)
	if err != nil {
		return nil, err
	}

	args = append(
		args,
		"--windows-filenames",
		"-P",
		logger.JoinStrings("home:", dir),
		"-o",
		rel,
		"--print",
		"after_move:filepath",
	)

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	if tmp, err := os.MkdirTemp(dir, ".ytdlp-"); err == nil {
		defer os.RemoveAll(tmp)

		args = append(args, "-P", logger.JoinStrings("temp:", tmp))
	}

	before := folders(dir)

	stdout, err := run(ctx, s, args, target)
	if err != nil {
		// The folders yt-dlp made and left empty (the album's first).
		if d := filepath.Dir(out); d != dir {
			os.Remove(d)
		}

		for name := range folders(dir) {
			if _, ok := before[name]; !ok {
				os.Remove(filepath.Join(dir, name))
			}
		}

		return nil, err
	}

	var files []string

	for line := range strings.SplitSeq(strings.TrimSpace(string(stdout)), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			files = append(files, line)
		}
	}

	if len(files) == 0 {
		return nil, errors.New("yt-dlp downloaded nothing")
	}

	if r.URL == "" && s.Metadata != "" {
		tagTrack(ctx, r, files)
	}

	return files, nil
}

// folders are the names of the folders in dir.
func folders(dir string) map[string]struct{} {
	entries, _ := os.ReadDir(dir)
	out := make(map[string]struct{}, len(entries))

	for i := range entries {
		if entries[i].IsDir() {
			out[entries[i].Name()] = struct{}{}
		}
	}

	return out
}

// tagTrack writes the catalog's details into the audio files and puts the
// cover next to them.
func tagTrack(ctx context.Context, r *Result, files []string) {
	t := &tags.AudioTags{
		Title: r.Title, Artist: r.Artist, AlbumArtist: r.Artist, Album: r.Album, Year: r.Year,
		TrackNumber: r.Track, DiscNumber: r.Disc, Genre: r.Genre,
	}

	var cover []byte

	if r.Thumb != "" {
		cover = fetchCover(ctx, r.Thumb)
	}

	if len(cover) > 0 {
		t.CoverData, t.CoverMIME = cover, http.DetectContentType(cover)

		p := filepath.Join(filepath.Dir(files[0]), "cover.jpg")
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) && t.CoverMIME == "image/jpeg" {
			_ = os.WriteFile(p, cover, 0o644)
		}
	}

	for i := range files {
		if !tags.IsSupported(files[i]) {
			continue
		}

		if err := tags.WriteTags(ctx, files[i], t); err != nil {
			logger.Logtype("warn", 0).
				Err(err).
				Str(logger.StrFile, files[i]).
				Msg("External sites: tags not written")
		}
	}
}

// fetchCover downloads a cover picture (nil on any failure).
func fetchCover(ctx context.Context, u string) []byte {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil
	}

	return data
}

// DurationText is a duration as m:ss or h:mm:ss.
func DurationText(sec int) string {
	if sec <= 0 {
		return ""
	}

	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, sec%3600/60, sec%60)
	}

	return logger.JoinStrings(strconv.Itoa(sec/60), ":", fmt.Sprintf("%02d", sec%60))
}
