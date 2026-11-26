package runtime

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charlesbine/detent/internal/config"
)

type DiscoveredItem struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Label        string   `json:"label"`
	Source       string   `json:"source"`
	Origin       string   `json:"origin"`
	Domain       string   `json:"domain,omitempty"`
	State        string   `json:"state"`
	PID          int      `json:"pid,omitempty"`
	LastExitCode *int     `json:"lastExitCode,omitempty"`
	Schedule     string   `json:"schedule,omitempty"`
	Command      string   `json:"command,omitempty"`
	PlistPath    string   `json:"plistPath,omitempty"`
	WorkingDir   string   `json:"workingDir,omitempty"`
	StdoutPath   string   `json:"stdoutPath,omitempty"`
	StderrPath   string   `json:"stderrPath,omitempty"`
	Ports        []string `json:"ports,omitempty"`
	Uptime       string   `json:"uptime,omitempty"`
	MemoryBytes  int64    `json:"memoryBytes,omitempty"`
	CPUPercent   float64  `json:"cpuPercent,omitempty"`
	ManagedBy    string   `json:"managedBy,omitempty"`
	Detail       string   `json:"detail,omitempty"`
}

type DiscoveredSummary struct {
	Total     int            `json:"total"`
	Custom    int            `json:"custom"`
	Unmanaged int            `json:"unmanaged"`
	Running   int            `json:"running"`
	Failing   int            `json:"failing"`
	BySource  map[string]int `json:"bySource"`
}

type DiscoveryResponse struct {
	State     string            `json:"state"`
	ScannedAt string            `json:"scannedAt"`
	Summary   DiscoveredSummary `json:"summary"`
	Items     []DiscoveredItem  `json:"items"`
	Warnings  []string          `json:"warnings,omitempty"`
}

type processInfo struct {
	PID         int
	MemoryBytes int64
	CPUPercent  float64
	Uptime      string
	Command     string
}

type launchctlEntry struct {
	PID      int
	HasExit  bool
	ExitCode int
	Label    string
}

type plistMeta struct {
	Label                 string   `json:"Label"`
	Program               string   `json:"Program"`
	ProgramArguments      []string `json:"ProgramArguments"`
	RunAtLoad             bool     `json:"RunAtLoad"`
	KeepAlive             any      `json:"KeepAlive"`
	StartInterval         int      `json:"StartInterval"`
	StartCalendarInterval any      `json:"StartCalendarInterval"`
	WatchPaths            []string `json:"WatchPaths"`
	WorkingDirectory      string   `json:"WorkingDirectory"`
	StandardOutPath       string   `json:"StandardOutPath"`
	StandardErrorPath     string   `json:"StandardErrorPath"`
	Disabled              bool     `json:"Disabled"`
}

type listeningProcess struct {
	PID     int
	Command string
	Ports   []string
}

func DiscoverHost(ctx context.Context, cfg *config.Config) DiscoveryResponse {
	scanCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	username, homeDir := currentUserContext()
	uid := strconv.Itoa(os.Getuid())

	var (
		psMap      map[int]processInfo
		listeners  []listeningProcess
		portsByPID map[int][]string
		lcEntries  map[string]launchctlEntry
		cronItems  []DiscoveredItem
		brewItems  []DiscoveredItem
		dockerList []DiscoveredItem
		warningsMu sync.Mutex
		warnings   []string
	)
	addWarning := func(msg string) {
		if msg == "" {
			return
		}
		warningsMu.Lock()
		warnings = append(warnings, msg)
		warningsMu.Unlock()
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		psMap = snapshotProcesses(scanCtx)
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		listeners, portsByPID = snapshotListeners(scanCtx)
	}()

	if runtime.GOOS == "darwin" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var err error
			lcEntries, err = readLaunchctlList(scanCtx)
			if err != nil {
				addWarning("launchctl list unavailable")
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		cronItems = discoverCrontab(scanCtx)
	}()

	if runtime.GOOS != "darwin" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			brewItems = discoverBrewServices(scanCtx)
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		dockerList = discoverDockerContainers(scanCtx, cfg)
	}()

	wg.Wait()

	items := make([]DiscoveredItem, 0, 64)
	claimedPIDs := make(map[int]bool)

	if runtime.GOOS == "darwin" {
		launchdItems := discoverDarwinLaunchd(scanCtx, homeDir, username, uid, lcEntries, psMap, portsByPID)
		for _, item := range launchdItems {
			if item.PID > 0 {
				claimedPIDs[item.PID] = true
			}
			items = append(items, item)
		}
	}

	items = append(items, cronItems...)
	items = append(items, brewItems...)
	items = append(items, dockerList...)

	// Add unmanaged ad-hoc listening TCP processes not already owned by a launchd job.
	for _, lp := range listeners {
		if claimedPIDs[lp.PID] || isNoiseListenerProcess(lp.Command) {
			continue
		}
		info := psMap[lp.PID]
		cmd := sanitizeCommandString(info.Command)
		if cmd == "" {
			cmd = lp.Command
		}
		origin := classifyListenerOrigin(lp.Command, cmd, homeDir)
		item := DiscoveredItem{
			ID:          fmt.Sprintf("listener:%d", lp.PID),
			Name:        listenerDisplayName(lp.Command, cmd),
			Label:       lp.Command,
			Source:      "listener",
			Origin:      origin,
			Domain:      "tcp",
			State:       "running",
			PID:         lp.PID,
			Command:     cmd,
			Ports:       lp.Ports,
			Uptime:      info.Uptime,
			MemoryBytes: info.MemoryBytes,
			CPUPercent:  info.CPUPercent,
			Detail:      strings.Join(lp.Ports, ", "),
		}
		items = append(items, item)
	}

	// Cross-reference all discovered items with detent.yaml managed services.
	for i := range items {
		if items[i].ManagedBy == "" {
			items[i].ManagedBy = matchManagedService(cfg, items[i])
		}
		if items[i].ManagedBy != "" {
			items[i].Origin = "custom"
		}
	}

	sortDiscoveredItems(items)

	summary := buildDiscoverySummary(items)
	state := "ok"
	if len(warnings) > 0 {
		state = "partial"
	}
	return DiscoveryResponse{
		State:     state,
		ScannedAt: time.Now().UTC().Format(time.RFC3339),
		Summary:   summary,
		Items:     items,
		Warnings:  warnings,
	}
}

