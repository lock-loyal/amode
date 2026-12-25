package modelib

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

func writeMCP(t *testing.T, modeDir, data string) string {
	t.Helper()
	path := filepath.Join(modeDir, mcpName)
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestParseMCP(t *testing.T) {
	valid := []struct {
		name string
		data string
		want []string
	}{
		{"空", `{"mcpServers":{}}`, nil},
		{"stdio 全字段", `{"mcpServers":{"fs":{"command":"npx","args":["-y","srv"],"env":{"A":"b"},"cwd":"/tmp","enabled":true,"pi":{"timeout":30},"codex":{"startup_timeout_sec":5}}}}`, []string{"fs"}},
		{"http 字段", `{"mcpServers":{"web":{"url":"https://example.com","headers":{"Authorization":"Bearer x"},"enabled":false}}}`, []string{"web"}},
		{"名称字符与排序", `{"mcpServers":{"b":{"command":"x"},"A":{"command":"x"},"a":{"command":"x"},"foo-bar_Baz9":{"command":"x"}}}`, []string{"A", "a", "b", "foo-bar_Baz9"}},
		{"下划线开头名称", `{"mcpServers":{"_srv":{"command":"x"}}}`, []string{"_srv"}},
	}
	for _, tt := range valid {
		t.Run("合法/"+tt.name, func(t *testing.T) {
			cfg, err := ParseMCP([]byte(tt.data))
			if err != nil {
				t.Fatalf("ParseMCP: %v", err)
			}
			if got := cfg.Names(); !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Names = %#v, 期望 %#v", got, tt.want)
			}
		})
	}

	invalid := []struct {
		name     string
		data     string
		contains string
	}{
		{"非 JSON", `nope`, "顶层必须是对象"},
		{"顶层是数组", `[]`, "顶层必须是对象"},
		{"顶层是 null", `null`, "顶层必须是对象"},
		{"顶层语法错", `{`, "顶层无效"},
		{"顶层尾随内容", `{"mcpServers":{}} x`, "顶层无效"},
		{"缺 mcpServers", `{}`, "缺少 mcpServers"},
		{"顶层未知键", `{"mcpServers":{},"x":1}`, `顶层键 "x" 不支持`},
		{"mcpServers 是 null", `{"mcpServers":null}`, "mcpServers必须是对象"},
		{"mcpServers 是数组", `{"mcpServers":[]}`, "mcpServers必须是对象"},
		{"服务器非对象", `{"mcpServers":{"s":"x"}}`, `服务器 "s"必须是对象`},
		{"名称非法点", `{"mcpServers":{"bad.name":{"command":"x"}}}`, "服务器名"},
		{"名称为空", `{"mcpServers":{"":{"command":"x"}}}`, "服务器名"},
		{"名称非法空格", `{"mcpServers":{"a b":{"command":"x"}}}`, "服务器名"},
		{"前导连字符名称", `{"mcpServers":{"-leading":{"command":"x"}}}`, "服务器名"},
		{"纯连字符名称", `{"mcpServers":{"-":{"command":"x"}}}`, "服务器名"},
		{"双连字符名称", `{"mcpServers":{"--":{"command":"x"}}}`, "服务器名"},
		{"归一重名", `{"mcpServers":{"a-b":{"command":"x"},"a_b":{"command":"y"}}}`, "重名"},
		{"顶层重复键", `{"mcpServers":{},"mcpServers":{}}`, "重复键"},
		{"服务器名重复键", `{"mcpServers":{"s":{"command":"a"},"s":{"command":"b"}}}`, "重复键"},
		{"服务器字段重复键", `{"mcpServers":{"s":{"command":"x","command":"y"}}}`, "重复键"},
		{"env 重复键", `{"mcpServers":{"s":{"command":"x","env":{"A":"1","A":"2"}}}}`, "重复键"},
		{"headers 重复键", `{"mcpServers":{"s":{"url":"u","headers":{"X":"1","X":"2"}}}}`, "重复键"},
		{"pi 重复键", `{"mcpServers":{"s":{"command":"x","pi":{"timeout":1,"timeout":2}}}}`, "重复键"},
		{"缺传输方式", `{"mcpServers":{"s":{}}}`, "必须且只能包含 command 或 url"},
		{"双传输方式", `{"mcpServers":{"s":{"command":"x","url":"https://a"}}}`, "必须且只能包含 command 或 url"},
		{"未知字段", `{"mcpServers":{"s":{"command":"x","timeout":1}}}`, `"timeout" 不支持`},
		{"command 非字符串", `{"mcpServers":{"s":{"command":1}}}`, "command 必须是字符串"},
		{"command 是 null", `{"mcpServers":{"s":{"command":null}}}`, "command 必须是字符串"},
		{"url 非字符串", `{"mcpServers":{"s":{"url":true}}}`, "url 必须是字符串"},
		{"cwd 非字符串", `{"mcpServers":{"s":{"command":"x","cwd":[]}}}`, "cwd 必须是字符串"},
		{"args 非数组", `{"mcpServers":{"s":{"command":"x","args":"y"}}}`, "args 必须是字符串数组"},
		{"args 元素非字符串", `{"mcpServers":{"s":{"command":"x","args":[1]}}}`, "args 必须是字符串数组"},
		{"args 元素 null", `{"mcpServers":{"s":{"command":"x","args":[null]}}}`, "args 必须是字符串数组"},
		{"env 非对象", `{"mcpServers":{"s":{"command":"x","env":[]}}}`, "env 必须是字符串映射"},
		{"env 值非字符串", `{"mcpServers":{"s":{"command":"x","env":{"A":true}}}}`, "env 必须是字符串映射"},
		{"env 值 null", `{"mcpServers":{"s":{"command":"x","env":{"A":null}}}}`, "env 必须是字符串映射"},
		{"headers 非对象", `{"mcpServers":{"s":{"url":"u","headers":[]}}}`, "headers 必须是字符串映射"},
		{"headers 值非字符串", `{"mcpServers":{"s":{"url":"u","headers":{"A":1}}}}`, "headers 必须是字符串映射"},
		{"enabled 非布尔", `{"mcpServers":{"s":{"command":"x","enabled":"true"}}}`, "enabled 必须是布尔值"},
		{"enabled 是 null", `{"mcpServers":{"s":{"command":"x","enabled":null}}}`, "enabled 必须是布尔值"},
		{"pi 非对象", `{"mcpServers":{"s":{"command":"x","pi":[]}}}`, "pi必须是对象"},
		{"codex 非对象", `{"mcpServers":{"s":{"url":"u","codex":"x"}}}`, "codex必须是对象"},
		{"pi 重复可移植字段", `{"mcpServers":{"s":{"command":"x","pi":{"command":"y"}}}}`, `不得包含可移植字段 "command"`},
		{"codex 重复可移植字段", `{"mcpServers":{"s":{"url":"u","codex":{"url":"v"}}}}`, `不得包含可移植字段 "url"`},
	}
	for _, tt := range invalid {
		t.Run("非法/"+tt.name, func(t *testing.T) {
			_, err := ParseMCP([]byte(tt.data))
			if err == nil {
				t.Fatalf("ParseMCP(%s) = nil, 期望错误", tt.data)
			}
			if !strings.Contains(err.Error(), tt.contains) {
				t.Fatalf("ParseMCP(%s) = %q, 期望含 %q", tt.data, err, tt.contains)
			}
		})
	}
}

