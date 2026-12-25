package projwrite

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"amode/internal/modelib"
)

// Options 是一次同步的选项。
type Options struct{ Force bool }

// 保留项的提示文案，apply 与 clean 共用。
const (
	keepSkillCover   = "内容已被修改，--force 覆盖"
	keepSkillDelete  = "内容已被修改，--force 删除"
	keepPromptCover  = "标记块内容已被修改，--force 覆盖"
	keepPromptRemove = "标记块内容已被修改，--force 移除"
	keepMCPCover     = "内容已被修改，--force 覆盖"
	keepMCPDelete    = "内容已被修改，--force 删除"
)

// Action 是一项同步结果；Kind 决定命令层的输出方式。
type Action struct {
	Kind   string
	Path   string
	Detail string
}

// Action 的种类。
const (
	Written        = "written"         // 写入技能
	Forced         = "forced"          // 覆盖项目自有技能并备份
	Removed        = "removed"         // 删除 amode 写入的技能
	Restored       = "restored"        // 删除写入内容并还原创始备份
	Kept           = "kept"            // 内容被手改，保留未动
	PromptAdded    = "prompt-added"    // 追加标记块
	PromptReplaced = "prompt-replaced" // 替换标记块
	PromptRemoved  = "prompt-removed"  // 移除标记块
	PromptKept     = "prompt-kept"     // 标记块被手改，保留未动
	McpWritten     = "mcp-written"     // 写入 MCP 条目
	McpForced      = "mcp-forced"      // 覆盖项目自有 MCP 条目并备份
	McpRemoved     = "mcp-removed"     // 删除 amode 写入的 MCP 条目
	McpRestored    = "mcp-restored"    // 还原 MCP 条目备份
	Warning        = "warning"         // 只提示
)

// 内部步骤种类：仅用于执行与警告，不进入 Action 输出。
const (
	stepPiFile    = "step-pi-file"
	stepCodexFile = "step-codex-file"
	stepMCPBackup = "step-mcp-backup"
	stepMCPDrop   = "step-mcp-drop"
)

// Sync 使项目目录与模式内容一致：校验前置全部通过后才写入，任一写入失败回滚到调用前状态。
func Sync(home, project string, m modelib.Mode, opts Options) ([]Action, error) {
	if project == string(filepath.Separator) {
		return nil, errors.New("无法在根目录写入")
	}
	cleanTmp(project)
	next, steps, err := plan(home, project, m, opts)
	if err != nil {
		return nil, err
	}
	w := &dirWriter{state: StateDir(home, project)}
	actions := make([]Action, 0, len(steps))
	for _, s := range steps {
		if !s.internal {
			actions = append(actions, Action{Kind: s.kind, Path: s.path, Detail: s.detail})
		}
		if s.run == nil {
			continue
		}
		if err := s.run(w); err != nil {
			return nil, w.fail(err)
		}
	}
	if err := w.commit(next); err != nil {
		return nil, w.fail(err)
	}
	w.close()
	return actions, nil
}

// step 是一项同步结果及其副作用；run 为空表示只报告。
type step struct {
	kind     string
	path     string
	detail   string
	run      func(*dirWriter) error
	internal bool
}

// plan 校验前置并算出新清单与全部步骤，期间不写任何文件。
func plan(home, project string, m modelib.Mode, opts Options) (*Manifest, []step, error) {
	old, err := Load(home, project)
	if err != nil {
		return nil, nil, err
	}
	agents, err := readAgents(project)
	if err != nil {
		return nil, nil, err
	}
	prompt, err := readPrompt(m)
	if err != nil {
		return nil, nil, err
	}

	next := &Manifest{Mode: m.Name, Skills: []Entry{}}
	if old != nil {
		next.Created = append(next.Created, old.Created...)
	}
	steps, err := planSkills(home, project, m, old, next, opts)
	if err != nil {
		return nil, nil, err
	}
	result, err := planPrompt(project, m, old, agents, prompt, opts)
	if err != nil {
		return nil, nil, err
	}
	next.PromptHash = result.hash
	next.PromptNewline = result.newline
	next.Created = addUnique(next.Created, result.created...)
	steps = append(steps, result.steps...)
	mcpSteps, mcpCreated, err := planMCP(home, project, m, old, next, opts)
	if err != nil {
		return nil, nil, err
	}
	steps = append(steps, mcpSteps...)
	next.Created = addUnique(next.Created, createdDirs(project, steps)...)
	next.Created = addUnique(next.Created, mcpCreated...)
	warnings := planWarnings(home, project, old, agents, steps)
	return next, append(steps, warnings...), nil
}

