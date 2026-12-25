// Package skillsrc 拉取技能来源并发现、匹配其中的技能。
package skillsrc

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Skill 是仓库内的一个候选技能。
type Skill struct {
	Name        string // 落地名：frontmatter name，缺失或为空时取目录名
	Description string // frontmatter description，缺失为空
	Dir         string // 源目录绝对路径
	Path        string // 仓库内相对路径，斜杠分隔
	Group       string // 分组显示名；空表示不分组
}

const (
	maxDepth     = 5 // 候选深度上限：仓库根为 0
	skillFile    = "SKILL.md"
	probeTimeout = 5 * time.Second
)

// skipDirs 是扫描时不下钻的目录名。
var skipDirs = map[string]bool{"node_modules": true, ".git": true, "dist": true, "build": true, "__pycache__": true}

// CloneURL 校验仓库地址并返回克隆地址。
// 接受 owner/repo（去尾部 / 与 .git）与 http(s)://github.com/...、http(s)://gitlab.com/...（GitLab 支持嵌套 group）。
func CloneURL(repo string) (string, error) {
	trimmed := strings.TrimSpace(repo)
	if hasHTTPScheme(trimmed) {
		return parseRepoURL(repo, trimmed)
	}
	slug := strings.TrimSuffix(strings.TrimRight(repo, "/"), ".git")
	parts := strings.Split(slug, "/")
	if len(parts) != 2 || !repoPart(parts[0]) || !repoPart(parts[1]) {
		return "", unsupportedSource(repo)
	}
	return "https://github.com/" + slug + ".git", nil
}

// unsupportedSource 是来源校验失败的统一错误文案，列出三种可接受形式。
func unsupportedSource(repo string) error {
	return fmt.Errorf("来源 %q 不受支持，只接受 owner/repo 或 http(s)://github.com/...、http(s)://gitlab.com/... 地址", repo)
}

// hasHTTPScheme 报告 s 是否以大小写不敏感的 http:// 或 https:// 开头。
func hasHTTPScheme(s string) bool {
	lower := strings.ToLower(s)
	return strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")
}

// parseRepoURL 校验完整仓库地址并规范化为 <scheme>://<host>/<path>.git。
func parseRepoURL(original, raw string) (string, error) {
	if strings.ContainsAny(raw, "?#") {
		return "", unsupportedSource(original)
	}
	// url.Parse 会把 %XX 解码进 u.Path，先拒绝百分号，保证校验对象与输入路径一致。
	for _, r := range raw {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == '%' {
			return "", unsupportedSource(original)
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil {
		return "", unsupportedSource(original)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", unsupportedSource(original)
	}
	host := strings.ToLower(u.Host)
	if host != "github.com" && host != "gitlab.com" {
		return "", unsupportedSource(original)
	}
	repoPath := strings.TrimRight(strings.TrimPrefix(u.Path, "/"), "/")
	repoPath = strings.TrimSuffix(repoPath, ".git")
	if repoPath == "" {
		return "", unsupportedSource(original)
	}
	parts := strings.Split(repoPath, "/")
	if len(parts) < 2 {
		return "", unsupportedSource(original)
	}
	for _, part := range parts {
		if !repoPart(part) {
			return "", unsupportedSource(original)
		}
	}
	return scheme + "://" + host + "/" + repoPath + ".git", nil
}

// repoPart 报告路径段是否只含仓库地址允许的字符，且不是 .、.. 或以 - 开头。
func repoPart(part string) bool {
	if part == "" || part == "." || part == ".." || part[0] == '-' {
		return false
	}
	for _, r := range part {
		if !('a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' || r == '-' || r == '_' || r == '.') {
			return false
		}
	}
	return true
}

// Clone 用外部 git 浅克隆 url 到 dir；缺 git、不可达、失败、超时都返回错误。
func Clone(ctx context.Context, url, dir string) error {
	if _, err := exec.LookPath("git"); err != nil {
		return errors.New("找不到 git，需要外部 git 命令")
	}
	if err := probe(ctx, url); err != nil {
		return fmt.Errorf("git clone 失败：%w", err)
	}
	cmd := exec.CommandContext(ctx, "git", "clone", "--depth", "1", "--", url, dir)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("git clone 超时：%w", ctx.Err())
	}
	return fmt.Errorf("git clone 失败：%v\n%s", err, strings.TrimSpace(string(out)))
}

// probe 用 ls-remote 快速确认远程可达；失败通常来自网络、代理或仓库权限。
func probe(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "ls-remote", "--symref", "--", url, "HEAD")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("连接远程仓库超时（约 %s），检查网络或代理", probeTimeout)
	}
	return fmt.Errorf("无法访问远程仓库（检查网络、代理或仓库权限）：%s", strings.TrimSpace(string(out)))
}

