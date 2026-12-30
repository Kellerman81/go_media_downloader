package api

import (
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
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
		for nameIndex := range names {
			n := names[nameIndex]

			m[n] = types
		}
	}

	// [general]: what reads each setting.
	set(
		typesDownload,
		"FailedIndexerBlockTime",
		"MoveBufferSizeKB",
		"UseFileBufferCopy",
		"DisableParserStringMatch",
		"UnrarPath",
		"UnzipPath",
		"TarPath",
		"SevenZipPath",
		"RclonePath",
		"RcloneConfig",
	)
	set(
		typesVideo,
		"CertificationCountry",
		"AgeLimitShowUnrated",
		"TheMovieDBApiKey",
		"TraktClientID",
		"TraktClientSecret",
		"TraktRedirectUrl",
		"TraktLimiterSeconds",
		"TraktLimiterCalls",
		"TraktDisableTLSVerify",
		"TraktTimeoutSeconds",
		"TmdbLimiterSeconds",
		"TmdbLimiterCalls",
		"TheMovieDBDisableTLSVerify",
		"TmdbTimeoutSeconds",
		"PlexLimiterSeconds",
		"PlexLimiterCalls",
		"PlexTimeoutSeconds",
		"PlexDisableTLSVerify",
		"JellyfinLimiterSeconds",
		"JellyfinLimiterCalls",
		"JellyfinTimeoutSeconds",
		"JellyfinDisableTLSVerify",
		"PlexServerURL",
		"PlexToken",
		"JellyfinServerURL",
		"JellyfinToken",
		"PlayerVideoProfiles",
		"PlayerHWAccel",
		"PlayerHWDevice",
		"PlayerX264Preset",
		"PlayerCRF",
		"PlayerThreads",
		"PlayerThrottleSeconds",
		"PlayerToneMap",
		"PlayerToneMapAlgorithm",
		"PlayerNoVideoTranscode",
		"PlayerDeinterlace",
		"PlayerDeinterlaceDouble",
		"PlayerDownmixBoost",
		"PlayerUpscaleSharpen",
		"WatchedSyncUser",
		"WatchedSyncPlex",
		"WatchedSyncJellyfinUser",
		"WatchedSyncPlexDirection",
		"WatchedSyncJellyfinDirection",
		"WatchedSyncTraktDirection",
		"WatchedSyncEmbyUser",
		"WatchedSyncEmbyDirection",
		"MediainfoPath",
		"UseMediainfo",
		"UseMediaFallback",
		"HeadlessChromeURL",
	)
	set(
		"movie",
		"MovieMetaSourceImdb",
		"MovieMetaSourceTmdb",
		"MovieMetaSourceOmdb",
		"MovieMetaSourceTrakt",
		"MovieMetaSourcePlex",
		"MovieMetaSourceJellyfin",
		"MovieAlternateTitleMetaSourceImdb",
		"MovieAlternateTitleMetaSourceTmdb",
		"MovieAlternateTitleMetaSourceTrakt",
		"MovieMetaSourcePriority",
		"MovieRSSMetaSourcePriority",
		"MovieParseMetaSourcePriority",
		"OmdbAPIKey",
		"OmdbLimiterSeconds",
		"OmdbLimiterCalls",
		"OmdbDisableTLSVerify",
		"OmdbTimeoutSeconds",
	)
	set(
		"serie",
		"SerieAlternateTitleMetaSourceImdb",
		"SerieAlternateTitleMetaSourceTrakt",
		"SerieMetaSourceTmdb",
		"SerieMetaSourceTrakt",
		"SerieMetaSourcePlex",
		"SerieMetaSourceJellyfin",
		"SerieMetaSourcePriority",
		"TvdbLimiterSeconds",
		"TvdbLimiterCalls",
		"TvdbDisableTLSVerify",
		"TvdbTimeoutSeconds",
		"TvmazeLimiterSeconds",
		"TvmazeLimiterCalls",
		"TvmazeDisableTLSVerify",
		"TvmazeTimeoutSeconds",
		"ThePornDBAPIKey",
	)
	set(
		"music",
		"MusicMetaSourcePriority",
		"MusicMetaSourcePenalties",
		"DiscogsToken",
		"AcoustIDAPIKey",
		"LastFMAPIKey",
		"TheAudioDBAPIKey",
		"MusicBrainzLimiterSeconds",
		"MusicBrainzLimiterCalls",
		"DiscogsLimiterSeconds",
		"DiscogsLimiterCalls",
		"AcoustIDLimiterSeconds",
		"AcoustIDLimiterCalls",
		"LastFMLimiterSeconds",
		"LastFMLimiterCalls",
		"ITunesLimiterSeconds",
		"ITunesLimiterCalls",
		"TheAudioDBLimiterSeconds",
		"TheAudioDBLimiterCalls",
		"DeezerLimiterSeconds",
		"DeezerLimiterCalls",
		"KaraokeSeparationURL",
		"ServeSubsonic",
		"MetaflacPath",
		"FpcalcPath",
	)
	set(
		"audiobook",
		"ServeAudiobookshelf",
		"AudiobookMetaSourcePriority",
		"AudibleLimiterSeconds",
		"AudibleLimiterCalls",
		"AudnexLimiterSeconds",
		"AudnexLimiterCalls",
	)
	set("book audiobook", "GoodreadsAPIKey", "OpenLibraryLimiterSeconds", "OpenLibraryLimiterCalls",
		"GoodreadsLimiterSeconds", "GoodreadsLimiterCalls")
	set(typesAudio, "PlayerAudioBitrates")
	set(
		typesVideo+" "+typesAudio,
		"PlayerMaxTranscodes",
		"PlayerMaxBandwidth",
		"PlayerSpeedTestMinutes",
		"PlayerTranscodeDir",
		"CastURL",
		"ServeJellyfin",
		"ServeDLNA",
		"DLNAUser",
		"DLNAURL",
		"FfprobePath",
	)
	set(typesReading, "ServeOPDS")
	set("movie serie music", "WhisperURL")
	set(
		"picture",
		"PhotoDiaryGapDays",
		"PhotoPlaceLookup",
		"PhotoMapTiles",
		"PhotoPublic",
		"PhotoAIURL",
		"AIImageURL",
		"AIImageKey",
		"AIImageModel",
	)
	set(
		"game",
		"IGDBClientID",
		"IGDBClientSecret",
		"ScreenScraperDevID",
		"ScreenScraperDevPassword",
		"ScreenScraperUser",
		"ScreenScraperPassword",
		"GameCoverLookups",
		"TheGamesDBKey",
	)
	set("comic", "ComicVineKey")

	// [[lists]]: the media types its list types feed.
	set(
		"movie",
		"IMDBCSVFile",
		"MinVotes",
		"MinRating",
		"Excludegenre",
		"Includegenre",
		"MovieScraperType",
		"MovieScraperStartURL",
		"MovieScraperSiteURL",
		"MovieScraperSiteID",
		"MovieSceneNodeXPath",
		"MovieTitleXPath",
		"MovieYearXPath",
		"MovieImdbIDXPath",
		"MovieURLXPath",
		"MovieReleaseDateXPath",
		"MovieGenreXPath",
		"MovieRatingXPath",
		"MovieTitleAttribute",
		"MovieURLAttribute",
		"MoviePaginationType",
		"MoviePageIncrement",
		"MoviePageURLPattern",
		"MovieCSRFCookieName",
		"MovieCSRFHeaderName",
		"MovieAPIURLPattern",
		"MoviePageStartIndex",
		"MovieResultsArrayPath",
		"MovieTitleField",
		"MovieYearField",
		"MovieImdbIDField",
		"MovieURLField",
		"MovieRatingField",
		"MovieGenreField",
		"MovieReleaseDateField",
		"MovieDateFormat",
		"MovieWaitSeconds",
	)
	set(
		typesVideo,
		"ListSync",
		"TraktUsername",
		"TraktListName",
		"TraktListType",
		"TmdbDiscover",
		"TmdbList",
		"TmdbPages",
		"RemoveFromList",
		"PlexUsername",
		"JellyfinUsername",
		"APIKey",
		"User",
	)
	set("serie music audiobook book comic", "ManualConfigFile")
	set(
		"music book audiobook",
		"ChartEntryNodeXPath",
		"ChartTitleXPath",
		"ChartArtistXPath",
		"ChartTitleAttribute",
		"ChartArtistAttribute",
		"ChartDefaultArtist",
		"ChartDateURLPattern",
		"ChartDateFormat",
	)
	set(
		"movie serie music audiobook book",
		"IRCServer",
		"IRCUseTLS",
		"IRCNick",
		"IRCNickServPassword",
		"IRCInviteCommand",
		"IRCChannels",
		"IRCAnnounceNicks",
		"IRCAnnounceRegex",
		"IRCReadSeconds",
	)
	set(
		typesVideo,
		"RSSTitleField",
		"RSSTitleRegex",
		"RSSYearField",
		"RSSImdbField",
		"RSSTvdbField",
	)
	set(typesDownload, "Limit")

	// [[scheduler]]: the jobs of each media type.
	set(
		typesDownload,
		"IntervalFeeds",
		"CronFeeds",
		"IntervalIndexerMissing",
		"CronIndexerMissing",
		"IntervalIndexerUpgrade",
		"CronIndexerUpgrade",
		"IntervalIndexerMissingFull",
		"CronIndexerMissingFull",
		"IntervalIndexerUpgradeFull",
		"CronIndexerUpgradeFull",
		"IntervalIndexerRss",
		"CronIndexerRss",
		"IntervalIndexerMissingTitle",
		"CronIndexerMissingTitle",
		"IntervalIndexerUpgradeTitle",
		"CronIndexerUpgradeTitle",
		"IntervalIndexerMissingFullTitle",
		"CronIndexerMissingFullTitle",
		"IntervalIndexerUpgradeFullTitle",
		"CronIndexerUpgradeFullTitle",
		"IntervalScanData",
		"CronScanData",
		"IntervalScanDataMissing",
		"CronScanDataMissing",
		"IntervalScanDataFlags",
		"CronScanDataFlags",
		"IntervalScanDataimport",
		"CronScanDataimport",
		"IntervalDownloadCheck",
		"CronDownloadCheck",
	)
	set(
		"serie",
		"IntervalFeedsRefreshSeries",
		"CronFeedsRefreshSeries",
		"IntervalFeedsRefreshSeriesFull",
		"CronFeedsRefreshSeriesFull",
		"IntervalIndexerRssSeasons",
		"CronIndexerRssSeasons",
		"IntervalIndexerRssSeasonsAll",
		"CronIndexerRssSeasonsAll",
	)
	set(
		"movie",
		"IntervalFeedsRefreshMovies",
		"CronFeedsRefreshMovies",
		"IntervalFeedsRefreshMoviesFull",
		"CronFeedsRefreshMoviesFull",
		"IntervalMovieCollections",
		"CronMovieCollections",
	)
	set(typesVideo, "IntervalImdb", "CronImdb")
	set("picture", "IntervalPhotoScan", "CronPhotoScan")
	set("game", "IntervalGameScan", "CronGameScan", "IntervalGameDownloads", "CronGameDownloads")
	set(
		typesReading,
		"IntervalFeedsRefreshBooks",
		"CronFeedsRefreshBooks",
		"IntervalFeedsRefreshBooksFull",
		"CronFeedsRefreshBooksFull",
	)
	set("audiobook", "IntervalFeedsRefreshAudiobooks", "CronFeedsRefreshAudiobooks",
		"IntervalFeedsRefreshAudiobooksFull", "CronFeedsRefreshAudiobooksFull")
	set(
		"music",
		"IntervalFeedsRefreshMusic",
		"CronFeedsRefreshMusic",
		"IntervalFeedsRefreshMusicFull",
		"CronFeedsRefreshMusicFull",
		"IntervalIndexerRssArtists",
		"CronIndexerRssArtists",
		"IntervalIndexerRssArtistsUpgrade",
		"CronIndexerRssArtistsUpgrade",
	)
	set("book audiobook", "IntervalIndexerRssAuthors", "CronIndexerRssAuthors",
		"IntervalIndexerRssAuthorsUpgrade", "CronIndexerRssAuthorsUpgrade")

	// [[paths]]: the extensions of each type, and what the organizer of
	// downloaded media reads. Games and pictures read the path, the
	// permissions (game imports, picture uploads), games also the missing
	// search wait, pictures blocked.
	set(typesVideo, "AllowedVideoExtensions", "AllowedVideoExtensionsNoRename",
		"CheckRuntime", "MaxRuntimeDifference", "DeleteWrongRuntime")
	set(typesAudio, "AllowedAudioExtensions", "AllowedAudioExtensionsNoRename")
	set("book", "AllowedBookExtensions", "AllowedBookExtensionsNoRename")
	set("comic", "AllowedComicExtensions", "AllowedComicExtensionsNoRename")
	set(
		typesDownload,
		"AllowedOtherExtensions",
		"AllowedOtherExtensionsNoRename",
		"MinSize",
		"MaxSize",
		"UpgradeScanInterval",
		"MissingScanReleaseDatePre",
		"CleanupsizeMB",
		"Replacelower",
		"Usepresort",
		"PresortFolderPath",
		"Disallowed",
		"DeleteDisallowed",
		"MoveReplaced",
		"MoveReplacedTargetPath",
	)
	set(typesDownload+" game", "MissingScanInterval")
	set(typesDownload+" game picture", "SetChmod", "SetChmodFolder")
	set(typesDownload+" picture", "Blocked")
	set("movie serie book comic", "MinVideoSize")
	set("movie serie audiobook", "AllowedLanguages", "DeleteWrongLanguage", "DetectAudioLanguage",
		"AudioLanguageSource")

	// [[quality]]: video properties for movies and series, audio formats for
	// music and audiobooks, formats (quality) for books and comics. The
	// fallbacks after an empty ID search concern the types searched by ID.
	set(
		typesVideo,
		"WantedResolution",
		"WantedAudio",
		"WantedCodec",
		"CutoffResolution",
		"SearchForTitleIfEmpty",
		"SearchForAlternateTitleIfEmpty",
		"CheckTitleOnIDSearch",
		"UseForPriorityResolution",
		"UseForPriorityQuality",
		"UseForPriorityAudio",
		"UseForPriorityCodec",
	)
	set("movie serie book comic", "WantedQuality")
	set("game", "WantedSystem")
	set(typesDownload+" game", "MinSeeders")
	set(
		"movie",
		"ExcludeYearFromTitleSearch",
		"CheckYear",
		"CheckYear1",
		"WaitForHomeRelease",
		"HomeReleaseDaysBefore",
		"TheatricalToHomeDays",
	)
	set(typesAudio, "WantedAudioFormats", "MinAudioBitrate", "PreferLossless",
		"UseForPriorityAudioFormat", "UseForPriorityAudioBitrate")
	set(
		typesDownload,
		"CutoffQuality",
		"BackupSearchForTitle",
		"BackupSearchForAlternateTitle",
		"CheckUntilFirstFound",
		"CheckTitle",
		"TitleStripSuffixForSearch",
		"TitleStripPrefixForSearch",
		"UseForPriorityOther",
		"UseForPriorityMinDifference",
		"SkipEmptySize",
		"HistoryCheckTitle",
		"DelayMinutes",
		"WaitForCutoffHours",
		"CheckNzbContents",
		"BlockedReleaseFiles",
		"PreferProtocol",
		"PreferProtocolWaitHours",
	)

	// [[media.*]] groups and their data / data_import entries.
	set(
		typesDownload+" picture game",
		"DisableDownload",
	)
	set(
		typesDownload,
		"DisableShare",
		"DisableFileDelete",
	) // the Library's groups
	set(typesVideo, "IntroVideo", "DefaultResolution", "SubtitleLanguages", "OpenSubtitlesAPIKey",
		"OpenSubtitlesUser", "OpenSubtitlesPassword")
	set(typesIndexed, "Naming", "TemplateQuality")
	set(typesDownload, "MetadataLanguage", "Structure", "DefaultQuality", "TemplateScheduler",
		"SearchmissingIncremental", "SearchupgradeIncremental", "AddFound", "AddFoundList",
		"EnableUnpacking", "MoveUnprocessed")
	set("movie serie audiobook", "MetadataTitleLanguages")
	set("movie serie picture", "ConvertVideo")
	set(typesAudio, "ConvertAudio")
	set("picture", "ConvertImage")
	set(typesVideo+" "+typesAudio+" picture", "ConvertFrom", "ConvertOriginals")
	set("audiobook", "AudibleRegion", "SkipSeriesTrackMatch", "ReplaceEmbeddedChapters")
	set("movie serie book comic", "WriteRenameLog")
	set(
		typesAudio,
		"EmbedArt",
		"EmbedLyrics",
		"AllowAlternativeReleases",
		"PerTrackToleranceSeconds",
		"PerTrackToleranceSecondsMax",
		"MaxTotalDifferenceSeconds",
		"AllowMissingTracks",
		"AllowExtraTracks",
		"AllowCountMismatchIfTotalMatch",
		"ExceedToleranceIfTotalMatch",
		"StrongRecThresh",
		"MediumRecThresh",
		"TrackTitleWeight",
		"TrackIndexWeight",
		"TrackLengthWeight",
		"TrackArtistWeight",
		"TrackIdWeight",
	)
	set(
		"music",
		"AllowedReleaseTypes",
		"MBMediaFormats",
		"AllowAllFormatsWhenStructuring",
		"DiscoverSeriesAlbums",
	)

	return m
}()

