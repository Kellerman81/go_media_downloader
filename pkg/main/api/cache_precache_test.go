package api

import (
	"bytes"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
)

func TestPrecacheMediaForm(t *testing.T) {
	for mediaType, want := range map[string][]string{
		"movies":     {config.PrecacheCovers, config.PrecacheSprites, config.PrecacheSubtitles},
		"series":     {config.PrecacheCovers, config.PrecacheSprites, config.PrecacheSubtitles},
		"music":      {config.PrecacheCovers, config.PrecacheKaraoke},
		"audiobooks": {config.PrecacheCovers},
		"books":      {config.PrecacheCovers},
		"comics":     {config.PrecacheCovers},
		"pictures":   {config.PrecachePhotos},
		"games":      {config.PrecacheGameCover},
	} {
		options := precacheCacheOptions(mediaType)
		var ordered []string
		for optionIndex2 := range options {
			option := options[optionIndex2]
			ordered = append(ordered, option.Value.(string))
		}
		slices.Sort(ordered)
		if !slices.Equal(ordered, want) {
			t.Errorf("%s options = %v, want %v", mediaType, ordered, want)
		}

		form := url.Values{
			"media_main_" + mediaType + "_0_Name": {"Test"},
			"media_main_" + mediaType + "_0_Precache": append(
				[]string{"", "hls", "invalid"},
				want...),
		}
		cfg, err := parseMediaTypeConfig(newFormContext(t, form), mediaType, "0")
		if err != nil || !slices.Equal(cfg.Precache, want) {
			t.Errorf("%s submitted precache = %v, %v", mediaType, cfg.Precache, err)
		}
		var html strings.Builder
		if err := renderMediaForm(mediaType, 0, &cfg, "").Render(&html); err != nil {
			t.Fatal(err)
		}
		for optionIndex := range options {
			option := options[optionIndex]
			label := option.Label
			if !strings.Contains(html.String(), label) {
				t.Errorf("%s form missing label %q", mediaType, label)
			}
		}

		form.Set("media_main_"+mediaType+"_0_Precache", "")
		cfg, err = parseMediaTypeConfig(newFormContext(t, form), mediaType, "0")
		if err != nil || len(cfg.Precache) != 0 {
			t.Errorf("%s clear precache = %v, %v", mediaType, cfg.Precache, err)
		}
	}
}

