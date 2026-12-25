package projwrite

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"amode/internal/atomicfile"
	"amode/internal/modelib"
)

// Clean 按清单逆向清理项目：删除 written 技能、还原 forced 备份、保留 external、
// 移除标记块、回收 created 中已清空的项。存在保留项时写回仅含保留项的清单。
// 第二返回值表示是否存在清单。
func Clean(home, project string, opts Options) ([]Action, bool, error) {
	if project == string(filepath.Separator) {
		return nil, false, errors.New("无法在根目录清理")
	}
	state := StateDir(home, project)
	old, err := Load(home, project)
	if err != nil || old == nil {
		return nil, false, err
	}
	agents, agentsErr := readAgents(project)
	if agentsErr != nil {
		agents = agentsState{}
	}
	steps, next, err := planClean(state, project, old, agents, agentsErr, opts)
	if err != nil {
		return nil, true, err
	}
	w := &dirWriter{state: state}
	actions := make([]Action, 0, len(steps))
	for _, s := range steps {
		if !s.internal {
			actions = append(actions, Action{Kind: s.kind, Path: s.path, Detail: s.detail})
		}
		if s.run == nil {
			continue
		}
		if err := s.run(w); err != nil {
			return nil, true, w.fail(err)
		}
	}
	created := old.Created
	if next.PromptHash != "" {
		created = nil
		for _, rel := range old.Created {
			if rel != AgentsRel {
				created = append(created, rel)
			}
		}
	}
	skip := map[string]bool{}
	if len(next.MCP) > 0 {
		skip[PiDirRel], skip[PiMCPRel] = true, true
		skip[CodexDirRel], skip[CodexConfigRel] = true, true
	}
	removed, err := pruneCreated(w, project, created, skip)
	if err != nil {
		return nil, true, w.fail(err)
	}
	if len(removed) > 0 {
		filtered := make([]string, 0, len(next.Created))
		for _, rel := range next.Created {
			if !removed[rel] {
				filtered = append(filtered, rel)
			}
		}
		next.Created = filtered
	}
	empty := len(next.Skills) == 0 && next.PromptHash == "" && len(next.MCP) == 0
	if empty {
		err = w.dropManifest()
	} else {
		err = w.commit(next)
	}
	if err != nil {
		return nil, true, w.fail(err)
	}
	w.close()
	if empty {
		pruneState(state)
	}
	return actions, true, nil
}

// planClean 按清单算出清理步骤与保留后的清单，期间不写任何文件。
func planClean(state, project string, old *Manifest, agents agentsState, agentsErr error, opts Options) ([]step, *Manifest, error) {
	var steps []step
	next := &Manifest{Mode: old.Mode, Skills: []Entry{}, MCP: []MCPEntry{}, Created: old.Created}
	for _, entry := range old.Skills {
		if entry.Origin == OriginExternal {
			continue // 项目自有且内容一致：保留
		}
		name := entry.Name
		target := filepath.Join(project, SkillsRel, name)
		backup := filepath.Join(state, BackupsName, name)
		dstHash, exists, err := hashTarget(target)
		if err != nil {
			return nil, nil, err
		}
		if entry.Origin == OriginForced && !modelib.IsDir(backup) {
			detail := "备份缺失 " + backup + "，无内容可还原"
			if exists {
				detail = "备份缺失 " + backup + "，保留未删除"
			}
			steps = append(steps, step{kind: Kept, path: name, detail: detail})
			continue
		}
		if exists && dstHash != entry.Hash && !opts.Force {
			detail := keepSkillDelete
			if entry.Origin == OriginForced {
				detail = "还原目标已被修改，备份留在 " + backup + "，--force 覆盖还原"
			}
			steps = append(steps, step{kind: Kept, path: name, detail: detail})
			next.Skills = append(next.Skills, entry)
			continue
		}
		switch {
		case entry.Origin == OriginForced:
			steps = append(steps, step{kind: Restored, path: name, run: func(w *dirWriter) error {
				return w.restoreSkill(target, backup)
			}})
		case exists:
			steps = append(steps, step{kind: Removed, path: name, run: func(w *dirWriter) error {
				return w.removeSkill(target)
			}})
		}
	}
	if old.PromptHash != "" {
		next.PromptHash, next.PromptNewline = old.PromptHash, old.PromptNewline
		switch {
		case agentsErr != nil:
			steps = append(steps, step{kind: PromptKept, path: AgentsRel, detail: agentsErr.Error()})
		case !agents.has:
			next.PromptHash, next.PromptNewline = "", false
		case old.PromptHash != hashString(agents.block.body) && !opts.Force:
			steps = append(steps, step{kind: PromptKept, path: AgentsRel, detail: keepPromptRemove})
		default:
			next.PromptHash, next.PromptNewline = "", false
			steps = append(steps, step{kind: PromptRemoved, path: AgentsRel, run: func(w *dirWriter) error {
				return w.writeAgents(filepath.Join(project, AgentsRel), removeBlock(agents.data, agents.block, old.PromptNewline), agents)
			}})
		}
	}
	mcpSteps, mcpKept, err := planCleanMCP(state, project, old, opts)
	if err != nil {
		return nil, nil, err
	}
	steps = append(steps, mcpSteps...)
	next.MCP = mcpKept
	return steps, next, nil
}

