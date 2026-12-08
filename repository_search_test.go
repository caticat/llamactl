package main

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBrowseRepositoriesPagesAndSelects(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.URL.Query().Get("cursor") == "" {
			w.Header().Set("Link", "</api/models?cursor=two>; rel=\"next\"")
			fmt.Fprint(w, `[{"id":"owner/first"}]`)
			return
		}
		fmt.Fprint(w, `[{"id":"owner/second"},{"id":"owner/third"}]`)
	}))
	defer server.Close()
	previous := transferClient
	transferClient = server.Client()
	defer func() { transferClient = previous }()
	var output strings.Builder
	m := &menu{bufio.NewReader(strings.NewReader("n\np\nn\n1\n")), &output}
	pager := newRepositorySearch("test", 2)
	pager.next = server.URL + "/api/models"
	repo, err := browseRepositories(pager, m, false)
	if err != nil || repo != "owner/second" {
		t.Fatalf("selected %q, error %v", repo, err)
	}
	if requests.Load() != 2 || pager.next != "" || strings.Contains(output.String(), "owner/third") {
		t.Fatalf("expected two cached pages and a total limit of two; output %s", output.String())
	}
}
