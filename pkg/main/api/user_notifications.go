package api

import (
	"net/http"
	"net/mail"
	"slices"
	"strconv"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/providers"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// The accounts' messages (requests approved or declined, requested media
// downloaded, reports handled): a bell in the top bar, toasts and desktop
// notifications for new ones, each dismissable; and the address for mails.

// HandleAccountNotifications lists the account's open messages
// (/account/notifications).
func HandleAccountNotifications(c *gin.Context) {
	acc := accessOf(c)

	type accountNotification struct {
		database.UserNotification
		FromAdmin bool `json:"from_admin,omitempty"`
	}

	stored := database.OpenUserNotifications(new(accName(acc)))
	items := make([]accountNotification, 0, len(stored))

	for storedIndex := range stored {
		item := stored[storedIndex]
		subject, fromAdmin := strings.CutPrefix(item.Title, adminBrowserTitlePrefix)

		item.Title = subject
		item.Link = movedPagePath(item.Link)
		items = append(items, accountNotification{UserNotification: item, FromAdmin: fromAdmin})
	}

	out := gin.H{"items": items}
	if acc.Admin() {
		out["inbox"] = countInbox()
	}

	c.JSON(http.StatusOK, out)
}

// HandleAccountNotificationDismiss closes a message, id 0 all of them
// (/account/notifications/dismiss: id).
func HandleAccountNotificationDismiss(c *gin.Context) {
	id64, _ := strconv.ParseUint(c.PostForm("id"), 10, 64)
	id := uint(id64)

	if err := database.DismissUserNotification(new(accName(accessOf(c))), &id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})

		return
	}

	c.Status(http.StatusNoContent)
}

// HandleAccountEmail stores the address the account gets update mails at
// (/account/email: email; empty: no mails).
func HandleAccountEmail(c *gin.Context) {
	email := strings.TrimSpace(c.PostForm("email"))
	reply := func(msg, level string) {
		c.Header("Content-Type", "text/html")
		c.String(
			http.StatusOK,
			renderComponentToString(
				renderEmailForm(getCSRFToken(c), email, renderAlert(msg, level)),
			),
		)
	}

	if !validAccountEmail(email) {
		reply(t("That doesn't look like an e-mail address."), "danger")

		return
	}

	if err := database.SetUserEmail(new(accName(accessOf(c))), &email); err != nil {
		reply(logger.JoinStrings(t("Not saved: "), err.Error()), "danger")

		return
	}

	reply(
		map[bool]string{true: t("No more mails."), false: tf("Saved: messages also go to %s.", email)}[email == ""],
		"success",
	)
}

// validAccountEmail accepts a bare address or an empty field.
func validAccountEmail(email string) bool {
	if email == "" {
		return true
	}

	a, err := mail.ParseAddress(email)

	return err == nil && a.Address == email
}

// renderEmailForm is My Account's address for update mails.
func renderEmailForm(csrf, email, alert string) gomponents.Node {
	return html.Div(
		html.ID("accountEmail"),
		gomponents.Raw(alert),
		html.Div(
			html.Class("card mt-3"),
			html.Style("max-width: 32rem"),
			html.Div(
				html.Class("card-body"),
				html.H5(html.Class("card-title"), gomponents.Text(t("Update mails"))),
				html.P(html.Class("small text-muted"), gomponents.Text(
					t(
						"Choose which messages go to this address on the Messages tab.",
					),
				)),
				html.Form(
					hx.Post("/account/email"),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target("#accountEmail"),
					hx.Swap("outerHTML"),
					html.Div(
						html.Class("mb-3"),
						html.Label(
							html.Class("form-label"),
							html.For("acc_email"),
							gomponents.Text(t("E-mail address")),
						),
						html.Input(
							html.Type("email"),
							html.Class("form-control"),
							html.ID("acc_email"),
							html.Name("email"),
							html.Value(email),
							gomponents.Attr("autocomplete", "email"),
						),
					),
					html.Button(
						html.Type("submit"),
						html.Class("btn btn-primary"),
						gomponents.Text(t("Save")),
					),
				),
			),
		),
	)
}

// accountEvents are the events an account gets messages of: requests only
// with the request feature, reports only with the report feature.
func accountEvents(acc *userAccess) []string {
	events := make([]string, 0, len(providers.Events))
	items := providers.Events

	for itemIndex := range items {
		e := items[itemIndex]
		switch {
		case (e == providers.EventRequest || e == providers.EventAvailable) && !acc.CanRequest():
		case e == providers.EventReport && !acc.CanReport():
		default:
			events = append(events, e)
		}
	}

	return events
}

