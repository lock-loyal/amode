package projwrite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"amode/internal/modelib"
)

// mode 建立一个模式：技能目录在 <dir>/skills 下，提示词为 MODE.md。
func mode(t *testing.T, name, prompt string, skills ...string) modelib.Mode {
	t.Helper()
	dir := t.TempDir()
	for _, s := range skills {
		path := filepath.Join(dir, "skills", s)
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "SKILL.md"), []byte("模式内容\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	m := modelib.Mode{Name: name, Dir: dir}
	if prompt != "" {
		m.Prompt = filepath.Join(dir, "MODE.md")
		if err := os.WriteFile(m.Prompt, []byte(prompt), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range skills {
		m.Skills = append(m.Skills, filepath.Join(dir, "skills", s))
	}
	return m
}

func TestSyncRollback(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 绕过目录权限，无法注入写失败")
	}
	home, project := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(project, SkillsRel), 0o700); err != nil {
		t.Fatal(err)
	}
	// 项目根目录只读：技能写入成功，随后 AGENTS.md 写入失败，触发回滚。
	if err := os.Chmod(project, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(project, 0o700) })

	_, err := Sync(home, project, mode(t, "demo", "提示\n", "one"), Options{})
	if err == nil || !strings.Contains(err.Error(), "已回滚全部变更") {
		t.Fatalf("Sync = %v, 期望回滚错误", err)
	}
	if _, err := os.Stat(filepath.Join(project, SkillsRel, "one")); !os.IsNotExist(err) {
		t.Fatalf("技能未回滚：%v", err)
	}
	if _, err := os.Stat(filepath.Join(project, AgentsRel)); !os.IsNotExist(err) {
		t.Fatalf("AGENTS.md 未回滚：%v", err)
	}
	if _, err := os.Stat(StateDir(home, project)); !os.IsNotExist(err) {
		t.Fatalf("状态目录残留：%v", err)
	}
}

func TestSyncRestoreWhenTargetMissing(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	skill := filepath.Join(project, SkillsRel, "shared")
	if err := os.MkdirAll(skill, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("项目自有\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(home, project, mode(t, "a", "A\n", "shared"), Options{Force: true}); err != nil {
		t.Fatal(err)
	}
	// 用户手删写入的技能目录，再切换到不含该技能的模式。
	if err := os.RemoveAll(skill); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(home, project, mode(t, "b", "B\n"), Options{}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(skill, "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "项目自有\n" {
		t.Fatalf("还原内容 = %q, 期望项目原内容", got)
	}
	if modelib.IsDir(filepath.Join(StateDir(home, project), BackupsName, "shared")) {
		t.Fatal("备份未清除")
	}
	m, err := Load(home, project)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Skills) != 0 {
		t.Fatalf("清单仍记录 %#v", m.Skills)
	}
}

func TestSyncKeepsProjectClean(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	skill := filepath.Join(project, SkillsRel, "shared")
	if err := os.MkdirAll(skill, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("项目自有\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(home, project, mode(t, "a", "A\n", "shared"), Options{Force: true}); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(project)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".amode") {
			t.Fatalf("项目内出现 %s", entry.Name())
		}
	}
	backup := filepath.Join(StateDir(home, project), BackupsName, "shared")
	if got, err := os.ReadFile(filepath.Join(backup, "SKILL.md")); err != nil || string(got) != "项目自有\n" {
		t.Fatalf("备份 = %q, %v", got, err)
	}
}
