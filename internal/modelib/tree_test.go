package modelib

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestDirHash(t *testing.T) {
	t.Run("同内容不同位置相等", func(t *testing.T) {
		a, b := t.TempDir(), t.TempDir()
		touch(t, a, "SKILL.md", "scripts/run.sh")
		touch(t, b, "SKILL.md", "scripts/run.sh")

		ha, err := DirHash(a)
		if err != nil {
			t.Fatal(err)
		}
		hb, err := DirHash(b)
		if err != nil {
			t.Fatal(err)
		}
		if ha != hb {
			t.Fatalf("摘要不同：%s vs %s", ha, hb)
		}
	})

	t.Run("内容或文件变化即不同", func(t *testing.T) {
		dir := t.TempDir()
		touch(t, dir, "SKILL.md")
		base, err := DirHash(dir)
		if err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("y"), 0o600); err != nil {
			t.Fatal(err)
		}
		changed, err := DirHash(dir)
		if err != nil {
			t.Fatal(err)
		}
		if changed == base {
			t.Fatal("改内容后摘要未变")
		}

		touch(t, dir, "extra.md")
		added, err := DirHash(dir)
		if err != nil {
			t.Fatal(err)
		}
		if added == changed {
			t.Fatal("加文件后摘要未变")
		}
	})

	t.Run("跳过非技能条目", func(t *testing.T) {
		a, b := t.TempDir(), t.TempDir()
		touch(t, a, "SKILL.md")
		touch(t, b, "SKILL.md", "metadata.json", ".git/config", "__pycache__/x.pyc")

		ha, err := DirHash(a)
		if err != nil {
			t.Fatal(err)
		}
		hb, err := DirHash(b)
		if err != nil {
			t.Fatal(err)
		}
		if ha != hb {
			t.Fatalf("被跳过的条目影响了摘要：%s vs %s", ha, hb)
		}
	})
}

func TestCopyTree(t *testing.T) {
	src := t.TempDir()
	touch(t, src, "SKILL.md", "scripts/run.sh", "metadata.json")
	dst := t.TempDir()

	if err := CopyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	want := []string{". 755", "SKILL.md 600 x", "scripts 700", "scripts/run.sh 600 x"}
	if got := list(t, dst); !reflect.DeepEqual(got, want) {
		t.Fatalf("复制结果 = %q, 期望 %q", got, want)
	}
	a, err := DirHash(src)
	if err != nil {
		t.Fatal(err)
	}
	b, err := DirHash(dst)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatalf("复制后摘要不同：%s vs %s", a, b)
	}
}
