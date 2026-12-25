package main

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"amode/internal/projwrite"
	"amode/internal/selector"
)

func writeModeMCP(t *testing.T, e *env, name, content string, files ...string) string {
	t.Helper()
	dir := e.writeMode(t, name, files...)
	writeContent(t, filepath.Join(dir, "mcp.json"), content)
	return dir
}

func TestApplyMCPCommand(t *testing.T) {
	t.Run("写入状态清理完整闭环", func(t *testing.T) {
		e := newEnv(t)
		modeDir := writeModeMCP(t, e, "demo", `{"mcpServers":{"fs":{"command":"npx","args":["-y","srv"]},"web":{"url":"https://x"}}}`, "MODE.md")
		writeContent(t, filepath.Join(modeDir, "MODE.md"), "提示\n")
		work := t.TempDir()

		stdout, stderr, code := e.run(t, work, "apply", "demo")
		want := "已写入提示词块 AGENTS.md\n已写入 MCP fs\n已写入 MCP web\n已绑定 demo\n"
		if code != 0 || stdout != want || stderr != "" {
			t.Fatalf("apply = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if _, err := os.Stat(filepath.Join(work, projwrite.PiMCPRel)); err != nil {
			t.Fatalf("未写入 .pi/mcp.json: %v", err)
		}
		if _, err := os.Stat(filepath.Join(work, projwrite.CodexConfigRel)); err != nil {
			t.Fatalf("未写入 .codex/config.toml: %v", err)
		}
		m := manifest(t, e, work)
		if len(m.MCP) != 2 || m.MCP[0].Name != "fs" || m.MCP[1].Name != "web" {
			t.Fatalf("清单 MCP = %#v", m.MCP)
		}
		for _, rel := range []string{".pi", ".pi/mcp.json", ".codex", ".codex/config.toml"} {
			if !slices.Contains(m.Created, rel) {
				t.Fatalf("created = %v, 缺少 %s", m.Created, rel)
			}
		}

		stdout, stderr, code = e.run(t, work, "status")
		wantStatus := "模式：demo\n提示词：" + filepath.Join(modeDir, "MODE.md") + "\n技能：无\nMCP：fs, web\n状态：一致\n"
		if code != 0 || stderr != "" || stdout != wantStatus {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, wantStatus)
		}
		stdout, stderr, code = e.run(t, t.TempDir(), "info", "demo")
		wantInfo := "模式：demo\n提示词：" + filepath.Join(modeDir, "MODE.md") + "\n技能：无\nMCP：fs, web\n"
		if code != 0 || stderr != "" || stdout != wantInfo {
			t.Fatalf("info = %q, %q, %d, 期望 %q", stdout, stderr, code, wantInfo)
		}

		stdout, stderr, code = e.run(t, work, "clean")
		wantClean := "已移除提示词块 AGENTS.md\n已删除 MCP fs\n已删除 MCP web\n已解绑 demo\n"
		if code != 0 || stderr != "" || stdout != wantClean {
			t.Fatalf("clean = %q, %q, %d, 期望 %q", stdout, stderr, code, wantClean)
		}
		if entries, err := os.ReadDir(work); err != nil || len(entries) != 0 {
			t.Fatalf("项目内残留 %v, %v", entries, err)
		}
		if _, err := os.Stat(e.state(t, work)); !os.IsNotExist(err) {
			t.Fatalf("状态目录残留: %v", err)
		}
	})

	t.Run("无 MCP 模式不创建项目文件", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo")
		work := t.TempDir()
		stdout, stderr, code := e.run(t, work, "apply", "demo")
		if code != 0 || stdout != "已绑定 demo\n" || stderr != "" {
			t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
		}
		for _, rel := range []string{".pi", ".pi/mcp.json", ".codex", ".codex/config.toml"} {
			if _, err := os.Lstat(filepath.Join(work, rel)); !os.IsNotExist(err) {
				t.Fatalf("不应创建 %s: %v", rel, err)
			}
		}
	})
}

