// Das Schema der Ablage (Version 5) und die mitgelieferten Prompts und
// Vorlagen einer frischen Datenbank. Die Reihenfolge der Anweisungen
// bestimmt den Aufbau der Datei.
package store

// schemaStatements enthält das Schema in Anlage-Reihenfolge.
var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS tickets (
        id TEXT PRIMARY KEY,
        number INTEGER NOT NULL,
        data TEXT NOT NULL,
        title TEXT,
        status TEXT,
        parent TEXT,
        assignee TEXT,
        repo TEXT,
        branch TEXT,
        worktree TEXT,
        updated_at INTEGER,
        created_at INTEGER,
        waiting_mensch INTEGER NOT NULL DEFAULT 0,
        stall_rule TEXT,
        stall_attention INTEGER NOT NULL DEFAULT 0,
        stall_since INTEGER,
        stall_reason TEXT,
        stall_agent TEXT
    )`,
	"CREATE INDEX IF NOT EXISTS tickets_number ON tickets(number)",
	"CREATE INDEX IF NOT EXISTS tickets_status ON tickets(status)",
	"CREATE INDEX IF NOT EXISTS tickets_parent ON tickets(parent)",
	`CREATE TABLE IF NOT EXISTS comments (
        ticket TEXT NOT NULL,
        n INTEGER NOT NULL,
        at INTEGER,
        author TEXT,
        text TEXT,
        mentions TEXT,
        data TEXT,
        PRIMARY KEY (ticket, n)
    )`,
	`CREATE TABLE IF NOT EXISTS sessions (
        ticket TEXT NOT NULL,
        position INTEGER NOT NULL,
        data TEXT NOT NULL,
        PRIMARY KEY (ticket, position)
    )`,
	`CREATE TABLE IF NOT EXISTS attachments (
        ticket TEXT NOT NULL,
        position INTEGER NOT NULL,
        name TEXT,
        path TEXT,
        at INTEGER,
        data BLOB,
        mime TEXT,
        PRIMARY KEY (ticket, position)
    )`,
	`CREATE TABLE IF NOT EXISTS events (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        at INTEGER,
        kind TEXT,
        ticket TEXT,
        actor TEXT,
        target TEXT,
        text TEXT,
        reason TEXT
    )`,
	"CREATE INDEX IF NOT EXISTS events_ticket ON events(ticket)",
	"CREATE INDEX IF NOT EXISTS events_kind_text ON events(kind, text)",
	`CREATE TABLE IF NOT EXISTS counter (
        id INTEGER PRIMARY KEY CHECK (id = 1),
        value INTEGER NOT NULL
    )`,
	"CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT)",
	`CREATE TABLE IF NOT EXISTS read_models (
        key TEXT PRIMARY KEY,
        value TEXT NOT NULL,
        updated_at INTEGER NOT NULL
    )`,
	`CREATE TABLE IF NOT EXISTS autopilot_log (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        at INTEGER NOT NULL,
        line TEXT NOT NULL
    )`,
	`CREATE TABLE IF NOT EXISTS config (
        key TEXT PRIMARY KEY,
        value TEXT NOT NULL,
        updated_at INTEGER NOT NULL
    )`,
	`CREATE TABLE IF NOT EXISTS prompts (
        path TEXT PRIMARY KEY,
        text TEXT NOT NULL,
        updated_at INTEGER NOT NULL
    )`,
	`CREATE TABLE IF NOT EXISTS templates (
        name TEXT PRIMARY KEY,
        text TEXT NOT NULL,
        updated_at INTEGER NOT NULL
    )`,
	`CREATE TABLE IF NOT EXISTS workflows (
        name TEXT PRIMARY KEY,
        data TEXT NOT NULL,
        created_at INTEGER,
        updated_at INTEGER
    )`,
	`CREATE TABLE IF NOT EXISTS flow_runs (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        workflow TEXT NOT NULL,
        status TEXT NOT NULL,
        reason TEXT,
        dry INTEGER NOT NULL DEFAULT 0,
        data TEXT NOT NULL,
        started_at INTEGER,
        updated_at INTEGER
    )`,
	"CREATE INDEX IF NOT EXISTS flow_runs_workflow ON flow_runs(workflow)",
	"CREATE INDEX IF NOT EXISTS flow_runs_status ON flow_runs(status)",
	`CREATE TABLE IF NOT EXISTS flow_steps (
        run INTEGER NOT NULL,
        position INTEGER NOT NULL,
        node TEXT,
        kind TEXT,
        status TEXT,
        data TEXT,
        at INTEGER,
        PRIMARY KEY (run, position)
    )`,
	`CREATE TABLE IF NOT EXISTS pipeline_runs (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        ticket TEXT,
        repo TEXT,
        worktree TEXT,
        branch TEXT,
        head TEXT,
        trigger TEXT NOT NULL,
        state TEXT NOT NULL,
        started_at INTEGER,
        duration_ms INTEGER,
        reason TEXT
    )`,
	"CREATE INDEX IF NOT EXISTS pipeline_runs_ticket ON pipeline_runs(ticket)",
	"CREATE INDEX IF NOT EXISTS pipeline_runs_trigger ON pipeline_runs(trigger)",
	"CREATE INDEX IF NOT EXISTS pipeline_runs_state ON pipeline_runs(state)",
	`CREATE TABLE IF NOT EXISTS pipeline_steps (
        run INTEGER NOT NULL,
        position INTEGER NOT NULL,
        name TEXT,
        command TEXT,
        state TEXT,
        duration_ms INTEGER,
        exit_code INTEGER,
        stdout TEXT,
        stderr TEXT,
        PRIMARY KEY (run, position)
    )`,
}

// flowSchemaStatements enthält die Anweisungen für die Workflow-Tabellen.
var flowSchemaStatements = schemaStatements[17:22]

// pipelineSchemaStatements enthält die Anweisungen für die Pipeline-Tabellen.
var pipelineSchemaStatements = schemaStatements[22:]

// defaultPrompt ist ein mitgelieferter Prompt einer frischen Datenbank.
type defaultPrompt struct {
	Path string
	Text string
}

// defaultTemplate ist eine mitgelieferte Vorlage einer frischen Datenbank.
type defaultTemplate struct {
	Name string
	Text string
}

// freshPrompts sind die mitgelieferten Prompts in der Reihenfolge der
// Definition.
var freshPrompts = []defaultPrompt{
	{
		Path: "prompts/preamble.md",
		Text: "# Ticket {id}: {title}\n\n" +
			"Du bist {agent} ({role}) im Worktree {worktree} auf {branch} " +
			"(Basis {base}). Prüferin ist {reviewer}.\n",
	},
	{
		Path: "prompts/orchestrator.md",
		Text: "# Orchestrator\n\n" +
			"Du formulierst den Satz des Menschen zu ausführbarer Arbeit um und " +
			"verteilst sie an das Team. Du schreibst keinen Produktcode, du prüfst " +
			"nicht selbst und du nimmst nichts ab: `accept` und `reject` gehören " +
			"dem Menschen. Kein Merge, kein Push.\n\n" +
			"## Abnahmekriterien\n\n" +
			"Vor `heddle dispatch` legst du für jeden Punkt unter „## Abnahmekriterien“ " +
			"ein prüfbares Kriterium an: `heddle criterion add ID \"TEXT\" --step NAME " +
			"--from orchestrator`, wenn ein Schritt aus `.fabric/pipeline.json` ihn " +
			"belegt, sonst `--manual` (bestätigt der Mensch). Ohne Kriterien " +
			"verweigert `dispatch` das Verteilen.\n\n" +
			"## Lehren\n\n{lessons}\n\n## Kontext\n\n{context}\n",
	},
}

