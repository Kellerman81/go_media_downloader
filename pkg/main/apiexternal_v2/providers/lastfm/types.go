package lastfm

import (
	"strconv"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2"
	"github.com/goccy/go-json"
)

//
// Last.fm Internal Types - Used for JSON unmarshaling
//

// lfmImage represents a Last.fm image at a given size.
type lfmImage struct {
	URL  string `json:"#text"`
	Size string `json:"size"`
}

// lfmAttr holds pagination metadata returned in @attr fields.
type lfmAttr struct {
	Page       string `json:"page"`
	PerPage    string `json:"perPage"`
	Total      string `json:"total"`
	TotalPages string `json:"totalPages"`
	Country    string `json:"country,omitempty"`
	Tag        string `json:"tag,omitempty"`
}

// lfmTag represents a Last.fm tag (genre).
type lfmTag struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// lfmTagList is the container for a list of tags.
// Last.fm sends "" (empty string) instead of {} when there are no tags,
// so we need a custom unmarshaler to handle both forms gracefully.
type lfmTagList struct {
	Tag []lfmTag `json:"tag"`
}

func (t *lfmTagList) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || data[0] != '{' {
		// Empty string, null, or any non-object — treat as no tags.
		return nil
	}

	type lfmTagListAlias lfmTagList

	return json.Unmarshal(data, (*lfmTagListAlias)(t))
}

// lfmDuration accepts Last.fm's duration field which may arrive as a bare
// number (e.g. 327) or a quoted string (e.g. "327").
type lfmDuration int

func (d *lfmDuration) UnmarshalJSON(data []byte) error {
	// Strip surrounding quotes if present, then parse as int.
	s := string(data)
	if len(s) >= 2 && s[0] == '"' {
		s = s[1 : len(s)-1]
	}

	n, err := strconv.Atoi(s)
	if err != nil {
		*d = 0
		return nil //nolint:nilerr // an unparsable number reads as 0
	}

	*d = lfmDuration(n)

	return nil
}

// lfmBio holds artist biography text.
type lfmBio struct {
	Summary string `json:"summary"`
	Content string `json:"content"`
}

// lfmWiki holds album wiki text.
type lfmWiki struct {
	Summary string `json:"summary"`
	Content string `json:"content"`
}

// -------- chart.getTopArtists --------

type lfmChartArtist struct {
	Name       string     `json:"name"`
	Playcount  string     `json:"playcount"`
	Listeners  string     `json:"listeners"`
	MBID       string     `json:"mbid"`
	URL        string     `json:"url"`
	Streamable string     `json:"streamable"`
	Image      []lfmImage `json:"image"`
}

type lfmChartArtistsWrapper struct {
	Artist []lfmChartArtist `json:"artist"`
	Attr   lfmAttr          `json:"@attr"`
}

type lfmChartTopArtistsResponse struct {
	Artists lfmChartArtistsWrapper `json:"artists"`
}

// -------- chart.getTopTracks --------

type lfmChartTrack struct {
	Name       string                  `json:"name"`
	Duration   string                  `json:"duration"`
	Playcount  string                  `json:"playcount"`
	Listeners  string                  `json:"listeners"`
	MBID       string                  `json:"mbid"`
	URL        string                  `json:"url"`
	Streamable lfmChartTrackStreamable `json:"streamable"`
	Artist     lfmChartArtist          `json:"artist"`
	Image      []lfmImage              `json:"image"`
}

// lfmChartTrackStreamable is the Streamable part of lfmChartTrack.
type lfmChartTrackStreamable struct {
	Text      string `json:"#text"`
	Fulltrack string `json:"fulltrack"`
}

type lfmChartTracksWrapper struct {
	Track []lfmChartTrack `json:"track"`
	Attr  lfmAttr         `json:"@attr"`
}

type lfmChartTopTracksResponse struct {
	Tracks lfmChartTracksWrapper `json:"tracks"`
}

// -------- geo.getTopArtists --------

type lfmGeoArtistsWrapper struct {
	Artist []lfmChartArtist `json:"artist"`
	Attr   lfmAttr          `json:"@attr"`
}

type lfmGeoTopArtistsResponse struct {
	TopArtists lfmGeoArtistsWrapper `json:"topartists"`
}

// -------- geo.getTopTracks --------

type lfmGeoTracksWrapper struct {
	Track []lfmChartTrack `json:"track"`
	Attr  lfmAttr         `json:"@attr"`
}

