package projwrite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPBackupIsolation(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	writePath(t, filepath.Join(project, ".agents", "skills", "mcp", "SKILL.md"), "project skill\n")
	writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
	writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\n")
	m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`, "mcp")
	if _, err := Sync(home, project, m, Options{Force: true}); err != nil {
		t.Fatalf("Sync: %v", err)
	}
	state := StateDir(home, project)
	skillBackup := filepath.Join(state, BackupsName, "mcp")
	if got := readFileString(t, filepath.Join(skillBackup, "SKILL.md")); got != "project skill\n" {
		t.Fatalf("技能备份 = %q", got)
	}
	for _, backend := range []string{mcpBackendPi, mcpBackendCodex} {
		if _, err := os.Stat(mcpBackupPath(state, backend, "fs")); err != nil {
			t.Fatalf("缺少 MCP 备份 %s: %v", backend, err)
		}
	}
	for _, path := range []string{filepath.Join(skillBackup, "pi"), filepath.Join(skillBackup, "codex")} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("MCP 备份写入技能备份目录内: %s, %v", path, err)
		}
	}

	// 手改 MCP 使 clean 保留 forced 条目，同时还原技能。
	writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"hand"}}}`)
	writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'hand'\n")
	actions, _, err := Clean(home, project, Options{})
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	if _, ok := findAction(actions, Restored, "mcp"); !ok {
		t.Fatalf("actions = %v, 期望还原技能 mcp", actionKinds(actions))
	}
	if _, ok := findAction(actions, Kept, "mcp/fs"); !ok {
		t.Fatalf("actions = %v, 期望保留 mcp/fs", actionKinds(actions))
	}
	if got := readFileString(t, filepath.Join(project, ".agents", "skills", "mcp", "SKILL.md")); got != "project skill\n" {
		t.Fatalf("技能还原内容 = %q", got)
	}
	for _, rel := range []string{filepath.Join(".agents", "skills", "mcp", "pi"), filepath.Join(".agents", "skills", "mcp", "codex")} {
		if _, err := os.Lstat(filepath.Join(project, rel)); !os.IsNotExist(err) {
			t.Fatalf("技能目录被 MCP 备份污染: %s, %v", rel, err)
		}
	}
	for _, backend := range []string{mcpBackendPi, mcpBackendCodex} {
		if _, err := os.Stat(mcpBackupPath(state, backend, "fs")); err != nil {
			t.Fatalf("技能还原误删 MCP 备份 %s: %v", backend, err)
		}
	}
	manifest, err := Load(home, project)
	if err != nil || manifest == nil || len(manifest.MCP) != 1 || manifest.MCP[0].Name != "fs" || manifest.MCP[0].Origin != OriginForced {
		t.Fatalf("清单 = %#v, %v, 期望保留 forced fs", manifest, err)
	}

	actions, _, err = Clean(home, project, Options{Force: true})
	if err != nil {
		t.Fatalf("Clean force: %v", err)
	}
	if _, ok := findAction(actions, McpRestored, "fs"); !ok {
		t.Fatalf("actions = %v, 期望 McpRestored fs", actionKinds(actions))
	}
	if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "project" {
		t.Fatalf("MCP 未还原: %#v", got)
	}
	if manifest, err := Load(home, project); err != nil || manifest != nil {
		t.Fatalf("清单 = %#v, %v, 期望删除", manifest, err)
	}
	if _, err := os.Stat(state); !os.IsNotExist(err) {
		t.Fatalf("状态目录残留: %v", err)
	}
}

