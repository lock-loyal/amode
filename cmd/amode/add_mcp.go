package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"amode/internal/modelib"
	"amode/internal/selector"
)

// addMcpOptions 是 add mcp 的已解析参数。
type addMcpOptions struct {
	Name    string
	URL     string
	URLSet  bool
	Command []string // -- 后的命令与参数；nil 表示未给
	Headers []string
	Env     []string
	CWD     string
	CWDSet  bool
	From    string
	FromSet bool
	Servers []string
	Modes   []string
	Force   bool
}

// parseAddMcp 解析单条与批量两种形态；形态与传输方式不匹配时返回 false。
func parseAddMcp(args []string) (addMcpOptions, bool) {
	var opts addMcpOptions
	nameSet := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			opts.Command = append([]string(nil), args[i+1:]...)
			if len(opts.Command) == 0 || opts.Command[0] == "" {
				return addMcpOptions{}, false
			}
			break
		}
		if !strings.HasPrefix(arg, "-") {
			if arg == "" || nameSet {
				return addMcpOptions{}, false
			}
			opts.Name, nameSet = arg, true
			continue
		}
		name, value, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if !inline && name != "force" {
			if i+1 == len(args) {
				return addMcpOptions{}, false
			}
			i++
			value = args[i]
		}
		switch name {
		case "url":
			if opts.URLSet {
				return addMcpOptions{}, false
			}
			opts.URL, opts.URLSet = value, true
		case "header":
			opts.Headers = append(opts.Headers, value)
		case "env":
			opts.Env = append(opts.Env, value)
		case "cwd":
			if opts.CWDSet {
				return addMcpOptions{}, false
			}
			opts.CWD, opts.CWDSet = value, true
		case "from":
			if opts.FromSet {
				return addMcpOptions{}, false
			}
			opts.From, opts.FromSet = value, true
		case "server":
			opts.Servers = append(opts.Servers, value)
		case "m":
			opts.Modes = append(opts.Modes, value)
		case "force":
			if inline {
				return addMcpOptions{}, false
			}
			opts.Force = true
		default:
			return addMcpOptions{}, false
		}
	}
	if opts.FromSet {
		if opts.From == "" || nameSet || opts.URLSet || opts.Command != nil ||
			len(opts.Headers) > 0 || len(opts.Env) > 0 || opts.CWDSet {
			return addMcpOptions{}, false
		}
		return opts, true
	}
	if len(opts.Servers) > 0 {
		return addMcpOptions{}, false
	}
	if !nameSet || opts.URLSet == (opts.Command != nil) {
		return addMcpOptions{}, false
	}
	if opts.Command != nil {
		if len(opts.Headers) > 0 {
			return addMcpOptions{}, false
		}
	} else if len(opts.Env) > 0 || opts.CWDSet {
		return addMcpOptions{}, false
	}
	return opts, true
}

type mcpSource struct {
	Name   string
	Server json.RawMessage
}

func runAddMcp(args []string) int {
	opts, ok := parseAddMcp(args)
	if !ok {
		return usage()
	}
	sources, err := mcpSources(opts)
	if err != nil {
		return fail(err)
	}

	home, err := amodeHome()
	if err != nil {
		return fail(err)
	}
	libDir := filepath.Join(home, "modes")
	modes := unique(opts.Modes)
	if len(modes) > 0 {
		if err := checkModes(libDir, modes); err != nil {
			return fail(err)
		}
	} else {
		names, err := modelib.List(libDir)
		if err != nil {
			return fail(err)
		}
		if len(names) == 0 {
			return fail(errors.New("模式库为空，先执行 amode init <模式名>"))
		}
		if !stdinIsTTY() {
			return fail(errors.New("缺少 -m（目标模式名，可重复）；当前不是终端，无法交互选择"))
		}
		indexes, code, done := selectIndexes(modeItems(names), "未选择任何模式", selector.Options{
			Title:     "mcp 安装到模式库",
			ListTitle: "请选择需要安装到的模式",
			Unit:      "模式",
		})
		if done {
			return code
		}
		for _, index := range indexes {
			modes = append(modes, names[index])
		}
		if err := checkModes(libDir, modes); err != nil {
			return fail(err)
		}
	}

	items := make([]modelib.MCPItem, 0, len(sources)*len(modes))
	for _, source := range sources {
		for _, mode := range modes {
			items = append(items, modelib.MCPItem{Name: source.Name, Server: source.Server, Mode: mode})
		}
	}
	results, err := modelib.InstallMCP(libDir, items, opts.Force)
	if err != nil {
		return fail(err)
	}
	for _, result := range results {
		if result.Skipped {
			fmt.Printf("跳过 %s 到 %s（已存在，--force 覆盖）\n", result.Name, result.Mode)
			continue
		}
		fmt.Printf("已添加 %s 到 %s\n", result.Name, result.Mode)
	}
	return syncProjects(home, libDir, modes)
}

