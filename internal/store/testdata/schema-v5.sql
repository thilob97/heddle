CREATE TABLE tickets (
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
    );
CREATE INDEX tickets_number ON tickets(number);
CREATE INDEX tickets_status ON tickets(status);
CREATE INDEX tickets_parent ON tickets(parent);
CREATE TABLE comments (
        ticket TEXT NOT NULL,
        n INTEGER NOT NULL,
        at INTEGER,
        author TEXT,
        text TEXT,
        mentions TEXT,
        data TEXT,
        PRIMARY KEY (ticket, n)
    );
CREATE TABLE sessions (
        ticket TEXT NOT NULL,
        position INTEGER NOT NULL,
        data TEXT NOT NULL,
        PRIMARY KEY (ticket, position)
    );
CREATE TABLE attachments (
        ticket TEXT NOT NULL,
        position INTEGER NOT NULL,
        name TEXT,
        path TEXT,
        at INTEGER,
        data BLOB,
        mime TEXT,
        PRIMARY KEY (ticket, position)
    );
CREATE TABLE events (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        at INTEGER,
        kind TEXT,
        ticket TEXT,
        actor TEXT,
        target TEXT,
        text TEXT,
        reason TEXT
    );
CREATE TABLE sqlite_sequence(name,seq);
CREATE INDEX events_ticket ON events(ticket);
CREATE INDEX events_kind_text ON events(kind, text);
CREATE TABLE counter (
        id INTEGER PRIMARY KEY CHECK (id = 1),
        value INTEGER NOT NULL
    );
CREATE TABLE meta (key TEXT PRIMARY KEY, value TEXT);
CREATE TABLE read_models (
        key TEXT PRIMARY KEY,
        value TEXT NOT NULL,
        updated_at INTEGER NOT NULL
    );
CREATE TABLE autopilot_log (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        at INTEGER NOT NULL,
        line TEXT NOT NULL
    );
CREATE TABLE config (
        key TEXT PRIMARY KEY,
        value TEXT NOT NULL,
        updated_at INTEGER NOT NULL
    );
CREATE TABLE prompts (
        path TEXT PRIMARY KEY,
        text TEXT NOT NULL,
        updated_at INTEGER NOT NULL
    );
CREATE TABLE templates (
        name TEXT PRIMARY KEY,
        text TEXT NOT NULL,
        updated_at INTEGER NOT NULL
    );
CREATE TABLE workflows (
        name TEXT PRIMARY KEY,
        data TEXT NOT NULL,
        created_at INTEGER,
        updated_at INTEGER
    );
CREATE TABLE flow_runs (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        workflow TEXT NOT NULL,
        status TEXT NOT NULL,
        reason TEXT,
        dry INTEGER NOT NULL DEFAULT 0,
        data TEXT NOT NULL,
        started_at INTEGER,
        updated_at INTEGER
    );
CREATE INDEX flow_runs_workflow ON flow_runs(workflow);
CREATE INDEX flow_runs_status ON flow_runs(status);
CREATE TABLE flow_steps (
        run INTEGER NOT NULL,
        position INTEGER NOT NULL,
        node TEXT,
        kind TEXT,
        status TEXT,
        data TEXT,
        at INTEGER,
        PRIMARY KEY (run, position)
    );
CREATE TABLE pipeline_runs (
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
    );
CREATE INDEX pipeline_runs_ticket ON pipeline_runs(ticket);
CREATE INDEX pipeline_runs_trigger ON pipeline_runs(trigger);
CREATE INDEX pipeline_runs_state ON pipeline_runs(state);
CREATE TABLE pipeline_steps (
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
    );
