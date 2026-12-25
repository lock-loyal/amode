package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"amode/internal/bindings"
	"amode/internal/modelib"
	"amode/internal/projwrite"
)

const usageText = `用法：
  amode init <模式名> [--from <项目路径>] [--force]
  amode add skills <owner/repo|仓库URL> [--skill <技能名>...] [-m <模式名>...] [--force]
  amode add mcp <名称> (--url <URL> | -- <命令> [参数...]) [--header KEY=VALUE]... [--env KEY=VALUE]... [--cwd <目录>] [-m <模式名>...] [--force]
  amode add mcp --from <文件> [--server <名称>...] [-m <模式名>...] [--force]
  amode remove [--skill <技能名>...] [-m <模式名>...]
  amode del <模式名> [--yes]
  amode apply <模式名> [--force]
  amode clean [路径] [--force]
  amode status
  amode info <模式名>
  amode list
  amode version
`

// version 由发布构建经 -ldflags 注入，源码构建为 dev。
var version = "dev"

func main() { os.Exit(dispatch(os.Args[1:])) }

var handlers = map[string]func([]string) int{
	"init":       runInit,
	"add skills": runAddSkills,
	"add mcp":    runAddMcp,
	"remove":     runRemove,
	"del":        runDel,
	"apply":      runApply,
	"clean":      runClean,
	"status":     runStatus,
	"info":       runInfo,
	"list":       runList,
	"version":    runVersion,
}

func dispatch(args []string) int {
	cmd, rest, ok := parseCommand(args)
	if !ok {
		return usage()
	}
	return handlers[cmd](rest)
}

// parseCommand 拆出完整命令串与剩余参数：先试两段命令键，再回退单段键。
func parseCommand(args []string) (string, []string, bool) {
	if len(args) == 0 {
		return "", nil, false
	}
	if len(args) >= 2 {
		if key := args[0] + " " + args[1]; handlers[key] != nil {
			return key, args[2:], true
		}
	}
	if handlers[args[0]] != nil {
		return args[0], args[1:], true
	}
	return "", nil, false
}

func usage() int {
	fmt.Fprint(os.Stderr, usageText)
	return 1
}

// parseArgs 解析子命令自身的 flag；未知 flag 与 -h 都算用法错误。
func parseArgs(name string, args []string) ([]string, bool) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {}
	if err := fs.Parse(args); err != nil {
		return nil, false
	}
	return fs.Args(), true
}

func fail(err error) int {
	fmt.Fprintf(os.Stderr, "错误：%v\n", err)
	return 1
}

// amodeHome 返回 <home>/.amode；HOME 在调用时取值，测试可重定向。
func amodeHome() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".amode"), nil
}

// bindingKey 归一化当前目录，作为绑定键。
func bindingKey() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return bindings.Normalize(dir)
}

// parseOption 解析至多一个位置参数与 --force 开关，位置参数可出现在任意位置。
func parseOption(args []string) (pos string, force, ok bool) {
	for _, arg := range args {
		switch {
		case arg == "--force":
			force = true
		case strings.HasPrefix(arg, "-"), pos != "":
			return "", false, false
		default:
			pos = arg
		}
	}
	return pos, force, true
}

// runClean 按清单逆向清理项目写入并删除绑定。
func runClean(args []string) int {
	path, force, ok := parseOption(args)
	if !ok {
		return usage()
	}
	target := path
	if target == "" {
		dir, err := os.Getwd()
		if err != nil {
			return fail(err)
		}
		target = dir
	}
	keys, project, err := keysFor(target)
	if err != nil {
		return fail(err)
	}
	home, err := amodeHome()
	if err != nil {
		return fail(err)
	}
	actions, had, err := projwrite.Clean(home, project, projwrite.Options{Force: force})
	if err != nil {
		return fail(err)
	}
	kept := printActions(actions)

	var cleared []string
	err = bindings.NewStore(filepath.Join(home, "bindings.json")).Update(func(b map[string]string) error {
		for _, key := range keys {
			if mode, ok := b[key]; ok {
				delete(b, key)
				cleared = append(cleared, mode)
			}
		}
		return nil
	})
	if err != nil {
		return fail(err)
	}
	seen := make(map[string]bool, len(cleared))
	for _, mode := range cleared {
		if seen[mode] {
			continue
		}
		seen[mode] = true
		fmt.Printf("已解绑 %s\n", mode)
	}
	if !had {
		if len(cleared) > 0 {
			fmt.Println("当前目录无写入内容")
		} else {
			fmt.Println("当前目录未绑定模式")
		}
	}
	if kept {
		fmt.Fprintln(os.Stderr, "部分内容未清理")
		return 1
	}
	return 0
}

// keysFor 返回绑定键候选（Abs+Clean 的形态与解析符号链接后的形态）以及解析符号链接后的项目路径。
func keysFor(path string) ([]string, string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, "", err
	}
	abs = filepath.Clean(abs)
	resolved := resolve(abs)
	if resolved == abs {
		return []string{abs}, abs, nil
	}
	return []string{abs, resolved}, resolved, nil
}

