import {
  GitBranch,
  Globe,
  HardDrives,
  MagnifyingGlass,
  SlidersHorizontal,
  X,
} from "@phosphor-icons/react";
import type { RefObject } from "react";
import type { DetentState, NavTab } from "../types";

type TopBarProps = {
  state: DetentState;
  connected: boolean;
  activeTab: NavTab;
  onTabChange: (tab: NavTab) => void;
  query: string;
  onQueryChange: (value: string) => void;
  searchInputRef: RefObject<HTMLInputElement | null>;
  degradedCount: number;
  discoveredCounts: {
    custom: number;
    unmanaged: number;
    failing: number;
    available: boolean;
  };
  serveCounts: {
    total: number;
    publicFunnel: number;
  };
  searchHits: {
    control: number;
    discovered: number;
    network: number;
  };
};

export function TopBar({
  state,
  connected,
  activeTab,
  onTabChange,
  query,
  onQueryChange,
  searchInputRef,
  degradedCount,
  discoveredCounts,
  serveCounts,
  searchHits,
}: TopBarProps) {
  const hasQuery = query.trim().length > 0;
  const nominal = state.health.nominal;
  const total = state.health.total || state.services.length;

  return (
    <header className="topbar">
      <div className="topbar__inner">
        <div className="topbar__brand">
          <div className="brand">
            <img
              className="brand__mark"
              src="/detent-mark.svg"
              alt=""
              width={28}
              height={28}
            />
            <span className="brand__name">Detent</span>
          </div>

          <div className="host-telemetry" aria-label="Host telemetry">
            <span
              className={`host-pill ${connected ? "host-pill--live" : "host-pill--offline"}`}
              title={
                connected
                  ? "Live SSE event stream connected"
                  : "Event stream disconnected; retrying"
              }
            >
              <span className="host-pill__dot" aria-hidden="true" />
              <span className="mono">{state.host}</span>
            </span>

            <span
              className={`telemetry-chip ${degradedCount > 0 ? "telemetry-chip--warn" : ""}`}
            >
              {degradedCount > 0
                ? `${degradedCount} degraded`
                : `${nominal}/${total} nominal`}
            </span>

            <span
              className="telemetry-chip telemetry-chip--rev"
              title={`Config ${state.configPath}`}
            >
              <span className="mono">{state.configRevision}</span>
              {state.branch ? (
                <>
                  <GitBranch size={13} weight="regular" aria-hidden="true" />
                  <span className="mono">{state.branch}</span>
                </>
              ) : null}
            </span>
          </div>
        </div>

        <nav className="nav-tabs" role="tablist" aria-label="Detent views">
          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "control"}
            className={`nav-tab ${activeTab === "control" ? "nav-tab--active" : ""}`}
            onClick={() => onTabChange("control")}
          >
            <SlidersHorizontal size={16} weight="regular" aria-hidden="true" />
            <span>Control</span>
            {hasQuery ? (
              <span className="nav-badge nav-badge--accent">
                {searchHits.control}
              </span>
            ) : degradedCount > 0 ? (
              <span className="nav-badge nav-badge--warn">{degradedCount}</span>
            ) : null}
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "discovered"}
            className={`nav-tab ${activeTab === "discovered" ? "nav-tab--active" : ""}`}
            onClick={() => onTabChange("discovered")}
          >
            <HardDrives size={16} weight="regular" aria-hidden="true" />
            <span>Discovered</span>
            {hasQuery ? (
              <span className="nav-badge nav-badge--accent">
                {searchHits.discovered}
              </span>
            ) : discoveredCounts.failing > 0 ? (
              <span
                className="nav-badge nav-badge--err"
                title={`${discoveredCounts.failing} failing discovered processes`}
              >
                {discoveredCounts.failing}
              </span>
            ) : discoveredCounts.available && discoveredCounts.custom > 0 ? (
              <span className="nav-badge">{discoveredCounts.custom}</span>
            ) : null}
          </button>

          <button
            type="button"
            role="tab"
            aria-selected={activeTab === "network"}
            className={`nav-tab ${activeTab === "network" ? "nav-tab--active" : ""}`}
            onClick={() => onTabChange("network")}
          >
            <Globe size={16} weight="regular" aria-hidden="true" />
            <span>Network</span>
            {hasQuery ? (
              <span className="nav-badge nav-badge--accent">
                {searchHits.network}
              </span>
            ) : serveCounts.publicFunnel > 0 ? (
              <span
                className="nav-badge nav-badge--warn"
                title={`${serveCounts.publicFunnel} public funnel route(s)`}
              >
                {serveCounts.total}
              </span>
            ) : serveCounts.total > 0 ? (
              <span className="nav-badge">{serveCounts.total}</span>
            ) : null}
          </button>
        </nav>

        <div className="search-wrap">
          <MagnifyingGlass
            className="search-wrap__icon"
            size={15}
            weight="regular"
            aria-hidden="true"
          />
          <input
            ref={searchInputRef}
            type="search"
            className="search-input"
            aria-label="Search services, stacks, discovered items, and routes"
            placeholder="Search services, scripts, routes…"
            value={query}
            onChange={(event) => onQueryChange(event.target.value)}
          />
          {query ? (
            <button
              type="button"
              className="search-clear"
              aria-label="Clear search"
              onClick={() => onQueryChange("")}
            >
              <X size={14} weight="bold" aria-hidden="true" />
            </button>
          ) : (
            <kbd className="search-kbd" aria-hidden="true">
              /
            </kbd>
          )}
        </div>
      </div>
    </header>
  );
}
