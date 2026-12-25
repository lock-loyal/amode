package modelib

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const mcpKey = "mcpServers"

var errDuplicateKey = errors.New("重复键")

// MCPConfig 是已校验的 mcp.json 内容：服务器名到服务器 JSON 对象。
type MCPConfig struct {
	Servers map[string]json.RawMessage
}

// ParseMCP 解析并严格校验统一 mcp.json 内容。
func ParseMCP(data []byte) (MCPConfig, error) {
	top, err := decodeObject(data, "顶层")
	if err != nil {
		return MCPConfig{}, err
	}
	for _, key := range sortedKeys(top) {
		if key != mcpKey {
			return MCPConfig{}, fmt.Errorf("顶层键 %q 不支持", key)
		}
	}
	rawServers, ok := top[mcpKey]
	if !ok {
		return MCPConfig{}, errors.New("缺少 mcpServers")
	}
	rawMap, err := decodeObject(rawServers, mcpKey)
	if err != nil {
		return MCPConfig{}, err
	}
	servers := make(map[string]json.RawMessage, len(rawMap))
	seen := make(map[string]string, len(rawMap))
	for _, name := range sortedKeys(rawMap) {
		if !validMCPServerName(name) {
			return MCPConfig{}, invalidMCPServerNameError(name)
		}
		norm := normalizedMCPName(name)
		if prev, ok := seen[norm]; ok {
			return MCPConfig{}, fmt.Errorf("服务器名 %q 与 %q 归一后重名", prev, name)
		}
		seen[norm] = name
		raw := rawMap[name]
		if err := validateMCPServer(name, raw); err != nil {
			return MCPConfig{}, err
		}
		servers[name] = raw
	}
	return MCPConfig{Servers: servers}, nil
}

// Names 返回服务器名字典序；无服务器返回 nil。
func (c MCPConfig) Names() []string {
	if len(c.Servers) == 0 {
		return nil
	}
	names := make([]string, 0, len(c.Servers))
	for name := range c.Servers {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func sortedKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func decodeObject(raw json.RawMessage, label string) (map[string]json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, fmt.Errorf("%s必须是对象", label)
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	if tok, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("%s无效：%v", label, err)
	} else if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, fmt.Errorf("%s必须是对象", label)
	}
	fields := map[string]json.RawMessage{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("%s无效：%v", label, err)
		}
		key, ok := tok.(string)
		if !ok {
			return nil, fmt.Errorf("%s无效：对象键必须是字符串", label)
		}
		if _, dup := fields[key]; dup {
			return nil, fmt.Errorf("%s包含%w %q", label, errDuplicateKey, key)
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, fmt.Errorf("%s无效：%v", label, err)
		}
		fields[key] = value
	}
	if _, err := dec.Token(); err != nil {
		return nil, fmt.Errorf("%s无效：%v", label, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, fmt.Errorf("%s无效：存在尾随内容", label)
		}
		return nil, fmt.Errorf("%s无效：%v", label, err)
	}
	return fields, nil
}

// DecodeJSONObject 解析 JSON 对象并拒绝重复键与尾随内容。
func DecodeJSONObject(raw []byte, label string) (map[string]json.RawMessage, error) {
	return decodeObject(json.RawMessage(raw), label)
}

// SortedJSONKeys 返回 RawMessage 映射的字典序键列表。
func SortedJSONKeys(m map[string]json.RawMessage) []string { return sortedKeys(m) }

// ValidMCPServerName 报告 name 是否为合法的 MCP 服务器名。
func ValidMCPServerName(name string) bool { return validMCPServerName(name) }

// NormalizeMCPServerName 返回用于重名判断的归一化服务器名。
func NormalizeMCPServerName(name string) string { return normalizedMCPName(name) }

// IsPortableMCPField 报告字段名是否为统一 MCP 服务器条目的可移植字段。
func IsPortableMCPField(name string) bool { return mcpPortableFields[name] }