func TestApplyMCPConflictCommand(t *testing.T) {
	e := newEnv(t)
	writeModeMCP(t, e, "demo", `{"mcpServers":{"fs":{"command":"npx"}}}`)
	work := t.TempDir()
	writeContent(t, filepath.Join(work, ".pi", "mcp.json"), `{"mcpServers":{"fs":{"command":"project"}}}`)
	writeContent(t, filepath.Join(work, ".codex", "config.toml"), "[mcp_servers.fs]\ncommand = 'project'\n")
	before := snapshot(t, work)

	stdout, stderr, code := e.run(t, work, "apply", "demo")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "MCP 条目 fs") || !strings.Contains(stderr, "--force") {
		t.Fatalf("apply 冲突 = %q, %q, %d", stdout, stderr, code)
	}
	if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
		t.Fatalf("冲突时项目被改动: %v → %v", before, after)
	}
	if got := e.bindings(t); len(got) != 0 {
		t.Fatalf("bindings = %#v, 期望为空", got)
	}

	backupRoot := filepath.Join(e.state(t, work), projwrite.MCPBackupsName)
	stdout, stderr, code = e.run(t, work, "apply", "demo", "--force")
	want := "已覆盖 MCP fs（原内容备份到 " + backupRoot + "）\n已绑定 demo\n"
	if code != 0 || stderr != "" || stdout != want {
		t.Fatalf("apply --force = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
	}
	for _, path := range []string{filepath.Join(backupRoot, "pi", "fs"), filepath.Join(backupRoot, "codex", "fs")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("缺少备份 %s: %v", path, err)
		}
	}
	if stdout, _, code := e.run(t, work, "status"); code != 0 || !strings.Contains(stdout, "状态：一致") {
		t.Fatalf("status = %q, %d", stdout, code)
	}

	stdout, stderr, code = e.run(t, work, "clean")
	if code != 0 || stderr != "" || stdout != "已还原 MCP fs\n已解绑 demo\n" {
		t.Fatalf("clean = %q, %q, %d", stdout, stderr, code)
	}
	if got := readText(t, filepath.Join(work, ".pi", "mcp.json")); !strings.Contains(got, `"project"`) {
		t.Fatalf("Pi 未还原: %q", got)
	}
	if got := readText(t, filepath.Join(work, ".codex", "config.toml")); !strings.Contains(got, "project") {
		t.Fatalf("Codex 未还原: %q", got)
	}
	if _, err := os.Stat(backupRoot); !os.IsNotExist(err) {
		t.Fatalf("备份未删除: %v", err)
	}
	if _, err := os.Stat(e.state(t, work)); !os.IsNotExist(err) {
		t.Fatalf("状态目录残留: %v", err)
	}
}

