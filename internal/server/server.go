package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	detent "github.com/charlesbine/detent"
	"github.com/charlesbine/detent/internal/config"
	detentruntime "github.com/charlesbine/detent/internal/runtime"
	"github.com/charlesbine/detent/internal/store"
)

type Server struct {
	cfg        *config.Config
	store      *store.Store
	prober     *detentruntime.Prober
	revision   string
	branch     string
	serveUI    bool
	mu         sync.RWMutex
	activeMode string
	output     []ActionLine
	subs       map[chan []byte]struct{}
	overrides  map[string]string
	csrfToken  string
}

type Options struct{ ServeUI bool }

type State struct {
	Host           string       `json:"host"`
	Health         HealthCount  `json:"health"`
	ConfigRevision string       `json:"configRevision"`
	Branch         string       `json:"branch"`
	ActiveMode     string       `json:"activeMode"`
	Services       []Service    `json:"services"`
	Stacks         []Stack      `json:"stacks"`
	RecentOutput   []ActionLine `json:"recentOutput"`
	Modes          []Mode       `json:"modes"`
	ConfigPath     string       `json:"configPath"`
}

type HealthCount struct {
	Nominal int `json:"nominal"`
	Total   int `json:"total"`
}
type Service struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Health      string          `json:"health"`
	Endpoint    string          `json:"endpoint,omitempty"`
	Uptime      string          `json:"uptime"`
	Memory      string          `json:"memory"`
	Consumers   string          `json:"consumers,omitempty"`
	Runtime     string          `json:"runtime"`
	Detail      string          `json:"detail,omitempty"`
	CPUPercent  float64         `json:"cpuPercent"`
	MemoryBytes int64           `json:"memoryBytes"`
	Actions     []ServiceAction `json:"actions"`
	DependsOn   []string        `json:"dependsOn"`
}
type ServiceAction struct {
	ID           string   `json:"id"`
	Confirmation bool     `json:"confirmation"`
	Command      []string `json:"command"`
}
type Mode struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Confirmation bool     `json:"confirmation"`
	Started      []string `json:"started"`
	Stopped      []string `json:"stopped"`
	Command      []string `json:"command"`
}
type Stack struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	Runtime      string   `json:"runtime"`
	Services     []string `json:"services"`
	Health       string   `json:"health"`
	Resource     string   `json:"resource"`
	LastActionAt string   `json:"lastActionAt"`
	LastAction   string   `json:"lastAction"`
}
type ActionLine struct {
	At      string `json:"at"`
	Message string `json:"message"`
}

func New(cfg *config.Config, actionStore *store.Store, options Options) *Server {
	revision, branch := provenance(filepath.Dir(cfg.Path))
	activeMode := cfg.ActiveMode
	if activeMode == "" {
		activeMode = "local-ai"
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		panic(err)
	}
	return &Server{
		cfg: cfg, store: actionStore, prober: detentruntime.NewProber(), revision: revision,
		branch: branch, serveUI: options.ServeUI, activeMode: activeMode,
		output: []ActionLine{{At: time.Now().Format("15:04:05"), Message: "Detent is observing live runtime state"}},
		subs:   make(map[chan []byte]struct{}), overrides: make(map[string]string),
		csrfToken: hex.EncodeToString(tokenBytes),
	}
}

func (server *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", server.health)
	mux.HandleFunc("GET /api/v1/state", server.state)
	mux.HandleFunc("GET /api/v1/tailscale-serve", server.tailscaleServe)
	mux.HandleFunc("GET /api/v1/discovered", server.discovered)
	mux.HandleFunc("POST /api/v1/discovered/adopt", server.adoptDiscovered)
	mux.HandleFunc("GET /api/v1/session", server.session)
	mux.HandleFunc("GET /api/v1/events", server.events)
	mux.HandleFunc("POST /api/v1/services/{service}/actions/{action}", server.action)
	mux.HandleFunc("POST /api/v1/modes/{mode}/apply", server.applyMode)
	if server.serveUI {
		mux.Handle("/", server.frontend())
	}
	return securityHeaders(mux)
}