// agentsState 是 AGENTS.md 的原内容、其中的标记块与权限位。
type agentsState struct {
	data   []byte
	exists bool
	perm   os.FileMode
	block  block
	has    bool
}

// readAgents 读入 AGENTS.md 并解析其中的标记块。
func readAgents(project string) (agentsState, error) {
	state := agentsState{perm: 0o644}
	path := filepath.Join(project, AgentsRel)
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if !info.Mode().IsRegular() {
		return state, fmt.Errorf("%s 不是普通文件", AgentsRel)
	}
	if state.data, err = os.ReadFile(path); err != nil {
		return state, err
	}
	state.exists, state.perm = true, info.Mode().Perm()
	state.block, state.has, err = findBlock(state.data)
	return state, err
}

// readPrompt 读入模式提示词并保证自带行尾换行；去空白后为空时返回空串。
func readPrompt(m modelib.Mode) (string, error) {
	if m.Prompt == "" {
		return "", nil
	}
	data, err := os.ReadFile(m.Prompt)
	if err != nil {
		return "", err
	}
	prompt := string(data)
	if strings.TrimSpace(prompt) == "" {
		return "", nil
	}
	if !strings.HasSuffix(prompt, "\n") {
		prompt += "\n"
	}
	return prompt, nil
}

// planSkills 按清单判定每个技能的归属与动作，结果写入 next.Skills。
func planSkills(home, project string, m modelib.Mode, old, next *Manifest, opts Options) ([]step, error) {
	state := StateDir(home, project)
	steps, err := planLeftovers(project, state, old, next, m, opts)
	if err != nil {
		return nil, err
	}
	var conflicts []string
	for _, src := range m.Skills {
		name := filepath.Base(src)
		target := filepath.Join(project, SkillsRel, name)
		srcHash, err := modelib.DirHash(src)
		if err != nil {
			return nil, err
		}
		dstHash, exists, err := hashTarget(target)
		if err != nil {
			return nil, err
		}
		entry := old.find(name)
		managed := entry != nil && entry.Origin != OriginExternal

		switch {
		case managed && exists && dstHash == srcHash:
			next.Skills = append(next.Skills, Entry{Name: name, Hash: srcHash, Origin: entry.Origin})
		case managed && exists && dstHash != entry.Hash && !opts.Force:
			steps = append(steps, step{kind: Kept, path: name, detail: keepSkillCover})
			next.Skills = append(next.Skills, *entry)
		case managed:
			// 已归 amode 管理：直接替换，不再产生备份。
			next.Skills = append(next.Skills, Entry{Name: name, Hash: srcHash, Origin: entry.Origin})
			steps = append(steps, writeStep(name, src, target, OriginWritten, ""))
		case !exists:
			next.Skills = append(next.Skills, Entry{Name: name, Hash: srcHash, Origin: OriginWritten})
			steps = append(steps, writeStep(name, src, target, OriginWritten, ""))
		case dstHash == srcHash:
			next.Skills = append(next.Skills, Entry{Name: name, Hash: srcHash, Origin: OriginExternal})
		case !opts.Force:
			conflicts = append(conflicts, name)
		default:
			next.Skills = append(next.Skills, Entry{Name: name, Hash: srcHash, Origin: OriginForced})
			steps = append(steps, writeStep(name, src, target, OriginForced, filepath.Join(state, BackupsName, name)))
		}
	}
	if len(conflicts) > 0 {
		return nil, fmt.Errorf("技能 %s 与项目自有内容不同，未写入任何文件（--force 覆盖并备份）", strings.Join(conflicts, "、"))
	}
	sort.Slice(next.Skills, func(i, j int) bool { return next.Skills[i].Name < next.Skills[j].Name })
	return steps, nil
}

