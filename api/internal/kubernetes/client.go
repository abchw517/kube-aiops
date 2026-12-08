package kubernetes

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	localClusterID             = "local"
	maxKubernetesResponseBytes = 4 << 20
	kubernetesRequestTimeout   = 6 * time.Second
)

type Config struct {
	ClusterID         string
	ClusterName       string
	Environment       string
	APIURL            string
	TokenFile         string
	Token             string
	CAData            []byte
	ClientCertificate *tls.Certificate
	CAFile            string
	K8sGPTNS          string
	K8sGPTName        string
}

type Client struct {
	config Config
}

type APIError struct {
	StatusCode int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Kubernetes API returned HTTP %d", e.StatusCode)
}

type Cluster struct {
	LastReportAt  int64  `json:"lastReportAt,omitempty"`
	ReviewEnabled bool   `json:"reviewEnabled,omitempty"`
	Business      string `json:"business,omitempty"`
	Group         string `json:"group,omitempty"`
	Environment   string `json:"environment,omitempty"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	Status        string `json:"status"`
}

type Namespace struct {
	Name string `json:"name"`
}

type ResourceStatus struct {
	Phase             string `json:"phase,omitempty"`
	Replicas          *int64 `json:"replicas,omitempty"`
	ReadyReplicas     *int64 `json:"readyReplicas,omitempty"`
	AvailableReplicas *int64 `json:"availableReplicas,omitempty"`
}

type ResourceDetail struct {
	APIVersion string         `json:"apiVersion"`
	Kind       string         `json:"kind"`
	Namespace  string         `json:"namespace"`
	Name       string         `json:"name"`
	CreatedAt  string         `json:"createdAt,omitempty"`
	Status     ResourceStatus `json:"status"`
}

func NewClient(config Config) *Client {
	if config.ClusterID == "" {
		config.ClusterID = localClusterID
	}
	if config.ClusterName == "" {
		config.ClusterName = config.ClusterID
	}
	return &Client{config: config}
}

func (c *Client) Clusters() []Cluster {
	status := "unknown"
	if c.config.ClusterID == localClusterID {
		status = "ready"
	}
	return []Cluster{{ID: c.config.ClusterID, Name: c.config.ClusterName, Environment: c.config.Environment, Status: status}}
}

func (c *Client) Ready(ctx context.Context) error {
	var payload map[string]any
	path := "/apis/core.k8sgpt.ai/v1alpha1/namespaces/" +
		url.PathEscape(c.config.K8sGPTNS) + "/results?limit=1"
	return c.getJSON(ctx, path, &payload)
}

type NodeStatus struct {
	Name  string `json:"name"`
	Ready string `json:"ready"`
}

func (c *Client) ListNodeStatuses(ctx context.Context) ([]NodeStatus, error) {
	var payload struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
			Status struct {
				Conditions []struct {
					Type   string `json:"type"`
					Status string `json:"status"`
				} `json:"conditions"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, "/api/v1/nodes", &payload); err != nil {
		return nil, err
	}
	nodes := make([]NodeStatus, 0, len(payload.Items))
	for _, item := range payload.Items {
		if item.Metadata.Name == "" {
			continue
		}
		for _, condition := range item.Status.Conditions {
			if condition.Type == "Ready" && (condition.Status == "True" || condition.Status == "False" || condition.Status == "Unknown") {
				nodes = append(nodes, NodeStatus{Name: item.Metadata.Name, Ready: condition.Status})
				break
			}
		}
	}
	return nodes, nil
}

func (c *Client) ListNamespaces(ctx context.Context) ([]Namespace, error) {
	var payload struct {
		Items []struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, "/api/v1/namespaces", &payload); err != nil {
		return nil, err
	}

	items := make([]Namespace, 0, len(payload.Items))
	for _, item := range payload.Items {
		if item.Metadata.Name == "" {
			continue
		}
		items = append(items, Namespace{Name: item.Metadata.Name})
	}
	return items, nil
}

