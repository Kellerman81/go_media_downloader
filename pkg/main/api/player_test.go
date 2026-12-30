package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Kellerman81/go_media_downloader/pkg/main/config"
	"github.com/Kellerman81/go_media_downloader/pkg/main/database"
	"github.com/Kellerman81/go_media_downloader/pkg/main/logger"
	"github.com/gin-gonic/gin"
)

// playerFixtures creates short media files with ffmpeg and registers them as
// movie and album files 1-4.
func playerFixtures(t *testing.T) map[string]string {
	t.Helper()

	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}

	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not installed")
	}

	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN"), Music: mediaGroup("Music")})

	dir := t.TempDir()
	files := map[string][]string{
		"h264.mkv": {
			"-f",
			"lavfi",
			"-i",
			"testsrc=size=640x360:rate=25:duration=3",
			"-f",
			"lavfi",
			"-i",
			"sine=duration=3",
			"-c:v",
			"libx264",
			"-c:a",
			"aac",
		},
		"mpeg4.avi": {
			"-f",
			"lavfi",
			"-i",
			"testsrc=size=1280x720:rate=25:duration=3",
			"-f",
			"lavfi",
			"-i",
			"sine=duration=3",
			"-c:v",
			"mpeg4",
			"-c:a",
			"libmp3lame",
		},
		"song.mp3": {"-f", "lavfi", "-i", "sine=duration=3", "-c:a", "libmp3lame"},
		"song.wma": {"-f", "lavfi", "-i", "sine=duration=3", "-c:a", "wmav2"},
	}

	paths := map[string]string{}

	for name, args := range files {
		p := filepath.Join(dir, name)
		if out, err := exec.Command("ffmpeg", append(append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...), p)...).
			CombinedOutput(); err != nil {
			t.Skipf("ffmpeg can't create %s: %v %s", name, err, out)
		}

		paths[name] = p
	}

	items := []string{
		"insert into movie_files (id, location) values (1, '" + paths["h264.mkv"] + "'), (2, '" + paths["mpeg4.avi"] + "')",
		"insert into album_files (id, location) values (3, '" + paths["song.mp3"] + "'), (4, '" + paths["song.wma"] + "')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	return paths
}

func playerRequest(
	t *testing.T,
	h gin.HandlerFunc,
	kind, id, query string,
	header http.Header,
) *httptest.ResponseRecorder {
	t.Helper()

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	asAdmin(c)
	c.Request = httptest.NewRequest(http.MethodGet, "/x?"+query, nil)

	for headerKey, v := range header {
		c.Request.Header[headerKey] = v
	}

	c.Params = gin.Params{{Key: "kind", Value: kind}, {Key: "id", Value: id}}
	h(c)

	return w
}

// probeBytes runs ffprobe on streamed output.
func probeBytes(t *testing.T, data []byte) (vcodec, acodec string, height int, duration float64) {
	t.Helper()

	f := filepath.Join(t.TempDir(), "out.mp4")
	if err := os.WriteFile(f, data, 0o600); err != nil {
		t.Fatal(err)
	}

	p, err := probeMedia(t.Context(), f)
	if err != nil {
		t.Fatalf("output not readable: %v", err)
	}

	return p.VCodec, p.ACodec, p.Height, p.Duration
}

