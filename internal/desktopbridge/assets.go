package desktopbridge

import (
	_ "embed"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"regexp"
	"strings"
)

//go:embed assets/client.js
var clientScript string

//go:embed boot.js
var bootScript string

//go:embed embedded_browser.js
var embeddedBrowserScript string

//go:embed origin.js
var originScript string

//go:embed workspace_picker.js
var workspacePickerScript string

// Assets serves a dedicated Worker-only WebView. Do not attach management
// bindings to this surface: DSH plugins share its origin.
func (b *Bridge) Assets(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/__work/web-boot" {
		var report struct {
			Generation string
			Detail     string
		}
		if r.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&report) != nil {
			http.Error(w, "invalid boot report", 400)
			return
		}
		if report.Generation != b.Generation || b.ReportBoot == nil {
			http.Error(w, "expired boot report", 409)
			return
		}
		if err := b.ReportBoot(r.Context(), report.Generation, report.Detail); err != nil {
			http.Error(w, "boot report unavailable", 503)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" {
		http.Error(w, "method not allowed", 405)
		return
	}
	if r.URL.Path == "/__work/origin.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != "HEAD" {
			io.WriteString(w, originScript)
			if b.PickWorkspaceDirectory != nil {
				io.WriteString(w, "\n"+workspacePickerScript)
			}
		}
		return
	}
	if r.URL.Path == "/__work/embedded-browser.js" && b.EmbeddedBrowserVersion == EmbeddedBrowserRuntime {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		if r.Method != "HEAD" {
			io.WriteString(w, "globalThis.__DSH_WORK_EMBEDDED_VERSION__='"+EmbeddedBrowserRuntime+"';\n"+embeddedBrowserScript)
		}
		return
	}
	if r.URL.Path == "/__work/bridge.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		if r.Method != "HEAD" {
			io.WriteString(w, clientScript)
		}
		return
	}
	if r.URL.Path == "/__work/boot.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		if r.Method != "HEAD" {
			io.WriteString(w, bootScript)
		}
		return
	}
	u := *r.URL
	u.Scheme = ""
	u.Host = ""
	// Only the navigation URL carries our generation. DSH resource queries
	// include opaque combo syntax (??package/client.js) and must stay intact.
	if u.Path == "/" {
		query := u.Query()
		query.Del("generation")
		u.RawQuery = query.Encode()
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, b.Origin+u.String(), nil)
	if err != nil {
		http.Error(w, "bad request", 400)
		return
	}
	for _, name := range []string{"Accept", "Accept-Language", "Range", "If-Range", "If-None-Match", "If-Modified-Since"} {
		if b.EmbeddedBrowserVersion == EmbeddedBrowserRuntime && strings.HasPrefix(name, "If-") {
			continue
		}
		if value := r.Header.Get(name); value != "" {
			req.Header.Set(name, value)
		}
	}
	req.Header.Set("Origin", b.Origin)
	req.Header.Set("Accept-Encoding", "identity")
	response, err := b.Client.Do(req)
	if err != nil {
		http.Error(w, "Worker unavailable", 502)
		return
	}
	defer response.Body.Close()
	if b.EmbeddedBrowserVersion == EmbeddedBrowserRuntime && response.StatusCode == http.StatusOK && r.Method != "HEAD" {
		contentType := response.Header.Get("Content-Type")
		if strings.Contains(contentType, "javascript") || r.URL.Path == "/" && strings.Contains(contentType, "text/html") {
			data, err := io.ReadAll(io.LimitReader(response.Body, (64<<20)+1))
			if err != nil || len(data) > 64<<20 {
				http.Error(w, "CEF runtime projection unavailable", 503)
				return
			}
			text := string(data)
			if r.URL.Path == "/" {
				if strings.Count(text, "<head>") != 1 {
					http.Error(w, "CEF runtime bootstrap mismatch", 503)
					return
				}
				nonce := ""
				if match := regexp.MustCompile(`<script[^>]*\bnonce="([^"]+)"`).FindStringSubmatch(text); len(match) == 2 {
					nonce = ` nonce="` + html.EscapeString(match[1]) + `"`
				}
				text = strings.Replace(text, "<head>", `<head><script`+nonce+` src="/__work/embedded-browser.js"></script>`, 1)
			} else {
				text, err = projectEmbeddedBrowser(text)
				if err == nil {
					text, err = projectEmbeddedArtifact(text)
				}
				if err != nil {
					http.Error(w, err.Error(), 503)
					return
				}
			}
			copyWorkerAssetHeaders(w.Header(), response.Header)
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(response.StatusCode)
			io.WriteString(w, text)
			return
		}
	}
	copyWorkerAssetHeaders(w.Header(), response.Header)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(response.StatusCode)
	flush := http.NewResponseController(w).Flush
	buffer := make([]byte, 32<<10)
	for {
		n, readErr := response.Body.Read(buffer)
		if n > 0 {
			if _, writeErr := w.Write(buffer[:n]); writeErr != nil {
				return
			}
			_ = flush()
		}
		if readErr == io.EOF || readErr != nil {
			return
		}
	}
}
func copyWorkerAssetHeaders(destination, source http.Header) {
	for key, values := range source {
		if strings.EqualFold(key, "Set-Cookie") || strings.EqualFold(key, "Content-Length") {
			continue
		}
		for _, value := range values {
			destination.Add(key, value)
		}
	}
}
