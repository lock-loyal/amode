package projwrite

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"amode/internal/modelib"
)

// planMCP 校验并规划模式 MCP 条目在项目两端的写入、冲突与备份；期间不写任何文件。
func planMCP(home, project string, m modelib.Mode, old, next *Manifest, opts Options) ([]step, []string, error) {
	rendered, err := renderModeMCP(m)
	if err != nil {
		return nil, nil, err
	}
	oldEntries := map[string]MCPEntry{}
	var oldMCP []MCPEntry
	if old != nil {
		oldMCP = old.MCP
		for _, entry := range old.MCP {
			oldEntries[entry.Name] = entry
		}
	}
	if len(rendered) == 0 && len(oldEntries) == 0 {
		return nil, nil, nil
	}
	if len(rendered) == 0 {
		hasManaged := false
		for _, entry := range oldEntries {
			if entry.Origin != OriginExternal {
				hasManaged = true
				break
			}
		}
		if !hasManaged {
			return nil, nil, nil
		}
	}

	state := StateDir(home, project)
	piState, err := readPiMCP(project)
	if err != nil {
		return nil, nil, err
	}
	codexState, err := readCodexMCP(project)
	if err != nil {
		return nil, nil, err
	}

	editor := newMCPEditor(piState.servers, codexState.servers)
	piVals, codexVals := editor.pi, editor.codex
	modeNames := make(map[string]bool, len(rendered))
	for _, r := range rendered {
		modeNames[r.Name] = true
	}

	var actions []step
	var backupSteps []step
	var backupDrops []string
	addBackup := func(backend, name string, piExists bool, piRaw json.RawMessage, codexExists bool, codexEntry map[string]any) error {
		path := mcpBackupPath(state, backend, name)
		var data []byte
		var err error
		if backend == mcpBackendPi {
			data, err = piBackupData(piRaw, piExists)
		} else {
			data, err = codexBackupData(codexEntry, codexExists)
		}
		if err != nil {
			return fmt.Errorf("备份 MCP 条目 %s 失败：%v", name, err)
		}
		if _, statErr := os.Lstat(path); statErr == nil {
			return fmt.Errorf("初始备份 %s 已存在，先手动删除", path)
		} else if !errors.Is(statErr, fs.ErrNotExist) {
			return statErr
		}
		backupSteps = append(backupSteps, step{
			kind:     stepMCPBackup,
			internal: true,
			run:      func(w *dirWriter) error { return w.writeBackupOnce(path, data) },
		})
		return nil
	}

	// 先处理旧清单里模式已删除的条目。
	for _, entry := range oldMCP {
		if entry.Origin == OriginExternal {
			continue
		}
		if modeNames[entry.Name] {
			continue
		}
		piHash, piExists, err := editor.piHash(entry.Name)
		if err != nil {
			return nil, nil, err
		}
		codexHash, codexExists, err := editor.codexHash(entry.Name)
		if err != nil {
			return nil, nil, err
		}
		modified := (piExists && piHash != entry.PiHash) || (codexExists && codexHash != entry.CodexHash)
		if modified && !opts.Force {
			detail := keepMCPDelete
			if entry.Origin == OriginForced {
				detail = keepMCPRestoreDetail(mcpBackupRoot(state))
			}
			actions = append(actions, step{kind: Kept, path: "mcp/" + entry.Name, detail: detail})
			next.MCP = append(next.MCP, entry)
			continue
		}
		if entry.Origin == OriginForced {
			backups := loadMCPForcedBackups(state, entry.Name)
			if backups.invalidPath != "" {
				actions = append(actions, step{kind: Kept, path: "mcp/" + entry.Name,
					detail: mcpBackupIssueDetail("备份无效", []string{backups.invalidPath}, piExists || codexExists)})
				next.MCP = append(next.MCP, entry)
				continue
			}
			if !backups.piExists || !backups.codexExists {
				actions = append(actions, step{kind: Kept, path: "mcp/" + entry.Name,
					detail: mcpBackupIssueDetail("备份缺失", backups.missingPaths(), piExists || codexExists)})
				next.MCP = append(next.MCP, entry)
				continue
			}
			restored := false
			backupDrops = append(backupDrops, backups.piPath)
			if backups.pi.isNull {
				editor.deletePi(entry.Name)
			} else {
				if _, err := editor.setPi(entry.Name, bytes.TrimSpace(backups.pi.raw)); err != nil {
					return nil, nil, err
				}
				restored = true
			}
			backupDrops = append(backupDrops, backups.codexPath)
			if backups.codex.isNull {
				editor.deleteCodex(entry.Name)
			} else {
				if _, err := editor.setCodex(entry.Name, backups.codex.value); err != nil {
					return nil, nil, err
				}
				restored = true
			}
			if restored {
				actions = append(actions, step{kind: McpRestored, path: entry.Name})
			} else {
				actions = append(actions, step{kind: McpRemoved, path: entry.Name})
			}
			continue
		}
		removedPi := editor.deletePi(entry.Name)
		removedCodex := editor.deleteCodex(entry.Name)
		if removedPi || removedCodex {
			actions = append(actions, step{kind: McpRemoved, path: entry.Name})
		}
	}

	var conflicts []string
	for _, r := range rendered {
		name := r.Name
		oldEntry, hasOld := oldEntries[name]
		if hasOld && oldEntry.Origin != OriginExternal {
			piHash, piExists, err := editor.piHash(name)
			if err != nil {
				return nil, nil, err
			}
			codexHash, codexExists, err := editor.codexHash(name)
			if err != nil {
				return nil, nil, err
			}
			handModified := (piExists && piHash != oldEntry.PiHash && piHash != r.PiHash) ||
				(codexExists && codexHash != oldEntry.CodexHash && codexHash != r.CodexHash)
			if handModified && !opts.Force {
				actions = append(actions, step{kind: Kept, path: "mcp/" + name, detail: keepMCPCover})
				next.MCP = append(next.MCP, oldEntry)
				continue
			}
			changedPi, err := editor.setPi(name, r.PiRaw)
			if err != nil {
				return nil, nil, err
			}
			changedCodex, err := editor.setCodex(name, r.Codex)
			if err != nil {
				return nil, nil, err
			}
			next.MCP = append(next.MCP, MCPEntry{
				Name:      name,
				PiHash:    r.PiHash,
				CodexHash: r.CodexHash,
				Origin:    oldEntry.Origin,
			})
			if changedPi || changedCodex {
				actions = append(actions, step{kind: McpWritten, path: name})
			}
			continue
		}

		piRaw, piExists := piVals[name]
		codexEntry, codexExists := codexVals[name]
		piHash, codexHash := "", ""
		if piExists {
			if piHash, err = hashPiEntry(piRaw); err != nil {
				return nil, nil, err
			}
		}
		if codexExists {
			if codexHash, err = hashCodexEntry(codexEntry); err != nil {
				return nil, nil, err
			}
		}
		if !piExists && !codexExists {
			if _, err := editor.setPi(name, r.PiRaw); err != nil {
				return nil, nil, err
			}
			if _, err := editor.setCodex(name, r.Codex); err != nil {
				return nil, nil, err
			}
			next.MCP = append(next.MCP, MCPEntry{
				Name:      name,
				PiHash:    r.PiHash,
				CodexHash: r.CodexHash,
				Origin:    OriginWritten,
			})
			actions = append(actions, step{kind: McpWritten, path: name})
			continue
		}
		if piExists && codexExists && piHash == r.PiHash && codexHash == r.CodexHash {
			next.MCP = append(next.MCP, MCPEntry{
				Name:      name,
				PiHash:    r.PiHash,
				CodexHash: r.CodexHash,
				Origin:    OriginExternal,
			})
			continue
		}
		if !opts.Force {
			conflicts = append(conflicts, name)
			continue
		}
		if err := addBackup(mcpBackendPi, name, piExists, piRaw, codexExists, codexEntry); err != nil {
			return nil, nil, err
		}
		if err := addBackup(mcpBackendCodex, name, piExists, piRaw, codexExists, codexEntry); err != nil {
			return nil, nil, err
		}
		if _, err := editor.setPi(name, r.PiRaw); err != nil {
			return nil, nil, err
		}
		if _, err := editor.setCodex(name, r.Codex); err != nil {
			return nil, nil, err
		}
		next.MCP = append(next.MCP, MCPEntry{
			Name:      name,
			PiHash:    r.PiHash,
			CodexHash: r.CodexHash,
			Origin:    OriginForced,
		})
		actions = append(actions, step{
			kind:   McpForced,
			path:   name,
			detail: mcpBackupRoot(state),
		})
	}
	if len(conflicts) > 0 {
		return nil, nil, fmt.Errorf("MCP 条目 %s 与项目自有内容不同，未写入任何文件（--force 覆盖并备份；托管条目按模式整体重写，不保留条目内额外字段）", strings.Join(conflicts, "、"))
	}
	if err := checkMCPNormalizedCollisions(piVals, codexVals, editor.touched); err != nil {
		return nil, nil, err
	}
	sort.Slice(next.MCP, func(i, j int) bool { return next.MCP[i].Name < next.MCP[j].Name })

	var steps []step
	steps = append(steps, actions...)
	steps = append(steps, backupSteps...)
	writeSteps, created, err := mcpFileWriteSteps(project, piState, codexState, piVals, codexVals, true)
	if err != nil {
		return nil, nil, err
	}
	steps = append(steps, writeSteps...)
	if len(backupDrops) > 0 {
		steps = append(steps, mcpDropStep(backupDrops))
	}
	return steps, created, nil
}

