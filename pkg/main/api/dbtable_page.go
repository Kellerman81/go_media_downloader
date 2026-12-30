package api

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

func buildDatabaseTableSelect() gomponents.Node {
	tables := database.GetAllTableNames()
	options := make([]gomponents.Node, 0, len(tables)+1)

	options = append(
		options,
		gomponents.El("option", gomponents.Attr("value", ""), gomponents.Text("— select table —")),
	)
	for tableIndex := range tables {
		t := tables[tableIndex]

		options = append(
			options,
			gomponents.El("option", gomponents.Attr("value", t), gomponents.Text(t)),
		)
	}

	return gomponents.Group([]gomponents.Node{
		gomponents.El(
			"select",
			html.ID("dbTableSelect"),
			html.Class("form-select form-select-sm"),
			gomponents.Attr(
				"onchange",
				"if(this.value)window.location='/admin/database/'+this.value",
			),
			gomponents.Group(options),
		),
		html.Script(gomponents.Raw(
			`(function(){` +
				`var m=window.location.pathname.match(/\/database\/([^/?#]+)/);` +
				`if(m)document.getElementById('dbTableSelect').value=m[1];` +
				`})();`,
		)),
	})
}

// adminDatabaseTab component.
func adminDatabaseContent(tableName string, csrfToken string) gomponents.Node {
	tableColumns := getAdminTableColumns(new(tableName))
	tableDefault := database.GetTableDefaults(tableName)

	tableInfo := TableInfo{
		Name:    tableName,
		Columns: tableColumns,
		Rows: func() []map[string]any {
			if tableDefault.DefaultColumns == "" {
				// logger.Logtype("warning", 2).Str("table", tableName).Str("defaultColumns", tableDefault.DefaultColumns).Msg("Empty DefaultColumns")
				return make([]map[string]any, 0)
			}

			query := fmt.Sprintf(
				"SELECT %s FROM %s LIMIT 10",
				tableDefault.DefaultColumns,
				tableDefault.Table,
			)
			// logger.Logtype("debug", 1).Str("query", query).Msg("Executing preview query")
			return database.GetrowsType(tableDefault.Object, false, 10, query)
		}(),
		DeleteURL: fmt.Sprintf("/admin/table/%s/delete", tableName),
	}

	// Enhanced database content with modern design
	return html.Div(
		html.Input(html.Name("table-name"), html.Type("hidden"), html.ID("table-name")),

		adminModal(),
		adminAddModal(tableName, csrfToken),

		// Enhanced main container with modern styling
		html.Div(
			html.Class("config-section-enhanced"),
			// Enhanced status messages with modern alerts
			html.Div(html.Class("alert-success-enhanced d-none"), html.ID("db-success")),
			html.Div(html.Class("alert-danger-enhanced d-none"), html.ID("db-error")),
			// Enhanced page header with AdminKit design
			renderPageHeaderActions(
				strings.ReplaceAll(tableName, "_", " "),
				"Manage database records with advanced filtering and real-time operations",
				html.Div(
					html.Class("ms-auto d-flex gap-2"),
					html.Button(
						html.Class("btn btn-outline-secondary btn-sm"),
						html.Type("button"),
						html.Data("bs-toggle", "modal"),
						html.Data("bs-target", "#addRecordModal"),
						html.I(html.Class("fas fa-plus me-1")),
						gomponents.Text("Add Record"),
					),
					html.Button(
						html.Class("btn btn-outline-secondary btn-sm"),
						html.Type("button"),
						html.ID("refresh-table"),
						html.I(html.Class("fas fa-sync-alt me-1")),
						gomponents.Text("Refresh"),
					),
				),
			),
			// Button description region
			adminButtonDescription(tableName),
			// Enhanced custom filters
			renderCustomFilters(tableName),
			// Enhanced table container
			html.Div(
				html.Class("database-table-container"),
				html.ID("table-content"),
				renderTable(&tableInfo, csrfToken),
			),
		),
	)
}

// adminButtonDescription returns a description panel explaining the available action buttons for the given table.
func adminButtonDescription(tableName string) gomponents.Node {
	desc := tableActionHelp(tableName)

	return html.Div(
		html.Class("alert alert-info py-2 px-3 mb-3"),
		html.Style("font-size: 0.85rem;"),
		html.I(html.Class("fas fa-info-circle me-2")),
		gomponents.Text(desc),
	)
}

// adminModal component.
func adminModal() gomponents.Node {
	return html.Div(
		html.Class("modal fade"),
		html.ID("editFormModal"),

		html.Div(
			html.Class("modal-dialog modal-xl modal-dialog-scrollable"),

			html.Div(
				html.Class("modal-content"),

				html.Div(
					html.Class("modal-header"),
					html.H5(html.Class("modal-title"), gomponents.Text("Edit Record")),
					html.Button(
						html.Class("btn-close"),
						gomponents.Attr("data-bs-dismiss", "modal"),
						gomponents.Attr("aria-label", "Close"),
					),
				),

				html.Div(
					html.Class("modal-body"),
					html.ID("modal-body-content"),
					// The form content will be loaded here by the DataTables edit handler
				),
			),
		),
	)
}

