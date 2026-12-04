package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestApp(t *testing.T) app {
	t.Helper()
	a := app{t.TempDir()}
	for _, name := range []string{"engines", "models", "config", "cache", "runtime"} {
		if err := os.Mkdir(a.path(name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

func TestImportPreservesOriginal(t *testing.T) {
	a := newTestApp(t)
	src := filepath.Join(t.TempDir(), "source.gguf")
	b := make([]byte, 24)
	copy(b, []byte("GGUF\x03"))
	if err := os.WriteFile(src, b, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.changeModel("import", []string{src, "example"}); err != nil {
		t.Fatal(err)
	}
	preset, err := a.modelPreset()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(preset)
	if err != nil || !strings.Contains(string(got), "[example]\nmodel = "+filepath.ToSlash(a.modelPath("example"))) {
		t.Fatalf("unexpected preset %s: %v", got, err)
	}
	if err := a.changeModel("import", []string{src, "example"}); err == nil {
		t.Fatal("duplicate alias accepted")
	}
	if err := a.changeModel("uninstall", []string{"example"}); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(src)
	if err != nil || string(got) != string(b) {
		t.Fatalf("source changed: %v", err)
	}
	if _, err := os.Stat(a.modelPath("example")); !os.IsNotExist(err) {
		t.Fatalf("model still present: %v", err)
	}
}

func TestKeyRotationAndConcurrentLock(t *testing.T) {
	a := newTestApp(t)
	path := a.path("runtime", "lock")
	release, err := lock(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := lock(path); err == nil {
		second()
		release()
		t.Fatal("concurrent lock succeeded")
	}
	release()
	first, err := a.key(false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.key(false)
	if err != nil || first != second {
		t.Fatalf("key was not preserved: %v", err)
	}
	third, err := a.key(true)
	if err != nil || third == first || len(third) != 64 {
		t.Fatalf("key rotation failed: %v", err)
	}
}

func TestTarGzExtractsAndRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.tar.gz")
	f, err := os.Create(good)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	payload := []byte("hello")
	if err := tw.WriteHeader(&tar.Header{Name: "llamactl/llamactl", Mode: 0755, Size: int64(len(payload)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	if err := extractTarGz(good, out); err != nil {
		t.Fatalf("extractTarGz failed: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(out, "llamactl", "llamactl"))
	if err != nil || string(got) != "hello" {
		t.Fatalf("extracted content = %q, err = %v", got, err)
	}

	bad := filepath.Join(dir, "bad.tar.gz")
	f, err = os.Create(bad)
	if err != nil {
		t.Fatal(err)
	}
	gz = gzip.NewWriter(f)
	tw = tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Name: "../escape", Mode: 0600, Size: 3, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("bad"))
	_ = tw.Close()
	_ = gz.Close()
	_ = f.Close()
	if err := extractTarGz(bad, out); err == nil {
		t.Fatal("unsafe tar.gz traversal accepted")
	}
}

func TestResumeRequiresValidRangeAndHash(t *testing.T) {
	const content = "123456789"
	sum := sha256.Sum256([]byte(content))
	for _, tc := range []struct {
		name, rangeHeader, body string
		ok                      bool
	}{
		{"valid", "bytes 3-8/9", content[3:], true},
		{"wrong range", "bytes 2-7/9", content[3:], false},
		{"bad hash", "bytes 3-8/9", "456780", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Range") != "bytes=3-" {
					t.Error("missing range request")
				}
				w.Header().Set("Content-Range", tc.rangeHeader)
				w.WriteHeader(http.StatusPartialContent)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			file := filepath.Join(t.TempDir(), "sample.part")
			if err := os.WriteFile(file, []byte(content[:3]), 0600); err != nil {
				t.Fatal(err)
			}
			art := artifact{server.URL, hex.EncodeToString(sum[:]), int64(len(content))}
			if err := art.fetch(file); (err == nil) != tc.ok {
				t.Fatalf("fetch: %v", err)
			}
			if tc.ok {
				if err := art.verify(file); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestZipRejectsTraversal(t *testing.T) {
	parent := t.TempDir()
	file, err := os.Create(filepath.Join(parent, "sample.zip"))
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	w, err := archive.Create("../outside")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "outside"); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(parent, "out")
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	if err := extractZip(file.Name(), out); err == nil {
		t.Fatal("unsafe archive accepted")
	}
	if _, err := os.Stat(filepath.Join(parent, "outside")); !os.IsNotExist(err) {
		t.Fatalf("unsafe file created: %v", err)
	}
}

func TestDefaultAliasSanitizationAndImport(t *testing.T) {
	for _, tc := range []struct {
		file, want string
	}{
		{"Qwen3-0.6B-Q8_0.gguf", "qwen3-0-6b-q8_0"},
		{"Qwen3-1.7B-Q8_0.gguf", "qwen3-1-7b-q8_0"},
		{"My Model (v2.1).gguf", "my-model-v2-1"},
		{"--leading..dots--.gguf", "leading-dots"},
	} {
		got := defaultAlias(tc.file)
		if got != tc.want || !validAlias(got) {
			t.Errorf("defaultAlias(%q) = %q (valid=%v), want %q", tc.file, got, validAlias(got), tc.want)
		}
	}
	a := newTestApp(t)
	src := filepath.Join(t.TempDir(), "Qwen3-0.6B-Q8_0.gguf")
	b := make([]byte, 24)
	copy(b, []byte("GGUF\x03"))
	if err := os.WriteFile(src, b, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.changeModel("import", []string{src}); err != nil {
		t.Fatalf("import with dotted filename failed: %v", err)
	}
	aliases, err := a.modelAliases()
	if err != nil || len(aliases) != 1 || aliases[0] != "qwen3-0-6b-q8_0" {
		t.Fatalf("unexpected aliases %v: %v", aliases, err)
	}
}

func TestReplaceFileOverwritesExistingBackup(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "current.exe")
	dst := filepath.Join(dir, "current.exe.previous")
	if err := os.WriteFile(src, []byte("v2"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("v1"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := replaceFile(src, dst); err != nil {
		t.Fatalf("replaceFile failed when target existed: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != "v2" {
		t.Fatalf("unexpected dst content %q: %v", got, err)
	}
}

func TestRenameDirWithRetryRecoversAfterTransientLock(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "staging")
	dst := filepath.Join(dir, "final")
	if err := os.Mkdir(src, 0700); err != nil {
		t.Fatal(err)
	}
	// Hold a file inside src open briefly to trigger Windows ERROR_ACCESS_DENIED on directory rename.
	f, err := os.Create(filepath.Join(src, "locked.dll"))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(150 * time.Millisecond)
		_ = f.Close()
	}()
	if err := renameDirWithRetry(src, dst); err != nil {
		t.Fatalf("renameDirWithRetry failed after transient lock: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "locked.dll")); err != nil {
		t.Fatalf("moved file missing: %v", err)
	}
}

func TestGitHubEnvTokenPrecedence(t *testing.T) {
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "from-github-token")
	if got := githubEnvToken(); got != "from-github-token" {
		t.Fatalf("githubEnvToken() = %q, want from-github-token", got)
	}
	t.Setenv("GH_TOKEN", "from-gh-token")
	if got := githubEnvToken(); got != "from-gh-token" {
		t.Fatalf("githubEnvToken() = %q, want from-gh-token", got)
	}
}

func TestErrorHintsCoverCommonFailures(t *testing.T) {
	for _, tc := range []struct {
		errMsg   string
		wantPart string
	}{
		{"GitHub API rate limit reached; retry later", "gh auth login"},
		{"stop this Router first", "llamactl stop"},
		{"port 8080 unavailable: bind failed", "--port 8081"},
		{"no CUDA release package compatible with driver CUDA 13.2", "NVIDIA driver"},
		{"Router exited: exit status 1; see server.log", "server.log"},
		{"dial tcp: lookup huggingface.co: no such host", "internet connection"},
	} {
		hint := errorHint(fmt.Errorf("%s", tc.errMsg))
		if !strings.Contains(hint, tc.wantPart) {
			t.Errorf("errorHint(%q) = %q, want substring %q", tc.errMsg, hint, tc.wantPart)
		}
	}
}