func copyRawMap(m map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(m))
	for key, value := range m {
		out[key] = value
	}
	return out
}

func copyEntryMap(m map[string]map[string]any) map[string]map[string]any {
	out := make(map[string]map[string]any, len(m))
	for key, value := range m {
		out[key] = value
	}
	return out
}

func dirExists(project, rel string) bool {
	info, err := os.Stat(filepath.Join(project, rel))
	return err == nil && info.IsDir()
}

func piDiffers(a, b map[string]json.RawMessage) bool {
	if len(a) != len(b) {
		return true
	}
	for name, raw := range a {
		other, ok := b[name]
		if !ok {
			return true
		}
		ha, errA := hashPiEntry(raw)
		hb, errB := hashPiEntry(other)
		if errA != nil || errB != nil || ha != hb {
			return true
		}
	}
	return false
}

func diffCodexServers(original, next map[string]map[string]any) (map[string]map[string]any, error) {
	changes := map[string]map[string]any{}
	for name, entry := range next {
		old, ok := original[name]
		if !ok {
			changes[name] = entry
			continue
		}
		oldHash, err := hashCodexEntry(old)
		if err != nil {
			return nil, err
		}
		newHash, err := hashCodexEntry(entry)
		if err != nil {
			return nil, err
		}
		if oldHash != newHash {
			changes[name] = entry
		}
	}
	for name := range original {
		if _, ok := next[name]; !ok {
			changes[name] = nil
		}
	}
	return changes, nil
}

func checkMCPNormalizedCollisions(pi map[string]json.RawMessage, codex map[string]map[string]any, touched map[string]bool) error {
	for _, name := range modelib.SortedJSONKeys(pi) {
		if !touched[name] {
			continue
		}
		norm := modelib.NormalizeMCPServerName(name)
		for _, other := range modelib.SortedJSONKeys(pi) {
			if other == name {
				continue
			}
			if modelib.NormalizeMCPServerName(other) == norm {
				return fmt.Errorf("项目 %s 的 MCP 服务器 %q 与 %q 归一后重名", PiMCPRel, other, name)
			}
		}
	}
	names := make([]string, 0, len(codex))
	for name := range codex {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !touched[name] {
			continue
		}
		norm := modelib.NormalizeMCPServerName(name)
		for _, other := range names {
			if other == name {
				continue
			}
			if modelib.NormalizeMCPServerName(other) == norm {
				return fmt.Errorf("项目 %s 的 MCP 服务器 %q 与 %q 归一后重名", CodexConfigRel, other, name)
			}
		}
	}
	return nil
}
