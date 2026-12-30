package api

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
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

// The user management page (/admin/users, admins only) and the own account
// page (/account, everyone).

var featureLabels = map[string]string{
	database.FeatureSearch:        "Search and download releases",
	database.FeatureRequest:       "Request new media (an admin approves)",
	database.FeatureDownload:      "Download media files",
	database.FeatureRequestDelete: "Report files as wrong (quality, language, content)",
	database.FeatureApps:          "Use apps and devices (Jellyfin, WebDAV, Subsonic, OPDS)",
	database.FeatureUpload:        "Upload pictures (into an album of its own in the picture groups with an upload folder) and other files (into the upload folder, screened by the admin)",
	database.FeatureShare:         "Create temporary share links of what it may see (listed on its account page)",
	database.FeaturePhotoEdit:     "Edit pictures: the photo editor, its AI edit and saving a frame of a live photo (saved as new pictures next to the original)",
	database.FeaturePhotoInfo:     "See the place and camera of pictures: details, map, filters and search (downloaded originals and videos carry them in the file in any case)",
}

// roleLabels are the roles' names on the admin pages, which are English
// (like featureLabels); the account page shows them translated
// (roleLabelsTr).
var roleLabels = map[string]string{
	database.RoleUser:           "User: view and play",
	database.RoleSearchingUser:  "Searching user: view, play and search",
	database.RoleRequestingUser: "Requesting user: view, play and request media",
	database.RoleAdmin:          "Admin: everything",
}

// roleLabelsTr are roleLabels for the end-user pages, translated.
var roleLabelsTr = map[string]string{
	database.RoleUser:           t("User: view and play"),
	database.RoleSearchingUser:  t("Searching user: view, play and search"),
	database.RoleRequestingUser: t("Requesting user: view, play and request media"),
	database.RoleAdmin:          t("Admin: everything"),
}

// UsersPage renders the user list and the add/edit form (?edit=<id>).
func UsersPage(c *gin.Context) {
	var edit *database.User

	if id, err := strconv.ParseUint(c.Query("edit"), 10, 64); err == nil {
		uid := uint(id)
		if u, err := database.GetUserByID(&uid); err == nil && u.ID != 0 {
			edit = u
		}
	}

	renderPageIn(c, "Users", false, html.Div(html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-users",
			"Users",
			"Accounts for the web interface. Users see and play only the media groups you give them; admins see everything. "+
				"The built-in login (admin + web API key) always stays an admin.",
		),
		html.Div(html.ID("usersContent"), renderUsersContent(getCSRFToken(c), edit, ""))))
}

func renderUsersContent(csrf string, edit *database.User, alert string) gomponents.Node {
	users := database.GetUsers()
	activity := database.UserActivities()
	twoFactor := database.TwoFactorUserIDs()

	shares := make(map[string][]database.AccountShare)
	items := database.AllAccountShares()

	for itemIndex := range items {
		s := items[itemIndex]

		shares[strings.ToLower(s.Username)] = append(shares[strings.ToLower(s.Username)], s)
	}

	rows := make([]gomponents.Node, 0, len(users))
	for userIndex := range users {
		u := &users[userIndex]
		groups := logger.JoinStringsSep(u.Groups(), ", ")

		if u.Role == database.RoleAdmin {
			groups = "all"
		} else if groups == "" {
			groups = "none"
		}

		id := strconv.FormatUint(uint64(u.ID), 10)

		rows = append(rows, html.Tr(
			html.Td(html.Strong(gomponents.Text(u.Username))),
			html.Td(gomponents.Text(roleLabels[u.Role]), userFeatureBadges(u)),
			html.Td(
				html.Class("small"),
				gomponents.Text(groups),
				gomponents.If(
					u.Role != database.RoleAdmin && len(shares[strings.ToLower(u.Username)]) > 0,
					html.Div(
						html.Class("text-muted"),
						html.I(html.Class("fa-solid fa-share-nodes me-1")),
						gomponents.Text(shareSummary(shares[strings.ToLower(u.Username)])),
					),
				),
			),
			html.Td(
				html.Class("small text-muted"),
				gomponents.Text(orDash(shortTime(u.LastLogin))),
			),
			html.Td(
				html.Class("text-nowrap"),
				userActivityButtons(id, u.Username, activity[strings.ToLower(u.Username)]),
			),
			html.Td(
				html.Class("text-end text-nowrap"),
				html.A(
					html.Class("btn btn-sm btn-outline-primary me-1"),
					html.Href(logger.JoinStrings("/admin/users?edit=", id)),
					html.I(html.Class("fa-solid fa-pen me-1")),
					gomponents.Text("Edit"),
				),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-warning me-1"),
					gomponents.Attr(
						"onclick",
						logger.JoinStrings(
							"usersResetPassword(",
							id,
							", ",
							jsString(u.Username),
							")",
						),
					),
					html.I(html.Class("fa-solid fa-key me-1")),
					gomponents.Text("Reset password"),
				),
				gomponents.If(twoFactor[u.ID], html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-secondary me-1"),
					hx.Post("/admin/users/2fa-reset"),
					hx.Vals(logger.JoinStrings(`{"id": "`, id, `"}`)),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target("#usersContent"),
					hx.Swap("innerHTML"),
					hx.Confirm(
						logger.JoinStrings(
							"Remove the two-factor login (app, passkeys, recovery codes) of ",
							u.Username,
							"? It then signs in with the password alone.",
						),
					),
					html.Title("The account has a two-factor login"),
					html.I(html.Class("fa-solid fa-shield-halved me-1")),
					gomponents.Text("Reset 2FA"),
				)),
				html.Button(
					html.Type("button"),
					html.Class("btn btn-sm btn-outline-danger"),
					hx.Post(
						"/admin/users/delete",
					),
					hx.Vals(logger.JoinStrings(`{"id": "`, id, `"}`)),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target("#usersContent"),
					hx.Swap("innerHTML"),
					hx.Confirm(
						logger.JoinStrings(
							"Delete the account ",
							u.Username,
							"? It is logged out at once. Its playlists (also shared ones), ratings, title settings, private photo albums, photo notes and notifications are deleted. Its play history stays in the statistics.",
						),
					),
					html.I(html.Class("fa-solid fa-trash me-1")),
					gomponents.Text("Delete"),
				),
			),
		))
	}

	list := html.P(html.Class("text-muted"), gomponents.Text("No accounts yet."))
	if len(rows) > 0 {
		list = html.Div(
			html.Class("table-responsive"),
			html.Table(html.Class("table table-sm align-middle"),
				html.THead(html.Tr(
					html.Th(gomponents.Text("Name")),
					html.Th(gomponents.Text("Role")),
					html.Th(
						gomponents.Text("Media groups"),
					),
					html.Th(gomponents.Text("Last login")),
					html.Th(gomponents.Text("Activity")),
					html.Th(),
				)),
				html.TBody(gomponents.Group(rows))),
		)
	}

	var shareCard gomponents.Node

	if edit != nil && edit.ID != 0 && edit.Role != database.RoleAdmin {
		shareCard = renderUserShares(csrf, edit, "")
	}

	return html.Div(
		gomponents.Raw(alert),
		html.Div(html.Class("card mb-4"), html.Div(html.Class("card-body"), list)),
		renderUserForm(csrf, edit),
		shareCard,
		userActivityModal(),
		html.Script(
			gomponents.Raw(
				logger.JoinStrings("var usersPwRule = ", jsString(
					passwordRuleEnglish(),
				), ";\n"+`function usersActivity(id, what, title) {
	var modal = document.getElementById('usersActivityModal');
	modal.querySelector('.modal-title').textContent = title;
	var body = modal.querySelector('.modal-body');
	body.innerHTML = '<div class="text-center p-4"><div class="spinner-border text-primary" role="status"></div></div>';
	bootstrap.Modal.getOrCreateInstance(modal).show();
	fetch('/admin/users/activity?id=' + id + '&what=' + what, { credentials: 'same-origin' })
		.then(function (r) { return r.text().then(function (t) { if (!r.ok) { throw new Error(t || ('HTTP ' + r.status)); } return t; }); })
		.then(function (html) { body.innerHTML = html; })
		.catch(function (e) { body.innerHTML = '<div class="alert alert-danger mb-0"></div>'; body.firstChild.textContent = e.message; });
}
function usersResetPassword(id, name) {
	var pw = prompt('New password for ' + name + ' (' + usersPwRule + '):');
	if (!pw) { return; }
	htmx.ajax('POST', '/admin/users/password', {target: '#usersContent', swap: 'innerHTML', values: {id: id, password: pw}});
}`),
			),
		),
	)
}

