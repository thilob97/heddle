"""Alarm-Engine: roter main, Pause, Stillstand und Quittieren."""
import json
import os
import re
from unittest import mock

from fabric.fablib import alarm, autopilot, index, store
from fabric.tests.support import FabricCase


class AlarmTests(FabricCase):
    def setUp(self):
        super().setUp()
        patcher = mock.patch.dict(
            os.environ,
            {"HEDDLE_HOME": self.home, "HEDDLE_NOW": ""},
        )
        patcher.start()
        self.addCleanup(patcher.stop)

    def main_run(
        self,
        state="fail",
        ticket="T-70",
        repo=None,
        head="",
        steps=(("mod-fabric", "fail"), ("check-fabric", "skipped")),
    ):
        with store.locked():
            run = store.pipeline_run_new(
                trigger="main",
                ticket=ticket or None,
                repo=repo or self.home,
                worktree=repo or self.home,
                branch="main",
                head=head,
            )
            for position, (name, step_state) in enumerate(steps):
                store.pipeline_step_add(
                    run, position, name, "sh", step_state,
                    exit_code=1 if step_state == "fail" else None,
                    stderr="not ok 7 - Alarm-Banner" if step_state == "fail" else "",
                )
            store.pipeline_run_finish(run, state, 1000)
        return run

    def run_at(self, now, **kwargs):
        with mock.patch.dict(os.environ, {"HEDDLE_NOW": str(now)}):
            return self.main_run(**kwargs)

    def test_pause_alarm_verschwindet_nach_resume_im_index(self):
        with mock.patch.dict(os.environ, {"HEDDLE_NOW": "1800000000000"}):
            autopilot.write_state("paused", reason="rot")
            autopilot._rebuild_index()
        self.assertEqual(
            [item["kind"] for item in self.index()["alarm"]["alarms"]], ["pause"]
        )

        self.ok("autopilot", "resume")
        self.assertFalse(self.index()["alarm"]["active"])

