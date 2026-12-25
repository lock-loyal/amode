package projwrite

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"amode/internal/modelib"
)

// ImportProjectMCP 读取项目 .pi/mcp.json 与 .codex/config.toml 并反译为统一 MCP 服务器条目。
// 返回服务器映射（无服务器为 nil）与被跳过的 Pi 仅覆盖条目名（字典序）。
func ImportProjectMCP(project string) (map[string]json.RawMessage, []string, error) {
	piState, err := readPiMCP(project)
	if err != nil {
		return nil, nil, err
	}
	codexState, err := readCodexMCP(project)
	if err != nil {
		return nil, nil, err
	}

	piServers := map[string]map[string]any{}
	var skipped []string
	for _, name := range modelib.SortedJSONKeys(piState.servers) {
		entry, ok, err := reversePiMCPServer(name, piState.servers[name])
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			skipped = append(skipped, name)
			continue
		}
		piServers[name] = entry
	}

	codexServers := map[string]map[string]any{}
	for _, name := range sortedServerNames(codexState.servers) {
		entry, err := reverseCodexMCPServer(name, codexState.servers[name])
		if err != nil {
			return nil, nil, err
		}
		codexServers[name] = entry
	}

	names := unionServerNames(piServers, codexServers)
	if len(names) == 0 {
		return nil, skipped, nil
	}
	rawServers := make(map[string]json.RawMessage, len(names))
	for _, name := range names {
		piEntry, piExists := piServers[name]
		codexEntry, codexExists := codexServers[name]
		if piExists && codexExists && len(codexEntry) == 0 {
			return nil, nil, fmt.Errorf("MCP 服务器 %q：Codex 条目为空，与 Pi 同名条目冲突", name)
		}
		merged, err := mergeImportedMCP(name, piEntry, codexEntry)
		if err != nil {
			return nil, nil, err
		}
		raw, err := json.Marshal(merged)
		if err != nil {
			return nil, nil, fmt.Errorf("MCP 服务器 %q 编码失败：%v", name, err)
		}
		rawServers[name] = raw
	}
	data, err := modelib.EncodeMCP(rawServers)
	if err != nil {
		return nil, nil, fmt.Errorf("编码 MCP 配置失败：%v", err)
	}
	cfg, err := modelib.ParseMCP(data)
	if err != nil {
		return nil, nil, fmt.Errorf("MCP 配置校验失败：%v", err)
	}
	for _, name := range cfg.Names() {
		if _, err := renderMCPServer(name, cfg.Servers[name]); err != nil {
			return nil, nil, fmt.Errorf("MCP 配置校验失败：%v", err)
		}
	}
	return cfg.Servers, skipped, nil
}

// reversePiMCPServer 把 Pi 项目条目反译成统一条目；无 command 与 url 的仅覆盖条目返回 ok=false。
func reversePiMCPServer(name string, raw json.RawMessage) (map[string]any, bool, error) {
	fields, err := modelib.DecodeJSONObject(raw, fmt.Sprintf("MCP 服务器 %q", name))
	if err != nil {
		return nil, false, fmt.Errorf("MCP 服务器 %q：%v", name, err)
	}
	_, hasCommand := fields["command"]
	_, hasURL := fields["url"]
	if !hasCommand && !hasURL {
		return nil, false, nil
	}
	entry := map[string]any{}
	piFields := map[string]any{}
	for _, key := range modelib.SortedJSONKeys(fields) {
		value, err := decodeJSONValue(fields[key])
		if err != nil {
			return nil, false, fmt.Errorf("MCP 服务器 %q 的字段 %q：%v", name, key, err)
		}
		if modelib.IsPortableMCPField(key) {
			entry[key] = value
		} else {
			piFields[key] = value
		}
	}
	if len(piFields) > 0 {
		entry["pi"] = piFields
	}
	return entry, true, nil
}

// reverseCodexMCPServer 把 Codex 项目表反译成统一条目。
func reverseCodexMCPServer(name string, fields map[string]any) (map[string]any, error) {
	fail := func(format string, args ...any) (map[string]any, error) {
		return nil, fmt.Errorf("MCP 服务器 %q："+format, append([]any{name}, args...)...)
	}
	entry := map[string]any{}
	codexFields := map[string]any{}
	envLiteral := map[string]any{}
	var envVars []string
	headerLiteral := map[string]any{}
	envHeaders := map[string]any{}
	envSet, envVarsSet, headersSet, envHeadersSet := false, false, false, false

	for _, key := range sortedAnyKeys(fields) {
		value := fields[key]
		switch key {
		case "command", "args", "cwd", "url", "enabled":
			converted, err := tomlToJSONValue(value)
			if err != nil {
				return fail("字段 %q：%v", key, err)
			}
			entry[key] = converted
		case "env":
			converted, err := tomlMapToJSON(value, "env")
			if err != nil {
				return fail("%v", err)
			}
			envLiteral = converted
			envSet = true
		case "env_vars":
			vars, ok := value.([]any)
			if !ok {
				return fail("env_vars 必须是字符串数组")
			}
			for _, item := range vars {
				varName, ok := item.(string)
				if !ok {
					return fail("env_vars 必须是字符串数组")
				}
				if !validEnvVarName(varName) {
					return fail("env_vars 变量名 %q 非法", varName)
				}
				envVars = append(envVars, varName)
			}
			envVarsSet = true
		case "http_headers":
			converted, err := tomlMapToJSON(value, "http_headers")
			if err != nil {
				return fail("%v", err)
			}
			headerLiteral = converted
			headersSet = true
		case "env_http_headers":
			table, ok := value.(map[string]any)
			if !ok {
				return fail("env_http_headers 必须是表")
			}
			for _, header := range sortedAnyKeys(table) {
				varName, ok := table[header].(string)
				if !ok {
					return fail("env_http_headers.%s 必须是字符串", header)
				}
				if !validEnvVarName(varName) {
					return fail("env_http_headers.%s 的变量名 %q 非法", header, varName)
				}
				envHeaders[header] = varName
			}
			envHeadersSet = true
		default:
			converted, err := tomlToJSONValue(value)
			if err != nil {
				return fail("字段 %q：%v", key, err)
			}
			codexFields[key] = converted
		}
	}
	if envSet || envVarsSet {
		env := map[string]any{}
		for _, envKey := range sortedAnyKeys(envLiteral) {
			env[envKey] = envLiteral[envKey]
		}
		for _, varName := range envVars {
			if _, dup := envLiteral[varName]; dup {
				return fail("env 与 env_vars 的键 %q 冲突", varName)
			}
			env[varName] = "${" + varName + "}"
		}
		entry["env"] = env
	}
	if headersSet || envHeadersSet {
		headers := map[string]any{}
		for _, header := range sortedAnyKeys(headerLiteral) {
			headers[header] = headerLiteral[header]
		}
		for _, header := range sortedAnyKeys(envHeaders) {
			if _, dup := headerLiteral[header]; dup {
				return fail("headers 与 env_http_headers 的键 %q 冲突", header)
			}
			headers[header] = "${" + envHeaders[header].(string) + "}"
		}
		entry["headers"] = headers
	}
	if len(codexFields) > 0 {
		entry["codex"] = codexFields
	}
	return entry, nil
}

