package javaruntime

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

const EvidenceRetention = 7 * 24 * time.Hour

const JVMInfoTemplate = "jvm.info"

type CommandResult struct {
	Output         string `json:"output"`
	EvidenceID     string `json:"evidenceId,omitempty"`
	EvidenceStatus string `json:"evidenceStatus,omitempty"`
}

// Evidence contains only server-selected fields from the verified runtime reply.
type Evidence struct {
	ID          string           `json:"id"`
	SessionID   string           `json:"sessionId"`
	Template    string           `json:"template"`
	Source      Target           `json:"source"`
	PID         int              `json:"pid"`
	Metrics     map[string]int64 `json:"metrics"`
	CollectedAt time.Time        `json:"collectedAt"`
	ExpiresAt   time.Time        `json:"expiresAt"`
	Digest      string           `json:"digest"`
}

var jvmEvidenceFields = map[string]map[string]string{
	"CLASS-LOADING": {
		"LOADED-CLASS-COUNT":       "loadedClasses",
		"TOTAL-LOADED-CLASS-COUNT": "totalLoadedClasses",
		"UNLOADED-CLASS-COUNT":     "unloadedClasses",
	},
	"THREAD": {
		"COUNT": "threads", "DAEMON-COUNT": "daemonThreads", "PEAK-COUNT": "peakThreads",
		"STARTED-COUNT": "startedThreads", "DEADLOCK-COUNT": "deadlockedThreads",
	},
	"MEMORY":           {"PENDING-FINALIZE-COUNT": "pendingFinalizers"},
	"OPERATING-SYSTEM": {"PROCESSORS-COUNT": "processors"},
}

// projectJVMInfo uses both the group and label from the Arthas JVM view. JVM
// arguments and other free-form fields are excluded before persistence.
func projectJVMInfo(output string) map[string]int64 {
	metrics := make(map[string]int64)
	group := ""
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && len(line)-len(strings.TrimLeft(line, " ")) > 2 {
			// The value column can span multiple lines, including JVM arguments.
			continue
		}
		switch len(fields) {
		case 0:
			group = ""
		case 1:
			// Arthas 4.3.4 draws a horizontal rule between a heading and its rows.
			if strings.Trim(fields[0], "-") != "" {
				group = fields[0]
			}
		case 2:
			name := jvmEvidenceFields[group][fields[0]]
			if name == "" {
				continue
			}
			value, err := strconv.ParseUint(fields[1], 10, 53)
			if err == nil {
				metrics[name] = int64(value)
			}
		}
	}
	return metrics
}

func newJVMInfoEvidence(s Session, pid int, output string, collected time.Time) (Evidence, error) {
	metrics := projectJVMInfo(output)
	if len(metrics) == 0 {
		return Evidence{}, nil
	}
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return Evidence{}, err
	}
	evidence := Evidence{
		ID: hex.EncodeToString(id[:]), SessionID: s.ID, Template: JVMInfoTemplate,
		Source: s.Target, PID: pid, Metrics: metrics, CollectedAt: collected.UTC(),
		ExpiresAt: collected.UTC().Add(EvidenceRetention),
	}
	payload, err := json.Marshal(evidence)
	if err != nil {
		return Evidence{}, err
	}
	digest := sha256.Sum256(payload)
	evidence.Digest = hex.EncodeToString(digest[:])
	return evidence, nil
}
