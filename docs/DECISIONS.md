# 결정 기록

확정된 제품 결정(D), 설계 기본안과 구현 결정(A), 아직 확인할 환경 정보, 결정을 바꾸는 절차를 모은다. ID는 바꾸지 않는다. 각 결정은 영향 받는 요구 ID([요구사항](REQUIREMENTS.md))와 수용 시험 ID([시험](TESTING.md))를 적는다.

날짜: A11~A13의 2026-11-17은 원래 결정 기록의 날짜다. A14 이후의 날짜는 결정을 처음 기록한 커밋의 날짜(기록일, 커밋 기준)다.

## 제품 결정

| ID | 결정 | 이유/결과 |
|---|---|---|
| D01 | 이름 CODEYE | 사용자 선택. 이름 탐색을 다시 열지 않음 |
| D02 | 독립 분석·검토·보고서 | 기존 CI 연결/수집은 범위 밖 |
| D03 | Native 기본, Container 선택 | 개인 PC·폐쇄망에서 컨테이너 없이 사용 |
| D04 | 소스·문서 자동 파악 | 설명·첨부를 강제하지 않아 레거시도 사용 |
| D05 | 초기 CVE 제외 | 패키지 선언은 환경 파악에만 사용 |
| D06 | 단일 머신→여러 노드 | 초기부터 API agent·lease·capacity 계약 |
| D07 | 최소/최대 자동 증감 | 단순 병렬 개수 설정만으로 대체하지 않음 |
| D08 | Git 브랜치 최신/로컬 복사 | 분석 입력 고정, 재시도와 새로 분석 구분 |
| D09 | 플랫폼 SSH 없음 | 운영자가 서비스를 띄우고 API로 연결 |
| D10 | 허용된 OpenCode 우선 | 허용되지 않은 직접 API나 외부 모델로 우회 금지 |
| D11 | 별도 벤치마킹 문서 없음 | 조사 결과는 CODEYE 요구·설계·계약에 통합 |
| D12 | 모델 작업마다 별도 지침과 입출력 계약을 둔다 | 환경·문서의 사실 수집, 코드 후보 조사, 도구 관찰 해석과 반증을 각각 평가할 수 있게 한다. [모델 검토](REVIEW.md) |
| D13 | 프로젝트마다 실행 단계를 시각적으로 표시한다 | 목록에서 현재 작업을 구분하고 상세에서 미실행·실패·재시도를 설명한다. [보고서와 화면](REPORT.md) |

## 설계 기본안

| ID | 선택 | 대안과 조정 조건 |
|---|---|---|
| A01 | Go control/agent/worker | OS 프로세스 제어와 API 계약 공유. 환경 검증에서 큰 제약이 나오면 재검토 |
| A02 | React·TS 정적 UI | 복잡한 보고서·상태 탐색 요구. Node 서버는 운영 필수 아님 |
| A03 | PostgreSQL 단일 backend | 개인 설치 비용을 감수하고 분산 상태의 일관성 확보. 이중 DB 구현은 초기 제외 |
| A04 | 한 attempt는 한 node | 복구·workspace 일관성 단순화. 여러 run 분산만 우선 |
| A05 | local artifact store+API | NFS가 없어도 노드 확장. 대형 운영에서 object store 추가 |
| A06 | 벡터 DB 비필수 | 심볼·경로·문서 검색으로 시작, 실제 컨텍스트 품질 부족을 측정한 뒤 확장 |
| A07 | 검토 역할 분리 | 후보와 반증을 분리하되 다중 모델 필수화 안 함 |
| A08 | 단일 점수 미제공 | 발견·근거·분석 공백을 지표로 제공 |
| A09 | 기본 report JSON/MD/HTML | 고정된 JSON 본문을 PostgreSQL에 저장하고 동일 revision에서 Markdown·HTML을 렌더링한다. 코드 제외가 기본이며 열람 권한을 요청마다 확인한다. [보고서와 화면](REPORT.md) |
| A10 | OS능력 기반 자원 enforcement | hard limit와 admission을 구분, 컨테이너 요구로 우회하지 않음 |

이 기본안은 구현 시 합리적 근거와 계약/테스트 수정으로 변경할 수 있다. 사용자가 확정한 제품 요구를 기술 편의 때문에 바꾸지 않는다.

## 기반·진단·개발 저장소

**A11 — 첫 실행 기반의 경계.** (2026-11-17) REQ-004/026/030, NFR-001/006에 대해 버전·접근·인증 query의 실측과 미검증 능력을 분리한다. 실행 기반의 첫 구성은 doctor와 로컬 진단 파일 뷰어이며, 저장 계층과 인증 API 없이 동작하는 임시 in-memory run API를 두지 않는다. `start`를 정적 데모 서버 의미로 쓰지 않는다(지금의 `start`는 개인 모드 supervisor다, A32). 진단 schema·예시·validator와 TC-36~39가 이 경계를 고정한다. 상세 근거는 [운영](OPERATIONS.md)을 따른다.

**A12 — 모델 사용량과 선택.** (2026-11-17) 개인 PC의 OpenCode 무료 모델 한도를 보존하도록 doctor는 모델을 호출하지 않는다. 실요청 확인은 명시적인 `codeye model probe`로만 한다. 기본 OpenCode 방향(D10)을 유지한다. Codex/Claude Code는 향후 명시적 선택 어댑터 후보이며 workspace·권한·구조화 출력·취소 계약을 별도로 검증해야 한다. 동일 연결 방식이나 무료 한도를 가정하지 않고 자동 fallback을 추가하지 않는다.

**A13 — 개발 저장소의 CI 범위.** (2026-11-17) PR 검증 요청에 따라 CODEYE 자체의 단위·DB 통합·웹·계약 테스트를 GitHub Actions에서 실행한다. D02/REQ-032의 비목표는 분석 대상의 기존 CI 연결·수집·워크플로 생성 기능이며, 제품 자체를 개발하는 저장소의 자동 테스트를 금지한다는 뜻이 아니다. 제품 기능·분석 프로필·완료율 분모는 변경하지 않는다. CI는 모델 credential·모델 호출·배포 없이 read-only 저장소 권한으로 실행한다. Windows runner 단위 시험은 Windows 11의 NativeExecutor·DB·전체 플랫폼 수용 시험을 대체하지 않는다. 실행 범위는 [시험](TESTING.md)에 있다.

## 저장과 API

**A14 — 저장 불변조건.** (기록 2026-11-18) pgx/v5 5.13.0과 내장 SQL migration을 사용한다. migration은 명시적 `codeye migrate`로만 실행하고 checksum·동시 적용·rollback을 검증한다(개인 모드의 관리형 PostgreSQL은 `up`·`start`가 사본을 쓴 뒤 적용한다, A38). attempt는 leased/recovery_required/released, cleanup은 pending/uncertain/confirmed다. 만료/불확실 cleanup은 소유 슬롯을 유지하며 확인 후 failed로 정리한다. 명시적 failed/cancelled 재시도는 보관 snapshot과 확인된 cleanup만 허용한다. 동일 완료 receipt 재전송은 새 결과를 게시하지 않는다. event sequence와 entity version을 구분하고 task_executions로 재시도 전 이력을 보존한다. 성공 보고서 게시 게이트(A09)와 자원 admission(A18)은 이 저장 계층 위에 있다. 오류·호환·migration 세부는 [아키텍처](ARCHITECTURE.md)를 따른다.

**A15 — 개인 모드 인증.** (기록 2026-11-18) loopback 전용 `codeye serve`를 제공한다. controller+agent를 함께 띄우는 `start`는 별도 supervisor 명령이다(A32에서 구현). CLI에서 발급하는 일회용 launch link는 0600 파일에 저장하며 DB에는 token hash만 보관한다(`codeye up`·`open`은 터미널에 출력한다, A38). 세션 cookie·same-origin Host/Origin·CSRF를 강제하고 비구성원은 404로 존재를 숨긴다. migration 0002는 forward migration이며 배포/doctor에서 자동 적용하지 않는다. source 접근은 declared_unverified이고 worker 연결 전 queued를 성공으로 바꾸지 않는다. 브라우저 CSP 호환을 위해 JSON validator는 빌드 시 생성한다. [API](API.md)를 따른다.

## 소스와 실행

**A16 — 소스 보존 경계.** (기록 2026-11-18) source root는 열린 디렉터리 핸들에서 하위 경로를 해석하고 플랫폼 data root는 승인 source root 전체의 밖에 둔다. Git은 승인 HTTPS 또는 명시적 local root에서 plumbing 명령으로만 객체를 읽는다. 스냅샷 입력 digest는 `manifest.json` 전체 bytes의 hash로 정한다.

- 근거:
  - 경로 검증은 친절한 오류용일 뿐이어서 실제 열기를 같은 핸들 안에서 다시 한다. 검증 뒤의 symlink 교체도 root 밖으로 나가지 못한다.
  - digest가 limitations·시각·branch까지 묶으므로 보존한 스냅샷의 재시도는 원본을 다시 확보하지 않고 같은 digest를 유지한다.
- 한계:
  - fetch 용량 감시는 polling 기반 soft limit이다. timeout·취소·용량 중지는 정리 완료를 확정하지 않고 `recovery_required`로 격리한다.
  - 노드별 private Git credential·CA profile과 스냅샷의 노드 간 이동은 구현하지 않았다.
- 자세한 동작: [아키텍처](ARCHITECTURE.md#소스-확보와-스냅샷)

**A17 — 종료 관측과 실행 경계.** (기록 2026-11-18) NativeExecutor는 argv·cwd·env로 실행하고, 실행 결과(outcome)와 정리(cleanup) 결과를 따로 기록한다. 정리를 확인하지 못하면 `uncertain`으로 남긴다.

- 근거:
  - Linux는 leader PID를 reap하기 전까지 유지해 group 신호의 PID 재사용 위험을 줄인다. `/proc` 관측이 실패해도 알려진 group은 종료하되 정리는 `uncertain`이다.
  - Windows는 suspended로 만들고 Job에 연결한 뒤 resume하므로 Job 밖에서 자식이 생기지 않는다.
  - `OnStarted`는 제한시간이 적용되는 사후 알림이다. callback 실패가 이미 실행된 코드의 부재를 뜻하지 않으므로 워커는 job을 넘기기 전에 journal에 적는다.
- 한계:
  - 경로 검증과 env 제거는 OS sandbox가 아니다. CPU·메모리 한도는 advisory다.
- 자세한 동작: [실행](EXECUTION.md#native-실행기)

**A89 — 한 attempt 안의 읽기 전용 분석기는 분석기 슬롯 안에서 함께 실행하고, 그 밖의 task는 계획 위치에서 혼자 실행한다.** (기록 2026-12-02) REQ-018, NFR-009와 TC-440~443에 대해 분석기 서술의 `Slots`가 1 이상인 task만 계획에서 이어진 구간 안에서 함께 실행하고, 구간 뒤에 작업 사본을 한 번 되돌린다.

- 근거:
  - run 시간은 task 시간의 합이고, 정적 분석 task가 대부분이며 그중 Go 셋(go vet, Staticcheck, errcheck)이 약 6할이다. 노드·워커 사이의 병렬은 이미 있어 바꾸지 않는다.
  - 결과가 순차 실행과 같다. task마다 기록·산출물·상태·사유를 따로 남기고 보고서는 계획 순서와 ID로 정렬하므로 완료 순서가 들어가지 않는다. 함께 실행해서 생기는 설명되지 않는 차이가 있는 분석기는 `Slots` 0이다.
  - 구간 안에서 task마다 되돌리면 형제가 읽는 파일을 지우거나 다시 쓸 수 있고 한계가 먼저 끝난 task에 붙는다. 그래서 구간이 끝난 뒤 한 번 되돌린다.
  - 기본 슬롯 수는 CPU ÷ 워커 수를 1~4로 자른 값이라 워커가 모두 바빠도 슬롯 합이 CPU 수를 넘지 않는다. CPU 수는 컨테이너 할당량을 따르는 Go의 `GOMAXPROCS`다. 값은 에이전트 설정이고 프로세스 전역 상태가 아니다.
- 대안:
  - 쓰는 task를 구간 끝으로 옮기는 안은 버렸다. 되돌리기가 남기는 데이터 디렉터리로 뒤 task가 보는 사본이 달라질 수 있어 순차 실행과 같다고 보장하지 못한다.
  - Rust 셋(저장소 코드를 실행하고 `Cargo.lock`을 사본에 둔다)과 Opengrep(규칙별 제한시간에 걸린 규칙을 조용히 버려 CPU 경쟁이 발견을 바꾼다)은 `Slots` 0으로 두었다.
  - 메모리 무게, cgroup으로 거는 OS 한도, 노드 전체 슬롯 semaphore는 만들지 않았다.
- 한계:
  - 이득은 구간 안의 가장 긴 task(이 표본에서는 Staticcheck)와 슬롯 수에 묶인다. 메모리는 세지 않는다.
  - 제한시간은 벽시계이므로 함께 도는 도구 때문에 제한에 걸릴 수 있고, 그때는 숨지 않고 `timed_out`이다.
  - 등급이 틀려 작업 사본이 바뀌면 구간의 모든 task에 한계가 붙고 어느 task인지는 가리지 못한다.
  - Go 셋의 중복 타입 검사는 이 결정이 아니라 A105의 Go 빌드 캐시가 줄인다.
- 자세한 동작: [실행](EXECUTION.md#분석기-동시-실행), 등급 표는 [분석기](ANALYZERS.md#동시-실행-등급)

**A97 — 소스·도구·설정이 직전 분석과 같은 예약 실행은 분석하지 않고 `skipped`로 끝낸다.** (기록 2026-12-03) REQ-044와 TC-490~497에 대해 비교 키(`inputs_digest`)가 같고 기준 run이 믿을 만하면 분석하지 않고, 기준 run을 가리키는 새 종료 상태 `skipped`로 끝낸다. 수동 실행·다시 시도·PR·webhook 실행은 생략하지 않는다.

- 근거:
  - 같은 입력의 분석은 같은 정적 분석 결과를 다시 만들고 모델 검토 비용만 더 쓴다. 그래서 서비스 설정 `schedule_skip_unchanged`의 기본은 켬이다.
  - 소스 내용 digest는 스냅샷 manifest의 digest가 아니라 요청·고정 시각을 뺀 canonical JSON의 digest다. manifest digest는 시각을 담아 확보마다 다르다.
  - 키는 기록된 구조화 사실의 SHA-256이다. 사람의 판정은 넣지 않는다. 판정은 보고서를 다시 만들지 않고 현재 판정으로 적용되므로, 넣으면 판정 하나가 다음 예약 실행 전체를 다시 돌린다.
  - 결정은 워커가 소스를 확보한 뒤 controller가 run 잠금과 lease fencing 아래 한 번 정하고 attempt 행에 저장한다. 재전송과 controller 재시작 뒤에도 같은 결정이므로 같은 occurrence가 두 번 실행되거나 두 번 생략되지 않는다. occurrence 상태에 새 값을 넣지 않은 것은 occurrence가 결정 뒤 불변이고 run이 이미 있기 때문이다.
  - 기준은 같은 예약이 만든 앞선 run 중 생략되지 않은 가장 최근 run 하나이고, 허용 목록에 이름이 있는 사유만 다시 나온다고 본다(기본 거부). 덜 생략하는 어긋남은 분석을 한 번 더 할 뿐이지만 잘못된 생략은 오래된 결과를 이 입력의 결과로 보인다.
  - 최대 나이(`schedule_skip_max_age_hours`, 기본 168시간)는 키에 들어가지 않는 바깥 입력(원격 의존성 저장소, 공급자 쪽 모델)이 바뀌었을 수 있는 기간을 한정한다.
  - 분석한 run도 생략하지 않은 이유의 코드(`inputs_reason`)를 남긴다. 이 기록이 없으면 예약이 왜 계속 분석하는지 알 수 없다.
- 대안:
  - 사유 이름 규칙(`_unavailable`·`_unreachable`로 끝나지 않는 `unsupported`·`skipped_policy` 사유는 다시 나온다고 봄)은 시간 초과·예산·상한 같은 일시적 사유를 이름만으로 거르지 못해 버렸다.
  - 내려받기 캐시의 내용은 키에 넣지 않고 경로만 넣는다. 캐시에 없던 것은 반복되지 않는 빈칸으로 끝나 기준이 되지 않는다.
  - 끄려면(같은 입력의 모델 검토를 매번 받고 싶을 때) 예약의 `skip_unchanged: false`나 서비스 설정으로 끈다.
- 한계:
  - 실행 파일을 같은 크기·같은 수정 시각으로 바꾸면 알아차리지 못한다(도구 버전은 시작 때 확인한 값이다).
  - 도구 경로·수정 시각이 키에 있어 다른 노드에 배정된 연이은 실행은 보통 생략하지 않는다.
  - `dependency_unavailable`은 실패 task로 끝나므로 의존성 받기 없이 분석해 이 사유가 나오는 프로젝트는 생략되지 않는다(Go는 A112가 닫는다).
  - 키에 없는 바깥 입력은 최대 나이로만 한정한다. 모델 검토는 같은 입력에서도 결과가 달라질 수 있고, 생략은 그 차이를 다시 뽑지 않겠다는 선택이다.
  - hello·job·모델 설정에 새 필드가 생기면 키에 넣을지 뺄지 정해야 시험이 통과한다.
  - 이전 클라이언트가 모르는 종료 상태 값이 하나 늘었다.
  - Go 빌드 캐시는 키에 넣지 않는다(A105).
- 자세한 동작: [실행](EXECUTION.md#입력이-같은-예약-실행의-생략)

**A112 — 의존성을 받지 않는 노드에서 Go 모듈 캐시에 없는 모듈은 노드의 성질로 보고 `unsupported`(`go_modules_not_cached`)로 끝내며, 그 판단의 근거인 프로젝트 몫의 캐시 상태를 분석 환경 digest에 넣는다.** (기록 2026-12-04) REQ-044, REQ-014와 TC-731·732에 대해 A97의 한계 "`dependency_unavailable`은 실패 task로 끝나므로 생략되지 않는다"를 Go에 한해 닫는다.

- 근거:
  - go vet·Staticcheck·errcheck는 `GOPROXY=off`·`-mod=readonly`·`GOSUMDB=off`로 실행하므로 읽는 모듈 버전은 `go.sum`이 가리키는 것뿐이다. 받기를 끈 노드의 결과는 소스, 도구 체인, `go.sum`이 가리키는 버전의 캐시 유무로 정해진다. 앞의 둘은 이미 키에 있고 셋째를 오프라인 모듈 사실로 더한다.
  - 캐시 전체가 아니라 프로젝트가 가리키는 모듈의 사실만 넣는다. 자동으로 찾은 캐시는 사용자의 실제 `GOMODCACHE`라서 전체를 넣으면 다른 프로젝트의 `go get` 하나가 모든 프로젝트의 생략을 막는다.
  - 미지원으로 바꾸는 조건은 기록된 사실과 go의 오류 출력이 함께 설명할 때만이다. 둘 중 하나만 보면 같은 이름이 다음 실행에서 캐시에 생겼는지 모르거나, 사실이 놓친 원인의 실패를 미지원으로 바꾼다.
  - 받기를 켠 job의 모듈 없음, 시간 초과, 비정상 종료, 설명되지 않는 모듈 오류는 그대로 `failed`이고 `internal/skipbasis`는 `dependency_unavailable`을 계속 거부한다. 새 사유 `go_modules_not_cached`만 허용 목록(`offline_modules`)에 넣었다.
- 대안:
  - 사유는 그대로 두고 상태만 `unsupported`로 바꾸는 안은 받기를 켠 실패와 같은 코드를 쓰게 되어 허용 목록이 둘을 가리지 못해 버렸다.
  - 노드의 모듈 캐시 전체 목록을 키에 넣는 안은 위 이유로 버렸다.
  - 다른 언어(cargo의 오프라인 crate 없음, tsc·type-aware ESLint의 `node_modules` 없음)는 이 결정에 넣지 않았다. 판정 코드가 분석기마다 따로라서 Go와 함께 바꾸지 않았다. 남은 일은 [로드맵](ROADMAP.md)에 있다.
- 한계:
  - 캐시 파일의 내용은 첫 byte를 읽을 수 있는지 말고는 보지 않는다. 같은 이름으로 손상된 파일은 `verifying module` 실패나 이름 없는 오류가 되어 기준이 되지 않는다.
  - 사실은 쓸 수 있는 파일의 존재만 담으므로 크기·내용이 같은 채 바뀐 캐시는 알아차리지 못하고, 최대 나이가 이를 한정한다.
  - 기존 테스트 실행(`with-tests`)의 Go 테스트는 이 판단을 하지 않는다.
- 자세한 동작: [분석기](ANALYZERS.md#받기를-끈-노드의-없는-모듈), 키의 구성은 [실행](EXECUTION.md#입력이-같은-예약-실행의-생략)

**A114 — 저장소 설정 파일 `.codeye.yml`은 그 프로젝트의 분석을 좁히기만 하고, 효과는 모두 구조화 데이터로 보고서에 남으며, PR 실행은 base의 설정을 쓴다.** (기록 2026-12-04) REQ-051과 TC-760~781에 대해 저장소 루트의 `.codeye.yml` 하나가 `exclude`·`include`·`disable_rules`로 분석을 좁히게 한다. [아키텍처](ARCHITECTURE.md#기본-제외-정책)가 설계 계약으로 남긴 "생성 헤더·vendored code 같은 예외를 사용자가 추가하는 기능"의 답이다.

- 근거:
  - 키는 넷(`version`·`exclude`·`include`·`disable_rules`)뿐이다. 도구·명령·모델·예산·네트워크·비밀정보 분석처럼 플랫폼 권한이나 실행되는 것을 바꾸는 키는 두지 않았다. 심각도 바꾸기와 경로별 규칙은 발견을 숨기지 않고 다르게 보이게 하는 기능이라 효과를 수로 말하기 어려워 뺐다.
  - 제외와 끄기는 입력이 아니라 분류다. 파일은 작업 사본에 그대로 있으므로 `build.rs`를 숨기면 저장소 코드 실행 선언이 빠지고 `vendor/`를 숨기면 받을 필요 없던 의존성을 받는 등, 좁히는 파일이 실행을 넓힐 수 있다. 그래서 도구는 같은 입력으로 돌고 보고서 생성기가 출력 쪽에서 거른다.
  - 제외한 파일은 "분석하고 깨끗함"이 아니라 "분석하지 않음"이다. 수는 생성기가 스냅샷 manifest와 관찰에서 다시 세고, 기록이 어긋나면 result manifest를 `repository_settings_mismatch`로 거절한다.
  - 비밀정보 분석은 설정 밖이다. 끌 수 없고 제외 경로도 검사하며, 비밀정보로 모델 입력에서 뺀 파일은 그대로 빠진다.
  - PR 실행은 head가 아니라 base 커밋의 파일을 쓴다. base는 지금 대상 브랜치가 받아들인 설정이고, merge base를 찾지 못해도(A109의 `merge_base_not_found`) 읽을 수 있다.
  - 순서는 프로젝트 스위치(`analysis.ignore_repository_settings`) → run 요청 범위 → 파일이다. 파일은 스위치와 요청을 넓히지 못한다.
  - 설정이 적용되지 않으면 모델 요청은 설정이 없을 때와 바이트까지 같다. 검토 지침(`prompts/review/`)은 바꾸지 않았고 모델에게 제외 사실을 말하지 않는다.
- 대안:
  - head의 파일을 쓰는 안은 PR이 자기 변경 파일을 제외해 검토를 피할 수 있어 버렸다.
  - 제외 파일을 manifest에서 지워 넘기는 안은 위 이유(실행을 넓힘)로 버렸다.
  - `gopkg.in/yaml.v3`는 alias 확장·tag·merge key를 끄는 설정이 없어 같은 거절 규칙을 다시 짜야 하고 의존성이 하나 늘어, 쓰는 문법만 직접 해석한다.
  - 비용 한도 없는 glob은 사용자 저장소가 controller CPU를 몇 분씩 쓰게 할 수 있어 버렸다.
  - 모든 run의 result manifest에 늘 기록을 싣는 안은 이전 controller가 그 manifest를 거절하게 해 버렸다. controller가 알리는 표지(`job.repository_settings`)가 있을 때만 워커가 읽고 기록한다.
- 한계:
  - `exclude`는 도구 실행 시간을 줄이지 않는다. 기존 테스트는 `exclude`의 영향을 받지 않는다. 문서 탐색의 목록은 제외 문서도 담고(모델에는 보내지 않는다), PR의 변경 지도는 제외 파일의 경로와 줄 수를 담는다(지운 줄은 보내지 않는다).
  - 제외 파일은 검토의 초점 파일이 되지 않아 보통 보류 이유도 남지 않는다. 지운 줄 검사에 이르면 이유는 `repository_settings`다.
  - PR이 지운 줄의 merge base 비밀정보 검사(A116)는 설정을 보지 않는다. 노드는 기준 커밋의 설정을 그 검사보다 먼저 읽는다.
  - 도구별 처리 파일 수(`coverage.tools[].processed_files`)는 도구가 읽은 대로 제외 파일을 세고 머리 수 `tool_processed_files`만 뺀다. 분석기가 처리 경로를 남기지 않으면 그 수는 미상이다.
  - 규칙 ID가 실제 도구에 있는지는 확인하지 않는다(숨긴 수 0으로 보인다).
  - 단서 후속 조사의 닫힌 세계는 제외 파일을 세계 밖으로 본다. 제외 파일만 부르는 호출이 있으면 "다른 호출 없음"이 틀릴 수 있다. 보고서의 모델 검토 범위 수는 검토 보기에서 센다.
  - 지원하지 않는 YAML 문법은 파일 전체를 거절한다.
  - 보고서 생성기 34는 모든 리비전에 `repository_settings` 절을 쓰므로 되돌린 실행 파일은 그 리비전을 열지 못한다(다시 올리면 열린다). 스위치를 저장한 프로젝트는 되돌리기 전에 스위치를 끄고 다시 저장한다([운영](OPERATIONS.md)).
- 자세한 동작: [실행](EXECUTION.md#저장소-설정-파일-해석과-적용), 보고서의 기록과 비교는 [보고서](REPORT.md#저장소-설정), 사용자 안내는 [사용 안내서](GUIDE.md#저장소-설정-파일codeyeyml)

## 노드 프로토콜

**A18 — 노드 프로토콜 계약과 migration 0003.** (기록 2026-11-18) REQ-018/019/022/035, NFR-002/003/006, TC-21에 대해 노드 HTTP를 다음으로 확정한다.

1. capacity는 bytes 단위(`memory_available_bytes`/`disk_available_bytes`), 명령 cursor는 노드별 단조 `sequence`(`last_command_sequence`)이며 command_id로 중복 제거한다.
2. claim 응답은 `{lease, job}`이고 lease에 claim 직후 `run_version`을 넣는다. complete·이벤트는 body의 `worker_id`와 인증 노드로 소유자를 대조한다.
3. 별도 snapshot 경로와 3단계 artifact upload 대신 `snapshot_fixed` 이벤트와 attempt 범위 단일 PUT을 쓴다. manifest bytes를 먼저 artifact로 올리고 그 hash가 snapshot digest와 같아야 한다.
4. 노드 경로는 Bearer만 받고 Origin이 있으면 거부한다. 다른 노드의 attempt는 404, 소유권·epoch·만료 불일치는 409 `STALE_ATTEMPT`다.
5. 자원 회계에서 CPU는 정책 예산(활성 예약 전체 차감)이다. 메모리·disk는 관측 여유에서 마지막 heartbeat 이후 예약만 뺀다.
6. 대기 사유와 프로젝트의 `execution_unavailable`은 저장 데이터에서 계산한다.

대안으로 OpenAPI 초안의 MB 단위·command ID cursor·lease 단독 응답을 검토했다. 단위 혼동, cursor 순서 보장 불가, job 재조회 왕복 때문에 채택하지 않았다. migration 0003은 forward 전용이다. migration 0002 시점의 run 본문은 digest가 정확히 일치하는 scope=full 세 형태만 복원하고, 그 시점의 Git snapshot(digest=commit)은 수정하지 않고 재시도 불가로 둔다. 비용은 claim 직렬화(전역 limits 행 잠금)이며 단일 controller 규모에서 허용한다. 상세 계약은 [API](API.md)와 [실행](EXECUTION.md)을 따른다.

## 한 머신의 서비스 운영

**A32 — 개인 패키징과 운영.** (기록 2026-11-19) REQ-018/021/022, NFR-003/006/007과 TC-124~127, TC-32에 대해 다음을 확정한다.

1. **프로세스 관리.** `codeye start`가 controller와 로컬 에이전트를 setsid로 띄우고 pid와 프로세스 시작 시각을 0600 기록에 남긴다. 신호는 pidfd를 연 뒤 시작 시각이 같을 때만 보낸다. pid가 재사용된 다른 프로세스에 신호가 가지 않게 하기 위해서다. pidfd가 없는 커널에서는 신호를 보내지 않고 `recovery_required`로 남긴다. 강제 종료는 하지 않는다. systemd·Windows Service 등록은 OS마다 달라 하지 않았다. Windows는 빌드되며 명시적 미지원 오류를 낸다.
2. **데이터베이스.** 운영자가 준비한 PostgreSQL(`CODEYE_DATABASE_URL`)만 구현했다. 관리형 모드를 넣으면 initdb·포트·버전 업그레이드·데이터 디렉터리 백업 책임이 CODEYE로 넘어온다. 그래서 설정에 이름만 두고 거부한다. start는 migration을 하지 않는다. schema 변경은 운영자가 백업한 뒤 `codeye migrate`로만 한다. (A38에서 관리형 모드를 구현해 기본으로 바꿨다. external 모드는 이 규칙 그대로다.)
3. **정지.** drain(SIGUSR1) → 시간 초과 때 취소(SIGTERM) → 에이전트 journal로 정리 판정 → controller 정지 순서다. 에이전트가 끝나지 않으면 controller를 남긴다. 그래야 정리 보고를 계속 받을 수 있다. 취소된 run은 에이전트 종료의 기존 의미대로 `failed`(`agent_shutdown`)다. 자동으로 다시 대기열에 넣지 않았다. 그 판단은 재시도가 이전 attempt 결과를 덮지 않는 규칙(REQ-035)과 함께 정해야 한다.
4. **저장 상한.** 적용은 claim 트랜잭션 한 지점이다. 노드 영역은 controller가 노드 파일시스템을 볼 수 없어서 에이전트가 재고 heartbeat로 보고한다. artifacts는 controller 저장소의 원천인 DB에서 sha256마다 한 번 센 크기 합으로 정한다. 자동 삭제는 하지 않는다. 참조·pin·보존 규칙 없이 지우면 근거를 잃기 때문이다. 정리 정책은 후속이다.
5. **백업 일관성.** export한 DB snapshot 하나에서 dump와 확정 산출물 목록을 함께 얻는다. 산출물은 내용 주소이고 확정 뒤 바뀌지 않는다. 그래서 복사 시점이 달라도 hash로 같은 바이트임을 확인할 수 있다. DB 잠금이나 정지 강제는 개인 사용 중 백업을 막아 채택하지 않았다. 다만 정지 뒤 백업을 권장한다.
6. **복원.** 빈 DB, 빈 산출물 디렉터리, 새 `state_dir`에만 복원한다. 병합이나 덮어쓰기는 ID 충돌과 근거 혼합 위험이 있어 하지 않는다. 복원 직후 노드·세션·쓰지 않은 토큰을 무효로 하고 `leased` attempt를 `recovery_required`로 둔다. 예약은 유지한다. 철회된 노드의 `recovery_required` attempt를 운영자가 정리하는 명령은 아직 없다(열린 항목).
7. **진단.** doctor는 선택 필드 `operations`만 더한다. `schema_version`은 0.1 그대로이고 `--config` 없는 출력은 바뀌지 않는다.

[운영](OPERATIONS.md) · [사용 안내서](GUIDE.md)

**A38 — `codeye up`과 관리형 PostgreSQL 기본.** (기록 2026-11-19) REQ-001/004/015, NFR-003/006과 TC-170~175에 대해 다음을 확정한다. A32의 2와 A14·A15의 일부를 개인 모드에서 바꾼다.

1. **한 명령으로 시작.** 소유자가 아직 제품을 써 보지 못했고, 첫 보고서까지 사람이 하는 단계(PostgreSQL 준비·URL export·설정 작성·migrate·start·링크 파일 열기·root와 경로 입력)가 많았다. `codeye up [PATH]`이 설정 파일 생성, PostgreSQL, schema, controller·에이전트, 프로젝트 등록과 분석 요청, 로그인된 브라우저까지 한다. `start`·`stop`·`status`는 같은 핵심을 쓰고, 이미 실행 중인 프로세스는 그대로 쓴다. 에이전트 argv가 설정과 달라지면(새 root) drain으로 실행 중인 작업을 끝내게 한 뒤 다시 띄운다. drain 시간 안에 끝나지 않으면 취소하지 않고 다시 하라고 알린다. 실행 중인 분석을 버리지 않기 위해서다.
2. **관리형 PostgreSQL이 기본.** `database.mode`를 비우면 `managed`다. 설치된 프로그램(주 버전 14 이상)으로 `<state_dir>/postgres/data`에 cluster를 만들고 127.0.0.1의 빈 포트에서 scram-sha-256으로만 받는다. PostgreSQL을 내려받거나 시스템 서비스를 바꾸지 않는다. 명시한 프로그램 디렉터리가 조건을 채우지 않으면 다른 곳으로 넘어가지 않고 오류다. 사용자가 고른 경로를 조용히 바꾸지 않기 위해서다. 데이터 디렉터리와 주 버전이 다른 프로그램은 거부한다(pg_upgrade는 하지 않는다. 백업·복원이 길이다). external 모드는 이전과 같다. A32 2의 우려(초기화·포트·버전·백업 책임)는 위 규칙과 기존 백업·복원으로 다룬다.
3. **비밀번호는 상태 디렉터리에.** 생성 비밀번호를 `<state_dir>/postgres/password`(0600, 0700 디렉터리)에 둔다. "상태 디렉터리에 DB 인증정보를 두지 않는다"(A32)를 관리형 모드에서 바꾼다. 그 비밀번호는 이 상태 디렉터리의 cluster에만 쓰이고, 그 cluster의 데이터 파일이 이미 같은 디렉터리에 있어 파일을 읽을 수 있는 사람은 비밀번호 없이도 데이터를 읽는다. 비밀번호를 사람이 관리하게 하는 대안은 다시 수동 단계를 만든다. controller에는 환경변수로만 주고 설정·로그·출력에는 쓰지 않는다. `codeye` 사용자는 cluster superuser다(전용 cluster라 권한을 나누는 이득이 작다).
4. **schema 자동 적용.** 관리형 모드의 `up`·`start`는 이전 버전 schema에 migration을 적용한다. 데이터가 있으면 먼저 `pg_dump --format=custom` 사본을 백업 디렉터리에 쓰고, 사본이 실패하면 아무것도 바꾸지 않는다. 바이너리보다 새 schema와 불일치 schema는 거부한다. 사본은 같은 시점 백업 세트(A32 5)가 아니라 되돌림용 dump다. 백업 세트의 snapshot 쿼리가 이전 schema를 가정할 수 없기 때문이다. external 모드는 계속 `codeye migrate`만 schema를 바꾼다.
5. **`PG*` 변수 허용.** 관리형 모드는 셸의 `PG*` 변수와 `CODEYE_DATABASE_URL`을 프로세스에서 지우고 알린다. 저장 계층의 fail closed는 그대로라서 지운 뒤에야 연결한다. 셸 설정 때문에 시작하지 못하는 일을 없앤다.
6. **링크 출력과 7일 세션.** `up`·`open`은 일회용 로그인 링크(10분, 한 번)를 터미널에 출력하고 브라우저를 연다. 파일을 찾아 여는 단계를 없앴다. 토큰이 터미널 기록에 남지만 한 번 쓰면 무효이고 10분 뒤 만료된다. 링크 파일(`start`, `login-link`)은 그대로다. 개인 모드 controller(`serve --personal`)의 세션은 7일(저장 계층 상한)이다. 서버 모드는 12시간 그대로다.
7. **포트와 경로.** `listen`을 적지 않았으면 7331이 쓰일 때 7340까지 다음 빈 포트를 쓰고 controller 기록에 남긴다. 적은 주소는 바꾸지 않는다. `up PATH`는 PATH를 root로 설정 파일에 더하거나(폴더 이름 label) 이미 있는 root 아래 상대 경로로 쓴다. 상태·백업 디렉터리를 포함하는 폴더는 거부한다. 설정 파일은 `up`이 다루는 필드만 고치고 기본값을 쓰지 않는다. 다른 필드와 순서를 보존한다. 깊은 링크(`#project=…&run=…`)는 웹 앱이 canonical UUID인 두 키만 남긴다.
8. **도구와 모델의 자리.** `up`은 에이전트 argv를 만들기 전에 탐지된 도구를 적용하는 함수(`applyDetectedTools`)와 모델을 준비하는 함수(`prepareModel`)를 부른다. 지금 앞의 것은 설정에 없는 Go toolchain만 PATH에서 채우고, 뒤의 것은 `agent.model` 유무를 알린다. 설정이 항상 우선한다.

[운영](OPERATIONS.md#관리형-postgresql) · [사용 안내서](GUIDE.md#첫-시작)

**A40 — 경로·Git 주소 하나, 프로젝트별 분석 선택, 다시 시도.** (기록 2026-11-19) REQ-001/004/015/026, NFR-006과 TC-185~188에 대해 다음을 확정한다. A38 7, A39 4와 소스 확보의 data root 규칙을 개인 모드에서 바꾼다.

1. **입력은 하나.** `codeye up`과 첫 화면은 절대 경로나 공개 Git 주소 하나를 받는다. 화면의 입력란은 `/`로 시작하면 폴더, 그 밖에는 저장소 주소로 읽고(`https://`가 없으면 붙인다) `…/tree/BRANCH`의 브랜치를 쓴다. 등록 뒤 바로 run을 요청하고 그 실행 화면으로 간다. 진행 중인 run이 있으면 그것을 연다. 같은 폴더·저장소(대소문자, 끝의 `/`·`.git` 무시)는 같은 프로젝트다(`POST /projects`가 200). source root를 고르는 양식은 접어 둔다.
2. **홈이 기본 root.** 화면에서 경로를 받으려면 controller가 그 경로를 허가된 root에 대응시켜야 한다. 그래서 개인 모드는 홈 디렉터리를 설정에 쓰지 않는 root `home`으로 둔다. 다른 곳은 지금처럼 터미널의 `up`이 root로 더한다. 화면이 root를 만들게 하지 않은 것은 root 추가가 에이전트 재등록(drain)을 부르기 때문이다. 홈 root는 상태 디렉터리를 품으므로 (a) 설정 규칙을 "root가 `state_dir` 안이면 안 된다"로 줄이고, (b) 소스 확보의 data root 조건을 "승인된 root 전체 밖"에서 "확보하는 프로젝트 폴더 밖이고 그것을 품지 않음"으로, 실행기의 보호 경로를 root에서 프로젝트 폴더로 바꿨다. 대신 (c) 상태·백업 디렉터리를 품거나 그 안에 있는 프로젝트 폴더를 controller가 등록 때(어느 형식이든, symlink를 푼 뒤 `FOLDER_HOLDS_CODEYE_DATA`) 거절하고, 에이전트가 소스 확보 전에(`--protected-dir`, `source_holds_codeye_data`) 다시 거절한다. 등록을 우회한 프로젝트도 데이터 폴더를 읽지 못하게 하기 위해 두 곳에 둔다.
3. **기본 브랜치.** Git 브랜치는 선택이다. 비어 있으면 확보할 때마다 `git ls-remote --symref … HEAD`로 정하고 manifest의 `source_branch`에 남긴다. 등록 때 정해 저장하지 않은 것은 등록이 네트워크에 접근하지 않는 규칙(서버는 선언만 검사)을 지키고, 기본 브랜치가 바뀐 저장소를 따라가기 위해서다. 비교 기준은 프로젝트 소스 선언이 같으면 같다.
4. **공개 저장소만(그 뒤 A46에서 github.com token을 더했다).** credential을 보내지 않는다. 인증을 요구하는 응답(`could not read Username`, `Repository not found`, 401/403 등)은 `source_auth_required`, 연결 실패는 `source_unreachable`로 나눠 화면이 이유를 말하게 한다. GitHub는 없는 저장소와 비공개 저장소를 구별해 주지 않으므로 두 경우가 같은 사유다.
5. **프로젝트별 분석 선택.** `analysis = {send_source_to_model, run_build_scripts}`를 프로젝트 설정 JSON에 둔다(설정 revision이 이미 있으므로 migration이 없다). claim이 run의 고정된 revision에서 읽어 job에 싣고, `--project-analysis-policy`로 뜬 노드(개인 모드)는 로컬·Git 모두 그 선택만 따른다. A39 4의 "모든 로컬 root에 모델 허가"와 root의 `model_review`·`repository_code`를 대신한다. 서버 모드 노드는 바뀌지 않는다(운영자의 root별 허가). 기본값은 소스 종류로 정한다. 로컬 폴더는 둘 다 켬이다. 사용자 자신의 코드이고, 꺼 두면 Rust·C/C++의 기준 분석이 빠진 보고서가 먼저 나온다. Git 저장소는 모델 전송 켬, 빌드 스크립트 끔이다. 남의 저장소 코드를 사용자 권한으로 격리 없이 실행하는 일은 사용자가 그 저장소를 보고 고르게 한다. 모델 전송은 사용자가 키를 둔 공급자 하나로만 가므로 켠다. 빠진 분석은 보고서의 "더 나은 결과를 얻으려면"에서 "켜고 다시 시도"로 바로 바꾼다(`PUT /projects/{id}/analysis`, 새 revision과 `project.revised` 감사).
6. **다시 시도.** `POST /runs/{id}/retry`는 고정 입력을 노드가 갖고 있고 정리가 확인된 failed·cancelled run을 같은 run으로(기존 `Retry`), 그 밖의 끝난 run은 저장된 요청으로 새 run을 만든다(키 `retry:<run>:<version>`이라 같은 요청의 반복은 같은 run). 프로젝트 설정이 run의 revision 뒤에 바뀌었으면 새 선택을 따르도록 새 run이다. `recovery_required`는 다시 시도하지 않는다(정리를 확인할 경로가 먼저 필요하다. 열린 항목).
7. **설치 정보와 안내.** `GET /setup`이 모델(키 없이 ID와 마지막 확인 결과), git과 호스트, 읽을 수 있는 폴더, 찾은 도구(`tools.json`)를 준다. 노드마다 다른 정보라 서버 모드는 null이다. 도구 화면은 진단 파일 업로드 대신 이것을 보인다. "더 나은 결과를 얻으려면"은 보고서의 구조화된 공백(`gaps`의 code·detail·subject)에서만 만든다. 모델 서술을 쓰지 않는다.
8. **품질 쪽 기본값.** 개인 모드의 `agent.max_workers` 기본은 min(4, 논리 CPU/2)이고 `default` 풀의 상한도 같다. 빌드 스크립트(로컬)와 두 Python 타입 검사기는 켜고, 검토 호출 상한은 99다.
9. **확인한 범위.** 실제 공개 GitHub 저장소(BurntSushi/termcolor, 기본 브랜치 `master`)를 `codeye up 주소`와 화면 입력으로 분석해 커밋을 고정하고 `cargo-check`·clippy가 `repository_code_not_allowed`로 빠지는 것, 빌드 스크립트를 켜고 다시 시도하면 실행되는 것(의존성 내려받기가 없어 `dependency_unavailable`로 끝났다), 없는 저장소가 `source_auth_required`로 실패하고 다시 시도되는 것을 확인했다. CI는 시험 빌드의 file:// 미러로 같은 경로를 돈다. 모델 검토가 포함된 Git 보고서는 가짜 upstream으로만 확인했다(실모델 호출 없음).

[사용 안내서](GUIDE.md#프로젝트별-분석-선택) · [API](API.md#프로젝트-등록) · [보안](SECURITY.md#소스와-네트워크)

**A56 — 언어 도구 선택은 서비스 머신 단위로 저장한다.** REQ-004, NFR-006, TC-282. 관리 화면과 운영자 설정 파일은 같은 값을 사용한다. 관리형 워커는 작업을 시작할 때 수동 지정과 서비스가 시작 시 찾은 기본 경로를 읽어 해당 실행의 분석기와 테스트 도구를 선택한다. 이미 시작한 작업은 선택한 도구로 마친다. 독립 노드는 자체 도구를 선택한다.

## 여러 노드와 운영 수용

**A48 — 사람의 정리 확인으로 `recovery_required`를 끝낸다.** (기록 2026-11-20) REQ-021/022, NFR-003과 TC-246·TC-247에 대해 다음을 확정한다. A32 6과 A40 6의 열린 항목을 닫는다.

1. **증거는 사람의 확인이다.** 노드가 정리를 확인하지 못한 attempt(노드 사망·철회·복원 fence, 확인할 수 없는 프로세스 그룹)는 시간이 지나도 깨끗한 것으로 바꾸지 않는다. `POST /runs/{id}/recover`(본문 `{"cleanup_confirmed": true}`만 받는다)와 `codeye run recover --id RUN --confirm-cleanup`이 "그 attempt의 프로세스가 노드에 남지 않았다"는 확인을 받는다. 확인이 없으면 API는 400, CLI는 종료 코드 2다. 한 트랜잭션이 attempt를 `released`·`confirmed`로 두고 예약을 풀고 남은 task를 닫고 run을 `failed`로 바꾼다(이벤트 `attempt.cleanup_confirmed`, 사유 `operator_confirmed`). 같은 트랜잭션에 `run.recovery_confirmed` 감사 행을 쓴다. 누가 언제 확인했는지가 증거다.
2. **누가 확인하나.** 그 프로젝트를 실행할 수 있는 사용자(재시도와 같은 권한)와 운영자 CLI다. 개인 모드 사용자가 직접 정리할 수 없으면 쓸 수 없는 제품이 되므로 관리자 전용으로 두지 않았다. 웹은 확인 상자를 체크해야 단추가 켜진다.
3. **확인 뒤 다시 실행.** 확인 뒤 기존 재시도 규칙(A40 6)으로 다시 넣는다. 고정 snapshot을 heartbeat가 신선한 노드가 갖고 있으면 같은 run, 아니면 같은 요청의 새 run이다. 운영자 CLI는 요청자 대신 넣는다(감사 행위자 `system`). 요청자가 권한을 잃었으면 확인은 남고 run은 보통의 `failed`이며 출력이 `not_queued`와 사유를 적는다.
4. **재시도의 snapshot 보유.** 재시도가 snapshot을 "가진 노드"로 세는 것은 철회되지 않고 heartbeat가 신선한(`NodeStaleAfter`) 노드뿐이다. 죽은 노드에 묶인 같은 run은 영원히 대기하기 때문이다. 노드가 고정 snapshot을 읽지 못하고 `snapshot_unavailable`로 끝내면 그 노드의 위치 기록을 지운다.

대안으로 일정 시간 뒤 자동 해제, 노드 재등록 때 자동 해제를 검토했다. 둘 다 확인되지 않은 정리를 깨끗하다고 간주해 같은 작업이 두 번 실행될 수 있어 채택하지 않았다. migration 0013이 감사 action을 더한다. [실행](EXECUTION.md#장애-처리) · [API](API.md#정리-확인)

**A49 — 보존 정리(retention).** (기록 2026-11-20) REQ-018, NFR-006/007과 TC-248에 대해 다음을 확정한다. A32 4의 "정리 정책은 후속"을 닫는다.

1. **명시적 명령, 기본은 dry run.** `codeye cleanup --older-than 30d`가 지울 것을 보여 주고 `--apply`가 있을 때만 지운다. 기준은 1시간보다 짧을 수 없다. (A98이 바꿈: controller와 노드의 주기적 정리가 더해졌고, 기본 방식 `report`는 세기만 하므로 "설정하지 않으면 아무것도 자동으로 지우지 않는다"는 그대로다.)
2. **지우는 것.** 끝난 run(`completed`·`partial`·`failed`·`cancelled`·`skipped`)의 오래된 원시 산출물 역할 `stdout`·`stderr`·`raw_output`·`other`의 내용, 노드의 오래된 snapshot 사본(`acquire-*`)·작업 사본(`ws-*`, 열린 journal attempt 것은 제외)·은퇴한 에이전트 디렉터리(`agent.retired-*`)다. 보고서, 관찰(`observations`), manifest, DB 행은 남긴다. 보고서는 저장된 바이트로 그대로 열린다.
3. **지운 사실을 남긴다.** 행을 지우지 않고 `artifacts.content_removed_at`(한 번만 설정, migration 0013)을 적는다. 한 건의 `storage.retention_applied` 감사 행이 개수·바이트·기준 일수를 담는다. 실행 화면과 `GET /runs/{id}`의 `raw_evidence_removed_at`이 "원시 증거가 삭제됨"을 알린다. 파일은 DB가 커밋된 뒤, 남은 행이 참조하지 않을 때만 지운다. 백업과 산출물 상한은 지운 내용을 세지 않는다.
4. **감사 기록은 지우지 않는다.** 감사 표는 append-only(TC-153)이고 정리 자체가 감사 대상이라 보존 정리 대상에서 뺐다.

대안인 상한 도달 때 오래된 것부터 자동 삭제는 사용자가 모르는 사이 근거가 사라지므로 채택하지 않았다. [운영](OPERATIONS.md#보존-정리) · [보안](SECURITY.md#보관과-삭제)

**A50 — 로그아웃 뒤 지속 실행은 systemd 사용자 unit.** (기록 2026-11-20) NFR-003과 TC-249에 대해 정한다. A32 1의 "systemd 등록은 하지 않았다"를 Linux에서 바꾼다. `codeye service install`이 `~/.config/systemd/user/<name>.service`에 `codeye start`·`codeye stop`을 실행하는 oneshot unit(`RemainAfterExit=yes`, 절대 경로, 명시적 PATH, 정지 시간 = drain + 취소 + 60초)을 쓰고 `systemctl --user enable`을 실행한다. 바로 시작하지 않는 것은 이미 `codeye up`으로 띄운 설치를 unit 밖에서 한 번 더 띄우지 않기 위해서다(시작은 `systemctl --user start`). `uninstall`은 설정 없이 동작하고 CODEYE가 쓴 unit만 지운다. `up --no-open` 대신 `start`를 쓰는 것은 로그인 링크가 journal에 남지 않게 하기 위해서다. 로그아웃 뒤 유지는 `loginctl enable-linger`가 필요하며 CODEYE가 바꾸지 않는다. root 권한의 시스템 unit과 Windows Service는 만들지 않는다. 재부팅·로그아웃 뒤 실제 유지는 시험하지 않았다. [운영](OPERATIONS.md#사용자-서비스)

**A51 — 여러 노드 운영의 범위.** (기록 2026-11-20) REQ-018/019/021/022, NFR-002/003과 TC-21·TC-22·TC-250~254에 대해 다음을 확정한다.

1. **도구는 배정 기준이 아니다.** 배정은 `analysis:<profile>`, `source:local:<root>`(등록 token의 root 허가 포함), `source:git:<host>`, 고정 snapshot 위치만 본다. 노드는 기준 분석기가 하나라도 쓸 수 있을 때만 `analysis:deep-review`를 알린다(`--advertise-without-baseline` 예외). 그래서 도구가 하나도 없는 노드는 일을 받지 않지만, Python 도구만 있는 노드는 Go 프로젝트를 받아 Go 작업을 `unsupported`(`tool_not_configured`)로 끝낸다. 언어·도구 단위 배정은 능력 이름과 claim 조건을 넓혀야 하고, 한 run이 여러 언어를 가지므로 "할 수 있는 노드"의 정의가 정해지지 않았다. 운영자는 같은 root를 맡는 노드에 같은 도구를 둔다. 빠진 도구는 보고서와 비교에서 성공으로 보이지 않는다.
2. **drain 중인 노드는 증감 계획에서 빠진다.** drain 중인 에이전트는 heartbeat에서 `worker_scaling`을 static으로, `analysis:*` 능력을 비워 보낸다. 고치기 전에는 controller가 drain 중인 노드에 `start_worker`를 계획했고, 노드가 적용하지 않은 그 시작이 `StartTimeout`(90초) 동안 pool 예산을 쥐었다. 대기 run의 사유는 다른 노드가 없으면 `no_capable_node`다.
3. **활성 controller는 하나다.** 두 controller를 같은 DB에 띄우는 구성은 지원하지 않고 시험하지 않는다. sweep·증감 결정의 잠금(`SKIP LOCKED`)이 겹친 실행을 해치지 않게 하지만, 예약 materialize 외의 경로를 두 인스턴스로 검증하지 않았다.
4. **한 호스트 검증.** 여러 노드 시험은 한 WSL2 호스트의 노드 신원 여럿(각자 상태 디렉터리·도구·root), SIGSTOP/SIGKILL, 로컬 TCP 프록시 차단, PostgreSQL 정지로 한다. 측정 시각은 이 호스트의 값이며 보장값이 아니다. 여러 물리 노드, NFS, 실제 네트워크 분할은 실제 환경에서만 검증한다([로드맵](ROADMAP.md)).

[실행](EXECUTION.md#여러-노드에서-확인한-것) · [운영](OPERATIONS.md#장애-대응-runbook)

## 진행 단계 기록

**A20 — 단계 기록과 검토 대상 없음.** (기록 2026-11-18) REQ-005/013/016/022와 TC-96~99에 대해 다음을 확정한다.

1. 표시 단계는 워커가 계획 시 task마다 선언하고 서버가 enum을 검증해 한 번만 저장한다. key 접두어로 추정하거나 migration에서 채우지 않는다. 단계가 없는 task가 하나라도 있으면 실행 전체를 `not_recorded`로 표시한다. 재시도에서 저장값이 NULL이면 새 워커의 선언을 한 번 기록하고 이벤트를 남긴다.
2. 검토할 대상이 없어 생략한 역할에 새 task 상태를 만들지 않는다. `skipped_policy`와 통제된 사유 코드(`no_documents`, `no_tool_observations`, `no_environment_gap`)를 쓰고 정책 제외 `model_source_not_approved`와 구분한다. 이 상태는 모델 검토 성공으로 세지 않는다. 대안으로 `not_applicable` 상태 추가를 검토했다. DB check·상태 schema·OpenAPI·전이표·보고서를 함께 바꾸는 비용에 비해 구분 정보가 사유 코드와 같아 채택하지 않았다.
3. 탐색 사실만 남은 실행은 의미 있는 결과가 있으므로 `failed`가 아니라 `partial`이다.
4. 지침은 run 프로필 enum으로 고르지 않는다. (A52에서 노드 운영자의 지침 선택도 없앴다. 검토 지침은 하나다.)

[보고서와 화면](REPORT.md)

## 분석기

**A19 — 실제 분석기 판정 시점.** (기록 2026-11-18) 워커가 task를 시작한 뒤 모듈·도구 probe에서 미지원 입력이나 정책 제외를 확인할 수 있다. 이때 `running → unsupported/skipped_policy`를 기록한다. 두 상태는 종료 상태이며 성공 수에 포함되지 않는다. 상태 어휘와 기존 DB 행은 유지된다. [분석기](ANALYZERS.md)

**A22 — 분석기 팩 계약.** (기록 2026-11-18) REQ-007/008/012/013/015와 TC-101·102에 대해 다음을 확정한다.

1. 언어 팩은 도구마다 `pack.Analyzer`를 구현하고, deep-review handler는 고정 순서의 `pack.Composite`다. task key는 이름 하나가 소유한다. go vet은 계획·실행·v0.1 문서를 바꾸지 않고 멤버가 된다. result manifest의 handler 이름은 `analyzers`가 된다.
2. 공통 산출물은 같은 media·버전에 kind `analyzer_observations`를 둔 새 envelope다. go vet 문서를 바꾸지 않기 위해서다. go vet 문서를 일반화하는 안은 go vet decoder·예시·보고서 고정값을 바꾸므로 채택하지 않았다.
3. 도구 경로는 도구마다 에이전트 플래그 하나로 받는다. 미설정 도구의 작업도 계획하고 `unsupported`로 끝낸다. 계획에서 빼는 안은 공백이 보고서와 단계 표시에서 사라지므로 채택하지 않았다. 그 결과 Staticcheck가 없는 노드의 `static_analysis` 단계는 `partial`이다.
4. 생태계마다 기준 분석기 하나만 필수이며 추가 깊이는 필수가 아니다. capability는 기준 분석기가 probe에 성공할 때만 광고한다.
5. 보고서 관찰의 `raw_severity`는 schema가 이미 문자열을 허용했으나 validator가 null만 받았다. 짧은 단어 등급만 허용하도록 validator를 맞추고 그 밖의 값은 envelope에만 남긴다.
6. 처리 파일 수는 분석기 처리 경로(`coverage.tools[].processed_paths`)의 합집합이다. 팩 finding의 identity는 이력 비교의 공용 `ToolFingerprint`다. 새 migration은 없다.
7. TC-104: 이력 비교는 사라진 도구 finding을 양쪽 규칙 문맥(규칙 팩 id·version·selection, 저장소 설정 처리, 소스 안 억제 처리, 저장소 설정을 읽으면 읽은 파일의 경로·manifest SHA-256 digest)이 알려지고 같을 때만 `resolved_observed`로 본다. 문맥은 보고서 도구 행 `rule_context`(builder 4)에 두고 설정 경로·digest는 코드 제외 export에서 뺀다. go vet 문맥은 v0.1 문서를 바꾸지 않고 decoder와 비교가 합성한다. 억제된 진단을 보고할 수 있는 도구는 `reported`로 관찰에 남기고(finding 아님), 사라진 finding이 억제 관찰과 같으면 `suppressed_in_source`다. 억제를 보고하지 못하는 도구(`honored`)의 사라진 finding은 해결로 보지 않는다. 파일 SHA-256 변화로 수정과 억제 주석을 가르는 안은 구분할 수 없으므로 채택하지 않았다. staticcheck는 `-show-ignored`로 `reported`다. `reported`는 선택한 모든 규칙에서 성립해야 하므로 억제를 보고하지 않는 규칙은 `unreported_suppression_rules`에 적고 그 사라진 finding은 해결로 보지 않는다(staticcheck U1000, 실측).
8. 여러 팩이 쓰는 interpreter는 builtin의 공유 toolchain 표에 한 번 등록한다. 첫 항목은 `node`(`--node`, `--version`, `vN.N.N`)다. 팩은 `Descriptor.Toolchains`·`Interpreter`로 필요를 선언하고, builtin은 시작 시 executor로 한 번 검증한 핸들(경로·디렉터리·버전)을 build 함수에 넘긴다. 없으면 `toolchain_not_configured`, 검증 실패면 `tool_unavailable`이다. 경로는 hello `analyzer_tools`에 예약 이름으로 싣는다. 탐색은 go처럼 런타임 관측으로 기록한다. 도구 스크립트는 `<interpreter> <도구 경로>`로 실행하고 PATH는 interpreter 디렉터리 하나다. `#!` 줄로 실행하지 않는다. 팩마다 interpreter 설정을 두는 안은 세 팩(Python·JS/TS·구조·중복·비밀값)이 서로 다른 의미로 같은 설정을 만들므로 채택하지 않았다. go는 기존 `--go`를 유지한다.

[분석기](ANALYZERS.md)

**A23 — 저장소 코드 실행 허가.** (기록 2026-11-18) REQ-002/015와 TC-103에 대해 다음을 확정한다.

1. 정적 분석 작업이 저장소가 정한 코드(build script, 설정 프로그램, plugin, proc macro, configure 단계)를 실행하는지는 팩이 계획 시 작업마다 선언한다(`pack.Task.RepositoryCode`). 한 도구가 두 방식을 함께 계획할 수 있고, 실행은 선언을 넘지 않는다.
2. 실행 허가는 노드 운영자가 local source root마다 준다(`--repo-code-source-root`). 모델 전송 허가와 같은 경로로 agent 설정 → job `allow_repository_code` → `analysis.Job.AllowRepositoryCode`를 거친다. Git 소스는 받지 않는다. 스냅샷과 저장소 설정은 이 값을 올릴 수 없다.
3. 집행은 `Composite.Run`이 dispatch 전에 한 번 한다. 허가가 없으면 프로세스 없이 `unsupported`(`repository_code_not_allowed`)와 not-run envelope로 끝난다. 이 사유는 도구 미설정 사유보다 우선하고, 도구 사유는 제약으로 남는다. 팩마다 검사하는 안은 누락을 막을 수 없으므로 채택하지 않았다.
4. 이 허가는 [실행](EXECUTION.md)의 신뢰와 실행 권한이 말하는 프로젝트 단위·revision 기반 권한 저장소를 대신하는 노드 운영자 설정이다. 그 권한 저장소는 구현하지 않았다.
5. go vet과 staticcheck는 저장소 코드를 실행하지 않는다. Rust 기준 분석은 build script와 proc macro를 실행하므로 허가 없이 `unsupported`다.

[분석기](ANALYZERS.md)

**A24 — C/C++ 팩.** (기록 2026-11-18) REQ-002/006/007/008/013/015/028과 TC-105~107에 대해 다음을 확정한다.

1. 기준 분석기는 cppcheck(`cpp.cppcheck`, 필수), 추가 깊이는 clang-tidy(`cpp.clang_tidy`)다. cppcheck는 build flag 없이 번역 단위를 읽으므로 compile DB가 없는 스냅샷에서도 실행된다. clang-tidy는 clang frontend로 compile하므로 flag가 필요하다. clang-tidy를 기준으로 두는 안은 compile DB를 커밋하지 않은 대부분의 저장소에서 보고서를 그것만으로 `partial`로 만들므로 채택하지 않았다.
2. Clang Static Analyzer는 clang-tidy의 `clang-analyzer-*` 검사로만 실행하고 `clang --analyze`는 실행하지 않는다.
3. 스냅샷의 compile DB는 데이터다. 경로를 추정한 원래 루트 기준으로 작업 사본에 매핑하고, flag는 허용 목록과 값 형식 검사를 거쳐 CODEYE가 scratch에 다시 쓴다. 항목의 compiler·wrapper·plugin·응답 파일·driver 설정은 실행하거나 읽지 않는다. 두 작업 모두 `RepositoryCode=false`다.
4. compile DB 생성(configure·cmake·bear)은 저장소 코드를 실행하므로 구현하지 않았다. (A57이 CMake 프로젝트에 한해 바꾼다.) compile DB가 없으면 clang-tidy는 `unsupported`(`compile_db_missing`), cppcheck는 include 경로 없는 축소 모드이며 제약으로 표시한다. 축소 모드에서 include 경로를 추측하는 안은 근거 없는 범위 주장이 되므로 채택하지 않았다.
5. 찾지 못한 헤더는 결함이 아니라 범위 공백이다(`missing_include_files`, 단위 `partial_missing_include`·`failed_missing_include`). 처리 파일은 성공한 작업의 번역 단위만이다.
6. 저장소 `.clang-tidy`는 inline `--config`가 대체한다. compile DB는 `honored` 설정 파일로 digest를 기록한다. cppcheck는 `--inline-suppr` 없이 실행하므로 억제가 `disabled`다. clang-tidy NOLINT는 보고하거나 끌 수 없어 `honored`다.
7. 기준 분석기가 같은 줄에서 함께 보고한 것만 보고한 clang-tidy 검사와, bugprone 검사와 겹치기만 한 Analyzer 검사는 측정 후 선택에서 뺐다. 남긴 검사는 clang-tidy만 보고한 변형이 있다.
8. 저장 전에 clang-tidy의 소스 줄과 작업 사본 밖 위치의 진단, cppcheck의 밖 위치 레코드를 지우고 수만 남긴다. 도구가 운영자 계정이 읽을 수 있는 파일을 읽는 것은 막지 않는다(OS sandbox는 범위 밖).

[분석기](ANALYZERS.md)

**A25 — Python 팩.** (기록 2026-11-18) REQ-002/007/008/012/013/015와 TC-108~110에 대해 다음을 확정한다.

1. 기준 분석기는 ruff다. interpreter 없이 실행되는 단일 바이너리이고 저장소 코드를 실행하지 않으며 의존성 설치와 무관하다. mypy·pyright·bandit은 추가 깊이다.
2. 네 도구 모두 저장소 설정을 CODEYE 관리 설정으로 통째로 대신한다(ruff `--isolated`, mypy `--config-file=`, pyright scratch `-p`, bandit scratch `--ini`). mypy 경로 plugin은 Python 코드 실행이라 저장소 설정을 따르는 방식(`RepositoryCode=true`)은 두지 않았다. 그래서 모든 task가 `RepositoryCode=false`이고, 밖을 가리키는 설정 값을 읽어 거부할 경로 자체가 없다.
3. mypy·pyright는 대안이다. 둘 다 실행하려면 agent 플래그 `--python-both-type-checkers`가 필요하고 두 task에 `python_type_checkers_both_selected`를 남긴다. hello에 선택 필드를 더하는 안은 프로토콜을 바꾸므로 채택하지 않았다.
4. 대상 Python 버전은 env.discover 규칙으로 읽어 명시 전달한다. 팩은 discovery 아래에 있어 import할 수 없으므로 reader 셋을 규칙 그대로 옮기고 생성 표본 시험으로 discovery와 같음을 고정한다. 선언이 없으면 3.14와 `codeye_default`·`python_version_unknown`이다.
5. ruff S 규칙은 bandit과 중복이라 고르지 않는다. 타입 검사기의 ruff 중복 검사(`name-defined`·`no-redef`·`str-format`·`await-not-async`, pyright 다섯 규칙)와 bandit B613은 끈다.
6. ruff·bandit 억제는 억제를 끈 두 번째 실행과의 차이로 `reported`다. mypy·pyright는 보고 방법이 없어 `honored`다.
7. 수집 stream에는 소스 줄을 두지 않는다. ruff `--unfixable ALL`, bandit JSON은 scratch 파일이고 관찰은 CSV stdout에서 읽는다. 작업 공간 밖 파일의 진단은 버리고 개수만 남긴다. 위치 인자는 `--` 뒤에 `./`를 붙여 둔다.

[분석기](ANALYZERS.md)

**A26 — JS/TS 팩.** (기록 2026-11-18) REQ-007/008/012/013/015와 TC-111~113에 대해 다음을 확정한다.

1. 생태계 기준은 ESLint 구문 규칙(`javascript.eslint`)이다. 스냅샷에 node_modules가 없어 tsc는 실제 저장소에서 대부분 의존성 공백으로 끝나기 때문이다(실측). tsc와 type-aware ESLint는 추가 깊이다.
2. 세 작업 모두 저장소 코드를 실행하지 않는다. 저장소 ESLint 설정을 따르는 실행은 구현하지 않는다. 관리 설정과 `--no-config-lookup`·`--no-inline-config`·빈 suppressions 파일을 쓰고, plugin은 도구 디렉터리 절대 경로로만 읽는다.
3. 의존성 공백이 있는 tsc·type-aware 실행은 실패이며 진단을 모두 보류한다. 공백 실행의 TS2322가 의존성 누락의 결과였기 때문이다(실측). 공백 코드만 빼고 나머지를 결함으로 내는 안은 채택하지 않았다.
4. eslint JSON은 `-o` 파일이 아닌 stdout으로 받는다. `raw_ref`가 기록된 흐름에 묶여야 하기 때문이다.
5. tsconfig는 비신뢰 입력이다. `generateTrace`·`generateCpuProfile`은 값과 무관하게 거부한다. emit·tsbuildinfo 경로와 읽기 경로 옵션은 스냅샷 밖일 때 거부하고 옵션 이름만 기록한다. 스냅샷 안 emit 경로를 모두 거부하는 안은 채택하지 않았다. 적용 플래그 아래에서 아무것도 쓰지 않음을 canary로 쟀고, 거부하면 outDir을 쓰는 대부분의 저장소가 tsc 대상에서 빠진다.
6. 저장소에서 온 위치 인자는 `./` 접두로, eslint는 `--` 뒤에 둔다.

[분석기](ANALYZERS.md)

**A27 — Rust 팩.** (기록 2026-11-18) REQ-002/007/008/012/013/015/028과 TC-114~116에 대해 다음을 확정한다.

1. 기준 분석기는 cargo check(`rust.cargocheck`, 필수), 추가 깊이는 clippy(`rust.clippy`)다. cargo는 Rust 프로젝트가 있는 노드에 항상 있고 rustc 진단이 빌드가 말하는 사실이며, clippy는 rustup 구성요소라 없을 수 있다.
2. 두 작업 모두 build script·proc macro·저장소의 Cargo 설정을 실행하므로 `RepositoryCode=true`다. 노드 허가가 없으면 기준 분석도 `unsupported`(`repository_code_not_allowed`)이고 version probe 밖의 프로세스를 시작하지 않는다. 허가가 있는 작업은 계획에서 정한 것보다 더 실행하지 않는다.
3. 도구는 toolchain bin 디렉터리의 실제 `cargo`(`--cargo`)와 같은 디렉터리의 `cargo-clippy`(`--clippy`)다. rustup proxy는 저장소의 `rust-toolchain`이 toolchain을 고르고 내려받게 하므로 거부한다(resolve 결과가 cargo가 아니거나 같은 디렉터리에 `rustup`이 있음). PATH는 그 디렉터리 하나, `RUSTC`는 옆의 rustc다.
4. 링커: rustc가 build script를 링크하려면 `cc`가 필요한데 toolchain 디렉터리 PATH에는 없다(실측: `linker cc not found`). 새 도구 플래그를 만들지 않고 기존 운영자 설정 `--toolchain-path`를 hello `tool_path`로 builtin에 넘겨(`builtin.Config.ToolPath`, 추가 필드) 시작 시 `cc`를 한 번 찾고 그 절대 경로만 host target의 linker로 준다. 목록 자체를 자식의 PATH로 주지 않는다(A57이 바꾼다). `cc`가 없으면 링크가 필요한 작업만 `linker_unavailable`로 실패한다.
5. `--offline --locked`, `CARGO_NET_OFFLINE=true`, `CARGO_HOME`과 target은 task scratch다. 운영자 레지스트리 캐시 플래그는 만들지 않았다(cargo는 오프라인에서도 CARGO_HOME에 쓰므로 읽기 전용 캐시를 줄 수 없다). 의존성은 경로 의존성이나 저장소가 vendor한 소스뿐이며, 없으면 `dependency_unavailable`이다.
6. build target은 host로, rustc wrapper는 비움으로 환경에서 고정한다(저장소 `.cargo/config.toml`의 `build.target`·`rustc-wrapper`보다 환경이 앞선다는 것을 실측). 나머지 저장소 설정(rustflags, `[lints]`, `clippy.toml`)은 따른다: `repository_config=honored`, 읽은 파일을 `config_files`에 기록하고 작업 사본 위 디렉터리에 Cargo·clippy 설정이 있으면 `null`(실측: cargo와 clippy 모두 조상 디렉터리 설정을 읽는다).
7. 소스 안 억제는 `honored`다. `#[allow]`가 숨긴 진단을 보고하는 옵션이 없고 `--force-warn`은 숨긴 진단을 표시 없이 일반 경고로 내므로 억제와 구분할 수 없다(실측). 따라서 사라진 finding은 해결되지 않는다(`source_suppressions_hidden`).
8. clippy는 `cargo clippy`가 아니라 `cargo-clippy`로 실행한다(저장소 `[alias] clippy`가 외부 하위 명령을 가린다는 실측). lint 수준은 `--cap-lints warn`으로 낮춰 deny lint가 빌드를 실패시키고 의존 crate 검사를 막지 않게 하고, clippy가 함께 출력하는 rustc 진단은 버려 cargo check와 중복하지 않는다(실측으로 같은 집합임을 확인). 별도 cap이 없는 cargo check는 deny lint를 관찰로 남기고 `lints_denied`로 실패한다.
9. unsafe·panic review는 clippy의 allow-by-default lint 여섯 개를 켜서 한다(`undocumented_unsafe_blocks`, `multiple_unsafe_ops_per_block`, `panic_in_result_fn`, `unwrap_in_result`, `todo`, `unimplemented`). `unwrap_used` 등 더 시끄러운 restriction lint는 테스트 코드에서 쏟아지므로 켜지 않았다.
10. 모듈은 가장 바깥 Cargo.toml 디렉터리마다 하나이고 `--workspace --all-targets`, 기본 feature, host target으로 실행한다.

[분석기](ANALYZERS.md)

**A57 — 저장소 코드 실행 허가 아래의 build 문맥.** (기록 2026-11-23) REQ-002/006/007/015와 TC-285~286에 대해 A24 4와 A27 4를 다음처럼 바꾼다. 실제 프로젝트 결함 집합(dev 분할)에서 C/C++ 사례는 compile DB가 없어 clang-tidy·GCC가 실행되지 않고 cppcheck가 축소 모드에서 헤더를 찾지 못했으며, C 코드를 빌드하는 build script가 있는 Rust 사례는 모두 `build_script_failed`였다.

1. **CMake configure로 compile DB를 만든다.** 스냅샷에 compile DB가 없고 CMake 프로젝트가 있으면 분석기 앞에 `compile-db` 작업(단계 `build`, 판정 필수 아님)을 둔다. configure는 저장소 코드를 실행하므로 Rust의 cargo check와 같은 저장소 코드 실행 허가가 있어야 하고, 없으면 실행 없이 `unsupported`(`repository_code_not_allowed`·`repository_code_not_offered`)다. 이 규칙이 A24 4의 "구현하지 않았다"를 대체한다.
2. **보호 장치.** 작업 사본에서만 실행하고(스냅샷은 보호 경로, 원본 경로는 쓰지 않음), build 디렉터리는 작업 사본의 `.codeye/compile-db/<n>`, configure만 하고 target을 build하지 않으며, FetchContent는 끊고 사용자·시스템 package registry는 읽지 않는다. argv·cwd·`PATH`(`--toolchain-path`)·`LANG`·제한시간 5분으로 실행하고 정리 결과는 executor가 확인한다. 실행 전 `CMakeLists.txt`를 manifest 해시와 대조하고, 분석기는 생성 기록의 DB 해시가 다르면 실패한다. 생성한 DB도 스냅샷 DB와 같은 flag 허용 목록을 지나며 항목 compiler를 실행하지 않는다. cmake·make·ninja는 내려받지 않는다. 네트워크는 막지 않는다. FetchContent 밖의 configure 중 다운로드(`file(DOWNLOAD)`, `execute_process`의 git·curl, ExternalProject)는 노드 계정으로 실행될 수 있으며, 이것을 막는 OS 수준 차단은 Native 실행의 범위 밖이라 허가로 다룬다. configure가 소스 트리에 쓴 파일은 작업 뒤 복원이 지운다.
3. **한계를 결과로 남긴다.** 허가 없음·도구 없음·configure 실패는 분석기의 제약(`compile_db_generation_not_allowed`·`compile_db_generation_unavailable`·`compile_db_generation_failed`)으로 보이고 분석기는 축소 모드로 남는다. 생성한 DB로 분석한 결과는 `compile_db_source=generated`, `compile_db_generated`를 기록한다. 축소 모드에서 include 경로를 추측하지 않는다는 A24 4의 나머지는 그대로다. Meson·autotools·`bear`는 아직 생성하지 않는다.
4. **허가받은 build 코드의 PATH.** build script(`cc` crate)와 configure는 C 도구를 이름으로 찾으므로 절대 경로 하나로는 충분하지 않다. 저장소 코드 실행 허가를 받은 작업(cargo check·clippy·rustdoc, `compile-db`)에 한해 자식 PATH를 toolchain 디렉터리 뒤에 `--toolchain-path` 디렉터리로 넓힌다. 이는 운영자가 이미 시스템 도구 경로로 정한 값이며 새 설정이 아니다. 의존성 받기(`cargo fetch`)와 허가 없는 분석기는 그대로 toolchain 디렉터리 하나다. A27 4의 "목록 자체를 자식의 PATH로 주지 않는다"를 이 범위에서 대체한다.

[분석기](ANALYZERS.md#compile-db-생성)

**A28 — 구조·중복·비밀값 팩.** (기록 2026-11-18) REQ-007/008/011/012/013/015/031, NFR-006과 TC-117~119에 대해 다음을 확정한다.

1. lizard(`any.lizard`)·jscpd(`any.jscpd`)·gitleaks(`any.gitleaks`)는 언어와 무관한 추가 깊이 분석기이고 세 작업 모두 `RepositoryCode=false`다. 저장소의 프로그램·plugin을 실행하지 않는다.
2. 구조·중복 결과는 envelope 관찰의 가산 필드 `metric{name, value, threshold, unit}`으로 표현한다. 지표 관찰은 활성 관찰이 아니다(`Active()`). finding·결함 수·조치 수·모델 입력이 되지 않는다. 보고서는 `summary.metric_observations`(0이면 생략)로 따로 센다. 새 진단 종류나 별도 산출물을 만들지 않은 이유가 있다. 원시 관찰의 결속(stream·byte 범위)과 위치 검증을 그대로 쓰고, `raw_observations`·`unresolved_observations`의 뜻을 바꾸지 않기 때문이다.
3. 위치를 확인하지 못한 지표는 미해결 관찰로 세어 판정을 `inconclusive`로 둔다. 측정값이어도 근거가 스냅샷과 맞는지 확인하지 못한 결과는 깨끗한 판정의 근거가 아니다.
4. 임계값은 규칙 팩 v1로 고정한다: CCN ≥ 16, 중복 minLines 10·minTokens 100·mode mild, 1,000,000바이트·UTF-8. 데이터 디렉터리(숨김·`testdata`·`vendor`·`node_modules`)는 지표에서 빼고 센다. 복잡도는 lizard, 중복은 jscpd만 잰다(`-Eduplicate`·jscpd complexity 미사용).
5. 비밀값 엔진은 gitleaks `dir`이다. CODEYE 템플릿이 규칙·파일·줄·열·entropy만 출력하고 `--redact=100`, info 로그를 쓴다. 관찰 문구는 고정이고 식별은 `ToolFingerprint(analyzer, rule, path, "", 고정 문구)`다. 비밀값의 hash는 어디에도 두지 않는다. 열은 gitleaks 8.30.1이 첫 줄 뒤에서 1씩 크게 보고하므로(실측) 기록하지 않는다. ruff S105·bandit B105와 합치지 않는다.
6. 저장소 설정: lizard·jscpd는 대체한다(`overridden`). gitleaks는 `.gitleaks.toml`을 대체하고, 끌 수 없는 `.gitleaksignore`는 검증 뒤 digest와 함께 따른다(`honored`). 사본 밖 항목은 값을 기록하지 않고 거부한다(`repository_config_rejected`). 인라인 allow는 끈다(`disabled`). 읽은 파일이 없는 `recorded` 문맥은 빈 목록의 digest를 쓰고 경로를 두지 않는다. 저장 뒤 다시 읽어도 같도록 검증을 맞췄다.
7. 모델 입력 선별은 세 경우다. 실행 안 됨이면 보내고 제약을 남긴다. 실행했으나 쓸 수 없으면 검토를 `secret_screen_failed`로 건너뛴다. 성공이면 탐지 파일을 뺀다.
8. 보고서 builder 버전은 "4"로 둔다. 지표가 없는 보고서의 바이트가 그대로이고, 새 필드는 생략 가능한 가산 필드이며, 이전 revision의 비교 규칙이 바뀌지 않기 때문이다. 대가로 builder 버전만으로는 지표 표시 이전·이후를 구분할 수 없다.

[분석기](ANALYZERS.md)


**A43 — Rust와 JS/TS 의존성 받기.** (기록 2026-11-19) REQ-012/014/015, NFR-006과 TC-200~205에 대해 다음을 확정한다. A42의 틀을 그대로 쓴다.

1. **Rust는 공유 `CARGO_HOME`.** `cargo fetch --locked --target <host>`로 레지스트리 crate를 공유 캐시(`rust/cargo`)에 받고 cargo check·clippy는 그 `CARGO_HOME`을 `--offline`으로 읽는다. `Cargo.lock`이 없으면 `generate-lockfile`로 만든 것을 task 디렉터리에 두고 분석기가 실행하는 동안만 사본에 놓는다. 실행 사본에 남기면 작업 사이 되돌리기가 지우고, 뒤 작업이 manifest에 없는 파일을 보게 되기 때문이다.
2. **Rust 받기는 빌드 스크립트 허가를 따른다.** cargo는 받는 동안 저장소 `.cargo/config.toml`을 읽고, 받은 crate를 쓰는 분석기는 build script를 실행한다. 허가 없이 받으면 쓰지 않을 crate를 받는 셈이다. 그래서 허가가 없으면 아무것도 시작하지 않는다(`dependency_consumers_not_allowed`, 받을 것 없음과 같이 성공 취급).
3. **JS/TS는 attempt 사본에 설치한다.** tsc와 typescript-eslint는 `node_modules` 배치로 모듈을 푼다. 공유 캐시를 직접 읽게 하는 방법이 없으므로 다운로드 캐시만 공유하고(`javascript/{npm,pnpm,yarn}`) 트리는 실행 사본에 만들어 attempt와 함께 지운다. 기록의 `installed_dirs`가 그 트리를 적고, 분석기는 적힌 실제 디렉터리만 받아들인다. 출처를 manifest에 묶을 수 없는 다른 `node_modules`는 전처럼 거부한다.
4. **JS/TS 받기는 빌드 스크립트 허가와 무관하다.** lifecycle script와 pnpmfile을 끄고 실행하므로 저장소 코드를 실행하지 않는다. 허가에 묶으면 Git 저장소는 기본으로 받지 않게 되어 받기의 목적이 없어진다.
5. **관리자는 lockfile로 고른다.** lockfile이 정한 버전을 그대로 설치해야 결과가 저장소와 같다. 여러 lockfile은 `packageManager`가 정한다. yarn 2 이상과 bun은 받지 않는다(`lockfile_format_unsupported`). 시험하지 않은 형식을 다른 관리자로 설치하면 lockfile과 다른 트리가 되기 때문이다. lockfile이 없으면 npm으로 버전을 고르고 그렇다고 기록한다.
6. **관리자 릴리스와 위치는 운영자 것.** pnpm은 `packageManager`가 적은 릴리스를 모든 명령에서 내려받아 실행한다(실측). 그것을 끄고, 설치 위치·캐시·로그·레지스트리·proxy를 명령줄로 정한다. 명령줄이 `pnpm-workspace.yaml`·`.npmrc`보다 이기는 것을 실측했다. 저장소 `.npmrc`·`.yarnrc`는 비밀 파일 규칙으로 스냅샷에 없다.
7. **밖을 가리키는 링크는 지운다.** `file:`·`link:` 의존성은 작업 사본 밖을 가리키는 링크가 될 수 있고, 타입 검사기가 그것을 따라 호스트 파일을 읽는다. 설치 전체를 버리지 않고 그 링크만 지우고 기록한다. 나머지 의존성으로 분석하는 쪽이 사용자에게 낫기 때문이다. 그보다 먼저, `package.json`과 lockfile이 스냅샷 밖의 `file:`·`link:`·`portal:` 경로를 적으면 설치를 실행하지 않는다(`local_dependency_outside_project`). 패키지 관리자가 그 경로에 설치해 원본 밖 경로에서 install을 실행하게 되기 때문이다. 드문 경우이므로 그 의존성만 빼는 처리는 하지 않는다.
8. **패키지 관리자는 분석기가 아니다.** npm·pnpm·yarn은 uv·python과 같은 한 갈래다. 도구 찾기가 받기 task가 실행하는 방식으로 검증하고(`<node> <script> --version`), 플래그(`--npm`·`--pnpm`·`--yarn`)와 `agent.tools.*`는 다른 도구와 같으며, 워커에는 hello의 `dependencies.package_managers`로 간다(`deps.ManagerFlags`). 분석기 도구 표(`analyzer_tools`)에 넣으면 분석기 구성이 모르는 이름을 따로 걸러야 하고, 다음 생태계가 그 예외를 또 더해야 한다. 설치 안내와 "도구" 화면은 한 갈래 그대로다.
9. **버전 고정 공백은 받았을 때만.** 받기 전에 건너뛴 기록은 `pinned=false`이지만 이번에 버전을 고른 것이 아니다. 공백 `dependency_versions_not_pinned`는 `prepared`·`partial` 기록에만 단다. 저장된 보고서 바이트가 아니라 새로 만드는 보고서의 공백만 바뀌므로 builder 버전은 그대로다. 이런 기록을 담은 보고서는 Go 기록 말고는 아직 `main`에서 나온 적이 없고, Go 기록은 건너뛴 task가 실제로 그 공백을 단 적이 없다.

[아키텍처](ARCHITECTURE.md#의존성-준비) · [Rust 받기](ANALYZERS.md#rust-의존성-받기) · [JS/TS 받기](ANALYZERS.md#jsts-의존성-받기) · [한계](ANALYZERS.md#의존성-받기의-한계)

**A44 — Python 의존성 받기.** (기록 2026-11-19) REQ-007/014/015, NFR-006과 TC-210~218에 대해 다음을 확정한다. A42의 틀을 따른다.

1. **wheel만 받는다.** sdist를 빌드하면 저장소가 적은 패키지의 `setup.py`·build backend를 실행하게 된다. pip `--only-binary=:all:`, uv `--no-build`로 받고 wheel이 없는 요구사항은 빼고 다시 설치해 `partial`로 남긴다(최대 3번 더). 모듈 전체를 실패시키면 wheel 하나 때문에 나머지 패키지가 모두 빠진다(httpx의 `mkautodoc`, 실측).
2. **선언을 다시 쓴다.** 저장소의 requirements 파일을 설치 도구에 그대로 넘기면 저장소가 `--index-url`·`--find-links`·editable·로컬 경로로 설치 대상을 정한다. 요구사항 줄을 허용 목록으로 읽어 CODEYE의 파일을 쓰고, 나머지는 `dropped_inputs`에 사유와 함께 남긴다. index는 운영자 값뿐이다. `pyproject.toml`은 운영자 interpreter의 `tomllib`로 `-I -S`·stdin으로 읽는다. Go 쪽에 TOML parser 의존성을 더하지 않기 위해서다. `uv.lock`은 uv의 `export --frozen --offline`으로만 읽는다.
3. **mypy는 가짜 venv로 읽는다.** `MYPYPATH`에 site-packages를 주는 안은 실측에서 실패했다. mypy가 `mypy_extensions`를 stdlib 그림자로 거부하고(exit 2), 그 파일을 지우면 제3자 stub 안의 오류를 보고하며 `import-untyped`를 숨겼다. `--python-executable`에 운영자 interpreter와 받은 site-packages를 묶은 scratch venv를 주면 PEP 561 규칙대로 읽는다(httpx `import-not-found` 63 → 2). 대가로 mypy가 운영자 interpreter를 한 번 실행한다. pyright는 interpreter 없이 `venvPath`/`venv`로 같은 트리를 읽는다.
4. **시작 hook을 지운다.** 그 interpreter의 `site`가 받은 트리의 `*.pth` import 줄과 `sitecustomize`·`usercustomize`를 실행한다. 받은 직후 site-packages 맨 위의 그 파일을 지우고 `interpreter_startup_hooks_removed`를 남긴다. 받은 패키지의 다른 코드는 import하지 않는다. 운영 체제의 `sitecustomize`(예: Debian)는 운영자 interpreter의 것이라 그대로다.
5. **고정된 것만 공유한다.** 버전이 모두 고정됐을 때(`uv.lock` 또는 모든 줄 `==`)만 요구사항·interpreter·설치 도구·index로 정한 key의 공유 트리를 쓴다. 고정이 아니면 같은 선언이 run마다 다른 패키지를 받으므로 attempt 트리로 두고 attempt와 함께 지운다. 그래서 Python 분석기는 A42와 달리 attempt 캐시 기록도 쓴다.
6. **interpreter는 운영자 것 하나.** 트리는 `--python`의 버전·플랫폼으로 풀린다. 분석 대상 버전과 다를 수 있지만, 대상 버전 interpreter를 내려받는 것은 조용한 외부 다운로드이므로 하지 않는다(uv `UV_PYTHON_DOWNLOADS=never`). uv를 써도 `--python`이 필요하다.
7. **보고서 builder는 그대로.** 받기 꺼짐에서 Python 타입 검사기는 성공하므로 `dependency_unavailable`로는 공백이 생기지 않는다. coverage의 `import_unresolved`와 `third_party_packages_not_installed`를 `dependencies_not_fetched`의 조건으로 더했다. builder 7이 아직 출시되지 않았으므로 버전을 올리지 않는다.

[분석기](ANALYZERS.md#python-의존성-받기) · [아키텍처](ARCHITECTURE.md#의존성-준비)

**A45 — 검토 우선순위와 요약 보기.** (기록 2026-11-19) REQ-009/012/027, NFR-007/008과 TC-220~226에 대해 다음을 확정한다. 첫 자체 분석 실행에서 모델이 주요 코드 대신 시험 입력(`fixtures/`)을 검토했고(slice 32개 중 다수가 fixtures 모듈) 보고서 Markdown이 19,096줄이었다.

1. **slot은 계획 때, 파일은 실행 때.** 계획은 A37 2대로 manifest·scope·상수로만 정하되 slice 목록 대신 slot 수 `min(96, c0 + max(2, ⌈c0/8⌉))`만 정한다(c0는 계획 때 순서로 채운 조각 수). 파일은 정적 분석 뒤에 실행되는 `review.scope`가 도구 진단을 보고 [검토 우선순위](REVIEW.md#검토-우선순위)대로 채운다. 진단을 아는 쪽은 실행 때뿐이고, task key가 진단에 따라 달라지면 재시도에서 고아 task가 생기기 때문이다. 채우지 않은 slot은 호출 없이 `no_review_scope`다. 우선순위로 바뀐 묶음이 slot 수를 넘으면 디렉터리 경계, 그다음 순위 경계를 차례로 풀어 맞춘다(여유 없이는 무작위 트리에서 실행 때 묶음이 계획보다 많은 경우가 있었다). 상한 96에 닿으면 경계를 풀지 않고 뒤를 버린다. 큰 저장소에서 응집을 잃는 것보다 뒤 slot을 버리는 편이 낫다.
2. **96과 207.** slot 상한을 32에서 96으로, 호출 상한 최댓값을 207(15 + 96 × 2)로 맞췄다. 기본 상한 99에서 승인되는 slot은 많아야 42개다. 그래도 큰 저장소에서는 기본 설정의 비용이 늘 수 있다. 이전에는 slot 32개가 먼저 다해 상한 99를 다 쓰지 못했기 때문이다(이 저장소의 파일럿, 가짜 upstream: 호출 69회 → 95회, 요청 바이트 1.73 MB → 2.64 MB). 늘어난 몫도 상한 안이고, 줄이려면 운영자가 상한을 낮춘다.
3. **주요 먼저, 부차는 끝.** 부차 경로 조각과 생성 파일 표지를 한 곳(`record.DefaultSecondary`)에 두고 worker 설정으로 바꿀 수 있게 했다. 부차 파일을 아예 빼는 안은 시험 입력 자체의 결함(예: 잘못된 fixture)을 볼 길을 막아 채택하지 않았다. 주요 파일이 남는 한 부차 파일은 slot을 받지 않는다. overview 조사도 같은 분류로 순회한다. 부차 파일이 없는 저장소는 순서가 이전과 같아 회귀 집합의 요청이 바이트 단위로 같다.
4. **범위 산출물 0.2와 builder 8.** 범위 산출물은 파일마다 분류·순위·이유를 싣는다(0.1도 계속 읽는다). 장부는 모듈 `class`, `files_secondary`, `files_secondary_sent`, `files_secondary_not_reached`, `primary_slots_budget_exhausted`를 더한다. 같은 입력에서 장부·종합 수·공백·먼저 볼 항목이 달라지므로 A37 7과 같은 이유로 builder를 8로 올렸다.
5. **요약 보기는 렌더링이다.** Markdown·HTML의 기본을 요약 보기(`detail=summary`)로 하고 `detail=full`은 이전 배치와 바이트가 같다. 요약은 저장 본문·digest·JSON을 바꾸지 않으므로 builder를 올리지 않았고 이전 리비전도 같은 요약으로 보인다. 보고서 본문에 요약을 저장하는 안은 같은 사실을 두 번 저장하고 표시 규칙을 바꿀 때마다 builder를 올려야 해서 채택하지 않았다. 요약의 경로 판단은 경로 규칙만 쓴다(생성 파일 표지는 보고서가 읽지 않는다). 웹 화면은 같은 묶음을 쓰고 전체 행은 펼칠 때만 그린다.
6. **호출 안내.** "더 나은 결과를 얻으려면"은 장부로 필요한 상한을 센다(`calls_used + 2 × (거절된 주요 slot − 1) + 6`, 형식 복구가 없을 때). slot 상한 밖 파일은 상한을 올려도 닿지 않으므로 따로 적는다.

[모델 검토](REVIEW.md#검토-우선순위) · [보고서](REPORT.md#내보내기-상세도)

**검토 범위의 줄 단위 기록.** 범위 산출물 0.3은 A45의 분류를 유지하면서 각 모듈에 첫 원문 발췌를 배정한 뒤 남은 파일과 줄을 채운다. 문서 계약용 발췌를 먼저 보낸 파일도 나머지 줄을 검토할 수 있다. slice를 시작할 때 조사와 후보 확인에 한 호출씩을 남기고 형식 복구도 같은 attempt 상한을 사용한다. 보고서 builder 16은 기존 범위 산출물을 계속 읽으며 새 산출물에서 요청 범위·조사 응답이 수락된 범위·후보 확인 근거를 따로 센다. 모델 요청과 검토 결과의 범위를 재현 가능한 기록으로 보여 주기 위한 결정이다. [모델 검토](REVIEW.md#모듈-단위-검토-분할) · [보고서](REPORT.md#모듈별-검토-장부)

**확장 코드 검토.** 실행 범위에 선택을 고정하고, 노드 운영자가 호출 상한을 높이면 일반 모드보다 넓은 원문 범위를 처리한다. 노드 설정만으로 작업 키를 늘리면 낮은 상한의 노드에서 재시도할 때 이전 작업 행이 남을 수 있다. 선택한 범위와 스냅샷에서 작업 키를 정하고 노드 상한은 실행 승인에 적용해, 같은 입력의 재시도와 기본 호출 비용을 보존한다.

**A46 — 개인 모드의 GitHub token, pull request 분석, 결과 댓글.** (기록 2026-11-20) REQ-024/025, NFR-006과 TC-227~236에 대해 다음을 확정한다. 소유자는 GitHub App을 등록하지 않고 자기 컴퓨터에서 비공개 저장소와 pull request를 분석하고 결과를 pull request에 남기려 한다.

1. **설정 없는 token.** 개인 모드의 `codeye up`이 `GH_TOKEN`, `GITHUB_TOKEN`, `gh auth token --hostname github.com` 순으로 token을 찾고 `GET /user`로 확인해 `<state>/secrets/github.json`(0600)에 둔다. 모델 키(A39 3)와 같은 자리와 규칙이다. 설정 파일·argv·로그·보고서·감사 detail·DB에는 넣지 않고, `up` 출력과 `GET /setup`은 있음·계정·출처·이유만 보인다. 이미 로그인한 gh를 그대로 쓰면 사용자가 할 일이 없고, App 등록은 한 사람의 컴퓨터에 과하다. `"github": {"enabled": false}`가 발견을 끈다. 서버 모드는 token을 찾지 않는다(아래 6).
2. **token은 github.com과 두 경로에만.** 워커는 파일 경로만 받고 fetch마다 읽어 github.com 요청의 HTTP header로만 보낸다. header는 git 환경변수(`GIT_CONFIG_COUNT`의 `http.https://github.com/.extraHeader`)로 가서 URL·argv·작업 사본에 남지 않는다. credential helper를 여는 안은 사용자 설정의 helper를 부르게 되고 A16의 "사용자 Git 설정 차단"과 맞지 않아 택하지 않았다. API client는 redirect를 따르지 않고 다른 origin의 page 주소를 쓰지 않는다. 분석기와 모델은 token을 받지 않는다.
3. **pull request는 run에 한 번 고정한다.** controller가 run을 넣을 때 GitHub API로 base/head SHA, head 저장소, 변경 파일·상태·변경 줄을 읽어 `runs.pull_request`(migration 12, jsonb, 바꾸지 않음)에 쓴다. 노드는 `refs/pull/N/head`를 받아 고정 SHA를 확인한다. 노드가 GitHub API를 부르게 하면 token이 API용으로도 노드에 가고 run의 사실이 attempt마다 달라질 수 있다. idempotency digest는 보낸 body만 다룬다(같은 키의 반복이 GitHub 상태에 따라 충돌로 바뀌지 않게).
4. **변경 파일이 먼저, 전체를 같은 깊이로 봤다고 하지 않는다.** 검토 순서에서 tier(변경 → 같은 폴더 → 나머지)를 A45의 분류·순위보다 앞에 둔다. 그래서 pull request가 fixtures의 파일만 바꿨어도 그 파일이 먼저다. pull request가 아닌 run은 tier가 없고 계획이 이전과 같다(slice 계획 시험이 확인한다. 회귀 집합의 요청 dump 비교는 이 변경에서 실행하지 않았다). 보고서 builder 9는 `pull_request` 절에서 발견·진단을 변경된 줄·변경 파일·기존 코드로 나누고, patch가 없는 파일은 파일 단위로 센다고 적는다. 요약은 "저장소의 나머지는 같은 깊이로 검토하지 않았을 수 있다"고 쓴다.
5. **결과 댓글은 선택, 하나, 되돌아가지 않음.** 기본 끔이고 프로젝트마다 기억한다(`analysis.comment_on_pull_request`). 보고서 게시 transaction이 outbox 행을 만들고 controller가 lease로 게시한다. 댓글은 token 계정이 쓴 marker 댓글 하나를 고친다(다른 사람이 붙인 marker는 무시). publication version은 run 생성 시각(마이크로초)이고, 같은 pull request의 더 늦은 run이 게시했거나 GitHub의 댓글 version이 더 크면 `superseded`다. 실패는 run의 댓글 상태로만 남고 분석 상태를 바꾸지 않는다. 본문은 구조화된 보고서에서만 만들고 코드·도구 원문·증거·비밀정보를 싣지 않으며, `&`를 먼저 escape하고 mention·issue 참조·자동 링크를 끊는다. dry run(`--dry-run-comment`, 화면의 미리 보기)은 같은 렌더러로 GitHub에 쓰지 않는다.
6. **서버 모드는 그대로.** 여러 사람이 쓰는 설치의 계획은 GitHub App과 webhook이다. 한 사람의 token을 서버가 모든 사용자에게 쓰게 하면 권한 경계가 그 사람의 권한이 된다. 서버 모드의 pull request 요청은 `PULL_REQUEST_UNSUPPORTED`다. pull request를 주기적으로 확인하는 polling은 만들지 않았다. 새 push는 사용자가 다시 요청하고, 그 run의 비교 기준은 같은 pull request의 이전 run이다.
7. **fork의 pull request.** 개인 모드에서는 사용자가 주소를 직접 주므로 외부 fork도 같은 정책으로 분석한다. 저장소 코드를 실행하는 분석은 Git 프로젝트에서 기본 끔(A40 5)이라 자동으로 실행되지 않는다. App의 자동 이벤트에 대한 "fork는 Native 실행을 자동 승인하지 않음"(로드맵)은 그대로다.

[GitHub 연결](GITHUB.md) · [보고서](REPORT.md#pull-request-보고서) · [모델 검토](REVIEW.md#검토-우선순위) · [보안](SECURITY.md)


**A42 — 의존성 받기.** (기록 2026-11-19) REQ-004/014/015, NFR-006과 TC-194~199에 대해 다음을 확정한다.

1. **받아서 분석한다.** 분석기가 import를 풀지 못하면 타입 검사가 실패하고(`dependency_unavailable`) 그 모듈의 정적 분석은 비어 있다. 운영자가 미리 캐시를 채우게 하는 대신 분석 전에 모듈마다 의존성을 받는다. 분석기는 그 뒤에도 오프라인(`GOPROXY=off`)으로 실행하고 받은 캐시만 읽는다. 받는 단계와 읽는 단계를 나눠, 받기가 실패해도 분석기의 실행 경로와 실패 사유는 받기가 없을 때와 같다.
2. **선택은 둘.** 프로젝트 선택 `fetch_dependencies`(기본 켬, 로컬·Git 모두)와 노드 운영자 스위치(`--dependency-fetch`, 개인 모드는 켬)가 둘 다 켜져야 한다. 분석 품질을 기본으로 두고, 네트워크 접속을 노드 운영자가 끌 수 있게 했다. 빌드 스크립트와 달리 Git 저장소도 기본 켬이다. 받기는 저장소 코드를 실행하지 않고 go.sum으로 검증한다. 남는 영향은 모듈 이름이 proxy에 알려지는 것이다([보안](SECURITY.md#소스와-네트워크)).
3. **저장은 꺼짐일 때만.** 저장된 선택을 읽는 쪽은 필드를 엄격히 읽는다. 새 필드를 꺼짐일 때만 쓰고 없으면 켜짐으로 읽어, 이전 바이너리도 켜짐인 기록을 읽는다. 꺼짐 기록은 이전 바이너리에서 "모두 끔"이 된다. 이 경우가 생기면 바이너리를 맞춘다.
4. **계획 위치.** `deps.Wrap`을 탐색과 검토 사이에 둔다. 검토 역할은 정적 handler의 계획만 보므로 검토 요청 바이트가 바뀌지 않는다. 꺼져 있으면 task를 하나도 계획하지 않아 계획과 보고서가 받기 이전과 같다. task key 접미사는 분석기의 모듈 key를 따른다. 그래서 분석기는 자기 key로 기록을 찾고 받는 디렉터리와 분석 디렉터리가 같다.
5. **필수가 아니다.** 받기 task는 `required=false`다. 레지스트리가 느리거나 실패하면 그 task만 끝나고 분석은 계속한다. 판정 규칙은 그대로다. 받지 못해 분석기가 실패하면 그 분석기 task가 판정에 반영된다. 받기 실패를 따로 판정에 넣으면 같은 원인을 두 번 세게 된다.
6. **거부는 될 수 없는 것만.** lockfile을 미리 훑어 레지스트리 밖 출처를 거부하지 않는다. 받는 도구가 받을 수 있는 만큼 받고 실패한 항목과 사유를 남긴다(`partial`). 거부는 동작할 수 없는 경우(받는 도구 없음, snapshot 밖 `replace`)뿐이다.
7. **Go는 사본 go.mod로 받는다.** `-modfile`로 task 디렉터리의 go.mod·go.sum 사본을 쓰는 것을 측정으로 확인했다(사본은 `.mod` 확장자가 있어야 한다). 실행 사본과 snapshot의 go.mod·go.sum이 그대로이므로 go vet의 drift 검사가 유지된다. 받는 동안 사본 go.sum이 바뀌면 go.sum에 없던 항목이 있다는 뜻이고, 분석기는 `-mod=readonly`라 그 모듈을 쓰지 못한다. 그래서 `go_sum_incomplete`로 실패로 둔다.
8. **운영자 Go 설정을 따른다.** 개인 모드는 에이전트 시작 때 사용자 `go env`의 `GOPROXY`·`GOSUMDB`·`GOPRIVATE`·`GONOPROXY`·`GONOSUMDB` 중 기본값과 다른 것을 읽어 넘긴다. 서버 모드는 플래그로 준다. 비공개 모듈은 공개 proxy에 묻지 않는다. 비공개 모듈은 `file://` 출처를 포함한 모든 proxy를 건너뛰므로, 운영자 캐시에 이미 있는 것을 받기 캐시로 복사해 쓰고 없으면 `private_module_not_fetched`로 남긴다. VCS 직접 접근(`direct`)은 열지 않는다. 저장소가 정한 주소로 git을 실행하게 되기 때문이다.
9. **크기는 soft 제한.** 생태계 캐시 디렉터리 전체(압축 파일과 푼 트리)를 2초마다 잰다. 정확한 상한은 OS 수준 quota가 필요하고 Native 실행에서는 둘 수 없다. 같은 캐시를 쓰는 다른 워커의 내려받기도 함께 센다.
10. **공유 캐시는 지우지 않는다.** 받은 캐시는 run이 끝나도 남겨 다음 run이 다시 받지 않게 하고, cache 저장 영역에 센다. 자동 정리는 하지 않는다(저장 영역의 다른 데이터와 같은 이유).
11. **보고서 builder 7.** 환경 절에 `dependencies`를 더하고 공백 세 가지(`dependencies_not_prepared`, `dependencies_not_fetched`, `dependency_versions_not_pinned`)를 더한다. 필드는 의존성 task가 있을 때만 있다. builder 버전은 올린다. 같은 사실에서 공백이 달라질 수 있어(`dependencies_not_fetched`) 이전 builder와 구분해야 하기 때문이다.

[아키텍처](ARCHITECTURE.md#의존성-준비) · [분석기](ANALYZERS.md#go-의존성-받기)

**A41 — 실제 저장소에서 한 단위가 작업 전체를 실패시키지 않게.** (기록 2026-11-19) REQ-007/008/009/013/014/015/031, NFR-006/008과 TC-189~193에 대해 다음을 확정한다. A28 7과 A37 5의 `secret_screen_failed` 건너뛰기를 바꾼다.

1. **작업 사이 되돌리기.** 한 attempt의 작업은 작업 사본 하나를 차례로 쓰므로, Rust build script가 고쳐 쓴 소스가 뒤의 lizard·jscpd·gitleaks를 `workspace_drift`로 실패시켰다(`fixtures/rust/drift`, 실측). 워커가 작업마다 사본을 스냅샷 내용으로 되돌린다. 작업마다 새 사본을 복사하는 안은 큰 저장소에서 작업 수만큼 복사가 늘고, 분석기마다 drift를 무시하는 안은 manifest 파일이 바뀐 사본을 분석하게 되므로 채택하지 않았다. 바뀐 파일은 stamp(크기·수정 시각·권한, Linux inode·ctime)로 찾고 달라진 것만 hash로 확인해 다시 쓴다. 숨김 이름·`node_modules`·`vendor`·`testdata`는 분석기가 소스로 보지 않고 준비한 의존성이 놓이므로 지우지 않는다. 자기 실행 중에 사본을 바꾼 작업은 그대로 `workspace_drift`다.
2. **쓸 수 없는 선별은 미선별.** 비밀값 작업이 실패하거나 부분 결과이면 검토 전체가 건너뛰어져 실제 저장소에서 검토 70개가 실행되지 않았다(실측). 소유자 결정으로 이를 미선별과 같이 다룬다. 기본 읽기 필터만 거친 입력을 보내고 기록·보고서가 `model_input_not_secret_screened`와 쓸 수 없던 작업·사유를 밝힌다. 다만 읽을 수 있는 결과가 보고한 파일(지금까지 읽은 결과와 해석되는 실패·부분 envelope의 관찰 경로)은 계속 뺀다. 아무것도 읽을 수 없을 때만 빼는 파일이 없다. `secret_screen_failed`는 이전 worker의 기록을 읽기 위해서만 남는다. 보고서 builder 버전은 그대로다. 저장된 보고서 바이트는 바뀌지 않고 표시 문구만 상태에 따라 고른다.
3. **해석하지 못한 파일만 뺀다.** 파일마다 따로 해석하는 도구(ruff·mypy·pyright·bandit, ESLint)는 구문 분석하지 못한 파일을 처리 파일에서 빼고 `unparsable_files_not_analyzed`를 남긴 채 성공한다. 위치가 있는 구문 오류는 파일의 관찰 하나다. mypy는 첫 구문 오류에서 멈추므로 그 파일을 빼고, 남은 파일이 import해도 멈추지 않게 그 모듈을 `follow_imports = skip`으로 두고 다시 실행하며(최대 32회) 재실행은 작업 제한시간의 남은 시간만 쓴다. 파일 이름은 대상 속성 `unparsable_files`에 남는다. bandit은 위치를 주지 않아 관찰로 이름을 남길 수 없기 때문이다. 다른 parser로 미리 거르는 안은 그 문법 판정이 mypy 대상 버전과 다를 수 있어 채택하지 않았다. 프로그램·번역 단위·패키지를 함께 검사하는 도구(tsc, cppcheck·clang-tidy, go vet·Staticcheck, cargo)는 바꾸지 않았다. tsc는 구문 오류가 하나라도 있으면 타입 검사를 하지 않고 파일을 빼도 import로 다시 들어오며, C/C++ 단위 실패는 대개 빌드 설정 문제이고 cppcheck의 같은 분류에 도구 내부 오류가 섞여 있으며, Go·Rust는 컴파일하지 못한 패키지에 기대는 패키지의 결과도 불완전해 단위만 빼는 판정을 따로 정해야 하기 때문이다.

[분석기](ANALYZERS.md) · [모델 검토](REVIEW.md#모델-입력의-비밀값-선별)

**A60 — SARIF 입력 어댑터와 CODEYE 규칙의 Opengrep 파일 안 taint 팩.** (기록 2026-11-25) REQ-007/008/012/013, NFR-006과 TC-289~291·304~306에 대해 다음을 확정한다. [분석기](ANALYZERS.md#설계-계약미구현)의 설계 계약 두 항목(SARIF 입력 어댑터, 승인된 로컬 패턴 규칙)을 구현으로 옮긴다.

1. **SARIF는 팩 안의 입력 형식이다.** 공통 관찰 모델로 옮기는 어댑터(`internal/worker/analysis/sarif`)는 팩이 실행한 도구의 출력만 읽는다. 다른 곳에서 만든 SARIF를 올려 결과로 받는 경로는 만들지 않았다. 외부 결과를 받으면 실행 기록·규칙 문맥·원시 stream 근거가 없는 관찰이 생기고, 기존 CI 결과 수집을 하지 않는다는 제품 방향과 맞지 않는다. 모델링한 부분집합 밖의 입력은 형태 오류이며 0건이 아니다.
2. **엔진은 Opengrep 2.0.0(LGPL-2.1), 규칙은 CODEYE가 새로 쓴다.** 규칙 팩 `codeye-taint`(지금 v2)는 여섯 언어의 요청 입력 출발점과 명령·경로·SQL·SSRF·역직렬화·코드 평가·HTML 출력 위험 호출만 담는다(35개). Semgrep 레지스트리 규칙은 Semgrep Rules License v1.0이라 쓰지 않았고, 라이선스를 확인하지 않은 규칙 집합도 쓰지 않았다. 바이너리는 저장소에 넣거나 내려받지 않고 운영자가 설치하며, 없으면 `tool_not_configured`다.
3. **파일 안 흐름만 주장한다.** `--taint-intrafile`만 켜고 `--enable-interfile`은 켜지 않는다(2.0.0에 이 스위치가 있음을 확인했다). 파일 사이 데이터 흐름을 분석했다고 표시하지 않고 `intra_file_flows_only`·`request_input_sources_only`를 항상 남긴다.
4. **SARIF가 근거, JSON 사본은 대조.** 한 번의 scan이 stdout에 SARIF를, `--json-output`으로 scratch에 JSON을 쓴다. SARIF에는 검사한 파일 목록이 없고 오류 경로가 문구 안에만 있으므로, 처리 파일과 파일별 오류는 JSON 사본에서 읽고 결과 집합을 서로 대조한다. 두 번 실행하는 안은 시간이 두 배이고 두 실행 사이에 결과가 달라질 수 있어 채택하지 않았다. 넘긴 파일 하나에 대한 오류가 있으면 수준·유형과 관계없이(일부만 해석, 전혀 해석 못 함, 규칙 제한시간, 모르는 유형 모양) 그 파일을 처리 파일로 주장하지 않고, 작업은 실패시키지 않는다. 파일 하나 때문에 선택 분석기 전체를 잃지 않으면서 깨끗하다고 과장하지도 않는다. `executionSuccessful`은 문법 오류가 있어도 true라(측정) 완전성의 근거로 쓰지 않는다.
5. **규칙 문맥.** 파일을 명시해 넘기므로 저장소 `.semgrepignore`·`.gitignore`가 적용되지 않는다(측정: 디렉터리 대상은 적용, 파일 대상은 미적용). 그래서 `repository_config=overridden`이다. `nosemgrep`·`nosem`은 도구가 적용하고 SARIF가 알리므로 `source_suppressions=reported`다.
6. **흐름 단계는 관련 위치다.** `--dataflow-traces`의 단계를 새 관련 위치 종류 `tool_flow_step`으로 보고서까지 싣는다. 관련 위치를 싣는 분석기 목록(보고서 builder·validator, 웹 parser, 번들 검사)에 `any.opengrep`을 더했다. 단계 문구는 고정 문장으로 만들어 코드를 인용하지 않는다. 원시 SARIF에는 소스 조각이 남으므로 `tool_output_holds_source_text`를 기록한다.
7. **규칙 설명은 한 문단, 제목은 첫 문장.** 규칙마다 위험한 이유와 고치는 방법을 담은 한국어 설명(CWE 포함)을 규칙 설명 표에 둔다. 진단 제목에는 첫 문장만 쓴다(Go 보고서와 웹 모두). 기존 설명은 한 문장이라 제목이 바뀌지 않는다. 결함 후보의 영향은 설명의 앞 두 문장, 개선 방향은 나머지 문장이다. 이 문구들은 고정 문구라 코드 없는 보고서도 그대로 싣는다.
8. **엔진 중복.** bandit, ESLint 기준·type-aware, go vet·Staticcheck·errcheck, SpotBugs, clang-tidy(`bugprone-command-processor` = cert-env33-c), cppcheck를 같은 fixture에 실행했다. 모든 규칙에 다른 도구가 보고하지 않는 변형이 있어 규칙을 하나도 빼지 않았다. 같은 줄의 두 보고는 각자 관찰로 남는다([엔진 중복](ANALYZERS.md#엔진-중복)).
9. **측정.** 실제 프로젝트 결함 집합 dev 분할 11건의 분석기만 실행에서 Opengrep은 모든 사례의 범위 파일(합계 509개)을 끝까지 검사했고 진단은 0건이었다. 도구 진단의 결함 줄 적중(±2줄)은 전후 모두 1/11이다. 결과가 나오도록 규칙을 사례에 맞추지 않았다. 이 집합에서는 품질 향상이 측정되지 않았다. 이 측정은 v1 규칙이고 v2로는 다시 재지 않았다.
10. **규칙은 분할한 측정으로만 고친다.** 레이블 벤치마크(OWASP BenchmarkJava·BenchmarkPython, Juliet C/C++)와 공개 웹 애플리케이션을 결과를 보기 전에 개발·보고 전용으로 나눴다. 규칙은 개발 부분에서만 고쳤고, 고친 규칙이 생기면 팩 버전을 올린다(v2). 새 출발점·위험 호출·정리 함수마다 양성·음성 fixture를 둔다. 규칙을 고치는 동안 보고 전용 집계와 애플리케이션 진단이 함께 보였고, BenchmarkPython의 홀수 사례 하나와 Juliet C/C++의 홀수 변형을 열어 보았다. 이는 분할 위반이다. 그래서 그 자료를 모두 개발 숫자로 내렸다. 대신 규칙을 마지막으로 고친 뒤 처음 보는 Juliet Java 1.3과 애플리케이션 아홉 개를 최종 보고 전용 자료로 따로 정했다. 함께 정한 h2o는 첫 실행 뒤 C 규칙이 바뀌어 개발 숫자로 센다. 보고 전용 자료는 규칙을 고치는 동안 실행하지 않는다. 결과는 집계와 공개 프로젝트 이름으로만 [측정](ANALYZERS.md#opengrep-규칙-측정)에 둔다.
11. **어댑터는 쓰는 것만 검사하고, 바꿀 수 있는 것은 거부한다.** 쓰지 않는 문구의 내용 검사로 civetweb 스캔 전체를 잃었으므로 쓰지 않는 문구는 검사하지 않는다. 대신 해석을 바꿀 수 있는 입력은 거부한다. 대소문자만 다른 키(Go JSON 디코더가 같은 멤버로 읽는다), 허용 기준 ID를 다시 정의한 `originalUriBaseIds`, 팩과 다른 `columnKind`, 시작 줄 없는 위치가 그렇다. 열 단위는 도구가 적지 않으므로 팩이 측정값(Opengrep은 바이트)으로 정한다.
12. **선택은 불러온 규칙 파일이다.** `rule_pack.selection`은 그 실행이 불러온 규칙 파일만 적는다. 규칙 파일 전체를 적으면 Python만 있는 저장소와 Go만 있는 저장소의 실행이 같은 규칙 문맥으로 보인다.
13. **분류와 기본 심각도.** A61의 표에서 Opengrep의 명령·SQL·경로·코드 평가·역직렬화·HTML 규칙은 `injection` 계열, SSRF는 `security_weakness` 계열이고, 규칙의 상한(`Cap`)으로 기본 심각도를 medium·low로 낮춘다. 실제 애플리케이션 27개의 진단 10건 중 실제 흐름이 0건이어서 계열 등급을 뒷받침하는 측정이 없기 때문이다. 상한을 올리려면 실제 애플리케이션의 보고 전용 근거가 있어야 하고, 검증이 지지한 분류 문제 묶음은 자기 심각도를 가진 모델 finding이 된다. 흐름 단계는 cppcheck·clang-tidy의 메모와 같은 경로(`relatedForModel`)로 해석 창과 분류 요청에 관련 위치로 간다. 분류 요청에는 묶음 자신의 문맥 발췌 안에 있는 단계만 간다. 같은 줄의 다른 도구 보고와는 A61의 병합 계열로 한 묶음이 된다. 엔진 중복에서 같은 줄을 보고한 SpotBugs의 경로·서블릿 XSS 검출기도 병합을 위해 `injection`으로 두되 표에 없던 때의 low를 상한으로 지킨다(SpotBugs 표 2). 다른 팩의 기본 심각도는 바꾸지 않는다. 도구 finding의 영향·개선 방향은 고정 규칙 설명이고 모델의 분류·검증 문구로 바뀌지 않는다.

[분석기](ANALYZERS.md#opengrep-패턴taint-팩) · [SARIF 입력 어댑터](ANALYZERS.md#sarif-입력-어댑터)

**A67 — GCC 분석의 복잡도 한도는 그 단위의 한계이고, 끝까지 분석한 단위를 실패로 만들지 않는다.** (기록 2026-11-26) REQ-007/008/012, NFR-006과 TC-320에 대해 다음을 확정한다. 실제 C 프로젝트의 분석기만 실행에서 GCC 작업이 모두 `gcc_analyzer_too_complex`로 실패했고, 끝까지 분석한 단위가 있어도 처리 파일이 0이었다([평가 결과](EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)).

1. **단위 상태.** `-Wanalyzer-too-complex`를 낸 단위는 `partial_too_complex`다. GCC는 한도에 걸린 지점의 경로만 더 따라가지 않으므로 그 단위에서 찾은 진단은 관찰로 남는다. 끝까지 분석하지 않았으므로 처리 파일은 아니다.
2. **작업 상태.** 끝까지 분석한 단위가 하나라도 있으면 작업은 성공이고, 한계 `gcc_analyzer_too_complex`와 `target.properties.units_too_complex`를 남긴다. 모든 단위가 한도에 걸리면 `failed / gcc_analyzer_too_complex`다. 관찰 envelope 계약은 처리 파일 없는 성공을 받지 않는다(아무것도 끝까지 분석하지 않은 깨끗한 결과로 읽히므로). Opengrep·gitleaks·lizard도 처리 파일이 없으면 성공하지 않는다. 이 계약은 바꾸지 않았으므로 번역 단위 하나짜리 C 프로젝트에서 그 단위가 한도에 걸리면 작업은 전처럼 실패한다. 다른 단위의 컴파일 실패·시간 초과·출력 오류는 그대로 작업을 실패시키고 그 사유가 앞선다.
3. **채택하지 않은 안.** (가) 한도에 걸린 단위를 처리 파일로 세는 안은 GCC가 끝내지 않은 범위를 주장한다. (나) 탐색 한도를 올리는 안(`--param analyzer-bb-explosion-factor`, `analyzer-max-svalue-depth`, `-fanalyzer-call-summaries`)은 같은 사례에서 한도 경고가 사라진 파일이 하나뿐이어서 GCC 기본값을 유지했다. (다) 이전처럼 작업 전체를 실패시키는 안은 끝까지 분석한 단위의 결과를 버린다.
4. **게시 규칙은 그대로다.** 메모리·`FILE` 누수, 이중 해제, 해제 뒤 사용, 널 역참조 계열 `-Wanalyzer-*` 열두 규칙을 더한 별도 규칙 팩 버전으로 같은 사례를 다시 쟀다. 더 나온 진단은 모두 시험 코드에 있었고 배포 코드에는 없었다. 시험 코드의 진단은 대부분 시험 framework의 단언 매크로가 실패 시 돌아오지 않는다는 것을 GCC가 모르는 데서 나온 오탐이었다. 배포 코드의 정밀도 표본이 없으므로(0건) 규칙 팩은 파일 디스크립터 일곱 규칙 v1로 두고 기본 심각도도 바꾸지 않았다.

[GCC 파일 디스크립터 검사](ANALYZERS.md#gcc-파일-디스크립터-검사)

**A68 — compile DB에 없는 C/C++ 소스에 다른 항목의 컴파일 인자를 빌려 주지 않는다.** (기록 2026-11-26) REQ-007/008, NFR-006에 대해 다음을 확정한다. compile DB 모드의 범위 안 소스 중 DB에 항목이 없는 것은 전과 같이 `not_in_compile_db`이며 처리 파일이 아니다.

1. **측정.** clangd 식 보간(같은 디렉터리와 가장 긴 공통 경로의 항목, 같은 확장자 우선)으로 C 사례 세 개의 빠진 소스에 인자를 만들어 cppcheck·clang-tidy를 제품 선택 그대로 실행했다. 빠진 소스는 대부분 시험 코드와 시험 framework에 딸린 예제였고, 빌린 인자로는 framework 헤더를 찾지 못해 그 대부분이 clang-tidy 컴파일 오류로 끝났다. 배포 코드 경로의 빠진 소스는 몇 개뿐이었고 컴파일되어 진단을 냈다. 그것은 꺼진 build 옵션의 소스, fuzz harness, 시험 프로그램처럼 구성한 build가 컴파일하지 않는 파일이다. 그 진단이 실제 문제인지의 표본은 읽지 않았다. 수치는 [평가 결과](EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)에 있다.
2. **이유.** compile DB는 프로젝트가 구성한 build가 무엇을 어떤 인자로 컴파일하는지의 근거다. 빌린 인자의 결과에는 그 근거가 없고, 시험 경로에서는 컴파일 오류만 늘었다. 배포 코드 경로에서 더 얻는 진단은 구성한 build 밖의 코드이고 정밀도의 근거가 없다. 빌린 인자의 관찰과 DB 근거의 관찰을 한 작업에 섞으면 처리 파일과 작업 상태의 뜻이 흐려진다.
3. **다시 볼 조건.** 넣는다면 같은 디렉터리의 항목만 빌리고, DB 근거의 작업 결과(상태·처리 파일·단위 상태)를 바꾸지 않는 별도 최선 노력 단계로 둔다. 배포 코드에서 그렇게 얻은 진단이 실제 문제라는 표본이 있을 때 한다.

[번역 단위 범위](ANALYZERS.md#번역-단위-범위와-생성-헤더)

**A69 — cargo check·clippy는 시험·벤치·예제 대상만 컴파일되지 않으면 그 종류를 빼고 다시 실행한다.** (기록 2026-11-26) REQ-007/008/012, NFR-006과 TC-322에 대해 다음을 확정한다. A22 10의 `--all-targets`는 기본 선택으로 유지한다. 실제 Rust 프로젝트의 분석기만 실행에서 cargo check·clippy가 `package_errors`로 실패했고, 원인은 안정 toolchain이 nightly 전용 벤치의 `#![feature]`를 거부한 것(E0554)이었다. 라이브러리와 바이너리는 컴파일되었는데 배포 코드의 결과가 실패한 작업에 갇혔다([평가 결과](EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)).

1. **조건.** 첫 실행이 exit 101이고 stdout을 끝까지 해석했으며, lint가 아닌 컴파일 오류의 대상 종류가 모두 `test`·`bench`·`example`이고, stderr가 다른 원인(toolchain, lockfile, 의존성, linker, manifest, build script, 문서 충돌)을 말하지 않을 때만 다시 실행한다. 대상 종류는 cargo JSON 레코드의 `target.kind`에서 읽고 stderr 문구로 추측하지 않는다.
2. **재실행.** 실패한 종류만 뺀 대상 플래그로 한 번만 실행하고, 결과는 재실행의 판정 그대로다. 새 target 디렉터리를 쓴다. 실패한 대상이 남긴 dep-info가 처리 파일로 읽히지 않게 하기 위해서다. 한계 `failing_target_kinds_excluded`와 `excluded_target_kinds`·`targets`·선택으로 무엇을 빼고 검사했는지 남긴다.
3. **채택하지 않은 안.** (가) 처음부터 `--lib --bins`만 검사하는 안은 컴파일되는 시험 코드의 진단과 처리 범위를 모든 프로젝트에서 잃는다. (나) nightly toolchain으로 바꾸는 안은 운영자가 정한 toolchain을 바꾸고 다른 결과를 낸다. (다) 첫 실행의 실패한 대상 오류를 성공한 envelope의 도구 오류로 싣는 안은 envelope 계약(성공에는 도구 오류가 없음)에 어긋난다. 첫 실행의 원시 stream은 실행 기록으로 남는다.

[Rust 실행](ANALYZERS.md#rust-실행과-lint-수준)

**A70 — SpotBugs 컴파일은 모듈 기술자를 빼고, 전이 classpath는 Java 의존성 받기로 미룬다.** (기록 2026-11-26) REQ-007/008/012/014, NFR-006과 TC-323에 대해 다음을 확정한다. 실제 Java 프로젝트의 분석기만 실행에서 SpotBugs가 `java_compilation_failed`로 실패한 원인은 classpath가 아니라 모듈 기술자였다. `module-info.java`를 다른 소스와 함께 넘기자 javac가 이름 있는 모듈로 컴파일하며 모든 파일을 `file should be on source path, or on patch path for module`로 거부했다([평가 결과](EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)).

1. **기술자는 컴파일하지 않는다.** 클래스는 이름 없는 모듈로 컴파일한다. 직접 의존성 JAR가 classpath에 있으므로 이름 있는 모듈에서는 읽히지 않는 JAR도 읽힌다. SpotBugs는 같은 바이트코드를 읽는다. 모듈 경계는 검사하지 않으며 한계 `java_module_descriptor_not_compiled`로 남긴다. 기술자만 있으면 컴파일할 것이 없으므로 `unsupported / java_production_sources_unselected`다.
2. **채택하지 않은 안.** 기술자가 있는 디렉터리를 `-sourcepath`로 주는 안은 이 사례에서도 컴파일되었으나, 모듈이 `requires`하는 다른 모듈을 `--module-path`로 줘야 하고 classpath의 직접 의존성 JAR가 이름 있는 모듈에서 보이지 않는다. 지금의 classpath 계약(직접 의존성만, 카탈로그로 검증)과 맞지 않는다.
3. **전이 classpath의 범위.** A42~A44의 틀로 넣는다면 `deps.java` 받기 작업(필수 아님, 프로젝트 선택과 노드 스위치가 모두 켜져야 함, 받은 저장소는 Maven 저장소 배치의 공유 캐시)이 저장소 코드를 실행하지 않고 POM을 읽어 의존성을 푼다. 이를 위해서는 부모 POM 사슬, `import` 범위 BOM과 `dependencyManagement`, 속성 치환, 범위(`compile`·`provided`·`runtime`), 제외와 `optional`, 가까운 쪽이 이기는 버전 조정, 버전 범위와 relocation을 Maven과 같게 구현해야 한다. JDK·OS로 켜지는 profile은 평가하지 않는 한계로 남는다. lockfile이 없으므로 고정 근거는 저장소의 체크섬뿐이고 `dependency_versions_not_pinned`가 된다. Gradle은 Gradle을 실행하지 않고는 풀 수 없어 리터럴 선언과 버전 카탈로그까지만 다룬다. 받기 기록 schema·보고서 공백·분석기 연결을 함께 바꾸는 큰 변경이라 이 결정에서는 구현하지 않는다.
4. **측정이 말하는 우선순위.** 이 집합의 Java 사례에서는 직접 의존성만으로 인한 컴파일 실패가 없었다. 기술자를 뺀 뒤 SpotBugs 작업이 모두 컴파일되었다. 전이 classpath는 실제 프로젝트에서 그 때문에 실패하는 측정이 생길 때 다시 본다.
5. **범위 밖 보고는 따로 센다.** 위치를 연결하지 못했다고 센 SpotBugs 보고의 대부분은 경로 범위 밖에 있는 같은 모듈 운영 소스의 보고였다. 그 소스는 컴파일 문맥으로만 넘기고 근거는 선택한 소스에만 연결하므로 관찰로 만들지 않는 것이 계약이다. 위치 실패와 섞이지 않게 `java_findings_outside_scope`로 따로 세고 `observations_outside_scope_omitted`를 남긴다(Rust와 같은 한계 코드). 범위 밖 보고를 관찰로 싣는 안은 사용자가 고른 범위를 넘어 발견을 게시하므로 채택하지 않았다. 남은 위치 없는 보고는 클래스·메서드 수준이고 대부분 낮은 우선순위의 한 규칙이어서, 메서드 줄로 위치를 대신 잡는 변경은 정밀도 근거가 생길 때 한다.

[Java 팩](ANALYZERS.md#java-팩) · [Java 로컬 클래스패스](ANALYZERS.md#java-로컬-클래스패스)

**A71 — cargo doc은 라이브러리 이름이 겹치는 패키지 쌍에서 더 깊은 쪽을 빼고 다시 실행한다.** (기록 2026-11-26) REQ-007/012, NFR-006과 TC-327에 대해 다음을 확정한다. A69와 같은 방식으로 재실행한다. 실제 Rust workspace에서 rustdoc 작업이 `doc_output_collision`으로 실패했다. C API 래퍼 패키지가 본 패키지와 같은 라이브러리 이름을 써서 cargo가 workspace 전체의 문서화를 거부했다([평가 결과](EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)).

1. **조건.** 첫 실행이 exit 101이고 stream을 끝까지 받았으며, stderr가 출력 이름 충돌만 말하고(toolchain, lockfile, 의존성, linker, manifest, build script, 컴파일 오류가 없음) 충돌한 패키지 쌍을 cargo 문구에서 읽을 수 있을 때만 다시 실행한다.
2. **뺄 패키지.** 각 쌍에서 manifest 디렉터리가 더 깊은 패키지를 뺀다. 깊이가 같으면 이름 순서가 뒤인 것을 뺀다. 저장소 루트의 패키지가 보통 본 라이브러리이고 하위의 같은 이름은 래퍼라는 관찰에 따른 규칙이며, 결정적이어서 같은 입력에서 같은 패키지를 뺀다.
3. **기록.** 한계 `doc_colliding_packages_excluded`, `excluded_packages`, 선택의 `--exclude`로 무엇을 빼고 문서화했는지 남긴다. 채택하지 않은 안은 패키지마다 따로 문서화하는 것이다. 같은 출력 경로를 쓰므로 실행마다 target 디렉터리를 나눠야 하고, 실행 수가 패키지 수만큼 는다.

**A117 — head 비밀정보 검사는 보통 검사 뒤에 읽음 표지를 붙인 겹치는 조각 사본을 한 번 더 검사하고, 읽었다고 보인 파일만 모델 입력이 될 수 있다.** (기록 2026-12-04) REQ-008·011·015·031과 TC-820~840에 대해 다음을 확정한다. A116 2-2의 "버린 안: 큰 파일을 겹치는 조각으로 나눠 검사하는 방법은 가장 긴 규칙 일치의 길이를 증명할 수 없어서 쓰지 않았다"를 head 검사에 한해 이 결정으로 바꾼다. 그 문장이 맞았던 부분(길이에 상한이 없는 규칙이 있다)은 아래 3의 남는 한계로 적는다. merge base 검사는 그대로다(9).

1. **문제.** gitleaks 8.30.1은 파일을 조각으로 읽고(100,000바이트를 읽은 뒤 빈 줄까지 최대 25,000바이트 더) 조각 경계에 걸친 일치를 보고하지 않는다. 그리고 기본 allowlist 경로, 내용으로 이진·압축으로 본 파일, 열지 못한 파일을 아무 말 없이 건너뛰고 깨끗한 검사처럼 끝난다. head 검사는 둘 다 막지 않아서, 약 100 KB를 넘고 경계 근처에 빈 줄이 없는 파일의 경계에 걸친 자격증명과 gitleaks가 읽지 않은 파일의 글은 비밀정보로 가려지지 않고 모델 입력이 될 수 있었다.
2. **읽음 증명 검사.** gitleaks task는 보통 검사(범위 루트마다, 관찰의 원천, 바뀌지 않음)를 마친 뒤 범위의 비어 있지 않은 UTF-8 텍스트 파일(NUL 없음) 전부를 스냅샷 manifest의 SHA-256으로 확인한 바이트에서 task scratch의 사본 트리로 옮겨 한 번 더 검사한다. 작업 사본과 스냅샷은 고치지 않는다. 사본은 파일마다 하나 이상의 **조각**이다. 조각은 줄 단위로 자르고 많아야 99,952바이트이다(표지 줄을 더해 100,000바이트 이하, A116 2-2의 한 조각). 조각 [a, b)는 99,952바이트 안에 드는 만큼의 줄을 담는다. 다음 조각은 a 뒤의 줄 [u, v) 가운데 v−1+32,768(`pieceOverlap`) 이후의 첫 줄 시작(없으면 파일 끝)이 b 이하인 마지막 줄의 끝 v에서 시작한다. 그래서 이어지는 조각은 적어도 32,767바이트를 겹친다. 한 조각에 드는 파일은 조각 하나다. 조각마다 끝에 A116 2-1의 읽음 표지 한 줄을 붙이고, 설정은 보통 검사의 설정에 표지 규칙 하나를 더한 것이다. 파일은 모든 조각의 표지가 그 조각의 마지막 줄로 보고됐을 때만 읽은 것이다. 조각을 이렇게 자를 수 없는 파일은 검사하지 않고 읽지 않은 파일이다(`line_too_long_for_pieces`). 정확한 조건은 어떤 줄 [u, v)에서 v−1+32,768 이후의 첫 줄 시작(없으면 파일 끝)이 u보다 99,952바이트 넘게 뒤에 있는 것이다. 이때 그 줄의 끝에서 시작하는 32,768바이트 이하의 여러 줄 일치를 통째로 담는 줄 단위 조각은 한 조각에 들지 않으므로 어떤 자르기로도 3의 범위를 지킬 수 없다. 이 조건이 거짓이면 위 자르기는 언제나 끝난다(`TestPiecesHoldEveryShortOrSingleLineMatch`가 무작위 파일에서 이 조건과 결과가 같음을 본다). 대략 줄바꿈을 포함해 67,185바이트를 넘는 줄 뒤에 글이 32,767바이트 넘게 더 있으면 이 조건이다(바로 앞 짧은 줄의 자리에 따라 몇 바이트 다르다). 조각에 들지 않는 67,185~99,952바이트의 줄도 여기에 들고, 이 경우는 모델 입력에서 빼는 쪽으로만 틀린다.
3. **증명할 수 있는 범위와 남는 한계.** 조각이 줄 단위이고 2의 규칙으로 다음 조각의 시작을 정하므로, 원문 위치 s에서 시작하는 일치는 s 이하에서 시작하는 마지막 조각 안에 다음 둘 중 하나면 통째로 든다. 시작한 줄에서 끝나는 일치(길이와 상관없음), 또는 길이가 32,768바이트 이하인 일치. 해독한 글의 일치는 그 글을 해독한 원문 구간으로 센다. CODEYE 설정(기본 규칙 222개 중 정규식 221개)을 정규식 구문 트리로 재면 줄바꿈을 지날 수 있는 규칙은 162개이고, 그중 길이 상한이 있는 것은 모두 1,213바이트 이하다(가장 긴 것 `grafana-api-key`). 상한이 없이 여러 줄을 지날 수 있는 규칙은 12개다: `private-key`(`[\s\S-]{64,}?`), `curl-auth-header`·`curl-auth-user`(최대 다섯 줄의 `.*`), `jwt-base64`(줄바꿈을 받는 `{40,}`), `kubernetes-secret-yaml`, `generic-api-key`, `jwt`, `facebook-page-access-token`, `flyio-access-token`, `freemius-secret-key`, `nuget-config-password`, `yandex-access-token`(뒤의 여덟은 `\s*` 같은 공백 반복이나 줄을 넘지 않는 긴 토큰 반복 때문이다). **남는 한계는 정확히 이것이다: 한 조각(99,952바이트)을 넘는 파일에서, 여러 줄에 걸치고 32,768바이트보다 긴 일치는 놓칠 수 있다.** 개인 키 블록은 RSA 16,384비트 PEM도 약 12.6 KB라 상한 안이다. 조각의 처음과 끝은 글의 처음과 끝이므로 `$`·`\z`는 조각 끝에서도 맞고, 그렇게 생긴 일치는 32,768바이트보다 길어 이 경계 밖의 것이며 더 많이 가리는 쪽으로만 틀린다. 같은 조각에서 같은 규칙의 다른 일치가 겹쳐 앞서고 그 일치가 entropy·allowlist로 버려지는 경우는 gitleaks의 보통 조각에도 있는 성질이라 따로 막지 않는다.
4. **탐지의 합치기.** 조각의 보고는 조각 첫 줄의 원래 줄 번호를 더해 원래 경로·줄로 바꾼다. 조각 k의 보고는 시작 줄이 조각 k+1의 첫 줄보다 앞일 때만 쓴다(마지막 조각은 모두). 그래서 위 경계 안의 일치는 그것을 통째로 담은 조각에서 한 번만 나온다. 표지 줄에서 시작하는 보고는 CODEYE가 붙인 글이라 버리고, 표지 줄로 이어진 보고는 끝 줄을 원문 마지막 줄로 잘라 탐지로 둔다. 기본 allowlist 밖 파일의 보고에는 저장소 `.gitleaksignore`를 보통 검사처럼 따른다. gitleaks의 지문(`<경로>:<규칙>:<시작 줄>`, 세 필드 항목의 경로는 `\`를 `/`로)과 같은 문자열이 그 파일을 담은 모든 검사 루트의 무시 목록에 있으면 버린다. 남은 보고는 (경로, 규칙, 시작 줄)로 보통 검사의 관찰과 하나씩 짝짓는다. 짝이 있으면 더하지 않되, 읽음 검사의 끝 줄이 더 뒤이면 그 관찰을 읽음 검사의 관찰(더 넓은 줄 범위, 읽음 검사 stdout을 가리킴)로 바꾼다. 마지막 줄이 보통 검사의 조각 경계에 걸친 일치를 보통 검사는 시작 줄에서 끝나는 것으로 보고하므로, 끝 줄까지 같아야 같은 일치로 보면 같은 비밀값이 두 번 남는다. 짝이 없는 보고만 관찰로 더한다. 바꾸지 않은 보통 검사의 관찰 ID·원시 참조는 그대로이고, 더한 관찰은 읽음 검사 실행의 stdout을 가리키며 경로·줄·규칙 순서로 정렬해 ordinal을 이어 붙인다. 그래서 한 조각 파일만 있는 프로젝트에서는 관찰이 같다.
5. **기본 allowlist 경로.** gitleaks가 읽지 않는 기본 allowlist 경로(`go.mod`·`go.sum`, lock 파일, `vendor/` 일부, `.svg` 등)의 텍스트 파일도 사본 트리에서 allowlist에 걸리지 않는 이름으로 검사한다(디렉터리를 버린 이름, `codeye-`를 앞에 붙인 이름, 뒤에 `.codeye`를 붙인 이름, 점을 `_`로 바꾸고 확장자를 붙인 이름, `codeye-screen`과 확장자 순으로, allowlist에 걸리지 않고 경로 규칙 다섯(`.php`, `.tf`·`.hcl`, `.yaml`·`.yml`, `nuget.config`, `.p12`·`.pfx`)의 판단이 원래 경로와 같은 첫 이름). 이 검사의 보고는 **선별에만** 쓴다. 규칙 팩이 일부러 빼는 경로이고 lock 파일의 hash처럼 거짓 탐지가 많아 보고서의 발견으로 내지 않는다. checksum manifest에서는 일반 규칙의 보고를 버린다. 설정(gitleaks 8.30.1 기본 규칙)에서 제공자의 토큰 형식이 아니라 키워드와 entropy로 맞히는 규칙은 `generic-api-key` 하나다(`GenericRules`). 이 규칙은 checksum의 hash에 맞는다. 예를 들어 `golang.org/x/oauth2 v0.21.0 h1:<hash>`는 `oauth2` 안의 `auth` 뒤에 `:`와 hash가 온다. checksum manifest는 기본 allowlist의 이름 가운데 패키지·판·hash 줄로 된 파일의 닫힌 목록이다(`HashManifests`): `go.sum`, `go.work.sum`, `package-lock.json`, `npm-shrinkwrap.json`, `yarn.lock`, `pnpm-lock.yaml`, `deno.lock`, `Pipfile.lock`, `poetry.lock`, `verification-metadata.xml`. 같은 allowlist의 `go.mod`, `go.work`, `vendor/modules.txt`, `gradle.lockfile`(checksum이 없다), `gradlew`·`mvnw`, `vendor/`·`node_modules/`·virtualenv `lib`·`dist-info`·`bower_components` 아래 파일, 이미지·글꼴·문서, `*gitleaks.toml` 등 나머지 기본 allowlist 파일은 모든 규칙으로 선별하고 보고가 있으면 모델 입력에서 뺀다. `uv.lock`, `Cargo.lock`, `composer.lock`, `Gemfile.lock`은 기본 allowlist에 없어 보통 검사가 모든 규칙으로 읽는다(그 hash에 일반 규칙이 맞으면 발견이 된다, 이전과 같음). 제공자 규칙(`aws-access-token`, `private-key` 등)의 보고는 어느 파일에서나 막는다. **남는 한계: 목록의 checksum manifest에 붙여 넣은 일반 모양 비밀값(키워드 뒤의 높은 entropy 값)은 찾지 않는다.** 이 결정 전에는 기본 allowlist 파일을 아예 검사하지 않았다. 저장소 `.gitleaksignore`는 이 선별에 쓰지 않는다. 선별은 발견을 만들지 않고 모델 입력에서 빼기만 하므로, 저장소가 준 무시 항목이 파일을 모델 입력으로 되돌리지 못하게 한다. 발견(보통 검사와 기본 allowlist 밖의 읽음 검사)에는 무시 항목을 따르므로 무시 항목이 숨긴 탐지의 파일은 모델 입력이 될 수 있다. 이것은 이전부터 보통 검사의 성질이고 바꾸지 않았다. 바꾸려면 gitleaks를 무시 목록 없이 한 번 더 돌려야 하고, 저장소가 받아들인 값이라는 지금의 규칙(ANALYZERS 선별의 한계)과 부딪친다. 선별에 걸린 파일은 보고서에 수(`flagged_default_allowlist`)로만 보인다. merge base 검사처럼 경로와 규칙 ID(값 없이)를 보이는 일은 남았다. 보고가 있으면 그 파일은 처리 파일이 아니며(`flagged_default_allowlist`) 모델 입력에서 빠진다. 읽었고 보고가 없으면 처리 파일이다(`screened_default_allowlist`). 맞는 이름이 없으면 읽지 않은 파일이다(`allowlist_name_unscreenable`). 버린 안: allowlist 경로를 모두 모델 입력에서 빼는 것은 Go 프로젝트마다 `go.mod`를 요청에서 빼므로(검토는 모듈 경로와 의존성을 `go.mod`에서 읽는다) 회귀 사례의 요청이 모두 바뀌고 검토 품질을 잃는다. 지금처럼 보내되 기록만 하는 것은 분석기가 읽지 않은 글을 보내는 것이다.
6. **처리 파일과 모델 입력.** 이 envelope의 `processed_paths`는 읽음 증명 검사가 읽었다고 보인 파일 가운데 위 5에서 선별에 걸리지 않은 것이다. 이전처럼 "UTF-8이고 allowlist 밖"이라는 추정으로 채우지 않는다. `target.properties.read_proof=marked_pieces`가 이 의미를 알린다. 검토의 선별(`screen.go`)은 완전히 성공한 비밀값 envelope가 `read_proof`를 가지면, 그 작업의 범위 안에서 비어 있지 않은 manifest 파일 가운데 `processed_paths`에 없는 것을 탐지 파일과 함께 모든 모델 입력에서 뺀다. 이유는 envelope의 단위 수(아래 7)와 검토 기록의 한계 `files_not_secret_scanned_withheld`로 남는다. 이 한계는 검토가 그런 파일의 글(코드 발췌, 문서, 관찰 메시지, 분류 계획, 계약 근거)을 요청에 넣으려다 뺐을 때 남고, 탐지된 위치가 함께 있으면 기존 `secret_files_withheld`가 앞선다. 이런 파일에서는 아무것도 탐지되지 않았으므로 탐지와 이유를 나눈다. 검토 범위 기록의 파일 이유는 `source_file_not_secret_scanned`(탐지 파일은 `secret_file_withheld`), PR 지운 줄의 이유는 `not_secret_scanned`(탐지 파일은 `secret_file`)이고 보고서·웹 문구도 따로 있다. 직접 읽기 도구의 거절 `secret_withheld`와 단서의 `lead_secret_withheld`는 "비밀정보 검사로 제외"라는 뜻이라 두 경우에 함께 쓴다. 이진·UTF-8이 아닌 파일도 처리 파일이 아니지만 검토는 원래 그런 파일의 코드를 보내지 않으므로(`reviewSource`가 UTF-8·NUL을 먼저 보고 기존 이유 `source_file_unreadable`을 남긴다) 잃는 것이 없다. 남는 한계: 뺀 파일에서 끌어낸 사실(환경 문서의 요구 문자열 등)은 모델 입력에 남을 수 있다. 탐지 파일에도 이전부터 있는 성질이다. `read_proof`가 없는 envelope(이전 노드, 시험의 대역)는 이전처럼 탐지 파일만 뺀다. 실패·부분 envelope는 이전처럼 미선별(`model_input_not_secret_screened`)이다. 범위 밖 파일은 이 결정이 바꾸지 않는다. 저장소 설정 파일(A114)과는 이렇게 맞물린다. 읽음 검사와 처리 파일은 설정과 상관없이 요청 범위의 전체 스냅샷에 대한 것이고(`memberJob`), 선별도 설정을 적용하지 않은 작업으로 읽는다. 검토 역할은 설정이 뺀 파일을 보지 않으므로 그런 파일이 읽지 않은 파일이어도 `files_not_secret_scanned_withheld`가 남지 않고 이유는 설정(`repository_settings`)이다. 설정이 남긴 파일만 이 한계를 받는다.
7. **기록하는 것.** envelope의 단위(`coverage.units`)에 `scanned_text`(allowlist 밖, 읽음), `screened_default_allowlist`, `flagged_default_allowlist`, `skipped_default_allowlist`(allowlist 경로의 텍스트가 아닌 파일), `not_text`, `skipped_empty`, 그리고 읽지 않은 이유 `not_shown_read`(검사는 끝났으나 표지가 보이지 않음: gitleaks가 내용으로 건너뜀 등), `line_too_long_for_pieces`, `allowlist_name_unscreenable`, `read_check_time_budget`, `read_check_size_budget`, `read_check_failed`를 0이 아닐 때만 센다. 한계는 0이 아닐 때만 `files_not_shown_read`(읽지 않은 텍스트 파일이 있음, 모델 입력에서 뺌), `default_allowlist_files_flagged`, `large_files_read_in_pieces`(한 조각을 넘는 파일을 겹치는 조각으로 읽음, 3의 한계)를 더한다. 실행은 `gitleaks.read`(묶음이 여럿이면 `gitleaks.read.b01`…)로 envelope의 실행 목록에 들어간다. 값·일치한 글·열은 어디에도 없다(`--redact=100`, 같은 보고 템플릿). 읽음 검사의 stdout은 gitleaks의 작업자가 끝나는 순서대로 나오므로, 저장하기 전에 레코드 줄을 바이트 순으로 정렬하고 트레일러를 끝에 둔다(레코드와 트레일러 한 줄로 끝나지 않는 stream은 그대로). 표지는 16진 숫자 16개를 두 번씩 무작위 순서로 늘어놓은 것(약 104비트)이라 gitleaks가 표지 레코드에 적는 entropy가 늘 같다. 그래서 같은 입력의 두 실행은 같은 읽음 검사 stdout을 저장하고, 표지 자체는 어떤 저장물에도 없다. stderr에는 gitleaks의 시각·소요 시간 로그가 있어 실행마다 다르고, 보통 검사의 stdout도 탐지가 둘 이상이면 gitleaks의 출력 순서에 따라 다를 수 있다. 둘 다 이 결정 전부터의 성질이고 바꾸지 않았으므로 envelope의 digest는 실행마다 다를 수 있다.
8. **예산과 실패.** 사본은 묶음 단위로 쓰고 검사하고 지운다(묶음은 조각 바이트 32 MiB, 표지 보고의 예상 크기가 stdout 한도의 1/4 이하). 사본은 검사 뒤 지우는 scratch라 파일마다 sync하지 않는다. 파일은 모델 입력 경로(`envdoc.ModelInputPath`)를 먼저, 그다음 경로 순서로 놓는다. 시간 예산은 보통 검사 한 번의 제한시간(`Settings.Timeout`, 기본 15분)을 모든 묶음이 나눠 쓴다. 남은 시간은 묶음의 사본을 쓴 뒤에 재므로 쓰는 시간이 공동 한도를 넘기지 않는다. 각 묶음은 남은 시간을 gitleaks 자신의 `--timeout`(초)으로 받고 실행기 제한시간은 그보다 30초 길다. 남은 시간이 1초 미만이면 그 묶음부터 `read_check_time_budget`이다. 그래서 예산을 넘은 묶음은 gitleaks가 스스로 멈춰 정상 종료(exit 1, 부분 검사 로그)하고, 그 묶음과 뒤의 묶음의 파일은 읽지 않은 파일(`read_check_time_budget`)이 되며 task는 성공한다. 부분 검사에서는 한 조각에 규칙 일부만 돌았을 수 있으므로 그 묶음의 표지는 하나도 믿지 않는다. 사본 전체 크기 한도(2 GiB)를 넘는 파일은 `read_check_size_budget`이다. 이 한도는 원본 바이트로 센다. 조각이 겹치므로 한 조각을 넘는 파일에서 실제로 쓰는 바이트는 원본의 약 1.5배까지다(한 묶음의 사본만 동시에 있다). 종료 코드·로그·트레일러가 맞지 않거나 주지 않은 조각 경로를 보고한 묶음은 `read_check_failed`다. 실행기 제한시간까지 넘거나 정리를 확인하지 못하거나 stdout이 잘리면 보통 검사와 같은 실패(`timed_out`·`cleanup_uncertain`·`output_truncated`)다. 사본은 성공·실패·취소 어느 길에서도 envelope를 쓰기 전에 지우고, 지우지 못하면 task는 `failed`(`handler_error`, `read_copy_not_removed`)다. 정리 미확인이면 사본을 남기고 기존 `recovery_required` 규칙을 따른다. 읽음 검사할 텍스트 파일이 있는데 하나도 읽었다고 보이지 않으면(모든 묶음이 실패·예산 초과) task는 `failed`(`execution_error`, 한계 `files_not_shown_read`)다. 이 envelope는 성공이 아니므로 검토는 기존 규칙대로 미선별(`model_input_not_secret_screened`)로 보내고 보고서에 남긴다. 모두 빼는 안은 쓰지 않았다(아래 11). 시험하지 않은 gitleaks 판에서도 읽음 검사는 같고 기존 한계 `tool_version_untested`가 남는다. 판이 표지 보고 모양을 바꾸면 그 묶음은 `read_check_failed`가 되어 그 파일을 보내지 않는다.
9. **merge base 검사는 바꾸지 않는다.** 같은 조각 코드로 99,952바이트 한도를 없앨 수 있지만, 3의 남는 한계 때문에 한 조각을 넘는 base 파일은 A116이 요구하는 "읽었고 깨끗함"을 증명할 수 없다. 지운 줄은 head 검사를 거치지 않은 글이라 더 보수적으로 두고, 큰 파일의 지운 줄은 이전처럼 보내지 않는다(`size_budget`).
10. **버전과 요청 바이트.** 관찰 envelope schema는 바뀌지 않는다(단위·속성은 열린 map, 한계는 문자열). 새 단위·한계·검토 기록 한계 코드는 보고서 문구(`code_labels_ko.json`)와 기본으로 건너뜀 근거가 되지 않는 코드 목록(`skipbasis`)에 더했다. 보고서의 비밀값 선별 상태는 `files_not_secret_scanned_withheld`도 뺀 파일이 있는 것으로 읽는다. 새 범위 이유 `source_file_not_secret_scanned`와 지운 줄 이유 `not_secret_scanned`는 검토 기록·보고서 schema의 닫힌 목록과 문구에 더했다. 보고서 생성기 판은 34 그대로다. 34는 v0.1.3 뒤에 생겼고 아직 릴리스되지 않았으며 다음 릴리스가 34의 정의 하나를 싣는다. 그래서 이 기록을 다르게 그리는 릴리스된 바이너리가 없다. 판이 섞인 설치: 이 노드를 이 변경 전 controller 아래에서 돌리면 노드는 파일을 빼지만, 그 controller의 보고서는 새 한계를 몰라 선별 상태를 "screened"로 보이고 뺀 파일 목록을 보이지 않는다(새 이유가 든 기록은 받지 못할 수도 있다). 그래서 이미 정한 대로 controller를 먼저 올린다([운영](OPERATIONS.md)). 분석 환경 digest 문서(판 3)는 gitleaks 설정·선택을 바꾸지 않았으므로 그대로다. 모델 요청은 새로 빠지는 파일이 있을 때만 바뀐다. 읽음 검사의 선별 한계(`obsdoc.ScreeningLimitations`: `default_allowlist_files_flagged`, `files_not_shown_read`, `large_files_read_in_pieces`, `read_copy_not_removed`)는 플랫폼이 입력을 어떻게 걸렀는지에 대한 사실이라 envelope, 검토 기록의 선별 자료와 보고서에만 남고 모델 요청의 도구 한계에는 넣지 않는다. 그래서 한 조각을 넘는 파일(`package-lock.json`, `yarn.lock`, 큰 CHANGELOG 등)이 있어도 새로 빠지는 파일이 없으면 요청은 바이트까지 그대로다(`TestScreeningLimitationsStayOutOfRequests`, `TestRequestsWithoutChangeContextKeepTheirBytes`, 회귀 사례의 가짜 모델 건식 비교).
11. **잰 것(2026-12-04, gitleaks 8.30.1).** 이 저장소(보류 평가 자료를 뺀 추적 파일 2,735개, 23 MB): 보통 검사 3.57초, 읽음 검사 3.97초. 한 조각을 넘는 텍스트 파일 24개(문서, 시험 자료, `scripts/*.py`, `web/src/locales/ko.ts`)는 모두 읽었다. 큰 파일을 거절하는 안이었다면 이 24개가 모두 모델 입력에서 빠진다. 기본 allowlist 텍스트 파일 37개(`go.mod`·`go.sum`, `package-lock.json`, svg 등)는 선별을 통과했다. 읽지 않은 파일은 2개(`line_too_long_for_pieces`, opengrep 시험 자료의 한 줄 JSON)이고 모델 입력 경로가 아니다. 더한 관찰은 없다. 큰 입력(이 저장소 8벌, 243 MB, 21,880개): 보통 검사 28.4초, 읽음 검사 약 31초(묶음 6개, 각 3.3~5.9초), 한 조각을 넘는 파일 192개, 읽지 않은 파일 16개(모두 `line_too_long_for_pieces`). 회귀 사례(`fixtures/regression/`의 Q01~Q10 전후, P01~P05 head): 한 조각을 넘는 파일과 읽지 않은 파일은 0개이고, `go.mod`는 이전의 `skipped_default_allowlist` 대신 `screened_default_allowlist`다. 다시 잰 것(2026-12-05, 사본을 sync 없이 쓰고 일반 규칙을 선별에서 뺀 뒤): 이 저장소(2,764개)에서 보통 검사 3.3초, 읽음 검사 4.6초(그중 gitleaks 3.7초, 사본 쓰기·지우기 약 0.9초). 8벌(22,112개)에서 보통 검사 28.2초, 읽음 검사 38.2초(그중 gitleaks 30.6초, 사본 쓰기·지우기 약 7.5초). 선별에 걸린 기본 allowlist 파일은 이 저장소에서 일반 규칙을 모든 allowlist 파일에 쓸 때와 checksum manifest에서 뺄 때 모두 0개다(텍스트 allowlist 파일 37개 모두 통과). 흔한 `go.sum`(oauth2 같은 모듈 이름), 300 KB `package-lock.json`, 일반 모양 값이 든 `vendor/` 아래 Go 파일이 있는 시험 프로젝트(TC-838)에서는 일반 규칙을 모든 allowlist 파일에 쓸 때 2개(`go.sum`, vendor 파일), 지금 1개(vendor 파일)다. 가짜 모델 건식 비교(P01~P05, Q01 이전, Q04 이후, Q08 이전, `modules`, oauth2 같은 모듈 이름의 `go.sum`을 더한 `modules`, 300 KB `package-lock.json`과 150 KB `CHANGELOG.md`를 더한 `modules`; 실제 gitleaks·staticcheck·errcheck)는 이 결정 전의 빌드(main)와 이 빌드의 요청 29건이 바이트까지 같다. 이 빌드의 보고서에서 `package-lock.json`과 CHANGELOG가 있는 사례는 `large_files_read_in_pieces`를 기록하고 선별에 걸린 파일은 없다. 버린 안: 읽음 검사가 통째로 실패했을 때 범위의 모든 파일을 모델 입력에서 빼는 안은 gitleaks 하나의 고장이 모든 검토를 비우므로 쓰지 않고, 이전과 같은 미선별 기록으로 둔다.
12. **실도구 시험.** 이 영역의 결함은 대부분 실제 gitleaks로만 드러났으므로 CI의 packages 부분이 gitleaks 8.30.1을 Go 모듈에서 설치해(`go install`, 모듈은 Go checksum database로 확인, 릴리스 빌드와 같은 판 문자열을 넣고 `gitleaks version`이 `v8.30.1`이 아니면 실패) `CODEYE_TEST_GITLEAKS`로 실도구 시험(TC-804·815·828·838 등)을 돌린다. 설치 단계만 그 부분의 조건으로 두고 시험 실행은 조건 없이 그대로다(`scripts/ci_coverage.py`).

## 모델 검토

**A21 — 단계 기록과 필수 검토 역할.** (기록 2026-11-18) REQ-009/010/011/013/027과 TC-97에 대해 다음을 확정한다.

1. 단계 기록은 같은 media type의 schema `0.2`다. 단계마다 자기 호출만 담고, 읽은 앞 단계·탐색·도구 산출물을 SHA-256으로 묶는다. 보고서는 이 값과 수락한 산출물을 대조한다. 이전 팩의 `0.1` 기록에 팩 필드를 더하는 안은 그 기록·요청 바이트를 바꾸므로 채택하지 않았다. 앞 단계 호출을 누적하는 안은 기록이 커지고 앞 단계 결과를 다시 검증해야 하므로 채택하지 않았다. (A52에서 `0.1` 기록과 그 decoder를 지웠다.)
2. 필수 검토 역할은 계획된 `review.*` task의 `required_for_verdict`로 정한다. 환경 영향과 정적 진단 해석은 필수가 아니다. 문서 검토는 계획 시 범위 안에 안내 문서가 있을 때만 필수다. 필수 task가 없으면 `not_performed`다. (다섯 역할 key가 없는 계획을 이전 팩의 세 역할로 해석하던 규칙은 A52에서 지웠다. 검토 task가 없는 계획은 필수 역할이 없다.)
3. 실행·재현 주장 거부는 정규식 휴리스틱이다. 놓친 주장이 있어도 상태·재현·통계는 구조화 기록에서만 정하므로 모델 서술이 판정을 바꾸지 못한다.

[모델 검토](REVIEW.md)

**A29 — 언어 지침 선택과 사례 없는 지침.** (기록 2026-11-18) REQ-027과 TC-100에 대해 다음을 확정한다.

1. 언어 지침은 스냅샷 scope 안의 소스 생태계로 고른다. 판별은 분석기 팩의 공백 계획과 같은 `pack.InScope` 하나다([분석기](ANALYZERS.md)의 범위에 없는 생태계와 팩 공백). 소스 확장자로 세고 data·vendor 디렉터리는 빼며, build 파일만으로는 생태계가 들어오지 않는다. 새 판별을 만들지 않았다. 고른 지침은 공통·역할·영역 지침 뒤에 생태계 이름 순서로 붙는다. 지원 생태계가 없으면 붙이지 않고, 지침이 없는 생태계는 아무것도 더하지 않는다. 언어 생태계(`obsdoc.Ecosystems`에서 `any`를 뺀 것)마다 지침이 있음을 시험으로 고정했다. 모든 지침을 항상 붙이는 안은 요청을 늘리고 범위 밖 언어의 관점을 섞으므로 채택하지 않았다. Go 지침만 붙이는 이전 방식은 다른 언어 스냅샷에 맞지 않는다.
2. 역할별 digest는 pack.yaml과 고른 파일만 덮는다. 따라서 digest는 (역할, 생태계 조합)마다 다르다. 호출 기록의 `pack_files`가 쓴 언어 지침을 보이므로 기록 schema는 바꾸지 않았다. 같은 사실을 담는 별도 필드는 두지 않았다.
3. 지침 파일에는 평가·시험 사례의 내용을 쓰지 않는다. 사례 ID, fixture 경로와 식별자, 특정 문서·재시도 횟수·버전 조합이 여기에 해당한다. 예시가 필요하면 사례 없는 규칙으로 쓴다. 이전 지침에 있던 사례 유래 예시는 모두 지우거나 규칙으로 바꿨다. `bundle_test.go`가 사례 ID와 fixture 이름을 검사한다. 같은 뜻의 다른 문장은 이 검사로 잡지 못하므로 지침을 바꿀 때 검토에서 확인한다.
4. 다섯 생태계가 모두 범위에 있으면 지침이 7,370바이트 늘어난다. 이때 합성 최악 입력의 검증 역할은 최대 길이 후보 6개 중 1개를 보내지 못한다. 그 후보는 `unreviewed`(`verification_budget_exceeded`)로 남고 task는 `review_input_incomplete`로 실패하며, 성공으로 바꾸지 않는다. 요청 한도(40,000바이트)와 역할별 지침 구성은 바꾸지 않았고 소유자 결정으로 남긴다. 다섯 언어 코드 발췌를 넣은 뒤의 측정과 역할별 지침 선택을 채택하지 않은 이유는 A31에 있다. (A58에서 소유자 승인으로 요청 한도를 운영자 예산으로 바꿨다.)
5. 이전 팩과 그 고정 시험은 바꾸지 않았다. 이 결정 시점의 팩은 실모델로 평가하지 않았고 기본으로 승격하지 않았다. 기본 팩 결정은 A33이다. (A52에서 이전 팩을 지웠다.)

[모델 검토](REVIEW.md)

**A31 — 다섯 언어 검토 입력.** (기록 2026-11-19) REQ-004/009/027과 TC-123에 대해 다음을 확정한다.

1. **종류 판별.** 발췌의 code·test·config는 경로만으로 정한다(`record/source.go`). 같은 규칙을 review 입력 선택과 worker·보고서 decoder가 쓴다. code는 `pack.SourceFiles`와 같은 소스 확장자이고 시험이 두 표를 같게 묶는다. test는 언어별 이름·디렉터리 관례, config는 고정 manifest 목록이다. Go 규칙(`*_test.go`, go.mod)은 바뀌지 않아 이전 기록이 그대로 읽힌다. JSON schema의 제약은 바꾸지 않았고 설명에 경로 규칙을 적었다.
2. **이전 팩 코퍼스.** (A52에서 이전 팩과 함께 지웠다.) 순위는 진입점, 문서, 소스, manifest, 테스트다. 예산·읽기·비밀값 선별은 기존 코퍼스 규칙과 같다. Go·README/AGENTS·go.mod 분기는 그대로 두고 다른 생태계만 덧붙였다. 그래서 Go 저장소의 선택은 구조적으로 바뀌지 않는다. vendor 아래 Go 파일도 계속 후보다. 다른 생태계의 파일과 manifest는 `pack.InScope`에 그 생태계가 있을 때만 넣는다. 팩 지침(Go 지침만)은 승격 근거 없이 바꿀 수 없어 그대로다.
3. **다섯 역할 지침.** 다른 언어 파일은 그 생태계 manifest의 가장 깊은 디렉터리로 묶는다. 순회는 생태계마다 첫 묶음부터 돈다. 발췌는 파일 첫 줄부터이고 해석 창은 진단 위치 주변의 줄 창이다. 구문 분석기는 없다. 호출자 확장은 Go만 한다(`caller_expansion_go_only`). Go만 있는 스냅샷의 요청은 변경 전 캡처와 같다.
4. **제외.** 분석기 팩의 data 디렉터리 규칙에 더해, Go가 아닌 파일은 모든 깊이의 `build`·`dist`·`target`·`coverage`·`htmlcov`·`site-packages`·`venv`·`__pycache__`·`third_party` 아래에서 뺀다. 중첩 산출물을 모델에 보내지 않기 위해서다. 같은 이름의 소스 디렉터리도 빠지는 비용을 받아들였다. 이렇게 빠진 범위 안 소스는 `source_in_excluded_directories`로 기록한다. 이 규칙은 `pack.InScope`보다 넓다. 그래서 언어 지침은 붙지만 그 언어 코드가 없는 요청이 생길 수 있다. Go는 이 규칙에서 뺐다. internal/build 같은 Go 패키지가 흔하기 때문이다.
5. **언어 지침은 범위 안 생태계 규칙(A29)을 유지한다.** 역할 입력에 있는 언어만 고르는 안을 시험 구현했다. 큰 다섯 언어 최악 입력에서 verify는 두 규칙 모두 최대 후보 6개 중 5개를 보냈다. 조사 역할은 입력에 다섯 언어가 모두 있어 지침이 줄지 않았다. 줄어든 것은 한도 압박이 없던 해석 역할(32,223→26,676바이트)뿐이었다. 압박을 줄이지 못하고 digest 조합만 늘리므로 채택하지 않았다. 요청 한도는 소유자 결정으로 남는다. (A58에서 바꿨다.)
6. **평가.** 이 결정은 실모델로 평가하지 않았다. 언어별 코드가 입력에 들어간다는 것은 확인했지만 검토 품질이 나아졌다는 근거는 아니다.

[모델 검토](REVIEW.md)

**A33 — 기본 검토 팩 2.0.0.** (기록 2026-11-19) REQ-010/011/013/027, NFR-007/008/010과 TC-100, TC-128·TC-129에 대해 다음을 확정한다.

1. **기본 팩.** 소유자가 검토 팩을 하나로 합치기로 했다. 다섯 역할 지침을 2.0.0(`status: default`)으로 올려 팩을 지정하지 않은 에이전트·워커·개인 설정의 기본값으로 썼다. 세 역할 이전 지침은 지우지 않고 노드 설정으로만 고르는 팩으로 두었다. 기존 기록이 그 팩의 id·digest로 해석되고 고정 시험이 재현 가능한 요청 바이트를 고정했기 때문이다. 디렉터리·id 이름을 바꾸는 안은 기존 기록의 팩 대조와 운영자 설정을 깨므로 채택하지 않았다. 근거는 보류 평가의 두 팩 비교다([평가 결과](EVALUATION-RESULTS.md)). 이 근거로 다섯 역할 지침이 더 우월하다고 표시하지 않는다. (A52에서 이전 팩과 팩 선택을 지우고 디렉터리·id를 `prompts/review`·`review`로 바꿨다.)
2. **이전 팩 규칙 통합.** 팩마다 따로 고치고 비교하는 대신 이전 팩의 규칙을 다섯 역할 지침에 대조해 옮긴다. 기준은 다섯 역할 지침에 없고, 근거 없는 보고나 실행 주장을 막는 정밀도 규칙이거나 개발 입력에서 관찰한 오탐 유형을 다루는 것이다. 평가 결과를 읽지 않은 작성자가 대조했고 한 문장을 verify 지침에 옮겼다. 재현율·수정 조언 항목은 요청 크기를 늘리므로 옮기지 않았다.
3. **복구 경로.** JSON이 아닌 응답은 항목 정보가 없으므로 형식 복구를 쓰지 않고 한 번 재시도한다. 단계당 최대 3회 호출이고 기록 schema `0.2`의 상한을 3으로 넓혔다. verify에서 그 요청에 플랫폼이 넣은 관찰 ID만 틀린 항목은 그 ID를 빼고도 판정 규칙을 통과할 때만 받아들이고 `evidence_id_dropped`를 남긴다. 요청에 없던 ID는 빼지 않고 거부한다. 모르는 ID를 모두 빼는 안은 지어낸 근거를 받아들이는 길을 열어 채택하지 않았다. 후속 호출이 형식 이외의 이유로 실패하면 수락한 판정은 유지하고 나머지를 격리한다(`verification_call_failed`). 판정을 만들거나 미완료를 완료로 바꾸지 않는다. 보고서의 `review_calls` 상한은 15다(A37에서 모듈 단위 검토 분할의 호출 상한 최댓값 207로 넓혔다). 지침·계약 문구로 막는 안은 보류 평가의 독립성을 지키기 위해 채택하지 않았다. 횟수 제한 없는 재시도는 비용 상한이 없어 채택하지 않았다.
4. **회귀 검증.** 지침 교체마다 두 팩을 나란히 비교하지 않는다. 기본 팩 개정은 기본 회귀 집합(`fixtures/regression/`)을 사전 기준으로 실행하고, 독립 품질 주장은 새 보류 사례로만 한다. 2.0.0은 같은 팩 id의 다른 digest이므로 보류 집합 재실행은 `holdout_seen_by_prior_revision`이다.

[모델 검토](REVIEW.md) · [평가](EVALUATION.md)

**A37 — 모듈 단위 검토 분할과 호출 상한.** (기록 2026-11-19) REQ-009/012/027, NFR-007/008과 TC-160~169에 대해 다음을 확정한다. 7·8은 보고서 재구성(A34) 병합 뒤에 더했다. 4·5는 유료 회귀 실행 뒤 소유자 방향(기본 설정으로 쉽고 충분히 검토하고, 이 단계에서는 보안 관문으로 사용을 막지 않는다)에 따라 고쳤다.

1. **분할.** overview(전체 역할 다섯 개)는 그대로 두고, overview가 보내지 못하는 코드·테스트 파일을 모듈 단위 slice로 나눠 slice마다 investigate·verify 한 쌍으로 검토한다. 모듈 단위는 overview 코퍼스의 묶음이다. 지침 문구는 바꾸지 않았다. slice 요청은 overview의 요청 생성기·계약 문자열·팩 파일을 그대로 쓰므로 지침 hash가 같다. 문구를 바꾸려면 팩 버전, 독립 작성자, 유료 회귀 실행이 필요하다.
2. **결정적 계획.** 계획은 manifest·scope·상수로만 정한다. 재시도는 task 행을 queued로 되돌리고 남은 task가 있으면 완료를 거절하므로, 호출 상한이 task key를 정하면 상한을 바꾼 재시도에서 고아 task가 생긴다. overview 접두 P는 상한 크기 `min(2400, 6 × size + 2)`로 overview 순회를 흉내 내 "반드시 보내는" 파일만 담고, 실행 때 `review.scope`가 overview가 실제로 보낸 파일을 slice에서 뺀다. slice는 32개까지다(A45에서 계획은 slot 수만 정하고 실행 때 채우며 96개까지로 바꿨다).
3. **판정 필수 아님.** slice를 필수로 두면 상한보다 큰 저장소가 모두 `partial`이 되어 run 상태가 의미를 잃는다. 검토하지 못한 범위는 task 상태와 범위 산출물로 남기고, 진행 단계에서는 거절된 slice가 `code_review`를 `partial`로 남긴다.
4. **호출 상한과 승인.** 단위는 attempt당 모델 호출이고 노드 운영자 설정이다(`--review-max-calls`, 기본 99, 15~207, run 단위 변경 없음). 처음 기본값 33은 유료 회귀 실행에서 파일럿 Go 모듈 67개 파일 중 34개를 28회 호출로 검토하는 데 그쳤다. 기본 설정만으로 중간 규모 저장소의 대부분을 검토하도록 99로 올렸다(사용을 막지 않는다). 회귀 실행에서 실모델 호출 55회의 비용은 보고된 사용량으로 약 USD 0.94, 보수적 장부 차감으로 USD 2.02였다. 기본 상한 99회를 다 쓰는 run은 그 대략 두 배(보고 사용량 약 USD 1.7, 장부 차감 약 USD 3.6)다. 실제 비용은 모델·저장소 크기·형식 복구 횟수에 따라 다르다. 낮추려면 운영자가 상한을 정한다([안내서](GUIDE.md)). 전체 역할은 최대 15회이고 모든 slice보다 먼저 실행되므로 잘리지 않는다. 예약을 따로 두는 안보다 단순해서 이 순서를 택했다. slice는 계획 순서대로 `남은 호출 ≥ 6`일 때 승인한다. 최악 사례로 미리 승인하는 안은 상한의 대부분을 쓰지 않아 채택하지 않았다. 실제 사용량으로 승인하므로 승인되는 마지막 slice가 형식 복구 횟수에 따라 run마다 달라질 수 있고, 그 결과는 slice task 상태로 보인다. 계수는 attempt scratch의 파일이며 전역·프로세스 간 상태가 없다. 한 attempt 안의 slice는 같은 계수 파일과 계획 순서의 결정 규칙으로 함께 실행한다(A64).
5. **선별 관문 없음.** 처음에는 slice가 저장소를 몇 배 더 보내므로 완료된 비밀값 선별이 있을 때만 실행했다(`secret_screen_unavailable`). gitleaks가 없는 설치에서 추가 검토가 전혀 실행되지 않아, 사용을 막지 않는다는 이유로 이 관문과 사유 코드를 없앴다. 범위 작업과 slice는 전체 역할과 같은 규칙을 따른다. 선별이 끝났으면 보고된 파일을 빼고, 선별이 계획되지 않았거나 실행되지 않았으면 기본 읽기 필터(민감값 패턴·보류 파일)만 거친 입력을 보내며 범위 산출물(`screen: not_screened`)·기록·보고서가 미선별임을 밝힌다. 선별이 실행됐지만 결과를 쓸 수 없으면 전체 역할처럼 `secret_screen_failed`로 건너뛴다. 선별을 쓸 수 있으면 계속 쓴다. gitleaks는 모델 입력 파일이 범위에 있으면 언어와 관계없이 계획하고, "정적 분석 계획됨" 판단에서는 비밀값 작업을 세지 않는다.
6. **설계 보정.** 계획 단계에서 범위 산출물에 승인된 slice 목록을 두기로 했지만, 산출물은 어떤 slice보다 먼저 쓰이고 승인은 실행 중에 정해지므로 넣지 않았다. 승인 결과는 slice task 상태에서 읽는다. 계획 밖 파일은 목록 대신 모듈별 `files_not_planned`로 세고, P에 있지만 overview가 보내지 못한 파일은 `overview_not_sent`로 표시한다.
7. **보고서 장부와 builder 6.** 장부는 코드 분석 절의 선택 필드 `ledger`이고 `review.scope`가 계획된 실행에만 있다. slice 기록과 범위 산출물은 builder 5에서 `unrecognized_artifact`였으므로, 같은 입력(slice가 있는 실행)에서 보고서 본문이 달라진다. builder 버전은 입력 digest에 들어가고 게시 루프는 보고서가 있는 attempt를 다시 빌드하지 않으므로([보고서](REPORT.md#게시와-리비전)), 버전을 올리지 않으면 같은 입력 digest가 서로 다른 본문을 가리킨다. 그래서 새 필드가 모두 선택·추가 필드여도 builder를 6으로 올렸다. 이미 게시된 builder 5 리비전은 그대로 읽히고(장부·slice 발견·`task_key` 없음), 장부와 `task_key`는 builder 6 이상에서만 허용한다. 같은 버전에서 builder 5가 완료된 깨끗한 선별을 `not_screened`로 읽고 공백 `model_input_not_screened`를 남기던 비밀정보 절 `model_input`에 `screened`를 더했다(두 팩 모두 선별하지 않은 기록에는 `model_input_not_secret_screened`를 남긴다). 그래서 slice가 없는 실행의 builder 6 본문은 버전·digest·`review_calls[].task_key`와 함께, 비밀값 작업이 성공한 실행의 `model_input`·공백 목록·종합 공백 수도 builder 5와 다르다. 가짜 upstream dry run의 회귀 집합 22건이 모두 이 경우였다.
8. **장부의 수.** `calls_used`는 기록 합이 아니라 범위 산출물의 `calls_before_slices`(attempt 호출 기록에서 셈)에 slice 기록의 호출을 더한다. 기록 없이 실패한 전체 역할의 호출도 들어가므로, 상한 대비 사용량을 보고서만으로 확인할 수 있다. slice 기록 없이 호출했을 수 있는 task가 있으면 `null`이다. 모듈 행의 파일은 보냄·비밀값 제외·읽을 수 없음·상한 초과·계획 밖·그 밖의 미전송 중 한 곳에만 센다. 장부와 화면은 이 범위를 "모델에 보냄"으로만 부르고 검증 범위라고 하지 않는다.

[모델 검토](REVIEW.md#모듈-단위-검토-분할) · [분석기](ANALYZERS.md)

**A39 — API 키 하나로 모델 설정.** (기록 2026-11-19) REQ-026/030, NFR-006/008과 TC-182~184에 대해 다음을 확정한다. 소유자는 OpenAI API 키(`OPENAI_API_KEY`)와 `gpt-6.2-sol`을 OpenCode로 쓰려 하고, 그 전까지 제품의 실모델 경로는 QA 예산 relay로만 실행됐다.

1. **일반 공급자.** 모델은 (provider ID, API 키, 선택 endpoint)인 공급자 하나로 부른다. 예산 relay는 그 한 사례(`codeye-gateway`, OpenAI 호환 패키지, 고정 한도)이고 relay 프로필의 `OPENCODE_CONFIG_CONTENT`는 바이트가 이전과 같다(`TestRelayProfileUnchanged`). 회귀 파일럿과 평가 스크립트의 relay 경로를 바꾸지 않기 위해서다. 모델 ID는 `PROVIDER/MODEL`이면 받는다.
2. **키는 파일, 호출마다 읽는다.** 실행기는 OpenCode에 실행별 HOME을 주고 `*API_KEY*`·`OPENAI_*`·`OPENCODE_*` 환경변수를 거른다. 그래서 키는 relay token과 같은 자리(`OPENCODE_CONFIG_CONTENT`의 provider `options.apiKey`)로만 들어가고 기록에서 가린다. 에이전트·워커에는 키 파일 경로만 간다(argv·Hello·로그에 키 없음). 키를 에이전트 환경변수로 넘기는 안은 모든 자식 프로세스 환경과 진단 출력에 퍼질 수 있어 택하지 않았다. 호출마다 읽으므로 키 교체가 재시작 없이 적용된다. OpenCode 프로세스의 환경에는 키가 있다(같은 사용자는 `/proc/PID/environ`으로 읽을 수 있다). relay token과 같은 수준이고 개인 모드에서는 받아들인다.
3. **개인 모드의 기본값.** 키는 `agent.model.credential_file`, `<state_dir>/secrets/model.json`(0600, `codeye up`이 `OPENAI_API_KEY`·`ANTHROPIC_API_KEY`·`OPENCODE_API_KEY`에서 쓴다), OpenCode `auth.json`의 `api` 항목 순으로 찾는다. 모델은 `agent.model.name`, OpenCode 설정의 `model`, provider별 기본값(OpenAI `gpt-6.2-sol`) 순이다. 설정 파일에는 키를 두지 않는다. 설정 파일은 예시로 복사·공유되기 쉽고, 상태 디렉터리는 이미 0700이며 백업에 들어가지 않는다.
4. **개인 모드에서는 모델 검토를 기본으로 허가한다.** 모델이 설정되면 개인 사용자의 모든 로컬 source root가 `--model-source-root`를 받고, `model_review: false`인 root만 뺀다. 개인 모드의 사용자는 자기 키로 자기 코드를 보내는 한 사람이다. 루트마다 허가를 적게 하면 키를 넣어도 검토가 실행되지 않아 사용자가 원인을 찾기 어렵다. 서버 모드는 그대로 운영자의 명시 허가다. (A40에서 프로젝트별 선택으로 바꿨다.)
5. **OpenCode 버전은 막지 않는다.** 시험한 릴리스가 아닌 릴리스도 실행하고 기록·보고서에 `opencode_version_untested`를 남긴다. 시험한 릴리스는 근거와 함께 목록으로 둔다(2026-11-25부터 1.19.5·1.19.6, 2026-12-07부터 2.4.5, 근거는 [검토](REVIEW.md#opencode-어댑터-계약)). 운영 머신의 OpenCode가 CODEYE 밖에서 갱신되어 실제 호출이 새 릴리스로 수락된 근거가 생기면 목록에 더한다. 릴리스 형식이 아닌 `--version` 응답만 거부한다(2.x의 답 형식과 주 버전별 실행은 A120). OpenCode는 자주 갱신되고, 사용을 막기보다 한계를 기록하는 쪽이 지금의 제품 방향이다. 응답 수집 규칙(이벤트 형식, workspace 확인)은 그대로라 형식이 바뀐 릴리스는 `model_output_invalid`로 드러난다.
6. **모델은 항상 선언한다.** OpenCode 1.19.5의 오프라인 모델 목록에 `gpt-6.2-sol`이 없고 목록 갱신은 꺼져 있다(`OPENCODE_DISABLE_MODELS_FETCH`). 그래서 provider의 `models`에 모델을 선언한다. 목록에 있는 모델은 목록의 한도·추론 정보를 유지하는 것을 확인했다. 목록에 없는 모델은 기본값(추론 표시 없음, 출력 한도는 OpenCode 기본)으로 간다.
7. **실패해도 분석은 계속.** 모델 실패는 오류 이벤트의 HTTP 상태로 `model_auth_failed`·`model_not_found`·`model_rate_limited`·`model_unavailable`로 나누고, 키 파일을 쓸 수 없으면 `unsupported`(`model_credential_unavailable`)다. 시작 전 확인(`codeye model probe`)이 실패해도 시작을 막지 않는다. 정적 분석은 끝나고 보고서가 검토 미수행과 사유를 적는다. 다른 모델로 자동 전환하지 않는다(REQ-030).
8. **제한시간 180초.** 호출당 기본을 75초에서 180초로 올리고 1초~30분을 받는다. 추론 모델이 40 KB 안팎의 요청에 답하는 시간을 75초가 덮지 못할 수 있어서다. 측정값이 아니라 추정이며 실제 호출 시간을 보고 다시 정한다. (A58에서 600초로 바꿨다.)
9. **확인한 범위.** OpenCode 1.19.5가 이 설정으로 OpenAI Responses API에 스트리밍 요청(`POST {base_url}/responses`, `Authorization` 헤더)을 보내고, 가짜 upstream의 답으로 검토 단계가 수락되는 것까지 확인했다. OpenAI가 이 요청과 모델 ID를 받는지는 확인하지 않았다(유료 호출은 소유자 예산의 장부로 한 번 한다).

[모델 검토](REVIEW.md#모델-설정) · [운영](OPERATIONS.md)

**A120 — OpenCode 2.x는 주 버전으로 실행 인자만 나눠 부른다. 2.4.5는 2026-12-06의 실모델 실행 뒤 시험한 릴리스 목록에 넣었다.** (기록 2026-12-05, 2026-12-07 갱신) REQ-026/027, NFR-006/008/010과 TC-920~931에 대해 다음을 정한다. 서비스 머신의 OpenCode가 1.19.6에서 2.4.5로 스스로 갱신되자 `--version` 답(`opencode v2.4.5`)을 릴리스로 읽지 못해 모든 검토 호출이 `opencode_version_unsupported`로 끝났다. 근거는 [검토](REVIEW.md#opencode-2x)에 있다.

1. **버전 답은 두 형식을 읽는다.** `1.19.6`과 `opencode v2.4.5`를 같은 규칙(`ParseVersion`)으로 읽고, 앞뒤 공백 외의 글자가 붙은 답은 지금처럼 거부한다. `codeye tools`·`codeye doctor`·`codeye model probe`도 같은 함수를 쓴다.
2. **나누는 것은 주 버전 하나.** 1은 검증된 1.x 인자(`--pure`, `--dir`), 2 이상은 `--standalone`과 cwd다. 2.x에는 `--pure`·`--dir`이 없어 1.x 인자로는 실행이 실패하고, `--standalone`이 없으면 떠 있는 사용자 서버에 붙을 수 있어서다. 그 밖의 차이는 같은 코드가 두 모양을 다 읽는다(오류 이벤트, `retry`, 첨부 블록). 3 이상도 2.x 인자로 부르고 결과는 untested로 남는다.
3. **2.x에서 달라지는 기록.** 2.x의 `output-limit` 오류는 상한 정지(`model_output_cap_reached`)다. 2.x는 provider ID `openai`(OpenAI 호환 패키지여도)의 선언한 출력 상한을 요청에서 지우므로 그 호출은 `output_cap` 없이 `model_setting_not_applied`를 남긴다. 보내지 않은 값을 보냈다고 적지 않기 위해서다. 서버 로그 수준 변수 `OPENCODE_LOG_LEVEL`은 인증정보가 아닌 스위치로 실행기를 통과한다.
4. **2.4.5는 실호출 근거로 목록에 넣었다.** A39의 5번 규칙대로 시험한 목록은 실제 호출이 그 릴리스로 수락된 근거가 있을 때 더한다. 처음에는 가짜 upstream 확인뿐이라 넣지 않았다. 2026-12-06 합성 회귀 집합 전체(27사례, 기본 검토 설정, 모델 `claude-sonnet-5-5`, 평가 relay Messages 앞단)가 2.4.5로 실행되어 모든 사례의 AI 검토가 수행되었고, 모델 호출 59회 중 58회가 첫 답으로 수락되고 1회는 검증 답이 내용 검사(`evidence_id_duplicate`)에서 거부되어 재시도로 수락되었으며 어댑터·전송 때문에 실패한 호출은 없었다. 그래서 `TestedVersions`에 넣었다. 그 뒤 2026-12-07에 자체 서빙 OpenAI 호환 모델(공개 가중치 계열) 하나로 relay와 장부 없이 OpenCode 2.x 형식 설정 파일의 등록 모델을 골라 2.4.5로 합성 회귀 집합과 pull request 사례를 실행했고(호출 63회 중 46회 수락, 거부는 모두 출력 검사의 사유) 연결 확인은 2.4.5와 1.19.6에서 통과했다(A122). 기능 확인이고 품질 근거가 아니며 기록은 [평가 결과](EVALUATION-RESULTS.md#자체-서빙-모델로-한-opencode-2x-기능-확인2026-12-07)에 있다. 실모델로 확인하지 않은 범위는 `openai`·`anthropic` 공급자 ID의 직접 키와 CODEYE 키 파일 경로, 탐색(직접 읽기) 호출, Windows·macOS이고, 지금까지의 품질 측정이 1.19.6과 `claude-sonnet-5-5`로 한 것임은 [검토](REVIEW.md#opencode-2x)에 적는다. 목록에 없는 다른 2.x는 계속 `opencode_version_untested`로 남는다.
5. **시스템 설정 디렉터리는 막는다.** `/etc/opencode`(macOS·Windows의 같은 위치)는 CODEYE의 관리 설정보다 나중에 적용되어 도구 권한을 열 수 있고 2.x는 그 안의 plugin도 실행한다. 1.x는 모든 호출에 `OPENCODE_TEST_MANAGED_CONFIG_DIR`를 실행별 빈 디렉터리로 준다. 그 변수가 없는 2.x는 그 디렉터리에 항목이 있거나 읽을 수 없으면 호출하지 않고 `opencode_system_config_present`(미지원)로 끝낸다. macOS 관리 환경설정은 판과 상관없이 같다. 도구 차단이 지켜지는지 모르는 채 호출하는 것보다 미지원으로 드러내는 편이 기록 원칙에 맞고, 머신 관리자의 선택을 대신 지우지 않기 위해서다. 검사는 호출마다 목록만 보고 내용은 기록에 넣지 않는다. doctor·tools·model probe가 운영자가 할 일과 함께 보인다.
6. **2.x에서 달라지는 비용 경로.** 2.x 호출은 관리 설정에서 로컬 모델 서버 조회(ollama·lmstudio·vllm)를 끈다. 평가 relay Messages 앞단은 2.x의 `interleaved-thinking` beta를 adaptive thinking 옆에서만 받는다(정산 규칙이 같음을 확인하고). 상한 정지 뒤 2.x의 이어 쓰기로 호출 하나가 요청 셋을 쓸 수 있으므로 `quality_eval.py`의 계획 상한은 2.x 실행 파일이면 3을 곱한다. relay 장부 상한은 요청별 예약이라 넘지 않고, 앞단은 이어 쓰기를 예약 전에 거절한다. `length` 단계 뒤의 오류는 상한 정지로 기록한다. 2.x의 provider ID `openai` 호출은 상한이 지워져 비용이 상한으로 묶이지 않는다는 한계를 문서에 둔다.
7. **자식 서버 포트는 같은 계정의 한계로 둔다.** 2.x의 자식 서버 비밀번호는 `/proc/<pid>/environ`에서 같은 계정(또는 root)만 읽을 수 있고 다른 계정의 요청은 401이었다. 다른 계정이 닿지 못하므로 막지 않고 상태 격리 옆에 같은 계정 안의 한계로 적는다.
8. **서비스가 OpenCode 사본을 둔다.** 관리형 설치의 `up`·`start`는 원본이 버전 확인을 통과할 때만 `<state_dir>/opencode/bin/`에 복사하고 버전과 SHA-256으로 기록한다. 새 사본은 임시 이름으로 쓰고 SHA-256과 버전을 그 파일에서 확인한 뒤에만 SHA-256으로 이름 붙인 자기 폴더(`bin/<SHA-256 앞 16자>/`)로 옮기고, 기록(rename으로 쓴다)이 그 사본을 가리킬 때에 비로소 서비스가 쓴다. 쓰던 사본을 덮어쓰지 않으므로 어느 순간에 멈춰도 기록이 가리키는 사본은 제자리에 있다. 기록이 가리키는 사본이 없거나 SHA-256이 다르면(멈춘 복사, 밖에서 바뀐 파일) `up`·`start`는 지금 원본의 SHA-256이 기록의 원본 SHA-256과 같을 때만(같은 바이트라 같은 릴리스) 자동으로 다시 뜬다. 원본이 그 사이 다른 판으로 바뀌었으면 판을 바꾸는 결정은 운영자 몫이므로 다시 뜨지 않는다. 기록은 그대로 두고 사본은 쓰지 않는 것으로 센다. 호출은 원본을 부르며 `opencode_copy_unused`를 남기고 그 이유는 쓰던 사본을 쓸 수 없고 원본이 그 뒤 바뀌었다고 말하며, `up`·`start`는 `codeye up --refresh-opencode`를 하라고 출력한다. 기록이 가리키지 않는 사본과 임시 파일은 복사를 시작할 때(서비스 잠금 아래) 지운다. 사본을 놓은 뒤 기록을 쓰지 못하면 새 사본을 지우고 따로 알리며(`ErrOpenCodeCopyNotRecorded`), 쓰던 사본과 기록은 그대로다. 다시 복사가 실패하면 쓰던 사본과 기록은 그대로이고 `up --refresh-opencode`는 서비스가 돌아도 종료 코드 5로 끝난다(서비스가 못 뜬 1과 구분). 사본이 없을 때의 실패는 실패 기록을 남기고 다음 `up`·`start`마다 다시 시도한다(지킬 고정 판이 없다). 호출이 사본이 아닌 원본을 부르는 경우(사본 없음 포함) 호출 기록에 `opencode_copy_unused`가 남는다. 상태 디렉터리가 없는 호출(설치가 아님)과 실행 파일을 직접 받은 에이전트(`codeye agent --opencode`를 `--model-instance-config` 없이 띄운 경우)는 예외로 사본 확인이 없어 표시가 남지 않는다. `#!`로 시작하는 실행 스크립트는 고정되는 것이 없어 복사하지 않는다(원본 경로가 아니라 복사한 임시 파일의 첫 바이트로 판정하고, 이미 `#!`인 사본은 쓰지 않는다). 바이너리 shim은 알아낼 수 없고 호출마다의 판 기록이 그 확인이다. 원본의 실체는 symlink를 푼 파일로 기록한다. 모델을 정할 때와 워커의 모델 호출마다 기록과 SHA-256이 맞을 때만 사본을 부르고(Linux·macOS·FreeBSD·NetBSD는 크기·수정 시각·장치·inode·상태 변경 시각이 같으면 앞서 잰 값을 쓰고, Windows와 그 밖의 OS는 매번 읽는다), 아니면 원본을 부르며 `opencode_copy_unused`를 남긴다. 원본이 바뀌어도 사본은 `codeye up --refresh-opencode`로만 바뀌고 `up`·`start`가 바뀐 것을 알린다. 사본은 자동 갱신의 대상 경로가 아니다(두 판의 갱신 코드를 읽어 확인). 내려받기는 없다. `codeye agent --opencode`와 평가 실행은 준 경로를 그대로 쓴다. 사본은 `up`·`start`가 도는 Linux에만 있다. Windows·macOS용 코드(Windows는 SHA-256 확인만 사본을 지킨다)는 컴파일과 `go vet`만 하며 도달할 수 없고 시험하지 않았다. 사용자의 갱신과 서비스의 판을 가르되, 판을 바꾸는 결정은 운영자에게 남기기 위해서다.
9. **2.x 키 저장소는 읽지 않는다.** 2.x의 `opencode auth login` 키는 `opencode.db`에 있다. CODEYE는 그 데이터베이스를 열지 않고, 읽을 키가 없는데 그 파일이 있으면 `up`·`start`·`model probe`·`doctor --config`가 그렇다고 말한다(`opencode_store_not_read`).

[검토](REVIEW.md#opencode-2x) · [운영](OPERATIONS.md#opencode-판-고정)

**A52 — 검토 기준은 하나만 둔다.** (기록 2026-11-20) REQ-010/011/013/027, NFR-007/010과 TC-100, TC-129에 대해 다음을 확정한다. A20 4, A21 1·2, A29 5, A31 2, A33 1의 이전 팩 유지를 바꾼다.

1. **지침 하나.** 검토 지침은 `prompts/review`(id `review`, version 2.0.0) 하나다. 노드 플래그·워커 Hello·개인 설정·회귀 실행에서 지침을 고르는 설정을 없앴다. 세 역할(context·investigate·verify) 이전 팩, 그 기록 schema `0.1`과 decoder·보고서 조립 경로, 그 팩의 고정 시험, 두 팩 비교 도구도 지웠다. 제품을 쓴 사람이 아직 없어 저장된 기록·설정과 호환할 필요가 없다. 두 기준을 함께 두면 지침 개정·시험·보고서 해석이 모두 두 갈래가 되기 때문이다.
2. **이름은 기능으로.** 디렉터리·Go 패키지(`reviewpack`)·예시(`examples/review`)·작업 사본 파일(`review.*`)·schema `$defs`·코드 식별자에서 팩 세대를 나타내던 표시를 뺐다. 지침 본문은 공통 지침 제목과 역할 지침 머리말의 팩 이름만 바꿨고 다른 줄은 바이트 단위로 같다. 그래서 역할별 digest와 요청의 지침 해시는 바뀌고 입력 해시는 같다(`TestGoReviewInputsUnchanged`).
3. **보고서 builder 10.** 코드 분석 절의 팩 구분(`pack`)을 지우고 호출 행의 `pack_id`·`pack_version`을 필수로 했다. 계획 여부는 역할 목록으로 읽는다. 검토 task가 없는 계획은 필수 역할이 없고 AI 검토는 `not_performed`다. 지침을 읽지 못한 검토 task의 사유는 `review_instructions_invalid`다.
4. **개정과 보류 평가.** 지침 개정은 이 지침 하나에 하고 기본 회귀 집합의 실행 한 번으로 검증한다(A33 4). holdout 등록부에서 이전 id로 기록된 실행은 같은 지침의 이전 digest 실행으로 본다. 평가 runner의 id 대조는 보류 자료의 이름 변경과 함께 바꾼다.
5. **표시 검사.** `scripts/bundle_checks/docs.py`가 추적하는 모든 텍스트 파일의 내용과 경로에서 팩 세대·작업 단계 표시를 찾으면 실패한다. 외부 계약의 버전(`/api/v1`, upstream 경로, 모듈 버전, 분석기 형식 ID, `schema_version` 값)과 대소문자를 구분하는 회귀 사례 이름은 허용 목록으로 둔다.

[모델 검토](REVIEW.md) · [평가](EVALUATION.md)

**A58 — 모듈의 파일 전체를 읽고 줄 범위로 인용하는 검토 입력.** (기록 2026-11-23) REQ-009/010/011/012/027, NFR-007/008과 TC-161, TC-167, TC-287에 대해 다음을 확정한다. A29 4·A31 5의 40,000바이트 요청 한도(소유자 승인), A39 6의 relay 모델 출력 한도, A39 8의 제한시간 180초를 바꾼다. A37 2와 A45 1의 결정적 계획(slot 수와 작업 키)과 실행 때의 너비 우선 배정은 유지한다.

1. **요청 예산 하나.** 요청 크기는 노드 운영자 설정(`--review-request-bytes`, `--review-output-tokens`, 서비스 설정 `agent.model.review_request_bytes`·`review_output_tokens`)이다. 기본은 262,144바이트·16,384토큰이고 40,000~1,048,576바이트·1,536~65,536토큰을 받는다. 코드 원문·단위·발췌 수·verify 발췌와 확장·서술·실패 과정·후보 수의 상한은 모두 `Budget.limits` 한 규칙에서 나온다([요청 크기](REVIEW.md#요청-크기)). 최소 예산의 상한은 이전 고정 요청과 같으므로(코드 12,000바이트, 발췌 8개, 단위 2,400바이트, 서술 400바이트, 후보 4개) 작은 예산도 유효한 요청을 만든다. 차이는 후보에 선택 필드 `mechanism`(최대 800바이트)이 생긴 것이다. 그래서 모든 필드를 최대 길이로 쓴 합성 최악 입력에서 최소 예산의 verify는 후보 6개 중 4개를 보내고 나머지는 `unreviewed`(`verification_budget_exceeded`)로 남는다. 기본 예산은 한 모듈의 보통 크기 파일 여러 개가 한 요청에 들어가도록 고른 값이다. 품질·비용 측정에서 나온 값이 아니다. 예산은 Hello로 워커에 가고 run 요청으로 바꿀 수 없다. 계획(slot 수와 작업 키)은 예산과 무관하다(A37 2).
2. **검토 단위.** 코드 발췌의 기본 단위는 파일 전체다. 모듈 순회 순서로 파일의 첫 단위를 먼저 담고, 남은 예산에 같은 파일의 다음 단위를 담는다. 단위보다 큰 파일은 최상위 선언 경계에서 나눈다. Go는 `go/parser`, 다른 언어는 중괄호 깊이와 Python 들여쓰기의 작은 판별기를 쓰고 외부 파서·cgo를 들이지 않는다. 첫 줄에서 시작하지 않는 단위는 파일 머리와 함께 간다. overview와 slice가 같은 단위를 쓴다. 범위 산출물 0.3의 `limits`는 그 노드의 예산에서 나온 값이고 `max_file_lines`는 `max_file_bytes`와 같다. 이 값으로 워커는 범위 산출물이 단위 계획인지 이전 50줄 창 계획인지 구분한다. 산출물 schema는 0.3을 유지하고 slot과 overview의 파일 수 상한을 8에서 64로 넓혔다. 계획 규칙의 결과가 바뀌지 않아서다. slot 배정은 overview와 같이 너비 우선이다. 모든 파일이 앞 단위를 받은 뒤에 다음 단위를 배정하고, 한 파일의 단위는 순서대로 머리와 함께 간다. 파일 하나의 단위를 이어서 배정하는 깊이 우선 안을 시험했으나 채택하지 않았다. 합성 slice 예시(`fixtures/modules/slices/input`, 최소 예산, 호출 상한 15)에서 보낸 파일이 39개에서 28개로 줄었기 때문이다. 너비 우선에서는 39개를 모두 보내고 89줄 파일은 71줄까지 보낸다(이전 50줄 창은 50줄). 이전 범위 산출물은 계속 읽는다.
3. **선택기는 위치다.** 문서 계약·호출 근거·진단 등 기존 선택기와 그 창별 한도는 그대로 두고 먼저 배정한다. 선택기 창이 같은 요청의 단위 안에 있으면 원문 없이 `within` 참조로 보낸다. 근거 ID와 기록은 바뀌지 않는다. overview의 발췌 수는 이제 8개가 아니라 예산이 정한 수(기본 64개)까지다.
4. **줄 번호와 인용.** 원문은 요청을 인코딩할 때만 줄 번호가 붙는다. 모델은 `<ID>:<시작>-<끝>`으로 인용하고, 워커는 보낸 발췌 안인지 확인한 뒤 그 범위의 결정적 근거 ID(`origin: cited`)로 바꿔 저장한다. 발견과 보고서 발췌는 좁힌 범위를 가리킨다. 80줄보다 긴 발췌는 범위 없이 인용할 수 없다. 문서 계약 대조와 계약 후속 검토의 코드 근거는 범위를 확인하되 발췌의 원래 ID를 저장한다. 대조가 계약·위치 선택과 발췌 ID로 묶여 있기 때문이다. 모든 인용은 이전처럼 스냅샷 바이트로 다시 확인한다.
5. **서술과 후보.** 서술 필드는 출력 예산에 따라 최대 1,200바이트(지침 360자), 실패 과정은 2,400바이트다. 후보 수는 보낸 코드 32 KiB마다 하나씩 늘어 출력 예산이 정한 상한(4~12)까지다. 지어낸 ID, 실행 주장, 범위 확대, 모델의 `critical`을 거부하는 규칙은 그대로다.
6. **verify 입력.** 인용된 범위를 감싸는 선언(`origin: declaration`)을 인용 바로 뒤에 보낸다. 호출자·테스트 확장은 인용된 발췌만 기준으로 찾는다. 앞 역할의 긴 단위 안에 있던 호출자가 이전처럼 빠지지 않게 하기 위해서다. 요청 순서는 인용, 선언, 확장, 인용한 파일의 긴 단위, 짧은 문맥이다.
7. **기록과 보고서.** 검토 기록 schema 0.7을 모든 역할과 slice가 쓴다. 근거 256개, 후보 16개(`_1`~`_16`), 서술 1,200바이트, `mechanism`, origin cited·header·declaration을 받는다. 기록 상한은 1 MiB다. 0.2~0.6 기록은 이전 한도로 계속 읽는다. 보고서 생성기는 20이고 서술 상한은 생성기 버전으로 정한다. 실패 과정은 발견의 추론 주장으로 보인다. 0.6 기록은 HTTP 코드와 테스트를 함께 읽었을 때만 쓰였으므로 보고서 검증기는 decoder 이름으로 그 읽기를 확인했다. 0.7은 모든 역할이 쓰므로 보고서 본문만으로는 그 읽기가 있었는지 알 수 없다. 검증기에 그 사실을 알릴 보고서 필드를 더하는 안은 보고서 schema를 바꾸므로 이번에 하지 않았고 한계로 적었다([모델 검토](REVIEW.md#한계)). 생성기는 기록의 `workflow_reading`이 있을 때만 관련 흐름을 만든다.
8. **지침.** `prompts/review` 2.7.1에서 공통 지침에 줄 범위 인용과 짧은 문단 서술, 조사 지침에 파일 사이 호출 관계와 후보의 여섯 요소, 검증 지침에 감싸는 선언과 다른 파일 테스트를 최소한으로 더했다. 역할 계약 문자열도 같은 내용으로 바꿨다. 그래서 역할 digest와 Go 입력 고정값(`TestGoReviewInputsUnchanged`)을 다시 고정했다. 가짜 upstream 회귀 실행은 통과했다. 실제 모델로 개정 품질을 검증하지는 않았다([평가](EVALUATION.md)의 절차가 필요하다).
9. **제한시간과 relay.** 호출 제한시간 기본을 600초로 올렸다. 기본 예산의 요청을 읽고 출력 한도까지 쓰는 호출이 멈췄을 때의 상한으로 정한 추정이고 측정값이 아니다. 실제 호출 시간을 보고 다시 정한다. 관리형 OpenCode의 relay 모델은 출력 한도를 출력 예산으로, 문맥 한도를 요청 바이트 + 16,384 + 출력 예산으로 선언한다(A39 6의 OpenCode 기본 출력 한도를 대신한다). 어댑터의 입력 한도는 1 MiB, 응답 보관 한도는 512 KiB다. QA 예산 relay는 요청당 입력을 요청 예산에 맞추고(기본 278,528바이트), 출력 한도를 설정으로 받으며(`--max-output-tokens`, 기본 16,384), 장부 상한을 25 USD까지 받는다. 응답 전에 최대 입력·출력으로 예약하고 보고된 사용량으로 정산하는 보수적 차감은 그대로다. 실패·사용량 미보고 호출은 예약 전체를 차감한다. relay의 최악 요율로 입력과 출력이 기본 한도에 닿는 요청은 약 3.1 USD를 예약한다. 출력 한도가 예약에 들어가므로 가짜 upstream 회귀 실행의 작은 요청(입력 약 5천 토큰)도 요청당 약 0.52 USD를 예약했다. 예산이 작은 장부에서는 `--max-output-tokens`를 낮춘다. relay 입력 한도의 16,384바이트는 OpenCode가 덧붙이는 메시지 몫이다. 가짜 upstream 회귀 실행에서 잰 몫은 요청마다 5,178~5,181바이트였다(시스템 문구 4,574바이트와 identity 파일 읽기 문구, 작업 경로 길이에 따라 조금 달라진다). 남는 여유는 약 11,200바이트다. OpenCode 1.19.5는 provider 응답 헤더와 다음 스트림 조각을 각각 300초까지만 기다리고(`headerTimeout`·`chunkTimeout`), relay는 upstream 답이 끝나야 헤더를 보낸다. 가짜 upstream이 320초 늦게 답하고 호출 제한시간이 400초일 때, 두 대기를 정하지 않은 설정은 300초에 요청을 끊고 같은 요청을 다시 보냈다. relay는 버려진 첫 답을 차감하고 두 번째 요청도 upstream에 보냈으며, 호출은 400초에 `model_timeout`으로 끝났다. CODEYE가 쓰는 provider 설정(relay, 키 파일, native)은 이제 두 대기를 호출 제한시간으로 정한다. 같은 조건에서 upstream 호출 한 번으로 327초에 답을 받았다(`TestLiveRelaySlowAnswer`). native provider에 운영자가 정한 값은 그대로 둔다. OpenCode 자체 provider(설정 없이 `opencode/…`)는 CODEYE가 provider 설정을 쓰지 않으므로 OpenCode 기본을 따른다. relay는 앞 요청을 기다리는 동안 연결을 끊은 클라이언트의 요청을 예약·전달하지 않는다. 전달한 뒤 끊긴 요청은 이미 upstream에 갔으므로 그대로 차감한다.
10. **근거 계보.** 근거 ID는 위치에 묶이므로 verify가 만든 범위(감싸는 선언, 확장 창, 다시 좁힌 인용)가 앞 단계 발췌와 같은 ID일 수 있다. 실제 Go·Java 프로젝트의 가짜 upstream 실행에서 한 함수만 있는 파일의 감싸는 선언이 조사 단계가 보낸 파일 단위와 같아 `origin: declaration`으로 기록됐고, 보고서가 verify 기록을 `review_lineage_mismatch`로 제외해 필수 검토가 수행되지 않았다. 보고서의 엄격한 규칙(같은 ID는 앞 단계 항목 그대로)은 유지하고 워커가 따르게 했다. verify는 그런 범위를 앞 단계 항목으로 보내고 기록하며, 기록을 쓰기 전에 같은 검사(`record.CarriesUpstreamEvidence`)로 확인해 어긋나면 `review_lineage_mismatch`로 실패한다. 보고서와 `validate_bundle.py`도 같은 검사를 쓴다. 보고서가 위치만 같으면 출처 표시가 달라도 받게 하는 안은 기록이 앞 단계 근거를 바꿔 적는 것을 허용하므로 채택하지 않았다. 후보가 인용하지 않은 좁힌 범위(강점의 범위 등)는 그것을 담은 발췌가 같은 요청에 남을 때만 보낸다. 담은 단위 없이 보내면 기록 검사(`checkCitedRanges`)가 verify 전체를 실패시켰기 때문이다.
11. **문서 계약 대조의 인용과 거부.** 전체 조사의 문서 계약 대조가 `contract_comparison_invalid`로 거부되면, 후보가 유효해도 응답 전체가 거부되어 필수 검토가 끝나지 않았다. 합성 파일로 재현한 원인은 다음과 같다. 대조의 코드 근거는 범위를 확인한 뒤 발췌의 원래 ID를 저장했다. 그 발췌는 이제 파일 전체 단위이므로 같은 파일의 Javadoc·docstring·rustdoc 줄을 담는다. 그래서 구현이 인용한 문서와 겹치면 안 된다는 규칙과 문서화된 API 본문 안이어야 한다는 규칙을 만족할 수 없었다. 소스 안 문서가 없는 계약에서도 같은 단위의 두 범위가 같은 ID로 겹치는 경우, 범위를 붙인 문서 ID, 80줄을 넘는 범위, 다섯 개 이상의 근거가 모두 같은 하나의 코드로 거부됐다. 다음을 정한다. (가) 대조의 코드 근거는 후보처럼 좁힌 범위를 저장하고, 두 규칙은 그 범위로 판단한다. 80줄보다 긴 발췌를 범위 없이 인용하면 거부한다. 어느 줄이 계약을 구현하는지 말하지 않기 때문이다. 역할 계약 문자열에 이 규칙과 근거 수 한도를 적는다. (나) 거부 조건마다 고정 코드를 두고, 복구 요청에 대조 번호·필드·코드를 함께 보낸다. 하나의 코드로는 모델이 무엇을 고칠지 알 수 없어 복구도 매번 실패했다. (다) 대조는 선택 항목이다. 형식 복구를 쓴 뒤에도 틀린 대조는 그 대조만 빼고 `contract_comparison_omitted`를 남긴다. 보고서는 그 계약을 미확인으로 보이고 문서 절의 분석 공백에 적는다. 후보 오류는 이전처럼 응답을 거부한다. 형식 복구 전에 바로 빼는 안은 모델이 고칠 기회를 버리므로 채택하지 않았다. 계약 후속 검토는 앞선 대조가 인용한 범위를 담은 발췌가 함께 갈 때만 보낸다. 강점은 이전부터 항목마다 뺐고, 위치 선택(`contract_probe`)도 틀리면 한계만 남긴다. verify는 후보마다 판정을 따로 받는다. interpret의 한계 항목 하나가 틀리면 응답 전체를 거부하는 동작은 그대로다. 후보 근거 6개, verify 근거 목록 8개·조건 목록 4개의 한도가 역할 계약 문자열에 없어서 지침 2.7.1에서 적었다. 이 개정의 품질은 합성 회귀 집합으로 다시 확인해야 한다. (A59에서 후보 오류와 interpret 한계 항목의 형식 오류도 항목에서 정리하도록 바꿨다.)

**A59 — 형식 오류는 복구 한 번 뒤 항목에서 정리하고, 일부만 판정한 검증도 보고서에 싣는다.** (기록 2026-11-24) REQ-010/011/012/013/027, NFR-007과 TC-288에 대해 다음을 확정한다. A58 11의 "후보 오류는 이전처럼 응답을 거부한다"와 "interpret의 한계 항목 하나가 틀리면 응답 전체를 거부하는 동작은 그대로다"를 바꾼다. 실제 모델로 돌린 검토에서 verify의 두 호출이 모두 `citation_range_missing`(범위 없는 긴 발췌 인용)을 내고 후보 하나가 격리되어 필수 verify가 `failed`(`review_output_incomplete`)로 끝났다. 보고서는 수락된 다른 판정까지 버리고 모델 발견 9건을 모두 `unreviewed`로 게시했다. 지금까지의 실제 모델 실패는 모두 같은 모양이었다. 모델이 실제로 보낸 발췌를 가리켰지만 인용 형식이나 항목 하나의 규칙이 틀렸고, 그 하나가 단계 전체를 잃게 했다.

1. **두 분류.** 모든 출력 오류 코드를 무결성과 형식으로 나눠 등록한다([출력 오류 분류](REVIEW.md#출력-오류-분류)). 무결성은 플랫폼이 받을 수 없는 내용(요청에 없던 ID·관찰, 보내지 않은 줄, 실행 주장, 넓힌 범위, 모델의 `critical`, 근거 없는 판정, 읽을 수 없는 결과)이고 처리는 이전과 같다. 형식은 실제로 보낸 발췌를 가리키는 인용의 정밀도 문제나 항목 하나의 규칙 위반이다. 등록하지 않은 코드는 무결성으로 다룬다. 문서의 표와 등록, 시험이 읽는 기록의 코드를 시험이 대조한다.
2. **복구 한 번, 그다음 항목 정리.** 형식 오류는 형식 복구를 한 번 요청한다. 복구 요청은 항목(목록과 번호, verify는 후보 ID)·필드·인용한 발췌 ID와 코드를 담고 모델 서술은 담지 않는다. 복구 뒤에도 남거나 복구를 보낼 수 없으면(호출 상한, 요청 크기, 입력, 뒤 호출의 timeout·거절·모델 오류) 플랫폼이 항목 안에서 정리하거나 그 항목만 빼고 한계를 남긴다. 단계는 유지한다. 취소는 정리하지 않는다. 복구 전에 바로 정리하는 안은 모델이 고칠 기회를 버리므로 채택하지 않았다.
3. **범위가 없거나 틀린 긴 인용.** verify 근거와 반대 근거는 같은 후보가 인용한 범위가 그 발췌 안에 있으면 그 범위(`citation_range_from_candidate`), 없으면 보낸 발췌 전체(`citation_range_unspecified`)로 정리한다. 강점, 문서 계약 대조, 계약 후속 검토는 발췌 전체로 정리하고, 대조는 대조 규칙으로 다시 검사한다. 문서·manifest 근거에 붙인 범위는 문서·환경 역할에서도 형식 오류(`citation_range_invalid`)이고, 복구 뒤에는 범위를 지우고 그 근거 ID로 받는다(`citation_range_unspecified`). 이전에는 그런 ID를 요청에 없던 ID(`evidence_id_unknown`)로 보아 단계를 잃을 수 있었다. 80줄을 넘는 범위는 앞 80줄로 자르지 않고 범위를 정하지 않은 인용으로 본다. 자르면 모델이 가리킨 줄이 잘릴 수 있지만 보낸 발췌 전체는 그 줄을 모두 담는다. 조사 후보와 해석 가설은 정리하지 않고 뺀다(`review_candidate_omitted`, `interpretation_items_omitted`). 후보의 근거는 결함의 위치인데 파일 전체는 위치를 말하지 않기 때문이다. 반대 근거를 후보의 범위로 정리하면 그 범위가 반박하는 줄을 담는다는 보장이 없다. 이 한계는 판정의 한계 코드로 밝히고 [모델 검토](REVIEW.md#한계)에 적었다.
4. **반복·초과와 항목 규칙.** 반복 ID를 빼고 앞에서부터 한도까지 남긴다(`citation_list_trimmed`, `verification_list_trimmed`). 서술·근거·요구 누락처럼 항목 하나의 규칙 위반은 그 항목을 빼고 역할별 한계(`review_candidate_omitted`, `interpretation_items_omitted`, `document_items_omitted`, `environment_notes_omitted`)를 남긴다. 항목을 빼서 environment·interpret가 비면 응답은 거부되고 그 선택 역할은 실패한다. 두 역할의 기록은 항목이 하나 이상이어야 하고, 이 규칙을 바꾸면 기록 schema가 바뀌므로 유지했다. 남은 한계로 [모델 검토](REVIEW.md#한계)에 적었다. 정리한 기록은 `review_output_degraded`를 갖고, 정리한 호출은 `accepted`이면서 `output_errors`에 원래 코드를 남긴다.
5. **보고서의 뺀 항목.** 뺀 항목은 그 절의 분석 공백이다. 모델 후보나 가설을 뺀 보고서는 조치 항목이 없어도 `no_actionable_findings`가 아니라 `inconclusive`다. 뺀 후보는 무엇이었는지 확인되지 않았기 때문이다.
6. **일부 후보만 판정한 verify.** task 상태는 정직하게 둔다. 판정하지 못한 후보가 남은 verify는 이전처럼 `failed`(`review_output_incomplete`, 예산으로 보내지 못한 후보는 `review_input_incomplete`)다. 보고서 생성기 21은 그 task의 수락 기록이 계보 검사를 통과하면 판정을 발견에 싣고, 판정하지 못한 후보만 사유와 함께 `unreviewed`로 둔다. `coverage.ai_review`에서 그 task의 결과는 `accepted_incomplete`이고 수락으로 센다. 그래서 다른 필수 역할이 모두 수락됐으면 `ai_review`는 `performed`다. 필수 task가 실패했으므로 보고서는 `partial`이고 판정은 조치 항목이 없으면 `inconclusive`다. 보고서 한계 `review_verification_incomplete`와 분석 공백 `role_accepted_incomplete`가 남는다. `ai_review`를 `partial`로 두는 안은 수락한 판정이 있는데도 검토가 일부만 수행된 것처럼 보이게 하고, 이미 보고서 상태·공백·한계가 미완을 나타내므로 채택하지 않았다. 생성기 20 이하의 보고서에 `accepted_incomplete`가 있으면 검증이 거부한다. 모듈별 장부의 검토 완료 파일 수는 미완 verify를 완료로 세지 않는다.
7. **버전.** 보고서 생성기는 21이다. 같은 사실에서 판정·발견·한계가 달라지기 때문이다. 검토 기록 schema는 0.7을 유지한다. 필드와 형식이 바뀌지 않았고, 호출 순서 검사는 `review_output_degraded`가 있는 기록에서만 정리한 호출 뒤의 실패 호출을 받는다. 이전 기록에는 이 한계가 없어 같은 규칙으로 읽힌다. 역할 계약 문자열과 복구 규칙에 긴 발췌의 유효한 인용(ID와 범위, 80줄 이하, 요청의 ID 형식을 따른 예시)과 verify 복구의 `issues`·`range_required_evidence`를 적고, 공통 지침(`00-core.md`)과 검증 지침(`verify.md`)에 같은 인용 규칙을 한 문장씩 더해 검토 지침은 2.8.0이다. 지침 개정이므로 합성 회귀 집합 실행이 필요하지만 이 변경에서는 실행하지 않았다.
8. **시험.** scripted caller와 dry run 가짜 upstream이 각 형식 오류를 두 번 내는 경우(첫 응답과 복구 응답)를 역할마다 재생한다. 가짜 upstream은 `--shape-errors RATE`로 정한 비율의 항목에 매 호출(복구 포함) 형식 오류를, `--integrity-errors RATE`로 verify 판정에 요청에 없던 근거 ID를 넣는다. 후보 하나가 격리된 verify가 다른 판정을 게시하는 보고서를 전체와 slice로 시험한다. 실제 모델로 이 개정의 효과를 측정하지 않았다. 합성 회귀 집합 실행이 필요하다([평가](EVALUATION.md)).

[모델 검토](REVIEW.md) · [안내서](GUIDE.md#모델-검토-설정)

**A61 — 모든 도구 진단을 묶어 분류하고, 도구 finding의 심각도는 분석기 팩의 표가 정한다.** (기록 2026-11-25) REQ-007/009/010/011/012/013/027, NFR-007과 TC-292~300에 대해 다음을 확정한다. [분석기](ANALYZERS.md#기본-심각도)의 "도구 finding은 모두 `low`"를 바꾼다. 해석 역할(`review.interpret`) 한 번이 관찰 8개만 다루어 나머지 진단이 조치 항목에 오르지 못했다. A37 2·A45 1의 결정적 계획(slot 수와 작업 키는 manifest·범위·상수로만 정함)과 A59의 출력 오류 처리, TC-102(도구별 finding 유지)는 유지한다.

1. **기본 심각도.** 분석기 팩마다 규칙 계열 표를 두고 규칙 계열이 `info`·`low`·`medium`·`high` 중 하나를 정한다. `critical`은 기본값이 될 수 없다. 표는 구조화 데이터(분석기 ID, envelope의 규칙 팩 ID·버전, 규칙 ID, 원시 등급)만 읽고 모델은 관여하지 않는다. 원시 등급은 관찰에 그대로 남는다. 표에 없는 규칙과 표가 없는 분석기는 `low`다. 표는 자기가 쓰인 규칙 팩 버전 목록을 갖고, envelope의 버전이 목록에 없으면 `low`로 둔다. envelope의 규칙 팩 버전은 올리지 않았다. run 비교의 규칙 문맥(TC-104)이 그 버전에 묶여 있어, 표만 바꿨는데 이전 실행과의 비교가 끊기지 않게 하기 위해서다. 쓰인 표는 보고서 도구 행의 `severity_table`로 남는다.
2. **분류 slot.** 적격 소스 파일 12개마다 한 slot(최소 2개, 최대 24개, 적격 파일이 없으면 0)인 `review.triage.tNNN`·`review.verify.tNNN` 쌍을 계획한다. 판정 필수가 아니다. 쌍은 계획의 끝, 모듈 slice와 문서 계약 후속 검토 뒤에 온다(호출 몫은 7). 진단 수는 계획 때 알 수 없으므로 slot 수는 파일 수로만 정한다. 분석기 산출물이 정해진 뒤 실행 때 묶음을 slot에 배정하고, 묶음이 배정되지 않은 slot은 모델을 부르지 않고 `no_review_scope`로 끝난다.
3. **대상과 묶음.** 대상은 수락된 분석기 산출물의 진단 중 소스 억제·구조 지표·비밀값 탐지가 아닌 것이다. 수락된 해석 후보가 이미 다룬 진단은 다시 보내지 않는다. 같은 분석기·규칙·검토 단위의 진단을 한 묶음으로 하고, 두 도구가 같은 단위의 같은 줄에서 병합 계열이 같은 규칙을 보고하면 한 묶음(`cross_tool`)으로 보낸다. 이 병합은 분류 요청에만 쓰며 도구 finding은 도구마다 남는다(TC-102). 진단 64개를 넘는 묶음은 나누고, `cross_tool`은 나뉜 조각마다 그 조각의 도구가 둘 이상일 때만 붙는다. 기록 검사와 묶음 검사가 같은 규칙을 확인한다. 묶음은 기본 심각도, 진단 수 순으로 요청 예산 안에 채우고, 한 요청에서 같은 단위는 한 번만 보낸다. 위치·단위가 없거나 비밀값 선별이 보류한 파일의 진단, slot을 다 써서 남은 묶음은 분류하지 않고 한계 코드로 남긴다. 깨끗하다고 보이지 않는다. 도구 메시지를 보낼지는 해석 역할과 같은 한 규칙이 정한다.
4. **출력.** 묶음마다 `problem`(조건·영향·고칠 방향·묶음 문맥 안의 인용), `harmless`(코드 근거와 인용), `unclear`(무엇이 더 필요한지) 중 하나다. 모델은 도구 상태·수·원시 등급·규칙·기본 심각도를 바꾸지 못하고 심각도를 정하지 않는다. 출력 오류는 A59를 따른다. 형식 오류는 남은 묶음과 그 발췌만 담은 복구 한 번 뒤 그 묶음만 빼고(`triage_item_omitted`, 첫 답의 형식 오류 뒤 복구 답에서 빠진 묶음도 같다), 무결성 오류(요청에 없는 묶음·근거 ID)는 거부한다(`triage_item_rejected`). 다른 묶음의 발췌 인용은 형식 오류이고 복구 뒤에는 자기 묶음의 인용만 남긴다. 한 출력에 같은 묶음의 답이 둘이면 앞 답이 받아들여졌어도 `triage_group_duplicate`다. JSON이 아닌 출력(출력 토큰 한도에 잘린 답이 흔한 경우)은 형식 오류이고, 재시도는 그런 답마다 남은 묶음의 앞 절반만 묻고(역할 호출 세 번 안에서) 나머지는 `triage_item_omitted`로 둔다. 모든 호출이 JSON이 아니면 그때만 task가 실패한다. 분류한 묶음이 하나도 없으면 task가 실패한다. 요청을 만들지 못했거나 취소된 slot도 호출과 보낸 묶음(모두 미분류)을 담은 실패 기록을 남긴다.
5. **발견.** 문제 묶음은 후보 `triage_N`(origin `triage`)이 되고 같은 slot의 `review.verify.tNNN`이 검증한다. 도구 진단, 모델 후보, 검증 판정은 서로 다른 기록이고 관찰 ID로 연결된다. 무해 판단은 도구 finding을 숨기지 않고 이유와 인용을 붙인다. 보고서 생성기 22는 지지된 문제 묶음을 조치 항목에 올리고, 반증된 묶음은 접힌 도구 진단의 반증 칸에 둔다.
6. **수.** 보고서의 `code_review.diagnostic_triage`는 대상 진단, 분류한 진단, 해석 후보가 다룬 진단을 보고서 자신의 관찰과, 수락되고 계보 검사를 통과한 기록의 구조화 필드에서 센다. 나머지는 "분류하지 않음"이다. 모델이 쓴 숫자는 쓰지 않는다.
7. **호출 상한과 몫.** 분류 slot은 같은 attempt 호출 상한을 쓴다. 지금까지 측정한 품질 향상은 모듈 slice가 호출 20회 안에서 모든 줄을 보낸 데서 나왔으므로 분류가 그 몫을 먼저 쓰지 않게 한다. 계획 순서는 전체 역할, `review.scope`, 모듈 slice, 문서 계약 후속 검토, 분류 쌍이다(작업 키는 같다). 받아들이는 규칙은 실행 때 정한다. 전체 역할이 남긴 호출을 L, 아직 보낼 줄이 있는 slice 수에 slice 입장 예비(2)를 곱한 값을 필요량으로 한다. 필요량이 L 이하이면 분류 몫은 0이다. slice는 줄이지 않고 분류는 slice가 쓰고 남긴 호출을 쓴다. slice가 상한을 거의 다 쓰면(남은 호출이 둘 미만) 분류는 하나도 실행되지 않는다. 분류에 최저 몫을 두면 이 경우 slice가 줄어 모든 줄을 보내지 못하므로, slice가 다 들어가는 경우에는 분류의 최저 몫을 두지 않았다. 필요량이 L을 넘으면 L 16회마다 분류 쌍 하나(호출 2)를 몫으로 떼어 두고(최소 한 쌍, 묶음이 배정된 slot 수 이하), slice와 문서 계약 후속 검토는 그 몫을 쓰지 않는다. 첫 slot은 심각도가 가장 높은 묶음을 담는다. 16은 상한 20(평가 실행)에서 한 쌍, 기본 99에서 다섯 쌍이 되게 한 값이다. 상한 20에서 slice는 쌍 하나만큼만 양보하고, 99에서도 호출 대부분이 slice에 남는다. slice가 몫을 다 쓰지 않으면 남은 호출은 분류가 쓰고, 분류가 몫을 다 쓰지 못하면 남은 호출은 그대로 남는다(slice는 이미 끝났다). 몫은 attempt마다 첫 slice 입장 때 한 번 정해 scratch에 둔다. 분류 slot은 분류와 검증에 쓸 두 호출이 남을 때 시작한다. 범위 산출물의 `calls_before_slices`는 전체 역할의 호출만 센다. 보고서 장부는 분류 slot의 호출을 slice처럼 그 기록에서 더한다. 이 저장소의 가짜 upstream 실행(상한 20)에서 바꾸기 전에는 분류 slot 6개가 호출을 먼저 써서 모듈 slice가 하나도 들어가지 못했고(새로 보낸 줄 0), 바꾼 뒤에는 slice 5개(새 줄 441)와 분류 slot 1개가 들어갔다. 상한 99에서는 slice가 30개에서 41개로, 분류한 진단이 851개에서 493개로 바뀌었다. 실제 모델의 비용·품질 변화는 측정하지 않았다.
8. **버전.** 검토 기록 schema는 0.8(분류 기록, `triage_groups`, slot 키 `tNNN`), 보고서 생성기는 22, 검토 지침은 2.9.0(분류 역할 지침 `triage.md`와 역할 계약)이다. 이전 리비전은 `diagnostic_triage` 없이 이전처럼 보인다. 지침 개정이므로 합성 회귀 집합 실행이 필요하지만 이 변경에서는 가짜 upstream의 dry run만 했다([평가](EVALUATION.md)).
9. **순위와 비교.** 발견을 줄 세우거나 자르는 목록(PR 댓글, 요약의 우선순위, 보조 경로 발견 목록)은 검증 상태를 먼저 본다. 순서는 재현, 지지, 아직 확인하지 않은 분류 문제, 그 밖의 미확인(도구 finding·모델 후보), 반증이고 심각도는 같은 상태 안에서만 본다(요약의 우선순위는 재현과 지지를 한 상태로 둔다. 보고서 검사가 저장된 이전 요약을 다시 계산하기 때문이다). 표가 도구 finding에 `high`를 줄 수 있게 되어, 심각도를 먼저 보면 미검토 도구 finding이 지지된 발견을 짧은 목록 밖으로 밀어내기 때문이다. run 비교에서 두 쪽의 분석기 행이 다른 표를 썼으면(표 이전 생성기 포함) 도구 finding의 심각도 차이는 발견의 변경이 아니고, 비교의 도구 문맥 차이 `tool:<analyzer>:severity_table` 하나로 보고한다. 위치·규칙·메시지가 같은 진단들의 원시 등급이 다르면 한 도구 finding은 그중 높은 기본 심각도를 쓴다.

**A62 — 시험·예제 등 배포 코드가 아닌 경로의 도구 진단은 기본 심각도를 낮추고 분류에서 뒤에 둔다.** (기록 2026-11-25) REQ-007/009/010/011/013, NFR-007과 TC-301~303에 대해 다음을 확정한다. A61 1의 표는 경로를 보지 않았고, 실제 프로젝트 하나를 실제 모델로 돌려 독립 판정자가 분류 결정을 소스와 대조한 결과가 그 한계를 보였다. 시험·예제 코드의 진단이 대부분이었고 기본 심각도가 배포 코드와 같았다([평가 결과](EVALUATION-RESULTS.md#분류-묶음의-독립-판정)). 검토 지침과 역할 계약은 바꾸지 않았다(유료 회귀 실행 없이 입력을 바꾸지 않는다). 결정적 규칙만 더한다.

1. **경로 규칙.** 도구 진단의 파일이 시험·예제·벤치마크·생성물·외부 코드 경로이면 계열의 표 심각도를 그 계열의 "배포 코드가 아닌 경로" 등급으로 낮춘다. `high`·`medium` 계열은 `low`, 중단 경로·성능·유지보수 계열은 `info`, `deprecated_api`·`unused_code`는 `low` 그대로(남은 값이 논리 실수를 가리킬 수 있고 사용 중단 API는 예제의 문서 낡음을 알린다), 문서·스타일·서식은 `info`다. `info`보다 낮추지 않고 표에 없는 규칙(`low`)은 경로와 상관없이 그대로다. 원시 등급은 건드리지 않는다. 낮춘 finding의 사유는 계열과 경로 규칙 버전을 담은 고정 문장이고 코드 미포함 내보내기가 보존한다. 대안으로 모두 `info`로 내리는 안은 시험 코드의 동시성·널 역참조 같은 진짜 문제를 지나치게 숨겨 채택하지 않았다. 경로가 시험이어도 도구 진단을 지우거나 접지 않는다.
2. **경로의 종류는 하나의 공용 규칙이 정한다.** `record.PathClass`가 시험 경로 규칙(`IsTestPath`)과 기본 보조 경로 규칙(`DefaultSecondary`)에 벤치마크 디렉터리(`benchmark`·`benchmarks`·`benches`)를 더해 파일 경로만으로 정한다. 보고서 생성기는 노드 설정이나 파일 머리의 생성 표지를 보지 못하므로 쓰지 않는다. 그래서 도구 finding의 심각도와 분류 계획의 순서가 같은 값을 읽는다. 벤치마크 구간을 `DefaultSecondary`에 넣지 않은 것은 검토 우선순위와 범위 산출물(모델 입력의 순서)이 바뀌기 때문이다. Go의 벤치마크는 `_test.go`이므로 시험 규칙이 이미 덮는다.
3. **기록과 비교.** 도구 행의 `severity_table`을 `<규칙 팩>/<표 버전>+<경로 규칙>`(`paths.1`)으로 적는다. 경로 규칙을 바꾸면 버전을 올리고, run 비교는 이 값이 다르면 A61 9와 같이 심각도 차이를 발견의 변경으로 세지 않고 도구 문맥 차이로 한 번 보고한다(표를 올리는 방식을 따르지 않고 규칙 버전을 한곳에 둔 것은 모든 분석기 표를 건드리지 않기 위해서다). 관찰은 `path_class`로 파일의 종류를 싣고 접힘의 경로별 수와 종합의 `diagnostics_not_shipped`가 이를 읽는다. 보고서 생성기를 23으로 올렸다. 같은 입력에서 도구 finding의 심각도와 관찰이 달라지기 때문이다. 이전 리비전은 그대로 읽고 그린다.
4. **분류 순서.** 묶음은 (낮춘) 심각도가 높은 순, 같은 심각도에서는 배포 코드의 묶음이 먼저다. 계획의 slot 수와 작업 키, 묶음을 담는 한도는 그대로이고 요청의 `default_severity`도 표 값 그대로다. 담지 못한 묶음은 이전처럼 분류하지 않음으로 남는다. 분류 몫은 그대로이므로 몫이 작을 때(호출 상한 20에서 한 쌍) 그 몫이 배포 코드의 진단에 먼저 쓰인다.
5. **한계.** 파일 경로 규칙은 배포 코드와 시험 코드를 완전히 가르지 않는다. 경로 규칙이 시험으로 보지 않는 시험 보조 코드(예: 규칙이 없는 이름의 시험 도구 디렉터리)는 배포 코드로 남고, 배포 코드가 `vendor`나 `gen`이라는 이름의 디렉터리에 있으면 낮아진다. 시험 코드의 진짜 결함이 `low`로 보이는 것은 이 규칙의 비용이다(진단은 접히지 않고 분류 몫의 뒤에서 처리된다). 측정은 사례 하나이고 모델이 `unclear`로 남긴 시험 코드 진단을 모델이 판정하게 하는 일은 지침을 고쳐야 하며 유료 회귀 실행 뒤로 미뤘다([로드맵](ROADMAP.md#분석-품질-개선)).

[분석기](ANALYZERS.md#기본-심각도) · [검토](REVIEW.md#도구-진단-분류) · [보고서](REPORT.md#도구-진단-분류)

**A64 — 독립 검토 쌍을 함께 실행하되, 호출 상한의 판단은 계획 순서로 정한다.** (기록 2026-11-25) REQ-012/013/018/022, NFR-008/009/010과 TC-312~314에 대해 다음을 확정한다. A37 4의 계수 파일과 승인 문턱, A45의 분류 몫, A61의 계획 순서(slice 쌍, `review.contract`, 분류 쌍)는 유지한다. slice가 많은 run은 모델 응답을 하나씩 기다리느라 대부분의 시간을 썼다.

1. **함께 실행하는 범위.** 전체 역할 다섯 개와 `review.scope`는 뒤 작업의 입력을 만들기 때문에 차례대로 실행한다. 그 뒤의 slice 쌍, `review.contract`, 분류 쌍은 서로의 출력을 읽지 않는다. 예외인 `review.contract`(slice 기록을 읽음)는 앞의 단위가 모두 끝난 뒤 시작한다. 쌍 안의 verify는 investigate의 후보를 읽으므로 차례를 지킨다. 요청 생성기, 역할 계약 문자열, 지침 팩은 바꾸지 않았다. 따라서 모델 입력은 같다.
2. **결정 규칙.** 판단마다 계획 순서에서 앞선 단위의 호출과 자기 단위의 호출만 센다. 끝나지 않은 앞 단위에는 task 상한(쌍 6, `review.contract` 2)까지의 범위를 둔다. 범위 전체가 문턱의 한쪽에 있으면 바로 정하고, 걸쳐 있으면 기다린다. task 상한은 역할의 반복 상한과 같은 상수(`record.TaskMaxCalls`)에서 나온다. 계수는 이를 넘는 호출을 거절한다(`review_call_cap_exceeded`). 그래서 역할이 호출을 더 하도록 바뀌어도 규칙의 가정이 조용히 깨지지 않는다. 이 규칙은 앞 단위의 최종 호출 수로 내린 판단과 언제나 같다. 그래서 계획 순서에 대한 귀납으로 요청·응답·상태·보고서가 순차 실행과 같고, 상한도 넘지 않는다. 가장 앞의 끝나지 않은 단위는 바로 정하므로 교착이 없다. 다음 안은 채택하지 않았다.
   - 실제로 쓴 호출만 세는 안: 완료 순서에 따라 승인되는 쌍이 달라진다.
   - 쌍마다 최악의 6회를 미리 떼어 두는 안: 순차 실행이 승인했을 쌍을 거절해 상한을 남긴다.
   - 쌍마다 고정 몫을 나눠 주는 안: 형식 복구가 몫 안에서 잘려 결과가 순차 실행과 달라진다.
   
   상한 근처에서 뒤 단위가 기다리는 것이 이 규칙의 비용이다.
3. **공유 상태.** 결정 규칙의 상태(단위 목록, 끝난 단위, 대기 신호)는 attempt마다 하나이고 그 attempt의 task context로만 전한다. 계수 파일을 읽고 쓰는 일과 판단은 한 잠금 아래에서 한다. 분류 몫을 정하는 첫 입장도 잠금으로 한 번만 일어난다. 작업 사본 복원도 잠금으로 직렬화한다. 전역·프로세스 간 상태는 더하지 않았다. 서버에서는 한 attempt의 task 상태 변경이 동시에 들어온다. 그러나 모든 쓰기는 project → run → attempt → task 행 순서로 잠근다(상태 변경, 진행, 취소, 완료의 task 닫기, claim, 복구). 그래서 이 변경들은 run 행에서 차례로 처리되고 교착이 생기지 않는다. 잠금 순서는 바꾸지 않았다.
4. **병렬도.** 노드 운영자가 `--review-parallel`(서비스 설정 `agent.model.review_parallel`)로 정한다. 기본은 4이고 범위는 1~16이다. 병렬도를 싣지 않은 hello는 1로 읽어 이전 worker와 같게 동작한다. 기본 4는 공급자 동시 요청(worker 수 × 4)과 OpenCode 프로세스 메모리를 작게 유지하는 값이다. 이 저장소를 가짜 upstream(답마다 5초)으로 검토한 결과, 상한 99에서 검토 쌍 구간이 752초에서 264초로 줄었다. 상한 20에서는 상한 근처의 대기 때문에 123초에서 76초로만 줄었다([측정](REVIEW.md#호출-상한과-승인)). OpenCode 프로세스 하나는 약 0.5 GiB를 썼고, attempt 메모리 예약은 고정값 그대로다. 이보다 큰 기본값은 공급자 사용량 제한에 걸릴 가능성만 높인다.
5. **relay와 유료 평가.** 예산 relay는 요청을 하나씩 처리한다(semaphore 1). relay 대기열에서 기다린 시간이 모델 제한시간을 쓰므로, 모델이 relay인 attempt는 1로 실행한다. 에이전트 플래그(hello)의 relay와, 서비스가 attempt마다 설정 파일에서 고르는 relay 모두 해당한다. 서비스의 에이전트는 모델 플래그 없이 시작하므로 hello만 보면 이 경우를 놓친다. 유료 평가 실행은 이 경로이므로 직렬이다. relay가 함께 처리할 때 장부의 상한과 사례별 귀속을 지키는지는 [다음 작업](ROADMAP.md)에 남겼다.
6. **429와 한계.** HTTP 429는 지금처럼 `model_rate_limited`로 해당 task를 실패시키며 CODEYE가 다시 보내지 않는다. 그래서 재시도 폭주는 없다. 대신 병렬도를 높이면 사용량 제한으로 실패하는 task가 늘 수 있다. 그런 실패는 실행 환경의 조건이므로 순차 실행과 결과가 다를 수 있다. 안내서는 병렬도를 낮추라고 적는다. OpenCode·AI SDK 내부의 재시도와 실제 공급자의 동시 요청 한도는 확인하지 않았다. 비용은 병렬도와 관계없이 같고, 쓰는 속도만 빨라진다.

[검토](REVIEW.md#호출-상한과-승인) · [실행](EXECUTION.md) · [안내서](GUIDE.md)

**A76 — 모델의 소스 탐색은 OpenCode 파일 도구가 아니라 플랫폼이 해석하는 단서 후속 조사로 한다.** (기록 2026-11-26) REQ-009/010/011/012/013/027, NFR-007/008과 TC-335~339에 대해 다음을 확정한다. [로드맵](ROADMAP.md#현재-빌드가-놓치는-결함의-발견)의 후보 "모델의 읽기 전용 소스 탐색"을 구현한다. 이 결정은 비용과 계약에 관한 것이다. 탐색이 결함 발견을 늘린다는 품질 주장이 아니며, 효과는 유료 회귀 실행과 봉인 분할에서 잰다.

1. **모양.** 조사 역할은 후보와 함께 단서를 최대 셋 남길 수 있다. 단서는 보낸 코드의 줄과 식별자 하나에서 시작해 필요한 것(`definition`·`callers`)을 말하고, 그 조사의 후보 하나를 반드시 가리킨다. 단서는 후보가 기대는 확인하지 않은 전제를 이어 읽는 수단이고 그 자체로 발견이 아니므로, 후보를 가리키지 않는 단서는 빠진다(`review_lead_omitted`). 플랫폼이 조사 task 끝에서 기존 소스 해석기로 스냅샷에서 찾고, 조사마다 계획된 후속 조사 한 번이 원래 후보·단서·찾은 발췌를 보내 그 조사의 최종 후보를 받는다. 후속 조사는 후보를 고치거나(`refined`) 반박하고(`contested`), 단서마다 다른 문제의 후보 하나를 더할 수 있으며(`added`) 후보를 지우지 않는다. 같은 조사의 verify가 그 후보를 검증한다. 찾은 발췌는 실행 범위, PR 변경 경계, manifest 크기·SHA-256, 생성 파일 제외, 비밀값 선별, 요청별 한도를 거친다. 모호하거나 찾지 못한 단서는 이유 코드를 남기고 짐작하지 않으며, 모델이 이미 가진 코드는 기존 근거 ID로 가리키고 다시 보내지 않는다. [검토](REVIEW.md#단서-후속-조사)
2. **비용.** 예산 relay는 요청마다 최악의 비율로 예약한다(입력 한도 전체와 출력 한도 전체). 도구 반복은 읽기 k번에 요청 k+1번이 들고, k를 미리 알 수 없어 예약과 호출 상한의 계획이 그 상한에 묶인다. 단서 후속 조사는 단서를 남긴 조사 task마다 보통 요청 1번(형식 복구나 재시도까지 2번)이고 계획 때 task로 정해져 상한의 승인 순서에 자리가 있다.
3. **계약.** 도구 반복은 지금의 계약 다섯 가지를 깬다. 한 메시지를 모아 받는 계약(도구 호출은 `policy_blocked`로 막는다), 요청 digest(요청 하나가 호출 하나), 플랫폼이 발급하는 인용 ID(모델이 연 파일의 줄에는 플랫폼의 근거 ID가 없다), 노출 기록(무엇을 보냈는지 요청 전에 정해져야 한다), 비밀값 선별(모델이 고른 경로를 열기 전에 선별해야 한다)이다. 단서 후속 조사는 요청을 플랫폼이 만들므로 다섯 가지가 그대로다.
4. **OpenCode의 단계 상한.** OpenCode 1.19.6 설정에는 agent의 `steps` 필드가 있다. CODEYE가 쓰는 `run --pure`와 지금의 도구 정책에서 이 값이 도구 단계를 정확히 막는지는 시험하지 않았다. 도구 반복은 만들지 않았으므로 이 결정에 쓰지 않았다.
5. **지침.** 지침 2.11.0이 후속 조사 역할(`leads.md`)과, 단서를 받는 조사 요청에만 붙는 단서 계약 문장을 더한다. 조사 지침(`investigate.md`)은 그대로이므로 단서를 받지 않는 조사 요청의 지침 문장은 단서 이전과 같다. 역할 pack digest는 `pack.yaml`의 판이 바뀌어 모두 바뀐다. 조사의 다른 의무는 그대로다. 합성 회귀 집합의 유료 실행 한 번으로 회귀를 확인해야 하며 이 변경에서는 가짜 upstream의 dry run만 했다([평가](EVALUATION.md#회귀-집합-실행)).
6. **호출 대상만 찾는다.** 정의 단서는 인용한 줄에서 실제로 부르는 대상에만 묶는다. Go는 package 이름으로 부른 호출을 그 import package 안에서만 찾고, 그 밖의 호출은 같은 package 소스의 타입 검사(import는 읽지 않는다)로 정해지는 함수와, 수신자의 구체 타입이 정해지는 메서드를 찾는다. 표준 라이브러리, 외부 모듈, 인터페이스와 함수 값을 통한 호출, 타입을 정할 수 없는 값은 찾지 않고(`lead_definition_not_found`), 같은 함수의 선언이 빌드 변형마다 있으면 고르지 않는다(`lead_ambiguous`). 필드 대입은 호출이 아니다. Python·JavaScript는 호출 이름이나 그 import 이름이 식별자일 때만 잇고, 같은 줄의 인자 이름으로는 잇지 않는다. 이름만 같은 다른 선언을 보내면 모델이 틀린 코드로 후보를 고치므로 찾지 못한 것으로 남긴다. 단서 계약 문장이 찾을 수 있는 것과 없는 것을 모델에 말한다.
7. **거두지 않고 반박한다.** 후속 조사가 후보를 지우는 처리는 두지 않는다. 모델 판단 하나로 후보가 검증 없이 사라지면 LLM 서술이 결과를 정하기 때문이다. 반박한 후보는 그대로 verify로 가고, 반박 이유와 인용한 줄이 반대 근거로 함께 실린다(그 판단 문장은 반박이 있는 verify 요청에만 붙는다). verify가 반박을 받아들이면 보고서에 다른 반박된 후보처럼 실린다. 반박은 선언 전체인 찾은 발췌의 줄을 인용해야 하며, 부분 창이나 조사 요청의 줄만으로는 할 수 없다(`lead_contest_evidence_not_resolved`).
8. **부분 창.** 선언 전체가 한 창(60줄·2,400바이트)에 들어가지 않거나 조사 요청의 발췌와 겹치는 정의는 선언 일부를 보내고, 그 창을 요청(`partial_evidence_ids`), 기록(`partial`), 후속 조사 지침의 입력 설명에서 부분 창으로 표시한다. 보이지 않는 줄이 조건을 바꿀 수 있기 때문이다. Python·JavaScript 선언의 끝은 구문 분석이 아니라 토큰으로 정한다(한계).
9. **생성 파일과 scan.** 호출부 단서도 생성 파일의 본문은 읽지 않는다. 호출부 단서의 확장 읽기는 그 단서의 scan 한도(파일 80개·8MiB)를 함께 쓴다.

A76의 2~4(도구 반복의 비용·계약·단계 상한)는 A85가 대신한다.

[검토](REVIEW.md#단서-후속-조사) · [보고서](REPORT.md#단서-후속-조사)

**A77 — 단서 후속 조사는 뒤 작업 전부의 최대 호출이 남을 때만 실행하고, 실행되지 않은 것만으로 단계를 낮추지 않으며, 찾은 선언은 한 창이면 전체를 보낸다.** (기록 2026-11-26) REQ-009/012/013/018/027, NFR-007과 TC-335·336에 대해 다음을 확정한다. A64의 결정 규칙, A37 4의 계수 파일과 A61 7의 분류 몫은 유지한다.

1. **승인.** 후속 조사는 자기 두 호출 뒤에도 계획 순서에서 뒤에 오는 일 전부의 최대 호출이 남을 때만 입장한다. 남겨 두는 것은 자기 verify의 3회, 전체 조사에 계약 probe가 있으면 `review.contract`의 2회, 줄이 계획된 뒤 slot마다 조사·검증 3회씩, 진단 분류 칸마다 분류·검증 3회씩이다. 입장하지 못한 후속 조사는 호출 없이 `skipped_policy`(`leads_not_admitted`)이고, 이을 slot 조사가 상한으로 실행되지 않은 후속 조사는 `leads_slot_not_run`이다. slot마다 입장 예비 2회만 남기면 뒤 작업이 복구나 재시도를 쓸 때 후속 조사가 그 호출을 가져가 다른 task의 결과가 단서 없는 실행과 달라진다(package 12개의 호출 사슬, 상한 17·18, 모든 verify의 첫 답이 `model_output_invalid`). 최대 호출을 남기므로 기존 검증·계약 후속 검토·slice·분류는 어떤 답이 와도 호출을 잃지 않는다. 계획된 줄을 덮는 일이 더 깊은 읽기보다 먼저다.
2. **전체 조사의 slot 수.** 전체 조사의 후속 조사는 `review.scope`보다 먼저 실행되므로 줄이 계획될 slot을 `review.scope`와 같은 계산(`scopeDoc`)으로 미리 구한다. 입력은 스냅샷, 수락된 조사 기록, 설정한 상한, 분석기 결과이고 후속 조사 기록은 입력이 아니다. 계산하지 못하면 계획된 slot마다 조사·검증의 최대 호출을 남긴다. 계획 시점의 slot 수(최대 96·999)를 늘 남기는 안은 거의 모든 프로젝트에서 전체 조사의 후속 조사를 막아 기능이 실행되지 않으므로 택하지 않았다. 이 후속 조사는 또 전체 역할 상한 15회 안에서 verify의 3회를 남긴다. `calls_before_slices`와 상한의 최솟값은 바뀌지 않는다.
3. **상한 안의 측정.** scripted caller에서 기본 상한 99는 줄이 계획된 slot 11개까지 후속 조사를 실행했고 23개부터는 하나도 실행하지 않았다. 상한 20에서는 slot 5개에서도 실행하지 않았다. 모든 경우에 slice 승인, 다른 task의 상태와 단계 상태는 단서가 없을 때와 같았다([측정](REVIEW.md#후속-조사-승인-측정)). 이 예약은 후속 조사를 작은 프로젝트에서만 실행한다. 큰 프로젝트에서 후속 조사를 쓰려면 상한을 줄이 계획된 slot의 조사·검증 최대 호출이 모두 들어갈 만큼 올린다.
4. **단계 상태.** 조사 요청이 단서를 받지 않았거나(`leads_not_offered`), 받았지만 조사가 남기지 않았거나(`no_leads`), 하나도 찾지 못했거나(`no_leads_resolved`), 상한이 입장을 허락하지 않았거나(`leads_not_admitted`), 이을 slot이 실행되지 않은(`leads_slot_not_run`) 후속 조사는 실행이 필요로 하지 않았거나 감당할 수 없던 선택 읽기로 세어 단계를 낮추지 않는다. 입장 거절을 낮춤으로 세면 빠짐없이 끝난 검토 단계가 단서를 받았다는 이유만으로 `partial`이 된다(package 16개의 호출 사슬, 상한 16). 단서를 받은 조사 기록은 남긴 단서가 없어도 0.9와 `lead_limit`을 가지므로 받지 않음과 남기지 않음을 기록에서 구별한다. 모델은 표준 라이브러리, 외부 모듈, 다른 package 타입의 메서드를 흔히 단서로 남기고 이것은 정적 연결로 찾을 수 없다. 이 저장소 사본의 가짜 upstream dry run에서 `no_leads_resolved`만으로 코드 분석 단계가 `partial`이 되었다. task는 `skipped_policy`와 그 사유로 남고, 찾지 못한 단서는 이유별로 기록과 보고서에 센다. 성공으로 쓰지 않는다. 상한이 거절한 후속 조사(`leads_not_admitted`)는 찾은 단서를 읽지 못한 것이라 "읽을 것이 없음"과 다르다. 그래서 단계·판정·AI 검토 상태를 낮추지 않고 역할의 분석 공백도 만들지 않지만(`domain.SkipKeepsStage`), 보고서 요약의 성공하지 않은 작업 목록에는 사유와 함께 실린다(`domain.NothingToReview`에 들지 않는다). 나머지 넷은 입력이 없던 역할처럼 그 목록에서 빠진다.
5. **선언 창.** 호출 연결은 24줄·1,500바이트를 넘는 Go 함수에 끝 반환 줄만 남긴다(계약 대조용). 단서의 창은 60줄·2,400바이트이므로, 어느 언어든 선언 전체가 한 창에 들어가고 조사 요청이 그 선언의 줄을 하나도 보내지 않았으면 선언 전체를 보낸다. 아니면 선언 일부(Go는 끝 반환을 담은 창)를 부분 창으로 보낸다(A76 8). 그 밖의 창(호출부, Go 호출자 확장, 부분 정의 창)은 조사 요청이 보낸 줄을 빼고 보낸다. 요청은 어느 줄을 앞서 보냈는지 표시하지 않으므로, 겹친 줄을 그대로 보내면 그 줄만 인용한 고침·반박은 지침을 따랐어도 새 줄 규칙(6)으로 빠진다. 규칙을 설명하는 대신 따를 필요가 없게 했다. 호출부와 Go 호출자 확장 창은 호출 줄을 하나라도 보냈으면 그 위치가 이미 요청에 있던 것이다. 앞뒤 줄의 나머지만 보내면 호출이 없는 조각(닫는 괄호 등)이 호출부로 서기 때문이다. 호출 줄을 보내지 않았으면 호출 줄이 든 쪽을 보낸다. 부분 정의 창은 나뉘면 찾은 위치의 줄이 든 쪽, 그 줄을 보냈으면 큰 쪽(같으면 앞쪽)을 보낸다. 잘라 내고 남은 쪽 가운데 코드가 없는 것(빈 줄, 괄호, 구두점만)은 어느 창이든 보내지 않는다. 보낼 쪽이 남지 않은 위치는 이미 요청에 있던 것이고, 보낼 다른 위치가 없고 한도·보류로 빠진 위치도 없으면 단서는 `lead_already_in_request`다. 그래서 찾은 발췌의 줄은 모두 조사 요청에 없던 줄이고 `new_lines`는 그 줄을 파일마다 한 번 센다. 기록 검사의 새 줄 규칙은 이 보증을 다시 확인하는 것으로 남긴다.
6. **고침의 범위.** 고친 후보(`refined`)는 새로 읽은 코드에 근거해 글(제목·조건·동작 방식·영향·개선 방향·반론)을 바꿀 수 있다. 시작한 코드, 곧 원래 후보가 인용한 근거 ID는 떠날 수 없다. 원래 인용을 모두(`lead_refinement_citations_dropped`) 그 순서대로 앞에 두어야 하고(`lead_refinement_citations_reordered`), 새 근거 하나나 둘을 그 뒤에 더한다(`lead_refinement_citations_over_cap`). 보고서 발견의 위치는 첫 인용에서 오므로 순서가 바뀌면 발견이 원래 후보의 코드를 떠난다. 순서를 바로잡아 받는 안은 모델의 답을 플랫폼이 고쳐 쓰는 것이라 택하지 않았다. 새 근거는 하나하나가 그 후보를 가리키는 단서의 선언 전체인 찾은 발췌 안에 있고, 그중 하나 이상이 조사 요청에 없던 줄(`new_lines`가 세는 줄)이어야 한다(`lead_refinement_evidence_not_resolved`). 새 근거 둘은 그 후보의 서로 다른 단서에서 올 수 있다. 계약 문장과 지침이 이를 막지 않으므로 모델이 피할 수 없는 거부가 되기 때문이다. 찾은 발췌는 조사 요청이 보낸 줄을 담지 않지만(5) 새 줄 규칙은 기록 검사의 보증으로 남기고, 다른 후보의 단서가 찾은 코드로 고치면 계보가 엉뚱한 단서를 가리킨다. 기록의 처리는 첫 새 근거를 찾은 단서(그 발췌를 가진 그 후보의 첫 단서)를 `lead`로 담는다. 이 넷을 어긴 결과는 복구 요청 없이 그 결과만 빠지고(코드는 그 호출의 출력 오류에, `lead_result_omitted`는 기록의 한계에 남는다) 원래 후보가 그대로 verify로 간다. 고침이 빠져도 원래 후보가 그대로 검증되어 잃는 판정이 없으므로 복구 호출을 쓰지 않는다. 반박도 그 후보를 가리키는 단서의 선언 전체인 찾은 발췌에서 조사 요청에 없던 줄을 하나 이상 인용해야 하고(`lead_contest_evidence_not_resolved`) 처리의 `lead`는 그 단서다. 더한 후보는 자기 단서가 찾은 발췌에서 조사 요청에 없던 줄을 인용해야 한다(`lead_addition_evidence_not_new`). 이 둘은 빠지면 판정이나 후보를 잃으므로 복구를 거친다. 이 규칙이 없으면 새 코드를 읽지 않고도 후보의 글만 약하게 바꿔 verify에 보낼 수 있다. 후보에는 심각도가 없으므로(verify가 받은 후보로 정한다) 심각도를 비교하는 규칙은 두지 않는다. 대신 기록의 `refined` 처리가 원래 후보의 글(`original`)을 담고, 기록 검사와 `record.LeadFollowupMatches`가 그 글이 조사 기록의 후보와 같은지와 인용 규칙(순서, 단서, 새 줄)을 본다. 보고서는 고친 발견에 원래 제목, 단서, 후속 조사 task를 싣고(`lead_refinement`), 화면과 내보내기가 이를 보여 무엇이 바뀌었는지 읽는 사람이 볼 수 있다. 원래 후보가 근거 여섯 개를 모두 썼어도 고칠 수 있도록 고친 후보만 근거를 8개(`record.MaxRefinedEvidence`)까지 인용한다. 더한 후보와 조사 후보의 상한은 6개 그대로다. 기록 schema는 후속 조사 기록과 verify 기록의 후보에만 8개를 받고, 기록 검사는 6개를 넘는 후보를 고친 후보로만 받는다. 보고서의 발견 근거에는 수 상한이 없다.
7. **호출부 창 뒤의 반박.** 호출부 창은 부르는 줄과 앞뒤 세 줄이라 호출하는 함수의 앞쪽 검사가 창 밖에 있을 수 있고, 반박은 그런 창 하나로도 선다. 창을 넓히면 요청마다 찾은 발췌가 커지고 `new_lines`가 늘어나므로 창은 그대로 둔다. 대신 인용한 범위마다 감싼 선언을 주는 verify의 기존 단계(`enclosingDeclarations`)가 반박이 인용한 찾은 발췌에도 적용되어, 선언이 한 단위에 들면 verify가 그 함수 전체를 읽고 판정한다. 후속 조사 지침의 입력 설명이 호출부 발췌는 호출 주변만 보인다고 말한다. 선언이 한 단위를 넘으면 verify도 창만 본다(한계).

[검토](REVIEW.md#후속-조사-계획과-호출-상한) · [구조](ARCHITECTURE.md#검토-대상이-없는-역할)

**A78 — 정의 단서는 단서 전용의 언어별 이름 찾기로 묶고, 읽지 못한 파일은 앵커 언어의 가시성 규칙이 허락할 때만 이유가 된다.** (기록 2026-11-27) REQ-009/010/011, NFR-009와 TC-340~351에 대해 다음을 확정한다. A76 6(호출 대상만 찾는다)을 Python·JavaScript·TypeScript·Rust·C·C++의 정의 단서로 넓힌다. Go·Java의 정의 단서와 모든 호출부 단서는 그대로다.

1. **단서 전용 층.** 정의 단서는 공유 호출 연결(`sourceCalls`)이 아니라 단서 전용의 언어별 이름 찾기로 묶는다. 호출 연결은 계약 대조·문서 대조·호출부 단서가 함께 쓰므로, 그 규칙을 넓히면 단서와 관계없는 요청이 바뀐다. 단서 전용 층은 호출 연결을 바꾸지 않고, 단서를 묻지 않는 가짜 upstream dry run의 요청 dump는 바꾸기 전과 같다. Rust·C·C++ 앵커를 토큰으로 읽지 못하면(토큰 한도, C++ 원시 문자열·숫자 구분자) 호출 연결이 정하고, Rust 이름 찾기가 정하지 못한 호출(멤버 호출, 다른 모듈로 가는 경로 호출)도 호출 연결의 `use` 연결이 정한다. Python·JavaScript·TypeScript 앵커를 토큰으로 읽지 못하면 묶지 않는다.
2. **이름 범위.** 같은 파일의 정의는 export 여부와 관계없이 받는다. 둘러싼 범위의 바인딩(매개변수, 지역 변수, 패턴, 중첩 함수)이 호출을 묶으면 다른 파일을 보지 않으므로, 같은 이름의 다른 범위 선언에 묶는 일이 없다. 모듈 수준 바인딩이 둘이거나 그 이름에 대입하면 실행 순서(Python)나 언어의 거부(JavaScript)가 정하므로 고르지 않는다. 이름을 읽는 곳은 막지 않는다. 읽기는 바인딩을 바꾸지 않고, 읽기를 막으면 콜백으로도 넘기는 export 함수가 정의로 서지 못한다. 이전 TypeScript 공백의 실제 원인이 이것이었다. 대입, 재선언, import만 막는다. `self`·`this`·클래스 이름을 통한 호출은 13대로 묶는다.
3. **TypeScript.** 반환 형식을 읽어 본문에 닿고, 읽지 못하는 형식(조건부 형식, 함수 형식)의 선언은 묶지 않는다. 틀린 창을 보내기보다 보내지 않는다. 상대 지정자는 적힌 파일이 없을 때 TypeScript가 출력을 소스로 옮기는 대응을 따른다(`.js`는 `.ts` 다음 `.tsx`, `.jsx`는 `.tsx`, `.mjs`는 `.mts`, `.cjs`는 `.cts`). 적힌 `.js`가 그 `.ts`와 함께 있으면 어느 쪽이 실행되는지 빌드가 정하므로 고르지 않는다. package import와 경로 별칭은 `tsconfig`·package 해석이 있어야 하므로 따라가지 않는다. 화살표 함수의 식은 형식 인자 안의 `,`(`create<A, B>(…)`)에서 끝나지 않는다. 거기서 끝내면 매개변수의 범위가 짧아져 매개변수의 호출이 같은 이름의 모듈 함수에 묶이고, 선언 창은 짧은데 부분 발췌가 아니다. `<…>`를 형식 인자로 읽어 건너뛰고, 형식 인자인지 모르면(뒤에 `(`가 오지 않는 것, 200 토큰 안에 닫히지 않는 것) 범위는 넓게 읽고 선언 창은 부분 발췌로 보낸다.
4. **Rust.** 호출이 든 모듈의 값 item이 그 이름의 `fn` 하나일 때만 묶는다. 같은 이름의 다른 값 item이나 명시적 `use`는 모호하고, glob `use`는 item에 양보한다(언어 규칙). `#[cfg]`·시험 속성 아래의 item은 빌드 설정이 정하므로 모호하다. `self.m`은 m이 부르는 메서드와 같은 방식으로 self를 받을 때만 고유 impl에 묶는다. 방식이 다르면 메서드 찾기의 auto-ref 순서에서 trait 메서드가 먼저 찾아질 수 있다.
5. **C·C++.** 앵커와 따옴표 include가 닿는 헤더를 언어의 이름 찾기로 읽는다. 이름공간 범위에서 선언 지정자의 함수형 매크로(`API(int) foo(int x)`)는 형식의 일부로 읽는다. 그 자리에는 호출이 올 수 없고, DLL로 빌드하는 C 라이브러리는 공개 API 전체를 이렇게 선언하므로 읽지 않으면 그 라이브러리 안의 호출이 모두 정의를 찾지 못한다. 그런 매크로는 앞에 저장 지정자·한정어와 그런 매크로만 있거나, 형식 뒤에 있어도 이름이 대문자이고 뒤 이름이 대문자가 아닐 때(`int ATTR(unused) foo(int x)`)다. 매크로 이름을 대문자로 쓰는 관례를 표지로 쓴다. 정의의 매개변수 뒤 매크로(`int f(void) NOTHROW(x)`)는 같은 모양이지만 앞 이름이 대문자가 아니므로 이름으로 읽지 않는다. 그 표지가 없으면 정의를 놓쳐 다른 소스의 정의를 하나뿐인 정의로 고른다. 둘 다 대문자인 머리는 앞 이름으로 읽는다(한계). 이름을 괄호 안에 둔 매크로와 괄호로 감싼 이름은 매크로가 무엇을 만드는지 모르므로 읽지 않는다. 시스템 include는 읽지 않고 읽기를 멈추지도 않는다(이전에는 시스템 include가 있는 파일에서 다른 파일의 정의를 찾지 않았다). 원형만 보이면 정의는 읽을 수 있는 C·C++ 소스 가운데 그 범위(C++은 서명도)의 static이 아니고 조건부가 아닌 파일 범위 정의 하나이고, 스캔이 한도에 닿았거나 읽지 못한 따옴표 include가 있으면 정하지 않는다. 그 정의와 헤더 원형은 한 binding의 두 목표다. 정의를 먼저 보내고 원형은 부분 발췌로 뒤에 둔다. 둘째 목표는 모호함을 만들지 않는다. 매크로와 조건부 선언은 전처리 결과를 모르므로 묶지 않는다. C++에서 반환 형식 없이 대문자 이름으로 시작하는 머리 `NAME(…) {`의 본문 안 호출도 묶지 않는다. 시험 매크로(`TEST_F(Fixture, Works)`)는 그 본문을 fixture에서 파생한 클래스의 멤버 함수로 만들고, 그 안의 호출은 fixture의 멤버를 부를 수 있다. 매크로가 클래스를 만들지 못하는 C는 그대로다. C++에서는 overload, inline 이름공간의 선언, 인자 의존 찾기가 더할 수 있는 선언(찾기가 닿지 않는 이름공간, 클래스의 friend)이 있으면 묶지 않는다. 인자 형식을 읽지 않기 때문이다. 시스템 헤더 이름공간으로 가는 인자 의존 찾기와 읽지 못한 따옴표 헤더의 매크로·overload는 볼 수 없다(한계). `.h`는 C로도 C++로도 포함될 수 있다. 헤더 앵커는 C++ 규칙(overload, 이름공간, 클래스를 아는 더 엄격한 쪽)으로 읽고, 포함된 헤더는 포함한 파일의 언어를 따른다. C 규칙으로 읽으면 C++에서 포함될 때의 overload를 놓친다.
6. **이유.** 찾지 못한 정의 단서가 읽지 못한 파일의 이유(보류, 변경 밖, 범위 밖, 생성 파일, 부차 경로)를 받는 것은 앵커 언어의 가시성 규칙이 그 파일에 호출 이름의 정의를 허락할 때뿐이다. 이전 규칙(같은 디렉터리, 그 이름을 적은 import 줄)은 내장 이름의 호출에도 옆 파일의 보류를 이유로 붙였다. 언어가 스스로 정의하는 이름은 언어마다 160개 이하의 고정 목록이고, 앵커의 import나 선언이 묶지 않으면 그런 이유를 받지 않는다. 그 이름의 프로젝트 정의는 그대로 찾는다. 새 이유 코드는 없다.
7. **견고성.** 해석기는 대상 프로젝트의 소스를 그대로 읽는다. review task의 panic은 worker가 task 실패(`handler_error`)로 바꾸지만 그 역할의 결과를 잃으므로, 해석기는 어떤 입력에도 멈추지 않아야 한다. 새 토크나이저와 언어별 찾기마다 fuzz 대상을 두고(CI는 seed만 실행한다), 모든 fixture 파일의 모든 접두를 읽는 시험이 CI에서 돈다. 둘 다 토큰의 close·parent·깊이·줄의 불변식과 찾은 위치가 파일 안에 있는지 확인한다.
8. **JavaScript·TypeScript의 `/`.** 단서 전용 토큰 읽기는 언어의 어휘 규칙대로 피연산자 뒤(이름, 숫자, 문자열·템플릿·정규식 리터럴, `]`, 조건이 아닌 `)`, 같은 줄의 TypeScript non-null `!`과 후위 `++`·`--`, `.` 뒤의 속성 이름)의 `/`를 나눗셈으로, 피연산자가 오는 곳(처음, 여는 괄호와 연산자 뒤, 식이 오는 keyword 뒤, if·while·for·with 조건의 `)` 뒤)의 `/`를 정규식 리터럴 하나의 불투명한 토큰으로 읽는다. 템플릿의 `${...}`는 코드로 읽어 그 토큰을 단서 토큰에 넣는다. 끝만 찾고 버리면 그 안의 호출(`${helper(x)}`)이 앵커의 호출로 보이지 않고, 쓰기나 prototype을 고치는 코드(`${Object.assign(Job.prototype, m)}`)를 보지 못해 틀린 binding을 만든다. 글 조각은 불투명한 토큰이고 식은 실제 `{`·`}` 안에 두어 JSX 식과 같은 모양이다. 정규식 리터럴은 JavaScript·TypeScript에 흔하므로, 파일 전체를 읽지 않던 이전 규칙은 그런 파일의 단서를 모두 버렸다. `}` 뒤(블록 끝인지 객체 끝인지 모른다), JSX 표지 밖의 `<` 뒤, 문자열 밖의 `\`, 줄이 끝나는 정규식이 있으면 파일을 읽지 않는다. 나눗셈을 정규식으로 잘못 읽으면 그 줄의 대입을 숨겨 틀린 binding을 만들 수 있으므로 어느 쪽인지 정하지 못하면 읽지 않는다. `of`·`await`·`yield`는 예약어가 아니어서 식별자일 수 있다. `of`는 for 머리의 바인딩 바로 뒤에서만 keyword이고 다른 곳에서는 이름이다. `await`·`yield`는 둘러싼 가장 안쪽 함수 본문이 async·generator이면 keyword다. 다른 곳은 모듈 여부나 화살표 함수의 식 본문을 읽어야 하므로 그 뒤의 `/`가 있으면 파일을 읽지 않는다. 공유 호출 연결의 토큰은 그대로다(저장소의 소스 1,361개를 다섯 공유 모드로 읽은 토큰이 main과 같다).
9. **JSX.** JSX는 `.jsx`·`.tsx`만이 아니라 `.js`에도 흔한데, 이전 규칙은 JSX 닫는 태그(`</`)에서 파일 전체를 읽지 않아 그런 파일의 단서를 모두 버렸다. 단서 전용 토큰 읽기는 `.js`·`.jsx`·`.mjs`·`.cjs`·`.tsx`에서 피연산자가 오는 곳의 `<`를 JSX 요소로 읽는다. 표지(태그, 이름, 속성 문자열, 텍스트)는 불투명한 토큰이고, `{...}` 식은 코드로 읽어 그 안의 호출과 대입도 다른 곳처럼 묶거나 막는다. 식을 불투명하게 두면 그 안의 대입을 놓쳐 틀린 binding을 만들기 때문이다. TypeScript generic 화살표 함수와 함수 형식은 TypeScript 자신의 구분(`<T,>`, `<T extends U>`, `<T = U>`, `=>`나 `:`가 뒤따르는 `<T>(…)`)대로 형식 매개변수로 읽는다. JSX가 거부하는 표지(텍스트의 `>`·`}`)와 읽기가 따라가지 못하는 표지(요소의 형식 인자, 값이 요소인 속성, 맞지 않는 닫는 태그, 끝나지 않은 요소)가 있으면 그 파일을 읽지 않는다. `.ts`·`.mts`·`.cts`의 `<`는 형식 단언이므로 JSX로 읽지 않는다. 형식 매개변수인지 보려고 `<` 하나가 읽는 앞쪽은 2 KiB까지다. 제한이 없으면 `<T>(`의 `)`를 찾는 읽기가 `<`마다 파일 끝까지 가서, 괄호로 시작하는 표지 텍스트가 많은 1 MB 파일 하나를 읽는 데 8초가 걸렸다. 템플릿 식의 토큰도 파일의 토큰 한도에 센다. 템플릿 하나는 파일의 토큰 하나이고 그 식은 따로 읽으므로, 세지 않으면 `<`를 템플릿 안에 둔 파일은 한도에 닿지 않은 채 `<`마다 앞쪽을 읽었다(1 MB에 0.4초). `)`가 그보다 먼 `<T>(…)`는 JSX로 읽히고 그 표지가 더 읽히지 않으므로(`=>`의 `>`, 닫는 태그 없음) 파일을 읽지 않을 뿐 틀리게 나누지 않는다. 공유 호출 연결의 토큰은 그대로다.
10. **정하지 못한 binding.** 언어 규칙과 다르게 묶던 곳은 언어 규칙대로 읽고, 정하지 못하면 묶지 않는다. Python tuple·list 묶음 안의 이름(`for (k, f) in`, `(a, f) = `)은 대상이다. JavaScript·TypeScript에서 `)` 뒤에 본문이나 `=>`가 오는 괄호는 앞에 무엇이 있든(형식 매개변수, private·computed 이름, decorator) 매개변수 목록이고 조건 괄호는 아니며, `name<T>(…) {` 같은 멤버 머리는 호출이 아니다. 다만 멤버를 담는 `{`(클래스·interface 본문, 객체 리터럴·객체 형식) 안에서만 그렇다. 블록 안의 `helper(x)` 다음 줄 `{`는 세미콜론 자동 삽입으로 호출과 블록이고, 멤버 머리로 읽으면 그 호출을 놓친다. `var`와 블록 안의 `function` 선언은 둘러싼 함수의 바인딩이라 모듈 수준 블록의 것은 모듈 바인딩을 다시 묶고(모호), 이름 있는 함수 식의 이름은 그 본문에서만 보인다. Rust 경로 호출의 첫 이름이 둘러싼 fn·impl·trait의 형식 매개변수이면 묶지 않는다. C·C++에서 `decltype`·`__typeof__`로 형식을 쓴 지역 선언은 지역 바인딩이고, 원형의 숫자 기본 인자는 선언을 막지 않는다. 본문이 식인 화살표 함수는 다음 줄이 식을 이을지 세미콜론 자동 삽입 규칙이 정하지 못하면(템플릿 등) 끝을 짐작하지 않고 그 창을 부분 발췌로 보낸다. 선언 일부를 선언 전체로 표시하면 후속 조사가 그 창만으로 후보를 반박할 수 있기 때문이다. 이름 범위는 반대로 넓게 읽는다. 넓은 범위는 묶지 않음으로 끝나지만 좁은 범위는 틀린 binding을 만든다.
11. **C·C++ 원형의 정의.** 원형의 정의는 닫힌 세계(14)가 답할 때만 정한다. 그 이름이 든 보류 소스나 토큰으로 나누지 못한 소스, 비밀 파일 정책이 담지 않은 소스가 있거나 한도를 넘으면 원형만 보낸다. 찾은 정의는 시험용 대역이고 빌드가 쓰는 정의가 모르는 소스에 있을 수 있기 때문이다. 보낼 수 없는 소스(실행 범위 밖, PR 변경 밖, 부차 경로, 검토가 코드로 읽지 않는 디렉터리)의 정의도 정의로 센다. 주요 경로의 정의와 함께 있으면 둘이므로 원형만 보낸다. 거기에만 있으면 그 정의는 보내지 않고(그 파일의 이유) 원형을 보낸다. 보낼 수 없는 소스를 읽지 못한 소스로 세면, PR이나 경로 범위 실행에서는 변경하지 않았거나 범위 밖인 C 소스 하나, 전체 실행에서는 `vendor` 아래나 `examples`의 C 파일 하나, 어디든 보류한 C 소스 하나만 있어도 모든 헤더 원형 단서가 원형만 보낸다. 따옴표 include는 포함한 파일 옆에서만 찾는다. 경로 끝이 같은 다른 디렉터리의 헤더를 고르는 것은 빌드의 include 경로를 짐작하는 것이다. 번역 단위의 헤더도 보낼 수 없으면(실행 범위 밖, PR 변경 밖, 생성 파일) 닫힌 세계로 읽고 보내지 않는다. 읽지 못한 include로 세면 PR이 앵커와 원형의 헤더와 정의를 바꾸어도 바꾸지 않은 `config.h` 하나 때문에 정의를 찾지 않고, 원형의 헤더를 바꾸지 않은 PR에서는 보낼 수 있는 정의가 있어도 `lead_outside_change`가 된다. 원형이 그런 헤더에만 있으면 정의만 보낸다. 전처리 줄만 있는 헤더는 토큰이 없어도 번역 단위의 일부로 읽는다. 읽지 못한 include로 세면 그 매크로를 보지 못하고 원형의 정의도 찾지 않는다. 정의가 이미 요청에 있으면 발췌 여럿에 나뉘어 있어도 `lead_already_in_request`이고 원형을 대신 보내지 않는다.
12. **한 단서의 읽기.** 인용한 줄에 같은 이름의 호출이 많으면 호출마다 번역 단위와 다른 소스를 다시 읽어, 50 KB 소스 20개가 그 이름을 부르는 프로젝트에서 호출 200개의 단서 하나가 15초를 썼다. 단서마다 읽은 것(C·C++은 선언과 매크로·`using`·friend 검사와 다른 소스의 정의, Python·JavaScript·TypeScript는 import 바인딩마다 따라간 결과)을 한 번 구해 나눠 쓰고, 호출마다 범위와 서명으로 거른다. 결과는 호출마다 따로 읽을 때와 같다. 조사 요청이 정의의 가운데(재귀 호출과 그 둘레)를 보냈으면 정의의 앞쪽과 뒤쪽을 부분 발췌 둘로 보낸다. 하나만 고르면 C·C++·Go·Rust처럼 묶은 위치가 정의 전체인 언어에서는 큰 쪽이 이겨 머리(서명)를 잃고, Python·TypeScript처럼 묶은 위치가 머리인 언어에서는 꼬리를 잃는다. 한도가 하나만 허락하면 서명이 있는 머리를 보낸다. 닫힌 세계가 Python 소스의 `setattr` 수신 값을 읽을 때도 같다. 수신 값마다 클래스 본문을 다시 읽으면 `setattr(self, k, v)`가 많은 소스에서 읽기가 호출 수의 제곱으로 늘므로, 이름의 바인딩과 def의 종류·기반을 소스마다 한 번 읽는다.
13. **메서드 호출.** `this`·`self`·클래스 이름을 통한 호출은 실행 때 그 이름에 답할 것이 클래스의 선언 하나뿐일 때만 묶는다. 하위 클래스의 재정의, 인스턴스나 클래스에 하는 쓰기, 같은 이름의 다른 선언, 클래스를 고치는 코드가 실행 때의 답을 바꾸기 때문이다. 틀린 binding은 후속 조사가 틀린 코드로 후보를 반박하게 하므로, 정하지 못하면 묶지 않는다. 재정의할 수 없는 메서드(JavaScript private, TypeScript private, Python 이름 변환, 클래스 이름으로 부른 static)는 그 클래스의 선언에 묶되 private이 아니면 실행 때의 쓰기와 클래스를 고치는 코드를 닫힌 세계에서 본다. 클래스 이름으로 부른 JavaScript·TypeScript static 메서드는 앵커 파일과 클래스의 파일에서 멤버를 복사하거나 정의하는 호출(`Object.assign`, `defineProperty`, `defineProperties` 등)의 대상이 새 객체(객체·배열 리터럴, `new X(…)`)가 아니면 묶지 않는다. 그 대상이 클래스일 수 있기 때문이다. `this`의 이름을 계산한 멤버 쓰기도 같다(static 멤버의 `this`는 클래스다). 새 객체에 합치는 것(`Object.assign({}, a, b)`)은 클래스를 바꾸지 못하고 가장 흔한 합치기라서 막지 않는다. TypeScript private은 하위 클래스의 같은 이름 선언을 타입 검사가 거부하는 데 기대므로, 그 검사가 닿지 않는 JavaScript 소스의 선언은 센다. 이름 변환 메서드는 변환한 이름(`_Class__m`)으로 어디서든 닿고, 앞의 `_`를 뗀 이름이 같은 클래스(같은 이름의 하위 클래스 `class Client(base.Client)`)의 `__m`은 같은 이름으로 변환되어 그것을 재정의하므로 그런 클래스가 둘 이상 선언하면 막는다. 일반 메서드는 그 언어의 다른 어느 클래스도 그 이름의 멤버를 선언하지 않을 때만 묶는다. TypeScript가 실행 코드를 내지 않는 선언(타입 선언 파일, `declare class`·`declare module`·`declare namespace`·`declare global` 블록, `declare`·`abstract` 필드, 본문 없는 `abstract` 메서드)은 선언으로도, 쓰기나 클래스를 고치는 코드로도 세지 않는다. 타입 선언 파일이 JavaScript 클래스를 다시 선언하거나 추상 기반 클래스가 메서드를 선언만 한 것으로 막으면 타입을 붙인 프로젝트의 메서드를 묶지 못한다. 본문이 있는 `abstract` 메서드는 오류이지만 출력되므로 세고, 하위 클래스의 구현도 센다. 상속 관계를 읽지 않으므로 관계없는 클래스의 같은 이름 메서드도 막지만, 넓게 막는 것은 묶지 않음으로 끝나고 틀리게 묶지 않는다. 일반 메서드는 편집기의 정의 찾기처럼 선언을 따르고, 선언이 실행되는 것이 아니라는 표지에서만 막는다. 그 이름 자체의 쓰기(`x.m = `, `setattr(x, 'm', …)`, `defineProperty(x, 'm', …)`, `x.__dict__['m'] = `)는 어느 수신 값을 통하든, 클래스를 고치는 코드(prototype 대입과 키를 계산한 prototype 멤버 쓰기, prototype에 하는 `Object.assign` 등, `setPrototypeOf`, 클래스로 보이는 수신 값에 하는 이름을 계산한 `setattr`)는 어느 소스에 있든 막는다. 이름을 계산한 `setattr`은 수신 값이 클래스로 보일 때(`cls`, 클래스를 받는 def의 첫 매개변수, 닫힌 세계가 클래스로 선언한 이름, `type(x)`, `x.__class__`, classmethod 안의 `super()`. 괄호는 벗기고, 점 이름은 끝 부분을, import 별칭은 import한 이름을 본다)만 막고 다른 수신 값(지역 변수, 매개변수, `self.settings` 같은 속성)은 인스턴스로 읽는다. 정하지 못한 수신 값을 모두 막으면 복원한 객체에 `setattr(instance, k, v)`를 하는 직렬화기·설정 읽기·ORM·인자 해석기가 있는 프로젝트의 메서드가 하나도 묶이지 않는다. 클래스로 보이지 않는 수신 값(decorator의 매개변수 등)에 하는 그런 `setattr`은 보지 못한다(한계). 인스턴스에 이름을 계산해 쓰거나 합치는 것(`this[k] = `, `Object.assign(this, opts)`, `setattr(self, k, v)`, `self.__dict__.update(…)`)은 막지 않는다. 그런 own 속성이 실행 때 메서드를 가릴 수 있지만, 그것까지 막으면 옵션을 인스턴스에 복사하는 생성자가 하나라도 있는 프로젝트에서 메서드를 묶지 못한다. 인스턴스는 좁게 정한다. JavaScript·TypeScript는 클래스 본문의 코드 안 `this`이고, 함수 선언·식이나 객체 메서드의 `this`에 하는 이름을 계산한 쓰기와 합치기는 어느 이름이든 쓸 수 있으므로 그 이름이 든 소스에서 그 이름의 쓰기로 센다. 클래스를 고치는 코드로 세면 바이트 검색이 찾을 단어(`this`는 거의 모든 소스에 있다)가 없어 검색으로 거르지 못한다. `function mixin() { Object.assign(this, methods) }`를 `mixin.call(Job.prototype)`으로 부르면 prototype이 바뀐다. Python은 일반 메서드의 첫 매개변수 `self`(classmethod나 함수의 `self`가 아닌 것)와 그 메서드 안의 `super()`이고, `__new__`·`__init_subclass__`·`__class_getitem__`, 별칭 decorator나 클래스 본문의 대입이 classmethod·staticmethod로 만든 def, metaclass(기반에 `type`이나 `…Meta`가 있는 클래스와 프로젝트의 그런 클래스에서 파생한 클래스. 파일 밖의 기반은 닫힌 세계에서 같은 규칙으로 본다)의 def는 일반 메서드가 아니다. 클래스의 메서드를 prototype에 대고 부르는 것(`Job.prototype.configure(o)`)은 그 메서드의 `this`가 prototype이므로 prototype이 밖으로 나가는 것으로 센다. 형식 단언을 거친 `this`(`(this as any)[k] = `)는 `this`와 같다. TypeScript는 문자열 키로 `this[k]`에 쓰는 것을 거부하므로 사람들이 쓰는 형태가 그것이다. 다른 클래스의 static 메서드에 클래스를 `this`로 주는 것(`Sub.put.call(Job, …)`)과 클래스를 `self`로 넘기는 것(`Base.configure(Job, HOOKS)`)은 보지 못한다(한계). 클래스의 `__dict__`는 쓸 수 없으므로 `__dict__`·`vars()`를 통한 쓰기는 인스턴스의 것이다. 그 이름의 쓰기를 찾는 문자열은 토큰 하나가 아니라 값으로 읽는다(세 따옴표, 접두사, 괄호, 이웃한 문자열 잇기, 치환 없는 템플릿). `setattr(job, ('helper'), f)`와 `` job[`helper`] = f ``는 같은 쓰기다. 이웃한 문자열을 이은 이름은 그 이름이 없는 소스에도 있을 수 있어 바이트 검색이 거르지 못하므로, `setattr` 계열에 쓰면 클래스를 고치는 코드로 센다. 값을 읽지 못하는 문자열 이름(escape, 백슬래시로 이은 조각)도 같다. 필드 있는 f-string은 변수처럼 계산한 이름이고 bytes는 이름이 될 수 없으므로 그렇게 세지 않는다. 문자열 키로 읽은 prototype(`Job['prototype']`)은 `Job.prototype`과 같고, 구조 분해로 꺼낸 prototype은 변수에 담은 prototype처럼 밖으로 나간다. 드물고 그 단어(`setattr` 등)가 소스에 있으므로 검색이 놓치지 않는다. 속성 사전의 그런 키, 문자열 더하기, 식별자 escape·NFKC 철자, import한 상수로 계산한 키, 속성 사전의 별칭, 시험의 `mock.patch.object`, 매크로가 만드는 C 정의는 보지 못한다(한계). 클래스 본문의 `if`·`try` 안 def는 조건부 선언이라 `lead_ambiguous`다. 그 def가 실행되지 않으면 클래스에 그 이름이 없거나(기반 클래스의 것) 다른 분기의 것이다. prototype이 밖으로 나가면(호출 인자, 변수의 값, return, 그것에 대고 부른 메서드) 어디서 고칠지 따라가지 않으므로 그 자체를 클래스를 고치는 코드로 센다. `extend(Job.prototype, {…})`, `install.call(Job.prototype)`, `const p = Job.prototype`이 그렇고, `getPrototypeOf(…)`도 같다. 프레임워크의 클래스 확장(`Job.extend({…})`)과 객체 리터럴이 빌린 메서드는 보지 못한다(한계). 보류 소스를 막는 단어도 클래스를 고치는 코드의 단어(`prototype`·`__proto__`·`setPrototypeOf`·`getPrototypeOf`, Python은 `setattr`·`delattr`·`__setattr__`·`__delattr__`·`__getattribute__`·`__class__`·`metaclass`)다. 모두 이름이라 바이트 검색이 고치는 코드가 든 소스를 놓치지 않는다(fuzz 시험이 확인한다). 수신 값은 그 클래스의 인스턴스여야 한다(화살표 함수만 거친 메서드의 `this`, 일반 메서드의 다시 묶지 않은 첫 매개변수 `self`). static 메서드 안의 `this`는 클래스라서 인스턴스 메서드에 묶지 않는다. 상속한 메서드는 기반 클래스를 정하는 해석(import, 혼합, 동적 기반)이 없어 묶지 않는다(한계). Python 파일 수준의 동적 바인딩 확인(`globals`, `global`, `__dict__`, `import *` 등)은 파일의 이름을 바꿀 수 있는지 보는 것이라 이름을 읽지 않는 `self` 호출에는 쓰지 않는다. 그 확인이 `self`까지 막으면 다른 객체의 `__dict__`를 읽거나 모듈 전역 하나를 고치는 파일의 메서드가 모두 빠진다. 앵커 파일의 `exec`·`eval`도 메서드 규칙을 막지 않는다. 그렇게 실행하는 코드가 클래스에 닿는 정도는 다른 파일의 같은 호출과 같고, 닫힌 세계는 다른 파일의 그것을 막지 않았다. `exec`·`eval`이 실행하는 코드는 보지 못한다(한계). 이름으로 묶는 호출과 클래스 이름을 통한 호출은 그 이름이 다시 묶일 수 있으므로 확인을 쓴다. `__import__`는 모듈을 돌려줄 뿐 파일의 이름을 묶지 않으므로 단서에서는 동적 바인딩으로 세지 않는다. 호출 연결을 쓰는 다른 요청의 확인은 그대로다. 클래스 decorator는 막지 않는다. 의존성의 decorator는 보이지 않고, 막으면 decorator를 쓰는 프레임워크의 클래스가 모두 빠진다. 새 이유 코드는 없다.
14. **닫힌 세계.** 한도는 경계값에서 답한다(파일 200개, 언어의 바이트 64 MiB까지). 닫힌 세계가 찾은 정의 하나가 보낼 수 없는 파일에 있으면 그 파일의 이유다. 생성 파일 머리말이 있으면 `lead_generated_file`이고, 검토가 읽는 크기(512 KiB)를 넘으면 `lead_scan_limit`이다. 그런 소스는 계획의 코드 묶음에 없지만 실행 범위 안이다. 범위 밖이라고 하면 사용자는 쓸모없이 범위를 넓힌다. 다른 소스가 그 이름을 선언하거나 쓰지 않는지 보는 확인(11, 13)은 단서가 보낼 수 있는 파일이 아니라 앵커 언어의 스냅샷 소스 전부를 읽는다. JavaScript·TypeScript의 타입 선언 파일(`.d.ts`·`.d.mts`·`.d.cts`)은 실행 코드가 없어 빼므로, 보류되거나 Git LFS 포인터로 담기거나 정책이 담지 않아도 막지 않는다. 보낼 수 없는 소스(실행 범위 밖, PR 변경 밖, 부차 경로, 검토가 코드로 읽지 않는 디렉터리, 생성 파일)도 실행되거나 링크되는 코드이고, 그 원문은 보내지 않으므로 모델 입력의 경계는 그대로다. 비밀값 선별이 보류한 소스는 이름 검색에만 쓰고 토큰으로 나누거나 보내지 않으며 그 이름이 든 것만 답을 막는다. 결과에 닿는 것은 이름이 든다는 사실뿐이다. 보류 소스를 모두 막으면 보류 소스 하나가 그 언어의 모든 원형 단서를 원형만 보내게 한다. 비밀 파일 정책이 담지 않은 그 언어의 소스는 내용을 모르므로 막는다. 그 정책은 소스가 아닌 파일 이름과 자격 증명 디렉터리만 가리키므로 막는 일이 드물다. 가져오지 않은 submodule, 따르지 않은 링크, 특수 파일은 닫힌 세계 밖이다. submodule은 의존성처럼 다른 저장소이고, 링크는 스냅샷 안을 가리키면 그 대상을 제 경로로 읽고 밖을 가리키면 프로젝트 밖이다. 플랫폼은 submodule을 가져오지 않으므로, 막으면 `.gitmodules`가 있는 저장소는 모든 언어에서 이 확인을 잃는다. 그 안의 정의는 보지 못한다(한계). 바이트 검색이 이름을 온전한 단어로 찾아 먼저 거른다. 토큰 읽기가 그 이름으로 읽는 토큰은 모두 그런 단어라 거르기가 답을 바꾸지 않고(fuzz 시험이 확인한다), 부분 문자열로 찾으면 짧은 이름(`rate`는 `generate`에 든다)이 거의 모든 소스를 토큰으로 나누게 한다. 한도는 단서의 스캔과 따로 확인마다 정한다. 한 언어의 소스가 64 MiB를 넘으면 읽지 않고, 한 확인이 토큰으로 나눌 소스가 200개를 넘으면 답하지 않는다(`lead_scan_limit`). task는 단서마다 확인 하나(최대 3)이므로 600개 이하다. 이 머신(WSL2)에서 JavaScript 소스 2,000개·58.6 MiB를 읽고 검증하는 데 0.17~0.2초, 여덟 단어로 찾는 데 0.07초(메서드 확인이 찾는 단어는 이름과 고치는 코드의 단어를 합쳐 JavaScript 다섯, Python 여덟이다), 그 이름이 든 30 KB 소스 199개를 토큰으로 나눠 답하는 데 0.4초가 걸렸다. 파일당 토큰 한도(16,384개)까지 찬 소스라면 그 두 배 안이다. task의 단서들은 읽은 소스와 검색과 파일마다의 답을 나눠 쓴다. 이름이 나올 때마다 논리 줄의 시작과 끝, 멤버 연결의 시작을 다시 찾으면 그 이름이 여러 번 든 큰 문장 하나가 토큰 수의 제곱만큼 읽혀, 그런 소스 199개가 든 세계에서 한 확인이 20초를 넘었다. 소스마다 논리 줄과 연결의 시작을 한 번 구한다. 형식 목록과 for 대상 목록을 찾는 읽기도 `<`나 이름마다 문장 끝까지 가므로 200토큰에서 멈춘다. 그보다 긴 형식 목록은 목록으로 읽지 않는다(멤버 머리가 아니라 호출로 읽힌다). 끝까지 읽으면 이름을 7,000번 든 tuple 199개가 든 세계에서 Python 메서드 확인 하나가 40초를 넘는다. 한도를 task 전체가 나눠 쓰면 단서의 답이 앞 단서가 쓴 양에 따라 달라지므로 확인마다 두고, 결과는 단서마다 따로 구한 것과 같다. 검토가 보내는 파일 한도(512 KiB)보다 큰 소스도 검색한다. 그 이름이 들면 토큰으로 나누지 못해 답을 막는다.

[검토](REVIEW.md#단서-해석)

**A118 — 조사 분리, 관점별 두 번째 결함 탐색, 저장소 지도, 지침 보충은 각자의 스위치로 켜는 비교 후보이고, 넷을 끄면 계획과 모든 모델 요청이 이 기능 전과 바이트까지 같다.** (기록 2026-12-05) REQ-009/010/011/012/013/026/027, NFR-007/008/010에 대해 다음 설계를 정한다. 이 장치들의 요구는 REQ-052, 수용 시험은 TC-850~869이다([요구사항](REQUIREMENTS.md), [시험](TESTING.md)). 요구는 [로드맵](ROADMAP.md#서비스-수준-개선)의 "조사 호출의 분리(결함 탐색과 문서 대조), 저장소 지도 입력, 검토 지침 정리"와 "관점별 조사"(오류 처리·자원 수명·동시성·경계), [현재 빌드가 놓치는 결함의 발견](ROADMAP.md#현재-빌드가-놓치는-결함의-발견), [검토 지침의 후속](ROADMAP.md#검토-지침의-후속)이다. 소유자는 새로 봉인할 분할에서 지금 동작과 이 후보 하나를 짝으로 재기로 했다. 그래서 네 장치는 한 커밋에서 설정으로 고르고, 기본값은 그 측정이 다른 결론을 낼 때까지 그대로다. 이 결정은 계약과 비용에 관한 것이며 발견이 는다는 품질 주장이 아니다.

1. **스위치 넷.** `agent.model.investigation_split`(조사 분리), `agent.model.investigation_perspectives`(관점별 두 번째 결함 탐색), `agent.model.repository_map`(저장소 지도), `agent.model.review_supplements`(지침 보충)이고 에이전트 인자는 `--model-investigation-split`, `--model-investigation-perspectives`, `--model-repository-map`, `--model-review-supplements`다. 모두 기본 꺼짐이고 서로 독립이며, 직접 읽기·역할별 설정·저장소 설정 파일·PR 변경 내용과 함께 쓸 수 있다. 전달은 직접 읽기(A85 1)와 같은 길이다. 서비스 설정 → 에이전트 인자 → Hello의 `model_review_options`(켠 스위치 이름의 정렬된 목록, 모두 끄면 필드가 없다) → 워커의 모델 설정(`opencode.Config.Review`, 모두 끄면 JSON에 나오지 않는다) → 검토 작업이 시도마다 묻는 `review.Caller.ReviewOptions`다. 서비스는 설정 파일을 attempt마다 다시 읽으므로 다음 시도부터 적용된다. Hello 필드는 분석 입력 키(A97)에 `kept`로 들고, 서비스 설정에서 시도마다 읽는 모델 설정은 그 설정 전체의 digest로 든다. 끄면 필드가 없어 digest가 같다. 확인 화면(`codeye model probe`와 `codeye up`의 `model settings:` 줄, `GET /admin/opencode`의 `review_options`)은 읽기 전용으로 보인다. 평가 runner는 팔이 바꿀 수 있는 설정(`ARM_SWITCHES`)에 네 이름을 더하고, 회귀 파일럿은 같은 이름의 환경변수(`SETTING_VARIABLES`)를 더한다. 계획(task 키)은 스위치와 무관하다. 새 task를 만들지 않는다.

2. **조사 분리의 호출 구조.**
   - 분리는 전체 조사(`review.investigate`) 하나에만 있다. slot 조사는 지금도 문서 대조를 내지 않으므로 바뀌지 않는다.
   - 같은 task, 같은 기록 안의 두 교환이다. 결함 탐색 호출이 먼저, 문서 대조 호출이 뒤다. 새 task로 나누지 않는 이유는 셋이다. 계획이 설정에 따라 바뀌면 고정 스냅샷 재시도의 task 키가 어긋난다. 대조와 probe를 읽는 곳(`review.contract`의 `ValidateContractFollowup`과 새 구현 근거 검사, `leadsCallLimit`, 보고서의 문서 대조·관련 흐름, `review.scope`가 빼는 전체 조사의 보낸 줄)이 모두 전체 조사 기록에 묶여 있다. 문서 검토의 경로 선택 보충 호출(`purpose: workflow_selection`)이 한 기록 안의 두 번째 호출의 선례다.
   - 결함 탐색 호출은 지금의 전체 조사 입력을 그대로 받는다(같은 코드 선별·순서·요청 크기 규칙, 문서·환경 인계, PR 변경 내용, 단서 제안 조건). 출력 계약은 후보·강점·단서뿐이고 대조와 probe가 없으며 위치 후보(`navigation_candidates`)를 싣지 않는다. 코드 선별이 지금과 같으므로 전체 조사가 보낸 줄, 그 뒤 `review.scope`의 slot 배정, 단서 해석, verify 입력이 분리하지 않을 때와 같은 코드에서 출발한다.
   - 문서 대조 호출은 결함 탐색 교환이 수락되고 수락된 문서 기록에 계약이 하나 이상 있을 때만 보낸다. 입력은 결함 탐색 호출과 같은 발췌·문서·환경 인계·PR 변경 내용에 위치 후보를 더한 것이다(단서 제안과 지도는 없다). 위치 후보는 지금처럼 발췌를 맞춘 뒤 남은 자리에 넣는다. 출력 계약은 대조와 probe뿐이다. 코드를 나누지 않는 이유는 로드맵의 완료 조건(문서 대조의 근거가 줄지 않아야 한다) 때문이다. 대조 호출에 코드의 일부만 보내면 대조가 인용할 수 있는 구현이 줄고, `review.contract`는 새 구현을 전체 조사 기록의 근거(`inv.Evidence`)와 비교하므로 대조 호출이 보지 못한 발췌도 "이미 본 코드"가 되어 후속 검토가 그 계약을 풀지 못한다. 두 호출이 같은 발췌를 보내므로 기록의 근거 목록·계보·`review.contract`의 새 근거 검사·회귀 파일럿의 조사 줄 반복 검사는 분리하지 않을 때와 같은 범위를 본다.
   - 결함 탐색 답에 실린 대조. 결함 탐색 계약은 대조와 probe를 묻지 않지만 모델이 실을 수 있다. 그 답을 거부하면 결함 후보까지 잃으므로, 플랫폼은 `contract_comparisons`의 항목과 `contract_probe`를 버리고 답은 받는다. 버린 수는 기록의 `out_of_place_comparisons`와 한계 `contract_comparisons_out_of_place`로 남고 보고서가 센다(`comparisons_out_of_place`). 출력 오류 코드는 형식 분류의 `contract_comparison_out_of_place`이고, 다른 이유로 복구를 보내면 복구 항목이 그 필드 이름(`contract_comparisons` 또는 `contract_probe`)을 적는다. 이 일만으로는 복구를 보내지 않는다. 대조는 문서 대조 교환의 결과만 쓴다.
   - 실패. 결함 탐색 교환의 실패는 지금처럼 task 실패다(판정 필수). 문서 대조 교환이 거부(복구 뒤에도)·호출 실패·입력 크기 초과로 끝나면 task는 결함 탐색 결과로 수락되고 기록에 한계 `contract_comparison_pass_unavailable`이 남는다. 보고서는 대조가 없는 수락 계약을 지금처럼 미확인으로 보인다. 수행으로 바꾸지 않는다. 계약이 없어 보내지 않은 것(`no_contracts`)은 실패가 아니며 이유별로 센다. 취소는 task 취소다.
   - 함께 쓰는 설정. 두 호출은 역할 `investigate`의 effort·모델·출력 상한·제한시간·직접 읽기를 함께 쓴다. 직접 읽기를 켜면 두 호출이 각자의 예산으로 읽고, `leads_replaced_by_exploration`은 결함 탐색 호출의 읽기만으로 정한다(단서는 그 호출에서만 나온다). PR run에서는 두 호출이 같은 변경 내용을 싣고 `change.md`가 함께 붙는다. 단서 후속 조사·verify·`review.contract`는 지금처럼 같은 전체 조사 기록을 읽는다. 대조는 검증하지 않는다(지금과 같다).

3. **관점별 두 번째 결함 탐색.**
   - 전체 조사 task 안의 한 교환(`purpose: defect_perspectives`)이다. 결함 탐색(분리를 끄면 전체 조사의 첫 교환)이 수락된 뒤, 분리를 켰으면 문서 대조 교환 뒤에 보낸다. 분리와 상관없이 쓸 수 있다.
   - 입력은 결함 탐색 호출과 같은 발췌·문서·환경 인계·PR 변경 내용에 "이미 보고한 것" 목록을 더한 것이다(단서 제안·위치 후보·지도는 없다). 목록은 첫 교환이 남긴 후보마다 순번, 인용한 코드의 경로와 줄 범위, 제목 한 줄이다. 기록에 있는 값만 쓰고 다른 서술은 넣지 않는다. 조사 단계의 후보에는 분류가 없다(분류는 verify가 정한다). 그래서 목록에 분류가 없고, 중복 판단도 분류를 쓰지 않는다(아래).
   - 지침은 `investigate-perspectives.md`다. 관점은 로드맵의 문장(오류 처리·자원 수명·동시성·경계)과 `domains.md`에서만 가져온다. 모델은 목록에 없는 결함만 보고하고, 어떤 관점에서 보고할 것이 없으면 빈 목록이 정상 답이라고 지침이 말한다. 출력 계약은 후보뿐이며 상한은 4와 (조사 후보 상한 − 첫 교환의 후보 수) 가운데 작은 값이다. 0이면 보내지 않는다(`candidate_limit_reached`).
   - 중복 제거. 보고서의 같은 결함 접기(A108)와 같은 줄 기준이다(코드도 같은 함수 `record.NarrowedOverlap`). 두 후보가 범위를 따로 단 인용(`origin: cited`)이나 한 줄짜리 발췌로 가리킨 코드 줄(좁힌 줄)이 같은 파일에서 겹치고, 겹친 줄이 두 후보의 좁힌 줄 합집합의 5분의 2 이상이면 같은 결함이다. 발췌 전체를 인용한 후보는 좁힌 줄이 없어 기준에 들지 않는다. 그래서 첫 교환이 발췌 전체로 인용한 후보는 아무것도 빼지 않는다. 두 번째 교환의 후보 가운데 이 기준으로 이미 보고한 후보와 같은 것은 verify 전에 빠진다. `already_reported`는 후보마다 좁힌 줄(`lines`)과 발췌 전체로 인용한 파일(`files`)을 나눠 싣고, 지침은 이 규칙을 그대로 말한다. 뺀 후보는 하나도 버리지 않고 기록한다. 기록의 `passes`의 `dropped`가 제목, 인용한 코드 범위(좁힌 범위 표시), 겹친 앞 후보의 ID를 담고 보고서가 그 수(`duplicates_dropped`)를 보인다.
   - A108과 다른 점 하나. A108은 같은 분류도 요구하지만 조사 단계의 후보에는 분류가 없다(verify가 정한다). 그래서 이 교환은 줄 기준만 쓴다. 같은 좁힌 줄을 가리킨 다른 분류의 결함도 빠진다는 것이 그 대가다(위험 12). 분류까지 맞추려면 두 번째 교환의 후보를 모두 verify로 보내고 보고서의 접기에 맡겨야 하는데, 그러면 접기의 같은 범위 규칙과 verify 비용이 바뀌므로 생성기 결정이 필요하다. 측정에서 이 손실이 보이면 그때 정한다. 같은 원인이지만 좁힌 줄이 겹치지 않는(옆 줄을 가리킨) 후보는 여기서 빠지지 않고 verify와 보고서의 접기가 다룬다.
   - 남은 후보는 첫 교환의 후보 뒤에 `investigate_<n>` 번호를 이어 받고 verify로 지금처럼 간다. verify 요청은 후보 수만큼 커지고(후보 하나와 그 인용 발췌·호출자 확장), 전체 조사 후보가 verify의 한 요청에 다 들어가지 않으면 지금의 verify 맞춤 규칙이 적용된다. 리허설은 verify 요청 수와 바이트를 따로 센다.
   - 지침 `investigate-perspectives.md`는 결함 탐색 지침의 결함 찾기 규칙(배포 코드 경로, 추적, 코드 발췌, 짝 변수, `scope.direct_calls`)을 그대로 담는다. 강점과 대조 규칙은 없다. 시험이 이를 고정한다.
   - 실패. 거부(복구 뒤에도)·호출 실패·입력 크기 초과면 task는 첫 교환의 결과로 수락되고 한계 `defect_perspectives_pass_unavailable`이 남는다. 직접 읽기를 켰으면 이 교환도 같은 예산으로 읽는다. 단서는 받지 않는다.
   - slot 조사에는 하지 않는다. slot마다 호출 2회(요청과 복구 하나)가 늘면 기본 상한 99에서 승인되는 slot 수가 slot당 최악 2회에서 4회로 늘어 약 절반이 되고(slot 30개짜리 run이면 최대 60회 추가), 그 비용이 범위 확장과 직접 다툰다. 전체 조사 하나에 2회를 쓰는 것과 비교할 수 없는 비용이다.

4. **호출 몫.** 목적 교환은 각자의 몫을 받는다. 결함 탐색(또는 분리하지 않은 전체 조사)의 교환은 지금처럼 3회(`RoleMaxCalls`)이고, 스위치가 더한 목적 교환은 각각 2회(요청과 형식 복구나 JSON이 아닌 답의 재시도 하나, `PurposeMaxCalls`)다. 목적 교환의 호출은 호출 장부에 `review.investigate/<purpose>` 키로 따로 센다.
   - 호출 상한 밖. 호출 상한(`max_calls`)은 스위치를 끈 검토가 쓸 호출을 묶는다. 목적 교환의 호출은 그 상한에 세지 않고 교환마다 자기 몫 2회로만 묶는다(`record.IsPurposeTask`). 그래서 스위치를 켜도 같은 상한에서 slot·단서 후속 조사·문서 계약 후속 검토·분류 slot의 승인, 분류 몫(`triageHold`), 해석·verify의 자리가 끈 실행과 같다. 같은 상한에서 스위치를 켜 기본이 검토하던 것이 줄지 않는다는 것이 이 선택의 이유다. 목적 호출을 먼저 상한에서 빼고 뒤의 필요를 보장하는 방식은 목적 교환이 전체 조사 안에서 slot 계획보다 먼저 돌아 뒤의 필요를 최악으로 미리 잡아야 하므로, 상한이 묶일 때 목적 교환을 거의 보내지 못한다. 상한을 목적 몫만큼 늘리는 방식은 쓰지 않은 몫이 slot을 더 승인해 기본보다 더 검토하게 한다.
   - 장부. 범위 산출물의 `whole_run_max_calls`는 15 그대로이고 `calls_before_slices`는 두 목적 교환의 호출을 빼고 센다(문서 검토의 `workflow_selection` 호출은 상한 안이다). 후속 조사 입장(`leadsCallLimit`)도 15에서 verify 몫을 뺀다. 보고서 장부의 `calls_used`는 상한이 묶는 호출이며 `max_calls` 이하이고, 목적 호출은 코드 분석 절의 교환별 수(`calls`)와 `review_calls`의 `purpose`로 따로 보인다. 그래서 run의 전체 모델 호출은 `calls_used`와 목적 호출 수의 합이고, 상한 위로 많아야 4회(교환 둘 × 2)다. 목적 교환은 호출 몫 때문에 보내지 않는 일이 없으므로 `not_sent`의 이유에 호출 몫이 없다.
   - 평가 runner의 호출 추정은 켠 스위치마다 상한에 2회를 더하고, 기대값에 교환마다 1회를 더한다. 이력으로 추정할 때는 그 이력의 batch가 돌리지 않은 교환만 더한다(같은 설정으로 돈 dry run 캡처와 같은 스위치의 batch는 이미 담는다). 스위치를 모두 끄면 모든 수가 지금과 같다.

5. **저장소 지도.**
   - 내용. 플랫폼이 계산한 결정적 목록이다. 파일(경로, 모듈 ID, 이 요청이 그 파일을 통째로·일부만·전혀 싣지 않았는지, 배포 코드가 아니면 `path_class`), 그 파일이 선언한 최상위 기호(이름·종류·줄), 파일 사이의 호출 관계(호출하는 파일 → 정의 파일과 기호)를 담는다. 원문 줄과 근거 ID는 없다. 지도는 근거가 아니어서 인용할 수 없다. 통째로 실은 파일은 기호를 다시 적지 않는다.
   - 출처(두 번째 해석기를 만들지 않는다). 파일·모듈·순서는 검토 코드 묶음(`codeGroupsFor`: 실행 범위, 검토 view, PR 단계, 부차 경로)이다. 호출 관계는 단서 해석과 계약 대조가 쓰는 호출 연결(`sourceCalls.from`)만 쓴다. 기호는 Go면 표준 파서의 최상위 선언, 그 밖의 언어는 선언 머리를 읽는 고정 키워드 표다(Python `def`·`class`, JS/TS `function`·`class`와 함수를 담은 `const`·`let`, Java 타입 머리, Rust `fn`·`struct`·`enum`·`trait`, C·C++ 함수 정의). 표에 맞지 않는 선언은 기호를 만들지 않는다. 이 표는 이름을 정의에 묶지 않으므로 해석기가 아니다.
   - 관계에 없는 것. 호출 연결은 Go에서 다른 프로젝트 package로 가는 한정 호출만 준다(호출하는 파일의 디렉터리는 건너뛴다). 그래서 같은 package 안의 파일 사이 호출(Go에서 가장 흔한 관계)이 지도의 관계에 없다. import 관계(호출 없는 import, go vet의 package 그래프)도 없다. 같은 package의 정의는 기호 목록으로 보이므로 정의는 이름 댈 수 있고, 보이지 않는 것은 같은 package 안의 호출부다.
   - 보류 규칙. 지도의 세계는 검토 view의 manifest다. 저장소 설정 파일이 뺀 파일은 이름도 수도 나오지 않는다(A114). 비밀값 선별이 보류한 파일, 분석기가 읽었다고 보이지 않아 보류한 파일, 민감 경로, 읽기 검사를 통과하지 못한 파일은 경로도 싣지 않고 "보이지 않는 파일" 수로만 센다. 그런 파일이 끝점인 호출 관계도 빠진다. 기호와 관계는 검토 입력과 같은 읽기 검사를 통과한 파일에서만 만들고, 이름마다 식별자 검사(`record.ValidEvidenceSymbol`)와 민감값 패턴(`record.Sensitive`)을 거친다. PR run에서 지도는 변경 파일만 담는다.
   - 크기와 다듬기. 지도는 코드 발췌·문서·메모·단서 제안을 맞춘 뒤 요청에 남은 자리(요청 바이트 − 복구 여유 − 지금의 메시지)에만 들어가며 아무것도 밀어내지 않는다. 상한은 요청 바이트의 1/16(2 KiB~32 KiB, 기본 16 KiB)이다. 요청이 대상 파일을 모두 통째로 실어 지도가 새로 알릴 파일이 없으면 싣지 않는다(`not_needed`). 항목 순서는 실은 코드가 부르는 정의 파일, 실은 코드를 부르는 파일, 실은 코드와 같은 모듈의 파일, 나머지이고 같은 단계는 검토 코드 묶음의 순서다. 넘으면 끝 항목부터 기호를 빼고, 그다음 관계를 빼고, 그다음 항목을 빼며 단계마다 센다. 1 KiB도 들어가지 않으면 싣지 않는다(`no_room`). 계산 한도는 파일 4,000개, 읽기 64 MiB, 파일당 기호 64개·관계 32개이고, 어느 한도에 걸려 뺀 것이 있으면 기록의 `computation_bounded`가 참이다. 계산은 요청마다 같은 입력에서 같다.
   - 싣는 요청. 결함 탐색 호출(분리를 끄면 전체 조사)과 slot 조사의 `scope.repository_map`이다. 지도 지침(`repository-map.md`)이 함께 붙는다. verify·단서 후속 조사·분류·해석·문서·환경·문서 대조·관점 교환·후속 검토에는 싣지 않는다.
   - 기록. 지도를 고려한 조사 기록은 `repository_map`(상태: `sent`·`not_needed`·`no_room`·`failed`, 파일·기호·관계·바이트, 다듬기 단계별 수, 보이지 않는 파일 수, 계산 한도에 걸렸는지)을 담는다. 지도 자체는 저장하지 않는다. 보고서의 노출 파일 수는 지금처럼 원문을 보낸 파일만 센다.

6. **지침.**
   - 기존 지침 파일과 기존 계약 문자열은 고치지 않는다. 새 파일은 스위치를 켠 요청에만 붙고 그 호출의 digest와 `pack_files`에 든다.
   - 조사 분리: 결함 탐색 호출은 역할 지침 `investigate.md` 대신 `investigate-defects.md`를, 문서 대조 호출은 `investigate-contracts.md`를 쓴다. 두 파일은 `investigate.md`의 결함 탐색 부분과 문서 대조 부분을 나눈 것이고, 시험이 `investigate.md`의 출력 계약 규칙이 해당하는 쪽 파일에 빠짐없이 있음을 고정한다. 결함 탐색 파일은 `investigate.md`가 결함 찾기에 대해 말하는 것을 모두 담는다. 측정 뒤 이 장치를 채택하면 `investigate.md`를 두 파일로 바꾸고, 채택하지 않으면 두 파일을 지운다. 검토 기준은 계속 하나다(A52).
   - 관점 교환: `investigate-perspectives.md`(3).
   - 저장소 지도: `repository-map.md`. 지도가 근거가 아니고 인용할 수 없다는 것, 기호가 있다는 것은 동작이 아니라는 것, 다듬은 항목이 있을 수 있어 지도에 없다는 것으로 없음을 주장하지 않는다는 것, 보이지 않는 코드에 기대는 후보의 조건은 남은 불확실성으로 적고 단서로 남긴다는 것을 말한다.
   - 지침 보충: `diagnostic-cause.md`는 분류·해석 요청에 붙어 쓰지 않는 값·중복 코드 진단을 원인 분기와 발생 입력까지 따라가게 한다. `snapshot-answers.md`는 verify 요청과 분류 요청에 붙어, 판단 보류 전에 요청의 발췌가 질문에 답하는지 먼저 보고 `inconclusive`·`unclear`는 입력에 없는 코드나 외부 동작이 판정을 정할 때만 쓰게 한다. `leads-conditions.md`는 단서를 받는 조사 요청에 붙어 단서를 남길 때와 남기지 않을 때를 말한다. `contract-comparison.md`는 대조를 묻는 요청(분리를 켠 문서 대조 호출, 끈 경우 계약이 있는 전체 조사, `review.contract`)에 붙어 대조의 형식을 말한다. 붙는 요청마다 출력 계약이 달라(`review.contract`에만 `partial_support`가 있다) 이 파일은 어느 계약에나 있는 필드만 말한다. 부분 일치의 두 조건은 이유(`reason`)에 함께 적고 두 근거 줄을 `code_evidence_ids`에 따로 인용한다. 시험이 보충 지침이 이름 대는 출력 필드가 그 지침이 붙는 모든 요청의 계약에 있음을 고정한다.
   - 지침 보충에 묶는 플랫폼 쪽 보탬 하나: `review.contract`의 형식 복구는 지금 `contract_partial_support_invalid`·`contract_evidence_not_new`·원인을 찾지 못한 `contract_comparison_invalid`에 `repair.items`를 싣지 않는다. 스위치를 켠 요청에서만 이 거부에 목록·번호·필드·고정 코드의 항목을 싣는다. 끈 요청의 복구는 그대로다.
   - 붙는 지침의 자리. 붙는 지침은 그 요청의 지침이므로 먼저 자리를 받는다. 요청이 상한 가까이 차 있으면 그 바이트만큼 뒤쪽 발췌가 지금의 규칙대로 줄 수 있다. 조사 요청(전체와 slot)에서 플랫폼은 같은 요청을 붙는 파일 없이 맞췄을 때의 발췌 수와 비교해, 줄었으면 한계 `review_supplements_trimmed_input`과 줄어든 발췌 수(`supplement_trimmed_excerpts`)를 기록한다. verify·분류 요청의 맞춤은 후보마다 달라 이 비교를 하지 않는다.
   - 작성은 [지침 작성 규칙](REVIEW.md#지침-작성-규칙)을 따른다. 합성 회귀 집합의 유료 실행 한 번으로 회귀를 확인해야 하며 이 결정의 구현에서는 실행하지 않는다(소유자가 정한 예산).
   - 팩은 2.14.0 한 판이다. 모든 역할 digest와 기록·보고서의 팩 판이 바뀌고 예시 기록의 그 값을 다시 만든다. 요청 바이트는 바뀌지 않는다. 요청(`opencode.Prompt`)은 팩 id·판·digest를 담지 않고, 스위치를 끈 요청은 새 파일을 고르지 않는다.

7. **기본값 보존.** 네 스위치를 끄면 계획·task 키·요청·관리 설정·argv·기록·보고서가 이 기능 전과 같다(기록과 보고서의 팩 판·digest만 다르다). 확인은 `TestRequestsWithoutChangeContextKeepTheirBytes`가 그대로 통과하는 것과 가짜 upstream 리허설(`regression_pilot.py --dry-run`의 `--dump`와 `--compare-dumps`)에서 합성 회귀 집합 전체(PR 사례 포함)의 요청이 main과 같은 것이다.

8. **기록·보고서·schema.**
   - 스위치를 하나라도 켠 attempt의 모든 검토 기록은 `review_options`(켠 스위치 이름의 정렬된 목록)를 싣는다. 끄면 필드가 없다.
   - 전체 조사 기록은 목적 교환마다 `passes`의 항목(목적, 상태 `accepted`·`rejected`·`failed`·`not_sent`, 보내지 않은 이유, 돌려받은 후보·중복으로 뺀 후보·남긴 후보 수, 뺀 후보마다의 `dropped`)을 싣는다. 목적 교환 중에 취소되거나 수락한 교환 뒤 지침 팩을 읽지 못해 task가 끝나도 기록은 남는다. 실패 기록은 그때까지의 교환을 `passes`에 싣고(진행 중이던 교환은 `failed`와 그 이유, 취소면 `cancelled`), 수락했던 호출은 `result_discarded`로 바꿔 호출 수와 몫을 맞춘다. 호출은 task 안에서 attempt 번호를 잇고 목적을 단다. 기록 검사(`checkCalls`)는 목적 호출을 수락된 주 호출 뒤에만, 목적마다 연속으로 2회까지, 대조 → 관점 순으로만 받는다.
   - 새 필드는 선택 필드이며 기록 schema 판은 올리지 않는다. decoder가 형식과 일관성을 검사한다. 이전 기록과 저장된 보고서는 그대로 읽힌다. migration은 없다.
   - 보고서 생성기는 34를 유지한다. 새 필드는 지금의 생성기가 받지 않던 입력에만 있으므로 이미 받던 입력의 보고서는 그대로다.
   - 보고서는 `coverage.ai_review.review_options`와 장치별 수(9)를 싣고, Markdown·HTML에 켠 스위치와 수를 적는다. 웹 화면은 바꾸지 않는다.
   - 구현에서 정한 세부. 스위치는 시도의 caller가 선택 인터페이스(`ReviewOptions`)로 알리며, 그 인터페이스가 없는 caller(기존 시험 caller와 가짜)는 모두 끈 것으로 본다. 발췌가 준 수(`supplement_trimmed_excerpts`)는 PR 변경 내용이 없는 전체·slot 조사 요청에서만 비교한다(PR 요청은 변경 단계별 맞춤이 달라 같은 비교가 성립하지 않는다). `review.contract` 복구에 실은 보충 항목 수는 `supplement_repair_items`로, 실제로 보낸 복구 요청에 들어간 항목만 센다(요청 맞춤이 뺀 항목과 보내지 못한 복구는 세지 않는다). 지도의 비 Go 선언 표는 줄 첫 열에서 시작하는 선언 머리만 읽는다(들여 쓴 메서드는 기호로 세지 않는다). 스위치를 켠 예시 기록과 보고서는 `examples/options/`에 두어, 고정 digest 목록을 가진 `examples/review/`의 바이트 시험과 섞지 않는다.

9. **관찰할 수.** 모두 기록·호출 기록에서 세며 모델 서술은 쓰지 않는다. 목적 교환마다: 보낸 task, 수락·거부·실패, 보내지 않은 이유별 수, 목적 호출 수. 관점 교환: 돌려받은 후보, 중복으로 뺀 후보, verify로 넘긴 후보. 저장소 지도: 지도를 실은 요청 수와 싣지 않은 이유별 수, 실은 파일·기호·관계·바이트의 합, 다듬기 단계별 수, 보이지 않는 파일 수, 계산 한도에 걸린 요청 수. 지침 보충: 보충 파일별로 그것을 실은 호출 수, `review.contract` 복구에 실은 항목 수, 붙는 지침 때문에 발췌가 준 요청 수와 준 발췌 수. 조사 분리: 결함 탐색 답에서 버린 대조 수. `scripts/quality_eval.py`가 이 수(`review_options`, `review_option_counts`)와 상한·slot 한도가 뺀 것(`review_limits`: 장부의 호출과 상한, `budget_exhausted` task 수, 상한이 막은 주요 slot 수, 상한 때문에(`files_budget_exhausted`)와 slot 수 한도 때문에(`review_slice_limit`) 닿지 못한 파일 수와 남은 줄 수)을 사례마다 batch 결과에 옮긴다.
   - 팔의 증명. runner는 보고서의 기록이 밝힌 스위치(`coverage.ai_review.review_options`)가 팔의 스위치와 다르면 그 사례를 `review_options_mismatch`로 무효로 하고 batch를 멈춘다(모델 호출을 보낸 사례만). 회귀 파일럿은 스위치를 켜면 호출마다 역할·목적·전체 조사 여부가 정하는 지침 선택만 받는다. 스위치가 늘 붙이는 파일은 반드시 있어야 하고(그때 기본 선택은 틀린다), 요청이 필요할 때만 붙는 파일(지도, 단서 조건, 분리하지 않은 계약 있는 전체 조사의 대조 형식, 도구 후보를 검증하는 verify의 진단 원인)은 있거나 없을 수 있으며, 조사 선택에는 역할 지침이 꼭 하나 있다. 에이전트는 Hello의 스위치 목록이 정렬되지 않았거나 반복·알 수 없는 이름이면 시작하지 않는다.

10. **비용 추정 방법.** 가짜 upstream 리허설을 기준(넷 다 끔), 스위치 하나씩, 넷 모두로 돌리고 `--dump`의 요청을 사례마다 역할·목적별 요청 수와 바이트로 센다. 가짜 답은 실제 답과 다르므로 이 비는 입력 쪽 추정이고 출력 토큰은 세지 않는다. 합성 회귀 사례는 대개 한 요청에 다 들어가 지도를 싣지 않으므로, 이 저장소의 1,500~6,000줄 범위 여럿에서도 같은 표를 낸다.

11. **하지 않는 것.** 새 task·역할·모델 도구를 만들지 않는다. 역할 상한·후속 조사 입장 규칙·slot 계획을 바꾸지 않는다. 두 번째 해석기를 만들지 않는다. 진단 단서의 플랫폼 추적, slot 조사의 분리와 관점 교환은 하지 않는다. verify·후속 조사·분류·해석에 지도를 싣지 않는다. 기존 지침 파일과 계약 문자열을 고치지 않는다. 기록 schema 판·보고서 생성기 판을 올리지 않고 migration을 만들지 않는다. 웹 화면에서 스위치를 고치게 하지 않는다. 기본값을 바꾸지 않는다(측정 뒤 소유자가 정한다).

12. **위험(후보가 기본보다 나쁠 수 있는 곳).**
    - 결함 탐색 호출에서 문서 대조가 빠지면 계약을 따라 진입점에서 결과까지 읽던 일이 사라져 문서와 다른 동작에서 나오던 후보가 줄 수 있다. 문서 대조 호출은 결함 후보를 모르므로 결함과 대조를 함께 볼 때 얻던 연결을 잃을 수 있다.
    - 관점 교환은 근거가 약한 후보를 늘려 verify 부담과 오탐을 늘릴 수 있다. 분류 없이 줄 기준만으로 중복을 빼므로 같은 좁힌 줄의 다른 분류 결함이 빠질 수 있다(뺀 후보는 `dropped`에 남아 측정에서 셀 수 있다).
    - 지도는 보이지 않는 코드에 대한 추측 후보와 `inconclusive`를 늘리거나 기호를 근거처럼 다루게 할 수 있다. 남는 자리가 적은 요청에서는 지도가 실리지 않아 효과가 없을 수 있다.
    - 지도가 단서를 통해 내는 효과는 후속 조사가 실행될 때만 나타난다. 이 결정은 입장 규칙을 바꾸지 않는다.
    - 지침 보충이 `inconclusive`를 줄이는 대신 근거가 약한 지지·기각을 늘려 오탐이 늘 수 있다. 지침이 길어져 다른 지시가 묽어질 수 있다.
    - 목적 교환은 호출 상한 밖이므로 상한이 작은 run에서도 보내지고, run의 모델 호출이 상한보다 많아야 4회 많다.
    - 직접 읽기를 함께 켜면 조사 교환마다 각자 탐색 예산을 쓴다.

[검토](REVIEW.md#조사-분리와-보충-후보) · [보고서](REPORT.md#조사-분리와-보충-후보) · [평가](EVALUATION.md#회귀-집합-실행)

## 품질 평가

**A30 — 품질 평가 runner.** (기록 2026-11-19) REQ-006/011/013/027, NFR-010과 TC-120~122에 대해 다음을 확정한다.

1. 정답 차단은 모델로 가는 모든 텍스트가 지나는 relay에서 한다. runner가 제출 전에 입력을 검사하는 안은 agent와 OpenCode가 실제로 만든 프롬프트를 볼 수 없어 채택하지 않았다. 일치한 요청은 가리거나 고쳐 보내지 않고 막는다. 가리면 실험 입력이 바뀌기 때문이다. 막힌 사례는 무효로 빼고 차단 수를 따로 보고한다. 모델이 앞 역할에서 쓴 표현이 다음 역할 입력에 들어가는 경우도 기본값은 막는 것이다. 다만 결함을 맞힌 사례일수록 막혀 recall이 낮게 치우치므로, relay가 직접 돌려준 답의 ID만 예외로 하는 `--allow-model-echo`를 선택 옵션으로 두고 runner가 사례 단위로 다시 확인한다. 방식은 manifest와 채점 결과에 남는다. 목록은 라벨 문구 중 입력과 명시한 허용 텍스트(지침·도구 진단·역할 계약 envelope)에 없는 것만 담는다. 허용 텍스트는 자동으로 더하지 않고 SHA-256을 남긴다.
2. dry run은 relay의 명시적 `--test-upstream`(loopback만)과 가짜 upstream으로 한다. 환경변수나 기본값 변경은 두지 않았다. 시험 장부는 header에 표시되어 실제 장부와 서로 거부한다.
3. holdout 재사용은 막지 않고 표시한다. 같은 팩 id에 다른 digest의 실제 실행이 먼저 있으면 `holdout_seen_by_prior_revision`이고, 이 표시가 있는 batch를 포함한 비교는 독립 비교가 아니다. dry run은 본 것으로 세지 않는다.
4. 예산은 relay의 예약·상한이 보장한다. runner의 계획은 그 위의 사전 거절이다. 상한 추정은 팩의 모든 역할이 변형마다 호출되고 형식 복구 10%와 여유 1.5배가 붙는다고 본다. 사례별 장부 귀속을 위해 review 조건은 사례를 하나씩 실행한다.
5. 지표 분모는 사람이 판정한 단위이고 미판정 수를 함께 낸다. 위치 자동 대조는 판정이 아닌 구조 지표다. 비용·시간과 정확도는 한 점수로 합치지 않는다. 보고서 읽기는 사람의 답이 있을 때만 측정하고 모델로 흉내 내지 않는다.
6. 평가 중 `validate_bundle.check_report`와 제품의 보고서 검증이 두 군데 어긋난 것을 발견했다. 검사기는 원시 관찰 stream을 stdout만 받았지만 제품은 stdout·stderr를 모두 허용하고 cppcheck는 stderr에 쓴다. 검사기는 기록된 규칙 문맥에 설정 경로와 digest를 모두 요구했지만 제품은 digest만 요구하고 도구가 읽은 파일이 없으면 경로를 생략한다(비밀값 팩). 둘 다 검사기를 제품 계약에 맞췄다.
7. 검토 결과는 task 상태로 분류한다. 비밀값 선별이 실패해 검토 역할이 `skipped_policy`(`secret_screen_failed`)이면 정책 결과로 따로 세고 모델 실패로 세지 않는다. 보고서의 `llm_exposed_files`는 수만 주고 README 같은 문서 발췌도 세므로 코드 노출의 지표로 쓰지 않는다(`model_saw_snapshot_files`). 코드 노출은 보존한 검토 기록의 근거 목록(경로·종류)에서 낸다(`model_saw_code`, `labelled_file_in_investigate`). 기록은 review input의 근거 목록을 담으므로 요청 dump가 없는 유료 batch에서도 계산되고, dry run 변형에서 요청 dump와 같음을 확인했다.

[평가](EVALUATION.md)

**A79 — 예산 relay의 두 번째 고정 upstream은 Anthropic Messages API다.** (기록 2026-11-30) REQ-027, NFR-010과 TC-79·TC-121·TC-182에 대해 다음을 확정한다. 소유자가 Claude로 하는 유료 평가 실행에 예산을 주었다. A30의 relay 보장은 두 upstream에 모두 그대로다.

1. **모델이 upstream을 정한다.** `--model`의 `gpt-*` 모델은 이전처럼 `https://api.openai.com/v1/responses`, `claude-opus-5-5`·`claude-sonnet-5-5`는 `https://api.anthropic.com/v1/messages`(`anthropic-version: 2023-06-01`)로 간다. 둘 다 `http.client`로 직접 연결하고 프록시·redirect·재시도가 없다. 대상을 바꾸는 환경변수나 옵션은 두지 않았다. 키는 `ANTHROPIC_API_KEY`, 없으면 `CLAUDE_API_KEY`에서 한 번 읽고 두 변수를 모두 환경에서 지운다.
2. **SDK를 쓰지 않는다.** `anthropic` 패키지는 쓰지 않았다. relay는 의존성 없는 표준 라이브러리 도구이고, 프로젝트는 조용한 외부 다운로드를 금지한다. SDK의 자동 재시도는 relay의 "재시도 없음"과도 맞지 않는다.
3. **모델이 바뀌는 길을 두지 않는다.** payload는 `model`, `max_tokens`(relay 출력 상한), `system`, 역할이 번갈아 오는 `messages`, `output_config.effort`만 담는다. `fallbacks`, sampling, 도구, `cache_control`, assistant prefill은 보내지 않는다. `thinking`은 비워 둔다(이 모델들에서 adaptive이고, Opus 5.5에서 `disabled`는 400이다). `refusal`과 `end_turn`·`max_tokens`가 아닌 완료 사유는 실패(예약 전액 차감, 재시도되지 않는 424)이고 장부에는 완료 사유와 `stop_details.category`만 남긴다. 다른 모델 이름의 응답은 정지다.
4. **effort는 명시한다.** 기본 effort가 모델마다 다르므로(Opus 5.5 `medium`, Sonnet 5.5 `high`) 항상 보낸다. 클라이언트의 `reasoning_effort`(`low`~`max`)를 옮기고, 없으면 OpenAI 경로가 고정한 `low`를 쓴다. 장부 `reserve`의 `effort_source`가 클라이언트 값(`client`)인지 기본값(`default`)인지 남긴다. 제품의 relay 프로필은 effort를 정하지 않고, OpenCode 1.19.6이 relay에 보낸 Claude 요청은 그 필드를 담지 않았다(가짜 upstream dry run의 `effort_source: default`). OpenAI payload는 바뀌지 않았다.
5. **장부는 upstream과 Claude 모델에 묶인다.** Claude 장부의 header는 모델과 그 단가(Opus 5.5 입력 4·출력 20, Sonnet 5.5 입력 2·출력 10 microUSD/token)를 적고 다른 모델의 relay를 거부한다. OpenAI 장부의 header는 이전과 같아 기존 장부가 그대로 열리고 OpenAI 모델끼리 공유한다. 시험 장부도 Claude 모델이면 그 모델에 묶인다. runner의 계획·사전 거절·실행 중 예비금 확인은 장부 header의 단가를 쓴다. Claude 입력 단가는 기본 입력 단가다. relay가 `cache_control`을 보내지 않아 캐시 쓰기가 없기 때문이고, 그래도 보고된 캐시 토큰은 입력 토큰으로 같은 단가에 센다.
6. **제품 쪽 변경은 허용 목록 하나다.** 제품은 relay 모델을 `executor.MeteredModel`로 확인했고 이 목록이 `gpt-*`만 담았다. 두 Claude 모델을 더했다. relay 프로필(`OPENCODE_CONFIG_CONTENT`)의 모양은 그대로다.

**A80 — 코드 펜스 하나로 감싼 완전한 JSON 답은 펜스를 벗겨 읽고 흔적을 남기지 않는다.** (기록 2026-11-30) REQ-010·011, NFR-007과 TC-352에 대해 다음을 확정한다. 모델은 "JSON 객체 하나"를 요구받아도 답을 ` ```json ` 블록으로 감싸는 일이 잦고, 이런 답은 JSON이 아니라고 거부되어 `output_not_json` 재시도(역할당 호출 한 번)를 쓰고 역할을 실패시킬 수 있었다.

1. **규칙.** 앞뒤 공백을 자른 답이 줄 하나의 세 역따옴표(뒤에 `json` 표지, 대소문자 무관, 또는 표지 없음)로 열고, 줄 하나의 세 역따옴표로 끝나며, 그 사이에 세 역따옴표로 시작하는 줄이 없을 때만 안의 내용을 읽는다. 구현은 `internal/worker/opencode`의 `unfence`다. 줄 끝 CRLF와 뒤의 공백은 받는다.
2. **좁게 둔 이유.** 펜스 앞뒤의 글이나 블록 둘은 모델이 어느 쪽이 답인지 정하지 않았다는 뜻이고, 닫히지 않은 펜스는 출력이 잘렸을 수 있다는 뜻이다. 이들을 짐작으로 읽으면 실패를 성공으로 바꾸게 된다. `json` 아닌 표지는 모델이 그 내용을 JSON 답으로 쓰지 않았다는 신호라 받지 않는다. 맨 JSON 안의 펜스 줄도 그대로 거부한다. 그 밖의 맨 JSON 답의 처리는 바뀌지 않았다.
3. **뒤의 검사는 같다.** 벗긴 내용에 정규 JSON, `result`가 객체, 확인값 일치(틀리면 이전 이유 그대로), 확인값이 `result`에 없음, 출력 한도(펜스를 포함한 원문 길이)를 적용한다. 답을 읽는 곳은 이 한 곳이다. 검토 단계는 `opencode`가 돌려준 `result`만 받으므로 다른 곳에 같은 처리가 필요 없다.
4. **흔적은 남기지 않는다.** `review_output_degraded`와 호출의 `output_errors`는 플랫폼이 항목을 고치거나 뺀 형식 오류의 흔적이다. 펜스는 내용을 바꾸지 않고 답은 완전하며 이후 검사를 모두 거치므로 사용자가 알아야 할 한계가 없다. 한계를 남기면 모든 보고서에 소음이 되고, `output_errors`에 새 코드를 두면 분류표와 기록 규칙을 바꾸게 된다. 기록 schema는 그대로다. 펜스가 얼마나 흔한지는 기록에서 알 수 없다. 필요해지면 호출 수준의 표지를 기록 schema 변경으로 더한다.
5. **한계.** 설명 문장과 함께 JSON을 준 답은 여전히 재시도한다. 검토 지침은 바꾸지 않았다.

**A81 — 역할별 추론 effort·모델·출력 상한·제한시간은 정하지 않으면 요청이 그대로인 스위치다.** (기록 2026-12-01) REQ-026·027, NFR-010과 TC-355·TC-356에 대해 다음을 확정한다. 소유자는 한 커밋에서 세 가지(지금 동작, 역할별 effort, 역할별 effort와 모델 직접 읽기)를 재기로 했다. 그래서 새 설정은 모두 기본값에서 지금 요청을 바이트 단위로 바꾸지 않아야 한다.

1. **모양.** `agent.model.effort`(모든 검토 호출)와 `agent.model.roles.<역할>`(`effort`·`model`·`output_tokens`·`timeout_seconds`)를 두고, 직접 시작한 에이전트는 `--model-effort`·`--model-roles JSON`, 워커는 Hello `model_effort`·`model_roles`로 받는다. 역할은 지침 팩의 모델 역할 여덟이다. 연결 확인(`probe`)은 역할 설정을 받지 않고 모든 호출의 effort만 받는다(공급자가 그 값을 받는지 확인하는 몫, 소유자 확정). 모든 호출의 effort나 역할 모델이 바뀌면 연결 확인 기록이 낡은 것으로 보고 다시 확인한다. 둘 다 없으면 이전 기록의 fingerprint 그대로다.
2. **전송은 모델 `options`다.** `--variant`는 OpenCode 목록에 없는 모델에서 아무것도 하지 않았고 목록의 Claude 모델에서는 thinking 표시도 바꿨다. 옵션 이름은 SDK 패키지별로 가짜 upstream에서 확인한 것만 쓴다(`@ai-sdk/openai`·`@ai-sdk/openai-compatible`은 `reasoningEffort`, `@ai-sdk/anthropic`은 `effort`). 확인하지 않은 패키지와 키 없는 모델에는 보내지 않고 `model_setting_not_applied`를 남긴다. 짐작한 키를 보내면 공급자가 조용히 무시하거나 거부하는데, 어느 쪽인지 기록에서 알 수 없다. 운영자 OpenCode 설정의 모델 `options`는 지금처럼 옮기지 않는다(옮기면 기본값에서도 요청이 바뀐다).
3. **출력 상한은 호출의 상한이고 답의 크기는 그대로다.** 역할의 `output_tokens`는 모델 출력 한도(추론과 답)로 선언하고, 서술 길이와 후보 수는 계속 `review_output_tokens`가 정한다. effort를 올리며 출력 상한을 올렸을 때 답 요구까지 커지면 늘린 몫을 답이 다시 쓰고, effort 비교에 지침 변화가 섞인다. 선언하지 않으면 지금 상한이다(relay는 출력 토큰 예산, 그 밖에는 OpenCode 목록 값). effort를 정해도 상한과 제한시간을 자동으로 올리지 않는다. 역할 출력 상한은 1,536~32,000만 받는다. OpenCode 1.19.6은 모델과 무관하게 선언값과 32,000 중 작은 값을 보내므로(`OUTPUT_TOKEN_MAX`), 그 위의 값은 설정·예약·추정과 실제로 보낸 값을 어긋나게 할 뿐이다. 소유자가 이 분리(역할 상한은 호출 한도만, 답의 크기는 그대로)를 확정했다. (A92가 범위와 자동 상한·제한시간 부분을 바꿨다: 범위는 1,536~65,536이고 OpenCode의 최대값을 그 호출에만 올려 보내며, Claude 모델의 `xhigh`·`max` 호출은 상한을 정하지 않으면 64,000이다. 분리는 그대로다.)
4. **역할 모델은 같은 provider다.** 키 파일 하나와 relay 하나는 provider·모델 하나를 낸다. 다른 provider나 relay가 내지 않는 모델은 설정 오류로 모델 전체를 쓰지 않으며, 다른 곳으로 보내지 않는다. 소유자가 같은 provider만 받는 것으로 확정했다. 이 오류는 사유 `model_settings_invalid`와 역할·규칙을 적은 문장으로 `codeye up`·`codeye start`·`codeye model probe`·`GET /admin/opencode`가 보이고, 직접 시작한 에이전트는 시작할 때 사용법 오류로 끝난다(호출마다 `model_not_configured`로 실패하지 않게).
5. **기록.** 호출 기록과 보고서 호출 목록은 실제로 보낸 effort만 `effort`에 싣는다. 보내지 않았으면 필드가 없어 이전 기록·보고서와 바이트가 같다. 기록 schema 버전과 보고서 생성기 버전은 올리지 않았다(소유자 확정). 이전 decoder와 생성기는 이 필드가 있는 기록을 받지 않았으므로(엄격 decode) 같은 입력이 다른 보고서가 되는 경우가 없다(생성기 버전 규칙, `internal/report/types.go`).
6. **화면.** 설정 파일에서만 바꾼다. `codeye model probe`·`codeye up`이 보이고 `GET /admin/opencode`가 읽기 전용으로 싣는다. 웹 편집은 이번에 만들지 않았다.

[검토](REVIEW.md#역할별-모델-설정)

**A82 — 평가 relay는 요청마다 제품의 effort를 옮기고, runner의 상한은 capture dry run이 기록한 계획 호출을 쓴다.** (기록 2026-12-01) REQ-027, NFR-010과 TC-357에 대해 A30·A79를 다음과 같이 고친다.

1. **effort.** relay는 두 경로 모두 클라이언트의 `reasoning_effort`를 옮기고 모델의 상위가 받지 않는 값은 예약 전에 400으로 거부한다. 이전에는 OpenAI 경로가 이 값을 버리고 `--effort`로 고정했다. 장부 header의 effort는 effort를 이름 대지 않은 요청의 기본값이 되고, 기본값이 다른 장부는 이전처럼 거부한다(소유자 확정). 거부한 effort 요청은 장부에 `rejected`로 남아 runner가 그 변형을 `effort_refused`로 결과에서 뺀다. runner는 relay 모델이 받지 않는 effort가 설정에 있으면 `run`·`plan`을 시작하지 않는다. 요청마다 `reserve`에 보낸 effort와 출처가 남고 `--report`가 effort별 요청 수를 낸다.
2. **상한은 그대로 단단하다.** 예약은 effort와 무관하게 그 요청의 출력 상한을 최악 단가로 잡는다. effort가 섞여도 장부 하나의 상한과 예약 규칙은 바뀌지 않는다. relay의 `--max-output-tokens`보다 큰 출력 상한을 보낸 요청은 이전처럼 낮추되, 요청한 값을 `output_cap_requested`로 남겨 잘림을 effort 탓으로 잘못 읽지 않게 한다. runner는 역할 출력 상한이 relay의 값을 넘으면 시작하지 않는다. 요청은 이전처럼 하나씩 보낸다. relay의 `--upstream-deadline`은 모든 역할의 실효 제한시간과 같아야 하고 runner가 시작 전에 검사한다. 더 길면 클라이언트가 버린 답을 relay가 기다리며 비용을 치르고 다음 요청을 막으며, 더 짧으면 클라이언트가 기다리는 느린 호출을 끊고 예약 전액을 차감한다. relay ready 파일이 이 한도들을 싣는다.
3. **사전 거절의 상한.** slice가 계획된 변형의 상한은 호출 상한 × 가장 비싼 호출 × 여유 계수였고, 99회 상한에서 실제 계획보다 몇 배 커서 현실적인 장부를 거절했다. slot과 그 역할은 manifest와 범위에서 정해지므로 같은 표본의 capture dry run이 기록한 호출 수가 계획이다. 그 변형을 기록한 dry run이 있으면 상한은 (그 호출 수 + triage 호출마다 verify 하나) × (1 + 형식 복구 비율)에 계약 후속 검토와 실행 전체의 단서 후속 조사 각 두 요청을 더한 호출에 역할별 호출당 비용 × 여유 계수를 곱한 값이고, 호출 상한을 넘으면 이전 규칙이다. dry run은 이 실행과 같은 `agent_budget`으로 돌린 것만 받고, 같은 변형이면 다른 이력보다 dry run의 행을 쓴다. dry run 기록이 없으면(실제 batch 이력만, 또는 이력 없음) 이전 규칙 그대로다. 계획이 장부의 남은 금액이나 요청 수를 넘으면 이전처럼 시작하지 않는다. 남은 금액은 이 실행의 가장 큰 요청 하나의 relay 예약도 덮어야 한다(추정은 effort별 출력 가정, 예약은 출력 상한 전체이므로). 실모델 답에 따라 달라지는 호출은 복구 비율과 여유 계수로만 덮으므로 이 상한은 보장이 아니고, 지출의 보장은 장부 상한이다.
4. **역할별 effort의 추정.** runner의 `--model-effort`·`--model-roles`는 에이전트의 같은 옵션으로 넘어가고 `agent_budget`에 들어가 등록부가 구성으로 구분한다. 추정은 역할마다 그 effort의 출력 가정(`EFFORT_OUTPUT_TOKENS`)과 역할 출력 상한으로 센다. relay가 한 모델만 내므로 역할 모델은 runner가 받지 않는다.

A86이 직접 읽는 호출의 상한·요청 수·장부 요약을 더했고, 직접 읽는 변형은 상한 대신 기대값 × 3과 가장 큰 한 회차로 입장시킨다(A86 10). 직접 읽지 않는 실행의 위 규칙은 그대로다.

[평가](EVALUATION.md#표본과-예산)

**A85 — 모델 직접 읽기는 플랫폼이 호출 하나 동안 여는 도구 서버로 하고, 끄면 요청이 그대로인 스위치다.** (기록 2026-12-01) REQ-009/010/011/012/013/026/027, NFR-007/008/010과 TC-380~389에 대해 다음을 확정한다. A76의 2~4를 대신한다(A76의 단서 후속 조사는 그대로이며 직접 읽지 않는 조사가 쓴다). 소유자가 effort와 함께 직접 읽기를 나란히 재기로 해서 구현한다. 이 결정은 계약과 비용에 관한 것이다. 직접 읽기가 발견을 늘린다는 품질 주장이 아니며 효과는 유료 실행에서 잰다.

1. **스위치.** `agent.model.explore`와 `roles.<역할>.explore`(조사·검증만)가 켜고, `agent.model.explore_budget`(도구 호출 24, 원문 96 KiB, 읽기 200줄·16 KiB, 유예 2)이 묶는다. 검토 작업은 켜졌는지와 예산을 그 시도의 모델 설정, 곧 검토 호출이 쓰는 설정에 묻는다(`review.Caller.Exploration`, 필수 메서드라 에이전트의 시도별 호출 선택도 답을 전한다). 끄면 관리 설정·argv·프롬프트·기록이 이 기능 전과 같다. 지침 팩은 직접 읽기 지침 파일이 더해져 2.12.0이 되므로 pack digest와 판은 바뀐다(직접 읽지 않는 요청의 지침 문장은 그대로다).
2. **계약 다섯 가지는 도구 호출 단위로 지킨다.** A76 3이 말한 계약을 다음처럼 유지한다. 수집은 도구 단계 뒤의 마지막 답만 받고, 플랫폼 도구가 아닌 도구는 그대로 `policy_blocked`다. 요청 digest는 처음 보낸 프롬프트의 값이고, 도구 호출은 기록에 순서대로 남아 하나의 digest(`tool_calls_sha256`)로 묶인다. 인용 ID는 플랫폼이 읽기마다 발급하며 보낸 범위만 인용할 수 있다. 노출 기록은 보낸 범위를 모두 `origin: explored` 발췌로 남긴다. (A102가 보탬: 검증의 읽기가 앞 역할의 발췌와 정확히 같은 줄을 받으면 그 발췌를 앞 역할의 항목 그대로 남긴다.) 비밀값 선별과 범위·PR 경계·크기·생성 파일 관문은 내용을 읽기 전과 뒤에 적용하고 거절은 코드만 돌려준다.
3. **상한은 플랫폼이 센다.** 서버가 잠금 아래에서 호출과 바이트를 세고, 예산 뒤 유예를 넘기면 모델 호출을 취소한다(`exploration_budget_exceeded`). 예산과 유예와 끝내는 호출 하나의 합이 기록이 담는 96을 넘는 설정은 시작 때 거부하므로, 기록되지 않는 도구 호출은 없다. 결과는 보내기 전에 남은 바이트로 자른다. OpenCode의 `steps`(A76 4)는 쓰지 않는다. 플랫폼의 계수가 상한이다.
4. **비용.** 직접 읽기 호출은 호출 상한에서 한 번으로 센다. 도구 단계마다 공급자 요청이 하나 들고 입력이 커지지만 그 수는 예산으로만 묶인다. 예산 relay는 요청마다 최악을 예약하고 단계 수를 미리 알 수 없으므로(A76 2), relay를 거치는 직접 읽기는 설정 오류로 바로 멈춘다. 평가에서 직접 읽기를 재려면 직접 공급자 호출과 그 장부가 필요하다. (A86이 이 항목의 relay 부분을 고쳤다. Messages 앞단을 밝힌 Claude relay는 회차마다 예약·정산하며 직접 읽기를 나르고, 그 밖의 relay는 그대로 설정 오류다.)
5. **확인한 종류만.** 도구 호출을 OpenCode 1.19.6이 옮기는 것을 가짜 upstream으로 확인한 키 파일의 `openai`(Responses)와 `anthropic`(Messages)만 직접 읽는다. 다른 종류는 설정 오류이고 직접 읽기 없이 대신 보내지 않는다.
6. **단서와의 관계.** 직접 읽는 조사도 다른 조사와 같은 조건에서 단서 제안을 받는다. 조사의 기록된 도구 호출이 대체를 정한다. 읽기를 제공받은(근거 ID가 있는 읽기) 조사는 기록에 `leads_replaced_by_exploration`을 남기고 단서를 풀지 않으며, 그 후속 조사 task는 같은 이유로 `skipped_policy`다. 같은 코드를 두 방법으로 두 번 읽지 않게 한다. 도구를 한 번도 부르지 않았거나 검색·목록·거절뿐이어서 읽은 코드가 없는 조사는 다른 조사처럼 후속 조사를 받는다(요청이나 도구 호출만으로 대체를 정하면 아무것도 읽지 않은 조사의 단서를 잃는다).
7. **보고서.** 생성기 27이 직접 읽기 필드를 받고, 호출 목록의 회차·도구 호출 수·digest와 코드 분석 절의 `exploration`(역할별·실행 전체의 읽기 요청·제공·거절, 검색, 요청으로 읽은 줄과 파일, 거절 코드별 수)을 싣는다. 장부의 보낸 줄은 계획된 발췌만 세고, 직접 읽기로 읽거나 검색한 파일은 노출 파일 수에 든다. 이전 기록·보고서는 그대로 검증된다.
8. **관문과 기록.** 안전 관문은 검토 입력과 단서 후속 조사의 함수와 같고(PR 경계는 `outsideChange`, 빌드 산출물·설치된 의존성은 `notProjectSource`), 시험·문서·설정·vendored 코드 같은 관련성 기준만 일부러 넓다. 도구 서버는 기록 검사와 같은 판정으로 인자를 걸러 기록할 수 없는 값은 길이만 남기고, 호출 하나의 기록을 80 KiB 안에 두며, 그래도 기록 검사가 도구 호출을 거부하면 그 호출의 자유 형식 인자를 지우거나 그 호출을 뺀 기록을 저장한다(`exploration_record_reduced`). 뺀 검색이 보여 준 파일과 줄은 `search_shown`에 남아 노출 기록이 완전하다. 도구 읽기의 무결성 실패는 플랫폼 읽기처럼 작업 실패다([검토](REVIEW.md#모델-직접-읽기)).
9. **지침과 도구 설명의 작성자.** 직접 읽기 지침(`exploration.md`)과 모델이 보는 도구 설명·인자 설명·예산 소진 답은 평가 결과와 보류 자료를 읽지 않은 작성자가 설계 요구와 도구 서버의 동작만으로 썼다. 앞선 초안은 작성자가 평가 결과에 노출되지 않았다고 확인할 수 없어 읽지 않고 버렸다. 직접 읽는 요청의 공통 규칙 문장(입력·인용 범위, 형식 복구, 조사·검증 계약의 인용 범위)도 읽기가 돌려준 근거 ID를 인용할 수 있다고 말하게 바꾸고, 직접 읽지 않는 요청의 문장은 그대로 둔다. 합성 회귀 집합의 유료 실행 한 번으로 회귀를 확인해야 하며 이 변경에서는 실행하지 않았다.

[검토](REVIEW.md#모델-직접-읽기) · [보고서](REPORT.md#모델-직접-읽기) · [보안](SECURITY.md)

**A86 — 평가 relay는 Claude 모델의 직접 읽기를 Messages 앞단으로 받아 원문 그대로 전하고, 회차마다 토큰 종류별 단가로 예약·정산·귀속한다.** (기록 2026-12-02) REQ-026/027, NFR-007/010과 TC-420~429에 대해 A85 4(relay는 설정 오류)와 A82를 다음과 같이 고친다. 소유자가 한 커밋의 세 실행 묶음(지금 동작, 역할별 effort, effort와 직접 읽기)을 `claude-sonnet-5-5`로 재기로 했고, 모든 유료 평가 호출은 장부를 거쳐야 하므로 relay가 직접 읽기를 나른다. 이 결정은 비용 계약에 관한 것이며 직접 읽기의 품질 효과는 유료 실행에서 잰다.

1. **Claude relay의 선택, 모든 호출이 한 경로.** relay를 `--messages-front`로 시작하면 `POST /v1/messages`(Messages 앞단)를 열고 ready 파일에 `tool_round_trips: "messages"`·relay 스크립트 digest·종류별 단가 digest를 싣는다. 제품은 이 필드를 밝힌 relay에서는 직접 읽든 아니든, 역할과 형식 복구에 관계없이 모든 검토 호출을 OpenCode의 `@ai-sdk/anthropic` 패키지로 그 앞단에 보낸다. 실행 묶음마다 운반 경로가 다르면 경로의 차이가 스위치의 효과로 읽히기 때문이다. 플래그 없이 시작한 relay는 앞단을 열지 않고(404 `messages_front_not_served`) 제품은 이전과 바이트까지 같은 chat completions 경로로 보낸다(goldens, `TestSwitchOffCallsUnchanged`). gpt-* relay는 플래그를 받지 않고(종료 코드 2) 제품에서 직접 읽기는 이전처럼 설정 오류다. Responses API의 도구 왕복은 요청 형식과 캐시 과금이 달라 같은 장부 규칙으로 재지 않았다. 앞단을 밝히지 않은 Claude relay에서 직접 읽기를 켜도 설정 오류다.
2. **직접 호출과 같은 요청.** OpenCode 1.19.6이 Anthropic에 보내는 요청을 가짜 upstream으로 쟀다(유료 호출 없음). `stream: true`, `max_tokens`, `thinking: {type: adaptive, block_binding: {prefix_mismatch_behavior: drop_block}}`, `tool_choice: auto`, `eager_input_streaming`이 붙은 도구 세 개, `cache_control`(ttl 없음)이 붙은 system 한 블록과 마지막 메시지 두 개, 역할 effort가 있을 때만 `output_config.effort`, header `anthropic-version: 2023-06-01`, `anthropic-beta: thinking-binding-controls-2026-08-01`(도구 요청에는 `structured-outputs-2025-11-13`도), `x-opencode-session-id`다. thinking 블록은 서명과 함께 다음 회차에 그대로 돌아온다. 그래서 relay는 본문을 다시 만들지 않고 받은 바이트를 그대로 상위에 보내며, 상위 SSE를 그대로 돌려준다. 본문을 고치면 thinking 블록의 서명 결속과 캐시 접두가 깨져 직접 호출과 다른 요청이 된다. relay가 바꾸는 것은 인증 header(`x-api-key`)뿐이다. 실제 OpenCode → relay → 가짜 upstream의 요청이 OpenCode → 가짜 upstream의 요청과 같은 모양임을 시험하고, 직접 읽지 않는 호출은 호출마다 다른 작업공간 경로·증명값과 OpenCode system prompt가 밝히는 모델 ID의 provider 부분(`codeye-gateway/`와 `anthropic/`)을 빼면 본문이 같고 `anthropic-beta`·`anthropic-version`·`content-type`·`accept` header도 같음을 시험한다.
3. **바꾸지 않고 거절한다.** 본문을 고치지 않으므로 규칙 밖의 요청은 예약 전에 400·413으로 거절하고 장부에 `rejected`(코드, 대화, 회차)로 남긴다. 받는 것은 측정한 필드(`model`·`max_tokens`·`messages`·`system`·`tools`·`tool_choice: auto`·adaptive `thinking`·`stream`·`output_config.effort`), 플랫폼 도구 세 개(`codeye_*`), 5분 `cache_control` 네 개까지, 허용한 beta 둘이다. 1시간 캐시, 다른 도구·서버 도구, 이미지·문서 블록, assistant prefill, relay 출력 한도를 넘는 `max_tokens`, 모델이 받지 않는 effort는 거절한다. effort가 없는 요청은 제품이 만든 그대로 보내고 공급자 기본 effort(Sonnet 5.5 `high`, Opus 5.5 `medium`)로 돈다. relay도 제품도 effort를 더하지 않으며 장부는 그 회차를 `effort_source: absent`로 남긴다. 본문은 한 가지로만 읽는다: UTF-8(BOM·UTF-16·UTF-32 아님), 어느 깊이에서도 중복 키 없음, NaN·Infinity 없음, 짝 없는 surrogate 없음. 두 해석기가 다르게 읽을 수 있는 본문은 장부가 확인하지 않은 것을 청구받을 수 있으므로 `invalid_json`으로 거절한다. 정답 차단은 system·메시지 텍스트·도구 정의·도구 입력·도구 결과·thinking 텍스트에 적용한다. 대화 하나는 회차 96개(기록 하나가 담는 도구 호출 수), 메시지 191개까지다.
4. **회차 예약.** 회차마다 예약한다. 입력 상한은 요청 본문 바이트 + 메시지당 16 + 고정 256 + 도구 system prompt 286이다(BPE 토큰은 적어도 1바이트이고, thinking 서명·도구 정의·JSON 문법까지 모두 본문이다). 입력 상한 전체를 5분 캐시 쓰기 단가(입력이 청구될 수 있는 가장 비싼 종류)로, 출력 상한을 출력 단가로 매겨 2배하고 1,000을 더한다. 캐시 읽기를 가정하지 않으므로 받아들인 회차의 정산은 예약을 넘지 않는다(무작위 사용량의 속성 시험). 단가는 Anthropic 가격 페이지(2026-12-02 읽음)의 모델별 기본 입력·5분 쓰기·1시간 쓰기·읽기·출력이고 nanoUSD/토큰으로 둔다. 캐시 읽기 단가는 입력 단가의 고정 배수가 아니라 모델마다 적힌 값이다. 모르는 단가의 모델은 앞단을 열지 않는다. 새 Claude 장부는 header에 이 표(`token_rates_nanousd`)를 적고 장부를 열 때마다 relay의 표와 맞춰 본다. 표가 없는 이전 Claude 장부는 chat completions 경로로는 그대로 쓰지만 앞단 relay는 받지 않는다. 회차 k의 입력 상한에는 같은 대화의 앞 회차들이 정산된 출력 토큰 합을 더한다. 앞 회차의 thinking이 입력으로 돌아오는데, 표시를 생략한 thinking은 토큰보다 훨씬 작은 서명으로 본문에 실리기 때문이다(사용량 없이 정산된 회차는 출력 상한 전체로 센다). 그 값은 장부 잠금 안에서 다시 확인한다. 두 모델은 가격 페이지에 긴 컨텍스트 할증이 없어(1M 컨텍스트 전체가 표준 단가) 요청 크기가 단가를 바꾸지 않는다.
5. **회차 정산.** 응답의 `usage`(스트림의 `message_start`와 누적 `message_delta`)에서 입력·캐시 쓰기(5분·1시간)·캐시 읽기·출력을 종류별 단가로 곱해 한 번 올림한다. stop이 `end_turn`·`max_tokens`·`tool_use`이고 사용량이 상한 안일 때만 정산하고, 스트림 중 `error`, 거부, 그 밖의 stop, 사용량 없음은 예약 전액이다. 모델 불일치와 상한을 넘는 사용량은 이전처럼 정지한다. 단가표가 매기지 않는 사용량(0이 아닌 모르는 수치 키, standard 아닌 `service_tier`, `speed: fast`, `us` 같은 지역 추론 배수, 서버 도구 사용)도 적어도 예약 전액으로 정산하고 정지한다. 오류 응답과 거부의 과금은 공급자 문서가 밝히지 않으므로(오류·속도 제한·stop reason 문서, 2026-12-02 읽음) 예약 전액으로 남기고, 오류 응답도 연속 실패 정지에 센다.
6. **귀속.** 대화는 OpenCode의 `x-opencode-session-id`(제품 호출 하나가 세션 하나)이고, 회차는 assistant 메시지 수 + 1이다. 회차 1은 장부가 모르는 id여야 하고, 회차 k는 같은 id의 회차 k−1이 기록한 메시지 digest가 이번 요청의 마지막 두 메시지 앞과 같고(`cache_control`은 빼고 계산) 그 회차가 도구 호출로 정산되었어야 한다. 아니면 예약 전에 `conversation_unattributed`·`conversation_id_reused`·`conversation_turn_repeated`·`conversation_turn_limit`로 거절한다. 장부가 나눌 수 없는 지출은 생기지 않는다. 장부 판정은 장부 잠금 안에서 한다.
7. **상한은 그대로 단단하다.** 요청은 이전처럼 하나씩 보낸다. 대화 중간에 예산·요청 수가 모자라면 그 회차는 402 `budget_exhausted`이고 제품 호출은 실패한 호출(`model_unavailable`)로 끝난다. 그때까지의 회차는 정산된 대로 남는다. `--upstream-deadline`은 요청(회차) 하나의 제한시간이고 대화 전체는 제품 호출의 제한시간이 묶는다. runner는 이전처럼 역할 제한시간과 같은지 확인한다. relay는 상위 응답을 끝까지 받은 뒤 한 번에 돌려준다(스트리밍으로 흘려보내지 않는다). 제품의 OpenCode 설정은 `headerTimeout`·`chunkTimeout`을 호출 제한시간과 같게 두므로 가장 긴 회차도 기다린다. 앞단이 읽는 응답 한도는 4 MiB와 출력 상한 × 512바이트 + 1 MiB 중 큰 값이어서 최대 `max_tokens`(65,536)의 응답도 들어간다. 다른 relay 프로세스가 같은 장부를 쓰거나 relay가 대화 중간에 다시 시작해도 귀속은 장부에서 하므로 대화가 이어진다.
8. **제품 기록.** 직접 읽는 호출은 relay 앞단을 거쳐도 직접 호출과 같은 필드(`turns`·`tool_calls`·digest·usage)를 남긴다. 호출 기록의 usage는 직접 호출처럼 캐시 토큰을 넣지 않으므로, 종류별 토큰은 장부가 원천이다.
9. **runner.** 직접 읽는 역할의 호출은 대화 전체로 센다. 상한은 회차 `min(96, tool_calls + grace + 2)`, 첫 회차 뒤 모든 회차에 원문 예산 전체와 앞 회차 출력이 실린다고 보고 입력 전체를 5분 캐시 쓰기 단가로 매긴 값에 여유 계수를 곱한다(캐시 적중을 가정하지 않는다). 기대값은 앞 회차의 prompt를 캐시에서 읽는다고 가정한 추정이며 보장이 아니라고 출력에 적는다. 회차는 요청으로 세어 장부의 요청 수 상한과 비교한다. capture dry run과 실제 batch는 대화마다 회차, 호출마다 도구 호출을 행에 남기고, 실행 묶음(arm)마다 호출·요청·회차·도구 호출·종류별 토큰·차감·effort별 요청을 manifest의 `spend`와 `score`에 낸다. 비교하는 실행 묶음은 effort·직접 읽기 설정(등록된 스위치) 밖에서 같아야 하고(모델, 지침 팩과 빌드 커밋, 표본, 호출 상한·요청 예산·출력 상한·제한시간, relay 한도·앞단·스크립트 digest·단가 digest, 가짜와 실제 upstream의 구분, 분석기, 정답 목록), `run --arm-of`가 다른 묶음을 첫 유료 호출 전에 거절한다.
10. **직접 읽는 변형의 입장(A82 사전 거절을 고침).** 직접 읽는 변형의 상한은 캐시 적중이 없고 모든 회차가 원문 예산 전체를 싣는다는 최악 가정이라 실제 대화와 멀다. 그래서 직접 읽는 실행은 (i) 가장 큰 한 회차의 예약이 남은 금액(예비금 제외)에 들고 (ii) 기대값 × 3이 들면 시작한다. 기대값은 같은 설정의 실제 행(대화별 차감)이 있으면 그 평균, 없으면 capture의 회차를 쓴 공식이다. `plan`은 "예상(추정)"과 "최악 가정(보증 아님)"을 함께 보이고 보증은 relay의 hard cap뿐이라고 적는다. 상한에 대화 중간에 잘린 변형은 `budget_refused`로 빼고 그 지출을 실행 묶음별 `wasted_microusd`로 보인다. 직접 읽지 않는 실행은 이전 사전 거절 그대로다.
11. **요청 수.** 회차는 요청으로 센다. 앞단 장부는 `--max-requests`를 5,000까지 받는다(앞단 아닌 장부는 1,000 그대로). runner는 계획한 호출 × 기대 회차를 남은 요청 수와 비교하고, 모자라면 필요한 `--max-requests` 값을 밝혀 거절한다.
12. **선언한 비교.** 비교는 첫 실행 묶음이 `run --comparison NAME`으로 시작할 때 선언되고 결과 디렉터리의 `comparisons/NAME.json`에 남는다. 뒤의 실행 묶음은 시작 전에 앞의 모든 묶음과 대조된다. `score`는 비교 이름이 있는 review batch나 `--arms`로 둘 이상을 하나의 결과로 낼 때 같은 비교의 검사한 묶음만 받고(이름 없는 이전·지침 팩 비교 묶음은 이전처럼 채점한다), capture는 유료 묶음과 같은 비교에 들지 않으며, 요청이 두 relay 경로로 나뉜 묶음은 거절한다.
13. **모델 거부.** 모델이 거부한 요청(HTTP 200, `stop_reason: refusal`)은 예약 전액으로 남고 제품 호출은 실패한다. runner는 그 변형을 `model_refusal`로 빼고 실행 묶음별 거부 수를 보인다.
14. **대화가 다시 쓰일 때.** OpenCode가 앞 회차를 압축하거나 고쳐 보내면 접두가 달라 `conversation_unattributed`로 거절되고(지출 없음) 제품 호출은 `model_unavailable`, 행은 `relay_rejected`다. OpenCode의 자동 압축은 선언한 컨텍스트에 가까울 때 일어나고, 제품은 요청 한도·원문 예산·앞단 여유를 더한 컨텍스트를 선언하므로 정상 예산에서는 닿지 않는다.

[평가](EVALUATION.md#messages-앞단) · [검토](REVIEW.md#모델-직접-읽기)

**A88 — 직접 읽기 여부는 검토 호출자의 필수 답이고, 평가 runner는 도구 없이 닿은 직접 읽기 요청에서 멈추며, 시험 장부는 금액 추정으로 거절하지 않는다.** (기록 2026-12-02) REQ-026/027, NFR-007/010과 TC-437·438에 대해 A85 1·A82 3·A86을 다음과 같이 보탠다.

1. **필수 답.** 검토 작업은 직접 읽기 여부와 예산을 `review.Caller.Exploration(scratch, role)`으로 묻는다. 선택 기능을 형식 단언으로 찾던 방식은 호출자를 감싸는 쪽(에이전트의 시도별 호출 선택)이 메서드를 빠뜨리면 조용히 꺼졌고, 실제로 `codeye agent`의 워커는 `--model-explore`·`agent.model.explore`를 받고도 도구를 주지 않았다. 필수 메서드는 그런 호출자를 빌드에서 막고, scratch를 받으므로 답이 그 시도의 검토 호출이 쓰는 설정과 같다. 제품 경로는 TC-437이 빌드한 에이전트·워커로 세 번 확인한다. 에이전트 플래그로 켠 경로, 서비스가 띄우는 대로 `--model-instance-config`만 주고 설정 파일의 `agent.model.explore`와 역할별 끔(`roles.verify.explore: false`)을 워커가 시도마다 읽는 경로, 그리고 끈 경로다. OpenCode가 없는 CI에서는 이 smoke를 건너뛰고(마지막 PASS 줄이 이를 밝힌다) 두 경로를 모두 다루는 단위 시험만 돈다.
2. **runner의 정지.** 직접 읽기를 켠 batch에서 직접 읽는 역할의 요청이 도구 정의 없이 relay에 닿으면 그 batch는 직접 읽는 실행 묶음이 아니다. runner는 끝난 첫 변형에서 멈추고 그 변형을 `exploration_not_offered`로 무효로 두며 종료 코드 1로 끝난다(capture도 같다). 직접 읽는 호출의 모든 회차가 도구를 선언하므로(도구 예산과 유예를 다 쓴 호출의 마지막 회차까지, 가짜 upstream으로 확인) "도구를 받고 부르지 않음"(유효)과 "도구를 받지 못함"(무효)은 장부만으로 갈린다. relay에 닿기 전에 직접 읽기를 시작하지 못한 호출은 장부에 없으므로 작업 사유(`exploration_unavailable`, `model_settings_invalid`)로 보고 `exploration_not_started`로 무효로 두고 멈춘다. 직접 읽는 호출이 없던 변형은 유효하되 도구를 받은 호출 수 0으로 세어 실행 묶음의 지출과 채점 표에 보인다. 직접 읽는 회귀 실행은 장부 없이 시작하지 않는다.
3. **시험 장부의 사전 거절.** `test-loopback` 장부는 가짜 upstream의 사용량으로 정산하므로 금액 추정은 그 장부의 지출이 아니다. 이력 없는 capture의 상한(출력 상한 32,000 등)이 시험 relay의 기본 예산을 넘어 거절되던 것을, 시험 장부에서는 금액 비교 없이 가장 큰 한 요청의 예약과 요청 수만 확인하도록 고친다. 시험 relay의 `--budget-usd`를 올리라는 안내는 hard cap(25 USD)보다 큰 상한의 capture를 풀지 못해 택하지 않았다. 실제 장부의 규칙은 그대로다.
4. **회귀 실행의 설정.** 회귀 실행(`regression_pilot.py`, `test_postgres.py --pilot`)도 평가 runner와 같은 검토 설정을 같은 검사 코드로 받아 에이전트에 넘기고 결과 옆에 남긴다. 그래야 지침·설정 변경의 회귀 검증이 유료 비교와 같은 구성으로 돈다. 직접 읽는 역할의 고정 digest는 직접 읽기 지침을 넣은 값으로 대조하고 장부의 도구 선언을 확인한다.

[검토](REVIEW.md#모델-직접-읽기) · [평가](EVALUATION.md#표본과-예산) · [시험](TESTING.md)

**A90 — 평가 relay의 장부 하나당 hard limit는 USD 200이고, 적용되는 상한은 운영자가 `--budget-usd`로 정한 값이다.** (기록 2026-12-03) REQ-026, NFR-010과 TC-79에 대해 다음을 확정한다.

1. **안전장치이지 예산이 아니다.** `HARD_CAP_MICROUSD`는 잘못 친 `--budget-usd`(자릿수 오타)를 시작 전에 막는 값이다. 실제로 적용되는 상한은 운영자가 `--budget-usd`로 준 금액이며 소유자가 승인한 예산 안에서 정하고, 장부 header의 `cap_microusd`에 남는다. 기본값 9.99는 그대로이고 더 큰 금액은 명시해야 한다.
2. **25에서 200으로.** 한 번의 batch가 작던 때는 USD 25로 충분했다. 한 비교의 여러 묶음은 장부 하나를 함께 써야 하고([비교 실행](EVALUATION.md#비교-실행)) 소유자가 더 큰 모델 예산을 승인했으므로, 직접 읽는 묶음의 입장 기준(기대값 × 3)이 25를 넘는 계획이 거절되던 것을 200으로 올려 푼다.
3. **그대로 두는 것.** 200을 넘는 `--budget-usd`는 거절하고, 기존 장부는 더 큰 값으로 재시작해도 자기 상한과 잔액을 유지하며, header가 200을 넘는 장부는 200으로 줄여 읽는다. 금액은 정수 microUSD라 값을 키워도 넘침이 없고 예약은 상한과 요청 수로 막는다. 요청 수 상한(`HARD_MAX_REQUESTS` 1,000, 앞단 장부 5,000)은 바꾸지 않았다.

[평가](EVALUATION.md#예산-relay와-장부) · [시험](TESTING.md)

**A91 — 이미 청구된 합계의 문서화된 분해와 직접 호출의 `caller`는 받고, 모르는 usage·필드는 계속 거절하며 무엇이 모르는 것인지 남긴다.** (기록 2026-12-03) REQ-026, NFR-010과 TC-445·446에 대해 A86의 단가표가 매기지 않는 usage 정지를 다음과 같이 고친다.

1. **관찰.** 첫 유료 canary(실제 Anthropic API, `claude-sonnet-5-5`, Messages 앞단)에서 생각을 많이 쓴 `documents` 호출이 `usage.output_tokens_details`를 담아 왔고, relay는 이를 모르는 usage로 보아 `usage_out_of_bounds`로 정지하고 예약 전액(828,350 microUSD)을 차감했다. 생각이 적은 호출(출력 488)은 `ok`였다.
2. **받는 것.** 모델 문서(Pricing 절, 2026-12-03 읽음)는 `output_tokens`가 청구의 전체이고 `output_tokens_details.thinking_tokens`는 그 안의 읽기 전용 분해라고 적는다. 그래서 `thinking_tokens`가 0 이상의 정수이고 `output_tokens` 이하이면 청구액을 바꾸지 않고 `detail.tokens.thinking`에 남기며 `--report`가 더한다. 스트림에서는 마지막 `message_delta`의 `usage`가 객체를 통째로 가져오고 `message_start`의 값과 합치지 않는다.
3. **계속 정지하는 것.** 그 객체의 다른 0이 아닌 키, 정수가 아니거나 음수인 값, 출력보다 큰 `thinking_tokens`, 객체가 아닌 값은 이전처럼 `usage_out_of_bounds`이고 적어도 예약 전액이다. `unpriced_usage`는 중첩 키를 `output_tokens_details.NAME` 경로로 남겨 장부만으로 다음 모르는 키를 알 수 있게 한다.
4. **되돌려 보내는 블록의 필드.** 두 번째 유료 canary에서 OpenCode의 Anthropic 패키지가 API가 모든 `tool_use` 블록에 붙이는 `caller`를 되돌려 보내 회차 2가 `unsupported_block_field`로 거절됐다. 가짜 upstream이 이 필드를 내지 않아 dry run이 이를 놓쳤다. 응답 블록에 API가 붙이는 필드는 문서가 밝히고 비용에 영향이 없을 때만 받는다. `caller`는 `{"type":"direct"}`만 받고 프로그램 호출(code execution)은 `tool_caller_not_allowed`로 거절한다. 앞단은 플랫폼 도구의 직접 호출만 재기 때문이다. 가짜 upstream은 모든 `tool_use`에 `caller`를 싣는다.
5. **거절의 진단.** 모르는 키·블록 type·필드·beta·도구·caller로 거절하면 장부 `rejected` 줄에 위치와 안전한 이름(`detail`)을 남겨, 다음에 모르는 것을 유료 호출을 다시 하지 않고 장부에서 읽는다. 값과 메시지 글은 남기지 않는다.
6. **채택하지 않은 안.** 모든 모르는 키를 받는 안은 청구되는 새 수치를 놓칠 수 있어 버렸다. 문서가 청구된 합계의 분해라고 밝힌 키만 받는다. 가짜 upstream은 실제 모양대로 생각 블록이 있는 응답에 이 분해를 싣는다.

[평가](EVALUATION.md#messages-앞단) · [시험](TESTING.md)

**A92 — 선언한 출력 상한은 32,000을 넘어도 실제로 보내고, Anthropic 키 파일·평가 relay로 가는 Claude 모델의 `xhigh`·`max` 호출은 상한을 정하지 않으면 64,000과 그에 맞는 제한시간을 쓰며, 상한에서 멈춘 호출은 원인을 남긴다.** (기록 2026-12-03) REQ-026·027, NFR-010과 TC-448~451에 대해 A81 3의 "역할 출력 상한은 1,536~32,000만 받는다"와 "effort를 정해도 상한과 제한시간을 자동으로 올리지 않는다"를 다음으로 바꾼다. 답의 크기는 계속 `review_output_tokens`가 정한다(A81 3의 분리는 그대로).

1. **관찰.** 2026-12-03 실제 API(`claude-sonnet-5-5`, 평가 relay)에서 `xhigh`로 둔 실행 전체·slot `investigate` 호출 7개 중 6개가 출력 32,000 토큰에서 `stop_reason: max_tokens`로 끝났고 그중 31,000~32,000이 생각이었다(호출당 약 235초). 제품은 `model_output_incomplete`를 남겼고 분석한 사례가 모두 `required_review_incomplete`로 `partial`이었다. 같은 호출이 공급자 기본 effort에서는 13,000~26,000 토큰으로 끝났다. 모델 문서는 `xhigh`·`max`에 `max_tokens` 64,000 이상을 권한다. 제품은 `xhigh`를 받아 놓고 확실히 실패하는 호출을 보내고 있었다.
2. **OpenCode의 최대값을 그 호출에만 올린다.** OpenCode 1.19.6은 `min(선언한 limit.output, 최대값)`을 보내고 선언이 없으면 최대값을 보낸다. 최대값은 32,000이고 `OPENCODE_EXPERIMENTAL_OUTPUT_TOKEN_MAX`가 바꾼다(가짜 upstream 요청으로 확인, [검토](REVIEW.md#역할별-모델-설정)). 이 변수를 모든 호출에 두면 상한을 선언하지 않은 호출의 요청이 바뀌므로, 관리 환경은 호출이 32,000보다 큰 상한을 선언할 때만 그 값으로 넣는다. 32,000 이하를 선언하거나 선언하지 않은 호출은 환경·설정·argv·요청이 바이트 단위로 이전과 같다. 운영자 OpenCode 설정의 `limit.output`에는 넣지 않는다(운영자의 값을 바꾸지 않는다). 설정을 바꾸지 않았는데 요청이 바뀌는 경우는 둘이다: Anthropic 키 파일(OpenAI 호환 아님)이나 relay로 Claude 모델에 `xhigh`·`max`로 가는, 상한을 정하지 않은 역할의 호출(64,000과 1,200초)과, `review_output_tokens`가 32,000보다 큰 relay 호출(전에는 32,000이 나갔고 이제 그 값과 그에 맞는 제한시간이 나간다. 32,768이면 기본 600초가 615초가 되어 평가 relay의 `--upstream-deadline`도 615여야 한다). 둘 다 전에는 설정한 값이 실제로 쓰이지 않던 경우다. 이와 별도로, 상한을 선언하는 직접 읽는 키 파일 호출은 문맥 한도에 relay Messages 앞단과 같은 탐색 몫(탐색 바이트 예산 + 262,144)을 더한다. 32,000 이하 상한을 정한 그런 호출은 설정(OpenCode 프로필의 `limit.context`)이 이전과 다른 유일한 경우이고, 모델에 가는 요청의 `max_tokens`·`max_output_tokens`·도구·`thinking`은 그대로다(가짜 upstream의 첫 요청으로 비교, 대화가 요약되지 않는 한). OpenCode는 회차 사용량이 선언한 문맥 − 출력 상한에 이르면 대화를 요약하므로, 이 몫이 없으면 작은 요청 예산의 호출이 탐색 중에 요약된다(가짜 upstream으로 확인, [검토](REVIEW.md#역할별-모델-설정)). 직접 정한 상한에도 있던 문턱이고(Anthropic 키 32,000 상한과 큰 입력에서 요약 1번 뒤 `model_output_invalid`, OpenAI 키 64,000 상한에서 요약 26번), 기본 상한이 그 호출을 늘렸다. OpenCode 설정 파일의 provider는 설정의 문맥 한도가 있으면 그 값을 쓴다.
3. **범위는 65,536.** 역할 출력 상한은 1,536~65,536으로 출력 토큰 예산과 평가 relay `--max-output-tokens`의 최대와 같다. 64,000(권장값)만 받는 안은 이미 65,536까지 받는 예산과 다른 범위를 하나 더 둘 뿐이라 택하지 않았다. 모델 한도보다 큰 값은 공급자가 거부하고 호출이 실패한다.
4. **기본값으로 고치고 거부하지 않는다(안 a와 알림).** Claude 모델에 `xhigh`·`max`로 가는 호출은 역할의 `output_tokens`가 없으면 64,000을 선언한다(아래 provider 종류만, relay는 출력 토큰 예산이 더 작을 때만). 직접 정한 상한이 64,000보다 작으면 설정은 받고 `codeye model probe`·`codeye up`의 `model settings:` 줄이 권장값보다 작다고 알린다. 설정 오류로 막는 안(b)은 "사용을 막지 않고 한계를 기록한다"는 방향에 맞지 않고, 운영자가 의도적으로 작은 상한을 재는 실험도 막는다. OpenAI 모델은 relay가 `xhigh`·`max`를 받지 않고 그 effort가 필요로 하는 출력을 확인하지 않아 기본값을 바꾸지 않는다. 기본값은 effort를 Claude 모델에 실제로 싣는 provider 종류, 곧 Anthropic 키 파일(OpenAI 호환 아님)과 평가 relay의 `claude-` 모델에만 둔다. provider 이름이 아니라 호출이 쓰는 종류로 정한다. router, 운영자 OpenCode 설정(provider 이름이 `anthropic`이어도, 별칭의 `id`가 다른 모델일 수 있다), `openai_compatible` 키 파일은 effort가 실리는지 모르고 운영자 설정의 `limit.output`에 쓰지 않는다는 2와도 맞지 않으며 effort가 실리는지 모르는데 상한과 제한시간만 두 배가 되므로 두지 않고, 확인 화면이 `output_tokens`를 직접 주라고 알린다. 연결 확인은 답이 작고 시작 화면이 알린 대기 시간을 지켜야 하므로 바꾸지 않는다. `GET /admin/opencode`는 설정한 값만 싣고 이 기본값은 싣지 않는다.
5. **제한시간은 상한을 따른다.** 역할이 `timeout_seconds`를 정하지 않으면, 선언한 상한이 32,000을 넘는 호출은 600초 × 상한 ÷ 32,000(64,000이면 1,200초)과 모델 제한시간 중 긴 값을 쓰고 `headerTimeout`·`chunkTimeout`도 같은 값이다. 측정한 출력 속도(초당 약 136 토큰)로 64,000 토큰은 약 8분이다. 평가 relay의 기한은 모든 역할의 실효 제한시간과 같아야 한다는 A82 2의 규칙은 그대로이고, runner가 같은 계산으로 검사하며 역할마다 다르면 모두를 덮는 `--model-timeout` 값을 알린다. 상한을 따라 길어진 기본값을 relay 기한과 다르게 허용하는 안은 A82 2가 막으려던 대기 비용과 잘림을 되살리므로 택하지 않았다.
6. **상한에서 멈춘 호출.** 호출은 그대로 `model_output_incomplete`이고 성공이 되지 않는다. OpenCode의 완료 사유 `length`(Messages `max_tokens`, Responses `max_output_tokens` 모두 그렇게 온다. Anthropic 패키지는 드문 `model_context_window_exceeded`도 `length`로 바꾸므로 한계 문구가 그 경우를 함께 적는다)이면 단계 기록에 `model_output_cap_reached`를, 호출 기록과 보고서 호출 목록에 선언한 상한 `output_cap`을 effort 옆에 남긴다. 상한을 선언하지 않은 호출에 OpenCode가 보낸 값(모델 목록 값과 32,000 중 작은 값)은 CODEYE가 확실히 알 수 없어 기록하지 않고, 한계 문구가 그 경우를 함께 적는다. schema 버전과 생성기 버전은 effort(A81 5)와 같은 이유로 올리지 않았다. 상한에서 멈춘 호출을 다른 effort나 더 큰 상한으로 다시 보내지는 않는다. 재시도는 큰 예약을 한 번 더 쓰고 측정하는 설정을 바꾸므로 소유자가 정한다.
7. **재지 않은 것.** 64,000이 프로젝트 크기 입력의 `xhigh`에 충분한지, 64,000 토큰 응답이 relay 기한 안에 오는지는 유료 호출 없이 알 수 없어 다음 측정으로 남는다. 평가 runner의 effort별 출력 가정(`EFFORT_OUTPUT_TOKENS`, `xhigh` 8,000)은 측정한 값보다 작지만 이번에 바꾸지 않았다. relay 예약은 출력 상한 전체로 잡으므로 지출의 보장은 그대로다.

[검토](REVIEW.md#역할별-모델-설정) · [평가](EVALUATION.md#표본과-예산) · [시험](TESTING.md)

**A101 — 봉인 비교 뒤에도 검토 기본값은 지금 동작이다(effort를 보내지 않고 직접 읽기를 끈다).** (기록 2026-12-03) REQ-026·027, NFR-010에 대해 다음을 확정한다. A81·A85가 스위치로 둔 역할별 effort와 직접 읽기의 기본값을 정한다.

1. **결정.** 지금 동작(A), 역할별 effort(B), 역할별 effort와 직접 읽기(C)를 한 빌드(`7bfd3bdc`)와 `claude-sonnet-5-5`로 봉인한 `holdout` 분할 18사례에서 한 번씩 비교했다. 사전에 정한 규칙(라벨 결함 발견의 엇갈린 사례가 후보 쪽으로 적어도 5 대 1)으로 B와 C 모두 더 낫다고 보이지 않았고, 규칙대로 기본값은 A로 남는다. B·C가 2~3사례 앞선 것은 개선이나 경향으로 보고하지 않는다. 스위치는 그대로 두고 운영자가 켤 수 있다.
2. **다시 볼 조건.** 직접 읽기 팔에서 필수 검토가 끝나지 않는 사례, 같은 보고서 안의 중복 finding, 인용 원문이 저장되지 않은 finding([로드맵](ROADMAP.md#서비스-수준-개선))을 다룬 뒤, 새 봉인 사례로 사전에 등록한 비교를 다시 해야 기본값을 바꾼다. 이번 봉인 분할은 쓴 것이라 다시 독립 비교에 쓰지 않는다.
3. **판정의 설계 이탈.** 판정은 설계와 달리 판정자 1(Claude Opus 5.5)을 사례마다 새 인스턴스 18개로 나눠 한 사례의 세 팔을 함께 보게 했고 모델 finding만 판정했으며, 판정자 2(Claude Sonnet 5.5)는 191개 표본을 인스턴스 셋으로 판정했고, 판정 중에 격리 검사 하나를 고쳤다. 이탈과 수치는 [평가 결과](EVALUATION-RESULTS.md#직접-읽기와-effort의-세-갈래-봉인-비교)에 있다.

[평가 결과](EVALUATION-RESULTS.md#직접-읽기와-effort의-세-갈래-봉인-비교) · [로드맵](ROADMAP.md#서비스-수준-개선) · [검토](REVIEW.md#모델-직접-읽기)

**A102 — 직접 읽는 검증의 읽기가 앞 역할의 발췌와 정확히 같은 줄을 받으면 그 발췌를 앞 역할의 항목 그대로 기록한다.** (기록 2026-12-03) REQ-010/011/027과 TC-540~542에 대해 A85 2의 "노출 기록은 보낸 범위를 모두 `origin: explored` 발췌로 남긴다"를 다음과 같이 보탠다.

1. **관찰.** 직접 읽기를 켠 측정 실행 일부에서 필수 `review.verify`가 `review_lineage_mismatch`로 실패해 AI 코드 검토가 `required_review_incomplete`로 수행되지 않았다(직접 읽지 않은 실행에는 없었다). 검증 호출은 끝까지 진행되어 청구되었다. 실패한 검증 기록마다 어긋난 항목은 하나였다. 조사 기록의 `context` 발췌(후보가 인용하지 않은 파일의 80줄이 넘는 단위, 그래서 검증 요청이 다시 보내지 않은 것)와 같은 근거 ID를 가진 `explored` 발췌였고, 검증 호출의 읽기가 정확히 그 줄을 받은 것이었다. 경로·blob·줄·종류는 같고 출처 표시만 달랐다.
2. **원인.** 근거 ID는 (snapshot, 경로, blob, 행 범위)로 정해지므로 읽기의 ID가 앞 역할 발췌의 ID와 같을 수 있다. 읽은 범위를 기록에 더하는 곳(`noteExploration`)은 이미 기록에 있는 ID만 그대로 두었고, 기록에 없는 앞 역할의 발췌와 같은 범위는 `explored`로 더했다. 계보 검사([인용](REVIEW.md#인용))는 앞 역할과 ID가 같은 항목이 그 항목 그대로이기를 요구하므로 검증 전체가 실패했다.
3. **앞 역할의 항목으로 기록한다.** 검증 task는 계보 검사가 쓰는 앞 기록(조사, 받아들인 후속 조사, 해석, 분류 slot의 분류 기록)을 호출 전에 정하고, 읽은 범위가 그중 한 항목과 같은 경로·blob·줄이면 그 항목(출처 표시·심볼 포함)을 기록한다. 줄과 원문이 같은 발췌이고, 감싸는 선언·확장 창·좁힌 인용이 앞 역할의 발췌와 같을 때 이미 쓰는 규칙과 같다. 도구 호출은 같은 근거 ID로 그 읽기를 가리키고, 보고서의 직접 읽기 수는 도구 호출에서 세므로 바뀌지 않는다.
4. **보호는 그대로다.** 계보 검사(`record.CarriesUpstreamEvidence`)와 보고서의 같은 검사는 바꾸지 않았다. 출처 표시만 `explored`로 바꾼 항목, 다른 줄·blob·종류의 항목은 워커와 보고서 모두 계속 거부한다. 앞 역할의 좁힌 범위(`cited`)는 그 범위를 담은 발췌가 기록에 함께 있어야 하므로(`checkCitedRanges`) 바꾸어 기록하지 않는다. 그런 범위와 정확히 같은 줄의 읽기는 이전처럼 `explored`로 남고 계보 검사가 그 task를 실패로 끝낸다. 검증 요청이 그 범위를 보내지 않았으므로 모델이 같은 줄을 고를 일은 드물다고 보고 남긴 한계다.
5. **모델 입력은 같다.** 요청·지침·역할 상한은 바뀌지 않는다. 합성 재현(TC-540)에서 읽기 뒤 형식 복구까지 검증 요청 두 개의 digest가 수정 전후에 같았다.
6. **남은 것.** 바꾸어 기록한 항목은 직접 읽기 발췌 상한(288)이 아니라 인용 근거 256개 상한에 든다. 앞 역할의 좁힌 범위와 정확히 같은 줄의 읽기는 4처럼 여전히 검증 task를 실패로 끝낸다.
7. **보고서가 제외한 기록의 호출도 남긴다(생성기 30).** 보고서는 계보 검사로 제외한 검토 기록(`review_lineage_mismatch:<task>`)의 호출을 호출 목록에서 빼고 직접 읽기 수에도 넣지 않았다. 그래서 끝까지 진행되어 청구된 검증 대화가 보고서에서 사라졌다(기록에는 남아 있었다). 실패는 버리지 않고 기록한다는 규칙에 따라, 제외한 기록의 호출은 그 task의 `task_key`로 기록에 적힌 결과·모델·effort·지침·요청 SHA-256·도구 호출 수와 digest 그대로 `coverage.review_calls`에 오르고, 직접 읽기 수, `code_review.request_bytes`, 장부의 호출 수와 `request_bytes_sent`에 든다. 계약 대조 task가 이미 그렇게 해 왔고 이를 모든 검토 task로 넓힌다. 내용(후보·판정·근거·노출 파일 목록)은 이전처럼 쓰지 않고 한계와 모름(null)인 `llm_exposed_files`도 그대로다. 호출 결과는 고치지 않는다. 워커가 받아들인 응답(`accepted`)이었다면 그대로 보이고, 그 task가 제외되었다는 사실은 한계가 말한다. 새 필드는 없다.
8. **생성기 버전.** 같은 입력이 다른 보고서가 되므로(`internal/report/types.go`의 규칙) 생성기를 30으로 올렸다. 읽을 때의 검증은 바뀌지 않아 저장된 리비전은 그대로 읽힌다. 생성기 29의 예시 세 개(`testdata/builder29`)는 Markdown·HTML(두 상세 수준)과 코드 포함·미포함 JSON이 이전과 바이트 단위로 같음을 시험이 확인한다. 이 경우가 없는 입력의 보고서는 버전·digest 말고는 같다.

[검토](REVIEW.md#인용과-기록) · [보고서](REPORT.md#ai-검토-상태) · [시험](TESTING.md)
**A103 — 쓰인 봉인 분할도 `spent`로 옮기고, 새 사례를 봉인하기 전에는 holdout 분할이 비어 있다.** (기록 2026-12-03) REQ-027, NFR-010과 TC-283·318에 대해 다음을 확정한다. A66의 4(봉인 digest)와 6(구성 검사)을 바꾼다. 제품 동작은 바뀌지 않는다. 평가 자료와 도구만 바뀐다.

1. **이동.** A101의 비교에 쓴 `holdout` 분할 18개를 A66과 같이 `spent`로 옮겼다. 사례 파일에서는 `split` 값만 바꿨고 ID·내용·라벨은 그대로다. 이름을 바꾸지 않은 이유는 A66 2와 같다(ID는 의미를 유지하고, 새 사례는 언어마다 이어지는 번호를 쓴다).
2. **소진된 봉인의 기록.** `spent`에 두 봉인의 사례가 섞이므로 분할 전체를 봉인 당시의 이름으로 계산해도 어느 봉인도 다시 나오지 않는다. 어느 사례가 어느 봉인에 쓰였는지를 `corpus.py`의 `SPENT_SEALS`(봉인 digest → 사례 ID)에 두고, `digest --split spent --seal D --as-split holdout`이 봉인 D의 사례만 계산한다. 분할 전체에 `--as-split`만 주면 거부한다. `validate`는 `spent`의 모든 사례가 정확히 한 봉인에 속하고 기록한 사례가 모두 `spent`에 있으며 각 봉인의 사례가 그 digest를 다시 내는지 확인한다. 봉인 표에는 봉인마다 `spent` 이름의 같은 사례 digest와 `spent` 전체의 현재 digest를 함께 적어, 이전에 `--split spent`로 기록한 batch(아홉 사례 때의 `47b81621…`)도 어느 집합의 결과인지 찾을 수 있다. 사례 파일에 봉인 표시 필드를 더하는 안은 사례 digest가 바뀌어 봉인을 다시 낼 수 없으므로 택하지 않았다.
3. **빈 holdout.** 새 사례를 봉인할 때까지 `holdout`은 비어 있고 이는 유효한 상태다. `validate`는 holdout에 최소 수를 두지 않는 대신 사례가 하나라도 있으면 18개 구성 전체(`holdout_composition`, 18개 수 포함)를 요구하므로 앞으로 채울 분할의 검사는 약해지지 않는다. 사례가 없는 분할에는 digest가 없다. `digest`·`validate`·`verify`·`forbidden`에 빈 분할을 주면 실패하고, runner는 `--split holdout`을 사례가 없다며 시작하지 않는다(빈 집합을 실행·채점해 통과로 보이지 않게 한다).
4. **봉인 검사는 선언한 상태를 확인한다.** `scripts/bundle_checks/docs.py`의 `PROJECT_HOLDOUT_SEAL`·`PROJECT_HOLDOUT_BASELINE`이 `None`이면 holdout에 사례가 없어야 하고 평가 문서의 현재 holdout 행이 "없음"이어야 한다. 값이 있으면 이전과 같이 digest가 봉인과 같아야 하고 "없음" 행이 남아 있으면 실패한다. 봉인 없이 사례가 생기거나 봉인이 있는데 분할이 비면 어느 쪽이든 실패한다.
5. **표지와 등록부.** 옮긴 사례의 batch는 `spent` 분할의 batch로 `split_seal_spent` 표지를 받는다. A101의 비교 batch는 옮기기 전에 봉인 분할의 첫 실행으로 기록됐으므로 표지가 없고, 다시 채점할 때는 `--split spent`를 준다. 등록부는 corpus digest를 키로 하므로 새로 봉인하는 분할은 새 digest로 처음부터 시작한다.
6. **남은 일.** 다음 독립 비교 전에 선정 규칙을 먼저 고정하고 새 사례 18개로 holdout을 봉인한다([로드맵](ROADMAP.md#서비스-수준-개선)).

[평가](EVALUATION.md#보류-집합과-봉인) · [fixtures README](../fixtures/project-defects/README.md#분할의-상태) · [시험](TESTING.md)

**A121 — 봉인 짝 측정 뒤에도 검토 기본값은 지금 동작이고, 조사 분리·관점별 두 번째 결함 탐색·저장소 지도·지침 보충은 기본으로 꺼진 채 명시적으로 켜는 설정으로 남는다.** (기록 2026-12-05) REQ-052, REQ-026·027, NFR-010에 대해 다음을 확정한다. A118이 "그 측정이 다른 결론을 낼 때까지 그대로"라고 둔 기본값을 정한다. 제품 코드와 모델 요청은 바뀌지 않는다.

1. **결정.** 지금 동작(A)과 네 스위치를 함께 켠 구성(X)을 한 빌드(`2456cbad`, 검토 지침 2.14.0, OpenCode 1.19.6)와 `claude-sonnet-5-5`로, 2026-12-05에 봉인한 `holdout` 분할에서 사례마다 짝으로 한 번씩 실행해 맹검 판정했다(18사례 중 17사례. 하나는 사전에 정한 짝 시작 규칙으로 실행하지 않았다). 사전에 등록한 규칙의 네 조건 가운데 라벨 결함 발견의 엇갈린 사례(X만 : A만이 적어도 5 : 1)와 근거 없는 단언(A + 2 이하)이 성립하지 않았고, 정밀도와 비용·시간 조건은 성립했다. 규칙대로 X는 A보다 낫다고 보이지 않았고 기본값은 A로 남는다. 이는 같다거나 나쁘다는 판정이 아니며 경향으로 보고하지 않는다. 수치와 두 판독(재실행한 사례를 넣은 것과 뺀 것)은 [평가 결과의 "사전 규칙에 따른 결정"](EVALUATION-RESULTS.md#검토-비교-후보-네-스위치의-봉인-짝-측정)에 있다.
2. **스위치는 남긴다.** 네 스위치와 2.14.0의 보충 지침 파일은 그대로 두고 운영자가 켤 수 있다. 끄면 요청이 이 기능 전과 바이트까지 같다는 A118의 성질은 그대로다. 측정은 네 스위치를 함께 켠 결과이므로 어느 한 스위치를 따로 버리거나 기본으로 켤 근거가 없다. 로드맵에 있던 "채택하지 않은 장치의 지침 파일 삭제"는 하지 않는다. 지우면 켤 수 있는 설정이 지침 없이 남거나 설정까지 지워야 하는데, 이 측정은 그 어느 쪽의 근거도 주지 않는다.
3. **다시 볼 조건.** 새 사례로 새 분할을 봉인하고 사전에 등록한 규칙으로 짝 측정을 다시 해야 기본값을 바꾼다. 이번 봉인 분할은 쓴 것이라 18사례 모두 `spent`로 옮겼고(A103의 절차, 실행하지 않은 사례도 함께) 다시 독립 비교에 쓰지 않는다.
4. **측정 중의 사고.** 실행 중에 이 머신에서 따로 쓰던 OpenCode가 공유 실행 파일을 새 주 판으로 바꿔 그 뒤의 검토가 모델 요청 없이 끝났다. 해당 batch를 무효로 하고 시험한 판의 읽기 전용 사본과 batch마다의 판·해시 확인으로 재개했다. 경위와 두 덧붙임은 [평가 결과](EVALUATION-RESULTS.md#실행-중의-사고와-두-덧붙임)에 있다.

[평가 결과](EVALUATION-RESULTS.md#검토-비교-후보-네-스위치의-봉인-짝-측정) · [검토](REVIEW.md#조사-분리와-보충-후보) · [평가](EVALUATION.md#보류-집합과-봉인)

**A122 — OpenCode 설정 파일의 1.x·2.x 두 형식을 같은 내부 연결로 읽고, 연결 항목만 가져오며, 등록된 모델은 이름만 목록으로 보인다.** (기록 2026-12-07) REQ-026에 대해 다음을 확정한다. 기존 경로(CODEYE 키 파일, `auth.json`, relay, 1.x 형식 설정)의 요청·argv·환경은 바뀌지 않는다.

1. **한 연결, 한 출력.** `provider`(1.x)와 `providers`(2.x)를 `ModelProvider`의 `NativeModel` 하나로 읽고 관리 설정은 `managedOpenCodeEnv` 한 경로로 만든다. 읽는 것은 패키지, 주소, 키, 머리글, 타임아웃, 모델 ID·이름·`limit`, 호환 설정(`compatibility`)뿐이다. `mcp`, `lsp`, 플러그인, 에이전트, 명령, 권한, `capabilities.tools`는 읽지 않는다. 도구는 항상 끈다.
2. **형식마다 받을 수 있는 것을 따진다.** 2.x 실행 파일은 호환 설정을 모두 받는다. 1.x 실행 파일은 요청을 바꾸지 않는 `reasoningField`, `max_tokens`인 `maxTokensField`, `options.includeUsage`로 옮길 수 있는 `streamUsage`만 받고, 다른 설정은 요청이 달라지므로 호출하지 않는다(`model_compatibility_unsupported`). 실행 파일 버전은 `--version`을 부른 뒤에 알므로 이 판정은 그 뒤에 한다. 호환 설정은 `@ai-sdk/openai-compatible` 패키지에서만 받는다.
3. **모델 이름, 한 언어.** 모델 부분에만 한 칸 공백을 허용한다(이어진 공백, 앞뒤 공백, 탭, ASCII 밖 공백은 받지 않는다). `:`, `@`, `+`, 둘째 `/`는 이전부터 받는다. `#`은 2.x의 변형 구분자라 받지 않는다. `공급자/모델` 전체는 160자까지다. 정의는 `internal/modelid` 하나이고, 관리형 프로필(`executor.ValidOpenCodeModel`), 호출 기록의 검증(`record.ValidModelIdentity`), 보고서·기록 스키마의 `model` 길이(160)가 같은 말을 쓴다. 기록 검증이 영숫자와 `._-`만 받던 때에는 공백이 있는 모델의 모든 호출이 기록에서 거부되어 검토가 끝나지 못했다. 호출 기록이 거절할 이름은 설정할 때도 거절한다. 인증정보처럼 생긴 이름(예: `sk-` 단어 뒤에 12자 이상이 이어지는 이름, `ghp_` 같은 접두사)은 기록에 남기지 않으므로 같은 규칙으로 막는다. 설정, 연결 확인, 역할 모델, 호출 기록이 한 규칙을 쓴다. 형식 오류와 인증정보 모양은 `model_name_invalid`로 `model_not_configured`와 구분한다. 기록이 자체 검증을 통과하지 못해 남지 않으면 `review_record_invalid`이고, 파일을 쓰지 못한 `review_record_failed`와 구분한다. 1.x 형식 파일의 기본 `model`이 `p/m#변형`이면 변형을 버리고 `p/m`으로 읽는다(이전에는 형식 오류로 거절했다).
4. **목록은 이름만, 한 번 읽고, 한도가 있다.** `GET /admin/opencode`의 `models`는 ID, 표시 이름, 공급자 표시 이름, 기본 여부만 싣는다. 출처는 선택한 설정 파일, 없으면 서비스 계정의 기본 OpenCode 설정이다. 제공자는 한 번만 읽고 모델을 훑으며, 500개를 싣거나 5000개 항목(쓸 수 없는 항목 포함)을 살피면 멈추고 `models_truncated`로 알린다. 설정 화면의 요약(`GET /setup`)은 목록을 읽지 않는다. 표시 이름은 제어·서식(Cf)·줄 구분 문자를 버리고 128자까지다. 기본 설정 파일은 모델 기본값과 목록이 같은 선택(`opencode.json`, 없으면 `opencode.jsonc`)과 같은 읽기(JSONC, BOM)를 쓰고, 있는데 읽지 못하면 다른 파일로 넘어가지 않고 파일 이름만 밝힌다. 홈 밖의 기본 설정은 파일 이름만 돌려준다.
5. **한계.** 2.x 항목의 `canonical`, `body`, `tls`·전송 설정, 모델 `settings`는 옮기지 못해 그 항목은 고를 수 없다. provider ID가 `openai`이면 2.4.5가 출력 상한을 지우므로 설정만으로 상한을 보낼 수 없다.
6. **지역 발견 provider ID.** 2.4.5는 provider ID가 `ollama`·`lmstudio`·`vllm`이면 선택한 provider 자신의 주소로 생존 확인 요청(`/api/tags`, `/api/v1/models`, `/health`)을 더 보낸다. 두 형식 모두에서 시험은 선택한 provider의 기본 포트가 시험이 도는 곳에서 비어 있을 때만 그 포트를 지켜보고(쓰이는 포트는 그 부분을 건너뛴다) 호출 프로세스에서 온 연결이 관찰되지 않았으며 호출은 끝났다(`TestLiveSelectedLocalDiscoveryProvider`). 연결의 주체는 받은 뒤 `/proc`을 훑어 알아내므로 곧바로 열고 닫는 연결은 놓칠 수 있다. 연결이 0이라는 증명이 아니라 최선의 관찰 근거다. 다른 세 ID에는 발견을 끄는 블록을 그대로 둔다.
7. **실모델 확인과 그 한계.** 2026-12-07에 자체 서빙 OpenAI 호환 모델(공개 가중치 계열) 하나로, 2.x 형식 설정 파일(MCP 서버 항목 다섯과 LSP 설정이 함께 있는 파일)의 공백이 있는 등록 모델을 설정 파일과 모델 이름으로 골라 relay 없이 확인했다. 연결 확인은 2.4.5와 1.19.6에서 통과했고, 호출 동안 프로세스 트리에 MCP 서버가 없고 요청의 도구 수가 0이었다. 2.4.5의 합성 회귀 집합 호출 63회 중 46회가 수락됐고 선언한 역할별 출력 상한(8192, 12288)이 `max_tokens`로 요청에 실렸다. 이 실행이 공백 이름의 호출 기록 거부를 찾아 3번의 `internal/modelid`로 고쳤다. 기능 확인이며 품질 근거가 아니다. 모델 하나, 하루이고 직접 읽기 호출과 Windows·macOS는 확인하지 않았다([평가 결과](EVALUATION-RESULTS.md#자체-서빙-모델로-한-opencode-2x-기능-확인2026-12-07)).

[검토](REVIEW.md#설정-파일의-등록-모델) · [API](API.md)

## 보고서

**A55 — 실행 결과와 코드 검토를 같은 테스트 줄에서 연결한다.** REQ-009/010/011/012/013/014/027, TC-278~280.

- 워커는 실행·시도·스냅샷·작업·출력에 연결된 구조화 결과만 후속 검증에 전달한다. 모델이 읽는 값은 인용한 테스트 줄과 해당 케이스의 상태다.
- 보고서 생성기는 같은 실행의 두 출력과 결과 산출물의 참조를 대조한다. 전체 집계와 일부 케이스의 표시를 구별하고, 코드 미포함 내보내기에서는 케이스 이름을 생략한다.
- 프로젝트 전체의 테스트 통과로 개별 기능의 문서 일치나 모델 후보의 재현을 확정할 수 없다. 인용 범위에 연결되지 않은 결과는 실행기 표에서 확인한다.


**A34 — 분석 종류별 절.** (기록 2026-11-19) REQ-012/013/031, NFR-005/006과 TC-130~134에 대해 보고서를 분석 종류마다 한 절(종합, 환경, 문서, 정적 분석, 구조·중복, 비밀정보, AI 코드 검토, 분석 공백)로 읽게 하고, 절은 기존 필드를 바꾸지 않는 선택 최상위 블록으로 더한다.

- 근거:
  - 블록은 관찰과 발견을 ID로만 가리킨다. 기존 필드의 모양·값, `ComputeSummary`, 판정 규칙(`DecideVerdict`)이 그대로라 판정·비교·평가·외부 소비자가 읽는 경로가 바뀌지 않는다. 절은 판정이 정해진 뒤 만들어지며 어떤 한계·상태·판정도 절에 의존하지 않는다.
  - 절은 builder 5부터 있고 검증이 builder 버전과 절의 유무를 함께 확인한다. 게시된 리비전은 다시 빌드하지 않으며, 절이 없는 리비전은 세 형식과 웹이 이전 평면 배치로 보여 준다.
  - 관찰은 정적 분석·지표·비밀정보 중 한 곳에, 발견은 정적 분석·코드 분석 중 한 곳에 한 번만 들어가고, 절의 수는 `summary`와 같은 함수로 계산한다. 분류는 분석기 envelope의 `analyzer.purpose`가 정한다.
  - 절의 단계 상태는 진행 화면의 어휘를 쓰고 단계 기록이 없는 task가 있으면 `not_recorded`다. 모델 문장은 단계 연결 검사를 통과한 수락 기록에서만 오고, 절 근거 목록의 ID만 인용하며, "모델 해석"으로 표시한다. 상태·수의 원천이 아니다.
  - "이전 실행과 비교"는 요청 시점의 다른 리비전과 현재 판정에 따라 달라지므로 불변 문서에 넣으면 리비전 본문이 시점에 묶인다. 웹 화면만 종합 아래에 보여 준다.
- 대안:
  - 기존 필드를 절 아래로 옮긴다: 비교·판정·평가·외부 소비자가 읽는 경로를 모두 바꾸므로 버렸다.
  - 분석기 ID 목록을 보고서 builder에 하드코딩한다: 새 분석기마다 builder를 고쳐야 해서 `analyzer.purpose`로 바꿨다.
- 한계: 종합 첫머리의 문장 선택(수락된 검토 결과에서 핵심 문장을 고르고 같은 동작의 코드 근거가 있으면 확인된 동작과 남은 조건을 함께 보이는 방식)은 이후 A100이 저장 모델로 바꿨다. 이 점이 현재 코드와 일치하는지는 이 정리에서 확인하지 않았다.
- 자세한 동작: [분석 종류별 절](REPORT.md#분석-종류별-절) · [TC-354](TESTING.md)(공백 `subject`·`detail`을 공개 스키마와 대조)


**A72 — 사유·한계·단위 코드의 한국어 문구는 하나의 목록을 Go 렌더러와 웹이 함께 읽는다.** (기록 2026-11-26) REQ-012/013, NFR-006과 TC-329, TC-330에 대해 코드 문구를 [`code_labels_ko.json`](../internal/report/reportui/code_labels_ko.json) 한 파일에 두고 Go가 `go:embed`로, 웹이 import로 읽는다. 코드 하나에 문구 하나이며 builder 버전은 올리지 않는다.

- 근거:
  - 문구가 Go의 `Codes`와 `model_reason.*`, 웹의 단계 화면·보고서·모델 역할 사유 다섯 곳에 흩어져 서로 어긋났고, 분석기 사유가 Go 렌더러(Markdown·HTML)에 코드로만 나오거나 도구 행의 한계·단위 수가 문구 없이(`key=n`) 나왔다. `rule_descriptions_ko.json`·`overview_glossary.json`이 이미 같은 방식이고, 다국어는 같은 모양의 파일 하나를 더하면 된다.
  - 겹친 코드는 단계 화면 문구, 웹 보고서, Go 문구 순으로 따랐고 Go 문구에만 있던 정보는 합쳤다. 단계 화면의 안내 문구는 내보내기에 맞지 않아 웹 전용 힌트 맵(`web/src/locales/ko.ts`의 `stages.reasonHints`)으로 옮겼다. 웹은 문구 뒤에 " — 힌트"를 붙이고 Go 내보내기는 붙이지 않는다.
  - 저장 본문은 같고 Markdown·HTML은 요청 시점에 저장본에서 렌더링하므로 게시된 리비전에도 새 문구가 적용된다. 그래서 builder를 올리지 않는다.
- 대안: Go와 웹에 맵을 따로 두고 어긋남을 잡는 시험을 둔다. 같은 코드를 두 번 쓰고 말투 차이마다 시험을 고쳐야 해서 택하지 않았다.
- 한계:
  - 빠짐을 막는 시험은 부분으로 만든 코드, 보조 함수가 돌려주는 리터럴, 변수를 거친 값을 보지 못한다. 저장된 예시의 코드 점검으로 메운다.
  - 문구가 없는 코드는 그대로 코드로 보인다.
  - Go 패키지 그래프 한계와 검토 장부 줄 사유는 목록 밖의 별도 맵을 쓴다.
  - 평면 배치(builder 4 이하)의 출력은 바이트가 달라져 골든(`testdata/report-go-vet.*`)과 예시 Markdown을 다시 만들었다.
- 자세한 동작: [한계 코드](REPORT.md#한계-코드)(목록의 이름공간 `reasons`·`model_reasons`·`units`·`upstream`, 문구 규칙, 빠짐을 막는 시험)


**A87 — 발견 카드의 판정·링크·수정 요청문은 기존 판정 API와 보고서 JSON만으로 웹에서 만든다(수정 요청문은 A94가 서버로 옮김).** (기록 2026-12-02) REQ-029/036/038, NFR-005와 TC-435, TC-436에 대해 발견 카드의 판정과 링크는 새 API 없이 기존 판정 API(`POST /projects/{id}/finding-reviews`)·비교 응답·보고서 JSON만으로 웹에서 처리한다. 수정 요청문은 A94가 서버의 builder로 옮겼다.

- 근거:
  - 판정 사유는 감사 기록이라 API가 필수로 받는다. 카드에서는 사유를 선택으로 두고, 비우면 고른 판정과 사유가 없다는 사실만 적은 고정 문장을 보낸다.
  - 판정 뒤 웹은 비교를 다시 읽을 뿐 보고서의 수·상태를 다시 계산하지 않는다. 카드는 게시 시점 판정과 현재 판정을 따로 적는다.
  - 링크는 run과 발견 ID(`#/projects/{id}/runs/{run}/findings/{발견 ID}`)이고 서버 경로를 늘리지 않는다. 화면이 그 run의 최신 리비전을 읽으므로 리비전은 넣지 않는다.
- 대안: API에서 사유를 선택으로 바꾼다. 이미 남은 감사 행의 뜻(사람이 쓴 이유)을 흐리고 비교·내보내기·검증을 함께 고쳐야 해서 택하지 않았다.
- 한계: 판정으로 발견이 다른 목록으로 옮겨 가는 배치는 현재 판정을 따르고, 보고서 집계는 게시 시점 값으로 남는다.
- 자세한 동작: [발견 카드의 동작](REPORT.md#발견-카드의-동작) · [발견 API](API.md#발견의-수정-요청문과-github-이슈)


**A93 — 원문 없는 인용과 발견 문장의 내부 식별자.** (기록 2026-12-03) REQ-011/012/013, NFR-007과 TC-452~456에 대해 발췌 묶음은 보고서 발견이 보이는 인용부터 담고, 원문이 없는 인용은 이유를 보고서에 적으며, 발견 문장의 내부 ID는 보고서를 만들 때 읽을 수 있는 글로 바꾼다. 모델 요청, 응답 검사, 검토 기록 형식은 바꾸지 않는다.

- 근거:
  - 인용이 많은 전체 조사·검증 기록에서 뒤쪽 후보의 인용이 창을 받지 못해, `supported` 발견의 근거가 원문 없이 위치만 보였다. 검토 기록은 설계대로 원문을 저장하지 않으므로 워커의 발췌 묶음 순서를 고쳤다. 발견 인용을 먼저 담되 뒤 종류에 바이트 바닥을 남기고 쓰지 않은 바닥은 넘긴다.
  - 판정은 검증 기록의 구조화된 값이고 원문이 보고서에 없다는 것은 표시의 한계다. 그래서 판정을 낮추거나 발견을 숨기는 대신 근거마다 이유와 보고서 한계로 드러낸다.
  - 후보 ID와 근거 ID를 보고서 생성 때 바꾸면 이미 저장된 기록에도 적용되고 모델 요청이 늘지 않는다. 지시문은 고치지 않고 결과에서 배운 실패는 플랫폼 검사로 고친다.
- 대안:
  - 검토 기록에 원문을 넣는다: 기록이 원문을 갖지 않는다는 노출 기록 규칙을 깨고 기록 크기 상한과 검사를 함께 바꿔야 해서 버렸다.
  - 바이트를 비율로 나눈다: 발견 인용이 적은 실행에서 바이트가 논다. 바닥과 이월을 택했다.
  - 응답 검사에서 ID가 든 문장을 거절하고 형식 복구를 요청한다: 모델 요청이 늘어 요청 경로와 비용이 바뀌고 이미 저장된 기록에는 듣지 않는다.
- 한계: 분석한 코드의 식별자가 우연히 이 보고서의 후보 ID와 같으면 함께 바뀐다. 백틱 코드 안은 바꾸지 않는다.
- 자세한 동작: [근거 발췌](REPORT.md#근거-발췌와-문서-대조)(담는 순서, 판과 관리 서버, 이유 코드) · [발견 문장의 내부 식별자](REPORT.md#발견-문장의-내부-식별자) · [시험](TESTING.md)


**A94 — SARIF 내보내기와 발견의 GitHub 이슈.** (기록 2026-12-03) REQ-028/038/039, NFR-006과 TC-460~465에 대해 다음을 확정한다.

1. **SARIF는 네 번째 내보내기 형식이다.** `GET /runs/{id}/report?format=sarif`는 JSON·Markdown·HTML과 같은 권한, 같은 감사 행(`report.exported`, 형식 `sarif`), 같은 코드 포함 projection을 쓰고 웹 내보내기 링크와 `codeye run report --format sarif`가 같은 경로다. SARIF는 보고서 projection에서만 만든다. 그래서 코드 미포함 SARIF에는 발췌·서술·식별 digest가 없고, 보고서에 없는 값은 SARIF에도 없다.
2. **모양.** 실행 하나(driver `CODEYE`)에 규칙을 driver에 둔다. 규칙 ID는 도구 진단이면 분석기와 그 규칙 ID(`<분석기>/<규칙>`, 규칙을 모르면 `codeye.tool/<범주>`), AI 코드 검토 후보이면 검토 범주(`codeye.review/<범주>`)로 이름공간을 나눠 실행이 바뀌어도 같다. 위치는 `uriBaseId: SRCROOT` 기준 상대 경로(percent-encoding)와 줄 범위이고, 줄 범위가 없으면 `region`을 두지 않는다. 근거의 다른 위치는 `relatedLocations`다. 결과 `properties`는 출처 구분(`tool_diagnostic`·`ai_code_review`), 검증 상태, 게시 시점의 사람 판정을 따로 싣는다. 모델의 확신은 싣지 않는다.
3. **level과 kind.** 심각도 `critical`·`high`는 `error`, `medium`은 `warning`, `low`·`info`는 `note`다. 반증된 후보(`refuted`)는 지우지 않고 `kind: pass`로 둔다. 검토 결과로서 남아야 하고 같은 식별의 다음 실행과 이어져야 해서다. 아직 검증하지 않았거나 보류한 AI 후보는 `kind: review`, 그 밖은 `fail`이다. `fail`이 아니면 `level: none`이다. 경고 수를 늘리지 않으면서 후보를 숨기지도 않으려는 것이다.
4. **사람 판정과 suppressions.** 게시 시점에 판정으로 숨긴 발견(`false_positive`, `accepted_risk`, `fixed_by_user`, `suppressed`)만 `suppressions`(`kind: external`, 상태 `accepted`, 사유 `codeye disposition: <판정>`)를 갖는다. 모델의 반증은 suppression이 아니라 `kind: pass`다. 보고서의 숨김 규칙과 같다. 게시 뒤 바뀐 판정은 그 리비전의 SARIF를 바꾸지 않는다.
5. **식별.** `partialFingerprints`의 `codeyeFindingFingerprint/v1`은 보고서가 fp2 식별을 내보내는 코드 포함 projection에만 싣는다. 식별 digest는 열쇠 없는 digest라 짐작한 코드를 확인하는 데 쓸 수 있어 코드 미포함에서는 보고서처럼 뺀다. GitHub code scanning이 쓰는 `primaryLocationLineHash`는 만들지 않는다. CODEYE가 줄 내용의 hash를 계산하지 않기 때문이고, 그래서 업로드한 결과를 실행 사이에 잇는 것은 GitHub의 자체 계산에 맡긴다.
6. **실행하지 않은 분석.** 실패·미지원·건너뛴 분석기 작업, 실행하지 않은 도구, 건너뛰거나 실패한 AI 코드 검토는 `invocations[0].toolExecutionNotifications`의 알림(서술자는 driver `notifications`)이 되고, 보고서 상태가 `completed`가 아니면 `executionSuccessful: false`다. 성공으로 바꾸지 않는다.
7. **검증.** OASIS의 SARIF 2.1.0 schema(errata01)를 바꾸지 않고 `schemas/third_party/`에 들여오고 OASIS 저작권 고지와 digest를 함께 둔다. 예시 두 개를 그 schema와 schema가 못 보는 규칙(규칙 색인, kind와 level, 코드 미포함의 식별)으로 검사한다. GitHub code scanning이 `kind`·`suppressions`를 어떻게 받는지는 공식 문서에 없어 확인하지 않았고, 위치 없는 결과는 GitHub가 보이지 않는다는 것을 [SARIF 내보내기](REPORT.md#sarif-내보내기)에 한계로 적었다.
8. **수정 요청문과 이슈 본문은 서버의 builder 하나다.** A87의 웹 함수를 Go(`report.BuildFixRequest`)로 옮겼다. 복사하는 글과 GitHub 이슈 본문이 같은 함수에서 나와야 어긋나지 않고, 이슈 본문은 서버가 만들어야 브라우저가 보낸 글이 GitHub로 나가지 않는다. 웹은 `GET …/fix-request`의 글을 처음 복사하거나 미리 볼 때 읽는다. 카드를 열 때 미리 읽는 안은 긴 보고서에서 요청이 많고 검색·열기가 서버에 묻지 않는다는 화면 규칙을 깨서 버렸다. 응답을 기다리는 사이 브라우저가 복사를 거절하면 미리 보기를 펼친다. 판정과 한계 이름표가 Go 보고서의 이름표가 되어 웹의 이전 글과 몇 낱말이 다르다.
9. **이슈는 플랫폼 계정으로, 기본 코드 미포함으로 만든다.** 사용자 토큰을 묻지 않는다. 기본 본문은 코드 미포함 projection이고, 사용자가 미리 보기에서 "코드 발췌와 서술 포함"을 켜야 발췌와 서술이 실린다. 이슈는 그 저장소를 볼 수 있는 사람 모두에게 보이고 내보내기의 기본도 코드 미포함이라서다. 꺼진 본문도 쓸모 있게 제목, 위치와 분석 커밋의 위치 링크, 심각도, 검증 상태, 발견 링크를 둔다. 위치 링크가 보이는 것은 이미 그 저장소를 읽을 수 있는 사람에게 그 저장소의 줄이다. CODEYE 프로젝트 이름은 어떤 이슈에도 넣지 않는다. 저장소가 프로젝트를 이미 가리키고, 서비스 안의 이름표를 공개 이슈로 내보낼 필요가 없어서다. 이슈를 만들 수 있는 사람은 실행을 만들 수 있는 사람(소유자·manager·runner)과 같다. viewer는 이슈를 볼 수만 있다. 로컬·NFS 폴더와 GitHub API가 없는 호스트의 프로젝트에는 단추 대신 이유를 보인다. GHES는 같은 경로와 계약이다.
10. **한 발견 식별에 이슈 하나.** `finding_issues`의 (프로젝트, fp2) 행이 이슈 연결이고 다른 실행의 같은 식별 발견에서도 "이슈 #N"을 보인다. 요청은 행을 3분 동안 잡고 GitHub 호출은 트랜잭션 밖에서 하며, 만든 이슈와 감사 행을 한 트랜잭션에 쓴다. `Idempotency-Key`는 필수이지만 중복을 막는 것은 행이다. 결과를 모르는 시도 뒤의 재시도는 본문 끝 표지(행의 임의 ID, fingerprint 아님)를 플랫폼 계정이 그 저장소에 만든 최근 이슈 목록(`creator`, 300개, PR과 다른 작성자 제외)에서 찾는다. 검색 API는 색인이 늦어 쓰지 않는다. 300개보다 오래된 이슈는 찾지 못하는 것이 남은 한계다. 이어받은 행은 앞선 시도가 보낸 실행·리비전·발견·저장소·코드 포함 여부·사람을 그대로 두고 그 저장소에서 표지를 찾는다. 찾으면 그 값으로 기록·감사하므로 재시도에서 코드 포함을 바꿔도 기록은 GitHub에 실제로 있는 이슈를 말한다. 못 찾으면 그때 행을 새 요청의 값으로 바꾸고 만든다. 다른 선택으로 다시 보낸 요청을 409로 거절하는 안은 사용자가 앞선 선택을 기억해야 하고, 다른 실행에서는 같은 요청을 다시 만들 수 없어 막힐 수 있어서 택하지 않았다. 만들기를 보낸 뒤 결과를 모르면 행을 45초(`Settle`) 더 잡아 둔다. 시간 초과 직후 GitHub가 아직 저장 중이면 바로 한 표지 검색이 놓쳐 두 번째 이슈를 만들 수 있어서다. 그동안의 요청은 409 `ISSUE_IN_PROGRESS`다. 행은 이 행의 어떤 시도도 이슈를 만들었을 수 없을 때만 지운다. 이어받은 행은 지우지 않고, GitHub에 보내기 전의 일시 실패(연결, rate limit, 플랫폼 계정 이름 읽기)도 행을 남긴다. GitHub가 분명히 거절하면 이유(`issue_write_forbidden`, `issues_disabled`, `repository_archived`, `repository_not_found`, `repository_moved`, `issue_rejected`, `github_unauthorized`)를 다시 시도할 수 없는 422로, rate limit은 503, 그 밖(응답 없음, 5xx, 읽을 수 없는 응답)은 502로 답한다. redirect는 따라가지 않으므로 이름이 바뀐 저장소의 3xx는 `repository_moved`, 그 밖의 4xx(검증 실패, 크기)는 `issue_rejected`다. 이슈를 GitHub에서 지우거나 닫아도 연결은 남는다.
11. **GitHub에 나가는 글.** 저장 글은 분석한 저장소와 모델에서 오므로 GitHub에서 아무도 부르지 못하고, 다른 이슈·커밋을 참조하지 못하고, 링크·이미지·HTML·주석·표·강조가 되지 못해야 한다. 이스케이프만으로는 막지 못하는 것(멘션, `#12`·`owner/repo#12`·`GH-12` 참조, 커밋 SHA, URL 자동 링크는 Markdown을 해석한 뒤의 글자에서 생긴다)은 `@`·`#` 뒤, `GH-` 번호 앞, URL scheme·`www` 뒤, 16진수 7자 이상 연속의 6자마다 U+2060을 넣어 끊는다. 단어 경계에 기대지 않는다(`_`와 숫자는 단어 글자라 `x_https://`가 빠진다). 그다음 ASCII의 GitHub Markdown 특수 문자를 모두 역슬래시로 이스케이프한다. 수식은 이스케이프로 막히지 않아(GitHub는 `\$`, `&#36;`, `$` 뒤의 U+2060에도 수식을 그린다) 모든 `$` 앞에 U+2060을 넣는다. 제목도 같다. CODEYE가 붙이는 식별자는 끊지 않고 code span에 넣는다. 끊으면 복사한 커밋 SHA가 망가지고, code span 안은 GitHub가 연결하지 않는다. 위치 링크의 경로는 unreserved 밖의 모든 바이트를 percent-encoding한다. 고른 문자만 이스케이프하는 안은 빠진 문자가 곧 우회 경로가 되어 버렸다. 저장 발췌는 이스케이프하지 않고 가장 긴 백틱 연속보다 긴 fence 안에 둔다. 링크는 CODEYE가 만든 분석 커밋의 위치와 발견 링크만 쓴다. 한계 코드의 세부 값처럼 이름표에 붙는 저장 글도 같은 규칙을 거친다(이름표와 따로). 제목은 Markdown이 아니라 참조만 해석되므로 같은 끊기와 백틱 바꾸기만 하고 200자에서 자른다. 본문은 60,000바이트에서 자르고 잘린 코드 블록을 닫는다. 복사하는 글에는 이 규칙을 쓰지 않는다. 붙여 넣는 곳이 GitHub가 아닐 수 있고 원문을 바꾸면 코딩 도우미가 읽는 글이 달라져서다. 규칙은 적대 문자열 표 시험이 필드 종류마다 확인한다. GitHub의 Markdown 렌더링 API(gfm, 저장소 문맥)로 2026-12-03에 확인: 적대적 입력 표의 모든 항목이 링크·이미지·멘션·이슈/커밋 참조·수식 없이 표시된다. 실제로 만든 이슈의 알림·교차 참조, GHES, code scanning은 확인하지 않았다.

[SARIF 내보내기](REPORT.md#sarif-내보내기) · [발견 카드의 동작](REPORT.md#발견-카드의-동작) · [발견에서 이슈 만들기](GITHUB.md#발견에서-이슈-만들기) · [API](API.md#발견의-수정-요청문과-github-이슈)

**A95 — 프로젝트 추세는 저장 테이블 없이 행과 불변 리비전에서 읽고, 게시 시점 수를 보이며, 일부 완료한 보고서도 비교해 양쪽이 모두 살펴본 항목만 세고 세지 않은 수를 함께 보인다.** (기록 2026-12-03) REQ-040, NFR-005/006과 TC-470~473에 대해 다음을 확정한다.

1. **어디서 계산하나.** `GET /projects/{id}/trend`가 요청마다 만든다. 창(최근 run, 최신 리비전, 기본 기준)은 행만 읽는 한 문장이고, 기본 기준은 비교와 같은 SQL 한 벌(`defaultBaselineSQL`)이다. 리비전의 집계와 쌍의 비교 수는 불변 본문의 함수이므로 서버 프로세스 안에 run·리비전을 열쇠로 보관하고 무효화하지 않는다. 새 게시는 새 열쇠이고 판정은 게시 시점 값을 바꾸지 않는다. 처음 요청이 읽는 본문은 최대 2×`limit`(최대 50)개이고 하나씩 읽어 얻은 값을 곧바로 보관한다. 요청 전체의 제한시간(20초, 서버의 쓰기 제한 30초 안에 답이 나가도록)에 닿으면 그때까지 계산한 점을 돌려주고 나머지 점은 `not_computed_yet`, 응답은 `partial: true`다. 보관한 값으로 다음 요청이 이어 가므로 화면은 "일부만 계산됐습니다 · 다시 불러오기"를 보인다. 아무것도 없이 503으로 답하면 큰 프로젝트의 첫 화면이 매번 같은 곳에서 끊기므로 택하지 않았다. 보관은 항목 수(8192)로 제한하고 가장 오래된 것부터 고리 순서로 잊는다. 게시 때 추세 행을 저장하는 안은 이미 게시된 리비전을 채울 migration·backfill이 필요하고, 비교가 파생 테이블을 두지 않는 이유(원천과 어긋날 위험, [run 비교](REPORT.md#run-비교))가 같게 적용되어 택하지 않았다. 보관은 프로세스마다이고 재시작하면 비운다. controller가 여럿이어도 같은 값을 다시 계산할 뿐이다.
2. **게시 시점 수.** 조치 항목은 리비전에 고정된 판정으로 센 값(비교 응답의 `summary.at_publication`)이다. 지난 실행의 점이 오늘의 판정으로 바뀌면 추세가 스스로를 고쳐 쓰므로 택하지 않았다. 현재 판정으로 센 값은 실행 화면의 비교에 그대로 있다. 새로 생긴 것·해결된 것은 판정과 무관하지만 기본 기준에 따라 달라진다. 기본 기준은 요청할 때 다시 고르므로, 먼저 요청한 실행이 나중에 게시되거나 기준 실행의 보고서가 정리되면 그 점의 기준과 수가 바뀔 수 있다. 화면 소개 문장은 이것을 짧게 말한다.
3. **센 것은 비교의 수 그대로다.** 해결된 것은 `resolved_observed`만이고, `absent_unverified`는 따로 보이며 더하지 않는다. 새로 생긴 것(`change.new`)은 이유가 없는 `new`만이고, 기준이 같은 조건으로 볼 수 없던 것(이유가 있는 `new`)은 `change.new_left_out`으로 따로 준다. 둘의 합은 비교의 `counts.new`다. 수는 fingerprint(entry) 단위다.
4. **비교하는 쌍.** run과 그 기본 기준이 둘 다 게시된 보고서(`completed`·`partial`)이고 둘 다 fp2이면 센다. 실패·취소·보고서 없음·기준 없음·fp2 이전은 처음 맞는 이유 하나를 싣고 수를 싣지 않는다(`history.TrendReason` 한 함수). 실패·취소 보고서는 집계도 싣지 않는다(0건으로 읽히지 않게). 한쪽이 `partial`이면 이유가 없는 `new`와 `resolved_observed`만 세고, 그 쪽이 일부 완료라는 것과 세지 않은 수(기준이 볼 수 없던 새 항목 `new_left_out`, 사라졌지만 해결을 확인하지 못한 `absent_unverified`)를 숫자 옆·점의 이름·표에 적는다. `partial` 보고서의 조치 항목은 "일부 완료" 표시와 함께 보인다.
   - 근거: 실제 보고서는 `partial`이 흔하다(예시 보고서 둘 다 정적 분석 작업 하나의 실패나 미지원 언어로, 하네스와 AI 검토를 하지 않은 설치는 모든 보고서가 `partial`이다). 둘 다 `completed`일 때만 세면 많은 점이 수 없이 이유만 보여 추세가 쓸모를 잃는다. 비교의 항목별 이유가 이미 "기준이 같은 조건으로 보지 못한 곳의 새 항목"과 "다시 확인하지 못한 사라짐"을 구분하므로, 이유가 없는 항목만 세면 일부만 분석한 쪽의 공백이 새로 생긴 것이나 해결된 것으로 섞이지 않는다. 사용을 막기보다 한계를 함께 적는 기본값을 택했다.
   - 대안: 둘 다 `completed`일 때만 센다. 수는 더 보수적이지만 흔한 `partial` 실행의 추세가 비어 택하지 않았다.
5. **점과 화면.** 점은 실행 기록과 같은 run 전체다. pull request run과 경로 범위 run도 점이고, 그래프의 선은 각 run을 그 기준 run과만 이어 조건이 다른 run끼리 잇지 않는다. 추세는 첫 화면이 아닌 별도 탭이고 탭을 열 때 코드를 읽는다. 차트 라이브러리를 더하지 않고 SVG와 공유 색 토큰으로 그린다. 모양(●·△·✕), 방향과 부호(+N 위, −N 아래)가 뜻을 나르고 색은 되풀이할 뿐이다. 같은 값의 표를 함께 두며, 점마다 키보드 링크가 모든 값과 세지 않은 것을 이름으로 말한다. 비교한 점은 그 실행 화면을 "이전 실행과 비교"에 초점을 두고 연다(`…/runs/{run}/compare/{기준}/comparison`). 실행마다 최소 32px 열을 주고 값 이름표(네 자리 수 포함)가 들어가도록 열을 넓히며(수는 줄여 쓰지 않는다), 열이 넓어지면 그래프가 자기 상자 안에서 가로로 움직여 페이지는 옆으로 밀리지 않는다.

6. **한 실행의 문제는 그 점의 것이다.** 많은 실행을 보이는 화면이므로, 보고서 하나를 읽지 못한다고 탭 전체가 실패하지 않는다. 본문이 검증에 실패하거나(로그는 남긴다), 창을 읽은 뒤 그 리비전이 삭제·보존 기한 정리로 사라졌거나, 그 run의 요청·프로젝트 리비전을 해석할 수 없으면 그 점은 `report_unreadable`(보고서 없이), 그 run을 기준으로 둔 점은 `baseline_unreadable`이다. 실패는 그 요청 안에서만 기억하고 보관하지 않으므로 고친 본문은 다음 요청에서 다시 읽는다. 프로젝트 전체의 404는 구성원 확인(창과 본문 읽기의 `requireProject`)에만 쓴다. 저장소는 이 경우를 `ErrTrendSideUnreadable`(not found 분류를 감싼다)로 구분해 돌려준다.
   - 대안: 비교 화면처럼 500 `REPORT_INVALID`로 답한다. 비교는 한 쌍만 보이므로 맞지만, 추세에서는 손상된 보고서 하나가 고칠 때까지 탭을 계속 비우므로 택하지 않았다.

[프로젝트 추세](REPORT.md#프로젝트-추세) · [API](API.md#프로젝트-추세) · [시험](TESTING.md)

**A100 — 종합 첫머리는 생성기가 한 번 정해 저장하고 세 출력이 그리며, 생성기가 저장하는 문장은 합니다체로 쓰고, 접힌 발견의 이슈 번호는 비교 응답에서 읽는다.** (기록 2026-12-03) REQ-012, REQ-013, REQ-039와 TC-530~534에 대해 다음을 확정한다.

1. **저장하는 모델.** 종합 첫머리(첫 문장의 종류, 이어지는 문단, 조치 카드와 확인 알림의 순서, 문서 불일치, 후보, 부차 경로 항목, 범위 주의, 검토 범위의 남은 항목)를 Go 렌더러와 웹이 각자 같은 규칙으로 다시 계산해 왔다. 규칙 하나를 고치면 두 곳을 같이 고쳐야 했고 실제로 어긋날 수 있었다. 생성기 29부터 생성기가 `openingOf` 한 함수로 정해 `overview.opening`에 저장한다. 모델은 ID·비교 색인·코드·수만 담고 문장은 담지 않으므로 이름표를 고치거나 다른 언어를 더할 때 보고서를 다시 만들 필요가 없다.
   - 대안: 저장하지 않고 서버가 응답할 때 계산해 붙인다. JSON 내보내기는 저장된 바이트와 digest를 그대로 내보내므로 계산한 값을 웹에 전하려면 두 번째 응답이 필요하고, 같은 보고서의 내보내기와 화면이 다른 원천을 읽게 되어 택하지 않았다.
   - 대안: 웹이 Go 규칙을 옮긴 코드를 계속 둔다. 시험으로 같음을 확인할 수는 있지만 규칙이 두 벌로 남으므로 택하지 않았다.
2. **검증과 이전 리비전.** 저장 리비전은 뒤의 코드와 상관없이 계속 열려야 하므로, 읽을 때는 모델의 구조만 확인한다: 생성기 29 리비전에 모델이 있음, 아는 코드, 있는 발견 ID와 그 목록에 맞는 검증 상태, 중복 없음, 범위 안의 불일치 색인, 개요에 있는 알림, 목록 길이와 같은 수. 생성기 규칙으로 다시 정해 같은지 보는 확인은 생성기와 시험에서만 한다. 모델은 이름표 목록에 기대지 않는다. 검토 사유는 구조화 기록에서 고른 코드이고, 이름표가 없는 코드는 세 출력이 코드 그대로 보인다. 그래서 뒤의 릴리스가 이름표를 더하거나 빼거나 고르는 규칙을 바꿔도 저장 리비전의 첫머리는 그대로 열린다. 생성기 28 이하에는 모델이 있으면 거절하므로 이전 보고서가 새 모델을 가진 것처럼 읽히지 않는다. 그 리비전은 Go와 웹이 이전 규칙 그대로 그 자리에서 정한다. Go는 이름표가 있는 사유를 고르고, 웹은 현재 판정을 뺀 뒤 정하며 이전 문구를 쓴다. Markdown·HTML·코드 미포함 JSON은 바이트 단위로 이전과 같다.
   - 대안: 읽을 때도 다시 정해 같은지 본다. 사유를 고르는 규칙이나 이름표 목록이 바뀌는 순간 그 전에 저장한 리비전이 보고서·비교·추세·PR 댓글·이슈 만들기에서 열리지 않으므로 택하지 않았다.
3. **판정 뒤의 화면.** 생성기 29 리비전에서는 문단의 수가 게시 시점 값이고, 판정한 카드는 목록에서 빠지며, 모든 카드가 판정되면 판정한 수를 적는다. 화면은 다시 계산하지 않으므로 세 출력은 같은 저장 모델을 그린다. 순서를 바꾸거나 새 항목을 넣으면 저장한 모델과 다른 판단을 화면이 하게 되므로 하지 않는다.
4. **저장 문장의 문체.** 생성기가 보고서 JSON에 쓰는 문장(도구 진단 발견의 조건·영향·확인 방법, 기본 심각도 근거, 스냅샷 설명)을 화면 문체([문체](REPORT.md#문체))와 같은 합니다체로 바꾸고 영어 낱말을 한국어로 옮긴다. 뜻·코드·구조화 필드는 바꾸지 않는다. 저장 자료이므로 생성기 버전을 올린 리비전부터 적용하고 이전 리비전은 저장된 문장을 그대로 보인다. 코드 미포함 내보내기는 고정 문구와 정확히 같은 문장만 남기므로, 이전 문장 목록을 지우면 이전 리비전의 코드 미포함 내보내기에서 그 문장이 생략으로 바뀐다. 그래서 이전 문장 목록(`legacyTemplates`, `severity.LegacyReasons`)을 고정 문구로 남긴다. 모델·도구가 쓴 글과 검토 지침, 검토 기록에 쓰는 문장은 바꾸지 않는다.
   - 대안: 평서형(~다)으로 맞춘다. 화면과 내보내기의 이름표·안내가 합니다체이고 시험(`TestReaderTextIsPolite`)이 그것을 요구하므로 저장 문장만 다른 문체가 되어 택하지 않았다.
5. **접힌 발견의 이슈 번호.** 발견마다 이슈 상태를 묻는 요청을 내면 카드 수만큼 요청이 생기므로, 보고서 화면이 이미 읽는 비교 응답의 판정 오버레이(`findings[].issue`)에 만든 이슈의 번호와 주소를 싣는다. 값은 프로젝트와 발견 식별로 `finding_issues`의 만든 행을 한 번 읽어 얻고 GitHub를 호출하지 않는다. GitHub에서 이슈를 닫거나 지워도 연결이 남는 것은 [A94](#보고서)와 같다.
6. **남은 중복.** 종합 결과 표의 영역별 사실과 도구 진단 접힘의 묶음은 아직 Go와 웹이 따로 계산한다. 같은 방식으로 옮길지는 따로 정한다.

[조치 항목 우선 배치](REPORT.md#조치-항목-우선-배치) · [문체](REPORT.md#문체) · [발견 카드의 동작](REPORT.md#발견-카드의-동작) · [API](API.md#get-runsidcomparison) · [시험](TESTING.md)

**A106 — 창을 받지 못한 발견 인용은 이유를 묶음에 적고, 자격증명 검사가 뺀 파일의 인용은 그 이유로 보이며, 인용 원문이 하나도 보이지 않는 `supported` 발견은 판정 옆에 그 사실을 적는다.** (기록 2026-12-04) REQ-011/012/013, NFR-007과 TC-590~595에 대해 A93을 다음과 같이 보탠다.

1. **관찰.** 한 평가 측정(보고서 54개, 생성기 28)에서 AI 검토 발견 640개 가운데 19개가 원문 없는 인용(`excerpt_not_stored`)을 가졌고, 10개는 위치 있는 인용 어디에도 원문이 없었다(그 가운데 `supported` 6개). 원문 없는 인용 43개는 모두 워커가 좁힌 인용(`origin: cited`)이었고 해석 문맥·직접 읽기·도구 관찰 문맥에서 온 것은 없었다. 43개 모두 한 프로젝트의 파일 세 개에 있었고 구성 세 가지 모두에서 같았다. 같은 묶음에 다른 파일의 창은 저장되었고, 같은 세 파일의 도구 측정 창(6개)도 하나도 없었다. 비밀값 탐지는 없었고 모델은 세 파일을 처음부터 끝까지 받았다(크기·바이너리·경로·모델 입력 검사로 뺀 파일이 아니다). 창 수·바이트 상한은 기록·관찰 문서별로 번갈아 담으므로 파일 단위로 빠지지 않는다. 그래서 원인을 `sourceexcerpt.readLines`의 파일 전체 자격증명 검사(`safeText`: 모델 입력 검사 `record.Sensitive`보다 넓은 패턴)로 추정했고, 2에서 세 파일의 바이트로 확인했다. 형식 문자열로 만든 접속 문자열(`scheme://%s:%s@`)처럼 자격증명이 아닌 줄도 그 패턴에 걸린다.
2. **파일 전체 검사는 그대로 둔다.** 걸린 줄만 빼는 안을 한때 구현했으나 되돌렸다. 값과 이름이 이웃한 줄에 있는 자격증명, 짝을 이루는 자격증명(접근 키 ID와 비밀 키), 여러 줄 개인 키에서 한 줄을 놓치면 나머지가 보고서와 코드 포함 이슈 본문에 실린다. 줄 단위 검사는 하지 않기로 소유자가 정했다. 대신 그 파일의 인용이 왜 원문 없이 남는지 정확히 적는다(3, 4).
   - **추정의 확인과 좁은 예외.** 측정한 세 파일을 분석한 커밋의 바이트(기록의 경로와 blob SHA-256으로 찾음)에 검사 함수를 돌려 분류만 남겼다. 세 파일 모두 모델 입력 검사(`record.Sensitive`)에는 걸리지 않았다. 사용자 정보가 있는 URL 패턴이 파일 1에서 2번, 파일 2에서 1번, 파일 3에서 2번 걸렸고, 다섯 번 모두 사용자와 비밀번호가 형식 지정자였다. 파일 2는 `password` 대입 패턴에도 2번 걸렸고 두 값 모두 중괄호 자리표시자였다. 다른 패턴은 걸리지 않았다. 리터럴이나 낱말·꺾쇠 자리표시자는 없었다. 그래서 사용자 정보 URL 패턴 하나만 좁힌다. 비밀번호 자리가 정확히 형식 지정자 하나(`%s`·`%v`·`%d`·`%q`, `%[2]s` 같은 색인형)이거나 빈 `{}`인 일치는 세지 않는다. 사용자 자리는 무엇이든 된다. 처음에는 `{name}`·`{{...}}`·`$NAME`·`${NAME}`도 예외로 넣었으나, 실제 비밀번호가 `$`로 시작하거나 중괄호에 싸일 수 있다는 자동 보안 검토의 지적으로 뺐다. 다른 글자가 붙은 지정자(`%sabc`, `abc%s`), 이스케이프한 `%%s`, 낱말(`PASSWORD`, `xxx`, `changeme`)과 꺾쇠(`<password>`)도 예외가 아니고, 다른 패턴(`password` 대입 포함)·모델 입력 검사·비밀값 탐지 파일·자격증명 경로 규칙은 그대로이며, 검사는 여전히 파일 전체 단위다. 같은 패턴을 쓰던 도구 원문 검사(`SafeDiagnosticText`)와 경로 검사(`SafePath`)는 이전 패턴을 그대로 쓴다. 이전 관리 서버의 묶음 검사는 그런 창을 거절해 묶음 전체를 잃으므로, 워커는 관리 서버가 `0.5`를 알릴 때만 이 예외를 쓴다. 남는 위험: 자격증명 모양의 글이 자리표시자 URL뿐인 파일은 이제 원문이 실리며, 그 파일에 어떤 패턴도 알아보지 못하는 다른 비밀이 있다면 이 검사가 처음부터 찾지 못하던 것이다. 이 예외로 파일 1과 3은 검사를 통과하고 파일 2는 대입 패턴 때문에 계속 빠진다. 측정한 43개 가운데 파일 1·3의 40개는 원문이 실렸을 것이고(보고서를 다시 만들 수 없어 파일별 수에서 끌어낸 값), 파일 2의 3개는 `excerpt_credential_screen`이 된다.
   - 대안: 상한을 늘린다. 측정한 원인은 상한이 아니었고 묶음 크기로 풀리지 않으므로 상한은 그대로 둔다(384 KiB, 창 512개, 보고서 256 KiB).
3. **이유를 적는 판 `0.5`.** 보고서 생성기는 원문을 다시 읽지 않으므로 창이 없는 까닭을 모른다. 그래서 `source-excerpts` `0.5`는 `0.4`에 `omitted`(경로, blob, 첫 줄, 이유 `credential_screen`·`bundle_limit`)를 더한다. 워커는 보고서 발견이 보이는 인용(A93의 첫 종류)만 적는다. 관리 서버가 `0.5`를 알리면 창에 쓸 바이트에서 8 KiB(약 50개)를 이 목록 몫으로 남긴다. 이것은 창 상한을 384 KiB에서 376 KiB로 줄이는 변경이다. 측정한 보고서에서 상한 때문에 빠진 창은 없었고, 상한에 닿는 실행에서 빠진 인용마다 이유를 남기는 쪽이 창 약 4개보다 낫다고 보았다. 목록이 있을 때만 이 판으로 쓴다. 검사(`Check`)는 이전 판의 `omitted`, 모르는 이유, 스냅샷에 없는 파일, 자격증명 경로, 창이 있는 인용, 중복을 거절한다. 판이 섞인 배포: 새 워커와 `0.5`를 모르는 관리 서버는 이전 판의 묶음을 주고받아 이유가 `excerpt_not_stored`로 남는다. 이전 워커와 새 관리 서버도 같다. 어느 쪽도 원문이 줄지 않는다.
4. **생성기 31의 이유.** `excerpt_credential_screen`은 인용 경로가 자격증명 경로이거나(워커가 읽지 않는다) 묶음이 `credential_screen`으로 적은 경우, `excerpt_bundle_limit`은 묶음이 `bundle_limit`으로 적은 경우다. 그 밖은 `excerpt_not_stored`다. 같은 입력(자격증명 경로의 인용)에서 다른 보고서가 나오므로 생성기를 31로 올렸다. 검증은 두 코드를 생성기 31부터만 받고, 읽을 때는 코드만 확인한다(A100: 저장 리비전을 다시 계산하지 않는다).
5. **판정은 그대로, 보이는 표시만 더한다.** A93 4처럼 `supported`는 검증 기록의 구조화된 값이고 원문이 없다는 것은 표시의 한계라 판정·집계·조치 항목을 바꾸지 않는다. 다만 위치 있는 `code`·`document` 근거가 하나 이상이고 그 모두에 원문이 없는 `supported` AI 검토 발견은 판정 옆에 "인용한 원문이 이 보고서에 없음"을 붙인다(코드 포함 보고서). 붙는 곳은 Markdown·HTML의 조치 카드·발견 카드·후보 목록 줄·전체 발견 상세와 웹의 조치 카드·조치 목록 줄·발견 카드·발견 상세이고, 종합 첫머리의 결정 카드와 표의 판정 칸에는 붙이지 않는다. 측정에서 이 표시가 붙었을 발견은 6개다. 이 표시는 저장 근거에서 렌더러가 정하고 새 필드를 저장하지 않는다. 생성기 30 이하 리비전에는 붙이지 않아 저장 리비전은 같은 바이트로 열린다(생성기 30 예시의 출력 digest 고정 시험). 일부 인용에만 원문이 있는 발견에는 붙이지 않는다.
   - 대안: 원문이 없으면 판정을 `inconclusive`로 낮춘다. 상태를 모델 검증 기록이 아닌 표시 사정으로 바꾸게 되어 택하지 않았다.
   - 대안: 발견에 저장 필드를 더한다. 저장 근거만으로 정해지는 값이라 스키마를 늘릴 까닭이 없어 택하지 않았다.
6. **요청은 그대로다.** 바뀐 곳은 워커가 모델 호출을 마친 뒤 만드는 발췌 묶음과 그 자격증명 검사의 URL 예외(2), 묶음 검사, 보고서 생성·검증·렌더러, 웹이다. 지시문·요청·역할 상한·검토 기록 형식과 모델 입력 검사는 바뀌지 않는다.

[근거 발췌](REPORT.md#근거-발췌와-문서-대조) · [실행](EXECUTION.md) · [시험](TESTING.md)

**A107 — 저장 리비전은 읽을 때 구조만 확인하고, 규칙으로 정한 값과 정책 판단은 생성할 때만 확인하며, 운영자는 업그레이드 앞뒤로 `codeye report verify`로 모든 저장 리비전이 열리는지 확인한다.** (기록 2026-12-04) REQ-012/013, NFR-003/007과 TC-601~617에 대해 A100 2("읽을 때는 모델의 구조만 확인한다")를 첫머리 밖의 모든 확인으로 넓힌다.

1. **문제.** 읽을 때의 검증(`ValidateReport`)이 저장 리비전을 오늘의 코드로 다시 계산해 비교했다. `summary`와 `ComputeSummary`, 종합 블록과 `overviewOf`, 두 절의 집계 합, 지표 묶음, 관찰의 `path_class`와 `record.PathClass`, `candidate_not_shipped`·`hypothesis_not_shipped` 표시와 그 규칙, 판정·시험 상태, 도구 진단 분류의 대상·버킷, 장부 상태가 그랬고, 비밀값 패턴(`record.Sensitive`)·실행 주장 문구·자격증명 파일 이름·발췌 창 크기·원천 종류·문서 범위 같은 정책도 읽을 때 다시 적용했다. 뒤 릴리스가 이 가운데 하나를 고치면 그 규칙이 닿는 저장 리비전은 보고서·비교·추세·PR 댓글·이슈 만들기에서 열리지 않는다. 업그레이드한 뒤에야 알게 되고 사용자에게는 자료가 사라진 것과 같다.
2. **두 검증.** 생성 검증 `ValidateBuilt`는 `Build`·`Marshal`(게시 서비스가 저장하는 바이트)과 시험이 부르며 모든 것을 확인한다. 저장 리비전 검증 `ValidateStored`는 `Unmarshal`과 코드 미포함 내보내기의 `MarshalStored`가 부르며 저장 보고서를 읽는 모든 곳이 이것만 쓴다. 둘은 한 함수(`validateReport`)이고, 규칙에 기대는 확인은 이 릴리스의 규칙 집합(`rules`, 함수 필드)을 매개변수로 받을 때만 한다. 저장 리비전 검증은 규칙 집합을 받지 않으므로 읽는 경로가 규칙에 기댈 수 없다. 시험은 규칙을 바꾼 집합을 넘겨 생성 검증이 실패하고 저장 리비전은 열리는지 본다(4). 전역 변수를 바꾸는 대신 매개변수로 둔 것은 `-race` 시험과 병렬 시험에서 바꾼 규칙이 새지 않게 하려는 것이다.
3. **나눈 기준과 표.** 읽을 때 남기는 확인은 판단이 저장 바이트와 그 리비전을 쓴 생성기에 고정된 정의에만 달린 것이다: 문서 모양과 타입, 그 생성기의 닫힌 코드 목록과 버전 조건, 해석되는 참조, 범위, 자기 목록을 세는 수, 저장 바이트의 digest. 옮긴 것은 이 릴리스의 규칙을 부르는 도우미의 답과 같은지 보는 확인(재계산)과 정책 판단이다. 기준은 "이 함수의 규칙을 고치면 바뀌지 않은 저장 바이트의 판정이 달라지는가"다.

   | 확인 | 읽을 때 | 생성할 때 | 옮겨도 잃지 않는 까닭 |
   |---|---|---|---|
   | 머리(스키마·builder ID·ID·시각), 상태·판정·분류 등 닫힌 코드, null이 아닌 목록, 작업·산출물·실행·관찰·발견·근거·우선순위·첫머리 ID의 참조, 줄 범위, 산출물 hash 모양 | 남김 | 남김 | 렌더러와 비교·추세가 이 참조와 코드에 기대어 그린다 |
   | 생성기 버전 조건(절·장부·분류·후속 조사·직접 읽기·`excerpt_omitted` 이유·첫머리가 그 생성기부터) | 남김 | 남김 | 리비전마다 고정된 판단이고 렌더러가 생성기별 경로를 고른다 |
   | 자기 목록을 세는 수(정적 분석 행의 미해결·억제·규칙 수, 지표 관찰 수와 `summary.metric_observations`, PR 항목 수, 장부 모듈·파일 줄, 후속 조사·직접 읽기의 수 합, `candidates_not_shipped`·`hypotheses_not_shipped`가 센 표시 수, 첫머리의 수, 도구 진단 분류의 `triaged` = 분류 묶음이 가리킨 관찰 수와 `triaged + interpreted ≤ diagnostics ≤ 관찰 수`) | 남김 | 남김 | 저장한 항목과 그 수가 어긋나면 화면이 스스로 모순된다. `triaged`는 분류가 생긴 생성기 22부터 묶음이 대상 진단만 한 번씩 가리키게 생성 검증이 막아 줄곧 묶음의 관찰 수였다 |
   | 관찰 분할(한 관찰은 한 절에 한 번), 발견 분할, 비밀값 탐지가 가리킨 관찰과 같은 경로·줄 | 남김 | 남김 | 저장 자료끼리의 대조다 |
   | 코드 미포함 규칙(원문·모델 문장 없음, 고정 문구만) | 남김 | 남김 | 읽을 때 오늘의 `Project`가 만든 projection을 같은 코드로 확인한다 |
   | 깨끗한 판정은 `completed`에만, `completed`는 필수 작업과 AI 검토가 끝났을 때만, `with-tests`의 `completed`는 `passed`일 때만 | 남김 | 남김 | 실패를 성공으로 보이지 않는 계약이고 DB도 첫째를 CHECK한다 |
   | 발췌 모양(1부터의 줄, 범위만큼의 줄, NUL·제어 문자 없음) | 남김 | 창 규칙 전체 | 렌더러가 줄 번호를 붙이는 데 필요한 것만 남긴다 |
   | 표시가 붙을 수 있는 발견(`candidate_not_shipped`는 조사 후보, `hypothesis_not_shipped`는 해석 가설), `path_class`는 위치 있는 생성기 23 이상의 관찰에만 코드 모양으로 | 남김 | 남김 | 모양만 본다 |
   | `summary` = `ComputeSummary`, 두 절의 집계 합 | 옮김 | 비교 | 게시할 때 같았고 바이트는 아래 5로 지켜진다. 화면은 저장된 수를 그린다 |
   | `quality_verdict` = `reportVerdict`, `coverage.test_status` = `overallTestStatus` | 옮김 | 비교 | 같음 |
   | 종합 블록의 내부 일관성: 있는 절마다 한 줄(다른 줄·겹친 줄 없음), 줄의 상태 = 그 절의 단계 상태, 목록 길이를 세는 수 = 그 목록의 길이, 음수 없음, 주의 항목은 종합의 줄을 가리키고 양수이며 코드가 겹치지 않고 목록을 세는 주의(`secrets_detected`·`analysis_gaps`·`document_conflicts`) = 그 목록 길이 | 남김 | 남김 | 모양은 맞지만 이런 것이 어긋난 종합은 렌더러가 다른 절과 모순되게 그리거나(수와 목록이 다름, 없는 절의 줄, 상태가 다른 줄) 갈 곳 없는 주의를 그린다. 이 수는 절이 생긴 생성기 5부터 줄곧 목록 길이였다. 분류하는 수(조치 가능, 미확정, 배포 코드 아닌 진단 등)와 어떤 수·주의를 싣는지는 규칙이라 보지 않고, 수가 빠진 것도 오류가 아니다 |
   | 종합 블록 = `overviewOf`, 첫머리 = `openingOf`(첫머리 비교는 새로 생성 검증에 넣었다) | 옮김(위 일관성만 확인) | 비교 | A100 2와 같음 |
   | `path_class` = `PathClass`(생성기 23은 `LegacyPathClass`) | 옮김 | 비교 | 생성기 버전 가지를 더하지 않아도 규칙을 고칠 수 있다 |
   | `candidate_not_shipped`(지시문 판의 `PackSetsAside`와 `PathClass`), `hypothesis_not_shipped`(`HypothesisNotShipped`) | 옮김 | 비교 | 붙인 표시는 저장 사실이고 목록·수는 그 표시를 읽는다 |
   | 지표 묶음의 최댓값·임계값 | 옮김 | 비교 | 묶음은 저장한 관찰을 가리키고 관찰 이름·단위는 계속 대조한다 |
   | 도구 진단 분류의 대상(`diagnosticIDs`)·버킷, `diagnostics`·`interpreted`(어느 관찰이 진단이고 어느 것을 해석이 다뤘는지는 생성기의 규칙), 장부 상태(`ledgerStatus`), 관련 위치를 남기는 분석기 | 옮김(위의 수 관계만 확인) | 비교 | 분류 묶음은 있는 관찰을 겹치지 않게 가리키는지, 버킷은 아는 코드인지 계속 본다 |
   | 비밀값 패턴(`record.Sensitive`), 모델 문장의 실행 주장·길이 상한(`record.ProseText`), 자격증명 파일 이름(`SafePath`), 도구 메모의 자격증명 검사, 발췌 창의 크기·위치·자격증명 검사, 원천 종류(`SourceKind`), 문서 주장의 범위(`DocumentClaimCovers`), 사용자 안내 문서 판정(`UserGuide`), 지시 경로·패키지 참조의 경로 규칙, 통찰 항목 수 상한과 인용 규칙, 완료 주장 문구 | 옮김(비어 있지 않음과 모양만) | 적용 | 게시할 때 통과한 내용이다. 뒤 릴리스가 패턴을 넓혔다고 저장 리비전 전체를 닫는 것은 맞는 처리가 아니다. 새로 만드는 보고서에는 새 패턴이 적용된다 |

4. **증명하는 시험.** 고정한 저장 리비전은 생성기 19(v0.1.3 배포판의 `examples/report.json`), 23(그 생성기를 들인 커밋의 예시 둘), 28·29·30 예시, 이 변경 때의 생성기 31 예시 셋과 배포 코드가 아닌 경로만 인용해 후보를 따로 둔 생성기 31 보고서(`testdata/builder<N>`)다. 출력은 리비전마다 Markdown·HTML(두 상세 수준)을 코드 포함·미포함으로, JSON을 코드 포함·미포함으로 만든 열 가지의 SHA-256으로 고정한다(TC-602). 각 시험이 증명하는 것은 이만큼이다.
   - **바꾼 규칙(`TestStoredRevisionsOpenUnderChangedRules`, TC-601).** 규칙을 하나씩 바꾼 집합 29가지(요약, 판정, 시험 상태, 경로 분류, 생성기 23의 이전 경로 분류, 후보를 따로 두는 지시문 판, 가설 표시, 관련 위치 분석기, 종합 블록, 첫머리, 분류 대상·버킷, 장부 상태, 비밀값 패턴, 모델 문장 정책, 자격증명 파일, 도구 메모 검사, 진단·인용 창, 원천 종류, 문서 범위, 사용자 안내 문서, 완료 주장, 문서 품질·강점·계약 비교의 인용 범위, 추가 관찰, 지시 경로, 패키지 참조)마다 생성 검증은 그 값을 가진 리비전에서 실패한다. 어느 리비전도 그 값을 갖지 않으면 시험이 실패하므로 건너뛰는 규칙은 없다. 예시가 갖지 않은 값(관련 위치, 문서 공백, `with-tests`, 추가 관찰)은 이 생성기로 만든 보고서를 더한다. 그리고 바꾼 집합마다 모든 고정 리비전을 그 집합으로 그려 열 가지 출력이 고정 digest와 같은지 본다. 29가지 가운데 출력 경로에 들어가는 것은 코드 미포함 projection의 비밀값 패턴 하나이고(출력 경로가 쓰는 다른 하나, 첫머리 대체 경로는 이 집합의 첫머리 규칙과 다른 함수다), 그 집합("비밀값 패턴이 모두에 맞음")에서는 코드 미포함 출력만 달라질 수 있다고 선언한다(더 가리는 쪽, `mayWithhold`). 그 집합에서 코드 미포함 출력이 하나도 달라지지 않으면 시험이 실패하므로 선언이 헛되지 않다. 나머지 28가지에서 출력이 같은 것은 그 규칙이 출력 경로에 닿지 않으므로 구성상 당연하고, 닿지 않는다는 것은 아래 출력 경로의 호출 그래프가 본다. 마찬가지로 저장 리비전 검증은 규칙 집합을 받지 않으므로 이 시험에서 열리는 것도 구성상 당연하다. 이 시험은 읽기와 출력이 규칙에 기대지 않는다는 증명이 아니다.
   - **읽는 경로의 호출 그래프(`TestReadPathDoesNotReachRuleHelpers`, TC-601).** 이 패키지와 이것이 들여오는 모든 CODEYE 패키지의 소스를 타입 검사하고 `OpenStored`·`ValidateStored`·`Decode`·`Unmarshal`·`MarshalStored`에서 함수·메서드의 쓰임(호출과 함수 값), 패키지 변수(초기값), 인터페이스 메서드(구현하는 모든 CODEYE 메서드), 표준 라이브러리가 몰래 부르는 메서드(인터페이스로 넘긴 값과 오류 값, 그 필드의 타입의 `MarshalJSON` 등)를 따라간다. 닿는 선언에 규칙 도우미가 있으면 실패하고, `ValidateBuilt`에서 같은 방법으로는 모든 도우미에 닿아야 한다. 규칙 집합의 필드는 선언이 아니라서 거기서 멈춘다. 인터페이스 타입 필드에 넣은 값과 오류가 아닌 인터페이스로 돌려준 값은 따라가지 않는다. 이 검사가 처음 돌 때 읽는 경로가 두 곳에서 비밀값 패턴에 닿는 것을 찾았다: 문서 공백의 기본값(`envdoc.ValidDocumentationDefault`)과 코드 미포함 내보내기의 요구사항 제약(`keepConstraint`). 둘 다 모양 검사만 읽을 때 남기고 패턴은 생성할 때로 옮겼다.
   - **출력 경로의 호출 그래프(`TestRenderPathAppliesOnlyDeclaredRules`, TC-615).** 같은 방법으로 `RenderMarkdownAt`·`RenderHTMLAt`·`RenderMarkdown`·`RenderHTML`·`RenderSARIF`·`Project`·`BuildFixRequest`·`ActionItems`·`BuildReviewComment`에서 따라간다. 처음 돌렸을 때 닿은 규칙 도우미와 결정은 다음과 같다. (가) 요약·조치 항목의 부차 경로 판정(`secondaryPath`)이 생성기의 부차 경로 규칙 `record.DefaultSecondary`를, 이전 생성기 지표의 제3자 디렉터리 판정(`legacyThirdParty`)이 분석기의 `anypack.ThirdPartyDirectory`를 불렀다. 둘 다 생성기 31까지 적용된 규칙을 이 패키지에 복사해 그것으로 그린다. 생성기 쪽 규칙을 고쳐도 저장 리비전의 표시는 움직이지 않는다(고정 digest가 그대로인 것으로 확인). (나) 생성기 28 이하의 첫머리(`earlierOpening`이 부르는 `decideOpening`)는 첫머리를 저장하지 않은 생성기에만 쓰는 생성기 버전 조건의 대체 경로다. 생성할 때도 같은 함수가 첫머리를 정하므로 고치면 이전 리비전의 첫머리도 바뀐다. 그 변화는 고정 출력이 드러낸다: `decideOpening`을 한 번 바꿔 보았더니 생성기 28 고정 리비전의 Markdown·HTML 출력이 모두 달라져 시험이 실패했다(이 변경에서 한 번 확인했고 상시 시험은 출력 digest 고정이다). (다) 코드 미포함 projection(`Project`)의 비밀값 패턴(`record.Sensitive`)은 **출력 때의 정책**이다. 이전 리비전의 코드 미포함 내보내기를 가리는 쪽으로만 바꿀 수 있다. 그 밖의 규칙 도우미에 닿거나 이 둘에 다른 선언에서 닿으면 시험이 실패한다. `SARIF`와 수정 요청은 규칙 도우미에 닿지 않는다.
   - **가리기만 한다(`TestCodeFreeProjectionOnlyWithholds`, TC-617).** 코드를 담은 고정 리비전마다 비밀값 패턴을 오늘의 것, 아무것에도 맞지 않는 것, 모두에 맞는 것으로 바꿔 코드 미포함 projection을 만든다. 요구사항 제약은 없어지거나 저장된 값 그대로이고(바뀌거나 생기지 않는다), 패턴이 맞지 않으면 버전 모양의 제약은 모두 남고, 모두 맞으면 하나도 남지 않으며, 제약 밖의 바이트는 셋이 같고, 결과는 저장 리비전 검증을 통과한다. 고정 리비전에 제약이 하나도 없으면 시험이 실패한다.
   - **다른 패키지의 규칙(`TestOutsideRulesOfStoredRevisionsArePinned`, TC-616).** 읽는 경로와 출력 경로(출력 때의 정책과 대체 경로에서는 멈춤)가 닿는 이 패키지 밖의 모든 선언의 소스와 그것이 쓰는 상수의 값을 CODEYE 패키지마다 SHA-256으로 고정한다(아래 6). 고치면 시험이 실패하고, 고친 사람이 이전 리비전의 판정과 표시를 지킨 뒤(생성기 버전 조건이나 이전 규칙의 복사) 새 값을 고정한다.
   - 이 시험 묶음이 만드는 모든 보고서는 저장 바이트로 다시 읽혀 저장 리비전 검증과 코드 미포함 내보내기를 통과해야 한다(읽기 검증이 생성 검증보다 엄격해지지 않았다는 확인). 이름표 목록은 검증이 읽지 않는다. 이름표를 빼거나 더해도 열린다는 것은 TC-534가 확인한다(이름표가 바뀌면 그 이름표 문구는 바뀐다).
5. **저장 바이트는 어떻게 지켜지는가.** `reports`의 `reports_body_digest` CHECK가 삽입 때 `body_sha256 = sha256(body)`를 강제하고, `reports_immutable` 트리거가 UPDATE를 늘, DELETE를 프로젝트 삭제 트랜잭션 밖에서 거절한다(0005, 0017). 본문을 읽는 모든 곳은 공용 함수 `report.OpenStored`로 읽는다: 바이트의 SHA-256을 행의 값과 먼저 비교하고, 다르면 `digest_mismatch`(`ErrDigestMismatch`)로 아무것도 쓰지 않으며 각 호출자는 읽을 수 없는 보고서를 알리던 대로 알린다(내보내기·이슈 화면·비교는 `REPORT_INVALID`, 추세는 그 점의 `report_unreadable`, 발견 판정과 이슈 선점은 검증 실패, PR 댓글은 `report_invalid`(실패로 끝남)과 미리보기 오류, 건너뛰기 기준은 분석, 언어 목록은 언어 없음). 저장소는 판정 기록·이슈 선점·PR 댓글에 행의 `body_sha256`을 함께 넘긴다. 패키지 밖의 `report.Unmarshal`과 `body_sha256` 없이 `reports.body`를 읽는 질의(글자 그대로이거나 패키지의 문자열 상수를 이은 질의, `FROM`·`JOIN reports`)는 소스 검사 시험이 막는다. 판정 기록과 이슈 선점은 대조 실패를 다른 검증 실패와 같은 `ErrInvalid`(422)로 돌려주고 판정 기록은 로그에 이유를 남긴다. 이것은 서명이 아니다. DB 소유자가 트리거를 끄고 본문과 digest를 함께 바꾸면 알 수 없다. 그 위험은 읽을 때 규칙을 다시 적용해도 막지 못한다(바꾼 사람이 오늘의 규칙에 맞게 쓰면 된다).
6. **읽을 때 남은 의존.** 읽는 경로와 출력 경로가 쓰는 이 패키지 밖의 규칙은 생성기 버전 조건 없이 바꾸면 이전 리비전의 판정이나 표시를 바꾼다. 그런 것이 남아 있다: 닫힌 코드 목록(상태, 분류, 단계 상태, 첫머리 코드, 탐색 거절 코드, 후속 조사 이유·처리, 노력 수준, 출력 상한, 장부 상한), `ExcerptID`와 `record`의 키·코드 모양, 문서 공백의 경로·기호 모양(`envdoc`), Go 패키지 그래프·시험 결과·Go 시험 실패 문서의 모양 확인(`gograph.Validate`, `resultdoc.ValidateCases`, `faildoc`), 증거 경로의 모양(`domain.ValidateEvidencePath`: 상대 경로, 4096바이트 이하, 역슬래시·콜론·제어 문자·빈 칸·`.`·`..` 없음), 관련 진단 메모의 글자 확인(`obsdoc.SafeText`, 상한은 이 패키지의 `relatedNoteBytes` 8192로 분석기 문서의 상한과 같고 관련 메모가 생긴 뒤로 바뀐 적 없다), 렌더러가 쓰는 저장소 주소 해석(`domain.RepositoryHost`)과 Go 그래프의 순환·간접 경로 계산(`gograph.Cycle`·`Indirect`). 앞의 둘을 생성할 때로 옮기고 읽을 때는 고정한 사본을 두는 안은 택하지 않았다. 증거 경로 확인은 경로를 쓰는 모든 곳의 안전 불변식(스냅샷 밖으로 나가지 않음)이라 읽을 때도 그대로 두는 것이 맞고, 두 함수 모두 넓어질 수는 있어도 좁아질 까닭이 없다. 대신 이 목록 전체를 소스 digest로 고정한다(TC-616). 이 가운데 하나를 고치는 사람은 시험 실패로 알게 되고, 값을 빼거나 모양을 좁히거나 상한을 낮추려면 이전 생성기의 리비전에는 이전 규칙을 쓰도록 생성기 버전 조건을 두거나 이전 규칙을 이 패키지에 복사한다. `relatedNoteBytes`는 이 패키지의 상수라 고정 digest 밖이고, 8192바이트 메모는 열리고 8193바이트는 거부되는지 보는 경계 시험(`TestRelatedNoteBoundIsFixed`, TC-603)이 지킨다. 출력 경로 밖에서 저장 리비전에 오늘의 계산을 쓰는 곳도 있다: 비교 화면의 판정 반영 수(`history`의 `ComputeSummary`, 현재 판정으로 다시 셈), PR 댓글의 짧은 목록(`prcomment`의 `FindingNotShipped`·`FindingHypothesisNotShipped`), 비교의 도구 지문과 억제 계산(`ToolFingerprint`, `SuppressedFingerprints`). 이것들은 리비전을 열리지 않게 하지 않으며 TC-615의 뿌리가 아니다. 업그레이드에서 이런 남은 의존을 잡는 것은 7의 명령이다.
7. **운영자 명령.** `codeye report verify`는 모든 저장 리비전(또는 한 프로젝트)을 보고서 ID 순으로 읽어 API와 같은 경로로 모든 내보내기 형식을 메모리에서 만들고, 생성기 버전마다 수와 실패(이유 코드 `digest_mismatch`·`not_a_report`·`invalid`·`render_failed`·`render_panic`·`render_timeout`, 처음 N개의 ID)를 보인다. 읽기 전용 트랜잭션만 쓰고 감사 행도 쓰지 않는다. 형식은 하나씩 만들어 버리므로 메모리는 본문 크기의 몇 배이고, 발견 문장을 키운 측정에서 렌더링 시간은 그 크기에 선형이었다([운영](OPERATIONS.md#저장-보고서-확인)). 리비전 하나에는 시간 상한(`--revision-timeout`)이 있어 넘으면 `render_timeout`으로 실패하고 확인이 거기서 멈춘다(렌더러는 중간에 멈출 수 없어 다른 리비전을 그 옆에서 읽지 않는다). `reports` 표(0005)의 열만 읽으므로 새 실행 파일을 migration 전의 운영 DB나 복원한 사본에 그대로 쓸 수 있고, 뒤 릴리스가 migration한 DB와 이력이 맞지 않는 DB는 이유를 알리고 거부한다(운영 CLI의 어휘대로 종료 코드 1과 `outcome: refused`). 열리는 리비전에는 오늘의 내용 정책을 정보로만 돌린다(9). 업그레이드 절차는 백업 → 새 실행 파일로 확인 → 업그레이드 → 다시 확인이다. 대안: `codeye doctor`에 넣는다. doctor는 몇 초 안에 끝나는 점검이고 모든 보고서를 그리는 일은 크기에 따라 오래 걸리므로 따로 두었다. 복원 전 검증에 넣는 것도 복원한 세트에만 쓰게 되어 택하지 않았다.
8. **생성기 버전은 31 그대로다.** 새 보고서의 내용은 바뀌지 않는다(생성 검증은 읽기 검증보다 넓고 예전의 모든 확인을 그대로 한다). 예시를 다시 만들어도 같은 바이트이고 모델에 보내는 것도 바뀌지 않는다.
   - 대안: 읽을 때도 다시 계산하고 규칙을 고칠 때마다 생성기 버전 가지를 더한다. 가지를 하나 빠뜨리면 그 전의 리비전이 열리지 않으므로 택하지 않았다.
   - 대안: 생성한 코드로 다시 확인한다. 이전 생성기의 코드를 실행 파일에 남기지 않으므로 할 수 없다.
9. **내용 정책은 생성할 때 집행하고 뒤에는 감사한다.** 비밀값 패턴, 도구 메모와 발췌의 자격증명 검사, 자격증명 파일 이름은 정책이다. 읽을 때는 구조만 보므로 뒤 릴리스가 패턴을 넓혀도 저장 리비전은 열린다. 대가는, 게시할 때의 패턴이 놓친 값이 든 리비전이 그 프로젝트 구성원에게 계속 보인다는 것이다. 그래서 `codeye report verify`가 열리는 리비전마다 오늘의 내용 정책을 돌려(`report.ContentPolicy`: 읽을 때와 같은 확인을 하면서 정책 술어가 실패한 자리의 코드만 모은다. 규칙으로 정한 값은 다시 계산하지 않는다) 생성기 버전마다 걸린 리비전 수, 코드(`secret_in_text`·`credential_in_tool_note`·`credential_in_excerpt`·`credential_path`)별 수, 처음 N개의 ID를 알린다. 맞은 글·경로·발췌는 출력에 넣지 않는다. 기본은 정보이고 `--strict-policy`면 종료 코드 1이다. 걸린 리비전을 지우는 길은 프로젝트 삭제뿐이고(리비전·run 단위 삭제는 없고 보존 정리도 보고서를 지우지 않는다), 볼 사람은 구성원 정리로 줄인다. 새 삭제 기능은 두지 않았다.
   - 대안: 읽을 때 오늘의 정책으로 그 리비전을 닫는다. 패턴을 넓힐 때마다 지난 보고서가 통째로 사라지고, 보고서 안의 다른 사실(도구 진단, 판정)까지 잃으므로 택하지 않았다.
   - 대안: 읽을 때 걸린 문장만 가린다. 읽기 결과가 규칙에 따라 바뀌어 출력 고정이 깨지고, 정책 술어가 렌더러로 퍼지므로 택하지 않았다. 코드 미포함 내보내기에는 처음부터 모델 문장·발췌·도구 원문이 없다.

[생성할 때와 읽을 때의 검증](REPORT.md#생성할-때와-읽을-때의-검증) · [저장 보고서 확인](OPERATIONS.md#저장-보고서-확인) · [시험](TESTING.md)

## 계정과 권한

**A35 — viewer의 코드 포함 내보내기.** (기록 2026-11-19) REQ-028/031, NFR-006과 TC-144에 대해 viewer도 `include_code=true` 내보내기를 할 수 있게 둔다. 대신 모든 내보내기(형식 세 가지, 코드 포함 여부와 무관)는 본문을 보내기 전에 같은 트랜잭션에서 `report.exported` 감사 행(`format`, `include_code`, run·revision)을 남기고, 기록하지 못하면 본문을 보내지 않는다.

- 근거: 웹 보고서 화면은 역할과 무관하게 같은 보고서 본문을 보여 주고, 화면 자체가 `GET /runs/{id}/report?format=json&include_code=true`로 본문을 읽는다. 관리 서버에는 snapshot 파일 본문이 없어 `include_code=true`가 주는 것은 저장된 도구 메시지·규칙 문맥·검토 문구이고, viewer가 화면에서 이미 읽는 내용이다. 내보내기만 막으면 보호 효과 없이 화면과 파일의 권한이 어긋난다.
- 대안: 코드 포함 내보내기를 runner 이상으로 제한한다. 화면이 viewer에게 코드 발췌를 보이지 않게 바뀌거나 관리 서버가 snapshot 본문을 내보내게 되면 이 결정을 다시 연다.
- 한계: 감사 행은 누가 무엇을 가져갔는지 사후에 확인하는 수단이며 유출을 막지는 않는다.

**A36 — 로그인 계정, 재설정, 관리자 권한, TLS 수신.** (기록 2026-11-19) REQ-002, NFR-003/006과 TC-140~TC-157에 대해 비밀번호는 표준 라이브러리 PBKDF2-HMAC-SHA256으로 저장하고, 로그인 제한은 DB 카운터의 짧은 지연으로 하며, 재설정은 일회용 로그인 링크로 하고, 관리자 역할은 프로젝트를 열지 않는다. loopback이 아닌 주소는 `serve`가 TLS를 직접 종료할 때만 연다. 구성원은 정확한 이메일·사용자 이름으로도 추가한다.

- 근거:
  - 표준 구현은 외부 모듈(argon2·scrypt) 없이 감사할 수 있다. 메모리 하드가 아니므로 반복 횟수를 낮추지 않는다.
  - 카운터를 DB에 두면 controller가 여럿이어도 우회되지 않고 재시작에 사라지지 않는다. 키가 존재 여부와 무관한 제출 이름이라 잠금이 사용자 존재를 드러내지 않고, 지연 동안 KDF를 계산하지 않아 CPU 소모 공격도 줄인다.
  - 잠금 대신 짧은 지연을 택한 것은 정상 사용(한 주소 뒤의 여러 사람 포함)을 막지 않고 관리자 없이 풀리는 것을 우선해서다.
  - 재설정 링크는 이미 있는 일회용·hash 저장·짧은 수명(10분) 경로를 그대로 쓴다.
  - 계정 관리와 데이터 열람을 분리했다. 관리자가 프로젝트를 봐야 하면 manager가 구성원으로 추가하고 그 사실이 감사 행으로 남는다.
  - 재설정 알림은 지울 수 없게 30일 동안 무조건 보인다. 확인 경로를 두면 계정을 넘겨받은 관리자가 그 계정의 세션으로 확인해 진짜 주인에게서 숨길 수 있고, "마지막 비밀번호 로그인 이후" 기준도 넘겨받은 관리자 자신의 로그인이 지운다. 권위 있는 기록은 감사 기록이다.
  - 구성원 추가가 이름으로도 되어야 화면이 동료를 추가할 수 있다. 계정은 관리자가 아는 사람에게 만들어 주므로 존재 노출을 받아들인다. 역할 확인이 조회보다 먼저이고 검색·부분 일치는 없다.
- 대안:
  - 이름 전체 잠금(여러 주소에서의 추측 상한): 남의 계정을 잠그는 수단이 되어 버렸다. 비밀번호 규칙(12자 이상)에 맡긴다.
  - 임시 비밀번호 재설정: 관리자가 비밀번호를 알게 되고 임시 값이 다른 곳에 재사용되거나 오래 남는다.
  - 재설정 알림의 확인·닫기 경로: 위 근거의 이유로 버렸다.
  - 링크로 시작한 세션의 `link_issued_by`를 이후 비밀번호 로그인에도 잇기: 정상 재설정 뒤의 사용자 행이 모두 관리자 이름을 달게 되어 버렸다.
  - 앞단 reverse proxy 모드: 신뢰할 proxy와 forwarded 헤더를 정하지 않으면 접속 주소별 제한과 Origin 검사가 거짓이 된다.
- 한계:
  - 재설정한 관리자는 그 링크를 스스로 써서 계정을 넘겨받을 수 있다. 막지 않는다. 링크 로그인과 그 세션의 감사 행에 `link_issued_by`가 남지만, 넘겨받은 관리자가 새 비밀번호로 다시 로그인한 세션에는 없다.
  - 여러 주소에서 한 이름을 추측하는 상한은 없다.
  - 구성원 추가 경로는 manager에게 정확한 식별자의 활성 계정 존재를 알려 주고 시도 제한이 없다.
- 자세한 동작: [보안](SECURITY.md#로그인과-제한) · [계정과 관리자](SECURITY.md#계정과-관리자) · [API](API.md#계정과-관리자) · [TLS 수신](OPERATIONS.md#tls-수신)

**A53 — 모드 대신 권한: `codeye up` 하나의 웹 서비스.** (기록 2026-11-20) REQ-001/002/024, NFR-006과 TC-256~TC-264에 대해 개인 모드·서버 모드 구분을 없애고, `codeye up`이 띄운 서비스가 다른 머신에도 서비스하며 사용자별 권한은 계정과 관리자 스위치로 가른다. 이름에도 모드를 남기지 않는다(`config.json`, `admin.json`, 패키지 `instance`, `serve --session-ttl`). 이전 이름의 별칭이나 호환 경로는 두지 않는다.

- 범위: A15의 loopback 전용, A36 5·6의 개인 사용자와 loopback 한정, A38 6, A39 4, A40 2·7, A46 1·6의 개인 모드 전제를 바꾼다. 앞선 결정의 "개인 모드"는 `codeye up`·`start`가 띄운 서비스, "서버 모드"는 운영자가 따로 띄운 controller·노드로 읽는다. 이 결정의 사용자별 GitHub token과 서버 폴더 허가는 A54가 대체했다.
- 근거:
  - 평문 HTTP는 막지 않고 시작할 때 한 줄로 알린다. 쉬운 사용을 막는 관문 대신 한계를 기록하는 방향이다.
  - 같은 머신의 에이전트와 명령은 별도 loopback 주소(`local_listen`, 기본 공개 포트 + 1)를 쓴다. TLS 주소에 붙으려면 에이전트가 사설 인증서를 믿어야 하고, 평문 공개 주소를 쓰면 노드 secret이 평문으로 흐르기 때문이다.
  - 두 스위치(다른 사용자의 모델 검토, 다른 사용자의 저장소 빌드 스크립트 실행)의 기준은 run을 시작한 사람이다. 프로젝트 소유자 기준이면 구성원이 시작한 run에 소유자의 권한이 쓰인다. 스위치 때문에 빠진 검토는 `model_review_not_offered`·`repository_code_not_offered`로 따로 기록해 "프로젝트가 끔"과 구분한다.
  - `codeye up`이 띄운 에이전트가 `source:controller` 능력을 알리므로 웹에서 더한 폴더·host가 재등록 없이 쓰인다. 노드를 설치·등록하는 운영자 권한 안의 일이라 따로 막지 않는다.
  - 한 머신에도 주소가 여럿이다(LAN, VPN, 호스트 이름, WSL2의 내부 주소). 그래서 loopback이 아닌 주소로 들으면 이 머신 자신의 이름과 주소를 모두 받고 `--public-origin`은 이 머신의 것이 아닌 주소를 더하는 데만 쓴다. 이름은 정확히 일치할 때만 받고 DNS는 묻지 않는다(오프라인 설치가 자기를 알려고 질의하지 않게).
- 대안:
  - public origin 하나만 받기: 다른 네트워크의 사람이 403을 받아 쓸 수 없다.
  - 프로젝트 소유자의 token으로 GitHub 호출: 구성원이 고른 저장소나 시작한 run에 소유자의 token이 쓰여 기각했다(A54가 사용자별 token 자체를 없앴다).
  - loopback 전용 수신에서도 넓게 받기: 다른 사람이 닿을 수 없는데 이 머신의 이름을 `127.0.0.1`로 풀리게 만든 웹 페이지만 들어오므로 loopback 이름과 설정한 origin만 받는다.
- 한계:
  - 받지 않는 Host의 403이 받는 주소 목록을 보이므로 Host를 틀린 누구에게나 이 머신의 주소가 보인다. 이미 그 주소들에서 듣고 있어 접근 범위는 같고, 막는 관문보다 한계를 기록하는 방향을 따랐다.
  - 상태 변경 요청의 Origin이 그 요청의 Host와 같아야 하므로 주소마다 따로 로그인한다.
- 자세한 동작: [보안](SECURITY.md#서버-경로-접근) · [받는 주소](OPERATIONS.md#받는-주소) · [GitHub](GITHUB.md#플랫폼-github-계정) · [안내서](GUIDE.md#다른-사람-초대)

**A54 — 플랫폼 계정으로 소스를 읽는다.** A53의 사용자별 GitHub token과 서버 폴더 허가를 대체하는 제품 결정이다. 웹 사용자는 이메일·비밀번호로 직접 가입하고, Git은 설치별 플랫폼 GitHub 계정이, 파일은 서비스 프로세스의 Linux 계정이 읽는다. 프로젝트·보고서의 소유권과 요청자 기록은 웹 사용자에게 둔다.

- 근거: 사용자마다 Git 토큰이나 폴더 허가를 요구하지 않는 것이 쉬운 사용이다. 저장소 관리자가 플랫폼 계정에 읽기를 부여하고, 서비스 머신의 계정이 읽을 수 있는 폴더(NFS 포함)를 분석한다. 후속 PR 댓글 호출은 실제 플랫폼 계정의 멘션을 쓴다. 같은 URL이나 폴더를 다른 웹 사용자가 자기 프로젝트로 분석하면 각각의 실행·보고서를 만들고, 기존 보고서는 소유자가 부여한 프로젝트 권한으로 연다.
- 한계: 정규화한 이메일은 유일하며 이메일 인증은 요구하지 않는다. 가입 이메일은 로그인 식별자일 뿐 메일 수신 여부를 확인하지 않는다.
- 자세한 동작: [플랫폼 GitHub 계정](GITHUB.md#플랫폼-github-계정) · [서버 경로 접근](SECURITY.md#서버-경로-접근) · [회원가입](API.md#회원가입)

**A83 — 보관은 되돌릴 수 있는 상태, 삭제는 한 트랜잭션의 완전한 제거다.** (기록 2026-12-01) REQ-036·037, NFR-003과 TC-360~TC-365에 대해 보관은 소유자·manager가 언제든 푸는 읽기 전용 상태로, 삭제는 소유자만 하는 되돌릴 수 없는 제거로 나눈다. 삭제의 실행 방식(백그라운드 작업, 파일과 노드 사본의 회수)은 A98이 정한다.

- 근거:
  - "더 쓰지 않음"과 "없애야 함"은 다른 요구라, 실수의 비용이 큰 삭제 대신 대부분의 정리를 보관으로 하게 한다.
  - 보관이 막는 곳은 enqueue 하나다. 수동·예약·웹훅·pull request·다시 시도가 같은 경로를 쓰므로 프로젝트 행을 잠근 그 자리에서 검사한다. 같은 `Idempotency-Key`의 재요청은 보관 검사 전에 기존 run을 돌려준다(응답을 잃은 클라이언트가 이미 받아들여진 run을 거부로 보지 않게).
  - 보관할 때 받아들여진 run은 취소하지 않고 예약 정의도 지우지 않는다. 취소는 이미 별도 동작이고, 보관이 실행 결과를 바꾸면 "되돌릴 수 있다"는 뜻이 깨진다. 보관은 읽기 전용이라는 소유자 결정에 따라 예약을 새로 만들거나 켜는 요청도 거부한다.
  - 삭제의 한 트랜잭션은 일부만 지운 상태가 커밋되지 않게 한다. 불변 trigger에는 트랜잭션 지역 설정 `codeye.purge_project`가 그 행의 프로젝트와 같을 때의 DELETE만 통과시키는 좁은 예외를 둔다(migration 0017). 소속은 `project_id` 열이나 부모 행(run, attempt, 예약)으로 정한다.
  - 감사 표는 추가 전용이라 그 프로젝트의 이전 행과 `project.deleted`가 남아야 한다. 그래서 `audit_events.project_id`의 외래키를 없애고 INSERT trigger가 새 행이 가리키는 프로젝트의 존재를 확인한다.
- 대안:
  - trigger를 끄는 안(`session_replication_role`): superuser가 필요하고 모든 검사를 함께 끈다.
  - 외래키를 `ON DELETE CASCADE`로 바꾸는 안: 실수 한 줄로 증거가 사라지는 길을 상시 열어 둔다.
  - 지연 제약으로 서로 가리키는 행을 지우는 안: 기존 제약을 바꿔야 한다. writable CTE 한 문장으로 함께 지운다.
  - 삭제 제한시간만 늘리는 안: HTTP 쓰기 제한시간(30초)에 막힌다. 요청 안의 트랜잭션 하나로 지우던 방식은 A98이 백그라운드 작업으로 바꿨다.
- 한계:
  - 보관한 프로젝트의 진행 중 run은 끝까지 가고 사람 판정은 그대로 받는다. 정리 확인은 기록되지만 다시 큐에 넣지 않는다.
  - 지운 프로젝트의 감사 행은 관리자의 `GET /audit`에서만 읽힌다.
- 자세한 동작: [프로젝트 관리](API.md#프로젝트-관리) · [무결성 제약](ARCHITECTURE.md#무결성-제약) · [이름 바꾸기, 보관, 삭제](GUIDE.md#이름-바꾸기-보관-삭제)

**A98 — 프로젝트 삭제는 늘 백그라운드 작업이고, 보존 정리는 controller와 노드가 주기적으로 하며 기본은 세기만 한다.** (기록 2026-12-03) REQ-037·045·046과 TC-361, TC-500~510에 대해 삭제 요청은 프로젝트를 숨기는 표시이고 지우는 일은 DB 행 하나가 상태의 전부인 작업이 한다. 보존 정리는 기본 `report`(세기만)로 주기적으로 돈다. A83의 삭제 실행 방식과 A49의 정리 실행 방식을 바꾼다.

- 근거:
  - 삭제를 늘 작업으로 하면 취소·재개·실패 보고가 하나다. 진행 중인 run을 취소하는 삭제는 어차피 노드의 확인을 기다려야 한다. 작업은 행 하나가 상태의 전부라 재시작하면 그대로 잇고, controller가 둘이어도 한 작업은 한 곳에서만 돈다. 프로세스 전역 상태는 없다.
  - 정리 확인을 기다리는 run은 삭제 요청을 막는다. 표시 뒤에는 웹에서 그 run을 열 수 없어 확인할 길이 운영자 CLI뿐이기 때문이다.
  - 프로젝트를 가리키는 행을 만드는 쓰기는 같은 트랜잭션에서 삭제 표시를 보고, 마지막 단계의 외래 키 위반은 행 단계를 다시 한다. 두 겹으로 밖에서 행을 더해 삭제를 영원히 막는 길을 닫는다.
  - 완료는 아무것도 남지 않았을 때뿐이다. 지울 파일을 먼저 표에 모으고 행을 지운 뒤 지우므로, 행을 지운 뒤 지우지 못한 파일이 어디에도 기록되지 않아 영영 남는 일이 없다.
  - 산출물 파일 잠금 하나를 확정·제거·백업이 나눠 쓴다. 파일을 먼저 쓰고 행을 나중에 확정하므로, 그 사이 제거가 "참조 없음"으로 보고 지우면 파일 없는 행이 생긴다. 백업은 DB가 가리키는 파일을 모두 담아야 한다. 잠금을 풀지 못한 백업은 연결을 닫는다(pool로 돌아가면 모든 제거가 멈춘다).
  - 보존 정리는 업그레이드가 지금까지 남던 것을 말없이 지우지 않게 기본이 `report`다. `apply`는 되돌릴 수 없는 삭제라 기본이 아니며, 문서와 관리자 화면은 `apply`를 말할 때 무엇을 지우는지와 기본으로 꺼져 있다는 것을 함께 말하고 권하지 않는다.
  - 지운 것 없이 한도에 닿은 `apply`는 1분 뒤가 아니라 다음 주기에 다시 한다. 새 작업을 멈춘 채 진전 없이 매분 되풀이하지 않기 위해서다. 끝까지 보지 못한 노드 디렉터리는 오래됐다고 판단하지 않는다(덜 지우는 쪽으로 틀린다).
  - 주기·기준의 범위(1~720시간, 1시간~36500일)는 모든 입력이 검사한다. 더 큰 기준은 PostgreSQL이 담을 수 없는 기준 시각을 만들어 정리마다 실패하게 한다.
  - 정리가 확인된 attempt의 것이라고 journal로 보일 수 없는 노드 디렉터리는 나이만으로 지우지 않는다. 확인되지 않은 채 끝난 attempt의 작업 사본은 운영자가 살펴볼 자료다.
  - snapshot 해제와 같은 snapshot의 다시 시도는 같은 위치 행의 잠금으로 서로 기다린다. 어떤 노드에도 위치가 없는 snapshot에 묶인 대기 run은 주기 점검이 `snapshot_unavailable`로 끝내 영원히 기다리는 run을 남기지 않는다. 응답이 끊긴 노드는 돌아올 수 있으므로 그 위치는 아직 있는 것으로 본다.
- 대안:
  - 작은 프로젝트만 그 자리에서 지우는 두 번째 길: 취소·재개·실패 보고가 둘로 갈린다.
  - 노드 명령으로 노드 사본을 지우는 안: 노드 프로토콜과 정리 확인을 넓히는 데 비해 얻는 것이 적다. 노드의 주기적 정리가 회수하고, snapshot 해제는 노드가 묻는 경로를 쓴다.
  - 기다리는 attempt로 재등록(`codeye start`의 journal 검사)을 막는 안: 그 attempt를 닫는 journal 기록이 없어 한 번 막으면 운영자가 디렉터리를 손으로 옮길 때까지 영원히 막힌다. 대신 은퇴한 디렉터리를 위 규칙으로 지킨다.
- 한계:
  - 보존 정리는 보고서 revision, 관찰·manifest, 감사 행, 서비스 로그, `cache/deps`를 다루지 않는다.
  - 노드 정리는 실행 중인 attempt가 있으면 snapshot 사본을 다음 차례로 미루고, controller에 닿지 못하는 동안 snapshot 사본은 남는다.
  - 지울 수 없는 파일이 있는 삭제는 사람이 권한을 고친 뒤 다시 시도해야 끝난다. 삭제한 프로젝트의 노드 사본은 기준 시각 뒤에야 회수되고 기본 `report`에서는 디스크에 남는다.
  - journal이 없거나 이전 압축이 기록을 버린 작업 사본은 확인됐어도 `unknown`으로 남는다. controller에 attempt의 정리 상태를 묻는 노드 경로가 없고 이것만을 위한 프로토콜 메시지는 두지 않았다. 운영자가 `codeye cleanup`의 남긴 목록으로 확인하고 손으로 지운다.
- 자세한 동작: [프로젝트 관리](API.md#프로젝트-관리) · [보존 정리](OPERATIONS.md#보존-정리) · [무결성 제약](ARCHITECTURE.md#무결성-제약)

**A110 — 운영자의 복구 확인은 노드 heartbeat로 노드에 닿고, 노드가 기록된 프로세스를 스스로 확인한 뒤 journal에 닫는 기록을 남기며, 그것은 보호를 끝낼 뿐 아무것도 지우지 않는다.** (기록 2026-12-04) REQ-046, REQ-022와 TC-690~699에 대해 운영자의 확인은 노드의 heartbeat 선택 필드 둘로 전한다. 노드는 확인할 수 있는 것만 인정하고, 확인할 수 없는 것은 노드의 로컬 셸에서 하는 운영자의 명시적 단언으로만 닫는다. A98의 "노드 보호에는 끝이 없다"는 한계를 닫는다.

- 근거:
  - 새 엔드포인트 없이 노드가 이미 5초마다 묻는 heartbeat에 `operator_recoveries`(응답)와 `operator_recovery_results`(요청)를 싣는다. 노드가 자기 상태를 말하고 controller가 desired state를 내린다는 프로토콜 의미를 따르고, 필드가 선택이라 어느 쪽 버전이어도 이전처럼 동작한다.
  - 확인은 `attempt_operator_recoveries`(migration 0023)에 attempt마다 한 행으로 적는다. 노드의 답은 "노드가 보고한 상태"이고 상태의 원천은 구조화된 행이며 `attempts.cleanup_state`는 바꾸지 않는다.
  - 운영자의 확인은 프로세스가 없다는 증거가 아니다. 노드는 자기 attempt인지, 끝났는지, journal이 기록한 프로세스(작업과 worker)가 모두 사라졌는지, 기록되지 않은 것이 없는지를 스스로 확인한 뒤에만 닫는다.
  - 닫는 기록 `operator_confirmed`는 노드 자신의 `confirmed`와 값이 달라 누가 확인했는지 구분된다.
  - 보호가 끝나도 지우지 않고 한 주기를 기다린다. 한 달 된 불확실한 사본이 확인 몇 분 뒤 지워지면 "살펴볼 자료"가 확인 직후 사라진다. 그래서 나이는 디렉터리의 수정 시각과 확인 시각 가운데 늦은 쪽부터 센다.
  - 노드의 보호를 끝내는 일은 run을 풀고 다시 넣는 일과 따로다. 구성원도 run을 풀 수 있지만 검증하지 못한 것을 닫는 단언(`--operator-checked`)은 노드의 로컬 셸을 가진 운영자만 하고, 구성원이 단언을 강제하는 API 경로는 없다.
  - 노드를 가리키는 값(`node_id`·`node_name`·`lease_epoch`)은 기반 시설 정보라 관리자와 운영자 CLI에만 싣는다. 구성원은 노드 쪽 상태·사유·시각만 받는다.
  - 메시지를 받을 수 없는 노드(교체된 에이전트의 은퇴한 디렉터리, 철회된 노드)는 같은 명령이 그 디렉터리의 journal을 같은 검사로 직접 닫는다. 에이전트 상태 lock을 쥐므로 에이전트가 실행 중이면 거부한다.
- 대안:
  - 식별 정보가 없는 attempt도 닫는 안(`no_identity_recorded`): 증거가 하나도 없는 것을 검증이라 부르는 것이라 없앴다. 이제 `unverifiable`과 정확한 코드로 답한다.
  - 구성원이 단언을 강제하는 경로: 노드의 로컬 셸 접근이 운영자 역할이라는 경계를 흐린다.
- 한계:
  - 노드의 검사는 journal이 기록한 프로세스만 본다. 기록되지 않은 프로세스와 다른 group으로 빠져나간 후손은 보지 못한다. Windows는 process group을 볼 수 없어 `identity_windows_job`(worker와 작업의 식별 정보만 사라졌음)이며 Linux 값과 구별한다.
  - 압축으로 worker·프로세스 기록을 버린 attempt는 `process_identity_missing`·`nothing_to_check`가 되어 운영자의 단언이 필요하다.
  - 재부팅 뒤 같은 번호의 다른 group이 있으면 `recovery_processes_alive`가 남을 수 있고 단언도 같은 검사를 넘지 못한다. 운영자가 확인하고 사본을 손으로 지운다.
  - 상태의 수는 노드의 마지막 정리 시점의 것이다. 노드가 답할 때까지 보호는 그대로다. 다른 머신의 노드는 그 머신에서 돌아와 제안을 받을 때까지 기다린다.
- 자세한 동작: [운영자 복구 확인을 노드가 알게 하는 길](EXECUTION.md#운영자-복구-확인을-노드가-알게-하는-길) · [운영자 복구 확인](OPERATIONS.md#운영자-복구-확인) · [정리 확인](API.md#정리-확인)

**A84 — 운영자 CLI의 서비스 DB, 모든 프로젝트 읽기, 오류의 설정 경로, 저장된 GitHub 인증정보 유지.** (기록 2026-12-01) REQ-002·012·024·025, NFR-003·006과 TC-371·372·375·377에 대해 운영자 명령은 서비스 설치의 DB를 기본으로 쓰고 모든 프로젝트의 실행·보고서를 읽는다. 설정 오류는 파일 경로를 말하되 `--config` 값은 가리고, 이번 시작에 토큰이 없으면 저장된 GitHub 인증정보를 지우지 않는다.

- 근거:
  - 서비스 머신에서 DB 접근 권한을 가진 운영자는 이미 설치의 소유자이고 `run recover`가 같은 권한으로 프로젝트 구성원이 아닌 run을 다룬다. 그래서 `run list|status|report`가 `OperatorPrincipal`로 모든 프로젝트를 읽는다(삭제한 프로젝트 제외). 내보내기는 웹과 같은 검증·렌더링 함수를 거치고 전달을 마친 뒤 `report.exported`를 행위자 `operator_cli`로 감사한다. 코드 증거는 `--include-code`일 때만 넣는다.
  - 설정 파일이 여럿(기본 경로, `--config`, 복원본)일 때 어느 파일의 오류인지 알아야 한다. `--config` 값은 접속 URL과 비밀번호일 수 있어 일반 경로가 아니면 되풀이하지 않는다.
  - 플랫폼 GitHub 인증정보 파일은 컨트롤러와 에이전트가 읽는 사본이고 재부팅 뒤 유일한 사본일 수 있다. 이미 디스크에 0600으로 있던 값이고 새 곳에 복사하지 않으므로 보관 위험이 늘지 않는다.
- 대안: 이번 시작에 토큰이 없을 때 그 호스트의 이전 항목을 지우는 안은 재부팅 뒤 환경변수가 비는 흔한 경우에 인증을 잃으므로 버렸다. 거부된 토큰(401), 설정에서 빠진 호스트, `github.enabled: false`는 지운다.
- 한계: 유지한 항목은 이번에 확인하지 않는다. 폐기됐으면 인증이 필요한 소스에서 `source_auth_required`로 드러난다.
- 자세한 동작: [계정과 관리자 CLI](OPERATIONS.md#계정과-관리자-cli) · [서비스 설정 파일](OPERATIONS.md#서비스-설정-파일) · [플랫폼 GitHub 계정](GITHUB.md#플랫폼-github-계정) · [실행 보기](OPERATIONS.md#실행-보기)

**A96 — 첫 관리자의 이메일 로그인, 비활성 사용자 되살리기, 웹의 GitHub 인증정보 상태.** (기록 2026-12-03) REQ-041·042·043, NFR-006과 TC-480~482에 대해 링크 전용 계정이 자기 세션에서 이메일과 비밀번호를 정하고, 비활성화는 되돌릴 수 있으며, 웹의 GitHub 인증정보 상태는 `codeye status`와 같은 값을 보인다. 비활성화를 되돌릴 수 없게 막던 0002의 guard와 보안 문서의 같은 규칙을 바꾼다.

- 근거:
  - 새 계정을 만들지 않고 기존 계정이 이메일을 정한다. 소유한 프로젝트·감사 기록·`admin.json`이 그 계정에 있기 때문이다. 현재 비밀번호가 없고 이미 그 계정의 세션이 있어야 하므로 실패 카운터는 두지 않는다.
  - 이메일을 정한 뒤에도 운영자가 발급하는 로그인 링크는 비밀번호 없이 로그인시킨다. 비밀번호를 잊었을 때의 복구 경로이고, DB와 상태 디렉터리를 가진 운영자는 이미 설치의 소유자라 막지 않는다.
  - 비활성 동안 구성원 자격·소유 프로젝트·관리자 역할·비밀번호는 행에 남아 되살리면 다시 적용된다. 되살리기는 관리자 수를 줄이지 않아 마지막 관리자 규칙과 부딪히지 않는다. 폐기한 세션은 DB guard로 살아나지 않고, 비활성화가 쓰지 않은 로그인 링크도 끝낸다.
  - `reset_password`는 되살리기·비밀번호 지우기·변경 강제·재설정 기록·링크 발급을 한 트랜잭션에서 한다. 재설정은 비활성 사용자를 거부하므로 "되살린 뒤 재설정"으로 나누면 그 사이에 새어 나간 비밀번호가 로그인할 수 있다.
  - 웹의 인증정보 상태는 `instance.GitHubCredentialStates`를 그대로 불러 둘이 어긋나지 않게 한다. 마지막 확인(`GET /user`의 구조화 결과)은 DB `github_credential_checks`에 두고 서비스 시작도 적어 설치 직후에도 "확인하지 않음"이 아니게 한다. 다시 확인의 1분 제한은 DB 시각으로 세어 여러 controller가 같은 값을 본다.
- 대안:
  - 새 계정을 가입시켜 관리자로 지정하는 이전 방식: 프로젝트·감사 기록이 옮겨지지 않는다.
  - 감사 action CHECK를 `NOT VALID`·`VALIDATE CONSTRAINT`로 나누는 안: 대기 중인 migration이 한 트랜잭션에서 실행되고 `DROP CONSTRAINT`의 ACCESS EXCLUSIVE 잠금이 커밋까지 남아 잠금 시간이 줄지 않는다.
- 한계:
  - 이메일은 한 번 정하면 바꿀 수 없다(0015 guard). 이메일을 정한 계정은 보통 계정이라 다른 관리자가 비밀번호를 재설정할 수 있고, 지키는 길은 운영자의 CLI 링크뿐이다.
  - 재설정 없이 되살리면 이전 비밀번호가 다시 통한다. 링크 전용 계정은 재설정할 비밀번호가 없어 `reset_password` 되살리기가 409 `RESET_NOT_APPLICABLE`이고 비활성으로 남는다.
  - 다시 확인은 `GET /user` 하나라 토큰의 scope·권한은 보지 않는다. 그것은 A99의 권한 확인이 한다.
- 자세한 동작: [링크 전용 계정의 이메일](API.md#링크-전용-계정의-이메일) · [로그인과 제한](SECURITY.md#로그인과-제한) · [계정과 관리자](SECURITY.md#계정과-관리자) · [플랫폼 GitHub 계정](GITHUB.md#플랫폼-github-계정)

**A99 — 플랫폼 GitHub 인증정보의 권한 확인은 읽기 요청만으로 하고, 모르는 권한은 가능으로 보이지 않으며, 실행을 막지 않는다.** (기록 2026-12-03) REQ-047, NFR-006과 TC-520~523에 대해 권한 확인은 GET 요청만 보내고 상태를 GitHub가 알려 준 사실로만 정한다. 모르는 권한은 `unknown`이고 가능으로 보이지 않는다. 확인은 실행을 막지 않으며 발견의 이슈 단추만 `missing`일 때 이유를 보인다. A96의 "보이지 않는 것"을 바꾼다.

- 근거:
  - 쓰기로 시험하면 확실하지만 사용자의 저장소에 사람이 보는 글이 생기고 공개 저장소에서는 그것이 공개된다. 그래서 시험 댓글·이슈·빈 PATCH는 보내지 않는다.
  - fine-grained 토큰과 설치 토큰의 쓰기 권한은 GitHub REST가 토큰 자신에게 알려 주지 않는다. 반대 근거가 없으면 `unknown`이다.
  - 비어 있는 `X-OAuth-Scopes`는 "scope 없음"이라고 문서에 적혀 있지 않아 classic으로 보지 않는다. 그렇게 보면 모르는 사실로 `missing`을 만들어 이슈 단추를 감추게 된다.
  - 이슈 단추만 확인 결과를 본다. 눌러도 같은 이유로 실패할 것이 GitHub의 답으로 분명하기 때문이다. `unknown`·`not_checked`면 단추를 두고 GitHub가 만들 때 판단한다. 만들기 요청 자체는 확인 결과를 보지 않는다.
  - 확인은 아무것도 바꾸지 않는 GET 경로라 감사하지 않는다(결과를 기록하는 A96의 다시 확인은 감사한다).
- 대안:
  - 저장소 응답의 `permissions` 객체로 권한 판단: 누구의 권한인지 문서에 없다.
  - 토큰 글자의 접두사로 종류 판정: 토큰의 일부를 드러내지 않는다는 규칙과 맞지 않는다. 종류는 응답으로 정한다.
  - 결과를 DB에 저장: 그때의 사실이라 말없이 낡는다. controller 프로세스 안에서 30초만 다시 쓴다.
  - GitHub App 키와 JWT: 이 결정의 범위 밖이다.
- 한계:
  - fine-grained 토큰 응답에 `X-OAuth-Scopes`가 없거나 비어 있다는 것, 설치 토큰이 설치하지 않은 공개 저장소를 읽는다는 것, 설치 토큰의 `GET /user`가 403이라는 것, 읽기 접근이 있는 classic 계정이 PR 대화에 댓글을 쓸 수 있다는 것은 문서에 적힌 사실이 아니라 추론이고 가짜 GitHub API로만 시험했다.
  - 잠긴 대화·상호작용 제한·조직 SSO 승인은 미리 알 수 없다. GHES는 같은 계약을 쓰고 실기 확인 여부로 기능을 가르지 않는다.
  - App 설치의 권한 목록(`permissions`)은 JWT가 없어 읽지 못한다. 설치 토큰을 플랫폼 토큰으로 넣은 경우에만 저장소 범위를 보이고 쓰기 권한은 `unknown`이다.
- 자세한 동작: [권한 확인](GITHUB.md#권한-확인) · [플랫폼 GitHub 계정](SECURITY.md#플랫폼-github-계정) · [계정과 관리자 API](API.md#계정과-관리자)

**A104 — 결과 댓글의 발견 링크와 변경 줄 댓글은 조치 항목만 검토 하나로 남기고, 위치는 patch에서만 정하며, 한 발견에는 PR마다 한 번만 남기고, 실패는 결과 댓글을 막지 않는다.** (기록 2026-12-03) REQ-048, NFR-006과 TC-550~556에 대해 변경 줄 댓글은 보고서가 조치 항목으로 세는 발견만 `event: COMMENT` 검토 하나로 보낸다. 위치는 GitHub의 patch에서만 정하고, 한 발견에는 PR마다 한 번만 달며, 줄 댓글의 실패는 결과 댓글을 막지 않는다. 결과 댓글은 나열한 발견마다 보고서 링크를 붙인다. PR 변경 내용의 모델 입력은 이 결정의 범위 밖이다.

- 근거:
  - 확인하지 않은 후보와 도구 진단까지 줄 댓글로 남기면 PR 작성자가 받는 알림 대부분이 검증되지 않은 글이 되어 줄 댓글을 무시하게 된다. 그것들은 결과 댓글과 보고서에 있다.
  - 실행에 고정한 변경 줄(`runs.pull_request.files[].lines`)은 추가한 줄만 담아 문맥 줄을 모르므로 위치에 쓰지 않는다. 게시할 때 `GET …/pulls/{n}/files`를 다시 읽는다. PR의 head가 분석한 커밋에서 바뀌었으면 patch가 다른 커밋의 것이라 남기지 않는다.
  - 한 시도의 줄 댓글을 검토 하나로 보내 작성자가 알림을 한 번 받게 한다. `position`은 문서가 닫히는 중이라 쓰지 않는다.
  - 상한은 프로젝트 설정 `analysis.inline_comment_limit` 하나(0~50, 기본 10, 0이면 끔)가 켜기와 함께 정한다. 결과 댓글을 켠 실행만 줄 댓글을 남긴다. 기본 상한 10, 최대 50, 결과 댓글을 켜면 기본으로 켜짐은 소유자 결정이다(2026-12-04).
  - 줄 댓글은 영향·조건·개선 방향을 기본으로 싣는다. 이슈는 서술을 기본으로 빼지만(A94) 줄 댓글의 목적이 그 줄에서 무엇을 고칠지 알리는 것이기 때문이다. 소유자가 이 기본을 유지하기로 했다(2026-12-04).
  - 한 발견에는 PR마다 한 번만 단다. 같은 발견에 알림을 거듭 보내지 않는 것이 이전 댓글이 이전 커밋의 줄에 남는 것보다 낫다고 보았다(소유자 결정 2026-12-04). fingerprint는 묶음 열쇠라 발견 하나와 1:1이 아니어서 같은 fingerprint의 항목과 기록된 행을 위치로 짝짓는다.
  - 결과를 모르는 실패는 행을 남기고, 뒤의 시도는 플랫폼 계정의 검토에서 표지를 먼저 찾아 이어받는다. 표지 없는 행은 마지막으로 쓴 지 5분(`settleSending`)이 지나야 지운다. lease(2분)가 끝난 뒤 다른 controller가 같은 실행을 잡아도 GitHub가 아직 만드는 중인 검토의 행을 지우고 다시 보내는 일이 없게 하기 위해서다.
  - 줄 댓글은 한 시도에 최대 45초(`InlineWindow`)만 써서 나머지가 결과 댓글의 몫이 된다. 줄 댓글만 다시 해야 하면 결과 댓글은 "아직 남기는 중"으로 먼저 게시된다.
  - 결과 댓글의 링크는 이슈 본문의 발견 링크와 같은 함수로 만든다. 공개 주소가 없거나 프로젝트가 `omit_comment_report_link`를 골랐으면 결과 댓글과 줄 댓글 모두 링크가 없다.
- 대안:
  - compare API로 분석한 커밋의 diff를 다시 얻기: PR diff와 같다는 문서를 찾지 못해 택하지 않았다. 새 push는 보통 새 실행을 부르므로 그 실행이 남긴다.
  - 줄 댓글마다 시도 횟수를 따로 두기: 줄 댓글을 `pending`으로 남겨 결과 댓글의 시도에 맡기는 쪽이 더 단순하다.
  - 코드 제안(suggestion) 블록: 자동 수정은 범위 밖이다.
- 한계:
  - 검토·댓글·답글을 지우거나 고치거나 접거나 해결로 표시하지 않는다(소유자 결정 2026-12-04). 고쳐진 발견과 옮겨진 발견의 이전 줄 댓글은 이전 커밋의 줄에 남고, 게시 뒤의 사람 판정 변경은 보지 않는다.
  - 422 분할로 알림이 한 번보다 많이 갈 수 있다(소유자 결정 2026-12-04). GitHub에서 줄 댓글을 지워도 다시 남기지 않는다.
  - 모든 시험은 가짜 GitHub API로 했고 실제 GitHub.com·GHES에 검토를 만들지 않았다. fine-grained 토큰의 검토 쓰기 권한(Pull requests 쓰기)은 문서 요약에서 읽었고 원문 줄과 대조하지 못했다.
  - 5분은 이 서비스의 제한시간과 GitHub가 문서에 적은 10초에 기댄다. GitHub가 끊긴 요청을 그보다 오래 처리한 뒤 검토를 만들면 같은 발견이 두 번 달릴 수 있다.
- 자세한 동작: [변경 줄 댓글](GITHUB.md#변경-줄-댓글) · [결과 댓글](GITHUB.md#결과-댓글) · [pull request run](API.md#pull-request-run)

## 폐쇄망 배포

**A47 — 폐쇄망 배포팩과 오프라인 모드.** (기록 2026-11-20) REQ-030, NFR-001/006과 TC-30, TC-240~245에 대해 다음을 확정한다.

1. **묶음은 저장소 스크립트다.** `scripts/offline_pack.py`가 만든다. `codeye pack` 명령은 두지 않는다. 묶음은 저장소·Go·Node가 있는 연결된 머신에서만 만들 수 있고, 설치 머신의 실행 파일이 자기를 다시 묶을 일이 없다. 명령으로 두면 실행 파일에 빌드 절차와 웹 빌드 호출이 들어간다. 설치 프로그램은 두지 않는다. 풀어 놓은 디렉터리가 설치이고 `codeye`는 원래 옆의 `web/dist`를 찾는다.
2. **migration과 지침 팩은 실행 파일 안에.** 이미 embed되어 있으므로 파일로 따로 싣지 않는다. 실행 파일과 어긋날 사본을 만들지 않기 위해서다. 대신 MANIFEST의 `embedded`에 이름과 hash를 적어 무엇이 들어 있는지 밝힌다. 웹·문서·설정 예시는 파일이다.
3. **정적 링크를 검사한다.** `CGO_ENABLED=0`으로 만들고 ELF에 interpreter·dynamic section이 있으면 묶지 않는다. 그래서 실행 파일은 대상의 glibc와 무관하다(빈 chroot에서 실행을 확인). RHEL 8.10 실기 확인은 남는다. 분석 도구·PostgreSQL·OpenCode의 호환은 이것과 별개다.
4. **재현은 싼 만큼.** 항목 순서·시각·소유자·gzip 헤더를 고정해 같은 commit·같은 toolchain이면 같은 바이트가 되게 했다. Go·Node 버전과 `node_modules`까지 고정하는 빌드 환경은 만들지 않는다. 서명은 없고 sha256만 준다. 운영자의 서명 체계에 맞출 일이다.
5. **오프라인은 기본값만 바꾼다.** `offline: true`는 새 정책 엔진이 아니라, 운영자가 적지 않은 곳(공개 proxy·레지스트리·index·crates.io·github.com·공급자 공개 endpoint·`auth.json`·환경변수 키)을 기본값에서 빼는 스위치다. 운영자가 적은 미러·호스트·`base_url`은 그대로 쓴다. 빠진 곳은 시작하지 않은 작업(`skipped_policy`·`unsupported`)으로 보고서에 남는다(`offline_no_registry_configured`, `model_endpoint_not_configured`). 운영자 모듈 캐시만 읽은 Go 받기에서 캐시에 없는 모듈은 받기를 시도한 것이므로 `failed`이고 같은 사유이며, 그 모듈 이름이 `failed_items`에 남아 운영자가 캐시에 더할 것을 안다. Go는 운영자 모듈 캐시를 미러 없이 쓰는 길로 남기고, checksum DB를 정하지 않았으면 끈다(go.sum이 검증하고 go.sum에 없는 hash는 실패). OS 수준 차단은 하지 않는다(Native 실행, [보안](SECURITY.md#소스와-네트워크)).
6. **OpenCode의 레지스트리 조회는 loopback으로.** OpenCode 1.19.5는 플러그인을 꺼도 시작할 때 npm 레지스트리를 묻는다. 끄는 설정이 없어 `npm_config_registry`를 loopback의 닫힌 포트로 둔다. 오프라인이 아닐 때도 같다. 조회가 실패해도 검토 호출이 끝까지 진행됨을 확인했다.
7. **CA는 파일 하나, 변수 다섯.** 도구마다 CA 설정이 달라 같은 파일을 `SSL_CERT_FILE`·`NODE_EXTRA_CA_CERTS`·`GIT_SSL_CAINFO`·`PIP_CERT`·`CARGO_HTTP_CAINFO`로 준다. `SSL_CERT_FILE`이 시스템 CA를 대신하므로 합본을 요구한다. 시스템 CA를 CODEYE가 읽어 합치는 안은 OS마다 위치가 달라 채택하지 않았다. 검증을 끄는 설정은 두지 않는다. 에이전트는 시작할 때 파일에 인증서가 있는지 확인한다.
8. **도구는 싣지 않는다.** 라이선스·크기·OS별 빌드가 도구마다 다르다. `codeye tools --checklist`가 없는 도구와 옮기는 방법을 보인다.
9. **오프라인에서 GitHub은 꺼진다.** A46의 token 발견(환경변수·`gh auth token`)과 GitHub API(pull request 확인·댓글)는 공개 서비스로 가는 길이라 오프라인 모드에서는 실행하지 않는다. 저장된 token도 지운다. `git_hosts`에 github.com을 적은 경우에도 token을 보내지 않는다. 오프라인을 고른 설치가 그 사실을 모르고 github.com에 접속하지 않게, 켜는 길을 두지 않았다. Git 호스트(GHES 등)용 credential은 범위 밖이며 그 호스트는 인증 없이 읽을 수 있어야 한다. git fetch는 CA 변수와 GitHub header를 같은 프로세스 환경으로 함께 받는다(둘 다 argv·URL·작업 사본에 없음).

[운영](OPERATIONS.md#폐쇄망-배포팩) · [보안](SECURITY.md#소스와-네트워크)

## 확인할 환경 정보

| 항목 | 확인 방법 | 설계 영향 |
|---|---|---|
| 개인 PC OS/arch/RAM/local disk | doctor, 사용자 환경 확인 | 첫 배포 타깃·resource budget |
| 운영 환경의 cgroup·서비스 권한·로컬 디스크 | 실제 머신 probe | Native enforcement·상주·cache 위치 |
| OpenCode 버전/API/모델 제한 | live contract·workspace/cancel 시험 | adapter profile·동시 호출 상한 |
| GHES 버전/App 권한 | 연결 진단 | endpoint·webhook·댓글 지원 |
| toolchain·분석기 mirror | 설치·version·fixture 시험 | language capability matrix |
| 실제 개인 프로젝트 구성 | 권한 있는 snapshot 탐색 | 언어 팩 우선순위와 후속 파일럿 순서 |
| 운영 환경의 브라우저 | 실제 UI smoke test | JS target·SSE fallback |
| 프로젝트 라이선스 | 소유자 결정 | 배포·외부 기여 조건 |
| RHEL 8.10 실기 | 내부 미러·CA가 있는 실제 머신에서 설치·분석 | 폐쇄망 배포팩·NFR-001 |
| 다중 물리 노드·NFS·네트워크 분할 | 여러 머신의 노드 등록과 장애 훈련 | lease 안전 여유·NFS 접근 차이·REQ-019 |
| 실제 독자의 보고서 읽기 | 사람의 응답을 받는 평가 | 보고서 구성·평가 지표 |

미확정 사항 때문에 문서 작성이나 Native 구조를 중단하지 않는다. 해당 항목은 capability와 명확한 실패 상태로 표현한다. 컨테이너 사용 가능 여부는 선택 실행기 검증 항목이지 출시 필수 전제가 아니다.

## 변경 절차

영향 받는 요구 ID, 변경 이유, 대안, migration/호환 영향, 보안/품질/운영 비용, 수정할 schema/API/fixture/수용 테스트를 기록한다. 숫자 기본값을 바꿀 때 실제 측정과 단순 추정을 구분한다. 모든 질문을 사용자 폼 필수 입력으로 해결하려 하지 않는다. 새 결정은 다음 A 번호를 받고 이 문서의 주제 절에 넣는다. 기록일을 적는다.

**A63 — 검토 대상은 배포 코드이고, 판단 불가는 입력에 없는 것을 이름으로 적으며, 한 묶음은 부분마다 분류할 수 있다.** (기록 2026-11-25) REQ-009/010/011/012/013, NFR-007과 TC-307~311에 대해 다음을 확정한다. A59의 출력 오류 처리와 A61 4의 분류 출력, A62 1·2·3(경로의 종류와 `paths.1`)·4("요청의 `default_severity`도 표 값 그대로다"와 분류 순서)를 바꾼다. 실제 모델로 잰 집계에서 모델 발견의 일부가 시험·예제 코드의 것이었고(검증 호출과 후보 자리를 차지하고 보고서를 흐렸다), 분류에서 입력에 판단하는 코드가 있었는데도 판단 불가로 답한 묶음이 있었고, 문제 묶음 하나가 같은 규칙의 무해한 진단을 함께 문제로 게시했다. 지침 2.10.0은 이 개정이다. 합성 회귀 집합의 유료 실행으로 회귀를 확인해야 하며 이 변경에서는 가짜 upstream의 dry run만 했다([평가](EVALUATION.md)).

1. **경로의 종류는 요청에 구조 필드로 가고, 확실한 것만 센다.** 코드·시험 발췌를 보내는 모든 요청은 배포 코드가 아닌 경로(`record.PathClass`)의 발췌에 `path_class`를 싣는다. 이 규칙은 후보를 검증에서 빼고 모델에게 "맥락"이라고 알리므로 틀리면 배포 코드를 가린다. 그래서 A62의 규칙에서 추측을 뺐다. 소스 트리 안의 `test`·`demo`·`gen`·`build`·`fixtures`·`mocks`·`dist`·`generated` 디렉터리는 배포 코드로 두고, 언어의 시험 파일 이름과 알려진 뿌리(Java `src/test/`, `testdata`, `__tests__`, 소스 트리 밖의 `tests/`·`examples/`·`benchmarks/`·`vendor`)만 센다. A62의 도구 finding 심각도 낮춤, 접힘의 경로별 수, 분류 순서가 같은 규칙을 읽으므로 그 범위가 좁아졌다. 경로 규칙 표시를 `paths.2`로 올리고 보고서 생성기 24가 쓴다(builder 23 보고서는 `paths.1`과 이전 규칙의 `path_class`로 계속 읽는다). 생성 표지가 첫 줄에 있는 파일은 요청의 발췌에만 `generated`로 알린다(보고서는 헤더를 못 본다). 모델이 경로 이름으로 짐작하지 않게 하려는 것이다. 요청에만 있고 검토 기록에는 저장하지 않는다. 그래서 기록 schema는 그대로이고(0.7·0.8) 요청을 읽어 들인 발췌는 워커가 가진 발췌와 같다. 검토 지침은 조사(후보는 배포 코드의 결함이고 시험은 맥락·보조 근거이며 후보의 위치와 주된 근거는 배포 코드)와 검증(`path_class`가 있는 줄만으로 지지하지 않는다)에서 이를 쓴다. 시험이 덮지 않는다는 `test_gap` 관찰은 덮지 않는 배포 코드의 줄을 인용하므로 가려지지 않는다.
2. **그 경로만 인용한 조사 후보는 검증하지 않고 센다.** 인용한 코드·시험 근거가 모두 배포 코드가 아닌 경로에 있는 조사 후보(전체와 slice)를 verify가 보내지 않는다. 판정은 `unreviewed`에 한계 `candidate_not_shipped` 하나이고 후보는 검증 기록에 그대로 있다(계보 검사가 같다). 보낼 후보가 하나도 남지 않으면 호출 없이 성공한다. 보고서(생성기 24)는 이 후보를 지우지 않는다. 기존의 예제·시험 경로 항목 접힘에 제목·위치와 고정 문구로 싣고 요약에 수(`code_review.candidates_not_shipped`와 종합의 같은 이름의 수)를 적되, 조치 항목·미확정 후보(요약의 `pending_candidates`)·우선순위·PR 댓글의 짧은 목록에는 넣지 않아 판정과 status는 후보가 없는 실행과 같다. 처음에는 발견에서 빼고 수만 셌으나 모델이 낸 것을 숨기지 않는다는 규칙에 어긋나 고쳤다. 생성기 24는 이 PR 밖으로 나간 적이 없어 번호를 올리지 않고 저장 본문을 바꿨다. 채택하지 않은 안: (가) 형식 오류로 복구를 부르는 안은 호출 상한이 모듈 slice의 몫이어서 버렸다. (나) 후보를 검증 없이 `test_gap`으로 게시하는 안은 verify 판정이 범주를 정하므로 모델의 범주를 플랫폼이 만들게 된다. 그 관찰은 덮지 않는 배포 코드를 인용하면 그대로 후보다. (다) 검증하되 조치 항목에서만 빼는 안은 측정한 비용(검증 호출과 자리)을 그대로 남긴다. 결정은 기록된 근거만 읽고 보고서가 어느 경우에나 같은 규칙으로 다시 정한다(검증이 실패하거나 없어도 후보는 같은 목록에 같은 고정 문구로 나온다. 검증 기록의 표시는 결정과 같아야 하고 검증이 둘을 대조한다). 검토 범위에 배포 코드가 없으면(예제만 있는 저장소, 시험만 바꾼 PR) 그 코드가 대상이므로 아무것도 가리지 않는다. 이 조건은 스냅샷의 포함된 파일 경로·실행 범위·PR의 변경 파일만의 함수(`record.ShippedSourceIn`)로 정하고 워커, 기록 검증(`Expect.ShippedSource`), 보고서(`code_review.subject`)가 같은 함수를 쓴다. 한때 보고서가 다시 정할 수 없다는 이유로 없앴으나 시험만 바꾼 PR의 모든 후보가 검증 없이 조치 항목에서 빠지는 회귀라서 되돌렸다. 그 범위의 요청만 `scope.subject: non_shipped`와 계약 문장 하나를 더 싣고 다른 요청은 바이트가 같다. 해석 가설과 분류 문제 후보는 도구 진단에서 출발하므로 이 확인을 받지 않는다(해석 가설은 검증은 받고 보고서가 따로 가른다. [A65](DECISIONS.md)). 검증 호출이 줄어 같은 호출 상한 안에서 더 많은 모듈 slice가 들어갈 수 있다.
3. **판단 불가는 입력에 없는 것이 있을 때만이다.** `unclear` 답은 `missing`에 없는 것을 하나씩 적는다(종류 여섯과, 정의이면 식별자). 지침은 요청의 모든 발췌(다른 묶음의 것 포함)를 읽고 판정하게 하고 의존성·타입·헤더 공백도 같은 구조로 적게 해 규칙 3과 모순되지 않게 한다. `missing`은 저장하지 않는다. 틀렸거나 없으면 형식 오류이고 복구 뒤에는 이유만으로 받는다. 구조 확인은 정확한 경우에만 한다. Go 묶음에서 정의가 없다고 쓴 식별자가 같은 요청의 같은 디렉터리·같은 package의 단위에 최상위 선언으로 정확히 하나 있으면 형식 오류다. 복구는 그 발췌 ID를 가리키고 싣고, 묶음은 그 발췌를 인용할 수 있다(다른 묶음의 발췌를 인용하지 않는 규칙의 예외는 이 한 발췌뿐이다). 복구 뒤에도 같은 답이면 그 답이 모델의 답으로 남는다(`unclear`과 한계 `triage_unclear_definition_in_request`). 형식 오류가 단계를 잃게 하지 않는다는 A59의 규칙에 따라 아무것도 빼지 않고 slot도 실패하지 않는다. 확인이 보이는 선언만 보므로 틀릴 수 있어서이기도 하다. 전체 선언이 요청의 단위에 있어야 하고 빌드 조건이 붙은 파일은 색인하지 않으며 복구 요청에 발췌가 들어가지 않으면 그 발췌 없이 복구한다. 다른 언어는 선언 이름 색인을 정확히 만들 수 없어(단위 경계가 휴리스틱이다) 확인하지 않고, 메서드·한정 이름·여러 선언은 Go에서도 확인하지 않는다.
4. **시험·예제 경로의 진단도 모델이 분류한다.** 요청은 묶음의 `path_class`와 보고서가 도구 finding에 주는 `default_severity`(낮춘 값, A62 1)를 싣는다. 분류 순서는 모든 배포 코드 묶음이 먼저이고 그 안·밖에서 낮춘 심각도 순이다. 묶음을 담는 첫 적합 배치는 그대로여서 자리가 남으면 그 밖의 경로의 묶음도 앞 slot에 든다. 모델이 이 묶음을 아예 분류하지 않는 안은 측정한 17건이 모두 무해였지만 시험 코드의 진짜 문제(실패해야 할 단언을 가리는 버린 오류 등)를 일반 규칙으로 판정해야 하므로 채택하지 않았다. 지침은 이를 일반 규칙(버린 오류·쓰지 않은 값은 대개 무해하나 실패해야 할 검사를 가리면 문제)으로 쓴다.
5. **한 묶음의 일부만 분류하는 답.** 답 항목의 `positions`가 묶음 `lines`의 1부터 센 위치를 담으면 그 부분의 분류다(요청의 `diagnostics`는 진단 수라 같은 이름을 쓰지 않는다. 처음에 같은 이름을 썼다가 답이 숫자를 되풀이하면 출력 전체가 스키마 실패라는 검토 지적으로 바꿨다). 비어 있으면 묶음 전체다(이전 답이 그대로 유효). 위치는 범위 안·겹침 없음이고 부분은 `max(1, min(4, 64 ÷ 요청의 묶음 수 − 1))`개 이하다. 계약 문자열이 같은 수를 적고 나머지 위치의 저장 묶음 하나를 더해도 기록은 64개 이하다. `positions`와 `missing`은 항목마다 느슨하게 읽어 틀린 형식은 그 항목의 형식 오류(`triage_diagnostics_invalid`, `triage_missing_invalid`)이다. 복구 뒤에는 유효한 부분을 남기고 틀린 부분의 위치는 분류하지 않는다(처음에는 한 부분이 틀리면 묶음 전체를 잃었다). 검토 기록은 부분마다 묶음 하나를 저장한다(관찰·`cross_tool`·문제 후보가 그 부분의 것). 그래서 기록 형식과 schema는 그대로이고 모든 진단은 정확히 한 묶음에 속해 보고서의 진단별 계산이 바뀌지 않는다. 같은 묶음의 문제 부분 둘은 선택한 진단의 줄로 구별되는 서로 다른 지문을 가진다(지문은 줄을 보지 않아 같아지던 것을 같은 규칙·파일의 문제 후보가 둘 이상일 때만 진단의 줄로 나눈다). 계획에서 묶음을 더 잘게 나누는 안은 같은 규칙의 두 진단이 한 함수에 있는 경우를 나눌 수 없고(단위 경계는 휴리스틱이다), 진단마다 묶음을 두면 묶음당 출력 한도 가정과 한 요청의 묶음 수를 넘어 채택하지 않았다. 부분 답은 묶음당 출력 토큰 가정(1,024)을 넘길 수 있고 잘린 답은 `output_not_json` 재시도가 받는다.
6. **버전과 호환.** 검토 지침 2.10.0, 보고서 생성기 24(발견 목록과 `candidates_not_shipped`가 달라지므로)다. 검토 기록 schema는 0.7·0.8 그대로다(저장 필드가 없다). `candidate_not_shipped` 한계를 가진 검증 기록은 이전 decoder가 읽지 못할 수 있으나 같은 서비스의 워커와 보고서 생성기가 함께 나가므로 이전 기록을 새 decoder가 읽는지만 시험한다. 이전 리비전과 보고서는 그대로 읽고 그린다. 새 출력 오류 코드(`triage_missing_invalid`, `triage_unclear_input_present`, `triage_diagnostics_invalid`)는 모두 형식 오류다. 무결성 오류와 요청에 없는 근거 거부는 바뀌지 않는다.
7. **쓰지 않은 값·중복 분기 계열의 진단은 단서다.** 측정에서 "값을 대입하고 쓰지 않음" 진단이 알려진 결함 위에 있었고, 분류 답이 함수와 쓰지 않은 기호를 맞게 짚고도 틀린 분기·틀린 조건으로 영향을 서술해 결함이 보고되지 않았다. 요청이 묶음의 규칙 계열(`rule_families`, 기본 심각도 표의 계열 이름)을 싣고 지침이 `unused_code`·`logic_error` 계열에 일반 규칙을 둔다. 쓰지 않은 값이 쓰였어야 할 자리를 짝에서 찾고, 짝과 다른 곳은 결과가 갈리는 구체적 입력과 돌려주는 값 대 약속한 값을 적으며, `problem`은 그것이 있을 때만 쓴다. 이 규칙은 서술의 규칙이라 플랫폼이 내용을 검사하지 않는다. 계열 이름은 도구 규칙 ID가 아니므로 지침에 쓸 수 있다. 조사 지침에도 짝으로 설정한 변수·분기를 확인하게 하는 한 단락을 더했다. 요청 크기와 묶음 방식은 바꾸지 않았다(같은 코드를 절반 크기의 요청으로 보내도 놓친 결함을 찾지 못했다).
8. **한계.** 실제 모델이 `path_class`를 따라 시험 코드의 후보를 줄이는지, `missing`을 정확히 적는지, 부분 답을 쓰는지는 측정하지 않았다. 가짜 upstream과 scripted caller는 모양을 확인할 뿐이다. 경로 규칙의 한계는 A62 5와 같다. Go 정의 확인은 같은 디렉터리·package의 단위가 요청에 있을 때만 잡는다.

**A65 — 해석 요청은 분류와 같은 우선순위로 관찰을 고르고, 배포 코드가 아닌 경로의 진단에 대한 해석 가설은 조치 항목이 아니다.** (기록 2026-11-25) REQ-009/010/011/012/013, NFR-006/007과 TC-315~317에 대해 다음을 확정한다. A63 2의 "해석 가설은 이 확인을 받지 않는다"를 구체화하고, A62 4의 분류 순서를 해석 요청의 관찰 선택에도 쓴다. 실제 모델로 잰 집계에서 게시된 모델 발견 중 시험 파일에 관한 것이 모두 해석 역할에서 나왔다. 해석 요청이 관찰 8개를 경로 순으로 골라 시험 파일의 진단이 먼저 해석·검증되어 `supported` 가설이 되었고 배포 코드의 진단은 분류를 기다렸다. 이 변경은 지침과 요청의 필드를 건드리지 않는 결정적 변경이라 유료 회귀 실행 없이 넣었고, 실제 모델에서의 효과는 측정하지 않았다.

1. **해석 요청의 관찰 선택.** 요청이 싣는 관찰 8개를 분류 계획이 묶음을 줄 세우는 비교(`comparePriority`)로 고른다. 코드는 하나다(계획의 정렬도 같은 함수를 부른다). 배포 코드(`record.PathClass`가 빈 경로)의 관찰이 먼저이고, 같은 종류 안에서는 도구 finding의 심각도(경로 규칙으로 낮춘 값)가 높은 쪽이 먼저이며, 이 모두가 같으면 경로·줄·ID 순(이전 순서)이다. 분류는 묶음의 진단 수를 비교하지만 관찰은 하나가 진단 하나이므로 수 비교는 같다(묶음으로 키워 정렬하는 안은 묶음 단위가 파일이 아니라 검토 단위이고 위치 없는 관찰은 묶음이 없어 채택하지 않았다). 위치 없는 관찰은 배포 코드로 세지 않으므로 위치 있는 배포 코드 뒤에 오고 이전처럼 같은 종류에서는 마지막이다. 요청의 관찰 순서도 이 순서다. 줄 창 4개는 앞 관찰부터 받으므로 배포 코드의 관찰이 창을 먼저 받는다(경로 순으로 보내면 8개 안에서도 시험 파일이 창을 가져갔다). 한도(관찰 8, 창 4)와 요청의 필드는 그대로이고, 분류와의 분담도 그대로다. 분류가 건너뛰는 것은 수락된 가설이 단 관찰뿐이고(`diagnostics_interpreted`) 해석이 읽었는지는 보지 않으므로 모든 진단을 한 역할이 한 번만 다루고 하나도 빠지지 않으며, `diagnostic_triage`의 수는 같은 방식으로 맞는다(`TestInterpretAndTriageShareOneOrderAndSplit`). 이 변경은 관찰이 8개를 넘거나 시험 경로의 진단이 앞서던 요청의 내용만 바꾼다. 고정 요청을 비교하는 기존 시험은 바뀌지 않았다(여러 관찰을 싣는 고정 예시 `examples/report.json`의 관찰은 `gateway.go`·`svc/a/normalize.go`·`svc/b/charge.go`로 모두 배포 코드이고 순서가 이미 같아, 다시 만든 예시는 생성기 번호와 digest만 다르고 호출의 요청 해시는 그대로다). 합성 회귀 집합에는 도구 진단이 없어 가짜 upstream dry run의 요청 50개는 변경 전후가 같다(`--compare-dumps`).
2. **배포 코드가 아닌 경로의 진단에 대한 해석 가설은 조치 항목이 아니다.** 보고서가 이미 하던 것: 지지된 가설은 경로 휴리스틱(`productLocation`: 기본 부차 경로 규칙과 시험 디렉터리·파일 이름)이 부차 경로라고 하면 조치 카드 대신 예제·시험 경로 접힘에 실렸다. 빠져 있던 것: (가) 그 휴리스틱은 확실한 경로 규칙(`PathClass`)과 다르다(소스 트리 밖 `benchmarks/`·`example/`, 다른 언어의 시험 파일 이름이 주요 경로로 남는다). (나) 요약의 `actionable_findings`·`priorities`(그리고 판정 `attention_required`), 개요의 미확정 후보 수, PR 댓글의 짧은 목록은 그 휴리스틱을 쓰지 않아 시험 파일의 지지된 가설이 판정을 올리고 우선순위를 차지했다(이 서술은 코드를 읽은 것이고 변경 전 제품을 돌려 본 것이 아니다. 머리글의 결정은 같은 휴리스틱을 쓰지만 확실한 경로 규칙이 아니라는 점은 같다). 결정: 가설의 관찰이 모두 배포 코드가 아닌 경로에 위치하고 인용한 코드·시험 근거도 모두 그렇고 검토 범위에 배포 코드가 있으면(`record.ShippedSourceIn`) 보고서가 그 발견에 한계 `hypothesis_not_shipped`를 붙인다(`record.Candidate.HypothesisNotShipped`, 보고서 생성기 25). 이 발견은 모델 검증이 준 검증 상태 그대로 접힘에 실리고 그 접힘의 요약과 행이 고정 문구로 조치 항목이 아님을 밝힌다. 조치 카드, 요약의 `actionable_findings`·`pending_candidates`·`priorities`, 판정, 머리글의 결정, PR 댓글의 짧은 목록에는 들지 않는다. 코드 분석 절과 종합이 `hypotheses_not_shipped`로 센다(반증된 가설은 반증 목록에 있어 세지 않는다). 보고서는 이 결정을 기록된 근거에서 다시 정하고(검증이 성공·불완전·실패·부재 어느 경우든 같다), 검증은 마커·수·이전 생성기의 마커를 거부한다. 결정에는 가설 자신의 관찰과 인용(첫 주장의 근거)만 쓴다. 가설 자신의 관찰과 인용이 모두 비배포 경로이면 검증의 지지 근거가 배포 코드여도 조치 항목이 아니고(A63 2가 조사 후보에 쓰는 기준과 같다), 그 발견은 예제·시험 경로 목록에 검증 결과와 함께 계속 보이며, 시험 코드의 진단이 배포 코드의 결함을 가리키면 그 배포 코드를 인용하는 발견으로 드러난다고 본다. 웹 화면도 이 한계를 읽고 경로를 다시 추측하지 않으며, 이 한계가 없는 이전 리비전만 화면의 경로 규칙을 쓴다. 생성기 25 이전 리비전에서 `hypothesis_not_shipped`(24 이전 리비전에서 `candidate_not_shipped`)는 모델 문장일 수 있어, 읽을 때 그 문자열을 뺀 뒤 검증하고 처리한다(Go 판독기 `withoutLaterMarkers`와 웹 파서 `LATER_MARKERS`가 같은 표를 쓰고 웹 시험이 Go 상수와 대조한다). 검증이 더한 지지·반대 근거나 호출자 확장은 쓰지 않는다. 확장은 배포 코드일 수 있어도 가설이 무엇에 대한 것인지를 바꾸지 않는다. 채택하지 않은 안: (가) 검증에서 빼는 안은 전체 verify의 같은 호출에 이 가설이 함께 실려 호출이 줄지 않고 모델의 판정이라는 정보를 잃는다. (나) 지우는 안은 모델이 낸 것을 숨기지 않는다는 규칙에 어긋난다. (다) 카드에서만 빼고 요약 수는 두는 안은 시험 파일의 가설로 판정이 `attention_required`가 되는 문제를 그대로 둔다. (라) 새 보고서 필드를 두는 안은 schema를 키우므로 기존 한계 코드 방식(조사 후보와 같다)을 따랐다. 분류 문제 후보(`triage_N`)는 이 결정을 받지 않는다. 시험 코드의 진단에 진짜 문제(실패해야 할 단언을 가리는 버린 오류)가 있을 수 있어 분류가 이미 그 경로의 묶음을 낮은 우선순위로 모델에 묻고 지지되면 조치 항목이 되기 때문이다(A62 4).
3. **OpenCode 상태 격리.** 평가 운영자가 제품 실행 중 `~/.cache/opencode/models.json`과 `~/.local/state/opencode/locks`가 갱신된다고 보고했고, 같은 머신에서 사용자의 `opencode serve`가 따로 돈다. 제품의 OpenCode 실행(모델 호출, 호출 앞의 `--version`, `model probe`, `codeye tools`의 버전 확인)은 모두 실행기를 거치고 실행기는 환경을 처음부터 만든다(호출자의 환경을 물려주지 않고 `HOME`·`TMPDIR`을 실행별 디렉터리로 둔다). `strace -f`로 `--instance-model` 가짜 upstream smoke 전체(OpenCode 24회)와 `codeye tools`를 따라갔을 때 OpenCode가 쓰기로 연 경로는 모두 그 실행의 `HOME`·`TMPDIR` 아래였고 사용자 홈의 두 디렉터리는 열지도 않았다. 그 파일의 갱신은 같은 머신의 별도 `opencode serve`가 낸 것이다(추적한 실행이 없던 시각에도 갱신됐다). 그래서 제품은 바꾸지 않았다. 실행별 `XDG_*`를 따로 설정하는 안은 Linux에서 `HOME`의 기본값과 같은 경로라 효과가 없다. `TestEnvIsolation`이 호출자의 `XDG_*`가 자식에게 닿지 않음을 지킨다. 한계: Linux에서 OpenCode 1.19.6만 추적했고 `codeye doctor`는 같은 탐지 코드를 거치는 것을 코드로만 확인했다.
4. **CI 시간.** 바꾸지 않았다. CI 로그의 시각으로 읽으면 리눅스 job의 `go test -race ./...`는 9분(`internal/worker/review` 한 패키지가 402초이고 나머지는 130초 안에 끝난다), 그 뒤 순차 smoke가 6분, 문서 계약 단계가 2분이다. 코어 사용률은 재지 않았다. smoke를 Go 시험과 겹쳐 실행하면 시간이 줄 수 있으나 두 쪽이 모두 프로세스를 띄우고 smoke가 남은 프로세스 없음을 검사하므로 겹쳐도 안전한지는 확인하지 않았고, 확인 없이는 넣지 않는다.
5. **버전과 호환.** 보고서 생성기 25(`hypothesis_not_shipped` 한계와 `hypotheses_not_shipped`가 저장 본문과 요약을 바꾼다). 이전 리비전은 그대로 읽고 그린다. 검토 기록 schema와 요청, 검토 지침(2.10.0)은 바뀌지 않았다. schema는 `code_review.hypotheses_not_shipped`가 더해졌다.
6. **한계.** 실제 모델에서 이 선택이 시험 코드의 게시 발견 수를 줄이는지, 배포 코드의 진단이 해석에 더 들어가 가설이 늘거나 질이 바뀌는지는 측정하지 않았다. 해석 지침은 관찰의 경로 종류를 모르고(요청의 관찰에는 `path_class`가 없고 창 발췌에만 있다) 이 변경도 지침과 요청을 바꾸지 않았다. 시험 파일의 관찰이 앞서지 않는 것이 구조로 보장될 뿐 지침이 시험 파일의 가설을 덜 내게 하는 개정은 하지 않았다. 확실하지 않은 경로(소스 트리 안의 `test` 디렉터리 등)는 배포 코드로 남아 그 가설은 조치 항목이 될 수 있다.

**A66 — 소진된 보류 분할은 `spent`로 옮기고, 선정 규칙을 먼저 고정한 holdout 분할을 봉인한다.** (기록 2026-11-26) REQ-027, NFR-010과 TC-283·318에 대해 다음을 확정한다. A65까지의 제품 동작은 바뀌지 않는다. 평가 자료와 도구만 바뀐다.

1. **이유.** 프로젝트 규모 집합의 `holdout` 분할 아홉 사례는 2026-11-26에 변경 전 제품과 현재 제품의 짝 측정 한 번에 쓰여 봉인이 소진됐다. 그 분할로 하는 이후 평가는 독립 평가가 아니므로 독립 주장을 하려면 처음 보는 사례와 새 봉인이 필요하다.
2. **이름.** 새 사례가 `holdout`이다. 도구의 `--split holdout`은 그대로 봉인 분할을 가리킨다. 소진된 아홉 사례는 상태를 이름으로 하는 `spent` 분할로 옮겼다. 사례 ID(`PD-<언어>-NN`)는 바꾸지 않고, 새 사례는 언어마다 이어지는 번호를 쓴다(소진된 번호를 다시 쓰지 않는다). 날짜나 차수를 이름에 쓰지 않는다.
3. **선정은 규칙이 먼저다.** 사례를 하나도 찾아보기 전에 선정 규칙(구성·균형, 저장소·사례 형태·최근성 조건, 제외, 고정한 검색 질의와 후보 순서, 멈춤 규칙)을 [fixtures README](../fixtures/project-defects/README.md#보류-분할-선정-규칙)에 먼저 커밋했다(`d7d6f85dac4ec3e611a27f181ab12185eb28ef05`). 후보는 질의 결과 순서로 기준에 맞는 첫 후보를 쓰고, 건너뛴 이유를 코드로 기록했다. 사례 작성자(보조 에이전트)는 검토 지침·평가 결과를 읽지 않았고 CODEYE를 어떤 후보에도 실행하지 않았다. 모호한 규칙은 한 방향으로 정리해 규칙 변경 기록에 남겼다. Java 심은 사례는 1차 목록(저장소 113개)에서 슬롯 둘을 채우지 못했다고 보고 조정자가 승인한 2차 절차(별 50~8000, 질의당 100개, 형제 모듈 허용)를 2차 후보를 읽기 전에 커밋했다(`704786042b5ffacd1318e31721472b864ecd3e8a`). 2차 목록의 이름과 별 수는 커밋 전에 읽었지만 후보를 검토하지는 않았다. 이후 조정자가 결과 순서의 첫 후보 원칙을 적용해, 건너뛴 1차 후보 하나를 다른 사례가 쓰는 것과 같은 종류의 대체물로 다시 확인하게 했다. 그 후보가 첫 슬롯을 채웠고 사례 집합을 다시 봉인했다. 사례별 세부는 README의 규칙 변경 기록에 있다.
4. **봉인 digest.** 사례 파일의 `split` 값이 사례 digest에 들어가므로 이름을 옮긴 `spent`의 digest는 이전 값과 다르다. `corpus.py digest --split spent --as-split holdout`이 봉인 당시의 이름으로 다시 계산해 소진된 봉인 값(`d4cec596f2f7…`)과 같음을 `scripts/bundle_checks/docs.py`가 확인한다(`PROJECT_SPENT_SEAL`). 현재 holdout의 봉인 값과 기준 빌드(봉인 시점의 `main` 커밋)는 평가 문서의 봉인 표와 같은 파일의 `PROJECT_HOLDOUT_SEAL`·`PROJECT_HOLDOUT_BASELINE`에 있고, 표에 없으면 검사가 실패한다.
5. **등록부와 표지.** holdout 등록부는 corpus digest를 키로 하므로 새 digest로 처음부터 시작한다(이전 digest의 실행 기록은 새 holdout에 표지를 만들지 않는다). `spent` 분할의 batch에는 `split_seal_spent` 표지를 붙여 `score`가 그 비교를 독립으로 내지 않는다.
6. **구성 검사.** `validate`는 holdout이 18개이고 언어마다 3개, 종류 9/9, 같은 언어에서 범주가 다르고 범주마다 2~3개이며 두 번째 파일이 필요한 사례가 14개 이상인지 확인한다(`holdout_composition`). 분할 이름은 `dev`·`holdout`·`spent` 셋이다.
7. **채택하지 않은 안.** (가) 소진된 사례 일부를 holdout에 남기는 안은 이미 쓴 사례가 섞여 독립성을 되살리지 못해 버렸다. (나) 소진된 사례를 `dev`에 합치는 안은 조정에 쓰는 분할에 이미 평가한 사례가 섞여 두 분할의 의미가 흐려진다. (다) 사례를 기존 후보 가운데 읽어 보고 고르는 안은 선정 규칙을 먼저 고정하는 목적에 어긋난다.
8. **한계.** 독립성은 선정 규칙과 작성자의 비열람에 기댄다. 실제 수정은 2026-01-01 이후 병합으로 모델의 기억 가능성을 줄였을 뿐 없애지 못한다. 선정 질의가 제목에 "fix"가 있는 PR과 별 수가 중간인 저장소로 기운다. Java 심은 사례는 2차 절차로 의존성 없는 라이브러리 쪽으로 더 기운다. `real_fix` 네 개는 한 파일 안에서 알아볼 수 있다. 일부 사례의 검사는 프로젝트의 시험이 아니라 독립 검사이거나 외부 부품을 대체한 harness이고, 일부 프로젝트 시험은 이 노드에서 실행하지 못했다(사례마다 `verification.summary`). 규칙을 쓴 뒤 후보를 보고 정리한 해석 가운데 선정을 바꾼 것(라이선스 선언 충돌의 범위, 배포 코드 자리, 범주 판정, 검사의 대체물)은 규칙 변경 기록에 있고, 어느 하나가 뒤집히면 사례가 바뀐다. 이 분할은 아직 어떤 평가에도 쓰이지 않았다. 사례를 바꾸면 새 봉인이 필요하다.

**A105 — Go 분석기 셋은 attempt마다 한 번 정한 빌드 캐시를 함께 쓰고, 노드는 프로젝트별 캐시를 attempt 사이에 남긴다(기본 켬).** (기록 2026-12-04) REQ-018·044, NFR-009·010과 TC-560~589·596·597에 대해 다음을 확정한다. [분석기 동시 실행](EXECUTION.md#분석기-동시-실행)이 남긴 "공유 빌드 캐시로 중복 타입 검사를 없애는 것은 별도 작업"의 답이다.

1. **측정이 먼저다.** 실제 도구로 이 저장소의 두 시점과 합성 모듈을 지금 동작, attempt 안 공유, 앞 attempt가 남긴 캐시, 작은 변경 뒤로 세 번씩 쟀다. 이 저장소 이전 시점(Go 파일 285개)은 세 도구 합계가 43초에서 공유 20초, 남긴 캐시 7초가 됐다(CPU 331초에서 57초). 모든 명령의 종료 코드·stdout·stderr가 지금 동작과 같았고, 변경 전 캐시로 변경한 소스를 분석한 결과도 변경한 소스의 지금 동작과 같았다(값과 방법은 [분석기](ANALYZERS.md#go-빌드-캐시)). 그래서 기본값은 켬이다. 결과가 같고 이득이 크며, 끄는 스위치가 있다.
2. **캐시는 결과의 입력이 아니다.** 두 캐시는 항목마다 계산의 입력을 key로 쓴다(Go는 `go help cache`, Staticcheck는 소스 확인). 그래서 캐시 위치와 상태는 A97의 분석 환경 digest에 넣지 않는다. 넣으면 cold·warm이 번갈아 생략을 막는다. 도구가 바뀌면 실행 파일 정체와 시작 때 확인한 버전이 이미 key를 바꾸고, 캐시는 도구 키 디렉터리로 새로 시작한다.
3. **프로젝트마다, 노드마다다.** 다른 프로젝트의 캐시는 읽지 않는다. 표준 라이브러리 항목은 프로젝트 사이에 같은 것을 다시 만들지만, 프로젝트 사이 공유는 다른 프로젝트의 소스에서 나온 항목(export data, facts)을 같은 디렉터리에 두게 하므로 하지 않는다. 노드끼리 캐시를 옮기지 않는다. controller는 배정의 job에 `project_id`를 보낸다. 보내지 않는 controller는 결과 manifest의 새 필드를 거절하므로 그때 노드는 attempt 하나짜리 캐시를 쓰고 기록하지 않는다.
4. **저장소는 캐시를 가리키지 못한다.** 캐시 위치는 워커가 환경으로 정하고 `GOENV=off`, `GOFLAGS=` 아래에서 저장소 파일은 그것을 바꿀 수단이 없다. 분석하는 코드가 넣을 수 있는 것은 같은 입력에 대한 도구 자신의 출력뿐이다. 분석 도구만으로는 다른 프로젝트의 캐시에 닿지 못한다. 그러나 노드가 실행하는 저장소 코드(테스트·빌드 task)는 캐시를 받지 않아도 같은 OS 계정이므로 `<state>/cache/go-build/` 아래 어느 프로젝트의 캐시든 고칠 수 있고, 캐시 색인은 서명되지 않는다. 그래서 프로젝트별 배치는 보안 경계가 아니고 공유 의존성 캐시·운영자 모듈 캐시와 같은 기존 경계다. 막는 것(실행한 attempt 뒤 캐시 버리기, 별도 계정)은 소유자가 보안 강화를 정할 때 한다.
5. **쌓이지 않게 한다.** 패키지 디렉터리가 key에 들어가고 작업 사본 경로가 attempt마다 달라 프로젝트 자기 패키지의 항목은 다음 attempt에 쓰이지 않는다. 준비할 때 앞 attempt가 쓰지 않은 항목(수정 시각이 그 시작 1시간 10분 전보다 오래됨)을 지운다. 같은 프로젝트의 다른 attempt가 캐시를 쓰는 동안에는 지우지 않는다(attempt마다 공유 파일 잠금, 정리는 배타 잠금을 얻었을 때만). 빌드 캐시는 노드 `cache` 영역의 가장 낮은 순위다. 켜 둔 기능이 전에 되던 설치를 실패하게 해서는 안 되기 때문이다. 상한은 `--go-build-cache-max-bytes`(기본 10 GiB)와 `quota.cache_bytes`의 4분의 1(quota가 없으면 캐시와 남은 디스크 공간을 합한 것의 4분의 1) 가운데 작은 값이고, 영역은 quota의 90% 아래로 유지하며, 쓰지 않는 프로젝트 캐시부터(LRU) 지운다. 영역이 90% 이상이거나 quota 없이 남은 공간이 2 GiB보다 작으면 attempt는 프로젝트 캐시를 받지 않고 그 이유를 기록한다. 의존성 받기는 공간이 모자라면 먼저 에이전트에게 쓰지 않는 빌드 캐시를 지우게 하고 다시 잰 뒤에야 줄이거나 quota 실패로 끝난다. 지운 채 멈춘 디렉터리는 상한의 합에 넣지 않는다. 지우는 판단은 attempt를 아는 에이전트가 잠금 아래에서 한다. 보존 정리와 `codeye cleanup`은 A98 규칙대로 쓰는 중인지 증명하지 못하면 남긴다.
6. **기록은 구조화 값이고 참이어야 한다.** 결과 manifest의 Go 분석기 task에 `build_cache`(`scope`, `state`, `bytes_before`, attempt 범위의 이유 `reason`, 비우기를 요청한 실패 task의 `discarded`)를 남긴다. 캐시는 첫 Go task가 찾을 때 열므로 Go task가 없는 attempt는 프로젝트 캐시를 건드리지 않는다. `warm`은 정리 뒤 앞 attempt의 항목이 하나 이상 남았다는 뜻으로 코드가 아는 것만 말한다. 잠금을 쥐지 못한 attempt는 잠금 없이 프로젝트 캐시를 쓰지 않고 attempt 캐시와 이유를 남긴다(잠금 대기는 attempt 취소와 2분으로 끝난다). LLM 서술이나 한계 코드로 남기지 않는다. 한계 코드는 보고서 공백과 생략 허용 목록에 섞이고 캐시는 결과의 공백이 아니기 때문이다.
7. **채택하지 않은 안.** (가) 작업 사본 경로를 프로젝트마다 고정해 자기 패키지 항목까지 맞추는 안은 같은 프로젝트의 attempt 둘이 한 사본을 쓰게 되어 따로 다룬다. (나) `-trimpath`로 경로를 key에서 빼는 안은 진단 경로 형식이 바뀌어 파서와 결과가 바뀐다. (다) 노드 전체가 한 캐시를 쓰는 안은 3의 이유로 버렸다.
8. **손상을 이어 쓰지 않는다.** 두 캐시는 fsync하지 않고 읽을 때 출력 파일 크기만 본다. 호스트가 멈춘 뒤 크기만 맞는 파일은 그 프로젝트의 모든 다음 실행을 실패하게 한다(시험에서 재현했다). 이 브랜치 전에는 캐시가 task 하나만 살았으므로 없던 위험이다. 에이전트는 정상 종료에 부팅 ID와 함께 표시를 남기고, 시작할 때 표시가 없거나 부팅이 바뀌었으면 일을 받기 전에 모든 프로젝트 캐시를 지운다(부팅 ID가 없는 OS는 표시만 본다). 프로젝트 캐시로 실패한 Go task는 그 캐시를 다음 사용 전에 비우게 한다. 둘 다 빌드 캐시 root 밖은 건드리지 않는다.
9. **한계.** 같은 프로젝트의 attempt가 이어서 돌면 정리가 미뤄져 캐시가 그동안 커진다(상한이 잡는다). 빌드할 수 없는 프로젝트는 실패마다 캐시를 비우므로 늘 cold다. 다른 내용으로 `cache` 영역이 이미 quota의 90%를 넘은 노드에서는 프로젝트 캐시를 주지 않으므로 분석이 늘 attempt 캐시로 돈다(이유가 기록된다). 의존성 받기가 실행 중인 attempt가 쥔 캐시 때문에 공간이 모자라는 경우는 남는다. Windows에서는 다른 프로세스가 연 파일 때문에 지우지 못한 항목·캐시가 다음 차례까지 남는다. 잠금 파일은 캐시 디렉터리 밖(`locks/`)에 두어 잠금이 캐시의 이름 바꾸기·지우기를 막지 않게 한다. 이 동작은 CI의 Windows 단위 시험이 확인하고, 실제 Windows 노드와 여러 노드에서는 재지 않았다.

**A109 — PR 실행의 AI 검토는 노드가 계산한 변경 지도·지운 줄과 PR 설명을 받고, 그 밖의 요청은 바이트까지 그대로다.** (기록 2026-12-04) REQ-049와 TC-670~689·TC-710~719에 대해 다음을 확정한다.

1. **노드가 계산하고, 스냅샷 취득을 해치지 않는다.** 변경은 노드가 이미 가진 PR head의 bare 저장소에서 Git argv로 계산한다. GitHub API를 노드에서 부르지 않는다. GitHub의 patch(보고서의 변경 줄)는 그대로 두고, 모델 입력은 merge base 기준 diff를 쓴다. 계산하지 못하면 실패가 아니라 이유(`unavailable`)와 제약 `change_context_unavailable`이다. 처음 구현은 변경 단계가 취득의 context·크기 한도를 그대로 써서, base 쪽 이력이 큰 PR은 깊게 가져오기가 가져오기 한도를 넘겨 취득 전체가 `source_limit_exceeded`·`recovery_required`가 됐다(독립 검토가 재현했다). 지금은 (가) 변경 단계가 자기 제한시간(기본 2분, 취득에 남은 시간의 절반 이하)과 자기 크기 한도(계산 시작 뒤 저장소가 늘어난 양, 256 MiB와 가져오기 한도의 절반 중 작은 것)를 갖고, 걸리면 프로세스 그룹을 끝내 사라짐을 확인한 뒤 `time_budget`·`history_too_large`로 끝나며 스냅샷은 그대로 쓴다. 정리를 확인하지 못하면 다른 Git 명령처럼 `recovery_required`다. Linux가 아닌 OS는 확인 수단이 없어 한도에 걸린 변경 단계를 정리 미확인으로 본다. (나) 원격을 promisor로 표시하고 base와 깊게 가져오기를 트리 없이(`--filter=tree:0`) 하며 32·64·128·256·512만큼 늘린다. diff가 필요한 객체만 가져온다. 필터를 거절하는 원격은 크기 한도가 막는다. (다) diff는 한 번(`--raw --numstat -p -z -U0 --full-index -M -l1000`) 계산하고, patch 절은 객체 ID로 파일에 맞춘다. 형식 변경(파일↔링크·서브모듈)이 전체를 `diff_failed`로 만들던 것을 고쳐, 맞출 수 없는 절은 그 파일만 수만 남긴다. (라) hunk는 파일당 1,000개·전체 50,000개이고, 저장 파일 `change-context.json`은 쓰기와 읽기가 같은 상한(48 MiB)을 쓴다. 변경 내용이 없는 취득의 동작은 이전과 같다.
2. **바이트 동일성.** 변경 내용과 변경 지침 `change.md`는 변경 내용을 실은 PR 요청에만 든다. 다른 요청의 지침·계약·입력은 그대로이고, 예시 기록 20개 호출의 요청 digest를 기능 전에 고정한 시험이 이를 지킨다. 팩 판은 2.13.0이 되어 모든 호출의 pack digest와 판은 바뀐다(요청 바이트는 아니다. `pack.yaml`은 digest에만 든다).
3. **설명은 주장이다.** 제목·설명은 controller가 요청 때 이미 읽는 PR에서 고정한다(`body`, 8 KiB, 잘림 표시). 지침은 그 안의 지시를 따르지 않게 하지만, 보호는 플랫폼 검사다(근거 ID·범위·코드 근거·판정 근거). 자격증명처럼 보이면 싣지 않는다.
4. **지운 줄은 diff에 묶인다.** 지운 줄 발췌의 SHA-256은 diff digest이고 경로·줄은 merge base 쪽이다. 기록의 `change_context.removed_blocks`가 그 집합이고, 기록·보고서 검증이 근거와 정확히 대조한다. 지운 줄만으로는 후보가 되지 않는다(현재 코드 근거 필요). 한 기록의 블록은 64개까지이고, 조사 요청이 24개까지 싣고 검증·단서 후속 조사는 새 블록을 싣지 않으므로(인용된 것만) 넘지 않는다(컴파일 때 확인).
5. **지운 줄은 보수적으로 거른다.** 지운 줄은 head의 비밀정보 분석과 발췌 검사를 거치지 않은 글이다. 그래서 파일 단위로 다음을 모두 통과한 것만 보낸다. 지운 파일이 아니다. head 스냅샷이 읽는 파일이다(manifest에 포함됨). 비밀정보 분석이 가린 파일이 아니다. 소스이며 안전한 경로다. 그 파일의 지운 줄 전체가 올바른 UTF-8이고 `record.Sensitive`와 발췌 자격증명 검사(`sourceexcerpt.SafeExcerptText`)에 걸리지 않고, 비밀 이름에 공백 없는 8자 이상 문자열을 주는 줄이 없다. 생성된 키 모양의 값이 없다. 글자·숫자·base64 문자가 20자 이상 이어진 토큰 가운데 전부 16진수인 것, 숫자 3개·글자 6개 이상이고 글자당 엔트로피가 3.5비트를 넘는 것, 글자 16개 이상에 대문자가 30~70%이고 엔트로피가 길이에 맞춘 기준(그 길이의 최댓값보다 0.6비트 아래, 최대 4비트)을 넘는 것, 대문자 16개 이상에 소문자가 없고 3.5비트를 넘는 것, 그리고 숫자·대소문자가 섞이고 같은 길이 기준을 넘는 20자 이상의 따옴표 문자열이다. 처음 규칙은 기준을 4비트로 고정하고 16진수를 32자부터 보아, 20자 토큰의 절반 이상과 32자보다 짧은 16진수를 모두 지나가게 했다(자동 보안 검토가 지적했고 무작위 토큰으로 재서 확인했다). 지금 규칙이 놓치는 비율은 무작위 토큰 20자에서 10% 아래, 32자에서 1% 아래이고, 이 저장소의 소스 줄 가운데 걸리는 것은 0.09%에서 0.13%로 늘었다(약어가 많은 식별자와 경로). 걸리면 그 파일의 지운 줄을 보내지 않는 쪽으로 틀린다. 20자보다 짧은 값과 소문자만으로 된 값은 이 검사를 지나간다. 앞의 두 검사만으로는 Google API 키·AWS 비밀 키 모양과 비밀 이름에 준 짧은 비밀번호가 지나가는 것을 시험으로 확인해 뒤의 두 검사를 더했다. 지운 파일, head에 없거나 스냅샷이 제외한 파일의 지운 줄은 어떤 경우에도 보내지 않는다. 걸린 파일은 지운 줄을 하나도 보내지 않고 기록에 `removed_lines_withheld`와 이유 목록(`change_context.removed_withheld`)을, 보고서 변경 범위 제약에 `removed_lines_withheld:<이유>`를 남긴다. 지운 줄을 보낸 요청의 기록에는 `removed_lines_pattern_screened`(이 글은 패턴 검사만 거쳤다)를 남긴다. 패턴 검사이므로 형식을 모르는 비밀값은 지나갈 수 있다. 이 한계는 A116이 닫았다. 지금은 노드의 비밀정보 분석기가 merge base 쪽 파일을 먼저 검사하고, 위 패턴 검사는 그 뒤의 두 번째 층이다.
6. **관계는 플랫폼이 정한다.** 보고서의 `change_relation`은 기존 PR 절의 위치 범위를 옮긴 것이다(`changed_lines`→`on_changed_lines`, 변경 파일→`in_changed_file`, 나머지→`outside_change`). 지운 줄을 인용한 발견은 변경 줄로 센다. 지운 줄을 인용한 발견은 합치기(A108)에 참여하지 않는다. 합친 발견의 근거는 위치가 있어야 하므로 지운 줄 근거를 옮기면 잃기 때문이다. 합친 두 발견의 줄은 겹치지만 같지는 않으므로 관계가 다를 수 있다. 처음에는 남는 발견 자신의 위치로만 정해, 합친 발견이 변경 줄에 있어도 남는 발견이 "변경 파일의 다른 줄"로 PR 댓글 순서에서 밀렸다(독립 검토가 지적했다). 지금은 합친 발견마다 자기 근거 위치로 정한 관계(`merged_findings[].change_relation`)를 남기고, 남는 발견의 관계와 PR 절의 범위·위치는 자신과 합친 발견 중 가장 가까운 것(`on_changed_lines` > `in_changed_file` > `outside_change`)이다. 합친 발견이 정했으면 `change_relation_from`이 그 발견 ID다. 결과 댓글의 순서와 위치는 PR 절의 `items`를 따른다. 변경 줄 댓글의 자리는 이전처럼 남는 발견 자신의 첫 위치이므로, 그 위치가 diff 밖이면 결과 댓글에는 변경 줄의 발견으로 올라도 줄 댓글은 "변경 밖"으로 센다(줄 댓글 행의 짝 맞추기가 발견 자신의 위치를 쓰기 때문에 바꾸지 않았다). 읽을 때 합친 발견마다 관계가 있는지, 남는 발견보다 가까운 것이 없는지, `change_relation_from`이 같은 관계의 합친 발견을 가리키는지 본다.
7. **A97과 움직인 base.** PR 실행은 생략 대상이 아니다. 작업의 `pull_request`(base SHA·제목·설명 포함)는 분석 환경 digest에 그대로 들어가므로 base가 움직이면 입력 digest도 바뀐다. 변경 파일은 manifest 밖이라 소스 내용 digest는 바뀌지 않는다.
8. **버전과 되돌리기.** builder 33(`ChangeScopeSince`), 검토 지침 2.13.0, 기록 schema는 그대로(선택 필드 `change_context`·`change_context.removed_withheld`와 근거 종류 `removed`를 더했다). 이전 노드는 작업의 새 필드를 무시한다(엄격 해석이 아니다). 이전 controller는 검토 기록을 엄격하게 읽으므로 `change_context`가 든 기록을 거절한다. 그래서 controller가 작업의 `pull_request.change_context`로 읽을 수 있다고 알릴 때만 노드가 변경을 계산하고 기록에 싣는다. 알리지 않는 이전 controller의 작업은 이전과 같은 요청과 기록이 된다. 고정한 PR(`runs.pull_request`)에는 설명이 비어 있지 않으면 `body`(와 `body_truncated`)가 생긴다. 이전 controller는 이 JSON을 엄격한 `domain.ParsePullRequest`로 읽으므로, 되돌리면 그런 행에서 다음이 일어난다(독립 검토가 확인했다). 시작이나 반복 재시작 같은 장애는 없다. 대기 중인 그런 run은 스케줄러가 건너뛰어 대기열에 남는다. 보고서를 다시 만들거나 아직 게시하지 않은 보고서를 게시하면 고정 기록이 잘못됐다는 오류가 난다. 그 밖에 run 조회·댓글 미리보기 오류와 게시 대기 댓글이 막히는 것은 [운영](OPERATIONS.md)에 적었다. 설명이 빈 PR run과 PR이 아닌 run은 영향이 없다. 싸게 무해하게 만들 방법(이전 판이 무시하는 다른 저장 위치)은 행 형식이나 열을 바꾸는 마이그레이션이 필요해 하지 않았다. 마이그레이션은 없고, 운영 문서가 되돌리기 전의 조치(대기 중인 PR run을 끝내거나 취소, 백업 뒤 `body`·`body_truncated`를 지우는 SQL)를 적는다.
9. **하지 않은 것과 회귀 검증.** 호출 상한·역할 상한·effort·직접 읽기는 바꾸지 않았다. 변경 줄이 있는 파일을 먼저 고르는 발췌 순서와 Go 호출자·피호출자 단계는 추가하지 않았다(발췌는 이전처럼 변경 파일 안에서 고른다). 합성 회귀 집합에 PR 사례 다섯 개(P01~P05)를 더했고, 파일럿이 가짜 GitHub API와 로컬 Git mirror로 실제 PR run을 돌려 구조화 데이터로 채점한다([품질 평가](EVALUATION.md)). 이 사례는 변경 지침 작성자가 같은 날 만들었으므로 보류 평가가 아니라 개발 중에 본 회귀 집합이다. 변경 내용이 없는 요청이 같다는 것은 예시 기록의 모든 호출 digest 고정과 파일럿의 `--compare-dumps`가 확인한다.

**A116 — PR이 지운 줄은 노드의 비밀정보 분석기가 merge base 쪽 파일을 검사해 아무것도 찾지 않은 파일에서만 보내고, 패턴 검사는 그 뒤의 두 번째 층이다.** (기록 2026-12-04) REQ-049와 TC-800~819에 대해 A109의 5를 다음과 같이 바꾼다.

1. **무엇을 검사하나.** 지운 줄을 보낼 수 있는 파일(지운 파일이 아니고, 이진이 아니며, 원문을 남긴 지운 hunk가 있는 파일, `source.BaseCandidates`)의 merge base 쪽 파일 전체를 그 base 경로에 둔 scratch 트리를 검사한다. 지운 hunk만 검사하는 안은 보내는 글과 검사한 글이 같다는 장점이 있지만 버렸다. gitleaks 규칙은 같은 줄의 문맥(설정 이름, 키 이름)과 여러 줄 블록(개인 키)을 보므로, 블록의 일부만 지운 PR에서는 지운 줄만으로 형식을 알아보지 못한다. 파일 전체를 보면 그 문맥이 그대로 있다. base 쪽 blob은 diff가 이미 같은 bare 저장소에 받아 두었고, 없으면 변경 계산처럼 원격(promisor)에서 받는다(`cat-file --batch-check`로 크기를 본 뒤 `cat-file --batch`). 파일 어디에서든 탐지가 나오면 그 파일의 지운 줄은 하나도 보내지 않는다. 지운 줄 밖의 base 줄은 head에도 있으므로 head 검사가 그 파일을 이미 가리는 경우와 같은 판단이다.
2. **어떤 설정으로.** head 검사와 같은 argv(`gitleaks.ScanArgs`), CODEYE 설정(`[extend] useDefault = true`, 저장소 `.gitleaks.toml`은 읽지 않음), 보고 템플릿(규칙·파일·줄만), `--redact=100`, info 로그, 인라인 `gitleaks:allow` 무시를 쓴다. 검사 루트는 트리 자체(`.`)이고 설정·템플릿·빈 무시 디렉터리는 트리 밖 scratch에 둔다. 저장소의 `.gitleaksignore`는 적용하지 않는다. 그 항목은 head 줄의 지문이라 merge base 줄에 맞지 않고, 루트 경로의 `.gitleaksignore` 파일은 gitleaks가 글이 아니라 무시 목록으로 읽으므로 트리에 쓰지 않는다. 그래서 base 검사는 head 검사보다 엄격하다. gitleaks 기본 전역 allowlist에 걸린 경로는 gitleaks가 읽지 않으므로 그 파일은 검사하지 않은 것(`path_not_read`)으로 본다. 설정에 더하는 것은 아래 2-1의 읽음 표지 규칙 하나뿐이다.
   1. **읽었다는 증거가 있어야 깨끗하다.** gitleaks는 자기 규칙으로 파일을 말없이 건너뛴다. 기본 전역 allowlist 경로, 내용을 보고 이진·압축 파일로 판단한 파일(시험한 v8.30.1은 zip 머리를 가진 파일을 debug 로그에만 `skipping binary file`로 남기고 건너뛰며, 읽을 수 없는 파일은 아무 말 없이 건너뛰고 깨끗한 트리처럼 끝났다. NUL이 든 글은 읽었다. 크기 상한은 기본으로 없다(`--max-target-megabytes`를 주지 않는다). 큰 파일은 아래 2-2가 먼저 막는다), 열지 못한 파일, 설정된 크기 상한을 넘는 파일이다. 그래서 "탐지 없음"만으로는 "읽고 아무것도 없음"이 아니다. 검사마다 새 난수 표지(`codeyereadmark`와 16바이트 hex)를 만들어 트리의 모든 파일 끝에 한 줄로 덧붙이고(마지막 줄바꿈이 없으면 먼저 넣는다), 그 표지만 맞는 규칙 `codeye-read-mark`를 설정에 더한다. 파일은 그 표지가 그 파일의 마지막 줄 번호로 보고됐을 때만 읽은 것이고(`BaseScanRun.Read`), 표지 보고는 탐지가 아니다. 표지가 보이는 것은 gitleaks가 그 파일의 마지막 조각을 읽었다는 것뿐이다. 모든 일치를 봤다는 뜻은 아니며, 그것은 2-2가 정한다. 읽은 것으로 보이지 않은 파일은 아무 보고가 없어도 `not_scanned`(`path_not_read`)이고 지운 줄을 보내지 않는다. 다른 줄의 표지는 아무것도 보이지 않은 것이고, 트리에 없는 파일의 표지는 검사 전체를 `scan_failed`로 만든다. gitleaks의 판·로그 문구에 기대지 않는 방법이라 판이 바뀌어 건너뛰는 규칙이 늘어도 닫힌 쪽으로 끝난다. 버린 안: debug 로그의 `skipping …` 줄을 읽는 방법은 판마다 문구가 다르고 로그가 잘리면 열린 쪽으로 끝난다. gitleaks의 건너뛰기 규칙(내용 판별, 크기, allowlist)을 미리 따라 하는 방법은 판이 바뀌면 어긋난다. 저장소의 어떤 파일도 이 검사를 좁히지 않는다. 대상 파일은 변경 내용(`change-context.json`의 파일)에서만 고르고, gitleaks 설정은 CODEYE가 쓰는 `--config` 하나뿐이다. 저장소의 `.gitleaks.toml`·`.gitleaksignore`나 다른 저장소 설정 파일은 대상 선택에도 설정에도 쓰이지 않고, 트리에 들어간 `.gitleaks.toml`은 명시한 `--config`가 앞선다. 결과 파일은 스냅샷 옆 `change-base-scan.json`이고 작업 디렉터리 `base-scan/`은 검사 뒤 지운다. 지우지 못하면 base 글이 스냅샷 옆에 남지 않도록 취득이 `source_unavailable`로 실패하고, 취득의 정리가 root째 지운다. 정리를 확인하지 못한 경우(`recovery_required`)만 트리가 취득 root 안에 bare 저장소와 함께 `recovery-required` 표지와 남는다. 이것을 자동으로 지우는 코드는 없고, 운영자가 복구할 때 그 root를 지운다. 남는 한계: 표지는 마지막 조각을 읽었음을 보일 뿐 모든 규칙이 그 파일에 적용됐음을 보이지는 않는다(규칙별 경로 allowlist는 그 규칙만 끈다). 이것은 head 검사와 같은 한계다.
   2. **한 조각에 드는 파일만 깨끗할 수 있다.** gitleaks 8.30.1은 파일을 조각으로 읽는다(`sources/file.go`, `common.go`). 열린 파일에서 한 번에 100,000바이트(`defaultBufferSize`)를 읽고, 빈 줄(줄바꿈 두 개)이 나올 때까지 최대 25,000바이트(`maxPeekSize`)를 더 읽는다. 그 안에 빈 줄이 없으면 거기서 자르고 나머지는 다음 조각이다. 다음 조각은 `bufio`에 남은 바이트만으로 짧아질 수도 있다. 조각의 경계에 걸친 일치는 보고되지 않는데, 표지는 마지막 조각에 있으므로 그 파일은 "읽었고 깨끗함"이 된다. 실제 도구로 재현했다: 빈 줄 없는 125,051바이트 Go 파일에서 125,000바이트 자리에 걸친 자격증명은 보고되지 않았고 표지는 보고됐다(`TestRealGitleaksCutFileIsNeverClean`). 그래서 표지를 더한 크기가 100,000바이트 이하인 파일만 쓴다. 표지 줄은 많아야 48바이트(줄바꿈, `codeyereadmark`와 hex 32자, 줄바꿈)이므로 base 파일은 99,952바이트(`gitleaks.Analyzer.MaxFileBytes`, `source.BaseScanner.MaxFileBytes`)까지다. 더 큰 파일은 트리에 쓰지 않고 `not_scanned`(`size_budget`)이며 지운 줄을 보내지 않는다. 이 크기의 파일은 한 조각이다. gitleaks는 압축 형식을 이름으로만 판별하므로(`archives.Identify`의 stream이 nil이다) 첫 읽기 전에 아무것도 읽지 않는다. 첫 `Read`는 `bufio` 버퍼(4,096바이트)보다 큰 대상이므로 열린 파일에서 바로 읽고, 로컬 정규 파일은 끝이 아니면 요청한 만큼 돌려준다. 그 뒤의 엿보기는 EOF에서 멈춘다. 이 가정이 깨지는 파일 시스템(짧게 읽기를 돌려주는 네트워크 파일 시스템)이면 일치를 놓칠 수 있다. 노드의 scratch는 로컬 디스크를 전제한다. 방어로, 표지를 더한 크기가 100,000바이트를 넘는 파일은 표지가 보고돼도 읽은 것으로 보지 않는다. 판마다 조각 크기가 다를 수 있으므로 시험한 판(8.30.x)이 아닌 gitleaks의 트리 검사는 `scan_failed`다. 그런 노드에서는 지운 줄을 보내지 않는다. 표지 자체가 경계에 걸리면 표지가 보고되지 않아 `path_not_read`가 된다(닫힌 쪽). 한 조각 파일에서는 일어나지 않는다. 버린 안: 큰 파일을 겹치는 조각으로 나눠 검사하는 방법은 가장 긴 규칙 일치의 길이를 증명할 수 없어서(개인 키 블록 등) 쓰지 않았다. 파일마다 표지 보고가 한 줄씩 늘어 보고가 4 MiB를 넘으면(1 KB가 넘는 경로의 파일이 수천 개인 PR) 검사 전체가 `size_budget`이 되어 지운 줄을 보내지 않는다. 읽을 수 없는 파일의 시험은 root로 돌면 건너뛴다.
3. **어디서 도나.** 노드의 소스 취득 안에서, 변경 내용을 계산한 뒤 bare 저장소를 지우기 전에 한다. 이 안을 고른 이유는 셋이다. base blob이 그때만 있다. 취득은 자기 예산을 가진 단계를 실패 없이 끝내는 장치(변경 계산의 `runChange`)가 이미 있다. 결과가 스냅샷 옆에 남아 고정 재시도가 같은 판단을 읽는다. 버린 안: (가) head의 gitleaks task 안에서 검사하면 그 실행이 제한시간에 걸렸을 때 워커가 task 전체를 실패로 바꿔(`verifyTaskResult`) head 결과까지 잃고, 그때는 bare 저장소도 없다. (나) 검토 역할 task 안에서 하면 같은 이유로 필수 역할이 실패하고 역할마다 다시 검사한다. (다) 새 분석 task는 검토의 비밀정보 선별(`screenSecrets`)이 비밀값 task의 결과를 head 결과로 읽고, 보고서의 task 목록과 판정이 바뀐다. gitleaks는 노드의 실행기(executor)로 argv, cwd(트리), 명시 환경(도구 디렉터리 하나인 PATH, `LANG`), 제한시간, 출력 상한을 주고 실행한다. 사용자 값은 argv에 이어 붙이지 않는다(경로는 트리 안 파일일 뿐 argv에 없다). 개별 프로세스는 journal에 따로 적지 않고 취득 intent가 감싼다(취득의 git 프로세스와 같다). 노드는 작업의 분석 handler에서 비밀정보 분석기를 찾는다(`analysis.TreeScannerOf`, 관리형 워커가 작업마다 고른 도구).
4. **예산.** 자기 제한시간(기본 1분, 취득에 남은 시간의 절반 이하, 1초보다 적으면 하지 않음)이 base blob 읽기와 gitleaks(`version`과 검사)를 함께 묶는다. 크기 한도는 base 글 합 64 MiB와 파일마다 스냅샷의 파일 상한, base blob을 받으며 저장소가 늘어난 양(변경 계산과 같은 256 MiB와 가져오기 한도의 절반 중 작은 것), gitleaks 보고 4 MiB다. 넘은 파일 또는 그 뒤의 모든 파일은 `size_budget`·`time_budget`으로 검사하지 않은 것이 되고, 취득은 그 스냅샷으로 끝난다. 취득이 늦어지는 것은 이 예산까지다(보통 1초 아래).
5. **정리 확인.** gitleaks가 제한시간에 걸리면 실행기가 프로세스 그룹(Linux)·Job Object(Windows)를 끝내고 비었음을 확인한다. 확인되면 `time_budget`이고 스냅샷은 그대로 쓴다. 확인되지 않으면 변경 단계와 같이 취득이 `recovery_required`이고 검사 트리를 남긴다. base blob을 읽는 Git 단계는 변경 계산과 같은 방식이다(Linux가 아닌 OS는 한도에 걸린 Git 단계를 정리 미확인으로 본다).
6. **보내지 않는 경우와 코드.** 판단 순서는 구조(지운 파일, head에 없음, head 검사가 가린 파일, 소스가 아님) → merge base 검사 → 패턴 검사(`record.Sensitive`, 발췌 자격증명 검사, 비밀 이름 대입, 생성된 키 모양)다. 분석기가 찾았으면 `base_secret`, 검사하지 못했으면 `base_not_scanned`다. 검사하지 못한 이유는 `tool_not_configured`(노드에 gitleaks가 없음), `time_budget`, `size_budget`, `blob_unavailable`, `path_not_read`(gitleaks가 읽지 않는 경로이거나 읽음 표지가 보고되지 않은 파일, 2-1), `scan_failed`(종료 코드·보고·트레일러가 맞지 않거나, 시험된 판이 아니거나, 주지 않은 파일을 보고함), `not_recorded`(결과가 없거나 깨진 고정 스냅샷)이다. 어떤 이유든 "그냥 보낸다"는 없다. 검증·단서 후속 조사가 앞 기록의 지운 줄 블록을 다시 읽을 때도 그 파일의 판단이 깨끗하지 않으면 읽지 않는다.
7. **남기는 것.** 노드는 스냅샷 옆 `change-base-scan.json`(manifest 밖, change digest에 묶임)에 파일마다 `clean`·`flagged`(규칙과 base 줄)·`not_scanned`(이유)를 남긴다. 값, 일치한 글, 열, 엔트로피는 어디에도 없다. 검토 기록의 `change_context.base_scan`은 그 수다(분석기, 파일, 찾은 것 없음, 찾음, 탐지, 검사하지 못함, 그 이유). 그리고 찾은 파일의 앞 20개를 base 경로와 규칙 ID(파일마다 8개까지)로 적는다(`flagged_files`). 값과 줄은 적지 않는다. 지운 줄을 담은 기록은 쓸 때 `removed_lines_secret_scanned`를 더한다. 요청을 다 만든 뒤 더하므로 검증·단서 후속 조사 요청의 `limitations`는 바뀌지 않는다. `removed_lines_pattern_screened`는 "패턴 검사를 거쳤다"는 뜻으로 계속 남기고, 이전 노드의 기록처럼 `removed_lines_secret_scanned`가 곁에 없으면 비밀정보 분석기가 검사하지 않은 글이다. 기록 검증은 수가 맞는지, 이유가 닫힌 목록인지, `removed_lines_secret_scanned`가 깨끗한 검사와 지운 줄 블록 없이 오지 않는지 본다.
8. **보고서에는 발견이 아니라 변경 범위의 제약과 수로.** merge base 쪽에서 찾은 자격증명은 이력에 있었던 것이다. 그래도 head 발견으로 내지 않는다. 발견은 스냅샷 위치와 blob에 묶이는데 base 줄은 스냅샷에 없다. PR이 지운 것을 그 PR의 결함으로 셀 수 없다. 검사 범위는 지운 줄을 보낼 수 있던 파일뿐이라 이력 전체의 비밀값 감사가 아니고, 부분 범위를 보안 발견으로 내면 그 밖은 깨끗하다고 읽힌다. base 브랜치 자체의 분석은 head 검사로 이미 그 값을 잡는다. 대신 `pull_request.change.base_scan`이 같은 수와 찾은 파일의 base 경로·규칙 ID를, 제약이 `removed_lines_withheld:base_secret`·`removed_lines_withheld:base_not_scanned`를 보인다. 세 렌더러와 웹은 이것을 "head의 발견이 아님, 값과 줄은 기록하지 않음, 저장소 이력에 남아 있을 수 있음"과 함께 적고, 검사하지 못한 이유는 코드가 아니라 문구로 적는다. 이력에 남은 자격증명을 교체할지는 사람이 이 수를 보고 판단한다. 줄은 노드 파일에만 있다. 한 run에 이전 노드의 기록(지운 줄을 보냈지만 `removed_lines_secret_scanned`가 없음)이 섞이면 변경 범위는 `removed_lines_secret_scanned`를 적지 않는다. 지운 줄을 보낸 모든 기록이 그것을 가질 때만 적는다.
9. **판 차이와 되돌리기.** controller는 작업의 `pull_request.removed_scan`으로 이 기록을 읽을 수 있다고 알린다. 알리지 않는 이전 controller의 작업이면 노드는 검사하지 않고 지운 줄을 하나도 보내지 않으며, 그 controller가 읽는 형태(`removed_lines_withheld`, 이유 없음, `base_scan` 없음)로 남긴다. 이전 노드는 새 필드를 무시하고 이전처럼 패턴 검사만 거친 지운 줄을 보내며, 새 controller는 그 기록을 읽는다. 새 controller를 이전 판으로 되돌리면 이전 controller가 기록을 엄격하게 읽으므로 `base_scan`이나 새 이유가 든 기록의 run은 보고서를 다시 만들 수 없다(A109 8과 같은 종류). 마이그레이션은 없다. 보고서 생성기는 33 그대로다. 같은 기록은 같은 보고서가 되고, 새 필드는 새 기록에만 있다. 검토 기록 schema 판도 그대로다(선택 필드와 닫힌 목록의 값을 더했다).
10. **요청 바이트.** 변경 내용이 없는 요청과 PR이 아닌 요청은 그대로다(`TestRequestsWithoutChangeContextKeepTheirBytes`). 지운 줄을 실은 요청도 그 파일의 검사가 깨끗하면 이전과 같은 블록과 같은 제약 문자열이다. 합성 PR 사례 P01~P05를 이전 빌드(main `6955a8c9`)와 이 빌드로 실제 gitleaks·staticcheck·errcheck와 가짜 모델에 건식 실행해 `--compare-dumps`로 비교했다. 요청 10건과 10건이 바이트까지 같았고(실행마다 다른 ID와 날짜 줄만 정규화), 이 빌드의 기록은 다섯 사례 모두 지운 줄 파일을 gitleaks가 `clean`으로 검사했다(P05는 30개). 그래서 유료 회귀 실행은 필요하지 않다. 검토 지침(`prompts/review/`)은 바꾸지 않았다.
11. **남은 한계.** gitleaks도 모르는 형식의 비밀값은 여전히 지나갈 수 있고, 그것을 패턴 검사가 두 번째 층으로 막는다. gitleaks가 없는 노드에서는 PR의 지운 줄이 하나도 모델에 가지 않는다(검토는 변경 지도·hunk·설명으로 한다). 운영자가 gitleaks를 설정하면 풀린다. 기본 allowlist 경로(`vendor/` 일부, `node_modules`, lock 파일 등)와 gitleaks가 이진으로 보고 건너뛴 파일의 지운 줄도 보내지 않는다(2-1). 파일 단위 판단이라 base 파일 어디의 탐지든 그 파일의 지운 줄 전부를 막는다.

**A108 — 다른 검토 범위가 같은 결함을 적은 AI 검토 발견은 보고서가 구조 필드로만 하나로 합치고, 합친 발견을 잃지 않게 남긴다.** (기록 2026-12-04) REQ-010·011·012·013·028·029·048과 TC-630~644에 대해 다음을 확정한다. 모델에 보내는 것(검토 지침, 요청 구성, 역할 상한)은 바꾸지 않았다.

1. **원인.** 보고서에는 검토 범위(전체 조사, 모듈 묶음 `sNNN`, 분류 slot `tNNN`)마다 그 범위의 verify가 판정한 후보가 발견으로 들어가고, 범위 사이에서 같은 결함을 합치는 단계가 없었다. fingerprint는 묶음 키이고 모델 후보의 식별은 인용 경로·심볼과 원인 분류로 정해져 같은 결함의 두 후보도 인용한 줄이 다르면 다른 값이 된다. 측정(빌드 `7bfd3bdc`, 같은 18개 프로젝트, 세 구성)에서 판정자가 같은 보고서의 다른 발견과 중복이라고 본 모델 발견은 기본 196건 중 10건, 역할별 effort 218건 중 8건, effort와 모델 직접 읽기 226건 중 37건이었다. 직접 읽기의 37쌍 가운데 28쌍은 전체 조사와 묶음 조사(또는 두 묶음)의 조사 후보이고 두 verify가 각자 근거 있음으로 판정했다(각 verify는 자기 범위의 후보만 본다). 판정 묶음까지 센 이런 쌍 28개 모두 묶음 후보가 인용한 줄이 전체 조사가 받은 발췌와 겹쳤고, 두 후보가 함께 인용한 줄은 모두 한쪽 이상에서 직접 읽기로 받은 범위였다. 나머지 9쌍과 기본·effort 구성의 18쌍은 도구 진단 분류(또는 해석)의 후보와 조사 후보, 또는 분류 후보끼리였다. 같은 verify 호출이 둘 다 본 쌍은 기본 3, effort 3, 직접 읽기 2쌍이었다. 중복 쌍의 fingerprint가 같은 경우는 직접 읽기의 13쌍뿐이었다.
2. **규칙 후보와 측정.** 판정자의 중복 쌍(같은 판정 묶음에 든 쌍 포함)을 맞게 합친 것으로, 다른 판정 묶음의 두 발견을 합친 것을 잘못 합친 것으로 셌다. 모두 범주가 같고 다른 검토 범위의 두 발견에 대해 수는 판정자의 중복 쌍 가운데 합친 쌍/전체와 잘못 합친 쌍이다. (가) 첫 인용 범위가 겹침: 기본 4/10·잘못 0, effort 4/8·잘못 4, 직접 읽기 25/37·잘못 3(범위를 따지지 않으면 잘못이 effort 7, 직접 읽기 9). (나) 인용 줄의 겹침이 합집합의 2/5 이상이고 검증 상태가 같음(분류·해석 후보 포함): 기본 1/10·잘못 0, effort 2/8·잘못 1, 직접 읽기 23/37·잘못 0. (다) (나)를 조사 후보끼리로 한정: 기본 0/10, effort 0/8, 직접 읽기 20/37·잘못 0. (라) fingerprint가 같고 첫 인용 범위가 겹침: 직접 읽기 9/37·잘못 0, 다른 구성 0. (가)의 잘못 합친 쌍을 구조로 보면 한 함수를 넓게 인용한 서로 다른 결함(같은 함수의 다른 조건·다른 실패 경로)이었다. (나)가 잘못 합친 한 쌍은 같은 함수의 다른 원인(처리하지 않은 예외와 검사하지 않은 빈 경로)이었다.
3. **채택: (다)에 두 번째 키를 더한 것.** 처음 채택한 (다)는 후보가 인용한 근거의 줄을 비교했는데, 그 근거가 플랫폼이 보낸 여러 줄 창을 통째로 인용한 것이면 두 후보가 같은 창의 다른 줄을 말해도 합칠 수 있었다(독립 검토가 지적했다). 그래서 비교하는 줄을 **후보가 스스로 좁혀 인용한 줄**(검토 기록의 `origin: cited`, 그리고 한 줄짜리 발췌를 통째로 인용한 그 줄. 범위가 발췌와 같으면 기록은 발췌 자체를 남기므로 한 줄 발췌는 그 줄을 가리킨 것과 같다)로 바꿨다. 여러 줄 창을 통째로 인용한 것은 세지 않고, 그런 인용만 있는 후보는 합치지 않는다. 같은 자료(조건에 맞는 쌍: 기본 중복 아닌 11, effort 중복 아닌 61, 직접 읽기 중복 28과 중복 아닌 56)로 두 번째 키의 후보를 쟀다. 수는 직접 읽기의 중복 쌍 28 가운데 합친 쌍과 잘못 합친 쌍(세 구성 합), 그리고 중복 아닌 쌍 128개가 모두 같은 발췌 창 하나를 인용했다고 놓았을 때 합치게 되는 수다. 기존 규칙: 22·0, 같은 창이면 128/128. (a) 기존 규칙에 좁힌 줄이 겹칠 것을 더함: 22·0, 5/128. (a2) 좁힌 줄만의 겹침이 합집합의 2/5 이상: 22·0, 0/128. (b) fingerprint basis의 심볼을 함께 가질 것: 0·0(이 자료의 조건에 맞는 쌍은 모두 심볼이 비어 있다), 0/128. (c) 두 인용 줄 수의 상한: 10줄 0·0과 0/128, 20줄 1·0과 4/128, 30줄 4·0과 17/128, 40줄 5·0과 40/128, 60줄 9·0과 72/128(중복 쌍의 인용 줄 수는 17~154줄이다). (a2)를 택했다. 이 자료에서 조건에 맞는 쌍의 후보 근거는 모두 좁힌 인용이어서 (a2)가 합치는 쌍은 기존 규칙과 하나도 다르지 않았고(156쌍 중 차이 0), 같은 창을 공유한다는 가정에서도 다른 결함을 합치지 않은 유일한 후보였다. 판정자가 중복이라고 하지 않은 쌍의 겹침은 가장 높은 것이 0.19로 기준 0.4와 떨어져 있다. **기준(2/5)과 두 번째 키는 모두 이 18개 프로젝트에서 정하고 같은 자료로 잰 것(표본 안)이다. 다른 자료에서의 재현율과 잘못 합침은 재지 않았다.** 두 번째 키 때문에 합칠지는 플랫폼의 발췌 창이 아니라 모델이 고른 줄 범위에 달려 있다. 모델이 줄을 좁히지 않으면 같은 결함도 합치지 않고, 모델이 같은 줄을 좁혀 가리킨 다른 결함은 합칠 수 있다. 심볼 키는 이 자료에서 쓸 수 없었다. 생성기의 규칙은 [보고서](REPORT.md#같은-결함의-검토-결과-합치기)에 있다. 합치는 판단은 경로·좁힌 줄 범위·근거 종류·범주·검증 상태·판정·범위로만 하고 제목·문장은 쓰지 않는다. 좁힌 줄은 생성할 때 검토 기록에서 읽고 보고서에 저장하지 않으므로 저장 리비전에서는 다시 합치지 않는다.
4. **효과(같은 저장 보고서로 다시 셈).** 저장된 보고서 54개의 발견에 이 규칙을 그대로 적용했다(모델 호출 없음. 두 번째 키를 더한 규칙도 합치는 쌍이 같아 수가 같다). 직접 읽기 구성은 모델 발견 226건이 206건, 전체 발견 1,052건이 1,032건, 조치 항목 159건이 141건이 됐고, 판정자의 중복 37건 가운데 20건이 없어졌다. 중복이 가장 많던 보고서 둘은 12건 중 7건, 8건 중 5건이 없어졌다. 기본·effort 구성은 아무것도 합치지 않아 바뀌지 않는다(남은 중복 10건·8건은 모두 분류·해석 후보가 낀 쌍이다). 합친 20건은 모두 판정자의 중복이었다. 직접 읽기에서 남은 17건은 분류 후보가 낀 9건과, 범주가 다르거나 겹침이 기준 아래인 조사 후보 8건이다.
5. **남는 발견과 잃지 않는 것.** 심각도가 높은 쪽, 같으면 발견 ID가 앞서는 쪽이 남아 호출 순서가 결과를 바꾸지 않는다. 남는 발견은 범위마다 하나까지 받는다(같은 범위의 두 후보는 모델과 verify가 나눈 것이다). 남는 발견의 필드는 하나도 바꾸지 않는다. 처음에는 합친 발견의 근거를 남는 발견의 `evidence`·`counterevidence_ids`·위치에 더했는데, 그러면 남는 발견의 근거 수·"외 N곳"·고칠 요청·SARIF 관련 위치·원문 없는 인용 안내가 그 발견의 verify가 보지 않은 근거로 그려지고, 합친 발견의 문장은 보고서에서 사라졌다(독립 검토가 지적했다). 지금은 합친 발견마다 `merged_findings`에 ID·task·제목·조건·영향·심각도·근거 항목(ID·종류·스냅샷 위치·blob)·반대 근거 ID·fingerprint와 basis를 따로 두고(lead_refinement의 원래 제목처럼 모델 서술이며 코드 미포함 내보내기에서는 생략 문구, 생성할 때 발견 문장과 같은 정책), 세 렌더러와 웹은 이것을 남는 발견 아래 닫힌 펼침 "같은 결함으로 합친 다른 검토 범위의 결과 N건"으로 보인다. 코드 분석 절의 `merged_findings`가 합친 수이고 보고서와 웹이 한 줄로 적는다. 검증 상태가 같은 것만 합치므로 합쳐서 상태가 올라가지 않는다. 판정(게시 시점 판정과 version)이 다르면 합치지 않아 사람의 판단이 다른 발견에 숨지 않는다.
6. **비교·추세·판정·이슈·PR 댓글.** 비교는 합친 발견의 fingerprint를 그 보고서의 발생으로 세어(위치는 합친 발견 자신의 첫 근거), 실행마다 남는 쪽이 바뀌어도, 생성기 31 리비전과 비교해도 두 식별이 유지된다. 판정이 한 발견에만 적용되는지 세는 수(생성기의 게시 시점 판정은 합치기 전에 정하고, 현재 판정 겹침은 `FingerprintOccurrences`)는 합친 발견을 포함한다. 합친 발견의 fingerprint에 걸린 검토는 비교 응답의 `findings[].merged[]`로 그 펼침 항목에 보이고 남는 발견에는 적용하지 않는다. 남는 발견의 현재 판정과 집계(`summary.current`)는 자기 검토로만 정한다. 그래서 이전에 따로 실렸을 때 사람이 숨긴 발견이 합쳐지면 그 결함은 남는 발견의 판정대로 집계된다(숨긴 판단이 다른 발견을 숨기지 않는다). 남는 발견의 식별에 이슈가 없으면 합친 발견의 이슈를 남는 발견에 보이고(A94의 연결을 잃지 않는다), 둘 다 있으면 각자 보인다. pull request 줄 댓글은 남는 발견에 댓글을 달 때 합친 발견마다 그 fingerprint의 다음 ordinal로 행을 함께 잡고 댓글에 그 표지를 넣어 같은 댓글로 기록한다. 그래서 다음 실행에서 합치기가 풀려도(같은 fingerprint의 두 발생이 되어도) 다시 달지 않는다. 남는 발견의 행이 없으면 합친 발견의 fingerprint로 이전 행을 찾는다(그 fingerprint의 발견이 직접 있으면 그쪽이 먼저). 마이그레이션 0022와 행의 스키마는 바꾸지 않았다. 추세의 조치 항목은 합친 수만큼 줄므로, 추세 점에 `report.merged_findings`를 싣고 화면은 그 점의 조치 항목 옆과 표 위에 세는 방식이 바뀌었다고 적는다. 새로 생긴 것·해결된 것은 영향이 없다.
7. **버전과 호환.** 같은 입력이 다른 보고서가 될 수 있으므로 생성기 32다. 생성기 31 리비전은 `testdata/builder31`의 고정 출력 그대로 열리고 그려진다(A107). 읽을 때는 `merged_findings`의 구조만 보고, 이 규칙으로 더 합칠 것이 없는지는 생성할 때만 확인하며 그 규칙은 바꿔 시험하는 규칙(`rules.fold`)이다. 바뀐 것은 controller의 보고서 생성기와 비교·판정·댓글뿐이고 워커 기록과 요청은 그대로이므로 노드와 controller의 버전이 달라도 문제가 없다. 마이그레이션은 없다. schema에 `findings[].merged_findings`와 `code_review.merged_findings`(생성기 32 이상)를, OpenAPI에 비교 응답의 `findings[].merged`와 추세 점의 `report.merged_findings`를 더했다. 같은 브랜치에서 고친 것이고 생성기 32를 낸 적이 없으므로 생성기는 32 그대로다.
8. **채택하지 않은 안과 남은 일.** (가) verify 앞에서 후보를 합치는 안은 verify 입력을 바꾸므로 유료 회귀 측정 없이는 하지 않는다. (나) 제목·문장 유사도는 구조 필드가 아니므로 쓰지 않는다. (다) 분류·해석 후보가 낀 중복(직접 읽기 9건, 기본 10건, effort 8건)은 진단 한 줄만 인용한 후보와 함수를 넓게 인용한 후보라 겹침이 낮고, 겹침으로 잡으면 다른 결함을 함께 합쳤다(2의 (가)·(나)). 근본 원인은 입력 쪽이다. 묶음 조사가 전체 조사가 이미 받은(또는 직접 읽은) 코드를 다시 읽고, 분류 slot이 조사 후보를 모른다. 이를 바꾸는 것(묶음 범위에서 직접 읽은 범위 빼기, 분류 요청에 조사 후보 알리기, 범위 사이 verify)은 모델 입력의 변경이라 소유자의 결정과 회귀 측정이 필요하다. 추세가 합치기 시작한 점을 표시만 하고 그 전 점을 다시 세지는 않는 것, 모델이 줄을 좁히지 않은 같은 결함을 합치지 못하는 것은 남은 한계다(로드맵 후보).
