package bindings

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// root 返回解析过符号链接的临时目录，作为全部绝对路径期望值的基准。
func root(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadMissingFile(t *testing.T) {
	store := NewStore(filepath.Join(root(t), "amode", "bindings.json"))
	m, err := store.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if m == nil || len(m) != 0 {
		t.Fatalf("Load = %#v, 期望空 map", m)
	}
}

func TestLoad(t *testing.T) {
	tests := []struct {
		name string
		data string
		want map[string]string
	}{
		{"正常", `{"/repo":"demo"}`, map[string]string{"/repo": "demo"}},
		{"空对象", `{}`, map[string]string{}},
		{"顶层 null", `null`, map[string]string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(root(t), "bindings.json")
			if err := os.WriteFile(path, []byte(tt.data), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := NewStore(path).Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("Load = %#v, 期望 %#v", got, tt.want)
			}
		})
	}
}

func TestLoadRejectsInvalidContent(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{"语法错误", "{"},
		{"顶层数组", "[]"},
		{"值为数字", `{"a":1}`},
		{"值为 null", `{"a":null}`},
		{"值为布尔", `{"a":true}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(root(t), "bindings.json")
			if err := os.WriteFile(path, []byte(tt.data), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := NewStore(path).Load()
			if err == nil {
				t.Fatal("期望错误")
			}
			if !strings.Contains(err.Error(), path) {
				t.Fatalf("错误 %q 未包含文件路径", err)
			}
			got, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(got) != tt.data {
				t.Fatalf("文件被改写为 %q", got)
			}
		})
	}
}

func TestUpdateCreatesFile(t *testing.T) {
	dir := filepath.Join(root(t), "amode")
	store := NewStore(filepath.Join(dir, "bindings.json"))
	if err := store.Update(func(m map[string]string) error {
		m["/repo"] = "demo"
		return nil
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}

	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Fatalf("目录权限 = %o, 期望 700", perm)
	}
	fileInfo, err := os.Stat(store.Path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := fileInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("文件权限 = %o, 期望 600", perm)
	}
	lockInfo, err := os.Stat(store.Path + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	if perm := lockInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("锁文件权限 = %o, 期望 600", perm)
	}

	got, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"/repo": "demo"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Load = %#v, 期望 %#v", got, want)
	}
}

func TestUpdateKeepsFileOnCallbackError(t *testing.T) {
	path := filepath.Join(root(t), "bindings.json")
	const data = `{"/repo":"demo"}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	boom := fmt.Errorf("boom")
	err := NewStore(path).Update(func(map[string]string) error { return boom })
	if err != boom {
		t.Fatalf("Update = %v, 期望 %v", err, boom)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != data {
		t.Fatalf("文件被改写为 %q", got)
	}
}

func TestUpdateRefusesCorruptFile(t *testing.T) {
	path := filepath.Join(root(t), "bindings.json")
	const data = "{"
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	called := false
	if err := NewStore(path).Update(func(map[string]string) error {
		called = true
		return nil
	}); err == nil {
		t.Fatal("期望错误")
	}
	if called {
		t.Fatal("回调不应被调用")
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(got) != data {
		t.Fatalf("文件被改写为 %q", got)
	}
}

func TestUpdateClearsToEmptyObject(t *testing.T) {
	path := filepath.Join(root(t), "bindings.json")
	store := NewStore(path)
	if err := store.Update(func(m map[string]string) error {
		m["/repo"] = "demo"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(m map[string]string) error {
		delete(m, "/repo")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("文件应保留: %v", err)
	}
	if strings.TrimSpace(string(got)) != "{}" {
		t.Fatalf("文件内容 = %q, 期望 {}", got)
	}
}

func TestUpdateConcurrent(t *testing.T) {
	store := NewStore(filepath.Join(root(t), "amode", "bindings.json"))
	const n = 100
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			key := fmt.Sprintf("/repo/%d", i)
			errs <- store.Update(func(m map[string]string) error {
				m[key] = key
				return nil
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("Update: %v", err)
		}
	}
	m, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != n {
		t.Fatalf("len = %d, 期望 %d", len(m), n)
	}
	for i := range n {
		key := fmt.Sprintf("/repo/%d", i)
		if m[key] != key {
			t.Fatalf("%s = %q, 期望 %q", key, m[key], key)
		}
	}
}

func TestNormalize(t *testing.T) {
	base := root(t)
	dir := filepath.Join(base, "dir")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name string
		path string
		want string
	}{
		{"尾斜杠", dir + string(filepath.Separator), dir},
		{"符号链接", link, dir},
		{"不存在路径", filepath.Join(base, "gone") + string(filepath.Separator), filepath.Join(base, "gone")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Normalize(tt.path)
			if err != nil {
				t.Fatalf("Normalize: %v", err)
			}
			if got != tt.want {
				t.Fatalf("Normalize(%q) = %q, 期望 %q", tt.path, got, tt.want)
			}
		})
	}

	t.Run("相对路径", func(t *testing.T) {
		t.Chdir(base)
		got, err := Normalize("dir")
		if err != nil {
			t.Fatalf("Normalize: %v", err)
		}
		if got != dir {
			t.Fatalf("Normalize(\"dir\") = %q, 期望 %q", got, dir)
		}
	})
}
