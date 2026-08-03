import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, StudioMod } from "../api";
import { useApp } from "../store";
import { Empty, Modal, Spinner, fmtTime, loaderIcon } from "../lib";

export default function Studio() {
  const nav = useNavigate();
  const { pushToast } = useApp();
  const [mods, setMods] = useState<StudioMod[] | null>(null);
  const [create, setCreate] = useState(false);

  async function load() {
    setMods(await api.studioMods());
  }
  useEffect(() => {
    load();
  }, []);

  async function remove(m: StudioMod) {
    if (!confirm(`Delete "${m.name}"? The workspace, chat and built jars will be removed.`)) return;
    try {
      await api.deleteStudioMod(m.id);
      pushToast({ level: "success", title: `Deleted ${m.name}` });
      load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Delete failed", msg: ex.message });
    }
  }

  if (!mods) return <div className="center-load"><Spinner /></div>;

  return (
    <div>
      <div className="page-head">
        <div>
          <div className="page-title">Mod Studio</div>
          <div className="page-sub">Describe a mod in chat — the agent writes, documents and builds it</div>
        </div>
        <button className="btn btn-primary" onClick={() => setCreate(true)}>+ New Mod</button>
      </div>

      {mods.length === 0 ? (
        <Empty icon="⚒" text="No mods yet. Create one and describe what it should do." />
      ) : (
        <div className="grid server-grid">
          {mods.map((m) => (
            <div key={m.id} className="glass server-card" onClick={() => nav(`/studio/${m.id}`)}>
              <div className="server-card-top">
                <div>
                  <div className="server-name">{loaderIcon(m.platform)} {m.name}</div>
                  <div className="server-meta">{m.platform} · MC {m.mcVersion}</div>
                </div>
                {m.running ? (
                  <span className="status status-starting"><span className="dot" /> Agent working</span>
                ) : m.status === "released" ? (
                  <span className="status status-running"><span className="dot" /> Built</span>
                ) : (
                  <span className="status status-stopped"><span className="dot" /> Draft</span>
                )}
              </div>
              {m.description && <div className="muted">{m.description}</div>}
              <div className="stat-row">
                <span>Updated <b>{fmtTime(m.updatedAt)}</b></span>
                {(m.links?.length ?? 0) > 0 && <span><b>{m.links!.length}</b> linked server{m.links!.length > 1 ? "s" : ""}</span>}
              </div>
              <div style={{ display: "flex", gap: 8 }} onClick={(e) => e.stopPropagation()}>
                {m.jarPath && (
                  <a className="btn btn-sm" href={api.studioDownloadUrl(m.id)}>⬇ Download jar</a>
                )}
                <button className="btn btn-sm btn-danger" onClick={() => remove(m)}>Delete</button>
              </div>
            </div>
          ))}
        </div>
      )}

      {create && <CreateModal onClose={() => setCreate(false)} onCreated={(id) => nav(`/studio/${id}`)} />}
    </div>
  );
}

function CreateModal({ onClose, onCreated }: { onClose: () => void; onCreated: (id: string) => void }) {
  const { pushToast } = useApp();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [versions, setVersions] = useState<string[]>([]);
  const [mcVersion, setMcVersion] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api.versions("neoforge").then((v) => {
      setVersions(v);
      if (v.length) setMcVersion(v[0]);
    });
  }, []);

  async function submit() {
    if (!name.trim() || !mcVersion) return;
    setBusy(true);
    try {
      const mod = await api.createStudioMod({ name, description, platform: "neoforge", mcVersion });
      pushToast({ level: "success", title: "Project created", msg: "Documentation is being indexed in the background" });
      onCreated(mod.id);
    } catch (ex: any) {
      pushToast({ level: "error", title: "Create failed", msg: ex.message });
      setBusy(false);
    }
  }

  return (
    <Modal title="New Mod" onClose={onClose}>
      <div className="field">
        <label>Name</label>
        <input value={name} onChange={(e) => setName(e.target.value)} placeholder="Emerald Tools" autoFocus />
      </div>
      <div className="field">
        <label>What should it do? (guides the agent)</label>
        <input value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Adds emerald tools and armor" />
      </div>
      <div className="field">
        <label>Platform</label>
        <select value="neoforge" disabled>
          <option value="neoforge">NeoForge (more platforms soon)</option>
        </select>
      </div>
      <div className="field">
        <label>Minecraft version</label>
        <select value={mcVersion} onChange={(e) => setMcVersion(e.target.value)}>
          {versions.map((v) => <option key={v} value={v}>{v}</option>)}
        </select>
      </div>
      <button className="btn btn-primary" onClick={submit} disabled={busy || !name.trim() || !mcVersion}>
        {busy ? <Spinner /> : "Create project"}
      </button>
    </Modal>
  );
}
