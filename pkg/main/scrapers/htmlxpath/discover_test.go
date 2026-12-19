package htmlxpath

import (
	"strings"
	"testing"

	"github.com/antchfx/htmlquery"
)

// TestDiscover: the card grid beats the menu and the footer, its XPaths
// read every card, and a class-less table is found by its rows.
func TestDiscover(t *testing.T) {
	page := `<html><body>
<nav><ul class="menu"><li class="item"><a href="/">Home</a></li><li class="item"><a href="/new">New</a></li><li class="item"><a href="/top">Top</a></li></ul></nav>
<div id="grid">
 <div class="card scene"><a href="/v/1"><img src="1.jpg"></a><h3 class="card-title">A Quiet Morning</h3><span class="date">2024-05-01</span></div>
 <div class="card scene featured"><a href="/v/2"><img src="2.jpg"></a><h3 class="card-title">Summer Road Trip</h3><span class="date">2024-04-20</span></div>
 <div class="card scene"><a href="/v/3"><img src="3.jpg"></a><h3 class="card-title">Winter Lights</h3><span class="date">2024-03-02</span></div>
 <div class="card scene"><a href="/v/4"><img src="4.jpg"></a><h3 class="card-title">The Last Harbor</h3><span class="date">2024-02-14</span></div>
</div>
<footer><ul><li><a href="/a">About</a></li><li><a href="/c">Contact</a></li><li><a href="/p">Privacy</a></li></ul></footer>
</body></html>`

	doc, err := htmlquery.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}

	got := Discover(doc, 5)
	if len(got) == 0 {
		t.Fatal("nothing found")
	}

	c := got[0]
	if c.Items != 4 ||
		!strings.Contains(c.SceneNodeXPath, "' card '") &&
			!strings.Contains(c.SceneNodeXPath, "' scene '") {
		t.Fatalf("best: %+v", c)
	}

	if c.Samples[1] != (Sample{Title: "Summer Road Trip", URL: "/v/2", Date: "2024-04-20"}) {
		t.Errorf("sample: %+v (%s | %s | %s)", c.Samples[1], c.TitleXPath, c.URLXPath, c.DateXPath)
	}

	table := `<html><body><table><tr><td><a href="/e/1">Episode One</a></td><td>12.01.2023</td></tr>
<tr><td><a href="/e/2">Episode Two</a></td><td>19.01.2023</td></tr><tr><td><a href="/e/3">Episode Three</a></td><td>26.01.2023</td></tr></table></body></html>`

	doc, _ = htmlquery.Parse(strings.NewReader(table))

	got = Discover(doc, 5)
	if len(got) == 0 || got[0].Items != 3 ||
		got[0].Samples[2] != (Sample{Title: "Episode Three", URL: "/e/3", Date: "26.01.2023"}) {
		t.Fatalf("table: %+v", got)
	}
}

// TestDiscoverPageChrome: links with a footer class, layout columns sharing
// the cards' class and the performer links inside each card don't beat
// the cards; a page of only footer links has no list.
func TestDiscoverPageChrome(t *testing.T) {
	card := func(id, title string) string {
		return `<div class="Column x1"><div class="Card"><a href="/videos/` + id + `/v"><img src="a.jpg"></a>` +
			`<div class="perf"><div class="p"><a href="/performers/ann-` + id + `">Ann ` + id + `</a></div>` +
			`<div class="p"><a href="/performers/bea-` + id + `">Bea ` + id + `</a></div>` +
			`<div class="p"><a href="/performers/cid-` + id + `">Cid ` + id + `</a></div></div>` +
			`<a href="/videos/` + id + `/v"><h2>` + title + `</h2></a></div></div>`
	}

	footer := `<div class="Grid lay"><div class="Column y1"><a href="/a">About us</a></div><div class="Column y2"><a href="/videos/categories/x">Categories</a></div></div>` +
		`<div><a class="Footer-Freetour-Menu-Link" href="https://other.example/join">Join today</a><a class="Footer-Freetour-Menu-Link" href="/legal/tos">Terms of service</a>` +
		`<a class="Footer-Freetour-Menu-Link" href="https://shop.example/">Shop our toys</a><a class="Footer-Freetour-Menu-Link" href="/support">Support center</a></div>`

	page := `<html><body>` + footer + `<div class="Grid list">` + card(
		"1",
		"The First Scene",
	) + card(
		"2",
		"Second Scene Here",
	) +
		card(
			"3",
			"Third One",
		) + card(
		"4",
		"Number Four",
	) + `</div></body></html>`

	doc, err := htmlquery.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}

	got := Discover(doc, 5)
	if len(got) == 0 || got[0].Items != 4 ||
		got[0].Samples[1] != (Sample{Title: "Second Scene Here", URL: "/videos/2/v"}) {
		t.Fatalf("best: %+v", got)
	}

	doc, _ = htmlquery.Parse(strings.NewReader(`<html><body>` + footer + `</body></html>`))
	if got := Discover(doc, 5); len(got) != 0 {
		t.Errorf("footer only: %+v", got)
	}
}

// TestGuessDateFormat: the layout reads every date, text around them stays
// literal, day-first wins where both orders read them; ISO needs none.
func TestGuessDateFormat(t *testing.T) {
	items := []struct {
		dates  []string
		layout string
		ok     bool
	}{
		{[]string{"2024-01-12", "2024-02-01"}, "", true},
		{[]string{"2024-01-12T10:00:00Z"}, "", true},
		{[]string{"Added 12 Jan 2024", "Added 3 Feb 2024"}, "Added 2 Jan 2006", true},
		{[]string{"12.01.2023", "19.01.2023"}, "02.01.2006", true},
		{[]string{"March 5, 2021", "April 12, 2021"}, "January 2, 2006", true},
		{[]string{"01/13/2022", "02/01/2022"}, "01/02/2006", true}, // 13 can't be a month
		{[]string{"soon"}, "", false},
	}
	for itemIndex := range items {
		c := items[itemIndex]
		layout, ok := guessDateFormat(c.dates)
		if layout != c.layout || ok != c.ok {
			t.Errorf("%v: %q %v, want %q %v", c.dates, layout, ok, c.layout, c.ok)
		}
	}
}
