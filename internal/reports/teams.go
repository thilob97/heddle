// Team-Einträge aus dem Roster für Repos, Statistik und Kontext:
// Name, Fabric, Repos und Brief.
package reports

import (
	"strings"

	"github.com/thilob97/heddle/internal/jsonv"
	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// DefaultFabric ist der Standard-Fabric-Name.
const DefaultFabric = "standard"

// TeamSpec ist ein Team-Eintrag aus dem Roster.
type TeamSpec struct {
	Raw    *jsonv.Object
	Name   string
	Fabric string
	Repos  []string
	Brief  string
}

// teamField liest ein Feld eines Team-Eintrags; fehlt es, ist es nil.
func teamField(entry *jsonv.Object, key string) any {
	value, _ := entry.Get(key)
	return value
}

// LoadTeams entspricht `agents.load(required=False)` für die Team-Liste:
// fehlt der Roster, gibt es keine Teams. Eine Altform migriert roster.Load.
func LoadTeams(db *store.DB) ([]TeamSpec, error) {
	_, found, err := db.ConfigGet(store.RosterKey)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	data, err := roster.Load(db)
	if err != nil {
		return nil, err
	}
	parsed, err := jsonv.Parse(roster.Dump(roster.ObjectValue(data.Root())))
	if err != nil {
		return nil, err
	}
	rosterObject, ok := parsed.(*jsonv.Object)
	if !ok {
		return nil, failf("Roster ist kein JSON-Objekt")
	}
	teamsValue, _ := rosterObject.Get("teams")
	entries, ok := teamsValue.(jsonv.Array)
	if !ok {
		return nil, nil
	}
	var out []TeamSpec
	for _, value := range entries {
		entry, ok := value.(*jsonv.Object)
		if !ok {
			continue
		}
		spec := TeamSpec{Raw: entry}
		spec.Name = fieldText(teamField(entry, "name"))
		fabric := strings.TrimSpace(fieldText(teamField(entry, "fabric")))
		if fabric == "" {
			fabric = DefaultFabric
		}
		spec.Fabric = fabric
		spec.Brief = fieldText(teamField(entry, "brief"))
		if repos, ok := teamField(entry, "repos").(jsonv.Array); ok {
			for _, item := range repos {
				spec.Repos = append(spec.Repos, fieldText(item))
			}
		}
		out = append(out, spec)
	}
	return out, nil
}

// TeamRepos entspricht der Repo-Liste aller Team-Einträge für repos.known.
func TeamRepos(db *store.DB) ([]string, error) {
	teams, err := LoadTeams(db)
	if err != nil {
		return nil, err
	}
	var repos []string
	for _, team := range teams {
		repos = append(repos, team.Repos...)
	}
	return repos, nil
}

// FabricNames liefert die Fabric-Namen; standard steht vorn und existiert
// immer.
func FabricNames(db *store.DB) ([]string, error) {
	_, found, err := db.ConfigGet(store.RosterKey)
	if err != nil {
		return nil, err
	}
	var names []string
	if found {
		data, err := roster.Load(db)
		if err != nil {
			return nil, err
		}
		parsed, err := jsonv.Parse(roster.Dump(roster.ObjectValue(data.Root())))
		if err != nil {
			return nil, err
		}
		rosterObject, ok := parsed.(*jsonv.Object)
		if !ok {
			return nil, failf("Roster ist kein JSON-Objekt")
		}
		entries, _ := rosterObject.Get("fabrics")
		if list, ok := entries.(jsonv.Array); ok {
			seen := map[string]bool{}
			for _, value := range list {
				entry, ok := value.(*jsonv.Object)
				if !ok {
					continue
				}
				name := strings.TrimSpace(fieldText(teamField(entry, "name")))
				if name == "" || seen[name] {
					continue
				}
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	for _, name := range names {
		if name == DefaultFabric {
			// `standard` steht vorn, die übrigen in Roster-Reihenfolge.
			ordered := []string{DefaultFabric}
			for _, candidate := range names {
				if candidate != DefaultFabric {
					ordered = append(ordered, candidate)
				}
			}
			return ordered, nil
		}
	}
	return append([]string{DefaultFabric}, names...), nil
}

// TrimRepo entfernt abschließende Schrägstriche.
func TrimRepo(path string) string {
	return strings.TrimRight(path, "/")
}