func currentUserContext() (string, string) {
	account, err := user.Current()
	if err == nil && account != nil {
		return strings.ToLower(account.Username), account.HomeDir
	}
	home, _ := os.UserHomeDir()
	return strings.ToLower(os.Getenv("USER")), home
}

func snapshotProcesses(ctx context.Context) map[int]processInfo {
	out := make(map[int]processInfo)
	cmdCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(cmdCtx, "ps", "-eo", "pid=,rss=,pcpu=,etime=,args=").Output()
	if err != nil {
		return out
	}
	return parseProcessSnapshot(raw)
}

func parseProcessSnapshot(raw []byte) map[int]processInfo {
	result := make(map[int]processInfo)
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		fields := splitNFields(line, 5)
		if len(fields) < 4 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid <= 0 {
			continue
		}
		rss, _ := strconv.ParseInt(fields[1], 10, 64)
		cpu, _ := strconv.ParseFloat(fields[2], 64)
		uptime := compactElapsed(fields[3])
		cmd := ""
		if len(fields) >= 5 {
			cmd = strings.TrimSpace(fields[4])
		}
		result[pid] = processInfo{
			PID:         pid,
			MemoryBytes: rss * 1024,
			CPUPercent:  cpu,
			Uptime:      uptime,
			Command:     cmd,
		}
	}
	return result
}

func splitNFields(line string, n int) []string {
	result := make([]string, 0, n)
	rest := strings.TrimSpace(line)
	for len(result) < n-1 && rest != "" {
		idx := strings.IndexAny(rest, " \t")
		if idx < 0 {
			result = append(result, rest)
			return result
		}
		result = append(result, rest[:idx])
		rest = strings.TrimSpace(rest[idx+1:])
	}
	if rest != "" {
		result = append(result, rest)
	}
	return result
}

func snapshotListeners(ctx context.Context) ([]listeningProcess, map[int][]string) {
	cmdCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(cmdCtx, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpcn").Output()
	if err != nil && len(raw) == 0 {
		return nil, map[int][]string{}
	}
	return parseLsofListeners(raw)
}

func parseLsofListeners(raw []byte) ([]listeningProcess, map[int][]string) {
	byPID := make(map[int]*listeningProcess)
	portSeen := make(map[int]map[string]bool)
	var order []int
	var currentPID int

	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := scanner.Text()
		if len(line) < 2 {
			continue
		}
		prefix, value := line[0], line[1:]
		switch prefix {
		case 'p':
			pid, err := strconv.Atoi(value)
			if err != nil || pid <= 0 {
				currentPID = 0
				continue
			}
			currentPID = pid
			if _, exists := byPID[pid]; !exists {
				byPID[pid] = &listeningProcess{PID: pid}
				portSeen[pid] = make(map[string]bool)
				order = append(order, pid)
			}
		case 'c':
			if lp, ok := byPID[currentPID]; ok && lp.Command == "" {
				lp.Command = strings.ReplaceAll(value, `\x20`, " ")
			}
		case 'n':
			if lp, ok := byPID[currentPID]; ok {
				addr := strings.TrimSpace(value)
				if addr != "" && !portSeen[currentPID][addr] {
					portSeen[currentPID][addr] = true
					lp.Ports = append(lp.Ports, addr)
				}
			}
		}
	}

	list := make([]listeningProcess, 0, len(order))
	portsMap := make(map[int][]string, len(order))
	for _, pid := range order {
		lp := byPID[pid]
		if len(lp.Ports) == 0 {
			continue
		}
		sort.Strings(lp.Ports)
		list = append(list, *lp)
		portsMap[pid] = lp.Ports
	}
	return list, portsMap
}