// listTypeMediaTypes are the media types each list type feeds; a list entry
// of another type hides when a media type is chosen.
var listTypeMediaTypes = map[string]string{
	"imdbcsv":               "movie",
	"imdbfile":              "movie",
	"moviescraper":          "movie",
	"rottentomatoes":        "movie",
	"letterboxd":            "movie",
	"traktmoviepopular":     "movie",
	"traktmovieanticipated": "movie",
	"traktmovietrending":    "movie",
	"traktpublicmovielist":  "movie",
	"tmdbmoviepopular":      "movie",
	"tmdbmovietrending":     "movie",
	"tmdbmovieupcoming":     "movie",
	"tmdbmoviediscover":     "movie",
	"tmdblist":              "movie",
	"traktseriepopular":     "serie",
	"traktserieanticipated": "serie",
	"traktserietrending":    "serie",
	"traktpublicshowlist":   "serie",
	"tmdbseriepopular":      "serie",
	"tmdbserietrending":     "serie",
	"tmdbshowdiscover":      "serie",
	"tmdbshowlist":          "serie",
	"seriesconfig":          "serie",
	"plexwatchlist":         typesVideo,
	"jellyfinwatchlist":     typesVideo,
	"embywatchlist":         typesVideo,
	"radarrlist":            "movie",
	"sonarrlist":            "serie",
	"kitsuanime":            "serie",
	"myanimelist":           "serie",
	"tvdbfavorites":         "serie",
	"rssmapped":             typesVideo,
	"newznabrss":            typesDownload,
	"irc":                   "movie serie music audiobook book",
	"musicconfig":           "music",
	"musiccharts":           "music",
	"lastfmtopartists":      "music",
	"bookconfig":            "book",
	"audiobookconfig":       "audiobook",
	"bookbestsellers":       "book audiobook",
	"comicconfig":           "comic",
	"anilistmanga":          "comic",
	"comicvinevolume":       "comic",
}

