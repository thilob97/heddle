// Vorschau-Instanzen je Worktree (fablib/preview.py): eigener Home-Ordner,
// eigener Core und eigene Screenshots unter /tmp/heddle-preview/<ID>.
//
// Portiert sind der Zustand, das Beenden und die Mod-Prüfung, weil `accept`,
// `close` und `drop` sie brauchen. `preview start|shot` samt Demo-Daten bleibt
// bei der Python-CLI (siehe ROADMAP-Bericht): dort steckt das Seeden einer
// eigenen Datenbank und Fensterkonfiguration, das kein Git-Ablauf ist.
package preview

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/thilob97/heddle/internal/envconfig"
)

// Werte aus fablib/preview.py.
const (
	App          = "herdr-app"
	HC           = "hc"
	STOPTimeout  = 5.0
	CheckTimeout = 600
	RootMax      = 8
	SessionMax   = 10
	MarkerEnv    = "HEDDLE_PREVIEW_ID"
)

var copyItems = []string{"settings.json", "keys.json", "layouts", "mods", "fabric"}

// Root entspricht preview.root.
func Root(ticketID string) string {
	base := envconfig.Get("HEDDLE_PREVIEW_ROOT")
	if base == "" {
		base = filepath.Join(string(filepath.Separator), "tmp", "heddle-preview")
	}
	return filepath.Join(base, shortID(ticketID, RootMax, ""))
}

// shortID entspricht preview._short_id.
func shortID(ticketID string, limit int, prefix string) string {
	text := prefix + ticketID
	if len(text) <= limit {
		return text
	}
	sum := sha1.Sum([]byte(ticketID))
	digest := hex.EncodeToString(sum[:])
	base := prefix
	if base == "" {
		base = "p"
	}
	keep := limit - len(base)
	if keep < 0 {
		keep = 0
	}
	if keep > len(digest) {
		keep = len(digest)
	}
	return base + digest[:keep]
}

// Home entspricht preview.home.
func Home(ticketID string) string { return filepath.Join(Root(ticketID), "home") }

// HeddleHome entspricht preview.heddle_home.
func HeddleHome(ticketID string) string {
	return filepath.Join(Home(ticketID), "data", "fabric")
}

// StatePath entspricht preview.state_path.
func StatePath(ticketID string) string {
	return filepath.Join(Root(ticketID), "preview.json")
}

// State ist preview.json als offene Map (die Python-CLI schreibt mehr Felder).
type State map[string]any

// LoadState entspricht preview.load_state; fehlende oder kaputte Dateien
// ergeben nil.
func LoadState(ticketID string) State {
	data, err := os.ReadFile(StatePath(ticketID))
	if err != nil {
		return nil
	}
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	object, ok := raw.(map[string]any)
	if !ok {
		return nil
	}
	return State(object)
}

// SessionName entspricht preview._session_name.
func SessionName(ticketID string) string {
	readable := "heddlep-" + regexp.MustCompile(`[^a-z0-9]`).ReplaceAllString(strings.ToLower(ticketID), "-")
	if len(readable) <= SessionMax {
		return readable
	}
	sum := sha1.Sum([]byte(ticketID))
	return "heddlep" + hex.EncodeToString(sum[:])[:SessionMax-4]
}

// environment entspricht preview.environment.
func environment(state State) []string {
	removed := map[string]bool{
		"HC_TERMINAL_SOCKET": true, "HC_SCOPE": true,
		"HC_TERMINAL_ID": true, "HEDDLE_ROSTER": true,
	}
	env := []string{}
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if removed[key] {
			continue
		}
		env = append(env, entry)
	}
	set := func(key string, value any) {
		text, ok := value.(string)
		if !ok || text == "" {
			return
		}
		env = append(env, key+"="+text)
	}
	set("HOME", state["userhome"])
	set("HERDR_APP_HOME", state["home"])
	set("HEDDLE_HOME", state["heddle_home"])
	env = append(env, "HEDDLE_TICK_AUTOSTART=0")
	set("HC_SESSION", state["session"])
	if marker, ok := state["marker"].(string); ok && marker != "" {
		env = append(env, MarkerEnv+"="+marker)
	}
	return env
}

