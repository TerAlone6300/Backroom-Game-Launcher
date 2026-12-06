package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// DiscordClientID is the Application ID from https://discord.com/developers/applications
// Create an app → OAuth2/General → copy Application ID.
// BACKROOMS_DISCORD_CLIENT_ID is preferred; the old variable remains supported.
var DiscordClientID = envOr("BACKROOMS_DISCORD_CLIENT_ID", envOr("LIMINAL_DISCORD_CLIENT_ID", "0"))

const (
	rpcOpcodeHandshake = 0
	rpcOpcodeFrame     = 1
	rpcOpcodeClose     = 2
)

type discordRPC struct {
	mu   sync.Mutex
	conn net.Conn
	on   bool
}

var rpc = &discordRPC{}

type rpcActivity struct {
	Details    string         `json:"details,omitempty"`
	State      string         `json:"state,omitempty"`
	Timestamps *rpcTimestamps `json:"timestamps,omitempty"`
	Assets     *rpcAssets     `json:"assets,omitempty"`
	Buttons    []rpcButton    `json:"buttons,omitempty"`
	Instance   bool           `json:"instance"`
}

type rpcTimestamps struct {
	Start int64 `json:"start,omitempty"`
}

type rpcAssets struct {
	LargeImage string `json:"large_image,omitempty"`
	LargeText  string `json:"large_text,omitempty"`
	SmallImage string `json:"small_image,omitempty"`
	SmallText  string `json:"small_text,omitempty"`
}

type rpcButton struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// StartDiscordRPC connects to the local Discord client. No-op-friendly: returns
// error if Discord is closed or client id is unset. Safe to call more than once.
func StartDiscordRPC() error {
	if DiscordClientID == "" || DiscordClientID == "0" {
		return fmt.Errorf("discord client id not set (LIMINAL_DISCORD_CLIENT_ID or DiscordClientID)")
	}
	rpc.mu.Lock()
	defer rpc.mu.Unlock()
	if rpc.conn != nil {
		return nil
	}
	conn, err := dialDiscordIPC()
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	rpc.conn = conn
	if err := rpc.handshake(); err != nil {
		_ = conn.Close()
		rpc.conn = nil
		return err
	}
	_ = conn.SetDeadline(time.Time{})
	rpc.on = true
	return nil
}

// StopDiscordRPC clears presence and closes the IPC socket.
func StopDiscordRPC() {
	rpc.mu.Lock()
	defer rpc.mu.Unlock()
	if rpc.conn == nil {
		return
	}
	_ = rpc.setActivityLocked(nil)
	_ = rpc.writeFrame(rpcOpcodeClose, []byte(`{}`))
	_ = rpc.conn.Close()
	rpc.conn = nil
	rpc.on = false
}

// SetDiscordPlaying shows client presence for a selected build.
func SetDiscordPlaying(version, host string) {
	details := "Playing Backrooms"
	if version != "" {
		details = "Playing " + version
	}
	state := "Singleplayer"
	if host != "" {
		state = "Multiplayer · " + host
	}
	_ = setDiscordActivity(details, state, "play")
}

// SetDiscordServer shows host presence while the dedicated server runs.
func SetDiscordServer(version string, port int) {
	details := "Hosting a server"
	if version != "" {
		details = "Hosting " + version
	}
	state := fmt.Sprintf("Port %d", port)
	_ = setDiscordActivity(details, state, "server")
}

// SetDiscordIdle shows the launcher open but not in-game.
func SetDiscordIdle() {
	_ = setDiscordActivity("In launcher", "Browsing builds", "launcher")
}

// ClearDiscordPresence removes the current activity without disconnecting.
func ClearDiscordPresence() {
	rpc.mu.Lock()
	defer rpc.mu.Unlock()
	if rpc.conn == nil {
		return
	}
	_ = rpc.setActivityLocked(nil)
}

