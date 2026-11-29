// Blaupausen und Agenten anlegen, ändern und entfernen (config.py,
// Abschnitte „Blaupausen" und „Agenten (Legacy)").
package config

import (
	"strings"

	"github.com/thilob97/heddle/internal/roster"
	"github.com/thilob97/heddle/internal/store"
)

// AddBlueprint entspricht config.add_blueprint.
func AddBlueprint(db *store.DB, actor, name, role string, color *string, argvJSON string, promptText *string) (roster.Value, error) {
	var entry roster.Value
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		added, err := addBlueprint(db, tx, data, name, role, color, argvJSON, promptText)
		if err != nil {
			return "", err
		}
		entry = added
		if err := syncLegacy(data); err != nil {
			return "", err
		}
		return describeAdded("Blaupause", added)
	})
	return entry, err
}

// EditBlueprint entspricht config.edit_blueprint.
func EditBlueprint(db *store.DB, actor, name string, rename, role, color, argvJSON, promptText *string) (string, error) {
	message := ""
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		changes, target, err := editBlueprint(db, tx, data, name, rename, role, color, argvJSON, promptText)
		if err != nil {
			return "", err
		}
		if err := syncLegacy(data); err != nil {
			return "", err
		}
		message = "Blaupause „" + target + "“ geändert: " + joinChanges(changes)
		return "Blaupause " + name + " geändert: " + joinChanges(changes), nil
	})
	return message, err
}

// RemoveBlueprint entspricht config.remove_blueprint.
func RemoveBlueprint(db *store.DB, actor, name string) (string, error) {
	rel := ""
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		entry, err := data.BlueprintObject(roster.String(name))
		if err != nil {
			return "", err
		}
		used, err := blueprintTeams(data, name)
		if err != nil {
			return "", err
		}
		if len(used) > 0 {
			return "", failf("Blaupause „%s“ wird im Team „%s“ genutzt und kann nicht entfernt werden", name, used[0])
		}
		if rel, err = promptPathOf(entry, name); err != nil {
			return "", err
		}
		entries, err := blueprints(data)
		if err != nil {
			return "", err
		}
		if err := removeEntry(data.Root(), "blueprints", entries, entry); err != nil {
			return "", err
		}
		if err := syncLegacy(data); err != nil {
			return "", err
		}
		return "Blaupause " + name + " entfernt; Prompt " + rel + " bleibt", nil
	})
	return rel, err
}

// AddAgent entspricht config.add: eine Blaupause plus Mitgliedschaft im
// ersten Team.
func AddAgent(db *store.DB, actor, name, role string, color *string, argvJSON string, promptText *string) (roster.Value, error) {
	var entry roster.Value
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		added, err := addBlueprint(db, tx, data, name, role, color, argvJSON, promptText)
		if err != nil {
			return "", err
		}
		entry = added
		first, ok := data.FirstTeam()
		if ok && first.IsObject() {
			members := first.Obj.GetOr("members")
			items := members.ItemsOrNil()
			if !members.IsList() {
				items = []roster.Value{}
			}
			membersValue, _ := added.Obj.Get("name")
			items = append(items, roster.Fields("blueprint", membersValue))
			first.Obj.Set("members", roster.List(items))
		}
		if err := syncLegacy(data); err != nil {
			return "", err
		}
		return describeAdded("Agent", added)
	})
	return entry, err
}

// EditAgent entspricht config.edit.
func EditAgent(db *store.DB, actor, name string, rename, role, color, argvJSON, promptText *string) (string, error) {
	message := ""
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		changes, target, err := editBlueprint(db, tx, data, name, rename, role, color, argvJSON, promptText)
		if err != nil {
			return "", err
		}
		if err := syncLegacy(data); err != nil {
			return "", err
		}
		message = "Agent „" + target + "“ geändert: " + joinChanges(changes)
		return "Agent " + name + " geändert: " + joinChanges(changes), nil
	})
	return message, err
}

