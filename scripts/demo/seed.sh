#!/usr/bin/env bash
# Legt die Demo-Ablage für Screenshots und Videos an. Läuft in einem
# Linux-Container (VHS-Image); /demo ist die Ablage, /work das Repo.
set -euo pipefail

HEDDLE=/demo/bin/heddle
REPO=/demo/kasse
export HEDDLE_HOME=/demo/home
export HOME=/demo/home
export HEDDLE_TICK_AUTOSTART=0
export PATH=/demo/bin:$PATH
export GIT_AUTHOR_NAME="mensch" GIT_AUTHOR_EMAIL="mensch@example.test"
export GIT_COMMITTER_NAME="mensch" GIT_COMMITTER_EMAIL="mensch@example.test"

rm -rf /demo/home /demo/kasse /demo/seed
mkdir -p /demo/home /demo/kasse/src /demo/kasse/.fabric /demo/seed

# hc und Herdr sind auf einem Aufnahmerechner nicht installiert; die Demo
# braucht dispatch (Branch/Worktree) und accept (Sessions beenden) ohne sie.
cat >/demo/bin/hc <<'STUB'
#!/bin/sh
case "$1" in
  ls) printf '{"terminals":[]}\n' ;;
  run) printf '{"address":"heddle:demo"}\n' ;;
  read) printf '{"text":""}\n' ;;
  *) exit 0 ;;
esac
STUB
cat >/demo/bin/herdr-app <<'STUB'
#!/bin/sh
[ "${1:-}" = "ls" ] && printf '{"spaces":[]}\n'
exit 0
STUB
chmod +x /demo/bin/hc /demo/bin/herdr-app

# Repo: ein kleiner Ausschnitt aus einem Kassenzettel-Dienst.
cat >"$REPO/README.md" <<'EOF'
# Kasse

Kassenzettel für den Hofladen: Beträge, Rabatte und Export.
EOF
cat >"$REPO/src/format.go" <<'EOF'
package kasse

import "fmt"

// Geld formatiert Cent als Euro-Text.
func Geld(cent int64) string {
	return fmt.Sprintf("%d,%02d €", cent/100, cent%100)
}
EOF
cat >"$REPO/src/format_test.go" <<'EOF'
package kasse

import "testing"

func TestGeld(t *testing.T) {
	if got := Geld(1234); got != "12,34 €" {
		t.Fatalf("Geld = %q", got)
	}
}
EOF
cat >"$REPO/src/rabatt.go" <<'EOF'
package kasse

// Rabatt zieht einen Prozentsatz vom Betrag ab.
func Rabatt(cent, prozent int64) int64 {
	return cent - cent*prozent/100
}
EOF
cat >"$REPO/.fabric/verify.sh" <<'EOF'
#!/bin/sh
set -eu
printf '%s\n' 'gofmt -l .'
sleep 0.2
printf '%s\n' 'go test ./...'
sleep 0.3
printf '%s\n' 'ok  kasse/src  0.41s'
EOF
chmod +x "$REPO/.fabric/verify.sh"
git -C "$REPO" init -q -b main
git -C "$REPO" config user.name "heddle demo"
git -C "$REPO" config user.email "demo@example.test"
git -C "$REPO" add -A
git -C "$REPO" commit -q -m "Kasse: Geldformat und Rabatt"

# Roster und Rollen. heddle migrate legt das Schema an; seed schreibt den
# leeren Roster, den die CLI voraussetzt.
"$HEDDLE" migrate >/dev/null
/demo/bin/seed -home "$HEDDLE_HOME" -roster /work/scripts/demo/roster.json
"$HEDDLE" blueprint add zap --role umsetzer --color c1 \
  --argv-json '["true"]' --prompt-text "Du setzt Tickets im Repo kasse um." \
  --from mensch >/dev/null
"$HEDDLE" blueprint add ada --role pruefer --color c2 \
  --argv-json '["true"]' --prompt-text "Du prüfst Tickets im Repo kasse." \
  --from mensch >/dev/null
"$HEDDLE" team add kasse --repo "$REPO" \
  --members-json '[{"blueprint":"zap"},{"blueprint":"ada"}]' \
  --reviewer ada --orchestrator-argv-json '["true"]' --from mensch >/dev/null

new_ticket() {
  "$HEDDLE" new "$1" --repo "$REPO" --no-wake
}

# T-1: wartet auf die Umsetzung.
new_ticket "Kassenzettel als PDF ausgeben" >/dev/null
"$HEDDLE" assign T-1 zap --from mensch >/dev/null
"$HEDDLE" status T-1 todo --from mensch >/dev/null
"$HEDDLE" comment T-1 --from mensch "Bitte A5, eine Quittung pro Seite." >/dev/null
"$HEDDLE" comment T-1 --from zap "Layout steht; die Schriftauswahl fehlt noch." >/dev/null

# T-2: in Arbeit, mit einer offenen Frage an den Menschen.
new_ticket "Summen bei Mengenrabatt falsch runden" >/dev/null
"$HEDDLE" assign T-2 zap --from mensch >/dev/null
"$HEDDLE" status T-2 doing --from mensch >/dev/null
"$HEDDLE" comment T-2 --from zap \
  "@mensch Soll der Rabatt vor oder nach der Steuer greifen?" >/dev/null

