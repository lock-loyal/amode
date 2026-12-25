package modelib

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

// newMode 建一个模式库与其中的空 demo 模式目录，返回模式库路径。
func newMode(t *testing.T) string {
	t.Helper()
	libDir := filepath.Join(t.TempDir(), "modes")
	mkdir(t, libDir, "demo")
	return libDir
}

// touch 在 base 下创建内容为 "x" 的文件。
func touch(t *testing.T, base string, paths ...string) {
	t.Helper()
	for _, path := range paths {
		full := filepath.Join(base, path)
		mkdir(t, base, filepath.Dir(path))
		if err := os.WriteFile(full, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func mkdir(t *testing.T, base string, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if path == "." {
			continue
		}
		if err := os.MkdirAll(filepath.Join(base, path), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

func TestList(t *testing.T) {
	t.Run("库不存在", func(t *testing.T) {
		names, err := List(filepath.Join(t.TempDir(), "modes"))
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if names == nil || len(names) != 0 {
			t.Fatalf("List = %#v, 期望空切片", names)
		}
	})

	t.Run("只列目录", func(t *testing.T) {
		libDir := newMode(t)
		mkdir(t, libDir, "zeta")
		touch(t, libDir, "notes.txt")
		names, err := List(libDir)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if want := []string{"demo", "zeta"}; !reflect.DeepEqual(names, want) {
			t.Fatalf("List = %#v, 期望 %#v", names, want)
		}
	})

	t.Run("忽略点前缀", func(t *testing.T) {
		libDir := newMode(t)
		mkdir(t, libDir, ".amode-del-old")
		names, err := List(libDir)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if want := []string{"demo"}; !reflect.DeepEqual(names, want) {
			t.Fatalf("List = %#v, 期望 %#v", names, want)
		}
	})

	t.Run("字节序", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), "modes")
		mkdir(t, libDir, "a", "Z", "b")
		names, err := List(libDir)
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if want := []string{"Z", "a", "b"}; !reflect.DeepEqual(names, want) {
			t.Fatalf("List = %#v, 期望 %#v", names, want)
		}
	})
}

func TestListFollowsSymlinks(t *testing.T) {
	libDir := newMode(t)
	mkdir(t, libDir, "real")
	touch(t, libDir, "afile")
	for _, link := range []struct{ name, target string }{
		{"linked", filepath.Join(libDir, "real")},
		{"broken", filepath.Join(libDir, "missing")},
		{"filelink", filepath.Join(libDir, "afile")},
	} {
		if err := os.Symlink(link.target, filepath.Join(libDir, link.name)); err != nil {
			t.Fatal(err)
		}
	}

	names, err := List(libDir)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if want := []string{"demo", "linked", "real"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("List = %#v, 期望 %#v", names, want)
	}
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name   string
		files  []string
		dirs   []string
		prompt string
		skills []string
	}{
		{"空模式", nil, nil, "", nil},
		{"仅提示词", []string{"MODE.md"}, nil, "MODE.md", nil},
		{"仅技能", []string{"skills/a/SKILL.md"}, nil, "", []string{"skills/a"}},
		{"技能按字典序", []string{"skills/b/SKILL.md", "skills/a/SKILL.md"}, nil, "", []string{"skills/a", "skills/b"}},
		{"空技能目录", nil, []string{"skills/empty"}, "", nil},
		{"无 SKILL.md 跳过", []string{"skills/readme"}, nil, "", nil},
		{"技能下文件跳过", []string{"skills/readme.md"}, nil, "", nil},
		{"点文件忽略", []string{".DS_Store"}, nil, "", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			libDir := newMode(t)
			modeDir := filepath.Join(libDir, "demo")
			touch(t, modeDir, tt.files...)
			mkdir(t, modeDir, tt.dirs...)

			m, err := Load(libDir, "demo")
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if m.Name != "demo" || m.Dir != modeDir {
				t.Fatalf("Mode = %#v, 期望 Name demo、Dir %s", m, modeDir)
			}
			wantPrompt := ""
			if tt.prompt != "" {
				wantPrompt = filepath.Join(modeDir, tt.prompt)
			}
			if m.Prompt != wantPrompt {
				t.Fatalf("Prompt = %q, 期望 %q", m.Prompt, wantPrompt)
			}
			var wantSkills []string
			for _, skill := range tt.skills {
				wantSkills = append(wantSkills, filepath.Join(modeDir, skill))
			}
			if !reflect.DeepEqual(m.Skills, wantSkills) {
				t.Fatalf("Skills = %#v, 期望 %#v", m.Skills, wantSkills)
			}
		})
	}
}

