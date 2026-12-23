# Go 분석기

go vet, Staticcheck, 형식 비교를 실행하는 법과 Go 내부 패키지의 의존 관계를 읽는 법이다. 모든 분석기가 함께 따르는 규칙과 도구 설정은 [정적 분석기](../ANALYZERS.md)에 있다.

**차례**: [Go 팩](#go-팩) · [모듈과 계획](#모듈과-계획) · [Go 형식 비교](#go-형식-비교) · [Go 공통 환경과 빌드 문맥](#go-공통-환경과-빌드-문맥) · [Go 빌드 캐시](#go-빌드-캐시) · [go vet](#go-vet) · [Staticcheck](#staticcheck) · [go vet과 Staticcheck 중복](#go-vet과-staticcheck-중복) · [타입 오류 패키지를 뺀 두 번째 실행](#타입-오류-패키지를-뺀-두-번째-실행) · [cgo를 켠 확인](#cgo를-켠-확인) · [Go 내부 패키지 의존 관계](#go-내부-패키지-의존-관계)

## Go 팩

go vet은 기준 정적 분석기, Staticcheck는 심화 분석기, gofmt는 파일 형식 검사기다. 기존 Go 테스트는 별도 작업으로 실행한다([기존 테스트 실행](../EXECUTION.md#기존-테스트-실행)).

- go vet과 Staticcheck는 테스트 파일을 포함한 패키지를 읽고 타입 검사한다. `-vettool`·`-toolexec`·`-exec`와 `go generate`는 사용하지 않는다.
- `CGO_ENABLED=0`이므로 cgo 파일을 빌드하지 않고 C 컴파일러·`#cgo`·pkg-config를 호출하지 않는다.
- go.mod의 `go` 줄은 언어 판이다. 일부 analyzer의 대상이 바뀌지만 프로그램 의미의 일부로 본다.

go vet은 패키지 목록을 바탕으로 [Go 내부 패키지 의존 관계](#go-내부-패키지-의존-관계)를 함께 남긴다.

### 모듈과 계획

- `Plan`은 manifest만 읽는다. 포함된 `go.mod`마다 task 하나를 만든다.
- `vendor`, `testdata`, `.`·`_`로 시작하는 디렉터리는 제외한다.
- scope `paths`는 모듈별 `./dir/...` 또는 단일 패키지 `./dir` 패턴이 된다.
- Staticcheck는 go vet과 같은 모듈 순서로 task를 만든다.
- 범위에 Go 소스가 없으면 아무것도 계획하지 않는다.
- Go 소스는 있는데 모듈이 없으면 go vet이 `go-vet` 자리 작업 하나를 `unsupported`(`analysis_unsupported`, 한계 `go_module_missing` 등)로 계획한다.

### Go 형식 비교

`gofmt -l -- ./<파일>`을 분석 작업 사본에서 실행한다.

- `--go` 실행 파일을 해석한 위치의 형제 실행 파일만 사용한다. 빌드 정보가 `cmd/gofmt`인지 확인하고 기록된 Go 버전을 보고서에 남긴다.
- 운영자 PATH, 저장소 서식 설정, 외부 다운로드를 사용하지 않는다.
- 모듈 읽기·패키지 로드·타입 검사 없이 선택된 `.go` 파일을 비교한다. 모듈 밖 파일과 빌드 조건·테스트가 붙은 파일도 비교할 수 있다.
- 일반 분석 팩의 데이터 디렉터리 제외를 적용한다.

- 파일당 최대 2 MiB, 합계 최대 64 MiB에서 상대 경로 argv를 12 KiB씩 최대 64회로 나눠 넘긴다. 전체 실행 제한시간은 2분이다. 입력 한도로 빠진 파일은 `format_input_limit`와 대상·처리 파일 수로 확인할 수 있다.
- 쓰기 옵션을 사용하지 않는다. 종료 코드 0에서 stdout 목록은 서식이 다른 파일이다. 항목마다 파일 단위 진단과 첫 줄 위치를 제공한다. 구문·읽기 오류, 잘린 출력, 목록에 없던 경로, 작업 사본 변경이 있으면 작업은 실패하고 전체 처리 완료를 주장하지 않는다.
- 실행 파일을 읽을 수 없거나 Go 빌드 정보를 확인할 수 없으면 실행하지 않고 도구 사유를 남긴다. [실제 서식 차이 관찰](../../examples/observations-gofmt.json)

### Go 공통 환경과 빌드 문맥

| 변수 | 값 |
|---|---|
| `PATH`, `LANG` | go 바이너리 디렉터리, `C.UTF-8`(Windows는 `SystemRoot` 추가) |
| `GOENV=off`, `GOWORK=off`, `GOFLAGS=`(빈 값) | 저장소·사용자 설정이 명령 옵션을 바꾸지 못함 |
| `GOTOOLCHAIN=local` | go.mod의 `toolchain`·`go` 줄이 다른 toolchain을 내려받거나 실행하게 하지 못함. 노드의 모듈 캐시에 있는 toolchain을 쓰는 경우도 그 `bin/go`를 직접 실행하며 이 값은 그대로다 |
| `GOPROXY=off`, `GOSUMDB=off`, `GOVCS=*:off` | 모듈 다운로드·VCS 명령 없음 |
| `CGO_ENABLED=0` | cgo 끔. 패키지를 뺀 작업의 [cgo를 켠 확인](#cgo를-켠-확인)만 켠다 |
| `GOCACHE`, `STATICCHECK_CACHE` | attempt마다 한 번 정한 [Go 빌드 캐시](#go-빌드-캐시)의 `go`·`staticcheck`. 세 Go 분석기가 함께 쓴다 |
| `GOPATH` | task scratch |
| `GOMODCACHE` | 이 attempt의 `deps.go` 기록이 쓸 수 있으면 받기 캐시(보호 경로), 아니면 `--go-mod-cache`(executor가 그 아래 실행 파일과 작업 디렉터리를 거부하는 보호 경로. 파일 시스템 격리는 아니다) 또는 빈 scratch 캐시 |
| `XDG_CONFIG_HOME` | scratch의 `config`. 그 안 `go/telemetry/mode`에 `off`를 쓴다 |

- **Go telemetry를 끈다.**
  - mode 파일이 없으면 go 명령은 사용자 설정 디렉터리에 counter를 쓰고 분리된(setsid) upload 자식을 시작한다. 그 자식은 정리 확인 뒤에도 실행별 디렉터리에 쓴다.
  - `GOTELEMETRY=off` 환경변수는 효과가 없다.
  - 그래서 go vet·Staticcheck 실행과 probe, env.discover의 go probe는 `govet.DisableTelemetry`로 mode 파일을 써서 끈다.
  - darwin은 `XDG_CONFIG_HOME`을 읽지 않아 끌 수단이 없다. Windows는 executor 환경에 `AppData`가 없어 telemetry가 꺼진다.
- **노드의 모듈 캐시에 있는 toolchain.** 다음이 맞으면 그 모듈의 Go 작업(의존성 받기, go vet, Staticcheck, errcheck, `go test`)이 모두 그 toolchain의 `bin/go`로 돈다(`gotoolchain.Select`).
  - 모듈의 go.mod가 요구하는 Go가 노드의 Go보다 높다. 요구는 `go` 줄과 `toolchain` 줄 가운데 높은 쪽이다.
  - 그 요구를 채우는 toolchain이 노드의 Go 모듈 캐시에 `golang.org/toolchain@v0.0.1-go<판>.<goos>-<goarch>`로 있다. 모듈 캐시는 `--go-mod-cache`, 곧 서비스가 이미 찾은 경로다.
  - 고르는 방법:
    - 요구를 채우는 판 가운데 가장 낮은 것을 디렉터리 이름으로 고른다. 같은 판이 있으면 그것이다. 그 하나만 확인하고, 확인에 실패해도 더 높은 판으로 넘어가지 않는다.
    - 노드의 Go 판은 GOROOT의 `VERSION`에서 읽는다. 읽지 못하면 고르지 않는다.
    - 쓰기 전에 그 `go version`을 한 번 돌려 디렉터리 이름의 판과 같은지 본다.
    - 저장소의 경로는 쓰지 않는다.
  - 파일 검사:
    - 캐시에서 `bin/go`까지의 모든 구성 요소가 링크가 아닌 실제 디렉터리·파일이고 `bin/go`가 실행 가능해야 한다.
    - 모듈 캐시 루트·`golang.org`와 toolchain 안의 모든 디렉터리·파일이 서비스 계정 소유이고, 그룹·다른 사용자 쓰기 권한이 없고, 링크가 아니어야 한다. 파일은 하드링크가 하나뿐이어야 한다.
    - Windows는 이 검사가 없다.
  - 서명 확인:
    - 추출된 파일에서 `h1:` 해시를 다시 계산한다. go 명령은 압축 해제 뒤 zip의 `_go.mod`를 `go.mod`로 복사해 두므로, 바이트가 같은 `_go.mod`가 옆에 있는 `go.mod`만 뺀다. `src/go.mod`를 포함한 나머지 파일은 모두 해시한다.
    - `golang.org/toolchain v0.0.1-go<판>.<goos>-<goarch> h1:<해시>` 줄이 체크섬 DB(`sum.golang.org`)의 서명된 로그에 있음을 오프라인으로 증명한다.
    - 쓰는 것은 `<GOMODCACHE>/cache/download/sumdb/sum.golang.org/`에 go 명령이 이미 저장한 `lookup/` 기록, `tile/8/` 해시 타일, 기록에 딸린 서명된 트리 헤드뿐이다.
    - 헤드의 Ed25519 서명을 코드에 박은 공개 키로 확인한다. 이 키는 go 명령이 `cmd/go/internal/modfetch/key.go`에 정의한 `sum.golang.org`의 키다.
    - 타일에서 트리의 루트 해시를 다시 계산해 기록이 그 트리의 잎임을 보이고, 기록 줄이 정확히 이 판과 해시인지 본다.
    - 하나라도 없거나 다르면 쓰지 않는다.
    - 타일과 기록 파일은 일반 파일이고 정해진 크기 이하일 때만 읽는다. FIFO·장치·링크·너무 큰 파일은 읽지 않고 거절한다.
    - 구현은 표준 라이브러리만 쓴다. `golang.org/x/mod`는 의존성이 아니다.
    - Go 1.27.5가 새 트리 헤드에 요구하는 ML-DSA-44 서명은 확인하지 않는다.
  - 다시 확인하는 때:
    - 작업이 시작될 때마다 파일을 다시 해시한다. 요약을 기억해 두면 확인 뒤에 바뀐 파일을 놓치므로 기억해 두지 않는다.
    - 확인용 `go version`의 정리가 확정되지 않으면(`cleanup_uncertain`) 그 작업은 어떤 go도 더 시작하지 않고 `cleanup_uncertain`으로 끝난다. 확인 프로세스는 실행 기록(`go-toolchain-probe`)에 남고, 그 시도는 `recovery_required`가 된다.
  - 내려받지 못하는 이유:
    - `bin/go`를 직접 실행하고 환경은 그대로 `GOTOOLCHAIN=local`·`GOPROXY=off`다. 그렇게 시작한 go 명령은 GOROOT를 자기 옆에서 찾고 다른 toolchain으로 바꾸지 않는다.
    - 노드의 go가 `GOTOOLCHAIN=auto`로 바꾸는 방식은 쓰지 않는다. 그 방식은 toolchain을 모듈로 취급해 캐시에 없는 파일을 프록시와 체크섬 DB에 묻고, `GOSUMDB=off`에서는 `checksum database disabled`로 실패한다.
    - `GOROOT` 환경변수는 주지 않는다.
    - 실행 파일 검사가 `bin/go`를 보호 경로 안의 파일로 거부하지 않도록, 이 경우에만 노드의 모듈 캐시를 보호 경로에서 뺀다. 작업 사본과 스냅샷은 그대로 보호한다.
  - 도구가 쓰는 go: `PATH`는 그 toolchain의 `bin`이다. 노드의 Go로 빌드한 Staticcheck·errcheck는 그 `go`를 불러 패키지를 읽는다. go 1.27.4로 빌드한 Staticcheck 2026.2.2와 errcheck도 go 1.27.5 모듈을 분석한다. 도구가 더 낮은 Go로 빌드되어 모듈을 거부하면 그 도구의 오류가 그대로 기록된다.
  - 보고:
    - 쓴 판은 그 작업의 `go version` 실행에 남는다. go vet의 `tool.version`·`target`, Staticcheck의 `go.version`, 의존성 받기의 `manager.version`이다.
    - 작업의 한계 코드에 `go_toolchain_from_module_cache`(참고)가 붙는다. 실패가 아니다.
    - 캐시에 맞는 toolchain이 없으면 노드의 Go로 돌고 아래 `toolchain_unavailable`의 동작이 그대로다.
    - 캐시에 있으나 위 검사를 통과하지 못하면 노드의 Go로 돌고 작업에 `go_toolchain_unverified`(분석 공백)가 붙는다.
  - 저장소 코드: 같은 계정으로 도는 저장소 코드(`go test`, 허용된 빌드 스크립트)는 노드의 모듈 캐시에 쓸 수 있다. 서명 확인이 있어 그렇게 바뀐 toolchain은 쓰지 않는다. 확인과 실행 사이에 같은 계정으로 동시에 도는 코드가 바꾸는 것은 막지 못한다([A191](../decisions/analyzers.md#분석기), [보안](../SECURITY.md)).
  - 한계: 건너뜀 근거는 이 코드를 거부 목록에 두어 같은 입력의 재사용을 허용하지 않는다. 모듈 캐시를 뒤에 채운 노드가 같은 모듈을 다르게 분석할 수 있기 때문이다.
- **toolchain이 모듈보다 낮을 때.** 노드의 모듈 캐시에서 쓸 수 있는 toolchain이 없을 때다.
  - `GOTOOLCHAIN=local`이므로 go.mod의 `go` 줄이 노드의 Go보다 높으면 go 명령이 `go.mod requires go >= 1.27.5 (running go 1.27.4; GOTOOLCHAIN=local)`을 낸다. go vet·Staticcheck 작업은 failed / `toolchain_unavailable`로 끝난다.
  - 이 설정은 바꾸지 않고 toolchain도 내려받지 않는다.
  - 보고서가 기록된 그 오류에서 두 판을 읽어 공백 줄에 "모듈이 요구하는 Go는 1.27.5, 노드의 Go는 1.27.4입니다"를 적는다(`govet.ParseToolchainRequirement`, [분석 공백](../REPORT.md#분석-범위와-한계), [A166](../decisions/reports.md#보고서)). 노드가 보내는 문서의 모양은 바뀌지 않는다.
  - 오류가 두 판을 말하지 않으면 판을 적지 않은 문장이다.
  - 의존성 받기(`deps.go`)와 errcheck, Rust 도구 모음의 같은 사유는 판을 적지 않는다.
- **빌드 문맥은 하나다.**
  - 노드 기본 GOOS/GOARCH, 사용자 build tag 없음, CGO 끔이다. CGO의 예외는 [cgo를 켠 확인](#cgo를-켠-확인)이고 그때는 `cgo_enabled`다.
  - `GOFLAGS`를 비워 Go 기본값을 따른다. vendor 디렉터리가 없으면 `-mod=readonly`, 있으면 `-mod=vendor`다. `-mod=readonly`를 강제하면 vendor 모듈 프로젝트가 실패한다.
  - 이 값은 `target.properties`(goos, goarch, cgo_enabled, build_tags, go_flags, toolchain, tests)와 제약 `default_build_context_only`·`cgo_disabled`로 항상 기록한다.
  - 다른 tag·CGO·target 조합은 계획하지 않는다.
  - build constraint로 빠진 파일은 `files_skipped`와 `build_constraint_ignored_files`로 보인다.
- **go.mod 검사.**
  - 실행 전에 go.mod hash를 manifest와 대조한다. 다르면 `snapshot_integrity_failed`다.
  - `replace` 판정은 `go mod edit -json` 결과로 한다.
  - 마스킹 표지(`[REDACTED]`)가 든 대상과 절대 경로·스냅샷 밖 디렉터리 `replace`는 `skipped_policy`(`replace_outside_snapshot`)로 끝내고 `go list`·분석을 실행하지 않는다.
  - 스냅샷 안 `replace`는 허용한다.
- 운영자 모듈 캐시의 무결성은 go.sum 대조에 의존하고 `GOSUMDB=off`다. 원시 stderr에는 모듈 캐시나 GOROOT 절대 경로가 남을 수 있으므로 원시 bytes를 렌더링하지 않는다.

### Go 빌드 캐시

go vet·Staticcheck·errcheck는 모두 같은 패키지를 타입 검사한다. 그래서 attempt의 첫 Go 분석기 task가 캐시를 찾을 때 워커가 `GOCACHE`와 `STATICCHECK_CACHE`를 한 번 정하고 세 도구가 함께 쓴다. 공유 캐시가 없으면 task마다 빈 캐시를 scratch에 만들어 각자 처음부터 컴파일한다.

Go task가 없는 attempt(Go가 아닌 프로젝트, Go task 전에 끝난 attempt)는 프로젝트 캐시를 만들지도, 사용 시각을 바꾸지도, 정리하지도 않는다.

결정 기록은 A105다. 코드: [`gobuildcache`](../../internal/gobuildcache/gobuildcache.go), [`buildcache.go`](../../internal/worker/run/buildcache.go), [`agent/gobuildcache.go`](../../internal/agent/gobuildcache.go).

- **범위.** 에이전트 스위치(`--go-build-cache`, 기본 켬)가 켜져 있고 controller가 배정에 프로젝트(`project_id`)를 보내면 노드의 프로젝트 캐시 `<state>/cache/go-build/<project id>/<도구 키>/{go,staticcheck}`를 쓰고 attempt가 끝나도 남긴다.
  - 스위치가 꺼져 있거나 프로젝트를 보내지 않는 controller이면 attempt scratch의 `go-build-cache` 하나를 쓰고 attempt와 함께 지운다.
  - 프로젝트 캐시를 쓸 수 있었는데 쓰지 않은 attempt도 attempt 캐시를 쓰고 그 이유를 기록한다.
    - `cache_area_full`, `disk_space_low`: 에이전트가 공간이 없어 거절했다(아래 크기 상한).
    - `lock_unavailable`: 공유 잠금을 쥐지 못했다.
    - `discard_pending`: 비우기로 표시된 캐시를 다른 attempt가 쓰고 있다.
    - `unavailable`: 준비가 실패했다. 워커 로그는 `go_build_cache_unavailable`이다.
  - 노드끼리 캐시를 나누지 않는다.
  - 다른 프로젝트의 캐시는 읽지 않는다.
- **도구 키.** go, Staticcheck, errcheck 실행 파일의 실제 경로·크기·수정 시각의 hash다. A97의 실행 파일 정체와 같은 사실이다.
  - 도구를 바꾸면 빈 캐시로 시작한다.
  - 두 캐시는 항목마다 입력을 key로 쓴다. 입력은 파일 내용, toolchain build ID, 플래그, 패키지 디렉터리이고 Staticcheck는 자기 build ID를 salt로 더한다. 그래서 도구 키는 정확성을 위한 것이 아니라 바뀐 도구의 항목이 남지 않게 하는 것이다.
  - 한 주 동안 쓰지 않은 다른 도구 키 디렉터리는 그 프로젝트를 준비할 때 지운다.
- **결과는 같다.** 캐시는 결과의 입력이 아니다.
  - go 명령은 "build cache는 Go 소스, 컴파일러, 컴파일러 옵션의 변경을 올바르게 반영한다"고 문서화한다(`go help cache`). cgo로 가져온 C 라이브러리 변경만 예외다. CGO는 [cgo를 켠 확인](#cgo를-켠-확인)에서만 켜고, 그 한계는 거기에 있다.
  - Staticcheck 캐시는 Go 캐시를 옮긴 것이다. key는 패키지의 build ID, 설정, 분석기 이름, Go 버전, 의존 패키지의 facts hash, 실행 파일 build ID다. 근거는 honnef.co/go/tools v0.8.2의 `lintcmd/runner`·`go/loader/hash.go`다.
  - 실제 도구로 잰 동일성은 아래 측정에 있다.
- **동시 사용.** 같은 attempt의 읽기 전용 분석기([분석기 동시 실행](../EXECUTION.md#분석기-동시-실행))와 한 노드에서 함께 도는 같은 프로젝트의 두 attempt가 한 캐시를 쓴다. go 명령은 "cache는 go 명령의 동시 호출에 안전하다"고 문서화하고, Staticcheck 캐시는 같은 구현(항목을 임시 파일에 쓰고 rename)이다. 캐시 안의 항목을 지우는 일은 아래 정리뿐이고, 그것은 다른 attempt가 쓰는 동안 하지 않는다.
- **쓰지 않은 항목 정리.** 패키지 디렉터리가 key에 들어가고 attempt마다 작업 사본 경로(`ws-<attempt>`)가 다르므로 프로젝트 자기 패키지의 항목은 다음 attempt가 읽지 못하고 attempt마다 쌓인다(아래 측정에서 attempt마다 캐시의 약 4분의 1).
  - 두 캐시는 항목을 쓸 때 수정 시각을 한 시간에 한 번 갱신한다.
  - 그래서 프로젝트 캐시를 준비할 때 앞 attempt가 시작하기 1시간 10분 전보다 오래된 항목 파일(`*-a`·`*-d`)을 지운다.
  - 앞 attempt가 쓴 것은 남고 캐시 크기는 attempt 하나가 쓰는 양 근처에 머문다.
  - 정리는 다른 attempt가 캐시를 쓰는 동안 하지 않는다.
    - attempt는 잠금 파일 `<state>/cache/go-build/locks/<project id>.<도구 키>`에 공유 잠금(Linux·macOS·BSD `flock`, Windows `LockFileEx`)을 쥐고 task가 모두 끝나면 놓는다.
    - 잠금 파일을 캐시 디렉터리 밖에 두는 것은 Windows에서 열린 파일이 그 파일을 담은 디렉터리의 이름 바꾸기·지우기를 막기 때문이다.
    - 그래서 쓰는 중인 프로젝트의 오래된 도구 키 디렉터리도 지울 수 있다.
    - 치운 프로젝트의 잠금 파일은 치울 때, 캐시가 없어진 잠금 파일은 에이전트가 시작할 때 지운다.
    - 준비는 배타 잠금을 기다리지 않고 시도해 얻었을 때만 정리한다.
      - go 명령이 항목을 찾은 뒤 그 파일을 컴파일러에 넘기기 전에 다른 attempt가 지우면 도구가 실패할 수 있기 때문이다.
    - 공유 잠금을 쥐지 못하면(잠금이 없는 OS, 잠금 파일을 열 수 없음, 다른 준비의 배타 잠금이 2분 넘게 이어짐, 기다리는 중 attempt 취소) 그 attempt는 잠금 없이 프로젝트 캐시를 쓰지 않고 attempt 캐시로 간다(`lock_unavailable`).
    - 잠금은 파일 설명자에 붙으므로 멈춘 워커는 잠금을 남기지 않는다.
- **크기 상한과 공간.** 빌드 캐시는 노드 `cache` 영역에서 가장 낮은 순위다.
  - 의존성 받기와 모듈 캐시가 먼저다.
  - 에이전트는 5분마다 프로젝트 캐시의 합을 재서 상한을 넘으면 가장 오래 쓰지 않은 프로젝트 캐시부터 지운다(에이전트 로그 `go_build_cache_trimmed`).
    - 상한은 `--go-build-cache-max-bytes`(기본 10 GiB)와, `quota.cache_bytes`가 있으면 그 4분의 1, 없으면 캐시가 쓸 수 있는 공간(캐시 자신과 상태 디렉터리 파일 시스템의 남은 공간)의 4분의 1 가운데 작은 값이다.
    - 예를 들어 `quota.cache_bytes` 5 GiB이면 1.25 GiB다.
    - 영역 전체가 quota의 90% 이상이어도 지운다.
  - attempt는 영역이 quota의 90% 이상이거나, quota가 없을 때 남은 공간이 2 GiB보다 작으면 프로젝트 캐시를 받지 않고 attempt 캐시를 쓴다(`cache_area_full`, `disk_space_low`. 에이전트가 배정할 때 정하고, 영역은 30초에 한 번까지 잰다).
  - 의존성 받기는 영역의 남은 공간이 받을 수 있는 크기보다 작으면 먼저 에이전트에게 쓰지 않는 프로젝트 캐시를 지워 달라고 하고(워커 요청 `reclaim_cache`, 에이전트 로그 `go_build_cache_reclaimed`), 다시 잰 뒤에야 줄이거나 `cache_quota_exceeded`로 끝난다.
    - 그 attempt가 쥔 캐시와 다른 attempt가 쓰는 캐시는 지우지 않는다.
    - 그래서 빌드 캐시 때문에 의존성 받기가 실패하는 경우는 쓰는 중인 캐시가 공간을 차지한 동안뿐이다.
  - 지우는 캐시는 에이전트 잠금 아래에서 그 프로젝트의 attempt를 쥔 워커가 없음을 확인하고 이름을 바꿔 치운 뒤 지운다.
    - claim도 같은 잠금 아래에서 attempt를 기록하므로 attempt는 치우기 전의 캐시를 보거나 빈 캐시로 시작한다.
  - 지우다 멈춘 디렉터리(`.evict-*`)는 정리 차례마다 다시 지우고, 상한의 합에는 넣지 않는다.
  - 지우지 못한 것은 한 번만 로그에 남긴다(`go_build_cache_leftover_not_removed`).
  - [보존 정리](../OPERATIONS.md#보존-정리)는 보존 나이보다 오래 쓰지 않은 프로젝트 캐시를 `go_build_cache`로 세고 `apply`에서 지운다(쓰는 중이면 `go_build_cache_kept_in_use`).
  - `codeye cleanup`은 에이전트가 멈춰 있을 때만 지운다.
    - 어느 프로젝트가 쓰는지는 실행 중인 에이전트만 안다.
- **손상.** 두 캐시는 파일을 fsync하지 않고, 읽을 때 출력 파일의 크기만 확인한다(Go `cmd/go/internal/cache` `GetFile`, Staticcheck도 같다).
  - 호스트가 갑자기 멈추면(전원, 커널, WSL VM 중단) 크기는 맞고 내용이 0인 파일이 남을 수 있고, 그 항목은 매번 읽히므로 정리로도 지워지지 않는다.
  - Go 캐시의 출력 파일(`*-d`)을 크기를 유지한 채 0으로 채우면 다음 go vet이 `vet_failed`로 끝난다.
  - 그래서 둘을 한다.
    - 에이전트는 정상 종료 때 `<state>/cache/go-build/clean-stop`에 부팅 ID(Linux `/proc/sys/kernel/random/boot_id`)를 적는다. 정상 종료는 모든 attempt의 정리가 확인된 종료다.
    - 시작할 때 일을 받기 전에 이 표시가 없거나 부팅 ID가 다르면 모든 프로젝트 캐시를 지운다(에이전트 로그 `go_build_cache_discarded_after_unclean_stop`).
      - 표시는 읽은 뒤 지우므로 이번 실행이 멈추면 다음 시작이 다시 지운다.
      - 부팅 ID가 없는 Windows와 다른 OS에서는 표시만 본다.
    - 그리고 프로젝트 캐시를 쓴 Go 분석기 task가 `failed`로 끝나면 워커가 그 도구 키 디렉터리에 비우기 표시를 남기고 task 기록에 `discarded: true`를 적는다.
      - 다음 준비가 배타 잠금을 얻으면 내용을 비우고 `cold`로 시작한다.
    - 어느 쪽도 빌드 캐시 root 밖은 건드리지 않는다.
  - 빌드할 수 없는 프로젝트(타입 오류로 go vet이 실패)는 그래서 매번 cold로 분석한다.
- **기록.** 결과 manifest의 Go 분석기 task에 `build_cache`를 남긴다.
  - 필드는 `scope`(`attempt`·`project`), `state`(`cold`·`warm`), `bytes_before`, attempt 범위의 이유 `reason`, 비우기를 요청한 task의 `discarded`다.
  - 첫 Go task가 찾을 때 한 번 정하므로 그 attempt의 Go task는 실행 순서와 관계없이 같은 값이다(`discarded`만 실패한 task에 붙는다).
  - `warm`은 쓰지 않은 항목을 정리한 뒤에도 같은 도구로 앞 attempt가 남긴 항목(색인 파일 `*-a`)이 하나 이상 있었다는 뜻이다.
  - 도구가 그 항목을 실제로 읽었는지는 기록하지 않는다.
  - 비운 캐시와 항목이 없는 캐시는 `cold`다.
  - `bytes_before`는 정리 뒤 `go`·`staticcheck` 내용의 크기다.
  - 프로젝트를 보내지 않는 controller는 이 필드를 모르므로(결과 manifest를 엄격하게 읽는다) 그때는 남기지 않는다.
  - 보고서는 이 값을 쓰지 않는다.
    - 결과가 같기 때문이다.
  - 실행 비교와 시간 해석에 쓴다.
- **입력 key.** 캐시 위치와 상태는 [입력이 같은 예약 실행의 생략](../EXECUTION.md#입력이-같은-예약-실행의-생략)의 분석 환경 digest에 들어가지 않는다(hello `go_build_cache_root`, job `project_id`·`go_build_cache_refused`는 뺀다). 도구 버전 변화는 실행 파일 정체와 시작 때 확인한 버전으로 이미 key에 있다.
- **가림.** 캐시 경로는 노드 상태 디렉터리 아래에 있으므로 세 도구 모두 실행 명세의 `Redact`에 넣어 저장 stream에서 가린다(캐시를 만들 수 없을 때 go 명령이 경로를 출력한다). 실행기가 캡처한 stream을 가린 뒤 분석기가 읽으므로 도구 오류 문장에도 경로 대신 `[REDACTED]`가 남는다. Windows의 도구는 경로를 `/`로도 찍으므로 경로를 두 구분자 형태로 모두 가린다.
- **Windows.** 같은 코드로 동작한다. 잠금은 `LockFileEx`이고 기다리지 않는 시도(`LOCKFILE_FAIL_IMMEDIATELY`)를 100ms마다 되풀이한다. 배타에서 공유로 바꿀 때는 놓고 다시 쥔다. 부팅 ID가 없으므로 정상 종료 표시만으로 시작 때 캐시를 남길지 정한다. Windows에서는 다른 프로세스(남은 도구, 백신·색인기)가 연 파일을 지우거나 그 파일이 든 디렉터리의 이름을 바꿀 수 없으므로 동작마다 다음과 같이 한다. 어느 경우도 준비나 attempt를 실패시키지 않는다.
  - 쓰지 않은 항목 정리: 열린 항목은 건너뛰고 다음 준비가 다시 지운다.
  - 오래된 도구 키 디렉터리: 지우지 못하면 남기고 다음 준비가 다시 지운다.
  - 비우기 표시: 비우지 못하면 그 attempt는 attempt 캐시를 쓰고(`discard_pending`) 표시는 남아 다음 준비가 다시 비운다.
  - 비정상 종료 뒤 시작: 이름을 바꾸지 못한 프로젝트 캐시는 그 도구 키 디렉터리마다 비우기 표시를 남겨 내용을 그대로 쓰지 않게 하고 로그(`go_build_cache_discarded_after_unclean_stop`의 실패 목록)에 남긴다.
  - 상한·회수·보존 정리로 프로젝트 캐시 치우기: 이름을 바꾸지 못하면 그대로 두고 다음 차례에 다시 고른다. 이름을 바꾼 뒤 지우지 못한 `.evict-*`는 차례마다 다시 지우고 한 번만 로그에 남긴다.
  - 정상 종료 표시: 열어 둔 채로 두지 않는 작은 파일이라 차이가 없다.

  CI의 Windows 작업은 `go test ./...`로 이 동작들을 실제 Windows 파일 시스템에서 시험한다(TC-587~589·596·597 포함). 열린 파일이 지우기를 막지 않는 Linux 등에서는 같은 시험이 바로 지워지는 쪽을 확인한다.

**저장소가 캐시를 해칠 수 있는가.** 세 도구는 고정 환경으로 실행한다(`GOENV=off`, `GOFLAGS=`, `GOWORK=off`, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`, `GOCACHE`·`STATICCHECK_CACHE`는 워커가 정함).

- 저장소 파일은 캐시 위치를 바꾸지 못한다.
  - `go.mod`에는 그런 지시가 없고, `go.env`·`GOFLAGS`는 읽지 않으며(`-toolexec`·`-trimpath` 같은 플래그도 들어오지 않는다), `staticcheck.conf`에는 캐시 설정이 없다.
  - go vet은 `//go:generate`를 실행하지 않고(`go generate`만 실행한다), CGO가 꺼져 C 컴파일러를 부르지 않는다.
  - `go.work`는 `GOWORK=off`로 무시한다.
  - `vendor/`의 패키지는 내용이 key에 들어간다.
- 그래서 분석하는 코드가 캐시에 넣을 수 있는 것은 같은 입력에 대한 도구 자신의 출력뿐이고, 그 항목은 같은 입력이 다시 올 때만 읽힌다.
- 남는 경로는 같은 OS 계정이다.
  - 저장소 코드를 실행하는 task(기존 테스트, 허가된 빌드 스크립트)에는 이 캐시를 주지 않지만, 그 코드는 에이전트와 같은 계정으로 실행되므로 상태 디렉터리의 다른 파일(운영자 모듈 캐시, 받기 캐시, journal)처럼 이 캐시 파일도 고칠 수 있다.
  - Go 캐시의 색인은 서명되지 않으므로 그렇게 심은 항목은 그 캐시를 쓰는 다음 분석이 믿는다.
- 프로젝트별 배치는 분석 도구끼리의 경계일 뿐이다.
  - 분석 도구만으로는 다른 프로젝트의 캐시에 닿지 못하지만, 노드가 실행하는 저장소 코드(테스트·빌드 task)는 에이전트 계정으로 `<state>/cache/go-build/` 아래 어느 프로젝트의 캐시든 고칠 수 있다.
  - 이것은 공유 의존성 캐시와 같은 경계이고 보안 경계가 아니다.
  - 더 막지 않는다.
  - [보안](../SECURITY.md)에 적었다.

**측정(12 논리 CPU WSL2, 다른 작업이 함께 돌던 머신, load average 9~28).**

- go1.27.4, Staticcheck 2026.2.2(0.8.2), errcheck v1.30.0.
- CODEYE가 주는 환경과 argv 그대로(위 표, `go list -e -json=…`, `go vet -json`, `staticcheck -f json -checks … -tests=true -show-ignored`, `errcheck -mod=readonly`) 세 도구를 차례로 실행하고 `nice -n 10`으로 쟀다.
- attempt마다 원본을 새 디렉터리에 복사했다.
- 모듈은 로컬 모듈 캐시를 `GOPROXY=file://…`로 읽어 별도 디렉터리에 채운 것을 `GOPROXY=off`로 읽었다.
- 표본은 이 저장소의 두 시점(`fixtures` 제외: Go 파일 1,143개와 285개)과 작은 합성 모듈(패키지 둘)이다.
- 구성마다 세 번씩 재서 중앙값과 [최소..최대]를 적는다.
- 벽시계 초 / CPU 초.

| 표본 | 도구마다 빈 캐시 | attempt 안에서 공유 | 같은 스냅샷의 앞 attempt가 남긴 캐시 | 작은 변경 뒤 |
|---|---|---|---|---|
| 이 저장소 현재 | 87.8 [85.4..88.2] / 676 | 45.3 [41.9..45.9] / 324 | 31.5 [27.8..35.5] / 221 | 29.0 [28.5..32.0] / 221 |
| 이 저장소 이전 시점 | 43.2 [40.3..46.1] / 331 | 19.8 [18.3..20.6] / 151 | 7.3 [6.7..8.3] / 57 | 7.2 [7.2..7.4] / 57 |
| 합성 모듈 | 11.3 [11.1..22.3] / 44 | 4.6 [4.6..5.1] / 18 | 0.37 [0.37..0.41] / 0.8 | 0.37 [0.36..0.38] / 0.8 |

- 현재 표본의 도구별 중앙값은 도구마다 빈 캐시 go vet 19.7·Staticcheck 37.8·errcheck 30.1초, 공유 20.3·22.1·1.8초, 남긴 캐시 9.4·20.5·1.7초다.
- 남긴 캐시에서도 현재 표본이 이전 시점만큼 줄지 않는 것은 패키지 디렉터리가 key에 들어가 프로젝트 자기 패키지(여기서는 대부분의 시간)를 attempt마다 다시 컴파일하기 때문이다.
  - 표준 라이브러리와 의존 모듈만 맞는다.
- 이전 시점 표본의 도구별 중앙값은 도구마다 빈 캐시 go vet 12.7·Staticcheck 17.1·errcheck 13.3초, 공유 12.9·6.3·0.5초, 남긴 캐시 2.5·4.2·0.5초다.
- 작은 변경은 패키지 하나의 함수에 Staticcheck가 잡는 대입을 넣고 많이 쓰이는 함수 하나에 `Deprecated:` 주석을 단 것이다(다른 패키지의 호출부에 SA1019가 새로 나온다).
- 합성 모듈의 변경은 printf 인자를 고치고 함수 하나를 deprecated로 둔 것이다.
- 캐시 크기는 이전 시점 표본에서 첫 attempt 뒤 Go 225 MB·Staticcheck 19 MB였고 attempt마다 66 MB·16 MB가 늘었다.
  - 현재 표본은 첫 attempt 뒤 417 MB·60 MB, attempt마다 241 MB·57 MB가 늘었다(위 "쓰지 않은 항목 정리"가 이것을 지운다).

**동일성.** 모든 구성의 모든 명령에 대해 종료 코드·stdout·stderr를 작업 사본 경로만 가린 채 같은 소스를 도구마다 빈 캐시로 돌린 실행과 비교했다.

- 표본 셋의 세 번씩, 작은 변경 뒤(변경 전 캐시를 쓴 실행을 변경한 소스의 빈 캐시 실행과 비교)를 포함해 모두 같았다.
- 타입 오류 패키지를 둔 합성 모듈도 같았다(빈 모듈 캐시는 아래).
- 쓰지 않은 항목 정리도 같은 방식으로 확인했다.
  - 이전 시점 표본에서 캐시를 채우고 모든 수정 시각을 두 시간 앞으로 옮긴 뒤 같은 스냅샷을 분석하고, 다시 두 시간 옮겨 정리 규칙을 적용하면 캐시가 290 MB·36 MB에서 225 MB·20 MB로 줄었고, 그 캐시로 변경한 소스를 분석한 시간(6.8초)과 결과는 정리하지 않은 캐시와 같았다(두 번).
- CODEYE 수준에서는 실제 워커가 같은 프로젝트를 두 번 분석해 둘째가 `warm`이고 보고서와 관측 envelope이 첫째와 같음을, 에이전트를 거쳐 같은 프로젝트의 claim 둘로도 CI에서 시험한다(TC-564, go vet).
- go vet은 서로 import하지 않는 패키지를 끝나는 순서대로 출력한다. 캐시와 관계없는 차이이고, 워커가 저장 전에 순서를 정한다([go vet](#go-vet)의 저장하는 순서, TC-730).

**CODEYE 수준의 확인.** `TestGoBuildCacheOnRealTools`로 실제 워커와 Go 분석기 셋(그리고 gofmt)을 돌려, task마다 빈 캐시, attempt 캐시, 프로젝트 캐시 cold, warm, 그리고 변경한 소스의 task별 빈 캐시와 warm을 한 번씩 비교했다.

- 정규화한 보고서와 관측 envelope(두 순차 실행 사이에서도 달라지는 값만 뺀 [동일성 확인](../EXECUTION.md#분석기-동시-실행)의 비교)이 모두 같은 소스의 task별 빈 캐시 실행과 같았다.
- 아래 표는 attempt 전체 벽시계 초이고 칸마다 한 번 쟀다. 모두 같은 머신이다.
- "보강 뒤"가 첫 Go task에서 캐시를 열고 잠금을 쥐고 쓰지 않은 항목을 정리하는 코드다.

| 실행 | 표본 | 슬롯 | load average | task별 빈 캐시 | attempt 캐시 | 프로젝트 cold | 프로젝트 warm | 변경 뒤 warm(그 소스의 빈 캐시) |
|---|---|---|---|---|---|---|---|---|
| 보강 전 | 이 저장소 이전 시점(285 Go 파일) | 1 | 5~17 | 46.2 | 24.0 | 22.0 | 9.3 | 9.4 (47.3) |
| 보강 전 | 이 저장소 현재(1,143 Go 파일) | 3 | 5~17 | 87.4 | 48.7 | 46.9 | 35.2 | 37.9 (89.8) |
| 보강 뒤 | 이 저장소 현재(병합 뒤 1,162 Go 파일) | 3 | 시작 1.8, 끝 12.9 | 80.8 | 46.2 | 44.4 | 34.1 (캐시 493 MB) | 재지 않음 |

**빈 모듈 캐시의 줄 순서.** 의존 모듈이 없는 표본(빈 `GOMODCACHE`)에서는 비교가 같지 않았다.

- 원인은 캐시가 아니라 줄 순서다.
  - go 명령은 없는 모듈마다 `go: downloading …` 줄과 `module lookup disabled` 오류를 동시에 찍는다.
  - 빈 캐시 네 번과 warm 한 번을 stream별로 비교하면 `go list`의 stdout은 다섯 가지, stderr는 두 가지, `go vet`의 stderr는 두 가지였지만 줄을 정렬하면 모두 하나였다.
  - Staticcheck와 errcheck 자체의 stdout·stderr는 다섯 번 모두 byte 단위로 같았다(두 도구의 task도 `go list`를 먼저 실행하므로 명령 묶음 비교는 다르게 나온다).
- 워커는 go vet task의 `go.vet` 두 stream과 `go.list` stderr를 저장하기 전에 구조로 순서를 정한다(아래 [저장하는 순서](#go-vet)).
  - 그 규칙은 `go: downloading` 줄과 머리줄 앞의 줄을 정렬하므로 위의 빈 캐시 stderr 차이는 저장 bytes에서 없어진다(`TestOrderGoStderr`의 순열 사례).
- `go.list` stdout과 Staticcheck·errcheck task의 `go list` 실행 stream은 받은 그대로 저장하므로 그쪽 차이는 남는다.
  - 그런 task는 `dependency_unavailable`로 실패하거나, 받기를 끈 노드에서 `go_modules_not_cached`로 끝난다([받기를 끈 노드의 없는 모듈](dependencies.md#받기를-끈-노드의-없는-모듈)).
- 예약 생략은 저장 stream이 아니라 입력 digest로 정하므로 이 줄 순서는 생략과 관계없다.

### go vet

| 실행 이름 | argv | 용도 |
|---|---|---|
| `go.version` | `go version` | 도구 버전·플랫폼 |
| `go.modedit` | `go mod edit -json` | module path와 디렉터리 `replace` |
| `go.list` | `go list -e -json=Dir,ImportPath,Name,GoFiles,CgoFiles,IgnoredGoFiles,TestGoFiles,XTestGoFiles,Incomplete,Error,DepsErrors <patterns>` | 패키지·파일 inventory |
| `go.vet` | `go vet -json <patterns>` | 진단 |
| `go.list.compiled` | `go list -e -export -test -json=ImportPath,ForTest,Incomplete,Error,DepsErrors <patterns>` | 첫 `go.vet`이 패키지 타입 오류로 끝났을 때만: 컴파일되는 패키지 확인 |
| `go.vet.split` | `go vet -json <컴파일되는 패키지>` (`GOFLAGS=-overlay=…`) | 그때만: 정본 진단([두 번째 실행](#타입-오류-패키지를-뺀-두-번째-실행)) |

앞 단계가 취소·timeout·미지원·거부·정리 불확실로 끝나면 뒤 단계를 실행하지 않는다. scratch는 `<Scratch>/go-vet/<task>/{exec/, observations.json, gocache/, gopath/, tmp/, config/}`다.

출력 사실(go1.27):

- `go vet -json`은 진단이 있어도 exit 0이므로 진단 유무는 stdout parser가 정한다.
- stdout은 단위마다 최상위 JSON 객체가 이어 붙고 진단 없는 단위도 `{}`를 낸다.
- 서로 import하지 않는 패키지는 함께 검사되고 끝난 순서대로 출력된다. 그래서 stdout의 객체 순서와 stderr의 `# <패키지>` 묶음 순서는 실행마다 다르다.
- 타입 오류 패키지는 stdout에 아무것도 내지 않고 stderr `vet: <path>:L:C: msg`와 exit 1이다.
- JSON은 경로의 역슬래시와 `&`·`<`·`>`를 escape하므로 escape 형태까지 마스킹한다.

**저장하는 순서.** 도구가 끝난 순서가 저장 bytes·digest를 바꾸지 않도록 워커는 go vet task의 `go.vet` 두 stream과 `go.list` stderr를 저장하기 전에 구조만 보고 순서를 정한다([`order.go`](../../internal/worker/analysis/govet/order.go)).

- byte를 바꾸거나 더하거나 빼지 않고 줄이나 묶음 단위로만 옮기며, stderr parser가 줄에 주는 뜻(패키지는 `# ` 머리줄만 정하고, tab이나 공백으로 시작하는 줄은 앞 줄의 이어짐)을 바꾸지 않는다.
- stdout은 최상위 JSON 객체 하나와 그 뒤의 공백이 한 묶음이고, 객체의 key(패키지 key를 정렬해 이은 것), 같으면 묶음의 bytes 순으로 놓는다.
  - 앞쪽 공백은 맨 앞에 남는다.
- stderr는 세 부분이다.
  - 어디에 있든 `go: downloading <모듈> <버전>` 줄을 모두 맨 앞에 정렬해 놓는다(그 줄은 패키지도 이어짐도 없다).
  - 다음은 첫 머리줄 앞의 줄로, 이어짐 줄이 없으면(모두 패키지 없는 줄) 정렬하고 있으면 받은 순서대로 둔다.
  - 마지막은 `# `로 시작하는 줄(go 명령의 패키지 머리줄)부터 다음 머리줄 앞까지의 묶음으로, bytes 순(머리줄이 앞이다)으로 놓는다.
- 안정하지 않은 것: 머리줄 묶음 뒤에 go 명령이 찍은 `go: downloading` 아닌 줄은 그 앞에 잡힌 묶음에 붙어 옮겨지므로 위치가 실행마다 다를 수 있고, 묶음 안의 줄 순서는 받은 그대로다.
- `go.list` stdout과 Staticcheck·errcheck task의 `go list` 실행 stream은 받은 그대로 저장한다.
- 잘렸거나 끝까지 읽지 못한 stream, 최상위 JSON 객체의 연속으로 끝까지 읽히지 않는 stdout, 줄바꿈으로 끝나지 않는 stderr는 추측하지 않고 받은 그대로 저장한다.
- 관찰 문서의 `raw_ref`(stdout sha256, 순번, byte 범위)와 `stderr_failures`의 byte 위치는 저장한 bytes를 가리킨다.
  - 그래서 저장 stream은 도구가 쓴 bytes를 모두 담지만 도구가 쓴 순서는 아니다.
- Staticcheck와 errcheck의 출력은 도구가 정렬해 내므로 같은 입력에서 byte 단위로 같다. 그래서 순서를 고치지 않는다.

성공은 다음이 모두 맞을 때다.

- 네 실행이 모두 exit 0·정리 확인·잘림 없음.
- go.mod를 읽음, 스냅샷 밖 `replace` 없음, drift 없음.
- vet stdout을 남김없이 해석.
- analyzer·타입·의존·toolchain·모듈 오류 없음, `go list` 오류·불완전 패키지 없음.
- 분석 패키지 1개 이상.

stderr의 `go:` 경고 줄은 기록하지만 그것만으로 실패하지 않는다. 여러 조건에 걸리면 먼저 나오는 사유를 쓴다.

| 우선 | 조건 | 상태 / reason | exit class |
|---|---|---|---|
| 1 | 실행 하나라도 정리 `uncertain` | failed / `cleanup_uncertain` | execution_error |
| 2 | 취소 | cancelled / `cancelled` | cancelled |
| 3 | timeout | timed_out / `timeout` | timeout |
| 4 | executor `unsupported`·`start_failed`·`rejected` | unsupported / `execution_unsupported`, failed / `tool_start_failed`·`execution_rejected` | not_run |
| 5 | `go version` 해석 불가 | failed / `tool_version_unrecognized` | configuration_error |
| 6 | `go mod edit -json` 실패 | failed / `go_mod_unreadable` | configuration_error |
| 7 | 스냅샷 밖 디렉터리 `replace` | skipped_policy / `replace_outside_snapshot` | not_run |
| 8 | 단계 미실행 | failed / `vet_not_run` | not_run |
| 9 | workspace drift | failed / `workspace_drift` | execution_error |
| 10 | toolchain 부족 · 모듈 없음 · 의존 모듈 없음 | failed / `toolchain_unavailable`·`go_module_missing`·`dependency_unavailable`, 받기를 끈 노드의 캐시에 없는 모듈은 unsupported / `go_modules_not_cached`([받기를 끈 노드의 없는 모듈](dependencies.md#받기를-끈-노드의-없는-모듈)) | configuration_error |
| 11 | `matched no packages` | unsupported / `no_analyzable_packages` | configuration_error |
| 12 | 출력 잘림·불완전 | failed / `output_truncated` | execution_error |
| 13 | JSON 손상·형태 오류 | failed / `output_unparsed` | execution_error |
| 14 | 패키지 타입 오류(두 번째 실행으로 분석한 패키지가 없거나 두 번째 실행에도 남음) | failed / `package_errors` | execution_error |
| 15 | vet 기타 비정상 exit · list 오류 · analyzer 오류 | failed / `vet_failed`·`package_load_error`·`analyzer_error` | execution_error |
| 16 | vet exit 0이지만 분석 패키지 0개 | unsupported / `no_analyzable_packages` | configuration_error |

`partial_parse`는 실패했는데 vet stdout을 일부 읽은 경우에만 true다. 오프라인에서 의존 모듈이 없으면 내려받지 않고 `dependency_unavailable`(또는 `go_modules_not_cached`)이며 빈 scratch 모듈 캐시에 모듈 파일이 생기지 않는다(go 명령은 `cache/download/…/@v/<버전>.lock` 잠금 파일만 만든다).

**관찰 문서 `go_vet_observations` v0.1.** go vet은 [전용 schema](../../schemas/go-vet-observations.schema.json)의 문서를 바이트 고정으로 쓴다([예시](../../examples/observations-go-vet.json)).

- 두 번째 실행이 더한 것 말고는 형식을 바꾸지 않는다. 더한 것은 실행 이름 `go.list.compiled`·`go.vet.split`과 선택 필드 `coverage.units_not_analyzed`, inventory의 `test_files_not_analyzed`다.
- 보고서 decoder가 규칙 문맥을 합성한다.

- `rule_id`는 analyzer 이름이고 `raw_severity`는 항상 null이다. 메시지의 workspace 접두는 상대 경로로, GOROOT·모듈 캐시·scratch·스냅샷 경로는 `$GOROOT` 같은 이름으로 바꾼다.
- ID는 `obs_` + sha256(도구, package key, rule, 정규화 위치, 메시지, 같은 튜플 순번) 앞 20자다. `raw_ref`는 `go.vet` stdout의 sha256, 최상위 값 순번, RFC 6901 JSON pointer, byte 범위다. `stream_index`는 ID에 넣지 않는다.
- 패키지 상태는 `analyzed_clean`, `analyzed_with_findings`, `failed_typecheck`, `dependency_unavailable`, `load_error`, `not_analyzed`, `unknown`이다.
  - vet이 완전히 성공했을 때만 진단 없는 패키지가 `analyzed_clean`이다. 실패한 실행의 진단 없는 패키지는 `unknown`이다.
  - manifest에는 있지만 `go list`가 보고하지 않은 Go 파일은 `not_analyzed`(`not_listed_by_go_command`)다.
  - `processed_go_files`는 분석 패키지의 파일 수이고 `unknown`이 하나라도 있으면 null이다.
- 한계 코드는 항상 `default_build_context_only`·`cgo_disabled`다.
  - 조건에 따라 `build_constraint_ignored_files`, `unlisted_go_files`, `no_offline_module_cache`, `go_work_ignored`, `vendor_directory_used`, `tool_version_untested`, `workspace_drift`, `unattributed_vet_package_key`, `local_replace_outside_snapshot`을 더한다.
  - 받기 캐시를 쓰면 `no_offline_module_cache` 대신 `dependencies_prepared` 또는 `dependencies_partially_prepared`다. Staticcheck도 같다.
- 보고서는 실행 이름과 stdout sha256으로 result manifest의 `executions[].name`과 artifact에 다시 연결하고, 스냅샷은 `snapshot_manifest_digest`로 식별한다.

go vet은 composite 안에서도 계획(key·제목·필수·단계), 실행, 문서 바이트가 단독 `govet.Handler`와 같다. 규칙 문맥은 `codeye-go-vet-default` v1(selection `[]`, `repository_config=none`, `source_suppressions=none`)로 합성한다. go vet의 분석기 집합은 toolchain 버전이 정하고 저장소 설정과 억제 문법이 없기 때문이다.

### Staticcheck

작업 사본의 모듈 디렉터리에서 차례로 실행한다.

1. `go version` — toolchain 식별(실패·미인식 시 중단)
2. `staticcheck -version` — 도구 식별(실패·미인식 시 중단)
3. `go mod edit -json` — 모듈 경로와 replace. 스냅샷 밖 filesystem replace는 `go list` 전에 거부(`skipped_policy`, `replace_outside_snapshot`)
4. `go list -e -json=<필드> ./...` — 같은 build context의 패키지 목록(처리·무시 파일 결정)
5. `staticcheck -f json -checks SA*,U1000,-SA1014,-SA1017,-SA2000,-SA2002,-SA4021,-SA5009 -tests=true -show-ignored ./...`
6. 5가 패키지 타입 오류(`compile` 레코드)로 끝났을 때만: `go list -e -export -test …`(`go.list.compiled`), 그리고 컴파일되는 패키지의 같은 검사 `staticcheck.split`([두 번째 실행](#타입-오류-패키지를-뺀-두-번째-실행))

**규칙 팩 `codeye-go-staticcheck` v2.**

- SA(정확성·동시성·테스트·죽은 코드·성능)와 U1000(미사용 코드)을 실행한다. S1·ST는 실행하지 않는다.
- 제외한 SA 검사는 go vet 중복이다.
- `-checks`가 저장소 `staticcheck.conf`의 checks를 대체하므로 `repository_config=overridden`, `config_files=[]`다.
- 범주는 SA1019·U1000 → maintainability, SA2 → concurrency, SA3 → test_gap, SA6 → performance, 나머지 → correctness다.
- 원문 severity(`error`)는 그대로 둔다.

**소스 안 억제(`-show-ignored`, `reported`).**

- `//lint:ignore`·`//lint:file-ignore`로 숨긴 문제는 severity `ignored` 레코드로 나오고 `suppressed=true` 관찰이 된다. 제약 `source_suppressed_observations`를 남긴다.
- 숨긴 문제만 있어도 exit 1이므로 exit class는 억제되지 않은 관찰로 정한다.
- 이유가 빠진 잘못된 지시문은 `compile` 레코드(`malformed linter directive`)로 `package_errors` 실패다. 아무것도 숨기지 않은 지시문은 규칙 `staticcheck`의 일반 관찰이 된다.
- **U1000은 억제를 보고하지 않는다.** 선언 위의 `//lint:ignore U1000`·`//lint:file-ignore U1000`, 생성 파일 표지(`// Code generated … DO NOT EDIT.`)는 `-show-ignored`에서도 기록을 남기지 않는다. 그래서 `unreported_suppression_rules=["U1000"]`이고 사라진 U1000 finding은 `source_suppressions_hidden`이다. 생성 파일 표지가 있어도 SA 검사는 보고된다.

**버전 계약.**

- `staticcheck -version` 출력 `staticcheck 2026.2.2 (0.8.2)`에서 `2026.2.2 (0.8.2)`를 읽는다.
- 개발 빌드(`staticcheck (devel, …)`)나 형식 불일치는 check 전에 `failed`(`tool_version_unrecognized`)다. 시작 probe에서 거부되면 대역이 `tool_unavailable`이다.
- JSON parser는 2026.2 레코드 형식에 고정했다.

**종료 코드와 결과.** `-fail` 기본값에서 문제가 하나라도 있으면 exit 1, 없으면 0, 사용법 오류·crash는 2다. compile 레코드와 `err:` 치명 오류도 exit 1이므로 stdout·stderr parser가 결과를 정한다.

| 관측 | 결과 |
|---|---|
| exit 0, 레코드 없음, stderr 없음 | succeeded / `success_without_findings` |
| exit 1, 검사 레코드만, stderr 정상 | succeeded / `success_with_findings` |
| exit 1, `ignored` 레코드만 | succeeded / `success_without_findings`(관찰은 모두 `suppressed`) |
| exit 0 + stderr `matched no packages` | unsupported / `no_analyzable_packages` |
| exit 1 + `compile` 레코드(타입 오류) | 두 번째 실행이 정한다. 분석한 패키지가 없거나 두 번째 실행에도 남으면 failed / `package_errors`, 다른 패키지 관찰 보존, 처리 파일 모름 |
| 오프라인 의존 누락, toolchain 부족, go.mod 모듈 누락 | failed / `dependency_unavailable`·`toolchain_unavailable`·`go_module_missing`(configuration_error). 받기를 끈 노드의 캐시에 없는 모듈은 unsupported / `go_modules_not_cached`(go vet과 같다) |
| exit 1 + `err:`만, exit 2, signal | failed / `staticcheck_failed` |
| exit 0인데 레코드 있음 | failed / `exit_status_mismatch` |
| stdout 잘림·손상 | failed / `output_truncated`·`output_unparsed` |
| timeout·취소·정리 불확실 | timed_out, cancelled, failed/`cleanup_uncertain` |

### go vet과 Staticcheck 중복

Staticcheck는 go vet을 실행하지 않는 별도 엔진이다. 같은 구성을 보고하는 다음 검사는 선택에서 뺀다.

| 제외한 Staticcheck 검사 | 같은 구성을 보고하는 go vet analyzer |
|---|---|
| SA1014 | unmarshal |
| SA1017 | sigchanyzer |
| SA2000 | waitgroup |
| SA2002 | testinggoroutine |
| SA4021 | appends |
| SA5009 | printf |

SA4000(동일 피연산자)은 go vet `bools`보다 넓어 유지한다.

### 타입 오류 패키지를 뺀 두 번째 실행

**무엇을 하는가.** 한 패키지가 타입 검사에 실패해도 go vet, Staticcheck, errcheck가 나머지 패키지의 결과를 내게 한다. 워커는 컴파일되는 패키지만 한 번 더 분석한다([A155](../decisions/analyzers.md#분석기)).

- go vet, Staticcheck, errcheck는 패키지마다 타입을 검사한다.
- 한 패키지가 타입 검사에 실패하면 go vet·Staticcheck는 `package_errors`로 끝나고, errcheck는 처음 깨진 패키지에서 멈춘다(종료 2, `errors while loading package`).
- 시험 파일 하나가 cgo로만 정의되는 이름을 쓰는 것만으로도 그렇다(`CGO_ENABLED=0`).

1. **컴파일 확인.** `go list -e -export -test -json=ImportPath,ForTest,Incomplete,Error,DepsErrors <patterns>`(`go.list.compiled`, errcheck는 `-mod` 플래그를 함께 준다)로 패키지를 나눈다.
   - 패키지와 시험 변형이 모두 컴파일됨: 그대로 분석한다.
   - 패키지는 컴파일되고 시험 변형(`ForTest`가 그 패키지)만 안 됨: 시험 파일 없이 분석한다(사유 `tests_failed_typecheck`).
   - 패키지 자신이 안 됨(`failed_typecheck`) 또는 그런 패키지를 import해 `DepsErrors`만 있음(`imports_failed_package`): 뺀다.
2. **두 번째 실행.** 남은 패키지의 import path로 같은 argv를 실행한다. 실행 이름은 `go.vet.split`, `staticcheck.split`, errcheck는 `go.list.split`과 `errcheck.split`이다.
   - 시험 파일을 뺄 패키지는 go build overlay `{"Replace":{"<파일>":""}}`가 그 파일을 지운다. 작업 사본의 두 경로 형태를 모두 적는다.
   - overlay 파일은 task scratch에 있고 `GOFLAGS=-overlay=<경로>`로 넘기므로 기록되는 argv에는 노드 경로가 없다.
   - 다른 환경(`CGO_ENABLED=0`, `GOPROXY=off`, 캐시)은 같다.
   - 컴파일 확인이 패키지를 빼면 그 전에 [cgo를 켠 확인](#cgo를-켠-확인)을 할 수 있다.
3. **결과.** 두 번째 실행이 정본이다. 관찰의 `raw_ref`는 그 실행을 가리키고, 첫 실행과 컴파일 확인도 실행 기록과 stream으로 남는다. 분석한 패키지가 하나 이상이고 두 번째 실행이 성공 조건을 채우면 작업은 성공한다.
   - 뺀 패키지는 go vet inventory와 Staticcheck 단위에 `failed_typecheck` 같은 상태로 남고 처리 파일이 아니다.
   - 시험 파일만 뺀 패키지는 그 시험 파일이 처리 파일에 없다. go vet inventory에서는 `test_files_not_analyzed`다.
   - `coverage.units_not_analyzed`에 패키지마다 64개까지 남는다. 필드는 `unit`(import path), `path`(스냅샷 기준 디렉터리), `scope`(`package`·`test_files`), `reason`이다.
   - 제약 `packages_not_analyzed`(뺀 패키지가 있음), `package_tests_not_analyzed`(시험 파일 없이 분석한 패키지가 있음)가 남는다.
   - 성공한 Staticcheck envelope에는 tool error가 없어야 하므로 컴파일 확인의 메시지는 싣지 않는다. 원문은 `go.list.compiled` stream에 있다.
4. **미사용 코드.** 시험 파일 없이 분석한 패키지의 Staticcheck U1000 결과는 뺀다. 시험에서만 쓰는 도우미가 미사용으로 보고되기 때문이다. 제약 `unused_findings_dropped_without_tests`가 남는다. go vet에는 미사용 코드 검사가 없고(`unusedresult`는 특정 호출의 결과를 버린 곳을 본다), errcheck는 버린 오류만 본다.
5. **보고서.** 성공한 작업의 `units_not_analyzed`는 정적 분석 공백 한 줄씩이다. 코드는 `packages_not_analyzed` 또는 `package_tests_not_analyzed`, 대상은 `<작업 key> · <디렉터리>`, 상세는 사유다.

**한계.**

- 분석한 패키지가 없거나, 컴파일 확인을 읽지 못하거나, 두 번째 실행이 다시 실패하면 실패다.
- 타입 오류가 아닌 load 오류와 모듈 없음(`dependency_unavailable`, `go_modules_not_cached`)은 두 번째 실행을 하지 않는다.

### cgo를 켠 확인

**무엇을 하는가.** cgo로만 정의되는 이름을 쓰는 패키지는 `CGO_ENABLED=0`에서 타입 검사에 실패한다. 의존 모듈(go-sqlite3의 `sqlite3.Error` 등)이 그 이름을 정하면 저장소 패키지가 모두 빠질 수 있다. 위 컴파일 확인이 패키지나 시험 파일을 빼면 워커는 cgo를 켜고 한 번 더 확인한다([A179](../decisions/analyzers.md#분석기)).

1. **조건.** job에 [저장소 코드 실행 허가](../ANALYZERS.md#저장소-코드-실행-허가)가 있고(포크 PR head는 없음) 운영자 tool path(`--toolchain-path`)에 `cc`가 있다. Windows는 시도하지 않는다.
   - 허가가 없으면 제약 `cgo_not_allowed`, 컴파일러가 없으면 `cgo_compiler_unavailable`이다. 보고서는 사유마다 정적 분석 공백 한 줄이다. 공백 이름은 "저장소 코드 실행 허가가 없어 cgo 없이 분석함"과 "노드에 C 컴파일러가 없어 cgo 없이 분석함"이고 대상은 작업 key 목록이다.
2. **확인.** cgo를 켠 `go list`(`go.list.cgo`)와 컴파일 확인(`go.list.compiled.cgo`)을 실행한다. errcheck는 `-mod` 플래그를 함께 준다.
3. **선택.** cgo 확인이 분석하는 패키지가 더 많으면, 같으면 시험 파일까지 분석하는 패키지가 더 많으면 두 번째 실행(`go.vet.split`, `staticcheck.split`, `go.list.split`·`errcheck.split`)을 cgo로 한다. 아니면 cgo 없는 두 번째 실행이고 제약 `cgo_not_used`다.
   - cgo로도 컴파일되지 않는 패키지(헤더 없음 등)는 `failed_typecheck`로 빠지고 나머지는 cgo로 분석한다.
   - 쓰지 않은 cgo 확인은 문서의 실행 목록에 없고 작업의 실행 기록에만 있다. 시간 초과면 cgo 없는 결과로 돌아가고, 정리가 불확실하거나 취소되면 작업이 그 실행으로 끝난다.
4. **환경.** `CGO_ENABLED=1`, `CC`와, 있으면 `CXX`·`PKG_CONFIG`는 tool path에서 찾은 절대 경로다. `PATH`는 go 디렉터리 뒤에 tool path 디렉터리다. `CGO_CFLAGS` 같은 플래그 변수, `CGO_*_ALLOW`·`CGO_*_DISALLOW`, `PKG_CONFIG_PATH`는 넘기지 않는다. 나머지 환경은 위 표와 같다.
5. **기록.** inventory와 처리 파일은 cgo go list의 것이다. 제약은 `cgo_disabled` 대신 `cgo_enabled`이고 Staticcheck의 `target.properties.cgo_enabled`는 `"1"`이다.
6. **위치.** cgo가 만든 Go 파일의 `//line`이 원본 줄을 가리키므로 진단은 저장소 파일의 줄이다. 캐시를 가리키는 진단은 스냅샷 밖 위치다. Staticcheck는 cgo 파일의 U1000을 보고하지 않는다. 그 파일이 있으면 제약 `unused_not_reported_in_cgo_files`가 남는다.

**실행되는 것.** go 명령은 빌드에 드는 cgo 패키지(저장소, 의존 모듈, `runtime/cgo`)마다 cgo 도구를 실행한다. cgo 도구는 C 컴파일러로 전처리하고 형식을 알아보려고 컴파일한다. go 명령은 그 패키지의 C·어셈블리 파일을 컴파일하고 `_cgo_.o`를 시험 link한다. `#cgo pkg-config:`가 있으면 pkg-config를 실행한다. 만든 것은 실행하지 않는다.

- go 명령은 `#cgo` 플래그와 pkg-config 출력을 허용 목록으로 거른다. `-fplugin`, `-B`, `-specs`, `@파일`, `-wrapper`, linker `--plugin`·`-T`, 출력 위치를 바꾸는 `-o`·`-M*`·`-save-temps`는 막힌다.
- `-I/절대/경로`와 `#include "/절대/경로"`는 막지 않는다. 컴파일러는 서비스 계정이 읽을 수 있는 호스트 파일을 읽고, 오류 메시지가 그 줄을 인용할 수 있다. 그래서 저장소 코드 실행 허가가 있을 때만 시도한다.
- 저장소가 정한 프로그램을 실행하지 않으므로 `pack.Task.RepositoryCode` 선언과 관계없고, 작업은 [동시 실행 등급](../ANALYZERS.md#동시-실행-등급)이 그대로다. 쓰는 곳은 task temp와 Go 빌드 캐시다.

**한계.**

- 타입 오류가 아닌 첫 실패에는 시도하지 않는다. 모든 파일이 `import "C"`인 저장소 패키지를 다른 패키지가 import하면 첫 go vet이 `vet_failed`다.
- 시험 파일이 직접 `import "C"`하면 go 명령이 두 문맥 모두에서 거부한다.
- Go 빌드 캐시는 패키지 디렉터리 밖 헤더의 변경을 모른다. 저장소 패키지는 attempt마다 작업 사본 경로가 달라 다시 컴파일하지만, 모듈 캐시 안 패키지는 시스템 라이브러리를 올려도 프로젝트 캐시가 남은 동안 옛 형식을 쓸 수 있다.
- 첫 C 컴파일은 오래 걸린다. SQLite 소스를 포함한 프로젝트의 cgo 컴파일 확인은 53초가 걸린다.
- 새 제약은 입력이 같은 예약 실행의 생략 기준이 되지 않는다. 헤더와 pkg-config 파일을 입력 key에 넣을 수 없기 때문이다.
- 기존 테스트의 `go test`는 cgo를 켜지 않는다.

## Go 내부 패키지 의존 관계

go vet 작업이 남긴 `go list -e` 목록을 사용한다.

- 워커는 목록에 포함된 Go 파일을 고정 스냅샷에서 읽고 manifest 해시를 대조한 뒤 표준 Go 파서로 import 선언을 읽는다.
- 각 연결은 모듈 안의 확인된 두 패키지와 import가 나온 파일·실제 줄·해시로 구성한다.
- 운영 소스와 내부·외부 테스트 import를 나눈다. 테스트 열은 그 패키지를 import한 테스트의 소유 패키지를 센다. 테스트 실행 결과나 런타임 커버리지를 뜻하지 않는다.

- 같은 모듈의 목록과 물리 디렉터리를 대조한다. 중첩 모듈은 따로 처리하며 목록 밖 내부 패키지는 확인하지 못한 대상으로 센다.
- 선택 범위의 Go 파일 중 완전한 도구 목록에 이름이 없는 파일은 따로 센다. 빌드 구성에서 제외됐다고 목록에 나온 파일, 읽기·파싱 실패와 구별한다. 패키지 전체가 빌드 조건에 걸리면 이런 파일이 생길 수 있다. 목록 출력이 불완전하면 이 수를 표시하지 않는다.
- Go 도구가 사용하는 빌드 구성(`CGO_ENABLED=0`, `GOWORK=off`, 도구 기본 태그)에서 선택한 파일만 읽는다.
- 경로 선택은 작업 계획에 잡힌 Go 패키지에 한정한다. 선택 파일을 포함한 패키지의 다른 활성 파일도 포함될 수 있다. 파일 읽기가 모두 성공해도 선택 범위의 그래프는 부분 결과다.
- 목록이 불완전한 구성으로 저장소 전체의 순환 여부를 판정하지 않는다.

- 표에서 어떤 패키지와 테스트가 이 코드를 import하는지 확인한다.
- 운영 코드의 순환을 관찰하면 연결 하나마다 import 증거를 표시한다.
- 순환이 여럿 있더라도 한 경로를 표시한다.
- 간접 소비자는 확인한 두 연결의 예 한 개를 보여 준다.
- 변경과 테스트 범위를 고를 때 참고할 정보이며 이 결과로 발견 수나 결론을 바꾸지 않는다.
- Go 목록을 확보하지 못한 작업은 그래프를 만들지 않는다.
- 한 모듈에서 최대 패키지 1,024개·파일 12,000개·연결 12,000개를 기록한다.
- 한 파일은 최대 1 MiB, 읽기는 64 MiB까지다.
- 보고서에 붙이는 그래프 산출물의 합은 4 MiB까지다.
- [그래프 산출물 스키마](../../schemas/go-package-graph.schema.json)와 [실제 도구를 거친 합성 예시](../../examples/go-package-graph.json)를 참조한다.
