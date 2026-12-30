// Package theporndb fills a series (source = "theporndb") with the scenes
// of a ThePornDB site, as episodes identified by date like the other
// scrapers. It takes the place of a site scraper where the site itself
// can't be read (bot checks).
package theporndb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	tpdb "github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/theporndb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// maxPages bounds a full run (25 scenes a page).
const maxPages = 400

// Config is a series' ThePornDB setup.
type Config struct {
	SerieName       string
	APIKey          string // theporndb_apikey
	Site            string // theporndb_site: id, uuid or slug; empty: found by SerieName
	FirstPageDBOnly bool
}

// Scraper writes a site's scenes as episodes of the series.
type Scraper struct {
	config    *Config
	dbserieID uint
}

// NewScraper checks the setup.
func NewScraper(cfg *Config) (*Scraper, error) {
	if cfg == nil || cfg.SerieName == "" {
		return nil, errors.New("series name is required")
	}

	if cfg.APIKey == "" {
		return nil, tpdb.ErrNoKey
	}

	return &Scraper{config: cfg}, nil
}

// FindSite is the site of a series: the one theporndb_site names, else the
// one whose name or short name is the series name (letters and digits
// compared, case ignored).
func FindSite(ctx context.Context, key, site, serieName string) (tpdb.Site, error) {
	if site = strings.TrimSpace(site); site != "" {
		s, err := tpdb.GetSite(ctx, key, site)
		if err != nil {
			return s, fmt.Errorf("theporndb_site %q: %w", site, err)
		}

		return s, nil
	}

	sites, err := tpdb.SearchSites(ctx, key, serieName)
	if err != nil {
		return tpdb.Site{}, err
	}

	want := fold(serieName)

	var found []string

	for siteIndex := range sites {
		s := sites[siteIndex]
		if fold(s.Name) == want || (s.ShortName != "" && fold(s.ShortName) == want) {
			return s, nil
		}

		found = append(found, fmt.Sprintf("%s (%d)", s.Name, s.ID))
	}

	if len(found) == 0 {
		return tpdb.Site{}, fmt.Errorf("no ThePornDB site named %q: set theporndb_site", serieName)
	}

	return tpdb.Site{}, fmt.Errorf(
		"no ThePornDB site is named exactly %q (found %s): set theporndb_site",
		serieName, logger.JoinStringsSep(found, ", "))
}

// fold keeps the letters and digits of s, lower case.
func fold(s string) string {
	var b strings.Builder

	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}

	return b.String()
}

// overview is the plot followed by the performers, as the site scrapers
// store it.
func overview(sc *tpdb.Scene) string {
	names := make([]string, 0, len(sc.Performers))
	items := sc.Performers

	for itemIndex := range items {
		p := items[itemIndex]
		if p.Name != "" {
			names = append(names, p.Name)
		}
	}

	plot, actors := strings.TrimSpace(sc.Description), logger.JoinStringsSep(names, ", ")

	switch {
	case plot == "":
		return actors
	case actors == "":
		return plot
	default:
		return logger.JoinStrings(plot, "\n\nActors: ", actors)
	}
}

type storedEpisode struct {
	ID        uint   `db:"id"`
	Title     string `db:"title"`
	ScraperID string `db:"scraper_id"`
}

// match is the stored episode the scene is: the one with its ThePornDB id,
// the one of its date with its title (exactly, then letters and digits
// only), else the only one of the date when the site has only this scene
// that day - the same episode written by a site scraper before. 0: new.
func match(sc *tpdb.Scene, onDate []storedEpisode, scenesOnDate int) uint {
	for onDateIndex3 := range onDate {
		e := onDate[onDateIndex3]
		if e.ScraperID == sc.ID {
			return e.ID
		}
	}

	for onDateIndex := range onDate {
		e := onDate[onDateIndex]
		if e.Title == sc.Title {
			return e.ID
		}
	}

	for onDateIndex2 := range onDate {
		e := onDate[onDateIndex2]
		if fold(e.Title) == fold(sc.Title) {
			return e.ID
		}
	}

	if len(onDate) == 1 && scenesOnDate == 1 && onDate[0].ScraperID == "" {
		return onDate[0].ID
	}

	return 0
}

