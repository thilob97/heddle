package cli

import (
	"runtime/debug"
	"strings"
)

// buildVersion setzt `make install` per -ldflags auf `git describe`.
var buildVersion string

// Version liefert „heddle <Datum> · <Commit>“ aus den Build-Infos. Ein
// Installationbuild setzt buildVersion per -ldflags auf `git describe`.
func Version() string {
	if buildVersion != "" {
		return buildVersion
	}
	date, commit := "unbekannt", "ohne Git"
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			switch setting.Key {
			case "vcs.time":
				date, _, _ = strings.Cut(setting.Value, "T")
			case "vcs.revision":
				if len(setting.Value) >= 7 {
					commit = setting.Value[:7]
				}
			}
		}
	}
	return "heddle " + date + " · " + commit
}
