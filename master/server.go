package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"kytkin/protocol"
	"kytkin/state"
	"kytkin/wol"
)

const maxBodyBytes = 1 << 20

type sseEvent struct {
	name string
	data []byte
}

type hub struct {
	mu   sync.Mutex
	subs map[chan sseEvent]struct{}
}

func newHub() *hub {
	return &hub{subs: make(map[chan sseEvent]struct{})}
}

func (h *hub) subscribe() (<-chan sseEvent, func()) {
	ch := make(chan sseEvent, 32)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}

func (h *hub) broadcast(ev sseEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- ev:
		default: // slow subscriber; the next snapshot has the full state
		}
	}
}

type Server struct {
	mu           sync.Mutex
	machine      *state.Machine
	cfg          config
	log          *slog.Logger
	hub          *hub
	proxy        *httputil.ReverseProxy
	upstreamNil  bool
	wake         func(ctx context.Context, mac, target string) error
	inFlight     atomic.Int64
	sentTimeline uint64
	now          func() time.Time
	mock         *mockSlave
	started      bool
}

func NewServer(cfg config, logger *slog.Logger) (*Server, error) {
	if logger == nil {
		logger = slog.Default()
	}
	now := time.Now
	m := state.New(state.Config{
		IdleTimeout:        cfg.IdleTimeout,
		GraceDuration:      cfg.GraceDuration,
		ManualHoldDuration: cfg.ManualHold,
		HeartbeatTimeout:   cfg.Heartbeat,
		WakeTimeout:        cfg.WakeTimeout,
		AutoSleep:          cfg.AutoSleep,
		RouteHint:          cfg.RouteHint,
		InitialVersion:     uint64(now().UnixMilli()),
	}, now)

	s := &Server{
		machine:     m,
		cfg:         cfg,
		log:         logger,
		hub:         newHub(),
		wake:        wol.Send,
		now:         now,
		upstreamNil: cfg.UpstreamURL == "",
	}

	if cfg.UpstreamURL != "" {
		target, err := url.Parse(cfg.UpstreamURL)
		if err != nil || target.Scheme == "" || target.Host == "" {
			return nil, fmt.Errorf("KYTKIN_UPSTREAM_URL: invalid URL %q", cfg.UpstreamURL)
		}
		proxy := httputil.NewSingleHostReverseProxy(target)
		director := proxy.Director
		proxy.Director = func(req *http.Request) {
			director(req)
			req.Host = target.Host
			// Strata applies DNS-rebinding and browser-origin checks. The
			// master is a trusted server-side hop, so drop browser origins.
			req.Header.Del("Origin")
			req.Header.Del("Referer")
			if cfg.UpstreamToken != "" {
				req.Header.Set("Authorization", "Bearer "+cfg.UpstreamToken)
			}
		}
		proxy.FlushInterval = -1
		proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			s.log.Warn("upstream error", "err", err, "path", r.URL.Path)
			writeError(w, http.StatusBadGateway, "upstream_error", "Strata upstream request failed")
		}
		s.proxy = proxy
	}

	if cfg.Mock {
		s.mock = newMockSlave(cfg.IdleTimeout)
	}
	return s, nil
}

func (s *Server) Run(ctx context.Context, addr string) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		s.log.Info("master listening", "addr", addr, "mock", s.cfg.Mock, "upstream", !s.upstreamNil)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	mockDone := make(chan struct{})
	if s.mock != nil {
		go func() {
			defer close(mockDone)
			s.mock.run(ctx, s)
		}()
	} else {
		close(mockDone)
	}

	for {
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutdownCtx)
			<-mockDone
			return nil
		case err := <-errCh:
			return err
		case <-tick.C:
			s.mu.Lock()
			s.machine.Tick(s.now())
			s.mu.Unlock()
			s.publish()
		}
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.Handle("GET /api/v1/status", s.auth(http.HandlerFunc(s.handleStatus)))
	mux.Handle("GET /api/v1/events", s.auth(http.HandlerFunc(s.handleEvents)))
	mux.Handle("GET /api/v1/timeline", s.auth(http.HandlerFunc(s.handleTimeline)))
	mux.Handle("POST /api/v1/mode", s.auth(http.HandlerFunc(s.handleMode)))
	mux.Handle("POST /api/v1/power", s.auth(http.HandlerFunc(s.handlePower)))
	mux.Handle("POST /api/v1/override/cancel", s.auth(http.HandlerFunc(s.handleCancel)))
	mux.Handle("POST /internal/slave/checkin", s.auth(http.HandlerFunc(s.handleCheckin)))
	mux.Handle("/v1/", http.HandlerFunc(s.handleProxy))
	if s.cfg.DeckyDir != "" {
		mux.HandleFunc("GET /decky/plugins", s.handleDeckyPlugins)
		mux.HandleFunc("GET /decky/plugins/versions", s.handleDeckyVersions)
		mux.HandleFunc("GET /decky/kytkin-decky.zip", s.handleDeckyZip)
	}
	if s.cfg.WebDir != "" {
		mux.Handle("/", s.staticHandler())
	}
	return corsMiddleware(mux)
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := r.Header.Get("Authorization")
		token := strings.TrimPrefix(header, "Bearer ")
		if header == token || subtle.ConstantTimeCompare([]byte(token), []byte(s.cfg.Token)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid or missing bearer token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	status := s.machine.Status(s.now())
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	entries := s.machine.Timeline()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, entries)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming_unsupported", "server cannot stream events")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")

	ch, unsubscribe := s.hub.subscribe()
	defer unsubscribe()

	// Snapshot after subscribing so no event between snapshot and stream is lost.
	s.mu.Lock()
	status := s.machine.Status(s.now())
	history := s.machine.Timeline()
	s.mu.Unlock()
	statusJSON, _ := json.Marshal(status)
	fmt.Fprintf(w, "event: status\ndata: %s\n\n", statusJSON)
	historyJSON, _ := json.Marshal(history)
	fmt.Fprintf(w, "event: history\ndata: %s\n\n", historyJSON)
	flusher.Flush()

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.name, ev.data)
			flusher.Flush()
		case <-keepalive.C:
			fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