func TestPlayer(t *testing.T) {
	gin.SetMode(gin.TestMode)
	paths := playerFixtures(t)

	info := func(kind, id string) map[string]any {
		w := playerRequest(t, HandlePlayerInfo, kind, id, "", nil)

		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != http.StatusOK {
			t.Fatalf("info %s/%s: %d %s", kind, id, w.Code, w.Body.String())
		}

		return out
	}

	tcs := []struct{ kind, id, mode string }{
		{
			"movie",
			"1",
			"remux",
		},
		{"movie", "2", "transcode"},
		{"track", "3", "direct"},
		{"track", "4", "transcode"},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		if got := info(tc.kind, tc.id); got["mode"] != tc.mode {
			t.Errorf("%s/%s mode = %v, want %s", tc.kind, tc.id, got["mode"], tc.mode)
		}
	}

	// Not above the file: the 720-line movie gets no 1080p, the 65 kbit/s
	// track no 128 kbit/s; with the account's upscaling (My Account) both.
	if q, _ := json.Marshal(
		info("movie", "2")["qualities"],
	); !strings.Contains(
		string(q),
		`"value":"720p"`,
	) ||
		strings.Contains(string(q), `"value":"1080p"`) {
		t.Errorf("video qualities = %s", q)
	}

	if q, _ := json.Marshal(
		info("track", "3")["qualities"],
	); strings.Contains(string(q), `"value":"128"`) ||
		!strings.Contains(string(q), `"value":"64"`) ||
		!strings.Contains(string(q), `"converted":false`) {
		t.Errorf("audio qualities = %s", q)
	}

	_ = database.SetUserSetting(new(DefaultUsername), new(settingUpscaleVideo), new("1080"))
	_ = database.SetUserSetting(new(DefaultUsername), new(settingUpscaleAudio), new("1"))

	if q, _ := json.Marshal(
		info("movie", "2")["qualities"],
	); !strings.Contains(
		string(q),
		`"value":"1080p"`,
	) {
		t.Errorf("upscaled video qualities = %s", q)
	}

	if q, _ := json.Marshal(
		info("track", "3")["qualities"],
	); !strings.Contains(
		string(q),
		`"converted":true,"kbps":128`,
	) {
		t.Errorf("audio qualities above the file = %s", q)
	}

	_ = database.SetUserSetting(new(DefaultUsername), new(settingUpscaleVideo), new(""))
	_ = database.SetUserSetting(new(DefaultUsername), new(settingUpscaleAudio), new(""))

	// A measured conversion speed is reported with its quality.
	conversionSpeeds.Store("audio|64", 0.8)
	defer conversionSpeeds.Delete("audio|64")

	if q, _ := json.Marshal(
		info("track", "3")["qualities"],
	); !strings.Contains(
		string(q),
		`"kbps":64,"label":"64 kbit/s","speed":0.8`,
	) {
		t.Errorf("qualities lack the speed: %s", q)
	}

	// Direct: the file itself, with range support.
	raw, _ := os.ReadFile(paths["song.mp3"])
	if w := playerRequest(
		t,
		HandlePlayerStream,
		"track",
		"3",
		"q=original",
		nil,
	); !bytes.Equal(
		w.Body.Bytes(),
		raw,
	) {
		t.Error("direct stream differs from the file")
	}

	if w := playerRequest(
		t,
		HandlePlayerStream,
		"track",
		"3",
		"q=original",
		http.Header{"Range": {"bytes=0-9"}},
	); w.Code != http.StatusPartialContent ||
		w.Body.Len() != 10 {
		t.Errorf("range: %d, %d bytes", w.Code, w.Body.Len())
	}

	// Remux keeps H.264 and converts audio to AAC.
	w := playerRequest(t, HandlePlayerStream, "movie", "1", "q=original", nil)
	if v, a, _, _ := probeBytes(
		t,
		w.Body.Bytes(),
	); v != "h264" || a != "aac" ||
		w.Header().Get("Content-Type") != "video/mp4" {
		t.Errorf("remux: %s/%s %s", v, a, w.Header().Get("Content-Type"))
	}

	// Transcode to a profile: height limited, start position honored.
	w = playerRequest(t, HandlePlayerStream, "movie", "2", "q=480p&start=1", nil)
	if v, a, h, d := probeBytes(
		t,
		w.Body.Bytes(),
	); v != "h264" || a != "aac" || h != 480 ||
		d > 2.5 {
		t.Errorf("transcode: %s/%s height %d duration %.1f", v, a, h, d)
	}

	// Audio transcode at a bitrate, also of a file the browser could play.
	ids := []string{"3", "4"}
	for idIndex := range ids {
		id := ids[idIndex]
		w = playerRequest(t, HandlePlayerStream, "track", id, "q=64", nil)
		if v, a, _, _ := probeBytes(
			t,
			w.Body.Bytes(),
		); v != "" || a != "mp3" ||
			w.Header().Get("Content-Type") != "audio/mpeg" {
			t.Errorf("audio transcode of %s: %q/%q %s", id, v, a, w.Header().Get("Content-Type"))
		}
	}

	// Unknown quality, unknown file, transcode limit.
	if w := playerRequest(
		t,
		HandlePlayerStream,
		"movie",
		"2",
		"q=4k",
		nil,
	); w.Code != http.StatusBadRequest {
		t.Errorf("unknown quality: %d", w.Code)
	}

	if w := playerRequest(
		t,
		HandlePlayerStream,
		"movie",
		"99",
		"",
		nil,
	); w.Code != http.StatusNotFound {
		t.Errorf("unknown file: %d", w.Code)
	}

	for range config.GetSettingsGeneral().PlayerMaxTranscodes {
		if !acquireTranscode() {
			t.Fatal("slot not free")
		}
	}

	if w := playerRequest(
		t,
		HandlePlayerStream,
		"movie",
		"2",
		"q=480p",
		nil,
	); w.Code != http.StatusServiceUnavailable {
		t.Errorf("limit: %d", w.Code)
	}

	for range config.GetSettingsGeneral().PlayerMaxTranscodes {
		releaseTranscode()
	}
}

