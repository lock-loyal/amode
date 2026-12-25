package projwrite

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"amode/internal/modelib"
)

func mcpMode(t *testing.T, name, prompt, servers string, skills ...string) modelib.Mode {
	t.Helper()
	m := mode(t, name, prompt, skills...)
	path := filepath.Join(m.Dir, "mcp.json")
	if err := os.WriteFile(path, []byte(servers), 0o600); err != nil {
		t.Fatal(err)
	}
	m.MCP = path
	return m
}

func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = fmt.Sprintf("%o:%s", info.Mode().Perm(), data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func findAction(actions []Action, kind, path string) (Action, bool) {
	for _, action := range actions {
		if action.Kind == kind && (path == "" || action.Path == path) {
			return action, true
		}
	}
	return Action{}, false
}

func actionKinds(actions []Action) []string {
	out := make([]string, len(actions))
	for i, action := range actions {
		out[i] = action.Kind
	}
	return out
}

func readJSONMap(t *testing.T, path, key string) map[string]map[string]any {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		t.Fatalf("解析 %s: %v", path, err)
	}
	var servers map[string]map[string]any
	if raw, ok := top[key]; ok {
		if err := json.Unmarshal(raw, &servers); err != nil {
			t.Fatalf("解析 %s.%s: %v", path, key, err)
		}
	}
	return servers
}