func (server *Server) session(response http.ResponseWriter, _ *http.Request) {
	http.SetCookie(response, &http.Cookie{Name: "detent_session", Value: server.csrfToken, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
	writeJSON(response, http.StatusOK, map[string]string{"csrfToken": server.csrfToken})
}

func (server *Server) health(response http.ResponseWriter, _ *http.Request) {
	writeJSON(response, http.StatusOK, map[string]any{"status": "ok", "role": role(server.serveUI)})
}

func (server *Server) state(response http.ResponseWriter, request *http.Request) {
	state := server.snapshot(request.Context())
	writeJSON(response, http.StatusOK, state)
}

func (server *Server) tailscaleServe(response http.ResponseWriter, request *http.Request) {
	response.Header().Set("Cache-Control", "no-store")
	writeJSON(response, http.StatusOK, detentruntime.InspectTailscaleServe(request.Context()))
}

func (server *Server) currentConfig() *config.Config {
	server.mu.RLock()
	defer server.mu.RUnlock()
	return server.cfg
}

func (server *Server) discovered(response http.ResponseWriter, request *http.Request) {
	response.Header().Set("Cache-Control", "no-store")
	writeJSON(response, http.StatusOK, detentruntime.DiscoverHost(request.Context(), server.currentConfig()))
}

func (server *Server) adoptDiscovered(response http.ResponseWriter, request *http.Request) {
	if !server.authorizeMutation(response, request) {
		return
	}
	var req config.AdoptRequest
	if err := json.NewDecoder(http.MaxBytesReader(response, request.Body, 64*1024)).Decode(&req); err != nil {
		writeError(response, http.StatusBadRequest, "invalid adoption payload")
		return
	}
	current := server.currentConfig()
	if current == nil || current.Path == "" {
		writeError(response, http.StatusBadRequest, "detent configuration path is unavailable")
		return
	}

	started := time.Now()
	updated, serviceID, err := config.AdoptService(current.Path, req)
	if err != nil {
		writeError(response, http.StatusBadRequest, err.Error())
		return
	}
	revision, branch := provenance(filepath.Dir(updated.Path))
	completed := time.Now()

	server.mu.Lock()
	server.cfg = updated
	server.revision = revision
	server.branch = branch
	server.output = []ActionLine{
		{At: completed.Format("15:04:05"), Message: "adopted " + serviceID + " into " + filepath.Base(updated.Path)},
	}
	server.mu.Unlock()

	if server.store != nil {
		_ = server.store.Record(context.Background(), store.ActionRun{
			Host:        updated.Host.ID,
			Service:     serviceID,
			Action:      "adopt",
			Revision:    revision,
			StartedAt:   started,
			CompletedAt: completed,
			ExitCode:    0,
			Output:      "added " + serviceID + " to " + filepath.Base(updated.Path),
		})
	}
	server.publish(map[string]any{"type": "config.updated", "service": serviceID})
	writeJSON(response, http.StatusOK, server.snapshot(request.Context()))
}

func (server *Server) snapshot(ctx context.Context) State {
	cfg := server.currentConfig()
	serviceIDs := sortedServiceKeys(cfg.Services)
	services := make([]Service, 0, len(serviceIDs))
	statuses := make(map[string]string, len(serviceIDs))
	nominal := 0
	observed := make([]detentruntime.Status, len(serviceIDs))
	var probes sync.WaitGroup
	for index, id := range serviceIDs {
		probes.Add(1)
		go func(index int, id string) {
			defer probes.Done()
			observed[index] = server.prober.Inspect(ctx, cfg, cfg.Services[id])
		}(index, id)
	}
	probes.Wait()
	for index, id := range serviceIDs {
		service := cfg.Services[id]
		status := observed[index]
		server.mu.RLock()
		if override, exists := server.overrides[id]; exists && service.Runtime.Kind == "static" {
			status.Health = override
		}
		server.mu.RUnlock()
		statuses[id] = status.Health
		if status.Health == "nominal" {
			nominal++
		}
		name := service.Display.Name
		if name == "" {
			name = humanize(id)
		}
		uptime := service.Uptime
		if uptime == "" {
			uptime = "—"
		}
		memory := service.Memory
		if memory == "" {
			memory = "—"
		}
		if status.Uptime != "" {
			uptime = status.Uptime
		}
		if status.MemoryBytes > 0 {
			memory = formatBytes(status.MemoryBytes)
		}
		actionIDs := sortedKeys(service.Actions)
		actions := make([]ServiceAction, 0, len(actionIDs))
		for _, actionID := range actionIDs {
			action := service.Actions[actionID]
			actions = append(actions, ServiceAction{ID: actionID, Confirmation: action.Confirmation == "required", Command: action.Command})
		}
		services = append(services, Service{ID: id, Name: name, Description: service.Display.Description, Health: status.Health, Endpoint: service.Display.Endpoint, Uptime: uptime, Memory: memory, Consumers: service.Consumers, Runtime: service.Runtime.Kind, Detail: status.Detail, CPUPercent: status.CPUPercent, MemoryBytes: status.MemoryBytes, Actions: actions, DependsOn: append([]string{}, service.DependsOn...)})
	}

	stackIDs := sortedStackKeys(cfg.Stacks)
	stacks := make([]Stack, 0, len(stackIDs))
	for _, id := range stackIDs {
		stack := cfg.Stacks[id]
		health := "nominal"
		for _, serviceID := range stack.Services {
			if statuses[serviceID] != "nominal" {
				health = statuses[serviceID]
				break
			}
		}
		name := stack.Name
		if name == "" {
			name = humanize(id)
		}
		var memory int64
		for _, serviceID := range stack.Services {
			for _, observed := range services {
				if observed.ID == serviceID {
					memory += observed.MemoryBytes
				}
			}
		}
		resource := stack.Resource
		if memory > 0 {
			resource = formatBytes(memory)
		}
		if resource == "" {
			resource = "—"
		}
		stacks = append(stacks, Stack{ID: id, Name: name, Description: stack.Description, Runtime: fmt.Sprintf("%d services", len(stack.Services)), Services: stack.Services, Health: health, Resource: resource, LastActionAt: "—", LastAction: "No actions recorded"})
	}
	server.mu.RLock()
	activeMode := server.activeMode
	output := append([]ActionLine(nil), server.output...)
	revision := server.revision
	branch := server.branch
	server.mu.RUnlock()
	if inferred := server.inferMode(statuses); inferred != "" {
		activeMode = inferred
	} else {
		activeMode = "custom"
	}
	var runs []store.ActionRun
	if server.store != nil {
		runs, _ = server.store.Recent(ctx, 12)
	}
	if len(runs) > 0 {
		output = make([]ActionLine, 0, len(runs))
		for _, run := range runs {
			message := fmt.Sprintf("%s %s", run.Action, run.Service)
			if run.ExitCode != 0 {
				message += fmt.Sprintf(" failed (%d)", run.ExitCode)
			} else {
				message += " completed"
			}
			output = append(output, ActionLine{At: run.CompletedAt.Format("15:04:05"), Message: message})
		}
		for i := range stacks {
			for _, run := range runs {
				if contains(stacks[i].Services, run.Service) {
					stacks[i].LastActionAt = run.CompletedAt.Format("Jan 2 15:04")
					stacks[i].LastAction = run.Action + " · " + run.Service
					break
				}
			}
		}
	}
	modeIDs := sortedKeys(cfg.Modes)
	sort.SliceStable(modeIDs, func(i, j int) bool { return cfg.Modes[modeIDs[i]].Order < cfg.Modes[modeIDs[j]].Order })
	modes := make([]Mode, 0, len(modeIDs))
	for _, id := range modeIDs {
		mode := cfg.Modes[id]
		name := mode.Name
		if name == "" {
			name = humanize(id)
		}
		modes = append(modes, Mode{ID: id, Name: name, Description: mode.Description, Confirmation: server.modeRequiresConfirmation(mode), Started: append([]string{}, mode.Started...), Stopped: append([]string{}, mode.Stopped...), Command: append([]string{}, mode.Action.Command...)})
	}
	return State{Host: cfg.Host.Name, Health: HealthCount{Nominal: nominal, Total: len(services)}, ConfigRevision: revision, Branch: branch, ActiveMode: activeMode, Services: services, Stacks: stacks, RecentOutput: output, Modes: modes, ConfigPath: cfg.Path}
}

func (server *Server) inferMode(statuses map[string]string) string {
	cfg := server.currentConfig()
	type candidate struct {
		id          string
		constraints int
		order       int
	}
	var matches []candidate
	for id, mode := range cfg.Modes {
		matched, constraints := true, 0
		for _, target := range mode.Started {
			for _, serviceID := range server.expand(target) {
				constraints++
				if statuses[serviceID] != "nominal" {
					matched = false
				}
			}
		}
		for _, target := range mode.Stopped {
			for _, serviceID := range server.expand(target) {
				constraints++
				if statuses[serviceID] == "nominal" {
					matched = false
				}
			}
		}
		if matched && constraints > 0 {
			matches = append(matches, candidate{id: id, constraints: constraints, order: mode.Order})
		}
	}
	if len(matches) == 0 {
		return ""
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].constraints == matches[j].constraints {
			return matches[i].order < matches[j].order
		}
		return matches[i].constraints > matches[j].constraints
	})
	return matches[0].id
}

