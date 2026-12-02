// Wurzelmodell der Terminal-Oberfläche: Fokus der Leisten, Tastatur, Laden
// und Meldungen. Alle Zustandsübergänge laufen durch Update, damit sie ohne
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

// panelKind benennt eine Seitenleiste wie in LazyGit. Die Nummer ist die
// Sprungtaste; die Reihenfolge ist die Reihenfolge im Stapel.
type panelKind int

const (
	panelStatus panelKind = iota
	panelInbox
	panelTickets
	panelAgents
	panelAutopilot
)

// panelCount ist die Anzahl der Seitenleisten.
const panelCount = int(panelAutopilot) + 1

func (p panelKind) label() string {
	switch p {
	case panelStatus:
		return "Status"
	case panelInbox:
		return "Posteingang"
	case panelTickets:
		return "Tickets"
	case panelAgents:
		return "Agenten"
	case panelAutopilot:
		return "Autopilot"
	}
	return ""
}

func (p panelKind) number() int { return int(p) + 1 }

// mainTab benennt die Unteransicht des Hauptfensters für ein Ticket.
type mainTab int

const (
	tabTicket mainTab = iota
	tabHistory
	tabChanges
	tabDiff
	tabCount
)

func (t mainTab) label() string {
	switch t {
	case tabTicket:
		return "Ticket"
	case tabHistory:
		return "Verlauf"
	case tabChanges:
		return "Änderungen"
	case tabDiff:
		return "Diff"
	}
	return ""
}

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

// commandLogEntry ist eine ausgeführte Aktion im Befehlsprotokoll.
type commandLogEntry struct {
	At      time.Time
	Label   string
	OK      bool
	Message string
}

