import {
  ArrowRight,
  ArrowsClockwise,
  Check,
  Code,
  Copy,
  FileCode,
  HardDrives,
  MagnifyingGlass,
  Plus,
  SlidersHorizontal,
  Terminal,
  Warning,
  WarningCircle,
  X,
} from "@phosphor-icons/react";
import { useEffect, useMemo, useState } from "react";
import type {
  AdoptRequest,
  DiscoveredItem,
  DiscoveredScope,
  DiscoveredSource,
  DiscoveryViewState,
  Stack,
} from "../types";
import {
  buildDetentYamlSnippet,
  compareDiscoveredItems,
  copyToClipboard,
  DISCOVERED_SOURCES,
  formatBytes,
  formatCpu,
  formatRelativeAge,
  slugifyServiceId,
  sourceFullLabel,
  sourceLabel,
  titleCase,
} from "../utils/format";
import { DiscoveredStateBadge } from "./StatusBadge";

type DiscoveredViewProps = {
  view: DiscoveryViewState;
  stacks: Stack[];
  query: string;
  onRefresh: () => void;
  onAdopt: (req: AdoptRequest) => Promise<void>;
  onToast: (message: string) => void;
  onJumpToManagedService: (serviceId: string) => void;
  otherHits: { control: number; network: number };
  onJumpTab: (tab: "control" | "network") => void;
};

