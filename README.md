# Go Media Downloader

A self-hosted media manager written in Go, in the spirit of Radarr, Sonarr and Lidarr, but for **movies, series, music, books and audiobooks in one program**. On top of that it has a full web interface with a library, a player and accounts, a photo gallery, a game collection playable in the browser, and access from apps such as Jellyfin, Subsonic and DLNA clients.

Main goals: several configurations per media type side by side (for example English and German movies with their own lists, qualities and folders), extra checks before anything is downloaded or replaced, and a small memory footprint.

Inspirations: Radarr/Sonarr, Flexget and beets.

## Table of Contents
* [Screenshots](#screenshots)
* [Features at a glance](#features-at-a-glance)
* [Features in detail](#features-in-detail)
  * [Automation](#automation)
  * [Library and player](#library-and-player)
  * [Photos](#photos)
  * [Games](#games)
  * [Accounts, requests and sharing](#accounts-requests-and-sharing)
  * [Apps and devices](#apps-and-devices)
  * [Web interface and administration](#web-interface-and-administration)
* [Supported services](#supported-services)
  * [Feed Sources](#feed-sources)
  * [External Meta Sources](#external-meta-sources)
  * [Indexers](#indexers)
  * [Downloaders](#downloaders)
  * [Notifications](#notifications)
  * [Optional helper services](#optional-helper-services)
* [Media Templates](#media-templates)
* [RAM Usage](#ram-usage)
* [Get started](#get-started)
* [After first Start - Trakt Authorize](#after-first-start---trakt-authorize)
* [Donate](#donate)
* [Examples](#examples)
* [History](#history)
* [References](#references)
* [Known issues](#known-issues)

## Screenshots

The web interface with demo data (more in the [Wiki](https://github.com/Kellerman81/go_media_downloader/wiki/Web)).

| | |
|---|---|
| ![Library](docs/screenshots/library-movies.png) | ![Player](docs/screenshots/library-music-player.png) |
| ![Dashboard](docs/screenshots/dashboard.png) | ![Calendar](docs/screenshots/calendar.png) |
| ![Series details](docs/screenshots/library-series-detail.png) | ![Requests](docs/screenshots/requests.png) |
| ![Quality priorities](docs/screenshots/quality-priorities.png) | ![Setup wizard](docs/screenshots/setup-wizard.png) |

## Features at a glance

| Area | What it does |
|---|---|
| **Automation** | Feeds from IMDb, Trakt, TMDB, Plex/Jellyfin watchlists, scrapers and charts; searches Newznab/Torznab indexers; sends releases to 15 download clients; tracks the downloads; organizes, renames and upgrades files; notifies through 19 services or a program |
| **Media types** | Movies, series, music, books, audiobooks - several independent groups per type, each with its own lists, qualities and folders |
| **Library and player** | Browse everything in the browser and play it: video with on-the-fly conversion, music with lyrics and karaoke, audiobooks, an e-book reader; Chromecast and AirPlay; watched state synced with Plex, Jellyfin and Trakt |
| **Photos** | Gallery of your picture folders by date, album, place, person and tag; EXIF/XMP, place names, optional AI tagging and face grouping; uploads |
| **Games** | ROM and PC game collections, played in the browser (EmulatorJS, DOSBox, ScummVM, Boxedwine); covers; wanted games searched and downloaded |
| **Accounts** | Roles from "watch only" to admin, shared parts of media groups, requests, share links that work without an account, messages to the admin |
| **Apps and devices** | WebDAV, Jellyfin API (Jellyfin apps and its web client), Subsonic, OPDS, DLNA, a desktop player app and a TV mode |
| **Administration** | Setup wizard, config editor with search, calendar, statistics, job and queue views, database browser, regex and naming testers, logs; light/dark theme; English and German |

## Features in detail

### Automation

- Feeds of wanted media from many sources (see [Feed Sources](#feed-sources))
- Metadata from IMDb, TMDB, OMDb, Trakt, TheTVDB, TVmaze and the music, book and audiobook sources below; a local IMDb cache
- Missing and upgradable monitoring of movies, episodes, albums, books and audiobooks
- Search of Newznab/Torznab indexers, with regex filters (required/rejected), quality profiles with priorities, and an API limiter per service so you don't get blocked
- Download nzb/torrent files to a folder or send them to one of 15 Usenet/torrent clients (see [Downloaders](#downloaders))
- Tracks sent downloads (added, downloading with progress, completed, failed, removed) and what the organizer did with them; a failed or rejected download makes the item searchable again, failed downloads can be removed from the client (`remove_failed`)
- Parses release names and files (ffprobe or MediaInfo for resolution, runtime and audio language; optional spoken-language detection with Whisper)
- Organizes releases into the library, renames them by template and replaces lower qualities
- Notifications through 19 services and local programs (see [Notifications](#notifications)) when a download starts, a file is organized or upgraded, an entry is added to a list, or a new title is added
- Scheduler with intervals (minutes, hours, days) and/or cron expressions
- REST API to start jobs and list, add, edit and delete media (Swagger documentation included)

### Library and player

- Library of all media groups with covers, details, collections (TMDB), favorites, smart playlists, "Continue" and "Next up" rows
- Video player in the browser: plays files directly or converts them on the fly (HLS) with configurable quality, HDR tone mapping, deinterlacing, upscaling and hardware-friendly presets; picks the start quality per connection (home network / internet) and steps down when playback stalls
- Audio and subtitle tracks by preferred language; subtitle look (colour, size, position, burned in or not) per account
- Chromecast and AirPlay
- Music: albums and artists, lyrics (from files, tags, LRCLIB or Whisper), karaoke mode (vocals removed by a filter or by an AI separation service, lyrics in time)
- Audiobook player that remembers the position
- E-book reader for EPUB and PDF; MOBI, AZW3 and DOCX are converted in the browser
- Watched state per account, optionally shared across media groups, synced with Plex, Jellyfin and Trakt (direction per service)
- Reports of wrong or broken files by users

### Photos

- Picture groups (`[[media.pictures]]`) of your existing folders - files are only read, never changed
- Grid by date with filters: album (every folder), year, month, place, person, tag, camera; viewer with slideshow, keyboard control, details and download of the original
- Reads EXIF and XMP (also sidecars of darktable, digiKam, Lightroom, Picasa): date, rating, GPS, keywords, persons
- Place names for GPS positions via OpenStreetMap Nominatim
- Optional AI tagging with the Immich machine-learning container: content tags and faces grouped into persons you can name
- Uploads (also whole folders) into a personal album, and deleting own uploads; picture albums over WebDAV

### Games

- Game groups (`[[media.games]]`): ROM folders (one subfolder per system) and folders of zipped PC games (DOS, Windows 3.x, ScummVM)
- Title, region, year and dump flags read from the file names; the best version per game first, others (bad dumps, hacks, ...) on demand
- Played in the browser:
  - consoles and home computers with EmulatorJS (NES to PlayStation, Mega Drive, N64, GBA, C64, Amiga, ...)
  - DOS games with DOSBox Pure; Windows 3.x collections that ship a DOSBox launch config per game are started with it (CD images included)
  - ScummVM games (also their Windows, Macintosh and interactive-fiction releases) with ScummVM's WebAssembly build
  - 16- and 32-bit Windows games with Boxedwine (Wine in the browser)
  - the emulators are fetched once on first use and then served locally
- Covers from LaunchBox image folders next to the games or from ScreenScraper (by CRC)
- Wanted games: search IGDB, add a game, the group's indexers are searched and the best release is downloaded and moved into the collection
- Unpack a zipped game into a folder with one click

### Accounts, requests and sharing

- Accounts with roles: watch and play, + search and download, + request new media, admin; extra rights for downloads, uploads, share links and app access
- Share parts of a media group with an account: picture folders, or movies/series/... by genre, year range or list
- Requests of new media with notifications when they are handled
- Share links: a movie, series, album, audiobook, book or a selection of pictures as a link that works without an account until it expires, optionally with a password; download one by one or as ZIP
- Messages from accounts to the admin (with replies), a notification bell with unread count, update mails

### Apps and devices

- **WebDAV** (`/dav`): the library, picture folders and an upload folder as a network drive
- **Jellyfin API** (`/jellyfin`): Jellyfin apps (mobile, TV) and Jellyfin's own web client
- **Subsonic API** (`/subsonic`): music apps
- **OPDS** (`/opds`): e-book readers
- **DLNA** (`/dlna`): TVs and receivers in the home network
- Desktop player app (`pkg/player`, Linux and Windows) that opens the end-user pages in an app window; TV mode (`?tv=1`) for remote-control navigation

### Web interface and administration

- Setup wizard that finds tools and services and recommends settings
- Config editor for every section, with help texts, connection checks and a search that also finds settings in collapsed sections
- Calendar of upcoming releases, statistics (libraries, downloads, quality, playback, storage, jobs, providers), job management, queue and scheduler views
- Database browser with filters and edit forms, regex tester, naming generator, log viewer, service health checks
- Light and dark theme; English and German interface (metadata texts translated where available)

## Supported services

### Feed Sources

- IMDB Public List (Movies) - CSV via URL (`imdbcsv`) or local file (`imdbfile`)
- Trakt Public+Private List (Movies + Shows)
- Trakt Popular (Movies, Shows)
- Trakt Trending (Movies, Shows)
- Trakt Anticipated (Movies, Shows)
- TMDB Lists (Movies + Shows)
- TMDB Discover (Movies + Shows)
- TMDB Popular (Movies + Shows)
- TMDB Trending (Movies + Shows)
- TMDB Upcoming (Movies)
- Newznab RSS feed (Movies + Shows)
- Plex Watchlist (Movies + Shows)
- Jellyfin Watchlist (Movies + Shows)
- Movie Web Scraper - HTML/XPath or CSRF API (`moviescraper`)
- Rotten Tomatoes browse pages and editorial guides (`rottentomatoes`) and Letterboxd watchlists and lists (`letterboxd`) - matched to IMDb by title and year
- local TOML config file (Shows, Audiobooks, Books, Music)
- Music Charts scraper - offiziellecharts.de, officialcharts.com, or any HTML chart page (`musiccharts`)
- Last.fm Top Artists (`lastfmtopartists`)
- Book Bestsellers scraper - Thalia, Spiegel, or any HTML bestseller page (`bookbestsellers`)

### External Meta Sources

- IMDB (mostly Movies)
- TMDB (Movies + Shows)
- OMDB (Movies)
- TRAKT (Movies + Shows)
- TVDB (Shows)
- TVmaze (Shows)
- Audnex (Audiobooks)
- Audible (Audiobooks, per region)
- OpenLibrary (Books)
- Goodreads (Books)
- MusicBrainz (Music)
- AcoustID (Music fingerprinting)
- Last.fm (Music)
- Discogs (Music)
- Deezer (Music)
- TheAudioDB (Music)
- iTunes (Music)
- Lyrics.ovh and LRCLIB (Lyrics)
- IGDB (Games)
- ScreenScraper (Game covers)
- OpenStreetMap Nominatim (Photo place names)

### Indexers

- Newznab
- Torznab

### Downloaders

- Drone (File Download NZB,Torrent) - `drone`
- Nzbget (Nzb) - `nzbget`
- Sabnzb (Nzb) - `sabnzbd`
- NZBVortex (Nzb)* - `nzbvortex`
- qBittorrent (Torrent/Magnet) - `qbittorrent`
- rTorrent (Torrent/Magnet untested) - `rtorrent`
- Deluge (Torrent/Magnet) - `deluge`
- Transmission (Torrent/Magnet) - `transmission`
- Vuze with the Web Remote plugin (Torrent/Magnet)* - `vuze`
- aria2 (Torrent/Magnet) - `aria2`
- Flood (Torrent/Magnet) - `flood`
- uTorrent (Torrent/Magnet) - `utorrent`
- rqbit (Torrent/Magnet) - `rqbit`
- Tribler (Torrent/Magnet) - `tribler`
- Synology Download Station (Torrent/Magnet)* - `downloadstation`

\* implemented from the client's API and Sonarr's client code but not yet tested against a real installation (NZBVortex is macOS-only, Download Station needs DSM; Vuze uses the Transmission RPC). aria2, Flood, uTorrent, rqbit and Tribler were tested against their Docker images.

### Notifications

- CSV (Write custom csv row) - `csv`
- Pushover - `pushover`
- Gotify - `gotify`
- Apprise - `apprise`
- Pushbullet - `pushbullet`
- Email via SMTP - `sendmail`
- Discord (webhook)* - `discord`
- Slack (incoming webhook)* - `slack`
- Telegram (bot)* - `telegram`
- ntfy - `ntfy`
- Webhook (JSON POST to any URL)* - `webhook`
- Signal (via signal-cli-rest-api)* - `signal`
- Join* - `join`
- Prowl* - `prowl`
- Pushcut* - `pushcut`
- Pushsafer* - `pushsafer`
- Simplepush* - `simplepush`
- Mailgun (email)* - `mailgun`
- SendGrid (email)* - `sendgrid`
- Run a program - `exec` (gets title and message as arguments and as GMD_TITLE / GMD_MESSAGE; started without a shell)

\* implemented from the service's API but not yet tested against the real service. ntfy was tested against its Docker image; for Signal only the connection check and the server's "not registered" answer were tested, without a registered number.

Notification events (per media group):
- `added_download` - a release was sent to a download client
- `added_data` - a file was organized into the library
- `upgraded_data` - an organized file replaced older ones
- `added_to_list` - an entry was added to one of the group's lists
- `added_to_db` - a new movie/series/book/audiobook/album was added to the database

Accounts' messages to the admin can be forwarded to any of these (`admin_contact_notifications`).

### Optional helper services

None of these are needed; each adds a feature when its address is set in the General configuration.

| Setting | Service | Adds |
|---|---|---|
| `whisper_url` | Whisper ASR webservice (e.g. `onerahmet/openai-whisper-asr-webservice`) | spoken-language detection of untagged audio tracks, lyrics for karaoke |
| `karaoke_separation_url` | an AI vocal separation service (e.g. Demucs behind a small HTTP wrapper) | better karaoke: the singing removed by AI instead of a filter |
| `photo_ai_url` | Immich machine-learning container (`ghcr.io/immich-app/immich-machine-learning`) | content tags and face grouping of photos |
| `headless_chrome_url` | browserless Chrome (e.g. `ghcr.io/browserless/chromium`) | scraper lists from sites that only serve a real browser |
| `igdb_client_id` / `screenscraper_*` | IGDB (Twitch app), ScreenScraper account | wanted games, game covers |

## Media Templates

- Movies, Series, Music, Books, Audiobooks - each can have several groups, and each group can contain several feeds and folders, its own qualities and naming
- Pictures (`[[media.pictures]]`) and Games (`[[media.games]]`) - folders for the Photos and Games pages; accounts see a group when it is among their media groups

## RAM Usage

Measured on a production instance (Docker, all media types, Photos and Games enabled, November 2026):

- **Working set of the program: about 450-600 MiB** most of the time, short peaks of **about 750-800 MiB** during large scans, imports and searches
- On top of that the kernel's **file cache** of the container grows while files are scanned, served or converted (up to 2-3 GiB in our measurement); it is freed again when memory is needed elsewhere and isn't used by the program itself
- ffmpeg processes for video conversion, thumbnails and karaoke run separately and add their own memory while they run
- A container memory limit of 2-4 GB works well

## Get started

- Guide for Docker:
  - create a compose file with the following content:
  ```
  services:
    media_downloader:
      image: kellerman81/go_media_downloader:latest
      volumes:
        - /mnt/user/go_media_downloader/databases:/app/databases
        - /mnt/user/go_media_downloader/logs:/app/logs
        - /mnt/user/go_media_downloader/config:/app/config
      ports:
        - 9094:9090
  ```
  - Start the container -> the config and the databases will be created
  - Open the web interface: the setup wizard walks you through the first configuration (or stop the container and edit `config.toml` by hand)
  - Start the container again if you edited the config by hand -> the metadata will be downloaded and the scheduler will be started (if enabled)

- Guide for Windows/Linux:
  - Download latest [release](https://github.com/Kellerman81/go_media_downloader/releases) for your OS
  - Run the go_media_downloader executable -> it creates an example config if none is found
  - Use the setup wizard in the web interface, or edit `config.toml` by hand

- directly after the start the console output (with Docker: the container log, e.g. `docker logs media_downloader`) shows the address of the web interface with the username and password to log in, e.g. `Web UI: http://localhost:9090/api/admin (user 'admin', password '...')` - the password is the `webapikey` from the general settings of your config
- it will first build the IMDb cache and then start importing your feeds, get metadata and scan/match the data - depending on your library size this can take several hours
- after the initial scan the scheduler looks for new releases and new/missing files in your folders and refreshes your feeds
- if you want to use Trakt, TMDB or OMDb you need API keys from them (note: Trakt currently requires a paid account (Trakt VIP) for API access)

Find the API Documentation after start at:
http://{server}:{port}/swagger/index.html
or with more features but maybe not as current:
https://go-media-downloader.readme.io/


## After first Start - Trakt Authorize

- (This part is optional and only needed for private Trakt lists and the watched sync)
- Note: Trakt currently requires a paid account (Trakt VIP) for API access - every Trakt feature (lists, trending/popular/anticipated, metadata) needs one
- The preferred way is the web interface, which runs the steps below for you
- By hand:
  - Create an application within Trakt: https://trakt.tv/oauth/applications - redirect url needs to be: http://localhost:9090
  - Put ClientID and Secret into the config.toml and start the app
  - Open http://{server}:{port}/api/trakt/authorize?apikey={apikey} to get a url to open, and open it in a browser
  - Open http://{server}:{port}/api/trakt/token/{code}?apikey={apikey} to get the token and save it - the code is in the url from the step above
  - This is needed only once every 3 months when the token expires

## Donate

[Donate](https://www.paypal.com/donate/?hosted_button_id=QHYKHZXFNGQ2N)

## Examples

- Look into [Wiki](https://github.com/Kellerman81/go_media_downloader/wiki)
- config: Movies FR and EN as Groups with the same or different feeds - Folders have to be different for the group (don't mix for example english and French Movies) - Use Different Qualities for each group! in the qualities are the Downloader/Indexer Definitions thats why - also please let the downloader place them in different directories otherwise they might mix
- exceptions: if a movie/show is in multiple lists i try to exclude them from the others (can be done in the config) so that i have the movie/show only in the list with the highest quality - if a movie/show is in 2 lists with different qualities the release would be constantly redownloaded
- if you want more help start a discussion - the system is running stable for some time now
- TmDBDiscover Hallmark Movies: tmdb_discover = ['include_video=true&sort_by=primary_release_date.desc&with_companies=4056&with_genres=10749|10751|35'] 

## History

From the [releases and tags](https://github.com/Kellerman81/go_media_downloader/tags):

| Version | Date | Highlights |
|---|---|---|
| 0.1 | 2022-04 | First release: movies and series, IMDb cache, Newznab search, NZBGet, SABnzbd, qBittorrent, Deluge, rTorrent and Transmission, scheduler, API, a first admin interface |
| 0.2 | 2023-02 | Big rewrite for memory and speed (new file walker, projects split into packages) |
| 0.2.2 | 2024-03 | Cron schedules, caching options, episode runtimes, JSON indexer output |
| 0.2.4 | 2025-02 | TMDB Discover and TMDB lists as feeds |
| 0.2.5 - 0.2.6 | 2025-06 | Tests, updated modules, database and worker pool rework |
| 0.2.7 | 2025-07 | The new web interface (`/api/admin`), ARM64 builds, Windows Docker image |
| 0.2.8 | 2025-12 | Web interface extended, settings synchronisation reworked |
| 0.3.0 | 2026-04 | Music and audiobook support with their meta sources (MusicBrainz, AcoustID, Last.fm, Discogs, Deezer, iTunes, Audible, Audnex, ...), Add Media search, calendar |
| 0.3.1 | 2026-05 | Bug fixes |
| 0.3.2 | 2026-07 | Better music matching, Wanted page, IRC announce feeds, duplicate cleanup, indexer statistics, disk space checks |
| 0.3.3 | 2026-09 | Setup wizard, connection and path checks, scraper throttling, books jobs |
| 0.3.4 - 0.3.7 | 2026-11 | More tests, Docker fixes, music/series matching and RAM fixes |
| 0.3.8 | 2026-11 | Eight more download clients (aria2, Flood, uTorrent, rqbit, Tribler, NZBVortex, Download Station, ...), download tracking, a dozen more notification services and `exec`, match tester, "remember me" login |
| 0.4.0 | 2026-11 | Spoken-language detection of audio tracks with Whisper |
| 0.4.2 | 2026-11 | Better audiobook file detection |
| 0.5 - 0.5.1 | 2026-11 | Library and player in the browser, accounts and roles, requests, Plex/Jellyfin libraries, quality priorities page, setup wizard checks and recommendations |
| 0.5.2 | 2026-11 | Collections, Continue watching, trailers, play history, exclusions, file reports, playback statistics, the desktop player app and app mode |
| 0.5.3 | 2026-11 | German interface, reworked config forms and help, artists and cast, favorites, playlists and smart playlists, e-book reader, watched-state sync, WebDAV, Jellyfin API, Subsonic, OPDS and DLNA |
| 0.5.4 | 2026-11 | Photos, Games (EmulatorJS, DOSBox, ScummVM, Boxedwine), share links, shared parts of media groups, messages to the admin, Chromecast/AirPlay, karaoke, subtitle styling, AdminKit 4.1 interface |

## References

This Program uses the following API's (if wanted and if you register your own API key)

Movies / Shows
- [IMDB](https://www.imdb.com/)
- [OMDB](https://www.omdbapi.com/)
- [TheMovieDB](https://www.themoviedb.org/)
- [Trakt.tv](https://www.trakt.tv/)
- [TheTVDB](https://thetvdb.com/)
- [TVmaze](https://www.tvmaze.com/)
- [Plex](https://www.plex.tv/)
- [Jellyfin](https://jellyfin.org/)

Music
- [MusicBrainz](https://musicbrainz.org/doc/MusicBrainz_API)
- [AcoustID](https://acoustid.org/webservice)
- [Last.fm](https://www.last.fm/api)
- [Discogs](https://www.discogs.com/developers)
- [Deezer](https://developers.deezer.com/api)
- [TheAudioDB](https://www.theaudiodb.com/api.php)
- [iTunes](https://developer.apple.com/library/archive/documentation/AudioVideo/Conceptual/iTuneSearchAPI)
- [Lyrics.ovh](https://lyrics.ovh/)
- [LRCLib](https://lrclib.net/)

Audiobooks
- [Audnex](https://api.audnex.us/)
- [Audible](https://www.audible.com/)

Books
- [OpenLibrary](https://openlibrary.org/)
- [Goodreads](https://www.goodreads.com/)

Photos
- [OpenStreetMap Nominatim](https://nominatim.org/)
- [Immich machine learning](https://immich.app/)

Games
- [IGDB](https://www.igdb.com/)
- [ScreenScraper](https://www.screenscraper.fr/)
- [EmulatorJS](https://emulatorjs.org/)
- [DOSBox Pure](https://codeberg.org/schelling/dosbox-pure)
- [ScummVM](https://www.scummvm.org/) (browser build: [scummvm.kuendig.io](https://scummvm.kuendig.io/))
- [Boxedwine](https://www.boxedwine.org/)

Downloaders
- [NZBGet](https://nzbget.com/)
- [SABnzbd](https://sabnzbd.org/)
- [NZBVortex](https://www.nzbvortex.com/)
- [qBittorrent](https://www.qbittorrent.org/)
- [rTorrent](https://github.com/rakshasa/rtorrent)
- [Deluge](https://deluge-torrent.org/)
- [Transmission](https://transmissionbt.com/)
- [Vuze](https://www.vuze.com/)
- [aria2](https://aria2.github.io/)
- [Flood](https://flood.js.org/)
- [uTorrent](https://www.utorrent.com/)
- [rqbit](https://github.com/ikatson/rqbit)
- [Tribler](https://www.tribler.org/)
- [Synology Download Station](https://www.synology.com/dsm/packages/DownloadStation)

Notifications
- [Pushover](https://www.pushover.net/)
- [Pushbullet](https://www.pushbullet.com/)
- [Gotify](https://gotify.net/)
- [Apprise](https://github.com/caronc/apprise)
- [Discord Webhooks](https://support.discord.com/hc/en-us/articles/228383668-Intro-to-Webhooks)
- [Slack Incoming Webhooks](https://api.slack.com/messaging/webhooks)
- [Telegram Bots](https://core.telegram.org/bots)
- [ntfy](https://ntfy.sh/)
- [signal-cli-rest-api](https://github.com/bbernhard/signal-cli-rest-api)
- [Join](https://joaoapps.com/join/)
- [Prowl](https://www.prowlapp.com/)
- [Pushcut](https://www.pushcut.io/)
- [Pushsafer](https://www.pushsafer.com/)
- [Simplepush](https://simplepush.io/)
- [Mailgun](https://www.mailgun.com/)
- [SendGrid](https://sendgrid.com/)

For a list of the used Go Modules please look into the go.mod File in pkg/main and pkg/imdb

## Known issues

- Currently it may happen that new series won't be searched - use /api/series/search/id/123 endpoint in that case once  after that it will update
- currently movies/series in different languages need to be in diffent root folders - ex. /share/Movies_EN and ..Movies_FR
- If a movie or episode isn't imported after download you might need to disable the runtime check
- it can happen that an updated episode file doesnt remove the old file
- Games: Windows 3.x games that start Windows 3.1 itself can't run in the browser's DOSBox (it crashes there); they run in Boxedwine, which can't mount their CD - those that need the CD to play won't start
