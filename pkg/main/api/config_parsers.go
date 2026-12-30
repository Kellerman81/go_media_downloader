package api

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// parseDownloaderConfigs parses form data into DownloaderConfig slice.
func parseDownloaderConfigs(c *gin.Context) ([]config.DownloaderConfig, error) {
	configs, err := parseConfigFromForm(c, "downloader", createDownloaderConfig)
	if err != nil {
		return nil, err
	}

	if err := validateDownloaderConfig(configs); err != nil {
		return nil, err
	}

	return configs, nil
}

// parseListsConfigs parses form data into ListsConfig slice.
func parseListsConfigs(c *gin.Context) ([]config.ListsConfig, error) {
	configs, err := parseConfigFromForm(c, "lists", createListsConfig)
	if err != nil {
		return nil, err
	}

	if err := validateListsConfig(configs); err != nil {
		return nil, err
	}

	return configs, nil
}

// parseIndexersConfigs parses form data into IndexersConfig slice.
func parseIndexersConfigs(c *gin.Context) ([]config.IndexersConfig, error) {
	configs, err := parseConfigFromForm(c, "indexers", createIndexersConfig)
	if err != nil {
		return nil, err
	}

	if err := validateIndexersConfig(configs); err != nil {
		return nil, err
	}

	return configs, nil
}

// parsePathsConfigs parses form data into PathsConfig slice.
func parsePathsConfigs(c *gin.Context) ([]config.PathsConfig, error) {
	configs, err := parseConfigFromForm(c, "paths", createPathsConfig)
	if err != nil {
		return nil, err
	}

	if err := validatePathsConfig(configs); err != nil {
		return nil, err
	}

	return configs, nil
}

// parseNotificationConfigs parses form data into NotificationConfig slice.
func parseNotificationConfigs(c *gin.Context) ([]config.NotificationConfig, error) {
	configs, err := parseConfigFromForm(c, "notifications", createNotificationConfig)
	if err != nil {
		return nil, err
	}

	if err := validateNotificationConfig(configs); err != nil {
		return nil, err
	}

	return configs, nil
}

// parseRegexConfigs parses form data into RegexConfig slice.
func parseRegexConfigs(c *gin.Context) ([]config.RegexConfig, error) {
	configs, err := parseConfigFromForm(c, "regex", createRegexConfig)
	if err != nil {
		return nil, err
	}

	return configs, validateRegexConfig(configs)
}

// parseQualityConfigs parses form data into QualityConfig slice.
func parseQualityConfigs(c *gin.Context) ([]config.QualityConfig, error) {
	configs, err := parseConfigFromForm(c, "quality_main", createQualityConfig)
	if err != nil {
		return nil, err
	}

	return configs, validateQualityConfig(configs)
}

// parseSchedulerConfigs parses form data into SchedulerConfig slice.
func parseSchedulerConfigs(c *gin.Context) ([]config.SchedulerConfig, error) {
	configs, err := parseConfigFromForm(c, "scheduler", createSchedulerConfig)
	if err != nil {
		return nil, err
	}

	return configs, validateSchedulerConfig(configs)
}

func parseMediaTypeConfig(
	c *gin.Context,
	mediaType, index string,
) (config.MediaTypeConfig, error) {
	var cfg config.MediaTypeConfig

	builder := NewConfigBuilder(c, fmt.Sprintf("media_main_%s_%s", mediaType, index), "")

	builder.SetStringRequired(&cfg.Name, "Name").
		SetString(&cfg.DisplayName, "DisplayName").
		SetString(&cfg.IntroVideo, "IntroVideo").
		SetString(&cfg.DefaultQuality, "DefaultQuality").
		SetString(&cfg.DefaultResolution, "DefaultResolution").
		SetString(&cfg.Naming, "Naming").
		SetString(&cfg.TemplateQuality, "TemplateQuality").
		SetString(&cfg.TemplateScheduler, "TemplateScheduler").
		SetString(&cfg.MetadataLanguage, "MetadataLanguage").
		SetStringArrayFromForm(&cfg.MetadataTitleLanguages, "MetadataTitleLanguages").
		SetBool(&cfg.Structure, "Structure").
		SetUint16(&cfg.SearchmissingIncremental, "SearchmissingIncremental").
		SetUint16(&cfg.SearchupgradeIncremental, "SearchupgradeIncremental").
		SetString(&cfg.AudibleRegion, "AudibleRegion").
		SetStringArrayFromForm(&cfg.SubtitleLanguages, "SubtitleLanguages").
		SetStringMultiSelectArray(&cfg.Precache, "Precache").
		SetBool(&cfg.DisableDownload, "DisableDownload").
		SetBool(&cfg.DisableShare, "DisableShare").
		SetBool(&cfg.DisableFileDelete, "DisableFileDelete").
		SetString(&cfg.ArchivePath, "ArchivePath")

	kind := precacheMediaTypes[mediaType]

	cfg.Precache = slices.DeleteFunc(
		cfg.Precache,
		func(cache string) bool { return !config.CanPrecache(cache, kind) },
	)

	return cfg, builder.Err()
}

