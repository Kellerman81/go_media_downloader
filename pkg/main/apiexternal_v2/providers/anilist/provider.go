// Package anilist searches AniList (anilist.co, GraphQL, no key) for
// manga: titles, start year, genres, description, status, adult flag and
// cover.
package anilist

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// APIURL is AniList's GraphQL endpoint (tests replace it).
var APIURL = "https://graphql.anilist.co"

// ErrLimit: AniList's rate limit is reached (it allows 30-90 a minute).
var ErrLimit = errors.New("anilist: rate limit reached")

// Manga is a search result.
type Manga struct {
	ID        uint
	Titles    []string // English, romaji, native, synonyms
	StartYear int
	Genres    []string
	Summary   string
	Status    string // FINISHED, RELEASING, ...
	Adult     bool
	Cover     string
}

const searchQuery = `query ($s: String) { Page(perPage: 8) { media(search: $s, type: MANGA) {
	id title { english romaji native } synonyms startDate { year } genres description(asHtml: false)
	status isAdult coverImage { extraLarge large } } } }`

var (
	pace     sync.Mutex
	lastCall time.Time
	client   = &http.Client{Timeout: 30 * time.Second}
	tagRe    = regexp.MustCompile(`<[^>]*>`)
)

type searchPage struct {
	Media []anilistMedia `json:"media"`
}

type searchData struct {
	Page searchPage `json:"Page"`
}

// SearchManga returns the manga matching a name.
func SearchManga(ctx context.Context, name string) ([]Manga, error) {
	// About one request every two seconds stays below the limit.
	if err := waitTurn(ctx); err != nil {
		return nil, err
	}

	body, err := json.Marshal(
		map[string]any{"query": searchQuery, "variables": map[string]string{"s": name}},
	)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, APIURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, ErrLimit
	}

	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"anilist: HTTP %d: %s",
			resp.StatusCode,
			strings.TrimSpace(string(b[:min(len(b), 300)])),
		)
	}

	var raw struct {
		Data   searchData `json:"data"`
		Errors []gqlError `json:"errors"`
	}

	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("anilist: %w", err)
	}

	// GraphQL reports a bad query with HTTP 200 (as for the user lists).
	if len(raw.Errors) > 0 {
		return nil, fmt.Errorf("anilist: %s", raw.Errors[0].Message)
	}

	out := make([]Manga, 0, len(raw.Data.Page.Media))

	items := raw.Data.Page.Media
	for itemIndex := range items {
		m := items[itemIndex]
		g := Manga{
			ID:        m.ID,
			StartYear: m.StartDate.Year,
			Genres:    m.Genres,
			Status:    m.Status,
			Adult:     m.IsAdult,
			Summary: logger.JoinStringsSep(
				strings.Fields(tagRe.ReplaceAllString(m.Description, " ")),
				" ",
			),
			Cover: m.CoverImage.ExtraLarge,
		}

		if g.Cover == "" {
			g.Cover = m.CoverImage.Large
		}

		values := append([]string{m.Title.English, m.Title.Romaji, m.Title.Native}, m.Synonyms...)
		for valueIndex := range values {
			t := values[valueIndex]
			if strings.TrimSpace(t) != "" {
				g.Titles = append(g.Titles, t)
			}
		}

		out = append(out, g)
	}

	return out, nil
}

// UserManga is a manga of a user's list with how far the user read.
type UserManga struct {
	Manga

	Volumes     int    // the manga's volumes (0 not known: still running)
	ReadVolumes int    // the user's progress
	ListStatus  string // CURRENT, PLANNING, REPEATING, ...
}

const userListQuery = `query ($u: String) { MediaListCollection(userName: $u, type: MANGA, status_in: [CURRENT, PLANNING, REPEATING]) {
	lists { entries { status progressVolumes media {
		id title { english romaji native } synonyms startDate { year } genres description(asHtml: false)
		status isAdult volumes coverImage { extraLarge large } } } } } }`

type gqlError struct {
	Message string `json:"message"`
}

type anilistCover struct {
	ExtraLarge string `json:"extraLarge"`
	Large      string `json:"large"`
}

type anilistDate struct {
	Year int `json:"year"`
}

type anilistTitle struct {
	English, Romaji, Native string
}

type anilistMedia struct {
	ID          uint         `json:"id"`
	Title       anilistTitle `json:"title"`
	Synonyms    []string     `json:"synonyms"`
	StartDate   anilistDate  `json:"startDate"`
	Genres      []string     `json:"genres"`
	Description string       `json:"description"`
	Status      string       `json:"status"`
	IsAdult     bool         `json:"isAdult"`
	Volumes     int          `json:"volumes"`
	CoverImage  anilistCover `json:"coverImage"`
}

type listEntry struct {
	Status          string       `json:"status"`
	ProgressVolumes int          `json:"progressVolumes"`
	Media           anilistMedia `json:"media"`
}

type listGroup struct {
	Entries []listEntry `json:"entries"`
}

type listCollection struct {
	Lists []listGroup `json:"lists"`
}

type listData struct {
	Collection listCollection `json:"MediaListCollection"`
}

// UserMangaList returns the manga a user reads, plans or rereads.
func UserMangaList(ctx context.Context, user string) ([]UserManga, error) {
	if err := waitTurn(ctx); err != nil {
		return nil, err
	}

	body, err := json.Marshal(
		map[string]any{"query": userListQuery, "variables": map[string]string{"u": user}},
	)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, APIURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, ErrLimit
	}

	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"anilist: HTTP %d: %s",
			resp.StatusCode,
			strings.TrimSpace(string(b[:min(len(b), 300)])),
		)
	}

	var raw struct {
		Data   listData   `json:"data"`
		Errors []gqlError `json:"errors"`
	}

	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("anilist: %w", err)
	}

	if len(raw.Errors) > 0 {
		return nil, fmt.Errorf("anilist: %s", raw.Errors[0].Message)
	}

	var out []UserManga

	items := raw.Data.Collection.Lists
	for itemIndex := range items {
		l := items[itemIndex]
		values := l.Entries

		for valueIndex := range values {
			e := values[valueIndex]
			m := e.Media
			g := Manga{
				ID:        m.ID,
				StartYear: m.StartDate.Year,
				Genres:    m.Genres,
				Status:    m.Status,
				Adult:     m.IsAdult,
				Summary: logger.JoinStringsSep(
					strings.Fields(tagRe.ReplaceAllString(m.Description, " ")),
					" ",
				),
				Cover: m.CoverImage.ExtraLarge,
			}

			if g.Cover == "" {
				g.Cover = m.CoverImage.Large
			}

			entries := append(
				[]string{m.Title.English, m.Title.Romaji, m.Title.Native},
				m.Synonyms...)
			for entryIndex := range entries {
				t := entries[entryIndex]
				if strings.TrimSpace(t) != "" {
					g.Titles = append(g.Titles, t)
				}
			}

			out = append(
				out,
				UserManga{
					Manga:       g,
					Volumes:     m.Volumes,
					ReadVolumes: e.ProgressVolumes,
					ListStatus:  e.Status,
				},
			)
		}
	}

	return out, nil
}

// waitTurn takes the next request slot (one per 2*time.Second) and waits for it
// outside the lock, so a cancelled request stops waiting and doesn't hold
// up the others.
func waitTurn(ctx context.Context) error {
	pace.Lock()

	slot := lastCall.Add(2 * time.Second)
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
