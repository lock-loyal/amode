package main

import (
	"fmt"
	"os"
	"path/filepath"

	"amode/internal/bindings"
	"amode/internal/modelib"
	"amode/internal/projwrite"
	"amode/internal/selector"
)

// syncProjects 在模式库主体操作完成后同步绑定目标模式的项目；返回附加步骤的退出码。
func syncProjects(home, libDir string, modes []string) int {
	bound, err := bindings.NewStore(filepath.Join(home, "bindings.json")).Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "模式库已更新，项目同步未完成")
		return fail(err)
	}
	projects := boundProjects(bound, modes)
	if len(projects) == 0 {
		return 0
	}
	if !stdinIsTTY() {
		fmt.Println("绑定项目未同步，需重新 amode apply 生效：")
		for _, p := range projects {
			fmt.Printf("  %s\n", p.Path)
		}
		return 0
	}
	indexes, code, done := selectIndexes(projectItems(projects, true), "未选择任何项目", selector.Options{
		Title:     "skill 同步到项目",
		ListTitle: "请选择需要同步的项目",
		Unit:      "项目",
	})
	if done {
		if code != 0 {
			fmt.Fprintln(os.Stderr, "模式库已更新，项目同步未完成")
		}
		return code
	}
	failed := false
	for _, index := range indexes {
		if !syncProject(home, libDir, projects[index]) {
			failed = true
		}
	}
	if failed {
		fmt.Fprintln(os.Stderr, "模式库已更新，部分项目未同步完成")
		return 1
	}
	return 0
}

// syncProject 按绑定模式重新写入一个项目；--force 不传导到项目同步。
func syncProject(home, libDir string, p project) bool {
	fmt.Printf("同步项目 %s\n", p.Path)
	m, err := modelib.Load(libDir, p.Mode)
	if err != nil {
		fmt.Fprintf(os.Stderr, "同步项目 %s 失败：%v\n", p.Path, err)
		return false
	}
	actions, err := projwrite.Sync(home, resolve(p.Path), m, projwrite.Options{})
	if err != nil {
		fmt.Fprintf(os.Stderr, "同步项目 %s 失败：%v\n", p.Path, err)
		return false
	}
	return !printActions(actions)
}
