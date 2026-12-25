package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"amode/internal/projwrite"
)

var amodeBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "amode-bin")
	if err != nil {
		panic(err)
	}
	amodeBin = filepath.Join(dir, "amode")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", amodeBin, ".").CombinedOutput(); err != nil {
		os.RemoveAll(dir)
		panic(fmt.Sprintf("%v: %s", err, out))
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// env 是一个隔离的 HOME；amode 的全局状态都写在它下面。
type env struct{ home string }

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{home: t.TempDir()}
	t.Setenv("HOME", e.home)
	return e
}

// path 拼接 <home>/.amode 下的路径。
func (e *env) path(parts ...string) string {
	return filepath.Join(append([]string{e.home, ".amode"}, parts...)...)
}

// writeMode 建立模式目录；files 是相对模式目录的文件路径。
func (e *env) writeMode(t *testing.T, name string, files ...string) string {
	t.Helper()
	dir := e.path("modes", name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		path := filepath.Join(dir, file)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// run 在 dir 下执行 amode 二进制。
func (e *env) run(t *testing.T, dir string, args ...string) (string, string, int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, amodeBin, args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	code := 0
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			t.Fatalf("运行 amode %v 超时", args)
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("运行 amode: %v", err)
		}
		code = exit.ExitCode()
	}
	return stdout.String(), stderr.String(), code
}

// bindings 读回绑定记录；缺文件返回空 map。
func (e *env) bindings(t *testing.T) map[string]string {
	t.Helper()
	data, err := os.ReadFile(e.path("bindings.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}
	}
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("解析 bindings.json: %v", err)
	}
	return m
}

