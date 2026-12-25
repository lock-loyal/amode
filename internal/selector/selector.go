// Package selector 以盒式多选列表在终端里挑选条目。
package selector

import (
	"errors"
	"io"
	"maps"
	"sort"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/term"
)

// Item 是一个列表项：标签、可选的一行说明、可选的分组名、不可勾选标记与初始勾选状态。
type Item struct {
	Label       string
	Description string
	Group       string // 空表示不分组
	Disabled    bool   // 不可勾选
	Selected    bool   // 初始勾选
}

// Options 是选择器的场景文案；零值字段回退默认文案。
type Options struct {
	Title     string // 外框标题；空回退「条目选择器」
	ListTitle string // 列表标题；空回退「条目列表」
	Unit      string // 详情单位；空回退「条目」；ASCII 单位（skill、mcp）在详情里前带空格
}

// ErrCancelled 表示用户取消；stdin EOF 同样返回它。
var ErrCancelled = errors.New("已取消")

const (
	fallbackWidth  = 80
	fallbackHeight = 24
)

// keyMap 是选择器的全部按键；提示行与判定共用这一份。
type keyMap struct {
	up, down, left, right, space, all, enter, cancel, eof key.Binding
}

func (k keyMap) ShortHelp() []key.Binding {
	return []key.Binding{k.up, k.left, k.space, k.all, k.enter, k.cancel}
}

func (k keyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{k.ShortHelp()}
}

var keys = keyMap{
	up:     key.NewBinding(key.WithKeys("up"), key.WithHelp("↑/↓", "移动")),
	down:   key.NewBinding(key.WithKeys("down")),
	left:   key.NewBinding(key.WithKeys("left"), key.WithHelp("←/→", "折叠")),
	right:  key.NewBinding(key.WithKeys("right")),
	space:  key.NewBinding(key.WithKeys("space"), key.WithHelp("space", "勾选")),
	all:    key.NewBinding(key.WithKeys("a", "A"), key.WithHelp("a", "全选/全不选")),
	enter:  key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "确认")),
	cancel: key.NewBinding(key.WithKeys("q", "Q", "ctrl+c"), key.WithHelp("q/ctrl+c", "取消")),
	eof:    key.NewBinding(key.WithKeys("ctrl+d")),
}

// otherGroup 是未分组条目并入的组名。
const otherGroup = "其他"

// rowKind 是列表行的种类。
type rowKind int

const (
	rowAll rowKind = iota // Select All
	rowGroup
	rowItem
)

// row 是列表中的一行；0 号恒为 Select All。
type row struct {
	kind  rowKind
	item  int    // rowItem：items 下标
	group string // rowGroup：组名
}

// model 是选择器的全部状态；cursor 是 lines 的下标。
type model struct {
	items     []Item
	opts      Options
	marked    []bool
	cursor    int
	lines     []row
	collapsed map[string]bool // 组名 → 已折叠；零值为全部展开
	yOffset   int
	width     int
	height    int
	done      bool
	cancelled bool
}

func newModel(items []Item, opts Options) model {
	items = append([]Item(nil), items...)
	for i := range items {
		items[i].Group = clean(items[i].Group)
	}
	m := model{
		items:     items,
		opts:      normalizeOptions(opts),
		marked:    make([]bool, len(items)),
		collapsed: make(map[string]bool),
		width:     fallbackWidth,
		height:    fallbackHeight,
	}
	for i := range items {
		m.marked[i] = items[i].Selected && !items[i].Disabled
	}
	m.structure()
	m.cursor = min(1, len(m.lines)-1)
	return m
}

// normalizeOptions 剥除控制字符后补齐零值文案。
func normalizeOptions(opts Options) Options {
	opts.Title = clean(opts.Title)
	opts.ListTitle = clean(opts.ListTitle)
	opts.Unit = clean(opts.Unit)
	if opts.Title == "" {
		opts.Title = "条目选择器"
	}
	if opts.ListTitle == "" {
		opts.ListTitle = "条目列表"
	}
	if opts.Unit == "" {
		opts.Unit = "条目"
	}
	return opts
}

