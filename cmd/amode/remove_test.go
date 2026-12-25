package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"amode/internal/selector"
)

func TestParseRemove(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want removeOptions
		ok   bool
	}{
		{"可重复", []string{"--skill", "a", "--skill", "b", "-m", "x", "-m", "y"}, removeOptions{[]string{"a", "b"}, []string{"x", "y"}}, true},
		{"内联", []string{"--skill=a", "-m=x"}, removeOptions{[]string{"a"}, []string{"x"}}, true},
		{"无参数", nil, removeOptions{}, true},
		{"位置参数", []string{"demo"}, removeOptions{}, false},
		{"未知 flag", []string{"--force"}, removeOptions{}, false},
		{"缺 flag 值", []string{"--skill"}, removeOptions{}, false},
		{"缺模式值", []string{"-m"}, removeOptions{}, false},
		{"裸双横线", []string{"--"}, removeOptions{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseRemove(tt.args)
			if ok != tt.ok || (ok && !reflect.DeepEqual(got, tt.want)) {
				t.Fatalf("parseRemove(%q) = %#v, %v, 期望 %#v, %v", tt.args, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestRemove(t *testing.T) {
	t.Run("单技能单模式", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "skills/foo/SKILL.md", "skills/bar/SKILL.md")
		work := t.TempDir()
		before := snapshot(t, work)

		stdout, stderr, code := e.run(t, work, "remove", "-m", "demo", "--skill", "foo")
		if code != 0 || stderr != "" || stdout != "已卸载 foo 从 demo\n" {
			t.Fatalf("remove = %q, %q, %d", stdout, stderr, code)
		}
		if _, err := os.Stat(filepath.Join(modeDir, "skills", "foo")); !os.IsNotExist(err) {
			t.Fatalf("foo 未删除：%v", err)
		}
		if _, err := os.Stat(filepath.Join(modeDir, "skills", "bar", "SKILL.md")); err != nil {
			t.Fatalf("bar 被误删：%v", err)
		}
		if info, err := os.Stat(filepath.Join(modeDir, "skills")); err != nil || !info.IsDir() {
			t.Fatalf("skills/ 被删除：%v", err)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("工作目录被修改：%v → %v", before, after)
		}
	})

	t.Run("多技能多模式", func(t *testing.T) {
		e := newEnv(t)
		for _, mode := range []string{"a", "b"} {
			e.writeMode(t, mode, "skills/one/SKILL.md", "skills/two/SKILL.md")
		}

		stdout, stderr, code := e.run(t, t.TempDir(), "remove", "--skill", "one", "--skill", "two", "-m", "a", "-m", "b")
		want := "已卸载 one 从 a\n已卸载 one 从 b\n已卸载 two 从 a\n已卸载 two 从 b\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("remove = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		for _, mode := range []string{"a", "b"} {
			if _, err := os.Stat(e.path("modes", mode, "skills", "one")); !os.IsNotExist(err) {
				t.Fatalf("%s/one 未删除：%v", mode, err)
			}
			if _, err := os.Stat(e.path("modes", mode, "skills", "two")); !os.IsNotExist(err) {
				t.Fatalf("%s/two 未删除：%v", mode, err)
			}
		}
	})

	t.Run("二次执行跳过", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/foo/SKILL.md")
		args := []string{"remove", "-m", "demo", "--skill", "foo"}
		if _, _, code := e.run(t, t.TempDir(), args...); code != 0 {
			t.Fatalf("首次 remove 退出码 = %d", code)
		}
		before := layout(t, e.path("modes"))

		stdout, stderr, code := e.run(t, t.TempDir(), args...)
		if code != 0 || stderr != "" || stdout != "跳过 foo 从 demo（未安装）\n" {
			t.Fatalf("二次 remove = %q, %q, %d", stdout, stderr, code)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("部分目标缺技能跳过", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "a", "skills/foo/SKILL.md")
		e.writeMode(t, "b")

		stdout, stderr, code := e.run(t, t.TempDir(), "remove", "-m", "a", "-m", "b", "--skill", "foo")
		want := "已卸载 foo 从 a\n跳过 foo 从 b（未安装）\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("remove = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("全部跳过", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/foo/SKILL.md", "skills/bar/SKILL.md")
		before := layout(t, e.path("modes"))

		stdout, stderr, code := e.run(t, t.TempDir(), "remove", "-m", "demo", "--skill", "ghost")
		if code != 0 || stderr != "" || stdout != "跳过 ghost 从 demo（未安装）\n" {
			t.Fatalf("remove = %q, %q, %d", stdout, stderr, code)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("非法技能名", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/foo/SKILL.md")

		stdout, stderr, code := e.run(t, t.TempDir(), "remove", "-m", "demo", "--skill", "a/b")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "非法") {
			t.Fatalf("remove = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("目标模式不存在", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/foo/SKILL.md")

		_, stderr, code := e.run(t, t.TempDir(), "remove", "-m", "ghost", "--skill", "foo")
		if code != 1 || !strings.Contains(stderr, "模式 ghost 不存在") {
			t.Fatalf("remove = %q, %d, 期望模式不存在", stderr, code)
		}
	})

	t.Run("模式库为空", func(t *testing.T) {
		e := newEnv(t)

		_, stderr, code := e.run(t, t.TempDir(), "remove", "--skill", "foo")
		if code != 1 || !strings.Contains(stderr, "模式库为空") {
			t.Fatalf("remove = %q, %d", stderr, code)
		}
	})

	t.Run("非 TTY 缺 -m", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/foo/SKILL.md")

		stdout, stderr, code := e.run(t, t.TempDir(), "remove", "--skill", "foo")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "-m") || !strings.Contains(stderr, "终端") {
			t.Fatalf("remove = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("非 TTY 缺 --skill", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/foo/SKILL.md")

		stdout, stderr, code := e.run(t, t.TempDir(), "remove", "-m", "demo")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "--skill") || !strings.Contains(stderr, "终端") {
			t.Fatalf("remove = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("无已装技能", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo")

		_, stderr, code := e.run(t, t.TempDir(), "remove", "-m", "demo")
		if code != 1 || !strings.Contains(stderr, "没有已装技能") {
			t.Fatalf("remove = %q, %d", stderr, code)
		}
	})

	t.Run("失败回滚", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "a", "skills/one/SKILL.md")
		readonly := e.writeMode(t, "b", "skills/two/SKILL.md")
		skillsDir := filepath.Join(readonly, "skills")
		if err := os.Chmod(skillsDir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(skillsDir, 0o700) })
		work := t.TempDir()
		before := layout(t, e.path("modes"))
		workBefore := snapshot(t, work)

		stdout, stderr, code := e.run(t, work, "remove", "--skill", "one", "--skill", "two", "-m", "a", "-m", "b")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "已回滚") {
			t.Fatalf("remove = %q, %q, %d, 期望失败并回滚", stdout, stderr, code)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库未复原：%v → %v", before, after)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(workBefore, after) {
			t.Fatalf("工作目录被修改：%v → %v", workBefore, after)
		}
	})
}

func TestRemoveInteractive(t *testing.T) {
	t.Run("模式段取消", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/foo/SKILL.md")
		withSelector(t, selectCall{err: selector.ErrCancelled})
		before := layout(t, e.path("modes"))

		var code int
		out := captureStdout(t, func() { code = runRemove([]string{"--skill", "foo"}) })
		if code != 0 || out != "已取消\n" {
			t.Fatalf("runRemove = %q, %d, 期望 已取消 与退出码 0", out, code)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("模式段未勾选", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/foo/SKILL.md")
		withSelector(t, selectCall{indexes: []int{}})

		var code int
		out := captureStdout(t, func() { code = runRemove([]string{"--skill", "foo"}) })
		if code != 0 || out != "未选择任何模式\n" {
			t.Fatalf("runRemove = %q, %d", out, code)
		}
	})

	t.Run("技能段取消", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/foo/SKILL.md")
		withSelector(t, selectCall{err: selector.ErrCancelled})

		var code int
		out := captureStdout(t, func() { code = runRemove([]string{"-m", "demo"}) })
		if code != 0 || out != "已取消\n" {
			t.Fatalf("runRemove = %q, %d", out, code)
		}
	})

	t.Run("技能段未勾选", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/foo/SKILL.md")
		withSelector(t, selectCall{indexes: []int{}})
		before := layout(t, e.path("modes"))

		var code int
		out := captureStdout(t, func() { code = runRemove([]string{"-m", "demo"}) })
		if code != 0 || out != "未选择任何 skill\n" {
			t.Fatalf("runRemove = %q, %d", out, code)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("两段选择后卸载", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "a", "skills/foo/SKILL.md", "skills/bar/SKILL.md")
		e.writeMode(t, "b", "skills/foo/SKILL.md")
		got := withSelector(t, selectCall{indexes: []int{0, 1}}, selectCall{indexes: []int{1}})

		var code int
		out := captureStdout(t, func() { code = runRemove(nil) })
		if code != 0 || out != "已卸载 foo 从 a\n已卸载 foo 从 b\n" {
			t.Fatalf("runRemove = %q, %d", out, code)
		}
		calls := *got
		if len(calls) != 2 {
			t.Fatalf("选择器调用 %d 次, 期望 2 次", len(calls))
		}
		wantModes := []selector.Item{{Label: "a"}, {Label: "b"}}
		if !reflect.DeepEqual(calls[0].items, wantModes) {
			t.Fatalf("模式段条目 = %#v, 期望 %#v", calls[0].items, wantModes)
		}
		wantSkills := []selector.Item{{Label: "bar"}, {Label: "foo (2 个模式)"}}
		if !reflect.DeepEqual(calls[1].items, wantSkills) {
			t.Fatalf("技能段条目 = %#v, 期望 %#v", calls[1].items, wantSkills)
		}
		wantModeOpts := selector.Options{Title: "skill 卸载", ListTitle: "请选择需要卸载 skill 的模式", Unit: "模式"}
		if calls[0].opts != wantModeOpts {
			t.Fatalf("模式段选项 = %#v, 期望 %#v", calls[0].opts, wantModeOpts)
		}
		wantSkillOpts := selector.Options{Title: "skill 删除", ListTitle: "请选择需要删除的 skill", Unit: "skill"}
		if calls[1].opts != wantSkillOpts {
			t.Fatalf("技能段选项 = %#v, 期望 %#v", calls[1].opts, wantSkillOpts)
		}
	})

	t.Run("候选说明取已装 frontmatter", func(t *testing.T) {
		e := newEnv(t)
		dir := e.writeMode(t, "demo")
		writeFile(t, filepath.Join(dir, "skills", "foo", "SKILL.md"))
		if err := os.WriteFile(filepath.Join(dir, "skills", "foo", "SKILL.md"), []byte("---\nname: foo\ndescription: \"说明\"\n---\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		got := withSelector(t, selectCall{indexes: []int{}})

		captureStdout(t, func() { runRemove([]string{"-m", "demo"}) })
		if calls := *got; len(calls) != 1 || calls[0].items[0].Description != "说明" {
			t.Fatalf("技能段条目 = %#v, 期望说明为「说明」", calls)
		}
	})
}