// adminAddModal component.
func adminAddModal(tableName string, csrfToken string) gomponents.Node {
	// Get table columns to create empty data map - use form-specific columns to exclude joined columns
	emptyData := make(map[string]any)
	tableColumns := getAdminFormColumns(new(tableName))

	// Initialize empty data for all columns except auto-generated ones
	for tableColumnIndex := range tableColumns {
		col := tableColumns[tableColumnIndex]
		columnName := col.Name

		if strings.Contains(col.Name, " as ") {
			columnName = strings.Split(col.Name, " as ")[1]
		}

		// Skip auto-generated fields
		if columnName == "id" || columnName == "created_at" || columnName == "updated_at" {
			continue
		}

		// Initialize boolean-like fields as integers (0 = false) so they render as switches
		if columnName == "missing" || columnName == "blacklisted" ||
			columnName == "dont_search" ||
			columnName == "dont_upgrade" ||
			columnName == "use_regex" ||
			columnName == "proper" ||
			columnName == "extended" ||
			columnName == "repack" ||
			columnName == "ignore_runtime" ||
			columnName == "adult" ||
			columnName == "search_specials" ||
			columnName == "quality_reached" {
			emptyData[columnName] = 0
		} else {
			emptyData[columnName] = ""
		}
	}

	return html.Div(
		html.Class("modal fade"),
		html.ID("addRecordModal"),

		html.Div(
			html.Class("modal-dialog modal-lg"),

			html.Div(
				html.Class("modal-content"),

				html.Div(
					html.Class("modal-header"),
					html.H5(html.Class("modal-title"), gomponents.Text("Add New Record")),
					html.Button(
						html.Class("btn-close"),
						gomponents.Attr("data-bs-dismiss", "modal"),
						gomponents.Attr("aria-label", "Close"),
					),
				),
				html.Div(
					html.Class("modal-body"),
					renderTableEditForm(tableName, emptyData, "new", csrfToken),
				),
			),
		),
	)
}

