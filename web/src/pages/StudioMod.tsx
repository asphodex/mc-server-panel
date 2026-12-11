import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import CodeMirror from "@uiw/react-codemirror";
import { java } from "@codemirror/lang-java";
import { json } from "@codemirror/lang-json";
import { xml } from "@codemirror/lang-xml";
import { oneDark } from "@codemirror/theme-one-dark";
import {
  api,
  ChatBlock,
  DocSet,
  Server,
  StudioBuild,
  StudioMessage,
  StudioMod as Mod,
  subscribeStudio,
} from "../api";
import { useApp } from "../store";
import { Markdown } from "../markdown";
import { Spinner, fmtTime, loaderIcon } from "../lib";

const MODEL_KEY = "mcpanel_studio_model";

export default function StudioModPage() {
  const { id = "" } = useParams();
  const nav = useNavigate();
  const { pushToast } = useApp();

  const [mod, setMod] = useState<Mod | null>(null);
  const [docs, setDocs] = useState<DocSet | null>(null);
  const [messages, setMessages] = useState<StudioMessage[]>([]);
  const [running, setRunning] = useState(false);
  const [ctxTokens, setCtxTokens] = useState(0);
  const [liveText, setLiveText] = useState("");
  const [liveReasoning, setLiveReasoning] = useState("");
  const [building, setBuilding] = useState(false);
  const [buildLog, setBuildLog] = useState<string[]>([]);
  const [models, setModels] = useState<string[]>([]);
  const [model, setModel] = useState(localStorage.getItem(MODEL_KEY) || "");
  const [input, setInput] = useState("");
  const [tab, setTab] = useState<"files" | "builds">("files");
  const chatEndRef = useRef<HTMLDivElement>(null);

  const loadMod = useCallback(async () => {
    try {
      const r = await api.studioMod(id);
      setMod(r.mod);
      setDocs(r.docs);
      // A page opened mid-build must show it as running, not finished.
      setBuilding(r.mod.building);
    } catch {
      nav("/studio");
    }
  }, [id, nav]);

  const loadMessages = useCallback(async () => {
    const r = await api.studioMessages(id);
    setMessages(r.messages);
    setRunning(r.running);
    setCtxTokens(r.contextTokens);
    setLiveText("");
    setLiveReasoning("");
  }, [id]);

  useEffect(() => {
    loadMod();
    loadMessages();
    api.studioLLM().then((r) => {
      const all = r.providers.flatMap((p) => p.models);
      setModels(all);
      setModel((m) => (m && all.includes(m) ? m : all[0] || ""));
    });
  }, [loadMod, loadMessages]);

  // Live agent events.
  const filesReload = useRef(0);
  const [filesTick, setFilesTick] = useState(0);
  useEffect(() => {
    return subscribeStudio(id, (ev) => {
      switch (ev.kind) {
        case "message":
          setMessages((prev) => [...prev, ev.message]);
          setLiveText("");
          setLiveReasoning("");
          break;
        case "delta":
          if (ev.block === "reasoning") setLiveReasoning((p) => p + ev.text);
          else setLiveText((p) => p + ev.text);
          break;
        case "status":
          setRunning(!!ev.running);
          break;
        case "done":
          loadMessages();
          loadMod();
          break;
        case "error":
          pushToast({ level: "error", title: "Agent error", msg: ev.error });
          break;
        case "files":
          filesReload.current++;
          setFilesTick(filesReload.current);
          break;
        case "buildStart":
          setBuilding(true);
          setBuildLog([]);
          setTab("builds");
          break;
        case "buildLog":
          // Keep the tail only: a first build emits thousands of lines.
          setBuildLog((prev) => [...prev, ...(ev.lines || [])].slice(-2000));
          break;
        case "buildEnd":
          setBuilding(false);
          loadMod();
          break;
        case "compacting":
          pushToast({ level: "info", title: "Auto-compacting context…", msg: `≈${Math.round((ev.tokens || 0) / 1000)}k tokens` });
          break;
        case "history":
        case "stopped":
          loadMessages();
          break;
        case "docs":
          loadMod();
          break;
      }
    });
  }, [id, loadMessages, loadMod, pushToast]);

  useEffect(() => {
    chatEndRef.current?.scrollIntoView({ behavior: "smooth" });
  }, [messages, liveText, liveReasoning]);

  async function send() {
    const text = input.trim();
    if (!text) return;
    setInput("");
    try {
      if (text === "/clear") {
        await api.studioClear(id);
        await loadMessages();
        pushToast({ level: "success", title: "Chat cleared" });
        return;
      }
      if (text === "/compact") {
        pushToast({ level: "info", title: "Compacting context…" });
        await api.studioCompact(id, model);
        await loadMessages();
        pushToast({ level: "success", title: "Context compacted" });
        return;
      }
      await api.studioChat(id, text, model);
      setRunning(true);
    } catch (ex: any) {
      pushToast({ level: "error", title: "Failed", msg: ex.message });
      setInput(text);
    }
  }

  if (!mod) return <div className="center-load"><Spinner /></div>;

  return (
    <div className="studio-page">
      <div className="page-head" style={{ marginBottom: 14 }}>
        <div>
          <div className="page-title">
            <Link to="/studio" className="muted" style={{ textDecoration: "none" }}>⚒ Studio /</Link>{" "}
            {loaderIcon(mod.platform)} {mod.name}
          </div>
          <div className="page-sub">
            {mod.platform} · MC {mod.mcVersion}
            {docs && (
              <>
                {" · "}
                {docs.pages > 0 ? `${docs.pages} doc pages indexed` : "indexing docs…"}
                <button
                  className="btn btn-sm btn-ghost"
                  style={{ marginLeft: 6 }}
                  onClick={() => api.studioFetchDocs(id)}
                  title="Re-download and re-index the documentation"
                >↻ docs</button>
              </>
            )}
          </div>
        </div>
        <div className="toolbar" style={{ display: "flex", gap: 8, alignItems: "center" }}>
          {building && <span className="status status-starting"><span className="dot" /> building</span>}
          {mod.jarPath && <a className="btn btn-sm" href={api.studioDownloadUrl(id)}>⬇ Download jar</a>}
          <LinkMenu mod={mod} onChange={loadMod} />
        </div>
      </div>

      <div className="studio-layout">
        {/* Chat */}
        <div className="glass studio-chat">
          <div className="studio-chat-log">
            {messages.length === 0 && !liveText && !liveReasoning && (
              <div className="muted" style={{ padding: 20, textAlign: "center" }}>
                Describe what the mod should do. The agent will consult the official {mod.platform} docs,
                write the code and build the jar. Commands: <span className="kbd">/clear</span>{" "}
                <span className="kbd">/compact</span>
              </div>
            )}
            {messages.map((m, i) => (
              <MessageView key={m.id ?? i} msg={m} all={messages} running={running} />
            ))}
            {liveReasoning && (
              <details className="studio-reasoning" open>
                <summary>Reasoning</summary>
                <pre>{liveReasoning}</pre>
              </details>
            )}
            {liveText && <div className="studio-msg assistant"><Markdown text={liveText} /></div>}
            {running && !liveText && !liveReasoning && (
              <div className="muted" style={{ padding: "6px 10px" }}><Spinner /> thinking…</div>
            )}
            <div ref={chatEndRef} />
          </div>

          <div className="studio-input">
            <div className="studio-input-meta">
              <select value={model} onChange={(e) => { setModel(e.target.value); localStorage.setItem(MODEL_KEY, e.target.value); }}>
                {models.length === 0 && <option value="">no models — configure in Settings</option>}
                {models.map((m) => <option key={m} value={m}>{m}</option>)}
              </select>
              <span className="muted">≈{(ctxTokens / 1000).toFixed(1)}k tok</span>
              <span style={{ flex: 1 }} />
              {running ? (
                <button className="btn btn-sm btn-danger" onClick={() => api.studioStop(id)}>■ Stop</button>
              ) : (
                <>
                  <button className="btn btn-sm btn-ghost" title="Summarize history to free context"
                    onClick={() => { setInput("/compact"); }}>compact</button>
                  <button className="btn btn-sm btn-ghost" title="Erase chat history"
                    onClick={() => { setInput("/clear"); }}>clear</button>
                </>
              )}
            </div>
            <textarea
              value={input}
              placeholder={running ? "Agent is working…" : "Describe a feature, ask for changes…"}
              disabled={running}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.shiftKey) {
                  e.preventDefault();
                  send();
                }
              }}
              rows={3}
            />
          </div>
        </div>

        {/* Workspace */}
        <div className="glass studio-side">
          <div className="studio-tabs">
            <button className={tab === "files" ? "active" : ""} onClick={() => setTab("files")}>Files</button>
            <button className={tab === "builds" ? "active" : ""} onClick={() => setTab("builds")}>Builds</button>
          </div>
          {tab === "files" ? (
            <FilesPane modId={id} reloadSignal={filesTick} />
          ) : (
            <BuildsPane modId={id} building={building} liveLog={buildLog} />
          )}
        </div>
      </div>
    </div>
  );
}

