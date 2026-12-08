package main

import (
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
