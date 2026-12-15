package desktopbridge

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestBootReportIsBoundToGenerationAndIndexIsNotEdited(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, "<html><head></head><body><div id=\"root\"></div></body></html>")
	}))
	defer upstream.Close()
	var received string
	bridge := &Bridge{Client: upstream.Client(), Origin: upstream.URL, Generation: "current",
		ReportBoot: func(_ context.Context, generation, detail string) error {
			received = generation + ":" + detail
			return nil
		},
	}
	page := httptest.NewRecorder()
	bridge.Assets(page, httptest.NewRequest("GET", "/", nil))
	if strings.Contains(page.Body.String(), "data-dsh-boot-spinner") || strings.Contains(page.Body.String(), "__WORK_GENERATION__") {
		t.Fatal("bridge edited the DSH index")
	}
	for _, generation := range []string{"old", "current"} {
		result := httptest.NewRecorder()
		bridge.Assets(result, httptest.NewRequest("POST", "/__work/web-boot", strings.NewReader(`{"Generation":"`+generation+`","Detail":"settingsScope"}`)))
		if generation == "old" && (result.Code != 409 || received != "") {
			t.Fatal("accepted stale report")
		}
		if generation == "current" && (result.Code != 204 || received != "current:settingsScope") {
			t.Fatal("lost current report")
		}
	}
}

func TestAssetsPreserveHEADAndRange(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/clip" {
			http.ServeContent(w, r, "clip.bin", time.Time{}, strings.NewReader("0123456789"))
			return
		}
		w.Header().Set("Content-Type", "text/html")
		if r.Method != "HEAD" {
			w.Write([]byte("<html><head></head><body>Workspace</body></html>"))
		}
	}))
	defer upstream.Close()
	bridge := &Bridge{Client: upstream.Client(), Origin: upstream.URL, Generation: "test"}
	head := httptest.NewRecorder()
	bridge.Assets(head, httptest.NewRequest("HEAD", "/", nil))
	if head.Code != 200 || head.Body.Len() != 0 {
		t.Fatalf("HEAD: status=%d body=%q", head.Code, head.Body.String())
	}
	request := httptest.NewRequest("GET", "/clip", nil)
	request.Header.Set("Range", "bytes=2-4")
	ranged := httptest.NewRecorder()
	bridge.Assets(ranged, request)
	if ranged.Code != 206 || ranged.Body.String() != "234" || ranged.Header().Get("Content-Range") != "bytes 2-4/10" {
		t.Fatalf("Range: status=%d body=%q headers=%v", ranged.Code, ranged.Body.String(), ranged.Header())
	}
}

func TestAssetsProxyIndexWithoutEditingHTMLAndServeInjectedScripts(t *testing.T) {
	const index = "<html><head></head><body>DSH</body></html>"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, index)
	}))
	defer upstream.Close()
	bridge := &Bridge{Client: upstream.Client(), Origin: upstream.URL, Generation: "g1"}

	page := httptest.NewRecorder()
	bridge.Assets(page, httptest.NewRequest("GET", "/?generation=g1", nil))
	if page.Code != http.StatusOK || page.Body.String() != index {
		t.Fatalf("index was rewritten: status=%d body=%q", page.Code, page.Body.String())
	}

	for _, path := range []string{"/__work/bridge.js?generation=g1", "/__work/boot.js?generation=g1", "/__work/origin.js?generation=g1"} {
		response := httptest.NewRecorder()
		bridge.Assets(response, httptest.NewRequest("GET", path, nil))
		if response.Code != http.StatusOK || !strings.Contains(response.Header().Get("Content-Type"), "text/javascript") || response.Body.Len() == 0 {
			t.Fatalf("bootstrap script %s: status=%d content-type=%q body length=%d", path, response.Code, response.Header().Get("Content-Type"), response.Body.Len())
		}
	}
}

func TestAssetsPreserveDSHComboURL(t *testing.T) {
	const resource = "/plugins/??@deepseek-ai/dsh-client-modules/client.js&rev=abc123"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI != resource {
			http.Error(w, "invalid combo URL", 400)
			return
		}
		w.Header().Set("Content-Type", "text/javascript")
		w.Write([]byte("bootstrap"))
	}))
	defer upstream.Close()
	bridge := &Bridge{Client: upstream.Client(), Origin: upstream.URL, Generation: "test"}
	response := httptest.NewRecorder()
	bridge.Assets(response, httptest.NewRequest("GET", resource, nil))
	if response.Code != 200 || response.Body.String() != "bootstrap" {
		t.Fatalf("bootstrap request corrupted: status=%d body=%q", response.Code, response.Body.String())
	}
}

func TestProxyHTTPUsesNormalRequestAndResponseBodies(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/echo" {
			http.Error(w, "bad request shape", http.StatusBadRequest)
			return
		}
		if r.Header.Get("Origin") != upstreamOrigin(r) || r.Header.Get("Cookie") != "" || r.Header.Get("X-DSH-Path") != "" {
			http.Error(w, "unsafe headers forwarded", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.Copy(w, r.Body)
	}))
	defer upstream.Close()
	bridge := &Bridge{Client: upstream.Client(), Origin: upstream.URL}
	request := httptest.NewRequest(http.MethodPost, "/echo?generation=stale", bytes.NewReader([]byte("payload")))
	request.Header.Set("Cookie", "secret=must-not-forward")
	request.Header.Set("X-DSH-Path", "/spoofed")
	response := httptest.NewRecorder()
	bridge.ProxyHTTP(response, request)
	if response.Code != http.StatusCreated || response.Body.String() != "payload" {
		t.Fatalf("proxy response: status=%d body=%q", response.Code, response.Body.String())
	}
}

