package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"amode/internal/bindings"
	"amode/internal/modelib"
	"amode/internal/projwrite"
	"amode/internal/selector"
)

// 测试替换这一处即可驱动确认分支，无需 PTY。
var confirmDelete = func(prompt string) (bool, error) {
	return selector.Confirm(os.Stdin, os.Stdout, prompt)
}

// delOptions 是 del 的已解析参数。
type delOptions struct {
	Name string
	Yes  bool
}

// parseDel 解析恰好一个位置参数与 --yes 开关；位置参数可出现在任意位置。
func parseDel(args []string) (delOptions, bool) {
	var opts delOptions
	for _, arg := range args {
		switch {
		case arg == "--yes" || arg == "-yes":
			opts.Yes = true
		case strings.HasPrefix(arg, "-"), opts.Name != "":
			return delOptions{}, false
		default:
			opts.Name = arg
		}
	}
	if opts.Name == "" {
		return delOptions{}, false
	}
	return opts, true
}

// runDel 删除整个模式，清理选中的绑定项目并删除全部绑定记录。
func runDel(args []string) int {
	opts, ok := parseDel(args)
	if !ok {
		return usage()
	}
	name := opts.Name
	home, err := amodeHome()
	if err != nil {
		return fail(err)
	}
	dir, err := modelib.ModeDir(filepath.Join(home, "modes"), name)
	if errors.Is(err, modelib.ErrNotFound) {
		return fail(fmt.Errorf("模式 %s 不存在（amode list 查看可用模式）", name))
	}
	if err != nil {
		return fail(err)
	}
	if stale := staleDirs(dir); len(stale) > 0 {
		return fail(fmt.Errorf("模式 %s 内有未完成的操作目录：%s（确认后手动删除）", name, strings.Join(stale, "、")))
	}
	if !opts.Yes {
		if !stdinIsTTY() {
			return fail(errors.New("缺少 --yes（跳过确认）；当前不是终端，无法交互确认"))
		}
		confirmed, err := confirmDelete(fmt.Sprintf("删除模式 %s 及其 %d 个技能？[y/N]", name, skillCount(dir)))
		if err != nil {
			return fail(err)
		}
		if !confirmed {
			fmt.Println("已取消")
			return 0
		}
	}
	bound, err := bindings.NewStore(filepath.Join(home, "bindings.json")).Load()
	if err != nil {
		return fail(err)
	}
	projects := boundProjects(bound, []string{name})
	tty := stdinIsTTY()
	selected, err := pickProjects(projects, tty)
	if errors.Is(err, selector.ErrCancelled) {
		fmt.Println("已取消")
		return 0
	}
	if err != nil {
		return fail(err)
	}
	failed := false
	for _, p := range selected {
		if !cleanProject(home, p.Path) {
			failed = true
		}
	}

	var cleared []string
	if err := modelib.Delete(dir, func() error {
		keys, err := pruneBindings(filepath.Join(home, "bindings.json"), name)
		cleared = keys
		return err
	}); err != nil {
		return fail(err)
	}
	for _, key := range cleared {
		fmt.Printf("已解绑 %s\n", key)
	}
	fmt.Printf("已删除模式 %s\n", name)
	if len(projects) > 0 && !tty {
		fmt.Println("绑定项目未清理，可在各项目执行 amode clean：")
		for _, p := range projects {
			fmt.Printf("  %s\n", p.Path)
		}
	}
	if failed {
		fmt.Fprintln(os.Stderr, "部分项目未清理完成")
		return 1
	}
	return 0
}

// project 是绑定项目目录与所属模式。
type project struct{ Path, Mode string }

// boundProjects 返回绑定到任一目标模式的项目，按目录升序。
func boundProjects(bound map[string]string, modes []string) []project {
	wanted := make(map[string]bool, len(modes))
	for _, mode := range modes {
		wanted[mode] = true
	}
	var projects []project
	for path, mode := range bound {
		if wanted[mode] {
			projects = append(projects, project{Path: path, Mode: mode})
		}
	}
	sort.Slice(projects, func(i, j int) bool { return projects[i].Path < projects[j].Path })
	return projects
}

// projectItems 把绑定项目转成选择器条目；defaultSelected 为真时默认勾选可勾选项。
func projectItems(projects []project, defaultSelected bool) []selector.Item {
	items := make([]selector.Item, len(projects))
	for i, p := range projects {
		items[i] = selector.Item{Label: p.Path, Description: p.Mode, Selected: defaultSelected}
		if !modelib.IsDir(p.Path) {
			items[i].Label = p.Path + "（目录不存在）"
			items[i].Selected = false
			items[i].Disabled = true
		}
	}
	return items
}

// pickProjects 在交互终端里多选绑定项目，默认全不选；取消返回 selector.ErrCancelled。
func pickProjects(projects []project, tty bool) ([]project, error) {
	if len(projects) == 0 || !tty {
		return nil, nil
	}
	indexes, err := selectItems(projectItems(projects, false), selector.Options{
		Title:     "模式删除",
		ListTitle: "请选择需要清理的项目",
		Unit:      "项目",
	})
	if err != nil {
		return nil, err
	}
	selected := make([]project, len(indexes))
	for i, index := range indexes {
		selected[i] = projects[index]
	}
	return selected, nil
}

// cleanProject 清理一个绑定项目；返回是否全部清理完成。
func cleanProject(home, path string) bool {
	fmt.Printf("清理项目 %s\n", path)
	actions, _, err := projwrite.Clean(home, resolve(path), projwrite.Options{})
	if err != nil {
		fmt.Fprintf(os.Stderr, "清理项目 %s 失败：%v\n", path, err)
		return false
	}
	if printActions(actions) {
		fmt.Fprintln(os.Stderr, "部分内容未清理")
		return false
	}
	return true
}

// staleDirs 返回模式目录内未完成操作的残留路径。
func staleDirs(dir string) []string {
	var stale []string
	for _, name := range []string{modelib.BackupName, modelib.RemovingName} {
		path := filepath.Join(dir, name)
		if _, err := os.Lstat(path); err == nil {
			stale = append(stale, path)
		}
	}
	return stale
}

// skillCount 返回模式内的技能数；目录形态损坏时按 0。
func skillCount(dir string) int {
	skills, err := modelib.Skills(dir)
	if err != nil {
		return 0
	}
	return len(skills)
}

// pruneBindings 删除指向 mode 的绑定，返回被清理的键（升序）；无命中时不创建绑定文件。
func pruneBindings(path, mode string) ([]string, error) {
	store := bindings.NewStore(path)
	current, err := store.Load()
	if err != nil {
		return nil, err
	}
	matched := false
	for _, value := range current {
		if value == mode {
			matched = true
			break
		}
	}
	if !matched {
		return nil, nil
	}
	var cleared []string
	if err := store.Update(func(b map[string]string) error {
		for key, value := range b {
			if value == mode {
				delete(b, key)
				cleared = append(cleared, key)
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Strings(cleared)
	return cleared, nil
}