// shortTime shows a stored local time ("2026-11-15 09:43:33", which the
// driver may return as "2026-11-15T09:43:33Z") as "2026-11-15 09:43".
func shortTime(s string) string {
	s = strings.TrimSuffix(strings.Replace(s, "T", " ", 1), "Z")
	if len(s) >= 16 {
		return s[:16]
	}

	return s
}

func orDash(s string) string {
	if s == "" {
		return "–"
	}

	return s
}

// userFeatureBadges lists the features of a non-admin account.
func userFeatureBadges(u *database.User) gomponents.Node {
	if u.Role == database.RoleAdmin {
		return nil
	}

	nodes := make([]gomponents.Node, 0, 4)
	items := u.FeatureList()

	for itemIndex := range items {
		f := items[itemIndex]

		nodes = append(
			nodes,
			html.Span(
				html.Class("badge bg-body-tertiary text-body border ms-1"),
				gomponents.Text(f),
			),
		)
	}

	return gomponents.Group(nodes)
}

// renderUserForm is the add form, or the edit form of u.
func renderUserForm(csrf string, u *database.User) gomponents.Node {
	minLength, _ := database.PasswordRules()

	title, button := "Add an account", "Add"
	if u == nil {
		u = &database.User{Role: database.RoleUser}
	} else if u.ID != 0 {
		title, button = logger.JoinStrings("Edit ", u.Username), "Save"
	}

	roles := make([]gomponents.Node, 0, len(database.Roles))
	items := database.Roles

	for itemIndex := range items {
		r := items[itemIndex]

		roles = append(
			roles,
			html.Option(
				html.Value(r),
				gomponents.If(r == u.Role, html.Selected()),
				gomponents.Text(roleLabels[r]),
			),
		)
	}

	features := make([]gomponents.Node, 0, len(database.Features))
	values := database.Features

	for valueIndex := range values {
		f := values[valueIndex]
		id := logger.JoinStrings("userFeature_", f)

		features = append(
			features,
			html.Div(html.Class("col-sm-6 col-xl-3"), html.Div(
				html.Class("form-check"),
				html.Input(
					html.Type("checkbox"),
					html.Class("form-check-input user-feature"),
					html.ID(id),
					html.Name("features"),
					html.Value(f),
					gomponents.If(slices.Contains(u.FeatureList(), f), html.Checked()),
				),
				html.Label(
					html.Class("form-check-label"),
					html.For(id),
					gomponents.Text(featureLabels[f]),
				),
			)),
		)
	}

	presets := jsonValue(database.RoleFeatures)

	groups := make([]gomponents.Node, 0, 8)

	names := make([]string, 0, 8)
	entries := libraryGroups()

	for entryIndex := range entries {
		g := entries[entryIndex]

		names = append(names, g.Name)
	}

	items2 := config.GetSettingsGameAll()
	for items2Index := range items2 {
		g := items2[items2Index]
		if g.Name != "" {
			names = append(names, logger.JoinStrings(config.GamePrefix, g.Name))
		}
	}

	items3 := config.GetSettingsPictureAll()
	for items3Index := range items3 {
		g := items3[items3Index]
		if g.Name != "" {
			names = append(names, logger.JoinStrings(config.PicturePrefix, g.Name))
		}
	}

	for nameIndex := range names {
		name := names[nameIndex]
		id := logger.JoinStrings("userGroup_", name)

		groups = append(
			groups,
			html.Div(html.Class("col-sm-6 col-md-4 col-xl-3"), html.Div(
				html.Class("form-check"),
				html.Input(
					html.Type("checkbox"),
					html.Class("form-check-input"),
					html.ID(id),
					html.Name("groups"),
					html.Value(name),
					gomponents.If(
						slices.ContainsFunc(
							u.Groups(),
							func(x string) bool { return strings.EqualFold(x, name) },
						),
						html.Checked(),
					),
				),
				html.Label(html.Class("form-check-label"), html.For(id), gomponents.Text(name)),
			)),
		)
	}

	return html.Div(html.Class("card"), html.Div(html.Class("card-body"),
		html.H5(html.Class("card-title"), gomponents.Text(title)),
		html.Form(
			html.ID("userForm"),
			hx.Post(
				"/admin/users/save",
			),
			hx.Headers(wizardCSRFHeader(csrf)),
			hx.Target("#usersContent"),
			hx.Swap("innerHTML"),
			gomponents.If(
				u.ID != 0,
				html.Input(
					html.Type("hidden"),
					html.Name("id"),
					html.Value(strconv.FormatUint(uint64(u.ID), 10)),
				),
			),
			html.Div(html.Class("row g-3"),
				html.Div(
					html.Class("col-md-4"),
					html.Label(
						html.Class("form-label"),
						html.For("userName"),
						gomponents.Text("Name"),
					),
					html.Input(
						html.Type("text"),
						html.Class("form-control"),
						html.ID("userName"),
						html.Name("username"),
						html.Value(
							u.Username,
						),
						html.Required(),
						gomponents.Attr("autocomplete", "off"),
					),
				),
				html.Div(
					html.Class("col-md-4"),
					html.Label(
						html.Class("form-label"),
						html.For("userRole"),
						gomponents.Text("Role"),
					),
					html.Select(
						html.Class("form-select"),
						html.ID("userRole"),
						html.Name("role"),
						gomponents.Group(roles),
						gomponents.Attr("onchange", "userRolePreset(this.value)"),
					),
				),
				html.Div(
					html.Class("col-md-4"),
					html.Label(
						html.Class("form-label"),
						html.For("userEmail"),
						gomponents.Text("E-mail address"),
					),
					html.Input(
						html.Type("email"),
						html.Class("form-control"),
						html.ID("userEmail"),
						html.Name("email"),
						html.Value(u.Email),
						gomponents.Attr("autocomplete", "off"),
					),
				),
				gomponents.If(u.ID == 0, html.Div(
					html.Class("col-md-4"),
					html.Label(
						html.Class("form-label"),
						html.For("userPassword"),
						gomponents.Text("Password"),
					),
					html.Input(
						html.Type("password"),
						html.Class("form-control"),
						html.ID("userPassword"),
						html.Name("password"),
						html.MinLength(strconv.Itoa(minLength)),
						html.Required(),
						gomponents.Attr("autocomplete", "new-password"),
					),
					html.Div(
						html.Class("form-text"),
						gomponents.Text(
							logger.JoinStrings(
								"Password rules: ",
								passwordRuleEnglish(),
								" (General settings: password_min_length, password_char_classes).",
							),
						),
					),
				)),
				renderUserAgeLimit(u),
				html.Div(
					html.Class("col-12"),
					html.Div(html.Class("form-label"), gomponents.Text("Media groups")),
					html.Div(html.Class("row g-1"), gomponents.Group(groups)),
					html.Div(
						html.Class("form-text"),
						gomponents.Text(
							"What the account sees in the Library, Calendar and Add Media. Admins always see everything.",
						),
					),
				),
				html.Div(
					html.Class("col-12"),
					html.Div(html.Class("form-label"), gomponents.Text("Features")),
					html.Div(html.Class("row g-1"), gomponents.Group(features)),
					html.Div(
						html.Class("form-text"),
						gomponents.Text(
							"Choosing a role ticks its features; switch single ones as needed. Admins may do everything.",
						),
					),
				),
			),
			html.Script(
				gomponents.Raw(logger.JoinStrings(`var userRoleFeatures = `, string(presets), `;
function userRolePreset(role) {
	var on = userRoleFeatures[role] || [];
	document.querySelectorAll('#userForm .user-feature').forEach(function (c) { c.checked = on.indexOf(c.value) >= 0; });
}`)),
			),
			html.Div(
				html.Class("mt-3"),
				html.Button(
					html.Type("submit"),
					html.Class("btn btn-primary me-2"),
					gomponents.Text(button),
				),
				gomponents.If(
					u.ID != 0,
					html.A(
						html.Class("btn btn-outline-secondary"),
						html.Href("/admin/users"),
						gomponents.Text("Cancel"),
					),
				),
			),
		)))
}