func TestLoadEmptyPromptFile(t *testing.T) {
	libDir := newMode(t)
	path := filepath.Join(libDir, "demo", "MODE.md")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := Load(libDir, "demo")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if m.Prompt != path {
		t.Fatalf("Prompt = %q, 期望 %q", m.Prompt, path)
	}
}

func TestLoadNotFound(t *testing.T) {
	libDir := newMode(t)
	touch(t, libDir, "afile")
	tests := []struct {
		name string
		mode string
	}{
		{"缺模式", "nope"},
		{"模式是文件", "afile"},
		{"父目录", ".."},
		{"当前目录", "."},
		{"空名", ""},
		{"根路径", "/"},
		{"双斜杠", "//"},
		{"嵌套路径", "demo/x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(libDir, tt.mode)
			if !errors.Is(err, ErrNotFound) {
				t.Fatalf("Load(%q) = %v, 期望 ErrNotFound", tt.mode, err)
			}
		})
	}
}

func TestLoadInvalidContent(t *testing.T) {
	tests := []struct {
		name     string
		files    []string
		dirs     []string
		contains string
	}{
		{"顶层文件", []string{"foo.txt"}, nil, "foo.txt"},
		{"skills 是文件", []string{"skills"}, nil, "skills"},
		{"提示词是目录", nil, []string{"MODE.md"}, "MODE.md"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			libDir := newMode(t)
			modeDir := filepath.Join(libDir, "demo")
			touch(t, modeDir, tt.files...)
			mkdir(t, modeDir, tt.dirs...)

			_, err := Load(libDir, "demo")
			if !errors.Is(err, ErrInvalidContent) {
				t.Fatalf("Load = %v, 期望 ErrInvalidContent", err)
			}
			if !strings.Contains(err.Error(), tt.contains) {
				t.Fatalf("错误 %q 未包含 %q", err, tt.contains)
			}
		})
	}
}

func TestLoadUnreadablePrompt(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root 忽略权限位")
	}
	libDir := newMode(t)
	modeDir := filepath.Join(libDir, "demo")
	touch(t, modeDir, "MODE.md")
	path := filepath.Join(modeDir, "MODE.md")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o600) })

	if _, err := Load(libDir, "demo"); !errors.Is(err, ErrInvalidContent) {
		t.Fatalf("Load = %v, 期望 ErrInvalidContent", err)
	}
}

func TestLoadLegacyPromptName(t *testing.T) {
	libDir := newMode(t)
	touch(t, filepath.Join(libDir, "demo"), legacyPromptName)

	_, err := Load(libDir, "demo")
	if !errors.Is(err, ErrInvalidContent) || !strings.Contains(err.Error(), "请重命名为 MODE.md") {
		t.Fatalf("Load = %v, 期望提示重命名为 MODE.md", err)
	}
}

func TestLoadFIFOPrompt(t *testing.T) {
	libDir := newMode(t)
	if err := syscall.Mkfifo(filepath.Join(libDir, "demo", "MODE.md"), 0o600); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := Load(libDir, "demo")
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrInvalidContent) {
			t.Fatalf("Load = %v, 期望 ErrInvalidContent", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Load 在 FIFO 上阻塞")
	}
}

func TestLoadRelativeLibDir(t *testing.T) {
	libDir := newMode(t)
	touch(t, filepath.Join(libDir, "demo"), "MODE.md", "skills/a/SKILL.md")

	t.Chdir(filepath.Dir(libDir))
	m, err := Load(filepath.Base(libDir), "demo")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	paths := append([]string{m.Dir, m.Prompt}, m.Skills...)
	for _, path := range paths {
		if !filepath.IsAbs(path) {
			t.Fatalf("路径 %q 不是绝对路径", path)
		}
	}
}

func TestLoadSymlinkSkill(t *testing.T) {
	libDir := newMode(t)
	modeDir := filepath.Join(libDir, "demo")
	mkdir(t, modeDir, "skills/real", "skills/nofile")
	touch(t, modeDir, "skills/real/SKILL.md")
	if err := os.Symlink(filepath.Join(modeDir, "skills/real"), filepath.Join(modeDir, "skills/linked")); err != nil {
		t.Fatal(err)
	}

	m, err := Load(libDir, "demo")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := []string{
		filepath.Join(modeDir, "skills/linked"),
		filepath.Join(modeDir, "skills/real"),
	}
	if !reflect.DeepEqual(m.Skills, want) {
		t.Fatalf("Skills = %#v, 期望 %#v", m.Skills, want)
	}
}

