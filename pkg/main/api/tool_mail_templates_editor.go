package api

// The visual editor of Mail Templates in the browser: it edits the mail
// (mailVisual) as JSON in the form's "visual" field; the server writes the
// template from it (mailVisualSource) for the preview and for saving.

const mailVisualCSS = `
#mailVisPane .mtv-bar { position: sticky; top: 0; z-index: 6; }
#mailVisPane .mtv-bar .form-select { max-width: 13rem; }
#mailVisPane .mtv-frame { background: #f1f3f5; border-radius: 10px; padding: 16px 12px; }
#mailVisPane .mtv-mail { max-width: 600px; margin: 0 auto; background: #fff; color: #212529; border-radius: 10px; overflow: hidden;
	box-shadow: 0 1px 3px rgba(0,0,0,.08); font-family: -apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif; font-size: 15px; line-height: 1.55; }
#mailVisPane .mtv-mail-head { background: #222e3c; color: #fff; padding: 14px 24px; font-size: 19px; font-weight: 600; }
#mailVisPane .mtv-mail-body { padding: 16px 24px 8px; }
#mailVisPane .mtv-mail-foot { padding: 10px 24px; border-top: 1px solid #e9ecef; font-size: 12px; color: #6c757d; }
#mailVisPane .mtv-block { position: relative; border: 1px dashed transparent; border-radius: 6px; padding: 4px 8px; margin: 0 -8px 4px; }
#mailVisPane .mtv-mail-body { padding-top: 40px; }
#mailVisPane .mtv-block:hover, #mailVisPane .mtv-block:focus-within { border-color: #adb5bd; background: #fcfcfd; }
#mailVisPane .mtv-block.mtv-cond { border-left: 3px solid #fd7e14; }
#mailVisPane .mtv-tools { display: none; position: absolute; left: -1px; right: -1px; bottom: 100%; z-index: 5; padding: 3px 4px; background: #fff;
	border: 1px solid #adb5bd; border-bottom: 0; border-radius: 6px 6px 0 0; font-family: var(--bs-body-font-family); font-size: 13px; }
#mailVisPane .mtv-block:hover, #mailVisPane .mtv-block:focus-within { z-index: 4; }
#mailVisPane .mtv-block:hover .mtv-tools, #mailVisPane .mtv-block:focus-within .mtv-tools { display: flex; }
#mailVisPane .mtv-tools .form-select { width: auto; max-width: 13rem; padding-top: 0; padding-bottom: 0; font-size: 12px; }
#mailVisPane .mtv-cond-tag { font-size: 11px; color: #c35a00; font-weight: 600; }
#mailVisPane .mtv-edit { outline: none; min-height: 1.5em; cursor: text; }
#mailVisPane .mtv-edit:focus { box-shadow: 0 0 0 2px rgba(59,125,221,.35); border-radius: 4px; }
#mailVisPane .mtv-edit:empty::before { content: 'type here'; color: #adb5bd; }
#mailVisPane .mtv-chip { display: inline-block; padding: 0 6px; margin: 0 1px; border-radius: 4px; background: #e7f1ff; color: #0b5ed7;
	border: 1px solid #b6d4fe; font-family: Consolas,Menlo,monospace; font-size: .85em; font-weight: normal; line-height: 1.5; cursor: default; }
#mailVisPane .mtv-if { background: #fff3cd; border-bottom: 2px dotted #fd7e14; border-radius: 3px; padding: 0 2px; }
#mailVisPane .mtv-if::before { content: attr(data-label); font-size: 10px; color: #c35a00; font-weight: 600; margin-right: 4px; vertical-align: super; }
#mailVisPane .mtv-a { color: #3b7ddd; text-decoration: underline; }
#mailVisPane .mtv-heading { font-size: 18px; font-weight: 600; }
#mailVisPane .mtv-text-muted { color: #6c757d; }
#mailVisPane .mtv-text-small { color: #6c757d; font-size: 13px; }
#mailVisPane .mtv-text-caption { color: #6c757d; font-size: 12px; }
#mailVisPane .mtv-badge { display: inline-block; padding: 3px 10px; border-radius: 999px; font-size: 12px; font-weight: 600; color: #fff; min-width: 3em; }
#mailVisPane .mtv-badge .mtv-chip, #mailVisPane .mtv-btn .mtv-chip { background: rgba(255,255,255,.85); }
#mailVisPane .mtv-note { padding: 8px 12px; border-left: 4px solid #dee2e6; }
#mailVisPane .mtv-note-accent { padding: 12px 16px; border-left-color: #3b7ddd; background: #f8f9fa; }
#mailVisPane .mtv-note-muted { color: #6c757d; font-size: 13px; }
#mailVisPane .mtv-value { padding: 12px 16px; background: #f8f9fa; border-radius: 8px; }
#mailVisPane .mtv-value-label { color: #6c757d; }
#mailVisPane .mtv-value-value { font-size: 18px; font-weight: 600; font-family: Consolas,Menlo,monospace; }
#mailVisPane .mtv-details { width: 100%; background: #f8f9fa; border-radius: 8px; }
#mailVisPane .mtv-details td { padding: 6px 12px; vertical-align: top; }
#mailVisPane .mtv-details td.mtv-label { color: #6c757d; width: 120px; }
#mailVisPane .mtv-details td.mtv-mono { font-family: Consolas,Menlo,monospace; }
#mailVisPane .mtv-details td.mtv-rowtools { width: 1%; white-space: nowrap; font-family: var(--bs-body-font-family); visibility: hidden; }
#mailVisPane .mtv-block:hover td.mtv-rowtools, #mailVisPane .mtv-block:focus-within td.mtv-rowtools { visibility: visible; }
#mailVisPane .mtv-details tr.mtv-cond td:first-child { border-left: 3px solid #fd7e14; }
#mailVisPane .mtv-btn { display: inline-block; background: #3b7ddd; color: #fff; padding: 10px 20px; border-radius: 6px; font-weight: 600; min-width: 4em; }
#mailVisPane .mtv-swatch { width: 18px; height: 18px; border-radius: 50%; border: 2px solid #fff; box-shadow: 0 0 0 1px #adb5bd; padding: 0; }
#mailVisPane .mtv-swatch.active { box-shadow: 0 0 0 2px #212529; }
#mailVisPane .mtv-palette { position: sticky; top: 0; }
#mailVisPane .mtv-palette .list-group { max-height: 50vh; overflow: auto; }
#mailVisPane .mtv-palette .list-group-item { font-size: 13px; }
`

