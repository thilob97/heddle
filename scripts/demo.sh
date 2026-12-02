#!/usr/bin/env bash
# Baut heddle für Linux und rendert die Screenshots und Videos aus
# docs/tapes/ mit VHS im Container. Demo-Daten liegen in .demo/ (ignoriert).
#
#   ./scripts/demo.sh              alles neu aufnehmen
#   ./scripts/demo.sh screenshots  nur docs/screenshots/
#   ./scripts/demo.sh videos       nur docs/videos/
#   ./scripts/demo.sh seed         nur die Demo-Ablage anlegen
set -euo pipefail

ROOT=$(cd "$(dirname "$0")/.." && pwd)
DEMO="$ROOT/.demo"
IMAGE=${VHS_IMAGE:-heddle-vhs-demo:latest}
BASE_IMAGE=${VHS_BASE_IMAGE:-ghcr.io/charmbracelet/vhs:latest}
VOLUME=${HEDDLE_DEMO_VOLUME:-heddle-demo-data}

need() {
  command -v "$1" >/dev/null 2>&1 || { echo "demo: $1 fehlt im PATH" >&2; exit 1; }
}
need docker
need go

arch=$(docker info --format '{{.Architecture}}')
case "$arch" in
  x86_64 | amd64) goarch=amd64 ;;
  aarch64 | arm64) goarch=arm64 ;;
  *) echo "demo: unbekannte Docker-Architektur $arch" >&2; exit 1 ;;
esac

mkdir -p "$DEMO/bin" "$ROOT/docs/screenshots" "$ROOT/docs/videos"
# VHS selbst bringt kein git mit; das abgeleitete Image ergänzt es einmalig.
if ! docker image inspect "$IMAGE" >/dev/null 2>&1; then
  docker image inspect "$BASE_IMAGE" >/dev/null 2>&1 || docker pull "$BASE_IMAGE"
  echo "demo: baue $IMAGE (VHS + git)"
  docker build -t "$IMAGE" -f "$ROOT/scripts/demo/Dockerfile" "$ROOT/scripts/demo" >/dev/null
fi
# Die Ablage liegt in einem eigenen Volume, nicht im Bind-Mount: dort trägt
# das Dateisystem die flock-Sperren der Prüfläufe zuverlässig.
docker volume inspect "$VOLUME" >/dev/null 2>&1 || docker volume create "$VOLUME" >/dev/null
docker run --rm --user 0 -v "$VOLUME:/demo" --entrypoint sh "$IMAGE" \
  -c "chown $(id -u):$(id -g) /demo" >/dev/null

build() {
  echo "demo: baue heddle und seed für linux/$goarch"
  (cd "$ROOT" && GOOS=linux GOARCH="$goarch" CGO_ENABLED=0 \
    go build -trimpath -o "$DEMO/bin/heddle" ./cmd/heddle)
  (cd "$ROOT" && GOOS=linux GOARCH="$goarch" CGO_ENABLED=0 \
    go build -trimpath -o "$DEMO/bin/seed" ./scripts/demo/seed)
}

run_linux() {
  docker run --rm --user "$(id -u):$(id -g)" \
    -e HOME=/tmp/vhs-home -e XDG_CACHE_HOME=/tmp/vhs-cache \
    -v "$ROOT:/work" -v "$VOLUME:/demo" -v "$DEMO/bin:/demo/bin" -w /work \
    --entrypoint bash "$IMAGE" "$@"
}

seed() {
  echo "demo: lege Ablage an (/demo/home)"
  run_linux /work/scripts/demo/seed.sh >/dev/null
}

render() {
  local tape=$1
  echo "demo: nehme $(basename "$tape") auf"
  docker run --rm --user "$(id -u):$(id -g)" \
    -e HOME=/tmp/vhs-home -e XDG_CACHE_HOME=/tmp/vhs-cache \
    -v "$ROOT:/work" -v "$VOLUME:/demo" -v "$DEMO/bin:/demo/bin" -w /work \
    "$IMAGE" "/work/docs/tapes/$(basename "$tape")" >/dev/null
}

check_size() {
  local file=$1 limit=$2
  [ -f "$file" ] || { echo "demo: $file fehlt" >&2; exit 1; }
  local bytes
  bytes=$(wc -c <"$file" | tr -d ' ')
  if [ "$bytes" -gt "$limit" ]; then
    echo "demo: $file ist $bytes Bytes, Grenze $limit" >&2
    exit 1
  fi
  printf '  %-42s %7s\n' "${file#"$ROOT/"}" "$(du -h "$file" | cut -f1)"
}

screenshots() {
  seed
  render tui.tape
  render tui-narrow.tape
  render screenshots.tape
}

videos() {
  local tape
  for tape in tui-tour.tape new-ticket.tape comment.tape review.tape; do
    seed
    render "$tape"
  done
}

case "${1:-all}" in
  seed)
    build
    seed
    exit 0
    ;;
  screenshots)
    build
    screenshots
    ;;
  videos)
    build
    videos
    ;;
  all)
    build
    screenshots
    videos
    ;;
  *)
    echo "Aufruf: $0 [all|screenshots|videos|seed]" >&2
    exit 2
    ;;
esac

echo "demo: Grenzen prüfen"
shopt -s nullglob
for shot in "$ROOT"/docs/screenshots/*.png; do
  check_size "$shot" $((4 * 1024 * 1024))
done
for gif in "$ROOT"/docs/videos/*.gif; do
  case "$gif" in *_screens.gif) continue ;; esac
  check_size "$gif" $((3 * 1024 * 1024))
done
for mp4 in "$ROOT"/docs/videos/*.mp4; do
  check_size "$mp4" $((8 * 1024 * 1024))
done
