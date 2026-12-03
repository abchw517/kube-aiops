package kubernetes

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	ErrJavaTargetChanged     = errors.New("Java target identity changed")
	ErrJavaTargetNotRunning  = errors.New("Java target container is not running")
	ErrJavaTargetUserUnknown = errors.New("Java target runAsUser is not explicitly configured")
)

type javaPodSecurityContext struct {
	RunAsUser  *int64 `json:"runAsUser"`
	RunAsGroup *int64 `json:"runAsGroup"`
}

// JavaTargetIdentity is a live Pod identity snapshot, not proof of a running JVM.
type JavaTargetIdentity struct {
	Cluster         string
	Namespace       string
	Pod             string
	PodUID          string
	Container       string
	ContainerID     string
	ResourceVersion string
	RunAsUser       *int64
	RunAsGroup      *int64
}

func (c *Client) VerifyJavaTarget(ctx context.Context, target JavaTargetIdentity) (JavaTargetIdentity, error) {
	if target.Cluster != c.config.ClusterID || !kubernetesDNSLabel.MatchString(target.Namespace) ||
		!kubernetesDNSLabel.MatchString(target.Container) || !validJavaPodName(target.Pod) ||
		target.PodUID == "" || target.ContainerID == "" {
		return JavaTargetIdentity{}, ErrJavaTargetChanged
	}
	var pod struct {
		Metadata struct {
			Name              string     `json:"name"`
			Namespace         string     `json:"namespace"`
			UID               string     `json:"uid"`
			ResourceVersion   string     `json:"resourceVersion"`
			DeletionTimestamp *time.Time `json:"deletionTimestamp"`
		}
		Spec struct {
			SecurityContext *javaPodSecurityContext `json:"securityContext"`
			Containers      []struct {
				Name            string                  `json:"name"`
				SecurityContext *javaPodSecurityContext `json:"securityContext"`
			} `json:"containers"`
		}
		Status struct {
			Phase             string `json:"phase"`
			ContainerStatuses []struct {
				Name        string `json:"name"`
				ContainerID string `json:"containerID"`
				State       struct {
					Running *struct {
						StartedAt time.Time `json:"startedAt"`
					} `json:"running"`
				} `json:"state"`
			} `json:"containerStatuses"`
		}
	}
	path := "/api/v1/namespaces/" + url.PathEscape(target.Namespace) + "/pods/" + url.PathEscape(target.Pod)
	if err := c.getJSON(ctx, path, &pod); err != nil {
		return JavaTargetIdentity{}, err
	}
	if pod.Metadata.UID != target.PodUID || pod.Metadata.Name != target.Pod ||
		pod.Metadata.Namespace != target.Namespace || pod.Metadata.ResourceVersion == "" {
		return JavaTargetIdentity{}, ErrJavaTargetChanged
	}
	if pod.Metadata.DeletionTimestamp != nil || pod.Status.Phase != "Running" {
		return JavaTargetIdentity{}, ErrJavaTargetNotRunning
	}
	found := false
	for _, container := range pod.Spec.Containers {
		if container.Name != target.Container {
			continue
		}
		found = true
		if pod.Spec.SecurityContext != nil {
			target.RunAsUser = pod.Spec.SecurityContext.RunAsUser
			target.RunAsGroup = pod.Spec.SecurityContext.RunAsGroup
		}
		if container.SecurityContext != nil {
			if container.SecurityContext.RunAsUser != nil {
				target.RunAsUser = container.SecurityContext.RunAsUser
			}
			if container.SecurityContext.RunAsGroup != nil {
				target.RunAsGroup = container.SecurityContext.RunAsGroup
			}
		}
		break
	}
	if !found {
		return JavaTargetIdentity{}, ErrJavaTargetChanged
	}
	if target.RunAsUser == nil {
		return JavaTargetIdentity{}, ErrJavaTargetUserUnknown
	}
	for _, status := range pod.Status.ContainerStatuses {
		if status.Name != target.Container {
			continue
		}
		if status.ContainerID != target.ContainerID {
			return JavaTargetIdentity{}, ErrJavaTargetChanged
		}
		if status.State.Running == nil {
			return JavaTargetIdentity{}, ErrJavaTargetNotRunning
		}
		target.ResourceVersion = pod.Metadata.ResourceVersion
		return target, nil
	}
	return JavaTargetIdentity{}, ErrJavaTargetNotRunning
}

var javaPodName = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?package kubernetes

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	ErrJavaTargetChanged     = errors.New("Java target identity changed")
	ErrJavaTargetNotRunning  = errors.New("Java target container is not running")
	ErrJavaTargetUserUnknown = errors.New("Java target runAsUser is not explicitly configured")
)

