package cloudbackup

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
)

// TestConfigFile: rclone_config when set; else config/rclone.conf when it
// exists or rclone has no default file; else rclone's default.
func TestConfigFile(t *testing.T) {
	useBackupConfig(t, t.TempDir(), config.BackupTargetConfig{Name: "t"})

	own := filepath.Join(filepath.Dir(config.Configfile), "rclone.conf")
	exe := Executable()

	t.Cleanup(func() { rcloneDefaults.Delete(exe) })

	rcloneDefaults.Store(exe, false)

	if got := ConfigFile(); got != own {
		t.Errorf("no files: %q, want %q", got, own)
	}

	rcloneDefaults.Store(exe, true)

	if got := ConfigFile(); got != "" {
		t.Errorf("rclone's default exists: %q", got)
	}

	writeFile(t, own, "")

	if got := ConfigFile(); got != own {
		t.Errorf("own file exists: %q", got)
	}

	config.GetSettingsGeneral().RcloneConfig = " /x/rclone.conf "

	if got := ConfigFile(); got != "/x/rclone.conf" {
		t.Errorf("rclone_config: %q", got)
	}
}

// TestRemotes: the storage types come from rclone with their settings; a
// remote is created (password obscured, a value starting with "-" kept as
// a value, settings the type doesn't have left out), listed, tested and
// deleted; bad names are refused; a browser login without token is
// refused and leaves nothing behind.
func TestRemotes(t *testing.T) {
	if _, err := exec.LookPath("rclone"); err != nil {
		t.Skip("no rclone")
	}

	useBackupConfig(t, t.TempDir(), config.BackupTargetConfig{Name: "t"})

	file := filepath.Join(t.TempDir(), "rclone.conf")
	config.GetSettingsGeneral().RcloneConfig = file

	ctx := context.Background()

	webdav, err := FindProvider(ctx, "webdav")
	if err != nil || webdav.Option("url") == nil || webdav.Option("pass") == nil ||
		!webdav.Option("pass").IsPassword ||
		webdav.OAuth() {
		t.Fatalf("webdav: %v %+v", err, webdav)
	}

	if drive, err := FindProvider(ctx, "drive"); err != nil || !drive.OAuth() {
		t.Errorf("drive is a browser login: %v", err)
	}

	if s3, err := FindProvider(ctx, "s3"); err == nil {
		if o := s3.Option("region"); o == nil {
			t.Error("s3 has no region")
		}
	}

	folder := t.TempDir()
	if err := CreateRemote(
		ctx,
		"pics",
		"alias",
		map[string]string{"remote": folder, "nonsense": "x"},
	); err != nil {
		t.Fatal(err)
	}

	if err := CreateRemote(ctx, "dav", "webdav", map[string]string{
		"url":    "https://dav.example.org/remote.php/webdav",
		"user":   "-anna",
		"pass":   "secret-pw",
		"vendor": "nextcloud",
	}); err != nil {
		t.Fatal(err)
	}

	b, _ := os.ReadFile(file)
	conf := string(b)

	if strings.Contains(conf, "secret-pw") || !strings.Contains(conf, "user = -anna") ||
		strings.Contains(conf, "nonsense") {
		t.Errorf("config file:\n%s", conf)
	}

	list, err := Remotes(ctx)
	if err != nil || len(list) != 2 || list[0] != (Remote{"dav", "webdav"}) ||
		list[1] != (Remote{"pics", "alias"}) {
		t.Fatalf("remotes: %v %+v", err, list)
	}

	if err := TestRemote(ctx, "pics"); err != nil {
		t.Errorf("test pics: %v", err)
	}

	names := []string{"", "a b", "-x", "a:b", "x;rm"}
	for nameIndex := range names {
		name := names[nameIndex]
		if err := CreateRemote(
			ctx,
			name,
			"alias",
			map[string]string{"remote": folder},
		); err == nil {
			t.Errorf("name %q created", name)
		}
	}

	if err := CreateRemote(ctx, "bad", "nosuchtype", nil); err == nil {
		t.Error("unknown type created")
	}

	if err := CreateRemote(ctx, "gd", "drive", map[string]string{"scope": "drive"}); err == nil {
		t.Error("drive without a token created")
	}

	// With a token (rclone authorize), rclone's questions (shared client_id,
	// refresh, Shared Drive) are answered and the remote stays.
	token := `{"access_token":"fake","token_type":"Bearer","refresh_token":"fake-refresh","expiry":"2026-12-12T10:03:18+01:00"}`
	if err := CreateRemote(
		ctx,
		"gd",
		"drive",
		map[string]string{"scope": "drive", "token": token},
	); err != nil {
		t.Errorf("drive with a token: %v", err)
	}

	if data, _ := os.ReadFile(ConfigFile()); !strings.Contains(string(data), "fake-refresh") {
		t.Errorf("token not saved: %s", data)
	}

	if err := DeleteRemote(ctx, "gd"); err != nil {
		t.Error(err)
	}

	if err := DeleteRemote(ctx, "dav"); err != nil {
		t.Fatal(err)
	}

	if list, _ := Remotes(ctx); len(list) != 1 || list[0].Name != "pics" {
		t.Errorf("after delete: %+v", list)
	}
}

func TestProviderMatches(t *testing.T) {
	items := []struct {
		list, provider string
		want           bool
	}{
		{"", "AWS", true},
		{"AWS,Minio", "Minio", true},
		{"AWS,Minio", "Wasabi", false},
		{"!AWS,Minio", "Wasabi", true},
		{"!AWS,Minio", "AWS", false},
	}
	for itemIndex := range items {
		c := items[itemIndex]
		if got := ProviderMatches(c.list, c.provider); got != c.want {
			t.Errorf("%q %q: %v", c.list, c.provider, got)
		}
	}
}
