package main

import (
	"net/http"
	"testing"
)

func TestPlexWatchlistAndToken(t *testing.T) {
	m := newTestMock(t)

	if w := call(t, m, http.MethodGet, "http://plex.mock:32400/identity", ""); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: status %d", w.Code)
	}

	if w := call(t, m, http.MethodPut, "https://discover.provider.plex.tv/actions/removeFromWatchlist?ratingKey=mock770002&X-Plex-Token=t", ""); w.Code != http.StatusOK {
		t.Fatalf("remove: status %d", w.Code)
	}
	if w := call(t, m, http.MethodPut, "https://discover.provider.plex.tv/actions/addToWatchlist?ratingKey=mock1&X-Plex-Token=t", ""); w.Code != http.StatusNotFound {
		t.Fatalf("unknown id: status %d", w.Code)
	}

	var list struct {
		MediaContainer struct {
			Metadata []struct {
				Title string `json:"title"`
			}
		}
	}
	decode(t, call(t, m, http.MethodGet, "http://box2.plex.mock:32400/playlists/all?type=15&X-Plex-Token=t", ""), &list)
	if len(list.MediaContainer.Metadata) != 1 || list.MediaContainer.Metadata[0].Title != "Breaking Stubs" {
		t.Fatalf("watchlist = %+v", list)
	}
}

func TestJellyfinPagingAndServers(t *testing.T) {
	m := newTestMock(t)

	var page struct {
		Items []struct{ Id string }
		Total int `json:"TotalRecordCount"`
	}
	decode(t, call(t, m, http.MethodGet, "http://jellyfin.mock:8096/Items?IncludeItemTypes=Episode&StartIndex=30&Limit=500&api_key=k", ""), &page)
	if page.Total != 39 || len(page.Items) != 9 {
		t.Fatalf("page = %d of %d", len(page.Items), page.Total)
	}

	// Jellyfin and Emby keep their own state.
	if w := call(t, m, http.MethodPost, "http://emby.mock:8096/Users/u1/PlayedItems/m770003?api_key=k", ""); w.Code != http.StatusOK {
		t.Fatalf("mark played: status %d", w.Code)
	}
	s := m.mediaSnapshot()
	if !s["emby"].Played["m770003"] || s["jellyfin"] != nil && s["jellyfin"].Played["m770003"] {
		t.Fatalf("state = %+v", s)
	}

	if w := call(t, m, http.MethodGet, "http://jellyfin.mock:8096/Users?api_key=", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("no key: status %d", w.Code)
	}
}