func readLaunchctlList(ctx context.Context) (map[string]launchctlEntry, error) {
	cmdCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(cmdCtx, "launchctl", "list").Output()
	if err != nil {
		return nil, err
	}
	return parseLaunchctlList(raw), nil
}

func parseLaunchctlList(raw []byte) map[string]launchctlEntry {
	entries := make(map[string]launchctlEntry)
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "PID") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		label := strings.Join(fields[2:], " ")
		if isAppleLaunchdLabel(label) {
			continue
		}
		entry := launchctlEntry{Label: label}
		if fields[0] != "-" {
			entry.PID, _ = strconv.Atoi(fields[0])
		}
		if fields[1] != "-" {
			if code, err := strconv.Atoi(fields[1]); err == nil {
				entry.HasExit = true
				entry.ExitCode = code
			}
		}
		entries[label] = entry
	}
	return entries
}

func isAppleLaunchdLabel(label string) bool {
	return strings.HasPrefix(label, "com.apple.") ||
		strings.HasPrefix(label, "application.") ||
		strings.HasPrefix(label, "0x")
}

func discoverDarwinLaunchd(
	ctx context.Context,
	homeDir, username, uid string,
	lcEntries map[string]launchctlEntry,
	psMap map[int]processInfo,
	portsByPID map[int][]string,
) []DiscoveredItem {
	type plistDir struct {
		path   string
		source string
		domain string
	}
	dirs := []plistDir{
		{path: filepath.Join(homeDir, "Library", "LaunchAgents"), source: "launchd-user", domain: "gui/" + uid},
		{path: "/Library/LaunchAgents", source: "launchd-global", domain: "gui/" + uid},
		{path: "/Library/LaunchDaemons", source: "launchd-daemon", domain: "system"},
	}

	items := make([]DiscoveredItem, 0, 48)
	seenUserLabels := make(map[string]bool)

	type daemonJob struct {
		index int
		label string
	}
	var daemonJobs []daemonJob

	for _, dir := range dirs {
		if dir.path == "" {
			continue
		}
		entries, err := os.ReadDir(dir.path)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".plist") {
				continue
			}
			fullPath := filepath.Join(dir.path, entry.Name())
			meta := readPlistMeta(ctx, fullPath)
			label := meta.Label
			if label == "" {
				label = strings.TrimSuffix(entry.Name(), ".plist")
			}
			if isAppleLaunchdLabel(label) {
				continue
			}
			if dir.source != "launchd-daemon" {
				seenUserLabels[label] = true
			}
			cmd := formatPlistCommand(meta)
			schedule := formatPlistSchedule(meta)
			source := dir.source
			domain := dir.domain
			displayName := friendlyLabelName(label)
			if strings.HasPrefix(strings.ToLower(label), "homebrew.mxcl.") {
				source = "brew"
				domain = "homebrew"
				displayName = strings.TrimPrefix(label, "homebrew.mxcl.")
			}
			item := DiscoveredItem{
				ID:         source + ":" + label,
				Name:       displayName,
				Label:      label,
				Source:     source,
				Origin:     classifyLaunchdOrigin(label, cmd, meta.WorkingDirectory, homeDir, username),
				Domain:     domain,
				State:      "stopped",
				Schedule:   schedule,
				Command:    cmd,
				PlistPath:  fullPath,
				WorkingDir: meta.WorkingDirectory,
				StdoutPath: meta.StandardOutPath,
				StderrPath: meta.StandardErrorPath,
			}

			if dir.source == "launchd-daemon" {
				if meta.Disabled {
					item.Detail = "disabled"
				} else {
					item.Detail = "system daemon"
				}
				daemonJobs = append(daemonJobs, daemonJob{index: len(items), label: label})
			} else if lc, loaded := lcEntries[label]; loaded {
				applyLaunchctlStatus(&item, lc, psMap, portsByPID)
			} else if meta.Disabled {
				item.Detail = "disabled"
			} else {
				item.Detail = "not loaded"
			}
			items = append(items, item)
		}
	}

	// Probe system LaunchDaemons concurrently using unprivileged `launchctl print system/<label>`.
	if len(daemonJobs) > 0 {
		var wg sync.WaitGroup
		sem := make(chan struct{}, 6)
		for _, job := range daemonJobs {
			wg.Add(1)
			go func(job daemonJob) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				probeSystemDaemon(ctx, &items[job.index], job.label, psMap, portsByPID)
			}(job)
		}
		wg.Wait()
	}

	// Add loaded non-Apple user session jobs that don't have a plist file (SMAppService / Login Item Helpers).
	for label, lc := range lcEntries {
		if seenUserLabels[label] || isAppleLaunchdLabel(label) {
			continue
		}
		cmd := ""
		if lc.PID > 0 {
			cmd = sanitizeCommandString(psMap[lc.PID].Command)
		}
		item := DiscoveredItem{
			ID:       "login-item:" + label,
			Name:     friendlyLabelName(label),
			Label:    label,
			Source:   "login-item",
			Origin:   classifyLaunchdOrigin(label, cmd, "", homeDir, username),
			Domain:   "gui/" + uid,
			State:    "scheduled",
			Schedule: "Login item / helper",
			Command:  cmd,
		}
		applyLaunchctlStatus(&item, lc, psMap, portsByPID)
		items = append(items, item)
	}

	return items
}

