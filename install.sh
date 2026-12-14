#!/bin/sh
# Installer für heddle unter macOS und Linux.
#
# Lädt das passende Release-Archiv von GitHub, prüft die SHA-256-Summe und
# legt die ausführbare Datei atomar nach ~/.local/bin/heddle. Danach richtet er
# – außer mit --no-watcher – den Wächter ein (macOS: launchd, Linux:
# systemd-Timer). Ein erneuter Lauf ist das Update; ein vorhandenes
# heddle-tui im selben Ordner wird dabei mitaktualisiert.
#
#   sh install.sh [--version vX.Y.Z] [--dir DIR] [--from-dir DIR]
#                 [--no-watcher] [--with-tui | --no-tui] [--uninstall] [-h]
set -eu

repo=thilob97/heddle
releases=https://github.com/$repo/releases
version=""
dir="$HOME/.local/bin"
from_dir=""
watcher=1
uninstall=0
# tui: auto = vorhandenes heddle-tui mitaktualisieren, 1 = immer, 0 = nie.
tui=auto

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
  --with-tui        heddle-tui mitinstallieren (sonst nur mitaktualisieren,
                    wenn es schon im Zielordner liegt)
  --no-tui          heddle-tui nicht anfassen
  --uninstall       Wächter entfernen und ~/.local/bin/heddle löschen;
                    die Daten bleiben erhalten
  -h, --help        Diese Hilfe

Beispiele:
  sh install.sh --version v0.4.0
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

latest_tag() {
	url=$(curl -fsSL -o /dev/null -w '%{url_effective}' \
		"$releases/latest") || return 1
	case $url in
	*/releases/tag/*) printf '%s\n' "${url##*/}" ;;
	*) return 1 ;;
	esac
}

while [ $# -gt 0 ]; do
	case $1 in
	--version)
		[ $# -ge 2 ] || fail "--version erwartet einen Tag wie v0.4.0"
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
	--with-tui)
		tui=1
		shift
		;;
	--no-tui)
		tui=0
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

if [ -z "$version" ]; then
	if [ -n "$from_dir" ]; then
		set -- "$from_dir"/heddle_*_"${os}_${arch}".tar.gz
		[ -f "$1" ] || fail "kein Archiv für $os/$arch in $from_dir"
		[ $# -eq 1 ] || fail "mehrere Archive in $from_dir; bitte --version angeben"
		asset=${1##*/}
		version=$(printf '%s\n' "$asset" |
			sed -e 's/^heddle_//' -e "s/_${os}_${arch}\\.tar\\.gz\$//")
		[ -n "$version" ] || fail "Version ließ sich nicht aus $asset lesen"
	else
		version=$(latest_tag) ||
			fail "neuestes Release ließ sich nicht ermitteln"
		[ -n "$version" ] || fail "neuestes Release ließ sich nicht ermitteln"
	fi
fi

case $version in
"" | */* | .*)
	fail "--version erwartet einen Tag wie v0.4.0"
	;;
esac

asset=heddle_${version}_${os}_${arch}.tar.gz
download=$tmp/download
mkdir "$download"

if [ -n "$from_dir" ]; then
	[ -f "$from_dir/$asset" ] || fail "Archiv fehlt: $from_dir/$asset"
	[ -f "$from_dir/checksums.txt" ] || fail "Prüfsummen fehlen: $from_dir/checksums.txt"
	cp "$from_dir/$asset" "$from_dir/checksums.txt" "$download/"
else
	curl -fsSL --retry 3 -o "$download/$asset" \
		"$releases/download/$version/$asset" ||
		fail "Archiv $asset ließ sich nicht laden (Release $version?)"
	curl -fsSL --retry 3 -o "$download/checksums.txt" \
		"$releases/download/$version/checksums.txt" ||
		fail "checksums.txt ließ sich nicht laden (Release $version?)"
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

# heddle-tui hat einen eigenen Installer; ein Update von heddle zieht ein
# vorhandenes heddle-tui im selben Ordner mit, damit Kern und Oberfläche
# zusammenpassen. Offline (--from-dir) bleibt heddle-tui unberührt.
if [ "$tui" = 0 ]; then
	:
elif [ -n "$from_dir" ]; then
	if [ "$tui" = 1 ]; then
		warn "--with-tui braucht Netzwerk; offline später: $target tui --install"
	fi
elif [ "$tui" = 1 ] || [ -x "$dir/heddle-tui" ]; then
	note ""
	if ! curl -fsSL https://raw.githubusercontent.com/thilob97/heddle-tui/main/install.sh |
		sh -s -- --dir "$dir"; then
		warn "heddle-tui ließ sich nicht aktualisieren; später: $target tui --install"
	fi
fi
