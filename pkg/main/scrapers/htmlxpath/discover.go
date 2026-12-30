package htmlxpath

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/antchfx/htmlquery"
	"golang.org/x/net/html"
)

// Candidate is a guess at the list of a page: the XPaths of its items and,
// relative to an item, of their title, link and date, with sample values.
type Candidate struct {
	SceneNodeXPath string
	TitleXPath     string
	URLXPath       string
	DateXPath      string
	// DateFormat is the Go layout of the dates ("" when the scraper reads
	// them as they are); DateFormatOK false: none fits, set it by hand.
	DateFormat   string
	DateFormatOK bool
	Items        int
	Score        int
	Samples      []Sample

	nodes []*html.Node
}

// Sample is what the XPaths of a candidate read from one item.
type Sample struct {
	Title, URL, Date string
}

var (
	discoverDateRe = regexp.MustCompile(
		`(?i)\b((19|20)\d{2}[-./](0?[1-9]|1[0-2])[-./]\d{1,2}|\d{1,2}[-./](0?[1-9]|1[0-2])[-./](19|20)\d{2}|(0?[1-9]|1[0-2])[-./]\d{1,2}[-./](19|20)\d{2}|` +
			`(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.? \d{1,2},? (19|20)\d{2}|\d{1,2}\.? (jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)[a-z]*\.? (19|20)\d{2})\b`,
	)
	discoverYearRe = regexp.MustCompile(`\b(19|20)\d{2}\b`)
)

// Discover looks for the repeating entries of a list page (cards, rows,
// tiles): groups of at least three sibling elements of one tag sharing a
// class, most with a link. For each it guesses the item XPath and the
// relative title, link and date XPaths and checks them on the items. Best
// first, at most max.
func Discover(doc *html.Node, limit int) []Candidate {
	var out []Candidate

	seen := make(map[string]bool)

	var walk func(n *html.Node)

	walk = func(n *html.Node) {
		groups := siblingGroups(n)
		for groupIndex := range groups {
			group := groups[groupIndex]
			if c, ok := discoverGroup(doc, group); ok && !seen[c.SceneNodeXPath] {
				seen[c.SceneNodeXPath] = true
				out = append(out, c)
			}
		}

		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if c.Type == html.ElementNode && c.Data != "script" && c.Data != "style" &&
				c.Data != "head" {
				walk(c)
			}
		}
	}

	walk(doc)

	// Lists inside the entries of another list (the performers of each
	// card) are parts of its entries.
	for outIndex := range out {
		for outIndex2 := range out {
			if outIndex != outIndex2 && within(out[outIndex].nodes, out[outIndex2].nodes) {
				out[outIndex].Score -= 40

				break
			}
		}
	}

	slices.SortStableFunc(out, func(a, b Candidate) int { return b.Score - a.Score })

	if len(out) > limit {
		out = out[:limit]
	}

	return out
}

// within reports whether every node of inner is below a node of outer.
func within(inner, outer []*html.Node) bool {
	set := make(map[*html.Node]bool, len(outer))
	for outerIndex := range outer {
		n := outer[outerIndex]

		set[n] = true
	}

	for innerIndex := range inner {
		n := inner[innerIndex]
		found := false

		for p := n.Parent; p != nil && !found; p = p.Parent {
			found = set[p]
		}

		if !found {
			return false
		}
	}

	return len(inner) > 0
}

// group is a set of sibling elements of one tag and class (class "" none).
type group struct {
	tag, class string
	nodes      []*html.Node
}

// siblingGroups are the element children of n that repeat: by tag and a
// class all of them share (else by tag alone).
func siblingGroups(n *html.Node) []group {
	byTag := make(map[string][]*html.Node)

	var tags []string

	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode {
			continue
		}

		if _, ok := byTag[c.Data]; !ok {
			tags = append(tags, c.Data)
		}

		byTag[c.Data] = append(byTag[c.Data], c)
	}

	var out []group

	for tagIndex := range tags {
		tag := tags[tagIndex]
		nodes := byTag[tag]

		if len(nodes) < 3 || tag == "option" || tag == "br" || tag == "img" || tag == "meta" ||
			tag == "link" {
			continue
		}

		// The class token most of them share.
		count := make(map[string]int)

		for nodeIndex2 := range nodes {
			nd := nodes[nodeIndex2]
			cls := strings.Fields(htmlquery.SelectAttr(nd, "class"))

			for clIndex := range cls {
				cl := cls[clIndex]
				count[cl]++
			}
		}

		best, bestN := "", 0

		for cl, k := range count {
			if k > bestN || (k == bestN && cl < best) {
				best, bestN = cl, k
			}
		}

		if bestN >= 3 {
			var members []*html.Node

			for nodeIndex := range nodes {
				nd := nodes[nodeIndex]
				if slices.Contains(strings.Fields(htmlquery.SelectAttr(nd, "class")), best) {
					members = append(members, nd)
				}
			}

			out = append(out, group{tag: tag, class: best, nodes: members})

			continue
		}

		out = append(out, group{tag: tag, nodes: nodes})
	}

	return out
}

