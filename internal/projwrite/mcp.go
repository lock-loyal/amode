package projwrite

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
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"

	"amode/internal/modelib"
)

// 项目内 MCP 配置的位置与备份布局。
const (
	PiDirRel        = ".pi"
	PiMCPRel        = ".pi/mcp.json"
	CodexDirRel     = ".codex"
	CodexConfigRel  = ".codex/config.toml"
	MCPBackupsName  = "mcp-backups" // 位于 <state> 下，独立于技能备份 backups/<技能名>
	mcpBackendPi    = "pi"
	mcpBackendCodex = "codex"
)

// MCPEntry 是清单中的一项 MCP 服务器。
type MCPEntry struct {
	Name      string `json:"name"`
	PiHash    string `json:"piHash"`
	CodexHash string `json:"codexHash"`
	Origin    string `json:"origin"`
}

// renderedMCPServer 是一个统一服务器条目转译到两后端后的结果。
type renderedMCPServer struct {
	Name      string
	Codex     map[string]any
	PiRaw     json.RawMessage
	PiHash    string
	CodexHash string
}

// readModeMCPConfig 读取模式的 mcp.json；没有 MCP 文件时返回空配置。
func readModeMCPConfig(m modelib.Mode) (modelib.MCPConfig, error) {
	if m.MCP == "" {
		return modelib.MCPConfig{Servers: map[string]json.RawMessage{}}, nil
	}
	data, err := os.ReadFile(m.MCP)
	if err != nil {
		return modelib.MCPConfig{}, fmt.Errorf("读取 %s 失败：%v", m.MCP, err)
	}
	cfg, err := modelib.ParseMCP(data)
	if err != nil {
		return modelib.MCPConfig{}, fmt.Errorf("%s：%v", m.MCP, err)
	}
	return cfg, nil
}

// renderModeMCP 把模式 MCP 服务器按名称字典序渲染到两后端；无服务器返回 nil。
func renderModeMCP(m modelib.Mode) ([]renderedMCPServer, error) {
	cfg, err := readModeMCPConfig(m)
	if err != nil {
		return nil, err
	}
	if len(cfg.Servers) == 0 {
		return nil, nil
	}
	names := cfg.Names()
	out := make([]renderedMCPServer, 0, len(names))
	for _, name := range names {
		rendered, err := renderMCPServer(name, cfg.Servers[name])
		if err != nil {
			return nil, err
		}
		out = append(out, rendered)
	}
	return out, nil
}