// structure 重建可见行、夹取光标并让光标可见。
func (m *model) structure() {
	m.lines = m.buildRows()
	m.cursor = min(m.cursor, max(len(m.lines)-1, 0))
	m.reveal()
}

// buildRows 返回 Select All 之后的可见行；无分组条目时与平铺布局一致。
func (m model) buildRows() []row {
	rows := make([]row, 0, len(m.items)+1)
	rows = append(rows, row{kind: rowAll})
	groups := m.groupNames()
	if groups == nil {
		for i := range m.items {
			rows = append(rows, row{kind: rowItem, item: i})
		}
		return rows
	}
	for _, group := range groups {
		rows = append(rows, row{kind: rowGroup, group: group})
		if m.collapsed[group] {
			continue
		}
		for _, i := range m.groupItems(group) {
			rows = append(rows, row{kind: rowItem, item: i})
		}
	}
	return rows
}

func (m model) Init() tea.Cmd { return nil }

func (m model) View() tea.View { return tea.NewView(m.frame()) }

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, keys.up):
			m.cursor = max(m.cursor-1, 0)
		case key.Matches(msg, keys.down):
			m.cursor = min(m.cursor+1, len(m.lines)-1)
		case key.Matches(msg, keys.left):
			m = m.fold(true)
		case key.Matches(msg, keys.right):
			m = m.fold(false)
		case key.Matches(msg, keys.all):
			m = m.toggleAll()
		case key.Matches(msg, keys.space):
			m = m.toggle()
		case key.Matches(msg, keys.enter):
			m.done = true
			return m, tea.Quit
		case key.Matches(msg, keys.cancel):
			m.cancelled, m.done = true, true
			return m, tea.Quit
		case key.Matches(msg, keys.eof):
			m.cancelled, m.done = true, true
			return m, tea.Quit
		}
	}
	m.reveal()
	return m, nil
}

// line 返回光标所在行；空清单时是 Select All。
func (m model) line() row {
	if len(m.lines) == 0 {
		return row{kind: rowAll}
	}
	return m.lines[min(max(m.cursor, 0), len(m.lines)-1)]
}

// fold 折叠或展开光标所在的组；其他行不变。
func (m model) fold(collapse bool) model {
	line := m.line()
	if line.kind != rowGroup || m.collapsed[line.group] == collapse {
		return m
	}
	collapsed := make(map[string]bool, len(m.collapsed)+1)
	maps.Copy(collapsed, m.collapsed)
	collapsed[line.group] = collapse
	m.collapsed = collapsed
	m.structure()
	return m
}

// toggle 按光标行切换：Select All 整行、组行整组、条目行单项；不可勾选条目跳过。
func (m model) toggle() model {
	switch line := m.line(); line.kind {
	case rowAll:
		return m.toggleAll()
	case rowGroup:
		indexes := m.enabled(m.groupItems(line.group))
		all := len(indexes) > 0
		for _, i := range indexes {
			if !m.marked[i] {
				all = false
				break
			}
		}
		for _, i := range indexes {
			m.marked[i] = !all
		}
		return m
	default:
		if line.item < len(m.marked) && !m.items[line.item].Disabled {
			m.marked[line.item] = !m.marked[line.item]
		}
		return m
	}
}

// enabled 过滤出可勾选项的下标。
func (m model) enabled(indexes []int) []int {
	out := make([]int, 0, len(indexes))
	for _, i := range indexes {
		if !m.items[i].Disabled {
			out = append(out, i)
		}
	}
	return out
}

