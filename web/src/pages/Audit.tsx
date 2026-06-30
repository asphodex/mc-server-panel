import { useEffect, useRef, useState } from "react";
import { api, AuditEntry } from "../api";
import { useApp } from "../store";
import { Empty, Spinner, fmtTime } from "../lib";

const PAGE = 50;

export default function Audit() {
  const { pushToast } = useApp();
  const [entries, setEntries] = useState<AuditEntry[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const scrollRef = useRef<HTMLDivElement>(null);

  async function loadPage(offset: number) {
    const replace = offset === 0;
    replace ? setLoading(true) : setLoadingMore(true);
    try {
      const res = await api.audit(PAGE, offset);
      setTotal(res.total);
      setEntries((prev) => (replace ? res.entries : [...prev, ...res.entries]));
    } finally {
      replace ? setLoading(false) : setLoadingMore(false);
    }
  }
  useEffect(() => {
    loadPage(0);
  }, []);

  function onScroll() {
    const el = scrollRef.current;
    if (!el || loading || loadingMore || entries.length >= total) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 160) loadPage(entries.length);
  }

  async function clear(days: number) {
    const label = days > 0 ? `older than ${days} days` : "ALL entries";
    if (!confirm(`Delete ${label} from the audit log?`)) return;
    try {
      const res = await api.clearAudit(days);
      pushToast({ level: "success", title: `Removed ${res.removed} entries` });
      loadPage(0);
    } catch (ex: any) {
      pushToast({ level: "error", title: "Failed", msg: ex.message });
    }
  }

  return (
    <div>
      <div className="page-head">
        <div>
          <div className="page-title">Audit Log</div>
          <div className="page-sub">{total} recorded action{total === 1 ? "" : "s"}</div>
        </div>
        <div className="toolbar">
          <button className="btn btn-sm" onClick={() => loadPage(0)}>↻ Refresh</button>
          <button className="btn btn-sm" onClick={() => clear(30)}>Prune &gt; 30d</button>
          <button className="btn btn-sm btn-danger" onClick={() => clear(0)}>Clear all</button>
        </div>
      </div>

      {loading ? (
        <div className="center-load"><Spinner /></div>
      ) : entries.length === 0 ? (
        <div className="glass card"><Empty icon="≡" text="No audit entries." /></div>
      ) : (
        <div className="glass card">
          <div
            ref={scrollRef}
            onScroll={onScroll}
            style={{ maxHeight: "calc(100vh - 220px)", overflowY: "auto" }}
          >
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
            <div style={{ textAlign: "center", padding: "16px 0 4px" }}>
              {loadingMore ? (
                <Spinner />
              ) : entries.length < total ? (
                <button className="btn btn-sm btn-ghost" onClick={() => loadPage(entries.length)}>
                  Load more
                </button>
              ) : (
                <span className="muted">{entries.length} of {total}</span>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
