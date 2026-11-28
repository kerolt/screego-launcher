package core

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const maxLogChars = 200 * 1024

type StartOptions struct {
	Binary     string
	ExternalIP string
	ConfigFile string
}

type StopOptions struct {
	Silent bool
}

type ServerEmit func(channel string, payload any)

// ServerManager spawns/stops `screego serve` and keeps a bounded ring buffer
// of its output so the UI can show logs without external files.
type ServerManager struct {
	runtime RuntimePaths
	emit    ServerEmit

	mu              sync.Mutex
	cmd             *exec.Cmd
	running         bool
	exitCh          chan struct{}
	logBuffer       string
	lastExit        *LastExit
	url             *string
	intentionalStop bool
}

func NewServerManager(runtime RuntimePaths, emit ServerEmit) *ServerManager {
	if emit == nil {
		emit = func(string, any) {}
	}
	return &ServerManager{runtime: runtime, emit: emit}
}

func (m *ServerManager) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

func (m *ServerManager) appendLog(chunk string) {
	m.mu.Lock()
	m.logBuffer += chunk
	if len(m.logBuffer) > maxLogChars {
		m.logBuffer = m.logBuffer[len(m.logBuffer)-maxLogChars:]
	}
	m.mu.Unlock()
	m.emit(EventServerLog, chunk)
}

type logWriter struct {
	m *ServerManager
}

func (w logWriter) Write(p []byte) (int, error) {
	w.m.appendLog(string(p))
	return len(p), nil
}

// Start applies the selected NIC, starts the server, and returns the LAN URL.
func (m *ServerManager) Start(options StartOptions) (StartResult, error) {
	if m.IsRunning() {
		return StartResult{}, errors.New("server is already running")
	}

	// Persist the chosen NIC into the managed config, then materialize an
	// effective config next to the kernel binary: screego only auto-loads
	// config files that live beside the executable (or in a few fixed OS
	// locations), so we run it with cwd = the kernel's directory where a
	// freshly written `screego.config` waits.
	if _, err := SetExternalIP(options.ConfigFile, options.ExternalIP); err != nil {
		return StartResult{}, err
	}
	effectiveConfig := filepath.Join(filepath.Dir(options.Binary), "screego.config")
	data, err := os.ReadFile(options.ConfigFile)
	if err != nil {
		return StartResult{}, err
	}
	if err := os.WriteFile(effectiveConfig, data, 0o600); err != nil {
		return StartResult{}, err
	}

	conf := ParseConfig(effectiveConfig)
	port := ParsePort(conf["SCREEGO_SERVER_ADDRESS"], 5050)
	scheme := "http"
	if conf["SCREEGO_SERVER_TLS"] == "true" {
		scheme = "https"
	}

	m.mu.Lock()
	m.intentionalStop = false
	m.lastExit = nil
	m.url = nil
	m.mu.Unlock()
	m.appendLog(fmt.Sprintf("\n[launcher] starting %s serve\n[launcher] config: %s\n", options.Binary, effectiveConfig))

	// screego's env vars win over the config file; strip any SCREEGO_* that
	// leak in from the user's shell so the file is the single source of truth.
	cmd := exec.Command(options.Binary, "serve")
	cmd.Dir = filepath.Dir(options.Binary)
	cmd.Env = filteredEnv()
	cmd.Stdout = logWriter{m}
	cmd.Stderr = logWriter{m}
	if err := cmd.Start(); err != nil {
		m.appendLog("[launcher] failed to spawn: " + err.Error() + "\n")
		m.emitState()
		return StartResult{}, err
	}

	exitCh := make(chan struct{})
	m.mu.Lock()
	m.cmd = cmd
	m.running = true
	m.exitCh = exitCh
	m.mu.Unlock()

	go m.wait(cmd, exitCh)

	if err := m.waitForPort(port, options.ExternalIP, 8*time.Second, exitCh); err != nil {
		return StartResult{}, err
	}

	url := fmt.Sprintf("%s://%s:%d", scheme, options.ExternalIP, port)
	m.mu.Lock()
	m.url = &url
	m.mu.Unlock()
	m.emitState()
	return StartResult{URL: url, Port: port, Scheme: scheme}, nil
}

