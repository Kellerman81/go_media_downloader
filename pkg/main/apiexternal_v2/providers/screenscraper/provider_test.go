package screenscraper

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLookup(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()

		switch {
		case q.Get("devid") != "dev" || q.Get("softname") != SoftName:
			http.Error(w, "Erreur de login", http.StatusForbidden)
		case q.Get("crc") == "QUOTA00":
			http.Error(w, "quota", 430)
		case q.Get("crc") != "B19ED489" || q.Get("systemeid") != "4" || q.Get("ssid") != "me":
			http.Error(w, "Erreur : Rom/Iso/Dossier non trouvée !", http.StatusNotFound)
		default:
			_, _ = io.WriteString(
				w,
				`{"response":{"jeu":{"id":"1234","noms":[{"region":"us","text":"Super Mario World"},{"region":"eu","text":"Super Mario World EU"}],
				"medias":[{"type":"ss","region":"wor","url":"http://x/ss"},{"type":"box-2D","region":"us","url":"http://x/box-us"},{"type":"box-2D","region":"eu","url":"http://x/box-eu"}]}}}`,
			)
		}
	}))
	defer srv.Close()

	APIURL = srv.URL

	cred := Credentials{DevID: "dev", DevPassword: "pw", User: "me", Password: "x"}

	g, err := Lookup(
		context.Background(),
		cred,
		4,
		"b19ed489",
		"Super Mario World (USA).sfc",
		524288,
	)
	if err != nil || g.ID != 1234 || g.Name != "Super Mario World EU" ||
		g.BoxURL != "http://x/box-eu" {
		t.Fatalf("lookup: %+v %v", g, err)
	}

	if _, err := Lookup(context.Background(), cred, 4, "00000000", "x.sfc", 1); err != ErrNotFound {
		t.Errorf("unknown rom: %v", err)
	}

	if _, err := Lookup(context.Background(), cred, 4, "QUOTA00", "x.sfc", 1); err != ErrQuota {
		t.Errorf("quota: %v", err)
	}

	if _, err := Lookup(
		context.Background(),
		Credentials{},
		4,
		"b19ed489",
		"x",
		1,
	); err != ErrNoCredentials {
		t.Errorf("without credentials: %v", err)
	}
}
