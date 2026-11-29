package api

import (
	"net/url"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
)

// TestPhotoFacetsRoots: a group's root folders are albums as a whole (the
// pictures right in a root have no album of their own); an account with a
// share sees only the roots it was given whole, and the albums of the
// folders shared to it.
func TestPhotoFacetsRoots(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{
			{Name: "bilder", Path: "/data/Bilder"},
			{Name: "balkan", Path: "/data/Balkan"},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}, {TemplatePath: "balkan"}},
		}}},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	if err := database.ExecNErr(
		`insert into pictures (media_group, location, folder, file_size, file_mtime) values
		('Bilder', '/data/Bilder/Norwegen/a.jpg', 'Norwegen', 1, 1),
		('Bilder', '/data/Bilder/Privat/b.jpg', 'Privat', 1, 1),
		('Bilder', '/data/Balkan/c.jpg', '', 1, 1),
		('Bilder', '/data/Balkan/d.jpg', '', 1, 1)`,
	); err != nil {
		t.Fatal(err)
	}

	albums := func(acc *userAccess) string {
		q := photoQueryOf(url.Values{"group": {"Bilder"}})
		q.limitTo(acc)

		var out []string
		for _, f := range photoFacets(q)["folder"] {
			out = append(out, f.Value+":"+string(rune('0'+f.Count)))
		}

		return strings.Join(out, ",")
	}

	admin := &userAccess{Name: "a", Role: database.RoleAdmin}
	if got := albums(admin); got != "/data/Bilder:2,/data/Balkan:2,Norwegen:1,Privat:1" {
		t.Errorf("admin: %s", got)
	}

	tiger := &userAccess{Name: "tiger", Role: database.RoleUser, Shares: []database.AccountShare{
		{
			Username:   "tiger",
			MediaGroup: "picture_Bilder",
			Kind:       "folder",
			Value:      "/data/Bilder/Norwegen",
		},
		{Username: "tiger", MediaGroup: "picture_Bilder", Kind: "folder", Value: "/data/Balkan"},
	}}
	if got := albums(tiger); got != "/data/Balkan:2,Norwegen:1" {
		t.Errorf("share: %s", got)
	}
}