func TestMCPBackupIsolationReverseOrder(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
	writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\n")
	mcpOnly := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
	if _, err := Sync(home, project, mcpOnly, Options{Force: true}); err != nil {
		t.Fatalf("Sync MCP: %v", err)
	}
	state := StateDir(home, project)
	if _, err := os.Stat(mcpBackupPath(state, mcpBackendPi, "fs")); err != nil {
		t.Fatalf("缺少 MCP 备份: %v", err)
	}
	writePath(t, filepath.Join(project, ".agents", "skills", "mcp", "SKILL.md"), "project skill\n")
	withSkill := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`, "mcp")
	if _, err := Sync(home, project, withSkill, Options{Force: true}); err != nil {
		t.Fatalf("Sync 技能 mcp 与 MCP 共存失败: %v", err)
	}
	if _, err := os.Stat(filepath.Join(state, BackupsName, "mcp", "SKILL.md")); err != nil {
		t.Fatalf("缺少技能备份: %v", err)
	}
}

func TestSyncMCPForcedBackupMissing(t *testing.T) {
	setup := func(t *testing.T) (string, string, string) {
		t.Helper()
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\n")
		if _, err := Sync(home, project, mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`), Options{Force: true}); err != nil {
			t.Fatal(err)
		}
		return home, project, StateDir(home, project)
	}

	t.Run("单端备份缺失", func(t *testing.T) {
		home, project, state := setup(t)
		if err := os.Remove(mcpBackupPath(state, mcpBackendCodex, "fs")); err != nil {
			t.Fatal(err)
		}
		beforePi := readFileString(t, filepath.Join(project, PiMCPRel))
		beforeCodex := readFileString(t, filepath.Join(project, CodexConfigRel))
		actions, err := Sync(home, project, mcpMode(t, "b", "", `{"mcpServers":{}}`), Options{})
		if err != nil {
			t.Fatalf("Sync: %v", err)
		}
		kept, ok := findAction(actions, Kept, "mcp/fs")
		if !ok || !strings.Contains(kept.Detail, "备份缺失") || !strings.Contains(kept.Detail, "保留未删除") || !strings.Contains(kept.Detail, mcpBackupPath(state, mcpBackendCodex, "fs")) {
			t.Fatalf("actions = %#v", actions)
		}
		if got := readFileString(t, filepath.Join(project, PiMCPRel)); got != beforePi {
			t.Fatalf("Pi 被改动: %q → %q", beforePi, got)
		}
		if got := readFileString(t, filepath.Join(project, CodexConfigRel)); got != beforeCodex {
			t.Fatalf("Codex 被改动: %q → %q", beforeCodex, got)
		}
		if _, err := os.Stat(mcpBackupPath(state, mcpBackendPi, "fs")); err != nil {
			t.Fatalf("完好备份被删除: %v", err)
		}
		manifest, err := Load(home, project)
		if err != nil || manifest == nil || len(manifest.MCP) != 1 || manifest.MCP[0].Name != "fs" {
			t.Fatalf("清单 = %#v, %v, 期望保留条目", manifest, err)
		}
	})

	t.Run("双端备份缺失", func(t *testing.T) {
		home, project, state := setup(t)
		if err := os.RemoveAll(mcpBackupRoot(state)); err != nil {
			t.Fatal(err)
		}
		actions, err := Sync(home, project, mcpMode(t, "b", "", `{"mcpServers":{}}`), Options{})
		if err != nil {
			t.Fatalf("Sync: %v", err)
		}
		kept, ok := findAction(actions, Kept, "mcp/fs")
		if !ok || !strings.Contains(kept.Detail, "备份缺失") || !strings.Contains(kept.Detail, "保留未删除") {
			t.Fatalf("actions = %#v", actions)
		}
		if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "npx" {
			t.Fatalf("Pi 被改动: %#v", got)
		}
		if got := readFileString(t, filepath.Join(project, CodexConfigRel)); !strings.Contains(got, "npx") {
			t.Fatalf("Codex 被改动: %q", got)
		}
		manifest, err := Load(home, project)
		if err != nil || manifest == nil || len(manifest.MCP) != 1 {
			t.Fatalf("清单 = %#v, %v, 期望保留条目", manifest, err)
		}
	})

	t.Run("备份损坏", func(t *testing.T) {
		home, project, state := setup(t)
		writePath(t, mcpBackupPath(state, mcpBackendCodex, "fs"), "not json")
		actions, err := Sync(home, project, mcpMode(t, "b", "", `{"mcpServers":{}}`), Options{})
		if err != nil {
			t.Fatalf("Sync: %v", err)
		}
		kept, ok := findAction(actions, Kept, "mcp/fs")
		if !ok || !strings.Contains(kept.Detail, "备份无效") || !strings.Contains(kept.Detail, "保留未删除") {
			t.Fatalf("actions = %#v", actions)
		}
		if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "npx" {
			t.Fatalf("Pi 被改动: %#v", got)
		}
	})
}

