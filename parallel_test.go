package main

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestTwoPackageDownloadsAtOnce(t *testing.T) {
	var active, peak atomic.Int32
	pair := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := active.Add(1)
		defer active.Add(-1)
		if n > 2 {
			t.Error("exceeded two connections")
		}
		if n == 2 && peak.CompareAndSwap(0, 2) {
			close(pair)
		}
		select {
		case <-pair:
		case <-time.After(2 * time.Second):
			t.Error("downloads did not overlap")
		}
		fmt.Fprint(w, r.URL.Path)
	}))
	defer server.Close()
	dir := t.TempDir()
	var downloads []packageDownload
	for _, name := range []string{"a", "b", "c", "d"} {
		body := "/" + name
		art := artifact{server.URL + body, fmt.Sprintf("%x", sha256.Sum256([]byte(body))), int64(len(body))}
		downloads = append(downloads, packageDownload{art, filepath.Join(dir, name), name})
	}
	if err := fetchPackages(downloads); err != nil {
		t.Fatal(err)
	}
}