func readPlistMeta(ctx context.Context, path string) plistMeta {
	cmdCtx, cancel := context.WithTimeout(ctx, 1*time.Second)
	defer cancel()
	// plutil converts binary or XML plists to JSON on stdout; our struct only decodes
	// safe structural keys and never reads EnvironmentVariables.
	raw, err := exec.CommandContext(cmdCtx, "plutil", "-convert", "json", "-o", "-", path).Output()
	if err != nil {
		return plistMeta{}
	}
	return parsePlistJSON(raw)
}

func parsePlistJSON(raw []byte) plistMeta {
	var meta plistMeta
	_ = json.Unmarshal(raw, &meta)
	return meta
}

func applyLaunchctlStatus(item *DiscoveredItem, lc launchctlEntry, psMap map[int]processInfo, portsByPID map[int][]string) {
	if lc.PID > 0 {
		item.State = "running"
		item.PID = lc.PID
		if info, ok := psMap[lc.PID]; ok {
			item.Uptime = info.Uptime
			item.MemoryBytes = info.MemoryBytes
			item.CPUPercent = info.CPUPercent
			if item.Command == "" {
				item.Command = sanitizeCommandString(info.Command)
			}
		}
		if ports := portsByPID[lc.PID]; len(ports) > 0 {
			item.Ports = ports
		}
		item.Detail = fmt.Sprintf("pid %d", lc.PID)
		return
	}
	if lc.HasExit && lc.ExitCode != 0 {
		code := lc.ExitCode
		item.LastExitCode = &code
		item.State = "failing"
		item.Detail = fmt.Sprintf("last exit %d", code)
		return
	}
	item.State = "scheduled"
	if lc.HasExit {
		code := lc.ExitCode
		item.LastExitCode = &code
	}
	item.Detail = "loaded · idle"
}

func probeSystemDaemon(ctx context.Context, item *DiscoveredItem, label string, psMap map[int]processInfo, portsByPID map[int][]string) {
	cmdCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	raw, err := exec.CommandContext(cmdCtx, "launchctl", "print", "system/"+label).CombinedOutput()
	if err != nil {
		if item.Detail == "" || item.Detail == "system daemon" {
			item.Detail = "not loaded"
		}
		item.State = "stopped"
		return
	}
	text := string(raw)
	stateVal := fieldString(text, "state =")
	pid := fieldInt(text, "pid =")
	if pid > 0 || stateVal == "running" {
		item.State = "running"
		if pid > 0 {
			item.PID = pid
			if info, ok := psMap[pid]; ok {
				item.Uptime = info.Uptime
				item.MemoryBytes = info.MemoryBytes
				item.CPUPercent = info.CPUPercent
			}
			if ports := portsByPID[pid]; len(ports) > 0 {
				item.Ports = ports
			}
			item.Detail = fmt.Sprintf("pid %d", pid)
		} else {
			item.Detail = "running"
		}
		return
	}
	if code, ok := fieldExitCode(text, "last exit code ="); ok && code != 0 {
		item.LastExitCode = &code
		item.State = "failing"
		item.Detail = fmt.Sprintf("last exit %d", code)
		return
	}
	item.State = "scheduled"
	if stateVal != "" {
		item.Detail = stateVal
	} else {
		item.Detail = "loaded"
	}
}

