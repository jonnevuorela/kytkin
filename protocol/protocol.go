// Package protocol holds the wire types shared by the master, the slave
// agent and the clients.
package protocol

import "time"

// Mode is the resource owner of the gaming machine.
type Mode string

const (
	ModeDesktop Mode = "DESKTOP"
	ModeStream  Mode = "STREAM"
	ModeLLM     Mode = "LLM"
	ModeSleep   Mode = "SLEEP"
)

// Presence is the externally visible state of the gaming machine.
type Presence string

const (
	PresenceSleep          Presence = "SLEEP"
	PresenceWaking         Presence = "WAKING"
	PresenceDesktopActive  Presence = "DESKTOP_ACTIVE"
	PresenceDesktopIdle    Presence = "DESKTOP_IDLE"
	PresenceStream         Presence = "STREAM"
	PresenceLLM            Presence = "LLM"
	PresenceGraceCountdown Presence = "GRACE_COUNTDOWN"
	PresenceManualHold     Presence = "MANUAL_HOLD"
	PresenceOffline        Presence = "OFFLINE"
	PresenceError          Presence = "ERROR"
)

// Override is the force level of a state change request.
type Override string

const (
	OverrideNone  Override = "none"
	OverrideGrace Override = "grace"
	OverrideHard  Override = "hard"
)

// PowerAction is a requested power transition.
type PowerAction string

const (
	PowerNone     PowerAction = "none"
	PowerSuspend  PowerAction = "suspend"
	PowerPoweroff PowerAction = "poweroff"
	PowerReboot   PowerAction = "reboot"
)

// Phase is a coarse progress marker reported by the slave while a
// transition is running. The UI uses it to show what is being done.
type Phase string

const (
	PhaseWolSent          Phase = "wol-sent"
	PhaseHostBooting      Phase = "host-booting"
	PhaseUnloadingDesktop Phase = "unloading-desktop"
	PhaseStartingWolf     Phase = "starting-wolf"
	PhaseStartingStrata   Phase = "starting-strata"
	PhaseStoppingStream   Phase = "stopping-stream"
	PhaseStoppingStrata   Phase = "stopping-strata"
	PhaseSuspending       Phase = "suspending"
	PhasePoweroff         Phase = "powering-off"
	PhaseRebooting        Phase = "rebooting"
)

// Inhibitor explains why the desktop is not considered idle.
type Inhibitor struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

// Status is the snapshot returned by GET /api/v1/status and pushed over SSE.
type Status struct {
	Presence        Presence    `json:"presence"`
	DesiredMode     Mode        `json:"desired_mode"`
	StateVersion    uint64      `json:"state_version"`
	LastSeen        *time.Time  `json:"last_seen,omitempty"`
	LastInputAgeS   *float64    `json:"last_input_age_s,omitempty"`
	Inhibitors      []Inhibitor `json:"inhibitors"`
	InFlightLLM     int         `json:"in_flight_llm"`
	GraceRemainingS *float64    `json:"grace_remaining_s,omitempty"`
	GraceTotalS     *float64    `json:"grace_total_s,omitempty"`
	GraceDeadline   *time.Time  `json:"grace_deadline,omitempty"`
	GraceTarget     Mode        `json:"grace_target,omitempty"`
	ManualHoldUntil *time.Time  `json:"manual_hold_until,omitempty"`
	LastError       string      `json:"last_error,omitempty"`
	WolfReady       bool        `json:"wolf_ready"`
	StrataReady     bool        `json:"strata_ready"`
	Phase           Phase       `json:"phase,omitempty"`
	PendingPower    PowerAction `json:"pending_power,omitempty"`
	RouteHint       string      `json:"route_hint,omitempty"`
}

// ModeRequest is the body of POST /api/v1/mode.
type ModeRequest struct {
	Mode     Mode     `json:"mode"`
	Override Override `json:"override"`
	Reason   string   `json:"reason,omitempty"`
}

// PowerRequest is the body of POST /api/v1/power.
type PowerRequest struct {
	Action   PowerAction `json:"action"`
	Override Override    `json:"override"`
	Reason   string      `json:"reason,omitempty"`
}

// SlaveReport is posted by the slave to POST /internal/slave/checkin.
type SlaveReport struct {
	Mode            Mode        `json:"mode"`
	AppliedVersion  uint64      `json:"applied_version"`
	LastInputAgeS   float64     `json:"last_input_age_s"`
	DesktopIdle     bool        `json:"desktop_idle"`
	Inhibitors      []Inhibitor `json:"inhibitors"`
	WolfReady       bool        `json:"wolf_ready"`
	StrataReady     bool        `json:"strata_ready"`
	Phase           Phase       `json:"phase,omitempty"`
	CancelOverride  bool        `json:"cancel_override,omitempty"`
	EscapeRequested bool        `json:"escape_requested,omitempty"`
	Error           string      `json:"error,omitempty"`
}

// CheckinResponse tells the slave what the master wants it to do.
type CheckinResponse struct {
	DesiredMode  Mode        `json:"desired_mode"`
	Override     Override    `json:"override"`
	StateVersion uint64      `json:"state_version"`
	Deadline     *time.Time  `json:"deadline,omitempty"`
	PowerAction  PowerAction `json:"power_action,omitempty"`
	GraceTarget  Mode        `json:"grace_target,omitempty"`
	InFlightLLM  int         `json:"in_flight_llm"`
}

// TimelineEntry is one line in the control plane event log.
type TimelineEntry struct {
	ID       uint64    `json:"id"`
	Time     time.Time `json:"time"`
	Kind     string    `json:"kind"`
	Presence Presence  `json:"presence,omitempty"`
	Message  string    `json:"message"`
}

// ErrorResponse is returned for every non-2xx API response.
type ErrorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}