// pushTargetLabels name an account's recipient per push notification type.
var pushTargetLabels = map[string]string{
	"ntfy":     t("ntfy topic"),
	"pushover": t("Pushover user key"),
	"telegram": t("Telegram chat ID"),
}

// HandleAccountMessages stores which channels the account gets each event's
// messages on and its push recipient (/account/messages: <event>=<channel>
// per ticked box, push_target).
func HandleAccountMessages(c *gin.Context) {
	acc := accessOf(c)
	if acc.Admin() && (acc.Name == DefaultUsername || c.PostForm("personal") != "1") {
		handleAdminMessages(c, acc)

		return
	}

	name := accName(acc)

	reply := func(msg, level string) {
		c.Header("Content-Type", "text/html")
		c.String(
			http.StatusOK,
			renderComponentToString(
				renderMessagesForm(getCSRFToken(c), acc, renderAlert(msg, level)),
			),
		)
	}

	if err := c.Request.ParseForm(); err != nil {
		reply(logger.JoinStrings(t("Not saved: "), err.Error()), "danger")

		return
	}

	pushCfg, _ := providers.PushNotification()
	// Channels the card can't offer now (greyed out or not shown) aren't
	// sent: their stored choice stays.
	kept := map[string]bool{
		providers.ChannelMail: providers.MailNotification() == nil ||
			database.GetUserEmail(&name) == "",
		providers.ChannelPush: pushCfg == nil,
	}

	items := accountEvents(acc)
	for itemIndex := range items {
		e := items[itemIndex]
		chosen := slices.DeleteFunc(slices.Clone(c.Request.PostForm[e]), func(ch string) bool {
			return !slices.Contains(providers.Channels, ch) || kept[ch]
		})

		ches := providers.NotifyChannels(name, e)
		for chIndex := range ches {
			ch := ches[chIndex]
			if kept[ch] {
				chosen = append(chosen, ch)
			}
		}

		if err := providers.SetNotifyChannels(&name, e, chosen); err != nil {
			reply(logger.JoinStrings(t("Not saved: "), err.Error()), "danger")

			return
		}
	}

	if pushCfg != nil && !acc.Admin() {
		if err := database.SetUserSetting(
			&name,
			new(providers.PushTargetSetting),
			new(strings.TrimSpace(c.PostForm("push_target"))),
		); err != nil {
			reply(logger.JoinStrings(t("Not saved: "), err.Error()), "danger")

			return
		}
	}

	reply(t("Saved."), "success")
}

// HandleAccountPushTest pushes a test message to the entered recipient
// (/account/push-test: push_target).
func HandleAccountPushTest(c *gin.Context) {
	target := strings.TrimSpace(c.PostForm("push_target"))
	if target == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": t("Enter the recipient first.")})

		return
	}

	if err := providers.SendTestPush(
		target,
		brandFullName(),
		t("Push messages reach you here."),
	); err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": err.Error()})

		return
	}

	c.JSON(http.StatusOK, gin.H{"success": t("Test message sent.")})
}

func accountMessageCard(title, icon, width string, body ...gomponents.Node) gomponents.Node {
	heading := html.H5(
		html.Class("card-title"),
		html.I(
			html.Class(logger.JoinStrings("fa-solid ", icon, " me-2")),
			gomponents.Attr("aria-hidden", "true"),
		),
		gomponents.Text(title),
	)

	return html.Div(html.Class("card mt-3"), html.Style(logger.JoinStrings("max-width: ", width)),
		html.Div(html.Class("card-body"), heading, gomponents.Group(body)))
}