// planLeftovers 处理清单里有、新模式没有的条目：有备份就还原，其次删除，最后才移出清单。
func planLeftovers(project, state string, old, next *Manifest, m modelib.Mode, opts Options) ([]step, error) {
	if old == nil {
		return nil, nil
	}
	kept := make(map[string]bool, len(m.Skills))
	for _, src := range m.Skills {
		kept[filepath.Base(src)] = true
	}
	var steps []step
	for _, entry := range old.Skills {
		if kept[entry.Name] || entry.Origin == OriginExternal {
			continue
		}
		target := filepath.Join(project, SkillsRel, entry.Name)
		dstHash, exists, err := hashTarget(target)
		if err != nil {
			return nil, err
		}
		if exists && dstHash != entry.Hash && !opts.Force {
			steps = append(steps, step{kind: Kept, path: entry.Name, detail: keepSkillDelete})
			next.Skills = append(next.Skills, entry)
			continue
		}
		backup := filepath.Join(state, BackupsName, entry.Name)
		switch {
		case modelib.IsDir(backup):
			// 备份存在就还原；目标已被手删时同样还原。
			steps = append(steps, step{kind: Restored, path: entry.Name, run: func(w *dirWriter) error {
				return w.restoreSkill(target, backup)
			}})
		case !exists:
			// 已被删除且无可还原内容：只移出清单。
		default:
			steps = append(steps, step{kind: Removed, path: entry.Name, run: func(w *dirWriter) error {
				return w.removeSkill(target)
			}})
		}
	}
	return steps, nil
}

// writeStep 生成写入技能的步骤；backup 非空时先把原内容存为初始备份。
func writeStep(name, src, target, origin, backup string) step {
	kind := Written
	if origin == OriginForced {
		kind = Forced
	}
	return step{kind: kind, path: name, detail: backup, run: func(w *dirWriter) error {
		return w.writeSkill(src, target, backup)
	}}
}

// promptResult 是提示词的处理结果。
type promptResult struct {
	steps   []step
	hash    string
	newline bool
	created []string
}

// planPrompt 决定标记块的新增、替换、移除或保留。
func planPrompt(project string, m modelib.Mode, old *Manifest, agents agentsState, prompt string, opts Options) (promptResult, error) {
	prevHash, prevNL := "", false
	if old != nil {
		prevHash, prevNL = old.PromptHash, old.PromptNewline
	}
	modified := agents.has && old != nil && prevHash != hashString(agents.block.body)

	write := func(kind string, data []byte, newline bool) promptResult {
		plan := promptResult{newline: newline}
		if prompt != "" { // 未写提示词时不产出摘要，两个空态同构
			plan.hash = hashString(prompt)
		}
		if !agents.exists {
			plan.created = []string{AgentsRel}
		}
		plan.steps = []step{{kind: kind, path: AgentsRel, run: func(w *dirWriter) error {
			return w.writeAgents(filepath.Join(project, AgentsRel), data, agents)
		}}}
		return plan
	}
	keep := func(kind, detail string) promptResult {
		return promptResult{hash: prevHash, newline: prevNL, steps: []step{{kind: kind, path: AgentsRel, detail: detail}}}
	}

	switch {
	case prompt == "" && !agents.has:
		return promptResult{}, nil
	case prompt == "":
		if modified && !opts.Force {
			return keep(PromptKept, keepPromptRemove), nil
		}
		return write(PromptRemoved, removeBlock(agents.data, agents.block, prevNL), false), nil
	case !agents.has:
		data, added := appendBlock(agents.data, m.Name, prompt)
		return write(PromptAdded, data, added), nil
	case string(agents.data[agents.block.start:agents.block.end]) == string(renderBlock(m.Name, prompt)):
		return promptResult{hash: hashString(prompt), newline: prevNL}, nil
	case modified && !opts.Force:
		return keep(PromptKept, keepPromptCover), nil
	default:
		return write(PromptReplaced, replaceBlock(agents.data, agents.block, m.Name, prompt), prevNL), nil
	}
}

