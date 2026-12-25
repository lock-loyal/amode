package projwrite

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestImportProjectMCP(t *testing.T) {
	t.Run("Pi 反译与仅覆盖跳过", func(t *testing.T) {
		project := t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{
  "$schema": "schema.json",
  "autoEnableCodemode": true,
  "other": 1,
  "mcpServers": {
    "override": {"enabled": false},
    "fs": {"command": "npx", "args": ["-y", "srv"], "cwd": "/tmp", "env": {"A": "b"}, "enabled": true, "timeout": 30, "exposure": "direct"},
    "web": {"url": "https://x", "headers": {"X": "1"}, "oauth": {"clientId": "c"}}
  }
}`)

		servers, skipped, err := ImportProjectMCP(project)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(skipped, []string{"override"}) {
			t.Fatalf("skipped = %v, 期望 [override]", skipped)
		}
		if len(servers) != 2 {
			t.Fatalf("servers = %v, 期望 2 项", servers)
		}
		wantFS := map[string]any{
			"command": "npx",
			"args":    []any{"-y", "srv"},
			"cwd":     "/tmp",
			"env":     map[string]any{"A": "b"},
			"enabled": true,
			"pi": map[string]any{
				"timeout":  json.Number("30"),
				"exposure": "direct",
			},
		}
		if got := decodedMap(t, servers["fs"]); !reflect.DeepEqual(got, wantFS) {
			t.Fatalf("fs = %#v, 期望 %#v", got, wantFS)
		}
		wantWeb := map[string]any{
			"url":     "https://x",
			"headers": map[string]any{"X": "1"},
			"pi":      map[string]any{"oauth": map[string]any{"clientId": "c"}},
		}
		if got := decodedMap(t, servers["web"]); !reflect.DeepEqual(got, wantWeb) {
			t.Fatalf("web = %#v, 期望 %#v", got, wantWeb)
		}
	})

	t.Run("Codex 反译字段映射", func(t *testing.T) {
		project := t.TempDir()
		writePath(t, filepath.Join(project, CodexConfigRel), `# 注释
[other]
x = 1

[mcp_servers.fs]
command = "npx"
args = ["-y", "srv"]
cwd = "/tmp"
env = { LITERAL = "a" }
env_vars = ["TOKEN"]
enabled = true
env_http_headers = { Authorization = "AUTH_TOKEN" }
http_headers = { X = "1" }
bearer_token_env_var = "TOKEN"
tool_timeout_sec = 20
tools = [{ name = "search" }]
`)

		servers, skipped, err := ImportProjectMCP(project)
		if err != nil {
			t.Fatal(err)
		}
		if len(skipped) != 0 || len(servers) != 1 {
			t.Fatalf("servers = %v, skipped = %v", servers, skipped)
		}
		want := map[string]any{
			"command": "npx",
			"args":    []any{"-y", "srv"},
			"cwd":     "/tmp",
			"env":     map[string]any{"LITERAL": "a", "TOKEN": "${TOKEN}"},
			"enabled": true,
			"headers": map[string]any{"X": "1", "Authorization": "${AUTH_TOKEN}"},
			"codex": map[string]any{
				"bearer_token_env_var": "TOKEN",
				"tool_timeout_sec":     json.Number("20"),
				"tools":                []any{map[string]any{"name": "search"}},
			},
		}
		if got := decodedMap(t, servers["fs"]); !reflect.DeepEqual(got, want) {
			t.Fatalf("fs = %#v, 期望 %#v", got, want)
		}
	})

	t.Run("同名合并与专属对象", func(t *testing.T) {
		project := t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{
			"fs":{"command":"npx","args":["-y"],"env":{"A":"1"},"timeout":5},
			"web":{"url":"https://x"}
		}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), `[mcp_servers.fs]
command = "npx"
args = ["-y"]
env = { A = "1" }
tool_timeout_sec = 9

[mcp_servers.other]
command = "codex-only"
`)

		servers, skipped, err := ImportProjectMCP(project)
		if err != nil {
			t.Fatal(err)
		}
		if len(skipped) != 0 || len(servers) != 3 {
			t.Fatalf("servers = %v, skipped = %v", servers, skipped)
		}
		wantFS := map[string]any{
			"command": "npx",
			"args":    []any{"-y"},
			"env":     map[string]any{"A": "1"},
			"pi":      map[string]any{"timeout": json.Number("5")},
			"codex":   map[string]any{"tool_timeout_sec": json.Number("9")},
		}
		if got := decodedMap(t, servers["fs"]); !reflect.DeepEqual(got, wantFS) {
			t.Fatalf("fs = %#v, 期望 %#v", got, wantFS)
		}
		if got := decodedMap(t, servers["web"]); !reflect.DeepEqual(got, map[string]any{"url": "https://x"}) {
			t.Fatalf("web = %#v", got)
		}
		if got := decodedMap(t, servers["other"]); !reflect.DeepEqual(got, map[string]any{"command": "codex-only"}) {
			t.Fatalf("other = %#v", got)
		}
	})

	t.Run("空文件与无服务器", func(t *testing.T) {
		project := t.TempDir()
		servers, skipped, err := ImportProjectMCP(project)
		if err != nil || servers != nil || len(skipped) != 0 {
			t.Fatalf("ImportProjectMCP 空项目 = %v, %v, %v", servers, skipped, err)
		}
		writePath(t, filepath.Join(project, PiMCPRel), `{"$schema":"x","mcpServers":{}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[other]\nx = 1\n")
		servers, skipped, err = ImportProjectMCP(project)
		if err != nil || servers != nil || len(skipped) != 0 {
			t.Fatalf("ImportProjectMCP 无服务器 = %v, %v, %v", servers, skipped, err)
		}
	})

	t.Run("跨后端变量引用合并", func(t *testing.T) {
		project := t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"x","env":{"TOKEN":"${TOKEN}"},"headers":{"Authorization":"${AUTH}"}}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = \"x\"\nenv_vars = [\"TOKEN\"]\nenv_http_headers = { Authorization = \"AUTH\" }\n")
		servers, skipped, err := ImportProjectMCP(project)
		if err != nil {
			t.Fatal(err)
		}
		if len(skipped) != 0 {
			t.Fatalf("skipped = %v", skipped)
		}
		want := map[string]any{
			"command": "x",
			"env":     map[string]any{"TOKEN": "${TOKEN}"},
			"headers": map[string]any{"Authorization": "${AUTH}"},
		}
		if got := decodedMap(t, servers["fs"]); !reflect.DeepEqual(got, want) {
			t.Fatalf("fs = %#v, 期望 %#v", got, want)
		}
	})

	conflicts := []struct {
		name  string
		pi    string
		codex string
		want  []string
	}{
		{
			name:  "字段值不同",
			pi:    `{"mcpServers":{"fs":{"command":"a"}}}`,
			codex: "[mcp_servers.fs]\ncommand = \"b\"\n",
			want:  []string{`MCP 服务器 "fs"`, `字段 "command"`, "值不同"},
		},
		{
			name:  "传输方式不同",
			pi:    `{"mcpServers":{"fs":{"command":"a"}}}`,
			codex: "[mcp_servers.fs]\nurl = \"https://x\"\n",
			want:  []string{`MCP 服务器 "fs"`, "传输方式不一致"},
		},
		{
			name:  "env 与 env_vars 同键",
			codex: "[mcp_servers.fs]\ncommand = \"x\"\nenv = { TOKEN = \"a\" }\nenv_vars = [\"TOKEN\"]\n",
			want:  []string{`MCP 服务器 "fs"`, "env 与 env_vars", "TOKEN"},
		},
		{
			name:  "headers 与 env_http_headers 同键",
			codex: "[mcp_servers.web]\nurl = \"https://x\"\nhttp_headers = { X = \"1\" }\nenv_http_headers = { X = \"VAR\" }\n",
			want:  []string{`MCP 服务器 "web"`, "headers 与 env_http_headers", "X"},
		},
		{
			name:  "归一重名",
			pi:    `{"mcpServers":{"foo-bar":{"command":"a"}}}`,
			codex: "[mcp_servers.foo_bar]\ncommand = \"a\"\n",
			want:  []string{"归一后重名"},
		},
		{
			name:  "Codex 无传输方式",
			codex: "[mcp_servers.fs]\nenabled = true\n",
			want:  []string{"MCP 配置校验失败", "必须且只能包含 command 或 url"},
		},
		{
			name:  "Codex 日期时间",
			codex: "[mcp_servers.fs]\ncommand = \"x\"\nwhen = 2026-01-02T03:04:05Z\n",
			want:  []string{`MCP 服务器 "fs"`, "无法导入"},
		},
		{
			name:  "Codex env_vars 非字符串数组",
			codex: "[mcp_servers.fs]\ncommand = \"x\"\nenv_vars = [1]\n",
			want:  []string{`MCP 服务器 "fs"`, "env_vars 必须是字符串数组"},
		},
		{
			name: "Pi env 文本内嵌引用",
			pi:   `{"mcpServers":{"fs":{"command":"x","env":{"A":"Bearer ${T}"}}}}`,
			want: []string{`MCP 服务器 "fs"`, "无法表达", "内嵌"},
		},
		{
			name: "Pi env 命令替换",
			pi:   `{"mcpServers":{"fs":{"command":"x","env":{"A":"!cmd"}}}}`,
			want: []string{`MCP 服务器 "fs"`, "无法表达", "命令替换"},
		},
		{
			name: "Pi env 键名与变量名不同",
			pi:   `{"mcpServers":{"fs":{"command":"x","env":{"TOKEN":"${SECRET}"}}}}`,
			want: []string{`MCP 服务器 "fs"`, "env 键名", "不同"},
		},
		{
			name:  "Codex env_vars 空变量名",
			codex: "[mcp_servers.fs]\ncommand = \"x\"\nenv_vars = [\"\"]\n",
			want:  []string{`MCP 服务器 "fs"`, "env_vars", "非法"},
		},
		{
			name:  "Codex env_vars 非法变量名",
			codex: "[mcp_servers.fs]\ncommand = \"x\"\nenv_vars = [\"A-B\"]\n",
			want:  []string{`MCP 服务器 "fs"`, "env_vars", "非法"},
		},
		{
			name:  "Codex env_http_headers 非法变量名",
			codex: "[mcp_servers.web]\nurl = \"https://x\"\nenv_http_headers = { X = \"A B\" }\n",
			want:  []string{`MCP 服务器 "web"`, "env_http_headers", "非法"},
		},
		{
			name:  "Codex 空表与 Pi 同名",
			pi:    `{"mcpServers":{"fs":{"command":"a"}}}`,
			codex: "[mcp_servers.fs]\n",
			want:  []string{`MCP 服务器 "fs"`, "Codex 条目为空"},
		},
		{
			name: "非法 Pi JSON",
			pi:   `{`,
			want: []string{PiMCPRel},
		},
		{
			name:  "非法 Codex TOML",
			codex: "mcp_servers = {",
			want:  []string{CodexConfigRel},
		},
		{
			name:  "Codex 内联写法",
			codex: "[mcp_servers]\nfs = { command = \"x\" }\n",
			want:  []string{CodexConfigRel, "内联或点号"},
		},
	}
	for _, tt := range conflicts {
		t.Run(tt.name, func(t *testing.T) {
			project := t.TempDir()
			if tt.pi != "" {
				writePath(t, filepath.Join(project, PiMCPRel), tt.pi)
			}
			if tt.codex != "" {
				writePath(t, filepath.Join(project, CodexConfigRel), tt.codex)
			}
			servers, _, err := ImportProjectMCP(project)
			if err == nil {
				t.Fatalf("ImportProjectMCP = %v, 期望报错", servers)
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("err = %v, 期望含 %q", err, want)
				}
			}
		})
	}
}
