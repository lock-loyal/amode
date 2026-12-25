package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"amode/internal/selector"
)

func TestParseAddMcp(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want addMcpOptions
		ok   bool
	}{
		{
			"单条 stdio",
			[]string{"fs", "--", "npx", "-y", "srv"},
			addMcpOptions{Name: "fs", Command: []string{"npx", "-y", "srv"}},
			true,
		},
		{
			"单条 HTTP 内联与重复 flag",
			[]string{"--url=https://a", "--header", "X=1", "--header=Y=2", "-m", "a", "-m=b", "--force", "web"},
			addMcpOptions{Name: "web", URL: "https://a", URLSet: true, Headers: []string{"X=1", "Y=2"}, Modes: []string{"a", "b"}, Force: true},
			true,
		},
		{
			"stdio 环境与 cwd",
			[]string{"fs", "--env=K=V", "--cwd", "/tmp", "--", "cmd", "arg"},
			addMcpOptions{Name: "fs", Command: []string{"cmd", "arg"}, Env: []string{"K=V"}, CWD: "/tmp", CWDSet: true},
			true,
		},
		{
			"批量",
			[]string{"--from", "m.json", "--server", "a", "--server=b", "-m=x", "--force"},
			addMcpOptions{From: "m.json", FromSet: true, Servers: []string{"a", "b"}, Modes: []string{"x"}, Force: true},
			true,
		},
		{
			"批量 flag 顺序任意",
			[]string{"--server", "a", "--from=m.json"},
			addMcpOptions{From: "m.json", FromSet: true, Servers: []string{"a"}},
			true,
		},
		{
			"下划线开头名称",
			[]string{"_srv", "--url=https://a"},
			addMcpOptions{Name: "_srv", URL: "https://a", URLSet: true},
			true,
		},
		{"缺参数", nil, addMcpOptions{}, false},
		{"缺传输方式", []string{"fs"}, addMcpOptions{}, false},
		{"两种传输方式", []string{"fs", "--url", "u", "--", "cmd"}, addMcpOptions{}, false},
		{"stdio 用 header", []string{"fs", "--header", "X=1", "--", "cmd"}, addMcpOptions{}, false},
		{"HTTP 用 env", []string{"fs", "--url", "u", "--env", "K=V"}, addMcpOptions{}, false},
		{"HTTP 用 cwd", []string{"fs", "--url", "u", "--cwd", "/tmp"}, addMcpOptions{}, false},
		{"批量混单条名称", []string{"fs", "--from", "m.json"}, addMcpOptions{}, false},
		{"批量混 url", []string{"--from", "m.json", "--url", "u"}, addMcpOptions{}, false},
		{"批量混命令", []string{"--from", "m.json", "--", "cmd"}, addMcpOptions{}, false},
		{"批量混 header", []string{"--from", "m.json", "--header", "X=1"}, addMcpOptions{}, false},
		{"批量混 env", []string{"--from", "m.json", "--env", "K=V"}, addMcpOptions{}, false},
		{"批量混 cwd", []string{"--from", "m.json", "--cwd", "/tmp"}, addMcpOptions{}, false},
		{"单条用 server", []string{"fs", "--url", "u", "--server", "a"}, addMcpOptions{}, false},
		{"多余位置参数", []string{"a", "b", "--url", "u"}, addMcpOptions{}, false},
		{"空命令", []string{"fs", "--"}, addMcpOptions{}, false},
		{"空命令首项", []string{"fs", "--", "", "x"}, addMcpOptions{}, false},
		{"未知 flag", []string{"fs", "--url", "u", "--x"}, addMcpOptions{}, false},
		{"缺 flag 值", []string{"fs", "--url"}, addMcpOptions{}, false},
		{"force 内联", []string{"fs", "--url", "u", "--force=true"}, addMcpOptions{}, false},
		{"from 空值", []string{"--from="}, addMcpOptions{}, false},
		{"裸双横线无名称", []string{"--", "echo"}, addMcpOptions{}, false},
		{"空位置参数", []string{"", "fs", "--url", "u"}, addMcpOptions{}, false},
		{"仅空位置参数", []string{"", "--url", "u"}, addMcpOptions{}, false},
		{"前导连字符名称", []string{"-leading", "--url", "u"}, addMcpOptions{}, false},
		{"单独连字符名称", []string{"-", "--url", "u"}, addMcpOptions{}, false},
		{"重复 url", []string{"fs", "--url", "a", "--url", "b"}, addMcpOptions{}, false},
		{"重复 cwd", []string{"fs", "--cwd", "/a", "--cwd", "/b", "--", "cmd"}, addMcpOptions{}, false},
		{"重复 from", []string{"--from", "a", "--from", "b"}, addMcpOptions{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseAddMcp(tt.args)
			if ok != tt.ok || (ok && !reflect.DeepEqual(got, tt.want)) {
				t.Fatalf("parseAddMcp(%q) = %#v, %v, 期望 %#v, %v", tt.args, got, ok, tt.want, tt.ok)
			}
		})
	}
}

