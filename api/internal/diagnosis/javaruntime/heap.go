package javaruntime

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/kubernetes"
)

const DefaultHeapPath = "/tmp/dump.hprof"

var (
	heapPath               = regexp.MustCompile(`^/(?:[A-Za-z0-9_-][A-Za-z0-9._-]*/)*[A-Za-z0-9_-][A-Za-z0-9._-]*\.hprof$`)
	fileToken              = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	ErrHeapUnavailable     = errors.New("heap snapshot unavailable")
	ErrHeapRunnerMissing   = errors.New("heap snapshot helper missing")
	ErrHeapPathUnavailable = errors.New("heap snapshot output path unavailable")
)

type HeapSnapshot struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"`
	Live      bool      `json:"live"`
	State     string    `json:"state"`
	CreatedAt time.Time `json:"createdAt"`
	Size      int64     `json:"size,omitempty"`
	ErrorCode string    `json:"errorCode,omitempty"`
	Token     string    `json:"-"`
}

func ValidHeapPath(path string) bool {
	return len(path) <= 240 && heapPath.MatchString(path)
}

func ConsoleCommand(input string) (string, error) {
	command := strings.Join(strings.Fields(input), " ")
	switch command {
	case "jvm", "memory", "dashboard -n 1", "thread -n 3":
		return command, nil
	default:
		return "", ErrInvalidCommand
	}
}

type heapRuntime interface {
	captureHeap(context.Context, Session, JVMCandidate, HeapSnapshot) (int64, string, error)
	readHeap(context.Context, Session, JVMCandidate, HeapSnapshot, io.Writer) error
	runConsole(context.Context, Session, JVMCandidate, string) (string, error)
}

func (o *Orchestrator) CaptureHeap(ctx context.Context, id, actor string, file HeapSnapshot) (int64, string, error) {
	if !ValidHeapPath(file.Path) {
		return 0, "", ErrHeapPathUnavailable
	}
	var size int64
	var token string
	err := o.withActiveCommand(ctx, id, actor, 145*time.Second, func(ctx context.Context, s Session, w *sessionWorker, selected JVMCandidate) error {
		runtime, ok := w.runtime.(heapRuntime)
		if !ok || !s.Authenticated {
			return ErrHeapRunnerMissing
		}
		var err error
		size, token, err = runtime.captureHeap(ctx, s, selected, file)
		return err
	})
	return size, token, err
}

func (o *Orchestrator) ReadHeap(ctx context.Context, id, actor string, file HeapSnapshot, out io.Writer) error {
	if !ValidHeapPath(file.Path) || file.Size <= 0 || !fileToken.MatchString(file.Token) {
		return ErrHeapUnavailable
	}
	return o.withActiveCommand(ctx, id, actor, 5*time.Minute, func(ctx context.Context, s Session, w *sessionWorker, selected JVMCandidate) error {
		runtime, ok := w.runtime.(heapRuntime)
		if !ok || !s.Authenticated {
			return ErrHeapRunnerMissing
		}
		return runtime.readHeap(ctx, s, selected, file, out)
	})
}

func (o *Orchestrator) RunConsole(ctx context.Context, id, actor, input string) (string, error) {
	command, err := ConsoleCommand(input)
	if err != nil {
		return "", err
	}
	var output string
	err = o.withActiveCommand(ctx, id, actor, 15*time.Second, func(ctx context.Context, s Session, w *sessionWorker, selected JVMCandidate) error {
		runtime, ok := w.runtime.(heapRuntime)
		if !ok || !s.Authenticated {
			return ErrRuntimeUnavailable
		}
		var err error
		output, err = runtime.runConsole(ctx, s, selected, command)
		return err
	})
	return output, err
}

func (r KubernetesRuntime) captureHeap(ctx context.Context, s Session, selected JVMCandidate, file HeapSnapshot) (int64, string, error) {
	name := "arthas-" + s.ID
	transport := r.arthasTransport(s)
	if err := transport.verifyCandidate(ctx, s, name, selected); err != nil {
		return 0, "", err
	}
	t := s.Target
	if err := r.Client.JavaHeapFile(ctx, t.Namespace, t.Pod, name, selected.PID, selected.StartTimeTicks, "prepare", file.Path, "", io.Discard); err != nil {
		if errors.Is(err, kubernetes.ErrJavaHeapHelperMissing) {
			return 0, "", ErrHeapRunnerMissing
		}
		return 0, "", ErrHeapPathUnavailable
	}
	command := "heapdump " + file.Path
	if file.Live {
		command = "heapdump --live " + file.Path
	}
	output, err := transport.executeBuilt(ctx, s, name, command, 120)
	if err != nil || !strings.Contains(output, "Heap dump file created") {
		return 0, "", ErrHeapUnavailable
	}
	if err := transport.verifyCandidate(ctx, s, name, selected); err != nil {
		return 0, "", err
	}
	meta := &boundedDiscoveryWriter{limit: 256}
	if err := r.Client.JavaHeapFile(ctx, t.Namespace, t.Pod, name, selected.PID, selected.StartTimeTicks, "stat", file.Path, "", meta); err != nil || meta.failed {
		return 0, "", ErrHeapUnavailable
	}
	fields := strings.Fields(meta.buffer.String())
	if len(fields) != 2 || !fileToken.MatchString(fields[1]) {
		return 0, "", ErrHeapUnavailable
	}
	size, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil || size <= 0 {
		return 0, "", ErrHeapUnavailable
	}
	return size, fields[1], nil
}

func (r KubernetesRuntime) readHeap(ctx context.Context, s Session, selected JVMCandidate, file HeapSnapshot, out io.Writer) error {
	name := "arthas-" + s.ID
	if err := r.arthasTransport(s).verifyCandidate(ctx, s, name, selected); err != nil {
		return err
	}
	t := s.Target
	if err := r.Client.JavaHeapFile(ctx, t.Namespace, t.Pod, name, selected.PID, selected.StartTimeTicks, "read", file.Path, file.Token, out); err != nil {
		return ErrHeapUnavailable
	}
	return nil
}

func (r KubernetesRuntime) runConsole(ctx context.Context, s Session, selected JVMCandidate, command string) (string, error) {
	name := "arthas-" + s.ID
	transport := r.arthasTransport(s)
	if err := transport.verifyCandidate(ctx, s, name, selected); err != nil {
		return "", err
	}
	return transport.executeBuilt(ctx, s, name, command, 10)
}
