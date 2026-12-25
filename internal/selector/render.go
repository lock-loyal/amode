package selector

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/viewport"
	"charm.land/lipgloss/v2"
)

// escapes 匹配 CSI、OSC/DCS/APC/PM/SOS 与两字节转义序列。
var escapes = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b[\]PX^_][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[ -~]`)

// clean 剥除转义序列与控制字符，把换行折叠为单空格。
func clean(s string) string {
	s = escapes.ReplaceAllString(s, "")
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

const (
	minWidth   = 60
	minHeight  = 15
	listMin    = 7 // 列表框最小总高：边框 2 + 内容 5
	detailMin  = 5 // 详情框最小总高：边框 2 + 内容 3
	titleInset = 5 // 框标题可用宽度 = 框宽 - 5：边框 2 + "─ " 2 + 标题后空格 1
)

// frame 按当前宽高渲染整帧：外框、列表框、详情框、提示行，窄终端退化为单列。
func (m model) frame() string {
	if m.degraded() {
		return m.plain()
	}
	inner := m.width - 4 // 外框边框 2 + 左右内边距 2
	listH, detailH := m.boxHeights()
	listTitle := tileTitle(m.opts.ListTitle, " ("+m.position()+")", inner-titleInset)
	outerTitle := tileTitle(m.opts.Title, " (已选 "+strconv.Itoa(m.selected())+")", m.width-titleInset)
	list := box(m.listView(inner-2, listH-2), listTitle, inner, listH)
	detail := box(m.detailView(inner-2, detailH-2), "详情预览", inner, detailH)
	content := lipgloss.JoinVertical(lipgloss.Left, list, detail, m.hint(inner))
	padded := lipgloss.NewStyle().Padding(0, 1).Render(content)
	return box(padded, outerTitle, m.width, m.height)
}

// truncateWidth 按列宽截断字符串，不追加省略号。
// shortcut: 按 rune 截断，宽度安全但不保证字形簇完整（ZWJ 表情可能破损），出现破损显示时改字形簇迭代。
func truncateWidth(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	var b strings.Builder
	used := 0
	for _, r := range s {
		w := lipgloss.Width(string(r))
		if used+w > maxWidth {
			break
		}
		b.WriteRune(r)
		used += w
	}
	return b.String()
}

// fitWidth 超宽时截断字符串并补单个省略号。
func fitWidth(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	return truncateWidth(s, maxWidth-1) + "…"
}

// tileTitle 拼接标题与后缀；超宽时只截断标题本体，保留后缀与省略号。
func tileTitle(title, suffix string, maxWidth int) string {
	full := title + suffix
	if lipgloss.Width(full) <= maxWidth {
		return full
	}
	budget := maxWidth - lipgloss.Width(suffix) - lipgloss.Width("…")
	if budget <= 0 {
		return fitWidth(full, maxWidth)
	}
	return truncateWidth(title, budget) + "…" + suffix
}

// boxHeights 返回列表框与详情框的总高。
func (m model) boxHeights() (int, int) {
	avail := m.height - 3
	listH := min(max(avail*7/10, listMin), avail-detailMin)
	return listH, avail - listH
}

// listRows 返回列表内容区可见行数。
func (m model) listRows() int {
	if m.degraded() {
		return max(m.height-1, 1)
	}
	listH, _ := m.boxHeights()
	return listH - 2
}

// reveal 让光标留在视口内，只做最小移动。
func (m *model) reveal() {
	h := m.listRows()
	line := m.cursor
	if line > 0 {
		line++ // 内容行多出 Select All 之下的分隔线
	}
	if line < m.yOffset {
		m.yOffset = line
	}
	if line >= m.yOffset+h {
		m.yOffset = line - h + 1
	}
	m.yOffset = min(m.yOffset, max(len(m.lines)+1-h, 0))
}

// plain 是退化布局：不带边框的单列列表加提示行，说明并入条目行。
func (m model) plain() string {
	rows := m.rows(m.width)
	if m.height <= 1 {
		return m.viewport(rows, m.width, 1)
	}
	return m.viewport(rows, m.width, m.listRows()) + "\n" + m.hint(m.width)
}

func (m model) degraded() bool {
	return m.width < minWidth || m.height < minHeight
}

// viewport 按 yOffset 渲染定宽定高的列表内容。
func (m model) viewport(rows []string, w, h int) string {
	vp := viewport.New(viewport.WithWidth(max(w, 1)), viewport.WithHeight(max(h, 1)))
	vp.SetContentLines(rows)
	vp.SetYOffset(min(m.yOffset, max(len(rows)-h, 0)))
	return vp.View()
}

func (m model) listView(w, h int) string {
	return m.viewport(m.rows(w), w, h)
}

// rows 返回列表内容行：Select All、分隔线、各组可见行。
func (m model) rows(w int) []string {
	rows := make([]string, 0, len(m.lines)+1)
	rows = append(rows, m.selectAllLine(), strings.Repeat("─", max(w, 1)))
	var last map[string]int
	if groups := m.groupNames(); groups != nil {
		last = make(map[string]int, len(groups))
		for _, group := range groups {
			if indexes := m.groupItems(group); len(indexes) > 0 {
				last[group] = indexes[len(indexes)-1]
			}
		}
	}
	for i := 1; i < len(m.lines); i++ {
		rows = append(rows, m.lineView(m.lines[i], i, last))
	}
	truncate := lipgloss.NewStyle().MaxWidth(max(w, 1))
	for i := range rows {
		rows[i] = truncate.Render(rows[i])
	}
	return rows
}

func (m model) selectAllLine() string {
	mark := "○"
	switch n := m.selected(); {
	case n == m.selectable() && n > 0:
		mark = "●"
	case n > 0:
		mark = "◐"
	}
	label := "Select All (" + strconv.Itoa(m.selected()) + "/" + strconv.Itoa(m.selectable()) + ")"
	cursor := " "
	if m.cursor == 0 {
		cursor = "❯"
	}
	return lipgloss.NewStyle().Underline(m.cursor == 0).Render(cursor + " " + mark + " " + label)
}

// lineView 渲染一行；last 非空表示清单带分组，并记录每组组内末项的下标。
func (m model) lineView(line row, pos int, last map[string]int) string {
	if line.kind == rowGroup {
		return m.groupLine(line, pos)
	}
	cursor := " "
	if m.cursor == pos {
		cursor = "❯"
	}
	tree := ""
	if last != nil {
		connector := "├─"
		if last[groupOf(m.items[line.item])] == line.item {
			connector = "└─"
		}
		tree = lipgloss.NewStyle().Faint(true).Render(connector) + " "
	}
	mark := "○"
	if m.marked[line.item] {
		mark = "●"
	}
	style := lipgloss.NewStyle().Underline(m.cursor == pos)
	if m.items[line.item].Disabled {
		mark = "✗"
		style = style.Faint(true)
	}
	text := cursor + " " + tree + mark + " " + clean(m.items[line.item].Label)
	if m.degraded() {
		if desc := clean(m.items[line.item].Description); desc != "" {
			text += "  " + desc
		}
	}
	return style.Render(text)
}

// groupLine 渲染组行：游标、折叠符、整组勾选态与组名。
func (m model) groupLine(line row, pos int) string {
	cursor := " "
	if m.cursor == pos {
		cursor = "❯"
	}
	disclosure := "▾"
	if m.collapsed[line.group] {
		disclosure = "▸"
	}
	text := cursor + " " + lipgloss.NewStyle().Faint(true).Render(disclosure) + " " +
		m.groupMark(line.group) + " " + lipgloss.NewStyle().Bold(true).Render(clean(line.group))
	return lipgloss.NewStyle().Underline(m.cursor == pos).Render(text)
}

// groupMark 返回组内勾选态：全选 ●、部分 ◐、未选 ○；只统计可勾选项。
func (m model) groupMark(group string) string {
	indexes := m.enabled(m.groupItems(group))
	selected := 0
	for _, i := range indexes {
		if m.marked[i] {
			selected++
		}
	}
	switch {
	case selected > 0 && selected == len(indexes):
		return "●"
	case selected > 0:
		return "◐"
	default:
		return "○"
	}
}

func (m model) position() string {
	line := m.line()
	if line.kind == rowAll || len(m.items) == 0 {
		return "全部 " + strconv.Itoa(m.selectable()) + " 项"
	}
	index := line.item
	if line.kind == rowGroup {
		if indexes := m.groupItems(line.group); len(indexes) > 0 {
			index = indexes[0]
		}
	}
	return strconv.Itoa(m.rank(index)) + "/" + strconv.Itoa(m.selectable())
}

func (m model) detailView(w, h int) string {
	var text string
	switch line := m.line(); line.kind {
	case rowGroup:
		text = "选择 " + clean(line.group) + " 下的 " + m.countText(len(m.enabled(m.groupItems(line.group))))
	case rowItem:
		text = clean(m.items[line.item].Description)
	default:
		text = "选择或清空全部 " + m.countText(m.selectable())
	}
	return lipgloss.NewStyle().Padding(0, 1).Render(fit(text, max(w-2, 1), h))
}

// countText 拼出「N 个<单位>」；单位是否前加空格见 Options.Unit 的契约。
func (m model) countText(n int) string {
	if unit := m.opts.Unit; unit != "" && rune(unit[0]) <= unicode.MaxASCII {
		return strconv.Itoa(n) + " 个 " + unit
	}
	return strconv.Itoa(n) + " 个" + m.opts.Unit
}

// fit 按列宽折行，超出高度时裁剪并在末行加省略号。
func fit(text string, w, h int) string {
	if h <= 0 {
		return ""
	}
	lines := strings.Split(lipgloss.NewStyle().Width(max(w, 1)).Render(text), "\n")
	if len(lines) <= h {
		return strings.Join(lines, "\n")
	}
	lines = lines[:h]
	lines[h-1] = lipgloss.NewStyle().MaxWidth(max(w-1, 1)).Render(lines[h-1]) + "…"
	return strings.Join(lines, "\n")
}

func (m model) hint(w int) string {
	h := help.New()
	h.SetWidth(max(w, 1))
	return h.View(keys)
}

// box 用圆角边框包住 content，顶边写入标题。
func box(content, title string, w, h int) string {
	w, h = max(w, 3), max(h, 3)
	lines := strings.Split(lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		Width(w).Height(h).Render(content), "\n")
	lines[0] = edge(w, title)
	return strings.Join(lines, "\n")
}

// edge 拼出宽 w 的顶边：╭─ 标题 ───╮，填充按列宽计算。
func edge(w int, title string) string {
	title = fitWidth(title, max(w-titleInset, 0))
	head := "─ " + title + " "
	fill := max(w-2-lipgloss.Width(head), 0)
	return "╭" + head + strings.Repeat("─", fill) + "╮"
}
