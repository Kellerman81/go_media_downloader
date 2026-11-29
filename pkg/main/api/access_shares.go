package api

import (
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
)

// Account shares give an account part of a media group it doesn't have as
// a whole (account_shares): pictures by folder, the other media by genre,
// year (from-to) or list. Values of one kind are alternatives, kinds must
// all match. AllowsGroup is true for such a group; everything that lists
// or serves its media adds the share's condition (groupCond, pictureCond),
// what can't filter (calendar, requests, WebDAV, games) asks wholeGroup.

// shareCache holds the accounts' shares; changes clear it.
var shareCache sync.Map // username (lower case) -> []database.AccountShare

func sharesOfAccount(username string) []database.AccountShare {
	key := strings.ToLower(username)
	if v, ok := shareCache.Load(key); ok {
		out, _ := v.([]database.AccountShare)
		return out
	}

	s := database.AccountSharesOf(username)
	shareCache.Store(key, s)

	return s
}

// clearShareCache drops the cached shares (of every account: renames).
func clearShareCache() { shareCache.Clear() }

// wholeGroup reports whether the account has the media group as a whole.
func (a *userAccess) wholeGroup(name string) bool {
	return a.Admin() || containsFold(a.Groups, name)
}

// sharesOf are the account's shares of a media group it doesn't have as a
// whole (nil: none, or it has the whole group).
func (a *userAccess) sharesOf(name string) []database.AccountShare {
	if a.wholeGroup(name) {
		return nil
	}

	var out []database.AccountShare

	for _, s := range a.Shares {
		if strings.EqualFold(s.MediaGroup, name) {
			out = append(out, s)
		}
	}

	// An account that uploads always sees its own album.
	if dir := a.uploadDir(name); dir != "" {
		out = append(
			out,
			database.AccountShare{Username: a.Name, MediaGroup: name, Kind: "folder", Value: dir},
		)
	}

	return out
}

func containsFold(list []string, s string) bool {
	for _, v := range list {
		if strings.EqualFold(v, s) {
			return true
		}
	}

	return false
}

// shareValues are the values of one kind of filter.
func shareValues(shares []database.AccountShare, kind string) []string {
	var out []string

	for _, s := range shares {
		if s.Kind == kind && strings.TrimSpace(s.Value) != "" {
			out = append(out, strings.TrimSpace(s.Value))
		}
	}

	return out
}

// shareYears parses a year filter: "1990-1999", "2005", "-1980", "2010-".
func shareYears(v string) (from, to int, ok bool) {
	a, b, ranged := strings.Cut(v, "-")
	from, errA := strconv.Atoi(strings.TrimSpace(a))
	to, errB := strconv.Atoi(strings.TrimSpace(b))

	switch {
	case !ranged && errA == nil:
		return from, from, true
	case ranged && (errA == nil || strings.TrimSpace(a) == "") && (errB == nil || strings.TrimSpace(b) == ""):
		return from, to, errA == nil || errB == nil
	}

	return 0, 0, false
}

// groupCond is the condition that an entry (alias.listname, alias.id) is in
// the group as the account may see it: its lists, or with shares the
// entries of its lists matching them.
func groupCond(g *libGroup, alias string) (string, []any) {
	lists := visibleLists(g)
	if len(lists) == 0 {
		return "0 = 1", nil
	}

	in := " COLLATE NOCASE IN (?" + strings.Repeat(", ?", len(lists)-1) + ")"
	args := make([]any, 0, len(lists)+4)

	for _, l := range lists {
		args = append(args, l)
	}

	if g.Shares == nil {
		return alias + ".listname" + in, args
	}

	k := g.Kind
	conds := []string{"x.listname" + in}

	if genres := shareValues(g.Shares, "genre"); len(genres) > 0 {
		if k.Genre == "" {
			return "0 = 1", nil // a genre share of a kind without genres shows nothing
		}

		var or []string

		for _, v := range genres {
			or = append(
				or,
				"(',' || replace(lower(COALESCE("+k.Genre+", '')), ', ', ',') || ',') LIKE ?",
			)
			args = append(args, "%,"+strings.ToLower(v)+",%")
		}

		conds = append(conds, "("+strings.Join(or, " OR ")+")")
	}

	if years := shareValues(g.Shares, "year"); len(years) > 0 {
		var or []string

		for _, v := range years {
			from, to, ok := shareYears(v)
			if !ok {
				continue
			}

			switch {
			case from > 0 && to > 0:
				or = append(or, k.Year+" BETWEEN ? AND ?")
				args = append(args, from, to)

			case from > 0:
				or = append(or, k.Year+" >= ?")
				args = append(args, from)

			default:
				or = append(or, k.Year+" <= ?")
				args = append(args, to)
			}
		}

		if len(or) == 0 {
			return "0 = 1", nil
		}

		conds = append(conds, "("+strings.Join(or, " OR ")+")")
	}

	return alias + ".id IN (SELECT x.id FROM " + k.entryTable() + " x INNER JOIN " + k.DbTable + " d ON d.id = x." + k.dbColumn() +
		" WHERE " + strings.Join(
		conds,
		" AND ",
	) + ")", args
}

