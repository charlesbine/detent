package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/charlesbine/detent/internal/config"
	detentruntime "github.com/charlesbine/detent/internal/runtime"
)

func TestOrderedServicesRespectsDependencies(t *testing.T) {
	app := &Server{cfg: &config.Config{Services: map[string]config.Service{
		"caddy":       {},
		"ollama":      {},
		"open-webui":  {DependsOn: []string{"caddy", "ollama"}},
		"token-atlas": {DependsOn: []string{"open-webui"}},
	}}}
	input := []string{"caddy", "open-webui", "ollama", "token-atlas"}
	wantStart := []string{"caddy", "ollama", "open-webui", "token-atlas"}
	wantStop := []string{"token-atlas", "open-webui", "ollama", "caddy"}
	if got := app.orderedServices(input, false); !reflect.DeepEqual(got, wantStart) {
		t.Fatalf("start order = %v, want %v", got, wantStart)
	}
	if got := app.orderedServices(input, true); !reflect.DeepEqual(got, wantStop) {
		t.Fatalf("stop order = %v, want %v", got, wantStop)
	}
}

func TestAuthorizeMutationRequiresMatchingSessionAndOrigin(t *testing.T) {
	app := &Server{csrfToken: "secret"}
	request := httptest.NewRequest("POST", "http://127.0.0.1:7777/api/v1/test", nil)
	request.Header.Set("Origin", "http://127.0.0.1:7777")
	request.Header.Set("X-Detent-CSRF", "secret")
	request.AddCookie(&http.Cookie{Name: "detent_session", Value: "secret"})
	if !app.authorizeMutation(httptest.NewRecorder(), request) {
		t.Fatal("matching session rejected")
	}
	request.Header.Set("Origin", "https://attacker.example")
	response := httptest.NewRecorder()
	if app.authorizeMutation(response, request) || response.Code != 403 {
		t.Fatalf("cross-origin request accepted: %d", response.Code)
	}
}

func TestInferModeUsesObservedRuntime(t *testing.T) {
	app := &Server{cfg: &config.Config{Services: map[string]config.Service{"core": {}, "ai": {}}, Stacks: map[string]config.Stack{"all": {Services: []string{"core", "ai"}}}, Modes: map[string]config.OperatingMode{"sleep": {Order: 1, Stopped: []string{"all"}}, "dashboard": {Order: 2, Started: []string{"core"}, Stopped: []string{"ai"}}}}}
	if got := app.inferMode(map[string]string{"core": "nominal", "ai": "stopped"}); got != "dashboard" {
		t.Fatalf("inferMode = %q", got)
	}
}

func TestDiscoveredEndpointReturnsJSONWithNoStore(t *testing.T) {
	app := &Server{cfg: &config.Config{Host: config.Host{ID: "test", Name: "Test"}}}
	request := httptest.NewRequest("GET", "http://127.0.0.1:7777/api/v1/discovered", nil)
	recorder := httptest.NewRecorder()
	app.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var payload detentruntime.DiscoveryResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if payload.State != "ok" && payload.State != "partial" {
		t.Fatalf("unexpected state: %q", payload.State)
	}
	if payload.ScannedAt == "" || payload.Items == nil || payload.Summary.BySource == nil {
		t.Fatalf("incomplete discovery payload: %+v", payload)
	}
}

func TestAdoptDiscoveredEndpointWritesConfigAndReloadsState(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "detent.yaml")
	initial := `version: 1
host: { id: workstation, name: Workstation }
services: {}
stacks:
  automations:
    order: 1
    name: Automations
    services: []
`
	if err := os.WriteFile(cfgPath, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	app := &Server{
		cfg:       cfg,
		prober:    detentruntime.NewProber(),
		csrfToken: "tok",
		subs:      make(map[chan []byte]struct{}),
		overrides: make(map[string]string),
	}
	body := `{"id":"notes-site","name":"Notes Site","stack":"automations","source":"launchd-user","label":"local.notes.site","includeRestart":true}`
	req := httptest.NewRequest("POST", "http://127.0.0.1:7777/api/v1/discovered/adopt", strings.NewReader(body))
	req.Header.Set("Origin", "http://127.0.0.1:7777")
	req.Header.Set("X-Detent-CSRF", "tok")
	req.AddCookie(&http.Cookie{Name: "detent_session", Value: "tok"})
	rec := httptest.NewRecorder()
	app.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("adopt status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var state State
	if err := json.Unmarshal(rec.Body.Bytes(), &state); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if len(state.Services) != 1 || state.Services[0].ID != "notes-site" {
		t.Fatalf("unexpected services after adopt: %+v", state.Services)
	}
	if len(state.Services[0].Actions) != 1 || state.Services[0].Actions[0].ID != "restart" {
		t.Fatalf("expected restart action: %+v", state.Services[0].Actions)
	}
}
