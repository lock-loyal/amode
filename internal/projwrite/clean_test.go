package projwrite

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCleanRollback(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 绕过目录权限，无法注入写失败")
	}
	home, project := t.TempDir(), t.TempDir()
	if _, err := Sync(home, project, mode(t, "demo", "提示\n", "one"), Options{}); err != nil {
		t.Fatal(err)
	}
	// 项目根目录只读：技能删除成功，随后 AGENTS.md 写入失败，触发回滚。
	if err := os.Chmod(project, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(project, 0o700) })

	_, _, err := Clean(home, project, Options{})
	if err == nil || !strings.Contains(err.Error(), "已回滚全部变更") {
		t.Fatalf("Clean = %v, 期望回滚错误", err)
	}
	if _, err := os.Stat(filepath.Join(project, SkillsRel, "one", "SKILL.md")); err != nil {
		t.Fatalf("技能未回滚：%v", err)
	}
	m, err := Load(home, project)
	if err != nil || m == nil || len(m.Skills) != 1 {
		t.Fatalf("清单 = %#v, %v, 期望保留", m, err)
	}
}

func TestCleanCreatedFailureRollsBack(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 绕过目录权限，无法注入删除失败")
	}
	home, project := t.TempDir(), t.TempDir()
	if _, err := Sync(home, project, mode(t, "demo", "提示\n", "one"), Options{}); err != nil {
		t.Fatal(err)
	}
	// .agents 只读：技能与提示词清理完成，随后回收 .agents/skills 失败，触发回滚。
	if err := os.Chmod(filepath.Join(project, AgentsDir), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Join(project, AgentsDir), 0o700) })

	if _, _, err := Clean(home, project, Options{}); err == nil || !strings.Contains(err.Error(), "已回滚全部变更") {
		t.Fatalf("Clean = %v, 期望回滚错误", err)
	}
	if _, err := os.Stat(filepath.Join(project, SkillsRel, "one", "SKILL.md")); err != nil {
		t.Fatalf("技能未回滚：%v", err)
	}
	if got, err := os.ReadFile(filepath.Join(project, AgentsRel)); err != nil || !strings.Contains(string(got), "提示") {
		t.Fatalf("AGENTS.md = %q, %v, 期望恢复", got, err)
	}
	if m, err := Load(home, project); err != nil || m == nil {
		t.Fatalf("清单 = %#v, %v, 期望保留", m, err)
	}
}

func TestCleanHadManifest(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	if actions, had, err := Clean(home, project, Options{}); err != nil || had || actions != nil {
		t.Fatalf("Clean 无清单 = %v, %v, %v, 期望 nil, false, nil", actions, had, err)
	}
	if _, err := Sync(home, project, mode(t, "demo", "", "one"), Options{}); err != nil {
		t.Fatal(err)
	}
	if _, had, err := Clean(home, project, Options{}); err != nil || !had {
		t.Fatalf("Clean 有清单 had = %v, %v, 期望 true, nil", had, err)
	}
}