func TestStreamBuffer(t *testing.T) {
	// Data passes through in order, and the reader gets EOF after CloseWrite.
	b := newStreamBuffer(8)
	want := bytes.Repeat([]byte("0123456789"), 100)

	go func() {
		_, err := b.Write(want)
		b.CloseWrite(err)
	}()

	got, err := io.ReadAll(b)
	if err != nil || !bytes.Equal(got, want) {
		t.Fatalf("read %d bytes, err %v", len(got), err)
	}

	// A full buffer blocks the writer until the reader closes it.
	b = newStreamBuffer(4)
	res := make(chan error, 1)

	go func() {
		_, err := b.Write([]byte("more than four"))
		res <- err
	}()

	select {
	case err := <-res:
		t.Fatalf("write didn't block: %v", err)
	case <-time.After(50 * time.Millisecond):
	}

	b.Close()

	select {
	case err := <-res:
		if !errors.Is(err, errStreamClosed) {
			t.Errorf("write after close: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("write still blocked after Close")
	}
}

func TestFFmpegStderr(t *testing.T) {
	w := &ffmpegStderr{buf: newStreamBuffer(10)}

	// Progress before 10 s converted is start-up noise; messages are kept.
	fmt.Fprint(
		w,
		"out_time_us=4000000\nspeed=0.3x\n[aac @ 0x1] Too many bits\nout_time_us=12000000\nspe",
	)
	fmt.Fprint(w, "ed=2.5x\nprogress=continue\n")

	if got := w.measured(); got != 2.5 {
		t.Errorf("speed = %v, want 2.5", got)
	}

	if got := w.messages(); got != "[aac @ 0x1] Too many bits\n" {
		t.Errorf("messages = %q", got)
	}

	// Once the buffer was full, ffmpeg waited for the client: not its speed.
	go w.buf.Write(make([]byte, 20))
	time.Sleep(50 * time.Millisecond)
	fmt.Fprint(w, "out_time_us=30000000\nspeed=1.0x\n")

	if got := w.measured(); got != 2.5 {
		t.Errorf("speed after a full buffer = %v, want 2.5", got)
	}

	w.buf.Close()
}

func TestPlayerSpeedTest(t *testing.T) {
	gin.SetMode(gin.TestMode)

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	asAdmin(c)
	c.Request = httptest.NewRequest(http.MethodGet, "/?kb=1500", nil)
	HandlePlayerSpeedTest(c)

	if w.Body.Len() != 1500<<10 || w.Header().Get("Content-Length") != strconv.Itoa(1500<<10) {
		t.Errorf("sent %d bytes, Content-Length %s", w.Body.Len(), w.Header().Get("Content-Length"))
	}
}

func TestPlayerHWAccel(t *testing.T) {
	gin.SetMode(gin.TestMode)
	paths := playerFixtures(t)

	const dev = "/dev/dri/renderD128"
	if _, err := os.Stat(dev); err != nil {
		t.Skip("no GPU render device")
	}

	if out, _ := exec.Command("ffmpeg", "-hide_banner", "-encoders").
		Output(); !strings.Contains(
		string(out),
		"h264_vaapi",
	) {
		t.Skip("ffmpeg without h264_vaapi")
	}

	// The fixtures' test DB stays; only the GPU settings change.
	g := config.GetSettingsGeneral()
	oldHW, oldDev := g.PlayerHWAccel, g.PlayerHWDevice
	t.Cleanup(func() { g.PlayerHWAccel, g.PlayerHWDevice = oldHW, oldDev })

	general := func(device string) { g.PlayerHWAccel, g.PlayerHWDevice = "vaapi", device }

	hwFailedAt = time.Time{}
	t.Cleanup(func() { hwFailedAt = time.Time{} })

	// The GPU encodes; the output is H.264 at the profile's height.
	general(dev)

	args, usedHW, err := ffmpegArgs(
		paths["mpeg4.avi"],
		playKinds["movie"],
		playProbe{VCodec: "mpeg4", Height: 720},
		"480p",
		0,
		"vaapi",
		defaultSel,
	)
	if err != nil || !usedHW ||
		!strings.Contains(logger.JoinStringsSep(args, " "), "-c:v h264_vaapi") {
		t.Fatalf("vaapi args: %v %v %v", usedHW, err, args)
	}

	w := playerRequest(t, HandlePlayerStream, "movie", "2", "q=480p", nil)
	if v, _, h, _ := probeBytes(t, w.Body.Bytes()); v != "h264" || h != 480 {
		t.Skipf("this GPU can't encode H.264 with VAAPI here: %s/%d", v, h)
	}

	if !hwFailedAt.IsZero() {
		t.Error("working GPU marked as failed")
	}

	// A broken device: the same request falls back to the CPU, and the GPU
	// isn't tried again for a while.
	general("/dev/dri/does-not-exist")

	w = playerRequest(t, HandlePlayerStream, "movie", "2", "q=480p", nil)
	if v, _, h, _ := probeBytes(t, w.Body.Bytes()); v != "h264" || h != 480 {
		t.Errorf("fallback stream: %s/%d", v, h)
	}

	if hwFailedAt.IsZero() || playerHWAccel() != "none" {
		t.Error("failed GPU not remembered")
	}

	// Audio and remuxing never use the GPU.
	if _, usedHW, _ := ffmpegArgs(
		paths["song.mp3"],
		playKinds["track"],
		playProbe{ACodec: "mp3"},
		"128",
		0,
		"vaapi",
		defaultSel,
	); usedHW {
		t.Error("audio uses the GPU")
	}

	if _, usedHW, _ := ffmpegArgs(
		paths["h264.mkv"],
		playKinds["movie"],
		playProbe{VCodec: "h264"},
		"original",
		0,
		"vaapi",
		defaultSel,
	); usedHW {
		t.Error("remux uses the GPU")
	}
}

func TestPlayerBook(t *testing.T) {
	gin.SetMode(gin.TestMode)
	paths := playerFixtures(t)

	items := []string{
		"insert or ignore into dbaudiobooks (id) values (7)",
		"insert into audiobook_files (id, location, dbaudiobook_id) values (11, '" + paths["song.mp3"] + "', 7), (12, '" + paths["song.wma"] + "', 7)",
		"insert into dbaudiobook_chapters (dbaudiobook_id, title, start_time_ms, position) values (7, 'One', 0, 1), (7, 'Two', 4000, 2), (7, 'Beyond', 60000, 3)",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	asAdmin(c)
	c.Request = httptest.NewRequest(http.MethodGet, "/?ids=11,12", nil)
	HandlePlayerBook(c)

	var out struct {
		Parts    []bookPart    `json:"parts"`
		Chapters []playChapter `json:"chapters"`
		Duration float64       `json:"duration"`
	}

	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err, w.Body.String())
	}

	// Two 3 s parts: the second starts where the first ends; the chapter
	// past the end is dropped.
	if len(out.Parts) != 2 || out.Parts[1].Start < 2.9 || out.Parts[1].Start > 3.2 ||
		out.Duration < 5.8 ||
		len(out.Chapters) != 2 ||
		out.Chapters[1].Title != "Two" ||
		out.Chapters[1].Start != 4 {
		t.Errorf("book = %+v", out)
	}
}

func TestPlayerHLS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	paths := playerFixtures(t)

	g := config.GetSettingsGeneral()
	oldDir := g.CoverCacheDir
	g.CoverCacheDir = filepath.Join(t.TempDir(), "covers")
	t.Cleanup(func() { g.CoverCacheDir = oldDir })

	// Arguments: readrate before the input, keyframes per segment only when converting.
	args, _, err := hlsArgs(
		paths["mpeg4.avi"],
		playKinds["movie"],
		playProbe{VCodec: "mpeg4", Height: 720},
		"480p",
		5,
		"none",
		"/d",
		defaultSel,
	)
	joined := logger.JoinStringsSep(args, " ")

	if err != nil || !strings.Contains(joined, "-readrate 2 -readrate_initial_burst 60 -i") ||
		!strings.Contains(joined, "-force_key_frames") ||
		!strings.HasSuffix(
			joined,
			"-f hls -hls_time 4 -hls_playlist_type event -hls_segment_type mpegts -hls_segment_filename /d/seg%05d.ts /d/index.m3u8",
		) ||
		strings.Contains(joined, "pipe:1") {
		t.Fatalf("hls args: %v %s", err, joined)
	}

	if args, _, _ := hlsArgs(
		paths["h264.mkv"],
		playKinds["movie"],
		playProbe{VCodec: "h264"},
		"original",
		0,
		"none",
		"/d",
		defaultSel,
	); slices.Contains(
		args,
		"-force_key_frames",
	) {
		t.Error("remux forces keyframes")
	}

	// A session: playlist, a segment at the profile's height, stop.
	w := playerRequest(t, HandlePlayerHLSStart, "movie", "2", "q=480p", nil)

	var start struct {
		Session string `json:"session"`
		URL     string `json:"url"`
	}

	if err := json.Unmarshal(
		w.Body.Bytes(),
		&start,
	); err != nil || w.Code != http.StatusOK ||
		start.Session == "" {
		t.Fatalf("start: %d %s", w.Code, w.Body.String())
	}

	file := func(name string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		asAdmin(c)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Params = gin.Params{{Key: "sid", Value: start.Session}, {Key: "file", Value: name}}
		HandlePlayerHLSFile(c)

		return w
	}

	pl := file("index.m3u8")
	if pl.Code != http.StatusOK || !strings.Contains(pl.Body.String(), "seg00000.ts") ||
		pl.Header().Get("Content-Type") != "application/vnd.apple.mpegurl" {
		t.Fatalf("playlist: %d %s", pl.Code, pl.Body.String())
	}

	if v, a, h, _ := probeBytes(
		t,
		file("seg00000.ts").Body.Bytes(),
	); v != "h264" || a != "aac" ||
		h != 480 {
		t.Errorf("segment: %s/%s %d", v, a, h)
	}

	if w := file("../../etc/passwd"); w.Code != http.StatusNotFound {
		t.Errorf("path outside the session: %d", w.Code)
	}

	file("stop")

	if _, err := os.Stat(filepath.Join(hlsRoot(), start.Session)); !os.IsNotExist(err) {
		t.Error("session folder kept after stop")
	}

	if w := file("index.m3u8"); w.Code != http.StatusNotFound {
		t.Errorf("stopped session still served: %d", w.Code)
	}

	// The photo viewer (direct=1): what browsers play as it is stays a file.
	mp4 := filepath.Join(t.TempDir(), "h264.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-i", paths["h264.mkv"], "-c", "copy", mp4).
		CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}

	if err := database.ExecNErr("insert into movie_files (id, location) values (77, ?)", &mp4); err != nil {
		t.Fatal(err)
	}

	for id, direct := range map[string]bool{"77": true, "2": false} {
		path, pk, ok := playFile("movie", id)
		if !ok {
			t.Fatalf("no file %s", id)
		}

		p, err := probeMedia(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}

		if got := playMode(path, pk, p) == "direct"; got != direct {
			t.Fatalf("file %s direct: %v", id, got)
		}

		w := playerRequest(t, HandlePlayerHLSStart, "movie", id, "direct=1", nil)

		var ans struct {
			Direct  bool   `json:"direct"`
			Session string `json:"session"`
		}

		if err := json.Unmarshal(w.Body.Bytes(), &ans); err != nil || w.Code != http.StatusOK ||
			ans.Direct != direct || (ans.Session == "") != direct {
			t.Errorf("file %s with direct=1: %d %s", id, w.Code, w.Body.String())
		}

		hlsStop(ans.Session)
	}

	// Audio isn't converted to HLS.
	if w := playerRequest(
		t,
		HandlePlayerHLSStart,
		"track",
		"4",
		"q=128",
		nil,
	); w.Code != http.StatusBadRequest {
		t.Errorf("audio HLS: %d", w.Code)
	}
}

