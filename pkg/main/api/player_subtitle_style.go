package api

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	stdhtml "html"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"maragu.dev/gomponents"
	"maragu.dev/gomponents/html"
)

// The account's subtitle look (My Account): colour, size and position of
// text subtitles, and whether they are burned into the picture ("always")
// or shown by the player ("auto": only picture subtitles are burned in).
// The player styles its cues with them; a burned-in subtitle gets them as
// an ASS style.

const (
	settingSubColor = "sub_color"
	settingSubSize  = "sub_size"
	settingSubPos   = "sub_pos"
	settingSubBurn  = "sub_burn"
)

// subColors are the colours offered, with their CSS value (the first is
// the default).
var subColors = [][3]string{
	{"white", t("White"), "#ffffff"},
	{"yellow", t("Yellow"), "#ffe14d"},
	{"green", t("Green"), "#5cff7a"},
	{"cyan", t("Cyan"), "#5ce1ff"},
	{"red", t("Red"), "#ff6b6b"},
}

// subSizes are the sizes offered, with their factor of the normal size.
var subSizes = []struct {
	Key, Label string
	Factor     float64
}{
	{"tiny", t("Tiny"), 0.6},
	{"small", t("Small"), 0.8},
	{"normal", t("Normal"), 1},
	{"large", t("Large"), 1.3},
	{"huge", t("Huge"), 1.7},
}

// subPositions are the positions offered.
var subPositions = [][2]string{
	{"bottom", t("Bottom")}, {"raised", t("Raised (above the controls)")}, {"top", t("Top")},
}

// subBurns are the burn-in choices.
var subBurns = [][2]string{
	{"auto", t("Automatic: only picture subtitles")}, {"always", t("Always: text subtitles too")},
}

func subSettingAllowed(key, value string) bool {
	if value == "" {
		return true
	}

	switch key {
	case settingSubColor:
		for cIndex := range subColors {
			c := &subColors[cIndex]

			if c[0] == value {
				return true
			}
		}

	case settingSubSize:
		items := subSizes
		for itemIndex := range items {
			s := items[itemIndex]
			if s.Key == value {
				return true
			}
		}

	case settingSubPos:
		for pIndex := range subPositions {
			p := &subPositions[pIndex]

			if p[0] == value {
				return true
			}
		}

	case settingSubBurn:
		for bIndex := range subBurns {
			b := &subBurns[bIndex]

			if b[0] == value {
				return true
			}
		}
	}

	return false
}

// subStyle is an account's subtitle look.
type subStyle struct {
	Color  string  // CSS #rrggbb
	Factor float64 // size, 1 = normal
	Pos    string  // bottom, raised, top
}

func subStyleOf(user string) subStyle {
	st := subStyle{Color: subColors[0][2], Factor: 1, Pos: "bottom"}

	c := database.GetUserSetting(new(user), new(string(settingSubColor)))
	for xIndex := range subColors {
		x := &subColors[xIndex]

		if x[0] == c {
			st.Color = x[2]
		}
	}

	z := database.GetUserSetting(new(user), new(string(settingSubSize)))
	items := subSizes

	for itemIndex := range items {
		x := items[itemIndex]
		if x.Key == z {
			st.Factor = x.Factor
		}
	}

	if p := database.GetUserSetting(
		new(user),
		new(string(settingSubPos)),
	); p == "raised" ||
		p == "top" {
		st.Pos = p
	}

	return st
}

var burnSubRe = regexp.MustCompile(`^[sx]\d{1,3}$`)

// assColour is a CSS #rrggbb colour as ASS &H00BBGGRR.
func assColour(css string) string {
	css = strings.TrimPrefix(css, "#")
	if len(css) != 6 {
		return "&H00FFFFFF"
	}

	return logger.JoinStrings(
		"&H00",
		strings.ToUpper(logger.JoinStrings(css[4:6], css[2:4], css[0:2])),
	)
}

func assTime(sec float64) string {
	if sec < 0 {
		sec = 0
	}

	cs := int(sec*100 + 0.5)

	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, cs/6000%60, cs/100%60, cs%100)
}

var (
	cueStyleTagRe = regexp.MustCompile(`(?i)</?(i|b|u)>`)
	cueOtherTagRe = regexp.MustCompile(`<[^>]*>`)
)

