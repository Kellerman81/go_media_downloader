package api

import (
	"strings"
	"sync"

	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The Get key buttons of the config pages: each opens the page where the
// key of its field is made, in a new tab.

// keyPage is where a key is made: a fixed address, or a page of the
// server whose address another field of the form has.
type keyPage struct {
	URL    string `json:"url,omitempty"`    // with Server: used while that field is empty
	Server string `json:"server,omitempty"` // the field with the server's address
	Path   string `json:"path,omitempty"`   // the page on it; empty: the site's start page
}

// generalKeyPages are the pages of the General fields: the setup wizard's
// links, and those of keys it doesn't ask for or links at a sibling.
var generalKeyPages = sync.OnceValue(func() map[string]keyPage {
	pages := make(map[string]keyPage)

	for i := range wizardServices {
		s := &wizardServices[i]
		// An address field's link is the service's documentation.
		if f := wizardServiceField(*s); f != "" && s.link != "" && !strings.HasSuffix(f, "URL") {
			pages[f] = keyPage{URL: s.link}
		}
	}

	pages["TraktClientSecret"] = pages["TraktClientID"]
	pages["IGDBClientSecret"] = pages["IGDBClientID"]
	pages["ScreenScraperDevPassword"] = pages["ScreenScraperDevID"]
	pages["SpotifyClientID"] = keyPage{URL: "https://developer.spotify.com/dashboard"}
	pages["SpotifyClientSecret"] = pages["SpotifyClientID"]
	pages["OpenSubtitlesAPIKey"] = keyPage{URL: "https://www.opensubtitles.com/en/consumers"}
	pages["ThePornDBAPIKey"] = keyPage{URL: "https://theporndb.net/user/api-tokens"}
	pages["AIImageKey"] = keyPage{URL: "https://platform.openai.com/api-keys"}
	pages["JellyfinToken"] = keyPage{Server: "JellyfinServerURL", Path: jellyfinKeysPath}
	pages["EmbyToken"] = keyPage{Server: "EmbyServerURL", Path: embyKeysPath}

	return pages
})

const (
	jellyfinKeysPath = "/web/#/dashboard/keys"
	embyKeysPath     = "/web/index.html#!/apikeys"
)

// entryKeyPages are the pages of the fields of config entries, by form,
// field and the entry's type ("": every type; configEntryKinds has the
// field with the type).
var entryKeyPages = map[string]map[string]map[string]keyPage{
	"indexers": {
		"Apikey": {"": {Server: "URL"}},
	},
	"lists": {
		"PlexToken": {"": {
			URL: "https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/",
		}},
		"JellyfinToken": {
			"jellyfinwatchlist": {Server: "JellyfinServerURL", Path: jellyfinKeysPath},
			"embywatchlist":     {Server: "JellyfinServerURL", Path: embyKeysPath},
		},
		"APIKey": {
			"radarrlist":    {Server: "URL", Path: "/settings/general"},
			"sonarrlist":    {Server: "URL", Path: "/settings/general"},
			"myanimelist":   {URL: "https://myanimelist.net/apiconfig"},
			"tvdbfavorites": {URL: "https://thetvdb.com/dashboard/account/apikey"},
		},
	},
	"notifications": {
		"Apikey": {
			"pushover":   {URL: "https://pushover.net/apps/build"},
			"gotify":     {Server: "ServerURL", Path: "/#/applications"},
			"pushbullet": {URL: "https://www.pushbullet.com/#settings/account"},
			"telegram":   {URL: "https://t.me/BotFather"},
			"ntfy":       {URL: "https://ntfy.sh/account", Server: "ServerURL", Path: "/account"},
			"join":       {URL: "https://joaoapps.com/join/api/"},
			"prowl":      {URL: "https://www.prowlapp.com/api_settings.php"},
			"pushcut":    {URL: "https://www.pushcut.io/"},
			"pushsafer":  {URL: "https://www.pushsafer.com/dashboard"},
			"simplepush": {URL: "https://simplepush.io/"},
			"mailgun":    {URL: "https://app.mailgun.com/settings/api_security"},
			"sendgrid":   {URL: "https://app.sendgrid.com/settings/api_keys"},
		},
	},
}

// keyPageAddon is the Get key button of a config field; nil when the field
// has no key page. group is "general" or an entry's "lists_0".
func keyPageAddon(group, name string) gomponents.Node {
	var pages map[string]keyPage

	form, _, _ := strings.Cut(group, "_")
	if group == "general" {
		if p, ok := generalKeyPages()[name]; ok {
			pages = map[string]keyPage{"": p}
		}
	} else {
		pages = entryKeyPages[form][name]
	}

	if len(pages) == 0 {
		return nil
	}

	const (
		class = "btn btn-outline-secondary text-nowrap"
		title = "Opens the page where you get this key, in a new tab"
	)

	label := gomponents.Group{
		html.I(html.Class("fa-solid fa-arrow-up-right-from-square me-1")),
		gomponents.Text("Get key"),
	}

	if p, ok := pages[""]; ok && p.Server == "" {
		return html.A(
			html.Class(class),
			html.Href(p.URL),
			html.Target("_blank"),
			html.Rel("noopener noreferrer"),
			html.Title(title),
			label,
		)
	}

	return html.Button(
		html.Type("button"),
		html.Class(class),
		html.Title(title),
		html.Data("key-group", group),
		html.Data("key-type", configEntryKinds[form].field),
		html.Data("key-pages", string(jsonValue(pages))),
		gomponents.Attr("onclick", "gmdGetKey(this)"),
		label,
	)
}

// withKeyPage puts the Get key button after another button of the field.
func withKeyPage(addon gomponents.Node, group, name string) gomponents.Node {
	key := keyPageAddon(group, name)

	switch {
	case key == nil:
		return addon
	case addon == nil:
		return key
	default:
		return gomponents.Group{addon, key}
	}
}

// keyPageScript opens the page of a key that depends on the entry's type
// or its server's address, as they are in the form now.
func keyPageScript() gomponents.Node {
	return html.Script(gomponents.Raw(`function gmdGetKey(btn) {
	var form = btn.closest('form'), group = btn.closest('.form-group');
	function value(field) {
		var el = field && form.querySelector('[name="' + CSS.escape(btn.dataset.keyGroup + '_' + field) + '"]');
		return el ? el.value.trim() : '';
	}
	function say(text) {
		var out = group.querySelector('.gmd-test-result');
		if (!out) { out = document.createElement('div'); out.className = 'gmd-test-result small mt-1'; group.appendChild(out); }
		out.textContent = text;
	}
	var pages = JSON.parse(btn.dataset.keyPages), page = pages[value(btn.dataset.keyType)] || pages[''];
	if (!page) { say('There is no page for a key of this type.'); return; }
	var url = page.url || '', server = value(page.server);
	if (server) {
		try {
			var u = new URL(server);
			if (u.protocol !== 'http:' && u.protocol !== 'https:') { throw new Error(); }
			url = page.path ? u.origin + u.pathname.replace(/\/+$/, '') + page.path
				: u.protocol + '//' + u.host.replace(/^api\./, '') + '/';
		} catch (e) { say('The address must start with http:// or https://.'); return; }
	}
	if (!url) { say('Enter the address of the server first.'); return; }
	say('');
	window.open(url, '_blank', 'noopener,noreferrer');
}`))
}
