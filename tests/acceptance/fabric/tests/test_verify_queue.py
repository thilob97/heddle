"""Warteschlange für Prüfläufe: höchstens `max_verify` gleichzeitig (T-105).

Die Tests starten echte Subprozesse, weil Slots per `flock` prozessübergreifend
wirken. Zeitvergleiche nutzen ausschließlich `time.monotonic()`.
"""
import json
import os
import subprocess
import sys
import threading
import time
import unittest
from unittest import mock

from fabric.fablib import agents, pipeline, store, verifyslots
from fabric.fablib.errors import FabError
from fabric.tests.support import FabricCase

POSIX = not sys.platform.startswith("win")

ROOT = os.path.dirname(
    os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
)

RUNNER = """
import sys

from fabric.fablib import pipeline
from fabric.fablib.errors import FabError

repo, ticket = sys.argv[1], sys.argv[2]
timeout = float(sys.argv[3]) if len(sys.argv) > 3 else None
try:
    result = pipeline.run(repo, ticket=ticket, repo=repo, timeout=timeout)
except FabError as exc:
    print(f"Fehler: {exc}", file=sys.stderr)
    sys.exit(2)
print(result["state"])
"""

HOLDER = """
import sys
import time

from fabric.fablib import verifyslots

count = int(sys.argv[1])
ready = sys.argv[2]
slots = [verifyslots.acquire(count) for _ in range(count)]
open(ready, "w").close()
time.sleep(120)
"""

HELPER = """
import os
import time

path = os.environ["EVENT_FILE"]
with open(path, "a", encoding="utf-8") as handle:
    handle.write("enter %d %.6f\\n" % (os.getpid(), time.monotonic()))
time.sleep(0.4)
with open(path, "a", encoding="utf-8") as handle:
    handle.write("exit %d %.6f\\n" % (os.getpid(), time.monotonic()))
"""


class VerifyQueueCase(FabricCase):
    def write_roster(self, **overrides):
        """Roster schreiben und sofort in die Test-DB übernehmen.

        Die Läufe starten hier als Subprozesse, nicht über `self.cli`; ohne
        den Sync läse der Kindprozess das alte `max_verify` aus der DB.
        """
        data = super().write_roster(**overrides)
        self._sync_config()
        return data

    def write_steps(self, repo, steps):
        path = os.path.join(repo, ".fabric", "pipeline.json")
        self._write(path, json.dumps({"steps": steps}, ensure_ascii=False))
        return path

    def slot_path(self, index):
        return os.path.join(self.home, "verify-slots", f"slot-{index}.lock")

    def child_env(self):
        merged = dict(self.env)
        parts = [ROOT]
        if merged.get("PYTHONPATH"):
            parts.append(merged["PYTHONPATH"])
        merged["PYTHONPATH"] = os.pathsep.join(parts)
        return merged

    def start_runner(self, repo, ticket, timeout=None, env=None):
        merged = self.child_env()
        merged.update(env or {})
        args = [sys.executable, "-c", RUNNER, repo, ticket]
        if timeout is not None:
            args.append(str(timeout))
        return subprocess.Popen(
            args,
            cwd=repo,
            env=merged,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
        )

    def start_holder(self, count, home=None):
        """Subprozess, der `count` Slots per flock hält, bis er getötet wird."""
        ready = os.path.join(self.tmp, f"holder-{count}-{time.time_ns()}.ready")
        env = self.child_env()
        if home is not None:
            env["HEDDLE_HOME"] = home
        proc = subprocess.Popen(
            [sys.executable, "-c", HOLDER, str(count), ready],
            env=env,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        )
        if not self.wait_for(lambda: os.path.exists(ready), timeout=10):
            self.stop(proc)
            self.fail("Slot-Halter wurde nicht bereit")
        return proc

    def stop(self, proc):
        if proc.poll() is None:
            proc.kill()
        try:
            proc.communicate(timeout=10)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.communicate()

    def lock_is_free(self):
        """Sperre in-process ohne Wartezeit prüfen (`HEDDLE_LOCK_TIMEOUT=0`)."""
        with self.store_env(), mock.patch.dict(
            os.environ, {"HEDDLE_LOCK_TIMEOUT": "0"}
        ):
            try:
                with store.locked():
                    pass
            except FabError:
                return False
        return True

    def queued_run(self, ticket):
        with self.store_env():
            rows = store.pipeline_run_list(ticket)
        return next((row for row in rows if row["state"] == "queued"), None)

    def running_run(self, ticket):
        """(Lauf, Schritte), sobald der Lauf samt einem Schritt `running` ist."""
        with self.store_env():
            rows = store.pipeline_run_list(ticket)
            if not rows:
                return None
            run = rows[-1]
            steps = store.pipeline_steps(run["id"])
        if run["state"] != "running":
            return None
        if not any(step["state"] == "running" for step in steps):
            return None
        return run, steps


