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

// Addon is a mod or plugin attached to a server.
type Addon struct {
	ID          string    `json:"id"`
	ServerID    string    `json:"serverId"`
	Name        string    `json:"name"`
	Filename    string    `json:"filename"`
	Kind        string    `json:"kind"` // mod | plugin | datapack
	SourceURL   string    `json:"sourceUrl"`
	Environment string    `json:"environment"` // client+server | server | "" (unknown)
	Enabled     bool      `json:"enabled"`
	SizeBytes   int64     `json:"sizeBytes"`
	CreatedAt   time.Time `json:"createdAt"`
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

// AuditEntry is a single audit-log record.
type AuditEntry struct {
	ID      int64          `json:"id"`
	TS      time.Time      `json:"ts"`
	Actor   string         `json:"actor"`
	Action  string         `json:"action"`
	Target  string         `json:"target"`
	Details map[string]any `json:"details"`
}
