package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseInit(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want initOptions
		ok   bool
	}{
		{"仅模式名", []string{"demo"}, initOptions{Name: "demo"}, true},
		{"空模式名交给校验", []string{""}, initOptions{Name: ""}, true},
		{"模式名与 from", []string{"demo", "--from", "p"}, initOptions{Name: "demo", From: "p"}, true},
		{"from 在前", []string{"--from", "p", "demo"}, initOptions{Name: "demo", From: "p"}, true},
		{"from 内联", []string{"--from=p", "demo"}, initOptions{Name: "demo", From: "p"}, true},
		{"短横线 from", []string{"demo", "-from", "p"}, initOptions{Name: "demo", From: "p"}, true},
		{"force 带 from", []string{"demo", "--from", "p", "--force"}, initOptions{Name: "demo", From: "p", Force: true}, true},
		{"force 在前", []string{"--force", "demo", "--from=p"}, initOptions{Name: "demo", From: "p", Force: true}, true},
		{"缺模式名", []string{"--from", "p"}, initOptions{}, false},
		{"缺 from 值", []string{"demo", "--from"}, initOptions{}, false},
		{"空 from", []string{"demo", "--from="}, initOptions{}, false},
		{"重复 from", []string{"demo", "--from", "a", "--from", "b"}, initOptions{}, false},
		{"force 无 from", []string{"demo", "--force"}, initOptions{}, false},
		{"force 内联", []string{"demo", "--from", "p", "--force=true"}, initOptions{}, false},
		{"未知 flag", []string{"demo", "--x"}, initOptions{}, false},
		{"多余位置参数", []string{"demo", "other", "--from", "p"}, initOptions{}, false},
		{"双横线结束", []string{"demo", "--", "--from", "p"}, initOptions{}, false},
		{"双横线后单模式名", []string{"--", "demo"}, initOptions{Name: "demo"}, true},
		{"双横线后多余参数", []string{"--", "demo", "x"}, initOptions{}, false},
		{"from 后双横线", []string{"--from", "p", "--", "demo"}, initOptions{}, false},
		{"无参数", nil, initOptions{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseInit(tt.args)
			if ok != tt.ok || !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("parseInit(%q) = %#v, %v, 期望 %#v, %v", tt.args, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestInitFrom(t *testing.T) {
	t.Run("整份提示词与技能导入", func(t *testing.T) {
		e := newEnv(t)
		project := repoTree(t, map[string]string{
			"AGENTS.md":                            "项目提示\n第二行\n",
			".agents/skills/one/SKILL.md":          "---\nname: alpha\ndescription: A\n---\nbody\n",
			".agents/skills/one/notes.txt":         "note\n",
			".agents/skills/one/metadata.json":     "{}",
			".agents/skills/one/__pycache__/x":     "x",
			".agents/skills/one/.git/config":       "git",
			".agents/skills/two/SKILL.md":          "plain\n",
			".agents/skills/nested/group/SKILL.md": "---\nname: nested\n---\n",
			".agents/skills/noskill/readme.txt":    "x",
			".pi/skills/piskill/SKILL.md":          "skip",
			"skills/root/SKILL.md":                 "skip",
		})
		before := snapshot(t, project)

		stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
		if code != 0 || stderr != "" || stdout != "已生成模式 demo\n" {
			t.Fatalf("init --from = %q, %q, %d", stdout, stderr, code)
		}
		modeDir := e.path("modes", "demo")
		if got := readText(t, filepath.Join(modeDir, "MODE.md")); got != "项目提示\n第二行\n" {
			t.Fatalf("MODE.md = %q", got)
		}
		entries, err := os.ReadDir(filepath.Join(modeDir, "skills"))
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
		if want := []string{"alpha", "nested", "two"}; !reflect.DeepEqual(names, want) {
			t.Fatalf("技能 = %v, 期望 %v", names, want)
		}
		alphaDir := filepath.Join(modeDir, "skills", "alpha")
		for _, rel := range []string{"SKILL.md", "notes.txt"} {
			if _, err := os.Stat(filepath.Join(alphaDir, rel)); err != nil {
				t.Fatalf("缺少复制文件 %s: %v", rel, err)
			}
		}
		for _, rel := range []string{"metadata.json", ".git", "__pycache__"} {
			if _, err := os.Lstat(filepath.Join(alphaDir, rel)); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("不应复制 %s: %v", rel, err)
			}
		}
		if _, err := os.Stat(filepath.Join(modeDir, "mcp.json")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("无 MCP 不应写 mcp.json: %v", err)
		}
		if after := snapshot(t, project); !reflect.DeepEqual(before, after) {
			t.Fatalf("源项目被修改：%v → %v", before, after)
		}
		modeEntries, err := os.ReadDir(e.path("modes"))
		if err != nil || len(modeEntries) != 1 || modeEntries[0].Name() != "demo" {
			t.Fatalf("模式库残留 = %v, %v", modeEntries, err)
		}
		stdout, stderr, code = e.run(t, t.TempDir(), "info", "demo")
		wantInfo := "模式：demo\n提示词：" + filepath.Join(modeDir, "MODE.md") + "\n技能：alpha, nested, two\nMCP：无\n"
		if code != 0 || stderr != "" || stdout != wantInfo {
			t.Fatalf("info = %q, %q, %d, 期望 %q", stdout, stderr, code, wantInfo)
		}
	})

	t.Run("标记块提示词与参数顺序", func(t *testing.T) {
		e := newEnv(t)
		project := repoTree(t, map[string]string{
			"AGENTS.md": "前言\n<!-- amode:begin mode=old -->\n块内提示\n<!-- amode:end -->\n后记\n",
		})
		stdout, stderr, code := e.run(t, t.TempDir(), "init", "--from="+project, "demo")
		if code != 0 || stderr != "" || stdout != "已生成模式 demo\n" {
			t.Fatalf("init --from = %q, %q, %d", stdout, stderr, code)
		}
		modeDir := e.path("modes", "demo")
		if got := readText(t, filepath.Join(modeDir, "MODE.md")); got != "块内提示\n" {
			t.Fatalf("MODE.md = %q", got)
		}
		entries, err := os.ReadDir(filepath.Join(modeDir, "skills"))
		if err != nil || len(entries) != 0 {
			t.Fatalf("skills/ = %v, %v, 期望空目录", entries, err)
		}
		if _, err := os.Stat(filepath.Join(modeDir, "mcp.json")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("无 MCP 不应写 mcp.json: %v", err)
		}
	})

	t.Run("缺提示词或技能仍生成完整结构", func(t *testing.T) {
		t.Run("仅提示词", func(t *testing.T) {
			e := newEnv(t)
			project := repoTree(t, map[string]string{"AGENTS.md": "提示\n"})
			if stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project); code != 0 || stderr != "" || stdout != "已生成模式 demo\n" {
				t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
			}
			modeDir := e.path("modes", "demo")
			if got := readText(t, filepath.Join(modeDir, "MODE.md")); got != "提示\n" {
				t.Fatalf("MODE.md = %q", got)
			}
			entries, err := os.ReadDir(filepath.Join(modeDir, "skills"))
			if err != nil || len(entries) != 0 {
				t.Fatalf("skills/ = %v, %v, 期望空目录", entries, err)
			}
		})

		t.Run("仅技能", func(t *testing.T) {
			e := newEnv(t)
			project := repoTree(t, map[string]string{".agents/skills/one/SKILL.md": "x"})
			if stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project); code != 0 || stderr != "" || stdout != "已生成模式 demo\n" {
				t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
			}
			modeDir := e.path("modes", "demo")
			info, err := os.Stat(filepath.Join(modeDir, "MODE.md"))
			if err != nil || info.Size() != 0 {
				t.Fatalf("MODE.md = %v, %v, 期望空文件", info, err)
			}
			if _, err := os.Stat(filepath.Join(modeDir, "skills", "one", "SKILL.md")); err != nil {
				t.Fatalf("技能未导入: %v", err)
			}
		})

		t.Run("空 AGENTS 配技能", func(t *testing.T) {
			e := newEnv(t)
			project := repoTree(t, map[string]string{
				"AGENTS.md":                   "",
				".agents/skills/one/SKILL.md": "x",
			})
			if stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project); code != 0 || stderr != "" || stdout != "已生成模式 demo\n" {
				t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
			}
			info, err := os.Stat(filepath.Join(e.path("modes", "demo", "MODE.md")))
			if err != nil || info.Size() != 0 {
				t.Fatalf("MODE.md = %v, %v, 期望空文件", info, err)
			}
		})
	})

	t.Run("空项目与忽略路径", func(t *testing.T) {
		t.Run("空项目", func(t *testing.T) {
			e := newEnv(t)
			project := t.TempDir()
			stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "没有可导入内容") {
				t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
			}
			if _, err := os.Stat(e.path("modes", "demo")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("不应创建模式目录: %v", err)
			}
			if _, err := os.Stat(e.path("modes")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("不应创建模式库: %v", err)
			}
		})

		t.Run("空白 AGENTS 不算提示词", func(t *testing.T) {
			e := newEnv(t)
			project := repoTree(t, map[string]string{"AGENTS.md": "  \n\t\n"})
			stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "没有可导入内容") {
				t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
			}
		})

		t.Run("APPEND_SYSTEM 不算提示词", func(t *testing.T) {
			e := newEnv(t)
			project := repoTree(t, map[string]string{".pi/APPEND_SYSTEM.md": "提示\n"})
			stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "没有可导入内容") {
				t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
			}
		})

		t.Run("忽略 Claude 全局与其他目录", func(t *testing.T) {
			e := newEnv(t)
			project := repoTree(t, map[string]string{
				".claude/settings.json":           "{bad",
				".claude-plugin/marketplace.json": "{bad",
				"CLAUDE.md":                       "claude\n",
				".mcp.json":                       "{bad",
				".pi/skills/piskill/SKILL.md":     "skip",
				"skills/root/SKILL.md":            "skip",
				".agents/skills/noskill/readme":   "x",
			})
			writeContent(t, filepath.Join(e.home, ".pi", "agent", "mcp.json"), "{bad")
			writeContent(t, filepath.Join(e.home, ".codex", "config.toml"), "mcp_servers = {")
			before := snapshot(t, project)

			stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "没有可导入内容") {
				t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
			}
			if _, err := os.Stat(e.path("modes", "demo")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("不应创建模式目录: %v", err)
			}
			if after := snapshot(t, project); !reflect.DeepEqual(before, after) {
				t.Fatalf("源项目被修改：%v → %v", before, after)
			}
		})

		t.Run("标记块异常", func(t *testing.T) {
			e := newEnv(t)
			project := repoTree(t, map[string]string{
				"AGENTS.md": "<!-- amode:begin mode=demo -->\n提示\n",
			})
			stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "缺少结束行") {
				t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
			}
		})

		t.Run("项目路径非法", func(t *testing.T) {
			e := newEnv(t)
			missing := filepath.Join(t.TempDir(), "missing")
			stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", missing)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "不存在") || !strings.Contains(stderr, "项目路径") {
				t.Fatalf("init 缺失路径 = %q, %q, %d", stdout, stderr, code)
			}
			file := filepath.Join(t.TempDir(), "file")
			writeContent(t, file, "x")
			stdout, stderr, code = e.run(t, t.TempDir(), "init", "demo", "--from", file)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "不是目录") {
				t.Fatalf("init 非目录 = %q, %q, %d", stdout, stderr, code)
			}
		})
	})

	t.Run("导入并合并 MCP", func(t *testing.T) {
		e := newEnv(t)
		project := repoTree(t, map[string]string{
			"AGENTS.md": "提示\n",
			".pi/mcp.json": `{
  "$schema": "schema.json",
  "autoEnableCodemode": true,
  "mcpServers": {
    "override": {"enabled": false},
    "fs": {"command": "npx", "args": ["-y", "srv"], "env": {"A": "1"}, "enabled": true, "timeout": 5},
    "web": {"url": "https://x", "headers": {"X": "1"}, "type": "http"}
  }
}`,
			".codex/config.toml": `[other]
x = 1

[mcp_servers.fs]
command = "npx"
args = ["-y", "srv"]
env = { A = "1" }
enabled = true
tool_timeout_sec = 9

[mcp_servers.other]
command = "codex-only"
`,
		})
		before := snapshot(t, project)

		stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
		wantOut := "跳过仅覆盖的 Pi MCP 条目 override\n已生成模式 demo\n"
		if code != 0 || stderr != "" || stdout != wantOut {
			t.Fatalf("init = %q, %q, %d, 期望 %q", stdout, stderr, code, wantOut)
		}
		modeDir := e.path("modes", "demo")
		mcpText := readText(t, filepath.Join(modeDir, "mcp.json"))
		if !strings.HasPrefix(mcpText, "{\n  ") || !strings.HasSuffix(mcpText, "\n") {
			t.Fatalf("mcp.json 格式 = %q, 期望 2 空格缩进与尾换行", mcpText)
		}
		var doc struct {
			MCPServers map[string]map[string]any `json:"mcpServers"`
		}
		if err := json.Unmarshal([]byte(mcpText), &doc); err != nil {
			t.Fatal(err)
		}
		if len(doc.MCPServers) != 3 {
			t.Fatalf("servers = %#v", doc.MCPServers)
		}
		fsEntry := doc.MCPServers["fs"]
		if fsEntry["command"] != "npx" || fsEntry["enabled"] != true {
			t.Fatalf("fs = %#v", fsEntry)
		}
		if pi, ok := fsEntry["pi"].(map[string]any); !ok || pi["timeout"] != float64(5) {
			t.Fatalf("fs.pi = %#v", fsEntry["pi"])
		}
		if codex, ok := fsEntry["codex"].(map[string]any); !ok || codex["tool_timeout_sec"] != float64(9) {
			t.Fatalf("fs.codex = %#v", fsEntry["codex"])
		}
		webEntry := doc.MCPServers["web"]
		if webEntry["url"] != "https://x" {
			t.Fatalf("web = %#v", webEntry)
		}
		if pi, ok := webEntry["pi"].(map[string]any); !ok || pi["type"] != "http" {
			t.Fatalf("web.pi = %#v", webEntry["pi"])
		}
		if other := doc.MCPServers["other"]; other["command"] != "codex-only" {
			t.Fatalf("other = %#v", other)
		}
		if _, ok := doc.MCPServers["override"]; ok {
			t.Fatalf("override 应跳过: %#v", doc.MCPServers)
		}
		if after := snapshot(t, project); !reflect.DeepEqual(before, after) {
			t.Fatalf("源项目被修改：%v → %v", before, after)
		}
		modeEntries, err := os.ReadDir(modeDir)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, entry := range modeEntries {
			names = append(names, entry.Name())
		}
		if want := []string{"MODE.md", "mcp.json", "skills"}; !reflect.DeepEqual(names, want) {
			t.Fatalf("模式顶层 = %v, 期望 %v", names, want)
		}
		stdout, stderr, code = e.run(t, t.TempDir(), "info", "demo")
		wantInfo := "模式：demo\n提示词：" + filepath.Join(modeDir, "MODE.md") + "\n技能：无\nMCP：fs, other, web\n"
		if code != 0 || stderr != "" || stdout != wantInfo {
			t.Fatalf("info = %q, %q, %d, 期望 %q", stdout, stderr, code, wantInfo)
		}
	})

	t.Run("MCP 冲突与非法配置不创建模式", func(t *testing.T) {
		tests := []struct {
			name  string
			pi    string
			codex string
			want  string
		}{
			{
				name:  "字段值不同",
				pi:    `{"mcpServers":{"fs":{"command":"a"}}}`,
				codex: "[mcp_servers.fs]\ncommand = \"b\"\n",
				want:  "值不同",
			},
			{
				name:  "传输方式不同",
				pi:    `{"mcpServers":{"fs":{"command":"a"}}}`,
				codex: "[mcp_servers.fs]\nurl = \"https://x\"\n",
				want:  "传输方式不一致",
			},
			{
				name:  "env 与 env_vars 同键",
				codex: "[mcp_servers.fs]\ncommand = \"x\"\nenv = { TOKEN = \"a\" }\nenv_vars = [\"TOKEN\"]\n",
				want:  "env 与 env_vars",
			},
			{
				name:  "归一重名",
				pi:    `{"mcpServers":{"foo-bar":{"command":"a"}}}`,
				codex: "[mcp_servers.foo_bar]\ncommand = \"a\"\n",
				want:  "归一后重名",
			},
			{
				name:  "Codex 被拒写法",
				codex: "[mcp_servers]\nfs = { command = \"x\" }\n",
				want:  "内联或点号",
			},
			{
				name:  "Codex 非法 TOML",
				codex: "mcp_servers = {",
				want:  "不是合法 TOML",
			},
			{
				name: "Pi 非法 JSON",
				pi:   `{`,
				want: ".pi/mcp.json",
			},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				e := newEnv(t)
				files := map[string]string{"AGENTS.md": "提示\n"}
				if tt.pi != "" {
					files[".pi/mcp.json"] = tt.pi
				}
				if tt.codex != "" {
					files[".codex/config.toml"] = tt.codex
				}
				project := repoTree(t, files)
				stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
				if code != 1 || stdout != "" || !strings.Contains(stderr, tt.want) {
					t.Fatalf("init = %q, %q, %d, 期望含 %q", stdout, stderr, code, tt.want)
				}
				if _, err := os.Stat(e.path("modes", "demo")); !errors.Is(err, fs.ErrNotExist) {
					t.Fatalf("不应创建模式目录: %v", err)
				}
			})
		}
	})

	t.Run("模式已存在与 --force", func(t *testing.T) {
		project := repoTree(t, map[string]string{
			"AGENTS.md":                        "新提示\n",
			".agents/skills/newskill/SKILL.md": "new\n",
		})

		t.Run("默认已存在", func(t *testing.T) {
			e := newEnv(t)
			modeDir := e.writeMode(t, "demo", "MODE.md", "skills/oldskill/SKILL.md")
			writeContent(t, filepath.Join(modeDir, "MODE.md"), "旧提示\n")
			before := snapshot(t, modeDir)

			stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
			if code != 1 || stdout != "" || !strings.Contains(stderr, "模式 demo 已存在") {
				t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
			}
			if after := snapshot(t, modeDir); !reflect.DeepEqual(before, after) {
				t.Fatalf("已存在模式被修改：%v → %v", before, after)
			}
		})

		t.Run("force 替换旧目录", func(t *testing.T) {
			e := newEnv(t)
			modeDir := e.writeMode(t, "demo", "MODE.md", "skills/oldskill/SKILL.md", "mcp.json")
			writeContent(t, filepath.Join(modeDir, "MODE.md"), "旧提示\n")
			writeContent(t, filepath.Join(modeDir, "mcp.json"), `{"mcpServers":{"old":{"command":"x"}}}`)

			stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project, "--force")
			if code != 0 || stderr != "" || stdout != "已生成模式 demo\n" {
				t.Fatalf("init --force = %q, %q, %d", stdout, stderr, code)
			}
			if got := readText(t, filepath.Join(modeDir, "MODE.md")); got != "新提示\n" {
				t.Fatalf("MODE.md = %q", got)
			}
			skills, err := os.ReadDir(filepath.Join(modeDir, "skills"))
			if err != nil || len(skills) != 1 || skills[0].Name() != "newskill" {
				t.Fatalf("skills/ = %v, %v", skills, err)
			}
			if _, err := os.Stat(filepath.Join(modeDir, "mcp.json")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("旧 mcp.json 应删除: %v", err)
			}
			entries, err := os.ReadDir(e.path("modes"))
			if err != nil || len(entries) != 1 || entries[0].Name() != "demo" {
				t.Fatalf("模式库残留 = %v, %v", entries, err)
			}
		})

		t.Run("force 生成失败保留旧模式", func(t *testing.T) {
			e := newEnv(t)
			modeDir := e.writeMode(t, "demo", "MODE.md", "skills/old/SKILL.md")
			writeContent(t, filepath.Join(modeDir, "MODE.md"), "旧提示\n")
			before := snapshot(t, modeDir)
			bad := repoTree(t, map[string]string{
				"AGENTS.md":          "新提示\n",
				".codex/config.toml": "[mcp_servers]\nfs = { command = \"x\" }\n",
			})
			stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", bad, "--force")
			if code != 1 || stdout != "" || !strings.Contains(stderr, "内联或点号") {
				t.Fatalf("init --force 失败 = %q, %q, %d", stdout, stderr, code)
			}
			if after := snapshot(t, modeDir); !reflect.DeepEqual(before, after) {
				t.Fatalf("旧模式被修改：%v → %v", before, after)
			}
			entries, err := os.ReadDir(e.path("modes"))
			if err != nil || len(entries) != 1 || entries[0].Name() != "demo" {
				t.Fatalf("模式库残留 = %v, %v", entries, err)
			}
		})

		t.Run("force 技能复制失败清理临时目录", func(t *testing.T) {
			e := newEnv(t)
			modeDir := e.writeMode(t, "demo", "MODE.md", "skills/old/SKILL.md")
			writeContent(t, filepath.Join(modeDir, "MODE.md"), "旧提示\n")
			before := snapshot(t, modeDir)
			bad := repoTree(t, map[string]string{
				"AGENTS.md":                    "新提示\n",
				".agents/skills/news/SKILL.md": "x",
			})
			if err := os.Symlink("missing", filepath.Join(bad, ".agents", "skills", "news", "broken")); err != nil {
				t.Fatal(err)
			}
			stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", bad, "--force")
			if code != 1 || stdout != "" || !strings.Contains(stderr, "复制技能 news 失败") {
				t.Fatalf("init --force 复制失败 = %q, %q, %d", stdout, stderr, code)
			}
			if after := snapshot(t, modeDir); !reflect.DeepEqual(before, after) {
				t.Fatalf("旧模式被修改：%v → %v", before, after)
			}
			entries, err := os.ReadDir(e.path("modes"))
			if err != nil || len(entries) != 1 || entries[0].Name() != "demo" {
				t.Fatalf("模式库残留 = %v, %v", entries, err)
			}
		})

		t.Run("未完成操作目录", func(t *testing.T) {
			for _, marker := range []string{".amode-backup", ".amode-removing"} {
				t.Run(marker, func(t *testing.T) {
					e := newEnv(t)
					modeDir := e.writeMode(t, "demo", "MODE.md", "skills/old/SKILL.md")
					writeContent(t, filepath.Join(modeDir, marker, "file"), "x")
					before := snapshot(t, modeDir)
					stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project, "--force")
					if code != 1 || stdout != "" || !strings.Contains(stderr, "未完成的模式操作目录") || !strings.Contains(stderr, marker) {
						t.Fatalf("init --force = %q, %q, %d", stdout, stderr, code)
					}
					if after := snapshot(t, modeDir); !reflect.DeepEqual(before, after) {
						t.Fatalf("旧模式被修改：%v → %v", before, after)
					}
				})
			}
			t.Run("同级删除临时目录", func(t *testing.T) {
				e := newEnv(t)
				modeDir := e.writeMode(t, "demo", "MODE.md")
				writeContent(t, filepath.Join(modeDir, "MODE.md"), "旧提示\n")
				writeContent(t, filepath.Join(e.path("modes", ".amode-del-demo"), "file"), "x")
				before := snapshot(t, modeDir)
				stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project, "--force")
				if code != 1 || stdout != "" || !strings.Contains(stderr, "未完成的模式操作目录") || !strings.Contains(stderr, ".amode-del-demo") {
					t.Fatalf("init --force = %q, %q, %d", stdout, stderr, code)
				}
				if after := snapshot(t, modeDir); !reflect.DeepEqual(before, after) {
					t.Fatalf("旧模式被修改：%v → %v", before, after)
				}
			})
		})
	})
}

