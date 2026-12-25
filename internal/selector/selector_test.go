package selector

import (
	"bytes"
	"errors"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/term"
)

// items 是两个用于断言的最小列表项。
func items() []Item {
	return []Item{{Label: "alpha"}, {Label: "beta", Description: "第二项"}}
}

// press 构造按键消息。
func press(code rune, text string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Text: text}
}

// run 依次投递消息，返回最终 model。
func run(m model, msgs ...tea.Msg) model {
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(model)
	}
	return m
}

// lines 剥除转义序列后按行拆开视图。
func lines(m model) []string {
	return strings.Split(escapes.ReplaceAllString(m.View().Content, ""), "\n")
}

// sized 返回按指定终端尺寸渲染后的 model。
func sized(w, h int) model {
	return run(newModel(items(), Options{}), tea.WindowSizeMsg{Width: w, Height: h})
}

func TestUpdate(t *testing.T) {
	tests := []struct {
		name      string
		msgs      []tea.Msg
		want      []int
		done      bool
		cancelled bool
	}{
		{"勾选首项", []tea.Msg{press(' ', " ")}, []int{0}, false, false},
		{"下移后勾选", []tea.Msg{press(tea.KeyDown, ""), press(' ', " ")}, []int{1}, false, false},
		{"上移夹在顶部", []tea.Msg{press(tea.KeyUp, ""), press(tea.KeyUp, ""), press(' ', " ")}, []int{0, 1}, false, false},
		{"Select All 整行切换", []tea.Msg{press(tea.KeyUp, ""), press(' ', " ")}, []int{0, 1}, false, false},
		{"a 全选", []tea.Msg{press('a', "a"), press(tea.KeyEnter, "")}, []int{0, 1}, true, false},
		{"a 全不选", []tea.Msg{press('a', "a"), press('a', "a"), press(tea.KeyEnter, "")}, []int{}, true, false},
		{"确认未勾选", []tea.Msg{press(tea.KeyEnter, "")}, []int{}, true, false},
		{"未识别按键", []tea.Msg{press('x', "x"), press(tea.KeyEnter, "")}, []int{}, true, false},
		{"q 取消", []tea.Msg{press('q', "q")}, nil, true, true},
		{"Q 取消", []tea.Msg{press('Q', "Q")}, nil, true, true},
		{"ctrl-c 取消", []tea.Msg{tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}}, nil, true, true},
		{"ctrl-d 取消", []tea.Msg{tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}}, nil, true, true},
		{"确认后 a 无效", []tea.Msg{press(' ', " "), press(tea.KeyEnter, ""), press('a', "a")}, []int{0}, true, false},
		{"确认后 q 无效", []tea.Msg{press(' ', " "), press(tea.KeyEnter, ""), press('q', "q")}, []int{0}, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := run(newModel(items(), Options{}), tt.msgs...)
			if m.done != tt.done || m.cancelled != tt.cancelled {
				t.Fatalf("done, cancelled = %v, %v, 期望 %v, %v", m.done, m.cancelled, tt.done, tt.cancelled)
			}
			if got := m.picked(); !slices.Equal(got, tt.want) {
				t.Fatalf("选择 = %v, 期望 %v", got, tt.want)
			}
		})
	}
}

func TestFinish(t *testing.T) {
	m := newModel(items(), Options{})
	m.marked[1] = true
	m.done = true

	if got, err := finish(m, nil); err != nil || !slices.Equal(got, []int{1}) {
		t.Fatalf("finish = %v, %v, 期望 [1]", got, err)
	}
	if _, err := finish(m, errors.New("boom")); err == nil || errors.Is(err, ErrCancelled) {
		t.Fatalf("finish 运行错误 = %v, 期望原样返回", err)
	}
	if _, err := finish(m, tea.ErrInterrupted); !errors.Is(err, ErrCancelled) {
		t.Fatalf("finish 中断 err = %v, 期望 ErrCancelled", err)
	}

	m.cancelled = true
	if _, err := finish(m, nil); !errors.Is(err, ErrCancelled) {
		t.Fatalf("finish 取消 err = %v, 期望 ErrCancelled", err)
	}
	if _, err := finish(model{}, io.EOF); !errors.Is(err, ErrCancelled) {
		t.Fatalf("finish EOF err = %v, 期望 ErrCancelled", err)
	}
}

