package main

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Windows only: the game lives in one folder,
//
//	%APPDATA%\.backroom\version\
//
// Each release is saved there as backrooms-<tag>.jar. The same folder is the
// game's user.home, so saves end up in version\.backrooms\ (profile.properties
// and saves\) and are shared by every installed release. The game hardcodes
// <user.home>/.backrooms and has no override.
//
// Everywhere else nothing changes: the jar stays in the launcher's own
// game/backrooms.jar, the game keeps ~/.backrooms, and nothing is moved.

const gameDataDir = ".backrooms"

// goos is runtime.GOOS; tests override it.
var goos = runtime.GOOS

func gameRoot() (string, error) {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		var err error
		if appData, err = os.UserConfigDir(); err != nil {
			return "", err
		}
	}
	return filepath.Join(appData, ".backroom"), nil
}

func gameDir() (string, error) {
	root, err := gameRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "version"), nil
}

// jarPathFor returns where a release's jar is stored.
func jarPathFor(tag string) (string, error) {
	if goos != "windows" {
		dir, err := configDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, "game", "backrooms.jar"), nil
	}
	dir, err := gameDir()
	if err != nil {
		return "", err
	}
	safe := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, strings.TrimSpace(tag))
	if safe == "" || safe == "." || safe == ".." {
		return "", fmt.Errorf("bad release tag %q", tag)
	}
	return filepath.Join(dir, "backrooms-"+safe+".jar"), nil
}

// gameHomeFor returns the folder to use as user.home for a jar inside the game
// folder, or "" for any other jar (old installs, custom paths), which keep using
// the game's default save location.
func gameHomeFor(jar string) string {
	if goos != "windows" {
		return ""
	}
	dir, err := gameDir()
	if err != nil || filepath.Dir(jar) != dir {
		return ""
	}
	return dir
}

// gameJvmFlags are added to every game start. The launcher updates the game and
// moves its saves itself, so the game's own update check (-Dbackrooms.noUpdate)
// and its own one-time save move (-Dbackrooms.noMove) are switched off; releases
// built before those switches existed ignore them. A jar inside the game folder
// gets that folder as its user.home.
func gameJvmFlags(home string) []string {
	flags := []string{"-Dbackrooms.noUpdate=true", "-Dbackrooms.noMove=true"}
	if home != "" {
		flags = append(flags, "-Duser.home="+home)
	}
	return flags
}

// gameEnv returns the environment for the game process. JAVA_TOOL_OPTIONS is
// inherited by any JVM the game starts itself (its --zink restart), so the same
// flags apply there.
func gameEnv(home string) []string {
	opt := "-Dbackrooms.noUpdate=true -Dbackrooms.noMove=true"
	if home != "" {
		opt += ` -Duser.home="` + home + `"`
	}
	if cur := strings.TrimSpace(os.Getenv("JAVA_TOOL_OPTIONS")); cur != "" {
		opt = cur + " " + opt
	}
	return append(os.Environ(), "JAVA_TOOL_OPTIONS="+opt)
}

type installResult struct {
	Path    string
	Tag     string
	Updated bool   // false: this release was already installed, nothing downloaded
	Note    string // what happened to existing saves, if anything
}

// installGame installs the latest release unless it is already installed. On
// success cfg.JarPath and cfg.JarTag point at it; the caller saves the config.
func installGame(cfg *Config, progress func(int64, int64)) (installResult, error) {
	rels, err := listJarReleases(cfg.Repo)
	if err != nil {
		return installResult{}, err
	}
	if len(rels) == 0 {
		return installResult{}, fmt.Errorf("no jar releases")
	}
	latest := rels[0]
	url := jarAssetURL(latest)
	if url == "" {
		return installResult{}, fmt.Errorf("latest release has no Backrooms JAR asset")
	}
	dest, err := jarPathFor(latest.TagName)
	if err != nil {
		return installResult{}, err
	}
	res := installResult{Path: dest, Tag: latest.TagName}

	if st, err := os.Stat(dest); err == nil && !st.IsDir() {
		cfg.JarPath, cfg.JarTag = dest, latest.TagName
		return res, nil
	}
	if err := downloadFile(url, dest, progress); err != nil {
		return installResult{}, err
	}
	res.Updated = true
	res.Note = migrateGameData(cfg.JarTag)
	cfg.JarPath, cfg.JarTag = dest, latest.TagName
	return res, nil
}

// migrateGameData (Windows only) moves existing saves into the game folder: first from a
// per-release folder of an earlier launcher build, then the game's default
// ~/.backrooms. It never overwrites existing data and returns a short note.
func migrateGameData(prevTag string) string {
	if goos != "windows" {
		return ""
	}
	dir, err := gameDir()
	if err != nil {
		return ""
	}
	dst := filepath.Join(dir, gameDataDir)
	if exists(dst) {
		return ""
	}
	var sources []string
	if root, err := gameRoot(); err == nil && prevTag != "" {
		sources = append(sources, filepath.Join(root, prevTag, gameDataDir))
	}
	if home, err := os.UserHomeDir(); err == nil {
		sources = append(sources, filepath.Join(home, gameDataDir))
	}
	for _, src := range sources {
		if !exists(src) {
			continue
		}
		if err := moveDir(src, dst); err != nil {
			return "could not move saves from " + src + ": " + err.Error()
		}
		return "moved saves from " + src
	}
	return ""
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// moveDir renames src to dst, falling back to copy-then-delete across drives.
// The source is only removed after the copy fully succeeded.
func moveDir(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	if err := copyDir(src, dst); err != nil {
		_ = os.RemoveAll(dst)
		return err
	}
	return os.RemoveAll(src)
}

func copyDir(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}
