package runner

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"mc-server-panel/internal/events"
	"mc-server-panel/internal/models"
)

const ringSize = 500

// Manager owns all running server processes.
type Manager struct {
	javaBin    string
	bus        *events.Bus
	mu         sync.RWMutex
	procs      map[string]*process
	lastLogs   map[string][]logLine // retained console of the most recent run per server
	lastStatus map[string]string    // terminal status of the most recent run (stopped/crashed)
}

func NewManager(javaBin string, bus *events.Bus) *Manager {
	return &Manager{
		javaBin:    javaBin,
		bus:        bus,
		procs:      map[string]*process{},
		lastLogs:   map[string][]logLine{},
		lastStatus: map[string]string{},
	}
}

// process tracks one running server.
type process struct {
	id        string
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	startedAt time.Time

	mu       sync.Mutex
	status   string
	ring     []logLine
	players  int
	subs     map[int]chan logLine
	nextSub  int
	readDone chan struct{} // closed when stdout has been fully drained

	lastCPUTotal float64
	lastSample   time.Time
}

type logLine struct {
	TS   int64  `json:"ts"`
	Text string `json:"text"`
}

var (
	doneRe  = regexp.MustCompile(`Done \([0-9.]+s\)!`)
	joinRe  = regexp.MustCompile(`(\w+) joined the game`)
	leaveRe = regexp.MustCompile(`(\w+) left the game`)
)