// renderMessagesForm is My Account's choice of channels per event and the
// push recipient.
func renderMessagesForm(csrf string, acc *userAccess, alert string) gomponents.Node {
	events := accountEvents(acc)
	if len(events) == 0 {
		return nil
	}

	name := accName(acc)
	formID := "accountMessages"

	if acc.Admin() {
		formID = "accountPersonalMessages"
	}

	pushCfg, _ := providers.PushNotification()
	// Mail only when the admin set it up; greyed out until the account
	// has an address.
	mailOn := providers.MailNotification() != nil
	mailOff := mailOn && database.GetUserEmail(&name) == ""

	labels := map[string]string{
		providers.EventRequest:   t("Request approved or declined"),
		providers.EventAvailable: t("Requested title downloaded"),
		providers.EventReport:    t("Reported file handled"),
		providers.EventMessage:   t("Messages from the admin"),
	}
	channels := []struct {
		id, label string
		off       bool
	}{{providers.ChannelWeb, t("Web interface"), false}}

	if mailOn {
		channels = append(channels, struct {
			id, label string
			off       bool
		}{providers.ChannelMail, t("Mail"), mailOff})
	}

	if pushCfg != nil {
		channels = append(channels, struct {
			id, label string
			off       bool
		}{providers.ChannelPush, t("Push"), false})
	}

	head := []gomponents.Node{html.Th(gomponents.Text(t("Message")))}
	for channelIndex := range channels {
		ch := channels[channelIndex]

		head = append(head, html.Th(html.Class("text-center"), gomponents.Text(ch.label)))
	}

	rows := make([]gomponents.Node, 0, len(events))
	for eventIndex := range events {
		e := events[eventIndex]
		on := providers.NotifyChannels(name, e)
		cells := []gomponents.Node{html.Td(gomponents.Text(labels[e]))}

		for channelIndex2 := range channels {
			ch := channels[channelIndex2]

			cells = append(cells, html.Td(
				html.Class("text-center"),
				html.Input(
					html.Type("checkbox"),
					html.Class("form-check-input"),
					html.Name(e),
					html.Value(ch.id),
					gomponents.Attr("aria-label", logger.JoinStrings(labels[e], ": ", ch.label)),
					gomponents.If(
						slices.Contains(on, ch.id),
						html.Checked(),
					),
					gomponents.If(ch.off, html.Disabled()),
				),
			))
		}

		rows = append(rows, html.Tr(cells...))
	}

	return html.Div(
		html.ID(formID),
		gomponents.Raw(alert),
		accountMessageCard(t("Messages"), "fa-bell", "32rem",
			html.P(
				html.Class("small text-muted"),
				gomponents.Text(t("Choose where each kind of message reaches you.")),
			),
			gomponents.If(
				mailOff,
				html.P(
					html.Class("small text-muted"),
					gomponents.Text(t("Mail needs an e-mail address above.")),
				),
			),
			html.Form(
				hx.Post("/account/messages"),
				hx.Headers(wizardCSRFHeader(csrf)),
				hx.Target(logger.JoinStrings("#", formID)),
				hx.Swap("outerHTML"),
				gomponents.If(
					acc.Admin(),
					html.Input(html.Type("hidden"), html.Name("personal"), html.Value("1")),
				),
				html.Table(
					html.Class("table table-sm align-middle"),
					html.THead(html.Tr(head...)),
					html.TBody(rows...),
				),
				gomponents.If(!acc.Admin(), renderPushRecipient(csrf, name, pushCfg)),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-primary"),
					gomponents.Text(t("Save")),
				),
			),
		),
	)
}

// renderPushRecipient is shared by the personal push settings of both roles.
func renderPushRecipient(csrf, name string, pushCfg *config.NotificationConfig) gomponents.Node {
	if pushCfg == nil {
		return nil
	}

	label := pushTargetLabels[pushCfg.NotificationType]

	return html.Div(
		html.Class("mb-3"),
		html.Label(html.Class("form-label"), html.For("acc_push"), gomponents.Text(label)),
		html.Div(
			html.Class("input-group"),
			html.Input(
				html.Type("text"),
				html.Class("form-control"),
				html.ID("acc_push"),
				html.Name("push_target"),
				html.Value(
					database.GetUserSetting(new(name), new(string(providers.PushTargetSetting))),
				),
				gomponents.Attr("autocomplete", "off"),
			),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-outline-secondary"),
				gomponents.Text(t("Send test")),
				gomponents.Attr("onclick", "accPushTest(this)"),
			),
		),
		html.Div(
			html.ID("acc_push_result"),
			html.Class("small mt-1"),
			gomponents.Attr("aria-live", "polite"),
		),
		gomponents.If(
			pushCfg != nil,
			html.Script(gomponents.Raw(logger.JoinStrings(`window.accPushTest = function (btn) {
	var v = document.getElementById('acc_push').value, out = document.getElementById('acc_push_result');
	var show = function (msg, ok) { out.textContent = msg; out.className = 'small mt-1 ' + (ok ? 'text-success' : 'text-danger'); };
	btn.disabled = true;
	fetch('/account/push-test', { method: 'POST', credentials: 'same-origin',
		headers: { 'X-CSRF-Token': `, jsString(csrf), ` }, body: new URLSearchParams({ push_target: v }) })
		.then(function (r) { return r.json(); })
		.then(function (d) { show(d.success || d.error, !!d.success); })
		.catch(function (e) { show(String(e), false); })
		.finally(function () { btn.disabled = false; });
};`))),
		),
	)
}