func (server *Server) action(response http.ResponseWriter, request *http.Request) {
	if !server.authorizeMutation(response, request) {
		return
	}
	cfg := server.currentConfig()
	serviceID, actionID := request.PathValue("service"), request.PathValue("action")
	service, exists := cfg.Services[serviceID]
	if !exists {
		writeError(response, http.StatusNotFound, "unknown service")
		return
	}
	action, exists := service.Actions[actionID]
	if !exists {
		writeError(response, http.StatusNotFound, "action is not declared in configuration")
		return
	}
	if action.Confirmation == "required" && request.Header.Get("X-Detent-Confirmation") != "confirmed" {
		writeError(response, http.StatusConflict, "action requires explicit confirmation")
		return
	}
	if err := server.execute(request.Context(), serviceID, actionID, action); err != nil {
		writeError(response, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(response, http.StatusOK, server.snapshot(request.Context()))
}

func (server *Server) applyMode(response http.ResponseWriter, request *http.Request) {
	if !server.authorizeMutation(response, request) {
		return
	}
	cfg := server.currentConfig()
	modeID := request.PathValue("mode")
	mode, exists := cfg.Modes[modeID]
	if !exists {
		writeError(response, http.StatusNotFound, "unknown operating mode")
		return
	}
	if server.modeRequiresConfirmation(mode) && request.Header.Get("X-Detent-Confirmation") != "confirmed" {
		writeError(response, http.StatusConflict, "operating mode plan requires explicit confirmation")
		return
	}
	if len(mode.Action.Command) > 0 {
		if err := server.execute(request.Context(), "mode:"+modeID, "apply", mode.Action); err != nil {
			writeError(response, http.StatusInternalServerError, err.Error())
			return
		}
		server.mu.Lock()
		server.activeMode = modeID
		server.mu.Unlock()
		server.publish(map[string]any{"type": "mode.changed", "mode": modeID})
		writeJSON(response, http.StatusOK, server.snapshot(request.Context()))
		return
	}
	var stopping []string
	for _, target := range mode.Stopped {
		stopping = append(stopping, server.expand(target)...)
	}
	for _, serviceID := range server.orderedServices(stopping, true) {
		if action, ok := cfg.Services[serviceID].Actions["stop"]; ok {
			if err := server.execute(request.Context(), serviceID, "stop", action); err != nil {
				writeError(response, http.StatusInternalServerError, err.Error())
				return
			}
		}
	}
	var starting []string
	for _, target := range mode.Started {
		starting = append(starting, server.expand(target)...)
	}
	for _, serviceID := range server.orderedServices(starting, false) {
		if action, ok := cfg.Services[serviceID].Actions["start"]; ok {
			if err := server.execute(request.Context(), serviceID, "start", action); err != nil {
				writeError(response, http.StatusInternalServerError, err.Error())
				return
			}
		}
	}
	server.mu.Lock()
	server.activeMode = modeID
	server.mu.Unlock()
	server.publish(map[string]any{"type": "mode.changed", "mode": modeID})
	writeJSON(response, http.StatusOK, server.snapshot(request.Context()))
}

func (server *Server) authorizeMutation(response http.ResponseWriter, request *http.Request) bool {
	cookie, err := request.Cookie("detent_session")
	if err != nil || cookie.Value != server.csrfToken || request.Header.Get("X-Detent-CSRF") != server.csrfToken {
		writeError(response, http.StatusForbidden, "invalid session token")
		return false
	}
	if origin := request.Header.Get("Origin"); origin != "" {
		expectedHTTP, expectedHTTPS := "http://"+request.Host, "https://"+request.Host
		if origin != expectedHTTP && origin != expectedHTTPS {
			writeError(response, http.StatusForbidden, "cross-origin mutation rejected")
			return false
		}
	}
	return true
}

func (server *Server) modeRequiresConfirmation(mode config.OperatingMode) bool {
	cfg := server.currentConfig()
	if mode.Action.Confirmation == "required" {
		return true
	}
	for _, target := range mode.Stopped {
		for _, serviceID := range server.expand(target) {
			if action, ok := cfg.Services[serviceID].Actions["stop"]; ok && action.Confirmation == "required" {
				return true
			}
		}
	}
	return false
}

func (server *Server) expand(target string) []string {
	cfg := server.currentConfig()
	if stack, exists := cfg.Stacks[target]; exists {
		return stack.Services
	}
	if _, exists := cfg.Services[target]; exists {
		return []string{target}
	}
	return nil
}

func (server *Server) orderedServices(ids []string, reverse bool) []string {
	cfg := server.currentConfig()
	wanted := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		wanted[id] = struct{}{}
	}
	seen := make(map[string]bool, len(ids))
	ordered := make([]string, 0, len(ids))
	var visit func(string)
	visit = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		for _, dependency := range cfg.Services[id].DependsOn {
			if _, included := wanted[dependency]; included {
				visit(dependency)
			}
		}
		ordered = append(ordered, id)
	}
	for _, id := range ids {
		visit(id)
	}
	if reverse {
		for left, right := 0, len(ordered)-1; left < right; left, right = left+1, right-1 {
			ordered[left], ordered[right] = ordered[right], ordered[left]
		}
	}
	return ordered
}

