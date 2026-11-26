import {
  ArrowRight,
  ArrowsClockwise,
  ArrowSquareOut,
  Check,
  Copy,
  Globe,
  LockSimple,
  MagnifyingGlass,
  Warning,
} from "@phosphor-icons/react";
import { useEffect, useMemo, useState } from "react";
import type { ServeStatus } from "../types";
import {
  copyToClipboard,
  formatRelativeAge,
  isHttpUrl,
} from "../utils/format";

type NetworkViewProps = {
  status: ServeStatus;
  refreshing: boolean;
  checkedAt: string;
  query: string;
  onRefresh: () => void;
  onToast: (message: string) => void;
  otherHits: { control: number; discovered: number };
  onJumpTab: (tab: "control" | "discovered") => void;
};

export function NetworkView({
  status,
  refreshing,
  checkedAt,
  query,
  onRefresh,
  onToast,
  otherHits,
  onJumpTab,
}: NetworkViewProps) {
  const [copiedUrl, setCopiedUrl] = useState<string | null>(null);
  const [nowTick, setNowTick] = useState(() => Date.now());

  useEffect(() => {
    const timer = window.setInterval(() => setNowTick(Date.now()), 15_000);
    return () => window.clearInterval(timer);
  }, []);

  const normalizedQuery = query.trim().toLowerCase();

  const filteredRoutes = useMemo(() => {
    if (!normalizedQuery) return status.routes;
    return status.routes.filter((route) =>
      `${route.protocol} ${route.url} ${route.target} ${route.exposure}`
        .toLowerCase()
        .includes(normalizedQuery),
    );
  }, [normalizedQuery, status.routes]);

  const publicCount = useMemo(
    () =>
      status.routes.filter((route) =>
        route.exposure.toLowerCase().includes("public"),
      ).length,
    [status.routes],
  );

  const checkedAge = checkedAt ? formatRelativeAge(checkedAt, nowTick) : "";

  async function handleCopyUrl(url: string) {
    const ok = await copyToClipboard(url);
    if (ok) {
      setCopiedUrl(url);
      onToast("Copied route URL");
      window.setTimeout(() => {
        setCopiedUrl((current) => (current === url ? null : current));
      }, 1800);
    }
  }

  return (
    <div className="network-page">
      {normalizedQuery && (otherHits.control > 0 || otherHits.discovered > 0) ? (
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
        </div>
      ) : null}

      <div className="page-header">
        <div>
          <h1 className="page-title">Tailscale Serve</h1>
          <p className="page-subtitle">
            Live HTTPS, HTTP, TCP, and TLS listeners published by Tailscale on
            this host. Read-only observation.
          </p>
        </div>

        <div className="page-header__actions">
          {checkedAge ? (
            <span className="scan-age mono">Checked {checkedAge}</span>
          ) : null}
          <button
            type="button"
            className="btn btn--secondary"
            disabled={refreshing}
            onClick={onRefresh}
          >
            <ArrowsClockwise
              size={15}
              weight="regular"
              className={refreshing ? "spin" : ""}
              aria-hidden="true"
            />
            <span>{refreshing ? "Refreshing…" : "Refresh"}</span>
          </button>
        </div>
      </div>

      {publicCount > 0 ? (
        <div className="notice-banner notice-banner--warn" role="status">
          <Warning size={18} weight="fill" aria-hidden="true" />
          <div className="notice-banner__content">
            <strong>
              {publicCount}{" "}
              {publicCount === 1
                ? "route exposed via Public Funnel"
                : "routes exposed via Public Funnel"}
            </strong>
            <span>
              Public funnel listeners are reachable from the open internet, not
              restricted to your tailnet.
            </span>
          </div>
        </div>
      ) : null}

      {status.state === "loading" ? (
        <div className="skeleton-stack" aria-busy="true" aria-label="Loading Tailscale Serve routes">
          <div className="skeleton-row" />
          <div className="skeleton-row" />
          <div className="skeleton-row" />
        </div>
      ) : status.state === "unavailable" ? (
        <div className="unavailable-panel">
          <Globe size={28} weight="regular" aria-hidden="true" />
          <div>
            <h2>Tailscale Serve unavailable</h2>
            <p>
              {status.detail ||
                "Could not read Tailscale Serve status from this host."}
            </p>
          </div>
          <button
            type="button"
            className="btn btn--secondary"
            onClick={onRefresh}
          >
            <ArrowsClockwise size={15} weight="regular" aria-hidden="true" />
            <span>Retry</span>
          </button>
        </div>
      ) : status.state === "empty" || status.routes.length === 0 ? (
        <div className="empty-panel">
          <Globe size={24} weight="regular" aria-hidden="true" />
          <p>No active Tailscale Serve routes on this host.</p>
        </div>
      ) : filteredRoutes.length === 0 ? (
        <div className="empty-panel">
          <MagnifyingGlass size={24} weight="regular" aria-hidden="true" />
          <p>No Tailscale Serve routes match “{query}”.</p>
        </div>
      ) : (
        <div className="route-table" role="list">
          <div className="route-table__head mono" aria-hidden="true">
            <span>Protocol</span>
            <span>Endpoint & local target</span>
            <span>Exposure</span>
            <span />
          </div>

          {filteredRoutes.map((route) => {
            const isPublic = route.exposure.toLowerCase().includes("public");
            const key = `${route.protocol}:${route.url}:${route.target}`;
            return (
              <div
                key={key}
                role="listitem"
                className={`route-row ${isPublic ? "route-row--public" : ""}`}
              >
                <span className="tag mono">{route.protocol}</span>

                <div className="route-row__address">
                  <div className="route-row__url mono">
                    {isHttpUrl(route.url) ? (
                      <a
                        className="inline-link"
                        href={route.url}
                        target="_blank"
                        rel="noreferrer"
                      >
                        <span>{route.url}</span>
                        <ArrowSquareOut
                          size={14}
                          weight="regular"
                          aria-hidden="true"
                        />
                      </a>
                    ) : (
                      <span>{route.url}</span>
                    )}
                  </div>
                  <div className="route-row__target mono">
                    <ArrowRight size={12} weight="bold" aria-hidden="true" />
                    <span>{route.target}</span>
                  </div>
                </div>

                <span
                  className={`exposure-pill ${
                    isPublic ? "exposure-pill--public" : "exposure-pill--tailnet"
                  }`}
                >
                  {isPublic ? (
                    <Warning size={13} weight="fill" aria-hidden="true" />
                  ) : (
                    <LockSimple size={13} weight="bold" aria-hidden="true" />
                  )}
                  <span>{route.exposure}</span>
                </span>

                <button
                  type="button"
                  className="icon-button"
                  aria-label={`Copy ${route.url}`}
                  onClick={() => void handleCopyUrl(route.url)}
                >
                  {copiedUrl === route.url ? (
                    <Check size={14} weight="bold" aria-hidden="true" />
                  ) : (
                    <Copy size={14} weight="regular" aria-hidden="true" />
                  )}
                </button>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
