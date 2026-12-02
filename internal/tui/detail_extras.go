// Zusatzdaten des Ticketdetails: Ereignisse aus `events`, Änderungen aus
// der Diff-Logik, Subagenten aus dem subagents-Paket und aufgelöste
// Anhänge. Alles wird in-process gelesen; die Oberfläche schreibt nie.
package tui

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/reports"
	"github.com/thilob97/heddle/internal/subagents"
)

// DetailExtras bündelt die Daten, die nicht im Ticket-Lesemodell stehen.
type DetailExtras struct {
	ID string

	Events    []EventItem
	EventsErr error

	Diff    *DiffSummary
	DiffErr error

	Sessions    []subagents.Entry
	SessionsErr error

	Attachments []ResolvedAttachment
}

// EventItem ist eine Zeile der Ereignistabelle.
type EventItem struct {
	At     int64
	Kind   string
	Ticket string
	Actor  string
	Target string
	Text   string
	Reason string
}

// DiffSummary ist die Zusammenschau aus `diff`.
type DiffSummary struct {
	ID        string
	Base      string
	Branch    string
	Head      string
	MergeBase string
	Files     []DiffFile
	Commits   []DiffCommit
}

// DiffFile ist eine geänderte Datei.
type DiffFile struct {
	Path    string
	Added   int
	Deleted int
	Binary  bool
}

// DiffCommit ist ein Commit des Ticketbranches.
type DiffCommit struct {
	Hash    string
	Short   string
	Subject string
	Author  string
	At      string
}

// ResolvedAttachment ist ein Anhang mit einem Pfad, der sich öffnen lässt.
type ResolvedAttachment struct {
	Name   string
	Path   string
	At     int64
	Exists bool
}

// extrasLoadedMsg bringt die Zusatzdaten eines Tickets.
type extrasLoadedMsg struct {
	id     string
	extras *DetailExtras
	err    error
}

// diffFileMsg bringt den Text einer einzelnen Diff-Datei.
type diffFileMsg struct {
	id   string
	path string
	text string
	err  error
}

// diffMainMsg bringt den Text einer Diff-Datei für den Diff-Reiter.
type diffMainMsg struct {
	id   string
	path string
	text string
	err  error
}

// openDoneMsg meldet das Öffnen eines Anhangs mit dem Systemöffner.
type openDoneMsg struct {
	path string
	err  error
}

// detailExtrasSource ist die optionale Fähigkeit einer Datenquelle, die
// Zusatzdaten zu liefern. Eine reine Source bleibt gültig; das Detail zeigt
// dann nur das Lesemodell.
type detailExtrasSource interface {
	LoadDetailExtras(ctx context.Context, id string, now int64) (DetailExtras, error)
}

// detailDiffSource liefert den Text einer Diff-Datei.
type detailDiffSource interface {
	LoadDiffFile(ctx context.Context, id, path string) (string, error)
}

// LoadDetailExtras liest Ereignisse, Änderungen, Subagenten und Anhänge.
// Fehler einzelner Bereiche bleiben im Ergebnis sichtbar, damit die übrigen
// Abschnitte trotzdem erscheinen.
func (s *StoreSource) LoadDetailExtras(ctx context.Context, id string, now int64) (DetailExtras, error) {
	extras := DetailExtras{ID: id}
	if err := ctx.Err(); err != nil {
		return extras, err
	}

	events, err := s.db.EventRowsForTicket(id, nil)
	if err != nil {
		extras.EventsErr = err
	} else {
		extras.Events = make([]EventItem, 0, len(events))
		for _, row := range events {
			extras.Events = append(extras.Events, EventItem{
				At:     nullInt(row.At),
				Kind:   nullText(row.Kind),
				Ticket: nullText(row.Ticket),
				Actor:  nullText(row.Actor),
				Target: nullText(row.Target),
				Text:   nullText(row.Text),
				Reason: nullText(row.Reason),
			})
		}
	}

	extras.Attachments = s.attachmentsFor(id)
	extras.Diff, extras.DiffErr = s.diffFor(id)
	extras.Sessions, extras.SessionsErr = subagents.List(s.db, now, id)
	return extras, nil
}

