// Package envconfig liest heddles Konfigurationsdatei und beantwortet
// Umgebungsvariablen mit der Reihenfolge Umgebung > Datei > Standard.
//
// Die Datei liegt unter `$HEDDLE_CONFIG`, sonst unter
// `${XDG_CONFIG_HOME:-~/.config}/heddle/config.toml`. Jeder Schlüssel ist der
// kleingeschriebene Variablenname ohne `HEDDLE_`; Testschalter bleiben reine
// Umgebungsvariablen.
package envconfig

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"
)

// Source benennt die Herkunft eines wirksamen Werts.
type Source string

const (
	// SourceEnv: die Umgebungsvariable ist gesetzt und nicht leer.
	SourceEnv Source = "env"
	// SourceFile: der Wert kommt aus der Konfigurationsdatei.
	SourceFile Source = "datei"
	// SourceDefault: es gilt der eingebaute Standard.
	SourceDefault Source = "standard"
)

type kind int

const (
	kindString kind = iota
	kindNumber
	// kindToggle ist tick_autostart: eine Zeichenkette (auto/on/off …) oder
	// ein TOML-Wahrheitswert (true → "1", false → "0").
	kindToggle
)

type keySpec struct {
	name        string
	env         string
	kind        kind
	path        bool
	defaultText string
	defaultFunc func() string
}

// keys ist der vollständige Satz konfigurierbarer Variablen, alphabetisch.
// Reine Testschalter (HEDDLE_TEST_*, HEDDLE_NOW, HEDDLE_TICK_NO_*,
// HEDDLE_PREVIEW_ID, HEDDLE_FALLBACK) fehlen bewusst.
var keys = []keySpec{
	{name: "claude_json", env: "HEDDLE_CLAUDE_JSON", kind: kindString, path: true, defaultText: "~/.claude.json"},
	{name: "claude_projects", env: "HEDDLE_CLAUDE_PROJECTS", kind: kindString, path: true, defaultText: "~/.claude/projects"},
	{name: "hc", env: "HEDDLE_HC", kind: kindString, path: true},
	{name: "herdr_app", env: "HEDDLE_HERDR_APP", kind: kindString, path: true},
	{name: "home", env: "HEDDLE_HOME", kind: kindString, path: true, defaultFunc: defaultHomePath},
	{name: "launch_agents_dir", env: "HEDDLE_LAUNCH_AGENTS_DIR", kind: kindString, path: true, defaultText: "~/Library/LaunchAgents"},
	{name: "lock_timeout", env: "HEDDLE_LOCK_TIMEOUT", kind: kindNumber, defaultText: "30"},
	{name: "omp_sessions", env: "HEDDLE_OMP_SESSIONS", kind: kindString, path: true, defaultText: "~/.omp/agent/sessions"},
	{name: "preview_root", env: "HEDDLE_PREVIEW_ROOT", kind: kindString, path: true, defaultFunc: defaultPreviewRootPath},
	{name: "systemd_user_dir", env: "HEDDLE_SYSTEMD_USER_DIR", kind: kindString, path: true, defaultFunc: systemdUserDirDefault},
	{name: "tick_autostart", env: "HEDDLE_TICK_AUTOSTART", kind: kindToggle, defaultText: "auto"},
	{name: "verify_stall", env: "HEDDLE_VERIFY_STALL", kind: kindNumber, defaultText: "600"},
	{name: "verify_wait", env: "HEDDLE_VERIFY_WAIT", kind: kindNumber, defaultText: "1800"},
	{name: "wake_retry_delay", env: "HEDDLE_WAKE_RETRY_DELAY", kind: kindNumber, defaultText: "5"},
}

var byEnv = func() map[string]*keySpec {
	out := make(map[string]*keySpec, len(keys))
	for i := range keys {
		out[keys[i].env] = &keys[i]
	}
	return out
}()