// Discover 递归发现 root 下含 SKILL.md 普通文件的目录，按仓库内路径排序并写入分组名。
func Discover(root string) ([]Skill, error) {
	var found []Skill
	if err := walk(root, ".", 0, &found); err != nil {
		return nil, err
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Path < found[j].Path })
	assignGroups(found)
	return found, nil
}

// walk 收集目录自身的技能并下钻子目录；仓库根不算候选。
func walk(dir, rel string, depth int, found *[]Skill) error {
	if depth > 0 {
		file := filepath.Join(dir, skillFile)
		if info, err := os.Stat(file); err == nil && info.Mode().IsRegular() {
			name, description, err := frontmatter(file)
			if err != nil {
				return err
			}
			if name == "" {
				name = filepath.Base(dir)
			}
			*found = append(*found, Skill{Name: name, Description: description, Dir: dir, Path: rel})
		}
	}
	if depth == maxDepth {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || skipDirs[entry.Name()] {
			continue
		}
		if err := walk(filepath.Join(dir, entry.Name()), path.Join(rel, entry.Name()), depth+1, found); err != nil {
			return err
		}
	}
	return nil
}

// frontmatter 解析 SKILL.md 顶层的 name 与 description；只认 --- 包裹的块。
func frontmatter(file string) (string, string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", "", err
	}
	var name, description string
	lines := strings.Split(string(data), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return "", "", nil
	}
	for _, line := range lines[1:] {
		if strings.TrimSpace(line) == "---" {
			break
		}
		if strings.TrimLeft(line, " \t") != line {
			continue // 缩进行属于块标量，不是顶层键
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "name":
			name = scalar(value)
		case "description":
			description = scalar(value)
		}
	}
	return name, description, nil
}

// scalar 取单行标量的值，剥除成对引号；块标量与空值都返回空。
func scalar(value string) string {
	value = strings.TrimSpace(value)
	if value == ">" || value == "|" {
		return "" // shortcut: 不解析块标量，description 只取单行值
	}
	if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
		return value[1 : len(value)-1]
	}
	return value
}

// Match 按 names 顺序精确匹配候选的目录名或 frontmatter name；结果与 names 一一对应。
func Match(skills []Skill, names []string) ([]Skill, error) {
	matched := make([]Skill, 0, len(names))
	for _, name := range names {
		var hits []Skill
		for _, skill := range skills {
			if skill.Name == name || filepath.Base(skill.Dir) == name {
				hits = append(hits, skill)
			}
		}
		switch len(hits) {
		case 0:
			return nil, fmt.Errorf("技能 %s 不在仓库内（可选：%s）", name, strings.Join(candidateNames(skills), "、"))
		case 1:
		default:
			paths := make([]string, len(hits))
			for i, hit := range hits {
				paths[i] = hit.Path
			}
			return nil, fmt.Errorf("技能 %s 匹配到多个候选：\n  %s", name, strings.Join(paths, "\n  "))
		}
		hit := hits[0]
		if err := Validate(hit); err != nil {
			return nil, err
		}
		if hit.Name != name {
			return nil, fmt.Errorf("技能 %s 的 frontmatter name 为 %s，与 --skill 传值不一致", name, hit.Name)
		}
		matched = append(matched, hit)
	}
	return matched, nil
}

// candidateNames 返回候选落地名，去重后按字典序。
func candidateNames(skills []Skill) []string {
	seen := make(map[string]bool, len(skills))
	names := make([]string, 0, len(skills))
	for _, skill := range skills {
		if seen[skill.Name] {
			continue
		}
		seen[skill.Name] = true
		names = append(names, skill.Name)
	}
	sort.Strings(names)
	return names
}

// ValidName 报告技能名能否用作落地目录名。
func ValidName(name string) bool {
	return name != "" && name != "." && name != ".." &&
		!strings.ContainsAny(name, "/\\") &&
		strings.IndexFunc(name, unicode.IsControl) < 0
}

// Description 返回目录内 SKILL.md 的 frontmatter description；读不到返回空。
func Description(dir string) string {
	_, description, err := frontmatter(filepath.Join(dir, skillFile))
	if err != nil {
		return ""
	}
	return description
}

// Validate 校验候选的落地名能否用作模式库内的目录名。
func Validate(skill Skill) error {
	if !ValidName(skill.Name) {
		return fmt.Errorf("技能 %s 的落地名 %q 非法（不得含路径分隔符或控制字符，不得为 . 或 ..）", skill.Path, skill.Name)
	}
	return nil
}
