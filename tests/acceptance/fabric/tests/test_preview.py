"""Vorschau-Instanz je Worktree: start, shot, stop und Prompt-Doku."""
import contextlib
import io
import json
import os
import shutil
import unittest
import signal
import subprocess
import sys
import time
from unittest import mock

from fabric.fablib import preview as preview_mod
from fabric.fablib.errors import FabError
from fabric.tests.support import FABRIC, FabricCase

# Windows kennt weder ps/lsof noch Unix-Prozessgruppen (killpg, setsid); die
# Tests laufen dort als übersprungen mit, damit die Datei als Ganzes grün zählt.
PREVIEW_UNSUPPORTED = sys.platform.startswith("win")
UNSUPPORTED_REASON = (
    "Vorschau braucht ps/lsof und Unix-Prozessgruppen (killpg, setsid)"
)


def process_running(pid):
    """Läuft `pid` noch? Ein Zombie gilt als beendet.

    Auf Linux bleibt ein beendeter Prozess Zombie, bis PID 1 ihn erntet. In
    einem Docker-Container, dessen PID 1 kein Init ist, passiert das nie;
    `os.kill(pid, 0)` würde den Zombie dann fälschlich als lebend melden.
    """
    try:
        os.kill(pid, 0)
    except OSError:
        return False
    if sys.platform.startswith("linux"):
        try:
            with open(f"/proc/{pid}/stat", "rb") as handle:
                state = handle.read().split(b") ", 1)[1].split()[0]
        except (OSError, IndexError):
            return False
        return state != b"Z"
    return True


