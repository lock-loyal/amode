package selector

import (
	"errors"
	"fmt"
	"io"

	tea "charm.land/bubbletea/v2"
)

// confirmModel 是一问一答的状态。
type confirmModel struct {
	prompt string
	answer bool
	done   bool
}

func (m confirmModel) Init() tea.Cmd { return nil }

func (m confirmModel) View() tea.View { return tea.NewView(clean(m.prompt)) }

func (m confirmModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done {
		return m, nil
	}
	press, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	m.answer = press.Code == 'y' || press.Code == 'Y'
	m.done = true
	return m, tea.Quit
}

// Confirm 显示 prompt 并读取一次按键：y/Y 为确认，其余键与 EOF 为否。
func Confirm(in io.Reader, out io.Writer, prompt string) (bool, error) {
	p := tea.NewProgram(confirmModel{prompt: prompt}, tea.WithInput(wrapInput(in)),
		tea.WithOutput(out), tea.WithWindowSize(fallbackWidth, fallbackHeight))
	final, err := p.Run()
	fmt.Fprintln(out)
	if errors.Is(err, tea.ErrInterrupted) || errors.Is(err, io.EOF) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	m, ok := final.(confirmModel)
	if !ok || !m.done {
		return false, nil
	}
	return m.answer, nil
}
