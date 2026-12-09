package kubernetes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

var (
	ErrJavaDebugImage    = errors.New("debug image must be configured by the server and pinned by digest")
	ErrJavaDebugConflict = errors.New("debug container injection conflicted or requires reconciliation")
	debugImagePattern    = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]*@sha256:[a-f0-9]{64}$`)
)

// JavaDebugConfig must be supplied by trusted server configuration, never by a portal request.
type JavaDebugConfig struct {
	Image string
}

func (cfg JavaDebugConfig) Valid() bool {
	return len(cfg.Image) <= 512 && debugImagePattern.MatchString(cfg.Image)
}

type JavaDebugContainer struct {
	Name                string `json:"name"`
	TargetContainerName string `json:"targetContainerName"`
	Image               string `json:"image"`
}

// InjectJavaDebugContainer appends a bounded-lifetime debug container. The caller
// must authorize the operation and persist the session before calling this method.
// No automatic retry is performed after an ambiguous write outcome.
func (c *Client) InjectJavaDebugContainer(ctx context.Context, target JavaTargetIdentity, cfg JavaDebugConfig, name string) (JavaDebugContainer, error) {
	if !cfg.Valid() {
		return JavaDebugContainer{}, ErrJavaDebugImage
	}
	if !kubernetesDNSLabel.MatchString(name) || len(name) < 8 || name[:7] != "arthas-" {
		return JavaDebugContainer{}, ErrJavaDebugConflict
	}
	verified, err := c.VerifyJavaTarget(ctx, target)
	if err != nil {
		return JavaDebugContainer{}, err
	}
	path := "/api/v1/namespaces/" + url.PathEscape(target.Namespace) + "/pods/" + url.PathEscape(target.Pod)
	// Strategic merge preserves existing ephemeral containers. The resourceVersion
	// precondition prevents applying a stale read to a changed Pod.
	securityContext := map[string]any{
		"privileged": false, "allowPrivilegeEscalation": false,
		"capabilities":   map[string]any{"drop": []string{"ALL"}},
		"seccompProfile": map[string]any{"type": "RuntimeDefault"},
		"runAsUser":      *verified.RunAsUser,
		"runAsNonRoot":   *verified.RunAsUser != 0,
	}
	if verified.RunAsGroup != nil {
		securityContext["runAsGroup"] = *verified.RunAsGroup
	}
	patch := map[string]any{
		"metadata": map[string]any{"uid": verified.PodUID, "resourceVersion": verified.ResourceVersion},
		"spec": map[string]any{"ephemeralContainers": []any{map[string]any{
			"name": name, "targetContainerName": verified.Container, "image": cfg.Image,
			"imagePullPolicy": "IfNotPresent",
			"command":         []string{"/opt/kube-aiops/debug-lifetime.sh"},
			"args":            []string{"wait"},
			"securityContext": securityContext,
		}}},
	}
	// A second read detects an existing name before strategic merge could modify it.
	var existing struct {
		Metadata struct {
			ResourceVersion string `json:"resourceVersion"`
		} `json:"metadata"`
		Spec struct {
			EphemeralContainers []struct {
				Name string `json:"name"`
			} `json:"ephemeralContainers"`
		} `json:"spec"`
	}
	if err := c.getJSON(ctx, path, &existing); err != nil {
		return JavaDebugContainer{}, err
	}
	if existing.Metadata.ResourceVersion != verified.ResourceVersion {
		return JavaDebugContainer{}, ErrJavaDebugConflict
	}
	for _, item := range existing.Spec.EphemeralContainers {
		if item.Name == name {
			return JavaDebugContainer{}, ErrJavaDebugConflict
		}
	}
	body, err := json.Marshal(patch)
	if err != nil {
		return JavaDebugContainer{}, err
	}
	var response struct {
		Metadata struct {
			UID string `json:"uid"`
		} `json:"metadata"`
		Spec struct {
			EphemeralContainers []struct {
				Name                string `json:"name"`
				Image               string `json:"image"`
				TargetContainerName string `json:"targetContainerName"`
			} `json:"ephemeralContainers"`
		} `json:"spec"`
	}
	if err := c.requestJSON(ctx, http.MethodPatch, path+"/ephemeralcontainers", "application/strategic-merge-patch+json", bytes.NewReader(body), &response); err != nil {
		return JavaDebugContainer{}, err
	}
	if response.Metadata.UID != verified.PodUID {
		return JavaDebugContainer{}, ErrJavaDebugConflict
	}
	for _, item := range response.Spec.EphemeralContainers {
		if item.Name == name && item.Image == cfg.Image && item.TargetContainerName == verified.Container {
			return JavaDebugContainer{Name: name, Image: cfg.Image, TargetContainerName: verified.Container}, nil
		}
	}
	return JavaDebugContainer{}, ErrJavaDebugConflict
}

type JavaDebugState string

const (
	JavaDebugAbsent     JavaDebugState = "absent"
	JavaDebugTargetGone JavaDebugState = "target-gone"
	JavaDebugPending    JavaDebugState = "pending"
	JavaDebugRunning    JavaDebugState = "running"
	JavaDebugTerminated JavaDebugState = "terminated"
)

// JavaDebugStatus validates Pod identity even when the application container
// has restarted. A replacement Pod cannot own an earlier session's agent.
func (c *Client) JavaDebugStatus(ctx context.Context, target JavaTargetIdentity, name string) (JavaDebugState, error) {
	return c.javaDebugStatus(ctx, target, name, false)
}

var ErrJavaDebugImagePull = errors.New("Java debug image could not be pulled")

func (c *Client) javaDebugStatus(ctx context.Context, target JavaTargetIdentity, name string, reportImagePull bool) (JavaDebugState, error) {
	if target.Cluster != c.config.ClusterID || !kubernetesDNSLabel.MatchString(target.Namespace) ||
		!validJavaPodName(target.Pod) || !kubernetesDNSLabel.MatchString(name) || target.PodUID == "" {
		return "", ErrJavaTargetChanged
	}
	var pod struct {
		Metadata struct {
			UID string `json:"uid"`
		} `json:"metadata"`
		Spec struct {
			EphemeralContainers []JavaDebugContainer `json:"ephemeralContainers"`
		} `json:"spec"`
		Status struct {
			EphemeralContainerStatuses []struct {
				Name  string `json:"name"`
				State struct {
					Waiting *struct {
						Reason string `json:"reason"`
					} `json:"waiting"`
					Running    *struct{} `json:"running"`
					Terminated *struct{} `json:"terminated"`
				} `json:"state"`
			} `json:"ephemeralContainerStatuses"`
		} `json:"status"`
	}
	path := "/api/v1/namespaces/" + url.PathEscape(target.Namespace) + "/pods/" + url.PathEscape(target.Pod)
	if err := c.getJSON(ctx, path, &pod); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return JavaDebugTargetGone, nil
		}
		return "", err
	}
	if pod.Metadata.UID == "" {
		return "", ErrJavaTargetChanged
	}
	if pod.Metadata.UID != target.PodUID {
		return JavaDebugTargetGone, nil
	}
	for _, container := range pod.Spec.EphemeralContainers {
		if container.Name != name {
			continue
		}
		if container.TargetContainerName != target.Container {
			return "", ErrJavaDebugConflict
		}
		for _, status := range pod.Status.EphemeralContainerStatuses {
			if status.Name != name {
				continue
			}
			if waiting := status.State.Waiting; reportImagePull && waiting != nil {
				switch waiting.Reason {
				case "ImagePullBackOff", "ErrImagePull", "InvalidImageName":
					return JavaDebugPending, ErrJavaDebugImagePull
				}
			}
			if status.State.Running != nil {
				return JavaDebugRunning, nil
			}
			if status.State.Terminated != nil {
				return JavaDebugTerminated, nil
			}
		}
		return JavaDebugPending, nil
	}
	return JavaDebugAbsent, nil
}

func (c *Client) WaitJavaDebugRunning(ctx context.Context, target JavaTargetIdentity, name string) error {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		state, err := c.javaDebugStatus(ctx, target, name, true)
		if err != nil {
			return err
		}
		switch state {
		case JavaDebugRunning:
			return nil
		case JavaDebugAbsent, JavaDebugTerminated, JavaDebugTargetGone:
			return ErrJavaDebugConflict
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
