package api

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// partyCookie is the guest's secret, for the path of this party only.
const partyCookie = "gmd_party"

var (
	// The guests usually share one address (the host's Wi-Fi), so the
	// limits by address are wide and the narrow ones go by guest.
	partyJoinLimit   = &publicLimiter{hits: make(map[string][]time.Time), max: 100, window: 10 * time.Minute}
	partySearchLimit = &publicLimiter{hits: make(map[string][]time.Time), max: 60, window: time.Minute}

	// partySearches limits the searches that run at once.
	partySearches = make(chan struct{}, 2)
)

// partyGuestDo runs do with the running party and the guest of the request
// (nil before joining), under the lock; it answers itself when the party is
// over or, unless anyone may, without a guest.
func partyGuestDo(c *gin.Context, anyone bool, do func(p *party, secret string, g *partyGuest)) bool {
	c.Header("Cache-Control", "no-store")

	secret, _ := c.Cookie(partyCookie)

	parties.Lock()
	defer parties.Unlock()

	p := partyByToken(c.Param("token"), time.Now())
	if p == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": t("The party is over."), "over": true})

		return false
	}

	g := p.guests[secret]
	if g == nil && !anyone {
		c.JSON(http.StatusUnauthorized, gin.H{"error": t("Enter your name first."), "join": true})

		return false
	}

	do(p, secret, g)

	return true
}

// HandlePartyPage is the guests' page (/party/:token).
func HandlePartyPage(c *gin.Context) {
	c.Header("Cache-Control", "no-store")

	parties.Lock()
	running := partyByToken(c.Param("token"), time.Now()) != nil
	parties.Unlock()

	if !running {
		sharePage(c, http.StatusNotFound, t("The party is over."), html.P(
			html.Class("text-center fs-5 mb-0"),
			html.I(html.Class("fa-solid fa-champagne-glasses me-2 text-muted")),
			gomponents.Text(t("The party is over.")),
		))

		return
	}

	sharePageWide(c, http.StatusOK, t("Party"), "40rem", gomponents.Group([]gomponents.Node{
		html.StyleEl(gomponents.Raw(partyGuestCSS)),
		html.Div(html.ID("party")),
		html.Script(gomponents.Raw(logger.JoinStrings(
			"var partyRoot = ", jsString(logger.JoinStrings("/party/", c.Param("token"))), ";",
		))),
		html.Script(gomponents.Raw(partyGuestJS)),
	}))
}

// partyName is a guest's name without control characters, "" when it has no
// letter or digit.
func partyName(raw string) string {
	name := strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return ' '
		}

		return r
	}, raw)), " ")

	if utf8.RuneCountInString(name) > partyNameMax {
		name = strings.TrimSpace(string([]rune(name)[:partyNameMax]))
	}

	if !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return ""
	}

	return name
}

// join lets a guest in; a name somebody has gets a number.
func (p *party) join(secret, name string) *partyGuest {
	taken := func(n string) bool {
		for _, g := range p.guests {
			if strings.EqualFold(g.name, n) {
				return true
			}
		}

		return false
	}

	full := name
	for i := 2; taken(full); i++ {
		full = logger.JoinStrings(name, " ", strconv.Itoa(i))
	}

	g := &partyGuest{no: len(p.guests) + 1, name: full}

	p.guests[secret] = g

	return g
}

// HandlePartyJoin lets a guest in under a name (POST /party/:token/join).
func HandlePartyJoin(c *gin.Context) {
	name := partyName(c.PostForm("name"))

	partyGuestDo(c, true, func(p *party, _ string, g *partyGuest) {
		switch {
		case g != nil:
			c.Status(http.StatusNoContent)

			return
		case name == "":
			c.JSON(http.StatusBadRequest, gin.H{"error": t("Enter your name.")})

			return
		case len(p.guests) >= partyGuests || !partyJoinLimit.allow(c.ClientIP(), time.Now()):
			c.JSON(http.StatusTooManyRequests, gin.H{"error": t("Too many guests at once; try again later.")})

			return
		}

		secret := newShareToken()
		p.join(secret, name)

		c.SetSameSite(http.SameSiteLaxMode)
		c.SetCookie(partyCookie, secret, int(partyMaxAge/time.Second),
			logger.JoinStrings("/party/", p.token), "", requestIsHTTPS(c), true)
		c.Status(http.StatusNoContent)
	})
}

