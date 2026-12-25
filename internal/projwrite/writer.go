package projwrite

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"amode/internal/atomicfile"
	"amode/internal/modelib"
)

// dirWriter 在项目目录上执行带撤销的写入；暂存与快照放在状态目录。
type dirWriter struct {
	state   string // <home>/projects/<项目>
	staging string
	seq     int
	undo    []func() error
	dirs    []string // 本次创建的目录，父在前；回滚时逆序删除
	drop    []string // 成功后删除的路径，即已还原的备份
}

// next 返回本次写入的序号。
func (w *dirWriter) next() int { w.seq++; return w.seq }

// onUndo 登记一项撤销动作。
func (w *dirWriter) onUndo(f func() error) { w.undo = append(w.undo, f) }

// mkdirAll 创建目录，并登记本次新建的每一级。
func (w *dirWriter) mkdirAll(path string) error {
	var missing []string
	for p := path; ; {
		if _, err := os.Stat(p); err == nil {
			break
		}
		missing = append(missing, p)
		parent := filepath.Dir(p)
		if parent == p {
			break
		}
		p = parent
	}
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	for i := len(missing) - 1; i >= 0; i-- { // 父在前，回滚逆序删除
		w.dirs = append(w.dirs, missing[i])
	}
	return nil
}

// stagingDir 返回暂存目录，首次调用时创建。
func (w *dirWriter) stagingDir() (string, error) {
	if w.staging != "" {
		return w.staging, nil
	}
	if err := w.mkdirAll(w.state); err != nil {
		return "", err
	}
	staging, err := os.MkdirTemp(w.state, TmpPrefix)
	if err != nil {
		return "", err
	}
	w.staging = staging
	w.onUndo(func() error { return os.RemoveAll(staging) })
	return staging, nil
}

// replaceWith 用 src 的内容重建 dir；项目与状态目录可能不同文件系统，因此复制而非 rename。
func replaceWith(src, dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	return copyDir(src, dir)
}

// copyDir 复制 src 到 dst，dst 不存在时创建。
func copyDir(src, dst string) error {
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	return modelib.CopyTree(src, dst)
}

// snapshot 把 dir 复制到暂存并登记还原，返回快照路径。
func (w *dirWriter) snapshot(dir string) (string, error) {
	staging, err := w.stagingDir()
	if err != nil {
		return "", err
	}
	saved := filepath.Join(staging, fmt.Sprintf("old-%d", w.next()))
	if err := copyDir(dir, saved); err != nil {
		return "", err
	}
	w.onUndo(func() error { return replaceWith(saved, dir) })
	return saved, nil
}

// writeSkill 用 src 的内容重建 dir；backup 非空时把原内容存为初始备份。
func (w *dirWriter) writeSkill(src, dir, backup string) error {
	if backup != "" && modelib.IsDir(backup) {
		return fmt.Errorf("初始备份 %s 已存在，先手动删除", backup)
	}
	if err := w.mkdirAll(filepath.Dir(dir)); err != nil {
		return err
	}
	if !modelib.IsDir(dir) {
		w.onUndo(func() error { return os.RemoveAll(dir) })
		return replaceWith(src, dir)
	}
	saved, err := w.snapshot(dir)
	if err != nil {
		return err
	}
	if backup != "" {
		if err := w.mkdirAll(filepath.Dir(backup)); err != nil {
			return err
		}
		if err := copyDir(saved, backup); err != nil {
			return err
		}
		w.onUndo(func() error { return os.RemoveAll(backup) })
	}
	return replaceWith(src, dir)
}

// removeSkill 删除技能目录；原内容留在暂存供撤销。
func (w *dirWriter) removeSkill(dir string) error {
	if modelib.IsDir(dir) {
		if _, err := w.snapshot(dir); err != nil {
			return err
		}
	} else if info, err := os.Lstat(dir); err == nil && info.Mode().IsRegular() {
		data, err := os.ReadFile(dir)
		if err != nil {
			return err
		}
		w.onUndo(func() error { return atomicfile.Write(dir, data, info.Mode().Perm()) })
	}
	return os.RemoveAll(dir)
}

