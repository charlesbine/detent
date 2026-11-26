package runtime

import (
	"reflect"
	"testing"

	"github.com/charlesbine/detent/internal/config"
)

func TestParseLaunchctlList(t *testing.T) {
	input := []byte(`PID	Status	Label
21970	-15	local.notes.site
-	4	com.example.backup.sync
-	0	com.apple.Finder
-	0	application.com.spotify.client.123
874	0	io.detent.hub
`)
	got := parseLaunchctlList(input)
	if len(got) != 3 {
		t.Fatalf("len(parseLaunchctlList) = %d, want 3 (%+v)", len(got), got)
	}
	if got["local.notes.site"].PID != 21970 {
		t.Fatalf("local.notes.site PID = %d, want 21970", got["local.notes.site"].PID)
	}
	if !got["com.example.backup.sync"].HasExit || got["com.example.backup.sync"].ExitCode != 4 {
		t.Fatalf("com.example.backup.sync exit = %+v", got["com.example.backup.sync"])
	}
	if _, applePresent := got["com.apple.Finder"]; applePresent {
		t.Fatal("com.apple.Finder should be filtered")
	}
}

func TestParseLsofListeners(t *testing.T) {
	input := []byte("p21970\ncpython3.12\nn127.0.0.1:8768\np874\ncdetent\nn127.0.0.1:7777\nn127.0.0.1:7777\n")
	list, byPID := parseLsofListeners(input)
	if len(list) != 2 {
		t.Fatalf("len(list) = %d, want 2", len(list))
	}
	if !reflect.DeepEqual(byPID[21970], []string{"127.0.0.1:8768"}) {
		t.Fatalf("byPID[21970] = %v", byPID[21970])
	}
	if !reflect.DeepEqual(byPID[874], []string{"127.0.0.1:7777"}) {
		t.Fatalf("duplicate port not deduped: %v", byPID[874])
	}
}

func TestParsePlistJSONAndSchedule(t *testing.T) {
	raw := []byte(`{
		"Label": "com.terra.photos.sync",
		"ProgramArguments": ["/usr/bin/python3", "/Users/dev/scripts/sync.py", "--token", "supersecret", "--api-key=abcd"],
		"EnvironmentVariables": {"SECRET_KEY": "should-never-appear"},
		"RunAtLoad": true,
		"StartInterval": 900,
		"WorkingDirectory": "/Users/dev/scripts",
		"StandardErrorPath": "/Users/dev/Library/Logs/sync.err.log"
	}`)
	meta := parsePlistJSON(raw)
	if meta.Label != "com.terra.photos.sync" {
		t.Fatalf("Label = %q", meta.Label)
	}
	cmd := formatPlistCommand(meta)
	wantCmd := "/usr/bin/python3 /Users/dev/scripts/sync.py --token [redacted] --api-key=[redacted]"
	if cmd != wantCmd {
		t.Fatalf("formatPlistCommand = %q, want %q", cmd, wantCmd)
	}
	if sched := formatPlistSchedule(meta); sched != "RunAtLoad · Every 15m" {
		t.Fatalf("formatPlistSchedule = %q", sched)
	}
}

func TestParseCrontabSkipsEnvAndComments(t *testing.T) {
	raw := []byte(`# comment
API_TOKEN=supersecret
PATH=/usr/local/bin:/usr/bin
*/15 * * * * /Users/dev/bin/backup.sh --password=xyz
@reboot /usr/bin/python3 /Users/dev/scripts/janky.py
`)
	items := parseCrontab(raw)
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2 (%+v)", len(items), items)
	}
	if items[0].Name != "backup.sh" || items[0].Schedule != "*/15 * * * *" || items[0].Command != "/Users/dev/bin/backup.sh --password=[redacted]" {
		t.Fatalf("cron[0] = %+v", items[0])
	}
	if items[1].Name != "janky.py" || items[1].Schedule != "@reboot" {
		t.Fatalf("cron[1] = %+v", items[1])
	}
}

