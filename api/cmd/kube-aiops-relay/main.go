// Command kube-aiops-relay consumes the shared delivery queue without accessing Portal credentials or cluster APIs.
package main

import (
	"context"
	"github.com/abchw517/kube-aiops/api/internal/diagnosis/incident"
	"log"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	if err := incident.RunRelay(ctx, os.Getenv("DIAGNOSTIC_RELAY_FILE"), os.Getenv("DIAGNOSTIC_CHANNELS_FILE"), os.Getenv("DIAGNOSTIC_WECOM_FILE")); err != nil {
		log.Fatal(err)
	}
}
