package api

import (
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	hx "maragu.dev/gomponents-htmx"
	"maragu.dev/gomponents/html"
)

// renderTraktAuthPage renders a page for Trakt authentication.
func renderTraktAuthPage(setup *keySetup, notice authNotice, status authStatus) gomponents.Node {
	csrfToken := setup.csrf

	token := traktToken()
	hasToken := token != nil && token.AccessToken != ""

	return html.Div(
		html.Class("config-section-enhanced"),

		// Enhanced page header with gradient background
		renderEnhancedPageHeader(
			"fa-solid fa-key",
			"Trakt Authentication",
			"Authenticate with Trakt.tv to enable synchronized watchlists, ratings, and recommendations. This uses OAuth2 for secure authentication.",
		),

		notice.node(),
		setup.node(),

		// Current status display
		html.Div(
			func() gomponents.Node {
				if status.ok {
					return html.Class("card border-0 shadow-sm")
				}

				return html.Class("card border-0 shadow-sm border-warning")
			}(),
			html.Div(
				html.Class("card-body"),
				html.H5(
					html.Class("card-title fw-bold mb-3"),
					gomponents.Text("Current Authentication Status"),
				),
				status.node(),
				func() gomponents.Node {
					if hasToken {
						return html.Div(
							html.Class("mt-3"),
							html.H6(html.Class("fw-bold mb-2"), gomponents.Text("Token Details")),
							html.Ul(html.Class("list-unstyled"),
								html.Li(
									html.Class("mb-1"),
									html.Span(
										html.Class("badge bg-secondary me-2"),
										html.I(html.Class("fas fa-key me-1")),
										gomponents.Text("Access Token"),
									),
									html.Code(
										html.Class("text-muted"),
										gomponents.Text(
											logger.JoinStrings(token.AccessToken[:min(len(token.AccessToken), 20)], "..."),
										),
									),
								),
								html.Li(
									html.Class("mb-1"),
									html.Span(
										html.Class("badge bg-info me-2"),
										html.I(html.Class("fas fa-tag me-1")),
										gomponents.Text("Type"),
									),
									gomponents.Text(token.TokenType),
								),
								html.Li(
									html.Class("mb-0"),
									html.Span(
										html.Class("badge bg-warning me-2"),
										html.I(html.Class("fas fa-clock me-1")),
										gomponents.Text("Expiry"),
									),
									gomponents.Text(func() string {
										if token.Expiry.IsZero() {
											return "Never expires"
										}

										expiry := token.Expiry.Format("2006-01-02 15:04:05")
										if !token.IsValid() {
											return logger.JoinStrings(expiry, " (expired)")
										}

										return expiry
									}()),
								),
							),
						)
					}

					return gomponents.Text("")
				}(),
			),
		),

		// Authentication form
		html.Form(
			html.Class("config-form"),
			html.ID("traktAuthForm"),

			html.Div(
				html.Class("row"),
				html.Div(
					html.Class("col-md-6"),
					html.H5(
						html.Class("form-section-title"),
						gomponents.Text("Step 2: Get Authorization URL"),
					),
					html.P(
						gomponents.Text(
							"Click the button below to generate an authorization URL. This will open Trakt.tv in a new tab where you can authorize this application.",
						),
					),

					html.Button(
						html.Class("btn btn-info"),
						gomponents.Text("Get Trakt Authorization URL"),
						html.Type("button"),
						gomponents.If(!traktReady(), html.Disabled()),
						hx.Target("#authUrlResult"),
						hx.Swap("innerHTML"),
						hx.Post("/admin/traktauth"),
						hx.Headers(createHTMXHeaders(csrfToken)),
						hx.Vals("{\"action\": \"get_url\"}"),
					),
					html.Div(
						html.ID("authUrlResult"),
						html.Class("mt-3"),
						html.Style("min-height: 30px;"),
					),
				),

				html.Div(
					html.Class("col-md-6"),
					html.H5(
						html.Class("form-section-title"),
						gomponents.Text("Step 3: Enter Authorization Code"),
					),
					html.P(
						gomponents.Text(
							"Only when Trakt did not send you back to this page: paste the address your browser ended on, or just the code in it.",
						),
					),

					renderFormGroup("trakt", map[string]string{
						"AuthCode": "The code, or the whole address with code=... in it",
					}, map[string]string{
						"AuthCode": "Authorization Code",
					}, "AuthCode", "text", "", nil),

					html.Button(
						html.Class(ClassBtnSuccess),
						gomponents.Text("Store Trakt Token"),
						html.Type("button"),
						hx.Target("#tokenResult"),
						hx.Swap("innerHTML"),
						hx.Post("/admin/traktauth"),
						hx.Headers(createHTMXHeaders(csrfToken)),
						hx.Include("#traktAuthForm"),
						hx.Vals("{\"action\": \"store_token\"}"),
					),
					html.Div(
						html.ID("tokenResult"),
						html.Class("mt-3"),
						html.Style("min-height: 30px;"),
					),
				),
			),
		),

		// Token management section
		func() gomponents.Node {
			if hasToken {
				return html.Div(
					html.Class("mt-4"),
					html.H5(html.Class("form-section-title"), gomponents.Text("Token Management")),
					html.Div(
						html.Class("btn-group"),
						html.Button(
							html.Class("btn btn-warning"),
							gomponents.Text("Refresh Token"),
							html.Type("button"),
							hx.Target("#refreshResult"),
							hx.Swap("innerHTML"),
							hx.Post("/admin/traktauth"),
							hx.Headers(createHTMXHeaders(csrfToken)),
							hx.Vals("{\"action\": \"refresh_token\"}"),
						),
						html.Button(
							html.Class("btn btn-danger ml-2"),
							gomponents.Text("Revoke Token"),
							html.Type("button"),
							hx.Target("#revokeResult"),
							hx.Swap("innerHTML"),
							hx.Post("/admin/traktauth"),
							hx.Headers(createHTMXHeaders(csrfToken)),
							hx.Vals("{\"action\": \"revoke_token\"}"),
							hx.Confirm(
								"Revoke the Trakt authentication? This will disable Trakt API access.",
							),
						),
					),
					html.Div(
						html.ID("refreshResult"),
						html.Class("mt-3"),
					),
					html.Div(
						html.ID("revokeResult"),
						html.Class("mt-3"),
					),
				)
			}

			return gomponents.Text("")
		}(),

		// API Test section
		func() gomponents.Node {
			if status.ok {
				return html.Div(
					html.Class("mt-4"),
					html.H5(html.Class("form-section-title"), gomponents.Text("API Test")),
					html.P(
						gomponents.Text(
							"Test the Trakt API connection by fetching popular movies:",
						),
					),
					html.Button(
						html.Class(ClassBtnSecondary),
						gomponents.Text("Test Trakt API"),
						html.Type("button"),
						hx.Target("#apiTestResult"),
						hx.Swap("innerHTML"),
						hx.Post("/admin/traktauth"),
						hx.Headers(createHTMXHeaders(csrfToken)),
						hx.Vals("{\"action\": \"test_api\"}"),
					),
					html.Div(
						html.ID("apiTestResult"),
						html.Class("mt-3"),
						html.Style("min-height: 30px;"),
					),
				)
			}

			return gomponents.Text("")
		}(),
	)
}
