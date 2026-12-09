#!/bin/bash
# Runs as an unprivileged user inside the clean image (see postgres_bundle_prove.sh).
set -euo pipefail

for p in initdb pg_ctl postgres pg_dump pg_restore pg_isready psql; do
  if command -v "$p" >/dev/null 2>&1; then echo "$p is already on PATH: not a clean image" >&2; exit 1; fi
done

work=$(mktemp -d)
trap 'if [ -f "$work/data/postmaster.pid" ]; then "$work/pg/bin/pg_ctl" -D "$work/data" -m immediate stop >/dev/null 2>&1 || true; fi; rm -rf "$work"' EXIT
mkdir "$work/unpack"
tar xzf /in/bundle.tar.gz -C "$work/unpack"
mv "$work/unpack/postgres" "$work/pg"
pg=$work/pg
echo "== version"; "$pg/bin/postgres" --version

echo "== shared libraries"
for f in "$pg"/bin/* "$pg"/lib/libpq.so.5; do
  if ldd "$f" | grep -q 'not found'; then echo "unresolved libraries for $f:" >&2; ldd "$f" >&2; exit 1; fi
done
ldd "$pg/bin/postgres"

echo "== initdb"
pwfile=$work/pw; printf 'bundle-proof\n' >"$pwfile"
"$pg/bin/initdb" -D "$work/data" --locale=C -E UTF8 --auth=scram-sha-256 --pwfile="$pwfile" >"$work/initdb.log" 2>&1 || { cat "$work/initdb.log" >&2; exit 1; }
sock=$work/sock; mkdir "$sock"
echo "== start (unix socket only)"
"$pg/bin/pg_ctl" -D "$work/data" -l "$work/server.log" -w -t 60 \
  -o "-c listen_addresses='' -c unix_socket_directories=$sock -c port=5432" start >/dev/null || { cat "$work/server.log" >&2; exit 1; }
export PGPASSWORD=bundle-proof PGHOST=$sock PGUSER=tester
"$pg/bin/pg_isready" -h "$sock"
"$pg/bin/psql" -X -A -t -d postgres -c 'select version()'
"$pg/bin/psql" -X -A -t -d postgres -c "select pg_encoding_to_char(encoding), datcollate from pg_database where datname = 'postgres'"
"$pg/bin/psql" -X -d postgres -c 'create table t(a int primary key, b text); insert into t select g, md5(g::text) from generate_series(1,1000) g'
echo "== pg_dump / pg_restore"
"$pg/bin/pg_dump" -Fc -d postgres -f "$work/dump.custom"
n=$("$pg/bin/pg_restore" -l "$work/dump.custom" | grep -c ' TABLE DATA ')
[ "$n" -ge 1 ] || { echo "pg_restore -l lists no table data" >&2; exit 1; }
"$pg/bin/psql" -X -q -d postgres -c 'create database restored'
"$pg/bin/pg_restore" -d restored "$work/dump.custom"
test "$("$pg/bin/psql" -X -A -t -d restored -c 'select count(*) from t')" = 1000
echo "== stop"
"$pg/bin/pg_ctl" -D "$work/data" -m fast -w stop
echo "bundle proof passed"
