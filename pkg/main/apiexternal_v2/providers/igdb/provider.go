// Package igdb searches IGDB (the game database of Twitch) for games, with
// their platforms, release year and cover. IGDB authenticates with a
// Twitch application: client ID and secret give an app access token
// (client credentials flow), sent with the Client-ID on every request.
package igdb

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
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

	return logger.JoinStrings(
		"https://images.igdb.com/igdb/image/upload/t_cover_big/",
		imageID,
		".jpg",
	)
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

	key := logger.JoinStrings(clientID, "\x00", secret)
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

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		logger.JoinStrings(TokenURL, "?", q.Encode()),
		nil,
	)
	if err != nil {
		return "", err
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		// The URL carries client_id and client_secret.
		return "", logger.RedactURLError(err)
	}
	defer resp.Body.Close()

	var tok struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Message     string `json:"message"`
	}

	derr := json.NewDecoder(resp.Body).Decode(&tok)
	if derr != nil || resp.StatusCode != http.StatusOK || tok.AccessToken == "" {
		if derr != nil {
			return "", fmt.Errorf("igdb: twitch token: HTTP %d: %w", resp.StatusCode, derr)
		}

		return "", fmt.Errorf("igdb: twitch token: HTTP %d %s", resp.StatusCode, tok.Message)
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
	// SystemYear is the year of the first release on the searched
	// platforms (0: no platforms searched or no release date there); later
	// than Year for re-releases (Virtual Console, ports).
	SystemYear int
}

type gameJSON struct {
	ID               uint                   `json:"id"`
	Name             string                 `json:"name"`
	Summary          string                 `json:"summary"`
	FirstReleaseDate int64                  `json:"first_release_date"`
	Cover            gameJSONCover          `json:"cover"`
	Platforms        []int                  `json:"platforms"`
	ReleaseDates     []gameJSONReleaseDates `json:"release_dates"`
}

type gameJSONReleaseDates struct {
	Platform int   `json:"platform"`
	Date     int64 `json:"date"`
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
	body, err := c.query(ctx, "/games", searchQuery(
		name,
		platforms,
		limit,
		"name,summary,first_release_date,cover.image_id,platforms,release_dates.platform,release_dates.date",
	))
	if err != nil {
		return nil, err
	}

	var raw []gameJSON

	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("igdb: %w", err)
	}

	out := make([]Game, 0, len(raw))
	items := raw

	for itemIndex := range items {
		g := items[itemIndex]
		year := 0

		if g.FirstReleaseDate > 0 {
			year = time.Unix(g.FirstReleaseDate, 0).UTC().Year()
		}

		out = append(
			out,
			Game{
				ID:         g.ID,
				Name:       g.Name,
				Year:       year,
				Summary:    g.Summary,
				CoverID:    g.Cover.ImageID,
				Platforms:  g.Platforms,
				SystemYear: systemYear(g, platforms),
			},
		)
	}

	// Games first released on the system before the re-releases of older
	// ones (IGDB lists a 1986 game under Wii U for its Virtual Console
	// release); the search's order within both.
	slices.SortStableFunc(out, func(a, b Game) int {
		return cmp.Compare(rerelease(a), rerelease(b))
	})

	return out, nil
}

// systemYear is the year of a game's first release on one of platforms.
func systemYear(g gameJSON, platforms []int) int {
	var first int64

	items := g.ReleaseDates
	for itemIndex := range items {
		r := items[itemIndex]
		if r.Date > 0 && slices.Contains(platforms, r.Platform) && (first == 0 || r.Date < first) {
			first = r.Date
		}
	}

	if first == 0 {
		return 0
	}

	return time.Unix(first, 0).UTC().Year()
}

// rerelease is 1 for a game that came to the searched system after its first release.
func rerelease(g Game) int {
	if g.SystemYear > g.Year && g.Year > 0 {
		return 1
	}

	return 0
}

// searchQuery is an Apicalypse search of a name with the fields, on one of
// the platforms when given.
func searchQuery(name string, platforms []int, limit int, fields string) string {
	// Quotes in the search text are escaped.
	q := logger.JoinStrings(
		`search "`,
		strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name),
		`"; fields `,
		fields,
		`; limit `,
		strconv.Itoa(min(max(limit, 1), 50)),
		";",
	)

	if len(platforms) > 0 {
		ids := make([]string, len(platforms))
		for platformIndex := range platforms {
			ids[platformIndex] = strconv.Itoa(platforms[platformIndex])
		}

		q = logger.JoinStrings(q, " where platforms = (", logger.JoinStringsSep(ids, ","), ");")
	}

	return q
}