// resolve 解析符号链接；路径不存在时解析最近的已存在祖先，再拼回剩余部分。
func resolve(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(resolve(parent), filepath.Base(path))
}

func runStatus(args []string) int {
	rest, ok := parseArgs("status", args)
	if !ok || len(rest) != 0 {
		return usage()
	}
	key, err := bindingKey()
	if err != nil {
		return fail(err)
	}
	dir, err := amodeHome()
	if err != nil {
		return fail(err)
	}
	bound, err := bindings.NewStore(filepath.Join(dir, "bindings.json")).Load()
	if err != nil {
		return fail(err)
	}
	mode, isBound := bound[key]
	old, manifestErr := projwrite.Load(dir, key)
	if manifestErr != nil && !projwrite.IsCorrupt(manifestErr) {
		return fail(manifestErr)
	}
	if !isBound && manifestErr != nil {
		fmt.Printf("⚠ %v\n", manifestErr)
		return 0
	}
	if !isBound && old == nil {
		fmt.Println("未绑定模式")
		return 0
	}
	if !isBound {
		mode = old.Mode // 无绑定时以清单记录的模式名为准
	}

	cleanHint := "可 amode clean 清理写入内容"
	if isBound {
		cleanHint = "可 amode clean 解绑"
	}
	m, err := modelib.Resolve(filepath.Join(dir, "modes"), mode)
	if errors.Is(err, modelib.ErrNotFound) {
		fmt.Printf("模式：%s\n⚠ 模式目录不存在，%s\n", mode, cleanHint)
		return 0
	}
	if errors.Is(err, modelib.ErrInvalidContent) {
		fmt.Printf("模式：%s\n⚠ %v，%s\n", mode, err, cleanHint)
		return 0
	}
	if err != nil {
		return fail(err)
	}
	printMode(m)
	if manifestErr != nil {
		fmt.Printf("⚠ %v\n", manifestErr)
		return 0
	}
	if old == nil {
		fmt.Println("状态：已绑定未写入，可 amode apply 写入")
		return 0
	}
	state, err := projwrite.Inspect(key, m, old)
	if err != nil {
		return fail(err)
	}
	printState(state)
	return 0
}

// printState 输出一致性汇总行与逐项技能级差异。
func printState(state projwrite.State) {
	switch {
	case state.Modified:
		fmt.Println("状态：写入内容已被修改")
	case state.Stale:
		fmt.Println("状态：与模式库不一致，可 amode apply 重新写入")
	default:
		fmt.Println("状态：一致")
	}
	for _, diff := range state.Items {
		fmt.Printf("%s：%s\n", diff.Name, diff.Kind)
	}
}

// runInfo 输出任意模式的四行，与 status 的读法一致。
func runInfo(args []string) int {
	rest, ok := parseArgs("info", args)
	if !ok || len(rest) != 1 {
		return usage()
	}
	dir, err := amodeHome()
	if err != nil {
		return fail(err)
	}
	m, err := modelib.Resolve(filepath.Join(dir, "modes"), rest[0])
	if errors.Is(err, modelib.ErrNotFound) {
		return fail(fmt.Errorf("模式 %s 不存在（amode list 查看可用模式）", rest[0]))
	}
	if err != nil {
		return fail(err)
	}
	printMode(m)
	return 0
}

// printMode 输出模式的四行：模式、提示词、技能、MCP。
func printMode(m modelib.Mode) {
	fmt.Printf("模式：%s\n", m.Name)
	fmt.Printf("提示词：%s\n", orNone(m.Prompt))
	fmt.Printf("技能：%s\n", orNone(skillNames(m.Skills)))
	fmt.Printf("MCP：%s\n", orNone(strings.Join(m.MCPServers, ", ")))
}

// orNone 把空值写成「无」。
func orNone(value string) string {
	if value == "" {
		return "无"
	}
	return value
}

// skillNames 取技能目录名，以「, 」连接。
func skillNames(paths []string) string {
	names := make([]string, len(paths))
	for i, path := range paths {
		names[i] = filepath.Base(path)
	}
	return strings.Join(names, ", ")
}

func runList(args []string) int {
	rest, ok := parseArgs("list", args)
	if !ok || len(rest) != 0 {
		return usage()
	}
	dir, err := amodeHome()
	if err != nil {
		return fail(err)
	}
	names, err := modelib.List(filepath.Join(dir, "modes"))
	if err != nil {
		return fail(err)
	}
	for _, name := range names {
		fmt.Println(name)
	}
	return 0
}

func runVersion(args []string) int {
	rest, ok := parseArgs("version", args)
	if !ok || len(rest) != 0 {
		return usage()
	}
	fmt.Println(version)
	return 0
}