func TestPlayerKeyframeStart(t *testing.T) {
	gin.SetMode(gin.TestMode)
	playerFixtures(t)

	// Keyframes every 5 s.
	src := filepath.Join(t.TempDir(), "gop.mkv")
	if out, err := exec.Command(
		"ffmpeg",
		"-hide_banner",
		"-loglevel",
		"error",
		"-y",
		"-f",
		"lavfi",
		"-i",
		"testsrc=size=320x180:rate=25:duration=20",
		"-f",
		"lavfi",
		"-i",
		"sine=duration=20",
		"-c:v",
		"libx264",
		"-g",
		"125",
		"-keyint_min",
		"125",
		"-sc_threshold",
		"0",
		"-c:a",
		"ac3",
		src,
	).CombinedOutput(); err != nil {
		t.Skipf("ffmpeg: %v %s", err, out)
	}

	if k := keyframeStart(t.Context(), src, 7.3); k != 5 {
		t.Fatalf("keyframe before 7.3 = %v, want 5", k)
	}

	if err := database.ExecNErr(
		"insert into movie_files (id, location) values (6, ?)",
		&src,
	); err != nil {
		t.Fatal(err)
	}

	// The repackaged stream starts at that keyframe, audio included: no
	// long first audio frame covering a gap.
	w := playerRequest(t, HandlePlayerStream, "movie", "6", "q=original&start=7.3", nil)
	if w.Code != http.StatusOK || w.Header().Get("X-Stream-Start") != "5.000" {
		t.Fatalf("stream: %d start %q", w.Code, w.Header().Get("X-Stream-Start"))
	}

	f := filepath.Join(t.TempDir(), "out.mp4")
	if err := os.WriteFile(f, w.Body.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	// The first frame's length is the gap to the second packet: ffprobe 7
	// reports no duration for the first packet of this stream.
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0", "-show_entries", "packet=pts_time",
		"-of", "csv=p=0", "-read_intervals", "%+#2", f).
		Output()

	pts := strings.Fields(string(out))
	if err != nil || len(pts) < 2 {
		t.Fatalf("audio packets %q (%v)", out, err)
	}

	first, _ := strconv.ParseFloat(pts[0], 64)
	second, _ := strconv.ParseFloat(pts[1], 64)

	if d := second - first; d <= 0 || d > 0.1 {
		t.Fatalf("first audio frame lasts %.3fs (packets %q)", d, out)
	}

	// A conversion starts where asked.
	if w := playerRequest(
		t,
		HandlePlayerStream,
		"movie",
		"6",
		"q=480p&start=7.3",
		nil,
	); w.Header().
		Get("X-Stream-Start") !=
		"7.300" {
		t.Fatalf("converted start %q", w.Header().Get("X-Stream-Start"))
	}
}

