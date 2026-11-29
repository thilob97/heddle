"""Vorschau-Instanz je Worktree: eigenes Home, eigener Core, eigene Screenshots.

Die Vorschau läuft unter `/tmp/heddle-preview/<ID>` und sieht weder das Fenster
noch die echten Ticketdaten des Menschen.
"""
import hashlib
import json
import os
import re
import shutil
import signal
import subprocess
import sys
import time
from datetime import datetime

from . import clock
from .errors import FabError

APP = "herdr-app"
HC = "hc"
POLL = 0.25
START_TIMEOUT = 30.0
STOP_TIMEOUT = 5.0
CHECK_TIMEOUT = 600
COPY_ITEMS = ("settings.json", "keys.json", "layouts", "mods", "fabric")
FAB = os.path.join(
    os.path.dirname(os.path.dirname(os.path.realpath(__file__))), "heddle"
)
MARKER_ENV = "HEDDLE_PREVIEW_ID"


def root(ticket_id):
    # Bewusst /tmp statt tempfile: unter macOS liegt TMPDIR so tief, dass der
    # Core-Socket-Pfad der Vorschau das Systemlimit überschreitet.
    base = os.environ.get("HEDDLE_PREVIEW_ROOT") or os.path.join("/tmp", "heddle-preview")
    return os.path.join(base, _short_id(ticket_id, ROOT_MAX))


ROOT_MAX = 8


def _short_id(ticket_id, limit, prefix=""):
    """Lesbare ID bis `limit` Zeichen, sonst ein stabiler Kurzhash gleicher Länge.

    Ordnername und Sessionname gehen beide in den Socket-Pfad des Vorschau-Cores
    ein (/tmp/heddle-preview/<ID>/userhome/…/<Session>); zusammen dürfen sie das
    macOS-Limit von 103 Bytes nicht sprengen.
    """
    text = prefix + str(ticket_id)
    if len(text) <= limit:
        return text
    digest = hashlib.sha1(str(ticket_id).encode("utf-8")).hexdigest()
    return (prefix or "p") + digest[: limit - len(prefix or "p")]


def home(ticket_id):
    return os.path.join(root(ticket_id), "home")


def heddle_home(ticket_id):
    return os.path.join(home(ticket_id), "data", "fabric")


def state_path(ticket_id):
    return os.path.join(root(ticket_id), "preview.json")


def load_state(ticket_id):
    try:
        with open(state_path(ticket_id), encoding="utf-8") as handle:
            data = json.load(handle)
    except (FileNotFoundError, NotADirectoryError, json.JSONDecodeError):
        return None
    return data if isinstance(data, dict) else None


def _write_state(ticket_id, state):
    path = state_path(ticket_id)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    temporary = path + ".tmp"
    with open(temporary, "w", encoding="utf-8") as handle:
        json.dump(state, handle, ensure_ascii=False)
    os.replace(temporary, path)


def _pid_alive(pid):
    try:
        pid = int(pid)
    except (TypeError, ValueError):
        return False
    if pid <= 0:
        return False
    try:
        os.kill(pid, 0)
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    return True


def _process_started(pid):
    """Startzeit des Prozesses; None, wenn sie nicht lesbar ist."""
    try:
        result = subprocess.run(
            ["ps", "-o", "lstart=", "-p", str(pid)],
            capture_output=True,
            text=True,
            timeout=5,
        )
    except (FileNotFoundError, subprocess.TimeoutExpired):
        return None
    if result.returncode != 0:
        return None
    return result.stdout.strip() or None


def _process_group(pid):
    try:
        return os.getpgid(int(pid))
    except (ProcessLookupError, TypeError, ValueError):
        return None


def _process_marker(pid):
    """HEDDLE_PREVIEW_ID des Prozesses als (lesbar, Wert).

    Linux legt die Umgebung unter /proc ab. macOS gibt fremde Umgebungen
    nicht heraus; dort ist der Marker nicht lesbar.
    """
    try:
        pid = int(pid)
    except (TypeError, ValueError):
        return False, None
    try:
        with open(f"/proc/{pid}/environ", "rb") as handle:
            raw = handle.read()
    except OSError:
        return False, None
    prefix = MARKER_ENV.encode() + b"="
    for entry in raw.split(b"\0"):
        if entry.startswith(prefix):
            return True, entry[len(prefix):].decode("utf-8", "replace")
    return True, None


