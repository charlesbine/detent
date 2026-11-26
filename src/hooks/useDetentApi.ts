import { useCallback, useEffect, useState } from "react";
import type {
  DetentState,
  DiscoveryResponse,
  DiscoveryViewState,
  ServeStatus,
} from "../types";

function normalizeDetentState(raw: DetentState): DetentState {
  return {
    ...raw,
    health: raw.health ?? { nominal: 0, total: 0 },
    modes: (raw.modes ?? []).map((mode) => ({
      ...mode,
      started: mode.started ?? [],
      stopped: mode.stopped ?? [],
      command: mode.command ?? [],
    })),
    services: (raw.services ?? []).map((service) => ({
      ...service,
      actions: (service.actions ?? []).map((action) => ({
        ...action,
        command: action.command ?? [],
      })),
      dependsOn: service.dependsOn ?? [],
    })),
    stacks: (raw.stacks ?? []).map((stack) => ({
      ...stack,
      services: stack.services ?? [],
    })),
    recentOutput: raw.recentOutput ?? [],
  };
}

function normalizeDiscovery(raw: DiscoveryResponse): DiscoveryResponse {
  return {
    state: raw.state ?? "ok",
    scannedAt: raw.scannedAt ?? "",
    summary: {
      total: raw.summary?.total ?? (raw.items ?? []).length,
      custom: raw.summary?.custom ?? 0,
      unmanaged: raw.summary?.unmanaged ?? 0,
      running: raw.summary?.running ?? 0,
      failing: raw.summary?.failing ?? 0,
      bySource: raw.summary?.bySource ?? {},
    },
    items: (raw.items ?? []).map((item) => ({
      ...item,
      ports: item.ports ?? [],
    })),
    warnings: raw.warnings ?? [],
  };
}

export function useDetentState() {
  const [state, setState] = useState<DetentState | null>(null);
  const [connected, setConnected] = useState(false);
  const [csrfToken, setCSRFToken] = useState("");
  const [error, setError] = useState("");

  const reload = useCallback(async () => {
    try {
      const [stateResponse, sessionResponse] = await Promise.all([
        fetch("/api/v1/state"),
        fetch("/api/v1/session"),
      ]);
      if (!stateResponse.ok || !sessionResponse.ok) {
        throw new Error(
          `Detent API unavailable (${stateResponse.status}/${sessionResponse.status})`,
        );
      }
      const [nextState, session] = await Promise.all([
        stateResponse.json() as Promise<DetentState>,
        sessionResponse.json() as Promise<{ csrfToken: string }>,
      ]);
      setState(normalizeDetentState(nextState));
      setCSRFToken(session.csrfToken ?? "");
      setConnected(true);
      setError("");
    } catch (reason) {
      setConnected(false);
      setError(
        reason instanceof Error ? reason.message : "Detent API unavailable",
      );
    }
  }, []);

  useEffect(() => {
    void reload();
    const events = new EventSource("/api/v1/events");
    events.addEventListener("update", () => {
      void reload();
    });
    events.onopen = () => {
      setConnected(true);
    };
    events.onerror = () => {
      setConnected(false);
    };
    return () => {
      events.close();
    };
  }, [reload]);

  const setNormalizedState = useCallback((next: DetentState) => {
    setState(normalizeDetentState(next));
  }, []);

  return {
    state,
    setState: setNormalizedState,
    connected,
    csrfToken,
    error,
    reload,
  };
}

export function useDiscovered() {
  const [view, setView] = useState<DiscoveryViewState>({
    status: "loading",
    data: null,
    refreshing: false,
  });

  const refresh = useCallback(async (manual = false) => {
    if (manual) {
      setView((prev) => ({ ...prev, refreshing: true }));
    }
    try {
      const response = await fetch("/api/v1/discovered");
      if (response.status === 404 || response.status === 501) {
        setView({
          status: "unavailable",
          data: null,
          detail:
            "Host discovery endpoint (/api/v1/discovered) is not enabled on this backend yet.",
          refreshing: false,
        });
        return;
      }
      if (!response.ok) {
        throw new Error(`Discovery request failed (${response.status})`);
      }
      const raw = (await response.json()) as DiscoveryResponse;
      const normalized = normalizeDiscovery(raw);
      if (normalized.state === "unavailable") {
        setView({
          status: "unavailable",
          data: normalized,
          detail:
            normalized.warnings?.[0] ??
            "Host discovery reported unavailable on this host.",
          refreshing: false,
        });
        return;
      }
      setView({
        status: "ready",
        data: normalized,
        detail: undefined,
        refreshing: false,
      });
    } catch (reason) {
      setView((prev) => ({
        status: prev.data ? "ready" : "unavailable",
        data: prev.data,
        detail:
          reason instanceof Error
            ? reason.message
            : "Could not scan host processes",
        refreshing: false,
      }));
    }
  }, []);

  useEffect(() => {
    void refresh(false);
    const onVisibilityChange = () => {
      if (!document.hidden) void refresh(false);
    };
    const interval = window.setInterval(() => {
      if (!document.hidden) void refresh(false);
    }, 30_000);
    document.addEventListener("visibilitychange", onVisibilityChange);
    return () => {
      window.clearInterval(interval);
      document.removeEventListener("visibilitychange", onVisibilityChange);
    };
  }, [refresh]);

  return { ...view, refresh };
}

export function useTailscaleServe() {
  const [status, setStatus] = useState<ServeStatus>({
    state: "loading",
    routes: [],
  });
  const [refreshing, setRefreshing] = useState(false);
  const [checkedAt, setCheckedAt] = useState<string>("");

  const refresh = useCallback(async (manual = false) => {
    if (manual) setRefreshing(true);
    try {
      const response = await fetch("/api/v1/tailscale-serve");
      if (!response.ok) {
        throw new Error(`Serve status unavailable (${response.status})`);
      }
      const next = (await response.json()) as ServeStatus;
      setStatus({
        state: next.state ?? "unavailable",
        detail: next.detail,
        routes: next.routes ?? [],
      });
      setCheckedAt(new Date().toISOString());
    } catch {
      setStatus({
        state: "unavailable",
        detail: "Could not read Tailscale Serve status from this host.",
        routes: [],
      });
    } finally {
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    void refresh(false);
    const onVisibilityChange = () => {
      if (!document.hidden) void refresh(false);
    };
    const interval = window.setInterval(() => {
      if (!document.hidden) void refresh(false);
    }, 30_000);
    document.addEventListener("visibilitychange", onVisibilityChange);
    return () => {
      window.clearInterval(interval);
      document.removeEventListener("visibilitychange", onVisibilityChange);
    };
  }, [refresh]);

  return { status, refreshing, checkedAt, refresh };
}