// groupNames 返回全部组名：字典序，「其他」恒排最后；无分组条目时返回 nil。
func (m model) groupNames() []string {
	grouped := false
	for _, item := range m.items {
		if item.Group != "" {
			grouped = true
			break
		}
	}
	if !grouped {
		return nil
	}
	seen := make(map[string]bool, len(m.items))
	names := make([]string, 0, len(m.items))
	for _, item := range m.items {
		name := groupOf(item)
		if seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.Slice(names, func(i, j int) bool {
		switch {
		case names[i] == otherGroup:
			return false
		case names[j] == otherGroup:
			return true
		default:
			return names[i] < names[j]
		}
	})
	return names
}

// groupItems 返回组内条目下标，按标签稳定排序。
func (m model) groupItems(group string) []int {
	indexes := make([]int, 0, len(m.items))
	for i, item := range m.items {
		if groupOf(item) == group {
			indexes = append(indexes, i)
		}
	}
	sort.SliceStable(indexes, func(a, b int) bool {
		return m.items[indexes[a]].Label < m.items[indexes[b]].Label
	})
	return indexes
}

// groupOf 返回条目所属的组名：未分组条目并入「其他」。
func groupOf(item Item) string {
	if item.Group == "" {
		return otherGroup
	}
	return item.Group
}

// Select 渲染 items 并返回被勾选项的下标（升序）；取消返回 ErrCancelled。
func Select(in io.Reader, out io.Writer, items []Item, opts Options) ([]int, error) {
	if len(items) == 0 {
		return nil, nil
	}
	p := tea.NewProgram(newModel(items, opts), tea.WithInput(wrapInput(in)), tea.WithOutput(out),
		tea.WithWindowSize(fallbackWidth, fallbackHeight))
	return finish(p.Run())
}

// wrapInput 只包装非终端输入：bubbletea 靠 term.File 类型断言进入 raw mode。
func wrapInput(in io.Reader) io.Reader {
	if f, ok := in.(term.File); ok && term.IsTerminal(f.Fd()) {
		return in
	}
	return &eofReader{Reader: in}
}

// eofKey 是输入 EOF 时投递给 program 的按键：bubbletea 把 EOF 当作静默结束，program 会一直等。
const eofKey = 0x04 // ctrl+d

// eofReader 把输入 EOF 转成一个 eofKey 按键，按键按字节顺序在已有按键之后到达。
type eofReader struct {
	io.Reader
	pending bool // 待注入 eofKey
	done    bool
}

func (r *eofReader) Read(p []byte) (int, error) {
	switch {
	case r.done:
		return 0, io.EOF
	case r.pending:
		r.pending, r.done = false, true
		return copy(p, []byte{eofKey}), nil
	}
	n, err := r.Reader.Read(p)
	if !errors.Is(err, io.EOF) {
		return n, err
	}
	if n == len(p) { // 缓冲区已满，下一次读取注入
		r.pending = true
		return n, nil
	}
	r.done = true
	return n + copy(p[n:], []byte{eofKey}), nil
}

// finish 取最终 model；取消、EOF 与中断算取消，其他运行错误原样返回。
func finish(final tea.Model, err error) ([]int, error) {
	switch {
	case errors.Is(err, tea.ErrInterrupted), errors.Is(err, io.EOF):
		return nil, ErrCancelled
	case err != nil:
		return nil, err
	}
	m, ok := final.(model)
	if !ok || !m.done || m.cancelled {
		return nil, ErrCancelled
	}
	return m.picked(), nil
}

func (m model) toggleAll() model {
	all := m.selected() == m.selectable()
	for i, item := range m.items {
		if !item.Disabled {
			m.marked[i] = !all
		}
	}
	return m
}

// selectable 返回可勾选条目数。
func (m model) selectable() int {
	n := 0
	for _, item := range m.items {
		if !item.Disabled {
			n++
		}
	}
	return n
}

// rank 返回下标 index 及之前可勾选项的数量，至少 1。
func (m model) rank(index int) int {
	n := 0
	for i := range min(index+1, len(m.items)) {
		if !m.items[i].Disabled {
			n++
		}
	}
	return max(n, 1)
}

func (m model) selected() int { return len(m.picked()) }

func (m model) picked() []int {
	picked := make([]int, 0, len(m.items))
	for i, marked := range m.marked {
		if marked && !m.items[i].Disabled {
			picked = append(picked, i)
		}
	}
	return picked
}