// assText is a cue's text (HTML-ish, as the player gets it) as ASS.
func assText(s string) string {
	// Braces would be ASS override codes: the text's own become brackets.
	s = strings.NewReplacer("{", "(", "}", ")").Replace(s)
	s = cueStyleTagRe.ReplaceAllStringFunc(s, func(tag string) string {
		on := "1"
		if strings.HasPrefix(tag, "</") {
			on = "0"
		}

		return logger.JoinStrings(`{\`, strings.ToLower(strings.Trim(tag, "</>")), on, `}`)
	})
	s = stdhtml.UnescapeString(cueOtherTagRe.ReplaceAllString(s, ""))

	return strings.NewReplacer("\r", "", "\n", `\N`).Replace(s)
}

// burnSubFile writes the subtitle of sel as an ASS file in the account's
// style, its times shifted to a stream starting at start, and returns it.
func burnSubFile(path string, sel playSel, start float64) (string, error) {
	cues, status, msg := subCuesOf(context.Background(), path, sel.BurnSub)
	if status != 200 {
		return "", errors.New(msg)
	}

	st := sel.SubStyle
	if st.Color == "" {
		st = subStyle{Color: subColors[0][2], Factor: 1, Pos: "bottom"}
	}

	// PlayResY 288 is libass' reference height: 16 is the normal size there.
	align, margin := 2, 16
	switch st.Pos {
	case "raised":
		margin = 48
	case "top":
		align = 8
	}

	var b strings.Builder

	b.WriteString(
		"[Script Info]\nScriptType: v4.00+\nPlayResX: 384\nPlayResY: 288\nScaledBorderAndShadow: yes\n\n",
	)
	b.WriteString(
		"[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, OutlineColour, BackColour, Bold, BorderStyle, " +
			"Outline, Shadow, Alignment, MarginL, MarginR, MarginV\n",
	)
	fmt.Fprintf(
		&b,
		"Style: Default,Sans,%.1f,%s,&H00000000,&H80000000,0,1,1.5,0.8,%d,20,20,%d\n\n",
		16*st.Factor,
		assColour(st.Color),
		align,
		margin,
	)
	b.WriteString("[Events]\nFormat: Layer, Start, End, Style, Text\n")

	for cueIndex := range cues {
		c := cues[cueIndex]
		if c.End-start <= 0 {
			continue
		}

		fmt.Fprintf(
			&b,
			"Dialogue: 0,%s,%s,Default,%s\n",
			assTime(c.Start-start),
			assTime(c.End-start),
			assText(c.Text),
		)
	}

	sum := sha1.Sum(fmt.Appendf(nil, "%s|%s|%.3f|%+v", path, sel.BurnSub, start, st))
	out := filepath.Join(
		subCacheDir(),
		logger.JoinStrings("burn-", hex.EncodeToString(sum[:10]), ".ass"),
	)

	if err := os.MkdirAll(subCacheDir(), 0o755); err != nil {
		return "", err
	}

	return out, os.WriteFile(out, []byte(b.String()), 0o644)
}

// ffFilterPath escapes a file path as a filter option in a filter graph.
func ffFilterPath(p string) string {
	// Option level, then graph level.
	p = strings.NewReplacer(`\`, `\\`, `:`, `\:`, `'`, `\'`).Replace(p)
	return strings.NewReplacer(`\`, `\\`, `'`, `\'`, `[`, `\[`, `]`, `\]`, `,`, `\,`, `;`, `\;`).
		Replace(p)
}

// renderSubStyleSettings are My Account's subtitle look settings; setting
// reads the account's value, save is the selects' onchange.
func renderSubStyleSettings(setting func(string) string, save string) gomponents.Node {
	sel := func(key, label string, opts [][2]string) gomponents.Node {
		cur := setting(key)
		nodes := make([]gomponents.Node, 0, len(opts))

		for optionIndex := range opts {
			o := &opts[optionIndex]

			nodes = append(
				nodes,
				html.Option(
					html.Value(o[0]),
					gomponents.If(cur == o[0] || cur == "" && optionIndex == 0, html.Selected()),
					gomponents.Text(o[1]),
				),
			)
		}

		return html.Div(
			html.Class("col-sm-6 mb-3"),
			html.Label(
				html.Class("form-label"),
				html.For(logger.JoinStrings("acc_", key)),
				gomponents.Text(label),
			),
			html.Select(
				html.Class("form-select"),
				html.ID(logger.JoinStrings("acc_", key)),
				html.Name(key),
				gomponents.Attr("onchange", save),
				gomponents.Group(nodes),
			),
		)
	}

	colors := make([][2]string, 0, len(subColors))
	for cIndex := range subColors {
		c := &subColors[cIndex]

		colors = append(colors, [2]string{c[0], c[1]})
	}

	// "normal" first: the default when nothing is set.
	sizes := [][2]string{{"normal", t("Normal")}}
	items := subSizes

	for itemIndex := range items {
		s := items[itemIndex]
		if s.Key != "normal" {
			sizes = append(sizes, [2]string{s.Key, s.Label})
		}
	}

	return html.Div(html.Class("row"),
		sel(settingSubColor, t("Subtitle colour"), colors),
		sel(settingSubSize, t("Subtitle size"), sizes),
		sel(settingSubPos, t("Subtitle position"), subPositions),
		sel(settingSubBurn, t("Burn in subtitles"), subBurns),
		html.Div(html.Class("form-text mt-0 mb-3"), gomponents.Text(
			t(
				"Burned in, the subtitles are part of the picture (also on a Chromecast or Apple TV), but the video is converted for it.",
			),
		)))
}
