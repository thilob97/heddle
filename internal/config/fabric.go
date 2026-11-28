// Fabrics anlegen, ändern und entfernen (config.py, Abschnitt „Fabrics").
package config

import (
	"strings"

	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// AddFabric entspricht config.add_fabric.
func AddFabric(db *store.DB, actor, name string, note *string) (roster.Value, error) {
	var entry roster.Value
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		if err := data.EnsureFabrics(); err != nil {
			return "", err
		}
		checked, err := roster.CheckFabricName(name)
		if err != nil {
			return "", err
		}
		name = checked
		known := fabricList(data)
		for _, candidate := range known {
			if candidate.Obj.At("name").Text == name {
				return "", failf("Fabric „%s“ gibt es schon; wähle einen anderen Namen", name)
			}
		}
		noteText := ""
		if note != nil {
			noteText, err = requiredText(roster.String(*note))
			if err != nil {
				return "", err
			}
		}
		noteText = strings.TrimSpace(noteText)
		entry = roster.Fields("name", roster.String(name), "note", roster.String(noteText))
		known = append(known, entry)
		data.Root().Set("fabrics", roster.List(known))
		return "Fabric " + name + " angelegt", nil
	})
	return entry, err
}

// EditFabric entspricht config.edit_fabric.
func EditFabric(db *store.DB, actor, name string, rename, note *string) (string, error) {
	message := ""
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		if err := data.EnsureFabrics(); err != nil {
			return "", err
		}
		entry, err := data.FabricObject(name)
		if err != nil {
			return "", err
		}
		target := name
		if rename != nil {
			candidate := strings.TrimSpace(*rename)
			if candidate == "" {
				return "", failf("Der neue Name ist leer")
			}
			if candidate != name {
				if name == roster.DefaultFabric {
					return "", failf("Fabric „%s“ lässt sich nicht umbenennen", roster.DefaultFabric)
				}
				target, err = roster.CheckFabricName(candidate)
				if err != nil {
					return "", err
				}
				for _, item := range fabricList(data) {
					if item.Obj.At("name").Text == target {
						return "", failf("Fabric „%s“ gibt es schon; wähle einen anderen Namen", target)
					}
				}
			}
		}
		oldNote, err := stringValue(entry.GetOr("note"))
		if err != nil {
			return "", err
		}
		finalNote := oldNote
		if note != nil {
			finalNote = strings.TrimSpace(*note)
		}
		changes := []string{}
		if target != name {
			changes = append(changes, "Name "+name+" → "+target)
			entry.Set("name", roster.String(target))
			teams, err := teamEntries(data)
			if err != nil {
				return "", err
			}
			for _, teamEntry := range teams {
				if !teamEntry.IsObject() {
					continue
				}
				if roster.FabricOfTeam(teamEntry) == name {
					teamEntry.Obj.Set("fabric", roster.String(target))
				}
			}
		}
		if finalNote != oldNote {
			changes = append(changes, "Notiz "+dash(oldNote)+" → "+dash(finalNote))
			entry.Set("note", roster.String(finalNote))
		}
		if len(changes) == 0 {
			return "", failf("Nichts zu ändern: nutze --rename oder --note")
		}
		message = "Fabric " + name + " geändert: " + joinChanges(changes)
		return message, nil
	})
	return message, err
}

// RemoveFabric entspricht config.remove_fabric.
func RemoveFabric(db *store.DB, actor, name string) (string, error) {
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		if err := data.EnsureFabrics(); err != nil {
			return "", err
		}
		entry, err := data.FabricObject(name)
		if err != nil {
			return "", err
		}
		if name == roster.DefaultFabric {
			return "", failf("Fabric „%s“ lässt sich nicht entfernen", roster.DefaultFabric)
		}
		assigned := []string{}
		teams, err := teamEntries(data)
		if err != nil {
			return "", err
		}
		for _, teamEntry := range teams {
			if !teamEntry.IsObject() || !teamEntry.Obj.GetOr("name").Truthy() {
				continue
			}
			if roster.FabricOfTeam(teamEntry) != name {
				continue
			}
			teamName, err := stringValue(teamEntry.Obj.GetOr("name"))
			if err != nil {
				return "", err
			}
			assigned = append(assigned, teamName)
		}
		if len(assigned) > 0 {
			return "", failf("Fabric %s hat noch Teams: %s – erst umhängen", name, strings.Join(assigned, ", "))
		}
		kept := []roster.Value{}
		for _, item := range fabricList(data) {
			if item.IsObject() && item.Obj == entry {
				continue
			}
			kept = append(kept, item)
		}
		data.Root().Set("fabrics", roster.List(kept))
		return "Fabric " + name + " entfernt", nil
	})
	return name, err
}

// fabricList entspricht `data["fabrics"]` nach ensure_fabrics.
func fabricList(data *roster.Data) []roster.Value {
	return append([]roster.Value{}, data.Root().GetOr("fabrics").ItemsOrNil()...)
}

// dash entspricht `wert or "—"`.
func dash(text string) string {
	if text == "" {
		return "—"
	}
	return text
}
