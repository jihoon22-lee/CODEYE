#!/bin/bash
# Runs as an unprivileged user inside a clean distribution image with no
# network (started by .github/workflows/install.yml). Unpacks the release
# pack, starts CODEYE twice and records what happened in /out for
# `install_check.py verify` to judge. It decides nothing itself.
set -u

out=/out
archive=$(ls /in/codeye-*.tar.gz)
work=$(mktemp -d)
export HOME=$work/home
mkdir -p "$HOME"

: >"$out/path_programs.txt"
for p in initdb pg_ctl postgres pg_dump pg_restore psql; do
  if command -v "$p" >/dev/null 2>&1; then echo "$p" >>"$out/path_programs.txt"; fi
done

tar xzf "$archive" -C "$work"
cd "$work"/codeye-* || exit 1
sha256sum -c SHA256SUMS >"$out/sums.txt" 2>&1
echo $? >"$out/sums.code"

data_marker() { find "$HOME" -path '*postgres/data/PG_VERSION' -exec stat -c '%n %i %Y' {} + 2>/dev/null | sort; }

step() { # name command...
  local name=$1; shift
  "$@" >"$out/$name.out" 2>"$out/$name.err"
  echo $? >"$out/$name.code"
}

status() { # name: the JSON answer goes to NAME.json, which verify reads
  local name=$1
  ./codeye status --format json >"$out/$name.json" 2>"$out/$name.err"
  echo $? >"$out/$name.code"
}

step up1 ./codeye up --no-open --no-probe
status status1
data_marker >"$out/data1.txt"
step stop1 ./codeye stop
status status_stopped
step up2 ./codeye up --no-open --no-probe
status status2
data_marker >"$out/data2.txt"
step stop2 ./codeye stop
# A start that fails leaves its processes behind; do not leave them to the container.
./codeye stop >/dev/null 2>&1 || true
