package modelib

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// BackupName 是覆盖安装前存放旧技能目录的备份目录名，位于模式目录下。
const BackupName = ".amode-backup"

// Item 是一项（技能, 模式）安装。
type Item struct {
	Skill string // 落地目录名
	From  string // 源目录
	Mode  string // 目标模式名
}

// Result 是一项安装的结果；Skipped 表示目标已存在且未加 Force。
type Result struct {
	Skill   string
	Mode    string
	Skipped bool
}

// excluded 是复制技能目录时跳过的条目名。
var excluded = map[string]bool{"metadata.json": true, ".git": true, "__pycache__": true, "__pypackages__": true}

// undoAction 是一项已写入的变更及其保存路径。
type undoAction struct {
	target string // 原位
	saved  string // 保存路径；空表示本次新建
}

// installState 记录本次安装的撤销信息。
type installState struct {
	done    []undoAction
	backups []string // 本次创建的备份目录
	created []string // 本次新建的 skills 目录
}

// Install 按 items 顺序安装，全成或全不成；返回的结果只含已成功处理的项。
// 调用方保证目标模式已通过 Load 校验，且模式目录下没有残留的 BackupName。
func Install(libDir string, items []Item, force bool) ([]Result, error) {
	results := make([]Result, 0, len(items))
	var state installState

	for _, item := range items {
		dir := filepath.Join(libDir, item.Mode)
		skillsDir := filepath.Join(dir, "skills")
		target := filepath.Join(skillsDir, item.Skill)

		_, err := os.Lstat(target)
		exists := err == nil
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, state.abort(item, err)
		}
		if exists && !force {
			results = append(results, Result{Skill: item.Skill, Mode: item.Mode, Skipped: true})
			continue
		}

		action := undoAction{target: target}
		if exists {
			backupDir := filepath.Join(dir, BackupName)
			if err := os.MkdirAll(backupDir, 0o700); err != nil {
				return nil, state.abort(item, err)
			}
			action.saved = filepath.Join(backupDir, item.Skill)
			state.backups = append(state.backups, backupDir)
			if err := os.Rename(target, action.saved); err != nil {
				return nil, state.abort(item, err)
			}
		}
		// 先登记再写入：旧目录已移走，本项后续任何失败都要按备份还原。
		state.done = append(state.done, action)
		if _, err := os.Stat(skillsDir); errors.Is(err, fs.ErrNotExist) {
			state.created = append(state.created, skillsDir)
		}
		if err := os.MkdirAll(skillsDir, 0o700); err != nil {
			return nil, state.abort(item, err)
		}
		tmp, err := os.MkdirTemp(skillsDir, ".amode-tmp-")
		if err != nil {
			return nil, state.abort(item, err)
		}
		if err := CopyTree(item.From, tmp); err != nil {
			os.RemoveAll(tmp)
			return nil, state.abort(item, err)
		}
		if err := os.Rename(tmp, target); err != nil {
			os.RemoveAll(tmp)
			return nil, state.abort(item, err)
		}
		results = append(results, Result{Skill: item.Skill, Mode: item.Mode})
	}
	for _, backupDir := range state.backups {
		os.RemoveAll(backupDir)
	}
	return results, nil
}

// abort 回滚已完成的项并组装错误信息。
func (s installState) abort(item Item, err error) error {
	if rerr := s.rollback(); rerr != nil {
		return fmt.Errorf("安装 %s 到 %s 失败，回滚失败：%v：%w", item.Skill, item.Mode, rerr, err)
	}
	return fmt.Errorf("安装 %s 到 %s 失败，已回滚全部变更：%w", item.Skill, item.Mode, err)
}

// rollback 按逆序撤销已完成的项；全部还原成功后才删除备份目录。
func (s installState) rollback() error {
	var errs []error
	for i := len(s.done) - 1; i >= 0; i-- {
		action := s.done[i]
		if err := os.RemoveAll(action.target); err != nil {
			errs = append(errs, err)
			continue
		}
		if action.saved != "" {
			if err := os.Rename(action.saved, action.target); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	for _, backupDir := range s.backups {
		if err := os.RemoveAll(backupDir); err != nil {
			errs = append(errs, err)
		}
	}
	for _, dir := range s.created {
		os.Remove(dir) // 只删空目录，失败不影响还原结果
	}
	return errors.Join(errs...)
}
