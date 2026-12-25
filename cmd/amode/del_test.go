package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"amode/internal/projwrite"
	"amode/internal/selector"
)

// withConfirm 让 TTY 判定恒真、确认函数返回给定结果，返回收到的提示。
func withConfirm(t *testing.T, answer bool, err error) *string {
	t.Helper()
	got := new(string)
	prevTTY, prevConfirm := stdinIsTTY, confirmDelete
	stdinIsTTY = func() bool { return true }
	confirmDelete = func(prompt string) (bool, error) {
		*got = prompt
		return answer, err
	}
	t.Cleanup(func() { stdinIsTTY, confirmDelete = prevTTY, prevConfirm })
	return got
}

func TestParseDel(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want delOptions
		ok   bool
	}{
		{"仅模式名", []string{"demo"}, delOptions{Name: "demo"}, true},
		{"模式名后 --yes", []string{"demo", "--yes"}, delOptions{Name: "demo", Yes: true}, true},
		{"--yes 在前", []string{"--yes", "demo"}, delOptions{Name: "demo", Yes: true}, true},
		{"重复 --yes", []string{"demo", "--yes", "--yes"}, delOptions{Name: "demo", Yes: true}, true},
		{"缺模式名", nil, delOptions{}, false},
		{"多个模式名", []string{"a", "b"}, delOptions{}, false},
		{"未知 flag", []string{"--force", "demo"}, delOptions{}, false},
		{"裸双横线", []string{"--", "demo"}, delOptions{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseDel(tt.args)
			if ok != tt.ok || (ok && got != tt.want) {
				t.Fatalf("parseDel(%q) = %#v, %v, 期望 %#v, %v", tt.args, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestDel(t *testing.T) {
	t.Run("--yes 删除", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md", "skills/two/SKILL.md")
		e.writeMode(t, "keep", "MODE.md")
		work := t.TempDir()
		before := snapshot(t, work)

		stdout, stderr, code := e.run(t, work, "del", "demo", "--yes")
		if code != 0 || stderr != "" || stdout != "已删除模式 demo\n" {
			t.Fatalf("del = %q, %q, %d", stdout, stderr, code)
		}
		if _, err := os.Stat(e.path("modes", "demo")); !os.IsNotExist(err) {
			t.Fatalf("模式目录仍存在：%v", err)
		}
		if _, err := os.Stat(e.path("modes", "keep", "MODE.md")); err != nil {
			t.Fatalf("其它模式被误删：%v", err)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("工作目录被修改：%v → %v", before, after)
		}
	})

	t.Run("清理绑定", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo")
		e.writeBindings(t, map[string]string{"/z/dir": "demo", "/a/dir": "demo", "/m/dir": "keep"})

		stdout, stderr, code := e.run(t, t.TempDir(), "del", "demo", "--yes")
		want := "已解绑 /a/dir\n已解绑 /z/dir\n已删除模式 demo\n" +
			"绑定项目未清理，可在各项目执行 amode clean：\n  /a/dir\n  /z/dir\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("del = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if got, want := e.bindings(t), map[string]string{"/m/dir": "keep"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("bindings = %#v, 期望 %#v", got, want)
		}
	})

	t.Run("交互确认", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md", "skills/two/SKILL.md")
		prompt := withConfirm(t, true, nil)

		var code int
		out := captureStdout(t, func() { code = runDel([]string{"demo"}) })
		if code != 0 || out != "已删除模式 demo\n" {
			t.Fatalf("runDel = %q, %d", out, code)
		}
		if *prompt != "删除模式 demo 及其 2 个技能？[y/N]" {
			t.Fatalf("确认提示 = %q", *prompt)
		}
		if _, err := os.Stat(e.path("modes", "demo")); !os.IsNotExist(err) {
			t.Fatalf("模式目录仍存在：%v", err)
		}
	})

	t.Run("交互否认", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md")
		withConfirm(t, false, nil)
		before := layout(t, e.path("modes"))

		var code int
		out := captureStdout(t, func() { code = runDel([]string{"demo"}) })
		if code != 0 || out != "已取消\n" {
			t.Fatalf("runDel = %q, %d", out, code)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("确认失败", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo")
		withConfirm(t, false, errors.New("boom"))

		var code int
		out := captureStdout(t, func() { code = runDel([]string{"demo"}) })
		if code != 1 || out != "" {
			t.Fatalf("runDel = %q, %d, 期望退出码 1", out, code)
		}
		if _, err := os.Stat(e.path("modes", "demo")); err != nil {
			t.Fatalf("模式目录被删除：%v", err)
		}
	})

	t.Run("非 TTY 无 --yes", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md")

		stdout, stderr, code := e.run(t, t.TempDir(), "del", "demo")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "--yes") || !strings.Contains(stderr, "终端") {
			t.Fatalf("del = %q, %q, %d", stdout, stderr, code)
		}
		if _, err := os.Stat(e.path("modes", "demo")); err != nil {
			t.Fatalf("模式目录被删除：%v", err)
		}
	})

	t.Run("模式不存在", func(t *testing.T) {
		e := newEnv(t)

		stdout, stderr, code := e.run(t, t.TempDir(), "del", "ghost", "--yes")
		if code != 1 || stdout != "" {
			t.Fatalf("del = %q, %d, 期望空输出与退出码 1", stdout, code)
		}
		if !strings.Contains(stderr, "模式 ghost 不存在") || !strings.Contains(stderr, "amode list 查看可用模式") {
			t.Fatalf("stderr = %q", stderr)
		}
	})

	t.Run("残留操作目录", func(t *testing.T) {
		e := newEnv(t)
		backup := e.writeMode(t, "demo", "skills/one/SKILL.md")
		writeFile(t, filepath.Join(backup, ".amode-backup", "one", "SKILL.md"))
		removing := e.writeMode(t, "other", "skills/one/SKILL.md")
		writeFile(t, filepath.Join(removing, ".amode-removing", "one", "SKILL.md"))
		before := layout(t, e.path("modes"))

		for mode, marker := range map[string]string{"demo": ".amode-backup", "other": ".amode-removing"} {
			stdout, stderr, code := e.run(t, t.TempDir(), "del", mode, "--yes")
			if code != 1 || stdout != "" {
				t.Fatalf("del %s = %q, %d, 期望退出码 1", mode, stdout, code)
			}
			if !strings.Contains(stderr, marker) || !strings.Contains(stderr, e.path("modes", mode, marker)) {
				t.Fatalf("del %s stderr = %q, 期望含 %s 与路径", mode, stderr, marker)
			}
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("残留报错改动了模式库：%v → %v", before, after)
		}
	})

	t.Run("绑定写入失败", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md")
		mkdir(t, e.path("bindings.json"))
		before := layout(t, e.path("modes"))

		stdout, stderr, code := e.run(t, t.TempDir(), "del", "demo", "--yes")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "错误：") {
			t.Fatalf("del = %q, %q, %d, 期望退出码 1", stdout, stderr, code)
		}
		if _, err := os.Stat(e.path("modes", "demo", "skills", "one")); err != nil {
			t.Fatalf("模式目录被删除：%v", err)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("未绑定不输出解绑行", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo")
		withConfirm(t, true, nil)

		var code int
		out := captureStdout(t, func() { code = runDel([]string{"demo"}) })
		if code != 0 || out != "已删除模式 demo\n" {
			t.Fatalf("runDel = %q, %d", out, code)
		}
		if _, err := os.Lstat(e.path("bindings.json")); !os.IsNotExist(err) {
			t.Fatalf("未绑定时创建了绑定文件：%v", err)
		}
	})

	t.Run("坏模式可删", func(t *testing.T) {
		e := newEnv(t)
		dir := e.writeMode(t, "demo", "MODE.md")
		writeFile(t, filepath.Join(dir, "skills"))
		prompt := withConfirm(t, true, nil)

		var code int
		out := captureStdout(t, func() { code = runDel([]string{"demo"}) })
		if code != 0 || out != "已删除模式 demo\n" {
			t.Fatalf("runDel = %q, %d", out, code)
		}
		if *prompt != "删除模式 demo 及其 0 个技能？[y/N]" {
			t.Fatalf("确认提示 = %q", *prompt)
		}
	})
}

// pickLabels 返回标签命中的下标。
func pickLabels(labels ...string) func([]selector.Item) []int {
	return func(items []selector.Item) []int {
		var indexes []int
		for i, item := range items {
			for _, label := range labels {
				if item.Label == label {
					indexes = append(indexes, i)
				}
			}
		}
		return indexes
	}
}

// applyDemo 在项目里写入 demo 模式。
func applyDemo(t *testing.T, e *env, dir string) {
	t.Helper()
	modeDir := e.writeMode(t, "demo", "MODE.md", "skills/demo-skill/SKILL.md")
	writeContent(t, filepath.Join(modeDir, "MODE.md"), "提示\n")
	if _, _, code := e.run(t, dir, "apply", "demo"); code != 0 {
		t.Fatalf("apply 退出码 = %d", code)
	}
}

func TestDelProjects(t *testing.T) {
	t.Run("选中项目被清理", func(t *testing.T) {
		e := newEnv(t)
		clean, keep := t.TempDir(), t.TempDir()
		applyDemo(t, e, clean)
		applyDemo(t, e, keep)
		kept := snapshot(t, keep)
		withConfirm(t, true, nil)
		calls := withSelector(t, selectCall{pick: pickLabels(realPath(t, clean))})

		var code int
		out := captureStdout(t, func() { code = runDel([]string{"demo", "--yes"}) })
		record := (*calls)[0]
		items := record.items
		wantOpts := selector.Options{Title: "模式删除", ListTitle: "请选择需要清理的项目", Unit: "项目"}
		if record.opts != wantOpts {
			t.Fatalf("选择器选项 = %#v, 期望 %#v", record.opts, wantOpts)
		}
		want := "清理项目 " + realPath(t, clean) + "\n已删除技能 demo-skill\n已移除提示词块 AGENTS.md\n" +
			"已解绑 " + realPath(t, clean) + "\n已解绑 " + realPath(t, keep) + "\n已删除模式 demo\n"
		if code != 0 || out != want {
			t.Fatalf("runDel = %q, %d, 期望 %q", out, code, want)
		}
		if len(items) != 2 {
			t.Fatalf("选择器条目 = %v, 期望 2 项", items)
		}
		for _, item := range items {
			if item.Description != "demo" || item.Selected {
				t.Fatalf("条目 = %#v, 期望说明是所属模式且默认不勾选", item)
			}
		}
		if entries, err := os.ReadDir(clean); err != nil || len(entries) != 0 {
			t.Fatalf("选中项目未清理完：%v, %v", entries, err)
		}
		if after := snapshot(t, keep); !reflect.DeepEqual(kept, after) {
			t.Fatalf("未选中项目被修改：%v → %v", kept, after)
		}
		if got := e.bindings(t); len(got) != 0 {
			t.Fatalf("bindings = %#v, 期望为空", got)
		}
	})

	t.Run("默认全不选", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		before := snapshot(t, work)
		withConfirm(t, true, nil)
		withSelector(t, selectCall{})

		var code int
		out := captureStdout(t, func() { code = runDel([]string{"demo", "--yes"}) })
		want := "已解绑 " + realPath(t, work) + "\n已删除模式 demo\n"
		if code != 0 || out != want {
			t.Fatalf("runDel = %q, %d, 期望 %q", out, code, want)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("项目被修改：%v → %v", before, after)
		}
	})

	t.Run("目录不存在不可勾选", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		ghost := filepath.Join(t.TempDir(), "gone")
		e.writeBindings(t, map[string]string{realPath(t, work): "demo", ghost: "demo"})
		withConfirm(t, true, nil)
		calls := withSelector(t, selectCall{pick: pickLabels(ghost, realPath(t, work))})

		var code int
		out := captureStdout(t, func() { code = runDel([]string{"demo", "--yes"}) })
		items := (*calls)[0].items
		if code != 0 || !strings.Contains(out, "已删除模式 demo") {
			t.Fatalf("runDel = %q, %d", out, code)
		}
		for _, item := range items {
			if item.Label == ghost+"（目录不存在）" {
				if !item.Disabled {
					t.Fatalf("目录不存在项未禁用：%#v", item)
				}
				continue
			}
			if item.Disabled || item.Label != realPath(t, work) {
				t.Fatalf("条目 = %#v", item)
			}
		}
		if got := e.bindings(t); len(got) != 0 {
			t.Fatalf("bindings = %#v, 期望为空", got)
		}
	})

	t.Run("保留项退出 1", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		writeContent(t, filepath.Join(work, ".agents", "skills", "demo-skill", "SKILL.md"), "手改\n")
		withConfirm(t, true, nil)
		withSelector(t, selectCall{pick: pickLabels(realPath(t, work))})

		var code int
		var errOut string
		out := captureStdout(t, func() {
			errOut = captureStderr(t, func() { code = runDel([]string{"demo", "--yes"}) })
		})
		if code != 1 || !strings.Contains(out, "已删除模式 demo") || !strings.Contains(errOut, "部分项目未清理完成") {
			t.Fatalf("runDel = %q, %q, %d", out, errOut, code)
		}
		if _, err := os.Stat(filepath.Join(work, ".agents", "skills", "demo-skill", "SKILL.md")); err != nil {
			t.Fatalf("保留的手改技能被删除：%v", err)
		}
		if got := e.bindings(t); len(got) != 0 {
			t.Fatalf("bindings = %#v, 期望为空", got)
		}
	})

	t.Run("备份还原", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		skill := filepath.Join(work, ".agents", "skills", "demo-skill", "SKILL.md")
		writeContent(t, skill, "原有\n")
		modeDir := e.writeMode(t, "demo", "MODE.md", "skills/demo-skill/SKILL.md")
		writeContent(t, filepath.Join(modeDir, "MODE.md"), "提示\n")
		if _, _, code := e.run(t, work, "apply", "demo", "--force"); code != 0 {
			t.Fatalf("apply 退出码 = %d", code)
		}
		withConfirm(t, true, nil)
		withSelector(t, selectCall{pick: pickLabels(realPath(t, work))})

		var code int
		out := captureStdout(t, func() { code = runDel([]string{"demo", "--yes"}) })
		if code != 0 || !strings.Contains(out, "已还原技能 demo-skill") {
			t.Fatalf("runDel = %q, %d", out, code)
		}
		if got := readText(t, skill); got != "原有\n" {
			t.Fatalf("还原内容 = %q", got)
		}
	})

	t.Run("清单损坏仍删除模式", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		writeContent(t, filepath.Join(e.state(t, work), projwrite.ManifestName), "nope")
		withConfirm(t, true, nil)
		withSelector(t, selectCall{pick: pickLabels(realPath(t, work))})

		var code int
		var errOut string
		out := captureStdout(t, func() {
			errOut = captureStderr(t, func() { code = runDel([]string{"demo", "--yes"}) })
		})
		if code != 1 || !strings.Contains(out, "已删除模式 demo") || !strings.Contains(errOut, "部分项目未清理完成") {
			t.Fatalf("runDel = %q, %q, %d", out, errOut, code)
		}
	})

	t.Run("非 TTY 后 clean 照常清理", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		if _, _, code := e.run(t, t.TempDir(), "del", "demo", "--yes"); code != 0 {
			t.Fatalf("del 退出码 = %d", code)
		}

		stdout, stderr, code := e.run(t, work, "clean")
		want := "已删除技能 demo-skill\n已移除提示词块 AGENTS.md\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("clean = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("选择器取消", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		withConfirm(t, true, nil)
		withSelector(t, selectCall{err: selector.ErrCancelled})

		var code int
		out := captureStdout(t, func() { code = runDel([]string{"demo", "--yes"}) })
		if code != 0 || out != "已取消\n" {
			t.Fatalf("runDel = %q, %d", out, code)
		}
		if _, err := os.Stat(e.path("modes", "demo")); err != nil {
			t.Fatalf("模式被删除：%v", err)
		}
	})

	t.Run("非 TTY 不清理项目", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		applyDemo(t, e, work)
		before := snapshot(t, work)

		stdout, stderr, code := e.run(t, t.TempDir(), "del", "demo", "--yes")
		want := "已解绑 " + realPath(t, work) + "\n已删除模式 demo\n" +
			"绑定项目未清理，可在各项目执行 amode clean：\n  " + realPath(t, work) + "\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("del = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("项目被修改：%v → %v", before, after)
		}
		if got := e.bindings(t); len(got) != 0 {
			t.Fatalf("bindings = %#v, 期望为空", got)
		}
	})
}