func TestManifestMCP(t *testing.T) {
	t.Run("往返与 omitempty", func(t *testing.T) {
		state := t.TempDir()
		want := &Manifest{
			Mode:   "demo",
			Skills: []Entry{},
			MCP: []MCPEntry{
				{Name: "fs", PiHash: "p1", CodexHash: "c1", Origin: OriginWritten},
				{Name: "web", PiHash: "p2", CodexHash: "c2", Origin: OriginExternal},
			},
			Created: []string{".pi", ".pi/mcp.json", ".codex", ".codex/config.toml"},
		}
		if err := save(state, want); err != nil {
			t.Fatal(err)
		}
		got, err := load(state)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("load = %#v, 期望 %#v", got, want)
		}

		state2 := t.TempDir()
		if err := save(state2, &Manifest{Mode: "demo", Skills: []Entry{}}); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(state2, ManifestName))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), `"mcp"`) {
			t.Fatalf("空 MCP 不应写出 mcp 字段: %s", data)
		}
	})

	t.Run("旧清单兼容", func(t *testing.T) {
		state := t.TempDir()
		if err := os.WriteFile(filepath.Join(state, ManifestName), []byte(`{"mode":"demo","skills":[{"name":"one","hash":"h","origin":"written"}]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := load(state)
		if err != nil || got == nil || len(got.MCP) != 0 || len(got.Skills) != 1 {
			t.Fatalf("load 旧清单 = %#v, %v", got, err)
		}
	})

	bad := map[string]string{
		"非法名称":  `{"mode":"m","skills":[],"mcp":[{"name":"bad.name","piHash":"a","codexHash":"b","origin":"written"}]}`,
		"前导连字符": `{"mode":"m","skills":[],"mcp":[{"name":"-bad","piHash":"a","codexHash":"b","origin":"written"}]}`,
		"重复名称":  `{"mode":"m","skills":[],"mcp":[{"name":"a","origin":"written"},{"name":"a","origin":"written"}]}`,
		"归一重名":  `{"mode":"m","skills":[],"mcp":[{"name":"a-b","origin":"written"},{"name":"a_b","origin":"written"}]}`,
		"来源非法":  `{"mode":"m","skills":[],"mcp":[{"name":"a","origin":"kept"}]}`,
	}
	for name, content := range bad {
		t.Run(name, func(t *testing.T) {
			state := t.TempDir()
			if err := os.WriteFile(filepath.Join(state, ManifestName), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := load(state); err == nil || !strings.Contains(err.Error(), "损坏") {
				t.Fatalf("load(%s) = %v, 期望损坏", content, err)
			}
		})
	}
}

func TestSyncMCP(t *testing.T) {
	t.Run("写入两文件与清单", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		m := mcpMode(t, "demo", "提示\n", `{"mcpServers":{"fs":{"command":"npx","args":["-y","srv"]},"web":{"url":"https://x"}}}`, "one")
		actions, err := Sync(home, project, m, Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"fs", "web"} {
			if _, ok := findAction(actions, McpWritten, name); !ok {
				t.Fatalf("actions = %v, 缺少 McpWritten %s", actionKinds(actions), name)
			}
		}
		pi := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")
		if len(pi) != 2 || pi["fs"]["command"] != "npx" || pi["web"]["url"] != "https://x" {
			t.Fatalf("Pi 条目 = %#v", pi)
		}
		codex, err := readCodexMCP(project)
		if err != nil || len(codex.servers) != 2 || codex.servers["fs"]["command"] != "npx" {
			t.Fatalf("Codex 条目 = %#v, %v", codex.servers, err)
		}
		manifest, err := Load(home, project)
		if err != nil {
			t.Fatal(err)
		}
		if len(manifest.MCP) != 2 || manifest.MCP[0].Name != "fs" || manifest.MCP[1].Name != "web" {
			t.Fatalf("清单 MCP = %#v", manifest.MCP)
		}
		for _, entry := range manifest.MCP {
			if entry.Origin != OriginWritten || entry.PiHash == "" || entry.CodexHash == "" {
				t.Fatalf("清单条目 = %#v", entry)
			}
		}
		for _, rel := range []string{PiDirRel, PiMCPRel, CodexDirRel, CodexConfigRel} {
			if !containsString(manifest.Created, rel) {
				t.Fatalf("created = %v, 缺少 %s", manifest.Created, rel)
			}
		}

		beforeProject := snapshotTree(t, project)
		beforeManifest := readFileString(t, filepath.Join(StateDir(home, project), ManifestName))
		actions, err = Sync(home, project, m, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if len(actions) != 0 {
			t.Fatalf("重复 apply actions = %v, 期望空", actionKinds(actions))
		}
		if after := snapshotTree(t, project); !reflect.DeepEqual(beforeProject, after) {
			t.Fatalf("重复 apply 修改了项目: %v → %v", beforeProject, after)
		}
		if got := readFileString(t, filepath.Join(StateDir(home, project), ManifestName)); got != beforeManifest {
			t.Fatalf("重复 apply 重写了清单")
		}
	})

	t.Run("无 MCP 不读取也不修改项目文件", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), "invalid json")
		writePath(t, filepath.Join(project, CodexConfigRel), "invalid toml [[[")
		before := snapshotTree(t, project)
		actions, err := Sync(home, project, mode(t, "demo", "", "one"), Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := findAction(actions, McpWritten, ""); ok {
			t.Fatalf("actions = %v, 不应有 MCP 动作", actionKinds(actions))
		}
		after := snapshotTree(t, project)
		delete(after, filepath.ToSlash(filepath.Join(SkillsRel, "one", "SKILL.md")))
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("无 MCP 模式修改了 MCP 文件: %v → %v", before, after)
		}
		if len(actions) == 0 || actions[0].Kind != Written {
			t.Fatalf("actions = %v, 期望仅技能写入", actionKinds(actions))
		}
	})

	t.Run("无 MCP 且新项目不创建 MCP 文件", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		if _, err := Sync(home, project, mode(t, "demo", "", "one"), Options{}); err != nil {
			t.Fatal(err)
		}
		for _, rel := range []string{PiDirRel, PiMCPRel, CodexDirRel, CodexConfigRel} {
			if _, err := os.Lstat(filepath.Join(project, rel)); !os.IsNotExist(err) {
				t.Fatalf("不应创建 %s: %v", rel, err)
			}
		}
	})

	t.Run("保留未知顶层键其他服务器表与注释", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"$schema":"x","mcpServers":{"keep":{"command":"k","timeout":5}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), `# 顶部
model = 'o3'

[mcp_servers.keep]
command = 'k'

[other]
k = 1
`)
		m := mcpMode(t, "demo", "", `{"mcpServers":{"new":{"command":"npx"}}}`)
		if _, err := Sync(home, project, m, Options{}); err != nil {
			t.Fatal(err)
		}
		var top map[string]json.RawMessage
		data, err := os.ReadFile(filepath.Join(project, PiMCPRel))
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &top); err != nil {
			t.Fatal(err)
		}
		if string(top["$schema"]) != `"x"` {
			t.Fatalf("Pi 未知顶层键丢失: %s", data)
		}
		pi := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")
		if pi["keep"]["timeout"] != float64(5) || pi["new"]["command"] != "npx" {
			t.Fatalf("Pi 条目 = %#v", pi)
		}
		codexText := readFileString(t, filepath.Join(project, CodexConfigRel))
		for _, want := range []string{"# 顶部", "model = 'o3'", "[mcp_servers.keep]", "[mcp_servers.new]", "[other]", "k = 1"} {
			if !strings.Contains(codexText, want) {
				t.Fatalf("Codex 缺少 %q:\n%s", want, codexText)
			}
		}
	})

	t.Run("语义一致登记 external 不改文件", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"npx","args":["-y"]}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\nargs = ['-y']\ncommand = 'npx'\n")
		before := snapshotTree(t, project)
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx","args":["-y"]}}}`)
		actions, err := Sync(home, project, m, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if len(actions) != 0 {
			t.Fatalf("actions = %v, 期望空", actionKinds(actions))
		}
		if after := snapshotTree(t, project); !reflect.DeepEqual(before, after) {
			t.Fatalf("外部一致条目被改动: %v → %v", before, after)
		}
		manifest, err := Load(home, project)
		if err != nil || manifest == nil || len(manifest.MCP) != 1 || manifest.MCP[0].Origin != OriginExternal {
			t.Fatalf("清单 = %#v, %v", manifest, err)
		}
	})

	t.Run("冲突默认拒绝整个 apply", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\n")
		before := snapshotTree(t, project)
		m := mcpMode(t, "demo", "提示\n", `{"mcpServers":{"fs":{"command":"npx"}}}`, "one")
		_, err := Sync(home, project, m, Options{})
		if err == nil || !strings.Contains(err.Error(), "MCP 条目 fs") || !strings.Contains(err.Error(), "--force") {
			t.Fatalf("Sync = %v, 期望 MCP 冲突错误", err)
		}
		if after := snapshotTree(t, project); !reflect.DeepEqual(before, after) {
			t.Fatalf("冲突时项目被改动: %v → %v", before, after)
		}
		if got, err := Load(home, project); err != nil || got != nil {
			t.Fatalf("冲突时写入清单 = %#v, %v", got, err)
		}
	})

	t.Run("force 覆盖备份与切换还原", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project","x":1}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\nx = 1\n")
		m := mcpMode(t, "a", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
		actions, err := Sync(home, project, m, Options{Force: true})
		if err != nil {
			t.Fatal(err)
		}
		forced, ok := findAction(actions, McpForced, "fs")
		if !ok || !strings.Contains(forced.Detail, MCPBackupsName) {
			t.Fatalf("actions = %#v", actions)
		}
		state := StateDir(home, project)
		piBackup := readFileString(t, mcpBackupPath(state, mcpBackendPi, "fs"))
		codexBackup := readFileString(t, mcpBackupPath(state, mcpBackendCodex, "fs"))
		if !strings.Contains(piBackup, `"project"`) || !strings.Contains(piBackup, `"x":1`) {
			t.Fatalf("Pi 备份 = %q", piBackup)
		}
		if !strings.Contains(codexBackup, `"project"`) || !strings.Contains(codexBackup, `"x":1`) {
			t.Fatalf("Codex 备份 = %q", codexBackup)
		}
		manifest, err := Load(home, project)
		if err != nil || manifest.MCP[0].Origin != OriginForced {
			t.Fatalf("清单 = %#v, %v", manifest, err)
		}

		// 切换到不含该服务器的模式：按备份还原并删除备份。
		actions, err = Sync(home, project, mode(t, "b", ""), Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := findAction(actions, McpRestored, "fs"); !ok {
			t.Fatalf("actions = %v, 期望 McpRestored fs", actionKinds(actions))
		}
		pi := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")
		if pi["fs"]["command"] != "project" || pi["fs"]["x"] != float64(1) {
			t.Fatalf("Pi 未还原: %#v", pi)
		}
		codex, err := readCodexMCP(project)
		if err != nil || codex.servers["fs"]["command"] != "project" || codex.servers["fs"]["x"] != int64(1) {
			t.Fatalf("Codex 未还原: %#v, %v", codex.servers, err)
		}
		for _, path := range []string{mcpBackupPath(state, mcpBackendPi, "fs"), mcpBackupPath(state, mcpBackendCodex, "fs")} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("备份未删除 %s: %v", path, err)
			}
		}
	})

	t.Run("force 对端原本无条目写 null 备份", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
		if _, err := Sync(home, project, m, Options{Force: true}); err != nil {
			t.Fatal(err)
		}
		state := StateDir(home, project)
		if got := strings.TrimSpace(readFileString(t, mcpBackupPath(state, mcpBackendCodex, "fs"))); got != "null" {
			t.Fatalf("Codex 备份 = %q, 期望 null", got)
		}
		if got := readFileString(t, mcpBackupPath(state, mcpBackendPi, "fs")); !strings.Contains(got, `"project"`) {
			t.Fatalf("Pi 备份 = %q", got)
		}
		manifest, err := Load(home, project)
		if err != nil {
			t.Fatal(err)
		}
		if !containsString(manifest.Created, CodexConfigRel) || !containsString(manifest.Created, CodexDirRel) {
			t.Fatalf("created = %v, 期望包含 Codex 路径", manifest.Created)
		}
	})

	t.Run("手改管理条目默认保留 force 覆盖", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"v1"}}}`)
		if _, err := Sync(home, project, m, Options{}); err != nil {
			t.Fatal(err)
		}
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"hand"}}}`)
		actions, err := Sync(home, project, m, Options{})
		if err != nil {
			t.Fatal(err)
		}
		kept, ok := findAction(actions, Kept, "mcp/fs")
		if !ok || kept.Detail != keepMCPCover {
			t.Fatalf("actions = %#v", actions)
		}
		if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "hand" {
			t.Fatalf("手改被覆盖: %#v", got)
		}
		if _, err := Sync(home, project, m, Options{Force: true}); err != nil {
			t.Fatal(err)
		}
		if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "v1" {
			t.Fatalf("force 未覆盖: %#v", got)
		}
	})

	t.Run("切换无 MCP 模式移除条目", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		if _, err := Sync(home, project, mcpMode(t, "a", "", `{"mcpServers":{"fs":{"command":"npx"}}}`), Options{}); err != nil {
			t.Fatal(err)
		}
		actions, err := Sync(home, project, mode(t, "b", ""), Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := findAction(actions, McpRemoved, "fs"); !ok {
			t.Fatalf("actions = %v, 期望 McpRemoved fs", actionKinds(actions))
		}
		if pi := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers"); len(pi) != 0 {
			t.Fatalf("Pi 条目未移除: %#v", pi)
		}
		codex, err := readCodexMCP(project)
		if err != nil || len(codex.servers) != 0 {
			t.Fatalf("Codex 条目未移除: %#v, %v", codex.servers, err)
		}
	})

	t.Run("归一重名预检", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"a_b":{"command":"keep"}}}`)
		before := snapshotTree(t, project)
		m := mcpMode(t, "demo", "", `{"mcpServers":{"a-b":{"command":"npx"}}}`)
		_, err := Sync(home, project, m, Options{Force: true})
		if err == nil || !strings.Contains(err.Error(), "归一后重名") {
			t.Fatalf("Sync = %v, 期望归一同名错误", err)
		}
		if after := snapshotTree(t, project); !reflect.DeepEqual(before, after) {
			t.Fatalf("预检失败改动了项目: %v → %v", before, after)
		}
	})
}

func TestSyncMCPRollback(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 绕过目录权限，无法注入写失败")
	}
	home, project := t.TempDir(), t.TempDir()
	writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
	writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\n")
	if err := os.Chmod(filepath.Join(project, CodexDirRel), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(project, CodexDirRel), 0o700) })

	m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
	_, err := Sync(home, project, m, Options{Force: true})
	if err == nil || !strings.Contains(err.Error(), "已回滚全部变更") {
		t.Fatalf("Sync = %v, 期望回滚错误", err)
	}
	if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "project" {
		t.Fatalf("Pi 未回滚: %#v", got)
	}
	if got := readFileString(t, filepath.Join(project, CodexConfigRel)); !strings.Contains(got, "project") {
		t.Fatalf("Codex 被改动: %q", got)
	}
	if got, err := Load(home, project); err != nil || got != nil {
		t.Fatalf("清单 = %#v, %v, 期望不存在", got, err)
	}
	if _, err := os.Stat(StateDir(home, project)); !os.IsNotExist(err) {
		t.Fatalf("状态目录残留: %v", err)
	}
}

func TestInspectMCP(t *testing.T) {
	setup := func(t *testing.T) (string, string, *Manifest) {
		t.Helper()
		home, project := t.TempDir(), t.TempDir()
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"},"web":{"url":"https://a"}}}`)
		if _, err := Sync(home, project, m, Options{}); err != nil {
			t.Fatal(err)
		}
		old, err := Load(home, project)
		if err != nil {
			t.Fatal(err)
		}
		return home, project, old
	}

	t.Run("一致", func(t *testing.T) {
		_, project, old := setup(t)
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"},"web":{"url":"https://a"}}}`)
		got, err := Inspect(project, m, old)
		if err != nil || !reflect.DeepEqual(got, State{}) {
			t.Fatalf("Inspect = %#v, %v, 期望零值", got, err)
		}
	})

	t.Run("条目被手改", func(t *testing.T) {
		_, project, old := setup(t)
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"hand"},"web":{"url":"https://a"}}}`)
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"},"web":{"url":"https://a"}}}`)
		got, err := Inspect(project, m, old)
		want := State{Modified: true, Items: []Diff{{Name: "mcp/fs", Kind: DiffModified}}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Inspect = %#v, %v, 期望 %#v", got, err, want)
		}
	})

	t.Run("条目被删除", func(t *testing.T) {
		_, project, old := setup(t)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'npx'\n")
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"},"web":{"url":"https://a"}}}`)
		got, err := Inspect(project, m, old)
		want := State{Modified: true, Items: []Diff{{Name: "mcp/web", Kind: DiffRemoved}}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Inspect = %#v, %v, 期望 %#v", got, err, want)
		}
	})

	t.Run("模式变化", func(t *testing.T) {
		_, project, old := setup(t)
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx","args":["x"]},"new":{"url":"https://n"}}}`)
		got, err := Inspect(project, m, old)
		want := State{Stale: true, Items: []Diff{
			{Name: "mcp/fs", Kind: DiffStale},
			{Name: "mcp/new", Kind: DiffStale},
			{Name: "mcp/web", Kind: DiffStale},
		}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Inspect = %#v, %v, 期望 %#v", got, err, want)
		}
	})

	t.Run("配置文件无法解析", func(t *testing.T) {
		_, project, old := setup(t)
		writePath(t, filepath.Join(project, CodexConfigRel), "not toml [[[")
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"},"web":{"url":"https://a"}}}`)
		got, err := Inspect(project, m, old)
		want := State{Modified: true, Items: []Diff{{Name: "mcp", Kind: DiffUnparseable}}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Inspect = %#v, %v, 期望 %#v", got, err, want)
		}
	})

	t.Run("外部一致条目跳过", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"npx"}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'npx'\n")
		if _, err := Sync(home, project, mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`), Options{}); err != nil {
			t.Fatal(err)
		}
		old, err := Load(home, project)
		if err != nil {
			t.Fatal(err)
		}
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"hand"}}}`)
		updated := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"changed"}}}`)
		got, err := Inspect(project, updated, old)
		if err != nil || !reflect.DeepEqual(got, State{}) {
			t.Fatalf("Inspect 外部条目 = %#v, %v, 期望零值", got, err)
		}
	})

	t.Run("旧清单无 MCP 时模式新增记 stale", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		if _, err := Sync(home, project, mode(t, "demo", ""), Options{}); err != nil {
			t.Fatal(err)
		}
		old, err := Load(home, project)
		if err != nil {
			t.Fatal(err)
		}
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
		got, err := Inspect(project, m, old)
		want := State{Stale: true, Items: []Diff{{Name: "mcp/fs", Kind: DiffStale}}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Inspect = %#v, %v, 期望 %#v", got, err, want)
		}
	})
}

func TestCleanMCP(t *testing.T) {
	t.Run("删除 written 并回收空文件与目录", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"},"web":{"url":"https://x"}}}`)
		if _, err := Sync(home, project, m, Options{}); err != nil {
			t.Fatal(err)
		}
		actions, had, err := Clean(home, project, Options{})
		if err != nil || !had {
			t.Fatalf("Clean = %v, %v", had, err)
		}
		for _, name := range []string{"fs", "web"} {
			if _, ok := findAction(actions, McpRemoved, name); !ok {
				t.Fatalf("actions = %v, 缺少 McpRemoved %s", actionKinds(actions), name)
			}
		}
		for _, rel := range []string{PiMCPRel, PiDirRel, CodexConfigRel, CodexDirRel} {
			if _, err := os.Lstat(filepath.Join(project, rel)); !os.IsNotExist(err) {
				t.Fatalf("%s 未回收: %v", rel, err)
			}
		}
		if got, err := Load(home, project); err != nil || got != nil {
			t.Fatalf("清单 = %#v, %v", got, err)
		}
		if _, err := os.Stat(StateDir(home, project)); !os.IsNotExist(err) {
			t.Fatalf("状态目录残留: %v", err)
		}
	})

	t.Run("预存在文件与其他内容保留", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"$schema":"x","mcpServers":{"keep":{"command":"k"}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "# 注释\nmodel = 'o3'\n\n[mcp_servers.keep]\ncommand = 'k'\n\n[other]\nk = 1\n")
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
		if _, err := Sync(home, project, m, Options{}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Clean(home, project, Options{}); err != nil {
			t.Fatal(err)
		}
		data := readFileString(t, filepath.Join(project, PiMCPRel))
		if !strings.Contains(data, `"$schema": "x"`) && !strings.Contains(data, `"$schema":"x"`) {
			t.Fatalf("Pi 未知顶层键丢失: %s", data)
		}
		pi := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")
		if len(pi) != 1 || pi["keep"]["command"] != "k" {
			t.Fatalf("Pi 条目 = %#v", pi)
		}
		codexText := readFileString(t, filepath.Join(project, CodexConfigRel))
		for _, want := range []string{"# 注释", "model = 'o3'", "[mcp_servers.keep]", "[other]", "k = 1"} {
			if !strings.Contains(codexText, want) {
				t.Fatalf("Codex 缺少 %q:\n%s", want, codexText)
			}
		}
		if strings.Contains(codexText, "[mcp_servers.fs]") {
			t.Fatalf("Codex 仍含写入条目:\n%s", codexText)
		}
	})

	t.Run("forced 还原两端与 null 删除", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\n")
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
		if _, err := Sync(home, project, m, Options{Force: true}); err != nil {
			t.Fatal(err)
		}
		actions, _, err := Clean(home, project, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := findAction(actions, McpRestored, "fs"); !ok {
			t.Fatalf("actions = %v, 期望 McpRestored fs", actionKinds(actions))
		}
		pi := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")
		if pi["fs"]["command"] != "project" {
			t.Fatalf("Pi 未还原: %#v", pi)
		}
		codex, err := readCodexMCP(project)
		if err != nil || codex.servers["fs"]["command"] != "project" {
			t.Fatalf("Codex 未还原: %#v, %v", codex.servers, err)
		}
		if got, err := Load(home, project); err != nil || got != nil {
			t.Fatalf("清单 = %#v, %v", got, err)
		}
		if _, err := os.Stat(StateDir(home, project)); !os.IsNotExist(err) {
			t.Fatalf("状态目录残留: %v", err)
		}
	})

	t.Run("forced null 备份删除写入条目", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
		if _, err := Sync(home, project, m, Options{Force: true}); err != nil {
			t.Fatal(err)
		}
		actions, _, err := Clean(home, project, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := findAction(actions, McpRestored, "fs"); !ok {
			t.Fatalf("actions = %v, 期望 McpRestored fs", actionKinds(actions))
		}
		pi := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")
		if pi["fs"]["command"] != "project" {
			t.Fatalf("Pi 未还原: %#v", pi)
		}
		for _, rel := range []string{CodexConfigRel, CodexDirRel} {
			if _, err := os.Lstat(filepath.Join(project, rel)); !os.IsNotExist(err) {
				t.Fatalf("%s 未回收: %v", rel, err)
			}
		}
	})

	t.Run("手改 written 保留与 force 删除", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
		if _, err := Sync(home, project, m, Options{}); err != nil {
			t.Fatal(err)
		}
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"hand"}}}`)
		actions, _, err := Clean(home, project, Options{})
		if err != nil {
			t.Fatal(err)
		}
		kept, ok := findAction(actions, Kept, "mcp/fs")
		if !ok || kept.Detail != keepMCPDelete {
			t.Fatalf("actions = %#v", actions)
		}
		if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "hand" {
			t.Fatalf("手改内容被删除: %#v", got)
		}
		manifest, err := Load(home, project)
		if err != nil || manifest == nil || len(manifest.MCP) != 1 {
			t.Fatalf("清单 = %#v, %v, 期望保留条目", manifest, err)
		}
		actions, _, err = Clean(home, project, Options{Force: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := findAction(actions, McpRemoved, "fs"); !ok {
			t.Fatalf("actions = %v, 期望 McpRemoved fs", actionKinds(actions))
		}
		if _, err := os.Lstat(filepath.Join(project, PiMCPRel)); !os.IsNotExist(err) {
			t.Fatalf("清理后文件未回收: %v", err)
		}
	})

	t.Run("手改 forced 保留与 force 还原", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\n")
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
		if _, err := Sync(home, project, m, Options{Force: true}); err != nil {
			t.Fatal(err)
		}
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"hand"}}}`)
		actions, _, err := Clean(home, project, Options{})
		if err != nil {
			t.Fatal(err)
		}
		kept, ok := findAction(actions, Kept, "mcp/fs")
		if !ok || !strings.Contains(kept.Detail, "还原目标已被修改") || !strings.Contains(kept.Detail, "备份留在") {
			t.Fatalf("actions = %#v", actions)
		}
		if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "hand" {
			t.Fatalf("手改内容被改动: %#v", got)
		}
		actions, _, err = Clean(home, project, Options{Force: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := findAction(actions, McpRestored, "fs"); !ok {
			t.Fatalf("actions = %v, 期望 McpRestored fs", actionKinds(actions))
		}
		if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "project" {
			t.Fatalf("force 未还原: %#v", got)
		}
	})

	t.Run("备份缺失保留清单与补齐后重试", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\n")
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
		if _, err := Sync(home, project, m, Options{Force: true}); err != nil {
			t.Fatal(err)
		}
		state := StateDir(home, project)
		piBackup := readFileString(t, mcpBackupPath(state, mcpBackendPi, "fs"))
		codexBackup := readFileString(t, mcpBackupPath(state, mcpBackendCodex, "fs"))
		if err := os.RemoveAll(mcpBackupRoot(state)); err != nil {
			t.Fatal(err)
		}
		actions, _, err := Clean(home, project, Options{})
		if err != nil {
			t.Fatal(err)
		}
		kept, ok := findAction(actions, Kept, "mcp/fs")
		if !ok || !strings.Contains(kept.Detail, "备份缺失") || !strings.Contains(kept.Detail, "保留未删除") {
			t.Fatalf("actions = %#v", actions)
		}
		if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "npx" {
			t.Fatalf("备份缺失时改动了写入内容: %#v", got)
		}
		manifest, err := Load(home, project)
		if err != nil || manifest == nil || len(manifest.MCP) != 1 || manifest.MCP[0].Name != "fs" || manifest.MCP[0].Origin != OriginForced {
			t.Fatalf("清单 = %#v, %v, 期望保留 forced fs", manifest, err)
		}
		if _, err := os.Stat(state); err != nil {
			t.Fatalf("状态目录未保留: %v", err)
		}
		writePath(t, mcpBackupPath(state, mcpBackendPi, "fs"), piBackup)
		writePath(t, mcpBackupPath(state, mcpBackendCodex, "fs"), codexBackup)
		actions, _, err = Clean(home, project, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := findAction(actions, McpRestored, "fs"); !ok {
			t.Fatalf("actions = %v, 期望 McpRestored fs", actionKinds(actions))
		}
		if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "project" {
			t.Fatalf("补齐备份后未还原: %#v", got)
		}
		if manifest, err := Load(home, project); err != nil || manifest != nil {
			t.Fatalf("清单 = %#v, %v, 期望删除", manifest, err)
		}
		if _, err := os.Stat(state); !os.IsNotExist(err) {
			t.Fatalf("状态目录残留: %v", err)
		}
	})

	t.Run("预存在空 MCP 文件保留", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "")
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
		if _, err := Sync(home, project, m, Options{}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := Clean(home, project, Options{}); err != nil {
			t.Fatal(err)
		}
		for _, rel := range []string{PiDirRel, PiMCPRel, CodexDirRel, CodexConfigRel} {
			if _, err := os.Lstat(filepath.Join(project, rel)); err != nil {
				t.Fatalf("预存在路径 %s 未保留: %v", rel, err)
			}
		}
		if pi := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers"); len(pi) != 0 {
			t.Fatalf("Pi 条目 = %#v, 期望空", pi)
		}
	})

	t.Run("单个备份缺失保留未删除", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\n")
		m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
		if _, err := Sync(home, project, m, Options{Force: true}); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(mcpBackupPath(StateDir(home, project), mcpBackendCodex, "fs")); err != nil {
			t.Fatal(err)
		}
		actions, _, err := Clean(home, project, Options{})
		if err != nil {
			t.Fatal(err)
		}
		kept, ok := findAction(actions, Kept, "mcp/fs")
		if !ok || !strings.Contains(kept.Detail, "备份缺失") || !strings.Contains(kept.Detail, "保留未删除") {
			t.Fatalf("actions = %#v", actions)
		}
		if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "npx" {
			t.Fatalf("Pi 写入内容被改动: %#v", got)
		}
		if got := readFileString(t, filepath.Join(project, CodexConfigRel)); !strings.Contains(got, "npx") {
			t.Fatalf("Codex 写入内容被改动: %q", got)
		}
		if manifest, err := Load(home, project); err != nil || manifest == nil || len(manifest.MCP) != 1 {
			t.Fatalf("清单 = %#v, %v, 期望保留条目", manifest, err)
		}
	})

	t.Run("external 条目保留", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"npx"}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'npx'\n")
		if _, err := Sync(home, project, mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`), Options{}); err != nil {
			t.Fatal(err)
		}
		before := snapshotTree(t, project)
		actions, _, err := Clean(home, project, Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, action := range actions {
			switch action.Kind {
			case McpWritten, McpForced, McpRemoved, McpRestored, Kept:
				t.Fatalf("external 条目不应产生动作: %#v", actions)
			}
		}
		if after := snapshotTree(t, project); !reflect.DeepEqual(before, after) {
			t.Fatalf("external 条目被改动: %v → %v", before, after)
		}
		if got, err := Load(home, project); err != nil || got != nil {
			t.Fatalf("清单 = %#v, %v", got, err)
		}
	})

	t.Run("配置文件无法解析保留条目", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		m := mcpMode(t, "demo", "提示\n", `{"mcpServers":{"fs":{"command":"npx"}}}`, "one")
		if _, err := Sync(home, project, m, Options{}); err != nil {
			t.Fatal(err)
		}
		writePath(t, filepath.Join(project, CodexConfigRel), "not toml [[[")
		actions, _, err := Clean(home, project, Options{})
		if err != nil {
			t.Fatal(err)
		}
		kept, ok := findAction(actions, Kept, "mcp")
		if !ok || !strings.Contains(kept.Detail, "配置文件无法解析") {
			t.Fatalf("actions = %#v", actions)
		}
		if _, ok := findAction(actions, Removed, "one"); !ok {
			t.Fatalf("技能未被清理: %#v", actions)
		}
		manifest, err := Load(home, project)
		if err != nil || manifest == nil || len(manifest.MCP) != 1 || len(manifest.Skills) != 0 {
			t.Fatalf("清单 = %#v, %v", manifest, err)
		}
		if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers"); len(got) != 1 {
			t.Fatalf("Pi 文件被改动: %#v", got)
		}
	})
}

func TestCleanMCPRollback(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 绕过目录权限，无法注入写失败")
	}
	home, project := t.TempDir(), t.TempDir()
	m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
	if _, err := Sync(home, project, m, Options{}); err != nil {
		t.Fatal(err)
	}
	beforePi := readFileString(t, filepath.Join(project, PiMCPRel))
	beforeCodex := readFileString(t, filepath.Join(project, CodexConfigRel))
	if err := os.Chmod(filepath.Join(project, CodexDirRel), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(project, CodexDirRel), 0o700) })

	_, _, err := Clean(home, project, Options{})
	if err == nil || !strings.Contains(err.Error(), "已回滚全部变更") {
		t.Fatalf("Clean = %v, 期望回滚错误", err)
	}
	if got := readFileString(t, filepath.Join(project, PiMCPRel)); got != beforePi {
		t.Fatalf("Pi 未回滚: %q, 期望 %q", got, beforePi)
	}
	if got := readFileString(t, filepath.Join(project, CodexConfigRel)); got != beforeCodex {
		t.Fatalf("Codex 被改动: %q", got)
	}
	manifest, err := Load(home, project)
	if err != nil || manifest == nil || len(manifest.MCP) != 1 {
		t.Fatalf("清单 = %#v, %v", manifest, err)
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