func TestRenderBoxes(t *testing.T) {
	for _, size := range [][2]int{{60, 15}, {80, 24}, {120, 40}} {
		t.Run(strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1]), func(t *testing.T) {
			m := sized(size[0], size[1])
			frame := lines(m)
			if len(frame) != size[1] {
				t.Fatalf("行数 = %d, 期望 %d", len(frame), size[1])
			}
			for i, line := range frame {
				if got := lipgloss.Width(line); got != size[0] {
					t.Fatalf("第 %d 行列宽 = %d, 期望 %d\n%s", i, got, size[0], strings.Join(frame, "\n"))
				}
			}
			joined := strings.Join(frame, "\n")
			for _, want := range []string{
				"条目选择器 (已选 0)", "条目列表 (1/2)", "详情预览",
				"Select All (0/2)", "❯ ○ alpha", "○ beta", "↑/↓ 移动",
				"╭", "╮", "╰", "╯",
			} {
				if !strings.Contains(joined, want) {
					t.Fatalf("缺少 %q：\n%s", want, joined)
				}
			}
		})
	}
}

func TestRenderSelection(t *testing.T) {
	m := sized(80, 24)
	height := len(lines(m))

	selected := run(m, press(' ', " "))
	frame := strings.Join(lines(selected), "\n")
	for _, want := range []string{"条目选择器 (已选 1)", "● alpha", "◐ Select All (1/2)"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("缺少 %q：\n%s", want, frame)
		}
	}

	all := run(selected, press('a', "a"))
	frame = strings.Join(lines(all), "\n")
	for _, want := range []string{"条目选择器 (已选 2)", "● beta", "● Select All (2/2)"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("缺少 %q：\n%s", want, frame)
		}
	}

	if got := len(lines(all)); got != height {
		t.Fatalf("勾选后行数 = %d, 期望 %d", got, height)
	}
	if got := len(lines(run(all, press(tea.KeyDown, "")))); got != height {
		t.Fatalf("移动后行数 = %d, 期望 %d", got, height)
	}
}

func TestRenderDetail(t *testing.T) {
	m := sized(80, 24)
	if got := detailOf(t, m); got != "" {
		t.Fatalf("首项详情 = %q, 期望空行", got)
	}
	second := run(m, press(tea.KeyDown, ""))
	if got := detailOf(t, second); got != "第二项" {
		t.Fatalf("第二项详情 = %q, 期望 第二项", got)
	}
	top := run(second, press(tea.KeyUp, ""), press(tea.KeyUp, ""))
	if got := detailOf(t, top); got != "选择或清空全部 2 个条目" {
		t.Fatalf("Select All 详情 = %q", got)
	}
}

// detailOf 取详情框内容行的首行文本。
func detailOf(t *testing.T, m model) string {
	t.Helper()
	if m.degraded() {
		t.Fatal("退化布局没有详情框")
	}
	inner := m.width - 4
	_, detailH := m.boxHeights()
	text := escapes.ReplaceAllString(m.detailView(inner-2, detailH-2), "")
	return strings.TrimSpace(strings.Split(text, "\n")[0])
}

func TestRenderDegraded(t *testing.T) {
	for _, size := range [][2]int{{59, 24}, {80, 14}} {
		t.Run(strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1]), func(t *testing.T) {
			m := sized(size[0], size[1])
			frame := lines(m)
			if len(frame) != size[1] {
				t.Fatalf("行数 = %d, 期望 %d", len(frame), size[1])
			}
			joined := strings.Join(frame, "\n")
			for _, banned := range []string{"╭", "│", "╰"} {
				if strings.Contains(joined, banned) {
					t.Fatalf("退化布局不应含 %q：\n%s", banned, joined)
				}
			}
			for _, want := range []string{"Select All (0/2)", "↑/↓ 移动", "第二项"} {
				if !strings.Contains(joined, want) {
					t.Fatalf("缺少 %q：\n%s", want, joined)
				}
			}
			m = run(m, press(' ', " "), press(tea.KeyEnter, ""))
			if !m.done || !slices.Equal(m.picked(), []int{0}) {
				t.Fatalf("退化布局选择 = %v, done = %v", m.picked(), m.done)
			}
			m = sized(size[0], size[1])
			m = run(m, press(tea.KeyDown, ""), press(' ', " "))
			if !slices.Equal(m.picked(), []int{1}) {
				t.Fatalf("退化布局移动后选择 = %v, 期望 [1]", m.picked())
			}
		})
	}
}