// guestState is what a guest's page shows; nothing of it tells more about
// the library than what was requested or plays.
func (p *party) guestState(secret string, g *partyGuest) gin.H {
	type request struct {
		partySong
		No    int    `json:"no"`
		Name  string `json:"name"`
		Votes int    `json:"votes"`
		Voted bool   `json:"voted"`
		Mine  bool   `json:"mine"`
		Waits bool   `json:"waits"`
		Prep  string `json:"prep,omitempty"`
	}

	list := func(sing bool) []request {
		out := make([]request, 0)

		for _, r := range p.queue(sing) {
			// A song that waits for the host shows only to who asked for it.
			if r.state == partyWaits && r.guest != secret {
				continue
			}

			x := request{
				partySong: r.partySong, No: r.no, Name: r.name, Votes: len(r.votes),
				Voted: r.votes[secret], Mine: r.guest == secret, Waits: r.state == partyWaits,
			}
			if sing && !x.Waits {
				x.Prep = r.prep()
			}

			out = append(out, x)
		}

		return out
	}

	return gin.H{
		"name": g.name, "blocked": g.blocked, "now": p.now, "requests": list(false), "singers": list(true),
		"karaoke": p.set.Karaoke, "approve": p.set.Approve, "quiz": p.quizState(secret, time.Now()),
	}
}

// HandlePartyState is what the page shows (/party/:token/state).
func HandlePartyState(c *gin.Context) {
	partyGuestDo(c, false, func(p *party, secret string, g *partyGuest) {
		g.seen = time.Now()

		c.JSON(http.StatusOK, p.guestState(secret, g))
	})
}

// HandlePartySearch finds songs to request (/party/:token/search?q=).
func HandlePartySearch(c *gin.Context) {
	var (
		set partySettings
		acc *userAccess
		ok  bool
	)

	q := strings.TrimSpace(c.Query("q"))

	partyGuestDo(c, false, func(p *party, secret string, g *partyGuest) {
		switch {
		case g.blocked:
			c.JSON(http.StatusForbidden, gin.H{"error": t("You can't request songs any more.")})
		case utf8.RuneCountInString(q) < 2 || len(q) > 200:
			c.JSON(http.StatusOK, gin.H{"songs": []partySong{}})
		case !partySearchLimit.allow(secret, time.Now()):
			c.JSON(http.StatusTooManyRequests, gin.H{"error": t("Too many at once; try again later.")})
		default:
			set, acc, ok = p.set, p.acc, true
		}
	})

	if !ok {
		return
	}

	// The search itself runs without the lock.
	select {
	case partySearches <- struct{}{}:
		defer func() { <-partySearches }()
	case <-c.Request.Context().Done():
		return
	}

	c.JSON(http.StatusOK, gin.H{"songs": append([]partySong{}, set.songs(acc, 0, q, 40)...)})
}

// partySongParam is the song of a request (id) when the party offers it.
func partySongParam(c *gin.Context, raw string) (partySong, bool) {
	var (
		set partySettings
		acc *userAccess
	)

	id, err := strconv.ParseUint(raw, 10, 32)
	if !partyGuestDo(c, false, func(p *party, _ string, _ *partyGuest) { set, acc = p.set, p.acc }) {
		return partySong{}, false
	}

	if err != nil || id == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": t("Unknown song")})

		return partySong{}, false
	}

	songs := set.songs(acc, uint(id), "", 1)
	if len(songs) == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": t("Unknown song")})

		return partySong{}, false
	}

	return songs[0], true
}