// RemoveAgent entspricht config.remove.
func RemoveAgent(db *store.DB, actor, name string) (string, error) {
	rel := ""
	err := Update(db, actor, func(tx *store.Tx, data *roster.Data) (string, error) {
		entry, err := data.BlueprintObject(roster.String(name))
		if err != nil {
			return "", err
		}
		live, err := checkedLive()
		if err != nil {
			return "", err
		}
		reasons, err := busyReasons(db, data, name, live)
		if err != nil {
			return "", err
		}
		used, err := blueprintTeams(data, name)
		if err != nil {
			return "", err
		}
		teams, err := teamEntries(data)
		if err != nil {
			return "", err
		}
		for _, teamEntry := range teams {
			if !teamEntry.IsObject() {
				continue
			}
			reviewer, err := stringValue(teamEntry.Obj.GetOr("reviewer"))
			if err != nil {
				return "", err
			}
			if reviewer == name {
				reasons = append(reasons, "ist als Prüfer im Roster eingetragen (reviewer)")
				break
			}
		}
		if len(used) > 1 {
			reasons = append(reasons, "wird in mehreren Teams genutzt: "+strings.Join(used, ", "))
		}
		if len(reasons) > 0 {
			return "", failf("Agent „%s“ kann nicht entfernt werden:\n- %s", name, strings.Join(reasons, "\n- "))
		}
		if rel, err = promptPathOf(entry, name); err != nil {
			return "", err
		}
		for _, teamEntry := range teams {
			if !teamEntry.IsObject() {
				continue
			}
			members := teamEntry.Obj.GetOr("members")
			if !members.IsList() {
				continue
			}
			kept := []roster.Value{}
			for _, member := range members.Items {
				if member.IsObject() {
					value, ok := member.Obj.Get("blueprint")
					if ok && value.Kind == roster.StringKind && value.Text == name {
						continue
					}
				}
				kept = append(kept, member)
			}
			teamEntry.Obj.Set("members", roster.List(kept))
		}
		entries, err := blueprints(data)
		if err != nil {
			return "", err
		}
		if err := removeEntry(data.Root(), "blueprints", entries, entry); err != nil {
			return "", err
		}
		if err := syncLegacy(data); err != nil {
			return "", err
		}
		return "Agent " + name + " entfernt; Prompt " + rel + " bleibt", nil
	})
	return rel, err
}

// addBlueprint entspricht config._add_blueprint.
func addBlueprint(db *store.DB, tx *store.Tx, data *roster.Data, name, role string, color *string, argvJSON string, promptText *string) (roster.Value, error) {
	checked, err := roster.CheckName(name)
	if err != nil {
		return roster.Value{}, err
	}
	name = checked
	role, err = roster.CheckRole(role)
	if err != nil {
		return roster.Value{}, err
	}
	argv, err := roster.ParseArgv(argvJSON, "--argv-json")
	if err != nil {
		return roster.Value{}, err
	}
	entries, err := blueprints(data)
	if err != nil {
		return roster.Value{}, err
	}
	known := []string{}
	for _, entry := range entries {
		if !entry.IsObject() || !entry.Obj.GetOr("name").Truthy() {
			continue
		}
		text, err := entry.Obj.GetOr("name").PyStr()
		if err != nil {
			return roster.Value{}, err
		}
		known = append(known, text)
	}
	for _, candidate := range known {
		if candidate == name {
			return roster.Value{}, failf("„%s“ gibt es schon; nimm einen anderen Namen oder heddle blueprint edit %s", name, name)
		}
	}
	value := ""
	if color != nil {
		value, err = roster.CheckColor(*color)
		if err != nil {
			return roster.Value{}, err
		}
	} else {
		value, err = roster.NextColor(entries)
		if err != nil {
			return roster.Value{}, err
		}
	}
	rel := "prompts/" + name + ".md"
	if promptText != nil {
		if err := db.PromptSet(tx, rel, *promptText); err != nil {
			return roster.Value{}, err
		}
	} else {
		_, found, err := db.PromptGet(rel)
		if err != nil {
			return roster.Value{}, err
		}
		if !found {
			text := strings.NewReplacer("{name}", name, "{role}", role).Replace(TEMPLATE)
			if err := db.PromptSet(tx, rel, text); err != nil {
				return roster.Value{}, err
			}
		}
	}
	entry := roster.Fields(
		"name", roster.String(name),
		"role", roster.String(role),
		"color", roster.String(value),
		"prompt", roster.String(rel),
		"argv", roster.StringList(argv),
	)
	entries = append(entries, entry)
	setList(data.Root(), "blueprints", entries)
	return entry, nil
}

