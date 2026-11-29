"""Projekt-Steckbrief, Team-Brief und ihr Einbau in die Prompts (T-59)."""
import json
import os
import stat
from unittest import mock

from fabric.fablib import agents, context
from fabric.tests.support import FabricCase


class ContextCase(FabricCase):
    def project(self, repo, text="# Steckbrief\n\nZweck: Testprojekt.\n"):
        self.ok("repo", "set", repo, "project", "--text", text,
                "--from", "mensch")
        return text

    def brief(self, text="Ziele: Kontext zeigen.\n", team="herdr-app"):
        path = os.path.join(self.tmp, "brief.md")
        self.write_file(path, text)
        self.ok("team", "edit", team, "--brief-file", path, "--from", "mensch")
        return text

    def set_limit(self, value):
        self.ok("settings", "set", "context_limit", str(value), "--from", "mensch")

    def load_roster(self):
        self._sync_config()
        with mock.patch.dict(os.environ, self.env):
            return agents.load()

    def prompter(self):
        """Preamble mit nacktem {context}; so bleibt der Kontext messbar."""
        self.write_file(
            os.path.join(self.roster_dir, "prompts", "preamble.md"),
            "{context}\n",
        )

    def start_context(self, tid):
        roster = self.load_roster()
        with self.store_env():
            start = agents.start_prompt(
                roster,
                self.ticket(tid),
                {"name": "zap", "role": "umsetzer", "prompt": "prompts/zap.md"},
            )
        return roster, start.split("\n\nZap-Rolle:")[0]


class RepoProjectTests(ContextCase):
    def test_repo_set_project_und_show_meldet_steckbrief(self):
        repo = self.make_repo()
        data = json.loads(self.ok("repo", "show", repo, "--json").stdout)
        self.assertEqual(data["project"], {"exists": False, "text": None})
        self.assertIn("## Zweck", data["project_template"])
        shown = self.ok("repo", "show", repo).stdout
        self.assertIn("Steckbrief: fehlt", shown)
        self.assertIn("Vorlage für den Steckbrief", shown)

        self.project(repo, "# Steckbrief\n\nZweck: Testprojekt.\n")
        target = os.path.join(repo, ".fabric", "project.md")
        self.assertEqual(
            stat.S_IMODE(os.stat(target).st_mode), 0o644
        )
        self.assertEqual(
            self._read(target), "# Steckbrief\n\nZweck: Testprojekt.\n"
        )
        shown = json.loads(self.ok("repo", "show", repo, "--json").stdout)
        self.assertTrue(shown["project"]["exists"])
        self.assertEqual(shown["project"]["text"], "# Steckbrief\n\nZweck: Testprojekt.\n")
        text = self.ok("repo", "show", repo).stdout
        self.assertIn("Steckbrief: vorhanden", text)
        self.assertNotIn("Vorlage für den Steckbrief", text)
        self.assertIn("Steckbrief", self.ok("repos", "--add", repo).stdout)


