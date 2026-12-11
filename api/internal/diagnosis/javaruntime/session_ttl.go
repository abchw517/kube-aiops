package javaruntime

import (
	"context"
	"errors"
	"regexp"
	"strings"
)

var ErrInvalidTTLOverride = errors.New("session TTL must match the effective policy")

type SessionTTLRule struct {
	Level       string `json:"level"`
	Environment string `json:"environment,omitempty"`
	Cluster     string `json:"cluster,omitempty"`
	Namespace   string `json:"namespace,omitempty"`
	Application string `json:"application,omitempty"`
	Minutes     int    `json:"minutes"`
	Revision    int64  `json:"revision"`
}

type SessionTTLScope struct {
	Environment string
	Application string
}

var ttlID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,252}$`)

func (r SessionTTLRule) ValidScope() bool {
	environment := ttlID.MatchString(r.Environment)
	cluster := ttlID.MatchString(r.Cluster)
	namespacedApp := ttlID.MatchString(r.Namespace) && ttlID.MatchString(r.Application)
	switch r.Level {
	case "global":
		return r.Environment == "" && r.Cluster == "" && r.Namespace == "" && r.Application == ""
	case "environment":
		return environment && r.Cluster == "" && r.Namespace == "" && r.Application == ""
	case "cluster":
		return r.Environment == "" && cluster && r.Namespace == "" && r.Application == ""
	case "application":
		return r.Environment == "" && cluster && namespacedApp
	default:
		return false
	}
}

func (r SessionTTLRule) ScopeLabel() string {
	return strings.Join(nonemptyTTLParts(r.Level, r.Environment, r.Cluster, r.Namespace, r.Application), "/")
}

func nonemptyTTLParts(parts ...string) []string {
	out := parts[:0]
	for _, part := range parts {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

type sessionTTLKey struct{}
type SessionTTLAdmission struct {
	Scope SessionTTLScope
	Rule  SessionTTLRule
}

func WithSessionTTL(ctx context.Context, scope SessionTTLScope, rule SessionTTLRule) context.Context {
	return context.WithValue(ctx, sessionTTLKey{}, SessionTTLAdmission{Scope: scope, Rule: rule})
}

func SessionTTLFromContext(ctx context.Context) (SessionTTLAdmission, bool) {
	admission, ok := ctx.Value(sessionTTLKey{}).(SessionTTLAdmission)
	return admission, ok
}