# T-3: der Prüffall mit Branch, Diff, Checks und Urteil.
new_ticket "Beträge mit Tausenderpunkt anzeigen" >/dev/null
"$HEDDLE" assign T-3 zap --from mensch >/dev/null
cat >/demo/seed/t3.md <<'EOF'
## Auftrag

Große Beträge lesbar machen: 1234567 Cent sollen als 12.345,67 € erscheinen.

## Abnahmekriterien

- [ ] Tausenderpunkt ab 1.000 €
- [ ] Tests decken 0, 999 und 1.000 € ab
- [ ] Negative Beträge behalten das Minus
EOF
"$HEDDLE" edit T-3 --body-file /demo/seed/t3.md --from mensch >/dev/null
"$HEDDLE" status T-3 todo --from mensch >/dev/null
"$HEDDLE" dispatch T-3 --from mensch >/dev/null

WORKTREE=$("$HEDDLE" show T-3 | sed -n 's/^Worktree: //p')
if [ -z "$WORKTREE" ] || [ ! -d "$WORKTREE" ]; then
  echo "seed: Worktree für T-3 fehlt" >&2
  exit 1
fi
cat >"$WORKTREE/src/format.go" <<'EOF'
package kasse

import (
	"fmt"
	"strconv"
	"strings"
)

// Geld formatiert Cent als Euro-Text mit Tausenderpunkt.
func Geld(cent int64) string {
	whole, rest := cent/100, cent%100
	sign := ""
	if whole < 0 {
		sign, whole = "-", -whole
	}
	text := strconv.FormatInt(whole, 10)
	var groups []string
	for len(text) > 3 {
		groups = append([]string{text[len(text)-3:]}, groups...)
		text = text[:len(text)-3]
	}
	groups = append([]string{text}, groups...)
	return fmt.Sprintf("%s%s,%02d €", sign, strings.Join(groups, "."), rest)
}
EOF
cat >"$WORKTREE/src/format_test.go" <<'EOF'
package kasse

import "testing"

func TestGeld(t *testing.T) {
	for _, fall := range []struct {
		cent int64
		want string
	}{
		{0, "0,00 €"},
		{99900, "999,00 €"},
		{100000, "1.000,00 €"},
		{1234567, "12.345,67 €"},
		{-1234567, "-12.345,67 €"},
	} {
		if got := Geld(fall.cent); got != fall.want {
			t.Fatalf("Geld(%d) = %q, will %q", fall.cent, got, fall.want)
		}
	}
}
EOF
cat >"$WORKTREE/NOTIZ.md" <<'EOF'
# Notizen

- Tausenderpunkt über `strconv` und Gruppierung in Dreierblöcken.
- Negative Beträge bekommen das Minus vor der Gruppierung.
EOF
GIT_AUTHOR_NAME=zap GIT_AUTHOR_EMAIL=zap@example.test \
GIT_COMMITTER_NAME=zap GIT_COMMITTER_EMAIL=zap@example.test \
  git -C "$WORKTREE" add -A
GIT_AUTHOR_NAME=zap GIT_AUTHOR_EMAIL=zap@example.test \
GIT_COMMITTER_NAME=zap GIT_COMMITTER_EMAIL=zap@example.test \
  git -C "$WORKTREE" commit -q -m "Geld mit Tausenderpunkt formatieren"
"$HEDDLE" comment T-3 --from zap \
  "Tausenderpunkt und negative Beträge sind drin. @ada bitte gegenlesen." >/dev/null
# Der erste Prüflauf in einer frischen Ablage kann einmal am Aufräumen eines
# scheinbar verwaisten Laufs scheitern; ein zweiter Lauf ist sauber.
verify_t3() {
  local attempt
  for attempt in 1 2 3; do
    if "$HEDDLE" verify T-3 --from ada >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.3
  done
  return 1
}
verify_t3
"$HEDDLE" verdict T-3 pass "Formatierung und Tests nachvollzogen." --from ada >/dev/null
"$HEDDLE" handover T-3 \
  "Tausenderpunkt ist drin, fünf Testfälle decken die Grenzen." --from zap >/dev/null

# T-4: Arbeit liegt schon auf main, wird mit dem Commit geschlossen.
new_ticket "Steuer-Aufschlüsselung im Export" >/dev/null
"$HEDDLE" assign T-4 ada --from mensch >/dev/null
"$HEDDLE" close T-4 --commit "$(git -C "$REPO" rev-parse main)" \
  --note "Steuer steht im Export bereits." --from mensch >/dev/null

# T-5: verworfen.
new_ticket "Alte CSV-Spalten umbenennen" >/dev/null
"$HEDDLE" drop T-5 "CSV-Export wird nicht mehr gebraucht; XLSX löst ihn ab." \
  --from mensch >/dev/null

# T-6: Entwurf, als Unter-Ticket der PDF-Arbeit.
"$HEDDLE" new "Rabattstaffel im Kassenzettel konfigurierbar machen" \
  --parent T-1 --no-wake >/dev/null

"$HEDDLE" index >/dev/null
echo "seed: T-1..T-6 angelegt, T-3 in review"