// fieldTypesAttr marks a field's wrapper with the media types it concerns
// (and as a field, so a section whose fields are all hidden is hidden too).
func fieldTypesAttr(group, name string) gomponents.Node {
	attrs := []gomponents.Node{gomponents.Attr("data-cfg-field", "")}
	if types, ok := configFieldTypes[name]; ok && name != "" {
		attrs = append(attrs, gomponents.Attr("data-media-types", types))
	}

	// An entry's fields that only its kind of client, service or list
	// reads (group is "<form>_<row>").
	form, _, _ := strings.Cut(group, "_")
	if roles, ok := pathFieldRoles[name]; ok && form == "paths" {
		attrs = append(attrs, gomponents.Attr("data-path-roles", roles))
	}

	if k, ok := configEntryKinds[form]; ok && name != "" {
		if kinds, ok := k.fields[name]; ok {
			attrs = append(
				attrs,
				gomponents.Attr("data-kinds", kinds),
				gomponents.Attr("data-kind-field", k.field),
			)
		}
	}

	return gomponents.Group(attrs)
}

// pathFieldRoles are the uses of a path whose code reads a path setting:
// as a library folder (data), an import folder (data_import) or a
// download folder (template_path_nzb, which reads only the path). The
// paths page marks each setting with them and filters by them.
var pathFieldRoles = func() map[string]string {
	m := map[string]string{
		"Name": "library import download",
		"Path": "library import download",
		// Searches: the group's first library folder.
		"Upgrade":                   "library",
		"UpgradeScanInterval":       "library",
		"MissingScanInterval":       "library",
		"MissingScanReleaseDatePre": "library",
		// The library scan and the import read the extensions and blocked;
		// the release size filter of the searches takes both folders.
		"Blocked": "library import",
		"MinSize": "library import",
		"MaxSize": "library import",
		// The organizer's target, and the downloader's check of the first
		// library folder.
		"MinFreeSpaceGB": "library",
		// The storage check looks at every data and import folder.
		"StorageLowSpacePercent":      "library import",
		"StorageCriticalSpacePercent": "library import",
		// The import folder being organized.
		"MinVideoSize":     "import",
		"CleanupsizeMB":    "import",
		"Disallowed":       "import",
		"DeleteDisallowed": "import",
		// The organizer merges these from the import and the library folder.
		"CheckRuntime":         "library import",
		"DeleteWrongLanguage":  "library import",
		"MaxRuntimeDifference": "library import",
		"DeleteWrongRuntime":   "library import",
		"AllowedLanguages":     "library import",
		"DetectAudioLanguage":  "library import",
		"AudioLanguageSource":  "library import",
		// The library folder a file is organized into.
		"Replacelower":           "library",
		"Usepresort":             "library",
		"PresortFolderPath":      "library",
		"MoveReplaced":           "library",
		"MoveReplacedTargetPath": "library",
		// Organized files; picture uploads take their upload folder's.
		"SetChmod":       "library import",
		"SetChmodFolder": "library import",
	}
	kinds := []string{"Video", "Other", "Audio", "Book", "Comic"}

	for kindIndex := range kinds {
		kind := kinds[kindIndex]

		m[logger.JoinStrings("Allowed", kind, "Extensions")] = "library import"
		m[logger.JoinStrings("Allowed", kind, "ExtensionsNoRename")] = "library import"
	}

	return m
}()

