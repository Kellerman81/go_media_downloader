package api

import (
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// helpCredits is the section naming the services the metadata, pictures
// and lists come from, with the notice each one's terms ask for. TMDB
// wants its logo and the "not endorsed" notice in an about or credits
// page, TheTVDB a visible link for the people who see its data, and the
// IMDb datasets their fixed sentence; the notices stay in English, as the
// providers word them. The download clients and notification services
// follow as links, one row each. The icons are the services' own site
// icons (in static/img/credits, fetched once, not loaded from them); "fa-"
// names a neutral Font Awesome icon for a service without a usable one.
func helpCredits() helpSection {
	src := func(name, icon, url, label, text, notice string) helpItem {
		return helpItem{
			title:  name,
			icon:   creditIcon(icon),
			text:   text,
			notice: notice,
			link:   url,
			label:  label,
		}
	}

	movies := t("Movies and series")
	music := t("Music")
	books := t("Books, audiobooks and comics")
	games := t("Games")
	other := t("Other")

	tmdb := src(
		"TMDB",
		"tmdb-square.svg",
		"https://www.themoviedb.org",
		"themoviedb.org",
		logger.JoinStrings(movies, ": ", t(
			"titles, descriptions, posters, backgrounds, cast, collections and the TMDB lists.",
		)),
		"This product uses the TMDB API but is not endorsed or certified by TMDB.",
	)

	tmdb.logo = "/static/img/credits/tmdb.svg"

	return helpSection{
		id:    "help-credits",
		icon:  "fa-database",
		title: t("Sources and credits"),
		intro: t(
			"Descriptions, pictures, ratings and lists come from these services; downloads and notifications go through the programs and services at the end. Thanks to them and to the people who keep their data up to date.",
		),
		items: []helpItem{
			tmdb,
			src(
				"TheTVDB",
				"thetvdb.png",
				"https://thetvdb.com",
				"thetvdb.com",
				logger.JoinStrings(movies, ": ", t("series and episode data.")),
				"Metadata provided by TheTVDB. Please consider adding missing information or subscribing.",
			),
			src(
				"IMDb",
				"imdb.png",
				"https://data.imdb.com/non-commercial-datasets/",
				"IMDb Non-Commercial Datasets",
				logger.JoinStrings(movies, ": ", t(
					"titles, ratings and alternative titles from the IMDb Non-Commercial Datasets (personal and non-commercial use only).",
				)),
				"Information courtesy of IMDb (https://www.imdb.com). Used with permission.",
			),
			src("Trakt", "trakt.png", "https://trakt.tv", "trakt.tv",
				logger.JoinStrings(movies, ": ", t("lists, series data and watch history.")), ""),
			src(
				"OMDb API",
				"omdb.png",
				"https://www.omdbapi.com",
				"omdbapi.com",
				logger.JoinStrings(
					movies,
					": ",
					t("ratings and details."),
				),
				"Licensed under CC BY-NC 4.0.",
			),
			src(
				"TVmaze",
				"tvmaze.png",
				"https://www.tvmaze.com",
				"tvmaze.com",
				logger.JoinStrings(
					movies,
					": ",
					t("series and episode data."),
				),
				"Licensed under CC BY-SA 4.0.",
			),
			src(
				"ThePornDB",
				"fa-film",
				"https://theporndb.net",
				"theporndb.net",
				logger.JoinStrings(movies, ": ", t(
					"scenes of studio sites, for series that take their episodes from it.",
				)),
				"",
			),
			src("MusicBrainz", "musicbrainz.png", "https://musicbrainz.org", "musicbrainz.org",
				logger.JoinStrings(music, ": ", t("artists, albums and tracks.")), ""),
			src(
				"AcoustID",
				"acoustid.png",
				"https://acoustid.org",
				"acoustid.org",
				logger.JoinStrings(
					music,
					": ",
					t("recognizing tracks by their sound."),
				),
				"Licensed under CC BY-SA 3.0.",
			),
			src(
				"Discogs",
				"discogs.png",
				"https://www.discogs.com",
				"discogs.com",
				logger.JoinStrings(
					music,
					": ",
					t("releases and covers."),
				),
				"Data provided by Discogs.",
			),
			src(
				"Last.fm",
				"lastfm.png",
				"https://www.last.fm",
				"last.fm",
				logger.JoinStrings(music, ": ", t("artist and album details.")),
				"Powered by Last.fm.",
			),
			src("TheAudioDB", "theaudiodb.png", "https://www.theaudiodb.com", "theaudiodb.com",
				logger.JoinStrings(music, ": ", t("albums and tracks.")), ""),
			src(
				"Deezer",
				"deezer.png",
				"https://www.deezer.com",
				"deezer.com",
				logger.JoinStrings(music, ": ", t("albums and covers.")),
				"",
			),
			src("Apple iTunes", "itunes.png", "https://www.apple.com/itunes/", "apple.com",
				logger.JoinStrings(music, ": ", t("albums and tracks.")), ""),
			src(
				"LRCLIB",
				"lrclib.png",
				"https://lrclib.net",
				"lrclib.net",
				logger.JoinStrings(music, ": ", t("lyrics.")),
				"",
			),
			src(
				"Lyrics.ovh",
				"fa-music",
				"https://lyrics.ovh",
				"lyrics.ovh",
				logger.JoinStrings(music, ": ", t("lyrics.")),
				"",
			),
			src("Open Library", "openlibrary.png", "https://openlibrary.org", "openlibrary.org",
				logger.JoinStrings(books, ": ", t("books, authors and covers.")), ""),
			src(
				"Goodreads",
				"goodreads.png",
				"https://www.goodreads.com",
				"goodreads.com",
				logger.JoinStrings(books, ": ", t("books and series.")),
				"",
			),
			src(
				"Audible",
				"audible.png",
				"https://www.audible.com",
				"audible.com",
				logger.JoinStrings(books, ": ", t("audiobooks.")),
				"",
			),
			src(
				"Audnexus",
				"fa-headphones",
				"https://audnex.us",
				"audnex.us",
				logger.JoinStrings(books, ": ", t("audiobooks, authors and chapters.")),
				"",
			),
			src(
				"Comic Vine",
				"fa-book-open",
				"https://comicvine.gamespot.com",
				"comicvine.gamespot.com",
				logger.JoinStrings(books, ": ", t("comics.")),
				"Data provided by Comic Vine.",
			),
			src(
				"AniList",
				"anilist.png",
				"https://anilist.co",
				"anilist.co",
				logger.JoinStrings(books, ": ", t("manga and reading lists.")),
				"",
			),
			src(
				"IGDB",
				"fa-gamepad",
				"https://www.igdb.com",
				"igdb.com",
				logger.JoinStrings(games, ": ", t("games, covers and screenshots.")),
				"Data provided by IGDB.com.",
			),
			src(
				"ScreenScraper",
				"screenscraper.png",
				"https://www.screenscraper.fr",
				"screenscraper.fr",
				logger.JoinStrings(games, ": ", t("games, covers and screenshots.")),
				"",
			),
			src("TheGamesDB", "thegamesdb.png", "https://thegamesdb.net", "thegamesdb.net",
				logger.JoinStrings(games, ": ", t("games, covers and screenshots.")), ""),
			src(
				"OpenSubtitles",
				"fa-closed-captioning",
				"https://www.opensubtitles.com",
				"opensubtitles.com",
				logger.JoinStrings(other, ": ", t("subtitles.")),
				"",
			),
			src(
				"OpenStreetMap",
				"openstreetmap.png",
				"https://www.openstreetmap.org/copyright",
				"openstreetmap.org/copyright",
				logger.JoinStrings(other, ": ", t(
					"place names of photos (Nominatim).",
				)),
				"© OpenStreetMap contributors, ODbL.",
			),
			{
				title: t("Download clients"),
				icon:  "fa-download",
				text:  t("Releases are sent to:"),
				links: [][3]string{
					{"https://sabnzbd.org", "SABnzbd", creditIcon("sabnzbd.png")},
					{"https://nzbget.com", "NZBGet", creditIcon("nzbget.png")},
					{"https://www.nzbvortex.com", "NZBVortex", creditIcon("nzbvortex.png")},
					{"https://www.qbittorrent.org", "qBittorrent", creditIcon("qbittorrent.png")},
					{"https://transmissionbt.com", "Transmission", creditIcon("transmission.png")},
					{"https://www.vuze.com", "Vuze", creditIcon("vuze.png")},
					{
						"https://github.com/rakshasa/rtorrent",
						"rTorrent",
						creditIcon("fa-brands fa-github"),
					},
					{"https://deluge-torrent.org", "Deluge", creditIcon("deluge.png")},
					{"https://aria2.github.io", "aria2", creditIcon("aria2.png")},
					{"https://flood.js.org", "Flood", creditIcon("flood.png")},
					{"https://www.utorrent.com", "uTorrent", creditIcon("utorrent.png")},
					{
						"https://github.com/ikatson/rqbit",
						"rqbit",
						creditIcon("fa-brands fa-github"),
					},
					{"https://www.tribler.org", "Tribler", creditIcon("tribler.png")},
					{
						"https://www.synology.com/dsm/packages/DownloadStation",
						"Synology Download Station",
						creditIcon("synology.png"),
					},
				},
			},
			{
				title: t("Notifications"),
				icon:  "fa-bell",
				text:  t("Messages go out through:"),
				links: [][3]string{
					{"https://pushover.net", "Pushover", creditIcon("pushover.png")},
					{"https://gotify.net", "Gotify", creditIcon("gotify.png")},
					{"https://www.pushbullet.com", "Pushbullet", creditIcon("pushbullet.png")},
					{
						"https://github.com/caronc/apprise",
						"Apprise",
						creditIcon("fa-brands fa-github"),
					},
					{"https://discord.com", "Discord", creditIcon("discord.png")},
					{"https://slack.com", "Slack", creditIcon("slack.png")},
					{"https://telegram.org", "Telegram", creditIcon("telegram.png")},
					{"https://ntfy.sh", "ntfy", creditIcon("ntfy.png")},
					{"https://joaoapps.com/join/", "Join", creditIcon("fa-bell")},
					{"https://www.prowlapp.com", "Prowl", creditIcon("prowl.png")},
					{"https://www.pushcut.io", "Pushcut", creditIcon("pushcut.png")},
					{"https://www.pushsafer.com", "Pushsafer", creditIcon("pushsafer.png")},
					{"https://simplepush.io", "Simplepush", creditIcon("simplepush.png")},
					{
						"https://github.com/bbernhard/signal-cli-rest-api",
						"signal-cli-rest-api",
						creditIcon("fa-brands fa-github"),
					},
					{"https://www.mailgun.com", "Mailgun", creditIcon("mailgun.png")},
					{"https://sendgrid.com", "SendGrid", creditIcon("fa-envelope")},
				},
			},
			{
				title: t("Tools"),
				icon:  "fa-screwdriver-wrench",
				text: t(
					"Files are read, tagged, unpacked, backed up and downloaded from video and audio sites with:",
				),
				links: [][3]string{
					{"https://ffmpeg.org", "FFmpeg / ffprobe", creditIcon("fa-film")},
					{"https://mediaarea.net/MediaInfo", "MediaInfo", creditIcon("fa-circle-info")},
					{
						"https://chromaprint.org",
						"fpcalc (Chromaprint)",
						creditIcon("fa-fingerprint"),
					},
					{"https://xiph.org/flac/", "metaflac (FLAC)", creditIcon("fa-music")},
					{"https://rclone.org", "rclone", creditIcon("fa-cloud")},
					{"https://www.rarlab.com/rar_add.htm", "UnRAR", creditIcon("fa-file-zipper")},
					{"https://www.7-zip.org", "7-Zip", creditIcon("fa-file-zipper")},
					{
						"https://infozip.sourceforge.net/UnZip.html",
						"UnZip (Info-ZIP)",
						creditIcon("fa-file-zipper"),
					},
					{"https://www.gnu.org/software/tar/", "GNU tar", creditIcon("fa-box-archive")},
					{
						"https://github.com/yt-dlp/yt-dlp",
						"yt-dlp",
						creditIcon("fa-brands fa-youtube"),
					},
					{"https://deno.com", "Deno", creditIcon("fa-brands fa-js")},
				},
			},
		},
	}
}

// creditIcon is the address of a service's icon file, or the Font Awesome
// class it names ("fa-..."); "" for none.
func creditIcon(name string) string {
	if name == "" || strings.HasPrefix(name, "fa-") {
		return name
	}

	return logger.JoinStrings("/static/img/credits/", name)
}
