package deezer

import (
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

//
// Deezer Internal Types - Used for JSON unmarshaling
//

type deezerSearchResponse struct {
	Error *deezerError        `json:"error"`
	Data  []deezerAlbumResult `json:"data"`
	Total int                 `json:"total"`
	Next  string              `json:"next"`
}

type deezerAlbumResult struct {
	ID          int          `json:"id"`
	Title       string       `json:"title"`
	UPC         string       `json:"upc"`
	Link        string       `json:"link"`
	CoverSmall  string       `json:"cover_small"`
	CoverMedium string       `json:"cover_medium"`
	CoverBig    string       `json:"cover_big"`
	CoverXL     string       `json:"cover_xl"`
	GenreID     int          `json:"genre_id"`
	NbTracks    int          `json:"nb_tracks"`
	ReleaseDate string       `json:"release_date"` // "YYYY-MM-DD"
	RecordType  string       `json:"record_type"`
	Available   bool         `json:"available"`
	Artist      deezerArtist `json:"artist"`
	Type        string       `json:"type"`
}

type deezerArtist struct {
	ID            int    `json:"id"`
	Name          string `json:"name"`
	Link          string `json:"link"`
	Picture       string `json:"picture"`
	PictureSmall  string `json:"picture_small"`
	PictureMedium string `json:"picture_medium"`
	PictureBig    string `json:"picture_big"`
	PictureXL     string `json:"picture_xl"`
	Type          string `json:"type"`
}

type deezerAlbumDetail struct {
	Error       *deezerError     `json:"error"`
	ID          int              `json:"id"`
	Title       string           `json:"title"`
	UPC         string           `json:"upc"`
	Link        string           `json:"link"`
	CoverSmall  string           `json:"cover_small"`
	CoverMedium string           `json:"cover_medium"`
	CoverBig    string           `json:"cover_big"`
	CoverXL     string           `json:"cover_xl"`
	GenreID     int              `json:"genre_id"`
	Genres      deezerGenres     `json:"genres"`
	Label       string           `json:"label"`
	NbTracks    int              `json:"nb_tracks"`
	Duration    int              `json:"duration"` // total duration in seconds
	Fans        int              `json:"fans"`
	ReleaseDate string           `json:"release_date"`
	RecordType  string           `json:"record_type"`
	Available   bool             `json:"available"`
	Artist      deezerArtist     `json:"artist"`
	Tracks      deezerTracksList `json:"tracks"`
	Type        string           `json:"type"`
}

// deezerError is the error object Deezer returns with HTTP 200.
type deezerError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Code    int    `json:"code"`
}

// deezerNoDataCode is Deezer's "no data" (resource not found) error code.
const deezerNoDataCode = 800

func (e *deezerError) toError() error {
	if e == nil {
		return nil
	}

	msg := logger.JoinStrings("deezer error ", strconv.Itoa(e.Code), " (", e.Type, "): ", e.Message)
	if e.Code == deezerNoDataCode {
		return fmt.Errorf("%s: %w", msg, logger.ErrNotFound)
	}

	return errors.New(msg)
}

type deezerGenres struct {
	Data []deezerGenre `json:"data"`
}

type deezerGenre struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Picture string `json:"picture"`
}

type deezerTracksList struct {
	Error *deezerError  `json:"error"`
	Data  []deezerTrack `json:"data"`
	Total int           `json:"total"`
	Next  string        `json:"next"`
}

// deezerTrackSearch is a /search (tracks) answer.
type deezerTrackSearch struct {
	Error *deezerError            `json:"error"`
	Data  []deezerTrackSearchData `json:"data"`
}

type deezerTrackSearchData struct {
	deezerTrack
	Album deezerTrackSearchDataAlbum `json:"album"`
}

type deezerTrackSearchDataAlbum struct {
	Title    string `json:"title"`
	CoverBig string `json:"cover_big"`
}

