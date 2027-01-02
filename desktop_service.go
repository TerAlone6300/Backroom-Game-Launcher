package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// LauncherHTTPService exposes the existing launcher operations through a
// local Wails service route. It is only reachable inside the desktop WebView.
type LauncherHTTPService struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	running bool
}

func NewLauncherHTTPService() *LauncherHTTPService {
	return &LauncherHTTPService{}
}

func (s *LauncherHTTPService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	switch strings.TrimPrefix(r.URL.Path, "/") {
	case "status":
		s.status(w, r)
	case "start":
		s.start(w, r)
	case "stop":
		s.stop(w, r)
	case "command":
		s.command(w, r)
	case "download":
		s.download(w, r)
	case "install":
		s.install(w, r)
	case "settings":
		s.settings(w, r)
	case "logs":
		s.logs(w, r)
	case "open":
		s.open(w, r)
	default:
		http.NotFound(w, r)
	}
}

func writeJSON(w http.ResponseWriter, value any) {
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error, code int) {
	w.WriteHeader(code)
	writeJSON(w, map[string]string{"error": err.Error()})
}

func (s *LauncherHTTPService) status(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, fmt.Errorf("method not allowed"), http.StatusMethodNotAllowed)
		return
	}
	cfg, err := loadConfig()
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	dir, err := configDir()
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	java, javaOK := detectJava(cfg.JavaPath)
	jar, jarErr := resolveJar(cfg, dir)
	s.mu.Lock()
	running := s.running
	s.mu.Unlock()
	writeJSON(w, map[string]any{
		"java": java, "javaVersion": javaVersion(java), "javaAvailable": javaOK,
		"jar": jar, "jarAvailable": jarErr == nil, "memoryMB": cfg.MemoryMB,
		"version": version, "serverPort": cfg.ServerPort, "language": cfg.Language,
		"jarTag": cfg.JarTag, "jvmArgs": cfg.JvmArgs, "javaPath": cfg.JavaPath, "host": cfg.Host, "running": running,
	})
}

func (s *LauncherHTTPService) start(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, fmt.Errorf("method not allowed"), http.StatusMethodNotAllowed)
		return
	}
	var input struct { Mode string `json:"mode"` }
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, err, http.StatusBadRequest)
		return
	}
	if input.Mode != "game" && input.Mode != "server" {
		writeError(w, fmt.Errorf("invalid launch mode"), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		writeError(w, fmt.Errorf("a process is already running"), http.StatusConflict)
		return
	}
	cfg, err := loadConfig()
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	dir, err := configDir()
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	java, ok := detectJava(cfg.JavaPath)
	if !ok {
		writeError(w, fmt.Errorf("Java runtime not found. Install Java first."), http.StatusPreconditionFailed)
		return
	}
	jar, err := resolveJar(cfg, dir)
	if err != nil {
		writeError(w, fmt.Errorf("Backrooms JAR not found. Download the game first."), http.StatusPreconditionFailed)
		return
	}
	args := []string{"-Xms256M", fmt.Sprintf("-Xmx%dM", cfg.MemoryMB)}
	args = append(args, cfg.JvmArgs...)
	home := gameHomeFor(jar)
	args = append(args, gameJvmFlags(home)...)
	args = append(args, "-jar", jar)
	if input.Mode == "server" {
		args = append(args, "server", fmt.Sprint(cfg.ServerPort))
	} else if cfg.Host != "" {
		args = append(args, cfg.Host)
	}
	cmd := exec.Command(java, args...)
	cmd.Dir = filepath.Dir(jar)
	cmd.Env = gameEnv(home)
	logPath := filepath.Join(dir, "logs", "latest.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		logFile.Close()
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	if err := cmd.Start(); err != nil {
		stdin.Close()
		logFile.Close()
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	s.cmd, s.stdin, s.running = cmd, stdin, true
	go func() {
		_ = cmd.Wait()
		_ = stdin.Close()
		_ = logFile.Close()
		s.mu.Lock()
		s.cmd, s.stdin, s.running = nil, nil, false
		s.mu.Unlock()
	}()
	writeJSON(w, map[string]any{"ok": true, "pid": cmd.Process.Pid})
}

func (s *LauncherHTTPService) stop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, fmt.Errorf("method not allowed"), http.StatusMethodNotAllowed)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || s.cmd == nil || s.cmd.Process == nil {
		writeError(w, fmt.Errorf("no process is running"), http.StatusConflict)
		return
	}
	if err := s.cmd.Process.Kill(); err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *LauncherHTTPService) command(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, fmt.Errorf("method not allowed"), http.StatusMethodNotAllowed)
		return
	}
	var input struct { Command string `json:"command"` }
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, err, http.StatusBadRequest)
		return
	}
	input.Command = strings.TrimSpace(input.Command)
	if input.Command == "" || strings.ContainsAny(input.Command, "\r\n") {
		writeError(w, fmt.Errorf("invalid command"), http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running || s.stdin == nil {
		writeError(w, fmt.Errorf("server is not running"), http.StatusConflict)
		return
	}
	if _, err := io.WriteString(s.stdin, input.Command+"\n"); err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *LauncherHTTPService) download(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, fmt.Errorf("method not allowed"), http.StatusMethodNotAllowed)
		return
	}
	cfg, err := loadConfig()
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	res, err := installGame(&cfg, nil)
	if err != nil {
		writeError(w, err, http.StatusBadGateway)
		return
	}
	if err := saveConfig(cfg); err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"path": res.Path, "tag": res.Tag, "updated": res.Updated, "note": res.Note})
}

