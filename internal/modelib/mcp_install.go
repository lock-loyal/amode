package modelib

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"amode/internal/atomicfile"
)

// MCPItem 是一项（MCP 服务器, 模式）添加。
type MCPItem struct {
	Name   string
	Server json.RawMessage // 服务器 JSON 对象
	Mode   string
}

// MCPResult 是一项添加的结果；Skipped 表示目标已有同名服务器且未加 Force。
type MCPResult struct {
	Name    string
	Mode    string
	Skipped bool
}

type mcpModePlan struct {
	mode    string
	path    string
	existed bool
	data    []byte
	perm    os.FileMode
	servers map[string]json.RawMessage
	changed bool
	next    []byte
}

// InstallMCP 按 items 顺序把服务器合并进各目标模式 mcp.json；目标模式目录必须已存在
// （否则返回 ErrNotFound）。同名及 -/_ 归一后同名默认跳过；force 用新条目替换旧条目
// 并保留同文件其他条目。任一模式写入失败时回滚已写模式文件。
func InstallMCP(libDir string, items []MCPItem, force bool) ([]MCPResult, error) {
	for _, item := range items {
		if !validMCPServerName(item.Name) {
			return nil, invalidMCPServerNameError(item.Name)
		}
		if err := validateMCPServer(item.Name, item.Server); err != nil {
			return nil, err
		}
	}

	plans := make(map[string]*mcpModePlan)
	var order []*mcpModePlan
	for _, item := range items {
		if _, ok := plans[item.Mode]; ok {
			continue
		}
		if _, err := ModeDir(libDir, item.Mode); err != nil {
			return nil, err
		}
		plan, err := loadMCPPlan(libDir, item.Mode)
		if err != nil {
			return nil, err
		}
		plans[item.Mode] = plan
		order = append(order, plan)
	}

	results := make([]MCPResult, 0, len(items))
	for _, item := range items {
		plan := plans[item.Mode]
		existing, exists := findMCPServerName(plan.servers, item.Name)
		if exists && !force {
			results = append(results, MCPResult{Name: item.Name, Mode: item.Mode, Skipped: true})
			continue
		}
		if exists && existing != item.Name {
			delete(plan.servers, existing)
		}
		plan.servers[item.Name] = item.Server
		plan.changed = true
		results = append(results, MCPResult{Name: item.Name, Mode: item.Mode})
	}

	for _, plan := range order {
		if !plan.changed {
			continue
		}
		next, err := EncodeMCP(plan.servers)
		if err != nil {
			return nil, fmt.Errorf("编码模式 %s 的 mcp.json 失败：%w", plan.mode, err)
		}
		if _, err := ParseMCP(next); err != nil {
			return nil, fmt.Errorf("模式 %s 的 mcp.json 合并后无效：%v", plan.mode, err)
		}
		plan.next = next
	}

	var written []*mcpModePlan
	for _, plan := range order {
		if !plan.changed {
			continue
		}
		if err := atomicfile.Write(plan.path, plan.next, plan.perm); err != nil {
			if rerr := rollbackMCP(written); rerr != nil {
				return nil, fmt.Errorf("写入模式 %s 的 mcp.json 失败，回滚失败：%v：%w", plan.mode, rerr, err)
			}
			return nil, fmt.Errorf("写入模式 %s 的 mcp.json 失败，已回滚全部变更：%w", plan.mode, err)
		}
		written = append(written, plan)
	}
	return results, nil
}

func loadMCPPlan(libDir, mode string) (*mcpModePlan, error) {
	path := filepath.Join(libDir, mode, mcpName)
	plan := &mcpModePlan{
		mode:    mode,
		path:    path,
		perm:    0o600,
		servers: map[string]json.RawMessage{},
	}
	data, perm, cfg, ok, err := readMCPFile(path)
	if err != nil {
		return nil, err
	}
	if !ok {
		return plan, nil
	}
	plan.existed = true
	plan.data = data
	plan.perm = perm
	if cfg.Servers != nil {
		plan.servers = cfg.Servers
	}
	return plan, nil
}

func findMCPServerName(servers map[string]json.RawMessage, name string) (string, bool) {
	norm := normalizedMCPName(name)
	for existing := range servers {
		if normalizedMCPName(existing) == norm {
			return existing, true
		}
	}
	return "", false
}

func rollbackMCP(written []*mcpModePlan) error {
	var errs []error
	for i := len(written) - 1; i >= 0; i-- {
		plan := written[i]
		if !plan.existed {
			if err := os.Remove(plan.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		if err := atomicfile.Write(plan.path, plan.data, plan.perm); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
