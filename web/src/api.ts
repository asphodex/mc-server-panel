// Typed API client for the mc-server-panel backend.

export interface RuntimeMetric {
  pid: number;
  memoryMb: number;
  cpuPercent: number;
  uptimeSec: number;
  players: number;
}

export interface Server {
  id: string;
  name: string;
  loader: string;
  mcVersion: string;
  loaderVersion: string;
  port: number;
  memoryMb: number;
  jvmArgs: string;
  worldId: string | null;
  coreJar: string;
  properties: Record<string, string>;
  autoRestart: boolean;
  createdAt: string;
  updatedAt: string;
  status: string;
  metric?: RuntimeMetric | null;
}

export interface World {
  id: string;
  name: string;
  mcVersion: string;
  source: string;
  seed: string;
  sizeBytes: number;
  notes: string;
  createdAt: string;
}

export interface ModResult {
  source: string;
  projectId: string;
  slug: string;
  name: string;
  description: string;
  author: string;
  downloads: number;
  iconUrl: string;
  kind: string;
  categories: string[];
  environment: string;
}

export interface ModCategory {
  name: string;
  projectType: string;
  header: string;
}

export interface Addon {
  id: string;
  serverId: string;
  /** Empty for standalone add-ons, otherwise the collection this one came in with. */
  modpackId: string;
  name: string;
  filename: string;
  kind: string;
  sourceUrl: string;
  environment: string;
  enabled: boolean;
  sizeBytes: number;
  createdAt: string;
}

/** An installed modpack: a named collection of add-ons on one server. */
export interface Modpack {
  id: string;
  serverId: string;
  name: string;
  source: string;
  projectId: string;
  versionId: string;
  versionName: string;
  summary: string;
  iconUrl: string;
  mcVersion: string;
  loader: string;
  status: "installing" | "ready" | "failed";
  error: string;
  progress: number;
  total: number;
  files: string[] | null;
  createdAt: string;
}

/** One published version of a modpack project on Modrinth. */
export interface PackVersion {
  id: string;
  name: string;
  versionNumber: string;
  datePublished: string;
  downloads: number;
  gameVersions: string[];
  loaders: string[];
  filename: string;
  url: string;
  sha1: string;
  sizeBytes: number;
}

export interface AuditEntry {
  id: number;
  ts: string;
  actor: string;
  action: string;
  target: string;
  details: Record<string, unknown>;
}

export interface WhitelistEntry {
  id: string;
  serverId: string;
  name: string;
  uuid: string;
  createdAt: string;
}

export interface LoginAttempt {
  id: number;
  ip: string;
  username: string;
  ts: string;
}

export interface LoginAttemptSummary {
  ip: string;
  count: number;
  lastTs: string;
  usernames: string[];
  bannedUntil?: string;
}

export interface IPBan {
  ip: string;
  bannedAt: string;
  expiresAt: string;
  reason: string;
}

export interface SecurityLogins {
  summaries: LoginAttemptSummary[];
  recent: LoginAttempt[];
  bans: IPBan[];
}

export interface StudioMod {
  id: string;
  name: string;
  description: string;
  platform: string;
  mcVersion: string;
  status: string;
  jarPath: string;
  createdAt: string;
  updatedAt: string;
  running: boolean;
  building: boolean;
  links?: string[];
}

export interface ChatBlock {
  type: string; // text | reasoning | tool_call | tool_result | summary
  text?: string;
  id?: string;
  name?: string;
  args?: string;
}

export interface StudioMessage {
  id: number;
  modId: string;
  role: string; // user | assistant | tool | summary
  blocks: ChatBlock[];
  ts: string;
}

export interface StudioBuild {
  id: number;
  modId: string;
  ok: boolean;
  log: string;
  jarPath: string;
  ts: string;
}

export interface LLMProvider {
  name: string;
  kind: string;
  baseUrl: string;
  hasKey?: boolean;
  apiKey?: string;
  models: string[];
}

export interface CacheBundle {
  name: string;
  platform: string;
  mcVersion: string;
  sizeBytes: number;
  createdAt: string;
  installed: boolean;
}

export interface CacheStatus {
  dir: string;
  liveBytes: number;
  busy: boolean;
  activity: string;
  bundles: CacheBundle[] | null;
}

export interface DocSet {
  platform: string;
  version: string;
  pages: number;
}

export interface DashboardData {
  servers: Server[];
  totalServers: number;
  running: number;
  worlds: number;
  players: number;
  memoryMb: number;
}

const TOKEN_KEY = "mcpanel_token";

export const token = {
  get: () => localStorage.getItem(TOKEN_KEY),
  set: (t: string) => localStorage.setItem(TOKEN_KEY, t),
  clear: () => localStorage.removeItem(TOKEN_KEY),
};

