"""install_check.py: what counts as a passing install of the pack with its bundled PostgreSQL (TC-1043)."""
import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import install_check  # noqa: E402


def status(postgres="running", **over):
    db = {"mode": "managed", "postgres": postgres}
    if postgres == "running":
        db.update({"port": 55432, "version": "17.12", "bin_dir": "/home/u/codeye/postgres/bin", "source": "bundled", "data_dir": "/d"})
    db.update(over)
    return json.dumps({"database": db})


def good(directory: Path) -> None:
    files = {
        "path_programs.txt": "", "sums.code": "0\n",
        "up1.err": "initialized a PostgreSQL 17.12 cluster in /d (binaries: /p/postgres/bin)\n", "up2.err": "PostgreSQL 17.12 started\n",
        "status1.json": status(), "status_stopped.json": status("stopped"), "status2.json": status(),
        "data1.txt": "/d/PG_VERSION 12 100\n", "data2.txt": "/d/PG_VERSION 12 100\n",
    }
    for step in ("up1", "stop1", "up2", "stop2"):
        files[f"{step}.code"] = "0\n"
    for name, body in files.items():
        (directory / name).write_text(body)


class Verify(unittest.TestCase):
    def run_with(self, change):
        with tempfile.TemporaryDirectory() as d:
            directory = Path(d)
            good(directory)
            change(directory)
            return install_check.verify(directory)

    def test_a_clean_run_passes(self):
        self.assertEqual(self.run_with(lambda d: None), [])

    def test_postgres_on_path_fails(self):
        self.assertTrue(any("on PATH" in p for p in self.run_with(lambda d: (d / "path_programs.txt").write_text("initdb\n"))))

    def test_wrong_source_version_or_directory_fails(self):
        for over, text in ((dict(source="PATH"), "source is 'PATH'"), (dict(version="16.4"), "version '16.4'"), (dict(bin_dir="/usr/lib/postgresql/17/bin"), "not the pack's")):
            problems = self.run_with(lambda d: (d / "status1.json").write_text(status(**over)))
            self.assertTrue(any(text in p for p in problems), (over, problems))

    def test_an_unavailable_database_fails_with_its_error(self):
        problems = self.run_with(lambda d: (d / "status2.json").write_text(status("unavailable", error="PostgreSQL binaries not found")))
        self.assertTrue(any("unavailable" in p and "not found" in p for p in problems), problems)

    def test_data_must_be_reused_and_not_initialized_again(self):
        problems = self.run_with(lambda d: ((d / "data2.txt").write_text("/d/PG_VERSION 99 200\n"), (d / "up2.err").write_text("initialized a PostgreSQL 17.12 cluster\n")))
        self.assertTrue(any("not reused" in p for p in problems))
        self.assertTrue(any("initialized a cluster again" in p for p in problems))

    def test_failed_steps_and_missing_files_fail(self):
        problems = self.run_with(lambda d: ((d / "stop1.code").write_text("1\n"), (d / "status_stopped.json").unlink()))
        self.assertTrue(any(p.startswith("stop1 exited 1") for p in problems))
        self.assertTrue(any("no status recorded" in p for p in problems))

    def test_stopped_database_must_not_still_run(self):
        problems = self.run_with(lambda d: (d / "status_stopped.json").write_text(status()))
        self.assertTrue(any("expected 'stopped'" in p for p in problems))


def upgraded(directory: Path) -> None:
    new = "/w/next/codeye-0.2.2-linux-amd64/codeye"
    run = {"outcome": "upgraded", "steps": [{"name": "start", "result": "done"}], "from": {"executable": "/w/codeye-0.2.1-linux-amd64/codeye"},
           "to": {"executable": new}, "backup": {"made_with": "previous"}, "database": {"bin_dir": "/w/next/codeye-0.2.2-linux-amd64/postgres/bin"},
           "old_release_in_use": []}

    def running():
        doc = json.loads(status(bin_dir="/w/next/codeye-0.2.2-linux-amd64/postgres/bin"))
        doc["processes"] = [{"role": "controller", "executable": new}, {"role": "agent", "executable": new}]
        return json.dumps(doc)

    files = {"upgrade_expected": "", "upgrade_dry.out": json.dumps({"outcome": "planned", "steps": []}), "upgrade.out": json.dumps(run),
             "upgrade_again.out": json.dumps({"outcome": "nothing_to_upgrade"}), "status_upgraded.json": running(),
             "status_stopped3.json": status("stopped"), "status4.json": running(), "upgrade_again.code": "3\n"}
    for step in ("up3", "upgrade_dry", "upgrade", "stop3", "up4", "stop4"):
        files[f"{step}.code"] = "0\n"
    for name, body in files.items():
        (directory / name).write_text(body)


