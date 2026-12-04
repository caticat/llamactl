package main

import (
	"encoding/json"
	"testing"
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
		{26 * 1024, "Qwen/Qwen3-32B-GGUF"},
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

func TestEngineDevicesUsesLargestFreeSingleDevice(t *testing.T) {
	out := "Available devices:\r\n  Vulkan0: card A (8192 MiB, 3072 MiB free)\r\n  Vulkan1: card B (12288 MiB, 5632 MiB free)\r\n  Vulkan2: bad (1024 MiB, 99999 MiB free)\r\n"
	got := engineDevices(out)
	if got.name != "card B" || got.freeMiB != 5632 {
		t.Fatalf("unexpected measured budget %+v", got)
	}
}
