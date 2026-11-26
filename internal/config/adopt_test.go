package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdoptServiceAppendsLaunchdAndPreservesComments(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "detent.yaml")
	initial := `# Workstation detent config
version: 1

host:
  id: workstation
  name: Workstation

services:
  caddy:
    order: 1
    display:
      name: Caddy
    runtime: { kind: process, match: [caddy, run] }

stacks:
  automations:
    order: 1
    name: Automations
    services: [caddy]
`
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	updated, id, err := AdoptService(path, AdoptRequest{
		ID:             "backup-sync",
		Name:           "Backup Sync",
		Stack:          "automations",
		Source:         "launchd-user",
		Label:          "com.example.backup.sync",
		IncludeRestart: true,
	})
	if err != nil {
		t.Fatalf("AdoptService failed: %v", err)
	}
	if id != "backup-sync" {
		t.Fatalf("id = %q, want backup-sync", id)
	}
	svc, ok := updated.Services["backup-sync"]
	if !ok {
		t.Fatal("adopted service missing from reloaded config")
	}
	if svc.Runtime.Kind != "launchd" || svc.Runtime.Label != "com.example.backup.sync" || svc.Runtime.Domain != "gui" {
		t.Fatalf("unexpected runtime: %+v", svc.Runtime)
	}
	if restart, ok := svc.Actions["restart"]; !ok || len(restart.Command) != 4 || restart.Command[0] != "launchctl" {
		t.Fatalf("unexpected restart action: %+v", svc.Actions)
	}
	if len(updated.Stacks["automations"].Services) != 2 || updated.Stacks["automations"].Services[1] != "backup-sync" {
		t.Fatalf("automations stack services = %v", updated.Stacks["automations"].Services)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "# Workstation detent config") {
		t.Fatalf("top comment lost:\n%s", string(raw))
	}

	// Reject duplicate service ID cleanly without corrupting file.
	if _, _, err := AdoptService(path, AdoptRequest{
		ID:     "backup-sync",
		Source: "launchd-user",
		Label:  "com.example.backup.sync",
	}); err == nil {
		t.Fatal("expected duplicate service error")
	}
}

func TestAdoptServiceCreatesNewStackAndDockerRuntime(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "detent.yaml")
	initial := `version: 1
host: { id: workstation, name: Workstation }
services: {}
stacks: {}
`
	if err := os.WriteFile(path, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	updated, id, err := AdoptService(path, AdoptRequest{
		Name:           "Local Postgres",
		Stack:          "local-scripts",
		NewStackName:   "Local Scripts",
		Source:         "docker",
		Label:          "local-postgres",
		IncludeRestart: true,
	})
	if err != nil {
		t.Fatalf("AdoptService docker failed: %v", err)
	}
	if id != "local-postgres" {
		t.Fatalf("id = %q", id)
	}
	svc := updated.Services[id]
	if svc.Runtime.Kind != "docker" || svc.Runtime.Container != "local-postgres" {
		t.Fatalf("unexpected docker runtime: %+v", svc.Runtime)
	}
	if restart := svc.Actions["restart"]; len(restart.Command) != 3 || restart.Command[0] != "docker" {
		t.Fatalf("unexpected docker restart: %+v", restart)
	}
	stack, ok := updated.Stacks["local-scripts"]
	if !ok || stack.Name != "Local Scripts" || len(stack.Services) != 1 || stack.Services[0] != id {
		t.Fatalf("unexpected created stack: %+v", stack)
	}
}