// groupsCond is the condition that an entry is in one of the groups (as
// the account may see them); "0 = 1" without groups.
func groupsCond(groups []libGroup, alias string) (string, []any) {
	var (
		parts []string
		args  []any
		whole []any
	)

	for i := range groups {
		if groups[i].Shares == nil {
			for _, l := range groups[i].Lists {
				whole = append(whole, l)
			}

			continue
		}

		c, a := groupCond(&groups[i], alias)

		parts = append(parts, c)
		args = append(args, a...)
	}

	if len(whole) > 0 {
		parts = append(
			[]string{
				alias + ".listname COLLATE NOCASE IN (?" + strings.Repeat(
					", ?",
					len(whole)-1,
				) + ")",
			},
			parts...)
		args = append(whole, args...)
	}

	switch len(parts) {
	case 0:
		return "0 = 1", nil
	case 1:
		return parts[0], args
	}

	return "(" + strings.Join(parts, " OR ") + ")", args
}

// entryCond is the condition that an entry (alias) of the kind is in the
// account's media; "1 = 1" for admins.
func (a *userAccess) entryCond(k *libKind, alias string) (string, []any) {
	if a.Admin() {
		return "1 = 1", nil
	}

	return groupsCond(groupsOf(a, k.Type), alias)
}

// pictureCond is the condition that a picture (alias) of the group is in
// the account's share of it: in one of its folders. "" with the whole
// group, "0 = 1" without a folder share.
func (a *userAccess) pictureCond(group, alias string) (string, []any) {
	if a.wholeGroup(pictureAccessName(group)) {
		return "", nil
	}

	folders := shareValues(a.sharesOf(pictureAccessName(group)), "folder")
	if len(folders) == 0 {
		return "0 = 1", nil
	}

	or := make([]string, 0, len(folders))
	args := make([]any, 0, len(folders))

	for _, f := range folders {
		or = append(or, alias+".location LIKE ? ESCAPE '\\'")
		args = append(args, likeEscape(strings.TrimRight(f, "/"))+"/%")
	}

	return "(" + strings.Join(or, " OR ") + ")", args
}

// allowsPicture reports whether the account may see the picture.
func (a *userAccess) allowsPicture(p *database.Picture) bool {
	name := pictureAccessName(p.MediaGroup)
	if a.wholeGroup(name) {
		return true
	}

	for _, f := range shareValues(a.sharesOf(name), "folder") {
		if strings.HasPrefix(p.Location, strings.TrimRight(f, "/")+"/") {
			return true
		}
	}

	return false
}

// withGroups completes SQL ending in "<alias>.listname" (the client APIs'
// queries) with the condition that the entry is in one of the groups.
func withGroups(sql string, groups []libGroup) (string, []any) {
	base := strings.TrimSuffix(sql, ".listname")
	i := strings.LastIndexAny(base, " \t\n(")
	cond, args := groupsCond(groups, base[i+1:])

	return base[:i+1] + cond, args
}

// pictureAccessName is the access name of a picture group.
func pictureAccessName(group string) string { return config.PicturePrefix + group }

// shared is the group as the query's account sees it (its shares of it).
func (q libQuery) shared(g *libGroup) *libGroup {
	if g.Shares != nil || q.shares == nil {
		return g
	}

	gg := *g

	gg.Shares = q.shares

	return &gg
}

// visibleLists are the lists of the group the account sees: with a list
// share only the shared ones.
func visibleLists(g *libGroup) []string {
	only := shareValues(g.Shares, "list")
	if len(only) == 0 {
		return g.Lists
	}

	var out []string

	for _, l := range g.Lists {
		if containsFold(only, l) {
			out = append(out, l)
		}
	}

	return out
}

// entryInGroup reports whether a list entry is in the group as the account
// sees it.
func entryInGroup(g *libGroup, id uint) bool {
	cond, args := groupCond(g, "e")

	return database.Getdatarow[bool](
		false,
		"SELECT EXISTS(SELECT 1 FROM "+g.Kind.entryTable()+" e WHERE e.id = ? AND "+cond+")",
		append([]any{id}, args...)...)
}

// uploadDir is the account's own album in a picture group (access name)
// with an upload folder ("" when it may not upload or there's none).
func (a *userAccess) uploadDir(name string) string {
	if a.Name == "" || !a.CanUpload() ||
		!strings.HasPrefix(strings.ToLower(name), config.PicturePrefix) {
		return ""
	}

	g := config.GetSettingsPicture(name)
	if g == nil {
		return ""
	}

	root := photos.UploadRoot(g)
	if root == "" {
		return ""
	}

	return root + "/" + safeAlbumName(a.Name)
}

// canDeletePicture: admins may delete any picture, accounts that upload
// the ones in their own album.
func (a *userAccess) canDeletePicture(p *database.Picture) bool {
	if a.Admin() {
		return true
	}

	dir := a.uploadDir(pictureAccessName(p.MediaGroup))

	return dir != "" && strings.HasPrefix(filepath.ToSlash(p.Location), filepath.ToSlash(dir)+"/")
}

// safeAlbumName is a name usable as a folder name.
func safeAlbumName(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 32 {
			return '_'
		}

		return r
	}, strings.TrimSpace(s))

	return strings.Trim(s, ". ")
}