// usersReply re-renders the page content with an alert.
func usersReply(c *gin.Context, edit *database.User, msg, level string) {
	c.Header("Content-Type", "text/html")
	c.String(
		http.StatusOK,
		renderComponentToString(renderUsersContent(getCSRFToken(c), edit, renderAlert(msg, level))),
	)
}

// HandleUserSave creates or updates an account (/admin/users/save).
func HandleUserSave(c *gin.Context) {
	email, emailPresent := c.GetPostForm("email")
	u := database.User{
		Username:    strings.TrimSpace(c.PostForm("username")),
		Email:       strings.TrimSpace(email),
		Role:        c.PostForm("role"),
		MediaGroups: logger.JoinStringsSep(c.PostFormArray("groups"), ","),
		Features:    logger.JoinStringsSep(c.PostFormArray("features"), ","),
	}

	if id, err := strconv.ParseUint(c.PostForm("id"), 10, 64); err == nil {
		u.ID = uint(id)
	}

	if strings.EqualFold(u.Username, DefaultUsername) {
		usersReply(c, &u, database.ErrUserReserved.Error(), "danger")

		return
	}

	if !validAccountEmail(u.Email) {
		usersReply(c, &u, "That doesn't look like an e-mail address.", "danger")

		return
	}

	maxAge := -1
	if n, err := strconv.Atoi(
		c.PostForm("max_age"),
	); err == nil &&
		slices.Contains(ageLimitAges, n) {
		maxAge = n
	}

	defer clearAgeCache()

	if u.ID == 0 {
		if err := database.InsertUser(&u, c.PostForm("password")); err != nil {
			usersReply(c, nil, logger.JoinStrings("Not added: ", err.Error()), "danger")

			return
		}

		database.SetUserMaxAge(&u.Username, &maxAge)
		usersReply(c, nil, logger.JoinStrings("Account ", u.Username, " added."), "success")

		return
	}

	old, err := database.GetUserByID(&u.ID)
	if err != nil || old.ID == 0 {
		usersReply(c, nil, "The account no longer exists.", "warning")

		return
	}

	if !emailPresent {
		u.Email = old.Email
	}

	if err := database.UpdateUser(&u, &emailPresent); err != nil {
		usersReply(c, &u, logger.JoinStrings("Not saved: ", err.Error()), "danger")

		return
	}

	database.SetUserMaxAge(&u.Username, &maxAge)

	renameErr := database.RenameUserData(&old.Username, &u.Username)

	clearShareCache()

	// Sessions carry name, role and groups: log the account out.
	sessionStore.deleteUserSessions(old.Username)

	if renameErr != nil {
		usersReply(c, nil, logger.JoinStrings(
			"Account ", u.Username, " saved, but its data stayed under ", old.Username,
			": ", renameErr.Error(), ". Rename it back and try again.",
		), "danger")

		return
	}

	msg := logger.JoinStrings("Account ", u.Username, " saved. It has to log in again.")

	if old.Username != u.Username {
		if refs := logger.JoinStringsSep(accountSettingRefs(old.Username), ", "); refs != "" {
			if err := config.RenameAccount(old.Username, u.Username); err != nil {
				usersReply(c, nil, logger.JoinStrings(
					msg, " These settings still name ", old.Username, ": ", refs, " (", err.Error(), ").",
				), "warning")

				return
			}

			msg = logger.JoinStrings(msg, " Changed to the new name in the settings: ", refs, ".")
		}
	}

	usersReply(c, nil, msg, "success")
}