type lfmGeoTopTracksResponse struct {
	Tracks lfmGeoTracksWrapper `json:"tracks"`
}

// -------- tag.getTopAlbums --------

type lfmTagAlbum struct {
	Name   string            `json:"name"`
	MBID   string            `json:"mbid"`
	URL    string            `json:"url"`
	Image  []lfmImage        `json:"image"`
	Artist lfmTagAlbumArtist `json:"artist"`
}

// lfmTagAlbumArtist is the Artist part of lfmTagAlbum.
type lfmTagAlbumArtist struct {
	Name string `json:"name"`
	MBID string `json:"mbid"`
	URL  string `json:"url"`
}

type lfmTagAlbumsWrapper struct {
	Album []lfmTagAlbum `json:"album"`
	Attr  lfmAttr       `json:"@attr"`
}

type lfmTagTopAlbumsResponse struct {
	Albums lfmTagAlbumsWrapper `json:"albums"`
}

// -------- artist.getInfo --------

type lfmArtistInfo struct {
	Name       string               `json:"name"`
	MBID       string               `json:"mbid"`
	URL        string               `json:"url"`
	Image      []lfmImage           `json:"image"`
	Streamable string               `json:"streamable"`
	OnTour     string               `json:"ontour"`
	Stats      lfmArtistInfoStats   `json:"stats"`
	Similar    lfmArtistInfoSimilar `json:"similar"`
	Tags       lfmTagList           `json:"tags"`
	Bio        lfmBio               `json:"bio"`
}

// lfmArtistInfoStats is the Stats part of lfmArtistInfo.
type lfmArtistInfoStats struct {
	Listeners string `json:"listeners"`
	Playcount string `json:"playcount"`
}

// lfmArtistInfoSimilar is the Similar part of lfmArtistInfo.
type lfmArtistInfoSimilar struct {
	Artist []lfmArtistInfoSimilarArtist `json:"artist"`
}

// lfmArtistInfoSimilarArtist is the Artist part of lfmArtistInfoSimilar.
type lfmArtistInfoSimilarArtist struct {
	Name  string     `json:"name"`
	URL   string     `json:"url"`
	Image []lfmImage `json:"image"`
}

type lfmArtistInfoResponse struct {
	Artist lfmArtistInfo `json:"artist"`
}

// -------- album.getInfo --------

type lfmAlbumTrack struct {
	Name       string                  `json:"name"`
	URL        string                  `json:"url"`
	Duration   lfmDuration             `json:"duration"` // bare number or quoted string of seconds
	Streamable lfmAlbumTrackStreamable `json:"streamable"`
	Attr       lfmAlbumTrackAttr       `json:"@attr"`
	Artist     lfmAlbumTrackArtist     `json:"artist"`
}

// lfmAlbumTrackStreamable is the Streamable part of lfmAlbumTrack.
type lfmAlbumTrackStreamable struct {
	Text      string `json:"#text"`
	Fulltrack string `json:"fulltrack"`
}

// lfmAlbumTrackAttr is the Attr part of lfmAlbumTrack.
type lfmAlbumTrackAttr struct {
	Rank lfmDuration `json:"rank"` // bare number or quoted string
}

// lfmAlbumTrackArtist is the Artist part of lfmAlbumTrack.
type lfmAlbumTrackArtist struct {
	Name string `json:"name"`
	MBID string `json:"mbid"`
	URL  string `json:"url"`
}

type lfmAlbumInfo struct {
	Name      string `json:"name"`
	Artist    string `json:"artist"`
	MBID      string `json:"mbid"`
	URL       string `json:"url"`
	Image     []lfmImage
	Tracks    lfmAlbumInfoTracks `json:"tracks"`
	Tags      lfmTagList         `json:"tags"`
	Wiki      lfmWiki            `json:"wiki"`
	Listeners string             `json:"listeners"`
	Playcount string             `json:"playcount"`
}

// lfmAlbumInfoTracks is the Tracks part of lfmAlbumInfo.
type lfmAlbumInfoTracks struct {
	Track []lfmAlbumTrack `json:"track"`
}

type lfmAlbumInfoResponse struct {
	Album lfmAlbumInfo `json:"album"`
}

// -------- artist.search --------

type lfmArtistSearchResult struct {
	Name       string     `json:"name"`
	Listeners  string     `json:"listeners"`
	MBID       string     `json:"mbid"`
	URL        string     `json:"url"`
	Image      []lfmImage `json:"image"`
	Streamable string     `json:"streamable"`
}