func (c *Client) GetResource(ctx context.Context, kind, namespace, name string) (ResourceDetail, error) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if namespace == "" || name == "" {
		return ResourceDetail{}, fmt.Errorf("namespace and name are required")
	}

	var endpoint string
	switch kind {
	case "pod", "pods":
		endpoint = "/api/v1/namespaces/" + url.PathEscape(namespace) + "/pods/" + url.PathEscape(name)
	case "deployment", "deployments":
		endpoint = "/apis/apps/v1/namespaces/" + url.PathEscape(namespace) + "/deployments/" + url.PathEscape(name)
	default:
		return ResourceDetail{}, fmt.Errorf("unsupported resource kind: %s", kind)
	}

	var payload struct {
		APIVersion string `json:"apiVersion"`
		Kind       string `json:"kind"`
		Metadata   struct {
			Name              string `json:"name"`
			Namespace         string `json:"namespace"`
			CreationTimestamp string `json:"creationTimestamp"`
		} `json:"metadata"`
		Status struct {
			Phase             string `json:"phase"`
			Replicas          *int64 `json:"replicas"`
			ReadyReplicas     *int64 `json:"readyReplicas"`
			AvailableReplicas *int64 `json:"availableReplicas"`
		} `json:"status"`
	}
	if err := c.getJSON(ctx, endpoint, &payload); err != nil {
		return ResourceDetail{}, err
	}

	return ResourceDetail{
		APIVersion: payload.APIVersion,
		Kind:       payload.Kind,
		Namespace:  payload.Metadata.Namespace,
		Name:       payload.Metadata.Name,
		CreatedAt:  payload.Metadata.CreationTimestamp,
		Status: ResourceStatus{
			Phase:             payload.Status.Phase,
			Replicas:          payload.Status.Replicas,
			ReadyReplicas:     payload.Status.ReadyReplicas,
			AvailableReplicas: payload.Status.AvailableReplicas,
		},
	}, nil
}

func (c *Client) getJSON(ctx context.Context, path string, target any) error {
	return c.requestJSON(ctx, http.MethodGet, path, "", nil, target)
}

func (c *Client) requestJSON(ctx context.Context, method, path, contentType string, body io.Reader, target any) error {
	if strings.TrimSpace(c.config.APIURL) == "" {
		return fmt.Errorf("Kubernetes API URL is not configured")
	}

	token := strings.TrimSpace(c.config.Token)
	if token == "" && c.config.ClientCertificate == nil {
		raw, err := os.ReadFile(c.config.TokenFile)
		if err != nil {
			return fmt.Errorf("read service account token: %w", err)
		}
		token = strings.TrimSpace(string(raw))
		if token == "" {
			return fmt.Errorf("service account token is empty")
		}
	}
	ca := c.config.CAData
	if len(ca) == 0 {
		raw, err := os.ReadFile(c.config.CAFile)
		if err != nil {
			return fmt.Errorf("read Kubernetes CA: %w", err)
		}
		ca = raw
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return fmt.Errorf("parse Kubernetes CA")
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	if c.config.ClientCertificate != nil {
		tlsConfig.Certificates = []tls.Certificate{*c.config.ClientCertificate}
	}
	httpClient := &http.Client{Timeout: kubernetesRequestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{TLSClientConfig: tlsConfig}}
	defer httpClient.CloseIdleConnections()

	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.config.APIURL, "/")+path, body)
	if err != nil {
		return fmt.Errorf("build Kubernetes request: %w", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("query Kubernetes API: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK && !(method == http.MethodPost && resp.StatusCode == http.StatusCreated) {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
		return &APIError{StatusCode: resp.StatusCode}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxKubernetesResponseBytes)).Decode(target); err != nil {
		return fmt.Errorf("decode Kubernetes response: %w", err)
	}
	return nil
}
