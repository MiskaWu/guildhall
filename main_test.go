package main

import (
	"bytes"
	"errors"
	"guildhall/internal/knowledge"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWorkflow(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "catalog.json")
	command := func(want error, args ...string) string {
		t.Helper()
		var out bytes.Buffer
		err := run(db, args, &out)
		if !errors.Is(err, want) {
			t.Fatalf("%v: %v", args, err)
		}
		return strings.TrimSpace(out.String())
	}
	command(nil, "apply", "testdata/demo.json")
	got := command(nil, "search", "-q", "升星 hero_07", "-source", "discord", "-by", "小明", "-channel", "玩法設計", "-from", "2026-11-01", "-to", "2026-11-30")
	for _, s := range []string{"stale", "企劃甲", "12 枚", "小明"} {
		if !strings.Contains(got, s) {
			t.Errorf("missing %s: %s", s, got)
		}
	}
	for _, args := range [][]string{{"search", "-by", "小明", "-source", "nas"}, {"search", "-by", "企劃甲"}, {"search", "-by", "小明", "-from", "2026-12-01"}} {
		if command(nil, args...) != "[]" {
			t.Errorf("false match %v", args)
		}
	}
	if !strings.Contains(command(nil, "read", "hero", "1"), "8 枚") {
		t.Error("wrong historical version")
	}
	if !strings.Contains(command(nil, "read", "hero"), "12 枚") {
		t.Error("wrong latest version")
	}
	path := filepath.Join(dir, "export.md")
	command(nil, "export", "hero", "1", path)
	ref, err := os.ReadFile("testdata/v1.md")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, ref) {
		t.Fatal("export changed bytes", err)
	}
	command(os.ErrExist, "export", "hero", "1", path)
	command(nil, "apply", "testdata/revoke.json")
	command(knowledge.ErrDenied, "apply", "testdata/late.json")
	command(knowledge.ErrDenied, "apply", "testdata/demo.json") // old batch must not re-enable history on partial failure
	if command(nil, "search") != "[]" {
		t.Fatal("document visible after revoke")
	}
	command(knowledge.ErrDenied, "read", "hero", "1")
	command(knowledge.ErrDenied, "read", "hero")
	command(knowledge.ErrDenied, "export", "hero", "1", filepath.Join(dir, "denied.md"))
}

func TestRemovedSourceAndFailedImport(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "local", "db.json")
	manifest := filepath.Join(dir, "import.json")
	src := filepath.Join(dir, "source.md")
	if err := os.WriteFile(src, []byte("independent copy"), 0600); err != nil {
		t.Fatal(err)
	}
	batch := "[{\"ID\":\"a\",\"Action\":\"grant\"},{\"ID\":\"a\",\"Action\":\"capture\",\"Title\":\"demo\",\"Epoch\":1,\"File\":\"source.md\",\"Source\":\"nas\",\"Date\":\"2026-12-18\"}]"
	var out bytes.Buffer
	do := func(payload string) error {
		if err := os.WriteFile(manifest, []byte(payload), 0600); err != nil {
			t.Fatal(err)
		}
		return run(db, []string{"apply", manifest}, &out)
	}
	if err := do(batch); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{batch, strings.ReplaceAll(batch, "source.md", "../escape.md"), batch + "[]"} {
		if do(p) == nil {
			t.Error("unexpected import success")
		}
	}
	after, err := os.ReadFile(db)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("batch changed store on failure", err)
	}
	out.Reset()
	if err := run(db, []string{"read", "a"}, &out); err != nil || out.String() != "independent copy\n" {
		t.Fatal("lost copy", err)
	}
}
