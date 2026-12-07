package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// version is stamped at build time for tagged releases:
//
//	go build -ldflags "-X main.version=v1.2.3"
//
// Any other build keeps "dev" and never updates itself.
var version = "dev"

var selfUpdateClient = &http.Client{Timeout: 15 * time.Second}

var launcherReleaseURL = "https://api.github.com/repos/TerAlone6300/Backroom-Game-Launcher/releases/latest"

type launcherRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name   string `json:"name"`
		URL    string `json:"browser_download_url"`
		Digest string `json:"digest"` // "sha256:<hex>" when GitHub provides it
	} `json:"assets"`
}

// startSelfUpdate checks for a newer launcher in the background. The new binary
// replaces the current file and runs from the next start, so nothing blocks
// startup and a bad release can never restart-loop.
func startSelfUpdate() {
	go func() {
		exe, err := os.Executable()
		if err != nil {
			return
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		if updated, tag, err := selfUpdateTo(exe); err != nil {
			log.Printf("launcher update: %v", err)
		} else if updated {
			log.Printf("launcher updated to %s, it will run from the next start", tag)
		}
	}()
}

// selfUpdateTo replaces the binary at exe with the latest release when it is newer.
func selfUpdateTo(exe string) (bool, string, error) {
	// leftovers of the previous update (the running file cannot be deleted on Windows)
	_ = os.Remove(exe + ".old")
	_ = os.Remove(exe + ".new")

	if version == "dev" || os.Getenv("BACKROOM_LAUNCHER_NO_UPDATE") != "" {
		return false, "", nil
	}
	req, err := http.NewRequest(http.MethodGet, launcherReleaseURL, nil)
	if err != nil {
		return false, "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := selfUpdateClient.Do(req)
	if err != nil {
		return false, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, "", fmt.Errorf("github: %s", res.Status)
	}
	var rel launcherRelease
	if err := json.NewDecoder(res.Body).Decode(&rel); err != nil {
		return false, "", err
	}
	if !versionNewer(rel.TagName, version) {
		return false, rel.TagName, nil
	}

	name := "Backroom-Game-Launcher-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, a := range rel.Assets {
		if a.Name != name {
			continue
		}
		tmp := exe + ".new"
		if err := downloadFile(a.URL, tmp, nil); err != nil {
			return false, "", err
		}
		if err := verifyDigest(tmp, a.Digest); err != nil {
			_ = os.Remove(tmp)
			return false, "", err
		}
		if err := os.Chmod(tmp, 0o755); err != nil {
			_ = os.Remove(tmp)
			return false, "", err
		}
		if err := replaceExecutable(exe, tmp); err != nil {
			_ = os.Remove(tmp)
			return false, "", err
		}
		return true, rel.TagName, nil
	}
	return false, "", fmt.Errorf("release %s has no %s asset", rel.TagName, name)
}

// replaceExecutable swaps tmp in for exe. Renaming a running executable is
// allowed everywhere, deleting it is not on Windows, so the old file is kept as
// exe.old and removed on the next start.
func replaceExecutable(exe, tmp string) error {
	old := exe + ".old"
	_ = os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(tmp, exe); err != nil {
		_ = os.Rename(old, exe)
		return err
	}
	return nil
}

func verifyDigest(path, digest string) error {
	want, ok := strings.CutPrefix(digest, "sha256:")
	if !ok || want == "" {
		return nil // GitHub gave no digest for this asset
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, want) {
		return fmt.Errorf("checksum mismatch: got %s, want %s", got, want)
	}
	return nil
}

// versionNewer reports whether latest ("v1.2.3") is a higher version than cur.
func versionNewer(latest, cur string) bool {
	l, c := parseVersion(latest), parseVersion(cur)
	if l == nil || c == nil {
		return false
	}
	for i := 0; i < len(l) || i < len(c); i++ {
		var a, b int
		if i < len(l) {
			a = l[i]
		}
		if i < len(c) {
			b = c[i]
		}
		if a != b {
			return a > b
		}
	}
	return false
}

func parseVersion(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v == "" {
		return nil
	}
	var out []int
	for _, p := range strings.Split(v, ".") {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}