func mcpSources(opts addMcpOptions) ([]mcpSource, error) {
	if opts.FromSet {
		return mcpSourcesFromFile(opts.From, opts.Servers)
	}
	return mcpSourceSingle(opts)
}

func mcpSourcesFromFile(path string, requested []string) ([]mcpSource, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取来源 %s 失败：%w", path, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("来源 %s 为空", path)
	}
	cfg, err := modelib.ParseMCP(data)
	if err != nil {
		return nil, fmt.Errorf("来源 %s：%w", path, err)
	}
	names := cfg.Names()
	if len(names) == 0 {
		return nil, fmt.Errorf("来源 %s 的 mcpServers 为空", path)
	}
	if len(requested) == 0 {
		out := make([]mcpSource, len(names))
		for i, name := range names {
			out[i] = mcpSource{Name: name, Server: cfg.Servers[name]}
		}
		return out, nil
	}
	out := make([]mcpSource, 0, len(requested))
	for _, name := range unique(requested) {
		raw, ok := cfg.Servers[name]
		if !ok {
			return nil, fmt.Errorf("服务器 %s 不在来源内（可选：%s）", name, strings.Join(names, "、"))
		}
		out = append(out, mcpSource{Name: name, Server: raw})
	}
	return out, nil
}

func mcpSourceSingle(opts addMcpOptions) ([]mcpSource, error) {
	entry := map[string]any{"enabled": true}
	if opts.URLSet {
		if opts.URL == "" {
			return nil, errors.New("--url 不能为空")
		}
		headers, err := parseKV("--header", opts.Headers)
		if err != nil {
			return nil, err
		}
		entry["url"] = opts.URL
		if len(headers) > 0 {
			entry["headers"] = headers
		}
	} else {
		env, err := parseKV("--env", opts.Env)
		if err != nil {
			return nil, err
		}
		entry["command"] = opts.Command[0]
		entry["args"] = append([]string{}, opts.Command[1:]...)
		if len(env) > 0 {
			entry["env"] = env
		}
		if opts.CWDSet {
			entry["cwd"] = opts.CWD
		}
	}
	raw, err := json.Marshal(entry)
	if err != nil {
		return nil, err
	}
	doc, err := modelib.EncodeMCP(map[string]json.RawMessage{opts.Name: raw})
	if err != nil {
		return nil, err
	}
	cfg, err := modelib.ParseMCP(doc)
	if err != nil {
		return nil, err
	}
	return []mcpSource{{Name: opts.Name, Server: cfg.Servers[opts.Name]}}, nil
}

func parseKV(flag string, values []string) (map[string]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := make(map[string]string, len(values))
	for _, value := range values {
		key, val, ok := strings.Cut(value, "=")
		if !ok || key == "" {
			return nil, fmt.Errorf("%s 需为 KEY=VALUE：%q", flag, value)
		}
		if _, dup := out[key]; dup {
			return nil, fmt.Errorf("%s 键 %s 重复", flag, key)
		}
		out[key] = val
	}
	return out, nil
}
