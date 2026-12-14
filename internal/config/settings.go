// Einstellungen des Rosters setzen.
package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// expandSettingPath löst ein führendes `~` auf.
func expandSettingPath(path string) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", failf("Home-Ordner nicht ermittelbar: %s", err.Error())
		}
		return filepath.Join(home, strings.TrimPrefix(path, "~")), nil
	}
	return path, nil
}

// Tick-Keys in der Reihenfolge von config.TICK_KEYS.
var tickKeys = []string{
	"tick_doing_minutes",
	"tick_mention_minutes",
	"tick_review_minutes",
	"tick_blocked_minutes",
	"tick_retry_minutes",
}

// orchestratorKeys hält die Orchestrator-Schlüssel samt Reihenfolge und
// Obergrenze.
var orchestratorKeys = []struct {
	Key   string
	Field string
	Max   int
}{
	{"orchestrator_dispatches", "dispatches", 100},
	{"orchestrator_idle_minutes", "idle_minutes", roster.TickMaxMinutes},
}

// Settings sind die erlaubten Schlüssel in der Reihenfolge der Fehlermeldung.
var Settings = func() []string {
	keys := []string{"max_sessions", "reviewer", "orchestrator_argv",
		"max_sessions_total", "max_verify", "context_limit", "attachment_cache", "require_criteria"}
	keys = append(keys, tickKeys...)
	for _, entry := range orchestratorKeys {
		keys = append(keys, entry.Key)
	}
	return keys
}()