// TestClaimPlayerStream: a player's new stream stops its previous one and
// waits until that one has let go of its conversion slot.
func TestClaimPlayerStream(t *testing.T) {
	ctx1, cancel1 := context.WithCancel(context.Background())
	end1 := claimPlayerStream("p1", cancel1)

	var released time.Time

	go func() {
		<-ctx1.Done()
		time.Sleep(50 * time.Millisecond)

		released = time.Now()

		end1()
	}()

	_, cancel2 := context.WithCancel(context.Background())
	end2 := claimPlayerStream("p1", cancel2)

	if ctx1.Err() == nil || released.IsZero() || time.Since(released) > time.Second {
		t.Fatalf("previous stream: err=%v released=%v", ctx1.Err(), released)
	}

	// Another player is left alone; without an id nothing is tracked.
	ctx3, cancel3 := context.WithCancel(context.Background())
	end3 := claimPlayerStream("p2", cancel3)
	claimPlayerStream("", func() { t.Error("cancelled without id") })()

	if ctx3.Err() != nil {
		t.Fatal("other player cancelled")
	}

	end2()
	end3()

	if len(playerStreams) != 0 {
		t.Fatalf("claims left: %v", playerStreams)
	}
}

func TestAcquireTranscodeWait(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

	limit := config.GetSettingsGeneral().PlayerMaxTranscodes
	for range limit {
		if !acquireTranscode() {
			t.Fatal("slot not free")
		}
	}

	// A slot freed while waiting is taken.
	time.AfterFunc(200*time.Millisecond, releaseTranscode)

	if !acquireTranscodeWait(context.Background(), 2*time.Second) {
		t.Fatal("freed slot not taken")
	}

	// None freed: gives up after the wait.
	if acquireTranscodeWait(context.Background(), 300*time.Millisecond) {
		t.Fatal("got a slot over the limit")
	}

	for range limit {
		releaseTranscode()
	}
}

// TestPlayMetaOf: what the player shows per kind, from the database and the
// file's tags (tags name a compilation's track and performer).
func TestPlayMetaOf(t *testing.T) {
	useMediaConfig(t, config.MediaConfig{Movies: mediaGroup("EN")})

	items := []string{
		"insert into dbartists (id, name) values (901, 'Various Artists')",
		"insert into dbalbums (id, title) values (901, 'Bravo Hits 22')",
		"insert into dbalbum_artists (dbalbum_id, dbartist_id, position) values (901, 901, 0)",
		"insert into album_files (id, location, dbalbum_id) values (901, '/m/01 - x.mp3', 901), (902, '/m/02 - Plain Name.mp3', 0)",
		"insert into dbmovies (id, title, year, genres, overview, vote_average) values (901, 'Monster und Mythen', 2018, 'Documentary,History', 'Myths explained', 7.5)",
		"insert into movie_files (id, location, dbmovie_id) values (901, '/v/m.mkv', 901)",
		"insert into dbseries (id, seriename, firstaired) values (901, 'Terra X', '1982-01-17')",
		"insert into dbserie_episodes (id, dbserie_id, identifier, title, first_aired, overview) values (901, 901, 'S2018E32', 'Der große Bluff', '2018-11-04', 'About bluffing')",
		"insert into serie_episode_files (id, location, dbserie_id, dbserie_episode_id) values (901, '/v/e.mkv', 901, 901)",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	tags := map[string]string{"title": "Wannabe", "artist": "Spice Girls", "album": "tag album"}

	tcs := []struct {
		kind, id, path string
		tags           map[string]string
		want           playMeta
	}{
		{
			"track",
			"901",
			"/m/01 - x.mp3",
			tags,
			playMeta{
				Title:  "Wannabe",
				Sub:    "Spice Girls · Bravo Hits 22",
				Artist: "Spice Girls",
				Album:  "Bravo Hits 22",
				Cover:  "/library/cover/album/901",
			},
		},
		{"track", "902", "/m/02 - Plain Name.mp3", nil, playMeta{Title: "02 - Plain Name"}},
		{
			"movie",
			"901",
			"/v/m.mkv",
			nil,
			playMeta{
				Title:    "Monster und Mythen",
				Sub:      "2018 · Documentary, History",
				Album:    "2018",
				Cover:    "/library/cover/movie/901",
				Year:     "2018",
				Overview: "Myths explained",
				Rating:   "7.5",
			},
		},
		{
			"episode",
			"901",
			"/v/e.mkv",
			nil,
			playMeta{
				Title:           "Der große Bluff",
				Sub:             "Terra X · S2018E32",
				Artist:          "Terra X",
				Album:           "S2018E32",
				Cover:           "/library/cover/series/901",
				Year:            "1982",
				EpisodeTitle:    "Der große Bluff",
				Aired:           "2018-11-04",
				EpisodeOverview: "About bluffing",
			},
		},
	}
	for tcIndex := range tcs {
		tc := tcs[tcIndex]
		if got := playMetaOf(
			tc.kind,
			&tc.id,
			tc.path,
			"",
			playProbe{Tags: tc.tags},
		); got != tc.want {
			t.Errorf("%s %s: got %+v, want %+v", tc.kind, tc.id, got, tc.want)
		}
	}

	// In the account's language where there are translations.
	database.SetTranslation(
		new("dbserie"),
		new(uint(901)),
		new("title"),
		new("en"),
		new("Terra X Docs"),
		"Terra X",
	)
	database.SetTranslation(
		new("dbserie_episode"),
		new(uint(901)),
		new("title"),
		new("en"),
		new("The Big Bluff"),
		"Der große Bluff",
	)
	database.SetTranslation(
		new("dbserie_episode"),
		new(uint(901)),
		new("overview"),
		new("en"),
		new("Bluffing explained"),
		"About bluffing",
	)
	database.SetTranslation(
		new("dbmovie"),
		new(uint(901)),
		new("title"),
		new("en"),
		new("Monsters and Myths"),
		"Monster und Mythen",
	)

	if got := playMetaOf(
		"episode",
		new(string("901")),
		"/v/e.mkv",
		"en",
		playProbe{},
	); got.Title != "The Big Bluff" || got.EpisodeTitle != "The Big Bluff" ||
		got.Sub != "Terra X Docs · S2018E32" || got.Artist != "Terra X Docs" ||
		got.EpisodeOverview != "Bluffing explained" {
		t.Errorf("translated episode %+v", got)
	}

	if got := playMetaOf(
		"movie",
		new(string("901")),
		"/v/m.mkv",
		"en",
		playProbe{},
	); got.Title != "Monsters and Myths" ||
		got.Overview != "Myths explained" {
		t.Errorf("translated movie %+v", got)
	}
}

// TestStreamBufferBlocks: data crossing many pooled blocks comes out
// unchanged, written and read in odd sizes, with the limit below a block.
func TestStreamBufferBlocks(t *testing.T) {
	limitList := []int{1000, streamBlockSize + 7, 3 * streamBlockSize}
	for limitIndex := range limitList {
		want := make([]byte, 5*streamBlockSize+123)
		for wantIndex := range want {
			want[wantIndex] = byte(wantIndex * 7)
		}

		b := newStreamBuffer(limitList[limitIndex])

		go func() {
			rest := want
			for iteration := 0; len(rest) > 0; iteration++ {
				n := min(len(rest), 1+(iteration*977)%70000)
				if _, err := b.Write(rest[:n]); err != nil {
					return
				}
				rest = rest[n:]
			}
			b.CloseWrite(nil)
		}()

		var got []byte

		p := make([]byte, 12345)
		for {
			n, err := b.Read(p)
			got = append(got, p[:n]...)

			if err != nil {
				break
			}
		}

		b.Close()

		if !bytes.Equal(got, want) {
			t.Fatalf(
				"limit %d: got %d bytes, want %d (equal prefix %v)",
				limitList[limitIndex],
				len(got),
				len(want),
				bytes.HasPrefix(want, got),
			)
		}
	}
}

// TestPlayerUpscale: a profile above the file scales up only for an account
// that upscales, keeping the aspect (a wide 1080p film to 4K); the
// original is converted with the largest profile the file fills.
func TestPlayerUpscale(t *testing.T) {
	profiles := []videoProfile{
		{Name: "1080p", Height: 1080},
		{Name: "720p", Height: 720},
		{Name: "480p", Height: 480},
		{Name: "2160p", Height: 2160},
	}
	wide := playProbe{Height: 800, Width: 1920}

	if c := videoClass(wide); c != 1080 {
		t.Errorf("1920×800 class %d", c)
	}

	if vp := baseProfile(
		profiles,
		videoClass(playProbe{Height: 352, Width: 624}),
	); vp.Name != "480p" {
		t.Errorf("base of 624×352: %s", vp.Name)
	}

	if vp := baseProfile(profiles, 720); vp.Name != "720p" {
		t.Errorf("base of 720p: %s", vp.Name)
	}

	if fitsVideo(profiles[0], 352, 0) || !fitsVideo(profiles[0], 352, 1080) ||
		!fitsVideo(profiles[1], 718, 0) {
		t.Error("offered profiles")
	}

	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			LibrarySettings: config.LibrarySettings{
				PlayerVideoProfiles: []string{"2160p|2160|16000|192", "1080p|1080|8000|192"},
			},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
	})

	vf := func(sel playSel) string {
		args, _, err := ffmpegArgs(
			"/m.mkv",
			playKinds["movie"],
			playProbe{VCodec: "mpeg4", Height: 800, Width: 1920},
			"2160p",
			0,
			"none",
			sel,
		)
		if err != nil {
			t.Fatal(err)
		}

		return args[slices.Index(args, "-vf")+1]
	}

	if got := vf(playSel{Burn: -1}); got != "scale=-2:'min(2160,ih)'" {
		t.Errorf("without upscaling: %s", got)
	}

	if got := vf(playSel{Burn: -1, UpscaleTo: 2160}); got != "scale=-2:1600:flags=lanczos" {
		t.Errorf("upscaled: %s", got)
	}
}

