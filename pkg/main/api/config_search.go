package api

import (
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// renderConfigSearch is the search box of the config pages: it filters the
// page's settings in the browser by label, help text, form name and the
// title of their section or group, and opens the sections with matches.
func renderConfigSearch() gomponents.Node {
	return html.Div(
		html.Class("gmd-config-search sticky-top py-2 mb-3"),
		html.Style("background: var(--bs-body-bg, #fff); z-index: 5;"),
		html.Div(
			html.Class("input-group"),
			html.Span(
				html.Class("input-group-text"),
				html.I(html.Class("fa-solid fa-magnifying-glass")),
			),
			html.Input(
				html.Type("search"),
				html.Class("form-control"),
				html.ID("gmdConfigSearch"),
				html.Placeholder(
					"Search all settings, also in closed sections (name, description, section)… press / to focus",
				),
				gomponents.Attr("aria-label", "Search settings"),
				html.AutoComplete("off"),
			),
			html.Span(
				html.Class("input-group-text small text-muted"),
				html.ID("gmdConfigSearchCount"),
			),
		),
		html.StyleEl(
			gomponents.Raw(
				".gmd-cs-hit{background:var(--bs-warning-bg-subtle);border-radius:.2rem;padding:0 .2rem}",
			),
		),
		html.Script(gomponents.Raw(configSearchJS)),
	)
}

const configSearchJS = `(function () {
	var input = document.getElementById('gmdConfigSearch');
	var count = document.getElementById('gmdConfigSearchCount');
	if (!input) { return; }
	var saved = null;

	function root() { return input.closest('.gmd-config-search').parentNode; }

	// The unit shown or hidden for a field: its grid column, else itself.
	function unitOf(field) {
		var col = field.closest('[class*="col-md-"], [class*="col-lg-"], [class*="col-12"]');
		return col && root().contains(col) ? col : field;
	}

	// Titles of the sections and groups around an element.
	function titlesOf(el) {
		var out = '';
		for (var n = el.parentElement; n && n !== root(); n = n.parentElement) {
			if (n.classList.contains('accordion-item')) {
				var h = n.querySelector(':scope > .accordion-header');
				if (h) { out += ' ' + h.textContent; }
			}
			if (n.classList.contains('card')) {
				var c = n.querySelector(':scope > .card-header, :scope > button.card-header');
				if (c) { out += ' ' + c.textContent; }
			}
		}
		return out;
	}

	// The field's own text without the options of its selects (a select
	// with an "htmlxpath" option isn't an XPath setting).
	function textOf(field) {
		var copy = field.cloneNode(true);
		copy.querySelectorAll('option, datalist').forEach(function (o) { o.remove(); });
		var names = Array.prototype.map.call(field.querySelectorAll('[name]'), function (e) { return e.name; }).join(' ');
		return (copy.textContent + ' ' + names + ' ' + titlesOf(field)).toLowerCase();
	}

	// The labels of the matching fields are marked.
	function mark(unit, on) {
		unit.querySelectorAll('.form-label, .form-check-label').forEach(function (l) { l.classList.toggle('gmd-cs-hit', on); });
	}

	function setOpen(collapse, open) {
		collapse.classList.toggle('show', open);
		var btn = root().querySelector('[data-bs-target="#' + CSS.escape(collapse.id) + '"]');
		if (btn) {
			btn.classList.toggle('collapsed', !open);
			btn.setAttribute('aria-expanded', open ? 'true' : 'false');
		}
	}

	function apply() {
		var terms = input.value.toLowerCase().split(/\s+/).filter(Boolean);
		var r = root();
		// Settings, not the Save areas (also .form-group).
		var fields = Array.prototype.slice.call(r.querySelectorAll('.form-group, .form-group-enhanced')).filter(function (f) {
			return !f.closest('.submit-group, .submit-group-enhanced') && f.querySelector('input, select, textarea');
		});
		var units = [];
		fields.forEach(function (f) { var u = unitOf(f); if (units.indexOf(u) < 0) { units.push(u); } });
		var containers = r.querySelectorAll('.accordion-item, .card, .array-item');

		if (!terms.length) {
			units.forEach(function (u) { u.classList.remove('cfg-search-hidden'); mark(u, false); });
			r.querySelectorAll('.gmd-cs-extra').forEach(function (e) { e.classList.remove('cfg-search-hidden', 'gmd-cs-extra'); });
			containers.forEach(function (c) { c.classList.remove('cfg-search-hidden'); });
			if (saved) { saved.forEach(function (s) { setOpen(s.el, s.open); }); saved = null; }
			count.textContent = '';
			return;
		}

		if (!saved) {
			saved = Array.prototype.map.call(r.querySelectorAll('.collapse[id]'), function (c) {
				return { el: c, open: c.classList.contains('show') };
			});
		}

		var shown = 0;
		units.forEach(function (u) {
			var text = textOf(u);
			var hit = !u.closest('.cfg-type-hidden, .cfg-kind-hidden, .cfg-role-hidden') && terms.every(function (t) { return text.indexOf(t) >= 0; });
			u.classList.toggle('cfg-search-hidden', !hit);
			mark(u, hit);
			if (hit) { shown++; }
		});

		// Columns without a field (Find, Generate buttons) follow the field
		// before them.
		units.forEach(function (u) {
			for (var n = u.nextElementSibling; n && units.indexOf(n) < 0 && !n.querySelector('.form-group, .form-group-enhanced'); n = n.nextElementSibling) {
				n.classList.add('gmd-cs-extra');
				n.classList.toggle('cfg-search-hidden', u.classList.contains('cfg-search-hidden'));
			}
		});

		Array.prototype.slice.call(containers).reverse().forEach(function (c) {
			var any = units.some(function (u) { return c.contains(u) && !u.classList.contains('cfg-search-hidden'); });
			c.classList.toggle('cfg-search-hidden', !any);
		});

		r.querySelectorAll('.collapse[id]').forEach(function (c) {
			var any = units.some(function (u) { return c.contains(u) && !u.classList.contains('cfg-search-hidden'); });
			setOpen(c, any);
		});

		count.textContent = shown + (shown === 1 ? ' setting' : ' settings');
	}

	var timer;
	input.addEventListener('input', function () { clearTimeout(timer); timer = setTimeout(apply, 120); });
	input.addEventListener('keydown', function (e) {
		if (e.key === 'Escape') { input.value = ''; apply(); }
		if (e.key === 'Enter') { e.preventDefault(); }
	});
	document.addEventListener('keydown', function (e) {
		var t = e.target;
		if (e.key === '/' && !(t.matches && t.matches('input, textarea, select, [contenteditable]'))) {
			e.preventDefault();
			input.focus();
		}
	});
	// Re-run after the media filter has applied its changes.
	document.addEventListener('change', function (e) {
		if (input.value && e.target.id === 'cfgTypeFilter') { setTimeout(apply, 0); }
	});
	// Rows added later (Add buttons) are filtered too.
	document.addEventListener('htmx:afterSwap', function () { if (input.value) { setTimeout(apply, 0); } });
})();`
