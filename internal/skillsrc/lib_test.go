package skillsrc

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// tree 在临时目录下铺文件树，返回根路径；键为相对路径。
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestCloneURL(t *testing.T) {
	tests := []struct {
		repo string
		want string
		ok   bool
	}{
		{"mattpocock/skills", "https://github.com/mattpocock/skills.git", true},
		{"o/repo.go", "https://github.com/o/repo.go.git", true},
		{"o/r", "https://github.com/o/r.git", true},
		{"o/r.git", "https://github.com/o/r.git", true},
		{"o/r/", "https://github.com/o/r.git", true},
		{"o/r.git/", "https://github.com/o/r.git", true},
		{"o/r//", "https://github.com/o/r.git", true},
		{"http://github.com/o/r", "http://github.com/o/r.git", true},
		{"https://github.com/o/r", "https://github.com/o/r.git", true},
		{"https://github.com/o/r.git", "https://github.com/o/r.git", true},
		{"https://github.com/o/r/", "https://github.com/o/r.git", true},
		{" https://github.com/o/r.git/ ", "https://github.com/o/r.git", true},
		{"https://GitHub.com/O/R", "https://github.com/O/R.git", true},
		{"HTTPS://github.com/o/r", "https://github.com/o/r.git", true},
		{"https://gitlab.com/group/project", "https://gitlab.com/group/project.git", true},
		{"https://gitlab.com/group/sub/project.git/", "https://gitlab.com/group/sub/project.git", true},
		{"http://gitlab.com/g/sub/proj", "http://gitlab.com/g/sub/proj.git", true},
		{"", "", false},
		{".", "", false},
		{"o", "", false},
		{"a/b/c", "", false},
		{"o/r@v1", "", false},
		{"-owner/repo", "", false},
		{"o/-repo", "", false},
		{"o/ r", "", false},
		{"../r", "", false},
		{"o/..", "", false},
		{"o/.git", "", false},
		{"o/r%2Fx", "", false},
		{"git@github.com:o/r", "", false},
		{"./local", "", false},
		{"/tmp/repo", "", false},
		{"https://example.com/o/r", "", false},
		{"https://github.com:443/o/r", "", false},
		{"https://github.com", "", false},
		{"https://github.com/", "", false},
		{"https://github.com/o", "", false},
		{"https://github.com/o/", "", false},
		{"https://github.com/o//r", "", false},
		{"https://github.com/o/../r", "", false},
		{"https://github.com/o/./r", "", false},
		{"https://github.com/o/.git", "", false},
		{"https://user:token@github.com/o/r", "", false},
		{"https://github.com/o/r?ref=main", "", false},
		{"https://github.com/o/r?", "", false},
		{"https://github.com/o/r#readme", "", false},
		{"https://github.com/o/r#", "", false},
		{"https://github.com/o/r extra", "", false},
		{"https://github.com/o/r\nextra", "", false},
		{"https://github.com/o/r\x00", "", false},
		{"https://github.com/o%2Fr/x", "", false},
		{"https://github.com/%6F/r", "", false},
		{"https://github.com/o/r%2e%2e/x", "", false},
		{"https://gitlab.com/g%2Fsub/p", "", false},
		{"https://gitlab.com/", "", false},
		{"https://gitlab.com/g", "", false},
		{"ssh://git@github.com/o/r", "", false},
	}
	for _, tt := range tests {
		got, err := CloneURL(tt.repo)
		if tt.ok {
			if err != nil || got != tt.want {
				t.Fatalf("CloneURL(%q) = %q, %v, 期望 %q", tt.repo, got, err, tt.want)
			}
			continue
		}
		if err == nil {
			t.Fatalf("CloneURL(%q) = %q, 期望报错", tt.repo, got)
		}
		for _, want := range []string{"owner/repo", "http(s)://github.com/...", "http(s)://gitlab.com/..."} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("CloneURL(%q) 错误 %q 缺 %q", tt.repo, err, want)
			}
		}
	}
}

func TestDiscover(t *testing.T) {
	root := tree(t, map[string]string{
		"skills/alpha/SKILL.md":       "---\nname: alpha\ndescription: \"第一个技能\"\n---\n# alpha\n",
		"skills/beta/SKILL.md":        "# beta\n",
		"skills/gamma/SKILL.md":       "---\ndescription: >\n  折叠描述\nname: gamma-x\n---\n",
		"nested/a/b/c/d/SKILL.md":     "x",
		"nested/a/b/c/d/e/SKILL.md":   "x",
		"node_modules/x/SKILL.md":     "x",
		"dist/y/SKILL.md":             "x",
		".git/z/SKILL.md":             "x",
		"monorepo/pkg/SKILL.md":       "x",
		"monorepo/pkg/inner/SKILL.md": "x",
		"only-readme/README.md":       "x",
	})
	got, err := Discover(root)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	want := []Skill{
		{Name: "pkg", Dir: filepath.Join(root, "monorepo/pkg"), Path: "monorepo/pkg", Group: "Monorepo"},
		{Name: "inner", Dir: filepath.Join(root, "monorepo/pkg/inner"), Path: "monorepo/pkg/inner", Group: "Pkg"},
		{Name: "d", Dir: filepath.Join(root, "nested/a/b/c/d"), Path: "nested/a/b/c/d", Group: "C"},
		{Name: "alpha", Description: "第一个技能", Dir: filepath.Join(root, "skills/alpha"), Path: "skills/alpha", Group: "Skills"},
		{Name: "beta", Dir: filepath.Join(root, "skills/beta"), Path: "skills/beta", Group: "Skills"},
		{Name: "gamma-x", Dir: filepath.Join(root, "skills/gamma"), Path: "skills/gamma", Group: "Skills"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Discover = %#v, 期望 %#v", got, want)
	}
}

func TestDiscoverEmpty(t *testing.T) {
	root := tree(t, map[string]string{"README.md": "x", "docs/SKILL.txt": "x"})
	got, err := Discover(root)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("Discover = %#v, 期望空", got)
	}
}

