package api

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// validateListIntersection validates that values don't intersect with forbidden lists.
func validateListIntersection(values []string, forbidden []string, fieldName string) error {
	for valueIndex := range values {
		value := values[valueIndex]
		for forbiddenIndex := range forbidden {
			forbiddenValue := forbidden[forbiddenIndex]
			if strings.EqualFold(value, forbiddenValue) {
				return fmt.Errorf("%s contains forbidden value: %s", fieldName, value)
			}
		}
	}

	return nil
}

// validateRequiredField validates that a field is not empty.
func validateRequiredField(value, fieldName string) error {
	if strings.TrimSpace(value) == "" {
		return fmt.Errorf("%s cannot be empty", fieldName)
	}

	return nil
}

// validateOptionalURL validates a URL if it's provided.
func validateOptionalURL(value, fieldName string) error {
	if value == "" {
		return nil // Optional field
	}

	if !strings.HasPrefix(value, "http://") && !strings.HasPrefix(value, "https://") {
		return fmt.Errorf("%s must be a valid URL starting with http:// or https://", fieldName)
	}

	return nil
}

// Common validation patterns.
func validatePortNumber(port int, fieldName string) error {
	return validateRange(port, 0, 65535, fieldName)
}

// Enhanced validation with better error context.
func validateWithContext(configType, configName string, validator func() error) error {
	if err := validator(); err != nil {
		return fmt.Errorf("%s config '%s': %w", configType, configName, err)
	}

	return nil
}

// ValidateAll validates all configurations using the defined validators.
func (cv *ConfigValidator[T]) ValidateAll(configs []T) error {
	result := processBatchOperation(configs, func(config T) error {
		name := cv.GetName(config)

		return validateWithContext(cv.ConfigType, name, func() error {
			for validatorIndex := range cv.Validators {
				if err := cv.Validators[validatorIndex](config); err != nil {
					return err
				}
			}

			return nil
		})
	})

	if result.Failed > 0 {
		if len(result.Errors) == 1 {
			return result.Errors[0]
		}

		// Combine multiple errors into a single comprehensive error message
		sb, ok := stringBuilderPool.Get().(*strings.Builder)
		if !ok {
			sb = &strings.Builder{}
		}

		defer stringBuilderPool.Put(sb)

		sb.Reset()

		fmt.Fprintf(
			sb,
			"Multiple validation errors (%d failed, %d successful):\n",
			result.Failed,
			result.Successful,
		)

		for errorIndex := range result.Errors {
			fmt.Fprintf(sb, "  %d. %s\n", errorIndex+1, result.Errors[errorIndex].Error())
		}

		return fmt.Errorf("%s", sb.String())
	}

	return nil
}

func validateInStringList[T any](
	fieldName string,
	validValues []string,
	getValue func(T) string,
) func(T) error {
	return func(config T) error {
		value := getValue(config)
		if value == "" {
			return nil // Allow empty values
		}

		if slices.Contains(validValues, value) {
			return nil
		}

		return fmt.Errorf("invalid %s: %s, must be one of: %v", fieldName, value, validValues)
	}
}

func validatePortRange[T any](fieldName string, getValue func(T) int) func(T) error {
	return func(config T) error {
		port := getValue(config)
		return validatePortNumber(port, fieldName)
	}
}

func validateNonNegativeInt[T any](fieldName string, getValue func(T) int) func(T) error {
	return func(config T) error {
		value := getValue(config)
		if value < 0 {
			return fmt.Errorf("%s must not be negative", fieldName)
		}

		return nil
	}
}

func validateNonNegativeFloat[T any](fieldName string, getValue func(T) float32) func(T) error {
	return func(config T) error {
		value := getValue(config)
		if value < 0 {
			return fmt.Errorf("%s must not be negative", fieldName)
		}

		return nil
	}
}

// Batch validation helper.
func validateBatch[T any](validator *ConfigValidator[T], configs []T) error {
	return validator.ValidateAll(configs)
}

