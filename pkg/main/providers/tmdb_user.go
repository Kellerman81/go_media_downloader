package providers

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TMDBUserToken is the TMDB account's authorization (v4 user access token)
// that lets the app change the account's lists. It is kept next to the
// config (tmdb_token.json), like Trakt's.
type TMDBUserToken struct {
	AccessToken string `json:"access_token"`
	AccountID   string `json:"account_id"`
}

func tmdbTokenPath() string { return filepath.Join(config.GetConfigDir(), "tmdb_token.json") }

// GetTMDBUserToken is the stored authorization; nil when there is none.
func GetTMDBUserToken() *TMDBUserToken {
	b, err := os.ReadFile(tmdbTokenPath())
	if err != nil {
		return nil
	}

	var t TMDBUserToken

	if json.Unmarshal(b, &t) != nil || t.AccessToken == "" {
		return nil
	}

	return &t
}

// SaveTMDBUserToken stores the authorization (readable by the app only).
func SaveTMDBUserToken(t *TMDBUserToken) error {
	b, err := json.Marshal(t) //nolint:gosec // the token file is written with 0600
	if err != nil {
		return err
	}

	return os.WriteFile(tmdbTokenPath(), b, 0o600)
}

// DeleteTMDBUserToken removes the authorization.
func DeleteTMDBUserToken() error {
	if err := os.Remove(tmdbTokenPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}

	return nil
}