// adminJavaScript component.
func adminJavaScript() gomponents.Node {
	jsContent := `
			function showToaster(type, message) {								
						// Fallback for missing Bootstrap or when toasts don't work
						if (typeof bootstrap === 'undefined' || !bootstrap.Toast) {
										alert((type === 'success' ? '✓ ' : '✗ ') + message);
							return;
						}
						
						const toastContainer = document.getElementById('toastContainer');
						if (!toastContainer) {
										alert((type === 'success' ? '✓ ' : '✗ ') + message);
							return;
						}
						
						const toastId = 'toast-' + Date.now();
						
						// Determine toast styling based on type
						let bgClass, iconClass, headerText;
						switch(type) {
							case 'success':
								bgClass = 'bg-success text-white';
								iconClass = 'fas fa-check-circle';
								headerText = _t('Success');
								break;
							case 'error':
								bgClass = 'bg-danger text-white';
								iconClass = 'fas fa-exclamation-circle';
								headerText = _t('Error');
								break;
							case 'warning':
								bgClass = 'bg-warning text-dark';
								iconClass = 'fas fa-exclamation-triangle';
								headerText = _t('Warning');
								break;
							case 'info':
							default:
								bgClass = 'bg-info text-white';
								iconClass = 'fas fa-info-circle';
								headerText = _t('Info');
								break;
						}
						
						// Create toast HTML
						const toastHTML = ` + "`" + `
							<div id="${toastId}" class="toast align-items-center ${bgClass} border-0" role="alert" aria-live="assertive" aria-atomic="true">
								<div class="d-flex">
									<div class="toast-body d-flex align-items-center">
										<i class="${iconClass} me-2"></i>
										<span class="gmd-toast-msg"></span>
									</div>
									<button type="button" class="btn-close btn-close-white me-2 m-auto" data-bs-dismiss="toast" aria-label="Close"></button>
								</div>
							</div>
						` + "`" + `;
						
						// Add toast to container
						toastContainer.insertAdjacentHTML('beforeend', toastHTML);
						
						try {
							// Initialize and show the toast
							const toastElement = document.getElementById(toastId);
							// Messages carry server/provider text (titles, error strings) - never parse them as HTML.
							toastElement.querySelector('.gmd-toast-msg').textContent = String(message == null ? '' : message);
							const toast = new bootstrap.Toast(toastElement, {
								autohide: true,
								delay: type === 'error' ? 8000 : 4000  // Error messages stay longer
							});
							
							// Remove toast from DOM after it's hidden
							toastElement.addEventListener('hidden.bs.toast', function() {
								toastElement.remove();
							});
							
							toast.show();
									} catch (error) {
										alert((type === 'success' ? '✓ ' : '✗ ') + message);
						}
					}
					
					// Global error handler for AJAX requests
					window.showToaster = showToaster;

					// Route legacy alert() calls through the toast system for a consistent UI.
					// Type is inferred from the message so existing call sites need no changes.
					if (!window.__alertPatched) {
						window.__alertPatched = true;
						window.alert = function(message) {
							var msg = String(message == null ? '' : message);
							var type = 'info';
							if (/^\s*(error|failed|invalid|please|warning|unable|could not|cannot)\b/i.test(msg) || /\berror\b/i.test(msg)) {
								type = 'error';
							} else if (/^\s*success\b/i.test(msg) || /\b(success|saved|added|updated|deleted|copied|started)\b/i.test(msg)) {
								type = 'success';
							}
							showToaster(type, msg);
						};
					}

					// gmdRemoveBox is the entry a config form's remove button takes away.
					window.gmdRemoveBox = function(btn) {
						return btn.closest('.card') || btn.closest('[id$="_card"]') || btn.parentElement;
					};

					// confirmAction shows a Bootstrap modal confirm and invokes onConfirm when accepted.
					// Replaces native confirm() so destructive actions match the app theme.
					window.confirmAction = function(title, message, onConfirm, opts) {
						opts = opts || {};
						if (typeof bootstrap === 'undefined' || !bootstrap.Modal) {
							// Fallback to native confirm if Bootstrap is unavailable.
							if (window.confirm((title ? title + '\n\n' : '') + (message || ''))) { onConfirm && onConfirm(); }
							return;
						}
						var existing = document.getElementById('globalConfirmModal');
						if (existing) { existing.remove(); }
						var confirmClass = opts.danger === false ? 'btn-primary' : 'btn-danger';
						var confirmLabel = opts.confirmLabel || _t('Confirm');
						var html = '' +
							'<div class="modal fade" id="globalConfirmModal" tabindex="-1" aria-hidden="true">' +
							'  <div class="modal-dialog modal-dialog-centered">' +
							'    <div class="modal-content">' +
							'      <div class="modal-header">' +
							'        <h5 class="modal-title"><i class="fas fa-question-circle me-2 text-warning"></i>' + (title || _t('Please confirm')) + '</h5>' +
							'        <button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button>' +
							'      </div>' +
							'      <div class="modal-body">' + (message || '') + '</div>' +
							'      <div class="modal-footer">' +
							'        <button type="button" class="btn btn-secondary" data-bs-dismiss="modal">' + _t('Cancel') + '</button>' +
							'        <button type="button" class="btn ' + confirmClass + '" id="globalConfirmOk">' + confirmLabel + '</button>' +
							'      </div>' +
							'    </div>' +
							'  </div>' +
							'</div>';
						document.body.insertAdjacentHTML('beforeend', html);
						var modalEl = document.getElementById('globalConfirmModal');
						var modal = new bootstrap.Modal(modalEl);
						modalEl.querySelector('#globalConfirmOk').addEventListener('click', function() {
							modal.hide();
							onConfirm && onConfirm();
						});
						modalEl.addEventListener('hidden.bs.modal', function() { modalEl.remove(); });
						modal.show();
					};

					// gmdApiProxyFetch calls the session-authenticated admin proxy
					// (admin_proxy.go) for the small set of external, apikey-gated
					// API actions the admin UI's own JS needs to trigger (search,
					// queue-cancel, etc.) - the real WebAPIKey never reaches the
					// browser this way; the proxy attaches it server-side after
					// re-checking the admin session + CSRF token.
					window.gmdApiProxyFetch = function(path) {
						var csrfInput = document.querySelector('input[name="csrf_token"]');
						var csrfToken = csrfInput ? csrfInput.value : '';
						return fetch('/admin/proxy?path=' + encodeURIComponent(path), {
							method: 'POST',
							headers: { 'X-CSRF-Token': csrfToken }
						});
					};

					// gmdGenerateApiKey fetches a fresh random API key and fills the
					// named field with it - it does not save the config itself, so
					// the admin must still click Save, exactly as if they had typed
					// a new value in by hand.
					window.gmdGenerateApiKey = function(fieldName) {
						var csrfInput = document.querySelector('input[name="csrf_token"]');
						var csrfToken = csrfInput ? csrfInput.value : '';
						fetch('/admin/generate-apikey', {
							method: 'POST',
							headers: { 'X-CSRF-Token': csrfToken }
						}).then(function(r) { return r.text(); }).then(function(key) {
							var el = document.querySelector('[name=' + CSS.escape(fieldName) + ']');
							// Secret fields render as password inputs; reveal the new key so the admin can note it.
							if (el) { el.value = key; if (el.type === 'password') { el.type = 'text'; } }
						});
					};

					// gmdFindTool asks the server where the program of a tool path
					// setting is and fills the field with it (not saved).
					window.gmdFindTool = function(btn, field, fieldName) {
						var csrfInput = document.querySelector('input[name="csrf_token"]');
						var el = document.querySelector('[name=' + CSS.escape(fieldName) + ']');
						// The status line goes below the field (the button is in its input group).
						var wrap = btn.closest('.form-group') || btn.parentNode;
						var status = wrap.querySelector('.gmd-findtool-status');
						if (!status) { status = document.createElement('small'); status.className = 'gmd-findtool-status d-block mt-1'; wrap.appendChild(status); }
						var body = new URLSearchParams({ field: field, value: el ? el.value : '' });
						btn.disabled = true;
						status.className = 'text-muted gmd-findtool-status d-block mt-1';
						status.textContent = 'Searching…';
						fetch('/admin/findtool', {
							method: 'POST',
							headers: { 'X-CSRF-Token': csrfInput ? csrfInput.value : '' },
							body: body
						}).then(function(r) { return r.json(); }).then(function(res) {
							if (res.found) {
								if (el) { el.value = res.value; }
								status.className = 'text-success gmd-findtool-status d-block mt-1';
								status.textContent = 'Found ' + res.path + (res.version ? ' (' + res.version + ')' : '') + ' - remember to Save.';
							} else {
								status.className = 'text-danger gmd-findtool-status d-block mt-1';
								status.textContent = res.message || res.error || 'Not found';
							}
						}).catch(function(e) {
							status.className = 'text-danger gmd-findtool-status d-block mt-1';
							status.textContent = String(e);
						}).finally(function() { btn.disabled = false; });
					};

					// Route HTMX hx-confirm prompts through the styled modal instead of native confirm().
					if (!window.__htmxConfirmPatched) {
						window.__htmxConfirmPatched = true;
						document.addEventListener('htmx:confirm', function(e) {
							if (!e.detail || !e.detail.question) { return; }
							e.preventDefault();
							window.confirmAction('Please confirm', e.detail.question, function() {
								e.detail.issueRequest(true);
							});
						});
					}
			// Add CSS for Choices.js z-index fix
			if (!document.querySelector('#choices-css-fix')) {
				var style = document.createElement('style');
				style.id = 'choices-css-fix';
				style.textContent = '.choices { position: relative; } ' +
					'.choices[data-type*="select-one"] .choices__inner { cursor: pointer; } ' +
					'.choices__list--dropdown.is-active { transform: none !important; } ' +
					// Not in scrollable dialogs: their body must scroll (Library, Calendar).
					'.form-card, .form-cards-grid, .modal-dialog:not(.modal-dialog-scrollable) .modal-body, .card-body, .edit-form-container, .edit-form-fields, .config-section-enhanced { overflow: visible !important; } ' +
					'.choices.is-open .choices__list--dropdown { visibility: visible !important; opacity: 1 !important; pointer-events: auto !important; } ' +
					'.form-group-enhanced .form-check-input-modern:checked + label::after { content: "✓"; position: absolute; right: 10px; color: #28a745; font-weight: bold; } ' +
					'.form-group-enhanced { position: relative; } ' +
					'.form-group-enhanced .form-check-input-modern { position: relative; }';
				document.head.appendChild(style);
			}

			// Each form owns its dropdowns, including forms inserted after page load.
			window.initChoicesGlobal = function(root) {
				if (typeof Choices === 'undefined') { return; }
				(root || document).querySelectorAll('select.choices-ajax[data-ajax-url]').forEach(function(element) {
					if (element.choicesInstance) { return; }

					var placeholder = element.dataset.placeholder || _t('Select...');
					var allowCustom = element.dataset.allowCustom === 'true';
					var choices = new Choices(element, {
						placeholder: true,
						placeholderValue: placeholder,
						searchPlaceholderValue: _t('Search'),
						searchChoices: false,
						renderChoiceLimit: 50,
						shouldSort: false,
						allowHTML: false,
						addItems: allowCustom,
						addItemText: allowCustom ? 'Press Enter to add custom value' : '',
						duplicateItemsAllowed: false,
						removeItemButton: element.dataset.allowClear === 'true',
						position: 'auto'
					});
					element.choicesInstance = choices;

					var input = element.closest('.choices').querySelector('.choices__input--cloned');
					var threshold = Number(element.dataset.searchThreshold) || 1;
					var request, timer, loadedTerm;

					function cancelSearch() {
						clearTimeout(timer);
						if (request) { request.abort(); }
					}

					function loadChoices(term) {
						cancelSearch();
						var controller = new AbortController();
						request = controller;
						var body = new URLSearchParams({search: term, page: '1'});
						var configEl = document.getElementById(element.dataset.configSource || '');
						if (configEl && configEl.value) { body.set('media_config', configEl.value); }
						var token = element.form && element.form.elements.namedItem('csrf_token');
						fetch(element.dataset.ajaxUrl, {
							method: 'POST',
							headers: {'X-CSRF-Token': token ? token.value : gmdCsrfToken()},
							body: body,
							signal: controller.signal
						}).then(function(response) {
							if (!response.ok) { throw new Error('HTTP ' + response.status); }
							return response.json();
						}).then(function(data) {
							if (controller.signal.aborted || !element.isConnected) { return; }
							var current = element.value;
							var options = (data.results || []).filter(function(item) {
								return String(item.id) !== current;
							}).map(function(item) {
								return {value: String(item.id), label: item.text};
							});
							// Replacing the result list keeps the selected item and its form value.
							choices.setChoices(options, 'value', 'label', true, false);
							loadedTerm = term;
						}).catch(function(error) {
							if (error.name !== 'AbortError') { console.error('Error loading choices:', error); }
						});
					}

					input.addEventListener('input', function() {
						var term = input.value.trim();
						cancelSearch();
						loadedTerm = undefined;
						choices.clearChoices();
						if (term.length && term.length < threshold) { return; }
						timer = setTimeout(function() { loadChoices(term); }, 180);
					});

					element.addEventListener('showDropdown', function() {
						var term = input.value.trim();
						if (loadedTerm !== term && (!term.length || term.length >= threshold)) {
							loadChoices(term);
						}
					});

					// A media configuration change invalidates both results and selection.
					element.choicesReload = function() {
						choices.clearInput();
						choices.setChoices([{value: '', label: placeholder, placeholder: true, selected: true}],
							'value', 'label', true, true, true);
						loadChoices('');
					};
				});
			};

			// Centralized DataTable initialization function
			window.initDataTable = function(selector, options) {
				console.log('initDataTable called with:', selector, options);
				// Check if DataTables is available
				if (!$.fn.DataTable) {
					console.warn('DataTables not available for selector:', selector);
					return null;
				}
				
				// Default configuration
				var defaultConfig = {
					pageLength: 25,
					responsive: true,
					destroy: true,
					searching: true,
					ordering: true,
					paging: true,
					language: {
						search: "Filter:",
						lengthMenu: "Show _MENU_ entries per page",
						info: "Showing _START_ to _END_ of _TOTAL_ entries",
						zeroRecords: "No matching records found",
						emptyTable: "No data available in table"
					}
				};
				
				// Server-side specific defaults
				if (options && options.serverSide) {
					defaultConfig.processing = true;
					defaultConfig.serverSide = true;
					defaultConfig.order = [[ 0, "desc" ]];
				}
				
				// Merge provided options with defaults
				var config = $.extend(true, {}, defaultConfig, options || {});
				
				// Initialize DataTable
				var table = $(selector).DataTable(config);
				
				return table;
			};
			
			$(document).on('shown.bs.modal', '#addRecordModal, #editFormModal', function() {
				window.initChoicesGlobal(this);
			});

			// Enhanced form submission handling for tools sidebar
			document.addEventListener('DOMContentLoaded', function() {
				// Ensure form submissions work with both form-group and form-group-enhanced
				const forms = document.querySelectorAll('form');
				forms.forEach(function(form) {
					form.addEventListener('submit', function(e) {
						// Find all checkboxes in the form (both regular and modern)
						const checkboxes = form.querySelectorAll('input[type="checkbox"]');
						checkboxes.forEach(function(checkbox) {
							// Ensure checkbox values are properly serialized
							if (checkbox.checked && !checkbox.value) {
								checkbox.value = 'on';
							}
						});
					});
				});
				
				// Initialize Choices.js on page load
				if (window.initChoicesGlobal) {
					window.initChoicesGlobal();
				}
				
				// Add current page highlighting
				const currentPath = window.location.pathname;
				document.querySelectorAll('.sidebar-link[href]').forEach(function(link) {
					if (link.getAttribute('href') === currentPath) {
						const parentItem = link.closest('.sidebar-item');
						if (parentItem) {
							parentItem.classList.add('current');
							// Expand parent dropdown if this is a sub-item
							const parentDropdown = parentItem.closest('.sidebar-dropdown');
							if (parentDropdown) {
								parentDropdown.classList.add('show');
								const parentToggle = document.querySelector('[data-bs-target="#' + parentDropdown.id + '"]');
								if (parentToggle) parentToggle.classList.remove('collapsed');
							}
						}
					}
				});
			});
		`

	return html.Script(gomponents.Raw(jsContent))
}

