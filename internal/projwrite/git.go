package projwrite

import "os/exec"

// tracked 报告项目内相对路径是否已被 git 跟踪；无 git 或非仓库时返回 false。
func tracked(dir, rel string) bool {
	return run(dir, "ls-files", "--error-unmatch", "--", rel)
}

// inRepo 报告目录是否位于 git 仓库内。
func inRepo(dir string) bool {
	return run(dir, "rev-parse", "--git-dir")
}

// run 在 dir 下执行 git 子命令并报告是否成功。
func run(dir string, args ...string) bool {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	return cmd.Run() == nil
}