// accountSettingRefs are the config settings that name an account.
func accountSettingRefs(name string) []string {
	g := config.GetSettingsGeneral()

	var refs []string

	if strings.EqualFold(strings.TrimSpace(g.DLNAUser), name) {
		refs = append(refs, "dlna_user")
	}

	if strings.EqualFold(strings.TrimSpace(g.WatchedSyncUser), name) {
		refs = append(refs, "watched_sync_user")
	}

	exports := config.GetSettingsExportAll()
	for i := range exports {
		if strings.EqualFold(strings.TrimSpace(exports[i].FilterAccount), name) {
			refs = append(refs, logger.JoinStrings("filter_account of export ", exports[i].Name))
		}
	}

	return refs
}

// HandleUserDelete deletes an account with its personal data and ends its
// sessions (/admin/users/delete).
func HandleUserDelete(c *gin.Context) {
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	if err != nil {
		usersReply(c, nil, "Unknown account.", "warning")

		return
	}

	uid := uint(id)

	u, err := database.GetUserByID(&uid)
	if err != nil || u.ID == 0 {
		usersReply(c, nil, "The account no longer exists.", "warning")

		return
	}

	if err := database.DeleteAccount(&uid, &u.Username); err != nil {
		usersReply(c, nil, logger.JoinStrings("Not deleted: ", err.Error()), "danger")

		return
	}

	clearShareCache()
	sessionStore.deleteUserSessions(u.Username)

	if refs := accountSettingRefs(u.Username); len(refs) > 0 {
		usersReply(c, nil, logger.JoinStrings(
			"Account ", u.Username, " deleted. These settings still name it: ",
			logger.JoinStringsSep(refs, ", "), ".",
		), "warning")

		return
	}

	usersReply(c, nil, logger.JoinStrings("Account ", u.Username, " deleted."), "success")
}

// HandleUserPassword sets a new password for an account and ends its
// sessions; its remembered logins stop working too (/admin/users/password).
func HandleUserPassword(c *gin.Context) {
	id, err := strconv.ParseUint(c.PostForm("id"), 10, 64)
	if err != nil {
		usersReply(c, nil, "Unknown account.", "warning")

		return
	}

	uid := uint(id)

	u, err := database.GetUserByID(&uid)
	if err != nil || u.ID == 0 {
		usersReply(c, nil, "The account no longer exists.", "warning")

		return
	}

	if err := database.SetUserPassword(&uid, c.PostForm("password")); err != nil {
		usersReply(c, nil, logger.JoinStrings("Password not changed: ", err.Error()), "danger")

		return
	}

	sessionStore.deleteUserSessions(u.Username)
	usersReply(
		c,
		nil,
		logger.JoinStrings("New password set for ", u.Username, ". It has to log in again."),
		"success",
	)
}