func fieldString(text, prefix string) string {
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
		}
	}
	return ""
}

func fieldExitCode(text, prefix string) (int, bool) {
	val := fieldString(text, prefix)
	if val == "" || val == "(never exited)" {
		return 0, false
	}
	fields := strings.Fields(val)
	if len(fields) == 0 {
		return 0, false
	}
	code, err := strconv.Atoi(fields[0])
	if err != nil {
		return 0, false
	}
	return code, true
}

func discoverCrontab(ctx context.Context) []DiscoveredItem {
	cmdCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	raw, err := exec.CommandContext(cmdCtx, "crontab", "-l").Output()
	if err != nil || len(raw) == 0 {
		return nil
	}
	return parseCrontab(raw)
}

func parseCrontab(raw []byte) []DiscoveredItem {
	var items []DiscoveredItem
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	idx := 0
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// Skip environment variable assignments (never expose env vars).
		if eq := strings.IndexByte(line, '='); eq > 0 {
			before := strings.TrimSpace(line[:eq])
			if !strings.ContainsAny(before, " \t/*@") {
				continue
			}
		}
		var schedule, command string
		if strings.HasPrefix(line, "@") {
			fields := splitNFields(line, 2)
			if len(fields) < 2 {
				continue
			}
			schedule, command = fields[0], fields[1]
		} else {
			fields := splitNFields(line, 6)
			if len(fields) < 6 {
				continue
			}
			schedule = strings.Join(fields[:5], " ")
			command = fields[5]
		}
		idx++
		sanitized := sanitizeCommandString(command)
		name := cronDisplayName(sanitized, idx)
		items = append(items, DiscoveredItem{
			ID:       fmt.Sprintf("cron:%d", idx),
			Name:     name,
			Label:    fmt.Sprintf("crontab #%d", idx),
			Source:   "cron",
			Origin:   "custom",
			Domain:   "crontab",
			State:    "scheduled",
			Schedule: schedule,
			Command:  sanitized,
			Detail:   schedule,
		})
	}
	return items
}

func cronDisplayName(command string, idx int) string {
	fields := strings.Fields(command)
	for _, field := range fields {
		if strings.HasPrefix(field, "-") {
			continue
		}
		base := filepath.Base(field)
		switch base {
		case "sh", "bash", "zsh", "python", "python3", "node", "uv", "env", "ruby":
			continue
		default:
			if base != "" && base != "." && base != "/" {
				return base
			}
		}
	}
	if len(fields) > 0 {
		return filepath.Base(fields[0])
	}
	return fmt.Sprintf("Cron job #%d", idx)
}

func discoverBrewServices(ctx context.Context) []DiscoveredItem {
	brewBin, err := exec.LookPath("brew")
	if err != nil {
		return nil
	}
	cmdCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	raw, err := exec.CommandContext(cmdCtx, brewBin, "services", "list").Output()
	if err != nil {
		return nil
	}
	return parseBrewServicesList(raw)
}

func parseBrewServicesList(raw []byte) []DiscoveredItem {
	var items []DiscoveredItem
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "Name") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name, status := fields[0], strings.ToLower(fields[1])
		if status == "none" {
			continue
		}
		item := DiscoveredItem{
			ID:     "brew:" + name,
			Name:   name,
			Label:  "homebrew.mxcl." + name,
			Source: "brew",
			Origin: "custom",
			Domain: "homebrew",
			Detail: "brew " + status,
		}
		if len(fields) >= 4 {
			item.PlistPath = fields[3]
		}
		switch status {
		case "started":
			item.State = "running"
		case "error":
			item.State = "failing"
		case "scheduled":
			item.State = "scheduled"
		case "stopped":
			item.State = "stopped"
		default:
			item.State = "unknown"
		}
		items = append(items, item)
	}
	return items
}

func discoverDockerContainers(ctx context.Context, cfg *config.Config) []DiscoveredItem {
	dockerBin, err := exec.LookPath("docker")
	if err != nil {
		return nil
	}
	cmdCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(cmdCtx, dockerBin, "ps", "--format", "{{json .}}").Output()
	if err != nil || len(raw) == 0 {
		return nil
	}
	return parseDockerPS(raw, cfg)
}

