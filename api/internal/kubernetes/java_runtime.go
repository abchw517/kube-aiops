package kubernetes

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultJavaRuntimePageSize      = 50
	MaxJavaRuntimePageSize          = 200
	javaRuntimeContainersAnnotation = "kube-aiops.io/java-containers"
	defaultContainerAnnotation      = "kubectl.kubernetes.io/default-container"
)

var (
	kubernetesDNSLabel    = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
	javaRuntimeImageHints = []string{"java", "openjdk", "temurin", "corretto", "dragonwell", "zulu", "liberica"}
)

type JavaRuntimeCandidate struct {
	Cluster       string     `json:"cluster"`
	Namespace     string     `json:"namespace"`
	Pod           string     `json:"pod"`
	PodUID        string     `json:"podUid"`
	Container     string     `json:"container"`
	ContainerID   string     `json:"containerId,omitempty"`
	Image         string     `json:"image,omitempty"`
	Node          string     `json:"node,omitempty"`
	Phase         string     `json:"phase,omitempty"`
	Ready         bool       `json:"ready"`
	RestartCount  int32      `json:"restartCount"`
	StartedAt     *time.Time `json:"startedAt,omitempty"`
	Application   string     `json:"application,omitempty"`
	OwnerKind     string     `json:"ownerKind,omitempty"`
	OwnerName     string     `json:"ownerName,omitempty"`
	Detection     string     `json:"detection"`
	RuleName      string     `json:"ruleName,omitempty"`
	AttachBlocker string     `json:"attachBlocker,omitempty"`
}

type JavaUnresolvedContainer struct {
	Pod       string `json:"pod"`
	Container string `json:"container"`
	Node      string `json:"node,omitempty"`
}

type JavaRuntimePage struct {
	ScannedPods     int
	Unresolved      int
	UnresolvedItems []JavaUnresolvedContainer
	Preview         []JavaPreviewRow
	Items           []JavaRuntimeCandidate `json:"items"`
	ContinueToken   string                 `json:"continueToken,omitempty"`
	Limit           int                    `json:"limit"`
}

func isJavaRuntimeCandidate(image string, command, args, envNames []string) (bool, string) {
	lowerImage := strings.ToLower(image)
	for _, hint := range javaRuntimeImageHints {
		if strings.Contains(lowerImage, hint) {
			return true, "image"
		}
	}
	for _, value := range append(append([]string{}, command...), args...) {
		base := strings.ToLower(strings.TrimSpace(value))
		if index := strings.LastIndex(base, "/"); index >= 0 {
			base = base[index+1:]
		}
		if base == "java" || base == "javaw" {
			return true, "command"
		}
	}
	for _, name := range envNames {
		if name == "JAVA_HOME" || name == "JRE_HOME" || name == "JAVA_TOOL_OPTIONS" || name == "JDK_JAVA_OPTIONS" {
			return true, "environment-name"
		}
	}
	return false, ""
}

// javaRuntimeLabeledContainers selects named application containers in a Java Pod.
func javaRuntimeLabeledContainers(annotations map[string]string) map[string]bool {
	if names, explicit := annotations[javaRuntimeContainersAnnotation]; explicit && names != "true" {
		selected := make(map[string]bool)
		for _, name := range strings.Split(names, ",") {
			if name = strings.TrimSpace(name); name != "" {
				selected[name] = true
			}
		}
		return selected
	}
	if name, explicit := annotations[defaultContainerAnnotation]; explicit {
		return map[string]bool{strings.TrimSpace(name): true}
	}
	return nil
}

// ListJavaRuntimeCandidates reads Pod metadata/spec/status only. It never reads Secret values,
// environment variable values, logs, execs into containers, or mutates Pod resources.
func (c *Client) ListJavaRuntimeCandidates(ctx context.Context, namespace string, limit int, continueToken string) (JavaRuntimePage, error) {
	return c.listJavaRuntimeCandidates(ctx, namespace, limit, continueToken, "")
}