// TestPlayerLocal: the home network is a private browser address, also
// through a reverse proxy in that network; the internet through the proxy
// is not, nor a forwarded header from outside.
func TestPlayerLocal(t *testing.T) {
	tcs := []struct {
		remote, realIP, fwd string
		want                bool
	}{
		{"192.168.1.20:5000", "", "", true},
		{"172.17.0.1:5000", "192.168.1.20", "", true},
		{"172.17.0.1:5000", "", "192.168.1.20, 172.17.0.1", true},
		{"172.17.0.1:5000", "176.198.236.84", "", false},
		{"172.17.0.1:5000", "", "176.198.236.84", false},
		{"176.198.236.84:5000", "192.168.1.20", "", false},
	}
	for testCaseIndex := range tcs {
		tc := tcs[testCaseIndex]
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.RemoteAddr = tc.remote

		if tc.realIP != "" {
			r.Header.Set("X-Real-Ip", tc.realIP)
		}

		if tc.fwd != "" {
			r.Header.Set("X-Forwarded-For", tc.fwd)
		}

		if got := playerLocal(r); got != tc.want {
			t.Errorf("%+v: %v", tc, got)
		}
	}
}

// TestTranscoderSettings: the admin's transcoder settings reach ffmpeg:
// deinterlacing, tone mapping, Lanczos and sharpening when upscaling,
// preset, CRF with the bitrate as ceiling, threads, the throttle, the
// downmix boost, no video conversion, and the HLS folder.
func TestTranscoderSettings(t *testing.T) {
	useTestConfig(t, config.MainConfig{
		General: config.GeneralConfig{
			LibrarySettings: config.LibrarySettings{
				PlayerVideoProfiles:     []string{"1080p|1080|8000|192", "720p|720|4000|160"},
				PlayerX264Preset:        "slow",
				PlayerCRF:               21,
				PlayerThreads:           3,
				PlayerThrottleSeconds:   60,
				PlayerToneMap:           true,
				PlayerToneMapAlgorithm:  "mobius",
				PlayerDeinterlace:       "bwdif",
				PlayerDeinterlaceDouble: true,
				PlayerDownmixBoost:      2,
				PlayerUpscaleSharpen:    true,
				PlayerTranscodeDir:      "/transcode",
			},
		},
		Media: config.MediaConfig{Movies: mediaGroup("EN")},
	})

	tv := playProbe{
		VCodec:      "mpeg2video",
		Height:      576,
		Width:       720,
		Interlaced:  true,
		HDR:         true,
		Transfer:    "smpte2084",
		AudioTracks: []playTrack{{Channels: 6}},
	}

	if got := videoFilters(
		tv,
		videoProfile{Name: "720p", Height: 720},
		playSel{Burn: -1},
	); !strings.HasPrefix(got, "bwdif=mode=1,setparams=color_primaries=bt2020:color_trc=smpte2084:") ||
		!strings.Contains(got, "tonemap=tonemap=mobius") ||
		!strings.HasSuffix(got, "scale=-2:'min(720,ih)'") {
		t.Errorf("filters: %s", got)
	}

	if got := videoFilters(
		playProbe{Height: 576, Width: 720},
		videoProfile{Height: 1080},
		playSel{Burn: -1, UpscaleTo: 1080},
	); got != "scale=-2:1080:flags=lanczos,unsharp=5:5:0.6:5:5:0.0" {
		t.Errorf("upscaled: %s", got)
	}

	args, _, err := ffmpegArgs(
		"/m.mkv",
		playKinds["movie"],
		tv,
		"720p",
		0,
		"none",
		playSel{Burn: -1},
	)
	if err != nil {
		t.Fatal(err)
	}

	joined := logger.JoinStringsSep(args, " ")
	wants := []string{
		"-readrate 1.5 -readrate_initial_burst 60 ",
		"-preset slow",
		"-threads 3",
		"-crf 21 -maxrate 4000k",
		"volume=2",
	}
	for wantIndex := range wants {
		want := wants[wantIndex]
		if !strings.Contains(joined, want) {
			t.Errorf("args lack %q: %s", want, joined)
		}
	}

	if strings.Contains(joined, "-b:v") {
		t.Errorf("CRF with a fixed bitrate: %s", joined)
	}

	if got := hlsRoot(); got != filepath.Join("/transcode", "gmd-hls") {
		t.Errorf("HLS folder %s", got)
	}

	config.GetSettingsGeneral().PlayerNoVideoTranscode = true
	t.Cleanup(func() { config.GetSettingsGeneral().PlayerNoVideoTranscode = false })

	if !copiesVideo(playKinds["movie"], tv, "720p", playSel{Burn: -1}) ||
		playMode("/m.mkv", playKinds["movie"], tv) != "remux" {
		t.Error("video converted although video transcoding is off")
	}
}

