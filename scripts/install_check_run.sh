#!/usr/bin/env bash
# Runs the install check of a release pack in one clean image.
#
#   install_check_run.sh PACK_DIR IMAGE OUT_DIR [NEXT_PACK_DIR]
#
# PACK_DIR holds the codeye-*.tar.gz, IMAGE is a distribution image without
# PostgreSQL, OUT_DIR receives the recorded files that install_check.py verify
# reads. NEXT_PACK_DIR holds a second pack (another version of the same tree):
# the installed service is then upgraded to it with its codeye upgrade. The
# container has no network and no published port and is removed afterwards;
# an unprivileged user created with useradd runs install_check_inner.sh.
set -euo pipefail

pack=$(cd "${1:?pack dir}" && pwd)
image=${2:?image}
out=${3:?out dir}
next=${4:-}
engine=${CONTAINER_ENGINE:-docker}
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

rm -rf "$out"; mkdir -p "$out"; out=$(cd "$out" && pwd); chmod 0777 "$out"
mounts=(-v "$pack:/in:ro" -v "$out:/out" -v "$here/install_check_inner.sh:/inner.sh:ro")
if [ -n "$next" ]; then
  next=$(cd "$next" && pwd)
  mounts+=(-v "$next:/in2:ro")
  : >"$out/upgrade_expected"
fi
"$engine" run --rm --network none \
  "${mounts[@]}" \
  "$image" bash -c '
    set -euo pipefail
    . /etc/os-release; echo "image: $PRETTY_NAME"
    useradd --create-home --shell /bin/bash tester
    runuser -u tester -- bash /inner.sh
  '
python3 -I "$here/install_check.py" verify "$out"
