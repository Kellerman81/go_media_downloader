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

// SearchManga returns the manga matching a name.
func SearchManga(ctx context.Context, name string) ([]Manga, error) {
	// About one request every two seconds stays below the limit.
	pace.Lock()

	if wait := 2*time.Second - time.Since(lastCall); wait > 0 {
		time.Sleep(wait)
	}

	lastCall = time.Now()
	pace.Unlock()

	body, _ := json.Marshal(
		map[string]any{"query": searchQuery, "variables": map[string]string{"s": name}},
	)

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
		Data struct {
			Page struct {
				Media []struct {
					ID    uint `json:"id"`
					Title struct {
						English, Romaji, Native string
					} `json:"title"`
					Synonyms  []string `json:"synonyms"`
					StartDate struct {
						Year int `json:"year"`
					} `json:"startDate"`
					Genres      []string `json:"genres"`
					Description string   `json:"description"`
					Status      string   `json:"status"`
					IsAdult     bool     `json:"isAdult"`
					CoverImage  struct {
						ExtraLarge string `json:"extraLarge"`
						Large      string `json:"large"`
					} `json:"coverImage"`
				} `json:"media"`
			} `json:"Page"`
		} `json:"data"`
	}

	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("anilist: %w", err)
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

// UserMangaList returns the manga a user reads, plans or rereads.
func UserMangaList(ctx context.Context, user string) ([]UserManga, error) {
	pace.Lock()

	if wait := 2*time.Second - time.Since(lastCall); wait > 0 {
		time.Sleep(wait)
	}

	lastCall = time.Now()
	pace.Unlock()

	body, _ := json.Marshal(
		map[string]any{"query": userListQuery, "variables": map[string]string{"u": user}},
	)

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
		Data struct {
			Collection struct {
				Lists []struct {
					Entries []struct {
						Status          string `json:"status"`
						ProgressVolumes int    `json:"progressVolumes"`
						Media           struct {
							ID    uint `json:"id"`
							Title struct {
								English, Romaji, Native string
							} `json:"title"`
							Synonyms  []string `json:"synonyms"`
							StartDate struct {
								Year int `json:"year"`
							} `json:"startDate"`
							Genres      []string `json:"genres"`
							Description string   `json:"description"`
							Status      string   `json:"status"`
							IsAdult     bool     `json:"isAdult"`
							Volumes     int      `json:"volumes"`
							CoverImage  struct {
								ExtraLarge string `json:"extraLarge"`
								Large      string `json:"large"`
							} `json:"coverImage"`
						} `json:"media"`
					} `json:"entries"`
				} `json:"lists"`
			} `json:"MediaListCollection"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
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

			entries := append([]string{m.Title.English, m.Title.Romaji, m.Title.Native}, m.Synonyms...)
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
