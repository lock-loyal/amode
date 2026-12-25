package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"amode/internal/projwrite"
)

// files 返回目录内所有文件的相对路径与内容。
func files(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		got[filepath.ToSlash(rel)] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCleanRestore(t *testing.T) {
	t.Run("恢复 apply 前状态", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md", "skills/demo-skill/SKILL.md")
		writeContent(t, filepath.Join(modeDir, "MODE.md"), "演示提示词\n")
		work := t.TempDir()
		writeContent(t, filepath.Join(work, "AGENTS.md"), "项目说明\n")
		writeContent(t, filepath.Join(work, ".agents", "skills", "own", "SKILL.md"), "自有\n")
		before := files(t, work)
		if _, _, code := e.run(t, work, "apply", "demo"); code != 0 {
			t.Fatalf("apply 退出码 = %d", code)
		}

		stdout, stderr, code := e.run(t, work, "clean")
		want := "已删除技能 demo-skill\n已移除提示词块 AGENTS.md\n已解绑 demo\n"
		if code != 0 || stdout != want || stderr != "" {
			t.Fatalf("clean = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if after := files(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("项目未恢复：%v → %v", before, after)
		}
		if _, err := os.Stat(e.state(t, work)); !os.IsNotExist(err) {
			t.Fatalf("状态目录残留：%v", err)
		}
		if got := e.bindings(t); len(got) != 0 {
			t.Fatalf("bindings = %#v, 期望为空", got)
		}

		stdout, _, code = e.run(t, work, "clean")
		if code != 0 || stdout != "当前目录未绑定模式\n" {
			t.Fatalf("重复 clean = %q, %d", stdout, code)
		}
	})

	t.Run("回收创建的文件与目录", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md", "skills/demo-skill/SKILL.md")
		work := t.TempDir()
		if _, _, code := e.run(t, work, "apply", "demo"); code != 0 {
			t.Fatalf("apply 退出码 = %d", code)
		}

		stdout, stderr, code := e.run(t, work, "clean")
		want := "已删除技能 demo-skill\n已移除提示词块 AGENTS.md\n已解绑 demo\n"
		if code != 0 || stdout != want || stderr != "" {
			t.Fatalf("clean = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if entries, err := os.ReadDir(work); err != nil || len(entries) != 0 {
			t.Fatalf("项目内残留 %v, %v", entries, err)
		}
	})

	t.Run("外部一致条目保留", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md", "skills/shared/SKILL.md")
		work := t.TempDir()
		writeContent(t, filepath.Join(work, ".agents", "skills", "shared", "SKILL.md"), "x")
		if _, _, code := e.run(t, work, "apply", "demo"); code != 0 {
			t.Fatalf("apply 退出码 = %d", code)
		}

		stdout, stderr, code := e.run(t, work, "clean")
		want := "已移除提示词块 AGENTS.md\n已解绑 demo\n"
		if code != 0 || stdout != want || stderr != "" {
			t.Fatalf("clean = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if got := readText(t, filepath.Join(work, ".agents", "skills", "shared", "SKILL.md")); got != "x" {
			t.Fatalf("外部条目 = %q, 期望保留", got)
		}
		if _, err := os.Stat(filepath.Join(work, "AGENTS.md")); !os.IsNotExist(err) {
			t.Fatalf("AGENTS.md 未回收：%v", err)
		}
	})

	t.Run("手改技能默认保留", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md", "skills/two/SKILL.md")
		work := t.TempDir()
		if _, _, code := e.run(t, work, "apply", "demo"); code != 0 {
			t.Fatalf("apply 退出码 = %d", code)
		}
		one := filepath.Join(work, ".agents", "skills", "one", "SKILL.md")
		writeContent(t, one, "手改\n")

		stdout, stderr, code := e.run(t, work, "clean")
		if code != 1 || stdout != "已删除技能 two\n已解绑 demo\n" {
			t.Fatalf("clean = %q, %d, 期望退出码 1 且其余条目照常处理", stdout, code)
		}
		for _, want := range []string{"保留 one", "--force", "部分内容未清理"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
		if got := readText(t, one); got != "手改\n" {
			t.Fatalf("手改内容 = %q, 期望保留", got)
		}
		if _, err := os.Stat(filepath.Join(work, ".agents", "skills", "two")); !os.IsNotExist(err) {
			t.Fatalf("未手改的技能未删除：%v", err)
		}
	})

	t.Run("手改技能 force 清理", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		writeContent(t, filepath.Join(work, ".agents", "skills", "one", "SKILL.md"), "手改\n")

		stdout, stderr, code := e.run(t, work, "clean", "--force")
		if code != 0 || stdout != "已删除技能 one\n已解绑 demo\n" || stderr != "" {
			t.Fatalf("clean --force = %q, %q, %d", stdout, stderr, code)
		}
		if _, err := os.Stat(e.state(t, work)); !os.IsNotExist(err) {
			t.Fatalf("状态目录残留：%v", err)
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

		stdout, stderr, code := e.run(t, work, "clean")
		if code != 1 || stdout != "已解绑 demo\n" {
			t.Fatalf("clean = %q, %d, 期望退出码 1", stdout, code)
		}
		for _, want := range []string{"保留 AGENTS.md", "部分内容未清理"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
		if got := readText(t, agents); !strings.Contains(got, "手改") {
			t.Fatalf("AGENTS.md = %q, 期望保留手改内容", got)
		}
	})

	t.Run("手改提示词块 force 移除", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md")
		writeContent(t, filepath.Join(modeDir, "MODE.md"), "提示\n")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		agents := filepath.Join(work, "AGENTS.md")
		writeContent(t, agents, strings.Replace(readText(t, agents), "提示", "手改", 1))

		stdout, stderr, code := e.run(t, work, "clean", "--force")
		if code != 0 || stdout != "已移除提示词块 AGENTS.md\n已解绑 demo\n" || stderr != "" {
			t.Fatalf("clean --force = %q, %q, %d", stdout, stderr, code)
		}
		if _, err := os.Stat(agents); !os.IsNotExist(err) {
			t.Fatalf("AGENTS.md 未回收：%v", err)
		}
	})

	t.Run("备份还原目标被手改保留备份", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/shared/SKILL.md")
		work := t.TempDir()
		skill := filepath.Join(work, ".agents", "skills", "shared", "SKILL.md")
		writeContent(t, skill, "项目自有\n")
		e.run(t, work, "apply", "demo", "--force")
		writeContent(t, skill, "新内容\n")
		backup := filepath.Join(e.state(t, work), projwrite.BackupsName, "shared", "SKILL.md")

		stdout, stderr, code := e.run(t, work, "clean")
		if code != 1 || stdout != "已解绑 demo\n" {
			t.Fatalf("clean = %q, %d, 期望退出码 1", stdout, code)
		}
		for _, want := range []string{"保留 shared", "备份留在", "部分内容未清理"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
		if got := readText(t, skill); got != "新内容\n" {
			t.Fatalf("目标内容 = %q, 期望保留", got)
		}
		if got := readText(t, backup); got != "项目自有\n" {
			t.Fatalf("备份内容 = %q, 期望留存", got)
		}
		if m, err := projwrite.Load(e.path(), realPath(t, work)); err != nil || m == nil || len(m.Skills) != 1 {
			t.Fatalf("清单 = %#v, %v, 期望保留保留项", m, err)
		}
		if _, err := os.Stat(e.state(t, work)); err != nil {
			t.Fatalf("状态目录被删除：%v", err)
		}

		stdout, stderr, code = e.run(t, work, "clean", "--force")
		if code != 0 || stdout != "已还原技能 shared\n" || stderr != "" {
			t.Fatalf("clean --force = %q, %q, %d", stdout, stderr, code)
		}
		if got := readText(t, skill); got != "项目自有\n" {
			t.Fatalf("还原内容 = %q", got)
		}
		if m, err := projwrite.Load(e.path(), realPath(t, work)); err != nil || m != nil {
			t.Fatalf("清单 = %#v, %v, 期望已删除", m, err)
		}
		if _, err := os.Stat(e.state(t, work)); !os.IsNotExist(err) {
			t.Fatalf("状态目录残留：%v", err)
		}
	})

	t.Run("备份还原目标被手改 force 还原", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/shared/SKILL.md")
		work := t.TempDir()
		skill := filepath.Join(work, ".agents", "skills", "shared", "SKILL.md")
		writeContent(t, skill, "项目自有\n")
		e.run(t, work, "apply", "demo", "--force")
		writeContent(t, skill, "新内容\n")

		stdout, stderr, code := e.run(t, work, "clean", "--force")
		if code != 0 || stdout != "已还原技能 shared\n已解绑 demo\n" || stderr != "" {
			t.Fatalf("clean --force = %q, %q, %d", stdout, stderr, code)
		}
		if got := readText(t, skill); got != "项目自有\n" {
			t.Fatalf("还原内容 = %q", got)
		}
		if _, err := os.Stat(e.state(t, work)); !os.IsNotExist(err) {
			t.Fatalf("状态目录残留：%v", err)
		}
	})

	t.Run("备份缺失保留写入内容", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/shared/SKILL.md")
		work := t.TempDir()
		skill := filepath.Join(work, ".agents", "skills", "shared", "SKILL.md")
		writeContent(t, skill, "项目自有\n")
		e.run(t, work, "apply", "demo", "--force")
		if err := os.RemoveAll(filepath.Join(e.state(t, work), projwrite.BackupsName)); err != nil {
			t.Fatal(err)
		}

		stdout, stderr, code := e.run(t, work, "clean")
		if code != 1 || stdout != "已解绑 demo\n" {
			t.Fatalf("clean = %q, %d, 期望退出码 1", stdout, code)
		}
		for _, want := range []string{"保留 shared", "备份缺失", "部分内容未清理"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
		if got := readText(t, skill); got != "x" {
			t.Fatalf("写入内容 = %q, 期望保留", got)
		}
	})

	t.Run("模式删除且绑定丢失仍可清理", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md", "skills/demo-skill/SKILL.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		if err := os.RemoveAll(modeDir); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(e.path("bindings.json")); err != nil {
			t.Fatal(err)
		}

		stdout, stderr, code := e.run(t, work, "clean")
		want := "已删除技能 demo-skill\n已移除提示词块 AGENTS.md\n"
		if code != 0 || stdout != want || stderr != "" {
			t.Fatalf("clean = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if got := files(t, work); len(got) != 0 {
			t.Fatalf("项目内残留 %v", got)
		}
	})

	t.Run("无清单有绑定", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		e.writeBindings(t, map[string]string{realPath(t, work): "demo"})

		stdout, stderr, code := e.run(t, work, "clean")
		if code != 0 || stderr != "" || stdout != "已解绑 demo\n当前目录无写入内容\n" {
			t.Fatalf("clean = %q, %q, %d", stdout, stderr, code)
		}
		if got := e.bindings(t); len(got) != 0 {
			t.Fatalf("bindings = %#v, 期望为空", got)
		}
	})

	t.Run("无清单无绑定", func(t *testing.T) {
		e := newEnv(t)
		stdout, stderr, code := e.run(t, t.TempDir(), "clean")
		if code != 0 || stderr != "" || stdout != "当前目录未绑定模式\n" {
			t.Fatalf("clean = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("保留后 force 完成清理", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md", "skills/one/SKILL.md", "skills/two/SKILL.md")
		writeContent(t, filepath.Join(modeDir, "MODE.md"), "提示\n")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		writeContent(t, filepath.Join(work, ".agents", "skills", "one", "SKILL.md"), "手改\n")
		agents := filepath.Join(work, "AGENTS.md")
		writeContent(t, agents, strings.Replace(readText(t, agents), "提示", "手改", 1))

		stdout, stderr, code := e.run(t, work, "clean")
		if code != 1 || stdout != "已删除技能 two\n已解绑 demo\n" || !strings.Contains(stderr, "部分内容未清理") {
			t.Fatalf("clean = %q, %q, %d", stdout, stderr, code)
		}
		if m := manifest(t, e, work); len(m.Skills) != 1 || m.Skills[0].Name != "one" || m.PromptHash == "" {
			t.Fatalf("清单 = %#v, 期望仅保留 one 与提示词", m)
		}

		stdout, stderr, code = e.run(t, work, "clean", "--force")
		if code != 0 || stderr != "" || stdout != "已删除技能 one\n已移除提示词块 AGENTS.md\n" {
			t.Fatalf("clean --force = %q, %q, %d", stdout, stderr, code)
		}
		if got := files(t, work); len(got) != 0 {
			t.Fatalf("项目内残留 %v", got)
		}
		if _, err := os.Stat(e.state(t, work)); !os.IsNotExist(err) {
			t.Fatalf("状态目录残留：%v", err)
		}
	})

	t.Run("非目录技能目标保留与强制删除", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		target := filepath.Join(work, ".agents", "skills", "one")
		if err := os.RemoveAll(target); err != nil {
			t.Fatal(err)
		}
		writeContent(t, target, "手改文件\n")

		stdout, stderr, code := e.run(t, work, "clean")
		if code != 1 || stdout != "已解绑 demo\n" || !strings.Contains(stderr, "保留 one") {
			t.Fatalf("clean = %q, %q, %d", stdout, stderr, code)
		}
		if got := readText(t, target); got != "手改文件\n" {
			t.Fatalf("目标 = %q, 期望保留", got)
		}

		stdout, stderr, code = e.run(t, work, "clean", "--force")
		if code != 0 || stderr != "" || stdout != "已删除技能 one\n" {
			t.Fatalf("clean --force = %q, %q, %d", stdout, stderr, code)
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatalf("目标残留：%v", err)
		}
	})

	t.Run("用户临时文件保留", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		tmp := filepath.Join(work, ".amode-tmp-notes")
		writeContent(t, tmp, "用户内容\n")
		if _, _, code := e.run(t, work, "clean"); code != 0 {
			t.Fatalf("clean 退出码 = %d", code)
		}
		if got := readText(t, tmp); got != "用户内容\n" {
			t.Fatalf("临时文件 = %q, 期望保留", got)
		}
	})

	t.Run("AGENTS.md 异常时其余条目照常清理", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md", "skills/one/SKILL.md")
		writeContent(t, filepath.Join(modeDir, "MODE.md"), "提示\n")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		agents := filepath.Join(work, "AGENTS.md")
		if err := os.Remove(agents); err != nil {
			t.Fatal(err)
		}
		writeContent(t, filepath.Join(agents, "keep"), "用户内容\n")

		stdout, stderr, code := e.run(t, work, "clean")
		if code != 1 || stdout != "已删除技能 one\n已解绑 demo\n" {
			t.Fatalf("clean = %q, %q, %d", stdout, stderr, code)
		}
		for _, want := range []string{"保留 AGENTS.md", "不是普通文件", "部分内容未清理"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
		if got := readText(t, filepath.Join(agents, "keep")); got != "用户内容\n" {
			t.Fatalf("AGENTS.md 内容 = %q, 期望保留", got)
		}
		if m := manifest(t, e, work); m.PromptHash == "" {
			t.Fatalf("清单 = %#v, 期望保留提示词", m)
		}
	})

	t.Run("备份缺失且目标已删除", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/shared/SKILL.md")
		work := t.TempDir()
		writeContent(t, filepath.Join(work, ".agents", "skills", "shared", "SKILL.md"), "项目自有\n")
		e.run(t, work, "apply", "demo", "--force")
		if err := os.RemoveAll(filepath.Join(e.state(t, work), projwrite.BackupsName)); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(work, ".agents", "skills", "shared")); err != nil {
			t.Fatal(err)
		}

		stdout, stderr, code := e.run(t, work, "clean")
		if code != 1 || stdout != "已解绑 demo\n" {
			t.Fatalf("clean = %q, %d", stdout, code)
		}
		for _, want := range []string{"保留 shared", "备份缺失", "无内容可还原", "部分内容未清理"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
		if m, err := projwrite.Load(e.path(), realPath(t, work)); err != nil || m != nil {
			t.Fatalf("清单 = %#v, %v, 期望已删除", m, err)
		}
	})

	t.Run("无尾换行逐字节恢复", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md")
		writeContent(t, filepath.Join(modeDir, "MODE.md"), "提示\n")
		work := t.TempDir()
		agents := filepath.Join(work, "AGENTS.md")
		writeContent(t, agents, "项目说明")
		e.run(t, work, "apply", "demo")
		if _, _, code := e.run(t, work, "clean"); code != 0 {
			t.Fatalf("clean 退出码 = %d", code)
		}
		if got := readText(t, agents); got != "项目说明" {
			t.Fatalf("AGENTS.md = %q, 期望恢复原内容", got)
		}
	})
}