func TestLoadSkillFileDirSkipped(t *testing.T) {
	libDir := newMode(t)
	mkdir(t, filepath.Join(libDir, "demo"), "skills/bogus/SKILL.md")

	m, err := Load(libDir, "demo")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(m.Skills) != 0 {
		t.Fatalf("Skills = %#v, 期望空", m.Skills)
	}
}

func TestResolveSkipsTopLevelValidation(t *testing.T) {
	libDir := newMode(t)
	modeDir := filepath.Join(libDir, "demo")
	touch(t, modeDir, "foo.txt", "MODE.md", "skills/a/SKILL.md")

	m, err := Resolve(libDir, "demo")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if want := filepath.Join(modeDir, "MODE.md"); m.Prompt != want {
		t.Fatalf("Prompt = %q, 期望 %q", m.Prompt, want)
	}
	if want := []string{filepath.Join(modeDir, "skills/a")}; !reflect.DeepEqual(m.Skills, want) {
		t.Fatalf("Skills = %#v, 期望 %#v", m.Skills, want)
	}
	if _, err := Load(libDir, "demo"); !errors.Is(err, ErrInvalidContent) {
		t.Fatalf("Load = %v, 期望 ErrInvalidContent", err)
	}
}

func TestValidName(t *testing.T) {
	tests := []struct {
		name string
		ok   bool
	}{
		{"demo", true},
		{"a b", true},
		{"Demo", true},
		{".hidden", true},
		{"", false},
		{".", false},
		{"..", false},
		{"a/b", false},
		{"/", false},
	}
	for _, tt := range tests {
		if ValidName(tt.name) != tt.ok {
			t.Fatalf("ValidName(%q) = %v, 期望 %v", tt.name, !tt.ok, tt.ok)
		}
	}
}

func TestCreate(t *testing.T) {
	t.Run("骨架与权限", func(t *testing.T) {
		libDir := filepath.Join(t.TempDir(), ".amode", "modes")
		if err := Create(libDir, "demo"); err != nil {
			t.Fatalf("Create: %v", err)
		}
		modeDir := filepath.Join(libDir, "demo")
		checks := []struct {
			path string
			perm os.FileMode
		}{
			{libDir, 0o700},
			{modeDir, 0o700},
			{filepath.Join(modeDir, "skills"), 0o700},
			{filepath.Join(modeDir, "MODE.md"), 0o600},
		}
		for _, c := range checks {
			info, err := os.Stat(c.path)
			if err != nil {
				t.Fatalf("%s: %v", c.path, err)
			}
			if info.Mode().Perm() != c.perm {
				t.Fatalf("%s 权限 = %o, 期望 %o", c.path, info.Mode().Perm(), c.perm)
			}
		}
		info, err := os.Stat(filepath.Join(modeDir, "MODE.md"))
		if err != nil || info.Size() != 0 {
			t.Fatalf("提示词 = %v, %v, 期望空普通文件", info, err)
		}
		if _, err := Load(libDir, "demo"); err != nil {
			t.Fatalf("Load: %v", err)
		}
	})

	t.Run("已存在", func(t *testing.T) {
		libDir := newMode(t)
		touch(t, libDir, "demo/notes.txt")
		err := Create(libDir, "demo")
		if err == nil || !strings.Contains(err.Error(), "已存在") {
			t.Fatalf("Create = %v, 期望已存在", err)
		}
		if _, err := os.Stat(filepath.Join(libDir, "demo", "notes.txt")); err != nil {
			t.Fatalf("已有内容被改动: %v", err)
		}
	})

	t.Run("非法模式名", func(t *testing.T) {
		for _, name := range []string{"", ".", "..", "a/b"} {
			libDir := filepath.Join(t.TempDir(), ".amode", "modes")
			err := Create(libDir, name)
			if err == nil || !strings.Contains(err.Error(), "模式名") {
				t.Fatalf("Create(%q) = %v, 期望模式名非法", name, err)
			}
			if _, err := os.Stat(libDir); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("Create(%q) 创建了模式库: %v", name, err)
			}
		}
	})
}
