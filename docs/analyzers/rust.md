# Rust 분석기

컴파일 검사 cargo check와 린트 Clippy를 실행하는 법이다. 모든 분석기가 함께 따르는 규칙과 도구 설정은 [정적 분석기](../ANALYZERS.md)에 있다.

**차례**: [도구와 rustup proxy 거부](#도구와-rustup-proxy-거부) · [Rust 환경](#rust-환경) · [저장소 Cargo 설정과 features·target](#저장소-cargo-설정과-featurestarget) · [링커와 `--toolchain-path`](#링커와---toolchain-path) · [오프라인 의존성](#오프라인-의존성) · [Rust 계획](#rust-계획) · [Rust 실행과 lint 수준](#rust-실행과-lint-수준) · [unsafe·panic lint](#unsafepanic-lint) · [Rust 규칙 문맥과 억제](#rust-규칙-문맥과-억제) · [Rust 결과 판정](#rust-결과-판정) · [위치, 처리 파일, build script](#위치-처리-파일-build-script)

## Rust 팩

cargo check(기준)와 clippy(추가 깊이)는 build script `build.rs`, proc macro, 저장소 Cargo 설정을 사용할 수 있어 `RepositoryCode=true`다. [저장소 코드 실행 허가](../ANALYZERS.md#저장소-코드-실행-허가)를 적용한다. 기준 분석이 허가 문제로 `unsupported`이면 보고서는 `partial`(`required_task_not_succeeded`)이다.

빌드 구성에서 rustdoc 참조를 검사하는 `cargo-doc`은 [문서 참조와 오류 반환 검사](../ANALYZERS.md#문서-참조와-오류-반환-검사)에서 다룬다.

### 도구와 rustup proxy 거부

- `--cargo`는 toolchain의 실제 `cargo`, `--clippy`는 같은 디렉터리의 `cargo-clippy`다. `--clippy`만 주면 clippy는 `toolchain_not_configured`, 두 경로가 다른 toolchain 디렉터리면 `invalid_config`(`tool_unavailable`)다. `rustc`는 cargo 옆의 실제 바이너리다.
- **rustup proxy는 받지 않는다.** proxy는 저장소의 `rust-toolchain.toml`이 toolchain을 고르게 하고 없는 toolchain을 내려받을 수 있다. 경로를 해석한 결과가 `cargo`가 아니거나 같은 디렉터리에 `rustup`이 있으면 거부한다. env.discover도 거부한 경로를 실행하지 않는다.
- 실제 바이너리를 쓰므로 `rust-toolchain.toml`은 효과가 없고, 있으면 `rust_toolchain_file_ignored`를 남긴다.
- `rust`는 env.discover 런타임 이름으로 예약되어 있어 도구 이름은 `cargo`·`clippy`다.

워커를 한 번 준비하는 동안 같은 경로의 `rustc -vV`와 `cargo --version`이 모두 성공하고 출력과 정리가 확인되면 Cargo 검사기·Clippy·rustdoc이 버전 결과를 함께 쓴다. Clippy 자체 버전과 rustdoc 설치 여부는 각각 확인한다. 실패한 조건은 다음 검사에서 새로 확인한다. 새 워커, 실제 분석 실행, 도구별 개별 확인은 다시 실행한다([A278](../decisions/execution.md#소스와-실행)).

### Rust 환경

환경은 명시적이고 상속하지 않는다.

| 변수 | 값 |
|---|---|
| `PATH` | toolchain bin 디렉터리, 이어서 `--toolchain-path`의 실제 절대 디렉터리(toolchain 디렉터리와 같은 것은 뺀다). 의존성 받기(`cargo fetch`)는 toolchain bin 디렉터리 하나 |
| `RUSTC` | 그 디렉터리의 rustc 절대 경로 |
| `CARGO` | 운영자가 지정한 cargo(cargo-clippy가 부름) |
| `CARGO_HOME`, `CARGO_TARGET_DIR` | task scratch의 빈 디렉터리 |
| `CARGO_NET_OFFLINE=true` + `--offline --locked` | 내려받지 않음 |
| `CARGO_BUILD_TARGET` | `rustc -vV`의 host triple |
| `RUSTC_WRAPPER`, `RUSTC_WORKSPACE_WRAPPER` | 빈 값(저장소가 정한 wrapper를 실행하지 않음) |
| `CARGO_TARGET_<HOST>_LINKER` | `--toolchain-path`에서 찾은 `cc` 절대 경로(찾은 경우만) |
| `CARGO_TERM_COLOR=never`, `CARGO_TERM_PROGRESS_WHEN=never`, `CARGO_INCREMENTAL=0`, `LANG=C.UTF-8` | 결정적 출력 |

`RUSTFLAGS`는 주지 않는다. 환경의 `RUSTFLAGS`는 저장소 `build.rustflags`를 통째로 대체하기 때문이다.

### 저장소 Cargo 설정과 features·target

cargo는 작업 디렉터리의 조상마다 `.cargo/config.toml`(옛 이름 `.cargo/config`)을 읽는다.

- 읽는 곳은 모듈 디렉터리와 스냅샷 안 조상, 작업 사본 위의 디렉터리들(노드 data·scratch와 그 조상), 빈 scratch인 `CARGO_HOME`이다.
- clippy의 `clippy.toml`도 조상에서 읽는다.

- 환경이 설정 파일보다 우선하는 키만 고정한다.
  - `CARGO_TARGET_DIR`은 `build.target-dir`보다, `CARGO_BUILD_TARGET`은 `build.target`보다, 빈 `RUSTC_WRAPPER`는 `build.rustc-wrapper`보다 앞선다.
  - 그래서 target은 항상 host, wrapper는 항상 없음이다(`host_target_only`, `rustc_wrapper_overridden`).
- **features와 target은 기본 feature와 host target 하나다**(`default_features_only`, `host_target_only`).
  - `--all-features`는 쓰지 않는다. 서로 배타적인 feature와 선택 의존성이 오프라인에서 구해지지 않는 경우가 흔하기 때문이다.
  - 다른 조합·교차 target은 계획하지 않는다.
  - 명시 `--target`이면 cargo 문서상 `rustflags`가 build script·proc macro에 적용되지 않는다. 그래서 그 부분에 `rustflags`가 필요한 저장소는 다르게 빌드될 수 있다.
- 그 밖의 설정(`rustflags`, `[env]`, `[alias]`, `[lints]`, profile)은 저장소 것을 따르고 규칙 문맥에 기록한다.

### 링커와 `--toolchain-path`

- rustc는 build script와 proc macro를 링크하려고 `cc`를 PATH에서 찾는다.
- 분석기 생성 시 한 번 `--toolchain-path`의 절대 디렉터리에서 실행 가능한 `cc`를 찾아 그 절대 경로를 host linker 변수로 준다.
- build script는 링크된 뒤 실행되면서 다시 C 도구를 이름으로 찾는다(`cc` crate는 `cc`·`ar`를, 어셈블러가 필요하면 `as`를 부른다).
  - 그래서 cargo check·clippy·rustdoc의 자식 PATH는 toolchain 디렉터리 뒤에 `--toolchain-path`의 디렉터리를 붙이고 `build_scripts_used_toolchain_path`를 남긴다([도구 경로](../ANALYZERS.md#도구-경로)).
  - 이 PATH가 없으면 C 코드를 빌드하는 build script가 있는 crate가 모두 `build_script_failed`가 된다.
- 찾지 못하면 링크가 필요한 작업만 `failed`/`linker_unavailable`(configuration_error)이고 build script·proc macro가 없는 crate는 그대로 분석된다.
- 사용하면 `linker_from_toolchain_path`를 남긴다.
- 이 `cc`는 버전을 식별하지 않는다.
- Windows는 이 조회를 하지 않으므로 build script가 있는 crate는 `linker_unavailable`일 수 있다.

### 오프라인 의존성

- 의존성 받기가 없으면 `CARGO_HOME`은 scratch의 빈 디렉터리이고 cargo는 오프라인에서도 여기에 캐시를 쓴다.
- 운영자 레지스트리 캐시를 주는 방식은 없다.
- 의존성은 다음으로만 구한다.
  - 경로 의존성.
  - 저장소가 `cargo vendor`로 둔 소스와 그 source replacement 설정 `[source.crates-io] replace-with`.
- `deps.rust`가 받았으면 그 `CARGO_HOME`을 쓴다([Rust 의존성 받기](dependencies.md#rust-의존성-받기)).
- 스냅샷 안 디렉터리로의 source replacement는 자료로 허용한다.
- 저장소의 `[registries]`·`[net]`·`[http]`가 네트워크를 가리켜도 `--offline`과 `CARGO_NET_OFFLINE=true`가 막는다.
- 레지스트리 의존성의 소스가 없으면 `dependency_unavailable`(받기를 끈 job은 `dependency_download_disabled`)이고 아무것도 내려받지 않는다.
- 받은 crate가 없을 때 `offline_scratch_cargo_home`을 남긴다.

### Rust 계획

- [작업 공간과 별도 앱](../decisions/analyzers.md#분석기)(A276)마다 한 작업을 계획한다. 스냅샷에 고정한 `Cargo.toml`로 의존성 받기·검사·테스트가 같은 경계와 모듈 번호를 구한다. 계획할 때 Cargo를 실행하지 않는다.
  - 상위가 작업 공간을 선언하지 않은 일반 패키지이면 그 안의 독립 패키지를 따로 실행한다. 하위가 자체 `[workspace]`를 선언해도 별도 대상이다.
  - 작업 공간과 멤버는 `--workspace`로 함께 실행한다. `members`에 직접 적지 않은 경로 의존성도 멤버일 수 있다. `workspace.exclude`가 지정한 디렉터리나 그 아래는 분리하되, 멤버 경로를 직접 적었거나 하위의 `package.workspace`가 상위를 가리키면 분리하지 않는다. 제외 경로에 글로브를 적용하지 않는다.
  - 각 소스는 가장 가까운 독립 루트에 한 번만 센다. 범위 밖의 중첩 앱은 상위의 검사 파일이나 린트 설정에 넣지 않는다. `vendor`·`node_modules`·`target`과 숨은 디렉터리·시험 자료를 건너뛴다.
- 중첩을 확인할 때 읽는 설정은 한 파일 1 MiB, 계획 한 번에 32 MiB까지다. 설정을 읽거나 확인할 수 없거나 소속이 모호하면 기존의 상위 범위에 둔다. 읽히지 않은 소스는 `files_unlisted`와 `rust_files_not_compiled`로 남는다.
- 경로 범위는 범위와 겹치는 모듈의 작업만 만든다.
  - cargo는 패키지 단위로만 범위를 줄이므로 모듈 전체를 컴파일한다. 범위 밖 진단은 버리고 `observations_outside_scope_omitted`를 남긴다.
  - 처리 파일과 `files_in_scope`도 범위 안만 센다.
- 범위에 `.rs`가 있는데 모듈이 없으면 `cargo-check` 자리 작업 하나(필수, `RepositoryCode=false`)가 `unsupported`(`cargo_manifest_missing` 또는 `scope_has_no_cargo_package`)로 끝난다.
  - `RepositoryCode=false`인 이유는 허가 사유가 진짜 사유를 가리지 않게 하기 위해서다.
  - clippy는 이 경우 아무것도 계획하지 않는다.

### Rust 실행과 lint 수준

```text
cargo check --offline --locked --message-format=json --workspace --all-targets
cargo-clippy clippy --offline --locked --message-format=json --workspace --all-targets -- --cap-lints warn -W clippy::undocumented_unsafe_blocks -W clippy::multiple_unsafe_ops_per_block -W clippy::panic_in_result_fn -W clippy::unwrap_in_result -W clippy::todo -W clippy::unimplemented
```

- 실행 순서는 `rustc.version`(`rustc -vV`) → `cargo.version` → `clippy.version`(clippy만) → `cargo.check` 또는 `clippy.check`다.
  - 아래 재실행이 있으면 그 뒤에 `cargo.check.targets`·`clippy.check.targets`가 온다.
  - 모듈 `Cargo.toml`은 실행 전에 manifest SHA-256과 대조한다.
- `--all-targets`는 라이브러리, 바이너리, 통합 시험, 예제, 벤치, 단위 시험 하니스를 모두 검사한다. 개발 의존성도 오프라인으로 구해져야 한다. 같은 소스가 두 번 컴파일되어 같은 진단이 두 번 나오므로 코드·수준·위치·메시지가 같은 진단은 합치고 `duplicate_diagnostics_merged`를 남긴다.
- **시험·벤치·예제 대상만 컴파일되지 않으면 그 종류를 빼고 다시 실행한다.**
  - 조건은 다음이 모두 맞는 것이다.
    - 첫 실행이 exit 101로 끝났고 stdout을 끝까지 읽었다.
    - lint가 아닌 컴파일 오류가 모두 대상 종류 `test`·`bench`·`example`인 대상에서 났다.
    - stderr가 의존성·lockfile·linker·build script·toolchain 같은 다른 원인을 말하지 않는다.
  - 그러면 실패한 종류만 뺀 대상 플래그(`--lib --bins --tests --benches --examples` 중 남은 것)로 한 번 더 실행한다.
  - 예: 안정 toolchain에서 `#![feature]`를 쓰는 nightly 전용 벤치(E0554).
  - 재실행은 새 `CARGO_TARGET_DIR`을 쓴다.
    - 실패한 대상이 남긴 dep-info가 처리 파일로 읽히지 않게 하기 위해서다.
  - 결과는 재실행의 판정이다.
    - 한계 `failing_target_kinds_excluded`를 남긴다.
    - `target.properties.excluded_target_kinds`에 뺀 종류, `targets`에 남은 선택을 적는다.
    - `rule_pack.selection`에는 `--all-targets` 대신 남은 플래그를 적는다.
  - 뺀 대상의 소스는 처리 파일이 아니어서 `rust_files_not_compiled`로 보인다.
  - `--tests`를 빼면 라이브러리의 `#[cfg(test)]` 코드도 검사하지 않는다.
  - 첫 실행의 원시 stream은 실행 기록으로 남는다.
  - 오류가 하나라도 배포 대상(lib·bin·build script·proc macro)에 있으면 재실행하지 않고 `package_errors`다.
  - [A69](../decisions/analyzers.md#분석기)
- **clippy는 `cargo-clippy clippy`로 직접 실행한다.** `cargo clippy`는 외부 하위 명령이라 저장소 `[alias] clippy = ...`가 가릴 수 있다. 내장 명령 `check`는 alias로 가릴 수 없다.
- **rustc 진단 중복 제거.** clippy는 rustc 진단도 함께 내므로 clippy 작업은 코드가 `clippy::`로 시작하는 진단만 남긴다(`rustc_diagnostics_excluded`). clippy 출력의 rustc 진단 집합은 cargo check 관찰 집합과 같다.
- **deny lint.**
  - deny가 기본인 lint(rustc `overflowing_literals`, clippy correctness 그룹)가 있으면 exit 101이고 의존 crate가 컴파일되지 않는다.
  - cargo check에서 lint 이름 코드의 `error`는 관찰(`raw_severity=error`)로 남긴다. 작업은 `failed`/`lints_denied`이고 처리 파일은 주장하지 않는다.
  - 저장소가 `-D warnings`나 `#![deny(warnings)]`를 쓰면 경고가 있는 한 cargo check는 실패한다.
  - clippy는 `--cap-lints warn`으로 수준을 낮춰 correctness lint가 실패한 작업에 갇히지 않게 한다(`cap_lints_warn`).

### unsafe·panic lint

clippy 작업은 allow-by-default인 여섯 lint를 `-W`로 켠다. 소스의 `#[allow]`는 그대로 이긴다.

| lint | 주제 | 범주 |
|---|---|---|
| `clippy::undocumented_unsafe_blocks` | `// SAFETY:` 설명 없는 unsafe 블록 | security |
| `clippy::multiple_unsafe_ops_per_block` | unsafe 블록 하나에 위험 연산 여럿 | security |
| `clippy::panic_in_result_fn` | `Result`를 돌려주는 함수 안의 panic | error_handling |
| `clippy::unwrap_in_result` | `Result`를 돌려주는 함수 안의 unwrap/expect | error_handling |
| `clippy::todo`, `clippy::unimplemented` | 남겨진 `todo!()`·`unimplemented!()` | error_handling |

- 기본으로 켜진 `clippy::missing_safety_doc`과 rustc `unsafe_op_in_unsafe_fn`은 그대로 보고된다.
- `unwrap_used`·`expect_used`·`panic`·`indexing_slicing` 같은 restriction lint는 켜지 않는다. 시험 코드의 unwrap까지 보고해 출력의 대부분이 되기 때문이다.
- 범주는 직접 유지하는 표(`categoryOf`)로 정한다. 표에 없는 lint는 maintainability, rustc 오류 코드는 correctness다. 새 lint는 표를 고칠 때까지 maintainability로 보인다.

### Rust 규칙 문맥과 억제

| 필드 | cargo check | clippy |
|---|---|---|
| 규칙 팩 | `codeye-rust-cargo-check` v1 | `codeye-rust-clippy` v1 |
| selection | `--workspace`, `--all-targets` | 같음 + `--`, `--cap-lints`, `warn`, `-W <lint>`×6, `keep:clippy::*` |
| `repository_config` | `honored` | `honored` |
| `config_files` | 읽은 설정 파일, 열거할 수 없으면 `null` | 같음 + `clippy.toml` |
| `source_suppressions` | `honored` | `honored` |

- `config_files`에 적는 파일:
  - 스냅샷 안의 모듈 디렉터리와 조상의 `.cargo/config.toml`·`.cargo/config`.
  - `[lints]`·`[workspace.lints]` 표가 있는 `Cargo.toml`. 표가 없는 `Cargo.toml`은 적지 않는다. 버전·의존성 변경이 규칙 문맥 변경으로 보이지 않게 하기 위해서다.
  - clippy만: 모듈 아래와 조상의 `clippy.toml`·`.clippy.toml`.
  - `edition`, `rust-version`, `[profile]`, `[package.metadata]`는 기록하지 않는다. 그래서 이것만 바뀌면 사라진 finding이 해결로 보일 수 있다.
- **작업 사본 위의 설정은 열거할 수 없다.** 실행 뒤 작업 사본 위 모든 조상에서 위 설정 파일을 검사한다. 조상은 이름 그대로의 경로와 symlink를 해석한 경로 둘 다다. 하나라도 있거나 확인할 수 없으면 `config_files=null`과 `external_cargo_config_present`·`repository_config_not_enumerated`를 남긴다.
- **소스 안 억제는 `honored`다.** `#[allow(...)]`가 숨긴 진단은 어떤 옵션으로도 억제됨으로 표시되어 나오지 않는다(`--force-warn`은 일반 경고로 내고 억제 표지가 없다). 사라진 Rust finding은 언제나 `absent_unverified`다.
- **stderr는 실패한 실행의 설명으로만 쓴다.** 종료 코드 0과 성공한 `build-finished`는 stderr가 무엇을 인용하든 성공이다. 0이 아닌 종료에서만 첫 열이 `error`인 cargo 자신의 줄을 사유 분류에 쓴다. `warning:` 줄(build script의 `cargo:warning=`)과 들여 쓴 줄은 증거가 아니다.

### Rust 결과 판정

경고만 있어도 exit 0, 오류가 있으면 101이다. 종료 코드와 stdout 마지막 `build-finished` 레코드가 일치해야 한다. stderr 문구 분류는 cargo 버전의 문구에 묶여 있어 문구가 바뀌면 `cargo_failed`로 떨어지며 성공이 되지 않는다.

| 관측 | 결과 |
|---|---|
| exit 0, `build-finished` 하나·`success:true`, 레코드 완독, 도구 오류·drift 없음, 처리 파일 있음 | succeeded |
| exit 0인데 `build-finished`가 없거나 `success:false` | failed / `build_exit_mismatch` |
| exit 101 + 컴파일 오류(코드 `E####`·코드 없음) | failed / `package_errors`, 오류는 `tool_errors`, 관찰 보존 |
| exit 101 + 컴파일 오류가 모두 시험·벤치·예제 대상 | 그 종류를 뺀 재실행의 판정, `failing_target_kinds_excluded` |
| exit 101 + lint 이름 코드의 `error`만 | failed / `lints_denied`, 관찰 보존 |
| exit 101 + 오프라인 의존성 없음 | failed / `dependency_unavailable`(configuration_error). 받기를 끈 job에서 레지스트리나 Git의 crate만 없으면 unsupported / `dependency_download_disabled`([받기를 끈 노드의 없는 모듈](dependencies.md#받기를-끈-노드의-없는-모듈)) |
| `--locked`인데 Cargo.lock 없음 / 갱신 필요 | failed / `lockfile_missing` / `lockfile_outdated`(configuration_error) |
| `linker 'cc' not found` | failed / `linker_unavailable`(configuration_error) |
| Cargo.toml 파싱 실패 | failed / `manifest_invalid`(configuration_error) |
| `rust-version`이 rustc보다 높음 | failed / `toolchain_unavailable`(configuration_error) |
| `failed to run custom build command` | failed / `build_script_failed` |
| rustdoc의 `document output filename collision`(같은 이름의 crate 둘을 문서화) | 각 쌍에서 디렉터리가 더 깊은 패키지를 `--exclude`로 뺀 재실행의 판정, `doc_colliding_packages_excluded`. 쌍을 읽지 못하거나 다른 원인이 함께 있으면 failed / `doc_output_collision`(configuration_error) |
| 그 밖의 종료 코드, 101인데 설명 없음 | failed / `cargo_failed` |
| 버전 출력 미인식 | failed / `tool_version_unrecognized` |
| stdout 잘림·손상·알 수 없는 레코드 | failed / `output_truncated`·`output_unparsed` |
| 성공이지만 범위의 소스를 하나도 컴파일하지 않음 | unsupported / `no_analyzable_crates` |
| 실행 뒤 작업 사본이 manifest와 다름 | failed / `workspace_drift` |

### 위치, 처리 파일, build script

- 진단의 primary span을 쓴다. cargo는 작업 디렉터리 기준 상대 경로(밖은 절대 경로)를 주며 모듈 디렉터리 기준으로 스냅샷 경로에 매핑한다. `[REDACTED]/`로 시작하는데 manifest에 없으면 scratch·toolchain·생성 파일로 보고 `outside_snapshot`이다.
- rustc `column_start`는 문자 수이므로 스냅샷 줄을 읽어 byte 열로 바꾼다(BOM·CRLF 처리).
- 처리 파일은 성공한 task에 한해 센다. fresh `CARGO_TARGET_DIR` 아래 모든 dep-info(`*.d`)가 나열한 소스 중 manifest에 있는 `.rs`와 범위의 교집합이다.
  - 컴파일되지 않은 파일(비멤버 crate, 비활성 feature·cfg)은 빠진다.
  - dep-info를 읽지 못하거나 20,000개·128 MiB를 넘으면 성공이 아니다(`no_analyzable_crates`).
- crate 상태는 `analyzed_clean`, `analyzed_with_findings`, `failed_compile`이다(`coverage.unit=crate`).
- 코드와 위치가 있는 `warning`·`error`만 관찰이다. 없으면 버리고 `diagnostics_without_location_omitted`를 남긴다. 부가 span과 자식 진단 위치는 `related`, 제안 수정 수는 `suggested_fix_count`다.
- `build-script-executed` 레코드가 있으면 `build_script_executed`, proc-macro artifact가 있으면 `proc_macro_executed`를 남기고 `Composite.Run`이 `repository_code_executed`를 더한다.
- 실행 뒤 모듈의 `.rs`·`Cargo.toml`·`Cargo.lock`·Cargo 설정·`clippy.toml`을 manifest와 다시 대조한다. build script가 소스를 고쳐 쓰면 `workspace_drift`로 실패한다.
- 허가 아래의 build script·proc macro는 노드 계정이 읽을 수 있는 파일을 읽고 `cargo:warning` 등으로 출력할 수 있다.
  - cargo JSON(`rendered` 포함)은 실행 stream으로 저장된다.
  - 스냅샷 밖 위치의 진단은 위치 없는 관찰로 남지만 원시 stream까지 거르지는 않는다.
  - build script는 분리된 자식을 만들 수 있으며 그 위험은 허가 범위 안에 있다.
  - 신뢰 경계가 다른 저장소에는 허가를 주지 않거나 별도 계정·노드를 쓴다.
