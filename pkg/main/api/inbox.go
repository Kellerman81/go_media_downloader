package api

import (
	"net/http"
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The Inbox (/admin/inbox, admins): what accounts sent the admin, in one
// page - their messages, their media requests and their reports of wrong
// files - each a tab with its open count. The sidebar entry and the bell
// show the total.

// inboxCounts are the open messages, requests and reports.
type inboxCounts struct {
	Messages int `json:"messages"`
	Requests int `json:"requests"`
	Reports  int `json:"reports"`
	Uploads  int `json:"uploads"`
	Accounts int `json:"accounts"`
	Total    int `json:"total"`
}

func countInbox() inboxCounts {
	c := inboxCounts{
		Messages: database.OpenContactMessages(),
		Requests: int(database.CountMediaRequests()),
		Reports:  int(database.CountMediaReports()),
		Uploads:  countUploads(),
		Accounts: database.CountAccountRequests(),
	}

	c.Total = c.Messages + c.Requests + c.Reports + c.Uploads + c.Accounts

	return c
}

// inboxBadge is the sidebar badge of the Inbox: the open total.
func inboxBadge() gomponents.Node {
	n := countInbox().Total
	if n == 0 {
		return nil
	}

	return html.Span(
		html.Class("badge bg-warning text-dark ms-2"),
		gomponents.Text(strconv.Itoa(n)),
	)
}

// InboxPage is the Inbox with its three tabs.
func InboxPage(c *gin.Context) {
	csrf := getCSRFToken(c)
	counts := countInbox()

	badge := func(n int) gomponents.Node {
		class := "badge bg-secondary"
		if n > 0 {
			class = "badge bg-warning text-dark"
		}

		return html.Span(html.Class(class), gomponents.Text(strconv.Itoa(n)))
	}

	tabs := []pageTab{
		{
			id:    "inbox-messages",
			icon:  "fa-envelope",
			label: t("Messages"),
			badge: badge(counts.Messages),
			body: gomponents.Group([]gomponents.Node{
				html.P(html.Class("text-muted small"), gomponents.Text(t(
					"What the accounts wrote you from My Account. Choose under Configuration → General → User Notifications which notifications pass them on.",
				))),
				renderMessagesList(csrf),
			}),
		},
		{
			id:    "inbox-requests",
			icon:  "fa-inbox",
			label: t("Requests"),
			badge: badge(counts.Requests),
			body: gomponents.Group([]gomponents.Node{
				html.P(html.Class("text-muted small"), gomponents.Text(
					"Media requesting users added. It is in their list but not searched until you approve it; rejecting removes it again.",
				)),
				html.Div(html.ID("requestsContent"), renderRequests(csrf, "")),
			}),
		},
		{
			id:    "inbox-reports",
			icon:  "fa-flag",
			label: t("Reported Files"),
			badge: badge(counts.Reports),
			body: gomponents.Group([]gomponents.Node{
				html.P(html.Class("text-muted small"), gomponents.Text(t(
					"Files accounts reported as wrong. Delete a file to have it searched again, or dismiss the report.",
				))),
				html.Div(html.ID("reportsContent"), renderReports(csrf, "")),
			}),
		},
	}

	if uploadRoot() != "" {
		tabs = append(tabs, pageTab{
			id:    "inbox-uploads",
			icon:  "fa-upload",
			label: t("Uploads"),
			badge: badge(counts.Uploads),
			body: gomponents.Group([]gomponents.Node{
				html.P(html.Class("text-muted small"), gomponents.Text(t(
					"Files accounts uploaded into the upload folder. Screen them, move what you keep into the media folders and delete the rest: each file still here counts as open.",
				))),
				html.Div(html.ID("uploadsContent"), renderUploadsInbox(csrf)),
			}),
		})
	}

	if registrationAvailable() || counts.Accounts > 0 {
		tabs = append(tabs, pageTab{
			id:    "inbox-accounts",
			icon:  "fa-user-plus",
			label: t("Account requests"),
			badge: badge(counts.Accounts),
			body: gomponents.Group([]gomponents.Node{
				html.P(html.Class("text-muted small"), gomponents.Text(
					"Accounts asked for on the login page. Approve one with a role: the account gets its login by mail, then give it its media groups. Declining tells the person by mail.",
				)),
				html.Div(html.ID("accountRequestsContent"), renderAccountRequests(csrf, "")),
			}),
		})
	}

	// The tab with something open first.
	switch {
	case counts.Messages > 0:
	case counts.Requests > 0:
		tabs[1].active = true
	case counts.Reports > 0:
		tabs[2].active = true
	case counts.Uploads > 0 && uploadRoot() != "":
		tabs[3].active = true
	case counts.Accounts > 0:
		tabs[len(tabs)-1].active = true
	}

	renderPageIn(c, t("Inbox"), true, html.Div(html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-inbox",
			t("Inbox"),
			t(
				"Messages, media requests, file reports and uploads of the accounts, and account requests.",
			),
		),
		renderHorizontalTabs(t("Inbox"), tabs),
	))
}

// inboxRedirect sends the old pages (messages, requests, reports) to their
// Inbox tab; links in notifications still point there.
func inboxRedirect(tab string) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Redirect(http.StatusFound, logger.JoinStrings("/admin/inbox#inbox-", tab))
	}
}