func TestSyncMCPForcedModifiedDetail(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
	writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\n")
	if _, err := Sync(home, project, mcpMode(t, "a", "", `{"mcpServers":{"fs":{"command":"npx"}}}`), Options{Force: true}); err != nil {
		t.Fatal(err)
	}
	writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"hand"}}}`)
	writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'hand'\n")
	b := mcpMode(t, "b", "", `{"mcpServers":{}}`)
	actions, err := Sync(home, project, b, Options{})
	if err != nil {
		t.Fatal(err)
	}
	kept, ok := findAction(actions, Kept, "mcp/fs")
	if !ok || kept.Detail != keepMCPRestoreDetail(mcpBackupRoot(StateDir(home, project))) {
		t.Fatalf("actions = %#v", actions)
	}
	if strings.Contains(kept.Detail, "删除") {
		t.Fatalf("forced 提示仍为删除: %q", kept.Detail)
	}
	actions, err = Sync(home, project, b, Options{Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := findAction(actions, McpRestored, "fs"); !ok {
		t.Fatalf("actions = %v, 期望 McpRestored fs", actionKinds(actions))
	}
	if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "project" {
		t.Fatalf("未还原原始条目: %#v", got)
	}
}

func TestCleanMCPNormalizedCollision(t *testing.T) {
	setup := func(t *testing.T) (string, string, string) {
		t.Helper()
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"a-b":{"command":"project"}}}`)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.a-b]\ncommand = 'project'\n")
		if _, err := Sync(home, project, mcpMode(t, "demo", "", `{"mcpServers":{"a-b":{"command":"npx"}}}`), Options{Force: true}); err != nil {
			t.Fatal(err)
		}
		return home, project, StateDir(home, project)
	}

	t.Run("Pi 归一同名冲突", func(t *testing.T) {
		home, project, state := setup(t)
		writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"a_b":{"command":"user"}}}`)
		actions, _, err := Clean(home, project, Options{})
		if err != nil {
			t.Fatal(err)
		}
		kept, ok := findAction(actions, Kept, "mcp/a-b")
		if !ok || !strings.Contains(kept.Detail, "归一重名") || !strings.Contains(kept.Detail, "保留未删除") {
			t.Fatalf("actions = %#v", actions)
		}
		pi := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")
		if len(pi) != 1 || pi["a_b"]["command"] != "user" {
			t.Fatalf("Pi 出现了冲突条目: %#v", pi)
		}
		if got := readFileString(t, filepath.Join(project, CodexConfigRel)); !strings.Contains(got, "npx") {
			t.Fatalf("Codex 被改动: %q", got)
		}
		if _, err := os.Stat(mcpBackupPath(state, mcpBackendPi, "a-b")); err != nil {
			t.Fatalf("Pi 备份被删除: %v", err)
		}
		if manifest, err := Load(home, project); err != nil || manifest == nil || len(manifest.MCP) != 1 {
			t.Fatalf("清单 = %#v, %v, 期望保留条目", manifest, err)
		}
	})

	t.Run("Codex 归一同名冲突", func(t *testing.T) {
		home, project, state := setup(t)
		writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.a_b]\ncommand = 'user'\n")
		actions, _, err := Clean(home, project, Options{})
		if err != nil {
			t.Fatal(err)
		}
		kept, ok := findAction(actions, Kept, "mcp/a-b")
		if !ok || !strings.Contains(kept.Detail, "归一重名") || !strings.Contains(kept.Detail, "保留未删除") {
			t.Fatalf("actions = %#v", actions)
		}
		codex, err := readCodexMCP(project)
		if err != nil {
			t.Fatal(err)
		}
		if len(codex.servers) != 1 || codex.servers["a_b"]["command"] != "user" {
			t.Fatalf("Codex 出现了冲突条目: %#v", codex.servers)
		}
		if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["a-b"]["command"]; got != "npx" {
			t.Fatalf("Pi 被改动: %#v", got)
		}
		if _, err := os.Stat(mcpBackupPath(state, mcpBackendCodex, "a-b")); err != nil {
			t.Fatalf("Codex 备份被删除: %v", err)
		}
	})
}

func TestCleanMCPCorruptBackup(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
	writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\n")
	if _, err := Sync(home, project, mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`), Options{Force: true}); err != nil {
		t.Fatal(err)
	}
	state := StateDir(home, project)
	codexBackup := readFileString(t, mcpBackupPath(state, mcpBackendCodex, "fs"))
	writePath(t, mcpBackupPath(state, mcpBackendCodex, "fs"), "not json")
	actions, _, err := Clean(home, project, Options{})
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	kept, ok := findAction(actions, Kept, "mcp/fs")
	if !ok || !strings.Contains(kept.Detail, "备份无效") || !strings.Contains(kept.Detail, "保留未删除") || !strings.Contains(kept.Detail, mcpBackupPath(state, mcpBackendCodex, "fs")) {
		t.Fatalf("actions = %#v", actions)
	}
	if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "npx" {
		t.Fatalf("项目被改动: %#v", got)
	}
	if manifest, err := Load(home, project); err != nil || manifest == nil || len(manifest.MCP) != 1 {
		t.Fatalf("清单 = %#v, %v, 期望保留条目", manifest, err)
	}
	writePath(t, mcpBackupPath(state, mcpBackendCodex, "fs"), codexBackup)
	actions, _, err = Clean(home, project, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := findAction(actions, McpRestored, "fs"); !ok {
		t.Fatalf("actions = %v, 期望 McpRestored fs", actionKinds(actions))
	}
	if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["command"]; got != "project" {
		t.Fatalf("未还原: %#v", got)
	}
}

