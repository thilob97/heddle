package cli

import (
	"fmt"
	"runtime/debug"
	"strings"
)

// Build-Angaben setzt `make install` per -ldflags.
var (
	buildVersion string
	buildDate    string
	buildCommit  string
)

// Version liefert „heddle <Version> · <Datum> · <Commit>“; fehlende Angaben
// kommen aus den Build-Infos, sonst aus festen Ersatztexten.
func Version() string {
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
	return "heddle " + version + " · " + date + " · " + commit
}

// cmdVersion: `version` – Version, Build-Datum und Commit.
func cmdVersion(args []string, env Env) error {
	p, err := parse(args, spec{})
	if err != nil || len(p.rest) > 0 {
		return errUsage
	}
	fmt.Fprintln(env.Stdout, Version())
	return nil
}

func init() { register("version", cmdVersion) }
