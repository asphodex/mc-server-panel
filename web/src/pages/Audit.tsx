import { useEffect, useState } from "react";
import { api, AuditEntry } from "../api";
import { useApp } from "../store";
import { Empty, Spinner, fmtTime } from "../lib";

export default function Audit() {
  const [entries, setEntries] = useState<AuditEntry[]>([]);
  const [loading, setLoading] = useState(true);

  async function load() {
    setEntries(await api.audit(200));
    setLoading(false);
  }
  useEffect(() => {
    load();
    // Live-append on new audit events.
    const t = setInterval(load, 8000);
    return () => clearInterval(t);
  }, []);

  return (
    <div>
      <div className="page-head">
        <div>
          <div className="page-title">Audit Log</div>
          <div className="page-sub">Every action is recorded for transparency</div>
        </div>
        <button className="btn btn-sm" onClick={load}>↻ Refresh</button>
      </div>

      {loading ? (
        <div className="center-load"><Spinner /></div>
      ) : entries.length === 0 ? (
        <div className="glass card"><Empty icon="≡" text="No audit entries yet." /></div>
      ) : (
        <div className="glass card">
          <div className="list">
            {entries.map((e) => (
              <div className="list-row" key={e.id}>
                <span className="audit-action">{e.action}</span>
                <div className="grow">
                  <div style={{ fontSize: 13.5 }}>
                    <b>{e.actor}</b>
                    {e.target && <span className="muted"> → {e.target}</span>}
                  </div>
                  {Object.keys(e.details || {}).length > 0 && (
                    <div className="muted">{JSON.stringify(e.details)}</div>
                  )}
                </div>
                <span className="muted">{fmtTime(e.ts)}</span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