// detailState hält das geöffnete Ticket, die Zusatzdaten (Ereignisse,
// Subagenten, Änderungen) und den Zwischenspeicher der Reiter.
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

	// Der Diff-Tab des Hauptfensters hält die geladene Datei.
	DiffPath    string
	DiffText    string
	DiffLoading bool
	DiffErr     error

	mainCacheKey string
	mainCache    []string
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

	panel       panelKind
	mainFocused bool
	mainTab     mainTab
	boardOpen   bool

	snapshot Snapshot
	rev      int64
	loading  bool
	loadErr  error

	pollInterval time.Duration
	revPolling   bool
	revErr       error

	inboxCursor  int
	ticketCursor int
	agentCursor  int
	diffCursor   int
	boardColumn  int
	boardCursor  [6]int

	commandLog     []commandLogEntry
	commandLogOpen bool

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
		panel:        panelInbox,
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
	return tea.Batch(m.loadIndexCmd(), m.pollTickCmd(), m.spinner.Tick, m.loadAutopilotCmd())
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
		if m.panel == panelAutopilot && m.autopilot != nil && m.autopilot.start == nil &&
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
		cmds := []tea.Cmd{}
		if sync := m.syncMain(); sync != nil {
			cmds = append(cmds, sync)
		}
		if m.detail != nil && !m.detail.Loading &&
			(m.panel == panelInbox || m.panel == panelTickets || m.panel == panelAgents) {
			cmds = append(cmds, m.detailLoadCmds())
		}
		if len(cmds) > 0 {
			return m, tea.Batch(cmds...)
		}
		return m, nil

	case ticketLoadedMsg:
		if m.detail == nil || msg.id != m.detail.ID {
			return m, nil
		}
		m.detail.Loading = false
		m.detail.Err = msg.err
		m.detail.Ticket = msg.ticket
		m.detail.mainCacheKey = ""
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
		m.detail.mainCacheKey = ""
		if m.mainTab == tabDiff && m.detail.DiffPath == "" {
			return m, m.selectDiffFile()
		}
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

	case diffMainMsg:
		if m.detail == nil || msg.id != m.detail.ID || msg.path != m.detail.DiffPath {
			return m, nil
		}
		m.detail.DiffLoading = false
		m.detail.DiffErr = msg.err
		m.detail.DiffText = msg.text
		m.detail.mainCacheKey = ""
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
		m.logCommand(msg.action, msg.result)
		m.setToast(msg.result.Message(), !msg.result.OK())
		if msg.result.OK() {
			cmds := []tea.Cmd{m.loadIndexCmd()}
			if m.detail != nil {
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
	if m.boardOpen {
		return m.handleBoardKey(msg)
	}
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
	for index := range panelCount {
		if key.Matches(msg, m.keys.Focus[index]) {
			return m, m.setPanel(panelKind(index))
		}
	}
	if key.Matches(msg, m.keys.NextTab) || key.Matches(msg, m.keys.Right) {
		return m, m.setPanel(panelKind((int(m.panel) + 1) % panelCount))
	}
	if key.Matches(msg, m.keys.PrevTab) || key.Matches(msg, m.keys.Left) {
		return m, m.setPanel(panelKind((int(m.panel) + panelCount - 1) % panelCount))
	}
	if key.Matches(msg, m.keys.Board) {
		m.boardOpen = true
		return m, nil
	}
	if key.Matches(msg, m.keys.CommandLog) {
		m.commandLogOpen = !m.commandLogOpen
		return m, nil
	}
	if key.Matches(msg, m.keys.Refresh) {
		cmds := []tea.Cmd{m.loadIndexCmd()}
		if m.panel == panelAutopilot {
			cmds = append(cmds, m.loadAutopilotCmd())
		}
		if m.detail != nil {
			m.detail.Loading = true
			cmds = append(cmds, m.loadTicketCmd(m.detail.ID), m.loadExtrasCmd(m.detail.ID))
		}
		return m, tea.Batch(cmds...)
	}
	if key.Matches(msg, m.keys.MainNext) {
		if m.panel == panelInbox || m.panel == panelTickets {
			return m, m.switchMainTab(1)
		}
		return m, nil
	}
	if key.Matches(msg, m.keys.MainPrev) {
		if m.panel == panelInbox || m.panel == panelTickets {
			return m, m.switchMainTab(-1)
		}
		return m, nil
	}
	if key.Matches(msg, m.keys.NewTicket) {
		return m, m.openNewTicket()
	}
	if key.Matches(msg, m.keys.Autopilot) {
		return m, m.openAutopilot()
	}

	if m.panel == panelAutopilot {
		if m.mainFocused || key.Matches(msg, m.keys.AutopilotStart) ||
			key.Matches(msg, m.keys.AutopilotStop) || key.Matches(msg, m.keys.AutopilotResume) {
			return m.handleAutopilotKey(msg)
		}
	}

	if m.mainFocused {
		if key.Matches(msg, m.keys.Back) {
			m.mainFocused = false
			return m, nil
		}
		return m.handleDetailKey(msg)
	}

	if m.panel == panelAgents {
		return m.handleAgentKey(msg)
	}
	if m.panel == panelStatus {
		return m.handleStatusKey(msg)
	}
	if m.panel == panelAutopilot {
		return m.handleAutopilotPanelKey(msg)
	}
	return m.handleListKey(msg)
}

// setPanel springt in eine Seitenleiste und folgt der Auswahl im Hauptfenster.
func (m *Model) setPanel(panel panelKind) tea.Cmd {
	if panel < 0 || panel >= panelKind(panelCount) {
		return nil
	}
	m.panel = panel
	m.mainFocused = false
	m.boardOpen = false
	m.overlay = nil
	m.composer = nil
	if panel == panelAutopilot {
		return m.loadAutopilotCmd()
	}
	return m.syncMain()
}

// switchMainTab wechselt die Unteransicht des Hauptfensters.
func (m *Model) switchMainTab(delta int) tea.Cmd {
	if m.detail == nil {
		return nil
	}
	next := (int(m.mainTab) + delta + int(tabCount)) % int(tabCount)
	m.mainTab = mainTab(next)
	m.detail.Scroll = 0
	m.detail.mainCacheKey = ""
	if m.mainTab == tabDiff {
		return m.selectDiffFile()
	}
	return nil
}

// syncMain lädt das Ticket, das die fokussierte Seitenleiste zeigt.
func (m *Model) syncMain() tea.Cmd {
	if m.mainFocused && m.detail != nil {
		return nil
	}
	if m.panel == panelStatus || m.panel == panelAutopilot {
		return nil
	}
	if m.panel == panelAgents {
		agent := m.selectedAgent()
		if agent == "" {
			m.detail = nil
			return nil
		}
		id := m.agentTicket(agent)
		return m.ensureTicket(id)
	}
	return m.ensureTicket(m.selectedTicket())
}

// ensureTicket hält das Hauptfenster auf dem Ticket und lädt es bei Bedarf.
func (m *Model) ensureTicket(id string) tea.Cmd {
	id = strings.TrimSpace(id)
	if id == "" {
		m.detail = nil
		return nil
	}
	if m.detail != nil && m.detail.ID == id {
		return nil
	}
	m.detail = &detailState{ID: id, Loading: true, Viewed: map[string]bool{}}
	m.mainTab = tabTicket
	m.diffCursor = 0
	m.overlay = nil
	m.composer = nil
	return m.detailLoadCmds()
}

// selectedTicket liefert das Ticket unter dem Cursor der Listenleisten.
func (m *Model) selectedTicket() string {
	switch m.panel {
	case panelInbox:
		entries, _ := m.inboxEntries()
		if m.inboxCursor >= 0 && m.inboxCursor < len(entries) {
			return entries[m.inboxCursor].Ticket
		}
	case panelTickets:
		tickets := m.filteredTickets()
		if m.ticketCursor >= 0 && m.ticketCursor < len(tickets) {
			return tickets[m.ticketCursor].ID
		}
	}
	return ""
}

// filteredTickets liefert die Liste nach Filter und Suche.
func (m *Model) filteredTickets() []TicketEntry {
	return m.filter.MatchAll(m.snapshot.Index.Tickets)
}

// --- Posteingang und Tickets ---------------------------------------------

func (m *Model) inboxEntries() ([]InboxEntry, []InboxGroup) {
	entries := m.snapshot.Index.Inbox
	if search := strings.ToLower(strings.TrimSpace(m.filter.Search)); search != "" {
		filtered := make([]InboxEntry, 0, len(entries))
		for _, entry := range entries {
			text := strings.ToLower(entry.Text + " " + entry.Ticket + " " + entry.From +
				" " + InboxKindLabel(entry.Kind))
			if strings.Contains(text, search) {
				filtered = append(filtered, entry)
			}
		}
		entries = filtered
	}
	return GroupInbox(entries)
}

// handleListKey bewegt Posteingang oder Ticketliste und folgt der Auswahl.
func (m *Model) handleListKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	moved := false
	switch m.panel {
	case panelInbox:
		entries, _ := m.inboxEntries()
		switch {
		case key.Matches(msg, m.keys.Down):
			m.inboxCursor = minInt(m.inboxCursor+1, maxInt(0, len(entries)-1))
			moved = true
		case key.Matches(msg, m.keys.Up):
			m.inboxCursor = maxInt(0, m.inboxCursor-1)
			moved = true
		case key.Matches(msg, m.keys.Top):
			m.inboxCursor = 0
			moved = true
		case key.Matches(msg, m.keys.Bottom):
			m.inboxCursor = maxInt(0, len(entries)-1)
			moved = true
		}
	case panelTickets:
		tickets := m.filteredTickets()
		switch {
		case key.Matches(msg, m.keys.Down):
			m.ticketCursor = minInt(m.ticketCursor+1, maxInt(0, len(tickets)-1))
			moved = true
		case key.Matches(msg, m.keys.Up):
			m.ticketCursor = maxInt(0, m.ticketCursor-1)
			moved = true
		case key.Matches(msg, m.keys.Top):
			m.ticketCursor = 0
			moved = true
		case key.Matches(msg, m.keys.Bottom):
			m.ticketCursor = maxInt(0, len(tickets)-1)
			moved = true
		}
	}

	if cmd, handled := m.listCommonKey(msg); handled {
		return m, cmd
	}
	if moved {
		return m, m.syncMain()
	}
	return m, nil
}

