package sites

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/pelletier/go-toml/v2"
)

// fakeYtdlp is a yt-dlp stand-in: it records its arguments, lists two
// videos for a search (-J) and "downloads" by writing the -o file below
// -P home:, printing a progress line when asked for them.
const fakeYtdlp = `#!/bin/sh
printf '%s\n' "$@" > "$ARGS_FILE"
for a in "$@"; do
	if [ "$a" = "-J" ]; then
		echo '{"entries":[{"url":"https://www.youtube.com/watch?v=a1","title":"First","channel":"Chan","duration":125.0,"thumbnails":[{"url":"http://t/1"}]},{"url":"ytsearch:bad","title":"Not a page"},{"webpage_url":"https://vimeo.com/2","title":"Second","uploader":"Up"}]}'
		exit 0
	fi
done
out=""
home=""
prev=""
progress=""
for a in "$@"; do
	if [ "$prev" = "-o" ]; then out="$a"; fi
	if [ "$prev" = "-P" ]; then case "$a" in home:*) home="${a#home:}";; temp:*) [ -d "${a#temp:}" ] && echo "$a" > "$ARGS_FILE.temp";; esac; fi
	if [ "$a" = "--progress-template" ]; then progress=1; fi
	prev="$a"
done
if [ -n "$progress" ]; then echo "GMDPROG  50.0%|1.00MiB/s|00:01|5|10"; fi
f=$(echo "$out" | sed -e 's/%(ext)s/m4a/' -e 's/%(title)s/Video/g' -e 's/%(id)s/a1/' -e 's/%(height\&{}p |)s/1080p /' -e "s/%(uploader,channel|Unknown)s/${UPLOADER:-Chan}/")
f="$home/$f"
mkdir -p "$(dirname "$f")"
if [ -n "$FAIL" ]; then echo "ERROR: [youtube] a1: This video is DRM protected" >&2; exit 1; fi
echo data > "$f"
echo "$f"
`

