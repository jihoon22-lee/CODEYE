"""Go 회귀 집합의 평가 입력을 만들고 별도 정답으로 전후 동작을 확인한다.

결함·수정 쌍(corpus.json)과 pull request 사례(pull_requests.json)가 있다. pull request
사례는 base와 head 두 커밋의 저장소다. 라벨·계약 시험은 입력(커밋)에 들어가지 않는다.
"""

import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile

CASES = Path(__file__).with_name("corpus.json")
PULL_REQUESTS = Path(__file__).with_name("pull_requests.json")

# 커밋을 재현 가능하게 만드는 고정 작성자·시각. 같은 사례는 언제나 같은 SHA를 얻는다.
GIT_IDENTITY = {
    "GIT_AUTHOR_NAME": "regression", "GIT_AUTHOR_EMAIL": "regression@example.invalid",
    "GIT_COMMITTER_NAME": "regression", "GIT_COMMITTER_EMAIL": "regression@example.invalid",
    "GIT_AUTHOR_DATE": "2026-01-01T00:00:00+0000", "GIT_COMMITTER_DATE": "2026-01-01T00:00:00+0000",
}


def pull_request_trees(case):
    """(base, head): 경로 → 내용. head에서 None인 경로는 지운 파일이다."""
    base = {"go.mod": f"module {case['module']}\n\ngo 1.23\n", **case["base"]}
    head = dict(base)
    head.update(case["head"])
    generated = case.get("generated")
    if generated:
        for n in range(1, generated["count"] + 1):
            path = generated["path"].format(n=n)
            base[path] = generated["base"].format(n=n)
            head[path] = generated["head"].format(n=n)
    return base, {k: v for k, v in head.items() if v is not None}


def write_tree(destination, files):
    destination.mkdir(mode=0o700, parents=True, exist_ok=False)
    for path, text in files.items():
        target = destination / path
        target.parent.mkdir(parents=True, exist_ok=True)
        target.write_text(text)


def _git(cwd, *args):
    env = dict(os.environ, GIT_CONFIG_NOSYSTEM="1", GIT_CONFIG_GLOBAL=os.devnull, **GIT_IDENTITY)
    return subprocess.run(["git", *args], cwd=cwd, env=env, check=True, capture_output=True, text=True, timeout=60).stdout.strip()


def pull_request_repository(work, case):
    """work에 base(main)와 head(feature) 두 커밋의 저장소를 만들고 (base SHA, head SHA)를 돌려준다."""
    base, head = pull_request_trees(case)
    write_tree(work, base)
    _git(work, "init", "-q", "-b", "main")
    _git(work, "add", "-A")
    _git(work, "commit", "-q", "-m", "base")
    base_sha = _git(work, "rev-parse", "HEAD")
    _git(work, "checkout", "-q", "-b", "feature")
    for path in base:
        if path not in head:
            (work / path).unlink()
    for path, text in head.items():
        (work / path).parent.mkdir(parents=True, exist_ok=True)
        (work / path).write_text(text)
    _git(work, "add", "-A")
    _git(work, "commit", "-q", "-m", case["title"])
    return base_sha, _git(work, "rev-parse", "HEAD")


def symbol_lines(text, symbol):
    """text에서 최상위 함수 symbol의 (첫 줄, 끝 줄), 1부터. 없으면 None."""
    lines = text.splitlines()
    start = next((i for i, line in enumerate(lines) if re.match(r"func (\([^)]*\) )?" + re.escape(symbol) + r"\(", line)), None)
    if start is None:
        return None
    end = next(i for i in range(start, len(lines)) if lines[i] == "}")
    return start + 1, end + 1


def pull_request_label(case):
    """채점에 쓰는 위치: 라벨 파일의 head·base에서 라벨 함수의 줄 범위."""
    base, head = pull_request_trees(case)
    label = case["label"]
    path = label["location"]
    return {"path": path, "head": symbol_lines(head.get(path, ""), label["symbol"]), "base": symbol_lines(base.get(path, ""), label["symbol"])}


