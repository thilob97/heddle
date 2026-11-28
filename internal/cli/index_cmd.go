// `index`: Lesemodelle in fabric.db neu erzeugen – wie cli.cmd_index.
package cli

import (
	"fmt"

	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/pyjson"
	"github.com/thilob97/heddle/internal/store"
)

func init() { register("index", cmdIndex) }

// cmdIndex: `index` – baut die Nutzlast unter der Sperre, schreibt sie als
// `read_models.index` und zählt `meta.rev` in derselben Transaktion hoch.
func cmdIndex(args []string, env Env) error {
	p, err := parse(args, spec{})
	if err != nil || len(p.rest) > 0 {
		return errDelegate
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()

	var payload *pyjson.Object
	err = db.Locked(func(tx *store.Tx) error {
		built, err := index.Build(db)
		if err != nil {
			return err
		}
		payload = built
		text, err := pyjson.MarshalLine(payload)
		if err != nil {
			return err
		}
		if err := db.WriteReadModel(tx, store.ReadModelKeyIndex, text); err != nil {
			return err
		}
		_, err = db.BumpRev(tx)
		return err
	})
	if err != nil {
		return asUserError(err)
	}
	rev, err := db.MetaRevision()
	if err != nil {
		return err
	}

	fmt.Fprintf(env.Stdout, "fabric.db/read_models: %d Tickets, %d Inbox-Einträge, %d Ereignisse (meta.rev %d)\n",
		payloadLen(payload, "tickets"), payloadLen(payload, "inbox"),
		payloadLen(payload, "events"), rev)
	return nil
}

func payloadLen(payload *pyjson.Object, key string) int {
	value, _ := payload.Get(key)
	switch typed := value.(type) {
	case pyjson.Array:
		return len(typed)
	case []any:
		return len(typed)
	}
	return 0
}
