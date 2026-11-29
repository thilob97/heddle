#!/bin/sh
# Installer für heddle unter macOS und Linux.
#
# Lädt das passende Release-Archiv, prüft die SHA-256-Summe und legt die
# ausführbare Datei atomar nach ~/.local/bin/heddle. Danach richtet er – außer
# mit --no-watcher – den Wächter ein (macOS: launchd, Linux: systemd-Timer).
# Ein erneuter Lauf ist das Update.
#
#   sh install.sh [--version vX.Y.Z] [--dir DIR] [--from-dir DIR]
#                 [--no-watcher] [--uninstall] [-h]
set -eu

repo=thilob97/heddle
api=https://api.github.com/repos/$repo
version=""
dir="$HOME/.local/bin"
from_dir=""
watcher=1
uninstall=0
token=${GITHUB_TOKEN:-${GH_TOKEN:-}}

usage() {
	cat <<'EOF'
Installiert heddle unter macOS und Linux.

Aufruf:
  sh install.sh [Optionen]

Optionen:
  --version vX.Y.Z  Release-Tag (Standard: neuestes Release)
  --dir DIR         Zielordner der Datei heddle (Standard: ~/.local/bin)
  --from-dir DIR    Offline installieren: Archiv und checksums.txt aus DIR
                    (z. B. dist/), ohne Netzwerk
  --no-watcher      Wächter nicht einrichten
  --uninstall       Wächter entfernen und ~/.local/bin/heddle löschen;
                    die Daten bleiben erhalten
  -h, --help        Diese Hilfe

Zugang zum privaten Repository: entweder `gh auth login` (bevorzugt) oder
GITHUB_TOKEN/GH_TOKEN mit Lesezugriff auf Releases.

Beispiele:
  sh install.sh --version v0.2.2
  sh install.sh --from-dir dist --no-watcher
  sh install.sh --uninstall
EOF
}

fail() {
	printf 'Fehler: %s\n' "$*" >&2
	exit 1
}

warn() {
	printf 'Hinweis: %s\n' "$*" >&2
}

note() {
	printf '%s\n' "$*"
}

json_asset_id() {
	printf '%s\n' "$1" | tr -d '\r\n' | tr '{' '\n' | awk -v want="$2" '
		{ line = $0; gsub(/[[:space:]]/, "", line) }
		index(line, "\"name\":\"" want "\"") {
			if (match(line, /"id":[0-9]+/)) {
				id = substr(line, RSTART, RLENGTH)
				gsub(/[^0-9]/, "", id)
				print id
				exit
			}
		}'
}

auth_help() {
	cat >&2 <<EOF
Fehler: Das Repository $repo ist privat; der Installer braucht Zugang zu den Releases.
  Mit GitHub CLI (empfohlen):
    gh auth login
  Oder mit einem Token mit Lesezugriff auf Releases:
    GITHUB_TOKEN=... sh install.sh --version vX.Y.Z
EOF
	exit 1
}

while [ $# -gt 0 ]; do
	case $1 in
	--version)
		[ $# -ge 2 ] || fail "--version erwartet einen Tag wie v0.2.2"
		version=$2
		shift 2
		;;
	--version=*)
		version=${1#*=}
		shift
		;;
	--dir)
		[ $# -ge 2 ] || fail "--dir erwartet einen Ordner"
		dir=$2
		shift 2
		;;
	--dir=*)
		dir=${1#*=}
		shift
		;;
	--from-dir)
		[ $# -ge 2 ] || fail "--from-dir erwartet einen Ordner"
		from_dir=$2
		shift 2
		;;
	--from-dir=*)
		from_dir=${1#*=}
		shift
		;;
	--no-watcher)
		watcher=0
		shift
		;;
	--uninstall)
		uninstall=1
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		fail "unbekannte Option: $1 (siehe --help)"
		;;
	esac
done

