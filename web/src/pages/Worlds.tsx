import { useEffect, useState } from "react";
import { api, World } from "../api";
import { useApp } from "../store";
import { Modal, Empty, Spinner, fmtBytes, fmtTime } from "../lib";

export default function Worlds() {
  const [worlds, setWorlds] = useState<World[]>([]);
  const [loading, setLoading] = useState(true);
  const [show, setShow] = useState(false);
  const { pushToast } = useApp();

  async function load() {
    setWorlds(await api.worlds());
    setLoading(false);
  }
  useEffect(() => {
    load();
  }, []);

  async function del(w: World) {
    if (!confirm(`Delete world "${w.name}" from the registry?`)) return;
    await api.deleteWorld(w.id);
    pushToast({ level: "info", title: "World removed" });
    await load();
  }

  return (
    <div>
      <div className="page-head">
        <div>
          <div className="page-title">World Registry</div>
          <div className="page-sub">Reusable worlds you can clone onto any server</div>
        </div>
        <button className="btn btn-primary" onClick={() => setShow(true)}>+ Add World</button>
      </div>

      {loading ? (
        <div className="center-load"><Spinner /></div>
      ) : worlds.length === 0 ? (
        <div className="glass card"><Empty icon="◍" text="No worlds in the registry yet." /></div>
      ) : (
        <div className="glass card">
          <div className="list">
            {worlds.map((w) => (
              <div className="list-row" key={w.id}>
                <span style={{ fontSize: 20 }}>🌍</span>
                <div className="grow">
                  <div style={{ fontWeight: 600 }}>{w.name}</div>
                  <div className="muted">
                    {w.mcVersion && `MC ${w.mcVersion} · `}{fmtBytes(w.sizeBytes)} · added {fmtTime(w.createdAt)}
                    {w.seed && ` · seed ${w.seed}`}
                    {w.notes && ` · ${w.notes}`}
                  </div>
                </div>
                <span className="loader-chip">{w.source}</span>
                <button className="btn btn-sm btn-danger" onClick={() => del(w)}>Delete</button>
              </div>
            ))}
          </div>
        </div>
      )}

      {show && <AddWorldModal onClose={() => setShow(false)} onDone={() => { setShow(false); load(); }} />}
    </div>
  );
}

function AddWorldModal({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const { pushToast } = useApp();
  const [name, setName] = useState("");
  const [mcVersion, setMcVersion] = useState("");
  const [mode, setMode] = useState<"empty" | "download" | "import">("empty");
  const [downloadUrl, setDownloadUrl] = useState("");
  const [importPath, setImportPath] = useState("");
  const [seed, setSeed] = useState("");
  const [notes, setNotes] = useState("");
  const [busy, setBusy] = useState(false);

  async function add() {
    if (!name) {
      pushToast({ level: "error", title: "Name required" });
      return;
    }
    setBusy(true);
    try {
      await api.createWorld({
        name,
        mcVersion,
        notes,
        seed: mode === "empty" ? seed : "",
        downloadUrl: mode === "download" ? downloadUrl : "",
        importPath: mode === "import" ? importPath : "",
      });
      pushToast({ level: "success", title: "World added" });
      onDone();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Failed", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal title="Add World" onClose={onClose}>
      <div className="field">
        <label>Name</label>
        <input value={name} onChange={(e) => setName(e.target.value)} autoFocus />
      </div>
      <div className="props-grid">
        <div className="field">
          <label>MC Version (optional)</label>
          <input value={mcVersion} onChange={(e) => setMcVersion(e.target.value)} placeholder="1.20.1" />
        </div>
        <div className="field">
          <label>Source</label>
          <select value={mode} onChange={(e) => setMode(e.target.value as any)}>
            <option value="empty">Empty (generated on first run)</option>
            <option value="download">Download from URL (zip)</option>
            <option value="import">Import from server path</option>
          </select>
        </div>
      </div>
      {mode === "download" && (
        <div className="field">
          <label>Download URL (zip of the world folder)</label>
          <input value={downloadUrl} onChange={(e) => setDownloadUrl(e.target.value)} placeholder="https://…/world.zip" />
        </div>
      )}
      {mode === "import" && (
        <div className="field">
          <label>Server-side path (e.g. mounted USB / media)</label>
          <input value={importPath} onChange={(e) => setImportPath(e.target.value)} placeholder="/media/usb/world" />
        </div>
      )}
      {mode === "empty" && (
        <div className="field">
          <label>Generation seed (optional)</label>
          <input value={seed} onChange={(e) => setSeed(e.target.value)} placeholder="e.g. 1785852800490497919 or any text" />
        </div>
      )}
      <div className="field">
        <label>Notes</label>
        <input value={notes} onChange={(e) => setNotes(e.target.value)} />
      </div>
      <div className="toolbar">
        <div className="spacer" />
        <button className="btn btn-ghost" onClick={onClose}>Cancel</button>
        <button className="btn btn-primary" onClick={add} disabled={busy}>
          {busy ? <Spinner /> : "Add World"}
        </button>
      </div>
    </Modal>
  );
}
