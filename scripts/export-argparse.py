#!/usr/bin/env python3
"""Exportiert den argparse-Baum der Python-CLI als JSON.

heddle bildet Hilfe, Nutzung und Fehlermeldungen damit nativ nach. Der
Export läuft gegen einen Checkout (FAB_REPO) und wird von
`scripts/sync-contract.sh` nach docs/contract/parser.json geschrieben.

Das JSON enthält genau, was argparse zum Formatieren und Prüfen braucht:
prog, description, epilog, die Aktionen in Reihenfolge (inklusive der
Hilfe-Aktion), die Gruppen aus genau einer Option und je Unterbefehl den
vollständigen Teilbaum sowie die Liste der angezeigten Unterbefehlshilfen
(`_choices_actions`; interne Einträge können darin fehlen).
"""
import argparse
import json
import os
import sys


def action(node, index):
    if isinstance(node, argparse._HelpAction):
        return {
            "kind": "help",
            "index": index,
            "option_strings": list(node.option_strings),
            "help": node.help,
            "nargs": "0",
        }
    if isinstance(node, argparse._SubParsersAction):
        display = [
            {"name": choice.dest, "help": choice.help}
            for choice in node._choices_actions
        ]
        return {
            "kind": "subparsers",
            "index": index,
            "dest": node.dest,
            "metavar": node.metavar if isinstance(node.metavar, str) else None,
            "required": bool(node.required),
            "help": node.help,
            "nargs": "A...",
            "display": display,
            "parsers": [
                {"name": name, "parser": parser(child)}
                for name, child in node.choices.items()
            ],
        }
    suppress = node.help is argparse.SUPPRESS
    entry = {
        "index": index,
        "dest": node.dest,
        "option_strings": list(node.option_strings),
        "metavar": node.metavar if isinstance(node.metavar, str) else None,
        "help": None if node.help is None else str(node.help),
        "suppress": suppress,
        "nargs": None if node.nargs is None else str(node.nargs),
        "required": bool(node.required),
        "choices": None if node.choices is None else [str(c) for c in node.choices],
        "type": "int" if node.type is int else None,
    }
    if node.option_strings:
        entry["kind"] = "flag" if isinstance(node, argparse._StoreTrueAction) else "option"
    else:
        entry["kind"] = "positional"
    return entry


def parser(node):
    actions = [action(item, i) for i, item in enumerate(node._actions)]
    return {
        "prog": node.prog,
        "description": None if node.description is argparse.SUPPRESS else node.description,
        "epilog": None if node.epilog is argparse.SUPPRESS else node.epilog,
        "usage": node.usage,
        "actions": actions,
        "groups": [
            {
                "required": bool(group.required),
                "members": [
                    next(i for i, item in enumerate(node._actions) if item is member)
                    for member in group._group_actions
                ],
            }
            for group in node._mutually_exclusive_groups
        ],
    }


def main():
    if len(sys.argv) != 2:
        sys.exit("Aufruf: export-argparse.py ZIELDATEI")
    repo = os.environ.get("FAB_REPO") or os.path.expanduser("~/.config/herdr-app")
    sys.path.insert(0, repo)
    from fabric.fablib import cli

    tree = parser(cli.build_parser())
    with open(sys.argv[1], "w", encoding="utf-8") as handle:
        json.dump(tree, handle, ensure_ascii=False, separators=(",", ":"))
        handle.write("\n")


if __name__ == "__main__":
    main()