// AccountPage lets an account change its own password (/account).
func AccountPage(c *gin.Context) {
	acc := accessOf(c)

	csrf := getCSRFToken(c)

	var tabs []pageTab

	if acc.Name == DefaultUsername {
		tabs = append(
			tabs,
			pageTab{id: "acc-account", icon: "fa-key", label: t("Login"), body: html.Div(
				gomponents.Raw(renderAlert(
					t(
						"This is the built-in admin login (password: the web API key). Create an account with the admin role under Users or in the Setup Wizard: the built-in login stops working then.",
					),
					"info",
				)),
				gomponents.If(
					providers.MailNotification() != nil,
					renderEmailForm(csrf, database.GetUserEmail(&acc.Name), ""),
				),
			)},
		)
	} else {
		tabs = append(
			tabs,
			pageTab{id: "acc-account", icon: "fa-key", label: t("Login"), body: html.Div(
				html.Div(
					html.ID("accountContent"),
					renderAccountForm(csrf, map[bool]string{true: renderAlert(
						t("You signed in with a temporary password. Choose a new one now."), "warning")}[c.Query("pwreset") == "1"]),
				),
				gomponents.If(
					providers.MailNotification() != nil,
					renderEmailForm(csrf, database.GetUserEmail(&acc.Name), ""),
				),
			)},
		)

		if up := renderAccountUpload(acc); up != nil {
			tabs = append(
				tabs,
				pageTab{id: "acc-upload", icon: "fa-upload", label: t("Upload"), body: up},
			)
		}

		if !acc.Admin() && acc.CanShare() {
			tabs = append(
				tabs,
				pageTab{
					id:    "acc-shares",
					icon:  "fa-share-nodes",
					label: t("Shared links"),
					body:  renderAccountShares(c, csrf),
				},
			)
		}
	}

	var messages gomponents.Node

	if acc.Admin() {
		messages = html.Div(
			renderAdminMessagesForm(csrf, acc, ""),
			renderAdminUserContact(csrf, adminContactUsers(acc.Name), adminContactDraft{}, ""),
			gomponents.If(acc.Name != DefaultUsername, html.Details(
				html.Summary(gomponents.Text(t("Messages about your own requests and reports"))),
				renderMessagesForm(csrf, acc, ""),
			)),
		)
	} else {
		messages = renderMessagesForm(csrf, acc, "")
	}

	tabs = slices.Insert(tabs, 1, pageTab{
		id:    "acc-messages",
		icon:  "fa-envelope",
		label: t("Messages"),
		body: html.Div(
			messages,
			gomponents.If(!acc.Admin(), renderContactForm(csrf, &acc.Name, "")),
		),
	})

	tabs = append(
		tabs,
		pageTab{
			id:    "acc-playback",
			icon:  "fa-circle-play",
			label: t("Playback"),
			body:  renderPlaybackForm(acc),
		},
		pageTab{
			id:    "acc-pages",
			icon:  "fa-calendar-days",
			label: t("Start page and calendar"),
			body:  renderPagesForm(acc),
		},
	)

	if exp := renderAccountExports(c, acc, csrf); exp != nil {
		tabs = append(
			tabs,
			pageTab{id: "acc-exports", icon: "fa-file-export", label: t("Exports"), body: exp},
		)
	}

	if sync := renderAccountPhotoSync(c, acc, csrf); sync != nil {
		tabs = append(
			tabs,
			pageTab{
				id:    "acc-photosync",
				icon:  "fa-cloud-arrow-up",
				label: t("Photo sync"),
				body:  sync,
			},
		)
	}

	if sec := renderAccountSecurity(c); sec != nil {
		tabs = slices.Insert(tabs, 1, pageTab{
			id:    "acc-security",
			icon:  "fa-shield-halved",
			label: t("Security"),
			body:  sec,
		})
	}

	if apps := renderAccountApps(c, acc); apps != nil {
		tabs = append(
			tabs,
			pageTab{
				id:    "acc-apps",
				icon:  "fa-mobile-screen",
				label: t("Apps and devices"),
				body:  apps,
			},
		)
	}

	renderPageIn(c, t("My Account"), false, html.Div(
		html.Class("config-section-enhanced"),
		renderEnhancedPageHeader(
			"fa-solid fa-user",
			t("My Account"),
			tf("Signed in as %s (%s).", acc.Name, roleLabelsTr[acc.Role]),
		),
		renderHorizontalTabs(t("Sections"), tabs),
	))
}