func setDiscordActivity(details, state, mode string) error {
	if err := StartDiscordRPC(); err != nil {
		return err
	}
	rpc.mu.Lock()
	defer rpc.mu.Unlock()
	act := &rpcActivity{
		Details:  details,
		State:    state,
		Instance: true,
		Timestamps: &rpcTimestamps{
			Start: time.Now().Unix(),
		},
		Assets: &rpcAssets{
			LargeImage: "backrooms",
			LargeText:  "The Backrooms",
			SmallImage: mode,
			SmallText:  mode,
		},
		Buttons: []rpcButton{
			{Label: "GitHub", URL: "https://github.com/TerAlone6300/Backroom-Game-Launcher"},
		},
	}
	return rpc.setActivityLocked(act)
}

func (d *discordRPC) setActivityLocked(act *rpcActivity) error {
	payload := map[string]any{
		"cmd": "SET_ACTIVITY",
		"args": map[string]any{
			"pid":      os.Getpid(),
			"activity": act,
		},
		"nonce": fmt.Sprintf("%d", time.Now().UnixNano()),
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return d.writeFrame(rpcOpcodeFrame, body)
}

func (d *discordRPC) handshake() error {
	body, err := json.Marshal(map[string]any{
		"v":         1,
		"client_id": DiscordClientID,
	})
	if err != nil {
		return err
	}
	if err := d.writeFrame(rpcOpcodeHandshake, body); err != nil {
		return err
	}
	_, _, err = d.readFrame()
	return err
}

func (d *discordRPC) writeFrame(opcode uint32, payload []byte) error {
	if d.conn == nil {
		return fmt.Errorf("discord ipc not connected")
	}
	var hdr [8]byte
	binary.LittleEndian.PutUint32(hdr[0:4], opcode)
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(len(payload)))
	if _, err := d.conn.Write(hdr[:]); err != nil {
		return err
	}
	_, err := d.conn.Write(payload)
	return err
}

func (d *discordRPC) readFrame() (opcode uint32, payload []byte, err error) {
	var hdr [8]byte
	if _, err = readFull(d.conn, hdr[:]); err != nil {
		return 0, nil, err
	}
	opcode = binary.LittleEndian.Uint32(hdr[0:4])
	n := binary.LittleEndian.Uint32(hdr[4:8])
	if n > 1<<20 {
		return 0, nil, fmt.Errorf("discord frame too large")
	}
	payload = make([]byte, n)
	if _, err = readFull(d.conn, payload); err != nil {
		return 0, nil, err
	}
	return opcode, payload, nil
}

func readFull(c net.Conn, b []byte) (int, error) {
	total := 0
	for total < len(b) {
		n, err := c.Read(b[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func dialDiscordIPC() (net.Conn, error) {
	var last error
	for _, p := range discordIPCPaths() {
		conn, err := net.DialTimeout("unix", p, time.Second)
		if err == nil {
			return conn, nil
		}
		last = err
	}
	if last == nil {
		last = fmt.Errorf("discord ipc socket not found")
	}
	return nil, last
}

func discordIPCPaths() []string {
	paths := make([]string, 0, 16)
	add := func(dir string) {
		if dir == "" {
			return
		}
		for i := 0; i < 10; i++ {
			paths = append(paths, filepath.Join(dir, fmt.Sprintf("discord-ipc-%d", i)))
		}
	}
	switch runtime.GOOS {
	case "windows":
		// Stdlib cannot open Windows named pipes as unix sockets.
		// Presence on Windows needs a named-pipe helper; Linux/macOS use IPC sockets.
		for i := 0; i < 10; i++ {
			paths = append(paths, fmt.Sprintf(`\\.\pipe\discord-ipc-%d`, i))
		}
	case "darwin":
		home, _ := os.UserHomeDir()
		add(filepath.Join(home, "Library", "Application Support", "discord"))
		add(os.Getenv("TMPDIR"))
	default:
		add(os.Getenv("XDG_RUNTIME_DIR"))
		add(filepath.Join("/run/user", fmt.Sprint(os.Getuid())))
		add("/tmp")
		if xdg := os.Getenv("XDG_RUNTIME_DIR"); xdg != "" {
			add(filepath.Join(xdg, "app", "com.discordapp.Discord"))
		}
	}
	return paths
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
