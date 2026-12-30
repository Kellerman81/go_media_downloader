package api

import (
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestKeyPages: every key page belongs to a field of its form, has an
// address, and names existing fields and types.
func TestKeyPages(t *testing.T) {
	check := func(name string, form reflect.Type, field string, p keyPage) {
		t.Helper()

		if _, ok := form.FieldByName(field); !ok {
			t.Errorf("%s: no such field", name)
		}

		if p.Server != "" {
			if _, ok := form.FieldByName(p.Server); !ok {
				t.Errorf("%s: no field %s", name, p.Server)
			}
		}

		if u, err := url.Parse(p.URL); p.Server == "" && (err != nil || u.Scheme != "https") {
			t.Errorf("%s: address %q", name, p.URL)
		}
	}

	general := reflect.TypeFor[config.GeneralConfig]()
	for field, p := range generalKeyPages() {
		check(field, general, field, p)
	}

	forms := map[string]reflect.Type{
		"indexers":      reflect.TypeFor[config.IndexersConfig](),
		"lists":         reflect.TypeFor[config.ListsConfig](),
		"notifications": reflect.TypeFor[config.NotificationConfig](),
	}
	for form, fields := range entryKeyPages {
		for field, pages := range fields {
			for typ, p := range pages {
				check(form+"."+field+"."+typ, forms[form], field, p)

				if kinds := strings.Fields(configEntryKinds[form].fields[field]); typ != "" && !slices.Contains(kinds, typ) {
					t.Errorf("%s.%s: no type %s", form, field, typ)
				}
			}
		}
	}

	// Every key of the General page has a button, except these.
	without := []string{"GoodreadsAPIKey", "WebAPIKey"}

	fields := reflect.VisibleFields(general)
	for i := range fields {
		name := fields[i].Name
		isKey := strings.HasSuffix(name, "Key") || strings.HasSuffix(name, "Token") ||
			strings.HasSuffix(name, "ClientID") || strings.HasSuffix(name, "ClientSecret")

		if _, ok := generalKeyPages()[name]; isKey && !ok && !slices.Contains(without, name) {
			t.Errorf("%s has no key page", name)
		}
	}
}

func TestKeyPageAddon(t *testing.T) {
	render := func(group, name string) string {
		return renderComponentToString(renderFormGroup(group, nil, nil, name, "password", "", nil))
	}

	if s := render("general", "OmdbAPIKey"); !strings.Contains(s, "gmdTestSetting") ||
		!strings.Contains(s, `href="https://www.omdbapi.com/apikey.aspx" target="_blank"`) {
		t.Errorf("OMDb: %s", s)
	}

	if s := render("notifications_3", "Apikey"); !strings.Contains(s, `data-key-group="notifications_3"`) ||
		!strings.Contains(s, `data-key-type="NotificationType"`) {
		t.Errorf("notification: %s", s)
	}

	if s := render("general", "GoodreadsAPIKey") + render("downloader_0", "Password"); strings.Contains(s, "Get key") {
		t.Errorf("a button without a page: %s", s)
	}
}
