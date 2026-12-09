#!/usr/bin/env bash
# Proves a built PostgreSQL bundle on a clean distribution image.
#
#   postgres_bundle_prove.sh ARCHIVE.tar.gz IMAGE [--engine docker|podman]
#
# Starts IMAGE with no network, creates an unprivileged user with useradd, and
# as that user unpacks ARCHIVE, creates a cluster with initdb (scram-sha-256,
# C locale, UTF8), runs it on a unix socket only, and runs pg_isready, psql,
# pg_dump -Fc and pg_restore -l. It also checks that no PostgreSQL program is
# on PATH beforehand, that the unpacked directory still works after being moved,
# and that every shared library resolves. IMAGE should be a distribution that
# has none of PostgreSQL installed (the pinned ubi8 and ubuntu images).
set -euo pipefail

archive=${1:?archive}
image=${2:?image}
engine=${CONTAINER_ENGINE:-docker}
[ "${3:-}" = "--engine" ] && engine=${4:?engine}
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
archive=$(cd "$(dirname "$archive")" && pwd)/$(basename "$archive")

"$engine" run --rm --network none \
  -v "$archive:/in/bundle.tar.gz:ro" \
  -v "$here/postgres_bundle_prove_inner.sh:/prove_inner.sh:ro" \
  "$image" bash -c '
    set -euo pipefail
    . /etc/os-release; echo "image: $PRETTY_NAME, glibc $(ldd --version | head -1)"
    useradd --create-home --shell /bin/bash tester
    runuser -u tester -- bash /prove_inner.sh
  '