func TestCleanMCPStaleCreated(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	m := mcpMode(t, "demo", "提示\n", `{"mcpServers":{"fs":{"command":"npx"}}}`, "one")
	if _, err := Sync(home, project, m, Options{}); err != nil {
		t.Fatal(err)
	}
	writePath(t, filepath.Join(project, ".agents", "skills", "one", "SKILL.md"), "hand\n")
	if _, _, err := Clean(home, project, Options{}); err != nil {
		t.Fatal(err)
	}
	manifest, err := Load(home, project)
	if err != nil || manifest == nil {
		t.Fatalf("清单 = %#v, %v, 期望保留", manifest, err)
	}
	for _, rel := range []string{PiDirRel, PiMCPRel, CodexDirRel, CodexConfigRel, AgentsRel} {
		if containsString(manifest.Created, rel) {
			t.Fatalf("created 仍含已回收路径 %s: %v", rel, manifest.Created)
		}
	}
	if !containsString(manifest.Created, ".agents") || !containsString(manifest.Created, ".agents/skills") {
		t.Fatalf("created = %v, 期望保留技能目录", manifest.Created)
	}
	writePath(t, filepath.Join(project, PiMCPRel), `{"mcpServers":{}}`)
	writePath(t, filepath.Join(project, CodexConfigRel), "")
	if _, _, err := Clean(home, project, Options{Force: true}); err != nil {
		t.Fatal(err)
	}
	if got := readFileString(t, filepath.Join(project, PiMCPRel)); got != `{"mcpServers":{}}` {
		t.Fatalf("用户重建的 Pi 文件被删除或改动: %q", got)
	}
	if got := readFileString(t, filepath.Join(project, CodexConfigRel)); got != "" {
		t.Fatalf("用户重建的 Codex 文件被删除或改动: %q", got)
	}
}

func TestCleanMCPUnreadablePrune(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 绕过文件权限")
	}
	home, project := t.TempDir(), t.TempDir()
	m := mcpMode(t, "demo", "提示\n", `{"mcpServers":{"fs":{"command":"npx"}}}`, "one")
	if _, err := Sync(home, project, m, Options{}); err != nil {
		t.Fatal(err)
	}
	piPath := filepath.Join(project, PiMCPRel)
	if err := os.Chmod(piPath, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(piPath, 0o600) })
	actions, _, err := Clean(home, project, Options{})
	if err != nil {
		t.Fatalf("Clean: %v", err)
	}
	kept, ok := findAction(actions, Kept, "mcp")
	if !ok || !strings.Contains(kept.Detail, "配置文件无法解析") {
		t.Fatalf("actions = %#v", actions)
	}
	if _, err := os.Stat(filepath.Join(project, SkillsRel, "one")); !os.IsNotExist(err) {
		t.Fatalf("技能未清理: %v", err)
	}
	if _, err := os.Stat(piPath); err != nil {
		t.Fatalf("MCP 文件未保留: %v", err)
	}
	manifest, err := Load(home, project)
	if err != nil || manifest == nil || len(manifest.MCP) != 1 || manifest.MCP[0].Name != "fs" || len(manifest.Skills) != 0 {
		t.Fatalf("清单 = %#v, %v, 期望仅保留 MCP", manifest, err)
	}
}

