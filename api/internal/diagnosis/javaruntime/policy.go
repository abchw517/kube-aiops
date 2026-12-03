package javaruntime

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	ErrInvalidTarget      = errors.New("invalid Java runtime target")
	ErrInvalidCommand     = errors.New("command is not allowed by Java runtime policy")
	ErrInvalidTransition  = errors.New("invalid Java runtime session state transition")
	ErrRuntimeUnavailable = errors.New("Java runtime execution adapter is not configured")
	dnsLabel              = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	containerIDPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]*://[A-Za-z0-9._-]{1,256}package javaruntime

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var (
	ErrInvalidTarget      = errors.New("invalid Java runtime target")
	ErrInvalidCommand     = errors.New("command is not allowed by Java runtime policy")
	ErrInvalidTransition  = errors.New("invalid Java runtime session state transition")
	ErrRuntimeUnavailable = errors.New("Java runtime execution adapter is not configured")
	dnsLabel              = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	)
	javaClass             = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*(\.[A-Za-z_$][A-Za-z0-9_$]*)+$`)
	javaMethod            = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]{0,127}$`)
)

const DefaultSessionTTL = 15 * time.Minute
const MaxSessionTTL = 30 * time.Minute
const MaxCommandDuration = 30

func ValidateTarget(t Target) error {
	for _, v := range []string{t.Cluster, t.Namespace, t.Container} {
		if !dnsLabel.MatchString(v) || v != strings.TrimSpace(v) {
			return ErrInvalidTarget
		}
	}
	if t.Pod != strings.ToLower(t.Pod) || t.Pod != strings.TrimSpace(t.Pod) || len(t.Pod) > 253 {
		return ErrInvalidTarget
	}
	for _, label := range strings.Split(t.Pod, ".") {
		if !dnsLabel.MatchString(label) {
			return ErrInvalidTarget
		}
	}
	if t.PodUID == "" || len(t.PodUID) > 128 || strings.ContainsAny(t.PodUID, "\r\n\x00") {
		return ErrInvalidTarget
	}
	if t.ContainerID == "" || len(t.ContainerID) > 256 || strings.ContainsAny(t.ContainerID, "\r\n\x00") {
		return ErrInvalidTarget
	}
	return nil
}

// ValidateCommand accepts named templates only. It never accepts raw Arthas, OGNL or shell text.
func ValidateCommand(c CommandRequest, allowDynamicObservation bool) error {
	switch c.Template {
	case "jvm.dashboard", "jvm.info", "thread.top", "class.search", "method.search":
	case "thread.stack":
		if c.ThreadID <= 0 {
			return ErrInvalidCommand
		}
	case "method.monitor", "method.trace":
		if !allowDynamicObservation || !javaClass.MatchString(c.ClassName) || !javaMethod.MatchString(c.MethodName) {
			return ErrInvalidCommand
		}
		if c.DurationSeconds < 1 || c.DurationSeconds > MaxCommandDuration {
			return ErrInvalidCommand
		}
		if c.Template == "method.trace" && c.ThresholdMS < 0 {
			return ErrInvalidCommand
		}
	case "heapdump", "class.redefine", "ognl", "shell", "raw":
		return ErrInvalidCommand
	default:
		return ErrInvalidCommand
	}
	if c.Limit != 0 && (c.Limit < 1 || c.Limit > 20) {
		return ErrInvalidCommand
	}
	return nil
}

func CanTransition(from, to State) bool {
	allowed := map[State]map[State]bool{
		StateRequested:      {StateAuthorizing: true, StateCanceled: true, StateFailed: true},
		StateAuthorizing:    {StateInjecting: true, StateCanceled: true, StateFailed: true},
		StateInjecting:      {StateDiscoveringPID: true, StateCanceled: true, StateFailed: true, StateTimedOut: true},
		StateDiscoveringPID: {StateAttaching: true, StateCanceled: true, StateFailed: true, StateTimedOut: true, StateStale: true},
		StateAttaching:      {StateReady: true, StateCanceled: true, StateFailed: true, StateTimedOut: true, StateStale: true},
		StateReady:          {StatePortForwarding: true, StateStopping: true, StateFailed: true, StateStale: true},
		StatePortForwarding: {StateActive: true, StateStopping: true, StateFailed: true, StateTimedOut: true, StateStale: true},
		StateActive:         {StateStopping: true, StateTimedOut: true, StateStale: true, StateFailed: true},
		StateStopping:       {StateStopped: true, StateFailed: true, StateStale: true},
	}
	return allowed[from][to]
}

func ValidateTTL(ttl time.Duration) error {
	if ttl == 0 {
		return nil
	}
	if ttl < time.Minute || ttl > MaxSessionTTL {
		return fmt.Errorf("ttl must be between 1m and %s", MaxSessionTTL)
	}
	return nil
}
