// Package protocol holds the wire types shared by Kytkin Hub, Node and clients.
package protocol

import "time"

// Presence describes the power state of the managed machine.
type Presence string

const (
	PresenceOnline  Presence = "ONLINE"
	PresenceWaking  Presence = "WAKING"
	PresenceSleep   Presence = "SLEEP"
	PresenceOffline Presence = "OFFLINE"
)

// PowerAction is a remote power command. Wake is handled by the Hub with
// Wake-on-LAN; the others are executed by the Node.
type PowerAction string

const (
	ActionSuspend  PowerAction = "suspend"
	ActionReboot   PowerAction = "reboot"
	ActionPoweroff PowerAction = "poweroff"
	ActionWake     PowerAction = "wake"
)

// Inhibitor explains why Kytkin is keeping the machine awake.
type Inhibitor struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

// Endpoint is a link or copyable value shown on a service card.
// URL is set for links. Value is set for copyable text such as an address.
type Endpoint struct {
	Label string `json:"label"`
	URL   string `json:"url,omitempty"`
	Value string `json:"value,omitempty"`
}

// NodeAddress is one non-loopback IPv4 address reported by the Node.
type NodeAddress struct {
	Interface string `json:"interface,omitempty"`
	Address   string `json:"address"`
	Kind      string `json:"kind,omitempty"`
}

// ServiceStatus is the Node's view of one installed service.
type ServiceStatus struct {
	Name        string     `json:"name"`
	Title       string     `json:"title,omitempty"`
	Description string     `json:"description,omitempty"`
	Icon        string     `json:"icon,omitempty"`
	Version     string     `json:"version,omitempty"`
	Installed   bool       `json:"installed"`
	Enabled     bool       `json:"enabled"`
	State       string     `json:"state"`
	Health      string     `json:"health,omitempty"`
	Error       string     `json:"error,omitempty"`
	Compose     string     `json:"compose,omitempty"`
	Env         string     `json:"env,omitempty"`
	Endpoints   []Endpoint `json:"endpoints,omitempty"`
}

// Input describes one configurable value of a service package.
type Input struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Type        string `json:"type,omitempty"`
	Default     string `json:"default,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// CatalogEntry is a service package available in the Store.
type CatalogEntry struct {
	Name        string   `json:"name"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	Version     string   `json:"version,omitempty"`
	Inputs      []Input  `json:"inputs,omitempty"`
	Requires    []string `json:"requires,omitempty"`
	Installed   bool     `json:"installed"`
}

// Command is queued by the Hub and executed by the Node on its next check-in.
type Command struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Name    string `json:"name,omitempty"`
	Compose string `json:"compose,omitempty"`
	Env     string `json:"env,omitempty"`
	URL     string `json:"url,omitempty"`
}

// CommandResult is returned by the Node on the next check-in.
type CommandResult struct {
	ID     string `json:"id"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	Output string `json:"output,omitempty"`
}

// NodeReport is posted by the Node to POST /internal/node/checkin.
type NodeReport struct {
	Version        string          `json:"version"`
	Hostname       string          `json:"hostname,omitempty"`
	MAC            string          `json:"mac,omitempty"`
	Addresses      []NodeAddress   `json:"addresses,omitempty"`
	Services       []ServiceStatus `json:"services"`
	Inhibitors     []Inhibitor     `json:"inhibitors"`
	CommandResults []CommandResult `json:"command_results,omitempty"`
	LastError      string          `json:"last_error,omitempty"`
}

// CheckinResponse tells the Node what to do next.
type CheckinResponse struct {
	StateVersion uint64    `json:"state_version"`
	Commands     []Command `json:"commands,omitempty"`
}

// Status is returned by GET /api/v1/status and pushed over SSE.
type Status struct {
	Presence      Presence        `json:"presence"`
	StateVersion  uint64          `json:"state_version"`
	LastSeen      *time.Time      `json:"last_seen,omitempty"`
	LastError     string          `json:"last_error,omitempty"`
	Inhibitors    []Inhibitor     `json:"inhibitors"`
	Services      []ServiceStatus `json:"services"`
	Phase         string          `json:"phase,omitempty"`
	RouteHint     string          `json:"route_hint,omitempty"`
	WakeDeadline  *time.Time      `json:"wake_deadline,omitempty"`
	NodeMAC       string          `json:"node_mac,omitempty"`
	NodeHostname  string          `json:"node_hostname,omitempty"`
	NodeAddresses []NodeAddress   `json:"node_addresses,omitempty"`
	HubVersion    string          `json:"hub_version,omitempty"`
	NodeVersion   string          `json:"node_version,omitempty"`
}

// UpdateStatus reports the latest available release and which components can
// be updated. It is returned by GET /api/v1/update.
type UpdateStatus struct {
	HubVersion          string     `json:"hub_version"`
	NodeVersion         string     `json:"node_version,omitempty"`
	LatestVersion       string     `json:"latest_version,omitempty"`
	HubUpdateAvailable  bool       `json:"hub_update_available"`
	NodeUpdateAvailable bool       `json:"node_update_available"`
	ReleaseURL          string     `json:"release_url,omitempty"`
	CheckedAt           *time.Time `json:"checked_at,omitempty"`
	Error               string     `json:"error,omitempty"`
	HubUpdateCommand    string     `json:"hub_update_command,omitempty"`
	NodeUpdateCommand   string     `json:"node_update_command,omitempty"`
}

// PowerRequest is the body of POST /api/v1/power.
type PowerRequest struct {
	Action PowerAction `json:"action"`
	Reason string      `json:"reason,omitempty"`
}

// EpicLoginLinkResponse is returned by POST /api/v1/services/{name}/epic-login/link.
type EpicLoginLinkResponse struct {
	URL string `json:"url"`
}

// URLActionRequest is used for service actions that accept a callback URL.
type URLActionRequest struct {
	URL string `json:"url"`
}

// ActionResponse is returned by service actions that report a short result.
type ActionResponse struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

// SaveServiceRequest is the body of PUT /api/v1/services/{name} and
// POST /api/v1/services. Name is only read when creating a service.
type SaveServiceRequest struct {
	Name    string `json:"name,omitempty"`
	Compose string `json:"compose"`
	Env     string `json:"env"`
}

// TimelineEntry is one line in the Hub event log.
type TimelineEntry struct {
	ID      uint64    `json:"id"`
	Time    time.Time `json:"time"`
	Kind    string    `json:"kind"`
	Message string    `json:"message"`
}

// ErrorResponse is returned for every non-2xx API response.
type ErrorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
