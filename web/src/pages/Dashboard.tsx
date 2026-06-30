import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, DashboardData, Server } from "../api";
import { useApp } from "../store";
import { StatusBadge, loaderIcon, fmtUptime, Empty } from "../lib";

function Metric({ label, value, unit }: { label: string; value: string | number; unit?: string }) {
  return (
    <div className="glass metric-card">
      <div className="metric-label">{label}</div>
      <div className="metric-value">
        {value}
        {unit && <span className="unit">{unit}</span>}
      </div>
    </div>
  );
}

export default function Dashboard() {
  const [data, setData] = useState<DashboardData | null>(null);
  const { statuses, metrics } = useApp();
  const nav = useNavigate();

  async function load() {
    try {
      setData(await api.dashboard());
    } catch {
      /* ignore */
    }
  }
  useEffect(() => {
    load();
    const t = setInterval(load, 10000);
    return () => clearInterval(t);
  }, []);

  if (!data) return <div className="center-load"><span className="spin" /></div>;

  const liveStatus = (s: Server) => statuses[s.id] || s.status;
  const running = data.servers.filter((s) => ["running", "starting", "stopping"].includes(liveStatus(s))).length;
  const liveMem = data.servers.reduce((acc, s) => acc + (metrics[s.id]?.memoryMb || s.metric?.memoryMb || 0), 0);
  const livePlayers = data.servers.reduce((acc, s) => acc + (metrics[s.id]?.players || 0), 0);

  return (
    <div>
      <div className="page-head">
        <div>
          <div className="page-title">Dashboard</div>
          <div className="page-sub">Live overview of your Minecraft fleet</div>
        </div>
      </div>

      <div className="grid metric-grid" style={{ marginBottom: 24 }}>
        <Metric label="Total Servers" value={data.totalServers} />
        <Metric label="Running" value={running} />
        <Metric label="Players Online" value={livePlayers} />
        <Metric label="Worlds" value={data.worlds} />
        <Metric label="Memory In Use" value={(liveMem / 1024).toFixed(1)} unit="GB" />
      </div>

      <div className="page-sub" style={{ marginBottom: 12, fontWeight: 600, color: "var(--text)" }}>
        Servers
      </div>
      {data.servers.length === 0 ? (
        <div className="glass card">
          <Empty icon="▦" text="No servers yet. Create one from the Servers page." />
        </div>
      ) : (
        <div className="grid server-grid">
          {data.servers.map((s) => {
            const st = liveStatus(s);
            const m = metrics[s.id] || s.metric;
            return (
              <div key={s.id} className="glass server-card" onClick={() => nav(`/servers/${s.id}`)}>
                <div className="server-card-top">
                  <div>
                    <div className="server-name">{s.name}</div>
                    <div className="server-meta">
                      {loaderIcon(s.loader)} {s.loader} · {s.mcVersion} · port {s.port}
                    </div>
                  </div>
                  <StatusBadge status={st} />
                </div>
                {st === "running" && m ? (
                  <div className="stat-row">
                    <span>RAM <b>{m.memoryMb?.toFixed(0)} MB</b></span>
                    <span>CPU <b>{m.cpuPercent?.toFixed(0)}%</b></span>
                    <span>Players <b>{m.players}</b></span>
                    <span>Up <b>{fmtUptime(m.uptimeSec)}</b></span>
                  </div>
                ) : (
                  <div className="muted">Idle — open to start and configure.</div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