func TestRenderResize(t *testing.T) {
	cases := [][4]int{
		{80, 24, 100, 30}, {100, 30, 80, 24},
		{80, 24, 50, 10}, {50, 10, 80, 24},
	}
	for _, c := range cases {
		name := strconv.Itoa(c[0]) + "x" + strconv.Itoa(c[1]) + "→" + strconv.Itoa(c[2]) + "x" + strconv.Itoa(c[3])
		t.Run(name, func(t *testing.T) {
			m := run(sized(c[0], c[1]), tea.WindowSizeMsg{Width: c[2], Height: c[3]})
			frame := lines(m)
			if len(frame) != c[3] {
				t.Fatalf("行数 = %d, 期望 %d", len(frame), c[3])
			}
			degraded := c[2] < minWidth || c[3] < minHeight
			for i, line := range frame {
				w := lipgloss.Width(line)
				if w > c[2] || (!degraded && w != c[2]) {
					t.Fatalf("第 %d 行列宽 = %d, 期望 %d", i, w, c[2])
				}
			}
			if degraded && strings.Contains(strings.Join(frame, "\n"), "╭") {
				t.Fatal("退化布局不应含边框")
			}
		})
	}
}

func TestRenderWideLabel(t *testing.T) {
	wide := strings.Repeat("中", 200)
	m := run(newModel([]Item{{Label: wide}, {Label: "b"}}, Options{}), tea.WindowSizeMsg{Width: 80, Height: 24})
	for i, line := range lines(m) {
		if got := lipgloss.Width(line); got != 80 {
			t.Fatalf("第 %d 行列宽 = %d, 期望 80", i, got)
		}
	}
}

func TestClean(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"CSI 与换行", "a\x1b[31mb\nc\td", "ab c d"},
		{"OSC 标题", "x\x1b]0;title\x07y", "xy"},
		{"C1 与 DEL", "a\u009bb\x7fc", "a b c"},
		{"CSI 私有参数", "a\x1b[>0cb", "ab"},
		{"两字节 ESC", "a\x1b7b", "ab"},
		{"DCS", "a\x1bP1;2xb\x1b\\c", "ac"},
		{"折叠多空白", "a \n\t b", "a b"},
		{"普通文本", "demo skill", "demo skill"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := clean(tt.in); got != tt.want {
				t.Fatalf("clean(%q) = %q, 期望 %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestDisabledItems(t *testing.T) {
	its := []Item{{Label: "a"}, {Label: "b", Disabled: true}, {Label: "c"}}
	m := run(newModel(its, Options{}), tea.WindowSizeMsg{Width: 80, Height: 24})
	frame := strings.Join(lines(m), "\n")
	for _, want := range []string{"Select All (0/2)", "✗ b", "条目列表 (1/2)"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("缺少 %q：\n%s", want, frame)
		}
	}
	m = run(m, press(tea.KeyDown, ""), press(' ', " "))
	if got := m.picked(); len(got) != 0 {
		t.Fatalf("不可勾选项被勾选：%v", got)
	}
	if got := strings.Join(lines(run(m, press(tea.KeyUp, ""), press(tea.KeyUp, ""))), "\n"); !strings.Contains(got, "全部 2 项") ||
		!strings.Contains(got, "选择或清空全部 2 个条目") {
		t.Fatalf("Select All 计数含禁用项：\n%s", got)
	}
	if got := strings.Join(lines(run(m, press(tea.KeyDown, ""))), "\n"); !strings.Contains(got, "条目列表 (2/2)") {
		t.Fatalf("末项计数 = %s", got)
	}
	m = run(m, press('a', "a"))
	if got := m.picked(); !slices.Equal(got, []int{0, 2}) {
		t.Fatalf("全选 = %v, 期望 [0 2]", got)
	}
	if got := m.selected(); got != 2 {
		t.Fatalf("选中计数 = %d, 期望 2", got)
	}
	if got := run(m, press('a', "a")).picked(); len(got) != 0 {
		t.Fatalf("再次全选未清空：%v", got)
	}
}

func TestInitialSelection(t *testing.T) {
	its := []Item{{Label: "a", Selected: true}, {Label: "b", Disabled: true, Selected: true}, {Label: "c"}}
	m := newModel(its, Options{})
	if got := m.picked(); !slices.Equal(got, []int{0}) {
		t.Fatalf("初始选择 = %v, 期望 [0]", got)
	}
	if got := run(m, press(tea.KeyEnter, "")).picked(); !slices.Equal(got, []int{0}) {
		t.Fatalf("回车返回 = %v, 期望 [0]", got)
	}
	m = run(m, press('a', "a"))
	if got := m.picked(); !slices.Equal(got, []int{0, 2}) {
		t.Fatalf("全选 = %v, 期望 [0 2]", got)
	}
	if got := run(m, press('a', "a")).picked(); len(got) != 0 {
		t.Fatalf("全不选 = %v, 期望空", got)
	}
}

func TestPickedOrder(t *testing.T) {
	m := run(newModel(items(), Options{}), press(tea.KeyDown, ""), press(' ', " "), press(tea.KeyUp, ""), press(' ', " "))
	if got := m.picked(); !slices.Equal(got, []int{0, 1}) {
		t.Fatalf("picked = %v, 期望 [0 1]", got)
	}
}

func TestWrapInput(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "input")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if _, ok := wrapInput(f).(*eofReader); !ok {
		t.Fatal("非终端文件未包装")
	}
	if _, ok := wrapInput(strings.NewReader("")).(*eofReader); !ok {
		t.Fatal("非终端输入未包装")
	}
	if term.IsTerminal(os.Stdin.Fd()) && wrapInput(os.Stdin) != os.Stdin {
		t.Fatal("终端输入被包装")
	}
}

