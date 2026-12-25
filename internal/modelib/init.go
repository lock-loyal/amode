package modelib

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"amode/internal/atomicfile"
	"amode/internal/skillsrc"
)

// InitSkill 是生成模式时导入的一项技能。
type InitSkill struct {
	Name string // 落地目录名
	Dir  string // 源技能目录
}

// InitContent 是生成模式所需内容。
type InitContent struct {
	Prompt string                     // MODE.md 内容；空写空文件
	Skills []InitSkill                // 无技能时仍创建 skills/
	MCP    map[string]json.RawMessage // nil 或空不写 mcp.json
}

const initTempPrefix = ".amode-init-"

type savedPerm struct {
	path string
	mode os.FileMode
}

// prepareRemove 先补齐 root 下目录的所有者 rwx 权限，返回待恢复权限；失败时自行恢复。
func prepareRemove(root string) ([]savedPerm, error) {
	var saved []savedPerm
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		perm := info.Mode().Perm()
		if perm&0o700 == 0o700 {
			return nil
		}
		saved = append(saved, savedPerm{path: path, mode: perm})
		return os.Chmod(path, perm|0o700)
	})
	if err != nil {
		restorePerms(saved)
		return nil, err
	}
	return saved, nil
}

// restorePerms 逆序恢复 prepareRemove 记录的权限；单个恢复失败由调用方结果判断。
func restorePerms(saved []savedPerm) {
	for i := len(saved) - 1; i >= 0; i-- {
		_ = os.Chmod(saved[i].path, saved[i].mode)
	}
}

// removeTree 先补齐目录写权限再删除，仅用于临时目录清理。
func removeTree(root string) error {
	if _, err := prepareRemove(root); err != nil {
		return err
	}
	return os.RemoveAll(root)
}

// pathExists 报告 path 是否存在，并区分不存在与其他 Lstat 错误。
func pathExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// looksLikeInitTemp 报告 dir 顶层是否已有 writeInitMode 产物，用于区分其他模式的旧容器。
func looksLikeInitTemp(dir string) (bool, error) {
	for _, name := range []string{promptName, skillsName} {
		ok, err := pathExists(filepath.Join(dir, name))
		if err != nil || ok {
			return ok, err
		}
	}
	return false, nil
}

// CreateFrom 在模式库中生成完整模式；目标已存在默认报错，force 时临时目录生成后原子替换。
// warning 非 nil 表示模式已生成，但旧模式目录清理失败，调用方应按成功处理并提示人工删除。
func CreateFrom(libDir, name string, content InitContent, force bool) (warning error, err error) {
	if !ValidName(name) {
		return nil, fmt.Errorf("模式名 %q 非法（不得为空、.、.. 或含路径分隔符）", name)
	}
	if err := os.MkdirAll(libDir, 0o700); err != nil {
		return nil, err
	}
	target := filepath.Join(libDir, name)
	_, statErr := os.Lstat(target)
	exists := statErr == nil
	if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
		return nil, statErr
	}
	if exists && !force {
		return nil, fmt.Errorf("模式 %s 已存在", name)
	}
	if err := checkStaleModeOps(libDir, name, target, exists); err != nil {
		return nil, err
	}
	tmpDir, err := os.MkdirTemp(libDir, initTempPrefix+name+"-")
	if err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			if rerr := removeTree(tmpDir); rerr != nil {
				err = errors.Join(err, fmt.Errorf("清理临时目录 %s 失败：%v", tmpDir, rerr))
			}
		}
	}()
	if err := writeInitMode(tmpDir, content); err != nil {
		return nil, err
	}
	if !exists {
		if err := os.Rename(tmpDir, target); err != nil {
			return nil, err
		}
		committed = true
		return nil, nil
	}
	oldDir, err := os.MkdirTemp(libDir, initTempPrefix+"old-"+name+"-")
	if err != nil {
		return nil, err
	}
	oldPath := filepath.Join(oldDir, name)
	if err := os.Rename(target, oldPath); err != nil {
		_ = os.RemoveAll(oldDir)
		return nil, err
	}
	saved, prepErr := prepareRemove(oldPath)
	if prepErr != nil {
		if rerr := os.Rename(oldPath, target); rerr != nil {
			return nil, fmt.Errorf("替换模式 %s 失败，恢复旧模式失败：%v（旧模式在 %s）：%w", name, rerr, oldPath, prepErr)
		}
		_ = os.RemoveAll(oldDir)
		return nil, prepErr
	}
	if err := os.Rename(tmpDir, target); err != nil {
		restorePerms(saved)
		if rerr := os.Rename(oldPath, target); rerr != nil {
			return nil, fmt.Errorf("替换模式 %s 失败，恢复旧模式失败：%v（旧模式在 %s）：%w", name, rerr, oldPath, err)
		}
		_ = os.RemoveAll(oldDir)
		return nil, err
	}
	committed = true
	if rerr := os.RemoveAll(oldDir); rerr != nil {
		return fmt.Errorf("模式已生成，但删除旧模式目录 %s 失败：%v（旧模式在 %s，确认后手动删除）", oldDir, rerr, oldPath), nil
	}
	return nil, nil
}

