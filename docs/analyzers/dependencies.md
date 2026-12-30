# 의존성 준비

분석기가 읽을 라이브러리를 분석 전에 언어별로 받는 법이다. 모든 분석기가 함께 따르는 규칙과 도구 설정은 [정적 분석기](../ANALYZERS.md)에 있다.

**차례**: [Go 의존성 받기](#go-의존성-받기) · [Rust 의존성 받기](#rust-의존성-받기) · [JS/TS 의존성 받기](#jsts-의존성-받기) · [Python 의존성 받기](#python-의존성-받기) · [Java 의존성 받기](#java-의존성-받기) · [받기를 끈 노드의 없는 모듈](#받기를-끈-노드의-없는-모듈) · [의존성 받기의 한계](#의존성-받기의-한계)

## 의존성 준비

`deps.*` task는 분석기가 읽을 의존성을 분석 전에 모듈마다 받는다. 흐름·캐시·예산·기록과 프로젝트 선택은 [의존성 준비](../ARCHITECTURE.md#의존성-준비)를 따른다(결정 A42, A43, A44, A151).

- 각 task는 그 의존성을 읽는 분석기와 같은 모듈 계획을 쓴다.
- Rust·JS/TS·Python·Java는 그 분석기를 이 노드에서 쓸 수 없으면 `no_dependency_consumer`로 건너뛴다.
- 받는 도구는 분석기가 아니다.
  - go·cargo는 분석기의 toolchain(`--go`, `--cargo`)이다.
  - npm·pnpm·yarn·uv·python은 패키지 관리자 플래그이며 hello의 `dependencies.package_managers`로 워커에 간다(`deps.ManagerFlags`).
  - Java는 받는 도구가 없고 워커가 POM을 읽어 직접 내려받는다.

| 생태계 | task | 받는 도구 | 저장소 코드 실행 허가 | 받은 것의 위치 | 읽는 분석기 |
|---|---|---|---|---|---|
| Go | `deps.go` | `--go` | 필요 없음 | 공유 캐시 `go/mod` | go vet, Staticcheck, errcheck |
| Rust | `deps.rust` | `--cargo` | 필요(분석기가 build script를 실행한다) | 공유 캐시 `rust/cargo` | cargo check, clippy |
| JS/TS | `deps.javascript` | `--node`와 `--npm`·`--pnpm`·`--yarn` | 필요 없음(lifecycle script 없이 설치) | attempt 실행 사본의 `node_modules` | tsc, type-aware ESLint |
| Python | `deps.python` | `--python`, `--uv` | 필요 없음(wheel만) | 고정이면 공유 `python/trees/<key>`, 아니면 attempt 트리 | mypy, pyright |
| Java(Maven) | `deps.java` | 없음(워커가 POM을 읽고 HTTP로 받는다) | 필요 없음(build 도구와 플러그인을 실행하지 않는다) | 공유 캐시 `java/repository`(Maven 저장소 배치) | SpotBugs |

### Go 의존성 받기

`deps.go`·`deps.go.mNN` task가 go vet과 같은 모듈 계획으로 모듈마다 의존성을 받는다([의존성 준비](../ARCHITECTURE.md#의존성-준비)). go vet·Staticcheck·errcheck는 그 뒤에도 `GOPROXY=off`로 실행하고 받은 캐시만 읽는다.

- 명령: 실행 사본의 모듈 디렉터리에서 `go version`, `go mod edit -json <사본>`, `go mod download -json -modfile=<사본>`.
  - 사본은 attempt의 task 디렉터리에 복사한 `go.mod`·`go.sum`이다. 그래서 받기가 go.mod·go.sum을 고치더라도 실행 사본과 snapshot은 그대로이고 go vet의 drift 검사가 유지된다.
  - 실행 전에 두 파일 hash를 manifest와 대조한다. 받은 뒤 실행 사본의 두 파일이 바뀌었으면 `workspace_drift`다.
- 환경: `GOENV=off`, `GOWORK=off`, `GOTOOLCHAIN=local`, `GOFLAGS=-mod=readonly -modcacherw`, `CGO_ENABLED=0`, `GOVCS=*:off`, `GOMODCACHE=<받기 캐시>/go/mod`, task별 `GOCACHE`·`GOPATH`, telemetry 끔.
- `GOPROXY`:
  - 운영자 모듈 캐시(`--go-mod-cache`)의 `cache/download`에 모듈 파일(`.mod`·`.zip`)이 있으면 `file://` 출처를 맨 앞에 둔다. 이 출처는 읽기만 하고 한계 `seeded_from_operator_cache`를 남긴다.
  - 그 뒤에 운영자 `GOPROXY`(기본 `https://proxy.golang.org`)에서 `direct`·`off`를 뺀 목록이 온다. 목록이 비면 `off`다.
  - VCS에서 직접 받지 않는다.
- `GOSUMDB`는 운영자 값, 없으면 `sum.golang.org`다.
- 비공개 모듈:
  - 운영자의 `GOPRIVATE`·`GONOPROXY`·`GONOSUMDB`를 그대로 넘기므로 비공개 모듈은 공개 proxy와 checksum DB에 묻지 않는다.
  - 운영자 캐시에 이미 있는 비공개 모듈은 받기 캐시로 복사해 쓰고 한계 `private_modules_seeded`를 남긴다. 없으면 `private_module_not_fetched`로 끝난다.
  - URL에 인증정보(`user:token@`)가 든 `GOPROXY`·`GOSUMDB`는 넘기지 않는다. 탐지는 그 값을 `off`로 바꾸고 공개 proxy로 대신 받지 않는다. 설정과 플래그는 그런 값을 거부한다.
  - 인증이 필요한 proxy는 지원하지 않는다.
- 받을 것이 없음: `vendor/modules.txt`가 있으면 `vendored_dependencies`, `require`가 없으면 `no_dependencies`(둘 다 `skipped_policy`). 스냅샷 밖 `replace`는 go vet과 같이 `replace_outside_snapshot`이다.
- 캐시: 공유 캐시 key `go/mod`. 모듈 zip과 푼 트리 모두 크기 상한과 cache 저장 영역에 센다.
- 사유:
  - `module_not_on_proxy`: 일부 모듈만 실패하면 `partial`.
  - `go_sum_incomplete`: go.sum 사본이 받는 도중 바뀌었다. go.sum에 없는 항목이 있다는 뜻이고 go vet은 `-mod=readonly`로 실패한다.
  - `toolchain_unavailable`: go.mod가 노드 go보다 높은 버전을 요구한다.
  - `package_manager_not_configured`: `--go`가 없다.
  - `checksum_mismatch`, `go_mod_unreadable`, `snapshot_integrity_failed`, `workspace_drift`, `private_module_not_fetched`, `registry_unreachable`와 공통 사유.
- 오프라인 모드(`--offline`):
  - 운영자 proxy가 없으면 운영자 모듈 캐시만 읽고, 캐시에 없는 모듈은 `failed`(`offline_no_registry_configured`, `failed_items`에 그 모듈과 `module_not_on_proxy`)다.
  - 캐시도 proxy도 없으면 `skipped_policy`다.
  - `go_proxy`가 `off`이면 받기를 시작하지 않고(`skipped_policy`) 같은 사유다.
  - checksum DB를 정하지 않았으면 `GOSUMDB=off`다.
  - 오프라인에서 JS/TS는 레지스트리가 없을 때, Python은 index가 없을 때, Rust는 항상 받지 않고 같은 사유로 `skipped_policy`다([오프라인 모드](../OPERATIONS.md#오프라인-모드)).
  - `--ca-bundle`을 주면 모든 관리자 실행에 CA 변수가 붙는다([운영자 CA](../OPERATIONS.md#운영자-ca)).
- stderr는 사유를 정하는 데만 쓰고 받기 캐시 경로는 마스킹한다.

### Rust 의존성 받기

`deps.rust`·`deps.rust.mNN` task가 cargo check와 같은 모듈 계획으로 모듈마다 crate를 받는다([의존성 준비](../ARCHITECTURE.md#의존성-준비)). cargo check·clippy는 그 뒤에도 `--offline`·`CARGO_NET_OFFLINE=true`로 실행하고 받은 `CARGO_HOME`만 읽는다.

- **허가.** cargo는 받는 동안 저장소 Cargo 설정(`.cargo/config.toml`)을 읽고, 받은 crate를 쓰는 cargo check·clippy는 build script를 실행한다.
  - 그래서 저장소 코드 실행 허가(`codeye up`의 에이전트는 프로젝트의 "저장소의 빌드 스크립트 실행"과 관리자 스위치)가 없으면 아무것도 시작하지 않고 `skipped_policy`/`dependency_consumers_not_allowed`다.
  - `--cargo`가 없으면 `package_manager_not_configured`다.
  - cargo check를 쓸 수 없으면 `no_dependency_consumer`다.
  - source replacement로 vendor 디렉터리를 쓰면 `vendored_dependencies`다.
  - `Cargo.lock`에 레지스트리·git crate가 없으면 `no_dependencies`다.
- **명령.** 실행 사본의 모듈 디렉터리에서 `rustc -vV`, `cargo --version`, `cargo generate-lockfile`(`Cargo.lock`이 없을 때만), `cargo fetch --locked --target <host>`.
- **환경.** cargo check와 같다. `RUSTUP_TOOLCHAIN` 없이 운영자 toolchain을 쓰고 `CARGO_TARGET_DIR`는 task별이다. `CARGO_HOME=<받기 캐시>/rust/cargo`이며 `CARGO_NET_OFFLINE`만 뺀다.
- **lockfile 없음.** `generate-lockfile`이 버전을 고른다(한계 `dependency_versions_not_pinned`).
  - 만든 `Cargo.lock`은 task 디렉터리에 옮겨 두고 실행 사본에서는 지운다.
  - cargo check·clippy·cargo doc·기존 테스트는 각각 실행하는 동안만 그 파일을 해당 모듈 디렉터리에 두고 `--locked`로 읽은 뒤 지운다. 작업 사본에 이미 다른 파일이 생기면 덮어쓰지 않고 `workspace_drift`로 남긴다.
  - 외부 의존성이 없어 `no_dependencies`로 끝나도 버전을 정하며 만든 파일을 같은 시도의 같은 모듈에서 쓴다. 이때 캐시는 비어 있고 내려받은 수는 0이다.
  - 파일이 없으면 기록을 쓰지 않은 것처럼 실행한다.
- **캐시.** 공유 캐시 key `rust/cargo`. 레지스트리 색인·crate 파일·푼 소스가 크기 상한과 cache 저장 영역에 센다. 받은 뒤 `Cargo.toml`·`Cargo.lock`이 바뀌었으면 `workspace_drift`다.
- **분석기.** cargo check·clippy는 기록이 `prepared`·`partial`이면 그 `CARGO_HOME`을 쓰고 `offline_scratch_cargo_home` 대신 `dependencies_prepared`(`partial`이면 `dependencies_partially_prepared`)를 남긴다.
- **사유.** `lockfile_outdated`(`--locked`인데 lockfile을 고쳐야 함), `manifest_invalid`, `dependency_not_found`, `registry_auth_required`, `registry_unreachable`, `toolchain_unavailable`, `snapshot_integrity_failed`, `workspace_drift`와 공통 사유.

### JS/TS 의존성 받기

`deps.javascript`·`deps.javascript.mNN` task가 설치 루트마다 의존성을 이번 attempt의 실행 사본에 설치한다([의존성 준비](../ARCHITECTURE.md#의존성-준비)).

- **설치 루트.** `jsts.InstallRoots`가 JS/TS 모듈마다 정한다.
  - 자기 디렉터리나 상위에서 가장 가까운 lockfile 디렉터리다. workspace 루트가 멤버를 맡는다.
  - lockfile이 없으면 가장 바깥 `package.json` 디렉터리다.
  - 루트 디렉터리는 접미사가 없고 나머지는 경로 순서로 `.m01`...이다.
  - tsc·type-aware ESLint가 같은 계획으로 자기 모듈의 기록을 찾는다. 계획 입력은 manifest뿐이다.
- **관리자 선택.** 설치 루트의 lockfile로 고른다:
  - `pnpm-lock.yaml` → pnpm
  - `yarn.lock`(`# yarn lockfile v1`) → yarn 1
  - `npm-shrinkwrap.json`·`package-lock.json` → npm
  - lockfile 없음 → npm(`npm install --no-package-lock --no-save`, 한계 `dependency_versions_not_pinned`)
  - 여러 관리자의 lockfile이 있으면 `package.json`의 `packageManager`가, 없으면 위 순서의 첫째가 정하고 `multiple_lockfiles`를 남긴다.
  - yarn 2 이상(`__metadata:`)과 bun lockfile은 `unsupported`/`lockfile_format_unsupported`다.
  - 이 설치 루트의 패키지를 읽는 쪽이 없으면 `no_dependency_consumer`, 받을 패키지가 없으면 `no_dependencies`다. 읽는 쪽은 둘이다.
    - tsc·type-aware ESLint: `tsconfig.json`이 있는 모듈이 있고 둘 중 하나를 이 노드에서 쓸 수 있다.
    - 테스트 실행: 테스트를 실행하는 노드에서만 본다([A176](../decisions/analyzers.md#분석기)).
      - 설치 루트가 맡는 패키지(루트나 workspace 멤버)에 실행할 테스트 스크립트가 있고 job이 저장소 코드 실행을 허용해야 한다. 허용하지 않으면 테스트 task가 모두 거부되어 받아도 읽는 쪽이 없다.
      - `tsconfig.json`은 보지 않는다.
      - 스크립트는 테스트 실행이 고르는 것과 같은 함수(`jsts.SelectTestScripts`)로 고른다.
      - 패키지는 자기 위에서 가장 가까운 설치 루트에 속한다. 범위가 일부 파일만 가리키는 패키지와 모듈 상한 밖 패키지는 실행하지 않으므로 세지 않는다.
    - 저장소 코드 실행을 허용하지 않은 분석은 앞의 하나만 본다. `tsconfig.json`이 없는 JS만의 프로젝트는 그대로 `no_dependency_consumer`다.
- **명령.** `<node> <entry script>`로 실행한다. 먼저 `--version`(pnpm은 `--config.pm-on-fail=ignore --version`), 그다음 설치다.
  - npm: `ci`, lockfile이 없으면 `install --no-package-lock --no-save`. 옵션은 다음과 같다.
    - `--ignore-scripts --no-audit --no-fund --include=dev --include=optional --include=peer --engine-strict=false --prefer-offline`
    - `--prefix <루트> --cache <캐시> --logs-dir <task>/npm-logs --userconfig <빈 파일> --globalconfig <빈 파일>`
    - `--registry <레지스트리> --proxy=null --https-proxy=null --install-links=false --fetch-retries=1 --fetch-retry-mintimeout=2000 --fetch-retry-maxtimeout=10000 --git=git`
    - npm 11의 기본 재시도는 닿지 않는 레지스트리에서 5분 넘게 이어진다. 재시도를 하나로 줄이면 1분 안에 `registry_unreachable`로 끝난다.
    - pnpm도 같은 재시도 값을 같은 옵션(`--fetch-retries=1 --fetch-retry-mintimeout=2000 --fetch-retry-maxtimeout=10000`)으로 받는다. yarn은 `--network-timeout 60000`을 받는다.
    - pnpm 10.28.0에 이 값을 `--config.` 설정으로 주면 글자로 비교한다. `"2000"`이 `"10000"`보다 커서 모든 내려받기가 `minTimeout is greater than maxTimeout`으로 끝난다.
    - 옵션으로 준 값은 pnpm 10.28.0과 11.29.1 모두에서 숫자로 읽히고 `pnpm-workspace.yaml`의 값보다 이긴다.
  - pnpm: `install --frozen-lockfile --ignore-scripts --ignore-pnpmfile --prefer-offline --dir <루트> --modules-dir node_modules --virtual-store-dir node_modules/.pnpm --store-dir <캐시>`. 다음 설정도 준다.
    - `lockfile-dir`은 루트, `cache-dir`·`state-dir`·`global-dir`은 task 디렉터리다.
    - `registry`, `proxy=false`·`https-proxy=false`, `side-effects-cache=false`, `verify-deps-before-run=false`.
    - 릴리스 전환 끄기: `pm-on-fail=ignore`, `manage-package-manager-versions=false`.
  - yarn 1: `install --frozen-lockfile --ignore-scripts --non-interactive --ignore-engines --prefer-offline --modules-folder <루트>/node_modules --cache-folder <캐시> --registry <레지스트리>`.
- **lockfile이 맞지 않을 때 한 번 더.** 고정 설치가 `lockfile_outdated`로 끝나면 같은 작업 사본에서 lockfile을 고정하지 않는 설치를 한 번 더 실행한다([A156](../decisions/analyzers.md#분석기)). 다른 사유는 다시 시도하지 않는다.
  - 바뀌는 것은 lockfile 방식 하나다.
    - pnpm은 `--no-frozen-lockfile`이다.
    - yarn 1은 `--pure-lockfile`이다. lockfile을 읽고 쓰지 않는다.
    - npm은 `ci` 대신 `install --no-save`다. lockfile을 읽고 쓰지 않는다.
    - `--ignore-scripts`, pnpmfile 무시, 위치·캐시·레지스트리·proxy·재시도 값과 환경은 첫 설치와 같다.
    - 실행 이름은 `<관리자>.install_unfrozen`이다.
  - 첫 설치의 트리는 다시 시도하기 전에 지운다.
  - pnpm은 작업 사본의 `pnpm-lock.yaml`을 고쳐 쓴다. npm 11과 yarn 1.22는 쓰지 않는다. 끝나면 설치 루트의 lockfile을 스냅샷의 바이트로 되돌리고 drift 검사를 한다. 고친 lockfile은 작업 사본 밖으로 나가지 않으며 원본 경로는 건드리지 않는다.
  - 성공하면 기록은 `prepared`이고 `pinned=false`, 한계 `lockfile_not_frozen`이다.
    - `counts.declared=null`이다. 맞지 않는 lockfile의 수이기 때문이다. `counts.prepared`는 설치된 최상위 패키지 수다.
    - tsc·type-aware ESLint는 `dependencies_prepared`와 함께 `lockfile_not_frozen`을 남긴다.
    - 보고서는 환경 공백 `lockfile_not_frozen` 한 줄로 보인다.
  - 다시 시도도 실패하면 그 실패의 사유로 끝나고 기록에 `lockfile_not_frozen`이 남는다.
  - 받기를 끈 노드는 설치하지 않으므로 다시 시도도 없다. 오프라인 노드는 운영자가 정한 레지스트리가 있을 때만 설치하고, 다시 시도도 그 레지스트리만 쓴다.
- **환경.** `PATH`는 node 디렉터리뿐, `LANG`, `CI=true`, `NO_UPDATE_NOTIFIER=1`이다.
  - `HOME`은 executor의 실행별 디렉터리라 사용자 `~/.npmrc`(토큰)를 읽지 않는다.
  - pnpm은 `pnpm_config_pm_on_fail=ignore`와 `manage_package_manager_versions=false`도 받는다. pnpm 11은 `--version`을 포함한 모든 명령에서 `packageManager`가 적은 릴리스로 바꾸고 내려받는다. 위 값이 그것을 막는다.
  - pnpm 10.28.0은 `packageManager`가 다른 관리자를 적은 프로젝트에서 `--version`을 포함한 모든 명령을 `This project is configured to use …`로 거부한다. `npm_config_package_manager_strict=false`를 함께 주어 거부를 경고로 바꾼다. `--config.` 플래그와 `pnpm_config_` 변수로는 `--version`의 거부가 풀리지 않는다.
  - 그런 프로젝트의 lockfile이 manifest와 맞지 않으면 설치는 `lockfile_outdated`로 끝난다(`ERR_PNPM_LOCKFILE_MISSING_DEPENDENCY` 포함).
  - yarn은 `YARN_IGNORE_PATH=1`로 `.yarnrc`의 `yarn-path`를 실행하지 않는다.
- **위치 고정.**
  - 저장소 `.npmrc`·`.yarnrc`·`.yarnrc.yml`은 비밀 파일 규칙으로 스냅샷에 들어오지 않는다.
  - pnpm은 `pnpm-workspace.yaml`과 `package.json`에서도 설정을 읽으므로 위치·레지스트리·proxy를 명령줄로 정한다. 명령줄 값은 두 파일보다 이긴다. npm 11.16, pnpm 11.28, yarn 1.22에서 그렇고, pnpm 10.28.0은 레지스트리·가상 저장소 위치·재시도 값에서 그렇다.
  - 그래서 쓰기는 설치 루트의 `node_modules`, 공유 캐시(`javascript/{npm,pnpm,yarn}`), task 디렉터리 안에 머문다.
- **밖을 가리키는 로컬 의존성.** 설치 전에 다음을 읽어 `file:`·`link:`·`portal:` 경로가 스냅샷 밖(절대 경로, `..`로 벗어남)이면 설치를 실행하지 않는다.
  - 설치 루트 아래 `package.json`들의 의존성 필드.
  - lockfile의 로컬 항목: npm `packages` key와 link `resolved`, pnpm importer의 `link:`·`file:`, yarn 항목.
  - 패키지 관리자가 그 디렉터리에 설치하게 되기 때문이다.
  - `skipped_policy`/`local_dependency_outside_project`이고 `failed_items`가 그 의존성을 적으며 분석기는 받기가 없을 때처럼 실행한다.
  - 스냅샷 안의 로컬 의존성과 workspace 참조는 그대로 설치한다.
  - 설치 루트 아래의 모든 `package.json`을 보므로 workspace 멤버가 아닌 시험 자료의 `package.json`도 설치를 막을 수 있다.
- **실행 링크.** 세 관리자 모두 설치한 패키지의 `bin`을 `node_modules/.bin`에 링크한다([A175](../decisions/analyzers.md#분석기)). pnpm은 늘 그렇게 하고 npm·yarn 1은 `--no-bin-links`를 주지 않아서다. 테스트 스크립트의 `vitest run`·`jest` 같은 명령은 `npm run`이 이 디렉터리에서 찾는다.
  - lifecycle script는 그대로 실행하지 않는다. 링크는 패키지 안의 파일을 가리키고, 관리자가 링크한 파일에 실행 비트를 준다. 스냅샷 안의 `file:` 패키지는 npm이 작업 사본의 그 파일에 실행 비트를 준다(내용은 그대로, 스냅샷은 그대로).
  - 아래 링크 훑기가 `.bin`도 훑어, 작업 사본 밖을 가리키는 링크(직접이든 밖을 가리키는 패키지 링크를 거쳐서든)를 지우고 기록한다. 가리키는 파일이 없는 링크는 대상이 작업 사본 안이면 남긴다.
  - 패키지 밖으로 올라가는 `bin` 이름은 npm 11이 마지막 이름으로 줄여 `.bin`에 두고 yarn 1.22는 만들지 않는다. 패키지 밖이나 없는 파일을 가리키는 `bin`은 두 관리자(npm 11.16·yarn 1.22.22) 모두 링크하지 않는다.
  - yarn 1은 workspace 멤버의 의존성 실행 링크를 멤버의 `node_modules/.bin`에 둔다. 그래서 그 멤버의 `node_modules`가 생기고 `installed_dirs`에 들어가 256개 상한에 함께 센다(pnpm은 이미 멤버마다 만든다). 상한을 넘으면 설치가 `handler_error`로 끝나고 트리를 지운다.
  - Windows에서 npm·yarn 1은 링크 대신 `.cmd`·`.ps1`·셸 shim 파일을 쓴다.
- **트리.**
  - 설치가 끝나면 설치 루트 아래의 `node_modules`를 `installed_dirs`에 적는다. 멤버의 것도 넣고 `node_modules` 안으로는 내려가지 않으며 최대 256개다.
  - 한 번 더 훑어 작업 사본과 패키지 캐시 밖을 가리키는 링크를 지운다. `file:`·`link:` 의존성, `.bin`의 실행 링크, junction이 대상이다. 지운 링크는 `dropped_inputs`(사유 `link_outside_workspace`, 최대 64)와 한계 `links_outside_workspace_removed`로 남긴다.
  - 나머지 설치는 그대로 쓴다.
  - 실패·중단·drift인 설치는 트리를 지우고 `installed_dirs`를 남기지 않는다.
  - 트리는 attempt 실행 사본과 함께 지워진다.
- **분석기.** tsc·type-aware ESLint는 기록이 `prepared`·`partial`이고 `installed_dirs`가 있으면 그 디렉터리를 받아들이고 `type_check_without_dependencies` 대신 `dependencies_prepared`(`partial`이면 `dependencies_partially_prepared`)를 남긴다. 기록에 `lockfile_not_frozen`이 있으면 그것도 남긴다.
  - 모듈의 설치 루트를 감싸는 상위 설치 루트(하위 디렉터리에 자기 lockfile이 있는 모듈의 저장소 루트)의 기록도 쓸 수 있으면 그 `installed_dirs`를 함께 받아들인다.
    - Node 해석이 모듈에서 위로 올라가며 그 트리를 지나기 때문이다.
  - 기록에 없는 `node_modules`나 링크인 `node_modules`는 거부한다.
  - gitleaks는 설치 트리를 건너뛰고(pnpm 배치의 링크 때문에 걸어 다니기 검사가 실패하지 않도록) jscpd·lizard는 manifest 파일만 읽으므로 설치 트리를 세지 않는다.
- **사유.**
  - `lockfile_outdated`(frozen lockfile이 package.json과 맞지 않고, 고정하지 않은 설치도 다시 `lockfile_outdated`로 끝남)
  - `lockfile_version_unsupported`
  - `package_engine_mismatch`(npm의 `EBADENGINE` 오류나 pnpm의 `ERR_PNPM_UNSUPPORTED_ENGINE`으로 설치 실패). `package.json`의 `engines`와 실행 노드의 Node.js·패키지 관리자 버전을 대조한다. 경고나 설치 도구의 버전 확인 실패는 이 사유로 분류하지 않는다.
  - `lockfile_format_unsupported`
  - `manifest_invalid`
  - `dependency_not_found`(레지스트리에 없음, `failed_items`에 이름)
  - `registry_auth_required`
  - `registry_unreachable`
  - `local_dependency_outside_project`(`skipped_policy`)
  - `snapshot_integrity_failed`
  - `workspace_drift`
  - `toolchain_unavailable`(버전을 읽을 수 없음)
  - `package_manager_not_configured`(`--node`나 관리자 스크립트 없음, corepack shim)
  - 공통 사유
- **설치 패키지의 쓰임.** 설치한 패키지는 타입 검사기(tsc·type-aware ESLint)와 테스트 실행이 읽는다. 스냅샷의 일부가 아니므로 그 파일 내용은 보고서의 코드 발췌나 모델 입력에 들어가지 않는다(진단 메시지가 의존성의 타입 이름을 담을 수는 있다). 프로젝트 밖을 가리키는 `file:` 의존성은 위 사전 검사가 막고, 링크 정리가 둘째 방어선이다.

### Python 의존성 받기

`deps.python`·`deps.python.mNN` task가 mypy·pyright와 같은 모듈 계획으로 모듈마다 제3자 패키지를 wheel로만 받아 트리 하나에 설치한다([의존성 준비](../ARCHITECTURE.md#의존성-준비), 결정 A44). mypy나 pyright가 이 노드에서 쓸 수 없으면 `no_dependency_consumer`로 건너뛴다. 저장소 코드(`setup.py`, build backend)는 실행하지 않는다.

교차 검토에서 [기존 pytest 실행](../EXECUTION.md#기존-테스트-실행)은 이번 시도에 준비한 루트 패키지를 사용할 수 있다. `uv.lock`의 멤버는 설치하지 않고 멤버와 시험 범위가 모두 확인된 경우에만 작업 사본의 `src/`를 연결한다. 모듈별 타입 검사에는 해당 모듈의 기존 트리를 사용한다.

**읽는 선언.** 모듈 디렉터리의 다음을 읽어 CODEYE의 요구사항 파일을 새로 쓴다. 저장소의 파일을 설치 도구에 그대로 넘기지 않는다.

| 선언 | 읽는 방법 |
|---|---|
| `uv.lock` | `--uv`가 있을 때만. `uv export --frozen --offline --no-config --all-extras --all-groups --no-emit-project --no-emit-workspace --no-emit-local --format requirements-txt`로 꺼낸다(네트워크·프로젝트 수정 없음). 있으면 아래 선언은 읽지 않는다. uv가 없으면 `uv_not_configured`로 빼고 아래를 읽는다 |
| `pyproject.toml` | `[project] dependencies`, 모든 `optional-dependencies`, PEP 735 `dependency-groups`(`include-group` 펼침, group마다 한 번, 요구사항 10,000개 상한). 운영자 interpreter를 `-I -S`로 실행해 표준 라이브러리 `tomllib`로 읽고 파일은 stdin으로 준다(3.11 이상) |
| `requirements*.txt` | 모듈 디렉터리의 `requirements*.txt`. `-r`·`-c`는 snapshot 안 파일만 따라간다 |

받지 않는 입력은 기록의 `dropped_inputs`에 사유와 함께 남는다(최대 100개):

- `editable_requirement_not_fetched`(`-e`)
- `local_requirement_not_fetched`(로컬 경로)
- `vcs_requirement_not_fetched`(`git+` 등)
- `installer_option_ignored`(`--index-url`·`--extra-index-url`·`--find-links`·`--trusted-host` 등 저장소가 적은 설치 옵션)
- `requirement_not_understood`
- `included_file_not_in_snapshot`
- `uv_not_configured`
- `poetry_dependencies_not_read`
- `lockfile_format_unsupported`(`poetry.lock`, `Pipfile`, `Pipfile.lock`, `pdm.lock`)

요구사항 줄은 허용 목록(이름, extras, PEP 440 지정자, marker, `--hash`, `name @ https://...`)으로만 다시 쓴다. 저장소가 적은 index 옵션을 따르지 않으므로 index는 운영자의 `--pip-index-url`(없으면 PyPI)뿐이다.

**설치.** 빈 task 작업 디렉터리(`<scratch>/deps/<key>/work`)에서 실행한다.

| 도구 | argv |
|---|---|
| uv | `uv pip install --target <트리>/lib/python3.N/site-packages --python <--python> --no-build --no-config --no-progress --color never --cache-dir <캐시>/python/uv -r <CODEYE 요구사항> [-c <제약>] [--index-url URL]`, 환경 `UV_PYTHON_DOWNLOADS=never` |
| pip | `<--python> -I -m pip install --target ... --only-binary=:all: --isolated --no-input --disable-pip-version-check --no-warn-script-location --progress-bar off --no-color --retries 2 --timeout 30 --cache-dir <캐시>/python/pip -r ... [-c ...] [--index-url URL]`, 환경 `PYTHONNOUSERSITE=1` |

- uv가 있으면 uv, 없으면 `--python`의 pip이다. 어느 쪽이든 `--python`이 필요하다(트리는 그 interpreter 버전으로 풀린다). 없으면 `unsupported`/`package_manager_not_configured`다.
- wheel이 없거나 index에 없는 요구사항은 빼고 다시 설치한다(최대 3번 더). 전이 의존성이 원인이면 그것을 끌어온 직접 요구사항을 뺀다. 뺀 것은 `failed_items`에 남고 기록은 `partial`이다.
- 설치가 끝나면 site-packages 맨 위의 `*.pth`, `sitecustomize.py`, `usercustomize.py`를 지운다(한계 `interpreter_startup_hooks_removed`). 받은 트리를 읽는 interpreter가 그 코드를 실행하지 않게 하기 위해서다.
- 일부 요구사항에만 `--hash`가 있으면 설치 도구가 섞인 목록을 거부하므로 hash를 모두 떼고 `requirement_hashes_not_checked`를 남긴다. 모두 있으면 그대로 넘겨 설치 도구가 확인한다.
- 크기 상한은 내려받기 캐시, 만드는 트리, 설치 도구가 푸는 임시 디렉터리를 함께 잰다.

**캐시.**

- `uv.lock`에서 왔거나 모든 줄이 와일드카드 없는 `==`이면 고정(`pinned=true`)이다.
- 고정이면 트리를 공유 캐시 `python/trees/<sha256 앞 32자>`에 둔다. key는 요구사항·제약·interpreter 버전·설치 도구와 버전·index다.
- 같은 key의 트리가 있으면 다시 받지 않는다(한계 `prepared_tree_reused`).
- 고정이 아니면 attempt 트리 `<scratch>/deps/<key>/tree`다. 기록의 cache는 `attempt`이고 attempt scratch와 함께 지워지며 `dependency_versions_not_pinned` 공백이 남는다.

**분석기 연결.** 같은 snapshot·attempt·모듈의 기록이 `prepared`·`partial`이고 트리가 있으면 쓴다.

- pyright: CODEYE `pyrightconfig.json`의 `venvPath`/`venv`가 빈 venv 대신 받은 트리를 가리킨다.
- mypy: `--no-site-packages` 대신 `--python-executable=<scratch 가짜 venv>/bin/python`이다. 가짜 venv는 `pyvenv.cfg`, 운영자 `--python`을 가리키는 `bin/python` symlink, 받은 site-packages를 가리키는 symlink다. `rule_pack.selection`에는 `--python-executable=codeye-prepared`로 남는다. Windows는 가짜 venv를 만들지 않아 mypy는 패키지 없이 검사하고 `prepared_packages_not_used`를 남긴다.
- 트리 경로는 메시지에서 `$DEPS`로 가리고 보호 경로다.

**사유.**

- `no_binary_distribution`(uv: wheel 없음)
- `no_matching_distribution`(pip: wheel 없음과 이름 없음을 구분하지 않는다)
- `dependency_not_found`
- `resolution_conflict`
- `registry_auth_required`
- `hash_mismatch`
- `registry_unreachable`
- `dynamic_dependencies_not_read`(`dynamic`에 dependencies가 있음, `unsupported`)
- `lockfile_format_unsupported`(`unsupported`)
- `pyproject_unreadable`
- `too_many_requirements`
- `lockfile_export_failed`
- `workspace_drift`
- `snapshot_integrity_failed`
- 공통 사유

받을 것이 없으면 `no_dependencies`다.

### Java 의존성 받기

**무엇을 하는가.** `deps.java`·`deps.java.mNN` task가 SpotBugs와 같은 모듈 계획으로, `pom.xml`이 있는 모듈마다 컴파일 classpath의 JAR를 받는다([의존성 준비](../ARCHITECTURE.md#의존성-준비), 결정 [A151](../decisions/analyzers.md#분석기)).

- 워커가 POM을 데이터로 읽고 저장소에서 POM과 JAR를 HTTP로 직접 받는다.
- Maven·Gradle과 플러그인, 저장소 코드는 실행하지 않는다.
- SpotBugs를 이 노드에서 쓸 수 없으면 `no_dependency_consumer`로 건너뛴다.
- Gradle만 있는 모듈에는 task가 없다.

**classpath 해석.** Maven의 `compile` 범위 classpath(`mvn dependency:build-classpath -DincludeScope=compile`)와 같은 목록과 순서를 낸다.

- 모듈 POM의 유효 모델을 만든다. 부모 사슬(좌표가 맞는 스냅샷의 `relativePath` 부모, 아니면 저장소), 속성 치환, `dependencyManagement`, `import` 범위 BOM을 읽는다.
- profile은 `activeByDefault`와 "속성이 없을 때"(`!name`) 조건만 켠다. JDK·OS·파일 조건의 profile은 평가하지 않고, 모듈 자신의 POM 사슬에 그런 profile이 의존성을 선언하면 `java_profiles_not_evaluated`를 남긴다.
- 전이 의존성은 너비 우선으로 읽고 먼저 만난(가까운) 버전이 이긴다. 진 쪽의 하위는 읽지 않는다. 전이로 들어오는 것은 `compile`·`runtime` 범위이며 `optional`이 아니고 제외(`exclusions`)에 걸리지 않은 것이다. 모듈의 `dependencyManagement`는 전이 버전도 정한다. relocation을 따른다.
- 모듈 자신의 `test` 범위 직접 의존성은 버전 조정에는 참여하고 classpath에는 넣지 않는다. classpath는 범위가 `compile`·`provided`인 것이다.
- 스냅샷 안의 다른 모듈(같은 reactor의 형제)에 대한 의존은 JAR로 받지 않는다. 그 모듈 디렉터리를 `classpath.json`의 `siblings`에 적고 SpotBugs가 소스에서 컴파일한다. 형제의 의존성은 classpath에 이어진다.
- 풀지 못하는 것은 `failed_items`에 `dependency_version_unresolved`로 남는다. 버전 범위(`[1,2)`. 한 버전만 적은 `[1.0]`은 읽는다), 스냅샷 밖의 SNAPSHOT, `system` 범위, 치환되지 않은 `${...}`, 버전 없는 선언이다. BOM import를 읽지 못하면 `java_bom_import_unresolved`를 남긴다.
- POM을 저장소에서 찾지 못한 의존성은 JAR만 classpath에 두고 그 하위는 읽지 않는다(Maven과 같다). 그래프 노드와 읽는 POM은 각각 4,096개까지이며 넘으면 `dependency_graph_too_large`(failed)다.

**내려받기.** 저장소는 `--maven-repository-url`(없으면 Maven Central, 오프라인이면 없이는 받지 않고 `offline_no_registry_configured`) 하나다. POM의 `<repositories>`는 따르지 않는다.

- 파일마다 저장소의 `.sha1`을 함께 받아 맞을 때만 공유 캐시 `<cache>/java/repository`에 Maven 저장소 배치로 둔다. 캐시에 이미 있는 파일은 다시 받지 않는다.
- `.sha1`이 없는 파일은 쓰지 않는다(`dependency_not_found`). 맞지 않으면 `dependency_checksum_mismatch`, 64 MiB를 넘는 JAR(POM은 4 MiB)는 `dependency_artifact_too_large`다. 이런 항목은 `failed_items`에 남고 task는 `failed`·기록은 `partial`이며, 받은 JAR는 SpotBugs가 쓴다.
- 운영자 CA 묶음(`ca_bundle`)을 읽고 환경의 proxy는 쓰지 않는다. redirect는 같은 호스트 안에서 5번까지다. 429·5xx·전송 오류는 간격을 늘려 네 번까지 시도하고, 그래도 안 되면 `registry_unreachable`(failed)이다. 401·403은 `registry_auth_required`다.
- 내려받은 바이트 합이 내려받기 상한(`--dependency-max-bytes`)을 넘거나 제한시간이 지나면 다른 생태계와 같은 사유로 멈춘다.
- POM은 버전만 적으므로 받은 내용의 근거는 저장소가 준 체크섬뿐이다. 기록은 항상 `pinned: false`와 `dependency_versions_not_pinned`다.

**기록.** `dependencies.json`의 `manager.name`은 `codeye_pom_resolver`이고 `counts.declared`는 classpath의 JAR 수(풀지 못한 것 포함)다. 같은 디렉터리의 `classpath.json`에 classpath 순서대로 JAR의 이름, 캐시 안 경로, SHA-256, 크기와 형제 모듈, 풀지 못한 좌표를 쓴다. 의존성도 형제도 없으면 `no_dependencies`로 건너뛴다.

**SpotBugs의 사용.** [Java 팩](java.md#java-팩)을 따른다. 기록이 같은 snapshot·attempt·모듈이고 `prepared`나 `partial`일 때만 쓰며, 그때는 [로컬 클래스패스](java.md#java-로컬-클래스패스) 카탈로그 대신 이 classpath를 쓴다.

Maven `dependency:build-classpath`와 목록·순서를 대조한 결과와 실제 저장소의 성공 작업 수는 [A151](../decisions/analyzers.md#분석기), [A153](../decisions/analyzers.md#분석기)에 있다.

### 받기를 끈 노드의 없는 모듈

의존성을 받지 않는 job(프로젝트의 받기 선택이나 노드 스위치가 꺼졌거나, 노드에 의존성 캐시 root가 없다)에서 go vet·Staticcheck·errcheck는 운영자 모듈 캐시(`--go-mod-cache`, 없으면 빈 캐시)만 읽는다. 거기에 프로젝트가 쓰는 모듈이 없으면 그 상태는 노드의 성질이고 같은 소스·같은 캐시에서 다시 나온다.

그래서 아래가 모두 맞으면 task는 `unsupported`(`go_modules_not_cached`, configuration_error)로 끝나고 [예약 생략](../EXECUTION.md#입력이-같은-예약-실행의-생략)의 기준이 될 수 있다. 하나라도 어긋나면 `failed`(`dependency_unavailable`)다.

결정 기록은 A112다. 코드: [`offline.go`](../../internal/worker/analysis/govet/offline.go).

- **오프라인 모듈 사실.** 워커는 입력을 보고하기 전에 분석기가 계획하는 Go 모듈마다 스냅샷의 `go.sum`(manifest hash와 대조)을 읽고, 줄마다 그 모듈 버전의 캐시 파일(`cache/download/<경로>/@v/<버전>.info`·`.mod`·`.partial`·`.zip`·`.ziphash`, 풀린 `<경로>@<버전>` 디렉터리)이 있는지 적는다.
  - 경로와 버전은 캐시의 대소문자 표기(`!`+소문자)로 바꾼다.
  - 있다는 것은 go 명령이 쓸 수 있다는 뜻이다.
  - 파일은 열어 한 byte를 읽을 수 있는 일반 파일, 디렉터리는 열어 목록을 읽을 수 있는 디렉터리일 때만 있다고 적고(`.partial`은 존재만 본다), 권한이 없거나 종류가 다른 항목은 없는 것으로 적는다.
  - go 명령은 실행하지 않는다.
  - `go.mod`만 고정한 줄(`/go.mod`)은 `.mod`가 없으면, 모듈 줄은 다 풀린 디렉터리(디렉터리와 `.ziphash`가 있고 `.partial`이 없음)도 `.zip`도 없으면 없는 모듈이다.
  - `vendor/modules.txt`가 있는 모듈은 vendor를 읽으므로 비운다.
  - 이 사실 전체가 분석 환경 digest에 들어간다(`go_modules`).
  - 프로젝트가 가리키지 않는 모듈은 넣지 않는다.
- **조건.**
  - job이 받지 않는다.
  - 받기 캐시 기록을 읽지 않았다.
  - 입력 보고가 이 모듈의 사실을 기록했다.
  - 실행 뒤 다시 계산한 사실이 기록과 같다.
  - 캐시에 없는 모듈이 하나 이상 있다.
  - go 명령의 의존성 오류(go list의 `Error`·`DepsErrors`, stderr, Staticcheck의 `compile` 레코드)가 모두 `module lookup disabled`·`import lookup disabled`다.
    - `missing go.sum entry`·`verifying module`·inconsistent vendoring·go.mod 갱신 필요·toolchain 부족은 실패로 남는다.
  - 그리고 실패가 기록된 없음으로 설명된다.
    - go 명령이 찾으려 한 모듈 버전의 이름(`go: downloading <경로> <버전>`, `<경로>@<버전>:`으로 시작하는 오류)을 하나 이상 대고 그 이름이 모두 없는 것으로 적힌 버전이어야 한다.
    - 캐시 파일이 있지만 읽을 수 없을 때처럼 이름 없이 `module lookup disabled`만 나오면 실패로 남는다.
  - errcheck는 자기 오류가 원인을 말하지 않으므로 앞서 실행한 `go list`로 같은 조건을 보고, errcheck가 검사하지 못했을 때(그 `go list`가 실패해 errcheck를 실행하지 않았거나 errcheck 자체가 실패)만 바꾼다.
- **사실을 읽지 못할 때.** `go.sum`을 읽지 못하거나 manifest와 다르거나 줄이 너무 길거나 많으면 워커는 입력을 보고하지 않는다. 그 run은 분석하고 생략의 기준이 되지 않으며, 워커 로그 `inputs_unidentified`가 원인 코드(`go_module_facts:go_sum_line_too_long module .` 같은 형태)를 남긴다.
- **보이는 것.**
  - 분석하지 않았다는 사실은 그대로다.
  - 패키지 상태는 `dependency_unavailable`이고 처리 파일은 모른다(null).
  - 필수 go vet task가 성공하지 않았으므로 보고서는 `partial`(`required_task_not_succeeded`)이고, 환경 절에 `dependencies_not_fetched`(detail `go_modules_not_cached`)가 남는다.
  - 안내는 받기를 켜거나 모듈 캐시를 채우라는 것이다.
  - 처리 파일은 0건 통과로 세지 않는다.
  - 바뀌는 것은 분류뿐이다.
    - 필수 task 결과 줄에서 실패 수가 미지원 수로 옮겨 가고 그 줄의 색이 실패에서 주의로 바뀐다.
    - 정적 분석 빈칸은 `task_failed` 대신 `task_unsupported`(실행하지 않음)다.
    - 진행 단계는 그 단계의 task가 모두 이런 미지원·건너뜀이면 `failed` 대신 `skipped`로 접힌다.
  - attempt 결과, 보고서 상태, 한계, 발견 수는 같고 빈칸은 줄지 않는다(errcheck는 `dependencies_not_fetched` 빈칸이 하나 늘어난다).
- **받기를 켠 job**은 이 판단을 하지 않는다. 받기 task가 실패하거나 일부만 받은 뒤의 모듈 없음은 `failed`(`dependency_unavailable`)이고 생략의 기준이 되지 않는다.
- **Rust, tsc, type-aware ESLint.** 받기를 끈 job에서 없는 패키지는 `unsupported`(`dependency_download_disabled`, configuration_error)로 끝나고 예약 생략의 기준이 될 수 있다([A252](../decisions/analyzers.md#분석기)).
  - 이 도구들은 노드 쪽 의존성을 읽지 않는다. scratch `CARGO_HOME`은 비어 있고 `node_modules`는 스냅샷에 없다. 그래서 결과가 소스와 도구만으로 정해지고, 키에 더할 사실이 없다.
  - cargo는 오류가 모두 레지스트리 색인이나 Git 저장소에서 찾지 못한 crate일 때만이다. 저장소 안의 경로, vendor 디렉터리, 맞는 버전 없음, 다른 오류가 하나라도 있으면 실패로 남는다.
  - tsc와 type-aware ESLint는 없는 패키지나 타입 선언이 있고 문법 오류, 설정 오류, 어긋난 종료 코드가 없을 때만이다. 저장소 안의 파일(생성 파일, 스타일시트)을 찾지 못한 것은 받아서 풀리지 않으므로 `failed`(`dependency_unavailable`)다.
  - 처리 파일은 모른다(null). 공백, 도구 오류, 보류한 진단은 실패일 때와 같다.

### 의존성 받기의 한계

- 공통:
  - 인증이 필요한 레지스트리·index·proxy는 지원하지 않는다.
  - 받는 주소가 운영자 설정 밖으로 나가지 않는다는 것은 도구 설정에 기대며 OS 수준으로 막지 않는다.
- Rust:
  - 공유 `CARGO_HOME`은 cargo check·clippy가 build script를 실행하는 동안 읽기 전용으로 보호되지 않는다.
  - executor의 보호 root는 cwd·실행 파일 위치만 검사하고 쓰기를 막지 않는다. 그래서 한 저장소의 build script가 다른 저장소가 읽을 crate 소스를 바꿀 수 있다.
  - 저장소 코드 실행 허가는 그 위험까지 받아들이는 선택이다.
- JS/TS:
  - 사용자 npm 설정의 레지스트리에 인증정보가 있으면 쓰지 않는다.
  - `HTTP_PROXY` 같은 환경변수 proxy는 넘기지 않는다.
  - yarn 1은 proxy를 지우는 명령줄 값이 없다. `.yarnrc`가 스냅샷에 없으므로 저장소가 정할 수는 없다.
  - git 의존성은 PATH에 git이 없어 실패한다.
  - lockfile이 루트를 맡지만 workspace 멤버가 아닌 하위 패키지(예: `examples/*`)는 설치되지 않는다. 그 모듈의 tsc는 공백으로 남는다.
  - pnpm `configDependencies`는 pnpm이 설치 전에 받는다. 스크립트는 실행하지 않는다.
- Python:
  - 트리는 `--python`의 버전·플랫폼으로 풀린다. 분석 대상 버전(예: `requires-python` 하한 3.10)과 다르면 marker로 갈리는 패키지가 다를 수 있다.
  - 사용자 pip 설정(`pip.conf`)과 proxy 환경변수는 넘기지 않는다. `--isolated`와 고정 환경을 쓴다.
