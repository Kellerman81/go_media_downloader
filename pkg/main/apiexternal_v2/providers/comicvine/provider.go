// Package comicvine searches Comic Vine (comicvine.gamespot.com) for comic
// series (volumes): name, start year, publisher, description and cover. It
// needs an API key; Comic Vine allows 200 requests an hour per resource
// and wants about one a second.
package comicvine

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// APIURL is Comic Vine's API (tests replace it).
var APIURL = "https://comicvine.gamespot.com/api"

// ErrLimit: Comic Vine's hourly limit is reached.
var ErrLimit = errors.New("comicvine: request limit reached")

// Volume is a series.
type Volume struct {
	ID        uint
	Name      string
	StartYear int
	Publisher string
	Summary   string // the deck, else the description as text
	Image     string // cover URL
	Issues    int
}

var (
	pace     sync.Mutex
	lastCall time.Time
	client   = &http.Client{Timeout: 30 * time.Second}
	htmlRe   = regexp.MustCompile(`<[^>]*>`)
)

type volumeJSON struct {
	ID        uint                 `json:"id"`
	Name      string               `json:"name"`
	StartYear string               `json:"start_year"`
	Deck      string               `json:"deck"`
	Desc      string               `json:"description"`
	Issues    int                  `json:"count_of_issues"`
	Publisher *volumeJSONPublisher `json:"publisher"`
	Image     *volumeJSONImage     `json:"image"`
}

type volumeJSONImage struct {
	Original string `json:"original_url"`
	Medium   string `json:"medium_url"`
}

type volumeJSONPublisher struct {
	Name string `json:"name"`
}

// SearchVolumes returns the series matching a name.
func SearchVolumes(ctx context.Context, key, name string) ([]Volume, error) {
	if err := waitTurn(ctx); err != nil {
		return nil, err
	}

	q := url.Values{
		"api_key":    {key},
		"format":     {"json"},
		"resources":  {"volume"},
		"query":      {name},
		"field_list": {"id,name,start_year,publisher,deck,description,image,count_of_issues"},
		"limit":      {"10"},
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		logger.JoinStrings(APIURL, "/search/?", q.Encode()),
		nil,
	)
	if err != nil {
		return nil, err
	}

	// Comic Vine refuses requests without a user agent of their own.
	req.Header.Set("User-Agent", "go-media-downloader/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		if uerr, ok := errors.AsType[*url.Error](err); ok {
			return nil, fmt.Errorf(
				"comicvine: %s: %w",
				uerr.Op,
				uerr.Err,
			) // without the key in the URL
		}

		return nil, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))

	// The limit answers 420/429 come as HTML, not as the status code 107.
	if resp.StatusCode == 420 || resp.StatusCode == http.StatusTooManyRequests {
		return nil, ErrLimit
	}

	var raw struct {
		Error   string       `json:"error"`
		Status  int          `json:"status_code"`
		Results []volumeJSON `json:"results"`
	}

	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("comicvine: HTTP %d: %w", resp.StatusCode, err)
	}

	switch raw.Status {
	case 1:
	case 107:
		return nil, ErrLimit
	default:
		return nil, fmt.Errorf("comicvine: %s (%d)", raw.Error, raw.Status)
	}

	out := make([]Volume, 0, len(raw.Results))

	items := raw.Results
	for itemIndex := range items {
		r := items[itemIndex]
		v := Volume{ID: r.ID, Name: r.Name, Issues: r.Issues, Summary: strings.TrimSpace(r.Deck)}

		v.StartYear, _ = strconv.Atoi(strings.TrimSpace(r.StartYear))

		if v.Summary == "" {
			v.Summary = logger.JoinStringsSep(
				strings.Fields(htmlRe.ReplaceAllString(r.Desc, " ")),
				" ",
			)
		}

		if r.Publisher != nil {
			v.Publisher = r.Publisher.Name
		}

		if r.Image != nil {
			v.Image = r.Image.Medium
			if v.Image == "" {
				v.Image = r.Image.Original
			}
		}

		out = append(out, v)
	}

	return out, nil
}