type javaPodSecurityContext struct {
	RunAsUser  *int64 `json:"runAsUser"`
	RunAsGroup *int64 `json:"runAsGroup"`
}

// JavaTargetIdentity is a live Pod identity snapshot, not proof of a running JVM.
type JavaTargetIdentity struct {
	Cluster         string
	Namespace       string
	Pod             string
	PodUID          string
	Container       string
	ContainerID     string
	ResourceVersion string
	RunAsUser       *int64
	RunAsGroup      *int64
}

func (c *Client) VerifyJavaTarget(ctx context.Context, target JavaTargetIdentity) (JavaTargetIdentity, error) {
	if target.Cluster != c.config.ClusterID || !kubernetesDNSLabel.MatchString(target.Namespace) ||
		!kubernetesDNSLabel.MatchString(target.Container) || !validJavaPodName(target.Pod) ||
		target.PodUID == "" || target.ContainerID == "" {
		return JavaTargetIdentity{}, ErrJavaTargetChanged
	}
	var pod struct {
		Metadata struct {
			Name              string     `json:"name"`
			Namespace         string     `json:"namespace"`
			UID               string     `json:"uid"`
			ResourceVersion   string     `json:"resourceVersion"`
			DeletionTimestamp *time.Time `json:"deletionTimestamp"`
		}
		Spec struct {
			SecurityContext *javaPodSecurityContext `json:"securityContext"`
			Containers      []struct {
				Name            string                  `json:"name"`
				SecurityContext *javaPodSecurityContext `json:"securityContext"`
			} `json:"containers"`
		}
		Status struct {
			Phase             string `json:"phase"`
			ContainerStatuses []struct {
				Name        string `json:"name"`
				ContainerID string `json:"containerID"`
				State       struct {
					Running *struct {
						StartedAt time.Time `json:"startedAt"`
					} `json:"running"`
				} `json:"state"`
			} `json:"containerStatuses"`
		}
	}
	path := "/api/v1/namespaces/" + url.PathEscape(target.Namespace) + "/pods/" + url.PathEscape(target.Pod)
	if err := c.getJSON(ctx, path, &pod); err != nil {
		return JavaTargetIdentity{}, err
	}
	if pod.Metadata.UID != target.PodUID || pod.Metadata.Name != target.Pod ||
		pod.Metadata.Namespace != target.Namespace || pod.Metadata.ResourceVersion == "" {
		return JavaTargetIdentity{}, ErrJavaTargetChanged
	}
	if pod.Metadata.DeletionTimestamp != nil || pod.Status.Phase != "Running" {
		return JavaTargetIdentity{}, ErrJavaTargetNotRunning
	}
	found := false
	for _, container := range pod.Spec.Containers {
		if container.Name != target.Container {
			continue
		}
		found = true
		if pod.Spec.SecurityContext != nil {
			target.RunAsUser = pod.Spec.SecurityContext.RunAsUser
			target.RunAsGroup = pod.Spec.SecurityContext.RunAsGroup
		}
		if container.SecurityContext != nil {
			if container.SecurityContext.RunAsUser != nil {
				target.RunAsUser = container.SecurityContext.RunAsUser
			}
			if container.SecurityContext.RunAsGroup != nil {
				target.RunAsGroup = container.SecurityContext.RunAsGroup
			}
		}
		break
	}
	if !found {
		return JavaTargetIdentity{}, ErrJavaTargetChanged
	}
	if target.RunAsUser == nil {
		return JavaTargetIdentity{}, ErrJavaTargetUserUnknown
	}
	for _, status := range pod.Status.ContainerStatuses {
		if status.Name != target.Container {
			continue
		}
		if status.ContainerID != target.ContainerID {
			return JavaTargetIdentity{}, ErrJavaTargetChanged
		}
		if status.State.Running == nil {
			return JavaTargetIdentity{}, ErrJavaTargetNotRunning
		}
		target.ResourceVersion = pod.Metadata.ResourceVersion
		return target, nil
	}
	return JavaTargetIdentity{}, ErrJavaTargetNotRunning
}

)
var runtimeContainerIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]*://[A-Za-z0-9._-]{1,256}package kubernetes

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var (
	ErrJavaTargetChanged     = errors.New("Java target identity changed")
	ErrJavaTargetNotRunning  = errors.New("Java target container is not running")
	ErrJavaTargetUserUnknown = errors.New("Java target runAsUser is not explicitly configured")
)

type javaPodSecurityContext struct {
	RunAsUser  *int64 `json:"runAsUser"`
	RunAsGroup *int64 `json:"runAsGroup"`
}

