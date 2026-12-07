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

// Game files live in <root>/<release tag>/ :
//
//	Windows: %APPDATA%\.backroom\<tag>\
//	others:  ~/.backroom/<tag>/
//
// backrooms.jar sits in that folder, and the folder is also the game's
// user.home, so its saves end up in <tag>/.backrooms/ (profile.properties and
// saves/). The game hardcodes <user.home>/.backrooms and has no override.

const gameDataDir = ".backrooms"

func gameRoot() (string, error) {
	if runtime.GOOS == "windows" {
		appData, err := os.UserConfigDir() // %APPDATA%
		if err != nil {
			return "", err
		}
		return filepath.Join(appData, ".backroom"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".backroom"), nil
}

func versionDir(tag string) (string, error) {
	root, err := gameRoot()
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
	return filepath.Join(root, safe), nil
}

// gameHomeFor returns the folder to use as user.home for a jar inside the game
// root, or "" for any other jar (old installs, custom paths), which keep using
// the game's default save location.
func gameHomeFor(jar string) string {
	root, err := gameRoot()
	if err != nil {
		return ""
	}
	dir := filepath.Dir(jar)
	if filepath.Dir(dir) != root {
		return ""
	}
	return dir
}

// gameEnv returns the environment for the game process. JAVA_TOOL_OPTIONS is
// inherited by any JVM the game starts itself, so the game's own updater
// restarts into the same save folder.
func gameEnv(home string) []string {
	if home == "" {
		return nil
	}
	opt := `-Duser.home="` + home + `"`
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
	dir, err := versionDir(latest.TagName)
	if err != nil {
		return installResult{}, err
	}
	dest := filepath.Join(dir, "backrooms.jar")
	res := installResult{Path: dest, Tag: latest.TagName}

	if st, err := os.Stat(dest); err == nil && !st.IsDir() {
		cfg.JarPath, cfg.JarTag = dest, latest.TagName
		return res, nil
	}
	if err := downloadFile(url, dest, progress); err != nil {
		return installResult{}, err
	}
	res.Updated = true
	res.Note = migrateGameData(cfg.JarTag, dir)
	cfg.JarPath, cfg.JarTag = dest, latest.TagName
	return res, nil
}

// migrateGameData fills a new version folder with saves. It copies from the
// previously installed version when there is one (that version keeps working),
// otherwise it moves the game's default ~/.backrooms folder. It never
// overwrites existing data and returns a short note for the user.
func migrateGameData(prevTag, newDir string) string {
	dst := filepath.Join(newDir, gameDataDir)
	if exists(dst) {
		return ""
	}
	if prevTag != "" {
		if prevDir, err := versionDir(prevTag); err == nil {
			if src := filepath.Join(prevDir, gameDataDir); exists(src) {
				if err := copyDir(src, dst); err != nil {
					_ = os.RemoveAll(dst)
					return "could not copy saves from " + prevTag + ": " + err.Error()
				}
				return "copied saves from " + prevTag
			}
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	legacy := filepath.Join(home, gameDataDir)
	if !exists(legacy) {
		return ""
	}
	if err := moveDir(legacy, dst); err != nil {
		return "could not move saves from " + legacy + ": " + err.Error()
	}
	return "moved saves from " + legacy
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
