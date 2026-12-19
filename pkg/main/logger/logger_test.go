package logger

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/internal/testclean"
	"github.com/rs/zerolog"
)

// TestMain removes the logs and cache folders the tests create here.
func TestMain(m *testing.M) { testclean.Main(m) }

func TestInitLogger_CustomTimeZone(t *testing.T) {
	config := Config{
		TimeZone: "America/New_York",
		LogLevel: "info",
	}
	InitLogger(config)

	location, _ := time.LoadLocation("America/New_York")
	if timeZone.String() != location.String() {
		t.Errorf("Expected timezone to be %s, got %s", location, &timeZone)
	}
}

func TestLogDynamicany_NilValues(t *testing.T) {
	var buf bytes.Buffer
	log = zerolog.New(&buf)

	Logtype("info", 1).Any("field1", nil).Any("field2", nil).Msg("test message")

	if buf.Len() == 0 {
		t.Error("Expected log output, got nothing")
	}
}

func TestLogDynamicany_MixedTypes(t *testing.T) {
	var buf bytes.Buffer
	log = zerolog.New(&buf)

	Logtype(
		"info",
		1,
	).Str("string", "value").
		Int("int", 42).
		Bool("bool", true).
		Float64("float", 3.14).
		Err(errors.New("test error")).
		Msg("test message")

	if buf.Len() == 0 {
		t.Error("Expected log output, got nothing")
	}
}

func TestLogDynamicany_InvalidLevel(t *testing.T) {
	var buf bytes.Buffer
	log = zerolog.New(&buf)

	Logtype("invalid_level", 1).Str("field", "value").Msg("test message")

	if buf.Len() == 0 {
		t.Error("Expected fallback to info level and log output, got nothing")
	}
}

func TestInitLogger_LogToFileOnly(t *testing.T) {
	config := Config{
		LogToFileOnly: true,
		LogLevel:      "info",
	}
	InitLogger(config)

	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	Logtype("info", 1).Msg("test message")

	w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	io.Copy(&buf, r)

	if buf.Len() > 0 {
		t.Error("Expected no output to stdout when LogToFileOnly is true")
	}
}

func TestLogDynamicany_EmptyFieldNames(t *testing.T) {
	var buf bytes.Buffer
	log = zerolog.New(&buf)

	Logtype("info", 1).Str("", "value").Str("field2", "value2").Msg("test message")

	if buf.Len() == 0 {
		t.Error("Expected log output despite empty field name")
	}
}

func TestLogDynamicany_PointerTypes(t *testing.T) {
	var buf bytes.Buffer
	log = zerolog.New(&buf)

	str := "test"
	num := 42
	b := true
	f := 3.14

	Logtype(
		"info",
		1,
	).Any("strPtr", &str).
		Any("intPtr", &num).
		Any("boolPtr", &b).
		Any("floatPtr", &f).
		Msg("test message")

	if buf.Len() == 0 {
		t.Error("Expected log output for pointer types")
	}
}

func TestLogDynamicany_BytesBuffer(t *testing.T) {
	var buf bytes.Buffer
	log = zerolog.New(&buf)

	testBuf := bytes.NewBufferString("test data")
	Logtype("info", 1).Any("buffer", testBuf).Msg("test message")

	if buf.Len() == 0 {
		t.Error("Expected log output for bytes.Buffer")
	}
}

func TestLogDynamicany_DurationTypes(t *testing.T) {
	var buf bytes.Buffer
	log = zerolog.New(&buf)

	duration := 5 * time.Second
	Logtype("info", 1).Dur("duration", duration).Msg("test message")

	if buf.Len() == 0 {
		t.Error("Expected log output for duration type")
	}
}

func TestProviderLog(t *testing.T) {
	t.Chdir(t.TempDir())
	providerLogsOn.Store(false)

	if Provider(ProviderMetadata, "info") != nil {
		t.Fatal("provider log written before InitLogger")
	}

	providerLogsOn.Store(true)
	t.Cleanup(func() { providerLogsOn.Store(false); providerLogs.Clear() })

	Provider(ProviderMetadata, "error").Str("provider", "tmdb").Int("status", 500).Send()

	b, err := os.ReadFile(ProviderLogFile(ProviderMetadata))
	if err != nil {
		t.Fatal(err)
	}

	if s := string(
		b,
	); !strings.Contains(s, `"provider":"tmdb"`) ||
		!strings.Contains(s, `"level":"error"`) {
		t.Errorf("log line = %s", s)
	}
}
