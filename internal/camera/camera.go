// Package camera supervises one on-demand USB capture and bounded anonymous HLS delivery.
package camera

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/TavoJG/axocare-v2/internal/model"
	"github.com/TavoJG/axocare-v2/internal/store"
)

const base = "/api/v1/camera"
const maxMedia = 32 << 20

var segmentPattern = regexp.MustCompile(`^[0-9a-f]{32}-[0-9]+\.ts$`)

type Session struct {
	ID       string    `json:"session_id"`
	Lease    time.Time `json:"lease_expires_at"`
	Hard     time.Time `json:"hard_expires_at"`
	Playlist string    `json:"playlist_url"`
	rateAt   time.Time
	requests int
	renewAt  time.Time
	renewals int
}
type admission struct {
	at    time.Time
	count int
}
type Server struct {
	Config                     Config
	Store                      *store.Store
	Now                        func() time.Time
	mu                         sync.Mutex
	sessions                   map[string]*Session
	clients                    map[string]admission
	generation                 string
	last                       *time.Time
	lastDemand                 time.Time
	running, failed, exhausted bool
	month                      string
	media                      chan struct{}
}

func New(c Config, s *store.Store) *Server {
	return &Server{Config: c, Store: s, sessions: map[string]*Session{}, clients: map[string]admission{}, media: make(chan struct{}, 10)}
}
func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}
func respond(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func failure(w http.ResponseWriter, code int, reason string) {
	if code == 429 {
		w.Header().Set("Retry-After", "15")
	}
	respond(w, code, model.APIError{Code: reason, Message: http.StatusText(code), RequestID: model.ID()})
}
func (s *Server) expire(now time.Time) {
	for token, v := range s.sessions {
		if !now.Before(v.Lease) || !now.Before(v.Hard) {
			delete(s.sessions, token)
		}
	}
	month := now.UTC().Format("2006-01")
	if month != s.month {
		s.exhausted = false
		s.month = month
	}
}
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+base+"/status", s.status)
	mux.HandleFunc("POST "+base+"/session", s.session)
	mux.HandleFunc("PATCH "+base+"/session", s.session)
	mux.HandleFunc("DELETE "+base+"/session", s.session)
	mux.HandleFunc("GET "+base+"/live/index.m3u8", s.playlist)
	mux.HandleFunc("GET "+base+"/live/{segment}", s.segment)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		mux.ServeHTTP(w, r)
	})
}
func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(s.now())
	state := "idle"
	if s.exhausted {
		state = "budget_exhausted"
	} else if s.failed {
		state = "unavailable"
	} else if s.running {
		state = "starting"
		if s.last != nil && s.now().Sub(*s.last) <= 5*time.Second {
			state = "live"
		}
	}
	respond(w, 200, map[string]any{"state": state, "viewers": len(s.sessions), "last_received_at": s.last})
}
func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != s.Config.Origin {
		failure(w, 403, "same_origin_required")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.expire(now)
	token := ""
	if cookie, err := r.Cookie("camera_view"); err == nil {
		token = cookie.Value
	}
	current := s.sessions[token]
	if r.Method == http.MethodDelete {
		delete(s.sessions, token)
		http.SetCookie(w, &http.Cookie{Name: "camera_view", Value: "", Path: base, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
		w.WriteHeader(204)
		return
	}
	if r.Method == http.MethodPatch {
		if current == nil {
			failure(w, 410, "viewing_expired")
			return
		}
		if now.Sub(current.renewAt) >= time.Minute {
			current.renewAt = now
			current.renewals = 0
		}
		if current.renewals >= 6 {
			failure(w, 429, "renewal_limit")
			return
		}
		current.renewals++
		current.Lease = minTime(now.Add(30*time.Second), current.Hard)
		respond(w, 200, current)
		return
	}
	if current != nil {
		respond(w, 200, current)
		return
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		failure(w, 400, "invalid_peer")
		return
	}
	for key, v := range s.clients {
		if now.Sub(v.at) >= time.Minute {
			delete(s.clients, key)
		}
	}
	// Only the loopback reverse proxy may supply a canonical client address.
	if net.ParseIP(host).IsLoopback() {
		if ip := net.ParseIP(r.Header.Get("X-Real-IP")); ip != nil {
			host = ip.String()
		}
	}
	rate := s.clients[host]
	if rate.at.IsZero() {
		rate.at = now
	}
	if rate.count >= 3 || len(s.clients) >= 4096 {
		failure(w, 429, "session_rate_limit")
		return
	}
	rate.count++
	s.clients[host] = rate
	if len(s.sessions) >= 5 {
		failure(w, 429, "viewer_limit")
		return
	}
	if s.exhausted {
		failure(w, 503, "camera_budget_exhausted")
		return
	}
	token = model.ID()
	current = &Session{ID: model.ID(), Lease: now.Add(30 * time.Second), Hard: now.Add(5 * time.Minute), Playlist: base + "/live/index.m3u8"}
	s.sessions[token] = current
	s.lastDemand = now
	http.SetCookie(w, &http.Cookie{Name: "camera_view", Value: token, Path: base, MaxAge: 300, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	respond(w, 200, current)
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.expire(now)
	cookie, err := r.Cookie("camera_view")
	if err != nil {
		failure(w, 401, "viewing_required")
		return "", false
	}
	v := s.sessions[cookie.Value]
	if v == nil {
		failure(w, 410, "viewing_expired")
		return "", false
	}
	if now.Sub(v.rateAt) >= time.Second {
		v.rateAt = now
		v.requests = 0
	}
	if v.requests >= 10 {
		failure(w, 429, "media_rate_limit")
		return "", false
	}
	v.requests++
	if s.exhausted {
		failure(w, 429, "camera_budget_exhausted")
		return "", false
	}
	if !s.running || s.last == nil || now.Sub(*s.last) > 5*time.Second {
		w.Header().Set("Retry-After", "2")
		failure(w, 503, "camera_starting")
		return "", false
	}
	return s.generation, true
}
func (s *Server) reserve(ctx context.Context, n int64, now time.Time) error {
	tx, err := s.Store.Database().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	month := now.UTC().Format("2006-01")
	if _, err = tx.ExecContext(ctx, `INSERT INTO camera_usage(month,bytes) VALUES(?,0) ON CONFLICT DO NOTHING`, month); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `UPDATE camera_usage SET bytes=bytes+? WHERE month=? AND bytes+?<=?`, n, month, n, s.Config.MonthlyBytes)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return errors.New("camera budget exhausted")
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM camera_usage WHERE month<?`, now.UTC().AddDate(-1, 0, 0).Format("2006-01")); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Server) serveMedia(w http.ResponseWriter, r *http.Request, name, kind, generation string, max int64) {
	select {
	case s.media <- struct{}{}:
		defer func() { <-s.media }()
	default:
		failure(w, 429, "media_concurrency_limit")
		return
	}
	path := filepath.Join(s.Config.Directory, generation, name)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > max || info.Size() == 0 {
		failure(w, 404, "media_unavailable")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		failure(w, 404, "media_unavailable")
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil || int64(len(raw)) > max {
		failure(w, 503, "media_unavailable")
		return
	}
	reserveCtx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	if err = s.reserve(reserveCtx, int64(len(raw)), s.now()); err != nil {
		s.mu.Lock()
		s.exhausted = true
		s.mu.Unlock()
		failure(w, 429, "camera_budget_unavailable")
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Length", fmt.Sprint(len(raw)))
	_, _ = w.Write(raw)
}
func (s *Server) playlist(w http.ResponseWriter, r *http.Request) {
	generation, ok := s.authorize(w, r)
	if !ok {
		return
	}
	s.serveMedia(w, r, "index.m3u8", "application/vnd.apple.mpegurl", generation, 64<<10)
}
func (s *Server) segment(w http.ResponseWriter, r *http.Request) {
	generation, ok := s.authorize(w, r)
	if !ok {
		return
	}
	name := r.PathValue("segment")
	if !segmentPattern.MatchString(name) || !strings.HasPrefix(name, generation+"-") {
		failure(w, 404, "media_unavailable")
		return
	}
	s.serveMedia(w, r, name, "video/mp2t", generation, 1<<20)
}

func Args(c Config, generation string) []string {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-f", "video4linux2", "-framerate", "5", "-video_size", "640x480"}
	if c.InputFormat != "" {
		args = append(args, "-input_format", c.InputFormat)
	}
	args = append(args, "-i", c.Device, "-an", "-c:v", c.Codec)
	if c.Codec != "copy" {
		args = append(args, "-threads", "1", "-pix_fmt", "yuv420p", "-r", "5", "-g", "10", "-b:v", "500k", "-maxrate", "500k", "-bufsize", "1000k")
		if c.Codec == "libx264" {
			args = append(args, "-preset", "ultrafast", "-tune", "zerolatency", "-sc_threshold", "0")
		}
	}
	return append(args, "-f", "hls", "-hls_time", "2", "-hls_list_size", "3", "-hls_delete_threshold", "1", "-hls_flags", "delete_segments+temp_file+omit_endlist", "-hls_segment_filename", filepath.Join(c.Directory, generation, generation+"-%09d.ts"), filepath.Join(c.Directory, generation, "index.m3u8"))
}

// Run owns child lifetime; HTTP clients only create bounded demand, never processes.
func (s *Server) Run(ctx context.Context) error {
	if err := s.Config.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(s.Config.Directory, 0700); err != nil {
		return err
	}
	// Refuse to traverse a symlinked runtime root. systemd provisions this dedicated directory.
	info, err := os.Lstat(s.Config.Directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("invalid camera runtime directory")
	}
	entries, err := os.ReadDir(s.Config.Directory)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(entry.Name()) {
			if err = os.RemoveAll(filepath.Join(s.Config.Directory, entry.Name())); err != nil {
				return err
			}
		}
	}
	var cancel context.CancelFunc
	var done chan error
	var generation string
	var started, retry time.Time
	stop := func() {
		if cancel != nil {
			cancel()
			<-done
			cancel = nil
			_ = os.RemoveAll(filepath.Join(s.Config.Directory, generation))
		}
		s.mu.Lock()
		s.running = false
		s.last = nil
		s.mu.Unlock()
	}
	defer stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		now := s.now()
		checkCtx, stopCheck := context.WithTimeout(ctx, time.Second)
		var used int64
		budgetErr := s.Store.Database().QueryRowContext(checkCtx, `SELECT COALESCE((SELECT bytes FROM camera_usage WHERE month=?),0)`, now.UTC().Format("2006-01")).Scan(&used)
		stopCheck()
		s.mu.Lock()
		s.expire(now)
		if budgetErr != nil || used >= s.Config.MonthlyBytes {
			s.exhausted = true
		}
		demand := len(s.sessions) > 0
		if demand {
			s.lastDemand = now
		}
		wanted := !s.exhausted && (demand || now.Sub(s.lastDemand) < 15*time.Second)
		s.mu.Unlock()
		if cancel != nil {
			exited := false
			select {
			case <-done:
				cancel()
				cancel = nil
				exited = true
			default:
			}
			last, bytes, err := scan(filepath.Join(s.Config.Directory, generation))
			if !wanted || exited || err != nil || bytes > maxMedia || last != nil && now.Sub(*last) > 5*time.Second || last == nil && now.Sub(started) > 10*time.Second {
				stop()
				_ = os.RemoveAll(filepath.Join(s.Config.Directory, generation))
				retry = now.Add(2 * time.Second)
				s.mu.Lock()
				s.failed = wanted
				s.mu.Unlock()
			} else {
				s.mu.Lock()
				s.last = last
				s.mu.Unlock()
			}
		}
		if cancel == nil && wanted && !now.Before(retry) {
			generation = strings.ReplaceAll(model.ID(), "-", "")
			if err := os.Mkdir(filepath.Join(s.Config.Directory, generation), 0700); err != nil {
				return err
			}
			child, cancelChild := context.WithCancel(ctx)
			command := exec.CommandContext(child, s.Config.FFmpeg, Args(s.Config, generation)...)
			command.Stderr = os.Stderr
			if err := command.Start(); err != nil {
				cancelChild()
				_ = os.RemoveAll(filepath.Join(s.Config.Directory, generation))
				retry = now.Add(5 * time.Second)
				s.mu.Lock()
				s.failed = true
				s.mu.Unlock()
				continue
			}
			cancel = cancelChild
			done = make(chan error, 1)
			go func(ch chan error, cmd *exec.Cmd) { ch <- cmd.Wait() }(done, command)
			started = now
			s.mu.Lock()
			s.generation = generation
			s.last = nil
			s.running = true
			s.failed = false
			s.mu.Unlock()
		}
	}
}
func scan(dir string) (*time.Time, int64, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, err
	}
	var latest *time.Time
	var bytes int64
	for _, entry := range entries {
		info, e := entry.Info()
		if e != nil {
			return nil, bytes, e
		}
		bytes += info.Size()
		if segmentPattern.MatchString(entry.Name()) && info.Size() > 0 {
			t := info.ModTime().UTC()
			if latest == nil || t.After(*latest) {
				latest = &t
			}
		}
	}
	return latest, bytes, nil
}
