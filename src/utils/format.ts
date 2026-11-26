import type {
  DetentState,
  DiscoveredItem,
  DiscoveredSource,
  DiscoveredState,
} from "../types";

export const DISCOVERED_SOURCES: {
  id: DiscoveredSource;
  label: string;
  shortLabel: string;
}[] = [
  { id: "launchd-user", label: "User LaunchAgents", shortLabel: "User Agents" },
  { id: "launchd-global", label: "Global LaunchAgents", shortLabel: "Global Agents" },
  { id: "launchd-daemon", label: "LaunchDaemons", shortLabel: "Daemons" },
  { id: "login-item", label: "Login Items", shortLabel: "Login Items" },
  { id: "cron", label: "Cron Jobs", shortLabel: "Cron" },
  { id: "brew", label: "Homebrew Services", shortLabel: "Homebrew" },
  { id: "docker", label: "Docker Containers", shortLabel: "Docker" },
  { id: "listener", label: "TCP Listeners", shortLabel: "Listeners" },
];

export function sourceLabel(source: DiscoveredSource): string {
  return (
    DISCOVERED_SOURCES.find((entry) => entry.id === source)?.shortLabel ?? source
  );
}

export function sourceFullLabel(source: DiscoveredSource): string {
  return (
    DISCOVERED_SOURCES.find((entry) => entry.id === source)?.label ?? source
  );
}

export function formatBytes(value?: number): string {
  if (value == null || !Number.isFinite(value) || value <= 0) return "—";
  if (value >= 1024 ** 3) return `${(value / 1024 ** 3).toFixed(2)} GB`;
  if (value >= 1024 ** 2) return `${Math.round(value / 1024 ** 2)} MB`;
  if (value >= 1024) return `${Math.round(value / 1024)} KB`;
  return `${value} B`;
}

export function formatCpu(value?: number): string {
  if (value == null || !Number.isFinite(value) || value <= 0) return "—";
  return `${value.toFixed(1)}%`;
}

export function titleCase(value: string): string {
  return value
    .replaceAll(/[-_]+/g, " ")
    .replace(/\b\w/g, (letter) => letter.toUpperCase());
}

export function basename(path?: string): string {
  if (!path) return "—";
  const parts = path.split("/").filter(Boolean);
  return parts[parts.length - 1] ?? path;
}

export function formatTimestampShort(iso?: string): string {
  if (!iso) return "—";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleTimeString([], {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
  });
}

export function formatRelativeAge(iso?: string, nowMs = Date.now()): string {
  if (!iso) return "";
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return iso;
  const seconds = Math.max(0, Math.round((nowMs - parsed) / 1000));
  if (seconds < 5) return "just now";
  if (seconds < 60) return `${seconds}s ago`;
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  const hours = Math.round(minutes / 60);
  return `${hours}h ago`;
}

export function expandModeTargets(
  targets: string[] | undefined,
  state: DetentState,
): Set<string> {
  const safeTargets = targets ?? [];
  const stacks = state.stacks ?? [];
  const services = state.services ?? [];
  return new Set(
    safeTargets.flatMap((target) => {
      const stack = stacks.find((candidate) => candidate.id === target);
      if (stack) return stack.services ?? [];
      return services.some((service) => service.id === target) ? [target] : [];
    }),
  );
}

const STATE_RANK: Record<DiscoveredState, number> = {
  failing: 0,
  running: 1,
  scheduled: 2,
  stopped: 3,
  unknown: 4,
};

export function compareDiscoveredItems(
  a: DiscoveredItem,
  b: DiscoveredItem,
): number {
  const rankDiff = STATE_RANK[a.state] - STATE_RANK[b.state];
  if (rankDiff !== 0) return rankDiff;

  // Surface unmanaged custom items ahead of already-managed items
  const aManaged = a.managedBy ? 1 : 0;
  const bManaged = b.managedBy ? 1 : 0;
  if (aManaged !== bManaged) return aManaged - bManaged;

  return a.name.localeCompare(b.name, undefined, { sensitivity: "base" });
}

export function slugifyServiceId(value: string): string {
  const slug = value
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
  return slug || "discovered-service";
}

function yamlQuote(value: string): string {
  return JSON.stringify(value);
}

export function buildDetentYamlSnippet(item: DiscoveredItem): string {
  const serviceId = slugifyServiceId(item.name || item.label);
  const lines: string[] = [`  ${serviceId}:`];
  lines.push(`    # Observed from ${sourceFullLabel(item.source)} (${item.label})`);

  if (
    item.source === "launchd-user" ||
    item.source === "launchd-global" ||
    item.source === "launchd-daemon"
  ) {
    const domain =
      item.domain ||
      (item.source === "launchd-daemon" ? "system" : "gui/$UID");
    lines.push("    runtime:");
    lines.push("      kind: launchd");
    lines.push(`      label: ${yamlQuote(item.label)}`);
    if (item.plistPath) {
      lines.push(`      plist: ${yamlQuote(item.plistPath)}`);
    }
    lines.push("    actions:");
    lines.push("      restart:");
    lines.push(
      `        command: [launchctl, kickstart, -k, ${yamlQuote(`${domain}/${item.label}`)}]`,
    );
    lines.push("        confirmation: required");
  } else if (item.source === "brew") {
    lines.push("    runtime:");
    lines.push("      kind: launchd");
    lines.push(`      label: ${yamlQuote(item.label)}`);
    lines.push("    actions:");
    lines.push("      restart:");
    lines.push(
      `        command: [brew, services, restart, ${yamlQuote(item.name)}]`,
    );
    lines.push("      stop:");
    lines.push(
      `        command: [brew, services, stop, ${yamlQuote(item.name)}]`,
    );
    lines.push("        confirmation: required");
  } else if (item.source === "docker") {
    lines.push("    runtime:");
    lines.push("      kind: docker");
    lines.push(`      container: ${yamlQuote(item.label || item.name)}`);
    lines.push("    actions:");
    lines.push("      restart:");
    lines.push(
      `        command: [docker, restart, ${yamlQuote(item.label || item.name)}]`,
    );
    lines.push("      stop:");
    lines.push(
      `        command: [docker, stop, ${yamlQuote(item.label || item.name)}]`,
    );
    lines.push("        confirmation: required");
  } else {
    lines.push("    runtime:");
    lines.push("      kind: process");
    if (item.command) {
      lines.push(`      match: ${yamlQuote(item.command)}`);
    }
    if (item.ports && item.ports.length > 0) {
      lines.push(`      # Listening on: ${item.ports.join(", ")}`);
    }
    if (item.schedule) {
      lines.push(`      # Schedule: ${item.schedule}`);
    }
    lines.push("    # Declare explicit start/stop/restart commands before enabling actions.");
  }

  return lines.join("\n");
}

export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // Fall through to legacy textarea copy.
  }

  try {
    const textarea = document.createElement("textarea");
    textarea.value = text;
    textarea.setAttribute("readonly", "");
    textarea.style.position = "fixed";
    textarea.style.opacity = "0";
    document.body.appendChild(textarea);
    textarea.select();
    const ok = document.execCommand("copy");
    document.body.removeChild(textarea);
    return ok;
  } catch {
    return false;
  }
}

export function isHttpUrl(url: string): boolean {
  return url.startsWith("https://") || url.startsWith("http://");
}
