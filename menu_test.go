package main

import (
	"bufio"
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

func testMenu(input string, output *bytes.Buffer) *menu {
	return &menu{bufio.NewReader(strings.NewReader(input)), output}
}

func TestMenuDefaultsAndCancellation(t *testing.T) {
	var out bytes.Buffer
	m := testMenu("oops\n\n0\n", &out)
	index, err := m.choose("Select backend", []string{"CPU", "Vulkan", "CUDA"}, 1)
	if err != nil || index != 1 || !strings.Contains(out.String(), "Choose one") {
		t.Fatalf("selection %d, error %v, output %s", index, err, &out)
	}
	if _, err := m.choose("Other", []string{"Yes"}, -1); !errors.Is(err, errCancelled) {
		t.Fatalf("cancel error: %v", err)
	}
}

func TestMenuPagesAndExplicitArguments(t *testing.T) {
	var out bytes.Buffer
	m := testMenu("n\n13\n", &out)
	items := make([]string, 13)
	items[12] = "last result"
	selected, err := m.choose("Select an item", items, -1)
	if err != nil || selected != 12 || !strings.Contains(out.String(), "13. last result") {
		t.Fatalf("selection %d, error %v, output %s", selected, err, &out)
	}
	out.Reset()
	args, err := m.complete("install", []string{"owner/repo", "model.gguf"})
	if err != nil || len(args) != 2 || out.Len() != 0 {
		t.Fatalf("explicit arguments prompted: %v %v %s", args, err, &out)
	}
}

func TestUnsetupSeparatesDownloadCaches(t *testing.T) {
	a := newTestApp(t)
	folders := []string{a.path("cache", "engines"), a.path("cache", "cuda")}
	for _, dir := range folders {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	model := a.path("cache", "model.part")
	if err := os.WriteFile(model, []byte("partial model"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.unsetup(true); err != nil {
		t.Fatal(err)
	}
	for _, dir := range folders {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("engine cache left: %v", err)
		}
	}
	if _, err := os.Stat(model); err != nil {
		t.Fatal(err)
	}
}
