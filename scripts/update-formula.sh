#!/bin/sh
# Schreibt die Homebrew-Formel aus packaging/homebrew/heddle.rb.in und den
# SHA-256-Summen eines Releases. Läuft lokal gegen ein gebautes dist/ und im
# Release-Workflow, nachdem die Prüfsummen am Release hängen.
#
#   scripts/update-formula.sh --version v0.3.0 --checksums dist/checksums.txt \
#       --formula ~/Developer/homebrew-heddle/Formula/heddle.rb
#
# Die Version kommt als Tag (vX.Y.Z); in der Formel steht sie ohne `v`, die
# URLs tragen den Tag. Fehlt ein Artefakt in den Prüfsummen, bricht das
# Skript ab, ohne die Formel anzufassen.
set -eu
LC_ALL=C
export LC_ALL

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
template=$root/packaging/homebrew/heddle.rb.in

usage() {
	cat <<'EOF'
Schreibt Formula/heddle.rb im Homebrew-Tap.

Aufruf:
  scripts/update-formula.sh --version TAG --checksums DATEI --formula DATEI
                            [--template DATEI]

  --version TAG     Release-Tag wie v0.3.0
  --checksums DATEI checksums.txt des Releases (oder aus dist/)
  --formula DATEI   Zielformel, z. B. <tap>/Formula/heddle.rb
  --template DATEI  Vorlage (Standard: packaging/homebrew/heddle.rb.in)
EOF
}

die() {
	printf 'update-formula: %s\n' "$*" >&2
	exit 1
}

version=""
checksums=""
formula=""
while [ $# -gt 0 ]; do
	case $1 in
	--version)
		[ $# -ge 2 ] || die "--version erwartet einen Tag wie v0.3.0"
		version=$2
		shift 2
		;;
	--version=*)
		version=${1#*=}
		shift
		;;
	--checksums)
		[ $# -ge 2 ] || die "--checksums erwartet eine Datei"
		checksums=$2
		shift 2
		;;
	--checksums=*)
		checksums=${1#*=}
		shift
		;;
	--formula)
		[ $# -ge 2 ] || die "--formula erwartet eine Datei"
		formula=$2
		shift 2
		;;
	--formula=*)
		formula=${1#*=}
		shift
		;;
	--template)
		[ $# -ge 2 ] || die "--template erwartet eine Datei"
		template=$2
		shift 2
		;;
	--template=*)
		template=${1#*=}
		shift
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		die "unbekannte Option: $1 (siehe --help)"
		;;
	esac
done

case $version in
v[0-9]*) ;;
*) die "--version erwartet einen Tag wie v0.3.0, nicht »$version«" ;;
esac
plain=${version#v}
[ -f "$checksums" ] || die "Prüfsummen fehlen: $checksums"
[ -f "$template" ] || die "Vorlage fehlt: $template"
[ -n "$formula" ] || die "--formula fehlt (Zielformel im Tap)"

# summe NAME: die SHA-256-Summe eines Artefakts aus checksums.txt.
summe() {
	name=$1
	if ! sum=$(awk -v want="$name" '
		$2 == want { print $1; found = 1 }
		END { exit(found ? 0 : 1) }
	' "$checksums"); then
		die "checksums.txt enthält $name nicht"
	fi
	case $sum in
	*[!0-9a-f]* | "") die "unbrauchbare Summe für $name: $sum" ;;
	esac
	[ ${#sum} -eq 64 ] || die "Summe für $name ist nicht 64 Zeichen: $sum"
	printf '%s' "$sum"
}

darwin_amd64=$(summe "heddle_${version}_darwin_amd64.tar.gz")
darwin_arm64=$(summe "heddle_${version}_darwin_arm64.tar.gz")
linux_amd64=$(summe "heddle_${version}_linux_amd64.tar.gz")
linux_arm64=$(summe "heddle_${version}_linux_arm64.tar.gz")

mkdir -p "$(dirname -- "$formula")"
tmp=$(mktemp "${formula}.XXXXXX")
trap 'rm -f "$tmp"' EXIT HUP INT TERM
sed \
	-e "s|@@TAG@@|$version|g" \
	-e "s|@@VERSION@@|$plain|g" \
	-e "s|@@SHA256_DARWIN_AMD64@@|$darwin_amd64|g" \
	-e "s|@@SHA256_DARWIN_ARM64@@|$darwin_arm64|g" \
	-e "s|@@SHA256_LINUX_AMD64@@|$linux_amd64|g" \
	-e "s|@@SHA256_LINUX_ARM64@@|$linux_arm64|g" \
	"$template" >"$tmp"
if grep -q '@@' "$tmp"; then
	die "Vorlage enthält unbesetzte Platzhalter: $(grep -o '@@[A-Z0-9_]*@@' "$tmp" | sort -u | tr '\n' ' ')"
fi
mv -f "$tmp" "$formula"
trap - EXIT HUP INT TERM
printf 'Formel geschrieben: %s (%s)\n' "$formula" "$version"
