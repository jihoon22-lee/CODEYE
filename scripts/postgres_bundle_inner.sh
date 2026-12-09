#!/bin/bash
# Runs inside the pinned build container (started by postgres_bundle_build.sh).
# Builds the pinned PostgreSQL source with a minimal configuration and a
# statically linked zlib, trims the install to what CODEYE needs, and writes
# the deterministic archive and its checksum to /out.
#
# Inputs (read-only mount /in): the two source archives, notices/, and the
# environment PG_VERSION, PG_ARCHIVE, ZLIB_VERSION, ZLIB_ARCHIVE, GLIBC_FLOOR,
# ARCHIVE_MTIME, BUILD_IMAGE, ARCH. Output (mount /out): the archive.
set -euo pipefail

: "${PG_VERSION:?}" "${PG_ARCHIVE:?}" "${ZLIB_VERSION:?}" "${ZLIB_ARCHIVE:?}"
: "${GLIBC_FLOOR:?}" "${ARCHIVE_MTIME:?}" "${BUILD_IMAGE:?}" "${ARCH:?}"

work=/work
prefix=/opt/codeye-pg
zroot=$work/zlib-root
destdir=$work/destdir
mkdir -p "$work" "$destdir"
cd "$work"

# The compiler and tools come from the distribution repositories of the pinned
# image; the image digest pins the base, the package versions are recorded in
# BUNDLE.json. Development files of zlib are deliberately not installed so that
# "-lz" can only find the static library built below.
dnf -y --setopt=install_weak_deps=False install \
  gcc make bison flex bzip2 tar gzip findutils binutils diffutils perl-interpreter >/dev/null
if rpm -q zlib-devel >/dev/null 2>&1; then
  echo "zlib-devel is installed; the static link would be ambiguous" >&2
  exit 1
fi