// settingMessagesRead is the newest message the account has seen in the
// bell's list: the bell counts only newer ones (the list keeps them until
// they are dismissed).
const settingMessagesRead = "msg_read"

// notificationBell is the top bar's bell with the account's open messages
// (accounts only: the built-in admin login gets none).
func notificationBell(acc *userAccess) gomponents.Node {
	// Accounts get their messages; admins (also the built-in login) the
	// Inbox's open messages, requests and reports.
	if acc == nil || !acc.Admin() && (acc.Name == "" || acc.Name == DefaultUsername) {
		return nil
	}

	return gomponents.Group([]gomponents.Node{
		html.Li(
			html.Class("nav-item dropdown me-2"),
			html.A(
				html.Class("nav-link position-relative"),
				html.Href("#"),
				html.ID("gmdBell"),
				html.Data("bs-toggle", "dropdown"),
				gomponents.Attr(
					"data-bs-auto-close",
					"outside",
				),
				html.Title(t("Messages")),
				gomponents.Attr("aria-label", t("Messages")),
				html.I(html.Class("fa-solid fa-bell")),
				html.Span(
					html.Class(
						"badge rounded-pill bg-danger position-absolute top-0 start-100 translate-middle d-none",
					),
					html.ID("gmdBellCount"),
				),
			),
			html.Div(
				html.Class("dropdown-menu dropdown-menu-end p-0"),
				html.ID("gmdBellMenu"),
				html.Style("width:min(24rem,92vw)"),
			),
		),
		html.Script(gomponents.Raw(bellScript)),
	})
}

