package portal

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

type mcpSSEEvent struct {
	name string
	data string
}

func readMCPEvent(scanner *bufio.Scanner) (mcpSSEEvent, error) {
	event := mcpSSEEvent{}
	var lines []string
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			if len(lines) > 0 {
				event.data = strings.Join(lines, "\n")
				return event, nil
			}
			event = mcpSSEEvent{}
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			event.name = value
		case "data":
			lines = append(lines, value)
		}
	}
	if err := scanner.Err(); err != nil {
		return event, err
	}
	return event, io.EOF
}

// Legacy SSE supplies a POST URI over the stream. Keep it on the approved
// origin so the stream cannot redirect credentials or requests to another host.
func openMCPSSE(ctx context.Context, client *http.Client, target mcpTarget) (func(map[string]any, int) (mcpReply, error), func() error, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.URL, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	if err = mcpAuth(req, target); err != nil {
		return nil, nil, err
	}
	response, err := client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	media, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if response.StatusCode != http.StatusOK || media != "text/event-stream" {
		response.Body.Close()
		return nil, nil, errors.New("MCP SSE connection rejected")
	}
	scanner := bufio.NewScanner(io.LimitReader(response.Body, 512<<10))
	scanner.Buffer(make([]byte, 4096), 256<<10)
	event, err := readMCPEvent(scanner)
	if err != nil || event.name != "endpoint" {
		response.Body.Close()
		return nil, nil, errors.New("MCP SSE did not supply a POST endpoint")
	}
	ref, err := url.Parse(event.data)
	if err != nil {
		response.Body.Close()
		return nil, nil, errors.New("invalid MCP SSE POST endpoint")
	}
	destination := req.URL.ResolveReference(ref)
	if !sameMCPOrigin(req.URL, destination) || destination.User != nil || destination.Fragment != "" {
		response.Body.Close()
		return nil, nil, errors.New("MCP SSE POST endpoint outside approved origin")
	}
	target.URL = destination.String()
	exchange := func(request map[string]any, wanted int) (mcpReply, error) {
		var out mcpReply
		res, err := mcpPost(ctx, client, target, "", "", request)
		if err != nil {
			return out, err
		}
		res.Body.Close()
		if res.StatusCode != http.StatusAccepted && res.StatusCode != http.StatusOK {
			return out, errors.New("MCP SSE POST rejected")
		}
		if wanted == 0 {
			return out, nil
		}
		for {
			event, err := readMCPEvent(scanner)
			if err != nil {
				return out, err
			}
			out = mcpReply{}
			if json.Unmarshal([]byte(event.data), &out) == nil && out.ID == wanted {
				if len(out.Error) != 0 && string(out.Error) != "null" {
					return out, errors.New("MCP SSE response failed")
				}
				return out, nil
			}
		}
	}
	return exchange, response.Body.Close, nil
}