// renderMCPServer 按规格把统一服务器条目转译为 Pi 与 Codex 两后端条目。
func renderMCPServer(name string, raw json.RawMessage) (renderedMCPServer, error) {
	fail := func(err error) (renderedMCPServer, error) {
		return renderedMCPServer{}, fmt.Errorf("MCP 服务器 %q：%v", name, err)
	}
	decoded, err := decodeJSONValue(raw)
	if err != nil {
		return fail(err)
	}
	fields, ok := decoded.(map[string]any)
	if !ok {
		return fail(errors.New("条目必须是对象"))
	}
	piEntry := map[string]any{}
	codexEntry := map[string]any{}

	for _, key := range []string{"command", "args", "cwd", "url", "enabled"} {
		value, ok := fields[key]
		if !ok {
			continue
		}
		piEntry[key] = value
		tomlValue, err := toTOMLValue(value)
		if err != nil {
			return fail(fmt.Errorf("%s：%v", key, err))
		}
		codexEntry[key] = tomlValue
	}

	if value, ok := fields["env"]; ok {
		piEntry["env"] = value
		envMap, ok := value.(map[string]any)
		if !ok {
			return fail(errors.New("env 必须是字符串映射"))
		}
		literals := map[string]any{}
		var envVars []string
		for _, key := range sortedAnyKeys(envMap) {
			value, ok := envMap[key].(string)
			if !ok {
				return fail(fmt.Errorf("env.%s 必须是字符串", key))
			}
			isRef, varName, err := classifyEnvValue(value)
			if err != nil {
				return fail(fmt.Errorf("env.%s：%v", key, err))
			}
			if isRef {
				if key != varName {
					return fail(fmt.Errorf("env 键名 %q 与变量名 %q 不同，Codex 无法表达", key, varName))
				}
				envVars = append(envVars, key)
				continue
			}
			literals[key] = value
		}
		if len(literals) > 0 {
			codexEntry["env"] = literals
		}
		if len(envVars) > 0 {
			sort.Strings(envVars)
			codexEntry["env_vars"] = envVars
		}
	}

	if value, ok := fields["headers"]; ok {
		piEntry["headers"] = value
		headerMap, ok := value.(map[string]any)
		if !ok {
			return fail(errors.New("headers 必须是字符串映射"))
		}
		literals := map[string]any{}
		envHeaders := map[string]any{}
		for _, key := range sortedAnyKeys(headerMap) {
			value, ok := headerMap[key].(string)
			if !ok {
				return fail(fmt.Errorf("headers.%s 必须是字符串", key))
			}
			isRef, varName, err := classifyEnvValue(value)
			if err != nil {
				return fail(fmt.Errorf("headers.%s：%v", key, err))
			}
			if isRef {
				envHeaders[key] = varName
				continue
			}
			literals[key] = value
		}
		if len(literals) > 0 {
			codexEntry["http_headers"] = literals
		}
		if len(envHeaders) > 0 {
			codexEntry["env_http_headers"] = envHeaders
		}
	}

	if value, ok := fields["pi"]; ok {
		piFields, ok := value.(map[string]any)
		if !ok {
			return fail(errors.New("pi 必须是对象"))
		}
		for _, key := range sortedAnyKeys(piFields) {
			if _, dup := piEntry[key]; dup {
				return fail(fmt.Errorf("pi 字段 %q 与转译字段冲突", key))
			}
			piEntry[key] = piFields[key]
		}
	}

	if value, ok := fields["codex"]; ok {
		codexFields, ok := value.(map[string]any)
		if !ok {
			return fail(errors.New("codex 必须是对象"))
		}
		for _, key := range sortedAnyKeys(codexFields) {
			if _, dup := codexEntry[key]; dup {
				return fail(fmt.Errorf("codex 字段 %q 与转译字段冲突", key))
			}
			tomlValue, err := toTOMLValue(codexFields[key])
			if err != nil {
				return fail(fmt.Errorf("codex.%s：%v", key, err))
			}
			codexEntry[key] = tomlValue
		}
	}

	piRaw, err := json.Marshal(piEntry)
	if err != nil {
		return fail(fmt.Errorf("Pi 条目无法编码：%v", err))
	}
	piHash, err := canonicalHash(piEntry)
	if err != nil {
		return fail(fmt.Errorf("Pi 条目无法计算摘要：%v", err))
	}
	codexHash, err := canonicalHash(codexEntry)
	if err != nil {
		return fail(fmt.Errorf("Codex 条目无法计算摘要：%v", err))
	}
	return renderedMCPServer{
		Name:      name,
		Codex:     codexEntry,
		PiRaw:     piRaw,
		PiHash:    piHash,
		CodexHash: codexHash,
	}, nil
}

// classifyEnvValue 区分字面量与整值 ${VAR} 引用；Codex 无法表达的引用报错。
func classifyEnvValue(value string) (bool, string, error) {
	if strings.HasPrefix(value, "!") {
		return false, "", errors.New("Codex 无法表达 ! 命令替换")
	}
	if name, ok := wholeEnvRef(value); ok {
		return true, name, nil
	}
	if strings.Contains(value, "${") {
		return false, "", errors.New("Codex 无法表达文本内嵌 ${VAR} 引用")
	}
	return false, "", nil
}

