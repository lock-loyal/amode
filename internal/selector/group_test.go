package selector

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// groupedItems 是两组三项：Engineering 两项、未分组一项。
func groupedItems() []Item {
	return []Item{
		{Label: "tdd", Description: "测试驱动", Group: "Engineering"},
		{Label: "review", Description: "代码审查", Group: "Engineering"},
		{Label: "loose", Description: "散项"},
	}
}

// frameOf 按当前尺寸渲染并拼成一帧纯文本。
func frameOf(m model) string {
	return strings.Join(lines(m), "\n")
}

// cursorText 返回光标所在行的纯文本。
func cursorText(t *testing.T, m model) string {
	t.Helper()
	for _, line := range lines(m) {
		if strings.Contains(line, "❯") {
			return line
		}
	}
	t.Fatal("未找到光标行")
	return ""
}

// grouped 按 80×24 渲染分组清单。
func grouped(size ...int) model {
	w, h := 80, 24
	if len(size) == 2 {
		w, h = size[0], size[1]
	}
	return run(newModel(groupedItems(), Options{}), tea.WindowSizeMsg{Width: w, Height: h})
}

func TestGroupRender(t *testing.T) {
	m := grouped()
	frame := lines(m)
	if len(frame) != 24 {
		t.Fatalf("行数 = %d, 期望 24", len(frame))
	}
	joined := strings.Join(frame, "\n")
	for _, want := range []string{
		"Select All (0/3)",
		"❯ ▾ ○ Engineering",
		"├─ ○ review",
		"└─ ○ tdd",
		"▾ ○ 其他",
		"└─ ○ loose",
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("缺少 %q：\n%s", want, joined)
		}
	}
	// 组内按标签排序：review 在 tdd 之前。
	if strings.Index(joined, "review") > strings.Index(joined, "tdd") {
		t.Fatalf("组内未按标签排序：\n%s", joined)
	}
	if got := m.groupNames(); !slices.Equal(got, []string{"Engineering", "其他"}) {
		t.Fatalf("组名 = %q, 期望 Engineering 与 其他", got)
	}
}

func TestGroupFold(t *testing.T) {
	m := grouped()
	collapsed := run(m, press(tea.KeyLeft, ""))
	joined := frameOf(collapsed)
	if !strings.Contains(joined, "❯ ▸ ○ Engineering") {
		t.Fatalf("折叠后无折叠符号：\n%s", joined)
	}
	for _, hidden := range []string{"review", "tdd"} {
		if strings.Contains(joined, hidden) {
			t.Fatalf("折叠后仍显示 %q：\n%s", hidden, joined)
		}
	}
	if !strings.Contains(joined, "其他") {
		t.Fatalf("折叠一组后其他组消失：\n%s", joined)
	}
	if line := cursorText(t, collapsed); !strings.Contains(line, "Engineering") {
		t.Fatalf("折叠后光标行 = %q, 期望仍在组行", line)
	}

	expanded := run(collapsed, press(tea.KeyRight, ""))
	for _, want := range []string{"❯ ▾ ○ Engineering", "review", "tdd"} {
		if !strings.Contains(frameOf(expanded), want) {
			t.Fatalf("展开后缺少 %q：\n%s", want, frameOf(expanded))
		}
	}

	item := run(m, press(tea.KeyDown, ""))
	if frameOf(item) != frameOf(run(item, press(tea.KeyLeft, ""))) {
		t.Fatal("条目行上的左键改变了画面")
	}
	if frameOf(item) != frameOf(run(item, press(tea.KeyRight, ""))) {
		t.Fatal("条目行上的右键改变了画面")
	}

	folded := run(collapsed, press(tea.KeyDown, ""))
	if line := cursorText(t, folded); !strings.Contains(line, "其他") {
		t.Fatalf("折叠后下移光标行 = %q, 期望跳到下一组", line)
	}
}

func TestGroupToggle(t *testing.T) {
	m := grouped()
	selected := run(m, press(' ', " "))
	joined := frameOf(selected)
	for _, want := range []string{"● Engineering", "◐ Select All (2/3)"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("整组选中后缺少 %q：\n%s", want, joined)
		}
	}
	if got := selected.picked(); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("整组选中 = %v, 期望 [0 1]", got)
	}

	if joined := frameOf(run(selected, press(' ', " "))); !strings.Contains(joined, "○ Engineering") {
		t.Fatalf("整组清空后仍显示勾选：\n%s", joined)
	}

	partial := run(m, press(tea.KeyDown, ""), press(' ', " "))
	if joined := frameOf(partial); !strings.Contains(joined, "◐ Engineering") {
		t.Fatalf("部分选中缺少 ◐：\n%s", joined)
	}
}

func TestGroupFoldKeepsMarks(t *testing.T) {
	m := run(grouped(), press(tea.KeyDown, ""), press(' ', " "))
	if got := m.picked(); !slices.Equal(got, []int{1}) {
		t.Fatalf("单项勾选 = %v, 期望 [1]", got)
	}
	folded := run(m, press(tea.KeyUp, ""), press(tea.KeyLeft, ""))
	if strings.Contains(frameOf(folded), "review") {
		t.Fatalf("折叠后仍显示组内条目：\n%s", frameOf(folded))
	}
	if !strings.Contains(frameOf(folded), "◐ Select All (1/3)") {
		t.Fatalf("折叠改变了计数：\n%s", frameOf(folded))
	}
	all := run(folded, press('a', "a"))
	if !strings.Contains(frameOf(all), "Select All (3/3)") {
		t.Fatalf("折叠态全选计数 = 错误：\n%s", frameOf(all))
	}
	expanded := run(all, press(tea.KeyRight, ""))
	if got := expanded.picked(); !slices.Equal(got, []int{0, 1, 2}) {
		t.Fatalf("展开后选择 = %v, 期望全部", got)
	}
}

