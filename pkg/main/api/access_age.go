package api

import (
	"context"
	"strconv"
	"strings"
	"sync"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/mediatype"
	"github.com/Kellerman81/go_media_downloader/pkg/main/metadata"
	"github.com/Kellerman81/go_media_downloader/pkg/main/utils"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The accounts' age limit (users.max_age, set on the user management page):
// such an account sees movies and series only up to that age rating. It
// works as a share of kind "age" of every movie and series group
// (groupCond), so the Library, its rows, playlists, shares and the apps
// filter by it; what can't filter by title (calendar, requests, WebDAV)
// leaves those groups out for it, like for other shares.

// ageLimitAges are the choices of the user form.
var ageLimitAges = []int{0, 6, 12, 16, 18}

// ageCache holds the accounts' limits (-1 none); saving a user clears it.
var ageCache sync.Map // username (lower case) -> int

func maxAgeOf(username *string) int {
	key := strings.ToLower(*username)
	if v, ok := ageCache.Load(key); ok {
		n, _ := v.(int)
		return n
	}

	n := database.UserMaxAge(username)
	ageCache.Store(key, n)

	return n
}

func clearAgeCache() { ageCache.Clear() }

// setAgeLimit loads the account's limit.
func (a *userAccess) setAgeLimit() {
	if n := maxAgeOf(&a.Name); n >= 0 {
		a.AgeLimited, a.MaxAge = true, n
	}
}

// ageLimits reports whether the limit applies to the media group (movie
// and series groups).
func (a *userAccess) ageLimits(name string) bool {
	if !a.AgeLimited || a.Admin() {
		return false
	}

	lt := mediatype.LibraryTypeOfGroup(name)

	return lt != nil && lt.AgeRated
}

// ageShare is the limit as a share of the group.
func (a *userAccess) ageShare(name string) database.AccountShare {
	return database.AccountShare{
		Username:   a.Name,
		MediaGroup: name,
		Kind:       "age",
		Value:      strconv.Itoa(a.MaxAge),
	}
}

// ageLimitShowsUnrated: titles without a known rating stay visible.
func ageLimitShowsUnrated() bool {
	g := config.GetSettingsGeneral()
	return g != nil && g.AgeLimitShowUnrated
}

// fillAgeRatingsJob is the scheduler's name of metadata.FillAgeRatings.
const fillAgeRatingsJob = "FillAgeRatings"

func init() {
	utils.RegisterGlobalJob(fillAgeRatingsJob, func(ctx context.Context) error {
		_, err := metadata.FillAgeRatings(ctx, new(1000))
		return err
	})
}

// renderUserAgeLimit is the age limit field of the user form.
func renderUserAgeLimit(u *database.User) gomponents.Node {
	current := -1
	if u.Username != "" {
		current = database.UserMaxAge(&u.Username)
	}

	opts := make([]gomponents.Node, 0, 1+len(ageLimitAges))

	opts = append(opts, html.Option(html.Value("-1"), gomponents.Text("No age limit")))

	for aIndex := range ageLimitAges {
		opts = append(
			opts,
			html.Option(
				html.Value(strconv.Itoa(ageLimitAges[aIndex])),
				gomponents.If(ageLimitAges[aIndex] == current, html.Selected()),
				gomponents.Text(
					logger.JoinStrings("Up to ", strconv.Itoa(ageLimitAges[aIndex]), " years"),
				),
			),
		)
	}

	return html.Div(
		html.Class("col-md-4"),
		html.Label(html.Class("form-label"), html.For("userMaxAge"), gomponents.Text("Age limit")),
		html.Select(
			html.Class("form-select"),
			html.ID("userMaxAge"),
			html.Name("max_age"),
			gomponents.Group(opts),
		),
		html.Div(html.Class("form-text"), gomponents.Text(
			"Movies and series only up to this age rating (certification_country). Calendar, requests and WebDAV leave their groups out for it.",
		)),
	)
}
