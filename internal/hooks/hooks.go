// Package hooks prüft die Nebenwirkungen, die jeder `fab`-Aufruf vor dem
// eigentlichen Befehl erledigt: den launchd-Wächter anlegen und den
// Wächter-Alarm im Index veröffentlichen. Solange heddle beides nicht selbst
// schreibt, meldet Pending, ob etwas zu tun ist; dann läuft der ganze Aufruf
// über die Python-CLI. Im Normalfall ist nichts zu tun und heddle antwortet
// selbst.
package hooks

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Label und Grenzwert wie in fabric/fablib/tick.py bzw. store.py.
const (
	Label       = "de.herdr.fabric.tick"
	tickAlarmMS = 5 * 60 * 1000
)

// Pending meldet, ob die Python-CLI vor dem Befehl etwas schreiben müsste.
// `home` ist der aufgelöste Datenordner, `program` die Python-CLI, auf die
// der launchd-Auftrag zeigt.
func Pending(db *sql.DB, home, program string) bool {
	return tickAgentPending(db, home, program) || tickAlarmPending(db)
}

func meta(db *sql.DB, key string) (string, bool) {
	var value sql.NullString
	err := db.QueryRow("SELECT value FROM meta WHERE key=?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) || err != nil {
		return "", false
	}
	return value.String, true
}

// tickAgentPending entspricht tick.ensure_installed: Würde der Aufruf den
// Auftrag anlegen oder reparieren?
func tickAgentPending(db *sql.DB, home, program string) bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("FAB_TICK_AUTOSTART")))
	switch raw {
	case "0", "false", "off", "no":
		return false
	}
	if runtime.GOOS != "darwin" {
		return false
	}
	if raw != "1" && raw != "true" && raw != "on" && raw != "yes" {
		real, err := filepath.EvalSymlinks(program)
		if err != nil {
			real = program
		}
		if strings.Contains(real, "/worktrees/") {
			return false
		}
	}
	if _, off := meta(db, "tick_off"); off {
		return false
	}
	standard := StandardHome()
	if home != standard {
		return false
	}
	data, err := os.ReadFile(PlistPath())
	if err != nil {
		return true
	}
	return plistHome(data) != standard
}

var plistHomeRE = regexp.MustCompile(`<key>FAB_HOME</key>\s*<string>([^<]*)</string>`)

func plistHome(data []byte) string {
	match := plistHomeRE.FindSubmatch(data)
	if match == nil {
		return ""
	}
	return string(match[1])
}

// StandardHome ist der Datenordner ohne FAB_HOME (absolut).
func StandardHome() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "herdr-app", "data", "fabric")
}

// PlistPath folgt FAB_LAUNCH_AGENTS_DIR wie tick.launch_agents_dir.
func PlistPath() string {
	dir := strings.TrimSpace(os.Getenv("FAB_LAUNCH_AGENTS_DIR"))
	if dir == "" {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, "Library", "LaunchAgents")
	} else if strings.HasPrefix(dir, "~/") {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, dir[2:])
	}
	abs, err := filepath.Abs(dir)
	if err == nil {
		dir = abs
	}
	return filepath.Join(dir, Label+".plist")
}

// tickAlarmPending entspricht _publish_tick_alarm: Kippt der veröffentlichte
// Wächter-Alarm (meta.tick_alarm_shown) gegenüber dem aktuellen Zustand?
func tickAlarmPending(db *sql.DB) bool {
	want := ""
	if raw, ok := meta(db, "last_tick"); ok {
		last, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if _, off := meta(db, "tick_off"); err == nil && !off {
			now, ok := nowMS()
			if !ok {
				return true // FAB_NOW unlesbar: die Python-CLI meldet den Fehler
			}
			if age := now - last; age > tickAlarmMS {
				want = strconv.FormatInt(last, 10)
			}
		}
	}
	shown, _ := meta(db, "tick_alarm_shown")
	return shown != want
}

// nowMS liest FAB_NOW wie fablib.clock: Millisekunden oder ISO-Zeit.
func nowMS() (int64, bool) {
	raw := strings.TrimSpace(os.Getenv("FAB_NOW"))
	if raw == "" {
		return time.Now().UnixMilli(), true
	}
	if value, err := strconv.ParseInt(raw, 10, 64); err == nil {
		return value, true
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999", "2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02"} {
		if parsed, err := time.ParseInLocation(layout, raw, time.Local); err == nil {
			return parsed.UnixMilli(), true
		}
	}
	return 0, false
}
