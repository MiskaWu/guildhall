package main

import (
	"bytes"
	"encoding/json"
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
	search := func(args ...string) []knowledge.Result {
		t.Helper()
		var res knowledge.Results
		if err := json.Unmarshal([]byte(command(nil, append([]string{"search"}, args...)...)), &res); err != nil {
			t.Fatal(err)
		}
		if res.Docs == nil || res.Truncated {
			t.Fatalf("search %v: want a list and no truncation, got %+v", args, res)
		}
		return res.Docs
	}
	command(nil, "apply", "-recorder-subject", "op-1", "-recorder-name", "操作員", "testdata/demo.json")

	// The handover story: what 小明 shared is the version he shared, not the latest one.
	rs := search("-q", "升星 hero_07", "-source", "discord", "-by", "小明", "-channel", "玩法設計", "-from", "2026-11-01", "-to", "2026-11-30")
	if len(rs) != 1 || len(rs[0].Matches) != 1 {
		t.Fatalf("want one document with one sharing, got %+v", rs)
	}
	m := rs[0].Matches[0]
	if !rs[0].Missing || rs[0].Latest != 2 || m.Sharing.Version != 1 || m.Sharing.SharedBy != "小明" || m.Sharing.Group != "design" ||
		m.Sharing.RecordedBy != (knowledge.Recorder{Subject: "op-1", Name: "操作員"}) || m.Author != "企劃甲" || !strings.Contains(m.Snippet, "8 枚") || strings.Contains(m.Snippet, "12 枚") {
		t.Errorf("wrong handover result: %+v", rs)
	}
	if rs = search("-by", "小明"); len(rs) != 1 || len(rs[0].Matches) != 1 || rs[0].Matches[0].Sharing.Version != 1 || !strings.Contains(rs[0].Matches[0].Snippet, "8 枚") {
		t.Errorf("小明 must find version 1 (8 枚): %+v", rs)
	}
	if rs = search("-by", "小明", "-q", "營地"); len(rs) != 0 {
		t.Errorf("小明 + 營地 must be empty, got %+v", rs)
	}
	if rs = search("-q", "營地"); len(rs) != 1 || len(rs[0].Matches) != 1 || rs[0].Matches[0].Sharing.SharedBy != "小芳" {
		t.Errorf("營地 belongs to 小芳's sharing: %+v", rs)
	}
	for _, args := range [][]string{{"search", "-by", "小明", "-source", "nas"}, {"search", "-by", "企劃甲"}, {"search", "-by", "小明", "-from", "2026-12-01"}} {
		if rs := search(args[1:]...); len(rs) != 0 {
			t.Errorf("false match %v: %+v", args, rs)
		}
	}
	if !strings.Contains(command(nil, "read", "hero", "1"), "8 枚") {
		t.Error("wrong historical version")
	}
	if !strings.Contains(command(nil, "read", "hero"), "12 枚") {
		t.Error("wrong latest version")
	}
	command(knowledge.ErrNotFound, "read", "hero", "3")
	command(knowledge.ErrInvalid, "search", "-from", "2026-13-01")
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
	command(nil, "apply", "-recorder-subject", "op-1", "testdata/revoke.json")
	command(knowledge.ErrDenied, "apply", "-recorder-subject", "op-1", "testdata/late.json")
	command(knowledge.ErrDenied, "apply", "-recorder-subject", "op-1", "testdata/demo.json") // old batch must not re-enable history on partial failure
	if len(search()) != 0 {
		t.Fatal("document visible after revoke")
	}
	command(knowledge.ErrNotFound, "read", "hero", "1")
	command(knowledge.ErrNotFound, "read", "hero")
	command(knowledge.ErrNotFound, "export", "hero", "1", filepath.Join(dir, "denied.md"))
}

func TestRemovedSourceAndFailedImport(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "local", "db.json")
	manifest := filepath.Join(dir, "import.json")
	src := filepath.Join(dir, "source.md")
	if err := os.WriteFile(src, []byte("independent copy"), 0600); err != nil {
		t.Fatal(err)
	}
	batch := "[{\"ID\":\"a\",\"Action\":\"grant\"},{\"ID\":\"a\",\"Action\":\"capture\",\"Title\":\"demo\",\"Epoch\":1,\"File\":\"source.md\",\"Group\":\"g\",\"Source\":\"nas\",\"Date\":\"2026-12-18\"}]"
	var out bytes.Buffer
	do := func(payload string) error {
		if err := os.WriteFile(manifest, []byte(payload), 0600); err != nil {
			t.Fatal(err)
		}
		return run(db, []string{"apply", "-recorder-subject", "op-2", manifest}, &out)
	}
	if err := do(batch); err != nil {
		t.Fatal(err)
	}
	if err := run(db, []string{"apply", manifest}, &out); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("apply without -recorder-subject must be refused, got %v", err)
	}
	noGroup := strings.ReplaceAll(batch, "\"Group\":\"g\",", "")
	if err := do(noGroup); !errors.Is(err, knowledge.ErrInvalid) {
		t.Errorf("a capture without a group must be invalid, got %v", err)
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{batch, strings.ReplaceAll(batch, "source.md", "../escape.md"), batch + "[]", noGroup} {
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
	if err := os.WriteFile(db, []byte(`{"a":{"Allowed":true}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(db, []string{"search"}, &out); err == nil {
		t.Error("a catalog in the old layout must be refused")
	}
}
