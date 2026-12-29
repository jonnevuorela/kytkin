package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"kytkin/protocol"
	"kytkin/servicespec"
	"kytkin/wol"
)

const maxBodyBytes = 2 << 20

type sseEvent struct {
	name string
	data []byte
}

type sseHub struct {
	mu   sync.Mutex
	subs map[chan sseEvent]struct{}
}

func newSSEHub() *sseHub { return &sseHub{subs: make(map[chan sseEvent]struct{})} }

func (h *sseHub) subscribe() (<-chan sseEvent, func()) {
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

func (h *sseHub) broadcast(ev sseEvent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

type pendingCommand struct {
	cmd    protocol.Command
	sent   bool
	result chan protocol.CommandResult
}

type Server struct {
	mu            sync.Mutex
	cfg           config
	log           *slog.Logger
	sse           *sseHub
	wake          func(context.Context, string, string) error
	now           func() time.Time
	version       uint64
	cmdSeq        atomic.Uint64
	pending       map[string]*pendingCommand
	events        []protocol.TimelineEntry
	eventSeq      uint64
	sentEventID   uint64
	presence      protocol.Presence
	lastSeen      time.Time
	wakeDeadline  time.Time
	lastPower     protocol.PowerAction
	phase         string
	lastError     string
	nodeVersion   string
	nodeMAC       string
	nodeHostname  string
	nodeAddresses []protocol.NodeAddress
	services      []protocol.ServiceStatus
	inhibitors    []protocol.Inhibitor
	mock          *mockNode
	updater       *updateChecker
}

func NewServer(cfg config, logger *slog.Logger) (*Server, error) {
	if logger == nil {
		logger = slog.Default()
	}
	s := &Server{
		cfg:      cfg,
		log:      logger,
		sse:      newSSEHub(),
		wake:     wol.Send,
		now:      time.Now,
		pending:  make(map[string]*pendingCommand),
		presence: protocol.PresenceOffline,
		version:  uint64(time.Now().UnixMilli()),
	}
	if data, err := os.ReadFile(s.learnedMACPath()); err == nil {
		if mac := strings.TrimSpace(string(data)); mac != "" {
			if _, err := net.ParseMAC(mac); err == nil {
				s.nodeMAC = mac
			}
		}
	}
	if cfg.Mock {
		s.mock = newMockNode(cfg)
		s.presence = protocol.PresenceOnline
		s.lastSeen = time.Now()
		s.services = s.mock.servicesSnapshot()
		s.addEvent("state", "Mock Node connected")
	}
	if cfg.UpdateCheck && !cfg.Mock && cfg.Version != "" && cfg.Version != "dev" {
		s.updater = newUpdateChecker(cfg)
	}
	return s, nil
}

func (s *Server) learnedMACPath() string {
	if s.cfg.StateDir == "" {
		return ""
	}
	return filepath.Join(s.cfg.StateDir, "node-mac")
}

func (s *Server) effectiveMACLocked() string {
	if s.cfg.NodeMAC != "" {
		return s.cfg.NodeMAC
	}
	return s.nodeMAC
}

func (s *Server) rememberMACLocked(mac string) {
	mac = strings.TrimSpace(mac)
	if mac == "" {
		return
	}
	if _, err := net.ParseMAC(mac); err != nil {
		return
	}
	if strings.EqualFold(mac, s.nodeMAC) {
		return
	}
	s.nodeMAC = mac
	path := s.learnedMACPath()
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		s.log.Warn("cannot create state directory", "err", err)
		return
	}
	if err := os.WriteFile(path, []byte(mac+"\n"), 0644); err != nil {
		s.log.Warn("cannot save learned Node MAC", "err", err)
		return
	}
	s.log.Info("learned Node MAC", "mac", mac)
}

func (s *Server) Run(ctx context.Context, addr string) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		s.log.Info("kytkin hub listening", "addr", addr, "mock", s.cfg.Mock)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		errCh <- nil
	}()

	if s.updater != nil {
		go func() {
			checkCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			_ = s.updater.refresh(checkCtx)
			cancel()
			interval := s.cfg.UpdateInterval
			if interval <= 0 {
				interval = 12 * time.Hour
			}
			updateTick := time.NewTicker(interval)
			defer updateTick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-updateTick.C:
					c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
					_ = s.updater.refresh(c)
					cancel()
				}
			}
		}()
	}

	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = srv.Shutdown(shutdownCtx)
			return nil
		case err := <-errCh:
			return err
		case <-tick.C:
			if s.cfg.Mock && s.mock != nil {
				s.mu.Lock()
				s.services = s.mock.servicesSnapshot()
				s.version = s.nextVersionLocked()
				s.mu.Unlock()
				s.publish()
				continue
			}
			s.mu.Lock()
			changed := s.checkTimeoutsLocked()
			s.mu.Unlock()
			if changed {
				s.publish()
			}
		}
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.Handle("GET /api/v1/status", s.auth(http.HandlerFunc(s.handleStatus)))
	mux.Handle("GET /api/v1/events", s.auth(http.HandlerFunc(s.handleEvents)))
	mux.Handle("GET /api/v1/timeline", s.auth(http.HandlerFunc(s.handleTimeline)))
	mux.Handle("GET /api/v1/store", s.auth(http.HandlerFunc(s.handleStore)))
	mux.Handle("GET /api/v1/update", s.auth(http.HandlerFunc(s.handleUpdate)))
	mux.Handle("POST /api/v1/power", s.auth(http.HandlerFunc(s.handlePower)))
	mux.Handle("POST /api/v1/services", s.auth(http.HandlerFunc(s.handleCreateService)))
	mux.Handle("PUT /api/v1/services/{name}", s.auth(http.HandlerFunc(s.handleSaveService)))
	mux.Handle("DELETE /api/v1/services/{name}", s.auth(http.HandlerFunc(s.handleUninstallService)))
	mux.Handle("POST /api/v1/services/{name}/{action}", s.auth(http.HandlerFunc(s.handleServiceAction)))
	mux.Handle("POST /api/v1/services/{name}/epic-login/link", s.auth(http.HandlerFunc(s.handleEpicLoginLink)))
	mux.Handle("POST /api/v1/services/{name}/epic-login/complete", s.auth(http.HandlerFunc(s.handleEpicLoginComplete)))
	mux.Handle("POST /api/v1/services/{name}/kill-apps", s.auth(http.HandlerFunc(s.handleKillWolfApps)))
	mux.Handle("POST /api/v1/store/{name}/install", s.auth(http.HandlerFunc(s.handleInstallService)))
	mux.Handle("POST /internal/node/checkin", s.auth(http.HandlerFunc(s.handleCheckin)))
	if s.cfg.WebDir != "" {
		mux.Handle("/", s.staticHandler())
	}
	return corsMiddleware(mux)
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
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

