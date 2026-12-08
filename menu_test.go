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

func TestGroupedMenuAndAliasPrompt(t *testing.T) {
	a := newTestApp(t)
	var out bytes.Buffer
	// Open Models submenu (2), cancel back to main menu (0), open Engine submenu (3), pick update (2).
	m := testMenu("2\n0\n3\n2\n", &out)
	cmd, err := m.command(a)
	if err != nil || len(cmd) != 1 || cmd[0] != "update" {
		t.Fatalf("command = %v, err = %v", cmd, err)
	}
	text := out.String()
	if !strings.Contains(text, "Engine: none | Router: Stopped | Models: 0") {
		t.Fatalf("missing status summary in menu output:\n%s", text)
	}
	if strings.Contains(text, "Next page") {
		t.Fatalf("main menu should fit on one page:\n%s", text)
	}
	if !strings.Contains(text, "Engine (") && !strings.Contains(text, "Engine") {
		t.Fatalf("expected Engine submenu in output:\n%s", text)
	}

	out.Reset()
	m = testMenu("\n", &out)
	args, err := m.modelAlias([]string{"Qwen/Qwen3-0.6B-GGUF", "Qwen3-0.6B-Q8_0.gguf"})
	if err != nil || len(args) != 2 || !strings.Contains(out.String(), "qwen3-0-6b-q8_0") {
		t.Fatalf("modelAlias = %v, err = %v, out = %q", args, err, out.String())
	}

	out.Reset()
	m = testMenu("\n", &out)
	keyArgs, err := m.complete("key", nil)
	if err != nil || len(keyArgs) != 1 || keyArgs[0] != "show" {
		t.Fatalf("default key action = %v, err = %v", keyArgs, err)
	}

	out.Reset()
	m = testMenu("", &out)
	recArgs, err := m.complete("recommend", nil)
	if err != nil || len(recArgs) != 0 || out.Len() != 0 {
		t.Fatalf("recommend should not show upfront prompt: %v %v %q", recArgs, err, out.String())
	}

	if err := setLang("zh"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = setLang("en") })
	out.Reset()
	m = testMenu("1\n", &out)
	zhCmd, err := m.command(a)
	if err != nil || len(zhCmd) != 1 || zhCmd[0] != "setup" {
		t.Fatalf("zh command = %v, err = %v", zhCmd, err)
	}
	if !strings.Contains(out.String(), "初始化引擎 (setup)") || !strings.Contains(out.String(), "引擎:") {
		t.Fatalf("expected Chinese menu labels:\n%s", out.String())
	}
}
