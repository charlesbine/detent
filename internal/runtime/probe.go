package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/charlesbine/detent/internal/config"
)

type Status struct {
	Health      string
	Detail      string
	Uptime      string
	MemoryBytes int64
	CPUPercent  float64
}

type Prober struct{ client *http.Client }

func NewProber() *Prober { return &Prober{client: &http.Client{Timeout: 2 * time.Second}} }

func (p *Prober) Inspect(ctx context.Context, cfg *config.Config, service config.Service) Status {
	status := p.inspectRuntime(ctx, cfg, service.Runtime)
	if status.Health == "nominal" && service.Health.HTTP != "" {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, service.Health.HTTP, nil)
		if err != nil {
			status.Health, status.Detail = "degraded", err.Error()
			return status
		}
		response, err := p.client.Do(request)
		if err != nil {
			status.Health, status.Detail = "degraded", err.Error()
			return status
		}
		_ = response.Body.Close()
		if response.StatusCode >= 400 {
			status.Health, status.Detail = "degraded", response.Status
		} else {
			status.Detail = response.Status
		}
	}
	return status
}

func (p *Prober) inspectRuntime(ctx context.Context, cfg *config.Config, runtime config.Runtime) Status {
	switch runtime.Kind {
	case "static":
		health := runtime.Status
		if health == "" {
			health = "nominal"
		}
		return Status{Health: health, Detail: "declared demo state"}
	case "compose":
		return inspectCompose(ctx, cfg, runtime)
	case "docker":
		return inspectDockerContainer(ctx, runtime.Container)
	case "launchd":
		return inspectLaunchd(ctx, runtime)
	case "systemd":
		return commandStatus(ctx, "systemctl", "is-active", "--quiet", runtime.Unit)
	case "process":
		output, err := exec.CommandContext(ctx, "pgrep", "-f", strings.Join(runtime.Match, " ")).CombinedOutput()
		if err != nil {
			return Status{Health: "stopped", Detail: clean(output)}
		}
		fields := strings.Fields(string(output))
		if len(fields) == 0 {
			return Status{Health: "stopped"}
		}
		pid, _ := strconv.Atoi(fields[0])
		status := Status{Health: "nominal", Detail: fmt.Sprintf("pid %d", pid)}
		enrichProcess(ctx, &status, pid)
		return status
	default:
		return Status{Health: "degraded", Detail: fmt.Sprintf("unknown runtime %q", runtime.Kind)}
	}
}

func inspectLaunchd(ctx context.Context, runtime config.Runtime) Status {
	uid := strconv.Itoa(os.Getuid())
	targets := launchdPrintTargets(runtime.Domain, uid, runtime.Label)
	var lastOutput string
	for _, target := range targets {
		output, err := exec.CommandContext(ctx, "launchctl", "print", target).CombinedOutput()
		if err != nil {
			lastOutput = clean(output)
			continue
		}
		text := string(output)
		pid := fieldInt(text, "pid =")
		status := Status{Health: "nominal", Detail: "launchd loaded (" + target + ")"}
		if pid > 0 {
			enrichProcess(ctx, &status, pid)
		}
		return status
	}
	return Status{Health: "stopped", Detail: lastOutput}
}

func launchdPrintTargets(domain, uid, label string) []string {
	switch strings.ToLower(strings.TrimSpace(domain)) {
	case "system":
		return []string{"system/" + label}
	case "user":
		return []string{"user/" + uid + "/" + label}
	case "gui":
		return []string{"gui/" + uid + "/" + label}
	case "":
		return []string{
			"gui/" + uid + "/" + label,
			"user/" + uid + "/" + label,
			"system/" + label,
		}
	default:
		return []string{strings.TrimSuffix(domain, "/") + "/" + label}
	}
}

func inspectCompose(ctx context.Context, cfg *config.Config, runtime config.Runtime) Status {
	args := []string{"compose"}
	if runtime.Project != "" {
		args = append(args, "-f", cfg.Resolve(runtime.Project))
	}
	args = append(args, "ps", "-q", runtime.Service)
	output, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	id := clean(output)
	if err != nil || id == "" {
		return Status{Health: "stopped", Detail: id}
	}
	return inspectDockerByID(ctx, id)
}

func inspectDockerContainer(ctx context.Context, container string) Status {
	if strings.TrimSpace(container) == "" {
		return Status{Health: "degraded", Detail: "missing container name"}
	}
	return inspectDockerByID(ctx, container)
}

