// Wurzelmodell der Terminal-Oberfläche: Ansichten, Tastatur, Laden und
// Statuszeile. Alle Zustandsübergänge laufen durch Update, damit sie ohne
// Terminal prüfbar sind.
package tui

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// page benennt die sichtbare Seite.
type page int

const (
	pageInbox page = iota
	pageTickets
	pageBoard
	pageDetail
	pageAutopilot
)

// Options bestimmt Quellen, Zeitverhalten und Ein-/Ausgabe.
type Options struct {
	Source       Source
	Executor     Executor
	Theme        *Theme
	PollInterval time.Duration
	Now          func() time.Time
	In           io.Reader
	Out          io.Writer
	Context      context.Context
}

// Toast ist eine kurze Rückmeldung über der Statuszeile.
type Toast struct {
	Text    string
	Err     bool
	Expires time.Time
}

// Busy beschreibt eine laufende Aktion.
type Busy struct {
	Action  Action
	Started time.Time
}

// detailState hält das geöffnete Ticket, die Zusatzdaten (Ereignisse,
// Subagenten, Änderungen) und den Zeilenpuffer.
type detailState struct {
	ID      string
	Ticket  *TicketDetail
	Err     error
	Loading bool
	Scroll  int

	Extras        *DetailExtras
	ExtrasLoading bool
	ExtrasErr     error

	// Viewed merkt sich die angesehenen Diff-Dateien (Abnahme-Gate).
	Viewed map[string]bool

	cacheWidth int
	cacheKey   string
	lines      []string
}

// composer ist die Kommentareingabe.
type composer struct {
	input textinput.Model
}

// searchPrompt ist die Sucheingabe.
type searchPrompt struct {
	input textinput.Model
}

// Model ist das Bubble-Tea-Modell.
type Model struct {
	source   Source
	executor Executor
	keys     KeyMap
	theme    Theme
	ctx      context.Context
	now      func() time.Time

	width, height int
	ready         bool

	page page
	tab  page

	snapshot Snapshot
	rev      int64
	loading  bool
	loadErr  error

	pollInterval time.Duration
	revPolling   bool
	revErr       error

	inboxCursor  int
	ticketCursor int
	boardColumn  int
	boardCursor  [6]int

	filter       Filter
	filterOpen   bool
	filterCursor int
	searchOpen   bool
	search       searchPrompt

	helpOpen     bool
	helpScroll   int
	composer     *composer
	overlay      *detailOverlay
	detail       *detailState
	busy         *Busy
	spinner      spinner.Model
	toast        *Toast
	newTicket    *ticketForm
	autopilot    *autopilotPanel
	palette      *paletteState
	pager        *pagerState
	pagerPending *pagerState
	quitting     bool
}

// NewModel baut das Wurzelmodell.
func NewModel(opts Options) *Model {
	theme := ThemeFromEnv()
	if opts.Theme != nil {
		theme = *opts.Theme
	}
	interval := opts.PollInterval
	if interval <= 0 {
		interval = time.Second
	}
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	m := &Model{
		source:       opts.Source,
		executor:     opts.Executor,
		keys:         DefaultKeyMap(),
		theme:        theme,
		ctx:          ctx,
		now:          nowFn,
		width:        80,
		height:       24,
		page:         pageInbox,
		tab:          pageInbox,
		pollInterval: interval,
		spinner: spinner.New(
			spinner.WithSpinner(spinner.MiniDot),
			spinner.WithStyle(theme.Accented()),
		),
	}
	return m
}

// Run startet die Oberfläche, bis der Mensch sie beendet.
func Run(opts Options) error {
	if opts.Source == nil {
		return errors.New("TUI ohne Datenquelle")
	}
	model := NewModel(opts)
	options := []tea.ProgramOption{
		tea.WithContext(model.ctx),
		tea.WithAltScreen(),
	}
	if opts.In != nil {
		options = append(options, tea.WithInput(opts.In))
	}
	if opts.Out != nil {
		options = append(options, tea.WithOutput(opts.Out))
	}
	_, err := tea.NewProgram(model, options...).Run()
	return err
}

// Init lädt den ersten Stand und startet Abfrage und Spinner.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(m.loadIndexCmd(), m.pollTickCmd(), m.spinner.Tick)
}

