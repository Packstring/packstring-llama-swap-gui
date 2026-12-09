//go:build llamaswap_integration

package main

// This test is opt-in because it starts the supplied llama-swap binary.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/packstring/packstring/internal/configstore"
	"github.com/packstring/packstring/internal/history"
	"github.com/packstring/packstring/internal/logstore"
	"github.com/packstring/packstring/internal/membreak"
	"github.com/packstring/packstring/internal/metrics"
	"github.com/packstring/packstring/internal/supervisor"
	"github.com/packstring/packstring/internal/swapclient"
)

const fakeUpstreamSource = "package main\n\n" +
	"import (\n\t\"encoding/json\"\n\t\"flag\"\n\t\"fmt\"\n\t\"io\"\n\t\"net/http\"\n\t\"os\"\n\t\"os/signal\"\n\t\"strings\"\n\t\"syscall\"\n)\n\n" +
	"var model = flag.String(\"model\", \"fake\", \"model id\")\n" +
	"var port = flag.String(\"port\", \"0\", \"listen port\")\n" +
	"var fail = flag.Bool(\"fail\", false, \"exit before becoming healthy\")\n" +
	"var verbosity = flag.Int(\"lv\", 0, \"log verbosity\")\n\n" +
	"func main() {\n" +
	"\tflag.Parse()\n" +
	"\t_ = verbosity\n" +
	"\tif *fail { fmt.Printf(\"load failed for %s: missing test model\\n\", *model); os.Exit(23) }\n" +
	"\tfmt.Printf(\"loading model /fake/%s.gguf\\n\", *model)\n" +
	"\tfmt.Println(\"CPU model buffer size = 12.00 MiB\")\n" +
	"\tfmt.Println(\"Vulkan0 model buffer size = 100.00 MiB\")\n" +
	"\tfmt.Println(\"Vulkan0 KV buffer size = 20.00 MiB\")\n" +
	"\tfmt.Println(\"Vulkan0 compute buffer size = 30.00 MiB\")\n" +
	"\tfmt.Println(\"loading draft model /fake/draft.gguf\")\n" +
	"\tfmt.Println(\"Vulkan0 model buffer size = 5.00 MiB\")\n" +
	"\tfmt.Printf(\"server listening on 127.0.0.1:%s\\n\", *port)\n" +
	"\tmux := http.NewServeMux()\n" +
	"\tmux.HandleFunc(\"/health\", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK); _, _ = w.Write([]byte(\"{\\\"status\\\":\\\"ok\\\"}\")) })\n" + "\tmux.HandleFunc(\"/v1/models\", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]any{\"object\":\"list\", \"data\":[]any{map[string]any{\"id\":*model, \"object\":\"model\", \"owned_by\":\"fake\", \"name\":*model}}}) })\n" +
	"\tmux.HandleFunc(\"/slots\", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, []any{map[string]any{\"id\":0, \"is_processing\":false}}) })\n" +
	"\tmux.HandleFunc(\"/metrics\", func(w http.ResponseWriter, r *http.Request) { w.Header().Set(\"Content-Type\", \"text/plain\"); _, _ = io.WriteString(w, \"llama_prompt_tokens_total 3\\n\") })\n" +
	"\tmux.HandleFunc(\"/v1/embeddings\", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]any{\"object\":\"list\", \"model\":*model, \"data\":[]any{map[string]any{\"object\":\"embedding\", \"index\":0, \"embedding\":[]float64{0.1,0.2}}}, \"usage\":map[string]any{\"prompt_tokens\":2, \"total_tokens\":2}}) })\n" +
	"\tmux.HandleFunc(\"/v1/completions\", completion)\n\t\tmux.HandleFunc(\"/v1/chat/completions\", completion)\n" +
	"\tsrv := &http.Server{Addr:\"127.0.0.1:\"+*port, Handler:mux}; go func(){ _ = srv.ListenAndServe() }()\n" +
	"\tsig := make(chan os.Signal, 1); signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT); <-sig; _ = srv.Close()\n}\n\n" +
	"func completion(w http.ResponseWriter, r *http.Request) {\n" +
	"\tb, _ := io.ReadAll(r.Body); stream := strings.Contains(string(b), \"\\\"stream\\\":true\")\n" +
	"\tfmt.Println(\"slot print_timing: id 0 | task 1 | prompt eval time = 25.00 ms / 3 tokens\")\n" +
	"\tif stream { w.Header().Set(\"Content-Type\", \"text/event-stream\"); fl, _ := w.(http.Flusher); for _, chunk := range []string{\"{\\\"id\\\":\\\"fake\\\",\\\"choices\\\":[{\\\"delta\\\":{\\\"content\\\":\\\"ok\\\"}}]}\", \"{\\\"id\\\":\\\"fake\\\",\\\"choices\\\":[{\\\"delta\\\":{},\\\"finish_reason\\\":\\\"stop\\\"}],\\\"usage\\\":{\\\"prompt_tokens\\\":3,\\\"completion_tokens\\\":2}}\"} { fmt.Fprintf(w, \"data: %s\\n\\n\", chunk); if fl != nil { fl.Flush() } }; _, _ = io.WriteString(w, \"data: [DONE]\\n\\n\")\n" +
	"\t} else { writeJSON(w, map[string]any{\"id\":\"fake\", \"object\":\"chat.completion\", \"model\":*model, \"choices\":[]any{map[string]any{\"index\":0, \"message\":map[string]string{\"role\":\"assistant\", \"content\":\"ok\"}, \"finish_reason\":\"stop\"}}, \"usage\":map[string]any{\"prompt_tokens\":3, \"completion_tokens\":2, \"total_tokens\":5}, \"timings\":map[string]any{\"prompt_n\":3, \"prompt_ms\":25.0, \"predicted_n\":2, \"predicted_ms\":50.0}}) }\n" +
	"\tfmt.Println(\"slot print_timing: id 0 | task 1 | eval time = 50.00 ms / 2 tokens\")\n}\n\n" +
	"func writeJSON(w http.ResponseWriter, v any) { w.Header().Set(\"Content-Type\", \"application/json\"); _ = json.NewEncoder(w).Encode(v) }\n"

