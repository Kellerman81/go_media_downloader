package tmdb

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
)

// TestV4Auth: the request token is asked for with the app's token and the
// redirect, and traded for the user's token after the approval.
func TestV4Auth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer apptoken" || r.Method != http.MethodPost {
			http.Error(w, `{"success":false}`, http.StatusUnauthorized)

			return
		}

		var body map[string]string

		_ = json.NewDecoder(r.Body).Decode(&body)

		switch r.URL.Path {
		case "/4/auth/request_token":
			if body["redirect_to"] != "https://me/cb" {
				http.Error(w, "no redirect", http.StatusBadRequest)

				return
			}

			io.WriteString(w, `{"success":true,"request_token":"rt1"}`)
		case "/4/auth/access_token":
			if body["request_token"] != "rt1" {
				http.Error(w, `{"success":false}`, http.StatusUnauthorized)

				return
			}

			io.WriteString(w, `{"success":true,"access_token":"user1","account_id":"acc"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	p := NewProviderWithConfig(base.ClientConfig{BaseURL: srv.URL + "/3"}, "apptoken")

	rt, err := p.V4RequestToken(context.Background(), "https://me/cb")
	if err != nil || rt != "rt1" {
		t.Fatalf("request token %q %v", rt, err)
	}

	access, account, err := p.V4AccessToken(context.Background(), rt)
	if err != nil || access != "user1" || account != "acc" {
		t.Fatalf("access token %q %q %v", access, account, err)
	}

	if _, _, err := p.V4AccessToken(context.Background(), "unapproved"); err == nil {
		t.Error("an unapproved token gave access")
	}

	if got := V4ApproveURL(
		"rt1",
	); got != "https://www.themoviedb.org/auth/access?request_token=rt1" {
		t.Errorf("approve URL %s", got)
	}
}
