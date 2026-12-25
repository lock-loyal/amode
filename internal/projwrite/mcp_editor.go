package projwrite

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"amode/internal/modelib"
)

// mcpEditor 承载一次 MCP 变更的 Pi/Codex 条目集合与已改写名称。
type mcpEditor struct {
	pi      map[string]json.RawMessage
	codex   map[string]map[string]any
	touched map[string]bool
}

func newMCPEditor(pi map[string]json.RawMessage, codex map[string]map[string]any) *mcpEditor {
	return &mcpEditor{
		pi:      copyRawMap(pi),
		codex:   copyEntryMap(codex),
		touched: map[string]bool{},
	}
}

// setPi 按 hash 判定是否需要改写；托管条目按模式渲染结果整体替换。
func (e *mcpEditor) setPi(name string, raw json.RawMessage) (bool, error) {
	if current, ok := e.pi[name]; ok {
		currentHash, err := hashPiEntry(current)
		if err != nil {
			return false, err
		}
		nextHash, err := hashPiEntry(raw)
		if err != nil {
			return false, err
		}
		if currentHash == nextHash {
			return false, nil
		}
	}
	e.pi[name] = append(json.RawMessage(nil), raw...)
	e.touched[name] = true
	return true, nil
}

func (e *mcpEditor) deletePi(name string) bool {
	if _, ok := e.pi[name]; !ok {
		return false
	}
	delete(e.pi, name)
	return true
}

func (e *mcpEditor) setCodex(name string, entry map[string]any) (bool, error) {
	if current, ok := e.codex[name]; ok {
		currentHash, err := hashCodexEntry(current)
		if err != nil {
			return false, err
		}
		nextHash, err := hashCodexEntry(entry)
		if err != nil {
			return false, err
		}
		if currentHash == nextHash {
			return false, nil
		}
	}
	e.codex[name] = entry
	e.touched[name] = true
	return true, nil
}

func (e *mcpEditor) deleteCodex(name string) bool {
	if _, ok := e.codex[name]; !ok {
		return false
	}
	delete(e.codex, name)
	return true
}

func (e *mcpEditor) piHash(name string) (string, bool, error) {
	raw, ok := e.pi[name]
	if !ok {
		return "", false, nil
	}
	hash, err := hashPiEntry(raw)
	return hash, true, err
}

func (e *mcpEditor) codexHash(name string) (string, bool, error) {
	entry, ok := e.codex[name]
	if !ok {
		return "", false, nil
	}
	hash, err := hashCodexEntry(entry)
	return hash, true, err
}

// mcpFileWriteSteps 生成 Pi/Codex 写文件步骤并返回本次创建的相对路径。
func mcpFileWriteSteps(project string, piState piMCPState, codexState codexMCPState,
	piVals map[string]json.RawMessage, codexVals map[string]map[string]any, trackCreated bool) ([]step, []string, error) {
	var steps []step
	var created []string
	if piDiffers(piState.servers, piVals) {
		data, err := piState.encode(piVals)
		if err != nil {
			return nil, nil, fmt.Errorf("编码 %s 失败：%v", PiMCPRel, err)
		}
		if !piState.exists || !bytes.Equal(data, piState.data) {
			if trackCreated && !piState.exists {
				if !dirExists(project, PiDirRel) {
					created = append(created, PiDirRel)
				}
				created = append(created, PiMCPRel)
			}
			steps = append(steps, step{
				kind:     stepPiFile,
				internal: true,
				run: func(w *dirWriter) error {
					return w.writeProjectFile(filepath.Join(project, PiMCPRel), data)
				},
			})
		}
	}
	codexChanges, err := diffCodexServers(codexState.servers, codexVals)
	if err != nil {
		return nil, nil, err
	}
	if len(codexChanges) > 0 {
		data, err := codexState.edit(codexChanges)
		if err != nil {
			return nil, nil, err
		}
		if !codexState.exists || !bytes.Equal(data, codexState.data) {
			if trackCreated && !codexState.exists {
				if !dirExists(project, CodexDirRel) {
					created = append(created, CodexDirRel)
				}
				created = append(created, CodexConfigRel)
			}
			steps = append(steps, step{
				kind:     stepCodexFile,
				internal: true,
				run: func(w *dirWriter) error {
					return w.writeProjectFile(filepath.Join(project, CodexConfigRel), data)
				},
			})
		}
	}
	return steps, created, nil
}

// mcpDropStep 在成功清理后删除已还原的备份。
func mcpDropStep(paths []string) step {
	drops := append([]string(nil), paths...)
	return step{
		kind:     stepMCPDrop,
		internal: true,
		run: func(w *dirWriter) error {
			w.drop = append(w.drop, drops...)
			return nil
		},
	}
}

// mcpForcedBackups 是 forced 条目两端备份的读取结果。
type mcpForcedBackups struct {
	pi, codex             mcpBackupEntry
	piExists, codexExists bool
	piPath, codexPath     string
	invalidPath           string
	invalidErr            error
}

// loadMCPForcedBackups 读取 forced 条目的两端备份；读取/解析错误记录在 invalidPath。
func loadMCPForcedBackups(state, name string) mcpForcedBackups {
	b := mcpForcedBackups{
		piPath:    mcpBackupPath(state, mcpBackendPi, name),
		codexPath: mcpBackupPath(state, mcpBackendCodex, name),
	}
	var err error
	b.pi, b.piExists, err = readMCPBackup(b.piPath, false)
	if err != nil {
		b.invalidPath, b.invalidErr = b.piPath, err
		return b
	}
	b.codex, b.codexExists, err = readMCPBackup(b.codexPath, true)
	if err != nil {
		b.invalidPath, b.invalidErr = b.codexPath, err
	}
	return b
}

// missingPaths 返回缺失的备份路径；两端都在时返回空切片。
func (b mcpForcedBackups) missingPaths() []string {
	var missing []string
	if !b.piExists {
		missing = append(missing, b.piPath)
	}
	if !b.codexExists {
		missing = append(missing, b.codexPath)
	}
	return missing
}

// mcpBackupIssueDetail 组装备份缺失或无效时的保留提示。
func mcpBackupIssueDetail(kind string, paths []string, hasProjectEntry bool) string {
	suffix := "无内容可还原"
	if hasProjectEntry {
		suffix = "保留未删除"
	}
	return kind + " " + strings.Join(paths, "、") + "，" + suffix
}

// keepMCPRestoreDetail 返回 forced 条目手改且无 --force 时的保留提示。
func keepMCPRestoreDetail(backupRoot string) string {
	return "还原目标已被修改，备份留在 " + backupRoot + "，--force 覆盖还原"
}

// mcpNormalizedCollision 返回与 name 归一后重名的现有项目条目名；
// piRestore/codexRestore 指定该端是否会写入非 null 备份。
func mcpNormalizedCollision(name string, pi map[string]json.RawMessage, codex map[string]map[string]any, piRestore, codexRestore bool) (string, bool) {
	norm := modelib.NormalizeMCPServerName(name)
	if piRestore {
		for _, other := range modelib.SortedJSONKeys(pi) {
			if other == name {
				continue
			}
			if modelib.NormalizeMCPServerName(other) == norm {
				return other, true
			}
		}
	}
	if codexRestore {
		names := make([]string, 0, len(codex))
		for other := range codex {
			names = append(names, other)
		}
		sort.Strings(names)
		for _, other := range names {
			if other == name {
				continue
			}
			if modelib.NormalizeMCPServerName(other) == norm {
				return other, true
			}
		}
	}
	return "", false
}