func TestStatusMCPCommand(t *testing.T) {
	e := newEnv(t)
	modeDir := writeModeMCP(t, e, "demo", `{"mcpServers":{"fs":{"command":"npx"},"web":{"url":"https://a"}}}`)
	work := t.TempDir()
	e.run(t, work, "apply", "demo")

	// 手改 Pi 条目
	writeContent(t, filepath.Join(work, ".pi", "mcp.json"), `{"mcpServers":{"fs":{"command":"hand"},"web":{"url":"https://a"}}}`)
	stdout, stderr, code := e.run(t, work, "status")
	want := "模式：demo\n提示词：无\n技能：无\nMCP：fs, web\n状态：写入内容已被修改\nmcp/fs：写入内容已被修改\n"
	if code != 0 || stderr != "" || stdout != want {
		t.Fatalf("status 手改 = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
	}

	// 删除 Codex 中的 web 条目
	writeContent(t, filepath.Join(work, ".codex", "config.toml"), "[mcp_servers.fs]\ncommand = 'npx'\n")
	stdout, _, code = e.run(t, work, "status")
	if code != 0 || !strings.Contains(stdout, "状态：写入内容已被修改\n") || !strings.Contains(stdout, "mcp/fs：写入内容已被修改\n") || !strings.Contains(stdout, "mcp/web：写入后已被删除\n") {
		t.Fatalf("status 删除 = %q, %d", stdout, code)
	}

	// 修回项目并修改模式
	if _, _, code := e.run(t, work, "apply", "demo", "--force"); code != 0 {
		t.Fatalf("apply --force 退出码 = %d", code)
	}
	writeContent(t, filepath.Join(modeDir, "mcp.json"), `{"mcpServers":{"fs":{"command":"npx","args":["x"]},"new":{"url":"https://n"}}}`)
	stdout, stderr, code = e.run(t, work, "status")
	wantStale := "模式：demo\n提示词：无\n技能：无\nMCP：fs, new\n状态：与模式库不一致，可 amode apply 重新写入\n" +
		"mcp/fs：与模式库内容不同\nmcp/new：与模式库内容不同\nmcp/web：与模式库内容不同\n"
	if code != 0 || stderr != "" || stdout != wantStale {
		t.Fatalf("status 模式变化 = %q, %q, %d, 期望 %q", stdout, stderr, code, wantStale)
	}

	// 项目配置无法解析
	writeContent(t, filepath.Join(work, ".codex", "config.toml"), "not toml [[[")
	stdout, stderr, code = e.run(t, work, "status")
	if code != 0 || stderr != "" || !strings.Contains(stdout, "状态：写入内容已被修改\n") || !strings.Contains(stdout, "mcp：配置文件无法解析\n") {
		t.Fatalf("status 配置损坏 = %q, %q, %d", stdout, stderr, code)
	}
}

func TestCleanMCPCommand(t *testing.T) {
	t.Run("手改保留退出 1 与 force 清理", func(t *testing.T) {
		e := newEnv(t)
		writeModeMCP(t, e, "demo", `{"mcpServers":{"fs":{"command":"npx"}}}`)
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		writeContent(t, filepath.Join(work, ".pi", "mcp.json"), `{"mcpServers":{"fs":{"command":"hand"}}}`)

		var code int
		var errOut string
		out := captureStdout(t, func() {
			errOut = captureStderr(t, func() { code = runClean([]string{work}) })
		})
		if code != 1 || out != "已解绑 demo\n" {
			t.Fatalf("clean = %q, %q, %d", out, errOut, code)
		}
		for _, want := range []string{"保留 mcp/fs：内容已被修改，--force 删除", "部分内容未清理"} {
			if !strings.Contains(errOut, want) {
				t.Fatalf("stderr = %q, 期望含 %q", errOut, want)
			}
		}
		if got := readText(t, filepath.Join(work, ".pi", "mcp.json")); !strings.Contains(got, `"hand"`) {
			t.Fatalf("手改内容 = %q", got)
		}

		out, errOut, code = e.run(t, work, "clean", "--force")
		if code != 0 || errOut != "" || out != "已删除 MCP fs\n" {
			t.Fatalf("clean --force = %q, %q, %d", out, errOut, code)
		}
		if entries, err := os.ReadDir(work); err != nil || len(entries) != 0 {
			t.Fatalf("清理后残留 %v, %v", entries, err)
		}
	})
}

func TestApplyMCPGitWarningCommand(t *testing.T) {
	e := newEnv(t)
	writeModeMCP(t, e, "demo", `{"mcpServers":{"fs":{"command":"npx"}}}`)
	work := t.TempDir()
	writeContent(t, filepath.Join(work, ".pi", "mcp.json"), `{"mcpServers":{"keep":{"command":"k"}}}`)
	writeContent(t, filepath.Join(work, ".codex", "config.toml"), "[mcp_servers.keep]\ncommand = 'k'\n")
	fakeTrackGit(t, ".pi/mcp.json", ".codex/config.toml")

	stdout, stderr, code := e.run(t, work, "apply", "demo")
	if code != 0 || !strings.Contains(stdout, "已写入 MCP fs\n") {
		t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
	}
	for _, want := range []string{
		"警告：.pi/mcp.json 已被 git 跟踪，改动将进入 git diff",
		"警告：.codex/config.toml 已被 git 跟踪，改动将进入 git diff",
	} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
		}
	}
	if strings.Contains(stderr, "git config") {
		t.Fatalf("不应修改 git 配置: %q", stderr)
	}
}

func TestApplyMCPFirstApplyNoGitignoreMCP(t *testing.T) {
	e := newEnv(t)
	writeModeMCP(t, e, "demo", `{"mcpServers":{"fs":{"command":"npx"}}}`)
	work := t.TempDir()
	fakeTrackGit(t)

	stdout, stderr, code := e.run(t, work, "apply", "demo")
	if code != 0 || stdout != "已写入 MCP fs\n已绑定 demo\n" {
		t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
	}
	if strings.Contains(stderr, ".pi/mcp.json") || strings.Contains(stderr, ".codex/config.toml") {
		t.Fatalf("stderr 不应建议忽略 MCP 文件: %q", stderr)
	}
}

