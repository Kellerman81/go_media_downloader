package providers

import (
	"cmp"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/acoustid"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/audible"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/audnex"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/deezer"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/discogs"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/goodreads"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/itunes"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/lastfm"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/musicbrainz"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/openlibrary"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/theaudiodb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// RegisterBookMusicProviders creates the book, audiobook and music metadata
// providers from the general settings: at the start and after every save
// of the general settings, so music_meta_source_priority and
// audiobook_meta_source_priority apply without a restart.
func RegisterBookMusicProviders() {
	general := config.GetSettingsGeneral()
	if general == nil {
		return
	}

	// Initialize OpenLibrary provider (free, no API key required)
	if provider := openlibrary.NewProviderWithConfig(base.ClientConfig{
		Timeout:          30 * time.Second,
		RateLimitCalls:   cmp.Or(general.OpenLibraryLimiterCalls, 100),
		RateLimitSeconds: cmp.Or(int(general.OpenLibraryLimiterSeconds), 60),
		UserAgent:        general.UserAgent,
	}); provider != nil {
		SetOpenLibrary(provider)
		logger.Logtype(logger.StatusDebug, 0).Msg("Registered OpenLibrary provider")
	}

	var gr *goodreads.Provider

	if general.GoodreadsAPIKey != "" {
		gr = goodreads.NewProvider(general.GoodreadsAPIKey)
	}

	SetGoodreads(gr)

	// Each music provider is set exactly once: a new one when it is in the
	// priority list (all of them when the list is empty), nil otherwise, so
	// a source removed from the list stops being asked.
	on := make(map[string]bool)
	sources := config.GetMusicMetaSourcePriority()

	for sourceIndex := range sources {
		source := sources[sourceIndex]

		on[source] = true
	}

	var mb *musicbrainz.Provider

	if on["musicbrainz"] {
		mb = musicbrainz.NewProviderWithConfig(base.ClientConfig{
			Timeout:          30 * time.Second,
			RateLimitCalls:   cmp.Or(general.MusicBrainzLimiterCalls, 1),
			RateLimitSeconds: cmp.Or(int(general.MusicBrainzLimiterSeconds), 1),
			UserAgent:        general.UserAgent,
		})
	}

	SetMusicBrainz(mb)

	// API keys are already checked by GetMusicMetaSourcePriority.
	var ac *acoustid.Provider

	if on["acoustid"] {
		ac = acoustid.NewProviderWithConfig(base.ClientConfig{
			Timeout:          15 * time.Second,
			RateLimitCalls:   cmp.Or(general.AcoustIDLimiterCalls, 3),
			RateLimitSeconds: cmp.Or(int(general.AcoustIDLimiterSeconds), 1),
			UserAgent:        general.UserAgent,
		}, general.AcoustIDAPIKey)
	}

	SetAcoustID(ac)

	var lf *lastfm.Provider

	if on["lastfm"] {
		lf = lastfm.NewProvider()
	}

	SetLastFM(lf)

	var dc *discogs.Provider

	if on["discogs"] {
		if general.DiscogsToken != "" {
			dc = discogs.NewProviderWithToken(general.DiscogsToken)
		} else {
			dc = discogs.NewProvider()
		}
	}

	SetDiscogs(dc)

	var dz *deezer.Provider

	if on["deezer"] {
		dz = deezer.NewProvider()
	}

	SetDeezer(dz)

	var ad *theaudiodb.Provider

	if on["theaudiodb"] {
		ad = theaudiodb.NewProvider()
	}

	SetTheAudioDB(ad)

	var it *itunes.Provider

	if on["itunes"] {
		it = itunes.NewProvider()
	}

	SetITunes(it)

	logger.Logtype(logger.StatusDebug, 0).
		Strs("music", config.GetMusicMetaSourcePriority()).
		Strs("audiobook", config.AudiobookMetaSources()).
		Msg("Registered book, audiobook and music metadata providers")

	// Initialize Audnex provider (region-agnostic, provides chapter data)
	// unless audiobook_meta_source_priority leaves it out.
	var an *audnex.Provider

	if config.AudiobookMetaSourceOn("audnex") {
		an = audnex.NewProviderWithConfig(base.ClientConfig{
			Timeout:          30 * time.Second,
			RateLimitCalls:   cmp.Or(general.AudnexLimiterCalls, 10),
			RateLimitSeconds: cmp.Or(int(general.AudnexLimiterSeconds), 1),
			UserAgent:        general.UserAgent,
		})
	}

	SetAudnex(an)

	// Initialize Audible provider for US region (default)
	// Region-specific providers will be created on-demand based on media type configs
	if provider := audible.NewProviderWithConfig(base.ClientConfig{
		Timeout:          30 * time.Second,
		RateLimitCalls:   cmp.Or(general.AudibleLimiterCalls, 1),
		RateLimitSeconds: cmp.Or(int(general.AudibleLimiterSeconds), 2),
		UserAgent:        general.UserAgent,
	}, audible.RegionUS); provider != nil {
		SetAudible("us", provider)
		logger.Logtype(logger.StatusDebug, 0).
			Str("region", "us").
			Msg("Registered Audible provider (default US region)")
	}
}

// ReloadGeneralProviders re-creates every provider built from the general
// settings (keys, rate limits, source lists), so a saved or reloaded
// [general] section applies without a restart.
func ReloadGeneralProviders() {
	RegisterMetadataProviders()
	RegisterBookMusicProviders()
}
