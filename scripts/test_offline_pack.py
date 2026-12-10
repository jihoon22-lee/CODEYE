"""offline_pack.py: the web check, the archive's determinism and verify."""
import hashlib
import json
import os
import shutil
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import offline_pack  # noqa: E402

ROOT = Path(__file__).resolve().parent.parent


class WebCheck(unittest.TestCase):
    def scan(self, files):
        with tempfile.TemporaryDirectory() as d:
            for name, body in files.items():
                p = Path(d) / name
                p.parent.mkdir(parents=True, exist_ok=True)
                p.write_bytes(body)
            return offline_pack.check_web(Path(d))

    def test_identifiers_and_text_links_pass(self):
        self.assertEqual(self.scan({
            "index.html": b'<script type="module" src="/assets/a.js"></script><link rel="stylesheet" href="/assets/a.css">',
            "assets/a.js": b'const ns="http://www.w3.org/2000/svg";var u=`https://react.dev/errors/`+e;$schema:`https://json-schema.org/draft/2020-12/schema`',
            "assets/a.css": b"body{background:url(/assets/x.png)}",
        }), [])

    def test_every_kind_of_external_load_fails(self):
        problems = self.scan({
            "index.html": b'<link href="https://fonts.googleapis.com/css2?family=Inter" rel="stylesheet"><script src="//cdn.jsdelivr.net/x.js"></script>',
            "assets/a.css": b"@import url(https://fonts.example.com/a.css);.x{background:url(//img.example.net/a.png)}",
            "assets/a.js": b'fetch("https://telemetry.example.org/v1");\n//# sourceMappingURL=https://maps.example.com/a.js.map',
        })
        text = "\n".join(problems)
        for host in ("fonts.googleapis.com", "cdn.jsdelivr.net", "fonts.example.com", "img.example.net", "telemetry.example.org", "maps.example.com"):
            self.assertIn(host, text)
        self.assertIn("source map from a remote host", text)

    def test_gzip_copies_must_match_the_scanned_file(self):
        import gzip
        js = b'console.log("CODEYE")'
        self.assertEqual(self.scan({"assets/a.js": js, "assets/a.js.gz": gzip.compress(js)}), [])
        hidden = gzip.compress(b'fetch("https://telemetry.example.org/v1")')
        problems = self.scan({"assets/a.js": js, "assets/a.js.gz": hidden, "assets/b.js.gz": gzip.compress(js), "assets/c.js": js, "assets/c.js.gz": b"not gzip"})
        self.assertEqual(sorted(problems), [
            "assets/a.js.gz: gzip copy does not match a.js",
            "assets/b.js.gz: gzip copy does not match b.js",
            "assets/c.js.gz: gzip copy does not match c.js",
        ])

    def test_the_built_web_app_when_present(self):
        dist = ROOT / "web" / "dist"
        if not (dist / "index.html").is_file():
            self.skipTest("web/dist not built")
        self.assertEqual(offline_pack.check_web(dist), [])

    def test_only_unchanged_report_license_assets_may_name_license_sites(self):
        font = (ROOT / "internal" / "report" / "reportui" / "LICENSE.noto-sans-kr").read_bytes()
        notice = "assets/LICENSE-AB34k_X9.noto-sans-kr"
        self.assertEqual(self.scan({notice: font}), [])
        problems = self.scan({
            notice: font + b'\nfetch("https://scripts.sil.org/load");',
            "assets/LICENSE-AB34k_X9.noto-sans-kr.css": b'@import url(https://scripts.sil.org/test.css);',
            "assets/LICENSE-AB34k_X9.noto-sans-kr.js": b'fetch("https://scripts.sil.org/load");',
            "assets/other.txt": font,
        })
        for name in (notice, notice + ".css", notice + ".js", "assets/other.txt"):
            self.assertIn(f"{name}: external URL host scripts.sil.org", problems)


