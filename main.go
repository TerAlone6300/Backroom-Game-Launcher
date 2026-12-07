package main

import (
	"embed"
	"bufio"
	"fmt"
	"log"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed ui
var desktopAssets embed.FS

// No cheat / unlock / progress override code. Launcher only installs runtime,
// downloads official release jars, and starts the game or server.

const (
	cReset  = "\033[0m"
	cDim    = "\033[2m"
	cBold   = "\033[1m"
	cCyan   = "\033[36m"
	cGreen  = "\033[32m"
	cYellow = "\033[33m"
	cRed    = "\033[31m"
	cWhite  = "\033[37m"
)

func main() {
	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer StopDiscordRPC()

	if len(os.Args) == 1 {
		runDesktop()
		return
	}

	if len(os.Args) > 1 {
		if err := runCmd(&cfg, os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if err := menu(&cfg); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runDesktop() {
	startSelfUpdate()
	assets, err := fs.Sub(desktopAssets, "ui")
	if err != nil {
		log.Printf("load embedded UI: %v", err)
		return
	}
	api := NewLauncherHTTPService()
	app := application.New(application.Options{
		Name: "Backrooms Game Launcher",
		Assets: application.AssetOptions{
			Handler: application.BundledAssetFileServer(assets),
		},
		Services: []application.Service{
			application.NewService(api, application.ServiceOptions{Route: "/api"}),
		},
	})
	_ = app.NewWebviewWindowWithOptions(application.WebviewWindowOptions{
		Title:  "Backrooms Game Launcher",
		Width:  1180,
		Height: 780,
	})
	if err := app.Run(); err != nil {
		log.Printf("launcher stopped: %v", err)
	}
}

func runCmd(cfg *Config, args []string) error {
	switch args[0] {
	case "play":
		if len(args) > 1 {
			cfg.Host = args[1]
		}
		return doPlay(cfg)
	case "server":
		return doServer(cfg)
	case "setup":
		return doSetup(cfg)
	case "download":
		return doDownload(cfg)
	case "versions":
		return doVersions(cfg)
	case "logs":
		return doLogs()
	case "doctor":
		return doDoctor(cfg)
	case "help", "-h", "--help":
		printHelp()
		return nil
	default:
		printHelp()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func printHelp() {
	fmt.Print(`Backrooms Game Launcher

  (no args)   interactive menu
  play [host] launch client
  server      launch dedicated server
  setup       install Temurin JRE (LTS 21+)
  download    fetch latest Backrooms-*.jar from GitHub
  versions    list release jars
  logs        show last session log
  doctor      runtime status

No cheats. Official releases only.
`)
}

func menu(cfg *Config) error {
	in := bufio.NewScanner(os.Stdin)
	SetDiscordIdle()
	for {
		clear()
		header(cfg)
		status(cfg)
		fmt.Println()
		item("1", "Play")
		item("2", "Start Server")
		item("3", "Download game")
		item("4", "Install Java (Temurin)")
		item("5", "Versions")
		item("6", "Settings")
		item("7", "Logs")
		item("0", "Quit")
		fmt.Print("\n  › ")
		if !in.Scan() {
			return nil
		}
		switch strings.TrimSpace(in.Text()) {
		case "1":
			if err := doPlay(cfg); err != nil {
				pause(in, err.Error())
			}
		case "2":
			if err := doServer(cfg); err != nil {
				pause(in, err.Error())
			}
		case "3":
			if err := doDownload(cfg); err != nil {
				pause(in, err.Error())
			} else {
				pause(in, "done")
			}
		case "4":
			if err := doSetup(cfg); err != nil {
				pause(in, err.Error())
			} else {
				pause(in, "done")
			}
		case "5":
			_ = doVersions(cfg)
			pause(in, "")
		case "6":
			settings(cfg, in)
		case "7":
			_ = doLogs()
			pause(in, "")
		case "0", "q":
			return nil
		}
	}
}

func header(cfg *Config) {
	fmt.Printf("\n  %s%sBACKROOMS%s  %sGAME LAUNCHER%s\n", cBold, cCyan, cReset, cDim, cReset)
	fmt.Printf("  %sBackrooms · official builds only%s\n", cDim, cReset)
}

func status(cfg *Config) {
	dir, _ := configDir()
	fmt.Println()
	java, ok := detectJava(cfg.JavaPath)
	if ok {
		fmt.Printf("  %s●%s  Java   %s\n", cGreen, cReset, cDim+javaVersion(java)+cReset)
	} else {
		fmt.Printf("  %s○%s  Java   %snot installed%s\n", cYellow, cReset, cDim, cReset)
	}
	if jar, err := resolveJar(*cfg, dir); err == nil {
		fmt.Printf("  %s●%s  Game   %s\n", cGreen, cReset, cDim+filepath.Base(jar)+cReset)
	} else {
		fmt.Printf("  %s○%s  Game   %snot downloaded%s\n", cYellow, cReset, cDim, cReset)
	}
	fmt.Printf("  %s·%s  RAM    %d MB\n", cDim, cReset, cfg.MemoryMB)
	fmt.Printf("  %s·%s  Port   %d\n", cDim, cReset, cfg.ServerPort)
}

func item(key, label string) {
	fmt.Printf("  %s%s%s  %s\n", cCyan, key, cReset, label)
}

func clear() {
	fmt.Print("\033[H\033[2J")
}

func pause(in *bufio.Scanner, msg string) {
	if msg != "" {
		fmt.Printf("\n  %s%s%s\n", cDim, msg, cReset)
	}
	fmt.Print("  press enter…")
	in.Scan()
}

func doPlay(cfg *Config) error {
	dir, err := configDir()
	if err != nil {
		return err
	}
	java, ok := detectJava(cfg.JavaPath)
	if !ok {
		return fmt.Errorf("java missing — run setup")
	}
	jar, err := resolveJar(*cfg, dir)
	if err != nil {
		return fmt.Errorf("game missing — run download")
	}
	SetDiscordPlaying(filepath.Base(jar), cfg.Host)
	defer func() {
		ClearDiscordPresence()
		SetDiscordIdle()
	}()
	logPath := filepath.Join(dir, "logs", "latest.log")
	fmt.Printf("  %slaunching…%s\n", cDim, cReset)
	return launchGame(java, jar, *cfg, logPath, false)
}

func doServer(cfg *Config) error {
	dir, err := configDir()
	if err != nil {
		return err
	}
	java, ok := detectJava(cfg.JavaPath)
	if !ok {
		return fmt.Errorf("java missing — run setup")
	}
	jar, err := resolveJar(*cfg, dir)
	if err != nil {
		return fmt.Errorf("game missing — run download")
	}
	SetDiscordServer(filepath.Base(jar), cfg.ServerPort)
	defer func() {
		ClearDiscordPresence()
		SetDiscordIdle()
	}()
	logPath := filepath.Join(dir, "logs", "latest.log")
	fmt.Printf("  %sserver on :%d…%s\n", cDim, cfg.ServerPort, cReset)
	return launchGame(java, jar, *cfg, logPath, true)
}

func doSetup(cfg *Config) error {
	if java, ok := detectJava(cfg.JavaPath); ok {
		fmt.Printf("  %s%s%s %salready installed, skipping download%s\n", cGreen, javaVersion(java), cReset, cDim, cReset)
		return nil
	}
	dir, err := configDir()
	if err != nil {
		return err
	}
	fmt.Printf("  %sdownloading Temurin JRE…%s\n", cDim, cReset)
	bin, err := installJRE(filepath.Join(dir, "runtime"), func(w, total int64) {
		if total > 0 {
			fmt.Printf("\r  %d%%", w*100/total)
		}
	})
	fmt.Println()
	if err != nil {
		return err
	}
	cfg.JavaPath = bin
	fmt.Printf("  %s%s%s\n", cGreen, javaVersion(bin), cReset)
	return saveConfig(*cfg)
}

func doDownload(cfg *Config) error {
	fmt.Printf("  %schecking latest release on GitHub…%s\n", cDim, cReset)
	res, err := installGame(cfg, func(w, total int64) {
		if total > 0 {
			fmt.Printf("\r  %d%%", w*100/total)
		}
	})
	fmt.Println()
	if err != nil {
		return err
	}
	if res.Updated {
		fmt.Printf("  %s%s → %s%s\n", cGreen, res.Tag, res.Path, cReset)
	} else {
		fmt.Printf("  %s%s already installed, nothing to download%s\n", cGreen, res.Tag, cReset)
	}
	if res.Note != "" {
		fmt.Printf("  %s%s%s\n", cDim, res.Note, cReset)
	}
	return saveConfig(*cfg)
}

func doVersions(cfg *Config) error {
	rels, err := listJarReleases(cfg.Repo)
	if err != nil {
		return err
	}
	fmt.Println()
	for i, r := range rels {
		name := jarAssetName(r)
		fmt.Printf("  %s%-10s%s  %s\n", cCyan, r.TagName, cReset, name)
		if i >= 11 {
			break
		}
	}
	return nil
}

func doLogs() error {
	dir, err := configDir()
	if err != nil {
		return err
	}
	b, err := os.ReadFile(filepath.Join(dir, "logs", "latest.log"))
	if os.IsNotExist(err) {
		fmt.Printf("  %s(no log yet)%s\n", cDim, cReset)
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Print(string(b))
	return nil
}

func doDoctor(cfg *Config) error {
	status(cfg)
	return nil
}

func settings(cfg *Config, in *bufio.Scanner) {
	fmt.Print("\n  RAM MB › ")
	if in.Scan() {
		if n, err := strconv.Atoi(strings.TrimSpace(in.Text())); err == nil {
			cfg.MemoryMB = n
		}
	}
	fmt.Print("  Server port › ")
	if in.Scan() {
		if n, err := strconv.Atoi(strings.TrimSpace(in.Text())); err == nil {
			cfg.ServerPort = n
		}
	}
	fmt.Print("  Host (empty = solo) › ")
	if in.Scan() {
		cfg.Host = strings.TrimSpace(in.Text())
	}
	fmt.Print("  Language vi/en › ")
	if in.Scan() {
		lang := strings.TrimSpace(in.Text())
		if lang == "vi" || lang == "en" {
			cfg.Language = lang
		}
	}
	_ = saveConfig(*cfg)
}
