package base

import (
	"context"
	"net/http"
)

type userAgentKey struct{}

// WithUserAgent returns ctx carrying ua as the User-Agent for the requests
// made with it: the per-list and per-series user_agent settings, which
// replace the general one (or a scraper's browser string) for that list or
// series only. An empty ua returns ctx unchanged.
func WithUserAgent(ctx context.Context, ua string) context.Context {
	if ua == "" {
		return ctx
	}

	return context.WithValue(ctx, userAgentKey{}, ua)
}

// UserAgentFrom returns the User-Agent set with WithUserAgent, or "".
func UserAgentFrom(ctx context.Context) string {
	ua, _ := ctx.Value(userAgentKey{}).(string)
	return ua
}

// SetUserAgent sets the request's User-Agent: the one its context carries,
// else fallback (left unset when both are empty).
func SetUserAgent(req *http.Request, fallback string) {
	if ua := UserAgentFrom(req.Context()); ua != "" {
		req.Header.Set("User-Agent", ua)
	} else if fallback != "" {
		req.Header.Set("User-Agent", fallback)
	}
}