func (s *Server) handleMode(w http.ResponseWriter, r *http.Request) {
	var req protocol.ModeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Override == "" {
		req.Override = protocol.OverrideNone
	}
	s.mu.Lock()
	out, err := s.machine.RequestMode(req.Mode, req.Override, req.Reason, s.now())
	status := s.machine.Status(s.now())
	s.mu.Unlock()
	if err != nil {
		writeStateError(w, err)
		return
	}
	s.publish()
	if out.Wake {
		s.sendWake()
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handlePower(w http.ResponseWriter, r *http.Request) {
	var req protocol.PowerRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if req.Override == "" {
		req.Override = protocol.OverrideNone
	}
	s.mu.Lock()
	_, err := s.machine.RequestPower(req.Action, req.Override, req.Reason, s.now())
	status := s.machine.Status(s.now())
	s.mu.Unlock()
	if err != nil {
		writeStateError(w, err)
		return
	}
	s.publish()
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	_, err := s.machine.CancelOverride(s.now())
	status := s.machine.Status(s.now())
	s.mu.Unlock()
	if err != nil {
		writeStateError(w, err)
		return
	}
	s.publish()
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleCheckin(w http.ResponseWriter, r *http.Request) {
	var rep protocol.SlaveReport
	if !decodeBody(w, r, &rep) {
		return
	}
	s.mu.Lock()
	resp := s.machine.HandleCheckin(rep, s.now())
	s.mu.Unlock()
	s.publish()
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) mockCheckin(rep protocol.SlaveReport) protocol.CheckinResponse {
	s.mu.Lock()
	resp := s.machine.HandleCheckin(rep, s.now())
	s.mu.Unlock()
	s.publish()
	return resp
}

func (s *Server) publish() {
	s.mu.Lock()
	status := s.machine.Status(s.now())
	timeline := s.machine.Timeline()
	var fresh []protocol.TimelineEntry
	for _, e := range timeline {
		if e.ID > s.sentTimeline {
			fresh = append(fresh, e)
			s.sentTimeline = e.ID
		}
	}
	s.mu.Unlock()

	statusJSON, err := json.Marshal(status)
	if err == nil {
		s.hub.broadcast(sseEvent{name: "status", data: statusJSON})
	}
	for _, e := range fresh {
		data, err := json.Marshal(e)
		if err == nil {
			s.hub.broadcast(sseEvent{name: "timeline", data: data})
		}
	}
}

func (s *Server) sendWake() {
	if s.cfg.Mock {
		s.mu.Lock()
		s.machine.Note("wake", "Wake-on-LAN skipped in mock mode", s.now())
		s.mu.Unlock()
		s.publish()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.wake(ctx, s.cfg.SlaveMAC, s.cfg.WolTarget); err != nil {
		s.log.Warn("wake-on-lan failed", "err", err)
		s.mu.Lock()
		s.machine.NoteError("wake-on-lan failed: "+err.Error(), s.now())
		s.mu.Unlock()
	} else {
		s.mu.Lock()
		s.machine.Note("wake", "Wake-on-LAN packet sent", s.now())
		s.mu.Unlock()
	}
	s.publish()
}

func (s *Server) setInFlight(n int) {
	s.mu.Lock()
	s.machine.SetInFlightLLM(n)
	s.mu.Unlock()
	s.publish()
}

var errLLMTimeout = errors.New("timed out waiting for the machine to enter LLM mode")

func (s *Server) ensureLLM() (state.Outcome, error) {
	s.mu.Lock()
	out, err := s.machine.RequestMode(protocol.ModeLLM, protocol.OverrideNone, "OpenAI proxy request", s.now())
	s.mu.Unlock()
	if err != nil {
		return out, err
	}
	s.publish()
	return out, nil
}

func (s *Server) waitForLLM(ctx context.Context) error {
	timer := time.NewTimer(s.cfg.LLMWaitTimeout)
	defer timer.Stop()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		s.mu.Lock()
		st := s.machine.Status(s.now())
		s.mu.Unlock()
		switch st.Presence {
		case protocol.PresenceLLM:
			return nil
		case protocol.PresenceStream, protocol.PresenceDesktopActive, protocol.PresenceManualHold, protocol.PresenceGraceCountdown:
			return &state.ConflictError{Code: "conflict", Message: "Machine is in " + string(st.Presence) + "; LLM request was not started"}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return errLLMTimeout
		case <-ticker.C:
		}
	}
}

func (s *Server) handleProxy(w http.ResponseWriter, r *http.Request) {
	n := int(s.inFlight.Add(1))
	s.setInFlight(n)
	defer func() {
		s.setInFlight(int(s.inFlight.Add(-1)))
	}()

	out, err := s.ensureLLM()
	if err != nil {
		writeStateError(w, err)
		return
	}
	if out.Wake {
		s.sendWake()
	}
	if err := s.waitForLLM(r.Context()); err != nil {
		switch {
		case errors.Is(err, errLLMTimeout):
			writeError(w, http.StatusGatewayTimeout, "llm_timeout", "The machine did not become ready for LLM mode in time")
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			return
		default:
			writeStateError(w, err)
		}
		return
	}

	if s.cfg.Mock && s.upstreamNil {
		s.serveMockLLM(w, r)
		return
	}
	if s.proxy == nil {
		writeError(w, http.StatusServiceUnavailable, "upstream_unavailable", "KYTKIN_UPSTREAM_URL is not configured")
		return
	}
	s.proxy.ServeHTTP(w, r)
}

func (s *Server) serveMockLLM(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/models" || r.URL.Path == "/v1/models/" {
		writeJSON(w, http.StatusOK, map[string]any{
			"object": "list",
			"data": []map[string]any{{
				"id":       "mock",
				"object":   "model",
				"owned_by": "mock",
			}},
		})
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
	var req struct {
		Model  string `json:"model"`
		Stream bool   `json:"stream"`
	}
	_ = json.Unmarshal(body, &req)
	if req.Model == "" {
		req.Model = "mock"
	}
	if req.Stream {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		flusher, _ := w.(http.Flusher)
		chunks := []string{
			fmt.Sprintf(`{"id":"mock","object":"chat.completion.chunk","model":%q,"choices":[{"index":0,"delta":{"role":"assistant","content":"mock response"},"finish_reason":null}]}`, req.Model),
			fmt.Sprintf(`{"id":"mock","object":"chat.completion.chunk","model":%q,"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`, req.Model),
		}
		for _, c := range chunks {
			fmt.Fprintf(w, "data: %s\n\n", c)
			if flusher != nil {
				flusher.Flush()
			}
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"id":      "mock",
		"object":  "chat.completion",
		"model":   req.Model,
		"choices": []map[string]any{{"index": 0, "message": map[string]string{"role": "assistant", "content": "mock response"}, "finish_reason": "stop"}},
	})
}

func (s *Server) serveDeckyFile(w http.ResponseWriter, r *http.Request, name, contentType string) {
	path := filepath.Join(s.cfg.DeckyDir, name)
	data, err := os.ReadFile(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Server) handleDeckyPlugins(w http.ResponseWriter, r *http.Request) {
	s.serveDeckyFile(w, r, "index.json", "application/json")
}

func (s *Server) handleDeckyVersions(w http.ResponseWriter, r *http.Request) {
	s.serveDeckyFile(w, r, "versions.json", "application/json")
}

func (s *Server) handleDeckyZip(w http.ResponseWriter, r *http.Request) {
	s.serveDeckyFile(w, r, "kytkin-decky.zip", "application/zip")
}

func (s *Server) staticHandler() http.Handler {
	fs := http.FileServer(http.Dir(s.cfg.WebDir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		switch {
		case strings.HasPrefix(r.URL.Path, "/api/"), strings.HasPrefix(r.URL.Path, "/internal/"):
			http.NotFound(w, r)
			return
		}
		clean := path.Clean("/" + r.URL.Path)
		full := filepath.Join(s.cfg.WebDir, filepath.FromSlash(clean))
		if info, err := os.Stat(full); err == nil && !info.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(s.cfg.WebDir, "index.html"))
	})
}

func decodeBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func writeStateError(w http.ResponseWriter, err error) {
	var ce *state.ConflictError
	if errors.As(err, &ce) {
		writeError(w, http.StatusConflict, ce.Code, ce.Message)
		return
	}
	writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, protocol.ErrorResponse{Code: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
