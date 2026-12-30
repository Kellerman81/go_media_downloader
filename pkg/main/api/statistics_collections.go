package api

import (
	"strconv"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/games"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The Statistics page's Photos & Games tab: per picture group and per game
// group what is in it (/admin/statistics/collections). Plays of games are
// under Playback with the other media groups.

// collectionsConfigured reports whether there are picture or game groups.
func collectionsConfigured() bool {
	return len(config.GetSettingsPictureAll()) > 0 || len(config.GetSettingsGameAll()) > 0
}

func webStatisticsCollections(ctx *gin.Context) {
	renderStatHTML(ctx, html.Div(
		renderPictureStats(database.PictureGroupStats()),
		renderGameStats(database.GameGroupStats()),
	))
}

// statFigure is one number with its label, as on the Overview cards.
func statFigure(label, value string) gomponents.Node {
	return html.Div(
		html.Class("col-6 col-md-4 col-xl-3 mb-3"),
		html.Div(html.Class("text-muted small"), gomponents.Text(label)),
		html.Div(html.Class("fs-5 fw-semibold"), gomponents.Text(value)),
	)
}

func renderPictureStats(groups []database.PictureGroupStat) gomponents.Node {
	if len(groups) == 0 {
		return nil
	}

	body := make([]gomponents.Node, 0, len(groups))

	for groupIndex := range groups {
		g := groups[groupIndex]
		dates := "–"

		if g.Oldest != "" {
			dates = logger.JoinStrings(g.Oldest, " – ", g.Newest)
		}

		top := func(column, title string) gomponents.Node {
			vals := database.PictureTopValues(&g.Group, column, new(5))
			if len(vals) == 0 {
				return nil
			}

			rows := make([]gomponents.Node, 0, len(vals))
			for valIndex := range vals {
				v := vals[valIndex]

				rows = append(rows, html.Tr(
					html.Td(gomponents.Text(v.Value)),
					html.Td(html.Class("text-end"), gomponents.Text(strconv.Itoa(v.Count))),
					html.Td(html.Style("width: 40%"), shareBar(v.Count, g.Pictures, "bg-info")),
				))
			}

			return html.Div(html.Class("col-lg-6"),
				html.H6(html.Class("text-muted"), gomponents.Text(title)),
				statTable([]gomponents.Node{
					html.Th(gomponents.Text(title)),
					html.Th(html.Class("text-end"), gomponents.Text("Pictures")),
					html.Th(gomponents.Text("Share")),
				}, rows),
			)
		}

		body = append(
			body,
			html.H6(
				html.Class("fw-semibold mt-2"),
				gomponents.Text(logger.JoinStrings("picture_", g.Group)),
			),
			html.Div(
				html.Class("row"),
				statFigure("Pictures", strconv.Itoa(g.Pictures)),
				statFigure("Size", formatFileSize(g.Bytes)),
				statFigure("Albums", strconv.Itoa(g.Albums)),
				statFigure("Taken", dates),
				statFigure("With a place", strconv.Itoa(g.WithPlace)),
				statFigure("Favorites", strconv.Itoa(g.Favorites)),
				statFigure("Tagged", strconv.Itoa(g.Tagged)),
				statFigure("Persons", strconv.Itoa(g.Persons)),
				statFigure(
					"AI analyzed",
					logger.JoinStrings(strconv.Itoa(g.Analyzed), " / ", strconv.Itoa(g.Pictures)),
				),
			),
			html.Div(html.Class("row"), top("camera", "Cameras"), top("place", "Places")),
		)
	}

	return statSection("bg-info text-white", "fa-solid fa-images", "Photos", body...)
}

func renderGameStats(groups []database.GameGroupStat) gomponents.Node {
	if len(groups) == 0 {
		return nil
	}

	body := make([]gomponents.Node, 0, len(groups))

	for groupIndex := range groups {
		g := groups[groupIndex]
		systems := database.GameSystemStats(&g.Group)
		rows := make([]gomponents.Node, 0, len(systems))
		playable := 0

		for systemIndex := range systems {
			s := systems[systemIndex]
			sys := games.SystemByID(s.System)

			mark := html.Span(html.Class("text-muted"), gomponents.Text("download"))
			if sys.Playable() {
				playable += s.Games

				mark = html.Span(html.Class("text-success"), gomponents.Text("browser"))
			}

			rows = append(rows, html.Tr(
				html.Td(gomponents.Text(sys.Title)),
				html.Td(html.Class("text-end"), gomponents.Text(strconv.Itoa(s.Games))),
				html.Td(html.Class("text-end"), gomponents.Text(formatFileSize(s.Bytes))),
				html.Td(mark),
				html.Td(html.Style("width: 30%"), shareBar(s.Games, g.Games, "bg-primary")),
			))
		}

		body = append(
			body,
			html.H6(
				html.Class("fw-semibold mt-2"),
				gomponents.Text(logger.JoinStrings("game_", g.Group)),
			),
			html.Div(html.Class("row"),
				statFigure("Games", strconv.Itoa(g.Games)),
				statFigure("Size", formatFileSize(g.Bytes)),
				statFigure("Systems", strconv.Itoa(g.Systems)),
				statFigure("Of systems played in the browser", strconv.Itoa(playable)),
				statFigure("With a cover", strconv.Itoa(g.Covers)),
				statFigure("Favorites", strconv.Itoa(g.Favorites)),
				statFigure("Wanted", strconv.Itoa(g.Wanted)),
			),
			statTable([]gomponents.Node{
				html.Th(gomponents.Text("System")),
				html.Th(html.Class("text-end"), gomponents.Text("Games")),
				html.Th(html.Class("text-end"), gomponents.Text("Size")),
				html.Th(gomponents.Text("Played")),
				html.Th(gomponents.Text("Share")),
			}, rows),
		)
	}

	return statSection("bg-primary text-white", "fa-solid fa-gamepad", "Games", body...)
}
