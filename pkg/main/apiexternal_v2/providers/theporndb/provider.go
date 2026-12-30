// Package theporndb reads ThePornDB (theporndb.net): its sites and the
// scenes of a site, newest first. Every call needs an API token (a free
// account's "API Tokens" page), sent as Bearer.
package theporndb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// APIURL is ThePornDB's API (tests replace it).
var APIURL = "https://api.theporndb.net"

// PerPage is the most scenes a page holds (the API's maximum).
const PerPage = 25

var (
	// ErrNoKey: theporndb_apikey is empty.
	ErrNoKey = errors.New("theporndb: no API token (theporndb_apikey)")
	// ErrUnauthorized: ThePornDB refused the token.
	ErrUnauthorized = errors.New("theporndb: the API token was refused")
	// ErrNotFound: no such site.
	ErrNotFound = errors.New("theporndb: not found")
)

// Site is a studio site.
type Site struct {
	ID        int          `json:"id"`
	UUID      string       `json:"uuid"`
	Name      string       `json:"name"`
	ShortName string       `json:"short_name"`
	URL       string       `json:"url"`
	NetworkID int          `json:"network_id"`
	Network   *SiteNetwork `json:"network"`
}

// SiteNetwork is the network a site belongs to.
type SiteNetwork struct {
	Name string `json:"name"`
}

// Scene is one release of a site.
type Scene struct {
	ID          string           `json:"id"`
	Title       string           `json:"title"`
	Date        string           `json:"date"` // YYYY-MM-DD
	Description string           `json:"description"`
	URL         string           `json:"url"`
	Duration    int              `json:"duration"` // seconds
	Performers  []ScenePerformer `json:"performers"`
}

// ScenePerformer is a performer of a scene.
type ScenePerformer struct {
	Name string `json:"name"`
}

type meta struct {
	Last int `json:"last"`
}

var (
	pace     sync.Mutex
	lastCall time.Time
	client   = &http.Client{Timeout: 30 * time.Second}
)

// get fetches one API path into out, at most one request a second.
func get(ctx context.Context, key, path string, q url.Values, out any) error {
	if key == "" {
		return ErrNoKey
	}

	pace.Lock()

	if wait := time.Second - time.Since(lastCall); wait > 0 {
		time.Sleep(wait)
	}

	lastCall = time.Now()
	pace.Unlock()

	u := logger.JoinStrings(APIURL, path)
	if len(q) > 0 {
		u = logger.JoinStrings(u, "?", q.Encode())
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}

	req.Header.Set("Authorization", logger.JoinStrings("Bearer ", key))
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "go_media_downloader")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("theporndb: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrUnauthorized
	case http.StatusNotFound:
		return ErrNotFound
	default:
		return fmt.Errorf("theporndb: HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("theporndb: %w", err)
	}

	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("theporndb: %w", err)
	}

	return nil
}

// SearchSites returns the sites whose name matches q.
func SearchSites(ctx context.Context, key, q string) ([]Site, error) {
	var r struct {
		Data []Site `json:"data"`
	}

	err := get(ctx, key, "/sites", url.Values{"q": {q}, "per_page": {strconv.Itoa(PerPage)}}, &r)

	return r.Data, err
}

// GetSite returns a site by its id, uuid or slug.
func GetSite(ctx context.Context, key, identifier string) (Site, error) {
	var r struct {
		Data Site `json:"data"`
	}

	err := get(ctx, key, logger.JoinStrings("/sites/", url.PathEscape(identifier)), nil, &r)
	if err == nil && r.Data.ID == 0 {
		err = ErrNotFound
	}

	return r.Data, err
}

// SiteScenes returns a page (from 1) of the site's scenes, newest first,
// and the number of the last page.
func SiteScenes(ctx context.Context, key string, siteID, page int) ([]Scene, int, error) {
	var r struct {
		Data []Scene `json:"data"`
		Meta meta    `json:"meta"`
	}

	err := get(ctx, key, "/scenes", url.Values{
		"site_id":        {strconv.Itoa(siteID)},
		"site_operation": {"Site"},
		"orderBy":        {"recently_released"},
		"per_page":       {strconv.Itoa(PerPage)},
		"page":           {strconv.Itoa(page)},
	}, &r)

	return r.Data, r.Meta.Last, err
}