def _process_cwd(pid):
    try:
        result = subprocess.run(
            ["lsof", "-a", "-p", str(pid), "-d", "cwd", "-Fn"],
            capture_output=True,
            text=True,
            timeout=5,
        )
    except (FileNotFoundError, subprocess.TimeoutExpired):
        return None
    if result.returncode != 0:
        return None
    for line in result.stdout.splitlines():
        if line.startswith("n") and len(line) > 1:
            return os.path.realpath(line[1:])
    return None


def _owned(state):
    """Prozessgruppe, wenn die gespeicherte PID noch der eigene Prozess ist.

    Startzeit, Gruppe und Marker müssen live stimmen. Wo der Marker nicht
    lesbar ist (macOS), muss stattdessen das Arbeitsverzeichnis das
    Vorschau-Home sein.
    """
    state = state or {}
    try:
        pid = int(state.get("pid"))
    except (TypeError, ValueError):
        return None
    if not _pid_alive(pid):
        return None
    started = state.get("started")
    if not started or _process_started(pid) != started:
        return None
    pgid = _process_group(pid)
    try:
        stored = int(state.get("pgid"))
    except (TypeError, ValueError):
        return None
    if pgid is None or pgid != stored:
        return None
    marker = state.get("marker")
    if not marker:
        return None
    readable, live = _process_marker(pid)
    if readable:
        if live != marker:
            return None
    else:
        home = state.get("home")
        if not home or _process_cwd(pid) != os.path.realpath(home):
            return None
    return pgid


def is_running(ticket_id):
    state = load_state(ticket_id)
    if not state:
        return False
    if state.get("pid"):
        if _owned(state) is not None:
            return True
        if _pid_alive(state.get("pid")):
            return False
    try:
        result = subprocess.run(
            [APP, "status"],
            cwd=state["home"],
            env=environment(state),
            capture_output=True,
            text=True,
            timeout=10,
        )
    except (FileNotFoundError, subprocess.TimeoutExpired):
        return False
    return result.returncode == 0


def environment(state):
    """Umgebung der Vorschau: eigenes Home, eigener Core, eigenes Roster.

    Ein geerbtes `HC_TERMINAL_SOCKET` würde die Vorschau an den Core des
    Menschen hängen; es wird deshalb entfernt, damit `HC_SESSION` greift.
    """
    env = dict(os.environ)
    for key in ("HC_TERMINAL_SOCKET", "HC_SCOPE", "HC_TERMINAL_ID", "HEDDLE_ROSTER"):
        env.pop(key, None)
    env.update(
        {
            "HOME": state["userhome"],
            "HERDR_APP_HOME": state["home"],
            "HEDDLE_HOME": state["heddle_home"],
            "HEDDLE_TICK_AUTOSTART": "0",
            "HC_SESSION": state["session"],
        }
    )
    if state.get("marker"):
        env[MARKER_ENV] = state["marker"]
    return env


SESSION_MAX = 10


def _session_name(ticket_id):
    """Kurzer HC_SESSION-Name der Vorschau.

    HC_SESSION steckt im Unix-Socket-Pfad, der auf macOS höchstens 103 Bytes
    lang sein darf; mehr als 10 Zeichen sprengen das (z. B. „heddlep-qa-inbox“
    mit 107 Bytes). Längere IDs (ab T-1000) bekommen deshalb einen stabilen
    Kurzhash statt des lesbaren Namens.
    """
    readable = "heddlep-" + re.sub(r"[^a-z0-9]", "-", str(ticket_id).lower())
    if len(readable) <= SESSION_MAX:
        return readable
    digest = hashlib.sha1(str(ticket_id).encode("utf-8")).hexdigest()
    return "fabp" + digest[: SESSION_MAX - 4]