def removed_hunks(base_dir, head_dir):
    """git diff -U0(이름 변경 포함)에서 지운 줄이 있는 hunk 수."""
    result = subprocess.run(["git", "diff", "--no-index", "--no-color", "-U0", "-M", str(base_dir), str(head_dir)],
                            capture_output=True, text=True, timeout=60)
    return sum(1 for m in re.finditer(r"^@@ -\d+(?:,(\d+))? \+", result.stdout, re.M) if m.group(1) != "0")


def materialize(destination, case, variant, documented):
    destination.mkdir(mode=0o700, parents=True, exist_ok=False)
    (destination / "go.mod").write_text("module sample.test/metrics\n\ngo 1.23\n")
    imports = "".join(f'import "{name}"\n' for name in case["imports"])
    # 공개 함수 계약만 소스의 일부다. trigger, 정답, 정오 변형명, 검증 테스트는 배제한다.
    content = f"package metrics\n\n{imports}\n// {case['contract']}\n{case[variant]}\n"
    source = destination / "metrics.go"
    source.write_text(content)
    subprocess.run(["gofmt", "-w", source], check=True)
    if documented:
        (destination / "README.md").write_text(f"# Metrics\n\n{case['contract']}\n")
    return hashlib.sha256(source.read_bytes()).hexdigest()


def check(cases):
    with tempfile.TemporaryDirectory(prefix="codeye-corpus-") as tmp:
        base = Path(tmp)
        env = dict(
            os.environ, GOWORK="off", GOPROXY="off", GOTOOLCHAIN="local", GOFLAGS=""
        )
        for case in cases:
            for variant in ("before", "after"):
                path = base / case["id"] / variant
                materialize(path, case, variant, documented=False)
                # 이 파일이 포함된 디렉터리는 분석 요청에 사용하지 않는다.
                imports = ['"testing"']
                for name in ["time", "io", "errors"]:
                    if name + "." in case["check"]:
                        imports.append(f'"{name}"')
                test = (
                    "package metrics\nimport (\n"
                    + "\n".join(imports)
                    + "\n)\nfunc TestContract(t *testing.T) {\n"
                    + case["check"]
                    + "\n}\n"
                )
                (path / "contract_test.go").write_text(test)
                result = subprocess.run(
                    [
                        "go",
                        "test",
                        "-timeout=10s",
                        "-count=1",
                        "-run",
                        "^TestContract$",
                        ".",
                    ],
                    cwd=path,
                    env=env,
                    capture_output=True,
                    text=True,
                    timeout=35,
                )
                if variant == "before":
                    valid = (
                        result.returncode == 1
                        and "--- FAIL: TestContract" in result.stdout
                        and not result.stderr
                    )
                else:
                    valid = result.returncode == 0
                if not valid:
                    raise RuntimeError(
                        f"{case['id']}/{variant}: expected contract result missing\n{result.stdout}{result.stderr}"
                    )
    print(f"PASS: 합성 쌍 {len(cases)}개에서 원래 결함과 수정 후 동작 확인")


def contract_result(path, check, env):
    (path / "contract_test.go").write_text(
        f"package {package_of(path)}\nimport \"testing\"\nfunc TestContract(t *testing.T) {{\n{check}\n}}\n")
    result = subprocess.run(["go", "test", "-timeout=10s", "-count=1", "-run", "^TestContract$", "."],
                            cwd=path, env=env, capture_output=True, text=True, timeout=60)
    (path / "contract_test.go").unlink()
    return result


def package_of(path):
    for source in sorted(path.glob("*.go")):
        m = re.search(r"^package (\w+)$", source.read_text(), re.M)
        if m:
            return m.group(1)
    raise RuntimeError(f"{path}: Go 패키지 없음")


