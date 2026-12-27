package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var (
	styleOK    = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	styleWarn  = lipgloss.NewStyle().Foreground(lipgloss.Color("214"))
	styleErr   = lipgloss.NewStyle().Foreground(lipgloss.Color("203"))
	styleDim   = lipgloss.NewStyle().Foreground(lipgloss.Color("244"))
	styleName  = lipgloss.NewStyle().Bold(true)
	styleSel   = lipgloss.NewStyle().Foreground(lipgloss.Color("212")).Bold(true)
	styleTitle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("81"))
)

func badge(st string) string {
	switch st {
	case "loaded":
		return styleOK.Render("●")
	case "loading":
		return styleWarn.Render("◐")
	case "failed":
		return styleErr.Render("✗")
	default:
		return styleDim.Render("○")
	}
}

type pickModel struct {
	presets []preset
	status  map[string]modelStatus
	cursor  int
	loading string    // model being loaded
	since   time.Time // when loading started
	msg     string    // transient status line
	ready   string    // set when a model finished loading
	err     error
}

type tickMsg time.Time
type statusMsg map[string]modelStatus
type loadedMsg struct {
	name string
	err  error
}
type actionMsg struct{ text string }

func tick() tea.Cmd {
	return tea.Tick(400*time.Millisecond, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func fetchStatus() tea.Msg {
	m, err := listModels()
	if err != nil {
		return statusMsg(nil)
	}
	return statusMsg(m)
}

func (m pickModel) Init() tea.Cmd { return tea.Batch(fetchStatus, tick()) }

func (m pickModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q", "esc":
			return m, tea.Quit
		case "up", "k":
			if m.cursor > 0 {
				m.cursor--
			}
		case "down", "j":
			if m.cursor < len(m.presets)-1 {
				m.cursor++
			}
		case "enter", " ":
			if m.loading != "" {
				break
			}
			name := m.presets[m.cursor].Name
			if statusOf(m.status, name) == "loaded" {
				m.ready = name
				return m, tea.Quit
			}
			m.loading, m.since, m.msg = name, time.Now(), ""
			return m, func() tea.Msg {
				if err := loadModel(name); err != nil {
					return loadedMsg{name, err}
				}
				return loadedMsg{name, waitLoaded(name, nil)}
			}
		case "d":
			name := m.presets[m.cursor].Name
			return m, func() tea.Msg {
				if err := post("/models/unload", name); err != nil {
					return actionMsg{err.Error()}
				}
				return actionMsg{name + " descargado"}
			}
		case "D":
			return m, func() tea.Msg {
				if err := unloadOthers(""); err != nil {
					return actionMsg{err.Error()}
				}
				return actionMsg{"todos los modelos descargados"}
			}
		}
	case tickMsg:
		return m, tea.Batch(fetchStatus, tick())
	case statusMsg:
		if msg != nil {
			m.status = msg
		}
	case actionMsg:
		m.msg = msg.text
	case loadedMsg:
		m.loading = ""
		if msg.err != nil {
			m.err = msg.err
			return m, tea.Quit
		}
		m.ready = msg.name
		return m, tea.Quit
	}
	return m, nil
}

func (m pickModel) View() string {
	if m.ready != "" || m.err != nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(styleTitle.Render("llm") + styleDim.Render("  ·  modelos locales en "+baseURL) + "\n\n")
	w := 0
	for _, p := range m.presets {
		w = max(w, len(p.Name))
	}
	for i, p := range m.presets {
		st := statusOf(m.status, p.Name)
		if p.Name == m.loading {
			st = "loading"
		}
		cur, name := "  ", fmt.Sprintf("%-*s", w, p.Name)
		if i == m.cursor {
			cur, name = styleSel.Render("› "), styleSel.Render(name)
		}
		extra := ""
		if p.Name == m.loading {
			extra = styleWarn.Render(fmt.Sprintf(" cargando… %ds", int(time.Since(m.since).Seconds())))
		} else if st == "loaded" {
			extra = styleOK.Render(" activo")
		}
		fmt.Fprintf(&b, "%s%s %s%s  %s\n", cur, badge(st), name, extra, styleDim.Render(p.Desc))
	}
	b.WriteString("\n")
	if m.msg != "" {
		b.WriteString(m.msg + "\n")
	}
	b.WriteString(styleDim.Render("↑/↓ mover · enter cargar · d descargar · D descargar todo · q salir") + "\n")
	return b.String()
}

func runPicker() error {
	ps, err := readPresets()
	if err != nil {
		return err
	}
	if len(ps) == 0 {
		return fmt.Errorf("no hay presets en %s", presetPath)
	}
	if err := ensureService(false); err != nil {
		return err
	}
	start := pickModel{presets: ps}
	if st, err := listModels(); err == nil {
		start.status = st
		for i, p := range ps { // start on the active model, if any
			if statusOf(st, p.Name) == "loaded" {
				start.cursor = i
			}
		}
	}
	res, err := tea.NewProgram(start).Run()
	if err != nil {
		return err
	}
	fm := res.(pickModel)
	if fm.err != nil {
		return fm.err
	}
	if fm.ready != "" {
		printReady(fm.ready)
	}
	return nil
}