def _detail(result):
    return (result.stderr or result.stdout).strip() or f"Exit {result.returncode}"


def _signal_group(pgid, sig):
    try:
        os.killpg(pgid, sig)
    except (ProcessLookupError, PermissionError, ValueError):
        pass


def _terminate(state, timeout=STOP_TIMEOUT):
    """Beendet nur den eigenen Vorschau-Prozess samt Prozessgruppe.

    Gibt einen Hinweis zurück, wenn die gespeicherte PID nicht mehr zum
    eigenen Prozess gehört; dann wurde nichts signalisiert.
    """
    pid = (state or {}).get("pid")
    if not pid or not _pid_alive(pid):
        return None
    pgid = _owned(state)
    if pgid is None:
        return f"PID {pid} gehört nicht mehr zur Vorschau; kein Signal gesendet"
    _signal_group(pgid, signal.SIGTERM)
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        if _owned(state) is None:
            return None
        time.sleep(0.1)
    if _owned(state) is not None:
        _signal_group(pgid, signal.SIGKILL)
    return None


def _copy_worktree(worktree, target):
    for name in COPY_ITEMS:
        source = os.path.join(worktree, name)
        if not os.path.exists(source):
            continue
        destination = os.path.join(target, name)
        if os.path.isdir(source):
            shutil.copytree(source, destination)
        else:
            shutil.copy2(source, destination)


def _seed_window(state, page="board"):
    """Erste Ansicht ohne Willkommens-Overlay: gewünschte Fabric-Seite."""
    path = os.path.join(state["home"], "shared.json")
    if os.path.exists(path):
        return
    if page == "context":
        route = {"page": "ticket"}
    elif page == "knowledge":
        route = {"page": "repos"}
    else:
        route = {"page": page or "board"}
    payload = {
        "frame.welcomed": "finished",
        "layout": "fabric",
        "fabric.route": route,
        "fabric.selected": "T-1",
        "fabric.previewWindow": True,
        # Toasts sollen auch außerhalb der Ruhezeit (22–8) im Screenshot
        # erscheinen; die Vorschau zeigt Demo-Daten, keine echten Meldungen.
        "fabric.notify": {"enabled": True, "quiet_from": 0, "quiet_to": 0},
    }
    if page == "repos":
        payload["fabric.repoTab"] = "project"
    if page == "knowledge":
        payload["fabric.repoTab"] = "wissen"
    if page == "context":
        payload["fabric.contextPreview"] = {
            "kind": "ticket",
            "ref": "T-1",
            "at": clock.now_ms(),
        }
    with open(path, "w", encoding="utf-8") as handle:
        json.dump(payload, handle, ensure_ascii=False)


def _seed_metrics(state):
    """Demokosten und -liegezeiten in der Vorschau-Datenbank anlegen.

    Nur in der DB, nicht in den Lesemodellen: `heddle tick` baut das Lesemodell aus
    der DB neu und würde injizierte Werte sonst wieder verlieren.
    """
    from . import events, index, store

    now = clock.now_ms()
    sessions = [
        {
            "agent": "zap",
            "name": "heddle-herdr-app-zap-t-1",
            "terminal": "t1",
            "started_at": now - 3300000,
        },
        {
            "agent": "ada",
            "name": "heddle-herdr-app-ada-t-1",
            "terminal": "t2",
            "started_at": now - 1500000,
        },
    ]
    cost = {
        "currency": "USD",
        "total": 0.42,
        "today": 0.42,
        "sessions": [
            {
                "agent": "zap",
                "name": sessions[0]["name"],
                "started_at": sessions[0]["started_at"],
                "cost": 0.31,
                "source": "omp",
                "files": 1,
            },
            {
                "agent": "ada",
                "name": sessions[1]["name"],
                "started_at": sessions[1]["started_at"],
                "cost": 0.11,
                "source": "claude",
                "files": 1,
            },
        ],
        "at": now,
    }
    keys = {
        "HOME": state["userhome"],
        "HEDDLE_HOME": state["heddle_home"],

    }
    previous = {key: os.environ.get(key) for key in keys}
    os.environ.update(keys)
    try:
        with store.locked():
            try:
                ticket = store.load("T-1")
            except FabError:
                return
            ticket.update(
                sessions=sessions,
                max_cost=5,
                cost=cost,
                status="review",
                assignee="zap",
                waiting=["mensch"],
            )
            store.save(ticket, touch=False)
            for row in (
                {"kind": "dispatch", "at": now - 3300000},
                {"kind": "wake", "target": "ada", "text": "gestartet", "at": now - 2700000},
                {"kind": "verdict", "text": "pass: Demo", "at": now - 2100000},
                {"kind": "handover", "text": "Demo", "at": now - 1500000},
                {"kind": "comment", "actor": "mensch", "text": "Demo", "at": now - 900000},
            ):
                store.event_append(
                    row["kind"], "T-1", actor=row.get("actor", "heddle"),
                    target=row.get("target", ""), text=row.get("text", ""),
                    at=row["at"],
                )
            index.rebuild()
    finally:
        for key, value in previous.items():
            if value is None:
                os.environ.pop(key, None)
            else:
                os.environ[key] = value