// TestPlayerIntro: a video's media group gives its intro video, which
// accounts of the group get; others and groups without one don't.
func TestPlayerIntro(t *testing.T) {
	restore, err := database.UseMigratedTestDB("../schema/db")
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(restore)
	gin.SetMode(gin.TestMode)

	intro := filepath.Join(t.TempDir(), "intro.mp4")
	if err := os.WriteFile(intro, []byte("intro video"), 0o600); err != nil {
		t.Fatal(err)
	}

	en, de := mediaGroup("EN"), mediaGroup("DE")
	en[0].IntroVideo = intro

	useTestConfig(t, config.MainConfig{Media: config.MediaConfig{Movies: append(en, de...)}})

	items := []string{
		"insert or ignore into dbmovies (id) values (1), (2)",
		"insert into movies (id, dbmovie_id, listname) values (1, 1, 'EN List'), (2, 2, 'DE List')",
		"insert into movie_files (id, movie_id, dbmovie_id, location) values (11, 1, 1, '/m/a.mkv'), (12, 2, 2, '/m/b.mkv')",
	}
	for itemIndex := range items {
		q := items[itemIndex]
		if err := database.ExecNErr(q); err != nil {
			t.Fatal(err)
		}
	}

	if cfg := playFileGroup(
		"movie",
		new(uint(11)),
	); cfg == nil || cfg.NamePrefix != "movie_EN" ||
		playIntroFile(cfg, 0) != intro ||
		len(playIntroPicks(cfg)) != 1 {
		t.Fatalf("group of file 11: %+v", cfg)
	}

	if cfg := playFileGroup(
		"movie",
		new(uint(12)),
	); cfg == nil || playIntroFile(cfg, 0) != "" ||
		len(playIntroPicks(cfg)) != 0 {
		t.Errorf("group without an intro: %+v", cfg)
	}

	get := func(s *Session, group string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Set("session", s)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		c.Params = gin.Params{{Key: "group", Value: group}}
		HandlePlayerIntro(c)

		return w
	}

	if w := get(
		&Session{UserID: "anna", Role: database.RoleUser, Groups: []string{"movie_EN"}},
		"movie_EN",
	); w.Code != http.StatusOK ||
		w.Body.String() != "intro video" {
		t.Errorf("account of the group: %d %q", w.Code, w.Body)
	}

	if w := get(
		&Session{UserID: "bob", Role: database.RoleUser, Groups: []string{"movie_DE"}},
		"movie_EN",
	); w.Code != http.StatusNotFound {
		t.Errorf("other account: %d", w.Code)
	}

	if w := get(
		&Session{UserID: "admin", Role: database.RoleAdmin},
		"movie_DE",
	); w.Code != http.StatusNotFound {
		t.Errorf("group without an intro: %d", w.Code)
	}
}

// TestPlayIntroPicks: "," parts play one after another, "|" alternatives
// give one of them at random; missing files are left out; n counts every
// path of the setting.
func TestPlayIntroPicks(t *testing.T) {
	dir := t.TempDir()
	file := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(name), 0o600); err != nil {
			t.Fatal(err)
		}

		return p
	}

	a, b, c := file("a.mp4"), file("b.mp4"), file("c.mp4")
	cfg := &config.MediaTypeConfig{
		IntroVideo: a + " | " + b + " , " + filepath.Join(dir, "gone.mp4") + " , " + c,
	}

	seen := map[int]bool{}

	for range 200 {
		picks := playIntroPicks(cfg)
		if len(picks) != 2 || (picks[0] != 0 && picks[0] != 1) || picks[1] != 3 {
			t.Fatalf("picks %v", picks)
		}

		seen[picks[0]] = true
	}

	if !seen[0] || !seen[1] {
		t.Errorf("the alternatives aren't both picked: %v", seen)
	}

	if playIntroFile(cfg, 1) != b || playIntroFile(cfg, 3) != c || playIntroFile(cfg, 2) != "" ||
		playIntroFile(cfg, 9) != "" {
		t.Error("files by number")
	}
}

