package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"amode/internal/modelib"
	"amode/internal/projwrite"
	"amode/internal/skillsrc"
)

// initOptions 是 init 的已解析参数。
type initOptions struct {
	Name  string
	From  string
	Force bool
}

// parseInit 解析唯一位置参数（模式名）、--from 与 --force；位置参数与 flag 顺序任意。
func parseInit(args []string) (initOptions, bool) {
	var opts initOptions
	nameSet := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			if nameSet || opts.From != "" || opts.Force || i+1 != len(args)-1 {
				return initOptions{}, false
			}
			opts.Name, nameSet = args[i+1], true
			i++
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			if nameSet {
				return initOptions{}, false
			}
			opts.Name, nameSet = arg, true
			continue
		}
		name, value, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		switch name {
		case "force":
			if inline {
				return initOptions{}, false
			}
			opts.Force = true
		case "from":
			if opts.From != "" {
				return initOptions{}, false
			}
			if !inline {
				if i+1 == len(args) {
					return initOptions{}, false
				}
				i++
				value = args[i]
			}
			if value == "" {
				return initOptions{}, false
			}
			opts.From = value
		default:
			return initOptions{}, false
		}
	}
	if !nameSet || (opts.From == "" && opts.Force) {
		return initOptions{}, false
	}
	return opts, true
}

func runInit(args []string) int {
	opts, ok := parseInit(args)
	if !ok {
		return usage()
	}
	if !modelib.ValidName(opts.Name) {
		return fail(fmt.Errorf("模式名 %q 非法（不得为空、.、.. 或含路径分隔符）", opts.Name))
	}
	home, err := amodeHome()
	if err != nil {
		return fail(err)
	}
	libDir := filepath.Join(home, "modes")
	if opts.From == "" {
		if err := modelib.Create(libDir, opts.Name); err != nil {
			return fail(err)
		}
		fmt.Printf("已创建模式 %s\n", opts.Name)
		return 0
	}
	project, err := readProject(opts.From)
	if err != nil {
		return fail(err)
	}
	validPrompt := strings.TrimSpace(project.Prompt) != ""
	if !validPrompt && len(project.Skills) == 0 && len(project.Servers) == 0 {
		return fail(fmt.Errorf("项目 %s 没有可导入内容（提示词、技能、MCP 至少一项有效）", opts.From))
	}
	if !validPrompt {
		project.Prompt = ""
	}
	content := modelib.InitContent{Prompt: project.Prompt, Skills: project.Skills, MCP: project.Servers}
	warning, err := modelib.CreateFrom(libDir, opts.Name, content, opts.Force)
	if err != nil {
		return fail(err)
	}
	if warning != nil {
		fmt.Fprintf(os.Stderr, "警告：%v\n", warning)
	}
	for _, name := range project.Skipped {
		fmt.Printf("跳过仅覆盖的 Pi MCP 条目 %s\n", name)
	}
	fmt.Printf("已生成模式 %s\n", opts.Name)
	return 0
}

// projectContent 是 init --from 从项目收集到的有效内容。
type projectContent struct {
	Prompt  string
	Skills  []modelib.InitSkill
	Servers map[string]json.RawMessage
	Skipped []string
}

// readProject 读取项目提示词、技能与 MCP 配置；不读取其他路径或全局配置。
func readProject(project string) (projectContent, error) {
	info, err := os.Stat(project)
	if errors.Is(err, fs.ErrNotExist) {
		return projectContent{}, fmt.Errorf("项目路径 %s 不存在", project)
	}
	if err != nil {
		return projectContent{}, fmt.Errorf("读取项目路径 %s 失败：%v", project, err)
	}
	if !info.IsDir() {
		return projectContent{}, fmt.Errorf("项目路径 %s 不是目录", project)
	}
	prompt, err := projectPrompt(project)
	if err != nil {
		return projectContent{}, err
	}
	skills, err := projectSkills(project)
	if err != nil {
		return projectContent{}, err
	}
	servers, skipped, err := projwrite.ImportProjectMCP(project)
	if err != nil {
		return projectContent{}, err
	}
	return projectContent{Prompt: prompt, Skills: skills, Servers: servers, Skipped: skipped}, nil
}

// projectPrompt 读取项目根 AGENTS.md；缺失返回空，含标记块取块内文本，否则整份。
func projectPrompt(project string) (string, error) {
	data, err := os.ReadFile(filepath.Join(project, "AGENTS.md"))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("读取 AGENTS.md 失败：%v", err)
	}
	return projwrite.ExtractPrompt(data)
}

// projectSkills 导入项目 .agents/skills/ 下全部含 SKILL.md 的技能。
func projectSkills(project string) ([]modelib.InitSkill, error) {
	root := filepath.Join(project, ".agents", "skills")
	info, err := os.Stat(root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取 .agents/skills 失败：%v", err)
	}
	if !info.IsDir() {
		return nil, errors.New(".agents/skills 不是目录")
	}
	found, err := skillsrc.Discover(root)
	if err != nil {
		return nil, fmt.Errorf("发现技能失败：%v", err)
	}
	skills := make([]modelib.InitSkill, 0, len(found))
	for _, skill := range found {
		skills = append(skills, modelib.InitSkill{Name: skill.Name, Dir: skill.Dir})
	}
	return skills, nil
}