func (m *Model) loadIndexCmd() tea.Cmd {
	if m.source == nil {
		return nil
	}
	m.loading = true
	source, ctx := m.source, m.ctx
	return func() tea.Msg {
		snapshot, err := source.Load(ctx)
		return indexLoadedMsg{snapshot: snapshot, err: err}
	}
}

func (m *Model) pollTickCmd() tea.Cmd {
	interval := m.pollInterval
	return tea.Tick(interval, func(time.Time) tea.Msg { return pollTickMsg{} })
}

func (m *Model) revCmd() tea.Cmd {
	source, ctx := m.source, m.ctx
	return func() tea.Msg {
		rev, err := source.Rev(ctx)
		return revMsg{rev: rev, err: err}
	}
}

func (m *Model) loadTicketCmd(id string) tea.Cmd {
	source, ctx := m.source, m.ctx
	return func() tea.Msg {
		ticket, err := source.LoadTicket(ctx, id)
		return ticketLoadedMsg{id: id, ticket: ticket, err: err}
	}
}

// Update verarbeitet Nachrichten und Tasten.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if cmd, handled := m.handleFlowMsg(msg); handled {
		return m, cmd
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.width < 40 {
			m.width = 40
		}
		if m.height < 12 {
			m.height = 12
		}
		m.ready = true
		return m, nil

	case pollTickMsg:
		if m.toast != nil && m.now().After(m.toast.Expires) {
			m.toast = nil
		}
		if m.source == nil {
			return m, nil
		}
		m.revPolling = true
		cmds := []tea.Cmd{m.revCmd(), m.pollTickCmd()}
		if m.page == pageAutopilot && m.autopilot != nil && m.autopilot.start == nil &&
			m.now().Sub(m.autopilot.loadedAt) >= 3*time.Second {
			cmds = append(cmds, m.loadAutopilotCmd())
		}
		return m, tea.Batch(cmds...)

	case revMsg:
		m.revPolling = false
		if msg.err != nil {
			m.revErr = msg.err
			return m, nil
		}
		m.revErr = nil
		if msg.rev != m.snapshot.Rev && !m.loading {
			return m, m.loadIndexCmd()
		}
		return m, nil

	case indexLoadedMsg:
		m.loading = false
		if msg.err != nil {
			m.loadErr = msg.err
			return m, nil
		}
		m.loadErr = nil
		m.snapshot = msg.snapshot
		m.rev = msg.snapshot.Rev
		SortTickets(m.snapshot.Index.Tickets)
		m.clampCursors()
		if m.page == pageDetail && m.detail != nil && !m.detail.Loading {
			return m, m.detailLoadCmds()
		}
		return m, nil

	case ticketLoadedMsg:
		if m.detail == nil || msg.id != m.detail.ID {
			return m, nil
		}
		m.detail.Loading = false
		m.detail.Err = msg.err
		m.detail.Ticket = msg.ticket
		m.detail.cacheKey = ""
		if msg.err != nil && !errors.Is(msg.err, ErrTicketNotFound) {
			m.detail.Err = msg.err
		}
		return m, nil

	case extrasLoadedMsg:
		if m.detail == nil || msg.id != m.detail.ID {
			return m, nil
		}
		m.detail.ExtrasLoading = false
		m.detail.ExtrasErr = msg.err
		if msg.err == nil && msg.extras != nil {
			m.detail.Extras = msg.extras
			if m.detail.Viewed == nil {
				m.detail.Viewed = map[string]bool{}
			}
		}
		m.detail.cacheKey = ""
		return m, nil

	case diffFileMsg:
		if m.detail == nil || msg.id != m.detail.ID {
			return m, nil
		}
		if m.overlay != nil && m.overlay.kind == overlayDiffFile && m.overlay.path == msg.path {
			m.overlay.loading = false
			m.overlay.err = msg.err
			m.overlay.text = msg.text
			m.overlay.scroll = 0
		}
		if msg.err == nil && m.overlay != nil &&
			m.overlay.kind == overlayDiffFile && m.overlay.path == msg.path {
			m.markChangeViewed(msg.path)
		}
		return m, nil

	case openDoneMsg:
		if msg.err != nil {
			m.setToast("Öffnen fehlgeschlagen: "+msg.err.Error(), true)
			return m, nil
		}
		m.setToast("Geöffnet: "+shortPath(msg.path), false)
		return m, nil

	case actionDoneMsg:
		m.busy = nil
		m.setToast(msg.result.Message(), !msg.result.OK())
		if msg.result.OK() {
			cmds := []tea.Cmd{m.loadIndexCmd()}
			if m.page == pageDetail && m.detail != nil {
				m.detail.Loading = true
				cmds = append(cmds, m.loadTicketCmd(m.detail.ID), m.loadExtrasCmd(m.detail.ID))
			}
			return m, tea.Batch(cmds...)
		}
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		if m.busy != nil {
			return m, cmd
		}
		return m, nil

	case tea.KeyMsg:
		if cmd, handled := m.handleOverlayKeys(msg); handled {
			return m, cmd
		}
		return m.handleKey(msg)

	case tea.QuitMsg:
		return m, tea.Quit
	}

	// Cursor-Blinken und andere Eingabenachrichten gehören der offenen Eingabe.
	if m.overlay != nil {
		if !m.overlay.inputActive() {
			return m, nil
		}
		var cmd tea.Cmd
		m.overlay.input, cmd = m.overlay.input.Update(msg)
		return m, cmd
	}
	if m.composer != nil {
		var cmd tea.Cmd
		m.composer.input, cmd = m.composer.input.Update(msg)
		return m, cmd
	}
	if m.searchOpen {
		var cmd tea.Cmd
		m.search.input, cmd = m.search.input.Update(msg)
		return m, cmd
	}
	return m, nil
}