if [ "$dir" != "${dir#\~/}" ]; then
	dir=$HOME/${dir#\~/}
fi

if [ "$uninstall" = 1 ]; then
	target=$dir/heddle
	if [ -e "$target" ]; then
		"$target" tick --uninstall ||
			warn "Wächter konnte nicht entfernt werden; bitte »$target tick --uninstall« prüfen."
	else
		warn "$target existiert nicht; kein Wächter zu entfernen."
	fi
	rm -f "$target"
	note "heddle entfernt: $target"
	note "Daten bleiben erhalten unter ${HEDDLE_HOME:-$HOME/.local/share/heddle}."
	exit 0
fi

os=$(uname -s 2>/dev/null || true)
case $os in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) fail "nicht unterstütztes System: ${os:-unbekannt} (nur macOS und Linux)" ;;
esac

arch=$(uname -m 2>/dev/null || true)
case $arch in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) fail "nicht unterstützte Architektur: ${arch:-unbekannt} (nur amd64 und arm64)" ;;
esac

tmp=$(mktemp -d "${TMPDIR:-/tmp}/heddle-install.XXXXXX") ||
	fail "temporärer Ordner ließ sich nicht anlegen"
staged=""
cleanup() {
	rm -rf "$tmp"
	if [ -n "$staged" ]; then
		rm -f "$staged"
	fi
}
trap cleanup EXIT HUP INT TERM

gh_ready() {
	command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1
}

