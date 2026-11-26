import { ArrowsClockwise, Check, WarningCircle } from "@phosphor-icons/react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ConfirmModal,
  ModePlanPreview,
  ServiceActionPreview,
} from "./components/ConfirmModal";
import { ControlView } from "./components/ControlView";
import { DiscoveredView } from "./components/DiscoveredView";
import { NetworkView } from "./components/NetworkView";
import { TopBar } from "./components/TopBar";
import {
  useDetentState,
  useDiscovered,
  useTailscaleServe,
} from "./hooks/useDetentApi";
import type {
  AdoptRequest,
  DetentState,
  Mode,
  NavTab,
  Service,
  ServiceAction,
} from "./types";
import { basename, titleCase } from "./utils/format";

type ToastState = {
  message: string;
  tone: "ok" | "err";
};

function readTabFromHash(): NavTab {
  if (typeof window === "undefined") return "control";
  const hash = window.location.hash.replace(/^#/, "").toLowerCase();
  if (hash === "discovered" || hash === "network" || hash === "control") {
    return hash;
  }
  return "control";
}

export function App() {
  const { state, setState, connected, csrfToken, error, reload } =
    useDetentState();
  const discovered = useDiscovered();
  const serve = useTailscaleServe();

  const [activeTab, setActiveTabState] = useState<NavTab>(readTabFromHash);
  const setActiveTab = useCallback((next: NavTab) => {
    setActiveTabState(next);
    if (typeof window !== "undefined") {
      const targetHash = `#${next}`;
      if (window.location.hash !== targetHash) {
        window.history.replaceState(null, "", targetHash);
      }
    }
  }, []);

  useEffect(() => {
    const onHashChange = () => setActiveTabState(readTabFromHash());
    window.addEventListener("hashchange", onHashChange);
    return () => window.removeEventListener("hashchange", onHashChange);
  }, []);
  const [selectedServiceId, setSelectedServiceId] = useState("");
  const [mobileControlInspectorOpen, setMobileControlInspectorOpen] =
    useState(false);
  const [query, setQuery] = useState("");
  const [runningAction, setRunningAction] = useState<string | null>(null);
  const [toast, setToast] = useState<ToastState | null>(null);
  const [pendingMode, setPendingMode] = useState<Mode | null>(null);
  const [pendingAction, setPendingAction] = useState<{
    service: Service;
    action: ServiceAction;
  } | null>(null);

  const searchInputRef = useRef<HTMLInputElement | null>(null);
  const toastTimerRef = useRef<number | null>(null);

  const showToast = useCallback(
    (message: string, tone: "ok" | "err" = "ok") => {
      setToast({ message, tone });
      if (toastTimerRef.current !== null) {
        window.clearTimeout(toastTimerRef.current);
      }
      toastTimerRef.current = window.setTimeout(() => {
        setToast(null);
        toastTimerRef.current = null;
      }, 3200);
    },
    [],
  );

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) {
        window.clearTimeout(toastTimerRef.current);
      }
    };
  }, []);

  useEffect(() => {
    if (!state) return;
    setSelectedServiceId((prev) =>
      prev && state.services.some((svc) => svc.id === prev)
        ? prev
        : state.services[0]?.id ?? "",
    );
  }, [state]);

  // Global keyboard shortcut: `/` focuses quick search, `Escape` clears or closes drawer
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (pendingMode || pendingAction) return;
      const target = event.target as HTMLElement | null;
      const isEditable =
        target instanceof HTMLInputElement ||
        target instanceof HTMLTextAreaElement ||
        target instanceof HTMLSelectElement ||
        target?.isContentEditable;

      if (event.key === "/" && !isEditable && !event.metaKey && !event.ctrlKey) {
        event.preventDefault();
        searchInputRef.current?.focus();
        searchInputRef.current?.select();
      } else if (event.key === "Escape") {
        if (document.activeElement === searchInputRef.current) {
          if (query) setQuery("");
          else searchInputRef.current?.blur();
        } else if (mobileControlInspectorOpen) {
          setMobileControlInspectorOpen(false);
        }
      }
    };

    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [mobileControlInspectorOpen, pendingAction, pendingMode, query]);

  const normalizedQuery = query.trim().toLowerCase();

  const searchHits = useMemo(() => {
    if (!normalizedQuery || !state) {
      return { control: 0, discovered: 0, network: 0 };
    }

    const controlMatches = new Set<string>();
    for (const stack of state.stacks) {
      if (
        `${stack.name} ${stack.description} ${stack.runtime}`
          .toLowerCase()
          .includes(normalizedQuery)
      ) {
        controlMatches.add(`stack:${stack.id}`);
      }
    }
    for (const svc of state.services) {
      if (
        `${svc.name} ${svc.description} ${svc.runtime} ${svc.detail ?? ""} ${svc.endpoint ?? ""}`
          .toLowerCase()
          .includes(normalizedQuery)
      ) {
        controlMatches.add(`svc:${svc.id}`);
      }
    }

    const discItems = discovered.data?.items ?? [];
    const discoveredCount = discItems.filter((item) =>
      [
        item.name,
        item.label,
        item.source,
        item.command ?? "",
        item.schedule ?? "",
        item.plistPath ?? "",
        item.workingDir ?? "",
        item.detail ?? "",
        item.managedBy ?? "",
        ...(item.ports ?? []),
      ]
        .join(" ")
        .toLowerCase()
        .includes(normalizedQuery),
    ).length;

    const networkCount = serve.status.routes.filter((route) =>
      `${route.protocol} ${route.url} ${route.target} ${route.exposure}`
        .toLowerCase()
        .includes(normalizedQuery),
    ).length;

    return {
      control: controlMatches.size,
      discovered: discoveredCount,
      network: networkCount,
    };
  }, [discovered.data?.items, normalizedQuery, serve.status.routes, state]);

  const degradedCount = useMemo(
    () =>
      state?.services.filter((svc) => svc.health === "degraded").length ?? 0,
    [state],
  );

  const publicFunnelCount = useMemo(
    () =>
      serve.status.routes.filter((route) =>
        route.exposure.toLowerCase().includes("public"),
      ).length,
    [serve.status.routes],
  );

  const mutate = useCallback(
    async (path: string, confirmed: boolean) => {
      const headers: Record<string, string> = { "X-Detent-CSRF": csrfToken };
      if (confirmed) headers["X-Detent-Confirmation"] = "confirmed";
      const response = await fetch(path, { method: "POST", headers });
      const body = (await response.json()) as DetentState | { error?: string };
      if (!response.ok) {
        const message =
          "error" in body && typeof body.error === "string"
            ? body.error
            : `Request failed (${response.status})`;
        throw new Error(message);
      }
      setState(body as DetentState);
    },
    [csrfToken, setState],
  );

  const executeMode = useCallback(
    async (mode: Mode) => {
      setRunningAction("mode");
      try {
        await mutate(
          `/api/v1/modes/${encodeURIComponent(mode.id)}/apply`,
          true,
        );
        setPendingMode(null);
        showToast(`${mode.name} applied`);
      } catch (reason) {
        showToast(
          reason instanceof Error ? reason.message : "Mode transition failed",
          "err",
        );
      } finally {
        setRunningAction(null);
      }
    },
    [mutate, showToast],
  );

  const executeServiceAction = useCallback(
    async (service: Service, action: ServiceAction, confirmed: boolean) => {
      setRunningAction(`${service.id}:${action.id}`);
      try {
        await mutate(
          `/api/v1/services/${encodeURIComponent(service.id)}/actions/${encodeURIComponent(action.id)}`,
          confirmed,
        );
        setPendingAction(null);
        showToast(`${service.name} ${action.id} completed`);
      } catch (reason) {
        showToast(
          reason instanceof Error ? reason.message : "Action failed",
          "err",
        );
      } finally {
        setRunningAction(null);
      }
    },
    [mutate, showToast],
  );

  const handleAdoptDiscovered = useCallback(
    async (req: AdoptRequest) => {
      const response = await fetch("/api/v1/discovered/adopt", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "X-Detent-CSRF": csrfToken,
        },
        body: JSON.stringify(req),
      });
      const body = (await response.json()) as DetentState | { error?: string };
      if (!response.ok) {
        const message =
          "error" in body && typeof body.error === "string"
            ? body.error
            : `Could not adopt service (${response.status})`;
        showToast(message, "err");
        throw new Error(message);
      }
      setState(body as DetentState);
      await discovered.refresh(true);
      showToast(`Added ${req.name || req.id} to Detent`);
    },
    [csrfToken, discovered, setState, showToast],
  );

  function handleChooseMode(mode: Mode) {
    if (!state) return;
    if (mode.id === state.activeMode) {
      showToast(`${mode.name} is already active`);
      return;
    }
    setPendingMode(mode);
  }

  function handleRunServiceAction(service: Service, action: ServiceAction) {
    if (action.confirmation) {
      setPendingAction({ service, action });
      return;
    }
    void executeServiceAction(service, action, false);
  }

  function handleJumpToManagedService(serviceId: string) {
    setSelectedServiceId(serviceId);
    setActiveTab("control");
    setMobileControlInspectorOpen(true);
  }

  if (!state) {
    return (
      <div className="boot-screen">
        <div className="boot-card">
          <img
            src="/detent-mark.svg"
            alt=""
            width={40}
            height={40}
            className="boot-card__mark"
          />
          <h1>Detent</h1>
          <p className="boot-card__status mono">
            {error || "Connecting to local Detent runtime…"}
          </p>
          {error ? (
            <button
              type="button"
              className="btn btn--secondary"
              onClick={() => void reload()}
            >
              <ArrowsClockwise size={15} weight="regular" aria-hidden="true" />
              <span>Retry connection</span>
            </button>
          ) : null}
        </div>
      </div>
    );
  }

  return (
    <div className="app-shell">
      <TopBar
        state={state}
        connected={connected}
        activeTab={activeTab}
        onTabChange={setActiveTab}
        query={query}
        onQueryChange={setQuery}
        searchInputRef={searchInputRef}
        degradedCount={degradedCount}
        discoveredCounts={{
          custom: discovered.data?.summary.custom ?? 0,
          unmanaged: discovered.data?.summary.unmanaged ?? 0,
          failing: discovered.data?.summary.failing ?? 0,
          available: discovered.status === "ready",
        }}
        serveCounts={{
          total: serve.status.routes.length,
          publicFunnel: publicFunnelCount,
        }}
        searchHits={searchHits}
      />

      <main className="main-stage">
        {activeTab === "control" ? (
          <ControlView
            state={state}
            query={query}
            selectedServiceId={selectedServiceId}
            mobileInspectorOpen={mobileControlInspectorOpen}
            onSelectService={(id, openDrawer = false) => {
              setSelectedServiceId(id);
              if (openDrawer) setMobileControlInspectorOpen(true);
            }}
            onCloseMobileInspector={() => setMobileControlInspectorOpen(false)}
            onChooseMode={handleChooseMode}
            runningAction={runningAction}
            onRunAction={handleRunServiceAction}
            otherHits={{
              discovered: searchHits.discovered,
              network: searchHits.network,
            }}
            onJumpTab={(tab) => setActiveTab(tab)}
          />
        ) : activeTab === "discovered" ? (
          <DiscoveredView
            view={discovered}
            stacks={state.stacks}
            query={query}
            onRefresh={() => void discovered.refresh(true)}
            onAdopt={handleAdoptDiscovered}
            onToast={(msg) => showToast(msg)}
            onJumpToManagedService={handleJumpToManagedService}
            otherHits={{
              control: searchHits.control,
              network: searchHits.network,
            }}
            onJumpTab={(tab) => setActiveTab(tab)}
          />
        ) : (
          <NetworkView
            status={serve.status}
            refreshing={serve.refreshing}
            checkedAt={serve.checkedAt}
            query={query}
            onRefresh={() => void serve.refresh(true)}
            onToast={(msg) => showToast(msg)}
            otherHits={{
              control: searchHits.control,
              discovered: searchHits.discovered,
            }}
            onJumpTab={(tab) => setActiveTab(tab)}
          />
        )}
      </main>

      <footer className="footer-rail">
        <div className="footer-rail__inner mono">
          <span className="footer-rail__item">
            <span
              className={`dot ${connected ? "dot--ok" : "dot--warn"}`}
              aria-hidden="true"
            />
            {connected ? "SSE stream live" : "Reconnecting"}
          </span>
          <span className="footer-rail__item" title={state.configPath}>
            Config: {basename(state.configPath)}
          </span>
          <span className="footer-rail__item">
            {state.recentOutput.length} recorded{" "}
            {state.recentOutput.length === 1 ? "action" : "actions"}
          </span>
          <span className="footer-rail__spacer" />
          <span className="footer-rail__item footer-rail__hint">
            Press <kbd>/</kbd> to search across stacks, scripts, and routes
          </span>
        </div>
      </footer>

      {toast ? (
        <div
          className={`toast toast--${toast.tone}`}
          role="status"
          aria-live="polite"
        >
          {toast.tone === "err" ? (
            <WarningCircle size={16} weight="fill" aria-hidden="true" />
          ) : (
            <Check size={16} weight="bold" aria-hidden="true" />
          )}
          <span>{toast.message}</span>
        </div>
      ) : null}

      {pendingMode ? (
        <ConfirmModal
          title={`Switch to ${pendingMode.name}?`}
          description="Review the live-state impact and committed command before applying. Detent records the result in SQLite and stops on failure."
          details={<ModePlanPreview mode={pendingMode} state={state} />}
          actionLabel={
            runningAction === "mode"
              ? "Applying mode…"
              : `Apply ${pendingMode.name}`
          }
          danger={pendingMode.confirmation || pendingMode.stopped.length > 0}
          busy={runningAction === "mode"}
          onCancel={() => setPendingMode(null)}
          onConfirm={() => void executeMode(pendingMode)}
        />
      ) : null}

      {pendingAction ? (
        <ConfirmModal
          title={`${titleCase(pendingAction.action.id)} ${pendingAction.service.name}?`}
          description={`This executes the declared ${pendingAction.action.id} command on ${state.host}. Output and exit status are recorded in SQLite.`}
          details={
            <ServiceActionPreview
              service={pendingAction.service}
              action={pendingAction.action}
            />
          }
          actionLabel={
            runningAction ===
            `${pendingAction.service.id}:${pendingAction.action.id}`
              ? `${titleCase(pendingAction.action.id)}…`
              : titleCase(pendingAction.action.id)
          }
          danger
          busy={
            runningAction ===
            `${pendingAction.service.id}:${pendingAction.action.id}`
          }
          onCancel={() => setPendingAction(null)}
          onConfirm={() =>
            void executeServiceAction(
              pendingAction.service,
              pendingAction.action,
              true,
            )
          }
        />
      ) : null}
    </div>
  );
}
