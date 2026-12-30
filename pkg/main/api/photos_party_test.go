package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/gin-gonic/gin"
)

// TestPhotoParty: the party screen lists the albums an account sees and
// gets their pictures, no videos and nobody else's private album.
func TestPhotoParty(t *testing.T) {
	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "bilder", Path: "/data/Bilder"}},
		Media: config.MediaConfig{Pictures: []config.MediaTypeConfig{{
			Name: "Bilder",
			Data: []config.MediaDataConfig{{TemplatePath: "bilder"}},
		}}},
	})
	clearShareCache()
	t.Cleanup(clearShareCache)

	for _, q := range []string{
		`insert into pictures (id, media_group, location, folder, file_size, file_mtime) values
			(1, 'Bilder', '/data/Bilder/a.jpg', '', 1, 1), (2, 'Bilder', '/data/Bilder/b.mp4', '', 1, 1),
			(3, 'Bilder', '/data/Bilder/c.jpg', '', 1, 1)`,
		`insert into picture_albums (id, media_group, username, name, visibility, filter) values
			(1, 'Bilder', 'anna', 'Mine', 'private', ''), (2, 'Bilder', 'anna', 'All', 'group', 'group=Bilder')`,
		"insert into picture_album_items (album_id, picture_id) values (1, 1), (1, 2)",
	} {
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	get := func(user, query string) (int, struct {
		Albums []struct{ ID uint }
		IDs    []uint
	}) {
		w := queryAs(&Session{
			UserID: user, Role: database.RoleUser, Groups: []string{"picture_Bilder"},
		}, HandlePhotoParty, query)

		var d struct {
			Albums []struct{ ID uint }
			IDs    []uint
		}

		_ = json.Unmarshal(w.Body.Bytes(), &d)

		return w.Code, d
	}

	if _, d := get("anna", ""); len(d.Albums) != 2 {
		t.Errorf("anna's albums: %v", d.Albums)
	}

	if _, d := get("bob", ""); len(d.Albums) != 1 || d.Albums[0].ID != 2 {
		t.Errorf("bob's albums: %v", d.Albums)
	}

	if _, d := get("anna", "album=1"); len(d.IDs) != 1 || d.IDs[0] != 1 {
		t.Errorf("the pictures without the video: %v", d.IDs)
	}

	if _, d := get("bob", "album=2"); len(d.IDs) != 2 {
		t.Errorf("the filter album: %v", d.IDs)
	}

	if code, _ := get("bob", "album=1"); code != http.StatusNotFound {
		t.Errorf("anna's private album for bob: %d", code)
	}
}
