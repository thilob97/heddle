// Neues Ticket: Satz, Vorlage oder GitHub-Issue, Repo aus den Teams und die
// Weckwahl. Der Aufruf geht wie jeder Schreibweg an das eigene heddle.
package tui

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type issueChoice struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

const (
	ticketFormSentence = iota
	ticketFormTemplate
	ticketFormIssue
)

const (
	ticketFocusSentence = iota
	ticketFocusExtra
	ticketFocusRepo
	ticketFocusWake
)

type ticketForm struct {
	mode      int
	focus     int
	sentence  textinput.Model
	extra     textinput.Model
	repoIndex int
	repos     []string
	wake      bool

	templates []string
	issues    []issueChoice
	readErr   string
	loadedFor string
}

type templatesMsg struct {
	names []string
	err   error
}

type issuesMsg struct {
	repo  string
	items []issueChoice
	err   error
}

func (m *Model) teamRepos() []string {
	seen := map[string]bool{}
	repos := make([]string, 0, 8)
	for _, team := range m.snapshot.Index.Teams {
		for _, repo := range team.Repos {
			repo = strings.TrimSpace(repo)
			if repo != "" && !seen[repo] {
				seen[repo] = true
				repos = append(repos, repo)
			}
		}
	}
	if len(repos) == 0 {
		for _, repo := range m.snapshot.Index.Values().Repos {
			if !seen[repo] {
				seen[repo] = true
				repos = append(repos, repo)
			}
		}
	}
	return repos
}

func (m *Model) openNewTicket() tea.Cmd {
	form := &ticketForm{
		mode:  ticketFormSentence,
		focus: ticketFocusSentence,
		repos: m.teamRepos(),
		wake:  true,
	}
	form.sentence = m.formInput("Was soll geschehen? Ein Satz.")
	form.extra = m.formInput("bug, feature …")
	form.sentence.Focus()
	m.newTicket = form
	return m.loadTemplatesCmd()
}

func (m *Model) formInput(placeholder string) textinput.Model {
	input := textinput.New()
	input.Prompt = ""
	input.Placeholder = placeholder
	input.CharLimit = 4000
	input.Width = maxInt(20, m.width-18)
	return input
}

func (m *Model) loadTemplatesCmd() tea.Cmd {
	executor, ctx := m.executor, m.ctx
	if executor == nil {
		return nil
	}
	return func() tea.Msg {
		result := executor.Run(ctx, Action{Args: []string{"template", "list", "--json"}, Label: "Vorlagen lesen"})
		if !result.OK() {
			return templatesMsg{err: errors.New(result.Message())}
		}
		var rows []struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal([]byte(result.Stdout), &rows); err != nil {
			return templatesMsg{err: errors.New("Vorlagenliste ist kein gültiges JSON")}
		}
		names := make([]string, 0, len(rows))
		for _, row := range rows {
			if name := strings.TrimSpace(row.Name); name != "" {
				names = append(names, name)
			}
		}
		return templatesMsg{names: names}
	}
}

func (m *Model) loadIssuesCmd(repo string) tea.Cmd {
	executor, ctx := m.executor, m.ctx
	if executor == nil || strings.TrimSpace(repo) == "" {
		return nil
	}
	return func() tea.Msg {
		result := executor.Run(ctx, Action{
			Args:  []string{"issue", "list", "--repo", repo, "--json"},
			Label: "Issues lesen",
		})
		if !result.OK() {
			return issuesMsg{repo: repo, err: errors.New(result.Message())}
		}
		var items []issueChoice
		if err := json.Unmarshal([]byte(result.Stdout), &items); err != nil {
			return issuesMsg{repo: repo, err: errors.New("Issueliste ist kein gültiges JSON")}
		}
		return issuesMsg{repo: repo, items: items}
	}
}

func (f *ticketForm) repo() string {
	if f.repoIndex >= 0 && f.repoIndex < len(f.repos) {
		return f.repos[f.repoIndex]
	}
	return ""
}

func (f *ticketForm) extraVisible() bool {
	return f.mode == ticketFormTemplate || f.mode == ticketFormIssue
}

func (f *ticketForm) focusable() []int {
	focuses := make([]int, 0, 4)
	if f.mode != ticketFormIssue {
		focuses = append(focuses, ticketFocusSentence)
	}
	if f.extraVisible() {
		focuses = append(focuses, ticketFocusExtra)
	}
	return append(focuses, ticketFocusRepo, ticketFocusWake)
}

