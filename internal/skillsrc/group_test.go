package skillsrc

import (
	"path/filepath"
	"testing"
)

// groupOf 取一次发现的「仓库内路径 → 分组名」。
func groupOf(t *testing.T, root string) map[string]string {
	t.Helper()
	found, err := Discover(root)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	got := make(map[string]string, len(found))
	for _, skill := range found {
		got[skill.Path] = skill.Group
	}
	return got
}

func TestDiscoverGroups(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		want  map[string]string
	}{
		{
			name: "按父目录名分组",
			files: map[string]string{
				"skills/engineering/tdd/SKILL.md":    "x",
				"skills/engineering/loose/SKILL.md":  "x",
				"skills/productivity/grill/SKILL.md": "x",
			},
			want: map[string]string{
				"skills/engineering/tdd":    "Engineering",
				"skills/engineering/loose":  "Engineering",
				"skills/productivity/grill": "Productivity",
			},
		},
		{
			name: "kebab 组名标题化",
			files: map[string]string{
				"skills/code-review/lint/SKILL.md": "x",
				"skills/code-review/test/SKILL.md": "x",
			},
			want: map[string]string{
				"skills/code-review/lint": "Code Review",
				"skills/code-review/test": "Code Review",
			},
		},
		{
			name: "仓库根直属归其他",
			files: map[string]string{
				"skills/engineering/tdd/SKILL.md": "x",
				"top/SKILL.md":                    "x",
				"another/SKILL.md":                "x",
			},
			want: map[string]string{
				"skills/engineering/tdd": "Engineering",
				"top":                    "其他",
				"another":                "其他",
			},
		},
		{
			name: "skills 子目录归 Skills",
			files: map[string]string{
				"skills/flat/SKILL.md": "x",
			},
			want: map[string]string{"skills/flat": "Skills"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := groupOf(t, tree(t, tt.files))
			for path, want := range tt.want {
				if got[path] != want {
					t.Fatalf("%s 分组 = %q, 期望 %q（全部 %v）", path, got[path], want, got)
				}
			}
			if len(got) != len(tt.want) {
				t.Fatalf("发现 %d 个技能, 期望 %d（%v）", len(got), len(tt.want), got)
			}
		})
	}
}

func TestDescription(t *testing.T) {
	root := tree(t, map[string]string{
		"named/SKILL.md":   "---\nname: named\ndescription: \"一行说明\"\n---\n",
		"empty/SKILL.md":   "# 无 frontmatter\n",
		"blank/SKILL.md":   "---\nname: blank\n---\n",
		"readme/README.md": "x",
	})
	tests := map[string]string{
		"named":   "一行说明",
		"empty":   "",
		"blank":   "",
		"readme":  "",
		"missing": "",
	}
	for dir, want := range tests {
		if got := Description(filepath.Join(root, dir)); got != want {
			t.Fatalf("Description(%s) = %q, 期望 %q", dir, got, want)
		}
	}
}
