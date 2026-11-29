package api

import (
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

func addCSS() gomponents.Node {
	return html.StyleEl(gomponents.Raw(`
					.sidebar-dropdown .sidebar-link:before {
    					content: unset;
					}
					.listunstyle { list-style-type: none; }
					/* AdminKit colours headings itself: in a coloured card header
					   (bg-* text-white / text-dark) they take the header's colour. */
					.card-header[class*="bg-"] :is(h1, h2, h3, h4, h5, h6, .card-title) { color: inherit; }
					/* The footer stays in view at the window's bottom on long pages
					   (sticky in the content column, so it follows the sidebar);
					   above a docked player. Under dropdowns and dialogs. */
					.main > .footer { position: sticky; bottom: 0; z-index: 900; border-top: 1px solid var(--bs-border-color); }
					body.lp-docked .main > .footer { bottom: var(--lp-h, 0px); }
					/* Tabs in a dialog: the panel would have the dialog's color. */
					.modal .tab>.nav-tabs .nav-link.active, .modal .tab>.tab-content { background: var(--bs-tertiary-bg); }
					/* The entry a remove button would take away. */
					.gmd-remove-target { outline: 2px dashed var(--bs-danger); outline-offset: 3px; }
					/* Choices.js (searchable selects): AdminKit sets none of its
					   colors, so the open list stayed white in dark mode. */
					:root {
						--choices-bg-color: var(--bs-body-bg);
						--choices-bg-color-dropdown: var(--ak-surface-bg, var(--bs-body-bg));
						--choices-keyline-color: var(--bs-border-color);
						--choices-highlighted-color: var(--bs-tertiary-bg);
						--choices-text-color: var(--bs-body-color);
						--choices-item-color: var(--bs-body-color);
						--choices-primary-color: var(--bs-primary);
					}
					/* AdminKit pads .alert-message, not .alert; plain alerts get the
					   same padding and stack their content. */
					.alert:not(:has(> .alert-message)) { display: block; padding: .95rem; }
					.alert-dismissible:not(:has(> .alert-message)) { padding-right: 2.85rem; }
					.field-help-hint { font-size: 0.78rem; margin-top: 0; }
					.field-help-toggle { font-size: 0.78rem; line-height: 1.2; text-decoration: none; vertical-align: baseline; }
					.field-help-toggle .fa-chevron-down { font-size: 0.65em; transition: transform 0.2s; }
					.field-help-toggle:not(.collapsed) .fa-chevron-down { transform: rotate(180deg); }
					.field-help-toggle.collapsed .when-open, .field-help-toggle:not(.collapsed) .when-collapsed { display: none; }
					.field-help {
						font-size: 0.8rem; line-height: 1.45; color: var(--bs-secondary-color);
						background: var(--bs-tertiary-bg); border: 1px solid var(--bs-border-color); border-left: 3px solid var(--bs-primary);
						border-radius: 0.375rem; padding: 0.6rem 0.85rem;
						overflow-wrap: anywhere;
					}
					.field-help p { margin: 0 0 0.35rem; }
					.field-help p:last-child, .field-help ul:last-child { margin-bottom: 0; }
					.field-help ul { margin: 0.15rem 0 0.4rem; padding-left: 1.1rem; }
					.field-help li { margin-bottom: 0.1rem; }
					.field-help-heading { font-weight: 600; margin: 0.35rem 0 0.15rem; color: var(--bs-emphasis-color); }
					.field-help-heading:first-child { margin-top: 0; }
					.choice-chip { font-size: 0.8rem; }
					.choice-chip-value { opacity: 0.7; font-size: 0.85em; margin-left: 0.35em; font-family: var(--bs-font-monospace, monospace); }
					.alert-column { flex-direction: column; }
					.collapse {
						transition: height 0.35s cubic-bezier(0.4, 0, 0.2, 1) !important;
					}
					.collapsing {
						transition: height 0.35s cubic-bezier(0.4, 0, 0.2, 1) !important;
					}
					
					/* Loading states for HTMX requests */
					.htmx-request {
						opacity: 0.7;
						transition: opacity 0.3s ease;
					}
					/* The spinner has the element's text colour: white on a
					   coloured button, the text colour on the page, in both
					   themes. */
					.htmx-request::after {
						content: '';
						position: absolute;
						top: 50%;
						left: 50%;
						width: 20px;
						height: 20px;
						margin: -10px 0 0 -10px;
						border: 2px solid currentColor;
						border-radius: 50%;
						border-top-color: transparent;
						animation: spin 1s linear infinite;
					}
					/* On a button: beside its label (not over it), and the
					   button barely dimmed so both stay readable. */
					.btn.htmx-request { opacity: .85; }
					.btn.htmx-request::after {
						position: static;
						display: inline-block;
						width: 1em;
						height: 1em;
						margin: 0 0 0 .5em;
						vertical-align: -.15em;
						border-width: .15em;
					}
					
					@keyframes spin {
						to { transform: rotate(360deg); }
					}
					
					.array-item-header {
						display: flex;
						justify-content: between;
						align-items: center;
						margin-bottom: 1rem;
					}
					.btn-sm { font-size: 0.875rem; }
					.nested-array {
						border-left: 3px solid var(--bs-primary);
						padding-left: 1rem;
						margin-left: 1rem;
					}
					
					/* Our switches (form-check-input-modern) sit without Bootstrap's indent. */
					.form-check:has(> .form-check-input-modern) {
						padding: 0;
					}
					
					/* Database pages: the filters and the table as the template's
					   cards, the DataTables 1.x controls in its form look. */
					.filters-card-enhanced, .database-table-container {
						background: var(--ak-surface-bg, var(--bs-body-bg));
						border-radius: var(--bs-border-radius);
						box-shadow: var(--bs-box-shadow-sm);
						margin-bottom: 1rem;
					}
					.database-table-container { padding: 1rem; }
					.filters-header {
						padding: .75rem 1rem;
						display: flex;
						justify-content: space-between;
						align-items: center;
						cursor: pointer;
					}
					.filters-body { padding: 0 1rem 1rem; }
					.filters-grid {
						display: grid;
						grid-template-columns: repeat(auto-fit, minmax(250px, 1fr));
						gap: 1rem;
						align-items: end;
					}
					.dataTables_wrapper .dataTables_length { float: left; margin: 0 1rem 1rem 0; }
					.dataTables_wrapper .dataTables_length label,
					.dataTables_wrapper .dataTables_filter label { display: flex; align-items: center; white-space: nowrap; margin: 0; }
					.dataTables_wrapper .dataTables_filter { float: right; margin-bottom: 1rem; }
					.dataTables_wrapper .dataTables_length select,
					.dataTables_wrapper .dataTables_filter input {
						background-color: var(--bs-body-bg);
						color: var(--bs-body-color);
						border: var(--bs-border-width) solid var(--bs-border-color);
						border-radius: var(--bs-border-radius);
						padding: .25rem .5rem;
						margin: 0 .5rem;
					}
					.dataTables_wrapper .dataTables_filter input { min-width: 200px; margin-right: 0; }
					.dataTables_wrapper .dataTables_info,
					.dataTables_wrapper .dataTables_paginate { margin-top: 1rem; }
					.dataTables_wrapper .dataTables_info { float: left; color: var(--bs-secondary-color); line-height: 2rem; }
					.dataTables_wrapper .dataTables_paginate { float: right; }
					.dataTables_wrapper .dataTables_paginate .paginate_button {
						display: inline-block;
						padding: .25rem .65rem;
						margin-left: -1px;
						border: var(--bs-border-width) solid var(--bs-border-color);
						color: var(--bs-primary) !important;
						background: transparent;
						text-decoration: none !important;
						cursor: pointer;
					}
					.dataTables_wrapper .dataTables_paginate .paginate_button:first-child { border-radius: var(--bs-border-radius) 0 0 var(--bs-border-radius); }
					.dataTables_wrapper .dataTables_paginate .paginate_button:last-child { border-radius: 0 var(--bs-border-radius) var(--bs-border-radius) 0; }
					.dataTables_wrapper .dataTables_paginate .paginate_button:hover { background: var(--bs-tertiary-bg); }
					.dataTables_wrapper .dataTables_paginate .paginate_button.current {
						background: var(--bs-primary);
						border-color: var(--bs-primary);
						color: #fff !important;
					}
					.dataTables_wrapper .dataTables_paginate .paginate_button.disabled {
						color: var(--bs-secondary-color) !important;
						cursor: not-allowed;
						background: transparent;
					}
					
					/* Actions Column Visibility and Styling */
					/* Not the responsive detail rows: their one cell is also the last
					   child and would get nowrap, centering and the sticky column. */
					.dataTables_wrapper table th:last-child,
					.dataTables_wrapper table tr:not(.child) > td:last-child {
						/* width 1% + nowrap sizes the column to its buttons (artists have five) */
						min-width: 120px !important;
						width: 1% !important;
						white-space: nowrap;
						text-align: center !important;
						position: sticky;
						right: 0;
						background: var(--ak-surface-bg, var(--bs-body-bg));
						z-index: 10;
						border-left: var(--bs-border-width) solid var(--bs-border-color) !important;
					}
					
					.dataTables_wrapper table tr.child > td {
						white-space: normal;
						text-align: left;
					}

					.dataTables_wrapper table tr.child .dtr-data {
						overflow-wrap: anywhere;
					}

					/* Actions column header styling */
					.dataTables_wrapper table th:last-child {
						background: var(--bs-tertiary-bg) !important;
						font-weight: 600;
					}
					
					/* Row hover effect - maintain actions column background */
					.dataTables_wrapper table tbody tr:not(.child):hover > td:last-child {
						background: var(--bs-tertiary-bg) !important;
					}
					
					/* Ensure actions column is always visible on mobile */
					@media (max-width: 768px) {
						.dataTables_wrapper table th:last-child,
						.dataTables_wrapper table tr:not(.child) > td:last-child {
							min-width: 100px !important;
						}
					}
					
					.modern-table-wrapper {
						position: relative;
						overflow: hidden;
					}
					
					.table-loading-overlay {
						position: absolute;
						top: 0;
						left: 0;
						right: 0;
						bottom: 0;
						background: color-mix(in srgb, var(--bs-body-bg) 92%, transparent);
						z-index: 1000;
						display: none;
						align-items: center;
						justify-content: center;
						backdrop-filter: blur(2px);
					}
					
					.loading-content {
						text-align: center;
						color: var(--bs-secondary-color);
					}
					
					.spinner-modern {
						width: 40px;
						height: 40px;
						border: 3px solid var(--bs-border-color);
						border-top: 3px solid var(--bs-secondary-color);
						border-radius: 50%;
						animation: spin 1s linear infinite;
						margin: 0 auto 1rem;
					}
					
					@keyframes spin {
						0% { transform: rotate(0deg); }
						100% { transform: rotate(360deg); }
					}
					
					.loading-text {
						margin: 0;
						font-weight: 500;
					}
					
					/* Action Buttons */
					.action-buttons-modern {
						display: flex;
						gap: 0.5rem;
						justify-content: center;
					}
					
					/* Row buttons of the database tables; each sets --action-color (dbtable_actions.go). */
					.row-action {
						border: none;
						padding: 0.5rem;
						border-radius: 8px;
						cursor: pointer;
						transition: all 0.3s ease;
						display: flex;
						align-items: center;
						justify-content: center;
						width: 36px;
						height: 36px;
						color: var(--action-color);
						background: color-mix(in srgb, var(--action-color) 10%, transparent);
					}

					.row-action:hover {
						background: color-mix(in srgb, var(--action-color) 20%, transparent);
						transform: translateY(-2px);
						box-shadow: 0 4px 12px color-mix(in srgb, var(--action-color) 30%, transparent);
					}

					.row-action i {
						font-size: 0.9rem;
					}

					/* ID Link Styling */
					.id-link {
						color: var(--bs-link-color);
						text-decoration: none;
						font-weight: 500;
						transition: all 0.2s ease;
						padding: 2px 6px;
						border-radius: 4px;
					}

					.id-link:hover {
						color: var(--bs-link-hover-color);
						background: color-mix(in srgb, var(--bs-primary) 10%, transparent);
						text-decoration: underline;
					}

					.id-link:active {
						transform: scale(0.98);
					}

					/* Enhanced Status Messages */
					.alert-success-enhanced, .alert-danger-enhanced {
						margin: 1.5rem;
						padding: 1rem 1.5rem;
						border-radius: 12px;
						border: none;
						font-weight: 500;
						animation: slideDown 0.3s ease-out;
					}
					
					.alert-success-enhanced {
						background: var(--bs-success-bg-subtle);
						color: var(--bs-success-text-emphasis);
						border-left: 4px solid var(--bs-success);
					}
					
					.alert-danger-enhanced {
						background: var(--bs-danger-bg-subtle);
						color: var(--bs-danger-text-emphasis);
						border-left: 4px solid var(--bs-danger);
					}
					
					@keyframes slideDown {
						from {
							opacity: 0;
							transform: translateY(-10px);
						}
						to {
							opacity: 1;
							transform: translateY(0);
						}
					}
					
					/* Pages and their parts in the template's look (theme colors, so
					   light and dark both work). */
					.config-section-enhanced { padding: 0; margin: 0; }
					/* Action buttons under a form (Test, Start, Save, Reset, ...) */
					.submit-group {
						display: flex;
						flex-wrap: wrap;
						align-items: center;
						gap: .5rem;
						margin-top: 1.5rem;
						padding-top: 1rem;
						border-top: var(--bs-border-width) solid var(--bs-border-color);
					}
					.submit-group .btn.htmx-request { opacity: .75; pointer-events: none; }
					.config-form-modern { background: transparent; border: none; padding: 0; }
					.form-cards-grid {
						display: grid;
						grid-template-columns: repeat(auto-fit, minmax(400px, 1fr));
						gap: 1.5rem;
						margin-bottom: 1.5rem;
					}
					.card-icon { color: var(--bs-secondary-color); font-size: 1.25rem; }
					.form-actions-enhanced {
						display: flex;
						flex-wrap: wrap;
						gap: .5rem;
						margin-bottom: 1.5rem;
					}
					.results-container-enhanced, .help-content {
						background: var(--ak-surface-bg, var(--bs-body-bg));
						border-radius: var(--bs-border-radius);
						box-shadow: var(--bs-box-shadow-sm);
						margin-bottom: 1.5rem;
					}
					.results-container-enhanced { min-height: 100px; padding: 1rem; }
					.results-container-enhanced:empty { display: none; }
					.help-section-enhanced { margin-top: 2rem; }
					.help-header { display: flex; align-items: center; gap: .5rem; margin-bottom: 1rem; }
					.help-icon { color: var(--bs-secondary-color); }
					.help-title { margin: 0; font-size: 1.15rem; font-weight: 600; }
					.help-content { padding: 1.25rem; }
					.help-grid {
						display: grid;
						grid-template-columns: repeat(auto-fit, minmax(250px, 1fr));
						gap: 1rem;
						margin-bottom: 1.5rem;
					}
					.help-card {
						display: flex;
						align-items: flex-start;
						gap: .75rem;
						padding: 1rem;
						background: var(--bs-tertiary-bg);
						border-radius: var(--bs-border-radius);
					}
					.help-card-icon i { color: var(--bs-primary); font-size: 1.1rem; }
					.help-card-content { flex: 1; }
					.help-card-content strong { display: block; font-weight: 600; margin-bottom: .25rem; }
					.help-card-content p { margin: 0; font-size: .875rem; color: var(--bs-secondary-color); }
					.help-tips { border-top: var(--bs-border-width) solid var(--bs-border-color); padding-top: 1rem; }
					.tip-item {
						display: flex;
						align-items: flex-start;
						gap: .75rem;
						margin-bottom: .5rem;
						padding: .75rem 1rem;
						background: var(--bs-tertiary-bg);
						border-radius: var(--bs-border-radius);
						border-left: 3px solid var(--bs-primary);
					}
					.tip-icon { color: var(--bs-primary); margin-top: .1rem; }
					
					/* Mobile Responsiveness */
					@media (max-width: 768px) {
						.header-content {
							flex-direction: column;
							text-align: center;
							gap: 1.5rem;
						}
						
						.header-title {
							font-size: 2rem;
						}
						
						.form-cards-grid {
							grid-template-columns: 1fr;
						}
						
						.form-actions-enhanced {
							flex-direction: column;
							align-items: center;
						}
						
						.help-grid {
							grid-template-columns: 1fr;
						}
						
						.help-card {
							flex-direction: column;
							text-align: center;
						}
					}

					/* The edit dialog's fields in columns. */
					.edit-form-fields {
						display: grid;
						grid-template-columns: repeat(auto-fit, minmax(300px, 1fr));
						column-gap: 1.5rem;
					}
					
					.form-check-input-modern {
						flex: none;
						width: 2.25rem;
						height: 1.25rem;
						margin: 0 0.5rem 0 0;
						vertical-align: middle;
						background: var(--bs-border-color);
						border: none;
						border-radius: 1rem;
						position: relative;
						cursor: pointer;
						transition: all 0.2s ease;
						appearance: none;
					}
					
					.form-check-input-modern:checked {
						background: linear-gradient(135deg, #28a745 0%, #20c997 100%);
					}
					
					.form-check-input-modern::before {
						content: '';
						position: absolute;
						top: 0.125rem;
						left: 0.125rem;
						width: 1rem;
						height: 1rem;
						background: white;
						border-radius: 50%;
						transition: all 0.2s ease;
						box-shadow: 0 1px 3px rgba(0,0,0,0.2);
					}
					
					.form-check-input-modern:checked::before {
						transform: translateX(1rem);
					}
					
					/* The switch and its label on one line. */
					.form-check:has(> .form-check-input-modern) {
						display: flex;
						align-items: center;
						gap: 0.5rem;
					}
					.form-check:has(> .form-check-input-modern) > .form-check-label,
					.form-check:has(> .form-check-input-modern) > .form-check-input-modern {
						margin: 0;
					}
					
					/* Responsive Design */
					@media (max-width: 768px) {
						.database-header-content {
							flex-direction: column;
							gap: 1.5rem;
							text-align: center;
						}
						
						.database-actions {
							width: 100%;
							justify-content: center;
						}
						
						.filters-grid {
							grid-template-columns: 1fr;
						}
						
						.action-buttons-modern {
							flex-direction: column;
						}
						
						.database-content-container {
							margin: 1rem;
						}
						
						.database-table-container {
							margin: 1rem;
						}
						
						.filters-card-enhanced {
							margin: 1rem;
						}
						
						.edit-form-fields {
							grid-template-columns: 1fr;
						}
						
						.modal-enhanced .modal-dialog,
						#editFormModal .modal-dialog {
							margin: 1rem !important;
							max-width: calc(100% - 2rem) !important;
							width: auto !important;
						}
						
						.modal-actions {
							flex-direction: column;
						}
					}
				`))
}