// SetSetting setzt einen Roster-Schlüssel.
func SetSetting(db *store.DB, actor, key, value string, team *string) (string, error) {
	text := ""
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		raw := value
		if team != nil && *team != "" && !isOrchestratorKey(key) {
			return "", failf("--team gilt nur für %s", orchestratorKeyList())
		}
		root := data.Root()
		switch key {
		case "max_sessions":
			number, err := roster.CheckSessionsText(raw, "max_sessions")
			if err != nil {
				return "", err
			}
			first, _ := data.FirstTeam()
			old := root.GetOr("max_sessions")
			if first.IsObject() {
				if candidate := first.Obj.GetOr("max_sessions"); candidate.Kind != roster.NullKind {
					old = candidate
				}
				first.Obj.Set("max_sessions", roster.Integer(number))
			}
			root.Set("max_sessions", roster.Integer(number))
			oldText, err := valueText(old)
			if err != nil {
				return "", err
			}
			text = "max_sessions: " + oldText + " → " + strconv.Itoa(number)
		case "reviewer":
			name := strings.TrimSpace(raw)
			first, _ := data.FirstTeam()
			members := []roster.Value{}
			if first.IsObject() {
				members = first.Obj.GetOr("members").ItemsOrNil()
			}
			names, err := roster.MemberNames(members)
			if err != nil {
				return "", err
			}
			if !contains(names, name) {
				return "", failf("reviewer muss ein Agent aus dem Roster sein („%s“ fehlt); im Roster: %s", name, rosterNames(names))
			}
			if first.IsObject() {
				first.Obj.Set("reviewer", roster.String(name))
			}
			root.Set("reviewer", roster.String(name))
			text = "reviewer: " + name
		case "orchestrator_argv":
			argv, err := roster.ParseArgv(raw, "orchestrator_argv")
			if err != nil {
				return "", err
			}
			first, _ := data.FirstTeam()
			if first.IsObject() {
				roster.TeamOrchestrator(first.Obj).Set("argv", roster.StringList(argv))
			}
			orchestrator := roster.OrchestratorObject(root)
			orchestrator.Set("argv", roster.StringList(argv))
			text = "orchestrator_argv: " + strings.Join(argv, " ")
		case "max_sessions_total":
			number, err := roster.CheckTotalSessionsText(raw)
			if err != nil {
				return "", err
			}
			old, _ := root.Get(roster.GlobalKey)
			root.Set(roster.GlobalKey, roster.Integer(number))
			oldText, err := valueOrDash(old)
			if err != nil {
				return "", err
			}
			text = "max_sessions_total: " + oldText + " → " + strconv.Itoa(number)
		case "max_verify":
			number, err := roster.CheckVerifyText(raw, "max_verify")
			if err != nil {
				return "", err
			}
			old := root.GetOr("max_verify")
			root.Set("max_verify", roster.Integer(number))
			oldText, err := valueOrDash(old)
			if err != nil {
				return "", err
			}
			text = "max_verify: " + oldText + " → " + strconv.Itoa(number)
		case "require_criteria":
			var flag bool
			switch strings.ToLower(strings.TrimSpace(raw)) {
			case "true", "on", "an", "1", "ja":
				flag = true
			case "false", "off", "aus", "0", "nein":
				flag = false
			default:
				return "", failf("require_criteria braucht an oder aus, nicht %s", raw)
			}
			old := root.GetOr(key)
			root.Set(key, roster.Boolean(flag))
			oldText, err := valueOrDash(old)
			if err != nil {
				return "", err
			}
			text = "require_criteria: " + oldText + " → " + strconv.FormatBool(flag)
		case "attachment_cache":
			value := strings.TrimSpace(raw)
			if value == "" {
				return "", failf("attachment_cache braucht einen absoluten Pfad")
			}
			if strings.HasPrefix(value, "~") {
				expanded, err := expandSettingPath(value)
				if err != nil {
					return "", err
				}
				value = expanded
			}
			if !filepath.IsAbs(value) {
				return "", failf("attachment_cache muss ein absoluter Pfad sein, nicht %s", raw)
			}
			old := root.GetOr(key)
			root.Set(key, roster.String(value))
			oldText, err := valueOrDash(old)
			if err != nil {
				return "", err
			}
			text = "attachment_cache: " + oldText + " → " + value
		case "context_limit":
			number, err := roster.CheckContextLimitText(raw)
			if err != nil {
				return "", err
			}
			if number > 0 && number < roster.ContextMinLimit {
				return "", failf("context_limit muss 0 (aus) oder mindestens %d sein, damit der Hinweis „%s“ vollständig bleibt, nicht %d",
					roster.ContextMinLimit, roster.ContextShortHint, number)
			}
			old, _ := root.Get(key)
			root.Set(key, roster.Integer(number))
			oldText, err := valueOrDash(old)
			if err != nil {
				return "", err
			}
			text = "context_limit: " + oldText + " → " + strconv.Itoa(number)
		default:
			if contains(tickKeys, key) {
				number, err := strconv.Atoi(strings.TrimSpace(raw))
				if err != nil {
					return "", failf("%s muss eine ganze Zahl zwischen 0 und %d sein", key, roster.TickMaxMinutes)
				}
				if number < 0 || number > roster.TickMaxMinutes {
					return "", failf("%s muss zwischen 0 und %d liegen, nicht %d", key, roster.TickMaxMinutes, number)
				}
				old := root.GetOr(key)
				root.Set(key, roster.Integer(number))
				oldText, err := valueOrDash(old)
				if err != nil {
					return "", err
				}
				text = key + ": " + oldText + " → " + strconv.Itoa(number)
				break
			}
			spec, found := orchestratorSpec(key)
			if !found {
				return "", failf("Unbekannte Einstellung „%s“; erlaubt: %s", key, strings.Join(Settings, ", "))
			}
			number, err := strconv.Atoi(strings.TrimSpace(raw))
			if err != nil {
				return "", failf("%s muss eine ganze Zahl zwischen 0 und %d sein", key, spec.Max)
			}
			if number < 0 || number > spec.Max {
				return "", failf("%s muss zwischen 0 und %d liegen, nicht %d", key, spec.Max, number)
			}
			var entry *roster.Object
			if team != nil && *team != "" {
				var err error
				entry, err = data.TeamObject(roster.String(*team))
				if err != nil {
					return "", err
				}
			} else {
				first, ok := data.FirstTeam()
				if ok && first.IsObject() {
					entry = first.Obj
				}
			}
			if entry == nil || !entry.GetOr("name").IsTruthy() {
				return "", failf("Kein Team im Roster; heddle team add …")
			}
			orchestrator := roster.TeamOrchestrator(entry)
			old := orchestrator.GetOr(spec.Field)
			orchestrator.Set(spec.Field, roster.Integer(number))
			oldText, err := valueOrDash(old)
			if err != nil {
				return "", err
			}
			teamName, err := entry.GetOr("name").ScalarText()
			if err != nil {
				return "", err
			}
			text = key + " (" + teamName + "): " + oldText + " → " + strconv.Itoa(number)
		}
		if err := syncDerived(data); err != nil {
			return "", err
		}
		return text, nil
	})
	return text, err
}

// isOrchestratorKey entspricht `key in ORCHESTRATOR_KEYS`.
func isOrchestratorKey(key string) bool {
	_, found := orchestratorSpec(key)
	return found
}

func orchestratorSpec(key string) (struct {
	Key   string
	Field string
	Max   int
}, bool) {
	for _, entry := range orchestratorKeys {
		if entry.Key == key {
			return entry, true
		}
	}
	return struct {
		Key   string
		Field string
		Max   int
	}{}, false
}

func orchestratorKeyList() string {
	keys := make([]string, len(orchestratorKeys))
	for index, entry := range orchestratorKeys {
		keys[index] = entry.Key
	}
	return strings.Join(keys, ", ")
}

// valueText entspricht `f"{wert}"` für alte Einstellungswerte.
func valueText(value roster.Value) (string, error) {
	if value.Kind == roster.ObjectKind || value.Kind == roster.ArrayKind {
		return string(roster.Dump(value)), nil
	}
	return value.ScalarText()
}

// valueOrDash entspricht `wert if wert is not None else "—"`.
func valueOrDash(value roster.Value) (string, error) {
	if value.Kind == roster.NullKind {
		return "—", nil
	}
	return valueText(value)
}

// rosterNames entspricht `", ".join(names) or "keine"`.
func rosterNames(names []string) string {
	if len(names) == 0 {
		return "keine"
	}
	return strings.Join(names, ", ")
}
