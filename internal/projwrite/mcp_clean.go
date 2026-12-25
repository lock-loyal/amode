package projwrite

import (
	"bytes"
	"fmt"
	"sort"

	"amode/internal/modelib"
)

// planCleanMCP 规划 clean 对项目 MCP 文件与备份的处理；期间不写任何文件。
func planCleanMCP(state, project string, old *Manifest, opts Options) ([]step, []MCPEntry, error) {
	if old == nil || len(old.MCP) == 0 {
		return nil, nil, nil
	}
	hasManaged := false
	for _, entry := range old.MCP {
		if entry.Origin != OriginExternal {
			hasManaged = true
			break
		}
	}
	if !hasManaged {
		return nil, nil, nil
	}

	piState, piErr := readPiMCP(project)
	codexState, codexErr := readCodexMCP(project)
	if piErr != nil || codexErr != nil {
		detail := "配置文件无法解析，保留 MCP 条目"
		if piErr != nil {
			detail = fmt.Sprintf("配置文件无法解析（%v），保留 MCP 条目", piErr)
		} else if codexErr != nil {
			detail = fmt.Sprintf("配置文件无法解析（%v），保留 MCP 条目", codexErr)
		}
		var kept []MCPEntry
		for _, entry := range old.MCP {
			if entry.Origin != OriginExternal {
				kept = append(kept, entry)
			}
		}
		return []step{{kind: Kept, path: "mcp", detail: detail}}, kept, nil
	}

	editor := newMCPEditor(piState.servers, codexState.servers)
	var actions []step
	var kept []MCPEntry
	var backupDrops []string
	backupRoot := mcpBackupRoot(state)
	restoredTouched := map[string]bool{}

	for _, entry := range old.MCP {
		if entry.Origin == OriginExternal {
			continue
		}
		name := entry.Name
		piRaw, piExists := editor.pi[name]
		codexEntry, codexExists := editor.codex[name]
		piHash, codexHash := "", ""
		if piExists {
			var err error
			if piHash, err = hashPiEntry(piRaw); err != nil {
				return nil, nil, err
			}
		}
		if codexExists {
			var err error
			if codexHash, err = hashCodexEntry(codexEntry); err != nil {
				return nil, nil, err
			}
		}
		modified := (piExists && piHash != entry.PiHash) || (codexExists && codexHash != entry.CodexHash)

		if entry.Origin == OriginForced {
			if modified && !opts.Force {
				actions = append(actions, step{
					kind:   Kept,
					path:   "mcp/" + name,
					detail: keepMCPRestoreDetail(backupRoot),
				})
				kept = append(kept, entry)
				continue
			}
			backups := loadMCPForcedBackups(state, name)
			if backups.invalidPath != "" {
				actions = append(actions, step{
					kind:   Kept,
					path:   "mcp/" + name,
					detail: mcpBackupIssueDetail("备份无效", []string{backups.invalidPath}, piExists || codexExists),
				})
				kept = append(kept, entry)
				continue
			}
			if !backups.piExists || !backups.codexExists {
				actions = append(actions, step{
					kind:   Kept,
					path:   "mcp/" + name,
					detail: mcpBackupIssueDetail("备份缺失", backups.missingPaths(), piExists || codexExists),
				})
				kept = append(kept, entry)
				continue
			}
			if conflict, ok := mcpNormalizedCollision(name, editor.pi, editor.codex, !backups.pi.isNull, !backups.codex.isNull); ok {
				actions = append(actions, step{
					kind:   Kept,
					path:   "mcp/" + name,
					detail: "还原会与项目中已有的 MCP 条目 " + conflict + " 归一重名，备份留在 " + backupRoot + "，保留未删除",
				})
				kept = append(kept, entry)
				continue
			}
			backupDrops = append(backupDrops, backups.piPath, backups.codexPath)
			if backups.pi.isNull {
				editor.deletePi(name)
			} else {
				if _, err := editor.setPi(name, bytes.TrimSpace(backups.pi.raw)); err != nil {
					return nil, nil, err
				}
			}
			if backups.codex.isNull {
				editor.deleteCodex(name)
			} else {
				if _, err := editor.setCodex(name, backups.codex.value); err != nil {
					return nil, nil, err
				}
			}
			if !backups.pi.isNull || !backups.codex.isNull {
				restoredTouched[name] = true
			}
			actions = append(actions, step{kind: McpRestored, path: name})
			continue
		}

		if modified && !opts.Force {
			actions = append(actions, step{kind: Kept, path: "mcp/" + name, detail: keepMCPDelete})
			kept = append(kept, entry)
			continue
		}
		removedPi := editor.deletePi(name)
		removedCodex := editor.deleteCodex(name)
		if removedPi || removedCodex {
			actions = append(actions, step{kind: McpRemoved, path: name})
		}
	}
	if err := checkMCPNormalizedCollisions(editor.pi, editor.codex, restoredTouched); err != nil {
		return nil, nil, err
	}

	var steps []step
	steps = append(steps, actions...)
	writeSteps, _, err := mcpFileWriteSteps(project, piState, codexState, editor.pi, editor.codex, false)
	if err != nil {
		return nil, nil, err
	}
	steps = append(steps, writeSteps...)
	if len(backupDrops) > 0 {
		steps = append(steps, mcpDropStep(backupDrops))
	}
	sort.Slice(kept, func(i, j int) bool { return kept[i].Name < kept[j].Name })
	return steps, kept, nil
}

// emptyPiMCP 报告 Pi 配置文件是否已无用户内容（仅空 mcpServers 或空对象）。
func emptyPiMCP(data []byte) bool {
	top, err := modelib.DecodeJSONObject(data, PiMCPRel)
	if err != nil {
		return false
	}
	if len(top) == 0 {
		return true
	}
	if len(top) != 1 {
		return false
	}
	raw, ok := top["mcpServers"]
	if !ok {
		return false
	}
	servers, err := modelib.DecodeJSONObject(raw, PiMCPRel+" 的 mcpServers")
	if err != nil {
		return false
	}
	return len(servers) == 0
}
