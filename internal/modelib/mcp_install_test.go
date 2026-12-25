package modelib

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func rawServer(s string) json.RawMessage { return json.RawMessage(s) }

func TestInstallMCP(t *testing.T) {
	t.Run("新建统一格式", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		path := filepath.Join(modeDir, mcpName)

		results, err := InstallMCP(libDir, []MCPItem{
			{Name: "zeta", Server: rawServer(`{"command":"z","enabled":true}`), Mode: "demo"},
			{Name: "alpha", Server: rawServer(`{"url":"https://a","headers":{"X":"1"},"enabled":true}`), Mode: "demo"},
		}, false)
		if err != nil {
			t.Fatalf("InstallMCP: %v", err)
		}
		wantResults := []MCPResult{{Name: "zeta", Mode: "demo"}, {Name: "alpha", Mode: "demo"}}
		if !reflect.DeepEqual(results, wantResults) {
			t.Fatalf("results = %#v, 期望 %#v", results, wantResults)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		want := `{
  "mcpServers": {
    "alpha": {
      "url": "https://a",
      "headers": {
        "X": "1"
      },
      "enabled": true
    },
    "zeta": {
      "command": "z",
      "enabled": true
    }
  }
}
`
		if string(data) != want {
			t.Fatalf("mcp.json = %q, 期望 %q", data, want)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("权限 = %o, 期望 600", info.Mode().Perm())
		}
	})

	t.Run("保留已有条目与字段", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		path := writeMCP(t, modeDir, `{"mcpServers":{"old":{"command":"old","enabled":true,"pi":{"timeout":30}},"zeta":{"url":"https://z"}}}`)

		results, err := InstallMCP(libDir, []MCPItem{{Name: "alpha", Server: rawServer(`{"command":"a"}`), Mode: "demo"}}, false)
		if err != nil {
			t.Fatalf("InstallMCP: %v", err)
		}
		if len(results) != 1 || results[0].Skipped {
			t.Fatalf("results = %#v, 期望新写入", results)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := ParseMCP(data)
		if err != nil {
			t.Fatalf("写出的 mcp.json 非法: %v", err)
		}
		if want := []string{"alpha", "old", "zeta"}; !reflect.DeepEqual(cfg.Names(), want) {
			t.Fatalf("服务器 = %#v, 期望 %#v", cfg.Names(), want)
		}
		var old struct {
			Command string         `json:"command"`
			Pi      map[string]any `json:"pi"`
		}
		if err := json.Unmarshal(cfg.Servers["old"], &old); err != nil {
			t.Fatal(err)
		}
		if old.Command != "old" || old.Pi["timeout"] != float64(30) {
			t.Fatalf("已有条目被改动: %#v", old)
		}
		if !strings.HasSuffix(string(data), "\n") {
			t.Fatalf("缺少尾换行: %q", data)
		}
	})

	t.Run("跳过与强制只覆盖该条目", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		path := writeMCP(t, modeDir, `{"mcpServers":{"a":{"command":"old","enabled":false,"pi":{"timeout":5}},"b":{"command":"keep","enabled":true}}}`)
		if err := os.Chmod(path, 0o640); err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		results, err := InstallMCP(libDir, []MCPItem{{Name: "a", Server: rawServer(`{"command":"new","enabled":true}`), Mode: "demo"}}, false)
		if err != nil {
			t.Fatalf("InstallMCP: %v", err)
		}
		if want := []MCPResult{{Name: "a", Mode: "demo", Skipped: true}}; !reflect.DeepEqual(results, want) {
			t.Fatalf("results = %#v, 期望 %#v", results, want)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(before) {
			t.Fatalf("跳过时改动了文件：%q → %q", before, after)
		}

		results, err = InstallMCP(libDir, []MCPItem{{Name: "a", Server: rawServer(`{"command":"new","enabled":true}`), Mode: "demo"}}, true)
		if err != nil {
			t.Fatalf("InstallMCP(force): %v", err)
		}
		if len(results) != 1 || results[0].Skipped {
			t.Fatalf("results = %#v, 期望覆盖", results)
		}
		cfg, err := ParseMCP(mustRead(t, path))
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"a", "b"}; !reflect.DeepEqual(cfg.Names(), want) {
			t.Fatalf("服务器 = %#v, 期望 %#v", cfg.Names(), want)
		}
		var a, b map[string]any
		if err := json.Unmarshal(cfg.Servers["a"], &a); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(cfg.Servers["b"], &b); err != nil {
			t.Fatal(err)
		}
		if a["command"] != "new" || a["enabled"] != true || a["pi"] != nil {
			t.Fatalf("a 未整体替换: %#v", a)
		}
		if b["command"] != "keep" || b["enabled"] != true {
			t.Fatalf("b 被改动: %#v", b)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o640 {
			t.Fatalf("覆盖后权限 = %o, 期望 640", info.Mode().Perm())
		}
	})

	t.Run("多模式各自跳过与新增", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		mkdir(t, libDir, "a", "b")
		writeMCP(t, filepath.Join(libDir, "a"), `{"mcpServers":{"s":{"command":"old"}}}`)

		results, err := InstallMCP(libDir, []MCPItem{
			{Name: "s", Server: rawServer(`{"command":"new"}`), Mode: "a"},
			{Name: "s", Server: rawServer(`{"command":"new"}`), Mode: "b"},
		}, false)
		if err != nil {
			t.Fatalf("InstallMCP: %v", err)
		}
		want := []MCPResult{{Name: "s", Mode: "a", Skipped: true}, {Name: "s", Mode: "b"}}
		if !reflect.DeepEqual(results, want) {
			t.Fatalf("results = %#v, 期望 %#v", results, want)
		}
		cfg, err := ParseMCP(mustRead(t, filepath.Join(libDir, "b", mcpName)))
		if err != nil {
			t.Fatalf("b/mcp.json: %v", err)
		}
		if !reflect.DeepEqual(cfg.Names(), []string{"s"}) {
			t.Fatalf("b 服务器 = %#v", cfg.Names())
		}
	})

	t.Run("非法条目", func(t *testing.T) {
		libDir := newMode(t)
		tests := []struct {
			name  string
			item  MCPItem
			error string
		}{
			{"非法名称", MCPItem{Name: "bad.name", Server: rawServer(`{"command":"x"}`), Mode: "demo"}, "服务器名"},
			{"缺传输方式", MCPItem{Name: "s", Server: rawServer(`{}`), Mode: "demo"}, "必须且只能包含 command 或 url"},
			{"非对象", MCPItem{Name: "s", Server: rawServer(`"x"`), Mode: "demo"}, "必须是对象"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				path := filepath.Join(libDir, "demo", mcpName)
				_, err := InstallMCP(libDir, []MCPItem{tt.item}, false)
				if err == nil || !strings.Contains(err.Error(), tt.error) {
					t.Fatalf("InstallMCP = %v, 期望含 %q", err, tt.error)
				}
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("非法条目写入了文件: %v", err)
				}
			})
		}
	})

	t.Run("归一重名按同名跳过与强制替换", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		path := writeMCP(t, modeDir, `{"mcpServers":{"a_b":{"command":"old"},"keep":{"command":"keep"}}}`)
		before := mustRead(t, path)

		results, err := InstallMCP(libDir, []MCPItem{{Name: "a-b", Server: rawServer(`{"command":"x"}`), Mode: "demo"}}, false)
		if err != nil {
			t.Fatalf("InstallMCP: %v", err)
		}
		if want := []MCPResult{{Name: "a-b", Mode: "demo", Skipped: true}}; !reflect.DeepEqual(results, want) {
			t.Fatalf("results = %#v, 期望 %#v", results, want)
		}
		if got := mustRead(t, path); string(got) != string(before) {
			t.Fatalf("跳过时改动了文件：%q → %q", before, got)
		}

		results, err = InstallMCP(libDir, []MCPItem{{Name: "a-b", Server: rawServer(`{"command":"x"}`), Mode: "demo"}}, true)
		if err != nil {
			t.Fatalf("InstallMCP(force): %v", err)
		}
		if want := []MCPResult{{Name: "a-b", Mode: "demo"}}; !reflect.DeepEqual(results, want) {
			t.Fatalf("results = %#v, 期望 %#v", results, want)
		}
		cfg, err := ParseMCP(mustRead(t, path))
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{"a-b", "keep"}; !reflect.DeepEqual(cfg.Names(), want) {
			t.Fatalf("服务器 = %#v, 期望 %#v", cfg.Names(), want)
		}
		var a, keep map[string]any
		if err := json.Unmarshal(cfg.Servers["a-b"], &a); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(cfg.Servers["keep"], &keep); err != nil {
			t.Fatal(err)
		}
		if a["command"] != "x" || keep["command"] != "keep" {
			t.Fatalf("条目 = %#v, %#v", a, keep)
		}
	})

	t.Run("目标已有非法文件", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		path := writeMCP(t, modeDir, `{"mcpServers":{"s":{}}}`)
		before := mustRead(t, path)

		_, err := InstallMCP(libDir, []MCPItem{{Name: "new", Server: rawServer(`{"command":"x"}`), Mode: "demo"}}, false)
		if !errors.Is(err, ErrInvalidContent) || !strings.Contains(err.Error(), "mcp.json") {
			t.Fatalf("InstallMCP = %v, 期望 ErrInvalidContent", err)
		}
		if got := mustRead(t, path); string(got) != string(before) {
			t.Fatalf("非法目标文件被改动：%q → %q", before, got)
		}
	})

	t.Run("目标模式不存在", func(t *testing.T) {
		libDir := newMode(t)
		_, err := InstallMCP(libDir, []MCPItem{{Name: "s", Server: rawServer(`{"command":"x"}`), Mode: "ghost"}}, false)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("InstallMCP = %v, 期望 ErrNotFound", err)
		}
		if _, err := os.Stat(filepath.Join(libDir, "ghost")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("不存在的模式被创建: %v", err)
		}
	})

	t.Run("符号链接目标 mcp.json", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		target := filepath.Join(t.TempDir(), "target.json")
		if err := os.WriteFile(target, []byte(`{"mcpServers":{"old":{"command":"old"}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		beforeTarget := mustRead(t, target)
		link := filepath.Join(modeDir, mcpName)
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}

		_, err := InstallMCP(libDir, []MCPItem{{Name: "s", Server: rawServer(`{"command":"x"}`), Mode: "demo"}}, false)
		if !errors.Is(err, ErrInvalidContent) || !strings.Contains(err.Error(), "不是普通文件") {
			t.Fatalf("InstallMCP = %v, 期望按非普通文件拒绝", err)
		}
		info, err := os.Lstat(link)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("符号链接被改动: %v, %v", info, err)
		}
		if got := mustRead(t, target); string(got) != string(beforeTarget) {
			t.Fatalf("链接目标被改动：%q → %q", beforeTarget, got)
		}
	})

	t.Run("目标 mcp.json 不可读", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root 忽略权限位")
		}
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		path := writeMCP(t, modeDir, `{"mcpServers":{}}`)
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(path, 0o600) })

		_, err := InstallMCP(libDir, []MCPItem{{Name: "s", Server: rawServer(`{"command":"x"}`), Mode: "demo"}}, false)
		if !errors.Is(err, ErrInvalidContent) || !strings.Contains(err.Error(), "mcp.json") {
			t.Fatalf("InstallMCP = %v, 期望 ErrInvalidContent", err)
		}
	})
}

func TestInstallMCPRollback(t *testing.T) {
	readonly := func(t *testing.T, dir string) {
		t.Helper()
		if os.Geteuid() == 0 {
			t.Skip("root 忽略权限位")
		}
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(dir, 0o700) })
	}

	t.Run("恢复原文件", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		mkdir(t, libDir, "a", "b")
		pathA := writeMCP(t, filepath.Join(libDir, "a"), `{"mcpServers":{"old":{"command":"old","enabled":true}}}`)
		before := mustRead(t, pathA)
		readonly(t, filepath.Join(libDir, "b"))

		_, err := InstallMCP(libDir, []MCPItem{
			{Name: "s", Server: rawServer(`{"command":"x"}`), Mode: "a"},
			{Name: "s", Server: rawServer(`{"command":"x"}`), Mode: "b"},
		}, false)
		if err == nil || !strings.Contains(err.Error(), "写入模式 b 的 mcp.json 失败") || !strings.Contains(err.Error(), "已回滚") {
			t.Fatalf("InstallMCP = %v, 期望失败并回滚", err)
		}
		if got := mustRead(t, pathA); string(got) != string(before) {
			t.Fatalf("回滚后 = %q, 期望 %q", got, before)
		}
		assertNoTmp(t, filepath.Join(libDir, "a"))
		assertNoTmp(t, filepath.Join(libDir, "b"))
	})

	t.Run("删除新建文件", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		mkdir(t, libDir, "a", "b")
		readonly(t, filepath.Join(libDir, "b"))

		_, err := InstallMCP(libDir, []MCPItem{
			{Name: "s", Server: rawServer(`{"command":"x"}`), Mode: "a"},
			{Name: "s", Server: rawServer(`{"command":"x"}`), Mode: "b"},
		}, false)
		if err == nil || !strings.Contains(err.Error(), "已回滚") {
			t.Fatalf("InstallMCP = %v, 期望失败并回滚", err)
		}
		if _, err := os.Stat(filepath.Join(libDir, "a", mcpName)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("回滚未删除新建文件: %v", err)
		}
		assertNoTmp(t, filepath.Join(libDir, "a"))
	})
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func assertNoTmp(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".amode-tmp-") {
			t.Fatalf("%s 残留临时文件 %s", dir, entry.Name())
		}
	}
}
