import React, { createContext, useContext, useCallback, useEffect, useRef, useState } from "react";
import { api, token, subscribeEvents, PanelEvent } from "./api";

// --- Toasts ---
export interface Toast {
  id: number;
  level: "success" | "error" | "info";
  title: string;
  msg?: string;
}

// --- Live server status/metrics, updated via SSE ---
type StatusMap = Record<string, string>;
type MetricMap = Record<string, any>;

/** Live state of a modpack install, pushed while its files are downloading. */
export interface PackProgress {
  serverId: string;
  modpackId: string;
  name: string;
  status: string;
  progress: number;
  total: number;
  error: string;
}
type PackMap = Record<string, PackProgress>;

interface AppState {
  user: string | null;
  ready: boolean;
  login: (u: string, p: string) => Promise<void>;
  logout: () => void;
  toasts: Toast[];
  pushToast: (t: Omit<Toast, "id">) => void;
  dismissToast: (id: number) => void;
  statuses: StatusMap;
  metrics: MetricMap;
  packs: PackMap;
}

const Ctx = createContext<AppState>(null as any);
export const useApp = () => useContext(Ctx);

let toastSeq = 1;

export function AppProvider({ children }: { children: React.ReactNode }) {
  const [user, setUser] = useState<string | null>(null);
  const [ready, setReady] = useState(false);
  const [toasts, setToasts] = useState<Toast[]>([]);
  const [statuses, setStatuses] = useState<StatusMap>({});
  const [metrics, setMetrics] = useState<MetricMap>({});
  const [packs, setPacks] = useState<PackMap>({});

  const pushToast = useCallback((t: Omit<Toast, "id">) => {
    const id = toastSeq++;
    setToasts((prev) => [...prev, { ...t, id }]);
    setTimeout(() => setToasts((prev) => prev.filter((x) => x.id !== id)), 5000);
  }, []);

  const dismissToast = useCallback((id: number) => {
    setToasts((prev) => prev.filter((x) => x.id !== id));
  }, []);

  // Restore session.
  useEffect(() => {
    (async () => {
      if (token.get()) {
        try {
          const me = await api.me();
          setUser(me.user);
        } catch {
          token.clear();
        }
      }
      setReady(true);
    })();
  }, []);

  const login = useCallback(async (u: string, p: string) => {
    const res = await api.login(u, p);
    token.set(res.token);
    setUser(res.user);
  }, []);

  const logout = useCallback(() => {
    token.clear();
    setUser(null);
  }, []);

  // Global SSE subscription while logged in.
  const handlerRef = useRef<((ev: PanelEvent) => void) | null>(null);
  handlerRef.current = (ev: PanelEvent) => {
    if (ev.type === "status") {
      setStatuses((prev) => ({ ...prev, [ev.data.serverId]: ev.data.status }));
    } else if (ev.type === "metric") {
      setMetrics((prev) => ({ ...prev, [ev.data.serverId]: ev.data.metric }));
    } else if (ev.type === "modpack") {
      setPacks((prev) => ({ ...prev, [ev.data.modpackId]: ev.data }));
    } else if (ev.type === "notification") {
      pushToast({ level: ev.data.level || "info", title: ev.data.title, msg: ev.data.msg });
    }
  };

  useEffect(() => {
    if (!user) return;
    const unsub = subscribeEvents((ev) => handlerRef.current?.(ev));
    return unsub;
  }, [user]);

  return (
    <Ctx.Provider
      value={{ user, ready, login, logout, toasts, pushToast, dismissToast, statuses, metrics, packs }}
    >
      {children}
    </Ctx.Provider>
  );
}

export function Toasts() {
  const { toasts, dismissToast } = useApp();
  const ico = { success: "✓", error: "!", info: "i" };
  return (
    <div className="toasts">
      {toasts.map((t) => (
        <div key={t.id} className={`glass toast ${t.level}`} onClick={() => dismissToast(t.id)}>
          <div className="toast-ico">{ico[t.level]}</div>
          <div>
            <div className="toast-title">{t.title}</div>
            {t.msg && <div className="toast-msg">{t.msg}</div>}
          </div>
        </div>
      ))}
    </div>
  );
}
