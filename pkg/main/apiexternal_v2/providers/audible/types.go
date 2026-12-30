package audible

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

//
// Audible Internal Types - Used for JSON unmarshaling
//

// audibleSearchResponse represents the catalog search API response.
type audibleSearchResponse struct {
	Products   []audibleProduct `json:"products"`
	TotalCount int              `json:"total_results"`
}

// audibleProductResponse represents a single product API response.
type audibleProductResponse struct {
	Product audibleProduct `json:"product"`
}

// audibleProduct represents an audiobook product.
type audibleProduct struct {
	ASIN                 string             `json:"asin"`
	Title                string             `json:"title"`
	Subtitle             string             `json:"subtitle"`
	MerchandisingSummary string             `json:"merchandising_summary"`
	PublisherSummary     string             `json:"publisher_summary"`
	RuntimeLengthMin     int                `json:"runtime_length_min"`
	ReleaseDate          string             `json:"release_date"`
	IssueDate            string             `json:"issue_date"`
	Language             string             `json:"language"`
	Publisher            string             `json:"publisher_name"`
	ProductImages        audibleImages      `json:"product_images"`
	Authors              []audiblePerson    `json:"authors"`
	Narrators            []audiblePerson    `json:"narrators"`
	Series               []audibleSeries    `json:"series"`
	Categories           []audibleCategory  `json:"category_ladders"`
	Rating               audibleRating      `json:"rating"`
	Chapters             audibleChapterInfo `json:"-"` // filled from content metadata
	FormatType           string             `json:"format_type"`
	IsAdultProduct       bool               `json:"is_adult_product"`
	ISBN                 string             `json:"isbn"`
}

// audiblePerson represents an author or narrator.
type audiblePerson struct {
	ASIN string `json:"asin"`
	Name string `json:"name"`
}

// audibleSeries represents a series entry.
type audibleSeries struct {
	ASIN     string `json:"asin"`
	Title    string `json:"title"`
	Sequence string `json:"sequence"`
}

// audibleImages contains product image URLs.
type audibleImages struct {
	Image500  string `json:"500"`
	Image1024 string `json:"1024"`
}

// audibleCategory represents a category ladder.
type audibleCategory struct {
	Ladder []audibleCategoryItem `json:"ladder"`
}

// audibleCategoryItem represents a single category in the ladder.
type audibleCategoryItem struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// audibleRating contains rating information (response group "rating").
type audibleRating struct {
	NumReviews              int                 `json:"num_reviews"`
	OverallDistribution     audibleDistribution `json:"overall_distribution"`
	PerformanceDistribution audibleDistribution `json:"performance_distribution"`
	StoryDistribution       audibleDistribution `json:"story_distribution"`
}

// audibleDistribution contains rating distribution. display_average_rating
// is a string ("4.4") in the API, so the numeric average_rating is used.
type audibleDistribution struct {
	AverageRating        float64 `json:"average_rating"`
	DisplayAverageRating string  `json:"display_average_rating"`
	DisplayStars         float64 `json:"display_stars"`
	NumRatings           int     `json:"num_ratings"`
}

// audibleContentMetadataResponse is the /1.0/content/{asin}/metadata response.
type audibleContentMetadataResponse struct {
	ContentMetadata audibleContentMetadataResponseContentMetadata `json:"content_metadata"`
}

// audibleContentMetadataResponseContentMetadata is the ContentMetadata part of audibleContentMetadataResponse.
type audibleContentMetadataResponseContentMetadata struct {
	ChapterInfo audibleChapterInfo `json:"chapter_info"`
}

// audibleChapterInfo contains chapter information.
type audibleChapterInfo struct {
	BrandIntroDurationMs int              `json:"brand_intro_duration_ms"`
	BrandOutroDurationMs int              `json:"brand_outro_duration_ms"`
	IsAccurate           bool             `json:"is_accurate"`
	RuntimeLengthMs      int              `json:"runtime_length_ms"`
	RuntimeLengthSec     int              `json:"runtime_length_sec"`
	Chapters             []audibleChapter `json:"chapters"`
}

// audibleChapter represents a single chapter.
type audibleChapter struct {
	LengthMs       int    `json:"length_ms"`
	StartOffsetMs  int    `json:"start_offset_ms"`
	StartOffsetSec int    `json:"start_offset_sec"`
	Title          string `json:"title"`
}