@unittest.skipIf(PREVIEW_UNSUPPORTED, UNSUPPORTED_REASON)
class PreviewTests(FabricCase):
    def preview_root(self, tid):
        return os.path.join(self.env["HEDDLE_PREVIEW_ROOT"], tid)

    def preview_ticket(self):
        self.env["HEDDLE_PREVIEW_ROOT"] = os.path.join(self.tmp, "preview")
        repo, tid, worktree = self.ready_ticket()
        self.write_file(
            os.path.join(worktree, "mods", "demo", "main.js"), "export default {}\n"
        )
        self.write_file(os.path.join(worktree, "mods", "demo", "mod.json"), "{}\n")
        self.write_file(os.path.join(worktree, "settings.json"), '{"a": 1}\n')
        self.write_file(os.path.join(worktree, "keys.json"), '{"k": "v"}\n')
        self.write_file(
            os.path.join(worktree, "layouts", "fabric.json"), '{"l": 1}\n'
        )
        root = self.preview_root(tid)
        # Die Vorschau seedet ihre DB aus `home/fabric` der Worktree-Kopie.
        # Das Fixture-Roster (inkl. Team-Rechten für das Demo-Repo) mitgeben.
        self.own_repo(os.path.join(root, "home"))
        self.write_file(
            os.path.join(worktree, "fabric", "roster.json"), self._read(self.roster)
        )
        self.addCleanup(shutil.rmtree, root, ignore_errors=True)
        self.addCleanup(self.cli, "preview", "stop", tid)
        shutil.rmtree(root, ignore_errors=True)
        return repo, tid, worktree

    def model(self, key):
        from fabric.fablib import store

        with self.store_env():
            return store.read_model(key)

    def seeded_tickets(self, heddle_home):
        import sqlite3

        conn = sqlite3.connect(os.path.join(heddle_home, "heddle.db"))
        try:
            rows = conn.execute(
                "SELECT key,value FROM read_models WHERE key LIKE 'ticket:%'"
            ).fetchall()
        finally:
            conn.close()
        return [json.loads(value) for _key, value in rows]

    def _bytes(self, path):
        with open(path, "rb") as handle:
            return handle.read()

    def _text(self, path):
        with open(path, encoding="utf-8") as handle:
            return handle.read()

    def preview_area(self):
        root = os.path.join(self.tmp, "preview")
        self.env["HEDDLE_PREVIEW_ROOT"] = root
        previous = os.environ.get("HEDDLE_PREVIEW_ROOT")
        os.environ["HEDDLE_PREVIEW_ROOT"] = root

        def restore():
            if previous is None:
                os.environ.pop("HEDDLE_PREVIEW_ROOT", None)
            else:
                os.environ["HEDDLE_PREVIEW_ROOT"] = previous

        self.addCleanup(restore)
        return root

    def _kill(self, proc):
        if preview_mod._pid_alive(proc.pid):
            try:
                os.killpg(os.getpgid(proc.pid), signal.SIGKILL)
            except (ProcessLookupError, PermissionError):
                pass
        try:
            proc.wait(timeout=5)
        except subprocess.TimeoutExpired:
            pass

    def _started(self, pid):
        result = subprocess.run(
            ["ps", "-o", "lstart=", "-p", str(pid)],
            capture_output=True,
            text=True,
        )
        return result.stdout.strip()

    def spawn(self, code, *, cwd=None, marker=None, arg=None):
        env = dict(self.env)
        if marker is not None:
            env["HEDDLE_PREVIEW_ID"] = marker
        proc = subprocess.Popen(
            [sys.executable, "-c", code, arg or self.tmp],
            cwd=cwd or self.tmp,
            env=env,
            stdin=subprocess.DEVNULL,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
            start_new_session=True,
        )
        self.addCleanup(self._kill, proc)
        return proc

    def identity_state(self, tid, proc, *, marker, started=None, home=None):
        root = self.preview_root(tid)
        home = home or os.path.join(root, "home")
        os.makedirs(home, exist_ok=True)
        state = {
            "ticket": tid,
            "pid": proc.pid,
            "pgid": os.getpgid(proc.pid),
            "started": (
                started if started is not None else self._started(proc.pid)
            ),
            "marker": marker,
            "session": preview_mod._session_name(tid),
            "home": home,
            "userhome": os.path.join(root, "userhome"),
            "heddle_home": os.path.join(home, "data", "fabric"),
            "log": os.path.join(root, "app.log"),
        }
        preview_mod._write_state(tid, state)
        return state

    def stop_quietly(self, tid):
        err = io.StringIO()
        with contextlib.redirect_stderr(err):
            preview_mod.stop(tid)
        return err.getvalue()

    def test_start_kopiert_worktree_und_seedet_eigene_daten(self):
        repo, tid, worktree = self.preview_ticket()
        canary = os.path.join(
            self.fake_home, ".config", "herdr-app", "settings.json"
        )
        self.write_file(canary, '{"canary": true}\n')
        canary_before = self._bytes(canary)
        ticket_before = self.model(f"ticket:{tid}")
        index_before = self.model("index")

        result = self.ok("preview", "start", tid, env={"HERDR_APP_SLEEP": "1"})
        self.assertIn("Vorschau läuft", result.stdout)

        root = self.preview_root(tid)
        home = os.path.join(root, "home")
        self.assertEqual(
            self._text(os.path.join(home, "mods", "demo", "main.js")),
            "export default {}\n",
        )
        self.assertEqual(
            self._text(os.path.join(home, "settings.json")), '{"a": 1}\n'
        )
        self.assertEqual(self._text(os.path.join(home, "keys.json")), '{"k": "v"}\n')
        self.assertEqual(
            self._text(os.path.join(home, "layouts", "fabric.json")), '{"l": 1}\n'
        )

        heddle_home = os.path.join(home, "data", "fabric")
        self.assertTrue(os.path.isdir(heddle_home))
        self.assertTrue(os.path.isfile(os.path.join(heddle_home, "heddle.db")))
        seeded = self.seeded_tickets(heddle_home)
        self.assertTrue(seeded, heddle_home)
        self.assertIn("Vorschau", seeded[0]["title"])

        self.assertEqual(self._bytes(canary), canary_before)
        self.assertEqual(self.model(f"ticket:{tid}"), ticket_before)
        self.assertEqual(self.model("index"), index_before)
        self.assertIn(["status"], self.herdr_calls())

    def test_shot_haengt_png_ans_ticket(self):
        repo, tid, worktree = self.preview_ticket()
        self.ok("preview", "start", tid, env={"HERDR_APP_SLEEP": "1"})
        result = self.ok("preview", "shot", tid)
        png = result.stdout.splitlines()[0]
        self.assertTrue(os.path.isabs(png), png)
        self.assertTrue(os.path.isfile(png), png)
        with open(png, "rb") as handle:
            self.assertEqual(handle.read(), b"\x89PNG\r\n\x1a\nstub")

        ticket = self.ticket(tid)
        self.assertTrue(ticket["attachments"])
        self.assertTrue(
            any(item["path"].endswith(".png") for item in ticket["attachments"]),
            ticket["attachments"],
        )
        self.assertIn("![", ticket["body"])
        self.assertIn(os.path.join(self.home, "cache", "attachments"), result.stdout)

    def test_stop_beendet_prozess_und_raeumt_auf(self):
        repo, tid, worktree = self.preview_ticket()
        self.ok("preview", "start", tid, env={"HERDR_APP_SLEEP": "1"})
        root = self.preview_root(tid)
        state = json.loads(self._text(os.path.join(root, "preview.json")))
        pid = state["pid"]

        result = self.ok("preview", "stop", tid)
        self.assertIn("Vorschau beendet", result.stdout)
        self.assertFalse(os.path.exists(root))
        self.assertFalse(process_running(pid), f"Prozess {pid} läuft noch")
        self.assertIn(["server", "stop"], self.hc_calls("server"))

    def test_start_seedet_repos_und_kontextseite(self):
        repo, tid, worktree = self.preview_ticket()
        shared_path = os.path.join(self.preview_root(tid), "home", "shared.json")
        self.ok(
            "preview", "start", tid, "--page", "repos",
            env={"HERDR_APP_SLEEP": "1"},
        )
        seeded = json.loads(self._text(shared_path))
        self.assertEqual(seeded["fabric.route"], {"page": "repos"})
        self.assertNotIn("fabric.contextPreview", seeded)

        self.ok("preview", "stop", tid)
        self.ok(
            "preview", "start", tid, "--page", "context",
            env={"HERDR_APP_SLEEP": "1"},
        )
        seeded = json.loads(self._text(shared_path))
        self.assertEqual(seeded["fabric.route"], {"page": "ticket"})
        preview = seeded["fabric.contextPreview"]
        self.assertEqual(preview["kind"], "ticket")
        self.assertEqual(preview["ref"], "T-1")
        self.assertIsInstance(preview["at"], int)
        self.assertGreater(preview["at"], 0)

    def test_page_knowledge_seedet_wissensordner_im_demorepo(self):
        repo, tid, worktree = self.preview_ticket()
        home = os.path.join(self.preview_root(tid), "home")
        self.ok(
            "preview", "start", tid, "--page", "knowledge",
            env={"HERDR_APP_SLEEP": "1"},
        )
        seeded = json.loads(
            self._text(os.path.join(home, "shared.json"))
        )
        self.assertEqual(seeded["fabric.route"], {"page": "repos"})
        self.assertEqual(seeded["fabric.repoTab"], "wissen")

        heddle_home = os.path.join(home, "data", "fabric")
        tickets = self.seeded_tickets(heddle_home)
        demo = next(row for row in tickets if "Vorschau" in row["title"])
        self.assertEqual(
            os.path.realpath(demo["repo"]), os.path.realpath(home)
        )
        folder = os.path.join(home, ".fabric", "knowledge")
        files = sorted(
            name for name in os.listdir(folder) if not name.startswith(".")
        )
        self.assertGreaterEqual(len(files), 2)