// renderPlaybackForm is the account's player settings, like Plex's: the
// video quality it starts with, in the internet and at home (adjusted to
// the connection on request), and upscaling video beyond a file's
// resolution and audio beyond its bitrate (offered on request only).
func renderPlaybackForm(acc *userAccess) gomponents.Node {
	name := accName(acc)
	up := playUpscaleOf(acc)
	setting := func(key string) string { return database.GetUserSetting(&name, new(key)) }
	staleDays, _ := strconv.Atoi(database.PlayStaleDays)
	save := accountSaveJS

	check := func(key, label, help string) gomponents.Node {
		return html.Div(
			html.Class("form-check mb-3"),
			html.Input(
				html.Type("checkbox"),
				html.Class("form-check-input"),
				html.ID(logger.JoinStrings("acc_", key)),
				html.Name(key),
				gomponents.If(
					setting(key) == "1",
					html.Checked(),
				),
				gomponents.Attr("onchange", save),
			),
			html.Label(
				html.Class("form-check-label"),
				html.For(logger.JoinStrings("acc_", key)),
				gomponents.Text(label),
			),
			gomponents.If(help != "", html.Div(html.Class("form-text"), gomponents.Text(help))),
		)
	}

	// The quality: the original, or at most a profile of player_video_profiles.
	quality := func(key, label, first, help string) gomponents.Node {
		cur := setting(key)
		profiles := videoProfiles()
		opts := make([]gomponents.Node, 0, 1+len(profiles))

		opts = append(opts, html.Option(
			html.Value(""),
			gomponents.If(cur == "", html.Selected()),
			gomponents.Text(first),
		))

		for profileIndex := range profiles {
			vp := profiles[profileIndex]

			opts = append(
				opts,
				html.Option(
					html.Value(vp.Name),
					gomponents.If(cur == vp.Name, html.Selected()),
					gomponents.Text(
						fmt.Sprintf("%s · %.1f Mbit/s", vp.Name, float64(vp.VKbps+vp.AKbps)/1000),
					),
				),
			)
		}

		return html.Div(
			html.Class("mb-3"),
			html.Label(
				html.Class("form-label"),
				html.For(logger.JoinStrings("acc_", key)),
				gomponents.Text(label),
			),
			html.Select(
				html.Class("form-select"),
				html.ID(logger.JoinStrings("acc_", key)),
				html.Name(key),
				gomponents.Attr("onchange", save),
				gomponents.Group(opts),
			),
			html.Div(html.Class("form-text"), gomponents.Text(help)),
		)
	}

	heights := upscaleHeights()
	ups := make([]gomponents.Node, 0, 1+len(heights))

	ups = append(ups, html.Option(
		html.Value(""),
		gomponents.If(up.Video == 0, html.Selected()),
		gomponents.Text(t("Never: at most the file’s own resolution")),
	))

	for hIndex := range heights {
		label := logger.JoinStrings(strconv.Itoa(heights[hIndex]), "p")
		if heights[hIndex] == 2160 {
			label = logger.JoinStrings(label, " (4K)")
		}

		ups = append(
			ups,
			html.Option(
				html.Value(strconv.Itoa(heights[hIndex])),
				gomponents.If(up.Video == heights[hIndex], html.Selected()),
				gomponents.Text(label),
			),
		)
	}

	// The sections as tabs beside each other (the tab grew too long for one
	// column).
	return renderVerticalTabs(t("Playback"), []pageTab{
		{
			id:    "acc-play-player",
			icon:  "fa-circle-play",
			label: t("Player"),
			body: html.Div(html.Style("max-width: 40rem"),
				renderPlayerSizeSetting(setting(settingPlayerSize), save),
				renderPlayerPreferences(setting),
				check(
					settingSkipIntro,
					t("Skip the intro video"),
					t(
						"Media groups can play an intro video before a movie or episode; it is left out.",
					),
				),
				check(
					settingQualityAuto,
					t("Adjust the quality automatically"),
					t(
						"The player starts with the best quality the connection carries without stalls (up to the quality below) and steps down when playback keeps stalling.",
					),
				),
			),
		},
		{
			id:    "acc-play-quality",
			icon:  "fa-gauge-high",
			label: t("Quality"),
			body: html.Div(html.Style("max-width: 40rem"),
				html.H6(
					html.Class("mt-4 pb-1 border-bottom fw-semibold"),
					gomponents.Text(t("Internet streaming")),
				),
				quality(
					settingQualityInternet,
					t("Video quality"),
					t("Maximum (original)"),
					t(
						"The quality videos start with outside the home network. Too high a bitrate starts late and stalls more often.",
					),
				),
				check(
					settingQualitySmall,
					t("Play smaller videos in original quality"),
					t(
						"When a video’s own bitrate is below the quality above, it plays unconverted: the original quality, but it may stall.",
					),
				),
				html.H6(
					html.Class("mt-4 pb-1 border-bottom fw-semibold"),
					gomponents.Text(t("Home network streaming")),
				),
				quality(settingQualityHome, t("Video quality"), t("Recommended (original)"),
					t("The quality videos start with in the home network (Wi-Fi, LAN).")),
			),
		},
		{
			id:    "acc-play-tracks",
			icon:  "fa-closed-captioning",
			label: t("Audio and subtitles"),
			body: html.Div(html.Style("max-width: 40rem"),
				check(
					settingTracksAuto,
					t("Select audio and subtitle tracks automatically"),
					t(
						"Where possible, audio and subtitle tracks in the preferred languages are chosen. Otherwise the languages picked last are used.",
					),
				),
				languageSelect(
					settingAudioLang,
					t("Preferred audio language"),
					setting(settingAudioLang),
					save,
				),
				html.Div(
					html.Class("mb-3"),
					html.Label(
						html.Class("form-label"),
						html.For("acc_"+settingSubMode),
						gomponents.Text(t("Subtitle mode")),
					),
					html.Select(
						html.Class("form-select"),
						html.ID("acc_"+settingSubMode),
						html.Name(settingSubMode),
						gomponents.Attr("onchange", save),
						gomponents.Group(subModeOptions(setting(settingSubMode))),
					),
				),
				languageSelect(
					settingSubLang,
					t("Preferred subtitle language"),
					setting(settingSubLang),
					save,
				),
				renderSubStyleSettings(setting, save),
			),
		},
		{
			id:    "acc-play-library",
			icon:  "fa-photo-film",
			label: t("Library"),
			body: html.Div(html.Style("max-width: 40rem"),
				preferenceNumber(database.ContinueDaysSetting, t("Hide from Continue after (days)"),
					tf(
						"What you started and didn’t play for this many days leaves the Continue row. It keeps its position. Empty: %s days, 0: never.",
						database.PlayStaleDays,
					),
					setting(database.ContinueDaysSetting), save, staleDays),
				preferenceNumber(database.NextUpDaysSetting, t("Hide from Next up after (days)"),
					tf(
						"A series you didn’t play for this many days leaves the Next up row until you play it again. Empty: %s days, 0: never.",
						database.PlayStaleDays,
					),
					setting(database.NextUpDaysSetting), save, staleDays),
				preferenceSelect(database.WatchedFromSetting, t("A movie or episode counts as watched from"),
					t("With long credits, a lower value takes what you stopped there out of Continue. It counts from the next play on."),
					setting(database.WatchedFromSetting), save, [][2]string{
						{"", "95 %"},
						{"90", "90 %"},
						{"85", "85 %"},
						{"80", "80 %"},
					}),
				renderWatchedGroupsSetting(setting(settingWatchedGroups), save),
				renderSuggestionsSetting(setting(settingSuggestions) == "1", save),
				check(
					settingPhotoStopped,
					t("Load videos and live photos stopped"),
					t(
						"In the photo viewer, videos and live photos start when you open them. With this, they wait for the play button (live photos: LIVE). A slideshow still plays them.",
					),
				),
				preferenceNumber(settingPhotoSlide, t("Slideshow: seconds per picture"),
					tf("Videos play to their end. Empty: %d seconds.", defaultSlideSeconds),
					setting(settingPhotoSlide), save, defaultSlideSeconds),
				preferenceNumber(settingPhotoDiaryGap, t("Photo diary: a new trip starts after (days)"),
					tf(
						"Days without notes after which the diary starts a new trip. Empty: the server’s %d days.",
						config.GetSettingsGeneral().PhotoDiaryGapDays,
					),
					setting(settingPhotoDiaryGap), save, config.GetSettingsGeneral().PhotoDiaryGapDays),
				check(
					settingPhotoFull,
					t("Always load full photos"),
					t(
						"The photo viewer first loads a smaller version of large photos and the original only when you zoom in. With this, it always loads the original: sharper on large screens, but slower on slow connections and more mobile data.",
					),
				),
			),
		},
		{
			id:    "acc-play-upscale",
			icon:  "fa-up-right-and-down-left-from-center",
			label: t("Upscaling"),
			body: html.Div(html.Style("max-width: 40rem"),
				html.P(
					html.Class("small text-muted"),
					gomponents.Text(
						t(
							"The player offers conversions up to the file’s own resolution and bitrate: more adds no detail, only data. Allow more here, for a TV that upscales badly.",
						),
					),
				),
				html.Div(
					html.Class("mb-3"),
					html.Label(
						html.Class("form-label"),
						html.For("acc_upscale_video"),
						gomponents.Text(t("Upscale video up to")),
					),
					html.Select(
						html.Class("form-select"),
						html.ID("acc_upscale_video"),
						html.Name(settingUpscaleVideo),
						gomponents.Attr("onchange", save),
						gomponents.Group(ups),
					),
				),
				html.Div(
					html.Class("form-check"),
					html.Input(
						html.Type("checkbox"),
						html.Class("form-check-input"),
						html.ID("acc_upscale_audio"),
						html.Name(settingUpscaleAudio),
						gomponents.If(up.Audio, html.Checked()),
						gomponents.Attr("onchange", save),
					),
					html.Label(
						html.Class("form-check-label"),
						html.For("acc_upscale_audio"),
						gomponents.Text(t("Offer audio bitrates above the file’s own")),
					),
				),
			),
		},
	})
}