// listCommonKey bedient Filter, Suche, Öffnen und die Ticketaktionen.
func (m *Model) listCommonKey(msg tea.KeyMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.keys.Open):
		if m.detail == nil && m.panel == panelInbox {
			m.setToast("Dieser Eintrag gehört zu keinem Ticket", true)
			return nil, true
		}
		m.mainFocused = true
		return nil, true
	case key.Matches(msg, m.keys.Filter):
		m.filterOpen = true
		m.filterCursor = 0
		return nil, true
	case key.Matches(msg, m.keys.Search):
		m.openSearch()
		return nil, true
	case key.Matches(msg, m.keys.Comment):
		m.startComposer()
		return nil, true
	case key.Matches(msg, m.keys.Back):
		if m.filter.Active() {
			m.filter = m.filter.Reset()
			m.clampCursors()
			m.setToast("Filter zurückgesetzt", false)
			return m.syncMain(), true
		}
		return nil, true
	}
	if cmd, handled := m.handleDetailActionKey(msg); handled {
		return cmd, true
	}
	return nil, false
}

// --- Agenten und Status ---------------------------------------------------

func (m *Model) handleAgentKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	agents := m.agentSummaries()
	moved := false
	switch {
	case key.Matches(msg, m.keys.Down):
		m.agentCursor = minInt(m.agentCursor+1, maxInt(0, len(agents)-1))
		moved = true
	case key.Matches(msg, m.keys.Up):
		m.agentCursor = maxInt(0, m.agentCursor-1)
		moved = true
	case key.Matches(msg, m.keys.Top):
		m.agentCursor = 0
		moved = true
	case key.Matches(msg, m.keys.Bottom):
		m.agentCursor = maxInt(0, len(agents)-1)
		moved = true
	case key.Matches(msg, m.keys.Open):
		m.mainFocused = true
		return m, nil
	case key.Matches(msg, m.keys.Search):
		m.openSearch()
		return m, nil
	case key.Matches(msg, m.keys.Back):
		if m.filter.Active() {
			m.filter = m.filter.Reset()
			m.clampCursors()
			return m, m.syncMain()
		}
		return m, nil
	}
	if moved {
		return m, m.syncMain()
	}
	return m, nil
}