func TestInitFromReviewFixes(t *testing.T) {
	t.Run("skills 不是目录", func(t *testing.T) {
		e := newEnv(t)
		project := repoTree(t, map[string]string{
			"AGENTS.md":      "提示\n",
			".agents/skills": "file\n",
		})
		stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
		if code != 1 || stdout != "" || !strings.Contains(stderr, "不是目录") {
			t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("技能落地名重复", func(t *testing.T) {
		e := newEnv(t)
		project := repoTree(t, map[string]string{
			".agents/skills/a/SKILL.md": "---\nname: dup\n---\n",
			".agents/skills/b/SKILL.md": "---\nname: dup\n---\n",
		})
		stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
		if code != 1 || stdout != "" || !strings.Contains(stderr, "重复") {
			t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
		}
		if _, err := os.Stat(e.path("modes", "demo")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("不应创建模式目录: %v", err)
		}
	})

	t.Run("force 目标不存在", func(t *testing.T) {
		e := newEnv(t)
		project := repoTree(t, map[string]string{"AGENTS.md": "提示\n"})
		stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project, "--force")
		if code != 0 || stderr != "" || stdout != "已生成模式 demo\n" {
			t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("force 替换只读旧模式", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md", "skills/old/locked/file")
		writeContent(t, filepath.Join(modeDir, "MODE.md"), "旧提示\n")
		locked := filepath.Join(modeDir, "skills", "old", "locked")
		if err := os.Chmod(locked, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(locked, 0o700)
		project := repoTree(t, map[string]string{"AGENTS.md": "新提示\n"})

		stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project, "--force")
		if code != 0 || stderr != "" || stdout != "已生成模式 demo\n" {
			t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
		}
		if got := readText(t, filepath.Join(modeDir, "MODE.md")); got != "新提示\n" {
			t.Fatalf("MODE.md = %q", got)
		}
		entries, err := os.ReadDir(e.path("modes"))
		if err != nil || len(entries) != 1 || entries[0].Name() != "demo" {
			t.Fatalf("模式库残留 = %v, %v", entries, err)
		}
	})

	t.Run("导入不可 apply 的 MCP 引用", func(t *testing.T) {
		e := newEnv(t)
		project := repoTree(t, map[string]string{
			"AGENTS.md":    "提示\n",
			".pi/mcp.json": `{"mcpServers":{"fs":{"command":"x","env":{"TOKEN":"${SECRET}"}}}}`,
		})
		stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
		if code != 1 || stdout != "" || !strings.Contains(stderr, "env 键名") {
			t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
		}
		if _, err := os.Stat(e.path("modes", "demo")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("不应创建模式目录: %v", err)
		}
	})

	t.Run("非法模式名先于项目读取", func(t *testing.T) {
		e := newEnv(t)
		project := repoTree(t, map[string]string{
			"AGENTS.md":    "提示\n",
			".pi/mcp.json": "{",
		})
		stdout, stderr, code := e.run(t, t.TempDir(), "init", "a/b", "--from", project)
		if code != 1 || stdout != "" || !strings.Contains(stderr, "模式名") || strings.Contains(stderr, ".pi/mcp.json") {
			t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("from 取值形如 flag", func(t *testing.T) {
		e := newEnv(t)
		stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", "--force")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "项目路径 --force 不存在") {
			t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("Pi 仅覆盖与 Codex 同名", func(t *testing.T) {
		e := newEnv(t)
		project := repoTree(t, map[string]string{
			"AGENTS.md":          "提示\n",
			".pi/mcp.json":       `{"mcpServers":{"override":{"enabled":false}}}`,
			".codex/config.toml": "[mcp_servers.override]\ncommand = \"codex-only\"\n",
		})
		stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
		wantOut := "跳过仅覆盖的 Pi MCP 条目 override\n已生成模式 demo\n"
		if code != 0 || stderr != "" || stdout != wantOut {
			t.Fatalf("init = %q, %q, %d, 期望 %q", stdout, stderr, code, wantOut)
		}
		mcpText := readText(t, filepath.Join(e.path("modes", "demo"), "mcp.json"))
		var doc struct {
			MCPServers map[string]map[string]any `json:"mcpServers"`
		}
		if err := json.Unmarshal([]byte(mcpText), &doc); err != nil {
			t.Fatal(err)
		}
		if doc.MCPServers["override"]["command"] != "codex-only" {
			t.Fatalf("mcpServers = %#v", doc.MCPServers)
		}
	})

	t.Run("跨后端变量引用合并", func(t *testing.T) {
		e := newEnv(t)
		project := repoTree(t, map[string]string{
			"AGENTS.md":          "提示\n",
			".pi/mcp.json":       `{"mcpServers":{"fs":{"command":"x","env":{"TOKEN":"${TOKEN}"},"headers":{"Authorization":"${AUTH}"}}}}`,
			".codex/config.toml": "[mcp_servers.fs]\ncommand = \"x\"\nenv_vars = [\"TOKEN\"]\nenv_http_headers = { Authorization = \"AUTH\" }\n",
		})
		stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo", "--from", project)
		if code != 0 || stderr != "" || stdout != "已生成模式 demo\n" {
			t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
		}
		mcpText := readText(t, filepath.Join(e.path("modes", "demo"), "mcp.json"))
		for _, want := range []string{`"TOKEN": "${TOKEN}"`, `"Authorization": "${AUTH}"`} {
			if !strings.Contains(mcpText, want) {
				t.Fatalf("mcp.json = %q, 期望含 %q", mcpText, want)
			}
		}
	})

	t.Run("双横线后模式名", func(t *testing.T) {
		e := newEnv(t)
		stdout, stderr, code := e.run(t, t.TempDir(), "init", "--", "demo")
		if code != 0 || stderr != "" || stdout != "已创建模式 demo\n" {
			t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
		}
	})
}