type lfmArtistSearchResponse struct {
	Results lfmArtistSearchResponseResults `json:"results"`
}

// lfmArtistSearchResponseResults is the Results part of lfmArtistSearchResponse.
type lfmArtistSearchResponseResults struct {
	ArtistMatches          lfmArtistSearchResponseResultsArtistMatches `json:"artistmatches"`
	Attr                   lfmArtistSearchResponseResultsAttr          `json:"@attr"`
	OpenSearchTotalResults string                                      `json:"opensearch:totalResults"`
	OpenSearchStartIndex   string                                      `json:"opensearch:startIndex"`
	OpenSearchItemsPerPage string                                      `json:"opensearch:itemsPerPage"`
}

// lfmArtistSearchResponseResultsArtistMatches is the ArtistMatches part of lfmArtistSearchResponseResults.
type lfmArtistSearchResponseResultsArtistMatches struct {
	Artist []lfmArtistSearchResult `json:"artist"`
}

// lfmArtistSearchResponseResultsAttr is the Attr part of lfmArtistSearchResponseResults.
type lfmArtistSearchResponseResultsAttr struct {
	For string `json:"for"`
}

// -------- album.search --------

type lfmAlbumSearchResult struct {
	Name       string     `json:"name"`
	Artist     string     `json:"artist"`
	MBID       string     `json:"mbid"`
	URL        string     `json:"url"`
	Image      []lfmImage `json:"image"`
	Streamable string     `json:"streamable"`
}

type lfmAlbumSearchResponse struct {
	Results lfmAlbumSearchResponseResults `json:"results"`
}

// lfmAlbumSearchResponseResults is the Results part of lfmAlbumSearchResponse.
type lfmAlbumSearchResponseResults struct {
	AlbumMatches           lfmAlbumSearchResponseResultsAlbumMatches `json:"albummatches"`
	OpenSearchTotalResults string                                    `json:"opensearch:totalResults"`
	OpenSearchStartIndex   string                                    `json:"opensearch:startIndex"`
	OpenSearchItemsPerPage string                                    `json:"opensearch:itemsPerPage"`
}

// lfmAlbumSearchResponseResultsAlbumMatches is the AlbumMatches part of lfmAlbumSearchResponseResults.
type lfmAlbumSearchResponseResultsAlbumMatches struct {
	Album []lfmAlbumSearchResult `json:"album"`
}

// -------- ChartEntry (shared result type) --------

// ChartEntry is a provider-neutral chart entry returned by the chart methods.
type ChartEntry struct {
	Name      string
	Artist    string
	MBID      string
	Playcount int
	Listeners int
	ImageURL  string
	Rank      int
}

//
// Conversion helpers
//

func bestImage(images []lfmImage) string {
	// Prefer "extralarge" → "large" → "medium" → first available
	prefer := []string{"extralarge", "large", "medium", "small"}
	for preferIndex := range prefer {
		for imageIndex := range images {
			if images[imageIndex].Size == prefer[preferIndex] && images[imageIndex].URL != "" {
				return images[imageIndex].URL
			}
		}
	}

	for imageIndex2 := range images {
		if images[imageIndex2].URL != "" {
			return images[imageIndex2].URL
		}
	}

	return ""
}