const mailVisualJS = `
(function () {
	var dataEl = document.getElementById('mailVisData');
	var pane = document.getElementById('mailVisPane');
	var form = document.getElementById('mailTplForm');
	if (!dataEl || !pane || !form) { return; }
	var data = JSON.parse(dataEl.textContent);
	var hidden = form.querySelector('input[name=visual]');
	var modeIn = form.querySelector('input[name=mode]');
	var codePane = document.getElementById('mailCodePane');
	var csrf = form.querySelector('input[name=csrf_token]').value;
	var isLayout = !!data.layout;
	var fields = (data.fields || []).filter(function (f) { return !isLayout || (f.name !== 'Push' && f.name !== 'Brand.Icon'); });
	var byName = {};
	fields.forEach(function (f) { byName[f.name] = f; });
	var model = data.model;
	var esc = function (s) { var d = document.createElement('div'); d.textContent = s == null ? '' : String(s); return d.innerHTML; };
	var el = function (tag, cls, html) { var e = document.createElement(tag); if (cls) { e.className = cls; } if (html != null) { e.innerHTML = html; } return e; };
	var fieldsOf = function (kinds) { return fields.filter(function (f) { return kinds.indexOf(f.kind) >= 0; }); };
	var notify = function (type, msg) { if (typeof showToaster === 'function') { showToaster(type, msg); } else { alert(msg); } };

	var COLORS = [['#3b7ddd', 'Blue'], ['#198754', 'Green'], ['#dc3545', 'Red'], ['#fd7e14', 'Orange'], ['#6f42c1', 'Purple'], ['#6c757d', 'Gray'], ['#212529', 'Black']];
	var TYPES = {
		heading: { label: 'Heading', icon: 'fa-heading', help: 'A title in large bold letters.' },
		text: { label: 'Text', icon: 'fa-paragraph', help: 'A paragraph: text, fields, bold parts, links.' },
		badge: { label: 'Badge', icon: 'fa-tag', help: 'A small colored label, e.g. "New request".' },
		details: { label: 'Details table', icon: 'fa-table-list', help: 'Label and value lines in a gray box, e.g. user name and mail.' },
		value: { label: 'Highlighted value', icon: 'fa-key', help: 'One value shown big, e.g. a password.' },
		note: { label: 'Quote box', icon: 'fa-quote-left', help: 'Text with a line at the side, e.g. the account\u2019s message.' },
		button: { label: 'Button', icon: 'fa-hand-pointer', help: 'A button to an address of the mail; shown only when the address is there.' },
		list: { label: 'List', icon: 'fa-list-ul', help: 'One line per entry of a list field.' },
		divider: { label: 'Divider', icon: 'fa-minus', help: 'A thin line.' }
	};

	// ---- conditions ----
	function condOps(f) {
		if (f.kind === 'flag') { return [['set', 'is on'], ['unset', 'is off']]; }
		if (f.kind === 'number') { return [['one', 'is 1'], ['notone', 'is not 1'], ['set', 'is not 0'], ['unset', 'is 0']]; }
		if (f.kind === 'list') { return [['set', 'has entries'], ['unset', 'has no entries']]; }
		return [['set', 'has a value'], ['unset', 'is empty']];
	}
	function condLabel(c) {
		if (!c) { return ''; }
		var f = byName[c.f] || { name: c.f, kind: 'text' };
		var op = condOps(f).filter(function (o) { return o[0] === (c.op || 'set'); })[0];
		return c.f + ' ' + (op ? op[1] : c.op);
	}
	function condOptions(cur, first) {
		var h = '<option value="">' + esc(first) + '</option>';
		fields.forEach(function (f) {
			h += '<optgroup label="' + esc(f.name + ' - ' + f.desc) + '">';
			condOps(f).forEach(function (o) {
				var on = cur && cur.f === f.name && (cur.op || 'set') === o[0];
				h += '<option value="' + esc(f.name + '|' + o[0]) + '"' + (on ? ' selected' : '') + '>Only if ' + esc(f.name + ' ' + o[1]) + '</option>';
			});
			h += '</optgroup>';
		});
		return h;
	}
	function condSelect(cur, onChange) {
		var s = el('select', 'form-select form-select-sm', condOptions(cur, 'Always shown'));
		s.title = 'When this is shown';
		s.addEventListener('change', function () { var v = s.value.split('|'); onChange(s.value ? { f: v[0], op: v[1] } : undefined); });
		return s;
	}

	// ---- text with fields ----
	var active = null, activeRange = null;
	function chip(f, fn) {
		var c = el('span', 'mtv-chip');
		c.contentEditable = 'false';
		c.dataset.f = f;
		if (fn) { c.dataset.fn = fn; }
		c.textContent = fn === 'count' ? 'number of ' + f : f;
		c.title = byName[f] ? (fn === 'count' ? 'how many entries ' : '') + byName[f].desc : 'field ' + f;
		return c;
	}
	function toDOM(spans, parent) {
		(spans || []).forEach(function (s) {
			var e;
			if (s.f) { e = chip(s.f, s.fn); }
			else if (s.br) { e = document.createElement('br'); }
			else if (s.if) { e = el('span', 'mtv-if'); e.dataset.f = s.if.f; e.dataset.op = s.if.op || 'set'; e.dataset.label = 'only if ' + condLabel(s.if); toDOM(s.kids, e); }
			else if (s.href) { e = el('a', 'mtv-a'); e.dataset.href = s.href; e.title = 'Link to ' + s.href; toDOM(s.kids, e); }
			else if (s.b) { e = document.createElement('b'); toDOM(s.kids, e); }
			else { e = document.createTextNode(s.t || ''); }
			parent.appendChild(e);
		});
	}
	function fromDOM(node) {
		var out = [];
		var text = function (t) {
			t = t.replace(/\u00a0/g, ' ').replace(/\u200b/g, '');
			if (!t) { return; }
			var l = out[out.length - 1];
			if (l && typeof l.t === 'string') { l.t += t; } else { out.push({ t: t }); }
		};
		Array.prototype.forEach.call(node.childNodes, function (n) {
			if (n.nodeType === 3) { text(n.nodeValue); return; }
			if (n.nodeType !== 1) { return; }
			var kids;
			if (n.classList.contains('mtv-chip')) { var s = { f: n.dataset.f }; if (n.dataset.fn) { s.fn = n.dataset.fn; } out.push(s); }
			else if (n.tagName === 'BR') { out.push({ br: true }); }
			else if (n.classList.contains('mtv-if')) { kids = fromDOM(n); if (kids.length) { out.push({ if: { f: n.dataset.f, op: n.dataset.op }, kids: kids }); } }
			else if (n.classList.contains('mtv-a')) { kids = fromDOM(n); if (kids.length) { out.push({ href: n.dataset.href, kids: kids }); } }
			else if (n.tagName === 'B' || n.tagName === 'STRONG' || (n.style && (n.style.fontWeight === 'bold' || +n.style.fontWeight >= 600))) { kids = fromDOM(n); if (kids.length) { out.push({ b: true, kids: kids }); } }
			else if (n.tagName === 'DIV' || n.tagName === 'P') { if (out.length) { out.push({ br: true }); } out = out.concat(fromDOM(n)); }
			else { out = out.concat(fromDOM(n)); }
		});
		while (out.length && out[out.length - 1].br) { out.pop(); }
		return out;
	}
	// editor is an editable text; opts.single: one line, opts.plain: no
	// bold and links (the subject).
	function editor(spans, onChange, opts) {
		opts = opts || {};
		var e = el(opts.tag || 'div', 'mtv-edit ' + (opts.cls || ''));
		e.contentEditable = 'true';
		e._opts = opts;
		toDOM(spans, e);
		e._changed = function () { onChange(fromDOM(e)); };
		e.addEventListener('input', e._changed);
		// The cursor right away: selectionchange comes later, after a quick
		// click into the field list it may not have come yet.
		['input', 'keyup', 'mouseup'].forEach(function (ev) { e.addEventListener(ev, function () { keepRange(e); }); });
		e.addEventListener('focus', function () { active = e; updateBar(); });
		e.addEventListener('keydown', function (ev) {
			if (ev.key === 'Enter') {
				ev.preventDefault();
				if (!opts.single && !document.execCommand('insertLineBreak')) { insertNode(document.createElement('br')); }
			}
			if (opts.plain && (ev.ctrlKey || ev.metaKey) && /^[biu]$/i.test(ev.key)) { ev.preventDefault(); }
		});
		e.addEventListener('paste', function (ev) {
			ev.preventDefault();
			var t = (ev.clipboardData || window.clipboardData).getData('text/plain');
			if (opts.single) { t = t.replace(/\s*\n\s*/g, ' '); }
			document.execCommand('insertText', false, t);
		});
		e.addEventListener('drop', function (ev) { ev.preventDefault(); });
		return e;
	}
	function keepRange(e) {
		var sel = window.getSelection();
		if (sel.rangeCount && e.contains(sel.getRangeAt(0).commonAncestorContainer)) { active = e; activeRange = sel.getRangeAt(0).cloneRange(); }
	}
	document.addEventListener('selectionchange', function () {
		var sel = window.getSelection();
		if (!active || !sel.rangeCount) { return; }
		var r = sel.getRangeAt(0);
		if (active.contains(r.commonAncestorContainer)) { activeRange = r.cloneRange(); updateBar(); }
	});
	function restore() {
		if (!active || !document.body.contains(active)) { notify('warning', 'Click into a text of the mail first.'); return null; }
		active.focus();
		var r = activeRange && active.contains(activeRange.commonAncestorContainer) ? activeRange : null;
		if (!r) { r = document.createRange(); r.selectNodeContents(active); r.collapse(false); }
		var sel = window.getSelection();
		sel.removeAllRanges();
		sel.addRange(r);
		return r;
	}
	function caretAfter(node) {
		var r = document.createRange();
		r.setStartAfter(node);
		r.collapse(true);
		var sel = window.getSelection();
		sel.removeAllRanges();
		sel.addRange(r);
		activeRange = r.cloneRange();
	}
	function insertNode(node) {
		var r = restore();
		if (!r) { return; }
		r.deleteContents();
		r.insertNode(node);
		caretAfter(node);
		active._changed();
	}
	function wrapWith(w, placeholder) {
		var r = restore();
		if (!r) { return; }
		if (r.collapsed) { w.appendChild(document.createTextNode(placeholder)); } else { w.appendChild(r.extractContents()); }
		r.insertNode(w);
		var nr = document.createRange();
		nr.selectNodeContents(w);
		var sel = window.getSelection();
		sel.removeAllRanges();
		sel.addRange(nr);
		activeRange = nr.cloneRange();
		active._changed();
	}
	function around(selector) {
		if (!active || !activeRange) { return null; }
		var n = activeRange.startContainer;
		while (n && n !== active) {
			if (n.nodeType === 1 && n.matches(selector)) { return n; }
			n = n.parentNode;
		}
		return null;
	}
	function unwrap() {
		var n = around('.mtv-if, .mtv-a, b, strong');
		if (!n) { notify('info', 'Put the cursor into a bold part, a link or a condition to remove it.'); return; }
		while (n.firstChild) { n.parentNode.insertBefore(n.firstChild, n); }
		n.remove();
		active._changed();
		render();
	}

	// ---- the format bar ----
	var bar = null;
	function makeBar() {
		var b = el('div', 'mtv-bar card card-body py-2 px-2 mb-2 d-flex flex-row flex-wrap align-items-center gap-2');
		var fieldSel = el('select', 'form-select form-select-sm w-auto mtv-bar-field', '<option value="">+ Insert field</option>' + fields.map(function (f) {
			return '<option value="' + esc(f.name) + '">' + esc(f.name + ' - ' + f.desc) + '</option>' +
				(f.kind === 'list' ? '<option value="' + esc(f.name) + '|count">' + esc('number of ' + f.name) + '</option>' : '');
		}).join(''));
		fieldSel.addEventListener('change', function () {
			if (!fieldSel.value) { return; }
			var v = fieldSel.value.split('|');
			fieldSel.value = '';
			insertNode(chip(v[0], v[1]));
		});
		var bold = el('button', 'btn btn-sm btn-outline-secondary mtv-bar-bold', '<i class="fa-solid fa-bold"></i>');
		bold.type = 'button';
		bold.title = 'Bold (Ctrl+B)';
		bold.addEventListener('mousedown', function (ev) { ev.preventDefault(); });
		bold.addEventListener('click', function () { if (restore()) { document.execCommand('bold'); active._changed(); } });
		var links = fieldsOf(['link']);
		var linkSel = el('select', 'form-select form-select-sm w-auto mtv-bar-link', '<option value="">Link to...</option>' + links.map(function (f) {
			return '<option value="' + esc(f.name) + '">' + esc(f.name + ' - ' + f.desc) + '</option>';
		}).join(''));
		linkSel.title = 'Make the selected text a link to an address of the mail';
		linkSel.addEventListener('change', function () {
			if (!linkSel.value) { return; }
			var a = el('a', 'mtv-a');
			a.dataset.href = linkSel.value;
			a.title = 'Link to ' + linkSel.value;
			linkSel.value = '';
			wrapWith(a, 'link text');
		});
		var condSel = el('select', 'form-select form-select-sm w-auto mtv-bar-cond', condOptions(null, 'Show only if...'));
		condSel.title = 'Show the selected text only under a condition';
		condSel.addEventListener('change', function () {
			if (!condSel.value) { return; }
			var v = condSel.value.split('|');
			condSel.value = '';
			var s = el('span', 'mtv-if');
			s.dataset.f = v[0];
			s.dataset.op = v[1];
			s.dataset.label = 'only if ' + condLabel({ f: v[0], op: v[1] });
			wrapWith(s, 'text');
		});
		var rm = el('button', 'btn btn-sm btn-outline-secondary mtv-bar-remove', '<i class="fa-solid fa-eraser me-1"></i>Remove');
		rm.type = 'button';
		rm.title = 'Remove the bold, link or condition the cursor is in (the text stays)';
		rm.addEventListener('mousedown', function (ev) { ev.preventDefault(); });
		rm.addEventListener('click', unwrap);
		var hint = el('span', 'small text-muted ms-auto mtv-bar-hint', 'Click into a text to edit it.');
		[fieldSel, bold, linkSel, condSel, rm, hint].forEach(function (x) { b.appendChild(x); });
		return b;
	}
	function updateBar() {
		if (!bar) { return; }
		var on = active && document.body.contains(active);
		var plain = on && active._opts.plain;
		bar.querySelector('.mtv-bar-field').disabled = !on;
		bar.querySelector('.mtv-bar-cond').disabled = !on;
		bar.querySelector('.mtv-bar-remove').disabled = !on;
		bar.querySelector('.mtv-bar-bold').disabled = !on || plain;
		bar.querySelector('.mtv-bar-link').disabled = !on || plain || !!around('.mtv-a');
		bar.querySelector('.mtv-bar-hint').textContent = on ? (active._opts.name || 'Text') : 'Click into a text to edit it.';
	}

	// ---- blocks ----
	function changed() {
		hidden.value = JSON.stringify(model);
		clearTimeout(changed.t);
		changed.t = setTimeout(function () { var p = form.querySelector('.mail-tpl-preview'); if (p) { p.click(); } }, 900);
	}
	function setter(obj, key, name) { return function (spans) { obj[key] = spans; changed(); }; }
	function select(options, cur, onChange, title) {
		var s = el('select', 'form-select form-select-sm', options.map(function (o) {
			return '<option value="' + esc(o[0]) + '"' + (o[0] === (cur || '') ? ' selected' : '') + '>' + esc(o[1]) + '</option>';
		}).join(''));
		if (title) { s.title = title; }
		s.addEventListener('change', function () { onChange(s.value); });
		return s;
	}
	function toolButton(icon, title, fn, disabled) {
		var b = el('button', 'btn btn-sm btn-outline-secondary py-0', '<i class="fa-solid ' + icon + '"></i>');
		b.type = 'button';
		b.title = title;
		b.setAttribute('aria-label', title);
		b.disabled = !!disabled;
		b.addEventListener('click', fn);
		return b;
	}
	function newBlock(type) {
		var link = fieldsOf(['link'])[0], list = fieldsOf(['list'])[0], text = fieldsOf(['text'])[0];
		switch (type) {
		case 'heading': return { type: type, spans: [{ t: 'Heading' }] };
		case 'text': return { type: type, spans: [{ t: 'Text' }] };
		case 'badge': return { type: type, color: '#3b7ddd', spans: [{ t: 'Label' }] };
		case 'details': return { type: type, rows: [{ label: [{ t: 'Label' }], value: text ? [{ f: text.name }] : [{ t: 'Value' }] }] };
		case 'value': return { type: type, spans: [{ t: 'Label' }], value: text ? [{ f: text.name }] : [{ t: 'Value' }] };
		case 'note': return { type: type, spans: text ? [{ f: text.name }] : [{ t: 'Text' }] };
		case 'button': return { type: type, field: link ? link.name : '', spans: [{ t: 'Open' }] };
		case 'list': return { type: type, field: list ? list.name : '' };
		}
		return { type: type };
	}
	function blockEl(b, i) {
		var w = el('div', 'mtv-block' + (b.if ? ' mtv-cond' : ''));
		var t = TYPES[b.type] || { label: b.type, icon: 'fa-square' };
		var tools = el('div', 'mtv-tools flex-nowrap align-items-center gap-1');
		tools.appendChild(el('span', 'badge text-bg-light border me-1', '<i class="fa-solid ' + t.icon + ' me-1"></i>' + esc(t.label)));
		tools.appendChild(condSelect(b.if, function (c) { b.if = c; changed(); render(); }));
		var content = el('div', 'mtv-content');
		switch (b.type) {
		case 'heading':
			content.appendChild(editor(b.spans, setter(b, 'spans'), { single: true, cls: 'mtv-heading', name: 'Heading' }));
			break;
		case 'text':
			tools.appendChild(select([['', 'Normal'], ['muted', 'Gray'], ['small', 'Small, gray'], ['caption', 'Caption (small label)']], b.style, function (v) { b.style = v || undefined; changed(); render(); }, 'Look'));
			content.appendChild(editor(b.spans, setter(b, 'spans'), { cls: 'mtv-text-' + (b.style || 'normal'), name: 'Text' }));
			break;
		case 'badge':
			COLORS.forEach(function (c) {
				var s = el('button', 'mtv-swatch' + ((b.color || '#3b7ddd').toLowerCase() === c[0] ? ' active' : ''));
				s.type = 'button';
				s.title = c[1];
				s.setAttribute('aria-label', c[1]);
				s.style.background = c[0];
				s.addEventListener('click', function () { b.color = c[0]; changed(); render(); });
				tools.appendChild(s);
			});
			var be = editor(b.spans, setter(b, 'spans'), { single: true, tag: 'span', cls: 'mtv-badge', name: 'Badge' });
			be.style.background = b.color || '#3b7ddd';
			content.appendChild(be);
			break;
		case 'note':
			tools.appendChild(select([['', 'Plain'], ['accent', 'Highlighted'], ['muted', 'Gray, small']], b.style, function (v) { b.style = v || undefined; changed(); render(); }, 'Look'));
			content.appendChild(editor(b.spans, setter(b, 'spans'), { cls: 'mtv-note mtv-note-' + (b.style || 'plain'), name: 'Quote box' }));
			break;
		case 'value':
			var box = el('div', 'mtv-value');
			box.appendChild(editor(b.spans, setter(b, 'spans'), { single: true, cls: 'mtv-value-label', name: 'Label of the value' }));
			box.appendChild(editor(b.value, setter(b, 'value'), { single: true, cls: 'mtv-value-value', name: 'Value' }));
			content.appendChild(box);
			break;
		case 'details':
			var table = el('table', 'mtv-details');
			(b.rows || []).forEach(function (r, ri) {
				var tr = el('tr', r.if ? 'mtv-cond' : '');
				var l = el('td', 'mtv-label'), v = el('td', r.mono ? 'mtv-mono' : ''), rt = el('td', 'mtv-rowtools');
				l.appendChild(editor(r.label, setter(r, 'label'), { single: true, name: 'Label' }));
				v.appendChild(editor(r.value, setter(r, 'value'), { single: true, name: 'Value' }));
				if (r.if) { v.appendChild(el('div', 'mtv-cond-tag', 'Only if ' + esc(condLabel(r.if)))); }
				var rs = condSelect(r.if, function (c) { r.if = c; changed(); render(); });
				rs.className += ' d-inline-block';
				rs.style.width = '9rem';
				rt.appendChild(rs);
				rt.appendChild(toolButton('fa-font', r.mono ? 'Normal letters' : 'Typewriter letters (codes, passwords)', function () { r.mono = !r.mono || undefined; changed(); render(); }));
				rt.appendChild(toolButton('fa-arrow-up', 'Move the line up', function () { b.rows.splice(ri - 1, 0, b.rows.splice(ri, 1)[0]); changed(); render(); }, ri === 0));
				rt.appendChild(toolButton('fa-xmark', 'Remove the line', function () { b.rows.splice(ri, 1); changed(); render(); }, b.rows.length < 2));
				tr.appendChild(l);
				tr.appendChild(v);
				tr.appendChild(rt);
				table.appendChild(tr);
			});
			content.appendChild(table);
			var add = el('button', 'btn btn-sm btn-link px-0', '<i class="fa-solid fa-plus me-1"></i>Add a line');
			add.type = 'button';
			add.addEventListener('click', function () { b.rows.push({ label: [{ t: 'Label' }], value: [{ t: 'Value' }] }); changed(); render(); });
			content.appendChild(add);
			break;
		case 'button':
			tools.appendChild(select(fieldsOf(['link']).map(function (f) { return [f.name, 'Goes to ' + f.name + ' (' + f.desc + ')']; }), b.field, function (v) { b.field = v; changed(); render(); }, 'Where the button goes'));
			content.appendChild(editor(b.spans, setter(b, 'spans'), { single: true, tag: 'span', cls: 'mtv-btn', name: 'Button label' }));
			content.appendChild(el('div', 'small text-muted mt-1', 'Goes to ' + esc(b.field) + '; left out when ' + esc(b.field) + ' is empty.'));
			break;
		case 'list':
			tools.appendChild(select(fieldsOf(['list']).map(function (f) { return [f.name, f.name + ' (' + f.desc + ')']; }), b.field, function (v) { b.field = v; changed(); render(); }, 'Which list'));
			content.appendChild(el('ul', 'mb-0', '<li><span class="mtv-chip">an entry of ' + esc(b.field) + '</span></li><li><span class="mtv-chip">the next entry</span> ...</li>'));
			break;
		case 'divider':
			content.appendChild(el('hr', 'my-2'));
			break;
		}
		tools.appendChild(el('span', 'ms-auto'));
		tools.appendChild(toolButton('fa-arrow-up', 'Move up', function () { model.blocks.splice(i - 1, 0, model.blocks.splice(i, 1)[0]); changed(); render(); }, i === 0));
		tools.appendChild(toolButton('fa-arrow-down', 'Move down', function () { model.blocks.splice(i + 1, 0, model.blocks.splice(i, 1)[0]); changed(); render(); }, i === model.blocks.length - 1));
		tools.appendChild(toolButton('fa-trash', 'Remove this part', function () { model.blocks.splice(i, 1); changed(); render(); }));
		w.appendChild(tools);
		if (b.if) { w.appendChild(el('div', 'mtv-cond-tag', 'Only if ' + esc(condLabel(b.if)))); }
		w.appendChild(content);
		return w;
	}
	function palette() {
		var card = el('div', 'card mtv-palette');
		card.appendChild(el('div', 'card-header py-2', '<i class="fa-solid fa-puzzle-piece me-2"></i>Fields of this mail'));
		var list = el('div', 'list-group list-group-flush');
		fields.forEach(function (f) {
			var add = function (fn, label) {
				var it = el('button', 'list-group-item list-group-item-action d-flex align-items-start gap-2',
					'<span class="mtv-chip flex-shrink-0">' + esc(label) + '</span><span class="text-muted">' + esc((fn ? 'how many entries: ' : '') + f.desc) + '</span>');
				it.type = 'button';
				it.addEventListener('mousedown', function (ev) { ev.preventDefault(); });
				it.addEventListener('click', function () { insertNode(chip(f.name, fn)); });
				list.appendChild(it);
			};
			add('', f.name);
			if (f.kind === 'list') { add('count', 'number of ' + f.name); }
		});
		card.appendChild(list);
		if (isLayout) {
			card.appendChild(el('div', 'card-body small text-muted', '<p class="mb-0">Click a field to put it into the footer line where the cursor is. ' +
				'<i>Show only if...</i> shows selected text only under a condition, <i>Link to...</i> makes it a link.</p>'));
			return card;
		}
		card.appendChild(el('div', 'card-body small text-muted',
			'<p class="mb-2">Click a field to put it where the cursor is: the mail gets the value instead (blue in the editor).</p>' +
			'<p class="mb-2"><b>Show only if:</b> a part can depend on a field: a whole part (the list at its top), a line of a details table, or selected text (<i>Show only if...</i> above). ' +
			'E.g. <span class="mtv-if" data-label="only if LoginURL has a value"> at the sign-in page</span>. For plurals: <i>Files is 1</i> / <i>is not 1</i>.</p>' +
			'<p class="mb-0"><b>Text and push:</b> the plain text part of the mail (and the push message, with the subject as its title) is made from the parts: badges and dividers are left out, a button becomes its label and address.</p>'));
		return card;
	}
	function render() {
		pane.innerHTML = '';
		if (!model) { return; }
		if (isLayout) { renderLayout(); return; }
		var row = el('div', 'row g-3');
		var left = el('div', 'col-xl-8'), right = el('div', 'col-xl-4');
		bar = makeBar();
		left.appendChild(bar);
		var subj = el('div', 'card card-body py-2 mb-2');
		subj.appendChild(el('label', 'form-label small text-muted mb-1', 'Subject (the title of push messages)'));
		var line = el('div', 'd-flex align-items-center gap-2');
		var brand = el('span', 'mtv-chip text-nowrap', esc(data.brand) + ':');
		brand.title = 'The brand name in front of the subject (mails only)';
		var se = editor(model.subject, function (sp) { model.subject = sp; changed(); }, { single: true, plain: true, cls: 'form-control form-control-sm', name: 'Subject' });
		var check = el('div', 'form-check form-check-inline small mb-0 text-nowrap', '<input class="form-check-input" type="checkbox" id="mtvBrand"' + (model.brand ? ' checked' : '') + '><label class="form-check-label" for="mtvBrand">Brand name in front</label>');
		check.querySelector('input').addEventListener('change', function (ev) { model.brand = ev.target.checked; changed(); render(); });
		if (model.brand) { line.appendChild(brand); }
		line.appendChild(se);
		line.appendChild(check);
		subj.appendChild(line);
		left.appendChild(subj);
		var frame = el('div', 'mtv-frame');
		var mail = el('div', 'mtv-mail');
		mail.appendChild(el('div', 'mtv-mail-head', esc(data.brand)));
		var body = el('div', 'mtv-mail-body');
		model.blocks.forEach(function (b, i) { body.appendChild(blockEl(b, i)); });
		if (!model.blocks.length) { body.appendChild(el('p', 'text-muted', 'The mail is empty: add a part below.')); }
		mail.appendChild(body);
		mail.appendChild(el('div', 'mtv-mail-foot', 'The address of the web interface (from the layout)'));
		frame.appendChild(mail);
		var adds = el('div', 'd-flex flex-wrap gap-1 justify-content-center mt-3');
		adds.appendChild(el('span', 'small text-muted me-1 align-self-center', 'Add:'));
		Object.keys(TYPES).forEach(function (k) {
			var none = (k === 'button' && !fieldsOf(['link']).length) || (k === 'list' && !fieldsOf(['list']).length);
			var a = el('button', 'btn btn-sm btn-outline-primary', '<i class="fa-solid ' + TYPES[k].icon + ' me-1"></i>' + esc(TYPES[k].label));
			a.type = 'button';
			a.title = TYPES[k].help;
			a.disabled = none;
			a.addEventListener('click', function () { model.blocks.push(newBlock(k)); changed(); render(); });
			adds.appendChild(a);
		});
		frame.appendChild(adds);
		left.appendChild(frame);
		right.appendChild(palette());
		row.appendChild(left);
		row.appendChild(right);
		pane.appendChild(row);
		active = null;
		activeRange = null;
		updateBar();
	}

	// ---- the layout: the frame of every mail ----
	function renderLayout() {
		var row = el('div', 'row g-3');
		var left = el('div', 'col-xl-8'), right = el('div', 'col-xl-4');
		bar = makeBar();
		left.appendChild(bar);
		var frame = el('div', 'mtv-frame');
		var mail = el('div', 'mtv-mail');
		var head = el('div', 'mtv-mail-head d-flex align-items-center');
		var icon = el('img', 'mtv-layout-icon');
		icon.src = data.icon;
		icon.alt = '';
		icon.style.borderRadius = '8px';
		icon.style.marginRight = '12px';
		var names = el('div', '', '<div style="font-size:19px;font-weight:600">' + esc(data.brand) + '</div>');
		var sub = el('div', '', esc(data.subtitle || 'Subtitle (brand_subtitle)'));
		sub.style.fontSize = '12px';
		names.appendChild(sub);
		head.appendChild(icon);
		head.appendChild(names);
		mail.appendChild(head);
		var body = el('div', 'mtv-mail-body mtv-layout-body',
			'<div class="border border-2 rounded p-3 text-center" style="border-style:dashed!important;opacity:.75">' +
			'<div class="fw-semibold mb-1">Each mail\u2019s own part</div><div class="small">Its template (Account request approved, Request approved, ...) goes here. Its parts are edited with the mail itself.</div></div>');
		body.style.paddingTop = '24px';
		body.style.paddingBottom = '24px';
		mail.appendChild(body);
		var foot = el('div', 'mtv-mail-foot');
		foot.appendChild(editor(model.footer, function (sp) { model.footer = sp; changed(); }, { single: true, name: 'Footer line (empty: no footer)' }));
		mail.appendChild(foot);
		frame.appendChild(mail);
		left.appendChild(frame);
		var apply = function () {
			frame.style.background = model.background;
			mail.style.background = model.card;
			mail.style.color = model.text;
			mail.style.maxWidth = model.width + 'px';
			mail.style.borderRadius = model.radius + 'px';
			mail.style.fontFamily = (data.fontCSS || {})[model.font] || '';
			head.style.background = model.headerBack;
			head.style.color = model.headerText;
			sub.style.color = model.subtitleText;
			sub.style.display = model.showSubtitle ? '' : 'none';
			icon.style.display = model.showIcon ? '' : 'none';
			icon.width = icon.height = model.iconSize;
			body.style.fontSize = model.fontSize + 'px';
			foot.style.color = model.footerText;
			foot.querySelectorAll('.mtv-a').forEach(function (a) { a.style.color = model.accent; a.style.textDecoration = 'none'; });
		};
		foot.addEventListener('input', apply);
		apply();
		var set = function (key, value) { model[key] = value; apply(); changed(); };
		var card = el('div', 'card mtv-palette');
		card.appendChild(el('div', 'card-header py-2', '<i class="fa-solid fa-palette me-2"></i>Look of every mail'));
		var cb = el('div', 'card-body');
		var colors = [['background', 'Page around the mail'], ['card', 'Mail background'], ['text', 'Text'], ['headerBack', 'Header background'],
			['headerText', 'Brand name'], ['subtitleText', 'Subtitle'], ['accent', 'Links in the footer'], ['footerText', 'Footer text']];
		var grid = el('div', 'row g-2 mb-3');
		colors.forEach(function (c) {
			var col = el('div', 'col-6 d-flex align-items-center gap-2');
			var inp = el('input', 'form-control form-control-color form-control-sm flex-shrink-0');
			inp.type = 'color';
			inp.value = model[c[0]];
			inp.title = c[1];
			inp.setAttribute('aria-label', c[1]);
			inp.addEventListener('input', function () { set(c[0], inp.value); });
			col.appendChild(inp);
			col.appendChild(el('span', 'small', esc(c[1])));
			grid.appendChild(col);
		});
		cb.appendChild(grid);
		var nums = [['width', 'Width of the mail (px)', 320, 960, 10], ['radius', 'Rounded corners (px)', 0, 40, 1], ['fontSize', 'Text size (px)', 11, 22, 1], ['iconSize', 'Icon size (px)', 16, 96, 2]];
		nums.forEach(function (n) {
			var g = el('div', 'mb-2');
			var lab = el('label', 'form-label small mb-0 d-flex justify-content-between', '<span>' + esc(n[1]) + '</span><span class="mtv-num">' + model[n[0]] + '</span>');
			var r = el('input', 'form-range');
			r.type = 'range';
			r.min = n[2];
			r.max = n[3];
			r.step = n[4];
			r.value = model[n[0]];
			r.setAttribute('aria-label', n[1]);
			r.addEventListener('input', function () { lab.querySelector('.mtv-num').textContent = r.value; set(n[0], +r.value); });
			g.appendChild(lab);
			g.appendChild(r);
			cb.appendChild(g);
		});
		var fontLabel = el('label', 'form-label small mb-0', 'Font');
		var fontSel = select(Object.keys(data.fonts || {}).sort().map(function (k) { return [k, data.fonts[k]]; }), model.font, function (v) { set('font', v); }, 'Font');
		fontSel.classList.add('mb-3');
		cb.appendChild(fontLabel);
		cb.appendChild(fontSel);
		[['showIcon', 'Show the brand\u2019s icon (brand_icon)'], ['showSubtitle', 'Show the subtitle (brand_subtitle)']].forEach(function (c) {
			var w = el('div', 'form-check');
			var inp = el('input', 'form-check-input');
			inp.type = 'checkbox';
			inp.id = 'mtv-' + c[0];
			inp.checked = !!model[c[0]];
			inp.addEventListener('change', function () { set(c[0], inp.checked); });
			w.appendChild(inp);
			w.appendChild(el('label', 'form-check-label small', esc(c[1])));
			w.lastChild.htmlFor = inp.id;
			cb.appendChild(w);
		});
		var reset = el('button', 'btn btn-sm btn-outline-secondary mt-3', '<i class="fa-solid fa-rotate-left me-1"></i>The program\u2019s look');
		reset.type = 'button';
		reset.title = 'Set every value to the program\u2019s layout (saved only with Save)';
		reset.addEventListener('click', function () { model = JSON.parse(JSON.stringify(data.layoutDefault)); changed(); render(); });
		cb.appendChild(reset);
		cb.appendChild(el('p', 'small text-muted mt-3 mb-0', 'The brand\u2019s name, subtitle and icon come from General (brand_name, brand_subtitle, brand_icon). ' +
			'The footer line takes fields and conditions like a mail\u2019s text: by default the web interface\u2019s address, else the brand\u2019s name. The preview below shows a real mail in the layout.'));
		card.appendChild(cb);
		right.appendChild(card);
		var fcard = palette();
		fcard.classList.add('mt-3');
		fcard.classList.remove('mtv-palette');
		right.appendChild(fcard);
		row.appendChild(left);
		row.appendChild(right);
		pane.appendChild(row);
		active = null;
		activeRange = null;
		updateBar();
	}

	// ---- switching between the editor and the code ----
	var tabV = document.getElementById('mailTabVisual'), tabC = document.getElementById('mailTabCode');
	function setMode(m) {
		modeIn.value = m;
		pane.style.display = m === 'visual' ? '' : 'none';
		codePane.style.display = m === 'code' ? '' : 'none';
		tabV.classList.toggle('active', m === 'visual');
		tabC.classList.toggle('active', m === 'code');
	}
	function post(url, body) {
		return fetch(url, { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': csrf }, body: body })
			.then(function (r) { return r.json().then(function (j) { if (!r.ok || j.error) { throw new Error(j.error || ('HTTP ' + r.status)); } return j; }); });
	}
	function load(j) {
		model = j.model;
		setMode('visual');
		changed();
		render();
	}
	tabV.addEventListener('click', function () {
		if (modeIn.value === 'visual') { return; }
		post('/admin/mail-templates/visual/import', new FormData(form)).then(load).catch(function (e) { notify('error', e.message); });
	});
	tabC.addEventListener('click', function () {
		if (modeIn.value === 'code') { return; }
		var fd = new FormData();
		fd.append('visual', JSON.stringify(model));
		fd.append('kind', form.querySelector('input[name=kind]').value);
		post('/admin/mail-templates/visual/source', fd).then(function (j) {
			form.querySelector('textarea[name=src]').value = j.body;
			var s = form.querySelector('input[name=subject]');
			if (s) { s.value = j.subject; }
			setMode('code');
		}).catch(function (e) { notify('error', e.message); });
	});
	var fromDefault = document.getElementById('mailVisFromDefault');
	if (fromDefault) {
		fromDefault.addEventListener('click', function () {
			var fd = new FormData();
			fd.append('default', '1');
			fd.append('kind', form.querySelector('input[name=kind]').value);
			fd.append('lang', form.querySelector('input[name=lang]').value);
			post('/admin/mail-templates/visual/import', fd).then(load).catch(function (e) { notify('error', e.message); });
		});
	}
	if (data.mode === 'visual') { render(); changed(); }
})();
`