func TestMatch(t *testing.T) {
	skills := []Skill{
		{Name: "alpha", Path: "skills/alpha", Dir: "/repo/skills/alpha"},
		{Name: "gamma-x", Path: "y/gamma", Dir: "/repo/y/gamma"},
		{Name: "dup", Path: "a/dup", Dir: "/repo/a/dup"},
		{Name: "dup", Path: "b/dup", Dir: "/repo/b/dup"},
		{Name: "a/b", Path: "bad", Dir: "/repo/bad"},
	}
	t.Run("按目录名命中", func(t *testing.T) {
		got, err := Match(skills, []string{"alpha"})
		if err != nil || len(got) != 1 || got[0].Path != "skills/alpha" {
			t.Fatalf("Match = %#v, %v", got, err)
		}
	})

	t.Run("按 frontmatter 名命中", func(t *testing.T) {
		got, err := Match(skills, []string{"gamma-x"})
		if err != nil || len(got) != 1 || got[0].Path != "y/gamma" {
			t.Fatalf("Match = %#v, %v", got, err)
		}
	})

	t.Run("多值保持顺序", func(t *testing.T) {
		got, err := Match(skills, []string{"alpha", "gamma-x"})
		if err != nil || len(got) != 2 || got[0].Name != "alpha" || got[1].Name != "gamma-x" {
			t.Fatalf("Match = %#v, %v", got, err)
		}
	})

	t.Run("零命中列出候选", func(t *testing.T) {
		_, err := Match(skills, []string{"nope"})
		if err == nil {
			t.Fatal("期望零命中报错")
		}
		for _, want := range []string{"nope", "可选", "alpha", "gamma-x", "dup"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("错误 %q 缺 %q", err, want)
			}
		}
		if strings.Count(err.Error(), "dup") != 1 {
			t.Fatalf("候选名未去重：%q", err)
		}
	})

	t.Run("多命中列出路径", func(t *testing.T) {
		_, err := Match(skills, []string{"dup"})
		if err == nil {
			t.Fatal("期望多命中报错")
		}
		for _, want := range []string{"a/dup", "b/dup"} {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("错误 %q 缺 %q", err, want)
			}
		}
	})

	t.Run("落地名非法", func(t *testing.T) {
		_, err := Match(skills, []string{"bad"})
		if err == nil || !strings.Contains(err.Error(), "非法") {
			t.Fatalf("Match = %v, 期望落地名非法", err)
		}
	})

	t.Run("与传值不一致", func(t *testing.T) {
		_, err := Match(skills, []string{"gamma"})
		if err == nil || !strings.Contains(err.Error(), "不一致") {
			t.Fatalf("Match = %v, 期望不一致", err)
		}
	})
}

func TestValidName(t *testing.T) {
	tests := []struct {
		name string
		ok   bool
	}{
		{"demo", true},
		{"的 skill", true}, // 只拒绝路径分隔符与控制字符
		{"", false},
		{".", false},
		{"..", false},
		{"a/b", false},
		{`a\b`, false},
		{"a\x00b", false},
	}
	for _, tt := range tests {
		if got := ValidName(tt.name); got != tt.ok {
			t.Fatalf("ValidName(%q) = %v, 期望 %v", tt.name, got, tt.ok)
		}
	}
}

// fakeGit 把记录日志、按需失败的 git 替身放到 PATH 最前。
func fakeGit(t *testing.T, body string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestProbe(t *testing.T) {
	t.Run("成功", func(t *testing.T) {
		fakeGit(t, "exit 0")
		if err := probe(context.Background(), "https://github.com/o/r.git"); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("失败", func(t *testing.T) {
		fakeGit(t, "echo 'fatal: repository not found' >&2; exit 1")
		err := probe(context.Background(), "https://github.com/o/r.git")
		if err == nil || !strings.Contains(err.Error(), "repository not found") {
			t.Fatalf("probe = %v, 期望含 git 输出", err)
		}
	})

	t.Run("超时", func(t *testing.T) {
		fakeGit(t, "exec sleep 5")
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		start := time.Now()
		err := probe(ctx, "https://github.com/o/r.git")
		if err == nil || !strings.Contains(err.Error(), "超时") {
			t.Fatalf("probe = %v, 期望超时", err)
		}
		if time.Since(start) > time.Second {
			t.Fatalf("probe 耗时 %s，期望立即返回", time.Since(start))
		}
	})
}

func TestCloneProbeOrder(t *testing.T) {
	log := filepath.Join(t.TempDir(), "calls")
	t.Setenv("AMODE_GIT_LOG", log)
	fakeGit(t, "printf '%s\\n' \"$1\" >> \"$AMODE_GIT_LOG\"\nif [ \"$1\" = \"ls-remote\" ]; then exit 0; fi\nmkdir -p \"$6\"")

	dir := filepath.Join(t.TempDir(), "repo")
	if err := Clone(context.Background(), "https://github.com/o/r.git", dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(strings.Fields(string(data)), " "); got != "ls-remote clone" {
		t.Fatalf("git 调用顺序 = %q, 期望 ls-remote clone", got)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatalf("clone 目录 = %v", err)
	}
}