func TestSyncMCPManagedUnknownFields(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	writePath(t, filepath.Join(project, PiMCPRel), `{"$schema":"x","z":1,"mcpServers":{"keep":{"command":"k","timeout":5},"fs":{"command":"project","timeout":7}}}`)
	writePath(t, filepath.Join(project, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\ntimeout = 7\n")
	m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`)
	if _, err := Sync(home, project, m, Options{}); err == nil || !strings.Contains(err.Error(), "整体重写") {
		t.Fatalf("冲突错误 = %v, 期望含整体重写说明", err)
	}
	if _, err := Sync(home, project, m, Options{Force: true}); err != nil {
		t.Fatal(err)
	}
	data := readFileString(t, filepath.Join(project, PiMCPRel))
	if !strings.Contains(data, `"$schema"`) || !strings.Contains(data, `"z"`) {
		t.Fatalf("未知顶层键丢失: %s", data)
	}
	pi := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")
	if pi["keep"]["timeout"] != float64(5) {
		t.Fatalf("未托管服务器未知字段丢失: %#v", pi["keep"])
	}
	if pi["fs"]["command"] != "npx" {
		t.Fatalf("托管条目未更新: %#v", pi["fs"])
	}
	if _, ok := pi["fs"]["timeout"]; ok {
		t.Fatalf("托管条目额外字段应被整体替换: %#v", pi["fs"])
	}
	state := StateDir(home, project)
	backup := readFileString(t, mcpBackupPath(state, mcpBackendPi, "fs"))
	if !strings.Contains(backup, `"timeout":7`) {
		t.Fatalf("备份未保留原始条目: %q", backup)
	}
	if _, _, err := Clean(home, project, Options{}); err != nil {
		t.Fatal(err)
	}
	if got := readJSONMap(t, filepath.Join(project, PiMCPRel), "mcpServers")["fs"]["timeout"]; got != float64(7) {
		t.Fatalf("还原后未恢复原始字段: %#v", got)
	}
}

func TestSyncMCPFilePermissions(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	if _, err := Sync(home, project, mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`), Options{}); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{PiMCPRel, CodexConfigRel} {
		info, err := os.Stat(filepath.Join(project, rel))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Fatalf("%s 权限 = %o, 期望 644", rel, info.Mode().Perm())
		}
	}

	home2, project2 := t.TempDir(), t.TempDir()
	writePath(t, filepath.Join(project2, PiMCPRel), `{"mcpServers":{"fs":{"command":"project"}}}`)
	writePath(t, filepath.Join(project2, CodexConfigRel), "[mcp_servers.fs]\ncommand = 'project'\n")
	if _, err := Sync(home2, project2, mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`), Options{Force: true}); err != nil {
		t.Fatal(err)
	}
	state := StateDir(home2, project2)
	for _, backend := range []string{mcpBackendPi, mcpBackendCodex} {
		info, err := os.Stat(mcpBackupPath(state, backend, "fs"))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s 备份权限 = %o, 期望 600", backend, info.Mode().Perm())
		}
	}
}

func TestInspectMCPSkillNamedMCP(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	m := mcpMode(t, "demo", "", `{"mcpServers":{"fs":{"command":"npx"}}}`, "mcp")
	if _, err := Sync(home, project, m, Options{}); err != nil {
		t.Fatal(err)
	}
	writePath(t, filepath.Join(project, SkillsRel, "mcp", "SKILL.md"), "hand\n")
	writePath(t, filepath.Join(project, CodexConfigRel), "not toml [[[")
	old, err := Load(home, project)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Inspect(project, m, old)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Modified {
		t.Fatalf("Inspect = %#v, 期望 Modified", got)
	}
	var hasSkill, hasConfig bool
	for _, item := range got.Items {
		if item.Name == "mcp" && item.Kind == DiffModified {
			hasSkill = true
		}
		if item.Name == "mcp" && item.Kind == DiffUnparseable {
			hasConfig = true
		}
	}
	if !hasSkill || !hasConfig || len(got.Items) != 2 {
		t.Fatalf("Inspect Items = %#v, 期望同时含技能修改与配置无法解析", got.Items)
	}
}
