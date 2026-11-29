"""Konfigurationsdatei: Pfad, Vorlage, Vorrang und Fehler."""
import json
import os
import plistlib
import sys
import unittest

from fabric.tests.support import FabricCase

DARWIN = sys.platform == "darwin"
LINUX = sys.platform.startswith("linux")


class ConfigFileCase(FabricCase):
    def write_config(self, text):
        self._write(self.config_file, text)
        return self.config_file

    def ticket_id(self):
        return self.new("Konfig-Heim", repo=self.default_repo())


class PathTests(ConfigFileCase):
    def test_hidden_config_und_xdg(self):
        result = self.ok("config", "path")
        self.assertEqual(result.stdout.strip(), self.config_file)

        if sys.platform.startswith("win"):
            appdata = os.path.join(self.tmp, "appdata")
            result = self.ok(
                "config", "path", env={"HEDDLE_CONFIG": "", "APPDATA": appdata}
            )
            self.assertEqual(
                result.stdout.strip(),
                os.path.join(appdata, "heddle", "config.toml"),
            )
            return
        xdg = os.path.join(self.tmp, "xdg")
        result = self.ok(
            "config", "path", env={"HEDDLE_CONFIG": "", "XDG_CONFIG_HOME": xdg}
        )
        self.assertEqual(
            result.stdout.strip(), os.path.join(xdg, "heddle", "config.toml")
        )


class ShowTests(ConfigFileCase):
    def test_show_json_quellen(self):
        self.write_config("lock_timeout = 7\nhome = %s\n" % json.dumps(self.home))
        payload = json.loads(
            self.ok("config", "show", "--json", env={"HEDDLE_HOME": ""}).stdout
        )
        self.assertEqual(payload["path"], self.config_file)
        self.assertTrue(payload["datei"])
        rows = {row["key"]: row for row in payload["values"]}
        self.assertEqual(rows["lock_timeout"]["value"], "7")
        self.assertEqual(rows["lock_timeout"]["source"], "datei")
        self.assertEqual(rows["home"]["value"], self.home)
        self.assertEqual(rows["home"]["source"], "datei")
        self.assertEqual(rows["verify_stall"]["value"], "600")
        self.assertEqual(rows["verify_stall"]["source"], "standard")

    def test_env_schlaegt_datei(self):
        self.write_config("lock_timeout = 7\n")
        payload = json.loads(
            self.ok(
                "config", "show", "--json",
                env={"HEDDLE_LOCK_TIMEOUT": "9"},
            ).stdout
        )
        rows = {row["key"]: row for row in payload["values"]}
        self.assertEqual(rows["lock_timeout"]["value"], "9")
        self.assertEqual(rows["lock_timeout"]["source"], "env")

    def test_show_text_hat_alle_schluessel(self):
        result = self.ok("config", "show")
        for key in (
            "home", "lock_timeout", "tick_autostart", "claude_json",
            "claude_projects", "omp_sessions", "preview_root", "verify_wait",
            "verify_stall", "wake_retry_delay", "launch_agents_dir",
            "systemd_user_dir",
        ):
            self.assertIn(key, result.stdout)
        self.assertNotIn("roster", result.stdout)


class InitTests(ConfigFileCase):
    def test_init_legt_kommentierte_vorlage_an(self):
        result = self.ok("config", "init")
        self.assertIn(self.config_file, result.stdout)
        text = self._read(self.config_file)
        for line in text.splitlines():
            if line.strip():
                self.assertTrue(line.startswith("#"), line)
        self.assertIn("# home =", text)
        self.assertIn("# lock_timeout = 30", text)

        again = self.cli("config", "init")
        self.assertEqual(again.returncode, 1)
        self.assertIn("existiert bereits", again.stderr)

        self.ok("config", "init", "--force")


class ErrorTests(ConfigFileCase):
    def test_kaputte_datei_bricht_jeden_befehl_ab(self):
        self.write_config("home = \n")
        result = self.cli("list")
        self.assertEqual(result.returncode, 1)
        self.assertTrue(
            result.stderr.startswith("Fehler: " + self.config_file + ":"),
            result.stderr,
        )
        # `config path` braucht die Datei nicht.
        path = self.ok("config", "path")
        self.assertEqual(path.stdout.strip(), self.config_file)
        # Hilfe ebenso wenig.
        self.ok("list", "--help")

    def test_unbekannter_schluessel(self):
        self.write_config("unbekannt = 1\n")
        result = self.cli("list")
        self.assertEqual(result.returncode, 1)
        self.assertIn("unbekannter Schlüssel", result.stderr)

    def test_roster_ist_kein_dateischluessel(self):
        self.write_config('roster = "/tmp/roster.json"\n')
        result = self.cli("list")
        self.assertEqual(result.returncode, 1)
        self.assertIn('unbekannter Schlüssel "roster"', result.stderr)

    def test_falscher_typ(self):
        self.write_config('lock_timeout = "viel"\n')
        result = self.cli("list")
        self.assertEqual(result.returncode, 1)
        self.assertIn("erwartet eine Zahl", result.stderr)


class HomeTests(ConfigFileCase):
    def test_home_aus_datei_fuer_list(self):
        tid = self.ticket_id()
        self.write_config("home = %s\n" % json.dumps(self.home))
        result = self.ok("list", env={"HEDDLE_HOME": ""})
        self.assertIn(tid, result.stdout)

    def test_env_home_schlaegt_datei(self):
        tid = self.ticket_id()
        other = os.path.join(self.tmp, "anderes-home")
        self.write_config("home = %s\n" % json.dumps(other))
        result = self.ok("list", env={"HEDDLE_HOME": self.home})
        self.assertIn(tid, result.stdout)


class WatcherHomeTests(ConfigFileCase):
    def standard_home(self):
        return os.path.join(self.fake_home, ".local", "share", "heddle")

    @unittest.skipUnless(DARWIN, "launchd nur auf macOS")
    def test_plist_backt_home_aus_datei(self):
        agents = os.path.join(self.tmp, "LaunchAgents")
        self.write_config("home = %s\n" % json.dumps(self.standard_home()))
        self.ok(
            "tick", "--install",
            env={
                "HEDDLE_HOME": "",
                "HEDDLE_LAUNCH_AGENTS_DIR": agents,
                "HEDDLE_TICK_NO_LAUNCHCTL": "1",
            },
        )
        with open(os.path.join(agents, "dev.heddle.tick.plist"), "rb") as handle:
            data = plistlib.load(handle)
        self.assertEqual(
            data["EnvironmentVariables"]["HEDDLE_HOME"], self.standard_home()
        )

    @unittest.skipUnless(LINUX, "systemd nur auf Linux")
    def test_unit_backt_home_aus_datei(self):
        units = os.path.join(self.tmp, "systemd-user")
        self.write_config("home = %s\n" % json.dumps(self.standard_home()))
        self.ok(
            "tick", "--install",
            env={
                "HEDDLE_HOME": "",
                "HEDDLE_SYSTEMD_USER_DIR": units,
                "HEDDLE_TICK_NO_SYSTEMCTL": "1",
            },
        )
        service = self._read(os.path.join(units, "heddle-tick.service"))
        self.assertIn("HEDDLE_HOME=" + self.standard_home(), service)
