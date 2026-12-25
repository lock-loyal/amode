// Package bindings 读写全局绑定记录。
package bindings

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"

	"amode/internal/atomicfile"
)

type Store struct{ Path string }

func NewStore(path string) *Store { return &Store{Path: path} }

// Normalize 返回绑定键：绝对路径、解析符号链接、无尾部斜杠。
func Normalize(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return resolved, nil
	}
	return abs, nil
}

func (s *Store) Load() (map[string]string, error) {
	data, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", s.Path, err)
	}
	m := make(map[string]string, len(raw))
	for k, v := range raw {
		if len(v) == 0 || v[0] != '"' {
			return nil, fmt.Errorf("%s: 绑定 %q 的值不是字符串", s.Path, k)
		}
		var value string
		if err := json.Unmarshal(v, &value); err != nil {
			return nil, fmt.Errorf("%s: 绑定 %q: %w", s.Path, k, err)
		}
		m[k] = value
	}
	return m, nil
}

func (s *Store) Update(fn func(map[string]string) error) error {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(s.Path+".lock", os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)

	m, err := s.Load()
	if err != nil {
		return err
	}
	if err := fn(m); err != nil {
		return err
	}
	return s.write(m)
}

func (s *Store) write(m map[string]string) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Write(s.Path, append(data, '\n'), 0o600)
}
