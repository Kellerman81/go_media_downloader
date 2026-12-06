package api

import (
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The config forms show a field only for the media types it concerns: in a
// media group the group's own type (data-group-type), on the other pages the
// type chosen in "Show settings for" (renderTypeFilter). Hidden fields stay
// in the form, so saving keeps their values.

// configTypeKeys are the media types of the filter, with their labels.
var configTypeKeys = []struct{ Key, Label string }{
	{"movie", "Movies"},
	{"serie", "Series"},
	{"music", "Music"},
	{"audiobook", "Audiobooks"},
	{"book", "Books"},
	{"comic", "Comics"},
	{"game", "Games"},
	{"picture", "Pictures"},
}

// mediaGroupTypeKey maps a media form's type (its [media.*] name) to its key.
var mediaGroupTypeKey = map[string]string{
	"movies": "movie", "series": "serie", "music": "music", "audiobooks": "audiobook",
	"books": "book", "comics": "comic", "games": "game", "pictures": "picture",
}

// Media type sets used by the field map.
const (
	typesVideo    = "movie serie"
	typesAudio    = "music audiobook"
	typesReading  = "book comic"
	typesDownload = "movie serie music audiobook book comic"
	typesIndexed  = typesDownload + " game" // searched on indexers
)

// configFieldTypes are the media types a config field concerns, by field
// name; a field not listed concerns all of them. Field names are unique
// across the forms, or mean the same where they repeat (Plex and Jellyfin
// servers of a list and of [general]).
var configFieldTypes = func() map[string]string {
	m := make(map[string]string)
	set := func(types string, names ...string) {
		for _, n := range names {
			m[n] = types
		}
	}

	// [general]: what reads each setting.
	set(typesDownload, "FailedIndexerBlockTime", "MoveBufferSizeKB", "UseFileBufferCopy",
		"DisableParserStringMatch", "UnrarPath", "UnzipPath", "TarPath", "SevenZipPath")
	set(typesVideo, "CertificationCountry", "AgeLimitShowUnrated",
		"TheMovieDBApiKey", "TraktClientID", "TraktClientSecret", "TraktRedirectUrl",
		"TraktLimiterSeconds", "TraktLimiterCalls", "TraktDisableTLSVerify", "TraktTimeoutSeconds",
		"TmdbLimiterSeconds", "TmdbLimiterCalls", "TheMovieDBDisableTLSVerify", "TmdbTimeoutSeconds",
		"PlexLimiterSeconds", "PlexLimiterCalls", "PlexTimeoutSeconds", "PlexDisableTLSVerify",
		"JellyfinLimiterSeconds", "JellyfinLimiterCalls", "JellyfinTimeoutSeconds", "JellyfinDisableTLSVerify",
		"PlexServerURL", "PlexToken", "JellyfinServerURL", "JellyfinToken",
		"PlayerVideoProfiles", "PlayerHWAccel", "PlayerHWDevice", "PlayerX264Preset", "PlayerCRF",
		"PlayerThreads", "PlayerThrottleSeconds", "PlayerToneMap", "PlayerToneMapAlgorithm",
		"PlayerNoVideoTranscode", "PlayerDeinterlace", "PlayerDeinterlaceDouble", "PlayerDownmixBoost",
		"PlayerUpscaleSharpen", "WatchedSyncUser", "WatchedSyncPlex", "WatchedSyncJellyfinUser",
		"WatchedSyncPlexDirection", "WatchedSyncJellyfinDirection", "WatchedSyncTraktDirection",
		"WatchedSyncEmbyUser", "WatchedSyncEmbyDirection",
		"MediainfoPath", "UseMediainfo", "UseMediaFallback", "HeadlessChromeURL")
	set("movie", "MovieMetaSourceImdb", "MovieMetaSourceTmdb", "MovieMetaSourceOmdb",
		"MovieMetaSourceTrakt", "MovieMetaSourcePlex", "MovieMetaSourceJellyfin",
		"MovieAlternateTitleMetaSourceImdb", "MovieAlternateTitleMetaSourceTmdb",
		"MovieAlternateTitleMetaSourceOmdb", "MovieAlternateTitleMetaSourceTrakt",
		"MovieMetaSourcePriority", "MovieRSSMetaSourcePriority", "MovieParseMetaSourcePriority",
		"OmdbAPIKey", "OmdbLimiterSeconds", "OmdbLimiterCalls", "OmdbDisableTLSVerify", "OmdbTimeoutSeconds")
	set("serie", "SerieAlternateTitleMetaSourceImdb", "SerieAlternateTitleMetaSourceTrakt",
		"SerieMetaSourceTmdb", "SerieMetaSourceTrakt", "SerieMetaSourcePlex", "SerieMetaSourceJellyfin",
		"SerieMetaSourcePriority", "TvdbLimiterSeconds", "TvdbLimiterCalls", "TvdbDisableTLSVerify",
		"TvdbTimeoutSeconds", "TvmazeLimiterSeconds", "TvmazeLimiterCalls", "TvmazeDisableTLSVerify",
		"TvmazeTimeoutSeconds", "ThePornDBAPIKey")
	set("music", "MusicMetaSourcePriority", "MusicMetaSourcePenalties", "DiscogsToken", "AcoustIDAPIKey",
		"LastFMAPIKey", "TheAudioDBAPIKey", "MusicBrainzLimiterSeconds", "MusicBrainzLimiterCalls",
		"DiscogsLimiterSeconds", "DiscogsLimiterCalls", "AcoustIDLimiterSeconds", "AcoustIDLimiterCalls",
		"LastFMLimiterSeconds", "LastFMLimiterCalls", "ITunesLimiterSeconds", "ITunesLimiterCalls",
		"TheAudioDBLimiterSeconds", "TheAudioDBLimiterCalls", "DeezerLimiterSeconds", "DeezerLimiterCalls",
		"KaraokeSeparationURL", "ServeSubsonic", "MetaflacPath", "FpcalcPath")
	set("audiobook", "AudibleLimiterSeconds", "AudibleLimiterCalls", "AudnexLimiterSeconds", "AudnexLimiterCalls")
	set("book audiobook", "GoodreadsAPIKey", "OpenLibraryLimiterSeconds", "OpenLibraryLimiterCalls",
		"GoodreadsLimiterSeconds", "GoodreadsLimiterCalls")
	set(typesAudio, "PlayerAudioBitrates")
	set(typesVideo+" "+typesAudio, "PlayerMaxTranscodes", "PlayerMaxBandwidth", "PlayerSpeedTestMinutes",
		"PlayerTranscodeDir", "CastURL", "ServeJellyfin", "ServeDLNA", "DLNAUser", "DLNAURL", "FfprobePath")
	set(typesReading, "ServeOPDS")
	set("movie serie music", "WhisperURL")
	set("picture", "PhotoScanHours", "PhotoPlaceLookup", "PhotoAIURL")
	set("game", "GameScanHours", "IGDBClientID", "IGDBClientSecret", "ScreenScraperDevID",
		"ScreenScraperDevPassword", "ScreenScraperUser", "ScreenScraperPassword", "GameCoverLookups", "TheGamesDBKey")
	set("comic", "ComicVineKey")

	// [[lists]]: the media types its list types feed.
	set("movie", "IMDBCSVFile", "MinVotes", "MinRating", "Excludegenre", "Includegenre",
		"MovieScraperType", "MovieScraperStartURL", "MovieScraperSiteURL", "MovieScraperSiteID",
		"MovieSceneNodeXPath", "MovieTitleXPath", "MovieYearXPath", "MovieImdbIDXPath", "MovieURLXPath",
		"MovieReleaseDateXPath", "MovieGenreXPath", "MovieRatingXPath", "MovieTitleAttribute",
		"MovieURLAttribute", "MoviePaginationType", "MoviePageIncrement", "MoviePageURLPattern",
		"MovieCSRFCookieName", "MovieCSRFHeaderName", "MovieAPIURLPattern", "MoviePageStartIndex",
		"MovieResultsArrayPath", "MovieTitleField", "MovieYearField", "MovieImdbIDField", "MovieURLField",
		"MovieRatingField", "MovieGenreField", "MovieReleaseDateField", "MovieDateFormat", "MovieWaitSeconds")
	set(typesVideo, "ListSync", "TraktUsername", "TraktListName", "TraktListType", "TmdbDiscover",
		"TmdbList", "TmdbPages", "RemoveFromList", "PlexUsername", "JellyfinUsername", "APIKey", "User")
	set("serie music audiobook book comic", "ManualConfigFile")
	set("music book audiobook", "ChartEntryNodeXPath", "ChartTitleXPath", "ChartArtistXPath",
		"ChartTitleAttribute", "ChartArtistAttribute", "ChartDefaultArtist", "ChartDateURLPattern", "ChartDateFormat")
	set("movie serie music audiobook book", "IRCServer", "IRCUseTLS", "IRCNick", "IRCNickServPassword",
		"IRCInviteCommand", "IRCChannels", "IRCAnnounceNicks", "IRCAnnounceRegex", "IRCReadSeconds")
	set(typesDownload, "Limit")

	// [[scheduler]]: the jobs of each media type.
	set(typesDownload, "IntervalFeeds", "CronFeeds", "IntervalIndexerMissing", "CronIndexerMissing",
		"IntervalIndexerUpgrade", "CronIndexerUpgrade", "IntervalIndexerMissingFull", "CronIndexerMissingFull",
		"IntervalIndexerUpgradeFull", "CronIndexerUpgradeFull", "IntervalIndexerRss", "CronIndexerRss",
		"IntervalIndexerMissingTitle", "CronIndexerMissingTitle", "IntervalIndexerUpgradeTitle",
		"CronIndexerUpgradeTitle", "IntervalIndexerMissingFullTitle", "CronIndexerMissingFullTitle",
		"IntervalIndexerUpgradeFullTitle", "CronIndexerUpgradeFullTitle", "IntervalScanData", "CronScanData",
		"IntervalScanDataMissing", "CronScanDataMissing", "IntervalScanDataFlags", "CronScanDataFlags",
		"IntervalScanDataimport", "CronScanDataimport", "IntervalDownloadCheck", "CronDownloadCheck")
	set("serie", "IntervalFeedsRefreshSeries", "CronFeedsRefreshSeries", "IntervalFeedsRefreshSeriesFull",
		"CronFeedsRefreshSeriesFull", "IntervalIndexerRssSeasons", "CronIndexerRssSeasons",
		"IntervalIndexerRssSeasonsAll", "CronIndexerRssSeasonsAll")
	set("movie", "IntervalFeedsRefreshMovies", "CronFeedsRefreshMovies", "IntervalFeedsRefreshMoviesFull",
		"CronFeedsRefreshMoviesFull", "IntervalMovieCollections", "CronMovieCollections")
	set(typesVideo, "IntervalImdb", "CronImdb")
	set(typesReading, "IntervalFeedsRefreshBooks", "CronFeedsRefreshBooks", "IntervalFeedsRefreshBooksFull",
		"CronFeedsRefreshBooksFull")
	set("audiobook", "IntervalFeedsRefreshAudiobooks", "CronFeedsRefreshAudiobooks",
		"IntervalFeedsRefreshAudiobooksFull", "CronFeedsRefreshAudiobooksFull")
	set("music", "IntervalFeedsRefreshMusic", "CronFeedsRefreshMusic", "IntervalFeedsRefreshMusicFull",
		"CronFeedsRefreshMusicFull", "IntervalIndexerRssArtists", "CronIndexerRssArtists",
		"IntervalIndexerRssArtistsUpgrade", "CronIndexerRssArtistsUpgrade")
	set("book audiobook", "IntervalIndexerRssAuthors", "CronIndexerRssAuthors",
		"IntervalIndexerRssAuthorsUpgrade", "CronIndexerRssAuthorsUpgrade")

	// [[paths]]: the extensions of each type, and what the organizer of
	// downloaded media reads (games and pictures only read the path; pictures
	// also blocked).
	set(typesVideo, "AllowedVideoExtensions", "AllowedVideoExtensionsNoRename",
		"CheckRuntime", "MaxRuntimeDifference", "DeleteWrongRuntime")
	set(typesAudio, "AllowedAudioExtensions", "AllowedAudioExtensionsNoRename")
	set("book", "AllowedBookExtensions", "AllowedBookExtensionsNoRename")
	set("comic", "AllowedComicExtensions", "AllowedComicExtensionsNoRename")
	set(typesDownload, "AllowedOtherExtensions", "AllowedOtherExtensionsNoRename", "MinSize", "MaxSize",
		"UpgradeScanInterval", "MissingScanInterval", "MissingScanReleaseDatePre", "CleanupsizeMB",
		"Replacelower", "Usepresort", "PresortFolderPath", "Disallowed", "DeleteDisallowed",
		"MoveReplaced", "MoveReplacedTargetPath", "SetChmod", "SetChmodFolder")
	set(typesDownload+" picture", "Blocked")
	set("movie serie book comic", "MinVideoSize")
	set("movie serie audiobook", "AllowedLanguages", "DeleteWrongLanguage", "DetectAudioLanguage",
		"AudioLanguageSource")

	// [[quality]]: video properties for movies and series, audio formats for
	// music and audiobooks, formats (quality) for books and comics.
	set(typesVideo, "WantedResolution", "WantedAudio", "WantedCodec", "CutoffResolution",
		"SearchForTitleIfEmpty", "BackupSearchForTitle", "CheckTitleOnIDSearch",
		"UseForPriorityResolution", "UseForPriorityQuality", "UseForPriorityAudio", "UseForPriorityCodec")
	set("movie serie book comic", "WantedQuality")
	set("game", "WantedSystem")
	set(typesDownload+" game", "MinSeeders")
	set("movie", "CheckYear", "CheckYear1", "WaitForHomeRelease", "HomeReleaseDaysBefore", "TheatricalToHomeDays")
	set(typesAudio, "WantedAudioFormats", "MinAudioBitrate", "PreferLossless",
		"UseForPriorityAudioFormat", "UseForPriorityAudioBitrate")
	set(typesDownload, "CutoffQuality", "BackupSearchForAlternateTitle", "SearchForAlternateTitleIfEmpty",
		"ExcludeYearFromTitleSearch", "CheckUntilFirstFound", "CheckTitle", "TitleStripSuffixForSearch",
		"TitleStripPrefixForSearch", "UseForPriorityOther", "UseForPriorityMinDifference",
		"SkipEmptySize", "HistoryCheckTitle", "DelayMinutes", "WaitForCutoffHours", "CheckNzbContents", "BlockedReleaseFiles",
		"PreferProtocol", "PreferProtocolWaitHours")

	// [[media.*]] groups and their data / data_import entries.
	set(typesVideo, "IntroVideo", "DefaultResolution", "SubtitleLanguages", "OpenSubtitlesAPIKey",
		"OpenSubtitlesUser", "OpenSubtitlesPassword")
	set(typesIndexed, "Naming", "TemplateQuality")
	set(typesDownload, "MetadataLanguage", "Structure", "DefaultQuality", "TemplateScheduler",
		"SearchmissingIncremental", "SearchupgradeIncremental", "AddFound", "AddFoundList",
		"EnableUnpacking", "MoveUnprocessed")
	set("movie serie audiobook", "MetadataTitleLanguages")
	set("audiobook", "AudibleRegion", "SkipSeriesTrackMatch", "ReplaceEmbeddedChapters")
	set("movie serie book comic", "WriteRenameLog")
	set(typesAudio, "EmbedArt", "EmbedLyrics", "AllowAlternativeReleases", "PerTrackToleranceSeconds",
		"PerTrackToleranceSecondsMax", "MaxTotalDifferenceSeconds", "AllowMissingTracks", "AllowExtraTracks",
		"AllowCountMismatchIfTotalMatch", "ExceedToleranceIfTotalMatch", "StrongRecThresh", "MediumRecThresh",
		"TrackTitleWeight", "TrackIndexWeight", "TrackLengthWeight", "TrackArtistWeight", "TrackIdWeight")
	set("music", "AllowedReleaseTypes", "MBMediaFormats", "AllowAllFormatsWhenStructuring", "DiscoverSeriesAlbums")

	return m
}()

// listTypeMediaTypes are the media types each list type feeds; a list entry
// of another type hides when a media type is chosen.
var listTypeMediaTypes = map[string]string{
	"imdbcsv": "movie", "imdbfile": "movie", "moviescraper": "movie", "rottentomatoes": "movie",
	"letterboxd": "movie", "traktmoviepopular": "movie", "traktmovieanticipated": "movie",
	"traktmovietrending": "movie", "traktpublicmovielist": "movie", "tmdbmoviepopular": "movie",
	"tmdbmovietrending": "movie", "tmdbmovieupcoming": "movie", "tmdbmoviediscover": "movie", "tmdblist": "movie",
	"traktseriepopular": "serie", "traktserieanticipated": "serie", "traktserietrending": "serie",
	"traktpublicshowlist": "serie", "tmdbseriepopular": "serie", "tmdbserietrending": "serie",
	"tmdbshowdiscover": "serie", "tmdbshowlist": "serie", "seriesconfig": "serie",
	"plexwatchlist": typesVideo, "jellyfinwatchlist": typesVideo, "embywatchlist": typesVideo,
	"radarrlist": "movie", "sonarrlist": "serie", "kitsuanime": "serie", "myanimelist": "serie", "tvdbfavorites": "serie",
	"musicconfig": "music", "musiccharts": "music", "lastfmtopartists": "music",
	"bookconfig": "book", "audiobookconfig": "audiobook", "bookbestsellers": "book audiobook",
	"comicconfig": "comic", "anilistmanga": "comic", "comicvinevolume": "comic",
	"newznabrss": typesDownload, "irc": "movie serie music audiobook book",
}

// fieldTypesAttr marks a field's wrapper with the media types it concerns
// (and as a field, so a section whose fields are all hidden is hidden too).
func fieldTypesAttr(name string) gomponents.Node {
	if types, ok := configFieldTypes[name]; ok && name != "" {
		return gomponents.Group([]gomponents.Node{
			gomponents.Attr("data-cfg-field", ""),
			gomponents.Attr("data-media-types", types),
		})
	}

	return gomponents.Attr("data-cfg-field", "")
}

// renderTypeFilter is the "Show settings for" choice of a config page.
func renderTypeFilter() gomponents.Node {
	opts := []gomponents.Node{html.Option(html.Value(""), gomponents.Text("All media types"))}
	for _, k := range configTypeKeys {
		opts = append(opts, html.Option(html.Value(k.Key), gomponents.Text(k.Label)))
	}

	return html.Div(
		html.Class("d-flex align-items-center gap-2 mb-3"),
		html.Label(html.Class("form-label mb-0 text-nowrap"), html.For("cfgTypeFilter"),
			gomponents.Text("Show settings for")),
		html.Select(html.Class("form-select form-select-sm w-auto"), html.ID("cfgTypeFilter"),
			gomponents.Attr("aria-describedby", "cfgTypeFilterHint"), gomponents.Group(opts)),
		html.Small(html.ID("cfgTypeFilterHint"), html.Class("text-muted"),
			gomponents.Text("Settings of other media types are hidden, not changed.")),
		typeFilterScript(),
	)
}

// typeFilterScript hides the fields of other media types: in a media group
// by its type, elsewhere by #cfgTypeFilter (remembered per page). It runs
// again when rows are added.
func typeFilterScript() gomponents.Node {
	return html.Script(gomponents.Raw(`
(function () {
	if (window.cfgTypeFilterApply) { window.cfgTypeFilterApply(); return; }
	var key = 'gmdCfgType:' + location.pathname;
	function chosen() { var s = document.getElementById('cfgTypeFilter'); return s ? s.value : ''; }
	function apply() {
		var page = chosen();
		document.querySelectorAll('[data-media-types]').forEach(function (el) {
			var g = el.closest('[data-group-type]');
			var want = g ? g.getAttribute('data-group-type') : page;
			var show = !want || (' ' + el.getAttribute('data-media-types') + ' ').indexOf(' ' + want + ' ') >= 0;
			el.classList.toggle('d-none', !show);
		});
		// A section whose fields are all hidden goes too.
		document.querySelectorAll('.accordion-item').forEach(function (item) {
			var body = item.querySelector(':scope > .accordion-collapse > .accordion-body');
			if (!body || item.hasAttribute('data-media-types')) { return; }
			var fields = body.querySelectorAll(':scope > [data-cfg-field], :scope > .row > [data-cfg-field]');
			if (!fields.length) { return; }
			var shown = Array.prototype.filter.call(fields, function (f) { return !f.classList.contains('d-none'); }).length;
			item.classList.toggle('d-none', shown === 0);
			var badge = item.querySelector(':scope > .accordion-header .cfg-count');
			if (badge) {
				badge.textContent = shown < fields.length ? _tf('%d of %d', shown, fields.length) : String(fields.length);
				badge.title = shown < fields.length ? _tf('%d of %d settings shown: the others concern other media types', shown, fields.length) : '';
			}
		});
	}
	window.cfgTypeFilterApply = apply;
	// A list follows its list type.
	var listTypes = ` + string(jsonValue(listTypeMediaTypes)) + `;
	document.addEventListener('change', function (e) {
		var n = e.target && e.target.name || '';
		if (/^lists_\d+_ListType$/.test(n)) {
			var item = e.target.closest('[data-list-item]');
			if (item) {
				if (listTypes[e.target.value]) { item.setAttribute('data-media-types', listTypes[e.target.value]); } else { item.removeAttribute('data-media-types'); item.classList.remove('d-none'); }
				apply();
			}
		}
	});
	document.addEventListener('change', function (e) {
		if (e.target && e.target.id === 'cfgTypeFilter') {
			try { localStorage.setItem(key, e.target.value); } catch (err) {}
			apply();
		}
	});
	document.addEventListener('htmx:afterSwap', apply);
	function init() {
		var s = document.getElementById('cfgTypeFilter');
		if (s) { try { var v = localStorage.getItem(key); if (v !== null) { s.value = v; } } catch (err) {} }
		apply();
	}
	if (document.readyState === 'loading') { document.addEventListener('DOMContentLoaded', init); } else { init(); }
})();`))
}
