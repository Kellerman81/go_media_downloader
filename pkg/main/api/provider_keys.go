package api

import (
	"cmp"
	"context"
	"crypto/rand"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tmdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// provider_keys.go is the key setup on the TMDB and Trakt authentication
// pages: how to get the keys, fields to enter them, a live check, saving.

const (
	tmdbAuthPath      = "/admin/tmdbauth"
	traktAuthPath     = "/admin/traktauth"
	traktCallbackPath = "/admin/traktauth/callback"
	tmdbKeysURL       = "https://www.themoviedb.org/settings/api"
	traktAppsURL      = "https://app.trakt.tv/settings/apps"
)

// authNotice is the message on top of an authentication page.
type authNotice struct {
	text, kind string // kind: an alert class (info, success, warning, danger)
}

func (n authNotice) node() gomponents.Node {
	if n.text == "" {
		return nil
	}

	return html.Div(
		html.Class(logger.JoinStrings("alert alert-", cmp.Or(n.kind, "info"))),
		gomponents.Text(n.text),
	)
}

// authNoticeOf reads the message a redirect brought along.
func authNoticeOf(c *gin.Context) authNotice {
	n := authNotice{text: c.Query("msg")}

	switch kind := c.Query("kind"); kind {
	case "success", "warning", "danger":
		n.kind = kind
	}

	return n
}

// authRedirect shows the page again with a message.
func authRedirect(c *gin.Context, path string, n authNotice) {
	c.Redirect(
		http.StatusSeeOther,
		logger.JoinStrings(path, "?kind=", n.kind, "&msg=", url.QueryEscape(n.text)),
	)
}

// keyField is an input of the key setup. A saved secret isn't sent to the
// page: it says so, and an empty input keeps it.
type keyField struct {
	name, label, value, help string
	secret, saved            bool
}

// keySetup is the "get and enter the keys" card of an authentication page.
type keySetup struct {
	path, title, csrf string
	done              bool // the keys are there: the card starts folded
	steps             []gomponents.Node
	fields            []keyField
}

func (k *keySetup) node() gomponents.Node {
	steps := make([]gomponents.Node, 0, len(k.steps))
	for i := range k.steps {
		steps = append(steps, html.Li(html.Class("mb-1"), k.steps[i]))
	}

	inputs := make([]gomponents.Node, 0, len(k.fields))
	for i := range k.fields {
		f := &k.fields[i]

		typ, placeholder := "text", ""
		if f.secret {
			typ = "password"
			if f.saved {
				placeholder = "saved - leave empty to keep it"
			}
		}

		inputs = append(inputs, html.Div(
			html.Class("mb-3"),
			html.Label(html.Class("form-label"), html.For(f.name), gomponents.Text(f.label)),
			html.Input(
				html.Type(typ),
				html.Class("form-control font-monospace"),
				html.ID(f.name),
				html.Name(f.name),
				html.Value(f.value),
				html.Placeholder(placeholder),
				gomponents.Attr("autocomplete", "off"),
				gomponents.Attr("spellcheck", "false"),
			),
			gomponents.If(
				f.help != "",
				html.Div(html.Class("form-text"), gomponents.Text(f.help)),
			),
		))
	}

	return html.Details(
		html.Class("card border-0 shadow-sm mb-4"),
		gomponents.If(!k.done, gomponents.Attr("open")),
		html.Summary(
			html.Class("card-header fw-bold"),
			gomponents.Text(k.title),
			html.Span(
				html.Class(map[bool]string{true: "badge bg-success ms-2", false: "badge bg-danger ms-2"}[k.done]),
				gomponents.Text(map[bool]string{true: "Saved", false: "Missing"}[k.done]),
			),
		),
		html.Div(
			html.Class("card-body"),
			html.Ol(gomponents.Group(steps)),
			html.Form(
				html.Method("post"),
				html.Action(k.path),
				html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(k.csrf)),
				html.Input(html.Type("hidden"), html.Name("action"), html.Value("save_keys")),
				gomponents.Group(inputs),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-primary me-2"),
					gomponents.Text("Check and save"),
				),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-outline-secondary"),
					html.Name("unchecked"),
					html.Value("1"),
					gomponents.Text("Save without checking"),
				),
			),
		),
	)
}

// authStatus is whether an authorization works: the badge and the reason.
type authStatus struct {
	ok          bool
	badge, text string
}