// --- chat message rendering ---

function MessageView({ msg, all, running }: { msg: StudioMessage; all: StudioMessage[]; running: boolean }) {
  if (msg.role === "tool") return null; // rendered inside the matching tool chip
  if (msg.role === "user") {
    return <div className="studio-msg user"><pre>{textOf(msg.blocks)}</pre></div>;
  }
  if (msg.role === "summary") {
    return (
      <details className="studio-summary">
        <summary>📝 Context summary (history was compacted)</summary>
        <Markdown text={textOf(msg.blocks)} />
      </details>
    );
  }
  // assistant: render blocks in order
  return (
    <div>
      {msg.blocks.map((b, i) => {
        if (b.type === "reasoning")
          return (
            <details key={i} className="studio-reasoning">
              <summary>Reasoning</summary>
              <pre>{b.text}</pre>
            </details>
          );
        if (b.type === "text")
          return <div key={i} className="studio-msg assistant"><Markdown text={b.text || ""} /></div>;
        if (b.type === "tool_call") return <ToolChip key={i} call={b} all={all} running={running} />;
        return null;
      })}
    </div>
  );
}

function ToolChip({ call, all, running }: { call: ChatBlock; all: StudioMessage[]; running: boolean }) {
  const result = useMemo(() => {
    for (const m of all) {
      if (m.role !== "tool") continue;
      for (const b of m.blocks) {
        if (b.type === "tool_result" && b.id === call.id) return b.text || "";
      }
    }
    return null;
  }, [all, call.id]);

  const pending = result === null && running;
  const failed = result !== null && result.startsWith("error:");
  const icon = pending ? "◌" : failed ? "✗" : "✓";
  return (
    <details className={`studio-tool ${pending ? "pending" : failed ? "failed" : "ok"}`}>
      <summary>
        <span className="studio-tool-ico">{pending ? <Spinner /> : icon}</span>
        <b>{call.name}</b>
        <span className="muted studio-tool-args">{argsPreview(call.args)}</span>
      </summary>
      {call.args && call.args !== "{}" && <pre className="studio-tool-body">{pretty(call.args)}</pre>}
      {result !== null && <pre className="studio-tool-body result">{clip(result, 4000)}</pre>}
    </details>
  );
}

