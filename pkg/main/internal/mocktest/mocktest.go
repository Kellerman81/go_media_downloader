// Package mocktest runs tests against the repository's external-service mock.
package mocktest

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/apiexternal_v2/base"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
)

// Run starts a private mock server for the test, or uses GMD_MOCK_SERVER
// when it points to an existing test instance. Call it before changing the
// test's working directory, so it can locate the sibling Go module.
func Run(t *testing.T, test func(string)) {
	t.Helper()

	if os.Getenv(base.MockServerEnv) == "" {
		runWithMockServer(t)

		return
	}

	mockURL := base.MockServer()
	if mockURL == "" {
		t.Fatalf("%s is set but is not a valid HTTP URL", base.MockServerEnv)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)

	defer cancel()

	var requests []json.RawMessage

	GetJSON(t, ctx, mockURL, "/_mock/requests", &requests)

	test(mockURL)
}

// The HTTP transport reads its mock setting during package initialization.
// Launch the test binary again so these tests exercise that same behavior.
func runWithMockServer(t *testing.T) {
	t.Helper()

	mockDir := sourceDir(t)

	tmp := t.TempDir()
	binary := filepath.Join(tmp, "mockserver")

	if runtime.GOOS == "windows" {
		binary = logger.JoinStrings(binary, ".exe")
	}

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)

	defer cancel()

	build := exec.CommandContext(
		ctx,
		"go",
		"build",
		"-p",
		"1",
		"-buildvcs=false",
		"-o",
		binary,
		".",
	)

	build.Dir = mockDir

	build.Env = append(os.Environ(), "GOWORK=off")

	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build mockserver: %v\n%s", err, out)
	}

	readyFile := filepath.Join(tmp, "addr")

	serverLog, err := os.Create(filepath.Join(tmp, "mockserver.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer serverLog.Close()

	server := exec.CommandContext(
		ctx,
		binary,
		"-addr",
		"127.0.0.1:0",
		"-addr-file",
		readyFile,
		"-smtp",
		"",
	)

	server.Stderr = serverLog

	if err := server.Start(); err != nil {
		t.Fatalf("start mockserver: %v", err)
	}

	done := make(chan error, 1)

	go func() { done <- server.Wait(); close(done) }()

	defer func() {
		_ = server.Process.Kill()

		<-done
	}()

	mockURL := waitForMockServer(t, readyFile, serverLog.Name(), done)
	run := testFilter(t.Name())
	//nolint:gosec // reruns the test binary itself
	test := exec.CommandContext(
		ctx,
		os.Args[0],
		"-test.run",
		run,
		"-test.v",
		"-test.parallel=1",
	)

	test.Env = append(os.Environ(), logger.JoinStrings(base.MockServerEnv+"=", mockURL))

	out, err := test.CombinedOutput()
	if err != nil {
		logContents, _ := os.ReadFile(serverLog.Name())
		t.Fatalf("mock provider tests: %v\n%s\nmockserver log:\n%s", err, out, logContents)
	}

	t.Logf("%s", out)
}

func sourceDir(t *testing.T) string {
	t.Helper()

	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	for {
		mock := filepath.Join(dir, "pkg", "mockserver")
		if _, err := os.Stat(filepath.Join(mock, "go.mod")); err == nil {
			return mock
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			t.Skipf(
				"mockserver source is unavailable; set %s to use an existing instance",
				base.MockServerEnv,
			)

			return ""
		}

		dir = parent
	}
}

func testFilter(name string) string {
	parts := strings.Split(name, "/")
	for partIndex := range parts {
		parts[partIndex] = logger.JoinStrings("^", regexp.QuoteMeta(parts[partIndex]), "$")
	}

	run := logger.JoinStringsSep(parts, "/")
	// Preserve filters below an explicitly selected top-level test.
	if head, rest, ok := strings.Cut(flag.Lookup("test.run").Value.String(), "/"); ok &&
		len(parts) == 1 && (head == name || head == run) {
		run = logger.JoinStrings(run, "/", rest)
	}

	return run
}

func waitForMockServer(t *testing.T, readyFile, logFile string, done <-chan error) string {
	t.Helper()

	timeout := time.NewTimer(5 * time.Second)

	defer timeout.Stop()

	tick := time.NewTicker(20 * time.Millisecond)

	defer tick.Stop()

	for {
		data, err := os.ReadFile(readyFile)
		if addr, complete := strings.CutSuffix(string(data), "\n"); complete && addr != "" {
			return addr
		}

		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}

		select {
		case err := <-done:
			logContents, _ := os.ReadFile(logFile)
			t.Fatalf("mockserver exited before startup: %v\n%s", err, logContents)

		case <-timeout.C:
			logContents, _ := os.ReadFile(logFile)
			t.Fatalf("mockserver did not start in time\n%s", logContents)

		case <-tick.C:
		}
	}
}

// GetJSON reads a provider response or mock dashboard endpoint into target.
func GetJSON(t *testing.T, ctx context.Context, baseURL, path string, target any) {
	t.Helper()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		logger.JoinStrings(strings.TrimRight(baseURL, "/"), path),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("mockserver %s: %v", path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mockserver %s: HTTP %d", path, resp.StatusCode)
	}

	if err := json.NewDecoder(resp.Body).Decode(target); err != nil {
		t.Fatalf("decode mockserver %s: %v", path, err)
	}
}