// handleOverlayKeys bedient Hilfe, Filter, Suche und Kommentar vor allem
// anderen. handled=false heißt: die Taste gehört der Ansicht.
func (m *Model) handleOverlayKeys(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch {
	case m.pager != nil:
		return m.updatePager(msg), true
	case m.palette != nil:
		return m.updatePalette(msg), true
	case m.newTicket != nil:
		return m.updateNewTicket(msg), true
	}
	if m.overlay != nil {
		return m.updateDetailOverlay(msg), true
	}
	switch {
	case m.composer != nil:
		return m.updateComposer(msg), true
	case m.searchOpen:
		return m.updateSearch(msg), true
	case m.filterOpen:
		return m.updateFilter(msg), true
	case m.helpOpen:
		switch {
		case key.Matches(msg, m.keys.Quit):
			m.quitting = true
			return tea.Quit, true
		case key.Matches(msg, m.keys.Back), key.Matches(msg, m.keys.Help):
			m.helpOpen = false
			return nil, true
		case key.Matches(msg, m.keys.Down):
			m.helpScroll++
		case key.Matches(msg, m.keys.Up):
			if m.helpScroll > 0 {
				m.helpScroll--
			}
		case key.Matches(msg, m.keys.PageDown):
			m.helpScroll += m.bodyHeight()
		case key.Matches(msg, m.keys.PageUp):
			m.helpScroll -= m.bodyHeight()
		case key.Matches(msg, m.keys.Top):
			m.helpScroll = 0
		case key.Matches(msg, m.keys.Bottom):
			m.helpScroll = len(m.helpLines())
		}
		m.clampHelpScroll()
		return nil, true
	}
	return nil, false
}

func (m *Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if key.Matches(msg, m.keys.Quit) {
		m.quitting = true
		return m, tea.Quit
	}
	if key.Matches(msg, m.keys.Help) {
		m.helpOpen = true
		m.helpScroll = 0
		return m, nil
	}
	if key.Matches(msg, m.keys.Palette) {
		m.openPalette()
		return m, nil
	}
	if key.Matches(msg, m.keys.NextTab) {
		m.switchTab(1)
		return m, nil
	}
	if key.Matches(msg, m.keys.PrevTab) {
		m.switchTab(-1)
		return m, nil
	}
	if key.Matches(msg, m.keys.Inbox) {
		m.setTab(pageInbox)
		return m, nil
	}
	if key.Matches(msg, m.keys.Tickets) {
		m.setTab(pageTickets)
		return m, nil
	}
	if key.Matches(msg, m.keys.Board) {
		m.setTab(pageBoard)
		return m, nil
	}
	if key.Matches(msg, m.keys.Refresh) {
		cmds := []tea.Cmd{m.loadIndexCmd()}
		if m.page == pageAutopilot {
			cmds = append(cmds, m.loadAutopilotCmd())
		}
		if m.page == pageDetail && m.detail != nil {
			m.detail.Loading = true
			cmds = append(cmds, m.loadTicketCmd(m.detail.ID), m.loadExtrasCmd(m.detail.ID))
		}
		return m, tea.Batch(cmds...)
	}
	if m.page != pageDetail {
		if key.Matches(msg, m.keys.NewTicket) {
			return m, m.openNewTicket()
		}
		if key.Matches(msg, m.keys.Autopilot) {
			return m, m.openAutopilot()
		}
	}
	switch m.page {
	case pageAutopilot:
		return m.handleAutopilotKey(msg)
	case pageDetail:
		return m.handleDetailKey(msg)
	case pageTickets:
		return m.handleListKey(msg)
	case pageBoard:
		return m.handleBoardKey(msg)
	default:
		return m.handleInboxKey(msg)
	}
}

