package main

import (
	"os"
	"path/filepath"
	"sort"

	"kytkin/protocol"
	"kytkin/servicespec"
)

type mockNode struct {
	order    []string
	services map[string]*protocol.ServiceStatus
}

func newMockNode(cfg config) *mockNode {
	m := &mockNode{services: make(map[string]*protocol.ServiceStatus)}
	entries, _ := os.ReadDir(cfg.CatalogDir)
	for _, e := range entries {
		if !e.IsDir() || !servicespec.ValidateName(e.Name()) {
			continue
		}
		dir := filepath.Join(cfg.CatalogDir, e.Name())
		meta, compose, err := servicespec.Load(dir)
		if err != nil {
			continue
		}
		envBytes, _ := os.ReadFile(filepath.Join(dir, ".env.defaults"))
		m.order = append(m.order, e.Name())
		m.services[e.Name()] = &protocol.ServiceStatus{
			Name: e.Name(), Title: firstNonEmpty(meta.Title, e.Name()),
			Description: meta.Description, Icon: meta.Icon, Version: meta.Version,
			Installed: true, Enabled: false, State: "stopped",
			Compose: string(compose), Env: string(envBytes), Endpoints: toProtocolEndpoints(meta),
		}
	}
	sort.Strings(m.order)
	return m
}

func toProtocolEndpoints(meta servicespec.Metadata) []protocol.Endpoint {
	out := make([]protocol.Endpoint, 0, len(meta.Endpoints))
	for _, ep := range meta.Endpoints {
		out = append(out, protocol.Endpoint{Label: ep.Label, URL: ep.URL})
	}
	return out
}

func (m *mockNode) servicesSnapshot() []protocol.ServiceStatus {
	out := make([]protocol.ServiceStatus, 0, len(m.order))
	for _, name := range m.order {
		if svc := m.services[name]; svc != nil {
			out = append(out, *svc)
		}
	}
	return out
}

func (m *mockNode) exec(cmd protocol.Command) protocol.CommandResult {
	res := protocol.CommandResult{ID: cmd.ID, OK: true}
	svc := m.services[cmd.Name]
	switch cmd.Type {
	case "power":
		res.Output = "mock power " + cmd.Name
	case "list":
	case "install":
		if svc == nil {
			return protocol.CommandResult{ID: cmd.ID, Error: "service not in mock catalog"}
		}
		svc.Installed = true
		svc.Enabled = false
		svc.State = "stopped"
	case "uninstall":
		if svc != nil {
			svc.Installed = false
			svc.Enabled = false
			svc.State = "stopped"
		}
	case "start":
		if svc == nil {
			return protocol.CommandResult{ID: cmd.ID, Error: "service not found"}
		}
		svc.Enabled = true
		svc.State = "running"
		svc.Health = "healthy"
	case "stop":
		if svc != nil {
			svc.Enabled = false
			svc.State = "stopped"
			svc.Health = ""
		}
	case "restart":
		if svc != nil {
			svc.State = "running"
			svc.Health = "healthy"
		}
	case "epic-login-link":
		if cmd.Name != "stream" {
			return protocol.CommandResult{ID: cmd.ID, Error: "only supported for the stream service"}
		}
		res.Output = "https://www.epicgames.com/id/login"
	case "epic-login-complete":
		if cmd.Name != "stream" {
			return protocol.CommandResult{ID: cmd.ID, Error: "only supported for the stream service"}
		}
		res.Output = "Epic login completed"
	case "kill-wolf-apps":
		if cmd.Name != "stream" {
			return protocol.CommandResult{ID: cmd.ID, Error: "only supported for the stream service"}
		}
		res.Output = "Removed 0 Wolf app container(s)"
	case "save":
		if svc == nil {
			return protocol.CommandResult{ID: cmd.ID, Error: "service not found"}
		}
		if _, err := servicespec.Parse([]byte(cmd.Compose)); err != nil {
			return protocol.CommandResult{ID: cmd.ID, Error: err.Error()}
		}
		svc.Compose = cmd.Compose
		svc.Env = cmd.Env
	case "create":
		if svc != nil {
			return protocol.CommandResult{ID: cmd.ID, Error: "service already exists"}
		}
		if _, err := servicespec.Parse([]byte(cmd.Compose)); err != nil {
			return protocol.CommandResult{ID: cmd.ID, Error: err.Error()}
		}
		m.order = append(m.order, cmd.Name)
		sort.Strings(m.order)
		m.services[cmd.Name] = &protocol.ServiceStatus{
			Name: cmd.Name, Title: cmd.Name, Installed: true, State: "stopped",
			Compose: cmd.Compose, Env: cmd.Env,
		}
	default:
		return protocol.CommandResult{ID: cmd.ID, Error: "unknown command " + cmd.Type}
	}
	return res
}
