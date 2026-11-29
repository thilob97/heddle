"""Datenhaltung: Counter unter Lock, parallele IDs, unbekannte Felder."""
import json
import os
import subprocess
import sys
import threading
import time
from datetime import datetime
from unittest import mock

from fabric.fablib import store
from fabric.tests.support import HEDDLE, FabricCase


class StoreTests(FabricCase):
    def _drop_db(self):
        """DB entfernen, damit die Altdateien-Migration wieder greift."""
        with self.store_env():
            store._close_conn()
            store._bootstrapped.discard(self.home)
            store._fallback.discard(self.home)
        for suffix in ("", "-wal", "-shm"):
            try:
                os.remove(os.path.join(self.home, "heddle.db" + suffix))
            except FileNotFoundError:
                pass

    def _newest_legacy_files(self):
        folder = os.path.join(self.home, "legacy")
        names = sorted(
            name for name in os.listdir(folder) if name.startswith("files-")
        )
        self.assertTrue(names, "kein legacy/files-* nach der Migration")
        return os.path.join(folder, names[-1])

    def test_ids_laufen_auch_parallel_fort(self):
        script = [HEDDLE, "new", "Parallel", "--repo", self.default_repo()]
        first = subprocess.Popen(script, cwd=self.tmp, env=self.env,
                                 stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        second = subprocess.Popen(script, cwd=self.tmp, env=self.env,
                                  stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
        results = []
        for process in (first, second):
            out, err = process.communicate(timeout=120)
            self.assertEqual(process.returncode, 0, err)
            results.append(out.strip())
        self.assertEqual(sorted(results), ["T-1", "T-2"])
        with self.store_env():
            for tid in ("T-1", "T-2"):
                self.assertIsNotNone(
                    store.read_model(store.ticket_model_key(tid)),
                    f"Lesemodell für {tid} fehlt",
                )
        third = self.new("Drittes")
        self.assertEqual(third, "T-3")

    def test_unbekannte_felder_bleiben_erhalten(self):
        tid = self.new("Felder")
        self.patch_ticket(tid, eigen={"x": [1, 2]}, notiz="bleibt")
        self.ok("status", tid, "doing", "--from", "mensch")
        self.ok("comment", tid, "--from", "zap", "hallo", "--no-wake")
        fresh = self.ticket(tid)
        self.assertEqual(fresh["eigen"], {"x": [1, 2]})
        self.assertEqual(fresh["notiz"], "bleibt")
        self.assertEqual(fresh["status"], "doing")
        self.assertEqual(len(fresh["comments"]), 2)

    def test_fehlende_felder_werden_ergaenzt(self):
        self._drop_db()
        path = os.path.join(self.home, "tickets", "T-1.json")
        self.write_file(path, json.dumps({"id": "T-1", "title": "Alt"}))
        result = self.ok("show", "T-1", "--json")
        ticket = json.loads(result.stdout)
        for field in (
            "id", "title", "status", "body", "repo", "base", "branch", "worktree",
            "assignee", "blocked_by", "waiting", "created_at", "updated_at",
            "created_by", "comments", "sessions", "checks", "verdict",
        ):
            self.assertIn(field, ticket)
        self.assertEqual(ticket["status"], "draft")
        self.assertEqual(ticket["blocked_by"], [])
        self.assertIsNone(ticket["checks"])
        legacy = self._newest_legacy_files()
        self.assertTrue(os.path.isfile(os.path.join(legacy, "tickets", "T-1.json")))
        self.assertIn("tickets", self.storage()["tables"])

    def test_index_ist_atomar_und_lesbar(self):
        tid = self.new("Atomar")
        payload = self.index()
        self.assertEqual(payload["tickets"][0]["id"], tid)
        self.assertFalse(os.path.exists(os.path.join(self.home, "index.json")))
        self.assertFalse(os.path.exists(os.path.join(self.home, "index.json.tmp")))