// writeBindings 预置绑定记录。
func (e *env) writeBindings(t *testing.T, m map[string]string) {
	t.Helper()
	if err := os.MkdirAll(e.path(), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.path("bindings.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// snapshot 记录目录内条目的相对路径、大小、权限位、修改时间与普通文件内容摘要。
func snapshot(t *testing.T, dir string) []string {
	t.Helper()
	var entries []string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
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
		digest := ""
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum := sha256.Sum256(data)
			digest = hex.EncodeToString(sum[:])
		}
		entries = append(entries, fmt.Sprintf("%s %d %o %d %s", rel, info.Size(), info.Mode().Perm(), info.ModTime().UnixNano(), digest))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestParseCommand(t *testing.T) {
	tests := []struct {
		name string
		args []string
		cmd  string
		rest []string
		ok   bool
	}{
		{"remove 子命令", []string{"remove", "-m", "demo"}, "remove", []string{"-m", "demo"}, true},
		{"del 子命令", []string{"del", "demo", "--yes"}, "del", []string{"demo", "--yes"}, true},
		{"普通子命令", []string{"apply", "demo"}, "apply", []string{"demo"}, true},
		{"两段命令", []string{"add", "skills", "o/r", "-m", "work"}, "add skills", []string{"o/r", "-m", "work"}, true},
		{"add mcp 两段", []string{"add", "mcp", "fs", "--", "echo"}, "add mcp", []string{"fs", "--", "echo"}, true},
		{"add mcp 无剩余参数", []string{"add", "mcp"}, "add mcp", []string{}, true},
		{"旧 add 无别名", []string{"add", "o/r"}, "", nil, false},
		{"add 未知子命令", []string{"add", "bogus"}, "", nil, false},
		{"两段命令无剩余参数", []string{"add", "skills"}, "add skills", []string{}, true},
		{"无参数", nil, "", nil, false},
		{"未知子命令", []string{"bogus"}, "", nil, false},
		{"pi 已移除", []string{"pi", "--model", "x"}, "", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd, rest, ok := parseCommand(tt.args)
			if cmd != tt.cmd || ok != tt.ok || !reflect.DeepEqual(rest, tt.rest) {
				t.Fatalf("parseCommand(%q) = %q, %q, %v", tt.args, cmd, rest, ok)
			}
		})
	}
}

func TestUsage(t *testing.T) {
	e := newEnv(t)
	tests := []struct {
		name string
		args []string
	}{
		{"无子命令", nil},
		{"未知子命令", []string{"bogus"}},
		{"pi 已移除", []string{"pi"}},
		{"apply 缺参数", []string{"apply"}},
		{"add 缺子命令", []string{"add"}},
		{"add 旧形态", []string{"add", "o/r"}},
		{"add 未知子命令", []string{"add", "bogus"}},
		{"add skills 缺位置参数", []string{"add", "skills", "--skill", "demo", "-m", "work"}},
		{"add skills 仅缺仓库", []string{"add", "skills"}},
		{"add mcp 缺参数", []string{"add", "mcp"}},
		{"add mcp 缺传输方式", []string{"add", "mcp", "fs"}},
		{"add mcp 不匹配选项", []string{"add", "mcp", "fs", "--url", "u", "--env", "K=V"}},
		{"remove 位置参数", []string{"remove", "demo"}},
		{"del 缺参数", []string{"del"}},
		{"del 多参数", []string{"del", "a", "b"}},
		{"del 未知 flag", []string{"del", "demo", "--force"}},
		{"init 缺参数", []string{"init"}},
		{"init 多参数", []string{"init", "a", "b"}},
		{"init 未知 flag", []string{"init", "-x"}},
		{"init force 无 from", []string{"init", "demo", "--force"}},
		{"init from 缺模式名", []string{"init", "--from", "/tmp"}},
		{"init from 缺值", []string{"init", "demo", "--from"}},
		{"init 重复 from", []string{"init", "demo", "--from", "a", "--from", "b"}},
		{"apply 多参数", []string{"apply", "a", "b"}},
		{"clean 多余参数", []string{"clean", "a", "b"}},
		{"status 带参数", []string{"status", "x"}},
		{"info 缺参数", []string{"info"}},
		{"info 多参数", []string{"info", "a", "b"}},
		{"list 带参数", []string{"list", "x"}},
		{"clean 未知 flag", []string{"clean", "-x"}},
		{"version 带参数", []string{"version", "x"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, stderr, code := e.run(t, t.TempDir(), tt.args...)
			if code != 1 {
				t.Fatalf("退出码 = %d, 期望 1", code)
			}
			if !strings.Contains(stderr, "用法：") {
				t.Fatalf("stderr = %q, 期望含用法", stderr)
			}
			if strings.Contains(stderr, "amode pi") {
				t.Fatalf("usage 仍含 amode pi：%q", stderr)
			}
			for _, want := range []string{"amode init <模式名> [--from <项目路径>] [--force]", "amode info <模式名>", "amode remove", "amode del <模式名> [--yes]", "amode add skills <owner/repo|仓库URL>", "amode add mcp <名称>", "amode add mcp --from <文件>"} {
				if !strings.Contains(stderr, want) {
					t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
				}
			}
			if strings.Contains(stderr, "amode add <owner/repo>") {
				t.Fatalf("usage 仍含旧 amode add：%q", stderr)
			}
		})
	}
}

func TestVersion(t *testing.T) {
	e := newEnv(t)
	stdout, stderr, code := e.run(t, t.TempDir(), "version")
	if code != 0 || stderr != "" || stdout != version+"\n" {
		t.Fatalf("version = %q, %q, %d", stdout, stderr, code)
	}
}

func TestInit(t *testing.T) {
	t.Run("创建骨架", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		before := snapshot(t, work)

		stdout, stderr, code := e.run(t, work, "init", "demo")
		if code != 0 || stdout != "已创建模式 demo\n" || stderr != "" {
			t.Fatalf("init = %q, %q, %d", stdout, stderr, code)
		}
		dir := e.path("modes", "demo")
		for _, path := range []string{dir, filepath.Join(dir, "skills"), filepath.Join(dir, "MODE.md")} {
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("未创建 %s: %v", path, err)
			}
		}
		info, err := os.Stat(filepath.Join(dir, "MODE.md"))
		if err != nil || info.Size() != 0 {
			t.Fatalf("提示词 = %v, %v, 期望空文件", info, err)
		}
		if _, err := os.Stat(e.path("bindings.json")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("不应写绑定记录: %v", err)
		}
		if after := snapshot(t, work); !reflect.DeepEqual(before, after) {
			t.Fatalf("工作目录被修改：%v → %v", before, after)
		}
	})

	t.Run("list 与 apply 立即可见", func(t *testing.T) {
		e := newEnv(t)
		work := t.TempDir()
		e.run(t, work, "init", "demo")

		stdout, stderr, code := e.run(t, work, "list")
		if code != 0 || stdout != "demo\n" || stderr != "" {
			t.Fatalf("list = %q, %q, %d", stdout, stderr, code)
		}

		stdout, stderr, code = e.run(t, work, "apply", "demo")
		if code != 0 || stdout != "已绑定 demo\n" || stderr != "" {
			t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
		}

		stdout, stderr, code = e.run(t, work, "status")
		want := "模式：demo\n提示词：" + e.path("modes", "demo", "MODE.md") + "\n技能：无\nMCP：无\n状态：一致\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("模式库缺失时创建", func(t *testing.T) {
		e := newEnv(t)

		if _, _, code := e.run(t, t.TempDir(), "init", "demo"); code != 0 {
			t.Fatalf("init 退出码 = %d", code)
		}
		for _, path := range []string{e.path(), e.path("modes")} {
			info, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o700 {
				t.Fatalf("%s 权限 = %o, 期望 700", path, info.Mode().Perm())
			}
		}
	})

	t.Run("重复初始化", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md", "skills/demo-skill/SKILL.md")
		before := snapshot(t, e.path("modes"))

		stdout, stderr, code := e.run(t, t.TempDir(), "init", "demo")
		if code != 1 || stdout != "" {
			t.Fatalf("init = %q, %d, 期望空输出与退出码 1", stdout, code)
		}
		if !strings.Contains(stderr, "已存在") {
			t.Fatalf("stderr = %q, 期望含已存在", stderr)
		}
		if after := snapshot(t, e.path("modes")); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被修改：%v → %v", before, after)
		}
	})

	t.Run("非法模式名", func(t *testing.T) {
		e := newEnv(t)
		for _, name := range []string{"", ".", "..", "a/b"} {
			stdout, stderr, code := e.run(t, t.TempDir(), "init", name)
			if code != 1 || stdout != "" {
				t.Fatalf("init %q = %q, %d, 期望空输出与退出码 1", name, stdout, code)
			}
			if !strings.Contains(stderr, "模式名") || !strings.Contains(stderr, "非法") {
				t.Fatalf("init %q stderr = %q, 期望含模式名与非法", name, stderr)
			}
		}
		if _, err := os.Stat(e.path("modes")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("非法模式名创建了模式库: %v", err)
		}
	})
}

