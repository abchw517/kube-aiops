package javaruntime

import "time"

type State string

const (
	StateRequested      State = "REQUESTED"
	StateAuthorizing    State = "AUTHORIZING"
	StateInjecting      State = "INJECTING"
	StateDiscoveringPID State = "DISCOVERING_PID"
	StateAttaching      State = "ATTACHING"
	StateReady          State = "ARTHAS_READY"
	StatePortForwarding State = "PORT_FORWARDING"
	StateActive         State = "ACTIVE"
	StateStopping       State = "STOPPING"
	StateStopped        State = "STOPPED"
	StateFailed         State = "FAILED"
	StateTimedOut       State = "TIMED_OUT"
	StateCanceled       State = "CANCELED"
	StateStale          State = "STALE"
)

type Target struct {
	Cluster     string `json:"cluster"`
	Namespace   string `json:"namespace"`
	Pod         string `json:"pod"`
	PodUID      string `json:"podUid"`
	Container   string `json:"container"`
	ContainerID string `json:"containerId,omitempty"`
}

type Session struct {
	ID           string    `json:"id"`
	Target       Target    `json:"target"`
	State        State     `json:"state"`
	CreatedBy    string    `json:"createdBy"`
	CreatedAt    time.Time `json:"createdAt"`
	ExpiresAt    time.Time `json:"expiresAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	TelnetPort   int       `json:"telnetPort,omitempty"`
	ErrorCode    string    `json:"errorCode,omitempty"`
	ErrorMessage string    `json:"errorMessage,omitempty"`
}

type CommandRequest struct {
	Template        string `json:"template"`
	ClassName       string `json:"className,omitempty"`
	MethodName      string `json:"methodName,omitempty"`
	ThreadID        int64  `json:"threadId,omitempty"`
	Limit           int    `json:"limit,omitempty"`
	ThresholdMS     int    `json:"thresholdMs,omitempty"`
	DurationSeconds int    `json:"durationSeconds,omitempty"`
}

type Evidence struct {
	ID          string    `json:"id"`
	SessionID   string    `json:"sessionId"`
	Type        string    `json:"type"`
	Template    string    `json:"template"`
	Content     string    `json:"content"`
	Digest      string    `json:"digest"`
	ObservedAt  time.Time `json:"observedAt"`
	CollectedAt time.Time `json:"collectedAt"`
}
