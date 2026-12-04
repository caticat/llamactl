package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestRecommendationTiers(t *testing.T) {
	var catalog modelCatalog
	if err := json.Unmarshal(bundledRecommendations, &catalog); err != nil {
		t.Fatal(err)
	}
	if err := catalog.validate(); err != nil {
		t.Fatal(err)
	}
	for _, m := range catalog.Models {
		if alias := defaultAlias(m.File); !validAlias(alias) {
			t.Fatalf("catalog model %q has invalid default alias %q", m.File, alias)
		}
	}
	for _, tc := range []struct {
		free uint64
		top  string
	}{
		{1024, ""},
		{2620, "Qwen/Qwen3-0.6B-GGUF"},
		{6 * 1024, "Qwen/Qwen3-4B-GGUF"},
		{12 * 1024, "Qwen/Qwen3-14B-GGUF"},
		{26 * 1024, "bartowski/DeepSeek-R1-Distill-Qwen-32B-GGUF"},
	} {
		matches := estimates(catalog.Models, tc.free, 1024)
		first := ""
		if len(matches) > 0 {
			first = matches[0].model.Repo
		}
		if first != tc.top {
			t.Errorf("with %d MiB, got %q, want %q", tc.free, first, tc.top)
		}
		for _, m := range matches {
			if m.needMiB > tc.free {
				t.Fatalf("%v exceeds budget %d", m, tc.free)
			}
		}
	}
	catalog.Models[0].File = "invalid\rfile.gguf"
	if catalog.validate() == nil {
		t.Fatal("catalog accepted control characters in a file name")
	}
}

func TestCatalogAutoRefreshWhenStaleAndFallbackOffline(t *testing.T) {
	a := newTestApp(t)
	hits := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_ = json.NewEncoder(w).Encode(modelCatalog{
			Schema:   1,
			Revision: 99,
			Models: []modelCandidate{
				{Repo: "Qwen/Qwen3-8B-GGUF", File: "Qwen3-8B-Q4_K_M.gguf", Bytes: 5027783488},
			},
		})
	}))
	defer server.Close()

	origURL := catalogURL
	origAge := catalogMaxAge
	t.Cleanup(func() {
		catalogURL = origURL
		catalogMaxAge = origAge
	})
	catalogURL = server.URL
	catalogMaxAge = time.Hour

	// First call: no cache yet -> auto-refreshes and caches revision 99.
	got, err := a.catalog(false)
	if err != nil || got.Revision != 99 || hits != 1 {
		t.Fatalf("first auto-refresh: rev=%d hits=%d err=%v", got.Revision, hits, err)
	}
	// Second call within maxAge: uses fresh cache without hitting network.
	got, err = a.catalog(false)
	if err != nil || got.Revision != 99 || hits != 1 {
		t.Fatalf("cached call hit network unexpectedly: rev=%d hits=%d err=%v", got.Revision, hits, err)
	}
	// Make cache stale and break network -> silently falls back to cached revision 99.
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(a.path("cache", "recommendations.json"), old, old); err != nil {
		t.Fatal(err)
	}
	server.Close()
	got, err = a.catalog(false)
	if err != nil || got.Revision != 99 {
		t.Fatalf("offline fallback failed: rev=%d err=%v", got.Revision, err)
	}
}

func TestEngineDevicesUsesLargestFreeSingleDevice(t *testing.T) {
	out := "Available devices:\r\n  Vulkan0: card A (8192 MiB, 3072 MiB free)\r\n  Vulkan1: card B (12288 MiB, 5632 MiB free)\r\n  Vulkan2: bad (1024 MiB, 99999 MiB free)\r\n"
	got := engineDevices(out)
	if got.name != "card B" || got.freeMiB != 5632 {
		t.Fatalf("unexpected measured budget %+v", got)
	}
}
