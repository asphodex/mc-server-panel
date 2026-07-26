import React from "react";

export function fmtBytes(n: number): string {
  if (!n) return "0 B";
  const u = ["B", "KB", "MB", "GB", "TB"];
  const i = Math.floor(Math.log(n) / Math.log(1024));
  return `${(n / Math.pow(1024, i)).toFixed(i ? 1 : 0)} ${u[i]}`;
}

export function fmtUptime(sec: number): string {
  if (sec <= 0) return "—";
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = Math.floor(sec % 60);
  if (h) return `${h}h ${m}m`;
  if (m) return `${m}m ${s}s`;
  return `${s}s`;
}

export function fmtTime(iso: string): string {
  const d = new Date(iso);
  return d.toLocaleString();
}

const LOADER_ICONS: Record<string, string> = {
  vanilla: "🟫",
  paper: "📄",
  purpur: "🟪",
  fabric: "🧵",
  forge: "🔨",
  neoforge: "🦊",
};
export function loaderIcon(l: string): string {
  return LOADER_ICONS[l] || "🧩";
}

export function StatusBadge({ status }: { status: string }) {
  const label = status.charAt(0).toUpperCase() + status.slice(1);
  return (
    <span className={`status status-${status}`}>
      <span className="dot" />
      {label}
    </span>
  );
}

export function Spinner() {
  return <span className="spin" />;
}

export function Modal({
  title,
  onClose,
  children,
  wide,
}: {
  title: string;
  onClose: () => void;
  children: React.ReactNode;
  wide?: boolean;
}) {
  return (
    <div className="modal-overlay" onMouseDown={onClose}>
      <div
        className={`glass modal ${wide ? "modal-wide" : ""}`}
        onMouseDown={(e) => e.stopPropagation()}
      >
        <div className="modal-head">
          <div className="modal-title">{title}</div>
          <button className="x-btn" onClick={onClose}>
            ✕
          </button>
        </div>
        {children}
      </div>
    </div>
  );
}

export function Empty({ icon, text }: { icon: string; text: string }) {
  return (
    <div className="empty">
      <div className="empty-ico">{icon}</div>
      <div>{text}</div>
    </div>
  );
}