func (s *Server) nextVersionLocked() uint64 {
	v := uint64(s.now().UnixMilli())
	if v <= s.version {
		v = s.version + 1
	}
	return v
}

func (s *Server) addEventLocked(kind, message string) {
	s.eventSeq++
	s.events = append(s.events, protocol.TimelineEntry{
		ID: s.eventSeq, Time: s.now(), Kind: kind, Message: message,
	})
	if len(s.events) > 200 {
		s.events = s.events[len(s.events)-200:]
	}
}

func (s *Server) addEvent(kind, message string) {
	s.mu.Lock()
	s.addEventLocked(kind, message)
	s.mu.Unlock()
}

func (s *Server) checkTimeoutsLocked() bool {
	if s.lastSeen.IsZero() {
		return false
	}
	age := s.now().Sub(s.lastSeen)
	if s.presence == protocol.PresenceWaking && !s.wakeDeadline.IsZero() && s.now().After(s.wakeDeadline) {
		s.presence = protocol.PresenceOffline
		s.wakeDeadline = time.Time{}
		s.phase = ""
		s.lastError = "Node did not wake up in time"
		s.addEventLocked("error", s.lastError)
		return true
	}
	if age < s.cfg.Heartbeat {
		return false
	}
	if s.presence != protocol.PresenceOffline && s.presence != protocol.PresenceSleep && s.presence != protocol.PresenceWaking {
		switch s.lastPower {
		case protocol.ActionSuspend:
			s.presence = protocol.PresenceSleep
		default:
			s.presence = protocol.PresenceOffline
		}
		s.phase = ""
		s.addEventLocked("state", "Node heartbeat lost; machine is "+string(s.presence))
		return true
	}
	return false
}