def check_pull_requests(prs):
    """pull request 사례마다: 계약 시험이 base에서 통과하고 head에서 실패한다(정상 사례는 둘 다
    통과). 소스는 gofmt 형식이고, 라벨 함수가 head에 있으며, 지운 줄 hunk 수와 사례 형식이 맞다.
    같은 사례는 언제나 같은 커밋 SHA를 얻는다."""
    env = dict(os.environ, GOWORK="off", GOPROXY="off", GOTOOLCHAIN="local", GOFLAGS="")
    ids = [c["id"] for c in prs]
    if len(set(ids)) != len(ids) or not all(re.fullmatch(r"P\d\d", i) for i in ids):
        raise RuntimeError("pull request 사례 ID는 P와 두 자리 숫자이고 겹치지 않는다")
    with tempfile.TemporaryDirectory(prefix="codeye-corpus-pr-") as tmp:
        root = Path(tmp)
        for case in prs:
            if case["kind"] not in ("defect", "clean"):
                raise RuntimeError(f"{case['id']}: kind")
            base, head = pull_request_trees(case)
            for side, files in (("base", base), ("head", head)):
                write_tree(root / case["id"] / side, files)
            unformatted = subprocess.run(["gofmt", "-l", "."], cwd=root / case["id"], capture_output=True, text=True, check=True).stdout
            if unformatted:
                raise RuntimeError(f"{case['id']}: gofmt 형식이 아닌 파일 {unformatted.split()}")
            label = pull_request_label(case)
            if label["head"] is None:
                raise RuntimeError(f"{case['id']}: head에 라벨 함수 {case['label']['symbol']}가 없다")
            for side in ("base", "head"):
                result = contract_result(root / case["id"] / side, case["check"], env)
                want_pass = side == "base" or case["kind"] == "clean"
                ok = result.returncode == 0 if want_pass else (result.returncode == 1 and "--- FAIL: TestContract" in result.stdout)
                if not ok:
                    raise RuntimeError(f"{case['id']}/{side}: 기대한 계약 결과가 아니다\n{result.stdout}{result.stderr}")
            hunks = removed_hunks(root / case["id"] / "base", root / case["id"] / "head")
            wanted = case["label"].get("required_limitations", [])
            # 노드가 요청 하나에 싣는 지운 줄 묶음은 24개까지다(docs/REVIEW.md#pr-변경-내용).
            if ("change_context_trimmed" in wanted) != (hunks > 24):
                raise RuntimeError(f"{case['id']}: 지운 줄 hunk {hunks}개가 기대한 줄임과 맞지 않는다")
            if case["label"]["defect_lines"] == "removed" and hunks == 0:
                raise RuntimeError(f"{case['id']}: 지운 줄이 없다")
            shas = [pull_request_repository(root / case["id"] / f"git{i}", case) for i in range(2)]
            if shas[0] != shas[1]:
                raise RuntimeError(f"{case['id']}: 커밋 SHA가 재현되지 않는다")
    print(f"PASS: pull request 사례 {len(prs)}개에서 base 통과·head 결함(정상 사례는 둘 다 통과)과 재현 가능한 커밋 확인")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--check", action="store_true", help="분석기와 분리된 fixture 자체 시험"
    )
    parser.add_argument("--case", help="생성할 사례 ID")
    parser.add_argument("--variant", choices=["before", "after"])
    parser.add_argument("--output", type=Path, help="새로 만들 분석 입력 디렉터리")
    parser.add_argument("--documented", action="store_true")
    args = parser.parse_args()
    cases = json.loads(CASES.read_text())
    if args.check:
        check(cases)
        check_pull_requests(json.loads(PULL_REQUESTS.read_text()))
    elif args.case and args.variant and args.output:
        selected = next((c for c in cases if c["id"] == args.case), None)
        if selected is None:
            parser.error("등록되지 않은 사례")
        print(materialize(args.output, selected, args.variant, args.documented))
    else:
        parser.error("--check 또는 --case, --variant, --output 조합 필요")
