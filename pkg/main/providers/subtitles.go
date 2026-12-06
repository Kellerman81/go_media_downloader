package providers

import (
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/opensubtitles"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

var openSubtitles struct {
	sync.Mutex
	key, user, password string
	p                   *opensubtitles.Provider
}

// GetOpenSubtitles is the OpenSubtitles.com client of [general] (nil
// without opensubtitles_api_key); a changed key or login makes a new one.
func GetOpenSubtitles() *opensubtitles.Provider {
	g := config.GetSettingsGeneral()
	if g == nil || g.OpenSubtitlesAPIKey == "" {
		return nil
	}

	openSubtitles.Lock()
	defer openSubtitles.Unlock()

	if openSubtitles.p != nil && openSubtitles.key == g.OpenSubtitlesAPIKey &&
		openSubtitles.user == g.OpenSubtitlesUser && openSubtitles.password == g.OpenSubtitlesPassword {
		return openSubtitles.p
	}

	ua := g.UserAgent
	if ua == "" {
		ua = "GoMediaDownloader v1"
	}

	openSubtitles.key, openSubtitles.user, openSubtitles.password = g.OpenSubtitlesAPIKey, g.OpenSubtitlesUser, g.OpenSubtitlesPassword
	openSubtitles.p = opensubtitles.NewProvider(base.ClientConfig{
		APIKey:                    g.OpenSubtitlesAPIKey,
		Timeout:                   30 * time.Second,
		RateLimitCalls:            1,
		RateLimitSeconds:          1,
		CircuitBreakerThreshold:   5,
		CircuitBreakerTimeout:     5 * time.Minute,
		CircuitBreakerHalfOpenMax: 1,
		UserAgent:                 ua,
	}, g.OpenSubtitlesUser, g.OpenSubtitlesPassword)

	return openSubtitles.p
}
