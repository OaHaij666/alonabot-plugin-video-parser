package preview

import (
	"bytes"
	"net/url"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

type htmlSource struct {
	url, secureURL, mime string
}

type htmlPreview struct {
	page                 Result
	title                string
	openGraph            []htmlSource
	videoTags            []htmlSource
	structured, embedded []Result
}

// ExtractHTML reads Open Graph video tags, native video elements, schema.org
// VideoObject scripts and recognized JSON script payloads. The caller supplies
// the final document URL for resolving relative references.
func ExtractHTML(body []byte, pageURL *url.URL) (Result, error) {
	if len(body) > MaxDocumentBytes {
		return Result{}, ErrDocumentTooLarge
	}
	document, err := html.Parse(bytes.NewReader(trimDocument(body)))
	if err != nil {
		return Result{}, err
	}
	if isQzoneShare(pageURL) {
		return extractQzoneHTML(document).finish()
	}
	var preview htmlPreview
	for node := range document.Descendants() {
		if node.Type != html.ElementNode || node.Namespace != "" || insideTemplate(node) {
			continue
		}
		switch node.DataAtom {
		case atom.Title:
			if preview.title == "" {
				preview.title = nodeText(node)
			}
		case atom.Meta:
			preview.addMeta(node)
		case atom.Video:
			preview.addVideo(node)
		case atom.Script:
			preview.addScript(node, pageURL)
		}
	}
	if preview.page.Title == "" {
		preview.page.Title = preview.title
	}
	return preview.result(pageURL).finish()
}

func (h *htmlPreview) result(pageURL *url.URL) Result {
	// Prefer VideoObject's direct contentUrl and native video over social
	// previews. An Open Graph video without media evidence may be a player URL.
	for _, item := range h.structured {
		if item.MediaURL != "" {
			item.fillMetadata(h.page)
			return item
		}
	}
	for _, group := range []struct {
		sources  []htmlSource
		explicit bool
	}{{h.videoTags, true}, {h.openGraph, false}} {
		for _, source := range group.sources {
			for _, raw := range [2]string{source.secureURL, source.url} {
				if candidate := mediaURL(raw, source.mime, pageURL, group.explicit); candidate != "" {
					h.page.MediaURL = candidate
					return h.page
				}
			}
		}
	}
	for _, item := range h.embedded {
		if item.MediaURL != "" {
			item.fillMetadata(h.page)
			return item
		}
	}
	for _, item := range h.structured {
		h.page.fillMetadata(item)
	}
	for _, item := range h.embedded {
		h.page.fillMetadata(item)
	}
	return h.page
}

func (h *htmlPreview) addMeta(node *html.Node) {
	key := attr(node, "property")
	if key == "" {
		key = attr(node, "name")
	}
	content := attr(node, "content")
	if content == "" {
		return
	}
	switch strings.ToLower(key) {
	case "og:title":
		if h.page.Title == "" {
			h.page.Title = content
		}
	case "author":
		if h.page.Author == "" {
			h.page.Author = content
		}
	case "video:duration":
		if h.page.Duration == 0 {
			h.page.Duration = parseDuration(content)
		}
	case "og:video", "og:video:url":
		h.openGraph = append(h.openGraph, htmlSource{url: content})
	case "og:video:secure_url":
		if len(h.openGraph) == 0 {
			h.openGraph = append(h.openGraph, htmlSource{})
		}
		last := &h.openGraph[len(h.openGraph)-1]
		if last.secureURL == "" {
			last.secureURL = content
		}
	case "og:video:type":
		if len(h.openGraph) > 0 {
			last := &h.openGraph[len(h.openGraph)-1]
			if last.mime == "" {
				last.mime = content
			}
		}
	}
}

func (h *htmlPreview) addVideo(node *html.Node) {
	if src := attr(node, "src"); src != "" {
		h.videoTags = append(h.videoTags, htmlSource{url: src, mime: attr(node, "type")})
	}
	for source := range node.ChildNodes() {
		if source.Type == html.ElementNode && source.DataAtom == atom.Source {
			h.videoTags = append(h.videoTags, htmlSource{url: attr(source, "src"), mime: attr(source, "type")})
		}
	}
}

func (h *htmlPreview) addScript(node *html.Node, pageURL *url.URL) {
	if attr(node, "src") != "" {
		return
	}
	data := []byte(nodeText(node))
	kind, _, _ := strings.Cut(strings.ToLower(attr(node, "type")), ";")
	switch strings.TrimSpace(kind) {
	case "application/ld+json":
		if payload, err := decodeJSON(trimDocument(data)); err == nil {
			h.structured = append(h.structured, jsonVideo(payload, pageURL, 0, false, true))
		}
	case "application/json":
		if payload, err := decodeJSON(trimDocument(data)); err == nil {
			h.embedded = append(h.embedded, jsonVideo(payload, pageURL, 0, false, false))
		}
	case "", "text/javascript", "application/javascript":
		if result := extractKuaishouScript(data, pageURL); result.MediaURL != "" {
			h.embedded = append(h.embedded, result)
			return
		}
		if payload, ok := assignedJSON(data); ok {
			h.embedded = append(h.embedded, jsonVideo(payload, pageURL, 0, false, false))
		}
	}
}

func attr(node *html.Node, name string) string {
	for _, field := range node.Attr {
		if field.Namespace == "" && field.Key == name {
			return strings.TrimSpace(field.Val)
		}
	}
	return ""
}

func nodeText(node *html.Node) string {
	var out strings.Builder
	for child := range node.ChildNodes() {
		if child.Type == html.TextNode {
			out.WriteString(child.Data)
		}
	}
	return strings.TrimSpace(out.String())
}

func insideTemplate(node *html.Node) bool {
	for p := node.Parent; p != nil; p = p.Parent {
		if p.DataAtom == atom.Template {
			return true
		}
	}
	return false
}
