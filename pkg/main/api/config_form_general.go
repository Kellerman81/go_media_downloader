package api

import (
	"fmt"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// renderGeneralConfig renders the general configuration section.
func renderGeneralConfig(configv *config.GeneralConfig, csrfToken string) gomponents.Node {
	group := "general"
	comments := logger.GetFieldComments(configv)
	displayNames := logger.GetFieldDisplayNames(configv)

	return html.Div(
		html.Class("config-section-enhanced"),

		// Enhanced page header with gradient background
		renderEnhancedPageHeader(
			"fa-solid fa-sliders",
			"General Configuration",
			"Configure general application settings including logging, timeouts, paths, and basic operational parameters.",
		),
		renderTypeFilter(),
		html.Script(gomponents.Raw(generalTestScript)),
		keyPageScript(),
		html.Form(
			html.Class("config-form"),

			// Configuration sections organized by category
			renderGeneralConfigSections(configv, group, comments, displayNames),

			createFormSubmitGroup(
				"Save Configuration",
				"#addalert",
				"/admin/config/general/update",
				csrfToken,
			),
			html.Div(html.ID("addalert")),
		))
}

// convertMapToSelectOptions converts a map[string][]string to []shared.SelectOption.
func convertMapToSelectOptions(optionsMap map[string][]string) []SelectOption {
	var selectOptions []SelectOption

	if options, ok := optionsMap["options"]; ok {
		selectOptions = make([]SelectOption, len(options))
		for optionIndex := range options {
			selectOptions[optionIndex] = SelectOption{
				Value: options[optionIndex],
				Label: options[optionIndex],
			}
		}
	}

	return selectOptions
}

// convertSelectOptionsToMap turns field options into the option map of
// renderFormGroup. "options" holds the labels (single selects post the label;
// see feedTypeValue); "values" holds the values, used by the multi-choice chips.
func convertSelectOptionsToMap(optionsMap []SelectOption) map[string][]string {
	selectOptions := make([]string, 0, len(optionsMap))
	values := make([]string, 0, len(optionsMap))

	for optionsMapIndex := range optionsMap {
		row := optionsMap[optionsMapIndex]

		selectOptions = append(selectOptions, row.Label)
		values = append(values, fmt.Sprint(row.Value))
	}

	return map[string][]string{"options": selectOptions, "values": values}
}

// renderGeneralConfigSections renders the [general] settings as one
// collapsible group per settings struct of config.GeneralConfig, in its order.
func renderGeneralConfigSections(
	configv *config.GeneralConfig,
	group string,
	comments map[string]string,
	displayNames map[string]string,
) gomponents.Node {
	return html.Div(
		html.Class("accordion"),
		html.ID("generalConfigAccordion"),

		// ServerSettings
		renderConfigGroup("Server", "server", true,
			[]FormFieldDefinition{
				{
					Name:  "TimeFormat",
					Type:  "select",
					Value: configv.TimeFormat,
					Options: convertMapToSelectOptions(
						map[string][]string{
							"options": {"rfc3339", "iso8601", "rfc1123", "rfc822", "rfc850"},
						},
					),
				},
				{Name: "TimeZone", Type: "text", Value: configv.TimeZone},
				{Name: "UserAgent", Type: "text", Value: configv.UserAgent},
				{Name: "WebPort", Type: "text", Value: configv.WebPort},
				{
					Name:  "WebAPIKey",
					Type:  "password",
					Value: configv.WebAPIKey,
					Addon: renderGenerateAPIKeyButton(logger.JoinStrings(group, "_WebAPIKey")),
				},
				{Name: "WebPortalEnabled", Type: "checkbox", Value: configv.WebPortalEnabled},
				{Name: "PublicURL", Type: "text", Value: configv.PublicURL},
				{Name: "RegistrationEnabled", Type: "checkbox", Value: configv.RegistrationEnabled},
				{
					Name:  "PasswordResetDisabled",
					Type:  "checkbox",
					Value: configv.PasswordResetDisabled,
				},
				{Name: "PasswordMinLength", Type: "number", Value: configv.PasswordMinLength},
				{Name: "PasswordCharClasses", Type: "number", Value: configv.PasswordCharClasses},
				{
					Name:  "RequireTwoFactor",
					Type:  "select",
					Value: configv.RequireTwoFactor,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": {"", "admins", "all"}},
					),
				},
				{Name: "EnableFileWatcher", Type: "checkbox", Value: configv.EnableFileWatcher},
				{Name: "ConfigSkipComments", Type: "checkbox", Value: configv.ConfigSkipComments},
				{Name: "ConfigSkipEmpty", Type: "checkbox", Value: configv.ConfigSkipEmpty},
			}, group, comments, displayNames),

		// LoggingSettings
		renderConfigGroup("Logging", "logging", false,
			[]FormFieldDefinition{
				{
					Name:  "LogLevel",
					Type:  "select",
					Value: configv.LogLevel,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": {"info", "debug", "warning"}},
					),
				},
				{
					Name:  "DBLogLevel",
					Type:  "select",
					Value: configv.DBLogLevel,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": {"info", "debug"}},
					),
				},
				{Name: "LogFileSize", Type: "number", Value: configv.LogFileSize},
				{Name: "LogFileCount", Type: "number", Value: configv.LogFileCount},
				{Name: "LogCompress", Type: "checkbox", Value: configv.LogCompress},
				{Name: "LogToFileOnly", Type: "checkbox", Value: configv.LogToFileOnly},
				{Name: "LogColorize", Type: "checkbox", Value: configv.LogColorize},
			}, group, comments, displayNames),

		// JobSettings
		renderConfigGroup("Jobs and Workers", "jobs", false,
			[]FormFieldDefinition{
				{Name: "WorkerMetadata", Type: "number", Value: configv.WorkerMetadata},
				{Name: "WorkerFiles", Type: "number", Value: configv.WorkerFiles},
				{Name: "WorkerParse", Type: "number", Value: configv.WorkerParse},
				{Name: "WorkerSearch", Type: "number", Value: configv.WorkerSearch},
				{Name: "WorkerRSS", Type: "number", Value: configv.WorkerRSS},
				{Name: "WorkerIndexer", Type: "number", Value: configv.WorkerIndexer},
				{Name: "SchedulerDisabled", Type: "checkbox", Value: configv.SchedulerDisabled},
				{
					Name:  "UseCronInsteadOfInterval",
					Type:  "checkbox",
					Value: configv.UseCronInsteadOfInterval,
				},
				{
					Name:  "FailedIndexerBlockTime",
					Type:  "number",
					Value: configv.FailedIndexerBlockTime,
				},
			}, group, comments, displayNames),

		// CacheSettings
		renderConfigGroup("Cache", "cache", false,
			[]FormFieldDefinition{
				{Name: "UseMediaCache", Type: "checkbox", Value: configv.UseMediaCache},
				{Name: "UseFileCache", Type: "checkbox", Value: configv.UseFileCache},
				{Name: "UseHistoryCache", Type: "checkbox", Value: configv.UseHistoryCache},
				{Name: "CacheDuration", Type: "number", Value: configv.CacheDuration},
				{Name: "CacheAutoExtend", Type: "checkbox", Value: configv.CacheAutoExtend},
				{Name: "UseIndexedCache", Type: "checkbox", Value: configv.UseIndexedCache},
				{Name: "SearcherSize", Type: "number", Value: configv.SearcherSize},
			}, group, comments, displayNames),

		// DatabaseSettings
		renderConfigGroup("Database", "database", false,
			[]FormFieldDefinition{
				{
					Name:  "DatabaseType",
					Type:  "select",
					Value: configv.DatabaseType,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": {"sqlite", "mysql"}},
					),
				},
				{Name: "DatabaseDSN", Type: "password", Value: configv.DatabaseDSN},
				{Name: "ImdbDatabaseDSN", Type: "password", Value: configv.ImdbDatabaseDSN},
				{Name: "MaxDatabaseBackups", Type: "number", Value: configv.MaxDatabaseBackups},
				{
					Name:  "DatabaseBackupStopTasks",
					Type:  "checkbox",
					Value: configv.DatabaseBackupStopTasks,
				},
			}, group, comments, displayNames),

		// MetadataSources
		renderConfigGroup("Metadata Sources", "metadata", false,
			[]FormFieldDefinition{
				{Name: "CertificationCountry", Type: "text", Value: configv.CertificationCountry},
				{Name: "AgeLimitShowUnrated", Type: "checkbox", Value: configv.AgeLimitShowUnrated},
				{Name: "MovieMetaSourceImdb", Type: "checkbox", Value: configv.MovieMetaSourceImdb},
				{Name: "MovieMetaSourceTmdb", Type: "checkbox", Value: configv.MovieMetaSourceTmdb},
				{Name: "MovieMetaSourceOmdb", Type: "checkbox", Value: configv.MovieMetaSourceOmdb},
				{
					Name:  "MovieMetaSourceTrakt",
					Type:  "checkbox",
					Value: configv.MovieMetaSourceTrakt,
				},
				{Name: "MovieMetaSourcePlex", Type: "checkbox", Value: configv.MovieMetaSourcePlex},
				{
					Name:  "MovieMetaSourceJellyfin",
					Type:  "checkbox",
					Value: configv.MovieMetaSourceJellyfin,
				},
				{
					Name:  "MovieAlternateTitleMetaSourceImdb",
					Type:  "checkbox",
					Value: configv.MovieAlternateTitleMetaSourceImdb,
				},
				{
					Name:  "MovieAlternateTitleMetaSourceTmdb",
					Type:  "checkbox",
					Value: configv.MovieAlternateTitleMetaSourceTmdb,
				},
				{
					Name:  "MovieAlternateTitleMetaSourceTrakt",
					Type:  "checkbox",
					Value: configv.MovieAlternateTitleMetaSourceTrakt,
				},
				{
					Name:  "SerieAlternateTitleMetaSourceImdb",
					Type:  "checkbox",
					Value: configv.SerieAlternateTitleMetaSourceImdb,
				},
				{
					Name:  "SerieAlternateTitleMetaSourceTrakt",
					Type:  "checkbox",
					Value: configv.SerieAlternateTitleMetaSourceTrakt,
				},
				{
					Name:  "MovieMetaSourcePriority",
					Type:  "array",
					Value: configv.MovieMetaSourcePriority,
				},
				{
					Name:  "MovieRSSMetaSourcePriority",
					Type:  "array",
					Value: configv.MovieRSSMetaSourcePriority,
				},
				{
					Name:  "MovieParseMetaSourcePriority",
					Type:  "array",
					Value: configv.MovieParseMetaSourcePriority,
				},
				{Name: "SerieMetaSourceTmdb", Type: "checkbox", Value: configv.SerieMetaSourceTmdb},
				{
					Name:  "SerieMetaSourceTrakt",
					Type:  "checkbox",
					Value: configv.SerieMetaSourceTrakt,
				},
				{Name: "SerieMetaSourcePlex", Type: "checkbox", Value: configv.SerieMetaSourcePlex},
				{
					Name:  "SerieMetaSourceJellyfin",
					Type:  "checkbox",
					Value: configv.SerieMetaSourceJellyfin,
				},
				{
					Name:  "SerieMetaSourcePriority",
					Type:  "array",
					Value: configv.SerieMetaSourcePriority,
				},
				{
					Name:  "MusicMetaSourcePriority",
					Type:  "array",
					Value: configv.MusicMetaSourcePriority,
				},
				{
					Name:  "MusicMetaSourcePenalties",
					Type:  "floatmap",
					Value: configv.MusicMetaSourcePenalties,
				},
				{
					Name:  "AudiobookMetaSourcePriority",
					Type:  "array",
					Value: configv.AudiobookMetaSourcePriority,
				},
			}, group, comments, displayNames),

		// ProviderKeys
		renderConfigGroup("Provider API Keys", "provider_keys", false,
			[]FormFieldDefinition{
				{Name: "OmdbAPIKey", Type: "password", Value: configv.OmdbAPIKey},
				{Name: "TheMovieDBApiKey", Type: "password", Value: configv.TheMovieDBApiKey},
				{Name: "SpotifyClientID", Type: "text", Value: configv.SpotifyClientID},
				{Name: "SpotifyClientSecret", Type: "password", Value: configv.SpotifyClientSecret},
				{Name: "TraktClientID", Type: "text", Value: configv.TraktClientID},
				{Name: "TraktClientSecret", Type: "password", Value: configv.TraktClientSecret},
				{Name: "TraktRedirectUrl", Type: "text", Value: configv.TraktRedirectUrl},
				{Name: "GoodreadsAPIKey", Type: "password", Value: configv.GoodreadsAPIKey},
				{Name: "DiscogsToken", Type: "password", Value: configv.DiscogsToken},
				{Name: "AcoustIDAPIKey", Type: "password", Value: configv.AcoustIDAPIKey},
				{Name: "LastFMAPIKey", Type: "password", Value: configv.LastFMAPIKey},
				{Name: "TheAudioDBAPIKey", Type: "password", Value: configv.TheAudioDBAPIKey},
				{Name: "OpenSubtitlesAPIKey", Type: "password", Value: configv.OpenSubtitlesAPIKey},
				{Name: "OpenSubtitlesUser", Type: "text", Value: configv.OpenSubtitlesUser},
				{
					Name:  "OpenSubtitlesPassword",
					Type:  "password",
					Value: configv.OpenSubtitlesPassword,
				},
				{Name: "ThePornDBAPIKey", Type: "password", Value: configv.ThePornDBAPIKey},
			}, group, comments, displayNames),

		// ProviderLimits
		renderConfigGroup("Provider Rate Limits and Timeouts", "provider_limits", false,
			[]FormFieldDefinition{
				{Name: "TraktLimiterSeconds", Type: "number", Value: configv.TraktLimiterSeconds},
				{Name: "TraktLimiterCalls", Type: "number", Value: configv.TraktLimiterCalls},
				{Name: "TvdbLimiterSeconds", Type: "number", Value: configv.TvdbLimiterSeconds},
				{Name: "TvdbLimiterCalls", Type: "number", Value: configv.TvdbLimiterCalls},
				{Name: "TmdbLimiterSeconds", Type: "number", Value: configv.TmdbLimiterSeconds},
				{Name: "TmdbLimiterCalls", Type: "number", Value: configv.TmdbLimiterCalls},
				{Name: "OmdbLimiterSeconds", Type: "number", Value: configv.OmdbLimiterSeconds},
				{Name: "OmdbLimiterCalls", Type: "number", Value: configv.OmdbLimiterCalls},
				{Name: "TvmazeLimiterSeconds", Type: "number", Value: configv.TvmazeLimiterSeconds},
				{Name: "TvmazeLimiterCalls", Type: "number", Value: configv.TvmazeLimiterCalls},
				{
					Name:  "TheMovieDBDisableTLSVerify",
					Type:  "checkbox",
					Value: configv.TheMovieDBDisableTLSVerify,
				},
				{
					Name:  "TraktDisableTLSVerify",
					Type:  "checkbox",
					Value: configv.TraktDisableTLSVerify,
				},
				{
					Name:  "OmdbDisableTLSVerify",
					Type:  "checkbox",
					Value: configv.OmdbDisableTLSVerify,
				},
				{
					Name:  "TvdbDisableTLSVerify",
					Type:  "checkbox",
					Value: configv.TvdbDisableTLSVerify,
				},
				{
					Name:  "TvmazeDisableTLSVerify",
					Type:  "checkbox",
					Value: configv.TvmazeDisableTLSVerify,
				},
				{Name: "OmdbTimeoutSeconds", Type: "number", Value: configv.OmdbTimeoutSeconds},
				{Name: "TmdbTimeoutSeconds", Type: "number", Value: configv.TmdbTimeoutSeconds},
				{Name: "TvdbTimeoutSeconds", Type: "number", Value: configv.TvdbTimeoutSeconds},
				{Name: "TraktTimeoutSeconds", Type: "number", Value: configv.TraktTimeoutSeconds},
				{Name: "TvmazeTimeoutSeconds", Type: "number", Value: configv.TvmazeTimeoutSeconds},
				{Name: "PlexLimiterSeconds", Type: "number", Value: configv.PlexLimiterSeconds},
				{Name: "PlexLimiterCalls", Type: "number", Value: configv.PlexLimiterCalls},
				{Name: "PlexTimeoutSeconds", Type: "number", Value: configv.PlexTimeoutSeconds},
				{
					Name:  "PlexDisableTLSVerify",
					Type:  "checkbox",
					Value: configv.PlexDisableTLSVerify,
				},
				{
					Name:  "JellyfinLimiterSeconds",
					Type:  "number",
					Value: configv.JellyfinLimiterSeconds,
				},
				{Name: "JellyfinLimiterCalls", Type: "number", Value: configv.JellyfinLimiterCalls},
				{
					Name:  "JellyfinTimeoutSeconds",
					Type:  "number",
					Value: configv.JellyfinTimeoutSeconds,
				},
				{
					Name:  "JellyfinDisableTLSVerify",
					Type:  "checkbox",
					Value: configv.JellyfinDisableTLSVerify,
				},
				{
					Name:  "OpenLibraryLimiterSeconds",
					Type:  "number",
					Value: configv.OpenLibraryLimiterSeconds,
				},
				{
					Name:  "OpenLibraryLimiterCalls",
					Type:  "number",
					Value: configv.OpenLibraryLimiterCalls,
				},
				{
					Name:  "GoodreadsLimiterSeconds",
					Type:  "number",
					Value: configv.GoodreadsLimiterSeconds,
				},
				{
					Name:  "GoodreadsLimiterCalls",
					Type:  "number",
					Value: configv.GoodreadsLimiterCalls,
				},
				{
					Name:  "AudibleLimiterSeconds",
					Type:  "number",
					Value: configv.AudibleLimiterSeconds,
				},
				{Name: "AudibleLimiterCalls", Type: "number", Value: configv.AudibleLimiterCalls},
				{Name: "AudnexLimiterSeconds", Type: "number", Value: configv.AudnexLimiterSeconds},
				{Name: "AudnexLimiterCalls", Type: "number", Value: configv.AudnexLimiterCalls},
				{
					Name:  "MusicBrainzLimiterSeconds",
					Type:  "number",
					Value: configv.MusicBrainzLimiterSeconds,
				},
				{
					Name:  "MusicBrainzLimiterCalls",
					Type:  "number",
					Value: configv.MusicBrainzLimiterCalls,
				},
				{
					Name:  "DiscogsLimiterSeconds",
					Type:  "number",
					Value: configv.DiscogsLimiterSeconds,
				},
				{Name: "DiscogsLimiterCalls", Type: "number", Value: configv.DiscogsLimiterCalls},
				{
					Name:  "AcoustIDLimiterSeconds",
					Type:  "number",
					Value: configv.AcoustIDLimiterSeconds,
				},
				{Name: "AcoustIDLimiterCalls", Type: "number", Value: configv.AcoustIDLimiterCalls},
				{Name: "LastFMLimiterSeconds", Type: "number", Value: configv.LastFMLimiterSeconds},
				{Name: "LastFMLimiterCalls", Type: "number", Value: configv.LastFMLimiterCalls},
				{Name: "ITunesLimiterSeconds", Type: "number", Value: configv.ITunesLimiterSeconds},
				{Name: "ITunesLimiterCalls", Type: "number", Value: configv.ITunesLimiterCalls},
				{
					Name:  "TheAudioDBLimiterSeconds",
					Type:  "number",
					Value: configv.TheAudioDBLimiterSeconds,
				},
				{
					Name:  "TheAudioDBLimiterCalls",
					Type:  "number",
					Value: configv.TheAudioDBLimiterCalls,
				},
				{Name: "DeezerLimiterSeconds", Type: "number", Value: configv.DeezerLimiterSeconds},
				{Name: "DeezerLimiterCalls", Type: "number", Value: configv.DeezerLimiterCalls},
			}, group, comments, displayNames),

		// MediaServers
		renderConfigGroup("Plex, Jellyfin and Emby Servers", "media_servers", false,
			[]FormFieldDefinition{
				{Name: "PlexServerURL", Type: "text", Value: configv.PlexServerURL},
				{Name: "PlexToken", Type: "password", Value: configv.PlexToken},
				{Name: "JellyfinServerURL", Type: "text", Value: configv.JellyfinServerURL},
				{Name: "JellyfinToken", Type: "password", Value: configv.JellyfinToken},
				{Name: "EmbyServerURL", Type: "text", Value: configv.EmbyServerURL},
				{Name: "EmbyToken", Type: "password", Value: configv.EmbyToken},
				{Name: "RefreshMediaServers", Type: "checkbox", Value: configv.RefreshMediaServers},
				{Name: "MediaServerPathMap", Type: "array", Value: configv.MediaServerPathMap},
				{Name: "PlexPathMap", Type: "array", Value: configv.PlexPathMap},
				{Name: "JellyfinPathMap", Type: "array", Value: configv.JellyfinPathMap},
				{Name: "EmbyPathMap", Type: "array", Value: configv.EmbyPathMap},
			}, group, comments, displayNames),

		// LibrarySettings
		renderConfigGroup("Library and Player", "library", false,
			[]FormFieldDefinition{
				{Name: "CoverCacheDir", Type: "folderpath", Value: configv.CoverCacheDir},
				{Name: "CacheKeepDays", Type: "keepdays", Value: configv.CacheKeepDays},
				{Name: "PlayerVideoProfiles", Type: "array", Value: configv.PlayerVideoProfiles},
				{Name: "PlayerAudioBitrates", Type: "arrayint", Value: configv.PlayerAudioBitrates},
				{Name: "PlayerMaxTranscodes", Type: "number", Value: configv.PlayerMaxTranscodes},
				{Name: "PlayerMaxBandwidth", Type: "number", Value: configv.PlayerMaxBandwidth},
				{
					Name:  "PlayerSpeedTestMinutes",
					Type:  "number",
					Value: configv.PlayerSpeedTestMinutes,
				},
				{
					Name:  "PlayerHWAccel",
					Type:  "select",
					Value: configv.PlayerHWAccel,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": {"none", "auto", "vaapi", "qsv", "nvenc"}},
					),
				},
				{Name: "PlayerHWDevice", Type: "text", Value: configv.PlayerHWDevice},
				{
					Name:  "PlayerX264Preset",
					Type:  "select",
					Value: configv.PlayerX264Preset,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": playerX264Presets},
					),
				},
				{Name: "PlayerCRF", Type: "number", Value: configv.PlayerCRF},
				{Name: "PlayerThreads", Type: "number", Value: configv.PlayerThreads},
				{
					Name:  "PlayerThrottleSeconds",
					Type:  "number",
					Value: configv.PlayerThrottleSeconds,
				},
				{Name: "PlayerTranscodeDir", Type: "folderpath", Value: configv.PlayerTranscodeDir},
				{Name: "PlayerToneMap", Type: "checkbox", Value: configv.PlayerToneMap},
				{
					Name:  "PlayerToneMapAlgorithm",
					Type:  "select",
					Value: configv.PlayerToneMapAlgorithm,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": playerToneMapAlgorithms},
					),
				},
				{
					Name:  "PlayerNoVideoTranscode",
					Type:  "checkbox",
					Value: configv.PlayerNoVideoTranscode,
				},
				{
					Name:  "PlayerDeinterlace",
					Type:  "select",
					Value: configv.PlayerDeinterlace,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": playerDeinterlacers},
					),
				},
				{
					Name:  "PlayerDeinterlaceDouble",
					Type:  "checkbox",
					Value: configv.PlayerDeinterlaceDouble,
				},
				{Name: "PlayerDownmixBoost", Type: "number", Value: configv.PlayerDownmixBoost},
				{
					Name:  "PlayerUpscaleSharpen",
					Type:  "checkbox",
					Value: configv.PlayerUpscaleSharpen,
				},
				{Name: "CastURL", Type: "text", Value: configv.CastURL},
				{Name: "KaraokeSeparationURL", Type: "text", Value: configv.KaraokeSeparationURL},
			}, group, comments, displayNames),

		// AppsSettings
		renderConfigGroup("Apps and Devices", "clients", false,
			[]FormFieldDefinition{
				{Name: "ServeWebDAV", Type: "checkbox", Value: configv.ServeWebDAV},
				{Name: "ServeJellyfin", Type: "checkbox", Value: configv.ServeJellyfin},
				{Name: "ServeAudiobookshelf", Type: "checkbox", Value: configv.ServeAudiobookshelf},
				{Name: "ServeSubsonic", Type: "checkbox", Value: configv.ServeSubsonic},
				{Name: "ServeOPDS", Type: "checkbox", Value: configv.ServeOPDS},
				{Name: "ServeDLNA", Type: "checkbox", Value: configv.ServeDLNA},
				{Name: "DLNAUser", Type: "text", Value: configv.DLNAUser},
				{Name: "DLNAURL", Type: "text", Value: configv.DLNAURL},
				{Name: "ServerName", Type: "text", Value: configv.ServerName},
			}, group, comments, displayNames),

		// WatchedSyncSettings
		renderConfigGroup("Watched Sync", "watched_sync", false,
			[]FormFieldDefinition{
				{Name: "WatchedSyncUser", Type: "text", Value: configv.WatchedSyncUser},
				{Name: "WatchedSyncPlex", Type: "checkbox", Value: configv.WatchedSyncPlex},
				{
					Name:  "WatchedSyncJellyfinUser",
					Type:  "text",
					Value: configv.WatchedSyncJellyfinUser,
				},
				{
					Name:  "WatchedSyncPlexDirection",
					Type:  "select",
					Value: configv.WatchedSyncPlexDirection,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": syncDirections[1:]},
					),
				},
				{
					Name:  "WatchedSyncJellyfinDirection",
					Type:  "select",
					Value: configv.WatchedSyncJellyfinDirection,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": syncDirections[1:]},
					),
				},
				{Name: "WatchedSyncEmbyUser", Type: "text", Value: configv.WatchedSyncEmbyUser},
				{
					Name:  "WatchedSyncEmbyDirection",
					Type:  "select",
					Value: configv.WatchedSyncEmbyDirection,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": syncDirections[1:]},
					),
				},
				{
					Name:  "WatchedSyncTraktDirection",
					Type:  "select",
					Value: configv.WatchedSyncTraktDirection,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": syncDirections},
					),
				},
				{Name: "WatchedAcrossGroups", Type: "checkbox", Value: configv.WatchedAcrossGroups},
				{Name: "SuggestionsEnabled", Type: "checkbox", Value: configv.SuggestionsEnabled},
				{Name: "MusicAnalysis", Type: "checkbox", Value: configv.MusicAnalysis},
				{Name: "MusicAnalysisWorkers", Type: "number", Value: configv.MusicAnalysisWorkers},
			}, group, comments, displayNames),

		// UserNotifications
		renderConfigGroup("User Notifications", "user_notifications", false,
			[]FormFieldDefinition{
				{Name: "UserMailNotification", Type: "text", Value: configv.UserMailNotification},
				{Name: "UserPushNotification", Type: "text", Value: configv.UserPushNotification},
				{
					Name:    "AdminContactNotifications",
					Type:    "arrayselectarray",
					Value:   configv.AdminContactNotifications,
					Options: notificationOptions(),
				},
				{Name: "UploadDir", Type: "folderpath", Value: configv.UploadDir},
				{
					Name:    "AdminUploadNotifications",
					Type:    "arrayselectarray",
					Value:   configv.AdminUploadNotifications,
					Options: notificationOptions(),
				},
			}, group, comments, displayNames),

		// ExternalTools
		renderConfigGroup("External Tools", "external", false,
			[]FormFieldDefinition{
				{
					Name:  "FfprobePath",
					Type:  "text",
					Value: configv.FfprobePath,
					Addon: renderFindToolButton(group, "FfprobePath"),
				},
				{
					Name:  "MediainfoPath",
					Type:  "text",
					Value: configv.MediainfoPath,
					Addon: renderFindToolButton(group, "MediainfoPath"),
				},
				{
					Name:  "MetaflacPath",
					Type:  "text",
					Value: configv.MetaflacPath,
					Addon: renderFindToolButton(group, "MetaflacPath"),
				},
				{Name: "UseMediainfo", Type: "checkbox", Value: configv.UseMediainfo},
				{Name: "UseMediaFallback", Type: "checkbox", Value: configv.UseMediaFallback},
				{
					Name:  "UnrarPath",
					Type:  "text",
					Value: configv.UnrarPath,
					Addon: renderFindToolButton(group, "UnrarPath"),
				},
				{
					Name:  "SevenZipPath",
					Type:  "text",
					Value: configv.SevenZipPath,
					Addon: renderFindToolButton(group, "SevenZipPath"),
				},
				{
					Name:  "YtdlpPath",
					Type:  "text",
					Value: configv.YtdlpPath,
					Addon: renderFindToolButton(group, "YtdlpPath"),
				},
				{Name: "WhisperURL", Type: "text", Value: configv.WhisperURL},
				{Name: "HeadlessChromeURL", Type: "text", Value: configv.HeadlessChromeURL},
				{
					Name:  "UnzipPath",
					Type:  "text",
					Value: configv.UnzipPath,
					Addon: renderFindToolButton(group, "UnzipPath"),
				},
				{
					Name:  "TarPath",
					Type:  "text",
					Value: configv.TarPath,
					Addon: renderFindToolButton(group, "TarPath"),
				},
				{
					Name:  "RclonePath",
					Type:  "text",
					Value: configv.RclonePath,
					Addon: renderFindToolButton(group, "RclonePath"),
				},
				{Name: "RcloneConfig", Type: "text", Value: configv.RcloneConfig},
				{
					Name:  "FpcalcPath",
					Type:  "text",
					Value: configv.FpcalcPath,
					Addon: renderFindToolButton(group, "FpcalcPath"),
				},
			}, group, comments, displayNames),

		// FileHandling
		renderConfigGroup("File Handling", "files", false,
			[]FormFieldDefinition{
				{Name: "MoveBufferSizeKB", Type: "number", Value: configv.MoveBufferSizeKB},
				{
					Name:  "DisableParserStringMatch",
					Type:  "checkbox",
					Value: configv.DisableParserStringMatch,
				},
				{Name: "UseFileBufferCopy", Type: "checkbox", Value: configv.UseFileBufferCopy},
				{Name: "MinFreeSpaceGB", Type: "number", Value: configv.MinFreeSpaceGB},
				{
					Name:  "StorageLowSpacePercent",
					Type:  "number",
					Value: configv.StorageLowSpacePercent,
				},
				{
					Name:  "StorageCriticalSpacePercent",
					Type:  "number",
					Value: configv.StorageCriticalSpacePercent,
				},
			}, group, comments, displayNames),

		// PhotoSettings
		renderConfigGroup("Photos", "photos", false,
			[]FormFieldDefinition{
				{Name: "PhotoDiaryGapDays", Type: "number", Value: configv.PhotoDiaryGapDays},
				{
					Name:  "PhotoPlaceLookup",
					Type:  "select",
					Value: configv.PhotoPlaceLookup,
					Options: convertMapToSelectOptions(
						map[string][]string{"options": photoPlaceLookups},
					),
				},
				{Name: "PhotoMapTiles", Type: "text", Value: configv.PhotoMapTiles},
				{Name: "PhotoPublic", Type: "checkbox", Value: configv.PhotoPublic},
				{Name: "PhotoAIURL", Type: "text", Value: configv.PhotoAIURL},
				{Name: "AIImageURL", Type: "text", Value: configv.AIImageURL},
				{Name: "AIImageKey", Type: "password", Value: configv.AIImageKey},
				{Name: "AIImageModel", Type: "text", Value: configv.AIImageModel},
			}, group, comments, displayNames),

		// GameSettings
		renderConfigGroup("Games", "games", false,
			[]FormFieldDefinition{
				{Name: "IGDBClientID", Type: "text", Value: configv.IGDBClientID},
				{Name: "IGDBClientSecret", Type: "password", Value: configv.IGDBClientSecret},
				{Name: "ScreenScraperDevID", Type: "text", Value: configv.ScreenScraperDevID},
				{
					Name:  "ScreenScraperDevPassword",
					Type:  "password",
					Value: configv.ScreenScraperDevPassword,
				},
				{Name: "ScreenScraperUser", Type: "text", Value: configv.ScreenScraperUser},
				{
					Name:  "ScreenScraperPassword",
					Type:  "password",
					Value: configv.ScreenScraperPassword,
				},
				{Name: "GameCoverLookups", Type: "number", Value: configv.GameCoverLookups},
				{Name: "TheGamesDBKey", Type: "password", Value: configv.TheGamesDBKey},
			}, group, comments, displayNames),

		// ComicSettings
		renderConfigGroup("Comics", "comics", false,
			[]FormFieldDefinition{
				{Name: "ComicVineKey", Type: "password", Value: configv.ComicVineKey},
			}, group, comments, displayNames),

		// BrandingSettings
		renderConfigGroup("Branding", "branding", false,
			[]FormFieldDefinition{
				{Name: "BrandName", Type: "text", Value: configv.BrandName},
				{Name: "BrandSubtitle", Type: "text", Value: configv.BrandSubtitle},
				{Name: "BrandIcon", Type: "text", Value: configv.BrandIcon},
				{Name: "BrandCSS", Type: "textarea", Value: configv.BrandCSS},
				{Name: "HelpWikiURL", Type: "text", Value: configv.HelpWikiURL},
			}, group, comments, displayNames),
	)
}

