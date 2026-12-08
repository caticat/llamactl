package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBasaltSelectsBlackwellGPU(t *testing.T) {
	output := "GPU-ada, 8.9\r\nGPU-blackwell, 12.0\r\n"
	gpu, err := selectBasaltGPU(output)
	if err != nil || gpu != "GPU-blackwell" {
		t.Fatalf("GPU %q, error %v", gpu, err)
	}
	if gpu2, err := selectBasaltGPU("GPU-blackwell-next, 12.1\r\n"); err != nil || gpu2 != "GPU-blackwell-next" {
		t.Fatalf("failed to accept 12.1 Blackwell GPU: %q, %v", gpu2, err)
	}
	if _, err := selectBasaltGPU("GPU-ada, 8.9"); err == nil {
		t.Fatal("accepted Ada as Basalt main GPU")
	}
}

func TestBasaltArgsUseLoopbackAndKeyFile(t *testing.T) {
	a := app{root: t.TempDir()}
	args := strings.Join(a.basaltArgs(settings{Port: 18080, Basalt: &basaltSettings{Model: "Qwen4.basalt"}}), " ")
	if !strings.Contains(args, "serve Qwen4.basalt --host 127.0.0.1 --port 18080") || !strings.Contains(args, "--api-key-file "+a.path("config", "server.key")) {
		t.Fatalf("unexpected Basalt CLI args: %s", args)
	}
}

func TestFindExternalAssetMatchesStrataAndBasalt(t *testing.T) {
	strataRel := release{
		Tag: "v0.2.29",
		Assets: []releaseAsset{
			{Name: "strata-control-0.1.77-windows-x86_64.zip", URL: "https://example.com/strata.zip", Digest: "sha256:" + strings.Repeat("a", 64), Size: 123},
		},
	}
	asset, hash, err := findExternalAsset(strataRel, "strata-control-", "-windows-x86_64.zip")
	if err != nil || asset.Name != "strata-control-0.1.77-windows-x86_64.zip" || len(hash) != 64 {
		t.Fatalf("strata asset = %+v, hash=%q, err=%v", asset, hash, err)
	}

	basaltRel := release{
		Tag: "v0.7.1",
		Assets: []releaseAsset{
			{Name: "basalt-v0.7.1-windows-x64.zip", URL: "https://example.com/basalt.zip", Digest: "sha256:" + strings.Repeat("b", 64), Size: 456},
		},
	}
	asset, hash, err = findExternalAsset(basaltRel, "basalt-", "-windows-x64.zip")
	if err != nil || asset.Name != "basalt-v0.7.1-windows-x64.zip" || len(hash) != 64 {
		t.Fatalf("basalt asset = %+v, hash=%q, err=%v", asset, hash, err)
	}
}

func TestIsManagedUnder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "engines")
	if !isManagedUnder(filepath.Join(root, "strata-0.2.29"), root) {
		t.Fatal("expected managed directory to match")
	}
	if isManagedUnder(filepath.Join(filepath.Dir(root), "external"), root) {
		t.Fatal("external directory falsely matched")
	}
}

func TestUnsetupClearsManagedExternalSettings(t *testing.T) {
	a := newTestApp(t)
	dir := a.path("engines", "strata-0.2.29")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(a.path("config", "settings.json"), settings{
		Engine:   strataEngine,
		Previous: "b12974-cuda-12.4",
		Port:     8080,
		Strata:   &strataSettings{Directory: dir, Profile: "C:\\models\\p.json"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.unsetup(true); err != nil {
		t.Fatal(err)
	}
	s, err := a.settings()
	if err != nil || s.Engine != "" || s.Strata != nil {
		t.Fatalf("settings not cleared: %+v, err=%v", s, err)
	}
}