func parseDockerPS(raw []byte, cfg *config.Config) []DiscoveredItem {
	var items []DiscoveredItem
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		var row struct {
			ID     string `json:"ID"`
			Names  string `json:"Names"`
			Image  string `json:"Image"`
			Status string `json:"Status"`
			Ports  string `json:"Ports"`
			Labels string `json:"Labels"`
		}
		if err := json.Unmarshal(line, &row); err != nil || row.Names == "" {
			continue
		}
		labels := parseDockerLabels(row.Labels)
		composeService := labels["com.docker.compose.service"]
		composeProject := labels["com.docker.compose.project"]
		var ports []string
		for _, part := range strings.Split(row.Ports, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				ports = append(ports, trimmed)
			}
		}
		detail := row.Status
		if row.Image != "" {
			detail = row.Image + " · " + row.Status
		}
		item := DiscoveredItem{
			ID:      "docker:" + row.Names,
			Name:    row.Names,
			Label:   row.Names,
			Source:  "docker",
			Origin:  "custom",
			Domain:  "docker",
			State:   "running",
			Command: row.Image,
			Ports:   ports,
			Detail:  detail,
		}
		if composeProject != "" && composeService != "" {
			item.WorkingDir = labels["com.docker.compose.project.working_dir"]
			item.Schedule = "compose:" + composeProject + "/" + composeService
		}
		if cfg != nil {
			for svcID, svc := range cfg.Services {
				if svc.Runtime.Kind == "compose" && (svc.Runtime.Service == composeService || svc.Runtime.Service == row.Names) {
					item.ManagedBy = svcID
					break
				}
			}
		}
		items = append(items, item)
	}
	return items
}