// discoverGroup rates a group and derives its XPaths.
func discoverGroup(doc *html.Node, g group) (Candidate, bool) {
	withLink := 0

	values := g.nodes
	for valueIndex := range values {
		n := values[valueIndex]
		if htmlquery.FindOne(n, "descendant-or-self::a[@href]") != nil {
			withLink++
		}
	}

	// Lists of entries: most items link somewhere.
	if withLink*10 < len(g.nodes)*8 {
		return Candidate{}, false
	}

	c := Candidate{SceneNodeXPath: itemXPath(doc, g)}

	items := htmlquery.Find(doc, c.SceneNodeXPath)
	if len(items) < 3 {
		return Candidate{}, false
	}

	c.Items = len(items)
	c.nodes = items
	c.URLXPath = commonPath(items, func(n *html.Node) *html.Node {
		return htmlquery.FindOne(n, "descendant-or-self::a[@href]")
	})
	c.TitleXPath = commonPath(items, titleNode)
	c.DateXPath = commonPath(items, dateNode)

	if c.DateXPath != "" {
		// <time datetime="..."> holds the date in a readable form.
		if t := htmlquery.FindOne(
			items[0],
			c.DateXPath,
		); t != nil && t.Data == "time" &&
			htmlquery.SelectAttr(t, "datetime") != "" {
			c.DateXPath = logger.JoinStrings(c.DateXPath, "/@datetime")
		}
	}

	if c.DateXPath != "" {
		dates := make([]string, 0, len(items))
		for itemIndex := range items {
			n := items[itemIndex]
			if d := read(n, c.DateXPath, ""); d != "" {
				dates = append(dates, d)
			}
		}

		c.DateFormat, c.DateFormatOK = guessDateFormat(dates)
	}

	for itemIndex2, n := range items {
		if itemIndex2 == 3 {
			break
		}

		c.Samples = append(c.Samples, Sample{
			Title: read(
				n,
				c.TitleXPath,
				"",
			),
			URL:  read(n, c.URLXPath, "href"),
			Date: read(n, c.DateXPath, ""),
		})
	}

	// More items, a title, a link and a date each make it likelier.
	c.Score = min(c.Items, 60)

	entries := []string{c.TitleXPath, c.URLXPath, c.DateXPath}

	for entryIndex := range entries {
		p := entries[entryIndex]
		if p != "" {
			c.Score += 25
		}
	}

	if g.class != "" {
		c.Score += 10
	}

	// Menus and pagers: short link texts only.
	if total := len([]rune(c.Samples[0].Title)); total < 4 {
		c.Score -= 30
	}

	// Navigation, menus, headers and footers repeat links too.
	if inPageChrome(g.nodes[0]) {
		c.Score -= 60
	}

	// The entries of a list link to one kind of page (/scene/1/..,
	// /scene/2/..); links to models, sites and other hosts mixed are not one.
	share, deep := linkPattern(items, c.URLXPath)
	if share < 0.6 {
		c.Score -= 50
	}

	if deep {
		c.Score += 10
	}

	// Below that it's links of the page around the list, not a list.
	return c, c.TitleXPath != "" && c.URLXPath != "" && c.Score >= discoverMinScore
}

// discoverMinScore: a list of 3 entries with only a title and a link (53)
// counts, menus, footers and mixed links don't.
const discoverMinScore = 40

// pageChromeWords mark the class or id of navigation, menus, headers and
// footers.
var pageChromeWords = []string{
	"menu",
	"footer",
	"navbar",
	"navigation",
	"sidebar",
	"breadcrumb",
	"pagination",
	"pager",
}