// JavaTargetIdentity is a live Pod identity snapshot, not proof of a running JVM.
type JavaTargetIdentity struct {
	Cluster         string
	Namespace       string
	Pod             string
	PodUID          string
	Container       string
	ContainerID     string
	ResourceVersion string
	RunAsUser       *int64
	RunAsGroup      *int64
}

func (c *Client) VerifyJavaTarget(ctx context.Context, target JavaTargetIdentity) (JavaTargetIdentity, error) {
	if target.Cluster != c.config.ClusterID || !kubernetesDNSLabel.MatchString(target.Namespace) ||
		!kubernetesDNSLabel.MatchString(target.Container) || !validJavaPodName(target.Pod) ||
		target.PodUID == "" || target.ContainerID == "" {
		return JavaTargetIdentity{}, ErrJavaTargetChanged
	}
	var pod struct {
		Metadata struct {
			Name              string     `json:"name"`
			Namespace         string     `json:"namespace"`
			UID               string     `json:"uid"`
			ResourceVersion   string     `json:"resourceVersion"`
			DeletionTimestamp *time.Time `json:"deletionTimestamp"`
		}
		Spec struct {
			SecurityContext *javaPodSecurityContext `json:"securityContext"`
			Containers      []struct {
				Name            string                  `json:"name"`
				SecurityContext *javaPodSecurityContext `json:"securityContext"`
			} `json:"containers"`
		}
		Status struct {
			Phase             string `json:"phase"`
			ContainerStatuses []struct {
				Name        string `json:"name"`
				ContainerID string `json:"containerID"`
				State       struct {
					Running *struct {
						StartedAt time.Time `json:"startedAt"`
					} `json:"running"`
				} `json:"state"`
			} `json:"containerStatuses"`
		}
	}
	path := "/api/v1/namespaces/" + url.PathEscape(target.Namespace) + "/pods/" + url.PathEscape(target.Pod)
	if err := c.getJSON(ctx, path, &pod); err != nil {
		return JavaTargetIdentity{}, err
	}
	if pod.Metadata.UID != target.PodUID || pod.Metadata.Name != target.Pod ||
		pod.Metadata.Namespace != target.Namespace || pod.Metadata.ResourceVersion == "" {
		return JavaTargetIdentity{}, ErrJavaTargetChanged
	}
	if pod.Metadata.DeletionTimestamp != nil || pod.Status.Phase != "Running" {
		return JavaTargetIdentity{}, ErrJavaTargetNotRunning
	}
	found := false
	for _, container := range pod.Spec.Containers {
		if container.Name != target.Container {
			continue
		}
		found = true
		if pod.Spec.SecurityContext != nil {
			target.RunAsUser = pod.Spec.SecurityContext.RunAsUser
			target.RunAsGroup = pod.Spec.SecurityContext.RunAsGroup
		}
		if container.SecurityContext != nil {
			if container.SecurityContext.RunAsUser != nil {
				target.RunAsUser = container.SecurityContext.RunAsUser
			}
			if container.SecurityContext.RunAsGroup != nil {
				target.RunAsGroup = container.SecurityContext.RunAsGroup
			}
		}
		break
	}
	if !found {
		return JavaTargetIdentity{}, ErrJavaTargetChanged
	}
	if target.RunAsUser == nil {
		return JavaTargetIdentity{}, ErrJavaTargetUserUnknown
	}
	for _, status := range pod.Status.ContainerStatuses {
		if status.Name != target.Container {
			continue
		}
		if status.ContainerID != target.ContainerID {
			return JavaTargetIdentity{}, ErrJavaTargetChanged
		}
		if status.State.Running == nil {
			return JavaTargetIdentity{}, ErrJavaTargetNotRunning
		}
		target.ResourceVersion = pod.Metadata.ResourceVersion
		return target, nil
	}
	return JavaTargetIdentity{}, ErrJavaTargetNotRunning
}

)

func validJavaPodName(name string) bool {
	if len(name) > 253 || !javaPodName.MatchString(name) {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if !kubernetesDNSLabel.MatchString(label) {
			return false
		}
	}
	return true
}

// VerifyJavaRuntimeTarget adapts the live Pod identity check to the runtime
// diagnosis package without exposing Kubernetes API objects across packages.
func (c *Client) VerifyJavaRuntimeTarget(ctx context.Context, targetCluster, namespace, pod, podUID, container, containerID string) (int64, error) {
	verified, err := c.VerifyJavaTarget(ctx, JavaTargetIdentity{
		Cluster: targetCluster, Namespace: namespace, Pod: pod,
		PodUID: podUID, Container: container, ContainerID: containerID,
	})
	if err != nil {
		return 0, err
	}
	if verified.RunAsUser == nil {
		return 0, ErrJavaTargetUserUnknown
	}
	return *verified.RunAsUser, nil
}