// checkStaleModeOps 拒绝在存在未完成模式操作目录时生成或替换模式。
func checkStaleModeOps(libDir, name, target string, exists bool) error {
	var stale []string
	addIfExists := func(path string) error {
		ok, err := pathExists(path)
		if err != nil {
			return err
		}
		if ok {
			stale = append(stale, path)
		}
		return nil
	}
	if exists {
		for _, marker := range []string{BackupName, RemovingName} {
			if err := addIfExists(filepath.Join(target, marker)); err != nil {
				return err
			}
		}
	}
	if err := addIfExists(filepath.Join(libDir, deleteTempPrefix+name)); err != nil {
		return err
	}
	entries, err := os.ReadDir(libDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	oldPrefix := initTempPrefix + "old-" + name + "-"
	tmpPrefix := initTempPrefix + name + "-"
	for _, entry := range entries {
		entryName := entry.Name()
		dir := filepath.Join(libDir, entryName)
		if strings.HasPrefix(entryName, oldPrefix) {
			hasOld, err := pathExists(filepath.Join(dir, name))
			if err != nil {
				return err
			}
			if hasOld {
				stale = append(stale, dir)
				continue
			}
		}
		if strings.HasPrefix(entryName, tmpPrefix) {
			looksCurrent, err := looksLikeInitTemp(dir)
			if err != nil {
				return err
			}
			if looksCurrent {
				stale = append(stale, dir)
			}
		}
	}
	if len(stale) > 0 {
		return fmt.Errorf("发现未完成的模式操作目录：%s（确认后手动删除）", strings.Join(stale, "、"))
	}
	return nil
}

// writeInitMode 把提示词、技能与可选 mcp.json 写入已存在的模式临时目录。
func writeInitMode(dir string, content InitContent) error {
	skillsDir := filepath.Join(dir, skillsName)
	if err := os.Mkdir(skillsDir, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, promptName), []byte(content.Prompt), 0o600); err != nil {
		return err
	}
	seen := make(map[string]bool, len(content.Skills))
	for _, skill := range content.Skills {
		if !skillsrc.ValidName(skill.Name) {
			return fmt.Errorf("技能落地名 %q 非法（不得含路径分隔符或控制字符，不得为 . 或 ..）", skill.Name)
		}
		if seen[skill.Name] {
			return fmt.Errorf("技能落地名 %q 重复", skill.Name)
		}
		seen[skill.Name] = true
		target := filepath.Join(skillsDir, skill.Name)
		if err := os.Mkdir(target, 0o700); err != nil {
			return err
		}
		if err := CopyTree(skill.Dir, target); err != nil {
			return fmt.Errorf("复制技能 %s 失败：%v", skill.Name, err)
		}
	}
	if len(content.MCP) > 0 {
		data, err := EncodeMCP(content.MCP)
		if err != nil {
			return fmt.Errorf("编码 mcp.json 失败：%v", err)
		}
		// CreateFrom 可被独立调用，这里按模式 mcp.json 契约复验上游导入结果。
		if _, err := ParseMCP(data); err != nil {
			return fmt.Errorf("mcp.json 无效：%v", err)
		}
		if err := atomicfile.Write(filepath.Join(dir, mcpName), data, 0o600); err != nil {
			return fmt.Errorf("写入 mcp.json 失败：%v", err)
		}
	}
	return nil
}