func setup(t *testing.T) (dir, argsFile string) {
	t.Helper()

	tmp := t.TempDir()
	bin := filepath.Join(tmp, "yt-dlp")

	if err := os.WriteFile(bin, []byte(fakeYtdlp), 0o755); err != nil {
		t.Fatal(err)
	}

	argsFile = filepath.Join(tmp, "args.txt")
	t.Setenv("ARGS_FILE", argsFile)

	dir = filepath.Join(tmp, "import")

	cfg := config.MainConfig{
		General: config.GeneralConfig{ExternalTools: config.ExternalTools{YtdlpPath: bin}},
		Paths:   []config.PathsConfig{{Name: "imp", Path: dir}},
		Media: config.MediaConfig{
			Music: []config.MediaTypeConfig{
				{
					Name:       "Music",
					Data:       []config.MediaDataConfig{{TemplatePath: "imp"}},
					DataImport: []config.MediaDataImportConfig{{TemplatePath: "imp"}},
				},
			},
			Movies: []config.MediaTypeConfig{
				{Name: "EN", Data: []config.MediaDataConfig{{TemplatePath: "imp"}}},
				{
					Name:       "Web",
					Data:       []config.MediaDataConfig{{TemplatePath: "imp"}},
					DataImport: []config.MediaDataImportConfig{{TemplatePath: "imp"}},
				},
			},
		},
		Sites: []config.SiteConfig{
			{
				Name:       "Tube",
				SearchURL:  "ytsearch20:{query}",
				MediaType:  "music",
				MediaGroup: "Music",
			},
			{
				Name:       "Vids",
				SearchURL:  "https://example.org/s?q={query}",
				MediaType:  "movie",
				MediaGroup: "EN",
			},
			{
				Name:       "You Tube",
				SearchURL:  "ytsearch20:{query}",
				MediaType:  "movie",
				MediaGroup: "Web",
			},
		},
	}

	old := config.Configfile
	config.Configfile = filepath.Join(tmp, "config.toml")
	t.Cleanup(func() { config.Configfile = old })

	cnt, err := toml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(config.Configfile, cnt, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := config.Loadallsettings(true); err != nil {
		t.Fatal(err)
	}

	return dir, argsFile
}

func args(t *testing.T, file string) []string {
	t.Helper()

	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

func TestSearch(t *testing.T) {
	_, argsFile := setup(t)

	res, err := Search(context.Background(), Find("tube"), "--exec rm a b", 10)
	if err != nil {
		t.Fatal(err)
	}

	if len(res) != 2 || res[0].Title != "First" || res[0].By != "Chan" || res[0].Duration != 125 ||
		res[0].Thumb != "http://t/1" ||
		res[1].URL != "https://vimeo.com/2" ||
		res[1].By != "Up" {
		t.Fatalf("results %+v", res)
	}

	a := args(t, argsFile)
	if a[len(a)-2] != "--" || a[len(a)-1] != "ytsearch20:--exec rm a b" {
		t.Errorf("the search text isn't kept from the options: %q", a)
	}

	if _, err := Search(context.Background(), Find("vids"), "a b&c", 10); err != nil {
		t.Fatal(err)
	}

	if a := args(t, argsFile); a[len(a)-1] != "https://example.org/s?q=a+b%26c" {
		t.Errorf("url = %s", a[len(a)-1])
	}
}

func TestDownload(t *testing.T) {
	dir, argsFile := setup(t)

	files, err := Download(
		context.Background(),
		Find("Tube"),
		&Result{URL: "https://www.youtube.com/watch?v=a1"},
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(files) != 1 || files[0] != filepath.Join(dir, "Chan", "Video.m4a") {
		t.Fatalf("files %v", files)
	}

	a := strings.Join(args(t, argsFile), " ")
	for _, want := range []string{"-x --audio-format m4a", "bestaudio[ext=m4a]/bestaudio/best", "--no-playlist", "-- https://www.youtube.com/watch?v=a1"} {
		if !strings.Contains(a, want) {
			t.Errorf("args %q lack %q", a, want)
		}
	}

	// The unfinished files went to a temp folder of the import folder,
	// which is gone afterwards.
	if b, err := os.ReadFile(argsFile + ".temp"); err != nil {
		t.Error("no temp folder passed")
	} else if tmp := strings.TrimPrefix(strings.TrimSpace(string(b)), "temp:"); filepath.Dir(tmp) != dir {
		t.Errorf("temp folder %s not in the import folder", tmp)
	} else if _, err := os.Stat(tmp); err == nil {
		t.Errorf("temp folder %s left", tmp)
	}

	// The Library names the download after its entry; the progress lines
	// go to the page, not into the files.
	var progress []Progress

	files, err = Download(
		WithProgress(context.Background(), func(p Progress) { progress = append(progress, p) }),
		Find("Tube"),
		&Result{URL: "https://www.youtube.com/watch?v=a1", Name: "Daft Punk - Discovery"},
	)
	if err != nil || len(files) != 1 ||
		files[0] != filepath.Join(dir, "Daft Punk - Discovery", "Daft Punk - Discovery.m4a") {
		t.Errorf("named: %v %v", files, err)
	}

	if len(progress) != 1 || progress[0].Percent != 50 {
		t.Errorf("progress %+v", progress)
	}

	// A video is named like a release (height, WEB-DL, the site as group),
	// and its audio is marked unknown instead of the site's language.
	files, err = Download(
		context.Background(),
		Find("You Tube"),
		&Result{URL: "https://www.youtube.com/watch?v=a1", Name: "Movie (2026)"},
	)
	if err != nil || len(files) != 1 ||
		files[0] != filepath.Join(dir, "Movie (2026)", "Movie (2026) 1080p WEB-DL-YouTube.m4a") {
		t.Errorf("video: %v %v", files, err)
	}

	if a := strings.Join(
		args(t, argsFile),
		" ",
	); !strings.Contains(
		a,
		"--postprocessor-args Metadata+ffmpeg_o:-metadata:s:a language=und",
	) {
		t.Errorf("args %q keep the site's language", a)
	}

	files, err = Download(
		context.Background(),
		Find("You Tube"),
		&Result{URL: "https://www.youtube.com/watch?v=a1"},
	)
	if err != nil || len(files) != 1 ||
		files[0] != filepath.Join(dir, "Video", "Video [a1] 1080p WEB-DL-YouTube.m4a") {
		t.Errorf("video by title: %v %v", files, err)
	}

	// A catalog track: the audio is searched, the file named by the catalog.
	site := Find("Tube")
	site.Metadata, site.AudioSearch = "deezer", ""

	files, err = Download(
		context.Background(),
		site,
		&Result{Title: "One More Time", Artist: "Daft Punk", Album: "Discovery", Track: 1},
	)
	if err != nil {
		t.Fatal(err)
	}

	if files[0] != filepath.Join(dir, "Daft Punk", "Discovery", "01 - One More Time.m4a") {
		t.Errorf("file %s", files[0])
	}

	if a := args(t, argsFile); a[len(a)-1] != "ytsearch1:Daft Punk - One More Time audio" {
		t.Errorf("audio search %q", a[len(a)-1])
	}

	if _, err := Download(
		context.Background(),
		Find("Vids"),
		&Result{URL: "file:///etc/passwd"},
	); err == nil {
		t.Error("a file URL was downloaded")
	}

	if _, err := Download(
		context.Background(),
		Find("Vids"),
		&Result{URL: "https://example.org/v"},
	); err != ErrNoImport {
		t.Errorf("group without import folder: %v", err)
	}

	t.Setenv("FAIL", "1")

	if _, err := Download(
		context.Background(),
		Find("Tube"),
		&Result{URL: "https://www.youtube.com/watch?v=a1"},
	); err == nil ||
		!strings.Contains(err.Error(), "DRM protected") {
		t.Errorf("error = %v", err)
	}

	// A failed download leaves no empty entry folder.
	if _, err := Download(
		context.Background(),
		Find("Tube"),
		&Result{URL: "https://www.youtube.com/watch?v=a1", Name: "Failed Entry"},
	); err == nil {
		t.Error("no error")
	}

	if _, err := os.Stat(filepath.Join(dir, "Failed Entry")); err == nil {
		t.Error("empty entry folder left")
	}

	// Nor one named by yt-dlp; folders that were there stay.
	if err := os.Mkdir(filepath.Join(dir, "Empty Before"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("UPLOADER", "New Chan")

	if _, err := Download(
		context.Background(),
		Find("Tube"),
		&Result{URL: "https://www.youtube.com/watch?v=a2"},
	); err == nil {
		t.Error("no error")
	}

	if _, err := os.Stat(filepath.Join(dir, "Empty Before")); err != nil {
		t.Error("a folder that was there is gone")
	}

	if _, err := os.Stat(filepath.Join(dir, "New Chan")); err == nil {
		t.Error("the uploader's empty folder is left")
	}
}

func TestDurationText(t *testing.T) {
	if DurationText(125) != "2:05" || DurationText(3725) != "1:02:05" || DurationText(0) != "" {
		t.Error(DurationText(125), DurationText(3725))
	}
}

func TestMoveShort(t *testing.T) {
	movie := &config.SiteConfig{MediaType: "movie"}
	if got := MinLength(movie, 0); got != 3600 {
		t.Errorf("movie without a length: %d", got)
	}

	if got := MinLength(movie, 6000); got != 4200 {
		t.Errorf("movie of 100 minutes: %d", got)
	}

	if got := MinLength(&config.SiteConfig{MediaType: "series"}, 0); got != 0 {
		t.Errorf("series without a length: %d", got)
	}

	res := []Result{
		{Title: "review", Duration: 900},
		{Title: "film", Duration: 6000},
		{Title: "unknown"},
		{Title: "trailer", Duration: 120},
		{Title: "film 2", Duration: 5400},
	}
	MoveShort(res, 4200)

	var order []string
	for i := range res {
		order = append(order, res[i].Title)
	}

	if strings.Join(order, ",") != "film,unknown,film 2,review,trailer" {
		t.Errorf("order %v", order)
	}

	if !res[3].Short || !res[4].Short || res[0].Short || res[1].Short {
		t.Errorf("short flags %+v", res)
	}
}

func TestParseInfo(t *testing.T) {
	info, err := parseInfo([]byte(`{"language":"en","height":720,"formats":[` +
		`{"language":"hi","acodec":"mp4a.40.2","vcodec":"none"},{"language":"de","acodec":"opus","vcodec":"none"},` +
		`{"language":"hi","acodec":"opus"},{"language":"en","acodec":"none","height":1080}]}`))
	if err != nil || len(info.Languages) != 2 || info.Languages[0] != "hi" ||
		info.Languages[1] != "de" ||
		info.Height != 1080 {
		t.Fatalf("%+v %v", info, err)
	}

	// Without audio languages: the video's.
	if info, _ := parseInfo(
		[]byte(`{"language":"en","height":480}`),
	); len(info.Languages) != 1 || info.Languages[0] != "en" ||
		info.Height != 480 {
		t.Errorf("%+v", info)
	}
}

func TestReleaseSuffix(t *testing.T) {
	if s := releaseSuffix("You Tube!"); s != " %(height&{}p |)sWEB-DL-YouTube" {
		t.Errorf("%q", s)
	}

	if s := releaseSuffix("Ö"); s != " %(height&{}p |)sWEB-DL-Web" {
		t.Errorf("%q", s)
	}
}

// TestVideoArgs: the simple settings become yt-dlp's sorting, format,
// file type and subtitle arguments; an own format wins.
func TestVideoArgs(t *testing.T) {
	for name, tc := range map[string]struct {
		site      config.SiteConfig
		want, not []string
	}{
		"defaults": {
			site: config.SiteConfig{},
			want: []string{"-f bv*+ba/b --merge-output-format mkv --remux-video mkv", "--sub-langs all,-live_chat", "language=und"},
			not:  []string{"-S", "--write-auto-subs"},
		},
		"choices": {
			site: config.SiteConfig{
				MaxResolution: 1080, VideoCodec: "av1", AudioCodec: "aac", Container: "mp4",
				AudioTracks: "language", AudioLanguages: []string{"de", "en"},
				Subtitles: "languages", SubtitleLanguages: []string{"en", "de"}, AutoSubtitles: true,
			},
			want: []string{
				"-S res:1080,vcodec:av01,acodec:aac,ext:mp4:m4a",
				"-f bv*+ba[language^=de]/bv*+ba[language^=en]/bv*+ba/b --merge-output-format mp4 --remux-video mp4",
				"--write-subs --embed-subs --sub-langs en.*,de.*", "--write-auto-subs",
			},
			not: []string{"language=und"},
		},
		"every language, no subtitles": {
			site: config.SiteConfig{AudioTracks: "languages", AudioLanguages: []string{"de", "en"}, Subtitles: "none", AutoSubtitles: true},
			want: []string{"--audio-multistreams -f bv*+ba[language^=de]+ba[language^=en]/bv*+ba[language^=de]/bv*+ba[language^=en]/bv*+ba/b "},
			not:  []string{"--embed-subs", "--write-auto-subs", "language=und"},
		},
		"own format": {
			site: config.SiteConfig{Format: "bv*[height<=720]+ba", AudioTracks: "languages", AudioLanguages: []string{"de"}, MaxResolution: 480},
			want: []string{"-S res:480 -f bv*[height<=720]+ba "},
			not:  []string{"--audio-multistreams"},
		},
	} {
		got := strings.Join(videoArgs(&tc.site), " ") + " "
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q lacks %q", name, got, w)
			}
		}

		for _, n := range tc.not {
			if strings.Contains(got, n) {
				t.Errorf("%s: %q has %q", name, got, n)
			}
		}
	}

	if got := strings.Join(
		audioArgs(&config.SiteConfig{AudioFormat: "mp3", AudioQuality: "best"}),
		" ",
	); !strings.Contains(
		got,
		"-x --audio-format mp3 --audio-quality 0",
	) {
		t.Errorf("audio: %q", got)
	}

	if got := strings.Join(
		audioArgs(&config.SiteConfig{AudioQuality: "192K"}),
		" ",
	); !strings.Contains(
		got,
		"bestaudio[ext=m4a]/bestaudio/best -x --audio-format m4a --audio-quality 192K",
	) {
		t.Errorf("audio: %q", got)
	}
}

// TestRunLogin: the login goes to every yt-dlp call, the extra arguments
// come after the built ones so they win.
func TestRunLogin(t *testing.T) {
	_, argsFile := setup(t)

	s := Find("Vids")
	s.CookiesFile, s.Username, s.Password = "/config/cookies.txt", "me", "secret"
	s.Args = []string{"-f", "worst"}

	if _, err := Search(context.Background(), s, "x", 5); err != nil {
		t.Fatal(err)
	}

	a := strings.Join(args(t, argsFile), " ")
	if !strings.Contains(a, "--cookies /config/cookies.txt --username me --password secret") {
		t.Errorf("search args %q lack the login", a)
	}

	if _, err := Download(
		context.Background(),
		Find("You Tube"),
		&Result{URL: "https://www.youtube.com/watch?v=a1"},
	); err != nil {
		t.Fatal(err)
	}

	site := Find("You Tube")
	site.Args = []string{"-f", "worst"}

	if _, err := Download(
		context.Background(),
		site,
		&Result{URL: "https://www.youtube.com/watch?v=a1"},
	); err != nil {
		t.Fatal(err)
	}

	a = strings.Join(args(t, argsFile), " ")
	if strings.LastIndex(a, "-f worst") < strings.LastIndex(a, "-f bv*+ba/b") {
		t.Errorf("extra arguments before the built ones: %q", a)
	}
}
