package kubernetes

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"

	"golang.org/x/net/websocket"
)

const (
	javaExecProtocol = "v5.channel.k8s.io"
	javaExecStdout   = byte(1)
	javaExecStderr   = byte(2)
	javaExecError    = byte(3)
	javaExecClose    = byte(255)
	javaExecMaxFrame = 1 << 20
)

var (
	ErrJavaExecProtocol = errors.New("Kubernetes exec returned an unsupported streaming frame")
	ErrJavaExecRemote   = errors.New("Kubernetes exec command failed")
)

// DiscoverJVMInDebugContainer runs only the fixed, read-only JVM discovery helper.
// It uses Kubernetes' WebSocket remotecommand protocol and never invokes a shell.
func (c *Client) DiscoverJVMInDebugContainer(
	ctx context.Context,
	namespace, pod, debugContainer, targetContainerID string,
	targetUID int64,
	stdout, stderr io.Writer,
) error {
	if !kubernetesDNSLabel.MatchString(namespace) ||
		!validJavaPodName(pod) ||
		!kubernetesDNSLabel.MatchString(debugContainer) ||
		!strings.HasPrefix(debugContainer, "arthas-") ||
		!runtimeContainerIDPattern.MatchString(targetContainerID) ||
		targetUID < 0 || stdout == nil || stderr == nil {
		return errors.New("invalid Java debug exec target")
	}
	return c.execWebSocket(ctx, namespace, pod, debugContainer,
		[]string{"/opt/kube-aiops/discover-jvm.sh", targetContainerID, fmt.Sprintf("%d", targetUID)}, stdout, stderr)
}

// execWebSocket implements the Kubernetes v5.channel.k8s.io WebSocket
// remotecommand protocol. Command arguments are encoded as repeated query
// parameters; no shell parsing or user-provided command string is involved.
func (c *Client) execWebSocket(
	ctx context.Context,
	namespace, pod, container string,
	command []string,
	stdout, stderr io.Writer,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(command) == 0 {
		return errors.New("Kubernetes exec command is empty")
	}
	for _, arg := range command {
		if arg == "" || strings.ContainsRune(arg, 0) {
			return errors.New("invalid Kubernetes exec argument")
		}
	}
	base, err := url.Parse(strings.TrimRight(c.config.APIURL, "/"))
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") {
		return errors.New("invalid Kubernetes API URL")
	}
	if base.Scheme == "http" {
		return errors.New("Kubernetes exec requires HTTPS")
	}
	token := strings.TrimSpace(c.config.Token)
	if token == "" && c.config.ClientCertificate == nil {
		raw, readErr := os.ReadFile(c.config.TokenFile)
		if readErr != nil {
			return fmt.Errorf("read Kubernetes service account token: %w", readErr)
		}
		token = strings.TrimSpace(string(raw))
		if token == "" {
			return errors.New("Kubernetes service account token is empty")
		}
	}
	ca := c.config.CAData
	if len(ca) == 0 {
		raw, readErr := os.ReadFile(c.config.CAFile)
		if readErr != nil {
			return fmt.Errorf("read Kubernetes CA: %w", readErr)
		}
		ca = raw
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return errors.New("parse Kubernetes CA")
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	if c.config.ClientCertificate != nil {
		tlsConfig.Certificates = []tls.Certificate{*c.config.ClientCertificate}
	}

	location := *base
	location.Scheme = "wss"
	location.Path = "/api/v1/namespaces/" + url.PathEscape(namespace) +
		"/pods/" + url.PathEscape(pod) + "/exec"
	location.RawPath = ""
	query := url.Values{}
	query.Set("container", container)
	query.Set("stdin", "false")
	query.Set("stdout", "true")
	query.Set("stderr", "true")
	query.Set("tty", "false")
	for _, arg := range command {
		query.Add("command", arg)
	}
	location.RawQuery = query.Encode()
	origin := &url.URL{Scheme: "https", Host: base.Host}

	headers := make(http.Header)
	if token != "" {
		headers.Set("Authorization", "Bearer "+token)
	}
	config := &websocket.Config{
		Location:  &location,
		Origin:    origin,
		Protocol:  []string{javaExecProtocol},
		Version:   websocket.ProtocolVersionHybi13,
		Header:    headers,
		TlsConfig: tlsConfig,
		Dialer:    &net.Dialer{Timeout: kubernetesRequestTimeout},
	}
	conn, err := config.DialContext(ctx)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("open Kubernetes exec stream: %w", err)
	}
	defer conn.Close()
	conn.MaxPayloadBytes = javaExecMaxFrame

	stopCancel := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopCancel()
	if deadline, ok := ctx.Deadline(); ok {
		if err := conn.SetDeadline(deadline); err != nil {
			return fmt.Errorf("set Kubernetes exec deadline: %w", err)
		}
	}

	for {
		var frame []byte
		if err := websocket.Message.Receive(conn, &frame); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, io.EOF) {
				return ErrJavaExecRemote
			}
			return fmt.Errorf("read Kubernetes exec stream: %w", err)
		}
		if len(frame) == 0 {
			continue
		}
		channel, payload := frame[0], frame[1:]
		switch channel {
		case javaExecStdout:
			if _, err := stdout.Write(payload); err != nil {
				return fmt.Errorf("write JVM discovery stdout: %w", err)
			}
		case javaExecStderr:
			if _, err := stderr.Write(payload); err != nil {
				return fmt.Errorf("write JVM discovery stderr: %w", err)
			}
		case javaExecError:
			var status struct {
				Status  string `json:"status"`
				Code    int    `json:"code"`
				Reason  string `json:"reason"`
				Details struct {
					Causes []struct {
						Reason  string `json:"reason"`
						Message string `json:"message"`
					} `json:"causes"`
				} `json:"details"`
			}
			if err := json.Unmarshal(payload, &status); err != nil {
				return ErrJavaExecRemote
			}
			if status.Status == "Success" && (status.Code == 0 || status.Code == http.StatusOK) {
				return nil
			}
			if status.Reason == "NonZeroExitCode" {
				for _, cause := range status.Details.Causes {
					if cause.Reason == "ExitCode" {
						if code, err := strconv.Atoi(cause.Message); err == nil && code > 0 && code <= 255 {
							return javaExecExitCode(code)
						}
					}
				}
			}
			if status.Code != 0 {
				return fmt.Errorf("%w (HTTP status %d)", ErrJavaExecRemote, status.Code)
			}
			return ErrJavaExecRemote
		case javaExecClose:
			if len(payload) != 1 {
				return ErrJavaExecProtocol
			}
		default:
			return ErrJavaExecProtocol
		}
	}
}

type javaExecExitCode int

func (code javaExecExitCode) Error() string {
	return fmt.Sprintf("remote command exited with status %d", code)
}
func (code javaExecExitCode) Unwrap() error { return ErrJavaExecRemote }