// get asks an endpoint (pacing, user agent) and decodes the answer's results
// into out.
func get(ctx context.Context, path string, q url.Values, out any) error {
	if err := waitTurn(ctx); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		logger.JoinStrings(APIURL, path, "?", q.Encode()),
		nil,
	)
	if err != nil {
		return err
	}

	req.Header.Set("User-Agent", "go-media-downloader/1.0")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		if uerr, ok := errors.AsType[*url.Error](err); ok {
			return fmt.Errorf("comicvine: %s: %w", uerr.Op, uerr.Err)
		}

		return err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))

	// The limit answers 420/429 come as HTML, not as the status code 107.
	if resp.StatusCode == 420 || resp.StatusCode == http.StatusTooManyRequests {
		return ErrLimit
	}

	var raw struct {
		Error   string          `json:"error"`
		Status  int             `json:"status_code"`
		Total   int             `json:"number_of_total_results"`
		Results json.RawMessage `json:"results"`
	}

	if err := json.Unmarshal(body, &raw); err != nil {
		return fmt.Errorf("comicvine: HTTP %d: %w", resp.StatusCode, err)
	}

	switch raw.Status {
	case 1:
	case 107:
		return ErrLimit
	default:
		return fmt.Errorf("comicvine: %s (%d)", raw.Error, raw.Status)
	}

	return json.Unmarshal(raw.Results, out)
}

// Issue is an issue of a volume: its id, number and release date
// (2006-01-02: the store date, else the cover date; "" not known).
type Issue struct {
	ID     uint
	Number string
	Date   string
}

// GetVolume returns a series by its id with its issues (Comic Vine: 100
// issues a request).
func GetVolume(ctx context.Context, key string, id uint) (*Volume, []Issue, error) {
	var v volumeJSON

	if err := get(
		ctx,
		logger.JoinStrings("/volume/4050-", strconv.FormatUint(uint64(id), 10), "/"),
		url.Values{
			"api_key": {key}, "format": {"json"},
			"field_list": {"id,name,start_year,publisher,deck,description,image,count_of_issues"},
		},
		&v,
	); err != nil {
		return nil, nil, err
	}

	vol := Volume{ID: v.ID, Name: v.Name, Issues: v.Issues, Summary: strings.TrimSpace(v.Deck)}

	vol.StartYear, _ = strconv.Atoi(strings.TrimSpace(v.StartYear))

	if vol.Summary == "" {
		vol.Summary = logger.JoinStringsSep(
			strings.Fields(htmlRe.ReplaceAllString(v.Desc, " ")),
			" ",
		)
	}

	if v.Publisher != nil {
		vol.Publisher = v.Publisher.Name
	}

	if v.Image != nil {
		vol.Image = cmp.Or(v.Image.Medium, v.Image.Original)
	}

	var numbers []Issue

	for offset := 0; offset < 2000; offset += 100 {
		var issues []struct {
			ID        uint   `json:"id"`
			Number    string `json:"issue_number"`
			StoreDate string `json:"store_date"`
			CoverDate string `json:"cover_date"`
		}

		if err := get(ctx, "/issues/", url.Values{
			"api_key": {
				key,
			},
			"format":     {"json"},
			"filter":     {logger.JoinStrings("volume:", strconv.FormatUint(uint64(id), 10))},
			"field_list": {"id,issue_number,store_date,cover_date"},
			"limit":      {"100"},
			"offset":     {strconv.Itoa(offset)},
		}, &issues); err != nil {
			return &vol, numbers, err
		}

		items := issues
		for itemIndex := range items {
			i := items[itemIndex]
			if n := strings.TrimSpace(i.Number); n != "" {
				numbers = append(
					numbers,
					Issue{ID: i.ID, Number: n, Date: cmp.Or(i.StoreDate, i.CoverDate)},
				)
			}
		}

		if len(issues) < 100 {
			break
		}
	}

	return &vol, numbers, nil
}

// waitTurn takes the next request slot (one per time.Second) and waits for it
// outside the lock, so a cancelled request stops waiting and doesn't hold
// up the others.
func waitTurn(ctx context.Context) error {
	pace.Lock()

	slot := lastCall.Add(time.Second)
	if now := time.Now(); slot.Before(now) {
		slot = now
	}
	lastCall = slot
	pace.Unlock()

	wait := time.Until(slot)
	if wait <= 0 {
		return nil
	}

	t := time.NewTimer(wait)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
