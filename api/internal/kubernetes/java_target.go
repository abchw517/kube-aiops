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
	ErrJavaTargetChanged      = errors.New("Java target identity changed")
	ErrJavaTargetNotRunning   = errors.New("Java target container is not running")
	ErrJavaTargetHostNetwork  = errors.New("Java Attach is unavailable on host network Pods")
	ErrJavaTargetRoot         = errors.New("Java Attach requires an explicit non-root UID")
	ErrJavaTargetUserUnknown  = errors.New("Java target runAsUser is not explicitly configured")
	javaPodName               = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$`)
	runtimeContainerIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9+.-]*://[A-Za-z0-9._-]{1,256}$`)
)

type javaPodSecurityContext struct {
	RunAsUser  *int64 `json:"runAsUser"`
	RunAsGroup *int64 `json:"runAsGroup"`
}

// JavaTargetIdentity is a live Pod identity snapshot, not proof of a running JVM.
type JavaTargetIdentity struct {
	Application     string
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
		target.PodUID == "" || !runtimeContainerIDPattern.MatchString(target.ContainerID) {
		return JavaTargetIdentity{}, ErrJavaTargetChanged
	}
	var pod struct {
		Metadata struct {
			Name              string              `json:"name"`
			Labels            map[string]string   `json:"labels"`
			OwnerReferences   []javaWorkloadOwner `json:"ownerReferences"`
			Namespace         string              `json:"namespace"`
			UID               string              `json:"uid"`
			ResourceVersion   string              `json:"resourceVersion"`
			DeletionTimestamp *time.Time          `json:"deletionTimestamp"`
		} `json:"metadata"`
		Spec struct {
			HostNetwork     bool                    `json:"hostNetwork"`
			SecurityContext *javaPodSecurityContext `json:"securityContext"`
			Containers      []struct {
				Name            string                  `json:"name"`
				SecurityContext *javaPodSecurityContext `json:"securityContext"`
			} `json:"containers"`
		} `json:"spec"`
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
		} `json:"status"`
	}
	path := "/api/v1/namespaces/" + url.PathEscape(target.Namespace) + "/pods/" + url.PathEscape(target.Pod)
	if err := c.getJSON(ctx, path, &pod); err != nil {
		return JavaTargetIdentity{}, err
	}
	if pod.Metadata.UID != target.PodUID || pod.Metadata.Name != target.Pod ||
		pod.Metadata.Namespace != target.Namespace || pod.Metadata.ResourceVersion == "" {
		return JavaTargetIdentity{}, ErrJavaTargetChanged
	}
	if pod.Spec.HostNetwork {
		return JavaTargetIdentity{}, ErrJavaTargetHostNetwork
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
	if *target.RunAsUser <= 0 {
		return JavaTargetIdentity{}, ErrJavaTargetRoot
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
		target.Application = javaTTLApplication(pod.Metadata.Labels, pod.Metadata.OwnerReferences)
		return target, nil
	}
	return JavaTargetIdentity{}, ErrJavaTargetNotRunning
}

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

// VerifyJavaRuntimeTarget returns the effective configured UID for the target
// container after verifying Pod UID, Container ID and running state.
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

type javaWorkloadOwner struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Controller bool   `json:"controller"`
}

func javaTTLApplication(labels map[string]string, owners []javaWorkloadOwner) string {
	if name := labels["app.kubernetes.io/name"]; validJavaPodName(name) {
		return name
	}
	for _, owner := range owners {
		if !owner.Controller || !validJavaPodName(owner.Name) {
			continue
		}
		switch owner.Kind {
		case "StatefulSet", "DaemonSet", "Deployment":
			return owner.Name
		case "ReplicaSet":
			hash := labels["pod-template-hash"]
			if hash != "" && strings.HasSuffix(owner.Name, "-"+hash) {
				name := strings.TrimSuffix(owner.Name, "-"+hash)
				if validJavaPodName(name) {
					return name
				}
			}
		}
	}
	return ""
}
