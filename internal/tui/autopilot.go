// Autopilot-Panel: gespeicherter Status, letzte Logzeilen, Start (bis HH:MM
// oder done, mit Repo), Stopp und Fortsetzen. Gelesen und geschrieben wird
// über das eigene heddle, nie direkt in die Ablage.
package tui

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

var untilPattern = regexp.MustCompile(`^([01]?\d|2[0-3]):[0-5]\d$`)

type autopilotStatus struct {
	State       string `json:"state"`
	Reason      string `json:"reason"`
	End         string `json:"end"`
	Repo        string `json:"repo"`
	LastAction  string `json:"last_action"`
	PausedSince string `json:"paused_since"`
	UpdatedAt   int64  `json:"updated_at"`
	PID         int    `json:"pid"`
}

type autopilotPanel struct {
	status      autopilotStatus
	statusKnown bool
	log         []string
	scroll      int
	loading     bool
	err         string
	loadedAt    time.Time

	repos       []string
	start       *autopilotStartForm
	confirmStop bool
}

type autopilotStartForm struct {
	until     textinput.Model
	repos     []string
	repoIndex int
	focus     int
}

type autopilotStatusMsg struct {
	status autopilotStatus
	err    error
}

type autopilotLogMsg struct {
	lines []string
	err   error
}

func (m *Model) openAutopilot() tea.Cmd {
	m.page = pageAutopilot
	m.detail = nil
	m.autopilot = &autopilotPanel{repos: m.teamRepos()}
	return m.loadAutopilotCmd()
}

func (m *Model) loadAutopilotCmd() tea.Cmd {
	if m.executor == nil {
		return nil
	}
	if m.autopilot == nil {
		m.autopilot = &autopilotPanel{}
	}
	m.autopilot.loading = true
	m.autopilot.loadedAt = m.now()
	return tea.Batch(m.autopilotStatusCmd(), m.autopilotLogCmd())
}

func (m *Model) autopilotStatusCmd() tea.Cmd {
	executor, ctx := m.executor, m.ctx
	return func() tea.Msg {
		result := executor.Run(ctx, Action{
			Args: []string{"autopilot", "status", "--json"}, Label: "Autopilot-Status lesen",
		})
		if !result.OK() {
			return autopilotStatusMsg{err: errors.New(result.Message())}
		}
		var status autopilotStatus
		if err := json.Unmarshal([]byte(result.Stdout), &status); err != nil {
			return autopilotStatusMsg{err: errors.New("Autopilot-Status ist kein gültiges JSON")}
		}
		return autopilotStatusMsg{status: status}
	}
}

func (m *Model) autopilotLogCmd() tea.Cmd {
	executor, ctx := m.executor, m.ctx
	return func() tea.Msg {
		result := executor.Run(ctx, Action{
			Args:  []string{"autopilot", "log", "--json", "--limit", "60"},
			Label: "Autopilot-Log lesen",
		})
		if !result.OK() {
			return autopilotLogMsg{err: errors.New(result.Message())}
		}
		var rows []struct {
			At   int64  `json:"at"`
			Line string `json:"line"`
		}
		if err := json.Unmarshal([]byte(result.Stdout), &rows); err != nil {
			return autopilotLogMsg{err: errors.New("Autopilot-Log ist kein gültiges JSON")}
		}
		lines := make([]string, 0, len(rows))
		for _, row := range rows {
			line := row.Line
			if row.At > 0 {
				line = time.UnixMilli(row.At).In(time.Local).Format("15:04") + " " + line
			}
			lines = append(lines, line)
		}
		return autopilotLogMsg{lines: lines}
	}
}

