package api

import (
	"context"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestConfigCheck: the check finds a group without a library folder, a
// missing reference, a quality without indexer, no indexers and clients,
// and accepts a good folder.
func TestConfigCheck(t *testing.T) {
	good := t.TempDir()

	movies := mediaGroup("EN")
	ok := mediaGroup("OK")
	ok[0].Data = []config.MediaDataConfig{{TemplatePath: "good"}}
	ok[0].Lists[0].Enabled = false
	broken := mediaGroup("BR")
	broken[0].TemplateQuality = "missing"

	useTestConfig(t, config.MainConfig{
		Paths: []config.PathsConfig{{Name: "good", Path: good}},
		Media: config.MediaConfig{Movies: append(append(movies, ok...), broken...)},
	})

	findings := runConfigCheck(context.Background(), false)

	has := func(level, area, subject, msg string) bool {
		for _, f := range findings {
			if f.Level == level && f.Area == area && strings.Contains(f.Subject, subject) &&
				strings.Contains(f.Message, msg) {
				return true
			}
		}

		return false
	}

	for _, want := range []struct{ level, area, subject, msg string }{
		{checkError, "Paths", "movie_EN library (alpha)", "No folder set"},
		{checkOK, "Paths", "movie_OK library (good)", good},
		{checkError, "Configuration", "config.toml", "missing"},
		{checkWarning, "Media groups", "movie_OK", "No enabled list"},
		{checkWarning, "Media groups", "movie_EN (quality HD)", "no enabled indexer"},
		{checkError, "Indexers", "Indexers", "No enabled indexer"},
		{checkError, "Download clients", "Download clients", "No enabled download client"},
		{checkWarning, "Services", "TMDb", "No API key"},
	} {
		if !has(want.level, want.area, want.subject, want.msg) {
			t.Errorf("missing %+v in %+v", want, findings)
		}
	}

	if html := renderComponentToString(
		renderConfigCheck(findings),
	); !strings.Contains(
		html,
		"alert-danger",
	) ||
		!strings.Contains(html, `href="/api/admin/config/paths"`) {
		t.Errorf("result: %s", html)
	}
}

// TestConfigCheckProtocols: a torrent indexer routed to a Usenet client and
// a preferred protocol no indexer finds are reported.
func TestConfigCheckProtocols(t *testing.T) {
	movies := mediaGroup("EN")
	movies[0].TemplateQuality = "Mixed"
	movies[0].Lists[0].TemplateQuality = "Mixed"

	useTestConfig(t, config.MainConfig{
		Indexers: []config.IndexersConfig{
			{
				Name:    "tracker",
				URL:     "http://jackett/api/v2.0/indexers/x/results/torznab",
				Enabled: true,
			},
			{Name: "prowlarr", URL: "http://prowlarr/1/api", Protocol: "torrent", Enabled: true},
		},
		Downloader: []config.DownloaderConfig{
			{Name: "sab", DlType: "sabnzbd"},
			{Name: "qbit", DlType: "qbittorrent"},
		},
		Quality: []config.QualityConfig{
			{Name: "Mixed", PreferProtocol: "usenet", Indexer: []config.QualityIndexerConfig{
				{
					TemplateIndexer:    "tracker",
					TemplateDownloader: "sab",
					TemplateRegex:      "",
					TemplatePathNzb:    "alpha",
				},
				{TemplateIndexer: "prowlarr", TemplateDownloader: "qbit", TemplatePathNzb: "alpha"},
			}},
		},
		Media: config.MediaConfig{Movies: movies},
	})

	var msgs []string

	for _, f := range checkMediaGroups() {
		msgs = append(msgs, f.Level+": "+f.Message)
	}

	all := strings.Join(msgs, "\n")
	if !strings.Contains(all, "error: Indexer tracker finds torrents but goes to sab (sabnzbd)") ||
		strings.Contains(all, "Indexer prowlarr finds") ||
		!strings.Contains(all, "warning: prefer_protocol is usenet but no enabled indexer") {
		t.Errorf("findings:\n%s", all)
	}
}

// TestConfigCheckDisabledClient: a disabled download client is neither
// tested nor counted as a client.
func TestConfigCheckDisabledClient(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		Downloader: []config.DownloaderConfig{
			{Name: "endeluge", DlType: "deluge", Hostname: "127.0.0.1", Port: 1},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
	})

	var subjects []string

	for _, f := range checkClients(context.Background(), true) {
		subjects = append(subjects, f.Subject+": "+f.Message)
	}

	all := strings.Join(subjects, "\n")
	if strings.Contains(all, "endeluge") || !strings.Contains(all, "No enabled download client") {
		t.Errorf("findings:\n%s", all)
	}
}
