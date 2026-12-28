package fsops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFsopsListReadSearchAndBoundaryEnforcement(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "proj")
	sub := filepath.Join(root, "src")
	gitDir := filepath.Join(root, ".git")
	for _, dir := range []string{root, sub, gitDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite(filepath.Join(root, "README.md"), []byte("hello xsec workspace\n"))
	mustWrite(filepath.Join(sub, "main.go"), []byte("package main\n// xsec marker\n"))
	mustWrite(filepath.Join(gitDir, "config"), []byte("xsec should be skipped\n"))
	mustWrite(filepath.Join(root, "bin.dat"), []byte{0xff, 0xfe, 0x00})
	mustWrite(filepath.Join(base, "secret.txt"), []byte("outside secret"))

	if err := os.Symlink(filepath.Join(base, "secret.txt"), filepath.Join(root, "escape.txt")); err != nil {
		t.Logf("symlink unavailable: %v", err)
	}

	entries, err := List(root, "")
	if err != nil {
		t.Fatalf("List root: %v", err)
	}
	if len(entries) == 0 || !entries[0].IsDir {
		t.Fatalf("expected directories sorted first, got %+v", entries)
	}
	for _, e := range entries {
		if e.Name == "escape.txt" {
			t.Fatalf("escaping symlink should not be listed: %+v", entries)
		}
	}

	got, err := Read(root, "src/main.go")
	if err != nil || !strings.Contains(got.Content, "xsec marker") {
		t.Fatalf("Read src/main.go = (%+v, %v)", got, err)
	}
	for _, bad := range []string{"../secret.txt", "/etc/passwd", "escape.txt", "bin.dat", "src"} {
		if _, err := Read(root, bad); err == nil {
			t.Errorf("Read(%q) unexpectedly succeeded", bad)
		}
	}

	matches, err := Search(root, "xsec", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("Search matches = %+v, want 2 (README.md + src/main.go, skipping .git)", matches)
	}
}
