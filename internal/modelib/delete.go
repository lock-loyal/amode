package modelib

import (
	"fmt"
	"os"
	"path/filepath"
)

const deleteTempPrefix = ".amode-del-"

// Delete 先改名为同级临时目录，执行 before 后删除；before 失败时改名回原，目录保持完整。
func Delete(dir string, before func() error) error {
	tmp := filepath.Join(filepath.Dir(dir), deleteTempPrefix+filepath.Base(dir))
	if err := os.Rename(dir, tmp); err != nil {
		return err
	}
	if before != nil {
		if err := before(); err != nil {
			if rerr := os.Rename(tmp, dir); rerr != nil {
				return fmt.Errorf("模式目录已改名为 %s，恢复失败：%v：%w", tmp, rerr, err)
			}
			return err
		}
	}
	if err := os.RemoveAll(tmp); err != nil {
		return fmt.Errorf("模式目录已改名为 %s，删除失败：%w（确认后手动删除）", tmp, err)
	}
	return nil
}