// pruneCreated 回收 amode 创建且已清空的文件与目录；返回本次移除的 created 路径集合。
// skip 中的相对路径不回收；MCP 文件读取/解析失败按保留处理，不阻断其他清理。
func pruneCreated(w *dirWriter, project string, created []string, skip map[string]bool) (map[string]bool, error) {
	type createdDir struct{ rel, path string }
	removed := map[string]bool{}
	var dirs []createdDir
	isMCP := func(rel string) bool { return rel == PiMCPRel || rel == CodexConfigRel }
	for _, rel := range created {
		if skip[rel] {
			continue
		}
		path := filepath.Join(project, rel)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			removed[rel] = true
			continue
		}
		if err != nil {
			if isMCP(rel) {
				continue
			}
			return nil, err
		}
		switch {
		case info.Mode().IsRegular():
			data, err := os.ReadFile(path)
			if err != nil {
				if isMCP(rel) {
					continue
				}
				return nil, err
			}
			remove := info.Size() == 0
			switch rel {
			case PiMCPRel:
				remove = emptyPiMCP(data)
			case CodexConfigRel:
				remove = len(bytes.TrimSpace(data)) == 0
			}
			if !remove {
				continue
			}
			if err := os.Remove(path); err != nil {
				return nil, err
			}
			perm := info.Mode().Perm()
			w.onUndo(func() error { return atomicfile.Write(path, data, perm) })
			removed[rel] = true
		case info.IsDir():
			dirs = append(dirs, createdDir{rel: rel, path: path})
		}
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i].path) > len(dirs[j].path) }) // 子目录在前
	for _, d := range dirs {
		entries, err := os.ReadDir(d.path)
		if errors.Is(err, os.ErrNotExist) {
			removed[d.rel] = true
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(entries) > 0 {
			continue
		}
		info, err := os.Lstat(d.path)
		if errors.Is(err, os.ErrNotExist) {
			removed[d.rel] = true
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := os.Remove(d.path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				removed[d.rel] = true
				continue
			}
			return nil, err
		}
		perm := info.Mode().Perm()
		w.onUndo(func() error { return os.Mkdir(d.path, perm) })
		removed[d.rel] = true
	}
	return removed, nil
}

// pruneState 删除状态目录里的暂存与空目录；留有备份时保留备份与状态目录。
func pruneState(state string) {
	entries, err := os.ReadDir(state)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), TmpPrefix) {
			os.RemoveAll(filepath.Join(state, entry.Name()))
		}
	}
	backups := filepath.Join(state, BackupsName)
	removeEmptyDirs(backups)
	os.Remove(backups)
	mcpBackups := mcpBackupRoot(state)
	removeEmptyDirs(mcpBackups)
	os.Remove(mcpBackups)
	os.Remove(state)
}

// removeEmptyDirs 自底向上删除空目录，保留含文件的目录。
func removeEmptyDirs(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			path := filepath.Join(root, entry.Name())
			removeEmptyDirs(path)
			os.Remove(path)
		}
	}
}
