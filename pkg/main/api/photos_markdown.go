package api

// photoMarkdownCSS and photoMarkdownJS format the notes (the photo diary)
// and the comments on pictures: phMd turns their Markdown into HTML and
// phMdBar puts the formatting buttons over a text field. phMd escapes the
// text before it adds any markup, so only the tags it makes itself reach
// the page, and links only go to http and https addresses.
const photoMarkdownCSS = `
.ph-md ul,.ph-md ol{margin:.15rem 0;padding-left:1.4rem}
.ph-md blockquote{margin:.15rem 0;padding-left:.6rem;border-left:3px solid var(--bs-secondary-color,#888);opacity:.85}
.ph-md code{font-size:.9em;padding:0 .2em;border-radius:3px;background:rgba(127,127,127,.15)}
.ph-mdbar .btn{padding:.1rem .4rem}
.ph-mdprev{border:1px dashed rgba(127,127,127,.4);border-radius:4px;padding:.25rem .4rem;margin-bottom:.25rem;min-height:1.5rem}
`

const photoMarkdownJS = `
function phMdEsc(s) {
	return String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
}

// phMdInline formats one escaped line: code, links, bold, italic, struck.
function phMdInline(s) {
	var keep = [];
	var stash = function (h) { keep.push(h); return '\u0000' + (keep.length - 1) + '\u0000'; };
	var link = function (u, text) { return '<a href="' + u + '" target="_blank" rel="noopener noreferrer nofollow">' + text + '</a>'; };
	var emph = function (t) {
		return t.replace(/\*\*(?=\S)([^\n]*?\S)\*\*/g, '<strong>$1</strong>')
			.replace(/~~(?=\S)([^\n]*?\S)~~/g, '<del>$1</del>')
			.replace(/(^|[^\w*])\*(?=\S)([^*\n]*?\S)\*(?![\w*])/g, '$1<em>$2</em>')
			.replace(/(^|[^\w])_(?=\S)([^_\n]*?\S)_(?!\w)/g, '$1<em>$2</em>');
	};
	s = s.replace(/` + "`" + `([^` + "`" + `\n]+)` + "`" + `/g, function (m, c) { return stash('<code>' + c + '</code>'); });
	s = s.replace(/\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)/g, function (m, t, u) { return stash(link(u, emph(t))); });
	s = s.replace(/(^|[\s(]|&lt;)(https?:\/\/[^\s]+)/g, function (m, pre, u) {
		var tail = u.match(/(&gt;|&quot;|&#39;|[.,;:!?)'])+$/);
		var cut = tail ? tail[0] : '';
		if (cut) { u = u.slice(0, -cut.length); }
		return pre + stash(link(u, u)) + cut;
	});
	s = emph(s);
	return s.replace(/\u0000(\d+)\u0000/g, function (m, i) { return keep[+i]; });
}

// phMd is the HTML of a note or comment written in Markdown: lists
// ("- " or "1. "), quotes ("> "), **bold**, *italic*, ~~struck~~, ` + "`code`" + `
// and links ([text](https://…) or a bare address); line breaks stay.
function phMd(src) {
	var lines = phMdEsc(src).replace(/[\r\u0000]/g, '').split('\n');
	var kind = function (l) {
		if (/^\s*[-*+]\s+/.test(l)) { return 'ul'; }
		if (/^\s*\d+[.)]\s+/.test(l)) { return 'ol'; }
		if (/^&gt;\s?/.test(l)) { return 'q'; }
		return 'p';
	};
	var out = [], i = 0;
	while (i < lines.length) {
		var k = kind(lines[i]), group = [];
		while (i < lines.length && kind(lines[i]) === k) { group.push(lines[i]); i++; }
		if (k === 'ul' || k === 'ol') {
			out.push('<' + k + '>' + group.map(function (l) { return '<li>' + phMdInline(l.replace(/^\s*([-*+]|\d+[.)])\s+/, '')) + '</li>'; }).join('') + '</' + k + '>');
		} else if (k === 'q') {
			out.push('<blockquote>' + group.map(function (l) { return phMdInline(l.replace(/^&gt;\s?/, '')); }).join('<br>') + '</blockquote>');
		} else {
			out.push(group.map(phMdInline).join('<br>'));
		}
	}
	return out.join('');
}

// phMdWrap puts a and b around the selection (or the placeholder) of ta.
function phMdWrap(ta, a, b, placeholder) {
	var s = ta.selectionStart, e = ta.selectionEnd, v = ta.value, sel = v.slice(s, e) || placeholder;
	ta.value = v.slice(0, s) + a + sel + b + v.slice(e);
	ta.focus();
	ta.setSelectionRange(s + a.length, s + a.length + sel.length);
	ta.dispatchEvent(new Event('input'));
}

// phMdLines starts every selected line with a list or quote mark, or takes
// the marks away when every line already has one.
function phMdLines(ta, mark, re) {
	var v = ta.value, s = v.lastIndexOf('\n', ta.selectionStart - 1) + 1, e = v.indexOf('\n', ta.selectionEnd);
	if (e < 0) { e = v.length; }
	var lines = v.slice(s, e).split('\n');
	var on = lines.every(function (l) { return re.test(l); });
	var text = lines.map(function (l, n) { return on ? l.replace(re, '') : mark(n) + l; }).join('\n');
	ta.value = v.slice(0, s) + text + v.slice(e);
	ta.focus();
	ta.setSelectionRange(s, s + text.length);
	ta.dispatchEvent(new Event('input'));
}

// phMdBar puts the formatting buttons and a preview over the text field ta.
function phMdBar(ta) {
	if (!ta || ta.dataset.mdbar) { return; }
	ta.dataset.mdbar = '1';
	var tr = typeof _t === 'function' ? _t : function (s) { return s; };
	var acts = {
		b: function () { phMdWrap(ta, '**', '**', tr('bold text')); },
		i: function () { phMdWrap(ta, '*', '*', tr('italic text')); },
		s: function () { phMdWrap(ta, '~~', '~~', tr('struck text')); },
		c: function () { phMdWrap(ta, '` + "`" + `', '` + "`" + `', 'code'); },
		l: function () {
			var s = ta.selectionStart, e = ta.selectionEnd, sel = ta.value.slice(s, e);
			if (/^https?:\/\/\S+$/.test(sel)) { phMdWrap(ta, '[' + tr('link text') + '](', ')', sel); ta.setSelectionRange(s + 1, s + 1 + tr('link text').length); return; }
			phMdWrap(ta, '[', '](https://)', sel || tr('link text'));
			var at = ta.value.indexOf('](https://)', s) + 2;
			ta.setSelectionRange(at, at + 8);
		},
		ul: function () { phMdLines(ta, function () { return '- '; }, /^\s*[-*+]\s+/); },
		ol: function () { phMdLines(ta, function (n) { return (n + 1) + '. '; }, /^\s*\d+[.)]\s+/); },
		q: function () { phMdLines(ta, function () { return '> '; }, /^>\s?/); }
	};
	var btns = [
		['b', 'fa-bold', tr('Bold (Ctrl+B)')], ['i', 'fa-italic', tr('Italic (Ctrl+I)')], ['s', 'fa-strikethrough', tr('Strikethrough')],
		['c', 'fa-code', tr('Code')], ['l', 'fa-link', tr('Link (Ctrl+K)')], ['ul', 'fa-list-ul', tr('List')],
		['ol', 'fa-list-ol', tr('Numbered list')], ['q', 'fa-quote-left', tr('Quote')]
	];
	var bar = document.createElement('div');
	bar.className = 'ph-mdbar d-flex flex-wrap gap-1 mb-1';
	bar.innerHTML = '<div class="btn-group btn-group-sm" role="toolbar" aria-label="' + phMdEsc(tr('Formatting')) + '">' + btns.map(function (b) {
		return '<button type="button" class="btn btn-outline-secondary" data-md="' + b[0] + '" title="' + phMdEsc(b[2]) + '" aria-label="' + phMdEsc(b[2]) + '"><i class="fa-solid ' + b[1] + '"></i></button>';
	}).join('') + '</div><button type="button" class="btn btn-sm btn-outline-secondary ph-mdprevbtn" aria-pressed="false" title="' + phMdEsc(tr('Preview')) + '" aria-label="' + phMdEsc(tr('Preview')) + '"><i class="fa-solid fa-eye"></i></button>';
	var prev = document.createElement('div');
	prev.className = 'ph-mdprev ph-md ph-note-text small d-none';
	var show = function () { if (!prev.classList.contains('d-none')) { prev.innerHTML = phMd(ta.value); } };
	bar.addEventListener('click', function (e) {
		var b = e.target.closest('button');
		if (!b) { return; }
		if (b.classList.contains('ph-mdprevbtn')) {
			var on = prev.classList.toggle('d-none') === false;
			b.setAttribute('aria-pressed', String(on));
			b.classList.toggle('active', on);
			show();
			return;
		}
		acts[b.dataset.md]();
	});
	ta.addEventListener('input', show);
	ta.addEventListener('keydown', function (e) {
		if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) { return; }
		var k = { b: 'b', i: 'i', k: 'l' }[e.key.toLowerCase()];
		if (k) { e.preventDefault(); acts[k](); }
	});
	ta.parentNode.insertBefore(bar, ta);
	ta.parentNode.insertBefore(prev, ta.nextSibling);
}

// phMdRender formats the texts the server wrote as plain text (.ph-mdsrc).
function phMdRender(root) {
	(root || document).querySelectorAll('.ph-mdsrc').forEach(function (el) {
		el.innerHTML = phMd(el.textContent);
		el.classList.remove('ph-mdsrc');
		el.classList.add('ph-md');
		el.style.whiteSpace = 'normal';
	});
}
`