// renderPathRoleFilter is the paths page's "Folder use" choice; it also
// puts each setting's uses as badges after its label.
func renderPathRoleFilter() gomponents.Node {
	return html.Div(
		html.Class("d-flex align-items-center gap-2 mb-3"),
		html.Label(
			html.Class("form-label mb-0 text-nowrap"),
			html.For("cfgRoleFilter"),
			gomponents.Text("Folder use"),
		),
		html.Select(
			html.Class("form-select form-select-sm w-auto"),
			html.ID("cfgRoleFilter"),
			gomponents.Attr("aria-describedby", "cfgRoleFilterHint"),
			html.Option(html.Value(""), gomponents.Text("All settings")),
			html.Option(html.Value("library"), gomponents.Text("Library folder (data)")),
			html.Option(html.Value("import"), gomponents.Text("Import folder (data_import)")),
			html.Option(
				html.Value("download"),
				gomponents.Text("Download folder (template_path_nzb)"),
			),
		),
		html.Small(
			html.ID("cfgRoleFilterHint"),
			html.Class("text-muted"),
			gomponents.Text(
				"The badges after a setting say for which use of the path it is read; a setting is ignored on a path used otherwise.",
			),
		),
		html.Script(gomponents.Raw(`(function () {
	var label = {library: ['Library', 'success'], import: ['Import', 'warning'], download: ['Download', 'info']};
	var title = {library: 'Read when the path is a library folder (data)', import: 'Read when the path is an import folder (data_import)', download: 'Read when the path is a download folder (template_path_nzb)'};
	function badges() {
		document.querySelectorAll('[data-path-roles]').forEach(function (el) {
			var l = el.querySelector('label.form-label, label.form-check-label');
			if (!l || l.querySelector('.cfg-role-badge')) { return; }
			el.getAttribute('data-path-roles').split(' ').forEach(function (r) {
				var b = document.createElement('span');
				b.className = 'badge fw-normal ms-1 cfg-role-badge bg-' + label[r][1] + '-subtle text-' + label[r][1] + '-emphasis';
				b.textContent = label[r][0];
				b.title = title[r];
				l.appendChild(b);
			});
		});
	}
	document.addEventListener('htmx:afterSwap', badges);
	if (document.readyState === 'loading') { document.addEventListener('DOMContentLoaded', badges); } else { badges(); }
})();`)),
	)
}

