import { useCallback, useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, CacheStatus, StudioMod } from "../api";
import { useApp } from "../store";
import { Empty, Modal, Spinner, fmtBytes, fmtTime, loaderIcon } from "../lib";

export default function Studio() {
  const [tab, setTab] = useState<"mods" | "caches">("mods");
  return (
    <div>
      <div className="studio-tabs" style={{ marginBottom: 18 }}>
        <button className={tab === "mods" ? "active" : ""} onClick={() => setTab("mods")}>Mods</button>
        <button className={tab === "caches" ? "active" : ""} onClick={() => setTab("caches")}>
          Toolchain caches
        </button>
      </div>
      {tab === "mods" ? <ModsTab /> : <CachesTab />}
    </div>
  );
}

function ModsTab() {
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

function CachesTab() {
  const { pushToast } = useApp();
  const [status, setStatus] = useState<CacheStatus | null>(null);
  const [versions, setVersions] = useState<string[]>([]);
  const [exportVersion, setExportVersion] = useState("");
  const fileRef = useRef<HTMLInputElement>(null);

  const load = useCallback(async () => {
    setStatus(await api.studioCaches());
  }, []);

  useEffect(() => {
    load();
    api.versions("neoforge").then((v) => {
      setVersions(v);
      if (v.length) setExportVersion(v[0]);
    });
    // Export/import run in the background; refresh while one is in flight.
    const t = setInterval(load, 4000);
    return () => clearInterval(t);
  }, [load]);

  async function doExport() {
    try {
      await api.exportStudioCache("neoforge", exportVersion);
      pushToast({ level: "info", title: "Packing the cache…", msg: "This takes a minute for ~500 MB" });
      load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Export failed", msg: ex.message });
    }
  }
  async function doImport(name: string) {
    try {
      await api.importStudioCache(name);
      pushToast({ level: "info", title: `Applying ${name}…` });
      load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Import failed", msg: ex.message });
    }
  }
  async function doDelete(name: string) {
    if (!confirm(`Delete bundle ${name}? The live build cache is not affected.`)) return;
    try {
      await api.deleteStudioCache(name);
      load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Delete failed", msg: ex.message });
    }
  }
  async function doUpload(file: File) {
    try {
      pushToast({ level: "info", title: `Uploading ${file.name}…` });
      await api.uploadStudioCache(file);
      pushToast({ level: "success", title: "Bundle uploaded" });
      load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Upload failed", msg: ex.message });
    }
  }

  if (!status) return <div className="center-load"><Spinner /></div>;
  const bundles = status.bundles || [];

  return (
    <div>
      <div className="page-head">
        <div>
          <div className="page-title">Toolchain caches</div>
          <div className="page-sub">
            The first build of a Minecraft version decompiles the game — minutes of CPU and several GB of RAM.
            Export that work once, ship the bundle with the project, and every server picks it up automatically.
          </div>
        </div>
        <div className="toolbar" style={{ display: "flex", gap: 8 }}>
          <input ref={fileRef} type="file" accept=".gz,.tar.gz" style={{ display: "none" }}
            onChange={(e) => { const f = e.target.files?.[0]; if (f) doUpload(f); e.target.value = ""; }} />
          <button className="btn btn-sm" onClick={() => fileRef.current?.click()} disabled={status.busy}>
            ⬆ Upload bundle
          </button>
          <button className="btn btn-sm" onClick={load}>↻ Refresh</button>
        </div>
      </div>

      <div className="glass card" style={{ marginBottom: 18 }}>
        <div style={{ fontWeight: 650, marginBottom: 6 }}>Live build cache</div>
        <div className="muted" style={{ marginBottom: 14 }}>
          {fmtBytes(status.liveBytes)} in this panel's build cache. Bundles are stored in{" "}
          <span className="kbd">{status.dir}</span> (change with <span className="kbd">STUDIO_CACHE_DIR</span>).
        </div>
        {status.busy ? (
          <div className="status status-starting"><span className="dot" /> {status.activity}</div>
        ) : (
          <div style={{ display: "flex", gap: 8, alignItems: "center" }}>
            <select value={exportVersion} onChange={(e) => setExportVersion(e.target.value)}
              style={{ width: "auto" }}>
              {versions.map((v) => <option key={v} value={v}>neoforge · MC {v}</option>)}
            </select>
            <button className="btn btn-sm btn-primary" onClick={doExport} disabled={!exportVersion}>
              ⬇ Export current cache as bundle
            </button>
          </div>
        )}
      </div>

      <div className="glass card">
        <div style={{ fontWeight: 650, marginBottom: 10 }}>
          Bundles {bundles.length > 0 && `(${bundles.length})`}
        </div>
        {bundles.length === 0 ? (
          <Empty icon="📦" text="No bundles yet. Build a mod once, then export the cache here." />
        ) : (
          <div className="list">
            {bundles.map((b) => (
              <div className="list-row" key={b.name}>
                <div className="grow">
                  <div style={{ fontSize: 13.5 }}>
                    <b>{loaderIcon(b.platform)} {b.platform} · MC {b.mcVersion}</b>
                    {b.installed && (
                      <span className="status status-running" style={{ marginLeft: 10 }}>
                        <span className="dot" /> applied
                      </span>
                    )}
                  </div>
                  <div className="muted">{b.name} · {fmtBytes(b.sizeBytes)} · {fmtTime(b.createdAt)}</div>
                </div>
                {!b.installed && (
                  <button className="btn btn-sm btn-primary" onClick={() => doImport(b.name)} disabled={status.busy}>
                    Apply
                  </button>
                )}
                <a className="btn btn-sm" href={api.studioCacheDownloadUrl(b.name)}>⬇</a>
                <button className="btn btn-sm btn-danger" onClick={() => doDelete(b.name)}>Delete</button>
              </div>
            ))}
          </div>
        )}
      </div>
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