class Upgrade(unittest.TestCase):
    """TC-1164: the upgrade to a second pack in the install check."""

    def run_with(self, change):
        with tempfile.TemporaryDirectory() as d:
            directory = Path(d)
            good(directory)
            upgraded(directory)
            change(directory)
            return install_check.verify(directory)

    def test_a_clean_upgrade_passes(self):
        self.assertEqual(self.run_with(lambda d: None), [])

    def test_without_the_marker_nothing_is_required(self):
        with tempfile.TemporaryDirectory() as d:
            good(Path(d))
            self.assertEqual(install_check.verify(Path(d)), [])

    def test_a_failed_or_partial_upgrade_fails(self):
        def change(d):
            doc = json.loads((d / "upgrade.out").read_text())
            doc["outcome"], doc["steps"] = "failed_after_switch", [{"name": "rows", "result": "failed"}]
            (d / "upgrade.out").write_text(json.dumps(doc))
            (d / "upgrade.code").write_text("5\n")
        problems = self.run_with(change)
        self.assertTrue(any("upgrade exited 5" in p for p in problems), problems)
        self.assertTrue(any("failed_after_switch" in p and "rows" in p for p in problems), problems)

    def test_the_old_pack_still_in_use_or_its_postgres_fails(self):
        def change(d):
            doc = json.loads((d / "upgrade.out").read_text())
            doc["database"]["bin_dir"] = "/w/codeye-0.2.1-linux-amd64/postgres/bin"
            doc["old_release_in_use"] = ["pid 7 /w/codeye-0.2.1-linux-amd64/postgres/bin/postgres"]
            (d / "upgrade.out").write_text(json.dumps(doc))
        problems = self.run_with(change)
        self.assertTrue(any("not the second pack" in p for p in problems), problems)
        self.assertTrue(any("still run from the first pack" in p for p in problems), problems)

    def test_processes_of_the_old_executable_after_the_upgrade_fail(self):
        def change(d):
            doc = json.loads((d / "status4.json").read_text())
            doc["processes"][1]["executable"] = "/w/codeye-0.2.1-linux-amd64/codeye"
            (d / "status4.json").write_text(json.dumps(doc))
        self.assertTrue(any("the processes run" in p for p in self.run_with(change)))

    def test_a_second_upgrade_must_find_nothing(self):
        problems = self.run_with(lambda d: ((d / "upgrade_again.code").write_text("0\n"), (d / "upgrade_again.out").write_text(json.dumps({"outcome": "upgraded"}))))
        self.assertTrue(any("upgrade_again exited 0, expected 3" in p for p in problems), problems)
        self.assertTrue(any("not nothing_to_upgrade" in p for p in problems), problems)


class Pin(unittest.TestCase):
    def pin(self, entry):
        d = tempfile.TemporaryDirectory()
        self.addCleanup(d.cleanup)
        path = Path(d.name) / "pin.json"
        path.write_text(json.dumps({"bundles": {"linux-amd64": entry}}))
        return path

    def test_unpublished_until_hash_and_release_are_pinned(self):
        self.assertFalse(install_check.pin_state("amd64", self.pin({"file": "f", "release": None, "sha256": None}))["published"])
        self.assertFalse(install_check.pin_state("amd64", self.pin({"file": "f", "release": "t", "sha256": None}))["published"])
        self.assertFalse(install_check.pin_state("arm64", self.pin({"file": "f", "release": "t", "sha256": "0" * 64}))["published"])
        state = install_check.pin_state("amd64", self.pin({"file": "f", "release": "t", "sha256": "0" * 64}))
        self.assertEqual((state["published"], state["release"]), (True, "t"))

    def test_the_repository_pin_reads(self):
        for arch in ("amd64", "arm64"):
            self.assertIn("published", install_check.pin_state(arch))


if __name__ == "__main__":
    unittest.main()