// TestProbeMediaRotation: a video stored sideways with a rotation reports
// the upright size.
func TestProbeMediaRotation(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}

	dir := t.TempDir()
	src, rotated := filepath.Join(dir, "src.mp4"), filepath.Join(dir, "rotated.mp4")

	if out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=640x360:duration=1",
		"-c:v", "libx264", src).
		CombinedOutput(); err != nil {
		t.Skipf("ffmpeg: %v %s", err, out)
	}

	if out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-display_rotation", "90", "-i", src,
		"-c", "copy", rotated).
		CombinedOutput(); err != nil {
		t.Skipf("ffmpeg without -display_rotation: %v %s", err, out)
	}

	p, err := probeMedia(t.Context(), src)
	if err != nil || p.Width != 640 || p.Height != 360 {
		t.Fatalf("upright: %dx%d %v", p.Width, p.Height, err)
	}

	p, err = probeMedia(t.Context(), rotated)
	if err != nil || p.Width != 360 || p.Height != 640 {
		t.Fatalf("rotated: %dx%d %v", p.Width, p.Height, err)
	}
}

// TestProbeMediaInvalid: a file that is no video (random bytes) fails with
// ffprobe's reason, and the player says it is damaged.
func TestProbeMediaInvalid(t *testing.T) {
	if _, err := exec.LookPath(config.FfprobeExecutable()); err != nil {
		t.Skip("no ffprobe")
	}

	f := filepath.Join(t.TempDir(), "movie.avi")
	if err := os.WriteFile(
		f,
		bytes.Repeat([]byte{0x91, 0x40, 0xbe, 0x42, 0x3a, 0x6d, 0x64, 0xd1}, 4096),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	_, err := probeMedia(context.Background(), f)
	if err == nil || !strings.Contains(err.Error(), "Invalid data found") ||
		strings.Contains(err.Error(), f) {
		t.Fatalf("err: %v", err)
	}
}

// TestLosslessAudio: a lossless file the browser can't play is converted
// to FLAC for "original" (DSD brought down to 88.2 kHz), to MP3 for a
// bitrate; ffmpeg accepts the arguments and writes FLAC.
func TestLosslessAudio(t *testing.T) {
	track := playKinds["track"]

	args, _, err := ffmpegArgs(
		"/x/a.m4a",
		track,
		playProbe{ACodec: "alac", Kbps: 900},
		"original",
		0,
		"none",
		playSel{},
	)
	if j := logger.JoinStringsSep(
		args,
		" ",
	); err != nil ||
		!strings.Contains(j, "-c:a flac -ac 2 -f flac pipe:1") {
		t.Errorf("alac original: %v %s", err, j)
	}

	args, _, _ = ffmpegArgs(
		"/x/a.dsf",
		track,
		playProbe{ACodec: "dsd_lsbf"},
		"original",
		0,
		"none",
		playSel{},
	)
	if j := logger.JoinStringsSep(
		args,
		" ",
	); !strings.Contains(
		j,
		"-c:a flac -ac 2 -ar 88200 -f flac",
	) {
		t.Errorf("dsd original: %s", j)
	}

	args, _, _ = ffmpegArgs(
		"/x/a.m4a",
		track,
		playProbe{ACodec: "alac", Kbps: 900},
		"192",
		0,
		"none",
		playSel{},
	)
	if j := logger.JoinStringsSep(args, " "); !strings.Contains(j, "libmp3lame") {
		t.Errorf("alac 192: %s", j)
	}

	if args, _, _ = ffmpegArgs(
		"/x/a.mp3",
		track,
		playProbe{ACodec: "mp3"},
		"original",
		0,
		"none",
		playSel{},
	); slices.Contains(
		args,
		"flac",
	) {
		t.Errorf("mp3 as flac: %v", args)
	}

	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}

	src := filepath.Join(t.TempDir(), "a.m4a")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "sine=d=1", "-c:a", "alac", src).
		CombinedOutput(); err != nil {
		t.Skipf("no alac encoder: %s", out)
	}

	args, _, _ = ffmpegArgs(src, track, playProbe{ACodec: "alac"}, "original", 0, "none", playSel{})

	out, err := exec.Command(ffmpeg, args...).Output()
	if err != nil || !bytes.HasPrefix(out, []byte("fLaC")) {
		t.Errorf("ffmpeg: %v, %d bytes, starts %q", err, len(out), out[:min(4, len(out))])
	}
}

// TestPlayerQualityMatchesDetection: for every frame size, the player
// offers the profile of the resolution the file detection stores for the
// file (movie_files.resolution_id): a 720×300 file, 480p in the library,
// gets 480p in the player, not only 360p.
func TestPlayerQualityMatchesDetection(t *testing.T) {
	for w := 320; w <= 7680; w += 8 {
		aspectList := []float64{4.0 / 3, 16.0 / 9, 1.85, 2.0, 2.39, 2.76, 3.56}
		for aspectIndex := range aspectList {
			h := int(float64(w)/aspectList[aspectIndex] + 0.5)
			class := database.ResolutionClass(w, h)
			if class == 0 {
				continue
			}

			m := database.ParseInfo{Width: w, Height: h}
			if got := m.Parseresolution(); got != strconv.Itoa(class)+"p" {
				t.Fatalf("%d×%d: detection %s, class %d", w, h, got, class)
			}

			if !fitsVideo(
				videoProfile{Name: m.Parseresolution(), Height: class},
				videoClass(playProbe{Width: w, Height: h}),
				0,
			) {
				t.Errorf("%d×%d is %dp in the library but the player doesn't offer it", w, h, class)
			}
		}
	}

	if c := videoClass(
		playProbe{Width: 720, Height: 300},
	); !fitsVideo(videoProfile{Height: 480}, c, 0) ||
		fitsVideo(videoProfile{Height: 720}, c, 0) {
		t.Errorf("720×300: class %d", c)
	}
}
