package main

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStartupProgress(t *testing.T) {
	if startupTimeout != 10*time.Minute {
		t.Fatal(startupTimeout)
	}
	state := serverState{Engine: strataEngine, Port: 18080}
	line := startupLine(state, 95*time.Second, 3<<29, false)
	for _, want := range []string{"strata", ":18080", "01:35 / 10:00", "1.50 GiB"} {
		if !strings.Contains(line, want) {
			t.Fatalf("missing %q in %q", want, line)
		}
	}
	if strings.Contains(line, "%") || strings.Contains(startupLine(state, 0, 0, false), "GiB") {
		t.Fatal("misleading progress")
	}
	if line == startupLine(state, 95*time.Second, 3<<29, true) {
		t.Fatal("missing API phase")
	}
}

func TestStartupEarlyExit(t *testing.T) {
	a := newTestApp(t)
	done := make(chan error, 1)
	done <- errors.New("failed to load")
	if err := a.waitForStartup(serverState{Engine: "llama.cpp"}, done, "server.log"); err == nil || !strings.Contains(err.Error(), "failed to load") {
		t.Fatal(err)
	}
}

func TestStartupHealthAndAuth(t *testing.T) {
	a := newTestApp(t)
	key, err := a.key(false)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		health, models, anonymous int
		phase, ready              bool
	}{
		{503, 200, 401, false, false}, {200, 503, 401, true, false}, {200, 200, 200, true, false}, {200, 200, 401, true, true},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Header.Get("Authorization") != "Bearer "+key:
				w.WriteHeader(tc.anonymous)
			case r.URL.Path == "/health":
				w.WriteHeader(tc.health)
			default:
				w.WriteHeader(tc.models)
			}
		}))
		phase := false
		ready := a.checkReady(srv.Listener.Addr().(*net.TCPAddr).Port, strataEngine, func() { phase = true })
		srv.Close()
		if phase != tc.phase || ready != tc.ready {
			t.Fatalf("%+v: phase=%v ready=%v", tc, phase, ready)
		}
	}
}
