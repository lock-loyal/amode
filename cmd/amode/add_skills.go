package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/term"

	"amode/internal/modelib"
	"amode/internal/selector"
	"amode/internal/skillsrc"
)

const cloneTimeout = 5 * time.Minute

// 测试替换这两处即可驱动交互分支，无需 PTY。
var (
	stdinIsTTY  = func() bool { return term.IsTerminal(os.Stdin.Fd()) }
	selectItems = func(items []selector.Item, opts selector.Options) ([]int, error) {
		return selector.Select(os.Stdin, os.Stdout, items, opts)
	}
)

// addSkillsOptions 是 add skills 的已解析参数。
type addSkillsOptions struct {
	Repo   string
	Skills []string
	Modes  []string
	Force  bool
}

// parseAddSkills 解析唯一位置参数与可重复 flag；位置参数可出现在任意位置。
func parseAddSkills(args []string) (addSkillsOptions, bool) {
	var opts addSkillsOptions
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			if opts.Repo != "" {
				return addSkillsOptions{}, false
			}
			opts.Repo = arg
			continue
		}
		name, value, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if !inline && name != "force" {
			if i+1 == len(args) {
				return addSkillsOptions{}, false
			}
			i++
			value = args[i]
		}
		switch name {
		case "skill":
			opts.Skills = append(opts.Skills, value)
		case "m":
			opts.Modes = append(opts.Modes, value)
		case "force":
			if inline {
				return addSkillsOptions{}, false
			}
			opts.Force = true
		default:
			return addSkillsOptions{}, false
		}
	}
	if opts.Repo == "" {
		return addSkillsOptions{}, false
	}
	return opts, true
}

func runAddSkills(args []string) int {
	opts, ok := parseAddSkills(args)
	if !ok {
		return usage()
	}
	url, err := skillsrc.CloneURL(opts.Repo)
	if err != nil {
		return fail(err)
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
	var modeOptions []string
	if len(modes) > 0 {
		if err := checkModes(libDir, modes); err != nil {
			return fail(err)
		}
	} else {
		if modeOptions, err = modelib.List(libDir); err != nil {
			return fail(err)
		}
		if len(modeOptions) == 0 {
			return fail(errors.New("模式库为空，先执行 amode init <模式名>"))
		}
		if !stdinIsTTY() {
			return fail(errors.New("缺少 -m（目标模式名，可重复）；当前不是终端，无法交互选择"))
		}
	}

	tmp, err := os.MkdirTemp("", "amode-add-")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(tmp) // 覆盖全部返回路径，含两段选择器取消
	ctx, cancel := context.WithTimeout(context.Background(), cloneTimeout)
	defer cancel()
	cloned := filepath.Join(tmp, "repo")
	pull := func() error { return skillsrc.Clone(ctx, url, cloned) }
	if term.IsTerminal(os.Stderr.Fd()) {
		err = spin(os.Stderr, "正在拉取 "+opts.Repo+"…", pull)
	} else {
		err = pull()
	}
	if err != nil {
		return fail(err)
	}
	found, err := skillsrc.Discover(cloned)
	if err != nil {
		return fail(err)
	}
	if len(found) == 0 {
		return fail(fmt.Errorf("仓库 %s 内没有技能", opts.Repo))
	}

	picked := found
	if len(skills) > 0 {
		if picked, err = skillsrc.Match(found, skills); err != nil {
			return fail(err)
		}
	} else if len(found) > 1 {
		if !stdinIsTTY() {
			return fail(errors.New("缺少 --skill（技能名，可重复）；当前不是终端，无法交互选择"))
		}
		indexes, code, done := selectIndexes(skillItems(found), "未选择任何 skill", selector.Options{
			Title:     opts.Repo,
			ListTitle: "请选择需要的 skill",
			Unit:      "skill",
		})
		if done {
			return code
		}
		picked = pick(found, indexes)
	}
	for _, skill := range picked {
		if err := skillsrc.Validate(skill); err != nil {
			return fail(err)
		}
	}

	if len(modes) == 0 {
		indexes, code, done := selectIndexes(modeItems(modeOptions), "未选择任何模式", selector.Options{
			Title:     "skill 安装到模式库",
			ListTitle: "请选择需要安装到的模式",
			Unit:      "模式",
		})
		if done {
			return code
		}
		for _, index := range indexes {
			modes = append(modes, modeOptions[index])
		}
		if err := checkModes(libDir, modes); err != nil {
			return fail(err)
		}
	}

	items := make([]modelib.Item, 0, len(picked)*len(modes))
	for _, skill := range picked {
		for _, mode := range modes {
			items = append(items, modelib.Item{Skill: skill.Name, From: skill.Dir, Mode: mode})
		}
	}
	results, err := modelib.Install(libDir, items, opts.Force)
	if err != nil {
		return fail(err)
	}
	for _, result := range results {
		if result.Skipped {
			fmt.Printf("跳过 %s 到 %s（已存在，--force 覆盖）\n", result.Skill, result.Mode)
			continue
		}
		fmt.Printf("已安装 %s 到 %s\n", result.Skill, result.Mode)
	}
	return syncProjects(home, libDir, modes)
}

// spin 在 f 执行期间向 w 输出转圈动画；调用方保证 w 是终端。
func spin(w io.Writer, label string, f func() error) error {
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	fmt.Fprintf(w, "\r%s %s", frames[0], label)
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		for i := 1; ; i++ {
			select {
			case <-done:
				return
			case <-ticker.C:
				fmt.Fprintf(w, "\r%s %s", frames[i%len(frames)], label)
			}
		}
	}()
	defer func() {
		close(done)
		wg.Wait()
		fmt.Fprint(w, "\r\033[K")
	}()
	return f()
}