func (s *Server) statusLocked() protocol.Status {
	st := protocol.Status{
		Presence:      s.presence,
		StateVersion:  s.version,
		LastError:     s.lastError,
		Phase:         s.phase,
		RouteHint:     s.cfg.RouteHint,
		NodeMAC:       s.effectiveMACLocked(),
		NodeHostname:  s.nodeHostname,
		NodeAddresses: append([]protocol.NodeAddress(nil), s.nodeAddresses...),
		HubVersion:    s.cfg.Version,
		NodeVersion:   s.nodeVersion,
		Inhibitors:    append([]protocol.Inhibitor(nil), s.inhibitors...),
		Services:      s.servicesWithIconsLocked(),
	}
	if st.Inhibitors == nil {
		st.Inhibitors = []protocol.Inhibitor{}
	}
	if st.Services == nil {
		st.Services = []protocol.ServiceStatus{}
	}
	if !s.lastSeen.IsZero() {
		t := s.lastSeen
		st.LastSeen = &t
	}
	if !s.wakeDeadline.IsZero() && s.presence == protocol.PresenceWaking {
		t := s.wakeDeadline
		st.WakeDeadline = &t
	}
	return st
}

func (s *Server) servicesWithIconsLocked() []protocol.ServiceStatus {
	out := append([]protocol.ServiceStatus(nil), s.services...)
	catalog := s.loadCatalog()
	for i := range out {
		if entry, ok := catalog[out[i].Name]; ok && entry.icon != "" {
			out[i].Icon = entry.icon
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (s *Server) catalogEntries() []protocol.CatalogEntry {
	s.mu.Lock()
	installed := make(map[string]bool, len(s.services))
	for _, svc := range s.services {
		if svc.Installed {
			installed[svc.Name] = true
		}
	}
	s.mu.Unlock()
	return s.catalogEntriesWith(installed)
}

func (s *Server) catalogEntriesWith(installed map[string]bool) []protocol.CatalogEntry {
	cat := s.loadCatalog()
	names := make([]string, 0, len(cat))
	for name := range cat {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]protocol.CatalogEntry, 0, len(names))
	for _, name := range names {
		meta := cat[name].meta
		entry := protocol.CatalogEntry{
			Name:        name,
			Title:       firstNonEmpty(meta.Title, name),
			Description: meta.Description,
			Icon:        cat[name].icon,
			Version:     meta.Version,
			Requires:    meta.Requires,
			Installed:   installed[name],
		}
		for _, in := range meta.Inputs {
			entry.Inputs = append(entry.Inputs, protocol.Input{
				Key: in.Key, Label: in.Label, Description: in.Description,
				Type: in.Type, Default: in.Default, Required: in.Required,
			})
		}
		out = append(out, entry)
	}
	return out
}

type catalogItem struct {
	meta servicespec.Metadata
	icon string
}

func (s *Server) loadCatalog() map[string]catalogItem {
	out := make(map[string]catalogItem)
	if s.cfg.CatalogDir == "" {
		return out
	}
	entries, err := os.ReadDir(s.cfg.CatalogDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() || !servicespec.ValidateName(e.Name()) {
			continue
		}
		dir := filepath.Join(s.cfg.CatalogDir, e.Name())
		meta, _, err := servicespec.Load(dir)
		if err != nil {
			continue
		}
		out[e.Name()] = catalogItem{meta: meta, icon: servicespec.IconURI(dir, meta)}
	}
	return out
}

func (s *Server) publish() {
	s.mu.Lock()
	status := s.statusLocked()
	var fresh []protocol.TimelineEntry
	for _, ev := range s.events {
		if ev.ID > s.sentEventID {
			fresh = append(fresh, ev)
			s.sentEventID = ev.ID
		}
	}
	s.mu.Unlock()
	if data, err := json.Marshal(status); err == nil {
		s.sse.broadcast(sseEvent{name: "status", data: data})
	}
	for _, ev := range fresh {
		if data, err := json.Marshal(ev); err == nil {
			s.sse.broadcast(sseEvent{name: "timeline", data: data})
		}
	}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	st := s.statusLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleTimeline(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	events := append([]protocol.TimelineEntry(nil), s.events...)
	s.mu.Unlock()
	if events == nil {
		events = []protocol.TimelineEntry{}
	}
	writeJSON(w, http.StatusOK, events)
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

	ch, unsubscribe := s.sse.subscribe()
	defer unsubscribe()

	s.mu.Lock()
	status := s.statusLocked()
	history := append([]protocol.TimelineEntry(nil), s.events...)
	s.mu.Unlock()
	if history == nil {
		history = []protocol.TimelineEntry{}
	}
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

func (s *Server) handleStore(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.catalogEntries())
}

func (s *Server) handlePower(w http.ResponseWriter, r *http.Request) {
	var req protocol.PowerRequest
	if !decodeBody(w, r, &req) {
		return
	}
	switch req.Action {
	case protocol.ActionWake:
		s.handleWake(w, r)
	case protocol.ActionSuspend, protocol.ActionReboot, protocol.ActionPoweroff:
		s.mu.Lock()
		if s.presence != protocol.PresenceOnline {
			s.mu.Unlock()
			writeError(w, http.StatusConflict, "node_offline", "The Node is not online")
			return
		}
		cmd := protocol.Command{Type: "power", Name: string(req.Action)}
		s.queueLocked(cmd, false)
		s.lastPower = req.Action
		s.phase = "power-" + string(req.Action)
		s.addEventLocked("power", "Requested "+string(req.Action))
		st := s.statusLocked()
		s.mu.Unlock()
		s.publish()
		writeJSON(w, http.StatusOK, st)
	default:
		writeError(w, http.StatusBadRequest, "invalid_action", "action must be wake, suspend, reboot or poweroff")
	}
}

func (s *Server) handleWake(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	if s.presence == protocol.PresenceOnline {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, "node_online", "The Node is already online")
		return
	}
	mac := s.effectiveMACLocked()
	if mac == "" {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, "node_mac_unknown", "Node MAC is not known yet. Wait for the Node's first check-in or set KYTKIN_NODE_MAC in /etc/kytkin/hub.env.")
		return
	}
	s.presence = protocol.PresenceWaking
	s.wakeDeadline = s.now().Add(s.cfg.WakeTimeout)
	s.phase = "waking-up"
	s.lastError = ""
	s.lastPower = protocol.ActionWake
	s.addEventLocked("power", "Wake-on-LAN sent to "+mac)
	st := s.statusLocked()
	s.mu.Unlock()
	if s.cfg.Mock && s.mock != nil {
		s.mu.Lock()
		s.presence = protocol.PresenceOnline
		s.lastSeen = s.now()
		s.wakeDeadline = time.Time{}
		s.phase = ""
		s.addEventLocked("state", "Mock Node woke up")
		st = s.statusLocked()
		s.mu.Unlock()
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := s.wake(ctx, mac, s.cfg.WolTarget)
		cancel()
		if err != nil {
			s.log.Warn("wake-on-lan failed", "err", err)
			s.mu.Lock()
			s.presence = protocol.PresenceOffline
			s.wakeDeadline = time.Time{}
			s.phase = ""
			s.lastError = "Wake-on-LAN failed: " + err.Error()
			s.addEventLocked("error", s.lastError)
			st = s.statusLocked()
			s.mu.Unlock()
		}
	}
	s.publish()
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleCheckin(w http.ResponseWriter, r *http.Request) {
	var rep protocol.NodeReport
	if !decodeBody(w, r, &rep) {
		return
	}
	commands := s.acceptReport(rep)
	s.publish()
	writeJSON(w, http.StatusOK, protocol.CheckinResponse{
		StateVersion: s.currentVersion(),
		Commands:     commands,
	})
}

func (s *Server) currentVersion() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version
}

func (s *Server) acceptReport(rep protocol.NodeReport) []protocol.Command {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, res := range rep.CommandResults {
		p, ok := s.pending[res.ID]
		if !ok {
			continue
		}
		if !res.OK {
			msg := fmt.Sprintf("%s %s failed: %s", p.cmd.Type, p.cmd.Name, res.Error)
			s.addEventLocked("error", msg)
		} else if p.cmd.Type == "power" {
			s.addEventLocked("power", fmt.Sprintf("Power action %s accepted by Node", p.cmd.Name))
		} else if p.cmd.Type == "epic-login-complete" {
			s.addEventLocked("service", "Epic login completed")
		} else if p.cmd.Type == "kill-wolf-apps" && strings.TrimSpace(res.Output) != "" {
			s.addEventLocked("service", strings.TrimSpace(res.Output))
		}
		select {
		case p.result <- res:
		default:
		}
		delete(s.pending, res.ID)
	}
	wasOffline := s.presence != protocol.PresenceOnline
	s.lastSeen = s.now()
	s.presence = protocol.PresenceOnline
	s.wakeDeadline = time.Time{}
	s.phase = ""
	s.lastError = rep.LastError
	s.nodeVersion = rep.Version
	if rep.Hostname != "" {
		s.nodeHostname = rep.Hostname
	}
	if rep.Addresses != nil {
		s.nodeAddresses = append([]protocol.NodeAddress(nil), rep.Addresses...)
	}
	s.rememberMACLocked(rep.MAC)
	s.services = append([]protocol.ServiceStatus(nil), rep.Services...)
	s.inhibitors = append([]protocol.Inhibitor(nil), rep.Inhibitors...)
	if wasOffline {
		s.addEventLocked("state", "Node online")
	}
	s.version = s.nextVersionLocked()
	var commands []protocol.Command
	for _, p := range s.pending {
		if p.sent {
			continue
		}
		p.sent = true
		commands = append(commands, p.cmd)
	}
	return commands
}

func (s *Server) queueLocked(cmd protocol.Command, wait bool) *pendingCommand {
	cmd.ID = fmt.Sprintf("cmd-%d", s.cmdSeq.Add(1))
	p := &pendingCommand{cmd: cmd}
	if wait {
		p.result = make(chan protocol.CommandResult, 1)
	}
	s.pending[cmd.ID] = p
	return p
}

func (s *Server) dispatchCommand(cmd protocol.Command, wait time.Duration) (protocol.CommandResult, error) {
	s.mu.Lock()
	if s.cfg.Mock && s.mock != nil {
		s.mu.Unlock()
		res := s.mock.exec(cmd)
		s.mu.Lock()
		s.services = s.mock.servicesSnapshot()
		s.version = s.nextVersionLocked()
		if !res.OK {
			s.addEventLocked("error", fmt.Sprintf("%s %s failed: %s", cmd.Type, cmd.Name, res.Error))
		}
		s.mu.Unlock()
		s.publish()
		return res, nil
	}
	if s.presence != protocol.PresenceOnline {
		s.mu.Unlock()
		return protocol.CommandResult{}, errors.New("node is offline")
	}
	p := s.queueLocked(cmd, true)
	label := cmd.Type
	switch cmd.Type {
	case "epic-login-link":
		label = "Epic login link"
	case "epic-login-complete":
		label = "Epic login"
	case "kill-wolf-apps":
		label = "Kill Wolf apps"
	}
	s.addEventLocked("service", fmt.Sprintf("%s %s", label, cmd.Name))
	id := p.cmd.ID
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case res := <-p.result:
		s.publish()
		return res, nil
	case <-timer.C:
		return protocol.CommandResult{}, errors.New("timed out waiting for Node")
	}
}