def _seed_pipelines(state):
    """Demo-Pipelines in der Vorschau-Datenbank anlegen.

    Screenshots brauchen einen roten Lauf mit übersprungenen Schritten: nur so
    sind Fehler-Badge, automatisch aufgeklappte Logzeilen und die übersprungenen
    Folgeschritte zu sehen. Der grüne Repo-Test dient als Gegenstück.
    """
    from . import store

    keys = {
        "HOME": state["userhome"],
        "HEDDLE_HOME": state["heddle_home"],

    }
    previous = {key: os.environ.get(key) for key in keys}
    os.environ.update(keys)
    try:
        with store.locked():
            green = store.pipeline_run_new(
                trigger="repo-test",
                repo=state["home"],
                worktree=state["home"],
                branch="main",
                head="a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0",
            )
            store.pipeline_step_add(
                green, 0, "unittest", "python3 -m unittest", "pass",
                duration_ms=7300, exit_code=0,
                stdout="ran 42 tests in 7,1 s\n\nOK",
            )
            store.pipeline_step_add(
                green, 1, "check-fabric", "heddle check mods", "pass",
                duration_ms=11100, exit_code=0,
                stdout="fabric: 12 Module geprüft\nkeine Befunde",
            )
            store.pipeline_run_finish(green, "pass", 18400)
            try:
                ticket = store.load("T-1")
            except FabError:
                ticket = {}
            red = store.pipeline_run_new(
                trigger="verify",
                ticket="T-1",
                repo=str(ticket.get("repo") or state["home"]),
                worktree=str(ticket.get("worktree") or state["home"]),
                branch=str(ticket.get("branch") or "heddle/T-1-pipeline-badges"),
                head=str(
                    ticket.get("head")
                    or "3f9c2a1d4b5e6f708192a3b4c5d6e7f8091a2b3c"
                ),
            )
            store.pipeline_step_add(
                red, 0, "verify.sh", "./verify.sh", "pass",
                duration_ms=1100, exit_code=0,
                stdout="prüfung ok\nzweite zeile",
            )
            store.pipeline_step_add(
                red, 1, "mod-fabric", "node --test", "fail",
                duration_ms=2100, exit_code=1,
                stdout="# tests 42\n# pass 41",
                stderr="not ok 7 - Pipeline-Badge\n  AssertionError: erwartet grün",
            )
            store.pipeline_step_add(
                red, 2, "check-fabric", "heddle check mods", "skipped",
            )
            store.pipeline_step_add(
                red, 3, "check-toast", "heddle check toast", "skipped",
            )
            store.pipeline_run_finish(red, "fail", 3200)
    finally:
        for key, value in previous.items():
            if value is None:
                os.environ.pop(key, None)
            else:
                os.environ[key] = value


