package base

import (
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// providerPackageKinds are the provider log kinds of the provider packages
// (apiexternal_v2/providers/<name>); the rest log as "other" (indexers,
// media servers, list sources, ...).
var providerPackageKinds = make(map[string]string)

func init() {
	for kind, names := range map[string]string{
		logger.ProviderNotification: "apprise discord execcmd gotify join mailgun ntfy prowl pushbullet pushcut " +
			"pushover pushsafer sendgrid sendmail signal simplepush slack telegram webhook",
		logger.ProviderDownloader: "aria2 deluge downloadstation flood nzbget nzbvortex qbittorrent rqbit rtorrent " +
			"sabnzbd transmission tribler utorrent",
		logger.ProviderMetadata: "acoustid anilist audible audnex comicvine deezer discogs goodreads igdb itunes " +
			"lastfm lyrics musicbrainz omdb openlibrary opensubtitles screenscraper theaudiodb thegamesdb " +
			"theporndb tmdb trakt tvdb tvmaze",
	} {
		items := strings.Fields(names)
		for itemIndex := range items {
			name := items[itemIndex]

			providerPackageKinds[name] = kind
		}
	}
}

// callerProviderKind is the kind of the provider package that creates a
// client (the first caller frame in apiexternal_v2/providers/<name>).
func callerProviderKind() string {
	pcs := make([]uintptr, 8)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(3, pcs)])

	for {
		frame, more := frames.Next()
		if _, rest, ok := strings.Cut(frame.Function, "/apiexternal_v2/providers/"); ok {
			name, _, _ := strings.Cut(rest, ".")
			if kind := providerPackageKinds[name]; kind != "" {
				return kind
			}

			return logger.ProviderOther
		}

		if !more {
			return logger.ProviderOther
		}
	}
}

// logProviderRequest writes a sent request to the provider log of the
// client's kind.
func (bc *BaseClient) logProviderRequest(
	method, safeURL string,
	resp *http.Response,
	err error,
	took time.Duration,
) {
	status, level := 0, "info"
	if resp != nil {
		status = resp.StatusCode
	}

	if err != nil || status >= 400 {
		level = "error"
	}

	logger.Provider(bc.config.Kind, level).
		Str("provider", bc.config.Name).
		Str("method", method).
		Str("url", safeURL).
		Int("status", status).
		Int64("ms", took.Milliseconds()).
		Err(logger.RedactURLError(err)).
		Send()
}
