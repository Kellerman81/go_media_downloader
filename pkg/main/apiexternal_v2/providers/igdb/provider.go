// Package igdb searches IGDB (the game database of Twitch) for games, with
// their platforms, release year and cover. IGDB authenticates with a
// Twitch application: client ID and secret give an app access token
// (client credentials flow), sent with the Client-ID on every request.
package igdb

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
)

// URLs of Twitch's token service and IGDB's API (tests replace them).
var (
	TokenURL = "https://id.twitch.tv/oauth2/token"
	APIURL   = "https://api.igdb.com/v4"
)

// CoverURL is the address of a cover by its image id.
func CoverURL(imageID string) string {
	if imageID == "" {
		return ""
	}

	return "https://images.igdb.com/igdb/image/upload/t_cover_big/" + imageID + ".jpg"
}

// Client is an IGDB client of one Twitch application.
type Client struct {
	ClientID, Secret string
	HTTP             *http.Client

	mu      sync.Mutex
	token   string
	expires time.Time
}

var (
	clientsMu sync.Mutex
	clients   = make(map[string]*Client)
)

// Get returns the client of an application (one per ID, so the token is
// shared).
func Get(clientID, secret string) *Client {
	clientsMu.Lock()
	defer clientsMu.Unlock()

	key := clientID + "\x00" + secret
	if c, ok := clients[key]; ok {
		return c
	}

	c := &Client{ClientID: clientID, Secret: secret, HTTP: &http.Client{Timeout: 30 * time.Second}}

	clients[key] = c

	return c
}

// ErrNoCredentials: the client ID or secret is missing.
var ErrNoCredentials = errors.New("igdb: no Twitch client ID and secret configured")

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.ClientID == "" || c.Secret == "" {
		return "", ErrNoCredentials
	}

	if c.token != "" && time.Now().Before(c.expires) {
		return c.token, nil
	}

	q := url.Values{
		"client_id":     {c.ClientID},
		"client_secret": {c.Secret},
		"grant_type":    {"client_credentials"},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, TokenURL+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Message     string `json:"message"`
	}

	if err := json.NewDecoder(resp.Body).
		Decode(&tok); err != nil || resp.StatusCode != http.StatusOK ||
		tok.AccessToken == "" {
		return "", fmt.Errorf(
			"igdb: twitch token: HTTP %d %s %w",
			resp.StatusCode,
			tok.Message,
			err,
		)
	}

	c.token = tok.AccessToken
	c.expires = time.Now().Add(time.Duration(max(tok.ExpiresIn-300, 60)) * time.Second)

	return c.token, nil
}

// Game is a search result.
type Game struct {
	ID        uint
	Name      string
	Year      int
	Summary   string
	CoverID   string
	Platforms []int // IGDB platform ids
}

type gameJSON struct {
	ID               uint          `json:"id"`
	Name             string        `json:"name"`
	Summary          string        `json:"summary"`
	FirstReleaseDate int64         `json:"first_release_date"`
	Cover            gameJSONCover `json:"cover"`
	Platforms        []int         `json:"platforms"`
}

// gameJSONCover is the Cover part of gameJSON.
type gameJSONCover struct {
	ImageID string `json:"image_id"`
}

// Search returns games matching a name, on one of the platforms when given.
func (c *Client) Search(
	ctx context.Context,
	name string,
	platforms []int,
	limit int,
) ([]Game, error) {
	token, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}

	// Apicalypse: quotes in the search text are escaped.
	q := `search "` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).
		Replace(name) +
		`"; fields name,summary,first_release_date,cover.image_id,platforms; limit ` +
		strconv.Itoa(
			min(max(limit, 1), 50),
		) + ";"

	if len(platforms) > 0 {
		ids := make([]string, len(platforms))
		for i, p := range platforms {
			ids[i] = strconv.Itoa(p)
		}

		q += " where platforms = (" + strings.Join(ids, ",") + ");"
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		APIURL+"/games",
		strings.NewReader(q),
	)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Client-ID", c.ClientID)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))

	if resp.StatusCode == http.StatusUnauthorized {
		c.mu.Lock()

		c.token = ""
		c.mu.Unlock()
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf(
			"igdb: HTTP %d: %s",
			resp.StatusCode,
			strings.TrimSpace(string(body[:min(len(body), 300)])),
		)
	}

	var raw []gameJSON

	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("igdb: %w", err)
	}

	out := make([]Game, 0, len(raw))
	for _, g := range raw {
		year := 0
		if g.FirstReleaseDate > 0 {
			year = time.Unix(g.FirstReleaseDate, 0).UTC().Year()
		}

		out = append(
			out,
			Game{
				ID:        g.ID,
				Name:      g.Name,
				Year:      year,
				Summary:   g.Summary,
				CoverID:   g.Cover.ImageID,
				Platforms: g.Platforms,
			},
		)
	}

	return out, nil
}

// Platforms are IGDB's platform ids of the game systems (games.system).
var Platforms = map[string][]int{
	"nes": {
		18,
		99,
	},
	"snes": {19, 58},
	"n64":  {4},
	"gb":   {33},
	"gbc":  {22},
	"gba":  {24},
	"nds":  {20},
	"vb":   {87},
	"psx": {
		7,
	},
	"psp":     {38},
	"segaMS":  {64},
	"segaSG":  {84},
	"segaMD":  {29},
	"segaGG":  {35},
	"segaCD":  {78},
	"sega32x": {30},
	"segaSaturn": {
		32,
	},
	"atari2600": {59},
	"atari5200": {66},
	"atari7800": {60},
	"lynx":      {61},
	"jaguar":    {62},
	"3do":       {50},
	"arcade": {
		52,
	},
	"pce":      {86, 150},
	"pcfx":     {274},
	"ngp":      {119, 120},
	"ws":       {57, 123},
	"coleco":   {68},
	"amiga":    {16},
	"c64":      {15},
	"dos":      {13},
	"windows":  {6},
	"msx":      {27, 53},
	"vectrex":  {70},
	"odyssey2": {133},
}
