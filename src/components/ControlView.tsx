import {
  ArrowRight,
  ArrowsClockwise,
  ArrowSquareOut,
  Brain,
  CaretDown,
  CaretRight,
  ClockCounterClockwise,
  Cube,
  Gauge,
  GitBranch,
  Infinity as InfinityIcon,
  MagnifyingGlass,
  Moon,
  Play,
  Pulse,
  SquaresFour,
  Stop,
  Terminal,
  X,
} from "@phosphor-icons/react";
import { useMemo, useState } from "react";
import type { DetentState, Mode, Service, ServiceAction, Stack } from "../types";
import { basename, formatBytes, formatCpu, titleCase } from "../utils/format";
import { HealthBadge } from "./StatusBadge";

const modeIcons = [Moon, SquaresFour, Brain, InfinityIcon];
const stackIcons: Record<string, typeof Cube> = {
  core: Cube,
  "local-ai": Brain,
  observability: Pulse,
  automations: Gauge,
};

type ControlViewProps = {
  state: DetentState;
  query: string;
  selectedServiceId: string;
  mobileInspectorOpen: boolean;
  onSelectService: (id: string, openDrawer?: boolean) => void;
  onCloseMobileInspector: () => void;
  onChooseMode: (mode: Mode) => void;
  runningAction: string | null;
  onRunAction: (service: Service, action: ServiceAction) => void;
  otherHits: { discovered: number; network: number };
  onJumpTab: (tab: "discovered" | "network") => void;
};

