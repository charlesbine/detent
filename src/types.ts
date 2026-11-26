export type Health = "nominal" | "degraded" | "stopped";

export type ServiceAction = {
  id: string;
  confirmation: boolean;
  command: string[];
};

export type Service = {
  id: string;
  name: string;
  description: string;
  health: Health;
  endpoint?: string;
  uptime: string;
  memory: string;
  memoryBytes: number;
  cpuPercent: number;
  detail?: string;
  consumers?: string;
  runtime: string;
  actions: ServiceAction[];
  dependsOn: string[];
};

export type Stack = {
  id: string;
  name: string;
  description: string;
  runtime: string;
  services: string[];
  health: Health;
  resource: string;
  lastActionAt: string;
  lastAction: string;
};

export type Mode = {
  id: string;
  name: string;
  description: string;
  confirmation: boolean;
  started: string[];
  stopped: string[];
  command: string[];
};

export type ActionLine = {
  at: string;
  message: string;
};

export type DetentState = {
  host: string;
  health: { nominal: number; total: number };
  configRevision: string;
  branch: string;
  configPath: string;
  activeMode: string;
  modes: Mode[];
  services: Service[];
  stacks: Stack[];
  recentOutput: ActionLine[];
};

export type ServeRoute = {
  url: string;
  target: string;
  protocol: string;
  exposure: string;
};

export type ServeStatus = {
  state: "loading" | "active" | "empty" | "unavailable";
  detail?: string;
  routes: ServeRoute[];
};

export type DiscoveredSource =
  | "launchd-user"
  | "launchd-global"
  | "launchd-daemon"
  | "login-item"
  | "cron"
  | "brew"
  | "docker"
  | "listener";

export type DiscoveredState =
  | "running"
  | "scheduled"
  | "failing"
  | "stopped"
  | "unknown";

export type DiscoveredOrigin = "custom" | "vendor";

export type DiscoveredItem = {
  id: string;
  name: string;
  label: string;
  source: DiscoveredSource;
  origin: DiscoveredOrigin;
  domain?: string;
  state: DiscoveredState;
  pid?: number;
  lastExitCode?: number;
  schedule?: string;
  command?: string;
  plistPath?: string;
  workingDir?: string;
  stdoutPath?: string;
  stderrPath?: string;
  ports?: string[];
  uptime?: string;
  memoryBytes?: number;
  cpuPercent?: number;
  managedBy?: string;
  detail?: string;
};

export type DiscoveredSummary = {
  total: number;
  custom: number;
  unmanaged: number;
  running: number;
  failing: number;
  bySource: Record<string, number>;
};

export type DiscoveryResponse = {
  state: "ok" | "partial" | "unavailable";
  scannedAt: string;
  summary: DiscoveredSummary;
  items: DiscoveredItem[];
  warnings?: string[];
};

export type DiscoveryViewState = {
  status: "loading" | "ready" | "unavailable";
  data: DiscoveryResponse | null;
  detail?: string;
  refreshing: boolean;
};

export type NavTab = "control" | "discovered" | "network";

export type DiscoveredScope = "custom" | "all" | "failing" | "managed" | "vendor";

export type AdoptRequest = {
  id: string;
  name: string;
  description?: string;
  endpoint?: string;
  stack: string;
  newStackName?: string;
  source: DiscoveredSource;
  label: string;
  domain?: string;
  command?: string;
  includeRestart: boolean;
};
