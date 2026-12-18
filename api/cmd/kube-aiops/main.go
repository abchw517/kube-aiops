// Command kube-aiops uses the platform's explicitly granted MCP operations.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const protocol = "2025-06-18"
const usage = "kube-aiops tools | alerts list | alerts active | investigate SOURCE SOURCE_ID ALERT_ID STARTED_AT REQUEST_ID | incidents list | incidents get ID | investigations get ID\n设置 KUBE_AIOPS_URL 和 KUBE_AIOPS_TOKEN_FILE。"

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "--help" {
		fmt.Println(usage)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := run(ctx, args, os.Getenv("KUBE_AIOPS_URL"), os.Getenv("KUBE_AIOPS_TOKEN_FILE"), nil, os.Stdout)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run(ctx context.Context, args []string, base, file string, transport http.RoundTripper, out io.Writer) error {
	var name string
	a := map[string]string{}
	switch {
	case len(args) == 6 && args[0] == "investigate":
		name = "investigate_alert"
		a = map[string]string{"source": args[1], "sourceId": args[2], "id": args[3], "occurrence": args[4], "requestId": args[5]}
	case len(args) == 1 && args[0] == "tools":
	case len(args) == 2 && args[0] == "alerts" && args[1] == "active":
		name = "search_alerts_v2"
	case len(args) == 2 && args[1] == "list" && (args[0] == "alerts" || args[0] == "incidents"):
		name = "list_" + args[0]
	case len(args) == 3 && args[1] == "get" && (args[0] == "incidents" || args[0] == "investigations"):
		name = "get_incident_summary"
		if args[0] == "investigations" {
			name = "get_investigation"
		}
		a["id"] = args[2]
	default:
		return errors.New(usage)
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("KUBE_AIOPS_URL 必须为 HTTPS 平台地址")
	}
	data, err := os.ReadFile(file)
	token := strings.TrimSpace(string(data))
	if err != nil || !strings.HasPrefix(token, "mcp_") || len(token) != 56 {
		return errors.New("无法读取 MCP 访问令牌")
	}
	client := http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	rpc := func(id int, method string, params any) (json.RawMessage, error) {
		msg := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
		if id > 0 {
			msg["id"] = id
		}
		buf, _ := json.Marshal(msg)
		req, err := http.NewRequestWithContext(ctx, "POST", u.JoinPath("api/v1/mcp").String(), bytes.NewReader(buf))
		if err != nil {
			return nil, errors.New("无效地址")
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("MCP-Protocol-Version", protocol)
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := client.Do(req)
		if err != nil {
			return nil, errors.New("无法访问平台 MCP 服务")
		}
		defer res.Body.Close()
		if id == 0 && res.StatusCode == 202 {
			return nil, nil
		}
		if res.StatusCode != 200 {
			return nil, fmt.Errorf("MCP HTTP %d", res.StatusCode)
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		var reply struct {
			JSONRPC string
			ID      int
			Result  json.RawMessage
			Error   json.RawMessage
		}
		if err != nil || len(b) >= 1<<20 || json.Unmarshal(b, &reply) != nil || reply.JSONRPC != "2.0" || reply.ID != id || reply.Error != nil || reply.Result == nil {
			return nil, errors.New("MCP 调用失败，请检查工具授权或服务状态")
		}
		return reply.Result, nil
	}
	init, err := rpc(1, "initialize", map[string]any{"protocolVersion": protocol, "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "kube-aiops", "version": "1"}})
	if err != nil {
		return err
	}
	var negotiated struct{ ProtocolVersion string }
	if json.Unmarshal(init, &negotiated) != nil || negotiated.ProtocolVersion != protocol {
		return errors.New("MCP 协议不匹配")
	}
	if _, err = rpc(0, "notifications/initialized", map[string]any{}); err != nil {
		return err
	}
	if name == "" {
		result, err := rpc(2, "tools/list", map[string]any{})
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(result)
	}
	result, err := rpc(2, "tools/call", map[string]any{"name": name, "arguments": a})
	if err != nil {
		return err
	}
	var resp struct {
		IsError bool
		Content []struct{ Type, Text string }
	}
	if json.Unmarshal(result, &resp) != nil || resp.IsError || len(resp.Content) != 1 || resp.Content[0].Type != "text" || !json.Valid([]byte(resp.Content[0].Text)) {
		return errors.New("未能读取结果，请检查资源与授权范围")
	}
	return json.NewEncoder(out).Encode(json.RawMessage(resp.Content[0].Text))
}
