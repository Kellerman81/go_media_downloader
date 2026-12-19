package base

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestContextUserAgent(t *testing.T) {
	var got string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("User-Agent")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	bc := NewBaseClient(ClientConfig{Name: "t", BaseURL: srv.URL, UserAgent: "general/1.0"})
	noop := func(*http.Response) error { return nil }

	if err := bc.MakeRequest(
		context.Background(),
		http.MethodGet,
		"/",
		nil,
		nil,
		noop,
	); err != nil {
		t.Fatal(err)
	}

	if got != "general/1.0" {
		t.Errorf("without override: User-Agent = %q, want general/1.0", got)
	}

	ctx := WithUserAgent(context.Background(), "list/2.0")
	if err := bc.MakeRequest(ctx, http.MethodGet, "/", nil, nil, noop); err != nil {
		t.Fatal(err)
	}

	if got != "list/2.0" {
		t.Errorf("with override: User-Agent = %q, want list/2.0", got)
	}

	if WithUserAgent(context.Background(), "") != context.Background() {
		t.Error("an empty user agent must leave the context unchanged")
	}

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	SetUserAgent(req, "Mozilla/5.0")

	if ua := req.Header.Get("User-Agent"); ua != "list/2.0" {
		t.Errorf("SetUserAgent with override = %q, want list/2.0", ua)
	}

	req, _ = http.NewRequestWithContext(context.Background(), http.MethodGet, srv.URL, nil)
	SetUserAgent(req, "Mozilla/5.0")

	if ua := req.Header.Get("User-Agent"); ua != "Mozilla/5.0" {
		t.Errorf("SetUserAgent fallback = %q, want Mozilla/5.0", ua)
	}
}
