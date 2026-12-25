package projwrite

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestManifest(t *testing.T) {
	t.Run("往返", func(t *testing.T) {
		state := t.TempDir()
		want := &Manifest{
			Mode:       "demo",
			Skills:     []Entry{{Name: "tdd", Hash: "abc", Origin: OriginWritten}},
			PromptHash: "def",
			Created:    []string{"AGENTS.md"},
		}
		if err := save(state, want); err != nil {
			t.Fatal(err)
		}
		got, err := load(state)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("load = %#v, 期望 %#v", got, want)
		}
	})

	t.Run("缺失返回 nil", func(t *testing.T) {
		got, err := load(t.TempDir())
		if err != nil || got != nil {
			t.Fatalf("load = %#v, %v, 期望 nil, nil", got, err)
		}
	})

	t.Run("损坏", func(t *testing.T) {
		tests := map[string]string{
			"不是 JSON":      "nope",
			"缺 mode":       `{}`,
			"mode 类型错":     `{"mode": 1}`,
			"技能名含路径":       `{"mode":"m","skills":[{"name":"a/b","hash":"h","origin":"written"}]}`,
			"技能名是双点":       `{"mode":"m","skills":[{"name":"..","hash":"h","origin":"written"}]}`,
			"技能名为空":        `{"mode":"m","skills":[{"name":"","hash":"h","origin":"written"}]}`,
			"技能名重复":        `{"mode":"m","skills":[{"name":"a","hash":"h","origin":"written"},{"name":"a","hash":"h","origin":"external"}]}`,
			"来源非法":         `{"mode":"m","skills":[{"name":"a","hash":"h","origin":"kept"}]}`,
			"created 绝对路径": `{"mode":"m","skills":[],"created":["/etc/passwd"]}`,
			"created 当前目录": `{"mode":"m","skills":[],"created":["."]}`,
			"created 未白名单": `{"mode":"m","skills":[],"created":["notes.txt"]}`,
		}
		for name, data := range tests {
			t.Run(name, func(t *testing.T) {
				state := t.TempDir()
				if err := os.WriteFile(filepath.Join(state, ManifestName), []byte(data), 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := load(state); err == nil || !strings.Contains(err.Error(), "损坏") {
					t.Fatalf("load(%s) = %v, 期望损坏错误", data, err)
				}
			})
		}
	})

	t.Run("内容相同时不重写", func(t *testing.T) {
		state := t.TempDir()
		if err := save(state, &Manifest{Mode: "demo", Skills: []Entry{}}); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(state, ManifestName)
		before, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := save(state, &Manifest{Mode: "demo"}); err != nil {
			t.Fatal(err)
		}
		after, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !after.ModTime().Equal(before.ModTime()) {
			t.Fatal("内容未变化却重写了清单")
		}
	})
}

func TestFindBlock(t *testing.T) {
	tests := []struct {
		name string
		data string
		ok   bool
		body string
		err  string
	}{
		{"无块", "项目说明\n", false, "", ""},
		{"空文件", "", false, "", ""},
		{"单块", "前言\n<!-- amode:begin mode=demo -->\n提示\n<!-- amode:end -->\n后记\n", true, "提示\n", ""},
		{"缺结束行", "<!-- amode:begin mode=demo -->\n提示\n", false, "", "缺少结束行"},
		{"缺起始行", "<!-- amode:end -->\n", false, "", "缺少起始行"},
		{"边界错序", "<!-- amode:begin mode=a -->\n<!-- amode:begin mode=b -->\n<!-- amode:end -->\n", false, "", "嵌套"},
		{"多个块", "<!-- amode:begin mode=a -->\n<!-- amode:end -->\n<!-- amode:begin mode=b -->\n<!-- amode:end -->\n", false, "", "多个标记块"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok, err := findBlock([]byte(tt.data))
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("findBlock = %v, 期望含 %q", err, tt.err)
				}
				return
			}
			if err != nil || ok != tt.ok {
				t.Fatalf("findBlock = %v, %v, 期望 ok=%v", err, ok, tt.ok)
			}
			if ok && got.body != tt.body {
				t.Fatalf("body = %q, 期望 %q", got.body, tt.body)
			}
		})
	}
}

func TestBlockEdit(t *testing.T) {
	plain := []byte("项目说明\n")
	withBlock, added := appendBlock(plain, "demo", "提示\n")
	want := "项目说明\n<!-- amode:begin mode=demo -->\n提示\n<!-- amode:end -->\n"
	if string(withBlock) != want || added {
		t.Fatalf("appendBlock = %q, %v, 期望 %q, false", withBlock, added, want)
	}
	padded, added := appendBlock([]byte("无换行"), "demo", "提示\n")
	if got, want := string(padded), "无换行\n<!-- amode:begin mode=demo -->\n提示\n<!-- amode:end -->\n"; got != want || !added {
		t.Fatalf("appendBlock 补换行 = %q, %v", got, added)
	}

	cur, ok, err := findBlock(withBlock)
	if err != nil || !ok {
		t.Fatalf("findBlock = %v, %v", err, ok)
	}
	if got := string(replaceBlock(withBlock, cur, "other", "新提示\n")); got != "项目说明\n<!-- amode:begin mode=other -->\n新提示\n<!-- amode:end -->\n" {
		t.Fatalf("replaceBlock = %q", got)
	}
	if got := string(removeBlock(withBlock, cur, false)); got != string(plain) {
		t.Fatalf("removeBlock = %q, 期望 %q", got, plain)
	}
	cur, _, err = findBlock(padded)
	if err != nil {
		t.Fatal(err)
	}
	if got := string(removeBlock(padded, cur, true)); got != "无换行" {
		t.Fatalf("removeBlock 回收换行 = %q", got)
	}
}

func TestExtractPrompt(t *testing.T) {
	tests := []struct {
		name string
		data string
		want string
		err  string
	}{
		{"整份", "项目说明\n", "项目说明\n", ""},
		{"空内容", "", "", ""},
		{"标记块", "前言\n<!-- amode:begin mode=demo -->\n提示\n<!-- amode:end -->\n后记\n", "提示\n", ""},
		{"空标记块", "<!-- amode:begin mode=demo -->\n<!-- amode:end -->\n", "", ""},
		{"缺结束行", "<!-- amode:begin mode=demo -->\n提示\n", "", "缺少结束行"},
		{"多个块", "<!-- amode:begin mode=a -->\n<!-- amode:end -->\n<!-- amode:begin mode=b -->\n<!-- amode:end -->\n", "", "多个标记块"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ExtractPrompt([]byte(tt.data))
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Fatalf("ExtractPrompt = %v, 期望含 %q", err, tt.err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("ExtractPrompt = %q, %v, 期望 %q", got, err, tt.want)
			}
		})
	}
}
