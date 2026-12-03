package kubernetes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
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

type JavaDebugContainer struct {
	Name                string
	TargetContainerName string
	Image               string
}

// InjectJavaDebugContainer appends a bounded-lifetime debug container. The caller
// must authorize the operation and persist the session before calling this method.
// No automatic retry is performed after an ambiguous write outcome.
func (c *Client) InjectJavaDebugContainer(ctx context.Context, target JavaTargetIdentity, cfg JavaDebugConfig, name string) (JavaDebugContainer, error) {
	if !debugImagePattern.MatchString(cfg.Image) || len(cfg.Image) > 512 {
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
			"command":         []string{"/bin/sleep", "1800"},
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