func validMCPServerName(name string) bool {
	if name == "" || name[0] == '-' {
		return false
	}
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func invalidMCPServerNameError(name string) error {
	return fmt.Errorf("服务器名 %q 非法（只允许字母、数字、_ 与 -，且不得以 - 开头）", name)
}

func normalizedMCPName(name string) string {
	return strings.ReplaceAll(name, "-", "_")
}

// mcpPortableFieldOrder 是统一 MCP 服务器条目可移植字段的唯一有序清单。
var mcpPortableFieldOrder = []string{"command", "args", "env", "cwd", "url", "headers", "enabled"}

var mcpPortableFields = func() map[string]bool {
	m := make(map[string]bool, len(mcpPortableFieldOrder))
	for _, name := range mcpPortableFieldOrder {
		m[name] = true
	}
	return m
}()

// PortableMCPFields 返回统一 MCP 服务器可移植字段名（固定顺序）的副本。
func PortableMCPFields() []string {
	return append([]string(nil), mcpPortableFieldOrder...)
}

func validateMCPServer(name string, raw json.RawMessage) error {
	label := fmt.Sprintf("服务器 %q", name)
	fields, err := decodeObject(raw, label)
	if err != nil {
		return err
	}
	hasCommand, hasURL := false, false
	for _, key := range sortedKeys(fields) {
		value := fields[key]
		switch key {
		case "command":
			if _, err := decodeString(value, label+" 的 command"); err != nil {
				return err
			}
			hasCommand = true
		case "url":
			if _, err := decodeString(value, label+" 的 url"); err != nil {
				return err
			}
			hasURL = true
		case "cwd":
			if _, err := decodeString(value, label+" 的 cwd"); err != nil {
				return err
			}
		case "args":
			if err := checkStringArray(value, label+" 的 args"); err != nil {
				return err
			}
		case "env", "headers":
			if err := checkStringMap(value, label+" 的 "+key); err != nil {
				return err
			}
		case "enabled":
			if err := checkBool(value, label+" 的 enabled"); err != nil {
				return err
			}
		case "pi", "codex":
			if err := checkBackendObject(value, label+" 的 "+key); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%s 的字段 %q 不支持", label, key)
		}
	}
	if hasCommand == hasURL {
		return fmt.Errorf("%s 必须且只能包含 command 或 url 之一", label)
	}
	return nil
}

func checkBackendObject(raw json.RawMessage, label string) error {
	fields, err := decodeObject(raw, label)
	if err != nil {
		return err
	}
	for _, key := range sortedKeys(fields) {
		if mcpPortableFields[key] {
			return fmt.Errorf("%s 不得包含可移植字段 %q", label, key)
		}
	}
	return nil
}

func decodeString(raw json.RawMessage, label string) (string, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", fmt.Errorf("%s 必须是字符串", label)
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return "", fmt.Errorf("%s 必须是字符串", label)
	}
	return s, nil
}

func checkStringArray(raw json.RawMessage, label string) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '[' {
		return fmt.Errorf("%s 必须是字符串数组", label)
	}
	var items []json.RawMessage
	if err := json.Unmarshal(trimmed, &items); err != nil {
		return fmt.Errorf("%s 必须是字符串数组", label)
	}
	for _, item := range items {
		if _, err := decodeString(item, label); err != nil {
			return fmt.Errorf("%s 必须是字符串数组", label)
		}
	}
	return nil
}

func checkStringMap(raw json.RawMessage, label string) error {
	fields, err := decodeObject(raw, label)
	if err != nil {
		if errors.Is(err, errDuplicateKey) {
			return err
		}
		return fmt.Errorf("%s 必须是字符串映射", label)
	}
	for _, key := range sortedKeys(fields) {
		if _, err := decodeString(fields[key], label); err != nil {
			return fmt.Errorf("%s 必须是字符串映射", label)
		}
	}
	return nil
}

func checkBool(raw json.RawMessage, label string) error {
	switch string(bytes.TrimSpace(raw)) {
	case "true", "false":
		return nil
	default:
		return fmt.Errorf("%s 必须是布尔值", label)
	}
}

// readMCP 读取并校验模式目录下的 mcp.json；文件缺失表示无 MCP。
func readMCP(dir string) (string, []string, error) {
	path := filepath.Join(dir, mcpName)
	_, _, cfg, ok, err := readMCPFile(path)
	if err != nil {
		return "", nil, err
	}
	if !ok {
		return "", nil, nil
	}
	return path, cfg.Names(), nil
}

// readMCPFile 读取并校验 mcp.json；ok=false 表示文件不存在。
func readMCPFile(path string) ([]byte, os.FileMode, MCPConfig, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, MCPConfig{}, false, nil
	}
	if err != nil {
		return nil, 0, MCPConfig{}, false, fmt.Errorf("%w：%s：%v", ErrInvalidContent, path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, MCPConfig{}, false, fmt.Errorf("%w：%s 不是普通文件", ErrInvalidContent, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, MCPConfig{}, false, fmt.Errorf("%w：%s 不可读：%v", ErrInvalidContent, path, err)
	}
	cfg, err := ParseMCP(data)
	if err != nil {
		return nil, 0, MCPConfig{}, false, fmt.Errorf("%w：%s：%v", ErrInvalidContent, path, err)
	}
	return data, info.Mode().Perm(), cfg, true, nil
}

type mcpFile struct {
	Servers map[string]json.RawMessage `json:"mcpServers"`
}

// EncodeMCP 以统一 2 空格缩进与尾换行编码 mcp.json。
func EncodeMCP(servers map[string]json.RawMessage) ([]byte, error) {
	if servers == nil {
		servers = map[string]json.RawMessage{}
	}
	data, err := json.MarshalIndent(mcpFile{Servers: servers}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