// inPageChrome reports whether n is, or is inside, navigation, a menu, a
// header or a footer.
func inPageChrome(n *html.Node) bool {
	for p := n; p != nil; p = p.Parent {
		if p.Type != html.ElementNode {
			continue
		}

		switch p.Data {
		case "nav", "header", "footer", "aside":
			return true
		}

		if htmlquery.SelectAttr(p, "role") == "navigation" {
			return true
		}

		toks := strings.Fields(
			strings.ToLower(
				logger.JoinStrings(
					htmlquery.SelectAttr(p, "class"),
					" ",
					htmlquery.SelectAttr(p, "id"),
				),
			),
		)
		for tokIndex := range toks {
			tok := toks[tokIndex]
			if tok == "nav" || strings.HasPrefix(tok, "nav-") || strings.HasPrefix(tok, "nav_") {
				return true
			}

			items := pageChromeWords
			for itemIndex := range items {
				w := items[itemIndex]
				if strings.Contains(tok, w) {
					return true
				}
			}

			// "caption-header" of a card is not the page header.
			if tok == "header" || strings.HasPrefix(tok, "header") ||
				strings.HasPrefix(tok, "site-header") {
				return true
			}
		}
	}

	return false
}

// linkPattern is the share of the items whose link has the most common
// host and first path segment, and whether most links go deeper than one
// segment (a detail page, not a section).
func linkPattern(items []*html.Node, urlXPath string) (float64, bool) {
	count := make(map[string]int)
	deep, n := 0, 0

	for itemIndex := range items {
		it := items[itemIndex]
		u := read(it, urlXPath, "href")

		if u == "" {
			continue
		}

		n++

		host := ""
		if i := strings.Index(u, "://"); i >= 0 {
			u = u[i+3:]
			host, u, _ = strings.Cut(u, "/")
		}

		u, _, _ = strings.Cut(u, "?")
		u, _, _ = strings.Cut(u, "#")

		var segs []string

		sgs := strings.Split(u, "/")
		for sgIndex := range sgs {
			sg := sgs[sgIndex]
			if sg != "" {
				segs = append(segs, sg)
			}
		}

		first := ""
		if len(segs) > 0 {
			first = segs[0]
		}

		if len(segs) > 1 {
			deep++
		}

		count[logger.JoinStrings(strings.ToLower(host), "/", first)]++
	}

	if n == 0 {
		return 0, false
	}

	best := 0
	for _, k := range count {
		best = max(best, k)
	}

	return float64(best) / float64(n), deep*2 > n
}

// itemXPath selects the group's items: by tag and class (below the
// parent when the class is used elsewhere on the page too), else by the
// parent's id or class and the tag.
func itemXPath(doc *html.Node, g group) string {
	if g.class == "" {
		return parentXPath(doc, g.nodes[0].Parent, g.tag)
	}

	own := logger.JoinStrings(g.tag, "[", classTest(g.class), "]")
	if len(htmlquery.Find(doc, logger.JoinStrings("//", own))) <= len(g.nodes) {
		return logger.JoinStrings("//", own)
	}

	return parentXPath(doc, g.nodes[0].Parent, own)
}

// parentXPath selects step below the group's parent p: by its id, else by
// the class of it that matches the fewest elements, else by its tag.
func parentXPath(doc *html.Node, p *html.Node, step string) string {
	if id := htmlquery.SelectAttr(p, "id"); id != "" {
		return logger.JoinStrings("//*[@id='", id, "']/", step)
	}

	best, bestN := logger.JoinStrings("//", p.Data, "/", step), -1

	cls := strings.Fields(htmlquery.SelectAttr(p, "class"))
	for clIndex := range cls {
		cl := cls[clIndex]
		xp := logger.JoinStrings("//", p.Data, "[", classTest(cl), "]/", step)

		if n := len(htmlquery.Find(doc, xp)); n > 0 && (bestN < 0 || n < bestN) {
			best, bestN = xp, n
		}
	}

	return best
}

func classTest(class string) string {
	return logger.JoinStrings(
		"contains(concat(' ', normalize-space(@class), ' '), ' ",
		class,
		" ')",
	)
}

// titleNode is an item's title: a heading, an element with title or name
// in its class, else the link with the longest text.
func titleNode(n *html.Node) *html.Node {
	if h := htmlquery.FindOne(
		n,
		".//*[self::h1 or self::h2 or self::h3 or self::h4 or self::h5 or self::h6]",
	); h != nil &&
		text(h) != "" {
		return h
	}

	if t := htmlquery.FindOne(
		n,
		".//*[contains(@class, 'title') or contains(@class, 'name')]",
	); t != nil &&
		text(t) != "" {
		return t
	}

	var best *html.Node

	items := htmlquery.Find(n, "descendant-or-self::a[@href]")
	for itemIndex := range items {
		a := items[itemIndex]
		if best == nil || len(text(a)) > len(text(best)) {
			best = a
		}
	}

	if best != nil && text(best) != "" {
		return best
	}

	return nil
}