// LoadDiffFile liest eine Datei aus dem Ticketdiff.
func (s *StoreSource) LoadDiffFile(ctx context.Context, id, path string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	row, err := s.db.TicketData(id)
	if err != nil {
		return "", err
	}
	ticket, err := index.Ticket(row)
	if err != nil {
		return "", err
	}
	return reports.DiffFileText(ticket, path)
}

// diffFor baut die Änderungszusammenfassung. Fehlt Repo, Basis oder Branch,
// bleibt der Fehler sichtbar.
func (s *StoreSource) diffFor(id string) (*DiffSummary, error) {
	row, err := s.db.TicketData(id)
	if err != nil {
		return nil, err
	}
	ticket, err := index.Ticket(row)
	if err != nil {
		return nil, err
	}
	result, err := reports.DiffTicket(s.db, ticket)
	if err != nil {
		return nil, err
	}
	summary := &DiffSummary{
		ID:        result.ID,
		Base:      result.Base,
		Branch:    result.Branch,
		Head:      result.Head,
		MergeBase: result.MergeBase,
		Files:     make([]DiffFile, 0, len(result.Files)),
		Commits:   make([]DiffCommit, 0, len(result.Commits)),
	}
	for _, file := range result.Files {
		summary.Files = append(summary.Files, DiffFile{
			Path: file.Path, Added: int(file.Added), Deleted: int(file.Deleted),
			Binary: file.Binary,
		})
	}
	for _, commit := range result.Commits {
		summary.Commits = append(summary.Commits, DiffCommit{
			Hash: commit.Hash, Short: commit.Short, Subject: commit.Subject,
			Author: commit.Author, At: commit.At,
		})
	}
	return summary, nil
}

// attachmentsFor löst Anhangpfade so auf, dass sie sich öffnen lassen.
func (s *StoreSource) attachmentsFor(id string) []ResolvedAttachment {
	models, err := s.db.AttachmentModels(id)
	if err != nil {
		return nil
	}
	out := make([]ResolvedAttachment, 0, len(models))
	for _, model := range models {
		name := model.Name
		if name == "" {
			name = "Anhang"
		}
		path := model.Path
		cache := s.db.AttachmentCachePath(id, model.Position, name)
		if model.HasData || fileExists(cache) {
			path = cache
		}
		out = append(out, ResolvedAttachment{
			Name: name, Path: path, At: nullInt(model.At), Exists: fileExists(path),
		})
	}
	return out
}

// loadExtrasCmd liest die Zusatzdaten, wenn die Quelle sie kennt.
func (m *Model) loadExtrasCmd(id string) tea.Cmd {
	source, ok := m.source.(detailExtrasSource)
	if !ok || source == nil {
		return nil
	}
	if m.detail != nil {
		m.detail.ExtrasLoading = true
		m.detail.ExtrasErr = nil
	}
	ctx, now := m.ctx, m.now().UnixMilli()
	return func() tea.Msg {
		extras, err := source.LoadDetailExtras(ctx, id, now)
		if err != nil {
			return extrasLoadedMsg{id: id, err: err}
		}
		return extrasLoadedMsg{id: id, extras: &extras}
	}
}

// detailLoadCmds lädt Lesemodell und Zusatzdaten zusammen.
func (m *Model) detailLoadCmds() tea.Cmd {
	if m.detail == nil {
		return nil
	}
	cmds := []tea.Cmd{m.loadTicketCmd(m.detail.ID), m.loadExtrasCmd(m.detail.ID)}
	return tea.Batch(cmds...)
}

// loadDiffFileCmd liest eine Diff-Datei im Hintergrund.
func (m *Model) loadDiffFileCmd(path string) tea.Cmd {
	source, ok := m.source.(detailDiffSource)
	if !ok || source == nil || m.detail == nil {
		m.setToast("Diff nicht verfügbar", true)
		return nil
	}
	ctx, id := m.ctx, m.detail.ID
	return func() tea.Msg {
		text, err := source.LoadDiffFile(ctx, id, path)
		return diffFileMsg{id: id, path: path, text: text, err: err}
	}
}

