package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVersionNewer(t *testing.T) {
	cases := []struct {
		latest, cur string
		want        bool
	}{
		{"v1.0.1", "v1.0.0", true},
		{"v1.10.0", "v1.9.9", true},
		{"v2.0", "v1.9.9", true},
		{"v1.0.0", "v1.0.0", false},
		{"v1.0.0", "v1.0.1", false},
		{"v1.0", "v1.0.0", false},
		{"v1.0.0", "dev", false},
		{"garbage", "v1.0.0", false},
	}
	for _, c := range cases {
		if got := versionNewer(c.latest, c.cur); got != c.want {
			t.Errorf("versionNewer(%q, %q) = %v, want %v", c.latest, c.cur, got, c.want)
		}
	}
}

func TestReplaceExecutable(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "launcher")
	tmp := exe + ".new"
	os.WriteFile(exe, []byte("old"), 0o755)
	os.WriteFile(tmp, []byte("new"), 0o755)
	if err := replaceExecutable(exe, tmp); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Fatalf("exe not replaced: %q", b)
	}
	if b, _ := os.ReadFile(exe + ".old"); string(b) != "old" {
		t.Fatalf("old copy missing: %q", b)
	}
}

func TestVerifyDigest(t *testing.T) {
	f := filepath.Join(t.TempDir(), "x")
	os.WriteFile(f, []byte("hello"), 0o644)
	good := "sha256:2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
	if err := verifyDigest(f, good); err != nil {
		t.Fatal(err)
	}
	if err := verifyDigest(f, "sha256:00"); err == nil {
		t.Fatal("bad digest accepted")
	}
	if err := verifyDigest(f, ""); err != nil {
		t.Fatal("empty digest should be skipped")
	}
}
