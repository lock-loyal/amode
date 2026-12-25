package modelib

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// initSkillDir 建一个含 SKILL.md 的源技能目录。
func initSkillDir(t *testing.T, content string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "skill")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCreateFrom(t *testing.T) {
	t.Run("生成完整模式", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		content := InitContent{
			Prompt: "提示\n",
			Skills: []InitSkill{{Name: "alpha", Dir: initSkillDir(t, "body\n")}},
			MCP:    map[string]json.RawMessage{"fs": json.RawMessage(`{"command":"x"}`)},
		}
		warning, err := CreateFrom(libDir, "demo", content, false)
		if err != nil || warning != nil {
			t.Fatalf("CreateFrom = %v, %v", warning, err)
		}
		m, err := Load(libDir, "demo")
		if err != nil {
			t.Fatal(err)
		}
		if m.Prompt == "" || len(m.Skills) != 1 || filepath.Base(m.Skills[0]) != "alpha" || !reflect.DeepEqual(m.MCPServers, []string{"fs"}) {
			t.Fatalf("Mode = %#v", m)
		}
		entries, err := os.ReadDir(libDir)
		if err != nil || len(entries) != 1 || entries[0].Name() != "demo" {
			t.Fatalf("模式库残留 = %v, %v", entries, err)
		}
	})

	t.Run("空内容仍生成结构", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		if _, err := CreateFrom(libDir, "demo", InitContent{}, false); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(filepath.Join(libDir, "demo", "MODE.md"))
		if err != nil || info.Size() != 0 {
			t.Fatalf("MODE.md = %v, %v", info, err)
		}
		if _, err := os.Stat(filepath.Join(libDir, "demo", "skills")); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(filepath.Join(libDir, "demo", "mcp.json")); !os.IsNotExist(err) {
			t.Fatalf("不应写 mcp.json: %v", err)
		}
	})

	t.Run("已存在与 force 替换", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		if err := Create(libDir, "demo"); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(libDir, "demo", "old.txt"), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := CreateFrom(libDir, "demo", InitContent{Prompt: "新\n"}, false); err == nil || !strings.Contains(err.Error(), "模式 demo 已存在") {
			t.Fatalf("CreateFrom 已存在 = %v", err)
		}
		warning, err := CreateFrom(libDir, "demo", InitContent{Prompt: "新\n"}, true)
		if err != nil || warning != nil {
			t.Fatalf("CreateFrom = %v, %v", warning, err)
		}
		data, err := os.ReadFile(filepath.Join(libDir, "demo", "MODE.md"))
		if err != nil || string(data) != "新\n" {
			t.Fatalf("MODE.md = %q, %v", data, err)
		}
		if _, err := os.Lstat(filepath.Join(libDir, "demo", "old.txt")); !os.IsNotExist(err) {
			t.Fatalf("旧文件未删除: %v", err)
		}
	})

	t.Run("force 替换旧模式含只读嵌套目录", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		if err := Create(libDir, "demo"); err != nil {
			t.Fatal(err)
		}
		locked := filepath.Join(libDir, "demo", "skills", "old", "locked")
		if err := os.MkdirAll(locked, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(locked, "file"), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(locked, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(locked, 0o700)

		warning, err := CreateFrom(libDir, "demo", InitContent{Prompt: "新\n"}, true)
		if err != nil || warning != nil {
			t.Fatalf("CreateFrom = %v, %v", warning, err)
		}
		data, err := os.ReadFile(filepath.Join(libDir, "demo", "MODE.md"))
		if err != nil || string(data) != "新\n" {
			t.Fatalf("MODE.md = %q, %v", data, err)
		}
		entries, err := os.ReadDir(libDir)
		if err != nil || len(entries) != 1 || entries[0].Name() != "demo" {
			t.Fatalf("模式库残留 = %v, %v", entries, err)
		}
	})

	t.Run("生成失败清理只读技能目录", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		skillA := filepath.Join(t.TempDir(), "a")
		locked := filepath.Join(skillA, "locked")
		if err := os.MkdirAll(locked, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(skillA, "SKILL.md"), []byte("a\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(locked, "file"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(locked, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(locked, 0o700)
		skillB := filepath.Join(t.TempDir(), "b")
		if err := os.MkdirAll(skillB, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("missing", filepath.Join(skillB, "broken")); err != nil {
			t.Fatal(err)
		}

		_, err := CreateFrom(libDir, "demo", InitContent{Skills: []InitSkill{{Name: "a", Dir: skillA}, {Name: "b", Dir: skillB}}}, false)
		if err == nil || !strings.Contains(err.Error(), "复制技能 b 失败") {
			t.Fatalf("CreateFrom = %v, 期望复制技能失败", err)
		}
		entries, err := os.ReadDir(libDir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatalf("模式库残留 = %v", entries)
		}
	})

	t.Run("force 生成失败保留旧模式清理临时目录", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		if err := Create(libDir, "demo"); err != nil {
			t.Fatal(err)
		}
		oldFile := filepath.Join(libDir, "demo", "old.txt")
		if err := os.WriteFile(oldFile, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		bad := filepath.Join(t.TempDir(), "bad")
		if err := os.MkdirAll(bad, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("missing", filepath.Join(bad, "broken")); err != nil {
			t.Fatal(err)
		}
		_, err := CreateFrom(libDir, "demo", InitContent{Skills: []InitSkill{{Name: "bad", Dir: bad}}}, true)
		if err == nil || !strings.Contains(err.Error(), "复制技能 bad 失败") {
			t.Fatalf("CreateFrom = %v, 期望复制技能失败", err)
		}
		if data, err := os.ReadFile(oldFile); err != nil || string(data) != "old" {
			t.Fatalf("旧模式被修改：%q, %v", data, err)
		}
		entries, err := os.ReadDir(libDir)
		if err != nil || len(entries) != 1 || entries[0].Name() != "demo" {
			t.Fatalf("模式库残留 = %v, %v", entries, err)
		}
	})

	t.Run("非法内容不落盘", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		skill := initSkillDir(t, "x")
		cases := []struct {
			name    string
			content InitContent
			want    string
		}{
			{"重复技能名", InitContent{Skills: []InitSkill{{Name: "dup", Dir: skill}, {Name: "dup", Dir: skill}}}, "重复"},
			{"非法技能名", InitContent{Skills: []InitSkill{{Name: "../x", Dir: skill}}}, "非法"},
			{"非法技能名控制字符", InitContent{Skills: []InitSkill{{Name: "a\nb", Dir: skill}}}, "非法"},
			{"非法 MCP", InitContent{MCP: map[string]json.RawMessage{"bad name": json.RawMessage(`{"command":"x"}`)}}, "mcp.json 无效"},
		}
		for _, tt := range cases {
			t.Run(tt.name, func(t *testing.T) {
				if _, err := CreateFrom(libDir, "demo", tt.content, false); err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Fatalf("CreateFrom = %v, 期望含 %q", err, tt.want)
				}
				if _, err := os.Stat(filepath.Join(libDir, "demo")); !os.IsNotExist(err) {
					t.Fatalf("失败不应创建模式: %v", err)
				}
				entries, err := os.ReadDir(libDir)
				if err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				if len(entries) != 0 {
					t.Fatalf("模式库残留 = %v", entries)
				}
			})
		}
	})

	t.Run("未完成操作目录拒绝覆盖", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		if err := Create(libDir, "demo"); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(libDir, "demo", BackupName), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := CreateFrom(libDir, "demo", InitContent{Prompt: "新\n"}, true); err == nil || !strings.Contains(err.Error(), "未完成的模式操作目录") {
			t.Fatalf("CreateFrom = %v, 期望未完成操作目录错误", err)
		}
	})

	t.Run("未完成操作目录检测 init 残留", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		if err := os.MkdirAll(filepath.Join(libDir, ".amode-init-demo-abc", "skills"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(libDir, ".amode-init-old-demo-abc", "demo"), 0o700); err != nil {
			t.Fatal(err)
		}
		_, err := CreateFrom(libDir, "demo", InitContent{Prompt: "x"}, false)
		if err == nil || !strings.Contains(err.Error(), "未完成的模式操作目录") ||
			!strings.Contains(err.Error(), ".amode-init-demo-abc") ||
			!strings.Contains(err.Error(), ".amode-init-old-demo-abc") {
			t.Fatalf("CreateFrom = %v, 期望检测 init 残留", err)
		}
	})

	t.Run("未完成操作目录不误伤其他模式", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		if err := os.MkdirAll(filepath.Join(libDir, ".amode-init-other-abc", "skills"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(libDir, ".amode-init-old-demo-abc", "other"), 0o700); err != nil {
			t.Fatal(err)
		}
		warning, err := CreateFrom(libDir, "demo", InitContent{Prompt: "x"}, false)
		if err != nil || warning != nil {
			t.Fatalf("CreateFrom = %v, %v", warning, err)
		}
	})
}
