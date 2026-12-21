// Indexer capabilities (t=caps) in the configuration: gmdIndexerScan(button)
// shows what an indexer's form row describes (server, result limit, daily
// API and grab limits, search types with their parameters, categories) and
// offers its values for max_entries and limiter_calls_daily;
// gmdIndexerRemembered(button) shows the caps the running program uses for
// the saved indexer (and reads them again);
// gmdPickCategories(button) picks a quality indexer row's
// categories_indexer from the indexer's category list. Every field that
// uses it includes this file, so it defines itself once.
(function () {
	if (window.gmdIndexerScan) { return; }

	function el(tag, cls, text) {
		var e = document.createElement(tag);
		if (cls) { e.className = cls; }
		if (text !== undefined) { e.textContent = text; }
		return e;
	}

	function rowOf(btn) { return btn.closest('.array-item-enhanced') || btn.closest('form') || document; }
	function field(row, suffix) { return row.querySelector('[name$="_' + suffix + '"]'); }

	function csrf() {
		var m = /(?:^|; )csrf_token=([^;]+)/.exec(document.cookie);
		return m ? decodeURIComponent(m[1]) : '';
	}

	function caps(values) {
		return fetch('/admin/indexers/caps', {
			method: 'POST', credentials: 'same-origin', body: new URLSearchParams(values),
			headers: { 'X-CSRF-Token': csrf() }
		}).then(function (r) {
			return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; });
		});
	}

	function setField(row, suffix, value) {
		var f = field(row, suffix);
		if (!f) { return false; }
		f.value = value;
		f.dispatchEvent(new Event('input', { bubbles: true }));
		f.dispatchEvent(new Event('change', { bubbles: true }));
		f.classList.add('is-valid');
		setTimeout(function () { f.classList.remove('is-valid'); }, 1500);
		return true;
	}

	// A label and a value, with an Apply button that writes it into a field.
	function line(row, label, value, suffix) {
		var d = el('div', 'd-flex align-items-center gap-2 mb-1');
		d.appendChild(el('span', 'text-muted', label + ':'));
		d.appendChild(el('strong', '', String(value)));
		if (suffix && field(row, suffix)) {
			var b = el('button', 'btn btn-sm btn-outline-success py-0 px-2', 'Apply to ' + suffix);
			b.type = 'button';
			b.style.fontSize = '.75rem';
			b.onclick = function () { setField(row, suffix, String(value)); };
			d.appendChild(b);
		}
		return d;
	}

	function catTree(cats) {
		var ul = el('ul', 'small mb-0');
		cats.forEach(function (c) {
			var li = el('li', '', c.id + ' ' + c.name);
			if (c.subs && c.subs.length) { li.appendChild(catTree(c.subs)); }
			ul.appendChild(li);
		});
		return ul;
	}

	// box renders a caps answer (CapsScan) with Apply buttons for row.
	function box(row, d) {
		var b = el('div', 'border rounded p-2 mt-2 small');
		b.appendChild(line(row, 'Server', (d.serverTitle || '?') + (d.serverVersion ? ' ' + d.serverVersion : '')));
		if (d.maxResults) { b.appendChild(line(row, 'Results per request (max)', d.maxResults, 'MaxEntries')); }
		if (d.defaultLimit) { b.appendChild(line(row, 'Results per request (default)', d.defaultLimit)); }
		if (d.apiMax) {
			b.appendChild(line(row, 'API calls per day', d.apiMax, 'LimitercallsDaily'));
			b.appendChild(line(row, 'API calls used today', d.apiCurrent));
		} else {
			b.appendChild(el('div', 'text-muted mb-1', 'The indexer reports no daily API limit (look it up on its site for limiter_calls_daily).'));
		}
		if (d.grabMax) { b.appendChild(line(row, 'Downloads per day', d.grabMax + ' (used today: ' + d.grabCurrent + ')')); }
		if (d.searches && d.searches.length) {
			var t = el('table', 'table table-sm mt-2 mb-2');
			var head = t.createTHead().insertRow();
			['Search', 'Available', 'Parameters'].forEach(function (h) { head.appendChild(el('th', '', h)); });
			var body = t.createTBody();
			d.searches.forEach(function (s) {
				var tr = body.insertRow();
				tr.insertCell().textContent = s.type;
				tr.insertCell().textContent = s.available ? 'yes' : 'no';
				tr.insertCell().textContent = (s.params || []).join(', ');
			});
			b.appendChild(t);
		}
		var det = el('details', '');
		det.appendChild(el('summary', '', 'Categories (' + (d.categories || []).length + ')'));
		det.appendChild(catTree(d.categories || []));
		b.appendChild(det);
		return b;
	}

	function failed(out, text) {
		out.innerHTML = '';
		out.appendChild(el('div', 'alert alert-danger py-1 px-2 mt-2 small', text));
	}

	window.gmdIndexerScan = function (btn) {
		var row = rowOf(btn), out = btn.parentElement.querySelector('.gmd-caps-out');
		var val = function (s) { var f = field(row, s); return f ? f.value.trim() : ''; };
		out.innerHTML = '<span class="text-muted small">Reading the capabilities…</span>';
		caps({ url: val('URL'), apikey: val('Apikey'), customapi: val('Customapi'), customurl: val('Customurl') })
			.then(function (d) { out.innerHTML = ''; out.appendChild(box(row, d)); })
			.catch(function (e) { failed(out, 'Scan failed: ' + e.message); });
	};

	// gmdIndexerRemembered shows the caps the running program checks this
	// saved indexer's searches against; refresh reads them again first.
	window.gmdIndexerRemembered = function (btn, refresh) {
		var row = rowOf(btn), out = btn.closest('.mt-1').querySelector('.gmd-caps-out');
		var name = field(row, 'Name');
		if (!name || !name.value.trim()) { failed(out, 'Enter and save the indexer name first.'); return; }
		out.innerHTML = '<span class="text-muted small">' + (refresh ? 'Reading the capabilities again…' : 'Loading…') + '</span>';
		fetch('/admin/indexers/caps/remembered', {
			method: 'POST', credentials: 'same-origin',
			body: new URLSearchParams({ name: name.value.trim(), refresh: refresh ? '1' : '0' }),
			headers: { 'X-CSRF-Token': csrf() }
		}).then(function (r) {
			return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; });
		}).then(function (d) {
			out.innerHTML = '';
			var head = el('div', 'd-flex align-items-center gap-2 mt-2 small');
			var when = function (s) { return s ? new Date(s).toLocaleString() : ''; };
			head.appendChild(el('span', d.scan ? 'text-success' : 'text-warning',
				d.scan ? 'Remembered since ' + when(d.readAt) : (d.enabled ? 'Not read yet: searches use the indexer without checking.' : 'Not read: the indexer is disabled.')));
			var again = el('button', 'btn btn-sm btn-outline-primary py-0 px-2', 'Refresh now');
			again.type = 'button';
			again.onclick = function () { window.gmdIndexerRemembered(btn, true); };
			head.appendChild(again);
			out.appendChild(head);
			if (d.error) {
				out.appendChild(el('div', 'alert alert-warning py-1 px-2 mt-1 mb-0 small',
					'Last reading (' + when(d.triedAt) + ') failed: ' + d.error + (d.scan ? ' - the capabilities read before stay in use.' : '')));
			}
			if (d.scan) { out.appendChild(box(row, d.scan)); }
		}).catch(function (e) { failed(out, 'Can\'t load the remembered capabilities: ' + e.message); });
	};

	function modal() {
		var m = document.getElementById('gmdCatPicker');
		if (m) { return m; }
		m = el('div', 'modal fade');
		m.id = 'gmdCatPicker';
		m.tabIndex = -1;
		m.innerHTML =
			'<div class="modal-dialog modal-lg modal-dialog-scrollable"><div class="modal-content">' +
			'<div class="modal-header"><h5 class="modal-title"><i class="fa-solid fa-tags me-2"></i>Indexer categories</h5>' +
			'<button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button></div>' +
			'<div class="modal-body"><input type="search" class="form-control form-control-sm mb-2 gmd-cp-filter" placeholder="Filter">' +
			'<div class="gmd-cp-list small ps-4"></div></div>' +
			'<div class="modal-footer"><span class="me-auto small text-muted gmd-cp-count"></span>' +
			'<button type="button" class="btn btn-secondary" data-bs-dismiss="modal">Cancel</button>' +
			'<button type="button" class="btn btn-primary gmd-cp-ok"><i class="fa-solid fa-check me-1"></i>Use these</button></div>' +
			'</div></div>';
		document.body.appendChild(m);
		m.querySelector('.gmd-cp-filter').addEventListener('input', function () {
			var q = this.value.toLowerCase();
			m.querySelectorAll('.gmd-cp-item').forEach(function (it) { it.classList.toggle('d-none', q !== '' && it.textContent.toLowerCase().indexOf(q) < 0); });
		});
		return m;
	}

	window.gmdPickCategories = function (btn) {
		var row = rowOf(btn), input = field(row, 'CategoriesIndexer'), ix = field(row, 'TemplateIndexer');
		if (!input) { return; }
		if (!ix || !ix.value) { alert('Choose the indexer of this row first.'); return; }
		var m = modal(), list = m.querySelector('.gmd-cp-list'), count = m.querySelector('.gmd-cp-count');
		var chosen = input.value.split(',').map(function (s) { return s.trim(); }).filter(Boolean);
		list.innerHTML = '<div class="text-muted">Reading the categories of ' + ix.value.replace(/</g, '&lt;') + '…</div>';
		m.querySelector('.gmd-cp-filter').value = '';
		var update = function () { count.textContent = list.querySelectorAll('input:checked').length + ' chosen'; };
		bootstrap.Modal.getOrCreateInstance(m).show();
		caps({ name: ix.value }).then(function (d) {
			list.innerHTML = '';
			var add = function (c, level) {
				var lab = el('label', 'form-check gmd-cp-item');
				lab.style.marginLeft = (level * 1.5) + 'rem';
				var cb = el('input', 'form-check-input');
				cb.type = 'checkbox'; cb.value = c.id; cb.checked = chosen.indexOf(c.id) >= 0;
				cb.onchange = update;
				lab.appendChild(cb);
				lab.appendChild(el('span', 'form-check-label', c.id + ' · ' + c.name));
				list.appendChild(lab);
				(c.subs || []).forEach(function (s) { add(s, level + 1); });
			};
			(d.categories || []).forEach(function (c) { add(c, 0); });
			if (!list.childElementCount) { list.appendChild(el('div', 'text-muted', 'The indexer lists no categories.')); }
			update();
		}).catch(function (e) { list.innerHTML = ''; list.appendChild(el('div', 'text-danger', 'Can\'t read the categories: ' + e.message)); });
		m.querySelector('.gmd-cp-ok').onclick = function () {
			var ids = Array.prototype.map.call(list.querySelectorAll('input:checked'), function (cb) { return cb.value; });
			setField(row, 'CategoriesIndexer', ids.join(','));
			bootstrap.Modal.getOrCreateInstance(m).hide();
		};
	};
}());