def _seed_alarm(state):
    """Roten main-Lauf und pausierten Autopilot für die Alarm-Ansicht anlegen."""
    from . import index, store

    keys = {
        "HOME": state["userhome"],
        "HEDDLE_HOME": state["heddle_home"],
    }
    previous = {key: os.environ.get(key) for key in keys}
    os.environ.update(keys)
    try:
        with store.locked():
            now = store.now_ms()
            run = store.pipeline_run_new(
                trigger="main",
                ticket="T-1",
                repo=state["home"],
                worktree=state["home"],
                branch="main",
                head="a1b2c3d4e5f6a7b8c9d0e1f2a3b4c5d6e7f8a9b0",
            )
            store.pipeline_step_add(
                run, 0, "mod-fabric", "node --test mods/fabric", "fail",
                duration_ms=2100, exit_code=1,
                stderr="not ok 7 - Alarm-Banner",
            )
            store.pipeline_step_add(
                run, 1, "check-fabric", "heddle check mods", "skipped",
            )
            store.pipeline_run_finish(run, "fail", 3200)
            payload = {
                "state": "paused",
                "reason": "main nach Merge rot – Abnahmen pausiert",
                "end": "",
                "updated_at": now,
                "paused_since": now - 60000,
                "last_action": "ROT nach T-1: Revert, Abnahmen pausiert",
                "log": "db",
                "pid": 0,
            }
            store.meta_set(
                store.AUTOPILOT_KEY, json.dumps(payload, ensure_ascii=False)
            )
            store.meta_set(store.AUTOPILOT_PAUSE_KEY, payload["reason"])
            for line in (
                "07:50:00 ROT nach T-1: Revert, Abnahmen pausiert",
                "07:51:00 Autopilot gestartet, Ende offen",
                "07:52:00 ROT nach T-1: main nach Merge rot",
            ):
                store.autopilot_log_append(line, at=now)
            # Der Alarm steht im Lesemodell `index`; ohne diesen Lauf sähe die
            # Vorschau bis zum nächsten `heddle`-Aufruf keinen Banner.
            index.rebuild()
    finally:
        for key, value in previous.items():
            if value is None:
                os.environ.pop(key, None)
            else:
                os.environ[key] = value


def _seed_knowledge_repo(state):
    """Demorepo im Vorschau-Home mit gefülltem Wissensordner anlegen.

    Nur die Vorschau-Kopie wird angefasst; das echte Repo und echte
    Ticketdaten bleiben unberührt.
    """
    home = state["home"]
    try:
        result = subprocess.run(
            ["git", "init", "-b", "main"],
            cwd=home,
            capture_output=True,
            text=True,
            timeout=60,
        )
    except FileNotFoundError:
        raise FabError("git ist nicht im PATH")
    except subprocess.TimeoutExpired:
        raise FabError("Demo-Repo für die Wissensansicht: git init zu langsam")
    if result.returncode != 0:
        raise FabError(f"Demo-Repo nicht angelegt: {_detail(result)}")
    folder = os.path.join(home, ".fabric", "knowledge")
    os.makedirs(folder, exist_ok=True)
    with open(os.path.join(folder, "handbuch.md"), "w", encoding="utf-8") as handle:
        handle.write("# Handbuch\n\nKurze Anleitung für die Vorschau.\n")
    with open(os.path.join(folder, "skizze.pdf"), "wb") as handle:
        handle.write(b"%PDF-1.4\n% Vorschau-Skizze\n%%EOF\n")
    return home


def _seed_config(state):
    """Roster, Prompts und Vorlagen aus der DB des Aufrufers in die Vorschau-DB
    legen: Konfiguration liegt nur noch in SQLite, nicht mehr im Repo."""
    from . import store

    with store.locked():
        data = store.config_export()
    keys = {"HOME": state["userhome"], "HEDDLE_HOME": state["heddle_home"]}
    previous = {key: os.environ.get(key) for key in keys}
    os.environ.update(keys)
    try:
        with store.locked():
            store.config_import(data)
    finally:
        for key, value in previous.items():
            if value is None:
                os.environ.pop(key, None)
            else:
                os.environ[key] = value