func TestLlamaSwapCompatibility(t *testing.T) {
	bin := strings.TrimSpace(os.Getenv("PACKSTRING_LLAMASWAP_BIN"))
	if bin == "" {
		t.Skip("set PACKSTRING_LLAMASWAP_BIN to run the llama-swap integration test")
	}
	if _, err := os.Stat(bin); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(".gotmp", 0o755); err != nil {
		t.Fatal(err)
	}
	work, err := os.MkdirTemp(filepath.Join(".gotmp"), "llamaswap-compat-")
	if err != nil {
		t.Fatal(err)
	}
	work, err = filepath.Abs(work)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(work)
	fake := buildFakeUpstream(t, work)
	version, err := supervisor.Version(bin)
	if err != nil {
		t.Fatal(err)
	}
	listen := "127.0.0.1:18279"
	if strings.Contains(version, "277") {
		listen = "127.0.0.1:18277"
	}
	t.Logf("testing %s at %s", version, bin)

	peerPort := freePort(t)
	peer := exec.Command(fake, "--model", "peer-model", "--port", strconv.Itoa(peerPort))
	peer.Stdout, peer.Stderr = os.Stdout, os.Stderr
	if err := peer.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { stopProcess(peer) })
	waitHTTP(t, "http://127.0.0.1:"+strconv.Itoa(peerPort)+"/health", 5*time.Second)

	configPath := filepath.Join(work, "config.yaml")
	portMacro := "${PORT}"
	config := strings.Join([]string{
		"healthCheckTimeout: 15", "globalTTL: 0", "startPort: 18300", "logToStdout: both", "captureBuffer: 5",
		"store:", "  path: " + filepath.Join(work, "activity.db"), "  persistCaptures: true",
		"hooks:", "  on_startup:", "    preload:", "      - alpha",
		"models:", "  alpha:", "    cmd: |", fmt.Sprintf("      %s --model alpha --port %s -lv 4", fake, portMacro),
		"    name: Alpha", "    aliases: [alpha-alias]", "    description: initial", "    ttl: 0",
		"  beta:", "    cmd: |", fmt.Sprintf("      %s --model beta --port %s -lv 4", fake, portMacro), "    name: Beta", "    ttl: 0",
		"  broken:", "    cmd: |", fmt.Sprintf("      %s --model broken --port %s --fail -lv 4", fake, portMacro), "    ttl: 0",
		"  ttl-model:", "    cmd: |", fmt.Sprintf("      %s --model ttl-model --port %s -lv 4", fake, portMacro), "    ttl: 2",
		"peers:", "  peer-one:", fmt.Sprintf("    proxy: http://127.0.0.1:%d", peerPort), "    models: [peer-model]",
	}, string(rune(10)))
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}

	settings := &settingsStore{path: filepath.Join(work, "settings.json"), s: Settings{LlamaSwapPath: bin, ConfigPath: configPath, Listen: listen, RestoreLastModels: true}}
	useTestOplog(t, filepath.Join(work, "logs"))
	sup := newLocalSupervisor(settings)
	lanesSvc := NewLanesService(sup, nil)
	cfgSvc := NewConfigService(sup)
	cfgSvc.lanes = lanesSvc
	t.Cleanup(func() {
		cfgSvc.rejectMu.Lock()
		if cfgSvc.rejectCancel != nil {
			cfgSvc.rejectCancel()
		}
		cfgSvc.rejectMu.Unlock()
	})
	perfSvc := NewPerfService(sup)
	logSvc := NewLogService(oplog, sup)
	logSvc.onModelLine = func(model, line string, at time.Time) {
		lanesSvc.acceptLogLine(model, line, at)
		perfSvc.acceptLogLine(model, line, at)
	}
	historySvc := NewHistoryService(settings, sup)
	historySvc.store = history.NewStore(filepath.Join(work, "history"))
	historySvc.records = make(map[string]history.Activity)
	historySvc.transitions = nil
	historySvc.lastStates = make(map[string]string)
	t.Cleanup(func() { _ = historySvc.ServiceShutdown(); _ = logSvc.ServiceShutdown(); _ = sup.Stop() })
	if err := sup.Start(); err != nil {
		t.Fatalf("start: %v\\n%s", err, strings.Join(sup.Logs(40), "\\n"))
	}
	if err := logSvc.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := historySvc.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Logf("initial /running: %s", getText(t, sup.Info().URL+"/running"))

	waitRunning(t, sup, "alpha", "ready", 30*time.Second)
	if !contains(lanesSvc.RunningIDs(), "alpha") {
		t.Fatal("alpha missing from Packstring RunningIDs")
	}
	if !lanesSvc.Get().Running {
		t.Fatal("lanes view says llama-swap is not running")
	}

	client := swapclient.NewClient(sup.Info().URL, nil)
	models, err := client.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]bool)
	for _, model := range models {
		ids[model.ID] = true
	}
	for _, id := range []string{"alpha", "beta", "broken", "ttl-model", "peer-one/peer-model"} {
		if !ids[id] {
			t.Errorf("/v1/models missing %q: %+v", id, models)
		}
	}
	t.Logf("%s peer /v1/models status field present=%v", version, rawModelStatus(t, sup.Info().URL, "peer-one/peer-model"))

	if err := lanesSvc.Load("beta"); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, sup, "beta", "ready", 30*time.Second)
	waitStopped(t, sup, "alpha", 10*time.Second)
	if err := lanesSvc.Unload("beta"); err != nil {
		t.Fatal(err)
	}
	waitStopped(t, sup, "beta", 10*time.Second)
	if err := lanesSvc.Load("broken"); err != nil {
		t.Fatal(err)
	}
	waitCompatFor(t, 15*time.Second, func() bool { return lanesSvc.Get().LoadErrors["broken"] != "" })
	if err := lanesSvc.Load("ttl-model"); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, sup, "ttl-model", "ready", 30*time.Second)
	waitStopped(t, sup, "ttl-model", 12*time.Second)

	waitCompatFor(t, 5*time.Second, func() bool { historySvc.mu.Lock(); defer historySvc.mu.Unlock(); return historySvc.streamBase != "" })
	requestChat(t, sup.Info().URL, false)
	requestChat(t, sup.Info().URL, true)
	waitCompatFor(t, 10*time.Second, func() bool { return historySvc.Get(HistoryFilter{Limit: 10}).Total > 0 })
	page := historySvc.Get(HistoryFilter{Limit: 10})
	if len(page.Records) == 0 {
		t.Fatal("no Packstring history records")
	}
	latest := page.Records[0]
	if latest.Tokens.InputTokens == 0 || latest.Tokens.OutputTokens == 0 {
		t.Fatalf("history token counts missing: %+v", latest)
	}
	if latest.CaptureID == "" || !latest.HasCapture {
		t.Fatalf("capture metadata missing: %+v", latest)
	}
	if err := historySvc.SetBodiesEnabled(true); err != nil {
		t.Fatal(err)
	}
	if capture, err := historySvc.GetCapture(latest.CaptureID); err != nil || !strings.Contains(capture, "resp_body") {
		t.Fatalf("capture = %q, err=%v", capture, err)
	}
	if !hasTransition(historySvc, "alpha") {
		t.Fatal("/api/events did not produce a model transition")
	}
	rawActivity := getText(t, sup.Info().URL+"/api/metrics/activity?page=1&limit=10")
	t.Logf("%s Activity has draft_rounds=%v", version, strings.Contains(rawActivity, "draft_rounds"))
	if !json.Valid([]byte(rawActivity)) {
		t.Fatal("activity endpoint did not return JSON")
	}

	waitCompatFor(t, 10*time.Second, func() bool {
		entries, _ := oplog.Query(logstore.Filter{Sources: []string{logstore.Upstream}, Model: "alpha", Text: "model buffer", Limit: 50})
		return len(entries) > 0
	})
	entries, err := oplog.Query(logstore.Filter{Sources: []string{logstore.Upstream}, Model: "alpha", Limit: 100})
	if err != nil || len(entries) == 0 {
		t.Fatalf("alpha log stream: %v (%d)", err, len(entries))
	}
	metricsText, err := client.Metrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(version, "v279") && metricsText == "" {
		t.Fatal("v279 /metrics was empty")
	}
	if _, err := metrics.Parse(metricsText); err != nil {
		t.Fatalf("/metrics parse: %v\\n%s", err, metricsText)
	}
	if strings.Contains(version, "v277") && len(perfSvc.Get().Models) == 0 {
		t.Fatal("v277 performance fallback did not report model data")
	}
	t.Logf("%s /metrics bytes=%d perf models=%d", version, len(metricsText), len(perfSvc.Get().Models))

	doc, err := configstore.New(configPath).Load()
	if err != nil {
		t.Fatal(err)
	}
	previewText, err := configstore.SetValue(doc.Text, []string{"models", "alpha", "description"}, "reloaded")
	if err != nil {
		t.Fatal(err)
	}
	result, err := cfgSvc.Save(previewText, doc.Hash, false)
	if err != nil || !result.Saved {
		t.Fatalf("preview save: %+v, %v", result, err)
	}
	waitRunning(t, sup, "alpha", "ready", 35*time.Second)
	checkDoc, _ := configstore.New(configPath).Load()
	if !strings.Contains(checkDoc.Text, "description: reloaded") {
		t.Fatalf("previewed config was not saved:\\n%s", checkDoc.Text)
	}

	if err := sup.Stop(); err != nil {
		t.Fatal(err)
	}
	if st := sup.Info(); st.State != supervisor.Stopped {
		t.Fatalf("after unload-all/stop: %+v", st)
	}
	if strings.Contains(version, "v279") && os.Getenv("PACKSTRING_LLAMA_SERVER") != "" && os.Getenv("PACKSTRING_TEST_GGUF") != "" {
		runRealCPU(t, work, os.Getenv("PACKSTRING_LLAMA_SERVER"), os.Getenv("PACKSTRING_TEST_GGUF"))
	}
}