//
// Conversion Functions
//

func convertSearchResults(products []audibleProduct) []apiexternal_v2.AudiobookSearchResult {
	results := make([]apiexternal_v2.AudiobookSearchResult, 0, len(products))

	for productIndex := range products {
		result := apiexternal_v2.AudiobookSearchResult{
			ID:             products[productIndex].ASIN,
			ASIN:           products[productIndex].ASIN,
			Title:          products[productIndex].Title,
			Subtitle:       products[productIndex].Subtitle,
			Duration:       time.Duration(products[productIndex].RuntimeLengthMin) * time.Minute,
			RuntimeMinutes: products[productIndex].RuntimeLengthMin,
			ProviderType:   apiexternal_v2.ProviderAudible,
		}

		// Authors
		if len(products[productIndex].Authors) > 0 {
			authors := make([]string, 0, len(products[productIndex].Authors))
			for authorIndex := range products[productIndex].Authors {
				authors = append(authors, products[productIndex].Authors[authorIndex].Name)
			}

			result.Authors = authors
		}

		// Narrators
		if len(products[productIndex].Narrators) > 0 {
			narrators := make([]string, 0, len(products[productIndex].Narrators))
			for narratorIndex := range products[productIndex].Narrators {
				narrators = append(narrators, products[productIndex].Narrators[narratorIndex].Name)
			}

			result.Narrators = narrators
		}

		// Cover URL
		if products[productIndex].ProductImages.Image500 != "" {
			result.CoverURL = products[productIndex].ProductImages.Image500
		}

		// Release year
		if products[productIndex].ReleaseDate != "" {
			if t := parseAudibleDate(products[productIndex].ReleaseDate); !t.IsZero() {
				result.ReleaseYear = t.Year()
			}
		}

		// Series
		if len(products[productIndex].Series) > 0 {
			result.Series = products[productIndex].Series[0].Title
			result.SeriesPosition = products[productIndex].Series[0].Sequence
			result.SeriesASIN = products[productIndex].Series[0].ASIN
		}

		results = append(results, result)
	}

	return results
}

func convertProductToDetails(p *audibleProduct) *apiexternal_v2.AudiobookDetails {
	details := &apiexternal_v2.AudiobookDetails{
		ID:             p.ASIN,
		ASIN:           p.ASIN,
		Title:          p.Title,
		Subtitle:       p.Subtitle,
		Description:    CleanDescription(p.PublisherSummary),
		Summary:        CleanDescription(p.MerchandisingSummary),
		Duration:       time.Duration(p.RuntimeLengthMin) * time.Minute,
		RuntimeMinutes: p.RuntimeLengthMin,
		Language:       p.Language,
		Publisher:      p.Publisher,
		ProviderType:   apiexternal_v2.ProviderAudible,
	}

	// Authors with IDs
	if len(p.Authors) > 0 {
		authors := make([]string, 0, len(p.Authors))

		authorIDs := make([]string, 0, len(p.Authors))
		for authorIndex := range p.Authors {
			authors = append(authors, p.Authors[authorIndex].Name)
			if p.Authors[authorIndex].ASIN != "" {
				authorIDs = append(authorIDs, p.Authors[authorIndex].ASIN)
			}
		}

		details.Authors = authors
		details.AuthorIDs = authorIDs
	}

	// Narrators with IDs
	if len(p.Narrators) > 0 {
		narrators := make([]string, 0, len(p.Narrators))

		narratorIDs := make([]string, 0, len(p.Narrators))
		for narratorIndex := range p.Narrators {
			narrators = append(narrators, p.Narrators[narratorIndex].Name)
			if p.Narrators[narratorIndex].ASIN != "" {
				narratorIDs = append(narratorIDs, p.Narrators[narratorIndex].ASIN)
			}
		}

		details.Narrators = narrators
		details.NarratorIDs = narratorIDs
	}

	// Cover URLs
	if p.ProductImages.Image1024 != "" {
		details.CoverURL = p.ProductImages.Image1024
	} else if p.ProductImages.Image500 != "" {
		details.CoverURL = p.ProductImages.Image500
	}

	// Release date
	if p.ReleaseDate != "" {
		details.ReleaseDate = parseAudibleDate(p.ReleaseDate)
		if !details.ReleaseDate.IsZero() {
			details.ReleaseYear = details.ReleaseDate.Year()
		}
	}

	// Series
	if len(p.Series) > 0 {
		details.Series = p.Series[0].Title
		details.SeriesName = p.Series[0].Title
		details.SeriesASIN = p.Series[0].ASIN
		details.SeriesPosition = p.Series[0].Sequence
	}

	// Genres from categories; ladders share their upper levels, so dedupe.
	if len(p.Categories) > 0 {
		genres := make([]string, 0)
		for categoryIndex := range p.Categories {
			for ladderIndex := range p.Categories[categoryIndex].Ladder {
				if name := p.Categories[categoryIndex].Ladder[ladderIndex].Name; name != "" &&
					!slices.Contains(genres, name) {
					genres = append(genres, name)
				}
			}
		}

		details.Genres = genres
	}

	// Rating
	if p.Rating.OverallDistribution.AverageRating > 0 {
		details.Rating = p.Rating.OverallDistribution.AverageRating
		details.AverageRating = p.Rating.OverallDistribution.AverageRating
		details.RatingCount = p.Rating.OverallDistribution.NumRatings
		details.RatingsCount = p.Rating.OverallDistribution.NumRatings
	}

	// Chapters
	if len(p.Chapters.Chapters) > 0 {
		chapters := make([]apiexternal_v2.AudiobookChapter, 0, len(p.Chapters.Chapters))
		for chapterIndex := range p.Chapters.Chapters {
			ch := &p.Chapters.Chapters[chapterIndex]

			chapters = append(chapters, apiexternal_v2.AudiobookChapter{
				Number:        chapterIndex + 1,
				ChapterNumber: chapterIndex + 1,
				Title:         ch.Title,
				StartOffset:   time.Duration(ch.StartOffsetMs) * time.Millisecond,
				StartOffsetMs: int64(ch.StartOffsetMs),
				LengthMs:      int64(ch.LengthMs),
				Duration:      time.Duration(ch.LengthMs) * time.Millisecond,
			})
		}

		details.Chapters = chapters
	}

	// ISBN
	if p.ISBN != "" {
		details.ISBN = p.ISBN
	}

	details.IsAdult = p.IsAdultProduct

	return details
}

