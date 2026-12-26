#!/usr/bin/env python3
"""격리된 Linux 시험 프로세스에서 실행 경로별 표본을 JSON으로 출력한다."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

from test_postgres import ROOT, temporary_postgres

CASES = {
    "disk-full": ("internal/httpapi", "TestMeasureDiskFull"),
    "api": ("internal/httpapi", "TestMeasureAPI"),
    "contention": ("internal/httpapi", "TestMeasureContention"),
    "backup": ("internal/backup", "TestMeasureBackup"),
    "claims": ("internal/storage/postgres", "TestMeasureTrace"),
    "stage-view": ("internal/storage/postgres", "TestMeasureStageView"),
    "verify": ("cmd/codeye", "TestMeasureVerifyDB"),
    "cancel": ("internal/worker/executor", "TestMeasureCleanup"),
}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("case", choices=CASES)
    parser.add_argument("--pool", choices=[4, 8, 12], type=int, default=4)
    parser.add_argument("--writers", type=int, choices=[8, 16], default=8, help="contention 동시 요청 수")
    parser.add_argument("--reverse", action="store_true")
    parser.add_argument("--gib", type=int, choices=[1, 10], default=1, help="백업용 산출물의 크기(GiB)")
    parser.add_argument("--size", type=int, choices=[4, 20], default=20)
    parser.add_argument("--cancel-count", type=int, choices=[30, 1000], default=30)
    args = parser.parse_args()
    package, test = CASES[args.case]
    if sys.platform != "linux":
        parser.error("Linux에서만 실행할 수 있습니다")
    with tempfile.TemporaryDirectory(prefix="codeye-measure-") as base:
        with temporary_postgres(Path(base)) as (url, env, _):
            env = {k: v for k, v in env.items() if not k.startswith("CODEYE_")}
            env.update(CODEYE_TEST_DATABASE_URL=url, GOMAXPROCS=os.getenv("GOMAXPROCS", "2"),
                       CODEYE_TEST_POOL_SIZE=str(args.pool), CODEYE_TEST_WRITERS=str(args.writers),
                       CODEYE_TEST_REVERSE=str(int(args.reverse)), CODEYE_TEST_BACKUP_GIB=str(args.gib),
                       CODEYE_TEST_REVISION_MIB=str(args.size), CODEYE_TEST_CANCEL_COUNT=str(args.cancel_count))
            wrapper = []
            if args.case == "disk-full":
                env["CODEYE_TEST_TMPFS"] = "1"
                wrapper = ["-exec", "unshare --user --map-root-user --mount --propagation private --"]
            result = subprocess.run(["go", "test", *wrapper, "-tags", "codeye_measure", "-count=1",
                                     "-timeout=3h" if args.case == "backup" else "-timeout=30m",
                                     "-run", f"^{test}$", "-v", f"./{package}"],
                                    env=env, cwd=ROOT, stdout=subprocess.PIPE, text=True)
            rows = []
            for line in result.stdout.splitlines():
                if line.startswith("MEASURE "):
                    rows.append(json.loads(line.removeprefix("MEASURE ")))
                else:
                    print(line, file=sys.stderr)
            if result.returncode or not rows:
                raise SystemExit("시험 실패 또는 표본 없음")
            print(json.dumps(rows))


if __name__ == "__main__":
    main()