func buildFakeUpstream(t *testing.T, work string) string {
	t.Helper()
	src, bin := filepath.Join(work, "fake-upstream.go"), filepath.Join(work, "fake-upstream")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if err := os.WriteFile(src, []byte(fakeUpstreamSource), 0o644); err != nil {
		t.Fatal(err)
	}
	// Use the toolchain running this test, falling back to go on PATH.
	goBin := filepath.Join(runtime.GOROOT(), "bin", "go")
	if _, err := os.Stat(goBin); err != nil {
		goBin = "go"
	}
	cmd := exec.Command(goBin, "build", "-o", bin, src)
	cmd.Dir = work
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake upstream: %v\n%s", err, out)
	}
	return bin
}

func runRealCPU(t *testing.T, work, server, gguf string) {
	t.Helper()
	configPath := filepath.Join(work, "real-cpu.yaml")
	config := strings.Join([]string{"healthCheckTimeout: 300", "startPort: 18400", "logToStdout: upstream", "models:", "  real-cpu:", fmt.Sprintf("    cmd: %s -m %s --device none -ngl 0 --ctx-size 2048 --parallel 1 -t 6 -lv 4 --port ${PORT}", server, gguf)}, string(rune(10)))
	if err := os.WriteFile(configPath, []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	settings := &settingsStore{path: filepath.Join(work, "real-settings.json"), s: Settings{LlamaSwapPath: os.Getenv("PACKSTRING_LLAMASWAP_BIN"), ConfigPath: configPath, Listen: "127.0.0.1:18279"}}
	sup := newLocalSupervisor(settings)
	useTestOplog(t, filepath.Join(work, "real-logs"))
	lanesSvc, perfSvc := NewLanesService(sup, nil), NewPerfService(sup)
	logSvc := NewLogService(oplog, sup)
	logSvc.onModelLine = func(model, line string, at time.Time) {
		lanesSvc.acceptLogLine(model, line, at)
		perfSvc.acceptLogLine(model, line, at)
	}
	t.Cleanup(func() { _ = logSvc.ServiceShutdown(); _ = sup.Stop() })
	if err := sup.Start(); err != nil {
		t.Fatal(err)
	}
	if err := logSvc.ServiceStartup(context.Background(), application.ServiceOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := lanesSvc.Load("real-cpu"); err != nil {
		t.Fatal(err)
	}
	waitRunning(t, sup, "real-cpu", "ready", 12*time.Minute)
	requestChatModel(t, sup.Info().URL, "real-cpu", false)
	waitCompatFor(t, 15*time.Second, func() bool { view := perfSvc.Get(); return len(view.Models) > 0 && view.Models[0].LastRequest != nil })
	logText := readLogText(t, oplog, "real-cpu")
	if got := membreak.Parse(logText); got.TotalMiB <= 0 {
		t.Fatalf("direct membreak parse empty: %+v\nlog:\n%s", got, logText)
	}
	t.Logf("real CPU memory breakdown: %+v; perf: %+v", membreak.Parse(logText), perfSvc.Get())
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return p
}
func stopProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Signal(os.Interrupt)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = cmd.Process.Kill()
		<-done
	}
}
func waitHTTP(t *testing.T, endpoint string, timeout time.Duration) {
	t.Helper()
	waitCompatFor(t, timeout, func() bool {
		resp, err := http.Get(endpoint)
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	})
}