class TeamBriefTests(ContextCase):
    def test_brief_aus_datei_list_json_und_unbekanntes_team(self):
        repo = self.make_repo()
        self.own_repo(repo)
        text = self.brief("Ziele: Test.\nPrioritäten: klein.\n")
        rows = json.loads(self.ok("team", "list", "--json").stdout)
        entry = [row for row in rows if row["name"] == "herdr-app"][0]
        self.assertEqual(entry["brief"], text.strip())
        self.assertIn("Brief", self.ok("team", "list").stdout)

        result = self.cli(
            "team", "edit", "gibtsnicht", "--brief", "x", "--from", "mensch"
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("Unbekanntes Team", result.stderr)

        result = self.cli(
            "team", "edit", "herdr-app", "--brief-file",
            os.path.join(self.tmp, "fehlt.md"), "--from", "mensch",
        )
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("nicht lesbar", result.stderr)


class PromptContextTests(ContextCase):
    def _fremdes_repo(self):
        owned = self.make_repo("eigen")
        self.own_repo(owned)
        self.brief("GEHEIM: fremder Brief.\n")
        foreign = self.make_repo("fremd")
        self.project(foreign, "# Steckbrief\n\nZweck: fremd.\n")
        roster = {
            "path": self.roster,
            "context_limit": 6000,
            "teams": [{"name": "herdr-app", "repos": [owned]}],
        }
        return foreign, roster

    def test_langer_steckbrief_laesst_die_neueste_entscheidung_stehen(self):
        repo = self.make_repo()
        self.own_repo(repo)
        tid = self.new("Kontext", repo=repo)
        for number in range(1, 6):
            self.ok(
                "decide", tid, "--from", "mensch",
                f"Entscheidung {number}.",
            )
        project = "# Steckbrief\n\n" + "S" * 5886
        self.assertEqual(len(project), 5900)
        self.project(repo, project)
        text = context.build_paths([repo], "", 6000)
        self.assertLessEqual(len(text), 6000)
        self.assertIn("Entscheidung 5.", text)
        self.assertIn("[…] gekürzt, vollständig in", text)
        self.assertIn(
            os.path.join(repo, ".fabric", "project.md"), text
        )
        self.assertNotIn(
            os.path.join(repo, ".fabric", "decisions.md"), text
        )

    def test_beide_quellen_zu_gross_nennt_steckbrief_und_entscheidungen(self):
        repo = self.make_repo()
        self.own_repo(repo)
        tid = self.new("Kontext", repo=repo)
        for number in range(1, 6):
            self.ok(
                "decide", tid, "--from", "mensch",
                f"Entscheidung {number}. " + "E" * 1200,
            )
        self.project(repo, "# Steckbrief\n\n" + "S" * 5986)
        text = context.build_paths([repo], "", 6000)
        self.assertLessEqual(len(text), 6000)
        self.assertIn(
            os.path.join(repo, ".fabric", "project.md"), text
        )
        self.assertIn(
            os.path.join(repo, ".fabric", "decisions.md"), text
        )

    def test_rest_unter_hinweislaenge_ueberschreitet_die_grenze_nicht(self):
        repo = self.make_repo()
        self.own_repo(repo)
        tid = self.new("Kontext", repo=repo)
        self.ok("decide", tid, "--from", "mensch", "Kurze Entscheidung.")
        self.project(repo, "# S" + "S" * 100)
        base = context.build_paths([repo], "", 100000)
        maximum = len(base) + 8
        text = context.build_paths([repo], "B" * 500, maximum)
        self.assertLessEqual(len(text), maximum)
        self.assertEqual(text, base)

    def test_brief_verdraengt_die_entscheidungen_nicht(self):
        repo = self.make_repo()
        self.own_repo(repo)
        tid = self.new("Kontext", repo=repo)
        self.ok(
            "decide", tid, "--from", "mensch",
            "Entscheidung bleibt. " + "E" * 4000 + " ENDE",
        )
        self.project(repo, "# S" + "S" * 100)
        text = context.build_paths([repo], "B" * 3000, 6000)
        self.assertLessEqual(len(text), 6000)
        self.assertIn("ENDE", text)
        self.assertIn("[…] gekürzt", text)

    def test_gekuerzte_entscheidungen_behalten_die_neueste(self):
        repo = self.make_repo()
        self.own_repo(repo)
        tid = self.new("Kontext", repo=repo)
        for number in range(1, 6):
            self.ok(
                "decide", tid, "--from", "mensch",
                f"Entscheidung {number}. " + "E" * 1500 + f" ENDE{number}",
            )
        text = context.build_paths([repo], "", 6000)
        self.assertLessEqual(len(text), 6000)
        self.assertIn("ENDE5", text)
        self.assertIn(
            os.path.join(repo, ".fabric", "decisions.md"), text
        )

    def test_settings_lehnt_limit_unter_hinweislänge_ab(self):
        for value in (1, context.MIN_LIMIT // 2, context.MIN_LIMIT - 1):
            result = self.cli(
                "settings", "set", "context_limit", str(value),
                "--from", "mensch",
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("context_limit", result.stderr)
            self.assertIn("0 (aus)", result.stderr)
            self.assertIn(str(context.MIN_LIMIT), result.stderr)
        self.ok("settings", "set", "context_limit", "0", "--from", "mensch")
        self.assertEqual(self.load_roster()["context_limit"], 0)
        self.ok(
            "settings", "set", "context_limit", str(context.MIN_LIMIT),
            "--from", "mensch",
        )
        self.assertEqual(self.load_roster()["context_limit"], context.MIN_LIMIT)

    def test_prompts_enthalten_steckbrief_und_brief(self):
        repo = self.make_repo()
        self.own_repo(repo)
        self.project(repo, "# Steckbrief\n\nZweck: Testprojekt.\n")
        self.brief("Ziele: Kontext zeigen.\n")
        tid = self.new("Kontext", repo=repo)
        self.prompter()
        self.write_file(
            os.path.join(self.roster_dir, "prompts", "orchestrator.md"),
            "Rolle\n\n## Projekt und Team\n\n{context}\n",
        )
        roster = self.load_roster()
        with self.store_env():
            start = agents.start_prompt(
                roster,
                self.ticket(tid),
                {"name": "zap", "role": "umsetzer", "prompt": "prompts/zap.md"},
            )
            orchestrated = agents.orchestrator_prompt(roster, "herdr-app")
        for text in (start, orchestrated):
            self.assertIn("## Projekt-Steckbrief", text)
            self.assertIn("Zweck: Testprojekt.", text)
            self.assertIn("## Team-Brief", text)
            self.assertIn("Ziele: Kontext zeigen.", text)
            self.assertNotIn("{context}", text)

    def test_ohne_steckbrief_und_brief_leerer_kontext(self):
        repo = self.make_repo()
        self.own_repo(repo)
        tid = self.new("Leer", repo=repo)
        self.prompter()
        _roster, text = self.start_context(tid)
        self.assertEqual(text, "")
        self.assertEqual(self.ok("context", tid).stdout, "")
        self.assertEqual(self.ok("context", "--team", "herdr-app").stdout, "")

    def test_obergrenze_kuerzt_sichtbar_und_grenzfall_gleich_lang(self):
        repo = self.make_repo()
        self.own_repo(repo)
        self.project(repo, "# Steckbrief\n\n" + "Zeile mit Inhalt.\n" * 40)
        tid = self.new("Grenze", repo=repo)
        self.prompter()
        _roster, full = self.start_context(tid)
        self.assertIn("Zeile mit Inhalt.", full)
        self.assertNotIn("gekürzt", full)
        length = len(full)

        self.set_limit(length)
        _roster, exact = self.start_context(tid)
        self.assertEqual(exact, full)
        self.assertNotIn("gekürzt", exact)

        self.set_limit(length - 1)
        _roster, clipped = self.start_context(tid)
        self.assertLessEqual(len(clipped), length - 1)
        self.assertNotEqual(clipped, full)
        self.assertIn("[…] gekürzt, vollständig in", clipped)
        self.assertIn(
            os.path.join(repo, ".fabric", "project.md"), clipped
        )
        self.assertTrue(full.startswith(clipped.split("\n\n[…]")[0]))


class ContextCommandTests(ContextCase):
    def test_fab_context_gibt_genau_den_prompt_teil(self):
        repo = self.make_repo()
        self.own_repo(repo)
        self.project(repo, "# Steckbrief\n\nZweck: Anzeige.\n")
        self.brief("Ziele: Anzeige.\n")
        tid = self.new("Anzeige", repo=repo)
        roster = self.load_roster()
        ticket = self.ticket(tid)
        expected = context.for_ticket(roster, ticket)
        self.assertEqual(self.ok("context", tid).stdout, expected + "\n")
        team_expected = context.for_team(roster, "herdr-app")
        self.assertEqual(
            self.ok("context", "--team", "herdr-app").stdout,
            team_expected + "\n",
        )
        result = self.cli("context")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("ID oder --team", result.stderr)

    def test_fab_context_json_mit_steckbrief_brief_und_obergrenze(self):
        repo = self.make_repo()
        self.own_repo(repo)
        self.project(repo, "# Steckbrief\n\nZweck: Anzeige.\n")
        self.brief("Ziele: Anzeige.\n")
        self.set_limit(1234)
        tid = self.new("Anzeige", repo=repo)

        data = json.loads(self.ok("context", tid, "--json").stdout)
        self.assertIn("Zweck: Anzeige.", data["text"])
        self.assertIn("Ziele: Anzeige.", data["text"])
        self.assertEqual(data["chars"], len(data["text"]))
        self.assertEqual(data["limit"], 1234)
        self.assertFalse(data["clipped"])
        self.assertEqual(data["scope"], "ticket")
        self.assertEqual(data["id"], tid)
        self.assertIsNone(data["team"])

        team = json.loads(
            self.ok("context", "--team", "herdr-app", "--json").stdout
        )
        self.assertEqual(team["scope"], "team")
        self.assertEqual(team["team"], "herdr-app")
        self.assertIsNone(team["id"])
        self.assertIn("Zweck: Anzeige.", team["text"])
        self.assertIn("Ziele: Anzeige.", team["text"])
        self.assertEqual(team["chars"], len(team["text"]))
        self.assertEqual(team["limit"], 1234)
        self.assertFalse(team["clipped"])

    def test_fab_context_json_leer(self):
        repo = self.make_repo()
        self.own_repo(repo)
        tid = self.new("Leer", repo=repo)
        data = json.loads(self.ok("context", tid, "--json").stdout)
        self.assertEqual(data["text"], "")
        self.assertEqual(data["chars"], 0)
        self.assertIsInstance(data["limit"], int)
        self.assertGreaterEqual(data["limit"], 0)
        self.assertEqual(data["scope"], "ticket")
        self.assertEqual(data["id"], tid)

        team = json.loads(
            self.ok("context", "--team", "herdr-app", "--json").stdout
        )
        self.assertEqual(team["text"], "")
        self.assertEqual(team["chars"], 0)
        self.assertEqual(team["scope"], "team")
        self.assertEqual(team["team"], "herdr-app")
        self.assertFalse(team["clipped"])

    def test_fab_context_json_kuerzung_kommt_aus_clip_nicht_aus_dem_wort(self):
        repo = self.make_repo()
        self.own_repo(repo)
        self.project(repo, "# Steckbrief\n\n" + "Zeile mit Inhalt.\n" * 80)
        self.set_limit(200)
        tid = self.new("Grenze", repo=repo)
        data = json.loads(self.ok("context", tid, "--json").stdout)
        self.assertTrue(data["clipped"])
        self.assertLessEqual(data["chars"], 200)
        self.assertEqual(data["chars"], len(data["text"]))
        self.assertIn("gekürzt", data["text"])

        self.project(repo, "# Steckbrief\n\nBudget wurde gekürzt.\n")
        self.set_limit(6000)
        plain = json.loads(self.ok("context", tid, "--json").stdout)
        self.assertFalse(plain["clipped"])
        self.assertIn("Budget wurde gekürzt.", plain["text"])


class KnowledgeContextTests(FabricCase):
    def knowledge(self, repo, names=("handbuch.md", "skizze.pdf")):
        folder = os.path.join(repo, ".fabric", "knowledge")
        os.makedirs(folder, exist_ok=True)
        for name in names:
            self.write_file(os.path.join(folder, name), "GEHEIMER INHALT\n")
        return folder

class MapContextTests(FabricCase):
    def project_map(self, repo, text="# Projektkarte\n\n## Ziel\nKarte.\n"):
        path = os.path.join(repo, ".fabric", "map.md")
        self.write_file(path, text)
        return path