// wholeEnvRef 解析整值 ${VAR} 引用。
func wholeEnvRef(value string) (string, bool) {
	if len(value) < 4 || !strings.HasPrefix(value, "${") || !strings.HasSuffix(value, "}") {
		return "", false
	}
	name := value[2 : len(value)-1]
	if name == "" {
		return "", false
	}
	for i, r := range name {
		if i == 0 {
			if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z') {
				return "", false
			}
			continue
		}
		if !(r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return "", false
		}
	}
	return name, true
}

// toTOMLValue 把 JSON 解码值转成 go-toml 可编码的值。
func toTOMLValue(value any) (any, error) {
	switch v := value.(type) {
	case nil:
		return nil, errors.New("Codex 不支持 null 值")
	case json.Number:
		text := string(v)
		if !strings.ContainsAny(text, ".eE") {
			n, err := strconv.ParseInt(text, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("整数 %s 超出 int64 范围", text)
			}
			return n, nil
		}
		f, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return nil, fmt.Errorf("数字 %q 无法转为 TOML", text)
		}
		return f, nil
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			converted, err := toTOMLValue(item)
			if err != nil {
				return nil, fmt.Errorf("%s：%v", key, err)
			}
			out[key] = converted
		}
		return out, nil
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			converted, err := toTOMLValue(item)
			if err != nil {
				return nil, err
			}
			out[i] = converted
		}
		return out, nil
	default:
		return value, nil
	}
}

// canonicalHash 返回值的规范化 JSON 的 SHA-256 摘要。
func canonicalHash(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return hashString(string(data)), nil
}

// canonicalJSONLine 返回值的规范化 JSON 加尾换行。
func canonicalJSONLine(value any) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// sortedAnyKeys 返回字符串键的字典序列表。
func sortedAnyKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// decodeJSONValue 用 UseNumber 解析单个 JSON 值。
func decodeJSONValue(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(bytes.TrimSpace(data)))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		return nil, fmt.Errorf("不是合法 JSON：%v", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		if err == nil {
			return nil, errors.New("不是合法 JSON：存在尾随内容")
		}
		return nil, fmt.Errorf("不是合法 JSON：%v", err)
	}
	return value, nil
}

// piMCPState 是项目 .pi/mcp.json 的读取结果。
type piMCPState struct {
	exists  bool
	data    []byte
	top     map[string]json.RawMessage
	servers map[string]json.RawMessage
}

// readPiMCP 读取并校验项目 .pi/mcp.json；文件缺失表示没有条目。
func readPiMCP(project string) (piMCPState, error) {
	state := piMCPState{
		top:     map[string]json.RawMessage{},
		servers: map[string]json.RawMessage{},
	}
	path := filepath.Join(project, PiMCPRel)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return piMCPState{}, fmt.Errorf("读取 %s 失败：%v", PiMCPRel, err)
	}
	if !info.Mode().IsRegular() {
		return piMCPState{}, fmt.Errorf("%s 不是普通文件", PiMCPRel)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return piMCPState{}, fmt.Errorf("读取 %s 失败：%v", PiMCPRel, err)
	}
	state.exists, state.data = true, data

	top, err := modelib.DecodeJSONObject(data, PiMCPRel)
	if err != nil {
		return piMCPState{}, err
	}
	state.top = top
	if raw, ok := top["mcpServers"]; ok {
		servers, err := modelib.DecodeJSONObject(raw, PiMCPRel+" 的 mcpServers")
		if err != nil {
			return piMCPState{}, err
		}
		for _, name := range modelib.SortedJSONKeys(servers) {
			if _, err := modelib.DecodeJSONObject(servers[name], fmt.Sprintf("%s 的 mcpServers.%s", PiMCPRel, name)); err != nil {
				return piMCPState{}, err
			}
		}
		state.servers = servers
	}
	return state, nil
}

