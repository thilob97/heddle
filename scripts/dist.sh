#!/bin/sh
# Baut die Release-Artefakte nach dist/: darwin und linux (je amd64/arm64) als
# heddle_<tag>_<os>_<arch>.tar.gz (nur die Datei heddle im Archivwurzel-
# verzeichnis), windows (amd64/arm64) als heddle_<tag>_windows_<arch>.zip
# (heddle.exe und heddlew.exe im Archivwurzelverzeichnis), dazu für Linux
# amd64/arm64 je ein deb und rpm als heddle_<tag-ohne-v>_<arch>.deb|.rpm sowie
# checksums.txt im Format von sha256sum über alle Artefakte.
#
# Die Zips sind reproduzierbar: feste mtime aus git, feste Reihenfolge und
# `zip -X` ohne zusätzliche Attribute.
#
# `zip` muss vorhanden sein (nur für die Windows-Archive).
#
# Die Pakete beschreibt packaging/nfpm.yaml; nfpm (goreleaser/nfpm) wird
# gepinnt aus dem Modul-Cache gebaut. NFPM=<pfad> nutzt ein vorhandenes
# Binärprogramm, etwa für einen Lauf ohne Netz.
#
# Verlangt einen exakt getaggten und sauberen Stand. FORCE=1 lockert beides;
# DIST_VERSION=<tag> setzt die Version ausdrücklich (nur mit FORCE=1).
set -eu
LC_ALL=C
export LC_ALL

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
cd "$root"

force=${FORCE:-0}
pkg=github.com/thilob97/heddle/internal/cli
targets="darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64"

if [ -n "${DIST_VERSION:-}" ]; then
	if [ "$force" != "1" ]; then
		echo "make dist: DIST_VERSION setzt die Version nur mit FORCE=1." >&2
		exit 1
	fi
	version=$DIST_VERSION
else
	version=$(git describe --tags --exact-match 2>/dev/null || true)
	if [ -z "$version" ]; then
		if [ "$force" != "1" ]; then
			echo "make dist: kein exakt getaggter Stand (git describe --tags --exact-match)." >&2
			echo "make dist: FORCE=1 baut trotzdem, dann aus git describe --tags --always." >&2
			exit 1
		fi
		version=$(git describe --tags --always --dirty 2>/dev/null || echo unbekannt)
	fi
fi

