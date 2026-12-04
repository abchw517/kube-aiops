package javaruntime

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

const MaxDiscoveryBytes = 32 * 1024
const MaxDiscoveryCandidates = 100

var ErrInvalidDiscovery = errors.New("invalid or incomplete JVM discovery response")
var pidNamespacePattern = regexp.MustCompile(`^pid:\[[1-9][0-9]{0,19}\]$`)
var mountNamespacePattern = regexp.MustCompile(`^mnt:\[[1-9][0-9]{0,19}\]$`)

// JVMCandidate represents a visible process, not proof of container ownership.
type JVMCandidate struct {
	PID            int    `json:"pid"`
	PIDNamespace   string `json:"pidNamespace"`
	MountNamespace string `json:"mountNamespace"`
	StartTimeTicks uint64 `json:"startTimeTicks"`
}

// ParseJVMDiscovery accepts only the fixed discovery helper's TSV output.
// A truncated or nonzero-exit response must be rejected by the caller.
func ParseJVMDiscovery(output string) ([]JVMCandidate, error) {
	if len(output) > MaxDiscoveryBytes {
		return nil, ErrInvalidDiscovery
	}
	items := make([]JVMCandidate, 0)
	seen := make(map[int]bool)
	if output == "" {
		return items, nil
	}
	if !strings.HasSuffix(output, "\n") {
		return nil, ErrInvalidDiscovery
	}
	for _, line := range strings.Split(strings.TrimSuffix(output, "\n"), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 4 || len(items) >= MaxDiscoveryCandidates {
			return nil, ErrInvalidDiscovery
		}
		pid, err := strconv.Atoi(fields[0])
		startTime, startErr := strconv.ParseUint(fields[3], 10, 64)
		if err != nil || startErr != nil || startTime == 0 ||
			pid <= 0 || pid > 2147483647 || strconv.Itoa(pid) != fields[0] || seen[pid] ||
			!pidNamespacePattern.MatchString(fields[1]) || !mountNamespacePattern.MatchString(fields[2]) {
			return nil, ErrInvalidDiscovery
		}
		seen[pid] = true
		items = append(items, JVMCandidate{PID: pid, PIDNamespace: fields[1], MountNamespace: fields[2], StartTimeTicks: startTime})
	}
	return items, nil
}