func pidOf(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed <= 0 || float64(int(typed)) != typed {
			return 0, false
		}
		return int(typed), true
	case int:
		return typed, typed > 0
	case int64:
		return int(typed), typed > 0
	case json.Number:
		number, err := typed.Int64()
		if err != nil || number <= 0 {
			return 0, false
		}
		return int(number), true
	case string:
		number, err := strconv.Atoi(strings.TrimSpace(typed))
		if err != nil || number <= 0 {
			return 0, false
		}
		return number, true
	}
	return 0, false
}

// pidAlive entspricht preview._pid_alive.
func pidAlive(pid any) bool {
	value, ok := pidOf(pid)
	if !ok {
		return false
	}
	process, err := os.FindProcess(value)
	if err != nil {
		return false
	}
	err = process.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}
	return errors.Is(err, syscall.EPERM)
}

// processStarted entspricht preview._process_started.
func processStarted(pid int) (string, bool) {
	command := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(pid))
	var stdout bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &bytes.Buffer{}
	if err := command.Run(); err != nil {
		return "", false
	}
	text := strings.TrimSpace(stdout.String())
	return text, text != ""
}

// processGroup entspricht preview._process_group.
func processGroup(pid int) (int, bool) {
	group, err := syscall.Getpgid(pid)
	if err != nil {
		return 0, false
	}
	return group, true
}

// processMarker entspricht preview._process_marker: Linux liest /proc, macOS
// gibt fremde Umgebungen nicht heraus.
func processMarker(pid int) (bool, string) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if err != nil {
		return false, ""
	}
	prefix := []byte(MarkerEnv + "=")
	for _, entry := range bytes.Split(data, []byte{0}) {
		if bytes.HasPrefix(entry, prefix) {
			return true, string(entry[len(prefix):])
		}
	}
	return true, ""
}

// processCwd entspricht preview._process_cwd.
func processCwd(pid int) (string, bool) {
	command := exec.Command("lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn")
	var stdout bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &bytes.Buffer{}
	if err := command.Run(); err != nil {
		return "", false
	}
	for _, line := range strings.Split(stdout.String(), "\n") {
		if strings.HasPrefix(line, "n") && len(line) > 1 {
			return resolvePath(line[1:]), true
		}
	}
	return "", false
}

// owned entspricht preview._owned: Prozessgruppe nur, wenn die gespeicherte
// PID noch der eigene Prozess ist.
func owned(state State) (int, bool) {
	pid, ok := pidOf(state["pid"])
	if !ok || !pidAlive(pid) {
		return 0, false
	}
	started, ok := state["started"].(string)
	if !ok || started == "" {
		return 0, false
	}
	liveStarted, ok := processStarted(pid)
	if !ok || liveStarted != started {
		return 0, false
	}
	group, ok := processGroup(pid)
	if !ok {
		return 0, false
	}
	stored, ok := pidOf(state["pgid"])
	if !ok || group != stored {
		return 0, false
	}
	marker, ok := state["marker"].(string)
	if !ok || marker == "" {
		return 0, false
	}
	readable, live := processMarker(pid)
	if readable {
		if live != marker {
			return 0, false
		}
	} else {
		home, ok := state["home"].(string)
		if !ok || home == "" {
			return 0, false
		}
		cwd, ok := processCwd(pid)
		if !ok || cwd != resolvePath(home) {
			return 0, false
		}
	}
	return group, true
}

// signalGroup entspricht preview._signal_group.
func signalGroup(pgid int, sig syscall.Signal) {
	_ = syscall.Kill(-pgid, sig)
}

// terminate entspricht preview._terminate; ein Hinweis bedeutet, dass nichts
// signalisiert wurde.
func terminate(state State) string {
	pid, ok := pidOf(state["pid"])
	if !ok || !pidAlive(pid) {
		return ""
	}
	group, ownedOK := owned(state)
	if !ownedOK {
		return fmt.Sprintf("PID %d gehört nicht mehr zur Vorschau; kein Signal gesendet", pid)
	}
	signalGroup(group, syscall.SIGTERM)
	deadline := time.Now().Add(time.Duration(STOPTimeout * float64(time.Second)))
	for time.Now().Before(deadline) {
		if _, still := owned(state); !still {
			return ""
		}
		time.Sleep(100 * time.Millisecond)
	}
	if _, still := owned(state); still {
		signalGroup(group, syscall.SIGKILL)
	}
	return ""
}

