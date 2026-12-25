package modelib

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// uninstallLib 建模式库，模式下的技能用「模式/技能」列表给出，返回库路径。
func uninstallLib(t *testing.T, skills map[string][]string) string {
	t.Helper()
	libDir := filepath.Join(t.TempDir(), "modes")
	for mode, names := range skills {
		mkdir(t, libDir, mode, filepath.Join(mode, "skills"))
		for _, name := range names {
			files(t, libDir, map[string]string{
				filepath.Join(mode, "skills", name, "SKILL.md"): "---\nname: " + name + "\n---\n",
			})
		}
	}
	return libDir
}

func TestUninstall(t *testing.T) {
	t.Run("单技能单模式", func(t *testing.T) {
		libDir := uninstallLib(t, map[string][]string{"work": {"demo", "keep"}})
		results, err := Uninstall(libDir, []Target{{Skill: "demo", Mode: "work"}})
		if err != nil {
			t.Fatalf("Uninstall: %v", err)
		}
		want := []RemoveResult{{Skill: "demo", Mode: "work"}}
		if !reflect.DeepEqual(results, want) {
			t.Fatalf("results = %#v, 期望 %#v", results, want)
		}
		for path, ok := range map[string]bool{
			"work/skills/demo":          false,
			"work/skills/keep/SKILL.md": true,
			"work/skills":               true,
			"work/.amode-removing":      false,
			"work/.amode-del-work":      false,
		} {
			_, err := os.Lstat(filepath.Join(libDir, path))
			if ok != (err == nil) {
				t.Fatalf("%s 存在 = %v, 期望 %v（%v）", path, err == nil, ok, err)
			}
		}
	})

	t.Run("多技能多模式", func(t *testing.T) {
		libDir := uninstallLib(t, map[string][]string{
			"a": {"one", "two"},
			"b": {"one", "two"},
		})
		targets := []Target{
			{Skill: "one", Mode: "a"}, {Skill: "one", Mode: "b"},
			{Skill: "two", Mode: "a"}, {Skill: "two", Mode: "b"},
		}
		results, err := Uninstall(libDir, targets)
		if err != nil {
			t.Fatalf("Uninstall: %v", err)
		}
		if len(results) != 4 {
			t.Fatalf("results = %#v, 期望 4 项", results)
		}
		for _, mode := range []string{"a", "b"} {
			for _, skill := range []string{"one", "two"} {
				if _, err := os.Lstat(filepath.Join(libDir, mode, "skills", skill)); !os.IsNotExist(err) {
					t.Fatalf("%s/%s 未删除：%v", mode, skill, err)
				}
			}
			if info, err := os.Stat(filepath.Join(libDir, mode, "skills")); err != nil || !info.IsDir() {
				t.Fatalf("%s 的 skills/ 被删除：%v", mode, err)
			}
			if _, err := os.Lstat(filepath.Join(libDir, mode, RemovingName)); !os.IsNotExist(err) {
				t.Fatalf("%s 残留暂存目录：%v", mode, err)
			}
		}
	})

	t.Run("缺目标记跳过", func(t *testing.T) {
		libDir := uninstallLib(t, map[string][]string{"work": {"demo"}})
		before := list(t, libDir)
		results, err := Uninstall(libDir, []Target{
			{Skill: "ghost", Mode: "work"},
			{Skill: "demo", Mode: "work"},
		})
		if err != nil {
			t.Fatalf("Uninstall: %v", err)
		}
		if len(results) != 2 || !results[0].Skipped || results[1].Skipped {
			t.Fatalf("results = %#v, 期望首个跳过", results)
		}
		if _, err := os.Lstat(filepath.Join(libDir, "work", "skills", "demo")); !os.IsNotExist(err) {
			t.Fatalf("demo 未删除：%v", err)
		}
		if after := list(t, libDir); len(after) != len(before)-2 {
			t.Fatalf("删除后条目数 = %d, 期望 %d", len(after), len(before)-2)
		}
	})

	t.Run("同名文件记跳过", func(t *testing.T) {
		libDir := uninstallLib(t, map[string][]string{"work": {"demo"}})
		files(t, libDir, map[string]string{"work/skills/foo": "x"})

		results, err := Uninstall(libDir, []Target{{Skill: "foo", Mode: "work"}})
		if err != nil || len(results) != 1 || !results[0].Skipped {
			t.Fatalf("Uninstall = %#v, %v, 期望跳过", results, err)
		}
		if data, err := os.ReadFile(filepath.Join(libDir, "work", "skills", "foo")); err != nil || string(data) != "x" {
			t.Fatalf("同名文件被改动：%q, %v", data, err)
		}
	})

	t.Run("skills 缺失记跳过", func(t *testing.T) {
		libDir := installLib(t, "work")
		results, err := Uninstall(libDir, []Target{{Skill: "demo", Mode: "work"}})
		if err != nil || len(results) != 1 || !results[0].Skipped {
			t.Fatalf("Uninstall = %#v, %v, 期望跳过", results, err)
		}
	})

	t.Run("失败回滚", func(t *testing.T) {
		libDir := uninstallLib(t, map[string][]string{
			"a": {"one"},
			"b": {"two"},
		})
		readonly := filepath.Join(libDir, "b", "skills")
		if err := os.Chmod(readonly, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(readonly, 0o700) })
		before := list(t, libDir)

		_, err := Uninstall(libDir, []Target{
			{Skill: "one", Mode: "a"},
			{Skill: "two", Mode: "b"},
		})
		if err == nil || !strings.Contains(err.Error(), "卸载 two 从 b 失败") || !strings.Contains(err.Error(), "已回滚") {
			t.Fatalf("Uninstall = %v, 期望 two 从 b 失败并回滚", err)
		}
		if after := list(t, libDir); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库未复原：%q → %q", before, after)
		}
		if _, err := os.Lstat(filepath.Join(libDir, "a", RemovingName)); !os.IsNotExist(err) {
			t.Fatalf("回滚后残留暂存目录：%v", err)
		}
	})

	t.Run("残留暂存目录", func(t *testing.T) {
		libDir := uninstallLib(t, map[string][]string{"work": {"demo"}})
		files(t, libDir, map[string]string{"work/.amode-removing/old/SKILL.md": "x"})
		before := list(t, libDir)

		_, err := Uninstall(libDir, []Target{{Skill: "demo", Mode: "work"}})
		if err == nil || !strings.Contains(err.Error(), "卸载残留") {
			t.Fatalf("Uninstall = %v, 期望残留报错", err)
		}
		if after := list(t, libDir); !reflect.DeepEqual(before, after) {
			t.Fatalf("残留报错改动了模式库：%q → %q", before, after)
		}
	})

	t.Run("残留暂存目录且目标全跳过", func(t *testing.T) {
		libDir := uninstallLib(t, map[string][]string{"work": {"demo"}})
		files(t, libDir, map[string]string{"work/.amode-removing/old/SKILL.md": "x"})
		before := list(t, libDir)

		_, err := Uninstall(libDir, []Target{{Skill: "ghost", Mode: "work"}})
		if err == nil || !strings.Contains(err.Error(), "卸载残留") || strings.Contains(err.Error(), "已回滚") {
			t.Fatalf("Uninstall = %v, 期望残留报错且不提回滚", err)
		}
		if after := list(t, libDir); !reflect.DeepEqual(before, after) {
			t.Fatalf("残留报错改动了模式库：%q → %q", before, after)
		}
	})

	t.Run("删除阶段失败汇总", func(t *testing.T) {
		libDir := uninstallLib(t, map[string][]string{"work": {"one", "two"}})
		locked := filepath.Join(libDir, "work", "skills", "two", "locked")
		files(t, libDir, map[string]string{
			"work/skills/two/locked/f": "x",
		})
		if err := os.Chmod(locked, 0o500); err != nil {
			t.Fatal(err)
		}
		// rename 后路径变更，清理时按暂存位置恢复权限。
		t.Cleanup(func() {
			os.Chmod(locked, 0o700)
			os.Chmod(filepath.Join(libDir, "work", RemovingName, "two", "locked"), 0o700)
		})

		_, err := Uninstall(libDir, []Target{
			{Skill: "one", Mode: "work"},
			{Skill: "two", Mode: "work"},
		})
		if err == nil || !strings.Contains(err.Error(), "已从 skills/ 移出但未能删除") || strings.Contains(err.Error(), "已回滚") {
			t.Fatalf("Uninstall = %v, 期望删除阶段失败汇总", err)
		}
		if !strings.Contains(err.Error(), filepath.Join("work", RemovingName, "two")) {
			t.Fatalf("Uninstall = %v, 期望列出 work/.amode-removing/two", err)
		}
		for path, want := range map[string]bool{
			"work/skills/one":                   false,
			"work/skills/two":                   false,
			"work/.amode-removing/two/locked/f": true,
		} {
			if _, err := os.Lstat(filepath.Join(libDir, path)); (err == nil) != want {
				t.Fatalf("%s 存在 = %v, 期望 %v", path, err == nil, want)
			}
		}
	})
}

