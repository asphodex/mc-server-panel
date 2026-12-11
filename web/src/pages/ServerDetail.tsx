import { useEffect, useRef, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import {
  api,
  Server,
  Addon,
  Modpack,
  PackVersion,
  World,
  ModResult,
  ModCategory,
  WhitelistEntry,
} from "../api";
import { subscribeConsole } from "../api";
import { useApp, PackProgress } from "../store";
import { StatusBadge, loaderIcon, fmtUptime, fmtBytes, Spinner, Empty, Modal } from "../lib";

const TABS = ["Console", "Properties", "Add-ons", "Resource Pack", "Whitelist", "Core & World", "Settings"];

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
      {tab === "Resource Pack" && <ResourcePackTab server={server} onSaved={load} />}
      {tab === "Whitelist" && <WhitelistTab server={server} />}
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

  // Re-subscribe when the server (re)starts or stops so we attach to the right
  // stream. The backend sends a reset marker at the start of each connection
  // carrying a full snapshot, so we clear on that — not on every status change —
  // which keeps crash logs visible after a crash instead of wiping them.
  useEffect(() => {
    const unsub = subscribeConsole(
      id,
      (line) => setLines((prev) => [...prev.slice(-800), line]),
      () => setLines([])
    );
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
// Add-ons are shown in two tiers: one card per installed modpack, holding the
// mods that pack brought, and a final card for everything installed on its own.
function AddonsTab({ server }: { server: Server }) {
  const { pushToast, packs: live } = useApp();
  const [addons, setAddons] = useState<Addon[]>([]);
  const [packs, setPacks] = useState<Modpack[]>([]);
  // browseInto holds the collection a browsed mod should join ("" = standalone,
  // null = the browser is closed).
  const [browseInto, setBrowseInto] = useState<string | null>(null);
  const [browsePacks, setBrowsePacks] = useState(false);
  const fileRef = useRef<HTMLInputElement>(null);
  const isMod = ["fabric", "forge", "neoforge"].includes(server.loader);
  const isVanilla = server.loader === "vanilla";
  const kind = isMod ? "mod" : isVanilla ? "datapack" : "plugin";

  async function load() {
    const [a, p] = await Promise.all([api.addons(server.id), api.modpacks(server.id)]);
    setAddons(a);
    setPacks(p);
  }
  useEffect(() => {
    load();
  }, [server.id]);

  // A background install reports itself over SSE. Refetch when one of this
  // server's packs reaches a new state — progress ticks keep the same status,
  // so they update the bar without a round trip.
  const liveStates = packs.map((p) => live[p.id]?.status || "-").join(",");
  useEffect(() => {
    if (liveStates.includes("ready") || liveStates.includes("failed")) load();
  }, [liveStates]);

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

  const standalone = addons.filter((a) => !a.modpackId);

  return (
    <div style={{ display: "flex", flexDirection: "column", gap: 14 }}>
      <div className="glass card">
        <div className="toolbar">
          <div>
            <div style={{ fontWeight: 600 }}>Add-ons</div>
            <div className="muted">
              {isMod ? "Loader mods" : isVanilla ? "Vanilla data packs" : "Bukkit/Paper plugins"} and modpack
              collections. Everything here is packed into exports.
            </div>
          </div>
          <div className="spacer" />
          {isMod && (
            <a className="btn" href={api.clientPackUrl(server.id)} title="Download the client-side mods as a zip">
              ⬇ Client pack
            </a>
          )}
          <input type="file" accept=".jar,.zip" ref={fileRef} onChange={upload} hidden />
          <button className="btn" onClick={() => fileRef.current?.click()}>⤓ Upload</button>
          <button className="btn" onClick={() => setBrowseInto("")}>🔍 Browse {kind}s</button>
          <button className="btn btn-primary" onClick={() => setBrowsePacks(true)}>📦 Browse modpacks</button>
        </div>
      </div>

      {packs.map((p) => (
        <ModpackCard
          key={p.id}
          server={server}
          pack={p}
          live={live[p.id]}
          addons={addons.filter((a) => a.modpackId === p.id)}
          packs={packs}
          onChanged={load}
          onAddMods={() => setBrowseInto(p.id)}
        />
      ))}

      <div className="glass card">
        <div style={{ fontWeight: 600, marginBottom: 4 }}>Individually installed</div>
        <div className="muted" style={{ marginBottom: 14 }}>
          {kind}s added on their own, outside any collection.
        </div>
        {standalone.length === 0 ? (
          <Empty icon="🧩" text={`No individual ${kind}s — browse or upload one above.`} />
        ) : (
          <div className="list">
            {standalone.map((a) => (
              <AddonRow key={a.id} server={server} addon={a} packs={packs} onChanged={load} />
            ))}
          </div>
        )}
      </div>

      {browseInto !== null && (
        <BrowseModsModal
          server={server}
          kind={kind}
          target={browseInto}
          targetName={packs.find((p) => p.id === browseInto)?.name || ""}
          onClose={() => setBrowseInto(null)}
          onInstalled={load}
        />
      )}
      {browsePacks && (
        <BrowseModpacksModal
          server={server}
          onClose={() => setBrowsePacks(false)}
          onInstalled={load}
        />
      )}
    </div>
  );
}

// ModpackCard is one collection: its identity, its install progress while the
// files are still coming down, and the mods it brought.
function ModpackCard({
  server,
  pack,
  live,
  addons,
  packs,
  onChanged,
  onAddMods,
}: {
  server: Server;
  pack: Modpack;
  live?: PackProgress;
  addons: Addon[];
  packs: Modpack[];
  onChanged: () => void;
  onAddMods: () => void;
}) {
  const { pushToast } = useApp();
  const [open, setOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const status = live?.status ?? pack.status;
  const progress = live?.progress ?? pack.progress;
  const total = live?.total ?? pack.total;
  const error = live?.error ?? pack.error;
  const installing = status === "installing";
  const enabled = addons.filter((a) => a.enabled).length;

  async function remove() {
    if (!confirm(`Remove "${pack.name}" and the ${addons.length} mods it installed?`)) return;
    setBusy(true);
    try {
      await api.deleteModpack(server.id, pack.id);
      onChanged();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Could not remove modpack", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  async function retry() {
    setBusy(true);
    try {
      await api.retryModpack(server.id, pack.id);
      pushToast({ level: "info", title: `Resuming ${pack.name}…` });
      onChanged();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Could not retry", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="glass card">
      <div className="toolbar" style={{ alignItems: "flex-start" }}>
        {pack.iconUrl ? (
          <img src={pack.iconUrl} width={42} height={42} style={{ borderRadius: 10, objectFit: "cover" }} />
        ) : (
          <span style={{ fontSize: 26 }}>📦</span>
        )}
        <div className="grow" style={{ minWidth: 0 }}>
          <div style={{ fontWeight: 650, display: "flex", alignItems: "center", gap: 10 }}>
            {pack.name}
            {pack.versionName && <span className="chip">{pack.versionName}</span>}
            {status === "failed" && <span className="chip chip-bad">install failed</span>}
          </div>
          <div className="muted" style={{ marginTop: 3 }}>
            {installing
              ? `Downloading ${progress} of ${total || "?"} files…`
              : `${addons.length} mods · ${enabled} enabled`}
            {pack.loader && ` · ${pack.loader} ${pack.mcVersion}`}
          </div>
          {installing && (
            <div className="bar" style={{ marginTop: 10 }}>
              <span style={{ width: `${total ? Math.round((progress / total) * 100) : 5}%` }} />
            </div>
          )}
          {status === "failed" && error && (
            <div className="muted" style={{ marginTop: 8, color: "var(--red)" }}>{error}</div>
          )}
          {!installing && (pack.loader !== server.loader || pack.mcVersion !== server.mcVersion) && pack.loader && (
            <div className="muted" style={{ marginTop: 8, color: "var(--amber)" }}>
              Built for {pack.loader} {pack.mcVersion}, but this server runs {server.loader} {server.mcVersion} —
              switch the core in Core &amp; World or these mods will not load.
            </div>
          )}
        </div>
        {status === "failed" && (
          <button className="btn btn-sm" onClick={retry} disabled={busy}>↻ Retry</button>
        )}
        {!installing && (
          <button className="btn btn-sm" onClick={onAddMods}>+ Add mod</button>
        )}
        <button className="btn btn-sm btn-danger" onClick={remove} disabled={busy || installing}>
          {busy ? <Spinner /> : "Remove pack"}
        </button>
        <button className="btn btn-sm btn-ghost" onClick={() => setOpen(!open)} disabled={!addons.length}>
          {open ? "▲ Hide" : `▼ ${addons.length} mods`}
        </button>
      </div>
      {open && (
        <div className="list" style={{ marginTop: 12 }}>
          {addons.map((a) => (
            <AddonRow key={a.id} server={server} addon={a} packs={packs} onChanged={onChanged} />
          ))}
        </div>
      )}
    </div>
  );
}

// AddonRow renders one add-on with the controls that make a set editable:
// switch it off without losing the download, move it between collections, or
// remove it outright.
function AddonRow({
  server,
  addon,
  packs,
  onChanged,
}: {
  server: Server;
  addon: Addon;
  packs: Modpack[];
  onChanged: () => void;
}) {
  const { pushToast } = useApp();
  const [busy, setBusy] = useState(false);
  const fromStudio = addon.sourceUrl.startsWith("studio:");

  async function patch(body: { enabled?: boolean; modpackId?: string }) {
    setBusy(true);
    try {
      await api.updateAddon(server.id, addon.id, body);
      onChanged();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Could not update add-on", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  async function remove() {
    if (!confirm(`Remove ${addon.name}?`)) return;
    setBusy(true);
    try {
      await api.deleteAddon(server.id, addon.id);
      onChanged();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Could not remove add-on", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="list-row" style={{ opacity: addon.enabled ? 1 : 0.55 }}>
      <span style={{ fontSize: 18 }}>{fromStudio ? "⚒" : "🧩"}</span>
      <div className="grow" style={{ minWidth: 0 }}>
        <div style={{ fontWeight: 600 }}>{addon.name}</div>
        <div className="muted">
          {addon.filename} · {fmtBytes(addon.sizeBytes)}
          {!addon.enabled && " · disabled"}
          {fromStudio && " · linked from Mod Studio — updated on every build"}
        </div>
      </div>
      {addon.environment && <span className="chip chip-env">{addon.environment}</span>}
      {packs.length > 0 && (
        <select
          value={addon.modpackId}
          onChange={(e) => patch({ modpackId: e.target.value })}
          disabled={busy}
          title="Move to another collection"
          style={{ width: "auto", maxWidth: 170, padding: "5px 9px", fontSize: 12.5 }}
        >
          <option value="">Individual</option>
          {packs.map((p) => (
            <option key={p.id} value={p.id}>{p.name}</option>
          ))}
        </select>
      )}
      <button
        className="btn btn-sm"
        onClick={() => patch({ enabled: !addon.enabled })}
        disabled={busy}
        title={addon.enabled ? "Switch off without deleting the file" : "Switch back on"}
      >
        {addon.enabled ? "Disable" : "Enable"}
      </button>
      <button className="btn btn-sm btn-danger" onClick={remove} disabled={busy}>Remove</button>
    </div>
  );
}

function BrowseModsModal({
  server,
  kind,
  target,
  targetName,
  onClose,
  onInstalled,
}: {
  server: Server;
  kind: string;
  /** Collection the installed mod joins; empty installs it standalone. */
  target: string;
  targetName: string;
  onClose: () => void;
  onInstalled: () => void;
}) {
  const { pushToast } = useApp();
  const [sources, setSources] = useState<string[]>(["modrinth"]);
  const [source, setSource] = useState("modrinth");
  const [q, setQ] = useState("");
  const [results, setResults] = useState<ModResult[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [installing, setInstalling] = useState<string | null>(null);
  const [categories, setCategories] = useState<ModCategory[]>([]);
  const [category, setCategory] = useState("");
  const scrollRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    api.modSources().then((s) => {
      setSources(s);
      setSource(s[0] || "modrinth");
    });
    api.modCategories(server.id).then(setCategories).catch(() => setCategories([]));
  }, [server.id]);

  // runSearch fetches one page; offset 0 replaces, otherwise appends.
  async function runSearch(offset: number) {
    const replace = offset === 0;
    replace ? setLoading(true) : setLoadingMore(true);
    try {
      const res = await api.searchMods(server.id, source, q, source === "modrinth" ? category : "", offset);
      setTotal(res.total);
      setResults((prev) => (replace ? res.results : [...prev, ...res.results]));
    } catch (ex: any) {
      if (replace) {
        pushToast({ level: "error", title: "Search failed", msg: ex.message });
        setResults([]);
        setTotal(0);
      }
    } finally {
      replace ? setLoading(false) : setLoadingMore(false);
    }
  }

  function search() {
    if (scrollRef.current) scrollRef.current.scrollTop = 0;
    runSearch(0);
  }

  // Initial + on source/category change: refresh results.
  useEffect(() => {
    search();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [source, category]);

  // Infinite scroll: load the next page when nearing the bottom.
  function onScroll() {
    const el = scrollRef.current;
    if (!el || loading || loadingMore || results.length >= total) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 140) {
      runSearch(results.length);
    }
  }

  async function install(m: ModResult) {
    setInstalling(m.projectId);
    try {
      await api.installMod(server.id, {
        source: m.source,
        projectId: m.projectId,
        name: m.name,
        environment: m.environment,
        modpackId: target,
      });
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
      title={
        targetName
          ? `Add ${kind}s to ${targetName}`
          : `Browse ${kind}s · ${server.loader} ${server.mcVersion}`
      }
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
      {source === "modrinth" && categories.length > 0 && (
        <div className="field" style={{ marginBottom: 12, maxWidth: 260 }}>
          <select value={category} onChange={(e) => setCategory(e.target.value)}>
            <option value="">All categories</option>
            {categories.map((c) => (
              <option key={c.name} value={c.name}>
                {c.name}
              </option>
            ))}
          </select>
        </div>
      )}
      <div className="muted" style={{ marginBottom: 10 }}>
        Filtered to <b>{server.loader}</b> + <b>{server.mcVersion}</b>
        {kind === "mod" && <> · client-only mods are hidden</>}. One click downloads &amp; installs
        {targetName ? <> into <b>{targetName}</b></> : <> as an individual add-on</>}.
      </div>
      <div style={{ maxHeight: "52vh", overflowY: "auto" }} ref={scrollRef} onScroll={onScroll}>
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
                  <div className="chips" style={{ marginTop: 6 }}>
                    <span className="muted">⬇ {m.downloads.toLocaleString()}</span>
                    {m.environment && <span className="chip chip-env">{m.environment}</span>}
                    {(m.categories || []).slice(0, 3).map((c) => (
                      <span key={c} className="chip">{c}</span>
                    ))}
                  </div>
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
            <div style={{ textAlign: "center", padding: "16px 0 4px" }}>
              {loadingMore ? (
                <Spinner />
              ) : results.length < total ? (
                <button className="btn btn-sm btn-ghost" onClick={() => runSearch(results.length)}>
                  Load more
                </button>
              ) : (
                <span className="muted">
                  {results.length} of {total} result{total === 1 ? "" : "s"}
                </span>
              )}
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
}

// BrowseModpacksModal searches Modrinth modpacks and installs one as a new
// collection. Picking a pack loads its version list so an older release can be
// pinned instead of always taking the newest.
function BrowseModpacksModal({
  server,
  onClose,
  onInstalled,
}: {
  server: Server;
  onClose: () => void;
  onInstalled: () => void;
}) {
  const { pushToast } = useApp();
  const [q, setQ] = useState("");
  const [anyVersion, setAnyVersion] = useState(false);
  const [results, setResults] = useState<ModResult[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [picked, setPicked] = useState<ModResult | null>(null);
  const [versions, setVersions] = useState<PackVersion[] | null>(null);
  const [versionId, setVersionId] = useState("");
  const [alignCore, setAlignCore] = useState(true);
  const [installing, setInstalling] = useState(false);
  const scrollRef = useRef<HTMLDivElement>(null);

  // "any" widens the search past the server's own loader and version — a pack
  // can bring its own core with it.
  const scope = anyVersion ? "any" : "";

  async function run(offset: number) {
    const replace = offset === 0;
    replace ? setLoading(true) : setLoadingMore(true);
    try {
      const res = await api.searchModpacks(server.id, q, offset, scope, scope);
      setTotal(res.total);
      setResults((prev) => (replace ? res.results : [...prev, ...res.results]));
    } catch (ex: any) {
      if (replace) {
        pushToast({ level: "error", title: "Search failed", msg: ex.message });
        setResults([]);
        setTotal(0);
      }
    } finally {
      replace ? setLoading(false) : setLoadingMore(false);
    }
  }
  function search() {
    if (scrollRef.current) scrollRef.current.scrollTop = 0;
    run(0);
  }
  useEffect(() => {
    search();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [anyVersion]);

  function onScroll() {
    const el = scrollRef.current;
    if (!el || loading || loadingMore || results.length >= total) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 140) run(results.length);
  }

  // Load the version list for the picked pack and preselect the newest one that
  // already fits this server, falling back to the newest overall.
  async function pick(m: ModResult) {
    setPicked(m);
    setVersions(null);
    setVersionId("");
    try {
      const vers = await api.modpackVersions(server.id, m.projectId);
      setVersions(vers);
      const fits = vers.find(
        (v) => v.gameVersions.includes(server.mcVersion) && v.loaders.includes(server.loader)
      );
      const chosen = fits || vers[0];
      setVersionId(chosen?.id || "");
      setAlignCore(!fits);
    } catch (ex: any) {
      pushToast({ level: "error", title: "Could not load versions", msg: ex.message });
      setVersions([]);
    }
  }

  const version = versions?.find((v) => v.id === versionId);
  const fits =
    !!version && version.gameVersions.includes(server.mcVersion) && version.loaders.includes(server.loader);

  async function install() {
    if (!picked) return;
    setInstalling(true);
    try {
      await api.installModpack(server.id, {
        projectId: picked.projectId,
        versionId,
        name: picked.name,
        summary: picked.description,
        iconUrl: picked.iconUrl,
        alignCore,
      });
      pushToast({
        level: "info",
        title: `Installing ${picked.name}…`,
        msg: "Downloading its mods in the background.",
      });
      onInstalled();
      onClose();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Install failed", msg: ex.message });
    } finally {
      setInstalling(false);
    }
  }

  return (
    <Modal title="Browse modpacks · Modrinth" onClose={onClose} wide>
      <div className="toolbar" style={{ marginBottom: 12 }}>
        <input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && search()}
          placeholder="Search modpacks…"
          autoFocus
        />
        <button className="btn btn-primary" onClick={search} disabled={loading}>
          {loading ? <Spinner /> : "Search"}
        </button>
      </div>
      <div className="muted" style={{ marginBottom: 12 }}>
        <label>
          <input
            type="checkbox"
            checked={anyVersion}
            onChange={(e) => setAnyVersion(e.target.checked)}
            style={{ width: "auto", marginRight: 8, verticalAlign: "middle" }}
          />
          Show packs for every loader and version (the server core can be switched to match)
        </label>
      </div>

      <div style={{ maxHeight: picked ? "34vh" : "52vh", overflowY: "auto" }} ref={scrollRef} onScroll={onScroll}>
        {loading ? (
          <div className="center-load" style={{ height: 160 }}><Spinner /></div>
        ) : results.length === 0 ? (
          <Empty icon="📦" text="No modpacks found — try another search term." />
        ) : (
          <div className="list">
            {results.map((m) => (
              <div
                className="list-row"
                key={m.projectId}
                style={{
                  cursor: "pointer",
                  background: picked?.projectId === m.projectId ? "var(--accent-dim)" : undefined,
                }}
                onClick={() => pick(m)}
              >
                {m.iconUrl ? (
                  <img src={m.iconUrl} width={38} height={38} style={{ borderRadius: 9, objectFit: "cover" }} />
                ) : (
                  <span style={{ fontSize: 22 }}>📦</span>
                )}
                <div className="grow" style={{ minWidth: 0 }}>
                  <div style={{ fontWeight: 600 }}>
                    {m.name} <span className="muted" style={{ fontWeight: 400 }}>by {m.author}</span>
                  </div>
                  <div className="muted" style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                    {m.description}
                  </div>
                  <div className="chips" style={{ marginTop: 6 }}>
                    <span className="muted">⬇ {m.downloads.toLocaleString()}</span>
                    {(m.categories || []).slice(0, 3).map((c) => (
                      <span key={c} className="chip">{c}</span>
                    ))}
                  </div>
                </div>
                <button className="btn btn-sm" onClick={(e) => { e.stopPropagation(); pick(m); }}>
                  {picked?.projectId === m.projectId ? "Selected" : "Choose"}
                </button>
              </div>
            ))}
            <div style={{ textAlign: "center", padding: "16px 0 4px" }}>
              {loadingMore ? (
                <Spinner />
              ) : results.length < total ? (
                <button className="btn btn-sm btn-ghost" onClick={() => run(results.length)}>Load more</button>
              ) : (
                <span className="muted">{results.length} of {total}</span>
              )}
            </div>
          </div>
        )}
      </div>

      {picked && (
        <div className="glass-soft" style={{ padding: 14, marginTop: 14 }}>
          <div style={{ fontWeight: 650, marginBottom: 10 }}>{picked.name}</div>
          {versions === null ? (
            <div className="muted"><Spinner /> Loading versions…</div>
          ) : versions.length === 0 ? (
            <div className="muted">This project has no downloadable .mrpack version.</div>
          ) : (
            <>
              <div className="field" style={{ marginBottom: 12 }}>
                <label>Version</label>
                <select value={versionId} onChange={(e) => setVersionId(e.target.value)}>
                  {versions.map((v) => (
                    <option key={v.id} value={v.id}>
                      {v.versionNumber || v.name} · MC {v.gameVersions.join(", ")} · {v.loaders.join(", ")}
                    </option>
                  ))}
                </select>
              </div>
              {version && !fits && (
                <div className="muted" style={{ marginBottom: 10, color: "var(--amber)" }}>
                  This version targets {version.loaders.join("/")} {version.gameVersions.join(", ")}, while the
                  server runs {server.loader} {server.mcVersion}.
                </div>
              )}
              <div className="field" style={{ marginBottom: 12 }}>
                <label>
                  <input
                    type="checkbox"
                    checked={alignCore}
                    onChange={(e) => setAlignCore(e.target.checked)}
                    style={{ width: "auto", marginRight: 8, verticalAlign: "middle" }}
                  />
                  Switch the server core to the loader and version the pack needs
                </label>
              </div>
              <div className="toolbar">
                <span className="muted">
                  Installs as its own collection — existing mods and other packs stay untouched.
                </span>
                <div className="spacer" />
                <button className="btn btn-primary" onClick={install} disabled={installing || !versionId}>
                  {installing ? <Spinner /> : "Install modpack"}
                </button>
              </div>
            </>
          )}
        </div>
      )}
    </Modal>
  );
}

// --- Resource Pack ---
function ResourcePackTab({ server, onSaved }: { server: Server; onSaved: () => void }) {
  const { pushToast } = useApp();
  const [browse, setBrowse] = useState(false);
  const [url, setUrl] = useState(server.properties["resource-pack"] || "");
  const [sha1, setSha1] = useState(server.properties["resource-pack-sha1"] || "");
  const [require, setRequire] = useState(server.properties["require-resource-pack"] === "true");
  const [busy, setBusy] = useState(false);
  const current = server.properties["resource-pack"] || "";

  async function applyCustom() {
    if (!url) {
      pushToast({ level: "error", title: "URL required" });
      return;
    }
    setBusy(true);
    try {
      await api.setResourcePack(server.id, { url, sha1, require });
      pushToast({ level: "success", title: "Resource pack applied" });
      onSaved();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Failed", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  async function clear() {
    setBusy(true);
    try {
      await api.clearResourcePack(server.id);
      setUrl("");
      setSha1("");
      pushToast({ level: "info", title: "Resource pack removed" });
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
        <div style={{ fontWeight: 650, marginBottom: 4 }}>Server resource pack</div>
        <div className="muted" style={{ marginBottom: 16 }}>
          Pushed to every player on join. Browse Modrinth or paste a direct pack URL.
        </div>
        {current ? (
          <div className="glass-soft" style={{ padding: 12, marginBottom: 16 }}>
            <div className="muted">Currently active</div>
            <div style={{ fontSize: 13, wordBreak: "break-all", marginTop: 4 }}>{current}</div>
          </div>
        ) : (
          <div className="muted" style={{ marginBottom: 16 }}>No resource pack set.</div>
        )}
        <button className="btn btn-primary" onClick={() => setBrowse(true)} style={{ marginRight: 10 }}>
          🔍 Browse Modrinth
        </button>
        {current && (
          <button className="btn btn-danger" onClick={clear} disabled={busy}>
            Remove
          </button>
        )}
      </div>

      <div className="glass card">
        <div style={{ fontWeight: 650, marginBottom: 16 }}>Custom URL</div>
        <div className="field">
          <label>Resource pack URL (.zip)</label>
          <input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://…/pack.zip" />
        </div>
        <div className="field">
          <label>SHA-1 (optional, recommended)</label>
          <input value={sha1} onChange={(e) => setSha1(e.target.value)} placeholder="40-char hex" />
        </div>
        <div className="field">
          <label>
            <input
              type="checkbox"
              checked={require}
              onChange={(e) => setRequire(e.target.checked)}
              style={{ width: "auto", marginRight: 8, verticalAlign: "middle" }}
            />
            Require pack to play
          </label>
        </div>
        <button className="btn btn-primary" onClick={applyCustom} disabled={busy}>
          {busy ? <Spinner /> : "Apply URL"}
        </button>
      </div>

      {browse && (
        <ResourcePackModal
          server={server}
          require={require}
          onClose={() => setBrowse(false)}
          onApplied={() => {
            setBrowse(false);
            onSaved();
          }}
        />
      )}
    </div>
  );
}

function ResourcePackModal({
  server,
  require,
  onClose,
  onApplied,
}: {
  server: Server;
  require: boolean;
  onClose: () => void;
  onApplied: () => void;
}) {
  const { pushToast } = useApp();
  const [q, setQ] = useState("");
  const [results, setResults] = useState<ModResult[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(false);
  const [loadingMore, setLoadingMore] = useState(false);
  const [applying, setApplying] = useState<string | null>(null);
  const scrollRef = useRef<HTMLDivElement>(null);

  async function run(offset: number) {
    const replace = offset === 0;
    replace ? setLoading(true) : setLoadingMore(true);
    try {
      const res = await api.searchResourcePacks(server.id, q, offset);
      setTotal(res.total);
      setResults((prev) => (replace ? res.results : [...prev, ...res.results]));
    } catch (ex: any) {
      if (replace) {
        pushToast({ level: "error", title: "Search failed", msg: ex.message });
        setResults([]);
        setTotal(0);
      }
    } finally {
      replace ? setLoading(false) : setLoadingMore(false);
    }
  }
  function search() {
    if (scrollRef.current) scrollRef.current.scrollTop = 0;
    run(0);
  }
  useEffect(() => {
    run(0);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  function onScroll() {
    const el = scrollRef.current;
    if (!el || loading || loadingMore || results.length >= total) return;
    if (el.scrollHeight - el.scrollTop - el.clientHeight < 140) run(results.length);
  }

  async function apply(m: ModResult) {
    setApplying(m.projectId);
    try {
      await api.setResourcePack(server.id, { projectId: m.projectId, name: m.name, require });
      pushToast({ level: "success", title: `Applied ${m.name}` });
      onApplied();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Apply failed", msg: ex.message });
    } finally {
      setApplying(null);
    }
  }

  return (
    <Modal title={`Resource packs · ${server.mcVersion}`} onClose={onClose} wide>
      <div className="toolbar" style={{ marginBottom: 14 }}>
        <input
          value={q}
          onChange={(e) => setQ(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && search()}
          placeholder={`Search resource packs for ${server.mcVersion}…`}
          autoFocus
        />
        <button className="btn btn-primary" onClick={search} disabled={loading}>
          {loading ? <Spinner /> : "Search"}
        </button>
      </div>
      <div style={{ maxHeight: "52vh", overflowY: "auto" }} ref={scrollRef} onScroll={onScroll}>
        {loading ? (
          <div className="center-load" style={{ height: 160 }}><Spinner /></div>
        ) : results.length === 0 ? (
          <Empty icon="🎨" text="No resource packs found." />
        ) : (
          <div className="list">
            {results.map((m) => (
              <div className="list-row" key={m.projectId}>
                {m.iconUrl ? (
                  <img src={m.iconUrl} width={38} height={38} style={{ borderRadius: 9, objectFit: "cover" }} />
                ) : (
                  <span style={{ fontSize: 22 }}>🎨</span>
                )}
                <div className="grow" style={{ minWidth: 0 }}>
                  <div style={{ fontWeight: 600 }}>
                    {m.name} <span className="muted" style={{ fontWeight: 400 }}>by {m.author}</span>
                  </div>
                  <div className="muted" style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                    {m.description}
                  </div>
                  <div className="chips" style={{ marginTop: 6 }}>
                    <span className="muted">⬇ {m.downloads.toLocaleString()}</span>
                    {(m.categories || []).slice(0, 3).map((c) => (
                      <span key={c} className="chip">{c}</span>
                    ))}
                  </div>
                </div>
                <button className="btn btn-sm btn-primary" onClick={() => apply(m)} disabled={applying === m.projectId}>
                  {applying === m.projectId ? <Spinner /> : "Apply"}
                </button>
              </div>
            ))}
            <div style={{ textAlign: "center", padding: "16px 0 4px" }}>
              {loadingMore ? (
                <Spinner />
              ) : results.length < total ? (
                <button className="btn btn-sm btn-ghost" onClick={() => run(results.length)}>Load more</button>
              ) : (
                <span className="muted">{results.length} of {total}</span>
              )}
            </div>
          </div>
        )}
      </div>
    </Modal>
  );
}

// --- Core & World ---
// --- Whitelist ---
function WhitelistTab({ server }: { server: Server }) {
  const { pushToast } = useApp();
  const [global, setGlobal] = useState<WhitelistEntry[]>([]);
  const [own, setOwn] = useState<WhitelistEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [name, setName] = useState("");
  const [busy, setBusy] = useState(false);

  async function load() {
    setLoading(true);
    try {
      const res = await api.serverWhitelist(server.id);
      setGlobal(res.global);
      setOwn(res.server);
    } finally {
      setLoading(false);
    }
  }
  useEffect(() => {
    load();
  }, [server.id]);

  async function add() {
    const n = name.trim();
    if (!n) return;
    setBusy(true);
    try {
      await api.addServerWhitelist(server.id, n);
      setName("");
      pushToast({ level: "success", title: `${n} whitelisted on ${server.name}` });
      load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Could not add player", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  async function remove(e: WhitelistEntry) {
    if (!confirm(`Remove ${e.name} from this server's whitelist?`)) return;
    try {
      await api.removeServerWhitelist(server.id, e.id);
      pushToast({ level: "success", title: `${e.name} removed` });
      load();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Could not remove player", msg: ex.message });
    }
  }

  const whitelistOn = server.properties["white-list"] === "true";

  return (
    <div className="glass card">
      <div style={{ fontWeight: 650, marginBottom: 6 }}>Server whitelist</div>
      <div className="muted" style={{ marginBottom: 14 }}>
        Players below are combined with the global whitelist into this server's{" "}
        <span className="kbd">whitelist.json</span> on every change.
        {!whitelistOn && (
          <> The <span className="kbd">white-list</span> property is currently off — the file is
          still kept up to date and takes effect as soon as you enable it in Properties.</>
        )}
      </div>
      <div style={{ display: "flex", gap: 10, marginBottom: 16 }}>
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

      {loading ? (
        <div className="center-load"><Spinner /></div>
      ) : own.length === 0 && global.length === 0 ? (
        <Empty icon="✓" text="No whitelisted players. Add one above or use the global Whitelist page." />
      ) : (
        <div className="list">
          {own.map((e) => (
            <div className="list-row" key={e.id}>
              <div className="grow">
                <div style={{ fontSize: 13.5, fontWeight: 600 }}>{e.name}</div>
                <div className="muted">{e.uuid || "offline UUID"}</div>
              </div>
              <span className="muted">this server</span>
              <button className="x-btn" title="Remove" onClick={() => remove(e)}>✕</button>
            </div>
          ))}
          {global.map((e) => (
            <div className="list-row" key={e.id}>
              <div className="grow">
                <div style={{ fontSize: 13.5, fontWeight: 600 }}>{e.name}</div>
                <div className="muted">{e.uuid || "offline UUID"}</div>
              </div>
              <span className="muted">global — manage on the Whitelist page</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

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
