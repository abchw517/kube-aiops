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
	containerIDPattern    = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]*://[A-Za-z0-9._-]{1,256}$`)
	javaClass             = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*(\.[A-Za-z_$][A-Za-z0-9_$]*)+$`)
	javaMethod            = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]{0,127}$`)
)

const MaxActiveSessions = 16

const DefaultSessionTTL = 15 * time.Minute
const MaxSessionTTL = 30 * time.Minute
const MaxCommandDuration = 30

func ValidateTarget(t Target) error {
	for _, value := range []string{t.Cluster, t.Namespace, t.Container} {
		if !dnsLabel.MatchString(value) || value != strings.TrimSpace(value) {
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
	if !containerIDPattern.MatchString(t.ContainerID) || strings.ContainsAny(t.ContainerID, "\r\n\x00") {
		return ErrInvalidTarget
	}
	return nil
}

// ValidateCommand accepts named templates only. It never accepts raw Arthas, OGNL or shell text.
func ValidateCommand(c CommandRequest, allowDynamicObservation bool) error {
	switch c.Template {
	case "jvm.dashboard", "jvm.info", "thread.top":
	case "class.search":
		if !javaClass.MatchString(c.ClassName) {
			return ErrInvalidCommand
		}
	case "method.search":
		if !javaClass.MatchString(c.ClassName) || !javaMethod.MatchString(c.MethodName) {
			return ErrInvalidCommand
		}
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
		if c.Template == "method.trace" && (c.ThresholdMS < 0 || c.ThresholdMS > 30000) {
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

// BuildArthasCommand converts a validated structured request into one fixed
// Arthas CLI command. No request field is interpreted as shell or OGNL source.
func BuildArthasCommand(c CommandRequest, allowDynamicObservation bool) (string, error) {
	if err := ValidateCommand(c, allowDynamicObservation); err != nil {
		return "", err
	}
	switch c.Template {
	case "jvm.dashboard":
		return "dashboard -n 1", nil
	case "jvm.info":
		return "jvm", nil
	case "thread.top":
		limit := c.Limit
		if limit == 0 {
			limit = 10
		}
		return fmt.Sprintf("thread -n %d", limit), nil
	case "thread.stack":
		return fmt.Sprintf("thread %d", c.ThreadID), nil
	case "class.search":
		return "sc -d " + c.ClassName, nil
	case "method.search":
		return "sm " + c.ClassName + " " + c.MethodName, nil
	case "method.monitor":
		cycles := (c.DurationSeconds + 4) / 5
		if cycles < 1 {
			cycles = 1
		}
		if cycles > 6 {
			cycles = 6
		}
		return fmt.Sprintf("monitor -c %d %s %s", cycles, c.ClassName, c.MethodName), nil
	case "method.trace":
		return fmt.Sprintf("trace -n 1 %s %s '#cost > %d'", c.ClassName, c.MethodName, c.ThresholdMS), nil
	default:
		return "", ErrInvalidCommand
	}
}

func CanTransition(from, to State) bool {
	allowed := map[State]map[State]bool{
		StateRequested:      {StateAuthorizing: true, StateCanceled: true, StateFailed: true, StateTimedOut: true},
		StateAuthorizing:    {StateInjecting: true, StateCanceled: true, StateFailed: true, StateTimedOut: true},
		StateInjecting:      {StateDiscoveringPID: true, StateStopping: true},
		StateDiscoveringPID: {StateAttaching: true, StateStopping: true},
		StateAttaching:      {StateReady: true, StateStopping: true},
		StateReady:          {StateActive: true, StatePortForwarding: true, StateStopping: true},
		StatePortForwarding: {StateActive: true, StateStopping: true},
		StateActive:         {StateStopping: true},
		StateStopping:       {StateCanceled: true, StateStopped: true, StateFailed: true, StateTimedOut: true, StateStale: true},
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
