import { Circle, Clock, WarningCircle } from "@phosphor-icons/react";
import type { DiscoveredState, Health } from "../types";

export function HealthBadge({
  health,
  compact = false,
}: {
  health: Health;
  compact?: boolean;
}) {
  return (
    <span className={`status-pill status-pill--${health}`}>
      <Circle weight="fill" aria-hidden="true" />
      {!compact ? <span>{health}</span> : null}
    </span>
  );
}

export function DiscoveredStateBadge({
  state,
  exitCode,
}: {
  state: DiscoveredState;
  exitCode?: number;
}) {
  const showExit =
    state === "failing" && typeof exitCode === "number" && exitCode !== 0;

  return (
    <span className={`status-pill status-pill--disc-${state}`}>
      {state === "failing" ? (
        <WarningCircle weight="fill" aria-hidden="true" />
      ) : state === "scheduled" ? (
        <Clock weight="bold" aria-hidden="true" />
      ) : (
        <Circle weight="fill" aria-hidden="true" />
      )}
      <span>{showExit ? `failing · exit ${exitCode}` : state}</span>
    </span>
  );
}