function textOf(blocks: ChatBlock[]): string {
  return blocks.filter((b) => b.type === "text" || b.type === "summary").map((b) => b.text).join("\n");
}
function argsPreview(args?: string): string {
  if (!args || args === "{}") return "";
  try {
    const o = JSON.parse(args);
    const v = o.path || o.query || "";
    return typeof v === "string" ? v.slice(0, 60) : "";
  } catch {
    return "";
  }
}
function pretty(args: string): string {
  try {
    const o = JSON.parse(args);
    if (typeof o.content === "string" && o.content.length > 600) o.content = o.content.slice(0, 600) + "…";
    return JSON.stringify(o, null, 2);
  } catch {
    return args;
  }
}
function clip(s: string, n: number): string {
  return s.length > n ? s.slice(0, n) + "\n…" : s;
}

// --- files pane ---

function FilesPane({ modId, reloadSignal }: { modId: string; reloadSignal: number }) {
  const { pushToast } = useApp();
  const [files, setFiles] = useState<string[]>([]);
  const [active, setActive] = useState("");
  const [content, setContent] = useState("");
  const [dirty, setDirty] = useState(false);

  useEffect(() => {
    api.studioFiles(modId).then(setFiles);
  }, [modId, reloadSignal]);

  useEffect(() => {
    if (!active) return;
    if (dirty) return; // don't clobber unsaved edits on agent updates
    api.studioFile(modId, active).then((r) => setContent(r.content)).catch(() => {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [modId, active, reloadSignal]);

  async function open(path: string) {
    if (dirty && !confirm("Discard unsaved changes?")) return;
    setDirty(false);
    setActive(path);
    const r = await api.studioFile(modId, path);
    setContent(r.content);
  }

  async function save() {
    if (!active) return;
    try {
      await api.saveStudioFile(modId, active, content);
      setDirty(false);
      pushToast({ level: "success", title: `Saved ${active.split("/").pop()}` });
    } catch (ex: any) {
      pushToast({ level: "error", title: "Save failed", msg: ex.message });
    }
  }

  const lang = useMemo(() => {
    if (active.endsWith(".java")) return [java()];
    if (active.endsWith(".json")) return [json()];
    if (active.endsWith(".xml")) return [xml()];
    return [];
  }, [active]);

  return (
    <div className="studio-files" onKeyDown={(e) => {
      if ((e.ctrlKey || e.metaKey) && e.key === "s") {
        e.preventDefault();
        save();
      }
    }}>
      <div className="studio-file-list">
        {files.map((f) => (
          <div key={f} className={`studio-file ${f === active ? "active" : ""}`} onClick={() => open(f)} title={f}>
            {f}
          </div>
        ))}
      </div>
      <div className="studio-editor">
        {active ? (
          <>
            <div className="studio-editor-head">
              <span className="muted" style={{ overflow: "hidden", textOverflow: "ellipsis" }}>
                {active}{dirty ? " •" : ""}
              </span>
              <button className="btn btn-sm" onClick={save} disabled={!dirty}>Save</button>
            </div>
            <CodeMirror
              value={content}
              theme={oneDark}
              extensions={lang}
              height="100%"
              style={{ flex: 1, overflow: "auto", fontSize: 13 }}
              onChange={(v) => { setContent(v); setDirty(true); }}
            />
          </>
        ) : (
          <div className="muted" style={{ padding: 20 }}>Select a file to view or edit it.</div>
        )}
      </div>
    </div>
  );
}

// --- builds pane ---

function BuildsPane({
  modId,
  building,
  liveLog,
}: {
  modId: string;
  building: boolean;
  liveLog: string[];
}) {
  const { pushToast } = useApp();
  const [builds, setBuilds] = useState<StudioBuild[] | null>(null);
  const liveEndRef = useRef<HTMLDivElement>(null);
  const [follow, setFollow] = useState(true);

  const load = useCallback(() => {
    api.studioBuilds(modId).then(setBuilds);
  }, [modId]);
  useEffect(load, [load, building]);

  useEffect(() => {
    if (follow) liveEndRef.current?.scrollIntoView({ block: "nearest" });
  }, [liveLog, follow]);

  async function buildNow() {
    try {
      await api.studioBuild(modId);
      pushToast({ level: "info", title: "Build started", msg: "The first build may take a few minutes" });
    } catch (ex: any) {
      pushToast({ level: "error", title: "Build failed to start", msg: ex.message });
    }
  }

  if (!builds) return <div className="center-load"><Spinner /></div>;
  return (
    <div style={{ padding: 14, overflowY: "auto", flex: 1 }}>
      <button className="btn btn-sm btn-primary" onClick={buildNow} disabled={building} style={{ marginBottom: 12 }}>
        {building ? <><Spinner /> Building…</> : "⚒ Build now"}
      </button>

      {(building || liveLog.length > 0) && (
        <div className={`studio-build live ${building ? "running" : ""}`} style={{ marginBottom: 12 }}>
          <div className="studio-live-head">
            <span className={`status ${building ? "status-starting" : "status-stopped"}`}>
              <span className="dot" /> {building ? "building" : "finished"}
            </span>
            <span className="muted">{liveLog.length} lines</span>
            <span style={{ flex: 1 }} />
            <label className="muted" style={{ display: "flex", alignItems: "center", gap: 5 }}>
              <input type="checkbox" checked={follow} onChange={(e) => setFollow(e.target.checked)}
                style={{ width: "auto", margin: 0 }} />
              follow
            </label>
          </div>
          <pre className="studio-build-log live">
            {liveLog.length === 0
              ? "Starting the sandbox container… the first build of an MC version downloads and decompiles Minecraft and can take 10+ minutes."
              : liveLog.join("\n")}
            <div ref={liveEndRef} />
          </pre>
        </div>
      )}
      {builds.length === 0 ? (
        <div className="muted">No builds yet.</div>
      ) : (
        builds.map((b) => (
          <details key={b.id} className={`studio-build ${b.ok ? "ok" : "failed"}`}>
            <summary>
              <span className={`status ${b.ok ? "status-running" : "status-crashed"}`}>
                <span className="dot" /> {b.ok ? "success" : "failed"}
              </span>
              <span className="muted">{fmtTime(b.ts)}</span>
            </summary>
            <pre className="studio-build-log">{b.log}</pre>
          </details>
        ))
      )}
    </div>
  );
}

// --- server links ---

function LinkMenu({ mod, onChange }: { mod: Mod; onChange: () => void }) {
  const { pushToast } = useApp();
  const [open, setOpen] = useState(false);
  const [servers, setServers] = useState<Server[]>([]);

  useEffect(() => {
    if (open) api.servers().then(setServers);
  }, [open]);

  const linked = mod.links || [];
  const candidates = servers.filter((s) => s.loader === mod.platform && !linked.includes(s.id));

  async function link(serverId: string) {
    try {
      await api.linkStudioMod(mod.id, serverId);
      pushToast({ level: "success", title: "Linked — the jar will follow every build" });
      onChange();
    } catch (ex: any) {
      pushToast({ level: "error", title: "Link failed", msg: ex.message });
    }
  }
  async function unlink(serverId: string) {
    await api.unlinkStudioMod(mod.id, serverId);
    onChange();
  }

  return (
    <div style={{ position: "relative" }}>
      <button className="btn btn-sm" onClick={() => setOpen(!open)}>
        ⛓ Servers{linked.length > 0 ? ` (${linked.length})` : ""}
      </button>
      {open && (
        <div className="glass studio-linkmenu" onMouseLeave={() => setOpen(false)}>
          {linked.length > 0 && (
            <>
              <div className="muted" style={{ padding: "4px 8px" }}>Linked</div>
              {linked.map((sid) => {
                const sv = servers.find((s) => s.id === sid);
                return (
                  <div key={sid} className="studio-linkrow">
                    <span>{sv ? sv.name : sid}</span>
                    <button className="btn btn-sm btn-ghost" onClick={() => unlink(sid)}>✕</button>
                  </div>
                );
              })}
            </>
          )}
          <div className="muted" style={{ padding: "4px 8px" }}>Add to server</div>
          {candidates.length === 0 ? (
            <div className="muted" style={{ padding: "4px 8px" }}>No {mod.platform} servers</div>
          ) : (
            candidates.map((s) => (
              <div key={s.id} className="studio-linkrow">
                <span>{s.name} <span className="muted">MC {s.mcVersion}</span></span>
                <button className="btn btn-sm" onClick={() => link(s.id)}>Link</button>
              </div>
            ))
          )}
        </div>
      )}
    </div>
  );
}