func (s authStatus) node() gomponents.Node {
	class, icon, text := "badge bg-danger me-2", "fas fa-times me-1", "text-danger"
	if s.ok {
		class, icon, text = "badge bg-success me-2", "fas fa-check me-1", "text-success"
	}

	return html.Div(
		html.Class("mb-3"),
		html.Span(html.Class(class), html.I(html.Class(icon)), gomponents.Text(s.badge)),
		html.Span(html.Class(text), gomponents.Text(s.text)),
	)
}

// authCheckTimeout bounds what opening an authentication page waits for the
// service.
const authCheckTimeout = 6 * time.Second

// checkAuthorization asks the service whether it still takes the user's
// token. Only a refusal counts against it, not an unreachable service.
func checkAuthorization(
	ctx context.Context,
	address string,
	headers map[string]string,
	works string,
) authStatus {
	ok, msg := wizardHTTPCheck(ctx, address, headers, nil)

	switch {
	case ok:
		return authStatus{true, "Authenticated", works}
	case strings.HasPrefix(msg, "rejected"):
		return authStatus{false, "Refused", "The stored authorization is no longer accepted: authorize again in step 2."}
	default:
		return authStatus{
			true, "Authenticated",
			logger.JoinStrings("The stored authorization could not be checked now: ", msg),
		}
	}
}

func keyLink(address, text string) gomponents.Node {
	return html.A(
		html.Href(address),
		html.Target("_blank"),
		html.Rel("noopener"),
		gomponents.Text(text),
	)
}

// checkProviderKey asks the service whether it takes the key, with the
// setup wizard's test of it.
func checkProviderKey(ctx context.Context, service, value string) (bool, string) {
	for i := range wizardServices {
		if wizardServices[i].key == service {
			return wizardServices[i].test(ctx, func(string) string { return value })
		}
	}

	return false, "no check for this key"
}

// saveProviderKeys changes the general settings and has the providers use
// them at once.
func saveProviderKeys(change func(g *config.GeneralConfig)) error {
	updated := *config.GetSettingsGeneral()

	change(&updated)

	if err := config.UpdateCfgEntryAny(&updated); err != nil {
		return err
	}

	providers.ReloadGeneralProviders()

	return nil
}

// cleanKey trims a pasted key, also of the "Bearer " it is sent with.
func cleanKey(raw string) string {
	key := strings.TrimSpace(raw)
	if logger.HasPrefixI(key, "Bearer ") {
		key = strings.TrimSpace(key[len("Bearer "):])
	}

	return key
}

// ---- TMDB ----

// tmdbKeySetup is the key card of the TMDB page; entered is a value that
// wasn't accepted, to correct it.
func tmdbKeySetup(csrf, entered string) *keySetup {
	key := config.GetSettingsGeneral().TheMovieDBApiKey

	return &keySetup{
		path:  tmdbAuthPath,
		title: "Step 1: TMDB API Read Access Token",
		csrf:  csrf,
		done:  tmdb.IsReadAccessToken(key) && entered == "",
		steps: []gomponents.Node{
			gomponents.Group{
				gomponents.Text("Sign in at themoviedb.org (an account is free) and open "),
				keyLink(tmdbKeysURL, "Settings → API"),
				gomponents.Text(". TMDB recommends a desktop browser for this."),
			},
			gomponents.Text(
				"The first time, request an API key there: accept the terms and describe your use (private, a media library at home).",
			),
			gomponents.Group{
				gomponents.Text("Copy the "),
				html.Strong(gomponents.Text("API Read Access Token")),
				gomponents.Text(
					" (the long one, it starts with eyJ) and paste it here. The short API Key is enough for movie data, but not to change lists.",
				),
			},
		},
		fields: []keyField{{
			name:   "tmdb_key",
			label:  "API Read Access Token",
			value:  entered,
			secret: true,
			saved:  key != "",
			help:   "Saved as themoviedb_apikey in the General configuration.",
		}},
	}
}

// tmdbAuthStatus is whether the stored approval of the TMDB account works.
func tmdbAuthStatus(c context.Context) authStatus {
	token := providers.GetTMDBUserToken()
	if token == nil {
		return authStatus{false, "Not authenticated", "Your TMDB lists can't be changed."}
	}

	ctx, cancel := context.WithTimeout(c, authCheckTimeout)
	defer cancel()

	return checkAuthorization(
		ctx,
		logger.JoinStrings("https://api.themoviedb.org/4/account/", url.PathEscape(token.AccountID), "/lists"),
		map[string]string{"Authorization": logger.JoinStrings("Bearer ", token.AccessToken)},
		logger.JoinStrings("TMDB accepts the stored authorization (account ", token.AccountID, ")."),
	)
}