// getDropdownOptionByID retrieves a single dropdown option by ID for preselection.
func getDropdownOptionByID(tableName, fieldName string, id *int) *map[string]any {
	switch tableName {
	case "dbmovies":
		if movie, err := database.Structscan[database.Dbmovie](
			"SELECT id, title FROM dbmovies WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(movie.ID, movie.Title)
		}

	case "dbseries":
		if serie, err := database.Structscan[database.Dbserie](
			"SELECT id, seriename FROM dbseries WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(serie.ID, serie.Seriename)
		}

	case "dbserie_episodes":
		if episode, err := database.Structscan[database.DbserieEpisode](
			"SELECT id, identifier, title FROM dbserie_episodes WHERE id = ?",
			false,
			id,
		); err == nil {
			label := fmt.Sprintf("%s - %s", episode.Identifier, episode.Title)
			return createSelect2OptionPtr(episode.ID, label)
		}

	case "movies":
		result := database.GetrowsN[database.DbstaticOneStringOneUInt](
			false,
			1,
			"SELECT dbmovies.title || ' - ' || movies.listname, movies.id FROM movies LEFT JOIN dbmovies ON movies.dbmovie_id = dbmovies.id WHERE movies.id = ?",
			id,
		)
		if len(result) > 0 {
			return createSelect2OptionPtr(result[0].Num, result[0].Str)
		}

	case "series":
		result := database.GetrowsN[database.DbstaticOneStringOneUInt](
			false,
			1,
			"SELECT dbseries.seriename || ' - ' || series.listname, series.id FROM series LEFT JOIN dbseries ON series.dbserie_id = dbseries.id WHERE series.id = ?",
			id,
		)
		if len(result) > 0 {
			return createSelect2OptionPtr(result[0].Num, result[0].Str)
		}

	case "serie_episodes":
		result := database.GetrowsN[database.DbstaticOneStringOneUInt](
			false,
			1,
			"SELECT COALESCE(dbseries.seriename, 'Unknown Series') || ' - ' || COALESCE(CASE WHEN dbserie_episodes.identifier IS NOT NULL AND dbserie_episodes.identifier != 'S00E00' THEN dbserie_episodes.identifier ELSE 'ID:' || serie_episodes.id END, 'Unknown') || ' - ' || COALESCE(CASE WHEN dbserie_episodes.title IS NOT NULL AND TRIM(dbserie_episodes.title) != '' THEN dbserie_episodes.title ELSE 'Episode ' || COALESCE(dbserie_episodes.episode, 'Unknown') END, 'Unknown Episode') || ' (' || series.listname || ')', serie_episodes.id FROM serie_episodes LEFT JOIN dbserie_episodes ON serie_episodes.dbserie_episode_id = dbserie_episodes.id LEFT JOIN series ON serie_episodes.serie_id = series.id LEFT JOIN dbseries ON series.dbserie_id = dbseries.id WHERE serie_episodes.id = ?",
			id,
		)
		if len(result) > 0 {
			return createSelect2OptionPtr(result[0].Num, result[0].Str)
		}

	case "qualities":
		// Determine quality type based on field name
		var typeFilter string

		switch fieldName {
		case "resolution_id":
			typeFilter = " AND type = 1"
		case "quality_id":
			typeFilter = " AND type = 2"
		case "codec_id":
			typeFilter = " AND type = 3"
		case "audio_id":
			typeFilter = " AND type = 4"
		default:
			typeFilter = ""
		}

		query := "SELECT id, name FROM qualities WHERE id = ?" + typeFilter
		if quality, err := database.Structscan[database.Qualities](query, false, id); err == nil {
			return createSelect2OptionPtr(quality.ID, quality.Name)
		}

	// Book tables
	case "dbbooks":
		if book, err := database.Structscan[database.Dbbook](
			"SELECT id, title FROM dbbooks WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(book.ID, book.Title)
		}

	case "dbauthors":
		if author, err := database.Structscan[database.Dbauthor](
			"SELECT id, name FROM dbauthors WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(author.ID, author.Name)
		}

	case "books":
		result := database.GetrowsN[database.DbstaticOneStringOneUInt](
			false,
			1,
			"SELECT COALESCE((SELECT au.name FROM dbauthors au WHERE au.id = dbbooks.dbauthor_id) || ' - ', '') || dbbooks.title || ' - ' || books.listname, books.id FROM books LEFT JOIN dbbooks ON books.dbbook_id = dbbooks.id WHERE books.id = ?",
			id,
		)
		if len(result) > 0 {
			return createSelect2OptionPtr(result[0].Num, result[0].Str)
		}

	case "dbcomics":
		result := database.GetrowsN[database.DbstaticOneStringOneUInt](
			false,
			1,
			"SELECT title, id FROM dbcomics WHERE id = ?",
			id,
		)
		if len(result) > 0 {
			return createSelect2OptionPtr(result[0].Num, result[0].Str)
		}

	case "comics":
		result := database.GetrowsN[database.DbstaticOneStringOneUInt](
			false,
			1,
			"SELECT dbcomics.title || ' - ' || comics.listname, comics.id FROM comics LEFT JOIN dbcomics ON comics.dbcomic_id = dbcomics.id WHERE comics.id = ?",
			id,
		)
		if len(result) > 0 {
			return createSelect2OptionPtr(result[0].Num, result[0].Str)
		}

	// Audiobook tables
	case "dbaudiobooks":
		if audiobook, err := database.Structscan[database.Dbaudiobook](
			"SELECT id, title FROM dbaudiobooks WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(audiobook.ID, audiobook.Title)
		}

	case "dbnarrators":
		if narrator, err := database.Structscan[database.Dbnarrator](
			"SELECT id, name FROM dbnarrators WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(narrator.ID, narrator.Name)
		}

	case "audiobooks":
		result := database.GetrowsN[database.DbstaticOneStringOneUInt](
			false,
			1,
			"SELECT COALESCE((SELECT au.name FROM dbaudiobook_authors aba JOIN dbauthors au ON au.id = aba.dbauthor_id WHERE aba.dbaudiobook_id = dbaudiobooks.id LIMIT 1) || ' - ', '') || dbaudiobooks.title || ' - ' || audiobooks.listname, audiobooks.id FROM audiobooks LEFT JOIN dbaudiobooks ON audiobooks.dbaudiobook_id = dbaudiobooks.id WHERE audiobooks.id = ?",
			id,
		)
		if len(result) > 0 {
			return createSelect2OptionPtr(result[0].Num, result[0].Str)
		}

	// Music tables
	case "dbalbums":
		if album, err := database.Structscan[database.Dbalbum](
			"SELECT id, title FROM dbalbums WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(album.ID, album.Title)
		}

	case "dbartists":
		if artist, err := database.Structscan[database.Dbartist](
			"SELECT id, name FROM dbartists WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(artist.ID, artist.Name)
		}

	case "albums":
		result := database.GetrowsN[database.DbstaticOneStringOneUInt](
			false,
			1,
			"SELECT COALESCE((SELECT ar.name FROM dbalbum_artists aa JOIN dbartists ar ON ar.id = aa.dbartist_id WHERE aa.dbalbum_id = dbalbums.id LIMIT 1) || ' - ', '') || dbalbums.title || ' - ' || albums.listname, albums.id FROM albums LEFT JOIN dbalbums ON albums.dbalbum_id = dbalbums.id WHERE albums.id = ?",
			id,
		)
		if len(result) > 0 {
			return createSelect2OptionPtr(result[0].Num, result[0].Str)
		}

	// Alternative title tables
	case "dbbook_titles":
		if title, err := database.Structscan[database.DbbookTitle](
			"SELECT id, title FROM dbbook_titles WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(title.ID, title.Title)
		}

	case "dbaudiobook_titles":
		if title, err := database.Structscan[database.DbaudiobookTitle](
			"SELECT id, title FROM dbaudiobook_titles WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(title.ID, title.Title)
		}

	case "dbalbum_titles":
		if title, err := database.Structscan[database.DbalbumTitle](
			"SELECT id, title FROM dbalbum_titles WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(title.ID, title.Title)
		}

	// Series and track tables
	case "dbbook_series":
		if series, err := database.Structscan[database.DbbookSeries](
			"SELECT id, name FROM dbbook_series WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(series.ID, series.Name)
		}

	case "book_series":
		result := database.GetrowsN[database.DbstaticOneStringOneUInt](
			false,
			1,
			"SELECT dbbook_series.name || ' - ' || book_series.listname, book_series.id FROM book_series LEFT JOIN dbbook_series ON book_series.dbbook_series_id = dbbook_series.id WHERE book_series.id = ?",
			id,
		)
		if len(result) > 0 {
			return createSelect2OptionPtr(result[0].Num, result[0].Str)
		}

	case "dbtracks":
		if track, err := database.Structscan[database.Dbtrack](
			"SELECT id, title FROM dbtracks WHERE id = ?",
			false,
			id,
		); err == nil {
			return createSelect2OptionPtr(track.ID, track.Title)
		}

	// Tracked authors and artists
	case "authors":
		result := database.GetrowsN[database.DbstaticOneStringOneUInt](
			false,
			1,
			"SELECT dbauthors.name || ' - ' || authors.listname, authors.id FROM authors LEFT JOIN dbauthors ON authors.dbauthor_id = dbauthors.id WHERE authors.id = ?",
			id,
		)
		if len(result) > 0 {
			return createSelect2OptionPtr(result[0].Num, result[0].Str)
		}

	case "artists":
		result := database.GetrowsN[database.DbstaticOneStringOneUInt](
			false,
			1,
			"SELECT dbartists.name || ' - ' || artists.listname, artists.id FROM artists LEFT JOIN dbartists ON artists.dbartist_id = dbartists.id WHERE artists.id = ?",
			id,
		)
		if len(result) > 0 {
			return createSelect2OptionPtr(result[0].Num, result[0].Str)
		}
	}

	return nil
}