export function DiscoveredView({
  view,
  stacks,
  query,
  onRefresh,
  onAdopt,
  onToast,
  onJumpToManagedService,
  otherHits,
  onJumpTab,
}: DiscoveredViewProps) {
  const [scope, setScope] = useState<DiscoveredScope>("custom");
  const [sourceFilter, setSourceFilter] = useState<DiscoveredSource | "all">(
    "all",
  );
  const [unmanagedOnly, setUnmanagedOnly] = useState(false);
  const [selectedId, setSelectedId] = useState("");
  const [mobileInspectorOpen, setMobileInspectorOpen] = useState(false);
  const [nowTick, setNowTick] = useState(() => Date.now());

  useEffect(() => {
    const timer = window.setInterval(() => setNowTick(Date.now()), 15_000);
    return () => window.clearInterval(timer);
  }, []);

  const allItems = view.data?.items ?? [];
  const normalizedQuery = query.trim().toLowerCase();

  const scopeCounts = useMemo(() => {
    let custom = 0;
    let failing = 0;
    let managed = 0;
    let vendor = 0;
    for (const item of allItems) {
      if (item.origin === "custom") custom += 1;
      if (item.origin === "vendor") vendor += 1;
      if (item.state === "failing") failing += 1;
      if (item.managedBy) managed += 1;
    }
    return {
      custom,
      all: allItems.length,
      failing,
      managed,
      vendor,
    };
  }, [allItems]);

  const scopedItems = useMemo(() => {
    return allItems.filter((item) => {
      if (scope === "custom" && item.origin !== "custom") return false;
      if (scope === "vendor" && item.origin !== "vendor") return false;
      if (scope === "failing" && item.state !== "failing") return false;
      if (scope === "managed" && !item.managedBy) return false;
      if (unmanagedOnly && item.managedBy) return false;
      return true;
    });
  }, [allItems, scope, unmanagedOnly]);

  const sourceCounts = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const item of scopedItems) {
      counts[item.source] = (counts[item.source] ?? 0) + 1;
    }
    return counts;
  }, [scopedItems]);

  const visibleItems = useMemo(() => {
    const filtered = scopedItems.filter((item) => {
      if (sourceFilter !== "all" && item.source !== sourceFilter) return false;
      if (!normalizedQuery) return true;
      const haystack = [
        item.name,
        item.label,
        item.source,
        sourceFullLabel(item.source),
        item.command ?? "",
        item.schedule ?? "",
        item.plistPath ?? "",
        item.workingDir ?? "",
        item.detail ?? "",
        item.managedBy ?? "",
        ...(item.ports ?? []),
      ]
        .join(" ")
        .toLowerCase();
      return haystack.includes(normalizedQuery);
    });
    return [...filtered].sort(compareDiscoveredItems);
  }, [normalizedQuery, scopedItems, sourceFilter]);

  const selectedItem = useMemo(() => {
    if (selectedId) {
      const exact = visibleItems.find((item) => item.id === selectedId);
      if (exact) return exact;
    }
    return visibleItems[0] ?? null;
  }, [selectedId, visibleItems]);

  const summary = view.data?.summary;
  const scannedAge = view.data?.scannedAt
    ? formatRelativeAge(view.data.scannedAt, nowTick)
    : "";

  function resetFilters() {
    setScope("all");
    setSourceFilter("all");
    setUnmanagedOnly(false);
  }

  return (
    <div className="discovered-page">
      {normalizedQuery && (otherHits.control > 0 || otherHits.network > 0) ? (
        <div className="cross-search-bar" role="status">
          <span>Search also matches:</span>
          {otherHits.control > 0 ? (
            <button
              type="button"
              className="link-pill"
              onClick={() => onJumpTab("control")}
            >
              {otherHits.control} in Control
              <ArrowRight size={13} weight="bold" aria-hidden="true" />
            </button>
          ) : null}
          {otherHits.network > 0 ? (
            <button
              type="button"
              className="link-pill"
              onClick={() => onJumpTab("network")}
            >
              {otherHits.network} in Network
              <ArrowRight size={13} weight="bold" aria-hidden="true" />
            </button>
          ) : null}
        </div>
      ) : null}

      <div className="page-header">
        <div>
          <h1 className="page-title">On this machine</h1>
          <p className="page-subtitle">
            Auto-discovered LaunchAgents, daemons, login items, cron jobs,
            Homebrew services, Docker containers, and TCP listeners. Add any
            unmanaged item to Control in one click.
          </p>
        </div>

        <div className="page-header__actions">
          {scannedAge ? (
            <span className="scan-age mono">Scanned {scannedAge}</span>
          ) : null}
          <button
            type="button"
            className="btn btn--secondary"
            disabled={view.refreshing}
            onClick={onRefresh}
          >
            <ArrowsClockwise
              size={15}
              weight="regular"
              className={view.refreshing ? "spin" : ""}
              aria-hidden="true"
            />
            <span>{view.refreshing ? "Scanning…" : "Refresh"}</span>
          </button>
        </div>
      </div>

      {view.status === "loading" ? (
        <div className="skeleton-stack" aria-busy="true" aria-label="Scanning host processes">
          <div className="skeleton-bar skeleton-bar--wide" />
          <div className="skeleton-row" />
          <div className="skeleton-row" />
          <div className="skeleton-row" />
          <div className="skeleton-row" />
          <div className="skeleton-row" />
        </div>
      ) : view.status === "unavailable" ? (
        <div className="unavailable-panel">
          <HardDrives size={28} weight="regular" aria-hidden="true" />
          <div>
            <h2>Host discovery unavailable</h2>
            <p>
              {view.detail ||
                "Could not read discovered processes from this Detent server."}
            </p>
          </div>
          <button type="button" className="btn btn--secondary" onClick={onRefresh}>
            <ArrowsClockwise size={15} weight="regular" aria-hidden="true" />
            <span>Retry scan</span>
          </button>
        </div>
      ) : (
        <>
          {view.data?.state === "partial" &&
          view.data.warnings &&
          view.data.warnings.length > 0 ? (
            <div className="notice-banner notice-banner--warn" role="status">
              <Warning size={18} weight="fill" aria-hidden="true" />
              <div className="notice-banner__content">
                <strong>Partial scan</strong>
                <span>{view.data.warnings.join(" · ")}</span>
              </div>
            </div>
          ) : null}

          {summary ? (
            <div className="summary-strip" role="region" aria-label="Discovery summary">
              <div className="summary-cell">
                <span className="summary-cell__label">Custom</span>
                <strong className="summary-cell__value mono">
                  {summary.custom}
                </strong>
              </div>
              <div className="summary-cell">
                <span className="summary-cell__label">Unmanaged</span>
                <strong className="summary-cell__value mono">
                  {summary.unmanaged}
                </strong>
              </div>
              <div className="summary-cell">
                <span className="summary-cell__label">Running</span>
                <strong className="summary-cell__value mono summary-cell__value--ok">
                  {summary.running}
                </strong>
              </div>
              <button
                type="button"
                className={`summary-cell summary-cell--button ${
                  summary.failing > 0 ? "summary-cell--err" : ""
                }`}
                onClick={() => {
                  setScope("failing");
                  setSourceFilter("all");
                  setUnmanagedOnly(false);
                }}
              >
                <span className="summary-cell__label">Failing</span>
                <strong className="summary-cell__value mono">
                  {summary.failing}
                </strong>
              </button>
              <div className="summary-cell">
                <span className="summary-cell__label">Total observed</span>
                <strong className="summary-cell__value mono">
                  {summary.total}
                </strong>
              </div>
            </div>
          ) : null}

          <div className="filter-bar">
            <div className="filter-row">
              <div
                className="pill-group"
                role="group"
                aria-label="Filter by scope"
              >
                {(
                  [
                    { id: "custom", label: "Custom", count: scopeCounts.custom },
                    { id: "all", label: "All", count: scopeCounts.all },
                    {
                      id: "failing",
                      label: "Failing",
                      count: scopeCounts.failing,
                      alert: scopeCounts.failing > 0,
                    },
                    { id: "managed", label: "Managed", count: scopeCounts.managed },
                    { id: "vendor", label: "Vendor", count: scopeCounts.vendor },
                  ] as const
                ).map((entry) => (
                  <button
                    key={entry.id}
                    type="button"
                    aria-pressed={scope === entry.id}
                    className={`filter-pill ${
                      scope === entry.id ? "filter-pill--active" : ""
                    } ${"alert" in entry && entry.alert ? "filter-pill--alert" : ""}`}
                    onClick={() => {
                      setScope(entry.id);
                      if (entry.id === "managed") setUnmanagedOnly(false);
                    }}
                  >
                    <span>{entry.label}</span>
                    <span className="filter-pill__count mono">{entry.count}</span>
                  </button>
                ))}
              </div>

              {scope !== "managed" ? (
                <label className="toggle-chip">
                  <input
                    type="checkbox"
                    checked={unmanagedOnly}
                    onChange={(event) => setUnmanagedOnly(event.target.checked)}
                  />
                  <span>Unmanaged only</span>
                </label>
              ) : null}
            </div>

            <div
              className="source-pills"
              role="group"
              aria-label="Filter by source"
            >
              <button
                type="button"
                aria-pressed={sourceFilter === "all"}
                className={`source-pill ${sourceFilter === "all" ? "source-pill--active" : ""}`}
                onClick={() => setSourceFilter("all")}
              >
                <span>All sources</span>
                <span className="mono">{scopedItems.length}</span>
              </button>

              {DISCOVERED_SOURCES.map((src) => {
                const count = sourceCounts[src.id] ?? 0;
                const active = sourceFilter === src.id;
                return (
                  <button
                    key={src.id}
                    type="button"
                    aria-pressed={active}
                    className={`source-pill ${active ? "source-pill--active" : ""} ${
                      count === 0 && !active ? "source-pill--zero" : ""
                    }`}
                    onClick={() =>
                      setSourceFilter(active ? "all" : src.id)
                    }
                  >
                    <span>{src.shortLabel}</span>
                    <span className="mono">{count}</span>
                  </button>
                );
              })}
            </div>
          </div>

          <div className="workspace workspace--split">
            <div className="workspace__main">
              {visibleItems.length > 0 ? (
                <div className="discovered-list" role="list">
                  {visibleItems.map((item) => {
                    const isSelected = selectedItem?.id === item.id;
                    const isFailing = item.state === "failing";
                    const secondaryLine =
                      item.command || item.schedule || item.detail || item.plistPath;

                    return (
                      <button
                        key={item.id}
                        type="button"
                        role="listitem"
                        className={`disc-row ${
                          isSelected ? "disc-row--selected" : ""
                        } ${isFailing ? "disc-row--failing" : ""}`}
                        aria-current={isSelected ? "true" : undefined}
                        onClick={() => {
                          setSelectedId(item.id);
                          setMobileInspectorOpen(true);
                        }}
                      >
                        <div className="disc-row__main">
                          <div className="disc-row__head">
                            <span className="disc-row__name">{item.name}</span>
                            {item.label && item.label !== item.name ? (
                              <span className="disc-row__label mono">
                                {item.label}
                              </span>
                            ) : null}
                          </div>

                          {secondaryLine ? (
                            <p className="disc-row__cmd mono">{secondaryLine}</p>
                          ) : null}

                          <div className="disc-row__tags">
                            <span className="tag mono">
                              {sourceLabel(item.source)}
                            </span>
                            {scope === "all" || scope === "failing" ? (
                              <span
                                className={`tag mono ${
                                  item.origin === "custom"
                                    ? "tag--accent"
                                    : "tag--subtle"
                                }`}
                              >
                                {item.origin}
                              </span>
                            ) : null}
                            {item.managedBy ? (
                              <span className="tag tag--managed mono">
                                managed: {item.managedBy}
                              </span>
                            ) : (
                              <span className="tag tag--subtle mono">
                                unmanaged
                              </span>
                            )}
                            {item.ports && item.ports.length > 0
                              ? item.ports.slice(0, 3).map((port) => (
                                  <span key={port} className="tag tag--port mono">
                                    {port}
                                  </span>
                                ))
                              : null}
                          </div>
                        </div>

                        <div className="disc-row__aside">
                          <DiscoveredStateBadge
                            state={item.state}
                            exitCode={item.lastExitCode}
                          />
                          <div className="disc-row__metrics mono">
                            {item.pid ? <span>pid {item.pid}</span> : null}
                            {item.memoryBytes ? (
                              <span>{formatBytes(item.memoryBytes)}</span>
                            ) : null}
                            {item.cpuPercent ? (
                              <span>{formatCpu(item.cpuPercent)}</span>
                            ) : null}
                            {!item.pid && !item.memoryBytes && item.schedule ? (
                              <span>{item.schedule}</span>
                            ) : null}
                          </div>
                        </div>
                      </button>
                    );
                  })}
                </div>
              ) : (
                <div className="empty-panel">
                  <MagnifyingGlass
                    size={24}
                    weight="regular"
                    aria-hidden="true"
                  />
                  <p>
                    {allItems.length === 0
                      ? "No processes or launchers were returned by the host scanner."
                      : normalizedQuery
                        ? `No discovered items match “${query}” under the current filters.`
                        : "No discovered items match the active scope and source filters."}
                  </p>
                  {allItems.length > 0 &&
                  (scope !== "all" || sourceFilter !== "all" || unmanagedOnly) ? (
                    <button
                      type="button"
                      className="btn btn--secondary"
                      onClick={resetFilters}
                    >
                      Show all {allItems.length} discovered items
                    </button>
                  ) : null}
                </div>
              )}
            </div>

            {selectedItem ? (
              <aside
                className={`inspector ${
                  mobileInspectorOpen ? "inspector--open" : ""
                }`}
                aria-label={`Process inspector for ${selectedItem.name}`}
              >
                <div
                  className="inspector__backdrop"
                  onClick={() => setMobileInspectorOpen(false)}
                  aria-hidden="true"
                />
                <div className="inspector__surface">
                  <DiscoveredInspector
                    item={selectedItem}
                    stacks={stacks}
                    onClose={() => setMobileInspectorOpen(false)}
                    onAdopt={onAdopt}
                    onToast={onToast}
                    onJumpToManagedService={onJumpToManagedService}
                  />
                </div>
              </aside>
            ) : null}
          </div>
        </>
      )}
    </div>
  );
}