const bellScript = `(function () {
	var KEY = 'gmd-seen-msg:' + (window.gmdUser || ''), menu, count, newest = 0, openInbox = 0;
	function readUpTo() { return +((window.gmdSettings || {}).msg_read || 0); }
	// Opening the list reads what it shows: the count goes, the messages stay.
	function markRead() {
		if (newest <= readUpTo()) { return; }
		if (typeof gmdSetSetting === 'function') { gmdSetSetting('msg_read', String(newest)).catch(function () {}); }
		else if (window.gmdSettings) { window.gmdSettings.msg_read = newest; }
		count.textContent = openInbox;
		count.classList.toggle('d-none', !openInbox);
	}
	function csrf() { var m = /(?:^|; )csrf_token=([^;]+)/.exec(document.cookie); return m ? decodeURIComponent(m[1]) : ''; }
	function esc(t) { var d = document.createElement('div'); d.textContent = t || ''; return d.innerHTML; }
	function messageTitle(n) { return n.from_admin ? _tf('From the admin · %s', n.title) : n.title; }
	function seen(v) { try { if (v === undefined) { return +(localStorage.getItem(KEY) || 0); } localStorage.setItem(KEY, String(v)); } catch (e) { return 0; } }
	function dismiss(id) {
		fetch('/account/notifications/dismiss', { method: 'POST', credentials: 'same-origin',
			body: new URLSearchParams({ id: String(id), csrf_token: csrf() }), headers: { 'X-CSRF-Token': csrf() } }).then(load).catch(function () {});
	}
	// The Inbox's open items count until they are handled, not only
	// until the list is opened.
	function inboxLine(inbox) {
		if (!inbox || !inbox.total) { return ''; }
		var parts = [];
		if (inbox.messages) { parts.push(inbox.messages === 1 ? _t('1 message') : _tf('%d messages', inbox.messages)); }
		if (inbox.requests) { parts.push(inbox.requests === 1 ? _t('1 request') : _tf('%d requests', inbox.requests)); }
		if (inbox.reports) { parts.push(inbox.reports === 1 ? _t('1 report') : _tf('%d reports', inbox.reports)); }
		if (inbox.uploads) { parts.push(inbox.uploads === 1 ? _t('1 uploaded file') : _tf('%d uploaded files', inbox.uploads)); }
		if (inbox.accounts) { parts.push(inbox.accounts === 1 ? _t('1 account request') : _tf('%d account requests', inbox.accounts)); }
		return '<a class="d-flex align-items-center gap-2 px-3 py-2 border-bottom text-decoration-none" href="/admin/inbox">' +
			'<i class="fa-solid fa-inbox text-warning"></i><span class="flex-grow-1"><span class="fw-semibold">' + _t('Inbox') + '</span>' +
			'<span class="d-block small text-muted">' + esc(parts.join(' · ')) + '</span></span><i class="fa-solid fa-chevron-right small text-muted"></i></a>';
	}
	function render(all, inbox) {
		// For admins the Inbox line stands for the messages about its items
		// (an account request, a message, a report): they aren't listed or
		// counted a second time, only announced.
		var items = inbox ? all.filter(function (n) { return (n.link || '').indexOf('/admin/inbox') !== 0; }) : all;
		var read = readUpTo(), unread = items.filter(function (n) { return n.id > read; }).length;
		var open = openInbox = (inbox && inbox.total) || 0;
		newest = all.reduce(function (m, n) { return Math.max(m, n.id); }, 0);
		count.textContent = unread + open;
		count.classList.toggle('d-none', !(unread + open));
		if (menu.classList.contains('show')) { markRead(); }
		var html = '<div class="d-flex align-items-center justify-content-between px-3 py-2 border-bottom"><strong>' + _t('Messages') + '</strong>' +
			(items.length ? '<button type="button" class="btn btn-link btn-sm p-0" data-dismiss="0">' + _t('Dismiss all') + '</button>' : '') + '</div>';
		html += inboxLine(inbox);
		html += items.length ? items.map(function (n) {
			var title = esc(messageTitle(n));
			return '<div class="px-3 py-2 border-bottom d-flex gap-2"><div class="flex-grow-1" style="min-width:0">' +
				(n.link ? '<a class="fw-semibold text-decoration-none" href="' + esc(n.link) + '">' + title + '</a>' : '<div class="fw-semibold">' + title + '</div>') +
				'<div class="small text-break" style="white-space:pre-line">' + esc(n.message) + '</div><div class="small text-muted">' + esc(n.created) + '</div></div>' +
				'<button type="button" class="btn-close btn-sm" aria-label="' + _t('Dismiss') + '" data-dismiss="' + n.id + '"></button></div>';
		}).join('') : '<div class="px-3 py-3 small text-muted">' + _t('No messages.') + '</div>';
		if (window.Notification && Notification.permission === 'default' && window.isSecureContext) {
			html += '<div class="px-3 py-2"><button type="button" class="btn btn-sm btn-outline-secondary w-100" data-notify="1">' + _t('Show messages as desktop notifications') + '</button></div>';
		}
		menu.innerHTML = html;
	}
	function announce(items) {
		var last = seen(), max = last;
		items.slice().reverse().forEach(function (n) {
			if (n.id <= last) { return; }
			max = Math.max(max, n.id);
			if (!last) { return; } // the first visit only marks them seen
			var title = messageTitle(n);
			if (typeof showToaster === 'function') { showToaster('info', title + ' - ' + n.message); }
			if (window.Notification && Notification.permission === 'granted') {
				try { new Notification(title, { body: n.message, icon: '/static/img/icons/icon-192x192.png', tag: 'gmd-' + n.id }); } catch (e) {}
			}
		});
		if (max > last || !last) { seen(Math.max(max, 1)); }
	}
	function load() {
		return fetch('/account/notifications', { credentials: 'same-origin' })
			.then(function (r) { return r.ok ? r.json() : { items: [] }; })
			.then(function (d) { render(d.items || [], d.inbox); announce(d.items || []); })
			.catch(function () {});
	}
	document.addEventListener('DOMContentLoaded', function () {
		menu = document.getElementById('gmdBellMenu'); count = document.getElementById('gmdBellCount');
		if (!menu) { return; }
		menu.addEventListener('click', function (e) {
			var b = e.target.closest('[data-dismiss]');
			if (b) { e.preventDefault(); dismiss(+b.dataset.dismiss); return; }
			if (e.target.closest('[data-notify]')) { Notification.requestPermission().then(load); }
		});
		document.getElementById('gmdBell').addEventListener('shown.bs.dropdown', markRead);
		load();
		setInterval(load, 60000);
	});
})();`