// MatchJavaRuntimeCandidate reuses the discovery projection with a single-Pod
// selector and also checks the current runtime identity in the response.
func (c *Client) MatchJavaRuntimeCandidate(ctx context.Context, namespace, pod, uid, container, containerID string) (bool, error) {
	page, err := c.listJavaRuntimeCandidates(ctx, namespace, 1, "", pod)
	if err != nil {
		return false, err
	}
	for _, item := range page.Items {
		if item.Pod == pod && item.PodUID == uid && item.Container == container && item.ContainerID == containerID &&
			item.Phase == "Running" && item.StartedAt != nil {
			return true, nil
		}
	}
	return false, nil
}

func (c *Client) listJavaRuntimeCandidates(ctx context.Context, namespace string, limit int, continueToken, pod string) (JavaRuntimePage, error) {
	if !kubernetesDNSLabel.MatchString(namespace) {
		return JavaRuntimePage{}, fmt.Errorf("invalid namespace")
	}
	if limit == 0 {
		limit = DefaultJavaRuntimePageSize
	}
	if limit < 1 || limit > MaxJavaRuntimePageSize {
		return JavaRuntimePage{}, fmt.Errorf("limit must be between 1 and %d", MaxJavaRuntimePageSize)
	}
	if len(continueToken) > 4096 || strings.ContainsAny(continueToken, "\r\n\x00") {
		return JavaRuntimePage{}, fmt.Errorf("invalid continuation token")
	}

	settings, _ := ctx.Value(javaDiscoveryKey{}).(JavaDiscoverySettings)
	query := url.Values{}
	if settings.PodLabel != "" {
		if !ValidJavaPodLabel(settings.PodLabel) {
			return JavaRuntimePage{}, fmt.Errorf("invalid Pod label")
		}
		query.Set("labelSelector", settings.PodLabel)
	}
	query.Set("limit", strconv.Itoa(limit))
	if pod != "" {
		query.Set("fieldSelector", "metadata.name="+pod)
	}
	if continueToken != "" {
		query.Set("continue", continueToken)
	}
	path := "/api/v1/namespaces/" + url.PathEscape(namespace) + "/pods?" + query.Encode()

	var payload struct {
		Metadata struct {
			Continue string `json:"continue"`
		} `json:"metadata"`
		Items []struct {
			Metadata struct {
				Name              string              `json:"name"`
				Namespace         string              `json:"namespace"`
				UID               string              `json:"uid"`
				Labels            map[string]string   `json:"labels"`
				DeletionTimestamp *time.Time          `json:"deletionTimestamp"`
				Annotations       map[string]string   `json:"annotations"`
				OwnerReferences   []javaWorkloadOwner `json:"ownerReferences"`
			} `json:"metadata"`
			Spec struct {
				NodeName        string                 `json:"nodeName"`
				HostNetwork     bool                   `json:"hostNetwork"`
				SecurityContext javaPodSecurityContext `json:"securityContext"`
				Containers      []struct {
					Name            string                 `json:"name"`
					SecurityContext javaPodSecurityContext `json:"securityContext"`
					Image           string                 `json:"image"`
					Command         []string               `json:"command"`
					Args            []string               `json:"args"`
					Env             []struct {
						Name string `json:"name"`
					} `json:"env"`
				} `json:"containers"`
			} `json:"spec"`
			Status struct {
				Phase             string `json:"phase"`
				ContainerStatuses []struct {
					Name         string `json:"name"`
					ContainerID  string `json:"containerID"`
					Ready        bool   `json:"ready"`
					RestartCount int32  `json:"restartCount"`
					State        struct {
						Running *struct {
							StartedAt time.Time `json:"startedAt"`
						} `json:"running"`
					} `json:"state"`
				} `json:"containerStatuses"`
			} `json:"status"`
		} `json:"items"`
	}
	if err := c.getJSON(ctx, path, &payload); err != nil {
		return JavaRuntimePage{}, err
	}

	page := JavaRuntimePage{ScannedPods: len(payload.Items), Items: make([]JavaRuntimeCandidate, 0), ContinueToken: payload.Metadata.Continue, Limit: limit}
	for _, pod := range payload.Items {
		if pod.Metadata.Name == "" || pod.Metadata.Namespace != namespace || pod.Metadata.UID == "" {
			continue
		}
		var ownerKind, ownerName string
		if len(pod.Metadata.OwnerReferences) > 0 {
			ownerKind, ownerName = pod.Metadata.OwnerReferences[0].Kind, pod.Metadata.OwnerReferences[0].Name
		}
		statusByName := make(map[string]struct {
			id       string
			ready    bool
			restarts int32
			started  time.Time
		}, len(pod.Status.ContainerStatuses))
		for _, status := range pod.Status.ContainerStatuses {
			item := struct {
				id       string
				ready    bool
				restarts int32
				started  time.Time
			}{id: status.ContainerID, ready: status.Ready, restarts: status.RestartCount}
			if status.State.Running != nil {
				item.started = status.State.Running.StartedAt
			}
			statusByName[status.Name] = item
		}
		names := make([]string, 0, len(pod.Spec.Containers))
		for _, container := range pod.Spec.Containers {
			names = append(names, container.Name)
		}
		for _, container := range pod.Spec.Containers {
			env := make([]string, 0, len(container.Env))
			for _, variable := range container.Env {
				env = append(env, variable.Name)
			}
			input := javaDiscoveryInput{pod.Metadata.Labels, pod.Metadata.Annotations, names, container.Name, container.Image, container.Command, container.Args, env}
			var result JavaRuleResult
			if settings.Rules == nil {
				result = defaultJavaEvaluation(input)
			} else {
				result = settings.Rules.evaluate(input)
			}
			if settings.Preview != nil {
				page.Preview = append(page.Preview, JavaPreviewRow{Pod: pod.Metadata.Name, Container: container.Name, Current: result, Draft: settings.Preview.evaluate(input)})
			}
			if result.Status == "unresolved" {
				page.Unresolved++
				page.UnresolvedItems = append(page.UnresolvedItems, JavaUnresolvedContainer{Pod: pod.Metadata.Name, Container: container.Name, Node: pod.Spec.NodeName})
			}
			if result.Status != "candidate" {
				continue
			}

			status := statusByName[container.Name]
			var startedAt *time.Time
			if !status.started.IsZero() {
				startedAt = &status.started
			}
			uid := container.SecurityContext.RunAsUser
			if uid == nil {
				uid = pod.Spec.SecurityContext.RunAsUser
			}
			var blocker string
			switch {
			case pod.Spec.HostNetwork:
				blocker = "HOST_NETWORK"
			case pod.Metadata.DeletionTimestamp != nil || pod.Status.Phase != "Running" || startedAt == nil || status.id == "":
				blocker = "CONTAINER_NOT_RUNNING"
			case uid == nil:
				blocker = "RUN_AS_USER_REQUIRED"
			case *uid <= 0:
				blocker = "NON_ROOT_REQUIRED"
			}
			page.Items = append(page.Items, JavaRuntimeCandidate{
				Cluster: c.config.ClusterID, Namespace: namespace, Pod: pod.Metadata.Name, PodUID: pod.Metadata.UID,
				Container: container.Name, ContainerID: status.id, Image: container.Image, Node: pod.Spec.NodeName,
				Phase: pod.Status.Phase, Ready: status.ready, RestartCount: status.restarts, StartedAt: startedAt,
				Application: javaTTLApplication(pod.Metadata.Labels, pod.Metadata.OwnerReferences), OwnerKind: ownerKind, OwnerName: ownerName, Detection: result.Detection, RuleName: result.Rule, AttachBlocker: blocker,
			})
		}
	}
	return page, nil
}
