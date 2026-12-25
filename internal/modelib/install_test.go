package modelib

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// installLib 建模式库与其中的模式目录，返回模式库路径。
func installLib(t *testing.T, modes ...string) string {
	t.Helper()
	libDir := filepath.Join(t.TempDir(), "modes")
	for _, mode := range modes {
		mkdir(t, libDir, mode, filepath.Join(mode, "skills"))
	}
	return libDir
}

// files 在 base 下按内容写文件，返回 base。
func files(t *testing.T, base string, content map[string]string) string {
	t.Helper()
	for rel, data := range content {
		mkdir(t, base, filepath.Dir(rel))
		if err := os.WriteFile(filepath.Join(base, rel), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return base
}

// source 建一个技能源目录。
func source(t *testing.T, content map[string]string) string {
	t.Helper()
	return files(t, t.TempDir(), content)
}

// list 返回 base 下全部条目的相对路径、权限位与文件内容，用于比对目录形态。
func list(t *testing.T, base string) []string {
	t.Helper()
	var entries []string
	err := filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(base, path)
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			entries = append(entries, fmt.Sprintf("%s %o %s", rel, info.Mode().Perm(), data))
			return nil
		}
		entries = append(entries, fmt.Sprintf("%s %o", rel, info.Mode().Perm()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return entries
}

func TestInstallCopy(t *testing.T) {
	libDir := installLib(t, "work")
	from := source(t, map[string]string{
		"SKILL.md":          "---\nname: demo\n---\n",
		"references/x.md":   "ref",
		"metadata.json":     "{}",
		".git/config":       "git",
		"__pycache__/y.pyc": "pyc",
		"__pypackages__/z":  "pkg",
	})
	if err := os.Chmod(filepath.Join(from, "SKILL.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(from, "references", "x.md"), filepath.Join(from, "link.md")); err != nil {
		t.Fatal(err)
	}

	results, err := Install(libDir, []Item{{Skill: "demo", From: from, Mode: "work"}}, false)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if want := []Result{{Skill: "demo", Mode: "work"}}; !reflect.DeepEqual(results, want) {
		t.Fatalf("结果 = %#v, 期望 %#v", results, want)
	}
	target := filepath.Join(libDir, "work", "skills", "demo")
	want := []string{
		". 700",
		"SKILL.md 755 ---\nname: demo\n---\n",
		"link.md 600 ref",
		"references 700",
		"references/x.md 600 ref",
	}
	if got := list(t, target); !reflect.DeepEqual(got, want) {
		t.Fatalf("目标目录 = %q, 期望 %q", got, want)
	}
}

func TestInstallSkip(t *testing.T) {
	libDir := installLib(t, "work")
	files(t, libDir, map[string]string{"work/skills/demo/SKILL.md": "old"})
	from := source(t, map[string]string{"SKILL.md": "new"})

	results, err := Install(libDir, []Item{{Skill: "demo", From: from, Mode: "work"}}, false)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if want := []Result{{Skill: "demo", Mode: "work", Skipped: true}}; !reflect.DeepEqual(results, want) {
		t.Fatalf("结果 = %#v, 期望 %#v", results, want)
	}
	data, err := os.ReadFile(filepath.Join(libDir, "work", "skills", "demo", "SKILL.md"))
	if err != nil || string(data) != "old" {
		t.Fatalf("内容 = %q, %v, 期望 old", data, err)
	}
}

func TestInstallForce(t *testing.T) {
	libDir := installLib(t, "work")
	files(t, libDir, map[string]string{"work/skills/demo/SKILL.md": "old", "work/skills/demo/stale.md": "stale"})
	from := source(t, map[string]string{"SKILL.md": "new"})

	results, err := Install(libDir, []Item{{Skill: "demo", From: from, Mode: "work"}}, true)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	if want := []Result{{Skill: "demo", Mode: "work"}}; !reflect.DeepEqual(results, want) {
		t.Fatalf("结果 = %#v, 期望 %#v", results, want)
	}
	target := filepath.Join(libDir, "work", "skills", "demo")
	want := []string{". 700", "SKILL.md 600 new"}
	if got := list(t, target); !reflect.DeepEqual(got, want) {
		t.Fatalf("目标目录 = %q, 期望 %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(libDir, "work", BackupName)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("备份残留: %v", err)
	}
}

func TestInstallOrder(t *testing.T) {
	libDir := installLib(t, "a", "b")
	first := source(t, map[string]string{"SKILL.md": "one"})
	second := source(t, map[string]string{"SKILL.md": "two"})

	results, err := Install(libDir, []Item{
		{Skill: "one", From: first, Mode: "a"},
		{Skill: "one", From: first, Mode: "b"},
		{Skill: "two", From: second, Mode: "a"},
		{Skill: "two", From: second, Mode: "b"},
	}, false)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	want := []Result{
		{Skill: "one", Mode: "a"},
		{Skill: "one", Mode: "b"},
		{Skill: "two", Mode: "a"},
		{Skill: "two", Mode: "b"},
	}
	if !reflect.DeepEqual(results, want) {
		t.Fatalf("结果 = %#v, 期望 %#v", results, want)
	}
	for _, mode := range []string{"a", "b"} {
		for _, skill := range []string{"one", "two"} {
			if _, err := os.Stat(filepath.Join(libDir, mode, "skills", skill, "SKILL.md")); err != nil {
				t.Fatalf("%s/%s 未落地: %v", mode, skill, err)
			}
		}
	}
}

func TestInstallRollback(t *testing.T) {
	libDir := installLib(t, "a", "b")
	good := source(t, map[string]string{"SKILL.md": "good"})
	bad := source(t, map[string]string{"SKILL.md": "bad"})
	if err := os.Symlink("missing", filepath.Join(bad, "broken")); err != nil {
		t.Fatal(err)
	}
	before := list(t, libDir)

	_, err := Install(libDir, []Item{
		{Skill: "one", From: good, Mode: "a"},
		{Skill: "one", From: good, Mode: "b"},
		{Skill: "two", From: bad, Mode: "a"},
	}, false)
	if err == nil || !strings.Contains(err.Error(), "安装 two 到 a 失败") || !strings.Contains(err.Error(), "已回滚") {
		t.Fatalf("Install = %v, 期望 two 到 a 失败并回滚", err)
	}
	if after := list(t, libDir); !reflect.DeepEqual(before, after) {
		t.Fatalf("模式库被改动：%q → %q", before, after)
	}
}

func TestInstallRollbackRestore(t *testing.T) {
	libDir := installLib(t, "a")
	target := filepath.Join(libDir, "a", "skills", "demo")
	files(t, libDir, map[string]string{"a/skills/demo/SKILL.md": "old", "a/skills/demo/keep.md": "keep"})
	if err := os.Chmod(filepath.Join(target, "SKILL.md"), 0o640); err != nil {
		t.Fatal(err)
	}
	before := list(t, libDir)
	fresh := source(t, map[string]string{"SKILL.md": "new"})
	bad := source(t, map[string]string{"SKILL.md": "bad"})
	if err := os.Symlink("missing", filepath.Join(bad, "broken")); err != nil {
		t.Fatal(err)
	}

	_, err := Install(libDir, []Item{
		{Skill: "demo", From: fresh, Mode: "a"},
		{Skill: "two", From: bad, Mode: "a"},
	}, true)
	if err == nil || !strings.Contains(err.Error(), "安装 two 到 a 失败") {
		t.Fatalf("Install = %v, 期望 two 到 a 失败", err)
	}
	if after := list(t, libDir); !reflect.DeepEqual(before, after) {
		t.Fatalf("模式库未复原：%q → %q", before, after)
	}
}

func TestInstallRollbackOverwrite(t *testing.T) {
	libDir := installLib(t, "a")
	files(t, libDir, map[string]string{"a/skills/one/SKILL.md": "old", "a/skills/two/SKILL.md": "old"})
	before := list(t, libDir)
	fresh := source(t, map[string]string{"SKILL.md": "new"})
	bad := source(t, map[string]string{"SKILL.md": "bad"})
	if err := os.Symlink("missing", filepath.Join(bad, "broken")); err != nil {
		t.Fatal(err)
	}

	_, err := Install(libDir, []Item{
		{Skill: "one", From: fresh, Mode: "a"},
		{Skill: "two", From: bad, Mode: "a"},
	}, true)
	if err == nil || !strings.Contains(err.Error(), "安装 two 到 a 失败") {
		t.Fatalf("Install = %v, 期望 two 到 a 失败", err)
	}
	if after := list(t, libDir); !reflect.DeepEqual(before, after) {
		t.Fatalf("覆盖失败后模式库未复原：%q → %q", before, after)
	}
	if _, err := os.Stat(filepath.Join(libDir, "a", BackupName)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("备份残留: %v", err)
	}
}
