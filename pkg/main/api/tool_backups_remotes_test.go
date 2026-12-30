package api

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/cloudbackup"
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
		req := httptest.NewRequest(
			http.MethodPost,
			"/remotes/"+action,
			strings.NewReader(v.Encode()),
		)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w.Body.String()
	}

	panel := get("/remotes")
	wants := []string{
		`<optgroup label="Common">`,
		`value="s3"`,
		`value="webdav"`,
		"No remotes yet",
		file,
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(panel, want) {
			t.Errorf("panel lacks %q", want)
		}
	}

	dav := get("/fields?type=webdav")
	if !strings.Contains(dav, `name="opt_url"`) || !strings.Contains(dav, `type="password"`) ||
		strings.Contains(dav, "rclone authorize") {
		t.Errorf("webdav form: %s", dav)
	}

	if drive := get(
		"/fields?type=drive",
	); !strings.Contains(drive, `rclone authorize &#34;drive&#34;`) ||
		!strings.Contains(drive, `name="opt_token"`) {
		t.Error("drive form without the authorize hint and token field")
	}

	aws, minio := get("/fields?type=s3&opt_provider=AWS"), get("/fields?type=s3&opt_provider=Minio")
	if !strings.Contains(aws, `name="opt_provider"`) || aws == minio {
		t.Error("s3's settings don't follow the provider")
	}

	folder := t.TempDir()

	created := post(
		"create",
		url.Values{"name": {"pics"}, "type": {"alias"}, "opt_remote": {folder}},
	)
	if !strings.Contains(created, "Remote pics created") ||
		!strings.Contains(created, "pics:Backup") {
		t.Fatalf("create: %s", created)
	}

	if b, _ := os.ReadFile(file); !strings.Contains(string(b), "[pics]") {
		t.Errorf("config file: %s", b)
	}

	if out := post(
		"create",
		url.Values{"name": {"bad name"}, "type": {"alias"}, "opt_remote": {folder}},
	); !strings.Contains(
		out,
		"alert-danger",
	) {
		t.Error("bad name accepted")
	}

	if out := post(
		"test",
		url.Values{"name": {"pics"}},
	); !strings.Contains(
		out,
		"rclone reaches pics",
	) {
		t.Errorf("test: %s", out)
	}

	if out := post(
		"delete",
		url.Values{"name": {"pics"}},
	); !strings.Contains(out, "Remote pics deleted") ||
		!strings.Contains(out, "No remotes yet") {
		t.Errorf("delete: %s", out)
	}
}

// freePort is a TCP port nothing listens on.
func freePort(t *testing.T) int {
	t.Helper()

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	return l.Addr().(*net.TCPAddr).Port
}

// rcloneServes reports whether rclone can serve a protocol: Debian's
// rclone (CI) is built without the FTP server.
func rcloneServes(protocol string) bool {
	out, _ := exec.Command("rclone", "serve").CombinedOutput()
	for line := range strings.Lines(string(out)) {
		if f := strings.Fields(line); len(f) > 0 && f[0] == protocol {
			return true
		}
	}

	return false
}

// serveRclone starts "rclone serve <protocol>" of a folder with a login and
// waits until it answers.
func serveRclone(t *testing.T, protocol, folder string, port int) {
	t.Helper()

	addr := "127.0.0.1:" + strconv.Itoa(port)
	empty := filepath.Join(t.TempDir(), "rclone.conf")

	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	// --cache-dir: the SFTP host keys rclone makes go there, not to $HOME.
	cmd := exec.Command("rclone", "serve", protocol, folder, "--addr", addr,
		"--user", "tester", "--pass", "testpass", "--config", empty, "--cache-dir", t.TempDir())
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	for range 100 {
		if c, err := net.DialTimeout("tcp", addr, 100*time.Millisecond); err == nil {
			_ = c.Close()

			return
		}

		time.Sleep(100 * time.Millisecond)
	}

	t.Fatalf("rclone serve %s doesn't answer", protocol)
}

// TestBackupRemoteProtocols: FTP, SFTP and WebDAV servers (rclone serve) set
// up through the remotes form as a user would: each is created, its test
// passes, a backup target on it can write, a wrong password fails, and it
// is deleted. SMB has no rclone server; it was tried by hand with a Samba
// container.
func TestBackupRemoteProtocols(t *testing.T) {
	if _, err := exec.LookPath("rclone"); err != nil {
		t.Skip("no rclone")
	}

	if testing.Short() {
		t.Skip("starts servers")
	}

	gin.SetMode(gin.TestMode)
	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: mediaGroup("EN")}})

	config.GetSettingsGeneral().RcloneConfig = filepath.Join(t.TempDir(), "rclone.conf")

	t.Cleanup(func() { config.GetSettingsGeneral().RcloneConfig = "" })

	r := gin.New()
	r.Use(func(c *gin.Context) { asAdmin(c) })
	r.POST("/remotes/:action", HandleBackupRemoteAction)

	post := func(action string, v url.Values) string {
		req := httptest.NewRequest(
			http.MethodPost,
			"/remotes/"+action,
			strings.NewReader(v.Encode()),
		)
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		return w.Body.String()
	}

	servers := []struct{ protocol, typ string }{
		{"ftp", "ftp"},
		{"sftp", "sftp"},
		{"webdav", "webdav"},
	}
	for serverIndex := range servers {
		s := &servers[serverIndex]
		t.Run(s.typ, func(t *testing.T) {
			if !rcloneServes(s.protocol) {
				t.Skip("this rclone can't serve " + s.protocol)
			}

			folder, port := t.TempDir(), freePort(t)
			serveRclone(t, s.protocol, folder, port)

			form := func(name, pass string) url.Values {
				v := url.Values{
					"name":     {name},
					"type":     {s.typ},
					"opt_user": {"tester"},
					"opt_pass": {pass},
				}
				if s.typ == "webdav" {
					v.Set("opt_url", "http://127.0.0.1:"+strconv.Itoa(port))
					v.Set("opt_vendor", "rclone")
				} else {
					v.Set("opt_host", "127.0.0.1")
					v.Set("opt_port", strconv.Itoa(port))
				}

				return v
			}

			good, bad := "t"+s.typ, "bad"+s.typ
			if out := post(
				"create",
				form(good, "testpass"),
			); !strings.Contains(
				out,
				"Remote "+good+" created",
			) {
				t.Fatalf("create: %s", out)
			}

			if out := post(
				"test",
				url.Values{"name": {good}},
			); !strings.Contains(
				out,
				"rclone reaches "+good,
			) {
				t.Errorf("test: %s", out)
			}

			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()

			if err := cloudbackup.Test(ctx, good+":media/backup"); err != nil {
				t.Errorf("target test: %v", err)
			} else if fi, err := os.Stat(filepath.Join(folder, "media", "backup")); err != nil || !fi.IsDir() {
				t.Errorf("target folder not made on the server: %v", err)
			}

			post("create", form(bad, "wrongpass"))

			if out := post(
				"test",
				url.Values{"name": {bad}},
			); !strings.Contains(
				out,
				"alert-danger",
			) {
				t.Errorf("wrong password passes: %s", out)
			}

			names := []string{good, bad}
			for nameIndex := range names {
				name := names[nameIndex]
				if out := post(
					"delete",
					url.Values{"name": {name}},
				); !strings.Contains(
					out,
					"Remote "+name+" deleted",
				) {
					t.Errorf("delete %s: %s", name, out)
				}
			}
		})
	}
}
