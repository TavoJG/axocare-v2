package camera

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TavoJG/axocare-v2/internal/store"
)

func setup(t *testing.T) (*Server, *time.Time) {
	t.Helper()
	c := Defaults()
	c.Directory = t.TempDir()
	db, err := store.Open(filepath.Join(t.TempDir(), "budget.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s := New(c, db)
	now := time.Now()
	s.Now = func() time.Time { return now }
	return s, &now
}
func req(s *Server, method, path, origin, peer string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.RemoteAddr = peer
	r.Header.Set("Origin", origin)
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}
func TestSessionAdmissionOriginAndHardExpiry(t *testing.T) {
	s, now := setup(t)
	if w := req(s, "POST", base+"/session", "https://other.example", "192.0.2.1:1", nil); w.Code != 403 {
		t.Fatal("cross-origin admission")
	}
	var first *http.Cookie
	for i, peer := range []string{"192.0.2.1:1", "192.0.2.2:1", "192.0.2.3:1", "192.0.2.4:1", "192.0.2.5:1"} {
		w := req(s, "POST", base+"/session", s.Config.Origin, peer, nil)
		if w.Code != 200 {
			t.Fatal(w.Body)
		}
		if i == 0 {
			first = w.Result().Cookies()[0]
		}
	}
	if !first.HttpOnly || !first.Secure || first.Path != base || first.SameSite != http.SameSiteStrictMode {
		t.Fatal("insecure capability cookie")
	}
	if w := req(s, "POST", base+"/session", s.Config.Origin, "192.0.2.6:1", nil); w.Code != 429 {
		t.Fatal("sixth viewer admitted")
	}
	var before, after Session
	w := req(s, "POST", base+"/session", s.Config.Origin, "192.0.2.1:1", first)
	json.Unmarshal(w.Body.Bytes(), &before)
	*now = now.Add(15 * time.Second)
	w = req(s, "PATCH", base+"/session", s.Config.Origin, "192.0.2.1:1", first)
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	json.Unmarshal(w.Body.Bytes(), &after)
	if before.Hard != after.Hard || !after.Lease.After(before.Lease) {
		t.Fatal("lease changed hard expiry or failed renewal")
	}
	*now = now.Add(5 * time.Minute)
	if w := req(s, "PATCH", base+"/session", s.Config.Origin, "192.0.2.1:1", first); w.Code != 410 {
		t.Fatal("hard-expired session renewed")
	}
}
func TestMediaAuthorizationCurrentGenerationBudgetAndRestart(t *testing.T) {
	s, now := setup(t)
	s.Config.MonthlyBytes = 8
	w := req(s, "POST", base+"/session", s.Config.Origin, "192.0.2.1:1", nil)
	cookie := w.Result().Cookies()[0]
	gen := strings.Repeat("a", 32)
	s.generation = gen
	s.running = true
	last := *now
	s.last = &last
	dir := filepath.Join(s.Config.Directory, gen)
	os.Mkdir(dir, 0700)
	segment := gen + "-1.ts"
	os.WriteFile(filepath.Join(dir, segment), []byte("test"), 0600)
	if w := req(s, "GET", base+"/live/"+segment, "", "192.0.2.1:1", nil); w.Code != 401 {
		t.Fatal("media without capability")
	}
	if w := req(s, "GET", base+"/live/"+strings.Repeat("b", 32)+"-1.ts", "", "192.0.2.1:1", cookie); w.Code != 404 {
		t.Fatal("old generation served")
	}
	for i := 0; i < 2; i++ {
		w = req(s, "GET", base+"/live/"+segment, "", "192.0.2.1:1", cookie)
		if w.Code != 200 || w.Body.String() != "test" {
			t.Fatalf("media: %d %s", w.Code, w.Body)
		}
	}
	if w := req(s, "GET", base+"/live/"+segment, "", "192.0.2.1:1", cookie); w.Code != 429 {
		t.Fatal("budget overrun")
	}
	restarted := New(s.Config, s.Store)
	if err := restarted.reserve(context.Background(), 1, *now); err == nil {
		t.Fatal("restart reset persistent budget")
	}
	if err := restarted.reserve(context.Background(), 1, now.AddDate(0, 1, 0)); err != nil {
		t.Fatal("new month did not reset budget")
	}
	*now = now.Add(6 * time.Second)
	s.exhausted = false
	if w := req(s, "GET", base+"/live/"+segment, "", "192.0.2.1:1", cookie); w.Code != 503 {
		t.Fatal("stale video presented as live")
	}
}
func TestConfigurationAndCaptureArguments(t *testing.T) {
	c := Defaults()
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	args := strings.Join(Args(c, strings.Repeat("a", 32)), " ")
	for _, part := range []string{"video4linux2", "640x480", "-framerate 5", "-threads 1", "delete_segments+temp_file", "-hls_list_size 3"} {
		if !strings.Contains(args, part) {
			t.Fatalf("missing %s", part)
		}
	}
	c.Codec = "copy"
	if c.Validate() == nil {
		t.Fatal("unverified native H264 accepted")
	}
	c.InputFormat = "h264"
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Listen = "0.0.0.0:8081"
	if c.Validate() == nil {
		t.Fatal("public camera listener accepted")
	}
}
func TestSupervisorIsIdleWithoutDemandAndReapsCapture(t *testing.T) {
	s, _ := setup(t)
	s.Now = nil
	executable := filepath.Join(t.TempDir(), "fake-ffmpeg")
	script := `#!/bin/sh
for output do :; done
dir=${output%/*}
gen=${dir##*/}
printf 'segment' > "$dir/$gen-000000000.ts"
printf '#EXTM3U\n#EXTINF:2,\n%s-000000000.ts\n' "$gen" > "$output"
while :; do sleep 1; touch "$dir/$gen-000000000.ts"; done
`
	if err := os.WriteFile(executable, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	s.Config.FFmpeg = executable
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("capture not reaped")
		}
	}()
	time.Sleep(1100 * time.Millisecond)
	s.mu.Lock()
	running := s.running
	s.mu.Unlock()
	if running {
		t.Fatal("idle server opened camera")
	}
	w := req(s, "POST", base+"/session", s.Config.Origin, "192.0.2.1:1", nil)
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		live := s.running && s.last != nil
		s.mu.Unlock()
		if live {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("viewer demand did not start shared capture")
}

func TestRealFFmpegProducesHLSFromSyntheticInput(t *testing.T) {
	executable, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("FFmpeg integration requires the optional local binary")
	}
	c := Defaults()
	c.Directory = t.TempDir()
	generation := strings.Repeat("c", 32)
	if err = os.Mkdir(filepath.Join(c.Directory, generation), 0700); err != nil {
		t.Fatal(err)
	}
	args := Args(c, generation)
	start := 0
	for i, arg := range args {
		if arg == "-an" {
			start = i
			break
		}
	}
	synthetic := []string{"-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=size=640x480:rate=5", "-t", "6"}
	synthetic = append(synthetic, args[start:]...)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, executable, synthetic...).CombinedOutput(); err != nil {
		t.Fatalf("synthetic HLS encoding: %v %s", err, output)
	}
	playlist, err := os.ReadFile(filepath.Join(c.Directory, generation, "index.m3u8"))
	if err != nil || !strings.Contains(string(playlist), "#EXTM3U") {
		t.Fatalf("invalid HLS playlist: %v", err)
	}
	last, size, err := scan(filepath.Join(c.Directory, generation))
	if err != nil || last == nil || size > maxMedia {
		t.Fatalf("invalid live media: %d %v", size, err)
	}
}
