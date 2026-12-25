package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"amode/internal/selector"
)

func TestAddSync(t *testing.T) {
	t.Run("默认全选并同步", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		fakeGit(t, repoTree(t, map[string]string{"skills/new/SKILL.md": "---\nname: new\n---\n"}))
		got := withSelector(t, selectCall{indexes: []int{0}})

		var code int
		var errOut string
		out := captureStdout(t, func() {
			errOut = captureStderr(t, func() { code = runAddSkills([]string{"o/r", "--skill", "new", "-m", "demo"}) })
		})
		want := "已安装 new 到 demo\n同步项目 " + realPath(t, work) + "\n已写入技能 new\n"
		if code != 0 || out != want || errOut != "" {
			t.Fatalf("runAddSkills = %q, %q, %d, 期望 %q", out, errOut, code, want)
		}
		record := (*got)[0]
		items := record.items
		if len(items) != 1 || items[0].Label != realPath(t, work) || items[0].Description != "demo" || !items[0].Selected {
			t.Fatalf("项目条目 = %#v", items)
		}
		wantOpts := selector.Options{Title: "skill 同步到项目", ListTitle: "请选择需要同步的项目", Unit: "项目"}
		if record.opts != wantOpts {
			t.Fatalf("同步选项 = %#v, 期望 %#v", record.opts, wantOpts)
		}
		if _, err := os.Stat(filepath.Join(work, ".agents", "skills", "new", "SKILL.md")); err != nil {
			t.Fatalf("新技能未写入项目：%v", err)
		}
		if m := manifest(t, e, work); m.Mode != "demo" {
			t.Fatalf("清单模式 = %q, 期望 demo", m.Mode)
		}
		if got := e.bindings(t); got[realPath(t, work)] != "demo" {
			t.Fatalf("绑定 = %#v, 期望 demo", got)
		}
	})

	t.Run("多模式取并集并标注所属模式", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "a", "MODE.md")
		e.writeMode(t, "b", "MODE.md")
		e.writeMode(t, "c", "MODE.md")
		pa, pb, pc := t.TempDir(), t.TempDir(), t.TempDir()
		e.writeBindings(t, map[string]string{realPath(t, pa): "a", realPath(t, pb): "b", realPath(t, pc): "c"})
		fakeGit(t, repoTree(t, map[string]string{"skills/demo/SKILL.md": "---\nname: demo\n---\n"}))
		got := withSelector(t, selectCall{indexes: []int{}})

		var code int
		out := captureStdout(t, func() { code = runAddSkills([]string{"o/r", "--skill", "demo", "-m", "a", "-m", "b"}) })
		want := "已安装 demo 到 a\n已安装 demo 到 b\n未选择任何项目\n"
		if code != 0 || out != want {
			t.Fatalf("runAddSkills = %q, %d, 期望 %q", out, code, want)
		}
		items := (*got)[0].items
		wantItems := []selector.Item{
			{Label: realPath(t, pa), Description: "a", Selected: true},
			{Label: realPath(t, pb), Description: "b", Selected: true},
		}
		if !reflect.DeepEqual(items, wantItems) {
			t.Fatalf("项目条目 = %#v, 期望 %#v", items, wantItems)
		}
	})

	t.Run("无绑定项目不出现多选", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{"skills/new/SKILL.md": "---\nname: new\n---\n"}))
		withSelector(t)

		var code int
		out := captureStdout(t, func() { code = runAddSkills([]string{"o/r", "--skill", "new", "-m", "demo"}) })
		if code != 0 || out != "已安装 new 到 demo\n" {
			t.Fatalf("runAddSkills = %q, %d", out, code)
		}
	})

	t.Run("非 TTY 不写项目并提示", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		before := snapshot(t, work)
		fakeGit(t, repoTree(t, map[string]string{"skills/new/SKILL.md": "---\nname: new\n---\n"}))

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "new", "-m", "demo")
		want := "已安装 new 到 demo\n绑定项目未同步，需重新 amode apply 生效：\n  " + realPath(t, work) + "\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("add = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("项目被修改：%v → %v", before, after)
		}
	})

	t.Run("单项目保留不阻塞并退出 1", func(t *testing.T) {
		e := newEnv(t)
		one, two := t.TempDir(), t.TempDir()
		applyDemo(t, e, one)
		applyDemo(t, e, two)
		keptFile := filepath.Join(one, ".agents", "skills", "demo-skill", "SKILL.md")
		writeContent(t, keptFile, "手改\n")
		fakeGit(t, repoTree(t, map[string]string{"skills/new/SKILL.md": "---\nname: new\n---\n"}))
		withSelector(t, selectCall{indexes: []int{0, 1}})

		var code int
		var errOut string
		out := captureStdout(t, func() {
			errOut = captureStderr(t, func() { code = runAddSkills([]string{"o/r", "--skill", "new", "-m", "demo"}) })
		})
		if code != 1 || !strings.Contains(out, "已安装 new 到 demo\n") || !strings.Contains(out, "同步项目 "+realPath(t, one)) {
			t.Fatalf("runAddSkills = %q, %q, %d", out, errOut, code)
		}
		if !strings.Contains(errOut, "模式库已更新，部分项目未同步完成") || !strings.Contains(errOut, "保留 demo-skill") {
			t.Fatalf("stderr = %q", errOut)
		}
		if got := readText(t, keptFile); got != "手改\n" {
			t.Fatalf("手改技能 = %q", got)
		}
		for _, dir := range []string{one, two} {
			if _, err := os.Stat(filepath.Join(dir, ".agents", "skills", "new", "SKILL.md")); err != nil {
				t.Fatalf("项目 %s 未写入新技能：%v", dir, err)
			}
		}
	})

	t.Run("--force 不传导", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		projectSkill := filepath.Join(work, ".agents", "skills", "demo-skill", "SKILL.md")
		writeContent(t, projectSkill, "手改\n")
		fakeGit(t, repoTree(t, map[string]string{"skills/demo-skill/SKILL.md": "---\nname: demo-skill\n---\n升级\n"}))
		withSelector(t, selectCall{indexes: []int{0}})

		var code int
		var errOut string
		out := captureStdout(t, func() {
			errOut = captureStderr(t, func() {
				code = runAddSkills([]string{"o/r", "--skill", "demo-skill", "-m", "demo", "--force"})
			})
		})
		if code != 1 || !strings.Contains(out, "已安装 demo-skill 到 demo\n") || !strings.Contains(errOut, "模式库已更新，部分项目未同步完成") {
			t.Fatalf("runAddSkills = %q, %q, %d", out, errOut, code)
		}
		if got := readText(t, projectSkill); got != "手改\n" {
			t.Fatalf("项目技能 = %q, 期望保持手改", got)
		}
		if got := readText(t, e.path("modes", "demo", "skills", "demo-skill", "SKILL.md")); !strings.Contains(got, "升级") {
			t.Fatalf("模式库技能 = %q, 期望被 --force 覆盖", got)
		}
	})

	t.Run("单项目冲突失败不阻塞并退出 1", func(t *testing.T) {
		e := newEnv(t)
		one, two := t.TempDir(), t.TempDir()
		applyDemo(t, e, one)
		applyDemo(t, e, two)
		conflict, healthy := one, two
		if realPath(t, one) > realPath(t, two) {
			conflict, healthy = two, one
		}
		original := filepath.Join(conflict, ".agents", "skills", "new", "SKILL.md")
		writeContent(t, original, "项目自有\n")
		fakeGit(t, repoTree(t, map[string]string{"skills/new/SKILL.md": "---\nname: new\n---\n"}))
		withSelector(t, selectCall{indexes: []int{0, 1}})

		var code int
		var errOut string
		out := captureStdout(t, func() {
			errOut = captureStderr(t, func() { code = runAddSkills([]string{"o/r", "--skill", "new", "-m", "demo"}) })
		})
		if code != 1 || !strings.Contains(out, "已安装 new 到 demo\n") || !strings.Contains(out, "同步项目 "+realPath(t, conflict)) || !strings.Contains(out, "同步项目 "+realPath(t, healthy)) {
			t.Fatalf("runAddSkills = %q, %q, %d", out, errOut, code)
		}
		if !strings.Contains(errOut, "模式库已更新，部分项目未同步完成") || !strings.Contains(errOut, "与项目自有内容不同") {
			t.Fatalf("stderr = %q", errOut)
		}
		if got := readText(t, original); got != "项目自有\n" {
			t.Fatalf("项目自有技能 = %q, 期望保持", got)
		}
		if _, err := os.Stat(filepath.Join(healthy, ".agents", "skills", "new", "SKILL.md")); err != nil {
			t.Fatalf("后续项目未写入新技能：%v", err)
		}
	})

	t.Run("绑定记录损坏明示主体已完成", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{"skills/new/SKILL.md": "---\nname: new\n---\n"}))
		writeContent(t, e.path("bindings.json"), "nope")

		var code int
		var errOut string
		out := captureStdout(t, func() {
			errOut = captureStderr(t, func() { code = runAddSkills([]string{"o/r", "--skill", "new", "-m", "demo"}) })
		})
		if code != 1 || out != "已安装 new 到 demo\n" {
			t.Fatalf("runAddSkills = %q, %d", out, code)
		}
		if !strings.Contains(errOut, "模式库已更新，项目同步未完成") || !strings.Contains(errOut, "错误：") {
			t.Fatalf("stderr = %q", errOut)
		}
	})

	t.Run("取消只跳过同步", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		before := snapshot(t, work)
		fakeGit(t, repoTree(t, map[string]string{"skills/new/SKILL.md": "---\nname: new\n---\n"}))
		withSelector(t, selectCall{err: selector.ErrCancelled})

		var code int
		out := captureStdout(t, func() { code = runAddSkills([]string{"o/r", "--skill", "new", "-m", "demo"}) })
		if code != 0 || out != "已安装 new 到 demo\n已取消\n" {
			t.Fatalf("runAddSkills = %q, %d", out, code)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("项目被修改：%v → %v", before, after)
		}
		if _, err := os.Stat(e.path("modes", "demo", "skills", "new", "SKILL.md")); err != nil {
			t.Fatalf("模式库未更新：%v", err)
		}
	})
}

