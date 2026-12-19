package scrapers

import (
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestScraperTypeOf: source "theporndb" needs no scraper_type, "scraper"
// does, any other source has no scraper.
func TestScraperTypeOf(t *testing.T) {
	items := []struct {
		source, scraperType string
		want                ScraperType
		ok                  bool
	}{
		{"theporndb", "", ScraperTypeThePornDB, true},
		{"ThePornDB", "htmlxpath", ScraperTypeThePornDB, true},
		{"scraper", "HTMLXPath", ScraperTypeHTMLXPath, true},
		{"scraper", "", "", false},
		{"tvdb", "htmlxpath", "", false},
	}
	for itemIndex := range items {
		c := items[itemIndex]
		cfg := &config.ManualConfig{}
		cfg.Name, cfg.Source = "x", c.source
		cfg.ScraperType = c.scraperType

		got, err := scraperTypeOf(cfg)
		if got != c.want || (err == nil) != c.ok {
			t.Errorf("%s/%s: %q %v", c.source, c.scraperType, got, err)
		}
	}
}
