package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Version    int                      `yaml:"version"`
	ActiveMode string                   `yaml:"active_mode"`
	Host       Host                     `yaml:"host"`
	Imports    Imports                  `yaml:"imports"`
	Services   map[string]Service       `yaml:"services"`
	Stacks     map[string]Stack         `yaml:"stacks"`
	Modes      map[string]OperatingMode `yaml:"modes"`
	Path       string                   `yaml:"-"`
}

type Host struct {
	ID   string `yaml:"id"`
	Name string `yaml:"name"`
}

type Imports struct {
	Homepage HomepageImport `yaml:"homepage"`
}

type HomepageImport struct {
	Services string `yaml:"services"`
	Icons    string `yaml:"icons"`
}

type Service struct {
	Order       int               `yaml:"order"`
	Display     Display           `yaml:"display"`
	Runtime     Runtime           `yaml:"runtime"`
	Health      HealthCheck       `yaml:"health"`
	Actions     map[string]Action `yaml:"actions"`
	DependsOn   []string          `yaml:"depends_on"`
	Memory      string            `yaml:"memory"`
	Uptime      string            `yaml:"uptime"`
	Consumers   string            `yaml:"consumers"`
	HomepageRef string            `yaml:"homepage"`
}

type Display struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Endpoint    string `yaml:"endpoint"`
	Icon        string `yaml:"icon"`
}

type Runtime struct {
	Kind      string   `yaml:"kind"`
	Project   string   `yaml:"project"`
	Service   string   `yaml:"service"`
	Container string   `yaml:"container"`
	Match     []string `yaml:"match"`
	Label     string   `yaml:"label"`
	Domain    string   `yaml:"domain"`
	Unit      string   `yaml:"unit"`
	Status    string   `yaml:"status"`
}

type HealthCheck struct {
	HTTP    string `yaml:"http"`
	Timeout string `yaml:"timeout"`
}

type Action struct {
	Command      Command `yaml:"command"`
	CWD          string  `yaml:"cwd"`
	Timeout      string  `yaml:"timeout"`
	Confirmation string  `yaml:"confirmation"`
}

type Command []string

func (command *Command) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		*command = strings.Fields(node.Value)
		return nil
	case yaml.SequenceNode:
		var values []string
		if err := node.Decode(&values); err != nil {
			return err
		}
		*command = values
		return nil
	default:
		return errors.New("command must be a string or string array")
	}
}

type Stack struct {
	Order       int      `yaml:"order"`
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Services    []string `yaml:"services"`
	Resource    string   `yaml:"resource"`
}

type OperatingMode struct {
	Order       int      `yaml:"order"`
	Name        string   `yaml:"name"`
	Description string   `yaml:"description"`
	Started     []string `yaml:"started"`
	Stopped     []string `yaml:"stopped"`
	Action      Action   `yaml:"action"`
}

func Load(path string) (*Config, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	contents, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	var cfg Config
	if err := yaml.Unmarshal(contents, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	cfg.Path = abs
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if cfg.Imports.Homepage.Services != "" {
		if err := cfg.importHomepage(); err != nil {
			return nil, err
		}
	}
	return &cfg, nil
}

func (cfg *Config) validate() error {
	if cfg.Version != 1 {
		return fmt.Errorf("unsupported config version %d", cfg.Version)
	}
	if cfg.Host.ID == "" || cfg.Host.Name == "" {
		return errors.New("host.id and host.name are required")
	}
	for id, service := range cfg.Services {
		if id == "" || service.Runtime.Kind == "" {
			return fmt.Errorf("service %q requires a runtime kind", id)
		}
		for actionID, action := range service.Actions {
			if len(action.Command) == 0 {
				return fmt.Errorf("service %q action %q has no command", id, actionID)
			}
			if forbiddenShell(action.Command[0]) {
				return fmt.Errorf("service %q action %q invokes a shell; shell actions are not supported", id, actionID)
			}
		}
		for _, dependency := range service.DependsOn {
			if _, exists := cfg.Services[dependency]; !exists {
				return fmt.Errorf("service %q depends on unknown service %q", id, dependency)
			}
		}
	}
	for id, stack := range cfg.Stacks {
		for _, serviceID := range stack.Services {
			if _, exists := cfg.Services[serviceID]; !exists {
				return fmt.Errorf("stack %q references unknown service %q", id, serviceID)
			}
		}
	}
	for id, mode := range cfg.Modes {
		if len(mode.Action.Command) > 0 && forbiddenShell(mode.Action.Command[0]) {
			return fmt.Errorf("mode %q action invokes a shell; shell actions are not supported", id)
		}
		for _, target := range append(append([]string{}, mode.Started...), mode.Stopped...) {
			if _, service := cfg.Services[target]; service {
				continue
			}
			if _, stack := cfg.Stacks[target]; !stack {
				return fmt.Errorf("mode %q references unknown target %q", id, target)
			}
		}
	}
	return nil
}

func forbiddenShell(command string) bool {
	switch strings.ToLower(filepath.Base(command)) {
	case "sh", "bash", "zsh", "dash", "fish", "csh", "tcsh", "pwsh", "powershell":
		return true
	default:
		return false
	}
}

type homepageService struct {
	Name        string
	Group       string
	Description string
	Href        string
	Icon        string
}

func (cfg *Config) importHomepage() error {
	path := cfg.resolve(cfg.Imports.Homepage.Services)
	contents, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read Homepage services: %w", err)
	}
	var document []map[string][]map[string]map[string]any
	if err := yaml.Unmarshal(contents, &document); err != nil {
		return fmt.Errorf("parse Homepage services: %w", err)
	}
	metadata := make(map[string]homepageService)
	for _, groups := range document {
		for group, entries := range groups {
			for _, entry := range entries {
				for name, values := range entry {
					key := strings.ToLower(group + "/" + name)
					metadata[key] = homepageService{Name: name, Group: group, Description: stringValue(values["description"]), Href: stringValue(values["href"]), Icon: stringValue(values["icon"])}
				}
			}
		}
	}
	for id, service := range cfg.Services {
		if service.HomepageRef == "" {
			continue
		}
		entry, exists := metadata[strings.ToLower(service.HomepageRef)]
		if !exists {
			return fmt.Errorf("service %q references missing Homepage entry %q", id, service.HomepageRef)
		}
		if service.Display.Name == "" {
			service.Display.Name = entry.Name
		}
		if service.Display.Description == "" {
			service.Display.Description = entry.Description
		}
		if service.Display.Endpoint == "" {
			service.Display.Endpoint = entry.Href
		}
		if service.Display.Icon == "" {
			service.Display.Icon = entry.Icon
		}
		cfg.Services[id] = service
	}
	return nil
}

func (cfg *Config) Resolve(path string) string { return cfg.resolve(path) }

func (cfg *Config) resolve(path string) string {
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Clean(filepath.Join(filepath.Dir(cfg.Path), path))
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	return ""
}