def _seed(state, ticket, worktree, repo=None):
    env = environment(state)
    title = ticket.get("title") or ""
    command = [
        sys.executable,
        FAB,
        "new",
        f"Vorschau {ticket['id']}: {title}",
        "--no-wake",
    ]
    if repo:
        command += ["--repo", repo]
    try:
        result = subprocess.run(
            command,
            cwd=worktree,
            env=env,
            capture_output=True,
            text=True,
            timeout=120,
        )
    except FileNotFoundError:
        raise FabError("python3 ist nicht im PATH")
    except subprocess.TimeoutExpired:
        raise FabError(f"{ticket['id']}: Testdaten anzulegen hat zu lange gedauert")
    if result.returncode != 0:
        detail = (result.stderr or result.stdout).strip() or f"Exit {result.returncode}"
        raise FabError(f"{ticket['id']}: Testdaten nicht angelegt: {detail}")


def _wait_ready(state, ticket_id):
    env = environment(state)
    deadline = time.monotonic() + START_TIMEOUT
    while True:
        try:
            result = subprocess.run(
                [APP, "status"],
                cwd=state["home"],
                env=env,
                capture_output=True,
                text=True,
                timeout=10,
            )
        except FileNotFoundError:
            raise FabError("herdr-app ist nicht im PATH")
        except subprocess.TimeoutExpired:
            result = None
        if result is not None and result.returncode == 0:
            return
        if time.monotonic() >= deadline:
            notice = _terminate(state)
            if notice:
                print(f"{ticket_id}: {notice}", file=sys.stderr)
                try:
                    os.remove(state_path(ticket_id))
                except OSError:
                    pass
            raise FabError(
                f"{ticket_id}: Vorschau-Core wurde in {int(START_TIMEOUT)} s nicht bereit"
            )
        time.sleep(POLL)


def start(ticket, page="board"):
    ticket_id = ticket["id"]
    worktree = ticket.get("worktree")
    if not worktree or not os.path.isdir(worktree):
        raise FabError(
            f"{ticket_id}: Worktree fehlt ({worktree or 'kein Pfad'}); "
            f"heddle dispatch legt ihn an"
        )
    if load_state(ticket_id) is not None:
        stop(ticket_id)
    elif os.path.isdir(root(ticket_id)):
        shutil.rmtree(root(ticket_id), ignore_errors=True)
    base = root(ticket_id)
    state = {
        "ticket": ticket_id,
        "pid": None,
        "pgid": None,
        "started": None,
        "marker": f"{ticket_id}-{os.getpid()}-{os.urandom(8).hex()}",
        "session": _session_name(ticket_id),
        "home": home(ticket_id),
        "userhome": os.path.join(base, "userhome"),
        "heddle_home": heddle_home(ticket_id),
        "log": os.path.join(base, "app.log"),
        "page": page or "board",
        "started_at": clock.now_ms(),
    }
    for folder in (
        state["home"],
        os.path.join(state["home"], "data"),
        state["heddle_home"],
        state["userhome"],
        os.path.join(base, "shots"),
    ):
        os.makedirs(folder, exist_ok=True)
    _copy_worktree(worktree, state["home"])
    _seed_window(state, page)
    _seed_config(state)
    demo_repo = _seed_knowledge_repo(state) if page == "knowledge" else None
    _seed(state, ticket, worktree, repo=demo_repo)
    _seed_metrics(state)
    _seed_pipelines(state)
    _seed_alarm(state)
    with open(state["log"], "a", encoding="utf-8") as log:
        try:
            process = subprocess.Popen(
                [APP],
                cwd=state["home"],
                env=environment(state),
                stdin=subprocess.DEVNULL,
                stdout=log,
                stderr=subprocess.STDOUT,
                start_new_session=True,
            )
        except FileNotFoundError:
            raise FabError("herdr-app ist nicht im PATH")
    state["pid"] = process.pid
    state["pgid"] = _process_group(process.pid)
    for _ in range(5):
        state["started"] = _process_started(process.pid)
        if state["started"]:
            break
        time.sleep(0.05)
    if not state["started"] or state["pgid"] is None:
        _signal_group(process.pid, signal.SIGKILL)
        raise FabError(f"{ticket_id}: Identität der Vorschau nicht lesbar")
    _write_state(ticket_id, state)
    _wait_ready(state, ticket_id)
    return state


