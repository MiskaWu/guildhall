package main

import (
	"runtime/debug"
	"testing"
)

func TestVersionFrom(t *testing.T) {
	build := func(mainVersion string, settings ...debug.BuildSetting) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: mainVersion}, Settings: settings}
	}
	rev := debug.BuildSetting{Key: "vcs.revision", Value: "0746f8209668a0f66c7d4a1e5b27c5e6f4e1d2c3"}
	for name, tc := range map[string]struct {
		ldflags string
		info    *debug.BuildInfo
		ok      bool
		want    string
	}{
		"ldflags 優先於一切":             {"v9.9.9", build("v1.2.3"), true, "v9.9.9"},
		"git tag（乾淨）":               {"", build("v1.2.3"), true, "v1.2.3"},
		"git tag（有未提交修改）":           {"", build("v1.2.3+dirty"), true, "v1.2.3+dirty"},
		"沒有 tag：偽版本取提交編號":           {"", build("v0.0.0-20261218120018-0746f8209668"), true, "dev-0746f8209668"},
		"沒有 tag：有修改":                {"", build("v0.0.0-20261218120018-0746f8209668+dirty"), true, "dev-0746f8209668-dirty"},
		"tag 之後的提交":                 {"", build("v1.2.4-0.20261218120018-0746f8209668"), true, "dev-0746f8209668"},
		"(devel) 改讀 vcs 設定":         {"", build("(devel)", rev, debug.BuildSetting{Key: "vcs.modified", Value: "true"}), true, "dev-0746f8209668-dirty"},
		"(devel) 沒有 vcs 資訊（go run）": {"", build("(devel)"), true, "dev"},
		"沒有建置資訊":                    {"", nil, false, "dev"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := versionFrom(tc.ldflags, tc.info, tc.ok); got != tc.want {
				t.Fatalf("得到 %q，應為 %q", got, tc.want)
			}
		})
	}
}
