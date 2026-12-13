//go:build ignore

// genconfig writes the config of the screenshot demo environment
// (screenshot-demo/config/config.toml). Run from pkg/main:
//
//	go run ../../screenshot-demo/genconfig.go ../../screenshot-demo
//
// The paths in it are the ones the app sees when run.sh starts it: the demo
// folder mounted at /mnt/demo, so no real path shows up in a screenshot.
package main

import (
	"os"
	"path/filepath"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/pelletier/go-toml/v2"
)

func main() {
	const root = "/mnt/demo"

	out := os.Args[1]
	media := func(p string) string { return filepath.Join(root, "media", p) }

	config.ClearCfg()

	g := *config.GetSettingsGeneral()
	g.WebPort = "9393"
	g.WebAPIKey = "mysecure"
	g.PublicURL = "https://media.example.org"
	g.BrandName, g.BrandSubtitle = "", ""
	g.WorkerFiles, g.WorkerParse, g.WorkerSearch = 1, 1, 1
	g.SchedulerDisabled = true
	g.UseMediaCache = false
	g.SuggestionsEnabled = true
	g.TheMovieDBApiKey = ""
	g.CoverCacheDir = filepath.Join(root, "cache", "covers")
	g.UserMailNotification = "Mail"

	list := func(name, typ, url string) config.ListsConfig {
		return config.ListsConfig{ListBaseSettings: config.ListBaseSettings{Name: name, ListType: typ, URL: url}}
	}

	qidx := []config.QualityIndexerConfig{{TemplateIndexer: "NZBgeek", TemplateDownloader: "SABnzbd", TemplateRegex: "Default", TemplatePathNzb: "Downloads"},
		{TemplateIndexer: "Torrents", TemplateDownloader: "qBittorrent", TemplateRegex: "Default", TemplatePathNzb: "Downloads"}}

	quality := func(name string) config.QualityConfig {
		return config.QualityConfig{
			Name: name, WantedResolution: []string{"2160p", "1080p", "720p"}, WantedQuality: []string{"bluray", "webdl", "webrip", "hdtv"},
			WantedAudio: []string{"truehd", "dts", "ac3", "aac"}, WantedCodec: []string{"h265", "h264"},
			CutoffResolution: "1080p", CutoffQuality: "bluray",
			UseForPriorityResolution: true, UseForPriorityQuality: true, UseForPriorityAudio: true, UseForPriorityCodec: true,
			QualityReorder: []config.QualityReorderConfig{{Name: "2160p", ReorderType: "resolution", Newpriority: 10}},
			Indexer:        qidx,
		}
	}

	musicQ := config.QualityConfig{Name: "Music", WantedAudioFormats: []string{"flac", "mp3"}, PreferLossless: true,
		UseForPriorityAudioFormat: true, UseForPriorityAudioBitrate: true, Indexer: qidx[:1]}
	bookQ := config.QualityConfig{Name: "Books", WantedQuality: []string{"epub", "pdf"}, Indexer: qidx[:1]}

	path := func(name, dir string, kind string) config.PathsConfig {
		p := config.PathsConfig{Name: name, Path: dir, SetChmod: "0664", SetChmodFolder: "0775"}

		switch kind {
		case "video":
			p.AllowedVideoExtensions = []string{".mkv", ".mp4", ".avi", ".m4v"}
			p.AllowedOtherExtensions = []string{".srt", ".nfo"}
		case "audio":
			p.AllowedAudioExtensions = []string{".flac", ".mp3", ".m4a", ".m4b", ".ogg"}
		case "book":
			p.AllowedBookExtensions = []string{".epub", ".pdf", ".mobi", ".azw3"}
		}

		return p
	}

	group := func(name, display, quality, pathName string, lists ...config.MediaListsConfig) config.MediaTypeConfig {
		return config.MediaTypeConfig{Name: name, DisplayName: display, TemplateQuality: quality, TemplateScheduler: "Default",
			Data: []config.MediaDataConfig{{TemplatePath: pathName}}, Lists: lists}
	}

	ml := func(name, display, tmpl, q string) config.MediaListsConfig {
		return config.MediaListsConfig{Name: name, DisplayName: display, TemplateList: tmpl, TemplateQuality: q, Enabled: true, Addfound: true}
	}

	cfg := config.MainConfig{
		General:     g,
		Imdbindexer: *config.GetSettingsImdb(),
		Media: config.MediaConfig{
			Movies:     []config.MediaTypeConfig{group("Movies", "Movies", "HD", "movies", ml("Favorites", "Favorites", "TraktFav", "HD"), ml("Watchlist", "Watchlist", "Watchlist", "HD"))},
			Series:     []config.MediaTypeConfig{group("Series", "Series", "HD", "series", ml("Shows", "Shows", "TraktShows", "HD"))},
			Music:      []config.MediaTypeConfig{group("Music", "Music", "Music", "music", ml("Albums", "Albums", "MusicList", "Music"))},
			AudioBooks: []config.MediaTypeConfig{group("Audiobooks", "Audiobooks", "Books", "audiobooks", ml("Listening", "Listening", "Audible", "Books"))},
			Books:      []config.MediaTypeConfig{group("Books", "Books", "Books", "books", ml("Reading", "Reading", "Goodreads", "Books"))},
			Comics:     []config.MediaTypeConfig{group("Comics", "Comics", "Books", "comics", ml("Pull list", "Pull list", "ComicsList", "Books"))},
			Pictures:   []config.MediaTypeConfig{{Name: "Family", DisplayName: "Family", Data: []config.MediaDataConfig{{TemplatePath: "photos"}}}},
			Games:      []config.MediaTypeConfig{{Name: "Retro", DisplayName: "Retro", TemplateQuality: "Games", Data: []config.MediaDataConfig{{TemplatePath: "games"}}}},
		},
		Lists: []config.ListsConfig{
			list("TraktFav", "traktpublicmovielist", ""), list("Watchlist", "imdbcsv", "https://lists.example.org/watchlist.csv"),
			list("TraktShows", "traktpublicshowlist", ""), list("MusicList", "seriesconfig", ""),
			list("Audible", "seriesconfig", ""), list("Goodreads", "seriesconfig", ""), list("ComicsList", "comicconfig", ""),
		},
		Indexers: []config.IndexersConfig{
			{Name: "NZBgeek", IndexerType: "newznab", URL: "https://indexer.example.org", Apikey: "demo", Enabled: true, Rssenabled: true, Limitercalls: 5, Limiterseconds: 20, MaxEntries: 100},
			{Name: "Torrents", IndexerType: "newznab", URL: "https://prowlarr.example.org/1/api", Apikey: "demo", Enabled: true, Protocol: "torrent", Limitercalls: 5, Limiterseconds: 20, MaxEntries: 100},
		},
		Downloader: []config.DownloaderConfig{
			{Name: "SABnzbd", DlType: "sabnzbd", Hostname: "sabnzbd.example.org", Port: 8080, Password: "demo", Enabled: true},
			{Name: "qBittorrent", DlType: "qbittorrent", Hostname: "qbittorrent.example.org", Port: 8080, Username: "admin", Password: "demo", Enabled: true},
		},
		Paths: []config.PathsConfig{
			path("movies", media("movies"), "video"), path("series", media("series"), "video"), path("music", media("music"), "audio"),
			path("audiobooks", media("audiobooks"), "audio"), path("books", media("books"), "book"), path("comics", media("comics"), ""),
			path("photos", media("photos"), ""), path("games", media("games/roms"), ""), path("Downloads", media("downloads"), "video"),
		},
		Quality:   []config.QualityConfig{quality("HD"), musicQ, bookQ, {Name: "Games"}},
		Regex:     []config.RegexConfig{{Name: "Default", Rejected: []string{`(?i)\bcam\b`, `(?i)\bts\b`}}},
		Scheduler: []config.SchedulerConfig{{Name: "Default", IntervalIndexerMissing: "12h", IntervalIndexerRss: "15m", IntervalFeeds: "6h", IntervalScanData: "1d"}},
		Notification: []config.NotificationConfig{
			{Name: "Mail", NotificationType: "sendmail", SMTPServer: "mail.example.org", SMTPPort: "587", SMTPFromEmail: "media@example.org", SMTPToEmail: "admin@example.org"},
			{Name: "Phone", NotificationType: "ntfy", ServerURL: "https://ntfy.example.org", Recipient: "media"},
		},
		Export: []config.ExportConfig{
			{Name: "Favorites to Trakt", Enabled: true, MediaType: "movie", Source: "media_lists", SourceLists: []string{"Favorites"}, Target: "list", TargetList: "TraktFav", Mode: "sync", Interval: "1d"},
			{Name: "Movies for the PC", Enabled: true, MediaType: "movie", Source: "database", SourceFilter: "downloaded", Target: "m3u",
				TargetFile: filepath.Join(root, "playlists", "movies.m3u8"), PathMap: []string{media("movies") + `=Z:\Movies`}},
		},
	}

	b, err := toml.Marshal(cfg)
	if err != nil {
		panic(err)
	}

	if err := os.MkdirAll(filepath.Join(out, "config"), 0o755); err != nil {
		panic(err)
	}

	if err := os.WriteFile(filepath.Join(out, "config", "config.toml"), b, 0o644); err != nil {
		panic(err)
	}
}