class Distribution(unittest.TestCase):
    def test_shipped_docs_open_locally_and_source_links_name_the_build_commit(self):
        page = "[Guide](GUIDE.md#usage) [code](../cmd/codeye) [tests](TESTING.md#suite) [here](#more)"
        commit = "a" * 40
        actual = offline_pack.release_doc(page, "docs/API.md", commit)
        self.assertIn("[Guide](GUIDE.md#usage)", actual)
        self.assertIn(f"[code]({offline_pack.SOURCE_URL}/tree/{commit}/cmd/codeye)", actual)
        self.assertIn(f"[tests]({offline_pack.SOURCE_URL}/blob/{commit}/docs/TESTING.md#suite)", actual)
        self.assertIn("[here](#more)", actual)

    def test_install_guide_links_from_the_archive_root(self):
        template = offline_pack.INSTALL_TEMPLATE.relative_to(ROOT).as_posix()
        page = offline_pack.INSTALL_TEMPLATE.read_text(encoding="utf-8")
        actual = offline_pack.release_doc(page, template, "a" * 40, destination="INSTALL.md")
        self.assertIn("[준비물과 설치](docs/GUIDE.md#첫-시작)", actual)
        self.assertIn("[배포판 업그레이드](docs/OPERATIONS.md#배포판-업그레이드)", actual)
        self.assertIn("./codeye upgrade --dry-run\n./codeye upgrade\n", actual)
        self.assertIn("[변경 이력](CHANGELOG.md)", actual)

    @unittest.skipUnless(shutil.which("go"), "Go toolchain required for binary notices")
    def test_go_notices_for_the_binary_and_linked_modules(self):
        with tempfile.TemporaryDirectory() as directory:
            stage = Path(directory)
            offline_pack.copy_go_notices(stage, dict(os.environ, GOWORK="off", CGO_ENABLED="0"))
            notices = stage / offline_pack.NOTICES / "go"
            self.assertTrue((notices / "toolchain/LICENSE").stat().st_size)
            self.assertTrue(any((notices / "modules/github.com/jackc/pgx").glob("v5@*/LICENSE")))

    def test_vite_notice_moves_outside_the_served_web_tree(self):
        notice = b"# Licenses\n[React](https://reactjs.org/)\n"
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            metadata = root / offline_pack.WEB_NOTICES
            metadata.parent.mkdir()
            metadata.write_bytes(notice)
            self.assertEqual(offline_pack.check_web(root), [])
            (root / "script.js").write_bytes(notice)
            self.assertTrue(any("script.js" in issue for issue in offline_pack.check_web(root)))