func (s *Server) handleServiceAction(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	action := r.PathValue("action")
	if !servicespec.ValidateName(name) {
		writeError(w, http.StatusBadRequest, "invalid_name", "invalid service name")
		return
	}
	if action != "start" && action != "stop" && action != "restart" {
		writeError(w, http.StatusBadRequest, "invalid_action", "action must be start, stop or restart")
		return
	}
	res, err := s.dispatchCommand(protocol.Command{Type: action, Name: name}, 20*time.Second)
	s.finishCommand(w, res, err)
}

func (s *Server) handleEpicLoginLink(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !servicespec.ValidateName(name) {
		writeError(w, http.StatusBadRequest, "invalid_name", "invalid service name")
		return
	}
	res, err := s.dispatchCommand(protocol.Command{Type: "epic-login-link", Name: name}, 15*time.Second)
	if !s.writeCommandFailure(w, res, err) {
		return
	}
	writeJSON(w, http.StatusOK, protocol.EpicLoginLinkResponse{URL: strings.TrimSpace(res.Output)})
}

func (s *Server) handleEpicLoginComplete(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !servicespec.ValidateName(name) {
		writeError(w, http.StatusBadRequest, "invalid_name", "invalid service name")
		return
	}
	var req protocol.URLActionRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.URL) == "" {
		writeError(w, http.StatusBadRequest, "invalid_url", "callback URL is required")
		return
	}
	res, err := s.dispatchCommand(protocol.Command{Type: "epic-login-complete", Name: name, URL: req.URL}, 20*time.Second)
	if !s.writeCommandFailure(w, res, err) {
		return
	}
	writeJSON(w, http.StatusOK, protocol.ActionResponse{OK: true, Message: strings.TrimSpace(res.Output)})
}