case $version in
*/* | .* | "") echo "make dist: unbrauchbare Version: $version" >&2; exit 1 ;;
esac

if [ "$force" != "1" ] && [ -n "$(git status --porcelain 2>/dev/null || true)" ]; then
	echo "make dist: Arbeitsbaum ist nicht sauber; committe den Stand oder nutze FORCE=1." >&2
	exit 1
fi

date=$(git log -1 --format=%cs 2>/dev/null || echo unbekannt)
commit=$(git rev-parse --short HEAD 2>/dev/null || echo ohne-Git)
epoch=$(git log -1 --format=%ct 2>/dev/null || echo 0)
stamp=$(TZ=UTC git log -1 --format=%cd --date=format-local:%Y%m%d%H%M.%S 2>/dev/null || echo 197001010000.00)

ldflags="-X $pkg.buildVersion=$version -X $pkg.buildDate=$date -X $pkg.buildCommit=$commit"

# Paketversion ohne führendes `v`; `-` wird zu `~`, damit Vorabversionen in
# deb und rpm vor der Freigabe sortieren.
pkgver=${version#v}
pkgversion=$(printf '%s' "$pkgver" | tr '-' '~')
nfpm=${NFPM:-}
nfpm_version=v2.46.0

if ! command -v zip >/dev/null 2>&1; then
	echo "make dist: zip wird für die Windows-Archive benötigt." >&2
	exit 1
fi

rm -rf dist
mkdir -p dist

pkgstage=$(mktemp -d "${TMPDIR:-/tmp}/heddle-pkg.XXXXXX")
trap 'rm -rf "$pkgstage"' EXIT HUP INT TERM

for target in $targets; do
	os=${target%/*}
	arch=${target#*/}
	stage=$(mktemp -d "${TMPDIR:-/tmp}/heddle-dist.XXXXXX")

	if [ "$os" = windows ]; then
		asset=heddle_${version}_windows_${arch}.zip
		# heddlew.exe startet den Wächter ohne Konsolenfenster; die
		# Aufgabenplanung ruft es statt heddle.exe auf.
		CGO_ENABLED=0 GOOS=$os GOARCH=$arch \
			go build -trimpath -buildvcs=false -ldflags "$ldflags" \
			-o "$stage/heddle.exe" ./cmd/heddle
		CGO_ENABLED=0 GOOS=$os GOARCH=$arch \
			go build -trimpath -buildvcs=false -ldflags "$ldflags -H=windowsgui" \
			-o "$stage/heddlew.exe" ./cmd/heddlew
		touch -t "$stamp" "$stage/heddle.exe" "$stage/heddlew.exe"
		# Feste Reihenfolge, keine Zusatzfelder (Zeitstempel, Rechte).
		(cd "$stage" && zip -X -9 -q "$root/dist/$asset" heddle.exe heddlew.exe)
		rm -rf "$stage"
		echo "dist/$asset"
		continue
	fi

	asset=heddle_${version}_${os}_${arch}.tar.gz
	binary=$stage/heddle

	CGO_ENABLED=0 GOOS=$os GOARCH=$arch \
		go build -trimpath -buildvcs=false -ldflags "$ldflags" -o "$binary" ./cmd/heddle
	chmod 0755 "$binary"
	# Feste mtime: GNU tar bekommt sie zusätzlich über --mtime.
	touch -t "$stamp" "$binary"

	if tar --version 2>/dev/null | grep -q 'GNU tar'; then
		tar --format=ustar --sort=name --mtime="@$epoch" \
			--owner=0 --group=0 --numeric-owner \
			-cf "$stage/archive.tar" -C "$stage" heddle
	else
		# bsdtar (macOS): feste Rechte/Zeit aus der Datei, keine AppleDouble-
		# Dateien und keine pax-Header mit Umgebungsdaten.
		COPYFILE_DISABLE=1 tar --format=ustar --uid 0 --gid 0 \
			-cf "$stage/archive.tar" -C "$stage" heddle
	fi
	# gzip -n lässt Zeitstempel und Dateinamen aus dem gzip-Header weg.
	gzip -n -c "$stage/archive.tar" >"dist/$asset"
	if [ "$os" = linux ]; then
		mkdir -p "$pkgstage/$arch"
		cp "$binary" "$pkgstage/$arch/heddle"
	fi
	rm -rf "$stage"
	echo "dist/$asset"
done

if [ -z "$nfpm" ]; then
	GOBIN=$pkgstage go install "github.com/goreleaser/nfpm/v2/cmd/nfpm@$nfpm_version"
	nfpm=$pkgstage/nfpm
else
	# nfpm läuft im Arbeitsverzeichnis der Pakete; ein relativer Pfad bräche.
	nfpm=$(CDPATH='' cd -- "$(dirname -- "$nfpm")" && pwd)/$(basename -- "$nfpm")
fi

for arch in amd64 arm64; do
	work=$pkgstage/$arch
	cp packaging/nfpm.yaml packaging/postinstall.sh "$work/"
	for packager in deb rpm; do
		asset=heddle_${pkgver}_${arch}.${packager}
		# nfpm löst `contents`/`scripts` relativ zum Arbeitsverzeichnis auf.
		(
			cd "$work"
			NFPM_ARCH=$arch NFPM_VERSION=$pkgversion SOURCE_DATE_EPOCH=$epoch \
				"$nfpm" package --config nfpm.yaml --packager "$packager" \
				--target "$root/dist/$asset"
		)
		echo "dist/$asset"
	done
done

(
	cd dist
	for asset in heddle_*.tar.gz heddle_*.deb heddle_*.rpm heddle_*.zip; do
		[ -f "$asset" ] || continue
		if command -v sha256sum >/dev/null 2>&1; then
			sha256sum "$asset"
		else
			shasum -a 256 "$asset"
		fi
	done >checksums.txt
)
echo "dist/checksums.txt"