// encode 生成保留未知顶层键的 .pi/mcp.json 内容（2 空格缩进与尾换行）。
func (s piMCPState) encode(servers map[string]json.RawMessage) ([]byte, error) {
	top := make(map[string]json.RawMessage, len(s.top)+1)
	for key, value := range s.top {
		top[key] = value
	}
	if servers == nil {
		servers = map[string]json.RawMessage{}
	}
	raw, err := json.Marshal(servers)
	if err != nil {
		return nil, err
	}
	top["mcpServers"] = raw
	data, err := json.MarshalIndent(top, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// hashPiEntry 返回 Pi 条目原始 JSON 的规范化摘要。
func hashPiEntry(raw json.RawMessage) (string, error) {
	value, err := decodeJSONValue(raw)
	if err != nil {
		return "", err
	}
	return canonicalHash(value)
}

// codexSpan 是 Codex 配置中一个表头的字节区间。
type codexSpan struct {
	start, end int
	name       string // [mcp_servers.<name>] 及其子表的服务器名
}

// codexMCPState 是项目 .codex/config.toml 的读取结果。
type codexMCPState struct {
	exists  bool
	data    []byte
	servers map[string]map[string]any
	spans   []codexSpan
	newline string
}

// readCodexMCP 读取并校验项目 .codex/config.toml；文件缺失表示没有条目。
func readCodexMCP(project string) (codexMCPState, error) {
	state := codexMCPState{
		servers: map[string]map[string]any{},
		newline: "\n",
	}
	path := filepath.Join(project, CodexConfigRel)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return codexMCPState{}, fmt.Errorf("读取 %s 失败：%v", CodexConfigRel, err)
	}
	if !info.Mode().IsRegular() {
		return codexMCPState{}, fmt.Errorf("%s 不是普通文件", CodexConfigRel)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return codexMCPState{}, fmt.Errorf("读取 %s 失败：%v", CodexConfigRel, err)
	}
	servers, spans, err := parseCodexMCP(data, CodexConfigRel)
	if err != nil {
		return codexMCPState{}, err
	}
	state.exists, state.data = true, data
	state.servers, state.spans = servers, spans
	if bytes.Contains(data, []byte("\r\n")) {
		state.newline = "\r\n"
	}
	return state, nil
}

// parseCodexMCP 解析 Codex 配置的表结构与 mcp_servers 条目，拒绝不安全写法。
func parseCodexMCP(data []byte, label string) (map[string]map[string]any, []codexSpan, error) {
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, nil, fmt.Errorf("%s 不是合法 TOML：%v", label, err)
	}

	var spans []codexSpan
	var table []string
	var parser unstable.Parser
	parser.Reset(data)
	for parser.NextExpression() {
		expr := parser.Expression()
		keys, first, err := expressionKeys(expr)
		if err != nil {
			return nil, nil, fmt.Errorf("%s 无效：%v", label, err)
		}
		switch expr.Kind {
		case unstable.KeyValue:
			if len(keys) == 0 {
				continue
			}
			switch {
			case len(table) == 0 && keys[0] == "mcp_servers":
				return nil, nil, fmt.Errorf("%s 使用了内联或点号写法定义 mcp_servers，只支持 [mcp_servers.<名称>] 表", label)
			case len(table) == 1 && table[0] == "mcp_servers":
				return nil, nil, fmt.Errorf("%s 使用了内联或点号写法定义 mcp_servers 条目，只支持 [mcp_servers.<名称>] 表", label)
			}
		case unstable.Table, unstable.ArrayTable:
			if len(keys) > 0 && keys[0] == "mcp_servers" && expr.Kind == unstable.ArrayTable && len(keys) <= 2 {
				return nil, nil, fmt.Errorf("%s 使用了数组表写法 [[mcp_servers...]]，只支持 [mcp_servers.<名称>] 表", label)
			}
			start := 0
			if first >= 0 {
				start = bytes.LastIndexByte(data[:first], '\n') + 1
			}
			if len(spans) > 0 {
				spans[len(spans)-1].end = start
			}
			span := codexSpan{start: start, end: len(data)}
			if len(keys) >= 2 && keys[0] == "mcp_servers" {
				span.name = keys[1]
			}
			spans = append(spans, span)
			table = keys
		}
	}
	if err := parser.Error(); err != nil {
		return nil, nil, fmt.Errorf("%s 不是合法 TOML：%v", label, err)
	}

	servers := map[string]map[string]any{}
	rawServers, ok := doc["mcp_servers"]
	if !ok {
		return servers, spans, nil
	}
	serverMap, ok := rawServers.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("%s 的 mcp_servers 必须是表", label)
	}
	for _, name := range sortedAnyKeys(serverMap) {
		entry, ok := serverMap[name].(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("%s 的 mcp_servers.%s 必须是表", label, name)
		}
		servers[name] = entry
	}
	return servers, spans, nil
}

