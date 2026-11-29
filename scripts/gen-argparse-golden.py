#!/usr/bin/env python3
"""Schreibt die Golden-Dateien für die native argparse-Nachbildung.

Für jeden Parser im Baum (Wurzel, Gruppen, Befehle) läuft die echte
Python-CLI mit `-h` bei COLUMNS=80 und COLUMNS=200; dazu kommen
Fehlerfälle mit Exit-Code, stdout und stderr. Die Ausgaben landen in
internal/argparse/testdata/ und werden von help_test.go geprüft.

Aufruf (gegen FAB_REPO, nie gegen echte Daten):
    python3 scripts/gen-argparse-golden.py
"""
import argparse
import json
import os
import subprocess
import sys
import tempfile

CASES = [
    [],
    ["list", "--bogus"],
    ["team"],
    ["team", "quatsch"],
    ["edit", "T-1"],
    ["list", "--status"],
    ["link", "T-1", "--from", "x"],
    ["verdict", "T-1", "pass", "--from", "x"],
    ["list", "extra"],
    ["--"],
    ["stats", "--team", "a", "--fabric", "b"],
    ["report", "--team", "a", "--fabric", "b"],
    ["preview", "start"],
    ["show"],
    ["list", "--t"],
    ["edit", "T-1", "--body", "a", "--body-file", "b", "--from", "x"],
    ["new", "--issue", "x"],
    ["new", "--issue"],
    ["new", "--repo"],
    ["list", "--json="],
    ["--help=x"],
    ["autopilot", "quatsch"],
    ["autopilot", "run", "--until"],
    ["autopilot", "--until", "x"],
    ["list", "--ticket", "1"],
    ["list", "--json=x"],
    ["-x"],
    ["-hx"],
    ["list", "-h", "extra"],
    ["--help", "x"],
    ["list", "-1"],
    ["new", "-1", "--bogus"],
    ["new", "--repo", "-1", "--bogus"],
    ["show", "--", "T-1", "extra"],
    ["tick", "--install", "--uninstall"],
    ["repo", "add", "x", "--team", "t", "--new", "--init", "--from", "m"],
    ["preview"],
    ["edit", "-h"],
    ["team", "add", "-h"],
]


def paths(parser, path=()):
    yield list(path)
    for action in parser._actions:
        if isinstance(action, argparse._SubParsersAction):
            for name, child in action.choices.items():
                yield from paths(child, path + (name,))


def main():
    root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
    repo = os.environ.get("FAB_REPO") or os.path.expanduser("~/.config/herdr-app")
    sys.path.insert(0, repo)
    from fabric.fablib import cli

    parser = cli.build_parser()
    fab = os.path.join(repo, "fabric", "fab")
    out = os.path.join(root, "internal", "argparse", "testdata")
    os.makedirs(out, exist_ok=True)

    help_golden = {}
    with tempfile.TemporaryDirectory() as tmp:
        env = dict(os.environ)
        env.update({
            "HOME": os.path.join(tmp, "home"),
            "FAB_HOME": os.path.join(tmp, "data"),
            "FAB_TICK_AUTOSTART": "0",
        })
        os.makedirs(env["HOME"], exist_ok=True)
        for columns in (80, 200):
            env["COLUMNS"] = str(columns)
            entries = {}
            for path in paths(parser):
                argv = [sys.executable, fab, *path, "-h"]
                result = subprocess.run(argv, env=env, capture_output=True, text=True)
                if result.returncode != 0 or result.stderr:
                    sys.exit(f"help failed: {path}: {result.returncode} {result.stderr}")
                entries[" ".join(["fab", *path])] = result.stdout
            help_golden[str(columns)] = entries

        errors = []
        env["COLUMNS"] = "80"
        for argv in CASES:
            result = subprocess.run(
                [sys.executable, fab, *argv], env=env, capture_output=True, text=True)
            errors.append({
                "argv": argv,
                "exit": result.returncode,
                "stdout": result.stdout,
                "stderr": result.stderr,
            })

    with open(os.path.join(out, "help.json"), "w", encoding="utf-8") as handle:
        json.dump(help_golden, handle, ensure_ascii=False, indent=1)
        handle.write("\n")
    with open(os.path.join(out, "errors.json"), "w", encoding="utf-8") as handle:
        json.dump(errors, handle, ensure_ascii=False, indent=1)
        handle.write("\n")
    print(f"Golden: {len(help_golden['80'])} Hilfen je Breite, {len(errors)} Fehlerfälle")


if __name__ == "__main__":
    main()
