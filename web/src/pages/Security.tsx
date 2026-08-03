import { useEffect, useState } from "react";
import { api, SecurityLogins } from "../api";
import { useApp } from "../store";
import { Empty, Spinner, fmtTime } from "../lib";

export default function Security() {
  const { pushToast } = useApp();
  const [data, setData] = useState<SecurityLogins | null>(null);
  const [loading, setLoading] = useState(true);

  async function load() {
    setLoading(true);
    try {
      setData(await api.securityLogins());
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    load();
  }, []);

  async function unban(ip: string) {
    if (!confirm(`Unban ${ip} and reset its failed-attempt counter?`)) return;
    try {
      await api.unbanIP(ip);
      pushToast({ level: "success", title: `Unbanned ${ip}` });
      load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Failed", msg: ex.message });
    }
  }

  async function clearAttempts(ip = "") {
    const label = ip ? `attempts for ${ip}` : "ALL failed attempts";
    if (!confirm(`Clear ${label}? This resets the ban counters.`)) return;
    try {
      await api.clearLoginAttempts(ip);
      pushToast({ level: "success", title: "Attempts cleared" });
      load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Failed", msg: ex.message });
    }
  }

  if (loading || !data) return <div className="center-load"><Spinner /></div>;

  return (
    <div>
      <div className="page-head">
        <div>
          <div className="page-title">Security</div>
          <div className="page-sub">
            Failed login attempts and IP bans — 3 failures from one IP ban it for a month
          </div>
        </div>
        <div className="toolbar">
          <button className="btn btn-sm" onClick={load}>↻ Refresh</button>
          <button className="btn btn-sm btn-danger" onClick={() => clearAttempts()}>
            Clear all attempts
          </button>
        </div>
      </div>

      <div className="glass card" style={{ marginBottom: 18 }}>
        <div style={{ fontWeight: 650, marginBottom: 10 }}>
          Failed attempts by IP {data.summaries.length > 0 && `(${data.summaries.length})`}
        </div>
        {data.summaries.length === 0 ? (
          <Empty icon="⛨" text="No failed login attempts recorded." />
        ) : (
          <div className="list">
            {data.summaries.map((s) => (
              <div className="list-row" key={s.ip}>
                <div className="grow">
                  <div style={{ fontSize: 13.5 }}>
                    <b>{s.ip}</b>
                    {s.bannedUntil && (
                      <span className="status status-crashed" style={{ marginLeft: 10 }}>
                        <span className="dot" /> banned until {fmtTime(s.bannedUntil)}
                      </span>
                    )}
                  </div>
                  <div className="muted">
                    {s.count} failed attempt{s.count === 1 ? "" : "s"}
                    {s.usernames.filter(Boolean).length > 0 &&
                      ` · tried: ${s.usernames.filter(Boolean).join(", ")}`}
                  </div>
                </div>
                <span className="muted">{fmtTime(s.lastTs)}</span>
                {s.bannedUntil ? (
                  <button className="btn btn-sm" onClick={() => unban(s.ip)}>Unban</button>
                ) : (
                  <button className="btn btn-sm btn-ghost" onClick={() => clearAttempts(s.ip)}>
                    Reset
                  </button>
                )}
              </div>
            ))}
          </div>
        )}
      </div>

      <div className="glass card" style={{ marginBottom: 18 }}>
        <div style={{ fontWeight: 650, marginBottom: 10 }}>
          Active bans {data.bans.length > 0 && `(${data.bans.length})`}
        </div>
        {data.bans.length === 0 ? (
          <Empty icon="⛨" text="No banned IPs." />
        ) : (
          <div className="list">
            {data.bans.map((b) => (
              <div className="list-row" key={b.ip}>
                <div className="grow">
                  <div style={{ fontSize: 13.5 }}><b>{b.ip}</b></div>
                  <div className="muted">{b.reason}</div>
                </div>
                <span className="muted">
                  {fmtTime(b.bannedAt)} → {fmtTime(b.expiresAt)}
                </span>
                <button className="btn btn-sm" onClick={() => unban(b.ip)}>Unban</button>
              </div>
            ))}
          </div>
        )}
      </div>

      <div className="glass card">
        <div style={{ fontWeight: 650, marginBottom: 10 }}>Recent failed attempts</div>
        {data.recent.length === 0 ? (
          <Empty icon="≡" text="Nothing recorded." />
        ) : (
          <div className="list">
            {data.recent.map((a) => (
              <div className="list-row" key={a.id}>
                <div className="grow">
                  <div style={{ fontSize: 13.5 }}>
                    <b>{a.ip}</b>
                    {a.username && <span className="muted"> as “{a.username}”</span>}
                  </div>
                </div>
                <span className="muted">{fmtTime(a.ts)}</span>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