// dateNode is the innermost element of an item holding a date (a year at
// least), a <time> first.
func dateNode(n *html.Node) *html.Node {
	if t := htmlquery.FindOne(n, ".//time"); t != nil {
		return t
	}

	var found *html.Node

	res := []*regexp.Regexp{discoverDateRe, discoverYearRe}
	for reIndex := range res {
		re := res[reIndex]
		items := htmlquery.Find(n, ".//*[not(*)]")

		for itemIndex := range items {
			e := items[itemIndex]
			if re.MatchString(text(e)) {
				found = e
				break
			}
		}

		if found != nil {
			return found
		}
	}

	return nil
}

// commonPath is the relative XPath that finds pick's element in most items:
// by tag and class, by tag alone, else by position.
func commonPath(items []*html.Node, pick func(*html.Node) *html.Node) string {
	target := pick(items[0])
	if target == nil {
		return ""
	}

	var tries []string

	if target == items[0] {
		tries = append(tries, ".")
	}

	if cl := strings.Fields(htmlquery.SelectAttr(target, "class")); len(cl) > 0 {
		tries = append(
			tries,
			logger.JoinStrings(".//", target.Data, "[", classTest(cl[0]), "]"),
		)
	}

	tries = append(tries, logger.JoinStrings(".//", target.Data))

	if p := positionalPath(items[0], target); p != "" {
		tries = append(tries, p)
	}

	for tryIndex := range tries {
		xp := tries[tryIndex]
		hits := 0

		for itemIndex := range items {
			it := items[itemIndex]
			if want := pick(it); want != nil && htmlquery.FindOne(it, xp) == want {
				hits++
			}
		}

		if hits*10 >= len(items)*7 {
			return xp
		}
	}

	return ""
}

// positionalPath is "./div[2]/a[1]" from root down to n.
func positionalPath(root, n *html.Node) string {
	var steps []string

	for cur := n; cur != nil && cur != root; cur = cur.Parent {
		pos := 1

		for s := cur.PrevSibling; s != nil; s = s.PrevSibling {
			if s.Type == html.ElementNode && s.Data == cur.Data {
				pos++
			}
		}

		steps = append(
			[]string{logger.JoinStrings(cur.Data, "[", strconv.Itoa(pos), "]")},
			steps...)

		if cur.Parent == nil {
			return ""
		}
	}

	return logger.JoinStrings("./", logger.JoinStringsSep(steps, "/"))
}

func text(n *html.Node) string {
	return logger.JoinStringsSep(strings.Fields(htmlquery.InnerText(n)), " ")
}

// read is what an XPath of a candidate gives for an item, like the scraper.
func read(n *html.Node, xpath, attr string) string {
	if xpath == "" {
		return ""
	}

	t := htmlquery.FindOne(n, xpath)
	if t == nil {
		return ""
	}

	if attr != "" {
		if v := htmlquery.SelectAttr(t, attr); v != "" {
			return v
		}
	}

	return text(t)
}

// dateLayouts are the date forms guessDateFormat tries (day first before
// month first when both read every date).
var dateLayouts = []string{
	"2006-01-02",
	"02.01.2006",
	"2.1.2006",
	"02/01/2006",
	"01/02/2006",
	"1/2/2006",
	"2006/01/02",
	"January 2, 2006",
	"Jan 2, 2006",
	"January 02, 2006",
	"Jan 02, 2006",
	"2 January 2006",
	"02 January 2006",
	"2 Jan 2006",
	"02 Jan 2006",
	"2. January 2006",
	"Monday, January 2, 2006",
	"Mon, 02 Jan 2006",
}

// guessDateFormat finds the Go layout that reads all dates (as the scraper
// does: RFC 3339 and 2006-01-02 need none). Text around the date in the
// first one (Added ...) becomes part of the layout.
func guessDateFormat(dates []string) (string, bool) {
	if len(dates) == 0 {
		return "", false
	}

	all := func(layout string) bool {
		for dateIndex := range dates {
			d := dates[dateIndex]
			if _, err := time.Parse(layout, d); err != nil {
				return false
			}
		}

		return true
	}

	if all(time.RFC3339) || all("2006-01-02") {
		return "", true
	}

	first := dates[0]

	loc := discoverDateRe.FindStringIndex(first)
	if loc == nil {
		return "", false
	}

	prefix, suffix := first[:loc[0]], first[loc[1]:]
	// Literal text with digits could be read as part of the layout.
	if strings.ContainsAny(logger.JoinStrings(prefix, suffix), "0123456789") {
		return "", false
	}

	items := dateLayouts
	for itemIndex := range items {
		l := items[itemIndex]
		if layout := logger.JoinStrings(prefix, l, suffix); all(layout) {
			return layout, true
		}
	}

	return "", false
}