func TestPrecacheMediaFiles(t *testing.T) {
	binaries := []string{"ffmpeg", "ffprobe"}
	for binaryIndex := range binaries {
		binary := binaries[binaryIndex]
		if _, err := exec.LookPath(binary); err != nil {
			t.Skipf("%s unavailable", binary)
		}
	}

	root := t.TempDir()
	cache := filepath.Join(root, "covers")
	sub := filepath.Join(root, "selected.en.srt")
	if err := os.WriteFile(
		sub,
		[]byte("1\n00:00:00,000 --> 00:00:01,000\nHello\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	ffmpeg := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(
			t.Context(),
			"ffmpeg",
			append(
				[]string{
					"-hide_banner",
					"-loglevel",
					"error",
					"-filter_threads",
					"1",
					"-threads",
					"1",
				},
				args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("make media fixture: %v: %s", err, out)
		}
	}
	selected, unselected := filepath.Join(
		root,
		"selected.mkv",
	), filepath.Join(
		root,
		"unselected.mkv",
	)
	ffmpeg("-f", "lavfi", "-i", "testsrc2=size=160x90:rate=25:duration=2", "-i", sub,
		"-c:v", "mpeg4", "-threads", "1", "-c:s", "srt", selected)
	data, err := os.ReadFile(selected)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unselected, data, 0o600); err != nil {
		t.Fatal(err)
	}

	song := filepath.Join(root, "song.wav")
	ffmpeg("-f", "lavfi", "-i", "sine=frequency=440:duration=1", song)
	var separations atomic.Int32
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, _, err := r.FormFile("file")
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer f.Close()
		defer r.MultipartForm.RemoveAll()
		separations.Add(1)
		_, _ = io.Copy(w, f)
	}))
	t.Cleanup(service.Close)

	var img bytes.Buffer
	if err := png.Encode(&img, image.NewGray(image.Rect(0, 0, 512, 512))); err != nil {
		t.Fatal(err)
	}
	picture := filepath.Join(root, "cover.png")
	if err := os.WriteFile(picture, img.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	movies := append(mediaGroup("Selected"), mediaGroup("Other")...)
	// A second list: the queries take one placeholder per list name.
	movies[0].Lists = append(movies[0].Lists, config.MediaListsConfig{
		Name: "Selected Extra", TemplateList: "listA", TemplateQuality: "HD", Enabled: true,
	})
	movies[0].Precache = []string{
		config.PrecacheCovers,
		config.PrecacheSprites,
		config.PrecacheSubtitles,
	}
	music := mediaGroup("Songs")
	music[0].Precache = []string{config.PrecacheKaraoke}
	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			LibrarySettings: config.LibrarySettings{
				CoverCacheDir:        cache,
				KaraokeSeparationURL: service.URL,
			},
		},
		Media: config.MediaConfig{
			Movies: movies,
			Music:  music,
			Pictures: []config.MediaTypeConfig{
				{
					Name:     "Photos",
					Precache: []string{config.PrecachePhotos},
					Data:     []config.MediaDataConfig{{TemplatePath: "alpha"}},
				},
			},
			Games: []config.MediaTypeConfig{
				{
					Name:     "Games",
					Precache: []string{config.PrecacheGameCover},
					Data:     []config.MediaDataConfig{{TemplatePath: "alpha"}},
				},
			},
		},
	})

	items := []struct {
		query string
		args  []any
	}{
		{"INSERT INTO dbmovies (id, title) VALUES (1, 'Selected'), (2, 'Other')", nil},
		{
			"INSERT INTO movies (id, dbmovie_id, listname) VALUES (1, 1, 'Selected List'), (2, 2, 'Other List')",
			nil,
		},
		{
			"INSERT INTO movie_files (id, movie_id, dbmovie_id, location) VALUES (1, 1, 1, ?), (2, 2, 2, ?)",
			[]any{selected, unselected},
		},
		{"INSERT INTO dbalbums (id, title) VALUES (1, 'Album')", nil},
		{"INSERT INTO albums (id, dbalbum_id, listname) VALUES (1, 1, 'Songs List')", nil},
		{
			"INSERT INTO album_files (id, album_id, dbalbum_id, location, dbtrack_id) VALUES (1, 1, 1, ?, NULL)",
			[]any{song},
		},
		{
			"INSERT INTO pictures (id, media_group, location, file_size) VALUES (1, 'Photos', ?, 16777216)",
			[]any{picture},
		},
		{"INSERT INTO picture_faces (id, picture_id, box) VALUES (1, 1, '0.2,0.2,0.8,0.8')", nil},
		{
			"INSERT INTO games (id, media_group, system, title, location, cover) VALUES (1, 'Games', 'nes', 'Game', 'game.nes', ?)",
			[]any{picture},
		},
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if _, err := database.Getdb(false).Exec(q.query, q.args...); err != nil {
			t.Fatal(err)
		}
	}

	if err := precacheMediaFiles(t.Context()); err != nil {
		t.Fatal(err)
	}

	stat := func(path string) os.FileInfo {
		t.Helper()
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}
	sprite := filepath.Join(spriteCacheDir(), spriteName(selected, stat(selected).ModTime()))
	spriteTime := stat(sprite).ModTime()
	f, err := os.Open(sprite)
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := image.DecodeConfig(f)
	f.Close()
	if err != nil || cfg.Width != spriteW*spriteCols || cfg.Height != spriteH*spriteRows {
		t.Fatalf("sprite has size %dx%d: %v", cfg.Width, cfg.Height, err)
	}

	sources := []string{selected, sub}
	for sourceIndex := range sources {
		source := sources[sourceIndex]
		stat(filepath.Join(subCacheDir(), subCacheName(source, stat(source).ModTime(), "0:s:0")))
	}
	stat(karaokeStemPath(song))
	pic, err := database.GetPicture(new(uint(1)))
	if err != nil {
		t.Fatal(err)
	}
	values := []string{
		photos.ThumbPath(pic, photos.SizeGrid), photos.ThumbPath(pic, photos.SizeView),
		filepath.Join(photos.CacheDir(), "faces", "1.webp"),
	}
	for valueIndex := range values {
		path := values[valueIndex]
		stat(path)
	}
	patterns := []string{
		filepath.Join(cache, "movie-1.jpg"), filepath.Join(root, "gamecovers", "*", "1-*.webp"),
	}
	for patternIndex := range patterns {
		pattern := patterns[patternIndex]
		if paths, err := filepath.Glob(pattern); err != nil || len(paths) != 1 {
			t.Errorf("cache matching %s: %v, %v", pattern, paths, err)
		}
	}

	if err := precacheMediaFiles(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !stat(sprite).ModTime().Equal(spriteTime) || separations.Load() != 1 {
		t.Error("second run regenerated a warm cache")
	}
	if _, err := os.Stat(
		filepath.Join(spriteCacheDir(), spriteName(unselected, stat(unselected).ModTime())),
	); !os.IsNotExist(
		err,
	) {
		t.Errorf("unselected movie sprite: %v", err)
	}
}

// TestPrecacheRestart: "Empty and rebuild" sets the cursors of a kind (and
// of the tasks filling the same folder) back; the others go on.
func TestPrecacheRestart(t *testing.T) {
	tasks := []precacheTask{
		{key: "m\x00" + config.PrecacheCovers, kind: config.PrecacheCovers},
		{key: "s\x00" + precacheEpisodeThumbs, kind: precacheEpisodeThumbs},
		{key: "m\x00" + config.PrecacheSprites, kind: config.PrecacheSprites},
		{key: "p\x00" + precachePhotoFaces, kind: precachePhotoFaces},
	}
	last := map[string]uint64{
		tasks[0].key: 40,
		tasks[1].key: 50,
		tasks[2].key: 60,
		tasks[3].key: 70,
		"gone":       1,
	}

	restartPrecache(config.PrecacheCovers)

	restart := takePrecacheRestarts()
	if len(takePrecacheRestarts()) != 0 {
		t.Fatal("restarts not forgotten")
	}

	got := precacheCursors(tasks, last, restart)
	want := map[string]uint64{tasks[0].key: 0, tasks[1].key: 0, tasks[2].key: 60, tasks[3].key: 70}

	if _, ok := got["gone"]; ok {
		t.Error("cursor of a removed task kept")
	}

	for wantKey, v := range want {
		if got[wantKey] != v {
			t.Errorf("%q: %d, want %d", wantKey, got[wantKey], v)
		}
	}
}