func (s *LauncherHTTPService) install(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, fmt.Errorf("method not allowed"), http.StatusMethodNotAllowed)
		return
	}
	if cfg, err := loadConfig(); err == nil {
		if java, ok := detectJava(cfg.JavaPath); ok {
			writeJSON(w, map[string]string{"java": java, "version": javaVersion(java)})
			return
		}
	}
	dir, err := configDir()
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	bin, err := installJRE(filepath.Join(dir, "runtime"), nil)
	if err != nil {
		writeError(w, err, http.StatusBadGateway)
		return
	}
	cfg, err := loadConfig()
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	cfg.JavaPath = bin
	if err := saveConfig(cfg); err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"java": bin, "version": javaVersion(bin)})
}

func (s *LauncherHTTPService) settings(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPut {
		writeError(w, fmt.Errorf("method not allowed"), http.StatusMethodNotAllowed)
		return
	}
	cfg, err := loadConfig()
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	var input struct {
		MemoryMB int `json:"memoryMB"`
		ServerPort int `json:"serverPort"`
		Host *string `json:"host"`
		JavaPath *string `json:"javaPath"`
		JvmArgs []string `json:"jvmArgs"`
		Language string `json:"language"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, err, http.StatusBadRequest)
		return
	}
	if input.MemoryMB != 0 { cfg.MemoryMB = input.MemoryMB }
	if input.ServerPort != 0 { cfg.ServerPort = input.ServerPort }
	if input.Host != nil { cfg.Host = strings.TrimSpace(*input.Host) }
	if input.JavaPath != nil { cfg.JavaPath = strings.TrimSpace(*input.JavaPath) }
	if input.JvmArgs != nil { cfg.JvmArgs = input.JvmArgs }
	if input.Language == "vi" || input.Language == "en" { cfg.Language = input.Language }
	cfg = sanitize(cfg)
	if err := saveConfig(cfg); err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "memoryMB": cfg.MemoryMB, "serverPort": cfg.ServerPort})
}

// open shows one of the launcher's own folders in the system file manager.
// The target is a fixed name, never a path from the page.
func (s *LauncherHTTPService) open(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, fmt.Errorf("method not allowed"), http.StatusMethodNotAllowed)
		return
	}
	var input struct{ Target string `json:"target"` }
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeError(w, err, http.StatusBadRequest)
		return
	}
	var dir string
	var err error
	switch input.Target {
	case "game":
		dir, err = gameDir()
	case "logs":
		dir, err = configDir()
		dir = filepath.Join(dir, "logs")
	default:
		writeError(w, fmt.Errorf("unknown folder"), http.StatusBadRequest)
		return
	}
	if err == nil {
		err = os.MkdirAll(dir, 0o755)
	}
	if err == nil {
		opener := "xdg-open"
		switch runtime.GOOS {
		case "windows":
			opener = "explorer"
		case "darwin":
			opener = "open"
		}
		cmd := exec.Command(opener, dir)
		if err = cmd.Start(); err == nil {
			go func() { _ = cmd.Wait() }()
		}
	}
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *LauncherHTTPService) logs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, fmt.Errorf("method not allowed"), http.StatusMethodNotAllowed)
		return
	}
	dir, err := configDir()
	if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	data, err := os.ReadFile(filepath.Join(dir, "logs", "latest.log"))
	if os.IsNotExist(err) { data = nil } else if err != nil {
		writeError(w, err, http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]string{"content": string(data)})
}

func (s *LauncherHTTPService) ServiceShutdown() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cmd != nil && s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	return nil
}
