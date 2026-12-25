package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"amode/internal/modelib"
	"amode/internal/selector"
	"amode/internal/skillsrc"
)

// removeOptions 是 remove 的已解析参数。
type removeOptions struct {
	Skills []string
	Modes  []string
}

// parseRemove 解析可重复的 --skill 与 -m；位置参数一律不接受。
func parseRemove(args []string) (removeOptions, bool) {
	var opts removeOptions
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			return removeOptions{}, false
		}
		name, value, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if name != "skill" && name != "m" {
			return removeOptions{}, false
		}
		if !inline {
			if i+1 == len(args) {
				return removeOptions{}, false
			}
			i++
			value = args[i]
		}
		if name == "skill" {
			opts.Skills = append(opts.Skills, value)
		} else {
			opts.Modes = append(opts.Modes, value)
		}
	}
	return opts, true
}

// candidate 是一项卸载候选：技能名、说明与出现模式数。
type candidate struct {
	Name        string
	Description string
	Modes       int
}

// runRemove 从所选模式卸载指定技能，rename 阶段全成或全不成。
func runRemove(args []string) int {
	opts, ok := parseRemove(args)
	if !ok {
		return usage()
	}
	for _, name := range opts.Skills {
		if !skillsrc.ValidName(name) {
			return fail(fmt.Errorf("技能名 %q 非法", name))
		}
	}
	skills, modes := unique(opts.Skills), unique(opts.Modes)

	home, err := amodeHome()
	if err != nil {
		return fail(err)
	}
	libDir := filepath.Join(home, "modes")
	if len(modes) == 0 {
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
			Title:     "skill 卸载",
			ListTitle: "请选择需要卸载 skill 的模式",
			Unit:      "模式",
		})
		if done {
			return code
		}
		for _, index := range indexes {
			modes = append(modes, names[index])
		}
	}
	if err := checkModes(libDir, modes); err != nil {
		return fail(err)
	}

	if len(skills) == 0 {
		candidates, err := installedSkills(libDir, modes)
		if err != nil {
			return fail(err)
		}
		if len(candidates) == 0 {
			return fail(errors.New("所选模式内没有已装技能"))
		}
		if !stdinIsTTY() {
			return fail(errors.New("缺少 --skill（技能名，可重复）；当前不是终端，无法交互选择"))
		}
		indexes, code, done := selectIndexes(candidateItems(candidates), "未选择任何 skill", selector.Options{
			Title:     "skill 删除",
			ListTitle: "请选择需要删除的 skill",
			Unit:      "skill",
		})
		if done {
			return code
		}
		for _, index := range indexes {
			skills = append(skills, candidates[index].Name)
		}
	}
	targets := make([]modelib.Target, 0, len(skills)*len(modes))
	for _, skill := range skills {
		for _, mode := range modes {
			targets = append(targets, modelib.Target{Skill: skill, Mode: mode})
		}
	}
	results, err := modelib.Uninstall(libDir, targets)
	if err != nil {
		return fail(err)
	}
	for _, result := range results {
		if result.Skipped {
			fmt.Printf("跳过 %s 从 %s（未安装）\n", result.Skill, result.Mode)
			continue
		}
		fmt.Printf("已卸载 %s 从 %s\n", result.Skill, result.Mode)
	}
	return syncProjects(home, libDir, modes)
}

// installedSkills 汇总所选模式的已装技能：同名合并并累计出现模式数，保留首次出现的顺序。
func installedSkills(libDir string, modes []string) ([]candidate, error) {
	var candidates []candidate
	index := make(map[string]int)
	for _, mode := range modes {
		m, err := modelib.Load(libDir, mode)
		if err != nil {
			return nil, err
		}
		for _, dir := range m.Skills {
			name := filepath.Base(dir)
			if i, ok := index[name]; ok {
				candidates[i].Modes++
				continue
			}
			index[name] = len(candidates)
			candidates = append(candidates, candidate{
				Name:        name,
				Description: skillsrc.Description(dir),
				Modes:       1,
			})
		}
	}
	return candidates, nil
}

// candidateItems 把候选转成选择器条目；同名技能标签补出现模式数。
func candidateItems(candidates []candidate) []selector.Item {
	items := make([]selector.Item, len(candidates))
	for i, candidate := range candidates {
		label := candidate.Name
		if candidate.Modes > 1 {
			label += " (" + strconv.Itoa(candidate.Modes) + " 个模式)"
		}
		items[i] = selector.Item{Label: label, Description: candidate.Description}
	}
	return items
}
