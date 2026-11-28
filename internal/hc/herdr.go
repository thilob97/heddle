// Herdrs Fenster: gemeinsamer Space „Fabric“ und ein Tab je Agent – wie
// fablib/herdr.py. Ein selbst gestartetes Terminal erscheint genau dann im
// Fenster, wenn es beim Start die Labels `herdr.space` und `herdr.tab` trägt.
package hc

import (
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

// Space ist der gemeinsame Space im Fenster.
const Space = "Fabric"

const (
	renameWait = 2 * time.Second
	renamePoll = 100 * time.Millisecond
)

// herdrRun entspricht herdr._run samt seinen Fehlermeldungen.
func herdrRun(args []string) (command, error) {
	result, err := run("herdr-app", args, 10*time.Second)
	if err != nil {
		switch err.(type) {
		case errNotFound:
			return command{}, &HerdrError{Msg: "herdr-app ist nicht im PATH"}
		case errTimeout:
			return command{}, &HerdrError{Msg: "herdr-app " + joinArgs(args) + " hat zu lange gedauert"}
		}
		return command{}, &HerdrError{Msg: "herdr-app: " + err.Error()}
	}
	return result, nil
}

func joinArgs(args []string) string {
	text := ""
	for index, arg := range args {
		if index > 0 {
			text += " "
		}
		text += arg
	}
	return text
}

// Spaces entspricht herdr.spaces: alle Spaces des laufenden Fensters.
func Spaces() ([]pyjson.Value, error) {
	result, err := herdrRun([]string{"ls"})
	if err != nil {
		return nil, err
	}
	if result.code != 0 {
		return nil, &HerdrError{Msg: "herdr-app ls: " + detail(result)}
	}
	raw := result.stdout
	if raw == "" {
		raw = "{}"
	}
	value, err := pyjson.Decode([]byte(raw))
	if err != nil {
		return nil, &HerdrError{Msg: "herdr-app ls liefert kein JSON"}
	}
	rows := []pyjson.Value{}
	for _, row := range value.Obj.GetOr("spaces").ItemsOrNil() {
		if !row.IsObject() || !row.Obj.GetOr("id").Truthy() {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// savedSpace entspricht herdr._saved_space.
func savedSpace(db *store.DB) (string, error) {
	raw, ok, err := db.MetaValue("herdr_space")
	if err != nil {
		return "", err
	}
	if !ok || raw == "" {
		return "", nil
	}
	return raw, nil
}

// saveSpace entspricht herdr._save_space: store.meta_set in der laufenden
// Transaktion.
func saveSpace(tx *store.Tx, space string) error {
	_, err := tx.Exec(
		"INSERT INTO meta(key,value) VALUES (?,?) "+
			"ON CONFLICT(key) DO UPDATE SET value=excluded.value", "herdr_space", space)
	return err
}

// newID entspricht herdr._new_id: `prefix + secrets.token_hex(16)`.
func newID(prefix string) (string, error) {
	buffer := make([]byte, 16)
	if _, err := rand.Read(buffer); err != nil {
		return "", &HerdrError{Msg: "herdr-app: " + err.Error()}
	}
	return prefix + hex.EncodeToString(buffer), nil
}

// Placement sind Space- und frische Tab-ID für einen Agentenstart.
type Placement struct {
	Space    string
	Tab      string
	NewSpace bool
}

// Placement entspricht herdr.placement.
func PlacementFor(db *store.DB, tx *store.Tx) (Placement, error) {
	listed, err := Spaces()
	if err != nil {
		return Placement{}, err
	}
	saved, err := savedSpace(db)
	if err != nil {
		return Placement{}, err
	}
	known := map[string]bool{}
	for _, row := range listed {
		known[row.Obj.GetOr("id").Text] = true
	}
	tab, err := newID("tb")
	if err != nil {
		return Placement{}, err
	}
	if saved != "" && known[saved] {
		return Placement{Space: saved, Tab: tab}, nil
	}
	for _, row := range listed {
		name := row.Obj.GetOr("name")
		if name.Kind == pyjson.StringKind && name.Text == Space {
			space := row.Obj.GetOr("id").Text
			if err := saveSpace(tx, space); err != nil {
				return Placement{}, err
			}
			return Placement{Space: space, Tab: tab}, nil
		}
	}
	space := saved
	if space == "" {
		space, err = newID("sp")
		if err != nil {
			return Placement{}, err
		}
	}
	if err := saveSpace(tx, space); err != nil {
		return Placement{}, err
	}
	// Kein gelisteter Space passt: Herdr legt ihn beim Übernehmen an, also
	// wird er umbenannt (auch wenn die gemerkte ID weiterverwendet wird).
	return Placement{Space: space, Tab: tab, NewSpace: true}, nil
}

// Labels entspricht herdr.labels.
func Labels(placement Placement) [][2]string {
	return [][2]string{
		{"herdr.space", placement.Space},
		{"herdr.tab", placement.Tab},
	}
}

// Finish entspricht herdr.finish: Space und Tab nach der Übernahme benennen,
// kurz auf Herdr warten.
func Finish(placement Placement, tabName string) error {
	var first error
	if placement.NewSpace {
		if err := rename("space.rename", placement.Space, Space); err != nil {
			first = err
		}
	}
	if err := rename("tab.rename", placement.Tab, tabName); err != nil {
		if first == nil {
			first = err
		}
	}
	return first
}

// rename entspricht herdr._rename: bis zu zwei Sekunden erneut versuchen.
func rename(command, target, name string) error {
	args := []string{"do", command, "--id", target, "--name", name}
	deadline := time.Now().Add(renameWait)
	for {
		result, err := herdrRun(args)
		if err != nil {
			return err
		}
		if result.code == 0 {
			return nil
		}
		if !time.Now().Before(deadline) {
			return &HerdrError{Msg: "herdr-app " + command + ": " + detail(result)}
		}
		time.Sleep(renamePoll)
	}
}