export function ControlView({
  state,
  query,
  selectedServiceId,
  mobileInspectorOpen,
  onSelectService,
  onCloseMobileInspector,
  onChooseMode,
  runningAction,
  onRunAction,
  otherHits,
  onJumpTab,
}: ControlViewProps) {
  const [collapsedStacks, setCollapsedStacks] = useState<Set<string>>(
    () => new Set(),
  );

  const normalizedQuery = query.trim().toLowerCase();
  const serviceMap = useMemo(
    () => new Map(state.services.map((svc) => [svc.id, svc])),
    [state.services],
  );

  const filteredStacks = useMemo(() => {
    if (!normalizedQuery) return state.stacks;
    return state.stacks.filter((stack) => {
      const stackText = `${stack.name} ${stack.description} ${stack.runtime}`.toLowerCase();
      if (stackText.includes(normalizedQuery)) return true;
      return stack.services.some((id) => {
        const svc = serviceMap.get(id);
        if (!svc) return id.toLowerCase().includes(normalizedQuery);
        return `${svc.name} ${svc.description} ${svc.runtime} ${svc.detail ?? ""} ${svc.endpoint ?? ""}`
          .toLowerCase()
          .includes(normalizedQuery);
      });
    });
  }, [normalizedQuery, serviceMap, state.stacks]);

  const unstackedServices = useMemo(() => {
    const inAnyStack = new Set(state.stacks.flatMap((stack) => stack.services));
    const orphan = state.services.filter((svc) => !inAnyStack.has(svc.id));
    if (!normalizedQuery) return orphan;
    return orphan.filter((svc) =>
      `${svc.name} ${svc.description} ${svc.runtime} ${svc.detail ?? ""}`
        .toLowerCase()
        .includes(normalizedQuery),
    );
  }, [normalizedQuery, state.services, state.stacks]);

  const maxStackMemory = useMemo(() => {
    return Math.max(
      ...state.stacks.map((stack) =>
        stack.services.reduce(
          (sum, id) => sum + (serviceMap.get(id)?.memoryBytes ?? 0),
          0,
        ),
      ),
      1,
    );
  }, [serviceMap, state.stacks]);

  const totalMemoryBytes = useMemo(
    () => state.services.reduce((sum, svc) => sum + (svc.memoryBytes || 0), 0),
    [state.services],
  );

  const nominalCount = state.services.filter(
    (svc) => svc.health === "nominal",
  ).length;
  const currentMode = state.modes.find((mode) => mode.id === state.activeMode);
  const selectedService =
    serviceMap.get(selectedServiceId) ?? state.services[0];

  function toggleStack(stackId: string) {
    setCollapsedStacks((prev) => {
      const next = new Set(prev);
      if (next.has(stackId)) next.delete(stackId);
      else next.add(stackId);
      return next;
    });
  }

  return (
    <div className="workspace workspace--split">
      <div className="workspace__main">
        {normalizedQuery && (otherHits.discovered > 0 || otherHits.network > 0) ? (
          <div className="cross-search-bar" role="status">
            <span>Search also matches:</span>
            {otherHits.discovered > 0 ? (
              <button
                type="button"
                className="link-pill"
                onClick={() => onJumpTab("discovered")}
              >
                {otherHits.discovered} in Discovered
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

        <section className="section-block" aria-labelledby="modes-heading">
          <div className="section-head">
            <h1 id="modes-heading" className="section-heading">
              Operating modes
            </h1>
            <p className="section-meta mono">
              <span>Active: {currentMode?.name ?? state.activeMode ?? "Custom"}</span>
              <span aria-hidden="true">·</span>
              <span>
                {nominalCount}/{state.services.length} nominal
              </span>
              {totalMemoryBytes > 0 ? (
                <>
                  <span aria-hidden="true">·</span>
                  <span>{formatBytes(totalMemoryBytes)} RAM</span>
                </>
              ) : null}
            </p>
          </div>

          <div className="mode-rail" role="group" aria-label="Select operating mode">
            {state.modes.map((mode, index) => {
              const Icon = modeIcons[index % modeIcons.length];
              const isActive = state.activeMode === mode.id;
              const desc =
                mode.description ||
                `${mode.started.length} start · ${mode.stopped.length} stop`;

              return (
                <button
                  key={mode.id}
                  type="button"
                  className={`mode-card ${isActive ? "mode-card--active" : ""}`}
                  aria-pressed={isActive}
                  onClick={() => onChooseMode(mode)}
                >
                  <div className="mode-card__top">
                    <span className="mode-card__icon">
                      <Icon size={18} weight="regular" aria-hidden="true" />
                    </span>
                    <span className="mode-card__name">{mode.name}</span>
                    {isActive ? (
                      <span className="mode-card__active-tag">Active</span>
                    ) : null}
                  </div>
                  <p className="mode-card__desc">{desc}</p>
                  <span className="mode-card__cta">
                    {isActive ? (
                      "Current profile"
                    ) : (
                      <>
                        Review plan
                        <ArrowRight size={12} weight="bold" aria-hidden="true" />
                      </>
                    )}
                  </span>
                </button>
              );
            })}
          </div>
        </section>

        <section className="section-block" aria-labelledby="stacks-heading">
          <div className="section-head">
            <h2 id="stacks-heading" className="section-heading">
              Managed stacks
            </h2>
            <span className="section-meta mono">
              {filteredStacks.length} {filteredStacks.length === 1 ? "stack" : "stacks"} ·{" "}
              {state.services.length} services
            </span>
          </div>

          {filteredStacks.length > 0 ? (
            <div className="stack-list">
              {filteredStacks.map((stack) => {
                const isExpanded =
                  normalizedQuery.length > 0 || !collapsedStacks.has(stack.id);
                const members = stack.services
                  .map((id) => serviceMap.get(id))
                  .filter((svc): svc is Service => Boolean(svc));
                const visibleMembers = normalizedQuery
                  ? members.filter((svc) => {
                      const stackMatches = `${stack.name} ${stack.description}`
                        .toLowerCase()
                        .includes(normalizedQuery);
                      if (stackMatches) return true;
                      return `${svc.name} ${svc.description} ${svc.runtime} ${svc.detail ?? ""} ${svc.endpoint ?? ""}`
                        .toLowerCase()
                        .includes(normalizedQuery);
                    })
                  : members;

                return (
                  <StackGroup
                    key={stack.id}
                    stack={stack}
                    members={visibleMembers}
                    allMemberCount={members.length}
                    expanded={isExpanded}
                    maxStackMemory={maxStackMemory}
                    selectedServiceId={selectedService?.id ?? ""}
                    onToggle={() => toggleStack(stack.id)}
                    onSelectService={onSelectService}
                  />
                );
              })}
            </div>
          ) : (
            <div className="empty-panel">
              <MagnifyingGlass size={24} weight="regular" aria-hidden="true" />
              <p>No managed stacks match “{query}”.</p>
            </div>
          )}

          {unstackedServices.length > 0 ? (
            <div className="stack-group" style={{ marginTop: 14 }}>
              <div className="stack-group__head stack-group__head--static">
                <div className="stack-group__title">
                  <Cube size={18} weight="regular" aria-hidden="true" />
                  <div>
                    <strong>Standalone services</strong>
                    <span className="stack-group__desc">
                      Declared outside a stack
                    </span>
                  </div>
                </div>
              </div>
              <div className="service-table">
                {unstackedServices.map((svc) => (
                  <ServiceRow
                    key={svc.id}
                    service={svc}
                    selected={selectedService?.id === svc.id}
                    onSelect={() => onSelectService(svc.id, true)}
                  />
                ))}
              </div>
            </div>
          ) : null}
        </section>

        <section className="section-block" aria-labelledby="history-heading">
          <div className="section-head">
            <h2 id="history-heading" className="section-heading">
              Action history
            </h2>
            <span className="section-meta mono">
              SQLite log · {state.recentOutput.length} recorded
            </span>
          </div>

          <div className="history-panel">
            {state.recentOutput.length > 0 ? (
              <ul className="history-list">
                {state.recentOutput.map((entry, idx) => (
                  <li key={`${entry.at}-${idx}`} className="history-row">
                    <ClockCounterClockwise
                      size={14}
                      weight="regular"
                      aria-hidden="true"
                    />
                    <time className="history-row__time mono">{entry.at}</time>
                    <span className="history-row__msg mono">{entry.message}</span>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="history-empty">
                No actions executed yet. Running a declared service action or
                operating mode records its timestamp, exit status, and output
                here.
              </p>
            )}
          </div>
        </section>
      </div>

      {selectedService ? (
        <aside
          className={`inspector ${mobileInspectorOpen ? "inspector--open" : ""}`}
          aria-label={`Inspector for ${selectedService.name}`}
        >
          <div
            className="inspector__backdrop"
            onClick={onCloseMobileInspector}
            aria-hidden="true"
          />
          <div className="inspector__surface">
            <ServiceInspector
              service={selectedService}
              allServices={serviceMap}
              configPath={state.configPath}
              configRevision={state.configRevision}
              branch={state.branch}
              runningAction={runningAction}
              onRunAction={(action) => onRunAction(selectedService, action)}
              onSelectDependency={(depId) => onSelectService(depId, true)}
              onClose={onCloseMobileInspector}
            />
          </div>
        </aside>
      ) : null}
    </div>
  );
}

function StackGroup({
  stack,
  members,
  allMemberCount,
  expanded,
  maxStackMemory,
  selectedServiceId,
  onToggle,
  onSelectService,
}: {
  stack: Stack;
  members: Service[];
  allMemberCount: number;
  expanded: boolean;
  maxStackMemory: number;
  selectedServiceId: string;
  onToggle: () => void;
  onSelectService: (id: string, openDrawer?: boolean) => void;
}) {
  const Icon = stackIcons[stack.id] ?? Cube;
  const stackMemoryBytes = members.reduce(
    (sum, svc) => sum + (svc.memoryBytes || 0),
    0,
  );
  const barPct =
    stackMemoryBytes > 0
      ? Math.max(6, Math.min(100, (stackMemoryBytes / maxStackMemory) * 100))
      : 0;
  const nominalInStack = members.filter((svc) => svc.health === "nominal").length;

  return (
    <article
      className={`stack-group ${expanded ? "stack-group--expanded" : ""}`}
    >
      <button
        type="button"
        className="stack-group__head"
        aria-expanded={expanded}
        onClick={onToggle}
      >
        <div className="stack-group__title">
          <span className="stack-group__caret" aria-hidden="true">
            {expanded ? (
              <CaretDown size={14} weight="bold" />
            ) : (
              <CaretRight size={14} weight="bold" />
            )}
          </span>
          <span className="stack-group__icon" aria-hidden="true">
            <Icon size={18} weight="regular" />
          </span>
          <div className="stack-group__names">
            <strong>{stack.name}</strong>
            {stack.description ? (
              <span className="stack-group__desc">{stack.description}</span>
            ) : null}
          </div>
        </div>

        <div className="stack-group__metrics">
          <span className="tag mono">{stack.runtime}</span>
          <span className="stack-group__count mono">
            {nominalInStack}/{allMemberCount} up
          </span>
          <HealthBadge health={stack.health} />
          <div className="stack-group__resource">
            <span className="mono">{stack.resource || "—"}</span>
            <span
              className="meter"
              aria-label={`Memory footprint ${stack.resource || "unknown"}`}
            >
              <span style={{ width: `${barPct}%` }} />
            </span>
          </div>
          {stack.lastAction ? (
            <span className="stack-group__last mono" title={stack.lastAction}>
              {stack.lastActionAt ? `${stack.lastActionAt} · ` : ""}
              {stack.lastAction}
            </span>
          ) : null}
        </div>
      </button>

      {expanded ? (
        <div className="service-table" role="list">
          {members.length > 0 ? (
            members.map((svc) => (
              <ServiceRow
                key={svc.id}
                service={svc}
                selected={selectedServiceId === svc.id}
                onSelect={() => onSelectService(svc.id, true)}
              />
            ))
          ) : (
            <div className="service-table__empty">
              No services configured in this stack.
            </div>
          )}
        </div>
      ) : null}
    </article>
  );
}

function ServiceRow({
  service,
  selected,
  onSelect,
}: {
  service: Service;
  selected: boolean;
  onSelect: () => void;
}) {
  return (
    <div
      role="listitem"
      className={`service-row ${selected ? "service-row--selected" : ""}`}
    >
      <button
        type="button"
        className="service-row__trigger"
        aria-current={selected ? "true" : undefined}
        onClick={onSelect}
      >
        <div className="service-row__primary">
          <div className="service-row__name-line">
            <span className="service-row__name">{service.name}</span>
            <span className="tag tag--subtle mono">{service.runtime}</span>
            {service.dependsOn.length > 0 ? (
              <span className="service-row__deps mono">
                deps: {service.dependsOn.join(", ")}
              </span>
            ) : null}
          </div>
          <p className="service-row__sub">
            {service.detail || service.description || "No probe detail"}
          </p>
        </div>

        <div className="service-row__telemetry mono">
          <span className="service-row__stat" title="Uptime">
            {service.uptime || "—"}
          </span>
          <span className="service-row__stat" title="Memory">
            {service.memory || formatBytes(service.memoryBytes)}
          </span>
          <span className="service-row__stat service-row__stat--cpu" title="CPU">
            {formatCpu(service.cpuPercent)}
          </span>
          <HealthBadge health={service.health} />
        </div>
      </button>

      {service.endpoint ? (
        <a
          className="service-row__ext"
          href={service.endpoint}
          target="_blank"
          rel="noreferrer"
          aria-label={`Open ${service.name} endpoint`}
          title={service.endpoint}
        >
          <ArrowSquareOut size={15} weight="regular" aria-hidden="true" />
        </a>
      ) : null}
    </div>
  );
}

function ServiceInspector({
  service,
  allServices,
  configPath,
  configRevision,
  branch,
  runningAction,
  onRunAction,
  onSelectDependency,
  onClose,
}: {
  service: Service;
  allServices: Map<string, Service>;
  configPath: string;
  configRevision: string;
  branch: string;
  runningAction: string | null;
  onRunAction: (action: ServiceAction) => void;
  onSelectDependency: (id: string) => void;
  onClose: () => void;
}) {
  return (
    <div className="inspector-content">
      <div className="inspector-head">
        <div className="inspector-head__title">
          <h2>{service.name}</h2>
          <HealthBadge health={service.health} />
        </div>
        <button
          type="button"
          className="icon-button inspector-head__close"
          aria-label="Close service inspector"
          onClick={onClose}
        >
          <X size={16} weight="bold" aria-hidden="true" />
        </button>
      </div>

      {service.description ? (
        <p className="inspector-desc">{service.description}</p>
      ) : null}

      <div className="inspector-section">
        <h3 className="inspector-label">Declared actions</h3>
        {service.actions.length > 0 || service.endpoint ? (
          <div className="action-bar">
            {service.actions.map((action) => {
              const isBusy = runningAction === `${service.id}:${action.id}`;
              const idLower = action.id.toLowerCase();
              const isRestart =
                idLower.includes("restart") || idLower.includes("reload");
              const isStop =
                idLower.includes("stop") || idLower.includes("down");
              const isStart =
                !isRestart &&
                (idLower.includes("start") || idLower === "up");
              return (
                <button
                  key={action.id}
                  type="button"
                  className={`btn ${
                    action.confirmation || isStop
                      ? "btn--danger-outline"
                      : isStart
                        ? "btn--primary"
                        : "btn--secondary"
                  }`}
                  disabled={runningAction !== null}
                  onClick={() => onRunAction(action)}
                >
                  {isStop ? (
                    <Stop size={14} weight="fill" aria-hidden="true" />
                  ) : isRestart ? (
                    <ArrowsClockwise
                      size={14}
                      weight="regular"
                      className={isBusy ? "spin" : ""}
                      aria-hidden="true"
                    />
                  ) : isStart ? (
                    <Play size={14} weight="fill" aria-hidden="true" />
                  ) : (
                    <Terminal size={14} weight="regular" aria-hidden="true" />
                  )}
                  <span>
                    {isBusy
                      ? `${titleCase(action.id)}…`
                      : titleCase(action.id)}
                  </span>
                </button>
              );
            })}
            {service.endpoint ? (
              <a
                href={service.endpoint}
                target="_blank"
                rel="noreferrer"
                className="btn btn--ghost"
              >
                <span>Open</span>
                <ArrowSquareOut size={14} weight="regular" aria-hidden="true" />
              </a>
            ) : null}
          </div>
        ) : (
          <p className="inspector-note">
            Observe-only service. No actions are declared in detent.yaml.
          </p>
        )}
      </div>

      <div className="inspector-section">
        <h3 className="inspector-label">Runtime telemetry</h3>
        <dl className="kv-grid">
          <div>
            <dt>Runtime</dt>
            <dd className="mono">{service.runtime || "—"}</dd>
          </div>
          <div>
            <dt>Uptime</dt>
            <dd className="mono">{service.uptime || "—"}</dd>
          </div>
          <div>
            <dt>Memory</dt>
            <dd className="mono">
              {service.memory || formatBytes(service.memoryBytes)}
            </dd>
          </div>
          <div>
            <dt>CPU</dt>
            <dd className="mono">{formatCpu(service.cpuPercent)}</dd>
          </div>
          {service.endpoint ? (
            <div className="kv-grid__full">
              <dt>Endpoint</dt>
              <dd className="mono">
                <a
                  className="inline-link"
                  href={service.endpoint}
                  target="_blank"
                  rel="noreferrer"
                >
                  <span>{service.endpoint}</span>
                  <ArrowSquareOut
                    size={13}
                    weight="regular"
                    aria-hidden="true"
                  />
                </a>
              </dd>
            </div>
          ) : null}
          <div className="kv-grid__full">
            <dt>Probe detail</dt>
            <dd className="mono kv-wrap">{service.detail || "—"}</dd>
          </div>
          {service.consumers ? (
            <div className="kv-grid__full">
              <dt>Consumers</dt>
              <dd>{service.consumers}</dd>
            </div>
          ) : null}
        </dl>
      </div>

      {service.dependsOn.length > 0 ? (
        <div className="inspector-section">
          <h3 className="inspector-label">Dependencies</h3>
          <div className="chip-list">
            {service.dependsOn.map((depId) => {
              const target = allServices.get(depId);
              return (
                <button
                  key={depId}
                  type="button"
                  className="dep-chip"
                  disabled={!target}
                  onClick={() => target && onSelectDependency(target.id)}
                >
                  {target ? (
                    <HealthBadge health={target.health} compact />
                  ) : null}
                  <span>{target?.name ?? depId}</span>
                </button>
              );
            })}
          </div>
        </div>
      ) : null}

      <div className="inspector-section">
        <h3 className="inspector-label">Provenance</h3>
        <dl className="kv-list">
          <div>
            <dt>Config</dt>
            <dd className="mono" title={configPath}>
              {basename(configPath)}
            </dd>
          </div>
          <div>
            <dt>Revision</dt>
            <dd className="mono">
              {configRevision}
              {branch ? (
                <span className="branch-inline">
                  <GitBranch size={12} weight="regular" aria-hidden="true" />
                  {branch}
                </span>
              ) : null}
            </dd>
          </div>
          {service.actions.length > 0 ? (
            <div className="kv-list__stack">
              <dt>Declared commands</dt>
              <dd>
                <ul className="cmd-list">
                  {service.actions.map((action) => (
                    <li key={action.id} className="mono">
                      <span className="cmd-list__id">{action.id}</span>
                      <code>{action.command.join(" ")}</code>
                    </li>
                  ))}
                </ul>
              </dd>
            </div>
          ) : null}
        </dl>
      </div>
    </div>
  );
}