class VerifyQueueTest(VerifyQueueCase):
    @unittest.skipUnless(
        POSIX, "Orakel-Läufer nutzt setsid/killpg (Unix-Prozessgruppen)"
    )
    def test_wartender_lauf_ist_queued_und_in_fab_runs(self):
        repo = self.make_repo()
        self.write_steps(repo, [{"name": "kurz", "run": "sleep 0.3"}])
        holder = self.start_holder(2)
        proc = self.start_runner(repo, "T-9")
        err_parts = []

        def read_stderr():
            for line in proc.stderr:
                err_parts.append(line)

        threading.Thread(target=read_stderr, daemon=True).start()
        try:
            self.assertTrue(
                self.wait_for(lambda: self.queued_run("T-9"), timeout=10)
            )

            data = json.loads(
                self.ok("runs", "--ticket", "T-9", "--json").stdout
            )
            self.assertEqual([row["state"] for row in data], ["queued"])

            text = self.ok("runs", "--ticket", "T-9").stdout
            self.assertIn("Warteschlange", text)
            self.assertNotIn("queued", text)

            # "queued" in der Ablage heißt noch nicht, dass der Läufer im
            # acquire() wartet: Zwischen Einreihen und Slot-Belegung liegt ein
            # Fenster, das unter Last groß wird. Erst wenn er die Wartelinie
            # geschrieben hat, ist der Slot wirklich umkämpft; sonst wird der
            # Slot frei, ohne dass je gewartet wurde.
            self.assertTrue(
                self.wait_for(
                    lambda: "Warteschlange" in "".join(err_parts), timeout=10
                ),
                "Läufer meldete die Warteschlange nicht",
            )

            self.stop(holder)
            out, _ = proc.communicate(timeout=30)
            err = "".join(err_parts)
            self.assertEqual(proc.returncode, 0, err)
            self.assertIn("pass", out)
            self.assertIn("Warteschlange", err)
            self.assertEqual(err.count("Warteschlange"), 1)

            # Slots werden nie gelöscht; nur das flock fällt weg.
            self.assertTrue(os.path.exists(self.slot_path(0)))
            self.assertTrue(os.path.exists(self.slot_path(1)))
        finally:
            self.stop(holder)
            self.stop(proc)

    @unittest.skipUnless(
        POSIX, "Orakel-Läufer nutzt setsid/killpg (Unix-Prozessgruppen)"
    )
    def test_store_sperre_bleibt_waehrend_des_wartens_frei(self):
        repo = self.make_repo()
        self.write_roster(max_verify=1)
        self.write_steps(repo, [{"name": "langsam", "run": "sleep 0.3"}])
        holder = self.start_holder(1)
        proc = self.start_runner(repo, "T-4")
        try:
            self.assertTrue(
                self.wait_for(lambda: self.queued_run("T-4"), timeout=10)
            )

            # Der Runner schreibt Lauf und Schritte kurz vor dem Warten. Erst
            # wenn diese kurzen Transaktionen durch sind, muss die Sperre
            # dauerhaft frei sein – ohne Wanduhrbudget für die Sperre selbst.
            self.assertTrue(
                self.wait_for(self.lock_is_free, timeout=30),
                "Store-Sperre blieb belegt, während der Lauf wartet",
            )
            result = self.cli("list", timeout=120)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertTrue(self.queued_run("T-4"), "Lauf wartet nicht mehr")
            self.assertTrue(self.lock_is_free(), "Store-Sperre ist belegt")
        finally:
            self.stop(holder)
            self.stop(proc)

    def test_roster_max_verify_einstellbar(self):
        result = self.ok(
            "settings", "set", "max_verify", "3", "--from", "mensch"
        )
        self.assertIn("max_verify: — → 3", result.stdout)

        with mock.patch.dict(os.environ, self.env):
            self.assertEqual(agents.load()["max_verify"], 3)
        payload = json.loads(self.ok("roster", "--json").stdout)
        self.assertEqual(payload["max_verify"], 3)

        before = self._read(self.roster)
        for value in ("0", "17", "x"):
            bad = self.cli(
                "settings", "set", "max_verify", value, "--from", "mensch"
            )
            self.assertNotEqual(bad.returncode, 0, value)
            self.assertIn("max_verify", bad.stderr, value)
            self.assertEqual(self._read(self.roster), before, value)