func (server *Server) execute(parent context.Context, serviceID, actionID string, action config.Action) error {
	cfg := server.currentConfig()
	timeout := 60 * time.Second
	if action.Timeout != "" {
		parsed, err := time.ParseDuration(action.Timeout)
		if err != nil {
			return fmt.Errorf("invalid timeout: %w", err)
		}
		timeout = parsed
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	started := time.Now()
	cwd := cfg.Resolve(action.CWD)
	command := exec.CommandContext(ctx, action.Command[0], action.Command[1:]...)
	if cwd != "" {
		command.Dir = cwd
	}
	output, err := command.CombinedOutput()
	exitCode := 0
	if err != nil {
		exitCode = -1
		var exitError *exec.ExitError
		if errors.As(err, &exitError) {
			exitCode = exitError.ExitCode()
		}
	}
	completed := time.Now()
	text := strings.TrimSpace(string(output))
	if text == "" {
		if err == nil {
			text = fmt.Sprintf("%s completed", actionID)
		} else {
			text = err.Error()
		}
	}
	if len(text) > 64*1024 {
		text = text[:64*1024] + "\n[output truncated]"
	}
	server.mu.RLock()
	revision := server.revision
	server.mu.RUnlock()
	if server.store != nil {
		if recordErr := server.store.Record(context.Background(), store.ActionRun{Host: cfg.Host.ID, Service: serviceID, Action: actionID, Revision: revision, StartedAt: started, CompletedAt: completed, ExitCode: exitCode, Output: text}); recordErr != nil && err == nil {
			err = fmt.Errorf("record action history: %w", recordErr)
			exitCode = -1
		}
	}
	server.mu.Lock()
	server.output = []ActionLine{{At: started.Format("15:04:05"), Message: actionID + " requested for " + serviceID}, {At: completed.Format("15:04:05"), Message: text}}
	if err == nil && server.cfg.Services[serviceID].Runtime.Kind == "static" {
		switch actionID {
		case "stop":
			server.overrides[serviceID] = "stopped"
		case "start", "restart":
			server.overrides[serviceID] = "nominal"
		}
	}
	server.mu.Unlock()
	server.publish(map[string]any{"type": "action.completed", "service": serviceID, "action": actionID, "exitCode": exitCode})
	if err != nil {
		return fmt.Errorf("action failed: %w", err)
	}
	return nil
}

func (server *Server) events(response http.ResponseWriter, request *http.Request) {
	flusher, ok := response.(http.Flusher)
	if !ok {
		writeError(response, http.StatusInternalServerError, "streaming unavailable")
		return
	}
	response.Header().Set("Content-Type", "text/event-stream")
	response.Header().Set("Cache-Control", "no-cache")
	response.Header().Set("Connection", "keep-alive")
	channel := make(chan []byte, 8)
	server.mu.Lock()
	server.subs[channel] = struct{}{}
	server.mu.Unlock()
	defer func() { server.mu.Lock(); delete(server.subs, channel); server.mu.Unlock() }()
	fmt.Fprint(response, "event: connected\ndata: {}\n\n")
	flusher.Flush()
	for {
		select {
		case <-request.Context().Done():
			return
		case message := <-channel:
			fmt.Fprintf(response, "event: update\ndata: %s\n\n", message)
			flusher.Flush()
		}
	}
}

func (server *Server) publish(value any) {
	message, _ := json.Marshal(value)
	server.mu.RLock()
	defer server.mu.RUnlock()
	for channel := range server.subs {
		select {
		case channel <- message:
		default:
		}
	}
}

func (server *Server) frontend() http.Handler {
	root, err := fs.Sub(detent.Frontend, "dist/client")
	if err != nil {
		panic(err)
	}
	files := http.FileServer(http.FS(root))
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		path := strings.TrimPrefix(filepath.Clean(request.URL.Path), "/")
		if path == "." {
			path = "index.html"
		}
		if _, err := fs.Stat(root, path); err != nil {
			request.URL.Path = "/"
		}
		files.ServeHTTP(response, request)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("X-Content-Type-Options", "nosniff")
		response.Header().Set("Referrer-Policy", "same-origin")
		response.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data:; connect-src 'self'")
		next.ServeHTTP(response, request)
	})
}

