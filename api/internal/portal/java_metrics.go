package portal

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/javaruntime"
	"github.com/abchw517/kube-aiops/api/internal/identitystore"
)

const javaMetricsPath = "/internal/metrics/java-runtime"

var javaMetricStates = [...]javaruntime.State{
	javaruntime.StateRequested, javaruntime.StateAuthorizing, javaruntime.StateInjecting,
	javaruntime.StateDiscoveringPID, javaruntime.StateAttaching, javaruntime.StateReady,
	javaruntime.StatePortForwarding, javaruntime.StateActive, javaruntime.StateStopping,
	javaruntime.StateStopped, javaruntime.StateFailed, javaruntime.StateTimedOut,
	javaruntime.StateCanceled, javaruntime.StateStale,
}

func registerJavaMetrics(mux *http.ServeMux, store *identitystore.Store) {
	token := os.Getenv("JAVA_RUNTIME_METRICS_TOKEN")
	if len(token) < 32 || len(token) > 256 || strings.ContainsFunc(token, func(r rune) bool { return r < '!' || r > '~' }) {
		return
	}
	expected := sha256.Sum256([]byte("Bearer " + token))
	mux.HandleFunc("GET "+javaMetricsPath, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		presented := sha256.Sum256([]byte(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(expected[:], presented[:]) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		var body strings.Builder
		if err := collectJavaMetrics(ctx, store, time.Now(), &body); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		_, _ = io.WriteString(w, body.String())
	})
}

func collectJavaMetrics(ctx context.Context, store *identitystore.Store, now time.Time, out *strings.Builder) error {
	tx, err := store.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT state, COUNT(*), MIN(updated_at),
		COUNT(CASE WHEN expires_at<=? THEN 1 END) FROM java_runtime_sessions GROUP BY state`, now.UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	type observation struct {
		count, oldestMS, expired int64
	}
	counts := make(map[javaruntime.State]observation, len(javaMetricStates))
	for rows.Next() {
		var state javaruntime.State
		var entry observation
		if err := rows.Scan(&state, &entry.count, &entry.oldestMS, &entry.expired); err != nil {
			return err
		}
		counts[state] = entry
	}
	if err := rows.Err(); err != nil {
		return err
	}
	var evidence int64
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM java_runtime_evidence WHERE expires_at>?", now.UnixMilli()).Scan(&evidence); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	out.WriteString("# TYPE kube_aiops_java_runtime_session_records gauge\n")
	var expired int64
	for _, state := range javaMetricStates {
		entry := counts[state]
		fmt.Fprintf(out, "kube_aiops_java_runtime_session_records{state=%q} %d\n", state, entry.count)
		if !state.Terminal() {
			expired += entry.expired
		}
	}
	oldest := counts[javaruntime.StateStopping].oldestMS
	age := int64(0)
	if oldest != 0 {
		age = max(0, int64(now.Sub(time.UnixMilli(oldest))/time.Second))
	}
	fmt.Fprintf(out, "# TYPE kube_aiops_java_runtime_cleanup_oldest_seconds gauge\nkube_aiops_java_runtime_cleanup_oldest_seconds %d\n", age)
	fmt.Fprintf(out, "# TYPE kube_aiops_java_runtime_expired_unfinished_sessions gauge\nkube_aiops_java_runtime_expired_unfinished_sessions %d\n", expired)
	fmt.Fprintf(out, "# TYPE kube_aiops_java_runtime_retained_evidence gauge\nkube_aiops_java_runtime_retained_evidence %d\n", evidence)
	return nil
}
