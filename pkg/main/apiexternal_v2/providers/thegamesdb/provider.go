// Package thegamesdb asks TheGamesDB (api.thegamesdb.net) for games: names,
// release dates, genres, ESRB ratings, descriptions and box art. A public
// API key has a monthly allowance (1000 calls); every answer says what is
// left and when it refills, and /v1/API/Limit tells it without costing a
// call, so nothing is counted here: the client only remembers the last
// answer and stops asking when nothing is left.
package thegamesdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// APIURL is TheGamesDB's API (tests replace it).
var APIURL = "https://api.thegamesdb.net"

// ErrAllowance: the month's allowance is used up.
var ErrAllowance = errors.New("thegamesdb: the monthly allowance is used up")

// Client is a client of one API key.
type Client struct {
	Key  string
	HTTP *http.Client

	mu        sync.Mutex
	known     bool      // remaining is from an answer
	remaining int       // calls left (monthly + extra)
	refresh   time.Time // when the allowance refills (zero: unlimited key)
}

var (
	clientsMu sync.Mutex
	clients   = make(map[string]*Client)
)

// Get returns the client of a key (one per key, so the allowance is
// shared).
func Get(key string) *Client {
	clientsMu.Lock()
	defer clientsMu.Unlock()

	if c, ok := clients[key]; ok {
		return c
	}

	c := &Client{Key: key, HTTP: &http.Client{Timeout: 30 * time.Second}}

	clients[key] = c

	return c
}

// allowanceJSON is the part every answer has.
type allowanceJSON struct {
	Code      int    `json:"code"`
	Status    string `json:"status"`
	Remaining *int   `json:"remaining_monthly_allowance"`
	Extra     int    `json:"extra_allowance"`
	Refresh   *int64 `json:"allowance_refresh_timer"`
}

func (c *Client) note(a *allowanceJSON) {
	if a.Remaining == nil {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.known, c.remaining = true, *a.Remaining+a.Extra
	c.refresh = time.Time{}

	if a.Refresh != nil {
		c.refresh = time.Now().Add(time.Duration(*a.Refresh) * time.Second)
	}
}

// Allowance is what the key may still ask this month and when that
// refills (zero: unlimited). It asks /v1/API/Limit, which is free, when
// no answer told it yet.
func (c *Client) Allowance(ctx context.Context) (int, time.Time, error) {
	c.mu.Lock()

	known, remaining, refresh := c.known, c.remaining, c.refresh
	c.mu.Unlock()

	if known && (remaining > 0 || refresh.IsZero() || time.Now().Before(refresh)) {
		return remaining, refresh, nil
	}

	if _, err := c.call(ctx, "/v1/API/Limit", nil, true); err != nil {
		return 0, time.Time{}, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	return c.remaining, c.refresh, nil
}

// call asks an endpoint; free calls skip the allowance check.
func (c *Client) call(
	ctx context.Context,
	path string,
	params url.Values,
	free bool,
) ([]byte, error) {
	if !free {
		left, refresh, err := c.Allowance(ctx)
		if err != nil {
			return nil, err
		}

		if left <= 0 && !refresh.IsZero() {
			return nil, ErrAllowance
		}
	}

	if params == nil {
		params = url.Values{}
	}

	params.Set("apikey", c.Key)

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		logger.JoinStrings(APIURL, path, "?", params.Encode()),
		nil,
	)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		// The key must not end up in logs.
		if uerr, ok := errors.AsType[*url.Error](err); ok {
			return nil, fmt.Errorf("thegamesdb: %s %s: %w", uerr.Op, path, uerr.Err)
		}

		return nil, fmt.Errorf("thegamesdb: %w", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))

	var a allowanceJSON

	if json.Unmarshal(body, &a) == nil {
		c.note(&a)
	}

	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusForbidden && a.Remaining != nil &&
			*a.Remaining+a.Extra <= 0 {
			return nil, ErrAllowance
		}

		return nil, fmt.Errorf("thegamesdb: HTTP %d: %s", resp.StatusCode,
			strings.TrimSpace(string(body[:min(len(body), 300)])))
	}

	return body, nil
}

