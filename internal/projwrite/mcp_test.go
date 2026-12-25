package projwrite

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"amode/internal/modelib"
)

func TestRenderMCPServer(t *testing.T) {
	t.Run("stdio 全字段", func(t *testing.T) {
		raw := json.RawMessage(`{"command":"npx","args":["-y","srv"],"cwd":"/tmp","env":{"LITERAL":"a","TOKEN":"${TOKEN}"},"enabled":true,"pi":{"timeout":30,"exposure":"direct"},"codex":{"tool_timeout_sec":20}}`)
		got, err := renderMCPServer("fs", raw)
		if err != nil {
			t.Fatal(err)
		}
		if got.Name != "fs" || got.PiHash == "" || got.CodexHash == "" {
			t.Fatalf("rendered = %#v", got)
		}
		pi := decodedMap(t, got.PiRaw)
		if pi["command"] != "npx" || pi["cwd"] != "/tmp" || pi["enabled"] != true {
			t.Fatalf("Pi = %#v", pi)
		}
		if want := []any{"-y", "srv"}; !reflect.DeepEqual(pi["args"], want) {
			t.Fatalf("Pi args = %#v, 期望 %#v", pi["args"], want)
		}
		if pi["timeout"] != json.Number("30") || pi["exposure"] != "direct" {
			t.Fatalf("Pi 专属字段 = %#v", pi)
		}
		if _, ok := pi["tool_timeout_sec"]; ok {
			t.Fatalf("Pi 不应包含 codex 字段: %#v", pi)
		}
		wantEnv := map[string]any{"LITERAL": "a", "TOKEN": "${TOKEN}"}
		if !reflect.DeepEqual(pi["env"], wantEnv) {
			t.Fatalf("Pi env = %#v, 期望未展开引用 %#v", pi["env"], wantEnv)
		}
		if got.Codex["command"] != "npx" || got.Codex["cwd"] != "/tmp" || got.Codex["enabled"] != true {
			t.Fatalf("Codex = %#v", got.Codex)
		}
		if want := []any{"-y", "srv"}; !reflect.DeepEqual(got.Codex["args"], want) {
			t.Fatalf("Codex args = %#v, 期望 %#v", got.Codex["args"], want)
		}
		if want := map[string]any{"LITERAL": "a"}; !reflect.DeepEqual(got.Codex["env"], want) {
			t.Fatalf("Codex env = %#v, 期望 %#v", got.Codex["env"], want)
		}
		if want := []string{"TOKEN"}; !reflect.DeepEqual(got.Codex["env_vars"], want) {
			t.Fatalf("Codex env_vars = %#v, 期望 %#v", got.Codex["env_vars"], want)
		}
		if got.Codex["tool_timeout_sec"] != int64(20) {
			t.Fatalf("Codex tool_timeout_sec = %#v", got.Codex["tool_timeout_sec"])
		}
		if _, ok := got.Codex["timeout"]; ok {
			t.Fatalf("Codex 不应包含 pi 字段: %#v", got.Codex)
		}
	})

	t.Run("HTTP 全字段", func(t *testing.T) {
		raw := json.RawMessage(`{"url":"https://example.com/mcp","headers":{"X":"1","AUTH":"${TOKEN}"},"enabled":false}`)
		got, err := renderMCPServer("web", raw)
		if err != nil {
			t.Fatal(err)
		}
		pi := decodedMap(t, got.PiRaw)
		if pi["url"] != "https://example.com/mcp" || pi["enabled"] != false {
			t.Fatalf("Pi = %#v", pi)
		}
		wantHeaders := map[string]any{"X": "1", "AUTH": "${TOKEN}"}
		if !reflect.DeepEqual(pi["headers"], wantHeaders) {
			t.Fatalf("Pi headers = %#v", pi["headers"])
		}
		if want := map[string]any{"X": "1"}; !reflect.DeepEqual(got.Codex["http_headers"], want) {
			t.Fatalf("Codex http_headers = %#v", got.Codex["http_headers"])
		}
		if want := map[string]any{"AUTH": "TOKEN"}; !reflect.DeepEqual(got.Codex["env_http_headers"], want) {
			t.Fatalf("Codex env_http_headers = %#v", got.Codex["env_http_headers"])
		}
		if _, ok := pi["headers"].(map[string]any)["X"].(string); !ok {
			t.Fatalf("Pi headers 类型错误: %#v", pi["headers"])
		}
	})

	t.Run("codex int64 边界", func(t *testing.T) {
		raw := json.RawMessage(`{"command":"x","codex":{"max":9223372036854775807,"min":-9223372036854775808}}`)
		got, err := renderMCPServer("srv", raw)
		if err != nil {
			t.Fatal(err)
		}
		if got.Codex["max"] != int64(9223372036854775807) || got.Codex["min"] != int64(-9223372036854775808) {
			t.Fatalf("Codex 整数边界 = %#v", got.Codex)
		}
	})

	t.Run("简单命令两端摘要一致", func(t *testing.T) {
		got, err := renderMCPServer("fs", json.RawMessage(`{"command":"x"}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.PiHash != got.CodexHash {
			t.Fatalf("hash 应一致: %s != %s", got.PiHash, got.CodexHash)
		}
	})

	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"env 键名不同", `{"command":"x","env":{"TOKEN":"${OTHER}"}}`, "键名"},
		{"env 混合文本", `{"command":"x","env":{"A":"x${VAR}"}}`, "文本内嵌"},
		{"env 畸形引用", `{"command":"x","env":{"A":"${VAR"}}`, "文本内嵌"},
		{"env 命令替换", `{"command":"x","env":{"A":"!echo hi"}}`, "命令替换"},
		{"header 混合文本", `{"url":"https://x","headers":{"A":"Bearer ${TOKEN}"}}`, "文本内嵌"},
		{"header 命令替换", `{"url":"https://x","headers":{"A":"!cmd"}}`, "命令替换"},
		{"codex null", `{"command":"x","codex":{"timeout":null}}`, "null"},
		{"codex 超大整数", `{"command":"x","codex":{"n":9223372036854775808}}`, "int64"},
		{"codex 字段冲突", `{"command":"x","env":{"TOKEN":"${TOKEN}"},"codex":{"env_vars":["TOKEN"]}}`, "冲突"},
		{"pi 字段冲突", `{"command":"x","pi":{"command":"y"}}`, "冲突"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := renderMCPServer("srv", json.RawMessage(tt.raw))
			if err == nil || !strings.Contains(err.Error(), "MCP 服务器 \"srv\"") || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("renderMCPServer(%s) = %v, 期望含 %q", tt.raw, err, tt.want)
			}
		})
	}
}

func decodedMap(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	value, err := decodeJSONValue(raw)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("值不是对象：%s", raw)
	}
	return m
}

func TestRenderModeMCP(t *testing.T) {
	t.Run("无 MCP 文件", func(t *testing.T) {
		got, err := renderModeMCP(modelib.Mode{})
		if err != nil || len(got) != 0 {
			t.Fatalf("renderModeMCP = %#v, %v, 期望空", got, err)
		}
	})
	t.Run("空 mcpServers", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "mcp.json")
		if err := os.WriteFile(path, []byte(`{"mcpServers":{}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := renderModeMCP(modelib.Mode{MCP: path})
		if err != nil || len(got) != 0 {
			t.Fatalf("renderModeMCP = %#v, %v, 期望空", got, err)
		}
	})
	t.Run("按名称排序", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "mcp.json")
		if err := os.WriteFile(path, []byte(`{"mcpServers":{"zeta":{"command":"z"},"alpha":{"url":"https://a"}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := renderModeMCP(modelib.Mode{MCP: path})
		if err != nil || len(got) != 2 || got[0].Name != "alpha" || got[1].Name != "zeta" {
			t.Fatalf("renderModeMCP = %#v, %v", got, err)
		}
	})
	t.Run("读取失败", func(t *testing.T) {
		_, err := renderModeMCP(modelib.Mode{MCP: filepath.Join(t.TempDir(), "missing.json")})
		if err == nil || !strings.Contains(err.Error(), "missing.json") {
			t.Fatalf("renderModeMCP = %v, 期望含路径", err)
		}
	})
}

func TestPiMCPState(t *testing.T) {
	t.Run("保留未知顶层键与其他服务器", func(t *testing.T) {
		project := t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"$schema":"x","other":1,"mcpServers":{"keep":{"command":"k","timeout":5},"fs":{"command":"old"}}}`)
		state, err := readPiMCP(project)
		if err != nil {
			t.Fatal(err)
		}
		servers := copyRawMap(state.servers)
		servers["fs"] = json.RawMessage(`{"command":"new"}`)
		data, err := state.encode(servers)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(data), "{\n  ") || !strings.HasSuffix(string(data), "\n") {
			t.Fatalf("格式不是 2 空格缩进加尾换行: %q", data)
		}
		var doc map[string]json.RawMessage
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		if string(doc["$schema"]) != `"x"` || string(doc["other"]) != "1" {
			t.Fatalf("未知顶层键丢失: %s", data)
		}
		var gotServers map[string]map[string]any
		if err := json.Unmarshal(doc["mcpServers"], &gotServers); err != nil {
			t.Fatal(err)
		}
		if gotServers["keep"]["timeout"] != float64(5) || gotServers["fs"]["command"] != "new" {
			t.Fatalf("服务器内容 = %#v", gotServers)
		}
	})

	t.Run("缺失返回空状态", func(t *testing.T) {
		state, err := readPiMCP(t.TempDir())
		if err != nil || state.exists || len(state.servers) != 0 {
			t.Fatalf("readPiMCP = %#v, %v", state, err)
		}
	})

	bad := map[string]string{
		"非法 JSON":         `{`,
		"顶层不是对象":          `[]`,
		"mcpServers 不是对象": `{"mcpServers":[]}`,
		"条目不是对象":          `{"mcpServers":{"a":"x"}}`,
		"顶层重复键":           `{"mcpServers":{},"mcpServers":{}}`,
		"mcpServers 重复键":  `{"mcpServers":{"a":{"command":"x"},"a":{"command":"y"}}}`,
		"条目重复键":           `{"mcpServers":{"a":{"command":"x","command":"y"}}}`,
	}
	for name, content := range bad {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			writePath(t, filepath.Join(project, PiMCPRel), content)
			if _, err := readPiMCP(project); err == nil {
				t.Fatalf("readPiMCP(%s) 成功，期望报错", content)
			}
		})
	}

	t.Run("符号链接拒绝", func(t *testing.T) {
		project := t.TempDir()
		writePath(t, filepath.Join(project, "real.json"), `{"mcpServers":{}}`)
		if err := os.MkdirAll(filepath.Join(project, PiDirRel), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(project, "real.json"), filepath.Join(project, PiMCPRel)); err != nil {
			t.Fatal(err)
		}
		if _, err := readPiMCP(project); err == nil || !strings.Contains(err.Error(), "不是普通文件") {
			t.Fatalf("readPiMCP 符号链接 = %v, 期望不是普通文件", err)
		}
	})
}