func TestGroupDetail(t *testing.T) {
	m := grouped()
	if got := detailOf(t, m); got != "选择 Engineering 下的 2 个条目" {
		t.Fatalf("组行详情 = %q", got)
	}
	top := run(m, press(tea.KeyUp, ""))
	if got := detailOf(t, top); got != "选择或清空全部 3 个条目" {
		t.Fatalf("Select All 详情 = %q", got)
	}
	item := run(top, press(tea.KeyDown, ""), press(tea.KeyDown, ""))
	if got := detailOf(t, item); got != "代码审查" {
		t.Fatalf("条目详情 = %q", got)
	}
	height := len(lines(m))
	for _, msg := range []tea.Msg{press(tea.KeyDown, ""), press(tea.KeyUp, ""), press(tea.KeyUp, "")} {
		m = run(m, msg)
		if got := len(lines(m)); got != height {
			t.Fatalf("切换光标后帧高 = %d, 期望 %d", got, height)
		}
	}
}

func TestGroupDetailUnit(t *testing.T) {
	m := run(newModel(groupedItems(), Options{Unit: "skill"}), tea.WindowSizeMsg{Width: 80, Height: 24})
	if got := detailOf(t, m); got != "选择 Engineering 下的 2 个 skill" {
		t.Fatalf("组行详情 = %q", got)
	}
	top := run(m, press(tea.KeyUp, ""))
	if got := detailOf(t, top); got != "选择或清空全部 3 个 skill" {
		t.Fatalf("Select All 详情 = %q", got)
	}
}

func TestGroupPickedMapping(t *testing.T) {
	m := run(grouped(), press(tea.KeyDown, ""), press(' ', " "), press(tea.KeyDown, ""), press(' ', " "))
	if got := m.picked(); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("picked = %v, 期望原始下标 [0 1]", got)
	}
}

func TestGroupOrder(t *testing.T) {
	items := []Item{
		{Label: "a", Group: "Alpha"},
		{Label: "b"},
		{Label: "c", Group: "Zeta"},
	}
	m := run(newModel(items, Options{}), tea.WindowSizeMsg{Width: 80, Height: 24})
	if got := m.groupNames(); !slices.Equal(got, []string{"Alpha", "Zeta", "其他"}) {
		t.Fatalf("组名顺序 = %q, 期望其他排最后", got)
	}
}

func TestGroupFlatUnchanged(t *testing.T) {
	joined := frameOf(sized(80, 24))
	for _, banned := range []string{"├─", "└─", "▾", "▸", "其他"} {
		if strings.Contains(joined, banned) {
			t.Fatalf("平铺清单出现 %q：\n%s", banned, joined)
		}
	}
	for _, want := range []string{"Select All (0/2)", "❯ ○ alpha", "○ beta"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("平铺清单缺少 %q：\n%s", want, joined)
		}
	}
}

func TestGroupDegraded(t *testing.T) {
	m := grouped(59, 24)
	joined := frameOf(m)
	for _, want := range []string{"▾ ○ Engineering", "└─ ○ tdd", "散项"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("退化布局缺少 %q：\n%s", want, joined)
		}
	}
	if strings.Contains(joined, "╭") {
		t.Fatalf("退化布局不应含边框：\n%s", joined)
	}
	if joined := frameOf(run(m, press(' ', " "))); !strings.Contains(joined, "● Engineering") {
		t.Fatalf("退化布局整组选中失败：\n%s", joined)
	}
}

func TestGroupNameCleaned(t *testing.T) {
	m := run(newModel([]Item{{Label: "a", Group: "Ev\x1b[31mil\x07"}}, Options{}), tea.WindowSizeMsg{Width: 80, Height: 24})
	raw := m.View().Content
	for _, banned := range []string{"\x1b[31m", "\x07"} {
		if strings.Contains(raw, banned) {
			t.Fatalf("组名未剥除 %q：%q", banned, raw)
		}
	}
	if !strings.Contains(frameOf(m), "Evil") {
		t.Fatalf("组名渲染 = %q, 期望 Evil", frameOf(m))
	}
}

func TestGroupMerge(t *testing.T) {
	m := run(newModel([]Item{
		{Label: "a", Group: "Engineering"},
		{Label: "b", Group: "Engineering"},
		{Label: "c", Group: "Ev\x1b[31mil"},
		{Label: "d", Group: "Evil"},
	}, Options{}), tea.WindowSizeMsg{Width: 80, Height: 24})
	if got := m.groupNames(); !slices.Equal(got, []string{"Engineering", "Evil"}) {
		t.Fatalf("组名 = %q, 期望清洗后并组", got)
	}
	joined := frameOf(m)
	if n := strings.Count(joined, "▾ ○ Evil"); n != 1 {
		t.Fatalf("Evil 组行数 = %d, 期望 1：\n%s", n, joined)
	}
	if n := strings.Count(joined, "▾ ○ Engineering"); n != 1 {
		t.Fatalf("Engineering 组行数 = %d, 期望 1：\n%s", n, joined)
	}
}