// Value ist ein wirksamer Wert samt Herkunft.
type Value struct {
	Key    string `json:"key"`
	Env    string `json:"env"`
	Value  string `json:"value"`
	Source Source `json:"source"`
}

var cache struct {
	sync.Mutex
	path   string
	loaded bool
	values map[string]string
	err    error
}

// Path liefert den Pfad der Konfigurationsdatei. Er hängt nur von der
// Umgebung ab; die Datei muss nicht existieren.
func Path() string {
	raw := os.Getenv("HEDDLE_CONFIG")
	if raw == "" {
		raw = filepath.Join(defaultConfigDir(), "config.toml")
	}
	raw = expand(raw)
	if absolute, err := filepath.Abs(raw); err == nil {
		return absolute
	}
	return raw
}

// Load liest die Konfigurationsdatei einmal je Prozess. Eine fehlende Datei
// ist kein Fehler; unlesbare oder ungültige Dateien schon.
func Load() error { return load() }

// Reset verwirft den Zwischenspeicher. Nur für Tests und nach `config init`.
func Reset() {
	cache.Lock()
	defer cache.Unlock()
	cache.path = ""
	cache.loaded = false
	cache.values = nil
	cache.err = nil
}

func load() error {
	path := Path()
	cache.Lock()
	defer cache.Unlock()
	if cache.loaded && cache.path == path {
		return cache.err
	}
	values, err := readFile(path)
	cache.path = path
	cache.loaded = true
	cache.values = values
	cache.err = err
	return err
}

func readFile(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("%s: %s", path, errorReason(err))
	}
	var raw map[string]any
	if _, err := toml.Decode(string(data), &raw); err != nil {
		return nil, fmt.Errorf("%s: %s", path, strings.TrimSpace(err.Error()))
	}
	names := make([]string, 0, len(raw))
	for name := range raw {
		names = append(names, name)
	}
	sort.Strings(names)
	known := make(map[string]*keySpec, len(keys))
	for i := range keys {
		known[keys[i].name] = &keys[i]
	}
	values := map[string]string{}
	for _, name := range names {
		spec, ok := known[name]
		if !ok {
			return nil, fmt.Errorf("%s: unbekannter Schlüssel %q", path, name)
		}
		value, err := convert(path, spec, raw[name])
		if err != nil {
			return nil, err
		}
		values[name] = value
	}
	return values, nil
}

func convert(path string, spec *keySpec, raw any) (string, error) {
	switch spec.kind {
	case kindString:
		text, ok := raw.(string)
		if !ok {
			return "", typeError(path, spec, "eine Zeichenkette")
		}
		if spec.path {
			text = expand(text)
		}
		return text, nil
	case kindNumber:
		switch number := raw.(type) {
		case int64:
			return strconv.FormatFloat(float64(number), 'f', -1, 64), nil
		case float64:
			return strconv.FormatFloat(number, 'f', -1, 64), nil
		default:
			return "", typeError(path, spec, "eine Zahl")
		}
	case kindToggle:
		switch value := raw.(type) {
		case string:
			return value, nil
		case bool:
			if value {
				return "1", nil
			}
			return "0", nil
		default:
			return "", typeError(path, spec, "eine Zeichenkette oder ein Wahrheitswert")
		}
	}
	return "", typeError(path, spec, "einen bekannten Typ")
}

func typeError(path string, spec *keySpec, want string) error {
	return fmt.Errorf("%s: Schlüssel %q erwartet %s", path, spec.name, want)
}

func errorReason(err error) string {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err.Error()
	}
	return err.Error()
}

// Get liefert den wirksamen Wert: eine nichtleere Umgebungsvariable, sonst
// der Dateiwert, sonst "" (den Standard setzt der Aufrufer). Für Variablen,
// die nicht konfigurierbar sind, wird nur die Umgebung gelesen.
func Get(env string) string {
	if value := os.Getenv(env); value != "" {
		return value
	}
	spec, ok := byEnv[env]
	if !ok {
		return ""
	}
	_ = load()
	cache.Lock()
	defer cache.Unlock()
	return cache.values[spec.name]
}