func TestEmptyPiMCP(t *testing.T) {
	tests := []struct {
		data string
		want bool
	}{
		{`{"mcpServers":{}}`, true},
		{`{}`, true},
		{`{"mcpServers":{},"x":1}`, false},
		{`{"mcpServers":{"a":{"command":"x"}}}`, false},
		{`{"mcpServers":[]}`, false},
		{`bad`, false},
	}
	for _, tt := range tests {
		if got := emptyPiMCP([]byte(tt.data)); got != tt.want {
			t.Fatalf("emptyPiMCP(%s) = %v, 期望 %v", tt.data, got, tt.want)
		}
	}
}

func TestCodexMCPState(t *testing.T) {
	src := `# 顶部注释
model = 'o3'

[mcp_servers.keep]
command = 'keep'

# 目标表前注释
[mcp_servers.fs]
command = 'old'
# 表尾注释

[mcp_servers.fs.tools.bar]
approval = 'never'

[other]
k = 1
`
	t.Run("读取与编辑保留其他表与注释", func(t *testing.T) {
		project := t.TempDir()
		writePath(t, filepath.Join(project, CodexConfigRel), src)
		state, err := readCodexMCP(project)
		if err != nil {
			t.Fatal(err)
		}
		if len(state.servers) != 2 || state.servers["fs"]["command"] != "old" {
			t.Fatalf("servers = %#v", state.servers)
		}
		changes := map[string]map[string]any{
			"fs":   {"command": "new", "args": []string{"-y"}},
			"keep": nil,
			"add":  {"url": "https://new"},
		}
		out, err := state.edit(changes)
		if err != nil {
			t.Fatal(err)
		}
		text := string(out)
		for _, want := range []string{"# 顶部注释", "model = 'o3'", "# 目标表前注释", "command = 'new'", "[mcp_servers.add]", "url = 'https://new'", "[other]", "k = 1", "# 表尾注释"} {
			if !strings.Contains(text, want) {
				t.Fatalf("编辑结果缺少 %q:\n%s", want, text)
			}
		}
		for _, gone := range []string{"[mcp_servers.keep]", "command = 'old'", "tools.bar", "approval"} {
			if strings.Contains(text, gone) {
				t.Fatalf("编辑结果残留 %q:\n%s", gone, text)
			}
		}
		servers, _, err := parseCodexMCP(out, CodexConfigRel)
		if err != nil {
			t.Fatal(err)
		}
		if len(servers) != 2 || servers["fs"]["command"] != "new" || servers["add"]["url"] != "https://new" {
			t.Fatalf("重解析 servers = %#v", servers)
		}
		if got := string(out); !strings.Contains(got, "\n# 表尾注释\n") {
			t.Fatalf("表尾注释未保留: %q", got)
		}
	})

	t.Run("子表随主表替换", func(t *testing.T) {
		project := t.TempDir()
		writePath(t, filepath.Join(project, CodexConfigRel), src)
		state, err := readCodexMCP(project)
		if err != nil {
			t.Fatal(err)
		}
		out, err := state.edit(map[string]map[string]any{
			"fs": {"command": "new", "tools": map[string]any{"bar": map[string]any{"approval": "auto"}}},
		})
		if err != nil {
			t.Fatal(err)
		}
		servers, _, err := parseCodexMCP(out, CodexConfigRel)
		if err != nil {
			t.Fatal(err)
		}
		tools, ok := servers["fs"]["tools"].(map[string]any)
		if !ok {
			t.Fatalf("tools = %#v", servers["fs"]["tools"])
		}
		bar, ok := tools["bar"].(map[string]any)
		if !ok || bar["approval"] != "auto" {
			t.Fatalf("tools.bar = %#v", tools["bar"])
		}
	})

	t.Run("CRLF 保留", func(t *testing.T) {
		project := t.TempDir()
		crlf := strings.ReplaceAll(src, "\n", "\r\n")
		writePath(t, filepath.Join(project, CodexConfigRel), crlf)
		state, err := readCodexMCP(project)
		if err != nil {
			t.Fatal(err)
		}
		out, err := state.edit(map[string]map[string]any{"fs": {"command": "new"}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), "\r\n") || strings.Contains(strings.ReplaceAll(string(out), "\r\n", ""), "\n") {
			t.Fatalf("CRLF 未保留: %q", out)
		}
	})

	t.Run("子表内点号键允许", func(t *testing.T) {
		project := t.TempDir()
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'x'\ntools.bar = 1\n")
		state, err := readCodexMCP(project)
		if err != nil {
			t.Fatal(err)
		}
		tools, ok := state.servers["fs"]["tools"].(map[string]any)
		if !ok || tools["bar"] != int64(1) {
			t.Fatalf("fs.tools = %#v", state.servers["fs"]["tools"])
		}
		out, err := state.edit(map[string]map[string]any{"add": {"url": "https://new"}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), "tools.bar = 1") {
			t.Fatalf("未改写服务器的点号键未原样保留:\n%s", out)
		}
		out, err = state.edit(map[string]map[string]any{"fs": {"command": "new"}})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := parseCodexMCP(out, CodexConfigRel); err != nil {
			t.Fatalf("改写服务器后重解析失败: %v\n%s", err, out)
		}
	})

	t.Run("交错子表与注释保留", func(t *testing.T) {
		project := t.TempDir()
		writePath(t, filepath.Join(project, CodexConfigRel), `# about fs
[mcp_servers.fs]
command = 'old'

# other
[other]
k = 1

# fs sub comment
[mcp_servers.fs.tools]
a = 1
`)
		state, err := readCodexMCP(project)
		if err != nil {
			t.Fatal(err)
		}
		changes := map[string]map[string]any{"fs": {"command": "new"}}
		out, err := state.edit(changes)
		if err != nil {
			t.Fatal(err)
		}
		text := string(out)
		for _, want := range []string{"# about fs", "# other", "# fs sub comment", "[other]", "k = 1", "command = 'new'"} {
			if !strings.Contains(text, want) {
				t.Fatalf("编辑结果缺少 %q:\n%s", want, text)
			}
		}
		again := state
		again.data = out
		again.servers, again.spans, err = parseCodexMCP(out, CodexConfigRel)
		if err != nil {
			t.Fatal(err)
		}
		out2, err := again.edit(changes)
		if err != nil {
			t.Fatal(err)
		}
		if string(out2) != text {
			t.Fatalf("重复编辑结果不一致:\n%s\n---\n%s", text, out2)
		}
	})

	reject := map[string]string{
		"内联根级":  `mcp_servers.foo = { command = 'x' }`,
		"内联整个表": `mcp_servers = { foo = { command = 'x' } }`,
		"mcp_servers 内联值": `[mcp_servers]
foo = { command = 'x' }`,
		"mcp_servers 点号": `[mcp_servers]
foo.command = 'x'`,
		"数组表":     "[[mcp_servers.foo]]\ncommand = 'x'",
		"根数组表":    "[[mcp_servers]]\ncommand = 'x'",
		"非法 TOML": "not toml [[[",
	}
	for name, content := range reject {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			writePath(t, filepath.Join(project, CodexConfigRel), content)
			if _, err := readCodexMCP(project); err == nil {
				t.Fatalf("readCodexMCP(%s) 成功，期望报错", content)
			}
		})
	}

	t.Run("符号链接拒绝", func(t *testing.T) {
		project := t.TempDir()
		writePath(t, filepath.Join(project, CodexConfigRel), "[other]\nk=1\n")
		writePath(t, filepath.Join(project, "real.toml"), "x = 1\n")
		if err := os.Remove(filepath.Join(project, CodexConfigRel)); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(project, "real.toml"), filepath.Join(project, CodexConfigRel)); err != nil {
			t.Fatal(err)
		}
		if _, err := readCodexMCP(project); err == nil || !strings.Contains(err.Error(), "不是普通文件") {
			t.Fatalf("readCodexMCP 符号链接 = %v, 期望不是普通文件", err)
		}
	})

	t.Run("缺失返回空状态", func(t *testing.T) {
		state, err := readCodexMCP(t.TempDir())
		if err != nil || state.exists || len(state.servers) != 0 {
			t.Fatalf("readCodexMCP = %#v, %v", state, err)
		}
	})
}