// cursorRow 返回光标所在屏幕行。
func cursorRow(t *testing.T, m model) int {
	t.Helper()
	for i, line := range lines(m) {
		if strings.Contains(line, "❯") {
			return i
		}
	}
	t.Fatal("未找到光标行")
	return -1
}

func TestRenderScroll(t *testing.T) {
	var its []Item
	for i := range 30 {
		its = append(its, Item{Label: "item" + strconv.Itoa(i)})
	}
	m := run(newModel(its, Options{}), tea.WindowSizeMsg{Width: 80, Height: 24})
	for range 20 {
		m = run(m, press(tea.KeyDown, ""))
	}
	down := cursorRow(t, m)
	for range 3 {
		m = run(m, press(tea.KeyUp, ""))
	}
	if up := cursorRow(t, m); up >= down {
		t.Fatalf("上移 3 次后光标行 = %d, 期望小于 %d", up, down)
	}
	for range 40 {
		m = run(m, press(tea.KeyUp, ""))
	}
	if !strings.Contains(strings.Join(lines(m), "\n"), "Select All") {
		t.Fatal("回到顶部后 Select All 不可见")
	}
}

func TestRenderEmpty(t *testing.T) {
	m := run(newModel(nil, Options{}), tea.WindowSizeMsg{Width: 80, Height: 24})
	if got := len(lines(m)); got != 24 {
		t.Fatalf("行数 = %d, 期望 24", got)
	}
	run(m, press(' ', " "))
	run(m, press('a', "a"))
	if got := fit("abc", 10, 0); got != "" {
		t.Fatalf("fit 零高 = %q, 期望空", got)
	}
}

func TestPlainOneLine(t *testing.T) {
	m := run(newModel(items(), Options{}), tea.WindowSizeMsg{Width: 80, Height: 1})
	if got := len(lines(m)); got != 1 {
		t.Fatalf("行数 = %d, 期望 1", got)
	}
}

func TestSelectProgram(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  []int
		err   error
	}{
		{"勾选后确认", " \r", []int{0}, nil},
		{"确认后 a 不改结果", " \ra", []int{0}, nil},
		{"确认后 q 不取消", " \rq", []int{0}, nil},
		{"q 取消", "q", nil, ErrCancelled},
		{"EOF 取消", "", nil, ErrCancelled},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			got, err := Select(strings.NewReader(tt.input), &out, items(), Options{})
			if !errors.Is(err, tt.err) || !slices.Equal(got, tt.want) {
				t.Fatalf("Select(%q) = %v, %v, 期望 %v, %v", tt.input, got, err, tt.want, tt.err)
			}
			if !strings.Contains(out.String(), "条目选择器") {
				t.Fatalf("未渲染选择器：%q", out.String())
			}
		})
	}
}

// tailReader 一次返回数据并带 io.EOF。
type tailReader struct {
	data string
	sent bool
}

func (r *tailReader) Read(p []byte) (int, error) {
	if r.sent {
		return 0, io.EOF
	}
	r.sent = true
	return copy(p, r.data), io.EOF
}

// fullReader 一次填满缓冲区并带 io.EOF。
type fullReader struct{ sent bool }

func (r *fullReader) Read(p []byte) (int, error) {
	if r.sent {
		return 0, io.EOF
	}
	r.sent = true
	for i := range p {
		p[i] = 'x'
	}
	return len(p), io.EOF
}