func (f *ticketForm) moveFocus(delta int) {
	focuses := f.focusable()
	position := 0
	for index, focus := range focuses {
		if focus == f.focus {
			position = index
		}
	}
	position = (position + delta + len(focuses)) % len(focuses)
	f.focus = focuses[position]
	f.applyFocus()
}

func (f *ticketForm) cycleMode() {
	f.mode = (f.mode + 1) % 3
	f.refreshPlaceholder()
	if !f.extraVisible() && f.focus == ticketFocusExtra {
		f.focus = ticketFocusSentence
	}
	if f.mode == ticketFormIssue && f.focus == ticketFocusSentence {
		f.focus = ticketFocusExtra
	}
	f.applyFocus()
}

// applyFocus setzt den Cursor auf das sichtbare Feld.
func (f *ticketForm) applyFocus() {
	f.sentence.Blur()
	f.extra.Blur()
	switch f.focus {
	case ticketFocusSentence:
		f.sentence.Focus()
	case ticketFocusExtra:
		f.extra.Focus()
	}
}

func (f *ticketForm) refreshPlaceholder() {
	if f.mode == ticketFormIssue {
		f.extra.Placeholder = "Issue-Nummer, z. B. 42"
		return
	}
	f.extra.Placeholder = "bug, feature …"
}

func (f *ticketForm) extraLabel() string {
	if f.mode == ticketFormIssue {
		return "Issue"
	}
	return "Vorlage"
}

func (m *Model) updateNewTicket(msg tea.KeyMsg) tea.Cmd {
	form := m.newTicket
	if form == nil {
		return nil
	}
	switch msg.String() {
	case "esc", "ctrl+c":
		m.newTicket = nil
		return nil
	case "enter":
		return m.submitNewTicket()
	case "tab":
		form.moveFocus(1)
		return nil
	case "shift+tab":
		form.moveFocus(-1)
		return nil
	case "ctrl+t":
		form.cycleMode()
		if form.mode == ticketFormIssue {
			return m.loadIssuesForForm()
		}
		return nil
	case "ctrl+r":
		if form.mode == ticketFormIssue {
			return m.loadIssuesForForm()
		}
		return m.loadTemplatesCmd()
	}
	switch form.focus {
	case ticketFocusRepo:
		switch msg.String() {
		case "left", "h":
			if len(form.repos) > 0 {
				form.repoIndex = (form.repoIndex - 1 + len(form.repos)) % len(form.repos)
				form.loadedFor = ""
				if form.mode == ticketFormIssue {
					return m.loadIssuesForForm()
				}
			}
		case "right", "l":
			if len(form.repos) > 0 {
				form.repoIndex = (form.repoIndex + 1) % len(form.repos)
				form.loadedFor = ""
				if form.mode == ticketFormIssue {
					return m.loadIssuesForForm()
				}
			}
		}
		return nil
	case ticketFocusWake:
		if msg.String() == " " {
			form.wake = !form.wake
		}
		return nil
	}
	var cmd tea.Cmd
	if form.focus == ticketFocusExtra {
		form.extra, cmd = form.extra.Update(msg)
		return cmd
	}
	form.sentence, cmd = form.sentence.Update(msg)
	return cmd
}

func (m *Model) loadIssuesForForm() tea.Cmd {
	if m.newTicket == nil {
		return nil
	}
	repo := m.newTicket.repo()
	if repo == "" || m.newTicket.loadedFor == repo {
		return nil
	}
	m.newTicket.loadedFor = repo
	return m.loadIssuesCmd(repo)
}

func (m *Model) submitNewTicket() tea.Cmd {
	form := m.newTicket
	if form == nil {
		return nil
	}
	sentence := strings.TrimSpace(form.sentence.Value())
	extra := strings.TrimSpace(form.extra.Value())
	args := []string{"new"}
	tail := []string{}
	switch form.mode {
	case ticketFormIssue:
		number, err := strconv.Atoi(extra)
		if err != nil || number <= 0 {
			m.setToast("Issue-Nummer fehlt oder ist keine positive Zahl", true)
			return nil
		}
		args = append(args, "--issue", extra)
	case ticketFormTemplate:
		if extra == "" {
			m.setToast("Vorlagename fehlt", true)
			return nil
		}
		args = append(args, "--template", extra)
		if sentence == "" {
			m.setToast("Der Satz für das Ticket ist leer", true)
			return nil
		}
		tail = []string{sentence}
	default:
		if sentence == "" {
			m.setToast("Der Satz für das Ticket ist leer", true)
			return nil
		}
		tail = []string{sentence}
	}
	if repo := form.repo(); repo != "" {
		args = append(args, "--repo", repo)
	}
	if !form.wake {
		args = append(args, "--no-wake")
	}
	m.newTicket = nil
	return m.startAction(Action{Args: args, Tail: tail, UseActor: true, Label: "Ticket anlegen"})
}