// --- Ansichten wechseln ---------------------------------------------------

func (m *Model) switchTab(delta int) {
	tabs := []page{pageInbox, pageTickets, pageBoard}
	position := 0
	for index, tab := range tabs {
		if tab == m.tab {
			position = index
		}
	}
	position = (position + delta + len(tabs)) % len(tabs)
	m.setTab(tabs[position])
}

func (m *Model) setTab(tab page) {
	m.tab = tab
	m.page = tab
	m.detail = nil
	m.overlay = nil
	m.autopilot = nil
}

// --- Posteingang ----------------------------------------------------------

func (m *Model) inboxEntries() ([]InboxEntry, []InboxGroup) {
	return GroupInbox(m.snapshot.Index.Inbox)
}

func (m *Model) handleInboxKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	entries, _ := m.inboxEntries()
	switch {
	case key.Matches(msg, m.keys.Down):
		if m.inboxCursor < len(entries)-1 {
			m.inboxCursor++
		}
	case key.Matches(msg, m.keys.Up):
		if m.inboxCursor > 0 {
			m.inboxCursor--
		}
	case key.Matches(msg, m.keys.Top):
		m.inboxCursor = 0
	case key.Matches(msg, m.keys.Bottom):
		if len(entries) > 0 {
			m.inboxCursor = len(entries) - 1
		}
	case key.Matches(msg, m.keys.Open):
		if m.inboxCursor >= 0 && m.inboxCursor < len(entries) {
			entry := entries[m.inboxCursor]
			if strings.TrimSpace(entry.Ticket) == "" {
				m.setToast("Dieser Eintrag gehört zu keinem Ticket", true)
				return m, nil
			}
			return m, m.openTicket(entry.Ticket)
		}
	}
	return m, nil
}

// --- Tickets --------------------------------------------------------------

func (m *Model) filteredTickets() []TicketEntry {
	return m.filter.MatchAll(m.snapshot.Index.Tickets)
}

func (m *Model) handleListKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	tickets := m.filteredTickets()
	switch {
	case key.Matches(msg, m.keys.Down):
		if m.ticketCursor < len(tickets)-1 {
			m.ticketCursor++
		}
	case key.Matches(msg, m.keys.Up):
		if m.ticketCursor > 0 {
			m.ticketCursor--
		}
	case key.Matches(msg, m.keys.Top):
		m.ticketCursor = 0
	case key.Matches(msg, m.keys.Bottom):
		if len(tickets) > 0 {
			m.ticketCursor = len(tickets) - 1
		}
	case key.Matches(msg, m.keys.Open):
		if m.ticketCursor >= 0 && m.ticketCursor < len(tickets) {
			return m, m.openTicket(tickets[m.ticketCursor].ID)
		}
	case key.Matches(msg, m.keys.Filter):
		m.filterOpen = true
		m.filterCursor = 0
	case key.Matches(msg, m.keys.Search):
		m.openSearch()
	case key.Matches(msg, m.keys.Back):
		if m.filter.Active() {
			m.filter = m.filter.Reset()
			m.clampCursors()
			m.setToast("Filter zurückgesetzt", false)
		}
	}
	return m, nil
}

// --- Board ----------------------------------------------------------------

func (m *Model) boardTickets(status string) []TicketEntry {
	out := []TicketEntry{}
	for _, ticket := range m.filteredTickets() {
		if ticket.Status == status {
			out = append(out, ticket)
		}
	}
	return out
}