// validEnvVarName 报告变量名能否作为整值 ${VAR} 引用。
func validEnvVarName(name string) bool {
	_, ok := wholeEnvRef("${" + name + "}")
	return ok
}

// mergeImportedMCP 合并同名 Pi 与 Codex 反译条目；可移植字段一侧缺失取另一侧，冲突报错。
func mergeImportedMCP(name string, piEntry, codexEntry map[string]any) (map[string]any, error) {
	if len(piEntry) == 0 {
		return codexEntry, nil
	}
	if len(codexEntry) == 0 {
		return piEntry, nil
	}
	merged := map[string]any{}
	if piObj, ok := piEntry["pi"]; ok {
		merged["pi"] = piObj
	}
	if codexObj, ok := codexEntry["codex"]; ok {
		merged["codex"] = codexObj
	}
	piTransport := importedTransport(piEntry)
	codexTransport := importedTransport(codexEntry)
	if piTransport != "" && codexTransport != "" && piTransport != codexTransport {
		return nil, fmt.Errorf("MCP 服务器 %q 在 Pi 与 Codex 中传输方式不一致（%s 与 %s）", name, piTransport, codexTransport)
	}
	for _, key := range modelib.PortableMCPFields() {
		piValue, piHas := piEntry[key]
		codexValue, codexHas := codexEntry[key]
		switch {
		case piHas && codexHas:
			same, err := sameImportValue(piValue, codexValue)
			if err != nil {
				return nil, fmt.Errorf("MCP 服务器 %q 的字段 %q 无法比较：%v", name, key, err)
			}
			if !same {
				return nil, fmt.Errorf("MCP 服务器 %q 在 Pi 与 Codex 中字段 %q 的值不同", name, key)
			}
			merged[key] = piValue
		case piHas:
			merged[key] = piValue
		case codexHas:
			merged[key] = codexValue
		}
	}
	return merged, nil
}

// importedTransport 返回条目的传输方式字段名；都缺失时为空。
func importedTransport(entry map[string]any) string {
	if _, ok := entry["command"]; ok {
		return "command"
	}
	if _, ok := entry["url"]; ok {
		return "url"
	}
	return ""
}

// sameImportValue 比较两个 JSON 兼容值的规范化编码。
func sameImportValue(a, b any) (bool, error) {
	left, err := json.Marshal(a)
	if err != nil {
		return false, err
	}
	right, err := json.Marshal(b)
	if err != nil {
		return false, err
	}
	return bytes.Equal(left, right), nil
}

// tomlMapToJSON 把 TOML 表转成 JSON 兼容映射。
func tomlMapToJSON(value any, label string) (map[string]any, error) {
	table, ok := value.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s 必须是表", label)
	}
	out := make(map[string]any, len(table))
	for _, key := range sortedAnyKeys(table) {
		converted, err := tomlToJSONValue(table[key])
		if err != nil {
			return nil, fmt.Errorf("%s.%s：%v", label, key, err)
		}
		out[key] = converted
	}
	return out, nil
}

// tomlToJSONValue 把 Codex TOML 解析值转为可编码为 JSON 的值。
func tomlToJSONValue(value any) (any, error) {
	switch v := value.(type) {
	case string, bool, int64:
		return v, nil
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, fmt.Errorf("TOML 浮点值 %v 无法导入", v)
		}
		return v, nil
	case map[string]any:
		return tomlMapToJSON(v, "表")
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			converted, err := tomlToJSONValue(item)
			if err != nil {
				return nil, fmt.Errorf("[%d]：%v", i, err)
			}
			out[i] = converted
		}
		return out, nil
	default:
		return nil, fmt.Errorf("TOML 值类型 %T 无法导入", value)
	}
}

// sortedServerNames 返回服务器表的名字字典序。
func sortedServerNames(m map[string]map[string]any) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// unionServerNames 返回两个服务器表名字的并集，字典序。
func unionServerNames(a, b map[string]map[string]any) []string {
	seen := make(map[string]bool, len(a)+len(b))
	names := make([]string, 0, len(a)+len(b))
	for name := range a {
		seen[name] = true
		names = append(names, name)
	}
	for name := range b {
		if !seen[name] {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}
