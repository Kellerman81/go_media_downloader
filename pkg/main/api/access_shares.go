package api

import (
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/Kellerman81/go_media_downloader/pkg/main/photos"
)

// Account shares give an account part of a media group it doesn't have as
// a whole (account_shares): pictures by folder, the other media by genre,
// year (from-to), list or single titles (title, collection, artist,
// author). Values of one kind are alternatives, kinds must all match; the
// single-title kinds are alternatives of each other. AllowsGroup is true for such a group; everything that lists
// or serves its media adds the share's condition (groupCond, pictureCond),
// what can't filter (calendar, requests, WebDAV, games) asks wholeGroup.

// shareCache holds the accounts' shares; changes clear it.
var shareCache sync.Map // username (lower case) -> []database.AccountShare

func sharesOfAccount(username *string) []database.AccountShare {
	key := strings.ToLower(*username)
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
// An age limit makes a movie or series group a part (the age share).
func (a *userAccess) wholeGroup(name string) bool {
	return a.Admin() || (containsFold(a.Groups, name) && !a.ageLimits(name))
}

// sharesOf are the account's shares of a media group it doesn't have as a
// whole (nil: none, or it has the whole group).
func (a *userAccess) sharesOf(name string) []database.AccountShare {
	if a.wholeGroup(name) {
		return nil
	}

	// The whole group up to the age: no other shares of it count.
	if containsFold(a.Groups, name) {
		return []database.AccountShare{a.ageShare(name)}
	}

	var out []database.AccountShare

	items := a.Shares
	for itemIndex := range items {
		s := items[itemIndex]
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

	// The limit narrows what the account has of a group; it never adds one.
	if len(out) > 0 && a.ageLimits(name) {
		out = append(out, a.ageShare(name))
	}

	return out
}

func containsFold(list []string, s string) bool {
	for listIndex := range list {
		v := list[listIndex]
		if strings.EqualFold(v, s) {
			return true
		}
	}

	return false
}

// shareValues are the values of one kind of filter.
func shareValues(shares []database.AccountShare, kind string) []string {
	var out []string

	for shareIndex := range shares {
		s := shares[shareIndex]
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

	in := logger.JoinStrings(" COLLATE NOCASE IN (?", strings.Repeat(", ?", len(lists)-1), ")")
	args := make([]any, 0, len(lists)+4)

	for listIndex := range lists {
		l := lists[listIndex]

		args = append(args, l)
	}

	if g.Shares == nil {
		return logger.JoinStrings(alias, ".listname", in), args
	}

	k := g.Kind
	conds := []string{logger.JoinStrings("x.listname", in)}

	if genres := shareValues(g.Shares, "genre"); len(genres) > 0 {
		if k.Genre == "" {
			return "0 = 1", nil // a genre share of a kind without genres shows nothing
		}

		var or []string

		for genreIndex := range genres {
			v := genres[genreIndex]

			or = append(
				or,
				logger.JoinStrings(
					"(',' || replace(lower(COALESCE(",
					k.Genre,
					", '')), ', ', ',') || ',') LIKE ?",
				),
			)
			args = append(args, logger.JoinStrings("%,", strings.ToLower(v), ",%"))
		}

		conds = append(conds, logger.JoinStrings("(", logger.JoinStringsSep(or, " OR "), ")"))
	}

	if ages := shareValues(g.Shares, "age"); len(ages) > 0 && k.Age != "" {
		maxAge, _ := strconv.Atoi(ages[0])

		cond := logger.JoinStrings(k.Age, " BETWEEN 0 AND ?")
		if ageLimitShowsUnrated() {
			cond = logger.JoinStrings("(", k.Age, " < 0 OR ", cond, ")")
		}

		conds = append(conds, cond)
		args = append(args, maxAge)
	}

	if years := shareValues(g.Shares, "year"); len(years) > 0 {
		var or []string

		for yearIndex := range years {
			v := years[yearIndex]
			from, to, ok := shareYears(v)

			if !ok {
				continue
			}

			switch {
			case from > 0 && to > 0:
				or = append(or, logger.JoinStrings(k.Year, " BETWEEN ? AND ?"))
				args = append(args, from, to)

			case from > 0:
				or = append(or, logger.JoinStrings(k.Year, " >= ?"))
				args = append(args, from)

			default:
				or = append(or, logger.JoinStrings(k.Year, " <= ?"))
				args = append(args, to)
			}
		}

		if len(or) == 0 {
			return "0 = 1", nil
		}

		conds = append(conds, logger.JoinStrings("(", logger.JoinStringsSep(or, " OR "), ")"))
	}

	// Ratings of the kind's first rating column (series: the user rating);
	// unrated titles stay out.
	if ratings := shareValues(g.Shares, "rating"); len(ratings) > 0 {
		r := k.ratingFilter("")
		if r == nil {
			return "0 = 1", nil
		}

		num := libRatingNum(r.Column)

		var or []string

		for ratingIndex := range ratings {
			v := ratings[ratingIndex]
			from, to, ok := config.ExportRatingRange(v)

			if !ok {
				continue
			}

			if to <= 0 {
				to = r.Max
			}

			or = append(or, logger.JoinStrings("(", num, " > 0 AND ", num, " BETWEEN ? AND ?)"))
			args = append(args, from, to)
		}

		if len(or) == 0 {
			return "0 = 1", nil
		}

		conds = append(conds, logger.JoinStrings("(", logger.JoinStringsSep(or, " OR "), ")"))
	}

	if items, itemArgs := shareItemsCond(k, g.Shares); items != "" {
		conds = append(conds, items)
		args = append(args, itemArgs...)
	}

	return logger.JoinStrings(
		alias, ".id IN (SELECT x.id FROM ", k.entryTable(),
		" x INNER JOIN ", k.DbTable, " d ON d.id = x.", k.dbColumn(),
		" WHERE ", logger.JoinStringsSep(conds, " AND "), ")",
	), args
}

// shareItemsCond is the condition of a group's single-title shares on the
// metadata row d: any of the titles, collections, artists and authors
// ("" without such shares, "0 = 1" when none fits the kind).
func shareItemsCond(k *libKind, shares []database.AccountShare) (string, []any) {
	var (
		or    []string
		args  []any
		found bool
	)

	add := func(kind, cond string) {
		var ids []any

		items := shareValues(shares, kind)
		for itemIndex := range items {
			v := items[itemIndex]
			if n, err := strconv.ParseUint(v, 10, 64); err == nil {
				ids = append(ids, n)
			}
		}

		if len(shareValues(shares, kind)) > 0 {
			found = true
		}

		if len(ids) == 0 || cond == "" {
			return
		}

		or = append(
			or,
			strings.Replace(
				cond,
				"?",
				logger.JoinStrings("?", strings.Repeat(", ?", len(ids)-1)),
				1,
			),
		)
		args = append(args, ids...)
	}

	add("title", "d.id IN (?)")
	add("collection", map[bool]string{true: "d.collection_id IN (?)"}[k.Type == "movie"])
	add(
		"artist",
		map[bool]string{true: "d.id IN (SELECT dbalbum_id FROM dbalbum_artists WHERE dbartist_id IN (?))"}[k.Type == "album"],
	)
	add("author", map[string]string{
		"audiobook": "d.id IN (SELECT dbaudiobook_id FROM dbaudiobook_authors WHERE dbauthor_id IN (?))",
		"book":      "d.dbauthor_id IN (?)",
	}[k.Type])

	switch {
	case !found:
		return "", nil
	case len(or) == 0:
		return "0 = 1", nil
	}

	return logger.JoinStrings("(", logger.JoinStringsSep(or, " OR "), ")"), args
}

// groupsCond is the condition that an entry is in one of the groups (as
// the account may see them); "0 = 1" without groups.
func groupsCond(groups []libGroup, alias string) (string, []any) {
	var (
		parts []string
		args  []any
		whole []any
	)

	for groupIndex := range groups {
		if groups[groupIndex].Shares == nil {
			items := groups[groupIndex].Lists
			for itemIndex := range items {
				l := items[itemIndex]

				whole = append(whole, l)
			}

			continue
		}

		c, a := groupCond(&groups[groupIndex], alias)

		parts = append(parts, c)
		args = append(args, a...)
	}

	if len(whole) > 0 {
		parts = append(
			[]string{
				logger.JoinStrings(
					alias,
					".listname COLLATE NOCASE IN (?",
					strings.Repeat(", ?", len(whole)-1),
					")",
				),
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

	return logger.JoinStrings("(", logger.JoinStringsSep(parts, " OR "), ")"), args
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

	for folderIndex := range folders {
		f := folders[folderIndex]

		or = append(or, logger.JoinStrings(alias, ".location LIKE ? ESCAPE '\\'"))
		args = append(args, logger.JoinStrings(likeEscape(strings.TrimRight(f, "/")), "/%"))
	}

	return logger.JoinStrings("(", logger.JoinStringsSep(or, " OR "), ")"), args
}

// allowsPicture reports whether the account may see the picture.
func (a *userAccess) allowsPicture(p *database.Picture) bool {
	name := pictureAccessName(p.MediaGroup)
	if a.wholeGroup(name) {
		return true
	}

	items := shareValues(a.sharesOf(name), "folder")
	for itemIndex := range items {
		f := items[itemIndex]
		if strings.HasPrefix(p.Location, logger.JoinStrings(strings.TrimRight(f, "/"), "/")) {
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

	return logger.JoinStrings(base[:i+1], cond), args
}

// pictureAccessName is the access name of a picture group.
func pictureAccessName(
	group string,
) string {
	return logger.JoinStrings(config.PicturePrefix, group)
}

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

	items := g.Lists
	for itemIndex := range items {
		l := items[itemIndex]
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
		logger.JoinStrings(
			"SELECT EXISTS(SELECT 1 FROM ",
			g.Kind.entryTable(),
			" e WHERE e.id = ? AND ",
			cond,
			")",
		),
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

	return logger.JoinStrings(root, "/", safeAlbumName(a.Name))
}

// canDeletePicture: admins may delete any picture, accounts that upload
// the ones in their own album.
func (a *userAccess) canDeletePicture(p *database.Picture) bool {
	if a.Admin() {
		return true
	}

	dir := a.uploadDir(pictureAccessName(p.MediaGroup))

	return dir != "" &&
		strings.HasPrefix(
			filepath.ToSlash(p.Location),
			logger.JoinStrings(filepath.ToSlash(dir), "/"),
		)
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
