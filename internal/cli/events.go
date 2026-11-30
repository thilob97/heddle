package cli

import (
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/thilob97/heddle/internal/index"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

func init() { register("events", cmdEvents) }

// defaultEventLimit ist die Vorgabe für `--limit`; 0 liefert alle.
const defaultEventLimit = 300

// cmdEvents: `events [ID] [--limit N] [--json]` zeigt den Verlauf.
func cmdEvents(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"},
		values: []string{"--limit"}})
	if err != nil || len(p.rest) > 1 {
		return errUsage
	}
	limit := defaultEventLimit
	if text, ok := p.values["--limit"]; ok {
		n, err := strconv.Atoi(text)
		if err != nil || n < 0 {
			return errUsage
		}
		limit = n
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	var rows []store.Event
	if len(p.rest) == 1 {
		rows, err = db.EventRowsForTicket(p.rest[0], nil)
	} else {
		rows, err = db.EventRows()
	}
	if err != nil {
		return err
	}
	if limit > 0 && len(rows) > limit {
		rows = rows[len(rows)-limit:]
	}
	if p.switches["--json"] {
		text, err := jsonv.MarshalString(index.EventObjects(rows))
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	for _, row := range rows {
		fmt.Fprintf(env.Stdout, "%s  %-8s  %-6s  %s\n",
			eventTime(row.At), eventColumn(row.Kind), eventColumn(row.Ticket),
			eventColumn(row.Text))
	}
	return nil
}

// eventTime formatiert den Zeitstempel lokal; fehlende Angaben werden „—“.
func eventTime(at sql.NullInt64) string {
	if !at.Valid {
		return "—"
	}
	return time.UnixMilli(at.Int64).Format("2006-01-02 15:04")
}

// eventColumn liefert einen Textwert oder „—“ für fehlende Angaben.
func eventColumn(value sql.NullString) string {
	if !value.Valid {
		return "—"
	}
	return value.String
}
