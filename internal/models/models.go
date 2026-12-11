package models

import "time"

// Loader kinds supported by the panel.
const (
	LoaderVanilla = "vanilla"
	LoaderPaper   = "paper"
	LoaderFabric  = "fabric"
	LoaderForge   = "forge"
	LoaderPurpur  = "purpur"
)

// Server status values reported by the runner.
const (
	StatusStopped  = "stopped"
	StatusStarting = "starting"
	StatusRunning  = "running"
	StatusStopping = "stopping"
	StatusCrashed  = "crashed"
)

// Server is a configured Minecraft server instance.
type Server struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Loader        string            `json:"loader"`
	MCVersion     string            `json:"mcVersion"`
	LoaderVersion string            `json:"loaderVersion"`
	Port          int               `json:"port"`
	MemoryMB      int               `json:"memoryMb"`
	JVMArgs       string            `json:"jvmArgs"`
	WorldID       *string           `json:"worldId"`
	CoreJar       string            `json:"coreJar"`
	Properties    map[string]string `json:"properties"`
	AutoRestart   bool              `json:"autoRestart"`
	CreatedAt     time.Time         `json:"createdAt"`
	UpdatedAt     time.Time         `json:"updatedAt"`

	// Runtime fields, not persisted.
	Status string         `json:"status"`
	Metric *RuntimeMetric `json:"metric,omitempty"`
}

// RuntimeMetric holds live process statistics for a running server.
type RuntimeMetric struct {
	PID        int     `json:"pid"`
	MemoryMB   float64 `json:"memoryMb"`
	CPUPercent float64 `json:"cpuPercent"`
	UptimeSec  int64   `json:"uptimeSec"`
	Players    int     `json:"players"`
}

// World is an entry in the world registry.
type World struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	MCVersion string    `json:"mcVersion"`
	Source    string    `json:"source"` // upload, download, generated, cloned
	Seed      string    `json:"seed"`
	SizeBytes int64     `json:"sizeBytes"`
	Notes     string    `json:"notes"`
	CreatedAt time.Time `json:"createdAt"`
}

// Addon is a mod or plugin attached to a server. ModpackID is empty for
// individually installed add-ons and otherwise names the collection the add-on
// came in with.
type Addon struct {
	ID          string    `json:"id"`
	ServerID    string    `json:"serverId"`
	ModpackID   string    `json:"modpackId"`
	Name        string    `json:"name"`
	Filename    string    `json:"filename"`
	Kind        string    `json:"kind"` // mod | plugin | datapack
	SourceURL   string    `json:"sourceUrl"`
	Environment string    `json:"environment"` // client+server | server | "" (unknown)
	Enabled     bool      `json:"enabled"`
	SizeBytes   int64     `json:"sizeBytes"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Modpack install states.
const (
	PackInstalling = "installing"
	PackReady      = "ready"
	PackFailed     = "failed"
)

// Modpack is a Modrinth modpack installed on a server: a named collection of
// add-ons plus the config/override files that came with it. Several packs can
// live on one server side by side, and each keeps its own add-on list so the
// mods it brought stay editable and separate from individually installed ones.
type Modpack struct {
	ID            string    `json:"id"`
	ServerID      string    `json:"serverId"`
	Name          string    `json:"name"`
	Source        string    `json:"source"` // modrinth
	ProjectID     string    `json:"projectId"`
	VersionID     string    `json:"versionId"`
	VersionName   string    `json:"versionName"`
	Summary       string    `json:"summary"`
	IconURL       string    `json:"iconUrl"`
	MCVersion     string    `json:"mcVersion"`
	Loader        string    `json:"loader"`
	LoaderVersion string    `json:"loaderVersion"`
	Status        string    `json:"status"` // installing | ready | failed
	Error         string    `json:"error"`
	Progress      int       `json:"progress"`
	Total         int       `json:"total"`
	Files         []string  `json:"files"` // non-addon files, relative to the server dir
	CreatedAt     time.Time `json:"createdAt"`
}

// LoginAttempt is a single recorded failed login attempt.
type LoginAttempt struct {
	ID       int64     `json:"id"`
	IP       string    `json:"ip"`
	Username string    `json:"username"`
	TS       time.Time `json:"ts"`
}

// LoginAttemptSummary aggregates failed attempts per IP for the admin view.
type LoginAttemptSummary struct {
	IP          string     `json:"ip"`
	Count       int        `json:"count"`
	LastTS      time.Time  `json:"lastTs"`
	Usernames   []string   `json:"usernames"`
	BannedUntil *time.Time `json:"bannedUntil,omitempty"`
}

// IPBan blocks an address from the login endpoint until it expires.
type IPBan struct {
	IP        string    `json:"ip"`
	BannedAt  time.Time `json:"bannedAt"`
	ExpiresAt time.Time `json:"expiresAt"`
	Reason    string    `json:"reason"`
}

// WhitelistEntry is a player on the panel-managed whitelist. ServerID is empty
// for the global list, which is applied to every server.
type WhitelistEntry struct {
	ID        string    `json:"id"`
	ServerID  string    `json:"serverId"`
	Name      string    `json:"name"`
	UUID      string    `json:"uuid"`
	CreatedAt time.Time `json:"createdAt"`
}

// StudioMod is an agent-built mod/plugin project in the Mod Studio library.
type StudioMod struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Platform    string    `json:"platform"` // neoforge | forge | fabric | paper
	MCVersion   string    `json:"mcVersion"`
	Status      string    `json:"status"` // draft | released
	JarPath     string    `json:"jarPath"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`

	// Runtime fields, not persisted.
	Running  bool     `json:"running"`  // an agent run is in progress
	Building bool     `json:"building"` // a sandbox build is in progress
	Links    []string `json:"links,omitempty"`
}

// ChatBlock is one piece of a studio chat message. Type is one of:
// text, reasoning, tool_call, tool_result, summary.
type ChatBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
	ID   string `json:"id,omitempty"`   // tool call id
	Name string `json:"name,omitempty"` // tool name
	Args string `json:"args,omitempty"` // tool arguments, JSON string
}

// StudioMessage is a persisted chat message (user, assistant or tool role).
type StudioMessage struct {
	ID     int64       `json:"id"`
	ModID  string      `json:"modId"`
	Role   string      `json:"role"` // user | assistant | tool
	Blocks []ChatBlock `json:"blocks"`
	TS     time.Time   `json:"ts"`
}

// StudioBuild is one recorded build attempt.
type StudioBuild struct {
	ID      int64     `json:"id"`
	ModID   string    `json:"modId"`
	OK      bool      `json:"ok"`
	Log     string    `json:"log"`
	JarPath string    `json:"jarPath"`
	TS      time.Time `json:"ts"`
}

// DocSet describes an indexed documentation bundle for a platform+version.
type DocSet struct {
	Platform string `json:"platform"`
	Version  string `json:"version"`
	Pages    int    `json:"pages"`
}

// AuditEntry is a single audit-log record.
type AuditEntry struct {
	ID      int64          `json:"id"`
	TS      time.Time      `json:"ts"`
	Actor   string         `json:"actor"`
	Action  string         `json:"action"`
	Target  string         `json:"target"`
	Details map[string]any `json:"details"`
}
