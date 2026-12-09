#!/usr/bin/env bash
# Builds the PostgreSQL programs that ship inside the CODEYE release pack.
#
#   postgres_bundle_build.sh [--out DIR] [--arch amd64|arm64] [--engine docker|podman]
#
# Reads the pinned source archives and the build image from
# scripts/postgres_bundle.json, downloads the archives (checked against the
# pinned SHA-256 before use), and runs scripts/postgres_bundle_inner.sh in the
# pinned container image, which is an old-glibc distribution so the result runs
# on glibc 2.28 and later. Writes codeye-postgres-<version>-linux-<arch>.tar.gz
# and its .sha256 to DIR (default: ./postgres-bundle-out).
#
# The build container has network access for the distribution packages; the
# source archives are downloaded and verified on the host. Nothing is installed
# on the host.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
pin=$here/postgres_bundle.json
out=./postgres-bundle-out
arch=
engine=${CONTAINER_ENGINE:-docker}

while [ $# -gt 0 ]; do
  case "$1" in
    --out) out=$2; shift 2 ;;
    --arch) arch=$2; shift 2 ;;
    --engine) engine=$2; shift 2 ;;
    -h|--help) sed -n '2,16p' "${BASH_SOURCE[0]}"; exit 0 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

if [ -z "$arch" ]; then
  case "$(uname -m)" in
    x86_64) arch=amd64 ;;
    aarch64|arm64) arch=arm64 ;;
    *) echo "unsupported machine $(uname -m)" >&2; exit 2 ;;
  esac
fi
case "$arch" in amd64|arm64) ;; *) echo "unsupported arch $arch" >&2; exit 2 ;; esac

pinval() { python3 -I -c 'import json,sys; d=json.load(open(sys.argv[1])); 
for k in sys.argv[2].split("."): d=d[k]
print(d)' "$pin" "$1"; }

pg_version=$(pinval postgres.version)
pg_url=$(pinval postgres.url);   pg_sha=$(pinval postgres.sha256)
zl_version=$(pinval zlib.version)
zl_url=$(pinval zlib.url);       zl_sha=$(pinval zlib.sha256)
image=$(pinval build_image)
floor=$(pinval glibc_floor)
mtime=$(pinval archive_mtime)

mkdir -p "$out"
out=$(cd "$out" && pwd)
cache=$out/.sources
mkdir -p "$cache" "$out/logs"

fetch() { # url sha256 file
  local url=$1 sha=$2 file=$cache/$3
  if [ -f "$file" ] && echo "$sha  $file" | sha256sum -c --status -; then return 0; fi
  curl --fail --silent --show-error --location --retry 3 --output "$file.part" "$url"
  mv "$file.part" "$file"
  echo "$sha  $file" | sha256sum -c --status - || { echo "SHA-256 mismatch for $3 (pinned $sha)" >&2; rm -f "$file"; exit 1; }
}
pg_archive=postgresql-$pg_version.tar.bz2
zl_archive=zlib-$zl_version.tar.gz
fetch "$pg_url" "$pg_sha" "$pg_archive"
fetch "$zl_url" "$zl_sha" "$zl_archive"

# The source files the container may read: archives, notices and nothing else.
in=$out/.in
rm -rf "$in"; mkdir -p "$in"
cp "$cache/$pg_archive" "$cache/$zl_archive" "$in/"
cp -r "$here/postgres_bundle_notices" "$in/notices"
chmod -R a+rX "$in"

rm -f "$out/codeye-postgres-$pg_version-linux-$arch.tar.gz" "$out/codeye-postgres-$pg_version-linux-$arch.tar.gz.sha256"
"$engine" run --rm --platform "linux/$arch" \
  -v "$in:/in:ro" -v "$out:/out" -v "$here/postgres_bundle_inner.sh:/inner.sh:ro" \
  -e PG_VERSION="$pg_version" -e PG_ARCHIVE="$pg_archive" \
  -e ZLIB_VERSION="$zl_version" -e ZLIB_ARCHIVE="$zl_archive" \
  -e GLIBC_FLOOR="$floor" -e ARCHIVE_MTIME="$mtime" \
  -e BUILD_IMAGE="$image" -e ARCH="$arch" -e HOST_UID="$(id -u)" -e HOST_GID="$(id -g)" \
  "$image" bash /inner.sh

rm -rf "$in"
test -s "$out/codeye-postgres-$pg_version-linux-$arch.tar.gz"
echo "built $out/codeye-postgres-$pg_version-linux-$arch.tar.gz"
cat "$out/codeye-postgres-$pg_version-linux-$arch.tar.gz.sha256"
