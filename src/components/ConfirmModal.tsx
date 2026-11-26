import {
  ArrowDown,
  ArrowUp,
  Check,
  Minus,
  Terminal,
  Warning,
  X,
} from "@phosphor-icons/react";
import { type ReactNode, useEffect } from "react";
import type { DetentState, Mode, Service, ServiceAction } from "../types";
import { expandModeTargets, titleCase } from "../utils/format";
import { HealthBadge } from "./StatusBadge";

export function ConfirmModal({
  title,
  description,
  details,
  actionLabel,
  danger = true,
  busy = false,
  onCancel,
  onConfirm,
}: {
  title: string;
  description: string;
  details?: ReactNode;
  actionLabel: string;
  danger?: boolean;
  busy?: boolean;
  onCancel: () => void;
  onConfirm: () => void;
}) {
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !busy) {
        onCancel();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [busy, onCancel]);

  return (
    <div
      className="modal-backdrop"
      role="presentation"
      onMouseDown={() => {
        if (!busy) onCancel();
      }}
    >
      <div
        className="confirm-dialog"
        role="alertdialog"
        aria-modal="true"
        aria-labelledby="confirm-title"
        aria-describedby="confirm-desc"
        onMouseDown={(event) => event.stopPropagation()}
      >
        <div className="confirm-dialog__head">
          <div className="confirm-dialog__icon">
            <Warning size={22} weight="fill" aria-hidden="true" />
          </div>
          <div className="confirm-dialog__titles">
            <h2 id="confirm-title">{title}</h2>
            <p id="confirm-desc">{description}</p>
          </div>
          <button
            type="button"
            className="icon-button"
            aria-label="Close dialog"
            disabled={busy}
            onClick={onCancel}
          >
            <X size={16} weight="bold" aria-hidden="true" />
          </button>
        </div>

        {details ? <div className="confirm-dialog__body">{details}</div> : null}

        <div className="confirm-dialog__actions">
          <button
            type="button"
            className="btn btn--ghost"
            disabled={busy}
            onClick={onCancel}
          >
            Cancel
          </button>
          <button
            type="button"
            className={`btn ${danger ? "btn--danger" : "btn--primary"}`}
            disabled={busy}
            onClick={onConfirm}
          >
            {actionLabel}
          </button>
        </div>
      </div>
    </div>
  );
}

export function ModePlanPreview({
  mode,
  state,
}: {
  mode: Mode;
  state: DetentState;
}) {
  const startedTargets = expandModeTargets(mode.started, state);
  const stoppedTargets = expandModeTargets(mode.stopped, state);

  const willStart: Service[] = [];
  const willStop: Service[] = [];
  const alreadyMatches: { service: Service; effect: string }[] = [];
  const unmanaged: Service[] = [];

  for (const service of state.services) {
    const isStart = startedTargets.has(service.id);
    const isStop = stoppedTargets.has(service.id);

    if (isStart && service.health === "stopped") {
      willStart.push(service);
    } else if (isStop && service.health !== "stopped") {
      willStop.push(service);
    } else if (isStart && service.health !== "stopped") {
      alreadyMatches.push({ service, effect: "Stays on" });
    } else if (isStop && service.health === "stopped") {
      alreadyMatches.push({ service, effect: "Stays off" });
    } else {
      unmanaged.push(service);
    }
  }

  const commandText =
    mode.command.length > 0
      ? mode.command.join(" ")
      : "Declared per-service start/stop actions";

  return (
    <div className="mode-preview">
      <div className="mode-preview__grid">
        <section className="mode-preview__group">
          <h3 className="mode-preview__heading mode-preview__heading--ok">
            <ArrowUp size={13} weight="bold" aria-hidden="true" />
            Will start ({willStart.length})
          </h3>
          {willStart.length > 0 ? (
            <ul>
              {willStart.map((service) => (
                <li key={service.id}>
                  <HealthBadge health={service.health} compact />
                  <span className="mode-preview__name">{service.name}</span>
                  <span className="mode-preview__tag mode-preview__tag--ok">
                    Start
                  </span>
                </li>
              ))}
            </ul>
          ) : (
            <p className="mode-preview__empty">No services will start.</p>
          )}
        </section>

        <section className="mode-preview__group">
          <h3 className="mode-preview__heading mode-preview__heading--err">
            <ArrowDown size={13} weight="bold" aria-hidden="true" />
            Will stop ({willStop.length})
          </h3>
          {willStop.length > 0 ? (
            <ul>
              {willStop.map((service) => (
                <li key={service.id}>
                  <HealthBadge health={service.health} compact />
                  <span className="mode-preview__name">{service.name}</span>
                  <span className="mode-preview__tag mode-preview__tag--err">
                    Stop
                  </span>
                </li>
              ))}
            </ul>
          ) : (
            <p className="mode-preview__empty">No services will stop.</p>
          )}
        </section>

        <section className="mode-preview__group">
          <h3 className="mode-preview__heading">
            <Check size={13} weight="bold" aria-hidden="true" />
            Already matches ({alreadyMatches.length})
          </h3>
          {alreadyMatches.length > 0 ? (
            <ul>
              {alreadyMatches.map(({ service, effect }) => (
                <li key={service.id}>
                  <HealthBadge health={service.health} compact />
                  <span className="mode-preview__name">{service.name}</span>
                  <span className="mode-preview__tag">{effect}</span>
                </li>
              ))}
            </ul>
          ) : (
            <p className="mode-preview__empty">No targets already match.</p>
          )}
        </section>

        <section className="mode-preview__group">
          <h3 className="mode-preview__heading">
            <Minus size={13} weight="bold" aria-hidden="true" />
            Left unmanaged ({unmanaged.length})
          </h3>
          {unmanaged.length > 0 ? (
            <ul>
              {unmanaged.map((service) => (
                <li key={service.id}>
                  <HealthBadge health={service.health} compact />
                  <span className="mode-preview__name">{service.name}</span>
                  <span className="mode-preview__tag">Unchanged</span>
                </li>
              ))}
            </ul>
          ) : (
            <p className="mode-preview__empty">
              This mode manages every observed service.
            </p>
          )}
        </section>
      </div>

      <div className="command-box">
        <div className="command-box__label">
          <Terminal size={14} weight="regular" aria-hidden="true" />
          <span>Committed command</span>
        </div>
        <pre className="command-box__code">
          <code>{commandText}</code>
        </pre>
      </div>
    </div>
  );
}

export function ServiceActionPreview({
  service,
  action,
}: {
  service: Service;
  action: ServiceAction;
}) {
  return (
    <div className="action-preview">
      <div className="action-preview__meta">
        <span>Service</span>
        <strong className="mono">{service.name}</strong>
        <span>Action</span>
        <strong className="mono">{titleCase(action.id)}</strong>
        <span>Runtime</span>
        <strong className="mono">{service.runtime}</strong>
      </div>
      <div className="command-box">
        <div className="command-box__label">
          <Terminal size={14} weight="regular" aria-hidden="true" />
          <span>Committed command</span>
        </div>
        <pre className="command-box__code">
          <code>
            {action.command.length > 0
              ? action.command.join(" ")
              : `detent action ${action.id}`}
          </code>
        </pre>
      </div>
    </div>
  );
}