// restoreSkill 用备份重建技能目录；备份在成功后删除。
func (w *dirWriter) restoreSkill(dir, backup string) error {
	if err := w.writeSkill(backup, dir, ""); err != nil {
		return err
	}
	w.drop = append(w.drop, backup)
	return nil
}

// writeAgents 原子写 AGENTS.md，保持原权限；撤销恢复原内容。
func (w *dirWriter) writeAgents(path string, data []byte, agents agentsState) error {
	if err := atomicfile.Write(path, data, agents.perm); err != nil {
		return err
	}
	w.onUndo(func() error {
		if agents.exists {
			return atomicfile.Write(path, agents.data, agents.perm)
		}
		if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
	return nil
}

// writeProjectFile 原子写项目文件并登记撤销：原存在恢复原内容与权限，原不存在删除。
func (w *dirWriter) writeProjectFile(path string, data []byte) error {
	if err := w.mkdirAll(filepath.Dir(path)); err != nil {
		return err
	}
	perm := os.FileMode(0o644)
	var prev []byte
	exists := false
	info, err := os.Lstat(path)
	switch {
	case err == nil:
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s 不是普通文件", path)
		}
		exists = true
		perm = info.Mode().Perm()
		prev, err = os.ReadFile(path)
		if err != nil {
			return err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if err := atomicfile.Write(path, data, perm); err != nil {
		return err
	}
	if exists {
		w.onUndo(func() error { return atomicfile.Write(path, prev, perm) })
	} else {
		w.onUndo(func() error {
			if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return nil
		})
	}
	return nil
}

// writeBackupOnce 写备份文件；目标已存在时报错，撤销时删除。
func (w *dirWriter) writeBackupOnce(path string, data []byte) error {
	if _, err := os.Lstat(path); err == nil {
		return fmt.Errorf("初始备份 %s 已存在，先手动删除", path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := w.mkdirAll(filepath.Dir(path)); err != nil {
		return err
	}
	if err := atomicfile.Write(path, data, 0o600); err != nil {
		return err
	}
	w.onUndo(func() error {
		if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
	return nil
}

// commit 最后写清单，内容未变化时不写。
func (w *dirWriter) commit(next *Manifest) error {
	path := filepath.Join(w.state, ManifestName)
	prev, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := w.mkdirAll(w.state); err != nil {
		return err
	}
	w.onUndo(func() error {
		if prev == nil {
			if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return nil
		}
		return atomicfile.Write(path, prev, 0o600)
	})
	return save(w.state, next)
}

// dropManifest 删除清单；撤销时写回原内容。
func (w *dirWriter) dropManifest() error {
	path := filepath.Join(w.state, ManifestName)
	prev, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	w.onUndo(func() error { return atomicfile.Write(path, prev, 0o600) })
	return os.Remove(path)
}

// rollback 逆序撤销，再删除本次创建的空目录。
func (w *dirWriter) rollback() error {
	var errs []error
	for i := len(w.undo) - 1; i >= 0; i-- {
		if err := w.undo[i](); err != nil {
			errs = append(errs, err)
		}
	}
	for i := len(w.dirs) - 1; i >= 0; i-- {
		if err := os.Remove(w.dirs[i]); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// fail 回滚并组装错误信息。
func (w *dirWriter) fail(cause error) error {
	if err := w.rollback(); err != nil {
		return fmt.Errorf("写入失败，回滚未完成：%v；原因：%w", err, cause)
	}
	return fmt.Errorf("写入失败，已回滚全部变更：%w", cause)
}

// close 删除暂存与已还原的备份。
func (w *dirWriter) close() {
	for _, path := range w.drop {
		os.RemoveAll(path)
	}
	if w.staging != "" {
		os.RemoveAll(w.staging)
	}
}
