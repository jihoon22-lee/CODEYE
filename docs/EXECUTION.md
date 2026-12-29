# 실행

[저장소 코드 실행 권한](#신뢰와-실행-권한)과 [기존 테스트 실행](#기존-테스트-실행)은 분석이 저장소의 코드를 언제 실행하는지 설명한다. [분석 단계 실행](#분석-단계-실행)은 열세 단계를 어떻게 차례로 하는지 설명한다. [Native 실행기](#native-실행기), [격리 공간](#격리-공간), [명령 도구](#명령-도구), [노드 에이전트](#노드-에이전트), [노드 프로토콜](#노드-프로토콜), [워커 풀과 자동 증감](#워커-풀과-자동-증감), [예약](#예약)에서 실행 세부를 확인한다. 상태 전이와 데이터 모델은 [아키텍처](ARCHITECTURE.md), 서비스 시작과 백업은 [운영](OPERATIONS.md), 노드 경로의 HTTP 계약은 [API](API.md)에 있다.

**차례**: [객체와 범위](#객체와-범위) · [신뢰와 실행 권한](#신뢰와-실행-권한) · [기존 테스트 실행](#기존-테스트-실행) · [분석 단계 실행](#분석-단계-실행) · [Native 실행기](#native-실행기) · [격리 공간](#격리-공간) · [명령 도구](#명령-도구) · [노드 에이전트](#노드-에이전트) · [노드 프로토콜](#노드-프로토콜) · [배정과 자원 회계](#배정과-자원-회계) · [워커 풀과 자동 증감](#워커-풀과-자동-증감) · [여러 노드에서 확인한 것](#여러-노드에서-확인한-것) · [예약](#예약)

## 객체와 범위

- 노드는 실제 PC나 서버다. 에이전트는 노드의 상주 관리자다. 워커는 한 번에 한 run attempt를 실행하는 프로세스다.
- 에이전트는 controller에 outbound API 연결을 만든다. SSH는 쓰지 않는다. 노드와 워커는 DB나 전체 프로젝트 자격증명에 접근하지 않는다.
- 노드는 등록 토큰이 정한 pool 하나에 속한다. pool은 OS·도구·신뢰 수준·소스 접근 특성이 같은 용량 묶음이다.
- 자동 증감은 등록된 노드 안에서 워커를 만들고 줄인다. VM 생성·삭제(CapacityProvider)는 설계 계약(미구현)이다.
- Native 실행이 기본 제품 경로다. 특정 분석 도구가 그 OS를 지원하지 않으면 그 도구만 `unsupported`로 표시한다. Windows 사용자에게 WSL이나 Docker를 요구하는 것으로 Native 목표를 대신하지 않는다. WSL은 별도의 Linux 노드로 등록할 수 있다.
- 실행기는 Linux와 Windows만 지원한다. 다른 OS는 `platform_unsupported`로 실행하지 않는다.

## 신뢰와 실행 권한

- 정적 분석도 JS 설정, build script, compiler plugin, proc macro 등을 실행할 수 있다. "정적"이라는 이름만으로 무실행으로 분류하지 않는다.
  - 허가를 받아야 하는 정적 분석 쪽 실행은 Rust cargo check·clippy·rustdoc과 C/C++ compile DB 생성(CMake configure, [compile DB 생성](analyzers/c-cpp.md#compile-db-생성))이다. 이 작업들은 시스템 C 도구를 이름으로 찾으므로 자식 `PATH`에 `--toolchain-path`가 들어간다.
  - Go 분석기 셋도 cgo 없이 패키지를 뺄 때 같은 허가가 있으면 cgo를 켜고 한 번 더 확인한다. 이 확인은 C 컴파일러와 pkg-config를 실행하므로 `PATH`에 `--toolchain-path`가 들어간다([cgo를 켠 확인](analyzers/go.md#cgo를-켠-확인), [A179](decisions/analyzers.md#분석기)).
- Native에서 실행되는 자식은 실행 계정의 권한을 가진다. 디렉터리 복사, venv, 환경변수 allowlist는 보안 샌드박스가 아니다. 신뢰 경계가 다른 프로젝트는 별도 계정·노드를 쓴다.
- 같은 OS 사용자로 도는 분석 도구는 `<state-dir>/node.json`(노드 비밀값)을 읽을 수 있다. 파일 권한 0600은 같은 사용자를 막지 못한다. 실행 계정 분리는 운영 배치에서 한다.
- 저장소 코드 실행에는 프로젝트의 `run_build_scripts`, 실행자에 대한 서비스의 허용 범위, 노드의 실행 허가를 모두 적용한다. 새로 등록하는 프로젝트는 로컬 폴더와 Git 저장소 모두 기본 켬이다. 선택을 기록하지 않은 Git 프로젝트는 끔으로 읽는다. 관리자가 시작한 실행에는 다른 사용자용 서비스 스위치를 적용하지 않는다.
- `codeye up`이 띄운 노드는 `--project-analysis-policy`로 로컬·Git 모두에서 프로젝트 설정을 적용한다. 운영자가 직접 시작한 기본 노드는 `--repo-code-source-root`를 지정한 로컬 루트에서만 허용한다. 저장소 설정과 PR 내용은 이 범위를 높일 수 없다. 허가가 없으면 `unsupported`(`repository_code_not_allowed`), 서비스가 실행자에게만 제공하지 않은 경우 `repository_code_not_offered`, 포크에서 온 PR head이면 `repository_code_from_fork`다([A157](decisions/analyzers.md#분석기)). [분석기 허가 집행](ANALYZERS.md#저장소-코드-실행-허가)
- 검사기·플러그인·설치 스크립트·빌드·기존 테스트를 개별적으로 승인하는 상세 권한 정책은 설계 계약이다.
- 선택 Container·VM 실행기는 설계 계약(미구현)이다. 같은 실행 계약에 이미지 digest·mount·network·user·runtime 필드를 더한다. 모든 실행을 Container로 옮겨야만 쓸 수 있게 만들지 않는다. 컨테이너에서도 원본 쓰기 mount·운영 secret·무제한 자원을 기본 허용하지 않는다. 컨테이너 엔진이 있다고 네트워크 격리와 자원 제한이 적용된다고 보지 않고 실제 능력을 보고한다.

## 기존 테스트 실행

기존 테스트는 역할별 분석의 빌드·기본 검사에서 실행하고 결과를 검사 담당에게 보낸다. 이전 절차에서는 테스트 단계가 이 일을 맡는다. 워커는 [저장소 코드 실행 허가](#신뢰와-실행-권한)를 적용하고, 고정된 스냅샷에서 찾은 테스트를 attempt 작업 사본에서 실행한다. 실행마다 새 home·temp를 사용한다. 선택 범위에 실행할 테스트 진입점이 없으면 `test.unavailable`에 `test_entries_unavailable`을 기록한다.

| 대상 | 실행 범위와 명령 |
|---|---|
| Go | 범위에 `_test.go`가 있는 모듈에 `go test -json -vet=off -count=1`과 모듈·패키지 패턴을 넘긴다. `go mod edit -json`으로 사본 밖 모듈 경로를 먼저 확인한다. `go vet`은 별도 정적 분석 작업이다. 운영자는 `-run`의 Go 정규식으로 하위 테스트를 고르고 `-race`를 켤 수 있다. |
| JS/TS | `package.json`에 선언된 `test:unit` 또는 `test`, `test:module` 또는 `test:integration`, `test:e2e` 또는 `e2e`를 `npm run`으로 실행한다. 동일한 명령을 한 번만 실행하며 전용 스크립트를 호출하는 묶음 `test`도 제외한다. Jest·Vitest·Playwright를 직접 실행하는 스크립트에 JSON reporter를 지정하고, `node --test`에서는 TAP을 읽는다. Node 24는 파이프로 출력할 때도 기본 reporter가 TAP이 아니어서, reporter를 정하지 않은 `node --test` 스크립트에는 `NODE_OPTIONS=--test-reporter=tap`을 준다. 스크립트가 `--test-reporter`를 직접 정하면 그대로 둔다. 다른 스크립트의 실행과 종료 코드는 기록되며 개별 테스트 근거가 없으면 `test_results_unavailable`로 끝난다. 스크립트가 부르는 `jest`·`vitest` 같은 명령은 이번 attempt의 의존성 설치가 만든 `node_modules/.bin`에서 찾는다([JS/TS 받기](analyzers/dependencies.md#jsts-의존성-받기)). |
| Python | `test*.py`·`*_test.py`가 있는 모듈에서 pytest 설정·`conftest.py`·pytest 테스트 선언이 보이면 pytest와 JUnit XML을 사용한다. 다른 모듈은 `python -B -m unittest discover --verbose`로 찾는다. `tests/`가 시작점이면서 모듈 최상위에도 가져올 수 있는 `test*.py`가 있으면 그 파일만 `python -B -m unittest --verbose`의 인자로 주어 별도로 실행한다. [최상위 인자 한도와 중복 방지](decisions/execution.md#소스와-실행)는 A282에 따른다. unittest가 테스트를 하나도 찾지 못해 `Ran 0 tests`·`NO TESTS RAN`과 종료 코드 5로 끝나면(Python 3.12 이상) pytest의 종료 코드 5와 같이 `no_tests_executed`다. pytest는 다른 Python 모듈의 하위 디렉터리를 제외하고 프로젝트의 수집 설정을 따른다. 두 방식 모두 준비된 해당 모듈의 site-packages를 읽을 수 있다. |
| C/C++ | `enable_testing()` 또는 `include(CTest)`와 정적으로 확인할 수 있는 테스트 등록이 있는 CMake 프로젝트를 configure·build한 뒤 CTest를 실행한다. `add_subdirectory`로 포함된 하위 디렉터리는 상위 빌드와 함께 실행한다. 구성·빌드가 실패하면 `test_preparation_failed`이고 종료까지 도달한 CTest의 JUnit XML로 건수를 센다. |
| Java | `src/test`·`src/integrationTest`의 Java 테스트를 포함하는 Maven reactor 또는 Gradle 빌드 루트를 한 번 실행한다. Maven은 오프라인 `verify`로 Surefire 테스트와 POM에 연결된 Failsafe 테스트를 실행한다. Gradle은 오프라인 `test`를 실행한다. 빌드 설정의 provider가 JUnit 4·5 또는 TestNG를 실행해 표준 XML을 써야 테스트를 확인할 수 있다. |
| Rust | [Cargo 모듈](analyzers/rust.md#rust-계획)마다 `cargo test --workspace --offline`을 실행한다. 스냅샷이나 [같은 시도의 준비 작업](analyzers/dependencies.md#rust-의존성-받기)에 `Cargo.lock`이 있으면 `--locked`를 추가한다. 모듈에 `.config/nextest.toml`이 있으면 nextest가 일반 테스트를 한 번 실행하고, 라이브러리 소스가 있으면 `cargo test --doc`이 문서 예제를 별도로 실행한다. 운영자가 설치한 `cargo-nextest`가 필요하며 nextest 재시도는 끈다. |

- Go 선택과 race를 설치에서 지정하는 필드는 `agent.tests.go_run`과 `agent.tests.go_race`다.
- 예를 들어 `go_run: "^TestConfig$/^missing$"`은 선택한 패키지에서 `TestConfig/missing`을 요청한다.
- 같은 기능을 별도 노드에서는 `--test-go-run REGEXP`와 `--test-go-race`로 지정한다.
- race는 이를 지원하는 Go toolchain과 노드의 C 컴파일러가 필요하다.
- Java는 JDK와 `mvn` 또는 `gradle`이 필요하다.
- CMake·CTest, Maven·Gradle, nextest는 노드의 `agent.toolchain_path`에서 찾는다.
- 오프라인 Java 의존성과 플러그인이 필요하면 준비한 캐시 디렉터리를 `agent.tests.maven_repository` 또는 `agent.tests.gradle_home`으로 지정한다.
- 별도 노드의 플래그는 `--test-maven-repository DIR`와 `--test-gradle-home DIR`다.
- Maven·Gradle wrapper가 빌드 도구를 내려받는 경로는 사용하지 않는다.
- SpotBugs의 정적 컴파일에 쓸 JAR의 출처와 해시는 별도의 [Java 로컬 클래스패스](analyzers/java.md#java-로컬-클래스패스)에서 설정한다.

**긴 Go 테스트**([A275](decisions/execution.md#소스와-실행)). 한 모듈의 재귀 패턴 하나에 테스트 패키지가 4개 이상 있으면 경로순으로 나눠 실행한다. 모듈마다 최대 8묶음, 시도마다 추가 작업은 최대 32개다. 테스트가 없는 Go 패키지도 원래처럼 빌드한다. 하위 모듈과 원래 범위 밖 파일은 넣지 않는다. `-run` 선택, 겹칠 수 있는 패턴, 빌드 조건 때문에 묶음의 테스트 파일이나 직접 지목한 디렉터리가 모두 제외될 수 있는 경우, 해석이 모호한 경로 또는 묶음의 패턴이 32 KiB를 넘는 경우에는 원래 명령을 유지한다.

- 각 묶음은 같은 시도와 모듈에서 준비한 의존성과 컴파일 캐시를 이용한다. `-count=1`로 테스트 자체는 새로 실행한다.
- 한 명령의 10분 제한과 Go 패키지의 9분 제한을 유지한다. 정리가 확인된 시간 초과는 해당 묶음에 기록하고 다른 묶음을 실행할 수 있다. 취소와 정리 미확인은 계속 실행할 근거가 되지 않는다.
- [묶음 결과 예시](../examples/test-results-go.json) · [보고서 집계](REPORT.md#테스트-결과)

의존성을 선언한 JS/TS 스크립트는 그 모듈의 설치된 트리가 있어야 실행한다. 없으면 `test_dependencies_unavailable`이다. 테스트를 실행하는 노드의 의존성 받기는 `tsconfig.json`이 없어도, 설치 루트가 맡는 패키지에 실행할 테스트 스크립트가 있으면 설치한다([A176](decisions/analyzers.md#분석기)). 저장소 코드 실행을 허가하지 않은 분석은 `tsconfig.json`이 있는 모듈만 받는다.

JS/TS·Python·Rust·Java·CMake에서 모듈이나 빌드 루트 전체가 필요한 작업은 파일 선택만으로 실행 범위를 넓히지 않는다. Playwright의 브라우저가 필요한 테스트는 노드에 브라우저와 실행에 필요한 라이브러리가 준비되어 있어야 한다.

- 모든 테스트 명령은 Linux의 사용자·네트워크·PID namespace 안에서 실행한다.
- 노드에 `unshare`, `ip`, `sh`가 필요하며 해당 계정으로 namespace와 그 `/proc`을 만들 수 있어야 한다.
- `test.isolation` 확인 뒤 테스트 명령의 namespace에서 loopback 인터페이스만 올린다.
- 호스트의 IP 루프백 서비스와 외부 IP 라우트는 이 네트워크에 없다.
- 테스트 프로세스가 끝나면 PID namespace에 남은 프로세스도 종료한다.
- 전제 조건을 충족하지 못한 노드에서는 `test_isolation_unavailable`로 남긴다.
- loopback을 올린 뒤 안쪽 user namespace를 하나 더 만들어 테스트를 플랫폼 계정의 uid·gid로 실행한다([A178](decisions/execution.md#소스와-실행)). 테스트가 보는 파일 권한과 프로세스 소유자는 그 계정의 것이다. 테스트는 네트워크·마운트·PID namespace를 바꿀 권한이 없다.
- 계정 대응에는 두 가지가 필요하다.
  - util-linux 2.36 이상의 `unshare --map-user`·`--map-group`. util-linux 2.36 미만(예: RHEL 8의 2.32)에는 이 옵션이 없다.
  - 중첩 user namespace를 허용하는 커널. gid 대응에 setgroups 거부가 필요하므로 Linux 3.19 이상이다.
- `test.isolation-account`가 실패하는 노드는 namespace의 root(uid 0)로 실행하고 작업에 `test_ran_as_namespace_root` 한계를 남긴다.
- launcher(`sh`)가 PID namespace의 1번 프로세스로 남고 테스트는 그 자식으로 실행한다. bash·zsh는 `-c`의 마지막 명령을 셸 대신 exec하므로 launcher는 테스트 뒤에 `exit $?`를 둔다. 신호로 끝난 테스트는 종료 코드 128+신호 번호로 남는다. 테스트가 PID 1이면 프로세스 신원을 다루는 테스트가 자기를 init으로 여겨 실패하므로 테스트를 자식으로 둔다.
- 테스트 명령의 환경에 `USER`·`LOGNAME`으로 플랫폼 계정 이름을 준다. 명령이 직접 정한 값은 그대로 둔다.
- 테스트 명령의 home·temp는 워커마다 만드는 짧은 디렉터리 `<에이전트 상태 디렉터리>/t/<영숫자 4자>` 아래 `r<숫자>/home|tmp`에 둔다. UNIX 소켓 경로는 107바이트까지라서, 깊은 attempt scratch 아래에서는 소켓 테스트가 `AF_UNIX path too long`으로 실패하기 때문이다.
- 워커는 hello의 `test_temp_root`와 같은 temp 상위 디렉터리만 그대로 두고, 다른 명령은 attempt scratch의 temp를 쓴다. 실행기는 명령마다 자기 디렉터리를 지운다. 정리가 확인된 attempt가 끝나면 워커가 남은 것을 비우고, 워커가 끝나면 워커 디렉터리와 같은 조건으로 디렉터리를 지운다. 정리가 불확실하면 scratch처럼 남겨 둔다.
- 에이전트가 죽으면 그 워커의 디렉터리가 남는다. 이름으로는 어느 워커의 것인지 알 수 없다.
  - 재시작 복구가 이전 워커의 프로세스가 하나도 남지 않았음을 확인한 때에만 새 워커를 띄우기 전에 `t/` 아래를 모두 지운다.
  - 확인한 때란 journal이 온전하고, 실행 중으로 남은 워커를 끝냈음을 확인했고, 끝나지 않은 attempt와 끝난 attempt의 정리가 모두 확인되었거나 운영자가 확인한 때다.
  - 하나라도 불확실하면 남기고 로그에 `recovery_test_temp_kept`를 쓴다. 그 뒤의 재시작 복구가 다시 확인해 지운다.
- 테스트가 받는 `TMPDIR`은 에이전트 상태 디렉터리(설치에서는 `<state_dir>/agent`, 심볼릭 링크를 푼 경로)보다 최대 23바이트 길다. 107바이트에서 그 길이를 뺀 만큼이 테스트가 temp 아래에 만드는 소켓 경로의 몫이다. 상태 디렉터리가 깊어 몫이 모자라면 그 테스트는 프로젝트의 실패처럼 `test_command_failed`로 남고 출력에 `AF_UNIX path too long`이 보인다. Chromium이 `SingletonSocket`을 만들 때는 `Socket path too long`으로 나타날 수 있다. 이 경우 심볼릭 링크를 푼 에이전트 상태 디렉터리의 길이와 소켓 이름에 필요한 길이를 바이트 단위로 확인한다. 노드를 새로 구성할 때는 상태 디렉터리를 짧은 경로에 둔다.
- 실패한 테스트 명령의 출력이 노드에 없는 것을 도구 자신의 문구로 말하면 사유를 바꾼다. 상태는 `failed` 그대로다. 결과가 없는 `go test`의 `go: … requires go >= X (running go Y; GOTOOLCHAIN=local)`는 `toolchain_unavailable`, 통과한 테스트가 없는 Playwright의 `browserType.launch: Executable doesn't exist at …/ms-playwright/…`는 `test_tool_unavailable`이다.
- 파일과 파일 경로의 UNIX 소켓은 여전히 실행 계정 권한 범위에서 접근 가능하므로 신뢰한 소스에만 실행을 허용한다.
- 실행 환경에 브라우저·데이터베이스·외부 서비스 등 별도 테스트 구성요소를 설치하거나 시작하는 기능은 제공 범위 밖이다.

각 테스트 명령은 최대 10분이며 stdout 8 MiB와 stderr 2 MiB를 기록한다. 완료한 테스트 중 통과한 항목이 하나 이상 있고, 실패가 없으며, 프로세스가 정상 종료한 경우에 작업을 성공으로 기록한다. 실행 결과가 비어 있거나 전부 건너뛴 경우는 `no_tests_executed`다. 확인할 수 있는 reporter 산출물이 없으면 `test_results_unavailable`다. 취소·제한시간·정리 불확실 상태는 기존 실행기 규칙을 적용한다. Java XML은 실행 전에 있었던 표준 보고서의 해시와 대조해 새로 작성되거나 내용이 바뀐 파일만 읽는다.

[테스트 결과 산출물](../schemas/test-results.schema.json)은 실행·시도·스냅샷·작업 키·`test.run`의 stdout·stderr SHA-256에 묶인다. [합성 예시](../examples/test-results.json)

- reporter를 읽어 확인한 통과·실패·건너뜀 건수와 최대 128개의 예를 남기며 실패 예를 우선한다.
- 코드 위치가 있는 경우 스냅샷과 작업 사본의 SHA-256을 대조한다.
- Go의 하위 테스트는 같은 상태의 상위 테스트와 중복 집계하지 않는다. 유일한 리터럴 `t.Run` 위치를 확인한 경우만 그 줄을 연결한다.
- Java는 고유한 선언을 찾을 수 있는 경우 위치를 연결한다.
- 다른 이름·위치가 오거나 파일이 바뀐 경우에도 확인한 건수와 작업 상태는 남긴다.

Go 작업이 0이 아닌 종료 코드로 끝나고 정리와 출력이 확인되면 `test.run`의 기존 `go test -json` stdout에서 최상위 테스트의 시작·실패 이벤트와 그 패키지의 실패를 함께 확인한다. 모듈 경로는 앞서 실행한 `go mod edit -json`에서 가져온다. 실행 패턴에 포함된 패키지 안에서 이름이 유일한 `func Test…(*testing.T)`를 찾아 고정 스냅샷의 파일 해시와 작업 사본을 대조한다. 같은 이름의 대체 구현이 있거나 선언이 빌드 조건에 따라 달라지는 파일에만 있으면 위치는 기록하지 않는다. 선언 위치는 테스트 함수의 실제 파일 줄이다.

- 상세 근거는 [Go 테스트 실패 산출물](../schemas/go-test-failures.schema.json)에 최대 64건을 기록한다.
- 보고서 빌더는 같은 `test.run` stdout의 SHA-256과 실패 이벤트의 바이트 범위를 다시 대조한다.
- 산출물에는 stderr, `Output` 메시지, 하위 테스트 이름이 들어가지 않는다.
- 다른 패키지가 오프라인 의존성으로 실패해도, 실행한 패키지에서 확인한 테스트 실패를 함께 기록하고 작업 사유는 유지한다.
- 이름을 확인할 수 없는 컴파일 실패, 취소·시간 초과·출력 잘림과 읽기 한도 초과는 작업 결과를 그대로 유지한다.
- 선언 선별에는 패키지의 테스트 파일을 최대 512개·32 MiB까지 사용하며 파일당 1 MiB를 읽는다.
- 이 근거는 기존 실행에서 추출한다.
- [합성 예시](../examples/go-test-failures.json) · [보고서의 테스트 결과](REPORT.md#테스트-결과)

## 분석 단계 실행

코드: [`internal/worker/stages`](../internal/worker/stages), [`internal/guide`](../internal/guide), [`cmd/codeye/stage_worker.go`](../cmd/codeye/stage_worker.go). 분석 지침의 [여섯 단계](REQUIREMENTS.md#분석-단계)를 열세 가지 세부 기록에 연결한다. 요청의 `profile`은 `stages`이고 노드의 능력은 `analysis:stages`다. pull request도 같은 열세 단계를 거치되 [바뀐 것과 관련된 것](#pull-request의-범위)만 본다.

지침의 글은 [`prompts/guide/`](../prompts/guide)에, 단계의 순서와 받는 것, 남기는 목록은 `stages.json`에, 기록의 양식은 [`analysis-result.schema.json`](../schemas/analysis-result.schema.json)에 있다. 실행 코드는 이 파일들을 읽어 움직인다. 단계의 글이나 양식을 고쳐도 코드는 그대로다. 지침이 이 코드가 따를 수 없는 모양이면 워커가 시작할 때 거절한다.

### 프로젝트 이해와 빌드·기본 검사

[에이전트 작업 배정](#에이전트-작업-배정)을 켠 실행은 [역할별 지침](../prompts/guide/roles)을 포함한 지침 해시와 결과 양식을 고정한다. 적용 시점은 새 실행의 접수다. 기존 실행에는 처음 고른 지침을 사용한다.

- 환경 조사는 실행 단위와 진입점, 선언 버전, 설치 확인 여부를 구분한다. 환경에 점수를 매기지 않는다.
- 조항 담당과 사용자 시나리오 담당은 같은 문서를 독립된 세션에서 읽는다. 기록장과 저장 위치를 분리하고, 앞서 완료한 단계의 입력만 공유한다. 각자 직접 읽은 줄과 일치하는 인용만 받는다. `requirement_sources`에 약속 ID, 역할, 줄 위치, 인용 해시를 연결한다. 인용은 마크다운 강조와 따옴표 표기 차이를 정규화한다. 출처 확인은 문서 내용이 구현됐다는 판정과 구분한다.
- 두 역할이 끝나면 제출 순서와 관계없이 두 목록을 번갈아 읽는다. 표현이 같은 약속은 출처를 모은다. 같은 줄의 같은 인용인 경우에만 한국어 문장 끝의 높임 표현 차이를 무시한다. 조건이나 수치가 다르면 ID가 겹쳐도 분리한다. 한쪽에서만 확인한 내용도 남기며 장부 한도나 확인 실패로 빠진 범위를 기록한다. `analysis-result.schema.json`의 `schema_version` 1은 기존 결과, 2는 두 담당자의 기록을 합친 결과다. [원문과 시나리오를 합친 예시](../examples/analysis-requirements.json)는 두 역할의 기여와 결과 중 문서 부분만 보여 준다. 저장된 문서와 변경이 없는 재분석의 이월 규칙을 지킨다.
- 빌드의 `preparation`에는 작업 사본 식별값과 실행 단위별 위치, 의존성 파일 해시, 실제 실행한 명령 번호를 담는다. `started`는 준비 응답, `executed`는 참조한 명령의 정상 종료, `failed`는 실패, `unverified`는 실행 근거 부족을 의미한다. 이후 같은 사본을 쓰는 역할에 `preparation_id`를 전달한다. 원본 파일은 매 대화 뒤 복구하고 설치·빌드한 환경은 다음 대화에 남긴다.
- 자동 검사는 도구 전용 사본에 준비한 환경을 사용한다. `test.*`는 기존 시험이며 빌드 뒤 기본 검사에 속한다. 같은 실행 단위의 수집·실행 결과를 전달하며 자동 사본에서 실행하지 못한 기존 시험을 준비된 작업 사본에서 다시 확인할 수 있다. 실행 QA의 추가 시험과 구분한다.

### 구조 분석과 독립 검토

역할별 분석은 독립 실행 단위, 진입점, 구조에서 확인한 흐름과 상태 변경을 기준으로 검토 범위를 나눈다. 파일 크기만으로 인원을 늘리지 않는다. 역할 수는 동시 실행 수와 다르다. 모델 연결과 노드의 배정 한도를 지킨다.

- 구조 담당 1~3명이 전체 구성, 모듈 경계와 데이터 흐름, 변경과 복구를 추적한다. 발굴 담당 2~4명은 문서, 동작, 상태, 경계에서 점검 대상을 독립적으로 찾는다. 같은 작업을 맡은 다른 담당자의 제출은 보이지 않는다.
- 저장한 점검 항목과 사용자 편집을 먼저 반영한다. 사용자가 지운 항목을 새 식별자로 되살리지 않는다. 이월한 항목이 사라졌다는 의견이 엇갈리면 보존한다. 한도 안에서 각 담당자의 새 항목을 번갈아 받는다.
- 상세 검토는 2~5쌍에 나눈다. 대상이 적으면 실제로 맡길 수 있는 쌍만 쓴다. 각 쌍은 같은 대상과 원본을 받고 정상 경로와 반례를 따로 확인한다. 코드 검토와 요구사항 대조는 각각 점검 항목·약속을 기준으로 삼는다. 기능 검토 밖에 있는 항목은 검사 완료로 세지 않는다.
- 판정 담당 1~3명은 확인한 위치와 영향, 반대 근거를 대조한다. 한쪽만 지적한 문제도 판정에 넣는다. 제외 의견은 독립 세션에서 다시 확인한다. 이견이 있거나 영향이 큰 미확인 문제도 별도로 검토하고 근거가 부족하면 확인하지 못한 상태로 남긴다.
- 직접 확인한 위치와 동작, 발생 조건, 영향이 일치하는 문제만 하나로 묶는다. 개별 근거와 상반된 의견을 보존한다. 점검·판정 기록이 한도를 넘거나 담당자가 제출하지 못한 범위는 완료로 계산하지 않는다.

### 단계 하나의 순서

1. 그 단계에 속한 플랫폼 도구가 먼저 돈다. 의존성 받기는 빌드·실행 준비, 크기와 중복을 재는 분석기는 구조 분석, 기존 테스트는 역할별 분석에서 빌드·기본 검사, 기존 분석에서 테스트 단계에 속한다. 비밀정보 검사는 모든 단계보다 먼저 돈다. 소스가 모델에 가기 전에 가릴 값을 알아야 하기 때문이다.
2. 플랫폼이 대화를 연다. 첫 메시지에는 공통 지침, 단계의 글, 남길 목록의 양식, 쓸 수 있는 도구, 플랫폼 도구의 결과, 앞 단계가 남긴 상태와 기록이 든다. 길면 도구 결과와 앞 기록을 뒤에서부터 줄이고 얼마나 줄였는지 적는다.
3. 모델은 [명령 도구](#명령-도구)로 읽고 실행하며, `record`로 기록을 하나씩 남기고 `finish`로 끝낸다.
4. 플랫폼이 남은 명령을 끝내고, 바뀐 원래 파일을 되돌리고, 상태를 정해 [단계 기록](#단계-기록)을 저장한다.

대화의 수는 `stages.json`의 `per`가 정한다. 대부분 하나다. 테스트와 코드 검토는 점검 목록을, 구현 확인은 약속 목록을 6개씩, 앱 실행·QA는 점검 목록을 10개씩 나눠 열고, 문제 재확인은 문제마다 하나씩 연다. 묶음의 크기는 `batch`로 정하고, 없으면 6이다. 앱 실행·QA는 위험한 코드(`risky_code`) 항목을 세지 않고 옆 항목의 묶음에 함께 넣는다. 나눌 목록이 비어 있으면 대화를 열지 않는다([A242](decisions/stages.md#분석-단계)). 나눈 대화는 차례로 돌고, 뒤 대화는 같은 단계의 앞 대화가 남긴 기록을 받는다. 문제 재확인은 다른 문제의 판정을 받지 않는다.

문제 재확인은 앞 단계가 적은 문제를 모두 받는다. 전체 소스의 분석은 [지난 분석에서 남은 문제](#문제)도 함께 다시 따진다.

- 순서: 심각한 문제부터 한다. 보강할 부분(`improvement`)은 그 뒤에 심각한 것부터 한다([A265](decisions/stages.md#분석-단계)).
- 제외 전 대조는 `wrong`, `fixed`로 적힌 문제만 받는다. 첫 판정을 모두 마치고 문제마다 별도 대화를 연다. 자기 문제와 잠정 판정을 받아 같은 입력에서 어떤 경로를 거쳐 무엇이 일어나는지 확인한다. 코드로 반박할 때는 대조하는 대화가 원래 위치 중 한 곳(있을 때)과 인용한 줄을 실제로 읽었는지 확인한다. 명령으로 반박할 때는 인용한 번호마다 그 대화에서 결과를 받았는지 확인한다. 코드와 명령을 함께 인용하면 둘 다 확인한다. 두 판정이 일치하고 양쪽이 끝까지 확인한 경우만 제외한다. 대조를 못 하면 `unconfirmed`로 둔다. 두 대화가 끝났지만 결론이 서로 다르면 첫 검토와 재검토의 이유를 각각 200자까지 구분해 남긴다. 어느 한쪽이 제시한 위치나 명령을 확정 근거로 채택하지 않는다. 첫 판정과 대조를 합해 한 문제의 시간 안에 마치며 진행 번호와 상한은 문제 수로 센다([A272](decisions/stages.md#분석-단계)).
- 끝: 100개를 다루었거나 종합할 시간 15분만 남으면 멈춘다([A257](decisions/stages.md#분석-단계)).
- 다루지 못한 문제: 새 문제는 이유와 함께 `unconfirmed`이고, `occurs`(얼마나 자주 생기는지)는 문제를 적은 단계의 값이다. 지난 분석에서 남은 문제는 지난 판정을 둔다.

정적 분석 단계는 도구 결과를 `F1` 같은 번호로 받아 `fix`나 `skip`으로 판단한다. 보고서가 먼저 보이는 결과 300건, 패턴 검사(Opengrep) 결과 40건, 비밀정보 결과 100건까지 번호를 붙인다. 나머지는 규칙별 수와 예로 알린다.

종합 단계는 먼저 볼 문제의 후보를 볼 순서대로 받고 그 안에서 고른다. 후보는 확인된 문제 가운데 보고서가 [접지 않는 것](REPORT.md#folded-problems)이다. 그런 문제가 없으면 확인하지 못한 문제 가운데 접지 않는 것이, 그것도 없으면 접는 문제가 후보다. 보고서와 같은 코드([`standing.go`](../internal/guide/standing.go))가 정한다([A265](decisions/stages.md#분석-단계)).

### 기록 도구

| 도구 | 하는 일 |
|---|---|
| `record(list, entry, comparison?)` | 기록 하나를 넣는다. 제외 전 대조에서만 `wrong`과 `fixed`에 원래의 `condition`과 `impact`, 호출 경로 `path`와 실제 결과 `observed`를 함께 적는다. 경로와 결과는 판정의 이유에 남는다. 같은 이름이면 바꾼다. 틀리면 넣지 않고 틀린 필드와 고칠 것을 답한다 |
| `records(list)` | 지금까지 남긴 기록을 보여 준다 |
| `finish(status, reason, unblock)` | 단계를 끝낸다. 남은 일이 있으면 [돌려보낸다](#끝내기를-돌려보내는-때). 그 뒤에는 받아서 플랫폼이 상태를 낮춘다 |

기록 하나는 다음을 모두 지켜야 들어간다.

- 양식에 맞다. 양식이 정한 수보다 많이 적지 않는다(문서 담당 한 명 60개, 두 담당자의 통합 기록 120개). 가리키는 id가 앞 기록이나 이 단계의 기록에 있다. 묶음을 맡은 대화는 자기 몫만 적는다.
- 위치는 스냅샷에 있는 파일과 줄이다. 고친 사본의 줄은 받지 않는다.
- 명령 번호와 화면 이름은 이 분석이 실제로 남긴 것이다. 화면 이름은 저장한 파일의 이름으로 바꿔 넣는다. 두 대화가 같은 이름을 써도 기록은 자기 화면을 가리킨다. 실패한 명령을 근거로 통과를 적을 수 없다. 테스트 전체를 돌린 번호만으로 점검 항목 하나의 결과를 적을 수 없다.
- 테스트와 부하의 수는 그 명령의 출력에 있는 수다.
- 먼저 볼 문제(`priorities`)는 후보 가운데 하나다. 아니면 후보의 이름을 답한다.
- 비밀 값과 인증값 모양은 가려서 넣는다. 글이 아닌 필드에 들어 있으면 거절한다.

#### 끝내기를 돌려보내는 때

남은 일은 맡은 것 가운데 결과가 없는 것과 `not_tried`로 적은 것이다. 돌려보내는 답은 남은 것의 이름을 모두 적고, `not_tried`는 모델이 적은 이유를 함께 보인다. 한 가지에 40개까지다. 같은 `id`로 다시 기록하면 바뀐다([A243](decisions/stages.md#분석-단계)).

| 끝내는 말 | 돌려보내는 수(대화마다) |
|---|---|
| `done` | 두 번 |
| `partial` | 한 번. 결과를 `not_tried`로 적을 수 있는 단계(코드 검토, 구현 확인, 앱 실행·QA, 부하 테스트)에서만 |
| `not_done`, `not_applicable` | 돌려보내지 않는다 |

- `not_tried`를 적을 수 있는 단계는 대화에 남은 시간이 5분 아래면 돌려보내지 않는다.
- 다음은 표의 수와 따로 한 번씩 알린다. `done`이든 `partial`이든 같고, 대화에 남은 시간이 5분 아래면 알리지 않는다.
  - 테스트에서 `could_not_run`으로 남은 테스트. 그것을 적은 대화에만 알리고, 답에는 테스트의 이름, 명령 번호, 모델이 적은 이유가 있다([A256](decisions/stages.md#분석-단계)).
  - [지난 분석에서 이어받은 것](#지난-분석에서-이어받는-것) 가운데 답하지 않은 것. 빌드·실행 준비에서는 지난 막힌 곳과 그 이유, 문서 읽기에서는 바뀐 문서에 있던 약속이다.
- 앱 실행·QA에서 브라우저를 쓸 수 있는데 써 본 화면 항목에 저장한 화면이 하나도 없으면, 그 항목의 이름을 대화마다 한 번 알린다. 단계의 상태에는 영향이 없다. 데스크톱 앱만 있는 프로젝트에는 묻지 않는다.

#### 사용자가 읽는 글의 낱말

종합의 글(`texts`, `priorities`의 `reason`)과 `finish`의 `reason`, `unblock`은 보고서에 그대로 나온다. 여기에 `partial`이나 `severity` 같은 기록 양식의 낱말, `C12` 같은 명령 번호가 있으면 플랫폼이 우리말로 다시 적으라고 돌려보낸다. 답에는 "일부만 함", "심각도"처럼 낱말마다 대신 쓸 말이 있다([A259](decisions/stages.md#분석-단계)).

- 돌려보내는 것은 글마다 한 번이다. `finish`는 대화마다 한 번이고, 남은 일을 다 돌려보낸 뒤에 본다. 대화에 남은 시간이 5분 아래면 돌려보내지 않는다.
- 모델이 고치지 않으면 처음 글을 그대로 쓴다. 단계의 상태는 달라지지 않는다.
- 우리말로 쓴 글에서 양식의 값, 필드, 목록, 단계의 이름을 찾는다. `test`나 `error`처럼 개발자가 우리말에 섞어 쓰는 낱말은 찾지 않는다.
- 백틱으로 감싼 것, `state_dir`나 경로처럼 더 긴 이름의 일부인 것은 프로젝트의 이름으로 보고 찾지 않는다.

플랫폼이 이유를 적을 때도 목록, 단계, 결과 항목을 보고서에 보이는 이름으로 부른다. 판단하지 않은 도구 결과는 번호 대신 수를 적는다.

### 단계의 상태

모델이 말한 상태는 제안이다. 플랫폼은 기록을 보고 그대로 두거나 낮춘다.

- **맡은 것마다 결과를 적는 단계.** 테스트, 코드 검토, 구현 확인, 앱 실행·QA는 기록만으로 정한다. 맡은 것에 모두 결과가 있고 `not_tried`가 없으면 대화가 `partial`로 끝내도 그 몫은 끝난 것이다. 실패한 항목, 찾은 문제, 저장하지 않은 화면은 남은 것이 아니다. 대화가 적은 이유는 단계 기록에 남는다([A240](decisions/stages.md#분석-단계), [A256](decisions/stages.md#분석-단계)).
- **돌리지 못한 테스트.** 테스트의 `suites`에 `could_not_run`이 남으면 대화가 `done`이라 해도 `partial`이다. 이름이 같은 기록 가운데 명령 번호가 가장 큰 것만 본다. 나중에 돌려 `pass`나 `fail`로 적었으면 남은 것이 아니다. 보고서의 [못 한 것](REPORT.md#분석-결과)도 같은 규칙으로 센다.

| 기록 | 상태 | 규칙(`decided_by`) |
|---|---|---|
| 모델이 말한 상태를 낮출 까닭이 없다. 맡은 것마다 결과를 적는 단계에서 남은 것이 있고 대화도 `partial`이라 했을 때도 이 규칙이다 | 모델이 말한 상태 | `stage_reported` |
| 남긴 기록이 없다 | `not_done` | `stage_without_records` |
| 명령이 꼭 필요한 단계(빌드·실행 준비, 테스트, 앱 실행·QA, 부하 테스트)에 끝까지 돌아간 명령이 없다 | `not_done` | `stage_without_command` |
| 끝맺지 못한 대화가 있다 | 기록이 있으면 `partial`, 없으면 `not_done` | `stage_cut_short` |
| 맡은 것 가운데 결과가 없는 것이 있다. 문제 재확인에서 다시 따지지 못한 문제, 빌드·실행 준비에서 답하지 않은 지난 막힌 곳, 문서 읽기에서 다시 읽지 않은 바뀐 문서도 여기에 든다 | `partial` | `stage_incomplete` |
| 돌리지 못한 테스트만 남았고, 대화는 모두 `done`이라 했다 | `partial` | `stage_tests_not_run` |
| 문제 재확인에서 한 분석에 다시 따지는 수(100개)를 넘은 문제만 남았다. 판정을 남기지 못했거나 `partial`, `not_done`으로 끝낸 대화가 없다 | `partial` | `stage_over_limit` |
| 해당한다고 정해진 단계를 `not_applicable`로 끝냈다 | 기록이 있으면 `partial`, 없으면 `not_done` | `stage_applies` |

대화를 열지 못한 단계는 [하지 못하는 조건](#하지-못하는-조건)의 코드가 규칙이다. 예약 실행은 이 값으로 [다시 분석할지](#입력이-같은-예약-실행의-생략)를 정한다.

환경 파악이 해당 없음으로 적은 단계는 대화 없이 `not_applicable`이다. 웹 앱, API 서버, CLI, 라이브러리의 빌드·테스트·앱 실행처럼 종류로 정해지는 단계는 해당 없음으로 적을 수 없다.

### 하지 못하는 조건

조건이 없으면 그 단계만 `not_done`으로 남고 이유와 사용자가 할 일을 적는다. 다음 단계는 계속한다. 도구로 되는 일은 모델이 없어도 모두 한다.

| 조건 | 없을 때 | 이유 코드 |
|---|---|---|
| 모델과 도구를 쓰는 대화: OpenCode 2.x, 도구 호출을 확인한 모델, 소스를 모델에 보내는 설정 | 모든 단계 | `model_not_configured`, `model_source_not_approved`, `model_tools_not_verified` 등 |
| 저장소 코드 실행 허가 | 명령이 꼭 필요한 네 단계. 나머지는 명령 도구 없이 한다 | `repository_code_not_allowed` 등 |
| [격리 공간](#격리-공간) | 위와 같다 | `space_namespace_denied` 등 |
| 빌드·실행 준비에서 뜬 앱 | 앱 실행·QA, 부하 테스트 | `stage_app_not_started` |
| 분석에 남은 시간 | 남은 단계 | `stage_time_used` |

모델이 답하지 않으면 그 분석에서 모델이 답한 적이 있는지에 따라 기다린다.

- 답한 적이 있으면 대화마다 한 번 10분까지 기다린다. 세 대화가 이어서 실패하면 남은 대화를 열지 않는다.
- 한 번도 없으면 첫 대화만 10분까지 기다린다. 뒤의 대화는 한 번씩만 묻고 기다리지 않는다.
- 인증이 거부되면 바로 남은 대화를 열지 않는다.
- 모델 서버가 요청을 받지 않으면(HTTP 400, 413, 415, 422) 기다리지 않고 바로 한 번 더 묻는다. 또 거절하면 대화를 `model_request_refused`로 끝낸다.

그림을 본 대화가 모델 서버의 오류로 끊기면 남은 일을 그림 없는 새 대화에 한 번 맡긴다([A245](decisions/stages.md#분석-단계)). 요청 하나에 받는 그림의 수는 서버마다 다르고, 넘긴 대화는 다시 답을 받지 못한다.

- 새 대화는 맡은 것 가운데 결과가 없는 것과 `not_tried`로 적은 것만 받고, 앞 대화의 기록을 본다. 시간은 앞 대화가 남긴 만큼이다. 진행 화면의 대화 번호는 그대로다.
- 서버가 요청을 받지 않아(`model_request_refused`) 끊겼고 새 대화가 답을 받으면, 그 분석의 뒤 대화도 그림 없이 한다. 5xx나 침묵으로 끊긴 것은 남은 일만 그림 없이 하고, 다음 대화는 다시 그림을 본다.
- 새 대화도 끊기면 그 이유로 끝난다.
- 그림 없는 대화가 브라우저를 썼으면 단계에 한계 `stage_held_without_pictures:<끊긴 코드>`를 남긴다. 그 화면은 글과 목록만 보고 확인했고, 겹침이나 색처럼 그림에만 보이는 것은 확인하지 못했다는 뜻이다. 끊긴 코드는 `model_request_refused`, `model_unavailable` 등이다.
- 남은 것이나 남은 시간이 없을 때, 사용량 제한(429)으로 끊겼을 때는 새 대화를 열지 않는다.

플랫폼에 없는 도구를 요청한 대화는 그때까지의 기록을 버린다([A197](decisions/models.md#모델-연결과-호출)). 프로그램이 끝났는지 확인하지 못하면 `recovery_required`로 끝내고 뒤 단계를 시작하지 않는다.

분석을 취소하면 끝난 단계의 기록은 남아 보고서로 나온다. 하던 단계의 기록은 남지 않는다.

### 단계의 상한

| 값 | 상한 |
|---|---|
| 대화 하나 | 30분. 한 번에 끝내지 않으면 두 번까지 이어 묻는다 |
| 앱 실행·QA | 써 볼 항목 10개마다 대화 하나. 항목 60개면 여섯이고 3시간까지다 |
| 문제 재확인 | 100개까지. 문제마다 첫 대화와 제외 전 대조를 합해 30분까지다 |
| 분석 전체 | 8시간. 넘으면 남은 단계가 `stage_time_used`다. 문제 재확인은 종합에 쓸 15분을 남기고 끝낸다 |
| 첫 메시지 | 160 KiB |
| 한 대화의 도구가 돌려주는 양 | 20 MiB |
| 한 대화가 보는 그림 | 8개. 이어 물은 메시지까지 합쳐 센다. 넘은 화면은 저장하고 글과 목록만 돌려준다 |
| 저장하는 명령 출력 | 하나에 4 MiB(앞 1 MiB와 뒤), 분석 전체 64 MiB |
| 저장하는 화면 | 하나에 2 MiB, 분석 전체 60개 |

### pull request의 범위

코드: [`internal/worker/stages/change.go`](../internal/worker/stages/change.go), 문구는 [`change_text.go`](../internal/worker/stages/change_text.go). PR 실행에서 단계마다 무엇을 보는지는 플랫폼이 변경에서 계산해 정하고, 모델은 정하지 않는다([A229](decisions/stages.md#분석-단계)).

모든 단계가 바뀐 파일의 목록을 받는다. 파일마다 한 줄이고 지운 파일도 든다. [저장소 설정](#저장소-설정-파일-해석과-적용)이 제외한 파일은 들지 않는다. 이름을 바꿔 제외한 폴더로 옮긴 파일은 옛 이름이 지워진 것으로 든다. 목록에서만 빠지므로, 제외한 파일에서 찾은 비밀값도 바뀐 파일의 결과로 판단을 맡기고 이 PR의 문제로 센다. 바뀐 줄의 범위와 줄이 지워진 자리가 붙는다. 변경은 노드가 merge base와 견줘 계산한 것이다([GitHub 연동](GITHUB.md)). 계산하지 못했으면 GitHub이 알려 준 파일 목록을 쓰고 그 파일 전체를 바뀐 것으로 본다.

| 단계 | PR에서 보는 것 |
|---|---|
| 환경 파악, 빌드·실행 준비 | 프로젝트 전체. 뒤 단계가 쓴다 |
| 문서 읽기 | 약속을 평소처럼 모두 뽑는다 |
| 정적 분석 | 바뀐 파일의 도구 결과에만 `F` 번호를 붙여 판단을 맡긴다. 다른 파일의 결과는 번호 없이 100건까지 알린다 |
| 구조 분석 | 바뀐 파일의 크기와 중복이 앞에 온다. 바뀐 파일이 든 모듈과 그것을 쓰는 모듈 |
| 점검 목록 작성 | 저장된 목록에서 바뀐 파일이 위치인 항목과, 바뀐 파일을 import하는 파일이 위치인 항목만 쓴다. 이때 모델을 부르지 않는다. 그런 항목이 하나도 없으면 모델이 바뀐 것과 관련된 항목을 20개까지 만든다 |
| 테스트, 코드 검토, 앱 실행·QA, 부하 테스트 | 그 점검 항목 |
| 구현 확인 | 바뀐 줄에 적힌 약속, 바뀐 소스 파일이 스스로 적은 약속, 바뀐 파일이나 그 폴더를 가리키는 약속 |
| 문제 재확인, 종합 | 평소와 같다. 종합은 변경 밖의 문제가 무엇인지 함께 받고, 먼저 볼 문제의 후보에는 그 문제가 들지 않는다 |

- import는 파일의 import 줄에서 읽는다(Go, Python, JS/TS, Java, Kotlin, C/C++, Rust). Go는 `gograph`의 패키지 그래프도 쓴다. 같은 Go·Java 패키지의 파일은 서로 쓰는 것으로 본다. import 없이 이름으로만 이어진 코드(설정에 적힌 클래스, 라우팅 문자열)는 찾지 못한다.
- 볼 것이 없는 단계는 대화를 열지 않고 `not_applicable`이다. 이유는 "이 변경과 관련된 점검 항목이 없다"나 "이 변경과 관련된 약속이 없다"이고 `condition`은 `stage_outside_change`다.
- 바뀐 파일에 도구 결과가 하나도 없으면 정적 분석이 판단할 것이 없다. 플랫폼이 돌린 도구가 그 단계의 기록이고, 모델이 따로 남긴 것이 없어도 `done`이다. 돌아간 도구가 없으면 `not_done`이다.
- 저장된 목록에서 고른 점검 목록 단계의 `condition`은 `stage_checklist_from_change`다. PR이 더한 소스 파일을 위치로 둔 항목이 없으면 제약 `checklist_without_added_files`를 남긴다. PR 분석은 목록을 저장하지 않는다.
- 문제는 위치로 나눈다. 위치 하나라도 바뀐 줄에서 10줄 안이거나 바뀐 줄이 든 선언(함수, 클래스) 안이면 이 PR의 문제다. 위치가 모두 그 밖이면 받아서 보고서가 [이 PR의 변경 밖](REPORT.md#pull-request를-단계로-분석한-보고서)으로 나눠 보인다. 위치가 없는 문제(앱을 써서 본 것)는 점검 항목을 변경에서 골랐으므로 이 PR의 문제다.
- 포크에서 온 PR의 코드는 실행하지 않는다([저장소 코드 실행](#신뢰와-실행-권한)). 명령이 꼭 필요한 네 단계는 이유와 할 일을 적고 `not_done`이고, 나머지는 명령 도구 없이 한다.
- 단계의 시간 한도는 전체 분석과 같다. 항목이 줄어든 만큼 대화 수가 준다.

### 단계 기록

단계마다 산출물 하나(`application/vnd.codeye.analysis-stage+json`)를 남긴다. 형식은 [`stagedoc`](../internal/worker/stages/stagedoc)이 정한다. 못 한 단계에도 있다.

| 필드 | 내용 |
|---|---|
| `stage`, `title`, `order`, `guide_sha256` | 단계와 그때의 지침 |
| `project` | 단계들이 받은 이름, 커밋, 볼 범위 |
| `result` | 결과 양식의 그 단계 부분: 상태, 이유, 할 일, 목록들 |
| `why`, `condition`, `changes` | 상태를 정한 규칙, 대화를 열지 못한 조건, 모델의 제안과 달라진 곳 |
| `conversations` | 대화마다 맡은 id, 메시지·호출·기록 수, 도구별 호출과 거절 수, 끝낸 말, 끊긴 이유, 토큰. `usage`의 `input`에는 공급자가 캐시에서 읽거나 캐시에 쓴 입력이 들지 않고, 그 수는 `cache_read`와 `cache_write`다. 0이면 없다 |
| `conversations[].programs` | 열어 본 공간에서 찾은 실행 파일 이름과 찾지 못한 이름. 예를 들어 일부만 검사한 기록은 `{"found":["sh","python3"],"missing":["ffmpeg"]}`다. 측정하지 않은 대화와 예전 기록에는 이 필드가 없다. [격리 공간](#격리-공간) |
| `commands` | 명령마다 번호, 목적, 줄, 상태, 종료 코드, 시각, 저장한 출력과 화면의 SHA-256 |
| `connections` | 패키지 통로로 요청한 주소, 거절한 이유, 주소마다 보낸 양과 받은 양(`sent_bytes`, `received_bytes`) |
| `changed_files` | 단계가 바꿔 되돌린 원래 파일 |
| `findings` | 단계가 받은 `F` 번호마다 분석기 작업과 진단 ID |
| `symbols` | 문제의 위치마다 그 줄을 둘러싼 선언의 이름. 플랫폼이 스냅샷에서 읽으며, 찾지 못한 위치는 없다. 보고서가 [발견의 식별](REPORT.md#발견-식별-fp2)에 쓴다 |
| `saved` | 점검 목록 단계가 받고 시작한 저장된 판의 번호와 항목의 id. 저장된 판이 없으면 필드가 없다 |
| `earlier` | 환경 파악 단계만: 열세 단계가 함께 쓰는 [지난 분석의 기록](#지난-분석에서-이어받는-것). 이어받은 것이 없으면 필드가 없다 |
| `change` | PR 실행만: 단계가 받은 변경의 merge base와 해시, 바뀐 파일과 줄의 수, 계산하지 못한 이유, 이 단계의 문제 위치 가운데 변경에 든 것(`near`), 변경과 관련된 약속(`promises`, 문서 읽기만), 바뀌기 전 파일의 비밀정보 검사 결과 |

출력(`text/plain`)과 화면(`image/png`)은 따로 저장하고, 같은 내용은 한 번만 저장한다. 상한을 넘거나 읽지 못해 저장하지 못한 것은 `not_saved`에 이유를 적는다.

`limitations`는 단계의 결과를 읽을 때 알아야 할 코드다. 명령 없이 한 단계(`stage_held_without_commands`), 화면을 [그림 없이](#하지-못하는-조건) 확인한 단계(`stage_held_without_pictures:<끊긴 코드>`), 비밀값으로 거르지 않은 입력(`model_input_not_secret_screened`), 비밀값이 든 줄을 가리고 보인 단계(`model_input_secret_lines_hidden`), 되돌리지 못한 작업 사본(`workspace_restore_failed`), 시험하지 않은 OpenCode 판(`opencode_version_untested`), 목록에 없는 새 파일(`checklist_without_added_files`)이다. 보고서의 `limitations`가 같은 코드를 한 번씩 싣는다.

### 점검 목록과 실행 방법의 저장

코드: [`internal/checklist`](../internal/checklist)(판의 내용과 합치는 규칙), [`internal/storage/postgres/checklist.go`](../internal/storage/postgres/checklist.go)(저장), [`internal/worker/stages/saved.go`](../internal/worker/stages/saved.go)(단계가 쓰는 법). 점검 목록과 실행 방법은 프로젝트에 저장되어 다음 분석이 이어 쓴다([A221](decisions/stages.md#분석-단계)). 사용자는 [프로젝트의 점검 목록 화면](GUIDE.md#점검-목록)에서 고치고, 화면은 [점검 목록 API](API.md#점검-목록)를 쓴다.

#### 판

저장은 덧붙이기만 한다. 고칠 때마다 새 판이 생기고 가장 새 판을 쓴다. 이전 판은 20개까지 남고, 프로젝트를 지우면 함께 지워진다.

| 내용 | 필드 |
|---|---|
| 점검 항목(200개까지) | id, 종류, 이름, 확인 방법, 위치, 만든 이(`analysis`·`user`), 사람이 고쳤는지, 코드에서 찾지 못한 이유 |
| 뺀 항목(400개까지) | 뺄 때의 항목, 이유, 뺀 이 |
| 실행 방법(구성 요소 50개까지) | 설치·빌드·테스트·시작 명령, 준비 확인, 멈추기, 설정의 이름, 서비스, 만든 이, 앞 분석의 방법에서 바꾼 필드와 실패한 명령 |
| 판 자체 | 번호, 저장한 분석이나 계정, 시각, 이 목록을 마지막으로 훑은 분석과 그때의 스냅샷 |

값은 저장하지 않는다. `settings`에는 이름만 남는다. 분석이 만든 명령이나 글에 비밀 값처럼 보이는 것이 있으면 가려서 저장하고, 사람이 넣으면 이유를 말하고 받지 않는다.

#### 분석이 시작할 때

1. run의 첫 시도를 받을 때 그때의 가장 새 판을 run에 고정한다. 재시도도 같은 판으로 한다.
2. 스냅샷이 정해지면 서버가 그 판, 이 목록을 마지막으로 훑은 분석의 스냅샷에서 달라진 파일, [그 분석이 남긴 것](#지난-분석에서-이어받는-것)을 워커에 준다. 두 스냅샷의 파일 목록과 해시를 견주며 1,000개까지 싣고 나머지는 수로 알린다.
3. 점검 목록 단계는 저장된 항목이 이미 적힌 채 시작한다. 모델은 바뀐 파일을 보고 빠진 기능을 더하고, 사라진 것을 이유와 함께 빼고, 바뀐 위치를 고친다. 위치를 다시 찾아야 하는 항목(파일이 없어졌거나 사람이 위치 없이 더한 것)은 따로 받고, 답하지 않으면 단계가 `partial`이다.
4. 빌드·실행 준비는 지난번에 된 방법을 받아 먼저 해 본다.
5. 달라진 파일이 하나도 없고 지난 목록이 끝까지 만든 것(`done`)이면 점검 목록 단계는 모델을 부르지 않고 저장된 목록을 그대로 쓴다([A222](decisions/stages.md#분석-단계)). 이때 단계 기록의 `condition`은 `stage_checklist_unchanged`다.

볼 범위를 좁힌 실행은 범위 안에 위치가 있는 항목만 받는다.

#### 사람의 뜻

| 사람이 한 일 | 분석이 하는 일 |
|---|---|
| 항목을 더하거나 고쳤다 | 이름, 종류, 확인 방법을 바꾸지 않고 위치만 고친다 |
| 고친 항목이 코드에서 사라졌다 | 지우지 않고 찾지 못한 이유를 붙인다 |
| 항목을 뺐다 | 다시 만들지 않는다. 같은 id를 기록하면 뺀 이유를 말하고 거절한다 |
| 실행 방법을 고쳤다 | 그 명령이 실패했을 때만 바꾸고, 바꾼 이유로 실패한 명령을 남긴다 |

#### 분석이 끝난 뒤

전체 범위 분석의 보고서를 만들 때 점검 목록 단계가 `done`이나 `partial`이면 결과를 가장 새 판 위에 합쳐 새 판을 저장한다. 달라진 것이 없으면 만들지 않는다. 분석이 도는 동안 사람이 고쳤으면 그 고침 위에 합친다. PR 분석과 볼 범위를 좁힌 분석은 저장하지 않는다. 실행 방법은 구성 요소마다 마지막으로 된 것을 남긴다.

### 지난 분석에서 이어받는 것

코드: [`internal/report/earlier.go`](../internal/report/earlier.go)(보고서에서 읽기), [`internal/checklist/earlier.go`](../internal/checklist/earlier.go)(모양과 크기), [`internal/worker/stages/earlier.go`](../internal/worker/stages/earlier.go)(단계가 쓰는 법). 전체 소스를 보는 분석은 지난 분석이 막힌 곳과 해 보지 못한 것을 다시 해 보고, 바뀐 문서만 다시 읽고, 찾은 문제를 이어 간다([A261](decisions/stages.md#분석-단계)).

지난 분석은 저장된 [점검 목록](#점검-목록과-실행-방법의-저장)을 마지막으로 훑은 분석이다. 서버가 그 분석의 가장 새 보고서에서 다음을 읽어, 저장된 목록과 달라진 파일을 보낼 때 `earlier`로 함께 보낸다.

| 필드 | 내용 |
|---|---|
| `run_id`, `finished_at` | 지난 분석과 그 분석이 끝난 때 |
| `blockers` | 빌드·실행 준비의 막힌 곳 |
| `not_tried` | 테스트, 코드 검토, 구현 확인, 앱 실행·QA, 부하 테스트가 해 보지 못한 것. 단계와 이유가 같은 것을 묶는다 |
| `documents` | 문서 읽기의 상태, 문서 목록, 약속 |
| `problems` | 보고서에 남은 [문제](#문제). 틀렸거나 고쳐진 것은 뺀다. 심각한 것부터 100개까지 |
| `more_problems` | 싣지 않은 문제 수 |
| `left_out` | 자리가 없어 싣지 않은 다른 기록의 수 |

- 서버는 시도마다 한 번 보내고 열세 단계가 모두 그것을 쓴다. 환경 파악의 [단계 기록](#단계-기록)에 남는다. 도는 동안 다른 분석이 끝나도 바뀌지 않는다.
- 저장된 목록, 달라진 파일과 합쳐 960 KiB까지 싣는다. 넘으면 해 보지 못한 것을 뒤 단계부터 빼고, 다음은 문서와 약속 전부, 그다음은 덜 심각한 문제부터, 마지막은 막힌 곳이다.
- 볼 범위를 좁힌 분석과 PR 분석은 이어받지 않는다. 지난 보고서를 읽을 수 없을 때도 `earlier` 없이 분석한다.

#### 막힌 곳

빌드·실행 준비는 지난 막힌 곳을 하나씩 다시 해 본다([A262](decisions/stages.md#분석-단계)).

- 아직 막혔으면 같은 `id`로 `blockers`에 적는다. 되거나(`works`) 필요 없어졌으면(`not_needed`) `cleared`에 적는다. `works`에는 종료 코드 0으로 끝난 명령이 있어야 한다. 지난 막힌 곳이 아닌 `id`는 `cleared`에 적을 수 없다.
- 어느 쪽에도 적지 않은 것이 있으면 `done`이 아니다. 플랫폼이 지난 이유에 "(이번 분석에서는 다시 해 보지 않았다)"를 붙여 `blockers`에 옮겨 적는다. 단계를 하지 못한 분석도 같다. 그래서 풀리지 않은 것은 다음 분석까지 이어진다.

#### 해 보지 못한 것

- 뒤 단계의 대화는 맡은 것 가운데 지난번에 해 보지 못한 것과 그 이유를 받는다. 알려 주기만 하고 상태는 이번 기록으로 정한다.
- 빌드·실행 준비는 모든 단계의 것을 받는다. 인터넷이 되는 단계가 이것뿐이라, 필요한 도구, 브라우저, 시험 자료를 여기서 준비한다.

#### 문서와 약속

문서 읽기는 지난 분석 뒤 바뀐 문서만 다시 읽는다([A263](decisions/stages.md#분석-단계)).

| 지난 분석 뒤 | 문서 읽기 |
|---|---|
| 다시 읽을 문서가 없다 | 대화를 열지 않고 지난 문서 목록과 약속을 그대로 쓴다. 상태는 `done`, `condition`은 `stage_documents_unchanged`다 |
| 문서가 바뀌거나 새로 생겼다 | 나머지 문서와 그 약속은 이미 적힌 채 시작한다. 바뀐 문서를 읽고, 거기 있던 약속은 지금 글과 견준다. 그대로 있으면 같은 `id`로 적는다 |
| 약속이 있던 문서가 없어졌다 | 그 약속이 다른 문서에 있는지 본다 |
| 어느 문서가 바뀌었는지 알 수 없거나, 지난 문서 읽기가 `done`이 아니거나, `.codeye.yml`이나 기록 양식이 바뀌었다 | 문서를 모두 다시 읽는다. 지난 약속의 이름을 받아 같은 약속에 같은 `id`를 쓴다 |

- 문서인지는 파일의 이름, 지난 문서 목록, 지난 약속의 위치로 정한다. 지난번에 읽지 않고 넘긴 문서(`skipped`)는 바뀌어도 다시 읽지 않는다.
- 문서에서 사라진 약속은 적지 않는다. 다시 적지 않은 지난 약속은 끝낼 때 한 번 묻고, 단계의 상태에는 영향이 없다. 읽지 못한 문서의 약속은 플랫폼이 옮겨 적는다.
- 옮겨 적는 약속의 줄은 지금 소스에 있는 줄이다. 문서가 짧아졌으면 마지막 줄로 맞춘다.

#### 문제

찾은 문제는 고쳐지거나 틀렸다고 밝혀질 때까지 다음 분석으로 이어진다([A266, A267](decisions/stages.md#분석-단계)). 워커가 받은 문제의 위치를 지금 소스에 맞추고 상태를 정해 환경 파악의 단계 기록에 남긴다. 모델이 없거나 분석이 도중에 끝나도 남는다. 코드는 [`stages/carried.go`](../internal/worker/stages/carried.go)이고 단계의 규칙은 [`guide/carried.go`](../internal/guide/carried.go)다.

| 필드 | 내용 |
|---|---|
| `stage`, `entry` | 찾은 단계와 그 단계가 적은 문제. 결과 항목과 심각도는 재확인이 바꾸기 전의 것이고, `occurs`는 재확인이 정한 값이 있으면 그 값이다 |
| `verdict` | 마지막 재확인의 판정. 다시 따진 적이 없으면 `null` |
| `commands`, `evidence_run_id` | 근거 명령의 번호와 그 명령을 돌린 분석. 이번 분석의 같은 번호는 다른 명령이다 |
| `found_run_id`, `found_at` | 처음 찾은 분석과 그 분석이 끝난 때 |
| `fingerprint`, `fingerprint_basis` | [식별](REPORT.md#발견-식별-fp2). 이어지는 동안 그대로다 |
| `hidden` | 사람이 숨겼는지 |
| `state`, `gone` | 마지막으로 확인한 뒤 걸린 코드가 바뀌었는지, 파일이 없어진 위치 |

문제에 **걸린 코드**는 문제나 지난 판정이 적은 파일, 그 파일이 import하는 파일, 그 파일을 import하는 파일이다.

| `state` | 언제 |
|---|---|
| `same` | 걸린 코드가 그대로다 |
| `changed` | 걸린 코드 가운데 하나라도 바뀌었거나, 두 소스를 견줄 수 없다 |
| `gone` | 적힌 파일이 모두 없어졌다 |

- import는 [PR의 범위](#pull-request의-범위)를 정하는 계산으로 지금 소스에서 읽는다.
- 위치가 없는 문제(앱을 써서 본 것)는 볼 범위의 코드가 하나라도 바뀌면 `changed`다. 문서와 구현 차이는 약속이 적힌 문서가 바뀌어도 `changed`다.
- 바뀌었는데 다시 따지지 못한 문제는 다음 분석에서 소스가 그대로여도 `changed`다.
- 저장소 설정이 새로 제외한 파일에만 있는 문제는 이어지지 않는다.

문제를 적는 단계는 남은 문제를 이미 적힌 것으로 받는다.

- 대화마다 남은 문제의 이름, 제목, 위치, 상태를 40줄까지 받는다. 맡은 점검 항목과 약속에 걸린 것이 앞이다. 점검의 `problem_ids`에 그 `id`를 적을 수 있다.
- 남은 문제와 같은 `id`로는 문제를 적을 수 없다. 같은 파일의 겹치는 줄에 같은 결과 항목의 문제를 적으면 같은 문제인지 대화마다 한 번 묻고, 다시 적으면 받는다.

문제 재확인은 다음만 새 문제와 함께 다시 따진다. 나머지는 대화 없이 지난 판정을 둔다.

- `changed`이거나 `gone`인 문제, 지난번에 확인하지 못한 문제, 판정이나 `occurs`가 없는 문제. 사람이 숨긴 것은 따지지 않는다.
- 순서와 끝은 [단계 하나의 순서](#단계-하나의-순서)와 같다. 똑같이 심각하면 새 문제가 먼저이고, 지난 재확인이 보강할 부분으로 옮긴 문제도 보강할 부분과 함께 맨 뒤다. 100개는 새 문제와 합해 센다.
- 대화는 지난 판정과 그 뒤 바뀐 파일을 받는다.
- 다시 따지지 못한 문제에는 판정을 만들지 않는다. 단계의 상태는 새 문제가 남은 때와 같다.
- 새 문제도 다시 따질 문제도 없으면 대화 없이 `done`이고 `condition`은 `stage_problems_unchanged`다.

고쳐짐(`fixed`)은 이어받은 문제에만 쓰는 판정이다. 걸린 코드가 그대로면 받지 않는다. 바뀐 파일의 줄이나 끝까지 돌아간 명령이 근거로 있어야 한다. 바뀐 파일을 다 알 수 없거나 적힌 파일이 없어졌으면 다른 파일의 줄도 받는다. 고쳐진 문제와 틀린 문제는 다음 분석으로 이어지지 않는다.

종합은 아직 남은 문제와 이번에 고쳐진 문제를 나누어 받는다. 먼저 볼 문제의 후보에는 남은 문제도 새 문제와 같은 차례로 든다. 이번에 다시 따지지 않았으면 지난 판정으로 자리를 정한다. 고쳐진 문제와 사람이 숨긴 문제는 후보가 아니다.

## Native 실행기

코드: [`internal/worker/executor`](../internal/worker/executor). zero value `executor.Executor`를 쓰며 동시 `Run`이 안전하다. 분석기는 `executor.Runner` 인터페이스에 의존한다. 결과는 `Result` 하나이고 오류를 따로 반환하지 않는다.

```go
var e executor.Executor
res := e.Run(ctx, executor.Spec{
    Executable:     "/opt/tools/bin/cppcheck", // 절대 경로, PATH 검색 없음
    Args:           []string{"--xml", "src"},  // argv[1:], 그대로 전달
    WorkspaceRoot:  workCopy,                  // 승인된 작업 사본
    Dir:            workCopy,                  // realpath가 WorkspaceRoot 안
    ProtectedRoots: []string{snapshotPath},    // 스냅샷·원본: 겹치면 거부
    Env:            map[string]string{"PATH": "/usr/bin:/bin", "LANG": "C.UTF-8"},
    Timeout:        10 * time.Minute,
})
if res.RecoveryRequired() { /* attempt를 recovery_required로 */ }
```

### 실행 명세

| 필드 | 규칙 |
|---|---|
| `TaskID`, `AttemptEpoch` | 결과 대조용으로 그대로 복사한다. |
| `Executable` | 절대 경로, 존재, 일반 파일, Unix 실행 비트. PATH를 검색하지 않는다. |
| `Args` | argv[1:]. 각 원소를 shell 없이 그대로 전달한다. NUL이 든 인자는 거부한다. |
| `WorkspaceRoot`, `Dir` | 절대 경로. symlink 해석 뒤 `Dir`은 `WorkspaceRoot` 안이어야 한다. |
| `ProtectedRoots` | snapshot·원본 경로. workspace·temp와 겹치면 거부한다. 호출자가 넘기지 않으면 실행기는 그 경로를 알 수 없다. |
| `TempParent` | 실행별 home·temp를 만들 위치(기본 OS temp). `ProtectedRoots`와 겹치면 거부한다. |
| `TempPrefix` | 실행별 디렉터리 이름의 앞부분(기본 `codeye-exec-`). 영문자·숫자·`-`·`_` 1~16자이고 그 밖은 `invalid_temp_prefix`로 거부한다. 테스트 명령은 UNIX 소켓 경로를 줄이려고 `r`을 쓴다. |
| `Env` | 실행기가 정하는 home·temp 외의 전체 환경. 부모 환경을 상속하지 않는다. |
| `Stdin` | 바이트. nil이면 null device다. |
| `Timeout` | wall clock 한도. 필수이며 0보다 커야 한다. |
| `Grace` | Linux SIGTERM → SIGKILL 간격. 0이면 기본 2초. 즉시 강제 종료를 요청하는 값은 없다. |
| `StdoutLimit`, `StderrLimit` | stream별 캡처 상한. 기본 1 MiB, 최대 256 MiB. |
| `SensitiveArgs`, `Redact` | 기록에서 가릴 인자 위치와 값. |
| `Resources` | 자원 요청(예약·추정). `RequireEnforced`이면 실행하지 않는다. |
| `OnStarted` | 시작 사후 알림(journal용). |

- 요청 실행 파일(상위 symlink 해석 포함)이나 그 해석 대상이 `ProtectedRoots` 안이면 `executable_in_protected_root`로 거부한다. snapshot 안의 symlink가 바깥을 가리켜도 거부한다. 이것은 위생 규칙이며 OS 격리가 아니다.
- 실행은 해석된 파일로 하고 argv[0]은 요청 alias를 유지한다(multi-call 도구 호환). alias 교체 race를 줄일 뿐 샌드박스는 아니다. 경로 검증 뒤 symlink 교체 TOCTOU는 남는다.
- Windows `.bat`·`.cmd`는 암묵적 `cmd.exe` 해석 때문에 `batch_script_unsupported`로 거부한다.
- Windows 경로 비교는 대소문자를 무시한다.
- 셸이 필요한 경우를 위한 명시적 셸 프로파일(Linux 승인 bash·sh, Windows 승인 PowerShell·Git Bash)은 설계 계약(미구현)이다. 사용자 로그인 셸을 자동 상속하지 않는다. 직접 실행 가능한 검사기는 셸 없이 실행한다.
- PATH에 있는 같은 이름의 프로그램을 신뢰하지 않는다. 실행 파일의 버전·digest 기록은 분석기 팩이 맡는다([분석기](ANALYZERS.md)).

### 환경변수

- 부모 환경을 상속하지 않는다. `PATH`가 필요하면 호출자가 명시한다. Windows `os/exec`는 `SYSTEMROOT`가 없으면 부모 값을 더한다.
- `HOME`, `USERPROFILE`, `TMPDIR`, `TMP`, `TEMP`는 실행기가 실행별 `<TempPrefix>*/home|tmp`(기본 `codeye-exec-*`)로 정하며 호출자가 덮어쓸 수 없다.
- 자격증명형 키는 값과 무관하게 거부한다.
  - 정확한 이름: `SSH_AUTH_SOCK`, `SSH_AGENT_PID`, `SSH_ASKPASS`, `GIT_ASKPASS`, `DATABASE_URL`, `PGPASSWORD`, `PGPASSFILE`, `PGSERVICE`, `PGSERVICEFILE`, `PGSSLKEY`, `KUBECONFIG`, `NETRC`, `GOOGLE_APPLICATION_CREDENTIALS`, `DOCKER_CONFIG`, `NPM_CONFIG_USERCONFIG`.
  - 포함 문자열: `TOKEN`, `SECRET`, `PASSWORD`, `PASSWD`, `API_KEY`, `APIKEY`, `PRIVATE_KEY`, `CREDENTIAL`, `ACCESS_KEY`, `DATABASE_URL`, `_DSN`.
  - 접두어: `AWS_`, `AZURE_`, `CODEYE_DB`, `ANTHROPIC_`, `OPENAI_`, `OPENCODE_`.
- 기본 환경에는 최소 시스템 경로, 언어·locale, 명시적 미러·CA, task 전용 temp만 둔다. 운영 DB URL, 사용자 SSH agent, 클라우드 토큰, Git 댓글 토큰을 전달하지 않는다. 환경변수 제거만으로 원래 계정 비밀에 대한 OS 파일 접근까지 막았다고 하지 않는다.
- 모델 실행(OpenCode)은 같은 실행기를 쓴다([세션 호출](REVIEW.md#세션-호출)).
  - 워커가 메시지가 도는 동안만 `127.0.0.1`에 여는 [도구 서버](#명령-도구)와 그 서버의 일회용 token을 함께 받는다. 서버는 워커 프로세스 안의 goroutine이라 별도 프로세스가 없고, 메시지가 끝나거나 취소되면 닫힌다.
  - 한도로 끝낸 메시지도 다른 취소처럼 프로세스 트리 정리를 확인한다.
- 실행기는 네트워크를 막거나 제한하지 않는다. 내려받지 않는 분석기는 `GOPROXY=off` 같은 도구 설정으로 오프라인을 지킨다. 의존성 받기는 레지스트리 주소를 argv·환경변수로 정할 뿐이며, 도구가 다른 주소로 접속하지 않는다는 것은 도구 설정에 기대고 플랫폼이 강제하지 않는다([의존성 준비](ARCHITECTURE.md#의존성-준비)).

### 실행별 파일

- 각 task는 temp·home·cache·build 경로를 명시적으로 받는다. 공유 cache는 toolchain·OS·lock digest·권한 namespace로 나누고 lock을 건다.
- readonly 입력을 요구하는 도구에 autofix를 켜지 않는다. 생성 artifact와 source drift를 기록한다.
- 실행별 temp는 정리가 확인되면 지운다(Windows 공유 위반에 대비해 짧게 재시도). 정리가 불확실하거나 삭제에 실패하면 남기고 `TempRetained`를 기록한다.

### 출력

- 실행기 소유 pipe의 `*os.File`을 자식에게 넘긴다. 별도 reader가 상한 이후에도 계속 읽어 자식이 막히지 않게 한다. 상한을 넘은 출력은 세기만 하고 버린다.
- `Stdout`·`Stderr`는 `Data`, 전체 관찰 바이트, `Truncated`, `Incomplete`(EOF 미도달, 그때까지 캡처한 데이터는 유지)를 가진다.
- 결과 parser가 필요로 하는 출력이 잘렸으면 파싱 성공으로 처리하지 않는다.
- spool quota와 출력 무응답 감지는 설계 계약(미구현)이다. wall clock timeout, 출력 무응답, 연결 상실은 서로 다른 이벤트다. 조용한 컴파일을 로그가 없다는 이유로 실패시키지 않는다.

### 마스킹

- `Command` 기록에는 요청 실행 파일 alias, 실제 실행한 해석 경로(`ResolvedExecutable`), 마스킹된 argv, cwd, 환경변수 **키 이름만**, temp 경로가 남는다.
- `SensitiveArgs` 위치의 인자는 `[REDACTED]`로 바뀐다.
- `Redact` 값과 민감 인자 값은 중복을 없앤 뒤 긴 값부터 기록 executable·argv·cwd·temp 경로와 캡처한 stdout·stderr에서 치환한다. 그래서 다른 비밀값을 포함하는 값의 꼬리가 남지 않는다.
- stream이 `Truncated`나 `Incomplete`이면 끝부분 중 비밀값의 진접두사와 일치하는 바이트를 버린다(짧은 접두사도 보수적으로 제거).

### 결과 상태

| `Result.Status` | 의미 |
|---|---|
| `exited` | 주 프로세스가 스스로 종료했다. `ExitCode`(Linux는 `Signal`도)로 해석하며 성공을 뜻하지 않는다. |
| `timed_out` | `Spec.Timeout`이 지나 트리를 종료했다. |
| `cancelled` | ctx 취소(`context_cancelled`) 또는 ctx deadline(`context_deadline`). |
| `rejected` | Spec 검증 실패. 프로세스를 만들지 않았다. |
| `start_failed` | OS가 실행을 거부했다(exec format, 권한 등). |
| `unsupported` | 강제 자원 한도 요구, Job 연결 실패, 미지원 OS 등 능력 부족. 사용자 코드를 실행하지 않았다. |

- `Cleanup`은 실행기 전용 값이다. `confirmed`는 격리 단위가 비었음을 관찰했다는 뜻, `uncertain`은 recovery_required, `not_started`는 자식이 생성되지 않았다는 뜻이다. DB·노드 프로토콜의 `cleanup_state`와 같은 enum이 아니다. 워커가 소유한 다른 프로세스의 불확실성까지 합쳐 `confirmed`/`uncertain`으로 바꾼다.
- `Reason`은 안정 코드다. `CleanupNote`는 정리를 확인하지 못한 까닭을 쉼표로 이은 닫힌 코드 목록이다(자유 문장이 아니다, A139).
  - Linux·공통: `main_process_not_reaped`, `output_pipe_held_open`, `containment_query_failed`, `termination_not_confirmed`, `proc_scan_failed`, `processes_remain_after_kill`, `escaped_descendant_alive`, `process_group_still_present`.
  - Windows: `terminate_job_failed`, `job_query_failed`, `job_processes_remain_after_kill`, `job_processes_remain`, `suspended_process_not_reaped`.
  - 노드 에이전트가 자기 journal에서 더하는 것: `source_acquire_unfinished`, `source_acquire_uncertain`, `process_end_not_recorded`, `journal_torn`, `note_not_recorded`(까닭 없이 uncertain으로 끝난 프로세스 기록).
  - 까닭은 다음 단계를 거쳐 그대로 간다. 워커의 `process_ended`, 에이전트 journal의 `process_ended`, 결과 manifest의 실행 기록, 작업 키와 함께 가는 완료 요청, controller의 `attempts.cleanup_notes`(migration 0025), run 화면의 `recovery`와 `codeye run status`다. journal·manifest·완료 요청에서 필드 이름은 `cleanup_notes`다. 각 단계는 목록 밖의 코드를 버리고 그 때문에 기록이나 완료를 거절하지 않는다. 필드가 없는 이전 기록은 "까닭이 기록되지 않음"으로 읽는다.
- `LeftoverKilled`는 주 프로세스가 끝난 뒤 남은 자손을 실행기가 종료했음을 뜻한다.
- `Containment`는 `linux_session_process_group`, `windows_job_object`, `none`이다.

### OnStarted

`OnStarted func(ctx, ProcessIdentity{PID, StartTime}) error`는 journal용 사후 알림이다.

- 프로세스가 격리 단위 안에서 시작된 뒤(Windows는 resume 뒤) 호출된다. 이미 코드가 실행됐을 수 있으므로 callback 실패가 "아무 코드도 실행되지 않았다"는 뜻이 아니다. 그래서 워커는 job 전달 전에 journal에 기록한다.
- timeout을 먼저 건 뒤 별도 goroutine에서 호출한다. 느리거나 멈춘 callback은 timeout·취소 처리를 막지 않는다.
- ctx는 timeout, run ctx 종료, `Run` 반환 중 하나가 일어나면 취소된다. ctx 종료로 생긴 오류는 무시하고 timeout·cancel로 분류한다.
- 오류를 반환하거나 panic하면 트리를 종료하고 `cancelled`/`on_started_failed`(`on_started_panic`)로 보고한다. 오류 문자열은 Detail에 넣지 않는다.
- ctx를 무시하고 I/O에 멈춘 callback goroutine은 `Run` 반환 뒤에도 남을 수 있다.

### Linux 프로세스 종료

- `Setsid`로 새 session·process group(sid = pgid = pid)을 만든다.
- 주 프로세스는 `waitid(WNOWAIT)`로 종료만 관찰하고 reap하지 않는다. 그래서 PID·PGID 번호가 재사용되지 않은 상태에서 group에 신호를 보낸다.
- 종료 순서: SIGTERM → grace(기본 2초) → SIGKILL 반복(최대 60초) → `/proc` 재조사. 고정된 PGID로의 TERM·KILL은 `/proc` 조사 성공 여부와 무관하게 먼저, 반복해서 보낸다.
- `/proc`는 같은 session의 다른 group 구성원 탐색, 탈출 탐지, 비었음 확인에만 쓴다. `/proc` 디렉터리나 PID별 stat 읽기에서 ENOENT·ESRCH(이미 종료) 외 오류(EMFILE, EACCES 등)가 한 번이라도 나면 `proc_scan_failed`로 `uncertain`이다.
- pgrp나 sid가 같은 살아 있는 프로세스가 없고 주 프로세스가 끝나야 `confirmed`다. reap 뒤 `kill(-pgid, 0)`이 ESRCH인지 다시 확인한다.
- 주 프로세스가 정상 종료해도 group·session 구성원이 남으면 같은 절차로 종료하고 `LeftoverKilled`를 기록한다.
- 트리에서 session·group을 떠난 자손(setsid 등)을 발견하면 종료하지 않고 PID와 starttime으로 생존을 확인한다. 이 확인은 주 프로세스를 reap한 뒤 group probe와 같은 60초 창 안에서 반복한다. 부모가 죽은 뒤 늦게 스스로 끝나는 자손은 그 창 안에서 사라지면 `confirmed`이고, 창이 끝날 때도 살아 있으면 `escaped_descendant_alive`로 `uncertain`이다(A138, A271). 탈출 후보가 없으면 group이 비는 즉시 끝나 기다림이 늘지 않는다. 그 자손이 출력 pipe를 쥐고 있으면 `output_pipe_held_open`도 남긴다.
- 부모가 먼저 죽은 뒤 setsid하고 fd를 닫은 daemon은 관찰할 수 없다. 그래서 `confirmed`는 "process group·session이 비었음"이지 "모든 자손이 없음"이 아니다.
- 종료할 수 없는 상태(D state 등)의 주 프로세스는 reap 대기 goroutine이 남을 수 있고 결과는 `uncertain`이다.
- 공유 서버에서 다른 사용자의 프로세스를 종료하지 않는다. PID 재사용을 고려하지 않은 kill은 금지한다.

### Windows 프로세스 종료

- `CREATE_SUSPENDED`로 만들고 → 전용 Job Object(`KILL_ON_JOB_CLOSE`, `DIE_ON_UNHANDLED_EXCEPTION`, `BREAKAWAY_OK` 없음)에 할당하고 → 단 하나의 주 스레드를 suspend count 1에서 resume한다. 그래서 Job 밖에서 자식이 생기는 race가 없다.
- Job 생성·할당·resume 중 하나라도 실패하면 suspended 프로세스를 종료하고 `unsupported`로 보고한다. Job 밖에서 실행하지 않는다.
- timeout·취소는 graceful 단계 없이 `TerminateJobObject` 후 주 프로세스 외의 Job 구성원이 없음과 주 프로세스 종료를 기다린다. 주 프로세스가 끝난 뒤 Job에 남은 프로세스도 종료한다. Job handle을 닫으면 남은 프로세스는 OS가 종료한다.
- 주 프로세스 handle이 신호 상태가 된 직후에도 Job이 그 프로세스를 잠시 세고 있을 수 있다.
  - `ActiveProcesses`와 `NumberOfAssignedProcesses`에는 들어 있는데, `JobObjectBasicProcessIdList` 목록에는 자기 PID로 남아 있기도 하고 빠져 있기도 하다.
  - 문서상 "센 수보다 목록이 짧다"는 버퍼가 작다는 뜻이다. 그러나 버퍼에 자리가 남은 채 센 수가 목록보다 많은 읽기도 나온다.
  - 시스템이 만든 짧은 구성원(console host 등)이 목록에 잠시 오르기도 한다.
  - 그래서 Job을 한 번 읽으면 세 가지 가운데 하나로 판정한다.
    - 셀 프로세스가 없거나 목록에 주 PID만 있고 센 수가 목록 길이를 넘지 않으면 "비었음"이다.
    - 주 PID가 아닌 PID가 목록에 있거나 목록이 버퍼를 넘치면 "다른 구성원 있음"이다.
    - 버퍼에 자리가 있는데 센 수가 목록보다 많으면 "끝나는 중인 구성원"이다.
- 주 프로세스가 끝나면 Job을 최대 2초(`jobSettle`) 동안 20 ms 간격으로 다시 읽는다.
  - 한 번이라도 "비었음"이면 잔류가 없다.
  - 2초가 지난 뒤에 시작한 읽기에서도 비지 않았으면 그때 남은 구성원을 잔류로 보고 Job 전체를 종료하고 `LeftoverKilled`를 기록한다.
  - 잔류로 보고하는 읽기는 2초가 끝난 뒤에 시작한 것이어야 한다. 그 전에 시작해 늦게 돌아온 읽기(고루틴이 읽는 도중이나 직후에 오래 선점된 경우)는 끝 시점의 Job을 말해 주지 않으므로 한 번 더 읽는다.
  - reap 뒤 확인도 같은 2초 안에서 다시 읽는다.
  - 잔류로 보고한 실행의 결과 `Detail`에 그 읽기의 모양(구성원 수, 목록 길이, 목록이 넘쳤는지)을 적는다. 프로세스 이름은 적지 않는다. 이 기록으로 console host가 남은 것인지 구별할 수 있다.
  - 주 프로세스보다 오래 사는 자손은 그 시간 내내 목록에 자기 PID로 남아 여전히 잔류로 잡힌다. 다만 보고와 종료가 최대 2초 늦어진다.
  - 그 사이에 스스로 끝난 자손은 남은 것이 아니므로 잔류로 세지 않는다.
  - 주 프로세스가 끝난 뒤 자손이 새로 만든 프로세스도 Job 안에 있으므로 같은 규칙으로 잡힌다.
- 2초는 문서에 정해진 시간이 아니라 GitHub의 Windows runner에서 잰 값에 근거한 선택이다.
  - 도구가 자기 console을 따로 받은 실행 15번 가운데 14번은 주 프로세스가 끝난 직후 Job이 비어 있지 않았고, 목록에 오른 다른 구성원의 이미지는 `conhost.exe`였다. 센 수는 하나인데 목록이 빈 읽기도 3번 있었다.
  - console을 물려받은 실행(pipe 60번, null device 60번)에서는 비어 있지 않은 읽기가 없었다.
  - Job이 비기까지 가장 오래 걸린 시간은 한 실행에서 23 ms, 다른 실행에서 114 ms였다.
  - Job을 쉬지 않고 읽는 반복에서는 console host가 Job에 1.5초까지 남았다. 2초는 이 1.5초를 덮는다.
  - 그냥 끝난 도구는 첫 빈 읽기에서 기다림이 끝나므로 이 값이 길다고 느려지지 않는다.
- 이미지 이름(예: `conhost.exe`)이나 부모 PID로 구성원을 빼지 않는다. 검토 대상 도구가 그 이름을 쓰면 잔류 판정을 피할 수 있기 때문이다. console host가 2초가 지나도 남아 있으면 실행기는 그것을 잔류로 보고한다. Windows 시험의 Job 읽기 측정과 그 기준은 [시험](TESTING.md)의 TC-58에 있다.
- timeout·취소·잔류 종료 뒤의 정리 확인은 settle 없이 "비었음" 판정과 주 프로세스 종료를 `KillWait` 안에서 기다린다. "끝나는 중인 구성원"이 남아 있으면 확인하지 않는다.
- Windows graceful 종료(CTRL_BREAK 등)는 없다.
- PowerShell 종료만 확인하고 손자 빌드 프로세스가 끝났다고 처리하지 않는다. OS 접근 권한 격리는 Job Object만으로 제공되지 않는다.

### 자원

| 값 | 의미 | 현재 |
|---|---|---|
| reservation | scheduler가 할당한 CPU·메모리·disk·동시 작업 예산 | 배정 회계에 사용([자원 회계](#자원-회계)) |
| enforced_limit | OS가 실제로 적용한 한도 | 없음(`Enforced`는 항상 false) |
| observed_usage | 수집한 실제 사용량 | Linux: 주 프로세스와 reap된 자식의 rusage CPU·max RSS(`main_process_rusage`). Windows: Job 전체 CPU·최대 메모리(`job`) |
| estimated_requirement | 계획 단계의 예상 필요량 | `Spec.Resources`(CPU milli, memory bytes)를 `Result.Resources.Requested`에 그대로 남김 |

- cgroup v2·systemd scope·Job의 CPU·메모리·pids 한도 적용은 설계 계약(미구현)이다. 그때도 root 권한이나 호스트 cgroup 전환을 자동 요구하지 않고, 사용 가능한 기능을 probe한다.
- `RequireEnforced=true`이면 `unsupported`이고 실행하지 않는다.
- hard memory limit 없이 OOM을 예방한다고 주장하지 않는다. make·ninja·cargo·test의 내부 병렬도는 attempt 예산으로 제한해야 한다. 공유 머신의 운영자 reserve와 low priority·nice 선택은 설계 계약이다.

### 실행기 능력 표시

실행기 라이브러리의 구현과 각 머신의 실시간 능력 probe는 다르다. `doctor`는 프로세스 제어를 확인하는 항목을 두지 않는다. 바이너리가 빌드됐다는 이유로 그 계정에서 Job Object나 전체 프로세스 제어를 확인했다고 표시하지 않는다([운영](OPERATIONS.md#codeye-doctor)).

## 격리 공간

코드: [`internal/worker/space`](../internal/worker/space). 모델의 명령과 앱이 도는 곳이다. 실행이 필요한 분석 단계가 시작할 때 하나를 열고 끝날 때 닫는다([A201](decisions/stages.md#분석-단계)). 무엇이 보이고 무엇이 막히는지는 [보안](SECURITY.md#격리-공간의-경계)에, 노드가 갖출 것은 [운영](OPERATIONS.md#격리-공간에-필요한-것)에 있다. [분석 단계 실행](#분석-단계-실행)이 쓴다.

```go
a, err := space.NewAttempt(space.Config{Self: exe, Workspace: copy, Dir: dir /* … */})
s, err := a.Open(ctx, runner, space.Stage{ID: "build", Packages: true}) // 못 열면 이유 코드가 든 *space.Refusal
r, err := s.Run(ctx, "npm ci", "테스트와 개발에 쓸 패키지를 받는다")          // r.Command.ID == "C1"
res := s.Close()                                                        // executor.Result: 정리 확인
records := a.Commands()                                                 // 모든 단계의 명령 기록
```

- **여는 법.** 워커가 실행기로 `codeye space-init`(도움말에 없는 하위 명령)을 한 번 실행한다. 이 프로세스가 새 사용자·마운트·네트워크·PID·IPC·UTS namespace를 만들고, 루트를 새로 꾸며 `pivot_root`로 바꾸고, namespace에 대한 권한을 모두 버린 뒤 공간의 첫 프로세스로 남는다. 명령은 이 프로세스가 워커의 요청을 받아 띄운다. 도구가 더 필요하지 않다(util-linux, Docker 없음).
- **닫는 법.** 공간 하나가 실행기의 실행 하나다. 단계의 끝, 단계 제한시간(기본 6시간), 취소, 워커의 종료가 모두 첫 프로세스를 끝낸다. 남은 앱과 자식에는 종료를 요청하고 2초 뒤 강제로 끝낸다. PID namespace의 모든 프로세스가 끝난 것은 커널이 확인해 주고, 확인하지 못하면 결과가 `recovery_required`다([결과 상태](#결과-상태)).
- **단계가 이어 쓰는 것.** 작업 사본(`/work`), 임시 홈(`/home/user`), 분석마다 새로 만든 `/etc/machine-id`, 명령 번호와 기록, 출력 파일. 준비 단계가 홈에 받은 브라우저와 도구는 뒤 단계에서 그대로 실행된다. `/tmp`와 프로세스, 앱과 DB는 그 단계의 것이다. 한 단계가 대화를 여럿 열면 대화마다 공간을 새로 연다. 뒤 대화는 앱과 서버를 다시 띄운다.
- **앱 실행·QA의 DB.** 이 단계만 PostgreSQL의 자료를 대화 사이에 이어 쓴다(`Stage.KeepDatabase`). 자료는 홈이 아니라 `/opt/codeye/database`에 있고 다른 단계에는 보이지 않는다. 다음 단계의 공간을 열 때 지우고, 남아도 임시 홈과 함께 지워진다. 남은 자료로 뜨지 못하면 이유를 답하고 다음 시작은 빈 DB다.
- **단계 사이의 작업 사본.** 단계가 끝나면 `WorkspaceGuard.RestoreListed`가 스냅샷에 있던 파일만 원래 내용으로 되돌리고 바뀐 파일을 알려 준다. 빌드 결과와 새 테스트 파일은 남는다. 사본 전체는 마지막 단계 뒤에 `Restore`가 되돌린다.
- **외부 프로그램 확인**([A277](decisions/stages.md#분석-단계)). 공간에 들어가 권한을 내린 뒤 명령과 같은 `PATH`에서 개발 도구와 앱이 자주 부르는 실행 파일을 찾는다. [검사 목록](../internal/worker/space/programs.go)에 있는 이름과 파일의 실행 권한만 확인한다. 설치 경로와 환경변수 값은 기록하지 않는다. 검사 때문에 파일을 더 보여 주거나 프로그램을 실행하지 않는다.
  - 확인 결과는 대화의 `run` 도구 설명과 [단계 기록](#단계-기록)에 들어간다. 이전 단계에서 설치한 프로그램도 공간을 새로 열 때 다시 확인한다. 명령 실행 수·완료 상태에 더하지 않는다. 실행 파일이 있어도 버전·라이브러리와 실제 앱 기동은 명령으로 확인해야 한다.
  - 준비·앱 단계는 자동 검사 사본의 모듈별 의존성 준비 결과와 사용한 캐시를 구분한다. 테스트·앱 단계에는 자동 테스트의 실행 폴더와 결과를 전달한다. 앱을 띄우는 사본은 따로 있으므로 그 사본에서 기동을 확인한다.
- **환경변수.** 워커의 환경은 가지 않는다. 공간이 정한 `HOME`, `PATH`, 도구별 설정만 있다. 통로가 없는 단계에는 도구의 오프라인 설정(`npm_config_offline`, `PIP_NO_INDEX`, `GOPROXY=off` 등)을 넣어, 없는 패키지를 네트워크 시도 없이 바로 알린다.

### 패키지 통로

단계가 요청할 때(`Stage.Packages`)만 있다. 빌드·실행 준비 단계가 쓴다. 공간 안에서는 `127.0.0.1:61808`의 HTTP 프록시로 보이고, 받는 쪽은 공간 밖의 워커다. `HTTPS_PROXY` 계열과 npm·pip·Go·Cargo·uv·Maven·Gradle·Node·Electron의 설정이 이 주소를 가리킨다. 이 단계의 통로는 저장소 코드 실행 허가를 따른다. "의존성 받기"는 [분석 전에 받는 작업](ARCHITECTURE.md#의존성-준비)만 켜고 끈다.

- 아래 주소의 443에만 `CONNECT`를 연다. 노드가 오프라인 모드면 이 목록은 비고 운영자가 정한 registry만 남는다. 그것도 없으면 통로가 없다.

| 대상 | 기본으로 여는 주소 |
|---|---|
| Python | `pypi.org`, `files.pythonhosted.org` |
| JS/TS | `registry.npmjs.org`, `registry.yarnpkg.com`, `repo.yarnpkg.com`, `nodejs.org` |
| Go | `proxy.golang.org`, `sum.golang.org`, `storage.googleapis.com`(proxy가 큰 모듈을 여기서 준다) |
| Rust | `crates.io`, `index.crates.io`, `static.crates.io` |
| Java | `repo.maven.apache.org`, `repo1.maven.org`, `services.gradle.org`, `downloads.gradle.org`, `plugins.gradle.org`, `plugins-artifacts.gradle.org` |
| Playwright의 브라우저 | `cdn.playwright.dev`, `playwright.azureedge.net`(1.49까지), 두 곳이 넘겨 보내는 `playwright.download.prss.microsoft.com`과 `storage.googleapis.com` |
| GitHub | `github.com`, 릴리스 파일을 주는 `release-assets.githubusercontent.com`, 소스 묶음을 주는 `codeload.github.com`, 릴리스를 찾는 `api.github.com`, 설치 스크립트를 주는 `raw.githubusercontent.com` |

- 통로는 요청에 인증정보를 더하지 않는다. 비공개 저장소의 의존성과 인증이 필요한 registry의 패키지는 받지 못한다.
- 운영자가 [의존성 받기](OPERATIONS.md#agentdependencies)에 적은 registry를 더한다. `http://` registry는 `GET`과 `HEAD`만 넘긴다. 사설망 주소로 풀리는 이름은 운영자가 적은 registry일 때만 연다.
- 요청한 주소마다 열었는지, 거절한 이유(`host_not_listed`, `private_address`, `method_not_allowed`, `unreachable`), 횟수, 처음과 마지막 시각, 보낸 바이트와 받은 바이트를 기록한다(`Attempt.Connections`). 바이트는 암호화와 헤더까지 세고, 단계가 끝날 때까지 열려 있던 연결의 것도 든다.
- **설치하다가 받는 큰 파일.** 큰 파일을 받지 못해 패키지 설치가 통째로 실패하지 않게, 무엇을 받을지 환경변수로 정한다([A253](decisions/stages.md#분석-단계)).
  - Playwright, Puppeteer, Cypress, Sentry CLI는 패키지를 설치할 때 브라우저나 실행 파일을 받지 않는다. `npx playwright install chromium`처럼 브라우저를 설치하는 명령은 받는다.
  - Electron의 실행 파일과 uv의 Python은 GitHub에서 온다. 통로가 GitHub를 열면 받고, 그 밖에는 `ELECTRON_SKIP_BINARY_DOWNLOAD`와 `UV_PYTHON_DOWNLOADS=never`로 받지 않는다.
- 노드 자신의 loopback에 있는 registry는 공간 안의 `NO_PROXY`(`localhost`, `127.0.0.1`)에 걸려 닿지 않는다. 머신 이름이나 LAN 주소로 적는다.

### 못 여는 이유

`space.Probe`가 빈 공간을 열고 명령 하나를 돌려 확인한다. 이 노드에서는 실행이 필요한 단계가 아래 코드와 함께 못 함으로 남는다.

| 코드 | 뜻 |
|---|---|
| `space_unsupported_os` | Linux가 아니다 |
| `space_namespace_denied` | 커널이 이 계정의 user namespace를 거절했다 |
| `space_mount_denied` | namespace 안의 마운트나 `pivot_root`를 거절했다 |
| `space_proc_denied` | 새 `/proc`을 마운트하지 못했다 |
| `space_init_failed` | 그 밖의 준비가 실패했다. 실패한 동작이 함께 남는다 |

## 명령 도구

코드: [`internal/worker/stagetools`](../internal/worker/stagetools). 한 단계의 모델 세션이 받는 도구 서버다. 워커가 `127.0.0.1`의 새 포트에 열고 OpenCode에 주소와 일회용 token을 준다. 모델은 `codeye_`가 앞에 붙은 이름으로 부른다. 이름은 [분석 지침](../prompts/guide/common.md)의 도구 표와 같다. 도구는 묶음(`Toolset`)으로 더한다. 읽기 묶음과 명령 묶음이 있고, [기록 도구](#기록-도구)는 단계 실행이 자기 묶음으로 더한다.

| 도구 | 하는 일 |
|---|---|
| `list_files`, `read_file`, `search` | 스냅샷을 읽는다. 작업 사본이 아니다. [읽어도 되는 파일](REVIEW.md#모델-입력의-비밀값-선별)만 [비밀값이 든 줄을 가려](REVIEW.md#가린-줄) 주고, 읽을 수 없는 파일은 이유별 수로 알린다 |
| `run(command, purpose)` | 셸 명령 하나를 `/work`에서 돌린다. 2분 안에 끝나지 않으면 번호를 돌려주고 계속 돈다 |
| `output(id, wait_seconds)` | 마지막으로 읽은 곳부터 이어 읽는다. 끝나기를 110초까지 기다린다 |
| `stop(id)` | 명령과 그것이 띄운 모든 프로세스를 끝낸다 |
| `app_start(command, ready_url)` | 계속 도는 앱을 띄우고 준비 주소가 답할 때까지 90초 기다린다 |
| `database_start()` | 배포팩의 PostgreSQL로 DB를 띄우고 주소와 비었는지를 준다. 앱 실행·QA의 뒤 대화에서는 앞 대화의 자료가 들어 있고, 그 밖에는 비어 있다. 배포팩에 PostgreSQL이 있을 때만 있다 |
| `browser(action, ...)` | 앱을 브라우저로 한 동작씩 쓴다. 노드에 [브라우저](OPERATIONS.md#앱-화면-시험의-브라우저)가 있을 때만 있다 |
| `load(url, ...)` | 앱에 요청을 여러 개 보내고 잰다 |
| `write_file(path, content)` | 작업 사본에 새 파일을 만들거나 이 분석이 만든 파일을 바꾼다. 프로젝트의 원래 파일, `.git`, 사본 밖은 거절한다 |

### 번호와 기록

- 명령, 앱, DB, 브라우저의 동작, 부하는 attempt 전체에서 이어지는 번호(`C1`, `C2`, …)를 받는다. 단계의 결과는 이 번호를 근거로 댄다.
- 기록(`space.Command`)에는 단계, 종류, 목적, 명령, 상태, 시작과 끝 시각, 종료 코드나 신호, 출력 파일의 이름·크기·SHA-256, 저장한 화면의 파일 이름이 있다. 도구 호출 기록(`stagetools.CallRecord`)에는 도구 이름, 시각, 인자와 답의 크기, 거절 코드가 있다. 인자는 2 KiB 이하이고 인증값 모양이 없을 때만 남긴다.
- 상태는 `running`, `exited`(스스로 끝남), `stopped`(중지함), `space_ended`(단계가 끝날 때까지 돌고 있었음), `not_started`(하지 못함) 가운데 하나다.
- 명령마다 새 셸이 뜬다. 명령이 끝난 뒤에도 도는 자식이 있으면 수를 알리고 `stop`으로 끝내게 한다.

### 명령의 출력과 상한

- 파일에는 앞에서부터 32 MiB까지 남기고 넘은 양을 적는다. 모델은 공간 안의 `/run/codeye/commands/번호.log`에서 전체를 다시 읽을 수 있다.
- 한 번의 답에는 14,000바이트까지 싣는다. 넘으면 앞 3분의 1과 뒤 3분의 2를 남기고 가운데를 얼마나 뺐는지 적는다. 잘린 출력은 명령의 실패가 아니다.
- 가림은 [보안](SECURITY.md#격리-공간의-경계)에 있다.

| 값 | 상한 |
|---|---|
| 명령 한 줄 | 64 KiB. 더 길면 파일로 쓰고 실행한다 |
| 한 공간에서 함께 도는 명령 | 64개 |
| `read_file`과 `search`가 여는 파일 | 8 MiB([A258](decisions/stages.md#분석-단계)). 더 크면 `file_too_large`로 답한다 |
| `read_file`의 답 하나 | 1,500줄이나 40 KiB. 남은 줄이 있으면 이어 읽을 줄 번호를 준다 |
| `search`의 답 하나 | 200줄이나 40 KiB, 찾는 시간 25초. 512 KiB가 넘는 파일은 다른 파일을 모두 본 뒤에 찾는다 |
| `write_file`의 파일 | 1 MiB |
| 부하 | 동시 64개, 60초, 요청 200,000개. 기본은 1개, 10초 |

어느 도구든 2분 안팎에 답한다. OpenCode의 도구 응답 제한(2.x 기본 12시간)보다 훨씬 짧다.

### 브라우저의 동작

`open`, `look`, `click`, `type`, `select`, `press`, `screenshot`, `errors`, `back`, `reload`, `resize`, `reset`이 있다. 플랫폼이 디버깅 파이프로 Chromium을 직접 다루며 다른 프로그램을 설치하지 않는다.

- 동작마다 화면의 주소·제목·글, 번호를 붙인 누를 수 있는 것의 목록(값, 선택지, 비활성, 입력 검사의 결과), 그 동작 뒤에 나온 콘솔 오류·스크립트 오류·실패한 요청·대화상자를 돌려준다. `errors`는 세션을 연 뒤의 오류 전부를 보인다.
- 번호는 그 화면의 목록에서만 뜻이 있다. 없는 번호를 누르면 `not_started`와 새 목록이 온다.
- `click`의 `times`는 쉬지 않고 여러 번 누른다. 저장 단추를 두 번 누르는 시험에 쓴다.
- `screenshot`은 출력 폴더에 PNG로 남기고, 저장한 이름과 그 화면의 글과 목록, 그림을 모델에게 돌려준다. 같은 이름이 있으면 번호를 붙인다. 답은 이 대화에서 더 볼 수 있는 그림의 수를 알린다. [상한](#단계의-상한)을 넘으면 그림만 빠진다.
- `resize`는 창의 폭을 바꾼다. 기본은 1280×900이다. 화면이 창보다 넓으면 옆으로 밀린다고 알리고, 좁은 창에서 viewport 태그가 없으면 그것도 알린다.
- `reset`은 쿠키와 저장소가 없는 새 세션을 연다. 공간 안의 앱(`127.0.0.1`, `localhost`)과 `file:///work/` 아래만 연다.
- 브라우저가 뜨기를 60초까지 기다린다. 뜬 뒤에 답하지 않는 화면은 20초 뒤에 멈췄다고 적는다. 끝난 브라우저는 다음 동작이 다시 띄우고 그 사실을 알린다.
- `iframe`의 내용은 글과 목록에 나오지 않는다. 화면 그림에는 보인다.

### 부하의 결과

`load`는 `requests`, `failures`(답이 없거나 5xx), `by_status`, `requests_per_second`, `p50_ms`, `p95_ms`, `p99_ms`, `max_ms`를 JSON으로 낸다. 시간은 답을 받은 요청의 것이다. 보고서의 수는 이 출력에서만 온다.

### 거절 코드

| 코드 | 언제 |
|---|---|
| `invalid_arguments` | 인자가 빠졌거나 모양이 다르다. 고칠 것을 함께 적는다 |
| `invalid_command` | 명령이 비었거나 너무 길다 |
| `unknown_command` | 그런 번호가 없거나 앞 단계에서 끝난 명령이다 |
| `too_many_commands` | 함께 도는 명령이 상한에 닿았다 |
| `not_started` | 공간이 그 일을 시작하지 못했다 |
| `not_the_app` | 주소가 공간 안의 앱이 아니다 |
| `invalid_path`, `file_of_the_project`, `content_too_large` | `write_file`이 쓰지 않는 경로와 내용 |
| `invalid_action`, `no_browser`, `no_database` | 브라우저 동작이 틀렸거나 노드에 없다 |
| `space_ended` | 단계의 공간이 끝났다 |
| `unknown_tool`, `tool_failed` | 그런 도구가 없거나 공간이 답하지 못했다 |

## 노드 에이전트

코드: [`internal/agent`](../internal/agent)(agent, client, journal, supervisor, reconcile, scaler, spawn), [`internal/agent/procid`](../internal/agent/procid), [`internal/workerproto`](../internal/workerproto), [`internal/worker/run`](../internal/worker/run), [`cmd/codeye/node.go`](../cmd/codeye/node.go). 노드 패키지는 저장 계층·pgx·HTTP 서버 패키지에 의존하지 않는다.

### 명령

```text
codeye agent --controller URL --state-dir DIR [--name NAME] [--enroll-token-file PATH]
             [--source-root ID=/abs/path ...] [--git /abs/git --git-host HOST ...]
             [--workers N | --autoscale [--max-workers N]] [--analyzer-slots N] [--toolchain-path PATH]
             [--go /abs/go] [--go-mod-cache /abs/dir] [--<tool> /abs/path ...] [--node /abs/node]
             [--python-both-type-checkers] [--browser /abs/chrome] [--repo-code-source-root ID ...]
             [--dependency-fetch [--dependency-cache-dir DIR] [--dependency-timeout 10m]
              [--dependency-total-timeout 20m] [--dependency-max-bytes N]
              [--go-proxy LIST] [--go-sumdb NAME] [--go-private PATTERNS]
              [--go-noproxy PATTERNS] [--go-nosumdb PATTERNS] [--npm-registry URL]
              [--npm /abs/npm-cli.js] [--pnpm /abs/pnpm.cjs] [--yarn /abs/yarn.js]
              [--python /abs/python3] [--uv /abs/uv] [--pip-index-url URL]
              [--maven-repository-url URL]]
             [--opencode /abs/opencode --model PROVIDER/MODEL
              [--model-config-file PATH] [--model-credential-file PATH] [--model-effort LEVEL]
              [--opencode-login managed|store|home] [--opencode-data-dir PATH]]
             [--model-timeout 600s] [--model-source-root ID ...]
             [--go-build-cache=false] [--go-build-cache-max-bytes N]
             [--storage-quota AREA=BYTES ...] [--storage-log-dir DIR]
             [--retention-mode report|apply|off] [--retention-every 24h] [--retention-older-than 720h]
             [--offline] [--ca-bundle PATH] [--git-credential-file PATH] [--protected-dir DIR ...]
codeye worker      # agent가 실행한다. 옵션 없음.
```

| 옵션 | 규칙 |
|---|---|
| `--controller` | https이거나 loopback 주소의 http만 허용한다. 프록시 환경변수를 쓰지 않고 redirect를 따르지 않는다. |
| `--state-dir` | 필수. 상대 경로는 절대 경로로 바꾼다. |
| `--enroll-token-file` | 첫 실행에 필요하다. 토큰 파일은 읽기만 하고 로그에 남기지 않는다. |
| `--source-root ID=/abs/path` | 반복 가능. 이 노드가 접근할 승인 source root. |
| `--git`, `--git-host` | 둘 다 있을 때만 Git 소스 능력을 알린다. |
| `--workers N` | 고정 워커 수(기본 1). `--autoscale`과 함께 쓸 수 없다. |
| `--autoscale`, `--max-workers N` | 워커 0개로 시작해 controller 명령을 따른다. 로컬 상한은 1~16, 기본 2. `--max-workers`는 `--autoscale`에서만 쓴다. |
| `--analyzer-slots N` | attempt 하나가 함께 실행하는 읽기 전용 분석기의 슬롯 수(1~64). 주지 않으면 에이전트가 쓸 수 있는 CPU 수(Go의 `GOMAXPROCS`: 컨테이너의 CPU 할당량과 운영자가 준 `GOMAXPROCS`를 따른다) ÷ 워커 수(고정 모드는 `--workers`, 자동 모드는 `--max-workers`)이고 1~4로 자른다. 1이면 모든 작업을 하나씩 실행한다. 범위 밖이면 사용 오류다. Hello `analyzer_slots`로 워커에 간다([분석기 동시 실행](#분석기-동시-실행)). |
| `--go-build-cache=false`, `--go-build-cache-max-bytes N` | 프로젝트별 [Go 빌드 캐시](analyzers/go.md#go-빌드-캐시)를 끄거나(기본 켬) 모든 프로젝트 캐시 합의 상한을 정한다(기본 10 GiB, 음수는 사용 오류. 실제 상한은 이 값과 `cache` quota의 4분의 1, quota가 없으면 쓸 수 있는 공간의 4분의 1 가운데 작은 값). 켜져 있으면 hello `go_build_cache_root`(`<state>/cache/go-build`)로 워커에 간다. 꺼져 있으면 Go 분석기 셋은 attempt scratch의 캐시 하나를 함께 쓴다. 잠금과 열린 파일에서 Windows가 다른 점은 [Go 빌드 캐시](analyzers/go.md#go-빌드-캐시)의 Windows 항목에 있다. |
| `--toolchain-path` | 워커 `PATH`(기본 `/usr/bin:/bin`). |
| `--go`, `--go-mod-cache`, `--<tool>`, `--node`, `--python-both-type-checkers` | 분석 도구와 공유 toolchain 경로. 절대 경로만 받고 PATH를 검색하거나 내려받지 않는다. 지정하지 않은 도구의 작업은 `unsupported`(`tool_not_configured`)로 끝난다([분석기](ANALYZERS.md)). |
| `--browser` | [격리 공간](#격리-공간)이 쓸 Chromium 계열 실행 파일의 절대 경로. 지정하지 않으면 워커가 [찾는다](OPERATIONS.md#앱-화면-시험의-브라우저). Hello `browser_executable`로 간다. |
| `--repo-code-source-root ID` | 그 local source root에서 저장소 코드를 실행하는 분석 작업을 허가한다. ID는 `--source-root` 매핑이 있어야 한다([분석기](ANALYZERS.md)). |
| `--dependency-fetch` 외 의존성 옵션 | 의존성 받기 운영자 스위치(기본 꺼짐)와 캐시·예산·Go 받기 설정, npm 레지스트리(`--npm-registry`)와 Python index(`--pip-index-url`), Maven 저장소(`--maven-repository-url`), 패키지 관리자 경로(`--npm`·`--pnpm`·`--yarn`·`--python`·`--uv`, JS 관리자는 `--node`도 쓴다). 패키지 관리자는 hello `dependencies.package_managers`로 간다. 스위치가 꺼져 있으면 다른 의존성 옵션은 쓰이지 않는다. 켜면 hello `dependencies`로 워커에 전달되고, run마다 프로젝트 선택 `fetch_dependencies`도 켜져 있어야 계획한다([의존성 준비](ARCHITECTURE.md#의존성-준비), [분석기](ANALYZERS.md#에이전트-플래그)). |
| `--opencode`, `--model`, `--model-config-file`, `--model-credential-file`, `--model-timeout`, `--model-source-root` | 모델 실행, OpenCode JSON·JSONC 설정과 인증 파일(경로만 받고 워커가 읽는다), 자기 상한이 없는 호출의 제한시간(기본 600초, 1초~30분), root별 모델 전송 승인([모델 설정](REVIEW.md#모델-설정)). |
| `--opencode-login managed\|store\|home`, `--opencode-data-dir ABSOLUTE_PATH` | 호출이 모델 인증정보를 얻는 길. `store`는 데이터 디렉터리(필수), `home`은 서비스 계정의 홈(`HOME`)을 쓰며 둘 다 키 파일과 함께 쓰지 않는다([OpenCode 로그인 방식](REVIEW.md#opencode-로그인-방식)). |
| `--model-effort LEVEL` | 모든 대화의 추론 effort(`agent.model.effort`와 같은 값). 주지 않으면 effort를 보내지 않는다. 틀린 값은 사용 오류다. Hello `model_effort`로 워커에 간다([모델 설정](REVIEW.md#모델-설정)). |
| `--model-relay-file`, `--model-roles`, `--model-explore`, `--model-explore-budget`, `--model-investigation-split`, `--model-investigation-perspectives`, `--model-repository-map`, `--model-review-supplements`, `--review-max-calls`, `--review-parallel`, `--review-request-bytes`, `--review-output-tokens`, `--model-review-path`, `--model-recheck-static-off`, `--opencode-copy-unused` | 더 쓰지 않는다. 한 릴리스 동안 읽고 무시하며, 시작할 때 이름을 한 줄로 알린다([A241](decisions/stages.md#분석-단계)). |
| `--storage-quota AREA=BYTES`, `--storage-log-dir` | 노드 저장 영역 상한(`snapshot`, `workspace`, `cache`, `logs`, 영역마다 한 번)([운영](OPERATIONS.md)). |
| `--retention-mode`, `--retention-every`, `--retention-older-than` | 노드의 주기적 보존 정리. 기본 `report`(지울 것을 세기만 함), 하루마다, 30일보다 오래된 snapshot·작업 사본·은퇴한 디렉터리. `apply`일 때만 지우고 `off`는 돌지 않는다. 시작 1분 뒤 첫 정리를 한다([보존 정리](OPERATIONS.md#보존-정리), A98). |
| `--offline`, `--ca-bundle` | 오프라인 모드와 더할 CA 묶음([오프라인 모드](OPERATIONS.md#오프라인-모드)). |
| `--git-credential-file` | 플랫폼 Git 인증정보 파일의 경로. 워커가 배정된 저장소 호스트의 토큰만 읽고, 값은 인자에 없다([플랫폼 GitHub 계정](GITHUB.md#플랫폼-github-계정)). |
| `--protected-dir DIR` | 반복 가능. 이 디렉터리(상태·백업 폴더)를 품거나 그 안에 있는 로컬 프로젝트 폴더는 확보 전에 거부한다(`source_holds_codeye_data`, [보안](SECURITY.md#소스와-네트워크)). |
| `--project-analysis-policy`, `--controller-sources`, `--controller-record`, `--model-instance-config`, `--advertise-without-baseline` | `codeye up`·`start`가 띄우는 같은 머신의 에이전트용이다. 프로젝트 분석 선택 적용, controller의 root·Git host 사용(`source:controller`), controller 프로세스 기록, 새 분석의 모델을 읽을 서비스 설정, 기준 분석기 없이도 일을 받기([운영](OPERATIONS.md)). |
| `--java-classpath-catalog`, `--test-*` | [Java 로컬 클래스패스](analyzers/java.md#java-로컬-클래스패스) 목록 파일과 [기존 테스트](#기존-테스트-실행) 설정. |

- 거부된 인자 값은 출력하지 않는다(자격증명이 들어 있을 수 있다).
- 등록 결과는 `<state-dir>/node.json`(0600, 디렉터리 0700)에 저장한다. 저장된 controller와 `--controller`가 다르면 요청을 보내기 전에 종료한다(exit 2). 노드 비밀값을 다른 controller에 보내지 않기 위해서다.
- `<state-dir>/agent.lock`에 배타 flock을 건다. 같은 state dir의 두 번째 agent는 journal·identity를 건드리기 전에 종료한다(exit 1).
- 로그는 stderr의 JSON 줄(`code`와 ID)이다. 비밀값·토큰을 쓰지 않는다. 상태 판단은 controller API로 하고 로그는 진단용이다.
- `SIGUSR1`(`codeye stop`)은 drain이다. 새 claim을 멈추고 실행 중 작업을 끝낸 뒤 정상 종료한다([운영](OPERATIONS.md)).

| 종료 코드 | 의미 |
|---|---|
| 0 | 정상 종료 |
| 1 | 실행 실패 또는 종료 시 정리 불확실 |
| 2 | 옵션 오류 |
| 3 | 등록 거부 |
| 4 | 노드 철회 |

### 동작 순서

등록 → journal 열기 → [재시작 복구](#재시작-복구) → journal 압축 → 워커 시작 → 노드 heartbeat(기본 5초).

- heartbeat는 관측한 워커 상태, 실제 여유 메모리(`MemAvailable`), state 파일시스템의 여유 disk, CPU 수, 능력, 명령 cursor, 정리 보고를 보낸다. 자동 모드는 `worker_scaling: controller`와 `max_workers`를, 저장 상한이 있으면 상한에 걸린 영역을 함께 보낸다. drain 중인 자동 모드 에이전트는 `worker_scaling`을 보내지 않는다(static). 그래서 controller의 증감 계획에서 빠지고 시작 명령을 받지 않는다.
- 능력:
  - `analysis:<profile>`은 준비된 워커가 `ready`에서 알린 handler에서만 만든다. handler가 없으면 claim을 보내지 않고 `no_analysis_handler`를 기록한다. drain 중에는 알리지 않는다.
  - 워커는 언어별 필수 분석기인 기준 분석기가 하나라도 쓸 수 있을 때만 `analysis:stages` handler를 알린다. `--advertise-without-baseline`이면 항상 알린다. 도구는 배정 기준이 아니다. 도구가 하나도 없는 노드는 일을 받지 않지만, 다른 언어의 도구만 있는 노드는 run을 받아 없는 도구의 작업을 `unsupported`(`tool_not_configured`)로 끝낸다. 같은 root를 맡는 노드에는 같은 도구를 둔다(A51).
  - `source:local:<id>`는 `--source-root` 매핑이 있는 root만 알린다.
  - `source:git:<host>`는 `--git`과 `--git-host`가 모두 있을 때만 알린다.
  - 능력 목록은 최대 128개다.
- claim은 마지막 heartbeat에서 `idle`로 보고한 워커 하나당 한 번만 한다. attempt가 끝나면 즉시 heartbeat를 보낸다. 워커는 자신의 `idle` 메시지를 받은 뒤에야 idle로 바뀐다.
- 한 워커의 claim은 한 번에 하나다. claim을 보낸 뒤 그 답을 처리하고 lease를 journal에 적어 설치할 때까지 그 워커에는 새 claim을 보내지 않는다. 그동안 답을 받은 heartbeat는 claim 전에 찍은 상태라 워커를 아직 `idle`로 보고하므로, 이것으로 claim을 다시 허용하면 같은 key의 replay로 같은 lease를 두 번 설치·전달하거나, 새 key로 lease를 가진 워커의 claim을 한 번 더 보낸다(controller는 이 claim을 409로 거절한다).
- 배정을 기다리는 중에 drain이나 워커 중지 명령이 와도 응답을 처리할 때까지 워커를 남긴다. 이미 배정된 작업은 한 번 끝낸다. 강제 종료 등으로 그 워커가 먼저 사라졌으면 전달하지 않고 실패와 정리 결과를 보고한다.
- 입력을 준비하는 중에 받은 취소는 같은 attempt를 실행하기 전에 적용한다. 실제로 실행한 뒤에도 작업 전달과 취소를 워커별로 순서대로 쓴다. 쓰기 차례에 이미 작업이 바뀌었다면 이전 취소를 보내지 않는다.
- 이미 lease를 가진 워커에 다른 lease가 오면 실행하지 않는다. controller는 그 워커가 lease를 가졌다고 보므로 버려 두지 않고 곧바로 `failed`(reason `worker_busy`, 정리 `confirmed`, 실행한 것이 없다)로 끝낸다. 가진 lease와 같은 attempt·epoch의 replay는 무시한다.
- claim `Idempotency-Key`는 `<worker_id>:<agent 실행 nonce>-<counter>`다. 서버가 배정을 확정한 뒤 응답만 잃을 수 있다. 통신 실패·408·429·5xx로 한 묶음의 재시도를 마쳤거나 배정 응답에 식별자가 빠졌다면 다음 idle 보고 뒤에도 같은 key로 요청한다.
- 재전송으로 받은 배정은 최초의 응답이다. 그동안 만료되거나 취소됐을 수 있다. 워커에 전달하기 전에 attempt heartbeat로 소유권과 취소 상태를 확인한다. 첫 응답도 보낸 뒤 [lease 여유](#lease와-만료)를 다 썼으면 똑같이 확인한다. 정시에 받은 첫 응답에는 왕복을 더하지 않는다.
- 갱신 결과를 모르면 같은 key로 다시 시도한다. 만료된 배정은 실행하지 않는다. 이 노드가 전달하지 않은 배정임을 확인하면 `no_process_started`로 정리를 보고한다. 갱신에서 취소를 확인하면 전달 전에 취소로 끝낸다. [A280](decisions/execution.md#노드-프로토콜)
- HTTP 요청 제한시간은 60초다. 연속 실패는 지수 backoff(최대 64초)로 재시도한다.

### 워커 프로세스

정지할 때 워커가 입력을 읽지 않아도 정리 절차로 넘어간다. 종료 메시지를 쓰는 데 3초까지 기다린 뒤 입력을 닫는다. 워커가 실제로 끝났는지 확인하는 시간과 필요할 때 프로세스 그룹을 종료하는 시간은 별도다.

워커의 프로세스를 회수해도 표준 출력을 즉시 닫지 않는다. 남은 기록을 읽고 순서대로 전달하되 다른 프로세스가 파이프를 열어 두면 워커 종료 확인 뒤 최대 3초까지만 기다린다. 표준 오류 복사에도 종료 뒤 3초의 한도가 있다. 끝난 워커가 보낸 유휴 신호로 새 작업을 받지 않는다. 이미 완료 요청을 처리하는 중이면 같은 실행에 `worker_lost`를 한 번 더 보내지 않는다. 이때는 기존 lease와 요청 재시도 한도 안에서 응답과 정리 결과를 기록한다. 완료 요청이 없으면 저널을 근거로 중단된 시도를 정리한다. 종료 시점에 배정된 시도의 마무리 기록이 빠져 있거나 워커 정리가 남아 있으면 정상 종료로 기록하지 않는다.

- argv는 `<codeye> worker`다.
- 환경은 `<state-dir>/workers/<id>/` 아래의 `HOME`·`TMPDIR`·`TMP`·`TEMP`, `LANG=C.UTF-8`, `--toolchain-path`의 `PATH`만 쓴다. 테스트 명령의 home·temp를 둘 짧은 디렉터리 `<state-dir>/t/<영숫자 4자>`는 hello의 `test_temp_root`로 준다([기존 테스트 실행](#기존-테스트-실행)). Windows는 `SystemRoot`를 더한다. 상속하는 값은 없다. 워커의 env·argv·IPC·journal에는 자격증명이 없다.
- Linux: 자체 process group(pgid = pid)으로 만들고 `PR_SET_PDEATHSIG=SIGTERM`을 건다. PDEATHSIG는 fork한 OS thread가 끝날 때 발동하므로 agent 수명 동안 유지하는 전용 locked thread에서 시작한다.
- Windows: suspended 워커를 전용 Job에 넣고 시작한다. 에이전트가 강제 종료되면 Job이 닫혀 워커와 자손이 종료된다. 재시작 뒤 이전 Job의 상태를 확인할 수 없으면 복구 상태를 유지한다.
- 시작 직후 `/proc` identity를 journal에 fsync하고 나서 `hello`를 보낸다. `hello`를 보내기 시작할 때부터 `ready`까지 최대 60초를 기다린다. 도구 버전을 확인하는 동안과 쓰기 파이프가 막힌 동안에도 같은 제한을 적용한다([A278](decisions/execution.md#소스와-실행)).
- 워커의 stdin EOF나 SIGTERM은 실행 중 attempt를 취소하고, 정리 결과를 확인한 뒤 종료하게 한다.
- 제품 빌드의 handler registry에는 실제 분석기만 있다. 시험용 fixture handler(capability `analysis:stages`)는 `-tags codeye_fixture` 빌드에만 들어가며 분석 결과가 아니다.
- 워커의 도구 버전 확인은 작업 배정 전이어서 개별 명령을 journal에 쓰지 않는다. 실행기의 명령별 제한과 워커 준비 시간 제한을 함께 적용한다. 시작에 실패하면 워커를 종료하고 비어 있는 새 디렉터리만 정리한다. [시작 사유와 시간](OPERATIONS.md#장애-대응-runbook)은 에이전트 로그에 남긴다.

### 에이전트–워커 IPC

- 프로토콜 `codeye-worker/0.1` JSONL이다. 한 줄은 1 MiB 이하다. unknown type·field는 프로토콜 오류이며 워커를 종료한다.
- 메시지 type: `hello`, `job`, `reply`, `stop_new_tasks`, `cancel`, `shutdown`, `ready`, `event`, `artifact`, `intent`, `process_started`, `process_ended`, `complete`, `idle`, `log`.
- reply 오류 코드: `stale_attempt`, `conflict`, `unavailable`, `integrity_mismatch`, `invalid`.
- intent 종류: `source_acquire_started`, `source_acquire_done`, `task_exec_started`. 취소 사유: `run_cancel_requested`, `lease_lost`, `agent_shutdown`.
- journal 성격의 메시지(`intent`, `process_started`, `process_ended`)는 읽기 goroutine에서 fsync한 뒤 바로 답한다. HTTP가 필요한 `event`, `artifact`, `complete`는 워커별 순서 큐에서 처리한다. 그래서 실행기 `OnStarted`(60초 제한)가 업로드 뒤에서 기다리지 않는다.
- 소스 확보나 명령 실행 전의 시작 기록은 60초 안에 답을 받아야 한다. 답이 늦으면 시작하지 않는다. 에이전트에 시작 기록만 남을 수 있으므로 소스는 `source_acquire_done`에 확보 실패를, 명령은 같은 순번의 `process_ended`에 프로세스 식별자가 없는 `not_started`를 남긴다. 이미 프로세스를 만든 뒤라면 실행기가 확인한 정리 결과를 쓴다.
- 소스 확보와 명령 실행을 마친 기록의 응답은 일시 정지된 에이전트가 돌아올 시간을 더해 기본 240초까지 기다린다. 기본 응답 한도 60초에 실행 권한의 유효 기간 180초를 더한 값이다. 이 대기는 실행 권한을 연장하지 않는다. 늦은 완료는 거절하며 정리는 별도로 보고한다. 종료 기록에 답이 없거나 거절됐을 때, 자손 종료를 확인하지 못했을 때는 `uncertain`을 유지한다.
- 에이전트는 `event`, `artifact`, `complete`를 답을 받을 때까지 lease 길이만큼 되풀이해 보낸다. lease를 잃은 뒤에는 처음 여섯 번만 보낸다. 요청은 모두 멱등이다([A270](decisions/operations.md#여러-노드와-운영-수용)).
- snapshot 위치는 IPC 전용 필드로 agent 비공개 cache(`snapshots.jsonl`)에만 기록하고 서버에는 보내지 않는다.

### 산출물 수용

워커가 보낸 경로는 다음을 모두 만족해야 받는다.

- 절대 경로이고, 마지막 요소가 symlink가 아니고(`O_NOFOLLOW`), 일반 파일이다.
- 해당 워커 scratch 또는 snapshot data root 안이다.
- 64 MiB 이하다.

업로드하는 bytes로 hash를 다시 계산하고, 워커가 보고한 hash·크기와 다르면 거부한다. 그래서 도구가 만든 symlink로 `node.json`을 올릴 수 없다.

### 워커의 attempt 순서

1. intent `source_acquire_started`.
2. 소스 확보, 또는 고정 snapshot이면 `Load`+`CloneWorkspace`.
   - 고정 snapshot은 다시 가져오지 않는다.
   - 보유하지 않으면 `snapshot_unavailable`이다.
   - PR 실행은 확보할 때 merge base부터 head까지의 변경을 계산해 스냅샷 옆 `change-context.json`에 두고, 고정 snapshot의 재시도는 그 파일을 읽는다.
   - 계산은 자기 제한시간과 크기 한도를 따로 갖고, 한도에 걸린 Git 단계는 프로세스 그룹 정리를 확인한 뒤 변경 내용 없음(`time_budget`·`history_too_large`)으로 끝나 스냅샷 취득을 실패시키지 않는다.
   - 정리를 확인하지 못하면(Linux가 아닌 OS 포함) 다른 Git 명령처럼 `recovery_required`다([PR 변경 내용](REVIEW.md#pr-변경-내용)).
   - 그 뒤 bare 저장소를 지우기 전에 줄을 지운 파일의 merge base 쪽 내용을 노드의 gitleaks로 검사해 스냅샷 옆 `change-base-scan.json`에 둔다(A116).
   - 이 검사도 자기 제한시간(기본 1분)과 크기 한도를 갖고, 넘거나 gitleaks가 없으면 그 파일을 검사하지 않은 것으로 적고 취득은 끝난다.
   - gitleaks는 실행기로 돌고 취득 intent가 감싸며, 제한시간에 걸린 프로세스의 정리를 확인하지 못하면 취득이 `recovery_required`다.
3. intent done → `inputs_identified` 이벤트 → `source_manifest` artifact → `snapshot_fixed` 이벤트. `inputs_identified`는 소스 내용과 분석 환경의 digest를 보낸다. controller가 `skip`으로 답해 생략하면 방금 만든 스냅샷 사본을 지우고 `skipped`(reason `inputs_unchanged`)로 완료한다([입력이 같은 예약 실행의 생략](#입력이-같은-예약-실행의-생략)).
4. 저장소 설정 파일(`.codeye.yml`, A114)을 읽는다.
   - 브랜치·로컬 run은 스냅샷 루트의 파일, PR run은 확보할 때 base 커밋에서 Git argv로 읽어 스냅샷 옆 `base-settings.json`에 둔 파일이다(고정 snapshot의 재시도는 그 파일을 다시 읽는다).
   - 프로젝트 스위치(`ignore_repository_settings`)가 켜졌거나 파일이 없거나 거절되면 작업은 그대로다.
   - 적용할 항목이 있으면 `include`와 요청 범위의 교집합이 작업 범위가 되고(비밀정보 분석기는 요청 범위 그대로), 제외·끈 규칙은 정적 분석 단계의 입력과 보고서 생성기의 분류에 쓰인다.
   - 기록은 result manifest의 `repository_settings`에 남는다. 계획한 뒤에 `exclude`가 통째로 뺀 모듈의 언어와 경로(`excluded_modules`)를 더한다. 작업에 `excluded_modules: true`가 있을 때만 적으며, 이전 controller는 이 표지를 싣지 않는다([A219](decisions/stages.md#분석-단계)).
   - 작업에 `tool_settings: true`가 있으면 저장소의 도구 설정 파일(ruff·clippy·gitleaks·타입 검사기 등)을 실행하지 않고 자료로 읽어 result manifest의 `tool_settings`에 싣는다([저장소 설정 기록](ANALYZERS.md#저장소-설정-기록)). 보고서의 표시 등급에만 쓰인다.
   - `tool_options: true`도 있으면 그 기록이 옵션 판(`edition: 2`)이고 mypy 관찰에 `extra_option`이 실릴 수 있다([A177](decisions/reports.md#보고서)). 에이전트는 `tool_settings`와 함께일 때만 이 표지를 넘긴다. 이전 controller는 이 표지를 싣지 않아 이전 기록을 받는다.
   - 설정 파일은 소스 내용 digest에, 스위치는 분석 환경 digest의 작업 필드에 들어 생략 판단에 반영된다.
5. `Plan` → `task_created` × n → `run_advance running`.
6. task마다 `running` → handler 실행 → 작업 사본을 스냅샷 내용으로 되돌림 → stdout·stderr·artifact 업로드 → 종료 상태.
   - 읽기 전용 분석기가 이어진 구간은 함께 실행하고 구간이 끝난 뒤 한 번 되돌린다([분석기 동시 실행](#분석기-동시-실행)).
   - 되돌리기는 바뀐 manifest 파일을 스냅샷에서 다시 쓰고 manifest에 없는 항목(숨김 이름·`node_modules`·`vendor`·`testdata` 제외)을 지운다.
   - 바꾼 것이 있으면 그 task에 `workspace_restored_after_task`·`workspace_leftovers_removed`를 남긴다.
   - 공유 구간 뒤에는 구간에서 실행한 task 모두에 `workspace_changed_in_shared_span`을 남긴다.
   - 되돌리지 못하면 `workspace_restore_failed`를 남긴다([분석기](ANALYZERS.md#실행-규칙)).
7. 취소·lease 상실이 없을 때만 `run_advance finalizing` → `result_manifest` artifact → `complete`.

### 저장소 설정 파일 해석과 적용

워커가 attempt 순서 4에서 읽는 `.codeye.yml`의 해석과 적용 규칙이다. 사용자 안내는 [사용 안내서](GUIDE.md#저장소-설정-파일codeyeyml), 보고서에 남는 기록은 [저장소 설정](REPORT.md#저장소-설정)에 있다. 결정 기록은 A114다. 코드: [`internal/reposettings`](../internal/reposettings).

- **읽는 파일.** 저장소 루트의 `.codeye.yml` 하나다. 하위 디렉터리·submodule 안의 같은 이름은 읽지 않고 보고서에 `ignored_files`로 남긴다. 키는 `version`(필수, 하나뿐인 판 `"1"`), `exclude`, `include`, `disable_rules`다. 모르는 키는 따르지 않고 `rejected`에 `unknown_key`로 남긴다. 도구 경로·명령·인자, 모델·effort·예산, 제한시간, 노드·풀, 네트워크·의존성 원천, 비밀정보 분석, 보고서 형식, 심각도 바꾸기, 경로별 규칙, 다른 파일 포함, 환경변수 치환을 정하는 키는 없다.
- **YAML 부분집합.** 직접 해석한다.
  - 블록 매핑·블록 목록·일반/따옴표 스칼라·주석·빈 목록 `[]`만 받는다.
  - anchor·alias, tag, merge key, 여러 문서(`---`·`...`), flow 매핑, 블록 스칼라(`|`·`>`), 탭 들여쓰기, 큰따옴표의 `\"`·`\\` 밖 escape는 파일 전체를 `unsupported_syntax`로 거절한다.
  - 파일 64 KiB와 스칼라 256바이트를 넘으면 `too_large`
  - 깊이 4는 `too_deep`
  - 노드 1,000개는 `too_many_entries`
  - UTF-8이 아니거나 NUL이 있으면 `not_utf8`이다.
  - 그 밖의 파일 전체 거절 사유는 `syntax_error`, `duplicate_key`, `not_a_mapping`, `version_missing`, `unsupported_version`, `not_regular_file`, `unreadable`이다.
- **패턴.** `exclude` 항목은 저장소 루트 기준 `/` 경로다.
  - 특별한 것은 셋뿐이다. `*`는 한 구성 요소 안, `?`는 한 글자, 구성 요소 전체의 `**`는 0개 이상의 구성 요소다.
  - 문자 집합, 중괄호, `!` 부정, 역슬래시, 정규식은 없다.
  - 절대 경로, `.`·`..` 구성 요소, 빈 구성 요소, 제어 문자는 그 항목만 거절한다.
  - 끝의 `/`는 디렉터리만 뜻한다.
  - 패턴이 경로 자체나 그 조상 디렉터리에 맞으면 제외다(`gen`과 `gen/`은 `gen/` 아래 모두).
  - 패턴은 늘 루트에 고정되므로 어느 깊이든 맞추려면 `**/`를 쓴다.
  - 설정 파일 자신은 어떤 패턴으로도 제외되지 않는다.
- **패턴의 비용 한도.** 사용자 저장소가 controller CPU를 오래 쓰지 못하게 한다.
  - 패턴은 100개, 구성 요소 16개, `**` 4개까지다.
  - 와일드카드가 든 구성 요소는 63글자·`*` 8개까지이고 비트 병렬 자동기계로 구성 요소를 한 번 읽어 맞추므로 되돌아가기가 없다.
  - 한 패턴의 비용은 `**`마다, 와일드카드 구성 요소마다, `**` 뒤의 구성 요소마다 1이고(`**/*_test.go`는 3, `gen/**`는 1, `docs/`는 0), 받아들인 패턴의 비용 합은 64까지다.
  - 넘는 패턴은 그 항목만 `pattern_budget_exceeded`로 거절한다.
  - 그래서 경로 하나를 맞추는 일은 경로 길이의 고정 배수를 넘지 않고(시험이 일의 양을 센다), 워커와 생성기는 경로마다 결과를 기억해 한 run·한 보고서 생성에서 경로를 한 번만 맞춘다.
  - 16MiB인 스냅샷 manifest의 최악은 생성기 한 번에 수 초다.
- **`include`.** glob이 아닌 경로 목록(run 범위 `paths`와 같은 검사, 100개)이다. run 범위와 겹치는 부분으로 실제 범위를 좁힌다(요청이 `full`이면 `include`가, `paths`면 겹치는 경로가 범위다). 겹치는 것이 없으면 적용하지 않고 `include_outside_run_scope`로 거절한다. 사람이 고른 범위가 저장소 파일보다 앞선다. 이 범위는 run 범위 `paths`와 같은 길로 탐색·의존성 받기·기존 테스트·분석기 계획·분석 단계에 간다.
- **`exclude`와 `disable_rules`는 분류다.** 도구는 설정이 없을 때와 같은 입력으로 실행한다(패키지 단위 도구는 제외 파일이 있어야 타입 검사를 한다). 보고서 생성기가 제외 경로의 관찰과 꺼진 규칙의 관찰, 그 관찰만으로 된 도구 발견을 빼고 항목마다 수를 센다. 입력 쪽에서 걸러 낼 수 없어 출력 쪽에서 거른다. 정적 분석 단계도 제외 경로의 관찰과 꺼진 규칙의 관찰을 받지 않는다. 단계가 받는 문서 목록과 PR의 바뀐 파일 목록에도 제외 경로의 파일이 없다. 모델의 읽기 도구는 제외 경로의 파일을 막지 않는다. 분석기 계획·의존성 받기·저장소 코드 실행 판단은 전체 manifest를 그대로 본다.
- **비밀정보는 설정 밖이다.** 비밀정보 분석기는 요청한 run 범위 전체를 읽고(`include`도 적용하지 않는다) 그 관찰은 제외 경로에 있어도 걸러지지 않는다. 그 규칙은 끌 수 없다(`secrets_not_disableable`). 비밀정보 결과로 모델 입력에서 뺀 파일은 설정과 관계없이 빠진다.
- **PR 실행.** head 스냅샷이 아니라 고정한 base 커밋의 파일을 쓴다. 읽는 것은 base 커밋의 그 한 파일뿐이다(위 attempt 순서 4). base에 파일이 없으면 설정 없음이고, base를 읽지 못하면 head를 믿지 않고 설정 없이 분석하며 `repository_settings_unavailable`을 남긴다. head의 파일이 base와 다르면 보고서가 그 사실과 두 digest를 보이고 바뀐 설정 파일은 다른 변경 파일처럼 분석한다.
- **우선순위.** 프로젝트 스위치(`analysis.ignore_repository_settings`) → run 요청 범위 → 파일이다. 파일은 스위치와 요청을 넓히지 못한다. 스위치는 켤 때만 작업 필드로 실리므로 꺼진 값은 JSON에 없어 기존 digest가 바뀌지 않는다.
- **생략 판단과의 관계.** 브랜치·로컬 run의 설정 파일은 스냅샷 파일이라 소스 내용 digest에 들고, 해석 규칙은 워커 실행 파일 digest에, 프로젝트 스위치와 controller의 표지(`repository_settings`)는 작업 필드로 분석 환경 digest에 든다. PR run은 생략하지 않는다. 한계 `repository_settings_excluded_files`·`repository_settings_rules_disabled`·`repository_settings_rejected`는 같은 소스에서 되풀이되므로 기준 보고서에 있어도 되고 `repository_settings_unavailable`은 아니다.
- **적용할 것이 없을 때.** 파일이 없거나, 프로젝트가 무시하거나, 거절되거나, 적용할 항목이 하나도 없으면 작업에 설정을 싣지 않으므로 단계의 입력은 설정이 없을 때와 같다. 단계의 지침은 설정이 뺀 것을 모델에게 말하지 않는다.

### 분석기 동시 실행

한 attempt의 task는 계획 순서대로 하나씩 실행하는 것이 기본이다. 읽기 전용 분석기만 attempt의 분석기 슬롯(`--analyzer-slots`) 안에서 함께 실행한다.

- **읽기 전용 분석기.** 분석기 서술의 `Slots`가 1 이상인 분석기 task다. 작업 사본과 스냅샷을 읽기만 하고, 쓰는 것은 자기 task scratch와 Go 분석기 셋이 함께 쓰는 [Go 빌드 캐시](analyzers/go.md#go-빌드-캐시)뿐이며, 다른 task의 결과를 읽지 않는다. 빌드 캐시는 동시 사용에 안전하고 결과의 입력이 아니다(A105). 의존성 기록(`deps.*`)과 compile DB는 앞선 task가 만든 것을 읽으므로 이 구간보다 앞에 끝나 있다. 어떤 분석기가 이 등급인지는 [분석기 동시 실행 등급](ANALYZERS.md#동시-실행-등급)에 있다.
- **혼자 실행하는 task.** 그 밖의 모든 task(환경·문서 탐색, 의존성 받기, compile DB 생성, 기존 테스트, 단계의 대화, `Slots`가 0인 분석기, 저장소 코드를 실행하는 분석기 task)는 계획 위치에서 혼자 실행한다. 앞의 모든 task가 끝난 뒤 시작하고, 끝나기 전에는 뒤의 task가 시작하지 않는다. 순차 실행과 같다.
- **공유 구간.** 계획에서 읽기 전용 task가 이어진 구간이다. 구간 안의 task는 계획 순서로 시작한다. 실행 중인 task의 슬롯 합과 자기 슬롯이 attempt의 슬롯 수를 넘지 않을 때 시작하고, 슬롯이 슬롯 수보다 큰 task는 혼자 실행한다. 슬롯 수가 1이면 구간을 만들지 않는다.
- **결과는 순차 실행과 같다.** task마다 자기 실행·산출물·상태·사유를 따로 기록하고, result manifest의 task 순서는 계획 순서다. 보고서는 완료 순서를 쓰지 않는다(산출물은 역할과 ID, task는 manifest 순서). 실행 시각만 다르다.
- **실패와 시간 초과.** 한 task의 실패·시간 초과·미지원은 그 task의 상태일 뿐 형제 task를 멈추지 않는다(순차 실행과 같다). 제한시간은 실행마다 벽시계 시간이므로 함께 도는 도구 때문에 느려진 도구가 제한시간에 걸릴 수 있다. 그때는 숨지 않고 그 task가 `timed_out`이다. 제한 안에서 시간에 따라 결과가 조용히 달라지는 분석기(규칙별 제한시간에 걸린 규칙을 버리는 Opengrep)는 혼자 실행한다.
- **작업 사본 되돌리기.** 혼자 실행한 task 뒤에는 매번 되돌린다.
  - 공유 구간에서는 구간의 task가 모두 끝난 뒤 한 번 되돌린다.
  - 형제가 읽고 있는 파일을 지우거나 다시 쓰지 않기 위해서다.
  - 읽기 전용 task는 되돌릴 것을 남기지 않는다.
  - 그래도 바뀐 것이 있으면(분석기 등급이 틀렸다) 구간에서 실행한 모든 task에 `workspace_changed_in_shared_span`이 붙는다.
  - 혼자 실행한 task의 `workspace_restored_after_task`·`workspace_leftovers_removed`와 다른 코드라서 보고서에서 "이 task가 바꿨다"와 "같은 구간의 어느 task가 바꿨다"를 가를 수 있다.
  - 워커 로그에는 `shared_span_changed_workspace`와 되돌린 파일·지운 항목 수가 남는다.
  - 어느 task가 바꿨는지는 가리지 못한다.
  - 구간 뒤의 task는 되돌린 사본을 읽는다.
  - 되돌리기가 실패하면 변경으로 기록하지 않는다.
  - 구간의 task 모두에 `workspace_restore_failed`가 붙고 워커 로그에는 `shared_span_restore_failed`가 남는다.
  - 혼자 실행한 task 뒤의 실패와 같다.
  - 사본은 남은 그대로이고 뒤 task마다 자기 drift 검사가 남은 차이를 본다.
- **취소·lease 상실.** 취소나 lease 상실이 오면 아직 시작하지 않은 task는 시작하지 않고, 실행 중인 task는 각자의 실행이 취소되어 process group 정리를 확인한다. 확인하지 못하면 cleanup `uncertain`이고 run은 `recovery_required`다. lease 갱신은 에이전트가 하므로 task 수와 관계없다.
- **상한.** 한 노드가 함께 실행하는 분석기 슬롯은 많아야 워커 수 × `--analyzer-slots`다. 기본값은 이 곱이 에이전트가 쓸 수 있는 CPU 수(`GOMAXPROCS`, 컨테이너 할당량 포함)를 넘지 않게 정한다(1~4). 슬롯은 대략 도구가 바쁘게 쓰는 코어 수이고 메모리를 세지 않는다. 메모리가 작은 노드는 값을 낮춘다. 상한은 에이전트 설정이고 프로세스 전역 상태가 아니므로 노드를 늘려도 노드마다 따로 정해진다.
- **측정.** `TestAnalyzerSlotsTimingOnRealTools`(TC-443)로 이 저장소의 Go·TS·Python 소스와 C 표본(분석기 task 25개, 모델 없음)을 실제 도구로 순차와 슬롯 3·4로 번갈아 다섯 번씩 실행했다. 12 논리 CPU에 다른 작업이 함께 돌던 머신이고 load average는 2.9에서 18.8이었다.
  - 순차 135.8·156.8·142.1·139.3·138.5초, 슬롯 3 106.7·128.3·107.7·103.5·104.0초, 슬롯 4 98.6·108.2·103.7·102.8·101.1초였다.
  - 중앙값은 139.3·106.7·102.8초로 약 23%·26% 줄었다.
  - `web` 모듈만 둔 표본은 순차 18.9~20.4초, 슬롯 4 10.5~12.6초였다.
- **동일성 확인.** 측정 시험은 모든 실행의 보고서와 관측 envelope을 첫 순차 실행과 비교한다.
  - 비교에서 빼는 값은 두 순차 실행 사이에서도 달라지는 값뿐이다.
  - 보고서에서는 식별자, 시각, 시간, 산출물 digest와 크기, `input_digest`를 뺀다.
  - gitleaks stream 안의 위치(`byte_start`·`byte_end`·`record_index`·`stream_index`)도 뺀다. gitleaks는 발견을 출력하는 순서가 실행마다 다르다.
  - envelope에서는 snapshot manifest digest를 뺀다.
  - 모든 stream의 `total_bytes`도 뺀다. 가리기 전 크기라 임시 경로 길이를 센다. 저장한 바이트와 digest는 그대로 비교한다.
  - 시간을 찍는 gitleaks·jscpd·pyright만 stream digest와 저장 크기를 뺀다.
  - 도구 오류는 순서까지 비교한다.
  - 위 측정의 열다섯 번 실행과 `web` 표본의 열 번 실행이 이 비교를 모두 통과했다. 타입 검사 ESLint의 raw stdout도 바이트까지 같았다.
- **타입 검사 ESLint의 진단 순서.** 타입 검사 ESLint의 도구 오류가 붙는 위치와 순서는 관리 규칙이 경로 순서로 정한다.
  - ESLint 10(동시 실행 옵션 기본 `off`)은 모든 파일을 비동기로 읽고 읽기가 끝난 순서로 검사한다(`lintFilesWithoutMultithreading`의 `Promise.all`). 그래서 검사 순서가 I/O 시각을 따른다.
  - program 진단을 그 program에서 처음 검사한 파일에 붙이면 raw stdout과 도구 오류 순서가 이 순서를 따라 실행마다 달라진다.
  - TypeScript 검사기도 `react/jsx-runtime`이 없다는 TS2875 같은 오류를 처음 검사한 파일에 한 번만 붙이므로 같은 순서를 따른다.
  - 부하가 높을수록 순서가 흔들릴 뿐 슬롯이 원인은 아니다.
  - 그래서 관리 규칙 `codeye/program-diagnostics`는 program을 처음 만났을 때, 다른 규칙이 검사기에 묻기 전에, 검사할 파일을 경로 순서로 모두 검사해 파일별 공백 진단을 기록한다.
  - program 진단은 경로 순서로 처음이면서 program에 있고 구문 오류가 없는 파일에 붙인다([분석기](ANALYZERS.md#실행-규칙)).
  - 도구 오류의 내용과 수는 그대로이고 붙는 위치와 순서만 정해진다. 보고서에는 도구 오류의 수만 들어간다.
- **이득이 작은 이유.** 순차 시간의 약 6할이 Go 셋(Staticcheck 35~40초, errcheck 26~34초, go vet 18~19초)이다. 셋 모두 각자 빈 빌드 캐시에서 같은 패키지를 타입 검사하고 이미 여러 코어를 쓴다(슬롯 2). 슬롯 3에서는 Go task가 하나씩만 돌고, 슬롯 4에서 둘이 겹치면 서로 느려진다(Staticcheck 73초). 구간에서 가장 긴 task와 혼자 실행하는 task가 아래 한계다. 중복 타입 검사는 [Go 빌드 캐시](analyzers/go.md#go-빌드-캐시)가 줄인다(A105). 위 측정값은 이 캐시가 없을 때의 값이다.
- **화면.** 진행 표시는 단계별 task 수를 센다. 같은 단계의 여러 task가 함께 `running`이어도 단계는 `running`이고 끝난 수가 늘어난다.

### runner 감싸기

- 워커는 handler에게 감싼 runner를 넘긴다. 이 runner는 매 호출 전에 intent `task_exec_started`를 journal에 남긴다.
- `ProtectedRoots`에 snapshot과 승인 원본 root를 덧붙인다(덮어쓰지 않는다). `TempParent`, `TaskID`, `AttemptEpoch`, `OnStarted`를 설정한다. `TempParent`는 hello의 `test_temp_root`와 같을 때만 그대로 둔다.
- 결과는 모두 워커가 직접 기록한다. 정리 상태와 "종료했는가" 판정은 이 기록에서 나오며 handler가 주장할 수 없다.
- handler가 `succeeded`라고 해도 기록된 실행이 신호 종료·비종료·잘림·불완전·정리 불확실이면 `failed`(`handler_error`)로 낮춘다.
  - 예외는 하나다. handler가 자기 호출이 한도로 직접 끝낸 프로세스를 결과에 프로세스 식별자(PID와 시작 시각)로 적고(`TaskResult.StoppedAtLimit`) 결과 판단에 넣은 경우다. 그 실행이 `cancelled`나 `timed_out`이고, 정리가 확인됐고, stdout이 잘리거나 불완전하지 않으면 성공의 근거로 받는다. 결과 manifest의 그 실행에는 `stopped_at_limit: true`가 붙고, manifest 검증도 이 표시가 있는 실행만 성공한 작업에 허용한다.
  - controller가 작업에 `limit_stops: true`를 실을 때만 이 예외를 쓴다. 이 표지가 없는 이전 controller는 표시가 있는 manifest를 거절하므로, 그때 워커는 handler가 적은 것을 무시한다.
  - 지금 이렇게 하는 handler는 분석 단계의 대화(`stage.*`)다. 적지 않은 프로세스, 다른 방식으로 끝난 프로세스, 정리가 불확실한 프로세스는 성공을 막는다. [결정 A195](decisions/models.md#모델-연결과-호출)
- 명령 argv·dir과 stdout·stderr는 handler가 명시적으로 돌려준 실행만 게시한다. 기록됐지만 반환되지 않은 실행은 `unreported`로 상태·정리만 남긴다(모델 출력 등 비공개 내용 보호).

### attempt 결과

- outcome은 구조화 상태로만 정한다. 사용자 취소는 `cancelled`, lease 상실·agent 종료는 `failed`(reason `lease_lost`·`agent_shutdown`)다. 필수 task가 모두 성공하면 `succeeded`, 일부만 읽을 수 있는 결과가 있으면 `partial`, 그 외는 `failed`다. controller가 입력이 같다고 답한 attempt만 `skipped`(reason `inputs_unchanged`)로 끝난다.
- result manifest는 `analysis.ResultManifest`로 만든다. `Validate`와 canonical JSON을 거치고, 노드 절대 경로는 workspace 상대 경로나 `[REDACTED]`로 바꾼다.
- cleanup은 실행·확보·intent 중 하나라도 불확실하면 `uncertain`이다. agent journal에 열린 intent가 있으면 워커가 `confirmed`라고 보고해도 `uncertain`으로 덮어쓴다.
- 모듈 한도로 테스트 대상을 모두 계획하지 못한 실행은 `test.<생태계>.omitted`에 경로를 남긴다. 이 목록은 저장소 코드 실행 허가와 무관하게 기록한다. 실행을 확인한 테스트가 없으면 `not_run`, 실행한 테스트가 모두 통과해도 누락된 모듈이 있으면 `partial`이다. 실패한 테스트가 있으면 `failed`가 우선한다.
- 완료 사유 코드:
  - `snapshot_unavailable`
  - `source_unavailable`
  - `source_unstable`
  - `source_entries_limit_exceeded`(스냅샷 항목 수)
  - `source_bytes_limit_exceeded`(복사할 전체 바이트)
  - `source_limit_exceeded`(Git 임시 저장소 등 확보 용량)
  - `source_unsupported`
  - `snapshot_integrity_failed`
  - `analysis_unsupported`
  - `lease_lost`
  - `agent_shutdown`
  - `worker_lost`
  - `worker_busy`(이미 lease를 가진 워커에 온 lease)
  - `cancelled`
  - `handler_error`
  - `artifact_upload_failed`
  - `dependency_failed`
  - `actor_revoked` 등
  - 형식은 `^[a-z][a-z0-9_]{0,63}$`다.

### lease watchdog

- 마지막 갱신 성공 시점(요청 전송 시각, monotonic)부터 lease − margin(기본 180 − 10초)이 지나면 `stop_new_tasks`와 `cancel{lease_lost}`를 보낸다. 409 `STALE_ATTEMPT`를 받아도 같다. 노드 wall clock은 믿지 않는다.
- 워커의 `complete`는 항상 보낸다. agent의 판단이 서버 lease보다 먼저 오므로 서버가 아직 받으면 `failed/lease_lost`로 끝난다. 409이면 실제 정리 결과를 heartbeat `cleanup_reports`로 보낸다.
- 정리 보고는 수락되거나 최종 거부(`not_found`, `stale_attempt`, `invalid`, `uncertain_not_applied`)될 때까지 남긴다. `conflict`·`unavailable`(sweep 전이라 attempt가 아직 leased)은 heartbeat마다 최대 15분 다시 보낸다.
- attempt heartbeat 응답의 `cancel_requested=true`와 `cancel_attempt` 명령은 사용자 취소로 전달한다.

### 취소

취소는 desired state다. controller가 `cancel_requested`를 저장하고, 노드 heartbeat가 `cancel_attempt` 명령을 만든다. agent는 모델 호출과 task 시작을 멈춘 뒤 실행 그룹을 종료한다. 종료를 확인하면 `cancelled`로 보고하고, 확인하지 못하면 `recovery_required`다.

### journal

- `<state-dir>/journal.jsonl`(0600). 기록마다 fsync한다.
- 기록 종류: `worker_started`·`worker_exited`, `attempt_assigned`·`attempt_done`, `intent`, `process_started`·`process_ended`, `command_applied`, `cleanup_pending`·`cleanup_acked`, claim counter.
- 순서 규칙: 워커는 `hello` 전에 기록한다. attempt는 `job` 전에 기록한다. 하위 프로세스가 생길 수 있는 단계(소스 확보, 매 `Runner.Run`)는 시작 전에 intent를 기록하고, agent의 답을 받은 뒤에만 진행한다.
- 실행기 `OnStarted`는 실행이 시작된 뒤 호출된다. 그래서 journal은 실행을 막지 못하고 미확인 구간만 좁힌다.
- 마지막 줄이 잘린 journal은 잘린 부분을 버리고 `Torn`으로 표시한다. 그러면 미완료 attempt는 모두 uncertain이 된다.
- 에이전트는 `attempt_done`을 디스크에 기록한 뒤와 재시작 때 기록을 읽으면서, 정리가 확인된 시도의 프로세스별 정보를 메모리에서 놓는다. 소스 확보가 끝나고 기록된 모든 프로세스의 종료와 정리가 확인된 경우에만 적용한다. 미완료·정리 미확인 시도의 프로세스 기록과 미전송 정리 보고는 계속 보관한다. 같은 배정의 재전송과 작업 사본 보존 여부를 판단할 시도 정보도 남긴다. 읽기 전용 `ReadJournal`은 디스크에 남은 프로세스 기록을 모두 읽는다.
- 압축은 시작 시에만 한다. 미완료 attempt가 참조하는 워커의 시작·종료 기록은 압축 뒤에도 남긴다.
- 압축 파일의 쓰기와 동기화를 마치면 기존 파일을 닫고 교체한다. 교체에 실패해도 현재 경로를 다시 열어 그 파일에만 이어 쓴다. 다시 열 수 없으면 워커를 시작하기 전에 에이전트가 종료한다. 이때 운영자는 기존 기록을 보존하고 에이전트 실행 계정이 파일을 읽고 쓸 수 있는지 확인한다.
- `process_ended`는 `uncertain`일 때 실행기의 까닭 `cleanup_notes`를 싣는다. 압축은 그 까닭과, 소스 확보가 정리를 확인하지 못하고 끝났다는 기록(`source_acquire_done` 결과 `recovery_required`)을 그대로 다시 쓴다. 끝나지 않은 attempt도 마찬가지여서, 압축 뒤의 재시작 복구도 그 소스 확보를 `uncertain`으로 본다.

### 재시작 복구

복구는 첫 heartbeat 전에 실행한다.

1. journal에서 종료 기록이 없는 워커를 찾아 pidfd로 고정한 뒤 identity를 확인하고 group을 종료한다.
2. 미완료 attempt는 다음을 모두 만족할 때만 `confirmed`다.
   - 워커가 종료로 기록돼 있거나, 이번 복구에서 사라졌음·종료됨을 확인했다. 기록이 없으면 확인으로 보지 않는다.
   - journal된 task process group이 모두 비었다.
   - 열린 intent가 없고, 확보가 `recovery_required`로 끝나지 않았고, journal이 잘리지 않았다.
3. 결과를 `cleanup_pending`으로 남기고 heartbeat `cleanup_reports`로 보낸다. attempt는 다시 실행하지 않는다.

process group 종료(`procid.TerminateVerifiedGroup`):

- `pidfd_open(leader)`로 leader를 먼저 고정한다. 그 뒤 `/proc`에서 start time과 pgid == leader를 확인하고 `pidfd_send_signal(PIDFD_SIGNAL_PROCESS_GROUP)`로만 신호를 보낸다. 순서는 TERM → grace(2초) → KILL → 비었는지 관측(최대 5초)이다. 확인과 신호 사이에 재사용된 PID·PGID를 맞힐 수 없다.
- start time이 다르면(재사용) 신호를 보내지 않고 uncertain이다.
- leader가 없으면 신호 없이, 그 pgid의 프로세스가 없을 때만 확인으로 본다.
- `pidfd` group 신호를 지원하지 않는 커널(Linux 6.9 미만, 예: RHEL 8·9 기본 커널)이면 uncertain이다. `kill(-pgid)`로 대체하지 않는다. 이 커널에서는 재시작 복구만이 아니라 실행 중 강제 종료(예: stdin EOF 뒤 끝나지 않는 워커의 group kill)도 막혀 uncertain으로 남는다.

### 에이전트의 알려진 한계

- `uncertain`으로 보고된 attempt는 agent가 다시 검사하지 않는다. 서버 예약은 사람이 정리를 확인할 때까지 잡혀 있다([lease와 만료](#lease와-만료)).
- claim이 commit된 뒤 `attempt_assigned` 기록 전에 agent가 죽으면 agent는 그 lease를 모른다. lease는 만료 뒤 `recovery_required`로 남고 정리 보고는 오지 않는다(이때 실행된 프로세스는 없다).
- 소스 확보의 git 하위 프로세스는 개별 journal하지 않는다. 확보 도중 agent가 죽으면 intent가 열린 채 남아 uncertain이 된다.
- 노드 간 snapshot 전송은 없다.
  - 오래된 snapshot·작업 사본은 에이전트의 주기적 보존 정리를 `apply`로 켰을 때(기본값이 아니다. 기본 `report`는 세기만 한다)나 운영자의 `codeye cleanup --agent-state-dir --apply`가 지운다.
  - 주기적 정리는 snapshot 사본을 지우기 전에 `POST /nodes/{id}/snapshot-releases`로 묻고, controller는 끝나지 않은 run이 쓰지 않는 사본만 해제하며 그 노드의 위치 기록을 같은 트랜잭션에서 지운다.
  - 해제와 고정 snapshot 재시도는 같은 위치 행의 잠금으로 서로를 기다리므로 해제된 사본에 고정된 재시도는 생기지 않는다.
  - 폐기되지 않은 어떤 노드에도 위치 기록이 없는 snapshot에 묶여 대기하는 run은 controller의 주기 점검이 `snapshot_unavailable`로 끝내고, run 화면의 소스 단계가 그 사유로 실패를 보인다.
  - 응답이 끊긴 노드의 위치 기록은 그대로 두므로 그 run은 노드를 기다린다.
  - `apply` 정리 동안 에이전트는 새 작업을 받지 않는다([운영](OPERATIONS.md#보존-정리)).

## 노드 프로토콜

경로·필드의 기준은 [OpenAPI](../api/openapi.yaml)의 노드 operation이며, route 대조 시험이 자동으로 검사한다. wire 타입은 [`internal/nodeproto`](../internal/nodeproto/nodeproto.go)(표준 라이브러리와 `internal/domain`만 import)에 있다. protocol version은 `0.1`이다.

| 경로 | 인증 | 용도 |
|---|---|---|
| `POST /api/v1/nodes/enroll` | 등록 토큰(본문) | 노드 등록. 노드 비밀값은 응답으로 한 번만 받는다. |
| `POST /api/v1/nodes/{node_id}/heartbeat` | Bearer | 관측·능력·정리 보고, 명령 수신 |
| `POST /api/v1/nodes/{node_id}/claims` | Bearer | attempt 배정(`Idempotency-Key` 필수). 200 또는 204(배정할 것 없음) |
| `POST /api/v1/attempts/{attempt_id}/heartbeat` | Bearer | lease 갱신, `cancel_requested` 수신 |
| `POST /api/v1/attempts/{attempt_id}/events` | Bearer | `inputs_identified`, `snapshot_fixed`, `task_created`, `task_status`, `task_progress`, `run_advance` |
| `PUT /api/v1/attempts/{attempt_id}/artifacts/{client_artifact_id}` | Bearer | 산출물 업로드 |
| `POST /api/v1/attempts/{attempt_id}/complete` | Bearer | attempt 완료 |
| `POST /api/v1/attempts/{attempt_id}/cleanup` | Bearer | 정리 확인(`confirmed`만) |
| `POST /api/v1/nodes/{node_id}/snapshot-releases` | Bearer | 보존 정리가 지우려는 snapshot 사본의 해제 |
| `POST /api/v1/nodes/{node_id}/retention-sweeps` | Bearer | 노드 보존 정리 결과 기록 |

헤더: `Idempotency-Key`, `X-CODEYE-Worker-ID`, `X-CODEYE-Lease-Epoch`, `X-CODEYE-Artifact-Role`, `X-Content-SHA256`. 노드 오류 코드: `NODE_UNAUTHENTICATED`(401), `STALE_ATTEMPT`(409), `INTEGRITY_MISMATCH`(422), `PROTOCOL_UNSUPPORTED`(422). 공통 오류 형식은 [API](API.md)에 있다.

### 인증과 소유권

- `Authorization: Bearer <node_secret>`. 형식 오류·미등록·철회는 401 `NODE_UNAUTHENTICATED`다.
- 노드 경로는 cookie를 읽지 않고 CSRF를 쓰지 않는다. `Origin` header가 있으면 403 `ORIGIN_REJECTED`다(브라우저 요청 차단). Host allowlist는 사용자 경로와 같다. 사용자 경로는 Bearer를 받지 않는다. 본문은 `application/json`(UTF-8)이어야 한다.
- 경로의 node_id가 인증 노드와 다르거나 다른 노드의 attempt이면 404다.
- 같은 노드라도 다른 워커, 이전 epoch, 만료되거나 종료된 lease이면 409 `STALE_ATTEMPT`다. 모든 상태·artifact finalize·완료 요청은 attempt ID와 epoch를 포함한다.
- 오래된 raw artifact는 격리할 수 있으나 현재 보고서에 합치지 않는다. 이전 attempt가 늦게 도착해도 새 attempt를 덮지 않는다.

### 등록 토큰과 운영자 명령

```text
codeye node token create --pool NAME [--source-root ID[,ID...]] [--output .codeye/enroll-token] [--ttl 10m]
codeye node token revoke --id TOKEN_ID
codeye node list
codeye node revoke --id NODE_ID
codeye scheduler set [--max-active-agents N] [--max-model-requests N] [--review-workflow=true|false]
                     [--global-max-running N] [--project-max-running N] [--artifact-quota-bytes N]
codeye pool set --name NAME [--min-workers N] [--max-workers N] [--idle-timeout-seconds N]
                [--scale-up-cooldown-seconds N] [--scale-down-cooldown-seconds N] [--expect-revision R]
codeye pool list
codeye serve [--artifact-dir .codeye/artifacts] [--reconcile-interval 5s] ...
```

- 등록 토큰은 32바이트 난수 base64url(43자)이다. 0600 파일에 같은 디렉터리 rename으로 쓴다. 기존 경로가 symlink 등 일반 파일이 아니면 거부한다. 표준 출력에는 token ID·pool·source root ID·만료만 쓰고 토큰은 쓰지 않는다. DB에는 SHA-256만 저장한다.
- 토큰은 일회용이다. TTL은 1분~24시간, 기본 10분이다. 사용·만료·철회된 토큰은 등록에 쓸 수 없다. 동시 등록에서도 한 건만 성공한다. 지원하지 않는 protocol version의 등록은 토큰을 소비하지 않는다. 사용된 토큰의 철회는 409이며, 그때는 노드를 철회한다.
- 등록 토큰의 `--source-root`가 그 노드가 claim할 수 있는 local root를 정한다(노드가 알린 능력과 둘 다 필요하다).
- pool은 이름으로 처음 쓸 때 만든다.
- `node revoke`는 credential을 즉시 무효화한다. 그 노드의 인증·heartbeat·claim이 바로 거부되고 실행 중인 에이전트는 작업을 취소한 뒤 종료 코드 4로 끝난다. 정리 보고를 보낼 수 없으므로 lease는 만료 뒤 `recovery_required`가 되고, 사람이 정리를 확인한다(`codeye run recover`, [lease와 만료](#lease와-만료)).
- `codeye run recover --id RUN_ID --confirm-cleanup [--config PATH]`은 `recovery_required` run의 정리를 운영자가 확인한 것으로 기록하고 요청자 대신 다시 대기열에 넣는다.
  - DB는 `CODEYE_DATABASE_URL`의 것이다. `--config`를 주거나 URL이 없으면 서비스 설정 파일의 DB다.
  - 감사는 `run.recovery_confirmed`, 행위자는 `operator_cli`다.
  - 작업을 모두 마친 attempt면 다시 넣지 않고 run을 그 결과로 끝낸다(A140).
  - `--confirm-cleanup`이 없으면 종료 코드 2다.
  - 출력 JSON은 `confirmed_run`, `attempt_id`, `epoch`, `status`, `retry`, `run`, `not_queued_reason`이다. `status`는 다시 넣으면 `failed`, 결과로 끝내면 `finalizing`이나 보고서의 상태다. `retry`는 `same_run`·`new_run`·`not_queued`·`finished`다.
  - `codeye run status`는 확인이 할 일을 `on confirm` 줄로 보인다.
- `scheduler set`: `--global-max-running`은 0..10000이고 초기값 2, `--project-max-running`은 1..10000이고 기본 1이다. `--artifact-quota-bytes`는 산출물 저장 상한이고 0이면 제거한다([운영](OPERATIONS.md)).
- `serve`의 기본 artifact 디렉터리는 실행 위치 기준 `.codeye/artifacts`다.

### heartbeat와 명령

- 다른 노드의 워커 ID를 보고하면 409다. 보고되지 않은 워커는 `stopped`가 된다. cursor·형식을 검증한다.
- 워커 상태: `starting`, `idle`, `busy`, `draining`, `stopped`, `failed`.
- 명령 종류: `cancel_attempt`(run 취소에서 파생), `start_worker`, `drain_worker`, `stop_worker`(자동 모드 노드에만). `drain_worker`는 busy 워커가 attempt를 끝낸 뒤 나가게 하고, `stop_worker`는 idle 워커에만 보낸다.
- 명령은 `command_id`와 노드별 `sequence`를 가진다. sequence는 commit 순서대로 증가한다. agent는 `command_id`로 중복을 걸러 한 번만 적용한다. 취소 요청은 ack 전까지 `cancel_attempt` 한 건으로 다시 전달된다.
- 취소 명령은 `CancelRun`(project → run 잠금)이 노드 행을 잠그지 않고 저장하고, 노드 heartbeat가 노드 행 잠금 아래에서 만든다. 그래서 sequence 순서가 commit 순서와 같다.

### claim

- 마지막 heartbeat에서 `idle`로 보고됐고 활성(`leased`·`recovery_required`) attempt가 없는 워커만 claim할 수 있다. autoscaler가 이미 drain·stop을 명령한 워커도 거부한다. 그 외는 409 `CONFLICT`다.
- claim이 성공하면 서버가 워커를 `busy`로 표시한다. 다음 claim 전에 heartbeat로 idle을 보고해야 한다.
- 같은 `Idempotency-Key`와 같은 워커는 저장된 200·204를 그대로 받는다. 다른 워커는 409 `IDEMPOTENCY_CONFLICT`다. 저장 응답은 하루 뒤 정리한다.

claim 트랜잭션:

1. `scheduler_limits` 행을 잠그고 노드 행을 잠근다. 노드 철회, heartbeat 신선도(20초), 전역 활성 예약 수 < 상한, 노드 여유, 노드 저장 영역 상한, 산출물 저장 상한, pool 상한을 확인한다.
2. 전역·pool·프로젝트별로 해제되지 않은 예약을 한 번 집계한다. 분석 능력이나 허용된 소스가 전혀 없는 노드는 대기열을 읽지 않는다. SQL에서 아래 호환 조건과 프로젝트 상한으로 배정할 수 없는 후보를 먼저 거른다. 나머지를 공정 순서로 200개씩 읽고 워커에 맞는지 다시 확인한다. 한 쪽이 모두 해석할 수 없는 요청이어도 마지막 행의 키로 다음 쪽을 읽는다.
3. 호환 조건은 다음과 같다.
   - `analysis:<profile>` 능력.
   - local이면 `source:local:<root>` 능력과 등록 토큰의 root 허가, 또는 controller와 같은 머신의 노드가 알리는 `source:controller`(모든 root).
   - Git이면 `source:git:<host>` 또는 `source:controller`(승인된 모든 host).
   - 소유자가 그 호스트의 개인 토큰을 저장한 프로젝트의 새 Git 가져오기는 운영자 CLI가 서비스의 에이전트로 표시한 노드(`nodes.service_agent`)가 `source:controller`와 `source:controller:user-git-credentials`를 알릴 때만 호환이다. 노드의 보고만으로는 호환이 아니다(A128).
   - 고정 snapshot이면 그 노드의 `snapshot_locations`.
   - 저장된 요청·소스가 현재 규칙으로 해석되지 않는 run은 배정하지 않고 그대로 둔다.
4. 후보의 project·run을 잠근 뒤 `queued` 여부와 미해제 attempt 부재를 다시 확인한다.
   - 요청자가 비활성이거나 프로젝트 실행 권한을 잃었으면 `actor_revoked`로 run을 실패 처리하고 대기 task를 `skipped_policy`로 둔다.
   - 새 Git 가져오기면 소스 인증정보를 정한다. 현재 소유자가 그 호스트의 개인 토큰을 저장했으면 `personal`이다. 소유자가 비활성이면 `git_personal_token_owner_disabled`로 run을 실패 처리한다.
   - 개인 토큰이 없으면, 맡는 노드가 서비스 에이전트(`nodes.service_agent`)일 때 컨트롤러의 플랫폼 파일에 그 호스트가 있으면 `platform`, 없으면 `none`이다.
   - 다른 노드는 자기 머신의 인증정보 파일을 읽어 컨트롤러가 알 수 없으므로 `unknown`이다.
   - attempt와 `attempt.leased` 이벤트에 종류와 호스트를 적는다.
5. attempt(epoch+1), `capacity_reservations`, run `preparing`, 워커 `busy`, 프로젝트 배정 시각, `attempt.leased` 이벤트, 멱등 응답을 같은 트랜잭션에 기록한다. 어느 단계든 실패하면 전부 rollback된다.

claim 응답의 job:

- local source는 `source_root_id`·`relative_path`만 보낸다. 서버는 노드 경로를 저장하지 않는다. `source:controller` 노드(`codeye up`이 띄운 에이전트, `--controller-sources`)에는 웹에서 더한 root도 쓸 수 있도록 controller의 root 경로(`root_path`)를 함께 보낸다. Git은 URL·branch·host를 보낸다.
- `analysis`는 프로젝트의 분석 선택이다. `offered`는 run을 시작한 사람에게 서비스가 허용하는 것(`{model_review, build_scripts}`)이다. 활성 관리자는 둘 다 true이고, 아니면 관리자 스위치를 따른다.
  - 프로젝트 선택을 따르는 노드는 둘의 교집합만 한다. `offered` 때문에 빠진 것은 보고서 한계 `model_review_not_offered`·`repository_code_not_offered`가 된다.
  - PR head가 base 저장소 밖에 있으면 controller가 `offered.build_scripts`를 false로 보내고 `pull_request.head_fork`를 true로 싣는다. 포크, 또는 GitHub가 저장소를 주지 않은 head가 그렇다. 노드는 그 run의 저장소 코드를 실행하지 않고 사유를 `repository_code_from_fork`로 남긴다([A157](decisions/analyzers.md#분석기)).
- Git fetch는 워커가 설정된 플랫폼 인증정보 파일에서 배정된 저장소 호스트의 토큰만 읽는다. `personal` 작업은 `source.credential`에 종류와 소유자 ID만 싣고(토큰·경로 없음), 서비스의 에이전트가 자기 `--git-user-credential-dir`의 그 소유자 파일 경로를 워커에 주며 워커는 그 한 호스트 항목만 읽는다. 플랫폼 토큰으로 넘어가지 않는다. 웹 요청자의 신원은 소스 인증정보 선택에 쓰지 않는다([개인 토큰](GITHUB.md#개인-토큰)). [플랫폼 GitHub 계정](GITHUB.md#플랫폼-github-계정)
- 고정 입력 재시도는 `job.snapshot`(ID, manifest digest, kind, consistency, source SHA)을 함께 보낸다. 워커는 그것을 로컬에서 `Load`하고 다시 가져오지 않는다.
- `resources`는 그 claim이 잡은 예약이다(OS 제한이 아니다).
- `source_excerpt_editions`는 controller의 보고서 생성기가 읽는 표시용 발췌 묶음의 판이다. 에이전트가 워커에 그대로 넘기고, 워커는 이 목록에 있는 판만 쓴다. 이 필드가 없는 이전 controller에는 창 128개 이하의 이전 판만 쓰고, 빠진 발견 인용의 이유 목록(`0.5`)은 목록에 그 판이 있을 때만 싣는다. [근거 발췌](REPORT.md#근거-발췌와-문서-대조)
- `repository_settings: true`는 controller의 보고서 생성기가 result manifest의 저장소 설정 기록을 읽는다는 표지다. 에이전트가 워커에 그대로 넘기고, 워커는 이 표지가 있을 때만 저장소 설정 파일(PR이면 기준 커밋의 파일)을 읽어 적용하고 기록한다. 표지가 없는 이전 controller의 run은 설정 파일이 없던 때와 같다. [저장소 설정](REPORT.md#저장소-설정)
- `project_id`는 배정된 run의 프로젝트다.
  - 노드는 그 프로젝트의 [Go 빌드 캐시](analyzers/go.md#go-빌드-캐시)를 고르는 데만 쓰고 워커에 job `project_id`로 넘긴다.
  - 공간이 없어 그 attempt에 프로젝트 캐시를 주지 않으면 job `go_build_cache_refused`에 이유를 적는다.
  - 의존성 받기가 공간이 모자라면 워커는 에이전트에 `reclaim_cache`(attempt, 필요한 bytes)를 보내고 에이전트는 쓰지 않는 프로젝트 캐시를 지운 bytes로 답한다.
  - 워커는 hello의 `reclaim_cache: true`를 받았을 때만 보낸다.
  - 워커는 에이전트가 시작할 때 정한 실행 파일 경로에서 시작하므로, 에이전트를 멈추지 않고 그 파일을 새 판으로 바꾸면 이전 에이전트가 새 워커를 띄운다.
  - 이전 에이전트는 모르는 메시지를 protocol 오류로 보고 워커를 멈추므로, 그 hello를 받지 못한 워커는 보내지 않고 받기를 줄이거나 `cache_quota_exceeded`로 끝낸다.
  - hello의 이 필드는 분석 환경 digest에 넣지 않는다.
  - 이 필드를 보내는 controller는 결과 manifest의 `tasks[].build_cache`도 받는다.
  - 없는 이전 controller에는 노드가 attempt 하나의 캐시만 쓰고 그 필드를 쓰지 않는다(이전 controller는 결과 manifest를 엄격하게 읽는다).
  - 분석 환경 digest에는 넣지 않는다(A105).

### 이벤트

- `inputs_identified`(`source_digest`, `environment_digest`, 64자리 hex)는 `preparing` run의 attempt마다 한 번이다. 응답의 `inputs_decision`(`analyse`·`skip`)과 `basis_run_id`가 결정이다. 같은 `client_event_id`의 재전송은 같은 결정을 받고, 다른 본문의 두 번째 보고는 409다. 이 이벤트를 모르는 이전 controller는 요청을 거절하며 워커는 그때 분석한다.
- `snapshot_fixed`는 같은 attempt가 먼저 PUT한 `source_manifest` artifact(sha256 = `manifest_digest`)를 요구한다. kind·consistency 조합은 `local`/`stable_copy_best_effort`(source SHA null) 또는 `git`/`git_commit`(source SHA 40·64자리 hex)이다.
- `task_created`는 run 안의 key가 같으면 기존 task와 현재 version을 돌려준다. 선택 `stage`·`weight`의 기록 규칙은 [아키텍처](ARCHITECTURE.md)에 있다.
- `task_status`는 task의 `expected_version`을 요구한다. 오래된 version은 409다. 선택 `record_status`는 끝난 단계의 기록이 말한 결과(`done`·`partial`·`not_done`·`not_applicable`)다.
- `task_progress`(`task_id`, `number`, `total`)는 실행 중인 task가 지금 하는 대화의 번호와 전체 수다. task의 version은 바뀌지 않는다.
- 노드는 claim의 `job`에 `stage_progress: true`가 있을 때만 `record_status`와 `task_progress`를 보낸다([A219](decisions/stages.md#분석-단계)). 이전 controller는 둘을 거절하므로 이 표지를 싣지 않는다. 보고 방식일 뿐이라 분석 환경 digest에는 들지 않는다.
- `run_advance`는 `running` 또는 `finalizing`으로 옮긴다. `expected_version`은 선택이며 주면 현재 run version과 같아야 한다. 모든 응답에 `run_version`이 있다.
- 같은 `client_event_id`와 같은 canonical 본문은 저장된 응답을 다시 받는다. 본문이 다르면 409다.

### 산출물 업로드

- 최대 64 MiB, `Content-Length` 필수(없으면 411).
- role: `source_manifest`, `result_manifest`, `stdout`, `stderr`, `observations`, `raw_output`, `other`.
- bytes는 `<artifact-dir>/sha256/<aa>/<sha256>`에 저장한다. hash·크기가 다르면 잔여 파일을 남기지 않는다. 같은 크기의 변조 파일을 신뢰하지 않고 교체한다.
- 같은 client artifact ID 재전송은 같은 응답이다. 내용이 바뀌면 409다. lease가 만료된 뒤에는 새 업로드를 거부하고 기존 업로드의 재전송만 허용한다.
- 업로드가 중단되면 재전송한다. finalize 전에는 공개하지 않는다.
- 행을 확정하는 트랜잭션은 산출물 파일 잠금을 공유로 잡고 파일이 그대로 있는지 확인한다. 파일을 쓴 뒤 확정하기 전에 파일 제거(프로젝트 삭제·보존 정리·`codeye cleanup`)가 같은 내용을 지웠으면 행을 적지 않고 503 `UNAVAILABLE`(`retryable: true`)로 답한다. 에이전트는 같은 바이트를 처음부터 다시 올린다([운영](OPERATIONS.md#보존-정리), A98).
- artifact 파일은 DB 기록 전에 저장되므로 기록 실패 시 참조 없는 파일이 남을 수 있다(GC 없음). Windows에서는 디렉터리 fsync를 하지 않는다.

### 완료와 정리

- `succeeded`·`partial`은 이 attempt의 finalized `result_manifest` artifact가 필요하다. 같은 본문 재전송은 같은 202다.
- `skipped`는 controller가 이 attempt에 `skip`으로 답했고 스냅샷·manifest가 없어야 받는다. run은 `preparing`에서 `skipped`로 끝나고 snapshot·task·보고서를 만들지 않는다. 그 사이 취소가 요청됐으면 run은 `cancelled`다.
- 완료 시 `cleanup_state=confirmed`면 예약을 해제하고, `uncertain`이면 `recovery_required`로 두고 예약을 유지한다. `uncertain` 완료는 까닭 `cleanup_notes`를 실을 수 있다. 까닭은 작업 키와 닫힌 코드이고 최대 32개다. controller가 `attempts.cleanup_notes`와 `attempt.finished` 이벤트에 남긴다. 에이전트는 워커가 보낸 프로세스별 까닭과 자기 journal의 까닭을 모아 보낸다. journal의 까닭은 열린 소스 확보, 끝 기록 없는 프로세스, 깨진 journal이다(A139).
- 성공한 attempt를 수용하면 run은 `finalizing`으로 가고, 서버가 보고서를 게시하며 종료 상태를 정한다.
- **작업을 모두 마친 attempt의 정리만 확인하지 못했으면** 보고서를 바로 게시한다(A140). 조건은 완료 `succeeded`·`partial`, 결과 manifest 있음, 정리 `uncertain`이다.
  - 보고서에는 한계 `cleanup_uncertain`이 붙는다.
  - run은 `recovery_required`로 남고 예약도 유지한다. 게시는 run의 version만 올린다. 그래서 상태로 판단하는 삭제·소스 목록·재시도·실행 한도·스케줄러는 이 run을 끝난 것으로 보지 않는다.
  - 노드가 보고한 결과는 `attempts.completion_outcome`에 남는다. `completion_status`는 이때 `recovery_required`라서 그 결과를 담지 못한다.
  - 예외: 결과 manifest가 정리를 확인했다고 적은 경우다(워커가 manifest를 쓴 뒤 에이전트 journal이 불확실을 찾음). 생성기가 불확실한 attempt에 대해 그 manifest를 받지 않으므로 게시를 정리 확인 뒤로 미룬다. 그때 보고서는 보통의 `finalizing` run처럼 지어지고 한계 `cleanup_uncertain`이 없다.
- 정리 확인 방법: `process_group_empty`, `job_object_closed`, `no_process_started`.
- 보고서 리비전은 attempt에 묶이고 `(run_id, revision)`·`(run_id, input_digest)`로 유일하다. 같은 완료 메시지 재전송은 같은 응답이다.

### lease와 만료

- lease는 180초, 노드·attempt heartbeat는 5초 간격이다. 갱신·만료 판단은 DB `clock_timestamp()`를 쓴다.
  - 갱신을 기록하는 SQL에서 DB 시각과 만료 시각을 비교한다. 요청이 일찍 도착해도 쓰기 대기 중에 기한이 지나면 기존 시각을 유지하고 `409 STALE_ATTEMPT`로 답한다. 기다리는 동안 취소가 접수됐고 실행 권한이 아직 유효하면 갱신 응답에 취소 요청을 함께 보낸다.
  - lease 길이는 lease마다 `lease_seconds`로 노드에 알린다. 노드는 등록 때 저장한 값보다 이 값을 따른다.
  - 분석 하나가 몇 시간 걸리므로, 메모리가 모자란 컴퓨터가 1분쯤 답하지 못해도 하던 분석을 이어 갈 만큼 길게 둔다([A270](decisions/operations.md#여러-노드와-운영-수용)).
- controller(`serve`)는 5초마다 만료된 lease를 `recovery_required`(cleanup `uncertain`)로 옮긴다. 한 번에 최대 100개다. 이때 예약은 유지한다. 만료 뒤 갱신·이벤트·완료는 409다.
- `recovery_required` run은 자동으로 다시 `queued`가 되거나 다른 노드에 배정되지 않는다.
- run 화면과 `codeye run status`는 원인을 둘로 나눠 보인다. 원인은 attempt에 완료 digest가 있는지로 정한다(A139).
  - 완료 보고 없이 lease가 만료됐으면 `lease_expired`다. 노드가 응답하지 않았다는 뜻이다.
  - 완료 보고가 `uncertain`이었으면 `cleanup_unconfirmed`와 그 까닭이다. 노드가 끝났지만 실행한 프로그램이 모두 끝났는지 확인하지 못했다는 뜻이다.
- 소유 노드가 heartbeat `cleanup_reports`나 `/cleanup`으로 `confirmed` 정리 결과를 보고하면 attempt는 `released`가 되고 예약을 해제한다. run은 `failed`가 된다. 다만 작업을 모두 마친 attempt([완료와 정리](#완료와-정리))면 아래의 사람의 확인과 같이 결과로 끝난다. `uncertain` 보고는 정보로만 받고 상태를 바꾸지 않는다(`uncertain_not_applied`).
- 네트워크 분할에서 이전 프로세스가 실제로 살아 있을 수 있다. fencing은 데이터 게시를 막을 뿐 OS 실행을 멈추지 않는다. 읽기 전용 검사도 중복 자원 비용이 생길 수 있다. 부작용이 있을 수 있는 build·test는 종료 증거가 없으면 `recovery_required`에서 운영자 판단이나 노드 복귀를 기다린다. 분할된 에이전트는 자기 watchdog(lease − 여유 = 170초)으로 작업을 먼저 멈추고, 연결이 돌아오면 정리 보고로 run을 `failed`로 끝낸다.
- 노드가 돌아오지 않으면(사망·철회·복원 fence) 사람이 정리를 확인한다.
  - `POST /runs/{id}/recover` 또는 `codeye run recover --id RUN_ID --confirm-cleanup`이 attempt를 `released`·`confirmed`로 두고 예약을 푼다. API 본문은 `{"cleanup_confirmed": true}`이고 프로젝트 실행 권한이 필요하다. 이벤트는 `attempt.cleanup_confirmed`(사유 `operator_confirmed`), 감사는 `run.recovery_confirmed`다.
  - 그다음 run이 하는 일은 attempt에 따라 다르다. run 화면과 `codeye run status`가 확인 전에 `recovery.on_confirm`으로 미리 보인다.
    - 작업을 모두 마친 attempt는 다시 실행하지 않는다(`on_confirm` `finish`). 조건은 완료 `succeeded`·`partial`, 결과 manifest 있음, 보고서 거절 없음이다. run은 `finalizing`으로 가고 이벤트 페이로드는 `ends_with: results`다. 보고서가 이미 게시됐으면 같은 트랜잭션에서 그 보고서의 상태로 끝난다(이벤트 `run.status`, 사유 `report_published_before_cleanup_confirmed`). 게시 전이면 게시기가 게시하면서 끝낸다. 보관된 프로젝트도 같다. 응답의 `retry`는 `finished`다.
    - 그 밖의 attempt(lease 만료, 결과 manifest 없음, `failed`·`cancelled` 완료, 보고서 거절, 이 열이 생기기 전의 attempt)는 run을 `failed`로 바꾸고 [다시 시도](API.md#다시-시도) 규칙으로 다시 넣는다(`on_confirm` `retry`).
  - 확인 없이 시간이 지났다는 이유로 정리를 깨끗하다고 보지 않는다(A48).
  - 확인하기 전에 노드에서 그 run의 프로세스(워커 `codeye worker`와 그 자식)가 없는지 본다.
  - 확인은 controller에 기록되고 그 attempt를 돌린 노드가 알게 된다([운영자 복구 확인을 노드가 알게 하는 길](#운영자-복구-확인을-노드가-알게-하는-길), A110).

### 운영자 복구 확인을 노드가 알게 하는 길

운영자의 복구 확인(`codeye run recover`, `POST /runs/{id}/recover`)은 controller의 attempt를 닫는다.

- 그러나 그 attempt를 돌린 노드의 journal은 정리가 확인되지 않은 채 끝난 attempt를 계속 `awaiting_operator`로 보호한다([운영](OPERATIONS.md#보존-정리)).
- 그 보호를 끝내는 길은 새 엔드포인트가 아니라 노드 heartbeat의 필드 둘이다(A110).
- 확인은 run을 풀고 끝내거나 다시 넣는 일이고, 노드의 보호를 끝내는 일은 따로다.
- 노드가 스스로 확인한 것만 자동으로 닫고, 확인할 수 없는 것은 노드의 로컬 셸에서 하는 운영자의 명시적 행위로만 닫는다.

1. **기록.** `ConfirmRecovery`가 attempt를 `released`·`confirmed`로 옮기는 같은 트랜잭션에서 `attempt_operator_recoveries` 행 하나를 쓴다. 행은 attempt를 돌린 노드·worker·lease epoch(fencing 값)와 확인 시각을 적고, `node_state`는 `pending`이다. 이 표의 값은 노드가 보고한 상태이고 `attempts.cleanup_state`는 바꾸지 않는다. 프로젝트를 지우는 작업은 이 표의 행도 지운다.
2. **제안.** 노드 heartbeat 응답의 `operator_recoveries`(attempt·node·worker·lease epoch·확인 시각, 한 응답에 최대 100개, 오래된 것부터)가 그 노드의 확인을 담는다. 노드가 답할 때까지 매 응답에 오므로 오프라인이던 노드는 돌아오는 첫 heartbeat에서 받는다. `acknowledged`·`rejected`로 답한 것은 다시 오지 않고, `recovery_processes_alive`·`unverifiable`로 답한 것은 1분 뒤 다시 온다. 그래서 목록은 기록의 길이가 아니라 아직 닫히지 않은 확인의 수만큼 자란다.
3. **노드의 확인.** 노드는 다음을 모두 확인한 뒤에만 스스로 journal에 `operator_confirmed` 기록을 남긴다. 하나라도 어긋나면 아무것도 쓰지 않는다.
   - 제안의 node가 자기 신원이고, attempt가 자기 journal에 있고, journal의 worker와 lease epoch가 제안과 같다(`node_mismatch`·`unknown_attempt`·`worker_mismatch`·`epoch_mismatch`로 `rejected`. 최종이다). 제안은 인증된 heartbeat 응답으로만 온다.
   - attempt가 끝났다. 아직 끝나지 않았으면 `unverifiable`(`attempt_not_finished`)이고 다시 온다. 만료된 lease로 `recovery_required`가 된 뒤에도 노드가 그 attempt를 실행 중일 수 있기 때문이다.
   - journal이 기록한 프로세스가 모두 사라졌고 그 process group에 남은 구성원이 없다.
     - 대상은 attempt의 작업 프로세스(pid와 시작 시각)와, 종료 기록이 없는 그 attempt의 **worker 프로세스**다. worker는 작업 사본에 쓸 수 있고 작업 프로세스는 worker와 다른 group이다.
     - 하나라도 살아 있으면 닫지 않고 `recovery_processes_alive`와 수를 답하며 보호는 그대로다.
     - pid가 같지만 시작 시각이 다르면 재사용된 것이라 그 프로세스는 이 attempt의 것이 아니다.
     - group leader가 재사용되었으면 원래 group은 비어 있다. 커널은 group이 남은 번호를 재사용하지 않는다.
     - 프로세스 정보를 읽을 수 없으면 `unverifiable`이다.
     - 이 경로는 프로세스에 신호를 보내지 않는다.
   - 기록되지 않은 것이 없다.
   - 다음은 노드가 확인할 수 없는 경우이고 `unverifiable`과 코드로 답하며 닫지 않는다(보호가 남는다).
     - `process_identity_missing`(식별 정보 없이 시작한 작업이 있거나, 확인된 작업은 있으나 그 worker의 기록이 없음. reconcile이 "식별되지 않은 자식이 있을 수 있다"고 보는 경우와 같다)
     - `source_open`(끝나지 않은 소스 받기)
     - `journal_torn`(잘린 journal. 압축이 잘린 꼬리를 버려도 attempt에 표시가 남는다)
     - `nothing_to_check`(확인할 기록이 전혀 없음)
     - `group_not_checkable`(process group을 볼 수 없는 플랫폼)
     - `process_identity_unsupported`·`process_table_unreadable`(프로세스 정보를 읽을 수 없음)
   - 섞인 경우(식별된 작업과 식별되지 않은 작업)도 닫지 않는다.
   - 자동으로 닫는 확인의 `verification`은 둘뿐이다. `identity_and_group`(Linux: worker와 모든 작업의 식별 정보가 사라졌고 process group이 비어 있음)과 `identity_windows_job`(Windows: worker와 모든 작업의 식별 정보가 사라짐. 작업이 속한 job object는 그것을 만든 에이전트의 핸들에 묶여 에이전트가 다시 시작하면 나열할 수 없으므로 그 후손은 보지 않았다. Linux 값과 구분되는 값이다). 종료 기록이 있는 worker와 종료가 확인된 작업은 증거로 센다. 이미 닫혀 있었으면 `already_confirmed`다.
4. **운영자의 명시적 단언.** `unverifiable`인 attempt의 길은 API가 아니라 그 노드의 로컬 셸이다.
   - `codeye cleanup --close-recovered-attempt ATTEMPT_ID`는 노드의 응답과 같게 거부하며 코드와 손으로 볼 것을 말한다(작업 사본 경로는 그 노드의 터미널에만 나온다).
   - `--operator-checked`를 더하면 운영자가 손으로 확인했다고 단언한 것으로 journal에 기록하고 `verification`을 `operator_asserted`로 남긴다(노드가 검증하지 않았다는 뜻이다).
   - 이때도 기록된 프로세스가 살아 있으면 닫지 않는다.
   - 어느 attempt가 어떤 코드로 멈춰 있는지는 관리자가 run API(`GET /runs/{id}`의 `operator_recoveries`)와 보존 정리 개요(`codeye status`, `GET /admin/retention`)에서 본다. 운영자는 `codeye run status`에서 본다. 그리고 그 노드에서 이 명령을 하게 한다. 웹의 실행 화면도 이 목록을 보이고 노드 이름은 관리자에게만 보인다.
   - 구성원이 이 단언을 강제하는 API 경로는 없다.
5. **journal.** `operator_confirmed` 기록은 한 줄 fsync 추가이고 시각을 담는다.
   - 그 attempt의 cleanup 상태가 `operator_confirmed`(노드 자신의 `confirmed`와 다른 값이라 누가 확인했는지 구분된다)가 되고 보호가 끝난다.
   - 같은 확인을 다시 받거나, 받은 뒤 기록하기 전에 에이전트가 죽었다 다시 받아도 한 기록으로 수렴한다.
   - 닫는 기록은 압축이 보존한다.
   - 닫힌 attempt는 작업 사본이 남아 있거나, 답이 controller에 닿기 전이고 확인이 보존 기간(`retention.older_than`)보다 어리면 압축 뒤에도 남는다(운영자가 사본을 손으로 지우고 에이전트가 재시작해도 다음 제안에 `acknowledged`로 답하도록).
   - 답이 닿은 heartbeat 뒤에 `operator_acked`가 적히고(쓰지 못하면 오류 코드 `operator_ack_journal_failed`를 로그에 남기고 다음 heartbeat에서 다시 쓴다), `codeye cleanup`이 닫은 경우에도 적힌다.
   - 둘 다 없이 기간이 지난 attempt는 사본이 없으면 압축이 버린다.
   - 정리를 기다리는 attempt는 압축 뒤에도 프로세스 기록과 worker 기록, 끝나지 않은 소스 받기와 잘림 표시를 유지한다.
   - 그래야 확인 시점의 검사가 대상을 잃지 않는다.
6. **답.** 노드는 결과를 다음 heartbeat 요청의 `operator_recovery_results`에 싣는다(메모리에만 두고 요청이 성공하면 버린다. 잃어도 controller가 다시 제안하고 노드는 journal에서 같은 답을 만든다). controller는 답을 그 노드의 행에만 기록한다. 다른 노드의 답, 이미 `acknowledged`·`rejected`인 행의 답, 형식이 틀린 답은 반영하지 않는다(형식 오류는 422).
7. **끝은 보호의 끝뿐이고, 지우는 데는 한 주기를 더 기다린다.** 닫아도 아무것도 지우지 않는다.
   - 작업 사본(`ws-<attempt>`)과, 더 기다리는 attempt가 없으면 digest 없는 snapshot 사본·은퇴한 디렉터리는 보통 규칙(나이, `apply`)으로만 지워진다.
   - 그 나이는 디렉터리의 가장 최근 수정 시각과 journal에 기록된 확인 시각 가운데 **더 늦은 것**부터 센다. 한 달 된 사본도 확인한 지 몇 분 만에 지워지지 않고 `retention.older_than` 한 주기를 받는다. 그 사이에는 `<종류>_kept_grace`로 센다.
   - `report` 방식과 `codeye cleanup` 목록은 한 주기가 지난 뒤의 것을 `operator_confirmed`로 풀린 지울 수 있는 것으로 센다.

**버전 차이.** 새 필드는 모두 선택이다. 이전 에이전트는 응답의 `operator_recoveries`를 읽지 않고(`Client.do`가 `json.Unmarshal`로 모르는 필드를 무시한다) 이전처럼 보호를 유지한다. 새 에이전트는 제안이 온 뒤에만 `operator_recovery_results`를 보내므로 이전 controller(제안하지 않음)에는 보내지 않는다. 이전 controller와 새 에이전트는 이전처럼 동작한다.

**한계.**
- 운영자의 확인은 프로세스가 없다는 증거가 아니다. 노드의 검사는 journal이 기록한 프로세스만 본다. 기록에 없는 프로세스, 다른 process group으로 빠져나간 후손은 보지 못한다.
- 재부팅 뒤 같은 번호의 다른 group이 있으면 `recovery_processes_alive`로 남을 수 있다. `--operator-checked`도 살아 있는 기록 프로세스를 넘지 못한다.
  - 에이전트 로그의 `operator_recovery_processes_alive`가 pid/pgid를 남긴다. 그때는 그 프로세스가 이 attempt의 것이 아닌지 보고, 아니라면 [운영](OPERATIONS.md#운영자-복구-확인)대로 사본을 손으로 지운다.
  - 보호가 풀리지 않으므로 `codeye cleanup`은 그 사본을 남긴다.
- 노드가 철회되었거나 에이전트가 교체되어 이전 상태가 `agent.retired-*`로 옮겨졌으면 그 journal은 메시지를 받을 수 없다. 운영자가 `codeye cleanup --close-recovered-attempt ATTEMPT_ID [--operator-checked]`로 같은 검사를 하고 그 디렉터리의 journal에 같은 기록을 남긴다(controller의 확인 기록과 대조하며, 에이전트 상태 lock을 확인하고 쓰는 동안 쥐고 있어 에이전트가 실행 중이거나 그 사이 시작할 수 없다). 철회된 노드의 재시작이 쓴 정리 보고는 영영 확인받지 못하므로, 운영자가 닫은 attempt의 보고는 은퇴한 디렉터리를 붙잡지 않는다.
- 프로젝트 구성원도 `POST /runs/{id}/recover`로 run을 풀 수 있다(프로젝트 실행 권한). 그 경로가 노드에 가져오는 것은 스스로 검증된 attempt의 보호 종료뿐이고, 검증되지 않는 경우를 닫는 길은 노드에 대한 로컬 접근을 가진 운영자에게만 있다.

### 장애 처리

| 실패 | 처리 |
|---|---|
| 일시적 HTTP 오류 | 같은 멱등 key·client ID로 재전송 |
| 워커 사망, agent 생존 | journal된 자식의 정리를 확인하고 attempt를 `failed`(reason `worker_lost`)와 실제 정리 상태로 보고. snapshot 유지. 새 attempt는 자동으로 만들지 않음 |
| agent·노드 상실 | lease 만료, fenced, `recovery_required`. 다른 노드에 자동 재배정하지 않음. 사람이 정리를 확인하면 다시 실행 |
| 노드와 controller 사이 연결 끊김 | 에이전트가 lease 여유에서 작업을 멈추고 정리. controller는 lease 만료로 `recovery_required`. 연결이 돌아오면 정리 보고로 `failed`, 늦은 complete는 409 |
| DB 중단 | API는 503(`/ready`는 `database_unavailable`). lease 여유 안이면 작업 계속, 넘으면 에이전트가 멈추고 DB가 돌아온 뒤 정리 보고 |
| agent 재시작 | journal 복구 후 정리 결과 보고. attempt를 다시 실행하지 않음 |
| controller 재시작 | DB의 run·lease·예약·명령·조정 상태로 이어서 판단. 시작 명령 중복 방지 |
| 업로드 중단 | 같은 client artifact ID로 재전송, finalize 전 비공개 |
| 용량 부족 | `queued`와 대기 사유. 요청 실패로 보이지 않게 함 |

### 대기 사유

`GET /runs/{id}`의 queued run `progress.waiting_reason`과 프로젝트 목록의 대기 사유는 저장 데이터에서 매번 계산한다. 이벤트가 없으므로 화면은 queued run을 주기적으로 다시 읽는다. 검사 순서는 다음과 같다.

| 순서 | 사유 | 조건 |
|---|---|---|
| 1 | `request_unavailable` | 요청 본문이 없는 이전 run |
| 2 | `execution_unavailable` | 철회되지 않은 노드가 없음 |
| 3 | `snapshot_unavailable` | 고정 snapshot run인데 해석할 수 없거나 그 snapshot을 보유한 노드가 없음 |
| 4 | `no_capable_node` | 요청·소스를 해석할 수 없는 비고정 run |
| 5 | `node_stale` | 신선한(20초 안 heartbeat) 노드가 없음 |
| 6 | `no_capable_node` | 신선한 노드 중 호환 노드가 없음 |
| 6 | `personal_token_not_available_on_node` | 위와 같은데, 소유자의 개인 토큰으로 새로 가져와야 하는 run이라 서비스의 에이전트만 호환이다 |
| 7 | `project_limit` | 프로젝트 동시 실행 상한 |
| 8 | `pool_paused` | 모든 호환 노드의 pool이 `max_workers=0` |
| 9 | `capacity_full` | 전역 상한 |
| 10 | `storage_quota_exceeded` | 산출물 저장 상한 도달, 또는 여유 있는 호환 노드가 모두 저장 영역 상한 |
| 11 | `capacity_full` | 그 밖의 호환 노드 여유 부족(자원, pool 상한) |
| — | null | 호환 노드에 여유가 있어 다음 idle 워커가 가져갈 수 있음 |

이전 이름의 `profile`로 저장된 run은 기다리지 않는다. controller의 주기 점검이 `queued`인 그런 run을 `cancelled`(사유 `profile_replaced`)로 끝낸다. 노드가 하나도 없거나 멈춰 있어도 같다. 노드가 이미 하고 있는 run은 끝까지 하고, 다시 `queued`로 돌아오면 그때 끝낸다([A236](decisions/stages.md#분석-단계)).

프로젝트 `capability_gaps`의 `execution_unavailable`은 등록 노드가 하나도 없을 때만 나온다. `source_access_unverified`와 `report_unavailable`은 계속 표시한다. 특정 run의 배정 가능성은 `waiting_reason`이 따로 말한다.

## 배정과 자원 회계

### 공정 순서

- 전역·프로젝트·pool·노드 상한과 heartbeat 신선도, CPU·RAM·disk, snapshot 위치, 요청자와 노드의 소스 접근을 PostgreSQL 트랜잭션 하나에서 확인한다. 정리 확인 전의 예약도 활성 수에 포함한다.
- 기존 방식의 프로젝트별 동시 실행 기본 상한은 1이다. 역할별 대기열을 쓰는 과제는 워커와 노드 자원 한도 안에서 사본을 확보하고, 실제 에이전트 작업마다 자리를 받는다.
- 순서는 프로젝트의 마지막 배정 시각 오름차순(배정된 적 없는 프로젝트가 먼저) → run 생성 시각 → run ID다. 프로젝트 사이 round-robin이고, 프로젝트 안에서는 오래 기다린 요청부터다.
- 프로세스 실행 중 DB 행 잠금을 유지하지 않는다.
- 우선순위 등급, 대기 시간 aging, resource-fit 실패 횟수 노출, 대형 작업의 예약 슬롯은 설계 계약(미구현)이다. PR이 예약 작업을 늘 굶기는 정책을 기본으로 두지 않는다.
- 한 노드가 함께 실행하는 분석기 슬롯은 많아야 워커 수 × `--analyzer-slots`다([분석기 동시 실행](#분석기-동시-실행)).
- 기존 방식의 워커는 한 번에 모델 대화를 하나씩 연다. 역할별 대기열은 실행 수와 에이전트 자리를 따로 관리한다.

### 에이전트 작업 배정

관리 화면 서비스 탭에서 동시 실행 설정을 바꾸거나 `codeye scheduler set --review-workflow=true --max-active-agents 4 --max-model-requests 2`로 설정한다. 숫자는 예시다. 배정 방식을 바꾸기 전에는 실험 대상에서 지침 판이 맞는지 확인한다. `--review-workflow=false`는 이후 접수할 과제에 기존 방식을 적용한다.

- 설치를 갱신하면 `max_active_agents`는 당시 `global_max_running` 값을 이어받는다. 범위는 0~10000이다. 0이면 새 모델 작업을 배정하지 않는다. `max_model_requests`는 서버마다 적용하는 공통 상한이며 같은 호스트·포트의 별칭은 한데 센다. 명시한 서버가 없으면 공급자별로 센다. 0이면 전체 상한을 따른다. 상한을 낮춰도 실행 중인 작업은 유지한다.
- `runs.analysis_revision`에 절차, 결과 양식, 지침 해시를 고정한다. 워커가 알린 능력과 대조하고 실행 직전에 전체 판을 다시 확인한다. 진행 중이던 실행, 과거의 예약과 이미 게시한 문서를 다시 쓰지 않는다. 실행을 새로 접수할 때만 새 판을 적용한다.
- 배정 요청은 컨트롤러마다 하나씩 DB에 들어간다. 대기 중인 요청은 DB 연결을 차지하지 않는다. 취소·소유 기한 갱신·결과 반납은 배정 대기를 거치지 않는다. 여러 컨트롤러가 동시에 동작해도 최종 배정과 한도는 DB 트랜잭션에서 결정한다.
- 준비된 역할이 `agent_work`로 배정을 요청한다. 같은 과제의 워커가 원본과 분리된 작업 사본을 가지고 있다. 저장한 선행 결과를 기다리는 상위 단계는 모델 자리를 쓰지 않는다. 도구만 실행하는 빌드·시험은 해당 노드 자원만 쓴다. 명령을 실행하는 동안 대화를 유지해야 하는 세션은 연결과 노드 자원을 함께 확보한다. 부하 시험은 같은 노드의 다른 명령 작업과 동시에 배정하지 않는다.
- 현재 배정한 수와 최근 한 시간의 배정 시각을 사용자·프로젝트·과제 순으로 대조한다. 15분 넘게 기다린 작업은 대기 순으로 먼저 배정한다. 자원 조건을 충족하고 최근 5초 안에 신청한 작업끼리 순서를 정하므로 응답하지 않는 워커가 계속 앞을 막지 않는다. 자리가 없으면 잠금을 풀고 대기 이유를 돌려준다.
- 작업의 소유자와 만료 시각은 참조하는 attempt의 소유자와 기한이다. 작업 키와 입력·대상 해시, 선행 키, 세대, 점유·종료 시각과 결과 해시를 DB에 남긴다. 요청을 다시 받으면 현재 실행 세대를 확인한다. 같은 완료는 한 번만 반영하며 다른 결과나 늦은 완료는 거부한다. 정리 여부가 불확실한 자리는 `recovery_required`로 둔다. 확인이 끝나야 재배정한다.


### 자원 회계

- 예약 수요는 attempt마다 고정값(CPU 1000m, 메모리 1 GiB, disk 1 GiB)이다. OS 제한이 아니라 admission 회계다.
- 모델 대화마다 OpenCode 프로세스가 하나씩 뜬다. 프로세스 하나가 약 0.5 GiB를 쓴다. 메모리가 작은 노드는 워커 수를 낮춘다.
- CPU 예산은 노드가 보고한 `capacity.cpu_cores`다. 여기서 활성 예약 전체를 뺀다. Linux 에이전트는 아래 [대기 시간에 따른 배정 조절](#대기-시간에-따른-배정-조절)에 따라 평소의 논리 코어 수보다 작은 예산을 보고할 수 있다.
- 메모리·disk는 OS가 실행 중 사용량을 이미 뺀 관측 여유다. 그래서 마지막 heartbeat 이후 만들어져 아직 관측에 반영되지 않은 예약만 뺀다. 관측 여유에서 모든 예약을 다시 빼는 이중 계산을 하지 않는다.
- 관측 직후 아직 메모리를 쓰지 않은 워커는 다음 관측에서 과소 반영될 수 있다. 메모리·disk 관측은 heartbeat 간격만큼 늦다.
- heartbeat가 오래되거나 노드 저장 영역이 상한에 걸리면 새 배정을 멈춘다. 실행 중인 attempt는 중단하지 않는다.
- 노드 능력 보고에는 프로젝트 secret을 넣지 않는다.

### 대기 시간에 따른 배정 조절

Linux 노드는 heartbeat마다 [PSI](https://docs.kernel.org/accounting/psi.html)의 CPU 대기(`/proc/pressure/cpu`의 `some`)와 메모리 대기(`/proc/pressure/memory`의 `full`)를 읽는다. 시간 비율의 10초 평균과 60초 평균이 같은 자원에서 **모두** 기준을 넘거나 같을 때만 적용한다. 적용할 수 있는 기준 중 가장 강한 것을 사용한다.

| 노드의 상태 | CPU 대기 또는 메모리 대기 | 새 작업에 미치는 영향 |
|---|---|---|
| `normal` | 두 자원 모두 아래 기준 미달 | 평소대로 논리 코어 수를 보고한다 |
| `paced` | 50% 또는 5% 이상 | CPU 예산은 실행 중인 시도 수에 1을 더한 값과 논리 코어 수 중 작은 값이다. 한 번의 상태 보고로 새 배정을 한 건까지 요청한다 |
| `single` | 85% 또는 20% 이상 | CPU 예산은 1이다. 진행 중인 작업은 그대로 두고 모두 끝나면 한 건을 요청할 수 있다 |

- 각 자원의 값을 읽지 못하거나 형식이 맞지 않으면 그 자원은 판단에서 뺀다. 둘 다 없거나 Linux가 아니면 평소대로 동작한다.
- 에이전트는 상태를 보낼 때 센 작업 수와 응답을 받는 시점에 작업이 차지한 자리 수 중 큰 값을 기준으로 남은 예산을 계산한다. 응답을 기다리거나 다시 요청할 배정도 한 자리씩 센다. 응답만 잃은 배정의 회수, 기존 작업의 갱신·취소·결과 전송에는 추가 제한이 없다. controller의 자동 증감과 실제 배정에는 같은 예산이 적용된다. 기존 메모리·디스크·워커 상한도 지킨다.
- 초기 기준은 [A281](decisions/execution.md#소스와-실행)에서 정했다. 이 값은 운영 환경의 지연 보장값이 아니다.

## 워커 풀과 자동 증감

자동 증감 정책은 운영자가 CLI로 조정한다. UI·API 편집은 설계 계약(미구현)이다. 정책 값은 성능 실측값이 아닌 시작점이다.

```sh
codeye scheduler set --global-max-running 2 --project-max-running 1
codeye pool set --name default --min-workers 0 --max-workers 2 \
  --idle-timeout-seconds 180 --scale-up-cooldown-seconds 10 --scale-down-cooldown-seconds 60
codeye pool list
codeye serve --reconcile-interval 5s
```

노드의 등록·소스·도구 인수에 `--autoscale --max-workers N`을 더하면 자동 모드다. 등록된 노드의 pool 이름이 정책의 pool 이름과 같아야 한다.

### 설정값

| 설정 | 기본값 | 범위·의미 |
|---|---|---|
| `min_workers` | 0 | 유지하려는 워커 수 하한. 0..256 |
| `max_workers` | 2 | starting·idle·busy·draining 워커 수의 목표 상한. 0..256 |
| `idle_timeout_seconds` | 180 | 유휴 워커 축소 대기. 1..86400 |
| `scale_up_cooldown_seconds` | 10 | 급격한 생성 반복 완화. 0..3600 |
| `scale_down_cooldown_seconds` | 60 | 잦은 종료·재생성 완화. 0..3600 |
| `global_max_running` | 2 | 전체 동시 attempt 수 상한(`scheduler set`) |
| `project_max_running` | 1 | 프로젝트별 동시 attempt 수 상한(`scheduler set`) |
| `artifact_quota_bytes` | 없음 | 확정 산출물 합(sha256마다 한 번)의 상한. 도달하면 새 claim 거절([운영](OPERATIONS.md)) |
| reconcile 주기 | 5초 | `serve --reconcile-interval`. 음수면 끔 |
| heartbeat | 5초 | 노드·attempt 생존 갱신 |
| lease | 180초 | attempt 소유권 유효 기간([A270](decisions/operations.md#여러-노드와-운영-수용)) |

- `min_workers <= max_workers`, 음수 금지를 검증한다. `max_workers=0`은 `min_workers=0`일 때만 허용하며 새 배정을 멈춘다(`pool_paused`).
- 설정 수정은 `pool_policies`에 revision으로 쌓는다. 같은 설정의 재적용은 revision을 유지한다. `--expect-revision R`은 현재 revision이 다르면 충돌을 반환한다. pool에 정책이 없으면 기본값(revision 0)을 쓴다.
- 모든 pool의 최소값 합이 전역 상한을 넘으면 경고(`min_exceeds_global_running`)하고, 노드 용량을 넘으면 `min_exceeds_node_capacity`를 경고한다. 저장은 하고 목표를 못 채우면 `degraded_capacity`를 표시한다.
- 고정 모드(`--workers N`)는 정해진 수를 유지한다. 기존 등록 노드는 고정 모드로 남는다.

### 조정 알고리즘

각 pool은 하나의 짧은 트랜잭션에서 결정한다.

1. pool의 조정 상태 행을 `FOR UPDATE SKIP LOCKED`로 잡는다. 다른 controller가 결정 중이면 그 pool을 건너뛴다. 이어서 claim과 같은 순서로 `scheduler_limits`, 노드 행(ID 순)을 잠근다.
2. 신선한 자동 모드 노드의 워커만 센다. 오래된 노드에는 명령을 보내지 않는다. 시작 명령을 보냈지만 90초 안에 워커가 나타나지 않으면 대기 시작으로 세지 않고 새 명령으로 대체할 수 있다.
3. 수요는 이 pool의 신선한 자동 노드가 실행할 수 있는 queued run 수다. claim과 같은 필터와 호환 검사를 거치고 요청자 권한을 확인한다. 소스에 접근할 수 있는 노드가 고정된 스냅샷도 갖고 있어야 한다. 남은 전역·pool·프로젝트 예산으로 수요를 제한한다. 수요를 먼저 기존 유휴 워커에 맞추고, 남으면 프로세스가 적은 노드부터 새 워커를 계획한다.
4. 노드가 워커를 더 받을 수 있는지는 agent의 `max_workers`와 노드 자원 예산으로 정한다. CPU·메모리·디스크로 더 실행할 수 있는 수를 배정과 같은 식으로 계산한다. 유휴 워커와 계획된 시작마다 예약 하나를 매겨 자원 상한을 넘지 않는다. 저장 공간 상한에 닿은 노드에는 새 작업을 배정하거나 워커를 더 띄우지 않는다. 산출물 저장소가 한도에 닿으면 대기 수요로 워커를 추가하지 않는다. 기존 작업의 갱신과 취소는 계속한다.
5. 살아 있는 워커가 `max_workers`보다 많으면(상한을 낮춤): 시작하지 않는다. 유휴 워커를 바로 종료한다(유휴 시간·쿨다운 무시). 그래도 busy 수가 상한을 넘으면 busy 워커에 drain을 보낸다. busy 작업은 죽이지 않는다. drain된 워커는 현재 작업의 완료·정리를 보고한 뒤 나간다.
6. 그렇지 않으면: `min_workers`를 채울 만큼 시작을 계획한다. scale-up 쿨다운이 지나지 않았으면 이번 회차의 시작을 모두 취소한다. 시작이 없고, 마지막 증감 이후 scale-down 쿨다운이 지났고, 살아 있는 워커가 `max(min_workers, busy + 맞춘 수요)`보다 많을 때만, 수요에 맞추지 않은 유휴 워커 중 `idle_timeout` 이상 쉰 것부터 종료한다.
7. 보낼 명령이 없으면 조회에만 쓴 저장점으로 돌아가 노드 행 잠금을 푼다. 조정 결과를 DB에 기록하는 동안 노드가 상태를 갱신할 수 있다. pool의 조정 상태와 전역 한도 잠금은 끝까지 유지한다. 명령은 노드 행 잠금 아래에서 노드별 sequence를 받아 저장하고, 조정 epoch·쿨다운 시각·결과를 같은 트랜잭션에 기록한다. controller가 재시작해도 보낸 명령과 준비 중인 워커를 계산에 포함한다.

- `min_workers`는 자원이 없어도 강제로 시작하라는 명령이 아니다. 목표를 못 채우면 원인을 표시한다.
- 모델 endpoint가 포화돼도 CPU 검사가 가능한 작업은 진행할 수 있다. 자동 증감은 모델 서비스의 실제 처리 용량을 늘리지 않는다. 대기 상태·예산·단계별 수요를 반영한 수요 계산은 설계 계약(미구현)이다.
- 긴급 kill은 별도의 명시적 취소다.

### pool 상태

`pool list`가 보여 주는 값:

| 필드 | 의미 |
|---|---|
| `capacity_state` | `healthy`, `paused`(`max_workers=0`), `over_target_draining`(실제 busy 수가 상한 초과), `degraded_capacity` |
| `reasons` | `no_controller_node`, `node_capacity`, `scale_up_cooldown`, `over_target`, `paused`, `min_exceeds_global_running` |
| `desired_workers` | `min(max(min_workers, busy + 맞춘 수요), max_workers)` |
| `live_workers` | 조정 뒤 유지할 워커 수(시작 요청 포함) |
| `busy_workers` | 실행 중 워커 수. 아직 실행 중인 drain 대상도 포함 |
| `draining_workers`, `pending_starts` | 종료 대기와 시작 요청 수 |
| `queued_demand` | 맞춘 수요와 배치하지 못한 수요의 합 |

- `over_target_draining`은 실제 busy 수가 상한을 넘는 동안 유지한다.
- 자동 모드 에이전트는 최초 한 번 워커 handshake로 실제 handler를 확인한 뒤 그 프로세스를 종료한다. 이후 시작 명령을 받으면 새 워커를 만들고 검증된 능력을 heartbeat에 보고한다.

## 여러 노드에서 확인한 것

- `scripts/test_postgres.py --multinode`(`scripts/multinode_smoke.py`)가 한 WSL2 호스트(Linux 6.18, PostgreSQL 17.10)에서 실제 `codeye serve`와 노드 신원 8개(각자 상태 디렉터리·도구·source root)를 띄워 확인한다.
- 장애는 SIGSTOP/SIGKILL과 로컬 TCP 프록시 차단으로 만든다.
- controller는 `[::1]:P`에서만 듣고 분할 대상 노드만 `127.0.0.1:P`의 프록시로 붙는다(둘 다 loopback Host 허용 목록에 있다).
- IPv6 loopback이 없으면 controller는 `127.0.0.1:P`, 프록시는 `127.0.0.2:P`에서 듣고 같은 길이의 Host 값으로 바꿔 넘긴다(`CODEYE_TEST_MULTINODE_IPV4=1`로 강제, 이 호스트에서 두 방식 모두 통과).
- root·Docker·네트워크 namespace는 쓰지 않는다.
- 오래 걸리는 작업은 시험용 handler(`-tags codeye_fixture`의 `sleep`·`pause`)이고, 배정 시험의 분석은 실제 go vet이다.

| 시나리오 | 확인한 것 | 이 호스트의 측정값 |
|---|---|---|
| 능력 배정 | root·Git host별로 맞는 노드만 run을 받는다. go가 없고 다른 기준 분석기만 있는 노드는 Go 작업을 `unsupported`(`tool_not_configured`)로 끝낸다(성공 아님). 도구가 없는 노드는 root를 맡아도 능력을 알리지 않는다 | — |
| 대기와 시작 | 아무도 못 하는 run은 `no_capable_node`로 대기하고, 능력 있는 노드(local root, `--git-host`)가 등록되면 시작한다 | 등록 → claim 0.2초, Git 노드 등록 → 끝 5.8초 |
| 노드 사망 | 에이전트·워커·작업 프로세스 트리를 SIGKILL. lease 만료로 `recovery_required`(cleanup `uncertain`), 다른 노드로 자동 재배정 없음. 죽은 노드 자격·옛 epoch의 complete는 409 `STALE_ATTEMPT`와 `attempt.stale_rejected` 감사. 사람이 정리를 확인하면 새 run이 다른 노드에서 끝나고, 그 뒤의 옛 complete도 409이며 새 결과는 바뀌지 않는다. 같은 상태로 다시 띄운 에이전트는 옛 attempt를 정리 보고하고 새 일을 받는다 | 사망 → 노드 stale 19초, 사망 → `recovery_required` 179초(lease 180초 + sweep 5초 주기) |
| 연결 끊김 | 프록시 차단 동안 같은 run을 다른 노드가 실행하지 않는다. 에이전트가 lease 여유에서 작업을 멈추고(`lease_lost`) 연결이 돌아오면 정리 보고로 run이 `failed`, 늦은 complete는 409. 같은 노드가 다시 일을 받는다. lease 안의 45초 SIGSTOP은 그 사이 작업이 끝나도 아무 상태도 바꾸지 않는다 | 차단 → `lease_lost` 169초, 복구 → `failed` 1초 미만 |
| drain | SIGUSR1 뒤 하던 일은 첫 attempt로 끝나고, 새 run은 다른 노드가 없어 `no_capable_node`로 대기하며, 그 노드에 `start_worker`가 가지 않고, 에이전트는 종료 코드 0으로 끝난다 | drain → 종료 15초(작업 길이) |
| 에이전트 갱신 | drain → 종료 → `-trimpath`로 다시 빌드한 바이너리(hash 다름)를 같은 상태 디렉터리로 시작. node ID·비밀값 같음, 등록 감사 없음, protocol `0.1`, 대기 run을 받아 끝낸다 | 다시 빌드 7.5초, 시작 → run 끝 5.2초 |

- 전체 smoke는 이 호스트에서 6분 30초쯤이다(빌드 포함, `--smokes-only`). 절반은 lease가 끝나기를 기다리는 시간이다.
- 시각은 측정값이며 보장값이 아니다. 노드 stale 20초, lease 180초, sweep 5초, 에이전트 여유 10초가 결정한다.
- **활성 controller는 하나다.** 두 controller를 같은 DB에 띄우는 구성은 지원하지 않는다(A51).

## 예약

시간대 예약으로 일반 분석 요청을 만든다. 코드: [`internal/schedule`](../internal/schedule/cron.go), [`schedules.go`](../internal/storage/postgres/schedules.go). 예약 API(목록·등록·수정·삭제, 권한, `Idempotency-Key`·`If-Match`)는 [API](API.md)에 있다.

### 정의

- 예약 본문의 `run`은 수동 요청과 같은 계약(`profile`, `source_policy: latest_at_acquire`, `scope`)이다. 예약 run의 브랜치 SHA는 실제 소스 확보 때 정한다. 코드가 같아도 규칙·지침이 바뀌면 분석할 수 있다.
- 프로젝트당 살아 있는 예약은 50개까지다.
- 9년 안에 발생하지 않는 cron 표현은 거부한다.
- 첫 occurrence는 생성 시각 이후다. 과거를 소급 실행하지 않는다. 예약을 다시 켜거나 cron·시간대를 바꾸면 그 시각 이후부터 다시 센다.

### cron과 시간대

- 5필드(분 시 일 월 요일)다. 목록·범위·간격, 월·요일 영문 약어, 요일 7=일요일, `@hourly`·`@daily`·`@weekly`·`@monthly`·`@yearly`를 받는다. 초 필드, `L`, `W`, `#`, `?`는 받지 않는다.
- 일과 요일이 모두 제한되면 OR, 하나가 `*`로 시작하면 AND다(`*/2`도 `*`로 시작하는 것으로 본다).
- 시간대는 IANA 이름만 받는다. 빈 값과 `Local`은 거부한다. 시스템 zone DB가 없어도 같은 결과가 나오도록 `time/tzdata`를 내장했다. Asia/Seoul도 시간대 문자열을 저장한다.
- 표현과 시간대 문자열을 저장하고, 각 occurrence는 UTC 시각(`scheduled_for`)으로 남긴다.

### 일광 절약 시간

| 표현 | 없는 시각(봄, 시계가 앞으로) | 반복 시각(가을, 시계가 뒤로) |
|---|---|---|
| 시 필드가 모든 시간(`0 * * * *`, `*/15 * * * *`) | 경과 시간 기준: 없는 시간대의 occurrence는 없다 | 두 시각 모두 실행한다(UTC로 1시간 간격 유지) |
| 특정 시(`30 2 * * *`) | 하루 한 번 보장: 전환 시각에 실행한다 | 앞선 시각(전환 전 offset)에 한 번만 실행한다 |

예: America/New_York 2026년에 `30 2 * * *`는 3월 8일 07:00Z(03:00 EDT), `30 1 * * *`는 11월 1일 05:30Z(01:30 EDT) 한 번이다. 매시 예약은 11월 1일 05:00Z와 06:00Z를 모두 만든다. DST가 없는 시간대는 벽시계 그대로다.

### 겹침

| 정책 | 이전 예약 실행이 끝나지 않았을 때 |
|---|---|
| `coalesce_latest`(기본) | 최신 occurrence 1개만 `pending`으로 남기고 더 이전 대기분은 `coalesced(superseded)`. 실행이 끝나면 다음 reconcile에서 일반 요청으로 넣는다. |
| `skip` | `skipped(overlap_active)` |
| `queue` | 모두 넣는다. 종료되지 않은 예약 run이 10개면 `skipped(queue_full)` |

"끝나지 않음"은 같은 예약이 만든 run 중 종료 상태(`completed`, `partial`, `failed`, `cancelled`, `skipped`)가 아닌 것이 있다는 뜻이다. 예약마다 `pending`은 최대 하나다(부분 유일 색인).

### 놓친 예약

- 기본은 `latest_once`다. controller가 멈춘 사이 지난 occurrence 중 최신 하나만 평가한다. 이전 구간은 그 occurrence의 `missed_from`에 첫 놓친 시각으로만 남긴다. 1년 정지 뒤에도 행은 하나다. 무제한 catch-up은 없다.
- `skip`: 그 최신 occurrence도 예정 시각보다 2분 넘게 늦게 발견되면 `skipped(misfire)`다.
- 탐색은 정해진 창(1시간, 26시간, 32일, 367일, 9년)에서 최신 시각을 찾는다. 정지 기간에 비례해 계산하지 않는다.

### materialize와 다중 controller 안전성

- `codeye serve`의 reconcile 루프(`--reconcile-interval`, 기본 5초, 음수면 끔)가 자동 증감 전에 예약을 평가한다. 한 패스는 예약 100개까지 평가하고, 나머지는 다음 패스로 넘긴다. 프로세스 전역 예약 상태는 없다.
- controller의 배경 루프(lease sweep, reconcile, 보고서 게시, 웹훅, 프로젝트 삭제, 보존 정리)는 `Serve`가 시작하고 종료 때 취소한 뒤 모두 돌아올 때까지 기다린다([stop](OPERATIONS.md#stop)). 돌아오지 않는 루프는 이름과 함께 깨끗하지 않은 종료로 보고한다.
- 시각은 DB의 `clock_timestamp()`다. controller 시계가 어긋나도 판단이 바뀌지 않는다.
- 예약마다 짧은 트랜잭션에서 프로젝트 행, 예약 행 순서로 `FOR UPDATE`(API와 같은 순서)한 뒤 `next_at`을 다시 확인한다. 두 번째 controller는 기다린 뒤 이미 처리된 예약을 본다.
- occurrence 키 `(schedule_id, scheduled_for)`는 기본 키이고 삽입은 `ON CONFLICT DO NOTHING`이다. run은 `(schedule_id, scheduled_for)`로 occurrence를 참조하며 그 쌍은 유일하다.
- 실행 요청은 수동 요청과 같은 enqueue 경로를 쓴다. 요청자는 예약의 actor(마지막으로 정의를 바꾼 manager)이며 occurrence마다 권한을 다시 검사한다.
  - 권한이 없으면 `skipped(actor_forbidden)`다.
  - 비활성 사용자는 `skipped(actor_disabled)`다.
  - 삭제된 프로젝트는 `skipped(project_deleted)`다.
  - 보관한 프로젝트는 `skipped(project_archived)`다. 예약 정의는 그대로 두고 보관을 풀면 다음 occurrence부터 다시 실행한다. 보관 중에는 예약을 새로 만들거나 켤 수 없다.
- 멱등성 키는 `schedule <id> <unix 초>`다.
- 예약을 삭제(소프트 삭제)하면 대기 occurrence는 `cancelled(schedule_deleted)`가 된다.
- `run.queued` 이벤트와 `GET /runs/{id}`의 `trigger`가 출처(`manual` 또는 `schedule`+`schedule_id`+`scheduled_for`)를 보여 준다.

### 입력이 같은 예약 실행의 생략

예약 실행의 소스·도구·설정이 그 예약의 직전 분석과 같으면 분석하지 않고 `skipped`로 끝낸다. 직전 분석의 보고서가 그대로 이 입력의 보고서다. 결정 기록은 A97이다. 코드: [`skip_unchanged.go`](../internal/storage/postgres/skip_unchanged.go), [`inputs.go`](../internal/worker/run/inputs.go), [`worker_inputs.go`](../cmd/codeye/worker_inputs.go).

- **언제 정하나.** 브랜치 SHA·소스 내용·도구는 워커가 소스를 확보해야 안다. 그래서 occurrence는 `enqueued`로 기록되고 run도 대기열을 거친다. 워커가 소스를 확보한 뒤, 스냅샷을 고정하기 전에 `inputs_identified`를 보내면 controller가 run 잠금과 lease 확인 아래에서 한 번 정한다. 결정은 attempt 행(`inputs_*` 열, 한 번 쓰면 바꿀 수 없음)과 이벤트 응답에 저장되어 응답을 잃거나 서비스가 다시 시작해도 같은 답이 돌아온다.
- **비교 키.** `inputs_digest`는 다음의 SHA-256이다.
  - 워커가 보낸 소스 내용 digest(스냅샷 manifest에서 시각을 뺀 canonical JSON, 파일 경로·크기·내용 hash·Git SHA)
  - 워커가 보낸 분석 환경 digest
  - run 요청 본문의 digest(profile·`source_policy`·scope)
  - 프로젝트 설정 리비전
  - 보고서 생성기 버전과 보고서 schema 버전
  - run이 시작한 [저장된 점검 목록](#점검-목록과-실행-방법의-저장)에서 사람이 마지막으로 고친 판의 번호. 사람이 고친 적이 있을 때만 넣는다. 분석이 저장한 판은 넣지 않는다. 그 판은 직전 분석의 결과라 넣으면 분석이 끝날 때마다 한 번 더 분석하게 된다([A223](decisions/stages.md#분석-단계)).
  - 분석 환경 digest는 다음을 담는다.
    - 워커 실행 파일의 SHA-256(워커가 시작할 때 실행 중인 이미지 `/proc/self/exe`에서 한 번 계산한다. 분석기 해석기·분석 지침·opengrep 규칙 같은 내장 규칙·보고서 입력이 들어 있다).
    - hello 전체에서 워커별 필드만 비운 것(설정된 도구 경로, 시작 때 확인한 분석기·도구 체인 버전과 쓸 수 없는 분석기, 시험·의존성·모델 설정)
    - 도구와 `agent.tools.browser`가 가리키는 실행 파일의 실제 경로·크기·수정 시각
    - Java classpath 목록 파일과 CA 묶음 파일의 내용 SHA-256.
    - 이 attempt에 정한 모델 설정 전체(`opencode.Config`)와 그 실행 파일 정체(서비스의 [OpenCode 사본](OPERATIONS.md#opencode-판-고정)을 부르는 attempt는 사본의 경로·크기·수정 시각 대신 사본의 릴리스와 SHA-256만 넣는다. 사본을 digest 폴더로 옮기거나 같은 파일을 다시 복사해도 키가 바뀌지 않고, 다른 파일이면 바뀐다)
    - 인증정보 파일의 경로 정보(`provider`·`base_url`·`openai_compatible`, `api_key`는 넣지 않고 있는지만)
    - native 설정 파일은 그 digest.
    - 그리고 job 전체에서 attempt마다 다른 필드(header, attempt, 자원 예약, 고정 스냅샷, run version, 보호 폴더 목록)만 비운 것(profile, scope, 모델 사용·저장소 코드·의존성 받기 허용과 서비스가 빼 둔 것, 소스 위치, PR, 발췌 판)이다.
  - hello·job·모델 설정 구조체의 새 필드는 넣을지 뺄지를 표에 정하지 않으면 시험(`TestHelloFieldsDecided`, `TestModelConfigFieldsDecided`, `TestJobFieldsDecided`)이 실패한다.
  - 워커 ID·data root·scratch 경로·lease 여유 같은 워커별 값은 넣지 않는다.
  - [Go 빌드 캐시](analyzers/go.md#go-빌드-캐시)의 위치(hello `go_build_cache_root`)와 그 캐시를 고르는 job의 `project_id`도 넣지 않는다.
  - 캐시는 결과를 바꾸지 않고, 넣으면 cold·warm과 켜고 끄기가 생략을 막는다(A105).
  - 경로로만 넣고 내용을 hash하지 않는 것은 내려받기 캐시다.
    - Go 모듈 캐시(`go.sum`이 고정한 모듈의 캐시), Maven 저장소와 Gradle home, 의존성 캐시 root가 그렇다.
  - 캐시에 없던 것은 반복되지 않는 빈칸(실패 task, `dependency_unavailable`, 통과하지 않은 시험)으로 끝나 기준이 되지 않는다.
  - 예외 하나가 Go 모듈 캐시의 프로젝트 몫이다.
    - 워커는 스냅샷의 Go 모듈마다 `go.sum`이 가리키는 모듈 버전을 운영자 모듈 캐시가 갖고 있는지(go 명령이 열어 읽을 수 있는 캐시 파일이 있는지만, 캐시 전체가 아니다)를 오프라인 모듈 사실로 적어 분석 환경 digest에 넣는다(문서 `version` 3의 `go_modules`).
    - 그래서 받기를 끈 노드에서 그 모듈이 없어 끝난 `go_modules_not_cached`는 다시 나오는 빈칸이고, 필요한 모듈이 캐시에 들어오거나 빠지면 키가 바뀐다([받기를 끈 노드의 없는 모듈](analyzers/dependencies.md#받기를-끈-노드의-없는-모듈), A112).
  - 도구 검색 경로(`tool_path`)도 경로 목록으로만 넣는다.
    - 거기서 찾는 실행 파일은 Rust 링커와 Go 분석기의 cgo 확인이 쓰는 C 컴파일러·C++ 컴파일러·pkg-config다.
    - cgo를 켠 확인을 하거나 시도하지 못한 작업의 제약(`cgo_*`)은 생략 기준이 되지 않으므로 컴파일러는 key에 넣지 않는다. 헤더와 pkg-config 파일은 넣을 수 없다([A179](decisions/analyzers.md#분석기)).
  - 대상 저장소 안의 도구 설정은 소스 내용 digest에 들어 있다.
  - 사람의 판정은 넣지 않는다.
    - 판정은 보고서를 다시 만들지 않고 화면에서 바로 적용되기 때문이다.
  - 키 앞의 판 문자열(`codeye-inputs/1`, 사람이 고친 점검 목록이 든 키는 `codeye-inputs/2`)은 controller가 더하는 구성이 바뀔 때, 분석 환경 문서의 `version`은 워커가 담는 구성이 바뀔 때 올린다.
- **기준 run.** 같은 예약이 만든 run 중 이 run보다 앞서 만들어졌고 생략되지 않은 가장 최근 run 하나다.
  - 더 앞을 찾지 않으므로 사이에 실패나 바뀐 입력이 있으면 반드시 분석한다.
  - 기준은 다음을 모두 만족해야 한다.
    - `completed`이거나 `partial`이면서 그 빈칸이 모두 같은 입력으로 다시 나올 이유다. `completed`여도 아래의 그림 없이 확인한 단계의 한계는 본다.
      - 다시 나올 이유는 [`internal/skipbasis`](../internal/skipbasis/skipbasis.go)의 허용 목록에 이름으로 적은 사유뿐이고, 목록에 없는 사유는 모두 다시 분석한다.
      - **허용 목록.**
        - 노드에 도구가 없다는 일곱 사유(`javac_unavailable`, `java_release_unavailable`, `toolchain_unavailable`, `tool_unavailable`, `gcc_analyzer_unavailable`, `linker_unavailable`, `test_tool_unavailable`, 도구 구성이 키에 있다)
        - 앞 단계가 남긴 것이 없어 하지 못한 단계(`stage_app_not_started`, `stage_nothing_handed_over`). 다시 할지는 앞 단계의 상태가 정한다
        - 도구·설정이 정하지 않은 것과 저장소 구조에서 나오는 사유
        - 의존성 받기를 허용하지 않아 건너뛴 사유
        - 모델 사용 정책 사유
        - 보고서에 코드 발췌가 없다는 `controller_holds_no_snapshot_bytes`(발췌는 같은 도구 진단과 수락된 단계 기록에서 나오므로 같은 입력이면 같다. 발췌 업로드를 잃어도 빠지는 것은 보이는 발췌뿐이고 결과는 같다. 진단이 없는 보고서에는 늘 붙는다)
        - 원인이 저장소에 있는 `go_module_unavailable`(`go.mod`를 읽을 수 없거나 replace가 모듈 밖을 가리킴, 네트워크를 쓰지 않는다)과 `java_classes_unavailable`(javac가 성공했지만 class가 없음)
        - 그리고 받기를 끈 노드의 모듈 캐시에 `go.sum`이 가리키는 모듈이 없는 `go_modules_not_cached`(그 모듈들의 캐시 상태가 키에 있다, A112)와, 받기를 끈 job의 Rust·tsc·type-aware ESLint에 패키지가 없는 `dependency_download_disabled`(노드 쪽 의존성을 읽지 않아 소스가 정한다, A252)다.
      - `analysis_artifact_missing`(성공한 필수 task의 분석 기록을 읽지 못함)은 기록을 잃은 경우와 구별할 수 없어 허용하지 않는다.
      - 목록에 적어 둔 거부 사유는
        - `dependency_failed`
        - `execution_unsupported`
        - 모델 응답의 `policy_blocked`
        - `opencode_version_unsupported`
        - `model_endpoint_not_configured`
        - 모듈 사용 가능 여부에 달린 `go_packages_unavailable`, `dependency_unavailable`, `registry_unreachable`, `model_credential_unavailable`
        - 모델 결과를 잃거나 거절한 사유 등이다.
      - 시간 초과·예산·요청 한도·모델 출력·상한·탐색 예산·lease·quota·비정상 종료 사유는 이름으로 적지 않아도 거부된다.
      - `TestSkipBasisClassifiesEveryCode`는 코드가 내보내는 사유를 모두 찾아 허용·거부 어느 쪽에도 없는 사유가 있으면 실패한다.
      - 빈칸은 두 곳에서 본다.
        - 성공하지 않은 task는 모두 `unsupported`·`skipped_policy`이면서 사유가 허용 목록에 있어야 하고, 실패·시간 초과·취소 task가 있으면 분석한다.
        - task가 모두 성공해도 보고서가 `partial`일 수 있으므로 최신 보고서 본문도 본다.
          - 빠진 것이 돌리지 못한 테스트(`stage_tests_not_run`)뿐인 보고서는 `completed`와 같이 본다. 그림 없이 한 단계의 한계만 확인하고 아래의 나머지는 확인하지 않는다([A256](decisions/stages.md#분석-단계)).
          - 한계(`limitations`)는 모두 허용 목록에 있어야 한다.
            - 명령 없이 한 단계가 있다는 `stage_held_without_commands`는 저장소 코드 실행을 허가하지 않아 못 한 단계가 있을 때만 받는다. 허가하지 않은 것은 설정이라 키에 있다.
            - 화면을 그림 없이 확인했다는 `stage_held_without_pictures`는 모델 서버가 요청을 받지 않은 것(`:model_request_refused`)만 받는다. 같은 서버는 다시 거절한다. 서버가 잠시 끊긴 것은 다음에 그림을 볼 수 있으므로 분석한다([A245](decisions/stages.md#분석-단계)).
          - 열세 단계는 모두 다음 가운데 하나여야 한다([A244](decisions/stages.md#분석-단계)).
            - `done`이나 `not_applicable`이다.
            - `partial`이나 `not_done`이지만 모델이 그렇게 끝냈다(`decided_by`가 `stage_reported`).
            - `partial`이지만 문제 재확인의 상한을 넘은 문제만 남았다(`stage_over_limit`). 상한은 제품이 정한 수라 다시 분석해도 그만큼만 따진다.
            - `partial`이지만 돌리지 못한 테스트만 남았다(`stage_tests_not_run`). 돌리지 못한 까닭은 소스, 설정, 노드의 도구에 있고 모두 키에 있다.
            - 대화를 열지 못한 조건이 허용 목록에 있다(모델 미설정, 저장소 코드 미허용 등).
          - 그래서 대화가 하나라도 끝맺지 못한 단계, 맡은 것이 남은 단계, 시간을 다 쓴 단계, 기록이 없는 단계가 있으면 분석한다. 단계의 task는 이때도 `succeeded`라 단계의 상태를 봐야 안다. `analysis`가 없는 이전 보고서에는 이 검사가 없다.
          - 시험 상태는 `passed`나 `not_run`이어야 한다(그 밖의 값은 분석).
      - 모델 기록 계보 불일치, 받지 못한 필수 artifact, 확인하지 못한 시험 실행도 한계로 나타나 분석한다.
    - 최신 보고서가 있고 그 생성기 버전이 지금과 같다.
    - 그 보고서가 `schedule_skip_max_age_hours`(기본 168시간)보다 오래되지 않았다.
    - 그 보고서를 만든 attempt의 `inputs_digest`가 이 run의 키와 같다.
      - 입력을 기록하기 전에 분석한 run은 키가 없으므로 같지 않다.
- **생략하지 않는 run.** 다음 run은 묻지 않고 분석한다. 수동 실행(웹의 "새로 분석", CLI), 다시 시도, PR·webhook 실행, 두 번째 이후 attempt, 고정 스냅샷으로 다시 실행하는 run이다.
  - 생략된 run을 다시 시도하면 새 수동 run이 생겨 분석한다. 이것이 강제 실행 경로다.
  - 워커가 사실 하나라도 구하지 못하면 이벤트를 보내지 않고 분석하며 워커 로그 `inputs_unidentified`를 남긴다. 환경 확인 실패, digest 계산 실패, Go 모듈의 `go.sum`을 읽지 못함이 그런 경우다. Go 모듈 사실을 읽지 못한 경우에는 그 원인 코드도 남긴다.
  - 모르는 것은 바뀐 것으로 본다.
- **켜고 끄기.** 관리자가 서비스 설정 `schedule_skip_unchanged`와 `schedule_skip_max_age_hours`를 바꾼다. `schedule_skip_unchanged`는 기본 켬이고, `schedule_skip_max_age_hours`는 1..8760이고 기본 168이다. 예약마다 `skip_unchanged`를 `true`·`false`·`null`로 두며 `null`이면 서비스 설정을 따른다. 예약 응답의 `skips_unchanged`가 지금 적용되는 값이다.
- **기록과 표시.** 생략된 run은 `skipped` 종료 상태이고 snapshot·task·보고서가 없다.
  - 완료로 세지 않고 이전 보고서를 복사하지 않는다.
  - run 이벤트 `inputs.identified`(결정, 기준 또는 분석 이유)와 `attempt.finished`(`basis_run_id`)가 남는다.
  - 실행 화면은 `skip`(사유, 기준 run, 그 최신 보고서 리비전)을 보이고, 실행 기록은 `basis_run_id`를 싣고, 예약 목록의 마지막 occurrence는 `run_status`와 `basis_run_id`를 싣는다.
  - 추세는 생략된 run을 점으로 그리지 않는다.
  - `codeye run list|status`는 기준 run과 그 보고서를 말한다.
  - 생략하지 않고 분석한 run은 그 이유의 코드를 attempt의 `inputs_reason`에 남긴다.
    - 내용이 아니라 코드만 담는다.
    - `not_scheduled`
    - `not_first_acquisition`
    - `switched_off`
    - `basis_missing`
    - `basis_not_finished:<상태>`
    - `basis_no_report`
    - `basis_builder_differs`
    - `basis_too_old`
    - `basis_key_missing`
    - `inputs_changed:<부분>`(digest가 다른 부분을 `source`·`environment`·`request`·`settings`·`checklist`로, 저장된 부분이 모두 같으면 `other`)
    - `basis_task_not_repeatable:<task 상태>:<사유>`
    - `basis_report_not_repeatable:<보고서 쪽 이유>`(`limitation:<코드>`, `stage:<단계>:<규칙>`, `stages_missing`, `tests_<상태>` 등)
    - 그리고 결정 없이 스냅샷을 고정한 run의 `inputs_unknown`.
  - 실행 화면 API의 `inputs_reason`, 예약 목록 마지막 occurrence의 `inputs_reason`, `codeye run status`(예약 run의 `inputs   analysed, not skipped: <코드>`)가 이를 보여 예약이 왜 계속 분석하는지 알 수 있다.
- **한계.** 실행 파일의 같은 크기·같은 수정 시각 교체는 알아차리지 못한다(도구 버전은 시작 때 확인한 값이다).
  - 도구 경로와 수정 시각이 키에 있으므로 연이은 예약 실행이 도구를 따로 설치한 다른 노드에 배정되면 보통 생략하지 않는다.
  - `dependency_unavailable`(의존성을 받았는데도 모듈이 없음, 기록된 오프라인 모듈 사실로 설명되지 않는 모듈 오류, 저장소 안의 없는 파일)은 실패 task로 끝나므로 이 사유가 나오는 프로젝트의 예약 실행은 입력이 같아도 생략되지 않는다.
  - 받기를 끈 노드의 프로젝트는 Go는 `go_modules_not_cached`(A112), Rust와 TypeScript는 `dependency_download_disabled`(A252)로 끝나 생략될 수 있다.
  - 허용 목록은 좁으므로 다시 나오는 사유인데도 목록에 없어 생략하지 않는 경우가 있다.
  - 저장소 밖의 입력(원격 의존성 저장소의 새 버전, 내려받기 캐시의 내용, 모델 공급자 쪽 모델 교체)은 키에 없다.
  - 기본 최대 나이 7일이 이 차이를 한정한다.
  - 모델의 판단은 같은 입력에서도 결과가 달라질 수 있으며, 생략은 같은 입력의 분석을 되풀이하지 않는다는 선택이다.
  - 생략한 run은 확보한 스냅샷 사본을 그 자리에서 지우고, 지우지 못하면 워커 로그에 `skipped_snapshot_not_removed`를 남긴 채 노드 보존 정리가 회수한다.

### 예약 데이터

- `schedules`: 정의, 버전, `next_at`, 소프트 삭제. 행 삭제는 거부한다.
- `schedule_occurrences`: 상태 `pending`, `enqueued`, `skipped`, `coalesced`, `cancelled`와 사유, `missed_from`, 결정 시각. 결정 뒤 불변이며 삭제·truncate를 거부한다. 예외는 프로젝트 삭제 하나로, 그 트랜잭션 안에서 그 프로젝트의 행만 지울 수 있다(A83).
- `runs.schedule_id`·`scheduled_for`: 쌍 CHECK, occurrence 외래키, 불변. NULL이면 수동 run이다.
- 백업 복원 뒤에도 대기 run, 예약, 이미 만든 occurrence는 그대로라서 같은 occurrence가 다시 만들어지지 않는다.
