package tmdb

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// The lookups of the Discover builder (admin tool): the IDs that the
// discover parameters take (with_companies, with_people, with_keywords,
// with_genres, with_networks) found by name, and the names of IDs.

// NamedID is a TMDB ID with its name; Extra is a hint to tell namesakes
// apart (a company's country, a person's department).
type NamedID struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Extra string `json:"extra,omitempty"`
}

// errDiscoverKind is a kind the lookups don't know.
var errDiscoverKind = errors.New("unknown kind")

type searchDiscoverIDsResponseResults struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Country    string `json:"origin_country"`
	Department string `json:"known_for_department"`
}

// SearchDiscoverIDs finds companies, people or keywords by name (kind
// company, person, keyword), the first page of TMDB's search.
func (p *Provider) SearchDiscoverIDs(ctx context.Context, kind, query string) ([]NamedID, error) {
	switch kind {
	case "company", "person", "keyword":
	default:
		return nil, errDiscoverKind
	}

	var response struct {
		Results []searchDiscoverIDsResponseResults `json:"results"`
	}

	reqURL := fmt.Sprintf("%s/search/%s?query=%s", p.baseURL, kind, url.QueryEscape(query))
	if err := p.makeRequest(ctx, reqURL, &response); err != nil {
		return nil, err
	}

	out := make([]NamedID, 0, len(response.Results))
	items := response.Results

	for itemIndex := range items {
		r := items[itemIndex]

		out = append(
			out,
			NamedID{ID: r.ID, Name: r.Name, Extra: logger.JoinStrings(r.Country, r.Department)},
		)
	}

	return out, nil
}

// Genres are the genres of movies (media "movie") or series ("tv").
func (p *Provider) Genres(ctx context.Context, media string) ([]NamedID, error) {
	if media != "movie" && media != "tv" {
		return nil, errDiscoverKind
	}

	var response struct {
		Genres []NamedID `json:"genres"`
	}

	if err := p.makeRequest(
		ctx,
		logger.JoinStrings(p.baseURL, "/genre/", media, "/list"),
		&response,
	); err != nil {
		return nil, err
	}

	return response.Genres, nil
}

// DiscoverName is the name of a company, person, keyword or network ID.
func (p *Provider) DiscoverName(ctx context.Context, kind string, id int) (string, error) {
	switch kind {
	case "company", "person", "keyword", "network":
	default:
		return "", errDiscoverKind
	}

	var response struct {
		Name string `json:"name"`
	}

	if err := p.makeRequest(
		ctx,
		logger.JoinStrings(p.baseURL, "/", kind, "/", strconv.Itoa(id)),
		&response,
	); err != nil {
		return "", err
	}

	return response.Name, nil
}
