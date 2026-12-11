import { useEffect, useState } from "react";
import { api, LLMProvider } from "../api";
import { useApp } from "../store";
import { Spinner } from "../lib";

export default function Settings() {
  const { user, logout, pushToast } = useApp();
  const [username, setUsername] = useState(user || "");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);

  async function save() {
    if (password && password !== confirm) {
      pushToast({ level: "error", title: "Passwords do not match" });
      return;
    }
    setBusy(true);
    try {
      await api.changeAccount(username !== user ? username : "", password);
      pushToast({ level: "success", title: "Account updated", msg: "Sign in again with the new credentials" });
      if (password || username !== user) setTimeout(logout, 1200);
    } catch (ex: any) {
      pushToast({ level: "error", title: "Update failed", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  return (
    <div>
      <div className="page-head">
        <div>
          <div className="page-title">Settings</div>
          <div className="page-sub">Manage the administrator account</div>
        </div>
      </div>

      <div className="grid" style={{ gridTemplateColumns: "minmax(0, 480px)" }}>
        <div className="glass card">
          <div style={{ fontWeight: 650, marginBottom: 6 }}>Administrator credentials</div>
          <div className="muted" style={{ marginBottom: 18 }}>
            The bootstrap admin comes from the panel's <span className="kbd">.env</span>. Changes here override it and are
            stored securely (hashed) in the database.
          </div>
          <div className="field">
            <label>Username</label>
            <input value={username} onChange={(e) => setUsername(e.target.value)} />
          </div>
          <div className="field">
            <label>New password (leave blank to keep current)</label>
            <input type="password" value={password} onChange={(e) => setPassword(e.target.value)} />
          </div>
          <div className="field">
            <label>Confirm new password</label>
            <input type="password" value={confirm} onChange={(e) => setConfirm(e.target.value)} />
          </div>
          <button className="btn btn-primary" onClick={save} disabled={busy}>
            {busy ? <Spinner /> : "Update Account"}
          </button>
        </div>

        <LLMCard />
        <SearchCard />
      </div>
    </div>
  );
}

function SearchCard() {
  const { pushToast } = useApp();
  const [provider, setProvider] = useState("duckduckgo");
  const [baseUrl, setBaseUrl] = useState("");
  const [apiKey, setApiKey] = useState("");
  const [hasKey, setHasKey] = useState(false);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api.studioSearch().then((r) => {
      setProvider(r.provider || "duckduckgo");
      setBaseUrl(r.baseUrl || "");
      setHasKey(r.hasKey);
    });
  }, []);

  async function save() {
    setBusy(true);
    try {
      const r = await api.saveStudioSearch({ provider, baseUrl, apiKey });
      setHasKey(r.hasKey);
      setApiKey("");
      pushToast({ level: "success", title: "Web search settings saved" });
    } catch (ex: any) {
      pushToast({ level: "error", title: "Save failed", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="glass card">
      <div style={{ fontWeight: 650, marginBottom: 6 }}>Mod Studio — web search</div>
      <div className="muted" style={{ marginBottom: 18 }}>
        Lets the agent look things up online when the indexed platform docs fall short. It can only read
        public pages — private and loopback addresses are refused.
      </div>
      <div className="field">
        <label>Provider</label>
        <select value={provider} onChange={(e) => setProvider(e.target.value)}>
          <option value="duckduckgo">DuckDuckGo (no key, may rate-limit)</option>
          <option value="brave">Brave Search API (key)</option>
          <option value="searxng">SearXNG instance (URL)</option>
          <option value="off">Disabled</option>
        </select>
      </div>
      {provider === "searxng" && (
        <div className="field">
          <label>Instance URL</label>
          <input value={baseUrl} onChange={(e) => setBaseUrl(e.target.value)} placeholder="https://searx.example.org" />
        </div>
      )}
      {provider === "brave" && (
        <div className="field">
          <label>API key {hasKey && <span className="muted">(saved — blank keeps it)</span>}</label>
          <input type="password" value={apiKey} onChange={(e) => setApiKey(e.target.value)}
            placeholder={hasKey ? "••••••••" : "BSA…"} />
        </div>
      )}
      <button className="btn btn-primary btn-sm" onClick={save} disabled={busy}>
        {busy ? <Spinner /> : "Save search settings"}
      </button>
    </div>
  );
}

function LLMCard() {
  const { pushToast } = useApp();
  const [providers, setProviders] = useState<LLMProvider[] | null>(null);
  const [autoCompact, setAutoCompact] = useState(0);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    api.studioLLM().then((r) => {
      setProviders(r.providers.map((p) => ({ ...p, apiKey: "" })));
      setAutoCompact(r.autoCompactTokens || 0);
    });
  }, []);

  function upd(i: number, patch: Partial<LLMProvider>) {
    setProviders((ps) => ps!.map((p, j) => (j === i ? { ...p, ...patch } : p)));
  }

  function addDeepSeek() {
    setProviders((ps) => [
      ...(ps || []),
      { name: "DeepSeek", kind: "openai", baseUrl: "https://api.deepseek.com", apiKey: "", models: ["deepseek-chat", "deepseek-reasoner"] },
    ]);
  }
  function addCustom() {
    setProviders((ps) => [...(ps || []), { name: "", kind: "openai", baseUrl: "", apiKey: "", models: [] }]);
  }

  async function save() {
    setBusy(true);
    try {
      const r = await api.saveStudioLLM(providers || [], autoCompact);
      setProviders(r.providers.map((p) => ({ ...p, apiKey: "" })));
      pushToast({ level: "success", title: "LLM settings saved" });
    } catch (ex: any) {
      pushToast({ level: "error", title: "Save failed", msg: ex.message });
    } finally {
      setBusy(false);
    }
  }

  if (!providers) return null;
  return (
    <div className="glass card">
      <div style={{ fontWeight: 650, marginBottom: 6 }}>Mod Studio — LLM providers</div>
      <div className="muted" style={{ marginBottom: 18 }}>
        Any OpenAI-compatible API works (DeepSeek, Ollama, vLLM…). Keys are stored server-side and never
        sent back to the browser. Leave the key blank to keep the saved one.
      </div>
      {providers.map((p, i) => (
        <div key={i} className="glass-soft" style={{ padding: 12, marginBottom: 12 }}>
          <div className="field">
            <label>Name</label>
            <input value={p.name} onChange={(e) => upd(i, { name: e.target.value })} placeholder="DeepSeek" />
          </div>
          <div className="field">
            <label>Base URL</label>
            <input value={p.baseUrl} onChange={(e) => upd(i, { baseUrl: e.target.value })} placeholder="https://api.deepseek.com" />
          </div>
          <div className="field">
            <label>API key {p.hasKey && <span className="muted">(saved — blank keeps it)</span>}</label>
            <input type="password" value={p.apiKey || ""} onChange={(e) => upd(i, { apiKey: e.target.value })}
              placeholder={p.hasKey ? "••••••••" : "sk-…"} />
          </div>
          <div className="field">
            <label>Models (comma-separated; first is the default)</label>
            <input value={p.models.join(", ")}
              onChange={(e) => upd(i, { models: e.target.value.split(",").map((s) => s.trim()).filter(Boolean) })}
              placeholder="deepseek-chat, deepseek-reasoner" />
          </div>
          <button className="btn btn-sm btn-danger"
            onClick={() => setProviders((ps) => ps!.filter((_, j) => j !== i))}>Remove provider</button>
        </div>
      ))}
      <div className="field">
        <label>Auto-compact threshold, tokens (0 = default 50000) — the agent summarizes its own chat history mid-run past this size</label>
        <input type="number" value={autoCompact} min={0} step={1000}
          onChange={(e) => setAutoCompact(parseInt(e.target.value) || 0)} />
      </div>
      <div style={{ display: "flex", gap: 8 }}>
        <button className="btn btn-sm" onClick={addDeepSeek}>+ DeepSeek preset</button>
        <button className="btn btn-sm" onClick={addCustom}>+ Custom provider</button>
        <span style={{ flex: 1 }} />
        <button className="btn btn-primary btn-sm" onClick={save} disabled={busy}>
          {busy ? <Spinner /> : "Save LLM settings"}
        </button>
      </div>
    </div>
  );
}