// HandlePartyRequest requests a song (POST /party/:token/request: id;
// sing=1 signs up to sing it).
func HandlePartyRequest(c *gin.Context) {
	song, ok := partySongParam(c, c.PostForm("id"))
	if !ok {
		return
	}

	partyGuestDo(c, false, func(p *party, secret string, g *partyGuest) {
		if msg := p.add(secret, song, c.PostForm("sing") == "1", time.Now()); msg != "" {
			c.JSON(http.StatusConflict, gin.H{"error": msg})

			return
		}

		p.prepare()

		c.JSON(http.StatusOK, p.guestState(secret, g))
	})
}

// HandlePartyVote gives or takes a vote for a request, or takes the guest's
// own request back (POST /party/:token/vote: no, do = up, down or drop).
func HandlePartyVote(c *gin.Context) {
	no, _ := strconv.Atoi(c.PostForm("no"))

	partyGuestDo(c, false, func(p *party, secret string, g *partyGuest) {
		r := p.request(no)
		if r != nil && r.open() && !g.blocked && (r.state == partyQueued || r.guest == secret) {
			switch c.PostForm("do") {
			case "up":
				r.votes[secret] = true
			case "down":
				if r.guest != secret {
					delete(r.votes, secret)
				}

			case "drop":
				if r.guest == secret {
					// Not "removed": the guest may want it again.
					p.list = slices.DeleteFunc(p.list, func(x *partyRequest) bool { return x == r })
				}
			}
		}

		c.JSON(http.StatusOK, p.guestState(secret, g))
	})
}

// HandlePartyCover is the cover of a song the party offers
// (/party/:token/cover/:id).
func HandlePartyCover(c *gin.Context) {
	song, ok := partySongParam(c, c.Param("id"))
	if !ok {
		return
	}

	serveCover(c, "album", song.db, false)
}

const partyGuestCSS = `
#party .pt-cover{width:3rem;height:3rem;object-fit:cover;border-radius:.4rem;background:rgba(128,128,128,.2);flex:none}
#party div.pt-cover{display:flex;align-items:center;justify-content:center;opacity:.7}
#party .pt-now{display:flex;gap:1rem;align-items:center}
#party .pt-now .pt-cover{width:5.5rem;height:5.5rem}
#party .pt-row{display:flex;gap:.75rem;align-items:center;padding:.45rem 0;border-top:1px solid rgba(128,128,128,.2)}
#party .pt-row>div{min-width:0;flex:1 1 auto;overflow-wrap:anywhere}
#party .btn{min-height:2.5rem}
#party .qz-a{display:block;width:100%;text-align:start;border:0;border-radius:.5rem;padding:.9rem 1rem;margin-top:.6rem;font-weight:600;overflow-wrap:anywhere}
#party .qz-a.no{opacity:.35}#party .qz-a.yes,#party .qz-a.mine{outline:.2rem solid var(--bs-body-color)}#party .qz-a.mine.no{opacity:.6}
#party .qz-time{height:.4rem;border-radius:.2rem;background:rgba(128,128,128,.3);overflow:hidden}#party .qz-time div{height:100%;background:var(--bs-primary)}
.qz-0{background:#1c5fc4}.qz-1{background:#b3261e}.qz-2{background:#8a5a00}.qz-3{background:#1e7a3c}.qz-0,.qz-1,.qz-2,.qz-3{color:#fff}
#party [hidden]{display:none!important}
`

