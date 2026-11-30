//go:build windows

package proc

import (
	"os/exec"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

// stillActive ist der Exit-Code eines laufenden Prozesses (STILL_ACTIVE).
const stillActive = 259

// Detach startet den Prozess ohne Konsolenfenster und in einer neuen
// Prozessgruppe; ein späteres taskkill /T erfasst damit den ganzen Baum.
//
// CREATE_NO_WINDOW statt DETACHED_PROCESS: DETACHED_PROCESS gibt dem Kind
// keine Konsole, und Enkelprozesse eines über cmd.exe gestarteten Batchskripts
// (etwa ein Stub-Skript) verlieren dann ihre umgeleitete Standardausgabe.
// CREATE_NO_WINDOW unterdrückt das Fenster ebenso, lässt die geerbten
// Standard-Handles aber unangetastet.
func Detach(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP | windows.CREATE_NO_WINDOW
	cmd.SysProcAttr.HideWindow = true
}

// GroupTerm beendet den Prozessbaum; Windows kennt kein SIGTERM an Gruppen.
func GroupTerm(pgid int) { taskkill(pgid) }

// GroupKill beendet den Prozessbaum hart.
func GroupKill(pgid int) { taskkill(pgid) }

// GroupAlive prüft den Gruppenführer; Nachfahren deckt taskkill /T ab.
func GroupAlive(pgid int) bool { return Alive(pgid) }

// KillTree beendet einen Prozess samt Kindern.
func KillTree(pid int) { taskkill(pid) }

// Terminate beendet den Prozessbaum über taskkill; Windows kennt kein
// weiches SIGTERM an fremde Prozesse.
func Terminate(pid int) { taskkill(pid) }

// Alive prüft über PROCESS_QUERY_LIMITED_INFORMATION, ob die PID noch läuft.
// Fehlender Zugriff (fremder, höher berechtigter Prozess) gilt als „lebt“.
func Alive(pid int) bool {
	if pid <= 0 {
		return false
	}
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return err == windows.ERROR_ACCESS_DENIED
	}
	defer windows.CloseHandle(handle)
	var code uint32
	if err := windows.GetExitCodeProcess(handle, &code); err != nil {
		return false
	}
	return code == stillActive
}

func taskkill(pid int) {
	if pid <= 0 {
		return
	}
	cmd := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	_ = cmd.Run()
}
