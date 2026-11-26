package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"sort"
	"strings"
	"time"
)

type ServeRoute struct {
	URL      string `json:"url"`
	Target   string `json:"target"`
	Protocol string `json:"protocol"`
	Exposure string `json:"exposure"`
}

type ServeStatus struct {
	State  string       `json:"state"`
	Detail string       `json:"detail,omitempty"`
	Routes []ServeRoute `json:"routes"`
}

func InspectTailscaleServe(ctx context.Context) ServeStatus {
	cli, err := exec.LookPath("tailscale")
	if err != nil {
		cli = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
		if _, err = os.Stat(cli); err != nil {
			return ServeStatus{State: "unavailable", Detail: "Tailscale CLI is not installed", Routes: []ServeRoute{}}
		}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	account, err := user.Current()
	if err != nil {
		return ServeStatus{State: "unavailable", Detail: "Could not identify the local user", Routes: []ServeRoute{}}
	}
	command := exec.CommandContext(probeCtx, cli, "serve", "status", "--json")
	command.Env = []string{
		"HOME=" + account.HomeDir,
		"USER=" + account.Username,
		"LOGNAME=" + account.Username,
		"PATH=/usr/bin:/bin",
		"TERM=xterm-256color",
	}
	output, err := command.CombinedOutput()
	if err != nil {
		return ServeStatus{State: "unavailable", Detail: "Could not read Tailscale Serve status", Routes: []ServeRoute{}}
	}
	status, err := parseTailscaleServe(output)
	if err != nil {
		return ServeStatus{State: "unavailable", Detail: "Tailscale returned invalid Serve status", Routes: []ServeRoute{}}
	}
	return status
}

func parseTailscaleServe(output []byte) (ServeStatus, error) {
	var config struct {
		TCP map[string]struct {
			HTTP         bool   `json:"HTTP"`
			HTTPS        bool   `json:"HTTPS"`
			TCPForward   string `json:"TCPForward"`
			TerminateTLS string `json:"TerminateTLS"`
		} `json:"TCP"`
		Web map[string]struct {
			Handlers map[string]struct {
				Proxy string `json:"Proxy"`
				Path  string `json:"Path"`
				Text  string `json:"Text"`
			} `json:"Handlers"`
		} `json:"Web"`
		AllowFunnel map[string]bool `json:"AllowFunnel"`
	}
	if err := json.Unmarshal(output, &config); err != nil {
		return ServeStatus{}, err
	}
	routes := make([]ServeRoute, 0)
	webPorts := make(map[string]bool)
	for host, web := range config.Web {
		port := host[strings.LastIndex(host, ":")+1:]
		webPorts[port] = true
		protocol := "HTTPS"
		if tcp, ok := config.TCP[port]; ok && tcp.HTTP {
			protocol = "HTTP"
		}
		for path, handler := range web.Handlers {
			if !strings.HasPrefix(path, "/") {
				path = "/" + path
			}
			target := handler.Proxy
			if target == "" {
				switch {
				case handler.Path != "":
					target = handler.Path
				case handler.Text != "":
					target = "Text response"
				default:
					target = "Configured handler"
				}
			}
			exposure := "Tailnet"
			if config.AllowFunnel[host] {
				exposure = "Public funnel"
			}
			routes = append(routes, ServeRoute{URL: strings.ToLower(protocol) + "://" + host + path, Target: target, Protocol: protocol, Exposure: exposure})
		}
	}
	for port, tcp := range config.TCP {
		if webPorts[port] || tcp.TCPForward == "" {
			continue
		}
		protocol := "TCP"
		if tcp.TerminateTLS != "" {
			protocol = "TLS"
		}
		routes = append(routes, ServeRoute{URL: fmt.Sprintf(":%s", port), Target: tcp.TCPForward, Protocol: protocol, Exposure: "Tailnet"})
	}
	sort.Slice(routes, func(i, j int) bool {
		if routes[i].URL == routes[j].URL {
			return routes[i].Target < routes[j].Target
		}
		return routes[i].URL < routes[j].URL
	})
	state := "active"
	if len(routes) == 0 {
		state = "empty"
	}
	return ServeStatus{State: state, Routes: routes}, nil
}