// validateURL creates a URL validator using validateOptionalURL.
func validateURL[T any](fieldName string, getValue func(T) string) func(T) error {
	return func(config T) error {
		url := getValue(config)
		return validateOptionalURL(url, fieldName)
	}
}

// validateNoForbiddenValues creates a validator using validateListIntersection.
func validateNoForbiddenValues[T any](
	fieldName string,
	forbidden []string,
	getValue func(T) []string,
) func(T) error {
	return func(config T) error {
		values := getValue(config)
		return validateListIntersection(values, forbidden, fieldName)
	}
}

// validateRange checks if a numeric value is within a valid range.
func validateRange(value int, lo int, hi int, fieldName string) error {
	if value < lo || value > hi {
		return fmt.Errorf("invalid %s: %d (must be between %d and %d)", fieldName, value, lo, hi)
	}

	return nil
}

// Validation function.
func validateGeneralConfig(cfg *config.GeneralConfig) error {
	// Add your validation logic here
	// Empty is the default (rfc3339, logger.InitLogger); the app's own
	// default config writes it so.
	validTimeFormats := []string{"rfc3339", "iso8601", "rfc1123", "rfc822", "rfc850"}
	if cfg.TimeFormat != "" && !slices.Contains(validTimeFormats, cfg.TimeFormat) {
		return errors.New("invalid time format")
	}

	// Mirrors the levels logger.InitLogger understands (case-insensitive).
	if !strings.EqualFold(cfg.LogLevel, "info") &&
		!strings.EqualFold(cfg.LogLevel, "debug") &&
		!strings.EqualFold(cfg.LogLevel, "warning") {
		return errors.New("log level must be 'info', 'debug' or 'warning'")
	}

	// 0 is the default (10 MB, logger.InitLogger).
	if cfg.LogFileSize < 0 {
		return errors.New("log file size must not be negative")
	}

	if cfg.WebPort == "" {
		return errors.New("web port cannot be empty")
	}

	return validatePlayerConfig(cfg)
}

// validateImdbConfig validates IMDB configuration.
func validateImdbConfig(cfg *config.ImdbConfig) error {
	if cfg.ImdbIDSize <= 0 {
		return errors.New("IMDB ID size must be greater than 0")
	}

	// init_imdb matches the types exactly, so a wrongly cased type never matches.
	indexedTypes := cfg.Indexedtypes
	for indexedTypeIndex := range indexedTypes {
		indexedType := indexedTypes[indexedTypeIndex]
		if slices.ContainsFunc(
			imdbTitleTypes,
			func(t choiceOption) bool { return t.Value == indexedType },
		) {
			continue
		}

		items := imdbTitleTypes
		for itemIndex := range items {
			t := items[itemIndex]
			if strings.EqualFold(t.Value, indexedType) {
				return fmt.Errorf(
					"invalid indexed type %q: IMDb's type is %q (case matters)",
					indexedType,
					t.Value,
				)
			}
		}

		return fmt.Errorf("invalid indexed type: %s", indexedType)
	}

	return nil
}

// ValidateListsConfigWithExampleValidator validates list configs using the example validator with forbidden values.
func ValidateListsConfigWithExampleValidator(configs []config.ListsConfig) error {
	exampleValidator := createExampleValidatorWithForbiddenValues()
	return exampleValidator.ValidateAll(configs)
}

// validateDownloaderConfig validates downloader configuration using generic validator.
func validateDownloaderConfig(configs []config.DownloaderConfig) error {
	return validateBatch(downloaderValidator, configs)
}

// validateListsConfig validates lists configuration using generic validator.
func validateListsConfig(configs []config.ListsConfig) error {
	return validateBatch(listsValidator, configs)
}

// validateIndexersConfig validates indexers configuration using generic validator.
func validateIndexersConfig(configs []config.IndexersConfig) error {
	return validateBatch(indexerValidator, configs)
}