func (s *Server) handleKillWolfApps(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !servicespec.ValidateName(name) {
		writeError(w, http.StatusBadRequest, "invalid_name", "invalid service name")
		return
	}
	res, err := s.dispatchCommand(protocol.Command{Type: "kill-wolf-apps", Name: name}, 30*time.Second)
	if !s.writeCommandFailure(w, res, err) {
		return
	}
	writeJSON(w, http.StatusOK, protocol.ActionResponse{OK: true, Message: strings.TrimSpace(res.Output)})
}

func (s *Server) handleSaveService(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !servicespec.ValidateName(name) {
		writeError(w, http.StatusBadRequest, "invalid_name", "invalid service name")
		return
	}
	var req protocol.SaveServiceRequest
	if !decodeBody(w, r, &req) {
		return
	}
	res, err := s.dispatchCommand(protocol.Command{Type: "save", Name: name, Compose: req.Compose, Env: req.Env}, 20*time.Second)
	s.finishCommand(w, res, err)
}

func (s *Server) handleCreateService(w http.ResponseWriter, r *http.Request) {
	var req protocol.SaveServiceRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if !servicespec.ValidateName(req.Name) {
		writeError(w, http.StatusBadRequest, "invalid_name", "name must contain lowercase letters, digits, - or _")
		return
	}
	res, err := s.dispatchCommand(protocol.Command{Type: "create", Name: req.Name, Compose: req.Compose, Env: req.Env}, 20*time.Second)
	s.finishCommand(w, res, err)
}

