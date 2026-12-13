package api

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// renderSchedulerForm renders one row; idx is the row index used in the form field names.
func renderSchedulerForm(idx int, configv *config.SchedulerConfig) gomponents.Node {
	group := "scheduler_" + strconv.Itoa(idx)
	comments := logger.GetFieldComments(configv)
	displayNames := logger.GetFieldDisplayNames(configv)

	collapseId := group + "_main_collapse"

	return html.Div(
		html.Class(ClassArrayItem),
		renderConfigEntryHeader(collapseId, "fas fa-clock", "Scheduler "+configv.Name, templateUsesBadge("scheduler", configv.Name)),
		html.Div(
			html.ID(collapseId),
			html.Class(ClassCollapse),
			html.Div(
				html.Class(ClassCardBody),
				renderTemplateUses("scheduler", configv.Name),
				// Organized scheduler sections
				renderSchedulerConfigSections(configv, group, comments, displayNames),
			),
		),
	)
}

// renderSchedulerConfigSections organizes scheduler fields into logical groups.
func renderSchedulerConfigSections(
	configv *config.SchedulerConfig,
	group string,
	comments map[string]string,
	displayNames map[string]string,
) gomponents.Node {
	return html.Div(
		html.Class("accordion"),
		html.ID(
			"schedulerConfigAccordion-"+strings.ReplaceAll(
				strings.ReplaceAll(configv.Name, " ", "-"),
				"_",
				"-",
			),
		),

		// Basic Settings
		renderConfigGroupWithParent(
			"Basic Settings",
			"basic-"+strings.ReplaceAll(strings.ReplaceAll(configv.Name, " ", "-"), "_", "-"),
			true,
			[]FormFieldDefinition{
				{Name: "", Type: "removebutton", Value: "", Options: nil},
				{Name: "Name", Type: "text", Value: configv.Name},
			},
			group,
			comments,
			displayNames,
			"schedulerConfigAccordion-"+strings.ReplaceAll(
				strings.ReplaceAll(configv.Name, " ", "-"),
				"_",
				"-",
			),
		),

		// Feed Intervals
		renderConfigGroupWithParent(
			"Feed Scheduling",
			"feeds-"+strings.ReplaceAll(strings.ReplaceAll(configv.Name, " ", "-"), "_", "-"),
			false,
			[]FormFieldDefinition{
				{Name: "IntervalFeeds", Type: "duration", Value: configv.IntervalFeeds},
				{Name: "CronFeeds", Type: "text", Value: configv.CronFeeds},
				{
					Name:  "IntervalFeedsRefreshSeries",
					Type:  "duration",
					Value: configv.IntervalFeedsRefreshSeries,
				},
				{
					Name:  "CronFeedsRefreshSeries",
					Type:  "text",
					Value: configv.CronFeedsRefreshSeries,
				},
				{
					Name:  "IntervalFeedsRefreshMovies",
					Type:  "duration",
					Value: configv.IntervalFeedsRefreshMovies,
				},
				{
					Name:  "CronFeedsRefreshMovies",
					Type:  "text",
					Value: configv.CronFeedsRefreshMovies,
				},
				{
					Name:  "IntervalFeedsRefreshSeriesFull",
					Type:  "duration",
					Value: configv.IntervalFeedsRefreshSeriesFull,
				},
				{
					Name:  "CronFeedsRefreshSeriesFull",
					Type:  "text",
					Value: configv.CronFeedsRefreshSeriesFull,
				},
				{
					Name:  "IntervalFeedsRefreshMoviesFull",
					Type:  "duration",
					Value: configv.IntervalFeedsRefreshMoviesFull,
				},
				{
					Name:  "CronFeedsRefreshMoviesFull",
					Type:  "text",
					Value: configv.CronFeedsRefreshMoviesFull,
				},
				{
					Name:  "IntervalFeedsRefreshBooks",
					Type:  "duration",
					Value: configv.IntervalFeedsRefreshBooks,
				},
				{
					Name:  "CronFeedsRefreshBooks",
					Type:  "text",
					Value: configv.CronFeedsRefreshBooks,
				},
				{
					Name:  "IntervalFeedsRefreshBooksFull",
					Type:  "duration",
					Value: configv.IntervalFeedsRefreshBooksFull,
				},
				{
					Name:  "CronFeedsRefreshBooksFull",
					Type:  "text",
					Value: configv.CronFeedsRefreshBooksFull,
				},
				{
					Name:  "IntervalFeedsRefreshAudiobooks",
					Type:  "duration",
					Value: configv.IntervalFeedsRefreshAudiobooks,
				},
				{
					Name:  "CronFeedsRefreshAudiobooks",
					Type:  "text",
					Value: configv.CronFeedsRefreshAudiobooks,
				},
				{
					Name:  "IntervalFeedsRefreshAudiobooksFull",
					Type:  "duration",
					Value: configv.IntervalFeedsRefreshAudiobooksFull,
				},
				{
					Name:  "CronFeedsRefreshAudiobooksFull",
					Type:  "text",
					Value: configv.CronFeedsRefreshAudiobooksFull,
				},
				{
					Name:  "IntervalFeedsRefreshMusic",
					Type:  "duration",
					Value: configv.IntervalFeedsRefreshMusic,
				},
				{
					Name:  "CronFeedsRefreshMusic",
					Type:  "text",
					Value: configv.CronFeedsRefreshMusic,
				},
				{
					Name:  "IntervalFeedsRefreshMusicFull",
					Type:  "duration",
					Value: configv.IntervalFeedsRefreshMusicFull,
				},
				{
					Name:  "CronFeedsRefreshMusicFull",
					Type:  "text",
					Value: configv.CronFeedsRefreshMusicFull,
				},
			},
			group,
			comments,
			displayNames,
			"schedulerConfigAccordion-"+strings.ReplaceAll(
				strings.ReplaceAll(configv.Name, " ", "-"),
				"_",
				"-",
			),
		),

		// Indexer Intervals
		renderConfigGroupWithParent(
			"Indexer Scheduling",
			"indexer-"+strings.ReplaceAll(strings.ReplaceAll(configv.Name, " ", "-"), "_", "-"),
			false,
			[]FormFieldDefinition{
				{
					Name:  "IntervalIndexerMissing",
					Type:  "duration",
					Value: configv.IntervalIndexerMissing,
				},
				{Name: "CronIndexerMissing", Type: "text", Value: configv.CronIndexerMissing},
				{
					Name:  "IntervalIndexerUpgrade",
					Type:  "duration",
					Value: configv.IntervalIndexerUpgrade,
				},
				{Name: "CronIndexerUpgrade", Type: "text", Value: configv.CronIndexerUpgrade},
				{
					Name:  "IntervalIndexerMissingFull",
					Type:  "duration",
					Value: configv.IntervalIndexerMissingFull,
				},
				{
					Name:  "CronIndexerMissingFull",
					Type:  "text",
					Value: configv.CronIndexerMissingFull,
				},
				{
					Name:  "IntervalIndexerUpgradeFull",
					Type:  "duration",
					Value: configv.IntervalIndexerUpgradeFull,
				},
				{
					Name:  "CronIndexerUpgradeFull",
					Type:  "text",
					Value: configv.CronIndexerUpgradeFull,
				},
				{Name: "IntervalIndexerRss", Type: "duration", Value: configv.IntervalIndexerRss},
				{Name: "CronIndexerRss", Type: "text", Value: configv.CronIndexerRss},
				{
					Name:  "IntervalIndexerRssSeasons",
					Type:  "duration",
					Value: configv.IntervalIndexerRssSeasons,
				},
				{Name: "CronIndexerRssSeasons", Type: "text", Value: configv.CronIndexerRssSeasons},
				{
					Name:  "IntervalIndexerRssSeasonsAll",
					Type:  "duration",
					Value: configv.IntervalIndexerRssSeasonsAll,
				},
				{
					Name:  "CronIndexerRssSeasonsAll",
					Type:  "text",
					Value: configv.CronIndexerRssSeasonsAll,
				},
				{
					Name:  "IntervalIndexerRssArtists",
					Type:  "duration",
					Value: configv.IntervalIndexerRssArtists,
				},
				{
					Name:  "CronIndexerRssArtists",
					Type:  "text",
					Value: configv.CronIndexerRssArtists,
				},
				{
					Name:  "IntervalIndexerRssArtistsUpgrade",
					Type:  "duration",
					Value: configv.IntervalIndexerRssArtistsUpgrade,
				},
				{
					Name:  "CronIndexerRssArtistsUpgrade",
					Type:  "text",
					Value: configv.CronIndexerRssArtistsUpgrade,
				},
				{
					Name:  "IntervalIndexerRssAuthors",
					Type:  "duration",
					Value: configv.IntervalIndexerRssAuthors,
				},
				{
					Name:  "CronIndexerRssAuthors",
					Type:  "text",
					Value: configv.CronIndexerRssAuthors,
				},
				{
					Name:  "IntervalIndexerRssAuthorsUpgrade",
					Type:  "duration",
					Value: configv.IntervalIndexerRssAuthorsUpgrade,
				},
				{
					Name:  "CronIndexerRssAuthorsUpgrade",
					Type:  "text",
					Value: configv.CronIndexerRssAuthorsUpgrade,
				},
			},
			group,
			comments,
			displayNames,
			"schedulerConfigAccordion-"+strings.ReplaceAll(
				strings.ReplaceAll(configv.Name, " ", "-"),
				"_",
				"-",
			),
		),

		// Title Search Scheduling
		renderConfigGroupWithParent(
			"Title Search Scheduling",
			"titles-"+strings.ReplaceAll(strings.ReplaceAll(configv.Name, " ", "-"), "_", "-"),
			false,
			[]FormFieldDefinition{
				{
					Name:  "IntervalIndexerMissingTitle",
					Type:  "duration",
					Value: configv.IntervalIndexerMissingTitle,
				},
				{
					Name:  "CronIndexerMissingTitle",
					Type:  "text",
					Value: configv.CronIndexerMissingTitle,
				},
				{
					Name:  "IntervalIndexerUpgradeTitle",
					Type:  "duration",
					Value: configv.IntervalIndexerUpgradeTitle,
				},
				{
					Name:  "CronIndexerUpgradeTitle",
					Type:  "text",
					Value: configv.CronIndexerUpgradeTitle,
				},
				{
					Name:  "IntervalIndexerMissingFullTitle",
					Type:  "duration",
					Value: configv.IntervalIndexerMissingFullTitle,
				},
				{
					Name:  "CronIndexerMissingFullTitle",
					Type:  "text",
					Value: configv.CronIndexerMissingFullTitle,
				},
				{
					Name:  "IntervalIndexerUpgradeFullTitle",
					Type:  "duration",
					Value: configv.IntervalIndexerUpgradeFullTitle,
				},
				{
					Name:  "CronIndexerUpgradeFullTitle",
					Type:  "text",
					Value: configv.CronIndexerUpgradeFullTitle,
				},
			},
			group,
			comments,
			displayNames,
			"schedulerConfigAccordion-"+strings.ReplaceAll(
				strings.ReplaceAll(configv.Name, " ", "-"),
				"_",
				"-",
			),
		),

		// Data Scanning & Maintenance
		renderConfigGroupWithParent(
			"Data Scanning & Maintenance",
			"maintenance-"+strings.ReplaceAll(strings.ReplaceAll(configv.Name, " ", "-"), "_", "-"),
			false,
			[]FormFieldDefinition{
				{Name: "IntervalImdb", Type: "duration", Value: configv.IntervalImdb},
				{Name: "CronImdb", Type: "text", Value: configv.CronImdb},
				{Name: "IntervalScanData", Type: "duration", Value: configv.IntervalScanData},
				{Name: "CronScanData", Type: "text", Value: configv.CronScanData},
				{
					Name:  "IntervalScanDataMissing",
					Type:  "duration",
					Value: configv.IntervalScanDataMissing,
				},
				{Name: "CronScanDataMissing", Type: "text", Value: configv.CronScanDataMissing},
				{Name: "IntervalScanDataFlags", Type: "duration", Value: configv.IntervalScanDataFlags},
				{Name: "CronScanDataFlags", Type: "text", Value: configv.CronScanDataFlags},
				{
					Name:  "IntervalScanDataimport",
					Type:  "duration",
					Value: configv.IntervalScanDataimport,
				},
				{Name: "CronScanDataimport", Type: "text", Value: configv.CronScanDataimport},
				{
					Name:  "IntervalDatabaseBackup",
					Type:  "duration",
					Value: configv.IntervalDatabaseBackup,
				},
				{Name: "CronDatabaseBackup", Type: "text", Value: configv.CronDatabaseBackup},
				{Name: "IntervalDatabaseCheck", Type: "duration", Value: configv.IntervalDatabaseCheck},
				{Name: "CronDatabaseCheck", Type: "text", Value: configv.CronDatabaseCheck},
				{Name: "IntervalCacheRefresh", Type: "duration", Value: configv.IntervalCacheRefresh},
				{Name: "CronCacheRefresh", Type: "text", Value: configv.CronCacheRefresh},
				{Name: "IntervalDownloadCheck", Type: "duration", Value: configv.IntervalDownloadCheck},
				{Name: "CronDownloadCheck", Type: "text", Value: configv.CronDownloadCheck},
				{
					Name:  "IntervalMovieCollections",
					Type:  "duration",
					Value: configv.IntervalMovieCollections,
				},
				{Name: "CronMovieCollections", Type: "text", Value: configv.CronMovieCollections},
				{
					Name:  "IntervalFileCacheCleanup",
					Type:  "duration",
					Value: configv.IntervalFileCacheCleanup,
				},
				{Name: "CronFileCacheCleanup", Type: "text", Value: configv.CronFileCacheCleanup},
			},
			group,
			comments,
			displayNames,
			"schedulerConfigAccordion-"+strings.ReplaceAll(
				strings.ReplaceAll(configv.Name, " ", "-"),
				"_",
				"-",
			),
		),
	)
}