func (m *Model) handleBoardKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	filtered := m.filteredTickets()
	column := clampInt(m.boardColumn, 0, len(StatusOrder)-1)
	tickets := []TicketEntry{}
	for _, ticket := range filtered {
		if ticket.Status == StatusOrder[column] {
			tickets = append(tickets, ticket)
		}
	}
	switch {
	case key.Matches(msg, m.keys.Left):
		if m.boardColumn > 0 {
			m.boardColumn--
		}
	case key.Matches(msg, m.keys.Right):
		if m.boardColumn < len(StatusOrder)-1 {
			m.boardColumn++
		}
	case key.Matches(msg, m.keys.Down):
		if m.boardCursor[column] < len(tickets)-1 {
			m.boardCursor[column]++
		}
	case key.Matches(msg, m.keys.Up):
		if m.boardCursor[column] > 0 {
			m.boardCursor[column]--
		}
	case key.Matches(msg, m.keys.Top):
		m.boardCursor[column] = 0
	case key.Matches(msg, m.keys.Bottom):
		if len(tickets) > 0 {
			m.boardCursor[column] = len(tickets) - 1
		}
	case key.Matches(msg, m.keys.Open):
		if m.boardCursor[column] >= 0 && m.boardCursor[column] < len(tickets) {
			return m, m.openTicket(tickets[m.boardCursor[column]].ID)
		}
	case key.Matches(msg, m.keys.Filter):
		m.filterOpen = true
		m.filterCursor = 0
	case key.Matches(msg, m.keys.Search):
		m.openSearch()
	case key.Matches(msg, m.keys.Back):
		if m.filter.Active() {
			m.filter = m.filter.Reset()
			m.clampCursors()
			m.setToast("Filter zurückgesetzt", false)
		}
	}
	return m, nil
}

// --- Ticketdetail ---------------------------------------------------------

func (m *Model) openTicket(id string) tea.Cmd {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	m.page = pageDetail
	m.detail = &detailState{ID: id, Loading: true, Viewed: map[string]bool{}}
	m.composer = nil
	m.overlay = nil
	return m.detailLoadCmds()
}

func (m *Model) handleDetailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.detail == nil {
		m.page = m.tab
		return m, nil
	}
	if cmd, handled := m.handleDetailActionKey(msg); handled {
		return m, cmd
	}
	switch {
	case key.Matches(msg, m.keys.Back):
		m.detail = nil
		m.composer = nil
		m.page = m.tab
	case key.Matches(msg, m.keys.Comment):
		m.startComposer()
	case key.Matches(msg, m.keys.Down):
		m.detail.Scroll++
		m.clampDetailScroll()
	case key.Matches(msg, m.keys.Up):
		m.detail.Scroll--
		m.clampDetailScroll()
	case key.Matches(msg, m.keys.PageDown):
		m.detail.Scroll += m.bodyHeight()
		m.clampDetailScroll()
	case key.Matches(msg, m.keys.PageUp):
		m.detail.Scroll -= m.bodyHeight()
		m.clampDetailScroll()
	case key.Matches(msg, m.keys.Top):
		m.detail.Scroll = 0
	case key.Matches(msg, m.keys.Bottom):
		m.detail.Scroll = len(m.detailLines())
		m.clampDetailScroll()
	}
	return m, nil
}

func (m *Model) clampDetailScroll() {
	if m.detail == nil {
		return
	}
	maximum := len(m.detailLines()) - m.bodyHeight()
	if maximum < 0 {
		maximum = 0
	}
	if m.detail.Scroll < 0 {
		m.detail.Scroll = 0
	}
	if m.detail.Scroll > maximum {
		m.detail.Scroll = maximum
	}
}

// --- Suche und Filter -----------------------------------------------------

func (m *Model) openSearch() {
	input := textinput.New()
	input.Placeholder = "Titel, ID, Agent, Team …"
	input.Prompt = "Suche: "
	input.SetValue(m.filter.Search)
	input.CharLimit = 200
	input.Width = maxInt(20, m.width-14)
	input.Focus()
	m.search = searchPrompt{input: input}
	m.searchOpen = true
}

func (m *Model) updateSearch(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "ctrl+c":
		m.searchOpen = false
		return nil
	case "enter":
		m.filter.Search = strings.TrimSpace(m.search.input.Value())
		m.searchOpen = false
		m.ticketCursor = 0
		m.boardCursor = [6]int{}
		return nil
	}
	var cmd tea.Cmd
	m.search.input, cmd = m.search.input.Update(msg)
	return cmd
}

