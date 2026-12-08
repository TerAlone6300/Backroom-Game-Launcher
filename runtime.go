package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var launcherHTTPClient = &http.Client{Timeout: 30 * time.Minute}

// minJavaMajor is the oldest Java the launcher will accept.
const minJavaMajor = 21

// detectJava returns a usable Java binary, trying in order: the saved path,
// $JAVA_HOME, then PATH. Candidates older than minJavaMajor are skipped.
func detectJava(explicit string) (string, bool) {
	var candidates []string
	if explicit != "" {
		candidates = append(candidates, explicit)
	}
	if home := os.Getenv("JAVA_HOME"); home != "" {
		bin := "java"
		if runtime.GOOS == "windows" {
			bin = "java.exe"
		}
		candidates = append(candidates, filepath.Join(home, "bin", bin))
	}
	if p, err := exec.LookPath("java"); err == nil {
		candidates = append(candidates, p)
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err != nil || st.IsDir() {
			continue
		}
		if javaMajor(c) >= minJavaMajor {
			return c, true
		}
	}
	return "", false
}

// javaMajor returns the major version of a Java binary (8 for "1.8.0_x"), or 0.
func javaMajor(bin string) int {
	return parseJavaMajor(javaVersion(bin))
}

func parseJavaMajor(line string) int {
	start := strings.IndexByte(line, '"')
	if start < 0 {
		return 0
	}
	rest := line[start+1:]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return 0
	}
	parts := strings.FieldsFunc(rest[:end], func(r rune) bool { return r < '0' || r > '9' })
	if len(parts) == 0 {
		return 0
	}
	n := 0
	if parts[0] == "1" && len(parts) > 1 {
		parts = parts[1:]
	}
	for _, ch := range parts[0] {
		n = n*10 + int(ch-'0')
	}
	return n
}

func javaVersion(bin string) string {
	out, err := exec.Command(bin, "-version").CombinedOutput()
	if err != nil && len(out) == 0 {
		return ""
	}
	return strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
}

func temurinFeature() (int, error) {
	req, err := http.NewRequest(http.MethodGet, "https://api.adoptium.net/v3/info/available_releases", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Backrooms-Game-Launcher")
	res, err := launcherHTTPClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return 0, fmt.Errorf("adoptium: %s", res.Status)
	}
	var info struct {
		MostRecentLTS int `json:"most_recent_lts"`
	}
	if err := json.NewDecoder(res.Body).Decode(&info); err != nil {
		return 0, err
	}
	if info.MostRecentLTS < 21 {
		return 21, nil
	}
	return info.MostRecentLTS, nil
}

func installJRE(dest string, progress func(int64, int64)) (string, error) {
	osName := map[string]string{"windows": "windows", "darwin": "mac", "linux": "linux"}[runtime.GOOS]
	arch := map[string]string{
		"windows/amd64": "x64", "windows/386": "x32",
		"linux/amd64": "x64", "linux/arm64": "aarch64", "linux/arm": "arm",
		"darwin/amd64": "x64", "darwin/arm64": "aarch64",
	}[runtime.GOOS+"/"+runtime.GOARCH]
	if osName == "" || arch == "" {
		return "", fmt.Errorf("Eclipse Temurin has no Java build for %s/%s: install Java %d or newer yourself and set JAVA_HOME", runtime.GOOS, runtime.GOARCH, minJavaMajor)
	}
	feature, err := temurinFeature()
	if err != nil {
		return "", err
	}
	// Some platforms only have the older LTS (32-bit Windows is being phased out), so fall back to the minimum.
	features := []int{feature}
	if feature > minJavaMajor {
		features = append(features, minJavaMajor)
	}
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", err
	}
	archive := filepath.Join(dest, "jre"+ext)
	var dlErr error
	for _, f := range features {
		url := fmt.Sprintf(
			"https://api.adoptium.net/v3/binary/latest/%d/ga/%s/%s/jre/hotspot/normal/eclipse?project=jdk",
			f, osName, arch,
		)
		if dlErr = downloadFile(url, archive, progress); dlErr == nil {
			break
		}
	}
	if dlErr != nil {
		return "", fmt.Errorf("no Temurin JRE for %s/%s (%v): install Java %d or newer yourself and set JAVA_HOME", runtime.GOOS, runtime.GOARCH, dlErr, minJavaMajor)
	}
	extractDir := filepath.Join(dest, "jdk")
	_ = os.RemoveAll(extractDir)
	if err := os.MkdirAll(extractDir, 0o755); err != nil {
		return "", err
	}
	if ext == ".zip" {
		err = unzip(archive, extractDir)
	} else {
		err = untar(archive, extractDir)
	}
	if err != nil {
		return "", err
	}
	binName := "java"
	if runtime.GOOS == "windows" {
		binName = "java.exe"
	}
	var found string
	var stop = errors.New("stop")
	err = filepath.Walk(extractDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info == nil || info.IsDir() {
			return nil
		}
		if info.Name() == binName && strings.Contains(filepath.ToSlash(path), "/bin/") {
			found = path
			return stop
		}
		return nil
	})
	if err != nil && !errors.Is(err, stop) {
		return "", err
	}
	if found == "" {
		return "", fmt.Errorf("java binary not found after extract")
	}
	return found, nil
}

