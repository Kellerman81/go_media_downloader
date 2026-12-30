// Command mockserver stands in for the external services of
// go_media_downloader - metadata APIs, indexers, download clients,
// notification services and a mail server - so pkg/main can run against
// it like against a live system, without accounts, keys or real downloads.
//
// Start it, then start pkg/main with GMD_MOCK_SERVER set to its address:
//
//	cd pkg/mockserver && go run . -downloads /tmp/gmd-mock/downloads
//	GMD_MOCK_SERVER=http://127.0.0.1:9800 ./go_media_downloader
//
// pkg/main then sends every outgoing HTTP request here (loopback addresses
// excepted), with the host it was meant for in the X-Gmd-Mock-Host header;
// the mock answers as that service:
//
//   - by the real host: TMDB, TheTVDB (v2), OMDb, TVmaze, Trakt, Audible
//     catalogue search, Audnex (books, chapters, authors), OpenLibrary book
//     search, Goodreads, OpenSubtitles, Nominatim, MusicBrainz and the
//     Cover Art Archive, AcoustID, Last.fm, Discogs, Deezer, TheAudioDB,
//     iTunes, LyricsOVH, LRCLIB, AniList, Comic Vine, IGDB (with the Twitch token),
//     TheGamesDB, ScreenScraper, the image
//     hosts (a placeholder JPEG), Pushover, Pushbullet, Telegram, Join,
//     Prowl, Pushcut, Pushsafer, Simplepush, SendGrid, Mailgun, ntfy.sh,
//     Discord and Slack;
//   - by a "<service>.mock" host name in the config: the indexers
//     (indexer.mock or newznab.mock for NZBs, torznab.mock for magnets), the
//     download clients (sabnzbd, nzbget, qbittorrent, transmission, vuze,
//     deluge, rtorrent, aria2), the media servers (plex, jellyfin, emby;
//     they remember watched state, favorites, the Plex watchlist,
//     playlists and refreshes) and the self-hosted notification services
//     (gotify, apprise, webhook, signal, ntfy). A prefix is allowed:
//     box1.sabnzbd.mock is SABnzbd too;
//   - mail (the sendmail notification) on the SMTP port (-smtp).
//
// mockserver -example-config prints the config.toml entries for all of
// them. Unknown hosts get HTTP 404 "not mocked" and show in red on the
// dashboard.
//
// The metadata services share one invented catalog: movies tt7700001 to
// tt7700005 (TMDB and Trakt ids 770001-770005), series tt7700101 to
// tt7700103 (TMDB, TheTVDB, TVmaze and Trakt ids 770101-770103). The
// indexers offer each in five qualities and answer any other search with
// releases named after the query.
//
// A download client keeps what it was given and reports it as downloading
// until -complete has passed, then as finished. With -downloads set, a
// finished download is written there as <category>/<release>/<release>.<ext>
// (a copy of -sample for videos, a placeholder otherwise), back-dated an
// hour so the organizer takes it at once; point a group's data_import path
// at that folder.
//
// http://<addr>/_mock lists the messages, downloads and requests that
// arrived; /_mock/messages, /_mock/downloads, /_mock/requests and
// /_mock/mediaservers give them as JSON, POST /_mock/reset clears them.
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:9800", "HTTP address")
	addrFile := flag.String("addr-file", "", "write the listening HTTP URL to this file (supports -addr with port 0)")
	smtpAddr := flag.String("smtp", "127.0.0.1:2525", "SMTP address of the mail sink (empty: off)")
	downloads := flag.String("downloads", "", "folder the download clients write finished downloads to (empty: they only report them)")
	sample := flag.String("sample", "", "file copied as the content of a finished video download (empty: a small placeholder)")
	after := flag.Duration("complete", 20*time.Second, "time a download takes")
	example := flag.Bool("example-config", false, "print the config.toml entries that use the mock and exit")
	flag.Parse()

	if *example {
		fmt.Print(exampleConfig)

		return
	}

	m := newMock(mockOptions{downloads: *downloads, sample: *sample, complete: *after})

	if *smtpAddr != "" {
		go func() {
			if err := m.serveSMTP(*smtpAddr); err != nil {
				log.Printf("smtp: %v", err)
			}
		}()
	}

	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}

	listeningURL := "http://" + listener.Addr().String()
	if *addrFile != "" {
		if err := os.WriteFile(*addrFile, []byte(listeningURL+"\n"), 0o600); err != nil {
			log.Fatal(err)
		}
	}

	log.Printf("mock server on %s (dashboard /_mock)", listeningURL)

	srv := &http.Server{Handler: m, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.Serve(listener); err != nil {
		log.Fatal(err)
	}
}