func atoiOrZero(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func convertChartArtists(artists []lfmChartArtist) []ChartEntry {
	out := make([]ChartEntry, 0, len(artists))
	for artistIndex := range artists {
		out = append(out, ChartEntry{
			Name:      artists[artistIndex].Name,
			MBID:      artists[artistIndex].MBID,
			Playcount: atoiOrZero(artists[artistIndex].Playcount),
			Listeners: atoiOrZero(artists[artistIndex].Listeners),
			ImageURL:  bestImage(artists[artistIndex].Image),
			Rank:      artistIndex + 1,
		})
	}

	return out
}

func convertChartTracks(tracks []lfmChartTrack) []ChartEntry {
	out := make([]ChartEntry, 0, len(tracks))
	for trackIndex := range tracks {
		out = append(out, ChartEntry{
			Name:      tracks[trackIndex].Name,
			Artist:    tracks[trackIndex].Artist.Name,
			MBID:      tracks[trackIndex].MBID,
			Playcount: atoiOrZero(tracks[trackIndex].Playcount),
			Listeners: atoiOrZero(tracks[trackIndex].Listeners),
			ImageURL:  bestImage(tracks[trackIndex].Image),
			Rank:      trackIndex + 1,
		})
	}

	return out
}

func convertTagAlbums(albums []lfmTagAlbum) []ChartEntry {
	out := make([]ChartEntry, 0, len(albums))
	for albumIndex := range albums {
		out = append(out, ChartEntry{
			Name:     albums[albumIndex].Name,
			Artist:   albums[albumIndex].Artist.Name,
			MBID:     albums[albumIndex].MBID,
			ImageURL: bestImage(albums[albumIndex].Image),
			Rank:     albumIndex + 1,
		})
	}

	return out
}

func convertArtistInfoToDetails(a *lfmArtistInfo) *apiexternal_v2.ArtistDetails {
	details := &apiexternal_v2.ArtistDetails{
		ID:            a.MBID,
		Name:          a.Name,
		MusicBrainzID: a.MBID,
		Website:       a.URL,
		ProviderType:  apiexternal_v2.ProviderLastFM,
	}

	if img := bestImage(a.Image); img != "" {
		details.ImageURL = img
	}

	if len(a.Tags.Tag) > 0 {
		genres := make([]string, 0, len(a.Tags.Tag))
		for tagIndex := range a.Tags.Tag {
			genres = append(genres, a.Tags.Tag[tagIndex].Name)
		}

		details.Genres = genres
	}

	if a.Bio.Summary != "" {
		details.Bio = a.Bio.Summary
	}

	return details
}

func convertAlbumInfoToRelease(al *lfmAlbumInfo) *apiexternal_v2.ReleaseDetails {
	details := &apiexternal_v2.ReleaseDetails{
		ID:            al.MBID,
		Title:         al.Name,
		MusicBrainzID: al.MBID,
		ProviderType:  apiexternal_v2.ProviderLastFM,
	}

	if al.Artist != "" {
		details.Artists = []apiexternal_v2.ArtistRef{{Name: al.Artist}}
	}

	if len(al.Tags.Tag) > 0 {
		genres := make([]string, 0, len(al.Tags.Tag))
		for tagIndex := range al.Tags.Tag {
			genres = append(genres, al.Tags.Tag[tagIndex].Name)
		}

		details.Genres = genres
	}

	if al.Wiki.Summary != "" {
		details.Notes = al.Wiki.Summary
	}

	// Tracks
	if len(al.Tracks.Track) > 0 {
		tracks := make([]apiexternal_v2.Track, 0, len(al.Tracks.Track))
		for trackIndex := range al.Tracks.Track {
			t := al.Tracks.Track[trackIndex]

			rank := int(t.Attr.Rank)
			if rank == 0 {
				rank = trackIndex + 1
			}

			secs := int(t.Duration)
			dur := time.Duration(secs) * time.Second

			tracks = append(tracks, apiexternal_v2.Track{
				Title:      t.Name,
				Position:   rank,
				Duration:   dur,
				DurationMs: secs * 1000,
			})
		}

		details.Tracks = tracks
		details.TrackCount = len(tracks)
	}

	return details
}

func convertArtistSearchResults(
	artists []lfmArtistSearchResult,
) []apiexternal_v2.ArtistSearchResult {
	out := make([]apiexternal_v2.ArtistSearchResult, 0, len(artists))
	for artistIndex := range artists {
		out = append(out, apiexternal_v2.ArtistSearchResult{
			ID:            artists[artistIndex].MBID,
			Name:          artists[artistIndex].Name,
			MusicBrainzID: artists[artistIndex].MBID,
			ImageURL:      bestImage(artists[artistIndex].Image),
			ProviderType:  apiexternal_v2.ProviderLastFM,
		})
	}

	return out
}

func convertAlbumSearchResults(albums []lfmAlbumSearchResult) []apiexternal_v2.ReleaseSearchResult {
	out := make([]apiexternal_v2.ReleaseSearchResult, 0, len(albums))
	for albumIndex := range albums {
		out = append(out, apiexternal_v2.ReleaseSearchResult{
			ID:            albums[albumIndex].MBID,
			Title:         albums[albumIndex].Name,
			MusicBrainzID: albums[albumIndex].MBID,
			ProviderType:  apiexternal_v2.ProviderLastFM,
		})
		if albums[albumIndex].Artist != "" {
			out[len(out)-1].Artists = []apiexternal_v2.ArtistRef{{Name: albums[albumIndex].Artist}}
		}
	}

	return out
}
