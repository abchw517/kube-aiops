// Command kube-aiops-db-mcp is a single-target, read-only MCP server.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	handler, e := incident.NewDatabaseProbe(ctx, os.Getenv("DIAGNOSTIC_DB_MCP_FILE"))
	if e != nil {
		log.Fatal(e)
	}
	srv := &http.Server{Addr: ":8443", Handler: handler, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 6 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	go func() { <-ctx.Done(); srv.Close() }()
	if e = srv.ListenAndServeTLS(os.Getenv("DB_MCP_TLS_CERT"), os.Getenv("DB_MCP_TLS_KEY")); !errors.Is(e, http.ErrServerClosed) {
		log.Fatal(e)
	}
}