// selectDiffFile lädt die ausgewählte Datei in den Diff-Reiter.
func (m *Model) selectDiffFile() tea.Cmd {
	if m.detail == nil || m.detail.Extras == nil || m.detail.Extras.Diff == nil {
		return nil
	}
	files := m.detail.Extras.Diff.Files
	if len(files) == 0 {
		m.detail.DiffPath = ""
		m.detail.DiffText = ""
		return nil
	}
	m.diffCursor = clampInt(m.diffCursor, 0, len(files)-1)
	path := files[m.diffCursor].Path
	if path == m.detail.DiffPath && m.detail.DiffText != "" && m.detail.DiffErr == nil {
		return nil
	}
	m.detail.DiffPath = path
	m.detail.DiffText = ""
	m.detail.DiffErr = nil
	m.detail.DiffLoading = true
	m.detail.mainCacheKey = ""
	return m.loadDiffMainCmd(path)
}

// loadDiffMainCmd liest eine Diff-Datei für den Diff-Reiter.
func (m *Model) loadDiffMainCmd(path string) tea.Cmd {
	source, ok := m.source.(detailDiffSource)
	if !ok || source == nil || m.detail == nil {
		if m.detail != nil {
			m.detail.DiffLoading = false
			m.detail.DiffErr = errors.New("Diff nicht verfügbar")
		}
		return nil
	}
	ctx, id := m.ctx, m.detail.ID
	return func() tea.Msg {
		text, err := source.LoadDiffFile(ctx, id, path)
		return diffMainMsg{id: id, path: path, text: text, err: err}
	}
}

// openPathCmd öffnet einen Anhang mit dem Systemöffner.
func openPathCmd(path string) tea.Cmd {
	return func() tea.Msg {
		command, args, err := openerCommand(path)
		if err != nil {
			return openDoneMsg{path: path, err: err}
		}
		cmd := exec.Command(command, args...)
		if err := cmd.Start(); err != nil {
			return openDoneMsg{path: path, err: err}
		}
		_ = cmd.Process.Release()
		return openDoneMsg{path: path}
	}
}

// openerCommand liefert den Öffner des Systems.
func openerCommand(path string) (string, []string, error) {
	if _, err := os.Stat(path); err != nil {
		return "", nil, fmt.Errorf("Datei fehlt: %s", path)
	}
	switch runtime.GOOS {
	case "darwin":
		return "open", []string{path}, nil
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", path}, nil
	default:
		if _, err := exec.LookPath("xdg-open"); err == nil {
			return "xdg-open", []string{path}, nil
		}
		return "", nil, fmt.Errorf("kein Öffner gefunden")
	}
}

// resolveAttachmentPath sucht den Anhang, wenn der gespeicherte Pfad relativ
// ist, im Worktree und im Repo.
func (m *Model) resolveAttachmentPath(path string) string {
	path = expandHome(path)
	if fileExists(path) {
		return path
	}
	candidates := []string{}
	if m.detail != nil && m.detail.Ticket != nil {
		candidates = append(candidates, m.detail.Ticket.Worktree, m.detail.Ticket.Repo)
	}
	for _, root := range candidates {
		if root == "" {
			continue
		}
		candidate := filepath.Join(root, path)
		if fileExists(candidate) {
			return candidate
		}
	}
	return path
}

func expandHome(path string) string {
	if path == "~" || len(path) >= 2 && path[0] == '~' && (path[1] == '/' || path[1] == '\\') {
		if home, err := os.UserHomeDir(); err == nil {
			if path == "~" {
				return home
			}
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

func fileExists(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// markChangeViewed merkt eine angesehene Diff-Datei für das Abnahme-Gate.
func (m *Model) markChangeViewed(path string) {
	if m.detail == nil {
		return
	}
	if m.detail.Viewed == nil {
		m.detail.Viewed = map[string]bool{}
	}
	m.detail.Viewed[path] = true
	m.detail.mainCacheKey = ""
}

// changeGate zählt die angesehenen Änderungen. Ist kein Diff bekannt, ist
// das Tor offen; die CLI prüft die Abnahme ohnehin selbst.
func (m *Model) changeGate() (seen, total int, open bool) {
	if m.detail == nil || m.detail.Extras == nil || m.detail.Extras.Diff == nil {
		return 0, 0, true
	}
	for _, file := range m.detail.Extras.Diff.Files {
		total++
		if m.detail.Viewed != nil && m.detail.Viewed[file.Path] {
			seen++
		}
	}
	return seen, total, seen >= total
}

func nullInt(value sql.NullInt64) int64 {
	if !value.Valid {
		return 0
	}
	return value.Int64
}

func nullText(value sql.NullString) string {
	if !value.Valid {
		return ""
	}
	return value.String
}