func renderTableEditForm(
	table string,
	data map[string]any,
	id string,
	csrfToken string,
) gomponents.Node {
	formNodes := []gomponents.Node{
		html.Input(html.Type("hidden"), html.Name("csrf_token"), html.Value(csrfToken)),
	}

	// logger.Logtype("info", 1).Any("csrf", csrfToken).Msg("testtable")

	// Get table columns for displaynames - use form-specific columns to exclude joined columns
	tableColumns := getAdminFormColumns(new(table))

	formID := logger.JoinStrings("db-table-form-", table, "-", id)
	columnMap := make(map[string]string)

	for tableColumnIndex := range tableColumns {
		col := tableColumns[tableColumnIndex]
		cleanName := col.Name

		if strings.Contains(col.Name, " as ") {
			cleanName = strings.Split(col.Name, " as ")[1]
		}

		columnMap[cleanName] = col.DisplayName
	}

	// Helper function to get display name
	getColumnDisplayName := func(fieldName string) string {
		if displayName, exists := columnMap[fieldName]; exists {
			return displayName
		}

		// Fallback to formatted field name
		parts := strings.Split(fieldName, "_")

		var capitalizedParts []string

		for partIndex := range parts {
			part := parts[partIndex]
			if len(part) > 0 {
				capitalizedParts = append(capitalizedParts, strings.ToTitle(strings.ToLower(part)))
			}
		}

		return logger.JoinStringsSep(capitalizedParts, " ")
	}
	// Sort keys to ensure consistent field ordering
	sortedKeys := make([]string, 0, len(data))
	for col := range data {
		sortedKeys = append(sortedKeys, col)
	}

	slices.Sort(sortedKeys)

	for sortedKeyIndex := range sortedKeys {
		col := sortedKeys[sortedKeyIndex]
		fieldData := data[col]

		// Skip readonly fields entirely - don't include them in forms
		if col == "id" || col == "created_at" || col == "updated_at" || col == "lastscan" {
			continue
		}

		fieldName := logger.JoinStrings("field-", col)
		displayName := getColumnDisplayName(col)

		// The qualities' type is one of qualityTypes.
		fieldCol := col
		if table == "qualities" && col == "type" {
			fieldCol = "quality_type"
		}

		// An id that means another table here (a photo album's album_id) gets
		// no dropdown of the table its name usually stands for.
		if target := tableIDColumns[table][col]; target != "" &&
			target != searchableTableReferences[col] {
			fieldCol = ""
		}

		// Generate field based on type and special cases
		formNodes = append(
			formNodes,
			generateFormField(fieldCol, formID, fieldName, displayName, fieldData),
		)
	}

	// Add save button to form
	formNodes = append(formNodes,
		html.Div(
			html.Class("mt-3"),
			html.Button(
				html.Type("submit"),
				html.Class("btn btn-primary me-2"),
				gomponents.Text("Save Changes"),
			),
			html.Button(
				html.Type("button"),
				html.Class("btn btn-secondary"),
				html.Data("bs-dismiss", "modal"),
				gomponents.Text("Cancel"),
			),
		),
	)

	// Determine form title and action based on whether we're adding or editing
	var (
		formTitle  string
		formAction string
	)

	if id == "new" {
		formTitle = "Add New Row"
		formAction = logger.JoinStrings("/admin/table/", table, "/insert")
	} else {
		formTitle = "Edit Row"
		formAction = logger.JoinStrings("/admin/table/", table, "/update/", id)
	}

	return html.Div(
		html.Class("edit-form-container"),
		html.H5(html.Class("mb-3"), gomponents.Text(formTitle)),
		// Enhanced form with modern styling
		html.Form(
			html.Method("post"),
			html.Action(formAction),
			html.ID(formID),
			html.Class("edit-form-modern"),

			// Form fields container
			html.Div(
				html.Class("edit-form-fields"),
				gomponents.Group(formNodes),
			),
		),
	)
}