// renderWatchedGroupsSetting is the account's choice whether a title
// watched in one media group counts as watched in the others.
func renderWatchedGroupsSetting(cur, save string) gomponents.Node {
	server := t("off")
	if g := config.GetSettingsGeneral(); g != nil && g.WatchedAcrossGroups {
		server = t("on")
	}

	opt := func(v, label string) gomponents.Node {
		return html.Option(
			html.Value(v),
			gomponents.If(cur == v, html.Selected()),
			gomponents.Text(label),
		)
	}

	return gomponents.Group([]gomponents.Node{
		html.H6(
			html.Class("mt-4 pb-1 border-bottom fw-semibold"),
			gomponents.Text(t("Watched state")),
		),
		html.Div(
			html.Class("mb-3"),
			html.Label(
				html.Class("form-label"),
				html.For("acc_"+settingWatchedGroups),
				gomponents.Text(t("Watched in one group")),
			),
			html.Select(
				html.Class("form-select"),
				html.ID("acc_"+settingWatchedGroups),
				html.Name(settingWatchedGroups),
				gomponents.Attr("onchange", save),
				opt("", tf("Like the server setting (%s)", server)),
				opt("1", t("Counts as watched in every group that has the title")),
				opt("0", t("Counts as watched only in that group")),
			),
			html.Div(
				html.Class("form-text"),
				gomponents.Text(
					t(
						"For a movie or episode that is in several media groups (for example in English and in German): marking it watched or unwatched, or playing it to the end, does the same in the other groups.",
					),
				),
			),
		),
	})
}

func renderAccountForm(csrf, alert string) gomponents.Node {
	minLength, _ := database.PasswordRules()

	field := func(name, label, note string) gomponents.Node {
		return html.Div(
			html.Class("mb-3"),
			html.Label(
				html.Class("form-label"),
				html.For(logger.JoinStrings("acc_", name)),
				gomponents.Text(label),
			),
			html.Input(
				html.Type("password"),
				html.Class("form-control"),
				html.ID(logger.JoinStrings("acc_", name)),
				html.Name(name),
				html.Required(),
				gomponents.If(name != "current", html.MinLength(strconv.Itoa(minLength))),
				gomponents.If(
					note != "",
					gomponents.Attr("aria-describedby", logger.JoinStrings("acc_", name, "_note")),
				),
				gomponents.Attr(
					"autocomplete",
					map[bool]string{true: "current-password", false: "new-password"}[name == "current"],
				),
			),
			gomponents.If(note != "", html.Div(
				html.Class("form-text"),
				html.ID(logger.JoinStrings("acc_", name, "_note")),
				gomponents.Text(note),
			)),
		)
	}

	return html.Div(
		gomponents.Raw(alert),
		html.Div(
			html.Class("card"),
			html.Style("max-width: 32rem"),
			html.Div(
				html.Class("card-body"),
				html.H5(html.Class("card-title"), gomponents.Text(t("Change password"))),
				html.Form(
					hx.Post("/account"),
					hx.Headers(wizardCSRFHeader(csrf)),
					hx.Target("#accountContent"),
					hx.Swap("innerHTML"),
					field("current", t("Current password"), ""),
					field(
						"password",
						t("New password"),
						tf("Requirements: %s.", passwordRuleText()),
					),
					field("confirm", t("New password again"), t("The same password once more.")),
					html.Button(
						html.Type("submit"),
						html.Class("btn btn-primary"),
						gomponents.Text(t("Change password")),
					),
				),
			),
		),
	)
}