func (m *Model) handleAutopilotKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	panel := m.autopilot
	if panel == nil {
		m.page = m.tab
		return m, nil
	}
	if panel.start != nil {
		return m, m.updateAutopilotStart(msg)
	}
	if panel.confirmStop {
		switch msg.String() {
		case "esc", "ctrl+c":
			panel.confirmStop = false
		case "enter":
			panel.confirmStop = false
			return m, m.runAutopilot("stop")
		}
		return m, nil
	}
	switch {
	case key.Matches(msg, m.keys.Back):
		m.page = m.tab
		m.autopilot = nil
	case key.Matches(msg, m.keys.AutopilotStart):
		panel.start = m.newAutopilotStart()
	case key.Matches(msg, m.keys.AutopilotStop):
		panel.confirmStop = true
	case key.Matches(msg, m.keys.AutopilotResume):
		return m, m.runAutopilot("resume")
	case key.Matches(msg, m.keys.Down):
		panel.scroll++
	case key.Matches(msg, m.keys.Up):
		panel.scroll--
	case key.Matches(msg, m.keys.PageDown):
		panel.scroll += maxInt(1, m.bodyHeight()-10)
	case key.Matches(msg, m.keys.PageUp):
		panel.scroll -= maxInt(1, m.bodyHeight()-10)
	case key.Matches(msg, m.keys.Top):
		panel.scroll = 0
	case key.Matches(msg, m.keys.Bottom):
		panel.scroll = len(panel.log)
	}
	m.clampAutopilotScroll()
	return m, nil
}

func (m *Model) newAutopilotStart() *autopilotStartForm {
	until := textinput.New()
	until.Placeholder = "done oder HH:MM"
	until.CharLimit = 20
	until.Width = 16
	until.SetValue("done")
	until.Focus()
	return &autopilotStartForm{
		until: until,
		repos: m.teamRepos(),
	}
}

func (form *autopilotStartForm) repo() string {
	if form.repoIndex >= 0 && form.repoIndex < len(form.repos) {
		return form.repos[form.repoIndex]
	}
	return ""
}

func (m *Model) updateAutopilotStart(msg tea.KeyMsg) tea.Cmd {
	panel := m.autopilot
	if panel == nil || panel.start == nil {
		return nil
	}
	form := panel.start
	switch msg.String() {
	case "esc", "ctrl+c":
		panel.start = nil
		return nil
	case "tab", "shift+tab":
		form.focus = (form.focus + 1) % 2
		if form.focus == 0 {
			form.until.Focus()
		} else {
			form.until.Blur()
		}
		return nil
	case "enter":
		until := strings.TrimSpace(form.until.Value())
		if until == "" {
			until = "done"
		}
		if until != "done" && !untilPattern.MatchString(until) {
			m.setToast("Ende muss done oder HH:MM sein", true)
			return nil
		}
		repo := form.repo()
		panel.start = nil
		return m.startAutopilot(until, repo)
	}
	if form.focus == 1 {
		switch msg.String() {
		case "left", "h":
			if len(form.repos) > 0 {
				form.repoIndex = (form.repoIndex - 1 + len(form.repos)) % len(form.repos)
			}
		case "right", "l":
			if len(form.repos) > 0 {
				form.repoIndex = (form.repoIndex + 1) % len(form.repos)
			}
		}
		return nil
	}
	var cmd tea.Cmd
	form.until, cmd = form.until.Update(msg)
	return cmd
}

func (m *Model) startAutopilot(until, repo string) tea.Cmd {
	args := []string{"autopilot", "start"}
	if until != "" && until != "done" {
		args = append(args, "--until", until)
	}
	if strings.TrimSpace(repo) != "" {
		args = append(args, "--repo", repo)
	}
	return m.startAction(Action{Args: args, Label: "Autopilot starten"})
}

func (m *Model) runAutopilot(kind string) tea.Cmd {
	return m.startAction(Action{Args: []string{"autopilot", kind}, Label: "Autopilot " + kind})
}

func (m *Model) clampAutopilotScroll() {
	if m.autopilot == nil {
		return
	}
	maximum := len(m.autopilot.log) - maxInt(1, m.bodyHeight()-10)
	if maximum < 0 {
		maximum = 0
	}
	m.autopilot.scroll = clampInt(m.autopilot.scroll, 0, maximum)
}