func TestRemoveSync(t *testing.T) {
	t.Run("选中项目同步删除技能", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		withSelector(t, selectCall{indexes: []int{0}})

		var code int
		out := captureStdout(t, func() { code = runRemove([]string{"--skill", "demo-skill", "-m", "demo"}) })
		want := "已卸载 demo-skill 从 demo\n同步项目 " + realPath(t, work) + "\n已删除技能 demo-skill\n"
		if code != 0 || out != want {
			t.Fatalf("runRemove = %q, %d, 期望 %q", out, code, want)
		}
		if _, err := os.Stat(filepath.Join(work, ".agents", "skills", "demo-skill")); !os.IsNotExist(err) {
			t.Fatalf("项目技能未删除：%v", err)
		}
		if got := readText(t, filepath.Join(work, "AGENTS.md")); !strings.Contains(got, "amode:begin mode=demo") {
			t.Fatalf("AGENTS.md = %q, 期望提示词块保留", got)
		}
	})

	t.Run("非 TTY 不写项目并提示", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		before := snapshot(t, work)

		stdout, stderr, code := e.run(t, t.TempDir(), "remove", "--skill", "demo-skill", "-m", "demo")
		want := "已卸载 demo-skill 从 demo\n绑定项目未同步，需重新 amode apply 生效：\n  " + realPath(t, work) + "\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("remove = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("项目被修改：%v → %v", before, after)
		}
	})
}
