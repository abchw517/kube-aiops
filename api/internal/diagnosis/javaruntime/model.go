package javaruntime

import (
	"strconv"
	"time"
)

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

func (s State) Terminal() bool {
	switch s {
	case StateStopped, StateFailed, StateTimedOut, StateCanceled, StateStale:
		return true
	default:
		return false
	}
}

type Target struct {
	Cluster     string `json:"cluster"`
	Namespace   string `json:"namespace"`
	Pod         string `json:"pod"`
	PodUID      string `json:"podUid"`
	Container   string `json:"container"`
	ContainerID string `json:"containerId,omitempty"`
}

type Approval struct {
	DebugImage string    `json:"-"`
	ID         string    `json:"id"`
	Target     Target    `json:"target"`
	Requester  string    `json:"requester"`
	Reviewer   string    `json:"reviewer,omitempty"`
	Ticket     string    `json:"ticket"`
	Status     string    `json:"status"`
	ExpiresAt  time.Time `json:"expiresAt"`
}

type ImageSelection struct {
	Image          string `json:"image"`
	Revision       int64  `json:"revision"`
	PolicyRevision int64  `json:"policyRevision,omitempty"`
}

// ApprovalKey binds authorizations to the effective immutable configuration.
func (s *ImageSelection) ApprovalKey() string {
	if s == nil || s.Image == "" {
		return ""
	}
	return strconv.FormatInt(s.PolicyRevision, 10) + ":" + strconv.FormatInt(s.Revision, 10) + ":" + s.Image
}

// SessionApprovalKey also binds new approvals to the namespace's execution policy.
func (s *ImageSelection) SessionApprovalKey(settingsRevision int64) string {
	if settingsRevision == 0 {
		return s.ApprovalKey()
	}
	return "policy:" + strconv.FormatInt(settingsRevision, 10) + ":" + s.ApprovalKey()
}

// ExecutorBinding pins a managed executor's identity and destination without storing a credential.
type ExecutorBinding struct {
	Revision int64  `json:"revision"`
	Endpoint string `json:"endpointFingerprint"`
	Subject  string `json:"subject"`
}

type Session struct {
	TTLPolicy     *SessionTTLRule  `json:"ttlPolicy,omitempty"`
	Authenticated bool             `json:"authenticatedArthas,omitempty"`
	Executor      *ExecutorBinding `json:"executorBinding,omitempty"`
	BusinessScope []string         `json:"businessScope,omitempty"`
	DebugImage    *ImageSelection  `json:"debugImage,omitempty"`
	ApprovalID    string           `json:"approvalId,omitempty"`
	ID            string           `json:"id"`
	Target        Target           `json:"target"`
	State         State            `json:"state"`
	CreatedBy     string           `json:"createdBy"`
	CreatedAt     time.Time        `json:"createdAt"`
	ExpiresAt     time.Time        `json:"expiresAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
	TelnetPort    int              `json:"telnetPort,omitempty"`
	SelectedJVM   *JVMCandidate    `json:"selectedJVM,omitempty"`
	AgentCleaned  bool             `json:"agentCleaned,omitempty"`
	CleanupFrom   State            `json:"cleanupFrom,omitempty"`
	ErrorCode     string           `json:"errorCode,omitempty"`
	ErrorMessage  string           `json:"errorMessage,omitempty"`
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
