package kubernetes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
)

// JavaExecutor uses the enrolled cluster endpoint and CA with a separate bearer identity.
func (c *Client) JavaExecutor(token string) (*Client, string, error) {
	cfg := c.config
	endpoint, err := url.Parse(cfg.APIURL)
	if err != nil || endpoint.Scheme != "https" || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
		return nil, "", errors.New("诊断执行器需要 HTTPS Kubernetes API")
	}
	ca := cfg.CAData
	if len(ca) == 0 {
		var err error
		ca, err = os.ReadFile(cfg.CAFile)
		if err != nil {
			return nil, "", err
		}
	}
	discoveryToken := cfg.Token
	if token != "" && discoveryToken == "" && cfg.TokenFile != "" {
		raw, err := os.ReadFile(cfg.TokenFile)
		if err != nil {
			return nil, "", err
		}
		discoveryToken = string(raw)
	}
	if token != "" && token == strings.TrimSpace(discoveryToken) {
		return nil, "", errors.New("诊断凭据必须独立于 Pod 发现凭据")
	}
	cfg.Token, cfg.TokenFile, cfg.ClientCertificate, cfg.CAData = token, "", nil, ca
	fingerprint := sha256.Sum256(append([]byte(cfg.APIURL+"\x00"), ca...))
	return NewClient(cfg), fmt.Sprintf("%x", fingerprint), nil
}

func (c *Client) KubernetesIdentity(ctx context.Context) (string, error) {
	var subject struct {
		Status struct {
			UserInfo struct{ Username string }
		}
	}
	if err := c.postSelfReview(ctx, "authentication", "SelfSubjectReview", "selfsubjectreviews", map[string]any{}, &subject); err != nil {
		return "", err
	}
	if subject.Status.UserInfo.Username == "" {
		return "", errors.New("Kubernetes 未返回已验证的身份")
	}
	return subject.Status.UserInfo.Username, nil
}

func (c *Client) CheckJavaExecutor(ctx context.Context, namespace, discoveryIdentity string) (string, error) {
	username, err := c.KubernetesIdentity(ctx)
	if err != nil {
		return "", err
	}
	if username == discoveryIdentity {
		return "", errors.New("诊断身份必须独立于 Pod 发现身份")
	}
	if !strings.HasPrefix(username, "system:serviceaccount:") {
		return "", errors.New("诊断凭据须属于 Kubernetes ServiceAccount")
	}
	for _, permission := range [][3]string{{"get", "pods", ""}, {"patch", "pods", "ephemeralcontainers"}, {"get", "pods", "exec"}, {"create", "pods", "exec"}} {
		verb, resource, subresource := permission[0], permission[1], permission[2]
		var response struct {
			Status struct {
				Allowed         bool
				EvaluationError string
			}
		}
		spec := map[string]any{"resourceAttributes": map[string]string{
			"namespace": namespace, "verb": verb, "resource": resource, "subresource": subresource,
		}}
		if err := c.postSelfReview(ctx, "authorization", "SelfSubjectAccessReview", "selfsubjectaccessreviews", spec, &response); err != nil {
			return "", err
		}
		if !response.Status.Allowed || response.Status.EvaluationError != "" {
			if subresource != "" {
				resource += "/" + subresource
			}
			return "", fmt.Errorf("诊断凭据缺少可验证的权限：%s %s", verb, resource)
		}
	}
	return username, nil
}

func (c *Client) postSelfReview(ctx context.Context, group, kind, resource string, spec map[string]any, response any) error {
	version := group + ".k8s.io/v1"
	body, err := json.Marshal(map[string]any{"apiVersion": version, "kind": kind, "spec": spec})
	if err != nil {
		return err
	}
	return c.requestJSON(ctx, http.MethodPost, "/apis/"+version+"/"+resource, "application/json", bytes.NewReader(body), response)
}