func TestClean(t *testing.T) {
	t.Run("目录删除后清残留", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo")
		root := t.TempDir()
		work := filepath.Join(root, "gone")
		if err := os.MkdirAll(work, 0o700); err != nil {
			t.Fatal(err)
		}
		e.run(t, work, "apply", "demo")
		if err := os.RemoveAll(work); err != nil {
			t.Fatal(err)
		}

		stdout, _, code := e.run(t, root, "clean", work)
		if code != 0 || stdout != "已解绑 demo\n" {
			t.Fatalf("clean = %q, %d", stdout, code)
		}
		if got := e.bindings(t); len(got) != 0 {
			t.Fatalf("bindings = %#v, 期望为空", got)
		}
	})

	t.Run("符号链接两种形态", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo")
		real := t.TempDir()
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(real, link); err != nil {
			t.Fatal(err)
		}
		e.run(t, real, "apply", "demo")

		stdout, _, code := e.run(t, t.TempDir(), "clean", link)
		if code != 0 || stdout != "已解绑 demo\n" {
			t.Fatalf("clean = %q, %d", stdout, code)
		}
	})

	t.Run("双键命中逐个输出", func(t *testing.T) {
		e := newEnv(t)
		base, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		real := filepath.Join(base, "real")
		if err := os.Mkdir(real, 0o700); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(base, "link")
		if err := os.Symlink(real, link); err != nil {
			t.Fatal(err)
		}
		e.writeBindings(t, map[string]string{link: "alpha", real: "beta"})

		stdout, stderr, code := e.run(t, base, "clean", link)
		if code != 0 || stderr != "" || stdout != "已解绑 alpha\n已解绑 beta\n当前目录无写入内容\n" {
			t.Fatalf("clean = %q, %q, %d", stdout, stderr, code)
		}
		if got := e.bindings(t); len(got) != 0 {
			t.Fatalf("bindings = %#v, 期望为空", got)
		}
	})

	t.Run("双键同模式只输出一次", func(t *testing.T) {
		e := newEnv(t)
		base, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		real := filepath.Join(base, "real")
		if err := os.Mkdir(real, 0o700); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(base, "link")
		if err := os.Symlink(real, link); err != nil {
			t.Fatal(err)
		}
		e.writeBindings(t, map[string]string{link: "alpha", real: "alpha"})

		stdout, _, code := e.run(t, base, "clean", link)
		if code != 0 || stdout != "已解绑 alpha\n当前目录无写入内容\n" {
			t.Fatalf("clean = %q, %d", stdout, code)
		}
	})

	t.Run("不删除模式资源", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md", "skills/demo-skill/SKILL.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")

		if _, _, code := e.run(t, work, "clean"); code != 0 {
			t.Fatalf("clean 退出码 = %d", code)
		}
		for _, name := range []string{"MODE.md", "skills/demo-skill/SKILL.md"} {
			if _, err := os.Stat(filepath.Join(modeDir, name)); err != nil {
				t.Fatalf("模式资源被删除: %v", err)
			}
		}
	})
}

