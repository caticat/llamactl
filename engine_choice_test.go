package main

import (
	"net"
	"strings"
	"testing"
)

func TestHardwareSelection(t *testing.T) {
	for _, tt := range []struct{ raw, engine string }{
		{"", llamaEngine}, {"N/A, 24564", llamaEngine}, {"7.5, 8192", llamaEngine},
		{"8.9, 24564", strataEngine}, {"12.0, 16384", strataEngine},
		{"12.0, 32607\n8.9, 49152", basaltEngine}, {"8.9, 49152\n12.0, 32607", basaltEngine},
	} {
		if got := rankGPU(tt.raw); got.family != tt.engine {
			t.Errorf("%q => %v", tt.raw, got)
		}
	}
	if !strings.Contains(rankGPU("8.9, 24564").modelHint(), "24gb-vram-32gb-ram") {
		t.Fatal("missing 4090 tier")
	}
}

func TestAvailablePort(t *testing.T) {
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	alt, err := availablePort(port)
	if err != nil || alt == port || alt < 1 || alt > 65535 {
		t.Fatalf("fallback %d: %v", alt, err)
	}
	if got, err := availablePort(alt); err != nil || got != alt {
		t.Fatalf("reuse %d: %v", got, err)
	}
	for _, invalid := range []int{-1, 0, 65536} {
		if _, err := availablePort(invalid); err == nil {
			t.Fatal(invalid)
		}
	}
}

func TestAutoSetupRejectsOverrides(t *testing.T) {
	a := app{t.TempDir()}
	if err := a.configureEngine(nil, []string{"--engine", "auto", "--backend", "cpu"}); err == nil {
		t.Fatal("conflicting choice")
	}
	if _, err := a.recommend([]string{"--engine", "strata", "--cpu"}, nil); err == nil {
		t.Fatal("conflicting recommendation")
	}
}
