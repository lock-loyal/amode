package projwrite

import (
	"bytes"
	"fmt"
	"strings"
)

const (
	beginPrefix = "<!-- amode:begin"
	endLine     = "<!-- amode:end -->"
)

// block 是标记块在文件中的字节范围：start 到 end 覆盖 begin 行到 end 行，含行尾换行。
type block struct {
	start int
	end   int
	body  string
}

// findBlock 定位唯一的标记块；多块、嵌套或边界不完整时报错。
func findBlock(data []byte) (block, bool, error) {
	var blocks []block
	start, body := -1, 0
	offset := 0
	for _, line := range strings.SplitAfter(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, beginPrefix) && strings.HasSuffix(trimmed, "-->"):
			if start >= 0 {
				return block{}, false, blockErr("标记块边界不完整或有嵌套")
			}
			start, body = offset, offset+len(line)
		case trimmed == endLine:
			if start < 0 {
				return block{}, false, blockErr("标记块缺少起始行")
			}
			blocks = append(blocks, block{start: start, end: offset + len(line), body: string(data[body:offset])})
			start = -1
		}
		offset += len(line)
	}
	if start >= 0 {
		return block{}, false, blockErr("标记块缺少结束行")
	}
	if len(blocks) > 1 {
		return block{}, false, blockErr("检测到多个标记块")
	}
	if len(blocks) == 0 {
		return block{}, false, nil
	}
	return blocks[0], true, nil
}

// ExtractPrompt 从 AGENTS.md 内容取提示词：有标记块取块内文本，否则整份内容。
func ExtractPrompt(data []byte) (string, error) {
	cur, ok, err := findBlock(data)
	if err != nil {
		return "", err
	}
	if ok {
		return cur.body, nil
	}
	return string(data), nil
}

// blockErr 组装要求用户先手动整理的错误。
func blockErr(reason string) error {
	return fmt.Errorf("%s，先手动整理 %s", reason, AgentsRel)
}

// renderBlock 生成标记块；提示词自带行尾换行。
func renderBlock(mode, prompt string) []byte {
	return []byte(beginPrefix + " mode=" + mode + " -->\n" + prompt + endLine + "\n")
}

// appendBlock 把标记块追加到文件末尾，必要时先补行尾换行；返回是否补过。
func appendBlock(data []byte, mode, prompt string) ([]byte, bool) {
	var b bytes.Buffer
	b.Write(data)
	added := len(data) > 0 && data[len(data)-1] != '\n'
	if added {
		b.WriteByte('\n')
	}
	b.Write(renderBlock(mode, prompt))
	return b.Bytes(), added
}

// replaceBlock 原地替换标记块，块外字节不变。
func replaceBlock(data []byte, cur block, mode, prompt string) []byte {
	var b bytes.Buffer
	b.Write(data[:cur.start])
	b.Write(renderBlock(mode, prompt))
	b.Write(data[cur.end:])
	return b.Bytes()
}

// removeBlock 删除标记块，块外字节不变；stripNL 时回收块前补的换行。
func removeBlock(data []byte, cur block, stripNL bool) []byte {
	start := cur.start
	if stripNL && start > 0 && data[start-1] == '\n' {
		start--
	}
	var b bytes.Buffer
	b.Write(data[:start])
	b.Write(data[cur.end:])
	return b.Bytes()
}
