package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"amode/internal/selector"
)

// repoTree 建一个预置仓库树，返回根路径；键为相对路径。
func repoTree(t *testing.T, content map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, data := range content {
		path := filepath.Join(root, rel)
		mkdir(t, filepath.Dir(path))
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// gitScript 是铺预置仓库树的 git 替身：记录参数，把 fixture 复制到最后一个位置参数。
const gitScript = `#!/bin/sh
printf '%s\n' "$@" > "$AMODE_GIT_ARGS"
printf 'prompt=%s\n' "$GIT_TERMINAL_PROMPT" >> "$AMODE_GIT_ARGS"
case "$1" in
ls-remote) exit 0;;
ls-files|rev-parse) exit 1;;
esac
dest=""
for arg in "$@"; do dest="$arg"; done
mkdir -p "$dest" && cp -RP "$AMODE_GIT_FIXTURE/." "$dest/"
`

// gitFailScript 是记录参数后失败的 git 替身。
const gitFailScript = `#!/bin/sh
printf '%s\n' "$@" > "$AMODE_GIT_ARGS"
echo "fatal: repository not found" >&2
exit 1
`

// writeFake 把脚本写成临时目录里的 git，返回 bin 目录与参数记录文件路径。
func writeFake(t *testing.T, script string) (string, string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, filepath.Join(t.TempDir(), "args")
}

// fakeGit 前置铺预置仓库树的 git 替身，返回参数记录文件路径。
func fakeGit(t *testing.T, fixture string) string {
	t.Helper()
	bin, args := writeFake(t, gitScript)
	t.Setenv("AMODE_GIT_FIXTURE", fixture)
	t.Setenv("AMODE_GIT_ARGS", args)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return args
}

// fakeGitFail 前置失败的 git 替身，返回参数记录文件路径。
func fakeGitFail(t *testing.T) string {
	t.Helper()
	bin, args := writeFake(t, gitFailScript)
	t.Setenv("AMODE_GIT_ARGS", args)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return args
}

// layout 记录目录内条目的相对路径、大小与权限位，忽略修改时间：写模式库必然改动上级目录 mtime。
func layout(t *testing.T, dir string) []string {
	t.Helper()
	var entries []string
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		entries = append(entries, fmt.Sprintf("%s %d %o", rel, info.Size(), info.Mode().Perm()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

// readLines 读回替身记录的行。
func readLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取记录失败: %v", err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestParseAddSkills(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want addSkillsOptions
		ok   bool
	}{
		{"位置参数在前", []string{"o/r", "--skill", "a", "-m", "x"}, addSkillsOptions{"o/r", []string{"a"}, []string{"x"}, false}, true},
		{"位置参数在后", []string{"--skill", "a", "-m", "x", "o/r"}, addSkillsOptions{"o/r", []string{"a"}, []string{"x"}, false}, true},
		{"可重复与内联", []string{"o/r", "--skill=a", "-m=x", "--force"}, addSkillsOptions{"o/r", []string{"a"}, []string{"x"}, true}, true},
		{"缺位置参数", []string{"--skill", "a"}, addSkillsOptions{}, false},
		{"多余位置参数", []string{"o/r", "p/q"}, addSkillsOptions{}, false},
		{"未知 flag", []string{"o/r", "-x"}, addSkillsOptions{}, false},
		{"缺 flag 值", []string{"o/r", "--skill"}, addSkillsOptions{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := parseAddSkills(tt.args)
			if ok != tt.ok || (ok && !reflect.DeepEqual(got, tt.want)) {
				t.Fatalf("parseAddSkills(%q) = %#v, %v, 期望 %#v, %v", tt.args, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestSpin(t *testing.T) {
	var out bytes.Buffer
	want := errors.New("boom")
	if err := spin(&out, "拉取", func() error { return want }); !errors.Is(err, want) {
		t.Fatalf("spin = %v, 期望原样返回", err)
	}
	s := out.String()
	if !strings.HasPrefix(s, "\r⠋ 拉取") || !strings.HasSuffix(s, "\r\033[K") {
		t.Fatalf("输出 = %q, 期望首帧与清行", s)
	}
}

func TestAddSkills(t *testing.T) {
	t.Run("单技能单模式", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "work", "MODE.md")
		fixture := repoTree(t, map[string]string{
			"skills/demo/SKILL.md":       "---\nname: demo\ndescription: \"演示\"\n---\n",
			"skills/demo/scripts/run.sh": "#!/bin/sh\n",
		})
		argsFile := fakeGit(t, fixture)
		work := t.TempDir()
		mkdir(t, filepath.Join(work, ".agents", "skills"))

		stdout, stderr, code := e.run(t, work, "add", "skills", "o/r", "--skill", "demo", "-m", "work")
		if code != 0 || stderr != "" || stdout != "已安装 demo 到 work\n" {
			t.Fatalf("add = %q, %q, %d", stdout, stderr, code)
		}
		target := filepath.Join(modeDir, "skills", "demo")
		for _, rel := range []string{"SKILL.md", "scripts/run.sh"} {
			if _, err := os.Stat(filepath.Join(target, rel)); err != nil {
				t.Fatalf("未落地 %s: %v", rel, err)
			}
		}
		lines := readLines(t, argsFile)
		want := []string{"clone", "--depth", "1", "--", "https://github.com/o/r.git"}
		if len(lines) != 7 || !reflect.DeepEqual(lines[:5], want) || filepath.Base(lines[5]) != "repo" || lines[6] != "prompt=0" {
			t.Fatalf("git 参数 = %q, 期望 %q 开头与 prompt=0 结尾", lines, want)
		}

		if _, _, code := e.run(t, work, "apply", "work"); code != 0 {
			t.Fatalf("apply 退出码 = %d", code)
		}
		afterApply := snapshot(t, work)
		stdout, stderr, code = e.run(t, work, "status")
		wantStatus := "模式：work\n提示词：" + filepath.Join(modeDir, "MODE.md") + "\n技能：demo\nMCP：无\n状态：一致\n"
		if code != 0 || stderr != "" || stdout != wantStatus {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, wantStatus)
		}

		if after := snapshot(t, work); !reflect.DeepEqual(afterApply, after) {
			t.Fatalf("工作目录被修改：%v → %v", afterApply, after)
		}
	})

	t.Run("多技能多模式", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "a", "MODE.md")
		e.writeMode(t, "b", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{
			"skills/one/SKILL.md": "x",
			"skills/two/SKILL.md": "x",
		}))

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "one", "--skill", "two", "-m", "a", "-m", "b")
		want := "已安装 one 到 a\n已安装 one 到 b\n已安装 two 到 a\n已安装 two 到 b\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("add = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
		for _, mode := range []string{"a", "b"} {
			for _, skill := range []string{"one", "two"} {
				if _, err := os.Stat(e.path("modes", mode, "skills", skill, "SKILL.md")); err != nil {
					t.Fatalf("%s/%s 未落地: %v", mode, skill, err)
				}
			}
		}
	})

	t.Run("重复 flag 去重", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "a", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{"skills/one/SKILL.md": "x"}))

		stdout, _, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "one", "--skill", "one", "-m", "a", "-m", "a")
		if code != 0 || stdout != "已安装 one 到 a\n" {
			t.Fatalf("add = %q, %d", stdout, code)
		}
	})

	t.Run("跳过与强制覆盖", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{"skills/demo/SKILL.md": "new"}))
		work := t.TempDir()

		if _, _, code := e.run(t, work, "add", "skills", "o/r", "--skill", "demo", "-m", "work"); code != 0 {
			t.Fatalf("首次 add 退出码 = %d", code)
		}
		stdout, stderr, code := e.run(t, work, "add", "skills", "o/r", "--skill", "demo", "-m", "work")
		if code != 0 || stderr != "" || stdout != "跳过 demo 到 work（已存在，--force 覆盖）\n" {
			t.Fatalf("二次 add = %q, %q, %d", stdout, stderr, code)
		}
		data, err := os.ReadFile(e.path("modes", "work", "skills", "demo", "SKILL.md"))
		if err != nil || string(data) != "new" {
			t.Fatalf("内容 = %q, %v", data, err)
		}

		stdout, _, code = e.run(t, work, "add", "skills", "o/r", "--skill", "demo", "-m", "work", "--force")
		if code != 0 || stdout != "已安装 demo 到 work\n" {
			t.Fatalf("--force add = %q, %d", stdout, code)
		}
		if _, err := os.Stat(e.path("modes", "work", ".amode-backup")); !os.IsNotExist(err) {
			t.Fatalf("备份残留: %v", err)
		}
	})

	t.Run("失败回滚", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "a", "MODE.md")
		e.writeMode(t, "b", "MODE.md")
		fixture := repoTree(t, map[string]string{
			"skills/one/SKILL.md": "x",
			"skills/two/SKILL.md": "x",
		})
		if err := os.Symlink("missing", filepath.Join(fixture, "skills", "two", "broken")); err != nil {
			t.Fatal(err)
		}
		fakeGit(t, fixture)
		before := layout(t, e.path("modes"))

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "one", "--skill", "two", "-m", "a", "-m", "b")
		if code != 1 || stdout != "" {
			t.Fatalf("add = %q, %d, 期望退出码 1", stdout, code)
		}
		for _, want := range []string{"安装 two 到 a 失败", "已回滚"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("残留备份", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		writeFile(t, e.path("modes", "work", ".amode-backup", "demo", "SKILL.md"))
		argsFile := fakeGit(t, repoTree(t, map[string]string{"skills/demo/SKILL.md": "x"}))
		before := layout(t, e.path("modes"))

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "demo", "-m", "work")
		if code != 1 || stdout != "" {
			t.Fatalf("add = %q, %d, 期望退出码 1", stdout, code)
		}
		if !strings.Contains(stderr, e.path("modes", "work", ".amode-backup")) || !strings.Contains(stderr, "未完成的安装备份") {
			t.Fatalf("stderr = %q", stderr)
		}
		if started(t, argsFile) {
			t.Fatal("git 被调用")
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("来源非法", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{"skills/demo/SKILL.md": "x"}))

		for _, repo := range []string{"https://example.com/o/r", "./local", "git@github.com:o/r"} {
			stdout, stderr, code := e.run(t, t.TempDir(), "add", "skills", repo, "--skill", "demo", "-m", "work")
			if code != 1 || stdout != "" {
				t.Fatalf("add %q = %q, %q, %d", repo, stdout, stderr, code)
			}
			for _, want := range []string{"owner/repo", "http(s)://github.com/...", "http(s)://gitlab.com/..."} {
				if !strings.Contains(stderr, want) {
					t.Fatalf("add %q stderr = %q, 期望含 %q", repo, stderr, want)
				}
			}
		}
	})

	t.Run("完整仓库地址", func(t *testing.T) {
		for _, tt := range []struct{ repo, clone string }{
			{"https://gitlab.com/group/sub/project/", "https://gitlab.com/group/sub/project.git"},
			{"http://github.com/o/r.git", "http://github.com/o/r.git"},
		} {
			e := newEnv(t)
			e.writeMode(t, "work", "MODE.md")
			argsFile := fakeGit(t, repoTree(t, map[string]string{"skills/demo/SKILL.md": "---\nname: demo\n---\n"}))

			stdout, stderr, code := e.run(t, t.TempDir(), "add", "skills", tt.repo, "--skill", "demo", "-m", "work")
			if code != 0 || stderr != "" || stdout != "已安装 demo 到 work\n" {
				t.Fatalf("add %q = %q, %q, %d", tt.repo, stdout, stderr, code)
			}
			lines := readLines(t, argsFile)
			if len(lines) != 7 || lines[0] != "clone" || lines[4] != tt.clone {
				t.Fatalf("add %q git 参数 = %q, 期望克隆 %q", tt.repo, lines, tt.clone)
			}
		}
	})

	t.Run("错误展示用户输入原文", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{"README.md": "x"}))
		repo := "https://github.com/o/empty/"

		_, stderr, code := e.run(t, t.TempDir(), "add", "skills", repo, "--skill", "demo", "-m", "work")
		if code != 1 || !strings.Contains(stderr, repo) || !strings.Contains(stderr, "没有技能") {
			t.Fatalf("add = %q, %d, 期望错误含原文 %q", stderr, code, repo)
		}
	})

	t.Run("零命中", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{"skills/demo/SKILL.md": "x"}))

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "nope", "-m", "work")
		if code != 1 || stdout != "" {
			t.Fatalf("add = %q, %d, 期望退出码 1", stdout, code)
		}
		for _, want := range []string{"nope", "可选", "demo"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
	})

	t.Run("多命中", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{
			"a/demo/SKILL.md": "x",
			"b/demo/SKILL.md": "x",
		}))

		_, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "demo", "-m", "work")
		if code != 1 {
			t.Fatalf("add 退出码 = %d, 期望 1", code)
		}
		for _, want := range []string{"多个候选", "a/demo", "b/demo"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
	})

	t.Run("落地名与传值不一致", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{"skills/gamma/SKILL.md": "---\nname: gamma-x\n---\n"}))

		_, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "gamma", "-m", "work")
		if code != 1 || !strings.Contains(stderr, "不一致") {
			t.Fatalf("add = %q, %d, 期望不一致报错", stderr, code)
		}
	})

	t.Run("落地名非法", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{"skills/demo/SKILL.md": "---\nname: a/b\n---\n"}))

		_, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "demo", "-m", "work")
		if code != 1 || !strings.Contains(stderr, "非法") {
			t.Fatalf("add = %q, %d, 期望落地名非法", stderr, code)
		}
	})

	t.Run("缺 git", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		t.Setenv("PATH", t.TempDir())

		_, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "demo", "-m", "work")
		if code != 1 || !strings.Contains(stderr, "git") {
			t.Fatalf("add = %q, %d, 期望缺 git 报错", stderr, code)
		}
	})

	t.Run("克隆失败", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGitFail(t)
		before := layout(t, e.path("modes"))

		_, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "demo", "-m", "work")
		if code != 1 || !strings.Contains(stderr, "git clone 失败") || !strings.Contains(stderr, "repository not found") {
			t.Fatalf("add = %q, %d", stderr, code)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("目标模式不存在", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{"skills/demo/SKILL.md": "x"}))

		_, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "demo", "-m", "ghost")
		if code != 1 || !strings.Contains(stderr, "amode list") {
			t.Fatalf("add = %q, %d, 期望提示 amode list", stderr, code)
		}
	})

	t.Run("模式库为空", func(t *testing.T) {
		e := newEnv(t)
		fakeGit(t, repoTree(t, map[string]string{"skills/demo/SKILL.md": "x"}))

		_, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "demo", "-m", "work")
		if code != 1 || !strings.Contains(stderr, "模式库为空") {
			t.Fatalf("add = %q, %d, 期望模式库为空", stderr, code)
		}
	})

	t.Run("非 TTY 缺 -m", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		argsFile := fakeGit(t, repoTree(t, map[string]string{
			"skills/demo/SKILL.md": "x",
			"skills/two/SKILL.md":  "x",
		}))

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "--skill", "demo")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "-m") || !strings.Contains(stderr, "终端") {
			t.Fatalf("add = %q, %q, %d", stdout, stderr, code)
		}
		if started(t, argsFile) {
			t.Fatal("模式段无法交互时不应先克隆")
		}
	})

	t.Run("非 TTY 缺 --skill", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		argsFile := fakeGit(t, repoTree(t, map[string]string{
			"skills/demo/SKILL.md": "x",
			"skills/two/SKILL.md":  "x",
		}))

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "-m", "work")
		if code != 1 || stdout != "" || !strings.Contains(stderr, "--skill") || !strings.Contains(stderr, "终端") {
			t.Fatalf("add = %q, %q, %d", stdout, stderr, code)
		}
		if !started(t, argsFile) {
			t.Fatal("候选数只有克隆后才知道")
		}
	})

	t.Run("候选唯一时跳过技能段", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{"skills/demo/SKILL.md": "x"}))

		stdout, stderr, code := e.run(t, t.TempDir(), "add", "skills", "o/r", "-m", "work")
		if code != 0 || stderr != "" || stdout != "已安装 demo 到 work\n" {
			t.Fatalf("add = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("临时目录清理", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fixture := repoTree(t, map[string]string{"skills/demo/SKILL.md": "x"})
		work := t.TempDir()
		scratch := t.TempDir()
		failBin, failArgs := writeFake(t, gitFailScript)
		fakeGit(t, fixture)
		// 替身与目录都已建好，此时改 TMPDIR 才能只统计 amode 的临时目录。
		t.Setenv("TMPDIR", scratch)

		for range 2 {
			if _, stderr, code := e.run(t, work, "add", "skills", "o/r", "--skill", "demo", "-m", "work"); code != 0 {
				t.Fatalf("add = %q, %d", stderr, code)
			}
			if entries := snapshot(t, scratch); len(entries) != 1 {
				t.Fatalf("临时目录残留：%v", entries)
			}
		}

		t.Setenv("AMODE_GIT_ARGS", failArgs)
		t.Setenv("PATH", failBin+string(os.PathListSeparator)+os.Getenv("PATH"))
		if _, _, code := e.run(t, work, "add", "skills", "o/r", "--skill", "demo", "-m", "work"); code != 1 {
			t.Fatalf("克隆失败退出码 = %d", code)
		}
		if entries := snapshot(t, scratch); len(entries) != 1 {
			t.Fatalf("失败后临时目录残留：%v", entries)
		}
	})
}