function supportsRestartAction(source: DiscoveredSource): boolean {
  return (
    source === "launchd-user" ||
    source === "launchd-global" ||
    source === "login-item" ||
    source === "brew" ||
    source === "docker"
  );
}

function defaultStackForAdopt(stacks: Stack[]): string {
  const preferred = stacks.find((stack) => stack.id === "automations");
  if (preferred) return preferred.id;
  const localScripts = stacks.find((stack) => stack.id === "local-scripts");
  if (localScripts) return localScripts.id;
  return stacks[0]?.id ?? "local-scripts";
}

function deriveEndpoint(ports?: string[]): string {
  if (!ports || ports.length === 0) return "";
  for (const port of ports) {
    if (port.startsWith("127.0.0.1:")) {
      return `http://${port}`;
    }
    if (port.startsWith("*:")) {
      return `http://127.0.0.1:${port.slice(2)}`;
    }
  }
  return "";
}

function DiscoveredInspector({
  item,
  stacks,
  onClose,
  onAdopt,
  onToast,
  onJumpToManagedService,
}: {
  item: DiscoveredItem;
  stacks: Stack[];
  onClose: () => void;
  onAdopt: (req: AdoptRequest) => Promise<void>;
  onToast: (message: string) => void;
  onJumpToManagedService: (serviceId: string) => void;
}) {
  const [showYaml, setShowYaml] = useState(false);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [targetStack, setTargetStack] = useState(() =>
    defaultStackForAdopt(stacks),
  );
  const [includeRestart, setIncludeRestart] = useState(() =>
    supportsRestartAction(item.source),
  );
  const [adopting, setAdopting] = useState(false);

  useEffect(() => {
    setIncludeRestart(supportsRestartAction(item.source));
    setShowYaml(false);
  }, [item.id, item.source]);

  const yamlSnippet = useMemo(() => buildDetentYamlSnippet(item), [item]);
  const canRestart = supportsRestartAction(item.source);

  async function handleAdoptClick() {
    setAdopting(true);
    try {
      const id = slugifyServiceId(item.name || item.label);
      const displayName = titleCase(item.name.replaceAll(".", " ")) || item.name;
      await onAdopt({
        id,
        name: displayName,
        endpoint: deriveEndpoint(item.ports),
        stack: targetStack,
        newStackName: targetStack === "local-scripts" ? "Local Scripts" : undefined,
        source: item.source,
        label: item.label || item.name,
        domain: item.domain,
        command: item.command,
        includeRestart: canRestart && includeRestart,
      });
    } catch {
      // Toast already surfaced by onAdopt
    } finally {
      setAdopting(false);
    }
  }

  async function handleCopy(key: string, value: string, label: string) {
    const ok = await copyToClipboard(value);
    if (ok) {
      setCopiedKey(key);
      onToast(`Copied ${label}`);
      window.setTimeout(() => {
        setCopiedKey((current) => (current === key ? null : current));
      }, 1800);
    } else {
      onToast(`Could not copy ${label}`);
    }
  }

  const paths: { key: string; label: string; value: string }[] = [
    item.plistPath
      ? { key: "plist", label: "Plist", value: item.plistPath }
      : null,
    item.workingDir
      ? { key: "cwd", label: "Working dir", value: item.workingDir }
      : null,
    item.stdoutPath
      ? { key: "stdout", label: "Stdout log", value: item.stdoutPath }
      : null,
    item.stderrPath
      ? { key: "stderr", label: "Stderr log", value: item.stderrPath }
      : null,
  ].filter((entry): entry is { key: string; label: string; value: string } =>
    Boolean(entry),
  );

  return (
    <div className="inspector-content">
      <div className="inspector-head">
        <div className="inspector-head__title">
          <h2>{item.name}</h2>
          <DiscoveredStateBadge
            state={item.state}
            exitCode={item.lastExitCode}
          />
        </div>
        <button
          type="button"
          className="icon-button inspector-head__close"
          aria-label="Close process inspector"
          onClick={onClose}
        >
          <X size={16} weight="bold" aria-hidden="true" />
        </button>
      </div>

      <div className="inspector-subtags">
        <span className="tag mono">{sourceFullLabel(item.source)}</span>
        <span
          className={`tag mono ${item.origin === "custom" ? "tag--accent" : "tag--subtle"}`}
        >
          {item.origin}
        </span>
        {item.domain ? <span className="tag tag--subtle mono">{item.domain}</span> : null}
      </div>

      {item.label && item.label !== item.name ? (
        <p className="inspector-label-code mono">{item.label}</p>
      ) : null}

      {item.detail ? (
        <div
          className={`detail-callout ${
            item.state === "failing" ? "detail-callout--err" : ""
          }`}
        >
          {item.state === "failing" ? (
            <WarningCircle size={16} weight="fill" aria-hidden="true" />
          ) : null}
          <span className="mono">{item.detail}</span>
        </div>
      ) : null}

      {item.managedBy ? (
        <div className="managed-callout">
          <div>
            <span>Managed in Detent as</span>
            <strong className="mono">{item.managedBy}</strong>
          </div>
          <button
            type="button"
            className="btn btn--secondary btn--sm"
            onClick={() => onJumpToManagedService(item.managedBy!)}
          >
            <SlidersHorizontal size={14} weight="regular" aria-hidden="true" />
            <span>Open in Control</span>
          </button>
        </div>
      ) : (
        <div className="adopt-callout">
          <div className="adopt-callout__head">
            <strong>Track in Detent</strong>
            <span className="mono">writes detent.yaml</span>
          </div>
          <div className="adopt-callout__controls">
            <select
              aria-label="Target stack"
              className="adopt-select"
              value={targetStack}
              disabled={adopting}
              onChange={(event) => setTargetStack(event.target.value)}
            >
              {stacks.map((stack) => (
                <option key={stack.id} value={stack.id}>
                  Stack: {stack.name}
                </option>
              ))}
              {!stacks.some((stack) => stack.id === "local-scripts") ? (
                <option value="local-scripts">+ New stack: Local Scripts</option>
              ) : null}
            </select>
            <button
              type="button"
              className="btn btn--primary"
              disabled={adopting}
              onClick={() => void handleAdoptClick()}
            >
              <Plus size={15} weight="bold" aria-hidden="true" />
              <span>{adopting ? "Adding…" : "Add to Detent"}</span>
            </button>
          </div>
          {canRestart ? (
            <label className="adopt-check">
              <input
                type="checkbox"
                checked={includeRestart}
                disabled={adopting}
                onChange={(event) => setIncludeRestart(event.target.checked)}
              />
              <span>Include one-click restart action</span>
            </label>
          ) : null}
        </div>
      )}

      <div className="inspector-section">
        <h3 className="inspector-label">Observed state</h3>
        <dl className="kv-grid">
          {item.pid ? (
            <div>
              <dt>PID</dt>
              <dd className="mono">{item.pid}</dd>
            </div>
          ) : null}
          {typeof item.lastExitCode === "number" ? (
            <div>
              <dt>Last exit</dt>
              <dd
                className={`mono ${item.lastExitCode !== 0 ? "text-err" : ""}`}
              >
                {item.lastExitCode}
              </dd>
            </div>
          ) : null}
          {item.uptime ? (
            <div>
              <dt>Uptime</dt>
              <dd className="mono">{item.uptime}</dd>
            </div>
          ) : null}
          {item.memoryBytes ? (
            <div>
              <dt>Memory</dt>
              <dd className="mono">{formatBytes(item.memoryBytes)}</dd>
            </div>
          ) : null}
          {item.cpuPercent ? (
            <div>
              <dt>CPU</dt>
              <dd className="mono">{formatCpu(item.cpuPercent)}</dd>
            </div>
          ) : null}
          {item.ports && item.ports.length > 0 ? (
            <div className="kv-grid__full">
              <dt>Ports</dt>
              <dd className="mono">{item.ports.join(", ")}</dd>
            </div>
          ) : null}
          {item.schedule ? (
            <div className="kv-grid__full">
              <dt>Schedule</dt>
              <dd className="mono kv-wrap">{item.schedule}</dd>
            </div>
          ) : null}
          {!item.pid &&
          typeof item.lastExitCode !== "number" &&
          !item.uptime &&
          !item.memoryBytes &&
          !item.cpuPercent &&
          (!item.ports || item.ports.length === 0) &&
          !item.schedule ? (
            <div className="kv-grid__full">
              <dt>Status</dt>
              <dd className="mono">{item.state}</dd>
            </div>
          ) : null}
        </dl>
      </div>

      {item.command ? (
        <div className="inspector-section">
          <div className="inspector-label-row">
            <h3 className="inspector-label">Sanitized command</h3>
            <button
              type="button"
              className="copy-inline"
              onClick={() =>
                void handleCopy("command", item.command!, "command")
              }
            >
              {copiedKey === "command" ? (
                <Check size={13} weight="bold" aria-hidden="true" />
              ) : (
                <Copy size={13} weight="regular" aria-hidden="true" />
              )}
              <span>{copiedKey === "command" ? "Copied" : "Copy"}</span>
            </button>
          </div>
          <pre className="code-block">
            <code>{item.command}</code>
          </pre>
        </div>
      ) : null}

      {paths.length > 0 ? (
        <div className="inspector-section">
          <h3 className="inspector-label">Files & paths</h3>
          <div className="path-list">
            {paths.map((entry) => (
              <div key={entry.key} className="path-item">
                <div className="path-item__meta">
                  <span className="path-item__label">{entry.label}</span>
                  <code className="path-item__val">{entry.value}</code>
                </div>
                <button
                  type="button"
                  className="icon-button"
                  aria-label={`Copy ${entry.label}`}
                  onClick={() =>
                    void handleCopy(entry.key, entry.value, entry.label)
                  }
                >
                  {copiedKey === entry.key ? (
                    <Check size={14} weight="bold" aria-hidden="true" />
                  ) : (
                    <Copy size={14} weight="regular" aria-hidden="true" />
                  )}
                </button>
              </div>
            ))}
          </div>
        </div>
      ) : null}

      <div className="inspector-section">
        <h3 className="inspector-label">Manual YAML snippet</h3>
        <div className="snippet-actions">
          <button
            type="button"
            className="btn btn--secondary"
            onClick={() =>
              void handleCopy("yaml", yamlSnippet, "detent.yaml snippet")
            }
          >
            {copiedKey === "yaml" ? (
              <Check size={15} weight="bold" aria-hidden="true" />
            ) : (
              <FileCode size={15} weight="regular" aria-hidden="true" />
            )}
            <span>
              {copiedKey === "yaml"
                ? "Copied snippet"
                : "Copy YAML"}
            </span>
          </button>

          <button
            type="button"
            className="btn btn--ghost"
            aria-expanded={showYaml}
            onClick={() => setShowYaml((prev) => !prev)}
          >
            <Code size={15} weight="regular" aria-hidden="true" />
            <span>{showYaml ? "Hide YAML" : "Preview"}</span>
          </button>
        </div>

        {showYaml ? (
          <pre className="code-block code-block--yaml">
            <code>{yamlSnippet}</code>
          </pre>
        ) : null}

        {item.command && !showYaml ? (
          <button
            type="button"
            className="copy-inline copy-inline--subtle"
            onClick={() =>
              void handleCopy("command-foot", item.command!, "command")
            }
          >
            <Terminal size={13} weight="regular" aria-hidden="true" />
            <span>Copy raw command</span>
          </button>
        ) : null}
      </div>
    </div>
  );
}