// handleSaveTMDBKey checks and saves the entered token.
func handleSaveTMDBKey(c *gin.Context) {
	key := cleanKey(c.PostForm("tmdb_key"))
	if key == "" {
		key = config.GetSettingsGeneral().TheMovieDBApiKey
	}

	if key == "" {
		authRedirect(c, tmdbAuthPath, authNotice{"Enter the API Read Access Token first.", "warning"})

		return
	}

	if c.PostForm("unchecked") == "" {
		if ok, msg := checkProviderKey(c.Request.Context(), "tmdb", key); !ok {
			sendTMDBAuthPage(c, authNotice{
				logger.JoinStrings("Not saved. TMDB's answer: ", msg), "danger",
			}, key)

			return
		}
	}

	if err := saveProviderKeys(func(g *config.GeneralConfig) { g.TheMovieDBApiKey = key }); err != nil {
		sendTMDBAuthPage(c, authNotice{
			logger.JoinStrings("Not saved: ", err.Error()), "danger",
		}, key)

		return
	}

	if !tmdb.IsReadAccessToken(key) {
		authRedirect(c, tmdbAuthPath, authNotice{
			"Saved. This is the short API Key: movie data works with it, but to change your TMDB lists enter the API Read Access Token.",
			"warning",
		})

		return
	}

	authRedirect(c, tmdbAuthPath, authNotice{"Saved. Now authorize with TMDB in step 2.", "success"})
}

// ---- Trakt ----

// traktKeys are the entered or saved settings of the Trakt app.
type traktKeys struct {
	id, secret, redirect string
}

// traktReady reports whether the Trakt app's settings are there.
func traktReady() bool {
	g := config.GetSettingsGeneral()

	return g.TraktClientID != "" && g.TraktClientSecret != "" && g.TraktRedirectUrl != ""
}

// traktAuthStatus is whether the stored Trakt token works. An expired one is
// renewed here, as its next use would.
func traktAuthStatus(c context.Context) authStatus {
	token := traktToken()

	switch {
	case token == nil || token.AccessToken == "":
		return authStatus{false, "Not authenticated", "Your Trakt lists and history can't be used."}
	case !traktReady():
		return authStatus{
			false, "Not working",
			"A token is stored, but the Trakt application it belongs to is missing: enter its client ID, client secret and redirect address in step 1.",
		}
	}

	ctx, cancel := context.WithTimeout(c, authCheckTimeout)
	defer cancel()

	if !token.IsValid() {
		if err := providers.GetTrakt().EnsureValidToken(ctx); err != nil {
			return authStatus{
				false, "Expired",
				logger.JoinStrings("The token could not be renewed: ", err.Error(),
					" Authorize again in step 2."),
			}
		}

		token = traktToken()
	}

	return checkAuthorization(ctx, "https://api.trakt.tv/users/settings", map[string]string{
		"trakt-api-version": "2",
		"trakt-api-key":     config.GetSettingsGeneral().TraktClientID,
		"Authorization":     logger.JoinStrings("Bearer ", token.AccessToken),
	}, "Trakt accepts the stored authorization.")
}

// traktKeySetup is the key card of the Trakt page; callback is this
// server's address Trakt can send the browser back to, entered are values
// that weren't accepted.
func traktKeySetup(csrf, callback string, entered *traktKeys) *keySetup {
	g := config.GetSettingsGeneral()

	show := traktKeys{id: g.TraktClientID, redirect: g.TraktRedirectUrl}
	if entered != nil {
		show = *entered
	}

	// Without an app yet, its redirect address is still free to choose.
	if show.redirect == "" || (entered == nil && g.TraktClientID == "") {
		show.redirect = callback
	}

	return &keySetup{
		path:  traktAuthPath,
		title: "Step 1: Trakt app (client ID and secret)",
		csrf:  csrf,
		done:  traktReady() && entered == nil,
		steps: []gomponents.Node{
			gomponents.Group{
				gomponents.Text("Sign in at Trakt and open "),
				keyLink(traktAppsURL, "Settings → Apps"),
				gomponents.Text(
					". Trakt may ask for a paid account (Trakt VIP) for API access.",
				),
			},
			gomponents.Group{
				gomponents.Text(
					"Create an application: any name, and as redirect address (redirect URI) exactly ",
				),
				html.Code(html.Class("user-select-all"), gomponents.Text(callback)),
				gomponents.Text(
					". Trakt then sends you back here and the authorization is stored by itself.",
				),
			},
			gomponents.Text(
				"Copy the application's client ID and client secret into the fields here.",
			),
		},
		fields: []keyField{
			{
				name:  "trakt_client_id",
				label: "Client ID",
				value: show.id,
			},
			{
				name:   "trakt_client_secret",
				label:  "Client secret",
				value:  show.secret,
				secret: true,
				saved:  g.TraktClientSecret != "",
				help:   "Trakt checks it when you authorize in step 2.",
			},
			{
				name:  "trakt_redirect_url",
				label: "Redirect address",
				value: show.redirect,
				help:  "Must be the same as in the Trakt application. With another address than the one above (e.g. http://localhost:9090) you copy the code from the browser's address bar in step 3.",
			},
		},
	}
}

