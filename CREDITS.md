# Credits

This Program uses the following API's (if wanted and if you register your own API key). The web interface names them, with the notices below, under **Help > Sources and credits**, together with the download clients and notification services.

<img src="https://raw.githubusercontent.com/Kellerman81/go_media_downloader/main/static/img/credits/tmdb.svg" alt="TMDB" height="16">

- This product uses the TMDB API but is not endorsed or certified by TMDB.
- Metadata provided by [TheTVDB](https://thetvdb.com). Please consider adding missing information or subscribing.
- Information courtesy of IMDb (https://www.imdb.com). Used with permission. (from the [IMDb Non-Commercial Datasets](https://data.imdb.com/non-commercial-datasets/), personal and non-commercial use only)
- OMDb data is licensed under CC BY-NC 4.0, TVmaze data under CC BY-SA 4.0, AcoustID data under CC BY-SA 3.0.
- Data provided by Discogs, Comic Vine and IGDB.com. Powered by Last.fm.
- Place names © OpenStreetMap contributors, ODbL.

Movies / Shows
- [IMDb Non-Commercial Datasets](https://data.imdb.com/non-commercial-datasets/)
- [OMDB](https://www.omdbapi.com/)
- [TheMovieDB](https://www.themoviedb.org/)
- [Trakt.tv](https://www.trakt.tv/)
- [TheTVDB](https://thetvdb.com/)
- [TVmaze](https://www.tvmaze.com/)
- [ThePornDB](https://theporndb.net/) (series with `source = "theporndb"`)
- [OpenSubtitles](https://www.opensubtitles.com/)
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

Comics
- [Comic Vine](https://comicvine.gamespot.com/)
- [AniList](https://anilist.co/)

Photos
- [OpenStreetMap Nominatim](https://nominatim.org/)
- [Immich machine learning](https://immich.app/)

Games
- [IGDB](https://www.igdb.com/)
- [ScreenScraper](https://www.screenscraper.fr/)
- [TheGamesDB](https://thegamesdb.net/)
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

Tools (programs the downloader runs, when installed)
- [FFmpeg / ffprobe](https://ffmpeg.org/): media analysis, thumbnails, transcoding for the player and apps
- [MediaInfo](https://mediaarea.net/MediaInfo): media analysis (alternative to ffprobe)
- [fpcalc (Chromaprint)](https://chromaprint.org/): audio fingerprints for AcoustID
- [metaflac (FLAC)](https://xiph.org/flac/): writing FLAC tags
- [rclone](https://rclone.org/): cloud backups
- [UnRAR](https://www.rarlab.com/rar_add.htm), [7-Zip](https://www.7-zip.org/), [UnZip (Info-ZIP)](https://infozip.sourceforge.net/UnZip.html), [GNU tar](https://www.gnu.org/software/tar/): unpacking downloads, comics and games
- [yt-dlp](https://github.com/yt-dlp/yt-dlp): searching and downloading from video and audio sites (External Sites)
- [Deno](https://deno.com/): JavaScript runtime yt-dlp uses for YouTube (shipped in the Docker image)

For a list of the used Go Modules please look into the go.mod File in pkg/main and pkg/imdb