func (m *Model) handleAutopilotPanelKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Open):
		m.mainFocused = true
	case key.Matches(msg, m.keys.Search):
		m.openSearch()
	case key.Matches(msg, m.keys.Back):
		if m.filter.Active() {
			m.filter = m.filter.Reset()
			m.clampCursors()
			return m, m.syncMain()
		}
	}
	return m, nil
}

func (m *Model) handleStatusKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Open):
		m.mainFocused = true
	case key.Matches(msg, m.keys.Filter):
		m.filterOpen = true
		m.filterCursor = 0
	case key.Matches(msg, m.keys.Search):
		m.openSearch()
	case key.Matches(msg, m.keys.Back):
		if m.filter.Active() {
			m.filter = m.filter.Reset()
			m.clampCursors()
			return m, m.syncMain()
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
	if key.Matches(msg, m.keys.CommandLog) {
		m.commandLogOpen = !m.commandLogOpen
		return m, nil
	}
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
			m.boardOpen = false
			m.panel = panelTickets
			m.selectTicket(tickets[m.boardCursor[column]].ID)
			m.mainFocused = true
			return m, m.syncMain()
		}
	case key.Matches(msg, m.keys.Filter):
		m.filterOpen = true
		m.filterCursor = 0
	case key.Matches(msg, m.keys.Search):
		m.openSearch()
	case key.Matches(msg, m.keys.Back), key.Matches(msg, m.keys.Board):
		m.boardOpen = false
	}
	return m, nil
}

// selectTicket setzt den Ticketcursor auf eine Kennung.
func (m *Model) selectTicket(id string) {
	for index, ticket := range m.filteredTickets() {
		if ticket.ID == id {
			m.ticketCursor = index
			return
		}
	}
}