func (m *Model) updateFilter(msg tea.KeyMsg) tea.Cmd {
	switch {
	case key.Matches(msg, m.keys.Back):
		m.filterOpen = false
	case key.Matches(msg, m.keys.Down):
		m.filterCursor = (m.filterCursor + 1) % 4
	case key.Matches(msg, m.keys.Up):
		m.filterCursor = (m.filterCursor + 3) % 4
	case msg.String() == "enter" || msg.String() == " ":
		m.cycleFilter()
	}
	return nil
}

func (m *Model) cycleFilter() {
	values := m.snapshot.Index.Values()
	switch m.filterCursor {
	case 0:
		m.filter.Fabric = cycleFilterValue(m.filter.Fabric, values.Fabrics)
	case 1:
		m.filter.Team = cycleFilterValue(m.filter.Team, values.Teams)
	case 2:
		m.filter.Repo = cycleFilterValue(m.filter.Repo, values.Repos)
	case 3:
		m.filter.Assignee = cycleFilterValue(m.filter.Assignee, values.Assignees)
	}
	m.clampCursors()
}

// --- Kommentar ------------------------------------------------------------

func (m *Model) startComposer() {
	if m.detail == nil {
		return
	}
	input := textinput.New()
	input.Placeholder = "Kommentar an " + m.detail.ID + " …"
	input.Prompt = "› "
	input.CharLimit = 4000
	input.Width = maxInt(20, m.width-8)
	input.Focus()
	m.composer = &composer{input: input}
}

func (m *Model) updateComposer(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "ctrl+c":
		m.composer = nil
		return nil
	case "enter":
		text := strings.TrimSpace(m.composer.input.Value())
		ticket := ""
		if m.detail != nil {
			ticket = m.detail.ID
		}
		m.composer = nil
		if text == "" {
			m.setToast("Der Kommentar ist leer", true)
			return nil
		}
		return m.startAction(CommentAction(ticket, text))
	}
	var cmd tea.Cmd
	m.composer.input, cmd = m.composer.input.Update(msg)
	return cmd
}

// --- Aktionen und Meldungen ----------------------------------------------

func (m *Model) startAction(action Action) tea.Cmd {
	if m.busy != nil {
		m.setToast("Es läuft noch eine Aktion", true)
		return nil
	}
	if m.executor == nil {
		m.setToast("Keine Aktion verfügbar", true)
		return nil
	}
	m.busy = &Busy{Action: action, Started: m.now()}
	executor, ctx := m.executor, m.ctx
	run := func() tea.Msg {
		return actionDoneMsg{action: action, result: executor.Run(ctx, action)}
	}
	return tea.Batch(run, m.spinner.Tick)
}

// setToast zeigt eine Meldung und blendet sie nach fünf Sekunden aus.
func (m *Model) setToast(text string, isErr bool) {
	text = firstLine(text)
	if text == "" {
		return
	}
	if m.toast == nil {
		m.toast = &Toast{}
	}
	m.toast.Text = truncate(text, maxInt(10, m.width-4))
	m.toast.Err = isErr
	m.toast.Expires = m.now().Add(5 * time.Second)
}

// --- Hilfen ---------------------------------------------------------------

func (m *Model) clampCursors() {
	entries, _ := m.inboxEntries()
	m.inboxCursor = clampInt(m.inboxCursor, 0, maxInt(0, len(entries)-1))
	tickets := m.filteredTickets()
	m.ticketCursor = clampInt(m.ticketCursor, 0, maxInt(0, len(tickets)-1))
	for column, status := range StatusOrder {
		count := len(m.boardTickets(status))
		m.boardCursor[column] = clampInt(m.boardCursor[column], 0, maxInt(0, count-1))
	}
	m.boardColumn = clampInt(m.boardColumn, 0, len(StatusOrder)-1)
}

func (m *Model) bodyHeight() int {
	height := m.height - 3 // zwei Kopfzeilen und eine Statuszeile
	if m.filter.Active() && !m.filterOpen {
		height--
	}
	if m.composer != nil {
		height -= 4
	}
	if m.searchOpen {
		height -= 4
	}
	return maxInt(3, height)
}

func clampInt(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
