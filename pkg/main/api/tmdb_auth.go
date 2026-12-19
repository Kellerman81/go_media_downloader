package api

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/providers/tmdb"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// TMDB authorization (/admin/tmdbauth): lists whose list_sync exports to a
// TMDB list change it in the name of the TMDB account that approved the
// app. Start asks TMDB for a request token and sends the browser to TMDB
// to approve it; TMDB sends it back to the callback, which trades it for
// the account's token (providers.SaveTMDBUserToken).

// tmdbPending is the request token being approved (one at a time).
var tmdbPending struct {
	sync.Mutex

	token string
	at    time.Time
}

// tmdbPendingTTL is how long an approval may take.
const tmdbPendingTTL = 15 * time.Minute

func adminPageTMDBAuth(c *gin.Context) {
	var buf strings.Builder

	_ = page(c,
		"TMDB Authentication",
		false,
		false,
		true,
		renderTMDBAuthPage(getCSRFToken(c), c.Query("msg")),
	).
		Render(&buf)

	c.Header("Content-Type", "text/html")
	c.String(http.StatusOK, buf.String())
}

func renderTMDBAuthPage(csrf, msg string) gomponents.Node {
	token := providers.GetTMDBUserToken()

	form := func(action, label, class string) gomponents.Node {
		return html.Form(
			html.Method("post"),
			html.Action("/admin/tmdbauth"),
			html.Class("d-inline me-2"),
			html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(csrf)),
			html.Input(html.Type("hidden"), html.Name("action"), html.Value(action)),
			html.Button(html.Type("submit"), html.Class(logger.JoinStrings("btn ", class)), gomponents.Text(label)),
		)
	}

	status := html.Span(html.Class("badge bg-danger"), gomponents.Text("Not authorized"))
	if token != nil {
		status = html.Span(
			html.Class("badge bg-success"),
			gomponents.Text(logger.JoinStrings("Authorized (account ", token.AccountID, ")")),
		)
	}

	return html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-key",
			"TMDB Authentication",
			"Lists whose list_sync is export or both add the titles of their media list to a TMDB list of your account. TMDB asks you once to approve the app; the approval is kept in tmdb_token.json next to the config.",
		),
		gomponents.If(msg != "", html.Div(html.Class("alert alert-info"), gomponents.Text(msg))),
		html.Div(
			html.Class("card border-0 shadow-sm"),
			html.Div(
				html.Class("card-body"),
				html.P(gomponents.Text("Status: "), status),
				html.P(
					html.Class("small text-muted"),
					gomponents.Text(
						"Needs the TMDB API Read Access Token as themoviedb_apikey (General configuration). The TMDB list to sync is the first tmdb_list of the list.",
					),
				),
				form(
					"start",
					map[bool]string{true: "Authorize again", false: "Authorize with TMDB"}[token != nil],
					"btn-primary",
				),
				gomponents.If(
					token != nil,
					form("revoke", "Remove the authorization", "btn-outline-danger"),
				),
			),
		),
	)
}

// HandleTMDBAuth starts the approval (action=start) or removes the
// authorization (action=revoke).
func HandleTMDBAuth(c *gin.Context) {
	back := func(msg string) {
		c.Redirect(http.StatusSeeOther, logger.JoinStrings("/admin/tmdbauth?msg=", url.QueryEscape(msg)))
	}

	p := providers.GetTMDB()

	switch c.PostForm("action") {
	case "revoke":
		if err := providers.DeleteTMDBUserToken(); err != nil {
			back(logger.JoinStrings("Not removed: ", err.Error()))

			return
		}

		back("The TMDB authorization was removed.")

	case "start":
		if p == nil {
			back("TMDB isn't set up: enter themoviedb_apikey in the General configuration.")

			return
		}

		token, err := p.V4RequestToken(
			c.Request.Context(),
			adminPageURL(c, "/admin/tmdbauth/callback"),
		)
		if err != nil {
			logger.Logtype("warn", 0).Err(err).Msg("TMDB: no request token")
			back(
				logger.JoinStrings("TMDB refused: ", err.Error(), " (themoviedb_apikey must be the API Read Access Token)"),
			)

			return
		}

		tmdbPending.Lock()

		tmdbPending.token, tmdbPending.at = token, time.Now()
		tmdbPending.Unlock()

		c.Redirect(http.StatusSeeOther, tmdb.V4ApproveURL(token))

	default:
		back("Unknown action.")
	}
}

// HandleTMDBAuthCallback is where TMDB sends the browser after the approval
// (/admin/tmdbauth/callback): the pending request token becomes the
// account's token.
func HandleTMDBAuthCallback(c *gin.Context) {
	tmdbPending.Lock()

	token, at := tmdbPending.token, tmdbPending.at

	tmdbPending.token = ""
	tmdbPending.Unlock()

	msg := "No approval was pending: start it again."

	if p := providers.GetTMDB(); token != "" && time.Since(at) < tmdbPendingTTL && p != nil {
		access, account, err := p.V4AccessToken(c.Request.Context(), token)

		switch {
		case err != nil:
			msg = logger.JoinStrings("TMDB refused: ", err.Error())
		default:
			if err := providers.SaveTMDBUserToken(
				&providers.TMDBUserToken{AccessToken: access, AccountID: account},
			); err != nil {
				msg = logger.JoinStrings("Not saved: ", err.Error())
			} else {
				msg = "TMDB is authorized."
			}
		}
	}

	c.Redirect(http.StatusSeeOther, logger.JoinStrings("/admin/tmdbauth?msg=", url.QueryEscape(msg)))
}