func parseMediaDataConfigs(
	c *gin.Context,
	mediaType, index string,
) ([]config.MediaDataConfig, error) {
	prefix := fmt.Sprintf("media_%s_%s_data", mediaType, index)

	var (
		configs []config.MediaDataConfig
		errs    []error
	)

	subIndexes := formRowIndexes(
		c.Request.PostForm,
		logger.JoinStrings(prefix, "_"),
		"_TemplatePath",
	)
	for subIndexeIndex := range subIndexes {
		subIndex := subIndexes[subIndexeIndex]
		builder := NewConfigBuilder(c, logger.JoinStrings(prefix, "_", subIndex), "")

		var cfg config.MediaDataConfig

		builder.SetStringRequired(&cfg.TemplatePath, "TemplatePath")

		if cfg.TemplatePath == "" {
			continue
		}

		builder.SetBool(&cfg.AddFound, "AddFound").
			SetString(&cfg.AddFoundList, "AddFoundList").
			SetBool(&cfg.EnableUnpacking, "EnableUnpacking").
			SetBool(&cfg.WriteRenameLog, "WriteRenameLog").
			SetBool(&cfg.EmbedArt, "EmbedArt").
			SetBool(&cfg.EmbedLyrics, "EmbedLyrics").
			SetBool(&cfg.SkipSeriesTrackMatch, "SkipSeriesTrackMatch").
			SetBool(&cfg.AllowAlternativeReleases, "AllowAlternativeReleases").
			SetStringArrayFromForm(&cfg.AllowedReleaseTypes, "AllowedReleaseTypes").
			SetStringArrayFromForm(&cfg.MBMediaFormats, "MBMediaFormats").
			SetBool(&cfg.AllowAllFormatsWhenStructuring, "AllowAllFormatsWhenStructuring").
			SetInt(&cfg.PerTrackToleranceSeconds, "PerTrackToleranceSeconds").
			SetInt(&cfg.PerTrackToleranceSecondsMax, "PerTrackToleranceSecondsMax").
			SetInt(&cfg.MaxTotalDifferenceSeconds, "MaxTotalDifferenceSeconds").
			SetBool(&cfg.AllowMissingTracks, "AllowMissingTracks").
			SetBool(&cfg.AllowExtraTracks, "AllowExtraTracks").
			SetBool(&cfg.AllowCountMismatchIfTotalMatch, "AllowCountMismatchIfTotalMatch").
			SetBool(&cfg.ReplaceEmbeddedChapters, "ReplaceEmbeddedChapters").
			SetBool(&cfg.ExceedToleranceIfTotalMatch, "ExceedToleranceIfTotalMatch").
			SetFloat64(&cfg.StrongRecThresh, "StrongRecThresh").
			SetFloat64(&cfg.MediumRecThresh, "MediumRecThresh").
			SetFloat64(&cfg.TrackTitleWeight, "TrackTitleWeight").
			SetFloat64(&cfg.TrackIndexWeight, "TrackIndexWeight").
			SetFloat64(&cfg.TrackLengthWeight, "TrackLengthWeight").
			SetFloat64(&cfg.TrackArtistWeight, "TrackArtistWeight").
			SetFloat64(&cfg.TrackIdWeight, "TrackIdWeight").
			SetBool(&cfg.DiscoverSeriesAlbums, "DiscoverSeriesAlbums")

		if err := builder.Err(); err != nil {
			errs = append(errs, err)
		}

		configs = append(configs, cfg)
	}

	return configs, errors.Join(errs...)
}

