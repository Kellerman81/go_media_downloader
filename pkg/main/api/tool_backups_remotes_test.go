package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/gin-gonic/gin"
)

// TestBackupRemotes: the panel lists rclone's types and the remotes; the
// form of a type has its settings (passwords as password fields, S3's
// settings per provider, the authorize hint for browser logins); a remote
// is created from the form's settings, tested and deleted.
func TestBackupRemotes(t *testing.T) {
	if _, err := exec.LookPath("rclone"); err != nil {
		t.Skip("no rclone")
	}

	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	file := filepath.Join(t.TempDir(), "rclone.conf")
	config.GetSettingsGeneral().RcloneConfig = file

	t.Cleanup(func() { config.GetSettingsGeneral().RcloneConfig = "" })

	r := gin.New()
	r.Use(func(c *gin.Context) { asAdmin(c) })
	r.GET("/remotes", HandleBackupRemotes)
	r.GET("/fields", HandleBackupRemoteFields)
	r.POST("/remotes/:action", HandleBackupRemoteAction)

	get := func(path string) string {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))

		return w.Body.String()
	}

	post := func(action string, v url.Values) string {
		req := httptest.NewRequest(http.MethodPost, "/remotes/"+action, strings.NewReader(v.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w.Body.String()
	}

	panel := get("/remotes")
	for _, want := range []string{`<optgroup label="Common">`, `value="s3"`, `value="webdav"`, "No remotes yet", file} {
		if !strings.Contains(panel, want) {
			t.Errorf("panel lacks %q", want)
		}
	}

	dav := get("/fields?type=webdav")
	if !strings.Contains(dav, `name="opt_url"`) || !strings.Contains(dav, `type="password"`) || strings.Contains(dav, "rclone authorize") {
		t.Errorf("webdav form: %s", dav)
	}

	if drive := get("/fields?type=drive"); !strings.Contains(drive, `rclone authorize &#34;drive&#34;`) || !strings.Contains(drive, `name="opt_token"`) {
		t.Error("drive form without the authorize hint and token field")
	}

	aws, minio := get("/fields?type=s3&opt_provider=AWS"), get("/fields?type=s3&opt_provider=Minio")
	if !strings.Contains(aws, `name="opt_provider"`) || aws == minio {
		t.Error("s3's settings don't follow the provider")
	}

	folder := t.TempDir()

	created := post("create", url.Values{"name": {"pics"}, "type": {"alias"}, "opt_remote": {folder}})
	if !strings.Contains(created, "Remote pics created") || !strings.Contains(created, "pics:Backup") {
		t.Fatalf("create: %s", created)
	}

	if b, _ := os.ReadFile(file); !strings.Contains(string(b), "[pics]") {
		t.Errorf("config file: %s", b)
	}

	if out := post("create", url.Values{"name": {"bad name"}, "type": {"alias"}, "opt_remote": {folder}}); !strings.Contains(out, "alert-danger") {
		t.Error("bad name accepted")
	}

	if out := post("test", url.Values{"name": {"pics"}}); !strings.Contains(out, "rclone reaches pics") {
		t.Errorf("test: %s", out)
	}

	if out := post("delete", url.Values{"name": {"pics"}}); !strings.Contains(out, "Remote pics deleted") || !strings.Contains(out, "No remotes yet") {
		t.Errorf("delete: %s", out)
	}
}