// mcpServers 读回模式 mcp.json 的服务器映射，并确认顶层仅有 mcpServers。
func mcpServers(t *testing.T, path string) map[string]map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s: %v", path, err)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("解析 %s: %v", path, err)
	}
	if len(doc) != 1 || doc["mcpServers"] == nil {
		t.Fatalf("%s 顶层不是仅 mcpServers: %s", path, data)
	}
	var servers map[string]map[string]any
	if err := json.Unmarshal(doc["mcpServers"], &servers); err != nil {
		t.Fatalf("解析 %s mcpServers: %v", path, err)
	}
	return servers
}

func TestAddMcp(t *testing.T) {
	t.Run("单条 stdio", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "work", "MODE.md")

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "fs", "-m", "work", "--", "npx", "-y", "srv")
		if code != 0 || stderr != "" || stdout != "已添加 fs 到 work\n" {
			t.Fatalf("add mcp = %q, %q, %d", stdout, stderr, code)
		}
		path := filepath.Join(modeDir, "mcp.json")
		servers := mcpServers(t, path)
		if len(servers) != 1 {
			t.Fatalf("服务器 = %#v", servers)
		}
		fs := servers["fs"]
		if fs["command"] != "npx" || fs["enabled"] != true {
			t.Fatalf("fs = %#v", fs)
		}
		if want := []any{"-y", "srv"}; !reflect.DeepEqual(fs["args"], want) {
			t.Fatalf("args = %#v, 期望 %#v", fs["args"], want)
		}
		if _, ok := fs["env"]; ok {
			t.Fatalf("未给 --env 却写入 env: %#v", fs)
		}
		if _, ok := fs["cwd"]; ok {
			t.Fatalf("未给 --cwd 却写入 cwd: %#v", fs)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(data), "{\n  \"mcpServers\": {\n") || !strings.HasSuffix(string(data), "\n") {
			t.Fatalf("格式不是 2 空格缩进加尾换行: %q", data)
		}
	})

	t.Run("单条 stdio env 与 cwd", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "work", "MODE.md")

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "fs", "--env", "A=1", "--env", "B=x=y", "--cwd", "/tmp", "-m", "work", "--", "echo", "hi")
		if code != 0 || stderr != "" || stdout != "已添加 fs 到 work\n" {
			t.Fatalf("add mcp = %q, %q, %d", stdout, stderr, code)
		}
		fs := mcpServers(t, filepath.Join(modeDir, "mcp.json"))["fs"]
		if fs["command"] != "echo" || fs["cwd"] != "/tmp" || fs["enabled"] != true {
			t.Fatalf("fs = %#v", fs)
		}
		if want := []any{"hi"}; !reflect.DeepEqual(fs["args"], want) {
			t.Fatalf("args = %#v, 期望 %#v", fs["args"], want)
		}
		if want := map[string]any{"A": "1", "B": "x=y"}; !reflect.DeepEqual(fs["env"], want) {
			t.Fatalf("env = %#v, 期望 %#v", fs["env"], want)
		}
	})

	t.Run("单条 HTTP", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "work", "MODE.md")

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "web", "--url", "https://example.com/mcp", "--header", "X-Token=abc", "-m", "work")
		if code != 0 || stderr != "" || stdout != "已添加 web 到 work\n" {
			t.Fatalf("add mcp = %q, %q, %d", stdout, stderr, code)
		}
		web := mcpServers(t, filepath.Join(modeDir, "mcp.json"))["web"]
		if web["url"] != "https://example.com/mcp" || web["enabled"] != true {
			t.Fatalf("web = %#v", web)
		}
		if want := map[string]any{"X-Token": "abc"}; !reflect.DeepEqual(web["headers"], want) {
			t.Fatalf("headers = %#v, 期望 %#v", web["headers"], want)
		}
		if _, ok := web["command"]; ok {
			t.Fatalf("HTTP 条目含 command: %#v", web)
		}
	})

	t.Run("批量默认全部与筛选", func(t *testing.T) {
		e := newEnv(t)
		alpha := e.writeMode(t, "alpha", "MODE.md")
		zeta := e.writeMode(t, "zeta", "MODE.md")
		source := filepath.Join(t.TempDir(), "mcp.json")
		writeContent(t, source, `{"mcpServers":{"zeta":{"command":"z","enabled":true},"alpha":{"url":"https://a"}}}`)

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "--from", source, "-m", "alpha", "-m", "zeta")
		want := "已添加 alpha 到 alpha\n已添加 alpha 到 zeta\n已添加 zeta 到 alpha\n已添加 zeta 到 zeta\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("add mcp = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		for _, dir := range []string{alpha, zeta} {
			servers := mcpServers(t, filepath.Join(dir, "mcp.json"))
			if len(servers) != 2 || servers["alpha"]["url"] != "https://a" || servers["zeta"]["command"] != "z" {
				t.Fatalf("%s 服务器 = %#v", dir, servers)
			}
		}

		e2 := newEnv(t)
		modeDir := e2.writeMode(t, "work", "MODE.md")
		stdout, stderr, code = e2.run(t, t.TempDir(), "add", "mcp", "--from", source, "--server", "zeta", "--server", "zeta", "-m", "work")
		if code != 0 || stderr != "" || stdout != "已添加 zeta 到 work\n" {
			t.Fatalf("筛选 add mcp = %q, %q, %d", stdout, stderr, code)
		}
		servers := mcpServers(t, filepath.Join(modeDir, "mcp.json"))
		if _, ok := servers["zeta"]; !ok || len(servers) != 1 {
			t.Fatalf("服务器 = %#v, 期望仅 zeta", servers)
		}
	})

	t.Run("批量保留已有服务器", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "work", "MODE.md")
		writeContent(t, filepath.Join(modeDir, "mcp.json"), `{"mcpServers":{"legacy":{"command":"old","enabled":true,"pi":{"timeout":30}}}}`)
		source := filepath.Join(t.TempDir(), "mcp.json")
		writeContent(t, source, `{"mcpServers":{"new":{"url":"https://new","enabled":true}}}`)

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "--from", source, "-m", "work")
		if code != 0 || stderr != "" || stdout != "已添加 new 到 work\n" {
			t.Fatalf("add mcp = %q, %q, %d", stdout, stderr, code)
		}
		servers := mcpServers(t, filepath.Join(modeDir, "mcp.json"))
		if len(servers) != 2 || servers["legacy"]["command"] != "old" || servers["new"]["url"] != "https://new" {
			t.Fatalf("服务器 = %#v", servers)
		}
		pi, ok := servers["legacy"]["pi"].(map[string]any)
		if !ok || pi["timeout"] != float64(30) {
			t.Fatalf("legacy 的 pi 字段丢失: %#v", servers["legacy"])
		}
	})

	t.Run("批量空来源非法内容与未知 server", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "work", "MODE.md")
		path := filepath.Join(modeDir, "mcp.json")

		empty := filepath.Join(t.TempDir(), "empty.json")
		writeContent(t, empty, `{"mcpServers":{}}`)
		_, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "--from", empty, "-m", "work")
		if code != 1 || !strings.Contains(stderr, "为空") {
			t.Fatalf("空来源 = %q, %d", stderr, code)
		}

		blank := filepath.Join(t.TempDir(), "blank.json")
		writeContent(t, blank, " \n")
		_, stderr, code = e.run(t, t.TempDir(), "add", "mcp", "--from", blank, "-m", "work")
		if code != 1 || !strings.Contains(stderr, "为空") || !strings.Contains(stderr, blank) {
			t.Fatalf("空白来源 = %q, %d", stderr, code)
		}

		bad := filepath.Join(t.TempDir(), "bad.json")
		writeContent(t, bad, `{"mcpServers":{"s":{"command":"x","bad":1}}}`)
		_, stderr, code = e.run(t, t.TempDir(), "add", "mcp", "--from", bad, "-m", "work")
		if code != 1 || !strings.Contains(stderr, bad) || !strings.Contains(stderr, "不支持") {
			t.Fatalf("非法来源 = %q, %d", stderr, code)
		}

		dup := filepath.Join(t.TempDir(), "dup.json")
		writeContent(t, dup, `{"mcpServers":{"s":{"command":"x","command":"y"}}}`)
		_, stderr, code = e.run(t, t.TempDir(), "add", "mcp", "--from", dup, "-m", "work")
		if code != 1 || !strings.Contains(stderr, "重复键") {
			t.Fatalf("重复键来源 = %q, %d", stderr, code)
		}

		valid := filepath.Join(t.TempDir(), "valid.json")
		writeContent(t, valid, `{"mcpServers":{"s":{"command":"x"}}}`)
		_, stderr, code = e.run(t, t.TempDir(), "add", "mcp", "--from", valid, "--server", "ghost", "-m", "work")
		if code != 1 || !strings.Contains(stderr, "ghost") || !strings.Contains(stderr, "不在来源内") || !strings.Contains(stderr, "s") {
			t.Fatalf("未知 server = %q, %d", stderr, code)
		}

		missing := filepath.Join(t.TempDir(), "missing.json")
		_, stderr, code = e.run(t, t.TempDir(), "add", "mcp", "--from", missing, "-m", "work")
		if code != 1 || !strings.Contains(stderr, missing) || !strings.Contains(stderr, "读取来源") {
			t.Fatalf("缺来源 = %q, %d", stderr, code)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("失败时写入了 mcp.json: %v", err)
		}
	})

	t.Run("跳过与强制覆盖", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "work", "MODE.md")
		path := filepath.Join(modeDir, "mcp.json")
		writeContent(t, path, `{"mcpServers":{"fs":{"command":"old","enabled":false},"keep":{"command":"keep","enabled":true}}}`)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "fs", "-m", "work", "--", "npx", "new")
		if code != 0 || stderr != "" || stdout != "跳过 fs 到 work（已存在，--force 覆盖）\n" {
			t.Fatalf("跳过 = %q, %q, %d", stdout, stderr, code)
		}
		if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
			t.Fatalf("跳过时改动了文件: %q, %v", after, err)
		}

		stdout, stderr, code = e.run(t, t.TempDir(), "add", "mcp", "fs", "--force", "-m", "work", "--", "npx", "new")
		if code != 0 || stderr != "" || stdout != "已添加 fs 到 work\n" {
			t.Fatalf("覆盖 = %q, %q, %d", stdout, stderr, code)
		}
		servers := mcpServers(t, path)
		if len(servers) != 2 || servers["fs"]["command"] != "npx" || servers["fs"]["enabled"] != true {
			t.Fatalf("覆盖结果 = %#v", servers)
		}
		if servers["keep"]["command"] != "keep" {
			t.Fatalf("其他条目被改动: %#v", servers)
		}
	})

	t.Run("归一重名跳过与强制替换", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "work", "MODE.md")
		path := filepath.Join(modeDir, "mcp.json")
		writeContent(t, path, `{"mcpServers":{"a_b":{"command":"old","enabled":true},"keep":{"command":"keep"}}}`)
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "a-b", "--url", "https://x", "-m", "work")
		if code != 0 || stderr != "" || stdout != "跳过 a-b 到 work（已存在，--force 覆盖）\n" {
			t.Fatalf("跳过 = %q, %q, %d", stdout, stderr, code)
		}
		if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
			t.Fatalf("跳过时改动了文件: %q, %v", after, err)
		}

		stdout, stderr, code = e.run(t, t.TempDir(), "add", "mcp", "a-b", "--force", "--url", "https://x", "-m", "work")
		if code != 0 || stderr != "" || stdout != "已添加 a-b 到 work\n" {
			t.Fatalf("覆盖 = %q, %q, %d", stdout, stderr, code)
		}
		servers := mcpServers(t, path)
		if len(servers) != 2 || servers["a-b"]["url"] != "https://x" || servers["keep"]["command"] != "keep" {
			t.Fatalf("覆盖结果 = %#v", servers)
		}
		if _, ok := servers["a_b"]; ok {
			t.Fatalf("旧拼写 a_b 未移除: %#v", servers)
		}
	})

	t.Run("符号链接 mcp.json", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "work", "MODE.md")
		target := filepath.Join(t.TempDir(), "real.json")
		writeContent(t, target, `{"mcpServers":{"old":{"command":"old"}}}`)
		before, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(modeDir, "mcp.json")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "fs", "--url", "https://x", "-m", "work")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "mcp.json") || !strings.Contains(stderr, "不是普通文件") {
			t.Fatalf("add mcp = %q, %q, %d", stdout, stderr, code)
		}
		if after, err := os.ReadFile(target); err != nil || string(after) != string(before) {
			t.Fatalf("链接目标被改动: %q, %v", after, err)
		}
		if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("符号链接被改动: %v, %v", info, err)
		}
	})

	t.Run("非法语义参数", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "work", "MODE.md")
		path := filepath.Join(modeDir, "mcp.json")
		tests := []struct {
			name     string
			args     []string
			contains string
		}{
			{"header 格式", []string{"add", "mcp", "fs", "--url", "u", "--header", "bad", "-m", "work"}, "KEY=VALUE"},
			{"env 格式", []string{"add", "mcp", "fs", "--env", "=v", "-m", "work", "--", "cmd"}, "KEY=VALUE"},
			{"env 重复键", []string{"add", "mcp", "fs", "--env", "A=1", "--env", "A=2", "-m", "work", "--", "cmd"}, "重复"},
			{"header 重复键", []string{"add", "mcp", "fs", "--url", "u", "--header", "X=1", "--header", "X=2", "-m", "work"}, "重复"},
			{"名称非法", []string{"add", "mcp", "bad.name", "--url", "u", "-m", "work"}, "服务器名"},
			{"空 URL", []string{"add", "mcp", "fs", "--url=", "-m", "work"}, "url"},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				stdout, stderr, code := e.run(t, t.TempDir(), tt.args...)
				if code != 1 || stdout != "" || !strings.Contains(stderr, tt.contains) {
					t.Fatalf("args %q = %q, %q, %d, 期望含 %q", tt.args, stdout, stderr, code, tt.contains)
				}
			})
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("非法参数写入了 mcp.json: %v", err)
		}
	})

	t.Run("用法错误", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "work", "MODE.md")
		tests := [][]string{
			{"add", "mcp"},
			{"add", "mcp", "fs"},
			{"add", "mcp", "fs", "--url", "u", "--", "cmd"},
			{"add", "mcp", "fs", "--url", "u", "--env", "K=V"},
			{"add", "mcp", "fs", "--header", "K=V", "--", "cmd"},
			{"add", "mcp", "fs", "--from", "m.json"},
			{"add", "mcp", "fs", "--url", "u", "--unknown"},
			{"add", "mcp", "fs", "--url", "a", "--url", "b", "-m", "work"},
			{"add", "mcp", "fs", "--cwd", "/a", "--cwd", "/b", "-m", "work", "--", "cmd"},
			{"add", "mcp", "--from", "a", "--from", "b", "-m", "work"},
			{"add", "mcp", "", "fs", "--url", "u", "-m", "work"},
			{"add", "mcp", "-", "--url", "u", "-m", "work"},
			{"add", "mcp", "-leading", "--url", "u", "-m", "work"},
		}
		for _, args := range tests {
			t.Run(strings.Join(args, " "), func(t *testing.T) {
				stdout, stderr, code := e.run(t, t.TempDir(), args...)
				if code != 1 || stdout != "" || !strings.Contains(stderr, "用法：") {
					t.Fatalf("args %q = %q, %q, %d, 期望用法错误", args, stdout, stderr, code)
				}
			})
		}
		if _, err := os.Stat(filepath.Join(modeDir, "mcp.json")); !os.IsNotExist(err) {
			t.Fatalf("用法错误写入了 mcp.json: %v", err)
		}
	})

	t.Run("目标模式与选择校验", func(t *testing.T) {
		t.Run("模式不存在", func(t *testing.T) {
			e := newEnv(t)
			e.writeMode(t, "work", "MODE.md")
			_, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "fs", "--url", "u", "-m", "ghost")
			if code != 1 || !strings.Contains(stderr, "模式 ghost 不存在") {
				t.Fatalf("add mcp = %q, %d", stderr, code)
			}
		})

		t.Run("模式库为空", func(t *testing.T) {
			e := newEnv(t)
			_, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "fs", "--url", "u", "-m", "work")
			if code != 1 || !strings.Contains(stderr, "模式库为空") {
				t.Fatalf("add mcp = %q, %d", stderr, code)
			}
		})

		t.Run("非 TTY 缺 -m", func(t *testing.T) {
			e := newEnv(t)
			e.writeMode(t, "work", "MODE.md")
			stdout, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "fs", "--url", "u")
			if code != 1 || stdout != "" || !strings.Contains(stderr, "-m") || !strings.Contains(stderr, "终端") {
				t.Fatalf("add mcp = %q, %q, %d", stdout, stderr, code)
			}
		})

		t.Run("目标 mcp.json 非法", func(t *testing.T) {
			e := newEnv(t)
			modeDir := e.writeMode(t, "work", "MODE.md")
			path := filepath.Join(modeDir, "mcp.json")
			writeContent(t, path, `{"mcpServers":{"s":{}}}`)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			stdout, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "fs", "--url", "u", "-m", "work")
			if code != 1 || stdout != "" || !strings.Contains(stderr, "mcp.json") || !strings.Contains(stderr, "必须且只能包含 command 或 url") {
				t.Fatalf("add mcp = %q, %q, %d", stdout, stderr, code)
			}
			if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
				t.Fatalf("目标非法文件被改动: %q, %v", after, err)
			}
		})
	})

	t.Run("项目同步入口", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		before := snapshot(t, work)

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "fs", "--url", "https://fs", "-m", "demo")
		want := "已添加 fs 到 demo\n绑定项目未同步，需重新 amode apply 生效：\n  " + realPath(t, work) + "\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("add mcp = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("非 TTY 修改了项目：%v → %v", before, after)
		}
	})
}