func TestLoadMCP(t *testing.T) {
	t.Run("返回路径与排序名称", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		path := writeMCP(t, modeDir, `{"mcpServers":{"zeta":{"command":"z"},"alpha":{"url":"https://a"}}}`)

		m, err := Load(libDir, "demo")
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if m.MCP != path {
			t.Fatalf("MCP = %q, 期望 %q", m.MCP, path)
		}
		if want := []string{"alpha", "zeta"}; !reflect.DeepEqual(m.MCPServers, want) {
			t.Fatalf("MCPServers = %#v, 期望 %#v", m.MCPServers, want)
		}
	})

	t.Run("空 mcpServers 合法", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		path := writeMCP(t, modeDir, `{"mcpServers":{}}`)

		m, err := Load(libDir, "demo")
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if m.MCP != path {
			t.Fatalf("MCP = %q, 期望 %q", m.MCP, path)
		}
		if len(m.MCPServers) != 0 {
			t.Fatalf("MCPServers = %#v, 期望空", m.MCPServers)
		}
	})

	t.Run("缺失表示无 MCP", func(t *testing.T) {
		libDir := newMode(t)
		m, err := Load(libDir, "demo")
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if m.MCP != "" || len(m.MCPServers) != 0 {
			t.Fatalf("MCP = %q, MCPServers = %#v, 期望空", m.MCP, m.MCPServers)
		}
	})

	t.Run("非法内容含文件名与原因", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		writeMCP(t, modeDir, `{"mcpServers":{"s":{}}}`)

		_, err := Load(libDir, "demo")
		if !errors.Is(err, ErrInvalidContent) {
			t.Fatalf("Load = %v, 期望 ErrInvalidContent", err)
		}
		for _, want := range []string{"mcp.json", "必须且只能包含 command 或 url"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("错误 %q 未包含 %q", err, want)
			}
		}
	})

	t.Run("mcp.json 是目录", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		mkdir(t, modeDir, mcpName)

		_, err := Load(libDir, "demo")
		if !errors.Is(err, ErrInvalidContent) || !strings.Contains(err.Error(), "mcp.json") || !strings.Contains(err.Error(), "不是普通文件") {
			t.Fatalf("Load = %v, 期望非普通文件错误", err)
		}
	})

	t.Run("mcp.json 是 FIFO", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		if err := syscall.Mkfifo(filepath.Join(modeDir, mcpName), 0o600); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := Load(libDir, "demo")
			done <- err
		}()
		select {
		case err := <-done:
			if !errors.Is(err, ErrInvalidContent) {
				t.Fatalf("Load = %v, 期望 ErrInvalidContent", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("Load 在 FIFO 上阻塞")
		}
	})

	t.Run("符号链接 mcp.json", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		target := filepath.Join(t.TempDir(), "real.json")
		if err := os.WriteFile(target, []byte(`{"mcpServers":{}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(modeDir, mcpName)
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}

		_, err := Load(libDir, "demo")
		if !errors.Is(err, ErrInvalidContent) || !strings.Contains(err.Error(), "mcp.json") || !strings.Contains(err.Error(), "不是普通文件") {
			t.Fatalf("Load = %v, 期望符号链接按非普通文件拒绝", err)
		}
		info, err := os.Lstat(link)
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("符号链接被改动: %v, %v", info, err)
		}
	})

	t.Run("悬空符号链接 mcp.json", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		link := filepath.Join(modeDir, mcpName)
		if err := os.Symlink(filepath.Join(t.TempDir(), "missing.json"), link); err != nil {
			t.Fatal(err)
		}

		_, err := Load(libDir, "demo")
		if !errors.Is(err, ErrInvalidContent) || !strings.Contains(err.Error(), "不是普通文件") {
			t.Fatalf("Load = %v, 期望悬空符号链接按非普通文件拒绝", err)
		}
	})

	t.Run("不可读", func(t *testing.T) {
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

		_, err := Load(libDir, "demo")
		if !errors.Is(err, ErrInvalidContent) || !strings.Contains(err.Error(), "mcp.json") {
			t.Fatalf("Load = %v, 期望 ErrInvalidContent", err)
		}
	})

	t.Run("Resolve 不校验顶层但读取 MCP", func(t *testing.T) {
		libDir := newMode(t)
		modeDir := filepath.Join(libDir, "demo")
		touch(t, modeDir, "foo.txt")
		path := writeMCP(t, modeDir, `{"mcpServers":{"s":{"command":"x"}}}`)

		m, err := Resolve(libDir, "demo")
		if err != nil {
			t.Fatalf("Resolve: %v", err)
		}
		if m.MCP != path || !reflect.DeepEqual(m.MCPServers, []string{"s"}) {
			t.Fatalf("Mode = %#v, 期望 MCP %s 与服务器 s", m, path)
		}
		if _, err := Load(libDir, "demo"); !errors.Is(err, ErrInvalidContent) {
			t.Fatalf("Load = %v, 期望 ErrInvalidContent", err)
		}
	})
}

func TestCreateDoesNotCreateMCP(t *testing.T) {
	libDir := filepath.Join(t.TempDir(), "modes")
	if err := Create(libDir, "demo"); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := os.Stat(filepath.Join(libDir, "demo", mcpName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("init 创建了 mcp.json: %v", err)
	}
}

func TestPortableMCPFields(t *testing.T) {
	want := []string{"command", "args", "env", "cwd", "url", "headers", "enabled"}
	got := PortableMCPFields()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("PortableMCPFields = %v, 期望 %v", got, want)
	}
	got[0] = "changed"
	if next := PortableMCPFields(); next[0] != "command" {
		t.Fatalf("PortableMCPFields 返回了内部切片：%v", next)
	}
	for _, name := range want {
		if !IsPortableMCPField(name) {
			t.Fatalf("IsPortableMCPField(%q) = false", name)
		}
	}
	for _, name := range []string{"pi", "codex", "timeout", ""} {
		if IsPortableMCPField(name) {
			t.Fatalf("IsPortableMCPField(%q) = true", name)
		}
	}
}