// renderSchedulerConfig renders the scheduler configuration section
// renderSchedulerConfig renders the scheduler configuration section.
func renderSchedulerConfig(configv []config.SchedulerConfig, csrfToken string) gomponents.Node {
	options := ConfigSectionOptions{
		SectionTitle:    "Scheduler Configuration",
		SectionSubtitle: "Configure automated scheduling rules and timing for various system tasks, jobs, and maintenance operations.",
		SectionIcon:     "clock",
		ContainerID:     "schedulerContainer",
		AddButtonText:   "Add Scheduler",
		AddFormPath:     "/admin/manage/scheduler/form",
		UpdatePath:      "/admin/config/scheduler/update",
		TypeFilter:      true,
	}

	return renderConfigSection(configv, csrfToken, options, renderSchedulerForm)
}

var schedulerIntervalValue = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)([mhd])$`)

func validSchedulerInterval(amount, unit string) bool {
	match := schedulerIntervalValue.FindStringSubmatch(amount + unit)
	if match == nil || match[1] != amount || match[2] != unit {
		return false
	}

	if unit == "d" {
		days, err := strconv.ParseUint(amount, 10, 64)
		return err == nil && days > 0 && days <= uint64((1<<63-1)/(24*time.Hour))
	}

	duration, err := time.ParseDuration(amount + unit)
	return err == nil && duration > 0
}

func renderSchedulerInterval(name, value string) gomponents.Node {
	amount, unit, legacy := "", "", value
	if match := schedulerIntervalValue.FindStringSubmatch(value); match != nil &&
		validSchedulerInterval(match[1], match[2]) {
		amount, unit, legacy = match[1], match[2], ""
	} else if legacy != "" {
		unit = "custom"
	}

	return html.Div(
		html.Div(html.Class("input-group"),
			html.Input(html.Class("form-control"), html.Type("number"), html.ID(name),
				html.Name(name+"_amount"), html.Value(amount), gomponents.Attr("min", "0"),
				gomponents.Attr("step", "any"),
				gomponents.Attr("oninput", `var unit=this.nextElementSibling;
					if (this.value === '' || Number(this.value) === 0) { unit.value = ''; }
					else if (unit.value === '' || unit.value === 'custom') { unit.value = 'm'; }
					var custom=unit.parentElement.nextElementSibling;
					if (custom) { custom.hidden = unit.value !== 'custom'; }`)),
			html.Select(html.Class("form-select"), html.Name(name+"_unit"),
				gomponents.Attr("aria-label", "Interval unit"),
				gomponents.Attr("onchange", `if (this.value === '' || this.value === 'custom') {
					this.previousElementSibling.value = '';
				}
				var custom=this.parentElement.nextElementSibling;
				if (custom) { custom.hidden = this.value !== 'custom'; }`),
				html.Option(html.Value(""), gomponents.Text("— not set —"), gomponents.If(unit == "", html.Selected())),
				html.Option(html.Value("m"), gomponents.Text("m — Minutes"), gomponents.If(unit == "m", html.Selected())),
				html.Option(html.Value("h"), gomponents.Text("h — Hours"), gomponents.If(unit == "h", html.Selected())),
				html.Option(html.Value("d"), gomponents.Text("d — Days"), gomponents.If(unit == "d", html.Selected())),
				gomponents.If(legacy != "", html.Option(html.Value("custom"),
					gomponents.Text("Existing custom interval"), gomponents.If(unit == "custom", html.Selected()))),
			),
		),
		gomponents.If(legacy != "", html.Div(html.Class("mt-2"),
			html.Label(html.For(name+"_custom"), gomponents.Text("Existing custom interval")),
			html.Input(html.Class("form-control"), html.Type("text"), html.ID(name+"_custom"),
				html.Name(name+"_custom"), html.Value(legacy)),
		)),
	)
}
