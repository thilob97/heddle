package cli

import (
	"runtime/debug"
	"strings"
)

// Version liefert „heddle <Datum> · <Commit>“ aus den Build-Infos.
func Version() string {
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