func TestParseBrewServicesList(t *testing.T) {
	raw := []byte(`Name          Status  User   File
ollama        none
postgresql@17 started alice  ~/Library/LaunchAgents/homebrew.mxcl.postgresql@17.plist
redis         error   alice  ~/Library/LaunchAgents/homebrew.mxcl.redis.plist
`)
	items := parseBrewServicesList(raw)
	if len(items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(items))
	}
	if items[0].Name != "postgresql@17" || items[0].State != "running" {
		t.Fatalf("brew[0] = %+v", items[0])
	}
	if items[1].Name != "redis" || items[1].State != "failing" {
		t.Fatalf("brew[1] = %+v", items[1])
	}
}

func TestClassifyLaunchdOrigin(t *testing.T) {
	cases := []struct {
		label string
		cmd   string
		wd    string
		want  string
	}{
		{"com.alice.mac-telegraf", "/opt/homebrew/bin/telegraf", "", "custom"},
		{"local.notes.site", "/usr/bin/python3 -m http.server", "", "custom"},
		{"com.terra.caddy", "/Library/Application Support/Lab/Caddy/bin/caddy run", "", "custom"},
		{"com.random.myjob", "/Users/alice/scripts/watch.sh", "", "custom"},
		{"com.google.GoogleUpdater.wake", "/Library/Google/GoogleUpdater", "", "vendor"},
		{"com.anthropic.claudefordesktop.ShipIt", "", "", "vendor"},
		{"2BUA8C4S2C.com.1password.browser-helper", "", "", "vendor"},
	}
	for _, tc := range cases {
		if got := classifyLaunchdOrigin(tc.label, tc.cmd, tc.wd, "/Users/alice", "alice"); got != tc.want {
			t.Fatalf("classifyLaunchdOrigin(%q) = %q, want %q", tc.label, got, tc.want)
		}
	}
}

func TestMatchManagedServiceAndSort(t *testing.T) {
	cfg := &config.Config{Services: map[string]config.Service{
		"caddy":      {Runtime: config.Runtime{Kind: "process", Match: []string{"/Library/Application Support/Terra/Caddy/bin/caddy", "run"}}},
		"photo-sync": {Runtime: config.Runtime{Kind: "launchd", Label: "com.terra.photos.dashboard"}},
	}}
	if got := matchManagedService(cfg, DiscoveredItem{Label: "com.terra.caddy", Command: "/Library/Application Support/Terra/Caddy/bin/caddy run --config /x"}); got != "caddy" {
		t.Fatalf("matchManagedService caddy = %q", got)
	}
	if got := matchManagedService(cfg, DiscoveredItem{Label: "com.terra.photos.dashboard"}); got != "photo-sync" {
		t.Fatalf("matchManagedService photo-sync = %q", got)
	}

	items := []DiscoveredItem{
		{Name: "google", Origin: "vendor", State: "running"},
		{Name: "metrics", Origin: "custom", State: "running", ManagedBy: "metrics"},
		{Name: "backup.sync", Origin: "custom", State: "failing"},
		{Name: "notes.site", Origin: "custom", State: "running"},
	}
	sortDiscoveredItems(items)
	gotOrder := []string{items[0].Name, items[1].Name, items[2].Name, items[3].Name}
	wantOrder := []string{"backup.sync", "notes.site", "metrics", "google"}
	if !reflect.DeepEqual(gotOrder, wantOrder) {
		t.Fatalf("sort order = %v, want %v", gotOrder, wantOrder)
	}
}

func TestLaunchdPrintTargets(t *testing.T) {
	if got := launchdPrintTargets("", "501", "com.terra.caddy"); !reflect.DeepEqual(got, []string{"gui/501/com.terra.caddy", "user/501/com.terra.caddy", "system/com.terra.caddy"}) {
		t.Fatalf("default targets = %v", got)
	}
	if got := launchdPrintTargets("system", "501", "com.terra.caddy"); !reflect.DeepEqual(got, []string{"system/com.terra.caddy"}) {
		t.Fatalf("system targets = %v", got)
	}
}