func TestSyncProjectsMCPCommand(t *testing.T) {
	t.Run("add mcp 交互同步写入项目", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		got := withSelector(t, selectCall{indexes: []int{0}})

		var code int
		var errOut string
		out := captureStdout(t, func() {
			errOut = captureStderr(t, func() {
				code = runAddMcp([]string{"fs", "--url", "https://x", "-m", "demo"})
			})
		})
		want := "已添加 fs 到 demo\n同步项目 " + realPath(t, work) + "\n已写入 MCP fs\n"
		if code != 0 || out != want || errOut != "" {
			t.Fatalf("runAddMcp = %q, %q, %d, 期望 %q", out, errOut, code, want)
		}
		if len(*got) != 1 {
			t.Fatalf("选择器调用 %d 次, 期望 1 次", len(*got))
		}
		wantOpts := selector.Options{Title: "skill 同步到项目", ListTitle: "请选择需要同步的项目", Unit: "项目"}
		if (*got)[0].opts != wantOpts {
			t.Fatalf("选择器选项 = %#v, 期望 %#v", (*got)[0].opts, wantOpts)
		}
		if _, err := os.Stat(filepath.Join(work, ".pi", "mcp.json")); err != nil {
			t.Fatalf("项目未写入 MCP: %v", err)
		}
		if _, err := os.Stat(filepath.Join(work, ".codex", "config.toml")); err != nil {
			t.Fatalf("项目未写入 Codex MCP: %v", err)
		}
	})

	t.Run("remove 对 MCP 幂等", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		modeDir := e.writeMode(t, "demo", "MODE.md", "skills/demo-skill/SKILL.md")
		writeContent(t, filepath.Join(modeDir, "MODE.md"), "提示\n")
		writeContent(t, filepath.Join(modeDir, "mcp.json"), `{"mcpServers":{"fs":{"command":"npx"}}}`)
		if _, _, code := e.run(t, work, "apply", "demo"); code != 0 {
			t.Fatalf("apply 退出码 = %d", code)
		}
		beforePi := readText(t, filepath.Join(work, ".pi", "mcp.json"))
		beforeCodex := readText(t, filepath.Join(work, ".codex", "config.toml"))
		withSelector(t, selectCall{indexes: []int{0}})

		var code int
		out := captureStdout(t, func() {
			code = runRemove([]string{"--skill", "demo-skill", "-m", "demo"})
		})
		want := "已卸载 demo-skill 从 demo\n同步项目 " + realPath(t, work) + "\n已删除技能 demo-skill\n"
		if code != 0 || out != want {
			t.Fatalf("runRemove = %q, %d, 期望 %q", out, code, want)
		}
		if got := readText(t, filepath.Join(work, ".pi", "mcp.json")); got != beforePi {
			t.Fatalf("Pi MCP 被改动: %q → %q", beforePi, got)
		}
		if got := readText(t, filepath.Join(work, ".codex", "config.toml")); got != beforeCodex {
			t.Fatalf("Codex MCP 被改动: %q → %q", beforeCodex, got)
		}
	})

	t.Run("del 清理项目包含 MCP 且提示技能数不变", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		modeDir := e.writeMode(t, "demo", "skills/one/SKILL.md")
		writeContent(t, filepath.Join(modeDir, "mcp.json"), `{"mcpServers":{"fs":{"command":"npx"}}}`)
		if _, _, code := e.run(t, work, "apply", "demo"); code != 0 {
			t.Fatalf("apply 退出码 = %d", code)
		}
		prompt := withConfirm(t, true, nil)
		withSelector(t, selectCall{pick: pickLabels(realPath(t, work))})

		var code int
		var errOut string
		out := captureStdout(t, func() {
			errOut = captureStderr(t, func() { code = runDel([]string{"demo", "--yes"}) })
		})
		if code != 0 || errOut != "" || !strings.Contains(out, "清理项目 "+realPath(t, work)+"\n") ||
			!strings.Contains(out, "已删除技能 one\n") || !strings.Contains(out, "已删除 MCP fs\n") ||
			!strings.Contains(out, "已删除模式 demo\n") {
			t.Fatalf("runDel = %q, %q, %d", out, errOut, code)
		}
		if *prompt != "" {
			// --yes 跳过确认，确认提示不应被调用。
			t.Fatalf("--yes 仍调用确认: %q", *prompt)
		}
		if entries, err := os.ReadDir(work); err != nil || len(entries) != 0 {
			t.Fatalf("项目未清理完: %v, %v", entries, err)
		}
	})

	t.Run("del 确认提示技能计数不含 MCP", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		modeDir := e.writeMode(t, "demo", "skills/one/SKILL.md")
		writeContent(t, filepath.Join(modeDir, "mcp.json"), `{"mcpServers":{"fs":{"command":"npx"}}}`)
		if _, _, code := e.run(t, work, "apply", "demo"); code != 0 {
			t.Fatalf("apply 退出码 = %d", code)
		}
		prompt := withConfirm(t, true, nil)
		withSelector(t, selectCall{indexes: []int{}})

		var code int
		out := captureStdout(t, func() { code = runDel([]string{"demo"}) })
		if code != 0 || !strings.Contains(out, "已删除模式 demo") {
			t.Fatalf("runDel = %q, %d", out, code)
		}
		if *prompt != "删除模式 demo 及其 1 个技能？[y/N]" {
			t.Fatalf("确认提示 = %q", *prompt)
		}
	})
}