func (s *Server) handleUninstallService(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !servicespec.ValidateName(name) {
		writeError(w, http.StatusBadRequest, "invalid_name", "invalid service name")
		return
	}
	res, err := s.dispatchCommand(protocol.Command{Type: "uninstall", Name: name}, 20*time.Second)
	s.finishCommand(w, res, err)
}

func (s *Server) handleInstallService(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !servicespec.ValidateName(name) {
		writeError(w, http.StatusBadRequest, "invalid_name", "invalid service name")
		return
	}
	res, err := s.dispatchCommand(protocol.Command{Type: "install", Name: name}, 30*time.Second)
	s.finishCommand(w, res, err)
}

func (s *Server) writeCommandFailure(w http.ResponseWriter, res protocol.CommandResult, err error) bool {
	if err != nil {
		status := http.StatusGatewayTimeout
		if strings.Contains(err.Error(), "offline") {
			status = http.StatusConflict
		}
		writeError(w, status, "command_failed", err.Error())
		return false
	}
	if !res.OK {
		msg := res.Error
		if res.Output != "" {
			msg += ": " + strings.TrimSpace(res.Output)
		}
		writeError(w, http.StatusUnprocessableEntity, "command_failed", msg)
		return false
	}
	return true
}

func (s *Server) finishCommand(w http.ResponseWriter, res protocol.CommandResult, err error) {
	if !s.writeCommandFailure(w, res, err) {
		return
	}
	s.mu.Lock()
	st := s.statusLocked()
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, st)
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

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, protocol.ErrorResponse{Code: code, Message: message})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