// save writes one scene; it reports whether it added an episode.
func (s *Scraper) save(sc *tpdb.Scene, scenesOnDate int) (bool, error) {
	date, err := time.Parse("2006-01-02", sc.Date)
	if err != nil {
		return false, fmt.Errorf("scene %q: date %q", sc.Title, sc.Date)
	}

	if strings.TrimSpace(sc.Title) == "" {
		return false, fmt.Errorf("scene %s has no title", sc.ID)
	}

	identifier := date.Format("06-01-02")
	text := overview(sc)

	// By id first: a scene ThePornDB later moved to another date stays one
	// episode.
	onDate := database.StructscanT[storedEpisode](false, 0,
		`SELECT id, title, COALESCE(scraper_id, '') AS scraper_id FROM dbserie_episodes
		WHERE dbserie_id = ? AND (identifier = ? OR scraper_id = ?)`,
		&s.dbserieID, &identifier, &sc.ID)

	if id := match(sc, onDate, scenesOnDate); id != 0 {
		// The stored title stays (files are named by it); the text, the
		// ThePornDB id and the page only fill what is empty.
		return false, database.ExecNErr(`
			UPDATE dbserie_episodes SET
				overview = CASE WHEN COALESCE(overview, '') = '' THEN ? ELSE overview END,
				scraper_id = CASE WHEN COALESCE(scraper_id, '') = '' THEN ? ELSE scraper_id END,
				scraper_url = CASE WHEN COALESCE(scraper_url, '') = '' THEN ? ELSE scraper_url END,
				updated_at = CURRENT_TIMESTAMP
			WHERE id = ?`, &text, &sc.ID, &sc.URL, &id)
	}

	aired := sql.NullTime{Time: date, Valid: true}

	err = database.ExecNErr(`
		INSERT INTO dbserie_episodes (
			dbserie_id, identifier, title, first_aired, overview, scraper_id, scraper_url, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`,
		&s.dbserieID, &identifier, &sc.Title, &aired, &text, &sc.ID, &sc.URL)
	if err != nil {
		return false, fmt.Errorf("scene %q: %w", sc.Title, err)
	}

	logger.Logtype(logger.StatusInfo, 0).
		Str("series", s.config.SerieName).
		Str("title", sc.Title).
		Str("identifier", identifier).
		Msg("Created new episode")

	return true, nil
}

// serie finds the series by name or adds it.
func (s *Scraper) serie() error {
	s.dbserieID = database.Getdatarow[uint](false,
		"SELECT id FROM dbseries WHERE seriename = ? LIMIT 1", &s.config.SerieName)
	if s.dbserieID != 0 {
		return nil
	}

	id, err := database.ExecNid(
		"INSERT INTO dbseries (seriename, created_at, updated_at) VALUES (?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)",
		&s.config.SerieName,
	)
	if err != nil {
		return fmt.Errorf("series %q: %w", s.config.SerieName, err)
	}

	s.dbserieID = uint(id) // an SQLite row id

	return nil
}

// Scrape reads the site's scenes, newest first: one page for an update
// (firstpageonly or first_page_db_only), every page otherwise.
func (s *Scraper) Scrape(ctx context.Context, firstpageonly bool) (int, error) {
	if err := s.serie(); err != nil {
		return 0, err
	}

	site, err := FindSite(ctx, s.config.APIKey, s.config.Site, s.config.SerieName)
	if err != nil {
		return 0, err
	}

	pages := maxPages
	if firstpageonly || s.config.FirstPageDBOnly {
		pages = 1
	}

	processed, added := 0, 0

	// The scenes of the page's oldest date wait for the next page: a date
	// split over two pages would count as fewer scenes than it has, and a
	// single scene takes over the one stored episode of its date.
	var carry []tpdb.Scene

	for page := 1; page <= pages; page++ {
		scenes, last, err := tpdb.SiteScenes(ctx, s.config.APIKey, site.ID, page)
		if err != nil {
			return processed, fmt.Errorf("%s page %d: %w", site.Name, page, err)
		}

		more := len(scenes) > 0 && page < last && page < pages

		scenes = append(carry, scenes...)
		carry = nil

		if more && len(scenes) > 0 {
			oldest := scenes[len(scenes)-1].Date

			cut := len(scenes)
			for cut > 0 && scenes[cut-1].Date == oldest {
				cut--
			}

			carry = slices.Clone(scenes[cut:])
			scenes = scenes[:cut]
		}

		perDate := make(map[string]int, len(scenes))
		for sceneIndex := range scenes {
			perDate[scenes[sceneIndex].Date]++
		}

		for sceneIndex2 := range scenes {
			isNew, err := s.save(&scenes[sceneIndex2], perDate[scenes[sceneIndex2].Date])
			if err != nil {
				logger.Logtype(logger.StatusError, 0).Err(err).
					Str("series", s.config.SerieName).Msg("theporndb scene not saved")

				continue
			}

			processed++

			if isNew {
				added++
			}
		}

		if !more {
			break
		}
	}

	logger.Logtype(logger.StatusInfo, 0).
		Str("series", s.config.SerieName).
		Str("site", site.Name).
		Int("site_id", site.ID).
		Int("processed", processed).
		Int("added", added).
		Msg("theporndb scenes read")

	return processed, nil
}
