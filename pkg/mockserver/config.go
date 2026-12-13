package main

// exampleConfig is printed by -example-config: the config.toml entries
// that point go_media_downloader at the mock. Merge them into a test
// install's config (not a production one); the names and hosts are free,
// only the "<service>.mock" host names choose what answers.
const exampleConfig = `# go_media_downloader config entries for the mock server (mockserver -example-config).
# Start pkg/main with GMD_MOCK_SERVER=http://127.0.0.1:9800 so every outgoing
# request goes to the mock; the hosts below are never resolved.

[general]
# Metadata: TMDB, OMDb, Trakt, TVmaze and TheTVDB answer from the mock's
# catalog (movies tt7700001-tt7700005, series tt7700101-tt7700103, TheTVDB
# ids 770101-770103). Any key works.
themoviedb_apikey = 'mock'
omdb_apikey = 'mock'
trakt_client_id = 'mock'
trakt_client_secret = 'mock'
movie_meta_source_tmdb = true
movie_meta_source_omdb = true
movie_meta_source_trakt = true
serie_meta_source_tmdb = true
serie_meta_source_trakt = true
serie_meta_source_priority = ['tvdb', 'tvmaze', 'tmdb', 'trakt']
# Books and audiobooks: OpenLibrary and Goodreads know "The Mock Manuscript"
# by Ada Placeholder (Goodreads id 770001, ISBN 9780000770010); Audible and
# Audnex "The Mock Recording" by Parker Example (ASIN MOCK770001, author
# MOCKA77001, with chapters).
goodreads_apikey = 'mock'
# Subtitles: any IMDb id gets one subtitle per language asked for.
opensubtitles_api_key = 'mock'
opensubtitles_user = 'mock'
opensubtitles_password = 'mock'
# Music: MusicBrainz, AcoustID, Last.fm, Discogs, Deezer, TheAudioDB and
# iTunes know "Placeholder Sessions" (2019) by The Mock Ensemble, three
# tracks; the Cover Art Archive has its cover. Last.fm, AcoustID and
# Discogs (search) need a key, any works.
lastfm_apikey = 'mock'
acoustid_apikey = 'mock'
discogs_token = 'mock'
theaudiodb_api_key = 'mock'
music_meta_source_priority = ['musicbrainz', 'acoustid', 'lastfm', 'discogs', 'deezer', 'theaudiodb', 'itunes']
# Media servers: Plex, Jellyfin and Emby with the catalog's movies and
# series. The first movie and Mockville S01E01 are watched there; Plex's
# watchlist and Jellyfin's/Emby's favorites hold two titles. Users:
# mock, admin. /_mock/mediaservers shows what the app changed.
plex_server_url = 'http://plex.mock:32400'
plex_token = 'mock'
jellyfin_server_url = 'http://jellyfin.mock:8096'
jellyfin_token = 'mock'
emby_server_url = 'http://emby.mock:8096'
emby_token = 'mock'
refresh_media_servers = true
movie_meta_source_plex = true
serie_meta_source_jellyfin = true
watched_sync_user = 'admin'
watched_sync_plex = true
watched_sync_plex_direction = 'both'
watched_sync_jellyfin_user = 'mock'
watched_sync_jellyfin_direction = 'both'
# Comics and games: AniList knows the manga Stub Hunter and Placeholder
# Quest (both on the list of AniList user "mock"), Comic Vine the comic
# Mock Saga (2015, three issues); IGDB knows Super Mock World (SNES),
# TheGamesDB Stub Quest (Sega Genesis), ScreenScraper the box art of
# "Super Mock World*" ROMs.
comic_vine_apikey = 'mock'
igdb_client_id = 'mock'
igdb_client_secret = 'mock'
thegamesdb_apikey = 'mock'
screenscraper_devid = 'mock'
screenscraper_devpassword = 'mock'
# Photo places (Nominatim) need no setting: positions resolve to Mockhausen
# (longitude < 10) or Placeholder City, Mockland; south of the equator to
# nothing.

[[indexers]]
name = 'MockNZB'
type = 'newznab'
url = 'http://indexer.mock'
apikey = 'mock'
enabled = true
rss_enabled = true

[[indexers]]
name = 'MockTorrents'
type = 'newznab'
# "torznab" in the URL makes it a torrent indexer (magnet links).
url = 'http://torznab.mock'
apikey = 'mock'
enabled = true
rss_enabled = true

# Download clients: every type the mock speaks. Finished downloads are
# written to the mock's -downloads folder as <folder>/<category>/<release>
# (no category: <folder>/<release>); point a [[paths]] entry used as a
# group's data_import at that folder.
[[downloader]]
name = 'MockSABnzbd'
type = 'sabnzbd'
hostname = 'sabnzbd.mock'
port = 8080
password = 'mock'
enabled = true

[[downloader]]
name = 'MockNZBGet'
type = 'nzbget'
hostname = 'nzbget.mock'
port = 6789
username = 'mock'
password = 'mock'
enabled = true

[[downloader]]
name = 'MockQBittorrent'
type = 'qbittorrent'
hostname = 'qbittorrent.mock'
port = 8080
username = 'mock'
password = 'mock'
enabled = true

[[downloader]]
name = 'MockTransmission'
type = 'transmission'
hostname = 'transmission.mock'
port = 9091
enabled = true

[[downloader]]
name = 'MockDeluge'
type = 'deluge'
hostname = 'deluge.mock'
port = 8112
password = 'mock'
enabled = true

[[downloader]]
name = 'MockRTorrent'
type = 'rtorrent'
hostname = 'rtorrent.mock'
port = 80
enabled = true

[[downloader]]
name = 'MockAria2'
type = 'aria2'
hostname = 'aria2.mock'
port = 6800
password = 'mock'
enabled = true

[[paths]]
name = 'MockDownloads'
# The mock's -downloads folder, as the app sees it.
path = '/tmp/gmd-mock/downloads'
allowed_video_extensions = ['.mkv', '.mp4']

# Notifications: each lands on the mock's dashboard (/_mock).
[[notification]]
name = 'MockMail'
type = 'sendmail'
smtp_server = '127.0.0.1'
smtp_port = '2525'
smtp_from_email = 'gmd@example.org'
smtp_to_email = 'admin@example.org'

[[notification]]
name = 'MockNtfy'
type = 'ntfy'
server_url = 'http://ntfy.mock'
recipient = 'gmd'

[[notification]]
name = 'MockGotify'
type = 'gotify'
server_url = 'http://gotify.mock'
apikey = 'mock'

[[notification]]
name = 'MockPushover'
type = 'pushover'
apikey = 'mock'
recipient = 'mock'

[[notification]]
name = 'MockTelegram'
type = 'telegram'
apikey = 'mock'
recipient = '1'

[[notification]]
name = 'MockDiscord'
type = 'discord'
server_url = 'https://discord.com/api/webhooks/1/mock'

[[notification]]
name = 'MockSlack'
type = 'slack'
server_url = 'https://hooks.slack.com/services/T0/B0/mock'

[[notification]]
name = 'MockWebhook'
type = 'webhook'
server_url = 'http://webhook.mock/hook'

[[notification]]
name = 'MockSignal'
type = 'signal'
server_url = 'http://signal.mock:8080'
sender = '+491701234567'
recipient = '+15551234567'

# In a media group: import from the mock's downloads and notify, e.g.
#   [[media.movies]]
#   naming = "{{.Dbmovie.Title}} ({{.Dbmovie.Year}})/{{.Dbmovie.Title}} ({{.Dbmovie.Year}}) [{{.Source.Resolution}} {{.Source.Quality}}]"
#   structure = true
#   data_import = [{template_path = 'MockDownloads'}]
#   notification = [{template_notification = 'MockNtfy', event = 'added_download', title = 'Grabbed', message = '{{.Dbmovie.Title}}'},
#                   {template_notification = 'MockMail', event = 'added_data', title = 'Imported {{.Title}}', message = '{{.Targetpath}}'}]
# and in its quality's [[quality.indexers]]: template_indexer = 'MockNZB', template_downloader = 'MockSABnzbd'.
`
