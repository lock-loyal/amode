package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"amode/internal/bindings"
	"amode/internal/modelib"
	"amode/internal/projwrite"
)

// runApply 把模式内容写入当前项目并绑定该模式。
func runApply(args []string) int {
	mode, force, ok := parseOption(args)
	if !ok || mode == "" {
		return usage()
	}
	key, err := bindingKey()
	if err != nil {
		return fail(err)
	}
	home, err := amodeHome()
	if err != nil {
		return fail(err)
	}
	m, err := modelib.Load(filepath.Join(home, "modes"), mode)
	if errors.Is(err, modelib.ErrNotFound) {
		return fail(fmt.Errorf("模式 %s 不存在（amode list 查看可用模式）", mode))
	}
	if err != nil {
		return fail(err)
	}

	actions, err := projwrite.Sync(home, key, m, projwrite.Options{Force: force})
	if err != nil {
		return fail(err)
	}
	kept := printActions(actions)

	previous := ""
	err = bindings.NewStore(filepath.Join(home, "bindings.json")).Update(func(b map[string]string) error {
		previous = b[key]
		b[key] = m.Name
		return nil
	})
	if err != nil {
		return fail(err)
	}
	if previous == "" || previous == m.Name {
		fmt.Printf("已绑定 %s\n", m.Name)
	} else {
		fmt.Printf("已从 %s 切换到 %s\n", previous, m.Name)
	}
	if kept {
		fmt.Fprintln(os.Stderr, "部分内容未更新，可用 --force 重新 apply")
		return 1
	}
	return 0
}

// printActions 逐项输出同步结果，报告保留项并返回是否存在保留项。
func printActions(actions []projwrite.Action) bool {
	kept := false
	for _, action := range actions {
		switch action.Kind {
		case projwrite.Written:
			fmt.Printf("已写入技能 %s\n", action.Path)
		case projwrite.Forced:
			fmt.Printf("已覆盖技能 %s（原内容备份到 %s）\n", action.Path, action.Detail)
		case projwrite.Removed:
			fmt.Printf("已删除技能 %s\n", action.Path)
		case projwrite.Restored:
			fmt.Printf("已还原技能 %s\n", action.Path)
		case projwrite.McpWritten:
			fmt.Printf("已写入 MCP %s\n", action.Path)
		case projwrite.McpForced:
			fmt.Printf("已覆盖 MCP %s（原内容备份到 %s）\n", action.Path, action.Detail)
		case projwrite.McpRemoved:
			fmt.Printf("已删除 MCP %s\n", action.Path)
		case projwrite.McpRestored:
			fmt.Printf("已还原 MCP %s\n", action.Path)
		case projwrite.PromptAdded:
			fmt.Printf("已写入提示词块 %s\n", action.Path)
		case projwrite.PromptReplaced:
			fmt.Printf("已替换提示词块 %s\n", action.Path)
		case projwrite.PromptRemoved:
			fmt.Printf("已移除提示词块 %s\n", action.Path)
		case projwrite.Kept, projwrite.PromptKept:
			kept = true
			fmt.Fprintf(os.Stderr, "保留 %s：%s\n", action.Path, action.Detail)
		case projwrite.Warning:
			fmt.Fprintln(os.Stderr, action.Detail)
		}
	}
	return kept
}
