package api

import (
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
	"maragu.dev/gomponents"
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
		items := gameWantSystems(group)
		for itemIndex := range items {
			s := items[itemIndex]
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

// TestGameSystemsSorted: the console lists (Add game, Search & Download,
// the quality form) are in alphabetical order.
func TestGameSystemsSorted(t *testing.T) {
	opts := gameSystemOptions()
	if len(opts) < 2 || !slices.IsSortedFunc(opts, func(a, b SelectOption) int {
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	}) {
		t.Errorf("quality form systems not sorted: %v", opts)
	}

	useTestConfig(t, config.MainConfig{
		Quality: []config.QualityConfig{
			{Name: "Games", WantedSystem: []string{"snes", "gba", "n64", "psx", "dos"}},
		},
		Media: config.MediaConfig{
			Movies: mediaGroup("EN"),
			Games:  []config.MediaTypeConfig{{Name: "retro", TemplateQuality: "Games"}},
		},
	})

	systems := gameWantSystems("retro")
	if len(systems) < 3 || !slices.IsSortedFunc(systems, func(a, b games.System) int {
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	}) {
		t.Errorf("wanted systems not sorted: %v", systems)
	}

	// The quality limits the systems: the dialogs say so (admins get the way to change it).
	if note := string(
		translateOutput(
			[]byte(renderComponentToString(gameSystemsNote("retro", adminAccess))),
			"en",
		),
	); !strings.Contains(
		note,
		"retro: only the 5 of",
	) ||
		!strings.Contains(note, `href="/admin/config/quality"`) {
		t.Errorf("note: %s", note)
	}

	// The Add game list: by maker, PS1 named as such.
	html := renderComponentToString(gomponents.Group(gameSystemOptgroups(systems)))
	if !strings.Contains(
		html,
		`<optgroup label="Sony"><option value="psx">PlayStation (PS1)</option></optgroup>`,
	) ||
		!strings.Contains(
			html,
			`<optgroup label="Nintendo"><option value="gba">Game Boy Advance</option><option value="n64">Nintendo 64</option>`,
		) ||
		!strings.Contains(
			html,
			`<optgroup label="Computers"><option value="dos">DOS</option></optgroup>`,
		) ||
		strings.Contains(html, "Other") {
		t.Errorf("add game list: %s", html)
	}
}
