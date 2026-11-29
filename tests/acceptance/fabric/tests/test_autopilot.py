"""Autopilot: Statusdatei, CLI und Schleife mit gepatchter Zeit."""
import datetime
import glob
import json
import os
import re
import shutil
import subprocess
import unittest
from unittest import mock

from fabric.fablib import alarm, autopilot, git, store
from fabric.fablib.errors import FabError
from fabric.tests.support import FabricCase

HEAD = "abc123def456"
OTHER = "999999999999"

# Eingefrorene Ausgabe von Python 3.11.9 (`python3 … -v`, stderr): zwei
# fehlgeschlagene Asserts mit Caret-Zeilen, langen Pfaden und mehr als
# QUOTE_MAX_LINES/QUOTE_MAX_CHARS Zeichen.
PYTHON311_DIR = (
    "/tmp/heddle-tests-python311/"
    "very_long_directory_name_for_paths_with_many_more_characters"
)
PYTHON311_LONG_PATHS = f"""test_alpha (__main__.Zeichenfolgen.test_alpha) ... FAIL
test_beta (__main__.Zeichenfolgen.test_beta) ... FAIL

======================================================================
FAIL: test_alpha (__main__.Zeichenfolgen.test_alpha)
----------------------------------------------------------------------
Traceback (most recent call last):
  File "{PYTHON311_DIR}/test_long_paths.py", line 6, in test_alpha
    self.assertEqual(
AssertionError: 'ein sehr langer erwarteter text mit vielen zeichen' != 'ein sehr langer tatsaechlicher text mit vielen zeichen'
- ein sehr langer erwarteter text mit vielen zeichen
?                   --------
+ ein sehr langer tatsaechlicher text mit vielen zeichen
?                 ++++++++++++


======================================================================
FAIL: test_beta (__main__.Zeichenfolgen.test_beta)
----------------------------------------------------------------------
Traceback (most recent call last):
  File "{PYTHON311_DIR}/test_long_paths.py", line 12, in test_beta
    self.assertEqual(
AssertionError: {{'schluessel': 'ein sehr langer wert mit vielen zeichen'}} != {{'schluessel': 'ein anderer sehr langer wert mit zeichen'}}
- {{'schluessel': 'ein sehr langer wert mit vielen zeichen'}}
?                                         -------

+ {{'schluessel': 'ein anderer sehr langer wert mit zeichen'}}
?                     ++++++++


----------------------------------------------------------------------
Ran 2 tests in 0.001s

FAILED (failures=2)
"""


STUB_GH = '''#!/usr/bin/env python3
"""gh-Stub für die Autopilot-Abnahme: Zustand in GH_STATE, Aufrufe in GH_LOG."""
import json
import os
import subprocess
import sys

URL = "https://github.com/test/repo/pull/7"
args = sys.argv[1:]
log = os.environ.get("GH_LOG")
if log:
    with open(log, "a", encoding="utf-8") as handle:
        handle.write(json.dumps(args) + "\\n")

state_file = os.environ.get("GH_STATE")


def read_state():
    if state_file and os.path.isfile(state_file):
        with open(state_file, encoding="utf-8") as handle:
            return handle.read().strip()
    return ""


def write_state(value):
    if state_file:
        with open(state_file, "w", encoding="utf-8") as handle:
            handle.write(value)


def fields():
    if "--json" in args:
        return args[args.index("--json") + 1].split(",")
    return []


if args[:2] == ["auth", "status"]:
    sys.exit(1 if os.environ.get("GH_AUTH_FAIL") else 0)

if args[:2] == ["pr", "view"]:
    state = read_state()
    if os.environ.get("GH_VIEW_FAIL") or not state:
        print("kein PR gefunden", file=sys.stderr)
        sys.exit(1)
    wanted = fields()
    if "mergeCommit" in wanted:
        oid = ""
        bare = os.environ.get("GH_BARE")
        head = os.environ.get("GH_HEAD")
        if bare and head:
            sha = subprocess.run(
                ["git", "--git-dir", bare, "rev-parse", f"refs/heads/{head}"],
                capture_output=True, text=True,
            )
            if sha.returncode == 0:
                oid = sha.stdout.strip()
        print(json.dumps({
            "state": state,
            "number": 7,
            "mergeCommit": {"oid": oid} if oid else None,
        }))
    elif "url" in wanted:
        print(URL)
    elif "state" in wanted:
        print(state)
    else:
        print(json.dumps({"state": state, "number": 7, "mergeCommit": None}))
    sys.exit(0)

if args[:2] == ["pr", "create"]:
    if os.environ.get("GH_CREATE_FAIL"):
        print("create abgelehnt", file=sys.stderr)
        sys.exit(1)
    write_state("OPEN")
    print(URL)
    sys.exit(0)

if args[:2] == ["pr", "merge"]:
    if os.environ.get("GH_MERGE_FAIL"):
        print("merge abgelehnt", file=sys.stderr)
        sys.exit(1)
    write_state("MERGED")
    print("merged")
    sys.exit(0)

sys.exit(0)
'''