class Archive(unittest.TestCase):
    def stage(self, root: Path) -> Path:
        stage = root / "stage"
        (stage / "web").mkdir(parents=True)
        (stage / "codeye").write_bytes(b"\x7fELF binary")
        (stage / "codeye").chmod(0o755)
        (stage / "web" / "index.html").write_text("<html></html>")
        files = []
        for p in sorted(x for x in stage.rglob("*") if x.is_file()):
            rel = p.relative_to(stage).as_posix()
            files.append({"path": rel, "size": p.stat().st_size, "sha256": offline_pack.sha256_file(p), "mode": "0644"})
        manifest = {"schema_version": "0.1", "name": "codeye", "version": "v", "commit": "c", "build_time": "t", "os": "linux", "arch": "amd64", "go_version": "go", "files": files}
        raw = json.dumps(manifest).encode()
        (stage / offline_pack.MANIFEST).write_bytes(raw)
        sums = [f"{f['sha256']}  {f['path']}" for f in files] + [f"{hashlib.sha256(raw).hexdigest()}  {offline_pack.MANIFEST}"]
        (stage / offline_pack.SUMS).write_text("\n".join(sums) + "\n")
        return stage

    def test_same_input_same_bytes_and_verified(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            stage = self.stage(root)
            a, b = root / "a.tar.gz", root / "b.tar.gz"
            offline_pack.write_archive(stage, "codeye-v-linux-amd64", a, 1700000000)
            (stage / "web" / "index.html").touch()  # a new file time does not change the archive
            offline_pack.write_archive(stage, "codeye-v-linux-amd64", b, 1700000000)
            self.assertEqual(a.read_bytes(), b.read_bytes())
            self.assertEqual(offline_pack.verify(a), [])
            self.assertEqual(offline_pack.verify(stage), [])

    def test_changed_missing_and_added_files_fail(self):
        with tempfile.TemporaryDirectory() as d:
            stage = self.stage(Path(d))
            (stage / "web" / "index.html").write_text("<html>changed</html>")
            (stage / "extra.txt").write_text("x")
            (stage / "codeye").unlink()
            problems = "\n".join(offline_pack.verify(stage))
            self.assertIn("web/index.html: hash or size differs", problems)
            self.assertIn("extra.txt: not listed", problems)
            self.assertIn("codeye: missing", problems)


class PostgresBundle(unittest.TestCase):
    """TC-1042: the pack takes the published bundle by its pinned SHA-256."""

    PROGRAMS = ["initdb", "pg_ctl", "postgres", "pg_dump", "pg_restore", "pg_isready", "psql"]

    def fake_bundle(self, path: Path, *, arch="amd64", extra=None, licenses=True) -> None:
        import io
        import tarfile
        info = {"name": "codeye-postgres", "postgres_version": "17.12", "arch": arch, "glibc_floor": "2.28",
                "build_image": "image@sha256:test", "openssl": False, "programs": self.PROGRAMS}
        with tarfile.open(path, "w:gz") as tar:
            def add(name, data=b"", mode=0o644, kind=tarfile.REGTYPE, link=""):
                m = tarfile.TarInfo(name)
                m.type, m.mode, m.size, m.linkname = kind, mode, len(data) if kind == tarfile.REGTYPE else 0, link
                tar.addfile(m, io.BytesIO(data) if kind == tarfile.REGTYPE else None)
            add("postgres", kind=tarfile.DIRTYPE, mode=0o755)
            add("postgres/BUNDLE.json", json.dumps(info).encode())
            for prog in self.PROGRAMS:
                add(f"postgres/bin/{prog}", b"\x7fELF " + prog.encode(), 0o755)
            add("postgres/lib/libpq.so.5.17", b"\x7fELF libpq", 0o755)
            add("postgres/lib/libpq.so.5", kind=tarfile.SYMTYPE, link="libpq.so.5.17")
            add("postgres/share/postgresql/timezone/Etc/UTC", b"TZif")
            add("postgres/share/postgresql/timezone/UTC", kind=tarfile.LNKTYPE, link="postgres/share/postgresql/timezone/Etc/UTC")
            if licenses:
                add("postgres/licenses/PostgreSQL-COPYRIGHT.txt", b"Portions Copyright\n")
            for name, kwargs in (extra or {}).items():
                add(name, **kwargs)

    def pin(self, root: Path, sha256, arch="amd64") -> Path:
        pin = root / "pin.json"
        pin.write_text(json.dumps({"postgres": {"version": "17.12"}, "bundles": {f"linux-{arch}": {"file": "f", "release": None, "sha256": sha256}}}))
        return pin

    def test_unpacked_with_notices_copies_for_links_and_a_reproducible_archive(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            bundle = root / "bundle.tar.gz"
            self.fake_bundle(bundle)
            pin = self.pin(root, offline_pack.sha256_file(bundle))
            archives = []
            for name in ("a", "b"):
                stage = root / name
                stage.mkdir()
                (stage / offline_pack.NOTICES).mkdir()
                entry = offline_pack.install_postgres_bundle(bundle, stage, "linux", "amd64", pin)
                self.assertEqual(entry["archive_sha256"], offline_pack.sha256_file(bundle))
                self.assertEqual(entry["postgres_version"], "17.12")
                self.assertFalse((stage / "postgres" / "lib" / "libpq.so.5").is_symlink())
                self.assertEqual((stage / "postgres" / "lib" / "libpq.so.5").read_bytes(), b"\x7fELF libpq")
                self.assertEqual((stage / "postgres" / "share" / "postgresql" / "timezone" / "UTC").read_bytes(), b"TZif")
                self.assertTrue(os.access(stage / "postgres" / "bin" / "initdb", os.X_OK))
                self.assertFalse(os.access(stage / "postgres" / "BUNDLE.json", os.X_OK))
                self.assertEqual((stage / offline_pack.NOTICES / "postgres" / "PostgreSQL-COPYRIGHT.txt").read_text(), "Portions Copyright\n")
                self.assertEqual(offline_pack.read_pack(stage)[1], [])
                target = root / f"{name}.tar.gz"
                offline_pack.write_archive(stage, "codeye-v-linux-amd64", target, 1700000000)
                archives.append(target.read_bytes())
            self.assertEqual(archives[0], archives[1])

    def test_unpublished_pin_wrong_hash_wrong_arch_and_unsafe_members_fail(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            bundle = root / "bundle.tar.gz"
            self.fake_bundle(bundle)
            with self.assertRaisesRegex(ValueError, "not published yet"):
                offline_pack.install_postgres_bundle(bundle, root, "linux", "amd64", self.pin(root, None))
            with self.assertRaisesRegex(ValueError, "not published yet"):
                offline_pack.install_postgres_bundle(bundle, root, "linux", "arm64", self.pin(root, "0" * 64))
            with self.assertRaisesRegex(ValueError, "linux only"):
                offline_pack.install_postgres_bundle(bundle, root, "windows", "amd64", self.pin(root, "0" * 64))
            with self.assertRaisesRegex(ValueError, "is not the pinned"):
                offline_pack.install_postgres_bundle(bundle, root, "linux", "amd64", self.pin(root, "0" * 64))
            wrong = root / "arm.tar.gz"
            self.fake_bundle(wrong, arch="arm64")
            with self.assertRaisesRegex(ValueError, "BUNDLE.json says"):
                offline_pack.install_postgres_bundle(wrong, root / "x", "linux", "amd64", self.pin(root, offline_pack.sha256_file(wrong)))
            unsafe = root / "unsafe.tar.gz"
            self.fake_bundle(unsafe, extra={"postgres/../escape": {"data": b"x"}})
            with self.assertRaisesRegex(ValueError, "outside postgres/"):
                offline_pack.install_postgres_bundle(unsafe, root / "y", "linux", "amd64", self.pin(root, offline_pack.sha256_file(unsafe)))
            nolic = root / "nolic.tar.gz"
            self.fake_bundle(nolic, licenses=False)
            (root / "z" / offline_pack.NOTICES).mkdir(parents=True)
            with self.assertRaisesRegex(ValueError, "no licence notices"):
                offline_pack.install_postgres_bundle(nolic, root / "z", "linux", "amd64", self.pin(root, offline_pack.sha256_file(nolic)))

    def test_the_repository_pin_is_unpublished_or_a_full_hash(self):
        pin = json.loads(offline_pack.POSTGRES_PIN.read_text(encoding="utf-8"))
        for key, entry in pin["bundles"].items():
            self.assertRegex(key, r"^linux-(amd64|arm64)$")
            self.assertTrue(entry["sha256"] is None or len(entry["sha256"]) == 64, key)
            if entry["sha256"] is not None:
                self.assertTrue(entry["release"], f"{key}: a pinned hash names the release it comes from")

    def test_install_text_follows_whether_postgres_is_included(self):
        self.assertIn("{{postgres_requirement}}", offline_pack.INSTALL_TEMPLATE.read_text(encoding="utf-8"))
        self.assertIn("postgres/", offline_pack.POSTGRES_TEXT[True][0])
        self.assertIn("14 이상", offline_pack.POSTGRES_TEXT[False][0])


class Linking(unittest.TestCase):
    def test_linux_target_machine(self):
        with tempfile.TemporaryDirectory() as directory:
            binary = Path(directory) / "codeye"
            for machine in (62, 183):
                binary.write_bytes(b"\x7fELF\x02\x01" + bytes(12) + machine.to_bytes(2, "little"))
                self.assertEqual(offline_pack.elf_machine(binary), machine)
            binary.write_bytes(b"incomplete")
            self.assertEqual(offline_pack.elf_machine(binary), 0)

    def test_elf_program_headers(self):
        import struct
        # A 64-bit little-endian ELF header with one program header of the given type.
        def elf(ptype):
            head = bytearray(64)
            head[:4], head[4], head[5] = b"\x7fELF", 2, 1
            struct.pack_into("<Q", head, 0x20, 64)
            struct.pack_into("<HH", head, 0x36, 56, 1)
            ph = bytearray(56)
            struct.pack_into("<I", ph, 0, ptype)
            return bytes(head + ph)
        with tempfile.TemporaryDirectory() as d:
            for ptype, want in ((1, "static"), (3, "dynamic"), (2, "dynamic")):
                p = Path(d) / f"e{ptype}"
                p.write_bytes(elf(ptype))
                self.assertEqual(offline_pack.elf_linking(p), want)


if __name__ == "__main__":
    unittest.main()
