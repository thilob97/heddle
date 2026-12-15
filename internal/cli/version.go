package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/thilob97/heddle/internal/contract"
	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/store"
)

// Features sind Fähigkeiten, die Oberflächen (heddle-tui, Mods, Extension)
// vor der Nutzung prüfen können. Nur anhängen, nie umbenennen.
var Features = []string{"criteria", "evidence", "accept_force", "migrations", "require_criteria", "version_json", "evidence_export", "audit_export"}

// Build-Angaben setzt `make install` per -ldflags.
var (
	buildVersion string
	buildDate    string
	buildCommit  string
)

// Version liefert „heddle <Version> · <Datum> · <Commit>“; fehlende Angaben
// kommen aus den Build-Infos, sonst aus festen Ersatztexten.
func Version() string {
	version, date, commit := buildInfo()
	return "heddle " + version + " · " + date + " · " + commit
}

// ContractHash ist der SHA-256 des Befehlskatalogs (`heddle commands --json`).
// Ändert sich der CLI-Vertrag, ändert sich der Hash.
func ContractHash() string {
	sum := sha256.Sum256(contract.Catalog())
	return hex.EncodeToString(sum[:])
}

// VersionJSON ist der Handshake für Oberflächen: Version, Schema, Vertrag
// und Fähigkeiten.
func VersionJSON() *jsonv.Object {
	version, date, commit := buildInfo()
	features := jsonv.Array{}
	for _, feature := range Features {
		features = append(features, feature)
	}
	return jsonv.New().
		Set("name", "heddle").
		Set("version", version).
		Set("date", date).
		Set("commit", commit).
		Set("schema", int64(store.SchemaVersion)).
		Set("contract", ContractHash()).
		Set("features", features)
}

// buildInfo liest Version, Datum und Commit mit Ersatztexten.
func buildInfo() (string, string, string) {
	version, date, commit := buildVersion, buildDate, buildCommit
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.time":
				if date == "" {
					date, _, _ = strings.Cut(setting.Value, "T")
				}
			case "vcs.revision":
				if commit == "" && len(setting.Value) >= 7 {
					commit = setting.Value[:7]
				}
			}
		}
	}
	if version == "" {
		version = "devel"
	}
	if date == "" {
		date = "unbekannt"
	}
	if commit == "" {
		commit = "ohne Git"
	}
	return version, date, commit
}

// cmdVersion: `version [--json]` – Version, Build-Datum und Commit; mit
// --json zusätzlich Schema, Vertrags-Hash und Fähigkeiten.
func cmdVersion(args []string, env Env) error {
	p, err := parse(args, spec{switches: []string{"--json"}})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	if p.switches["--json"] {
		text, err := jsonv.MarshalString(VersionJSON())
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, text)
		return nil
	}
	fmt.Fprintln(env.Stdout, Version())
	return nil
}

func init() { register("version", cmdVersion) }
