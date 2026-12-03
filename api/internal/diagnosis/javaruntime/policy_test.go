package javaruntime

import (
	"errors"
	"testing"
	"time"
)

func TestValidateTarget(t *testing.T) {
	valid := Target{Cluster: "prod-01", Namespace: "orders", Pod: "order-api-abc123", PodUID: "uid-123", Container: "application", ContainerID: "containerd://abc123"}
	if err := ValidateTarget(valid); err != nil {
		t.Fatalf("valid target rejected: %v", err)
	}
	for _, mutate := range []func(*Target){
		func(x *Target) { x.Namespace = "../secret" },
		func(x *Target) { x.Namespace = "Orders" },
		func(x *Target) { x.Pod = "orders..0" },
		func(x *Target) { x.Pod = "pod name" },
		func(x *Target) { x.Container = "app;id" },
		func(x *Target) { x.ContainerID = "../../host" },
		func(x *Target) { x.PodUID = "uid-\\nforged" },
	} {
		x := valid
		mutate(&x)
		if !errors.Is(ValidateTarget(x), ErrInvalidTarget) {
			t.Fatalf("invalid target accepted: %+v", x)
		}
	}
}

func TestValidateCommandAllowlist(t *testing.T) {
	allowed := []CommandRequest{{Template: "jvm.dashboard"}, {Template: "jvm.info"}, {Template: "thread.top", Limit: 10}, {Template: "thread.stack", ThreadID: 42}, {Template: "method.trace", ClassName: "com.example.OrderService", MethodName: "createOrder", DurationSeconds: 20}}
	for _, c := range allowed {
		if err := ValidateCommand(c, true); err != nil {
			t.Errorf("allowed command rejected: %+v: %v", c, err)
		}
	}
	denied := []CommandRequest{{Template: "ognl", ClassName: "java.lang.Runtime"}, {Template: "shell"}, {Template: "raw"}, {Template: "heapdump"}, {Template: "thread.stack"}, {Template: "method.trace", ClassName: "bad;exec", MethodName: "x", DurationSeconds: 999}}
	for _, c := range denied {
		if !errors.Is(ValidateCommand(c, true), ErrInvalidCommand) {
			t.Errorf("unsafe command accepted: %+v", c)
		}
	}
	if !errors.Is(ValidateCommand(CommandRequest{Template: "method.trace", ClassName: "OrderService", MethodName: "createOrder", DurationSeconds: 5}, true), ErrInvalidCommand) {
		t.Fatal("class matcher must require a qualified class name")
	}
	if !errors.Is(ValidateCommand(allowed[4], false), ErrInvalidCommand) {
		t.Fatal("dynamic trace must require explicit permission")
	}
}
func TestSessionTransitionGraph(t *testing.T) {
	valid := [][2]State{{StateRequested, StateAuthorizing}, {StateAuthorizing, StateInjecting}, {StateInjecting, StateDiscoveringPID}, {StateDiscoveringPID, StateAttaching}, {StateAttaching, StateReady}, {StateReady, StatePortForwarding}, {StatePortForwarding, StateActive}, {StateActive, StateStopping}, {StateStopping, StateStopped}}
	for _, pair := range valid {
		if !CanTransition(pair[0], pair[1]) {
			t.Errorf("expected transition %s -> %s", pair[0], pair[1])
		}
	}
	invalid := [][2]State{{StateRequested, StateActive}, {StateStopped, StateActive}, {StateActive, StateInjecting}, {StateActive, StateTimedOut}, {StateAttaching, StateFailed}, {StateInjecting, StateCanceled}, {StateReady, StateStale}, {StateFailed, StateStopped}}
	for _, pair := range invalid {
		if CanTransition(pair[0], pair[1]) {
			t.Errorf("unexpected transition %s -> %s", pair[0], pair[1])
		}
	}
}
func TestValidateTTL(t *testing.T) {
	for _, v := range []time.Duration{0, time.Minute, 15 * time.Minute, 30 * time.Minute} {
		if err := ValidateTTL(v); err != nil {
			t.Errorf("valid ttl %s: %v", v, err)
		}
	}
	for _, v := range []time.Duration{time.Second, 31 * time.Minute} {
		if ValidateTTL(v) == nil {
			t.Errorf("invalid ttl accepted: %s", v)
		}
	}
}