func TestList(t *testing.T) {
	t.Run("按字节序逐行", func(t *testing.T) {
		e := newEnv(t)
		for _, name := range []string{"coding", "Zeta", "alpha"} {
			e.writeMode(t, name)
		}

		stdout, stderr, code := e.run(t, t.TempDir(), "list")
		if code != 0 || stderr != "" {
			t.Fatalf("list = %q, %d", stderr, code)
		}
		if want := "Zeta\nalpha\ncoding\n"; stdout != want {
			t.Fatalf("list = %q, 期望 %q", stdout, want)
		}
	})

	t.Run("空模式库", func(t *testing.T) {
		e := newEnv(t)

		stdout, stderr, code := e.run(t, t.TempDir(), "list")
		if code != 0 || stdout != "" || stderr != "" {
			t.Fatalf("list = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("非法模式仍列出", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "broken", "foo.txt")
		e.writeMode(t, "demo")

		stdout, _, code := e.run(t, t.TempDir(), "list")
		if code != 0 || stdout != "broken\ndemo\n" {
			t.Fatalf("list = %q, %d", stdout, code)
		}
	})

	t.Run("符号链接目录", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "real")
		if err := os.Symlink(modeDir, e.path("modes", "linked")); err != nil {
			t.Fatal(err)
		}

		stdout, stderr, code := e.run(t, t.TempDir(), "list")
		if code != 0 || stderr != "" {
			t.Fatalf("list = %q, %d", stderr, code)
		}
		if want := "linked\nreal\n"; stdout != want {
			t.Fatalf("list = %q, 期望 %q", stdout, want)
		}
	})
}