// configEntryKinds: per form of entries, the field choosing the entry's
// kind (client type, service, list type) and, by field name, the kinds
// whose code reads a field; a field not listed concerns every kind. The
// type filter hides the others (kept in the form, so saving keeps them).
var configEntryKinds = map[string]struct {
	field  string
	fields map[string]string
}{
	"downloader": {"DlType", func() map[string]string {
		const (
			clients = "nzbget sabnzbd nzbvortex qbittorrent deluge transmission vuze rtorrent aria2 flood utorrent rqbit tribler downloadstation"
			torrent = "qbittorrent deluge transmission vuze rtorrent aria2 flood rqbit tribler downloadstation" // utorrent ignores the folder
		)

		return map[string]string{
			"Hostname":        clients,
			"Port":            clients,
			"Password":        clients,
			"RemoveFailed":    clients,
			"Username":        "nzbget qbittorrent transmission vuze rtorrent flood utorrent rqbit downloadstation",
			"AddPaused":       "nzbget sabnzbd qbittorrent deluge transmission vuze aria2 flood utorrent rqbit",
			"Priority":        "nzbget sabnzbd nzbvortex transmission vuze",
			"DelugeDlTo":      torrent,
			"DelugeMoveAfter": "deluge",
			"DelugeMoveTo":    "deluge",
		}
	}()},
	"notifications": {
		"NotificationType",
		map[string]string{
			"Outputto":      "csv",
			"Apikey":        "pushover gotify pushbullet apprise telegram ntfy join prowl pushcut pushsafer simplepush mailgun sendgrid",
			"Recipient":     "pushover telegram ntfy join pushcut pushsafer signal",
			"Sender":        "signal",
			"Command":       "exec",
			"ServerURL":     "gotify apprise discord slack ntfy webhook signal mailgun",
			"AppriseURLs":   "apprise",
			"SMTPServer":    "sendmail",
			"SMTPPort":      "sendmail",
			"SMTPUsername":  "sendmail",
			"SMTPPassword":  "sendmail",
			"SMTPFromEmail": "sendmail mailgun sendgrid",
			"SMTPToEmail":   "sendmail mailgun sendgrid",
		},
	},
	"lists": {"ListType", func() map[string]string {
		const (
			traktCharts = "traktmoviepopular traktmovieanticipated traktmovietrending traktseriepopular traktserieanticipated traktserietrending"
			// The genre and vote filters: every list of movies (AllowMovieImport).
			movieLists = "imdbcsv imdbfile traktmoviepopular traktmovieanticipated traktmovietrending traktpublicmovielist " +
				"tmdbmoviepopular tmdbmovietrending tmdbmovieupcoming tmdbmoviediscover tmdblist plexwatchlist jellyfinwatchlist " +
				"embywatchlist radarrlist rssmapped moviescraper rottentomatoes letterboxd irc newznabrss"
			charts = "musiccharts bookbestsellers"
		)

		m := map[string]string{
			"URL": "imdbcsv rottentomatoes letterboxd radarrlist sonarrlist rssmapped anilistmanga comicvinevolume " +
				charts + " newznabrss " + traktCharts,
			"IMDBCSVFile":      "imdbfile",
			"ManualConfigFile": "seriesconfig audiobookconfig bookconfig musicconfig comicconfig",
			"Limit": traktCharts + " traktpublicmovielist traktpublicshowlist tmdbmoviepopular tmdbmovietrending tmdbmovieupcoming " +
				"tmdbseriepopular tmdbserietrending rottentomatoes letterboxd rssmapped radarrlist sonarrlist " + charts +
				" lastfmtopartists newznabrss",
			"MinVotes":          movieLists,
			"MinRating":         movieLists,
			"Excludegenre":      movieLists,
			"Includegenre":      movieLists,
			"ListSync":          "traktpublicmovielist traktpublicshowlist tmdblist tmdbshowlist plexwatchlist jellyfinwatchlist embywatchlist",
			"RemoveFromList":    "traktpublicmovielist traktpublicshowlist tmdblist",
			"TraktUsername":     "traktpublicmovielist traktpublicshowlist",
			"TraktListName":     "traktpublicmovielist traktpublicshowlist",
			"TraktListType":     "traktpublicmovielist traktpublicshowlist",
			"TmdbDiscover":      "tmdbmoviediscover tmdbshowdiscover",
			"TmdbList":          "tmdblist tmdbshowlist",
			"TmdbPages":         "tmdbmoviediscover tmdbshowdiscover tmdblist tmdbshowlist",
			"PlexServerURL":     "plexwatchlist",
			"PlexToken":         "plexwatchlist",
			"PlexUsername":      "plexwatchlist",
			"JellyfinServerURL": "jellyfinwatchlist embywatchlist",
			"JellyfinToken":     "jellyfinwatchlist embywatchlist",
			"JellyfinUsername":  "jellyfinwatchlist embywatchlist",
			"APIKey":            "radarrlist sonarrlist myanimelist tvdbfavorites",
			"User":              "kitsuanime myanimelist tvdbfavorites",
			"SkipEmptySize":     "newznabrss",
		}

		items := []string{
			"ChartEntryNodeXPath", "ChartTitleXPath", "ChartArtistXPath", "ChartTitleAttribute",
			"ChartArtistAttribute", "ChartDefaultArtist", "ChartDateURLPattern", "ChartDateFormat",
		}
		for itemIndex := range items {
			n := items[itemIndex]

			m[n] = charts
		}

		values := []string{
			"RSSTitleField",
			"RSSTitleRegex",
			"RSSYearField",
			"RSSImdbField",
			"RSSTvdbField",
		}
		for valueIndex := range values {
			n := values[valueIndex]

			m[n] = "rssmapped"
		}

		entries := []string{
			"IRCServer", "IRCUseTLS", "IRCNick", "IRCNickServPassword", "IRCInviteCommand",
			"IRCChannels", "IRCAnnounceNicks", "IRCAnnounceRegex", "IRCReadSeconds",
		}
		for entryIndex := range entries {
			n := entries[entryIndex]

			m[n] = "irc"
		}

		items2 := []string{
			"MovieScraperType",
			"MovieScraperStartURL",
			"MovieScraperSiteURL",
			"MovieScraperSiteID",
			"MovieSceneNodeXPath",
			"MovieTitleXPath",
			"MovieYearXPath",
			"MovieImdbIDXPath",
			"MovieURLXPath",
			"MovieRatingXPath",
			"MovieGenreXPath",
			"MovieReleaseDateXPath",
			"MovieTitleAttribute",
			"MovieURLAttribute",
			"MovieDateFormat",
			"MovieWaitSeconds",
			"MoviePaginationType",
			"MoviePageIncrement",
			"MoviePageURLPattern",
			"MovieCSRFCookieName",
			"MovieCSRFHeaderName",
			"MovieAPIURLPattern",
			"MoviePageStartIndex",
			"MovieResultsArrayPath",
			"MovieTitleField",
			"MovieYearField",
			"MovieImdbIDField",
			"MovieURLField",
			"MovieRatingField",
			"MovieGenreField",
			"MovieReleaseDateField",
		}
		for items2Index := range items2 {
			n := items2[items2Index]

			m[n] = "moviescraper"
		}

		return m
	}()},
}