// selectRecord 是一次选择器调用收到的条目与选项。
type selectRecord struct {
	items []selector.Item
	opts  selector.Options
}

// selectCall 是一次选择器调用：返回的序号、按条目选取的函数或错误。
type selectCall struct {
	indexes []int
	pick    func([]selector.Item) []int
	err     error
}

// withSelector 让 TTY 判定恒真、选择器按 calls 顺序返回，返回每次收到的条目与选项。
func withSelector(t *testing.T, calls ...selectCall) *[]selectRecord {
	t.Helper()
	got := new([]selectRecord)
	prevTTY, prevSelect := stdinIsTTY, selectItems
	stdinIsTTY = func() bool { return true }
	selectItems = func(items []selector.Item, opts selector.Options) ([]int, error) {
		*got = append(*got, selectRecord{items: items, opts: opts})
		if len(*got) > len(calls) {
			t.Fatalf("选择器被调用 %d 次，期望 %d 次", len(*got), len(calls))
		}
		call := calls[len(*got)-1]
		if call.pick != nil {
			return call.pick(items), call.err
		}
		return call.indexes, call.err
	}
	t.Cleanup(func() { stdinIsTTY, selectItems = prevTTY, prevSelect })
	return got
}

// captureStdout 在 fn 运行期间把 os.Stdout 重定向到管道，返回写出的内容。
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	return capture(t, &os.Stdout, fn)
}

