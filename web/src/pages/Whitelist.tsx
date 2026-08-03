import { useEffect, useState } from "react";
import { api, WhitelistEntry } from "../api";
import { useApp } from "../store";
import { Empty, Spinner, fmtTime } from "../lib";

export default function Whitelist() {
  const { pushToast } = useApp();
  const [entries, setEntries] = useState<WhitelistEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);

  async function load() {
    setLoading(true);
    try {
      setEntries(await api.whitelist());
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    load();
  }, []);

  async function add() {
    const n = name.trim();
    if (!n) return;
    setBusy(true);
    try {
      await api.addWhitelist(n);
      setName("");
      pushToast({ level: "success", title: `${n} whitelisted on all servers` });
      load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Could not add player", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  async function remove(e: WhitelistEntry) {
    if (!confirm(`Remove ${e.name} from the global whitelist? They will be removed from every server's whitelist.`)) return;
    try {
      await api.removeWhitelist(e.id);
      pushToast({ level: "success", title: `${e.name} removed` });
      load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Could not remove player", msg: ex.message });
    }
  }

  return (
    <div>
      <div className="page-head">
        <div>
          <div className="page-title">Whitelist</div>
          <div className="page-sub">
            Global whitelist — players here are synced to every server's whitelist.json
          </div>
        </div>
      </div>

      <div className="glass card" style={{ marginBottom: 18 }}>
        <div style={{ display: "flex", gap: 10 }}>
          <input
            placeholder="Player nickname"
            value={name}
            onChange={(e) => setName(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && add()}
            style={{ maxWidth: 320 }}
          />
          <button className="btn btn-primary" onClick={add} disabled={busy || !name.trim()}>
            {busy ? <Spinner /> : "+ Add player"}
          </button>
        </div>
        <div className="muted" style={{ marginTop: 10 }}>
          The file is (re)generated on every change — even for servers with the whitelist turned
          off, so enabling <span className="kbd">white-list</span> later picks it up. Running
          servers get <span className="kbd">whitelist reload</span> automatically.
        </div>
      </div>

      {loading ? (
        <div className="center-load"><Spinner /></div>
      ) : entries.length === 0 ? (
        <div className="glass card"><Empty icon="✓" text="No whitelisted players yet." /></div>
      ) : (
        <div className="glass card">
          <div className="list">
            {entries.map((e) => (
              <div className="list-row" key={e.id}>
                <div className="grow">
                  <div style={{ fontSize: 13.5, fontWeight: 600 }}>{e.name}</div>
                  <div className="muted">{e.uuid || "offline UUID (nickname not found on Mojang)"}</div>
                </div>
                <span className="muted">{fmtTime(e.createdAt)}</span>
                <button className="x-btn" title="Remove" onClick={() => remove(e)}>✕</button>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