// renderTypeFilter is the "Show settings for" choice of a config page.
func renderTypeFilter() gomponents.Node {
	items := configTypeKeys
	opts := make([]gomponents.Node, 0, 1+len(items))

	opts = append(opts, html.Option(html.Value(""), gomponents.Text("All media types")))

	for itemIndex := range items {
		k := items[itemIndex]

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
	return html.Script(gomponents.Raw(logger.JoinStrings(`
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
			el.classList.toggle('cfg-type-hidden', !show);
		});
		// Fields the entry's kind (client type, service, list type) doesn't read.
		document.querySelectorAll('[data-kinds]').forEach(function (el) {
			var item = el.closest('.array-item-enhanced');
			var sel = item && item.querySelector('[name$="_' + el.getAttribute('data-kind-field') + '"]');
			var v = sel ? sel.value : '';
			el.classList.toggle('cfg-kind-hidden', !!v && (' ' + el.getAttribute('data-kinds') + ' ').indexOf(' ' + v + ' ') < 0);
		});
		// Settings not read for the chosen use of a path.
		var roleSel = document.getElementById('cfgRoleFilter'), role = roleSel ? roleSel.value : '';
		document.querySelectorAll('[data-path-roles]').forEach(function (el) {
			el.classList.toggle('cfg-role-hidden', !!role && (' ' + el.getAttribute('data-path-roles') + ' ').indexOf(' ' + role + ' ') < 0);
		});
		// A section whose fields are all hidden goes too.
		document.querySelectorAll('.accordion-item').forEach(function (item) {
			var body = item.querySelector(':scope > .accordion-collapse > .accordion-body');
			if (!body || item.hasAttribute('data-media-types')) { return; }
			var fields = body.querySelectorAll(':scope > [data-cfg-field], :scope > .row > [data-cfg-field]');
			if (!fields.length) { return; }
			var shown = Array.prototype.filter.call(fields, function (f) { return !f.classList.contains('cfg-type-hidden') && !f.classList.contains('cfg-kind-hidden') && !f.classList.contains('cfg-role-hidden'); }).length;
			item.classList.toggle('cfg-type-hidden', shown === 0);
			var badge = item.querySelector(':scope > .accordion-header .cfg-count');
			if (badge) {
				badge.textContent = shown < fields.length ? _tf('%d of %d', shown, fields.length) : String(fields.length);
				badge.title = shown < fields.length ? _tf('%d of %d settings shown: the others don\'t apply to this type', shown, fields.length) : '';
			}
		});
	}
	window.cfgTypeFilterApply = apply;
	// A list follows its list type.
	var listTypes = `, string(jsonValue(listTypeMediaTypes)), `;
	document.addEventListener('change', function (e) {
		var n = e.target && e.target.name || '';
		if (/^(downloader_\d+_DlType|notifications_\d+_NotificationType)$/.test(n)) { apply(); }
		if (/^lists_\d+_ListType$/.test(n)) {
			var item = e.target.closest('[data-list-item]');
			if (item) {
				if (listTypes[e.target.value]) { item.setAttribute('data-media-types', listTypes[e.target.value]); } else { item.removeAttribute('data-media-types'); item.classList.remove('cfg-type-hidden'); }
				apply();
			}
		}
	});
	document.addEventListener('change', function (e) {
		if (e.target && e.target.id === 'cfgRoleFilter') { apply(); }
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
})();`)))
}
