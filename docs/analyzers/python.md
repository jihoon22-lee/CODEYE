# Python 분석기

Ruff, 보안 검사 Bandit, 타입 검사(mypy, pyright), 모듈의 import 규칙 검사를 실행하는 법이다. 모든 분석기가 함께 따르는 규칙과 도구 설정은 [정적 분석기](../ANALYZERS.md)에 있다.

**차례**: [저장소 설정과 interpreter](#저장소-설정과-interpreter) · [대상 Python 버전](#대상-python-버전) · [타입 검사기 선택](#타입-검사기-선택) · [Python 규칙 팩](#python-규칙-팩) · [Python 엔진 중복](#python-엔진-중복) · [Python 소스 안 억제](#python-소스-안-억제) · [Python 입력 보호](#python-입력-보호) · [import·stub 공백](#importstub-공백) · [Python 결과 판정](#python-결과-판정) · [mypy 같은 이름 모듈](#mypy-같은-이름-모듈) · [Python import 계약](#python-import-계약)

## Python 팩

ruff가 기준이고 mypy·pyright는 서로 대안인 타입 검사, bandit은 보안 검사다. 결정은 [A25](../decisions/analyzers.md#분석기)다. 모든 task는 `RepositoryCode=false`다. 어떤 도구도 프로젝트의 interpreter·venv·plugin·설정 프로그램을 실행하지 않는다.

- **기준이 ruff인 이유.**
  - 단일 정적 바이너리라 Python interpreter도 node도 필요 없다.
  - `--isolated`이면 설정 파일을 읽지 않고 import 대상도 실행하지 않는다.
  - 선택 규칙(pyflakes·bugbear·오류 흐름)은 파일 단위라 의존성 설치 없이 결과가 안정적이다.
  - ruff만 있는 노드도 분석 capability를 광고한다.
- **모듈.** `pyproject.toml`·`setup.cfg`·`.python-version`·`requirements*.txt`가 있는 디렉터리다.
  - 모듈마다 도구별 task를 계획한다.
  - 숨김 디렉터리·숨김 파일·`__pycache__`·`__pypackages__`·`node_modules`·`site-packages`·`testdata`·`vendor`·`venv`는 분석하지 않는다.
  - 스냅샷은 `pyvenv.cfg`가 있는 가상환경과 symlink를 복사하지 않는다.
  - Python 소스가 있지만 분석할 파일이 없으면 자리 task 하나가 `no_analyzable_python_files`로 not-run envelope를 남긴다.
  - 노트북(`.ipynb`)은 분석하지 않는다.
  - 하위 모듈 디렉터리 이름에 쉼표·glob 문자가 있으면 그 task는 `nested_module_name_unsupported`로 실행을 거부한다.

### 저장소 설정과 interpreter

| 도구 | 저장소가 정할 수 있는 것 | CODEYE 처리 |
|---|---|---|
| ruff | `ruff.toml`·`.ruff.toml`·`[tool.ruff]`(`extend`, `src`, `cache-dir`, 규칙) | `--isolated`로 설정 파일을 읽지 않음. `--no-cache`, `RUFF_CACHE_DIR`=scratch |
| mypy | `mypy.ini`·`.mypy.ini`·`setup.cfg`·`[tool.mypy]`(`plugins`, `mypy_path`, `files`, `cache_dir`, 보고서) | `--config-file=`(빈 값)으로 설정 파일을 읽지 않음. 경로 형식 `plugins`는 Python 코드 실행이라 저장소 설정을 따르는 방식은 두지 않음. 캐시·보고서는 scratch |
| pyright | `pyrightconfig.json`·`[tool.pyright]`(`extraPaths`, `stubPath`, `typeshedPath`, `venvPath`/`venv`, `include`/`exclude`, 규칙 수준) | `-p <scratch>/cfg`의 CODEYE `pyrightconfig.json`만 읽음. 실행 root는 모듈 상대 경로. 빈 scratch venv(`venvs/codeye-empty/lib/python3.N/site-packages`) 지정. 설정이 없으면 pyright가 PATH의 `python`을 실행해 검색 경로를 묻는데 CODEYE 설정에서는 호출하지 않음 |
| bandit | `.bandit`(대상이 `.`일 때 자동으로 읽음), `-c` YAML·pyproject | `--ini <scratch>/cfg/bandit.ini`(빈 `[bandit]`)가 `.bandit`을 대신함. `-c`는 쓰지 않음 |

네 도구 모두 `repository_config=overridden`, `config_files=[]`다. 저장소 설정 값은 경로를 정하지 못하며 쓰기 위치(캐시, 보고서, bandit JSON, pyright 설정·빈 venv)는 모두 task scratch다.

- mypy·bandit 스크립트는 운영자 venv의 절대 `#!` interpreter로 실행한다(`#!` 검사는 Unix에서만).
- 환경에는 `PYTHONDONTWRITEBYTECODE=1`·`PYTHONNOUSERSITE=1`·`PYTHONSAFEPATH=1`을 둔다.
- mypy는 `--no-site-packages`라 설치 패키지를 묻지 않는다.
  - 이 attempt가 Python 패키지를 받았으면 대신 `--python-executable`로 task scratch의 가짜 venv(운영자 `--python`을 가리키는 `bin/python`과 받은 트리의 site-packages)를 준다.
  - mypy는 그 interpreter로 자기 `pyinfo.py`를 한 번 실행해 검색 경로를 묻는다(`PYTHONSAFEPATH=1`, 실행 환경의 `PYTHONNOUSERSITE=1`).
    - 그 실행은 `site`를 거치므로 site-packages의 `*.pth`를 처리한다.
    - 받은 트리의 시작 hook(`*.pth`, `sitecustomize`)은 받을 때 지웠다([Python 의존성 받기](dependencies.md#python-의존성-받기)).
- pyright는 공유 node toolchain이 진입 스크립트를 실행한다.
- 네 도구 모두 PATH에서 찾는 보조 프로그램이 없다.

### 대상 Python 버전

env.discover와 같은 규칙으로 모듈 선언에서 읽는다. 순서는 `pyproject.toml` `[project] requires-python`, `setup.cfg` `[options] python_requires`, `.python-version` 첫 버전이다. 파일은 manifest SHA-256으로 확인한 뒤 읽는다. 팩은 discovery를 import하지 않고 같은 reader를 옮겨 쓰며 시험이 두 구현을 묶는다.

- PEP 440 지정자 목록에서 하한(`>=`, `~=`, `==`, `>`)이 가장 높은 것의 3.x minor를 쓴다. `.python-version`은 `3.N[.M]`만 이해한다.
- 이해하지 못한 선언은 `python_version_constraint_not_understood`, 읽지 못한 선언은 `python_version_declaration_unreadable`로 남기고 다음 선언을 본다.
- 선언이 없으면 3.14를 쓰고 `python_version_source=codeye_default`와 `python_version_unknown`을 남긴다. 새 기본값은 버전별 진단 일부를 놓칠 뿐이지만 오래된 기본값은 새 문법을 구문 오류로 만들기 때문이다.
- 도구가 받는 범위로 맞추고 벗어나면 `python_version_below_tool_minimum`·`python_version_above_tool_maximum`을 남긴다. ruff 3.7~3.15, mypy 3.10~3.15, pyright 3.3~3.15다.
- `target.properties`에 `python_version`, `python_version_source`, `python_version_declared`(ruff는 `target_version` `py3N`도)를 남긴다. bandit은 자기 interpreter의 ast로 파싱하므로 `python_version_applied=false`와 `parser_python_version`을 남긴다.
- 한 모듈에 대상 버전·플랫폼 하나만 검사한다(`single_target_python_version`). 조건부 import·버전 분기는 그 조합에서만 본다.

### 타입 검사기 선택

- `--mypy`만 주면 mypy, `--pyright`(+`--node`)만 주면 pyright가 실행된다. 다른 쪽 task는 계획되고 `unsupported`(`tool_not_configured`)이므로 `static_analysis` 단계는 `partial`이다.
- 둘 다 실행하려면 `--python-both-type-checkers`가 필요하다. 둘 다 선택하면 두 task에 `python_type_checkers_both_selected`를 남긴다. 실제로 실행됐는지는 각 task 상태가 기록한다(예: `--node`가 없으면 pyright는 `toolchain_not_configured`).
- 이 선택은 agent 플래그 검사로만 집행하고 hello에 새 필드를 두지 않는다. 두 검사기의 같은 구성 진단은 별도 관찰·별도 finding이다.
- 둘 다 선택한 노드에서도 mypy 설정이 없는 저장소는 pyright만 실행하고 mypy 작업은 계획하지 않는다([A220](../decisions/analyzers.md#분석기)). pyright 진단은 저장소에 pyright 설정이 없으면 참고 "추가 검사"에 있다.
  - 설정이 없다는 것은 [저장소 설정 기록](../ANALYZERS.md#저장소-설정-기록)에 mypy 설정이 하나도 없고, mypy가 읽는 파일 가운데 읽지 못한 것도 없다는 뜻이다. 한 패키지에만 있어도 저장소 전체에서 mypy를 실행한다.
  - pyright를 실행할 수 없는 노드에서는 설정이 없어도 mypy를 실행한다.

### Python 규칙 팩

| 규칙 팩 | 선택(`rule_pack.selection`) |
|---|---|
| `codeye-python-ruff` v1 | `--isolated --no-respect-gitignore --select E711,E712,E713,E714,E721,E722,E9,F,B,BLE,PLE,ASYNC --ignore B905,B911,B912 --unfixable ALL`. 비교·bare except·IO/구문, pyflakes, bugbear, blind except, pylint 오류, async. 스타일 규칙과 S(flake8-bandit)는 고르지 않음. B905·B911·B912는 `strict=` 명시 요구라 제외 |
| `codeye-python-mypy` v1 | `--config-file= --no-site-packages --explicit-package-bases --follow-imports=silent --check-untyped-defs --no-native-parser --disable-error-code=await-not-async --disable-error-code=name-defined --disable-error-code=no-redef --disable-error-code=str-format`. `--no-native-parser`는 비 ASCII 줄에서 native parser의 열이 틀려서 |
| `codeye-python-pyright` v1 | `config=codeye-managed typeCheckingMode=standard`, `reportAssertAlwaysTrue`·`reportRedeclaration`·`reportUndefinedVariable`·`reportUnsupportedDunderAll`·`reportUnusedExpression`을 `none` |
| `codeye-python-bandit` v1 | `--ini=codeye-managed --skip B101,B105,B106,B107,B613`. B101 assert는 pytest assert마다 나옴, B105~B107은 메시지에 값 자체가 들어감(비밀값은 gitleaks가 다룸), B613은 ruff PLE2502와 같은 구성 |

**타입 없는 함수만의 결과(`mypy.check.typed`).** mypy 선택의 `--check-untyped-defs`는 저장소의 mypy가 보통 검사하지 않는 타입 없는 함수 본문도 검사한다([A177](../decisions/reports.md#보고서)).

- 작업에 `tool_options`가 있고 저장소의 mypy 설정이 어딘가에서 그 본문을 검사하지 않으면, 오류가 있는 마지막 검사 뒤에 같은 인자에서 `--check-untyped-defs`만 뺀 실행을 한 번 더 한다.
- 이 실행에 없는 결과는 관찰에 `extra_option: "check_untyped_defs"`를 적는다. 보고서는 그 모듈의 저장소 설정이 `check_untyped_defs`를 켜지 않았으면 이 결과를 참고 "추가 검사"로 접는다.
- 이 실행은 작업의 남은 시간을 나눠 쓴다. 마지막 검사가 걸린 시간의 두 배와 5초가 남았을 때만 시작한다.
- 성공한 작업의 실행은 모두 깨끗이 끝나야 한다. 그래서 시간 초과·잘린 출력·정리 불확실로 끝나면 다른 실행처럼 작업이 그 상태로 끝난다.
- 오류 코드로 끝나면 아무것도 표시하지 않고 작업은 그대로다.
- 옵션을 뺀 실행은 옵션을 켠 실행에 없는 결과를 내지 않았다(mypy 2.4.1, 다섯 프로젝트).

### Python 엔진 중복

ruff가 기준이므로 같은 구성을 보는 타입 검사기 쪽 검사를 껐다.

| ruff 규칙 | mypy | pyright | 처리 |
|---|---|---|---|
| F821 정의되지 않은 이름 | `name-defined` | `reportUndefinedVariable` | 두 검사기에서 끔 |
| F811 재정의 | `no-redef` | `reportRedeclaration` | 두 검사기에서 끔 |
| F507/F524 `%`·`format` 인자 | `str-format` | 없음 | mypy에서 끔 |
| PLE1142 async 밖 `await` | `await-not-async` | 규칙 없는 구문 오류 | mypy에서 끔. pyright는 그대로 |
| F631 tuple assert | `misc` | `reportAssertAlwaysTrue` | pyright에서 끔. mypy `misc`는 다른 검사도 담아 끌 수 없어 두 관찰이 남음 |
| B015 쓸모없는 비교 | 없음 | `reportUnusedExpression` | pyright에서 끔 |
| PLE0604 `__all__`의 비문자열 | `list-item` | `reportUnsupportedDunderAll` | pyright에서 끔 |
| PLE2502 양방향 제어 문자 | 없음 | 없음 | bandit B613을 끔 |

ruff S 규칙은 bandit 검사를 다시 구현한 것이라 고르지 않는다. E722/BLE001과 bandit B110/B112는 같은 줄에 나오지만 다른 검사라 둘 다 둔다.

### Python 소스 안 억제

| 계열 | 처리 |
|---|---|
| ruff `# noqa: X`, bare `# noqa`, `# ruff: noqa: X`, `# flake8: noqa`, `# ruff: ignore[X]`, `# ruff: disable[X]`/`enable` | `reported`. 억제 존중 실행과 `--ignore-noqa` 실행의 차이가 `suppressed=true` 관찰이고 원시 참조는 `--ignore-noqa` stdout |
| bandit `# nosec`, `# nosec B602`, import 줄 nosec | `reported`. 억제 존중 실행과 `--ignore-nosec` 실행의 차이 |
| mypy `# type: ignore[...]`, `# mypy: ignore-errors` | `honored`. 숨긴 오류를 보고할 방법이 없음 |
| pyright `# type: ignore`, `# pyright: ignore[rule]` | `honored` |

두 실행 차이는 (파일·규칙·위치·메시지) 다중집합으로 맞춘다. 억제 존중 실행에만 있는 진단이 있으면 `suppression_diff_inconsistent`로 실패한다.

### Python 입력 보호

- 도구가 보고한 파일이 작업 사본 밖으로 풀리면(절대 경로, `..`) 그 관찰과 tool error를 메시지째 버린다.
  - 개수만 `diagnostics_outside_workspace_dropped`로 남기고 처리 파일로 세지 않는다.
  - 원시 stdout artifact에는 도구가 낸 그대로 남는다. executor 경로 마스킹은 적용한다.
- 수집 stream에 소스 줄을 두지 않는다.
  - ruff는 fix edit에 원본 소스를 옮기므로 `--unfixable ALL`로 비운다.
  - bandit JSON은 `code`에 소스 줄을 담으므로 scratch 파일(`-o`)로만 쓴다. 관찰은 소스 줄이 없는 CSV stream에서 읽는다.
  - mypy `-O json`, pyright `--outputjson`에는 소스 줄이 없다.
  - pyright 메시지는 문자열 literal 타입을 값째 적으며 이 팩은 메시지를 가리지 않는다.
- ruff·bandit 대상은 `--` 뒤에 두고 `.`이 아니면 `./`를 붙인다. mypy `@` 파일 목록의 각 줄과 pyright stdin 목록도 `./`로 시작한다.

### import·stub 공백

- 검사기는 패키지를 설치하지 않는다.
  - 같은 attempt의 `deps.python` 기록이 쓸 수 있으면 그 트리를 읽는다([Python 의존성 받기](dependencies.md#python-의존성-받기)).
- 해결되지 않은 import는 결함이 아니라 범위 공백이다.
  - 두 검사기 모두 해결되지 않은 모듈을 `Any`로 다루지만 후속 오류가 없지는 않다.
  - 해결되지 않은 decorator가 만드는 생성자를 모르면 그 호출이 오류가 된다(attrs 클래스의 `call-arg`·`reportCallIssue`).
  - 후속 오류를 따로 거르지 않으므로 받기를 켜는 것이 해결책이다.
- 받은 트리가 없으면 타입 검사기 task에 `third_party_packages_not_installed`가 붙고, 있으면 `third_party_packages_prepared`(일부만 받았으면 `third_party_packages_partially_prepared`)다.
- 프로젝트 venv를 쓰는 방식은 저장소 코드 실행이라 두지 않는다.

| 도구 | 진단 | coverage 단위 | 제약 |
|---|---|---|---|
| mypy | `import-not-found` | `import_unresolved` | `imports_unresolved` |
| mypy | `import-untyped` | `stub_missing` | `type_stubs_missing` |
| pyright | `reportMissingImports` | `import_unresolved` | `imports_unresolved` |
| pyright | `reportMissingModuleSource` | `import_source_missing` | `import_sources_missing` |
| pyright | `reportMissingTypeStubs` | `stub_missing` | `type_stubs_missing` |

### Python 결과 판정

| 도구 | exit | 판정 |
|---|---|---|
| ruff | 0 + 레코드 없음 / 1 + 레코드 | 성공. 처리 파일은 `ruff.files` 실행의 `--show-files` 목록 |
| ruff | 0·1이 레코드와 어긋남 / 2 | `exit_status_mismatch` / `ruff_failed` |
| mypy | 0 + 오류 없음 / 1 + 오류(blocking 없음) | 성공. 처리 파일은 `--lineprecision-report`의 모듈과 계획 파일 대조 |
| mypy | 2 + 구문 오류 | 그 파일을 빼고 다시 실행(`mypy.check.r01`…, 최대 32회). 다시 실행할 수 없으면 `source_syntax_errors`, 제한시간이 다하면 `timed_out`(`mypy_reruns_time_limit_reached`) |
| mypy | 2 + 나눈 뒤에도 남은 `Duplicate module named` | 뒤 파일을 빼고 그 묶음을 다시 실행(최대 4회, [mypy 같은 이름 모듈](#mypy-같은-이름-모듈)) |
| mypy | 2 그 밖 | `mypy_failed` |
| pyright | 0·1이 summary 오류 수와 맞음 | 성공. `filesAnalyzed`가 계획 파일 수와 같을 때만 처리 파일 인정 |
| pyright | 2·3·4 | `pyright_failed` |
| bandit | 두 실행 모두 0 + 결과 없음 / 1 + 결과 | 성공. 처리 파일은 scratch JSON `metrics`에서 `errors` 파일을 뺀 `.py` |
| bandit | 결과와 어긋남 / 2 | `exit_status_mismatch` / `bandit_failed` |

- 구문 오류가 난 파일은 `syntax_error` 단위로 세고 처리 파일에서 빼며 제약 `unparsable_files_not_analyzed`를 남긴다. 나머지 파일의 결과로 작업은 성공한다.
  - 구문 오류는 ruff `invalid-syntax`·`E999`·`E902`, mypy `syntax`, pyright 규칙 없는 오류, bandit `errors` 항목이다.
  - 위치가 있는 구문 오류는 파일마다 첫 하나가 관찰이다. ruff·mypy는 그 규칙, pyright는 `syntax`다. 줄 끝을 넘는 열은 줄 끝으로 맞춘다.
  - bandit은 위치를 주지 않아 관찰이 없다.
  - 네 도구 모두 그 파일 이름을 대상 속성 `unparsable_files`에 적는다. 정렬하고 쉼표로 구분하며, 256바이트를 넘는 나머지는 `+N more`다.
- mypy는 첫 구문 오류에서 멈추므로(exit 2, 레코드 하나) 보고된 파일을 목록에서 빼고 다시 실행한다.
  - 첫 실행과 재실행은 작업 제한시간 하나를 나눠 쓰며 재실행은 남은 시간만 받는다.
  - 남은 시간이 없으면 재실행을 시작하지 않고 찾은 구문 오류를 남긴 채 `timed_out`이다.
  - 재실행은 빠진 파일의 모듈을 scratch 설정의 모듈 절(`follow_imports = skip`)로 건너뛴다.
    - 남은 파일이 그 모듈을 import하면 mypy가 같은 구문 오류에서 다시 멈추기 때문이다.
  - mypy는 멈추지 않는 type comment 오류에도 코드 `syntax`를 준다. 2.4.1에서 `Type signature has too few parameters`는 exit 1이고 모든 파일을 검사한다. exit 1인 실행의 `syntax` 레코드는 처리한 파일의 보통 관찰이고, 그 파일은 구문 오류 파일로 세지 않는다.
  - 멈춘 실행(exit 2)에서는 멈춘 파일에 `syntax`가 아닌 레코드가 함께 나올 수 있다(같은 파일의 `Function has duplicate type signatures`). 그 레코드는 건너뛰고 파일의 첫 구문 오류만 관찰로 남긴다. 멈춘 파일이 아닌 파일의 레코드가 섞이면 `output_unparsed`다.
- 구문 오류에서 멈추는 실행은 빠르므로(파일 세 개에서 첫 실행과 재실행 두 번이 약 1초) 미리 다른 parser로 거르지 않는다.
  - 그래서 구문 오류 파일이 32개를 넘으면 작업은 `source_syntax_errors`로 실패한다.
  - 다른 parser의 문법 판정이 mypy 대상 버전의 판정과 다를 수 있기 때문이다.
- 스텁이 옆에 있는 소스(`x.py`와 같은 디렉터리의 `x.pyi`)는 mypy에 스텁만 준다.
  - 둘은 같은 모듈이라 함께 주면 mypy가 `Duplicate module named`로 멈추고 아무것도 검사하지 않는다. 2.4.1에서 exit 2다.
  - 스텁만 주면 mypy는 스텁을 검사하고 그 모듈의 import를 스텁으로 푼다. 설치된 패키지에서와 같다.
  - 빠진 소스는 제약 `stub_shadowed_sources_not_type_checked`와 대상 속성 `stub_shadowed_files`에 남고, 처리하지 않은 계획 파일로도 센다.
  - ruff·bandit·pyright는 그 소스를 그대로 분석한다.
- 계획했지만 도구가 처리 목록에 넣지 않은 파일은 `files_unlisted`·`not_analyzed`와 `planned_files_not_processed`로 남는다. ruff 기본 제외(`build`, `dist` 등)에 걸린 계획 파일도 여기에 든다.
- 열은 ruff code point, pyright 0부터의 UTF-16, mypy(`--no-native-parser`)·bandit UTF-8 바이트이며 모두 byte 열로 바꾼다.
- bandit `issue_severity`는 `raw_severity`로만 남는다.
- `issue_confidence`는 작업 표지(`tool_settings`)가 있을 때만 관찰의 `raw_confidence`로 남는다. 결과 manifest는 엄격히 해석하므로 표지 없는 작업에는 쓰지 않는다.
- 보고서는 생성기 36부터 이 값을 표시 등급에만 읽어 확신도 `LOW`인 결과를 참고(`tool_low_severity`)로 접는다([기본 목록과 참고](../REPORT.md#기본-목록과-참고)).

### mypy 같은 이름 모듈

mypy는 받은 파일마다 모듈 이름을 정한다. 두 파일의 이름이 같으면 아무것도 검사하지 않고 멈춘다. 위치 없는 레코드 하나(`Duplicate module named "corpus" (also at "my-app/corpus.py")`)와 exit 2다. 레코드의 파일은 목록에서 뒤에 있는 파일이고, 메시지는 앞의 파일을 적는다. 이 팩의 플래그(`--explicit-package-bases`, 기본으로 켜진 namespace package)에서 이름은 다음처럼 정해진다. 이 규칙은 mypy 2.4.1과 그 소스(`find_sources.py`의 `crawl_up`)를 따른다.

- 기준 디렉터리는 모듈 디렉터리(작업 디렉터리)이고, src 배치면 `src`(MYPYPATH)도 기준이다. 파일의 디렉터리에서 위로 올라가다 기준 디렉터리에서 멈춘다.
- `__init__.py`나 `__init__.pyi`가 있는 디렉터리는 이름에 들어간다. 그 디렉터리 이름이 식별자가 아니면 mypy가 `... is not a valid Python package name`으로 멈춘다. 이것은 같은 이름 문제가 아니어서 `mypy_failed`다.
- `__init__`이 없는 디렉터리는 위쪽이 기준 디렉터리나 패키지에 닿을 때만 이름에 들어간다. 이름이 식별자가 아닌 디렉터리(`my-app`, `2024`, `v1.0`, 공백이 든 이름)에서 멈추고 그 위는 버린다. 디렉터리 이름 끝의 `-stubs`는 뺀다.

| 파일 | 모듈 이름 |
|---|---|
| `a/utils.py`, `b/utils.py` | `a.utils`, `b.utils`(다름) |
| `my-app/corpus.py`, `other-tool/corpus.py` | 둘 다 `corpus` |
| `2024/main.py`, `main.py` | 둘 다 `main` |
| `my-app/plain/mod2.py` | `mod2` |
| `my-app/pkg/mod.py`(`my-app/pkg/__init__.py` 있음) | `pkg.mod` |
| `foo/x.py`, `foo-stubs/x.pyi` | 둘 다 `foo.x` |
| src 배치의 `src/pkg/__init__.py`, 루트의 `pkg/__init__.py` | 둘 다 `pkg` |

그래서 흔한 경우는 패키지 이름이 될 수 없는 형제 디렉터리에 `main.py`, `utils.py`, `conftest.py`, `setup.py`, `manage.py`가 하나씩 있는 저장소다.

**나눠 실행하기.**

- 실행 전에 같은 규칙으로 파일마다 모듈 이름과 기준 디렉터리를 계산한다. `__init__` 파일은 계획 파일이 아니라 작업 사본에 있는 파일(스냅샷의 포함 파일)에서 찾는다.
- 이름이 겹치지 않으면 한 번 실행한다.
- 이름이 겹치면 파일을 묶음으로 나눠 묶음마다 mypy를 한 번 실행한다.
  - 같은 기준 디렉터리의 파일은 한 단위로 같은 묶음에 둔다. 모듈 디렉터리의 단위가 먼저이고 나머지는 경로 순이다. 한 단위에 같은 이름이 둘 있으면(`foo/x.py`와 `foo-stubs/x.pyi`) 첫째들과 둘째들로 나눈다.
  - 단위는 그 이름을 하나도 갖지 않은 첫 묶음에 들어가고, 그런 묶음이 없으면 새 묶음을 연다. 묶음 안의 파일은 경로 순이다. 같은 입력은 같은 묶음과 같은 실행 순서를 낸다. 단위들이 서로 다른 이름으로 겹치면 가장 적은 묶음 수보다 많을 수 있다.
  - 묶음은 16개까지다. 번호 붙은 예제 디렉터리마다 `main.py`가 있는 저장소를 덮는다. 작은 묶음 하나의 실행은 공유 캐시로 약 0.75초 걸린다.
  - 모든 실행이 작업의 제한시간 하나를 나눠 쓴다. 넘는 단위의 파일은 검사하지 않는다.
  - 첫 묶음의 실행 이름은 나누지 않을 때와 같다(`mypy.check`, 재실행 `mypy.check.r01`, 타입 지정 실행 `mypy.check.typed`). 둘째 묶음부터 `mypy.check.g02`, `mypy.check.g02.r01`, `mypy.check.g02.typed`다. 플래그, 캐시, 출력 한도가 같고 line precision 보고만 묶음마다 따로 둔다.
  - 관찰은 묶음 순서로, 묶음 안에서는 실행 순서와 도구 출력 순서로 합친다. 처리 파일은 각 묶음의 마지막 실행이 낸 line precision 보고에 그 묶음 파일의 모듈 이름이 있을 때만 센다.
- 이 이름 계산은 처리 파일 대조에도 쓴다. 그래서 식별자가 아닌 디렉터리 안의 파일도 mypy가 검사했으면 처리 파일로 센다.

**import 해석.**

- 한 실행 안에서 import는 그 실행에 준 같은 이름의 파일로 풀린다.
  - 같은 디렉터리의 파일을 함께 두므로 `tool-b/run.py`의 `import corpus`는 `tool-b/corpus.py`로 풀린다. Python이 스크립트의 디렉터리를 경로 맨 앞에 두는 것과 같다.
  - 파일 하나씩 나누면 `other-tool/run.py`가 `my-app/corpus.py`를 읽어 없는 속성 오류(`attr-defined`)를 낸다.
- 그 실행에 같은 이름의 파일이 없으면 그 실행의 검색 경로(MYPYPATH, 그 실행 파일들의 기준 디렉터리)에서 찾는다. 다른 묶음에만 있는 이름은 찾지 못해 `import-not-found`(범위 공백)가 될 수 있다. 따라 읽은 모듈(`--follow-imports=silent`)의 오류는 보고되지 않고 line precision 보고에도 없다.
- 그래서 이런 저장소의 진단은 어느 파일과 함께 실행했는지에 달릴 수 있다. 나눠 실행한 작업에는 제약 `mypy_same_name_modules_split_runs`가 붙는다.
- 공유 캐시는 같은 이름의 다른 파일을 섞지 않는다. 두 묶음을 공유 캐시와 빈 캐시로 돌린 출력이 같다.
- 중첩 모듈(작업 디렉터리가 `sub`)에서도 같다. `sub/my-app`과 `sub/other-tool`의 `corpus.py`·`run.py`가 두 실행으로 검사되고 각 `run.py`가 자기 디렉터리의 `corpus`를 읽는다.

**실패와 남는 공백.**

- 구문 오류 재실행은 묶음마다 하고, 재실행 32회 한도는 작업 전체에 하나다. 빠진 파일의 모듈은 뒤 묶음에서도 건너뛴다. 다른 묶음의 파일이 import로 그 파일을 찾을 수 있기 때문이다. 뒤 묶음의 목록에 같은 이름의 파일이 있으면 그 파일은 그대로 검사되고 import도 그 파일로 풀린다. 예: `tool-a/corpus.py`가 구문 오류이면 `tool-b/corpus.py`의 오류가 보고된다.
- 다른 묶음의 계획 파일에서 멈추면 그 모듈을 건너뛰고 다시 실행한다. 빼거나 건너뛸 것이 새로 없는데 같은 곳에서 멈추면 다시 실행하지 않고 `source_syntax_errors`로 끝낸다.
- 묶음이 둘 이상일 때 한 묶음의 파일이 모두 구문 오류면 그 묶음은 끝난 것이고, 작업은 나머지 묶음의 결과로 성공할 수 있다. 묶음이 하나뿐이면 `source_syntax_errors`다.
- 계산한 이름이 mypy와 달라 나눈 뒤에도 `Duplicate module named`가 나오면 그 묶음을 목록의 뒤 파일(레코드의 파일) 없이 다시 실행한다. 예를 들면 ASCII가 아닌 디렉터리 이름의 식별자 판정이 다를 때다. 레코드가 하나뿐이고 위치와 코드가 없으며 두 파일이 모두 그 실행의 목록에 있을 때만 그렇게 한다. 작업마다 4번까지이고, 그 밖이면 `mypy_failed`다.
- 검사하지 않은 파일(묶음 한도를 넘은 단위, 중복으로 뺀 파일)은 제약 `mypy_same_name_modules_not_type_checked`와 대상 속성 `same_name_files_not_type_checked`에 남는다. 처리하지 않은 계획 파일(`files_unlisted`, `not_analyzed`, `planned_files_not_processed`)로도 센다. ruff, bandit, pyright는 그 파일을 그대로 분석한다.
- 실행이 여럿이어도 실행마다 정리 확인을 기록하고 결과 규칙은 같다. 한 실행이 제한시간을 넘거나 정리가 확정되지 않거나 취소되면 그 뒤의 실행은 시작하지 않고, 작업은 그 실행의 결과(`timed_out`, `cleanup_uncertain`, `cancelled`)로 끝난다.
- 다음 묶음의 첫 실행 전에 제한시간이 다하면 작업은 `timed_out`이고 처리 파일을 주장하지 않는다. `mypy_reruns_time_limit_reached`는 구문 오류 재실행 전에 다했을 때만 붙는다.
- 타입 지정 실행([A177](../decisions/reports.md#보고서))은 모든 묶음의 검사가 끝난 뒤 묶음마다 한 번 돌고, 그 묶음의 관찰에만 표시를 단다.
- 결정은 [A194](../decisions/analyzers.md#분석기)다.

### Python import 계약

[Import Linter](https://import-linter.readthedocs.io/en/stable/index.html)는 루트의 `.importlinter`, `setup.cfg`, `pyproject.toml` 순으로 실제 선언을 찾는다.

- 번들된 계약 종류 `forbidden`, `layers`, `independence`, `protected`, `private_modules`, `acyclic_siblings`를 평가한다.
- 사용자 정의 계약과 외부 패키지를 포함하는 계약은 사유를 남긴다.
- 루트 또는 `src/` 아래의 최상위 Python 패키지에서만 그래프를 만든다. 한 분석에서 두 배치를 섞거나 점을 포함한 하위 패키지를 루트로 사용하지 않는다.

- 운영자가 설치한 Python 환경의 Import Linter가 스냅샷에서 확인한 소스만 복사한 임시 디렉터리를 읽는다.
- 사용자 설정을 프로그램으로 로드하지 않는다. Python 격리 모드, 사용자 소스 실행 감시, 캐시 끄기를 적용한다.
- 계약 결과가 첫 import 연결과 줄 번호를 제공하면 그 위치를 기록한다. 연결을 확인할 수 없는 위반도 도구 관찰로 남는다.
- 선언이 없거나 파일·폴더만 골라 전체 그래프를 볼 수 없는 실행에는 미실행 사유가 표시된다.

[분석기 계약](../../examples/analyzer-import-linter.yaml) · [관찰 예시](../../examples/observations-import-linter.json)