func (m *ServerManager) wait(cmd *exec.Cmd, exitCh chan struct{}) {
	_ = cmd.Wait()
	code, signal := processExitStatus(cmd.ProcessState)

	m.mu.Lock()
	m.lastExit = &LastExit{
		Code:        code,
		Signal:      signal,
		Intentional: m.intentionalStop,
		At:          time.Now().UnixMilli(),
	}
	m.cmd = nil
	m.running = false
	m.url = nil
	m.exitCh = nil
	m.mu.Unlock()

	close(exitCh)
	m.appendLog(fmt.Sprintf("[launcher] screego exited (code=%s, signal=%s)\n", formatIntPtr(code), formatStringPtr(signal)))
	m.emitState()
}

// waitForPort polls until the HTTP server answers or the process dies.
func (m *ServerManager) waitForPort(port int, host string, timeout time.Duration, exitCh <-chan struct{}) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	for time.Now().Before(deadline) {
		select {
		case <-exitCh:
			return m.immediateExitError()
		default:
		}
		resp, err := client.Get(fmt.Sprintf("http://%s:%d/", host, port))
		if err == nil {
			_ = resp.Body.Close()
			return nil // any HTTP response means the server is up
		}
		select {
		case <-exitCh:
			return m.immediateExitError()
		case <-time.After(400 * time.Millisecond):
		}
	}
	return errors.New("screego did not start listening within 8s; check the log")
}

func (m *ServerManager) immediateExitError() error {
	m.mu.Lock()
	code := "null"
	if m.lastExit != nil && m.lastExit.Code != nil {
		code = strconv.Itoa(*m.lastExit.Code)
	}
	m.mu.Unlock()
	return fmt.Errorf("screego exited immediately (code=%s); check the log", code)
}

// Stop sends SIGTERM and escalates to SIGKILL after four seconds.
func (m *ServerManager) Stop(options StopOptions) error {
	m.mu.Lock()
	if !m.running || m.cmd == nil || m.cmd.Process == nil {
		m.mu.Unlock()
		return nil
	}
	m.intentionalStop = true
	cmd := m.cmd
	exitCh := m.exitCh
	m.mu.Unlock()

	if !options.Silent {
		m.appendLog("[launcher] stopping screego...\n")
	}
	if runtime.GOOS == "windows" {
		_ = cmd.Process.Kill()
	} else {
		_ = cmd.Process.Signal(syscall.SIGTERM)
	}
	if exitCh != nil {
		select {
		case <-exitCh:
		case <-time.After(4 * time.Second):
			_ = cmd.Process.Kill()
		}
	}
	m.emitState()
	return nil
}

func (m *ServerManager) State() ServerState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return ServerState{Running: m.running, URL: m.url, LastExit: m.lastExit}
}

func (m *ServerManager) Logs() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.logBuffer
}

func (m *ServerManager) emitState() {
	m.emit(EventServerState, m.State())
}

func (m *ServerManager) Dispose() {
	_ = m.Stop(StopOptions{Silent: true})
}

func filteredEnv() []string {
	env := os.Environ()
	result := make([]string, 0, len(env))
	for _, entry := range env {
		key := entry
		if idx := strings.IndexByte(entry, '='); idx >= 0 {
			key = entry[:idx]
		}
		if strings.HasPrefix(key, "SCREEGO_") {
			continue
		}
		result = append(result, entry)
	}
	return result
}

// processExitStatus mirrors Node's exit event (code=null, signal="SIGTERM")
// for signal-terminated processes.
func processExitStatus(state *os.ProcessState) (*int, *string) {
	if state == nil {
		return nil, nil
	}
	code := state.ExitCode()
	if code >= 0 {
		return &code, nil
	}
	signal := "unknown"
	text := state.String()
	if idx := strings.Index(text, "signal: "); idx >= 0 {
		signal = text[idx+len("signal: "):]
	}
	if name, ok := goSignalNames[signal]; ok {
		signal = name
	}
	return nil, &signal
}

var goSignalNames = map[string]string{
	"terminated":  "SIGTERM",
	"killed":      "SIGKILL",
	"interrupt":   "SIGINT",
	"hangup":      "SIGHUP",
	"quit":        "SIGQUIT",
	"aborted":     "SIGABRT",
	"broken pipe": "SIGPIPE",
}

func formatIntPtr(value *int) string {
	if value == nil {
		return "null"
	}
	return strconv.Itoa(*value)
}

func formatStringPtr(value *string) string {
	if value == nil {
		return "null"
	}
	return *value
}