func (m *Model) newTicketView(height int) string {
	form := m.newTicket
	if form == nil {
		return ""
	}
	lines := []string{
		m.theme.Accented().Bold(true).Render("Neues Ticket") + "  " +
			m.theme.Dim().Render("enter anlegen · esc abbrechen"),
		"",
	}

	modes := []string{"Satz", "Vorlage", "Issue"}
	typeRow := m.theme.Dim().Render("Typ       ")
	for index, label := range modes {
		if index == form.mode {
			typeRow += m.theme.Accented().Bold(true).Render("["+label+"]") + " "
		} else {
			typeRow += m.theme.Dim().Render(" "+label+" ") + " "
		}
	}
	typeRow += m.theme.Dim().Render("  ctrl+t wechselt")
	lines = append(lines, typeRow, "")

	field := func(label string, focus bool, body string, suffix string) string {
		style := m.theme.Dim()
		marker := "  "
		if focus {
			style = m.theme.Accented()
			marker = "▸ "
		}
		row := marker + style.Render(pad(label, 10)) + body
		if suffix != "" {
			row += m.theme.Dim().Render("  " + truncate(suffix, maxInt(8, m.width-textWidth(row)-4)))
		}
		return truncateStyled(row, m.width)
	}

	if form.mode != ticketFormIssue {
		lines = append(lines, field("Satz", form.focus == ticketFocusSentence,
			form.sentence.View(), ""))
	}
	if form.extraVisible() {
		suffix := ""
		switch form.mode {
		case ticketFormTemplate:
			if len(form.templates) > 0 {
				suffix = "bekannt: " + strings.Join(form.templates, ", ")
			}
		case ticketFormIssue:
			if len(form.issues) > 0 {
				suffix = m.issueSummary(form.issues)
			}
		}
		lines = append(lines, field(form.extraLabel(), form.focus == ticketFocusExtra,
			form.extra.View(), suffix))
	}
	repo := form.repo()
	repoText := m.theme.Base().Render("(Standard des Befehls)")
	if repo != "" {
		repoText = m.theme.Base().Render(truncate(shortPath(repo), maxInt(8, m.width-18)))
		if len(form.repos) > 1 {
			repoText += m.theme.Dim().Render("  " + itoa(form.repoIndex+1) + "/" + itoa(len(form.repos)))
		}
	}
	lines = append(lines, field("Repo", form.focus == ticketFocusRepo, repoText, "h/l wechselt"))

	check := m.theme.Dim().Render("[ ]")
	if form.wake {
		check = m.theme.Good().Render("[x]")
	}
	wakeStyle := m.theme.Base()
	marker := "  "
	if form.focus == ticketFocusWake {
		marker = "▸ "
		wakeStyle = m.theme.Accented()
	}
	lines = append(lines, marker+wakeStyle.Render(pad("Wecken", 10))+check+
		m.theme.Base().Render(" Orchestrator wecken")+m.theme.Dim().Render("  Leertaste"))

	if form.readErr != "" {
		lines = append(lines, "", m.theme.Warn().Render(truncate(form.readErr, m.width)))
	}
	if form.mode == ticketFormIssue && len(form.issues) > 0 {
		lines = append(lines, "", m.theme.Dim().Render("Issues in "+shortPath(repo)+":"))
		for index, issue := range form.issues {
			if index >= 5 || len(lines) >= height-2 {
				break
			}
			lines = append(lines, m.theme.Base().Render("  #"+itoa(issue.Number)+" ")+
				m.theme.Dim().Render(truncate(issue.Title, maxInt(8, m.width-12))))
		}
	}
	lines = append(lines, "", m.theme.Dim().Render(
		"tab Feld · ctrl+t Typ · ctrl+r Liste neu laden · enter anlegen · esc abbrechen"))
	return frame(strings.Join(lines, "\n"), height)
}

func (m *Model) issueSummary(issues []issueChoice) string {
	parts := make([]string, 0, 3)
	for index, issue := range issues {
		if index >= 3 {
			break
		}
		parts = append(parts, "#"+itoa(issue.Number))
	}
	if len(issues) > 3 {
		parts = append(parts, "…")
	}
	return strings.Join(parts, " ")
}