class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const headers: Record<string, string> = {};
  const t = token.get();
  if (t) headers["Authorization"] = `Bearer ${t}`;
  let payload: BodyInit | undefined;
  if (body instanceof FormData) {
    payload = body;
  } else if (body !== undefined) {
    headers["Content-Type"] = "application/json";
    payload = JSON.stringify(body);
  }
  const res = await fetch(path, { method, headers, body: payload });
  if (res.status === 401) {
    token.clear();
    if (!path.endsWith("/login")) window.location.reload();
  }
  const text = await res.text();
  const data = text ? JSON.parse(text) : null;
  if (!res.ok) {
    throw new ApiError(res.status, (data && data.error) || res.statusText);
  }
  return data as T;
}

export const api = {
  login: (username: string, password: string) =>
    request<{ token: string; user: string }>("POST", "/api/login", { username, password }),
  me: () => request<{ user: string }>("GET", "/api/me"),
  changeAccount: (username: string, password: string) =>
    request<{ status: string }>("POST", "/api/account", { username, password }),

  dashboard: () => request<DashboardData>("GET", "/api/dashboard"),
  audit: (limit = 50, offset = 0) =>
    request<{ entries: AuditEntry[]; total: number; offset: number }>(
      "GET",
      `/api/audit?limit=${limit}&offset=${offset}`
    ),
  clearAudit: (days = 0) =>
    request<{ removed: number }>("DELETE", `/api/audit?days=${days}`),

  loaders: () => request<string[]>("GET", "/api/loaders"),
  versions: (loader: string) => request<string[]>("GET", `/api/loaders/${loader}/versions`),

  servers: () => request<Server[]>("GET", "/api/servers"),
  server: (id: string) => request<Server>("GET", `/api/servers/${id}`),
  createServer: (body: unknown) =>
    request<{ server: Server; warning: string }>("POST", "/api/servers", body),
  updateServer: (id: string, body: unknown) =>
    request<{ server: Server; warning: string }>("PUT", `/api/servers/${id}`, body),
  deleteServer: (id: string) => request<{ status: string }>("DELETE", `/api/servers/${id}`),
  startServer: (id: string) => request<unknown>("POST", `/api/servers/${id}/start`),
  stopServer: (id: string) => request<unknown>("POST", `/api/servers/${id}/stop`),
  command: (id: string, command: string) =>
    request<unknown>("POST", `/api/servers/${id}/command`, { command }),
  installCore: (id: string, body: unknown) =>
    request<Server>("POST", `/api/servers/${id}/install-core`, body),

  addons: (id: string) => request<Addon[]>("GET", `/api/servers/${id}/addons`),
  uploadAddon: (id: string, file: File, kind: string, modpackId = "") => {
    const fd = new FormData();
    fd.append("file", file);
    return request<Addon>("POST", `/api/servers/${id}/addons?kind=${kind}&modpackId=${modpackId}`, fd);
  },
  addAddonUrl: (id: string, kind: string, downloadUrl: string, name: string) =>
    request<Addon>("POST", `/api/servers/${id}/addons?kind=${kind}`, { downloadUrl, name }),
  updateAddon: (
    id: string,
    addonId: string,
    body: { enabled?: boolean; modpackId?: string; name?: string }
  ) => request<Addon>("PUT", `/api/servers/${id}/addons/${addonId}`, body),
  deleteAddon: (id: string, addonId: string) =>
    request<unknown>("DELETE", `/api/servers/${id}/addons/${addonId}`),

  modpacks: (id: string) => request<Modpack[]>("GET", `/api/servers/${id}/modpacks`),
  searchModpacks: (id: string, q: string, offset = 0, mcVersion = "", loader = "") =>
    request<{ results: ModResult[]; total: number; offset: number }>(
      "GET",
      `/api/servers/${id}/modpacks/search?q=${encodeURIComponent(q)}&offset=${offset}` +
        `&mcVersion=${encodeURIComponent(mcVersion)}&loader=${encodeURIComponent(loader)}`
    ),
  modpackVersions: (id: string, projectId: string, mcVersion = "any", loader = "any") =>
    request<PackVersion[]>(
      "GET",
      `/api/servers/${id}/modpacks/versions?projectId=${encodeURIComponent(projectId)}` +
        `&mcVersion=${encodeURIComponent(mcVersion)}&loader=${encodeURIComponent(loader)}`
    ),
  installModpack: (
    id: string,
    body: {
      projectId: string;
      versionId?: string;
      name?: string;
      summary?: string;
      iconUrl?: string;
      alignCore?: boolean;
    }
  ) => request<Modpack>("POST", `/api/servers/${id}/modpacks`, body),
  retryModpack: (id: string, packId: string) =>
    request<Modpack>("POST", `/api/servers/${id}/modpacks/${packId}/retry`),
  deleteModpack: (id: string, packId: string) =>
    request<{ status: string }>("DELETE", `/api/servers/${id}/modpacks/${packId}`),

  modSources: () => request<string[]>("GET", "/api/mod-sources"),
  modCategories: (id: string) => request<ModCategory[]>("GET", `/api/servers/${id}/mods/categories`),
  searchMods: (id: string, source: string, q: string, category = "", offset = 0) =>
    request<{ kind: string; results: ModResult[]; total: number; offset: number }>(
      "GET",
      `/api/servers/${id}/mods/search?source=${source}&q=${encodeURIComponent(q)}&category=${encodeURIComponent(
        category
      )}&offset=${offset}`
    ),
  installMod: (
    id: string,
    body: {
      source: string;
      projectId: string;
      name: string;
      environment?: string;
      /** Files the mod into a collection instead of leaving it standalone. */
      modpackId?: string;
    }
  ) => request<Addon>("POST", `/api/servers/${id}/mods/install`, body),

  searchResourcePacks: (id: string, q: string, offset = 0) =>
    request<{ results: ModResult[]; total: number; offset: number }>(
      "GET",
      `/api/servers/${id}/resourcepacks/search?q=${encodeURIComponent(q)}&offset=${offset}`
    ),
  setResourcePack: (
    id: string,
    body: { projectId?: string; name?: string; url?: string; sha1?: string; require?: boolean }
  ) => request<Server>("POST", `/api/servers/${id}/resourcepack`, body),
  clearResourcePack: (id: string) => request<Server>("DELETE", `/api/servers/${id}/resourcepack`),

  clientPackUrl: (id: string) => `/api/servers/${id}/client-pack?token=${token.get()}`,

  importServer: (file: File) => {
    const fd = new FormData();
    fd.append("file", file);
    return request<{ server: Server; warning: string }>("POST", "/api/import", fd);
  },
  exportUrl: (id: string) => `/api/servers/${id}/export?token=${token.get()}`,

  securityLogins: () => request<SecurityLogins>("GET", "/api/security/logins"),
  unbanIP: (ip: string) =>
    request<{ status: string }>("DELETE", `/api/security/bans/${encodeURIComponent(ip)}`),
  clearLoginAttempts: (ip = "") =>
    request<{ status: string }>(
      "DELETE",
      `/api/security/attempts${ip ? `?ip=${encodeURIComponent(ip)}` : ""}`
    ),

  whitelist: () => request<WhitelistEntry[]>("GET", "/api/whitelist"),
  addWhitelist: (name: string) =>
    request<WhitelistEntry>("POST", "/api/whitelist", { name }),
  removeWhitelist: (entryId: string) =>
    request<{ status: string }>("DELETE", `/api/whitelist/${entryId}`),
  serverWhitelist: (id: string) =>
    request<{ global: WhitelistEntry[]; server: WhitelistEntry[] }>(
      "GET",
      `/api/servers/${id}/whitelist`
    ),
  addServerWhitelist: (id: string, name: string) =>
    request<WhitelistEntry>("POST", `/api/servers/${id}/whitelist`, { name }),
  removeServerWhitelist: (id: string, entryId: string) =>
    request<{ status: string }>("DELETE", `/api/servers/${id}/whitelist/${entryId}`),

  studioLLM: () =>
    request<{ providers: LLMProvider[]; autoCompactTokens: number }>("GET", "/api/studio/llm"),
  saveStudioLLM: (providers: LLMProvider[], autoCompactTokens = 0) =>
    request<{ providers: LLMProvider[]; autoCompactTokens: number }>("PUT", "/api/studio/llm", {
      providers,
      autoCompactTokens,
    }),
  studioSearch: () =>
    request<{ provider: string; baseUrl: string; hasKey: boolean }>("GET", "/api/studio/search"),
  saveStudioSearch: (body: { provider: string; baseUrl?: string; apiKey?: string }) =>
    request<{ provider: string; baseUrl: string; hasKey: boolean }>("PUT", "/api/studio/search", body),

  studioCaches: () => request<CacheStatus>("GET", "/api/studio/caches"),
  exportStudioCache: (platform: string, mcVersion: string) =>
    request<{ status: string }>("POST", "/api/studio/caches/export", { platform, mcVersion }),
  importStudioCache: (name: string) =>
    request<{ status: string }>("POST", `/api/studio/caches/${encodeURIComponent(name)}/import`),
  deleteStudioCache: (name: string) =>
    request<{ status: string }>("DELETE", `/api/studio/caches/${encodeURIComponent(name)}`),
  uploadStudioCache: (file: File) => {
    const fd = new FormData();
    fd.append("file", file);
    return request<{ status: string }>("POST", "/api/studio/caches/upload", fd);
  },
  studioCacheDownloadUrl: (name: string) =>
    `/api/studio/caches/${encodeURIComponent(name)}/download?token=${token.get()}`,

  studioMods: () => request<StudioMod[]>("GET", "/api/studio/mods"),
  createStudioMod: (body: { name: string; description: string; platform: string; mcVersion: string }) =>
    request<StudioMod>("POST", "/api/studio/mods", body),
  studioMod: (id: string) => request<{ mod: StudioMod; docs: DocSet }>("GET", `/api/studio/mods/${id}`),
  updateStudioMod: (id: string, body: { name?: string; description?: string }) =>
    request<StudioMod>("PUT", `/api/studio/mods/${id}`, body),
  deleteStudioMod: (id: string) => request<unknown>("DELETE", `/api/studio/mods/${id}`),
  studioMessages: (id: string) =>
    request<{ messages: StudioMessage[]; running: boolean; contextTokens: number }>(
      "GET",
      `/api/studio/mods/${id}/messages`
    ),
  studioChat: (id: string, text: string, model: string) =>
    request<unknown>("POST", `/api/studio/mods/${id}/chat`, { text, model }),
  studioStop: (id: string) => request<unknown>("POST", `/api/studio/mods/${id}/stop`),
  studioClear: (id: string) => request<unknown>("POST", `/api/studio/mods/${id}/clear`),
  studioCompact: (id: string, model: string) =>
    request<unknown>("POST", `/api/studio/mods/${id}/compact`, { model }),
  studioFiles: (id: string) => request<string[]>("GET", `/api/studio/mods/${id}/files`),
  studioFile: (id: string, path: string) =>
    request<{ path: string; content: string }>("GET", `/api/studio/mods/${id}/file?path=${encodeURIComponent(path)}`),
  saveStudioFile: (id: string, path: string, content: string) =>
    request<unknown>("PUT", `/api/studio/mods/${id}/file`, { path, content }),
  studioBuild: (id: string) => request<unknown>("POST", `/api/studio/mods/${id}/build`),
  studioBuilds: (id: string) => request<StudioBuild[]>("GET", `/api/studio/mods/${id}/builds`),
  studioDownloadUrl: (id: string) => `/api/studio/mods/${id}/download?token=${token.get()}`,
  studioFetchDocs: (id: string) => request<unknown>("POST", `/api/studio/mods/${id}/docs/fetch`),
  linkStudioMod: (id: string, serverId: string) =>
    request<unknown>("POST", `/api/studio/mods/${id}/links`, { serverId }),
  unlinkStudioMod: (id: string, serverId: string) =>
    request<unknown>("DELETE", `/api/studio/mods/${id}/links/${serverId}`),

  worlds: () => request<World[]>("GET", "/api/worlds"),
  createWorld: (body: unknown) => request<World>("POST", "/api/worlds", body),
  deleteWorld: (id: string) => request<unknown>("DELETE", `/api/worlds/${id}`),
};