// validatePathsConfig validates paths configuration using generic validator.
func validatePathsConfig(configs []config.PathsConfig) error {
	return validateBatch(pathsValidator, configs)
}

// validateNotificationConfig validates notification configuration using generic validator.
func validateNotificationConfig(configs []config.NotificationConfig) error {
	return validateBatch(notificationValidator, configs)
}

// validateRegexConfig validates regex configuration using generic validator.
func validateRegexConfig(configs []config.RegexConfig) error {
	return validateBatch(regexValidator, configs)
}

// validateQualityConfig validates quality configuration.
func validateQualityConfig(configs []config.QualityConfig) error {
	for configIndex := range configs {
		cfg := configs[configIndex]
		if cfg.Name == "" {
			return errors.New("quality name cannot be empty")
		}

		if cfg.UseForPriorityMinDifference < 0 {
			return errors.New("priority minimum difference cannot be negative")
		}
	}

	return nil
}

// validateSchedulerConfig validates scheduler configuration.
func validateSchedulerConfig(configs []config.SchedulerConfig) error {
	return validateBatch(schedulerValidator, configs)
}

// ValidateConfig applies all validation rules to a config object.
func (v *ConfigValidationSet) ValidateConfig(cfg any) error {
	// Use reflection to get field values and apply validators
	// This is a simplified implementation - in a real scenario you'd use reflection
	rules := v.Rules
	for ruleIndex := range rules {
		rule := rules[ruleIndex]
		if err := rule.Validator(cfg); err != nil {
			return err
		}
	}

	return nil
}

// Common validator factory functions.
func requireNonEmptyString[T any](fieldName string, getValue func(T) string) func(T) error {
	return func(config T) error {
		value := getValue(config)
		return validateRequiredField(value, fieldName)
	}
}

// Example of how validateNoForbiddenValues would be used if we had array fields.
func createExampleValidatorWithForbiddenValues() *ConfigValidator[config.ListsConfig] {
	return &ConfigValidator[config.ListsConfig]{
		ConfigType: "lists",
		GetName:    func(c config.ListsConfig) string { return c.Name },
		Validators: []func(config.ListsConfig) error{
			requireNonEmptyString("name", func(c config.ListsConfig) string { return c.Name }),
			// Example: if ListsConfig had a Categories []string field, we could validate it
			// validateNoForbiddenValues("categories", []string{"adult", "illegal"}, func(c config.ListsConfig) []string { return c.Categories }),
		},
	}
}

// The player's transcoder choices (empty: the default).
var (
	playerX264Presets = []string{
		"ultrafast",
		"superfast",
		"veryfast",
		"faster",
		"fast",
		"medium",
		"slow",
	}
	playerToneMapAlgorithms = []string{"hable", "mobius", "reinhard", "clip"}
	playerDeinterlacers     = []string{"yadif", "bwdif", "off"}
	// syncDirections of the watched sync; Plex and Jellyfin have no "off"
	// (watched_sync_plex, watched_sync_jellyfin_user switch them).
	syncDirections = []string{"off", "both", "import", "export"}
)

