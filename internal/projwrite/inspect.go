package projwrite

import (
	"encoding/json"
	"path/filepath"
	"sort"

	"amode/internal/modelib"
)

// 技能与 MCP 条目级不一致的说明。
const (
	DiffModified    = "写入内容已被修改"
	DiffRemoved     = "写入后已被删除"
	DiffStale       = "与模式库内容不同"
	DiffUnparseable = "配置文件无法解析"
)

// Diff 是技能级不一致的一项。
type Diff struct{ Name, Kind string }

// State 是项目写入状态与清单、模式库的对比结果。
type State struct {
	Modified bool   // 写入内容与清单不符
	Stale    bool   // 与模式库当前内容不同
	Items    []Diff // 技能级差异，按技能名升序
}

// Inspect 对比项目内容与清单、模式库；old 为已加载的清单，可为 nil。
func Inspect(project string, m modelib.Mode, old *Manifest) (State, error) {
	if old == nil {
		return State{}, nil
	}
	var st State
	kinds := map[string]string{}
	set := func(name, kind string) {
		if cur, ok := kinds[name]; ok && cur != DiffStale {
			return // 被改与被删优先于与模式库不同
		}
		kinds[name] = kind
	}
	for _, entry := range old.Skills {
		if entry.Origin == OriginExternal {
			continue
		}
		hash, exists, err := hashTarget(filepath.Join(project, SkillsRel, entry.Name))
		if err != nil {
			return st, err
		}
		switch {
		case !exists:
			st.Modified = true
			set(entry.Name, DiffRemoved)
		case hash != entry.Hash:
			st.Modified = true
			set(entry.Name, DiffModified)
		}
	}
	agents, err := readAgents(project)
	switch {
	case err != nil:
		st.Modified = true
	case agents.has != (old.PromptHash != ""),
		agents.has && hashString(agents.block.body) != old.PromptHash,
		agents.has && string(agents.data[agents.block.start:agents.block.end]) !=
			string(renderBlock(old.Mode, string(agents.block.body))):
		st.Modified = true
	}
	if m.Name != old.Mode {
		st.Stale = true
	}
	prompt, err := readPrompt(m)
	if err != nil {
		return st, err
	}
	if promptHash(prompt) != old.PromptHash {
		st.Stale = true
	}
	seen := make(map[string]bool, len(m.Skills))
	for _, src := range m.Skills {
		name := filepath.Base(src)
		seen[name] = true
		entry := old.find(name)
		if entry != nil && entry.Origin == OriginExternal {
			continue
		}
		hash, err := modelib.DirHash(src)
		if err != nil {
			return st, err
		}
		if entry == nil || entry.Hash != hash {
			st.Stale = true
			set(name, DiffStale)
		}
	}
	for _, entry := range old.Skills {
		if entry.Origin != OriginExternal && !seen[entry.Name] {
			st.Stale = true
			set(entry.Name, DiffStale)
		}
	}

	cfg, err := readModeMCPConfig(m)
	if err != nil {
		return st, err
	}
	rendered := make(map[string]renderedMCPServer, len(cfg.Servers))
	renderFailed := map[string]bool{}
	for _, name := range cfg.Names() {
		r, err := renderMCPServer(name, cfg.Servers[name])
		if err != nil {
			renderFailed[name] = true
			continue
		}
		rendered[name] = r
	}
	mcpUnparseable := false
	if len(old.MCP) > 0 || len(cfg.Servers) > 0 {
		piState, piErr := readPiMCP(project)
		codexState, codexErr := readCodexMCP(project)
		if piErr != nil || codexErr != nil {
			st.Modified = true
			mcpUnparseable = true
		} else {
			hasManaged := false
			for _, entry := range old.MCP {
				if entry.Origin != OriginExternal {
					hasManaged = true
					break
				}
			}
			if hasManaged {
				for _, entry := range old.MCP {
					if entry.Origin == OriginExternal {
						continue
					}
					piHash, piExists, piErr := piHashEntry(piState.servers, entry.Name)
					codexHash, codexExists, codexErr := codexHashEntry(codexState.servers, entry.Name)
					if piErr != nil || codexErr != nil {
						st.Modified = true
						mcpUnparseable = true
						break
					}
					switch {
					case !piExists || !codexExists:
						st.Modified = true
						set("mcp/"+entry.Name, DiffRemoved)
					case piHash != entry.PiHash || codexHash != entry.CodexHash:
						st.Modified = true
						set("mcp/"+entry.Name, DiffModified)
					}
				}
			}
		}
		oldByName := make(map[string]MCPEntry, len(old.MCP))
		for _, entry := range old.MCP {
			oldByName[entry.Name] = entry
		}
		for name, r := range rendered {
			entry, ok := oldByName[name]
			if ok && entry.Origin == OriginExternal {
				continue
			}
			if !ok || entry.PiHash != r.PiHash || entry.CodexHash != r.CodexHash {
				st.Stale = true
				set("mcp/"+name, DiffStale)
			}
		}
		for name := range renderFailed {
			entry, ok := oldByName[name]
			if ok && entry.Origin == OriginExternal {
				continue
			}
			st.Stale = true
			set("mcp/"+name, DiffStale)
		}
		for _, entry := range old.MCP {
			if entry.Origin == OriginExternal || renderFailed[entry.Name] {
				continue
			}
			if _, ok := rendered[entry.Name]; !ok {
				st.Stale = true
				set("mcp/"+entry.Name, DiffStale)
			}
		}
	}

	for name, kind := range kinds {
		st.Items = append(st.Items, Diff{Name: name, Kind: kind})
	}
	if mcpUnparseable {
		st.Items = append(st.Items, Diff{Name: "mcp", Kind: DiffUnparseable})
	}
	sort.SliceStable(st.Items, func(i, j int) bool { return st.Items[i].Name < st.Items[j].Name })
	return st, nil
}

// piHashEntry 返回项目 Pi 中某个服务器的规范化摘要。
func piHashEntry(servers map[string]json.RawMessage, name string) (string, bool, error) {
	raw, ok := servers[name]
	if !ok {
		return "", false, nil
	}
	hash, err := hashPiEntry(raw)
	return hash, true, err
}

// codexHashEntry 返回项目 Codex 中某个服务器的规范化摘要。
func codexHashEntry(servers map[string]map[string]any, name string) (string, bool, error) {
	entry, ok := servers[name]
	if !ok {
		return "", false, nil
	}
	hash, err := hashCodexEntry(entry)
	return hash, true, err
}

// promptHash 返回模式提示词的摘要；空提示词记为空串。
func promptHash(prompt string) string {
	if prompt == "" {
		return ""
	}
	return hashString(prompt)
}