// Status returns the current status of a server (stopped if not running).
func (m *Manager) Status(id string) string {
	m.mu.RLock()
	p, ok := m.procs[id]
	last := m.lastStatus[id]
	m.mu.RUnlock()
	if !ok {
		if last != "" {
			return last // keep "crashed" visible after the process is gone
		}
		return models.StatusStopped
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.status
}

// IsRunning reports whether the server has a live process.
func (m *Manager) IsRunning(id string) bool {
	s := m.Status(id)
	return s == models.StatusRunning || s == models.StatusStarting || s == models.StatusStopping
}

// Metric returns live process statistics, or nil if not running.
func (m *Manager) Metric(id string) *models.RuntimeMetric {
	m.mu.RLock()
	p, ok := m.procs[id]
	m.mu.RUnlock()
	if !ok || p.cmd.Process == nil {
		return nil
	}
	pid := p.cmd.Process.Pid
	p.mu.Lock()
	players := p.players
	uptime := int64(time.Since(p.startedAt).Seconds())
	p.mu.Unlock()
	mem, cpu := p.sampleProc(pid)
	return &models.RuntimeMetric{PID: pid, MemoryMB: mem, CPUPercent: cpu, UptimeSec: uptime, Players: players}
}

// StartSpec describes how to launch a server.
type StartSpec struct {
	ID       string
	WorkDir  string
	CoreJar  string // "name.jar" or "@argfile.txt"
	MemoryMB int
	JVMArgs  string
}

// Start launches a server process. Returns an error if it is already running.
func (m *Manager) Start(spec StartSpec) error {
	m.mu.Lock()
	if _, ok := m.procs[spec.ID]; ok {
		m.mu.Unlock()
		return fmt.Errorf("server already running")
	}
	m.mu.Unlock()

	// Bootstrap files Minecraft expects.
	_ = os.WriteFile(filepath.Join(spec.WorkDir, "eula.txt"), []byte("eula=true\n"), 0o644)

	args := []string{}
	mem := spec.MemoryMB
	if mem <= 0 {
		mem = 2048
	}
	args = append(args, fmt.Sprintf("-Xms%dM", mem/2+256), fmt.Sprintf("-Xmx%dM", mem))
	if extra := strings.Fields(spec.JVMArgs); len(extra) > 0 {
		args = append(args, extra...)
	}
	if strings.HasPrefix(spec.CoreJar, "@") {
		args = append(args, spec.CoreJar)
	} else {
		args = append(args, "-jar", spec.CoreJar)
	}
	args = append(args, "nogui")

	cmd := exec.Command(m.javaBin, args...)
	cmd.Dir = spec.WorkDir
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout // merge

	p := &process{
		id: spec.ID, cmd: cmd, stdin: stdin, startedAt: time.Now(),
		status: models.StatusStarting, subs: map[int]chan logLine{},
		readDone: make(chan struct{}),
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	m.mu.Lock()
	m.procs[spec.ID] = p
	delete(m.lastLogs, spec.ID)   // a fresh run supersedes the previous run's logs
	delete(m.lastStatus, spec.ID) // and clears any prior crashed/stopped state
	m.mu.Unlock()
	m.setStatus(p, models.StatusStarting)

	go m.readLoop(p, stdout)
	go m.waitLoop(p)
	return nil
}

func (m *Manager) readLoop(p *process, stdout io.Reader) {
	defer close(p.readDone)
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		text := sc.Text()
		ll := logLine{TS: time.Now().UnixMilli(), Text: text}

		p.mu.Lock()
		p.ring = append(p.ring, ll)
		if len(p.ring) > ringSize {
			p.ring = p.ring[len(p.ring)-ringSize:]
		}
		if doneRe.MatchString(text) {
			p.status = models.StatusRunning
			m.bus.Publish("status", map[string]any{"serverId": p.id, "status": models.StatusRunning})
			m.bus.Publish("notification", map[string]any{"level": "success", "title": "Server running", "serverId": p.id})
		}
		if joinRe.MatchString(text) {
			p.players++
		}
		if leaveRe.MatchString(text) && p.players > 0 {
			p.players--
		}
		for _, ch := range p.subs {
			select {
			case ch <- ll:
			default:
			}
		}
		p.mu.Unlock()

		m.bus.Publish("console", map[string]any{"serverId": p.id, "line": ll})
	}
}

func (m *Manager) waitLoop(p *process) {
	err := p.cmd.Wait()
	// Ensure all output (including a crash stack trace) has been captured before
	// we tear the process down, so the retained logs are complete.
	select {
	case <-p.readDone:
	case <-time.After(3 * time.Second):
	}

	p.mu.Lock()
	wasStopping := p.status == models.StatusStopping
	retained := append([]logLine(nil), p.ring...)
	p.mu.Unlock()

	final := models.StatusStopped
	if err != nil && !wasStopping {
		final = models.StatusCrashed
	}

	m.mu.Lock()
	delete(m.procs, p.id)
	// Keep the last run's console and terminal status so the UI can still show
	// why it stopped/crashed even after a page reload.
	m.lastLogs[p.id] = retained
	m.lastStatus[p.id] = final
	m.mu.Unlock()

	m.bus.Publish("status", map[string]any{"serverId": p.id, "status": final})
	level := "info"
	title := "Server stopped"
	if final == models.StatusCrashed {
		level, title = "error", "Server crashed"
	}
	m.bus.Publish("notification", map[string]any{"level": level, "title": title, "serverId": p.id})

	p.mu.Lock()
	for _, ch := range p.subs {
		close(ch)
	}
	p.subs = map[int]chan logLine{}
	p.mu.Unlock()
}

func (m *Manager) setStatus(p *process, s string) {
	p.mu.Lock()
	p.status = s
	p.mu.Unlock()
	m.bus.Publish("status", map[string]any{"serverId": p.id, "status": s})
}

// SendCommand writes a console command to a running server.
func (m *Manager) SendCommand(id, command string) error {
	m.mu.RLock()
	p, ok := m.procs[id]
	m.mu.RUnlock()
	if !ok {
		return fmt.Errorf("server not running")
	}
	_, err := io.WriteString(p.stdin, command+"\n")
	return err
}

// Stop gracefully stops a server, escalating to kill after a timeout.
func (m *Manager) Stop(id string) error {
	m.mu.RLock()
	p, ok := m.procs[id]
	m.mu.RUnlock()
	if !ok {
		return fmt.Errorf("server not running")
	}
	m.setStatus(p, models.StatusStopping)
	_, _ = io.WriteString(p.stdin, "stop\n")

	done := make(chan struct{})
	go func() { p.cmd.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		_ = p.cmd.Process.Kill()
	}
	return nil
}

// StopAll terminates every running server (used on shutdown).
func (m *Manager) StopAll() {
	m.mu.RLock()
	ids := make([]string, 0, len(m.procs))
	for id := range m.procs {
		ids = append(ids, id)
	}
	m.mu.RUnlock()
	for _, id := range ids {
		_ = m.Stop(id)
	}
}

// Tail returns the buffered log lines for a running server.
func (m *Manager) Tail(id string) []string {
	m.mu.RLock()
	p, ok := m.procs[id]
	m.mu.RUnlock()
	if !ok {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, len(p.ring))
	for i, l := range p.ring {
		out[i] = l.Text
	}
	return out
}

// Subscribe streams console lines for a server. The returned channel is nil if
// the server is not running, in which case the backlog holds the retained logs
// of the most recent run (so a crash trace stays visible). Cancel via ctx.
func (m *Manager) Subscribe(ctx context.Context, id string) (<-chan string, []string) {
	m.mu.RLock()
	p, ok := m.procs[id]
	last := m.lastLogs[id]
	m.mu.RUnlock()
	if !ok {
		backlog := make([]string, len(last))
		for i, l := range last {
			backlog[i] = l.Text
		}
		return nil, backlog
	}
	out := make(chan string, 64)
	p.mu.Lock()
	backlog := make([]string, len(p.ring))
	for i, l := range p.ring {
		backlog[i] = l.Text
	}
	sub := make(chan logLine, 128)
	id2 := p.nextSub
	p.nextSub++
	p.subs[id2] = sub
	p.mu.Unlock()

	go func() {
		defer func() {
			p.mu.Lock()
			delete(p.subs, id2)
			p.mu.Unlock()
			close(out)
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case ll, ok := <-sub:
				if !ok {
					return
				}
				select {
				case out <- ll.Text:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, backlog
}

// sampleProc reads RSS and computes CPU% from /proc.
func (p *process) sampleProc(pid int) (memMB, cpuPct float64) {
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/statm", pid)); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 2 {
			if rssPages, err := strconv.ParseInt(fields[1], 10, 64); err == nil {
				memMB = float64(rssPages*int64(os.Getpagesize())) / (1024 * 1024)
			}
		}
	}
	if data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 15 {
			utime, _ := strconv.ParseFloat(fields[13], 64)
			stime, _ := strconv.ParseFloat(fields[14], 64)
			total := (utime + stime) / 100.0 // assume 100 Hz
			now := time.Now()
			p.mu.Lock()
			if !p.lastSample.IsZero() {
				dt := now.Sub(p.lastSample).Seconds()
				if dt > 0 {
					cpuPct = (total - p.lastCPUTotal) / dt * 100
				}
			}
			p.lastCPUTotal = total
			p.lastSample = now
			p.mu.Unlock()
		}
	}
	if cpuPct < 0 {
		cpuPct = 0
	}
	return
}