// expressionKeys 返回表达式的键路径与首个键的字节偏移。
func expressionKeys(expr *unstable.Node) ([]string, int, error) {
	first := -1
	var keys []string
	it := expr.Key()
	for it.Next() {
		node := it.Node()
		if first < 0 {
			first = int(node.Raw.Offset)
		}
		keys = append(keys, string(node.Data))
	}
	return keys, first, nil
}

// edit 按 changes 替换、添加或删除 mcp_servers 表并保持其他内容与注释。
func (s codexMCPState) edit(changes map[string]map[string]any) ([]byte, error) {
	if len(changes) == 0 {
		return s.data, nil
	}
	newline := s.newline
	if newline == "" {
		newline = "\n"
	}
	encode := func(name string, entry map[string]any) ([]byte, error) {
		encoded, err := toml.Marshal(map[string]any{"mcp_servers": map[string]any{name: entry}})
		if err != nil {
			return nil, err
		}
		encoded = bytes.TrimPrefix(encoded, []byte("[mcp_servers]\n"))
		if newline != "\n" {
			encoded = bytes.ReplaceAll(encoded, []byte("\n"), []byte(newline))
		}
		return encoded, nil
	}

	var out bytes.Buffer
	pos := 0
	written := map[string]bool{}
	for _, span := range s.spans {
		if span.name == "" {
			continue
		}
		change, ok := changes[span.name]
		if !ok {
			continue
		}
		out.Write(s.data[pos:span.start])
		pos = trimTrailingComments(s.data, span.start, span.end)
		if change != nil && !written[span.name] {
			encoded, err := encode(span.name, change)
			if err != nil {
				return nil, fmt.Errorf("编码 MCP 服务器 %q 失败：%v", span.name, err)
			}
			out.Write(encoded)
			written[span.name] = true
		}
	}
	out.Write(s.data[pos:])

	var added []string
	for name, change := range changes {
		if change != nil && !written[name] {
			added = append(added, name)
		}
	}
	sort.Strings(added)
	if len(added) > 0 {
		trimmed := bytes.TrimRight(out.Bytes(), "\r\n")
		out.Truncate(len(trimmed))
		if out.Len() > 0 {
			out.WriteString(newline)
		}
		for _, name := range added {
			encoded, err := encode(name, changes[name])
			if err != nil {
				return nil, fmt.Errorf("编码 MCP 服务器 %q 失败：%v", name, err)
			}
			if out.Len() > 0 {
				out.WriteString(newline)
			}
			out.Write(encoded)
		}
	}

	result := out.Bytes()
	parsed, _, err := parseCodexMCP(result, CodexConfigRel)
	if err != nil {
		return nil, fmt.Errorf("%s 修改后校验失败：%v", CodexConfigRel, err)
	}
	for name, change := range changes {
		got, exists := parsed[name]
		if change == nil {
			if exists {
				return nil, fmt.Errorf("%s 修改后校验失败：条目 %q 未删除", CodexConfigRel, name)
			}
			continue
		}
		if !exists {
			return nil, fmt.Errorf("%s 修改后校验失败：条目 %q 未写入", CodexConfigRel, name)
		}
		wantHash, err := canonicalHash(change)
		if err != nil {
			return nil, err
		}
		gotHash, err := canonicalHash(got)
		if err != nil {
			return nil, err
		}
		if wantHash != gotHash {
			return nil, fmt.Errorf("%s 修改后校验失败：条目 %q 内容不一致", CodexConfigRel, name)
		}
	}
	return result, nil
}