// editBlueprint entspricht config._edit_blueprint.
func editBlueprint(db *store.DB, tx *store.Tx, data *roster.Data, name string, rename, role, color, argvJSON, promptText *string) ([]string, string, error) {
	entries, err := blueprints(data)
	if err != nil {
		return nil, "", err
	}
	entry, err := data.BlueprintObject(roster.String(name))
	if err != nil {
		return nil, "", err
	}
	target := name
	if rename != nil {
		candidate := strings.TrimSpace(*rename)
		if candidate == "" {
			return nil, "", failf("Der neue Name ist leer")
		}
		if candidate != name {
			target, err = roster.CheckName(candidate)
			if err != nil {
				return nil, "", err
			}
			for _, item := range entries {
				if item.IsObject() && equalName(item.Obj, target) {
					return nil, "", failf("Agent „%s“ gibt es schon; wähle einen anderen Namen", target)
				}
			}
			used, err := blueprintTeams(data, name)
			if err != nil {
				return nil, "", err
			}
			if len(used) > 0 {
				live, err := checkedLive()
				if err != nil {
					return nil, "", err
				}
				reasons, err := busyReasons(db, data, name, live)
				if err != nil {
					return nil, "", err
				}
				if len(reasons) > 0 {
					return nil, "", failf("Agent „%s“ kann nicht umbenannt werden:\n- %s", name, strings.Join(reasons, "\n- "))
				}
			}
		}
	}
	currentRel, err := promptPathOf(entry, name)
	if err != nil {
		return nil, "", err
	}
	finalRel := currentRel
	moveFrom, moveTo := "", ""
	defaultRel := "prompts/" + name + ".md"
	if target != name && currentRel == defaultRel {
		finalRel = "prompts/" + target + ".md"
		_, found, err := db.PromptGet(finalRel)
		if err != nil {
			return nil, "", err
		}
		if found && promptText == nil {
			return nil, "", failf(
				"Prompt %s gibt es schon; wähle einen anderen Namen oder gib mit --prompt-text einen neuen Text",
				finalRel)
		}
		moveFrom, moveTo = currentRel, finalRel
	}

	changes := []string{}
	if role != nil {
		value, err := roster.CheckRole(*role)
		if err != nil {
			return nil, "", err
		}
		old := entry.GetOr("role")
		if old.Kind != roster.StringKind || old.Text != value {
			text, err := displayValue(old)
			if err != nil {
				return nil, "", err
			}
			changes = append(changes, "Rolle "+text+" → "+value)
		}
		entry.Set("role", roster.String(value))
	}
	if color != nil {
		value, err := roster.CheckColor(*color)
		if err != nil {
			return nil, "", err
		}
		old := entry.GetOr("color")
		if old.Kind != roster.StringKind || old.Text != value {
			text, err := displayValue(old)
			if err != nil {
				return nil, "", err
			}
			changes = append(changes, "Farbe "+text+" → "+value)
		}
		entry.Set("color", roster.String(value))
	}
	if argvJSON != nil {
		argv, err := roster.ParseArgv(*argvJSON, "--argv-json")
		if err != nil {
			return nil, "", err
		}
		if !sameStringList(entry.GetOr("argv"), argv) {
			changes = append(changes, "argv "+strings.Join(argv, " "))
		}
		entry.Set("argv", roster.StringList(argv))
	}

	if moveTo != "" && promptText == nil {
		stored, found, err := db.PromptGet(moveFrom)
		if err != nil {
			return nil, "", err
		}
		if found {
			if err := db.PromptSet(tx, moveTo, stored); err != nil {
				return nil, "", err
			}
			if err := db.PromptDelete(tx, moveFrom); err != nil {
				return nil, "", err
			}
		}
	}
	if target != name {
		changes = append(changes, "Name "+name+" → "+target)
	}
	if promptText != nil {
		if err := db.PromptSet(tx, finalRel, *promptText); err != nil {
			return nil, "", err
		}
		changes = append(changes, "Prompt "+finalRel)
	}
	if entry.GetOr("prompt").Kind != roster.StringKind || entry.GetOr("prompt").Text != finalRel {
		entry.Set("prompt", roster.String(finalRel))
	}
	if target != name {
		entry.Set("name", roster.String(target))
		renamedReviewer := false
		teams, err := teamEntries(data)
		if err != nil {
			return nil, "", err
		}
		for _, teamEntry := range teams {
			if !teamEntry.IsObject() {
				continue
			}
			members := teamEntry.Obj.GetOr("members")
			for _, member := range members.ItemsOrNil() {
				if !member.IsObject() {
					continue
				}
				value, ok := member.Obj.Get("blueprint")
				if ok && value.Kind == roster.StringKind && value.Text == name {
					member.Obj.Set("blueprint", roster.String(target))
				}
			}
			reviewer, err := stringValue(teamEntry.Obj.GetOr("reviewer"))
			if err != nil {
				return nil, "", err
			}
			if reviewer == name {
				teamEntry.Obj.Set("reviewer", roster.String(target))
				renamedReviewer = true
			}
		}
		if renamedReviewer {
			changes = append(changes, "Prüfer → "+target)
		}
	}
	if len(changes) == 0 {
		return nil, "", failf("Nichts zu ändern: nutze --rename, --role, --color, --argv-json oder --prompt-text")
	}
	return changes, target, nil
}

