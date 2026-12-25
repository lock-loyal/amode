package skillsrc

import (
	"path/filepath"
	"strings"
	"unicode"
)

// otherGroup 是未归入任何父目录分组的技能所在组的显示名。
const otherGroup = "其他"

// assignGroups 写入每个候选的分组名：路径含 / 取父目录名标题化，仓库根直属归「其他」。
func assignGroups(found []Skill) {
	for i := range found {
		skill := &found[i]
		skill.Group = otherGroup
		if strings.Contains(skill.Path, "/") {
			skill.Group = title(filepath.Base(filepath.Dir(skill.Dir)))
		}
	}
}

// title 把 kebab-case 转成逐词首字母大写：code-review 转成 Code Review。
func title(name string) string {
	words := strings.Split(name, "-")
	for i, word := range words {
		runes := []rune(word)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
		}
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}