func TestDelete(t *testing.T) {
	t.Run("删除模式目录", func(t *testing.T) {
		libDir := installLib(t, "work", "keep")
		files(t, libDir, map[string]string{"work/skills/demo/SKILL.md": "x"})

		if err := Delete(filepath.Join(libDir, "work"), nil); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(libDir, "work")); !os.IsNotExist(err) {
			t.Fatalf("模式目录仍在：%v", err)
		}
		if entries, err := os.ReadDir(libDir); err != nil || len(entries) != 1 || entries[0].Name() != "keep" {
			t.Fatalf("模式库 = %v, %v, 期望只剩 keep", entries, err)
		}
	})

	t.Run("目录不存在", func(t *testing.T) {
		if err := Delete(filepath.Join(t.TempDir(), "ghost"), nil); err == nil {
			t.Fatal("Delete 未报错")
		}
	})

	t.Run("before 失败改名回原", func(t *testing.T) {
		libDir := installLib(t, "work", "keep")
		files(t, libDir, map[string]string{"work/skills/demo/SKILL.md": "x"})
		before := list(t, libDir)

		err := Delete(filepath.Join(libDir, "work"), func() error { return os.ErrPermission })
		if err == nil {
			t.Fatal("Delete 未报错")
		}
		if after := list(t, libDir); !reflect.DeepEqual(before, after) {
			t.Fatalf("模式库被改动：%q → %q", before, after)
		}
		if _, err := os.Lstat(filepath.Join(libDir, ".amode-del-work")); !os.IsNotExist(err) {
			t.Fatalf("残留临时目录：%v", err)
		}
	})
}
