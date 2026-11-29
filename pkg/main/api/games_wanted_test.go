package api

import (
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
)

// TestGameWantSystems: the Add game dialog offers the systems of the
// group's quality profile (wanted_system), all with an empty list, none
// without a profile.
func TestGameWantSystems(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Quality: []config.QualityConfig{
			{Name: "Retro", WantedSystem: []string{"SNES", "dos"}},
			{Name: "All"},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN"), Games: []config.MediaTypeConfig{
			{
				Name:            "retro",
				TemplateQuality: "Retro",
			},
			{Name: "all", TemplateQuality: "All"},
			{Name: "none"},
		}},
	})

	ids := func(group string) []string {
		var out []string
		for _, s := range gameWantSystems(group) {
			out = append(out, s.ID)
		}

		return out
	}

	if got := ids("retro"); len(got) != 2 || got[0] != "snes" && got[1] != "snes" {
		t.Errorf("retro: %v", got)
	}

	if got := ids("all"); len(got) < 20 || len(got) != len(gameSystemOptions()) {
		t.Errorf("all: %d systems of %d", len(got), len(games.Systems()))
	}

	if got := ids("none"); len(got) != 0 {
		t.Errorf("without a quality profile: %v", got)
	}
}