func renderTable(tableInfo *TableInfo, csrfToken string) gomponents.Node {
	header := make([]gomponents.Node, 0, len(tableInfo.Columns)+1)
	aliases := make([]string, 0, len(tableInfo.Columns))

	cols := tableInfo.Columns
	for colIndex := range cols {
		col := cols[colIndex]

		var addnode gomponents.Node

		// Extract the alias from "table.column as alias" format for display
		columnAlias := col.Name
		if strings.Contains(strings.ToLower(col.Name), " as ") {
			parts := strings.Split(col.Name, " as ")
			if len(parts) == 2 {
				columnAlias = strings.TrimSpace(parts[1])
			}
		}

		// Check the alias (not the full col.Name) for priority assignment
		switch columnAlias {
		case "id", "title", "seriename", "name", "identifier", "listname", "filename", "year":
			addnode = html.Data("priority", "1")

		case "created_at", "updated_at", "release_date", "first_aired", "overview":
			addnode = html.Data("priority", "100000")
		}

		aliases = append(aliases, columnAlias)

		header = append(
			header,
			html.Th(
				html.Class("sorting"),
				html.Role("columnheader"),
				html.Data("column-name", columnAlias),
				addnode,
				gomponents.Text(col.DisplayName),
			),
		)
	}

	// Add Actions column header
	header = append(
		header,
		html.Th(
			html.Role("columnheader"),
			html.Data("priority", "2"),
			html.Data("sortable", "false"),
			html.Data("orderable", "false"),
			gomponents.Text("Actions"),
		),
	)

	return gomponents.Group(
		[]gomponents.Node{
			html.Div(html.Class("datatables-reponsive_wrapper"),
				html.Table(
					html.ID("table-data"),
					html.Class("table table-striped datatable"),
					html.THead(
						html.Tr(
							header...,
						),
					),
				),
				tableScripts(tableInfo, csrfToken, aliases),
			),
		})
}