// newLocalSupervisor never drives an installed Windows service.
// NewSupervisorService sends every command to the PackstringLlamaSwap service
// when it is installed, which would stop and restart the user's real
// llama-swap instead of the binary under test.
func newLocalSupervisor(settings *settingsStore) *SupervisorService {
	sup := NewSupervisorService(settings)
	sup.remote = nil
	sup.serviceInstalled = false
	sup.serviceError = ""
	return sup
}

func waitRunning(t *testing.T, sup *SupervisorService, id, want string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if runningState(sup.Info().URL, id) == want {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	body, _ := getBytes(sup.Info().URL + "/running")
	entries, _ := oplog.Query(logstore.Filter{Model: id, Limit: 100})
	var logText strings.Builder
	for _, entry := range entries {
		logText.WriteString(entry.Source + ": " + entry.Text + "\n")
	}
	t.Fatalf("%s never reached %q; /running=%s status=%+v logs:\n%s\nPackstring log:\n%s", id, want, body, sup.Info(), strings.Join(sup.Logs(40), "\n"), logText.String())
}
func waitStopped(t *testing.T, sup *SupervisorService, id string, timeout time.Duration) {
	t.Helper()
	waitCompatFor(t, timeout, func() bool { return runningState(sup.Info().URL, id) == "" })
}
func runningState(base, id string) string {
	b, err := getBytes(base + "/running")
	if err != nil {
		return ""
	}
	var body map[string]any
	if json.Unmarshal(b, &body) != nil {
		return ""
	}
	rows, _ := body["running"].([]any)
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		if row["model"] == id {
			return fmt.Sprint(row["state"])
		}
	}
	return ""
}
func waitCompatFor(t *testing.T, timeout time.Duration, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("condition did not become true within %s", timeout)
}
func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
func getBytes(endpoint string) ([]byte, error) {
	resp, err := http.Get(endpoint)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s", resp.Status)
	}
	return io.ReadAll(resp.Body)
}
func getText(t *testing.T, endpoint string) string {
	t.Helper()
	b, err := getBytes(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func requestChat(t *testing.T, base string, stream bool) {
	requestChatModel(t, base, "alpha", stream)
}
func requestChatModel(t *testing.T, base, model string, stream bool) {
	t.Helper()
	body := fmt.Sprintf("{\"model\":\"%s\",\"messages\":[{\"role\":\"user\",\"content\":\"hi\"}],\"max_tokens\":2,\"stream\":%t}", model, stream)
	req, err := http.NewRequest(http.MethodPost, base+"/v1/chat/completions", bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK || len(b) == 0 {
		t.Fatalf("chat stream=%v: %s %s", stream, resp.Status, b)
	}
}
func rawModelStatus(t *testing.T, base, id string) bool {
	t.Helper()
	b, err := getBytes(base + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if json.Unmarshal(b, &body) != nil {
		t.Fatal("bad /v1/models JSON")
	}
	rows, _ := body["data"].([]any)
	for _, raw := range rows {
		row, _ := raw.(map[string]any)
		if row["id"] == id {
			_, ok := row["status"]
			return ok
		}
	}
	t.Fatalf("model %q not found in raw list", id)
	return false
}
func hasTransition(s *HistoryService, id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, transition := range s.transitions {
		if transition.ID == id {
			return true
		}
	}
	return false
}
func readLogText(t *testing.T, store *logstore.Store, model string) string {
	t.Helper()
	entries, err := store.Query(logstore.Filter{Sources: []string{logstore.Upstream}, Model: model, Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, entry := range entries {
		b.WriteString(entry.Text)
		b.WriteByte('\n')
	}
	return b.String()
}

// useTestOplog points the package-wide oplog at a fresh store for this test
// and puts the old one back afterwards. Register it before the services that
// write to it, so cleanups stop them first.
func useTestOplog(t *testing.T, dir string) {
	t.Helper()
	old, store := oplog, logstore.New(dir)
	oplog = store
	t.Cleanup(func() {
		oplog = old
		store.Close()
	})
}