// selectIndexes 跑一次选择；取消、未勾选与其他错误各自给出退出码并判定结束。
func selectIndexes(items []selector.Item, empty string, opts selector.Options) ([]int, int, bool) {
	indexes, err := selectItems(items, opts)
	switch {
	case errors.Is(err, selector.ErrCancelled):
		fmt.Println("已取消")
		return nil, 0, true
	case err != nil:
		return nil, fail(err), true
	case len(indexes) == 0:
		fmt.Println(empty)
		return nil, 0, true
	}
	return indexes, 0, false
}

// skillItems 把候选转成选择器条目；重名候选的标签补仓库内完整路径。
func skillItems(found []skillsrc.Skill) []selector.Item {
	count := make(map[string]int, len(found))
	for _, skill := range found {
		count[skill.Name]++
	}
	items := make([]selector.Item, len(found))
	for i, skill := range found {
		label := skill.Name
		if count[skill.Name] > 1 {
			label += " (" + skill.Path + ")"
		}
		items[i] = selector.Item{Label: label, Description: skill.Description, Group: skill.Group}
	}
	return items
}

// modeItems 把模式名转成选择器条目，无说明。
func modeItems(names []string) []selector.Item {
	items := make([]selector.Item, len(names))
	for i, name := range names {
		items[i] = selector.Item{Label: name}
	}
	return items
}

// pick 按序号取出候选。
func pick(found []skillsrc.Skill, indexes []int) []skillsrc.Skill {
	picked := make([]skillsrc.Skill, len(indexes))
	for i, index := range indexes {
		picked[i] = found[index]
	}
	return picked
}

// checkModes 校验：模式库非空、每个目标模式存在且内容合法、无残留备份。
func checkModes(libDir string, modes []string) error {
	names, err := modelib.List(libDir)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("模式库为空，先执行 amode init <模式名>")
	}
	var stale []string
	for _, mode := range modes {
		m, err := modelib.Load(libDir, mode)
		if errors.Is(err, modelib.ErrNotFound) {
			return fmt.Errorf("模式 %s 不存在（amode list 查看可用模式）", mode)
		}
		if err != nil {
			return err
		}
		backup := filepath.Join(m.Dir, modelib.BackupName)
		if _, err := os.Stat(backup); err == nil {
			stale = append(stale, backup)
		}
	}
	if len(stale) > 0 {
		return fmt.Errorf("发现未完成的安装备份 %s（确认后手动删除）", strings.Join(stale, "、"))
	}
	return nil
}

// unique 去重并保留首次出现的顺序。
func unique(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := values[:0]
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}