def shot(ticket):
    ticket_id = ticket["id"]
    state = load_state(ticket_id)
    if not state:
        raise FabError(f"{ticket_id}: keine Vorschau")
    shots = os.path.join(root(ticket_id), "shots")
    os.makedirs(shots, exist_ok=True)
    stamp = datetime.fromtimestamp(clock.now_ms() / 1000).strftime(
        "%Y%m%d-%H%M%S-%f"
    )[:-3]
    png = os.path.join(shots, f"{stamp}-{state.get('pid')}.png")
    try:
        result = subprocess.run(
            [APP, "shot", png],
            cwd=state["home"],
            env=environment(state),
            capture_output=True,
            text=True,
            timeout=60,
        )
    except FileNotFoundError:
        raise FabError("herdr-app ist nicht im PATH")
    except subprocess.TimeoutExpired:
        raise FabError(f"{ticket_id}: Screenshot hat zu lange gedauert")
    if result.returncode != 0:
        raise FabError(f"{ticket_id}: Screenshot fehlgeschlagen: {_detail(result)}")
    if not os.path.isfile(png):
        raise FabError(f"{ticket_id}: Screenshot fehlt: {png}")
    return png


def stop(ticket_id):
    state = load_state(ticket_id)
    base = root(ticket_id)
    if state is None:
        if not os.path.isdir(base):
            raise FabError(f"{ticket_id}: keine Vorschau")
        state = {
            "ticket": ticket_id,
            "pid": None,
            "session": _session_name(ticket_id),
            "home": home(ticket_id),
            "userhome": os.path.join(base, "userhome"),
            "heddle_home": heddle_home(ticket_id),
            "log": os.path.join(base, "app.log"),
        }
        keep = {}
    else:
        keep = state
    notice = _terminate(state)
    if notice:
        print(f"{ticket_id}: {notice}", file=sys.stderr)
    try:
        subprocess.run(
            [HC, "server", "stop"],
            cwd=state["home"] if os.path.isdir(state["home"]) else base,
            env=environment(state),
            capture_output=True,
            text=True,
            timeout=30,
        )
    except (FileNotFoundError, subprocess.TimeoutExpired):
        pass
    shutil.rmtree(base, ignore_errors=True)
    return keep


def check_mods(repo_top):
    folder = os.path.join(repo_top, "mods")
    names = []
    if os.path.isdir(folder):
        names = sorted(
            name
            for name in os.listdir(folder)
            if os.path.isfile(os.path.join(folder, name, "main.js"))
        )
    rows = []
    lines = []
    for name in names:
        path = os.path.abspath(os.path.join(folder, name))
        try:
            result = subprocess.run(
                [APP, "check", path],
                cwd=repo_top,
                stdout=subprocess.PIPE,
                stderr=subprocess.STDOUT,
                text=True,
                timeout=CHECK_TIMEOUT,
            )
            output = (result.stdout or "").strip()
            ok = result.returncode == 0
        except FileNotFoundError:
            rows = [
                {
                    "name": APP,
                    "path": "",
                    "ok": False,
                    "output": "herdr-app ist nicht im PATH",
                }
            ]
            lines = ["herdr-app ist nicht im PATH"]
            break
        except subprocess.TimeoutExpired:
            output = f"Timeout nach {CHECK_TIMEOUT} s"
            ok = False
        rows.append({"name": name, "path": path, "ok": ok, "output": output})
        if ok:
            lines.append(f"mods/{name}: ok")
        else:
            lines.append(f"mods/{name}: rot" + (f"\n{output}" if output else ""))
    passed = all(row["ok"] for row in rows)
    return {
        "ok": passed,
        "state": "pass" if passed else "fail",
        "output": "\n".join(lines),
        "mods": rows,
    }
