package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type AdoptRequest struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Description    string `json:"description"`
	Endpoint       string `json:"endpoint"`
	Stack          string `json:"stack"`
	NewStackName   string `json:"newStackName"`
	Source         string `json:"source"`
	Label          string `json:"label"`
	Domain         string `json:"domain"`
	Command        string `json:"command"`
	IncludeRestart bool   `json:"includeRestart"`
}

var nonSlugChars = regexp.MustCompile(`[^a-z0-9]+`)

func SlugifyID(raw string) string {
	slug := nonSlugChars.ReplaceAllString(strings.ToLower(strings.TrimSpace(raw)), "-")
	return strings.Trim(slug, "-")
}

// AdoptService appends a discovered service into detent.yaml while preserving
// existing formatting/comments via yaml.v3 AST nodes, validates the result with
// Load before replacing the file atomically, and returns the reloaded Config.
func AdoptService(configPath string, req AdoptRequest) (*Config, string, error) {
	if configPath == "" {
		return nil, "", errors.New("config path is empty")
	}
	absPath, err := filepath.Abs(configPath)
	if err != nil {
		return nil, "", fmt.Errorf("resolve config path: %w", err)
	}
	current, err := Load(absPath)
	if err != nil {
		return nil, "", fmt.Errorf("load current config: %w", err)
	}

	serviceID := SlugifyID(req.ID)
	if serviceID == "" {
		serviceID = SlugifyID(req.Name)
	}
	if serviceID == "" {
		serviceID = SlugifyID(req.Label)
	}
	if serviceID == "" {
		return nil, "", errors.New("service id is required")
	}
	if _, exists := current.Services[serviceID]; exists {
		return nil, "", fmt.Errorf("service %q already exists in detent.yaml", serviceID)
	}

	serviceNode, err := buildAdoptedServiceNode(current, req)
	if err != nil {
		return nil, "", err
	}

	raw, err := os.ReadFile(absPath)
	if err != nil {
		return nil, "", fmt.Errorf("read config: %w", err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, "", fmt.Errorf("parse config yaml: %w", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, "", errors.New("config root must be a YAML mapping")
	}
	root := doc.Content[0]

	servicesMap := ensureMappingKey(root, "services")
	servicesMap.Content = append(servicesMap.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: serviceID},
		serviceNode,
	)

	stackID := SlugifyID(req.Stack)
	if stackID != "" {
		stacksMap := ensureMappingKey(root, "stacks")
		stackNode := findMappingValue(stacksMap, stackID)
		if stackNode == nil {
			maxStackOrder := 0
			for _, stack := range current.Stacks {
				if stack.Order > maxStackOrder {
					maxStackOrder = stack.Order
				}
			}
			stackName := strings.TrimSpace(req.NewStackName)
			if stackName == "" {
				stackName = humanizeStackName(stackID)
			}
			stackNode = &yaml.Node{
				Kind: yaml.MappingNode,
				Content: []*yaml.Node{
					scalar("order"), intScalar(maxStackOrder + 1),
					scalar("name"), scalar(stackName),
					scalar("description"), scalar("Services adopted from host discovery"),
					scalar("services"), {
						Kind:  yaml.SequenceNode,
						Style: yaml.FlowStyle,
						Content: []*yaml.Node{
							scalar(serviceID),
						},
					},
				},
			}
			stacksMap.Content = append(stacksMap.Content, scalar(stackID), stackNode)
		} else if stackNode.Kind == yaml.MappingNode {
			seq := ensureSequenceKey(stackNode, "services")
			alreadyListed := false
			for _, entry := range seq.Content {
				if entry.Value == serviceID {
					alreadyListed = true
					break
				}
			}
			if !alreadyListed {
				seq.Content = append(seq.Content, scalar(serviceID))
			}
		}
	}

	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	if err := encoder.Encode(&doc); err != nil {
		return nil, "", fmt.Errorf("encode updated config: %w", err)
	}
	if err := encoder.Close(); err != nil {
		return nil, "", fmt.Errorf("finalize yaml: %w", err)
	}

	info, err := os.Stat(absPath)
	perm := os.FileMode(0o644)
	if err == nil {
		perm = info.Mode().Perm()
	}

	// Write to a sibling temp file first so relative imports resolve identically
	// during Load() validation before atomic rename.
	dir := filepath.Dir(absPath)
	tmpFile, err := os.CreateTemp(dir, ".detent-adopt-*.yaml")
	if err != nil {
		return nil, "", fmt.Errorf("create temp config: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(buf.Bytes()); err != nil {
		_ = tmpFile.Close()
		return nil, "", fmt.Errorf("write temp config: %w", err)
	}
	if err := tmpFile.Chmod(perm); err != nil {
		_ = tmpFile.Close()
		return nil, "", fmt.Errorf("chmod temp config: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return nil, "", fmt.Errorf("close temp config: %w", err)
	}

	if _, err := Load(tmpPath); err != nil {
		return nil, "", fmt.Errorf("validate updated config: %w", err)
	}

	if err := os.Rename(tmpPath, absPath); err != nil {
		return nil, "", fmt.Errorf("replace config file: %w", err)
	}
	cleanupTmp = false

	reloaded, err := Load(absPath)
	if err != nil {
		return nil, "", fmt.Errorf("reload config: %w", err)
	}
	return reloaded, serviceID, nil
}

func buildAdoptedServiceNode(current *Config, req AdoptRequest) (*yaml.Node, error) {
	maxOrder := 0
	for _, svc := range current.Services {
		if svc.Order > maxOrder {
			maxOrder = svc.Order
		}
	}

	displayName := strings.TrimSpace(req.Name)
	if displayName == "" {
		displayName = strings.TrimSpace(req.Label)
	}
	description := strings.TrimSpace(req.Description)
	if description == "" {
		description = defaultAdoptedDescription(req.Source, req.Label)
	}

	displayMap := &yaml.Node{
		Kind: yaml.MappingNode,
		Content: []*yaml.Node{
			scalar("name"), scalar(displayName),
			scalar("description"), scalar(description),
		},
	}
	if endpoint := strings.TrimSpace(req.Endpoint); endpoint != "" {
		displayMap.Content = append(displayMap.Content, scalar("endpoint"), scalar(endpoint))
	}

	runtimeNode, restartCmd, err := buildAdoptedRuntimeAndRestart(req)
	if err != nil {
		return nil, err
	}

	serviceMap := &yaml.Node{
		Kind: yaml.MappingNode,
		Content: []*yaml.Node{
			scalar("order"), intScalar(maxOrder + 1),
			scalar("display"), displayMap,
			scalar("runtime"), runtimeNode,
		},
	}

	if req.IncludeRestart && len(restartCmd) > 0 {
		cmdSeq := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
		for _, tok := range restartCmd {
			cmdSeq.Content = append(cmdSeq.Content, scalar(tok))
		}
		restartMap := &yaml.Node{
			Kind:  yaml.MappingNode,
			Style: yaml.FlowStyle,
			Content: []*yaml.Node{
				scalar("command"), cmdSeq,
				scalar("timeout"), scalar("30s"),
			},
		}
		actionsMap := &yaml.Node{
			Kind: yaml.MappingNode,
			Content: []*yaml.Node{
				scalar("restart"), restartMap,
			},
		}
		serviceMap.Content = append(serviceMap.Content, scalar("actions"), actionsMap)
	}

	return serviceMap, nil
}

func buildAdoptedRuntimeAndRestart(req AdoptRequest) (*yaml.Node, []string, error) {
	uid := strconv.Itoa(os.Getuid())
	label := strings.TrimSpace(req.Label)

	switch req.Source {
	case "launchd-user", "launchd-global", "login-item":
		if label == "" {
			return nil, nil, errors.New("launchd label is required")
		}
		node := &yaml.Node{
			Kind:  yaml.MappingNode,
			Style: yaml.FlowStyle,
			Content: []*yaml.Node{
				scalar("kind"), scalar("launchd"),
				scalar("label"), scalar(label),
				scalar("domain"), scalar("gui"),
			},
		}
		restart := []string{"launchctl", "kickstart", "-k", "gui/" + uid + "/" + label}
		return node, restart, nil

	case "launchd-daemon":
		if label == "" {
			return nil, nil, errors.New("launchd daemon label is required")
		}
		node := &yaml.Node{
			Kind:  yaml.MappingNode,
			Style: yaml.FlowStyle,
			Content: []*yaml.Node{
				scalar("kind"), scalar("launchd"),
				scalar("label"), scalar(label),
				scalar("domain"), scalar("system"),
			},
		}
		// System daemons require root privileges to restart; keep observe-only.
		return node, nil, nil

	case "brew":
		if label == "" {
			return nil, nil, errors.New("homebrew service label is required")
		}
		formula := strings.TrimPrefix(label, "homebrew.mxcl.")
		node := &yaml.Node{
			Kind:  yaml.MappingNode,
			Style: yaml.FlowStyle,
			Content: []*yaml.Node{
				scalar("kind"), scalar("launchd"),
				scalar("label"), scalar(label),
				scalar("domain"), scalar("gui"),
			},
		}
		restart := []string{"brew", "services", "restart", formula}
		return node, restart, nil

	case "docker":
		container := label
		if container == "" {
			container = strings.TrimSpace(req.Name)
		}
		if container == "" {
			return nil, nil, errors.New("docker container name is required")
		}
		node := &yaml.Node{
			Kind:  yaml.MappingNode,
			Style: yaml.FlowStyle,
			Content: []*yaml.Node{
				scalar("kind"), scalar("docker"),
				scalar("container"), scalar(container),
			},
		}
		restart := []string{"docker", "restart", container}
		return node, restart, nil

	default:
		tokens := deriveProcessMatchTokens(req.Command, label, req.Name)
		if len(tokens) == 0 {
			return nil, nil, errors.New("cannot derive process match tokens for discovered item")
		}
		matchSeq := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
		for _, tok := range tokens {
			matchSeq.Content = append(matchSeq.Content, scalar(tok))
		}
		node := &yaml.Node{
			Kind:  yaml.MappingNode,
			Style: yaml.FlowStyle,
			Content: []*yaml.Node{
				scalar("kind"), scalar("process"),
				scalar("match"), matchSeq,
			},
		}
		return node, nil, nil
	}
}

func deriveProcessMatchTokens(command, label, name string) []string {
	var tokens []string
	for _, field := range strings.Fields(command) {
		if strings.Contains(field, "[redacted]") {
			continue
		}
		tokens = append(tokens, field)
		if len(tokens) >= 2 {
			break
		}
	}
	if len(tokens) > 0 {
		return tokens
	}
	if label != "" {
		return []string{label}
	}
	if name != "" {
		return []string{name}
	}
	return nil
}

func defaultAdoptedDescription(source, label string) string {
	switch source {
	case "launchd-user":
		return "User LaunchAgent · " + label
	case "launchd-global":
		return "Global LaunchAgent · " + label
	case "launchd-daemon":
		return "System LaunchDaemon · " + label
	case "login-item":
		return "Login item · " + label
	case "brew":
		return "Homebrew service · " + label
	case "docker":
		return "Docker container · " + label
	case "cron":
		return "Cron job · " + label
	case "listener":
		return "Local TCP listener · " + label
	default:
		return "Adopted from host discovery"
	}
}

func humanizeStackName(id string) string {
	words := strings.Fields(strings.ReplaceAll(id, "-", " "))
	for i := range words {
		if len(words[i]) > 0 {
			words[i] = strings.ToUpper(words[i][:1]) + words[i][1:]
		}
	}
	return strings.Join(words, " ")
}

func scalar(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func intScalar(value int) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(value)}
}

func findMappingValue(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func ensureMappingKey(parent *yaml.Node, key string) *yaml.Node {
	if existing := findMappingValue(parent, key); existing != nil && existing.Kind == yaml.MappingNode {
		return existing
	}
	node := &yaml.Node{Kind: yaml.MappingNode}
	parent.Content = append(parent.Content, scalar(key), node)
	return node
}

func ensureSequenceKey(parent *yaml.Node, key string) *yaml.Node {
	if existing := findMappingValue(parent, key); existing != nil && existing.Kind == yaml.SequenceNode {
		return existing
	}
	node := &yaml.Node{Kind: yaml.SequenceNode, Style: yaml.FlowStyle}
	parent.Content = append(parent.Content, scalar(key), node)
	return node
}