// --- Ticketdetail ---------------------------------------------------------

func (m *Model) openTicket(id string) tea.Cmd {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	m.panel = panelTickets
	m.selectTicket(id)
	m.detail = &detailState{ID: id, Loading: true, Viewed: map[string]bool{}}
	m.mainTab = tabTicket
	m.diffCursor = 0
	m.mainFocused = true
	m.composer = nil
	m.overlay = nil
	return m.detailLoadCmds()
}

func (m *Model) handleDetailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.detail == nil {
		m.mainFocused = false
		return m, nil
	}
	if cmd, handled := m.handleDetailActionKey(msg); handled {
		return m, cmd
	}
	switch {
	case key.Matches(msg, m.keys.Back):
		m.mainFocused = false
		m.composer = nil
	case key.Matches(msg, m.keys.Comment):
		m.startComposer()
	case key.Matches(msg, m.keys.Down):
		m.detail.Scroll++
		m.clampDetailScroll()
	case key.Matches(msg, m.keys.Up):
		m.detail.Scroll--
		m.clampDetailScroll()
	case key.Matches(msg, m.keys.PageDown):
		m.detail.Scroll += m.mainContentHeight()
		m.clampDetailScroll()
	case key.Matches(msg, m.keys.PageUp):
		m.detail.Scroll -= m.mainContentHeight()
		m.clampDetailScroll()
	case key.Matches(msg, m.keys.Top):
		m.detail.Scroll = 0
	case key.Matches(msg, m.keys.Bottom):
		m.detail.Scroll = len(m.mainLines(m.mainContentWidth()))
		m.clampDetailScroll()
	}
	return m, nil
}

func (m *Model) clampDetailScroll() {
	if m.detail == nil {
		return
	}
	maximum := len(m.mainLines(m.mainContentWidth())) - m.mainContentHeight()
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
	input.Width = minInt(60, maxInt(20, m.width-14))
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
		m.agentCursor = 0
		m.boardCursor = [6]int{}
		return m.syncMain()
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
		m.clampCursors()
		return m.syncMain()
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
	input.Width = minInt(64, maxInt(20, m.width-14))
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

// logCommand hält die letzte Aktion im Befehlsprotokoll fest.
func (m *Model) logCommand(action Action, result Result) {
	command := "heddle"
	if len(action.Args) > 0 {
		command += " " + strings.Join(action.Args, " ")
	}
	if len(action.Tail) > 0 {
		command += " -- " + strings.Join(action.Tail, " ")
	}
	entry := commandLogEntry{
		At:      m.now(),
		Label:   truncate(command, maxInt(16, m.width-32)),
		OK:      result.OK(),
		Message: truncate(firstLine(result.Message()), maxInt(12, m.width-30)),
	}
	m.commandLog = append(m.commandLog, entry)
	if len(m.commandLog) > 40 {
		m.commandLog = m.commandLog[len(m.commandLog)-40:]
	}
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
	agents := m.agentSummaries()
	m.agentCursor = clampInt(m.agentCursor, 0, maxInt(0, len(agents)-1))
	for column, status := range StatusOrder {
		count := len(m.boardTickets(status))
		m.boardCursor[column] = clampInt(m.boardCursor[column], 0, maxInt(0, count-1))
	}
	m.boardColumn = clampInt(m.boardColumn, 0, len(StatusOrder)-1)
}

// commandLogHeight ist die Höhe des Befehlsprotokolls über der Statuszeile.
func (m *Model) commandLogHeight() int {
	if !m.commandLogOpen {
		return 0
	}
	height := clampInt(m.height/4, 5, 9)
	return minInt(height, maxInt(0, m.height-8))
}

func (m *Model) bodyHeight() int {
	return maxInt(3, m.height-2-m.commandLogHeight())
}

// mainContentHeight ist die Innenhöhe des Hauptfensters ohne Rahmen.
func (m *Model) mainContentHeight() int {
	return maxInt(1, m.bodyHeight()-2)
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