func inspectDockerByID(ctx context.Context, id string) Status {
	var inspected []struct {
		State struct {
			Status    string
			StartedAt time.Time
			Health    struct{ Status string }
		}
	}
	inspectOutput, inspectErr := exec.CommandContext(ctx, "docker", "inspect", id).Output()
	if inspectErr != nil || json.Unmarshal(inspectOutput, &inspected) != nil || len(inspected) == 0 {
		return Status{Health: "stopped", Detail: "container not found"}
	}
	state := inspected[0].State
	status := Status{Health: "nominal", Detail: state.Status}
	if state.Status != "running" {
		status.Health = "stopped"
	}
	if state.Health.Status == "unhealthy" {
		status.Health = "degraded"
	}
	if !state.StartedAt.IsZero() {
		status.Uptime = compactDuration(time.Since(state.StartedAt))
	}
	statsOutput, statsErr := exec.CommandContext(ctx, "docker", "stats", "--no-stream", "--format", "{{json .}}", id).Output()
	if statsErr == nil {
		var stats struct{ CPUPerc, MemUsage string }
		if json.Unmarshal(statsOutput, &stats) == nil {
			status.CPUPercent = parsePercent(stats.CPUPerc)
			status.MemoryBytes = parseBytes(strings.TrimSpace(strings.Split(stats.MemUsage, "/")[0]))
		}
	}
	return status
}

func enrichProcess(ctx context.Context, status *Status, pid int) {
	output, err := exec.CommandContext(ctx, "ps", "-o", "rss=,pcpu=,etime=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return
	}
	fields := strings.Fields(string(output))
	if len(fields) < 3 {
		return
	}
	rss, _ := strconv.ParseInt(fields[0], 10, 64)
	status.MemoryBytes = rss * 1024
	status.CPUPercent, _ = strconv.ParseFloat(fields[1], 64)
	status.Uptime = compactElapsed(fields[2])
}

func commandStatus(ctx context.Context, name string, args ...string) Status {
	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return Status{Health: "stopped", Detail: clean(output)}
	}
	return Status{Health: "nominal", Detail: clean(output)}
}

func fieldInt(text, prefix string) int {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, prefix) {
			value, _ := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, prefix)))
			return value
		}
	}
	return 0
}

func parsePercent(value string) float64 {
	number, _ := strconv.ParseFloat(strings.TrimSuffix(strings.TrimSpace(value), "%"), 64)
	return number
}

func parseBytes(value string) int64 {
	value = strings.TrimSpace(value)
	number := strings.TrimRight(value, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz")
	unit := strings.TrimSpace(strings.TrimPrefix(value, number))
	n, _ := strconv.ParseFloat(number, 64)
	multipliers := map[string]float64{"B": 1, "kB": 1e3, "KB": 1e3, "KiB": 1024, "MB": 1e6, "MiB": 1024 * 1024, "GB": 1e9, "GiB": 1024 * 1024 * 1024}
	return int64(n * multipliers[unit])
}

func compactDuration(duration time.Duration) string {
	if duration < 0 {
		return "—"
	}
	days := int(duration.Hours()) / 24
	hours := int(duration.Hours()) % 24
	minutes := int(duration.Minutes()) % 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh", days, hours)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	return fmt.Sprintf("%dm", minutes)
}

func compactElapsed(value string) string {
	parts := strings.Split(value, "-")
	days := ""
	clock := parts[len(parts)-1]
	if len(parts) == 2 {
		days = strings.TrimLeft(parts[0], "0")
	}
	clockParts := strings.Split(clock, ":")
	if days != "" {
		hours := "0"
		if len(clockParts) >= 3 {
			hours = strings.TrimLeft(clockParts[0], "0")
			if hours == "" {
				hours = "0"
			}
		}
		return days + "d " + hours + "h"
	}
	if len(clockParts) == 3 {
		hours := strings.TrimLeft(clockParts[0], "0")
		if hours == "" {
			hours = "0"
		}
		minutes := strings.TrimLeft(clockParts[1], "0")
		if minutes == "" {
			minutes = "0"
		}
		return hours + "h " + minutes + "m"
	}
	if len(clockParts) == 2 {
		minutes := strings.TrimLeft(clockParts[0], "0")
		if minutes == "" {
			minutes = "0"
		}
		return minutes + "m"
	}
	return value
}

func clean(output []byte) string { return strings.TrimSpace(string(output)) }
