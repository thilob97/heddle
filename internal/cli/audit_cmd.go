// `audit export` und `audit verify`: Das Ledger für Dritte exportieren
// (`heddle.audit/1`, mit SHA-256-Kette über alle Ereignisse) und einen
// Export später gegen die Ablage prüfen.
package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/thilob97/heddle/internal/audit"
	"github.com/thilob97/heddle/internal/clock"
)

func init() { register("audit", cmdAudit) }

func cmdAudit(args []string, env Env) error {
	if len(args) == 0 {
		return errUsage
	}
	switch args[0] {
	case "export":
		return auditExport(args[1:], env)
	case "verify":
		return auditVerify(args[1:], env)
	}
	return errUsage
}

// auditExport: `audit export [--ticket IDS] [--since DATUM] [--format json|markdown|pdf] [--out PFAD]`.
func auditExport(args []string, env Env) error {
	p, err := parse(args, spec{values: []string{"--ticket", "--since", "--format", "--out"}})
	if err != nil || len(p.rest) != 0 {
		return errUsage
	}
	format := p.values["--format"]
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "markdown" && format != "pdf" {
		return errUsage
	}
	out, hasOut := p.values["--out"]
	if format == "pdf" && !hasOut {
		return UserError{"PDF braucht --out PFAD"}
	}
	now, err := clock.NowMS()
	if err != nil {
		return err
	}
	options := audit.Options{Generator: "heddle " + Version(), GeneratedAt: now}
	if raw := strings.TrimSpace(p.values["--since"]); raw != "" {
		day, err := time.Parse("2006-01-02", raw)
		if err != nil {
			return UserError{"--since erwartet ein Datum wie 2026-12-01"}
		}
		options.Since = day.UnixMilli()
	}
	for _, id := range strings.Split(p.values["--ticket"], ",") {
		if id = strings.TrimSpace(id); id != "" {
			options.Tickets = append(options.Tickets, id)
		}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	report, err := audit.Build(db, options)
	if err != nil {
		return ticketError(err)
	}
	var data []byte
	switch format {
	case "markdown":
		data = []byte(report.Markdown())
	case "pdf":
		data = report.PDF()
	default:
		if data, err = report.JSON(); err != nil {
			return err
		}
	}
	if !hasOut {
		_, err := env.Stdout.Write(data)
		return err
	}
	if dir := filepath.Dir(out); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	if err := os.WriteFile(out, data, 0o644); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Audit-Export geschrieben: %s (%d Tickets, %d Ereignisse, Kettenkopf %s)\n",
		out, len(report.Tickets), report.Total, shortHash(report.Head))
	return nil
}

// auditVerify: `audit verify DATEI [--json]`.
func auditVerify(args []string, env Env) error {
	p, err := parse(args, spec{})
	if err != nil || len(p.rest) != 1 {
		return errUsage
	}
	data, err := os.ReadFile(p.rest[0])
	if err != nil {
		return UserError{"Datei nicht lesbar: " + p.rest[0]}
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	defer db.Close()
	finding, err := audit.Verify(db, data)
	if err != nil {
		return UserError{err.Error()}
	}
	if !finding.OK() {
		return UserError{"Audit-Export ungültig: " + strings.Join(finding.Problems, "; ")}
	}
	line := fmt.Sprintf("Audit-Export gültig: %d Ereignisse geprüft, Kette bis #%d unverändert (Kettenkopf %s)",
		finding.Events, finding.LastID, shortHash(finding.Head))
	if finding.Newer > 0 {
		line += fmt.Sprintf("; seither %d neue Ereignisse", finding.Newer)
	}
	fmt.Fprintln(env.Stdout, line)
	return nil
}

func shortHash(hash string) string {
	if len(hash) > 12 {
		return hash[:12]
	}
	return hash
}
