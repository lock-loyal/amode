package modelib

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const maxTreeDepth = 32 // shortcut: 深度上限防环，技能树不会超 32 层

// CopyTree 递归复制技能目录内容到已存在的 dst，跳过 excluded，解引用符号链接，保留权限位。
func CopyTree(src, dst string) error {
	return walkTree(src, "", 0, func(kind int, from, rel string, perm os.FileMode) error {
		to := filepath.Join(dst, rel)
		switch kind {
		case enterDir:
			return os.Mkdir(to, 0o700)
		case leaveDir:
			return os.Chmod(to, perm)
		default:
			return copyFile(from, to, perm)
		}
	})
}

// DirHash 返回目录内容摘要，范围与 CopyTree 一致：跳过 excluded，解引用符号链接。
func DirHash(dir string) (string, error) {
	h := sha256.New()
	err := walkTree(dir, "", 0, func(kind int, from, rel string, _ os.FileMode) error {
		if kind != fileNode {
			return nil
		}
		data, err := os.ReadFile(from)
		if err != nil {
			return err
		}
		h.Write([]byte(rel))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

const (
	enterDir = iota
	leaveDir
	fileNode
)

// walkTree 按同级字典序深度优先遍历 src，跳过 excluded 并解引用符号链接。
func walkTree(src, rel string, depth int, visit func(kind int, from, rel string, perm os.FileMode) error) error {
	if depth > maxTreeDepth {
		return fmt.Errorf("%s 目录层级过深，疑似符号链接环", src)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if excluded[entry.Name()] {
			continue
		}
		from := filepath.Join(src, entry.Name())
		name := filepath.Join(rel, entry.Name())
		info, err := os.Stat(from) // 解引用符号链接
		if err != nil {
			return err
		}
		if info.IsDir() {
			if err := visit(enterDir, from, name, info.Mode().Perm()); err != nil {
				return err
			}
			if err := walkTree(from, name, depth+1, visit); err != nil {
				return err
			}
			if err := visit(leaveDir, from, name, info.Mode().Perm()); err != nil {
				return err
			}
			continue
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s 不是普通文件", from)
		}
		if err := visit(fileNode, from, name, info.Mode().Perm()); err != nil {
			return err
		}
	}
	return nil
}

// copyFile 复制单个文件并保留权限位。
func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(dst, perm)
}
