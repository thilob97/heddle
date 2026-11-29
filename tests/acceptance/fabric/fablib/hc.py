"""Die einzige Stelle, die `hc` (herdr-core) aufruft."""
import hashlib
import json
import re
import subprocess

from .errors import HcError

ORCHESTRATOR = "heddle-orchestrator"
ORCHESTRATOR_SUFFIX = "-orchestrator"
NAME_LIMIT = 32
_NAME_OK = re.compile(r"[^a-z0-9-]")


def _clean(raw):
    return _NAME_OK.sub("-", str(raw).lower()).strip("-")


def _digest(raw):
    return hashlib.sha1(raw.encode("utf-8")).hexdigest()[:6]


def terminal_name(agent, tid, team=None):
    """`heddle-<team>-<agent>-<id>` oder alt `heddle-<agent>-<id>`, höchstens 32 Zeichen.

    Zu lange Namen behalten die Ticket-ID vollständig und bekommen einen
    Kurz-Hash der vollen Identität, damit zwei Tickets nie kollidieren.
    """
    tid = _clean(tid)
    agent = _clean(agent)
    team = _clean(team) if team else ""
    raw = f"heddle-{team}-{agent}-{tid}" if team else f"heddle-{agent}-{tid}"
    if len(raw) <= NAME_LIMIT:
        return raw
    tail = f"-{_digest(raw)}-{tid}"
    room = max(1, NAME_LIMIT - len("heddle-") - len(tail))
    core = (f"{team}-{agent}" if team else agent)[:room].rstrip("-")
    return f"heddle-{core}{tail}"


_TICKET_TAIL = re.compile(r"-t-(\d+)$")


def ticket_of(name):
    """Ticket-ID aus einem Fab-Terminalnamen (`heddle-…-t-<n>`), sonst None.

    Der Name bleibt der einzige Rückfall, wenn eine Session nie im Ticket
    vermerkt wurde: `hc ls --json` liefert keine Labels. Auch lange Namen
    behalten die Ticket-ID am Ende (siehe `terminal_name`).
    """
    match = _TICKET_TAIL.search(str(name or "").lower())
    return f"T-{match.group(1)}" if match else None


def orchestrator_name(team):
    """`heddle-<team>-orchestrator`; das alte globale Terminal bleibt `heddle-orchestrator`."""
    team = _clean(team)
    raw = f"heddle-{team}{ORCHESTRATOR_SUFFIX}"
    if len(raw) <= NAME_LIMIT:
        return raw
    tail = f"{ORCHESTRATOR_SUFFIX}"
    room = max(1, NAME_LIMIT - len("heddle-") - len(tail) - 1 - 6)
    core = f"{team[:room]}-{_digest(raw)}"
    return f"heddle-{core}{tail}"


def is_orchestrator(name):
    """Orchestrator-Terminal, neu (`heddle-<team>-orchestrator`) oder alt."""
    value = str(name or "")
    return value == ORCHESTRATOR or value.endswith(ORCHESTRATOR_SUFFIX)


def _run(args, timeout=120):
    try:
        return subprocess.run(["hc", *args], capture_output=True, text=True, timeout=timeout)
    except FileNotFoundError:
        raise HcError("hc ist nicht im PATH")
    except subprocess.TimeoutExpired:
        raise HcError(f"hc {' '.join(args)} hat zu lange gedauert")


def ls(all=False):
    """Terminalzeilen; mit `all` auch beendete (`hc ls --all --json`)."""
    args = ["ls", "--json"] + (["--all"] if all else [])
    result = _run(args, timeout=60)
    if result.returncode != 0:
        detail = (result.stderr or result.stdout).strip() or f"Exit {result.returncode}"
        raise HcError(f"hc {' '.join(args)}: {detail}")
    try:
        data = json.loads(result.stdout or "{}")
    except json.JSONDecodeError:
        raise HcError(f"hc {' '.join(args)} liefert kein JSON")
    rows = data.get("terminals") if isinstance(data, dict) else None
    return rows or []


def get(target, timeout=60):
    """`hc get <t> --json` als Dict; für Zeitstempel der letzten Ausgabe."""
    result = _run(["get", str(target), "--json"], timeout=timeout)
    if result.returncode != 0:
        detail = (result.stderr or result.stdout).strip() or f"Exit {result.returncode}"
        raise HcError(f"hc get: {detail}")
    try:
        data = json.loads(result.stdout or "{}")
    except json.JSONDecodeError:
        raise HcError("hc get --json liefert kein JSON")
    return data if isinstance(data, dict) else {}


def live():
    """Name → Zeile für alle Terminals mit state == live."""
    return {
        row["name"]: row
        for row in ls()
        if isinstance(row, dict) and row.get("name") and row.get("state") == "live"
    }


def read(target, timeout=60):
    """Bildschirm und Verlauf eines Terminals als Text; "" wenn nicht lesbar."""
    try:
        result = _run(["read", str(target), "--json"], timeout=timeout)
    except HcError:
        return ""
    if result.returncode != 0:
        return ""
    try:
        data = json.loads(result.stdout or "{}")
    except json.JSONDecodeError:
        return ""
    text = data.get("text") if isinstance(data, dict) else None
    return text if isinstance(text, str) else ""


def send_detail(address, text):
    """hc send; ein blockierter Agent nimmt die Nachricht erst mit --force an.

    Rückgabe: (ok, detail). `detail` ist die knappe Meldung, wenn beide
    Versuche scheitern, sonst "".
    """
    result = _run(["send", str(address), text], timeout=120)
    if result.returncode != 0:
        result = _run(["send", str(address), text, "--force"], timeout=120)
    if result.returncode == 0:
        return True, ""
    detail = (result.stderr or result.stdout).strip() or f"Exit {result.returncode}"
    return False, detail


def send(address, text):
    """hc send; nur das Ergebnis, Details über `send_detail`."""
    return send_detail(address, text)[0]


def run(name, cwd, argv, prompt, labels=None, want_json=True):
    """`hc run --bg …`; gibt die JSON-Antwort zurück (mit `address`).

    `prompt=None` hängt keinen Prompt als letztes Argument an.
    """
    if not argv:
        raise HcError("Startbefehl fehlt (argv im Roster)")
    args = ["run", "--bg"]
    if want_json:
        args.append("--json")
    args += ["--name", name, "--cwd", cwd]
    for key, value in (labels or {}).items():
        args += ["--label", f"{key}={value}"]
    args += ["--no-parent", "--outlive-parent", "--", *argv]
    if prompt is not None:
        args.append(prompt)
    result = _run(args, timeout=120)
    if result.returncode != 0:
        detail = (result.stderr or result.stdout).strip() or f"Exit {result.returncode}"
        raise HcError(f"hc run: {detail}")
    if not want_json:
        return {}
    try:
        answer = json.loads(result.stdout or "{}")
    except json.JSONDecodeError:
        raise HcError("hc run --json liefert kein JSON")
    if not answer.get("address"):
        raise HcError("hc run --json nennt keine Terminaladresse")
    return answer


def kill(target):
    if not target:
        return False
    result = _run(["kill", str(target)], timeout=60)
    return result.returncode == 0