func parseMediaDataImportConfigs(
	c *gin.Context,
	mediaType, index string,
) ([]config.MediaDataImportConfig, error) {
	prefix := fmt.Sprintf("media_%s_%s_dataimport", mediaType, index)

	var (
		configs []config.MediaDataImportConfig
		errs    []error
	)

	subIndexes := formRowIndexes(
		c.Request.PostForm,
		logger.JoinStrings(prefix, "_"),
		"_TemplatePath",
	)
	for subIndexeIndex := range subIndexes {
		subIndex := subIndexes[subIndexeIndex]
		builder := NewConfigBuilder(c, logger.JoinStrings(prefix, "_", subIndex), "")

		var cfg config.MediaDataImportConfig

		builder.SetStringRequired(&cfg.TemplatePath, "TemplatePath")

		if cfg.TemplatePath == "" {
			continue
		}

		builder.SetBool(&cfg.EnableUnpacking, "EnableUnpacking").
			SetBool(&cfg.AddFound, "AddFound").
			SetString(&cfg.AddFoundList, "AddFoundList").
			SetBool(&cfg.AllowAlternativeReleases, "AllowAlternativeReleases").
			SetStringRequired(&cfg.MoveUnprocessed, "MoveUnprocessed").
			SetString(&cfg.ConvertVideo, "ConvertVideo").
			SetString(&cfg.ConvertAudio, "ConvertAudio").
			SetString(&cfg.ConvertImage, "ConvertImage").
			SetStringArrayFromForm(&cfg.ConvertFrom, "ConvertFrom").
			SetStringRequired(&cfg.ConvertOriginals, "ConvertOriginals").
			SetBool(&cfg.EmbedArt, "EmbedArt").
			SetBool(&cfg.AllowAllFormatsWhenStructuring, "AllowAllFormatsWhenStructuring").
			SetStringArrayFromForm(&cfg.AllowedReleaseTypes, "AllowedReleaseTypes").
			SetStringArrayFromForm(&cfg.MBMediaFormats, "MBMediaFormats").
			SetInt(&cfg.PerTrackToleranceSeconds, "PerTrackToleranceSeconds").
			SetInt(&cfg.PerTrackToleranceSecondsMax, "PerTrackToleranceSecondsMax").
			SetInt(&cfg.MaxTotalDifferenceSeconds, "MaxTotalDifferenceSeconds").
			SetBool(&cfg.AllowMissingTracks, "AllowMissingTracks").
			SetBool(&cfg.AllowExtraTracks, "AllowExtraTracks").
			SetBool(&cfg.AllowCountMismatchIfTotalMatch, "AllowCountMismatchIfTotalMatch").
			SetBool(&cfg.ReplaceEmbeddedChapters, "ReplaceEmbeddedChapters").
			SetBool(&cfg.ExceedToleranceIfTotalMatch, "ExceedToleranceIfTotalMatch").
			SetFloat64(&cfg.StrongRecThresh, "StrongRecThresh").
			SetFloat64(&cfg.MediumRecThresh, "MediumRecThresh").
			SetFloat64(&cfg.TrackTitleWeight, "TrackTitleWeight").
			SetFloat64(&cfg.TrackIndexWeight, "TrackIndexWeight").
			SetFloat64(&cfg.TrackLengthWeight, "TrackLengthWeight").
			SetFloat64(&cfg.TrackArtistWeight, "TrackArtistWeight").
			SetFloat64(&cfg.TrackIdWeight, "TrackIdWeight").
			SetBool(&cfg.DiscoverSeriesAlbums, "DiscoverSeriesAlbums")

		if err := builder.Err(); err != nil {
			errs = append(errs, err)
		}

		configs = append(configs, cfg)
	}

	return configs, errors.Join(errs...)
}

func parseMediaListsConfigs(
	c *gin.Context,
	mediaType, index string,
) []config.MediaListsConfig {
	prefix := fmt.Sprintf("media_%s_%s_lists", mediaType, index)

	var configs []config.MediaListsConfig

	subIndexes := formRowIndexes(c.Request.PostForm, logger.JoinStrings(prefix, "_"), "_Name")
	for subIndexeIndex := range subIndexes {
		subIndex := subIndexes[subIndexeIndex]
		builder := NewConfigBuilder(c, logger.JoinStrings(prefix, "_", subIndex), "")

		var cfg config.MediaListsConfig

		builder.SetStringRequired(&cfg.Name, "Name")

		// Sub-rows without a name are dropped as before: the default config
		// ships an unnamed placeholder list row.
		if cfg.Name == "" {
			continue
		}

		builder.SetString(&cfg.DisplayName, "DisplayName").
			SetString(&cfg.TemplateList, "TemplateList").
			SetString(&cfg.TemplateQuality, "TemplateQuality").
			SetString(&cfg.TemplateScheduler, "TemplateScheduler").
			SetStringArrayFromForm(&cfg.IgnoreMapLists, "IgnoreMapLists").
			SetStringArrayFromForm(&cfg.ReplaceMapLists, "ReplaceMapLists").
			SetBool(&cfg.Enabled, "Enabled").
			SetBool(&cfg.Addfound, "Addfound")

		configs = append(configs, cfg)
	}

	return configs
}

func parseMediaNotificationConfigs(
	c *gin.Context,
	mediaType, index string,
) []config.MediaNotificationConfig {
	prefix := fmt.Sprintf("media_%s_%s_notification", mediaType, index)

	var configs []config.MediaNotificationConfig

	subIndexes := formRowIndexes(
		c.Request.PostForm,
		logger.JoinStrings(prefix, "_"),
		"_MapNotification",
	)
	for subIndexeIndex := range subIndexes {
		subIndex := subIndexes[subIndexeIndex]
		builder := NewConfigBuilder(c, logger.JoinStrings(prefix, "_", subIndex), "")

		var cfg config.MediaNotificationConfig

		builder.SetStringRequired(&cfg.MapNotification, "MapNotification")

		if cfg.MapNotification == "" {
			continue
		}

		builder.SetString(&cfg.Event, "Event").
			SetString(&cfg.Title, "Title").
			SetString(&cfg.Message, "Message").
			SetString(&cfg.ReplacedPrefix, "ReplacedPrefix")

		configs = append(configs, cfg)
	}

	return configs
}