// partyGuestJS is the guests' page: join with a name, search and request
// songs, vote for the others'.
const partyGuestJS = `
(function () {
	var root = document.getElementById('party'), state = null, timer = null;
	var el = function (tag, cls, text) { var e = document.createElement(tag); if (cls) { e.className = cls; } if (text !== undefined) { e.textContent = text; } return e; };
	var icon = function (name) { return el('i', 'fa-solid ' + name); };
	var button = function (cls, name, label, title, fn) {
		var b = el('button', 'btn btn-sm flex-shrink-0 ' + cls);
		b.type = 'button'; b.title = title; b.setAttribute('aria-label', title);
		b.appendChild(icon(name + (label ? ' me-1' : '')));
		if (label) { b.appendChild(document.createTextNode(label)); }
		b.addEventListener('click', function () { fn(b); });
		return b;
	};
	var cover = function (id) {
		var i = el('img', 'pt-cover'), none = el('div', 'pt-cover');
		none.appendChild(icon('fa-music'));
		if (!id) { return none; }
		i.alt = ''; i.loading = 'lazy';
		i.addEventListener('error', function () { i.replaceWith(none); });
		i.src = partyRoot + '/cover/' + id;
		return i;
	};
	var call = function (path, form) {
		return fetch(partyRoot + path, form ? { method: 'POST', credentials: 'same-origin', body: new URLSearchParams(form) } : { credentials: 'same-origin' })
			.then(function (r) {
				if (r.status === 204) { return {}; }
				return r.json().catch(function () { return {}; }).then(function (d) {
					if (r.ok) { return d; }
					if (d.over) { over(d.error); } else if (d.join) { join(); }
					throw new Error(d.error || 'HTTP ' + r.status);
				});
			});
	};
	var say = function (text, bad) {
		var n = root.querySelector('.pt-note');
		if (!n) { return; }
		n.textContent = text; n.hidden = !text;
		n.className = 'pt-note alert py-2 mt-3 mb-0 ' + (bad ? 'alert-warning' : 'alert-success');
		clearTimeout(n.timer);
		n.timer = setTimeout(function () { n.hidden = true; }, 5000);
	};

	function over(text) {
		clearTimeout(timer);
		root.replaceChildren(el('p', 'text-center fs-5 mb-0', text));
	}

	function join() {
		clearTimeout(timer);
		state = null;
		var form = el('form'), input = el('input', 'form-control form-control-lg mb-3'), label = el('label', 'form-label', _t('Your name')), bad = el('div', 'text-danger small mb-2');
		input.id = 'ptName'; input.maxLength = 30; input.required = true; input.autocomplete = 'given-name';
		label.htmlFor = 'ptName'; bad.setAttribute('role', 'alert');
		var go = el('button', 'btn btn-primary w-100', _t('Join the party'));
		var title = el('h1', 'h4 mb-3'); title.append(icon('fa-champagne-glasses me-2'), _t('Welcome to the party'));
		form.append(title, el('p', 'text-muted', _t('Choose the songs that play next. Everyone here sees your name with your songs.')), label, input, bad, go);
		form.addEventListener('submit', function (e) {
			e.preventDefault();
			go.disabled = true;
			call('/join', { name: input.value }).then(function () { frame(); load(); })
				.catch(function (err) { go.disabled = false; bad.textContent = err.message; });
		});
		root.replaceChildren(form);
		input.focus();
	}

	// frame builds the page once; draw fills what changes, so typing in the
	// search isn't disturbed.
	function frame() {
		root.innerHTML = '<div class="pt-quiz"></div><div class="pt-now"></div><div class="pt-note" role="status" hidden></div>' +
			'<div class="pt-songs"><label class="form-label mt-4 h6" for="ptSearch">' + _t('Request a song') + '</label>' +
			'<input type="search" class="form-control form-control-lg" id="ptSearch" autocomplete="off" placeholder="' + _t('Title, artist or album') + '">' +
			'<div class="pt-found mt-2"></div></div><div class="pt-singers"></div><div class="pt-list"></div><p class="pt-me small text-muted mt-3 mb-0"></p>';
		var input = root.querySelector('#ptSearch'), wait = null, last = 0;
		input.addEventListener('input', function () {
			clearTimeout(wait);
			wait = setTimeout(function () {
				var no = ++last, q = input.value.trim(), box = root.querySelector('.pt-found');
				if (q.length < 2) { box.replaceChildren(); return; }
				call('/search?q=' + encodeURIComponent(q)).then(function (d) {
					if (no !== last || !box.isConnected) { return; }
					box.replaceChildren.apply(box, d.songs.length ? d.songs.map(found) : [el('p', 'text-muted small mb-0', _t('Nothing found'))]);
				}).catch(function (e) { say(e.message, true); });
			}, 400);
		});
	}

	function text(song, more) {
		var d = el('div');
		d.append(el('div', 'fw-semibold', song.title), el('div', 'small text-muted', [song.artist, more].filter(Boolean).join(' · ')));
		return d;
	}

	function found(song) {
		var row = el('div', 'pt-row');
		var ask = function (sing) {
			return function (b) {
				b.disabled = true;
				call('/request', { id: song.id, sing: sing ? '1' : '' }).then(function (d) {
					say(sing ? _tf('You are signed up to sing: %s', song.title) : d.approve ? _tf('The host decides about: %s', song.title) : _tf('Requested: %s', song.title));
					draw(d);
				}).catch(function (e) { b.disabled = false; say(e.message, true); });
			};
		};
		row.append(cover(song.id), text(song, song.album), button('btn-primary', 'fa-plus', '', _t('Request this song'), ask(false)));
		if (state && state.karaoke) { row.append(button('btn-outline-primary', 'fa-microphone', '', _t('Sing this song'), ask(true))); }
		return row;
	}

	function quiz(z) {
		var box = root.querySelector('.pt-quiz'), key = z ? [z.phase, z.round, z.mine].join() : '';
		['.pt-now', '.pt-songs', '.pt-list', '.pt-singers'].forEach(function (s) { root.querySelector(s).classList.toggle('d-none', !!z); });
		if (box.dataset.key === key) { return; }
		box.dataset.key = key;
		box.replaceChildren();
		if (!z) { return; }
		if (z.phase === 'ready') { box.append(el('h2', 'h4', _t('Music quiz')), el('p', 'mb-0', _t('It starts in a moment. Listen, and tap the right answer: the faster, the more points.'))); return; }
		if (z.phase === 'end') {
			box.append(el('h2', 'h4', _t('The quiz is over')));
			box.append(el('p', 'fs-5', z.me ? _tf('Place %d with %d points', z.me.place, z.me.points) : _t('You didn’t answer this time.')));
			z.places.forEach(function (x) { var r = el('div', 'pt-row'); r.append(el('div', '', x.place + '. ' + x.name), el('span', 'fw-semibold', String(x.points))); box.append(r); });
			return;
		}
		box.append(el('div', 'small text-muted', _tf('Question %d of %d', z.round, z.rounds)),
			el('h2', 'h4', z.kind === 'title' ? _t('Which song is this?') : z.kind === 'artist' ? _t('Who is this?') : _t('From which year is this?')));
		var ask = z.phase === 'ask', open = ask && z.mine === undefined && z.left > 0 && !state.blocked;
		z.choices.forEach(function (text, i) {
			var b = el('button', 'qz-a qz-' + i + (i === z.mine ? ' mine' : '') + (ask ? z.mine !== undefined && i !== z.mine ? ' no' : '' : i === z.right ? ' yes' : ' no'), 'ABCD'[i] + '  ' + text);
			b.type = 'button'; b.disabled = !open;
			b.addEventListener('click', function () {
				box.querySelectorAll('button').forEach(function (x) { x.disabled = true; });
				call('/answer', { round: z.round, choice: i }).then(draw).catch(function (e) { box.dataset.key = ''; say(e.message, true); });
			});
			box.append(b);
		});
		if (ask) {
			var bar = el('div', 'qz-time mt-3'), fill = el('div');
			bar.append(fill); box.append(bar);
			fill.animate([{ width: z.left / (z.seconds * 10) + '%' }, { width: '0%' }], { duration: z.left, fill: 'forwards' });
			if (z.mine !== undefined) { box.append(el('p', 'text-muted mt-2 mb-0', _t('Your answer is in.'))); }
			return;
		}
		box.append(el('p', 'fs-5 fw-semibold mt-3 mb-1', z.mine === undefined ? _t('No answer') : z.mine === z.right ? _tf('Right! %d points', z.points) : _t('Wrong')),
			el('p', 'mb-1', [z.song.artist, z.song.title].filter(Boolean).join(' – ')));
		if (z.me) { box.append(el('p', 'text-muted mb-0', _tf('Place %d with %d points', z.me.place, z.me.points))); }
	}

	function draw(d) {
		state = d;
		if (root.querySelector('.pt-now')) { quiz(d.quiz); }
		var now = root.querySelector('.pt-now');
		if (!now) { return; }
		var key = JSON.stringify(d.now);
		if (now.dataset.key !== key) {
			now.dataset.key = key;
			now.replaceChildren();
			if (d.now.title) {
				var t = el('div');
				t.append(el('div', 'small text-muted', _t('Playing now')), el('div', 'fs-5 fw-bold', d.now.title), el('div', '', d.now.artist));
				now.append(cover(d.now.file), t);
			}
		}
		var post = function (no, what) { return function (b) { b.disabled = true; call('/vote', { no: no, 'do': what }).then(draw).catch(function (e) { say(e.message, true); }); }; };
		var prep = { working: _t('karaoke version is being made'), ready: _t('ready to sing'), nolyrics: _t('no lyrics found: choose another song'), failed: _t('karaoke version failed: choose another song') };
		var row = function (r) {
			var x = el('div', 'pt-row');
			x.append(cover(r.id), text(r, (r.waits ? _t('waits for the host') : r.mine ? _t('from you') : _tf('from %s', r.name)) + (r.prep ? ' · ' + prep[r.prep] : '')));
			return x;
		};
		// Rebuilt only when something changed, so a tap isn't lost.
		var fill = function (cls, title, list, make) {
			var box = root.querySelector(cls), k = JSON.stringify(list);
			if (box.dataset.key === k) { return; }
			box.dataset.key = k;
			box.replaceChildren();
			if (list.length) { box.append(el('h2', 'h6 mt-4', title)); list.forEach(function (r) { box.append(make(r)); }); }
		};
		fill('.pt-list', _t('Coming up'), d.requests, function (r) {
			var x = row(r);
			if (r.mine) { x.append(el('span', 'small text-nowrap', '♥ ' + r.votes), button('btn-outline-secondary', 'fa-xmark', '', _t('Take my song back'), post(r.no, 'drop'))); return x; }
			x.append(button(r.voted ? 'btn-danger' : 'btn-outline-danger', 'fa-heart', String(r.votes), r.voted ? _t('Take my vote back') : _t('I want to hear this, too'), post(r.no, r.voted ? 'down' : 'up')));
			return x;
		});
		fill('.pt-singers', _t('On stage next'), d.singers, function (r) {
			var x = row(r);
			if (r.mine) { x.append(button('btn-outline-secondary', 'fa-xmark', '', _t('Don’t sing it'), post(r.no, 'drop'))); }
			return x;
		});
		root.querySelector('.pt-songs').hidden = d.blocked;
		root.querySelector('.pt-me').textContent = d.blocked ? _t('You can\'t request songs any more.') : _tf('You are here as %s.', d.name);
	}

	function load() {
		clearTimeout(timer);
		if (document.hidden) { return; }
		call('/state').then(function (d) { if (!root.querySelector('.pt-now')) { frame(); } draw(d); timer = setTimeout(load, d.quiz ? 1000 : 4000); })
			.catch(function () { if (state) { timer = setTimeout(load, 8000); } });
	}
	document.addEventListener('visibilitychange', function () { if (state && !document.hidden) { load(); } });
	load();
})();
`
