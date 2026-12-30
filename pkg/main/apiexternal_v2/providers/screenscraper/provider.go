// Package screenscraper identifies ROM files with ScreenScraper
// (screenscraper.fr) by CRC32, name and size, and returns their box art.
// Its API needs developer credentials (devid, devpassword) and allows more
// with a user account; every answer counts against a daily quota.
package screenscraper

import (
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
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// APIURL is ScreenScraper's API (tests replace it).
var APIURL = "https://api.screenscraper.fr/api2"

// SoftName names this program to ScreenScraper.
const SoftName = "go_media_downloader"

// Credentials are the developer and (optional) user login.
type Credentials struct {
	DevID, DevPassword string
	User, Password     string
}

// Errors of a lookup.
var (
	ErrNotFound      = errors.New("screenscraper: game not found")
	ErrQuota         = errors.New("screenscraper: daily quota or rate limit reached")
	ErrNoCredentials = errors.New("screenscraper: no developer credentials configured")
)

var client = &http.Client{Timeout: 45 * time.Second}

// Game is what ScreenScraper knows about a ROM.
type Game struct {
	ID     uint
	Name   string
	BoxURL string // box art (front), "" none
}

type mediaJSON struct {
	Type   string `json:"type"`
	Region string `json:"region"`
	URL    string `json:"url"`
}

type gameJSON struct {
	ID     json.Number    `json:"id"`
	Noms   []gameJSONNoms `json:"noms"`
	Medias []mediaJSON    `json:"medias"`
}

// gameJSONNoms is the Noms part of gameJSON.
type gameJSONNoms struct {
	Region string `json:"region"`
	Text   string `json:"text"`
}

// regionOrder is the preference for names and box art.
var regionOrder = []string{"eu", "de", "wor", "us", "ss", "jp"}

func regionRank(r string) int {
	if i := slices.Index(regionOrder, r); i >= 0 {
		return i
	}

	return len(regionOrder)
}

// Lookup identifies a ROM: system is ScreenScraper's system id, crc the
// file's CRC32 in hex, name its file name, size its size in bytes.
func Lookup(
	ctx context.Context,
	cred Credentials,
	system int,
	crc, name string,
	size int64,
) (*Game, error) {
	if cred.DevID == "" || cred.DevPassword == "" {
		return nil, ErrNoCredentials
	}

	q := url.Values{
		"devid": {
			cred.DevID,
		},
		"devpassword": {cred.DevPassword},
		"softname":    {SoftName},
		"output":      {"json"},
		"crc": {
			strings.ToUpper(crc),
		},
		"romnom":    {name},
		"romtaille": {strconv.FormatInt(size, 10)},
		"romtype":   {"rom"},
	}
	if system > 0 {
		q.Set("systemeid", strconv.Itoa(system))
	}

	if cred.User != "" {
		q.Set("ssid", cred.User)
		q.Set("sspassword", cred.Password)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		logger.JoinStrings(APIURL, "/jeuInfos.php?", q.Encode()),
		nil,
	)
	if err != nil {
		return nil, err
	}

	resp, err := client.Do(req)
	if err != nil {
		// The URL carries the developer and account passwords.
		return nil, logger.RedactURLError(err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))

	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == 430 || resp.StatusCode == http.StatusRequestHeaderFieldsTooLarge:
		return nil, ErrQuota
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf(
			"screenscraper: HTTP %d: %s",
			resp.StatusCode,
			strings.TrimSpace(string(body[:min(len(body), 200)])),
		)
	}

	type rawResponse struct {
		Jeu gameJSON `json:"jeu"`
	}

	var raw struct {
		Response rawResponse `json:"response"`
	}

	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("screenscraper: %w", err)
	}

	j := raw.Response.Jeu

	id, _ := strconv.ParseUint(j.ID.String(), 10, 64)
	if id == 0 {
		return nil, ErrNotFound
	}

	g := &Game{ID: uint(id)}

	best := len(regionOrder) + 1
	items := j.Noms

	for itemIndex := range items {
		n := items[itemIndex]
		if r := regionRank(n.Region); r < best {
			g.Name, best = n.Text, r
		}
	}

	// Box art, else the title screen.
	kinds := []string{"box-2D", "sstitle", "ss"}
	for kindIndex := range kinds {
		kind := kinds[kindIndex]

		best = len(regionOrder) + 1

		values := j.Medias
		for valueIndex := range values {
			m := values[valueIndex]
			if m.Type != kind || m.URL == "" {
				continue
			}

			if r := regionRank(m.Region); r < best {
				g.BoxURL, best = m.URL, r
			}
		}

		if g.BoxURL != "" {
			break
		}
	}

	return g, nil
}

// Fetch downloads a media URL of a lookup.
func Fetch(ctx context.Context, mediaURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, mediaURL, nil)
	if err != nil {
		return nil, err
	}

	resp, err := client.Do(req)
	if err != nil {
		// The URL carries the developer and account passwords.
		return nil, logger.RedactURLError(err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("screenscraper media: HTTP %d", resp.StatusCode)
	}

	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}

// Systems are ScreenScraper's system ids of the game systems (games.system).
var Systems = map[string]int{
	"segaMD":     1,
	"segaMS":     2,
	"nes":        3,
	"snes":       4,
	"gb":         9,
	"gbc":        10,
	"vb":         11,
	"gba":        12,
	"n64":        14,
	"nds":        15,
	"sega32x":    19,
	"segaCD":     20,
	"segaGG":     21,
	"segaSaturn": 22,
	"ngp":        25,
	"atari2600":  26,
	"jaguar":     27,
	"lynx":       28,
	"3do":        29,
	"pce":        31,
	"atari5200":  40,
	"atari7800":  41,
	"ws":         45,
	"coleco":     48,
	"psx":        57,
	"psp":        61,
	"amiga":      64,
	"c64":        66,
	"pcfx":       72,
	"arcade":     75,
	"vectrex":    102,
	"odyssey2":   104,
	"segaSG":     109,
	"msx":        113,
	"dos":        135,
	"windows":    138,
}

// CheckCredentials asks ScreenScraper for the account behind the
// credentials (ssuserInfos.php): nil when the developer login (and the user
// login, when given) is accepted.
func CheckCredentials(ctx context.Context, cred Credentials) error {
	if cred.DevID == "" || cred.DevPassword == "" {
		return ErrNoCredentials
	}

	q := url.Values{
		"devid":       {cred.DevID},
		"devpassword": {cred.DevPassword},
		"softname":    {SoftName},
		"output":      {"json"},
	}
	if cred.User != "" {
		q.Set("ssid", cred.User)
		q.Set("sspassword", cred.Password)
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		logger.JoinStrings(APIURL, "/ssuserInfos.php?", q.Encode()),
		nil,
	)
	if err != nil {
		return err
	}

	resp, err := client.Do(req)
	if err != nil {
		// The URL carries the developer and account passwords.
		return logger.RedactURLError(err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))

	switch {
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == 430 || resp.StatusCode == http.StatusRequestHeaderFieldsTooLarge:
		return ErrQuota
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("screenscraper: HTTP %d: %s", resp.StatusCode,
			strings.TrimSpace(string(body[:min(len(body), 200)])))
	}

	return nil
}
