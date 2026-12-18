package wiki

import (
	"encoding/json"
	"errors"
	"strings"

	"golang.org/x/net/html"
)

// A storage-v1 export is opt-in. A random empty "results" response must not
// mark the existing directory as missing.
func parseDirectory(data []byte) (wikiRemoteDirectory, error) {
	var out wikiRemoteDirectory
	bad := errors.New("invalid remote Wiki directory response")
	var doc struct {
		Format  string           `json:"format"`
		Pages   []wikiRemotePage `json:"pages"`
		Next    string           `json:"next"`
		Results []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Body  struct {
				Storage struct {
					Value string `json:"value"`
				} `json:"storage"`
			} `json:"body"`
			Links struct {
				WebUI string `json:"webui"`
			} `json:"_links"`
		} `json:"results"`
		Links struct {
			Next string `json:"next"`
		} `json:"_links"`
	}
	if len(data) > 2<<20 || json.Unmarshal(data, &doc) != nil {
		return out, bad
	}
	if doc.Pages != nil && doc.Format != "storage-v1" && len(doc.Pages) <= 100 {
		return wikiRemoteDirectory{Pages: doc.Pages, Next: doc.Next}, nil
	}
	if doc.Format != "storage-v1" || doc.Pages != nil || doc.Results == nil || len(doc.Results) > 100 || doc.Next != "" {
		return out, bad
	}
	out.Next = doc.Links.Next
	for _, result := range doc.Results {
		body, err := storageText(result.Body.Storage.Value)
		if err != nil || body == "" || !validRemotePageID(result.ID) || strings.TrimSpace(result.Title) == "" {
			return wikiRemoteDirectory{}, bad
		}
		out.Pages = append(out.Pages, wikiRemotePage{ID: result.ID, Title: result.Title, Body: body, URL: result.Links.WebUI})
	}
	return out, nil
}

func storageText(value string) (string, error) {
	root, err := html.Parse(strings.NewReader(value))
	if err != nil {
		return "", err
	}
	var b strings.Builder
	var visit func(*html.Node)
	visit = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		if n.Type == html.ElementNode {
			switch n.Data {
			case "head", "script", "style", "template", "iframe", "object", "svg", "form", "noscript", "ac:parameter":
				return
			case "br", "p", "li", "pre", "div", "h1", "h2", "h3", "h4", "h5", "h6", "tr", "td", "th":
				b.WriteByte('\n')
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			visit(c)
		}
	}
	visit(root)
	return strings.TrimSpace(b.String()), nil
}