// HandleAccountPassword changes the own password (POST /account). The
// account stays logged in here; other sessions end.
func HandleAccountPassword(c *gin.Context) {
	acc := accessOf(c)
	reply := func(msg, level string) {
		c.Header("Content-Type", "text/html")
		c.String(
			http.StatusOK,
			renderComponentToString(renderAccountForm(getCSRFToken(c), renderAlert(msg, level))),
		)
	}

	u, err := database.GetUserByName(&acc.Name)
	if err != nil || u.ID == 0 {
		reply(
			t("The built-in admin's password is the web API key (Configuration → General)."),
			"info",
		)

		return
	}

	if !database.CheckPassword(u.PasswordHash, c.PostForm("current")) {
		reply(t("The current password is wrong."), "danger")

		return
	}

	if c.PostForm("password") != c.PostForm("confirm") {
		reply(t("The new passwords differ."), "danger")

		return
	}

	if err := database.SetUserPassword(&u.ID, c.PostForm("password")); err != nil {
		msg := t(err.Error())
		if errors.Is(err, database.ErrUserPassword) {
			msg = tf("the password needs %s", passwordRuleText())
		}

		reply(tf("Not changed: %s", msg), "danger")

		return
	}

	// Remembered logins of the old password stop working; this browser's
	// session goes on.
	keep, _ := c.Cookie("session_id")

	sessionStore.mutex.Lock()

	for id, s := range sessionStore.sessions {
		if id != keep && strings.EqualFold(s.UserID, u.Username) {
			delete(sessionStore.sessions, id)
		}
	}

	sessionStore.mutex.Unlock()

	setRememberCookie(c, "", -1)
	reply(t("Password changed."), "success")
}

// languageSelect is a language setting of the account: the ISO 639-1
// languages by name.
func languageSelect(key, label, cur, onchange string) gomponents.Node {
	codes := make([]string, 0, len(config.LanguageNames))
	for code := range config.LanguageNames {
		codes = append(codes, code)
	}

	slices.SortFunc(
		codes,
		func(a, b string) int { return strings.Compare(config.LanguageNames[a], config.LanguageNames[b]) },
	)

	opts := make([]gomponents.Node, 0, 1+len(codes))

	opts = append(opts,
		html.Option(
			html.Value(""),
			gomponents.If(cur == "", html.Selected()),
			gomponents.Text(t("Not set")),
		),
	)

	for codeIndex := range codes {
		code := codes[codeIndex]

		opts = append(
			opts,
			html.Option(
				html.Value(code),
				gomponents.If(code == cur, html.Selected()),
				gomponents.Text(langLabel(config.LanguageNames[code])),
			),
		)
	}

	return html.Div(
		html.Class("mb-3"),
		html.Label(
			html.Class("form-label"),
			html.For(logger.JoinStrings("acc_", key)),
			gomponents.Text(label),
		),
		html.Select(
			html.Class("form-select"),
			html.ID(logger.JoinStrings("acc_", key)),
			html.Name(key),
			gomponents.Attr("onchange", onchange),
			gomponents.Group(opts),
		),
	)
}

// subModeOptions are the choices of sub_mode.
func subModeOptions(cur string) []gomponents.Node {
	labels := map[string]string{
		"off": t(
			"Off",
		),
		"foreign": t("With foreign-language audio"),
		"always":  t("Always"),
		"forced":  t("Forced subtitles only"),
	}

	cur = cmp.Or(cur, "foreign")

	out := make([]gomponents.Node, 0, len(subModes))

	items := subModes
	for itemIndex := range items {
		m := items[itemIndex]

		out = append(
			out,
			html.Option(
				html.Value(m),
				gomponents.If(m == cur, html.Selected()),
				gomponents.Text(labels[m]),
			),
		)
	}

	return out
}

// renderPlayerSizeSetting is the size videos open in: the small player,
// the bigger one (default), the browser window or the whole screen.
func renderPlayerSizeSetting(cur, save string) gomponents.Node {
	opts := make([]gomponents.Node, 0, len(playerSizes))
	labels := map[string]string{
		"mini":       t("Small player"),
		"expanded":   t("Bigger player"),
		"fullwin":    t("Full window"),
		"fullscreen": t("Full screen"),
	}

	items := playerSizes
	for itemIndex := range items {
		v := items[itemIndex]
		value := v

		if v == "expanded" {
			value = "" // the default
		}

		opts = append(opts, html.Option(
			html.Value(value),
			gomponents.If(cur == value || cur == v, html.Selected()),
			gomponents.Text(labels[v]),
		))
	}

	return html.Div(
		html.Class("mb-3"),
		html.Label(
			html.Class("form-label"),
			html.For("acc_"+settingPlayerSize),
			gomponents.Text(t("Open videos in")),
		),
		html.Select(
			html.Class("form-select"),
			html.ID("acc_"+settingPlayerSize),
			html.Name(settingPlayerSize),
			gomponents.Attr("onchange", save),
			gomponents.Group(opts),
		),
		html.Div(html.Class("form-text"), gomponents.Text(
			t(
				"The size of the player when a video starts. Full screen needs the browser’s consent: where it refuses, the player fills the window.",
			),
		)),
	)
}

// passwordRuleText describes the password rules (CheckPasswordRules) in the
// page's language.
func passwordRuleText() string {
	minLength, classes := database.PasswordRules()
	if classes <= 1 {
		return tf("at least %d characters", minLength)
	}

	return tf(
		"at least %d characters, %d of: lowercase, uppercase, digits, other characters",
		minLength,
		classes,
	)
}

// passwordRuleEnglish is passwordRuleText for the admin pages.
func passwordRuleEnglish() string {
	minLength, classes := database.PasswordRules()
	if classes <= 1 {
		return fmt.Sprintf("at least %d characters", minLength)
	}

	return fmt.Sprintf(
		"at least %d characters, %d of: lowercase, uppercase, digits, other characters",
		minLength,
		classes,
	)
}
