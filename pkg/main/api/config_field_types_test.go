package api

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestConfigFieldTypes: fields carry the media types they concern, a media
// group its own type, a list the types of its list type, and the pages the
// "Show settings for" choice.
func TestConfigFieldTypes(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

	paths := renderComponentToString(renderPathsConfig([]config.PathsConfig{{Name: "p"}}, "tok"))
	wants := []string{
		`data-media-types="comic"`, `id="cfgTypeFilter"`,
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(paths, want) {
			t.Errorf("paths page lacks %s", want)
		}
	}

	// The comic extension field's wrapper is marked comic.
	if !regexp.MustCompile(`data-media-types="comic"[^>]*>(?s:.){0,400}?paths_0_AllowedComicExtensions`).
		MatchString(paths) {
		t.Error("AllowedComicExtensions not marked comic")
	}

	media := renderComponentToString(
		renderMediaForm("comics", 0, &config.MediaTypeConfig{Name: "C"}, "tok"),
	)
	if !strings.Contains(media, `data-group-type="comic"`) ||
		!strings.Contains(media, `data-media-types="audiobook"`) {
		t.Error("comic group: type or audible region mark missing")
	}

	lists := renderComponentToString(renderListsConfig([]config.ListsConfig{
		{ListBaseSettings: config.ListBaseSettings{Name: "l", ListType: "imdbcsv"}},
	}, "tok"))
	if !strings.Contains(lists, `data-list-item="" data-media-types="movie"`) ||
		!strings.Contains(lists, `name="lists_0_ListType"`) {
		t.Error("list entry not marked by its list type")
	}

	for name, types := range configFieldTypes {
		ties := strings.Fields(types)
		for tyIndex := range ties {
			ty := ties[tyIndex]
			if !strings.Contains(
				" movie serie music audiobook book comic game picture ",
				" "+ty+" ",
			) {
				t.Errorf("%s: unknown media type %q", name, ty)
			}
		}
	}
}

// TestConfigEntryKinds: every field of the kind maps is on its form and
// carries the kinds that read it, so a misspelt name can't hide nothing.
func TestConfigEntryKinds(t *testing.T) {
	var list config.ListsConfig
	list.Name, list.ListType = "l", "imdbcsv"
	forms := map[string]string{
		"downloader": renderComponentToString(
			renderDownloaderForm(0, &config.DownloaderConfig{Name: "d", DlType: "sabnzbd"}, ""),
		),
		"notifications": renderComponentToString(
			renderNotificationForm(
				0,
				&config.NotificationConfig{Name: "n", NotificationType: "csv"},
				"",
			),
		),
		"lists": renderComponentToString(renderListsForm(0, &list, "")),
	}
	for form, k := range configEntryKinds {
		out := forms[form]
		if out == "" {
			t.Fatalf("no form rendered for %s", form)
		}
		if !strings.Contains(out, `name="`+form+`_0_`+k.field+`"`) {
			t.Errorf("%s: kind field %s not on the form", form, k.field)
		}
		for name, kinds := range k.fields {
			// The input's field wrapper is the last one before it.
			at := strings.Index(out, `for="`+form+`_0_`+name+`"`)
			wrap := strings.LastIndex(out[:max(at, 0)], "data-cfg-field")
			tag, _, _ := strings.Cut(out[max(wrap, 0):], ">")
			if at < 0 || wrap < 0 ||
				!strings.Contains(tag, `data-kinds="`+kinds+`" data-kind-field="`+k.field+`"`) {
				t.Errorf("%s: field %s not on the form or without its kinds", form, name)
			}
		}
	}
}

// TestPathFieldRoles: every setting of the paths form says for which uses
// of the path it is read, and every name of the map is on the form.
func TestPathFieldRoles(t *testing.T) {
	out := renderComponentToString(renderPathsForm(0, &config.PathsConfig{Name: "p"}, ""))

	labels := regexp.MustCompile(`for="paths_0_([A-Za-z]+)"`).FindAllStringSubmatch(out, -1)
	if len(labels) < 30 {
		t.Fatalf("only %d settings found", len(labels))
	}
	seen := map[string]bool{}
	for lIndex := range labels {
		name := labels[lIndex][1]
		if seen[name] {
			continue
		}
		seen[name] = true
		at := strings.Index(out, labels[lIndex][0])
		wrap := strings.LastIndex(out[:at], "data-cfg-field")
		tag, _, _ := strings.Cut(out[max(wrap, 0):], ">")
		if roles := pathFieldRoles[name]; roles == "" ||
			!strings.Contains(tag, `data-path-roles="`+roles+`"`) {
			t.Errorf("%s: no roles on the form (%q)", name, roles)
		}
	}
	for name := range pathFieldRoles {
		if !seen[name] {
			t.Errorf("%s is in pathFieldRoles but not on the form", name)
		}
	}
}