// describeAdded baut die Meldung von `add`/`add_blueprint`.
func describeAdded(label string, entry roster.Value) (string, error) {
	name, err := requiredText(entry.Obj.GetOr("name"))
	if err != nil {
		return "", err
	}
	role, err := requiredText(entry.Obj.GetOr("role"))
	if err != nil {
		return "", err
	}
	color, err := requiredText(entry.Obj.GetOr("color"))
	if err != nil {
		return "", err
	}
	argv := entry.Obj.GetOr("argv").ItemsOrNil()
	program := ""
	if len(argv) > 0 {
		program, err = requiredText(argv[0])
		if err != nil {
			return "", err
		}
	}
	return label + " " + name + " angelegt: Rolle " + role + ", Farbe " + color + ", Programm " + program, nil
}

// promptPathOf entspricht `str(entry.get("prompt") or f"prompts/{name}.md")`.
func promptPathOf(entry *roster.Object, name string) (string, error) {
	value := entry.GetOr("prompt")
	if !value.Truthy() {
		return "prompts/" + name + ".md", nil
	}
	return value.PyStr()
}

// removeEntry entfernt das Objekt aus seiner Liste (Python `list.remove`).
func removeEntry(root *roster.Object, key string, entries []roster.Value, entry *roster.Object) error {
	for index, candidate := range entries {
		if candidate.IsObject() && candidate.Obj == entry {
			kept := append(append([]roster.Value{}, entries[:index]...), entries[index+1:]...)
			setList(root, key, kept)
			return nil
		}
	}
	return failf("Eintrag nicht gefunden: %s", key)
}

// equalName meldet, ob `obj["name"] == target` (String-Vergleich).
func equalName(obj *roster.Object, target string) bool {
	value := obj.GetOr("name")
	return value.Kind == roster.StringKind && value.Text == target
}

// sameStringList entspricht `liste != entry.get("argv")`.
func sameStringList(value roster.Value, items []string) bool {
	if !value.IsList() || len(value.Items) != len(items) {
		return false
	}
	for index, item := range value.Items {
		if item.Kind != roster.StringKind || item.Text != items[index] {
			return false
		}
	}
	return true
}

// displayValue entspricht `wert or '—'` in einer Meldung.
func displayValue(value roster.Value) (string, error) {
	if !value.Truthy() {
		return "—", nil
	}
	return value.PyStr()
}