type ghRelease struct {
	TagName string `json:"tag_name"`
	Name    string `json:"name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

func listJarReleases(repo string) ([]ghRelease, error) {
	if repo == "" || strings.Contains(repo, "..") {
		return nil, fmt.Errorf("bad repo")
	}
	req, err := http.NewRequest(http.MethodGet, "https://api.github.com/repos/"+repo+"/releases?per_page=20", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Backrooms-Game-Launcher")
	req.Header.Set("Accept", "application/vnd.github+json")
	res, err := launcherHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return nil, fmt.Errorf("github: %s", res.Status)
	}
	var rels []ghRelease
	if err := json.NewDecoder(res.Body).Decode(&rels); err != nil {
		return nil, err
	}
	out := make([]ghRelease, 0, len(rels))
	for _, r := range rels {
		if jarAssetURL(r) != "" {
			out = append(out, r)
		}
	}
	return out, nil
}

func jarAssetURL(r ghRelease) string {
	for _, a := range r.Assets {
		name := strings.ToLower(a.Name)
		if strings.HasSuffix(name, ".jar") && strings.Contains(name, "backrooms") {
			return a.URL
		}
	}
	return ""
}

func jarAssetName(r ghRelease) string {
	for _, a := range r.Assets {
		name := strings.ToLower(a.Name)
		if strings.HasSuffix(name, ".jar") && strings.Contains(name, "backrooms") {
			return a.Name
		}
	}
	return ""
}

func resolveJar(cfg Config, dir string) (string, error) {
	if cfg.JarPath != "" {
		if st, err := os.Stat(cfg.JarPath); err == nil && !st.IsDir() {
			return cfg.JarPath, nil
		}
	}
	local := filepath.Join(dir, "game", "backrooms.jar")
	if st, err := os.Stat(local); err == nil && !st.IsDir() {
		return local, nil
	}
	return "", fmt.Errorf("no jar")
}

func launchGame(javaBin, jar string, cfg Config, logPath string, server bool) error {
	args := []string{"-Xms256M", fmt.Sprintf("-Xmx%dM", cfg.MemoryMB)}
	for _, a := range cfg.JvmArgs {
		a = strings.TrimSpace(a)
		if a == "" || strings.ContainsAny(a, "\n\r") {
			continue
		}
		args = append(args, a)
	}
	home := gameHomeFor(jar)
	args = append(args, gameJvmFlags(home)...)
	args = append(args, "-jar", jar)
	if server {
		args = append(args, "server", fmt.Sprintf("%d", cfg.ServerPort))
	} else if cfg.Host != "" {
		args = append(args, cfg.Host)
	}
	cmd := exec.Command(javaBin, args...)
	cmd.Dir = filepath.Dir(jar)
	cmd.Env = gameEnv(home)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer logFile.Close()
	fmt.Fprintf(logFile, "$ %s %s\n", javaBin, strings.Join(args, " "))
	cmd.Stdout = io.MultiWriter(os.Stdout, logFile)
	cmd.Stderr = io.MultiWriter(os.Stderr, logFile)
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

func downloadFile(url, dest string, progress func(int64, int64)) error {
	if !strings.HasPrefix(url, "https://") {
		return fmt.Errorf("url must be https")
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Backrooms-Game-Launcher")
	res, err := launcherHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 {
		return fmt.Errorf("download: %s", res.Status)
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	tmp := dest + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer func() {
		_ = f.Close()
		_ = os.Remove(tmp)
	}()
	buf := make([]byte, 256*1024)
	var written int64
	for {
		n, rerr := res.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			written += int64(n)
			if progress != nil {
				progress(written, res.ContentLength)
			}
		}
		if rerr == io.EOF {
			if err := f.Sync(); err != nil {
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
			if err := os.Rename(tmp, dest); err != nil {
				return err
			}
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

func unzip(src, dest string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		target, err := safeJoin(dest, f.Name)
		if err != nil {
			return err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, f.Mode())
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		out.Close()
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func untar(src, dest string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		target, err := safeJoin(dest, hdr.Name)
		if err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode))
			if err != nil {
				return err
			}
			_, err = io.Copy(out, tr)
			out.Close()
			if err != nil {
				return err
			}
		}
	}
}

func safeJoin(root, name string) (string, error) {
	clean := filepath.Clean(name)
	if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
		return "", fmt.Errorf("unsafe path")
	}
	full := filepath.Join(root, clean)
	rel, err := filepath.Rel(root, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("unsafe path")
	}
	return full, nil
}