func provenance(directory string) (string, string) {
	revision := git(directory, "rev-parse", "--short", "HEAD")
	branch := git(directory, "branch", "--show-current")
	if revision == "" {
		revision = "working-tree"
	}
	if branch == "" {
		branch = "local"
	}
	return revision, branch
}

func git(directory string, args ...string) string {
	command := exec.Command("git", append([]string{"-C", directory}, args...)...)
	output, err := command.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(output))
}

func sortedKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
func sortedServiceKeys(values map[string]config.Service) []string {
	keys := sortedKeys(values)
	sort.SliceStable(keys, func(i, j int) bool { return values[keys[i]].Order < values[keys[j]].Order })
	return keys
}
func sortedStackKeys(values map[string]config.Stack) []string {
	keys := sortedKeys(values)
	sort.SliceStable(keys, func(i, j int) bool { return values[keys[i]].Order < values[keys[j]].Order })
	return keys
}
func humanize(id string) string {
	words := strings.Fields(strings.ReplaceAll(id, "-", " "))
	for i := range words {
		words[i] = strings.ToUpper(words[i][:1]) + words[i][1:]
	}
	return strings.Join(words, " ")
}
func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
func formatBytes(value int64) string {
	const mib, gib = int64(1024 * 1024), int64(1024 * 1024 * 1024)
	if value >= gib {
		return fmt.Sprintf("%.2f GB", float64(value)/float64(gib))
	}
	if value >= mib {
		return fmt.Sprintf("%.0f MB", float64(value)/float64(mib))
	}
	if value >= 1024 {
		return fmt.Sprintf("%.0f KB", float64(value)/1024)
	}
	return fmt.Sprintf("%d B", value)
}
func role(serveUI bool) string {
	if serveUI {
		return "hub"
	}
	return "agent"
}
func writeJSON(response http.ResponseWriter, status int, value any) {
	response.Header().Set("Content-Type", "application/json")
	response.WriteHeader(status)
	_ = json.NewEncoder(response).Encode(value)
}
func writeError(response http.ResponseWriter, status int, message string) {
	writeJSON(response, status, map[string]string{"error": message, "status": strconv.Itoa(status)})
}