func TestRenderOptions(t *testing.T) {
	opts := Options{Title: "skill 安装到模式库", ListTitle: "请选择需要安装到的模式", Unit: "模式"}
	m := run(newModel(items(), opts), tea.WindowSizeMsg{Width: 80, Height: 24})
	joined := strings.Join(lines(m), "\n")
	for _, want := range []string{"skill 安装到模式库 (已选 0)", "请选择需要安装到的模式 (1/2)", "详情预览"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("缺少 %q：\n%s", want, joined)
		}
	}
	top := run(m, press(tea.KeyUp, ""))
	if got := detailOf(t, top); got != "选择或清空全部 2 个模式" {
		t.Fatalf("Select All 详情 = %q", got)
	}
}

func TestRenderTitleTruncation(t *testing.T) {
	for _, size := range [][2]int{{60, 15}, {80, 24}} {
		t.Run(strconv.Itoa(size[0])+"x"+strconv.Itoa(size[1]), func(t *testing.T) {
			opts := Options{
				Title:     strings.Repeat("长", 80),
				ListTitle: strings.Repeat("wide", 40),
				Unit:      "skill",
			}
			m := run(newModel(items(), opts), tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			frame := lines(m)
			if len(frame) != size[1] {
				t.Fatalf("行数 = %d, 期望 %d", len(frame), size[1])
			}
			for i, line := range frame {
				if got := lipgloss.Width(line); got != size[0] {
					t.Fatalf("第 %d 行列宽 = %d, 期望 %d\n%s", i, got, size[0], strings.Join(frame, "\n"))
				}
			}
			joined := strings.Join(frame, "\n")
			for _, want := range []string{"… (已选 0)", "… (1/2)"} {
				if !strings.Contains(joined, want) {
					t.Fatalf("缺少截断后缀 %q：\n%s", want, joined)
				}
			}
			if strings.Contains(joined, opts.Title) || strings.Contains(joined, opts.ListTitle) {
				t.Fatalf("超长标题未截断：\n%s", joined)
			}
		})
	}
}

func TestRenderDegradedHidesTitles(t *testing.T) {
	opts := Options{Title: "自定义外框", ListTitle: "自定义列表", Unit: "skill"}
	m := run(newModel(items(), opts), tea.WindowSizeMsg{Width: 59, Height: 24})
	joined := strings.Join(lines(m), "\n")
	for _, banned := range []string{opts.Title, opts.ListTitle, "详情预览"} {
		if strings.Contains(joined, banned) {
			t.Fatalf("退化布局不应显示 %q：\n%s", banned, joined)
		}
	}
}

func TestOptionsCleaned(t *testing.T) {
	m := run(newModel(items(), Options{
		Title:     "a\x1b[31mb",
		ListTitle: "c\n d",
		Unit:      "skill\x07",
	}), tea.WindowSizeMsg{Width: 80, Height: 24})
	joined := strings.Join(lines(m), "\n")
	for _, want := range []string{"ab (已选 0)", "c d (1/2)"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("缺少 %q：\n%s", want, joined)
		}
	}
}

func TestSelectOptions(t *testing.T) {
	var out bytes.Buffer
	got, err := Select(strings.NewReader(" \r"), &out, items(), Options{Title: "skill 安装到模式库"})
	if err != nil || !slices.Equal(got, []int{0}) {
		t.Fatalf("Select = %v, %v, 期望 [0]", got, err)
	}
	if !strings.Contains(out.String(), "skill 安装到模式库") {
		t.Fatalf("未渲染自定义标题：%q", out.String())
	}
}

func TestEOFReader(t *testing.T) {
	t.Run("尾随数据带 EOF", func(t *testing.T) {
		var out bytes.Buffer
		got, err := Select(&tailReader{data: " \r"}, &out, items(), Options{})
		if err != nil || !slices.Equal(got, []int{0}) {
			t.Fatalf("Select = %v, %v, 期望 [0]", got, err)
		}
	})
	t.Run("满缓冲带 EOF", func(t *testing.T) {
		r := &eofReader{Reader: &fullReader{}}
		p := make([]byte, 4)
		if n, err := r.Read(p); n != 4 || err != nil {
			t.Fatalf("首次读取 = %d, %v", n, err)
		}
		if n, err := r.Read(p); n != 1 || p[0] != eofKey || err != nil {
			t.Fatalf("注入读取 = %d, %v", n, err)
		}
		if _, err := r.Read(p); !errors.Is(err, io.EOF) {
			t.Fatalf("结束读取 err = %v, 期望 io.EOF", err)
		}
	})
}
