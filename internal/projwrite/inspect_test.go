package projwrite

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"amode/internal/modelib"
)

// writePath 建父目录并写入文件。
func writePath(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInspect(t *testing.T) {
	// setup 写入模式并返回项目路径与清单。
	setup := func(t *testing.T, m func(t *testing.T) modelib.Mode) (string, *Manifest) {
		t.Helper()
		home, project := t.TempDir(), t.TempDir()
		mode := m(t)
		if _, err := Sync(home, project, mode, Options{}); err != nil {
			t.Fatal(err)
		}
		old, err := Load(home, project)
		if err != nil {
			t.Fatal(err)
		}
		return project, old
	}

	t.Run("一致", func(t *testing.T) {
		project, old := setup(t, func(t *testing.T) modelib.Mode { return mode(t, "demo", "提示\n", "one") })
		got, err := Inspect(project, mode(t, "demo", "提示\n", "one"), old)
		if err != nil || !reflect.DeepEqual(got, State{}) {
			t.Fatalf("Inspect = %#v, %v, 期望零值", got, err)
		}
	})

	t.Run("技能被手改", func(t *testing.T) {
		project, old := setup(t, func(t *testing.T) modelib.Mode { return mode(t, "demo", "提示\n", "one") })
		writePath(t, filepath.Join(project, SkillsRel, "one", "SKILL.md"), "手改\n")
		got, err := Inspect(project, mode(t, "demo", "提示\n", "one"), old)
		want := State{Modified: true, Items: []Diff{{Name: "one", Kind: DiffModified}}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Inspect = %#v, %v, 期望 %#v", got, err, want)
		}
	})

	t.Run("技能被删", func(t *testing.T) {
		project, old := setup(t, func(t *testing.T) modelib.Mode { return mode(t, "demo", "提示\n", "one") })
		if err := os.RemoveAll(filepath.Join(project, SkillsRel, "one")); err != nil {
			t.Fatal(err)
		}
		got, err := Inspect(project, mode(t, "demo", "提示\n", "one"), old)
		want := State{Modified: true, Items: []Diff{{Name: "one", Kind: DiffRemoved}}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Inspect = %#v, %v, 期望 %#v", got, err, want)
		}
	})

	t.Run("提示词块被改", func(t *testing.T) {
		project, old := setup(t, func(t *testing.T) modelib.Mode { return mode(t, "demo", "提示\n", "one") })
		writePath(t, filepath.Join(project, AgentsRel), "前言\n<!-- amode:begin mode=demo -->\n手改\n<!-- amode:end -->\n")
		got, err := Inspect(project, mode(t, "demo", "提示\n", "one"), old)
		want := State{Modified: true}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Inspect = %#v, %v, 期望 %#v", got, err, want)
		}
	})

	t.Run("模式库更新", func(t *testing.T) {
		project, old := setup(t, func(t *testing.T) modelib.Mode { return mode(t, "demo", "提示\n", "one", "two") })
		got, err := Inspect(project, mode(t, "demo", "新提示\n", "one", "three"), old)
		want := State{Stale: true, Items: []Diff{
			{Name: "three", Kind: DiffStale},
			{Name: "two", Kind: DiffStale},
		}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Inspect = %#v, %v, 期望 %#v", got, err, want)
		}
	})

	t.Run("模式名不同", func(t *testing.T) {
		project, old := setup(t, func(t *testing.T) modelib.Mode { return mode(t, "demo", "提示\n", "one") })
		got, err := Inspect(project, mode(t, "other", "提示\n", "one"), old)
		want := State{Stale: true}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Inspect = %#v, %v, 期望 %#v", got, err, want)
		}
	})

	t.Run("手改优先于模式库不同", func(t *testing.T) {
		project, old := setup(t, func(t *testing.T) modelib.Mode { return mode(t, "demo", "提示\n", "one") })
		writePath(t, filepath.Join(project, SkillsRel, "one", "SKILL.md"), "手改\n")
		got, err := Inspect(project, mode(t, "demo", "新提示\n", "one"), old)
		want := State{Modified: true, Stale: true, Items: []Diff{{Name: "one", Kind: DiffModified}}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Inspect = %#v, %v, 期望 %#v", got, err, want)
		}
	})

	t.Run("外部一致条目不计", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, SkillsRel, "one", "SKILL.md"), "模式内容\n")
		if _, err := Sync(home, project, mode(t, "demo", "", "one"), Options{}); err != nil {
			t.Fatal(err)
		}
		old, err := Load(home, project)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(project, SkillsRel, "one")); err != nil {
			t.Fatal(err)
		}
		got, err := Inspect(project, mode(t, "demo", "", "one"), old)
		if err != nil || !reflect.DeepEqual(got, State{}) {
			t.Fatalf("Inspect = %#v, %v, 期望零值", got, err)
		}
	})

	t.Run("nil 清单", func(t *testing.T) {
		got, err := Inspect(t.TempDir(), mode(t, "demo", "", "one"), nil)
		if err != nil || !reflect.DeepEqual(got, State{}) {
			t.Fatalf("Inspect = %#v, %v, 期望零值", got, err)
		}
	})

	t.Run("无提示词但存在标记块", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		m := mode(t, "demo", "", "one")
		if _, err := Sync(home, project, m, Options{}); err != nil {
			t.Fatal(err)
		}
		old, err := Load(home, project)
		if err != nil {
			t.Fatal(err)
		}
		writePath(t, filepath.Join(project, AgentsRel), "<!-- amode:begin mode=demo -->\n手添\n<!-- amode:end -->\n")
		got, err := Inspect(project, m, old)
		if err != nil || !reflect.DeepEqual(got, State{Modified: true}) {
			t.Fatalf("Inspect = %#v, %v, 期望 Modified", got, err)
		}
	})

	t.Run("标记块模式名被改", func(t *testing.T) {
		project, old := setup(t, func(t *testing.T) modelib.Mode { return mode(t, "demo", "提示\n", "one") })
		data, err := os.ReadFile(filepath.Join(project, AgentsRel))
		if err != nil {
			t.Fatal(err)
		}
		writePath(t, filepath.Join(project, AgentsRel), strings.Replace(string(data), "mode=demo", "mode=other", 1))
		got, err := Inspect(project, mode(t, "demo", "提示\n", "one"), old)
		if err != nil || !reflect.DeepEqual(got, State{Modified: true}) {
			t.Fatalf("Inspect = %#v, %v, 期望 Modified", got, err)
		}
	})

	t.Run("外部条目随模式库更新不计", func(t *testing.T) {
		home, project := t.TempDir(), t.TempDir()
		writePath(t, filepath.Join(project, SkillsRel, "one", "SKILL.md"), "模式内容\n")
		if _, err := Sync(home, project, mode(t, "demo", "", "one"), Options{}); err != nil {
			t.Fatal(err)
		}
		old, err := Load(home, project)
		if err != nil {
			t.Fatal(err)
		}
		updated := mode(t, "demo", "", "one")
		writePath(t, filepath.Join(updated.Skills[0], "SKILL.md"), "模式新内容\n")
		got, err := Inspect(project, updated, old)
		if err != nil || !reflect.DeepEqual(got, State{}) {
			t.Fatalf("Inspect = %#v, %v, 期望零值", got, err)
		}
	})
}