// handleSaveTraktKeys checks and saves the Trakt app's settings.
func handleSaveTraktKeys(c *gin.Context) {
	old := config.GetSettingsGeneral()
	k := traktKeys{
		id:       strings.TrimSpace(c.PostForm("trakt_client_id")),
		secret:   strings.TrimSpace(c.PostForm("trakt_client_secret")),
		redirect: strings.TrimSpace(c.PostForm("trakt_redirect_url")),
	}
	fail := func(msg string) { sendTraktAuthPage(c, authNotice{msg, "danger"}, &k) }

	secret := k.secret
	if secret == "" && k.id == old.TraktClientID {
		secret = old.TraktClientSecret
	}

	if k.id == "" || secret == "" {
		fail("Not saved: enter the client ID and the client secret.")

		return
	}

	if u, err := url.Parse(k.redirect); err != nil || u.Scheme == "" {
		fail("Not saved: the redirect address must be a full address, as in the Trakt application.")

		return
	}

	if c.PostForm("unchecked") == "" {
		if ok, msg := checkProviderKey(c.Request.Context(), "traktid", k.id); !ok {
			fail(logger.JoinStrings("Not saved. Trakt's answer to the client ID: ", msg))

			return
		}
	}

	newApp := k.id != old.TraktClientID && traktToken() != nil

	err := saveProviderKeys(func(g *config.GeneralConfig) {
		g.TraktClientID, g.TraktClientSecret, g.TraktRedirectUrl = k.id, secret, k.redirect
	})
	if err != nil {
		fail(logger.JoinStrings("Not saved: ", err.Error()))

		return
	}

	msg := "Saved. Now authorize with Trakt in step 2."
	if newApp {
		msg = "Saved. The stored authorization belongs to the previous Trakt application: authorize again in step 2."
	}

	authRedirect(c, traktAuthPath, authNotice{msg, "success"})
}

// traktPending is the state of the authorization that was started last:
// the callback takes a code only with it.
var traktPending struct {
	sync.Mutex

	state string
	at    time.Time
}

// traktPendingTTL is how long an approval may take.
const traktPendingTTL = 15 * time.Minute

// traktNewState starts an authorization.
func traktNewState() string {
	traktPending.Lock()
	defer traktPending.Unlock()

	traktPending.state, traktPending.at = rand.Text(), time.Now()

	return traktPending.state
}

// traktTakeState reports whether state is the pending one, which it ends.
func traktTakeState(state *string) bool {
	traktPending.Lock()
	defer traktPending.Unlock()

	if *state == "" || *state != traktPending.state || time.Since(traktPending.at) > traktPendingTTL {
		return false
	}

	traktPending.state = ""

	return true
}

// HandleTraktAuthCallback is where Trakt sends the browser after the
// approval (/admin/traktauth/callback) when the app's redirect address is
// this server's.
func HandleTraktAuthCallback(c *gin.Context) {
	state, code := c.Query("state"), c.Query("code")

	switch {
	case !traktTakeState(&state):
		authRedirect(c, traktAuthPath, authNotice{
			"No approval was pending: get a new authorization URL in step 2.", "warning",
		})
	case code == "":
		authRedirect(c, traktAuthPath, authNotice{"Trakt was not authorized.", "warning"})
	default:
		if token, err := traktExchangeCode(c.Request.Context(), code); err != nil {
			authRedirect(c, traktAuthPath, authNotice{
				logger.JoinStrings("Trakt refused the authorization: ", err.Error(),
					" (check the client secret and the redirect address in step 1)"), "danger",
			})
		} else if token == nil || token.AccessToken == "" {
			authRedirect(c, traktAuthPath, authNotice{"Trakt sent no token.", "danger"})
		} else {
			authRedirect(c, traktAuthPath, authNotice{"Trakt is authorized.", "success"})
		}
	}
}

// traktCodeOf is the code of what was pasted: the code itself, or the
// whole address Trakt sent the browser to.
func traktCodeOf(raw string) string {
	code := strings.TrimSpace(raw)
	if u, err := url.Parse(code); err == nil {
		if q := u.Query().Get("code"); q != "" {
			return q
		}
	}

	return code
}