// query posts an Apicalypse query to an endpoint ("/games") and returns
// the answer.
func (c *Client) query(ctx context.Context, endpoint, q string) ([]byte, error) {
	token, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		logger.JoinStrings(APIURL, endpoint),
		strings.NewReader(q),
	)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Client-ID", c.ClientID)
	req.Header.Set("Authorization", logger.JoinStrings("Bearer ", token))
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

	return body, nil
}

// Details is a game with what the detail view shows: genres, the release
// dates by platform and region, and the age ratings.
type Details struct {
	ID         uint
	Name       string
	Summary    string
	CoverID    string
	Platforms  []int
	Genres     []string
	Releases   []Release
	AgeRatings []AgeRating
}

// Release is a release date of a game on a platform in a region
// ("europe", "north_america", "japan", "worldwide", ...).
type Release struct {
	Date     int64 // unix seconds, 0 unknown
	Platform int
	Region   string
}

// AgeRating is a rating of an organization ("PEGI", "ESRB", "USK", ...):
// Rating is its category ("12", "T", ...).
type AgeRating struct {
	Organization string
	Rating       string
}

type detailsJSON struct {
	ID           uint                      `json:"id"`
	Name         string                    `json:"name"`
	Summary      string                    `json:"summary"`
	Cover        gameJSONCover             `json:"cover"`
	Platforms    []int                     `json:"platforms"`
	Genres       []detailsJSONGenres       `json:"genres"`
	ReleaseDates []detailsJSONReleaseDates `json:"release_dates"`
	AgeRatings   []detailsJSONAgeRatings   `json:"age_ratings"`
}

type detailsJSONAgeRatings struct {
	Organization   detailsJSONAgeRatingsOrganization   `json:"organization"`
	RatingCategory detailsJSONAgeRatingsRatingCategory `json:"rating_category"`
}

type detailsJSONReleaseDates struct {
	Date          int64                                `json:"date"`
	Platform      int                                  `json:"platform"`
	ReleaseRegion detailsJSONReleaseDatesReleaseRegion `json:"release_region"`
}

type detailsJSONAgeRatingsRatingCategory struct {
	Rating string `json:"rating"`
}

type detailsJSONAgeRatingsOrganization struct {
	Name string `json:"name"`
}

type detailsJSONReleaseDatesReleaseRegion struct {
	Region string `json:"region"`
}

type detailsJSONGenres struct {
	Name string `json:"name"`
}

// detailFields are the fields of SearchDetails.
const detailFields = "name,summary,cover.image_id,platforms,genres.name," +
	"release_dates.date,release_dates.platform,release_dates.release_region.region," +
	"age_ratings.organization.name,age_ratings.rating_category.rating"

// SearchDetails is Search with the details of each game.
func (c *Client) SearchDetails(
	ctx context.Context,
	name string,
	platforms []int,
	limit int,
) ([]Details, error) {
	body, err := c.query(ctx, "/games", searchQuery(name, platforms, limit, detailFields))
	if err != nil {
		return nil, err
	}

	var raw []detailsJSON

	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("igdb: %w", err)
	}

	out := make([]Details, 0, len(raw))

	for rawIndex := range raw {
		r := &raw[rawIndex]
		d := Details{
			ID:        r.ID,
			Name:      r.Name,
			Summary:   r.Summary,
			CoverID:   r.Cover.ImageID,
			Platforms: r.Platforms,
		}

		items := r.Genres
		for itemIndex := range items {
			g := items[itemIndex]

			d.Genres = append(d.Genres, g.Name)
		}

		rds := r.ReleaseDates
		for rdIndex := range rds {
			rd := rds[rdIndex]

			d.Releases = append(
				d.Releases,
				Release{Date: rd.Date, Platform: rd.Platform, Region: rd.ReleaseRegion.Region},
			)
		}

		values := r.AgeRatings
		for valueIndex := range values {
			a := values[valueIndex]
			if a.Organization.Name != "" && a.RatingCategory.Rating != "" {
				d.AgeRatings = append(
					d.AgeRatings,
					AgeRating{Organization: a.Organization.Name, Rating: a.RatingCategory.Rating},
				)
			}
		}

		out = append(out, d)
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
	// WADs and ScummVM games came out for DOS and the PC (ScummVM's also
	// for the Amiga).
	"doom":    {13, 6},
	"scummvm": {13, 6, 16},
	// Download-only consoles.
	"dreamcast":  {23},
	"gc":         {21},
	"wii":        {5},
	"wiiu":       {41},
	"switch":     {130},
	"n3ds":       {37},
	"ps2":        {8},
	"ps3":        {9},
	"ps4":        {48},
	"ps5":        {167},
	"psvita":     {46},
	"xbox":       {11},
	"xbox360":    {12},
	"xboxone":    {49},
	"xboxseries": {169},
}