// freshTemplates sind die mitgelieferten Vorlagen in der Reihenfolge der
// Definition.
var freshTemplates = []defaultTemplate{
	{
		Name: "bug",
		Text: "# Fehlerbericht\n\n## Ziel\n{satz}\n\n## Kontext\n" +
			"Was ist passiert, was war erwartet, wie lässt es sich wiederholen?\n\n" +
			"## Abnahmekriterien\n- [ ] Der Fehler tritt nicht mehr auf\n" +
			"- [ ] Ein Test deckt den Fall ab\n\n## Grenzen\n" +
			"Nur den gemeldeten Fehler beheben, keine Umbauten.\n",
	},
	{
		Name: "feature",
		Text: "# Neues Feature\n\n## Ziel\n{satz}\n\n## Kontext\n" +
			"Wer braucht das, und warum ist es wertvoll?\n\n" +
			"## Abnahmekriterien\n- [ ] Das Verhalten ist umgesetzt\n" +
			"- [ ] Ein Test prüft das neue Verhalten\n\n## Grenzen\n" +
			"So klein wie möglich umsetzen, keine Nebenbaustellen.\n",
	},
	{
		Name: "refactor",
		Text: "# Umbau\n\n## Ziel\n{satz}\n\n## Kontext\n" +
			"Was ist heute umständlich, und was soll danach einfacher sein?\n\n" +
			"## Abnahmekriterien\n- [ ] Das Verhalten bleibt gleich\n" +
			"- [ ] Die bestehenden Tests laufen weiter\n\n## Grenzen\n" +
			"Kein neues Verhalten, nur die Struktur ändern.\n",
	},
	{
		Name: "chore",
		Text: "# Aufräumen\n\n## Ziel\n{satz}\n\n## Kontext\n" +
			"Welche Kleinigkeit soll weg oder aktuell gehalten werden?\n\n" +
			"## Abnahmekriterien\n- [ ] Die Änderung ist erledigt\n" +
			"- [ ] Nichts anderes verhält sich anders\n\n## Grenzen\n" +
			"Nur diese Kleinigkeit, kein Umbau.\n",
	},
}

// SchemaDump liefert das SQLite-Schema einer Ablage in der Form von
// `sqlite3 .schema`: Tabellen und Indizes in Anlage-Reihenfolge, je Anweisung
// ein Semikolon und ein Zeilenumbruch.
func SchemaDump(path string) ([]byte, error) {
	conn, err := openPath(path)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	rows, err := conn.Query("SELECT sql FROM sqlite_master WHERE sql IS NOT NULL ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []byte
	for rows.Next() {
		var statement string
		if err := rows.Scan(&statement); err != nil {
			return nil, err
		}
		out = append(out, statement...)
		out = append(out, ';', '\n')
	}
	return out, rows.Err()
}
