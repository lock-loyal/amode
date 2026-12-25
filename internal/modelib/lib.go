// Package modelib 扫描并校验模式库。
package modelib

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Mode 是模式目录及其资源。
type Mode struct {
	Name       string   // 模式目录名
	Dir        string   // 绝对路径
	Prompt     string   // MODE.md 绝对路径；空表示无提示词
	Skills     []string // 技能目录绝对路径，字典序
	MCP        string   // mcp.json 绝对路径；空表示无 MCP 文件
	MCPServers []string // MCP 服务器名，字典序
}

var (
	ErrNotFound       = errors.New("模式不存在")
	ErrInvalidContent = errors.New("模式内容非法")
)

const (
	promptName       = "MODE.md"
	legacyPromptName = "APPEND_SYSTEM.md"
	skillsName       = "skills"
	skillFile        = "SKILL.md"
	mcpName          = "mcp.json"
)

// List 返回模式库中的模式目录名，按字节序。
func List(libDir string) ([]string, error) {
	entries, err := os.ReadDir(libDir)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue // 点前缀是卸载/删除的临时目录
		}
		if IsDir(filepath.Join(libDir, entry.Name())) {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

// Load 校验模式目录并返回其资源。
func Load(libDir, name string) (Mode, error) {
	m, err := Resolve(libDir, name)
	if err != nil {
		return Mode{}, err
	}
	if err := checkEntries(m.Dir); err != nil {
		return Mode{}, err
	}
	return m, nil
}

// Resolve 收集模式的提示词、技能与 MCP 配置，不校验顶层条目。
func Resolve(libDir, name string) (Mode, error) {
	dir, err := ModeDir(libDir, name)
	if err != nil {
		return Mode{}, err
	}
	m := Mode{Name: name, Dir: dir}
	if m.Prompt, err = promptPath(dir); err != nil {
		return Mode{}, err
	}
	if m.Skills, err = Skills(dir); err != nil {
		return Mode{}, err
	}
	if m.MCP, m.MCPServers, err = readMCP(dir); err != nil {
		return Mode{}, err
	}
	return m, nil
}

// ValidName 报告模式名是否合法：非空、非 . 或 ..、不含路径分隔符。
func ValidName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsRune(name, filepath.Separator)
}

// Create 在模式库中新建模式，含 skills/ 与空提示词文件；库缺失时按 0700 创建。
func Create(libDir, name string) error {
	if !ValidName(name) {
		return fmt.Errorf("模式名 %q 非法（不得为空、.、.. 或含路径分隔符）", name)
	}
	if err := os.MkdirAll(libDir, 0o700); err != nil {
		return err
	}
	dir := filepath.Join(libDir, name)
	if err := os.Mkdir(dir, 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("模式 %s 已存在", name)
		}
		return err
	}
	if err := os.Mkdir(filepath.Join(dir, skillsName), 0o700); err != nil {
		os.RemoveAll(dir)
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, promptName), nil, 0o600); err != nil {
		os.RemoveAll(dir)
		return err
	}
	return nil
}

// ModeDir 返回模式目录的绝对路径；模式不存在时返回 ErrNotFound。
func ModeDir(libDir, name string) (string, error) {
	if !ValidName(name) {
		return "", ErrNotFound
	}
	dir, err := filepath.Abs(filepath.Join(libDir, name))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", ErrNotFound
	}
	return dir, nil
}

func checkEntries(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || name == promptName || name == skillsName || name == mcpName {
			continue
		}
		if name == legacyPromptName {
			return fmt.Errorf("%w：检测到旧名 %s，请重命名为 %s", ErrInvalidContent, legacyPromptName, promptName)
		}
		return fmt.Errorf("%w：顶层条目 %q 不在白名单内", ErrInvalidContent, name)
	}
	return nil
}

func promptPath(dir string) (string, error) {
	path := filepath.Join(dir, promptName)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("%w：%s：%v", ErrInvalidContent, path, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w：%s 不是普通文件", ErrInvalidContent, path)
	}
	file, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("%w：%s 不可读：%v", ErrInvalidContent, path, err)
	}
	file.Close()
	return path, nil
}

// Skills 返回模式目录下含普通文件 SKILL.md 的技能目录，字典序。
func Skills(modeDir string) ([]string, error) {
	root := filepath.Join(modeDir, skillsName)
	info, err := os.Stat(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w：%s 不是目录", ErrInvalidContent, root)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var skills []string
	for _, entry := range entries {
		path := filepath.Join(root, entry.Name())
		if !IsDir(path) {
			continue
		}
		info, err := os.Stat(filepath.Join(path, skillFile))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		skills = append(skills, path)
	}
	sort.Strings(skills)
	return skills, nil
}

// IsDir 按解析符号链接后的类型判定目录。
func IsDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
