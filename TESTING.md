# Testing against the mock server

`pkg/mockserver` stands in for every outside service go_media_downloader
talks to. With it, a test install searches, downloads, organizes and
notifies like a live system, without accounts, API keys, indexers or real
downloads. This guide covers how to start and stop the mock, how to point the
app at it, and how to run and check a test.

> **Never point a production install at the mock.** Use a separate test
> install or the screenshot demo (`screenshot-demo/`). Requests sent to the
> mock never reach the real services, so the real downloads, lists and
> notifications stop for as long as the app runs in test mode.

## Contents

1. [How it works](#how-it-works)
2. [Start and stop the mock](#start-and-stop-the-mock)
3. [Point the app at the mock](#point-the-app-at-the-mock)
4. [Test run in the screenshot demo](#test-run-in-the-screenshot-demo)
5. [What to test](#what-to-test)
6. [Watching what happens](#watching-what-happens)
7. [Testing provider code from Go](#testing-provider-code-from-go)
8. [Pitfalls](#pitfalls)
9. [Cleaning up](#cleaning-up)

## How it works

- **The switch:** when pkg/main starts with the environment variable
  `GMD_MOCK_SERVER=http://127.0.0.1:9800`, every outgoing HTTP request goes
  to that address instead of its real host. Requests to `127.0.0.1` and
  `localhost` are the exception. The original host travels in the header
  `X-Gmd-Mock-Host`. The code is `pkg/main/apiexternal_v2/base/mock.go`.
  At startup the log shows the warning "Test mode: every outgoing request
  goes to the mock server". Without the variable nothing changes.
- **Routing:** the mock picks the service by the original host:
  - Services with a fixed address answer under their real host name:
    TMDB, TheTVDB (v2), OMDb, TVmaze, Trakt, Audible catalogue search,
    OpenLibrary book search, the image hosts, Pushover,
    Pushbullet, Telegram, Join, Prowl, Pushcut, Pushsafer, Simplepush,
    SendGrid, Mailgun, ntfy.sh, Discord and Slack.
  - Services the config names by host get a `<service>.mock` host name:
    - indexers: `indexer.mock` or `newznab.mock` (NZB links), `torznab.mock`
      (magnet links)
    - download clients: `sabnzbd.mock`, `nzbget.mock`, `qbittorrent.mock`,
      `transmission.mock`, `vuze.mock`, `deluge.mock`, `rtorrent.mock`,
      `aria2.mock`
    - self-hosted notifications: `gotify.mock`, `apprise.mock`,
      `webhook.mock`, `signal.mock`, `ntfy.mock`

    A prefix is allowed: `box2.sabnzbd.mock` is SABnzbd too, so two clients
    of one type can be told apart on the dashboard.
  - Mail (the `sendmail` notification) goes to the mock's SMTP port.
  - Any other host gets HTTP 404 "not mocked" and shows in red on the
    dashboard.
- **Test data:** one invented catalog with the same ids at every service:

  | Kind | IMDb | Other ids | Titles |
  |---|---|---|---|
  | Movies | `tt7700001`–`tt7700005` | TMDB and Trakt 770001–770005 | The Mock Heist (2021), Placeholder Dreams (2023), Stub Runner (2024), Der Testlauf (2022, German), Fixture of the Future (unreleased, 2026-12-24) |
  | Series | `tt7700101`–`tt7700103` | TMDB, TheTVDB, TVmaze and Trakt 770101–770103 | Mockville (continuing, 3 seasons), Breaking Stubs (ended, 2 seasons), Die Attrappe (German, continuing) |
  | Book | – | OpenLibrary work `OL770001W` | The Mock Manuscript by Ada Placeholder (2021); found by title and author |
  | Audiobook | – | Audible ASIN `MOCK770001` | The Mock Recording by Parker Example, read by Robin Sample; found by title and author |

  The last season of a continuing series airs around today, so the
  calendar and missing-episode searches have something to show. The
  indexers offer each title in five qualities (2160p, 1080p BluRay,
  1080p WEB-DL, 720p, German DL). A search for anything else (books, music,
  audiobooks, comics, games) gets releases named after the search text.
- **Downloads:** a download client keeps what it was given. It reports the
  download as running until `-complete` has passed, then as finished. With
  `-downloads` set, the finished release is written there as
  `<category>/<release>/<release>.<ext>`, or `<release>/…` without a
  category. Videos are a copy of `-sample`; other kinds get a small
  placeholder. The file is dated an hour back, so the organizer takes it
  at once.

The screenshot demo uses `tt88…` and `tt99…`. Don't move the mock's
catalog into those ranges.

## Start and stop the mock

**Build it** (Go 1.26+, standard library only). It's its own module, so
run this inside its folder:

```sh
cd pkg/mockserver
go build -o /tmp/gmd-mock/mockserver .
```

`go run .` works too, but a built binary is easier to stop.

**Options:**

| Option | Default | Meaning |
|---|---|---|
| `-addr` | `127.0.0.1:9800` | HTTP address of the mock and its dashboard |
| `-addr-file` | empty | Write the listening HTTP URL to this file, including the port selected when `-addr` uses port 0 |
| `-smtp` | `127.0.0.1:2525` | SMTP address for mail (empty: off) |
| `-downloads` | empty | Folder for finished downloads (empty: the clients only report them) |
| `-sample` | empty | Video copied as the content of finished video downloads |
| `-complete` | `20s` | How long a download takes |
| `-example-config` | | Print the config.toml entries for all services and exit |

**Start it in the foreground** (stop with Ctrl+C):

```sh
mkdir -p /tmp/gmd-mock/downloads
/tmp/gmd-mock/mockserver -downloads /tmp/gmd-mock/downloads \
  -sample /path/to/small-video.mp4 -complete 15s
```

**Or start it in the background** with a log file:

```sh
setsid nohup /tmp/gmd-mock/mockserver -downloads /tmp/gmd-mock/downloads \
  -sample /path/to/small-video.mp4 > /tmp/gmd-mock/mock.log 2>&1 &
```

**Stop it:**

```sh
kill $(pgrep -x mockserver)
```

Use `pgrep -x` (exact process name). `pkill -f mockserver` also matches
any shell whose command line contains "mockserver" and can kill that
shell.

**Check that it runs:** `curl -s http://127.0.0.1:9800/_mock/requests`
answers `[]` or a list of requests. If the start fails with `bind: address
already in use`, an older instance is still running: stop it first.

The mock keeps everything in memory. A restart forgets its downloads: the
app then sees them disappear from the client.

## Point the app at the mock

1. **Get the config entries.** `/tmp/gmd-mock/mockserver -example-config`
   prints `[general]` keys plus `[[indexers]]`, `[[downloader]]`,
   `[[paths]]` and `[[notification]]` entries for every mocked service.
   Copy the ones you need into the test install's `config.toml`, or change
   its existing entries to the `.mock` host names.
2. **Set up a media group to use them**, for example `[[media.movies]]`:
   - `structure = true`: otherwise the organizer refuses with "structure not
     allowed".
   - `naming` set, e.g.
     `"{{.Dbmovie.Title}} ({{.Dbmovie.Year}})/{{.Dbmovie.Title}} ({{.Dbmovie.Year}}) [{{.Source.Resolution}} {{.Source.Quality}}]"`:
     with an empty naming the import fails with "generating filename".
   - `data_import = [{template_path = '<paths entry of the mock's -downloads folder>'}]`
   - `notification = [...]` with events `added_download` and `added_data`.
     For `added_download` the template fields are `.Dbmovie.Title` and so
     on, not `.Title`.
   - The group's quality has a `[[quality.indexers]]` entry with the mock
     indexer and a mock download client.
3. **Metadata keys:** `themoviedb_apikey`, `omdb_apikey`,
   `trakt_client_id` and `trakt_client_secret` must be set (any value), and
   the `*_meta_source_*` switches on, or the app never asks those services.
4. **Start the app with the variable:**

   ```sh
   GMD_MOCK_SERVER=http://127.0.0.1:9800 ./go_media_downloader
   ```

   Check the log for the warning "Test mode: every outgoing request goes
   to the mock server". If it's missing, the variable didn't reach the
   process.

The paths in the config are the paths **the app** sees. The mock's
`-downloads` is the path the mock sees. In Docker or in the demo's mount
namespace these differ; both must name the same folder.

## Test run in the screenshot demo

The demo (`screenshot-demo/`, see its README) has every media type and a
full config, so it's the quickest test system. It runs in a private mount
namespace where the folder is `/mnt/demo`. A checkout has only its
scripts: `screenshot-demo/build_demo.sh` makes the app, the config, the
database and the media once (a few minutes; it needs Go, Python 3 with
Pillow, ffmpeg and curl). Run `reset.sh` after a test (see
[Cleaning up](#cleaning-up)): it puts back the config and database as the
build made them.

**1. Build and start the mock.** Use the demo's `temp/mockdl` as the
download folder and one of its small videos as the sample:

```sh
D="$PWD/screenshot-demo"
mkdir -p "$D/temp/mockdl"
(cd pkg/mockserver && go build -o /tmp/gmd-mock/mockserver .)
setsid nohup /tmp/gmd-mock/mockserver -downloads "$D/temp/mockdl" \
  -sample "$D/media/movies/Foxes in the Snow (2017)/Foxes in the Snow (2017) 1080p WEB-DL.mp4" \
  -complete 15s > /tmp/gmd-mock/mock.log 2>&1 &
```

**2. Point the demo config at the mock** (`screenshot-demo/config/config.toml`):

| Setting | Demo value | Test value |
|---|---|---|
| `[[indexers]]` NZBgeek `url` | `https://indexer.example.org` | `http://indexer.mock` |
| `[[indexers]]` Torrents `url` | `https://prowlarr.example.org/1/api` | `http://torznab.mock` (or leave it: it then only logs 404s) |
| `[[downloader]]` SABnzbd `hostname` | `sabnzbd.example.org` | `sabnzbd.mock` |
| `[[downloader]]` qBittorrent `hostname` | `qbittorrent.example.org` | `qbittorrent.mock` |
| `[[notification]]` Phone (ntfy) `server_url` | `https://ntfy.example.org` | `http://ntfy.mock` |
| `[[notification]]` Mail `smtp_server`, `smtp_port` | `mail.example.org`, `587` | `127.0.0.1`, `2525` |
| `[[paths]]` Downloads `path` | `/mnt/demo/media/downloads` | `/mnt/demo/temp/mockdl` |
| `[general]` `themoviedb_apikey`, `omdb_apikey`, `trakt_client_id`, `trakt_client_secret` | empty | `mock` |
| `[general]` `movie_meta_source_tmdb`, `_omdb`, `_trakt`, `serie_meta_source_tmdb`, `_trakt` | `false` | `true` |
| `[[media.movies]]` `structure` | `false` | `true` |
| `[[media.movies]]` `naming` | empty | the naming above |
| `[[media.movies]]` `data_import` | `[]` | `[{template_path = 'Downloads'}]` |
| `[[media.movies]]` `notification` | `[]` | `[{template_notification = 'Phone', event = 'added_download', title = 'Grabbed', message = '{{.Dbmovie.Title}}'}, {template_notification = 'Mail', event = 'added_data', title = 'Imported {{.Title}}', message = '{{.Targetpath}}'}]` |
| `[general]` `log_level` (optional) | `Info` | `Debug`: shows why files are skipped |

**3. Build and start the app:**

```sh
(cd pkg/main && go build -o ../../screenshot-demo/app .)
cd screenshot-demo
GMD_MOCK_SERVER=http://127.0.0.1:9800 setsid ./run.sh &
```

The app answers on <http://127.0.0.1:9393> (`admin` / `mysecure`) after a
few seconds. A config change needs a restart:
`kill $(cat app.pid)`, then start `run.sh` again with the variable.

**4. Add a movie.** Either in the browser (Add Media, search "Mock
Heist", list Favorites, quality HD), or with curl. The admin API needs a
session and the CSRF token:

```sh
J=/tmp/gmd-mock/cookies.txt; B=http://127.0.0.1:9393/api
curl -s -c $J -b $J -o /dev/null $B/login
curl -s -c $J -b $J -o /dev/null -X POST $B/login \
  --form-string username=admin --form-string password=mysecure
CSRF=$(awk '$6=="csrf_token"{print $7}' $J)
curl -s -c $J -b $J -H "X-CSRF-Token: $CSRF" -X POST $B/admin/add/movie \
  --form-string tmdb_id=770001 --form-string movie_list=Favorites \
  --form-string movie_quality_profile=HD
```

Expected: `{"success":"Movie added successfully to Favorites"}`, and in
the mock log a TMDB request for `/3/movie/770001`.

**5. Search it.** The demo has `scheduler_disabled = true`, so nothing
runs by itself: start each step by hand. The `/api/movies/...` routes take
the API key:

```sh
ID=<movies.id of the new entry>   # e.g. from Database > movies, or the library
curl -s "$B/movies/search/id/$ID?apikey=mysecure"
```

Expected in the mock log, in this order:
- an `indexer` search for `The Mock Heist 2021`
- `sabnzbd … download added`
- `ntfy message "Grabbed"`

**6. Let it finish and import it.** After `-complete` the mock writes the
release to `temp/mockdl/`. The app's check of the download clients (every
2 minutes) logs "Download state changed … to completed". Then start the
import:

```sh
curl -s "$B/movies/job/structure/Movies?apikey=mysecure"
```

Expected:
- the file moves to `media/movies/The Mock Heist (2021)/…`
- the downloader log says "Folder removed"
- the mock shows `sendmail message "Imported The Mock Heist"`

**7. Clean up**: see [Cleaning up](#cleaning-up).

## What to test

| Area | How | What should happen |
|---|---|---|
| Movie metadata | Add Media with TMDB id 770001–770005 | Title, year, genres, cast, certifications filled in; the mock logs `tmdb` requests |
| Series metadata | Add Media with TMDB id 770101–770103, then a full refresh | Seasons and episodes from TheTVDB (`/series/<id>/episodes`) |
| Usenet search and grab | Search a catalog movie or episode | NZB from `indexer.mock`, download at the configured Usenet client |
| Torrent search and grab | A quality whose indexer is `torznab.mock` and a torrent client | Magnet link sent to qBittorrent, Transmission, Deluge, rTorrent or aria2 |
| Each download client | Swap the `template_downloader` of the quality | Download appears on the mock's dashboard under that client, then finishes |
| Download state tracking | Wait for the check of the download clients | "Download state changed" added → completed in the downloader log |
| Import | Structure job of the group | File in the library, source folder removed |
| Notifications | Events `added_download`, `added_data`, …; or the Test button of a notification on the config page | Message on the dashboard with the rendered title and text |
| Mail | `sendmail` notification to `127.0.0.1:2525`; account mails (`user_mail_notification`) | Subject and plain text on the dashboard |
| Lists | Trakt or TMDB list types (popular, trending, user lists) | The catalog titles come in |
| Other media types | Book, music, audiobook or comic search | Releases named after the search; the downloads get `.epub`, `.flac`/`.mp3`, `.m4b` or `.cbz` placeholders. These don't import as real media. |
| Error handling | Stop the mock while the app runs, or configure a host the mock doesn't know | Connection errors or 404 "not mocked" handled and logged, no crash |

Not mocked yet: Plex, Jellyfin and Emby, the less common download clients
(Flood, uTorrent, rqbit, Tribler, NZBVortex, Download Station), music and
game metadata (MusicBrainz, IGDB, …), audiobook detail and chapter APIs,
TheTVDB v4 and the IMDb
dataset download (`init_imdb`). Requests to them show as 404 on the
dashboard.

## Watching what happens

- **Dashboard:** <http://127.0.0.1:9800/_mock> (refreshes every 5 s)
  lists:
  - the messages and mails that arrived
  - the downloads with client, category, progress and target folder
  - the last 300 requests, with requests to unknown services in red
- **JSON:** `/_mock/messages`, `/_mock/downloads`, `/_mock/requests`, e.g.
  `curl -s http://127.0.0.1:9800/_mock/messages`. Good for scripted checks.
- **Reset:** the "Clear everything" button, or
  `curl -X POST http://127.0.0.1:9800/_mock/reset`. It clears the requests,
  messages and downloads; files already written stay.
- **Mock log:** one line per request (`service status method host/path`)
  plus "download added", "download finished" and "message" lines.
- **App logs:**
  - `logs/downloader.log` has the search, grab, download state and import
    steps. With `log_level = 'Debug'` it also says why a file was skipped.
  - `logs/errors.log` has template errors, unreachable services and failed
    imports.

## Testing provider code from Go

From `pkg/main`, run the provider package as usual:

```sh
go test -count=1 -v ./apiexternal_v2/providers
```

`TestMockProviders` builds the sibling mock server, starts it on a free
loopback port, and runs the provider tests through the app's mock HTTP
transport. It checks metadata, Newznab and Torznab search, NZB and torrent
submission and queue state, and notification delivery. It stops the server
afterwards. It also runs with `-short`. Use `-count=1` after changing the
sibling mock module so Go reruns the integration test.

For application-level tests, wrap the test body with `mocktest.Run` from
`pkg/main/internal/mocktest`. It uses the same server and transport as the
provider suite. Root-package lookup tests fetch the invented catalog through
the provider registry. The importfeed test checks an Audible search miss,
an OpenLibrary fallback, and the resulting list entry. The API report test
checks the notification recorded at `/_mock/messages`.

Use focused `httptest` handlers when a test needs a particular response
shape, error sequence, or fixture absent from the shared catalog. Tests that
inspect an individual provider call can continue using fake clients.

To select an individual group, use `-run`. To reuse a running test mock,
set its address as well.

```sh
go test -count=1 -v -run 'TestMockProviders/downloads' ./apiexternal_v2/providers
GMD_MOCK_SERVER=http://127.0.0.1:9800 go test -count=1 -v -run 'TestMockProviders/downloads' ./apiexternal_v2/providers
```

Add checks for supported services to `mockserver_test.go`. Live tests in the
top-level provider package require `GMD_LIVE_PROVIDER_TESTS=1` and skip in short
or mock mode. Some live download tests submit a real torrent on your LAN.
To run a specific live test, configure that test and select it explicitly
with `-run`.

The mock's own tests run in its folder:
`cd pkg/mockserver && go vet . && go test -race .`

## Pitfalls

| Symptom | Cause | Fix |
|---|---|---|
| No requests reach the mock | The app was started without `GMD_MOCK_SERVER`, or the variable didn't reach it (e.g. `sudo`, a service unit) | Look for the "Test mode" warning in the log |
| `bind: address already in use` | An older mock still runs | `kill $(pgrep -x mockserver)` |
| Add Media: "Movie already exists" | The id is already in the database (the demo uses tt99…/tt88…) | Use the catalog ids tt77… |
| Grab without notification; `errors.log`: "can't evaluate field Title in type *downloader.downloadertype" | Wrong template field for `added_download` | `{{.Dbmovie.Title}}`, `{{.Dbserie.Seriename}}`, … (wiki, Groups) |
| "structure not allowed" | `structure = false` in the group | Set it to `true` |
| "skipped - folder has recently modified files" | Files changed in the last minutes (e.g. copied by hand) | Wait, or `touch -d '-1 hour'` the files and folders |
| "skipped - too many files" | Two releases in one folder below the import path | One folder per release; don't use a shared client subfolder |
| "generating filename" | Empty `naming` in the group | Set a naming template |
| `mediainfo`/`ffprobe` errors, "organize_failed" | The finished file is a text placeholder | Start the mock with `-sample` pointing to a real small video |
| The import job does nothing after a failed attempt | Failed files are on the unmatched list and skipped | Remove them under Database > `movie_file_unmatcheds` (or the series table), then run the job again |
| "skipped Job" for refresh or other jobs | `scheduler_disabled = true` (demo) | Start the steps one by one through the API or admin pages |
| Series added in Add Media has no episodes | Known app bug (FINDINGS_LOG, 2026-12-06) | A full refresh fetches them |
| Download vanished from the client | The mock was restarted (it keeps everything in memory) | Search again |

## Cleaning up

**Screenshot demo:**

```sh
kill $(pgrep -x mockserver)
cd screenshot-demo
./reset.sh                          # stops the app, restores config.toml and data.db
rm -rf temp/mockdl "media/movies/The Mock Heist (2021)" "media/movies/Stub Runner (2024)"
git status --short .                # must be clean
```

`reset.sh` restores the config and the database. It doesn't remove what
the test imported into `media/`: delete the folders of the catalog titles
you imported.

**Own test install:** stop the mock and the app, and delete the mock's
`-downloads` folder. If the install is to talk to the real services again,
start it without `GMD_MOCK_SERVER`.
