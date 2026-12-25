package modelib

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// RemovingName 是卸载时暂存技能目录的目录名，位于模式目录下。
const RemovingName = ".amode-removing"

// Target 是一项（技能, 模式）卸载。
type Target struct {
	Skill string
	Mode  string
}

// RemoveResult 是一项卸载的结果；Skipped 表示目标技能目录不存在。
type RemoveResult struct {
	Skill   string
	Mode    string
	Skipped bool
}

// uninstallState 记录本次卸载的撤销信息。
type uninstallState struct {
	staged  []undoAction // target 为原位，saved 为暂存路径
	created []string     // 本次创建的暂存目录
	seen    map[string]bool
}

// Uninstall 按 targets 顺序卸载：先把目标 rename 到 <模式目录>/.amode-removing/<技能名>，
// 全部就位后删除。rename 阶段全成或全不成；删除阶段不可回滚，失败时列出未能删除的暂存路径。
// 模式内的 skills/ 目录保留；任一目标模式存在 RemovingName 残留时报错，跳过的目标同样命中。
func Uninstall(libDir string, targets []Target) ([]RemoveResult, error) {
	results := make([]RemoveResult, 0, len(targets))
	state := uninstallState{seen: make(map[string]bool)}

	checked := make(map[string]bool, len(targets))
	for _, target := range targets {
		if checked[target.Mode] {
			continue
		}
		checked[target.Mode] = true
		staging := filepath.Join(libDir, target.Mode, RemovingName)
		if _, err := os.Lstat(staging); err == nil {
			return nil, fmt.Errorf("发现未完成的卸载残留 %s（确认后手动删除）", staging)
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}

	for _, target := range targets {
		dir := filepath.Join(libDir, target.Mode)
		skill := filepath.Join(dir, skillsName, target.Skill)
		info, err := os.Stat(skill)
		if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
			results = append(results, RemoveResult{Skill: target.Skill, Mode: target.Mode, Skipped: true})
			continue
		} else if err != nil {
			return nil, state.abort(target, err)
		}
		staging, err := state.stage(dir)
		if err != nil {
			return nil, state.abort(target, err)
		}
		action := undoAction{target: skill, saved: filepath.Join(staging, target.Skill)}
		state.staged = append(state.staged, action)
		if err := os.Rename(skill, action.saved); err != nil {
			state.staged = state.staged[:len(state.staged)-1]
			return nil, state.abort(target, err)
		}
		results = append(results, RemoveResult{Skill: target.Skill, Mode: target.Mode})
	}

	// 删除阶段不可回滚，失败项继续尝试其余条目后再汇总。
	var failed []string
	for _, action := range state.staged {
		if err := os.RemoveAll(action.saved); err != nil {
			failed = append(failed, action.saved)
		}
	}
	for _, dir := range state.created {
		os.Remove(dir) // 只删空目录
	}
	if len(failed) > 0 {
		return nil, fmt.Errorf("已从 skills/ 移出但未能删除：%s，确认后手动删除（已删除内容无法还原）", strings.Join(failed, "、"))
	}
	return results, nil
}

// stage 返回模式的暂存目录，首次调用时创建。
func (s *uninstallState) stage(dir string) (string, error) {
	staging := filepath.Join(dir, RemovingName)
	if !s.seen[staging] {
		if err := os.Mkdir(staging, 0o700); err != nil {
			return "", err
		}
		s.seen[staging] = true
		s.created = append(s.created, staging)
	}
	return staging, nil
}

// abort 回滚已完成的项并组装错误信息。
func (s uninstallState) abort(target Target, err error) error {
	if len(s.staged) == 0 && len(s.created) == 0 {
		return fmt.Errorf("卸载 %s 从 %s 失败：%w", target.Skill, target.Mode, err)
	}
	if rerr := s.rollback(); rerr != nil {
		return fmt.Errorf("卸载 %s 从 %s 失败，回滚失败：%v：%w", target.Skill, target.Mode, rerr, err)
	}
	return fmt.Errorf("卸载 %s 从 %s 失败，已回滚全部变更：%w", target.Skill, target.Mode, err)
}

// rollback 逆序把暂存的技能目录放回原位，再删除本次创建的暂存目录。
func (s uninstallState) rollback() error {
	var errs []error
	for i := len(s.staged) - 1; i >= 0; i-- {
		action := s.staged[i]
		if err := os.Rename(action.saved, action.target); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	for _, dir := range s.created {
		if err := os.Remove(dir); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