// SSE helpers ---------------------------------------------------------------

export type PanelEvent = { type: string; ts: number; data: any };

export function subscribeEvents(onEvent: (ev: PanelEvent) => void): () => void {
  const url = `/api/events?token=${token.get()}`;
  const es = new EventSource(url);
  const types = ["status", "notification", "metric", "console", "audit", "modpack"];
  for (const t of types) {
    es.addEventListener(t, (e) => {
      try {
        onEvent({ type: t, ts: Date.now(), data: JSON.parse((e as MessageEvent).data).data });
      } catch {
        /* ignore */
      }
    });
  }
  return () => es.close();
}

export type StudioEvent = { kind: string; [k: string]: any };

export function subscribeStudio(modId: string, onEvent: (ev: StudioEvent) => void): () => void {
  const url = `/api/studio/mods/${modId}/stream?token=${token.get()}`;
  const es = new EventSource(url);
  es.onmessage = (e) => {
    try {
      onEvent(JSON.parse(e.data));
    } catch {
      /* ignore */
    }
  };
  return () => es.close();
}

export function subscribeConsole(
  serverId: string,
  onLine: (line: string) => void,
  onReset?: () => void
): () => void {
  const url = `/api/servers/${serverId}/console?token=${token.get()}`;
  const es = new EventSource(url);
  es.onmessage = (e) => {
    try {
      const parsed = JSON.parse(e.data);
      // Control messages are objects (e.g. {reset:true}); log lines are strings.
      if (parsed && typeof parsed === "object") {
        if (parsed.reset) onReset?.();
        return;
      }
      onLine(parsed);
    } catch {
      onLine(e.data);
    }
  };
  return () => es.close();
}