func (m *Model) autopilotView(height int) string {
	panel := m.autopilot
	if panel == nil {
		return m.emptyView(height, "Autopilot ist nicht geladen.")
	}
	lines := []string{
		m.theme.Accented().Bold(true).Render("Autopilot") + "  " +
			m.theme.Dim().Render("S starten · E stoppen · u fortsetzen · r neu laden · esc zurück"),
		"",
	}
	state := "kein Status (nicht gestartet)"
	if panel.statusKnown && panel.status.State != "" {
		state = panel.status.State
	}
	stateStyle := m.theme.Base()
	if panelsState(panel) == "running" {
		stateStyle = m.theme.Good().Bold(true)
	}
	if panelsState(panel) == "paused" {
		stateStyle = m.theme.Warn().Bold(true)
	}
	lines = append(lines, m.theme.Dim().Render("Zustand   ")+stateStyle.Render(state))
	end := panel.status.End
	if end == "" {
		end = "—"
	}
	lines = append(lines, m.theme.Dim().Render("Ende      ")+m.theme.Base().Render(end))
	repo := "—"
	if panel.status.Repo != "" {
		repo = shortPath(panel.status.Repo)
	}
	lines = append(lines, m.theme.Dim().Render("Repo      ")+m.theme.Base().Render(repo))
	if panel.status.LastAction != "" {
		lines = append(lines, m.theme.Dim().Render("Zuletzt   ")+
			m.theme.Base().Render(truncate(panel.status.LastAction, maxInt(10, m.width-12))))
	}
	if panel.status.Reason != "" {
		lines = append(lines, m.theme.Warn().Render("Grund     "+
			truncate(panel.status.Reason, maxInt(10, m.width-12))))
	}
	if panel.loading {
		lines = append(lines, m.theme.Dim().Render("lädt …"))
	}
	if panel.err != "" {
		lines = append(lines, m.theme.Bad().Render(truncate(panel.err, m.width)))
	}

	if panel.start != nil {
		lines = append(lines, "", m.theme.Accented().Bold(true).Render("Starten"), "")
		untilFocus := m.theme.Dim()
		untilMarker := "  "
		if panel.start.focus == 0 {
			untilFocus = m.theme.Accented()
			untilMarker = "▸ "
		}
		lines = append(lines, untilMarker+untilFocus.Render(pad("Ende", 10))+
			panel.start.until.View()+m.theme.Dim().Render("  done oder HH:MM"))
		repoForm := panel.start.repo()
		repoText := m.theme.Base().Render("(Standard des Befehls)")
		if repoForm != "" {
			repoText = m.theme.Base().Render(truncate(shortPath(repoForm), maxInt(8, m.width-20)))
		}
		repoMarker := "  "
		repoStyle := m.theme.Dim()
		if panel.start.focus == 1 {
			repoMarker = "▸ "
			repoStyle = m.theme.Accented()
		}
		lines = append(lines, repoMarker+repoStyle.Render(pad("Repo", 10))+repoText+
			m.theme.Dim().Render("  h/l wechselt"))
		lines = append(lines, "", m.theme.Dim().Render("enter startet · esc zurück"))
		return frame(strings.Join(lines, "\n"), height)
	}
	if panel.confirmStop {
		lines = append(lines, "", m.theme.Bad().Bold(true).Render("Autopilot beenden?"),
			m.theme.Dim().Render("enter bestätigt · esc bricht ab"))
	}

	lines = append(lines, "", m.theme.Accented().Bold(true).Render("Log")+"  "+
		m.theme.Dim().Render("j/k blättert · neueste 60 Zeilen"))
	start := clampInt(panel.scroll, 0, maxInt(0, len(panel.log)-1))
	if len(panel.log) == 0 {
		lines = append(lines, m.theme.Dim().Render("  Noch keine Logzeilen."))
		return frame(strings.Join(lines, "\n"), height)
	}
	for index := start; index < len(panel.log) && len(lines) < height; index++ {
		line := truncate(panel.log[index], maxInt(8, m.width))
		if index == len(panel.log)-1 {
			line = m.theme.Base().Render(line)
		} else {
			line = m.theme.Dim().Render(line)
		}
		lines = append(lines, line)
	}
	return frame(strings.Join(lines, "\n"), height)
}

func panelsState(panel *autopilotPanel) string {
	if panel == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(panel.status.State))
}