tar xzf "/in/$ZLIB_ARCHIVE"
(
  cd "zlib-$ZLIB_VERSION"
  CFLAGS="-O2 -fPIC" ./configure --static --prefix="$zroot" >/dev/null
  make -j"$(nproc)" >/dev/null
  make install >/dev/null
)
test -f "$zroot/lib/libz.a"
for so in "$zroot"/lib/*.so*; do
  [ -e "$so" ] && { echo "zlib root holds a shared library" >&2; exit 1; }
done

tar xjf "/in/$PG_ARCHIVE"
cd "postgresql-$PG_VERSION"
# --disable-rpath drops the absolute install path from RUNPATH; the explicit
# $ORIGIN entry makes the programs find lib/ next to bin/ wherever the
# directory is unpacked. $$ is make's escape for a literal $, and the quotes
# keep the shell from expanding it in the link recipe.
./configure \
  --prefix="$prefix" \
  --disable-rpath \
  --without-icu --without-readline --without-openssl --with-zlib \
  --without-libxml --without-gssapi --without-ldap --without-pam \
  --without-systemd --without-selinux --without-zstd --without-lz4 \
  --disable-nls \
  CFLAGS="-O2" \
  CPPFLAGS="-I$zroot/include" \
  LDFLAGS="-L$zroot/lib -Wl,-rpath,'\$\$ORIGIN/../lib'" >"$work/configure.log"
make -j"$(nproc)" >"$work/make.log"
make install DESTDIR="$destdir" >"$work/install.log"

src=$destdir$prefix
out=$work/pkg/postgres
rm -rf "$work/pkg"
mkdir -p "$out/bin" "$out/lib" "$out/licenses"
for p in initdb pg_ctl postgres pg_dump pg_restore pg_isready psql; do
  install -m 0755 "$src/bin/$p" "$out/bin/$p"
done
cp -a "$src"/lib/libpq.so.5* "$out/lib/"
mkdir -p "$out/lib/postgresql"
cp -a "$src"/lib/postgresql/*.so "$out/lib/postgresql/"
cp -a "$src/share" "$out/share"
find "$out/share" -type d -name man -prune -exec rm -rf {} +
strip --strip-unneeded "$out"/bin/* "$out"/lib/libpq.so.5.* "$out"/lib/postgresql/*.so
find "$out" -type d -exec chmod 0755 {} +
find "$out/share" -type f -exec chmod 0644 {} +
find "$out/lib" -type f -exec chmod 0755 {} +

# Licences and notices of everything that is compiled in or shipped as data.
lic=$out/licenses
cp COPYRIGHT "$lic/PostgreSQL-COPYRIGHT.txt"
cp src/backend/regex/COPYRIGHT "$lic/regex-COPYRIGHT.txt"
cp /in/notices/snowball-BSD-3-Clause.txt "$lic/snowball-BSD-3-Clause.txt"
cp /in/notices/timezone-public-domain.txt "$lic/timezone-public-domain.txt"
sed -n '/^  Copyright (C) 1995/,/madler@alumni/p' "$work/zlib-$ZLIB_VERSION/zlib.h" |
  sed 's/^  //' >"$lic/zlib-license.txt"
grep -q 'Mark Adler' "$lic/zlib-license.txt"
# Files of the PostgreSQL tree that carry their own (BSD-style, Apache or
# Boost, public domain) notice are listed with the first comment block of
# each, grouped by identical text. Test, tool and Windows-only code is not
# part of what is built.
{
  echo "Notices of files in the PostgreSQL ${PG_VERSION} source tree that name a licence other than the PostgreSQL licence."
  echo "Each block is the leading comment of the listed files."
  echo
  grep -rlE "Redistribution and use|Apache License|Boost Software|Permission is hereby granted|public domain|Public Domain" \
      src/port src/common src/timezone src/backend src/bin/initdb src/bin/pg_ctl src/bin/pg_dump src/bin/psql src/interfaces/libpq src/include \
      --include='*.c' --include='*.h' 2>/dev/null |
    grep -vE '/(win32|test|tools)|_win32|jit/|llvm' | LC_ALL=C sort |
  while read -r f; do
    h=$(awk 'NR==1,/\*\//' "$f" | sha256sum | cut -c1-16)
    printf '%s %s\n' "$h" "$f"
  done | LC_ALL=C sort |
  awk '{ if ($1 != prev) { print "\n==== " $1; prev = $1 } print "  " $2 }'
} >"$lic/source-file-notices.txt"
# The text of each distinct block, appended once.
index=$lic/source-file-notices.txt
{
  cat "$index"
  echo
  echo "---- texts"
  grep -E '^==== ' "$index" | cut -d' ' -f2 | while read -r h; do
    f=$(awk -v h="$h" '$0 == "==== " h { getline; sub(/^  /, ""); print; exit }' "$index")
    echo
    echo "==== $h ($f)"
    awk 'NR==1,/\*\//' "$f"
  done
} >"$index.new"
mv "$index.new" "$index"

# ELF check: highest glibc symbol version each shipped file needs, and the
# runtime search path. The archive is not written when the floor is exceeded.
vmax() { objdump -T "$1" 2>/dev/null | grep -o 'GLIBC_[0-9][0-9.]*' | sed 's/GLIBC_//' | sort -V | tail -1; }
floor_ok=1
elf_report=""
while IFS= read -r f; do
  head -c4 "$f" | grep -q 'ELF' || continue
  rel=${f#"$out"/}
  v=$(vmax "$f"); v=${v:-none}
  rp=$(readelf -d "$f" | sed -n 's/.*\(RUNPATH\|RPATH\).*\[\(.*\)\]/\2/p')
  elf_report+="${rel} glibc=$v runpath=${rp:-none}"$'\n'
  if [ "$v" != none ] && [ "$(printf '%s\n%s\n' "$v" "$GLIBC_FLOOR" | sort -V | tail -1)" != "$GLIBC_FLOOR" ]; then
    echo "GLIBC_$v needed by ${rel} is above the floor $GLIBC_FLOOR" >&2
    floor_ok=0
  fi
  case "$f" in
    "$out"/bin/*) [ "$rp" = \$ORIGIN/../lib ] || { echo "unexpected RUNPATH '$rp' in ${rel}" >&2; floor_ok=0; } ;;
  esac
  # Shared library dependencies: only libc-family libraries are allowed.
  bad=$(readelf -d "$f" | sed -n 's/.*(NEEDED).*\[\(.*\)\]/\1/p' | grep -vE '^(libc\.so\.6|libm\.so\.6|libdl\.so\.2|libpthread\.so\.0|librt\.so\.1|libpq\.so\.5|ld-linux.*)$' || true)
  if [ -n "$bad" ]; then echo "unexpected dependencies of ${rel}: $bad" >&2; floor_ok=0; fi
done < <(find "$out" -type f | LC_ALL=C sort)
printf '%s' "$elf_report"
[ "$floor_ok" = 1 ] || exit 1

rpmlist=$(rpm -q gcc binutils glibc make | tr '\n' ' ')
cat >"$out/BUNDLE.json" <<JSON
{
  "name": "codeye-postgres",
  "postgres_version": "$PG_VERSION",
  "postgres_major": "${PG_VERSION%%.*}",
  "arch": "$ARCH",
  "glibc_floor": "$GLIBC_FLOOR",
  "build_image": "$BUILD_IMAGE",
  "build_packages": "${rpmlist% }",
  "zlib": "${ZLIB_VERSION} (static)",
  "openssl": false,
  "programs": ["initdb", "pg_ctl", "postgres", "pg_dump", "pg_restore", "pg_isready", "psql"]
}
JSON

name=codeye-postgres-$PG_VERSION-linux-$ARCH.tar.gz
(
  cd "$work/pkg"
  find postgres -mindepth 1 | LC_ALL=C sort >"$work/members.txt"
  tar --create --no-recursion --format=gnu --sort=name \
      --mtime="@$ARCHIVE_MTIME" --owner=0 --group=0 --numeric-owner \
      --files-from="$work/members.txt" |
    gzip -n -9 >"/out/$name"
)
(cd /out && sha256sum "$name" >"$name.sha256")
mkdir -p /out/logs
cp "$work/configure.log" "$work/make.log" "$work/install.log" /out/logs/
chown -R "${HOST_UID:-0}:${HOST_GID:-0}" /out
ls -l /out
