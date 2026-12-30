package api

import (
	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The Add Media page's Games tab: search IGDB for a game of a system and
// add it to a game group's wanted games (the same as Add game on the Games
// page: /games/igdb and /games/wanted/add).

// gameAddGroups are the game groups the account may add wanted games to,
// with the systems each accepts.
func gameAddGroups(acc *userAccess) map[string][]map[string]string {
	out := make(map[string][]map[string]string)
	if !gameCanWant(acc) {
		return out
	}

	groups := gameGroups(acc)
	for groupIndex := range groups {
		group := groups[groupIndex]
		systems := gameWantSystems(group)

		if len(systems) == 0 {
			continue
		}

		opts := make([]map[string]string, 0, len(systems))
		for systemIndex := range systems {
			s := systems[systemIndex]

			opts = append(opts, map[string]string{"id": s.ID, "title": s.Title})
		}

		out[group] = opts
	}

	return out
}

func gameMetadataSearchContent(csrf string, acc *userAccess) gomponents.Node {
	groups := gameAddGroups(acc)

	groupOpts := make([]gomponents.Node, 0, len(groups))
	items := gameGroups(acc)

	for itemIndex := range items {
		group := items[itemIndex]
		if _, ok := groups[group]; ok {
			groupOpts = append(
				groupOpts,
				html.Option(
					html.Value(group),
					gomponents.Text(collectionDisplayName(config.GetSettingsGame(group), group)),
				),
			)
		}
	}

	notes := make([]gomponents.Node, 0, len(groups))
	values := gameGroups(acc)

	for valueIndex := range values {
		group := values[valueIndex]
		if _, ok := groups[group]; ok {
			notes = append(notes, gameSystemsNote(group, acc))
		}
	}

	return html.Div(
		html.Class("card"),
		html.Div(html.Class("card-body"),
			html.P(html.Class("text-muted small"), gomponents.Text(t(
				"Search IGDB for a game of a system and add it to the wanted games of a game group: it is searched on the group's indexers and downloaded into the collection.",
			))),
			gomponents.Group(notes),
			gomponents.If(!igdbConfigured(), html.Div(
				html.Class("alert alert-warning small"),
				gomponents.Text(
					t(
						"IGDB is not set up: enter a Twitch client ID and secret in the General configuration.",
					),
				),
			)),
			html.Form(
				html.ID("amGameForm"),
				html.Class("row g-2 align-items-end mb-3"),
				gomponents.Attr("onsubmit", "return amGameSearch(this)"),
				html.Div(
					html.Class("col-md-3"),
					html.Label(
						html.Class("form-label"),
						html.For("amGameGroup"),
						gomponents.Text(t("Game collection")),
					),
					html.Select(
						html.ID("amGameGroup"),
						html.Class("form-select"),
						html.Name("group"),
						gomponents.Group(groupOpts),
					),
				),
				html.Div(
					html.Class("col-md-3"),
					html.Label(
						html.Class("form-label"),
						html.For("amGameSystem"),
						gomponents.Text(t("System")),
					),
					html.Select(
						html.ID("amGameSystem"),
						html.Class("form-select"),
						html.Name("system"),
					),
				),
				html.Div(
					html.Class("col-md-4"),
					html.Label(
						html.Class("form-label"),
						html.For("amGameTitle"),
						gomponents.Text(t("Game title")),
					),
					html.Input(
						html.ID("amGameTitle"),
						html.Class("form-control"),
						html.Name("q"),
						html.Type("search"),
						html.Required(),
					),
				),
				html.Div(html.Class("col-md-2 d-grid"),
					html.Button(
						html.Type("submit"),
						html.Class("btn btn-primary"),
						html.I(
							html.Class("fa-solid fa-magnifying-glass me-1"),
						),
						gomponents.Text(t("Search")),
					),
				),
			),
			html.Div(html.ID("amGameResults")),
		),
		html.Script(gomponents.Raw(logger.JoinStrings(`
(function () {
	var systems = `, string(jsonValue(groups)), `, csrf = `, jsString(csrf), `;
	var group = document.getElementById('amGameGroup'), system = document.getElementById('amGameSystem');
	function fill() {
		system.innerHTML = '';
		(systems[group.value] || []).forEach(function (s) {
			var o = document.createElement('option'); o.value = s.id; o.textContent = s.title; system.appendChild(o);
		});
	}
	group.addEventListener('change', fill);
	fill();
	function esc(v) { var d = document.createElement('div'); d.textContent = v == null ? '' : String(v); return d.innerHTML; }
	window.amGameSearch = function (f) {
		var box = document.getElementById('amGameResults'), g = group.value, sys = system.value;
		box.innerHTML = '<span class="spinner-border spinner-border-sm"></span>';
		fetch('/games/igdb?' + new URLSearchParams({ q: f.q.value, system: sys, group: g }), { credentials: 'same-origin' })
			.then(function (r) { return r.json().then(function (d) { if (!r.ok) { throw new Error(d.error || ('HTTP ' + r.status)); } return d; }); })
			.then(function (d) {
				if (!d.results.length) { box.innerHTML = '<p class="text-muted small">' + esc(_t('Nothing found on IGDB for this system.')) + '</p>'; return; }
				box.innerHTML = '';
				d.results.forEach(function (r) {
					var row = document.createElement('div');
					row.className = 'd-flex gap-2 align-items-start border-top py-2';
					row.innerHTML = (r.cover ? '<img src="' + esc(r.cover) + '" alt="" referrerpolicy="no-referrer" style="width:56px" class="rounded">' : '<div style="width:56px"></div>') +
						'<div class="flex-grow-1 small"><div class="fw-semibold">' + esc(r.name) + (r.year ? ' (' + r.year + (r.system_year > r.year ? ', ' + esc(_tf('on this system %s', r.system_year)) : '') + ')' : '') + '</div>' +
						'<div class="text-muted">' + esc(r.summary) + '</div></div>' +
						(r.have ? '<span class="badge text-bg-success text-nowrap align-self-center"><i class="fa-solid fa-check me-1"></i>' + esc(_t('In the collection')) + '</span>' :
							r.wanted ? '<span class="badge text-bg-info text-nowrap align-self-center"><i class="fa-solid fa-bullseye me-1"></i>' + esc(_t('Already wanted')) + '</span>' :
							'<button type="button" class="btn btn-sm btn-outline-primary text-nowrap"><i class="fa-solid fa-bullseye me-1"></i>' + esc(_t('Want')) + '</button>');
					if (r.have || r.wanted) { box.appendChild(row); return; }
					row.querySelector('button').addEventListener('click', function () {
						var b = this, body = new URLSearchParams({ group: g, system: sys, igdb_id: String(r.id), title: r.name, year: String(r.year || 0), cover: r.cover || '', csrf_token: csrf });
						fetch('/games/wanted/add', { method: 'POST', credentials: 'same-origin', body: body, headers: { 'X-CSRF-Token': csrf } })
							.then(function (x) { return x.json().then(function (d) { if (!x.ok) { throw new Error(d.error || ('HTTP ' + x.status)); } return d; }); })
							.then(function (d) { b.disabled = true; b.innerHTML = '<i class="fa-solid fa-check me-1"></i>' + esc(d.added ? _t('Wanted') : _t('Already wanted')); })
							.catch(function (e) { alert(e.message); });
					});
					box.appendChild(row);
				});
			})
			.catch(function (e) { box.innerHTML = '<div class="alert alert-danger small">' + esc(e.message) + '</div>'; });
		return false;
	};
})();`))),
	)
}