func TestAddMcpRollback(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 忽略权限位")
	}
	e := newEnv(t)
	modeA := e.writeMode(t, "a", "MODE.md")
	modeB := e.writeMode(t, "b", "MODE.md")
	pathA := filepath.Join(modeA, "mcp.json")
	writeContent(t, pathA, `{"mcpServers":{"old":{"command":"old","enabled":true}}}`)
	before, err := os.ReadFile(pathA)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(modeB, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(modeB, 0o700) })

	stdout, stderr, code := e.run(t, t.TempDir(), "add", "mcp", "s", "--url", "https://x", "-m", "a", "-m", "b")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "已回滚") {
		t.Fatalf("add mcp = %q, %q, %d, 期望失败并回滚", stdout, stderr, code)
	}
	if after, err := os.ReadFile(pathA); err != nil || string(after) != string(before) {
		t.Fatalf("回滚后 a/mcp.json = %q, %v, 期望 %q", after, err, before)
	}
	if _, err := os.Stat(filepath.Join(modeB, "mcp.json")); !os.IsNotExist(err) {
		t.Fatalf("b/mcp.json 不应存在: %v", err)
	}
	for _, dir := range []string{modeA, modeB} {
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
}

func TestAddMcpInteractive(t *testing.T) {
	t.Run("选择文案与落地", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "a", "MODE.md")
		modeB := e.writeMode(t, "b", "MODE.md")
		got := withSelector(t, selectCall{indexes: []int{1}})

		var code int
		var errOut string
		out := captureStdout(t, func() {
			errOut = captureStderr(t, func() { code = runAddMcp([]string{"s", "--url", "https://x"}) })
		})
		if code != 0 || out != "已添加 s 到 b\n" || errOut != "" {
			t.Fatalf("runAddMcp = %q, %q, %d", out, errOut, code)
		}
		calls := *got
		if len(calls) != 1 {
			t.Fatalf("选择器调用 %d 次, 期望 1 次", len(calls))
		}
		wantItems := []selector.Item{{Label: "a"}, {Label: "b"}}
		if !reflect.DeepEqual(calls[0].items, wantItems) {
			t.Fatalf("模式条目 = %#v, 期望 %#v", calls[0].items, wantItems)
		}
		wantOpts := selector.Options{Title: "mcp 安装到模式库", ListTitle: "请选择需要安装到的模式", Unit: "模式"}
		if calls[0].opts != wantOpts {
			t.Fatalf("选择器选项 = %#v, 期望 %#v", calls[0].opts, wantOpts)
		}
		if _, err := os.Stat(filepath.Join(modeB, "mcp.json")); err != nil {
			t.Fatalf("b/mcp.json 未创建: %v", err)
		}
		if _, err := os.Stat(e.path("modes", "a", "mcp.json")); !os.IsNotExist(err) {
			t.Fatalf("未勾选的模式被写入: %v", err)
		}
	})

	t.Run("取消", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "a", "MODE.md")
		withSelector(t, selectCall{err: selector.ErrCancelled})
		before := layout(t, e.path("modes"))

		var code int
		out := captureStdout(t, func() { code = runAddMcp([]string{"s", "--url", "https://x"}) })
		if code != 0 || out != "已取消\n" {
			t.Fatalf("runAddMcp = %q, %d, 期望已取消与退出码 0", out, code)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("未勾选", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "a", "MODE.md")
		withSelector(t, selectCall{indexes: []int{}})
		before := layout(t, e.path("modes"))

		var code int
		out := captureStdout(t, func() { code = runAddMcp([]string{"s", "--url", "https://x"}) })
		if code != 0 || out != "未选择任何模式\n" {
			t.Fatalf("runAddMcp = %q, %d, 期望未选择任何模式与退出码 0", out, code)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})
}
