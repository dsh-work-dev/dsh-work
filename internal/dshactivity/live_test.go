package dshactivity

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/local/dsh-work/internal/hostplugins"
	"github.com/local/dsh-work/internal/workeripc"
)

// Opt-in integration against the installed, pinned DSH web Worker. No model/API
// is contacted: a fixture appends real Session domain events inside that Worker.
func TestLiveDSHWorkerActivity(t *testing.T) {
	if os.Getenv("DSH_WORK_LIVE_TEST") != "1" {
		t.Skip("set DSH_WORK_LIVE_TEST=1 for installed DSH integration")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	cli := filepath.Join(root, "tools/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js")
	if override := os.Getenv("DSH_WORK_LIVE_DSH_CLI"); override != "" {
		cli = override
	}
	home := t.TempDir()
	b := New()
	petConfig, err := b.Begin("live-test")
	if err != nil {
		t.Fatal(err)
	}
	overlay := hostplugins.NewOverlay(filepath.Join(home, "host-plugins"), "development")
	patch, err := overlay.Prepare("live-test", map[string]map[string]string{
		"shell": {"generation": "live-test"}, "pet": petConfig,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	fixture := filepath.Join(home, "fixture.mjs")
	source := `export const inject=['sessions','sessionController','sessionQuery','webServer','sessionPersistence'];
export function apply(ctx,config){
let pending, resolve, answered;
ctx.effect(()=>ctx.webServer.register({kind:'exact',path:'/__dshwork/test',handler:async(req,res)=>{
if(req.headers['x-dsh-work-token']!==config.token){res.writeHead(403);res.end();return;}
const action=new URL(req.url,'http://localhost').searchParams.get('action');
try {if(action==='history') {const signal=AbortSignal.timeout(2000);const list=await ctx.sessionController.list({},signal);const observation=await ctx.sessionQuery.observeSession('pet-cold-fixture',{signal,projectionMode:'none'});try{res.writeHead(200);res.end(JSON.stringify({ids:list.items.map(item=>item.sessionId),eventCount:observation.events.length,header:observation.header,source:observation.source,attached:!!ctx.sessions.get('pet-cold-fixture')}));}finally{observation[Symbol.dispose]();}return;}
let session=ctx.sessions.get('pet-live-fixture');if(!session){await ctx.sessionController.create({sessionId:'pet-live-fixture',cwd:config.cwd});session=ctx.sessions.get('pet-live-fixture');}
if(action==='prepare-cold') {let cold=ctx.sessions.get('pet-cold-fixture');if(!cold){await ctx.sessionController.create({sessionId:'pet-cold-fixture',cwd:config.cwd});cold=ctx.sessions.get('pet-cold-fixture');}cold.append('turn/start',{turn:1});cold.append('turn/end',{turn:1,reason:{kind:'completed'}});}
else if(action==='phase-thinking') {session.append('turn/start',{turn:2});session.append('step/start',{turn:2,step:1});}
else if(action==='phase-tools') {session.append('tool/call',{turn:2,step:1,callId:'a',name:'read_file',arguments:'{}'});session.append('tool/call',{turn:2,step:1,callId:'b',name:'apply_patch',arguments:'{}'});}
else if(action==='phase-one-result') {session.append('tool/result',{turn:2,step:1,message:{id:'result-a',role:'tool',toolCallId:'a',source:{kind:'tool',callId:'a'},isError:true,content:[]},error:{name:'FixtureError',code:'RECOVERABLE',reason:'retry'}},{surfaceOp:'append'});}
else if(action==='phase-last-result') {session.append('tool/result',{turn:2,step:1,message:{id:'result-b',role:'tool',toolCallId:'b',source:{kind:'tool',callId:'b'},content:[]}},{surfaceOp:'append'});}
else if(action==='answer') {resolve?.({answers:[]});pending?.abort();}
else if(action==='question'||action==='approval'||action==='plan-review') {
pending=new AbortController();const request={agent:{id:session.id},signal:pending.signal,toolName:'fixture',reason:'Allow fixture?',questions:[{id:'q',question:'Choose a format',...(action==='plan-review'?{intent:{kind:'plan-review'}}:{})}]};
void ctx.waterfall(action==='approval'?'approval/request':'user-questions/request',request,()=>new Promise(r=>{resolve=r;})).then(value=>{answered=value;});
} else {session.append('turn/start',{turn:1});const reason=action==='error'?{kind:'error',error:{code:'UNKNOWN',message:'fixture failure'}}:{kind:action||'completed'};session.append('turn/end',{turn:1,reason});}
await ctx.sessionPersistence.flush();
res.writeHead(200);res.end(JSON.stringify({answered}));}catch(error){res.writeHead(500);res.end([String(error),...(error?.errors??[]).map(String)].join(': '));}}}));}`
	if err = os.WriteFile(fixture, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	addFixture := func(path string) error {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var patches []map[string]any
		if err := json.Unmarshal(data, &patches); err != nil {
			return err
		}
		fixtureURL := (&url.URL{Scheme: "file", Path: "/" + strings.TrimPrefix(filepath.ToSlash(fixture), "/")}).String()
		patches = append(patches, map[string]any{"insert": []any{map[string]any{"id": "pet-live-fixture", "name": fixtureURL, "config": map[string]string{"token": b.token, "cwd": home}}}})
		data, err = json.Marshal(patches)
		if err != nil {
			return err
		}
		return os.WriteFile(path, data, 0600)
	}
	if err = addFixture(patch); err != nil {
		t.Fatal(err)
	}
	port := 1
	carrier, err := workeripc.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = carrier.Close() }()
	patch, err = carrier.Prepare(filepath.Join(home, "carrier"), cli, patch)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", cli, "--profile", "web", "--patch", patch, "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--no-open")
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "DSH_HOME="+filepath.Join(home, "dsh-home"))
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = cmd.Stdout
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	defer func() { cancel(); <-done }()
	urls := make(chan string, 1)
	logs := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(output)
		scanner.Buffer(make([]byte, 4096), 1<<20)
		var lines []string
		pattern := regexp.MustCompile(`http://127\.0\.0\.1:[0-9]+/\?token=[A-Za-z0-9_-]+`)
		for scanner.Scan() {
			line := scanner.Text()
			if u := pattern.FindString(line); u != "" {
				select {
				case urls <- u:
				default:
				}
			}
			if len(lines) < 40 {
				lines = append(lines, pattern.ReplaceAllString(line, "[Worker URL]"))
			}
		}
		logs <- strings.Join(lines, "\n")
	}()
	var authURL string
	select {
	case authURL = <-urls:
	case <-done:
		t.Fatalf("DSH failed: %s", <-logs)
	case <-ctx.Done():
		cancel()
		<-done
		t.Fatalf("DSH startup timed out: %s", <-logs)
	}
	b.Start(ctx, authURL, carrier.HTTP)
	deadline := time.Now().Add(12 * time.Second)
	for !b.Snapshot().Connected && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if !b.Snapshot().Connected {
		t.Fatal("DSH plugin did not serve authenticated activity")
	}
	// The dual-face module must be in the real browser boot graph, not only loaded on Host.
	index, err := b.client.Get(b.origin + "/")
	if err != nil {
		t.Fatal(err)
	}
	indexBody, _ := io.ReadAll(index.Body)
	index.Body.Close()
	if !strings.Contains(string(indexBody), "@dsh-work/pet") {
		t.Fatal("pet client missing from DSH boot graph")
	}
	b.mu.Lock()
	client, origin, token := b.client, b.origin, b.token
	b.mu.Unlock()
	quitState, err := b.InspectQuit(ctx, "live-test")
	if err != nil || quitState != (QuitInspection{}) {
		t.Fatalf("idle real Schedule service: quit inspection = %+v, %v", quitState, err)
	}
	remote := func(method string, args map[string]any) json.RawMessage {
		t.Helper()
		id := "dsh-work-rc1-" + strings.ReplaceAll(method, "/", "-")
		body, _ := json.Marshal(map[string]any{"type": "client-request", "rpcId": id, "method": method, "payload": map[string]any{"args": args}})
		request, _ := http.NewRequestWithContext(ctx, http.MethodPost, origin+"/api/"+method, bytes.NewReader(body))
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set("Origin", origin)
		response, err := client.Do(request)
		if err != nil {
			t.Fatalf("DSH Remote %s failed: %v", method, err)
		}
		defer response.Body.Close()
		var envelope struct {
			Type   string `json:"type"`
			RPCID  string `json:"rpcId"`
			Result struct {
				OK    bool            `json:"ok"`
				Value json.RawMessage `json:"value"`
				Error *struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				} `json:"error"`
			} `json:"result"`
		}
		if response.StatusCode != http.StatusOK || json.NewDecoder(response.Body).Decode(&envelope) != nil {
			t.Fatalf("DSH Remote %s returned HTTP %d", method, response.StatusCode)
		}
		if envelope.Type != "server-response" || envelope.RPCID != id || !envelope.Result.OK || len(envelope.Result.Value) == 0 {
			if envelope.Result.Error != nil {
				t.Fatalf("DSH Remote %s rejected: %s %s", method, envelope.Result.Error.Code, envelope.Result.Error.Message)
			}
			t.Fatalf("DSH Remote %s returned an invalid envelope", method)
		}
		return envelope.Result.Value
	}
	bundlesJSON := remote("pluginManager/listBundles", map[string]any{})
	var accountState struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(remote("account/getState", map[string]any{}), &accountState); err != nil || (accountState.Status != "signed-out" && accountState.Status != "credential-stored") {
		t.Fatalf("DSH account state has an unexpected shape: %+v (%v)", accountState, err)
	}
	var bundles []struct {
		Name     string `json:"name"`
		Enabled  bool   `json:"enabled"`
		Optional bool   `json:"optional"`
	}
	if err := json.Unmarshal(bundlesJSON, &bundles); err != nil {
		t.Fatalf("decode RC1 bundle inventory: %v", err)
	}
	const voiceBundle = "@deepseek-ai/dsh-experimental-voice-input-bundle"
	voiceAvailable := false
	for _, bundle := range bundles {
		if bundle.Name == voiceBundle && bundle.Optional {
			voiceAvailable = true
			if bundle.Enabled {
				remote("pluginManager/setBundleEnabled", map[string]any{"name": voiceBundle, "enabled": false})
			}
			break
		}
	}
	if !voiceAvailable {
		t.Fatal("RC1 did not expose the official Voice Input bundle as an optional bundle")
	}
	remote("pluginManager/setBundleEnabled", map[string]any{"name": voiceBundle, "enabled": true})
	var voiceEntries []struct {
		EntryID    string `json:"entryId"`
		ModuleName string `json:"moduleName"`
		Enabled    bool   `json:"enabled"`
		PatchID    string `json:"patchId"`
	}
	if err := json.Unmarshal(remote("pluginManager/listPlugins", map[string]any{}), &voiceEntries); err != nil {
		t.Fatalf("decode RC1 plugin inventory: %v", err)
	}
	voiceEntry := ""
	for _, entry := range voiceEntries {
		if strings.Contains(entry.ModuleName, "dsh-experimental-speech-to-text-sensevoice") && entry.Enabled && entry.EntryID != "" && entry.PatchID != "" {
			voiceEntry = entry.EntryID
			break
		}
	}
	if voiceEntry == "" {
		t.Fatal("enabled Voice Input bundle did not expose an addressable SenseVoice plugin entry")
	}
	remote("pluginManager/setPluginEnabled", map[string]any{"id": voiceEntry, "enabled": false})
	remote("pluginManager/setPluginEnabled", map[string]any{"id": voiceEntry, "enabled": true})
	remote("pluginManager/setBundleEnabled", map[string]any{"name": voiceBundle, "enabled": false})
	t.Logf("DSH account/getState and official plugin lifecycle are available (account status: %s)", accountState.Status)
	req, _ := http.NewRequestWithContext(ctx, "GET", origin+"/__dshwork/test", nil)
	req.Header.Set("X-DSH-Work-Token", token)
	req.Header.Set("Origin", origin)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("fixture status %d: %s", resp.StatusCode, body)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		s := b.Snapshot()
		if len(s.Sessions) > 0 && s.Sessions[0].State == "idle" && s.Sessions[0].Outcome == "completed" {
			t.Log("Actual DSH Session turn/start → turn/end → authenticated Host activity: completed/idle")
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(b.Snapshot().Sessions) == 0 || b.Snapshot().Sessions[0].State != "idle" || b.Snapshot().Sessions[0].Outcome != "completed" {
		t.Fatal("completion did not reach pet")
	}
	var fixtureAction string
	request := func(action string) {
		fixtureAction = action
		req, _ := http.NewRequestWithContext(ctx, "GET", origin+"/__dshwork/test?action="+action, nil)
		req.Header.Set("X-DSH-Work-Token", token)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		responseBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("fixture %s: %d %s", action, resp.StatusCode, responseBody)
		}
	}
	waitFor := func(check func(Activity) bool) {
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			s := b.Snapshot()
			if len(s.Sessions) > 0 && check(s.Sessions[0]) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		select {
		case <-done:
			t.Fatalf("Worker exited after %s: %s", fixtureAction, <-logs)
		default:
			t.Fatalf("expected activity not received after %s: %+v", fixtureAction, b.Snapshot())
		}
	}
	request("phase-thinking")
	waitFor(func(a Activity) bool { return a.WorkPhase == "thinking" && a.Running })
	request("phase-tools")
	waitFor(func(a Activity) bool { return a.WorkPhase == "working" && a.ToolActivity == "editing" })
	request("phase-one-result")
	waitFor(func(a Activity) bool {
		return a.WorkPhase == "working" && a.ToolActivity == "editing" && a.Outcome == ""
	})
	request("phase-last-result")
	waitFor(func(a Activity) bool { return a.WorkPhase == "result" && a.Running })
	for _, kind := range []string{"question", "approval", "plan-review"} {
		request(kind)
		waitFor(func(a Activity) bool {
			return a.Interaction != nil && a.Interaction.Kind == kind && a.State == "needs-input"
		})
		request("answer")
		waitFor(func(a Activity) bool { return a.Interaction == nil })
	}
	for _, outcome := range []string{"aborted", "blocked", "error", "max-tokens", "interrupted"} {
		request(outcome)
		waitFor(func(a Activity) bool { return a.Outcome == outcome })
	}
	request("completed")
	waitFor(func(a Activity) bool { return a.Outcome == "completed" && a.State != "running" })
	openCommands := make(chan map[string]string, 1)
	b.SetNavigation(func(_, window string) (string, error) { return window, nil }, func(window, name string, ttl time.Duration, data any) {
		if window == "workspace" && name == "dsh-open-session" && ttl == 15*time.Second {
			openCommands <- data.(map[string]string)
		}
	})
	if err := b.Open(ctx, "pet-live-fixture", "workspace"); err != nil {
		t.Fatal(err)
	}
	select {
	case command := <-openCommands:
		if command["sessionId"] != "pet-live-fixture" {
			t.Fatalf("open command = %#v", command)
		}
	case <-ctx.Done():
		t.Fatal("open command not sent")
	}
	clientSync := func(input any) map[string]any {
		body, _ := json.Marshal(input)
		req, _ := http.NewRequestWithContext(ctx, "POST", origin+"/__dshwork/pet-activity-client", bytes.NewReader(body))
		req.Header.Set("Origin", origin)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("browser sync: %d", resp.StatusCode)
		}
		var data map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
			t.Fatal(err)
		}
		return data
	}
	if response := clientSync(map[string]any{"sessions": []any{}}); len(response) != 0 {
		t.Fatalf("pet activity client response = %#v", response)
	}
	// Raw webServer routes must explicitly retain DSH's cookie trust fence.
	anonymous, _ := http.NewRequestWithContext(ctx, "POST", origin+"/__dshwork/pet-activity-client", strings.NewReader(`{}`))
	anonymous.Header.Set("Origin", origin)
	anonymousClient := &http.Client{Transport: carrier.HTTP}
	unauthorized, err := anonymousClient.Do(anonymous)
	if err != nil {
		t.Fatal(err)
	}
	unauthorized.Body.Close()
	if unauthorized.StatusCode != 401 {
		t.Fatalf("anonymous client route: %d", unauthorized.StatusCode)
	}
	request("prepare-cold")
	// A new Worker sees the completed Session only through persistence. This
	// exercises the RC1 cold-safe query observation rather than attached Session.events.
	if err := cmd.Process.Kill(); err != nil {
		t.Fatalf("stop first DSH Worker: %v", err)
	}
	<-done
	petConfig, err = b.Begin("live-test-restarted")
	if err != nil {
		t.Fatal(err)
	}
	patch, err = overlay.Prepare("live-test-restarted", map[string]map[string]string{
		"shell": {"generation": "live-test-restarted"}, "pet": petConfig,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := addFixture(patch); err != nil {
		t.Fatal(err)
	}
	if err := carrier.Close(); err != nil {
		t.Fatalf("close first Worker IPC transport: %v", err)
	}
	carrier, err = workeripc.New()
	if err != nil {
		t.Fatal(err)
	}
	patch, err = carrier.Prepare(filepath.Join(home, "carrier-restarted"), cli, patch)
	if err != nil {
		t.Fatal(err)
	}
	cmd = exec.CommandContext(ctx, "node", cli, "--profile", "web", "--patch", patch, "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--no-open")
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "DSH_HOME="+filepath.Join(home, "dsh-home"))
	output, err = cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = cmd.Stdout
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done = make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	urls = make(chan string, 1)
	logs = make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(output)
		scanner.Buffer(make([]byte, 4096), 1<<20)
		var lines []string
		pattern := regexp.MustCompile(`http://127\.0\.0\.1:[0-9]+/\?token=[A-Za-z0-9_-]+`)
		for scanner.Scan() {
			line := scanner.Text()
			if u := pattern.FindString(line); u != "" {
				select {
				case urls <- u:
				default:
				}
			}
			if len(lines) < 40 {
				lines = append(lines, pattern.ReplaceAllString(line, "[Worker URL]"))
			}
		}
		logs <- strings.Join(lines, "\n")
	}()
	select {
	case authURL = <-urls:
	case <-done:
		t.Fatalf("restarted DSH failed: %s", <-logs)
	case <-ctx.Done():
		cancel()
		<-done
		t.Fatalf("restarted DSH startup timed out: %s", <-logs)
	}
	b.Start(ctx, authURL, carrier.HTTP)
	deadline = time.Now().Add(12 * time.Second)
	for !b.Snapshot().Connected && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if !b.Snapshot().Connected {
		t.Fatal("restarted DSH plugin did not serve authenticated activity")
	}
	b.mu.Lock()
	restartedClient, restartedOrigin, restartedToken := b.client, b.origin, b.token
	b.mu.Unlock()
	historyRequest, _ := http.NewRequestWithContext(ctx, http.MethodGet, restartedOrigin+"/__dshwork/test?action=history", nil)
	historyRequest.Header.Set("X-DSH-Work-Token", restartedToken)
	historyRequest.Header.Set("Origin", restartedOrigin)
	historyResponse, err := restartedClient.Do(historyRequest)
	if err != nil {
		t.Fatalf("inspect cold RC1 Session: %v", err)
	}
	historyBody, _ := io.ReadAll(historyResponse.Body)
	historyResponse.Body.Close()
	if historyResponse.StatusCode != http.StatusOK {
		t.Fatalf("inspect cold RC1 Session: HTTP %d %s", historyResponse.StatusCode, historyBody)
	}
	var coldHistory struct {
		IDs        []string `json:"ids"`
		EventCount int      `json:"eventCount"`
		Source     string   `json:"source"`
		Attached   bool     `json:"attached"`
		Header     struct {
			Version int `json:"version"`
		} `json:"header"`
	}
	if err := json.Unmarshal(historyBody, &coldHistory); err != nil || coldHistory.EventCount == 0 || coldHistory.Header.Version != 4 || coldHistory.Source != "prepared" || coldHistory.Attached || !slices.Contains(coldHistory.IDs, "pet-cold-fixture") {
		t.Fatalf("cold Session Query observation returned invalid history: %s (%v)", historyBody, err)
	}
	t.Logf("cold Session Query observation: %s", historyBody)
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, session := range b.Snapshot().Sessions {
			if session.SessionID == "pet-cold-fixture" && session.Outcome == "completed" && session.State == "idle" && session.Seq >= 0 {
				t.Log("Cold Session history was restored through sessionQuery.observeSession")
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("completed cold Session was not restored: %+v", b.Snapshot())
}