//
// Helper Functions
//

// parseAudibleDate parses various date formats used by Audible.
func parseAudibleDate(dateStr string) time.Time {
	if dateStr == "" {
		return time.Time{}
	}

	// Try various formats
	layouts := []string{
		"2006-01-02",
		"01-02-2006",
		"January 2, 2006",
		"Jan 2, 2006",
		"2006",
	}

	for layoutIndex := range layouts {
		if t, err := time.Parse(layouts[layoutIndex], dateStr); err == nil {
			return t
		}
	}

	// Try to extract year only
	if len(dateStr) >= 4 {
		if year, err := strconv.Atoi(dateStr[:4]); err == nil && year > 1900 && year < 2100 {
			return time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC)
		}
	}

	return time.Time{}
}

// CleanDescription removes HTML tags and cleans up the description text.
func CleanDescription(text string) string {
	if text == "" {
		return ""
	}

	// Simple HTML tag removal (for basic tags)
	result := text

	// Remove common HTML tags
	replacements := []string{
		"<p>", "\n",
		"</p>", "\n",
		"<br>", "\n",
		"<br/>", "\n",
		"<br />", "\n",
		"<b>", "",
		"</b>", "",
		"<i>", "",
		"</i>", "",
		"<em>", "",
		"</em>", "",
		"<strong>", "",
		"</strong>", "",
		"&nbsp;", " ",
		"&amp;", "&",
		"&lt;", "<",
		"&gt;", ">",
		"&quot;", "\"",
		"&#39;", "'",
	}

	for iteration := 0; iteration+1 < len(replacements); iteration += 2 {
		result = strings.ReplaceAll(result, replacements[iteration], replacements[iteration+1])
	}

	// Clean up extra whitespace
	lines := strings.Split(result, "\n")

	cleanLines := make([]string, 0, len(lines))
	for lineIndex := range lines {
		line := lines[lineIndex]
		trimmed := strings.TrimSpace(line)

		if trimmed != "" {
			cleanLines = append(cleanLines, trimmed)
		}
	}

	return logger.JoinStringsSepSkipEmpty(cleanLines, "\n")
}