func upstreamOrigin(r *http.Request) string {
	return "http://" + r.Host
}

func TestPinnedArtifactCompositionProjection(t *testing.T) {
	path := filepath.Join("..", "..", "tools", "dsh", "node_modules", "@deepseek-ai", "dsh-client-ui-sidebar-documentpreview", "lib", "client.js")
	fixture := os.Getenv("DSH_WORK_ARTIFACT_PROJECTION_FIXTURE")
	if fixture != "" {
		path = fixture
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) && fixture == "" {
		t.Skip("installed pinned runtime not supplied")
	}
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	projected, err := projectEmbeddedArtifact(source)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		if source != projected {
			t.Fatal("unsupported platform preview changed")
		}
		return
	}
	if source == projected || !strings.Contains(projected, "createArtifactPage(sessionId,tab.id,tab.signal)") || strings.Contains(projected, "openArtifact(resourceAddress)") {
		t.Fatal("real document occurrence or authority seam wrong")
	}
	if _, err = projectEmbeddedArtifact(strings.Replace(source, "function HtmlBody({", "function ChangedBody({", 1)); err == nil {
		t.Fatal("pinned seam drift admitted")
	}
	body := projected[strings.Index(projected, "function HtmlBody("):strings.Index(projected, "function LegacyHtmlBody(")]
	if !strings.Contains(source, `_deepseek_ai_dsh_client_ui_primitives_client=require("@deepseek-ai/dsh-client-ui-primitives/client")`) ||
		strings.Count(body, "_deepseek_ai_dsh_client_ui_primitives_client.Button") != 2 || !strings.Contains(body, "var(--dsh-work-control-gap-size)") || strings.Contains(body, `jsx)("button"`) || strings.Contains(body, "gap:8") {
		t.Fatal("artifact controls bypass public primitive or semantic spacing")
	}
	file := filepath.Join(t.TempDir(), "artifact.js")
	if err = os.WriteFile(file, []byte(projected), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("node", "--check", file).CombinedOutput(); err != nil {
		t.Fatal(err, string(output))
	}
}

func TestPinnedBrowserCompositionProjection(t *testing.T) {
	root := os.Getenv("DSH_WORK_BROWSER_RUNTIME_SOURCE")
	if root == "" {
		root = filepath.Join("..", "..", "tools", "dsh", "node_modules", "@deepseek-ai", "dsh-client-ui-sidebar-browser")
		if _, err := os.Stat(root); os.IsNotExist(err) {
			t.Skip("installed pinned runtime not supplied")
		}
	}
	data, e := os.ReadFile(filepath.Join(root, "lib", "client.js"))
	if e != nil {
		t.Fatal(e)
	}
	original := string(data)
	projected, e := projectEmbeddedBrowser(original)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(projected, `"aria-label":"Use for this conversation"`) || !strings.Contains(projected, "controlSelection") || projected == original || !strings.Contains(projected, "provider.createPage(sessionId, options)") || !strings.Contains(projected, "else if(desktop===void 0)installFrames(ctx,()=>createIframePage);") {
		t.Fatal("factory/default branches not preserved")
	}
	if strings.Contains(projected, `children:controlSelection.busy?"Selecting…":controlSelection.message`) || strings.Contains(projected, "4000") || !strings.Contains(projected, `className:Browser_module_css_default.tool, "aria-label":"Use for this conversation"`) || !strings.Contains(projected, `"aria-busy":controlSelection.busy`) || !strings.Contains(projected, `label:"Use for this conversation",side:"bottom"`) || !strings.Contains(projected, `role:controlSelection.error?"alert":"status"`) || !strings.Contains(projected, `whiteSpace:"normal",overflowWrap:"anywhere"`) {
		t.Fatal("feedback must wrap outside the short action and persist until retry")
	}
	if !strings.Contains(projected, "children:controlPaused?'Browser control is paused.'") || !strings.Contains(projected, "disabled:controlSelection.busy||controlPaused") || !strings.Contains(projected, "disabled:controlPaused||target===void 0") || !strings.Contains(projected, "\"aria-label\":t(`address.placeholder`),disabled:controlPaused") {
		t.Fatal("paused page controls or status missing")
	}
	syntaxFile := filepath.Join(t.TempDir(), "projected-client.js")
	if err := os.WriteFile(syntaxFile, []byte(projected), 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("node", "--check", syntaxFile).CombinedOutput(); err != nil {
		t.Fatal("invalid projected JavaScript", err, string(output))
	}
	if _, e := projectEmbeddedBrowser(strings.Replace(original, "this.page=options.createPage({", "this.page=changed({", 1)); e == nil {
		t.Fatal("changed runtime accepted")
	}
}