// captureStderr 在 fn 运行期间把 os.Stderr 重定向到管道，返回写出的内容。
func captureStderr(t *testing.T, fn func()) string {
	t.Helper()
	return capture(t, &os.Stderr, fn)
}

// capture 在 fn 运行期间把 *stream 重定向到管道，返回写出的内容。
func capture(t *testing.T, stream **os.File, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	prev := *stream
	*stream = w
	defer func() { *stream = prev }()
	fn()
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// twoSkills 是含两个技能的预置仓库树。
func twoSkills() map[string]string {
	return map[string]string{
		"skills/demo/SKILL.md": "---\nname: demo\ndescription: \"演示技能\"\n---\n",
		"skills/tdd/SKILL.md":  "---\nname: tdd\ndescription: \"测试驱动\"\n---\n",
	}
}

// labels 取出一次选择器调用收到的标签。
func labels(items []selector.Item) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.Label
	}
	return out
}

func TestAddSkillsInteractive(t *testing.T) {
	t.Run("技能段取消", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, twoSkills()))
		scratch := t.TempDir()
		t.Setenv("TMPDIR", scratch)
		withSelector(t, selectCall{err: selector.ErrCancelled})
		before := layout(t, e.path("modes"))

		var code int
		out := captureStdout(t, func() { code = runAddSkills([]string{"o/r"}) })
		if code != 0 || out != "已取消\n" {
			t.Fatalf("runAddSkills = %q, %d, 期望 已取消 与退出码 0", out, code)
		}
		if entries := snapshot(t, scratch); len(entries) != 1 {
			t.Fatalf("临时目录残留：%v", entries)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("模式段取消", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, twoSkills()))
		scratch := t.TempDir()
		t.Setenv("TMPDIR", scratch)
		withSelector(t, selectCall{err: selector.ErrCancelled})
		before := layout(t, e.path("modes"))

		var code int
		out := captureStdout(t, func() { code = runAddSkills([]string{"o/r", "--skill", "demo"}) })
		if code != 0 || out != "已取消\n" {
			t.Fatalf("runAddSkills = %q, %d, 期望 已取消 与退出码 0", out, code)
		}
		if entries := snapshot(t, scratch); len(entries) != 1 {
			t.Fatalf("临时目录残留：%v", entries)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("未勾选", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, twoSkills()))
		before := layout(t, e.path("modes"))

		withSelector(t, selectCall{indexes: []int{}})
		var code int
		out := captureStdout(t, func() { code = runAddSkills([]string{"o/r"}) })
		if code != 0 || out != "未选择任何 skill\n" {
			t.Fatalf("runAddSkills = %q, %d, 期望未选择任何 skill", out, code)
		}

		withSelector(t, selectCall{indexes: []int{}})
		out = captureStdout(t, func() { code = runAddSkills([]string{"o/r", "--skill", "demo"}) })
		if code != 0 || out != "未选择任何模式\n" {
			t.Fatalf("runAddSkills = %q, %d, 期望未选择任何模式", out, code)
		}
		if after := layout(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%v → %v", before, after)
		}
	})

	t.Run("两段选择后落地", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "a", "MODE.md")
		e.writeMode(t, "b", "MODE.md")
		fakeGit(t, repoTree(t, twoSkills()))
		got := withSelector(t, selectCall{indexes: []int{1}}, selectCall{indexes: []int{0, 1}})

		var code int
		out := captureStdout(t, func() { code = runAddSkills([]string{"o/r"}) })
		if code != 0 || out != "已安装 tdd 到 a\n已安装 tdd 到 b\n" {
			t.Fatalf("runAddSkills = %q, %d", out, code)
		}
		calls := *got
		if len(calls) != 2 {
			t.Fatalf("选择器调用 %d 次，期望 2 次", len(calls))
		}
		wantSkills := []selector.Item{
			{Label: "demo", Description: "演示技能", Group: "Skills"},
			{Label: "tdd", Description: "测试驱动", Group: "Skills"},
		}
		if !reflect.DeepEqual(calls[0].items, wantSkills) {
			t.Fatalf("技能段条目 = %#v, 期望 %#v", calls[0].items, wantSkills)
		}
		wantModes := []selector.Item{{Label: "a"}, {Label: "b"}}
		if !reflect.DeepEqual(calls[1].items, wantModes) {
			t.Fatalf("模式段条目 = %#v, 期望 %#v", calls[1].items, wantModes)
		}
		wantSkillOpts := selector.Options{Title: "o/r", ListTitle: "请选择需要的 skill", Unit: "skill"}
		if calls[0].opts != wantSkillOpts {
			t.Fatalf("技能段选项 = %#v, 期望 %#v", calls[0].opts, wantSkillOpts)
		}
		wantModeOpts := selector.Options{Title: "skill 安装到模式库", ListTitle: "请选择需要安装到的模式", Unit: "模式"}
		if calls[1].opts != wantModeOpts {
			t.Fatalf("模式段选项 = %#v, 期望 %#v", calls[1].opts, wantModeOpts)
		}
		if _, err := os.Stat(e.path("modes", "a", "skills", "tdd", "SKILL.md")); err != nil {
			t.Fatalf("技能未落地：%v", err)
		}
		if _, err := os.Stat(e.path("modes", "a", "skills", "demo")); !os.IsNotExist(err) {
			t.Fatalf("未勾选的技能被写入：%v", err)
		}
	})

	t.Run("重名标签补路径", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "work", "MODE.md")
		fakeGit(t, repoTree(t, map[string]string{
			"a/demo/SKILL.md": "---\nname: demo\n---\n",
			"b/demo/SKILL.md": "---\nname: demo\n---\n",
		}))
		got := withSelector(t, selectCall{indexes: []int{0}}, selectCall{indexes: []int{0}})

		var code int
		out := captureStdout(t, func() { code = runAddSkills([]string{"o/r"}) })
		if code != 0 || out != "已安装 demo 到 work\n" {
			t.Fatalf("runAddSkills = %q, %d", out, code)
		}
		want := []string{"demo (a/demo)", "demo (b/demo)"}
		if gotLabels := labels((*got)[0].items); !reflect.DeepEqual(gotLabels, want) {
			t.Fatalf("标签 = %q, 期望 %q", gotLabels, want)
		}
		data, err := os.ReadFile(e.path("modes", "work", "skills", "demo", "SKILL.md"))
		if err != nil || !strings.Contains(string(data), "name: demo") {
			t.Fatalf("落地内容 = %q, %v", data, err)
		}
	})
}
