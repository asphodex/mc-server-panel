import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { api, Server, World } from "../api";
import { useApp } from "../store";
import { StatusBadge, loaderIcon, Modal, Empty, Spinner } from "../lib";

export default function Servers() {
  const [servers, setServers] = useState<Server[]>([]);
  const [loading, setLoading] = useState(true);
  const [showCreate, setShowCreate] = useState(false);
  const { statuses, pushToast } = useApp();
  const nav = useNavigate();
  const fileRef = useRef<HTMLInputElement>(null);

  async function load() {
    setServers(await api.servers());
    setLoading(false);
  }
  useEffect(() => {
    load();
  }, []);

  async function onImport(e: React.ChangeEvent<HTMLInputElement>) {
    const f = e.target.files?.[0];
    if (!f) return;
    pushToast({ level: "info", title: "Importing server…", msg: "Downloading core, unpacking addons" });
    try {
      const res = await api.importServer(f);
      if (res.warning) pushToast({ level: "info", title: "Note", msg: res.warning });
      pushToast({ level: "success", title: "Imported", msg: res.server.name });
      await load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Import failed", msg: ex.message });
    }
    e.target.value = "";
  }

  return (
    <div>
      <div className="page-head">
        <div>
          <div className="page-title">Servers</div>
          <div className="page-sub">Configure, run and manage server instances</div>
        </div>
        <div className="toolbar">
          <input type="file" accept=".mcsp,.zip" ref={fileRef} onChange={onImport} hidden />
          <button className="btn" onClick={() => fileRef.current?.click()}>
            ⤓ Import
          </button>
          <button className="btn btn-primary" onClick={() => setShowCreate(true)}>
            + New Server
          </button>
        </div>
      </div>

      {loading ? (
        <div className="center-load"><Spinner /></div>
      ) : servers.length === 0 ? (
        <div className="glass card">
          <Empty icon="▦" text="No servers yet — create your first one." />
        </div>
      ) : (
        <div className="grid server-grid">
          {servers.map((s) => (
            <div key={s.id} className="glass server-card" onClick={() => nav(`/servers/${s.id}`)}>
              <div className="server-card-top">
                <div>
                  <div className="server-name">{s.name}</div>
                  <div className="server-meta">
                    {loaderIcon(s.loader)} {s.loader} {s.loaderVersion && `(${s.loaderVersion})`}
                  </div>
                </div>
                <StatusBadge status={statuses[s.id] || s.status} />
              </div>
              <div className="stat-row">
                <span>MC <b>{s.mcVersion}</b></span>
                <span>Port <b>{s.port}</b></span>
                <span>RAM <b>{s.memoryMb} MB</b></span>
              </div>
            </div>
          ))}
        </div>
      )}

      {showCreate && (
        <CreateServerModal
          onClose={() => setShowCreate(false)}
          onCreated={(s) => {
            setShowCreate(false);
            nav(`/servers/${s.id}`);
          }}
        />
      )}
    </div>
  );
}

function CreateServerModal({ onClose, onCreated }: { onClose: () => void; onCreated: (s: Server) => void }) {
  const { pushToast } = useApp();
  const [loaders, setLoaders] = useState<string[]>([]);
  const [versions, setVersions] = useState<string[]>([]);
  const [worlds, setWorlds] = useState<World[]>([]);
  const [loadingVersions, setLoadingVersions] = useState(false);
  const [busy, setBusy] = useState(false);

  const [name, setName] = useState("");
  const [loader, setLoader] = useState("paper");
  const [mcVersion, setMcVersion] = useState("");
  const [port, setPort] = useState(25565);
  const [memoryMb, setMemoryMb] = useState(2048);
  const [worldId, setWorldId] = useState("");
  const [motd, setMotd] = useState("A Minecraft server");
  const [difficulty, setDifficulty] = useState("normal");
  const [gamemode, setGamemode] = useState("survival");

  useEffect(() => {
    api.loaders().then(setLoaders);
    api.worlds().then(setWorlds);
  }, []);

  useEffect(() => {
    if (!loader) return;
    setLoadingVersions(true);
    setVersions([]);
    api
      .versions(loader)
      .then((v) => {
        setVersions(v);
        setMcVersion(v[0] || "");
      })
      .catch((e) => pushToast({ level: "error", title: "Could not load versions", msg: e.message }))
      .finally(() => setLoadingVersions(false));
  }, [loader]);

  async function create() {
    if (!name || !mcVersion) {
      pushToast({ level: "error", title: "Name and version are required" });
      return;
    }
    setBusy(true);
    pushToast({ level: "info", title: "Creating server…", msg: "Fetching core from provider" });
    try {
      const res = await api.createServer({
        name,
        loader,
        mcVersion,
        port,
        memoryMb,
        worldId: worldId || null,
        properties: { motd, difficulty, gamemode },
      });
      if (res.warning) pushToast({ level: "info", title: "Port note", msg: res.warning });
      pushToast({ level: "success", title: "Server created", msg: name });
      onCreated(res.server);
    } catch (ex: any) {
      pushToast({ level: "error", title: "Create failed", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  return (
    <Modal title="New Server" onClose={onClose} wide>
      <div className="field">
        <label>Server name</label>
        <input value={name} onChange={(e) => setName(e.target.value)} placeholder="My survival server" autoFocus />
      </div>
      <div className="props-grid">
        <div className="field">
          <label>Loader / core</label>
          <select value={loader} onChange={(e) => setLoader(e.target.value)}>
            {loaders.map((l) => (
              <option key={l} value={l}>
                {loaderIcon(l)} {l}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label>Minecraft version {loadingVersions && "(loading…)"}</label>
          <select value={mcVersion} onChange={(e) => setMcVersion(e.target.value)} disabled={loadingVersions}>
            {versions.map((v) => (
              <option key={v} value={v}>
                {v}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label>Port</label>
          <input type="number" value={port} onChange={(e) => setPort(+e.target.value)} />
        </div>
        <div className="field">
          <label>Memory (MB)</label>
          <input type="number" step={512} value={memoryMb} onChange={(e) => setMemoryMb(+e.target.value)} />
        </div>
        <div className="field">
          <label>MOTD</label>
          <input value={motd} onChange={(e) => setMotd(e.target.value)} />
        </div>
        <div className="field">
          <label>World from registry (optional)</label>
          <select value={worldId} onChange={(e) => setWorldId(e.target.value)}>
            <option value="">— Generate new —</option>
            {worlds.map((w) => (
              <option key={w.id} value={w.id}>
                {w.name} {w.mcVersion && `(${w.mcVersion})`}
              </option>
            ))}
          </select>
        </div>
        <div className="field">
          <label>Difficulty</label>
          <select value={difficulty} onChange={(e) => setDifficulty(e.target.value)}>
            {["peaceful", "easy", "normal", "hard"].map((d) => (
              <option key={d}>{d}</option>
            ))}
          </select>
        </div>
        <div className="field">
          <label>Gamemode</label>
          <select value={gamemode} onChange={(e) => setGamemode(e.target.value)}>
            {["survival", "creative", "adventure", "spectator"].map((g) => (
              <option key={g}>{g}</option>
            ))}
          </select>
        </div>
      </div>
      <div className="toolbar" style={{ marginTop: 10 }}>
        <span className="muted">The core jar is downloaded automatically from the provider.</span>
        <div className="spacer" />
        <button className="btn btn-ghost" onClick={onClose}>
          Cancel
        </button>
        <button className="btn btn-primary" onClick={create} disabled={busy || loadingVersions}>
          {busy ? <Spinner /> : "Create Server"}
        </button>
      </div>
    </Modal>
  );
}
