package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"amode/internal/projwrite"
)

// state 返回项目写入状态目录；绑定键已解析符号链接。
func (e *env) state(t *testing.T, dir string) string {
	t.Helper()
	return projwrite.StateDir(e.path(), realPath(t, dir))
}

// manifest 读回项目写入清单。
func manifest(t *testing.T, e *env, dir string) *projwrite.Manifest {
	t.Helper()
	m, err := projwrite.Load(e.path(), realPath(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	if m == nil {
		t.Fatalf("%s 下没有写入清单", dir)
	}
	return m
}

// fakeTrackGit 前置 git 替身：rev-parse 恒成功，ls-files 只在路径被跟踪时成功。
func fakeTrackGit(t *testing.T, tracked ...string) {
	t.Helper()
	script := "#!/bin/sh\ncase \"$1\" in\nrev-parse) exit 0;;\nls-files)\nfor t in " +
		strings.Join(tracked, " ") + "; do [ \"$t\" = \"$4\" ] && exit 0; done\nexit 1;;\nesac\nexit 1\n"
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// fakeNoGit 把 PATH 指向空目录，模拟没有 git。
func fakeNoGit(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
}

func TestParseOption(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		pos   string
		force bool
		ok    bool
	}{
		{"无参数", nil, "", false, true},
		{"位置参数", []string{"demo"}, "demo", false, true},
		{"force 在前", []string{"--force", "demo"}, "demo", true, true},
		{"force 在后", []string{"demo", "--force"}, "demo", true, true},
		{"两个位置参数", []string{"a", "b"}, "", false, false},
		{"未知 flag", []string{"demo", "--yes"}, "", false, false},
		{"单横线 force", []string{"-force"}, "", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pos, force, ok := parseOption(tt.args)
			if ok != tt.ok || pos != tt.pos || force != tt.force {
				t.Fatalf("parseOption(%q) = %q, %v, %v, 期望 %q, %v, %v", tt.args, pos, force, ok, tt.pos, tt.force, tt.ok)
			}
		})
	}
}

func TestApply(t *testing.T) {
	t.Run("首次写入", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md", "skills/demo-skill/SKILL.md")
		writeContent(t, filepath.Join(modeDir, "MODE.md"), "演示提示词\n")
		writeContent(t, filepath.Join(modeDir, "skills", "demo-skill", "SKILL.md"), "---\nname: demo-skill\n---\n")
		work := t.TempDir()
		writeContent(t, filepath.Join(work, "AGENTS.md"), "项目说明\n")

		stdout, stderr, code := e.run(t, work, "apply", "demo")
		want := "已写入技能 demo-skill\n已写入提示词块 AGENTS.md\n已绑定 demo\n"
		if code != 0 || stdout != want || stderr != "" {
			t.Fatalf("apply = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		wantAgents := "项目说明\n<!-- amode:begin mode=demo -->\n演示提示词\n<!-- amode:end -->\n"
		if got := readText(t, filepath.Join(work, "AGENTS.md")); got != wantAgents {
			t.Fatalf("AGENTS.md = %q, 期望 %q", got, wantAgents)
		}
		wantSkill := "---\nname: demo-skill\n---\n"
		if got := readText(t, filepath.Join(work, ".agents", "skills", "demo-skill", "SKILL.md")); got != wantSkill {
			t.Fatalf("技能内容 = %q, 期望 %q", got, wantSkill)
		}
		m := manifest(t, e, work)
		if m.Mode != "demo" || m.PromptHash == "" {
			t.Fatalf("清单 = %#v, 期望记录模式与提示词摘要", m)
		}
		if len(m.Skills) != 1 || m.Skills[0].Name != "demo-skill" || m.Skills[0].Origin != projwrite.OriginWritten || m.Skills[0].Hash == "" {
			t.Fatalf("清单技能 = %#v", m.Skills)
		}
		if want := []string{".agents", ".agents/skills"}; !reflect.DeepEqual(m.Created, want) {
			t.Fatalf("created = %q, 期望 %q", m.Created, want)
		}
		entries, err := os.ReadDir(work)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".amode") {
				t.Fatalf("项目内出现 %s", entry.Name())
			}
		}
		if got, want := e.bindings(t), map[string]string{realPath(t, work): "demo"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("bindings = %#v, 期望 %#v", got, want)
		}
	})

	t.Run("重复 apply 无文件修改", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md", "skills/demo-skill/SKILL.md")
		work := t.TempDir()
		if _, _, code := e.run(t, work, "apply", "demo"); code != 0 {
			t.Fatalf("apply 退出码 = %d", code)
		}
		before := snapshot(t, work)

		stdout, stderr, code := e.run(t, work, "apply", "demo")
		if code != 0 || stdout != "已绑定 demo\n" || stderr != "" {
			t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("工作目录被修改：%v → %v", before, after)
		}
	})

	t.Run("切换模式", func(t *testing.T) {
		e := newEnv(t)
		aDir := e.writeMode(t, "a", "MODE.md", "skills/alpha/SKILL.md")
		writeContent(t, filepath.Join(aDir, "MODE.md"), "A 模式\n")
		demoDir := e.writeMode(t, "demo", "MODE.md", "skills/beta/SKILL.md")
		writeContent(t, filepath.Join(demoDir, "MODE.md"), "D 模式\n")
		work := t.TempDir()
		e.run(t, work, "apply", "a")

		stdout, stderr, code := e.run(t, work, "apply", "demo")
		want := "已删除技能 alpha\n已写入技能 beta\n已替换提示词块 AGENTS.md\n已从 a 切换到 demo\n"
		if code != 0 || stdout != want || stderr != "" {
			t.Fatalf("apply = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if _, err := os.Stat(filepath.Join(work, ".agents", "skills", "alpha")); !os.IsNotExist(err) {
			t.Fatalf("旧技能仍存在：%v", err)
		}
		if got := readText(t, filepath.Join(work, "AGENTS.md")); got != "<!-- amode:begin mode=demo -->\nD 模式\n<!-- amode:end -->\n" {
			t.Fatalf("AGENTS.md = %q", got)
		}
		if m := manifest(t, e, work); m.Mode != "demo" || len(m.Skills) != 1 || m.Skills[0].Name != "beta" {
			t.Fatalf("清单 = %#v", m)
		}
	})

	t.Run("模式库更新后刷新", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md", "skills/one/SKILL.md")
		writeContent(t, filepath.Join(modeDir, "MODE.md"), "第一版\n")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")

		writeContent(t, filepath.Join(modeDir, "MODE.md"), "第二版\n")
		writeContent(t, filepath.Join(modeDir, "skills", "two", "SKILL.md"), "x")
		stdout, stderr, code := e.run(t, work, "apply", "demo")
		want := "已写入技能 two\n已替换提示词块 AGENTS.md\n已绑定 demo\n"
		if code != 0 || stdout != want || stderr != "" {
			t.Fatalf("apply = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if err := os.RemoveAll(filepath.Join(modeDir, "skills", "one")); err != nil {
			t.Fatal(err)
		}
		stdout, _, code = e.run(t, work, "apply", "demo")
		if code != 0 || stdout != "已删除技能 one\n已绑定 demo\n" {
			t.Fatalf("apply = %q, %d", stdout, code)
		}
		if _, err := os.Stat(filepath.Join(work, ".agents", "skills", "one")); !os.IsNotExist(err) {
			t.Fatalf("技能未删除：%v", err)
		}
	})

	t.Run("技能冲突中止", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md", "skills/two/SKILL.md")
		work := t.TempDir()
		writeContent(t, filepath.Join(work, ".agents", "skills", "one", "SKILL.md"), "项目自有\n")
		writeContent(t, filepath.Join(work, ".agents", "skills", "two", "SKILL.md"), "项目自有二\n")
		before := snapshot(t, work)

		stdout, stderr, code := e.run(t, work, "apply", "demo")
		if code != 1 || stdout != "" {
			t.Fatalf("apply = %q, %d, 期望空输出与退出码 1", stdout, code)
		}
		for _, want := range []string{"one、two", "--force"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("工作目录被修改：%v → %v", before, after)
		}
		if got := e.bindings(t); len(got) != 0 {
			t.Fatalf("bindings = %#v, 期望为空", got)
		}
	})

	t.Run("内容一致登记外部条目", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md", "skills/shared/SKILL.md")
		work := t.TempDir()
		writeContent(t, filepath.Join(work, ".agents", "skills", "shared", "SKILL.md"), "x")
		skillDir := filepath.Join(work, ".agents", "skills", "shared")
		before := snapshot(t, skillDir)

		stdout, stderr, code := e.run(t, work, "apply", "demo")
		if code != 0 || stdout != "已写入提示词块 AGENTS.md\n已绑定 demo\n" || stderr != "" {
			t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
		}
		m := manifest(t, e, work)
		if len(m.Skills) != 1 || m.Skills[0].Origin != projwrite.OriginExternal {
			t.Fatalf("清单技能 = %#v, 期望 external", m.Skills)
		}
		if want := []string{"AGENTS.md"}; !reflect.DeepEqual(m.Created, want) {
			t.Fatalf("created = %q, 期望 %q", m.Created, want)
		}
		if after := snapshot(t, skillDir); !reflect.DeepEqual(before, after) {
			t.Fatalf("项目自有技能被修改：%v → %v", before, after)
		}
	})

	t.Run("强制覆盖与备份", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/shared/SKILL.md")
		otherDir := e.writeMode(t, "other", "skills/shared/SKILL.md")
		writeContent(t, filepath.Join(otherDir, "skills", "shared", "SKILL.md"), "y")
		e.writeMode(t, "plain")
		work := t.TempDir()
		backup := filepath.Join(e.state(t, work), projwrite.BackupsName, "shared", "SKILL.md")
		skill := filepath.Join(work, ".agents", "skills", "shared", "SKILL.md")
		writeContent(t, skill, "项目自有\n")

		stdout, stderr, code := e.run(t, work, "apply", "demo", "--force")
		want := "已覆盖技能 shared（原内容备份到 " + filepath.Dir(backup) + "）\n已绑定 demo\n"
		if code != 0 || stdout != want || stderr != "" {
			t.Fatalf("apply = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if got := readText(t, backup); got != "项目自有\n" {
			t.Fatalf("备份内容 = %q", got)
		}
		m := manifest(t, e, work)
		if len(m.Skills) != 1 || m.Skills[0].Origin != projwrite.OriginForced {
			t.Fatalf("清单技能 = %#v", m.Skills)
		}

		if stdout, _, code := e.run(t, work, "apply", "other"); code != 0 || !strings.Contains(stdout, "已从 demo 切换到 other") {
			t.Fatalf("apply other = %q, %d", stdout, code)
		}
		if got := readText(t, backup); got != "项目自有\n" {
			t.Fatalf("切换模式重复备份：备份内容 = %q", got)
		}
		if got := readText(t, skill); got != "y" {
			t.Fatalf("技能内容 = %q, 期望模式内容", got)
		}

		stdout, stderr, code = e.run(t, work, "apply", "plain")
		want = "已还原技能 shared\n已从 other 切换到 plain\n"
		if code != 0 || stdout != want || stderr != "" {
			t.Fatalf("apply plain = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if got := readText(t, skill); got != "项目自有\n" {
			t.Fatalf("还原后内容 = %q", got)
		}
		if _, err := os.Stat(filepath.Dir(backup)); !os.IsNotExist(err) {
			t.Fatalf("备份未清除：%v", err)
		}
		if len(manifest(t, e, work).Skills) != 0 {
			t.Fatalf("清单仍记录 shared")
		}
	})

	t.Run("手改内容默认保留", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "a", "skills/one/SKILL.md")
		e.writeMode(t, "b")
		work := t.TempDir()
		e.run(t, work, "apply", "a")
		writeContent(t, filepath.Join(work, ".agents", "skills", "one", "SKILL.md"), "手改\n")

		stdout, stderr, code := e.run(t, work, "apply", "b")
		if code != 1 || stdout != "已从 a 切换到 b\n" {
			t.Fatalf("apply = %q, %d, 期望退出码 1 与切换行", stdout, code)
		}
		for _, want := range []string{"保留 one", "--force", "部分内容未更新"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
		if got := readText(t, filepath.Join(work, ".agents", "skills", "one", "SKILL.md")); got != "手改\n" {
			t.Fatalf("手改内容 = %q, 期望保留", got)
		}

		stdout, stderr, code = e.run(t, work, "apply", "b", "--force")
		if code != 0 || stderr != "" || stdout != "已删除技能 one\n已绑定 b\n" {
			t.Fatalf("apply --force = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("手改提示词块默认保留", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md")
		writeContent(t, filepath.Join(modeDir, "MODE.md"), "提示\n")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		agents := filepath.Join(work, "AGENTS.md")
		writeContent(t, agents, strings.Replace(readText(t, agents), "提示", "手改", 1))

		stdout, stderr, code := e.run(t, work, "apply", "demo")
		if code != 1 || stdout != "已绑定 demo\n" {
			t.Fatalf("apply = %q, %d, 期望退出码 1", stdout, code)
		}
		for _, want := range []string{"保留 AGENTS.md", "部分内容未更新"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
		if got := readText(t, agents); !strings.Contains(got, "手改") {
			t.Fatalf("AGENTS.md = %q, 期望保留手改内容", got)
		}

		stdout, stderr, code = e.run(t, work, "apply", "demo", "--force")
		if code != 0 || stderr != "" || stdout != "已替换提示词块 AGENTS.md\n已绑定 demo\n" {
			t.Fatalf("apply --force = %q, %q, %d", stdout, stderr, code)
		}
		if got := readText(t, agents); strings.Contains(got, "手改") {
			t.Fatalf("AGENTS.md = %q, 期望被覆盖", got)
		}
	})

	t.Run("提示词移除后重复 apply 无文件修改", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		if err := os.Remove(filepath.Join(e.path("modes", "demo", "MODE.md"))); err != nil {
			t.Fatal(err)
		}
		if _, _, code := e.run(t, work, "apply", "demo"); code != 0 {
			t.Fatalf("第一次 apply 退出码 = %d", code)
		}
		path := filepath.Join(e.state(t, work), projwrite.ManifestName)
		before := snapshot(t, work)
		manifestBefore := readText(t, path)

		if _, _, code := e.run(t, work, "apply", "demo"); code != 0 {
			t.Fatalf("第二次 apply 退出码 = %d", code)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("工作目录被修改：%v → %v", before, after)
		}
		if got := readText(t, path); got != manifestBefore {
			t.Fatalf("清单被重写：%q → %q", manifestBefore, got)
		}
	})

	t.Run("AGENTS.md 权限保持", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		agents := filepath.Join(work, "AGENTS.md")
		writeContent(t, agents, "项目说明\n")
		if err := os.Chmod(agents, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, code := e.run(t, work, "apply", "demo"); code != 0 {
			t.Fatalf("apply 退出码 = %d", code)
		}
		info, err := os.Stat(agents)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Fatalf("AGENTS.md 权限 = %o, 期望 644", info.Mode().Perm())
		}
	})

	t.Run("标记块异常中止", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		agents := filepath.Join(work, "AGENTS.md")
		writeContent(t, agents, readText(t, agents)+"<!-- amode:begin mode=x -->\n<!-- amode:end -->\n")
		before := snapshot(t, work)

		stdout, stderr, code := e.run(t, work, "apply", "demo")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "标记块") {
			t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("工作目录被修改：%v → %v", before, after)
		}
	})

	t.Run("提示词移除", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		writeContent(t, filepath.Join(work, "AGENTS.md"), "项目说明\n")
		e.run(t, work, "apply", "demo")
		if err := os.Remove(filepath.Join(e.path("modes", "demo", "MODE.md"))); err != nil {
			t.Fatal(err)
		}
		fakeTrackGit(t, "AGENTS.md")

		stdout, stderr, code := e.run(t, work, "apply", "demo")
		if code != 0 || stdout != "已移除提示词块 AGENTS.md\n已绑定 demo\n" {
			t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
		}
		if !strings.Contains(stderr, "标记块改动将进入 git diff") {
			t.Fatalf("stderr = %q, 期望含跟踪警告", stderr)
		}
		if got := readText(t, filepath.Join(work, "AGENTS.md")); got != "项目说明\n" {
			t.Fatalf("AGENTS.md = %q, 期望恢复原内容", got)
		}
	})

	t.Run("无清单时替换已有块", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		writeContent(t, filepath.Join(work, "AGENTS.md"), "<!-- amode:begin mode=old -->\n旧提示\n<!-- amode:end -->\n")

		stdout, stderr, code := e.run(t, work, "apply", "demo")
		if code != 0 || stdout != "已替换提示词块 AGENTS.md\n已绑定 demo\n" || stderr != "" {
			t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
		}
		if got := readText(t, filepath.Join(work, "AGENTS.md")); strings.Contains(got, "旧提示") {
			t.Fatalf("AGENTS.md = %q, 期望替换旧块", got)
		}
	})

	t.Run("祖先目录已写入", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		e.writeMode(t, "other", "MODE.md")
		root := t.TempDir()
		child := filepath.Join(root, "child")
		mkdir(t, child)
		e.run(t, root, "apply", "demo")

		stdout, stderr, code := e.run(t, child, "apply", "other")
		if code != 0 || !strings.Contains(stdout, "已绑定 other") {
			t.Fatalf("apply = %q, %d", stdout, code)
		}
		if !strings.Contains(stderr, "祖先目录 "+realPath(t, root)) || !strings.Contains(stderr, "demo") {
			t.Fatalf("stderr = %q, 期望含祖先目录与模式名", stderr)
		}
	})

	t.Run("git 跟踪警告与忽略建议", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md", "skills/shared/SKILL.md")
		work := t.TempDir()
		writeContent(t, filepath.Join(work, "AGENTS.md"), "项目\n")
		writeContent(t, filepath.Join(work, ".agents", "skills", "shared", "SKILL.md"), "项目自有\n")
		fakeTrackGit(t, "AGENTS.md", ".agents/skills/shared")

		_, stderr, code := e.run(t, work, "apply", "demo", "--force")
		if code != 0 {
			t.Fatalf("apply 退出码 = %d", code)
		}
		for _, want := range []string{"AGENTS.md 已被 git 跟踪", "技能 shared 已被 git 跟踪", "建议加入 .gitignore"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
	})

	t.Run("非仓库不提示 git", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		fakeNoGit(t)
		work := t.TempDir()

		_, stderr, code := e.run(t, work, "apply", "demo")
		if code != 0 || stderr != "" {
			t.Fatalf("apply = %q, %d, 期望无提示", stderr, code)
		}
	})

	t.Run("模式不存在", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo")
		work := t.TempDir()
		seeded := map[string]string{"/other": "keep"}
		e.writeBindings(t, seeded)
		before := snapshot(t, work)

		stdout, stderr, code := e.run(t, work, "apply", "nope")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "错误：模式 nope 不存在") {
			t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
		}
		if got := e.bindings(t); !reflect.DeepEqual(got, seeded) {
			t.Fatalf("bindings = %#v, 期望 %#v", got, seeded)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("工作目录被修改：%v → %v", before, after)
		}
	})

	t.Run("内容非法不写项目", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md", "foo.txt")
		work := t.TempDir()
		seeded := map[string]string{"/other": "keep"}
		e.writeBindings(t, seeded)
		before := snapshot(t, work)

		stdout, stderr, code := e.run(t, work, "apply", "demo")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "foo.txt") {
			t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
		}
		if got := e.bindings(t); !reflect.DeepEqual(got, seeded) {
			t.Fatalf("bindings = %#v, 期望 %#v", got, seeded)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("工作目录被修改：%v → %v", before, after)
		}
	})

	t.Run("清单损坏", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		writeContent(t, filepath.Join(e.state(t, work), projwrite.ManifestName), "nope")
		before := snapshot(t, work)

		stdout, stderr, code := e.run(t, work, "apply", "demo")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "损坏") {
			t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
		}
		if got := e.bindings(t); len(got) != 0 {
			t.Fatalf("bindings = %#v, 期望为空", got)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("工作目录被修改：%v → %v", before, after)
		}
	})

	t.Run("根路径不是模式名", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo")
		work := t.TempDir()

		stdout, stderr, code := e.run(t, work, "apply", "/")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "模式 / 不存在") {
			t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
		}
		if got := e.bindings(t); len(got) != 0 {
			t.Fatalf("bindings = %#v, 期望为空", got)
		}
	})
}