// trimTrailingComments 把表区间末尾的空行与注释留在区间外。
func trimTrailingComments(data []byte, start, end int) int {
	for end > start {
		lineEnd := end
		if data[lineEnd-1] == '\n' {
			lineEnd--
		}
		lineStart := bytes.LastIndexByte(data[start:lineEnd], '\n') + start + 1
		line := bytes.TrimSpace(data[lineStart:lineEnd])
		if len(line) != 0 && line[0] != '#' {
			break
		}
		end = lineStart
	}
	return end
}

// hashCodexEntry 返回 Codex 条目映射的规范化摘要。
func hashCodexEntry(entry map[string]any) (string, error) {
	return canonicalHash(entry)
}

// mcpBackupRoot 返回状态目录中的 MCP 备份根目录。
func mcpBackupRoot(state string) string {
	return filepath.Join(state, MCPBackupsName)
}

// mcpBackupPath 返回条目在状态目录中的备份路径。
func mcpBackupPath(state, backend, name string) string {
	return filepath.Join(mcpBackupRoot(state), backend, name)
}

// mcpBackupEntry 是读取备份文件后的结果；null 表示该后端原本无条目。
type mcpBackupEntry struct {
	isNull bool
	raw    json.RawMessage // Pi 原始条目
	value  map[string]any  // Codex 条目（TOML 可编码值）
}

// readMCPBackup 读取备份条目；exists=false 表示备份文件缺失。
func readMCPBackup(path string, codex bool) (mcpBackupEntry, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return mcpBackupEntry{}, false, nil
	}
	if err != nil {
		return mcpBackupEntry{}, false, fmt.Errorf("读取备份 %s 失败：%v", path, err)
	}
	if !info.Mode().IsRegular() {
		return mcpBackupEntry{}, false, fmt.Errorf("备份 %s 不是普通文件", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return mcpBackupEntry{}, false, fmt.Errorf("读取备份 %s 失败：%v", path, err)
	}
	trimmed := bytes.TrimSpace(data)
	if bytes.Equal(trimmed, []byte("null")) {
		return mcpBackupEntry{isNull: true}, true, nil
	}
	decoded, err := decodeJSONValue(trimmed)
	if err != nil {
		return mcpBackupEntry{}, false, fmt.Errorf("备份 %s 无效：%v", path, err)
	}
	obj, ok := decoded.(map[string]any)
	if !ok {
		return mcpBackupEntry{}, false, fmt.Errorf("备份 %s 无效：必须是对象或 null", path)
	}
	entry := mcpBackupEntry{raw: json.RawMessage(trimmed)}
	if codex {
		converted, err := toTOMLValue(obj)
		if err != nil {
			return mcpBackupEntry{}, false, fmt.Errorf("备份 %s 无效：%v", path, err)
		}
		entry.value = converted.(map[string]any)
	}
	return entry, true, nil
}

// piBackupData 返回 Pi 条目或 null 的备份内容。
func piBackupData(raw json.RawMessage, exists bool) ([]byte, error) {
	if !exists {
		return []byte("null\n"), nil
	}
	value, err := decodeJSONValue(raw)
	if err != nil {
		return nil, err
	}
	return canonicalJSONLine(value)
}

// codexBackupData 返回 Codex 条目或 null 的备份内容。
func codexBackupData(entry map[string]any, exists bool) ([]byte, error) {
	if !exists {
		return []byte("null\n"), nil
	}
	return canonicalJSONLine(entry)
}