if [ -z "$version" ]; then
	if [ -n "$from_dir" ]; then
		set -- "$from_dir"/heddle_*_"${os}_${arch}".tar.gz
		[ -f "$1" ] || fail "kein Archiv für $os/$arch in $from_dir"
		[ $# -eq 1 ] || fail "mehrere Archive in $from_dir; bitte --version angeben"
		asset=${1##*/}
		version=$(printf '%s\n' "$asset" |
			sed -e 's/^heddle_//' -e "s/_${os}_${arch}\\.tar\\.gz\$//")
		[ -n "$version" ] || fail "Version ließ sich nicht aus $asset lesen"
	elif gh_ready; then
		version=$(gh release view --repo "$repo" --json tagName --jq .tagName) ||
			fail "neuestes Release ließ sich mit gh nicht ermitteln"
	elif [ -n "$token" ]; then
		json=$(curl -fsSL \
			-H "Accept: application/vnd.github+json" \
			-H "X-GitHub-Api-Version: 2022-11-28" \
			-H "Authorization: Bearer $token" \
			"$api/releases/latest") ||
			fail "neuestes Release ließ sich nicht abfragen"
		version=$(printf '%s\n' "$json" |
			sed -n 's/^[[:space:]]*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' |
			head -n 1)
		[ -n "$version" ] || fail "tag_name fehlte in der Release-Antwort"
	else
		auth_help
	fi
fi

case $version in
"" | */* | .*)
	fail "--version erwartet einen Tag wie v0.2.2"
	;;
esac

asset=heddle_${version}_${os}_${arch}.tar.gz
download=$tmp/download
mkdir "$download"

if [ -n "$from_dir" ]; then
	[ -f "$from_dir/$asset" ] || fail "Archiv fehlt: $from_dir/$asset"
	[ -f "$from_dir/checksums.txt" ] || fail "Prüfsummen fehlen: $from_dir/checksums.txt"
	cp "$from_dir/$asset" "$from_dir/checksums.txt" "$download/"
elif gh_ready; then
	gh release download "$version" --repo "$repo" \
		--pattern "$asset" --pattern checksums.txt --dir "$download" --clobber ||
		fail "Release $version ließ sich mit gh nicht laden"
else
	[ -n "$token" ] || auth_help
	json=$(curl -fsSL \
		-H "Accept: application/vnd.github+json" \
		-H "X-GitHub-Api-Version: 2022-11-28" \
		-H "Authorization: Bearer $token" \
		"$api/releases/tags/$version") ||
		fail "Release $version nicht gefunden (oder kein Zugriff)"
	asset_id=$(json_asset_id "$json" "$asset")
	sum_id=$(json_asset_id "$json" "checksums.txt")
	[ -n "$asset_id" ] || fail "Release $version enthält $asset nicht"
	[ -n "$sum_id" ] || fail "Release $version enthält checksums.txt nicht"
	curl -fsSL \
		-H "Authorization: Bearer $token" \
		-H "Accept: application/octet-stream" \
		-H "X-GitHub-Api-Version: 2022-11-28" \
		"$api/releases/assets/$asset_id" -o "$download/$asset" ||
		fail "Archiv $asset ließ sich nicht laden"
	curl -fsSL \
		-H "Authorization: Bearer $token" \
		-H "Accept: application/octet-stream" \
		-H "X-GitHub-Api-Version: 2022-11-28" \
		"$api/releases/assets/$sum_id" -o "$download/checksums.txt" ||
		fail "checksums.txt ließ sich nicht laden"
fi

expected=$(awk -v want="$asset" '$2 == want { print $1; exit }' "$download/checksums.txt")
[ -n "$expected" ] || fail "checksums.txt enthält keinen Eintrag für $asset"
if command -v sha256sum >/dev/null 2>&1; then
	actual=$(sha256sum "$download/$asset" | awk '{ print $1 }')
elif command -v shasum >/dev/null 2>&1; then
	actual=$(shasum -a 256 "$download/$asset" | awk '{ print $1 }')
else
	fail "sha256sum oder shasum wird zum Prüfen der Summe benötigt"
fi
[ "$actual" = "$expected" ] || fail "SHA-256 stimmt nicht: $asset"

extract=$tmp/extract
mkdir "$extract"
tar -xzf "$download/$asset" -C "$extract" ||
	fail "Archiv $asset ließ sich nicht entpacken"
names=$(tar -tzf "$download/$asset") || fail "Archiv $asset ließ sich nicht lesen"
only=1
for name in $names; do
	case $name in
	heddle | ./heddle) ;;
	*) only=0 ;;
	esac
done
[ "$only" = 1 ] || fail "Archiv $asset enthält mehr als die Datei heddle"
[ -f "$extract/heddle" ] || fail "Archiv $asset enthält keine reguläre Datei heddle"

if [ "$os" = darwin ] && command -v xattr >/dev/null 2>&1; then
	xattr -d com.apple.quarantine "$extract/heddle" 2>/dev/null || true
fi

mkdir -p "$dir" || fail "Zielordner ließ sich nicht anlegen: $dir"
dir=$(CDPATH='' cd -- "$dir" && pwd)
target=$dir/heddle
staged=$dir/.heddle.$$.tmp
cp "$extract/heddle" "$staged" || fail "heddle ließ sich nicht nach $dir kopieren"
chmod 0755 "$staged"
mv -f "$staged" "$target" || fail "heddle ließ sich nicht atomar nach $target verschieben"
staged=""

installed=$("$target" --version) || fail "$target --version schlug fehl"
note "Installiert: $target"
note "$installed"
case $installed in
*"$version"*) ;;
*) warn "Die gemeldete Version enthält nicht »$version«; bitte »$target --version« prüfen." ;;
esac

case ":$PATH:" in
*":$dir:"*) ;;
*)
	note ""
	note "Hinweis: $dir liegt nicht im PATH. Ergänze in ~/.zshrc bzw. ~/.bashrc:"
	note "  export PATH=\"$dir:\$PATH\""
	note "und öffne ein neues Terminal."
	;;
esac

if [ "$watcher" = 1 ]; then
	if ! "$target" tick --install; then
		warn "Wächter ließ sich nicht einrichten; später nachholen: $target tick --install"
	fi
else
	note "Wächter nicht eingerichtet (--no-watcher). Später: $target tick --install"
fi
