import { useEffect, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { api, Server, Addon, World, ModResult } from "../api";
import { subscribeConsole } from "../api";
import { useApp } from "../store";
import { StatusBadge, loaderIcon, fmtUptime, fmtBytes, Spinner, Empty, Modal } from "../lib";

const TABS = ["Console", "Properties", "Add-ons", "Core & World", "Settings"];

export default function ServerDetail() {
  const { id = "" } = useParams();
  const nav = useNavigate();
  const { statuses, metrics, pushToast } = useApp();
  const [server, setServer] = useState<Server | null>(null);
  const [tab, setTab] = useState("Console");

  async function load() {
    try {
      setServer(await api.server(id));
    } catch {
      nav("/servers");
    }
  }
  useEffect(() => {
    load();
  }, [id]);

  if (!server) return <div className="center-load"><Spinner /></div>;

  const status = statuses[id] || server.status;
  const running = ["running", "starting", "stopping"].includes(status);
  const m = metrics[id] || server.metric;

  async function lifecycle(action: "start" | "stop") {
    try {
      if (action === "start") await api.startServer(id);
      else await api.stopServer(id);
    } catch (ex: any) {
      pushToast({ level: "error", title: `Could not ${action}`, msg: ex.message });
    }
  }

  return (
    <div>
      <div className="page-head">
        <div>
          <button className="btn btn-sm btn-ghost" onClick={() => nav("/servers")} style={{ marginBottom: 10 }}>
            ← Servers
          </button>
          <div className="page-title" style={{ display: "flex", alignItems: "center", gap: 12 }}>
            {server.name}
            <StatusBadge status={status} />
          </div>
          <div className="page-sub">
            {loaderIcon(server.loader)} {server.loader} {server.loaderVersion} · MC {server.mcVersion} · port {server.port}
          </div>
        </div>
        <div className="toolbar">
          <a className="btn btn-sm" href={api.exportUrl(id)}>⤴ Export</a>
          {running ? (
            <button className="btn btn-danger" onClick={() => lifecycle("stop")}>■ Stop</button>
          ) : (
            <button className="btn btn-green" onClick={() => lifecycle("start")}>▶ Start</button>
          )}
        </div>
      </div>

      {running && m && (
        <div className="grid metric-grid" style={{ marginBottom: 22 }}>
          <MiniMetric label="Memory" value={`${m.memoryMb?.toFixed(0)} MB`} />
          <MiniMetric label="CPU" value={`${m.cpuPercent?.toFixed(0)} %`} />
          <MiniMetric label="Players" value={`${m.players}`} />
          <MiniMetric label="Uptime" value={fmtUptime(m.uptimeSec)} />
          <MiniMetric label="PID" value={`${m.pid}`} />
        </div>
      )}

      <div className="tabs">
        {TABS.map((t) => (
          <button key={t} className={`tab ${tab === t ? "active" : ""}`} onClick={() => setTab(t)}>
            {t}
          </button>
        ))}
      </div>

      {tab === "Console" && <ConsoleTab id={id} running={running} />}
      {tab === "Properties" && <PropertiesTab server={server} onSaved={load} />}
      {tab === "Add-ons" && <AddonsTab server={server} />}
      {tab === "Core & World" && <CoreWorldTab server={server} onSaved={load} running={running} />}
      {tab === "Settings" && <SettingsTab server={server} onChanged={load} />}
    </div>
  );
}

function MiniMetric({ label, value }: { label: string; value: string }) {
  return (
    <div className="glass metric-card" style={{ padding: "16px 18px" }}>
      <div className="metric-label">{label}</div>
      <div className="metric-value" style={{ fontSize: 24, marginTop: 5 }}>{value}</div>
    </div>
  );
}

// --- Console ---
function ConsoleTab({ id, running }: { id: string; running: boolean }) {
  const [lines, setLines] = useState<string[]>([]);
  const [cmd, setCmd] = useState("");
  const boxRef = useRef<HTMLDivElement>(null);
  const { pushToast } = useApp();

  useEffect(() => {
    setLines([]);
    const unsub = subscribeConsole(id, (line) => {
      setLines((prev) => [...prev.slice(-800), line]);
    });
    return unsub;
  }, [id, running]);

  useEffect(() => {
    if (boxRef.current) boxRef.current.scrollTop = boxRef.current.scrollHeight;
  }, [lines]);

  async function send() {
    if (!cmd.trim()) return;
    try {
      await api.command(id, cmd);
      setCmd("");
    } catch (ex: any) {
      pushToast({ level: "error", title: "Command failed", msg: ex.message });
    }
  }

  function cls(line: string) {
    if (/WARN/.test(line)) return "ln warn";
    if (/ERROR|Exception|severe/i.test(line)) return "ln err";
    return "ln";
  }

  return (
    <div className="glass card">
      <div className="console" ref={boxRef}>
        {lines.length === 0 ? (
          <div className="muted">{running ? "Waiting for output…" : "Server is not running. Start it to see live logs."}</div>
        ) : (
          lines.map((l, i) => <div key={i} className={cls(l)}>{l}</div>)
        )}
      </div>
      <div className="cmd-row">
        <input
          value={cmd}
          onChange={(e) => setCmd(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && send()}
          placeholder={running ? "Type a command, e.g. say hello / op steve" : "Server not running"}
          disabled={!running}
        />
        <button className="btn btn-primary" onClick={send} disabled={!running}>Send</button>
      </div>
    </div>
  );
}

// --- Properties ---
const FRIENDLY: { key: string; label: string; type?: "bool" | "select"; opts?: string[] }[] = [
  { key: "motd", label: "MOTD" },
  { key: "difficulty", label: "Difficulty", type: "select", opts: ["peaceful", "easy", "normal", "hard"] },
  { key: "gamemode", label: "Gamemode", type: "select", opts: ["survival", "creative", "adventure", "spectator"] },
  { key: "max-players", label: "Max Players" },
  { key: "view-distance", label: "View Distance" },
  { key: "simulation-distance", label: "Simulation Distance" },
  { key: "spawn-protection", label: "Spawn Protection" },
  { key: "level-seed", label: "Level Seed" },
  { key: "pvp", label: "PvP", type: "bool" },
  { key: "online-mode", label: "Online Mode", type: "bool" },
  { key: "allow-flight", label: "Allow Flight", type: "bool" },
  { key: "white-list", label: "Whitelist", type: "bool" },
  { key: "hardcore", label: "Hardcore", type: "bool" },
  { key: "enable-command-block", label: "Command Blocks", type: "bool" },
];

function PropertiesTab({ server, onSaved }: { server: Server; onSaved: () => void }) {
  const { pushToast } = useApp();
  const [props, setProps] = useState<Record<string, string>>({ ...server.properties });
  const [busy, setBusy] = useState(false);

  function set(k: string, v: string) {
    setProps((p) => ({ ...p, [k]: v }));
  }
  function get(k: string, dflt = "") {
    return props[k] ?? dflt;
  }

  async function save() {
    setBusy(true);
    try {
      await api.updateServer(server.id, { properties: props });
      pushToast({ level: "success", title: "Properties saved" });
      onSaved();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Save failed", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="glass card">
      <div className="props-grid">
        {FRIENDLY.map((f) => (
          <div className="field" key={f.key}>
            <label>{f.label}</label>
            {f.type === "bool" ? (
              <select value={get(f.key, "false")} onChange={(e) => set(f.key, e.target.value)}>
                <option value="true">Enabled</option>
                <option value="false">Disabled</option>
              </select>
            ) : f.type === "select" ? (
              <select value={get(f.key, f.opts![0])} onChange={(e) => set(f.key, e.target.value)}>
                {f.opts!.map((o) => (
                  <option key={o}>{o}</option>
                ))}
              </select>
            ) : (
              <input value={get(f.key)} onChange={(e) => set(f.key, e.target.value)} />
            )}
          </div>
        ))}
      </div>
      <div className="toolbar" style={{ marginTop: 8 }}>
        <span className="muted">Changes are written to server.properties on save. Stop the server to apply.</span>
        <div className="spacer" />
        <button className="btn btn-primary" onClick={save} disabled={busy}>
          {busy ? <Spinner /> : "Save Properties"}
        </button>
      </div>
    </div>
  );
}

// --- Add-ons ---
function AddonsTab({ server }: { server: Server }) {
  const { pushToast } = useApp();
  const [addons, setAddons] = useState<Addon[]>([]);
  const [browse, setBrowse] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);
  const isMod = server.loader === "fabric" || server.loader === "forge";
  const isVanilla = server.loader === "vanilla";
  const kind = isMod ? "mod" : isVanilla ? "datapack" : "plugin";

  async function load() {
    setAddons(await api.addons(server.id));
  }
  useEffect(() => {
    load();
  }, [server.id]);

  async function upload(e: React.ChangeEvent<HTMLInputElement>) {
    const f = e.target.files?.[0];
    if (!f) return;
    try {
      await api.uploadAddon(server.id, f, kind);
      pushToast({ level: "success", title: `Added ${f.name}` });
      await load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Upload failed", msg: ex.message });
    }
    e.target.value = "";
  }

  async function remove(a: Addon) {
    if (!confirm(`Remove ${a.name}?`)) return;
    await api.deleteAddon(server.id, a.id);
    await load();
  }

  return (
    <div className="glass card">
      <div className="toolbar" style={{ marginBottom: 16 }}>
        <div>
          <div style={{ fontWeight: 600 }}>{isMod ? "Mods" : isVanilla ? "Data packs" : "Plugins"}</div>
          <div className="muted">
            {isMod ? "Fabric/Forge mods" : isVanilla ? "Vanilla data packs" : "Bukkit/Paper plugins"} are packed into exports.
          </div>
        </div>
        <div className="spacer" />
        <input type="file" accept=".jar,.zip" ref={fileRef} onChange={upload} hidden />
        <button className="btn" onClick={() => fileRef.current?.click()}>⤓ Upload</button>
        <button className="btn btn-primary" onClick={() => setBrowse(true)}>🔍 Browse {kind}s</button>
      </div>
      {addons.length === 0 ? (
        <Empty icon="🧩" text={`No ${kind}s installed yet.`} />
      ) : (
        <div className="list">
          {addons.map((a) => (
            <div className="list-row" key={a.id}>
              <span style={{ fontSize: 18 }}>🧩</span>
              <div className="grow">
                <div style={{ fontWeight: 600 }}>{a.name}</div>
                <div className="muted">{a.filename} · {fmtBytes(a.sizeBytes)}{a.sourceUrl && " · from URL"}</div>
              </div>
              <span className="loader-chip">{a.kind}</span>
              <button className="btn btn-sm btn-danger" onClick={() => remove(a)}>Remove</button>
            </div>
          ))}
        </div>
      )}
      {browse && (
        <BrowseModsModal
          server={server}
          kind={kind}
          onClose={() => setBrowse(false)}
          onInstalled={load}
        />
      )}
    </div>
  );
}

function BrowseModsModal({
  server,
  kind,
  onClose,
  onInstalled,
}: {
  server: Server;
  kind: string;
  onClose: () => void;
  onInstalled: () => void;
}) {
  const { pushToast } = useApp();
  const [sources, setSources] = useState<string[]>(["modrinth"]);
  const [source, setSource] = useState("modrinth");
  const [q, setQ] = useState("");
  const [results, setResults] = useState<ModResult[]>([]);
  const [loading, setLoading] = useState(false);
  const [installing, setInstalling] = useState<string | null>(null);

  useEffect(() => {
    api.modSources().then((s) => {
      setSources(s);
      setSource(s[0] || "modrinth");
    });
  }, []);

  async function search() {
    setLoading(true);
    try {
      const res = await api.searchMods(server.id, source, q);
      setResults(res.results);
    } catch (ex: any) {
      pushToast({ level: "error", title: "Search failed", msg: ex.message });
      setResults([]);
    } finally {
      setLoading(false);
    }
  }
  // Initial + on source change: show popular results.
  useEffect(() => {
    search();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [source]);

  async function install(m: ModResult) {
    setInstalling(m.projectId);
    try {
      await api.installMod(server.id, { source: m.source, projectId: m.projectId, name: m.name });
      pushToast({ level: "success", title: `Installed ${m.name}` });
      onInstalled();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Install failed", msg: ex.message });
    } finally {
      setInstalling(null);
    }
  }

  return (
    <Modal
      title={`Browse ${kind}s · ${server.loader} ${server.mcVersion}`}
      onClose={onClose}
      wide
    >
      <div className="toolbar" style={{ marginBottom: 14 }}>
        {sources.length > 1 && (
          <div className="tabs" style={{ marginBottom: 0 }}>
            {sources.map((s) => (
              <button key={s} className={`tab ${source === s ? "active" : ""}`} onClick={() => setSource(s)}>
                {s === "modrinth" ? "Modrinth" : "CurseForge"}
              </button>
            ))}
          </div>
        )}
        <input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && search()}
          placeholder={`Search ${kind}s compatible with ${server.mcVersion}…`}
          autoFocus
        />
        <button className="btn btn-primary" onClick={search} disabled={loading}>
          {loading ? <Spinner /> : "Search"}
        </button>
      </div>
      <div className="muted" style={{ marginBottom: 10 }}>
        Results are filtered to <b>{server.loader}</b> + <b>{server.mcVersion}</b>. One click downloads & installs.
      </div>
      <div style={{ maxHeight: "52vh", overflowY: "auto" }}>
        {loading ? (
          <div className="center-load" style={{ height: 160 }}><Spinner /></div>
        ) : results.length === 0 ? (
          <Empty icon="🔍" text="No results — try another search term." />
        ) : (
          <div className="list">
            {results.map((m) => (
              <div className="list-row" key={m.source + m.projectId}>
                {m.iconUrl ? (
                  <img src={m.iconUrl} width={38} height={38} style={{ borderRadius: 9, objectFit: "cover" }} />
                ) : (
                  <span style={{ fontSize: 22 }}>🧩</span>
                )}
                <div className="grow" style={{ minWidth: 0 }}>
                  <div style={{ fontWeight: 600 }}>
                    {m.name} <span className="muted" style={{ fontWeight: 400 }}>by {m.author}</span>
                  </div>
                  <div className="muted" style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                    {m.description}
                  </div>
                  <div className="muted">⬇ {m.downloads.toLocaleString()}</div>
                </div>
                <button
                  className="btn btn-sm btn-primary"
                  onClick={() => install(m)}
                  disabled={installing === m.projectId}
                >
                  {installing === m.projectId ? <Spinner /> : "Install"}
                </button>
              </div>
            ))}
          </div>
        )}
      </div>
    </Modal>
  );
}

// --- Core & World ---
function CoreWorldTab({ server, onSaved, running }: { server: Server; onSaved: () => void; running: boolean }) {
  const { pushToast } = useApp();
  const [versions, setVersions] = useState<string[]>([]);
  const [loader, setLoader] = useState(server.loader);
  const [mcVersion, setMcVersion] = useState(server.mcVersion);
  const [loaders, setLoaders] = useState<string[]>([]);
  const [worlds, setWorlds] = useState<World[]>([]);
  const [worldId, setWorldId] = useState(server.worldId || "");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api.loaders().then(setLoaders);
    api.worlds().then(setWorlds);
  }, []);
  useEffect(() => {
    api.versions(loader).then(setVersions).catch(() => setVersions([]));
  }, [loader]);

  async function reinstall() {
    setBusy(true);
    pushToast({ level: "info", title: "Installing core…" });
    try {
      await api.installCore(server.id, { loader, mcVersion });
      pushToast({ level: "success", title: "Core updated" });
      onSaved();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Install failed", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  async function applyWorld() {
    setBusy(true);
    try {
      await api.updateServer(server.id, { worldId: worldId || null });
      pushToast({ level: "success", title: "World assigned (cloned into server)" });
      onSaved();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Failed", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="grid" style={{ gridTemplateColumns: "1fr 1fr" }}>
      <div className="glass card">
        <div style={{ fontWeight: 650, marginBottom: 4 }}>Core</div>
        <div className="muted" style={{ marginBottom: 16 }}>Switch loader or upgrade the Minecraft version. The new jar is fetched from the provider.</div>
        <div className="field">
          <label>Loader</label>
          <select value={loader} onChange={(e) => setLoader(e.target.value)} disabled={running}>
            {loaders.map((l) => <option key={l}>{l}</option>)}
          </select>
        </div>
        <div className="field">
          <label>Minecraft version</label>
          <select value={mcVersion} onChange={(e) => setMcVersion(e.target.value)} disabled={running}>
            {versions.map((v) => <option key={v}>{v}</option>)}
          </select>
        </div>
        <button className="btn btn-primary" onClick={reinstall} disabled={busy || running}>
          {busy ? <Spinner /> : "Install / Update Core"}
        </button>
        {running && <div className="muted" style={{ marginTop: 10 }}>Stop the server to change its core.</div>}
      </div>

      <div className="glass card">
        <div style={{ fontWeight: 650, marginBottom: 4 }}>World</div>
        <div className="muted" style={{ marginBottom: 16 }}>Assign a world from the registry. It is cloned into this server's level directory.</div>
        <div className="field">
          <label>Registry world</label>
          <select value={worldId} onChange={(e) => setWorldId(e.target.value)} disabled={running}>
            <option value="">— None / keep current —</option>
            {worlds.map((w) => (
              <option key={w.id} value={w.id}>{w.name} {w.mcVersion && `(${w.mcVersion})`}</option>
            ))}
          </select>
        </div>
        <button className="btn btn-primary" onClick={applyWorld} disabled={busy || running}>
          {busy ? <Spinner /> : "Assign World"}
        </button>
        {running && <div className="muted" style={{ marginTop: 10 }}>Stop the server to change its world.</div>}
      </div>
    </div>
  );
}

// --- Settings / danger ---
function SettingsTab({ server, onChanged }: { server: Server; onChanged: () => void }) {
  const { pushToast } = useApp();
  const nav = useNavigate();
  const [name, setName] = useState(server.name);
  const [port, setPort] = useState(server.port);
  const [memoryMb, setMemoryMb] = useState(server.memoryMb);
  const [jvmArgs, setJvmArgs] = useState(server.jvmArgs);
  const [busy, setBusy] = useState(false);

  async function save() {
    setBusy(true);
    try {
      const res = await api.updateServer(server.id, { name, port, memoryMb, jvmArgs });
      if (res.warning) pushToast({ level: "info", title: "Port note", msg: res.warning });
      pushToast({ level: "success", title: "Saved" });
      onChanged();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Save failed", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  async function del() {
    if (!confirm(`Delete server "${server.name}" and all its files? This cannot be undone.`)) return;
    await api.deleteServer(server.id);
    pushToast({ level: "info", title: "Server deleted" });
    nav("/servers");
  }

  return (
    <div className="grid" style={{ gridTemplateColumns: "1fr 1fr" }}>
      <div className="glass card">
        <div style={{ fontWeight: 650, marginBottom: 16 }}>General</div>
        <div className="field">
          <label>Name</label>
          <input value={name} onChange={(e) => setName(e.target.value)} />
        </div>
        <div className="props-grid">
          <div className="field">
            <label>Port</label>
            <input type="number" value={port} onChange={(e) => setPort(+e.target.value)} />
          </div>
          <div className="field">
            <label>Memory (MB)</label>
            <input type="number" step={512} value={memoryMb} onChange={(e) => setMemoryMb(+e.target.value)} />
          </div>
        </div>
        <div className="field">
          <label>Extra JVM args</label>
          <input value={jvmArgs} onChange={(e) => setJvmArgs(e.target.value)} placeholder="-XX:+UseG1GC ..." />
        </div>
        <button className="btn btn-primary" onClick={save} disabled={busy}>
          {busy ? <Spinner /> : "Save"}
        </button>
      </div>

      <div className="glass card">
        <div style={{ fontWeight: 650, marginBottom: 8 }}>Danger zone</div>
        <div className="muted" style={{ marginBottom: 16 }}>
          Deleting a server stops it and removes its working directory, world copy, plugins and config.
        </div>
        <button className="btn btn-danger" onClick={del}>Delete this server</button>
      </div>
    </div>
  );
}