// detail entspricht preview._detail.
func detail(stdout, stderr string, code int) string {
	text := strings.TrimSpace(stderr)
	if text == "" {
		text = strings.TrimSpace(stdout)
	}
	if text == "" {
		text = fmt.Sprintf("Exit %d", code)
	}
	return text
}

// Stop entspricht preview.stop: Prozess beenden, Core stoppen, Ordner
// entfernen. Der Hinweis geht wie bei Python nach stderr.
func Stop(ticketID string) (State, error) {
	state := LoadState(ticketID)
	base := Root(ticketID)
	if state == nil {
		if !isDir(base) {
			return nil, fmt.Errorf("%s: keine Vorschau", ticketID)
		}
		state = State{
			"ticket":      ticketID,
			"pid":         nil,
			"session":     SessionName(ticketID),
			"home":        Home(ticketID),
			"userhome":    filepath.Join(base, "userhome"),
			"heddle_home": HeddleHome(ticketID),
			"log":         filepath.Join(base, "app.log"),
		}
	}
	if notice := terminate(state); notice != "" {
		fmt.Fprintf(os.Stderr, "%s: %s\n", ticketID, notice)
	}
	home, _ := state["home"].(string)
	cwd := base
	if isDir(home) {
		cwd = home
	}
	command := exec.Command(HC, "server", "stop")
	command.Dir = cwd
	command.Env = environment(state)
	command.Stdout = &bytes.Buffer{}
	command.Stderr = &bytes.Buffer{}
	_ = command.Run()
	_ = os.RemoveAll(base)
	return state, nil
}

// ModReport entspricht dem Dict aus preview.check_mods.
type ModReport struct {
	OK     bool
	State  string
	Output string
	Mods   []ModRow
}

// ModRow ist eine Zeile von `herdr-app check`.
type ModRow struct {
	Name   string
	Path   string
	OK     bool
	Output string
}

// CheckMods entspricht preview.check_mods.
func CheckMods(repoTop string) ModReport {
	folder := filepath.Join(repoTop, "mods")
	names := []string{}
	if entries, err := os.ReadDir(folder); err == nil {
		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			if isFile(filepath.Join(folder, entry.Name(), "main.js")) {
				names = append(names, entry.Name())
			}
		}
	}
	sort.Strings(names)
	rows := []ModRow{}
	lines := []string{}
	for _, name := range names {
		path, _ := filepath.Abs(filepath.Join(folder, name))
		command := exec.Command(App, "check", path)
		command.Dir = repoTop
		var output bytes.Buffer
		command.Stdout = &output
		command.Stderr = &output
		done := make(chan error, 1)
		if err := command.Start(); err != nil {
			rows = []ModRow{{Name: App, Path: "", OK: false, Output: "herdr-app ist nicht im PATH"}}
			lines = []string{"herdr-app ist nicht im PATH"}
			break
		}
		go func() { done <- command.Wait() }()
		var runErr error
		timedOut := false
		select {
		case runErr = <-done:
		case <-time.After(time.Duration(CheckTimeout) * time.Second):
			_ = command.Process.Kill()
			<-done
			timedOut = true
		}
		text := strings.TrimSpace(output.String())
		ok := runErr == nil && !timedOut
		if timedOut {
			text = fmt.Sprintf("Timeout nach %d s", CheckTimeout)
		}
		rows = append(rows, ModRow{Name: name, Path: path, OK: ok, Output: text})
		if ok {
			lines = append(lines, "mods/"+name+": ok")
		} else {
			line := "mods/" + name + ": rot"
			if text != "" {
				line += "\n" + text
			}
			lines = append(lines, line)
		}
	}
	passed := true
	for _, row := range rows {
		if !row.OK {
			passed = false
		}
	}
	state := "fail"
	if passed {
		state = "pass"
	}
	return ModReport{OK: passed, State: state, Output: strings.Join(lines, "\n"), Mods: rows}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func resolvePath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}