// validatePlayerConfig checks the Library player's transcoder settings.
func validatePlayerConfig(g *config.GeneralConfig) error {
	oneOf := func(name, v string, list []string) error {
		if v != "" && !slices.Contains(list, v) {
			return fmt.Errorf("%s must be one of %s", name, logger.JoinStringsSep(list, ", "))
		}

		return nil
	}

	switch {
	case g.PlayerCRF < 0 || g.PlayerCRF > 51:
		return errors.New("player_crf must be between 0 and 51")
	case g.PlayerThreads < 0:
		return errors.New("player_threads must not be negative")
	case g.PlayerThrottleSeconds < 0:
		return errors.New("player_throttle_seconds must not be negative")
	case g.PlayerDownmixBoost < 0 || g.PlayerDownmixBoost > 10:
		return errors.New("player_downmix_boost must be between 0 and 10")
	case g.GameCoverLookups < 0:
		return errors.New("game_cover_lookups_per_day must not be negative")
	case g.StorageLowSpacePercent < 0 || g.StorageLowSpacePercent > 99:
		return errors.New("storage_low_space_percent must be between 0 and 99")
	case g.StorageCriticalSpacePercent < 0 || g.StorageCriticalSpacePercent > 99:
		return errors.New("storage_critical_space_percent must be between 0 and 99")
	case g.StorageLowSpacePercent > 0 && g.StorageCriticalSpacePercent > g.StorageLowSpacePercent:
		return errors.New(
			"storage_critical_space_percent must not be above storage_low_space_percent",
		)

	case g.PhotoDiaryGapDays < 0:
		return errors.New("photo_diary_gap_days must not be negative")
	case g.PhotoPlaceLookup != "" && !slices.Contains(photoPlaceLookups, g.PhotoPlaceLookup):
		return errors.New("photo_place_lookup must be osm or off")
	case g.PhotoMapTiles != "" && (!validServiceURL(g.PhotoMapTiles) ||
		!strings.Contains(g.PhotoMapTiles, "{z}") || !strings.Contains(g.PhotoMapTiles, "{x}") || !strings.Contains(g.PhotoMapTiles, "{y}")):
		return errors.New("photo_map_tiles must be an http(s) address with {z}, {x} and {y}")
	case g.PhotoAIURL != "" && !validServiceURL(g.PhotoAIURL):
		return errors.New("photo_ai_url must be an http(s) address like http://192.168.1.10:3003")
	case g.AIImageURL != "" && !validServiceURL(g.AIImageURL):
		return errors.New("ai_image_url must be an http(s) address like https://api.openai.com/v1")
	case g.KaraokeSeparationURL != "" && !validServiceURL(g.KaraokeSeparationURL):
		return errors.New(
			"karaoke_separation_url must be an http(s) address like http://192.168.1.10:8000/separate",
		)

	case g.PublicURL != "" && !validServiceURL(g.PublicURL):
		return errors.New("public_url must be an http(s) address like https://media.example.org")

	case !validBrandIcon(g.BrandIcon):
		return errors.New(
			"brand_icon must be an http(s) URL or a picture file that exists on the server",
		)

	case g.CastURL != "" && !validCastURL(g.CastURL):
		return errors.New(
			"cast_url must be an address like https://media.example.org (scheme, host, optional port, no path)",
		)
	}

	return errors.Join(
		oneOf("player_x264_preset", g.PlayerX264Preset, playerX264Presets),
		oneOf("watched_sync_plex_direction", g.WatchedSyncPlexDirection, syncDirections[1:]),
		oneOf(
			"watched_sync_jellyfin_direction",
			g.WatchedSyncJellyfinDirection,
			syncDirections[1:],
		),
		oneOf("watched_sync_emby_direction", g.WatchedSyncEmbyDirection, syncDirections[1:]),
		oneOf("watched_sync_trakt_direction", g.WatchedSyncTraktDirection, syncDirections),
		oneOf("player_tonemap_algorithm", g.PlayerToneMapAlgorithm, playerToneMapAlgorithms),
		oneOf("player_deinterlace", g.PlayerDeinterlace, playerDeinterlacers),
	)
}

// validCastURL: http(s), a host, no path beyond "/".
func validCastURL(v string) bool {
	u, err := url.Parse(v)

	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" &&
		strings.Trim(u.Path, "/") == "" &&
		u.RawQuery == "" &&
		u.Fragment == ""
}

// photoPlaceLookups are the choices of photo_place_lookup.
var photoPlaceLookups = []string{"osm", "off"}

// validServiceURL: http(s) with a host; a path is fine.
func validServiceURL(v string) bool {
	u, err := url.Parse(v)

	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}