// renderFindToolButton is the Find button under a tool path: it looks for
// the program on the server and fills the field (window.gmdFindTool); the
// admin still saves.
func renderFindToolButton(group, field string) gomponents.Node {
	return html.Button(
		html.Class("btn btn-outline-secondary"),
		html.Type("button"),
		html.Title("Find the program on the system"),
		html.I(html.Class("fa-solid fa-magnifying-glass me-1")),
		gomponents.Text("Find"),
		gomponents.Attr(
			"onclick",
			fmt.Sprintf("gmdFindTool(this, %q, %q)", field, logger.JoinStrings(group, "_", field)),
		),
	)
}

// renderImdbConfig renders the IMDB configuration section.
func renderImdbConfig(configv *config.ImdbConfig, csrfToken string) gomponents.Node {
	group := "imdb"
	comments := logger.GetFieldComments(configv)
	displayNames := logger.GetFieldDisplayNames(configv)

	fields := createImdbConfigFields(configv)
	formGroups := renderFormFields(group, comments, displayNames, fields)

	return html.Div(
		html.Class("config-section-enhanced"),

		// Enhanced page header with gradient background
		renderEnhancedPageHeader(
			"fa-solid fa-film",
			"IMDB Configuration",
			"Configure IMDB database settings including titles, ratings, episodes, and cast information.",
		),

		html.Form(
			html.Class("config-form"),
			gomponents.Group(formGroups),

			createFormSubmitGroup(
				"Save Configuration",
				"#addalert",
				"/admin/config/imdb/update",
				csrfToken,
			),
			html.Div(html.ID("addalert")),
		),
	)
}

func configChoices(values ...string) []SelectOption {
	options := make([]SelectOption, 0, len(values))
	for valueIndex := range values {
		value := values[valueIndex]

		options = append(options, SelectOption{Value: value, Label: value})
	}

	return options
}
