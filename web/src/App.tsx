import { NavLink, Navigate, Route, Routes } from "react-router-dom";
import { useApp, Toasts } from "./store";
import Login from "./pages/Login";
import Dashboard from "./pages/Dashboard";
import Servers from "./pages/Servers";
import ServerDetail from "./pages/ServerDetail";
import Worlds from "./pages/Worlds";
import Studio from "./pages/Studio";
import StudioModPage from "./pages/StudioMod";
import Whitelist from "./pages/Whitelist";
import Audit from "./pages/Audit";
import Security from "./pages/Security";
import Settings from "./pages/Settings";

const NAV = [
  { to: "/", ico: "◳", label: "Dashboard", end: true },
  { to: "/servers", ico: "▦", label: "Servers" },
  { to: "/worlds", ico: "◍", label: "Worlds" },
  { to: "/studio", ico: "⚒", label: "Mod Studio" },
  { to: "/whitelist", ico: "✓", label: "Whitelist" },
  { to: "/audit", ico: "≡", label: "Audit Log" },
  { to: "/security", ico: "⛨", label: "Security" },
  { to: "/settings", ico: "⚙", label: "Settings" },
];

function Shell() {
  const { user, logout } = useApp();
  return (
    <div className="shell">
      <aside className="glass sidebar">
        <div className="brand">
          <div className="brand-mark">⬡</div>
          <div>
            <div className="brand-name">MC Panel</div>
            <div className="brand-sub">Server Control</div>
          </div>
        </div>
        <nav className="nav">
          {NAV.map((n) => (
            <NavLink
              key={n.to}
              to={n.to}
              end={n.end}
              className={({ isActive }) => `nav-item ${isActive ? "active" : ""}`}
            >
              <span className="nav-ico">{n.ico}</span>
              {n.label}
            </NavLink>
          ))}
        </nav>
        <div className="glass-soft" style={{ padding: 12, display: "flex", alignItems: "center", gap: 10 }}>
          <div className="brand-mark" style={{ width: 32, height: 32, fontSize: 14 }}>
            {(user || "?").charAt(0).toUpperCase()}
          </div>
          <div style={{ flex: 1, overflow: "hidden" }}>
            <div style={{ fontSize: 13, fontWeight: 600 }}>{user}</div>
            <div className="muted">administrator</div>
          </div>
          <button className="x-btn" title="Sign out" onClick={logout}>
            ⏻
          </button>
        </div>
      </aside>
      <main className="glass main">
        <Routes>
          <Route path="/" element={<Dashboard />} />
          <Route path="/servers" element={<Servers />} />
          <Route path="/servers/:id" element={<ServerDetail />} />
          <Route path="/worlds" element={<Worlds />} />
          <Route path="/studio" element={<Studio />} />
          <Route path="/studio/:id" element={<StudioModPage />} />
          <Route path="/whitelist" element={<Whitelist />} />
          <Route path="/audit" element={<Audit />} />
          <Route path="/security" element={<Security />} />
          <Route path="/settings" element={<Settings />} />
          <Route path="*" element={<Navigate to="/" />} />
        </Routes>
      </main>
    </div>
  );
}

export default function App() {
  const { user, ready } = useApp();
  return (
    <>
      <div className="aurora" />
      <Toasts />
      {!ready ? (
        <div className="center-load">
          <span className="spin" />
        </div>
      ) : user ? (
        <Shell />
      ) : (
        <Login />
      )}
    </>
  );
}