class AutopilotCase(FabricCase):
    def setUp(self):
        super().setUp()
        autopilot.reset()
        self.addCleanup(autopilot.reset)
        env = mock.patch.dict(os.environ, {"HEDDLE_HOME": self.home, "HEDDLE_NOW": ""})
        env.start()
        self.addCleanup(env.stop)
        self.repo = self.make_repo()

    # -- Fixtures

    def ticket(self, **overrides):
        data = {
            "id": "T-1",
            "status": "review",
            "repo": self.repo,
            "worktree": "/worktree",
            "assignee": "zap",
            "checks": {"state": "pass", "head": HEAD},
            "verdict": {"state": "pass", "head": HEAD},
        }
        data.update(overrides)
        return data

    def shell(self, accept=(0, "ok"), verify=(0, "grün")):
        calls = []

        def fake(*args, **kwargs):
            calls.append((args, kwargs))
            if args[:2] == ("sh", ".fabric/verify.sh"):
                return verify
            if args[:2] == ("heddle", "accept"):
                return accept
            return 0, ""

        return fake, calls

    def called(self, calls, *start):
        return [args for args, _ in calls if args[:len(start)] == start]

    def set_now(self, moment):
        """Zentrale Uhr über `HEDDLE_NOW` auf `moment` stellen."""
        os.environ["HEDDLE_NOW"] = str(int(moment.timestamp() * 1000))

    # -- Abnahme über GitHub

    def stored(self, tid):
        """Ticket direkt aus dem Store lesen (self.ticket ist die Fixture)."""
        with self.store_env():
            return store.load(tid)

    def setup_origin(self, repo):
        """Bare-Remote als origin; die GitHub-URL wird darauf umgebogen."""
        bare = os.path.join(self.tmp, "origin.git")
        subprocess.run(["git", "init", "--bare", "-q", "-b", "main", bare], check=True)
        self.git_out(repo, "remote", "add", "origin", "https://github.com/test/repo.git")
        self.git_out(
            repo, "config", f"url.{bare}.insteadOf", "https://github.com/test/repo.git"
        )
        self.git_out(repo, "push", "-q", "origin", "main")
        return bare

    def merge_topic(self, message="Merge topic"):
        """Echten `--no-ff`-Merge auf main legen; liefert den Merge-Commit."""
        self.git_out(self.repo, "checkout", "-q", "-b", "topic")
        self._write(os.path.join(self.repo, "topic.txt"), "inhalt\n")
        self.git_out(self.repo, "add", "topic.txt")
        self.git_out(self.repo, "commit", "-qm", "topic")
        self.git_out(self.repo, "checkout", "-q", "main")
        self.git_out(self.repo, "merge", "--no-ff", "-q", "-m", message, "topic")
        return self.git_out(self.repo, "rev-parse", "HEAD")

    def add_git_shim(self):
        """`git branch -D` scheitert, solange GIT_FAIL_BRANCH_DELETE gesetzt ist."""
        real_git = shutil.which("git")
        self.assertTrue(real_git, "git nicht gefunden")
        shim = os.path.join(self.bin, "git")
        self._write(
            shim,
            "#!/bin/sh\n"
            'if [ "$1" = "branch" ] && [ "$2" = "-D" ] '
            '&& [ -n "${GIT_FAIL_BRANCH_DELETE:-}" ]; then\n'
            '  echo "Branch kann nicht gelöscht werden" >&2\n'
            "  exit 1\n"
            "fi\n"
            f'exec "{real_git}" "$@"\n',
        )
        os.chmod(shim, 0o755)
        return shim

    def gh_env(self, bare, branch):
        return {
            "GH_LOG": os.path.join(self.tmp, "gh.log"),
            "GH_STATE": os.path.join(self.tmp, "gh.state"),
            "GH_BARE": bare,
            "GH_HEAD": branch,
        }

    def gh_calls(self):
        with open(os.path.join(self.tmp, "gh.log"), encoding="utf-8") as handle:
            return [
                json.loads(line) for line in handle.read().splitlines() if line.strip()
            ]

    # -- parse_until

    # -- Statusdatei und Log

    # -- start/stop/resume/status

    def test_start_twice_aborts_with_message(self):
        self.set_live({"autopilot": "t9"})
        result = self.cli(
            "autopilot", "start", "--until", "08:00", cwd=self.default_repo()
        )
        self.assertNotEqual(result.returncode, 0, result.stdout)
        self.assertIn("Autopilot läuft schon", result.stderr)
        self.assertEqual(autopilot.read_state(), {})

    def test_resume_keeps_stopped_state_and_reports_nothing_paused(self):
        autopilot.write_state("stopped", reason="gestoppt", end="2026-01-01T08:00")
        before = autopilot.read_state()
        autopilot._pause("rot")
        self.assertEqual(autopilot.resume(), "not-paused")
        self.assertFalse(autopilot.paused())
        self.assertEqual(autopilot.read_state(), before)
        result = self.ok("autopilot", "resume")
        self.assertIn("nichts pausiert", result.stdout)
        self.assertEqual(autopilot.read_state()["state"], "stopped")

    def test_status_json_is_exactly_the_file(self):
        autopilot.write_state("running", end="2026-01-01T08:00")
        payload = json.loads(self.ok("autopilot", "status", "--json").stdout)
        self.assertEqual(payload, autopilot.read_state())

    def test_status_text_reports_live_terminal(self):
        autopilot.write_state("paused", reason="rot", end="2026-01-01T08:00")
        self.set_live({"autopilot": "t9"})
        result = self.ok("autopilot", "status")
        self.assertIn("paused", result.stdout)
        self.assertIn("rot", result.stdout)
        self.assertIn("läuft", result.stdout)

    # -- Abnahme

    def test_accept_resumes_after_branch_delete_failure(self):
        """Abbruch nach `pr_merged`; der zweite Lauf über den Autopilot schließt ab."""
        # setUp hat bereits ein Repo unter self.tmp/repo angelegt; ready_ticket
        # kopiert dorthin und scheitert an den schreibgeschützten git-Objekten.
        shutil.rmtree(self.repo)
        repo, tid, worktree = self.ready_ticket()
        self.commit_in(worktree, "aenderung.txt", "wert\n")
        self.passing_verify(worktree)
        self.ok("verify", tid)
        self.ok("verdict", tid, "pass", "--from", "ada", "Sieht gut aus")
        self.ok("handover", tid, "--from", "zap", "Fertig")
        branch = self.stored(tid)["branch"]

        gh_log = os.path.join(self.tmp, "gh.log")
        self._write(gh_log, "")
        stub = os.path.join(self.bin, "gh")
        self._write(stub, STUB_GH)
        os.chmod(stub, 0o755)
        bare = self.setup_origin(repo)
        self.add_git_shim()
        env = self.gh_env(bare, branch)
        self.env.update(env)

        first = self.cli("accept", tid, env=dict(env, GIT_FAIL_BRANCH_DELETE="1"))
        self.assertNotEqual(first.returncode, 0, first.stdout)
        ticket = self.stored(tid)
        self.assertEqual(ticket["status"], "review")
        self.assertIn("pr_merged", ticket["accept"]["steps"])
        self.assertFalse(os.path.exists(worktree))

        autopilot.reset()
        calls = []

        def sh(*args, **kwargs):
            calls.append(args)
            if args[:2] == ("heddle", "accept"):
                result = self.cli(*args[1:])
                return result.returncode, result.stdout + result.stderr
            return 0, ""

        with mock.patch.object(
                autopilot, "heddle_json", return_value=self.stored(tid)
            ), \
                mock.patch.object(autopilot, "_sh", side_effect=sh), \
                mock.patch.object(
                    autopilot, "ensure_clean_main", return_value=True
                ), \
                mock.patch.object(
                    autopilot, "check_main", return_value=(True, "", "", 0, "")
                ), \
                mock.patch.object(autopilot, "write_state"):
            self.assertTrue(autopilot.try_accept(self.stored(tid)))

        self.assertEqual(
            [args for args in calls if args[:2] == ("heddle", "accept")],
            [("heddle", "accept", tid)],
        )
        ticket = self.stored(tid)
        self.assertEqual(ticket["status"], "done")
        self.assertIn("done", ticket["accept"]["steps"])
        merges = [call for call in self.gh_calls() if call[:2] == ["pr", "merge"]]
        self.assertEqual(len(merges), 1)

    # -- main-Prüfung

    def test_abort_does_not_revert_but_pauses_with_reason(self):
        """Ein Abbruch im zweiten Lauf ist kein Testfehler: kein Revert."""
        tid = self.new("Roter main")
        runs = [
            {"state": "fail", "stdout": "rot", "stderr": "",
             "run_id": 41, "reason": ""},
            {"state": "fail", "stdout": "rot", "stderr": "",
             "run_id": 42, "reason": "Abbruch: Signal 15 im Schritt unittest"},
        ]
        calls = []

        def fake_sh(*args, **kwargs):
            calls.append(args)
            return 0, ""

        with mock.patch.object(autopilot, "head", return_value=HEAD), \
                mock.patch.object(autopilot, "ensure_clean_main", return_value=True), \
                mock.patch.object(autopilot.pipeline, "run", side_effect=runs), \
                mock.patch.object(autopilot, "_sh", side_effect=fake_sh), \
                mock.patch.object(autopilot.time, "sleep"), \
                mock.patch.object(autopilot.git, "git") as git_cmd:
            self.assertFalse(autopilot.try_accept(dict(self.ticket(), id=tid)))

        self.assertFalse(
            any("revert" in call.args[0] for call in git_cmd.call_args_list
                if call.args),
            git_cmd.call_args_list,
        )
        self.assertTrue(autopilot._paused)
        self.assertTrue(autopilot.paused())
        state = autopilot.read_state()
        self.assertIn("Abbruch: Signal 15 im Schritt unittest", state["reason"])
        self.assertIn("kein Revert", state["reason"])
        alarms = alarm.status()["alarms"]
        self.assertTrue(
            any("Abbruch: Signal 15 im Schritt unittest" in item["text"]
                for item in alarms),
            alarms,
        )
        comments = [args[-1] for args in calls if args[:2] == ("heddle", "comment")]
        self.assertEqual(len(comments), 1)
        self.assertIn("@orchestrator", comments[0])
        self.assertIn("Abbruch: Signal 15 im Schritt unittest", comments[0])
        self.assertNotIn("--no-wake", comments[0])

    def test_foreign_local_commit_blocks_revert_and_pauses(self):
        verify = os.path.join(self.repo, ".fabric", "verify.sh")
        self._write(verify, "#!/bin/sh\nexit 1\n")
        self.git_out(self.repo, "add", ".fabric/verify.sh")
        self.git_out(self.repo, "commit", "-qm", "verify")
        bare = self.setup_origin(self.repo)
        origin_before = self.git_out(bare, "rev-parse", "refs/heads/main")
        self.merge_topic()
        self._write(os.path.join(self.repo, "fremd.txt"), "lokal\n")
        self.git_out(self.repo, "add", "fremd.txt")
        self.git_out(self.repo, "commit", "-qm", "fremd")
        local_before = self.git_out(self.repo, "rev-parse", "HEAD")

        tid = self.new("Roter main")
        calls = []

        def fake_sh(*args, **kwargs):
            calls.append(args)
            return 0, ""

        with mock.patch.object(autopilot, "head", return_value=local_before), \
                mock.patch.object(autopilot, "ensure_clean_main", return_value=True), \
                mock.patch.object(autopilot, "_sh", side_effect=fake_sh), \
                mock.patch.object(autopilot.time, "sleep"):
            self.assertFalse(autopilot.try_accept(dict(
                self.ticket(), id=tid,
                checks={"state": "pass", "head": local_before},
                verdict={"state": "pass", "head": local_before},
            )))

        self.assertTrue(autopilot._paused)
        state = autopilot.read_state()
        self.assertIn("fremde lokale Commits", state["reason"])
        self.assertEqual(
            self.git_out(self.repo, "rev-parse", "HEAD"), local_before
        )
        self.assertEqual(
            self.git_out(bare, "rev-parse", "refs/heads/main"), origin_before
        )
        self.assertTrue(
            any("fremde lokale Commits" in item["text"]
                for item in alarm.status()["alarms"])
        )
        comments = [args[-1] for args in calls if args[:2] == ("heddle", "comment")]
        self.assertEqual(len(comments), 1)
        self.assertIn("@orchestrator", comments[0])
        self.assertIn("fremde lokale Commits", comments[0])

    def test_push_failure_discards_local_revert_and_pauses(self):
        verify = os.path.join(self.repo, ".fabric", "verify.sh")
        self._write(verify, "#!/bin/sh\nexit 1\n")
        self.git_out(self.repo, "add", ".fabric/verify.sh")
        self.git_out(self.repo, "commit", "-qm", "verify")
        bare = self.setup_origin(self.repo)
        origin_before = self.git_out(bare, "rev-parse", "refs/heads/main")
        merge_head = self.merge_topic()
        hook = os.path.join(bare, "hooks", "pre-receive")
        self._write(hook, "#!/bin/sh\nexit 1\n")
        os.chmod(hook, 0o755)

        tid = self.new("Roter main")
        calls = []

        def fake_sh(*args, **kwargs):
            calls.append(args)
            return 0, ""

        with mock.patch.object(autopilot, "head", return_value=merge_head), \
                mock.patch.object(autopilot, "ensure_clean_main", return_value=True), \
                mock.patch.object(autopilot, "_sh", side_effect=fake_sh), \
                mock.patch.object(autopilot.time, "sleep"):
            self.assertFalse(autopilot.try_accept(dict(
                self.ticket(), id=tid,
                checks={"state": "pass", "head": merge_head},
                verdict={"state": "pass", "head": merge_head},
            )))

        self.assertTrue(autopilot._paused)
        state = autopilot.read_state()
        self.assertIn("Push nach origin/main fehlgeschlagen", state["reason"])
        self.assertIn("verworfen", state["reason"])
        self.assertEqual(
            self.git_out(self.repo, "rev-parse", "HEAD"), merge_head
        )
        self.assertEqual(
            self.git_out(bare, "rev-parse", "refs/heads/main"), origin_before
        )
        self.assertTrue(
            any("Push nach origin/main fehlgeschlagen" in item["text"]
                for item in alarm.status()["alarms"])
        )
        comments = [args[-1] for args in calls if args[:2] == ("heddle", "comment")]
        self.assertEqual(len(comments), 1)
        self.assertIn("@orchestrator", comments[0])
        self.assertIn("Push nach origin/main fehlgeschlagen", comments[0])

    def test_first_red_second_green_neither_revert_nor_pause(self):
        tid = self.new("Wackliger main")
        runs = [
            {"state": "fail", "stdout": "rot", "stderr": "",
             "run_id": 51, "reason": ""},
            {"state": "pass", "stdout": "grün", "stderr": "",
             "run_id": 52, "reason": ""},
        ]
        calls = []

        def fake_sh(*args, **kwargs):
            calls.append(args)
            return 0, ""

        with mock.patch.object(autopilot, "head", return_value=HEAD), \
                mock.patch.object(autopilot, "ensure_clean_main", return_value=True), \
                mock.patch.object(
                    autopilot.pipeline, "run", side_effect=[*runs, *runs]
                ), \
                mock.patch.object(autopilot, "_sh", side_effect=fake_sh), \
                mock.patch.object(autopilot.time, "sleep"), \
                mock.patch.object(autopilot.git, "git") as git_cmd:
            ok, out, err, run_id, reason = autopilot.check_main(self.repo)
            self.assertTrue(ok)
            self.assertEqual(out, "grün")
            self.assertEqual(reason, "")
            self.assertIsNotNone(run_id)
            self.assertFalse(autopilot._paused)
            self.assertTrue(autopilot.try_accept(dict(self.ticket(), id=tid)))

        self.assertFalse(
            any("revert" in call.args[0] for call in git_cmd.call_args_list
                if call.args),
            git_cmd.call_args_list,
        )
        self.assertFalse(autopilot._paused)
        self.assertFalse(autopilot.paused())
        self.assertEqual(
            [args for args in calls if args[:2] == ("heddle", "comment")], []
        )

    def test_revert_failure_still_pauses_and_reports_once(self):
        tid = self.new("Roter main")
        self._write(
            os.path.join(self.repo, ".fabric", "verify.sh"),
            "#!/bin/sh\nexit 1\n",
        )
        calls = []

        def fake_sh(*args, **kwargs):
            calls.append(args)
            return 0, ""

        def fake_execute(command, cwd, timeout, **_step):
            return 1, "rot", "fehler"

        fetch_fail = mock.Mock(returncode=1, stdout="", stderr="kaputt")
        with mock.patch.object(autopilot, "head", return_value=HEAD), \
                mock.patch.object(autopilot, "ensure_clean_main", return_value=True), \
                mock.patch.object(autopilot.pipeline, "_execute", side_effect=fake_execute), \
                mock.patch.object(autopilot, "_sh", side_effect=fake_sh), \
                mock.patch.object(autopilot.time, "sleep"), \
                mock.patch.object(autopilot.git, "git", return_value=fetch_fail):
            self.assertFalse(
                autopilot.try_accept(dict(self.ticket(), id=tid))
            )
        self.assertTrue(autopilot._paused)
        self.assertTrue(autopilot.paused())
        self.assertIn("nicht erreichbar", autopilot.read_state()["reason"])
        comments = [args[-1] for args in calls if args[:2] == ("heddle", "comment")]
        self.assertEqual(len(comments), 1)
        self.assertIn("@orchestrator", comments[0])
        self.assertIn("nicht erreichbar", comments[0])

    # -- Roter main: Anhänge und Fehlerzitat

    def red_run(self, stdout, stderr):
        """`try_accept` mit rotem main; liefert (Ticket, Anhänge, Kommentar)."""
        tid = self.new("Roter main")
        self._write(
            os.path.join(self.repo, ".fabric", "verify.sh"),
            "#!/bin/sh\nexit 1\n",
        )
        calls = []

        def fake_execute(command, cwd, timeout, **_step):
            return 1, stdout, stderr

        def fake_sh(*args, **kwargs):
            calls.append(args)
            return 0, ""

        revert = mock.Mock(returncode=0, stdout="", stderr="")
        with mock.patch.object(autopilot, "head", return_value=HEAD), \
                mock.patch.object(autopilot, "ensure_clean_main", return_value=True), \
                mock.patch.object(autopilot.pipeline, "_execute", side_effect=fake_execute), \
                mock.patch.object(autopilot, "_sh", side_effect=fake_sh), \
                mock.patch.object(autopilot.time, "sleep"), \
                mock.patch.object(autopilot.git, "git", return_value=revert):
            self.assertFalse(autopilot.try_accept(dict(self.ticket(), id=tid)))
        with self.store_env():
            ticket = store.load(tid)
        comments = [args[-1] for args in calls if args[:2] == ("heddle", "comment")]
        self.assertEqual(len(comments), 1)
        return ticket, comments[0]

    def test_red_main_attaches_full_streams_and_quotes_first_error(self):
        marker = "x" * (1024 * 1024 + 4096)
        stdout = (
            "Zeile eins\nZeile zwei\n"
            "FAIL: test_bruch (test_mod.TestFall)\n"
            "  Datei test_mod.py, Zeile 7\n"
            "Traceback (most recent call last):\n"
            f"{marker}\nSTDOUT-ENDE"
        )
        stderr = "ERROR: test_zweit (test_mod.TestFall)\nkurz\n" + "E" * 5000

        ticket, comment = self.red_run(stdout, stderr)

        self.assertEqual(len(ticket["attachments"]), 2)
        names = {item["name"]: item["path"] for item in ticket["attachments"]}
        stdout_name = next(name for name in names if name.endswith("-stdout.log"))
        stderr_name = next(name for name in names if name.endswith("-stderr.log"))
        with self.store_env():
            models = store.attachment_models(ticket["id"])
        for name, expected in ((stdout_name, stdout), (stderr_name, stderr)):
            model = next(item for item in models if item["name"] == name)
            with open(
                os.path.join(self.home, "cache", "attachments", ticket["id"],
                             f"{model['position']}-{name}"),
                encoding="utf-8",
            ) as handle:
                self.assertEqual(handle.read(), expected)

        self.assertIn("Anhänge:", comment)
        self.assertIn(names[stdout_name], comment)
        self.assertIn(names[stderr_name], comment)
        self.assertIn("Fehlerzeilen:", comment)
        self.assertIn("FAIL: test_bruch", comment)
        self.assertIn("ERROR: test_zweit", comment)
        self.assertNotIn("STDOUT-ENDE", comment)

        show = self.ok("show", ticket["id"]).stdout
        self.assertIn("## Anhänge", show)
        self.assertIn(stdout_name, show)
        self.assertIn(stderr_name, show)

    def test_red_main_without_error_line_quotes_end_with_hint(self):
        stdout = "viele Zeilen ohne Befund\n" * 50 + "STDOUT-ENDE"
        stderr = "STDERR-ENDE"

        _ticket, comment = self.red_run(stdout, stderr)

        self.assertIn("keine Fehlerzeile erkannt", comment)
        self.assertIn("STDERR-ENDE", comment)
        self.assertNotIn("Fehlerzeilen:", comment)

    def test_red_main_comment_links_stored_run(self):
        ticket, comment = self.red_run("rot\n", "fehler\n")

        match = re.search(r"Lauf: #(\d+)", comment)
        self.assertIsNotNone(match, comment)
        run_id = int(match.group(1))
        self.assertIn(f"Lauf: #{run_id} (heddle run show {run_id})", comment)

        with self.store_env():
            run = store.pipeline_run_load(run_id)
            steps = store.pipeline_steps(run_id)
        self.assertIsNotNone(run)
        self.assertEqual(run["trigger"], "main")
        self.assertEqual(run["state"], "fail")
        self.assertTrue(steps)

    def test_attach_output_keeps_equal_streams_separate(self):
        cases = (("leer", "", ""), ("gleich", "gleicher Text\n", "gleicher Text\n"))
        for case, stdout, stderr in cases:
            tid = self.new(f"Anhänge {case}")
            paths = autopilot._attach_output(tid, stdout, stderr)
            names = [os.path.basename(path) for path in paths]
            self.assertEqual(len(names), 2, case)
            self.assertTrue(names[0].endswith("-stdout.log"), names)
            self.assertTrue(names[1].endswith("-stderr.log"), names)
            with self.store_env():
                models = store.attachment_models(tid)
            for model, expected in zip(models, (stdout, stderr)):
                with open(
                    os.path.join(
                        self.home, "cache", "attachments", tid,
                        f"{model['position']}-{model['name']}",
                    ),
                    encoding="utf-8",
                ) as handle:
                    self.assertEqual(handle.read(), expected)
            with self.store_env():
                self.assertEqual(len(store.load(tid)["attachments"]), 2, case)

    # -- Konflikt und Rückfrage

    # -- Wecken und Verteilen

    # -- Schleife

    def app_repo(self, name="app-config"):
        """Repo mit getrackter App-Konfiguration als Ausgangslage."""
        repo = self.make_repo(name)
        for relative in ("settings.json", "keys.json", "layouts/fabric.json"):
            path = os.path.join(repo, relative)
            folder = os.path.dirname(path)
            if folder:
                os.makedirs(folder, exist_ok=True)
            self.write_file(path, "{}\n")
        self.git_out(repo, "add", ".")
        self.git_out(repo, "commit", "-qm", "config")
        return repo

if __name__ == "__main__":
    unittest.main()
