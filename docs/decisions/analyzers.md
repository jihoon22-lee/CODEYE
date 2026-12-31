# 분석기의 결정

정적 분석 도구를 실행하는 법, 의존성을 받는 법, 심각도를 어떻게, 왜 정했는지 적는다. 내보내기의 기본 상세도(A45)와 pull request 분석(A46)도 여기에 있다. 번호로 찾으려면 [번호 찾아보기](../DECISIONS.md#번호-찾아보기)를 쓴다.

## 분석기

**A19 — 실제 분석기 판정 시점.** (기록 2026-11-18) 워커가 task를 시작한 뒤 모듈·도구 probe에서 미지원 입력이나 정책 제외를 확인할 수 있다. 이때 `running → unsupported/skipped_policy`를 기록한다. 두 상태는 종료 상태이며 성공 수에 포함되지 않는다. 상태 어휘와 기존 DB 행은 유지된다. [분석기](../ANALYZERS.md)

**A22 — 분석기 팩 계약.** (기록 2026-11-18) REQ-007/008/012/013/015와 TC-101·102에 대해 언어 팩은 도구마다 `pack.Analyzer`를 구현하고, deep-review handler는 고정 순서의 `pack.Composite` 하나이며, 모든 팩이 공통 관찰 envelope와 규칙 문맥 계약을 따른다.

- 근거:
  - task key는 분석기 이름 하나가 소유하고 composite는 실행을 소유자에게만 보낸다. go vet은 계획·실행·v0.1 문서를 바꾸지 않고 멤버가 된다.
  - 공통 산출물은 같은 media·버전에 kind `analyzer_observations`를 둔 새 envelope다. go vet의 decoder·예시·보고서 고정값을 건드리지 않기 위해서다.
  - 도구 경로가 없는 노드도 같은 작업을 계획해 `unsupported`로 끝내므로 공백이 보고서와 단계 표시에 남는다.
  - 생태계마다 기준 분석기 하나만 필수이고, capability는 기준 분석기가 probe에 성공할 때만 광고한다.
  - 사라진 도구 finding은 양쪽 규칙 문맥이 알려지고 같을 때만 `resolved_observed`다(TC-104). 억제된 진단을 보고하는 도구는 그것을 관찰로 남겨 `suppressed_in_source`를 가린다.
  - 여러 팩이 쓰는 interpreter는 builtin의 공유 toolchain 표에 한 번 등록한다(첫 항목 `node`). go는 기존 `--go`를 유지한다.
  - 처리 파일 수는 분석기 처리 경로의 합집합이고 finding identity는 공용 `ToolFingerprint`다.
- 대안:
  - go vet 문서를 일반화하는 안: go vet decoder·예시·보고서 고정값을 바꾸게 되어 버렸다.
  - 미설정 도구의 작업을 계획에서 빼는 안: 공백이 보고서와 단계 표시에서 사라져 버렸다.
  - 파일 SHA-256 변화로 수정과 억제 주석을 가르는 안: 둘을 구분할 수 없어 버렸다.
  - 팩마다 interpreter 설정을 두는 안: 세 팩(Python·JS/TS·구조·중복·비밀값)이 서로 다른 의미로 같은 설정을 만들게 되어 버렸다.
- 한계:
  - 억제를 보고하지 못하는 도구(`honored`)와 일부 규칙(staticcheck U1000, 실측)의 사라진 finding은 해결로 보지 않는다.
  - `raw_severity`는 짧은 단어 등급만 보고서 관찰로 옮기고 그 밖의 값은 envelope에만 남는다.
- 자세한 동작: [분석기 팩 계약](../ANALYZERS.md#분석기-팩-계약) · [관찰 envelope](../ANALYZERS.md#관찰-envelope) · [규칙 문맥과 소스 안 억제](../ANALYZERS.md#규칙-문맥과-소스-안-억제) · [공유 interpreter toolchain](../ANALYZERS.md#공유-interpreter-toolchain)

**A23 — 저장소 코드 실행 허가.** (기록 2026-11-18) REQ-002/015와 TC-103에 대해 정적 분석 작업이 저장소가 정한 코드(build script, 설정 프로그램, plugin, proc macro, configure 단계)를 실행하는지는 팩이 계획 시 작업마다 선언하고, 허가는 노드 쪽 설정으로 받아 `Composite.Run`이 dispatch 전에 한 번 집행한다.

- 근거:
  - 선언(`pack.Task.RepositoryCode`)은 manifest와 범위만으로 정해지므로 도구 없는 노드도 같은 선언을 계획한다. 실행은 선언을 넘지 않는다.
  - 허가는 모델 전송 허가와 같은 경로(agent 설정 → job `allow_repository_code` → `analysis.Job.AllowRepositoryCode`)로 온다. 스냅샷과 저장소 설정은 이 값을 올릴 수 없다.
  - 허가가 없으면 프로세스 없이 `unsupported`(`repository_code_not_allowed`)와 not-run envelope로 끝난다. 이 사유가 도구 미설정 사유보다 앞서고 도구 사유는 제약으로 남는다.
  - go vet·staticcheck는 저장소 코드를 실행하지 않는다. Rust 기준 분석은 build script와 proc macro를 실행하므로 허가 없이 `unsupported`다.
- 대안:
  - 팩마다 검사하는 안: 한 팩의 누락을 막을 수 없어 버렸다.
  - 프로젝트 단위·revision 기반 권한 저장소: 이 기록에서는 노드 운영자가 local source root마다 주는 설정(`--repo-code-source-root`)으로 대신했다.
    - 프로젝트별 선택 `run_build_scripts`는 A40 5가 더했다. 그 노드(`--project-analysis-policy`)는 Git 소스에도 프로젝트 선택을 따른다.
    - 운영자가 직접 띄운 기본 노드는 Git 소스에 허가를 주지 않는다.
- 한계: 검사기·플러그인·설치 스크립트·빌드·기존 테스트를 개별로 승인하는 상세 권한 정책은 없다. 설계 계약으로 둔다.
- 자세한 동작: [저장소 코드 실행 허가](../ANALYZERS.md#저장소-코드-실행-허가) · [신뢰와 실행 권한](../EXECUTION.md#신뢰와-실행-권한)

**A24 — C/C++ 팩.** (기록 2026-11-18) REQ-002/006/007/008/013/015/028과 TC-105~107에 대해 기준 분석기는 cppcheck, 추가 깊이는 clang-tidy(Clang Static Analyzer 포함)로 하고, 스냅샷의 compile DB는 실행하지 않는 데이터로만 쓴다.

- 근거:
  - cppcheck(`cpp.cppcheck`, 필수)는 build flag 없이 번역 단위를 읽어 compile DB가 없는 스냅샷에서도 실행된다. clang-tidy(`cpp.clang_tidy`)는 clang frontend로 compile하므로 flag가 필요하다.
  - Clang Static Analyzer는 clang-tidy의 `clang-analyzer-*` 검사로만 실행하고 `clang --analyze`는 실행하지 않는다.
  - compile DB는 추정한 원래 루트 기준으로 작업 사본에 매핑하고 flag는 허용 목록과 값 형식 검사를 거쳐 CODEYE가 scratch에 다시 쓴다. 항목의 compiler·wrapper·plugin·응답 파일·driver 설정은 실행하거나 읽지 않아 두 작업 모두 `RepositoryCode=false`다.
  - 찾지 못한 헤더는 결함이 아니라 범위 공백이고(`missing_include_files`), 처리 파일은 성공한 작업의 번역 단위뿐이다.
  - 저장소 `.clang-tidy`는 inline `--config`가 대체한다. cppcheck는 `--inline-suppr` 없이 실행해 소스 안 억제가 `disabled`이고, clang-tidy NOLINT는 보고하거나 끌 수 없어 `honored`다.
  - 기준 분석기가 같은 줄에서 함께 보고한 것만 보고한 clang-tidy 검사와 bugprone와 겹치기만 한 Analyzer 검사는 측정 후 선택에서 뺐다. clang-tidy만 보고한 변형이 있는 검사는 남겼다.
  - 저장 전에 clang-tidy의 소스 줄과 작업 사본 밖 위치의 진단, cppcheck의 밖 위치 레코드를 지우고 수만 남긴다.
- 대안:
  - clang-tidy를 기준으로 두는 안: compile DB를 커밋하지 않은 대부분의 저장소에서 보고서가 그것만으로 `partial`이 되어 버렸다.
  - compile DB 생성(configure·cmake·bear): 저장소 코드를 실행하므로 이 기록에서는 구현하지 않았다. CMake 프로젝트에 한해 A57이 바꾼다. 없으면 clang-tidy는 `unsupported`(`compile_db_missing`), cppcheck는 include 경로 없는 축소 모드이며 제약으로 표시한다.
  - 축소 모드에서 include 경로를 추측하는 안: 근거 없는 범위 주장이 되어 버렸다.
- 한계: 도구가 운영자 계정이 읽을 수 있는 파일을 읽는 것은 막지 않는다. 막는 것은 저장뿐이고 OS sandbox는 범위 밖이다.
- 자세한 동작: [C/C++ 팩](../analyzers/c-cpp.md#cc-팩) · [compile DB 매핑](../analyzers/c-cpp.md#compile-db-매핑) · [compile DB가 없을 때](../analyzers/c-cpp.md#compile-db가-없을-때) · [C/C++ 규칙 문맥과 억제](../analyzers/c-cpp.md#cc-규칙-문맥과-억제) · [C/C++ 엔진 중복](../analyzers/c-cpp.md#cc-엔진-중복) · [작업 사본 밖 파일 내용의 저장 차단](../analyzers/c-cpp.md#작업-사본-밖-파일-내용의-저장-차단)

**A25 — Python 팩.** (기록 2026-11-18) REQ-002/007/008/012/013/015와 TC-108~110에 대해 기준 분석기는 ruff, 추가 깊이는 mypy·pyright·bandit으로 하고, 네 도구 모두 저장소 설정을 CODEYE 관리 설정으로 통째로 대신한다.

- 근거:
  - ruff는 interpreter 없이 실행되는 단일 바이너리이고 저장소 코드를 실행하지 않으며 의존성 설치와 무관하다.
  - mypy의 경로 형식 plugin은 Python 코드 실행이라 저장소 설정을 따르는 방식(`RepositoryCode=true`)을 두지 않았다. 그래서 모든 task가 `RepositoryCode=false`이고, 밖을 가리키는 설정 값을 읽어 거부할 경로 자체가 없다.
  - 대상 Python 버전은 env.discover 규칙으로 읽어 명시 전달한다. 팩은 discovery 아래에 있어 import할 수 없으므로 reader 셋을 옮겨 쓰고 생성 표본 시험으로 둘이 같음을 고정한다. 선언이 없으면 3.14(`codeye_default`·`python_version_unknown`)다.
  - ruff S 규칙은 bandit과 중복이라 고르지 않는다. 타입 검사기의 ruff 중복 검사와 bandit B613은 끈다.
  - ruff·bandit의 소스 안 억제는 억제를 끈 두 번째 실행과의 차이로 `reported`이고, mypy·pyright는 보고 방법이 없어 `honored`다.
  - 수집 stream에는 소스 줄을 두지 않는다(ruff `--unfixable ALL`, bandit JSON은 scratch 파일이고 관찰은 CSV stdout에서 읽는다). 작업 공간 밖 파일의 진단은 버리고 개수만 남긴다.
- 대안:
  - mypy와 pyright는 서로 대안이다. 둘 다 실행하려면 agent 플래그 `--python-both-type-checkers`를 준다. hello에 선택 필드를 더하는 안은 프로토콜을 바꾸게 되어 버렸다.
- 자세한 동작: [Python 팩](../analyzers/python.md#python-팩) · [저장소 설정과 interpreter](../analyzers/python.md#저장소-설정과-interpreter) · [대상 Python 버전](../analyzers/python.md#대상-python-버전) · [타입 검사기 선택](../analyzers/python.md#타입-검사기-선택) · [Python 엔진 중복](../analyzers/python.md#python-엔진-중복) · [Python 소스 안 억제](../analyzers/python.md#python-소스-안-억제) · [Python 입력 보호](../analyzers/python.md#python-입력-보호)

**A26 — JS/TS 팩.** (기록 2026-11-18) REQ-007/008/012/013/015와 TC-111~113에 대해 기준 분석기는 ESLint 구문 규칙(`javascript.eslint`), 추가 깊이는 tsc와 type-aware ESLint로 하고, 세 작업 모두 저장소 코드를 실행하지 않는다.

- 근거:
  - 스냅샷에 node_modules가 없어 tsc는 실제 저장소에서 대부분 의존성 공백으로 끝난다(실측). 구문 규칙만이 모듈 전반에서 끝까지 실행된다.
  - 저장소 ESLint 설정은 실행 가능한 JS이므로 관리 설정과 `--no-config-lookup`·`--no-inline-config`·빈 suppressions 파일을 쓰고, plugin은 도구 디렉터리 절대 경로로만 읽는다.
  - 의존성 공백이 있는 tsc·type-aware 실행은 실패이며 진단을 모두 보류한다. 공백 실행의 TS2322가 의존성 누락의 결과였다(실측). 저장소 안 파일을 가리키는 import는 공백이 아니다([A180](#분석기)).
  - eslint JSON은 `-o` 파일이 아닌 stdout으로 받는다. `raw_ref`가 기록된 흐름에 묶여야 하기 때문이다.
  - tsconfig는 비신뢰 입력이다. `generateTrace`·`generateCpuProfile`은 값과 무관하게, emit·tsbuildinfo 경로와 읽기 경로 옵션은 스냅샷 밖일 때 거부하고 옵션 이름만 기록한다.
  - 저장소에서 온 위치 인자는 `./` 접두로 넘기고 eslint는 `--` 뒤에 둔다.
- 대안:
  - 공백 코드만 빼고 나머지를 결함으로 내는 안: 나머지 진단도 의존성 누락의 결과여서 버렸다.
  - 스냅샷 안 emit 경로를 모두 거부하는 안: 적용 플래그 아래에서 아무것도 쓰지 않음을 canary로 쟀고, 거부하면 outDir을 쓰는 대부분의 저장소가 tsc 대상에서 빠져 버렸다.
- 한계: 저장소 ESLint 설정을 따르는 실행은 없으므로 저장소가 정한 규칙·plugin의 결과는 보이지 않는다.
- 자세한 동작: [JS/TS 팩](../analyzers/javascript.md#jsts-팩) · [JS/TS 실행](../analyzers/javascript.md#jsts-실행) · [저장소 코드와 tsconfig 검사](../analyzers/javascript.md#저장소-코드와-tsconfig-검사) · [의존성 공백](../analyzers/javascript.md#의존성-공백) · [JS/TS 규칙 문맥과 억제](../analyzers/javascript.md#jsts-규칙-문맥과-억제)

**A27 — Rust 팩.** (기록 2026-11-18) REQ-002/007/008/012/013/015/028과 TC-114~116에 대해 기준 분석기는 cargo check(`rust.cargocheck`), 추가 깊이는 clippy(`rust.clippy`)로 한다. 두 작업 모두 저장소 코드를 실행하므로 노드의 저장소 코드 실행 허가가 있을 때만 실행한다.

- 근거:
  - cargo는 Rust 프로젝트가 있는 노드에 항상 있고 rustc 진단이 빌드가 말하는 사실이다. clippy는 rustup 구성요소라 없을 수 있다.
  - build script·proc macro·저장소 Cargo 설정을 실행하므로 `RepositoryCode=true`다. 허가가 없으면 기준 분석도 `unsupported`(`repository_code_not_allowed`)이고 version probe 밖의 프로세스를 시작하지 않는다.
  - 도구는 toolchain bin 디렉터리의 실제 `cargo`(`--cargo`)와 같은 디렉터리의 `cargo-clippy`(`--clippy`)다. rustup proxy는 저장소의 `rust-toolchain`이 toolchain을 고르고 내려받게 하므로 거부한다.
  - rustc가 build script를 링크하려면 `cc`가 필요한데 toolchain 디렉터리 PATH에는 없다(실측). 새 도구 플래그 없이 기존 `--toolchain-path`에서 시작 시 `cc`를 한 번 찾아 host linker로만 준다. 허가받은 build 코드의 PATH는 A57이 넓힌다.
  - 오프라인(`--offline --locked`)이고 `CARGO_HOME`·target은 task scratch라 의존성은 경로 의존성이나 vendor한 소스뿐이다. 받은 의존성은 A43이 더한다.
  - build target은 host로, rustc wrapper는 비움으로 환경에서 고정한다. 환경이 저장소 `.cargo/config.toml`보다 앞선다(실측).
  - 나머지 저장소 설정(rustflags, `[lints]`, `clippy.toml`)은 따르고 읽은 파일을 `config_files`에 기록한다.
  - 작업 사본 위 디렉터리에 Cargo·clippy 설정이 있으면 `null`이다. 둘 다 조상 설정을 읽기 때문이다(실측).
  - 소스 안 억제는 `honored`다. `#[allow]`가 숨긴 진단을 보고하는 옵션이 없고 `--force-warn`은 숨긴 진단을 표시 없이 일반 경고로 내므로 억제와 구분할 수 없다(실측). 사라진 finding은 해결로 보지 않는다.
  - clippy는 `cargo clippy`가 아니라 `cargo-clippy`로 실행한다. 저장소 `[alias] clippy`가 외부 하위 명령을 가리기 때문이다(실측).
  - `--cap-lints warn`으로 deny lint가 빌드를 실패시켜 의존 crate 검사를 막는 일을 피한다. clippy가 함께 내는 rustc 진단은 cargo check와 같은 집합이라 버린다.
  - cap이 없는 cargo check는 deny lint를 관찰로 남기고 `lints_denied`로 실패한다.
  - unsafe·panic review는 clippy의 allow-by-default lint 여섯 개를 켜서 한다. 모듈은 작업 공간과 별도 앱마다 하나이고(중첩은 A276), `--workspace --all-targets`, 기본 feature, host target이다.
- 대안:
  - 운영자 레지스트리 캐시 플래그: cargo가 오프라인에서도 CARGO_HOME에 쓰므로 읽기 전용 캐시를 줄 수 없어 만들지 않았다.
  - `unwrap_used` 등 더 시끄러운 restriction lint: 테스트 코드에서 쏟아져 켜지 않았다.
- 자세한 동작: [Rust 팩](../analyzers/rust.md#rust-팩) · [Rust 환경](../analyzers/rust.md#rust-환경) · [링커와 `--toolchain-path`](../analyzers/rust.md#링커와---toolchain-path) · [Rust 실행과 lint 수준](../analyzers/rust.md#rust-실행과-lint-수준) · [unsafe·panic lint](../analyzers/rust.md#unsafepanic-lint) · [Rust 규칙 문맥과 억제](../analyzers/rust.md#rust-규칙-문맥과-억제)

**A57 — 저장소 코드 실행 허가 아래의 build 문맥.** (기록 2026-11-23) REQ-002/006/007/015와 TC-285~286에 대해 A24의 compile DB 생성 제외와 A27의 linker 한정 PATH를 바꾼다. 허가가 있으면 CMake configure로 compile DB를 만들고, 허가받은 build 코드의 자식 PATH를 `--toolchain-path`까지 넓힌다.

- 근거:
  - 실제 프로젝트 결함 집합(dev 분할)에서 C/C++ 사례는 compile DB가 없어 clang-tidy·GCC가 실행되지 않고 cppcheck가 축소 모드에서 헤더를 찾지 못했다. C 코드를 빌드하는 build script가 있는 Rust 사례는 모두 `build_script_failed`였다.
  - 스냅샷에 compile DB가 없고 CMake 프로젝트가 있으면 분석기 앞에 `compile-db` 작업을 둔다. 단계는 `build`이고 판정 필수가 아니다.
  - configure는 저장소 코드를 실행하므로 Rust와 같은 허가가 있어야 하고, 없으면 실행 없이 `unsupported`다.
  - 작업 사본에서만 실행하고 build 디렉터리는 `.codeye/compile-db/<n>`이다. configure만 하고 target은 build하지 않는다. FetchContent는 끊고 사용자·시스템 package registry는 읽지 않는다.
  - 실행 전 `CMakeLists.txt`를 manifest 해시와 대조한다. 생성한 DB도 스냅샷 DB와 같은 flag 허용 목록을 지나며 항목 compiler는 실행하지 않는다. cmake·make·ninja는 내려받지 않는다.
  - build script(`cc` crate)와 configure는 C 도구를 이름으로 찾아 절대 경로 하나로는 부족하다. 허가를 받은 작업(cargo check·clippy·rustdoc, `compile-db`)에 한해 PATH를 toolchain 디렉터리 뒤에 `--toolchain-path`로 넓힌다.
  - 이 값은 운영자가 이미 시스템 도구 경로로 정한 값이라 새 설정이 아니다. 의존성 받기(`cargo fetch`)와 허가 없는 분석기는 toolchain 디렉터리 하나 그대로다.
  - 허가 없음·도구 없음·configure 실패는 분석기 제약으로 보이고 분석기는 축소 모드로 남는다. 생성한 DB로 분석한 결과는 `compile_db_source=generated`로 기록한다.
- 대안: Meson·autotools·`bear`로 compile DB를 만드는 일은 하지 않는다. 축소 모드에서 include 경로를 추측하지 않는다는 A24의 결정은 그대로다.
- 한계: 네트워크를 막지 않는다. FetchContent 밖의 configure 중 다운로드(`file(DOWNLOAD)`, `execute_process`의 git·curl, ExternalProject)는 노드 계정으로 실행될 수 있고, OS 수준 차단은 Native 실행의 범위 밖이라 허가로 다룬다.
- 자세한 동작: [compile DB 생성](../analyzers/c-cpp.md#compile-db-생성) · [도구 경로](../ANALYZERS.md#도구-경로) · [Rust 환경](../analyzers/rust.md#rust-환경)

**A28 — 구조·중복·비밀값 팩.** (기록 2026-11-18) REQ-007/008/011/012/013/015/031, NFR-006과 TC-117~119에 대해 lizard(`any.lizard`)·jscpd(`any.jscpd`)·gitleaks(`any.gitleaks`)를 언어와 무관한 추가 깊이 분석기로 둔다. 구조·중복 결과는 결함이 아닌 지표로, 비밀값은 값 없이 위치만 다룬다.

- 근거:
  - 세 작업 모두 `RepositoryCode=false`이고 저장소의 프로그램·plugin을 실행하지 않는다.
  - 지표는 envelope 관찰의 가산 필드 `metric{name, value, threshold, unit}`이다. 활성 관찰(`Active()`)이 아니어서 finding·결함 수·조치 수·모델 입력이 되지 않는다. 보고서는 `summary.metric_observations`로 따로 센다.
  - 새 진단 종류나 별도 산출물을 만들지 않았다. 원시 관찰의 결속(stream·byte 범위)·위치 검증을 그대로 쓰고 `raw_observations`·`unresolved_observations`의 뜻을 바꾸지 않기 위해서다.
  - 위치를 확인하지 못한 지표는 미해결 관찰로 세어 판정을 `inconclusive`로 둔다. 근거가 스냅샷과 맞는지 확인하지 못한 측정값은 깨끗한 판정의 근거가 아니다.
  - 임계값(CCN ≥ 16, 중복 minLines 10·minTokens 100·mode mild, 1,000,000바이트·UTF-8)은 규칙 팩이 고정하고 데이터 디렉터리(숨김·`testdata`·`vendor`·`node_modules`)는 지표에서 빼고 센다. 복잡도는 lizard, 중복은 jscpd만 잰다.
  - 비밀값 엔진은 gitleaks `dir`이다. CODEYE 템플릿이 규칙·파일·줄·열·entropy만 출력하고 `--redact=100`, info 로그를 쓴다. 관찰 문구는 고정이고 식별은 `ToolFingerprint(analyzer, rule, path, "", 고정 문구)`라 비밀값의 hash는 어디에도 두지 않는다. ruff S105·bandit B105와 합치지 않는다.
  - 저장소 설정은 lizard·jscpd가 대체(`overridden`)한다. gitleaks는 `.gitleaks.toml`을 대체하되 끌 수 없는 `.gitleaksignore`를 검증 뒤 digest와 함께 따르고(`honored`), 사본 밖 항목은 값을 기록하지 않고 거부하며, 인라인 allow는 끈다.
  - 모델 입력 선별은 비밀값 작업이 실행 안 됨이나 쓸 수 없음이면 보내되 제약(`model_input_not_secret_screened`)을 남기고, 읽을 수 있는 결과가 보고한 파일은 뺀다. 성공이면 탐지 파일을 뺀다. 쓸 수 없을 때 검토를 건너뛰던 처음 결정은 A41이 바꿨다.
  - 보고서 builder 버전을 "4"로 둔 것은 지표가 없는 보고서의 바이트가 그대로이고, 새 필드가 생략 가능한 가산 필드이며, 이전 revision의 비교 규칙이 바뀌지 않기 때문이다.
- 한계:
  - 열은 gitleaks 8.30.1이 첫 줄 뒤에서 1씩 크게 보고하므로(실측) 기록하지 않는다.
  - builder 버전만으로는 지표 표시 이전·이후를 구분할 수 없다.
- 자세한 동작: [구조·중복과 비밀값 팩](../analyzers/structure.md#구조중복과-비밀값-팩) · [지표는 결함이 아니다](../analyzers/structure.md#지표는-결함이-아니다) · [gitleaks](../analyzers/structure.md#gitleaks) · [비밀값 처리](../analyzers/structure.md#비밀값-처리) · [모델 입력의 비밀값 선별](../analyzers/structure.md#모델-입력의-비밀값-선별)

**A43 — Rust와 JS/TS 의존성 받기.** (기록 2026-11-19) REQ-012/014/015, NFR-006과 TC-200~205에 대해 A42의 틀로 Rust는 공유 `CARGO_HOME`에, JS/TS는 attempt 실행 사본의 `node_modules`에 받는다. Rust 받기는 저장소 코드 실행 허가를 따르고 JS/TS 받기는 허가와 무관하다.

- 근거:
  - Rust는 `cargo fetch --locked --target <host>`로 공유 캐시(`rust/cargo`)에 받고 cargo check·clippy가 그 `CARGO_HOME`을 `--offline`으로 읽는다. `Cargo.lock`이 없으면 `generate-lockfile`로 만든 것을 task 디렉터리에 두고 분석기가 실행하는 동안만 사본에 놓는다. 테스트에도 같은 규칙을 적용한다(A276). 실행 사본에 남기면 작업 사이 되돌리기가 지우고, 뒤 작업이 manifest에 없는 파일을 보게 된다.
  - Rust는 허가가 없으면 아무것도 시작하지 않는다(`dependency_consumers_not_allowed`, 받을 것 없음과 같이 성공 취급). cargo는 받는 동안 저장소 `.cargo/config.toml`을 읽고 받은 crate를 쓰는 분석기는 build script를 실행하므로, 허가 없이 받으면 쓰지 않을 crate를 받는 셈이다.
  - JS/TS의 tsc와 typescript-eslint는 `node_modules` 배치로 모듈을 풀고 공유 캐시를 직접 읽게 할 방법이 없다. 다운로드 캐시만 공유하고(`javascript/{npm,pnpm,yarn}`) 트리는 실행 사본에 만들어 attempt와 함께 지운다. 분석기는 기록의 `installed_dirs`에 적힌 실제 디렉터리만 받아들이고, 출처를 manifest에 묶을 수 없는 다른 `node_modules`는 거부한다.
  - JS/TS 받기는 lifecycle script와 pnpmfile을 끄고 실행해 저장소 코드를 실행하지 않으므로 허가와 무관하다. 허가에 묶으면 Git 저장소는 기본으로 받지 않게 되어 받기의 목적이 없어진다.
  - 관리자는 lockfile로 고른다. lockfile이 정한 버전을 그대로 설치해야 결과가 저장소와 같고, 여러 lockfile은 `packageManager`가 정한다. lockfile이 없으면 npm으로 버전을 고르고 그렇다고 기록한다.
  - 관리자 릴리스·설치 위치·캐시·레지스트리·proxy는 운영자 것이라 명령줄로 정한다. pnpm은 `packageManager`가 적은 릴리스를 모든 명령에서 내려받아 실행하므로(실측) 그것을 끈다.
  - 작업 사본 밖을 가리키는 `file:`·`link:` 의존성은 링크만 지우고 기록한다. 타입 검사기가 링크를 따라 호스트 파일을 읽기 때문이고, 나머지 의존성으로 분석하는 쪽이 사용자에게 낫다. 다만 `package.json`과 lockfile이 스냅샷 밖의 `file:`·`link:`·`portal:` 경로를 적으면 패키지 관리자가 그 경로에 설치해 원본 밖 경로에서 install이 실행되므로 설치하지 않는다(`local_dependency_outside_project`).
  - 버전 고정 공백 `dependency_versions_not_pinned`은 받았을 때(`prepared`·`partial` 기록)만 단다. 받기 전에 건너뛴 기록의 `pinned=false`는 이번에 버전을 고른 것이 아니다.
- 대안:
  - yarn 2 이상과 bun은 받지 않는다(`lockfile_format_unsupported`). 시험하지 않은 형식을 다른 관리자로 설치하면 lockfile과 다른 트리가 된다.
  - 밖을 가리키는 로컬 의존성만 빼고 설치하는 안: 드문 경우여서 처리하지 않았다.
  - 패키지 관리자를 분석기 도구 표(`analyzer_tools`)에 넣는 안: 분석기 구성이 모르는 이름을 따로 걸러야 하고 다음 생태계가 그 예외를 또 더하게 된다. npm·pnpm·yarn은 uv·python과 같은 한 갈래(`--npm`·`--pnpm`·`--yarn`, hello `dependencies.package_managers`)다.
- 자세한 동작: [의존성 준비](../ARCHITECTURE.md#의존성-준비) · [Rust 받기](../analyzers/dependencies.md#rust-의존성-받기) · [JS/TS 받기](../analyzers/dependencies.md#jsts-의존성-받기) · [한계](../analyzers/dependencies.md#의존성-받기의-한계)

**A44 — Python 의존성 받기.** (기록 2026-11-19) REQ-007/014/015, NFR-006과 TC-210~218에 대해 A42의 틀로 wheel만 받고, 저장소의 선언을 CODEYE가 다시 써서 설치하며, 버전이 모두 고정됐을 때만 트리를 공유한다.

- 근거:
  - sdist를 빌드하면 저장소가 적은 패키지의 `setup.py`·build backend를 실행하게 되므로 pip `--only-binary=:all:`, uv `--no-build`로 받는다. wheel이 없는 요구사항은 빼고 다시 설치해 `partial`로 남긴다(최대 3번 더). 모듈 전체를 실패시키면 wheel 하나 때문에 나머지 패키지가 모두 빠진다(httpx의 `mkautodoc`, 실측).
  - 저장소의 requirements 파일을 설치 도구에 그대로 넘기면 저장소가 `--index-url`·`--find-links`·editable·로컬 경로로 설치 대상을 정한다. 요구사항 줄을 허용 목록으로 읽어 CODEYE의 파일을 쓰고, 나머지는 `dropped_inputs`에 사유와 함께 남긴다. index는 운영자 값뿐이다.
  - `pyproject.toml`은 운영자 interpreter의 `tomllib`로 `-I -S`·stdin으로 읽는다. Go 쪽에 TOML parser 의존성을 더하지 않기 위해서다. `uv.lock`은 uv의 `export --frozen --offline`으로만 읽는다.
  - mypy는 `--python-executable`에 운영자 interpreter와 받은 site-packages를 묶은 scratch 가짜 venv를 주어 PEP 561 규칙대로 읽는다(httpx `import-not-found` 63 → 2). pyright는 interpreter 없이 `venvPath`/`venv`로 같은 트리를 읽는다.
  - 받은 트리의 `*.pth` import 줄과 `sitecustomize`·`usercustomize`는 그 interpreter의 `site`가 실행하므로 받은 직후 지우고 `interpreter_startup_hooks_removed`를 남긴다. 받은 패키지의 다른 코드는 import하지 않는다.
  - 버전이 모두 고정됐을 때(`uv.lock` 또는 모든 줄 `==`)만 요구사항·interpreter·설치 도구·index로 정한 key의 공유 트리를 쓴다. 고정이 아니면 같은 선언이 run마다 다른 패키지를 받으므로 attempt 트리로 두고 attempt와 함께 지운다. 그래서 Python 분석기는 A42와 달리 attempt 캐시 기록도 쓴다.
  - 받기가 꺼진 노드에서 Python 타입 검사기는 성공하므로 `dependency_unavailable`로는 공백이 생기지 않는다. 그래서 coverage의 `import_unresolved`와 `third_party_packages_not_installed`를 `dependencies_not_fetched`의 조건으로 더했다.
- 대안:
  - `MYPYPATH`에 site-packages를 주는 안: 실측에서 실패했다. mypy가 `mypy_extensions`를 stdlib 그림자로 거부하고(exit 2), 그 파일을 지우면 제3자 stub 안의 오류를 보고하며 `import-untyped`를 숨겼다.
  - 분석 대상 버전의 interpreter를 내려받는 안: 조용한 외부 다운로드라 하지 않는다(uv `UV_PYTHON_DOWNLOADS=never`).
- 한계:
  - 트리는 운영자 `--python`의 버전·플랫폼으로 풀리므로 분석 대상 버전과 다를 수 있다. uv를 써도 `--python`이 필요하다.
  - mypy가 가짜 venv를 통해 운영자 interpreter를 한 번 실행한다. 운영 체제의 `sitecustomize`(예: Debian)는 운영자 interpreter의 것이라 그대로다.
- 자세한 동작: [Python 받기](../analyzers/dependencies.md#python-의존성-받기) · [import·stub 공백](../analyzers/python.md#importstub-공백) · [의존성 준비](../ARCHITECTURE.md#의존성-준비)

**A45 — 보고서 Markdown·HTML은 요약 보기를 기본으로 한다.** (기록 2026-11-19) REQ-009/012/027, NFR-007/008과 TC-220, TC-223~225에 대해 다음을 확정한다.

- 근거:
  - 첫 자체 분석의 보고서 Markdown이 19,096줄이었다.
  - 요약 보기는 렌더링이라 저장 본문·digest·JSON을 바꾸지 않고, 이전 리비전도 같은 요약으로 보인다. 요약의 경로 판단은 경로 규칙만 쓴다.
- 대안: 보고서 본문에 요약을 저장하는 안은 같은 사실을 두 번 저장하고 표시 규칙을 바꿀 때마다 builder를 올려야 한다.
- 자세한 동작: [내보내기 상세도](../REPORT.md#내보내기-상세도)

**A46 — GitHub pull request 분석과 결과 댓글.** (기록 2026-11-20) REQ-024/025, NFR-006과 TC-227~236에 대해 pull request는 run을 넣을 때 controller가 한 번 고정하고, 결과 댓글은 선택이고 PR마다 하나다. 개인 모드의 token 출처(`gh` 로그인 등)와 개인·서버 모드 구분은 A53·A54가 플랫폼 GitHub 계정으로 대체했다. 단계가 볼 범위는 A229가 정한다.

- 근거:
  - controller가 GitHub API로 base/head SHA, head 저장소, 변경 파일·상태·변경 줄을 읽어 `runs.pull_request`(migration 12, 바꾸지 않음)에 쓰고, 노드는 `refs/pull/N/head`를 받아 고정 SHA를 확인한다. 노드가 API를 부르게 하면 token이 API용으로도 노드에 가고 run의 사실이 attempt마다 달라질 수 있다. idempotency digest는 보낸 body만 다뤄 같은 키의 반복이 GitHub 상태에 따라 충돌로 바뀌지 않는다.
  - token은 해당 호스트와 두 경로(소스 확보, API client)에만 간다. API client는 redirect를 따르지 않고 다른 origin의 page 주소를 쓰지 않는다.
  - 보고서는 발견·진단을 변경된 줄·변경 파일·기존 코드로 나누고, patch가 없는 파일은 파일 단위로 센다.
  - 결과 댓글은 기본 끔이고 프로젝트마다 기억한다(`analysis.comment_on_pull_request`). 보고서 게시 transaction이 outbox 행을 만들고 controller가 lease로 게시한다. 실패는 run의 댓글 상태로만 남고 분석 상태를 바꾸지 않는다. 본문은 구조화된 보고서에서만 만들어 코드·도구 원문·증거·비밀정보를 싣지 않는다. dry run은 같은 렌더러로 GitHub에 쓰지 않는다.
  - 새 push는 사용자가 다시 요청하고, 그 run의 비교 기준은 같은 pull request의 이전 run이다. 외부 fork의 PR도 같은 정책으로 분석하며, 저장소 코드를 실행하는 분석은 Git 프로젝트에서 기본 끔(A40)이라 자동으로 실행되지 않는다.
- 대안:
  - credential helper를 여는 안: 사용자 설정의 helper를 부르게 되어 A16의 사용자 Git 설정 차단과 맞지 않는다.
  - 한 사람의 token을 서버가 모든 사용자에게 쓰는 안: 권한 경계가 그 사람의 권한이 된다.
  - pull request를 주기적으로 확인하는 polling: 만들지 않았다.
- 자세한 동작: [GitHub 연결](../GITHUB.md#pull-request-분석) · [결과 댓글](../GITHUB.md#결과-댓글) · [PR 보고서](../REPORT.md#pull-request-보고서) · [보안](../SECURITY.md)

**A42 — 의존성 받기.** (기록 2026-11-19) REQ-004/014/015, NFR-006과 TC-194~199에 대해 분석기가 import를 풀 수 있도록 분석 전에 모듈마다 의존성을 받고, 분석기는 그 뒤에도 오프라인으로 받은 캐시만 읽는다.

- 근거:
  - import를 풀지 못하면 타입 검사가 실패하고(`dependency_unavailable`) 그 모듈의 정적 분석은 비어 있다. 운영자가 캐시를 미리 채우게 하는 대신 받는다. 받는 단계와 읽는 단계를 나눠, 받기가 실패해도 분석기의 실행 경로와 실패 사유는 받기가 없을 때와 같다.
  - 프로젝트 선택 `fetch_dependencies`(기본 켬, 로컬·Git 모두)와 노드 운영자 스위치가 둘 다 켜져야 한다. 노드 스위치는 `--dependency-fetch`이고, `codeye up`이 띄운 에이전트는 켬이다.
  - 분석 품질을 기본으로 두고 네트워크 접속은 노드 운영자가 끌 수 있다.
  - 빌드 스크립트와 달리 Git 저장소도 기본 켬인 것은 받기가 저장소 코드를 실행하지 않고 go.sum으로 검증하기 때문이다. 남는 영향은 모듈 이름이 proxy에 알려지는 것이다([보안](../SECURITY.md#소스와-네트워크)).
  - 받기 task는 탐색과 검토 사이에 계획해 검토 요청 바이트를 바꾸지 않고, 꺼져 있으면 task를 계획하지 않는다. key 접미사를 분석기의 모듈 key와 같게 해 분석기가 자기 key로 기록을 찾는다.
  - 받기 task는 `required=false`다. 레지스트리가 느리거나 실패하면 그 task만 끝나고 분석은 계속한다. 받지 못해 분석기가 실패하면 그 분석기 task가 판정에 반영되고, 받기 실패를 따로 넣으면 같은 원인을 두 번 센다.
  - 받는 도구가 받을 수 있는 만큼 받고 실패한 항목과 사유를 남긴다(`partial`). 거부는 동작할 수 없는 경우(받는 도구 없음, snapshot 밖 `replace`)뿐이다.
  - Go는 `-modfile`로 task 디렉터리의 go.mod·go.sum 사본을 쓴다(사본은 `.mod` 확장자가 있어야 한다, 측정). 실행 사본과 snapshot이 그대로라 go vet의 drift 검사가 유지된다. 받는 동안 사본 go.sum이 바뀌면 `go_sum_incomplete`로 실패한다. 분석기가 `-mod=readonly`라 그 모듈을 쓰지 못하기 때문이다.
  - 받은 캐시는 run이 끝나도 남겨 다음 run이 다시 받지 않게 하고 cache 저장 영역에 센다.
- 대안:
  - VCS 직접 접근(`direct`)을 여는 안: 저장소가 정한 주소로 git을 실행하게 된다.
  - lockfile을 미리 훑어 레지스트리 밖 출처를 거부하는 안: 받는 도구가 받을 수 있는 만큼 받고 사유를 남기는 쪽을 택했다.
- 한계:
  - 내려받기 크기는 주기적으로 재는 soft 제한이다. 정확한 상한은 OS quota가 필요해 Native 실행에서 둘 수 없다.
  - 공유 캐시는 자동으로 지우지 않는다(저장 영역의 다른 데이터와 같은 이유).
  - 새 필드는 꺼짐일 때만 저장하고 없으면 켜짐으로 읽으므로 이전 바이너리도 켜짐 기록을 읽는다. 꺼짐 기록은 이전 바이너리에서 "모두 끔"이 되니 그 경우 바이너리를 맞춘다.
- 자세한 동작: [의존성 준비](../ARCHITECTURE.md#의존성-준비) · [Go 의존성 받기](../analyzers/dependencies.md#go-의존성-받기) · [보고서 공백](../REPORT.md#분석-범위와-한계)

**A41 — 실제 저장소에서 한 단위가 작업 전체를 실패시키지 않게.** (기록 2026-11-19) REQ-007/008/009/013/014/015/031, NFR-006/008과 TC-189, TC-191~193에 대해 작업 사이에 작업 사본을 되돌리고, 쓸 수 없는 비밀값 선별은 미선별로 다뤄 검토를 건너뛰지 않으며, 파일마다 해석하는 도구는 구문 분석하지 못한 파일만 뺀다. 비밀값 작업이 쓸 수 없을 때 검토를 건너뛰던 규칙(A28의 모델 입력 선별 항목, A37의 선별 관문 항목)을 바꾼다.

- 근거:
  - 한 attempt의 작업이 작업 사본 하나를 차례로 쓰므로, Rust build script가 고쳐 쓴 소스가 뒤의 lizard·jscpd·gitleaks를 `workspace_drift`로 실패시켰다(실측). 그래서 워커가 작업마다 사본을 스냅샷 내용으로 되돌린다. 자기 실행 중에 사본을 바꾼 작업은 그대로 `workspace_drift`다.
  - 비밀값 작업이 실패하거나 부분 결과이면 검토 전체가 건너뛰어져 실제 저장소에서 검토 70개가 실행되지 않았다(실측). 그래서 미선별과 같이 다룬다. 기본 읽기 필터만 거친 입력을 보내고 기록·보고서가 `model_input_not_secret_screened`와 쓸 수 없던 작업·사유를 밝힌다. 읽을 수 있는 결과가 보고한 파일은 계속 뺀다. `secret_screen_failed`는 이전 worker의 기록을 읽기 위해서만 남는다.
  - 파일마다 따로 해석하는 도구(ruff·mypy·pyright·bandit, ESLint)는 구문 분석하지 못한 파일을 처리 파일에서 빼고 `unparsable_files_not_analyzed`를 남긴 채 성공한다. bandit은 위치를 주지 않아 파일 이름을 대상 속성 `unparsable_files`로만 남긴다.
  - mypy는 첫 구문 오류에서 멈추므로 그 파일을 빼고, 남은 파일이 import해도 멈추지 않게 그 모듈을 `follow_imports = skip`으로 두고 다시 실행한다(최대 32회, 재실행은 작업 제한시간의 남은 시간만 쓴다).
- 대안:
  - 작업마다 새 사본을 복사하는 안: 큰 저장소에서 작업 수만큼 복사가 는다.
  - 분석기마다 drift를 무시하는 안: manifest 파일이 바뀐 사본을 분석하게 된다.
  - 다른 parser로 구문 오류 파일을 미리 거르는 안: 그 문법 판정이 mypy 대상 버전과 다를 수 있다.
  - 프로그램·번역 단위·패키지를 함께 검사하는 도구(tsc, cppcheck·clang-tidy, go vet·Staticcheck, cargo)에도 적용하는 안. cppcheck는 A150이 바꿨다.
    - tsc는 구문 오류가 있으면 타입 검사를 하지 않고, 파일을 빼도 import로 다시 들어온다.
    - C/C++ 단위 실패는 대개 빌드 설정 문제다.
    - Go·Rust는 컴파일하지 못한 패키지에 기대는 패키지의 결과도 불완전하다.
- 한계:
  - 구문 오류가 있는 파일은 처리 파일이 아니다. 위 단위 검사 도구의 단위 오류는 그대로 실패다.
- 자세한 동작: [작업 사본 되돌리기](../ANALYZERS.md#실행-규칙) · [종료 등급과 결과](../ANALYZERS.md#종료-등급과-결과) · [Python 결과 판정](../analyzers/python.md#python-결과-판정) · [모델 입력의 비밀값 선별](../REVIEW.md#모델-입력의-비밀값-선별)

**A150 — PMD와 cppcheck도 구문을 해석하지 못한 파일만 뺀다(A41의 한계를 바꾼다).** (기록 2026-12-12) REQ-007/008/013과 TC-1315~TC-1316에 대해 다음을 확정한다.

- 이유: 실제 저장소의 실행 결과에서 두 도구가 일부 파일 때문에 나머지 결과까지 버렸다.
  - 운영 소스의 release로 읽은 시험 파일이 더 새 문법을 써서 PMD 작업 셋이 `pmd_processing_errors`로 실패했다. 한 모듈은 파일 17개의 구문 오류 때문에 위반 346건을 버렸다.
  - cppcheck가 모르는 시험 매크로를 쓰는 파일 24개 때문에 나머지 단위의 결과까지 `translation_unit_errors`로 버렸다.

- 근거:
  - 두 도구 모두 파일(번역 단위)마다 따로 해석한다. 한 파일의 구문 오류는 다른 파일의 결과를 바꾸지 않는다. A41이 Python 도구와 ESLint에 준 규칙과 조건이 같다.
  - 실측: PMD 7.29.0은 핵심 모듈 214개 파일에서 구문 오류 17개를 뺀 목록으로 다시 돌려도 위반이 같았다. cppcheck 2.22.0은 fixture의 구문 오류 단위가 있을 때와 없을 때 다른 단위의 관찰 3건이 같았다.
  - 해석하지 못한 파일은 처리 파일이 아니다. PMD는 단위 `java_unparsable_files`, cppcheck는 단위 상태 `failed_parse`로 세고, 둘 다 제약 `unparsable_files_not_analyzed`와 대상 속성 `unparsable_files`(256바이트 안의 이름과 `+N more`)를 남긴다. 보고서는 그 파일을 분석했다고 말하지 않는다.
  - 구문 오류는 관찰로 만들지 않는다. 두 도구의 구문 오류는 대개 코드 결함이 아니라 도구가 그 문법(다른 Java release, 모르는 매크로)을 읽지 못한 것이다. Opengrep의 `incomplete_files`(A60)와 같은 처리다.
  - 성공한 envelope에는 tool error가 없어야 하므로 성공할 때 cppcheck의 `parse_error` tool error는 싣지 않는다. 원문은 저장된 stream에 그대로 있다. 다른 이유로 실패한 작업은 전처럼 싣는다.
  - PMD의 종료 코드 5는 처리 오류가 있다는 뜻이므로(7.29.0 실측) 구문 오류만 있는 보고서와 함께일 때 받아들이고, 보고서와 어긋나면 `exit_status_mismatch`다.
- 대안:
  - clang-tidy·GCC analyzer에도 적용하는 안: 컴파일 실패는 대개 빌드 설정(헤더, 플래그) 문제이고 한 단위만의 일이 아니다. A41의 판단을 그대로 둔다.
  - PMD에 시험 소스의 release(`maven.compiler.testRelease`)를 따로 주는 안: 그 경우는 줄지만 구문 오류 파일이 있는 다른 저장소는 그대로다. 이 결정과 함께 쓸 수 있고 여기서는 하지 않았다.
  - 구문 오류를 그 파일의 관찰로 올리는 안: 도구의 문법 한계가 코드 결함처럼 보고된다.
- 한계:
  - 단위를 가리키지 않는 cppcheck 구문 오류, 분석된 단위가 하나도 없는 실행, PMD의 규칙 실행·구성 오류와 선택하지 않은 파일의 오류는 전과 같이 실패다.
  - 분석된 단위가 없는 까닭이 나머지 단위의 include 누락이면 cppcheck의 실패 사유는 `translation_unit_errors`가 아니라 `missing_include_files`다.
  - 구문 오류가 실제 결함인 파일도 관찰 없이 빠진다. 그 사실은 제약과 속성으로만 보인다.
- 규칙 선택·도구 플래그·규칙 팩 ID는 같다. 같은 입력에서 달라지는 것은 전에 `failed`였던 작업이 나머지 파일의 관찰과 함께 성공하는 것뿐이므로 규칙 팩 버전은 올리지 않는다.
- 자세한 동작: [종료 등급과 결과](../ANALYZERS.md#종료-등급과-결과), [cppcheck](../analyzers/c-cpp.md#cppcheck), [Java 팩](../analyzers/java.md#java-팩)

**A60 — SARIF 입력 어댑터와 CODEYE 규칙의 Opengrep 파일 안 taint 팩.** (기록 2026-11-25) REQ-007/008/012/013, NFR-006과 TC-289~291·304~306에 대해 SARIF는 팩이 실행한 도구의 출력만 읽는 입력 형식으로 구현하고, 추가 깊이 분석기 `any.opengrep`은 CODEYE가 쓴 규칙 팩 `codeye-taint`로 한 파일 안의 요청 입력 흐름만 주장한다.

- 근거:
  - 외부 SARIF를 올려 결과로 받으면 실행 기록·규칙 문맥·원시 stream 근거가 없는 관찰이 생기고, 기존 CI 결과 수집을 하지 않는 제품 방향과 맞지 않는다. 모델링한 부분집합 밖의 입력은 0건이 아니라 형태 오류다.
  - 엔진은 Opengrep 2.0.0(LGPL-2.1)이고 규칙 35개(여섯 언어의 요청 입력 출발점과 명령·경로·SQL·SSRF·역직렬화·코드 평가·HTML 출력 위험 호출)는 CODEYE가 새로 썼다. 바이너리는 운영자가 설치하고 없으면 `tool_not_configured`다.
  - `--taint-intrafile`만 켜고 `--enable-interfile`은 켜지 않는다. 파일 사이 흐름을 분석했다고 표시하지 않으며 `intra_file_flows_only`·`request_input_sources_only`를 항상 남긴다.
  - scan 한 번이 stdout에 SARIF(관찰의 근거)를, scratch에 JSON 사본을 쓴다. SARIF에는 검사한 파일 목록이 없고 오류 경로가 문구 안에만 있어, 처리 파일과 파일별 오류는 JSON 사본에서 읽고 결과 집합을 대조한다.
  - 넘긴 파일에 오류가 있으면 그 파일만 처리 파일에서 빼고 작업은 실패시키지 않는다. 파일 하나 때문에 분석기 전체를 잃지 않으면서 깨끗하다고 과장하지도 않는다. `executionSuccessful`은 문법 오류가 있어도 true라(측정) 완전성의 근거가 아니다.
  - 파일을 명시해 넘기므로 저장소 `.semgrepignore`·`.gitignore`가 적용되지 않는다(측정). 그래서 `repository_config=overridden`이고, 도구가 적용하고 SARIF가 알리는 `nosemgrep`·`nosem`은 `source_suppressions=reported`다.
  - 흐름 단계는 관련 위치 종류 `tool_flow_step`으로 보고서까지 싣고, 단계 문구는 코드를 인용하지 않는 고정 문장이다. 원시 SARIF에는 소스 조각이 남으므로 `tool_output_holds_source_text`를 기록한다.
  - 어댑터는 쓰는 문구만 검사한다(쓰지 않는 문구의 검사로 civetweb 스캔 전체를 잃었다). 대신 해석을 바꿀 수 있는 입력은 거부한다. 대소문자만 다른 키, 허용 기준 ID를 다시 정의한 `originalUriBaseIds`, 팩과 다른 `columnKind`, 시작 줄 없는 위치가 그렇다.
  - `rule_pack.selection`은 그 실행이 불러온 규칙 파일만 적는다. 전체를 적으면 Python만 있는 저장소와 Go만 있는 저장소의 실행이 같은 규칙 문맥으로 보인다.
  - 같은 fixture에 bandit·ESLint·go vet·Staticcheck·errcheck·SpotBugs·clang-tidy·cppcheck를 실행했더니 모든 규칙에 다른 도구가 보고하지 않는 변형이 있어 규칙을 하나도 빼지 않았다.
  - 명령·SQL·경로·코드 평가·역직렬화·HTML 규칙은 `injection` 계열, SSRF는 `security_weakness` 계열이다. 기본 심각도는 규칙의 상한(`Cap`)으로 medium·low로 낮춘다. 실제 애플리케이션 27개의 진단 10건 중 실제 흐름이 0건이라 계열 등급을 뒷받침하는 측정이 없다. 검증이 지지한 분류 묶음은 자기 심각도를 가진 모델 finding이 된다.
  - 규칙은 개발·보고 전용으로 나눈 측정의 개발 부분으로만 고치고, 고친 규칙이 생기면 팩 버전을 올린다(지금 v2). 새 출발점·위험 호출·정리 함수마다 양성·음성 fixture를 둔다.
- 대안:
  - 외부에서 만든 SARIF를 올려 받는 안: 위 이유로 만들지 않았다.
  - Semgrep 레지스트리 규칙과 라이선스가 확인되지 않은 규칙 집합: Semgrep Rules License v1.0 때문에 쓰지 않았다.
  - SARIF와 JSON을 따로 두 번 실행하는 안: 시간이 두 배이고 두 실행 사이에 결과가 달라질 수 있다.
  - 중복 규칙을 빼는 안: 위 측정 때문에 하지 않았다.
  - 기본 심각도 상한을 올리는 안: 실제 애플리케이션의 보고 전용 근거가 있을 때 한다.
- 한계:
  - 파일 사이 흐름, 요청 입력 밖의 출발점, 규칙이 모르는 API는 찾지 않는다.
  - 실제 프로젝트 결함 집합 dev 분할 11건(범위 파일 509개)에서 진단은 0건이었고 결함 줄 적중은 전후 모두 1/11이다. 이 측정은 v1 규칙으로 했다.
  - 규칙을 고치는 동안 보고 전용 자료가 일부 보여 분할이 지켜지지 않았다. 그 자료는 모두 개발 숫자로 세고 처음 보는 자료를 최종 보고 전용으로 따로 정했다([측정](../analyzers/opengrep.md#opengrep-규칙-측정)).
- 자세한 동작: [Opengrep 패턴·taint 팩](../analyzers/opengrep.md#opengrep-패턴taint-팩) · [SARIF 입력 어댑터](../ANALYZERS.md#sarif-입력-어댑터) · [규칙 문맥과 억제](../analyzers/opengrep.md#규칙-문맥과-억제) · [엔진 중복](../analyzers/opengrep.md#엔진-중복) · [기본 심각도](../ANALYZERS.md#기본-심각도)

**A61 — 도구 finding의 심각도는 분석기 팩의 표가 정한다.** (기록 2026-11-25) REQ-007/009/011/012/013, NFR-007과 TC-292, TC-300에 대해 다음을 확정한다.

- 정한 것:
  - 분석기 팩마다 규칙 계열 표가 도구 finding의 기본 심각도(`info`~`high`, `critical` 제외)를 정한다.
- 근거:
  - 표는 구조화 데이터(분석기 ID, envelope의 규칙 팩 ID·버전, 규칙 ID, 원시 등급)만 읽고 모델은 심각도를 정하지 않는다. 표에 없는 규칙, 표가 없는 분석기, 표의 규칙 팩 버전 목록에 없는 envelope은 `low`다. envelope의 규칙 팩 버전은 올리지 않았다. run 비교의 규칙 문맥(TC-104)이 그 버전에 묶여 있어 표만 바꿔도 이전 실행과의 비교가 끊기지 않게 하기 위해서다.
  - 발견 순위(PR 댓글, 요약의 우선순위, 보조 경로 발견 목록)는 검증 상태를 먼저 본다. 표가 도구 finding에 `high`를 줄 수 있어, 심각도를 먼저 보면 미검토 도구 finding이 지지된 발견을 짧은 목록 밖으로 밀어내기 때문이다.
  - run 비교에서 두 쪽이 다른 표를 썼으면 도구 finding의 심각도 차이는 발견의 변경이 아니라 도구 문맥 차이 `tool:<analyzer>:severity_table` 하나로 보고한다. 위치·규칙·메시지가 같은 진단들의 원시 등급이 다르면 한 도구 finding은 그중 높은 기본 심각도를 쓴다.
- 자세한 동작: [기본 심각도](../ANALYZERS.md#기본-심각도)

**A62 — 시험·예제 등 배포 코드가 아닌 경로의 도구 진단은 기본 심각도를 낮춘다.** (기록 2026-11-25) REQ-007/009/011/013, NFR-007과 TC-301, TC-303에 대해 다음을 확정한다. A61의 기본 심각도 표를 보완한다.

- 정한 것:
  - 도구 진단의 파일이 시험·예제·벤치마크·생성물·외부 코드 경로이면, 규칙 계열의 표 심각도를 그 계열의 "배포 코드가 아닌 경로" 등급으로 낮춘다.
  - 경로의 종류는 파일 경로만 보는 공용 규칙(`record.PathClass`) 하나가 정한다.
- 자세한 동작: [기본 심각도(경로 규칙)](../ANALYZERS.md#기본-심각도)

**A67 — GCC 분석의 복잡도 한도는 그 단위의 한계이고, 끝까지 분석한 단위를 실패로 만들지 않는다.** (기록 2026-11-26) REQ-007/008/012, NFR-006과 TC-320에 대해 다음을 확정한다. 이유: 실제 C 프로젝트의 분석기만 실행에서 GCC 작업이 모두 `gcc_analyzer_too_complex`로 실패했고, 끝까지 분석한 단위가 있어도 처리 파일이 0이었다([평가 결과](../EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)).

1. **단위 상태.** `-Wanalyzer-too-complex`를 낸 단위는 `partial_too_complex`다. GCC는 한도에 걸린 지점의 경로만 더 따라가지 않으므로 그 단위에서 찾은 진단은 관찰로 남는다. 끝까지 분석하지 않았으므로 처리 파일은 아니다.
2. **작업 상태.** 끝까지 분석한 단위가 하나라도 있으면 작업은 성공이고, 한계 `gcc_analyzer_too_complex`와 `target.properties.units_too_complex`를 남긴다. 모든 단위가 한도에 걸리면 `failed / gcc_analyzer_too_complex`다.
   - 관찰 envelope 계약은 처리 파일 없는 성공을 받지 않는다. 아무것도 끝까지 분석하지 않은 깨끗한 결과로 읽히기 때문이다. Opengrep·gitleaks·lizard도 처리 파일이 없으면 성공하지 않는다.
   - 이 계약은 바꾸지 않았다. 그래서 번역 단위 하나짜리 C 프로젝트에서 그 단위가 한도에 걸리면 작업은 전처럼 실패한다.
   - 다른 단위의 컴파일 실패·시간 초과·출력 오류는 그대로 작업을 실패시키고 그 사유가 앞선다.
3. **채택하지 않은 안.**
   - 한도에 걸린 단위를 처리 파일로 세는 안: GCC가 끝내지 않은 범위를 주장한다.
   - 탐색 한도를 올리는 안(`--param analyzer-bb-explosion-factor`, `analyzer-max-svalue-depth`, `-fanalyzer-call-summaries`): 같은 사례에서 한도 경고가 사라진 파일이 하나뿐이어서 GCC 기본값을 유지했다.
   - 이전처럼 작업 전체를 실패시키는 안: 끝까지 분석한 단위의 결과를 버린다.
4. **게시 규칙은 그대로다.** 메모리·`FILE` 누수, 이중 해제, 해제 뒤 사용, 널 역참조 계열 `-Wanalyzer-*` 열두 규칙을 더한 별도 규칙 팩 버전으로 같은 사례를 다시 쟀다. 더 나온 진단은 모두 시험 코드에 있었고 배포 코드에는 없었다. 시험 코드의 진단은 대부분 시험 framework의 단언 매크로가 실패 시 돌아오지 않는다는 것을 GCC가 모르는 데서 나온 오탐이었다. 배포 코드의 정밀도 표본이 없으므로(0건) 규칙 팩은 파일 디스크립터 일곱 규칙 v1로 두고 기본 심각도도 바꾸지 않았다.

[GCC 파일 디스크립터 검사](../analyzers/c-cpp.md#gcc-파일-디스크립터-검사)

**A68 — compile DB에 없는 C/C++ 소스에 다른 항목의 컴파일 인자를 빌려 주지 않는다.** (기록 2026-11-26) REQ-007/008, NFR-006에 대해 다음을 확정한다. compile DB 모드의 범위 안 소스 중 DB에 항목이 없는 것은 전과 같이 `not_in_compile_db`이며 처리 파일이 아니다.

1. **측정.** clangd 식 보간(같은 디렉터리와 가장 긴 공통 경로의 항목, 같은 확장자 우선)으로 C 사례 세 개의 빠진 소스에 인자를 만들어 cppcheck·clang-tidy를 제품 선택 그대로 실행했다.
   - 빠진 소스는 대부분 시험 코드와 시험 framework에 딸린 예제였다. 빌린 인자로는 framework 헤더를 찾지 못해 그 대부분이 clang-tidy 컴파일 오류로 끝났다.
   - 배포 코드 경로의 빠진 소스는 몇 개뿐이었고 컴파일되어 진단을 냈다. 꺼진 build 옵션의 소스, fuzz harness, 시험 프로그램처럼 구성한 build가 컴파일하지 않는 파일이다.
   - 수치는 [평가 결과](../EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)에 있다.
2. **이유.** compile DB는 프로젝트가 구성한 build가 무엇을 어떤 인자로 컴파일하는지의 근거다.
   - 빌린 인자의 결과에는 그 근거가 없고, 시험 경로에서는 컴파일 오류만 늘었다.
   - 배포 코드 경로에서 더 얻는 진단은 구성한 build 밖의 코드이고 정밀도의 근거가 없다.
   - 빌린 인자의 관찰과 DB 근거의 관찰을 한 작업에 섞으면 처리 파일과 작업 상태의 뜻이 흐려진다.
3. **다시 볼 조건.** 넣는다면 같은 디렉터리의 항목만 빌리고, DB 근거의 작업 결과(상태·처리 파일·단위 상태)를 바꾸지 않는 별도 최선 노력 단계로 둔다. 배포 코드에서 그렇게 얻은 진단이 실제 문제라는 표본이 있을 때 한다.

[번역 단위 범위](../analyzers/c-cpp.md#번역-단위-범위와-생성-헤더)

**A69 — cargo check·clippy는 시험·벤치·예제 대상만 컴파일되지 않으면 그 종류를 빼고 다시 실행한다.** (기록 2026-11-26) REQ-007/008/012, NFR-006과 TC-322에 대해 다음을 확정한다. A27의 unsafe·panic review 항목이 정한 `--all-targets`는 기본 선택으로 유지한다.

- 이유: 실제 Rust 프로젝트의 분석기만 실행에서 cargo check·clippy가 `package_errors`로 실패했다. 원인은 안정 toolchain이 nightly 전용 벤치의 `#![feature]`를 거부한 것(E0554)이었다. 라이브러리와 바이너리는 컴파일되었는데 배포 코드의 결과가 실패한 작업에 갇혔다([평가 결과](../EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)).

1. **조건.** 첫 실행이 exit 101이고 stdout을 끝까지 해석했으며, lint가 아닌 컴파일 오류의 대상 종류가 모두 `test`·`bench`·`example`이고, stderr가 다른 원인(toolchain, lockfile, 의존성, linker, manifest, build script, 문서 충돌)을 말하지 않을 때만 다시 실행한다. 대상 종류는 cargo JSON 레코드의 `target.kind`에서 읽고 stderr 문구로 추측하지 않는다.
2. **재실행.** 실패한 종류만 뺀 대상 플래그로 한 번만 실행하고, 결과는 재실행의 판정 그대로다. 새 target 디렉터리를 쓴다. 실패한 대상이 남긴 dep-info가 처리 파일로 읽히지 않게 하기 위해서다. 한계 `failing_target_kinds_excluded`와 `excluded_target_kinds`·`targets`·선택으로 무엇을 빼고 검사했는지 남긴다.
3. **채택하지 않은 안.**
   - 처음부터 `--lib --bins`만 검사하는 안: 컴파일되는 시험 코드의 진단과 처리 범위를 모든 프로젝트에서 잃는다.
   - nightly toolchain으로 바꾸는 안: 운영자가 정한 toolchain을 바꾸고 다른 결과를 낸다.
   - 첫 실행의 실패한 대상 오류를 성공한 envelope의 도구 오류로 싣는 안: envelope 계약(성공에는 도구 오류가 없음)에 어긋난다. 첫 실행의 원시 stream은 실행 기록으로 남는다.

[Rust 실행](../analyzers/rust.md#rust-실행과-lint-수준)

**A70 — SpotBugs 컴파일은 모듈 기술자를 빼고, 전이 classpath는 Java 의존성 받기로 미룬다.** (기록 2026-11-26) REQ-007/008/012/014, NFR-006과 TC-323에 대해 SpotBugs용 컴파일에서 `module-info.java`를 넘기지 않고 클래스를 이름 없는 모듈로 컴파일한다. 전이 classpath 해석은 이 결정에서 하지 않는다(A151이 Maven에 더했다).

- 근거:
  - 실제 Java 프로젝트에서 SpotBugs가 `java_compilation_failed`로 실패한 원인은 classpath가 아니라 모듈 기술자였다. 기술자를 다른 소스와 함께 넘기면 javac가 이름 있는 모듈로 컴파일해 모든 파일을 `file should be on source path, or on patch path for module`로 거부한다.
  - 이름 없는 모듈에서는 classpath의 직접 의존성 JAR도 읽히고, SpotBugs는 같은 바이트코드를 읽는다.
  - 이 집합의 Java 사례에서는 직접 의존성만으로 인한 컴파일 실패가 없었다. 기술자를 뺀 뒤 SpotBugs 작업이 모두 컴파일되었다.
  - 컴파일 문맥으로만 넘긴 범위 밖 운영 소스의 보고는 관찰이 되지 않는다. 위치 실패와 섞이지 않게 `java_findings_outside_scope`로 따로 세고 `observations_outside_scope_omitted`를 남긴다(Rust와 같은 한계 코드).
- 대안:
  - 기술자가 있는 디렉터리를 `-sourcepath`로 주는 안: 컴파일은 되었으나 모듈이 `requires`하는 모듈을 `--module-path`로 줘야 하고 classpath의 직접 의존성 JAR가 이름 있는 모듈에서 보이지 않아, 지금의 classpath 계약(직접 의존성만, 카탈로그로 검증)과 맞지 않는다.
  - 전이 classpath를 `deps.java` 받기 작업으로 푸는 안(필수 아님, 프로젝트 선택과 노드 스위치가 모두 켜져야 함, Maven 저장소 배치의 공유 캐시): 저장소 코드를 실행하지 않고 POM을 읽어 부모 POM 사슬, `import` BOM과 `dependencyManagement`, 속성 치환, 범위, 제외와 `optional`, 가까운 쪽이 이기는 버전 조정, 버전 범위와 relocation을 Maven과 같게 구현해야 한다.
    - JDK·OS로 켜지는 profile은 평가하지 못하고, Gradle은 실행하지 않고는 풀 수 없어 리터럴 선언과 버전 카탈로그까지만 다루며, 고정 근거가 저장소의 체크섬뿐이라 `dependency_versions_not_pinned`가 된다.
    - 받기 기록 schema·보고서 공백·분석기 연결을 함께 바꾸는 큰 변경이라 하지 않았다.
    - 실제 프로젝트에서 전이 classpath 때문에 실패하는 측정이 생기면 다시 본다.
  - 범위 밖 보고를 관찰로 싣는 안: 사용자가 고른 범위를 넘어 발견을 게시한다.
  - 위치 없는 보고(클래스·메서드 수준)를 메서드 줄로 대신 연결하는 안: 대부분 낮은 우선순위의 한 규칙이라 정밀도 근거가 생길 때 한다.
- 한계:
  - 모듈 경계(`exports`·`requires`)는 검사하지 않고 `java_module_descriptor_not_compiled`를 남긴다. 기술자만 있는 모듈은 컴파일할 것이 없어 `unsupported / java_production_sources_unselected`다.
  - 전이 의존성 JAR는 classpath에 없다(직접 의존성만).
- 자세한 동작: [Java 팩](../analyzers/java.md#java-팩) · [Java 로컬 클래스패스](../analyzers/java.md#java-로컬-클래스패스)

**A71 — cargo doc은 라이브러리 이름이 겹치는 패키지 쌍에서 더 깊은 쪽을 빼고 다시 실행한다.** (기록 2026-11-26) REQ-007/012, NFR-006과 TC-327에 대해 다음을 확정한다. A69와 같은 방식으로 재실행한다.

- 이유: 실제 Rust workspace에서 rustdoc 작업이 `doc_output_collision`으로 실패했다. C API 래퍼 패키지가 본 패키지와 같은 라이브러리 이름을 써서 cargo가 workspace 전체의 문서화를 거부했다([평가 결과](../EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)).

1. **조건.** 첫 실행이 exit 101이고 stream을 끝까지 받았으며, stderr가 출력 이름 충돌만 말하고(toolchain, lockfile, 의존성, linker, manifest, build script, 컴파일 오류가 없음) 충돌한 패키지 쌍을 cargo 문구에서 읽을 수 있을 때만 다시 실행한다.
2. **뺄 패키지.** 각 쌍에서 manifest 디렉터리가 더 깊은 패키지를 뺀다. 깊이가 같으면 이름 순서가 뒤인 것을 뺀다. 저장소 루트의 패키지가 보통 본 라이브러리이고 하위의 같은 이름은 래퍼라는 관찰에 따른 규칙이며, 결정적이어서 같은 입력에서 같은 패키지를 뺀다.
3. **기록.** 한계 `doc_colliding_packages_excluded`, `excluded_packages`, 선택의 `--exclude`로 무엇을 빼고 문서화했는지 남긴다.
4. **채택하지 않은 안.** 패키지마다 따로 문서화하는 안: 같은 출력 경로를 쓰므로 실행마다 target 디렉터리를 나눠야 하고, 실행 수가 패키지 수만큼 는다.

**A117 — head 비밀정보 검사는 보통 검사 뒤에 읽음 표지를 붙인 겹치는 조각 사본을 한 번 더 검사하고, 읽었다고 보인 파일만 모델 입력이 될 수 있다.** (기록 2026-12-04) REQ-008·011·015·031과 TC-820~829, TC-834~838에 대해 head 검사는 gitleaks가 읽었다는 증거(조각마다 붙인 표지)가 있는 파일만 처리 파일로 세고, 증거가 없는 파일은 모델 입력에서 뺀다. A116이 버린 "큰 파일을 겹치는 조각으로 검사하는 안"을 head 검사에 한해 이 결정이 대신한다. merge base 검사는 바꾸지 않는다. 찾은 비밀값의 줄만 가리는 것은 [A251](stages.md#분석-단계)이 정한다.

- 근거:
  - gitleaks 8.30.1은 파일을 조각으로 읽어 경계에 걸친 일치를 보고하지 않고, 기본 allowlist 경로·내용으로 이진·압축으로 본 파일·열지 못한 파일을 말없이 건너뛴다. 그래서 큰 파일의 경계에 걸친 자격증명과 읽지 않은 파일의 글이 가려지지 않고 모델 입력이 될 수 있었다.
  - 파일마다 줄 단위 조각(99,952바이트 이하, 이어지는 조각은 32,767바이트 이상 겹침)으로 사본을 만들고 조각마다 난수 표지 한 줄을 붙인다. 모든 표지가 그 조각의 마지막 줄로 보고된 파일만 읽은 것이다. 시작한 줄에서 끝나는 일치와 32,768바이트 이하 일치는 어떤 조각에 통째로 든다.
  - 큰 파일을 거절하는 안과 달리 이 저장소의 한 조각을 넘는 텍스트 파일 24개(문서·시험 자료·스크립트)를 모두 읽었다.
  - `processed_paths`는 읽었다고 보이고 선별에 걸리지 않은 파일이고, `read_proof=marked_pieces`가 이 의미를 알린다. 검토는 범위 안의 그 밖 파일을 모든 모델 입력에서 뺀다. 읽음 증명이 없는 envelope와 실패·부분 envelope는 이전 규칙을 따른다.
  - 기본 allowlist 텍스트 파일(`go.mod`·`go.sum`, lock 파일, svg 등)은 allowlist에 걸리지 않는 이름의 사본으로 선별만 한다. 보고가 있으면 모델 입력에서 빼고 발견으로 내지 않는다. lock 파일의 hash처럼 거짓 탐지가 많기 때문이다. checksum manifest에서는 키워드·entropy로 맞히는 일반 규칙(`generic-api-key`)의 보고를 버린다. 이 규칙이 hash에 맞는다.
  - 선별은 저장소 `.gitleaksignore`를 따르지 않는다. 저장소가 준 무시 항목이 파일을 모델 입력으로 되돌리지 못하게 하기 위해서다. 발견에는 무시 항목을 따른다.
  - 관찰 envelope schema는 바꾸지 않는다(단위·속성은 열린 map, 한계는 문자열). 선별 한계는 모델 요청의 도구 한계에 넣지 않으므로 새로 빠지는 파일이 없으면 요청은 바이트까지 그대로다.
- 대안:
  - allowlist 경로를 모두 모델 입력에서 빼는 안: Go 프로젝트마다 `go.mod`를 빼 검토 품질을 잃는다(검토는 모듈 경로와 의존성을 `go.mod`에서 읽는다).
  - allowlist 경로를 보내되 기록만 하는 안: 분석기가 읽지 않은 글을 보내게 된다.
  - 읽음 검사가 통째로 실패하면 범위의 모든 파일을 빼는 안: gitleaks 하나의 고장이 모든 검토를 비운다. 실패한 envelope는 미선별(`model_input_not_secret_screened`)로 기록한다.
  - 무시 항목이 숨긴 탐지까지 선별하는 안: gitleaks를 무시 목록 없이 한 번 더 돌려야 하고, 저장소가 받아들인 값이라는 규칙과 부딪쳐 하지 않았다.
  - merge base 검사에 조각을 쓰는 안: 지운 줄은 head 검사를 거치지 않은 글이라 더 보수적으로 두고, 한 조각을 넘는 base 파일은 "읽었고 깨끗함"을 증명할 수 없으므로 그 지운 줄은 보내지 않는다(`size_budget`).
- 한계:
  - 한 조각을 넘는 파일에서 여러 줄에 걸치고 32,768바이트보다 긴 일치는 놓칠 수 있다(상한 없는 여러 줄 규칙 12개). git 저장소 17개의 파일 11,935개를 세었더니 100 KB를 넘는 글 파일이 82개였고 그 안에 32 KB를 넘는 개인 키는 없었다. 그래서 더 고치지 않는다.
  - 긴 줄 때문에 조각으로 자를 수 없는 파일은 읽지 않은 파일(`line_too_long_for_pieces`)이 되어 모델 입력에서 빠진다. 빼는 쪽으로만 틀린다.
  - checksum manifest에 붙여 넣은 일반 모양 비밀값은 찾지 않는다.
  - `.gitleaksignore`가 숨긴 탐지의 파일은 모델 입력이 될 수 있다(보통 검사의 성질).
  - 선별에 걸린 기본 allowlist 파일은 보고서에 수(`flagged_default_allowlist`)로만 보이고 경로·규칙 ID는 보이지 않는다.
  - 뺀 파일에서 끌어낸 사실(환경 문서의 요구 문자열 등)은 모델 입력에 남을 수 있다.
  - 시험하지 않은 gitleaks 판에서도 같은 검사를 하고 `tool_version_untested`가 남는다. 판이 표지 보고 모양을 바꾸면 그 묶음의 파일은 보내지 않는다.
  - 읽음 검사 stdout은 정렬해 저장하지만 stderr(gitleaks 시각 로그)와 탐지 둘 이상인 보통 검사의 stdout 순서는 실행마다 달라, envelope digest가 달라질 수 있다.
  - 새 노드를 이 기능 이전의 controller 아래에서 돌리면 보고서가 뺀 파일을 보이지 않는다. controller를 먼저 올린다([운영](../OPERATIONS.md#v013에서-올릴-때)).
- 자세한 동작: [gitleaks 읽음 증명 검사](../analyzers/structure.md#gitleaks) · [모델 입력의 비밀값 선별](../analyzers/structure.md#모델-입력의-비밀값-선별) · [선별의 한계](../analyzers/structure.md#선별의-한계) · [검토의 비밀값 task 결과 처리](../REVIEW.md#모델-입력의-비밀값-선별)

**A105 — Go 분석기 셋은 attempt마다 한 번 정한 빌드 캐시를 함께 쓰고, 노드는 프로젝트별 캐시를 attempt 사이에 남긴다(기본 켬).** (기록 2026-12-04) REQ-018·044, NFR-009·010과 TC-560~589·596·597에 대해 go vet·Staticcheck·errcheck가 attempt 하나의 빌드 캐시를 함께 쓰고, 노드는 프로젝트별 캐시를 attempt 사이에 남기며, 기본은 켬이고 에이전트 스위치로 끈다. [분석기 동시 실행](../EXECUTION.md#분석기-동시-실행)이 남긴 "공유 빌드 캐시로 중복 타입 검사를 없애는 것"의 답이다.

- 근거:
  - 실제 도구로 잰 결과가 같고 이득이 크다. 이 저장소 이전 시점(Go 파일 285개)에서 세 도구 합계가 43초에서 attempt 안 공유 20초, 앞 attempt가 남긴 캐시 7초가 됐다. 모든 명령의 종료 코드·stdout·stderr가 이전 동작과 같았다([측정과 동일성](../analyzers/go.md#go-빌드-캐시)).
  - 캐시는 결과의 입력이 아니다. 두 캐시는 항목마다 계산의 입력을 key로 쓴다(Go는 `go help cache`, Staticcheck는 소스 확인). 그래서 캐시 위치와 상태는 분석 환경 digest(A97)에 넣지 않는다. 넣으면 cold·warm이 번갈아 생략을 막는다. 도구가 바뀌면 도구 키 디렉터리가 바뀌어 새로 시작한다.
  - 프로젝트마다, 노드마다 둔다. 프로젝트 사이 공유는 다른 프로젝트의 소스에서 나온 항목(export data, facts)을 같은 디렉터리에 두게 한다. 노드끼리 캐시를 옮기지 않는다. controller가 `project_id`를 보내지 않으면 노드는 attempt 하나짜리 캐시를 쓰고 기록하지 않는다.
  - 빌드 캐시는 노드 `cache` 영역에서 가장 낮은 순위다. 켜 둔 기능이 전에 되던 설치를 실패하게 해서는 안 되기 때문이다. 공간이 모자란 노드는 프로젝트 캐시를 주지 않고 이유를 기록한다.
  - 두 캐시는 fsync하지 않고 읽을 때 크기만 보므로, 호스트가 멈춘 뒤 크기만 맞는 파일이 그 프로젝트의 이후 실행을 모두 실패하게 한다(시험에서 재현했다). 에이전트는 정상 종료 표시가 없거나 부팅이 바뀌면 시작할 때 모든 프로젝트 캐시를 지우고, 프로젝트 캐시로 실패한 Go task는 그 캐시를 다음 사용 전에 비운다.
  - 기록은 구조화 값(`build_cache`)이고 한계 코드로 남기지 않는다. 한계 코드는 보고서 공백과 생략 허용 목록에 섞이는데 캐시는 결과의 공백이 아니다. `warm`은 코드가 아는 것(앞 attempt의 항목이 하나 이상 남음)만 말한다.
- 대안:
  - 작업 사본 경로를 프로젝트마다 고정해 자기 패키지 항목까지 맞추는 안: 같은 프로젝트의 attempt 둘이 한 사본을 쓰게 되어 실행을 줄 세워야 한다. 줄어드는 시간은 수십 초라 하지 않는다.
  - `-trimpath`로 경로를 key에서 빼는 안: 진단 경로 형식이 바뀌어 파서와 결과가 바뀐다.
  - 노드 전체가 한 캐시를 쓰는 안: 프로젝트 사이 항목이 섞인다.
  - 실행한 attempt 뒤 캐시 버리기, 별도 OS 계정: 소유자가 보안 강화를 정할 때 한다(아래 한계).
- 한계:
  - 프로젝트별 배치는 보안 경계가 아니다. 노드가 실행하는 저장소 코드(테스트·빌드 task)는 같은 OS 계정이므로 `<state>/cache/go-build/` 아래 어느 프로젝트의 캐시든 고칠 수 있고 캐시 색인은 서명되지 않는다. 공유 의존성 캐시·운영자 모듈 캐시와 같은 기존 경계다.
  - 같은 프로젝트의 attempt가 이어서 돌면 정리가 미뤄져 캐시가 그동안 커진다(상한이 잡는다). 빌드할 수 없는 프로젝트는 실패마다 캐시를 비우므로 늘 cold다.
  - `cache` 영역이 이미 quota의 90%를 넘은 노드는 분석이 늘 attempt 캐시로 돈다(이유가 기록된다). 실행 중인 attempt가 쥔 캐시 때문에 의존성 받기가 공간이 모자라는 경우는 남는다.
  - Windows에서는 다른 프로세스가 연 파일 때문에 지우지 못한 항목이 다음 차례까지 남는다.
- 자세한 동작: [Go 빌드 캐시](../analyzers/go.md#go-빌드-캐시) · [OPERATIONS의 `agent.go_build_cache`](../OPERATIONS.md) · [보안](../SECURITY.md) · [분석기 task 결과 필드](../API.md)

**A141 — 스냅샷에 있는 자산 파일의 부수효과 import는 의존성 공백이 아니다.** (기록 2026-12-12) REQ-007/013과 TC-1200~TC-1204에 대해 다음을 확정한다.

- 이유: Vite 프런트엔드가 의존성을 받은 뒤에도 `./styles/fonts.css` 같은 import 하나가 TS2882로 tsc와 type-aware ESLint를 `dependency_unavailable`로 끝내고, 모듈의 모든 타입 진단을 보류시켰다.

- TypeScript 6.0.3은 해석하지 못한 모든 부수효과 import를 TS2882로 보고하며, 없는 패키지·없는 파일·있는 자산 파일의 메시지가 같다. 진단 하나로는 가를 수 없으므로 진단의 파일, 메시지의 지정자, 스냅샷 manifest로 가른다. 상대 경로이고 스냅샷 안의 코드가 아닌 파일이면 자산이다.
- 자산 import는 공백도 관찰도 아닌 한계(`side_effect_asset_imports_unresolved`)다. 나머지 진단은 보고한다. 패키지·없는 파일·폴더·코드 파일·스냅샷 밖 경로는 전과 같이 공백이다. TS2882를 공백 코드에서 빼거나 `--noUncheckedSideEffectImports false`를 주는 방법은, 없는 패키지의 import까지 조용히 지우므로 택하지 않았다.
- 규칙 선택·도구 플래그·규칙 팩 ID는 같고 같은 입력에서 달라지는 것은 전에 `failed`였던 실행이 끝까지 가는 것뿐이다. 이전 실행에는 이 import가 있는 모듈의 관찰이 없었으므로 A26의 규칙 문맥과 A61·TC-104의 비교는 끊기지 않고, 규칙 팩 버전은 올리지 않는다. 보고서 생성기도 바뀌지 않는다.
- 같은 변경에서 errcheck의 링크 확인이 이 attempt의 의존성 작업이 설치한 `node_modules` 트리 안을 걷지 않게 했다(gitleaks와 같은 규칙). 전에는 JS 의존성을 받은 모든 저장소에서 `workspace_link_refused`로 실행되지 않았다. 저장소 자신의 트리의 링크는 그대로 거부한다.
- 자세한 동작: [의존성 공백](../analyzers/javascript.md#의존성-공백)

**A151 — Maven 모듈의 SpotBugs 컴파일 classpath는 `deps.java`가 POM을 읽어 받는다.** (기록 2026-12-12) REQ-007/008/012/014, NFR-006과 TC-1324~TC-1327에 대해 다음을 확정한다. [A70](#분석기)이 측정이 생길 때까지 미룬 전이 classpath다.

- 이유: 카탈로그 없는 노드에서 직접 의존성 하나인 저장소(Java-WebSocket), Spring Boot 부모 POM과 BOM을 쓰는 저장소(spring-petclinic), 다른 모듈에 의존하는 모듈(gson)의 SpotBugs가 모두 `java_compilation_failed`였다.

- 근거:
  - A70이 적은 범위 그대로다. 필수가 아닌 `deps.java` 작업이고, 프로젝트 선택과 노드 스위치가 모두 켜져야 하며, 공유 캐시는 Maven 저장소 배치다.
  - POM은 데이터로만 읽는다. 부모 사슬, `import` BOM과 `dependencyManagement`, 속성 치환, 범위, 제외와 `optional`, 가까운 쪽이 이기는 버전 조정, relocation을 Maven과 같게 구현했다. 저장소 코드, Maven, 플러그인은 실행하지 않으므로 저장소 코드 실행 허가가 필요 없다.
  - Maven 3.9.11의 `dependency:build-classpath -DincludeScope=compile`과 목록과 순서가 같았다(Java-WebSocket 1개, spring-petclinic 89개, gson의 여덟 모듈, joda-time, commons-cli, javapoet).
  - 같은 reactor의 다른 모듈은 저장소에 없다. SpotBugs가 그 모듈의 운영 소스를 같은 classpath로 먼저 컴파일해 클래스 디렉터리로 준다. build가 만들었을 JAR를 대신한다.
  - SpotBugs는 받기 기록을 믿지 않고 JAR마다 SHA-256과 크기를 다시 확인하며, 확인한 사본만 작업 디렉터리에서 읽는다. 카탈로그 경로와 같은 원칙이다.
  - 실측(같은 노드에서 이전 빌드와 비교한 AI 리뷰 밖 성공 작업 수): Java-WebSocket 7/8→9/9, spring-petclinic 7/8→9/9로 SpotBugs가 처음 성공했다(petclinic은 JAR 89개로 클래스 25개를 컴파일). gson은 13/20→20/27로 `deps.java` 일곱 개가 성공했지만 SpotBugs 여섯 개는 그대로 실패다. 원인은 classpath가 아니라 gson 본체가 build 중에 만드는 소스다.
- 대안:
  - Maven을 실행해 classpath를 얻는 안(`dependency:build-classpath`): 가장 정확하지만 POM이 정한 플러그인과 확장을 내려받아 실행한다. 저장소 코드 실행과 같고 노드에 Maven이 있어야 한다.
  - 받는 일을 `curl` 같은 도구에 맡겨 executor로 실행하는 안: 다른 생태계와 꼴은 같아지지만 도구 의존성이 하나 늘고, 파일 수백 개의 체크섬·크기·redirect 검사를 어차피 워커가 해야 한다. 워커가 직접 받는다. 프로세스를 executor로만 실행한다는 원칙의 예외이며 목적지는 운영자가 정한 저장소 하나다.
  - 저장소의 `.sha1` 없이 받는 안: 전송 중 깨진 파일을 구분할 근거가 없다. `.sha1`이 없는 파일은 쓰지 않는다.
  - 형제 모듈을 그 모듈 자신의 classpath로 따로 컴파일하는 안: 더 정확하지만 모듈마다 받기 기록을 엮어야 한다. 지금은 의존하는 쪽의 classpath 하나로 컴파일한다(형제의 `compile` 의존성은 그 안에 있다).
  - 버전 범위를 저장소의 `maven-metadata.xml`로 푸는 안: 받는 시점에 따라 결과가 달라진다. 풀지 않고 `dependency_version_unresolved`로 남긴다.
  - JDK·OS·파일 조건 profile을 노드의 값으로 평가하는 안: 분석 노드의 JDK와 OS가 프로젝트의 build 환경이라는 근거가 없다. 끄고 `java_profiles_not_evaluated`를 남긴다.
  - 의존성이 없는 모듈에는 작업을 계획하지 않는 안: 의존성이 있는지는 POM을 풀어야 안다. 다른 생태계처럼 `no_dependencies`로 건너뛴 작업이 남는다.
- 한계:
  - Maven 모듈만이다. Gradle은 실행하지 않고는 풀 수 없어 전과 같이 카탈로그의 직접 의존성만 쓴다.
  - 고정 근거가 저장소의 체크섬뿐이라 항상 `dependency_versions_not_pinned`다. 캐시에 있는 파일은 다시 받지 않는다.
  - 형제 모듈 자신의 `provided` 의존성은 classpath에 없어 그 컴파일이 실패할 수 있다(`java_sibling_compilation_failed`). build 중 생성되는 소스(annotation processor, 템플릿, protobuf)는 없다. 이 가운데 템플릿 소스는 뒤에 [A153](#분석기)이 컴파일 문맥으로 넣었다.
  - annotation processor를 실행하지 않으므로(`-proc:none`) Lombok처럼 processor가 만드는 멤버에 기대는 소스는 JAR가 있어도 컴파일되지 않는다.
  - 저장소는 하나다. POM의 `<repositories>`, 인증이 필요한 저장소, 환경의 proxy는 쓰지 않는다.
  - 오프라인에서 `maven_repository_url`이 없으면 받지 않는다. `codeye doctor`의 Java 줄에 `dependency_source`가 빠진 것으로 나온다. PMD와 SpotBugs는 전과 같이 실행된다.
  - 의존성이 없던 Maven 모듈에는 건너뛴 `deps.java` 작업이 하나 는다. 받기가 실패한 모듈은 실패 작업이 하나 늘고 SpotBugs는 받은 JAR만으로 컴파일한다.
- SpotBugs의 규칙 선택과 플래그는 같다. 받은 classpath를 쓴 실행은 `rule_pack.selection`의 `java-classpath-sha256=<digest>`와 한계 `java_classpath_resolved_from_poms`가 그 차이를 기록한다. 규칙 팩 버전은 올리지 않는다.
- 자세한 동작: [Java 의존성 받기](../analyzers/dependencies.md#java-의존성-받기), [Java 팩](../analyzers/java.md#java-팩), [오프라인 모드](../OPERATIONS.md#오프라인-모드)

**A152 — CMake 프로젝트가 없는 C/C++ 저장소는 make 미리 실행으로 compile DB를 만든다.** (기록 2026-12-12) REQ-007/008/012/014와 TC-1321~TC-1323에 대해 다음을 확정한다. 소유자가 실제 저장소의 실행 결과를 보고 정했다. Makefile이나 autotools만 있는 저장소(kilo, jq, lua, linenoise, nnn)는 compile DB가 없어 clang-tidy와 GCC analyzer가 `compile_db_missing`으로 실행되지 않았고 cppcheck는 include 경로 없는 축소 모드였다.

- 근거:
  - `make -n`은 명령을 실행하지 않고 인쇄한다. 스냅샷에는 build 산출물이 없으므로 기본 target의 컴파일 명령이 모두 인쇄되고, 그 줄에서 컴파일러 명령만 읽으면 CMake가 쓰는 것과 같은 꼴의 DB가 된다. 아무것도 build하지 않는다.
  - autotools 프로젝트는 build 디렉터리에서 소스 트리 밖 configure를 먼저 실행한다. CMake configure와 같은 종류의 저장소 코드 실행이며 같은 허가, 같은 build 디렉터리(`.codeye/compile-db/<n>`), 같은 제한시간을 쓴다. `config.h`가 build 디렉터리에 남아 분석기가 읽는다(`generated_include_dirs_used`).
  - 만든 DB는 스냅샷 DB·CMake DB와 같은 매핑과 flag 허용 목록을 지난다. 항목 compiler는 실행하지 않는다.
  - 실측(GNU Make 4.3, autoconf 2.71, 같은 노드에서 이전 빌드와 비교한 AI 리뷰 밖 성공 작업 수):
    - kilo 7/9→9/10, linenoise 7/9→10/10, lua 6/9→10/10, nnn 11/14→13/15로 clang-tidy가 실행되기 시작했다. lua는 cppcheck도 성공으로 바뀌었다.
    - jq는 13/17→14/18이다. DB는 만들었고 clang-tidy가 17개 단위를 분석했지만, build 중에 생성되는 `src/builtin.inc`를 include하는 단위 하나 때문에 세 분석기가 `missing_include_files`로 남는다.
    - memcached는 `autoreconf`가 프로젝트의 `autogen.sh`만 만드는 파일을 찾지 못해 생성이 실패했다(6/9→6/10, 실패 작업이 하나 는다).
- 대안:
  - `bear`·`compiledb`로 실제 build를 감싸는 안: 실제로 build해야 하고 도구를 더 설치해야 한다. 미리 실행은 make만 있으면 된다.
  - build 중 생성되는 소스·헤더까지 만들도록 `make`의 일부 target을 실행하는 안(jq의 경우): 어떤 target이 안전한지 Makefile을 실행하지 않고 알 수 없다.
  - shell이 계산하는 인수(변수, 명령 치환, glob)를 흉내 내는 안: 틀린 flag로 분석한 결과를 맞는 것처럼 보이게 한다. 세어서 빼고 `compile_db_commands_not_static`을 남긴다. automake의 소스 위치 관용구 하나만 작업 사본의 파일 유무로 직접 정한다.
  - CMake 프로젝트가 있는 스냅샷에서도 Makefile을 함께 읽는 안: 한 저장소의 두 build 설명이 같은 소스에 다른 flag를 주면 어느 쪽이 맞는지 정할 근거가 없다. CMake가 있으면 CMake만 쓴다.
  - 컴파일러 명령이 없는 미리 실행을 실패로 두는 안: 기본 target이 C/C++를 컴파일하지 않는 Makefile(문서, 스크립트 프로젝트)마다 실패 작업이 생긴다. `unsupported`(`compile_commands_not_in_dry_run`)로 둔다.
- 한계:
  - 미리 실행도 저장소 코드를 실행한다(`$(shell ...)`, `+` recipe, 재귀 make, `autoreconf`·`configure`). 허가 없이는 실행하지 않는다.
  - 기본 target이 컴파일하지 않는 소스는 DB에 없다(`sources_not_in_compile_db`). build 중 생성되는 파일은 없다. configure가 노드에 없는 라이브러리를 요구하면 실패한다.
  - POSIX 노드만이다. Meson과 감싼 build는 하지 않는다. GNU Make 4에서만 쟀다.
  - 전에 계획되지 않던 `compile-db` 작업이 이런 저장소에 생기므로, 허가가 없거나 configure가 실패하는 저장소는 `unsupported`나 `failed` 작업이 하나 는다. 그 빈틈은 전에도 있었고(분석기 제약 `compile_db_build_description_unsupported`) 이제 작업으로 보인다.
- 분석기의 규칙 선택과 flag는 같다. DB가 생긴 저장소에서 cppcheck는 축소 모드가 아닌 compile DB 모드로, clang-tidy와 GCC analyzer는 처음으로 실행되며 `rule_pack.selection`의 `compile-db=make-<버전>`이 그 차이를 기록한다. 규칙 팩 버전은 올리지 않는다.
- 자세한 동작: [compile DB 생성](../analyzers/c-cpp.md#compile-db-생성), [compile DB가 없을 때](../analyzers/c-cpp.md#compile-db가-없을-때)

**A153 — `templating-maven-plugin`을 쓰는 Maven 모듈의 템플릿 소스는 SpotBugs 컴파일 문맥에 넣는다.** (기록 2026-12-13) REQ-007/008/012와 TC-1328에 대해 다음을 확정한다. [A151](#분석기)로 classpath를 받은 뒤에도 gson의 SpotBugs 여섯 개가 실패했다. gson 본체의 운영 소스가 `src/main/java-templates/.../GsonBuildConfig.java`의 클래스를 쓰는데, 이 소스는 build가 플러그인으로 `${project.version}`을 치환한 사본을 컴파일하는 것이라 `src/main/java`에 없다.

- 근거:
  - 템플릿은 스냅샷에 있는 Java 소스다. 치환 대상은 `${...}` 자리뿐이고, 문자열 리터럴 안에 있으면 치환 없이도 컴파일된다(gson의 경우). 클래스의 모양(이름, 멤버, 타입)은 같으므로 그것을 쓰는 운영 소스의 컴파일 문맥으로 충분하다.
  - 모듈 자신의 POM이 `build/plugins`에 플러그인을 적었을 때만이다. 디렉터리 이름만으로 넣지 않는다.
  - 분석 대상은 그대로 `src/main/java`의 선택한 소스다. 템플릿의 클래스는 문자열 상수 값이 build와 다르므로 그 파일에 대한 보고는 관찰이 되지 않는다(`java_findings_outside_scope`).
  - 플러그인, Maven, 저장소 코드는 실행하지 않는다.
  - 실측(같은 노드에서 A151 빌드와 비교한 AI 리뷰 밖 성공 작업 수): gson 20/27→25/27. SpotBugs가 gson 본체(클래스 228개), extras, metrics, proto, test-shrinker에서 성공한다. Java-WebSocket 9/9와 spring-petclinic 9/9는 그대로다.
- 대안:
  - `${...}`를 POM 속성으로 치환한 사본을 만들어 컴파일하는 안: build와 더 가깝지만 Maven의 filtering 규칙(구분자, escape, 환경과 설정 속성)을 다시 구현해야 하고 스냅샷에 없는 파일을 분석하게 된다. 치환이 필요한 템플릿은 컴파일 오류로 드러나게 둔다.
  - `src/main/java-templates`가 있으면 플러그인 선언 없이도 넣는 안: 다른 용도의 같은 이름 디렉터리를 컴파일할 수 있다.
  - 부모 POM에서 물려받은 플러그인 선언과 `sourceDirectory` 설정까지 읽는 안: 사례가 생길 때까지 미룬다. 지금은 기본 디렉터리와 모듈 자신의 선언만이다.
- 한계:
  - 코드 자리에 `${...}`가 있는 템플릿은 컴파일되지 않아 모듈이 전과 같이 `java_compilation_failed`다(전에도 실패하던 모듈이다).
  - annotation processor와 protobuf처럼 build가 내용을 새로 만드는 소스는 여전히 없다.
  - gson의 `test-graal-native-image`는 시험 소스만 있는 모듈이라 시험 범위 의존성(JUnit) 없이 컴파일되지 않는다. 이 결정과 무관한 한계다.
- SpotBugs의 규칙 선택과 플래그는 같다. 템플릿을 넣은 실행은 `java_template_context_files`와 한계 `java_template_sources_unfiltered`가 그 차이를 기록한다. 규칙 팩 버전은 올리지 않는다.
- 자세한 동작: [Java 팩](../analyzers/java.md#java-팩)

**A154 — compile DB 모드의 cppcheck에는 노드 플랫폼의 컴파일러 내장 매크로를 고정 표에서 준다.** (기록 2026-12-13) REQ-007/008과 TC-1329~1331에 대해 다음을 확정한다. CMake가 compile DB를 쓴 fmt, libuv, hiredis에서 Required인 cppcheck 작업이 `translation_unit_errors`로 실패했다. 원인은 저장소마다 `#error` 하나였다(byte order를 모름, 플랫폼을 모름, 포인터 크기를 모름). 컴파일러는 대상을 가리키는 매크로를 스스로 정의하지만 cppcheck는 하나도 정의하지 않고, compile DB 모드에서는 항목의 매크로만으로 한 가지 설정을 확인하기 때문이다.

- 근거:
  - 매크로는 노드 자신의 플랫폼 것이다. 이 팩은 이미 `--platform=native`로 분석하고 `target.platform`에 노드 플랫폼을 적는다. 새 가정을 더하지 않는다.
  - 고정 표에서 고른다. compile DB 항목의 컴파일러는 실행하지 않는다는 규칙([compile DB 생성](../analyzers/c-cpp.md#compile-db-생성))을 지키고, 같은 노드 플랫폼이면 어느 노드에서나 같은 입력이 된다.
  - 대상에 관한 사실만 준다(OS, 프로세서, 데이터 모델, byte order). 컴파일러 정체(`__GNUC__`, `__clang__`, `_MSC_VER`)는 주지 않는다. cppcheck가 읽지 못하는 컴파일러 확장 쪽 코드를 고르게 된다.
  - `-D`가 아니라 강제 include(`--include`)로 준다. compile DB 모드에서는 둘의 레코드가 같았다(hiredis, cppcheck 2.13.0과 2.22.0). 헤더는 매크로마다 `#ifndef`로 감싸 항목의 `-D`가 이기게 하고, 무엇을 주었는지가 scratch의 파일 하나로 남는다.
  - compile DB 모드에만 준다. 축소 모드는 cppcheck가 설정 조합을 스스로 찾고 `#error`로 끝나는 조합을 건너뛰어 이 실패가 없다. 거기에 매크로를 고정하면 찾는 조합이 준다(hiredis: 59개에서 9개, `-D` 실측).
  - 실측(cppcheck 2.13.0, 같은 규칙 선택, `preprocessorErrorDirective`는 셋 다 1건에서 0건): 레코드가 hiredis 126→164, libuv 82→1015, fmt 435→825. `#error` 하나가 그 단위의 나머지 분석을 가리고 있었다.
- 대안:
  - 항목의 컴파일러에 내장 매크로를 묻는 안(`cc -dM -E`): 가장 정확하지만 저장소가 고른 실행 파일을 실행한다. 하지 않는다.
  - `preprocessorErrorDirective`를 단위 하나의 실패로만 세는 안: 2.13.0과 2.22.0 모두 이 레코드에 단위(`file0`)를 적지 않아 어느 단위인지 알 수 없고, 알더라도 그 단위는 분석되지 않은 채다. 원인을 없애는 쪽을 택한다.
  - 축소 모드에도 주는 안: 위의 실측대로 확인하는 설정 조합이 준다.
  - 규칙 팩 버전을 올리는 안: 버전은 규칙 선택(켜는 검사, 검사 수준, 플랫폼)의 이름이고 그것은 같다. [A151](#분석기)·[A152](#분석기)처럼 selection의 항목으로 차이를 기록한다. 버전을 올리면 심각도 표의 버전 목록과 예제도 함께 바꿔야 하는데 규칙과 등급은 그대로다.
- 한계:
  - 교차 컴파일용 compile DB도 노드 플랫폼으로 분석한다(`--platform=native`와 같은 가정). 항목의 드라이버 이름은 기록만 하고 대상 선택에 쓰지 않는다.
  - windows 행은 `_WIN32`, `_WIN64`뿐이다. 프로세서와 데이터 모델 매크로는 MSVC와 MinGW가 다르고, 항목이 어느 쪽인지는 컴파일러를 실행하지 않고는 정할 수 없다.
  - 표에 없는 플랫폼은 전과 같다(`platform_macros=none`). 표에 없는 매크로(`__SIZEOF_INT128__`, `__GLIBC__`, 기능 시험 매크로 등)를 묻는 `#error`는 남는다.
  - 항목이 `-U`로 지운 매크로를 다시 정의한다.
  - 전에 `#error`에서 멈추던 단위가 끝까지 읽히므로 그 단위의 관찰과 구문 오류가 새로 보인다(fmt의 시험 소스 다섯 개: `syntaxError` 4건, `unknownMacro` 1건. 단위를 가리키므로 [A150](#분석기)대로 그 단위만 `failed_parse`다).
- 규칙 선택과 규칙 팩 버전은 같다. compile DB 모드의 모든 C/C++ run은 `rule_pack.selection`에 `platform-macros=<os>/<arch>-v1`이 붙어 이 변경 전의 run과 `rule_context_changed`이며, `target.properties.platform_macros`가 쓴 행을 적는다. 표를 바꾸면 표 버전을 올린다.
- 자세한 동작: [cppcheck의 플랫폼 매크로](../analyzers/c-cpp.md#cppcheck의-플랫폼-매크로)

**A155 — Go 분석기는 타입 검사를 통과하는 패키지를 한 번 더 분석해 결과를 낸다(A41의 go vet·Staticcheck 규칙을 바꾼다).** (기록 2026-12-13) REQ-007/008/013과 TC-1336~1341에 대해 다음을 확정한다.

- 이유: Go 프로젝트 하나에서 시험 파일 하나가 cgo로만 정의되는 이름(go-sqlite3의 `sqlite3.Error`)을 썼다. 그래서 `CGO_ENABLED=0`인 go vet·Staticcheck·errcheck 세 작업이 모두 실패했고 그 언어의 도구 진단이 하나도 없었다([도구 분석의 품질](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/ROADMAP.md#도구-분석의-품질)).

- 결정:
  - 첫 실행이 패키지 타입 오류로 끝나면 컴파일 확인 `go list -e -export -test`(실행 이름 `go.list.compiled`)로 패키지를 나눈다. 패키지 타입 오류는 go vet·Staticcheck의 `package_errors`, errcheck의 종료 2와 `errors while loading package`다.
    - 패키지와 시험이 모두 컴파일되면 그대로 둔다.
    - 패키지는 되고 시험 변형만 안 되면 시험 파일 없이 둔다.
    - 패키지 자신이 안 되면(`failed_typecheck`) 또는 그런 패키지를 import하면(`imports_failed_package`) 뺀다.
  - 남은 패키지로 도구를 한 번 더 실행한다(`go.vet.split`, `staticcheck.split`, errcheck는 `go.list.split`과 `errcheck.split`). 시험 파일을 뺄 패키지는 go build overlay가 그 파일을 지운다. overlay 파일은 작업 scratch에 있고 `GOFLAGS=-overlay=…`로 넘겨 기록되는 argv에 노드 경로가 없다. `CGO_ENABLED=0`, `GOFLAGS`의 다른 값, `GOPROXY=off`는 그대로다.
  - 두 번째 실행이 정본이다. 관찰은 그 실행에 묶이고, 분석한 패키지가 하나라도 있으면 작업은 성공한다. 뺀 패키지는 inventory·단위에 상태(`failed_typecheck` 등)를 그대로 두고, 처리 파일에 없으며, `coverage.units_not_analyzed`에 패키지·디렉터리·범위(`package`·`test_files`)·사유로 남는다. 제약은 `packages_not_analyzed`, `package_tests_not_analyzed`다.
  - 보고서는 그 목록을 정적 분석 공백 한 줄씩(`packages_not_analyzed`·`package_tests_not_analyzed`, 대상 `<작업> · <디렉터리>`, 상세는 사유)으로 보인다.
  - 시험 파일 없이 분석한 패키지의 Staticcheck 미사용 코드 결과(U1000)는 뺀다. 시험에서만 쓰는 도우미가 미사용으로 보고되는 오탐이다. 제약 `unused_findings_dropped_without_tests`가 남는다. go vet에는 미사용 코드 검사가 없고(`unusedresult`는 호출 결과를 버리는 곳을 보며 시험 파일 유무와 관계없다), errcheck는 버린 오류만 본다.
- 근거:
  - 세 도구는 패키지 단위로 타입을 검사한다. 컴파일되는 패키지의 결과는 다른 패키지의 타입 오류로 바뀌지 않는다. 실측(go1.27.4, Staticcheck 2026.2.2, errcheck v1.30.0): 첫 실행의 Staticcheck도 나머지 패키지의 진단을 내고 있었고 두 번째 실행의 관찰과 같았다. errcheck는 처음 깨진 패키지에서 멈춰 아무것도 내지 않았다. go vet은 깨진 패키지를 import하는 패키지를 말없이 건너뛰었다. 컴파일 확인은 그 패키지를 `DepsErrors`로 보여 사유가 `imports_failed_package`로 남는다.
  - 패키지 하나의 타입 오류, 특히 cgo로만 정의되는 이름을 쓰는 시험 파일 하나가 그 언어의 진단 전체를 없애는 것보다, 뺀 패키지를 적고 나머지를 내는 쪽이 제품 방향(허용적인 기본값과 한계 기록)에 맞다. A150이 파일 단위 도구에 준 규칙을 패키지 단위 도구에 맞춘 것이다.
  - 성공한 envelope에는 tool error가 없어야 하므로 Staticcheck가 성공할 때 컴파일 확인의 메시지는 싣지 않는다. 원문은 `go.list.compiled`의 stream에 있다.
- 대안:
  - `CGO_ENABLED=1`로 실행하는 안: 노드에 C 컴파일러와 그 라이브러리 헤더가 있어야 하고 cgo 코드를 컴파일한다. cgo 없는 분석이라는 지금의 범위를 그대로 둔다. 이 두 번째 실행이 패키지를 뺄 때 조건부로 cgo를 켜는 확인은 A179가 더했다.
  - 시험을 빼고(`-tests=false`, `go vet`의 시험 제외) 처음부터 실행하는 안: 시험 파일의 진단을 모든 프로젝트에서 잃는다.
  - 실패한 패키지를 tool error로 두고 작업을 실패로 남기는 안: 지금까지의 동작이며 결과가 없다.
- 한계:
  - 분석한 패키지가 하나도 없거나, 컴파일 확인을 읽지 못하거나, 두 번째 실행이 다시 실패하면 전과 같이 실패다. 타입 오류가 아닌 load 오류·모듈 없음은 바뀌지 않는다.
  - 뺀 패키지의 결함은 관찰 없이 빠진다. 그 사실은 공백 줄과 제약으로 보인다. 시험 파일만 뺀 패키지는 시험 파일의 진단과 미사용 코드 검사가 없다.
  - 컴파일 확인과 두 번째 실행만큼 시간이 늘어난다. 공백 목록은 64개까지다.
- 관찰 문서는 선택 필드(`coverage.units_not_analyzed`, go vet inventory의 `test_files_not_analyzed`)와 실행 이름(`go.list.compiled`, `go.vet.split`, `staticcheck.split`, `go.list.split`, `errcheck.split`)만 더한다. 두 번째 실행이 없는 문서는 전과 같으므로 schema 버전은 그대로다.
- 규칙 선택·도구 플래그·규칙 팩 ID는 같다. 같은 입력에서 달라지는 것은 전에 `failed`였던 작업이 나머지 패키지의 관찰과 함께 성공하는 것이므로 규칙 팩 버전과 보고서 builder 버전은 올리지 않는다.
- 자세한 동작: [타입 오류 패키지를 뺀 두 번째 실행](../analyzers/go.md#타입-오류-패키지를-뺀-두-번째-실행), [go vet](../analyzers/go.md#go-vet), [Staticcheck](../analyzers/go.md#staticcheck)

**A156 — JS/TS의 lockfile이 package.json과 맞지 않으면 작업 사본에서 고정하지 않은 설치를 한 번 더 한다.** (기록 2026-12-13) REQ-007/014와 TC-1342~1344에 대해 다음을 확정한다.

- 이유: JS 프로젝트 하나에서 lockfile이 설정과 어긋나 고정 설치(`npm ci`, `--frozen-lockfile`)가 `lockfile_outdated`로 실패했다. 그래서 tsc와 type-aware ESLint가 `dependency_unavailable`로 실패해 그 언어의 타입 진단이 하나도 없었다([도구 분석의 품질](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/ROADMAP.md#도구-분석의-품질)).

- 결정:
  - `lockfile_outdated`일 때만 한 번 더 설치한다. 같은 attempt 작업 사본, 같은 위치·캐시·레지스트리·proxy·재시도 값과 환경이고 `--ignore-scripts`와 pnpmfile 무시도 그대로다. 바뀌는 것은 lockfile 방식 하나다(pnpm `--no-frozen-lockfile`, yarn 1 `--pure-lockfile`, npm `install --no-save`).
  - 다시 시도하기 전에 첫 설치의 트리를 지운다. 끝나면 설치 루트의 lockfile을 스냅샷 바이트로 되돌린 뒤 drift를 검사한다. 관리자가 고친 lockfile은 작업 사본 안에서만 있다가 지워지고, 원본 경로와 스냅샷은 그대로다.
  - 성공한 기록은 `prepared`, `pinned=false`, 한계 `lockfile_not_frozen`, `counts.declared=null`이다. tsc·type-aware ESLint는 그 트리로 타입을 검사하고 `lockfile_not_frozen`을 함께 남긴다. 보고서는 환경 공백 `lockfile_not_frozen`(그 받기 작업)을 `dependency_versions_not_pinned` 대신 보인다.
  - 다른 사유는 다시 시도하지 않는다. 다시 시도가 실패하면 그 사유로 끝나고 기록에 `lockfile_not_frozen`이 남는다. 받기를 끈 노드는 설치하지 않으므로 다시 시도도 없다. 오프라인 노드는 운영자가 정한 레지스트리가 있을 때만 설치하고, 다시 시도도 그 레지스트리만 쓴다.
- 근거:
  - 맞지 않는 lockfile 하나가 그 언어의 타입 검사 전체를 없애는 것보다, 버전이 다를 수 있다는 한계를 적고 결과를 내는 쪽이 제품 방향(허용적인 기본값과 한계 기록)에 맞다.
  - 고정하지 않은 설치도 lockfile이 고정한 항목은 대부분 그대로 쓴다(pnpm, yarn은 맞는 항목을 유지한다). lockfile을 아예 읽지 않는 설치(`--no-lockfile`, `--no-package-lock`)보다 프로젝트의 버전에 가깝다.
  - 실측(pnpm, npm 11, yarn 1.22): pnpm만 작업 사본의 lockfile을 고쳐 썼고 셋 다 빠진 패키지를 설치했다.
- 대안:
  - lockfile 없이 설치하는 안: 고정된 버전까지 버린다.
  - 한 번 더 하지 않고 실패를 보고만 하는 안: 지금의 동작이며 타입 진단이 없다.
- 한계: 고정하지 않은 설치가 고른 버전은 프로젝트의 것과 다를 수 있고, 그 차이로 생긴 타입 오류가 진단에 섞일 수 있다. 설치를 한 번 더 하므로 그 작업의 시간과 내려받기가 늘 수 있다.
- 자세한 동작: [JS/TS 의존성 받기](../analyzers/dependencies.md#jsts-의존성-받기)

**A157 — 소유자가 등록하는 프로젝트는 Git 저장소도 빌드 스크립트 실행이 기본으로 켜진다.** (기록 2026-12-13) REQ-001/014/024와 TC-1351~1352에 대해 다음을 확정한다.

- 이유: Git 저장소로 등록한 프로젝트는 빌드 스크립트 실행이 기본으로 꺼져 Rust 분석(cargo check, Clippy, cargo doc)을 받지 못했다. 소유자는 도구 분석이 기본 설정에서 결과를 내야 한다고 정했다([도구 분석의 품질](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/ROADMAP.md#도구-분석의-품질)).

- 결정:
  - 등록 기본값(`domain.RegistrationAnalysisChoices`)은 로컬 폴더와 Git 저장소 모두 모델 전송·빌드 스크립트 실행·의존성 받기가 켬이다. 등록하는 사용자가 그 프로젝트의 소유자다.
  - 선택 없이 등록한 Git 프로젝트는 이 값을 설정의 `analysis`에 저장한다. 웹·API·`codeye up` 등록이 모두 같은 저장 경로(`RegisterProject`)를 지난다. 로컬 폴더는 읽을 때의 기본값과 같아 저장하지 않고 설정 바이트가 전과 같다.
  - 읽을 때의 기본값(`domain.DefaultAnalysisChoices`, `analysis`를 기록하지 않은 설정과 선택이 없는 노드 job)은 바꾸지 않는다. Git이면 빌드 스크립트 실행이 끔이다. 그래서 이미 등록한 프로젝트의 run은 저장했든 안 했든 바뀌지 않는다.
  - 관리자가 아닌 사용자가 시작한 run의 상한은 그대로다. 관리자 스위치 `others_build_scripts`(기본 끔)가 배정의 `offered`를 정하고 노드는 그것과 프로젝트 선택이 모두 켜졌을 때만 저장소 코드를 실행한다(`agent_attempts`). 기본 설정에서 그 run의 작업은 `repository_code_not_offered`로 끝난다. `GET /setup`의 `analysis_defaults`도 같은 제공 범위를 적용해 보인다.
  - **포크 PR head는 실행하지 않는다.** 고정한 PR의 head 저장소가 base 저장소와 다르면(대소문자 무시) 그 run은 프로젝트 선택과 실행자에 관계없이 저장소 코드를 실행하지 않는다. GitHub가 head 저장소를 주지 않는 경우(지운 포크)도 같다.
    - controller는 그 run의 `offered.build_scripts`를 false로 보내고 `pull_request.head_fork`를 싣는다. 이 필드를 모르는 이전 에이전트도 실행하지 않는다.
    - 에이전트는 `repository_code_from_fork` 사유를 작업에 준다.
    - 같은 저장소 안의 PR head는 프로젝트 선택과 제공 범위를 따른다. 포크 head를 실행하게 하는 프로젝트 선택은 두지 않았다.
  - 실행한 작업은 전과 같이 한계 `repository_code_executed`를 남기고, 프로젝트 설정 화면은 저장된 선택을 그대로 보인다. 새 관문은 더하지 않았다.
- 근거:
  - 제품 방향은 사용을 막는 관문보다 한계를 기록하는 허용적인 기본값이다. Rust 저장소의 주 언어 분석기는 빌드 스크립트 실행 없이는 시작하지 않는다.
  - 등록한 사람은 분석하려고 그 저장소를 고른 소유자다. 다른 사용자의 run은 관리자 스위치가 따로 막는다.
- 대안:
  - `DefaultAnalysisChoices`를 바꾸는 안: `analysis`를 기록하지 않은 기존 Git 프로젝트의 run이 말없이 빌드 스크립트를 실행하게 된다. 기존 프로젝트의 선택을 지키지 못해 택하지 않았다.
  - 기존 설정을 migration으로 고치는 안: 소유자가 고르지 않은 변경을 기존 프로젝트에 넣는다. 하지 않는다.
  - PR run 전체를 예전 기본값(끔)으로 두는 안: controller가 head 저장소를 알므로 같은 저장소의 PR까지 막을 이유가 없다.
- 한계:
  - 켜진 Git 프로젝트는 등록한 저장소의 build script·`build.rs`·proc macro·기존 테스트를 서비스 계정 권한으로 격리 없이 실행한다([보안](../SECURITY.md)). 같은 저장소에 push할 수 있는 다른 사람의 브랜치와 PR도 같다.
  - 포크 판정은 GitHub가 고정 때 준 head 저장소 이름이다. 같은 저장소 이름이면 같은 저장소의 코드로 본다.
- 자세한 동작: [API](../API.md#프로젝트-등록), [사용 안내서](../GUIDE.md#프로젝트별-분석-선택)

**A158 — gitleaks의 공개용 값은 보고서에 싣지 않고, 그 파일은 모델 입력에서 계속 뺀다.** (기록 2026-12-14) REQ-007/012/015와 TC-1358~1360에 대해 다음을 확정한다.

- 이유: 기준선의 gitleaks 결과 84건 가운데 실제 비밀값은 없었다. 공개 식별자 5건(브라우저 확장 manifest의 `key`, Web Push VAPID 공개 키)과 자리표시자 2건(16진수 알파벳 등)이 `generic-api-key`로 보고됐다. 심어 둔 시험 저장소에서도 닮은 값 12개 가운데 manifest의 `key` 하나를 비밀값으로 보고했다([기준선](../EVALUATION-RESULTS.md#모델-없이-잰-도구-분석의-기준선2026-12-13)).

- 결정:
  - gitleaks 설정(`Config`)은 바꾸지 않는다. 같은 설정이 HEAD 검사, 읽음 확인, PR의 merge base 검사를 정하고 그 결과가 모델 입력에서 뺄 파일을 정하기 때문이다.
  - 어댑터가 gitleaks 뒤에서 `generic-api-key`의 한 줄 탐지를 판정한다. 판정하는 값은 gitleaks가 보고한 열 범위의 마지막 값 토큰, 곧 일치한 값 자체다(gitleaks 8.30.1이 첫 줄 뒤의 열을 하나 크게 보고하므로 범위를 앞으로 한 바이트 넓힌다). 값은 프로세스 안에서만 읽고 기록하지 않는다. 공개용으로 보는 값은 셋이다.
    - 이름이 `manifest.json`이고 최상위 `manifest_version`이 숫자인 파일의 최상위 `key` 줄의 값이다. 그 값을 base64로 풀면 DER 공개 키(`x509.ParsePKIXPublicKey`)이거나, RSA 공개 키(SubjectPublicKeyInfo)의 틀로 시작하는 값이다. 뒤의 것은 잘리거나 손으로 만든 키다.
    - 개인 키(PKCS#1·PKCS#8)는 버전 정수로 시작하므로 이 틀에 맞지 않는다.
    - base64url로 풀어 P-256 위의 압축하지 않은 점(65바이트, `0x04`, 곡선 위)인 값(Web Push의 VAPID 공개 키, 구독의 `p256dh`). 개인 키는 32바이트이고 무작위 바이트가 곡선 위의 점일 확률은 무시할 만하므로 모양만으로 공개 키다. 줄의 이름은 보지 않는다.
    - 연속한 바이트 값의 묶음으로 된 알파벳(base64·16진수 알파벳, `Trim` 집합)이다.
  - 열이 없는 보고, 두 줄 이상의 일치, 값을 자르는 범위, 다른 규칙은 판정하지 않는다. 한 줄에 공개용 값과 실제 비밀값이 같이 있으면 gitleaks가 따로 보고하는 각 일치를 따로 판정한다.
  - 판정은 모든 scan이 끝나고 작업이 실패하지 않았으며 읽음 확인([A117](#분석기))이 그 파일을 끝까지 읽었다고 보인 뒤에만 적용한다. 그 밖에는 관찰을 그대로 둔다.
  - 공개용 값만 탐지된 파일은 관찰이 없고 처리 파일로 세지 않으며(`flagged_public_value`), envelope의 `withheld_from_model`에 적는다. 비밀값 선별과 보고서의 코드 발췌는 이 목록의 파일을 작업 결과와 관계없이 뺀다. 한계 `public_values_not_reported`가 남고 rule pack 선택에 `public-values=not-reported`가 더해져 이전 실행과 규칙 문맥이 다르다.
- 근거:
  - 소유자의 지시는 허용 목록이 보고서의 표시만 바꾸고 모델 입력 선별은 넓히지 않는 것이다. 설정을 바꾸지 않고 판정을 envelope 기록에 묶으면 세 검사와 선별은 전과 같다.
  - 줄이 아니라 일치한 값을 판정해야 공개용 값 옆에 놓인 실제 비밀값이 함께 빠지지 않는다.
- 대안:
  - gitleaks 설정의 `[[allowlists]]`에 규칙을 더하는 안: 같은 설정이 모델 입력과 PR의 지운 줄을 정하므로 선별이 넓어진다. 택하지 않았다.
  - 템플릿에 일치한 값(`Secret`)을 내보내 판정하는 안: 원시 stdout이 산출물로 저장되므로 비밀값이 남는다. 택하지 않았다.
  - 줄 전체를 보고 판정하는 안: 같은 줄의 다른 값이 함께 빠질 수 있어 고쳤다(보안 검토 지적).
- 한계:
  - 세 모양 밖의 공개용 값(다른 공개 키 형식, SSH 공개 키 줄, base64url이 아닌 P-256 점)은 그대로 보고된다.
  - gitleaks의 열 보고는 8.30.1의 동작에 맞췄다. 다른 판에서 범위가 값을 자르면 판정하지 않는 쪽으로 틀린다.
- 자세한 동작: [분석기](../analyzers/structure.md#gitleaks), [보안](../SECURITY.md#자격증명)

**A160 — dependency-cruiser의 관리 순환 규칙은 정적 import로 닫히는 순환만 보고하고, 순환마다 경로를 한 번 적는다.** (기록 2026-12-14) REQ-007/012와 TC-1356~1357에 대해 다음을 확정한다.

- 이유: 기준선에서 위치가 있는 순환 결과 18건 가운데 13건은 지연 `import()` 하나(코드 분할 경계)로만 닫히는 순환이었다. 결과는 간선마다 하나였고 경로가 없었다([기준선](../EVALUATION-RESULTS.md#모델-없이-잰-도구-분석의-기준선2026-12-13)).

- 결정:
  - 저장소에 `.dependency-cruiser.json`이 없을 때 쓰는 관리 규칙에 `viaOnly: {dependencyTypesNot: ["dynamic-import"]}`을 더한다. rule pack 선택은 `no-circular-dependencies:static-imports`로 바뀌어 이전 실행과 규칙 문맥이 다르다. 저장소가 선언한 규칙은 그대로 읽는다.
  - 순환(`cycle`이 있는 위반)은 규칙과 경로로 묶어 하나만 관찰로 남긴다. 경로는 가장 작은 모듈에서 시작하도록 돌린다.
  - 관찰은 그 모듈이 다음 모듈을 import한 줄에 놓이고, 문구는 `Dependency rule violated: <규칙> (cycle: a -> b -> a)`다. 32개를 넘으면 앞 32개와 모듈 수를 적는다.
  - 합친 위반 수는 `dependency_cycle_repeats_merged`로 센다.
  - 문구가 바뀌므로 순환 발견의 지문은 이전 실행과 다르다. 규칙 설명을 고르는 판정은 경로가 붙은 문구도 일반 문구로 읽는다.
- 근거:
  - 지연 import는 로드 순서를 만들지 않아 순환의 위험(초기화 순서, 묶음 분리 실패)이 없다. 18.8.0으로 측정하니 정적 순환은 지연 import가 함께 있어도 그 순환의 다른 간선으로 보고된다.
  - 같은 순환이 간선마다 나오면 하나의 문제를 여러 번 센다.
- 대안:
  - `via`(일부 간선만 조건)를 쓰는 안: 정적 간선이 하나라도 있는 혼합 순환까지 남아 기준선의 13건이 그대로다.
  - 지연 import 순환을 참고 등급으로 남기는 안: 고칠 일이 아니어서 택하지 않았다.
- 한계:
  - dependency-cruiser는 간선마다 한 순환만 찾는다. 같은 모듈 집합의 다른 경로는 따로 보이지 않을 수 있다.
  - 이 저장소의 웹 소스에서 결과가 19건에서 3건이 됐다. 다른 저장소는 하나뿐이었다.
- 자세한 동작: [분석기](../analyzers/javascript.md#jsts-모듈-의존-규칙)

**A162 — 저장소 ESLint 설정이 없는 모듈에서 CODEYE 관리 설정은 밑줄로 시작하는 이름을 일부러 쓰지 않는 이름으로 본다.** (기록 2026-12-15) REQ-007과 TC-1379에 대해 다음을 확정한다. 기준선에서 판정한 ESLint 쓰지 않는 변수 결과의 상당수가 `_`로 시작하는 인자와 변수였다. 이 관례는 그 이름을 쓰지 않는다는 표시다.

- 결정:
  - 모듈 디렉터리나 그 위에 저장소의 ESLint 설정이 없으면, 기준선 관리 설정이 `no-unused-vars`(JS 파일)와 `@typescript-eslint/no-unused-vars`(TS 파일)에 `varsIgnorePattern`·`argsIgnorePattern`·`caughtErrorsIgnorePattern` `^_`를 준다. 저장소 설정은 `eslint.config.*`, `.eslintrc*`, `package.json`의 `eslintConfig`다.
  - 권장 설정 뒤에 두고 등급은 권장과 같은 `error`다. core 규칙은 typescript-eslint가 TS 파일에서 끄므로 JS 파일에만 준다.
  - 설정 여부는 스냅샷 manifest의 파일 이름과 `package.json`의 `eslintConfig` 키로만 보고 실행하지 않는다. 분석기는 보고서만 읽는 [저장소 설정 기록](../ANALYZERS.md#저장소-설정-기록)(`toolsettings`)을 읽지 않는다(TC-1247). 그 선택을 쓴 작업은 `selection`에 적는다.
  - 규칙 팩 `codeye-js-eslint`를 v3으로 올린다. 심각도 표는 v2와 v3을 함께 읽는다.
- 근거: TypeScript의 쓰지 않는 인자 검사와 typescript-eslint 문서의 권장 옵션이 같은 관례를 따른다. 저장소가 자기 ESLint 설정을 두었으면 무엇을 골랐는지 실행하지 않고는 알 수 없으므로 권장 선택을 그대로 둔다.
- 한계: 메시지에 "Allowed unused … must match /^_/u." 꼬리가 붙어, 이전 실행과 비교하면 같은 쓰지 않는 변수 진단의 문장이 달라진다. 모듈 안 하위 디렉터리에만 있는 ESLint 설정은 보지 않는다.
- 자세한 동작: [JS/TS 규칙 문맥과 억제](../analyzers/javascript.md#jsts-규칙-문맥과-억제)

**A163 — 타입 선언이 없는 모듈의 import(TS7016)는 의존성 공백이 아니라 한계이고(A141을 넓힌다), 저장소가 고정한 판 줄을 벗어난 tsc의 진단은 참고로 접는다.** (기록 2026-12-15) REQ-007/012/013과 TC-1380·TC-1381·TC-1383~TC-1386에 대해 다음을 확정한다.

- 이유: strict 설정의 TS 모듈에서 타입 선언을 싣지 않은 의존성 하나의 import가 TS7016을 내면, 그 진단이 공백 코드라 tsc와 type-aware ESLint가 `dependency_unavailable`로 끝나고 모듈의 모든 타입 진단을 보류했다.
- 결정:
  - TS7016은 공백도 관찰도 아닌 한계 `untyped_modules_as_any`다. 나머지 진단은 보고한다. 같은 실행에 없는 패키지(TS2307 등)가 있으면 전처럼 공백이다. 7016은 type-aware ESLint의 관리 규칙이 어댑터에 알리도록 `jsts.GapCodes`에 남고 어댑터가 공백 판단 전에 가른다([A141](#분석기)의 TS2882와 같은 자리).
  - `any`에서 이어지는 진단(tsc TS7006, type-aware ESLint `no-unsafe-*`)도 보고한다.
  - tsc 작업은 저장소가 고정한 TypeScript 판을 자료로 읽는다(`jsts.RepositoryTypeScript`: 모듈 디렉터리부터 위로 가장 가까운, `typescript`를 적은 `package.json`과 그 디렉터리의 lockfile). 지정자는 하나의 판 줄만 읽는다. 정확한 판·`=`·`~`는 major.minor, `^`와 minor 없는 판은 major다. `>=5`, `^5 || ^6`, `*`, `latest`처럼 검사한 판을 허용할 수 있는 범위, 태그와 별칭, 읽을 수 없거나 지나치게 긴 값은 판을 정하지 않아 아무것도 접지 않는다. 판 숫자는 네 자리까지, 지정자는 64자까지 읽는다.
  - 검사한 tsc가 그 판 줄을 벗어나면 작업은 한계 `compiler_version_differs`와 envelope 속성 `repository_typescript`를 남긴다. 보고서는 그 작업에 두 판을 적은 정적 분석 공백 한 줄을 두고, 그 줄이 있는 작업의 진단만 참고 `compiler_version_differs`("저장소와 다른 컴파일러 판")로 접는다. 접는 것과 그 줄은 같은 조건으로 정하고, 두 판이 모두 보이지 않으면 접지 않는다. 생성기 37부터다.
  - tsc의 타입 진단에만 적용한다. type-aware ESLint와 Rust 도구 모음은 접지 않는다.
  - 풀 리퀘스트 실행은 분석한 스냅샷(head)의 고정을 읽는다. 풀 리퀘스트가 고정을 바꾸면 접히는 결과도 바뀌고, 공백 줄이 그 판을 보인다.
- 근거:
  - TS7016은 import가 JavaScript 파일로 해석되었고 선언만 없다는 뜻이다. 설치되지 않은 패키지는 TS2307이다(실제 tsc 6.0.3으로 확인). 모듈이 있으므로 프로그램의 다른 타입은 완전하다.
  - 의존성을 받은 실행에서 TS7016이 남으면 저장소 자신의 tsc와 type-aware lint도 같은 tsconfig에서 같은 `any`를 본다. 그래서 `any`에서 이어지는 진단도 CODEYE 환경의 부산물이 아니다.
  - 프로젝트 둘에서 정적 분석 기본 목록에 남은 tsc 타입 진단 10건(TS2345·TS2769·TS2322)을 의존성을 받은 저장소에서 다시 확인했다. 저장소의 컴파일러(TypeScript 5.9.3과 5.8.3)는 0건, CODEYE가 쓴 6.0.3은 3건과 7건을 냈다.
  - 열 건 모두 판의 차이에서 온 진단이고 그 저장소의 관리자가 볼 수 없는 결과였다([평가 결과](../EVALUATION-RESULTS.md#코드-정리를-접은-뒤2026-12-15)).
  - 범위가 검사한 판을 허용하면 저장소도 그 판으로 빌드할 수 있으므로 차이라고 말할 근거가 없다. 그래서 판 줄을 벗어날 때만 접는다.
  - type-aware ESLint의 진단은 규칙이 타입 정보를 쓸 뿐 컴파일러 판의 차이에서 왔다는 근거가 없다. 측정한 열 건도 모두 tsc였다.
- 대안:
  - 7016을 공백 코드에서 빼거나 `noImplicitAny`를 끄는 안은 저장소의 설정을 바꾸고 다른 암묵적 any 진단까지 지운다.
  - 저장소가 설치한 컴파일러(`node_modules/typescript`)를 실행하는 안: 저장소의 판으로 검사하므로 접을 필요가 없어진다. 다만 대상 저장소가 받은 코드를 플랫폼 도구로 실행하게 되고, 판마다 다른 출력을 어댑터가 읽어야 한다. 지금은 고정한 판을 자료로 읽어 접는 데서 멈춘다.
  - 판이 다르면 tsc 작업을 실행하지 않는 안: 판이 달라도 대부분의 진단은 같으므로 결과를 잃는다. 접으면 한 번 펼쳐 볼 수 있다.
- 한계:
  - 의존성 받기가 `@types` 패키지만 빠뜨린 실행(개발 의존성을 받지 않은 설치)에서는 `any`에서 이어지는 진단이 저장소 자신의 실행에는 없을 수 있다.
  - 판이 다른 작업의 진단은 저장소의 컴파일러도 내는 것까지 모두 접힌다. 판이 같거나 범위가 허용하는 작업의 진단 가운데 판의 차이에서 온 것은 접히지 않는다.
  - 풀 리퀘스트 실행은 base 리비전의 고정을 읽지 않는다.
  - Rust 도구 모음(`rust-toolchain.toml`)과 type-aware ESLint에는 같은 규칙이 없다.
  - TS7016 처리의 규칙 팩 버전은 올리지 않았다(규칙 선택과 플래그가 같다).
- 자세한 동작: [의존성 공백](../analyzers/javascript.md#의존성-공백)

**A175 — JS/TS 의존성 설치는 실행 링크를 만들고, 링크 훑기가 그 링크도 판정한다.** (기록 2026-12-18) REQ-007, REQ-014와 TC-1470~TC-1472에 대해 다음을 확정한다.

- 이유:
  - npm과 yarn 1 설치가 `--no-bin-links`로 실행돼 `node_modules/.bin`이 없었다. 그래서 `"test": "vitest run"`이나 `"jest"`처럼 실행기를 이름으로 부르는 스크립트의 기존 테스트 작업이 `sh: 1: vitest: not found`로 `test_command_failed`가 됐다(npm·yarn 1과 jest·vitest 실측).
  - pnpm 설치는 늘 `.bin`을 만들어 같은 프로젝트가 통과했다.
  - 이 플래그는 설치 트리를 tsc·type-aware ESLint의 모듈 해석에만 쓰던 때에 들어갔고, 그 해석은 `.bin`을 쓰지 않는다.
- 결정:
  - npm·yarn 1 설치 명령에서 `--no-bin-links`를 뺀다. 세 관리자가 모두 관리자 자신의 규칙으로 실행 링크를 만든다. `--ignore-scripts`, 위치·캐시·레지스트리 고정, lockfile 처리는 그대로다.
  - 설치 뒤의 링크 훑기가 `.bin`의 링크도 판정한다. 작업 사본과 패키지 캐시 밖을 가리키면 지우고 `dropped_inputs`·`links_outside_workspace_removed`로 남긴다. 새 사유나 기록 필드는 없다.
  - 설치 트리는 attempt마다 작업 사본에 새로 만들고(`cache.kind=attempt`) 공유 캐시는 내려받은 패키지만 담는다. 이전 플래그로 채운 캐시에서도 링크가 생기므로(yarn 1 실측) 캐시 키를 바꾸거나 고치지 않는다.
- 근거: 테스트 실행기는 대부분 `.bin`의 이름으로 불리고, `npm run`이 `PATH`에 `.bin`을 더하는 것이 프로젝트가 기대하는 환경이다. 링크는 관리자가 패키지의 `bin`을 정규화해 만들고(npm 11은 올라가는 이름을 마지막 이름으로 줄이고, 패키지 밖이나 없는 대상은 두 관리자 모두 링크하지 않음. 스냅샷 안 `file:` 패키지로 npm 11.16·yarn 1.22.22 실측), 남는 위험인 밖을 가리키는 링크는 이미 있는 훑기가 막는다. pnpm 트리가 이미 `.bin`과 링크를 담고 있어 분석기와 gitleaks의 처리도 바뀌지 않는다.
- 대안: 플랫폼이 설치한 패키지의 `bin` 필드를 읽어 링크를 직접 만드는 안은 문자열·객체 형식, scope 이름, Windows shim을 다시 구현해야 하고 관리자와 다른 결과를 낼 수 있다.
- 한계: yarn 1은 workspace 멤버의 실행 링크를 멤버의 `node_modules/.bin`에 두어 멤버 트리가 늘고, 이 트리도 `installed_dirs` 상한 256에 센다. 상한을 넘으면 설치가 `handler_error`로 끝나고 트리를 지우므로, 멤버가 매우 많은 yarn 1 저장소는 tsc·type-aware ESLint도 받은 의존성 없이 실행한다. npm은 스냅샷 안 `file:` 패키지의 대상 파일에 작업 사본에서 실행 비트를 준다. Windows의 shim 파일은 실측하지 않았다. 의존성 받기가 `tsconfig.json`이 있는 모듈이 있어야 실행하는 한계는 A176이 닫았다.

**A176 — 테스트를 실행하는 노드는 `tsconfig.json`이 없어도 실행할 테스트 스크립트가 있는 JS/TS 설치 루트의 의존성을 받는다.** (기록 2026-12-18) REQ-007, REQ-014와 TC-1473~TC-1475에 대해 다음을 확정한다.

- 이유:
  - JS/TS 의존성 받기는 설치 루트에 `tsconfig.json`이 있는 모듈이 있을 때만 실행했다. 읽는 쪽이 tsc와 type-aware ESLint뿐이라고 보았기 때문이다.
  - 그래서 `tsconfig.json`이 없는 JS 프로젝트는 `no_dependency_consumer`로 건너뛰어 설치된 트리가 없었고, 의존성을 선언한 테스트 스크립트는 `test_dependencies_unavailable`로 끝났다.
  - 테스트 노드 설정은 이미 분석 노드와 따로여서(`JSConsumer`를 켠다) 막은 것은 설치 루트별 tsconfig 검사 하나였다.
- 결정:
  - 의존성 설정에 "이 노드가 JS 테스트를 실행한다"는 값(`JSTests`)을 더하고 테스트 실행 처리기의 설정에만 켠다.
  - 그 값이 켜져 있으면 설치 루트는 tsconfig 모듈이 없어도, 그 루트가 맡는 패키지에 실행할 테스트 스크립트가 있고 job이 저장소 코드 실행을 허용할 때(`AllowRepositoryCode`) 읽는 쪽이 있는 것으로 센다. 허용하지 않는 job(포크 PR head, 빌드 스크립트 끔)은 테스트 task가 모두 거부되므로 받지 않는다. tsconfig 설치 루트는 허용과 상관없이 전과 같다. 패키지는 자기 위에서 가장 가까운 설치 루트에 속한다. workspace 루트의 lockfile에 스크립트가 멤버에만 있을 때와 루트에만 있을 때가 모두 해당한다.
  - 스크립트 선택과 패키지 거르기를 한 곳(`jsts.SelectTestScripts`·`jsts.TestPackages`)에 두고 테스트 실행과 의존성 받기가 같이 쓴다. 둘이 어긋나 설치와 실행이 갈라지지 않는다.
    - 스크립트 선택: `test:unit`·`test`, `test:module`·`test:integration`, `test:e2e`·`e2e`. 같은 명령은 한 번이고, 다른 스크립트를 부르기만 하는 `test`는 뺀다.
    - 패키지 거르기: 범위가 일부만 가리키는 패키지, 모듈 상한 밖, 제3자 디렉터리, 1 MiB 넘는 `package.json`을 뺀다.
  - 테스트 없는 분석은 그대로다. tsconfig 없는 JS만의 프로젝트는 `no_dependency_consumer`이고, tsconfig가 있는 설치 루트는 두 처리기에서 전과 같이 설치한다. lifecycle script 끄기, 스냅샷 밖 로컬 의존성, 지원하지 않는 lockfile, 오프라인, 할당량 검사는 그대로다.
- 근거:
  - 설치 루트의 설치는 한 번이고, 테스트 스크립트가 실행기(`jest`, `vitest`)와 프로젝트 의존성을 `node_modules`에서 찾는 것이 프로젝트가 기대하는 환경이다(A175).
  - 입력 비교 키(A97)는 바꿀 필요가 없다. job의 `Profile`이 환경 digest에 들어 있어(`internal/worker/run/inputs.go`) 테스트를 같이 실행하는 run과 그렇지 않은 run은 같은 소스여도 키가 다르다.
  - 소스 digest가 `package.json`의 스크립트를 담고, 환경 digest가 워커 빌드와 노드의 도구를 담으며, 이 동작은 그 둘로만 정해진다. 건너뜀 근거(`no_dependency_consumer`)의 뜻도 같다.
- 대안: 분석 처리기에서도 스크립트가 있으면 설치하는 안은 테스트를 실행하지 않는 분석이 아무도 읽지 않는 패키지를 받게 되어 택하지 않았다.
- 한계: 모든 테스트 스크립트가 설치를 필요로 한다고 가정하지 않는다. 의존성을 선언하지 않은 패키지는 설치할 것이 없어 `no_dependencies`다. 설치 루트가 맡는 패키지 하나에라도 실행할 스크립트가 있으면 루트 전체를 설치하므로 workspace에서 스크립트 없는 멤버의 의존성도 함께 받는다. 패키지는 자기 위의 가장 가까운 설치 루트 하나에 속한다고 보므로, 모듈로 잡히지 않는 하위 lockfile은 따로 세지 않는다.

**A179 — cgo 없이 타입 검사에 실패한 Go 패키지는 저장소 코드 실행 허가와 C 컴파일러가 있을 때 cgo를 켜고 한 번 더 확인한다(A155를 넓힌다).** (기록 2026-12-18) REQ-007/008/013과 TC-1496~TC-1505에 대해 다음을 확정한다.

- 이유: 기준선의 Go 프로젝트는 패키지가 둘이다. 라이브러리 패키지(파일 260개)의 제품 파일이 go-sqlite3의 cgo로만 정의되는 이름(`sqlite3.Error` 등)을 쓰고, 유일한 명령 패키지가 그 패키지를 import한다. A155의 두 번째 실행은 둘 다 빼므로 go vet·Staticcheck·errcheck 결과가 하나도 없었다([도구 분석의 품질](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/ROADMAP.md#도구-분석의-품질)).

- 결정:
  - **언제.** A155의 컴파일 확인(`go.list.compiled`)이 패키지나 시험 파일을 뺄 때만 cgo를 시도한다. 첫 실행이 성공한 프로젝트와 타입 오류가 아닌 실패는 전과 같다.
  - **조건.** job에 저장소 코드 실행 허가(`AllowRepositoryCode`, Rust 빌드 스크립트와 같은 값. 노드 에이전트가 노드 허가, 프로젝트 선택, 배정의 `offered.build_scripts`를 모두 볼 때만 켜고 포크 PR head면 끈다)가 있고, 운영자 tool path(`--toolchain-path`)에 `cc`가 있어야 한다. Windows는 시도하지 않는다.
  - **확인.** cgo를 켠 go list(`go.list.cgo`)와 컴파일 확인(`go.list.compiled.cgo`)을 한 번씩 실행한다. cgo를 켠 확인이 분석하는 패키지가 더 많으면, 같으면 시험 파일까지 분석하는 패키지가 더 많으면, 두 번째 실행을 cgo로 한다. 아니면 A155의 두 번째 실행 그대로이고 제약 `cgo_not_used`가 남는다.
  - **헤더가 없는 패키지.** cgo로도 컴파일되지 않는 패키지는 A155와 같이 `failed_typecheck`로 빠지고 컴파일러의 메시지가 남는다. 나머지 패키지는 cgo로 분석한다.
  - **시도하지 않을 때.** 허가가 없으면 `cgo_not_allowed`, 컴파일러가 없으면 `cgo_compiler_unavailable`이 작업 제약으로 남는다. 보고서는 사유마다 정적 분석 공백 한 줄(대상은 작업 key 목록)로 보인다.
  - **환경.** cgo 실행만 `CGO_ENABLED=1`이다. `CC`와, 있으면 `CXX`·`PKG_CONFIG`는 tool path에서 찾은 절대 경로다.
    - `PATH`는 go 실행 파일 디렉터리 뒤에 tool path 디렉터리를 둔다. 컴파일러 드라이버가 `as`·`ld`를 거기서 찾기 때문이다. go 디렉터리만 두면 `cannot execute 'as'`로 실패한다.
    - 환경은 명시적이므로 `CGO_CFLAGS`·`CGO_LDFLAGS` 같은 플래그 변수, `CGO_*_ALLOW`·`CGO_*_DISALLOW`, `PKG_CONFIG_PATH`는 넘기지 않는다. go 명령의 기본값(`-O2 -g`)과 플래그 허용 목록이 그대로 적용된다.
    - `GOFLAGS`(overlay만), `GOPROXY=off`, 캐시, temp, 제한시간, 출력 한도는 같다.
  - **기록.** cgo로 분석하면 inventory와 처리 파일은 cgo go list의 것이고, `cgo_disabled` 대신 `cgo_enabled`가 남으며, Staticcheck의 `target.properties.cgo_enabled`는 `"1"`이다. 쓰지 않은 cgo 확인은 문서에 싣지 않고 작업의 실행 기록에만 남는다. 그 실행의 정리가 불확실하거나 취소됐으면 작업은 그 실행으로 끝난다. 시간 초과는 A155 결과로 돌아간다.
  - **실행되는 것.** go 명령은 빌드에 드는 cgo 패키지(저장소, 그 모듈, `runtime/cgo`)마다 cgo 도구를 실행한다.
    - cgo 도구는 C 컴파일러로 전처리와 형식 확인용 컴파일을 한다. go 명령은 그 패키지의 C·어셈블리 파일을 컴파일하고 `_cgo_.o`를 시험 link한다.
    - `#cgo pkg-config:` 줄이 있으면 pkg-config를 실행한다. 만든 것은 실행하지 않는다.
    - go 명령은 `#cgo` 플래그와 pkg-config 출력을 허용 목록으로 거른다. `-fplugin`, `-B`, `-specs`, `@파일`, `-wrapper`, linker `--plugin`·`-T`는 막힌다(실측: `invalid flag in #cgo CFLAGS: -fplugin=…`).
    - `-I`의 절대 경로와 `#include "/절대/경로"`는 막지 않는다. 그래서 컴파일러는 서비스 계정이 읽을 수 있는 파일을 읽고, 오류 메시지가 그 줄을 인용할 수 있다.
  - **작업 등급.** cgo 실행은 저장소가 정한 프로그램을 실행하지 않으므로 `pack.Task.RepositoryCode` 선언과 관계없다. 작업은 계획대로 읽기 전용 분석기(`Slots`)다. 쓰는 곳은 task temp와 [Go 빌드 캐시](../analyzers/go.md#go-빌드-캐시)뿐이다. 허용 목록이 출력 위치를 바꾸는 플래그(`-o`, `-M*`, `-save-temps`)를 막는다. 소유자 프로젝트 실측에서 작업 사본 변경 제약은 없었다.
  - **위치.** cgo가 만든 Go 파일은 `//line`으로 원본 줄을 가리키므로 진단은 저장소 파일의 줄에 붙는다. 캐시나 작업 디렉터리를 가리키는 진단은 지금처럼 스냅샷 밖 위치로 남는다. Staticcheck는 cgo 파일의 미사용 코드(U1000)를 보고하지 않는다(실측). 그 파일이 있으면 `unused_not_reported_in_cgo_files`가 남는다.
  - **입력 key와 생략 기준.** 새 제약 다섯 개(`cgo_enabled`, `cgo_not_allowed`, `cgo_compiler_unavailable`, `cgo_not_used`, `unused_not_reported_in_cgo_files`)는 생략 기준이 되지 않는다(`skipbasis.DeniedByDefault`). cgo 결과는 노드의 컴파일러, 헤더, pkg-config 파일에 달렸는데 헤더와 pkg-config 파일은 key에 넣을 수 없다. 그래서 컴파일러를 노드 사실에 더하지 않는다. cgo를 시도하지 않은 실행은 key가 전과 같다.
  - **기존 테스트.** `go test`(`internal/worker/testexec`)도 `CGO_ENABLED=0`이라 같은 프로젝트의 테스트가 같은 이름으로 빌드에 실패한다. 이 결정은 그것을 바꾸지 않는다.
- 근거:
  - cgo 이름을 쓰는 프로젝트는 개발자의 빌드가 cgo다. 그 빌드 문맥으로 분석하는 것이 결과를 버리는 것보다 제품 방향(허용적인 기본값과 한계 기록)에 맞다.
  - 컴파일러는 저장소의 C 코드와 `#cgo` 플래그를 읽고 호스트 파일을 읽을 수 있다. 저장소 코드 실행 허가가 이미 그 저장소의 코드(빌드 스크립트, 기존 테스트)를 서비스 계정으로 실행하게 하므로 이 범위를 덮는다. 허가가 없는 job(관리자 스위치가 끈 다른 사용자의 실행, 포크 PR head)은 시도하지 않는다.
  - 두 번 확인해 고르면 헤더 하나가 없는 노드에서 cgo 없이 분석되던 패키지를 잃지 않는다.
  - Go 빌드 캐시는 `CC`, cgo 플래그, 컴파일러 판, 패키지 디렉터리를 key에 넣으므로 cgo와 cgo 없는 항목이 섞여 다른 결과를 내지 않는다. 같은 파일과 의존성의 패키지는 두 문맥에서 같은 결과다. 이 저장소 루트 모듈의 실행은 바꾸기 전과 관찰·처리 파일·제약이 같았다.
- 대안:
  - 늘 cgo를 켜는 안(A155가 버린 안): 모든 Go 프로젝트의 빌드 문맥과 컴파일러 의존이 바뀐다. 택하지 않았다.
  - cgo를 먼저 시도하는 안: 첫 실행이 성공하는 프로젝트도 C 컴파일을 하게 된다.
  - 허가 없이도 cgo를 켜는 안: 컴파일러가 호스트 파일을 읽는 범위가 허가 밖으로 넓어진다.
  - 패키지마다 문맥을 골라 두 실행의 결과를 합치는 안: 작업 하나가 두 빌드 문맥의 관찰을 섞는다.
- 한계:
  - 첫 실행이 타입 오류가 아닌 이유로 실패하면 시도하지 않는다. 모든 파일이 `import "C"`인 저장소 패키지를 다른 패키지가 import하면 cgo 없는 첫 go vet이 `vet_failed`로 끝나므로 이 경우다(실측).
  - 시험 파일이 직접 `import "C"`하면 go 명령이 두 문맥 모두에서 거부한다(`use of cgo in test not supported`).
  - Go 빌드 캐시는 패키지 디렉터리 밖 헤더의 변경을 모른다(실측). 작업 사본 경로가 attempt마다 달라 저장소 패키지는 다시 컴파일하지만, 모듈 캐시 안 패키지의 cgo 결과는 시스템 라이브러리를 올려도 프로젝트 캐시가 남은 동안 옛 형식을 쓴다.
  - 처음 C 컴파일은 오래 걸린다. 소유자 프로젝트의 첫 cgo 컴파일 확인은 53초였다(SQLite 소스 포함). 실행마다 제한시간은 같다.
  - Windows와 `cc`가 없는 노드는 전과 같다.
- 자세한 동작: [cgo를 켠 확인](../analyzers/go.md#cgo를-켠-확인), [보안](../SECURITY.md)

**A180 — 저장소 안 파일을 가리키는 import를 찾지 못하면 그 파일들만 판단하지 않는다(A141·A163을 넓힌다).** (기록 2026-12-18) REQ-007/013과 TC-1506~TC-1512, TC-1515에 대해 다음을 확정한다.

- 이유:
  - 모델 없이 돌린 이 저장소의 실행에서 웹 모듈의 tsc는 오류가 하나(`TS2307`, `./generated/doctor-validator.js`)였다. 의존성은 모두 받았다.
  - 그런데 tsc와 type-aware ESLint가 `failed`(`dependency_unavailable`)로 끝나, ESLint가 파일 180개에 낸 결과까지 버렸다.
- 원인:
  - `generated/doctor-validator.js`는 저장소가 빌드 때 만드는 파일이고 git이 무시한다. 스냅샷에는 없다.
  - TS2307은 공백 코드다. 공백이 하나라도 있으면 tsc·type-aware 실행은 실패이고 진단을 모두 보류한다([A26](#분석기)). A141(자산 import)과 A163(TS7016)은 공백이 아닌 경우를 가려냈지만, 상대 경로의 import 하나가 프로그램 전체를 실패시키는 경우는 가려내지 않았다.
  - 같은 실행의 `tsc.m05`는 원인이 다르다. `node:test`의 타입 정의(`@types/node`)가 없어 TS2591이다. 설치되지 않은 패키지이므로 전과 같이 공백이다.
- 결정(TS/JS):
  - 파일 단위 TS2307, 그리고 `./`·`../`로 시작하는 TS2882가 스냅샷 안을 가리키고 `node_modules`를 지나지 않으면 저장소 안 import다. 패키지, 스냅샷 밖으로 나가는 경로, 절대 경로, 별칭(`paths`, `#imports`)은 전과 같이 공백이다. 자산 파일(A141)은 먼저 가린다.
  - 저장소 안 import를 찾지 못하면 공백이 아니라 그 파일들의 한계다(`repository_imports_unresolved`). 작업은 성공하고 나머지 파일의 결과는 그대로다.
  - 판단하지 않는 파일은 import한 파일과, 그 파일을 상대 경로로 가져오는 파일 모두다(import 그래프의 닫힘). 이유는 실측이다. 모듈이 없으면 그 값은 `any`가 되고, `any`는 export를 따라 번진다. 실제 tsc 6.0.3으로, 없는 모듈을 import한 `a.ts`와 `a.ts`가 내보낸 값을 쓰는 `b.ts`에서 둘 다 `TS7006`(암묵적 any 매개변수)이 났다. `b.ts`는 없는 모듈을 import하지 않는다. type-aware ESLint는 `b.ts`에도 `no-unsafe-assignment`·`no-unsafe-call`·`no-unsafe-member-access`·`no-unsafe-return`을 냈다. 모듈이 있으면 둘 다 나지 않는다.
  - 판단하지 않는 파일의 결과는 보고서에 넣지 않는다. 원시 출력에는 그대로 있다. 파일은 단위 상태 `dependency_gap`이고 처리한 파일에서 뺀다.
  - 판단하지 않는 파일이 검사한 파일의 절반을 넘으면 전과 같이 `failed`(`dependency_unavailable`)다. 대부분의 파일이 타입을 잃은 프로그램에서 남은 결과로 성공이라고 말하지 않기 위해서다. 정확히 절반은 성공이다. 같은 규칙을 tsc와 type-aware ESLint가 쓴다.
  - 공백이 하나라도 더 있으면(없는 패키지, 설정 오류) 전과 같이 실패다.
  - 저장소 안 import의 도구 오류(`dependency`)는 성공한 작업의 envelope에 둘 수 없다. 그래서 `coverage.units_not_analyzed`에 적는다. 항목은 scope `import`, `unit`은 지정자, `path`는 import한 파일, 사유 `module_not_found`이고 64개까지다.
  - 실패로 끝나는 경우에는 도구 오류로도 남긴다.
  - 보고서는 없는 모듈마다 정적 분석 공백 한 줄을 둔다. 코드 `repository_import_unresolved`, 이름 "저장소 안에서 찾지 못한 모듈", `subject`는 `작업 key · 지정자 · 처음 import한 파일`이고 import한 파일이 더 있으면 ` · +N`이 붙는다.
- 근거:
  - 소유자의 규칙은 한 부분의 실패가 한 언어의 결과 전체를 없애지 않고 빠진 것을 한 줄로 보이는 것이다([도구 분석의 품질](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/ROADMAP.md#도구-분석의-품질)). Go(A155)와 파일 단위(A150)가 같은 방향이다.
  - 저장소 안 파일은 플랫폼이 받을 수 있는 의존성이 아니다. 저장소가 만들거나 빠뜨린 파일이다.
  - 닫힘을 쓰는 불변식은 실측으로 확인한다. 없는 모듈의 실행에서 보고한 결과는 모두 모듈이 있는 실행(타입을 쓴 stub)에서도 나온다. 이 저장소의 사본에서는 웹 모듈의 tsc가 `failed`에서 `succeeded`(파일 167개 중 25개를 판단하지 않음)로, type-aware ESLint가 `failed`·결과 0건에서 `succeeded`·결과 1,110건으로 바뀌었다.
- 대안:
  - 진단이 난 파일만 뺀다: `b.ts`처럼 모듈을 import하지 않는 파일의 `any` 결과가 샌다(위 실측).
  - ESLint의 문구("could not be resolved", "error typed")로 `any`에서 온 진단만 가른다: 문구가 규칙마다 다르고(`on an any value`), 컴파일러 판에 묶인다.
  - TS2307을 공백 코드에서 빼거나 `noImplicitAny`를 끈다: 없는 패키지까지 조용히 지우고 저장소 설정을 바꾼다(A141·A163과 같은 이유로 택하지 않는다).
- 한계:
  - 별칭(`paths`, `#imports`)과 workspace 형제 패키지로 가져오는 파일은 닫힘이 따라가지 못한다. 그런 import를 찾지 못하면 전과 같이 공백이다.
  - 닫힘은 `import`·`export ... from`·`import()`·`require()`의 상대 경로 문자열을 글자 그대로 읽는다. 주석 안의 import 문도 센다(더 많이 뺀다). 파일은 2MB, 20,000개까지 읽는다.
  - 판단하지 않는 파일에는 `any`와 무관한 실제 결과도 있다. 위 실험에서 `b.ts`의 `TS2322`는 모듈이 있어도 나온다. 보고서에서는 빠지고 원시 출력에 남는다.
  - 가져오는 파일이 많은 모듈을 없애면 절반을 넘어 전체가 실패한다. 이 문턱은 실측이 아니라 정한 값이다.
  - 보고서 생성기 판은 올리지 않았다. 같은 입력에서 보고서가 달라지지 않고, 새 envelope(scope `import`)만 새 공백 줄을 만든다.
- 자세한 동작: [의존성 공백](../analyzers/javascript.md#의존성-공백)

**A191 — 모듈이 요구하는 Go가 노드의 Go보다 높으면, 노드의 Go 모듈 캐시에 이미 있는 toolchain을 직접 실행해 그 모듈의 Go 작업을 돈다.** (기록 2026-12-19) REQ-007/008, NFR-007과 TC-1580~TC-1583에 대해 다음을 확정한다.

- 배경: Go 작업은 노드의 `go`와 `GOTOOLCHAIN=local`로 돈다. go.mod의 `go` 줄이 노드의 Go보다 높으면(노드 1.27.4, go.mod 1.27.5) 그 프로젝트의 Go 작업이 모두 failed / `toolchain_unavailable`로 끝나 Go 분석을 받지 못한다. 운영자의 `go` 실행이 같은 판의 toolchain을 노드의 모듈 캐시(`golang.org/toolchain@v0.0.1-go1.27.5.linux-amd64`)에 이미 두었을 수 있다.
- 결정:
  - 요구하는 판은 go.mod의 `go` 줄과 `toolchain` 줄 가운데 높은 쪽이다(`default`·`local`은 판이 아니다). 노드의 판은 GOROOT의 `VERSION`에서 읽는다. 요구가 없거나 노드가 채우거나 노드의 판을 읽지 못하면 노드의 Go 그대로다.
  - 서비스가 이미 찾은 노드의 모듈 캐시에서만 찾는다. 저장소의 경로는 쓰지 않는다. 요구를 채우는 판 가운데 가장 낮은 것(같은 판이 있으면 그것)을 디렉터리 이름만으로 먼저 고르고, 그 하나만 확인한다. 확인에 실패하면 더 높은 판으로 넘어가지 않고 `go_toolchain_unverified`로 끝낸다(다른 toolchain을 조용히 쓰지 않고, 쓰지 않을 후보를 해시하지도 않는다). 캐시에서 `bin/go`까지 링크 없는 실제 디렉터리·파일이고 `bin/go`가 실행 가능하며 `src/runtime`이 있어야 한다. 그 `go version`이 디렉터리 이름의 판을 보고해야 쓴다. 맞는 판이 캐시에 없으면 노드의 Go로 돌고 결과는 이전과 같다.
  - 그 모듈의 의존성 받기·go vet·Staticcheck·errcheck·`go test`가 같은 toolchain을 쓴다. `PATH`는 그 toolchain의 `bin`이고 `GOROOT`는 주지 않는다. 노드의 Go로 빌드한 Staticcheck·errcheck는 그 `go`를 불러 그대로 돈다(이 노드에서 시험했다). 의존성 받기와 go vet·Staticcheck의 첫 실행은 `go version`이어서 쓴 판이 기록에 남는다.
  - 작업의 한계 코드에 `go_toolchain_from_module_cache`(참고, 실패 아님)를 붙인다.
  - 캐시에 있으나 확인에 실패한 toolchain은 쓰지 않고 `go_toolchain_unverified`(분석 공백)를 붙인다. 이때 노드의 Go로 돌아 결과는 `toolchain_unavailable`이다.
  - 노드의 모듈 캐시를 나중에 채우면 같은 입력이 다르게 분석될 수 있어 건너뜀 근거의 거부 목록에 둔다.
  - 실행 파일 검사가 보호 경로 안의 파일을 거부하므로, 이 경우에만 노드의 모듈 캐시를 보호 경로에서 뺀다. 작업 사본과 스냅샷의 보호는 그대로다.
- 위협과 확인: 노드의 모듈 캐시를 저장소 코드가 쓸 수 있으면 한 저장소가 toolchain을 심어 다른 프로젝트의 분석에서 실행되게 할 수 있다.
  - 사실: 의존성 받기는 run별 캐시에 쓰고 운영자 캐시는 `file://` 출처로 읽기만 한다. go vet·Staticcheck·errcheck는 저장소 코드를 실행하지 않는다(cgo 끔). 그러나 `go test`와 허용된 빌드 스크립트는 저장소 코드이고, 받기 캐시가 없으면 운영자 캐시를 `GOMODCACHE`로 받아 서비스 계정으로 돈다. 네임스페이스(user·net·pid)는 있으나 파일 시스템 제한은 없고, executor의 보호 경로는 위생일 뿐 격리가 아니다. 저장소 코드를 실행하도록 허용하는 것이 기본 설정이므로 그런 run을 제외하면 기능이 기본 설정에서 꺼진다. 그래서 run으로 가르지 않고 위조할 수 없는 확인을 둔다.
  - 확인: 다음을 오프라인으로 증명한다.
    - 모듈 캐시 루트·`golang.org`와 toolchain 안의 모든 디렉터리·파일(해시를 계산하며 지나가는 전부)이 서비스 계정 소유이고, 그룹·다른 사용자 쓰기 권한이 없으며, 링크가 아니고, 파일은 하드링크가 하나뿐이다.
    - `go version`의 판이 맞다.
    - 추출 파일에서 다시 계산한 `h1:` 해시가 체크섬 DB의 서명된 로그에 있다. go 명령이 이미 저장한 `lookup/` 기록·`tile/` 타일·서명된 트리 헤드만 읽는다. 서명 키는 `sum.golang.org`의 Ed25519 공개 키를 코드에 박았다.
  - 캐시가 스스로 기록한 `.ziphash`는 같은 계정이 함께 고칠 수 있어 근거로 쓰지 않는다.
  - 구현은 `golang.org/x/mod`를 의존성으로 더하지 않고 표준 라이브러리로 했다. 노트 서명 확인과 타일에서 루트 해시를 다시 계산하는 증명은 작다.
  - 기록이 없는 캐시(체크섬 DB를 끄고 받은 toolchain)는 쓰지 못한다.
  - 증명하는 것: 서비스 계정의 코드가 캐시를 고쳤더라도, 통과한 toolchain의 바이트는 Go 프로젝트가 낸 것이다(위조한 파일과 다시 쓴 ziphash는 서명된 로그에 없다). 확인은 작업이 시작될 때마다 파일을 다시 해시한다. 해시는 모든 파일을 덮는다. go 명령이 toolchain 압축을 푼 뒤 `_go.mod`를 같은 디렉터리의 `go.mod`로 복사해 두는데(zip에는 `go.mod`가 `_go.mod`로 들어 있다), 바이트가 같은 `_go.mod`가 옆에 있는 `go.mod`만 해시에서 빼고, `src/go.mod`·`src/cmd/go.mod`를 포함한 나머지는 모두 해시한다. 옆에 `_go.mod`가 없거나 내용이 다른 `go.mod`는 zip에 없던 파일이어서 확인에 실패한다.
  - 증명하지 못하는 것: 확인과 실행 사이에 같은 계정으로 동시에 도는 코드가 파일을 바꾸는 경우다. 기존 경계이고, 노드의 `go` 자체도 같은 계정이 쓸 수 있을 때와 같다. 새 트리 헤드에 요구되는 ML-DSA-44 서명은 확인하지 않고 Ed25519 서명만 확인한다.
  - 남는 위험: 운영자가 허용해 저장소에서 실행하는 코드는 서비스 계정으로 돈다. 다른 작업이 도는 동안 그 계정이 쓸 수 있는 모든 파일을 바꿀 수 있다. 노드의 `go`, 분석기, 그리고 확인과 사용 사이의 모듈 캐시 toolchain이 그렇다.
    - 서명 확인은 확인 전에 일어난 변경을 막고 실행 중의 변경은 막지 못한다.
    - 확인이 끝났는지 알 수 없을 때(확인용 `go version` 프로세스의 정리가 확정되지 않을 때)는 다른 go로 계속하지 않는다. 그 작업을 `cleanup_uncertain`으로 끝내며, 그 시도는 `recovery_required`가 된다.
    - 확인은 toolchain을 쓰는 작업마다 그 작업이 시작될 때 다시 한다(작업 사이에 남기는 기억 없음). 창을 좁힐 뿐 닫지 못한다. 닫으려면 저장소 코드 실행에 파일 시스템 격리(읽기 전용 마운트)가 있어야 하며 만들지 않았다.
    - run별 제한, 개인 복사본, 하드링크는 같은 계정이 쓸 수 있어 보호가 되지 못해 쓰지 않는다.
  - 실행 제한은 노드의 go와 같다. 캐시의 toolchain으로 도는 작업도 같은 executor 제한(환경변수 목록, 작업 디렉터리, 제한시간, 출력 한도)을 받고, `go test`는 같은 네임스페이스 샌드박스(user·net·pid) 안에서 돈다.
    - 다른 점은 하나다. executor가 보호 경로 안의 실행 파일을 거부하므로, 의존성 받기·go vet·Staticcheck에서는 노드의 모듈 캐시를 보호 경로에서 뺀다. 작업 사본과 스냅샷은 그대로 보호한다.
- 대안:
  - 노드의 go가 `GOTOOLCHAIN=auto`로 바꾸게 한다(`GOPROXY=off`): go는 toolchain을 모듈로 받아 캐시에 없는 파일을 프록시와 체크섬 DB에 묻는다. 이 노드에서 `GOSUMDB=off`와 함께 `verifying module: checksum database disabled`로 실패했다. 네트워크에 닿을 길이 남는 방식이라 쓰지 않는다.
  - 없는 toolchain을 내려받는다: 서비스는 아무것도 내려받지 않는다.
  - 노드의 `go`를 올리라고 안내만 한다: 캐시에 이미 있는 판이 있을 때 그 프로젝트의 분석을 불필요하게 막는다.

**A194 — mypy가 같은 이름의 모듈 때문에 멈추는 범위는 모듈 이름이 겹치지 않는 묶음으로 나눠 묶음마다 실행한다.** (기록 2026-12-19) REQ-007/008/013과 TC-1600~TC-1604에 대해 다음을 확정한다.

- 배경: mypy는 받은 두 파일의 모듈 이름이 같으면 `Duplicate module named`(위치 없는 레코드 하나, exit 2)로 멈추고 아무것도 검사하지 않는다.
  - 실제 실행에서 한 저장소의 루트 Python 범위(파일 57개)가 이것으로 `failed`/`mypy_failed`가 되어, 그 범위의 저장소 스크립트까지 검사받지 못했다. 하이픈이 든 형제 디렉터리 두 곳에 같은 이름의 파일이 있었고 `__init__.py`는 없었다.
  - 2.4.1로 잰 이름 규칙([mypy 같은 이름 모듈](../analyzers/python.md#mypy-같은-이름-모듈)): 기준 디렉터리는 모듈 디렉터리와 src 배치의 `src`이다. 식별자가 아닌 디렉터리에서 이름이 끊기고, `__init__`이 있는 디렉터리만 이름에 든다.
  - 그래서 `my-app/corpus.py`와 `other-tool/corpus.py`, `2024/main.py`와 `main.py`, `foo/x.py`와 `foo-stubs/x.pyi`, src 배치의 `src/pkg`와 루트의 `pkg`가 같은 이름이다.
  - 같은 규칙을 몰라 처리 파일 대조가 `scripts-dev/check.py`를 `scripts-dev.check`로 찾았고, mypy가 검사한 파일을 처리하지 않은 파일로 셌다.
- 결정:
  - 실행 전에 mypy의 `crawl_up`과 같은 규칙으로 파일마다 모듈 이름과 기준 디렉터리를 계산한다. 이름이 겹치지 않으면 한 번 실행하고 기록은 이전과 바이트까지 같다(기존 replay 관찰 문서 67개를 비교했다).
  - 겹치면 같은 기준 디렉터리의 파일을 한 단위로 묶는다. 단위를 이름이 겹치지 않는 첫 묶음에 넣고, 없으면 새 묶음을 연다. 묶음마다 같은 플래그·캐시·한도로 mypy를 한 번 실행한다. 묶음은 16개까지이고 넘는 단위는 검사하지 않고 기록한다. 실행은 작업의 제한시간 하나를 나눠 쓴다.
  - 같은 디렉터리를 함께 두는 것은 import 해석 때문이다. 한 실행 안에서 import는 그 실행에 준 같은 이름의 파일로 풀린다. n번째 같은 이름 파일을 n번째 묶음에 두는 방식은 묶음 수가 가장 적지만, `other-tool/run.py`가 `my-app/corpus.py`를 읽어 없는 속성 오류를 냈다(실측). 단위끼리 서로 다른 이름으로 겹치면 가장 적은 수보다 많은 묶음을 쓸 수 있다.
  - 나눠 실행한 작업에는 `mypy_same_name_modules_split_runs`를 남긴다. 다른 묶음에만 있는 이름의 import는 풀리지 않을 수 있고, 진단은 함께 실행한 파일에 달릴 수 있다. 검사하지 않은 파일은 `mypy_same_name_modules_not_type_checked`와 대상 속성 `same_name_files_not_type_checked`에 남기고 처리하지 않은 계획 파일로 센다.
  - 계산이 mypy와 달라 나눈 뒤에도 중복이 나오면, 측정한 레코드 모양일 때만 뒤 파일을 빼고 그 묶음을 다시 실행한다(작업마다 4번). 그 밖이면 이전처럼 `mypy_failed`다.
  - 한 실행의 제한시간 초과, 확정되지 않은 정리, 취소는 기존 규칙대로 작업을 끝내고 뒤의 실행은 시작하지 않는다. 처리 파일 대조도 같은 이름 계산을 쓴다.
  - 판 번호: 규칙 팩 `codeye-python-mypy@1`의 선택(인자)은 그대로여서 올리지 않는다. 관찰 문서의 모양도 그대로다. 실행이 늘고 제약 코드와 대상 속성이 더해질 뿐이어서 스키마도 그대로다. 어댑터 판은 스텁 옆 소스를 뺀 변경([TC-1319](../testing/operations.md#운영))처럼 올리지 않는다.
  - 건너뜀 근거(A97)에서 두 코드는 거부 목록에 둔다. 묶음은 파일 이름에서 오지만, 중복으로 뺀 파일은 mypy의 오류에서 오고 그 오류가 되풀이된다고 보장할 수 없기 때문이다.
- 대안:
  - 한 파일을 `--exclude`로 뺀다: 실행은 한 번이지만 뺀 파일과 그 디렉터리의 스크립트가 검사되지 않는다. 묶음 실행은 모두 검사한다.
  - 저장소 파일 이름을 바꾸거나 `__init__.py`를 더한다: 작업 사본을 바꾸는 일이라 입력 보호에 어긋나고, 패키지 이름이 될 수 없는 디렉터리에는 쓸 수도 없다.
  - `--namespace-packages`만 쓴다: 2.4.1에서 이미 기본으로 켜져 있고 `--explicit-package-bases`와 함께 위 결과를 냈다. 식별자가 아닌 디렉터리에서 이름이 끊기는 것은 바뀌지 않는다.
  - 기준 디렉터리마다 MYPYPATH를 바꿔 실행한다: 같은 이름은 여전히 한 실행에 둘이다.
  - mypy의 오류만 읽고 매번 다시 실행한다: 오류는 첫 중복 하나만 알려 주어 실행 수가 중복 수만큼 늘고, 어느 파일이 어느 import를 읽을지 정할 수 없다. 그래서 대체 경로로만 둔다.
  - 이전처럼 실패로 둔다: 범위의 다른 파일까지 검사받지 못한다.

**A220 — 결과가 보고서에 남지 않거나 다른 분석기와 겹치는 작업은 계획하지 않는다. 의존 그래프는 좁힌 범위에서도 통째로 든 모듈을 본다.** (기록 2026-12-22) REQ-007, REQ-013과 TC-1720~TC-1723에 대해 다음을 확정한다.

- 결정:
  - **제외한 모듈.** 저장소 설정의 `exclude`에 소스가 모두 걸리는 모듈의 분석기 작업은 계획하지 않는다. 진단이 모두 보고서에서 빠지므로 실행할 까닭이 없다. 판단은 composite 한곳에서 하고 분석기의 계획은 그대로다. 다른 모듈의 task key는 바뀌지 않아 이전 실행과 이어진다. 비밀정보 검사는 설정과 관계없이 전체를 본다(A114).
  - **mypy.** 저장소가 mypy를 설정하지 않았고 노드가 pyright를 실행할 수 있으면 pyright만 실행한다. 두 검사기의 결과는 모두 참고에 놓이고 같은 곳을 두 번 짚는다. 분석기 서술의 `Alternative`와 작업의 `ToolsNotSetUp`으로 정한다.
  - **의존 그래프.** 모듈의 소스가 모두 범위에 있으면 그 모듈의 관계를 분석한다. 디렉터리가 아니라 파일로 판단하므로 소스가 모두 `src`에 있는 패키지는 `src`만 골라도 분석한다.
- 대안:
  - 분석기마다 제외 파일을 빼고 계획하는 안: 분석기 스무 개의 계획을 고쳐야 하고, 타입 검사기는 제외 파일을 읽어야 다른 파일을 맞게 검사한다.
  - 일부만 범위에 든 모듈도 분석하는 안: 범위 밖 파일을 지나는 순환을 놓치고도 순환이 없다고 말하게 된다.
- 자세한 동작: [타입 검사기 선택](../analyzers/python.md#타입-검사기-선택) · [JS/TS 모듈 의존 규칙](../analyzers/javascript.md#jsts-모듈-의존-규칙) · [분석기 목적](../ANALYZERS.md#분석기-목적)

**A276 — Cargo 작업 공간과 별도 앱을 실행 단위로 구분한다.** (기록 2026-12-25) REQ-007,008,012,014,015와 TC-115,200,1938. A27과 A43의 모듈 경계와 잠금 파일 사용을 구체화한다.

- 설치한 Cargo 1.99.1의 오프라인 `metadata --no-deps`로 확인했다. 일반 패키지 아래의 앱, 자체 작업 공간, 명시적으로 제외한 디렉터리는 각각 자체 루트를 갖는다. `members`에 없는 경로 의존성은 작업 공간에 포함될 수 있다. 명시한 멤버는 제외 경로보다 앞서지만 글로브로 고른 멤버는 제외할 수 있다.
- [모듈 계획](../analyzers/rust.md#rust-계획)은 스냅샷의 설정 해시를 확인하고 같은 규칙을 의존성 받기·검사·테스트에 적용한다. 해석에 실패하면 기존 상위 범위를 유지한다. 소속이 불분명한 파일의 미분석 기록을 지우지 않는다.
- [준비한 잠금 파일](../analyzers/dependencies.md#rust-의존성-받기)을 모듈마다 따로 둔다. 하위 앱의 테스트에서도 받기 때 선택한 버전을 쓰며 상위 앱의 잠금 파일이나 다른 실행의 캐시를 적용하지 않는다. 외부 의존성이 없어도 잠금 파일은 필요할 수 있다.

**A325 — 패키지 관리자가 명시한 버전 불일치를 설치 실패 원인으로 구분한다.** (기록 2026-12-30) REQ-014,055,056과 TC-1988.

같은 작업 사본에서도 설치한 도구의 버전에 따라 의존성 준비 여부가 달라진다. npm과 pnpm이 설치를 종료하면서 명시한 엔진 오류를 별도로 기록한다. 버전 경고 뒤에 다른 원인으로 실패할 수 있으므로 경고나 일반 문장으로 판단하지 않는다. 이 오류는 잠금 파일을 풀어 다시 설치하는 조건에 포함하지 않는다.

교차 검토의 빌드·기본 검사와 앱 실행 담당자는 해당 모듈에서 확인한 JS 패키지 관리자 버전을 함께 받는다. 프로젝트가 요구한 버전은 해당 선언 파일에서 별도로 확인한다. 플랫폼이 임의로 설치 도구를 바꾸지 않는다. 노드의 도구를 교체하면 같은 프로젝트에서도 준비가 가능하므로 버전 불일치를 다음 예약 분석을 생략할 근거로 쓰지 않는다.

**A336 — 타입 검사에서 로컬 자산으로 확인한 경로 별칭을 구분한다.** (기록 2027-01-01) REQ-007,013과 TC-1202~1204, TC-1999.

TypeScript가 스타일시트의 부수효과 import를 해석하지 못하면 TS2882를 기록한다. 같은 파일을 상대 경로로 가져오면 A141에 따라 자산으로 확인할 수 있는데, 경로 별칭을 쓰면 의존성을 준비한 뒤에도 타입 검사 두 개가 모두 실패하고 다른 진단도 보류됐다.

tsc와 타입을 사용하는 ESLint가 같은 스냅샷의 설정과 파일 목록을 사용한다. 해당 검사에 지정한 설정만으로 부수효과 import가 실제 자산 파일 하나로 연결되면 A141의 한계와 원시 출력을 유지하고 독립적인 진단을 남긴다. 파일이 없거나 코드 파일이면 별칭을 의존성 공백으로 유지한다. 상대 경로의 누락과 영향 범위는 A180을 따른다. 컴파일러 버전 차이와 분석 범위도 따로 기록한다.