func TestStatus(t *testing.T) {
	t.Run("提示词与技能", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md", "skills/tdd/SKILL.md", "skills/review/SKILL.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")

		stdout, stderr, code := e.run(t, work, "status")
		if code != 0 || stderr != "" {
			t.Fatalf("status = %q, %d", stderr, code)
		}
		want := "模式：demo\n" +
			"提示词：" + e.path("modes", "demo", "MODE.md") + "\n" +
			"技能：review, tdd\n" +
			"MCP：无\n" +
			"状态：一致\n"
		if stdout != want {
			t.Fatalf("status = %q, 期望 %q", stdout, want)
		}
		if strings.Contains(stdout, "\x1b") {
			t.Fatalf("status 含 ANSI 转义: %q", stdout)
		}
	})

	t.Run("无提示词", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/tdd/SKILL.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n提示词：无\n技能：tdd\nMCP：无\n状态：一致\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("无技能", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n提示词：" + e.path("modes", "demo", "MODE.md") + "\n技能：无\nMCP：无\n状态：一致\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("未绑定", func(t *testing.T) {
		e := newEnv(t)

		stdout, stderr, code := e.run(t, t.TempDir(), "status")
		if code != 0 || stdout != "未绑定模式\n" || stderr != "" {
			t.Fatalf("status = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("模式目录不存在", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		if err := os.RemoveAll(modeDir); err != nil {
			t.Fatal(err)
		}

		stdout, _, code := e.run(t, work, "status")
		want := "模式：demo\n⚠ 模式目录不存在，可 amode clean 解绑\n"
		if code != 0 || stdout != want {
			t.Fatalf("status = %q, %d, 期望 %q", stdout, code, want)
		}
	})

	t.Run("技能不是目录", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md", "skills")
		work := t.TempDir()
		key, err := filepath.EvalSymlinks(work)
		if err != nil {
			t.Fatal(err)
		}
		e.writeBindings(t, map[string]string{key: "demo"})

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n⚠ 模式内容非法：" + e.path("modes", "demo", "skills") + " 不是目录，可 amode clean 解绑\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("提示词不是普通文件", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo")
		if err := os.Mkdir(filepath.Join(modeDir, "MODE.md"), 0o700); err != nil {
			t.Fatal(err)
		}
		work := t.TempDir()
		key, err := filepath.EvalSymlinks(work)
		if err != nil {
			t.Fatal(err)
		}
		e.writeBindings(t, map[string]string{key: "demo"})

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n⚠ 模式内容非法：" + filepath.Join(modeDir, "MODE.md") + " 不是普通文件，可 amode clean 解绑\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("非法顶层条目仍输出", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		if err := os.WriteFile(filepath.Join(modeDir, "foo.txt"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}

		stdout, _, code := e.run(t, work, "status")
		want := "模式：demo\n提示词：" + e.path("modes", "demo", "MODE.md") + "\n技能：无\nMCP：无\n状态：一致\n"
		if code != 0 || stdout != want {
			t.Fatalf("status = %q, %d, 期望 %q", stdout, code, want)
		}
	})

	t.Run("忽略 PI_CODING_AGENT_DIR", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		t.Setenv("PI_CODING_AGENT_DIR", t.TempDir())
		work := t.TempDir()
		e.run(t, work, "apply", "demo")

		stdout, _, code := e.run(t, work, "status")
		want := "模式：demo\n提示词：" + e.path("modes", "demo", "MODE.md") + "\n技能：无\nMCP：无\n状态：一致\n"
		if code != 0 || stdout != want {
			t.Fatalf("status = %q, %d, 期望 %q", stdout, code, want)
		}
	})

	t.Run("模式库更新后未重新 apply", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		e.writeMode(t, "demo", "skills/two/SKILL.md")

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n提示词：无\n技能：one, two\nMCP：无\n" +
			"状态：与模式库不一致，可 amode apply 重新写入\ntwo：与模式库内容不同\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("写入内容被手改", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		writeContent(t, filepath.Join(work, ".agents", "skills", "one", "SKILL.md"), "手改\n")

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n提示词：无\n技能：one\nMCP：无\n状态：写入内容已被修改\none：写入内容已被修改\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("写入后被删除", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		if err := os.RemoveAll(filepath.Join(work, ".agents", "skills", "one")); err != nil {
			t.Fatal(err)
		}

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n提示词：无\n技能：one\nMCP：无\n状态：写入内容已被修改\none：写入后已被删除\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("已绑定未写入", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		key, err := filepath.EvalSymlinks(work)
		if err != nil {
			t.Fatal(err)
		}
		e.writeBindings(t, map[string]string{key: "demo"})

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n提示词：" + e.path("modes", "demo", "MODE.md") + "\n技能：无\nMCP：无\n" +
			"状态：已绑定未写入，可 amode apply 写入\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("清单损坏", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		writeContent(t, filepath.Join(e.state(t, work), projwrite.ManifestName), "nope")

		stdout, stderr, code := e.run(t, work, "status")
		if code != 0 || stderr != "" || strings.HasPrefix(stdout, "模式：demo\n提示词：") == false {
			t.Fatalf("status = %q, %q, %d", stdout, stderr, code)
		}
		if !strings.Contains(stdout, "⚠ ") || !strings.Contains(stdout, "损坏") ||
			!strings.Contains(stdout, "重新 amode apply") || strings.Contains(stdout, "状态：") {
			t.Fatalf("status = %q", stdout)
		}
	})

	t.Run("无绑定清单损坏", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		e.writeBindings(t, map[string]string{})
		writeContent(t, filepath.Join(e.state(t, work), projwrite.ManifestName), "nope")

		stdout, stderr, code := e.run(t, work, "status")
		if code != 0 || stderr != "" || !strings.HasPrefix(stdout, "⚠ ") ||
			!strings.Contains(stdout, "损坏") || !strings.Contains(stdout, "重新 amode apply") {
			t.Fatalf("status = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("无绑定有清单", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		e.writeBindings(t, map[string]string{})

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n提示词：" + e.path("modes", "demo", "MODE.md") + "\n技能：无\nMCP：无\n状态：一致\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("无绑定模式目录不存在", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		e.writeBindings(t, map[string]string{})
		if err := os.RemoveAll(modeDir); err != nil {
			t.Fatal(err)
		}

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n⚠ 模式目录不存在，可 amode clean 清理写入内容\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("清单不可读", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		path := filepath.Join(e.state(t, work), projwrite.ManifestName)
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}

		stdout, stderr, code := e.run(t, work, "status")
		if code != 1 || stderr == "" || stdout != "" {
			t.Fatalf("status = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("无提示词但存在标记块", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills/one/SKILL.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")
		writeContent(t, filepath.Join(work, "AGENTS.md"), "<!-- amode:begin mode=demo -->\n提示\n<!-- amode:end -->\n")

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n提示词：无\n技能：one\nMCP：无\n状态：写入内容已被修改\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("显示 MCP 名称", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md")
		writeContent(t, filepath.Join(modeDir, "mcp.json"), `{"mcpServers":{"zeta":{"command":"z"},"alpha":{"url":"https://a"}}}`)
		work := t.TempDir()
		if stdout, stderr, code := e.run(t, work, "apply", "demo"); code != 0 {
			t.Fatalf("apply = %q, %q, %d", stdout, stderr, code)
		}

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n提示词：" + filepath.Join(modeDir, "MODE.md") + "\n技能：无\nMCP：alpha, zeta\n状态：一致\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("非法 mcp.json", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md")
		writeContent(t, filepath.Join(modeDir, "mcp.json"), `{"mcpServers":{"s":{}}}`)
		work := t.TempDir()
		e.writeBindings(t, map[string]string{realPath(t, work): "demo"})

		stdout, stderr, code := e.run(t, work, "status")
		want := "模式：demo\n⚠ 模式内容非法：" + filepath.Join(modeDir, "mcp.json") + "：服务器 \"s\" 必须且只能包含 command 或 url 之一，可 amode clean 解绑\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("status = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})
}

// TestInfo 覆盖查询任意模式：输出与 status 同形，不看当前目录绑定。
func TestInfo(t *testing.T) {
	t.Run("与 status 逐行一致", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md", "skills/tdd/SKILL.md")
		work := t.TempDir()
		e.run(t, work, "apply", "demo")

		statusOut, statusErr, statusCode := e.run(t, work, "status")
		stdout, stderr, code := e.run(t, t.TempDir(), "info", "demo")
		if code != 0 || stderr != "" || statusCode != 0 || statusErr != "" {
			t.Fatalf("info = %q, %q, %d；status = %q, %q, %d", stdout, stderr, code, statusOut, statusErr, statusCode)
		}
		if stdout+"状态：一致\n" != statusOut {
			t.Fatalf("info = %q, 期望与 status 前三行一致 %q", stdout, statusOut)
		}
	})

	t.Run("无提示词与技能", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo")

		stdout, stderr, code := e.run(t, t.TempDir(), "info", "demo")
		if code != 0 || stderr != "" || stdout != "模式：demo\n提示词：无\n技能：无\nMCP：无\n" {
			t.Fatalf("info = %q, %q, %d", stdout, stderr, code)
		}
	})

	t.Run("模式不存在", func(t *testing.T) {
		e := newEnv(t)

		stdout, stderr, code := e.run(t, t.TempDir(), "info", "ghost")
		if code != 1 || stdout != "" {
			t.Fatalf("info = %q, %d, 期望空输出与退出码 1", stdout, code)
		}
		if !strings.Contains(stderr, "模式 ghost 不存在") || !strings.Contains(stderr, "amode list 查看可用模式") {
			t.Fatalf("stderr = %q", stderr)
		}
	})

	t.Run("内容非法", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "skills")

		stdout, stderr, code := e.run(t, t.TempDir(), "info", "demo")
		if code != 1 || stdout != "" {
			t.Fatalf("info = %q, %d, 期望空输出与退出码 1", stdout, code)
		}
		if !strings.Contains(stderr, "skills") {
			t.Fatalf("stderr = %q, 期望含 skills", stderr)
		}
	})

	t.Run("顶层杂项条目仍输出", func(t *testing.T) {
		e := newEnv(t)
		e.writeMode(t, "demo", "MODE.md", "foo.txt")

		stdout, stderr, code := e.run(t, t.TempDir(), "info", "demo")
		want := "模式：demo\n提示词：" + e.path("modes", "demo", "MODE.md") + "\n技能：无\nMCP：无\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("info = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("MCP 名称", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo")
		writeContent(t, filepath.Join(modeDir, "mcp.json"), `{"mcpServers":{"zeta":{"command":"z"},"alpha":{"url":"https://a"}}}`)

		stdout, stderr, code := e.run(t, t.TempDir(), "info", "demo")
		want := "模式：demo\n提示词：无\n技能：无\nMCP：alpha, zeta\n"
		if code != 0 || stderr != "" || stdout != want {
			t.Fatalf("info = %q, %q, %d, 期望 %q", stdout, stderr, code, want)
		}
	})

	t.Run("mcp.json 非法", func(t *testing.T) {
		e := newEnv(t)
		modeDir := e.writeMode(t, "demo", "MODE.md")
		writeContent(t, filepath.Join(modeDir, "mcp.json"), `{"mcpServers":{"s":{}}}`)

		stdout, stderr, code := e.run(t, t.TempDir(), "info", "demo")
		if code != 1 || stdout != "" {
			t.Fatalf("info = %q, %d, 期望空输出与退出码 1", stdout, code)
		}
		for _, want := range []string{"mcp.json", "必须且只能包含 command 或 url"} {
			if !strings.Contains(stderr, want) {
				t.Fatalf("stderr = %q, 期望含 %q", stderr, want)
			}
		}
	})
}

// mkdir 建目录树。
func mkdir(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

// writeFile 建父目录并写文件。
func writeFile(t *testing.T, path string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// writeContent 建父目录并按原文写文件。
func writeContent(t *testing.T, path, data string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

// readText 读回文件内容。
func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// realPath 返回解析符号链接后的路径：绑定键按解析结果归一化。
func realPath(t *testing.T, path string) string {
	t.Helper()
	out, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// started 报告替身是否被启动。
func started(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}