func parseMediaConfigs(c *gin.Context, mediaType string) ([]config.MediaTypeConfig, error) {
	var (
		configs []config.MediaTypeConfig
		errs    []error
	)

	indexes := formRowIndexes(
		c.Request.PostForm,
		logger.JoinStrings("media_main_", mediaType, "_"),
		"_Name",
	)
	for indexeIndex := range indexes {
		index := indexes[indexeIndex]

		cfg, err := parseMediaTypeConfig(c, mediaType, index)
		if err != nil {
			errs = append(errs, err)
		}

		if cfg.Name == "" {
			errs = append(errs, fmt.Errorf("%s entry %s: name must not be empty", mediaType, index))
			continue
		}

		if cfg.Data, err = parseMediaDataConfigs(c, mediaType, index); err != nil {
			errs = append(errs, err)
		}

		if cfg.DataImport, err = parseMediaDataImportConfigs(c, mediaType, index); err != nil {
			errs = append(errs, err)
		}

		cfg.Lists = parseMediaListsConfigs(c, mediaType, index)

		cfg.Notification = parseMediaNotificationConfigs(c, mediaType, index)

		configs = append(configs, cfg)
	}

	return configs, errors.Join(errs...)
}

func parseGeneralConfig(c *gin.Context) (config.GeneralConfig, error) {
	updatedConfig := config.GetToml().General

	builder := &ConfigBuilder{context: c, prefix: "general"}
	builder.
		// ServerSettings
		SetString(&updatedConfig.TimeFormat, "TimeFormat").
		SetString(&updatedConfig.TimeZone, "TimeZone").
		SetString(&updatedConfig.UserAgent, "UserAgent").
		SetString(&updatedConfig.WebPort, "WebPort").
		SetString(&updatedConfig.PublicURL, "PublicURL").
		SetString(&updatedConfig.WebAPIKey, "WebAPIKey").
		SetBool(&updatedConfig.WebPortalEnabled, "WebPortalEnabled").
		SetBool(&updatedConfig.RegistrationEnabled, "RegistrationEnabled").
		SetBool(&updatedConfig.PasswordResetDisabled, "PasswordResetDisabled").
		SetBool(&updatedConfig.SuggestionsEnabled, "SuggestionsEnabled").
		SetBool(&updatedConfig.MusicAnalysis, "MusicAnalysis").
		SetInt(&updatedConfig.MusicAnalysisWorkers, "MusicAnalysisWorkers").
		SetInt(&updatedConfig.PasswordMinLength, "PasswordMinLength").
		SetInt(&updatedConfig.PasswordCharClasses, "PasswordCharClasses").
		SetString(&updatedConfig.RequireTwoFactor, "RequireTwoFactor").
		SetBool(&updatedConfig.EnableFileWatcher, "EnableFileWatcher").
		SetBool(&updatedConfig.ConfigSkipComments, "ConfigSkipComments").
		SetBool(&updatedConfig.ConfigSkipEmpty, "ConfigSkipEmpty").
		// LoggingSettings
		SetString(&updatedConfig.LogLevel, "LogLevel").
		SetString(&updatedConfig.DBLogLevel, "DBLogLevel").
		SetInt(&updatedConfig.LogFileSize, "LogFileSize").
		SetUint8(&updatedConfig.LogFileCount, "LogFileCount").
		SetBool(&updatedConfig.LogCompress, "LogCompress").
		SetBool(&updatedConfig.LogToFileOnly, "LogToFileOnly").
		SetBool(&updatedConfig.LogColorize, "LogColorize").
		// JobSettings
		SetInt(&updatedConfig.WorkerMetadata, "WorkerMetadata").
		SetInt(&updatedConfig.WorkerFiles, "WorkerFiles").
		SetInt(&updatedConfig.WorkerParse, "WorkerParse").
		SetInt(&updatedConfig.WorkerSearch, "WorkerSearch").
		SetInt(&updatedConfig.WorkerRSS, "WorkerRSS").
		SetInt(&updatedConfig.WorkerIndexer, "WorkerIndexer").
		SetBool(&updatedConfig.SchedulerDisabled, "SchedulerDisabled").
		SetBool(&updatedConfig.UseCronInsteadOfInterval, "UseCronInsteadOfInterval").
		SetInt(&updatedConfig.FailedIndexerBlockTime, "FailedIndexerBlockTime").
		// CacheSettings
		SetBool(&updatedConfig.UseMediaCache, "UseMediaCache").
		SetBool(&updatedConfig.UseFileCache, "UseFileCache").
		SetBool(&updatedConfig.UseHistoryCache, "UseHistoryCache").
		SetInt(&updatedConfig.CacheDuration, "CacheDuration").
		SetBool(&updatedConfig.CacheAutoExtend, "CacheAutoExtend").
		SetBool(&updatedConfig.UseIndexedCache, "UseIndexedCache").
		SetInt(&updatedConfig.SearcherSize, "SearcherSize").
		// DatabaseSettings
		SetString(&updatedConfig.DatabaseType, "DatabaseType").
		SetString(&updatedConfig.DatabaseDSN, "DatabaseDSN").
		SetString(&updatedConfig.ImdbDatabaseDSN, "ImdbDatabaseDSN").
		SetInt(&updatedConfig.MaxDatabaseBackups, "MaxDatabaseBackups").
		SetBool(&updatedConfig.DatabaseBackupStopTasks, "DatabaseBackupStopTasks").
		// MetadataSources
		SetString(&updatedConfig.CertificationCountry, "CertificationCountry").
		SetBool(&updatedConfig.AgeLimitShowUnrated, "AgeLimitShowUnrated").
		SetBool(&updatedConfig.MovieMetaSourceImdb, "MovieMetaSourceImdb").
		SetBool(&updatedConfig.MovieMetaSourceTmdb, "MovieMetaSourceTmdb").
		SetBool(&updatedConfig.MovieMetaSourceOmdb, "MovieMetaSourceOmdb").
		SetBool(&updatedConfig.MovieMetaSourceTrakt, "MovieMetaSourceTrakt").
		SetBool(&updatedConfig.MovieMetaSourcePlex, "MovieMetaSourcePlex").
		SetBool(&updatedConfig.MovieMetaSourceJellyfin, "MovieMetaSourceJellyfin").
		SetBool(&updatedConfig.MovieAlternateTitleMetaSourceImdb, "MovieAlternateTitleMetaSourceImdb").
		SetBool(&updatedConfig.MovieAlternateTitleMetaSourceTmdb, "MovieAlternateTitleMetaSourceTmdb").
		SetBool(&updatedConfig.MovieAlternateTitleMetaSourceTrakt, "MovieAlternateTitleMetaSourceTrakt").
		SetBool(&updatedConfig.SerieAlternateTitleMetaSourceImdb, "SerieAlternateTitleMetaSourceImdb").
		SetBool(&updatedConfig.SerieAlternateTitleMetaSourceTrakt, "SerieAlternateTitleMetaSourceTrakt").
		SetStringArrayFromForm(&updatedConfig.MovieMetaSourcePriority, "MovieMetaSourcePriority").
		SetStringArrayFromForm(&updatedConfig.MovieRSSMetaSourcePriority, "MovieRSSMetaSourcePriority").
		SetStringArrayFromForm(&updatedConfig.MovieParseMetaSourcePriority, "MovieParseMetaSourcePriority").
		SetBool(&updatedConfig.SerieMetaSourceTmdb, "SerieMetaSourceTmdb").
		SetBool(&updatedConfig.SerieMetaSourceTrakt, "SerieMetaSourceTrakt").
		SetBool(&updatedConfig.SerieMetaSourcePlex, "SerieMetaSourcePlex").
		SetBool(&updatedConfig.SerieMetaSourceJellyfin, "SerieMetaSourceJellyfin").
		SetStringArrayFromForm(&updatedConfig.SerieMetaSourcePriority, "SerieMetaSourcePriority").
		SetStringArrayFromForm(&updatedConfig.MusicMetaSourcePriority, "MusicMetaSourcePriority").
		SetStringFloatMap(&updatedConfig.MusicMetaSourcePenalties, "MusicMetaSourcePenalties").
		SetStringArrayFromForm(&updatedConfig.AudiobookMetaSourcePriority, "AudiobookMetaSourcePriority").

		// ProviderKeys
		SetString(&updatedConfig.OmdbAPIKey, "OmdbAPIKey").
		SetString(&updatedConfig.ThePornDBAPIKey, "ThePornDBAPIKey").
		SetString(&updatedConfig.TheMovieDBApiKey, "TheMovieDBApiKey").
		SetString(&updatedConfig.SpotifyClientID, "SpotifyClientID").
		SetString(&updatedConfig.SpotifyClientSecret, "SpotifyClientSecret").
		SetString(&updatedConfig.TraktClientID, "TraktClientID").
		SetString(&updatedConfig.TraktClientSecret, "TraktClientSecret").
		SetString(&updatedConfig.TraktRedirectUrl, "TraktRedirectUrl").
		SetString(&updatedConfig.GoodreadsAPIKey, "GoodreadsAPIKey").
		SetString(&updatedConfig.DiscogsToken, "DiscogsToken").
		SetString(&updatedConfig.AcoustIDAPIKey, "AcoustIDAPIKey").
		SetString(&updatedConfig.LastFMAPIKey, "LastFMAPIKey").
		SetString(&updatedConfig.TheAudioDBAPIKey, "TheAudioDBAPIKey").
		SetString(&updatedConfig.OpenSubtitlesAPIKey, "OpenSubtitlesAPIKey").
		SetString(&updatedConfig.OpenSubtitlesUser, "OpenSubtitlesUser").
		SetString(&updatedConfig.OpenSubtitlesPassword, "OpenSubtitlesPassword").
		// ProviderLimits
		SetUint8(&updatedConfig.TraktLimiterSeconds, "TraktLimiterSeconds").
		SetInt(&updatedConfig.TraktLimiterCalls, "TraktLimiterCalls").
		SetUint8(&updatedConfig.TvdbLimiterSeconds, "TvdbLimiterSeconds").
		SetInt(&updatedConfig.TvdbLimiterCalls, "TvdbLimiterCalls").
		SetUint8(&updatedConfig.TmdbLimiterSeconds, "TmdbLimiterSeconds").
		SetInt(&updatedConfig.TmdbLimiterCalls, "TmdbLimiterCalls").
		SetUint8(&updatedConfig.OmdbLimiterSeconds, "OmdbLimiterSeconds").
		SetInt(&updatedConfig.OmdbLimiterCalls, "OmdbLimiterCalls").
		SetUint8(&updatedConfig.TvmazeLimiterSeconds, "TvmazeLimiterSeconds").
		SetInt(&updatedConfig.TvmazeLimiterCalls, "TvmazeLimiterCalls").
		SetBool(&updatedConfig.TheMovieDBDisableTLSVerify, "TheMovieDBDisableTLSVerify").
		SetBool(&updatedConfig.TraktDisableTLSVerify, "TraktDisableTLSVerify").
		SetBool(&updatedConfig.OmdbDisableTLSVerify, "OmdbDisableTLSVerify").
		SetBool(&updatedConfig.TvdbDisableTLSVerify, "TvdbDisableTLSVerify").
		SetBool(&updatedConfig.TvmazeDisableTLSVerify, "TvmazeDisableTLSVerify").
		SetUint16(&updatedConfig.OmdbTimeoutSeconds, "OmdbTimeoutSeconds").
		SetUint16(&updatedConfig.TmdbTimeoutSeconds, "TmdbTimeoutSeconds").
		SetUint16(&updatedConfig.TvdbTimeoutSeconds, "TvdbTimeoutSeconds").
		SetUint16(&updatedConfig.TraktTimeoutSeconds, "TraktTimeoutSeconds").
		SetUint16(&updatedConfig.TvmazeTimeoutSeconds, "TvmazeTimeoutSeconds").
		SetUint8(&updatedConfig.PlexLimiterSeconds, "PlexLimiterSeconds").
		SetInt(&updatedConfig.PlexLimiterCalls, "PlexLimiterCalls").
		SetUint16(&updatedConfig.PlexTimeoutSeconds, "PlexTimeoutSeconds").
		SetBool(&updatedConfig.PlexDisableTLSVerify, "PlexDisableTLSVerify").
		SetUint8(&updatedConfig.JellyfinLimiterSeconds, "JellyfinLimiterSeconds").
		SetInt(&updatedConfig.JellyfinLimiterCalls, "JellyfinLimiterCalls").
		SetUint16(&updatedConfig.JellyfinTimeoutSeconds, "JellyfinTimeoutSeconds").
		SetBool(&updatedConfig.JellyfinDisableTLSVerify, "JellyfinDisableTLSVerify").
		SetUint8(&updatedConfig.OpenLibraryLimiterSeconds, "OpenLibraryLimiterSeconds").
		SetInt(&updatedConfig.OpenLibraryLimiterCalls, "OpenLibraryLimiterCalls").
		SetUint8(&updatedConfig.GoodreadsLimiterSeconds, "GoodreadsLimiterSeconds").
		SetInt(&updatedConfig.GoodreadsLimiterCalls, "GoodreadsLimiterCalls").
		SetUint8(&updatedConfig.AudibleLimiterSeconds, "AudibleLimiterSeconds").
		SetInt(&updatedConfig.AudibleLimiterCalls, "AudibleLimiterCalls").
		SetUint8(&updatedConfig.AudnexLimiterSeconds, "AudnexLimiterSeconds").
		SetInt(&updatedConfig.AudnexLimiterCalls, "AudnexLimiterCalls").
		SetUint8(&updatedConfig.MusicBrainzLimiterSeconds, "MusicBrainzLimiterSeconds").
		SetInt(&updatedConfig.MusicBrainzLimiterCalls, "MusicBrainzLimiterCalls").
		SetUint8(&updatedConfig.DiscogsLimiterSeconds, "DiscogsLimiterSeconds").
		SetInt(&updatedConfig.DiscogsLimiterCalls, "DiscogsLimiterCalls").
		SetUint8(&updatedConfig.AcoustIDLimiterSeconds, "AcoustIDLimiterSeconds").
		SetInt(&updatedConfig.AcoustIDLimiterCalls, "AcoustIDLimiterCalls").
		SetUint8(&updatedConfig.LastFMLimiterSeconds, "LastFMLimiterSeconds").
		SetInt(&updatedConfig.LastFMLimiterCalls, "LastFMLimiterCalls").
		SetUint8(&updatedConfig.ITunesLimiterSeconds, "ITunesLimiterSeconds").
		SetInt(&updatedConfig.ITunesLimiterCalls, "ITunesLimiterCalls").
		SetUint8(&updatedConfig.TheAudioDBLimiterSeconds, "TheAudioDBLimiterSeconds").
		SetInt(&updatedConfig.TheAudioDBLimiterCalls, "TheAudioDBLimiterCalls").
		SetUint8(&updatedConfig.DeezerLimiterSeconds, "DeezerLimiterSeconds").
		SetInt(&updatedConfig.DeezerLimiterCalls, "DeezerLimiterCalls").
		// MediaServers
		SetString(&updatedConfig.PlexServerURL, "PlexServerURL").
		SetString(&updatedConfig.PlexToken, "PlexToken").
		SetString(&updatedConfig.JellyfinServerURL, "JellyfinServerURL").
		SetString(&updatedConfig.JellyfinToken, "JellyfinToken").
		SetString(&updatedConfig.EmbyServerURL, "EmbyServerURL").
		SetString(&updatedConfig.EmbyToken, "EmbyToken").
		SetBool(&updatedConfig.RefreshMediaServers, "RefreshMediaServers").
		SetStringArrayFromForm(&updatedConfig.MediaServerPathMap, "MediaServerPathMap").
		SetStringArrayFromForm(&updatedConfig.PlexPathMap, "PlexPathMap").
		SetStringArrayFromForm(&updatedConfig.JellyfinPathMap, "JellyfinPathMap").
		SetStringArrayFromForm(&updatedConfig.EmbyPathMap, "EmbyPathMap").
		// LibrarySettings
		SetString(&updatedConfig.CoverCacheDir, "CoverCacheDir").
		SetKeepDays(&updatedConfig.CacheKeepDays, "CacheKeepDays").
		SetStringArrayFromForm(&updatedConfig.PlayerVideoProfiles, "PlayerVideoProfiles").
		SetIntArray(&updatedConfig.PlayerAudioBitrates, "PlayerAudioBitrates").
		SetInt(&updatedConfig.PlayerMaxTranscodes, "PlayerMaxTranscodes").
		SetInt(&updatedConfig.PlayerMaxBandwidth, "PlayerMaxBandwidth").
		SetInt(&updatedConfig.PlayerSpeedTestMinutes, "PlayerSpeedTestMinutes").
		SetString(&updatedConfig.PlayerHWAccel, "PlayerHWAccel").
		SetString(&updatedConfig.PlayerHWDevice, "PlayerHWDevice").
		SetString(&updatedConfig.PlayerX264Preset, "PlayerX264Preset").
		SetInt(&updatedConfig.PlayerCRF, "PlayerCRF").
		SetInt(&updatedConfig.PlayerThreads, "PlayerThreads").
		SetInt(&updatedConfig.PlayerThrottleSeconds, "PlayerThrottleSeconds").
		SetString(&updatedConfig.PlayerTranscodeDir, "PlayerTranscodeDir").
		SetBool(&updatedConfig.PlayerToneMap, "PlayerToneMap").
		SetString(&updatedConfig.PlayerToneMapAlgorithm, "PlayerToneMapAlgorithm").
		SetBool(&updatedConfig.PlayerNoVideoTranscode, "PlayerNoVideoTranscode").
		SetString(&updatedConfig.PlayerDeinterlace, "PlayerDeinterlace").
		SetBool(&updatedConfig.PlayerDeinterlaceDouble, "PlayerDeinterlaceDouble").
		SetFloat64(&updatedConfig.PlayerDownmixBoost, "PlayerDownmixBoost").
		SetBool(&updatedConfig.PlayerUpscaleSharpen, "PlayerUpscaleSharpen").
		SetString(&updatedConfig.CastURL, "CastURL").
		SetString(&updatedConfig.KaraokeSeparationURL, "KaraokeSeparationURL").
		// AppsSettings
		SetBool(&updatedConfig.ServeWebDAV, "ServeWebDAV").
		SetBool(&updatedConfig.ServeJellyfin, "ServeJellyfin").
		SetBool(&updatedConfig.ServeAudiobookshelf, "ServeAudiobookshelf").
		SetBool(&updatedConfig.ServeSubsonic, "ServeSubsonic").
		SetBool(&updatedConfig.ServeOPDS, "ServeOPDS").
		SetBool(&updatedConfig.ServeDLNA, "ServeDLNA").
		SetString(&updatedConfig.DLNAUser, "DLNAUser").
		SetString(&updatedConfig.DLNAURL, "DLNAURL").
		SetString(&updatedConfig.ServerName, "ServerName").
		// WatchedSyncSettings
		SetString(&updatedConfig.WatchedSyncUser, "WatchedSyncUser").
		SetBool(&updatedConfig.WatchedSyncPlex, "WatchedSyncPlex").
		SetString(&updatedConfig.WatchedSyncJellyfinUser, "WatchedSyncJellyfinUser").
		SetString(&updatedConfig.WatchedSyncPlexDirection, "WatchedSyncPlexDirection").
		SetString(&updatedConfig.WatchedSyncJellyfinDirection, "WatchedSyncJellyfinDirection").
		SetString(&updatedConfig.WatchedSyncEmbyUser, "WatchedSyncEmbyUser").
		SetString(&updatedConfig.WatchedSyncEmbyDirection, "WatchedSyncEmbyDirection").
		SetString(&updatedConfig.WatchedSyncTraktDirection, "WatchedSyncTraktDirection").
		SetBool(&updatedConfig.WatchedAcrossGroups, "WatchedAcrossGroups").
		// UserNotifications
		SetString(&updatedConfig.UserMailNotification, "UserMailNotification").
		SetString(&updatedConfig.UserPushNotification, "UserPushNotification").
		SetStringArrayFromForm(&updatedConfig.AdminContactNotifications, "AdminContactNotifications").
		SetString(&updatedConfig.UploadDir, "UploadDir").
		SetStringArrayFromForm(&updatedConfig.AdminUploadNotifications, "AdminUploadNotifications").

		// ExternalTools
		SetString(&updatedConfig.FfprobePath, "FfprobePath").
		SetString(&updatedConfig.MediainfoPath, "MediainfoPath").
		SetString(&updatedConfig.MetaflacPath, "MetaflacPath").
		SetBool(&updatedConfig.UseMediainfo, "UseMediainfo").
		SetBool(&updatedConfig.UseMediaFallback, "UseMediaFallback").
		SetString(&updatedConfig.UnrarPath, "UnrarPath").
		SetString(&updatedConfig.SevenZipPath, "SevenZipPath").
		SetString(&updatedConfig.RclonePath, "RclonePath").
		SetString(&updatedConfig.RcloneConfig, "RcloneConfig").
		SetString(&updatedConfig.YtdlpPath, "YtdlpPath").
		SetString(&updatedConfig.WhisperURL, "WhisperURL").
		SetString(&updatedConfig.HeadlessChromeURL, "HeadlessChromeURL").
		SetString(&updatedConfig.AIImageURL, "AIImageURL").
		SetString(&updatedConfig.AIImageKey, "AIImageKey").
		SetString(&updatedConfig.AIImageModel, "AIImageModel").
		SetString(&updatedConfig.UnzipPath, "UnzipPath").
		SetString(&updatedConfig.TarPath, "TarPath").
		SetString(&updatedConfig.FpcalcPath, "FpcalcPath").
		// FileHandling
		SetInt(&updatedConfig.MoveBufferSizeKB, "MoveBufferSizeKB").
		SetBool(&updatedConfig.DisableParserStringMatch, "DisableParserStringMatch").
		SetUint16(&updatedConfig.MinFreeSpaceGB, "MinFreeSpaceGB").
		SetInt(&updatedConfig.StorageLowSpacePercent, "StorageLowSpacePercent").
		SetInt(&updatedConfig.StorageCriticalSpacePercent, "StorageCriticalSpacePercent").
		SetBool(&updatedConfig.UseFileBufferCopy, "UseFileBufferCopy").
		// PhotoSettings
		SetInt(&updatedConfig.PhotoDiaryGapDays, "PhotoDiaryGapDays").
		SetString(&updatedConfig.PhotoPlaceLookup, "PhotoPlaceLookup").
		SetString(&updatedConfig.PhotoMapTiles, "PhotoMapTiles").
		SetBool(&updatedConfig.PhotoPublic, "PhotoPublic").
		SetString(&updatedConfig.PhotoAIURL, "PhotoAIURL").
		// GameSettings
		SetString(&updatedConfig.IGDBClientID, "IGDBClientID").
		SetString(&updatedConfig.IGDBClientSecret, "IGDBClientSecret").
		SetString(&updatedConfig.ScreenScraperDevID, "ScreenScraperDevID").
		SetString(&updatedConfig.ScreenScraperDevPassword, "ScreenScraperDevPassword").
		SetString(&updatedConfig.ScreenScraperUser, "ScreenScraperUser").
		SetString(&updatedConfig.ScreenScraperPassword, "ScreenScraperPassword").
		SetInt(&updatedConfig.GameCoverLookups, "GameCoverLookups").
		SetString(&updatedConfig.TheGamesDBKey, "TheGamesDBKey").
		// ComicSettings
		SetString(&updatedConfig.ComicVineKey, "ComicVineKey").
		// BrandingSettings
		SetString(&updatedConfig.BrandName, "BrandName").
		SetString(&updatedConfig.BrandSubtitle, "BrandSubtitle").
		SetString(&updatedConfig.BrandIcon, "BrandIcon").
		SetString(&updatedConfig.BrandCSS, "BrandCSS").
		SetString(&updatedConfig.HelpWikiURL, "HelpWikiURL")

	return updatedConfig, builder.Err()
}

// parseConfigFromForm is a generic helper to parse form data into config structs.
// Rows are identified by the numeric index in "<prefix>_<index>_Name" keys and
// returned in index order, which is the order they appear in the form.
func parseConfigFromForm[T any](
	c *gin.Context,
	prefix string,
	createConfig func(string, *gin.Context) (T, error),
) ([]T, error) {
	if err := c.Request.ParseForm(); err != nil {
		return nil, fmt.Errorf("failed to parse form data: %w", err)
	}

	indexes := formRowIndexes(c.Request.PostForm, logger.JoinStrings(prefix, "_"), "_Name")
	configs := make([]T, 0, len(indexes))

	var errs []error

	for indexeIndex := range indexes {
		i := indexes[indexeIndex]
		if strings.TrimSpace(c.PostForm(fmt.Sprintf("%s_%s_Name", prefix, i))) == "" {
			errs = append(errs, fmt.Errorf("%s entry %s: name must not be empty", prefix, i))
			continue
		}

		cfg, err := createConfig(i, c)
		if err != nil {
			errs = append(errs, err)
			continue
		}

		configs = append(configs, cfg)
	}

	return configs, errors.Join(errs...)
}
