package api

// The item menus of the Photos and Games pages (right click, long press on
// phones, or an item's "⋮"): gmdMenu shows a list of actions at a point.
// The Library has its own (library_menu.go), which asks the server first.

// ctxMenuCSS styles the menus and the items' "⋮".
const ctxMenuCSS = `
.gmd-menu{position:fixed;z-index:2000;min-width:14rem;max-width:20rem;max-height:80vh;overflow-y:auto}
.gmd-menu .dropdown-item i{width:1.25rem}
.gmd-more{position:absolute;right:.3rem;bottom:.3rem;width:1.9rem;height:1.9rem;border:0;border-radius:50%;background:rgba(0,0,0,.6);color:#fff;
 display:flex;align-items:center;justify-content:center;opacity:0;transition:opacity .15s;z-index:3}
.ph-tile:hover>.gmd-more,.gm-card:hover>.gm-art>.gmd-more,.gmd-more:focus-visible{opacity:1}
@media (hover:none){.gmd-more{opacity:.85}}
`

// ctxMenuJS: gmdMenu(x, y, title, items) shows a menu; an item is
// { icon, label, fn, danger } or the string '-' for a divider.
const ctxMenuJS = `
var gmdMenuEl = null;

function gmdMenuClose() { if (gmdMenuEl) { gmdMenuEl.remove(); gmdMenuEl = null; } }

function gmdMenu(x, y, title, items) {
	gmdMenuClose();
	var m = document.createElement('div');
	m.className = 'dropdown-menu show shadow gmd-menu';
	m.setAttribute('role', 'menu');
	var h = document.createElement('h6');
	h.className = 'dropdown-header text-truncate';
	h.textContent = title || '';
	m.appendChild(h);
	items.forEach(function (it) {
		if (it === '-') { var hr = document.createElement('hr'); hr.className = 'dropdown-divider'; m.appendChild(hr); return; }
		var b = document.createElement('button');
		b.type = 'button';
		b.className = 'dropdown-item' + (it.danger ? ' text-danger' : '');
		b.setAttribute('role', 'menuitem');
		var i = document.createElement('i');
		i.className = 'fa-solid ' + it.icon + ' me-2';
		b.appendChild(i);
		b.appendChild(document.createTextNode(it.label));
		b.addEventListener('click', function (e) { e.preventDefault(); e.stopPropagation(); gmdMenuClose(); it.fn(); });
		m.appendChild(b);
	});
	// No item after a divider at the end.
	while (m.lastChild && m.lastChild.tagName === 'HR') { m.lastChild.remove(); }
	document.body.appendChild(m);
	gmdMenuEl = m;
	var w = m.offsetWidth, ht = m.offsetHeight;
	m.style.left = Math.max(4, Math.min(x, window.innerWidth - w - 4)) + 'px';
	m.style.top = Math.max(4, Math.min(y, window.innerHeight - ht - 4)) + 'px';
}

// gmdMenuBelow opens a menu below an item's "⋮".
function gmdMenuBelow(btn, e, open) {
	e.preventDefault();
	e.stopPropagation();
	var r = btn.getBoundingClientRect();
	open(r.left, r.bottom + 4);
}

document.addEventListener('click', function (e) { if (gmdMenuEl && !gmdMenuEl.contains(e.target)) { gmdMenuClose(); } }, true);
document.addEventListener('keydown', function (e) { if (e.key === 'Escape') { gmdMenuClose(); } });
window.addEventListener('resize', gmdMenuClose);
window.addEventListener('scroll', function (e) { if (gmdMenuEl && !gmdMenuEl.contains(e.target)) { gmdMenuClose(); } }, true);
`