type deezerTrack struct {
	ID                    int          `json:"id"`
	Readable              bool         `json:"readable"`
	Title                 string       `json:"title"`
	TitleShort            string       `json:"title_short"`
	TitleVersion          string       `json:"title_version"`
	ISRC                  string       `json:"isrc"`
	Link                  string       `json:"link"`
	Duration              int          `json:"duration"` // seconds
	TrackPosition         int          `json:"track_position"`
	DiskNumber            int          `json:"disk_number"`
	Rank                  int          `json:"rank"`
	ExplicitLyrics        bool         `json:"explicit_lyrics"`
	ExplicitContentLyrics int          `json:"explicit_content_lyrics"`
	ExplicitContentCover  int          `json:"explicit_content_cover"`
	Preview               string       `json:"preview"`
	MD5Image              string       `json:"md5_image"`
	Artist                deezerArtist `json:"artist"`
	Type                  string       `json:"type"`
}

//
// Conversion Functions
//

func convertSearchToReleases(results []deezerAlbumResult) []apiexternal_v2.ReleaseSearchResult {
	out := make([]apiexternal_v2.ReleaseSearchResult, 0, len(results))
	for resultIndex := range results {
		rel := apiexternal_v2.ReleaseSearchResult{
			ID:           strconv.Itoa(results[resultIndex].ID),
			Title:        results[resultIndex].Title,
			TrackCount:   results[resultIndex].NbTracks,
			CoverURL:     results[resultIndex].CoverXL,
			DeezerID:     results[resultIndex].ID,
			ProviderType: apiexternal_v2.ProviderDeezer,
		}
		if rel.CoverURL == "" {
			rel.CoverURL = results[resultIndex].CoverBig
		}

		if results[resultIndex].Artist.Name != "" {
			rel.Artists = []apiexternal_v2.ArtistRef{{
				Name: results[resultIndex].Artist.Name,
				ID:   strconv.Itoa(results[resultIndex].Artist.ID),
			}}
		}

		if results[resultIndex].ReleaseDate != "" {
			if year, _, ok := parseYear(results[resultIndex].ReleaseDate); ok {
				rel.ReleaseYear = year
			}
		}

		out = append(out, rel)
	}

	return out
}

func convertAlbumToDetails(album *deezerAlbumDetail) *apiexternal_v2.ReleaseDetails {
	details := &apiexternal_v2.ReleaseDetails{
		ID:           strconv.Itoa(album.ID),
		Title:        album.Title,
		Label:        album.Label,
		DeezerID:     strconv.Itoa(album.ID),
		ProviderType: apiexternal_v2.ProviderDeezer,
		CoverURL:     album.CoverXL,
	}
	if details.CoverURL == "" {
		details.CoverURL = album.CoverBig
	}

	if album.ReleaseDate != "" {
		if year, t, ok := parseYear(album.ReleaseDate); ok {
			details.ReleaseYear = year
			details.ReleaseDate = t
		}
	}

	if album.Artist.Name != "" {
		details.Artists = []apiexternal_v2.ArtistRef{{
			Name: album.Artist.Name,
			ID:   strconv.Itoa(album.Artist.ID),
		}}
	}

	for dataIndex := range album.Genres.Data {
		details.Genres = append(details.Genres, album.Genres.Data[dataIndex].Name)
	}

	tracks := make([]apiexternal_v2.Track, 0, len(album.Tracks.Data))
	for dataIndex2 := range album.Tracks.Data {
		t := &album.Tracks.Data[dataIndex2]

		tn := t.TrackPosition
		if tn == 0 {
			tn = dataIndex2 + 1
		}

		dn := t.DiskNumber
		if dn == 0 {
			dn = 1
		}

		tracks = append(tracks, apiexternal_v2.Track{
			Title:       t.Title,
			Position:    dataIndex2 + 1,
			TrackNumber: tn,
			DiscNumber:  dn,
			Duration:    time.Duration(t.Duration) * time.Second,
			ISRC:        t.ISRC,
			Artists: []apiexternal_v2.ArtistRef{{
				Name: t.Artist.Name,
				ID:   strconv.Itoa(t.Artist.ID),
			}},
		})
	}

	details.Tracks = tracks
	details.TrackCount = len(tracks)

	return details
}

// parseYear extracts the year from a "YYYY-MM-DD" string.
func parseYear(s string) (int, time.Time, bool) {
	if len(s) < 4 {
		return 0, time.Time{}, false
	}

	year, err := strconv.Atoi(s[:4])
	if err != nil {
		return 0, time.Time{}, false
	}

	t, _ := time.Parse("2006-01-02", s)

	return year, t, true
}
