// `settings set`.
package cli

import (
	"fmt"

	"github.com/thilob97/heddle/internal/config"
	"github.com/thilob97/heddle/internal/lifecycle"
	"github.com/thilob97/heddle/internal/store"
)

func init() { register("settings", cmdSettings) }

// cmdSettings setzt einen Einstellungswert und schreibt bei geändertem
// Cache-Pfad die Lesemodelle neu.
func cmdSettings(args []string, env Env) error {
	if len(args) == 0 || args[0] != "set" {
		return errUsage
	}
	p, err := parse(args[1:], spec{values: []string{"--team", "--from"}})
	if err != nil {
		return errUsage
	}
	if len(p.rest) != 2 || !present(p, "--from") {
		return errUsage
	}
	actor, err := writeActor(p)
	if err != nil {
		return err
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	text, err := config.SetSetting(db, actor, p.rest[0], p.rest[1], optional(p, "--team"))
	if err != nil {
		return configError(err)
	}
	if p.rest[0] == store.AttachmentCacheSetting {
		// Lesemodelle tragen den absoluten Cache-Pfad; neu schreiben legt
		// die Dateien am neuen Ort an und stellt die Pfade um.
		if err := db.Locked(func(tx *store.Tx) error {
			return lifecycle.RegenerateAll(db, tx)
		}); err != nil {
			return err
		}
	}
	fmt.Fprintln(env.Stdout, text)
	return nil
}
