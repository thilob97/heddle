// Prompts und Vorlagen in der Datenbank speichern (config.py,
// fablib/prompts.py.save und fablib/templates.py.save).
package config

import (
	"fmt"

	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// PromptSession ist der vor dem Schreiben geladene Roster samt abgeleiteten
// Feldern; `prompt set` liest ihn wie agents.load, bevor der Akteur geprüft
// wird.
type PromptSession struct {
	data      *roster.Data
	expansion *roster.Expansion
}

// LoadForPrompt entspricht agents.load für `prompt set`.
func LoadForPrompt(db *store.DB) (*PromptSession, error) {
	data, err := LoadMigrating(db)
	if err != nil {
		return nil, err
	}
	expansion, err := data.Expansion()
	if err != nil {
		return nil, err
	}
	return &PromptSession{data: data, expansion: expansion}, nil
}

// SavePrompt entspricht prompts.save. Rückgabe: Schlüssel, Bytes, unbekannte
// Platzhalter.
func (s *PromptSession) SavePrompt(db *store.DB, actor, name, text string, team *string) (string, int, []string, error) {
	key := ""
	size := len(text)
	teamName := ""
	if team != nil {
		teamName = *team
	}
	err := db.Locked(func(tx *store.Tx) error {
		resolved, err := s.data.ResolvePrompt(s.expansion, name, teamName)
		if err != nil {
			return err
		}
		key = resolved
		if err := db.PromptSet(tx, key, text); err != nil {
			return err
		}
		if err := db.AppendEvent(tx, store.EventKindConfig, "", actor, "",
			fmt.Sprintf("Prompt %s gespeichert (%d Bytes)", key, size), ""); err != nil {
			return err
		}
		return rebuildIndex(db, tx)
	})
	if err != nil {
		return "", 0, nil, err
	}
	return key, size, roster.UnknownPlaceholders(text), nil
}

// SaveTemplate entspricht templates.save.
func SaveTemplate(db *store.DB, actor, name, text string) (string, int, error) {
	value, err := roster.ValidateTemplateName(name)
	if err != nil {
		return "", 0, err
	}
	size := len(text)
	err = db.Locked(func(tx *store.Tx) error {
		if err := db.TemplateSet(tx, value, text); err != nil {
			return err
		}
		if err := db.AppendEvent(tx, store.EventKindConfig, "", actor, "",
			fmt.Sprintf("Vorlage %s gespeichert (%d Bytes)", value, size), ""); err != nil {
			return err
		}
		return rebuildIndex(db, tx)
	})
	if err != nil {
		return "", 0, err
	}
	return value, size, nil
}

// KnownPlaceholderList ist `", ".join("{" + name + "}" for name in KNOWN)`.
func KnownPlaceholderList() string {
	out := ""
	for index, name := range roster.KnownPlaceholders {
		if index > 0 {
			out += ", "
		}
		out += "{" + name + "}"
	}
	return out
}

// PlaceholderList entspricht `", ".join("{" + name + "}" for name in names)`.
func PlaceholderList(names []string) string {
	out := ""
	for index, name := range names {
		if index > 0 {
			out += ", "
		}
		out += "{" + name + "}"
	}
	return out
}