func parseDockerLabels(raw string) map[string]string {
	out := make(map[string]string)
	for _, pair := range strings.Split(raw, ",") {
		if k, v, ok := strings.Cut(pair, "="); ok {
			out[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	return out
}

func formatPlistCommand(meta plistMeta) string {
	if len(meta.ProgramArguments) > 0 {
		return sanitizeArgv(meta.ProgramArguments)
	}
	if meta.Program != "" {
		return meta.Program
	}
	return ""
}

func formatPlistSchedule(meta plistMeta) string {
	var parts []string
	if isKeepAliveTruthy(meta.KeepAlive) {
		parts = append(parts, "KeepAlive")
	}
	if meta.RunAtLoad {
		parts = append(parts, "RunAtLoad")
	}
	if meta.StartInterval > 0 {
		parts = append(parts, "Every "+formatIntervalSeconds(meta.StartInterval))
	}
	if cal := formatCalendarInterval(meta.StartCalendarInterval); cal != "" {
		parts = append(parts, cal)
	}
	if len(meta.WatchPaths) > 0 {
		parts = append(parts, fmt.Sprintf("WatchPaths (%d)", len(meta.WatchPaths)))
	}
	return strings.Join(parts, " · ")
}

func isKeepAliveTruthy(v any) bool {
	switch typed := v.(type) {
	case bool:
		return typed
	case map[string]any:
		return len(typed) > 0
	default:
		return false
	}
}

func formatIntervalSeconds(sec int) string {
	switch {
	case sec%86400 == 0:
		return fmt.Sprintf("%dd", sec/86400)
	case sec%3600 == 0:
		return fmt.Sprintf("%dh", sec/3600)
	case sec%60 == 0:
		return fmt.Sprintf("%dm", sec/60)
	default:
		return fmt.Sprintf("%ds", sec)
	}
}

func formatCalendarInterval(v any) string {
	if v == nil {
		return ""
	}
	formatOne := func(m map[string]any) string {
		hour, hasH := asInt(m["Hour"])
		minute, hasM := asInt(m["Minute"])
		weekday, hasW := asInt(m["Weekday"])
		day, hasD := asInt(m["Day"])
		timeStr := ""
		if hasH && hasM {
			timeStr = fmt.Sprintf("%02d:%02d", hour, minute)
		} else if hasH {
			timeStr = fmt.Sprintf("%02d:00", hour)
		} else if hasM {
			timeStr = fmt.Sprintf("Hourly :%02d", minute)
		}
		switch {
		case hasW:
			days := []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
			dayName := fmt.Sprintf("Day %d", weekday)
			if weekday >= 0 && weekday < len(days) {
				dayName = days[weekday]
			}
			if timeStr != "" {
				return dayName + " " + timeStr
			}
			return dayName
		case hasD:
			if timeStr != "" {
				return fmt.Sprintf("Day %d %s", day, timeStr)
			}
			return fmt.Sprintf("Day %d", day)
		case hasH:
			return "Daily " + timeStr
		case timeStr != "":
			return timeStr
		default:
			return "Calendar"
		}
	}
	switch typed := v.(type) {
	case map[string]any:
		return formatOne(typed)
	case []any:
		if len(typed) == 0 {
			return ""
		}
		if first, ok := typed[0].(map[string]any); ok {
			base := formatOne(first)
			if len(typed) > 1 {
				return fmt.Sprintf("%s (+%d)", base, len(typed)-1)
			}
			return base
		}
		return fmt.Sprintf("Calendar (%d)", len(typed))
	default:
		return ""
	}
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	default:
		return 0, false
	}
}

func sanitizeArgv(args []string) string {
	out := make([]string, 0, len(args))
	redactNext := false
	for _, arg := range args {
		if redactNext {
			out = append(out, "[redacted]")
			redactNext = false
			continue
		}
		if key, _, hasEq := strings.Cut(arg, "="); hasEq && looksSecretFlag(key) {
			out = append(out, key+"=[redacted]")
			continue
		}
		if strings.HasPrefix(arg, "-") && looksSecretFlag(arg) {
			out = append(out, arg)
			redactNext = true
			continue
		}
		out = append(out, arg)
	}
	return strings.Join(out, " ")
}

func sanitizeCommandString(cmd string) string {
	trimmed := strings.TrimSpace(cmd)
	if trimmed == "" {
		return ""
	}
	return sanitizeArgv(strings.Fields(trimmed))
}

func looksSecretFlag(flag string) bool {
	lower := strings.ToLower(strings.TrimLeft(flag, "-"))
	for _, needle := range []string{"token", "secret", "password", "passwd", "apikey", "api-key", "api_key", "auth", "bearer", "credential"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

func classifyLaunchdOrigin(label, command, workDir, homeDir, username string) string {
	lower := strings.ToLower(label)

	// Explicitly user-authored reverse-DNS namespaces.
	customPrefixes := []string{"local.", "com.terra.", "io.detent.", "dev.local.", "homebrew.mxcl."}
	if username != "" {
		customPrefixes = append(customPrefixes,
			"com."+username+".",
			"io."+username+".",
			"dev."+username+".",
			"me."+username+".",
			"org."+username+".",
			username+".",
		)
	}
	for _, prefix := range customPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return "custom"
		}
	}

	// Well-known third-party vendor prefixes & updater suffixes.
	vendorPrefixes := []string{
		"com.google.", "com.adobe.", "com.logi.", "com.logitech.", "com.valvesoftware.",
		"at.obdev.", "com.arturia.", "com.fxfactory.", "com.motionvfx.", "com.rogueamoeba.",
		"dev.orbstack.", "com.microsoft.", "com.anthropic.", "com.discord.", "com.1password.",
		"com.elgato.", "com.automattic.", "com.t3tools.", "ch.protonvpn.", "io.tailscale.",
		"net.imput.", "net.freemacsoft.", "io.robbie.", "com.openssh.", "com.docker.",
		"org.mozilla.", "com.spotify.", "com.slack.", "com.raycast.", "com.linear.",
		"com.figma.", "com.jetbrains.", "com.github.", "us.zoom.",
	}
	for _, prefix := range vendorPrefixes {
		if strings.HasPrefix(lower, prefix) {
			return "vendor"
		}
	}
	if strings.HasSuffix(lower, ".shipit") || strings.Contains(lower, "sparkle") || strings.Contains(lower, "updater") || hasAppleTeamPrefix(label) {
		return "vendor"
	}

	// If the script or working directory lives inside the user's home directory (and not inside .app or Library/Application Support),
	// treat it as a custom user script.
	if homeDir != "" {
		if pathLooksUserScript(workDir, homeDir) || commandLooksUserScript(command, homeDir) {
			return "custom"
		}
	}
	return "vendor"
}

func hasAppleTeamPrefix(label string) bool {
	dot := strings.IndexByte(label, '.')
	if dot != 10 {
		return false
	}
	prefix := label[:dot]
	for _, r := range prefix {
		if !((r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')) {
			return false
		}
	}
	return true
}

func pathLooksUserScript(path, homeDir string) bool {
	if path == "" || homeDir == "" {
		return false
	}
	if !strings.HasPrefix(path, homeDir+"/") && path != homeDir {
		return false
	}
	lower := strings.ToLower(path)
	if strings.Contains(lower, ".app/contents/") || strings.Contains(lower, "/library/application support/") || strings.Contains(lower, "/library/caches/") {
		return false
	}
	return true
}

func commandLooksUserScript(command, homeDir string) bool {
	if command == "" || homeDir == "" {
		return false
	}
	for _, tok := range strings.Fields(command) {
		if pathLooksUserScript(tok, homeDir) {
			return true
		}
	}
	return false
}

func isNoiseListenerProcess(command string) bool {
	lower := strings.ToLower(command)
	switch lower {
	case "rapportd", "controlcenter", "airplayxpchelper", "mdnsresponder", "sharingd", "identityservicesd", "windowserver", "loginwindow":
		return true
	default:
		return false
	}
}

func classifyListenerOrigin(procName, fullCommand, homeDir string) string {
	lowerProc := strings.ToLower(procName)
	lowerCmd := strings.ToLower(fullCommand)

	// Known desktop apps and agent runtimes go under vendor so custom scripts stand out.
	vendorNeedles := []string{
		"/applications/", ".app/contents/", "google chrome", "raycast", "logiplugin",
		"stream deck", "t3 code", "antigravity", "opencode", "agentdevice", "cursor",
		"code helper", "claude", "codex", "spotify", "discord", "1password", "slack",
		"ssh ", "/usr/bin/ssh",
	}
	for _, needle := range vendorNeedles {
		if strings.Contains(lowerCmd, needle) || strings.Contains(lowerProc, strings.TrimSpace(needle)) {
			return "vendor"
		}
	}
	if lowerProc == "ssh" || strings.HasPrefix(lowerProc, "antigravi") || strings.HasPrefix(lowerProc, "google") {
		return "vendor"
	}

	if commandLooksUserScript(fullCommand, homeDir) {
		return "custom"
	}
	for _, runtimePrefix := range []string{"python", "node", "bun", "deno", "ruby", "go", "uvicorn", "gunicorn", "flask", "caddy", "ollama", "nginx", "postgres", "redis"} {
		if strings.HasPrefix(lowerProc, runtimePrefix) {
			return "custom"
		}
	}
	return "vendor"
}

func listenerDisplayName(procName, fullCommand string) string {
	fields := strings.Fields(fullCommand)
	if len(fields) >= 2 {
		for _, field := range fields[1:] {
			if strings.HasPrefix(field, "-") {
				continue
			}
			base := filepath.Base(field)
			if base != "" && base != "." && base != "/" {
				return procName + " · " + base
			}
		}
	}
	return procName
}

func friendlyLabelName(label string) string {
	parts := strings.Split(label, ".")
	if len(parts) <= 1 {
		return label
	}
	// Drop reverse-DNS prefix like com.<user>.* or local.* when informative suffix exists.
	if len(parts) >= 3 && (parts[0] == "com" || parts[0] == "io" || parts[0] == "org" || parts[0] == "net" || parts[0] == "dev" || parts[0] == "ch" || parts[0] == "at") {
		return strings.Join(parts[2:], ".")
	}
	if parts[0] == "local" && len(parts) >= 2 {
		return strings.Join(parts[1:], ".")
	}
	return label
}

func matchManagedService(cfg *config.Config, item DiscoveredItem) string {
	if cfg == nil {
		return ""
	}
	for id, service := range cfg.Services {
		switch service.Runtime.Kind {
		case "launchd":
			if service.Runtime.Label != "" && service.Runtime.Label == item.Label {
				return id
			}
		case "docker":
			if service.Runtime.Container != "" && (service.Runtime.Container == item.Label || service.Runtime.Container == item.Name) {
				return id
			}
		case "process":
			if len(service.Runtime.Match) > 0 && item.Command != "" {
				matched := true
				for _, token := range service.Runtime.Match {
					if !strings.Contains(item.Command, token) {
						matched = false
						break
					}
				}
				if matched {
					return id
				}
			}
		}
	}
	return ""
}

func sortDiscoveredItems(items []DiscoveredItem) {
	stateRank := map[string]int{
		"failing":   0,
		"running":   1,
		"scheduled": 2,
		"stopped":   3,
		"unknown":   4,
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Origin != b.Origin {
			return a.Origin == "custom"
		}
		ra, rb := stateRank[a.State], stateRank[b.State]
		if ra != rb {
			return ra < rb
		}
		aManaged, bManaged := a.ManagedBy != "", b.ManagedBy != ""
		if aManaged != bManaged {
			return !aManaged
		}
		if a.Name != b.Name {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		return a.Label < b.Label
	})
}

func buildDiscoverySummary(items []DiscoveredItem) DiscoveredSummary {
	summary := DiscoveredSummary{
		Total:    len(items),
		BySource: make(map[string]int),
	}
	for _, item := range items {
		summary.BySource[item.Source]++
		if item.Origin == "custom" {
			summary.Custom++
		}
		if item.ManagedBy == "" {
			summary.Unmanaged++
		}
		switch item.State {
		case "running":
			summary.Running++
		case "failing":
			summary.Failing++
		}
	}
	return summary
}
