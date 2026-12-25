// Package projwrite 把模式内容写入项目目录；写入状态存放在 <home>/projects/<项目绝对路径>。
package projwrite

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"amode/internal/atomicfile"
	"amode/internal/modelib"
)

// 写入状态目录的组成与项目内的写入面。
const (
	ProjectsDir  = "projects" // <home>/projects/<项目绝对路径>
	ManifestName = "manifest.json"
	BackupsName  = "backups"
	TmpPrefix    = "tmp-"

	AgentsDir = ".agents"
	SkillsRel = ".agents/skills"
	AgentsRel = "AGENTS.md"

	tmpFilePrefix = ".amode-tmp-"
)

// 清单条目的来源。
const (
	OriginWritten  = "written"  // amode 写入
	OriginForced   = "forced"   // --force 覆盖项目自有内容，备份在状态目录的 backups/ 下
	OriginExternal = "external" // 项目自有且与模式内容一致
)

// Entry 是清单中的一项技能；备份位置由技能名推导。
type Entry struct {
	Name   string `json:"name"`
	Hash   string `json:"hash"`
	Origin string `json:"origin"`
}

// Manifest 是项目写入清单。
type Manifest struct {
	Mode          string     `json:"mode"`
	Skills        []Entry    `json:"skills"`
	MCP           []MCPEntry `json:"mcp,omitempty"`
	PromptHash    string     `json:"promptHash,omitempty"`
	PromptNewline bool       `json:"promptNewline,omitempty"` // 追加块前补过行尾换行
	Created       []string   `json:"created,omitempty"`
}

// StateDir 返回项目的写入状态目录；project 是绝对路径。
func StateDir(home, project string) string {
	return filepath.Join(home, ProjectsDir, project)
}

// find 返回名为 name 的条目。
func (m *Manifest) find(name string) *Entry {
	if m == nil {
		return nil
	}
	for i := range m.Skills {
		if m.Skills[i].Name == name {
			return &m.Skills[i]
		}
	}
	return nil
}

// Load 读入项目清单；不存在时返回 nil, nil。
func Load(home, project string) (*Manifest, error) {
	return load(StateDir(home, project))
}

// load 读入状态目录中的清单；不存在时返回 nil, nil。
func load(state string) (*Manifest, error) {
	path := filepath.Join(state, ManifestName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, corrupt(path, err)
	}
	if err := m.validate(path); err != nil {
		return nil, err
	}
	return &m, nil
}

// validate 校验清单语义：技能名是单级目录名，来源是已知枚举，created 是受控相对路径。
func (m *Manifest) validate(path string) error {
	if m.Mode == "" {
		return corrupt(path, errors.New("缺少 mode"))
	}
	seen := make(map[string]bool, len(m.Skills))
	for _, entry := range m.Skills {
		name := entry.Name
		if name == "" || name == "." || name == ".." || filepath.Base(name) != name {
			return corrupt(path, fmt.Errorf("技能名 %q 非法", name))
		}
		if seen[name] {
			return corrupt(path, fmt.Errorf("技能名 %q 重复", name))
		}
		seen[name] = true
		if entry.Origin != OriginWritten && entry.Origin != OriginForced && entry.Origin != OriginExternal {
			return corrupt(path, fmt.Errorf("来源 %q 非法", entry.Origin))
		}
	}
	mcpSeen := make(map[string]bool, len(m.MCP))
	mcpNormalized := make(map[string]string, len(m.MCP))
	for _, entry := range m.MCP {
		if !modelib.ValidMCPServerName(entry.Name) {
			return corrupt(path, fmt.Errorf("MCP 服务器名 %q 非法", entry.Name))
		}
		if mcpSeen[entry.Name] {
			return corrupt(path, fmt.Errorf("MCP 服务器名 %q 重复", entry.Name))
		}
		mcpSeen[entry.Name] = true
		norm := modelib.NormalizeMCPServerName(entry.Name)
		if prev, ok := mcpNormalized[norm]; ok {
			return corrupt(path, fmt.Errorf("MCP 服务器名 %q 与 %q 归一后重名", prev, entry.Name))
		}
		mcpNormalized[norm] = entry.Name
		if entry.Origin != OriginWritten && entry.Origin != OriginForced && entry.Origin != OriginExternal {
			return corrupt(path, fmt.Errorf("MCP 来源 %q 非法", entry.Origin))
		}
	}
	for _, created := range m.Created {
		if !createdPaths[created] {
			return corrupt(path, fmt.Errorf("created 路径 %q 非法", created))
		}
	}
	return nil
}

// createdPaths 是 apply 唯一会创建的项目路径。
var createdPaths = map[string]bool{
	AgentsRel:      true,
	AgentsDir:      true,
	SkillsRel:      true,
	PiDirRel:       true,
	PiMCPRel:       true,
	CodexDirRel:    true,
	CodexConfigRel: true,
}

// corruptError 是清单内容损坏的错误；读取失败不属此类。
type corruptError struct{ error }

// IsCorrupt 报告 err 是否为清单内容损坏。
func IsCorrupt(err error) bool {
	var target corruptError
	return errors.As(err, &target)
}

// corrupt 组装清单损坏的错误，提示重建。
func corrupt(path string, err error) error {
	return corruptError{fmt.Errorf("%s 损坏：%v（删除该文件后重新 amode apply）", path, err)}
}

// save 原子写清单；内容与现有文件相同时不写，保持重复 apply 无文件修改。
func save(state string, m *Manifest) error {
	if m.Skills == nil {
		m.Skills = []Entry{}
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	path := filepath.Join(state, ManifestName)
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
		return nil
	}
	return atomicfile.Write(path, data, 0o600)
}

// cleanTmp 删除项目根目录里遗留的临时文件。
func cleanTmp(project string) {
	entries, err := os.ReadDir(project)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), tmpFilePrefix) {
			os.Remove(filepath.Join(project, entry.Name()))
		}
	}
}