// Game is a search result.
type Game struct {
	ID          uint
	Title       string
	ReleaseDate string // YYYY-MM-DD
	Platform    int
	Overview    string
	Rating      string // ESRB: "E - Everyone", "T - Teen", ...
	Genres      []int
	BoxArt      string // URL of the front cover, "" none
}

type gamesJSON struct {
	Data    gamesJSONData    `json:"data"`
	Include gamesJSONInclude `json:"include"`
}

type gamesJSONInclude struct {
	BoxArt gamesJSONIncludeBoxArt `json:"boxart"`
}

type gamesJSONIncludeBoxArt struct {
	BaseURL gamesJSONIncludeBoxArtBaseURL           `json:"base_url"`
	Data    map[string][]gamesJSONIncludeBoxArtData `json:"data"`
}

type gamesJSONData struct {
	Games []gamesJSONDataGames `json:"games"`
}

type gamesJSONIncludeBoxArtData struct {
	Type     string `json:"type"`
	Side     string `json:"side"`
	Filename string `json:"filename"`
}

type gamesJSONIncludeBoxArtBaseURL struct {
	Original string `json:"original"`
	Medium   string `json:"medium"`
}

type gamesJSONDataGames struct {
	ID          uint   `json:"id"`
	GameTitle   string `json:"game_title"`
	ReleaseDate string `json:"release_date"`
	Platform    int    `json:"platform"`
	Overview    string `json:"overview"`
	Rating      string `json:"rating"`
	Genres      []int  `json:"genres"`
}

// SearchGames returns games by name, on one of the platforms when given.
func (c *Client) SearchGames(ctx context.Context, name string, platforms []int) ([]Game, error) {
	params := url.Values{
		"name":    {name},
		"fields":  {"overview,rating,genres"},
		"include": {"boxart"},
	}

	if len(platforms) > 0 {
		ids := make([]string, len(platforms))
		for platformIndex := range platforms {
			ids[platformIndex] = strconv.Itoa(platforms[platformIndex])
		}

		params.Set("filter[platform]", logger.JoinStringsSep(ids, ","))
	}

	body, err := c.call(ctx, "/v1.1/Games/ByGameName", params, false)
	if err != nil {
		return nil, err
	}

	var raw gamesJSON

	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("thegamesdb: %w", err)
	}

	base := raw.Include.BoxArt.BaseURL.Medium
	if base == "" {
		base = raw.Include.BoxArt.BaseURL.Original
	}

	out := make([]Game, 0, len(raw.Data.Games))

	items := raw.Data.Games
	for itemIndex := range items {
		g := items[itemIndex]
		game := Game{
			ID: g.ID, Title: g.GameTitle, ReleaseDate: g.ReleaseDate, Platform: g.Platform,
			Overview: g.Overview, Rating: g.Rating, Genres: g.Genres,
		}

		arts := raw.Include.BoxArt.Data[strconv.FormatUint(uint64(g.ID), 10)]
		for artIndex := range arts {
			art := arts[artIndex]
			if art.Type == "boxart" && art.Side == "front" && base != "" {
				game.BoxArt = logger.JoinStrings(base, art.Filename)

				break
			}
		}

		out = append(out, game)
	}

	return out, nil
}

// Named is a platform or genre.
type Named struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	Alias string `json:"alias"`
}

// Platforms are all platforms (one call).
func (c *Client) Platforms(ctx context.Context) ([]Named, error) {
	return c.list(ctx, "/v1/Platforms", "platforms")
}

// Genres are all genres (one call).
func (c *Client) Genres(ctx context.Context) ([]Named, error) {
	return c.list(ctx, "/v1/Genres", "genres")
}

func (c *Client) list(ctx context.Context, path, key string) ([]Named, error) {
	body, err := c.call(ctx, path, nil, false)
	if err != nil {
		return nil, err
	}

	var raw struct {
		Data map[string]json.RawMessage `json:"data"`
	}

	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("thegamesdb: %w", err)
	}

	var items map[string]Named

	if err := json.Unmarshal(raw.Data[key], &items); err != nil {
		return nil, fmt.Errorf("thegamesdb: %s: %w", key, err)
	}

	out := make([]Named, 0, len(items))
	for _, n := range items {
		out = append(out, n)
	}

	return out, nil
}
