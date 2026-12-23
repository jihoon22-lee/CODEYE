# 정적 분석기

정적 분석 도구를 언제 실행하고 그 결과를 보고서에 어떻게 옮기는지 정한다. 모든 도구가 함께 따르는 규칙은 이 문서에, 언어와 도구마다 다른 것은 아래 문서에 있다. 도구와 규칙은 [분석기 목록](#분석기-목록), 플래그는 [도구 설정](#도구-설정)에서 찾는다. 노드 설정은 [운영](OPERATIONS.md), 테스트 실행은 [실행](EXECUTION.md#기존-테스트-실행), 관찰 표시와 비교는 [보고서](REPORT.md)를 따른다.

- 구현 위치는 `internal/worker/analysis/` 아래다.
- 분석기가 사유·한계·단위 카운터로 내는 코드는 보고서에서 한국어 문구로 읽히므로, 새 코드는 [코드 문구 목록](../internal/report/reportui/code_labels_ko.json)에 문구를 더해야 한다. 없으면 시험이 실패한다([보고서](REPORT.md#한계-코드)).
- 공통 산출물은 [`analyzer_observations` schema](../schemas/analyzer-observations.schema.json), 도구별 실행 서술은 [`analyzer.schema.json`](../schemas/analyzer.schema.json)을 따르는 `examples/analyzer-*.yaml`, 실제 실행으로 얻은 envelope 예시는 `examples/observations-*.json`이다.

**이 문서**: [선정 원칙](#선정-원칙) · [분석기 목록](#분석기-목록) · [도구 설정](#도구-설정) · [어댑터 계약](#어댑터-계약) · [분석기 팩 계약](#분석기-팩-계약) · [문서 참조와 오류 반환 검사](#문서-참조와-오류-반환-검사)

| 문서 | 다루는 것 |
|---|---|
| [Go](analyzers/go.md) | [go vet, Staticcheck, 형식 비교](analyzers/go.md#go-팩) · [내부 패키지 의존 관계](analyzers/go.md#go-내부-패키지-의존-관계) |
| [C/C++](analyzers/c-cpp.md) | [cppcheck, clang-tidy, GCC 검사](analyzers/c-cpp.md#cc-팩) |
| [Python](analyzers/python.md) | [Ruff, Bandit, mypy와 pyright, import 규칙](analyzers/python.md#python-팩) |
| [JavaScript·TypeScript](analyzers/javascript.md) | [ESLint, tsc, 모듈 의존 규칙](analyzers/javascript.md#jsts-팩) |
| [Rust](analyzers/rust.md) | [cargo check, Clippy](analyzers/rust.md#rust-팩) |
| [Java](analyzers/java.md) | [PMD, SpotBugs](analyzers/java.md#java-팩) |
| [구조·중복·비밀값](analyzers/structure.md) | [함수의 복잡도, 겹치는 코드, 비밀값](analyzers/structure.md#구조중복과-비밀값-팩) |
| [Opengrep](analyzers/opengrep.md) | [여러 언어의 위험한 코드 패턴](analyzers/opengrep.md#opengrep-패턴taint-팩) |
| [의존성 준비](analyzers/dependencies.md) | [분석 전에 언어별 의존성을 받는 법](analyzers/dependencies.md#의존성-준비-1) |

## 선정 원칙

- 도구를 나열하지 않고 분석 관점의 빈틈을 채운다. 같은 검사기를 포함한 wrapper와 원본을 함께 실행하지 않는다.
- 도구가 진단한 사실과 실제 결함 여부를 분리한다. 도구 진단은 확인 전의 관찰이고, 심각도는 [기본 심각도](#기본-심각도) 표가 정한다.
- 모든 도구를 필수로 설치하지 않는다. 생태계마다 기준 분석기 하나만 판정 필수이고 나머지는 추가 깊이다.
- parser와 종료 코드 해석은 실제로 실행한 도구 버전에 고정한다. 그 범위 밖의 버전은 `version_tested=false`로 표시한다([확인한 도구 버전](#확인한-도구-버전)).
- 기본 정적 규칙은 동작·오류·보안·성능 위험을 우선한다. Go의 서식 비교는 독립 작업이다. 모든 규칙 일괄 활성화를 기본으로 삼지 않는다.
- 의존성 CVE 검사, 상용 분석 엔진, 자동 수정 적용은 하지 않는다. suggested fix는 개수만 센다.

## 분석기 목록

카탈로그(`builtin.catalog()`) 순서가 계획 순서다. 생태계마다 기준 분석기 다음에 추가 깊이 분석기를 둔다.

| 분석기 ID | task key | 필수 | 도구 플래그 | 저장소 코드 실행 | 규칙 팩 | 저장소 설정 / 소스 안 억제 |
|---|---|---|---|---|---|---|
| `go.vet` | `go-vet`, `go-vet.mNN` | 예 | `--go` | 아니오 | `codeye-go-vet-default` v1(합성) | `none` / `none` |
| `go.staticcheck` | `staticcheck`, `staticcheck.mNN` | 아니오 | `--staticcheck` (+`--go`) | 아니오 | `codeye-go-staticcheck` v2 | `overridden` / `reported` |
| `go.gofmt` | `gofmt` | 아니오 | `--go` 도구 체인에 함께 설치된 `gofmt` | 아니오 | `codeye-go-format` v1 | `none` / `none` |
| `go.errcheck` | `errcheck`, `errcheck.mNN` | 아니오 | `--errcheck` (+`--go`) | 아니오 | `codeye-go-errcheck` v1 | `none` / `none` |
| `cpp.cppcheck` | `cppcheck` | 예 | `--cppcheck` | 아니오 | `codeye-cpp-cppcheck` v2 | compile DB 모드 `honored`, 축소 모드 `none` / `disabled` |
| `cpp.clang_tidy` | `clang-tidy` | 아니오 | `--clang-tidy` | 아니오 | `codeye-cpp-clang-tidy` v1 | `honored` / `honored` |
| `cpp.gcc_analyzer` | `gcc-analyzer` | 아니오 | `--gcc` | 아니오 | `codeye-c-gcc-file-descriptors` v1 | `honored` / `honored` |
| `python.ruff` | `ruff`, `ruff.mNN` | 예 | `--ruff` | 아니오 | `codeye-python-ruff` v1 | `overridden` / `reported` |
| `python.mypy` | `mypy`, `mypy.mNN` | 아니오 | `--mypy` | 아니오 | `codeye-python-mypy` v1 | `overridden` / `honored` |
| `python.pyright` | `pyright`, `pyright.mNN` | 아니오 | `--pyright` + `--node` | 아니오 | `codeye-python-pyright` v1 | `overridden` / `honored` |
| `python.import_linter` | `import-linter` | 아니오 | `--import-linter` | 아니오 | `codeye-import-linter` v1 | `honored` / `none` |
| `python.bandit` | `bandit`, `bandit.mNN` | 아니오 | `--bandit` | 아니오 | `codeye-python-bandit` v1 | `overridden` / `reported` |
| `javascript.eslint` | `eslint`, `eslint.mNN` | 예 | `--eslint` + `--node` | 아니오 | `codeye-js-eslint` v3 | `overridden` / `disabled` |
| `javascript.tsc` | `tsc`, `tsc.mNN` | 아니오 | `--tsc` + `--node` | 아니오 | `codeye-ts-tsc` v1 | `honored` / `honored` |
| `javascript.dependency_cruiser` | `dependency-cruiser` | 아니오 | `--dependency-cruiser` + `--node` | 아니오 | `codeye-dependency-cruiser` v1 | JSON 규칙 `honored` / `none` |
| `javascript.eslint_typed` | `eslint-typed`, `eslint-typed.mNN` | 아니오 | `--eslint` + `--node` | 아니오 | `codeye-ts-eslint-typed` v1 또는 `codeye-js-eslint-rejection-types` v1 | TS `honored`, JS `overridden` / `disabled` |
| `rust.cargocheck` | `cargo-check`, `cargo-check.mNN` | 예 | `--cargo` | **예** | `codeye-rust-cargo-check` v1 | `honored` / `honored` |
| `rust.clippy` | `clippy`, `clippy.mNN` | 아니오 | `--clippy` (+`--cargo`) | **예** | `codeye-rust-clippy` v1 | `honored` / `honored` |
| `rust.rustdoc` | `cargo-doc`, `cargo-doc.mNN` | 아니오 | `--cargo`, 같은 도구 체인의 rustdoc | **예** | `codeye-rust-doc` v1 | `honored` / `honored` |
| `java.pmd` | `pmd`, `pmd.mNN` | 예 | `--pmd` + `--java` | 아니오 | `codeye-java-pmd` v1 | `overridden` / `honored` |
| `java.spotbugs` | `spotbugs`, `spotbugs.mNN` | 아니오 | `--spotbugs` + `--java`(같은 JDK의 javac) | 아니오 | `codeye-java-spotbugs` v1 | `overridden` / `honored` |
| `any.lizard` | `lizard` | 아니오 | `--lizard` | 아니오 | `codeye-structure-lizard` v2 | `overridden` / `honored` |
| `any.jscpd` | `jscpd` | 아니오 | `--jscpd` + `--node` | 아니오 | `codeye-duplication-jscpd` v2 | `overridden` / `honored` |
| `any.gitleaks` | `gitleaks` | 아니오 | `--gitleaks` | 아니오 | `codeye-secrets-gitleaks` v1 | `honored` / `disabled` |
| `any.opengrep` | `opengrep` | 아니오 | `--opengrep` | 아니오 | `codeye-taint` v2 | `overridden` / `reported` |

- go vet의 규칙 팩은 관찰 문서에 들어 있지 않고 보고서 decoder와 비교가 합성한다([규칙 문맥과 소스 안 억제](#규칙-문맥과-소스-안-억제)).
- 모듈 단위 분석기는 루트 모듈의 key에 이름만 쓰고 나머지 모듈은 경로 정렬 순서로 `.m01`부터 붙인다.
- Go·Python·Rust·JS/TS의 모듈 단위 검사기는 범위에 맞는 모듈을 기존 경로 순서로 최대 64개까지 실행 대상으로 삼는다.
  - 초과분은 검사기마다 `<이름>.omitted` 작업 하나에 묶는다.
  - 이 작업은 도구 실행 없이 `unsupported`와 `analyzer_module_limit_exceeded`를 기록한다.
  - 관찰 문서의 `coverage.omitted_modules`에 빠진 상대 경로를 모두 싣고, 단위는 `module`, 미분석 수는 `units.not_analyzed`, 처리한 경로는 빈 배열이다.
  - 누락 목록은 필수 작업 수에 포함하지 않는다.
- JS/TS는 범위에 소스가 있는 모듈의 공통 순서에서 먼저 64개를 고르고 그 안에서 각 검사기의 적용 조건을 확인한다.
  - 뒤쪽 모듈 중 그 검사기가 다룰 대상은 미분석 목록에 남는다.
  - 설치할 디렉터리도 같은 모듈 순서에서 정한다.
- 무엇이 모듈인지는 팩별 절이 정한다.
- C/C++과 `any` 분석기는 작업 하나다.

## 도구 설정

### 에이전트 플래그

도구 경로는 노드 운영자와 서비스 관리자만 정한다. run 요청, 프로젝트 설정, 스냅샷, 대상 저장소 설정은 도구 경로를 바꾸지 못한다. 저장소 코드를 실행할지는 [저장소 코드 실행 허가](#저장소-코드-실행-허가)가 정한다.

| 플래그 | 값 | 쓰는 분석기 |
|---|---|---|
| `--go /abs/go` | Go toolchain의 `go` | go vet, Staticcheck(`go list`), 같은 경로에 설치된 gofmt, env.discover |
| `--go-mod-cache DIR` | 운영자가 준비한 오프라인 모듈 캐시(읽기 전용 보호 경로). 없으면 빈 scratch 캐시 | go vet, Staticcheck |
| `--go-build-cache=false`, `--go-build-cache-max-bytes N` | 프로젝트별 Go 빌드 캐시를 끄거나 상한을 정한다([Go 빌드 캐시](analyzers/go.md#go-빌드-캐시)) | go vet, Staticcheck, errcheck |
| `--node /abs/node` | 공유 node toolchain | pyright, ESLint, tsc, jscpd, env.discover |
| `--staticcheck /abs/staticcheck` | 실행 파일 | Staticcheck |
| `--errcheck /abs/errcheck` | 실행 파일(`go list`는 `--go`를 쓴다) | errcheck |
| `--cppcheck /abs/cppcheck`, `--clang-tidy /abs/clang-tidy`, `--gcc /abs/gcc` | 실행 파일(symlink는 해석한 실제 일반 파일을 검사) | cppcheck, clang-tidy, GCC C 파일 디스크립터 검사 |
| `--ruff /abs/ruff` | 단일 바이너리 | ruff |
| `--mypy /abs/mypy`, `--bandit /abs/bandit` | 운영자 venv의 스크립트. 첫 줄은 절대 경로 `#!` interpreter여야 하고 `#!/usr/bin/env`는 거부 | mypy, bandit |
| `--pyright /abs/node_modules/pyright/index.js` | JS 진입 스크립트 | pyright |
| `--python-both-type-checkers` | mypy와 pyright를 둘 다 실행하겠다는 명시 선택 | mypy, pyright |
| `--import-linter /abs/<venv>/bin/lint-imports`, `--dependency-cruiser /abs/node_modules/dependency-cruiser/bin/dependency-cruiser.mjs` | 모듈 의존 규칙 도구([Python import 계약](analyzers/python.md#python-import-계약), [JS/TS 모듈 의존 규칙](analyzers/javascript.md#jsts-모듈-의존-규칙)). dependency-cruiser는 JS 진입 스크립트이고 `--node`가 있어야 함 | Import Linter, dependency-cruiser |
| `--java-classpath-catalog PATH` | SpotBugs 정적 컴파일에 쓸 JAR 목록([Java 로컬 클래스패스](analyzers/java.md#java-로컬-클래스패스)) | SpotBugs |
| `--advertise-without-baseline` | 기준 분석기가 하나도 쓸 수 없어도 분석 capability를 광고. 기본은 광고하지 않음([광고 규칙](#빌트인-카탈로그와-capability-광고)) | 모든 분석기 |
| `--eslint /abs/node_modules/eslint/bin/eslint.js` | JS 진입 스크립트. 같은 도구 `node_modules`에 `@eslint/js`·`typescript-eslint`가 있어야 함 | ESLint 기준·type-aware |
| `--tsc /abs/node_modules/typescript/bin/tsc` | JS 진입 스크립트 | tsc |
| `--cargo /abs/<toolchain>/bin/cargo` | toolchain의 실제 cargo(rustup proxy 거부) | cargo check, `deps.rust` |
| `--java /abs/jdk/bin/java` | 운영자가 설치한 JDK의 Java 실행 파일 | Java 환경 관측, PMD, SpotBugs |
| `--pmd /abs/pmd/lib/pmd-cli-*.jar` | PMD 공식 배포의 CLI JAR. 같은 배포판의 lib와 conf를 함께 둔다 | PMD |
| `--spotbugs /abs/spotbugs/lib/spotbugs.jar` | SpotBugs 공식 배포의 JAR. 같은 lib 디렉터리의 의존 JAR도 함께 둔다 | SpotBugs |
| `--clippy /abs/<toolchain>/bin/cargo-clippy` | cargo와 같은 디렉터리의 `cargo-clippy` | clippy |
| `--lizard /abs/lizard` | 설치된 실행 파일 | lizard |
| `--jscpd /abs/node_modules/jscpd/run-jscpd.js` | JS 진입 스크립트(`node_modules/.bin` shim 거부) | jscpd |
| `--gitleaks /abs/gitleaks` | 실행 파일 | gitleaks |
| `--opengrep /abs/opengrep` | Opengrep 릴리스의 단일 실행 파일([설치](analyzers/opengrep.md#opengrep-설치)) | 패턴 taint 규칙 |
| `--npm /abs/node_modules/npm/bin/npm-cli.js`, `--pnpm /abs/node_modules/pnpm/bin/pnpm.cjs`, `--yarn /abs/node_modules/yarn/bin/yarn.js` | JS 진입 스크립트. `--node`가 있어야 함. 분석기가 아니라 받는 도구다 | `deps.javascript` |
| `--toolchain-path PATH` | 절대 디렉터리 목록, 기본 `/usr/bin:/bin`. 분석기는 보조 프로그램 조회에만 쓴다(Rust 링커 `cc`) | cargo check, clippy |
| `--repo-code-source-root ID` (반복) | 저장소 코드 실행 허가. 같은 agent의 `--source-root ID=...`가 있어야 함 | 저장소 코드를 실행하는 작업 |
| `--dependency-fetch` | 의존성 받기 운영자 스위치. 기본 꺼짐, `codeye up`의 에이전트는 켬. 프로젝트 선택 `fetch_dependencies`도 켜져 있어야 함([의존성 준비](ARCHITECTURE.md#의존성-준비)) | `deps.*` |
| `--dependency-cache-dir DIR` | 받은 의존성의 공유 캐시. 기본 `<state-dir>/cache/deps`(`codeye up`은 `state_dir/cache/deps`를 준다) | `deps.*`, 받은 캐시를 읽는 분석기 |
| `--dependency-timeout D`, `--dependency-total-timeout D`, `--dependency-max-bytes N` | 모듈당 제한시간(10분), attempt 합계(20분), 내려받기 크기 상한(2 GiB) | `deps.*` |
| `--go-proxy`, `--go-sumdb`, `--go-private`, `--go-noproxy`, `--go-nosumdb` | Go 모듈 받기의 `GOPROXY`·`GOSUMDB`·`GOPRIVATE`·`GONOPROXY`·`GONOSUMDB`. 비우면 Go 기본값([Go 의존성 받기](analyzers/dependencies.md#go-의존성-받기)) | `deps.go` |
| `--npm-registry URL` | npm·pnpm·yarn이 쓸 레지스트리. 인증정보 없는 http(s) URL만. 비우면 npm은 `https://registry.npmjs.org/`, yarn은 `https://registry.yarnpkg.com`([JS/TS 의존성 받기](analyzers/dependencies.md#jsts-의존성-받기)) | `deps.javascript` |
| `--python /abs/python3` | pip을 가진(또는 uv가 설치할 대상인) Python interpreter. 3.11 이상이어야 `pyproject.toml`을 읽는다 | `deps.python`, 받은 패키지를 읽는 mypy |
| `--uv /abs/uv` | uv 실행 파일. 있으면 pip 대신 uv가 설치하고 `uv.lock`을 읽는다([Python 의존성 받기](analyzers/dependencies.md#python-의존성-받기)) | `deps.python` |
| `--pip-index-url URL` | Python 패키지 index(`--index-url`). 비우면 설치 도구 기본값(PyPI). 인증정보가 든 URL은 거부 | `deps.python` |
| `--maven-repository-url URL` | Java 의존성의 POM과 JAR를 받을 Maven 저장소. 인증정보 없는 http(s) URL만. 비우면 Maven Central(`https://repo.maven.apache.org/maven2`)([Java 의존성 받기](analyzers/dependencies.md#java-의존성-받기)) | `deps.java` |

- 도구 플래그는 분석기 카탈로그의 `builtin.ToolFlags()`와 `builtin.ToolchainFlags()`가 만든다.
- 플래그 이름은 Descriptor의 `Tool`이다. `--eslint` 하나가 두 분석기에 쓰인다.
- 모든 경로는 절대 경로다. PATH를 검색하지 않고, 내려받지 않으며, 다른 위치로 대체하지 않는다. 셸·`.cmd` shim은 받지 않는다.
- `--mypy`와 `--pyright`를 함께 주면서 `--python-both-type-checkers`가 없거나, 이 플래그만 있고 두 경로가 다 없으면 agent는 사용법 오류(exit 2)로 시작하지 않는다.
- agent는 다음 값을 worker hello로 넘긴다.
  - `go_executable`, `go_mod_cache`, `tool_path`.
  - `analyzer_tools`: 도구 이름 → 경로. 공유 toolchain은 예약 이름 `node`로 같은 맵에 들어간다.
  - `dependencies`: 스위치가 켜졌을 때만 넘긴다. 캐시 root, 예산, Go 받기 설정, 받는 도구 경로 `package_managers`, `pip_index_url`, `maven_repository_url`이 들어 있다.
- 이 빌드가 모르는 도구 이름은 `unknown_tool`로 보고하고 실행하지 않는다.

- 서비스 설정 파일(`config.json`)의 다음 키가 위 플래그가 된다.
  - `agent.go`, `agent.go_mod_cache`, `agent.toolchain_path`, `agent.python_both_type_checkers`.
  - `agent.tools`: 도구 플래그 이름 → 절대 경로. `node`도 들어간다.
  - `agent.dependencies`: `enabled`(기본 켜짐), `cache_dir`, `go_proxy`, `go_sumdb`, `go_private`, `go_noproxy`, `go_nosumdb`, `npm_registry`, `pip_index_url`, `maven_repository_url`, `timeout_seconds`, `total_timeout_seconds`, `max_download_bytes`.
- 패키지 관리자 `agent.tools.npm`·`pnpm`·`yarn`·`uv`·`python`은 같은 이름의 플래그다.
- 저장소 코드 실행은 `codeye up`의 에이전트에서 프로젝트별 선택이다(관리자가 아닌 사람이 시작한 run은 관리자 스위치 안에서). `source_roots[].repository_code`는 쓰이지 않는다(결정 A40). [예시](../examples/config.json)
- `agent.tools`에 모르는 이름이 있으면 설정 오류다.

### 도구 찾기

`codeye up`·`start`는 도구 경로를 손으로 적지 않아도 된다. 시작할 때마다 `internal/toolfind`가 이 머신의 도구를 찾고, 위 플래그가 될 값을 정한다. `codeye tools`가 같은 탐색을 하고 표로 보여 준다([운영](OPERATIONS.md#codeye-tools)). 서버·노드 에이전트를 직접 띄울 때는 탐색이 없고 위 플래그만 쓴다.

로컬 워커가 사용할 Python, JDK, Go, Cargo, Node.js는 관리 화면에서 지정할 수 있다. 실행 파일이나 설치 디렉터리를 저장하면 다음 분석에서 그 도구를 사용한다. 분석기 자체의 실행 파일은 기존 설정 키로 지정한다. [언어 도구 경로](GUIDE.md#언어-도구-경로)

**찾는 대상.**

- go, git, node, java, OpenCode.
- 이 빌드의 분석기 도구 전부: staticcheck, errcheck, gitleaks, ruff, mypy, pyright, bandit, lizard, cppcheck, clang-tidy, gcc, eslint, tsc, jscpd, opengrep, cargo, clippy, pmd, spotbugs, import-linter, dependency-cruiser.
- 의존성을 받는 패키지 관리자: npm, pnpm, yarn, uv, python.

결과의 `name`은 에이전트 플래그 이름이며 `agent.tools.<name>`과 같다. go는 `agent.go`, git은 `agent.git`, OpenCode는 `agent.model.opencode`다.

**찾는 위치.** 순서대로 사용자의 `PATH`, `~/.local/bin`, `~/go/bin`, `/usr/local/go/bin`과 시스템 디렉터리, `~/.opencode/bin`, CODEYE 도구 접두사 `~/.local/share/codeye-tools/{bin,cpp/bin,go/bin}`이다. 모양이 정해진 도구는 다음처럼 찾는다.

| 도구 | 찾는 방법 |
|---|---|
| pyright, eslint, tsc, jscpd | node가 읽을 진입 스크립트 파일(`pyright/index.js`, `eslint/bin/eslint.js`, `typescript/bin/tsc`, `jscpd/run-jscpd.js`)을 `node_modules` 디렉터리에서 찾는다. 디렉터리는 `~/.local/share/codeye-tools/node/node_modules`, `~/.local/share/codeye-tools/node_modules`, 찾은 node의 `<prefix>/lib/node_modules`, `~/.npm-global/lib/node_modules`, 시스템 `node_modules`다. `PATH`의 npm shim은 가리키는 진입 스크립트로 풀어서 쓴다. shim 자체는 쓰지 않는다. eslint는 같은 `node_modules`에 `@eslint/js`·`typescript-eslint`·`typescript`가 있어야 한다. |
| npm, pnpm, yarn | 위 JS 도구와 같은 `node_modules` 디렉터리에서 `npm/bin/npm-cli.js`(node 설치에 함께 온다), `pnpm/bin/pnpm.cjs`, `yarn/bin/yarn.js`를 찾는다. corepack shim과 `.cmd`·셸 shim은 쓰지 않는다. 검증은 `<node> <script> --version`이다. |
| Java, PMD, SpotBugs | Java는 설치 설정 또는 PATH·JAVA_HOME의 실행 파일을 확인한다. PMD와 SpotBugs는 설정한 JAR 또는 PATH의 배포 launcher에서 찾은 같은 설치의 JAR를 검사한다. |
| cargo, clippy | `~/.rustup/settings.toml`의 `default_toolchain`, 이어서 나머지 toolchain의 `toolchains/<이름>/bin/cargo`. clippy는 선택한 cargo와 같은 디렉터리의 `cargo-clippy`만 쓴다. `~/.cargo/bin`의 rustup proxy는 [거부 규칙](analyzers/rust.md#도구와-rustup-proxy-거부)대로 쓰지 않는다. |
| mypy, bandit, lizard | 첫 줄이 절대 경로 interpreter인 스크립트여야 한다. `#!/usr/bin/env`인 후보는 다음 후보로 넘어간다. |
| go | 실행 파일이 GOROOT의 `bin/go`여야 한다. |
| uv, python | 실행 파일 `uv`와 `python3`(Windows `python`)을 같은 위치에서 찾는다. python은 3.8 이상이어야 하고 `python -I -m pip --version`이 pip을 보여야 한다. pip이 없는 interpreter는 uv를 찾았을 때만 쓴다(uv가 그 interpreter에 설치한다). 시험한 계열은 uv 0.12, Python 3.11 이상이다. |

**검증.** 후보마다 에이전트가 시작할 때 하는 것과 같은 검증을 한다. 그래서 `found`인 도구는 에이전트가 받아들이는 도구다.

- 분석기 도구: 분석기를 만들어 모양 규칙을 검사하고, `builtin.CheckTool`로 버전 probe를 실행한다.
- 패키지 관리자: 받기 task가 실행하는 방식대로 검증한다. npm·pnpm·yarn은 node와 진입 스크립트, uv·python은 버전과 pip이다.
- git과 OpenCode: `--version`만 실행한다.
- 한 도구의 후보가 여러 개면 버전이 시험한 계열([확인한 도구 버전](#확인한-도구-버전))인 첫 후보를 쓴다. 그런 후보가 없으면 쓸 수 있는 첫 후보를 쓴다.

| 상태 | 뜻 |
|---|---|
| `found` | 후보가 검증을 통과했다. 경로, 버전, 어디서 찾았는지(`source`), `version_tested`를 기록한다. 시험한 계열 밖이면 `version_tested=false`와 `notes=["tool_version_untested"]`를 남기고 그대로 쓴다. |
| `unusable` | 후보는 있으나 모두 검증에 실패했다(버전을 알아볼 수 없음, 모양 규칙 위반, 필요한 go·node·cargo 없음). `reason`과 `tried`에 이유가 남는다. |
| `not_found` | 후보가 없다. |

찾지 못한 도구와 쓸 수 없는 도구에는 `hint`(한 줄 추가 방법)가 붙는다. 예: ``cppcheck: not found - `micromamba install -p ~/.local/share/codeye-tools/cpp cppcheck` ... or set `agent.tools.cppcheck` ``.

**명시 설정이 우선한다.** `agent.go`, `agent.go_mod_cache`, `agent.tools.*`, `agent.model.opencode`에 적은 값은 탐색 결과로 바뀌지 않는다. 그 경로가 쓸 수 없으면 다른 후보로 바꾸지 않고 `unusable`(`source=config`)로 보이며 `codeye doctor`가 실패로 센다. `"agent": {"auto_detect": false}`이면 탐색하지 않고 명시 설정만 쓴다.

**함께 정하는 값.**

- **Go 모듈 캐시.** 찾은 go가 사용자의 실제 환경에서 내는 `go env GOMODCACHE`가 실제 디렉터리이면 `--go-mod-cache`로 넘긴다.
  - go vet은 `GOPROXY=off`로 실행하므로 의존성이 있는 모듈은 이 캐시가 있어야 분석된다.
  - 캐시는 저장 영역 상한의 `cache` 영역에 센다([운영](OPERATIONS.md#저장-영역과-상한)).
  - 명시한 `agent.go_mod_cache`가 있으면 그것이 우선한다.
  - 의존성 받기를 켜면 의존성은 받기 캐시에서 읽고, 이 캐시는 받기의 첫 출처가 된다([Go 의존성 받기](analyzers/dependencies.md#go-의존성-받기)).
- **Go 받기 설정.** 같은 go로 `go env -json GOPROXY GOSUMDB GOPRIVATE GONOPROXY GONOSUMDB`를 읽어 Go 기본값과 다른 값만 `tools.json`의 `go_settings`에 남기고, 설정 파일이 비워 둔 `agent.dependencies`의 Go 값을 채운다. 의존성 받기가 꺼져 있으면 채우지 않는다.
- **npm 레지스트리.** 찾은 npm으로 사용자의 실제 환경에서 `npm config get registry`를 읽어, npm 기본값과 다르고 인증정보가 없으면 `tools.json`의 `npm_registry`에 남기고 설정 파일이 비워 둔 `agent.dependencies.npm_registry`를 채운다. 인증정보가 든 값은 버린다(공개 레지스트리로 받는다).
- **설정 probe는 홈에 쓰지 않는다.** 위 세 probe는 사용자의 설정을 읽어야 하므로 사용자 환경으로 실행하지만, 쓰는 위치는 탐색의 임시 probe 디렉터리로 옮기고 끝나면 지운다.
  - npm은 명령마다 `~/.npm/_logs`에 debug log를, 캐시에 파일을 쓰고, go 명령은 `go env`에서도 사용자 설정 디렉터리에 telemetry counter를 쓴다.
  - 그래서 npm probe는 `HOME`, 캐시(`npm_config_cache`), 로그 디렉터리를 probe 디렉터리에 두고 `npm_config_logs_max=0`으로 로그 파일을 끈다.
  - 사용자 설정 파일은 `npm_config_userconfig`로 그대로 읽는다. 사용자가 정한 값이 있으면 그 값, 없으면 `~/.npmrc`다.
  - go probe는 `HOME`을 그대로 두고(기본 GOPATH·모듈 캐시가 그 아래다) `XDG_CONFIG_HOME`을 telemetry를 끈 probe 디렉터리로, `GOENV`를 사용자의 go env 파일(사용자가 정했으면 그 값)로 준다.
  - darwin·Windows는 go가 `XDG_CONFIG_HOME`을 읽지 않으므로 go probe의 환경은 바꾸지 않는다(TC-319).
- **Python 타입 검사기.** 결과 도구 집합에 mypy와 pyright가 모두 있으면 `--python-both-type-checkers`를 함께 준다([타입 검사기 선택](analyzers/python.md#타입-검사기-선택)). 하나만 있으면 주지 않는다. 에이전트의 검사는 그대로이며(둘 다 있으면서 플래그가 없거나 그 반대면 사용법 오류), `codeye up`은 값을 정할 때 그 규칙을 맞춘다.

결과는 `<state_dir>/tools.json`에 쓴다([schema](../schemas/tools.schema.json), [예시](../examples/tools.json)). 탐색 결과와 명시 설정을 합친 에이전트 인자는 `toolfind.Resolve`가 만든다. 명시 값이 있으면 그 값이, 없으면 `found` 도구의 경로가 쓰이며 쓸 수 없는 탐색 결과는 넘기지 않는다.

### 실행 제한값

| 분석기 | 실행당 제한시간 | stdout 상한 | stderr 상한 |
|---|---|---|---|
| go vet, Staticcheck | 15분 | 32 MiB | 4 MiB |
| errcheck | 15분 | 8 MiB | 1 MiB |
| gofmt | 작업 전체 2분 | 배치마다 32 KiB | 배치마다 64 KiB |
| cppcheck, clang-tidy | 30분 | 32 MiB | 32 MiB(cppcheck XML이 stderr로 나옴) |
| GCC | 단위당 45초, 작업 합계 5분 | 64 KiB | 2 MiB(JSON 진단) |
| ruff, mypy, pyright, bandit | 15분 | 32 MiB | 4 MiB |
| ESLint 기준·type-aware | 15분 | 64 MiB | 4 MiB |
| tsc | 15분 | 32 MiB | 4 MiB |
| cargo check, clippy | 30분 | 64 MiB | 4 MiB |
| lizard, jscpd, gitleaks | 15분 | 32 MiB | 4 MiB |
| Opengrep | scan당 15분(규칙 하나·파일 하나당 30초) | 32 MiB | 4 MiB |
| 시작 probe·탐색 probe·toolchain probe | 30초 | 64 KiB | |

### 확인한 도구 버전

아래 버전은 Linux x86-64에서 실제로 실행한 도구다. CI에는 Go toolchain에 든 go vet·gofmt 밖의 분석 도구가 없으며, 캡처한 실제 출력을 재생하는 시험이 같은 판정 경로를 검사한다([시험](TESTING.md)).

| 도구 | 확인한 버전 | `version_tested=true`인 범위 |
|---|---|---|
| go | go1.27.4 | `go1.27` |
| staticcheck | 2026.2.2 (0.8.2) | `2026.2` |
| errcheck | v1.30.0 | `v1.30.0`만 |
| cppcheck | 2.22.0 | `2.22` |
| clang-tidy | LLVM 23.1.5 | `23.1`(`23.1.5git` 같은 개발 빌드는 미인식) |
| GCC | Linux GCC 13.4.0, 15.2.0 | `13.4`, `15.2` |
| ruff | 0.16.3 | `0.16` |
| mypy | 2.4.1 | `2.4` |
| pyright | 1.1.414 | `1.1.414`만 |
| bandit | 1.9.4 | `1.9` |
| node | v24.18.0 | 버전 계열 검사 없음(형식만 검사) |
| eslint | 10.15.0 (@eslint/js 10.0.1, typescript-eslint 8.73.0) | `10.15`. plugin은 `plugin_version_untested`로 따로 표시 |
| typescript(tsc) | 6.0.3 | `6.0` |
| cargo, rustc | 1.99.1 | `1.99` |
| clippy | 0.1.99 | `0.1.99` |
| dependency-cruiser | 18.8.0 | `18.8` |
| Import Linter | 2.17 | `2.17` |
| PMD | 7.29.0 | `7.29` |
| SpotBugs | 4.10.5 | `4.10` |
| lizard | 1.26.1 | `1.26` |
| jscpd | 5.4.3 | `5.4` |
| gitleaks | 8.30.1 | `8.30` |
| Opengrep | 2.0.0 | `2.0` |

형식이 맞지만 범위 밖인 버전은 실행하고 `tool_version_untested`(rustc는 `rustc_version_untested`)와 `version_tested=false`를 남긴다. 버전 출력을 알아보지 못하면 도구를 코드에 실행하지 않는다(`tool_version_unrecognized`).

### 실제 도구 시험과 출력 캡처

- 실제 도구 시험(`TestReal*`)은 도구 경로 변수가 있을 때만 실행하고 없으면 건너뛴다.
- 같은 실행에 캡처 변수를 주면 고정 버전의 stdout·stderr·종료 코드를 패키지의 `testdata/`에 다시 쓴다. Rust는 dep-info도 쓴다. CI의 재생 시험(`TestReplay*`)이 그 바이트로 같은 판정 경로를 검사한다.
- 덤프 변수는 `examples/observations-*.json`을 만든 envelope를 꺼낸다.
- **fixture나 parser가 바라는 도구 버전을 바꾸면 다시 캡처한다.**
- 캡처는 노드 경로를 표지 `@MODULE@`, `@HOME@`, `$HOME`, `$SCRATCH`, `$TOOLCHAIN`으로 바꿔 저장한다. 노드 경로나 생성 비밀값이 든 출력은 쓰지 않는다.
- 변수 이름은 코드의 식별자 그대로다.

| 대상 | 도구 경로 변수 | 캡처·덤프 변수 | 시험 선택 |
|---|---|---|---|
| go vet | `CODEYE_TEST_GO`(없으면 테스트 바이너리의 `GOROOT/bin/go`) | `CODEYE_GOVET_TARGET`·`CODEYE_GOVET_OUT`·`CODEYE_GOVET_MODCACHE`·`CODEYE_GOVET_DUMP` | `./internal/worker/analysis/govet/` |
| gofmt | 테스트 바이너리의 `GOROOT/bin/gofmt` | `CODEYE_TEST_DUMP_GOFMT` | `-run TestReadOnlyGoFmtCoverage ./internal/worker/analysis/gofmtcheck/` |
| Staticcheck | `CODEYE_TEST_STATICCHECK`, 선택 `CODEYE_TEST_GOMODCACHE` | `CODEYE_STATICCHECK_CAPTURE`, `CODEYE_STATICCHECK_DUMP`, `CODEYE_STATICCHECK_REPORT_DUMP` | `-run TestRealStaticcheck ./internal/worker/analysis/staticcheck/` |
| C/C++ | `CODEYE_TEST_CPPCHECK`, `CODEYE_TEST_CLANG_TIDY` | `CODEYE_CPP_CAPTURE`, `CODEYE_CPP_DUMP`, `CODEYE_CPP_PRINT`(기대값 비교 대신 실제 결과 기록) | `-run TestRealFixtureCases ./internal/worker/analysis/cpp/`, 기대값 `fixtures/cpp/expected.json` |
| GCC C | `CODEYE_TEST_GCC` | `CODEYE_GCC_EXAMPLE_OUTPUT`(관찰 예시 기록) | `-run TestRealGCCAnalyzerFileDescriptorFlow ./internal/worker/analysis/cpp/` |
| Python | `CODEYE_TEST_RUFF`, `CODEYE_TEST_MYPY`, `CODEYE_TEST_BANDIT`, `CODEYE_TEST_PYRIGHT` + `CODEYE_TEST_NODE` | `CODEYE_PYTHON_CAPTURE`, `CODEYE_PYTHON_DUMP` | `-run TestReal ./internal/worker/analysis/python/`. bandit CSV는 CRLF이므로 `testdata/.gitattributes`가 줄바꿈 변환을 끈다 |
| JS/TS | `CODEYE_TEST_NODE`, `CODEYE_TEST_ESLINT`, `CODEYE_TEST_TSC` | `CODEYE_JSTS_CAPTURE`, `CODEYE_JSTS_DUMP` | `-run 'TestRealESLint\|TestRealEngine' ./internal/worker/analysis/eslint/`, `-run TestRealTsc ./internal/worker/analysis/tsc/` |
| Rust | `CODEYE_TEST_CARGO`, `CODEYE_TEST_CLIPPY`, 링커 시험은 `CODEYE_TEST_TOOLPATH`(`cc` 포함) | `CODEYE_RUST_CAPTURE`, `CODEYE_RUST_DUMP` | `./internal/worker/analysis/rustpack/` |
| lizard, jscpd, gitleaks | `CODEYE_TEST_LIZARD`, `CODEYE_TEST_JSCPD` + `CODEYE_TEST_NODE`, `CODEYE_TEST_GITLEAKS` | `CODEYE_STRUCTURE_CAPTURE`, `CODEYE_STRUCTURE_DUMP` | `-run TestReal ./internal/worker/analysis/{lizard,jscpd,gitleaks}/` |
| Opengrep | `CODEYE_TEST_OPENGREP`, 네트워크 추적은 `CODEYE_TEST_STRACE` | `CODEYE_OPENGREP_CAPTURE`(`testdata/fixtures.*`), `CODEYE_OPENGREP_EXAMPLE`(관찰 예시 기록) | `-run TestRealOpengrep ./internal/worker/analysis/opengrep/`, 기대값은 `fixtures/taint/`의 `expect:` 표지 |

시험 대상 소스는 저장소의 gofmt·vet·분석기가 보지 않도록 시험 코드 문자열이나 `fixtures/` 아래에 둔다. 비밀값 fixture는 시험 시점에 생성하고 저장소에는 실제와 비슷한 토큰을 두지 않는다. 시험 전체 구성은 [시험](TESTING.md)을 따른다.

## 어댑터 계약

### 실행 규칙

- 프로세스는 executor `Runner`로만 시작한다. 분석 패키지에서 `os/exec`, `net`, `net/http`, `syscall` import는 시험으로 금지한다. 어댑터는 정리 결과를 주장하지 않고 worker가 기록한 실행 결과로 합산한다.
- 실행은 argv 배열, cwd, 명시 환경변수, 제한시간, 출력 상한으로 정한다. 사용자 값과 셸 문자열을 이어 붙이지 않는다. 환경은 상속하지 않는다. 공통값은 `PATH`(해석한 도구 또는 interpreter 디렉터리 하나), `LANG=C.UTF-8`, Windows의 `SystemRoot`이고, executor가 실행별 `HOME`·임시 디렉터리를 더한다.
- 원본 사용자 경로와 스냅샷에서 실행하지 않는다. cwd는 attempt 작업 사본(또는 scratch의 빈 디렉터리)이고 스냅샷 디렉터리와 운영자 캐시는 보호 경로다. 캐시·설정·보고서 파일은 task scratch `analyzers/<key>/`(go vet은 `go-vet/<key>/`)에 둔다.
- 실행 전에 도구가 읽는 manifest 파일(`go.mod`, `Cargo.toml` 등)을 manifest SHA-256과 대조한다. 실행 뒤 작업 사본이 manifest와 다르면 `workspace_drift`로 실패하고 그 파일의 관찰은 위치를 연결하지 않는다.
- 한 attempt의 작업은 작업 사본 하나를 함께 쓴다.
  - 혼자 실행하는 작업은 차례로 쓰고, 읽기 전용 분석기는 함께 읽는다([동시 실행 등급](#동시-실행-등급)).
  - 워커는 혼자 실행한 작업이 끝날 때마다, 읽기 전용 분석기가 이어진 구간은 구간이 끝난 뒤 사본을 스냅샷 내용으로 되돌린다.
    - 바뀐 manifest 파일은 스냅샷에서 다시 쓴다. 크기·수정 시각·권한이 다르거나 Linux에서 inode·ctime이 다르면 내용 hash로 바뀌었는지 가린다.
    - manifest에 없는 파일·디렉터리는 지운다.
    - manifest에 없는 데이터 이름(숨김 이름·`node_modules`·`vendor`·`testdata`, 분석기가 소스로 보지 않는 이름)은 남기고 그 안을 읽지 않는다. 준비한 의존성이 그곳에 있다.
  - 그 작업의 결과에는 `workspace_restored_after_task`·`workspace_leftovers_removed`가 남는다.
  - 공유 구간 뒤에는 바꾼 작업을 가릴 수 없으므로 구간의 작업 모두에 `workspace_changed_in_shared_span`이 남는다.
  - 되돌리지 못하면 `workspace_restore_failed`가 남는다.
  - 그래서 한 작업이 남긴 파일(build script가 고쳐 쓴 소스, 생성물)이 뒤 작업의 `workspace_drift`가 되지 않는다. 자기 실행 중에 사본을 바꾼 작업은 여전히 `workspace_drift`로 실패한다.
- 저장소에서 온 위치 인자는 옵션으로 읽히지 않게 한다. `--` 뒤에 두거나, `./` 접두를 붙이거나, 절대 경로로 바꾸거나, scratch 목록 파일로만 넘긴다.
- 작업 사본 절대 경로는 executor 마스킹으로 기록 stream과 명령에서 `[REDACTED]`가 된다. 구조화 산출물에는 노드 절대 경로와 환경변수 값을 넣지 않는다. result manifest에는 실행 파일 base name만 남는다.
- 도구의 백그라운드 자식(데몬, telemetry, 언어 서버)은 팩마다 끈다. executor는 setsid로 프로세스 그룹을 벗어난 자손을 추적하지 않으므로 정리 확인이 자손 전체를 보장하지 않는다.

### 분석기 서술 파일

- `examples/analyzer-<tool>.yaml`은 도구별 실행 계약이다.
- 필수 필드는 다음과 같다.
  - `id`, `languages`, `version_contract`, `executes_repository_code`, `requires_build`, `network_policy`, `version_probe`, `exit_codes`, `parser`.
  - `planned_platforms`: `windows`·`linux`·`macos`.
  - `availability`: `unverified`·`verified`·`unavailable`.
  - `analysis_scope`: `text`·`syntax`·`typed`·`intraprocedural`·`interprocedural`·`interfile`·`structural` 중 실제 활성 범위.
  - `execute`: argv·cwd·제한시간·출력 상한·env allowlist.
- `scripts/validate_bundle.py`가 서술의 argv·규칙 팩 상수를 Go 코드와 대조한다.
- schema를 바꾸면 서술·예시·검증 스크립트·시험을 함께 고친다.

### 종료 등급과 결과

envelope의 `outcome.exit_class`는 다음 중 하나다.

| exit class | 뜻 |
|---|---|
| `success_without_findings` | 도구가 완전히 실행됐고 억제되지 않은 관찰이 없다. 결함이 없다는 뜻이 아니다 |
| `success_with_findings` | 도구가 완전히 실행됐고 억제되지 않은 관찰이 있다 |
| `configuration_error` | 도구·toolchain·의존성·설정 문제(오프라인 의존 누락, 헤더 없음, 버전 미인식 등) |
| `execution_error` | 도구 실행 또는 출력 해석 실패 |
| `timeout`, `cancelled` | 제한시간 초과, 취소. 종료 코드와 별도로 기록 |
| `not_run` | 도구 실행을 시도하지 않음. 관찰 0, `processed_paths=[]` |

- 종료 코드는 도구마다 실제 동작대로 매핑한다. 종료 코드만으로 결과를 정하지 않는 도구가 많다. 레코드 유무와 종료 코드가 어긋나면 `exit_status_mismatch`로 실패한다.
- 성공은 완전한 parse, 도구 오류·drift 없음, 실행 1개 이상, 모든 실행의 정상 종료·정리 확인·잘림 없음, 비어 있지 않은 `processed_paths`일 때만이다.
- 출력이 잘리면 `output_truncated`, 해석하지 못하면 `output_unparsed`다. 일부를 읽었으면 `partial_parse=true`로 두고 이미 읽은 관찰은 보존한다. **parse 실패를 빈 결과로 바꾸지 않는다.** 알 수 없는 필드·빠진 필드·잘못된 타입은 형태 오류다.
- 정리 불확실은 `failed`/`cleanup_uncertain`, 취소는 `cancelled`, 시간 초과는 `timed_out`이다. 성공으로 바꾸지 않는다.
- 실패한 작업은 처리 파일을 주장하지 않는다(`processed_paths=null`).
- 타입·의존 오류처럼 분석하지 못한 단위는 관찰이 아니라 `tool_errors`다. 성공 envelope에는 tool error가 없어야 한다.
- **구문 분석하지 못한 파일.** 파일마다 따로 해석하는 도구는 그 파일을 빼고 나머지를 분석한다. Python 네 도구, ESLint, PMD, cppcheck다.
  - 그 파일은 처리 파일에 없다(`syntax_error`·`parse_error`·`java_unparsable_files`·`failed_parse` 단위). 제약 `unparsable_files_not_analyzed`가 남는다.
  - 도구가 위치를 주면 구문 오류가 그 파일의 관찰 하나가 된다.
  - PMD와 cppcheck의 구문 오류는 대개 도구가 그 파일의 문법·매크로를 읽지 못한 것이다. 그래서 관찰로 만들지 않고 대상 속성 `unparsable_files`에 파일 이름만 남긴다.
  - 해석할 수 있는 파일이 없을 때만 실패다.
  - 프로그램·번역 단위를 함께 검사하는 도구(tsc, clang-tidy·GCC analyzer, cargo)의 단위 오류는 그대로 실패다.
  - Go 분석기(go vet, Staticcheck, errcheck)는 타입 검사에 실패한 패키지를 빼고 나머지를 한 번 더 분석한다([타입 오류 패키지를 뺀 두 번째 실행](analyzers/go.md#타입-오류-패키지를-뺀-두-번째-실행)).

### 관찰과 위치

- 관찰은 `rule_id`, 원문 `raw_severity`·`raw_message`, 위치, `related[]`, `raw_ref`, 단위, `suggested_fix_count`, `suppressed`, 선택 `metric`을 갖는다. 원시 진단은 LLM이 수정하지 않는다. 메시지는 경로만 상대화하거나 표지(`$GOROOT` 등)로 바꾼다.
- `raw_ref`는 실행 이름, stream, stream SHA-256, 레코드 순번, JSON pointer, byte 범위로 기록된 원시 출력에 묶인다.
- 위치 상태는 `resolved`, `unresolved_no_position`, `unresolved_outside_snapshot`, `unresolved_missing_file`, `unresolved_line_out_of_range`, `source_drift`다. `resolved`만 스냅샷 상대 경로·1부터의 줄·열·manifest `blob_sha256`을 갖고 코드 근거가 될 수 있다. 줄 범위는 manifest hash와 일치하는 스냅샷 파일로 검사한다.
- 열은 스냅샷 바이트로 byte 열(1부터)로 바꾼다. 바꾸지 못하면 `column_unit`에 `utf16` 또는 `rune`과 원값을 둔다.
- 관찰 ID는 `obs_` + SHA-256(분석기, 모듈, 단위, 규칙, 마스킹한 위치, 메시지, 같은 튜플 안의 순번) 앞 20자다. 도구 출력 순서와 무관하다.
- 범주(`category`)는 검사의 주제이며 영향 판정이 아니다. 값은 `api_contract`, `concurrency`, `correctness`, `data_integrity`, `error_handling`, `maintainability`, `performance`, `resource_lifecycle`, `security`, `test_gap` 중 하나다.
- 도구가 작업 사본 밖 파일의 진단을 보고하면 팩이 정한 방식으로 그 메시지를 저장하지 않는다(팩별 절).

### 범위 정보

`coverage`는 다음 값을 담는다. 도구가 주지 않는 상세 범위는 모름으로 남긴다.

- `unit`: `crate`·`file`·`module`·`package`·`project`·`translation_unit`.
- `files_in_scope`: null이면 셀 수 없음.
- `processed_paths`: null이면 모름, []이면 0.
- `files_skipped`, `files_unlisted`, 단위 상태별 수.

### SARIF 입력 어댑터

`internal/worker/analysis/sarif`는 팩이 실행한 도구의 SARIF 2.1.0 출력을 공통 관찰 모델로 옮기는 입력 어댑터다. 팩 안에서 도구 출력을 읽는 데만 쓰며, 다른 곳에서 만든 SARIF를 올려 결과로 받는 경로는 없다. 지금 쓰는 팩은 [Opengrep 패턴 taint 팩](analyzers/opengrep.md#opengrep-패턴taint-팩)이다.

- **원시 stream이 근거다.** SARIF는 도구의 stdout으로 받아 그대로 기록한다. 결과마다 `/runs/i/results/j` JSON pointer와 그 결과의 byte 범위를, 위치·관련 위치·흐름 단계마다 자기 byte 범위를 기록하므로 관찰의 `raw_ref`와 관련 위치의 `raw_span`이 원시 파일의 바이트를 가리킨다.
- **옮기는 것.**
  - `results`: 규칙 ID, level, 메시지, 주 위치.
  - `locations`, `relatedLocations`, `partialFingerprints`·`fingerprints`, `suppressions`의 종류.
  - `codeFlows/threadFlows/locations`: 흐름·스레드·순서·`kinds`·`nestingLevel`을 보존하고 도구가 만든 흐름 단계로 표시한다.
  - driver의 규칙 메타데이터: ID, 짧은·긴 설명, 기본 level, `CWE-<n>` 태그.
  - 실행 알림 `toolExecutionNotifications`와 `executionSuccessful`.
- **엄격한 검증.** 다음은 모두 형태 오류(`sarif.ErrShape`)다. 형태 오류는 결과 0건이 아니라 `output_unparsed`다.
  - 모델링한 부분집합 밖의 필드, 중복 키, 64단계를 넘는 중첩, 뒤에 붙은 데이터.
  - 크기 상한 32 MiB, 결과 수 상한 100000, 결과당 흐름 단계 상한 4096을 넘는 출력.
  - `kind`가 `fail`이 아닌 결과.
  - 키는 정확히 일치해야 한다. 모델링한 멤버와 대소문자만 다른 키(`Results`, `startline`)는 모르는 필드로 넘기지 않고 형태 오류다. JSON 디코더가 대소문자를 무시하고 같은 멤버로 읽는 것을 막는다. 이름이 자유로운 객체(`properties`, `fingerprints`, `partialFingerprints`, `originalUriBaseIds`)만 예외다.
  - 위치에 `region`의 시작 줄이 없으면 형태 오류다. 0–0 범위의 위치로 만들지 않는다.
  - 쓰지 않는 문구는 내용을 검사하지 않는다. 코드 조각(`snippet`), 알림·위치·관련 위치·흐름 단계 메시지, 규칙의 `help`·`helpUri`, 억제의 `justification`이 그렇다. 그래서 알림 메시지에 제어 문자가 있어도 스캔이 `output_unparsed`가 되지 않는다.
  - 관찰에 옮기는 문구(결과 메시지, 규칙 설명)는 그대로 검사한다.
- **실행 상태.** run의 `invocations[].executionSuccessful`이 false면 팩은 결과를 쓰지 않고 실패로 본다. 반대로 true라고 해서 모든 파일을 해석했다는 뜻은 아니다. Opengrep 2.0.0은 문법 오류가 있어도 true를 쓴다. 파일별 완전성은 팩이 따로 판정한다.
- **열 단위.** `Options.ColumnKind`는 도구가 쓰는 열 단위다(`bytes`·`utf16CodeUnits`·`unicodeCodePoints`). run의 `columnKind`가 있고 이 값과 다르면 형태 오류다. 없으면 팩이 정한 값을 쓴다. Opengrep은 `columnKind`를 쓰지 않고 열을 바이트로 센다. 관찰의 `column_unit`은 `byte`다.
- **경로.** `artifactLocation.uri`는 작업 사본 상대 경로로만 받는다.
  - 다음은 작업 사본을 벗어난 위치로 표시된다. 팩은 그 결과를 버리고 작업을 실패시킨다(`result_outside_snapshot`).
    - 절대 경로, `file:`을 포함한 스킴, `..`, 역슬래시.
    - 드라이브 문자(`C:`, `C:/…`), `./` 뒤의 절대 경로(`.//etc/passwd`), 모르는 `uriBaseId`.
  - `a:b.py`처럼 두 번째 글자가 콜론이지만 드라이브가 아닌 이름은 POSIX 상대 이름으로 받는다.
  - URI 형식(퍼센트 인코딩 여부)과 허용 `uriBaseId`는 팩이 도구의 실제 출력대로 고른다.
  - 허용한 `uriBaseId`를 run의 `originalUriBaseIds`가 정의하면 형태 오류다. 기준을 작업 사본 밖으로 옮길 수 있기 때문이다. 다른 ID의 정의는 쓰지 않으므로 받는다. Opengrep 출력에는 이 멤버가 없다.
  - `sarif.Maps(path, opt)`는 작업 사본 경로가 도구가 쓸 URI로 갔다가 같은 경로로 돌아오는지 알려준다.
  - 팩은 돌아오지 않는 파일을 도구에 넘기지 않는다. Opengrep은 이 파일을 `skipped_unmappable_name`으로 센다.
  - 스냅샷이 역슬래시·콜론 이름을 이미 받지 않으므로(`source_unsupported`) 이 경로는 방어선이다.
- 관련 위치의 종류 `tool_flow_step`은 도구가 보고한 데이터 흐름 단계다. 순서는 원시 stream 순서이며 보고서까지 그대로 간다([보고서](REPORT.md)).

### 설계 계약(미구현)

다음은 설계만 있고 구현하지 않았다.

- 승인된 digest·버전을 가진 외부 플러그인 카탈로그. 임의 다운로드 플러그인은 지원하지 않는다.
- 사용자가 규칙을 끈 이유·범위·기간 기록과 프로젝트별 규칙 정책 revision.
- 여러 검사기의 진단을 rule family·symbol·문맥으로 묶는 자동 병합. 현재는 도구 사이 자동 병합을 하지 않는다([엔진 중복](#엔진-중복)).

## 분석기 팩 계약

### Analyzer와 Descriptor

팩은 도구 하나마다 `pack.Analyzer`를 구현한다(`internal/worker/analysis/pack`).

```go
type Descriptor struct {
    ID           string   // "<ecosystem>.<tool>", 하이픈 없음: "go.vet", "cpp.clang_tidy"
    Name         string   // task key 소유 이름이자 scratch 디렉터리: "go-vet", "clang-tidy"
    Ecosystem    string   // any | cpp | go | java | javascript | python | rust
    Required     bool     // 기준 분석기 여부
    Tool         string   // 운영자 도구 이름 = 에이전트 플래그 이름
    VersionArgs  []string // 버전 출력 argv(실행 파일 다음)
    ParseVersion func(stdout []byte) (string, bool)
    Toolchains   []string // 필요한 공유 toolchain, 정렬·중복 없음, go와 자기 도구 이름 제외
    Interpreter  string   // Toolchains 중 도구 스크립트를 실행하는 것("node") 또는 ""
    Slots        int      // 함께 실행할 때 차지하는 분석기 슬롯(0~8). 0은 혼자 실행
}

type Analyzer interface {
    Descriptor() Descriptor
    Plan(ctx, job) ([]pack.Task, error)             // manifest와 scope만 읽는다. 도구 불필요
    Run(ctx, job, task, runner) analysis.TaskResult  // 프로세스는 runner로만 시작
}
```

- `Plan`은 도구 없이 결정적이어야 한다.
  - 도구가 없는 노드도 같은 작업을 계획해 공백을 보인다.
  - 생태계의 모듈이 범위에 없으면 계획하지 않는다.
  - `pack.Task`는 `TaskSpec`, 모듈 디렉터리, 도구 범위 인자, `FilesInScope`(셀 수 없으면 nil), `RepositoryCode`를 갖는다.
- `Run`은 envelope를 `obsdoc.ArtifactPath(scratch, key)` = `<scratch>/analyzers/<key>/observations.json`에 `pack.WriteEnvelope`로 쓴다.
  - 이 함수는 문서를 정렬·검증하고 파일을 배타 생성한다.
  - go vet만 자기 v0.1 문서를 자기 경로에 쓴다.

### 동시 실행 등급

`Descriptor.Slots`는 분석기 task 하나가 attempt의 분석기 슬롯([실행](EXECUTION.md#분석기-동시-실행))을 몇 개 차지하는지다.

- 1 이상이면 그 분석기는 작업 사본과 스냅샷을 읽기만 하고 자기 task scratch에만 쓰며 다른 task의 결과를 읽지 않는다는 선언이다.
- 0이면 계획 위치에서 혼자 실행한다.
- composite가 계획할 때 이 값을 task에 옮긴다.
- 저장소 코드를 실행하는 task(`RepositoryCode`)는 분석기 등급과 관계없이 0이다.
- 값은 대략 도구가 바쁘게 쓰는 코어 수다. 메모리는 세지 않는다.

읽기 전용이라는 근거는 넘기는 인자와 환경이다.

- 구간 뒤 되돌리기는 근거가 되지 못한다. 되돌리기는 데이터 이름(숨김 이름·`node_modules`·`vendor`·`testdata`) 안을 보지 않으므로 도구가 그곳에 쓴 것은 찾지 못한다.
- 모든 도구에 공통인 근거가 있다. executor는 환경을 명시한 것만 넘기고 `HOME`·`USERPROFILE`·`TMPDIR`·`TMP`·`TEMP`를 실행마다 task scratch 아래의 새 디렉터리로 둔다.
  - 그래서 `~/.cache`나 임시 디렉터리에 쓰는 기본 캐시는 작업 사본에 생기지 않는다.
- 남는 위험은 작업 디렉터리나 소스 옆에 쓰는 도구다. 아래 근거는 그 경로를 막는 인자다.

| 분석기 | Slots | 근거 |
|---|---|---|
| go vet, Staticcheck, errcheck | 2 | `go list`·타입 검사가 여러 코어를 쓴다. 빌드 캐시는 세 도구가 함께 쓰는 [Go 빌드 캐시](analyzers/go.md#go-빌드-캐시)(동시 사용에 안전하고 결과의 입력이 아니다, 캐시를 끄면 attempt scratch의 캐시 하나), GOPATH는 task scratch, 모듈 캐시는 보호 경로다 |
| gofmt | 1 | 파일 목록을 읽기만 한다 |
| cppcheck, clang-tidy | 1 | compile DB 생성(혼자 실행하는 앞선 task)의 결과를 읽는다. 출력은 scratch다 |
| GCC 파일 디스크립터 검사 | 1 | `-S -o /dev/null`, 진단은 `-fdiagnostics-format=json`으로 stderr에 나온다. compile DB에서 가져오는 인자는 허용 목록이라 의존성·임시 파일을 쓰는 `-MD`·`-MMD`·`-MF`·`-save-temps`와 `-o`는 버리거나 거부한다(`compiledb_flags.go`). 번역 단위를 하나씩 실행한다 |
| ruff, mypy | 1 | 캐시는 끄거나(`--no-cache`) task scratch에 둔다. mypy의 가상환경 shim도 task scratch다 |
| pyright | 1 | 설정 파일은 task scratch에 만들고(`-p`) 파일 목록은 stdin으로 준다. 결과는 stdout(`--outputjson`)이다. pyright는 캐시를 쓰지 않는다 |
| bandit | 1 | 보고는 task scratch(`-o`)나 stdout이다. `PYTHONDONTWRITEBYTECODE=1`·`PYTHONNOUSERSITE=1`이라 `__pycache__`를 쓰지 않는다 |
| Import Linter | 1 | 작업 사본이 아니라 task scratch에 복사한 소스에서 `python -I -B`로 실행하고, 캐시는 끈다(`cache_dir=None`) |
| ESLint(문법·타입) | 1 | 설정과 빈 suppressions 파일은 task scratch에 두고 `--no-config-lookup`이다. `--cache`·`--fix`를 주지 않으므로 캐시 파일이나 고친 소스를 쓰지 않는다. 결과는 stdout이다. 타입 검사 구성의 program은 typescript-eslint가 메모리에 만들고 내보내지 않는다. tsconfig의 쓰기 옵션은 실행 전에 거부한다 |
| tsc | 1 | `--noEmit`, incremental·composite 끔으로 아무것도 쓰지 않는다 |
| dependency-cruiser | 1 | task scratch에 복사한 소스에서 Node `--permission`(파일 시스템은 읽기만 허용)과 `--no-cache`로 실행한다 |
| PMD | 1 | `--threads 1`, `--no-cache` |
| SpotBugs | 2 | javac는 `-proc:none`, 빈 `-sourcepath`, `-d`는 task scratch다. SpotBugs는 그 클래스를 두 번째 JVM에서 분석하고 `-xml` 결과를 stdout으로 낸다 |
| lizard | 1 | 파일 목록은 task scratch(`--input_file`), XML 결과는 stdout, `PYTHONDONTWRITEBYTECODE=1`이다 |
| jscpd | 1 | 캐시는 task scratch다 |
| gitleaks | 1 | `dir` 모드(git을 읽지 않음), 설정·무시 목록은 task scratch, 보고는 stdout(`--report-path -`)이다 |
| cargo check, clippy, rustdoc | 0 | 저장소 코드(build script·proc macro)를 실행할 수 있고, 생성한 `Cargo.lock`을 모듈에 두며, 빌드가 모든 코어를 쓴다 |
| Opengrep | 0 | 규칙 하나가 파일 하나에서 규칙별 제한시간을 넘으면 그 규칙을 버리므로 다른 도구와 CPU를 나누면 발견이 달라질 수 있다. 자체 worker 4개를 쓴다 |
| 팩 공백 task | 1 | 프로세스를 시작하지 않고 `not_run` 기록만 task scratch에 쓴다 |

새 분석기는 0으로 시작한다.

- 실행 중 작업 사본에 아무것도 쓰지 않는다는 것을 확인한 뒤에만 1 이상으로 바꾼다.
- 실제 도구로 순차 실행과 함께 실행한 보고서가 같은지 재는 시험이 있다(TC-443). 실행마다 달라지는 값은 빼고 비교한다.

### Composite

`pack.Composite`는 분석기 목록을 `analysis:stages` capability의 handler 하나로 만든다. handler 이름은 `analyzers`, 버전은 `1`이다.

- 계획은 멤버 순서대로 이어 붙인다. 단계는 모두 `static_analysis`다.
- task key는 정확히 한 분석기가 소유한다. `key == Name`이거나 `Name + "."`로 시작해야 한다. 접두어만 같은 key(`go-vetx`)는 소유하지 않는다.
- 생성 시 ID 중복, 이름 겹침, 예약 이름(`review*`, `deps`, `env.discover`·`docs.discover`, `pack-gap`)을 거부한다.
- 계획 시 소유하지 않은 key, 중복 key, Descriptor와 다른 `Required`, `static_analysis`가 아닌 단계, 잘못된 모듈 경로는 오류다.
- `Run`은 key의 소유자에게만 보낸다. 소유자가 없거나 소유 분석기의 계획에 없는 key는 `failed`(`handler_error`, `unknown_task`)다.

### 빌트인 카탈로그와 capability 광고

`builtin.catalog()`가 이 빌드의 분석기 목록이다.

- 팩은 자기 항목(`{desc, plan, build}`)만 추가한다.
- `build`는 노드 설정으로 분석기를 만들고 시작 probe를 실행한다. 실패하면 이유를 돌려주고 카탈로그는 그 자리에 `NotConfigured` 대역을 넣는다.
- 에이전트 플래그와 탐색 probe 목록은 카탈로그에서 자동으로 만든다.

`analysis:stages` capability는 시작 probe에 성공한 기준 분석기가 하나 이상 있을 때만 광고한다.

- 추가 깊이 도구만 있는 노드는 광고하지 않는다.
- 노드 운영자가 `--advertise-without-baseline`을 주면 기준 분석기가 하나도 없어도 광고한다(`codeye up`이 켠다).
  - 쓸 수 없는 도구의 작업은 [설정되지 않은 도구](#설정되지-않은-도구)대로 `unsupported`로 기록된다.
  - run은 도구를 기다리며 대기열에 머무르는 대신 빈틈이 보이는 부분 보고서로 끝난다.
  - 예를 들어 `--cargo`만, `--ruff`만, `--cppcheck`만, `--node`+`--eslint`만 있는 노드도 광고한다.
- capability는 노드 단위이고 생태계별 배정은 하지 않는다. 그래서 한 생태계 도구만 있는 노드가 다른 언어 스냅샷을 받으면 그 언어의 작업은 `tool_not_configured`로 보인다.

### 도구 경로

- 도구가 언어 toolchain을 써야 하면 그 toolchain 설정을 공유한다(Staticcheck는 `--go`의 `go list`를 쓴다).
- 도구가 실행 중 보조 프로그램을 PATH에서 찾아야 하면, 분석기 생성 시 **한 번** `--toolchain-path`(`builtin.Config.ToolPath`, hello `tool_path`)의 절대 디렉터리에서 찾아 그 절대 경로를 도구 고유 설정으로 준다(Rust 링커 `cc`).
  - 찾지 못하면 그 프로그램이 필요한 작업만 구성 오류로 끝나고, 사용했으면 제약을 남긴다.
  - 보조 프로그램의 버전은 식별하지 않는다.
- 저장소가 정한 build 코드가 프로그램 이름으로 시스템 도구를 찾는 작업은 절대 경로를 하나씩 넘길 수 없다(`cc` crate의 build script가 `cc`·`ar`를, CMake configure가 컴파일러를 찾는다).
  - 이 작업은 [저장소 코드 실행 허가](#저장소-코드-실행-허가)를 받은 작업에 한해 자식 PATH를 toolchain 디렉터리 뒤에 `--toolchain-path`의 절대 디렉터리로 넓힌다.
  - 사용처는 [Rust 환경](analyzers/rust.md#rust-환경)의 cargo check·clippy·rustdoc과 [compile DB 생성](analyzers/c-cpp.md#compile-db-생성)이다.
  - 넓혔으면 Rust 작업은 `build_scripts_used_toolchain_path`를 남긴다.
  - 의존성 받기(`cargo fetch`)는 build script를 실행하지 않으므로 toolchain 디렉터리 하나만 쓴다.
- `codeye tools`와 `tools.json`의 `toolchain_path`는 이 경로에서 `cmake`·`make`·`ninja`·`cc`·`c++`·`ar`이 있는지만 확인해 보여 준다(실행하지 않는다).
- `codeye doctor`의 `build_tools` 검사는 compile DB 생성에 필요한 cmake, make 또는 ninja, C/C++ 컴파일러가 모두 있으면 `available`이다. 없으면 막지 않는 `unavailable`(`build_tools_missing`)이다.

### 공유 interpreter toolchain

여러 도구가 같은 interpreter를 쓰므로 toolchain 표(`builtin/toolchain.go`의 `toolchainTable()`)를 하나 둔다. 팩은 필요를 선언만 한다.

| 이름 | 에이전트 플래그 | 버전 argv | 버전 parser |
|---|---|---|---|
| `node` | `--node /abs/node` | `--version` | 한 줄 `v<major>.<minor>.<patch>`(각 1~4자리) → `<major>.<minor>.<patch>`. pre-release·nightly·여러 줄은 거부 |

- `go`는 표에 넣지 않고 `--go`·`GoExecutable`을 그대로 쓴다.
- python toolchain은 없다. mypy·bandit은 운영자 venv의 절대 `#!` interpreter로 실행한다.
- toolchain 이름은 예약어다. 분석기 도구 이름으로 쓸 수 없고 env.discover 런타임 도구 이름(`go`·`node`·`python`·`rust` 등)이어야 한다.

**검증**은 워커 시작 시 toolchain마다 한 번 한다.

- 절대 경로의 실행 가능한 일반 파일인지 확인한다.
- 그 뒤 `<node> --version`을 실행한다.
  - 새 probe 디렉터리에서 실행한다.
  - `PATH=<해석한 실행 파일 디렉터리>`, `LANG=C.UTF-8`(Windows는 `SystemRoot` 추가)를 준다.
  - 제한시간은 30초, 출력 한도는 64 KiB다.
- 정리 불확실, 0이 아닌 종료, 잘린 출력, 미인식 버전은 실패다.
- 성공하면 핸들 `pack.Toolchain{Name, Executable, Dir, Version}`이 된다.

**선언과 build**: builtin은 `Descriptor.Toolchains`가 모두 설정되고 probe에 성공했을 때만 build 함수를 호출하고 검증된 핸들 map을 넘긴다. build 함수는 hello 경로를 다시 읽지 않는다.

**실행**(`Interpreter`가 있을 때):

- argv는 `<핸들.Executable> <도구 경로> <args>`이다.
- 자식 `PATH`는 `핸들.Dir` 하나다.
- 도구 스크립트의 `#!` 줄을 쓰지 않는다.
- 도구 경로는 interpreter가 읽을 진입 스크립트여야 한다.

**사유 우선순위**는 build 전에 builtin이 정한다.

1. 도구 경로 없음: `tool_not_configured`(누락 코드 `<분석기>:not_configured`).
2. 필요한 toolchain 미설정: `toolchain_not_configured`(`<분석기>:toolchain_not_configured`).
3. toolchain 경로가 잘못됐거나 probe 실패: `tool_unavailable`(`<분석기>:toolchain_unavailable`).
   - toolchain 행 `node:invalid_config`·`node:probe_failed`도 남는다.
4. build 함수 자신의 검증·시작 probe.

설정하지 않은 toolchain은 따로 누락 행을 만들지 않는다.

### 설정되지 않은 도구

도구 경로가 없거나, 검증·시작 probe에 실패하거나, 필요한 toolchain이 없으면 분석기는 `pack.NotConfigured` 대역이 된다. 대역은 실제 분석기와 **같은 작업을 계획**하고 프로세스 없이 끝낸다.

| `TaskResult.Reason` | 조건 |
|---|---|
| `tool_not_configured` | 운영자가 도구 경로를 주지 않음 |
| `tool_unavailable` | 경로가 있으나 검증·시작 probe 실패(실행 파일 아님, 버전 미인식, 거부된 shim·proxy 등), 또는 필요한 toolchain의 검증·probe 실패 |
| `toolchain_not_configured` | 필요한 toolchain이 설정되지 않음(Staticcheck에 `--go` 없음, node 도구에 `--node` 없음, clippy에 `--cargo` 없음) |

상태는 `unsupported`이며 성공·0건 통과로 세지 않는다.

- envelope는 `exit_class=not_run`, 실행 0, 관찰 0, `processed_paths=[]`, 어댑터·parser `codeye-not-run`이다.
- 보고서에는 not-run 도구 행이 남는다.
- 같은 단계의 다른 작업이 성공해도 `static_analysis` 단계는 `partial`이 되고 사유가 보인다.

### 기준 분석기와 추가 깊이

- 생태계마다 기준 분석기 하나가 `Required=true`이고 그 작업은 `required_for_verdict`다.
  - 기준 분석기는 해당 언어 노드에서 가장 흔히 쓸 수 있고 build 없이 끝까지 실행되는 도구로 고른다(팩별 절에 근거).
- 추가 깊이 분석기의 실패·미지원은 보고서에 보이지만 판정 필수 작업 실패로 세지 않는다.
- 기준 분석기 작업이 성공하지 않으면 보고서는 `partial`(`required_task_not_succeeded`)이다.
- `Required`는 Descriptor·계획·envelope(`analyzer.required`)·DB task에서 같아야 한다. 보고서 decoder는 다르면 거부한다.

### 저장소 코드 실행 허가

정적 분석도 build script·proc macro처럼 저장소가 정한 코드를 실행할 수 있다. 노드 에이전트가 [실행 권한](EXECUTION.md#신뢰와-실행-권한)을 적용하고 워커에 결과를 `analysis.Job.AllowRepositoryCode`로 보낸다. 운영자가 `--repo-code-source-root ID`를 쓸 때는 같은 에이전트에 해당 `--source-root` 매핑이 있어야 한다. [결정 A23](decisions/analyzers.md#분석기)

- **선언**: `pack.Task.RepositoryCode`.
  - `Plan`이 manifest와 scope만으로 정하므로 대역도 같은 선언을 계획한다.
  - 한 도구가 두 방식을 함께 계획할 수 있다.
  - `Run`은 `Plan`이 선언한 것보다 더 실행하지 않는다.
  - false로 선언한 작업이 실행 중 저장소 코드 경로로 넘어가는 대체 경로는 금지다.
- **집행**: `Composite.Run`이 분석기의 계획에서 선언을 읽고 도구 상태보다 먼저 허가를 검사한다.
  - 허가가 없으면 실행 없이 `unsupported`와 not-run envelope를 기록한다.
  - 사유는 `repository_code_not_allowed`, `repository_code_not_offered`, `repository_code_from_fork`(포크에서 온 PR head, [A157](decisions/analyzers.md#분석기)) 가운데 하나이며 도구 상태는 제약으로 남긴다.
  - 허가가 있어 프로세스를 실행하면 `repository_code_executed`를 기록한다.
- **필수 여부와 무관**: 허가가 없는 기준 분석기 작업은 필수 작업 미완료이며 보고서는 `partial`이다.

분석기 팩 중 Rust의 cargo check와 clippy에 이 권한을 적용한다. Go 분석기 셋의 [cgo를 켠 확인](analyzers/go.md#cgo를-켠-확인)도 같은 허가를 조건으로 쓴다. cgo 확인은 저장소가 정한 프로그램을 실행하지 않으므로 선언 없이 작업 안에서 허가를 본다.

- C/C++ [compile DB 생성](analyzers/c-cpp.md#compile-db-생성) 작업과 [기존 테스트 실행](EXECUTION.md#기존-테스트-실행)은 분석기 팩 밖의 별도 작업이며 같은 허가를 같은 방식으로 검사한다.
- 저장소 ESLint 설정은 실행하지 않는다. Meson·`bear`로 감싼 build로는 compile DB를 만들지 않는다. Makefile과 autotools 프로젝트는 [compile DB 생성](analyzers/c-cpp.md#compile-db-생성)이 make 미리 실행으로 읽는다.

### 범위에 없는 생태계와 팩 공백

- **"범위에 있다"의 정의는 `pack.SourceFiles` 하나다.** 범위 안 포함 파일 중 소스 확장자를 센다.
  - Go: `.go`
  - Python: `.py`·`.pyi`
  - JS/TS: `.js`·`.jsx`·`.mjs`·`.cjs`·`.ts`·`.tsx`·`.mts`·`.cts`
  - Rust: `.rs`
  - Java: `.java`
  - C/C++: `.c`·`.cc`·`.cpp`·`.cxx`·`.c++`·`.h`·`.hh`·`.hpp`·`.hxx`·`.h++`
  - 숨김 디렉터리, `testdata`, `vendor`, `node_modules` 아래 파일은 세지 않는다.
  - build 파일(Makefile, package.json, pyproject.toml)만으로는 생태계가 범위에 들어오지 않는다.
  - 확장자가 없는 스크립트는 세지 않는다.
- **범위에 모듈이 없는 생태계는 작업을 계획하지 않는다.** 다른 생태계의 분석기가 자리 작업을 만들어 실패를 만들지 않는다.
- **분석할 수 없는 소스는 그 생태계의 팩이 보인다.** 소스가 있는데 모듈을 만들 수 없으면 그 팩이 보이는 자리 작업을 계획한다.
  - 예: go vet `go_module_missing`, Python `no_analyzable_python_files`, Rust `cargo_manifest_missing`, C/C++ `no_translation_units` 등.
  - composite는 이를 강제하지 않으므로 팩이 지켜야 한다.
- **범위의 생태계에 분석기가 하나도 없으면 공백 작업을 계획한다.** composite가 생태계마다 `pack-gap.<생태계>`를 만든다.
  - 필수가 아니고 단계는 `static_analysis`다.
  - 프로세스 없이 `unsupported`(`analyzer_pack_missing`)로 끝나고 not-run envelope(분석기 ID `<생태계>.none`, 도구 `none`, `files_in_scope`=소스 수)를 쓴다.
  - 보고서는 `static_analysis_gap:<생태계>` 제약과 not-run 도구 행으로 `partial`이다.
  - 공백 작업만 있으면 단계는 `skipped`다.
  - 이 빌드에는 모든 언어 생태계에 팩이 있으므로 이 경로는 팩을 빼고 만든 카탈로그에서만 나타난다.
  - 생태계의 멤버(설정된 분석기든 대역이든)가 하나라도 있으면 공백 작업을 만들지 않는다.
  - `any` 생태계 분석기는 언어 공백을 메우지 않는다.
- **지원 언어 소스가 하나도 없으면** 보고서는 `static_analysis_not_planned` 제약과 함께 `partial`이다.
  - lizard·jscpd는 지원 언어 소스가 범위에 있을 때만 계획된다.
  - gitleaks는 모델 입력이 될 수 있는 파일이 범위에 있으면 계획된다(아래 [구조·중복과 비밀값 팩](analyzers/structure.md#구조중복과-비밀값-팩)). 그래서 문서·설정 파일만 있는 스냅샷에는 gitleaks 작업 하나만 있고 단계는 그 작업의 결과다.
  - "정적 분석 계획됨" 판단은 비밀값 작업을 세지 않는다(`obsdoc.IsSecretTask`).
  - 그런 파일도 없으면 단계는 `no_tasks`다.

### 관찰 envelope

- role `observations`, media `application/vnd.codeye.observations+json`, `kind=analyzer_observations`, `schema_version=0.1`, canonical JSON이다.
- go vet 문서(`kind=go_vet_observations`)와 media·버전이 같고 kind로 구별한다.
- 노드 절대 경로와 환경변수 값을 담지 않는다.
- 형식은 [schema](../schemas/analyzer-observations.schema.json)가 정한다.

| 필드 | 내용 |
|---|---|
| `analyzer` | `id`, `ecosystem`, `required`, 선택 `purpose`([분석기 목적](#분석기-목적)) |
| `adapter`, `parser` | 구현 ID와 버전 |
| `task_key`, `snapshot_manifest_digest` | 소비자가 신뢰하는 task와 스냅샷에 묶음 |
| `module` | 스냅샷 상대 `dir`과 생태계 이름(`name`) |
| `patterns` | 도구 범위 인자 |
| `tool` | `name`, 관측한 `version`(없으면 null), `version_tested` |
| `target` | `platform`과 생태계별 `properties` |
| `rule_pack` | `id`·`version`·`selection`, `repository_config`(`overridden`/`honored`/`none`), `config_files`(경로·manifest SHA-256), `source_suppressions`(`honored`/`reported`/`disabled`/`none`), `unreported_suppression_rules` |
| `rules` | 선택. 도구가 읽었다고 보고한 규칙의 `id`, `short_description`, `cwe`(`CWE-<n>` 목록). ID 순으로 정렬·중복 없음이고 관찰의 모든 `rule_id`가 여기에 있어야 한다(Opengrep) |
| `outcome` | `task_status`, `reason`, `exit_class`, `partial_parse` |
| `executions` | 실행마다 이름, 상태, exit code, 정리 결과, 상대화한 argv·cwd·환경변수 이름, stdout/stderr의 SHA-256·크기·잘림 |
| `coverage` | [범위 정보](#범위-정보) |
| `observations` | [관찰과 위치](#관찰과-위치). 지표 관찰은 `metric{name, value, threshold, unit}` |
| `tool_errors` | 분석하지 못한 단위(타입 오류, 의존 누락, 로드 실패). 코드 관찰이 아님 |
| `parse` | `ok`, 레코드 수, 미해석 바이트, 형태·decode 오류, 관찰·미해결·도구 오류 수 |
| `workspace_drift`, `limitations` | 작업 사본 변경 파일, 정렬된 제약 코드 |

`obsdoc.Validate`의 주요 규칙:

- 성공이면 exit class가 억제되지 않은 비지표 관찰(`Document.Active`) 유무와 맞아야 한다.
  - 억제된 관찰이나 지표 관찰만 있으면 `success_without_findings`다.
- 실패 상태는 성공 exit class를 가질 수 없다.
  - `not_run`은 관찰이 없고 `processed_paths=[]`다.
- 관찰의 `raw_ref`는 기록된 실행의 stream SHA-256과 수집 크기 안에 있어야 한다.
  - 위치는 manifest의 파일·blob SHA-256과 일치해야 하고 drift 파일에 연결할 수 없다.
- `suppressed=true`는 `source_suppressions=reported`일 때만 허용한다.
  - `unreported_suppression_rules`는 정렬·중복 없는 규칙 ID 목록이며 `reported`가 아니면 `[]`다.
- `config_files`는 `repository_config=honored`가 아니면 빈 목록이다.
  - `honored`이면 null(열거하지 못함) 또는 경로 순으로 정렬된 중복 없는 256개 이하 목록이다.
  - 각 SHA-256은 manifest의 그 파일과 같아야 한다.
- 지표는 `unit`이 `count`·`lines`·`tokens` 중 하나이고 `value >= threshold`이며 억제될 수 없다.
- `analyzer.purpose`가 `metrics`이면 모든 관찰이 지표이고, `secrets`이면 지표 관찰이 없다.

### 분석기 목적

`analyzer.purpose`는 분석기 관찰이 무엇인지를 envelope에 적는다. 소비자(보고서 builder, 모델 입력의 비밀값 선별)는 도구 이름 목록 대신 이 값으로 지표·비밀값 분석기를 가린다.

| 값 | 뜻 | 분석기 |
|---|---|---|
| (없음) | 진단. 결함 후보가 될 수 있는 도구 진단 | 나머지 모든 분석기 |
| `metrics` | 구조·중복 측정. 모든 관찰이 `metric`을 갖는다 | lizard, jscpd |
| `secrets` | 비밀값 위치. 지표 관찰이 없고 문구는 고정 템플릿이다 | gitleaks |

- 저장소 설정 파일(`.codeye.yml`)의 `disable_rules`는 분석기 ID(`go.vet`, `python.ruff` 등 `analyzer.id`)와 그 도구의 규칙 ID로 적는다.
  - `secrets` 분석기의 규칙은 끌 수 없고(`secrets_not_disableable`) 그 작업은 설정의 `include`·`exclude`와 관계없이 요청 범위 전체를 본다.
  - 다른 분석기는 `include`로 좁힌 범위에서 제외 파일까지 그대로 읽는다.
  - 소스 파일이 모두 `exclude`에 걸리는 모듈에는 분석기 작업을 계획하지 않는다. 파일은 그 분석기가 나눈 모듈 가운데 가장 깊은 것에 속한다. 그 언어의 소스가 모두 걸리면 [팩 공백](#범위에-없는-생태계와-팩-공백) 작업도 없다([A220](decisions/analyzers.md#분석기)). 그런 모듈의 언어와 경로는 [보고서의 저장소 설정](REPORT.md#저장소-설정)에 있다.
  - 보고서 생성기가 제외 경로와 끈 규칙의 관찰을 빼고 센다([저장소 설정](REPORT.md#저장소-설정), A114).
- 값은 `pack.Descriptor.Purpose`에서 오며 같은 분석기의 모든 envelope(설정되지 않은 도구의 `not_run` envelope 포함)에 같은 값이 들어간다. 그래서 관찰이 없어도 보고서가 그 작업을 지표·비밀정보 절에 놓을 수 있다.
- 진단 분석기는 필드를 쓰지 않는다. 다른 분석기 envelope의 바이트는 바뀌지 않는다.
- 이 필드 이전에 쓴 envelope는 진단으로 읽고, 그 안의 지표 관찰은 그대로 지표다.
- 서술 파일(`examples/analyzer-*.yaml`)의 `purpose`는 envelope 값과 같아야 한다. `validate_bundle`이 대조한다.

### 보고서로 옮기는 규칙

`report.AnalyzerDecoder`는 (media, `0.1`, `analyzer_observations`)로 등록된다. 보고서 모델 자체는 [보고서](REPORT.md)를 따른다.

1. `obsdoc.Decode`로 task key·스냅샷·manifest와 함께 검증한다.
2. `analyzer.required`와 DB task의 상태를 대조한다.
   - `analyzer.required`가 DB task와 다르거나, DB task가 성공인데 문서가 성공이 아니면 거부한다.
   - 문서가 성공인데 DB가 아니면 DB를 따르고 제약을 남긴다.
3. 문서의 각 실행은 워커가 기록한 실행이어야 한다. stdout·stderr artifact의 SHA-256·크기, 성공 task의 exit code를 대조한다.
4. `raw_severity`는 짧은 단어(`^[A-Za-z][A-Za-z0-9_-]{0,31}$`)일 때만 보고서 관찰로 옮긴다.
   - 도구 자신의 확신도 `raw_confidence`(같은 모양의 짧은 단어, bandit만 쓴다)는 envelope 검증이 모양을 확인하고 생성기 36부터 보고서 관찰로 옮긴다.
   - byte가 아닌 열은 0으로 두고 제약을 남긴다.
5. manifest와 맞고 억제되지 않은 비지표 관찰은 **도구 finding**이 된다.
   - severity는 [기본 심각도](#기본-심각도) 표가 정한다.
     - builder `22`부터 적용한다. 그 전 보고서는 모두 `low`다.
     - 시험·예제 등 배포 코드가 아닌 경로의 진단은 builder `23`부터 [경로 규칙](#기본-심각도)(23은 `paths.1`, 24부터 `paths.2`)으로 낮춘다.
   - validation은 `unreviewed`, disposition은 `open`이다. 정적 분석 단계의 판단은 이 두 값을 바꾸지 않고 관찰의 `judgement`에 남으며, 결과가 기본 목록과 참고 중 어디에 놓일지를 정한다([단계의 판단](REPORT.md#stage-judgement)).
   - 문구는 도구 이름이나 코드를 담지 않는 고정 템플릿이다. 심각도 사유도 표가 정한 고정 문장이다.
   - 억제된 관찰과 지표 관찰은 보고서 관찰로만 남고, 그것을 인용하는 finding은 보고서 검증이 거부한다.
6. 분석기·규칙·경로·시작 행·시작 열·메시지가 모두 같은 관찰만 한 finding으로 묶는다(TC-09). 도구 사이 자동 병합은 하지 않는다(TC-102).
7. fingerprint는 공용 `report.ToolFingerprint(analyzer, rule, path, "", message)`(fp2)로 만든다.
   - 팩 decoder가 자기 hash를 만들지 않는다.
   - 줄 이동은 identity를 바꾸지 않는다.
8. task마다 도구 범위 행(`coverage.tools`)을 하나 만든다.
   - `processed_files`는 DB가 성공으로 받은 task이거나 `not_run`(0)일 때만 센다.
   - `processed_paths`는 성공한 task에만 기록하며, run 비교는 이 경로의 위치만 다시 검사한 것으로 본다.
   - 보고서 `tool_processed_files`는 처리 경로의 합집합이다(같은 파일을 두 분석기가 읽으면 한 번). 처리 수와 경로 수가 다른 행이 있으면 합계를 쓴다.
   - 행에는 `rule_context`를 기록한다.

거부된 envelope는 `artifact_rejected:<key>` 제약이 되고, 그 task는 해석되지 않은 것으로, 처리 파일 수는 미확정으로 처리한다.

### 저장소 설정 기록

워커는 결과 manifest에 저장소가 자기 분석 도구를 어떻게 설정했는지를 자료로 싣는다(`tool_settings`, A143). controller가 작업에 `tool_settings: true`를 실을 때만 만든다. 이 표지를 모르는 이전 워커·작업에는 기록이 없다. 패키지는 `internal/toolsettings`다.

- **읽는 파일.** 스냅샷 manifest에 포함된 아래 파일이다. 외부 코드 디렉터리(vendor·node_modules 등)는 건너뛴다.
  - 이름이 다음과 같은 파일: pyproject.toml·ruff.toml·.ruff.toml·setup.cfg·mypy.ini·.mypy.ini·pyrightconfig.json·package.json·Cargo.toml·`.golangci.*`·`.eslintrc*`·`eslint.config.{js,mjs,cjs,ts,mts,cts}`·`.bandit`·`bandit.{yaml,yml}`·`.bandit.{yaml,yml}`
  - `.github/workflows`·`.circleci`의 YAML
  - 루트의 `.gitleaks.toml`·`.gitleaksignore`·`.pre-commit-config.{yaml,yml}`·`.gitlab-ci.yml`·`azure-pipelines.yml`·`tox.ini`
  - 스냅샷 루트를 `os.OpenRoot`로 열고 manifest의 SHA-256과 같을 때만 읽는다.
  - 파일마다 256 KiB, 256개, 항목 512개까지다.
- **실행하지 않는다.**
  - TOML·INI·JSON만 작은 해석기로 읽는다.
  - JS 설정(ESLint flat config)은 코드이므로 실행하지 않고 글로만 본다.
  - golangci·bandit은 있는지만 기록한다.
  - 판이 없는 기록(controller가 `tool_options`를 싣지 않은 작업)은 ESLint·pyright·mypy도 있는지만 기록한다.
  - bandit은 설정 파일, pyproject의 `[tool.bandit]`, 또는 낱말 `bandit`이 든 hook·CI 파일이 있으면 "쓴다"이다. hook·CI 파일은 글로만 읽는다. 그 기록은 저장소 전체에 적용된다.
  - 보고서는 테스트·예제·fixture 경로의 bandit 설정(시험 자료로 둔 `.bandit`)을 저장소가 bandit을 쓴다는 근거로 보지 않는다.
- **옵션 판**(`edition: 2`, [A177](decisions/reports.md#보고서)). controller가 작업에 `tool_options: true`를 실으면 다음도 읽는다.
  - ESLint: 주석을 뺀 설정 글에 type-checked 규칙의 표지가 있으면 `options: ["type_checked"]`.
    - 설정 글은 flat 형식, 이전 형식, `package.json`의 `eslintConfig`다.
    - 표지는 `parserOptions.project`·`projectService`와 type-checked preset 이름이다. preset 이름은 `recommendedTypeChecked`·`strictTypeChecked`·`stylisticTypeChecked`와 `…Only`, `plugin:@typescript-eslint/…-type-checked`·`recommended-requiring-type-checking`·`all`이다.
    - `disableTypeChecked`·`recommended`는 표지가 아니다.
    - 불러온 공유 설정 패키지의 내용은 보이지 않는다.
  - mypy: 다음 절에서 값을 읽는다.
    - 읽는 절: `mypy.ini`·`.mypy.ini`·`setup.cfg`의 `[mypy]`와 `[mypy-패턴,…]` 절, `pyproject.toml`의 `[tool.mypy]`와 `[[tool.mypy.overrides]]`(인라인 `overrides`도).
    - 읽는 값: `disable_error_code`(`off`), `check_untyped_defs`·`strict`(`options: ["check_untyped_defs"]`), `ignore_errors`.
    - 모듈 절은 `modules`에 패턴과 함께 남는다. 모듈 절의 `check_untyped_defs = false`는 `no_check_untyped_defs`다.
    - INI 값은 Python configparser처럼 읽는다. `key = value`·`key: value`, 들여 쓴 다음 줄, `1/yes/true/on`을 받는다.
  - pyright: `pyrightconfig.json`과 `[tool.pyright]`에서 `false`나 `"none"`인 `report…` 규칙(`off`). `pyrightconfig.json`은 주석과 끝 쉼표를 허용해 읽는다. `typeCheckingMode`는 읽지 않는다.
  - 읽지 못한 옵션: mypy 옵션이나 `pyrightconfig.json`을 읽지 못하면 그 도구만 `options: ["undecided"]`이고 같은 파일의 다른 도구 설정은 남는다. 보고서는 이 설정을 읽지 못한 파일처럼 다룬다(추가 검사, 더 먼 설정이 대신하지 않음). 파일 전체의 문법 오류는 `malformed`로 남는다.
  - 한도: 설정 글은 분석하는 저장소의 것이라 읽는 동안 개수를 센다.
    - mypy 파일 하나에서 남기는 절·패턴·코드와 읽는 값 줄이 512개(`MaxEntries`)를 넘으면 일부만 남기지 않는다. 그 파일의 mypy를 `undecided`로 둔다. 같은 패턴·코드는 한 번만 센다.
    - 모듈 패턴 하나가 512바이트나 64부분을 넘어도 mypy는 `undecided`다.
    - 읽지 못한 설정 파일이 고른 파일보다 mypy가 먼저 읽을 자리에 있으면 그 아래 파일의 설정은 정하지 않는다(추가 검사).
    - 보고서는 패턴을 정규식 없이 점 부분 단위로 맞춘다(`*` 부분 하나가 되돌아갈 자리 하나를 가진다). 한 파일의 답은 한 번만 구해 그 파일의 모든 결과에 쓴다.
    - 모듈 이름이 64부분(`MaxModuleDepth`)보다 깊은 파일은 모듈 절을 맞추지 않고 그 파일의 설정을 정하지 않는다. 그 결과는 설정을 읽지 못한 파일처럼 참고 "추가 검사"다.
  - mypy 설정 하나 고르기: 파일 위 가장 가까운 디렉터리에서 `mypy.ini`, `.mypy.ini`, `pyproject.toml`, `setup.cfg` 순서의 첫 파일이다. 같은 디렉터리의 pyright 설정은 `pyrightconfig.json`이 먼저다. 이 순서와 상위 디렉터리 검색은 mypy 2.4.1의 동작을 따른다.
- **남기는 것.**
  - ruff: `select`·`extend-select`(켬), `ignore`·`extend-ignore`(끔), `select`가 기본 선택을 바꾸는지.
  - clippy: `[lints.clippy]`·`[workspace.lints.clippy]`의 warn·deny·forbid(켬)와 allow(끔).
  - gitleaks: 허용 목록의 경로 정규식과 대상 규칙, `.gitleaksignore`의 경로·규칙. 값 정규식·stopword는 남기지 않는다. 값 조건이 AND로 걸린 허용 항목은 버린다. 보고서는 값을 모르므로 경로만으로 판단할 수 없기 때문이다.
- **거부.** 인증정보 모양의 글, 깨진 파일, 너무 큰 파일은 설정 대신 읽지 못한 이유(`too_large`·`unreadable`·`malformed`)로 남긴다. 기록은 결과 manifest 검증이 다시 확인한다.
- **쓰임.** 보고서 생성기가 결과를 기본 목록과 참고로 나누는 데만 쓴다([기본 목록과 참고](REPORT.md#기본-목록과-참고)). 워커 실행은 옵션 판에서 mypy의 [타입 없는 함수만의 결과](analyzers/python.md#python-규칙-팩)를 가를 실행을 할지만 정해 분석기에 넘긴다. 분석기 실행 인자, 비밀값 선별, 모델 입력 보류, 비밀정보 탐지 결과는 이 기록을 읽지 않는다(TC-1247). 대상 저장소의 설정은 분석 자료일 뿐 플랫폼 정책을 바꾸지 못한다.

### 기본 심각도

도구 finding의 심각도는 분석기 팩마다 둔 표가 정한다([`internal/worker/analysis/severity`](../internal/worker/analysis/severity/severity.go), 팩 디렉터리의 `severity.go`).

- 모델은 관여하지 않는다.
- 표는 구조화 데이터만 읽는다. 분석기 ID, envelope의 규칙 팩 ID·버전, 규칙 ID, 도구 원시 등급이다.

1. 표는 규칙 ID(정확히 같은 ID, 또는 `*`로 끝나는 접두사)를 **규칙 계열**에 대응시킨다.
   - 규칙이 표에 없으면 소문자로 바꾼 원시 등급의 대응을 본다.
   - 그것도 없으면 표의 기본 계열을 쓴다.
   - 계열이 심각도를 정한다.
2. 표는 자기가 쓰인 규칙 팩 버전 목록을 갖는다.
   - envelope의 규칙 팩 버전이 목록에 없으면 표를 쓰지 않고 `low`로 둔다(사유: 규칙 팩 버전이 표와 다름).
   - 규칙 선택을 바꿔 규칙 팩 버전을 올리면 표도 함께 검토해 목록에 넣는다.
   - 표가 없는 분석기, 대응이 없는 규칙도 `low`다.
3. 원시 등급은 관찰에 그대로 남는다. 표는 원시 등급을 고치지 않는다.
4. `critical`은 기본값이 될 수 없다. 실행 근거나 사람의 판단이 필요하다.
5. 보고서 도구 행에는 쓰인 표와 경로 규칙이 `severity_table`로 남는다. 형식은 `<규칙 팩>/<표 버전>+<경로 규칙>`이다. 예: `codeye-go-vet-default/1+paths.2`.
   - builder 22 보고서는 `+<경로 규칙>` 없이 표만 적는다.
   - builder 23 보고서는 `+paths.1`을 적는다.
   - 표가 없는 행은 이 필드를 생략한다.
6. 지표(`metrics`)와 비밀값(`secrets`) 분석기는 표를 두지 않는다. 카탈로그의 진단 분석기는 모두 표가 있어야 한다(TC-292).
7. 서로 다른 두 도구가 같은 파일·같은 줄을 보고해도 finding은 합치지 않는다(TC-102).
8. **경로 규칙**(`paths.2`)은 builder 24부터 적용한다. builder 23은 `paths.1`이다.
   - 시험·예제·벤치마크·생성물·외부 코드 경로의 진단은 계열의 표 심각도를 그대로 쓰지 않고 표의 "배포 코드가 아닌 경로" 열로 낮춘다.
   - `high`·`medium` 계열은 `low`, 중단 경로·성능·유지보수 계열은 `info`, 그 밖은 그대로다.
   - 낮춘 finding의 심각도 사유는 계열 이름과 경로 규칙 버전을 담은 고정 문장이다(`severity.Reasons()`가 모두 싣는다).
   - 원시 등급은 관찰에 그대로 남는다.
   - 표에 없는 규칙과 다른 규칙 팩 버전은 경로와 상관없이 `low`다.
   - 배포 코드의 진단은 낮추지 않는다.
   - 근거: [평가 결과](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#분류-묶음의-독립-판정).
9. 경로의 종류는 하나의 공용 규칙([`record.PathClass`](../internal/worker/review/record/priority.go))이 파일 경로만 보고 **확실한 것만** 정한다.
   - 관찰의 `path_class`와 도구 진단의 심각도가 이 값 하나를 읽는다.
   - 확실한 것은 언어의 시험 파일 이름 규칙과 잘 알려진 뿌리 아래의 파일이다.
     - 시험 파일 이름 규칙은 Go `*_test.go`, Python `test_*.py`·`*_test.py`·`conftest.py`, JS·TS `*.test.*`·`*.spec.*`, Java `*Test.java`·`*Tests.java`, Rust `tests.rs`, C/C++ `test_*`·`*_test` 등이다.
     - `test`: Java `src/test/`, `testdata`·`test-data`·`__tests__`·`__snapshots__`, 소스 트리 안이 아닌 `tests/`와 저장소 첫 디렉터리 `test/`.
     - `example`: 소스 트리 안이 아닌 `examples/`.
     - `benchmark`: 소스 트리 안이 아닌 `benchmarks/`·`benches/`.
     - `vendored`: `vendor`·`third_party`·`node_modules`.
   - 소스 트리 안은 앞선 디렉터리에 `src`·`lib`·`main`·`internal`·`pkg`·`app`·`cmd`·`include`가 있는 경우다.
   - 소스 트리 안의 `test`·`demo`·`gen`·`build`·`fixtures`·`mocks`·`dist`·`generated` 같은 디렉터리 이름은 추측이라 쓰지 않고 그 코드는 배포 코드로 남는다.
     - builder 23 보고서의 검증에만 이것들을 시험·예제·생성물로 보는 `record.LegacyPathClass`를 쓴다.
   - 파일 첫 줄의 생성 표지는 보고서 생성기가 보지 못하므로 도구 심각도에는 쓰지 않는다.
     - 경로 종류 `generated`는 그래서 보고서의 관찰에는 나타나지 않는다.
     - 모델의 읽기 도구는 첫 줄에 그 표지가 있는 파일을 보여 주지 않는다(`record.GeneratedHeader`).
   - 벤치마크 구간은 보조 경로 규칙이 아니므로 범위 산출물은 그대로다.
   - 관찰은 위치가 있으면 배포 코드가 아닐 때 그 종류를 `path_class`로 싣는다.
   - 도구 finding의 심각도와 도구 진단 접힘의 경로별 수가 이 값을 읽는다.
10. 경로 규칙을 바꾸면(계열의 낮춘 등급, 경로의 종류) `paths.N`의 N을 올린다.
    - run 비교는 `severity_table` 값이 다르면 그 도구의 finding 심각도 차이를 발견의 변경으로 세지 않는다.
    - 대신 도구 문맥 차이 `tool:<analyzer>:severity_table` 하나로 보고한다([비교](REPORT.md#run-비교)).
    - 이전 보고서와 비교하면 같은 시험 파일의 finding이 `persisting`이고 심각도 차이는 이 차이 하나다.
11. 표의 규칙은 계열 등급보다 낮은 **상한**(`Cap`)을 둘 수 있다.
    - 그 규칙이 실제 코드에서 보고하는 것의 정확도가 계열 등급을 뒷받침한다는 측정이 없을 때 쓴다.
    - 상한으로 낮춘 심각도의 사유는 별도의 고정 문장이다.
    - 상한은 계열 등급보다 낮아야 한다(표 검사).
    - 경로 규칙은 상한 뒤에 적용한다. 상한이 정한 등급보다 경로 열이 낮으면 경로 열이 되고 사유는 경로 규칙의 문장이다.

| 계열 | 기본 심각도 | 배포 코드가 아닌 경로 | 근거 |
|---|---|---|---|
| `null_dereference` | high | low | 경로에 들어오면 프로세스가 멈추거나 정의되지 않은 동작이 된다 |
| `memory_safety` | high | low | 범위 밖 접근·해제 뒤 사용·초기화하지 않은 값은 데이터 손상과 보안 문제로 이어진다 |
| `undefined_behavior` | high | low | 컴파일러와 플랫폼에 따라 결과가 달라 시험으로 드러나지 않을 수 있다 |
| `concurrency` | high | low | 경합·잠금 복사·공유 변수 포획은 재현이 어렵고 데이터를 바꾼다 |
| `injection` | high | low | 외부 입력이 명령·질의·경로·코드로 실행된다 |
| `resource_leak` | medium | low | 오래 실행하면 파일·연결·잠금이 고갈되지만 한 번의 호출은 대개 끝난다 |
| `unchecked_error` | medium | low | 실패가 조용히 사라져 이후 동작이 틀린 상태로 이어질 수 있다 |
| `exception_handling` | medium | low | 빈 처리부·너무 넓은 처리는 실패를 숨기지만 영향은 호출 경로마다 다르다 |
| `logic_error` | medium | low | 항상 같은 비교·자기 대입 등은 의도와 다른 동작일 가능성이 높다 |
| `api_misuse` | medium | low | 라이브러리 계약을 어겨 특정 입력에서 잘못된 결과가 난다 |
| `type_error` | medium | low | 타입·컴파일 오류는 빌드 문맥에 따라 분석 공백일 수도 있다 |
| `security_weakness` | medium | low | 약한 암호·안전하지 않은 설정은 배포 맥락에 따라 위험이 달라진다 |
| `panic_path` | low | info | unwrap·panic·assert는 의도한 불변식 표현인 경우가 많다 |
| `deprecated_api` | low | low | 지금 동작은 맞고 이후 버전에서 문제가 된다 |
| `unused_code` | low | low | 동작에는 영향이 없거나 작고, 남은 값이 논리 실수를 가리킬 때만 문제다 |
| `performance` | low | info | 정확성은 맞고 비용만 늘어난다 |
| `maintainability` | low | info | 복잡도·의존 규칙·시험 형태는 변경 비용의 문제다 |
| `documentation` | info | info | 문서 주석의 형식이다 |
| `style` | info | info | 명명·단순화 제안이다 |
| `formatting` | info | info | 서식 차이다 |

**팩별 표**(표 목록은 [`builtin.SeverityTables`](../internal/worker/analysis/builtin/severity.go)가 한곳에 모은다):

- go vet(합성 규칙 팩 `codeye-go-vet-default`@1).
- Staticcheck: `SA5011` 널 역참조, `SA1019` 사용 중단, `SA1*` API 오용, `SA2*` 동시성, `SA4*`·`SA5*` 논리, `SA6*` 성능, `S1*`·`ST1*`·`QF*` 스타일 등.
- errcheck(오류 무시), gofmt(서식).
- cppcheck(규칙 ID와 cppcheck 등급 대응), clang-tidy(검사 이름 접두사).
- GCC 파일 디스크립터 검사(자원 누수).
- ruff·mypy·pyright·bandit.
- import-linter·dependency-cruiser(유지보수).
- ESLint 세 구성과 tsc.
- cargo check·clippy·rustdoc.
- PMD·SpotBugs.
- Opengrep.

**Opengrep**(`codeye-taint` v2, 표 1)의 표는 규칙마다 요청 입력이 위험한 호출에 닿는 흐름을 다룬다.

- 명령·SQL·경로·코드 평가·역직렬화·HTML 출력은 요청 바이트가 명령·질의·파일 이름·코드·페이지가 되므로 `injection` 계열이다.
  - 같은 구성을 보고하는 bandit(셸·SQL·Markup), SpotBugs(SQL·경로·서블릿 XSS), clang-tidy(`bugprone-command-processor`), ESLint(eval 계열)와 같은 계열이다.
- SSRF는 요청 입력이 서버가 보내는 요청의 대상을 고르게 한다.
  - 무엇이 드러나는지는 서버가 닿을 수 있는 곳에 달려 있어 `security_weakness` 계열이다.
- **기본 심각도는 상한으로 낮춘다.** `injection` 규칙은 medium, SSRF는 low다.
  - 실제 애플리케이션에서 잰 정확도가 낮다([측정](analyzers/opengrep.md#opengrep-규칙-측정)). high로 두면 오탐이 목록의 맨 앞에 선다.
  - 상한을 올리려면 실제 애플리케이션에서 잰 보고 전용 근거가 있어야 한다.
- 규칙을 더하면 계열과 상한을 정해야 한다(`TestSeverityCoversEveryRule`).

**SpotBugs 표 2**:

- [엔진 중복](analyzers/opengrep.md#엔진-중복)에서 taint 팩과 같은 줄을 보고한 경로(`PT_*`)·서블릿 XSS(`XSS_*`) 검출기는 `injection` 계열이다.
- 기본 심각도는 low 상한이다. 포함 검사를 거친 음성 fixture에서도 `PT_ABSOLUTE_PATH_TRAVERSAL`이 보고된다.

**bandit 표 2**:

- bandit은 결과마다 자기 등급(`HIGH`·`MEDIUM`·`LOW`)을 매긴다.
- 표는 도구 등급별 **최고 심각도**(`GradeCaps`)를 둔다. 계열이 정한 기본 심각도가 bandit 자신의 등급보다 높으면 bandit의 등급을 high·medium·low로 옮겨 쓴다. 근거는 [A143](decisions/reports.md#보고서)이다.
  - 예: `B608`(SQL 문자열 조립)은 계열로는 `injection`(high)이지만 bandit은 `MEDIUM`으로 보고하므로 medium이다.
  - 이렇게 정한 심각도의 사유는 별도의 고정 문장(`grade_capped`)이다. 경로 규칙은 그 뒤에 적용한다.
- 표 버전이 다른 보고서와 비교하면 run 비교는 bandit finding의 심각도 차이를 도구 문맥 차이 `tool:python.bandit:severity_table` 하나로 보고한다.

### 결함과 코드 정리

생성기 37부터 보고서는 정적 분석 결과 가운데 결함이 아니라 코드를 쓰는 방식에 관한 결과를 참고 `tidy_up`(코드 정리)으로 접는다([기본 목록과 참고](REPORT.md#기본-목록과-참고), [A161](decisions/reports.md#보고서)). 표본의 판정이 아니라 도구가 규칙에 붙인 분류로 정한다. 두 층이다.

1. **도구 자신의 분류.**

   | 도구 | 코드 정리 | 기본 목록에 남는 것 | 분류의 출처 |
   |---|---|---|---|
   | ESLint·type-aware ESLint | 규칙의 `meta.type`이 `suggestion`·`layout`인 것(`prefer-const`, `no-useless-escape`, `@typescript-eslint/no-explicit-any` 등) | `meta.type`이 `problem`인 것(`no-useless-assignment`, `no-unreachable`, `no-floating-promises` 등) | 규칙 93개의 `meta.type`을 고정한 표. 표 아래 ESLint 항목 |
   | Clippy | lint 묶음이 `style`·`complexity`·`pedantic`인 것 | `correctness`·`suspicious`, 그리고 `perf`·`restriction`·`nursery`·`cargo` | clippy 0.1.99의 `clippy-driver -W help`가 보이는 묶음(`rustpack/clippy_groups.txt`) |
   | rustc(cargo check·Clippy) | `nonstandard-style` 묶음(`non_camel_case_types`, `non_snake_case`, `non_upper_case_globals`) | 나머지(`dead_code`, `unused_must_use`, `unused_assignments` 포함) | rustc의 lint 묶음 |
   | rustdoc | 모두(문서 주석 링크) | — | 분석기 자체가 문서 검사다 |
   | gofmt | 모두(서식) | — | 분석기 자체가 서식 검사다 |
   | Staticcheck | `S`·`ST`·`QF`(단순화·스타일·빠른 수정) | `SA`(버그), `U1000`(쓰지 않는 코드) | 검사 ID의 접두사. CODEYE 선택은 `SA*`와 `U1000`만 켜므로 지금은 접히는 결과가 없다 |
   | ruff | pycodestyle의 `E`·`W`(`E9` 실행 오류 제외) | pyflakes의 나머지 `F`(정의되지 않은 이름, 형식 문자열 등), `E9`, 저장소가 켠 다른 linter | ruff의 linter 구분 |
   | go vet, errcheck, tsc의 타입 오류, pyright·mypy의 타입 오류, bandit | 없음 | 모두 | — |

   ESLint 항목:
   - 코드 정리의 예는 `prefer-const`, `no-useless-escape`, `no-extra-boolean-cast`, `no-empty-static-block`, `@typescript-eslint/no-explicit-any`, `@typescript-eslint/no-unused-expressions` 등이다.
   - 기본 목록에 남는 것의 예는 `no-useless-assignment`, `no-irregular-whitespace`, `no-unreachable`, `no-unsafe-*`, `no-floating-promises` 등이다.
   - 표는 관리 선택이 켜는 규칙 93개의 `meta.type`을 설치된 `@eslint/js` 10.0.1·`typescript-eslint` 8.73.0에서 읽어 고정한 것이다(`eslint.RuleTypes`).
   - `TestRealESLintRuleTypes`가 설치된 규칙과 맞는지 확인한다.

2. **모든 도구의 쓰지 않는 지역 이름.** 쓰지 않는 지역 변수·인자·import는 도구의 분류와 관계없이 코드 정리다.
   - ESLint `no-unused-vars`·`@typescript-eslint/no-unused-vars`. ESLint는 이를 `problem`으로 분류한다.
   - ruff `F401`·`F841`·`F842`
   - rustc `unused_imports`·`unused_variables`·`unused_mut`
   - tsc `TS6133`·`TS6192`·`TS6196`·`TS6198`·`TS6199`·`TS6205`. CODEYE의 tsc 실행은 `--noUnusedLocals false`라 지금은 나오지 않는다.
   - pyright `reportUnusedImport`·`reportUnusedVariable`

   쓰지 않는 **코드**는 기본 목록에 남는다. Staticcheck `U1000`, rustc `dead_code`, tsc `TS6138`, ESLint `no-unreachable`·`no-unused-private-class-members`, pyright `reportUnusedFunction`이다. 다만 ESLint는 쓰지 않는 함수 선언과 변수를 같은 규칙과 같은 문장으로 보고한다. 그래서 쓰지 않는 함수 선언도 코드 정리로 접힌다.

예외와 순서.

- 도구 자신의 분류를 따른다.
  - CODEYE의 분석기 심각도 표([기본 심각도](#기본-심각도))는 심각도를 정할 뿐 이 구분을 바꾸지 않는다. bandit의 등급을 CODEYE 표가 넘지 않는 것과 같은 원칙이다([A143](decisions/reports.md#보고서)).
  - 그래서 ESLint `no-empty`·`prefer-promise-reject-errors`·`no-case-declarations`(suggestion), ruff `E711`·`E722`·`F842`, clippy `mut_mutex_lock`(style)도 코드 정리다.
- 보안 규칙은 하나뿐인 예외다.
  - 심각도 표가 보안 계열(`injection`, `security_weakness`)로 둔 규칙의 결과는 도구가 무엇으로 분류하든 코드 정리가 아니다. 보안 범주(`security`)의 도구 발견에 묶인 결과도 같다.
  - 예: ESLint는 `no-eval`·`no-implied-eval`·`no-new-func`·`no-script-url`을 `suggestion`으로 분류하지만 코드 정리가 아니다.
  - 코드 정리는 위생이고 보안 규칙은 위생이 아니다. 다른 계열(예외 처리, 스타일 등)에는 예외가 없다.
- 표에 없는 규칙(다른 판의 새 규칙, `codeye/program-diagnostics`, 구문 오류)은 기본 목록에 남는다.
- 다른 참고 이유가 먼저다: 테스트·예제 코드, 저장소가 끈 규칙, 추가 검사, 사용 중단 API, 오탐이 잦은 규칙, 도구 등급 낮음. 코드 정리는 그 뒤에 본다.
- 접을 뿐 지우지 않는다. 코드 정리 결과는 관찰·발견·절의 자리를 그대로 가지고 한 번 펼치면 보인다.

### 규칙 문맥과 소스 안 억제

도구 버전 말고도 진단을 정하는 것이 셋 있다. CODEYE 규칙 선택, 저장소 설정, 소스 안 억제 주석이다.

- run 비교는 사라진 도구 finding을 **양쪽의 규칙 문맥이 알려져 있고 같을 때만** `resolved_observed`로 보고 그 밖은 `absent_unverified`로 둔다(TC-104).
- 모든 팩이 이 계약을 따른다.

보고서 도구 행의 `rule_context`(보고서 builder `4`부터):

| 필드 | 내용 |
|---|---|
| `rule_pack`, `rule_pack_version`, `selection` | envelope `rule_pack`의 id·version·selection |
| `repository_config` | `overridden`(CLI가 저장소 설정을 대체), `honored`(도구가 저장소 설정을 읽음), `none`(설정 없음) |
| `source_suppressions` | `reported`, `honored`, `disabled`, `none` |
| `unreported_suppression_rules` | `reported`인데도 억제를 보고하지 않는 규칙(비면 생략) |
| `config` | `not_read`(`honored`가 아님), `recorded`(읽은 파일을 기록함), `unrecorded`(`honored`인데 `config_files=null`) |
| `config_paths`, `config_digest` | `recorded`일 때만. 읽은 파일이 없으면 `config_paths`는 생략되고 digest만 있다. digest는 SHA-256(`codeye-rule-config-v1\0` + 경로 순으로 각 `path\0sha256\n`)이다. **코드 제외 export에서 뺀다.** 모드와 `config` 상태는 남는다 |

- 문맥이 **알려짐**은 `config`가 `not_read`이거나 `recorded`이고 digest가 있는 경우다.
- 문맥이 없는 행(builder 3 이하 보고서의 go vet 외 분석기)은 **모름**이다.

- 두 실행에서 단일 발견 경로를 처리한 성공 행을 확인할 수 있으면 해당 행들의 문맥을 비교한다.
  - 처리 수에 비해 경로 목록이 짧은 성공 행도 그 파일을 처리했을 수 있어 함께 비교한다.
- 이전 보고서에서 해당 행을 확인할 수 없으면 분석기 전체의 문맥을 비교한다.
- 실행 요약의 도구 차이는 모든 행을 보여 준다.

| 사유 | 조건 |
|---|---|
| `suppressed_in_source` | 현재 쪽 도구가 같은 fp2의 진단을 억제됨으로 보고함. 기준 쪽이 억제로 보고한 진단이 현재 새로 나타나면 `new`에 같은 사유 |
| `rule_context_unknown` | 한쪽이라도 문맥 모름 |
| `rule_context_changed` | 규칙 팩·버전·선택·모드·설정 digest 중 하나가 다름. 차이는 `tool:<analyzer>:rule_context`에 보임(digest는 앞 12자) |
| `source_suppressions_hidden` | 현재 쪽이 `source_suppressions=honored`이거나 그 규칙이 `unreported_suppression_rules`에 있음 |

사유의 우선순위:

1. 위치 미검사(`check_failed`, `location_not_inspected`)
2. 원시 관찰의 억제·활성 진단(`suppressed_in_source`, `active_observation_remains`)
3. 도구 버전(`rules_unknown`, `rules_changed`)
4. 규칙 문맥(`rule_context_unknown`, `rule_context_changed`)
5. `source_suppressions_hidden`

팩이 지킬 규칙:

1. **저장소 설정.**
   - CLI 인자로 저장소 설정을 대체하면 `overridden`이며, 대체되지 않는 설정 항목이 진단에 영향을 주지 않음을 측정해야 한다.
   - 저장소 설정을 읽게 두면 `honored`이고 도구가 실제로 읽은 설정 파일(상속·include 포함)을 모두 `config_files`에 적는다.
   - 열거할 수 없거나 스냅샷 밖 설정(사용자·전역 설정, 설치된 공유 설정 패키지)을 읽을 수 있으면 `null`이다.
   - 열거하지 못하면서 `overridden`이나 빈 목록을 주장하지 않는다.
2. **소스 안 억제.**
   - 도구가 억제된 진단을 표시해 보고할 수 있으면 `reported`로 하고 관찰에 `suppressed=true`를 쓴다.
     - `reported`는 선택한 모든 규칙에서 성립해야 하며 규칙 계열마다 측정한다.
     - 억제를 보고하지 않는 규칙은 `unreported_suppression_rules`에 적는다.
     - 억제된 관찰은 finding이 되지 않고 정적 분석 단계에도 가지 않으며 제약 `source_suppressed_observations`를 남긴다.
   - 억제를 끄고 모든 진단을 받으면 `disabled`, 억제 문법이 없으면 `none`, 어느 것도 할 수 없으면 `honored`다.
   - `honored` 분석기의 사라진 finding은 언제나 `absent_unverified`(`source_suppressions_hidden`)다. 파일 SHA-256 변화만으로는 수정과 억제 주석 추가를 가를 수 없기 때문이다.
3. 규칙 선택이나 그 의미를 바꾸면 `rule_pack.version`을 올린다.

### 탐색 probe

`builtin.Probes(cfg)`가 `pack.ToolProbe` 목록(도구, 분석기 ID, 생태계, 실행 파일, 버전 argv, parser)을 만들고 `discovery.ProbeObserver.Analyzers`로 env.discover에 넘긴다.

- 스냅샷 범위의 생태계(런타임 도구에서 역산)와 `any`에 속한 도구만 다룬다.
- 설정된 도구는 executor로 `<tool> <VersionArgs>`를 실행한다.
  - cwd는 attempt scratch다.
  - 환경은 `PATH=<도구 디렉터리>`·`LANG=C.UTF-8`(Windows는 `SystemRoot`)이다.
  - 제한시간은 30초, 실행 이름은 `<tool>.version`이다.
  - `Interpreter`가 있으면 `<interpreter> <도구> <VersionArgs>`이고 PATH는 interpreter 디렉터리다.
- probe 결과 상태와 사유 코드는 다음과 같다.
  - 설정하지 않은 도구는 `not_probed`다.
  - 실행 파일이 없으면 `not_found`다.
  - 시작·종료·출력 문제는 `probe_failed`와 사유 코드다.
  - interpreter가 없으면 `probe_failed`(`toolchain_not_configured`)이다.
  - 경로가 실행 파일이 아니면 `probe_failed`(`toolchain_unavailable`)이다.
  - 위 두 경우에는 아무것도 시작하지 않는다.
  - 팩이 거부한 경로(예: rustup proxy)도 실행하지 않고 `probe_failed`로 기록한다.
- 결과는 환경 문서 `environment.analyzer_tools`에 쓴다. 선언과 비교하지 않는다.
  - 보고서는 관측 버전에 기록된 정상 probe 실행이 있어야 받아들인다.
  - 버전을 식별하지 못한 실행 파일은 코드에 실행하지 않는다.
- 공유 toolchain은 `builtin.ToolchainProbes(cfg)`가 `discovery.ProbeObserver.Toolchains`로 넘기고 **런타임 관측**(`environment.observations`)으로 기록한다.
  - 설정된 node는 `node.version`으로 실행하고 관측 버전을 선언(`engines.node` 등)과 비교해 판정을 만든다.
  - 설정하지 않으면 `not_probed`와 `tool_not_probed` 제약이다.
  - 범위 생태계의 분석기가 그 toolchain을 필요로 하면 모듈 선언이 없어도 관측하고(`Observed.Needed`), 이 관측은 판정을 만들지 않는다.

### 정적 분석 단계의 입력

- 정적 분석 단계는 `obsdoc.Decode`로 검증한 envelope의 결과를 [번호를 붙여 받는다](EXECUTION.md#단계-하나의-순서). 억제된 관찰은 넣지 않는다. 지표 관찰은 구조 분석 단계가 받는다.
- `related` 위치는 envelope에만 있고 보고서 finding은 주 위치만 보인다.

### 엔진 중복

- 같은 엔진을 두 번 실행하지 않는다(clang-tidy 안의 CSA와 `clang --analyze`, ruff S와 bandit, lizard `-Eduplicate`와 jscpd).
- 서로 다른 엔진이 같은 줄에서 같은 구성을 보고하는 검사는 기준 분석기 쪽을 남기고 추가 깊이 쪽 검사를 선택에서 뺀다.
  - 판단은 고정 fixture에서 두 도구를 함께 실행해 측정한다.
  - 추가 깊이 쪽만 보고한 변형이 있으면 그 검사는 남긴다.
  - 측정은 그 fixture의 구성에 한정되므로 다른 코드에서 다시 고를 때는 규칙 팩 버전을 올린다.
- 남은 같은 줄 보고는 각 task의 관찰로 남고 보고서는 도구 사이에서 자동 병합하지 않는다.
  - 같은 원인인지는 정적 분석 단계의 모델이 판단한다. finding은 도구마다 남는다.
  - 처리 파일은 합집합으로 센다.

## 문서 참조와 오류 반환 검사

- **Go errcheck.** go vet과 같은 패키지 패턴·모듈 캐시·오프라인 빌드 환경으로 호출자가 버린 오류의 위치를 찾는다.
  - `go list`의 실제 선택 파일과 진단 줄을 고정 스냅샷에 연결한다.
  - 코드에 명시적으로 처리한 오류나 활성 빌드에서 제외된 파일을 검사 완료로 보고하지 않는다.
  - 패키지는 `-mod=readonly`로 읽는다.
    - 모듈에 `vendor/modules.txt`가 있으면 go vet·Staticcheck(go 명령의 기본)처럼 `-mod=vendor`로 vendor 디렉터리에서 읽고 `vendor_directory_used`를 남긴다.
    - 선택(`rule_pack.selection`)이 실제 플래그다.
  - 받기를 끈 노드의 캐시에 모듈이 없으면 `go_modules_not_cached`(unsupported)이고 조건은 [받기를 끈 노드의 없는 모듈](analyzers/dependencies.md#받기를-끈-노드의-없는-모듈)과 같다.
  - 그 밖의 패키지 적재 실패는 `errcheck_packages_unavailable`(failed)·`go_packages_unavailable`(unsupported)이다.
- **Rust rustdoc.** 저장소 코드 실행을 허용한 노드에서 `cargo doc --offline --locked --workspace --no-deps`로 현재 빌드 구성의 문서 참조를 확인한다.
  - rustdoc 진단만 남긴다.
  - 생성한 문서의 crate 진입 파일과 실제 진단 위치를 처리 범위에 기록한다.
  - 나머지 하위 모듈의 문서화 여부는 이 결과로 확정할 수 없다.
  - 두 패키지가 같은 이름의 라이브러리를 문서화해 cargo가 workspace를 거부하면(`document output filename collision`, C API 래퍼 crate가 본 crate의 라이브러리 이름을 쓰는 경우), 각 쌍에서 디렉터리가 더 깊은 패키지를 `--exclude`로 빼고 한 번 더 실행한다(`cargo.doc.packages`).
    - 뺀 패키지는 `target.properties.excluded_packages`, 한계 `doc_colliding_packages_excluded`, 선택의 `--exclude`로 남고 그 패키지는 문서화하지 않는다.
  - [A71](decisions/analyzers.md#분석기)