// Standard liefert den Dateiwert ohne Einfluss der Umgebungsvariable. Damit
// backen launchd-Plist und systemd-Unit den Datenort ein, den auch ein Start
// ohne Shell-Umgebung liest. ok ist false, wenn die Datei den Schlüssel nicht
// setzt.
func Standard(env string) (string, bool) {
	spec, ok := byEnv[env]
	if !ok {
		return "", false
	}
	if err := load(); err != nil {
		return "", false
	}
	cache.Lock()
	defer cache.Unlock()
	value := cache.values[spec.name]
	if value == "" {
		return "", false
	}
	return value, true
}

// Values liefert jeden konfigurierbaren Schlüssel mit wirksamem Wert und
// Herkunft, alphabetisch.
func Values() ([]Value, error) {
	if err := load(); err != nil {
		return nil, err
	}
	cache.Lock()
	fileValues := cache.values
	cache.Unlock()
	out := make([]Value, 0, len(keys))
	for i := range keys {
		spec := &keys[i]
		if value := os.Getenv(spec.env); value != "" {
			out = append(out, Value{Key: spec.name, Env: spec.env, Value: value, Source: SourceEnv})
			continue
		}
		if value := fileValues[spec.name]; value != "" {
			out = append(out, Value{Key: spec.name, Env: spec.env, Value: value, Source: SourceFile})
			continue
		}
		out = append(out, Value{Key: spec.name, Env: spec.env, Value: defaultText(spec), Source: SourceDefault})
	}
	return out, nil
}

func defaultText(spec *keySpec) string {
	text := spec.defaultText
	if spec.defaultFunc != nil {
		text = spec.defaultFunc()
	}
	if spec.path {
		return expand(text)
	}
	return text
}

// Template ist die kommentierte Vorlage für `heddle config init`: jeder
// Schlüssel steht auskommentiert mit seinem Standard.
func Template() string {
	var out strings.Builder
	out.WriteString("# heddle – Konfiguration\n")
	out.WriteString("#\n")
	out.WriteString("# Reihenfolge: Umgebungsvariable (HEDDLE_…) vor dieser Datei vor dem\n")
	out.WriteString("# eingebauten Standard. `heddle config show` zeigt Wert und Quelle.\n")
	out.WriteString("# Pfade dürfen mit ~ beginnen.\n")
	for i := range keys {
		spec := &keys[i]
		out.WriteString("\n")
		fmt.Fprintf(&out, "# %s\n", spec.env)
		switch spec.kind {
		case kindNumber:
			fmt.Fprintf(&out, "# %s = %s\n", spec.name, templateDefault(spec))
		default:
			fmt.Fprintf(&out, "# %s = %q\n", spec.name, templateDefault(spec))
		}
	}
	return out.String()
}

func templateDefault(spec *keySpec) string {
	if spec.defaultText != "" {
		return spec.defaultText
	}
	return defaultText(spec)
}

// Init schreibt die Vorlage. Eine vorhandene Datei bleibt ohne force
// unberührt.
func Init(force bool) (string, error) {
	path := Path()
	if _, err := os.Stat(path); err == nil && !force {
		return "", fmt.Errorf("%s: Datei existiert bereits (--force überschreibt)", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("%s: %s", path, errorReason(err))
	}
	if err := os.WriteFile(path, []byte(Template()), 0o644); err != nil {
		return "", fmt.Errorf("%s: %s", path, errorReason(err))
	}
	Reset()
	return path, nil
}

func systemdUserDirDefault() string {
	if base := os.Getenv("XDG_CONFIG_HOME"); base != "" {
		return expand(filepath.Join(base, "systemd", "user"))
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	return filepath.Join(home, ".config", "systemd", "user")
}

func expand(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return path
	}
	if strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

// HomeDefault liefert den eingebauten Datenordner des Systems.
func HomeDefault() string { return defaultHomePath() }
