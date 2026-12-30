// Package opensubtitles talks to the OpenSubtitles.com REST API: search
// subtitles of a movie or episode and download one.
package opensubtitles

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// DefaultBaseURL is the API's address.
const DefaultBaseURL = "https://api.opensubtitles.com/api/v1"

// Provider is an OpenSubtitles.com client; user and password are optional
// (a login allows more downloads per day).
type Provider struct {
	*base.BaseClient

	user, password string

	mu    sync.Mutex
	token string
	until time.Time
}

// NewProvider creates the client for an API key (cfg.APIKey).
func NewProvider(cfg base.ClientConfig, user, password string) *Provider {
	cfg.Name = "opensubtitles"
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}

	cfg.AuthType = base.AuthAPIKeyHeader
	cfg.APIKeyHeader = "Api-Key"

	return &Provider{BaseClient: base.NewBaseClient(cfg), user: user, password: password}
}

// Query is what a subtitle is searched by: a movie's IMDb id, or an
// episode's series IMDb id with season and episode; the file's hash finds
// subtitles timed for this very release.
type Query struct {
	ImdbID       string // tt0113277 or 113277
	ParentImdbID string
	Season       int
	Episode      int
	MovieHash    string
	Languages    []string // ISO 639-1
}

// Subtitle is a search result.
type Subtitle struct {
	FileID          int
	FileName        string
	Language        string
	Release         string
	Downloads       int
	HearingImpaired bool
	HashMatch       bool
}

type searchResponse struct {
	Data []searchResponseData `json:"data"`
}

type searchResponseData struct {
	Attributes searchResponseDataAttributes `json:"attributes"`
}

type searchResponseDataAttributes struct {
	Language        string                              `json:"language"`
	Release         string                              `json:"release"`
	DownloadCount   int                                 `json:"download_count"`
	HearingImpaired bool                                `json:"hearing_impaired"`
	MoviehashMatch  bool                                `json:"moviehash_match"`
	Files           []searchResponseDataAttributesFiles `json:"files"`
}

type searchResponseDataAttributesFiles struct {
	FileID   int    `json:"file_id"`
	FileName string `json:"file_name"`
}

// imdbNumber is an IMDb id without "tt" and leading zeros, as the API takes it.
func imdbNumber(id string) string {
	id = strings.TrimLeft(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(id)), "tt"), "0")
	if _, err := strconv.Atoi(id); err != nil {
		return ""
	}

	return id
}

// Search lists the subtitles of a movie or episode.
func (p *Provider) Search(ctx context.Context, q Query) ([]Subtitle, error) {
	params := url.Values{}

	switch {
	case imdbNumber(q.ParentImdbID) != "" && q.Season > 0 && q.Episode > 0:
		params.Set("parent_imdb_id", imdbNumber(q.ParentImdbID))
		params.Set("season_number", strconv.Itoa(q.Season))
		params.Set("episode_number", strconv.Itoa(q.Episode))

	case imdbNumber(q.ImdbID) != "":
		params.Set("imdb_id", imdbNumber(q.ImdbID))
	default:
		return nil, errors.New("no IMDb id to search subtitles by")
	}

	if q.MovieHash != "" {
		params.Set("moviehash", q.MovieHash)
	}

	if len(q.Languages) > 0 {
		params.Set("languages", strings.ToLower(logger.JoinStringsSep(q.Languages, ",")))
	}

	var r searchResponse

	if err := p.MakeRequest(
		ctx,
		http.MethodGet,
		logger.JoinStrings("/subtitles?", params.Encode()),
		nil,
		&r,
		nil,
	); err != nil {
		return nil, err
	}

	var out []Subtitle

	items := r.Data
	for itemIndex := range items {
		d := items[itemIndex]
		a := d.Attributes
		values := a.Files

		for valueIndex := range values {
			f := values[valueIndex]

			out = append(out, Subtitle{
				FileID:          f.FileID,
				FileName:        f.FileName,
				Language:        strings.ToLower(a.Language),
				Release:         a.Release,
				Downloads:       a.DownloadCount,
				HearingImpaired: a.HearingImpaired,
				HashMatch:       a.MoviehashMatch,
			})
		}
	}

	return out, nil
}

// login gets (and keeps for a day) the token of the configured account; ""
// without one.
func (p *Provider) login(ctx context.Context) (string, error) {
	if p.user == "" || p.password == "" {
		return "", nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.token != "" && time.Now().Before(p.until) {
		return p.token, nil
	}

	body, err := json.Marshal(map[string]string{"username": p.user, "password": p.password})
	if err != nil {
		return "", err
	}

	var r struct {
		Token string `json:"token"`
	}

	if err := p.MakeRequestWithHeaders(
		ctx,
		http.MethodPost,
		"/login",
		bytes.NewReader(body),
		&r,
		nil,
		map[string]string{"Content-Type": "application/json"},
	); err != nil {
		return "", err
	}

	p.token, p.until = r.Token, time.Now().Add(23*time.Hour)

	return p.token, nil
}

// Download fetches a subtitle file's content.
func (p *Provider) Download(ctx context.Context, fileID int) ([]byte, error) {
	token, err := p.login(ctx)
	if err != nil {
		return nil, err
	}

	headers := map[string]string{"Content-Type": "application/json"}
	if token != "" {
		headers["Authorization"] = logger.JoinStrings("Bearer ", token)
	}

	body, err := json.Marshal(map[string]int{"file_id": fileID})
	if err != nil {
		return nil, err
	}

	var r struct {
		Link    string `json:"link"`
		Message string `json:"message"`
	}

	if err := p.MakeRequestWithHeaders(
		ctx,
		http.MethodPost,
		"/download",
		bytes.NewReader(body),
		&r,
		nil,
		headers,
	); err != nil {
		return nil, err
	}

	if r.Link == "" {
		return nil, errors.New(logger.JoinStrings("no download link: ", r.Message))
	}

	var data []byte

	err = p.MakeRequest(ctx, http.MethodGet, r.Link, nil, nil, func(resp *http.Response) error {
		var rerr error

		data, rerr = io.ReadAll(io.LimitReader(resp.Body, 10<<20))

		return rerr
	})

	return data, err
}

// Check tries the API key: with a user, by logging in (which also checks
// the account), else with a subtitle search.
func (p *Provider) Check(ctx context.Context) error {
	if p.user != "" {
		_, err := p.login(ctx)
		return err
	}

	_, err := p.Search(ctx, Query{ImdbID: "tt0111161", Languages: []string{"en"}})

	return err
}