// createdDirs 返回本次写入技能会新建的目录。
func createdDirs(project string, steps []step) []string {
	writes := false
	for _, s := range steps {
		if s.kind == Written || s.kind == Forced {
			writes = true
			break
		}
	}
	if !writes {
		return nil
	}
	var dirs []string
	for _, rel := range []string{AgentsDir, SkillsRel} {
		if _, err := os.Stat(filepath.Join(project, rel)); err != nil {
			dirs = append(dirs, rel)
		}
	}
	return dirs
}

// planWarnings 生成祖先叠加、git 跟踪与忽略建议三类提示。
func planWarnings(home, project string, old *Manifest, agents agentsState, steps []step) []step {
	var warnings []step
	if detail, ok := ancestorWarning(home, project); ok {
		warnings = append(warnings, step{kind: Warning, detail: detail})
	}
	var ignored []string
	for _, s := range steps {
		switch s.kind {
		case PromptAdded, PromptReplaced, PromptRemoved:
			if tracked(project, AgentsRel) {
				warnings = append(warnings, step{kind: Warning, detail: "警告：" + AgentsRel + " 已被 git 跟踪，标记块改动将进入 git diff"})
			}
		case Written, Forced:
			ignored = append(ignored, filepath.Join(SkillsRel, s.path)+"/")
			if s.kind == Forced && tracked(project, filepath.Join(SkillsRel, s.path)) {
				warnings = append(warnings, step{kind: Warning, detail: "警告：技能 " + s.path + " 已被 git 跟踪，覆盖改动将进入 git diff"})
			}
		case stepPiFile:
			if tracked(project, PiMCPRel) {
				warnings = append(warnings, step{kind: Warning, detail: "警告：" + PiMCPRel + " 已被 git 跟踪，改动将进入 git diff"})
			}
		case stepCodexFile:
			if tracked(project, CodexConfigRel) {
				warnings = append(warnings, step{kind: Warning, detail: "警告：" + CodexConfigRel + " 已被 git 跟踪，改动将进入 git diff"})
			}
		}
	}
	if old == nil && inRepo(project) {
		if !agents.exists {
			ignored = append(ignored, AgentsRel)
		}
		if len(ignored) > 0 {
			warnings = append(warnings, step{kind: Warning, detail: "建议加入 .gitignore：" + strings.Join(ignored, "、")})
		}
	}
	return warnings
}

// ancestorWarning 返回最近祖先目录的写入模式提示。
func ancestorWarning(home, project string) (string, bool) {
	for p := filepath.Dir(project); ; {
		if m, err := Load(home, p); err == nil && m != nil {
			return fmt.Sprintf("警告：祖先目录 %s 已写入模式 %s，后端加载时两者叠加", p, m.Mode), true
		}
		parent := filepath.Dir(p)
		if parent == p {
			return "", false
		}
		p = parent
	}
}

// hashTarget 返回技能目录的摘要；不存在返回 false。
func hashTarget(target string) (string, bool, error) {
	info, err := os.Stat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !info.IsDir() {
		return "", true, nil
	}
	hash, err := modelib.DirHash(target)
	return hash, true, err
}

// hashString 返回字符串的 SHA-256 十六进制摘要。
func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// addUnique 追加不重复的路径，保留已有顺序。
func addUnique(values []string, extra ...string) []string {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		seen[value] = true
	}
	for _, value := range extra {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		values = append(values, value)
	}
	return values
}
