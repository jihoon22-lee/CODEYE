# 결정 기록

확정된 제품 결정(D), 설계 기본안과 구현 결정(A), 결정을 바꾸는 절차를 모은다. ID는 바꾸지 않는다. 각 결정은 영향 받는 요구 ID([요구사항](REQUIREMENTS.md))와 수용 시험 ID([시험](TESTING.md))를 적는다.

날짜: A11~A13의 날짜는 원래 결정 기록의 날짜다. A14 이후의 날짜는 결정을 처음 기록한 커밋의 날짜(기록일)다.

**차례**: [제품 결정](#제품-결정) · [설계 기본안](#설계-기본안) · [기반·진단·개발 저장소](#기반진단개발-저장소) · [저장과 API](#저장과-api) · [소스와 실행](#소스와-실행) · [노드 프로토콜](#노드-프로토콜) · [한 머신의 서비스 운영](#한-머신의-서비스-운영) · [여러 노드와 운영 수용](#여러-노드와-운영-수용) · [진행 단계 기록](#진행-단계-기록) · [분석 단계](#분석-단계) · [분석기](#분석기) · [모델 연결과 호출](#모델-연결과-호출) · [품질 평가](#품질-평가) · [보고서](#보고서) · [계정과 권한](#계정과-권한) · [폐쇄망 배포](#폐쇄망-배포) · [지운 기능의 결정](#지운-기능의-결정) · [변경 절차](#변경-절차)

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
| D12 | 모델 작업마다 별도 지침과 입출력 계약을 둔다 | 환경·문서의 사실 수집, 코드 후보 조사, 도구 관찰 해석과 반증을 각각 평가할 수 있게 한다. 지금은 단계마다 지침과 결과 양식이 있다(D14). [분석 단계 실행](EXECUTION.md#분석-단계-실행) |
| D13 | 프로젝트마다 실행 단계를 시각적으로 표시한다 | 목록에서 현재 작업을 구분하고 상세에서 미실행·실패·재시도를 설명한다. [보고서와 화면](REPORT.md) |
| D14 | 분석 지침이 제품의 중심이다. 모든 분석이 같은 열세 단계를 거치고 같은 결과 양식을 채운다 | 모델과 세션마다 분석 방식이 달라지는 것을 없앤다. 플랫폼은 지침을 실행하고 보여 주는 수단이다. 단계 수는 늘리지 않고 새 검사는 맞는 단계 안에 넣는다. [분석 단계](REQUIREMENTS.md#분석-단계) |
| D15 | 모델이 원본과 떨어진 작업 사본에서 직접 실행한다. 웹·앱 실행과 QA, 부하 테스트까지가 최종 목표다 | 읽기만 해서는 구현 수준과 실제 동작을 알 수 없다. 아직 하지 못하는 단계도 결과에서 빼지 않고 못 함과 이유로 남긴다. [분석 단계](REQUIREMENTS.md#분석-단계) |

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

**A11 — 첫 실행 기반의 경계.** (2026-11-17) REQ-004/026/030, NFR-001/006에 대해 버전·접근·인증 query의 실측과 미검증 능력을 분리한다.

- 실행 기반의 첫 구성은 doctor와 로컬 진단 파일 뷰어다. 저장 계층과 인증 API 없이 동작하는 임시 in-memory run API를 두지 않는다.
- `start`를 정적 데모 서버 의미로 쓰지 않는다. 지금의 `start`는 개인 모드 supervisor다(A32).
- 진단 schema·예시·validator와 TC-36~39가 이 경계를 고정한다. 상세 근거는 [운영](OPERATIONS.md)을 따른다.

**A12 — 모델 사용량과 선택.** (2026-11-17) 개인 PC의 OpenCode 무료 모델 한도를 보존하도록 doctor는 모델을 호출하지 않는다.

- 실요청 확인은 명시적인 `codeye model probe`로만 한다.
- 기본 OpenCode 방향(D10)을 유지한다.
- Codex/Claude Code는 명시적으로 고르는 어댑터 후보다. 넣으려면 workspace·권한·구조화 출력·취소 계약을 따로 검증한다.
- 동일 연결 방식이나 무료 한도를 가정하지 않고 자동 fallback을 추가하지 않는다.

**A13 — 개발 저장소의 CI 범위.** (2026-11-17) PR 검증 요청에 따라 CODEYE 자체의 단위·DB 통합·웹·계약 테스트를 GitHub Actions에서 실행한다.

- D02/REQ-032의 비목표는 분석 대상의 기존 CI 연결·수집·워크플로 생성 기능이다. 제품을 개발하는 저장소의 자동 테스트를 금지한다는 뜻이 아니다.
- 제품 기능·분석 프로필·완료율 분모는 변경하지 않는다.
- CI는 모델 credential·모델 호출·배포 없이 read-only 저장소 권한으로 실행한다.
- Windows runner 단위 시험은 Windows 11의 NativeExecutor·DB·전체 플랫폼 수용 시험을 대체하지 않는다.
- 실행 범위는 [시험](TESTING.md)에 있다.

**A52 — 검토 기준은 하나만 두고, 이름에 세대 표시를 두지 않는다.** (기록 2026-11-20) REQ-010/011/013/027, NFR-007/010에 대해 다음을 확정한다.

1. **지침 하나.** 분석 지침은 `prompts/guide` 한 벌이다. 노드, 프로젝트, 실행마다 고르는 설정을 두지 않는다.
2. **이름은 기능으로.** 디렉터리·Go 패키지·예시·파일·schema `$defs`·코드 식별자에 팩 세대나 작업 단계를 나타내는 표시를 쓰지 않는다.
3. **표시 검사.** `scripts/bundle_checks/docs.py`가 추적하는 모든 텍스트 파일의 내용과 경로에서 팩 세대·작업 단계 표시를 찾으면 실패한다. 외부 계약의 버전(`/api/v1`, upstream 경로, 모듈 버전, 분석기 형식 ID, `schema_version` 값)은 허용한다.

## 저장과 API

**A14 — 저장 불변조건.** (기록 2026-11-18) pgx/v5 5.13.0과 내장 SQL migration을 사용한다.

- migration은 명시적 `codeye migrate`로만 실행하고 checksum·동시 적용·rollback을 검증한다. 개인 모드의 관리형 PostgreSQL은 `up`·`start`가 사본을 쓴 뒤 적용한다(A38).
- attempt는 leased/recovery_required/released, cleanup은 pending/uncertain/confirmed다.
- 만료/불확실 cleanup은 소유 슬롯을 유지하며 확인 후 failed로 정리한다.
- 명시적 failed/cancelled 재시도는 보관 snapshot과 확인된 cleanup만 허용한다.
- 동일 완료 receipt 재전송은 새 결과를 게시하지 않는다.
- event sequence와 entity version을 구분하고 task_executions로 재시도 전 이력을 보존한다.
- 성공 보고서 게시 게이트(A09)와 자원 admission(A18)은 이 저장 계층 위에 있다.
- 오류·호환·migration 세부는 [아키텍처](ARCHITECTURE.md)를 따른다.

**A15 — 개인 모드 인증.** (기록 2026-11-18) loopback 전용 `codeye serve`를 제공한다.

- controller+agent를 함께 띄우는 `start`는 별도 supervisor 명령이다(A32에서 구현).
- CLI에서 발급하는 일회용 launch link는 0600 파일에 저장하며 DB에는 token hash만 보관한다. `codeye up`·`open`은 터미널에 출력한다(A38).
- 세션 cookie·same-origin Host/Origin·CSRF를 강제하고 비구성원은 404로 존재를 숨긴다.
- migration 0002는 forward migration이며 배포/doctor에서 자동 적용하지 않는다.
- source 접근은 declared_unverified이고 worker 연결 전 queued를 성공으로 바꾸지 않는다.
- 브라우저 CSP 호환을 위해 JSON validator는 빌드 시 생성한다.
- [API](API.md)를 따른다.

**A260 — 프로젝트의 분석 선택은 바뀐 것만 보내고, 서버는 저장된 값에서 그것만 바꾼다.** (기록 2026-12-24) REQ-014, REQ-015와 TC-1881, TC-1882에 대해 다음을 확정한다.

- 배경: 화면이 가진 선택 전체를 보내면, 그 사이에 다른 탭이나 다른 관리자가 바꾼 선택이 알림 없이 돌아간다. 꺼 둔 저장소 코드 실행도 그렇게 도로 켜진다.
- 결정: `PATCH /projects/{id}/analysis`는 보낸 선택만 바꾼다. 서버는 프로젝트 행을 잠근 채 저장된 값을 읽고 쓴다. 웹 화면과 `codeye up --comment`는 바뀐 선택만 저장한다. `PUT`은 선택 전체를 바꾸는 요청으로 그대로 둔다.
- 이유: 선택은 서로 기대지 않는 값이라 둘 다 남는 것이 두 사람이 바란 결과다. 같은 선택을 바꾸면 나중에 온 것이 남고, 저장한 화면이 그 값을 보인다.
- 대안:
  - 점검 목록과 예약처럼 읽은 뒤에 바뀌었으면 409로 거절한다: 상자 하나를 바꾸려는 사람이 상관없는 변경 때문에 다시 눌러야 한다.
  - `PUT`이 보내지 않은 선택을 그대로 두게 한다: 필드를 빼서 기본값으로 되돌리던 요청의 뜻이 바뀐다.

## 소스와 실행

**A16 — 소스 보존 경계.** (기록 2026-11-18) source root는 열린 디렉터리 핸들에서 하위 경로를 해석하고 플랫폼 data root는 승인 source root 전체의 밖에 둔다. Git은 승인 HTTPS 또는 명시적 local root에서 plumbing 명령으로만 객체를 읽는다. 스냅샷 입력 digest는 `manifest.json` 전체 bytes의 hash로 정한다.

- 근거:
  - 경로 검증은 친절한 오류용일 뿐이어서 실제 열기를 같은 핸들 안에서 다시 한다. 검증 뒤의 symlink 교체도 root 밖으로 나가지 못한다.
  - digest가 limitations·시각·branch까지 묶으므로 보존한 스냅샷의 재시도는 원본을 다시 확보하지 않고 같은 digest를 유지한다.
- 한계:
  - fetch 용량 감시는 polling 기반 soft limit이다. timeout·취소·용량 중지는 정리 완료를 확정하지 않고 `recovery_required`로 격리한다.
  - 노드별 private Git credential·CA profile과 스냅샷의 노드 간 이동은 없다.
- 자세한 동작: [아키텍처](ARCHITECTURE.md#소스-확보와-스냅샷)

**A17 — 종료 관측과 실행 경계.** (기록 2026-11-18) NativeExecutor는 argv·cwd·env로 실행하고, 실행 결과(outcome)와 정리(cleanup) 결과를 따로 기록한다. 정리를 확인하지 못하면 `uncertain`으로 남긴다.

- 근거:
  - Linux는 leader PID를 reap하기 전까지 유지해 group 신호의 PID 재사용 위험을 줄인다. `/proc` 관측이 실패해도 알려진 group은 종료하되 정리는 `uncertain`이다.
  - Windows는 suspended로 만들고 Job에 연결한 뒤 resume하므로 Job 밖에서 자식이 생기지 않는다.
  - `OnStarted`는 제한시간이 적용되는 사후 알림이다. callback 실패가 이미 실행된 코드의 부재를 뜻하지 않으므로 워커는 job을 넘기기 전에 journal에 적는다.
- 한계:
  - 경로 검증과 env 제거는 OS sandbox가 아니다. CPU·메모리 한도는 advisory다.
  - session·group을 떠난 자손은 신호를 보내지 않고 생존만 본다. 그 관측은 reap 뒤 짧은 창 안에서 한다(A138).
- 자세한 동작: [실행](EXECUTION.md#native-실행기)

**A138 — 떨어져 나간 자손의 생존은 reap 뒤 1초 창 안에서 다시 보고 판정한다(A17을 다듬는다).** (기록 2026-12-12) REQ-022, NFR-003과 TC-1172·TC-1173에 대해 다음을 확정한다.

- 정한 것:
  - 탈출 후보의 생존은 `terminate`가 아니라 reap 뒤(`afterReap`)에서 본다.
  - group probe와 같은 1초 창 안에서 group이 비고 모든 후보가 끝나면 `confirmed`다. 창이 끝날 때 살아 있는 후보가 있으면 `escaped_descendant_alive`다.
  - 후보가 없으면 group이 비는 즉시 끝나 기다림이 늘지 않는다. 주 프로세스를 reap하지 못한 실행은 이 판정 없이 `uncertain`이다.
  - 창은 새 설정을 만들지 않고 group probe의 1초를 함께 쓴다. 더 늦게 끝나는 자손은 여전히 `uncertain`이고, 그런 경우가 까닭과 함께 관측되면 창을 다시 정한다.
- 이유:
  - 모든 작업을 마친 실행이 정상 종료한 모델 호출 프로세스 하나의 정리 `uncertain` 때문에 보고서 없이 `recovery_required`로 끝난 일이 있었다. 실행기가 까닭을 버려 원인은 남지 않았다. A139가 그 까닭을 남긴다.
  - 주 프로세스가 정상 종료한 뒤 group에 남은 구성원의 자식이 setsid로 떨어져 나가 있으면, 실행기는 그 자식을 탈출 후보로 기록하고 구성원이 죽은 직후 한 번만 생존을 봤다.
  - 부모가 죽은 것을 알아차리고 0.3초 뒤 스스로 끝나는 자식도 그 순간에는 살아 있어 `escaped_descendant_alive`였다.
  - 주 프로세스의 직접 자식은 주 프로세스가 끝나는 순간 부모가 바뀌어 탈출 후보로 잡히지 않는다. 정상 종료한 실행에서 이 까닭이 나오려면 이런 구성원이 있어야 한다.
  - 보장은 약해지지 않는다. 관측은 여전히 "살아 남은 자손을 보지 못했다"이고, 짧게 기다린 뒤에 할 뿐이다.
  - 후보는 PID와 starttime으로 확인하고, 읽을 수 없는 후보는 살아 있는 것으로 센다. 떨어져 나간 프로세스에는 신호를 보내지 않는다. 다른 session의 프로세스를 죽이지 않기 위해서다.
  - 출력 pipe를 쥔 경우(`output_pipe_held_open`, 3초)와 `/proc` 조사 실패(`proc_scan_failed`)는 그대로 `uncertain`이다.
- 기각한 대안:
  - 탈출 후보에게 신호 보내기: A17의 경계를 넘는다.
  - 창을 설정으로 열기: 근거 없는 조절 값을 늘린다.
- 자세한 동작: [Linux 프로세스 종료](EXECUTION.md#linux-프로세스-종료)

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

**A97 — 소스·도구·설정이 직전 분석과 같은 예약 실행은 분석하지 않고 `skipped`로 끝낸다.** (기록 2026-12-03) REQ-044와 TC-490~497에 대해 비교 키(`inputs_digest`)가 같고 기준 run이 믿을 만하면 분석하지 않고, 기준 run을 가리키는 새 종료 상태 `skipped`로 끝낸다. 수동 실행·다시 시도·PR·webhook 실행은 생략하지 않는다. 열세 단계의 상태를 어떻게 보는지는 A244가 정한다.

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
  - 다른 언어는 이 결정에 넣지 않았다. cargo의 오프라인 crate 없음, tsc·type-aware ESLint의 `node_modules` 없음은 A252가 정한다.
- 한계:
  - 캐시 파일의 내용은 첫 byte를 읽을 수 있는지 말고는 보지 않는다. 같은 이름으로 손상된 파일은 `verifying module` 실패나 이름 없는 오류가 되어 기준이 되지 않는다.
  - 사실은 쓸 수 있는 파일의 존재만 담으므로 크기·내용이 같은 채 바뀐 캐시는 알아차리지 못하고, 최대 나이가 이를 한정한다.
  - 기존 테스트 실행(`with-tests`)의 Go 테스트는 이 판단을 하지 않는다.
- 자세한 동작: [분석기](ANALYZERS.md#받기를-끈-노드의-없는-모듈), 키의 구성은 [실행](EXECUTION.md#입력이-같은-예약-실행의-생략)

**A252 — 의존성을 받지 않는 job에서 Rust, tsc, type-aware ESLint에 없는 패키지는 `unsupported`(`dependency_download_disabled`)로 끝낸다.** (기록 2026-12-23) REQ-044, REQ-013과 TC-1852에 대해 A112가 Go에 한해 닫은 한계를 나머지 언어에서도 닫는다.

- 근거:
  - 이 도구들은 받기를 끈 job에서 노드 쪽 의존성을 읽지 않는다. cargo는 빈 scratch `CARGO_HOME`을, tsc와 ESLint는 스냅샷에 없는 `node_modules`를 본다. 결과는 소스와 도구로 정해지고 둘은 이미 생략 키에 있다. Go처럼 캐시 상태를 키에 더할 것이 없다.
  - 받기를 켠 실패(다시 하면 될 수 있다)와 다른 코드를 쓴다. 허용 목록은 새 코드만 받고 `dependency_unavailable`은 계속 거부한다.
  - 판정은 도구의 오류가 모두 이 원인일 때만이다. cargo 1.99의 문장은 찾은 곳을 말한다(`location searched: crates.io index`, `` `<이름>` index``, `you are in the offline mode (--offline)`). 경로와 vendor 디렉터리는 받기와 상관없으므로 실패로 남는다.
  - 저장소 안의 파일을 찾지 못한 import로 끝난 tsc·ESLint는 받기를 켜도 풀리지 않으므로 바꾸지 않는다.
- 대안: 사유를 `go_modules_not_cached`와 합치는 안은 두 코드의 조건(캐시 사실이 키에 있음)이 달라 버렸다.
- 한계: cargo가 문장을 바꾸면 전처럼 실패로 끝난다.
- 자세한 동작: [분석기](ANALYZERS.md#받기를-끈-노드의-없는-모듈)

**A114 — 저장소 설정 파일 `.codeye.yml`은 그 프로젝트의 분석을 좁히기만 하고, 효과는 모두 구조화 데이터로 보고서에 남으며, PR 실행은 base의 설정을 쓴다.** (기록 2026-12-04) REQ-051과 TC-760~768, TC-770~777, TC-779, TC-780에 대해 저장소 루트의 `.codeye.yml` 하나가 `exclude`·`include`·`disable_rules`로 분석을 좁히게 한다. [아키텍처](ARCHITECTURE.md#기본-제외-정책)가 설계 계약으로 남긴 "생성 헤더·vendored code 같은 예외를 사용자가 추가하는 기능"의 답이다.

- 근거:
  - 키는 넷(`version`·`exclude`·`include`·`disable_rules`)뿐이다. 도구·명령·모델·예산·네트워크·비밀정보 분석처럼 플랫폼 권한이나 실행되는 것을 바꾸는 키는 두지 않았다. 심각도 바꾸기와 경로별 규칙은 발견을 숨기지 않고 다르게 보이게 하는 기능이라 효과를 수로 말하기 어려워 뺐다.
  - 제외와 끄기는 입력이 아니라 분류다. 파일은 작업 사본에 그대로 있으므로 `build.rs`를 숨기면 저장소 코드 실행 선언이 빠지고 `vendor/`를 숨기면 받을 필요 없던 의존성을 받는 등, 좁히는 파일이 실행을 넓힐 수 있다. 그래서 도구는 같은 입력으로 돌고 보고서 생성기가 출력 쪽에서 거른다.
  - 제외한 파일은 "분석하고 깨끗함"이 아니라 "분석하지 않음"이다. 수는 생성기가 스냅샷 manifest와 관찰에서 다시 세고, 기록이 어긋나면 result manifest를 `repository_settings_mismatch`로 거절한다.
  - 비밀정보 분석은 설정 밖이다. 끌 수 없고 제외 경로도 검사하며, 비밀정보로 모델 입력에서 뺀 파일은 그대로 빠진다.
  - PR 실행은 head가 아니라 base 커밋의 파일을 쓴다. base는 지금 대상 브랜치가 받아들인 설정이고, merge base를 찾지 못해도(A109의 `merge_base_not_found`) 읽을 수 있다.
  - 순서는 프로젝트 스위치(`analysis.ignore_repository_settings`) → run 요청 범위 → 파일이다. 파일은 스위치와 요청을 넓히지 못한다.
  - 설정이 적용되지 않으면 모델 요청은 설정이 없을 때와 바이트까지 같다. 모델에게 제외 사실을 말하지 않는다.
- 대안:
  - head의 파일을 쓰는 안은 PR이 자기 변경 파일을 제외해 검토를 피할 수 있어 버렸다.
  - 제외 파일을 manifest에서 지워 넘기는 안은 위 이유(실행을 넓힘)로 버렸다.
  - `gopkg.in/yaml.v3`는 alias 확장·tag·merge key를 끄는 설정이 없어 같은 거절 규칙을 다시 짜야 하고 의존성이 하나 늘어, 쓰는 문법만 직접 해석한다.
  - 비용 한도 없는 glob은 사용자 저장소가 controller CPU를 몇 분씩 쓰게 할 수 있어 버렸다.
  - 모든 run의 result manifest에 늘 기록을 싣는 안은 이전 controller가 그 manifest를 거절하게 해 버렸다. controller가 알리는 표지(`job.repository_settings`)가 있을 때만 워커가 읽고 기록한다.
- 한계:
  - `exclude`는 도구 실행 시간을 줄이지 않는다. 기존 테스트는 `exclude`의 영향을 받지 않는다. 문서 탐색의 산출물과 PR의 변경 계산은 제외한 파일도 담는다. 단계에 주는 문서 목록과 바뀐 파일 목록에서는 뺀다. 문제가 PR의 변경 안인지는 제외한 파일까지 보고 가른다. 비밀정보 검사가 제외 경로도 보기 때문이다.
  - `disable_rules`의 분석기 이름이 틀리면 거절로 알리지만, 그 도구에 없는 규칙 ID는 따로 알리지 않는다. 제품은 대부분의 도구에서 어떤 규칙이 있는지 모르고, 규칙은 도구의 판마다 다르다. 보고서의 규칙별 뺀 진단 수가 0으로 남는다.
  - PR이 지운 줄의 merge base 비밀정보 검사(A116)는 설정을 보지 않는다. 노드는 기준 커밋의 설정을 그 검사보다 먼저 읽는다.
  - 도구별 처리 파일 수(`coverage.tools[].processed_files`)는 도구가 읽은 대로 제외 파일을 세고 머리 수 `tool_processed_files`만 뺀다. 분석기가 처리 경로를 남기지 않으면 그 수는 미상이다.
  - 규칙 ID가 실제 도구에 있는지는 확인하지 않는다(숨긴 수 0으로 보인다).
  - 지원하지 않는 YAML 문법은 파일 전체를 거절한다.
  - 보고서 생성기 34는 모든 리비전에 `repository_settings` 절을 쓰므로 되돌린 실행 파일은 그 리비전을 열지 못한다(다시 올리면 열린다). 스위치를 저장한 프로젝트는 되돌리기 전에 스위치를 끄고 다시 저장한다([운영](OPERATIONS.md)).
- 자세한 동작: [실행](EXECUTION.md#저장소-설정-파일-해석과-적용), 보고서의 기록과 비교는 [보고서](REPORT.md#저장소-설정), 사용자 안내는 [사용 안내서](GUIDE.md#저장소-설정-파일codeyeyml)

**A109 — PR 실행의 변경은 노드가 merge base 기준으로 계산한다.** (기록 2026-12-04) REQ-049와 TC-670~674, TC-686~689, TC-710~714에 대해 다음을 확정한다.

- 정한 것:
  - 노드가 merge base 기준으로 바뀐 파일과 줄, 줄이 지워진 자리를 계산해 스냅샷 옆에 둔다. 단계에는 지운 줄의 글과 PR 설명을 보내지 않는다.
- 자세한 동작: [PR 변경 내용](REVIEW.md#pr-변경-내용) · [노드의 계산](REVIEW.md#노드의-계산) · [보고서의 변경 범위](REPORT.md) · [보안](SECURITY.md)

**A116 — PR이 줄을 지운 파일은 노드의 비밀정보 분석기가 merge base 쪽 파일 전체를 검사한다.** (기록 2026-12-04) REQ-049와 TC-800~804, TC-807, TC-813~817, TC-819에 대해 다음을 확정한다.

- 정한 것:
  - 노드의 gitleaks가 merge base 쪽 파일 전체를 검사하고, 읽었다는 증거가 없는 파일은 검사하지 않은 것으로 센다. 값은 남기지 않고 결과는 보고서의 변경 범위에 싣는다.
- 자세한 동작: [merge base 쪽 비밀정보 검사](REVIEW.md#노드의-계산) · [PR의 merge base 쪽 검사와 읽음 표지](ANALYZERS.md#gitleaks) · [보고서의 변경 범위 `base_scan`](REPORT.md) · [보안](SECURITY.md)

**A159 — 이름 때문에 스냅샷에서 뺀 파일은 소스 확보가 비밀정보 분석기로 검사하고 결과만 넘긴다.** (기록 2026-12-14) REQ-003/007/012/015와 TC-1361~1363에 대해 다음을 확정한다.

- 정한 것:
  - 이름으로 빼는 파일을 읽는 곳은 소스 확보뿐이므로 확보가 검사한다. 대상은 `secret_file_policy`로 뺀 일반 파일이다.
  - 로컬 확보는 복사와 같은 신원 확인(같은 파일, 같은 크기·수정 시각)으로 그 파일을 읽는다. Git 확보는 저장소를 지우기 전에 그 object를 한 번의 제한된 묶음으로 읽는다.
  - credential 디렉터리와 그 안의 파일, 이름 때문에 뺀 폴더는 읽지 않고 이유와 함께 적는다.
  - 바이트는 확보 root의 `withheld-scan/tree`에만 쓴다. 이곳은 스냅샷과 작업 사본 밖이다.
  - 노드의 비밀정보 분석기로 검사한 뒤 스냅샷을 확정하기 전에 지운다. 분석기는 PR merge base 검사와 같은 `BaseScanner`이고, HEAD 검사의 설정과 읽음 표지를 쓴다.
  - 지우지 못하면 확보가 실패하고 확보 root를 지운다. 정리를 확인하지 못한 프로세스는 `recovery_required`다.
  - 파일마다 결과를 manifest 옆 `withheld-scan.json`에 남기고 manifest digest에 묶는다. 결과는 `clean`, 규칙과 줄의 `flagged`, 이유가 있는 `not_scanned`다.
  - `not_scanned`의 이유: `tool_not_configured`, `time_budget`, `size_budget`, `path_not_read`, `scan_failed`, `unreadable`, `directory_not_scanned`, `credential_directory_not_scanned`.
  - 고정 재시도의 `Load`가 다시 읽는다. 값, 그 일부, hash는 어디에도 없다.
  - gitleaks 작업이 이 결과를 envelope의 `secret_named_files`에 싣고 한계 `secret_named_files_flagged`·`secret_named_files_not_scanned`를 남긴다. 스냅샷 파일이 아니므로 관찰·발견·처리 파일이 되지 않는다. 보고서가 이 목록을 보이는 방법은 A144가 정한다.
  - 예산은 파일 하나가 분석기의 한 조각(gitleaks 99,952바이트) 이하, 합계 16 MiB, 4,096개, 시간 1분(Git은 남은 확보 시간의 절반 이하)이다. 넘으면 `size_budget`·`time_budget`이고 확보는 계속된다.
- 근거:
  - 커밋된 `.env`의 키가 스냅샷 제외(`secret_file_policy`) 때문에 검사되지 않았고, 보고서는 그 사실을 말하지 않았다. 같은 파일을 gitleaks로 직접 검사하면 찾는다([기준선](EVALUATION-RESULTS.md#모델-없이-잰-도구-분석의-기준선2026-12-13)).
  - 제외는 그 파일이 도구와 모델에 가지 않게 하려는 것이고 검사하지 않으려는 것이 아니다. 확보 안에서 검사하면 스냅샷·작업 사본 분리와 모델 입력 경계가 그대로이고, PR merge base 검사([A116](DECISIONS.md))가 이미 같은 방식을 쓴다.
- 대안:
  - 그 파일을 스냅샷이나 따로 둔 사본에 남겨 gitleaks 작업이 읽게 하는 안: 비밀값이 실행 내내, 고정 재시도용 캐시에까지 디스크에 남는다. 택하지 않았다.
  - 탐지를 관찰로 넣는 안: 관찰의 위치는 스냅샷 파일의 digest에 묶여 있어 뺀 파일을 가리킬 수 없고, 그 불변식을 풀면 근거 검증이 약해진다. 택하지 않았다.
  - manifest 항목에 결과를 넣는 안: manifest는 스냅샷의 내용이고 분석 입력 키([A97](DECISIONS.md))가 된다. 노드의 도구 유무에 따라 같은 소스의 키가 달라진다. 택하지 않았다.
  - 검사하지 않고 보고서에 "N개 파일을 검사하지 않았다"만 적는 안: 확보 안의 검사가 경계를 지키므로 더 좁은 대안을 택했다. 검사하지 못한 파일은 그렇게 적힌다.
- 한계:
  - 비밀정보 분석기가 없는 노드는 모든 파일이 `tool_not_configured`이고, gitleaks 작업이 계획되지 않은 실행(모델 입력이 될 파일이 없는 저장소)에는 결과가 envelope에 실리지 않는다.
  - 이진 키 저장소(`*.p12`, `*.jks`)는 분석기가 읽었다고 보이지 않으면 `path_not_read`다. credential 디렉터리 안은 검사하지 않는다.
- 자세한 동작: [보안](SECURITY.md#소스와-네트워크), [분석기](ANALYZERS.md#gitleaks)

**A178 — 기존 테스트는 격리 안에서 플랫폼 계정으로, 짧은 temp 아래에서, launcher의 자식으로 실행하고, 실행 방식 탓의 결과 오류를 고친다.** (기록 2026-12-18) REQ-014, REQ-015와 TC-1486~TC-1495에 대해 다음을 확정한다.

- 정한 것:
  - reporter를 정하지 않은 `node --test` 스크립트에 `NODE_OPTIONS=--test-reporter=tap`을 준다. 스크립트가 `--test-reporter`를 정하면 두지 않는다. 두 reporter가 목적지 없이 겹치면 node가 테스트 전에 멈추기 때문이다.
  - unittest의 `Ran 0 tests`·`NO TESTS RAN`·종료 코드 5는 `no_tests_executed`다. 셋 중 하나라도 다르면 전과 같다.
  - loopback을 올린 namespace root가 `unshare --user --map-user=<uid> --map-group=<gid>`로 안쪽 user namespace를 만들고 그 안에서 테스트를 실행한다.
  - 테스트는 플랫폼 계정의 uid·gid를 보고 네트워크·마운트·PID namespace를 바꿀 권한이 없다. 네트워크(loopback만), 자기 PID namespace, 취소·제한시간의 전체 종료와 정리 확인은 그대로다.
  - `test.isolation-account` 확인이 실패하는 노드는 전과 같이 namespace root로 실행하고 `test_ran_as_namespace_root`를 남긴다. util-linux 2.36 미만이거나 커널이 중첩 user namespace를 막은 노드다.
  - launcher `sh`가 PID namespace의 1번으로 남고 테스트를 자식으로 실행한다. bash·zsh는 `-c`의 마지막 명령을 exec하므로 테스트 뒤에 `exit $?`를 둔다.
  - 신호로 끝난 테스트는 종료 코드 128+신호 번호로 남고 상태는 실패다. launcher가 죽으면 namespace의 모든 프로세스가 끝나는 것은 같다.
  - 테스트 명령의 환경에 `USER`·`LOGNAME`(플랫폼 계정 이름)을 준다.
  - 에이전트가 워커마다 `<에이전트 상태 디렉터리>/t/<영숫자 4자>`를 만들어 hello `test_temp_root`로 준다. 테스트 명령은 그 아래 `r<숫자>/home|tmp`를 쓴다(실행기의 `TempPrefix`). 워커의 runner는 그 경로만 temp 상위로 인정한다.
  - 이 디렉터리는 정리가 확인된 attempt 끝에 비우고, 워커 디렉터리를 지우는 때에 지운다.
  - 에이전트가 죽어 남은 디렉터리는 이름으로 워커를 알 수 없다. 재시작 복구가 이전 워커의 프로세스가 하나도 남지 않았음을 확인한 때에만 새 워커 전에 모두 지우고, 불확실하면 남긴다.
  - `TMPDIR`은 에이전트 상태 디렉터리보다 최대 23바이트 길다.
  - 실패한 테스트의 출력이 도구 자신의 문구로 노드에 없는 것을 말할 때만 사유를 바꾼다. 상태는 `failed` 그대로다. 같은 형식의 `test_dependencies_unavailable`이 이미 있다.
    - 결과가 없는 `go test`의 `go: … requires go >= … (running go …; GOTOOLCHAIN=local)` 줄은 `toolchain_unavailable`이다.
    - 통과가 없는 Playwright의 `browserType.launch: Executable doesn't exist at …/ms-playwright/…`는 `test_tool_unavailable`이다.
- 이유: `with-tests` 실행에서 프로젝트가 아니라 CODEYE의 실행 방식 때문에 틀린 테스트 결과가 나왔다. 원인은 이렇다.
  - `node --test`: Node 24.18.0은 stdout이 파이프여도 spec reporter를 쓴다. TAP만 읽는 CODEYE는 13개가 통과한 실행을 `test_results_unavailable`로 남겼다.
  - unittest: Python 3.12 이상은 테스트가 없으면 `NO TESTS RAN`과 종료 코드 5로 끝난다. CODEYE는 이를 `test_command_failed`로 셌다. pytest의 같은 경우는 이미 `no_tests_executed`였다.
  - 테스트는 user namespace의 root(uid 0)로 실행됐다. root는 자기 계정 파일의 권한 비트를 무시하므로 권한·소유자를 보는 테스트가 실패했다.
  - 테스트 명령이 PID namespace의 1번 프로세스였다(launcher가 `exec`). 자기 PID를 보는 테스트가 자기를 init으로 여겨 실패했다.
  - 테스트 환경에 `USER`가 없어 현재 사용자 이름을 `USER`로 찾는 테스트가 실패했다.
  - 테스트의 temp가 `<state>/agent/workers/<id>/scratch/<attempt>/tmp/codeye-exec-*/tmp`로 깊어 UNIX 소켓 경로가 107바이트를 넘었다(`AF_UNIX path too long`).
  - 개발자가 자기 계정으로 테스트를 돌리는 환경이 프로젝트가 기대하는 환경이다.
  - 안쪽 user namespace의 프로세스는 바깥 namespace에 아무 권한이 없으므로 격리는 약해지지 않는다. root가 무시하던 권한 비트를 다시 따르므로 파일 접근은 좁아진다.
  - 짧은 temp를 상태 디렉터리 안에 두어 CODEYE가 소유하고 지우는 저장소 밖으로 나가지 않는다.
- 기각한 대안:
  - OS temp(`/tmp`): 짧지만 CODEYE가 소유하고 정리하는 저장소 밖이다.
  - 바깥 namespace에서 바로 계정을 대응시키기: loopback을 올릴 권한이 없다.
  - 소켓 경로를 줄이는 심볼릭 링크: pytest의 `tmp_path`처럼 경로를 푸는 도구에서 효과가 없다.
- 한계:
  - 상태 디렉터리가 깊으면 temp 아래 소켓 경로가 여전히 한도를 넘을 수 있다(`test_command_failed`, 출력에 `AF_UNIX path too long`).
  - 플랫폼 계정이 실제 root면 테스트도 root다. 보조 그룹은 안쪽 namespace에서 `nogroup`으로 보인다.
  - 정리가 불확실한 attempt가 운영자 확인을 기다리는 동안에는 죽은 에이전트의 `t/` 디렉터리가 남는다.
  - 사유를 바꾸는 문구는 두 가지뿐이다. 그 밖의 환경 부족(브라우저 실행 라이브러리, 다른 언어의 낮은 toolchain)은 `test_command_failed`로 남는다.

## 노드 프로토콜

**A18 — 노드 프로토콜 계약과 migration 0003.** (기록 2026-11-18) REQ-018/019/022/035, NFR-002/003/006, TC-21에 대해 노드 HTTP를 다음으로 확정한다.

1. capacity는 bytes 단위(`memory_available_bytes`/`disk_available_bytes`)다. 명령 cursor는 노드별 단조 `sequence`(`last_command_sequence`)이며 command_id로 중복 제거한다.
2. claim 응답은 `{lease, job}`이고 lease에 claim 직후 `run_version`을 넣는다. complete·이벤트는 body의 `worker_id`와 인증 노드로 소유자를 대조한다.
3. 별도 snapshot 경로와 3단계 artifact upload 대신 `snapshot_fixed` 이벤트와 attempt 범위 단일 PUT을 쓴다. manifest bytes를 먼저 artifact로 올리고 그 hash가 snapshot digest와 같아야 한다.
4. 노드 경로는 Bearer만 받고 Origin이 있으면 거부한다. 다른 노드의 attempt는 404, 소유권·epoch·만료 불일치는 409 `STALE_ATTEMPT`다.
5. 자원 회계에서 CPU는 정책 예산(활성 예약 전체 차감)이다. 메모리·disk는 관측 여유에서 마지막 heartbeat 이후 예약만 뺀다.
6. 대기 사유와 프로젝트의 `execution_unavailable`은 저장 데이터에서 계산한다.

- 기각한 대안: OpenAPI 초안의 MB 단위·command ID cursor·lease 단독 응답. 단위 혼동, cursor 순서 보장 불가, job 재조회 왕복 때문이다.
- migration 0003은 forward 전용이다. migration 0002 시점의 run 본문은 digest가 정확히 일치하는 scope=full 세 형태만 복원한다. 그 시점의 Git snapshot(digest=commit)은 수정하지 않고 재시도 불가로 둔다.
- 비용은 claim 직렬화(전역 limits 행 잠금)이며 단일 controller 규모에서 허용한다.
- 상세 계약은 [API](API.md)와 [실행](EXECUTION.md)을 따른다.

## 한 머신의 서비스 운영

**A32 — 개인 패키징과 운영.** (기록 2026-11-19) REQ-018/021/022, NFR-003/006/007과 TC-124~127, TC-32에 대해 다음을 확정한다.

1. **프로세스 관리.** `codeye start`가 controller와 로컬 에이전트를 setsid로 띄우고 pid와 프로세스 시작 시각을 0600 기록에 남긴다.
   - 신호는 pidfd를 연 뒤 시작 시각이 같을 때만 보낸다. pid가 재사용된 다른 프로세스에 신호가 가지 않게 하기 위해서다.
   - pidfd가 없는 커널에서는 신호를 보내지 않고 `recovery_required`로 남긴다. 강제 종료는 하지 않는다.
   - systemd·Windows Service 등록은 OS마다 달라 하지 않았다. A50이 Linux에서 이를 바꿨다. Windows는 빌드되며 명시적 미지원 오류를 낸다.
2. **데이터베이스.** 운영자가 준비한 PostgreSQL(`CODEYE_DATABASE_URL`)만 쓴다. A38이 관리형 모드를 구현해 기본으로 바꿨고, external 모드는 이 규칙 그대로다.
   - 관리형 모드를 넣으면 initdb·포트·버전 업그레이드·데이터 디렉터리 백업 책임이 CODEYE로 넘어온다. 그래서 설정에 이름만 두고 거부했다.
   - start는 migration을 하지 않는다. schema 변경은 운영자가 백업한 뒤 `codeye migrate`로만 한다.
3. **정지.** drain(SIGUSR1) → 시간 초과 때 취소(SIGTERM) → 에이전트 journal로 정리 판정 → controller 정지 순서다.
   - 에이전트가 끝나지 않으면 controller를 남긴다. 그래야 정리 보고를 계속 받을 수 있다.
   - 취소된 run은 에이전트 종료의 기존 의미대로 `failed`(`agent_shutdown`)다. 자동으로 다시 대기열에 넣지 않는다. 그 판단은 재시도가 이전 attempt 결과를 덮지 않는 규칙(REQ-035)과 함께 정해야 한다.
4. **저장 상한.** 적용은 claim 트랜잭션 한 지점이다.
   - 노드 영역은 controller가 노드 파일시스템을 볼 수 없어서 에이전트가 재고 heartbeat로 보고한다.
   - artifacts는 controller 저장소의 원천인 DB에서 sha256마다 한 번 센 크기 합으로 정한다.
   - 자동 삭제는 하지 않는다. 참조·pin·보존 규칙 없이 지우면 근거를 잃기 때문이다. 정리 정책은 A49가 정했다.
5. **백업 일관성.** export한 DB snapshot 하나에서 dump와 확정 산출물 목록을 함께 얻는다.
   - 산출물은 내용 주소이고 확정 뒤 바뀌지 않는다. 그래서 복사 시점이 달라도 hash로 같은 바이트임을 확인할 수 있다.
   - DB 잠금이나 정지 강제는 개인 사용 중 백업을 막아 채택하지 않았다. 다만 정지 뒤 백업을 권장한다.
6. **복원.** 빈 DB, 빈 산출물 디렉터리, 새 `state_dir`에만 복원한다.
   - 병합이나 덮어쓰기는 ID 충돌과 근거 혼합 위험이 있어 하지 않는다.
   - 복원 직후 노드·세션·쓰지 않은 토큰을 무효로 하고 `leased` attempt를 `recovery_required`로 둔다. 예약은 유지한다.
   - 철회된 노드의 `recovery_required` attempt를 운영자가 정리하는 길은 A48이 정했다.
7. **진단.** doctor는 선택 필드 `operations`만 더한다. `schema_version`은 0.1 그대로이고 `--config` 없는 출력은 바뀌지 않는다.

[운영](OPERATIONS.md) · [사용 안내서](GUIDE.md)

**A38 — `codeye up`과 관리형 PostgreSQL 기본.** (기록 2026-11-19) REQ-001/004/015, NFR-003/006과 TC-170~175에 대해 다음을 확정한다.

- 정한 것:
  - `codeye up` 한 명령이 설정·PostgreSQL·schema·controller·에이전트·프로젝트 등록과 분석 요청·로그인된 브라우저까지 한다.
  - `database.mode`의 기본은 CODEYE가 상태 디렉터리에 만드는 전용 PostgreSQL(`managed`)이다.
  - A32의 2와 A14·A15의 일부를 바꾼다. "개인 모드" 한정은 A53이 풀었다.
- 근거:
  - 첫 보고서까지 사람이 하는 단계가 많았다. PostgreSQL 준비·URL export·설정 작성·migrate·start·링크 파일 열기·root와 경로 입력이다. `start`·`stop`·`status`는 같은 핵심을 쓰고, 이미 실행 중인 프로세스는 그대로 쓴다.
  - 에이전트 argv가 설정과 달라지면 drain으로 실행 중인 작업을 끝내게 한 뒤 다시 띄운다. drain 시간 안에 끝나지 않으면 취소하지 않고 다시 하라고 알린다. 실행 중인 분석을 버리지 않기 위해서다.
  - 관리형 PostgreSQL은 설치된 프로그램(주 버전 14 이상)을 쓰고 내려받거나 시스템 서비스를 바꾸지 않는다. 배포팩에 서버 프로그램을 함께 싣는 부분은 [A130](DECISIONS.md)이 바꿨다.
  - 명시한 프로그램 디렉터리가 조건을 채우지 않으면 다른 곳으로 넘어가지 않고 오류다. 사용자가 고른 경로를 조용히 바꾸지 않기 위해서다.
  - 데이터 디렉터리와 주 버전이 다른 프로그램은 거부한다. 올리는 길은 백업·복원이다.
  - 생성 비밀번호는 `<state_dir>/postgres/password`(0600)에 둔다. 그 cluster의 데이터 파일이 같은 디렉터리에 있어, 파일을 읽을 수 있는 사람은 비밀번호 없이도 데이터를 읽는다.
  - `codeye` 사용자는 전용 cluster의 superuser다. 권한을 나누는 이득이 작다. 비밀번호는 controller에 환경변수로만 주고 설정·로그·출력에 쓰지 않는다.
  - 관리형 모드의 `up`·`start`는 이전 schema에 migration을 적용한다. 데이터가 있으면 먼저 `pg_dump --format=custom` 사본을 쓰고, 실패하면 아무것도 바꾸지 않는다.
  - 이 사본은 같은 시점 백업 세트(A32)가 아니라 되돌림용 dump다. 백업 세트의 snapshot 쿼리가 이전 schema를 가정할 수 없기 때문이다.
  - 관리형 모드는 셸의 `PG*` 변수와 `CODEYE_DATABASE_URL`을 프로세스에서 지우고 알린다. 저장 계층의 fail closed는 그대로라 지운 뒤에야 연결한다. 셸 설정 때문에 시작하지 못하는 일이 없다.
  - `up`·`open`은 일회용 로그인 링크(10분, 한 번)를 출력하고 브라우저를 연다. 토큰이 터미널 기록에 남지만 한 번 쓰면 무효이고 10분 뒤 만료된다.
  - `up`이 띄운 controller의 세션은 7일(저장 계층 상한, `serve --session-ttl 168h`)이다.
  - `listen`을 적지 않았으면 7331이 쓰일 때 7340까지 다음 빈 포트를 쓰고 controller 기록에 남긴다. 적은 주소는 바꾸지 않는다.
- 기각한 대안:
  - 비밀번호를 사람이 관리하게 하는 안: 다시 수동 단계를 만든다. A32의 "상태 디렉터리에 DB 인증정보를 두지 않는다"를 관리형 모드에서 바꿨다.
  - PostgreSQL을 내려받거나 pg_upgrade로 올리는 안: A32 2의 우려(초기화·포트·버전·백업 책임)는 위 규칙과 기존 백업·복원으로 다룬다.
- 한계:
  - 링크 토큰이 터미널 기록에 남는다(한 번 쓰면 무효).
  - external 모드는 이전과 같다. 계속 `codeye migrate`만 schema를 바꾸고 `up`은 migration하지 않는다.
- 자세한 동작: [up, open, start, stop, status](OPERATIONS.md#up-open-start-stop-status) · [관리형 PostgreSQL](OPERATIONS.md#관리형-postgresql) · [사용 안내서](GUIDE.md#첫-시작)

**A40 — 경로·Git 주소 하나, 프로젝트별 분석 선택, 다시 시도.** (기록 2026-11-19) REQ-001/004/015/026, NFR-006과 TC-185~188에 대해 다음을 확정한다.

- 정한 것:
  - 첫 화면과 `codeye up`은 절대 경로나 Git 주소 하나를 받는다.
  - 모델 전송·빌드 스크립트 실행은 프로젝트별 분석 선택으로 정한다.
  - 끝난 run은 다시 시도할 수 있다.
  - 홈 디렉터리 root, 공개 저장소만 허용, 개인 모드 전제는 A53·A54가 대체했다. 폴더는 서비스 계정이 읽는 경로이고, Git은 플랫폼 GitHub 계정으로 읽는다.
- 근거:
  - 입력란은 `/`로 시작하면 폴더, 그 밖에는 저장소 주소로 읽는다. 등록 뒤 바로 run을 요청하고, 진행 중인 run이 있으면 그것을 연다.
  - 같은 폴더·저장소는 같은 프로젝트다. 대소문자와 끝의 `/`·`.git`은 무시한다.
  - 분석 선택(`send_source_to_model`, `run_build_scripts`)은 프로젝트 설정 JSON에 둔다. 설정 revision이 이미 있어 migration이 없다.
  - claim이 run의 고정 revision에서 선택을 읽어 job에 싣는다. `--project-analysis-policy`로 뜬 노드는 그 선택만 따른다.
  - 기본값은 소스 종류로 정한다. 로컬 폴더는 사용자 자신의 코드이고, 꺼 두면 Rust·C/C++의 기준 분석이 빠진 보고서가 먼저 나오므로 둘 다 켬이다.
  - Git 저장소는 모델 전송 켬, 빌드 스크립트 끔이다. 남의 저장소 코드를 사용자 권한으로 격리 없이 실행하는 일은 사용자가 그 저장소를 보고 고르게 한다. 모델 전송은 사용자가 키를 둔 공급자 하나로만 가므로 켠다.
  - 빠진 분석은 보고서의 "더 나은 결과를 얻으려면"에서 "켜고 다시 시도"로 바로 바꾼다(새 revision과 `project.revised` 감사).
  - 이 안내는 보고서의 구조화된 공백(`gaps`의 code·detail·subject)에서만 만들고 모델 서술을 쓰지 않는다.
  - Git 브랜치가 비어 있으면 확보할 때마다 기본 브랜치를 정해 manifest의 `source_branch`에 남긴다.
  - 인증을 요구하는 응답은 `source_auth_required`, 연결 실패는 `source_unreachable`로 나눠 화면이 이유를 말하게 한다. GitHub는 없는 저장소와 비공개 저장소를 구별해 주지 않아 두 경우가 같은 사유다.
  - 다시 시도는 두 가지다. 고정 입력을 노드가 갖고 정리가 확인된 failed·cancelled run은 같은 run으로 다시 한다. 그 밖의 끝난 run은 저장된 요청으로 새 run(키 `retry:<run>:<version>`)을 만든다.
  - 프로젝트 설정이 run의 revision 뒤에 바뀌었으면 새 선택을 따르도록 새 run이다.
  - 상태·백업 디렉터리를 품은 폴더의 거절을 controller(등록 때)와 에이전트(소스 확보 전) 두 곳에 둔다. 등록을 우회한 프로젝트도 데이터 폴더를 읽지 못하게 하기 위해서다.
- 기각한 대안:
  - 등록 때 기본 브랜치를 정해 저장하는 안: 등록이 네트워크에 접근하지 않는 규칙(서버는 선언만 검사)을 깨고, 기본 브랜치가 바뀐 저장소를 따라가지 못한다.
- 한계:
  - `recovery_required` run은 다시 시도하지 않고 사람의 정리 확인(A48)을 쓴다.
  - 관리자 스위치나 별도 노드의 허가가 프로젝트 선택을 제한할 수 있다.
- 자세한 동작: [프로젝트별 분석 선택](GUIDE.md#프로젝트별-분석-선택) · [프로젝트 등록](API.md#프로젝트-등록) · [다시 시도](API.md#다시-시도) · [서버 경로 접근](SECURITY.md#서버-경로-접근) · [up](OPERATIONS.md#up)

**A56 — 언어 도구 선택은 서비스 머신 단위로 저장한다.** REQ-004, NFR-006, TC-282. 관리 화면과 운영자 설정 파일은 같은 값을 사용한다.

- 관리형 워커는 작업을 시작할 때 수동 지정과 서비스가 시작 시 찾은 기본 경로를 읽어 해당 실행의 분석기와 테스트 도구를 선택한다.
- 이미 시작한 작업은 선택한 도구로 마친다.
- 독립 노드는 자체 도구를 선택한다.

**A135 — 사용자 unit으로 띄운 서비스는 1분마다 도는 감시 unit이 다시 띄우고, 다시 띄운 기록과 인증서 만료를 상태와 관리 화면에 보인다.** (기록 2026-12-10) NFR-003/006, REQ-022와 TC-1110~TC-1129에 대해 다음을 확정한다.

- 정한 것:
  - `codeye service install`은 본 unit `NAME.service`와 함께 감시 짝 `NAME-watch.service`(oneshot)·`NAME-watch.timer`를 쓴다. timer는 시작 1분 뒤, 그 뒤 1분마다 돈다. 본 unit은 enable만, timer는 enable과 시작까지 한다.
  - 본 unit에 `ExecReload=<codeye> start --config <설정> --requested-by-watch`와 `OOMPolicy=continue`를 더한다.
  - `Environment=` 값의 `$`는 그대로 두고 `%`만 `%%`로 쓴다(systemd.exec(5): 이 값에서 `$`는 특별한 뜻이 없다). 명령 줄의 `$`는 `$$`로 쓴다.
  - `-watch`로 끝나는 `--name`은 다른 설치의 감시 unit 이름과 겹치므로 거부한다.
  - 감시 unit의 `TimeoutStartSec`(600초)는 감시 자신의 제한된 대기의 합 555초를 덮는다. show 두 번 60초, 탐지 세 번 105초, 요청 360초, 잠금 대기 30초다.
  - `uninstall`은 timer를 먼저 끄고 세 파일을 지우며, `print`는 세 파일을 모두 보인다. 이전 판이 쓴 본 unit은 다시 `install`하면 새 내용으로 바뀐다.
  - 감시 명령 `codeye service watch --config <설정> --name NAME`은 프로세스가 살아 있는지만 본다. 대상은 controller·에이전트 기록과 관리형 PostgreSQL이다.
  - HTTP 응답이나 heartbeat가 늦은 것은 다시 띄울 이유로 쓰지 않는다. 느린 서비스를 되풀이해 다시 띄우지 않기 위해서다.
  - 안정 상태(unit 없음·`inactive`·운영자 정지 표지, 또는 모두 살아 있음)에서는 잠금 없이 한 줄만 출력한다. 그래서 그 순간 시작하는 `codeye up`·`start`·`stop`·백업이 감시 때문에 거부되지 않는다.
  - 무언가 죽어 보이거나 기록을 끝내야 할 때만 서비스 잠금을 잡고, 잠금 안에서 unit과 프로세스를 다시 본 뒤 정한다. 그 짧은 동안에는 같은 순간의 다른 명령이 잠금 때문에 거부될 수 있다.
  - 감시 둘은 겹치지 않는다. 감시 전용 잠금 파일(`run/service-watch.lock`, 기다리지 않는 flock)을 못 잡은 감시는 한 줄을 출력하고 0으로 끝난다.
  - 로그인 링크, 감사 기록, 도구 재탐색, 모델 확인은 이 길에서 일어나지 않는다.
  - 다시 띄우는 것은 무언가 죽었고, 운영자가 멈춘 표지가 없고, 다른 start·stop이 서비스 잠금을 잡고 있지 않을 때만이다.
    - unit이 `failed`이고 시작 중의 SIGTERM(`Result=signal`과 `ExecMainStatus=15`)이 아니면 `systemctl --user start NAME`이다.
    - unit이 `active`이면 `systemctl --user reload NAME`이다. reload는 ExecReload의 `codeye start`를 본 unit 안에서 돌려 죽은 것만 띄우고, 살아 있는 에이전트와 그 작업은 그대로 둔다.
    - restart는 쓰지 않는다. ExecStop의 `codeye stop`이 진행 중인 작업을 끝내기 때문이다.
    - unit이 `inactive`·`activating`·`deactivating`·`reloading`이거나 없으면 아무것도 하지 않는다.
  - 운영자가 멈춘 것을 두 길로 구별한다. `systemctl --user stop`은 unit을 `inactive`로 둔다. `codeye stop`은 운영자 정지 표지를 기록 파일에 남기고, 운영자가 부른 `codeye start`·`up`이 지운다.
  - 감시가 요청한 시작은 표지를 지우지 않는다. 감시는 서비스 잠금을 놓고 systemctl을 부르므로 그 사이 운영자가 `codeye stop`을 할 수 있기 때문이다. 표지가 있으면 그 시작은 1로 끝나고, 감시는 그 복구를 실패와 사유로 기록한다.
  - systemd가 ExecStop으로 부른 `codeye stop`은 `SERVICE_RESULT`가 비었거나 `success`일 때만 표지를 남긴다. OOM 뒤의 ExecStop(`oom-kill`)은 운영자의 정지가 아니기 때문이다.
  - 시작 중에 stop해 `failed (signal)`·`ExecMainStatus=15`가 된 unit은 운영자의 정지로 본다. 다른 신호(OOM의 SIGKILL)로 끝난 시작은 다시 띄운다.
  - 기록은 `<state_dir>/run/service-recovery.json`(0600) 하나다. 최근 20건의 자동 복구, 운영자 정지 표지, 자동 복구를 멈춘 사실을 둔다.
  - 시도 전에 `in_progress`로 먼저 쓰고, systemctl이 끝난 뒤 다시 살펴본 프로세스 상태로 결과를 정한다. systemctl의 종료 코드만으로 성공이라 하지 않는다.
  - 읽을 수 없거나 모르는 schema의 기록은 빈 기록으로 보지 않는다. 운영자 정지 표지가 있었는지 알 수 없으므로 감시는 복구하지 않고 1로 끝난다.
  - DB에 두지 않는 것은 내려간 것이 DB일 수 있기 때문이며 migration은 없다. `codeye status`와 `GET /admin/settings`의 `self_recovery`가 이 파일을 읽는다.
  - 되풀이 막기: 실패한 시도 뒤에는 2분, 두 번째 실패 뒤에는 4분을 기다린다. 최근 한 시간 안의 최신 시도 셋이 모두 실패했거나 한 시간에 여섯 번을 시도했으면 자동 복구를 멈춘다(`gave_up`).
  - 여섯 번 시도로 멈춘 것(`too_frequent`)은 한 시간 뒤 스스로 풀린다. 실패로 멈춘 것(`repeated_failures`)은 운영자가 띄울 때까지 그대로다.
  - 인증서 만료 경고 기간을 14일에서 30일로 늘린다. `codeye status`의 issue에 `tls_certificate_expiring`·`tls_certificate_expired`·`tls_certificate_unreadable`을 더한다(상태를 `degraded`로 바꾸지는 않는다). 관리 화면의 서비스 탭이 `GET /admin/settings`의 `tls`로 경고를 보인다.
- 근거:
  - 다른 프로그램이 메모리를 다 써 커널이 이 unit의 프로세스 하나를 죽이자, systemd가 unit 전체를 멈춰 `failed (Result: oom-kill)`로 두었다. 서비스는 사람이 다시 시작할 때까지 내려가 있었고 제품 어디에도 그 사실이 남지 않았다.
  - systemd 259에서 확인한 동작은 이렇다.
    - 기본(`OOMPolicy=stop`): 프로세스 하나가 OOM으로 죽으면 ExecStop을 `SERVICE_RESULT=oom-kill`로 실행한 뒤 남은 프로세스를 모두 끝내고 unit을 `failed`(`Result=oom-kill`)로 둔다.
    - `OOMPolicy=continue`: 죽은 프로세스만 없어지고 unit은 `active (exited)`, `Result=success` 그대로다. ExecStop은 돌지 않는다.
    - `Restart=on-failure`: oneshot·RemainAfterExit unit이 `oom-kill`로 `failed`가 되면 2초 뒤 다시 시작한다. 같은 원인이 남으면 끝없이 되풀이한다.
    - 프로세스가 밖에서 SIGKILL·SIGTERM으로 끝나도 unit은 `active (exited)`, `Result=success`로 남는다. systemd는 알아채지 않는다.
    - `ExecReload=`가 띄운 프로세스는 본 unit의 cgroup에 남는다. 다른 unit에서 `reload`·`start`를 불러도 같다.
    - `systemctl stop`: ExecStop이 `SERVICE_RESULT=success`로 돌고 unit은 `inactive`다.
    - `failed` unit에 `systemctl --user start`를 하면 그대로 다시 시작한다(`reset-failed`가 필요 없다).
    - timer의 `OnStartupSec=`가 이미 지난 manager에서 timer를 켜면 곧바로 한 번 돌고, 그 뒤 `OnUnitActiveSec=` 간격으로 돈다.
  - 감시 unit 하나로 두 경우(unit 전체가 `failed`, unit은 `active`인데 프로세스가 죽음)를 같은 길로 다루고 같은 기록을 남긴다. `Restart=on-failure`는 첫 경우만 다루고, 다시 시작한 사실을 제품이 알 수 없다. 오래된 systemd는 oneshot unit의 `Restart=`를 받지 않는 것으로 알려져 있다.
  - `OOMPolicy=continue`: 분석기와 빌드의 자식 프로세스가 본 unit의 cgroup 안에 있어, 기본값에서는 빌드 하나가 OOM으로 죽어도 PostgreSQL·controller·에이전트가 함께 멈췄다. 이제는 죽은 것만 없어진다. 그것이 분석 도구면 에이전트가 그 실행의 실패로 다루고, 서비스 프로세스면 감시가 1분 안에 다시 띄운다.
- 기각한 대안:
  - unit을 `Type=forking`·`notify`로 바꾸는 안: controller·에이전트·PostgreSQL 셋을 한 주 프로세스로 대표할 수 없고 `codeye start`의 구조를 바꿔야 한다.
  - 기록을 감사 로그에 두는 안: DB가 내려간 동안 쓸 수 없다.
- 한계:
  - `OOMPolicy=continue`에서는 unit 결과가 `success`로 남아 `oom-kill`은 journal에만 있다. 기록은 죽어 있던 프로세스를 적는다.
  - 프로세스가 살아 있지만 응답하지 않는 경우는 다시 띄우지 않는다.
  - `SERVICE_RESULT`를 넘기지 않는 오래된 systemd(232 이전)에서는 OOM 뒤의 ExecStop도 운영자 정지 표지를 남겨 다시 띄우지 않는다.
- 시험: TC-1127이 빌드한 감시 명령을 대리 본 unit과 실제 user manager에서 돌려 확인한다.
- 자세한 동작: [사용자 서비스](OPERATIONS.md#사용자-서비스)

**A137 — 배포판 업그레이드는 새 배포판의 `codeye upgrade` 하나로 한다. 바꾸기 전에 모두 확인하고 이전 실행 파일로 백업하며, 바꾼 뒤 확인한 것만 성공으로 알린다.** (기록 2026-12-10) NFR-003/006과 TC-1150~TC-1169에 대해 다음을 확정한다.

- 정한 것:
  - 운영자가 새 배포판을 이전 배포판 옆에 풀고 그 디렉터리에서 `./codeye upgrade`를 실행한다. Linux에서만 동작한다.
  - 종료 코드: 0 올림, 2 사용법, 3 올릴 것이 없음, 4 바꾸기 전에 멈춤(서비스는 그대로), 5 바꾼 뒤에 실패. JSON 출력은 `schemas/upgrade.schema.json`이다.
  - 서비스는 `--name`의 사용자 unit에서 찾고, unit이 없으면 기록된 프로세스의 실행 파일이 이전 판이다. CODEYE가 쓰지 않은 같은 이름의 unit이나 다른 설정의 unit이면 멈춘다.
  - 새 업그레이드는 서비스가 돌고 있을 때만 시작한다. 백업과 확인이 돌고 있는 DB를 읽기 때문이다.
  - `database.mode: external`은 거부하고 손 절차를 안내한다. 그 schema 갱신은 운영자가 `codeye migrate`로 한다(`ensureSchema`).
  - 바꾸기 전 확인이 하나라도 실패하면 서비스는 그대로 두고 4다. 확인은 `SHA256SUMS`, 설정 읽기, 이전 배포판 디렉터리를 가리키는 설정 값, schema, 진행 중인 attempt, 저장 보고서 열기, 감시 잠금이다. 진행 중인 attempt는 기다리지 않고 거부한다. 노드 id를 읽을 수 없으면 `not_checked`로 적고 통과로 적지 않는다.
  - `--dry-run`은 이 확인만 하고 계획을 출력하며 아무것도 바꾸지 않는다.
  - 백업은 이전 실행 파일의 `codeye backup`으로 한다. `<backup_dir>/codeye-upgrade-<UTC>/`(0700)에 `backup/`, `config/<설정 파일 이름>`, `systemd/`를 둔다. 백업 명령이 0으로 끝난 것만으로 받아들이지 않고, `codeye restore`와 같은 `backup.Verify`를 이 프로세스에서 통과해야 한다.
  - 이전 판이 만든 세트도 이 판이 검사할 수 있다. 세트 형식 `codeye-backup/0.1`과 manifest 구조는 바뀌지 않았고, 이전 판들에는 복원 없이 세트만 검사하는 명령이 없다.
  - 이전 실행 파일이 없으면 새 실행 파일로 백업하고 알린다. 그 세트는 migration 전의 schema를 담고, 복원은 그 migration을 아는 실행 파일로 한다(`backup.Restore`는 세트의 migration이 실행 파일보다 새로울 때만 거부하고 migration하지 않는다).
  - 진행 기록 `<state_dir>/run/upgrade.json`(0600)이 단계를 남긴다. 단계는 `prepared` → `switching` → `started` → `finished`이고, 실패면 `restored`·`restore_incomplete`·`left_stopped`·`checks_failed`다.
  - 첫 정지 직전에 `switching`을 쓰지 못하면 아무것도 멈추지 않고 4로 끝난다. 디스크의 기록이 서비스를 건드렸다고 말하지 않으면 status와 다음 실행이 틀리게 읽기 때문이다.
  - `codeye status`가 끝나지 않은 기록을 issue `upgrade_unfinished`·`upgrade_checks_failed`·`upgrade_restore_incomplete`로 알린다.
  - unit이 있으면 이전 판을 `systemctl --user stop`으로 멈추고, unit을 새 실행 파일로 쓴 뒤 `systemctl --user start`한다. PATH와 설정 경로는 이전 unit의 것을 그대로 쓴다.
  - restart 대신 stop·start로 나눈다. 이전 판을 이전 판의 ExecStop이 멈추게 하고(daemon-reload 뒤의 restart는 새 실행 파일의 stop을 돌린다), unit 파일을 바꾸는 동안 서비스가 멈춰 있게 하기 위해서다.
  - 본 unit의 enable 상태는 운영자가 둔 그대로다. 감시 timer는 이전 설치에 없었을 때만 enable·시작한다.
  - unit이 없으면 이전 실행 파일의 `codeye stop` 뒤 새 실행 파일의 `codeye start`(`up`이 아니다)를 한다.
  - 프로세스가 모두 멈췄어도 `codeye stop`이 0이 아니게 끝났거나, unit이 ExecStop의 실패로 `failed`가 되었거나, unit이 active로 남았으면 새 판을 시작하지 않는다(5, `left_stopped`). 정리가 확인되지 않은 작업 위에 새 판이 lease를 다시 잡는 일을 운영자가 보기 전에 하지 않기 위해서다.
  - 이전 판이 멈추지 않고 계속 돌면 unit을 쓰지도 새 판을 시작하지도 않는다. 이전 판의 시작 경로를 한 번 불러 운영자 정지 표지를 지우고 unit을 `active`로 되돌린다. 모두 확인되면 `restored`, 아니면 `restore_incomplete`다.
  - 실행 내내 SIGHUP과 SIGPIPE를 무시한다. 첫 정지 전의 중단은 서비스를 바꾸지 않고 4로 끝난다. 첫 정지부터는 중단이 취소하지 않는 context로 돌아, 바꾸기와 뒤의 확인(또는 되돌리기)을 끝까지 한다.
  - 하위 명령은 허용 목록의 환경만 받는다. `HOME`, `USER`, `LOGNAME`, `LANG`, `TZ`, `TMPDIR`, `XDG_CONFIG_HOME`·`XDG_DATA_HOME`·`XDG_STATE_HOME`·`XDG_CACHE_HOME`·`XDG_RUNTIME_DIR`, 프록시와 CA 변수, unit이나 셸의 PATH다. 모델 키 변수, Git 토큰 변수, `CODEYE_DATABASE_URL`·`PG*`는 넘기지 않는다. 그래서 셸에 있던 키가 업그레이드 중에 저장되지 않는다(`codeye start`도 `WriteModelSecretFromEnv`로 환경의 키를 저장한다).
  - 업그레이드는 감시(A135)의 잠금(`run/service-watch.lock`)을 바꾸기 전 확인에서 잡아 끝까지 쥔다. 그동안 timer가 돌린 감시는 `another watch is running` 한 줄을 내고 0으로 끝난다. 잠금은 프로세스가 끝나면 풀리므로 업그레이드가 끊겨도 감시가 영원히 멈추지 않는다.
  - 잠금이 없으면 unit을 새로 쓰고 새 `codeye start`가 실패했을 때, 감시가 같은 시작을 다시 요청하고 복구로 기록한다. 끝에 서비스를 멈춰 둘 때는 `codeye stop`의 운영자 정지 표지(`codeye_stop`)를 그대로 쓴다. 다른 표지나 잠금을 새로 두지 않는다.
  - 바꾼 뒤 확인이 하나라도 실패하면 서비스는 돌게 둔 채 5이고 기록은 `checks_failed`다. 행 수는 직접 센다. 두 번째 백업을 하지 않는다.
  - 줄어든 행 수는 실패로 알린다. 잃은 행을 찾는 것이 이 확인의 목적이고, 판단은 백업과 비교한 운영자가 한다. 운영자는 `codeye upgrade --accept-checks`로 기록을 `finished`로 바꾼다.
  - `schema`, `reports_after`, `record`의 실패는 받아들이지 않는다. 원인을 고치거나 백업을 복원한다.
  - 새 시작이 실패하면 schema가 올라갔는지를 DB에서 정한다. 읽지 못하면 올라간 것으로 본다.
    - 올라가지 않았고 이전 실행 파일이 있으면 unit 파일을 되돌리고 이전 판을 다시 시작한다(`restored` 또는 `left_stopped`).
    - 올라갔거나 이전 실행 파일이 없으면 이전 판을 띄우지 않고 멈춰 둔다(`left_stopped`). 이전 실행 파일은 새 schema에서 시작하지 않기 때문이다.
  - 다시 실행하면 진행 기록을 보고 이어 하거나 처음부터 한다. 기록의 백업이 6시간보다 오래되었거나 기록 뒤에 서비스가 돌았을 수 있으면 새로 백업한다. 6시간은 하루 안의 짧은 중단은 그대로 잇고, 그보다 긴 공백에는 사용자의 변경이 끼었을 수 있다고 보는 경계다.
  - 이 명령은 아무것도 지우지 않는다. 업그레이드는 데이터를 스스로 되돌리지 않는다.
- 근거:
  - 설치한 서비스를 새 배포판으로 올리는 일은 손으로 여덟 단계쯤이어서 설치와 운영이 너무 복잡했다.
  - 이전 실행 파일로 백업해야 문서의 되돌리기(백업 당시의 실행 파일로 복원)가 그대로 된다.
  - 모든 확인을 바꾸기 전에 하면 실패의 대부분은 서비스를 건드리지 않고 끝난다. 바꾼 뒤의 실패는 schema가 올라갔는지에 따라 할 수 있는 일이 다르므로 그 둘을 나눈다.
  - 손 절차는 그대로 둔다. 외부 DB나 이 명령이 거부하는 경우의 길이다.
- 기각한 대안:
  - 진행 중인 작업이 끝나기를 기다리는 안: 끝이 정해지지 않은 기다림이 생긴다. 거부하고 다시 실행하게 한다.
  - 실패하면 백업을 자동 복원하는 안: 복원은 새 `state_dir`를 요구하고 업그레이드 뒤의 데이터를 잃으므로 운영자가 정한다.
  - 감시 timer를 업그레이드 동안 끄는 안: 이미 돌고 있는 감시를 막지 못하고, 업그레이드가 끊기면 timer가 꺼진 채 남는다.
  - 멈추기가 0이 아니게 끝나도 프로세스가 모두 멈췄으면 경고로 적고 새 판을 시작하는 안: `recovery_required`(정리를 확인하지 못한 취소)를 운영자가 보기 전에 새 판이 그 위에서 작업을 다시 잡는다.
  - 백업 성공을 이전 판의 별도 검사 명령으로 확인하는 안: 이전 판들에는 그런 명령이 없고, 세트 형식이 같으므로 이 판의 `backup.Verify`가 `restore`와 같은 검사를 한다.
- 한계:
  - unit으로 띄운 서비스의 프로세스는 unit의 cgroup에 있어 `systemctl stop` 뒤에 남지 않는다. 그래서 "멈추기에 실패한 뒤 이전 판이 그대로 다 돎" 경로는 unit 없는 설치나 unit 밖에서 띄운 서비스에서만 일어난다.
  - 이전 배포판의 `codeye backup`이 `--output`과 `--format json`을 알아야 한다(v0.1.0부터 있다).
  - 다른 머신의 노드는 올리지 않는다.
- 자세한 동작: [배포판 업그레이드](OPERATIONS.md#배포판-업그레이드)

**A130 — PostgreSQL 서버 프로그램을 배포팩에 싣고, 설치된 PostgreSQL은 그대로 쓸 수 있다.** (기록 2026-12-09) REQ-001/004/030, NFR-006과 TC-1040~1045에 대해 다음을 확정한다.

- 정한 것:
  - 배포 파일을 풀고 `./codeye up`만 하면 되도록, 소스에서 최소 구성으로 빌드한 PostgreSQL 17.12 프로그램을 팩의 `postgres/`에 싣는다.
  - A38의 "설치된 프로그램만 쓴다"를 이 범위에서 바꾼다. 내려받기 금지, 명시한 디렉터리의 배타성, 주 버전 거부, 백업·복원은 그대로다.
- 근거:
  - 첫 시작의 가장 큰 걸림이 PostgreSQL 설치(권한·버전·패키지 이름)였다. 배포 파일에 두면 일반 계정 하나로 시작하고, 폐쇄망에서도 팩 하나로 시작한다. 설치 때 내려받지 않는다.
  - 찾는 순서는 새 설치에서 번들이 먼저, 기존 cluster에서는 같은 주 버전의 설치본이 먼저(이전 동작 유지)다. 번들은 주 버전이 같을 때만 쓴다. 명시한 설정이 있으면 번들을 보지 않는다.
  - 번들은 `<실행 파일 디렉터리>/postgres/bin`이라 `web/dist`처럼 실행 파일 옆의 배포 구조에 기댄다. 실행 파일만 복사한 경우는 이전과 같다.
  - external 모드는 번들을 쓰지 않는다. 번들이 OpenSSL 없이 빌드되어 `pg_dump`가 `sslmode=require` 이상의 TLS 연결을 하지 못한다. 관리형 cluster는 `127.0.0.1`과 Unix socket만 쓰므로 영향이 없다.
  - 번들은 AlmaLinux 8(glibc 2.28) 이미지에서 빌드해 glibc 2.28 이상 배포판(UBI 8.10 포함)에서 돈다.
  - 빌드와 증명은 [postgres-bundle 워크플로](../.github/workflows/postgres-bundle.yml)가 한다. 소스·zlib·이미지의 해시와 다이제스트를 고정한다. 팩은 게시한 번들을 `scripts/postgres_bundle.json`의 SHA-256으로만 받는다.
  - 이미지의 패키지 버전을 고정하지 않아 같은 입력의 재빌드가 같은 바이트라는 보장이 없다. 그래서 팩 빌드는 번들을 다시 만들지 않는다. 해시가 없으면 `offline_pack.py build --postgres-bundle`이 실패한다.
  - 번들에 `psql`을 넣어(0.5 MB) doctor의 프로그램 목록과 연결 확인을 바꾸지 않았다.
- 기각한 대안:
  - 설치 때 내려받는 안: 외부 다운로드를 조용히 쓰지 않는 방침과 폐쇄망에 맞지 않는다.
  - 미리 빌드된 배포본(바이너리 아카이브): 필요한 프로그램(`initdb`·`pg_dump` 등)이 빠졌거나, glibc 2.34 이상을 요구하거나, 17이 없거나, 많은 공유 라이브러리를 끌고 왔다. 지원 범위의 가장 낮은 배포판(UBI 8.10, glibc 2.28)에서 돌 수 있어야 해서 쓰지 않았다.
  - OpenSSL을 넣는 안: 라이브러리와 보안 갱신 책임이 팩으로 온다. 관리형 cluster에 TLS가 필요 없어 넣지 않았고, 그 결과가 위의 external 모드 제한이다.
  - 시스템 패키지(deb·rpm): 배포판마다 다르고 root가 필요하다.
- 한계:
  - 번들은 `C` 로케일(CODEYE cluster와 같다), ICU·readline·OpenSSL·libxml·확장(contrib) 없이 만든다. `psql`에 줄 편집이 없다.
  - amd64·arm64 번들은 `postgres-bundle` 워크플로가 빌드·증명해 사전 릴리스(`postgres-bundle-17.12-1`)로 게시한다.
  - 번들의 주 버전(17)이 기존 cluster와 다르면 시작하지 않고 `database.postgres_bin_dir`를 안내한다. 주 버전을 올리는 길은 백업·복원이다.
- 자세한 동작: [프로그램 찾기와 번들](OPERATIONS.md#관리형-postgresql) · [배포팩](OPERATIONS.md#폐쇄망-배포팩) · [첫 시작](GUIDE.md#첫-시작)

## 여러 노드와 운영 수용

**A48 — 사람의 정리 확인으로 `recovery_required`를 끝낸다.** (기록 2026-11-20) REQ-021/022, NFR-003과 TC-246·TC-247에 대해 다음을 확정한다. A32 6과 A40의 열린 항목(정리를 확인하지 못한 실행의 복구)을 닫는다. 확인 뒤 다시 실행하는 3은 작업을 모두 마친 run에 한해 A140이 바꿨다.

1. **증거는 사람의 확인이다.** 노드가 정리를 확인하지 못한 attempt는 시간이 지나도 깨끗한 것으로 바꾸지 않는다. 노드 사망·철회·복원 fence, 확인할 수 없는 프로세스 그룹이 그런 경우다.
   - `POST /runs/{id}/recover`(본문 `{"cleanup_confirmed": true}`만 받는다)와 `codeye run recover --id RUN --confirm-cleanup`이 "그 attempt의 프로세스가 노드에 남지 않았다"는 확인을 받는다.
   - 확인이 없으면 API는 400, CLI는 종료 코드 2다.
   - 한 트랜잭션이 attempt를 `released`·`confirmed`로 두고 예약을 풀고 남은 task를 닫고 run을 `failed`로 바꾼다(이벤트 `attempt.cleanup_confirmed`, 사유 `operator_confirmed`).
   - 같은 트랜잭션에 `run.recovery_confirmed` 감사 행을 쓴다. 누가 언제 확인했는지가 증거다.
2. **누가 확인하나.** 그 프로젝트를 실행할 수 있는 사용자(재시도와 같은 권한)와 운영자 CLI다.
   - 개인 모드 사용자가 직접 정리할 수 없으면 쓸 수 없는 제품이 되므로 관리자 전용으로 두지 않았다.
   - 웹은 확인 상자를 체크해야 단추가 켜진다.
3. **확인 뒤 다시 실행.** 확인 뒤 기존 재시도 규칙(A40)으로 다시 넣는다.
   - 고정 snapshot을 heartbeat가 신선한 노드가 갖고 있으면 같은 run, 아니면 같은 요청의 새 run이다.
   - 운영자 CLI는 요청자 대신 넣는다(감사 행위자 `system`).
   - 요청자가 권한을 잃었으면 확인은 남고 run은 보통의 `failed`이며 출력이 `not_queued`와 사유를 적는다.
4. **재시도의 snapshot 보유.** 재시도가 snapshot을 "가진 노드"로 세는 것은 철회되지 않고 heartbeat가 신선한(`NodeStaleAfter`) 노드뿐이다.
   - 죽은 노드에 묶인 같은 run은 영원히 대기하기 때문이다.
   - 노드가 고정 snapshot을 읽지 못하고 `snapshot_unavailable`로 끝내면 그 노드의 위치 기록을 지운다.

- 기각한 대안: 일정 시간 뒤 자동 해제, 노드 재등록 때 자동 해제. 둘 다 확인되지 않은 정리를 깨끗하다고 간주해 같은 작업이 두 번 실행될 수 있다.
- migration 0013이 감사 action을 더한다.
- 자세한 동작: [실행](EXECUTION.md#장애-처리) · [API](API.md#정리-확인)

**A139 — 정리를 확인하지 못한 까닭을 닫힌 코드로 끝까지 싣고, `recovery_required` 화면은 원인을 둘로 나눠 말한다.** (기록 2026-12-12) REQ-021/022, NFR-005와 TC-1174~TC-1181에 대해 다음을 확정한다.

- 정한 것:
  - 까닭은 자유 문장이 아니라 닫힌 코드 목록이다. `nodeproto.CleanupNoteCodes`에 실행기의 13개와 에이전트의 5개가 있다([결과 상태](EXECUTION.md#결과-상태)).
  - 까닭은 실행기 → 워커의 `process_ended` → 에이전트 journal → 결과 manifest의 실행 기록 → 완료 요청(작업 키와 함께, 최대 32개) → `attempts.cleanup_notes`(migration 0025)·`attempt.finished` → run 화면 `recovery`·`codeye run status`로 간다.
  - 각 단계는 목록 밖의 코드를 버리고, 그 때문에 기록·완료를 거절하지 않는다. 결과 manifest만은 검증 규칙으로 막으며, 워커가 manifest에 쓰기 전에 걸러 낸다.
  - 필드가 없는 이전 journal·manifest·행은 "까닭이 기록되지 않음"으로 읽는다.
  - 까닭은 완료 digest에 들어간다. 까닭이 없으면 digest가 이전과 바이트까지 같아, 이전 노드의 재전송도 같은 영수증을 받는다.
  - 원인은 저장하지 않고 attempt에서 정한다. 완료 보고(digest)가 있으면 `cleanup_unconfirmed`, 없으면 lease가 만료된 것이므로 `lease_expired`다. `recovery_required` attempt를 만드는 길은 이 둘뿐이다.
  - 화면은 원인을 쉬운 말로, 까닭을 코드마다 쉬운 말 한 문장으로 보인다. 코드와 작업 키는 기술 세부 정보에만 둔다. 모르는 원인·코드는 중립 문장이다.
  - "마지막 단계"는 아직 돌던 단계가 있을 때 그 마지막 것만 말하고, 모든 단계가 끝났으면 말하지 않는다.
  - 확인 권한이 없는 사람에게도 원인과 까닭은 보인다.
  - 보고서와 보고서 생성기는 바뀌지 않는다. 생성기는 manifest의 실행 기록에서 필요한 필드만 옮긴다.
  - journal 압축은 끝나지 않은 attempt의 "소스 확보가 정리를 확인하지 못함" 기록도 다시 쓴다. 그래야 압축 뒤의 재시작 복구와 완료의 까닭이 그 불확실성을 잃지 않는다.
- 이유:
  - 화면이 원인과 다르게 "분석하던 컴퓨터가 응답하지 않아"라고 말했고, 모든 단계가 끝났는데도 앞에서 스스로 실패한 단계를 "마지막 단계"로 적은 일이 있었다(A138의 실행).
  - 목록 밖의 코드로 기록·완료를 거절하면 열린 intent나 lease 만료로 이어져, 원인이 틀린 더 나쁜 `recovery_required`가 된다.
- 한계: 완료를 끝낸 실행도 확인하면 처음부터 다시 실행되는 것과, 끝난 실행의 보고서가 확인 전까지 게시되지 않는 것은 A140이 다룬다.
- 자세한 동작: [결과 상태](EXECUTION.md#결과-상태) · [lease와 만료](EXECUTION.md#lease와-만료) · [중단 확인 필요](GUIDE.md#중단-확인-필요) · [정리 확인](API.md#정리-확인)

**A140 — 작업을 모두 마친 run은 정리 확인 전에 보고서를 게시하고, 확인은 그 run을 결과로 끝내며 다시 실행하지 않는다(A48을 다듬는다).** (기록 2026-12-12) REQ-021/022, NFR-003/005와 TC-1182~TC-1190에 대해 다음을 확정한다.

- 정한 것:
  - **"불확실하면 recovery_required로 남긴다"는 글자 그대로 지킨다.** 이런 run도 사람이나 노드가 정리를 확인할 때까지 `recovery_required`이고, attempt도 `recovery_required`(cleanup `uncertain`)다. 노드 예약과 노드의 작업 사본 보호도 그대로다.
  - 상태로 판단하는 모든 곳은 바뀌지 않으므로 이 run을 끝난 것으로 보지 않는다. 프로젝트 삭제, 소스 목록, 재시도 거절, 프로젝트·노드 실행 한도, 스케줄러, 보존 정리가 그렇다.
  - 보고서 게시는 run의 상태를 바꾸지 않고 version만 올린다. 화면이 새 보고서를 다시 읽게 하기 위해서다.
  - **"작업을 모두 마친" attempt**는 세 조건을 채운다. 노드가 완료를 `succeeded`나 `partial`로 보고했고, finalized 결과 manifest가 있고, 보고서 거절이 없다. 노드의 그 보고는 run이 `finalizing`이고 task가 모두 끝났을 때만 받는다.
  - 노드의 보고는 `attempts.completion_outcome`(migration 0026)에 남긴다. `completion_status`는 controller가 정한 run 상태라서 정리가 불확실하면 `recovery_required`가 되어 그 결과를 잃기 때문이다. 이 열이 생기기 전의 attempt는 NULL이고 이전처럼 다룬다.
  - **게시.** 게시기는 이런 run을 `finalizing`과 같은 입력으로 짓는다(최종 상태 미정).
  - 생성기는 이미 attempt의 cleanup `uncertain`을 받아 한계 `cleanup_uncertain`을 붙이고 상태를 `partial` 이하로 정한다. 그래서 생성기와 그 판(`BuilderVersion`)은 바뀌지 않는다. 같은 입력이면 같은 보고서다.
  - 게시는 평소처럼 pull request 댓글을 넣는다. 추세·기준선은 run 상태가 아니라 보고서 상태로 고르므로 이 보고서를 쓴다.
  - 입력이 같아 건너뛰기(A97)는 기준 run이 `completed`·`partial`이어야 하므로, 확인 전에는 이 run을 기준으로 삼지 않는다.
  - **미루는 경우.** 결과 manifest가 정리를 `confirmed`라 적었는데 attempt는 `uncertain`이면 게시를 확인 뒤로 미룬다. 거절은 기록하지 않고, 한 controller에서 manifest를 한 번만 읽는다.
  - 이 경우는 워커가 manifest를 쓴 뒤 에이전트가 자기 journal에서 불확실(열린 소스 확보, 끝 기록 없는 프로세스, 깨진 journal)을 찾아 완료를 `uncertain`으로 보낸 때다.
  - 생성기는 불확실한 attempt에 대해 정리를 확인했다는 manifest를 `cleanup_mismatch`로 받지 않고 task 행만으로 보고서를 짓는다(`internal/report/build_contributions.go`). 그러면 확인이 run을 분석 결과가 빠진 보고서로 끝내게 되기 때문에 미룬다.
  - 확인 뒤에는 attempt와 manifest가 모두 `confirmed`라 보통의 `finalizing` 게시이고 한계 `cleanup_uncertain`이 없다. 노드의 정리 확인 뒤 게시해 온 것과 같다.
  - **확인.** 사람의 확인(`POST /runs/{id}/recover`, `codeye run recover`)이나 소유 노드의 `confirmed` 정리 보고가 오면, 한 트랜잭션에서 attempt와 예약을 풀고 run을 `finalizing`으로 옮긴다(이벤트 `attempt.cleanup_confirmed`, 페이로드 `ends_with: results`).
  - 보고서가 이미 게시됐으면 같은 트랜잭션에서 그 보고서의 상태로 끝낸다(이벤트 `run.status`, 사유 `report_published_before_cleanup_confirmed`). 아직이면 게시기가 보통의 `finalizing` run처럼 게시하며 끝낸다.
  - 다시 실행하지 않는다. API는 200과 `retry: "finished"`, CLI는 `"retry": "finished"`다. 보관한 프로젝트도 같다. 감사 `run.recovery_confirmed`와 노드에 전하는 운영자 확인(A110)은 그대로다.
  - **나머지는 A48 그대로다.** lease 만료, 결과 manifest 없음, `failed`·`cancelled` 완료, 보고서 거절, NULL 결과의 attempt는 확인하면 run을 `failed`로 두고 다시 실행한다.
  - **상태 기계.** run 전이에 `recovery_required → finalizing` 하나를 더한다. DB의 `codeye_runs_guard`는 이 전이와 이어지는 `finalizing → completed·partial·failed`를 이미 허용하므로 바꾸지 않는다. 호출하는 쪽(확인 두 곳)이 위 조건을 확인한 뒤에만 이 전이를 쓴다.
  - **화면.** run 화면의 `recovery.on_confirm`(`finish`·`retry`)이 확인 전에 할 일을 말한다. `finish`면 화면은 보고서를 보이고, "분석은 끝났고 정리 확인만 남았다", "확인해도 다시 실행하지 않는다"고 말하며 단추는 **확인만 기록**이다. `codeye run status`는 `on confirm` 줄을 적는다.
- 이유: 작업을 모두 마치고 결과 manifest까지 올린 run이 정리 하나를 확인하지 못해 보고서 없이 기다렸고, 확인하면 A48 3에 따라 처음부터 다시 실행됐다(A138의 실행). 결과는 이미 있는데 사용자는 그것을 볼 수 없었고 같은 분석에 자원을 다시 썼다.
- 기각한 대안:
  - 게시와 함께 run을 `completed`·`partial`로 끝내고 attempt만 `recovery_required`로 남기는 안: run 상태로 판단하는 곳마다 attempt를 따로 봐야 하고, 하나라도 놓치면 확인되지 않은 정리를 끝난 것으로 다루게 된다.
  - 미루는 경우를 없애도록 생성기 규칙을 바꾸는 안: 생성기 판을 올려야 하므로 이 결정에서는 하지 않는다.
- 자세한 동작: [완료와 정리](EXECUTION.md#완료와-정리) · [lease와 만료](EXECUTION.md#lease와-만료) · [정리 확인](API.md#정리-확인) · [중단 확인 필요](GUIDE.md#중단-확인-필요)

**A49 — 보존 정리(retention).** (기록 2026-11-20) REQ-018, NFR-006/007과 TC-248에 대해 다음을 확정한다. A32 4의 "정리 정책은 후속"을 닫는다. 1의 자동 정리는 A98이 바꿨다.

1. **명시적 명령, 기본은 dry run.** `codeye cleanup --older-than 30d`가 지울 것을 보여 주고 `--apply`가 있을 때만 지운다. 기준은 1시간보다 짧을 수 없다.
   - A98이 controller와 노드의 주기적 정리를 더했다. 기본 방식 `report`는 세기만 하므로 "설정하지 않으면 아무것도 자동으로 지우지 않는다"는 그대로다.
2. **지우는 것.** 끝난 run(`completed`·`partial`·`failed`·`cancelled`·`skipped`)의 오래된 원시 산출물 내용이다. 역할은 `stdout`·`stderr`·`raw_output`·`other`다.
   - 노드에서는 오래된 snapshot 사본(`acquire-*`), 작업 사본(`ws-*`, 열린 journal attempt 것은 제외), 은퇴한 에이전트 디렉터리(`agent.retired-*`)를 지운다.
   - 보고서, 관찰(`observations`), manifest, DB 행은 남긴다. 보고서는 저장된 바이트로 그대로 열린다.
3. **지운 사실을 남긴다.** 행을 지우지 않고 `artifacts.content_removed_at`(한 번만 설정, migration 0013)을 적는다.
   - 한 건의 `storage.retention_applied` 감사 행이 개수·바이트·기준 일수를 담는다.
   - 실행 화면과 `GET /runs/{id}`의 `raw_evidence_removed_at`이 "원시 증거가 삭제됨"을 알린다.
   - 파일은 DB가 커밋된 뒤, 남은 행이 참조하지 않을 때만 지운다. 백업과 산출물 상한은 지운 내용을 세지 않는다.
4. **감사 기록은 지우지 않는다.** 감사 표는 append-only(TC-153)이고 정리 자체가 감사 대상이라 보존 정리 대상에서 뺐다.

- 기각한 대안: 상한 도달 때 오래된 것부터 자동 삭제. 사용자가 모르는 사이 근거가 사라진다.
- 자세한 동작: [운영](OPERATIONS.md#보존-정리) · [보안](SECURITY.md#보관과-삭제)

**A50 — 로그아웃 뒤 지속 실행은 systemd 사용자 unit.** (기록 2026-11-20) NFR-003과 TC-249에 대해 정한다. A32 1의 "systemd 등록은 하지 않았다"를 Linux에서 바꾼다.

- `codeye service install`이 `~/.config/systemd/user/<name>.service`에 oneshot unit을 쓰고 `systemctl --user enable`을 실행한다. unit은 `codeye start`·`codeye stop`을 실행한다(`RemainAfterExit=yes`, 절대 경로, 명시적 PATH, 정지 시간 = drain + 취소 + 60초).
- 바로 시작하지 않는다. 이미 `codeye up`으로 띄운 설치를 unit 밖에서 한 번 더 띄우지 않기 위해서다(시작은 `systemctl --user start`).
- `uninstall`은 설정 없이 동작하고 CODEYE가 쓴 unit만 지운다.
- `up --no-open` 대신 `start`를 쓴다. 로그인 링크가 journal에 남지 않게 하기 위해서다.
- 로그아웃 뒤 유지는 `loginctl enable-linger`가 필요하며 CODEYE가 바꾸지 않는다.
- root 권한의 시스템 unit과 Windows Service는 만들지 않는다.
- 자세한 동작: [운영](OPERATIONS.md#사용자-서비스)

**A51 — 여러 노드 운영의 범위.** (기록 2026-11-20) REQ-018/019/021/022, NFR-002/003과 TC-21·TC-22·TC-250~254에 대해 다음을 확정한다.

1. **도구는 배정 기준이 아니다.** 배정은 `analysis:<profile>`, `source:local:<root>`(등록 token의 root 허가 포함), `source:git:<host>`, 고정 snapshot 위치만 본다.
   - 노드는 기준 분석기가 하나라도 쓸 수 있을 때만 `analysis:deep-review`를 알린다(`--advertise-without-baseline` 예외).
   - 그래서 도구가 하나도 없는 노드는 일을 받지 않는다. Python 도구만 있는 노드는 Go 프로젝트를 받아 Go 작업을 `unsupported`(`tool_not_configured`)로 끝낸다.
   - 언어·도구 단위 배정은 능력 이름과 claim 조건을 넓혀야 한다. 한 run이 여러 언어를 가지므로 "할 수 있는 노드"의 정의가 정해지지 않았다.
   - 운영자는 같은 root를 맡는 노드에 같은 도구를 둔다.
   - 빠진 도구는 보고서와 비교에서 성공으로 보이지 않는다.
2. **drain 중인 노드는 증감 계획에서 빠진다.** drain 중인 에이전트는 heartbeat에서 `worker_scaling`을 static으로, `analysis:*` 능력을 비워 보낸다.
   - 이유: 이 규칙이 없으면 controller가 drain 중인 노드에 `start_worker`를 계획했고, 노드가 적용하지 않은 그 시작이 `StartTimeout`(90초) 동안 pool 예산을 쥐었다.
   - 대기 run의 사유는 다른 노드가 없으면 `no_capable_node`다.
3. **활성 controller는 하나다.** 두 controller를 같은 DB에 띄우는 구성은 지원하지 않는다. sweep·증감 결정의 잠금(`SKIP LOCKED`)이 겹친 실행을 해치지 않게 한다.
4. **한 호스트 시험.** 여러 노드 시험은 한 WSL2 호스트의 노드 신원 여럿(각자 상태 디렉터리·도구·root), SIGSTOP/SIGKILL, 로컬 TCP 프록시 차단, PostgreSQL 정지로 한다.
   - 측정 시각은 이 호스트의 값이며 보장값이 아니다.
   - 여러 물리 노드, NFS, 실제 네트워크 분할은 실제 환경에서 시험한다([로드맵](ROADMAP.md)).

[실행](EXECUTION.md#여러-노드에서-확인한-것) · [운영](OPERATIONS.md#장애-대응-runbook)

## 진행 단계 기록

**A20 — 단계 기록.** (기록 2026-11-18) REQ-005/013/016/022와 TC-96~99에 대해 다음을 확정한다.

1. 표시 단계는 워커가 계획 시 task마다 선언하고 서버가 enum을 검증해 한 번만 저장한다.
   - key 접두어로 추정하거나 migration에서 채우지 않는다.
   - 단계가 없는 task가 하나라도 있으면 실행 전체를 `not_recorded`로 표시한다.
   - 재시도에서 저장값이 NULL이면 새 워커의 선언을 한 번 기록하고 이벤트를 남긴다.
2. 탐색 사실만 남은 실행은 의미 있는 결과가 있으므로 `failed`가 아니라 `partial`이다.

[보고서와 화면](REPORT.md)

## 분석 단계

A200~A207은 [분석 단계로 다시 세우기](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/ROADMAP.md#분석-단계로-다시-세우기)의 설계다. 그 뒤의 결정은 구현하며 정한 것이다.

**A200 — 단계마다 새 대화로 시작하고, 앞 단계에서 이어받는 것은 저장한 결과뿐이다.** (기록 2026-12-22) REQ-055, REQ-056, REQ-061과 TC-1657~TC-1659, TC-1669에 대해 다음을 확정한다.

- 결정:
  - 열세 단계를 차례로 실행한다. 단계마다 모델의 대화를 새로 열고, 그 단계의 지침과 앞 단계가 남긴 결과를 준다.
  - 테스트와 코드 검토는 점검 목록을, 구현 확인은 약속 목록을 묶음으로 나눠 묶음마다 대화를 따로 연다. 문제 재확인은 문제마다 하나다. 나머지 단계는 대화 하나다. 앱 실행·QA는 A242가 묶음으로 바꿨다. 단계의 상태는 그 단계의 모든 대화가 남긴 기록을 합쳐 정한다.
  - 단계는 결과 양식의 자기 부분을 제출하고 끝난다. 플랫폼이 양식을 검사하고 상태를 정한다.
  - 도구로 할 수 있는 일은 지금처럼 플랫폼이 먼저 한다. 모델은 그 결과를 받아 읽고 판단한다. 플랫폼 밖에서 지침만 쓰는 모델은 도구 결과가 없으면 프로젝트에 맞는 도구를 직접 돌린다. 지침이 두 경우를 모두 적는다.
  - 한 단계가 못 함으로 끝나도 다음 단계로 간다. 앱을 띄우지 못하면 앱 실행·QA와 부하 테스트가 그 이유로 못 함이 되고, 코드를 읽는 단계는 계속한다.
  - 모델이 없는 설치, 소스를 모델에 보내지 않기로 한 프로젝트, OpenCode 1.x, 도구 호출을 확인하지 못한 모델에서는 도구로 되는 부분만 하고 나머지는 못 함과 필요한 조건으로 남긴다. 파일을 잘라 보내는 발췌 검토로 되돌아가지 않는다.
  - 단계와 대화마다 시간 한도가 있다. 값은 손 시험에서 걸린 시간으로 정한다. 한도에 걸린 단계는 그때까지 제출한 결과로 일부나 못 함이 된다.
  - 지침은 `prompts/guide/`에 공통 글 하나와 단계마다 글 하나로 둔다. 파일 이름은 단계가 하는 일로 짓는다. 결과 양식은 `schemas/`의 JSON schema 하나다. 플랫폼과 손 시험이 같은 파일을 쓴다.
  - 플랫폼의 구현은 기존 테스트 실행기처럼 따로 선 작업으로 둔다. 작업 key는 `stage.*`다. OpenCode 세션과 도구 서버의 코드는 함께 쓴다. 지금 있는 두 검토 경로의 계획, 지침, 기록은 쓰지도 고치지도 않는다. 기본값을 바꾼 뒤 통째로 지울 수 있어야 한다.
- 견준 방식:

| 방식 | 좋은 점 | 나쁜 점 |
|---|---|---|
| 단계마다 새 대화, 저장한 결과를 이어받음(선택) | 도중에 끊겨도 끝난 단계가 남는다. 단계마다 기록이 갈려 상태를 기록으로 정할 수 있다 | 앞 단계에서 읽은 내용이 결과에 적히지 않으면 사라진다 |
| 지침 전체를 긴 대화 하나에 주고 끝까지 맡김 | 만들기 가장 쉽다 | 대화가 길어질수록 앞 지침에서 벗어난다. 끊기면 뒤 단계가 모두 없다. 단계의 끝을 모델의 말로 정하게 된다 |
| 플랫폼이 정해 둔 명령만 돌리고 모델은 읽음 | 가장 고르다 | 프로젝트마다 다른 실행 방법을 미리 정할 수 없다. 모델이 직접 해 본다는 목적(D15)에 맞지 않는다 |

**A201 — 모델의 명령은 플랫폼의 명령 도구로만 받고 격리 공간에서 실행한다. 모델을 부르는 OpenCode는 그 공간 밖에 있다.** (기록 2026-12-22) REQ-011, REQ-015, REQ-057, NFR-006과 TC-1660~TC-1664, TC-1671에 대해 다음을 확정한다. 앱 실행·QA가 여러 대화에서 DB를 이어 쓰는 것은 A242가, 준비 단계에서 닿는 곳은 [A253](#분석-단계)이 정한다.

- 결정:
  - 모델은 명령 실행, 오래 도는 앱의 시작·중지, 파일 읽기, 결과 제출 도구를 플랫폼의 도구 서버에서 받는다. OpenCode의 내장 도구는 지금처럼 끈다.
  - 모델이 쓴 명령은 공간 안의 셸에 인자 하나로 넘긴다. 플랫폼이 가진 값과 이어 붙이지 않는다.
  - 명령은 격리 공간에서 돈다. 공간은 실행이 필요한 단계마다 하나를 열고 그 단계가 끝날 때 닫는다. 작업 사본, 임시 홈, 명령 번호는 attempt의 모든 단계가 이어 쓰고, 프로세스와 앱은 단계의 것이다. Linux의 사용자·마운트·네트워크·PID namespace로 만든다. 시스템과 노드의 도구 경로는 읽기 전용이고, 쓸 수 있는 것은 작업 사본과 임시 홈이다. 서비스 계정의 홈에서는 도구 경로만 보인다. 명령은 플랫폼 계정의 uid로 돈다([A178](#소스와-실행)과 같은 계정 대응).
  - 네트워크는 안쪽 loopback뿐이다. 빌드·실행 준비 단계에서만 워커가 연 통로로 정한 패키지 저장소에 닿는다. 통로는 주소를 확인하는 중계기이고 안쪽에서는 loopback 포트로 보인다. 뒤 단계에는 통로가 없으므로 이 단계가 테스트와 개발에 쓸 패키지까지 받아 둔다.
  - 모델 주소와 키는 OpenCode와 함께 밖에 남는다. 분석 대상 코드와 모델의 명령이 그것을 읽을 길이 없다.
  - 저장소 코드 실행 허가([신뢰와 실행 권한](EXECUTION.md#신뢰와-실행-권한))를 그대로 적용한다. 허가가 없거나 namespace를 만들 수 없는 노드에서는 실행이 필요한 단계를 못 함으로 남기고 나머지를 계속한다.
  - 정한 시간 안에 끝나지 않은 명령은 번호를 돌려주고 계속 돈다. 모델은 그 번호로 출력을 이어 읽거나 중지한다. 긴 빌드 하나가 모델 세션의 무응답 제한에 걸리지 않는다.
  - 한도를 넘은 출력은 앞과 뒤를 남기고 잘렸다고 적는다. 잘린 출력은 단계의 실패가 아니다.
  - 작업 사본 하나를 모든 단계가 이어 쓴다. 단계가 끝나면 스냅샷에 있던 파일만 되돌리고 바뀐 파일을 기록한다. 빌드 결과와 모델이 쓴 새 테스트 파일은 다음 단계에 남긴다. 원본 파일을 고친 채 만든 빌드 결과는 쓰지 않고 다음 단계 전에 다시 빌드한다. 사본 전체는 마지막 단계 뒤에 한 번 되돌린다.
  - 코드 위치는 언제나 스냅샷에서 확인한다.
  - 스냅샷에서 이름으로 뺀 파일([기본 제외 정책](ARCHITECTURE.md#기본-제외-정책))은 사본에도 없다. 그 파일이 없어 막힌 빌드와 실행은 파일 이름과 함께 막힌 곳으로 적는다. 저장소에 예시 설정이 있으면 그것으로 시험용 설정을 만들어 계속한다.
  - 기존 테스트 실행기(`test.*`)는 지금의 명령별 격리를 그대로 쓴다.
  - 모델에게 보내는 명령 출력에서는 비밀정보 검사가 찾은 값과 인증값 모양을 가린다. 작업 사본의 파일은 바꾸지 않는다. 바꾸면 그 값을 쓰는 테스트가 프로젝트의 실패처럼 보인다.
- 확인한 것: 서비스가 도는 머신(WSL2, util-linux 2.41.3)에서 Docker와 관리자 권한 없이 이 공간을 만들었다. 플랫폼 계정의 uid로 `pip install`과 `npm install`을 통로로 하고, 앱을 뒤에서 띄우고, 브라우저로 접속해 화면을 저장했다. 시스템 파일 쓰기, 외부 직접 접속, 정하지 않은 주소는 모두 실패했다. 공간을 끝낸 뒤 남은 프로세스는 0개였다. chroot 안에서는 안쪽 계정 대응을 만들 수 없으므로 루트는 `pivot_root`로 바꾼다.
- 대안:
  - 모델 하네스를 공간 안에 넣는다: 모델 키를 분석 대상 코드가 읽을 수 있고, 명령 기록을 하네스마다 다른 로그에서 꺼내야 한다.
  - Docker를 쓴다: Docker 없이 동작해야 한다(D03).
  - bubblewrap을 쓴다: 같은 namespace를 쓰면서 운영자가 설치할 것이 하나 는다.

**A202 — 문제 재확인은 실행으로 재현하고, 재현과 고칠 가치를 따로 적는다. A167의 "만들지 않는다"를 이 단계에 한해 대신한다.** (기록 2026-12-22) REQ-059와 TC-1667에 대해 다음을 확정한다.

- 배경: A167은 지적 하나마다 모델이 쓴 테스트를 돌려 재현으로 정하는 실행기를 버렸다. 재현이 고칠 가치를 보이지 않는다는 이유였다. 그 이유는 여기서도 맞다.
- 결정:
  - 재현됨은 그 일이 일어난다는 뜻으로만 쓴다. 고칠 가치는 어긴 약속(문서나 공개 계약)과 사용자에게 생기는 해로 따로 적는다. 둘 다 없는 문제는 보강할 부분으로 간다.
  - 재현은 앞 단계가 남긴 실행 방법, 테스트, 앱, 부하 기록을 쓴다. 지적마다 테스트를 새로 만들게 하지 않는다. 버린 실행기는 되살리지 않는다.
  - 에러, 취약점, 문서와 구현 차이에 들어갈 문제는 모두 이 단계를 거친다. 분석기에서 온 것도 같다. 보강할 부분은 거치지 않는다(A265에서 거치는 것으로 바꿨다).
  - 한 분석에서 다시 따지는 문제의 수에는 한도가 있다. 심각한 것부터 하고, 한도를 넘은 문제는 확인 못 함이다. 한도는 손 시험에서 정한다.
  - 확인 못 함으로 끝난 문제는 자기 항목에 그대로 두고 확인된 문제 아래에 보인다([A198](#보고서)과 같은 규칙). 틀림으로 끝난 문제는 지우지 않고 이유와 함께 접어 둔다.

**A203 — 분석 단계와 화면의 진행 단계는 같은 것이다. `tasks.stage`의 값을 열세 단계로 넓힌다.** (기록 2026-12-22) REQ-016, REQ-055와 TC-1657에 대해 다음을 확정한다.

- 결정:
  - 지금 있는 값 `environment`, `documents`, `build`, `static_analysis`, `test`, `code_review`를 환경 파악, 문서 읽기, 빌드·실행 준비, 정적 분석, 테스트, 코드 검토에 그대로 쓴다. `structure`, `checklist`, `conformance`, `app`, `load`, `recheck`, `summary`를 더한다.
  - `source`(소스 가져오기)는 열세 단계 앞에 따로 보인다. `report`는 종합 단계가 이어받는다.
  - DB의 값 제약을 넓히는 migration을 더하고, OpenAPI의 단계 목록과 진행 화면을 함께 고친다. 이전 실행은 저장된 단계로 그대로 보인다. 구버전 controller는 모르는 값을 거부하므로 controller를 워커보다 먼저 올린다.
- 대안: 진행 단계와 별도로 새 이름을 둔다. 같은 화면에 두 가지 단계가 보이고 상태를 두 번 정하게 된다.

**A204 — 분석 지침의 변경은 심어 둔 문제가 있는 작은 앱을 한 번 분석해 확인한다.** (기록 2026-12-22) REQ-027, REQ-061과 TC-1669, TC-1670에 대해 다음을 확정한다.

- 배경: 함수 하나짜리 코드 쌍으로는 빌드, 앱 실행, 부하 단계를 시험하지 못한다.
- 결정:
  - 설치와 실행이 몇 분 안에 끝나는 작은 웹 앱을 저장소에 둔다. 읽어서, 돌려 보아서, 문서와 견주어서, 부하를 걸어서 찾을 수 있는 문제를 고루 심는다.
  - 무엇을 심었는지는 정답에만 적는다. 정답은 분석하는 사본 밖에 둔다. 지침을 쓰거나 고치는 사람과 에이전트는 정답을 읽지 않는다.
  - 한 번 분석해 결과 양식이 검사를 통과하는지, 단계의 상태가 실행 기록과 맞는지, 심어 둔 문제 가운데 몇 개를 찾았는지 센다.

**A205 — 새 분석에는 분석 종류를 고르는 자리가 없다. 실행이 필요한 단계는 지금 있는 저장소 코드 실행 허가를 따른다.** (기록 2026-12-22) REQ-055, REQ-057과 TC-1657, TC-1664에 대해 다음을 확정한다. 옛 이름을 거절하는 방법은 A234, 서비스 스위치의 기본값은 A237이 정한다.

- 배경: 지금은 `deep-review`와 `with-tests` 가운데 고르고, 고르지 않으면 테스트를 돌리지 않는다. 같은 프로젝트도 고른 것에 따라 한 일이 달라진다.
- 결정:
  - 모든 분석이 열세 단계를 거친다. 경로나 PR로 범위를 좁히면 단계는 그대로 두고 볼 대상만 줄인다.
  - 빌드·실행 준비, 테스트, 앱 실행·QA, 부하 테스트와 실행으로 하는 재현은 프로젝트의 `run_build_scripts`를 따른다. 새로 등록하는 프로젝트는 지금처럼 켬이 기본이다. 꺼진 프로젝트에서는 이 단계들이 못 함과 켜는 방법으로 남는다.
  - 관리자가 아닌 사용자가 시작한 분석에는 서비스 스위치 `others_build_scripts`(기본 끔)도 지금처럼 적용한다. 격리 공간이 생긴 뒤 기본을 켬으로 바꿀지는 새 분석을 기본으로 할 때 소유자가 정한다.
  - 옛 프로필은 기본값을 바꿀 때 화면과 API에서 걷어낸다. 저장된 실행과 예약의 값은 읽는다.
- 대안: 실행하는 단계를 묶어 선택으로 둔다. 고르지 않은 분석이 지금처럼 읽기만 하는 분석으로 되돌아간다.

**A206 — 브라우저는 노드에 있는 것을 쓰고, 부하 도구와 PostgreSQL은 배포팩의 것을 쓴다.** (기록 2026-12-22) REQ-055, REQ-057과 TC-1672에 대해 다음을 확정한다.

- 결정:
  - 앱 실행·QA는 노드에 설치된 Chromium 계열 브라우저를 찾아 격리 공간 안에서 쓴다. 없으면 API와 페이지의 요청·응답까지 확인하고, 화면을 보는 부분은 못 함과 설치 방법으로 남긴다.
  - 브라우저는 한 동작씩 도구로 다룬다(A208).
  - 부하 도구는 배포팩에 싣는 작은 Go 프로그램이다. 요청 수, 실패 수, 응답 시간의 분포를 JSON으로 낸다. 보고서의 수는 이 출력에서만 온다. 손 시험에서 쓴 것을 그대로 싣는다.
  - 앱에 PostgreSQL이 필요하면 배포팩에 든 프로그램([A130](#한-머신의-서비스-운영))으로 격리 공간 안에 빈 DB를 띄운다. SQLite처럼 파일로 쓰는 DB는 그대로 쓴다.
  - Redis, MySQL 같은 다른 서비스는 노드에 실행 파일이 있으면 같은 방식으로 띄운다. 없으면 빠진 서비스의 이름과 설치 방법을 적은 못 함이다. 사용자가 운영하는 DB와 서비스에는 연결하지 않는다.
- 대안: 부하 도구를 노드에서 찾는다. 노드마다 도구와 출력 형식이 달라 결과를 같은 양식으로 모을 수 없다. 브라우저를 배포팩에 싣는다. 팩이 수백 MB 커지고 브라우저의 보안 갱신을 플랫폼이 맡게 된다.

**A207 — 새 결과의 문제는 지금의 발견으로 저장해 이력, 비교, 사람의 판정을 그대로 잇는다.** (기록 2026-12-22) REQ-012, REQ-060과 TC-1673에 대해 다음을 확정한다.

- 결정:
  - 결과 항목의 문제는 보고서의 `findings`에 한 건씩 저장한다. 코드 위치가 있는 문제는 지금의 [식별 규칙](REPORT.md#발견-식별-fp2)을 쓴다.
  - 코드 위치가 없는 문제(앱 실행·QA, 부하 테스트)는 점검 목록 항목의 식별자와 실패한 확인의 종류로 식별한다. 점검 목록을 저장하기 전의 분석에서는 약한 식별로 표시하고, 다음 분석에 없다고 고쳐진 것으로 세지 않는다.
  - 단계의 상태와 구현 수준은 발견이 아니다. 비교 화면은 두 분석의 단계 상태를 나란히 보인다.
  - 기본 기준은 새 양식의 보고서끼리 고른다. 이전 양식과 비교하면 도구 결과만 견주고 그렇게 적는다.
- 대안: 새 양식을 따로 저장하고 비교를 새로 만든다. 지금까지 쌓은 이력과 사람의 판정이 끊긴다.

**A208 — 브라우저는 플랫폼이 디버깅 파이프로 직접 다루고, 모델은 한 동작씩 부른다.** (기록 2026-12-22) REQ-055, REQ-057과 TC-1678에 대해 다음을 확정한다.

- 결정:
  - 도구 하나(`browser`)가 열기, 누르기, 입력, 선택, 키, 화면 저장, 되돌아가기, 초기화를 맡는다. 동작마다 화면의 글과 번호를 붙인 누를 수 있는 것의 목록, 그 사이에 나온 오류를 돌려주고 명령 번호 하나를 남긴다. 근거는 모델이 쓴 스크립트의 출력이 아니라 플랫폼의 기록이다.
  - 연결은 `--remote-debugging-pipe`다. 디버깅 포트를 열지 않으므로 분석 대상의 앱이 브라우저를 조종할 길이 없다. 프로토콜은 Go로 직접 쓴다.
  - 브라우저는 공간의 loopback만 본다. 패키지 통로가 열린 단계에서도 프록시를 쓰지 않는다.
  - 브라우저 자신은 번호가 없고 공간과 함께 끝난다. 죽으면 다음 동작이 새로 띄우고, 쿠키와 열린 화면이 사라졌다고 알린다.
- 확인한 것: WSL2에서 Google Chrome과 Playwright의 headless shell로 같은 시험(`TestBrowserUsesAnApp`)을 통과했다. 입력, 날짜, 목록, 파일, 두 번 누르기, 대화상자, 새 창, 좁은 창, 화면 저장, 멈춘 화면, 죽은 브라우저를 다룬다.
- 대안:
  - Playwright를 노드에 요구한다: 운영자가 설치할 것이 늘고, 프로젝트마다 다른 버전의 Playwright와 섞인다.
  - 모델이 브라우저 스크립트를 쓴다: 스크립트의 오류와 앱의 오류가 섞이고, 동작마다 남는 기록이 없다.
  - 좁은 창에 휴대전화 흉내를 켠다: 넘치는 화면을 축소해 보여 주므로 옆으로 밀리는 문제가 가려진다.

**A209 — 격리 공간은 codeye 실행 파일이 직접 만들고, 보여 줄 노드 경로는 한 검사만 정한다.** (기록 2026-12-22) REQ-015, REQ-057과 TC-1660, TC-1681에 대해 다음을 확정한다.

- 결정:
  - 워커는 자기 실행 파일의 숨은 하위 명령을 실행기로 띄운다. 그 프로세스가 namespace와 루트를 만들고 권한을 버린 뒤 공간의 첫 프로세스로 남아 명령을 띄운다. 기존 테스트 격리와 달리 util-linux의 판에 매이지 않는다.
  - user namespace는 하나이고 플랫폼 계정의 uid를 그대로 대응시킨다. 안에 root가 없다.
  - 숨길 경로를 품은 폴더, 홈의 공용 폴더, 최상위 폴더, `private` 폴더는 도구의 설치 폴더로 적혀 있어도 보여 주지 않는다. 도구 설정, 브라우저, `/etc`의 항목이 모두 같은 검사를 지난다.
  - 패키지 통로는 정한 주소의 443에 `CONNECT`만 연다. 소스 호스트(GitHub)는 열지 않는다. GitHub를 닫은 것은 [A253](#분석-단계)이 바꿨다.
- 대안:
  - 노드의 `/opt`와 도구 폴더를 통째로 보여 준다: 서비스의 상태 폴더가 그 안에 설치된 노드에서 DB 비밀번호와 모델 키가 보인다.
  - 통로의 암호를 풀어 내용을 본다: 도구마다 공간의 CA를 믿게 해야 하고 lock의 검증을 흐린다.

**A212 — 단계는 기존 작업의 핸들러를 감싼 새 프로필이고, 자기 작업 사본에서 명령을 돌린다.** (기록 2026-12-22) REQ-055, REQ-057과 TC-1710, TC-1711, TC-1715에 대해 다음을 확정한다.

- 결정:
  - `stages` 핸들러는 분석기, 의존성 받기, 기존 테스트의 계획과 실행을 그대로 쓰고 단계 순서로 다시 놓는다. 단계마다 `stage.<단계>` 작업 하나를 그 단계의 도구 뒤에 둔다. 옛 검토 패키지는 쓰지 않는다.
  - 비밀정보 검사는 표시 단계가 정적 분석인 채로 맨 먼저 돈다. 찾은 값은 읽기 도구, 명령 출력, 프롬프트, 기록에서 모두 가린다.
  - 모델의 명령은 attempt 폴더 안의 별도 사본에서 돈다. 분석기와 기존 테스트가 쓰는 사본에는 모델이 만든 파일이 섞이지 않는다.
  - 공간은 대화마다 연다. 앞 대화가 띄운 앱이 다음 대화의 포트를 차지하지 않는다. 작업 사본, 임시 홈, 명령 번호는 이어진다.
  - 프로젝트 이름은 소스 자신의 이름(저장소 이름, 폴더 이름)이다. 플랫폼의 경로는 넘기지 않는다.
- 대안: 분석기와 같은 사본을 쓴다. 정적 분석보다 먼저 도는 빌드의 산출물과 새 테스트 파일을 분석기가 프로젝트의 코드로 센다.

**A213 — 기록은 하나씩 검사해 넣고, 단계의 상태는 모델의 제안을 플랫폼이 낮추기만 한다.** (기록 2026-12-22) REQ-056과 TC-1659, TC-1694~TC-1697, TC-1702~TC-1706, TC-1709에 대해 다음을 확정한다. 코드 검토와 구현 확인의 상태는 A240이, 테스트와 앱 실행·QA의 상태는 A256이, `partial`을 돌려보내는 것은 A243이 보완한다.

- 결정:
  - 모델은 단계의 결과를 한 번에 내지 않고 기록 하나씩 넣는다. 틀린 기록은 그 자리에서 고칠 것과 함께 거절한다. 도중에 끊겨도 앞의 기록이 남고, 형식 하나 때문에 단계 전체를 버리지 않는다.
  - 규칙은 `stages.json`과 결과 양식에서 읽는다. 양식에 없는 관계(근거가 명령 기록에 있는지, 수가 출력에 있는지, 해당 없음이 맞는지)만 코드가 정한다.
  - 남은 일이 있는 `done`은 두 번 돌려보내고 세 번째에 받아 `partial`로 낮춘다. 같은 말을 되풀이하는 모델이 시간 한도까지 가지 않는다.
  - 여러 대화가 맡은 단계의 상태는 모든 대화의 기록을 합쳐 정한다. 판단하지 못한 문제는 `unconfirmed`로 채운다.
  - 문제에는 코드 위치나 명령 근거가 있어야 한다. 앱 실행·QA와 부하 테스트의 문제는 코드 위치가 없으면 점검 항목의 id가 있어야 한다. 이력에서 같은 문제를 잇는 데 쓴다([A207](#분석-단계)).
- 대안: 끝날 때 전체 JSON을 받는다. 작은 모델은 긴 JSON에서 자주 틀리고, 고치라고 되물으면 앞서 맞은 것까지 바뀐다.

**A228 — 묶음으로 나눈 단계의 뒤 대화는 앞 대화의 기록을 받는다. 테스트도 점검 항목마다 따로 확인한다.** (기록 2026-12-22) REQ-055, REQ-056, REQ-061과 TC-1755~TC-1757에 대해 다음을 확정한다.

- 결정:
  - 뒤 대화는 같은 단계의 앞 대화가 남긴 기록을 모두 받는다. 테스트의 첫 대화가 전체 테스트를 돌렸으면 다음 대화는 그 기록을 보고 건너뛴다. 길면 오래된 기록부터 줄이고 수를 적는다. 문제는 줄이지 않는다. 문제 재확인은 서로의 판정을 받지 않는다.
  - 점검 항목의 통과와 실패는 그 항목의 테스트를 따로 돌린 명령을 근거로 한다. 전체를 한 번 돌린 번호만 적은 기록은 거절한다.
  - 약속은 60개까지다. 넘으면 같은 대상의 약속에 합친다. 상한은 결과 양식의 `maxItems`이고 코드는 양식을 따른다.
  - 구조 분석은 여러 곳을 견준 기록(`comparisons`)을, 부하 테스트는 함께 바꾼 값의 확인(`concurrent_checks`)을 남겨야 `done`이다. 구조 분석도 문제를 적고 재확인을 거친다.
- 이유: 첫 지침으로 시험했을 때 테스트 단계가 명령 다섯 번으로 항목 60개를 모두 확인했다고 적었다. 구조 분석은 위험한 곳을 17개 적고도 문제로 잇지 못했다. 양식에 적을 자리가 없는 일은 하지 않는다.
- 대안: 테스트를 대화 하나로 두고 글로만 시킨다. 항목이 많을수록 뒤 항목을 짐작으로 적는다.

**A214 — 못 한 단계는 그 단계만 이유와 할 일로 남기고, 취소한 분석도 끝난 단계를 보고서로 낸다.** (기록 2026-12-22) REQ-055, REQ-057과 TC-1658, TC-1712~TC-1714, TC-1716에 대해 다음을 확정한다. 요청을 거절한 모델 서버와 그림을 본 뒤 끊긴 대화는 A245가 정한다.

- 결정:
  - 단계 작업의 상태는 대화를 열었는지로 정한다. 조건이 없어 대화를 열지 않은 단계는 `skipped_policy`나 `unsupported`이고, 결과의 상태는 단계 기록에 있다. 해당 없음이나 앞 단계의 결과로 정해진 단계는 `succeeded`다.
  - 대화 30분, 분석 8시간, 재확인 40건(A257에서 100건)이 한도다. 재확인은 종합할 시간 15분을 남기고 멈춘다. 운영자가 바꾸는 설정은 두지 않는다.
  - 그 분석에서 답한 적이 있는 모델이 답하지 않으면 대화마다 한 번 기다린다. 세 번 이어 실패하면 남은 단계는 도구가 하는 일만 한다. 서버가 잠깐 내려갔다 돌아오면 앞서 한 몇 시간의 일을 이어 간다.
  - 한 번도 답한 적이 없는 모델은 첫 대화만 기다린다. 뒤의 대화는 한 번씩만 묻고, 그 사이 답이 오면 그때부터 위와 같다. 버릴 일이 없으므로 답하지 않는다는 것을 빨리 알린다.
  - 사용자가 취소하면 워커가 끝난 작업의 결과로 결과 목록을 올린다. 실행의 상태는 `cancelled` 그대로다. lease를 잃거나 노드가 내려가면 목록을 올리지 않는다.
- 대안: 한 단계가 실패하면 분석을 멈춘다. 앱을 띄우지 못하는 프로젝트에서 코드 검토도 볼 수 없다.

**A215 — 명령 출력과 화면은 앞뒤를 남겨 산출물로 저장하고, 단계 기록이 해시로 가리킨다.** (기록 2026-12-22) REQ-012, REQ-056과 TC-1705, TC-1707에 대해 다음을 확정한다.

- 결정:
  - 단계 기록은 결과 양식의 그 단계 부분을 그대로 담는다. 읽는 쪽은 목록의 이름을 정해 두지 않으므로 지침이 바뀐 뒤에도 앞의 기록을 읽는다.
  - 출력은 하나에 4 MiB, 분석 전체 64 MiB까지, 화면은 하나에 2 MiB, 60개까지 남긴다. 넘은 것은 이유를 적고 명령의 기록은 남긴다. 가려진 내용만 저장한다.
- 대안: 출력을 단계 기록 안에 넣는다. 보고서를 만들 때마다 모든 출력을 읽게 된다.

**A216 — 문제의 식별은 플랫폼이 찾은 선언의 이름으로 가른다.** (기록 2026-12-22) REQ-012, REQ-060과 TC-1673, TC-1718에 대해 다음을 확정한다.

- 배경: 모델이 적은 문제에는 도구의 규칙이나 메시지가 없다. 파일과 종류만으로는 한 파일의 두 문제가 한 문제로 보인다.
- 결정:
  - 워커가 문제의 위치마다 그 줄을 둘러싼 함수나 형의 이름을 스냅샷에서 읽어 단계 기록에 남긴다. 보고서는 종류, 파일, 이 이름으로 식별을 만든다.
  - 선언을 찾지 못한 문제와 코드 위치가 없는 문제는 약한 식별이다. 사람의 판정이 다음 분석의 문제로 이어지지 않는다.
  - 코드 위치도 점검 항목도 없는 문제를 받는다. 빌드에서 찾은 문제에는 명령만 있을 수 있다.
- 대안: 모델이 적은 이름이나 제목으로 가른다. 같은 문제도 분석마다 다르게 적는다.

**A217 — 도구 결과의 자리는 단계의 판단을 따르고, 구현 수준은 실행으로만 정한다.** (기록 2026-12-22) REQ-056, REQ-060과 TC-1718에 대해 다음을 확정한다.

- 결정:
  - 정적 분석 단계가 고치지 않아도 된다고 판단한 결과는 이유와 함께 참고로 간다. 이어진 문제가 확인된 결과는 오탐이 잦은 규칙의 것도 기본 목록에 둔다. 순서는 [기본 목록과 참고](REPORT.md#stage-judgement)에 있다.
  - 비밀정보 결과는 모델의 판단으로 접지 않는다. 놓친 비밀값의 해가 잘못 보인 한 줄보다 크다.
  - 단계가 적은 문제는 재확인에서 틀림으로 끝난 것만 접는다. 확인하지 못한 문제는 확인된 문제 아래에 둔다. 드물거나 지금은 생기지 않는 문제를 항목의 끝에 접는 것은 A264가 정한다.
  - 점검 항목의 구현 수준은 테스트, 앱 확인, 부하 테스트에서 나온 결과로 정한다. 코드를 읽은 결과로는 바꾸지 않는다. 부하 테스트에서 값이 맞았다는 것만으로는 된다고 하지 않는다.
- 대안: 모델이 구현 수준을 적는다. 해 보지 않은 것도 된다고 적을 수 있다.

**A218 — 저장한 명령 출력과 화면은 보고서를 읽는 사람이 ID로 읽는다.** (기록 2026-12-22) REQ-060과 TC-1719에 대해 다음을 확정한다.

- 결정:
  - 보고서와 같은 권한으로 파일 하나씩 준다. 단계가 저장한 글과 그림만 주고 다른 산출물은 없는 것으로 답한다.
  - 명령의 출력은 무엇이 들었든 글로 보낸다. 분석한 저장소가 만든 HTML이나 스크립트가 서비스의 주소에서 실행되지 않는다.
  - 원시 출력이므로 보존 정리의 대상이다. 지운 뒤에는 지웠다고 답하고 보고서는 그대로 둔다.
- 대안: 출력을 보고서 본문에 넣는다. 본문이 커지고, 지울 수 있는 원시 자료가 지울 수 없는 보고서에 남는다.

**A219 — 진행 응답은 끝난 단계의 기록이 말한 결과와 지금 대화의 번호를 준다. 노드가 더 적는 것은 controller가 읽는다고 할 때만 적는다.** (기록 2026-12-22) REQ-016, REQ-055, REQ-060과 TC-1774~TC-1777에 대해 다음을 확정한다.

- 결정:
  - 작업의 상태와 단계의 결과를 따로 준다. 앱을 띄우지 못한 단계의 작업은 `succeeded`이고 결과는 `not_done`이다. 작업 상태의 뜻과 진행률은 바뀌지 않는다.
  - 두 값은 노드가 이미 보내는 이벤트에 싣고 이벤트로만 저장한다. 표와 migration을 더하지 않는다.
  - 대화 번호는 대화를 여럿 여는 단계만 알린다. 대화가 하나인 단계에는 셀 것이 없다.
  - 저장소 설정이 통째로 뺀 모듈은 계획을 만드는 composite가 말한다. 생성기는 모듈을 다시 나누지 않고, 말한 모듈에 제외된 소스가 있는지만 본다.
  - 이전 controller는 모르는 필드와 이벤트를 거절한다. 그래서 작업의 표지 `stage_progress`와 `excluded_modules`가 있을 때만 노드가 적는다.
- 대안:
  - 보고서를 게시한 뒤에만 결과를 보인다. 몇 시간 걸리는 분석에서 앱을 못 띄운 것을 끝까지 모른다.
  - 단계의 결과를 task의 열로 저장한다. 그 값이 단계 기록 산출물에 이미 있고, 진행 화면만 읽는다.

**A221 — 점검 목록과 실행 방법은 프로젝트의 판으로 덧붙여 저장하고, 사람이 적은 것이 이긴다.** (기록 2026-12-22) REQ-058, NFR-006과 TC-1724~TC-1730, TC-1735, TC-1738에 대해 다음을 확정한다.

- 결정:
  - 점검 항목, 뺀 항목, 실행 방법을 한 판에 함께 저장한다. 고칠 때마다 새 판이고 이전 판은 20개까지 남는다.
  - 분석의 결과는 보고서를 게시하는 트랜잭션에서 가장 새 판 위에 합친다. 분석이 시작한 판과 가장 새 판이 다르면 그 차이는 도는 동안 사람이 고친 것이므로 남긴다. 분석이 말없이 빠뜨린 항목은 빼지 않는다.
  - 사람이 더하거나 고친 항목은 분석이 위치만 바꾼다. 코드에서 사라져도 지우지 않고 이유를 붙인다. 사람이 뺀 항목은 분석이 되살리지 못한다. 사람이 고친 실행 방법은 그 명령이 실패한 기록이 있을 때만 바뀐다.
  - 전체 범위 분석만 저장한다. pull request와 일부 경로의 분석은 목록의 일부만 보므로 저장하지 않는다.
  - 비밀 값은 저장하지 않는다. 분석이 적은 것은 가리고, 사람이 적은 것은 자리와 이유를 말하고 거절한다.
  - 사람은 읽은 판 번호와 함께 목록 전체를 보낸다. 그 사이 새 판이 생겼으면 409다. 보낸 목록에서 빠진 항목은 거절하므로 말없이 사라지는 항목이 없다.
- 대안: 항목마다 행 하나로 두고 하나씩 고친다. 분석이 받은 목록이 무엇이었는지 다시 말할 수 없고, 여러 항목을 고치는 동안 분석이 반만 고친 목록을 읽는다.

**A222 — 분석은 시작할 때 고정한 판에서 이어서 하고, 달라진 파일이 없으면 목록을 만들려고 모델을 부르지 않는다.** (기록 2026-12-22) REQ-055, REQ-058과 TC-1731~TC-1734, TC-1739에 대해 다음을 확정한다.

- 결정:
  - run의 첫 시도가 배정될 때 가장 새 판을 고정한다. 다시 시도해도 같은 판이다.
  - 달라진 파일은 이 목록을 마지막으로 훑은 분석의 스냅샷과 이번 스냅샷의 파일 목록과 해시를 서버가 견주어 만든다. Git 기록이 없는 소스에서도 같다.
  - 점검 목록 단계는 저장된 항목이 기록된 채 시작한다. 모델이 다시 적지 않은 항목도 뒤 단계로 간다. 위치를 다시 찾아야 하는 항목에 답이 없으면 단계는 `partial`이다.
  - 달라진 파일이 없고, 지난 목록이 `done`이고, 위치를 찾을 항목이 없으면 대화를 열지 않고 `done`이다. 단계 기록에는 조건 `stage_checklist_unchanged`와 저장된 목록이 남는다.
  - 저장된 실행 방법은 빌드·실행 준비 단계에, 구성 요소의 id는 환경 파악 단계에 준다. 방법과 구성 요소가 분석마다 다른 이름으로 갈라지지 않는다.
- 대안: 저장된 목록을 참고 글로만 주고 모델이 목록 전체를 다시 적는다. 분석할 때마다 id가 달라지고, 빠뜨린 항목이 사라진 기능인지 구별할 수 없다.

**A223 — 예약 실행의 비교 키에는 사람이 고친 판만 넣는다.** (기록 2026-12-22) REQ-018, REQ-058과 TC-1736에 대해 다음을 확정한다.

- 배경: 입력이 같은 예약 실행은 건너뛴다. 분석이 끝나면 목록의 새 판이 생길 수 있다.
- 결정: 사람이 마지막으로 고친 판의 번호를 키에 넣는다. 사람이 고치면 다음 예약 실행이 다시 분석하고, 이유는 `inputs_changed:checklist`다. 사람이 고친 적이 없는 프로젝트의 키는 그대로다.
- 대안: 시작한 판의 번호를 그대로 넣는다. 분석이 저장한 판도 번호가 달라, 아무것도 바뀌지 않은 프로젝트를 한 번 더 분석한다.

**A224 — 저장된 점검 항목의 id는 강한 식별이고, 같은 확인이 통과하면 고쳐진 것으로 센다.** (기록 2026-12-22) REQ-012, REQ-058, REQ-060과 TC-1737, TC-1739에 대해 다음을 확정한다.

- 결정:
  - 코드 위치가 없는 문제가 저장된 목록에서 받은 항목에 이어져 있으면 식별이 강하다. 사람의 판정이 다음 분석으로 이어진다. 식별값은 [A207](#분석-단계)과 같은 입력으로 만든다.
  - 사라진 문제는 이번 분석이 같은 모델과 지침으로 그 항목의 같은 확인을 다시 해 통과한 기록이 있을 때만 `resolved_observed`다. 확인을 하지 않았거나 통과하지 못했으면 `absent_unverified`다.
  - 저장하기 전의 분석에서 나온 문제와, 이번 분석이 새로 만든 항목의 문제는 약한 식별이다.
- 대안: 다음 분석에 다시 나오지 않은 문제를 고쳐진 것으로 센다. 모델이 이번에 말하지 않은 것과 고쳐진 것을 구별하지 못한다.

**A240 — 코드 검토와 구현 확인의 상태는 기록만으로 정한다.** (기록 2026-12-22) REQ-056과 TC-1810에 대해 다음을 확정한다. A213을 보완한다.

- 결정:
  - 두 단계는 받은 항목과 약속마다 결과를 하나씩 적고, 하지 못한 것은 `not_tried`로 적는다. 다 했는지를 기록이 말하므로, 맡은 것에 모두 결과가 있는 대화가 `partial`로 끝내도 한 것으로 센다. 대화가 적은 이유는 단계 기록에 남긴다.
  - `not_tried`가 하나라도 있으면 그 대화의 `partial`과 이유를 그대로 받는다. 받기 전에 한 번 돌려보내는 것은 A243이 정한다. `not_done`으로 끝낸 대화도 그대로 받는다.
  - 부하 테스트와 문제 재확인에는 쓰지 않는다. 결과를 적은 것만으로 다 했다고 말할 수 없는 단계다. 테스트와 앱 실행·QA는 A256이 정한다.
- 대안: 지침의 끝내기 글만 더 분명하게 쓴다. 모델은 약속의 결과가 `partial`인 것과 단계가 `partial`인 것을 섞어 쓰고, 같은 일을 한 두 분석의 상태가 갈린다.

**A242 — 앱 실행·QA는 점검 목록을 10개씩 나눠 묶음마다 대화를 연다. 앞 대화가 만든 자료를 뒤 대화가 이어 쓴다.** (기록 2026-12-23) REQ-055, REQ-057, REQ-060과 TC-1814, TC-1815, TC-1818~TC-1820에 대해 다음을 확정한다. A200과 A201을 바꾼다.

- 배경: 점검 목록 전체를 대화 하나에 맡기면 모델이 앞의 일부만 써 보고 나머지를 `not_tried`로 한꺼번에 적는다. 실제 분석에서 49개 가운데 16개만 해 보고 8분 36초에 끝났다.
- 결정:
  - `stages.json`의 단계가 묶음의 크기(`batch`)를 정할 수 있다. 앱 실행·QA는 10이고, 정하지 않은 단계는 6이다.
  - 위험한 코드 항목은 화면이나 API로 닿을 때만 해 보는 것이라 10개를 셀 때 빼고 옆 항목의 묶음에 싣는다. 목록이 위험한 코드뿐이면 모두 센다.
  - 점검 목록이 비면 앱 대화를 열지 않는다. 점검 목록 단계가 끝났으면 해당 없음이고, 끝나지 못했으면 그 이유로 못 함이다. 코드 검토와 같다.
  - 대화마다 격리 공간을 새로 연다. 임시 홈과 작업 사본의 새 파일은 전처럼 남고, 앱과 서버는 뒤 대화가 다시 띄운다.
  - PostgreSQL의 자료는 이 단계의 대화 사이에서만 이어진다. 자료는 임시 홈 밖에 두고 다른 단계에는 보이지 않는다. 다음 단계의 `database_start`는 빈 DB를 준다.
  - 기록의 화면 이름은 저장한 파일의 이름으로 바꿔 넣는다. 대화마다 같은 이름으로 저장해도 파일이 겹치지 않고, 앞의 기록은 앞의 화면을 가리킨다.
- 이유: 대화 하나가 맡는 수가 적으면 항목마다 쓸 시간이 정해지고, 끊긴 대화가 다른 묶음의 기록을 잃게 하지 않는다. 계정과 자료를 대화마다 다시 만들면 그 시간이 항목을 해 볼 시간에서 빠진다.
- 값: 앱 단계의 상한이 30분에서 묶음마다 30분으로 는다. 항목 60개면 3시간이다. 분석 전체의 한도와 종합의 몫은 그대로다.
- 대안:
  - 대화 하나의 시간만 늘린다: 항목을 남기고 일찍 끝낸 대화에는 시간이 모자라지 않았다.
  - 항목마다 대화를 연다: 앱을 띄우고 로그인하는 일을 항목의 수만큼 되풀이한다.
  - 모든 단계가 DB를 이어 쓴다: 부하 테스트와 문제 재확인이 앞 단계가 망가뜨린 자료에서 시작한다.

**A243 — 해 보지 않은 항목이 남은 끝내기는 `partial`이어도 한 번 돌려보내고, 항목마다 모델이 적은 이유를 보인다.** (기록 2026-12-23) REQ-055, REQ-056과 TC-1704, TC-1816, TC-1817, TC-1821에 대해 다음을 확정한다. A213을 보완한다.

- 결정:
  - 결과를 `not_tried`로 적을 수 있는 단계는 결과가 없는 항목이나 `not_tried` 항목을 남긴 `partial`을 대화마다 한 번 돌려보낸다. 두 번째는 그대로 받는다. `done`을 두 번 돌려보내는 규칙은 그대로고 수를 따로 센다.
  - 답은 결과가 없는 항목과 `not_tried` 항목을 나눠 적는다. 이 컴퓨터에 없는 운영체제, 장치, 권한이나 바깥 계정 때문이 아니면 지금 해 보라고 말한다. 자료, 로컬 서버, 저장소, 가짜 명령은 만들어서 한다.
  - 이 단계들에서 대화에 남은 시간이 5분 아래면 `done`도 `partial`도 돌려보내지 않는다. 마지막 기록을 남길 시간을 쓰지 않는다.
  - 앱 실행·QA에서 써 본 화면 항목에 저장한 화면이 없으면 대화마다 한 번 알린다. 브라우저를 쓸 수 있을 때만 묻는다.
  - 테스트 단계의 `no_test`는 `not_tried`가 아니라 결과다. 돌려보내지 않는다. 돌리지 못한 테스트를 돌려보내는 것은 A256이 정한다.
  - 상태의 규칙(A213, A240)은 그대로다. 해 보지 못한 것이 있는 앱 단계는 `partial`이고, 저장한 화면이 없는 것은 상태를 낮추지 않는다.
- 이유: 기록은 모델이 해 보지 않은 것과 할 수 없던 것을 구별하지 못한다. 적은 이유를 옆에 놓고 다시 묻는 것은 한 번이면 되고, 정말 못 하는 항목은 같은 이유로 바로 끝난다.
- 대안:
  - 해 본 것이 없는 `not_tried`를 기록할 때 거절한다: 정말 할 수 없는 항목을 적을 자리가 없어진다.
  - 남은 것이 없을 때까지 돌려보낸다: 할 수 없는 항목이 하나만 있어도 대화가 시간을 다 쓴다.

**A244 — 끊긴 단계가 있는 분석은 예약 실행을 생략할 기준이 되지 않는다. 모델이 스스로 끝낸 `partial`과 `not_done`은 기준이 된다.** (기록 2026-12-23) REQ-044, REQ-055와 TC-1822~TC-1824에 대해 다음을 확정한다. A97을 보완한다.

- 배경: 모델 서버가 끊기거나 시간을 다 쓴 단계도 task는 `succeeded`이고 보고서의 한계는 비어 있다. task와 한계만 보면 덜 끝난 분석이 기준이 되고, 소스가 그대로인 다음 예약 실행이 생략되어 그 결과가 최대 나이까지 남는다.
- 결정:
  - 단계마다 상태와 그 상태를 정한 규칙(`decided_by`)을 본다. `done`과 `not_applicable`, 모델이 말한 대로 끝난 `stage_reported`, 재확인의 상한을 넘은 문제만 남은 `stage_over_limit`, 허용 목록에 있는 조건으로 대화를 열지 않은 단계만 받는다. 모르는 규칙은 받지 않는다.
  - 여러 대화 가운데 하나만 끊겨도 끊긴 단계다. 끊긴 대화가 맡은 것에 이미 모두 결과가 있으면 단계는 `done`이라 받는다.
  - 앞 단계가 남긴 것이 없어 하지 못한 단계(`stage_app_not_started`, `stage_nothing_handed_over`)는 앞 단계의 상태를 따른다.
  - 돌리지 못한 테스트만 남은 `stage_tests_not_run`은 A256이 더한다.
  - 문제 재확인에서 다시 따지지 못한 문제가 있으면, 다른 대화가 `partial`로 끝냈어도 단계의 규칙은 `stage_incomplete`다. 상태는 그대로 `partial`이고 이유에 남은 문제의 수가 함께 적힌다.
  - 한 분석에 다시 따지는 수를 넘은 문제만 남았으면 규칙은 `stage_over_limit`다. 상태와 이유는 `stage_incomplete`일 때와 같다. 판정을 남기지 못했거나 `partial`, `not_done`으로 끝낸 대화가 하나라도 있으면 `stage_incomplete`다.
  - 단계의 기록이 없는 이전 보고서는 전과 같이 판단한다.
- 이유: 모델이 끝낸 `partial`은 이 컴퓨터에 없는 장치나 계정처럼 같은 입력이면 다시 만나는 것이 많다. 재확인의 상한은 제품이 정한 수라 다시 분석해도 그만큼만 따진다. 끊긴 것은 다음에 끝까지 갈 수 있다. 한 번 더 분석하는 값이 덜 끝난 결과를 이 입력의 결과로 두는 값보다 작다.
- 값: 재확인의 상한을 넘은 문제는 소스나 설정이 바뀌거나 기준의 최대 나이가 지날 때까지 "확인 못 함"으로 남는다. 상한을 넘었고 `partial`로 끝낸 재확인 대화도 있는 분석은 기준이 되지 않아, 소스가 그대로여도 다음 예약 실행이 분석한다.
- 대안:
  - `partial` 단계가 하나라도 있으면 분석한다: 앱의 항목 하나를 해 볼 수 없는 프로젝트는 한 번도 생략되지 않는다.
  - 끊긴 단계를 보고서의 한계로 적는다: 단계의 이유와 같은 말을 두 번 보이고, 한계를 적지 않은 보고서는 여전히 기준이 된다.

**A245 — 대화 하나에 그림은 8개까지 보이고, 모델 서버가 그림을 본 대화를 끊으면 남은 일을 그림 없이 한 번 더 맡긴다.** (기록 2026-12-23) REQ-044, REQ-055와 TC-1825~TC-1829에 대해 다음을 확정한다. A214, A242와 A244를 보완한다.

- 배경: OpenCode는 요청마다 그 대화의 앞 그림을 모두 다시 보낸다. 요청 하나에 받는 그림의 수는 모델 서버의 설정이고, 넘으면 400으로 거절한다. 한 번 넘은 대화는 뒤의 요청도 모두 거절되어, 묶음의 남은 항목을 잃는다.
- 결정:
  - 그림은 이어 물은 메시지까지 합쳐 대화 하나에 8개다. 브라우저를 쓰는 모든 단계에 같다. 넘은 화면도 전과 같이 저장하고 기록의 근거가 되며, 모델은 그 화면의 글과 목록을 받는다. 도구 설명과 답이 남은 수를 미리 알린다.
  - 그림을 하나라도 본 대화가 공급자의 오류로 끊기고 맡은 것에 남은 것이 있으면, 남은 것만 받은 새 대화를 그림 없이 한 번 연다. 두 대화는 상태와 연속 실패를 셀 때 하나고, 시간도 합쳐 대화 하나의 한도를 지킨다.
  - 뒤 대화까지 모두 그림 없이 하는 것은 서버가 요청을 받지 않아 끊겼고 새 대화가 답을 받았을 때만이다. 5xx나 침묵으로 끊긴 것은 그림 탓인지 알 수 없으므로 남은 일만 그림 없이 하고, 다음 대화는 다시 그림을 본다.
  - 그림 없는 대화가 브라우저를 썼으면 단계 기록과 보고서에 한계 `stage_held_without_pictures`를 적고, 앞 대화가 끊긴 코드를 뒤에 붙인다. 브라우저를 쓰지 않은 대화에는 글과 목록만으로 확인한 화면이 없으므로 적지 않는다.
  - 예약 실행의 생략은 뒤에 붙은 코드가 `model_request_refused`인 한계만 기준으로 받는다. 같은 서버는 같은 요청을 다시 거절한다. 다른 코드는 모든 단계가 `done`이고 보고서가 `completed`여도 받지 않는다.
  - 사용량 제한은 그림과 상관이 없으므로 새 대화를 열지 않는다.
  - 요청 자체의 거절(400, 413, 415, 422)은 `model_request_refused`로 적는다. 서버가 살아 있으므로 기다리지 않고 한 번만 바로 다시 묻는다.
- 이유: 화면마다 글과 누를 수 있는 것의 목록이 함께 오므로 그림 없이도 대부분의 항목을 확인할 수 있다. 항목을 잃는 것보다 글로 확인하는 것이 낫다.
- 값: 8개보다 적게 받는 서버에서는 분석마다 대화 하나가 한 번 끊긴다. 그림 없이 한 대화는 겹침이나 색처럼 그림에만 보이는 문제를 찾지 못하고, 보고서의 한계가 그렇게 말한다. 단계 기록의 `conversations`에 끊긴 대화와 이유가 남는다. 모델 서버의 한도를 올려도 소스가 그대로면 기준의 최대 나이가 지날 때까지 예약 실행은 생략된다. 바로 보려면 새로 분석한다.
- 대안:
  - 서버의 한도를 설정으로 받는다: 사용자가 알기 어려운 값이고, 틀리면 같은 일이 난다.
  - 넘은 대화에서 앞 그림을 뺀다: OpenCode의 세션이 가진 기록이라 플랫폼이 고칠 수 없다.
  - 그림을 모든 대화에서 뺀다: 받을 수 있는 서버에서도 화면의 모양을 보지 못한다.

**A225 — 단계별 분석의 보고서는 결과 항목 여섯을 탭으로 하고, 빈 항목은 무엇을 보았는지 말한다.** (기록 2026-12-22) REQ-055, REQ-060, NFR-005와 TC-1740~TC-1750, TC-1753, TC-1754에 대해 다음을 확정한다.

- 결정:
  - 첫 화면은 결과 항목 여섯, 먼저 볼 문제, 열세 단계의 상태다. 순서는 바뀌지 않고, 없는 것과 못 한 것도 자기 자리에 남는다.
  - 찾은 문제가 0건인 항목은 본 것이 있으면 "찾은 것 없음"과 본 양, 본 단계가 하나도 없으면 "보지 못함"과 그 단계들의 상태를 보인다.
  - 수는 보고서의 `analysis.results`에서만 읽는다. 화면이 목록을 세어 만들지 않는다.
  - 근거의 명령 번호는 그 자리에서 명령과 저장한 출력을 연다. 문제를 읽다가 다른 탭으로 가지 않는다.
  - `analysis`가 없는 보고서는 지금까지의 화면으로 연다. 두 화면은 표지, 발견의 동작, 주소, 내보내기를 함께 쓴다.
- 대안: 지금까지의 영역별 탭(정적 분석, 구조, AI 코드 검토)에 단계 탭을 하나 더한다. 같은 문제가 어느 도구에서 나왔는지로 나뉘어, 무엇이 문제인지 읽으려면 탭을 모두 열어야 한다.

**A226 — 단계별 분석의 진행 화면은 지금 하는 단계를 하나만 보이고, 작업이 끝난 것을 성공이라고 하지 않는다.** (기록 2026-12-22) REQ-016, REQ-055, NFR-005와 TC-1751, TC-1795에 대해 다음을 확정한다.

- 배경: 진행 응답은 단계의 작업 상태와 수를 준다. 앱을 띄우지 못해 못 함으로 끝난 단계도 작업은 `succeeded`다. 비밀정보 검사는 모든 단계보다 먼저 돌아서 정적 분석이 처음부터 `running`으로 온다.
- 결정:
  - 단계는 차례로 돌므로 진행 중으로 온 단계 가운데 순서가 앞선 것만 지금 하는 단계다. 뒤의 것은 "먼저 시작함"이다.
  - 작업이 끝난 단계는 단계 기록이 말한 결과를 보이고(A219), 결과를 받지 못했으면 "끝남"이다. 실행할 수 있는 작업이 하나도 없던 단계는 "못 함"이다. 작업의 성공은 했음의 근거가 아니다.
  - 끝내지 못한 단계는 셋까지 이름을 모두 말하고, 넷부터는 앞선 단계의 이름과 나머지 수를 말한다.
  - 끝난 실행의 한 줄은 단계 기록의 상태와 이유로 말한다. 단계 안의 도구 하나가 실행되지 않은 것은 단계를 끝내지 못한 것이 아니다. 필수 도구 작업이 빠진 보고서는 단계를 모두 했어도 `partial`이고, 한 줄이 그 까닭을 도구 검사라고 말한다.
  - 조용한 실행 안내는 30분, 문제마다·항목마다 대화를 여는 단계는 60분 뒤에 보인다. 그 단계가 대화 번호를 알리면 30분이다. 측정값이 아니라 판단이다.
- 대안: 지금까지의 상태 이름을 그대로 쓴다. 보고서에서 못 함인 단계가 진행 화면에서는 성공으로 보인다.

**A227 — 못 하게 될 단계를 분석을 시작하기 전에 말한다.** (기록 2026-12-22) REQ-055, REQ-057과 TC-1752에 대해 다음을 확정한다.

- 결정:
  - 몇 시간 걸린다는 것과 무엇을 하는지를 시작하는 자리에 한 줄로 적는다.
  - 모델 사용이나 저장소 코드 실행이 꺼져 있으면 못 하게 될 단계의 이름과 켜는 자리를 보인다. 시작은 막지 않는다.
- 대안: 필요한 설정이 꺼져 있으면 시작 단추를 막는다. 도구 결과만으로도 쓸 사람이 막힌다.

**A229 — pull request도 열세 단계를 모두 거치고, 단계마다 볼 것은 플랫폼이 변경에서 계산해 정한다.** (기록 2026-12-22) REQ-024, REQ-049, REQ-055와 TC-1758, TC-1760~TC-1765, TC-1773에 대해 다음을 확정한다.

- 결정:
  - 단계를 빼지 않는다. 변경과 관련된 것이 없는 단계는 `not_applicable`과 이유로 남는다.
  - 바뀐 파일과 줄의 목록을 모든 단계에 준다. 점검 목록, 약속, 도구 결과 가운데 무엇이 변경과 관련되는지는 [정해 둔 규칙](EXECUTION.md#pull-request의-범위)으로 고른다. 모델은 고르지 않는다.
  - 저장된 점검 목록에서는 바뀐 파일이 위치인 항목과, 바뀐 파일을 import하는 파일이 위치인 항목을 쓴다. 그런 항목이 없으면 모델이 20개까지 만든다. PR 분석은 목록을 저장하지 않는다.
  - 단계의 시간 한도와 저장소 코드 실행의 규칙은 전체 분석과 같다. 포크에서 온 PR의 코드는 실행하지 않는다.
- 이유: 관련 있는 것을 모델에게 고르게 하면 같은 PR을 다시 분석할 때 본 범위가 달라지고, 보지 않은 것을 보고서가 말할 수 없다.
- 대안:
  - PR에는 짧은 단계 목록을 따로 둔다. 결과의 모양이 분석마다 달라진다.
  - 저장소 전체를 보고 결과만 거른다. 작은 PR 하나에 몇 시간이 걸린다.
- 다시 볼 조건: import로 이어지지 않은 코드에서 PR이 만든 문제를 자주 놓치면 관련을 정하는 규칙을 넓힌다.

**A230 — 변경 밖에서 찾은 문제는 버리지 않고 이 PR의 문제와 나눠 보인다.** (기록 2026-12-22) REQ-012, REQ-060과 TC-1766, TC-1767, TC-1772에 대해 다음을 확정한다.

- 결정:
  - 위치 하나라도 바뀐 줄에서 10줄 안이거나 바뀐 줄이 든 선언 안이면 이 PR의 문제다. 위치가 없는 문제는 변경에서 고른 점검 항목에서 나온 것이므로 이 PR의 문제다. 그 밖은 변경 밖이다.
  - 결과 항목의 수와 먼저 볼 문제에는 이 PR의 문제만 든다. 변경 밖의 문제는 항목마다 접어서 수와 함께 보인다. 문제 하나는 한 자리에만 있다.
  - 문서의 약속은 변경과 관련된 것과 문제가 가리키는 것만 싣고, 뺀 수를 적는다. 못 한 것으로 세지 않는다.
- 이유: 바뀐 함수를 부르는 곳처럼 변경 때문에 생긴 문제가 변경 밖에서 나올 수 있다. 섞어 놓으면 이 PR이 무엇을 만들었는지 읽을 수 없다.
- 대안: 변경 밖의 문제를 받지 않는다. 이미 확인한 문제가 사라진다.

**A231 — 단계로 분석한 pull request의 댓글은 분석 결과에서 만들고, 변경 줄에는 재확인을 통과한 문제만 단다.** (기록 2026-12-22) REQ-024, REQ-048과 TC-1768~TC-1770, TC-1773에 대해 다음을 확정한다.

- 결정:
  - 결과 댓글은 결과 항목마다 수, 먼저 볼 문제, 변경 밖의 수, 못 한 단계와 이유, 보고서 링크다.
  - 변경 줄 댓글은 `reproduced`나 `confirmed_by_code`인 에러, 취약점, 문서와 구현 차이에만 단다. 추가하거나 고친 줄에 위치가 있어야 한다. 보강할 부분과 접은 문제([A264](#분석-단계))는 결과 댓글의 수로만 있다.
  - 문제의 위치가 여럿이면 바뀐 줄에 있는 첫 위치에 단다. 문서와 어긋난 문제는 첫 위치가 문서인 때가 많다.
  - 한 문제에 PR마다 한 번만 다는 짝짓기는 [발견의 식별](REPORT.md#발견-식별-fp2)과 A104의 규칙 그대로다.
  - 다른 방식으로 분석한 실행의 댓글은 글자까지 그대로다.
- 이유: 줄 댓글은 작성자에게 알림을 보내고 공개 저장소에서 누구나 읽는다. 확인하지 못한 문제와 취향에 가까운 제안은 보고서에서 읽는 편이 낫다.
- 대안: 먼저 볼 문제를 모두 줄에 단다. 확인하지 못한 문제가 작성자의 코드 옆에 남는다.

**A248 — 고쳐진 것으로 보이는 이전 줄 댓글은 결과 댓글이 알려 주고, 닫는 것은 사람이 한다.** (기록 2026-12-23) REQ-048과 TC-1836~TC-1838에 대해 다음을 확정한다. A104와 A231을 보완한다.

- 배경: 커밋을 더 올려 문제를 고쳐도 이전 줄 댓글은 열린 채 남았다. 몇 건이 끝난 이야기인지 작성자가 하나씩 열어 봐야 알았다.
- 결정:
  - 결과 댓글에 한 줄을 더한다. 그 뒤에 줄이 바뀌었고 이번 분석에서 같은 문제가 나오지 않은 이전 줄 댓글의 위치와 주소다.
  - 모델이 다시 말하지 않은 것만으로는 적지 않는다. 같은 코드를 다시 분석해도 찾는 문제가 달라지기 때문이다. 조건은 [결과 댓글](GITHUB.md#결과-댓글)에 있고, 비교는 [항목 상태](REPORT.md#항목-상태)의 규칙을 그대로 쓴다.
  - 읽는 것은 최근 다섯 실행의 보고서와 GitHub의 댓글 목록 한 번이다. 줄 댓글에 준 45초 안에서 읽고, 읽지 못하면 줄을 빼고 결과 댓글은 그대로 올린다.
- 대안:
  - CODEYE가 대화를 해결로 표시한다: 사라진 문제는 고쳐졌다고 관찰한 것이 아니어서(`model_absence_not_observation`) 아직 있는 문제를 닫을 수 있다. 닫은 대화는 접혀서 다시 보기 어렵다.
  - 댓글 문장을 프로젝트가 고르게 한다: 문장이 부담스러운 프로젝트는 줄 댓글을 끌 수 있어 설정을 더하지 않는다.

**A232 — 기준 커밋의 검사는 감싼 처리기 안의 분석기도 찾는다.** (기록 2026-12-22) REQ-024, REQ-049와 TC-1759, TC-1771에 대해 다음을 확정한다.

- 결정:
  - 단계 처리기와 테스트 실행 처리기는 안에 든 처리기를 `Unwrap`으로 내놓는다. 노드는 그 안에서 비밀정보 분석기를 찾아 바뀌기 전 파일을 검사하고, 제외한 모듈도 같은 방식으로 읽는다. 기준 커밋의 설정은 분석 방식과 관계없이 적용한다.
- 이유: 처리기를 하나 더 감쌀 때마다 검사가 조용히 빠지는 일을 막는다.
- 대안: 처리기마다 비밀정보 검사와 제외한 모듈의 함수를 옮겨 적는다. 하나를 빠뜨려도 시험이 알지 못한다.

**A234 — 모든 분석은 열세 단계다. 이전 이름의 요청은 무엇이 바뀌었는지 말하며 거절한다.** (기록 2026-12-22) REQ-014, REQ-018, REQ-055와 TC-1771, TC-1784, TC-1785, TC-1791에 대해 다음을 확정한다.

- 결정:
  - 첫 화면, 프로젝트 화면, 예약, `codeye up`, 웹훅, API가 모두 `stages`를 만든다. 분석 방식이나 테스트 포함을 고르는 자리는 없다. 웹훅과 CLI의 요청은 `domain.FullRun` 하나가 만든다.
  - 요청의 `profile`은 `stages`만 받는다. 빼면 저장하기 전에 `stages`를 채운다. 저장된 값과 멱등성 비교가 이름을 적은 요청과 같다.
  - `deep-review`, `with-tests`, `focused`는 400 `PROFILE_REPLACED`다. 메시지가 바뀐 것과 보낼 값을 말한다.
  - 저장된 실행과 보고서의 이전 이름은 그대로 읽고 내려준다. 화면은 "이전 방식"이라고 한다.
  - `scope.review_coverage`는 계속 받는다. 저장된 예약과 다시 실행이 같은 범위를 옮길 수 있어야 하기 때문이다. 열세 단계는 이 값을 쓰지 않고 화면은 묻지 않는다.
- 이유: 같은 프로젝트의 분석이 고른 것에 따라 다른 일을 하지 않는다.
- 대안: 이전 이름을 `stages`로 바꿔 받는다. 몇 분짜리 분석을 부르던 스크립트가 몇 시간짜리 분석을 시작하고도 알지 못한다.

**A235 — 저장된 예약의 분석 방식은 migration이 바꾼다.** (기록 2026-12-22) REQ-018과 TC-1786에 대해 다음을 확정한다.

- 결정:
  - `0029_staged_schedules.sql`이 살아 있는 예약의 `run_request.profile`을 `stages`로 바꾼다. 범위, 주기, 시간대, 켜짐, 다음 시각, version은 그대로다.
  - 이미 정한 occurrence와 실행의 저장된 요청은 바꾸지 않는다. 지운 예약도 그대로 둔다.
- 이유: 예약은 저장된 요청을 그대로 실행한다. 바꾸지 않으면 올린 다음 날부터 모든 예약이 거절된다.
- 대안: 예약이 발생할 때마다 이전 이름을 바꿔 읽는다. 화면과 API가 보이는 예약과 실제로 하는 일이 달라진다.

**A236 — 올릴 때 기다리던 이전 방식의 실행은 이유와 함께 취소하고, 다시 실행하면 같은 범위의 새 분석이 된다.** (기록 2026-12-22) REQ-016, REQ-024, REQ-035와 TC-1787, TC-1788, TC-1790, TC-1792~TC-1794에 대해 다음을 확정한다.

- 결정:
  - `queued`인 이전 방식의 실행은 controller의 주기 점검이 `profile_replaced`로 취소한다. 화면은 "분석 방식이 바뀌어 다시 시작해야 합니다"라고 한다.
  - 노드가 이미 하고 있는 실행은 취소하지 않는다. 따로 둔 이전 노드는 끝까지 하고, 한 머신의 서비스는 올리려고 멈출 때 끝나거나 `agent_shutdown`으로 실패한다. 어느 쪽이든 다시 시도하면 새 분석이다.
  - 이전 방식의 실행을 다시 실행하면 분석 방식만 `stages`로 바꾼 새 실행을 만든다. 범위와 pull request 번호는 그대로다. 고정한 스냅샷으로 같은 실행을 다시 하지는 않는다.
  - 기본 비교 기준은 분석 방식이 같은 실행이다. 프로젝트의 첫 열세 단계 분석에는 비교할 이전 분석이 없다. 사용자가 이전 방식의 실행을 기준으로 고르면 도구 결과만 견준다.
  - 보고서 아래의 "더 나은 결과를 얻으려면"은 못 한 단계도 그 단계를 여는 설정과 잇는다. 설정을 켜고 바로 다시 분석할 수 있다. 이전 보고서에서 모델 호출 상한을 올리라던 안내는 하지 않는다. 다시 분석하면 그 상한을 쓰지 않는다.
  - 모델이 없는 서비스의 pull request 댓글은 도구가 찾은 것의 수를 따로 적는다. 결과 항목의 수는 모델이 판단한 것만 세므로 0건만 보면 깨끗한 변경으로 읽힌다.
- 이유: 실행의 요청은 만든 뒤 바꿀 수 없고, 이전 방식을 받을 노드는 더 없다. 노드의 배정을 기다리지 않고 점검이 끝내므로 노드가 멈춰 있어도 취소된다.
- 대안: 기다리던 실행을 새 분석으로 바꿔 시작한다. 사람이 요청하지 않은 몇 시간짜리 실행이 한꺼번에 시작된다.

**A237 — 관리자가 아닌 사용자의 저장소 코드 실행(`others_build_scripts`)은 기본 끔을 지킨다.** (기록 2026-12-22) REQ-015, REQ-057과 TC-1664에 대해 다음을 확정한다.

- 결정:
  - 서비스 스위치의 기본값은 끔이다. 이 사용자의 분석에서는 실행이 필요한 단계가 못 함과 관리자에게 요청하는 방법으로 남는다. 시작하기 전에도 그 단계들을 말한다.
- 이유: 모델이 하는 실행은 격리 공간 안에서 하지만, 플랫폼이 먼저 하는 의존성 설치와 기존 테스트 실행은 격리 공간 밖에서 서비스 계정의 권한으로 돈다. 가입한 누구나 서비스 머신에서 자기 코드를 실행할 수 있게 된다.
- 대안: 켬을 기본으로 하고 위험을 안내한다. 가입이 열린 서비스에서 관리자가 모르는 사이에 허용된다.
- 다시 볼 조건: 의존성 설치와 기존 테스트 실행도 격리 공간 안에서 돈다.

**A238 — 워커는 단계별 분석 처리기 하나만 알린다.** (기록 2026-12-22) REQ-007, REQ-026, REQ-035와 TC-1789, TC-1797에 대해 다음을 확정한다.

- 결정:
  - 등록하는 처리기는 `analysis:stages` 하나다. 도구 실행, 의존성 준비, 기존 테스트 실행은 그 처리기가 안에서 부른다.
  - 알리는 조건은 그대로다. 언어별 기준 분석기가 하나라도 있거나 `--advertise-without-baseline`을 준 노드가 알린다.
  - 이전 판의 노드가 `analysis:stages`를 알리면 새 실행을 받는다. 알리지 않는 노드는 새 실행을 받지 않고, 그런 노드만 있으면 실행은 `no_capable_node`로 기다린다.
  - 이전 방식의 실행으로 확인하던 smoke(모델의 직접 읽기, 단서 후속 조사)는 지운다.
  - 단계의 대화도 시험하지 않은 OpenCode 판으로 했으면 한계 `opencode_version_untested`를 남긴다. 단계 기록의 한계는 보고서의 `limitations`에 실린다. 읽기 규칙이 그대로이므로 생성기 번호는 올리지 않는다.
- 이유: 부를 수 없는 처리기의 능력을 알리면 노드 화면과 배정이 하지 않는 일을 할 수 있다고 말한다.
- 대안: 처리기를 남기고 배정만 막는다. 시험이 쓰지 않는 길을 계속 지켜야 한다.

**A239 — 시작 단추는 하는 일과 못 하게 될 단계를 먼저 보이고, 한 번 더 누르면 시작한다.** (기록 2026-12-22) REQ-055, REQ-057과 TC-1752, TC-1772에 대해 다음을 확정한다.

- 결정:
  - 프로젝트 화면의 **새로 분석**은 열세 단계가 하는 일, 걸리는 시간, 못 하게 될 단계를 담은 상자를 연다. 그 안의 **분석 시작**이 실행을 만든다. 두 번째 단추에 초점이 있어 키보드로는 Enter 두 번이다.
  - 첫 화면과 예약은 같은 안내를 입력 칸 곁에 늘 보인다. 단추는 한 번 누른다.
  - 못 하게 될 단계가 있어도 시작을 막지 않는다.
- 이유: 몇 시간 걸리는 실행이 한 번의 잘못 누름으로 시작되지 않고, 설정이 꺼져 못 한 단계를 끝난 뒤에야 알게 되지 않는다.
- 대안: 누르면 바로 시작하고 안내는 실행 화면에 둔다. 설정을 고치려면 돌고 있는 실행을 취소해야 한다.

**A241 — 역할마다 모델에 한 번씩 묻던 옛 검토를 지운다. 이미 낸 보고서는 그대로 읽는다.** (기록 2026-12-22) REQ-010, REQ-012, REQ-026, REQ-055와 TC-1806~TC-1809에 대해 다음을 확정한다.

- 배경:
  - 모든 분석이 열세 단계다(A234). 발췌 검토와 직접 검토의 처리기는 등록하지 않아 부를 수 없다(A238).
  - 부를 수 없는 코드의 설정과 플래그가 화면과 명령에 남아 있으면 바꿔도 아무 일도 일어나지 않는다.
- 결정:
  - 발췌 검토와 직접 검토, 그 지침(`prompts/review/`), 기록과 범위의 schema와 예시, 답을 읽고 고치던 코드, 예산 relay로 모델에 닿는 길을 지운다. 모델은 단계의 대화로만 부른다.
  - 낸 보고서는 만들 때의 본문과 해시로 열고, 보이고, 내보내고, 확인한다. 저장된 보고서를 읽는 자료형과 문구, 표시 코드는 그대로다. 생성기 번호도 그대로다. 보고서 schema에는 비밀정보 절의 `model_input` 값 `records_not_read` 하나를 더한다.
  - 업그레이드할 때 이전 노드가 하고 있던 실행(A236)은 도구 결과로 보고서를 만든다. 그 검토의 기록은 읽지 않고 한계 `review_records_not_read`를 남긴다. AI 검토 상태는 `not_performed`다.
  - 연결 확인도 단계와 같은 대화로 한다. 대화에는 OpenCode 2.x가 필요하다.
  - 지운 설정 키와 플래그는 한 릴리스 동안 읽고 무시한다. `codeye doctor`, `codeye up`, `codeye start`, 에이전트의 시작 기록이 이름을 한 줄로 알린다. 이전 에이전트가 워커에 보내는 옛 항목도 읽고 쓰지 않는다.
  - `agent.model.relay_file`로만 모델에 닿던 설정은 모델 없이 시작하고, 무엇을 정해야 하는지 말한다. 서비스 계정에 있는 다른 키로 대신 부르지 않는다.
- 이유: 단계가 부르는 연결, 도구, 비밀값 선별만 남아 고칠 곳이 하나다. 무시하는 기간을 두면 설정 파일을 고치기 전에 올려도 서비스가 시작된다.
- 대안:
  - 옛 검토를 설정으로 남긴다: 같은 프로젝트의 분석이 설정에 따라 다른 일을 한다(A234가 없앤 것이다).
  - 저장된 보고서를 새 모양으로 바꿔 쓴다: 이미 내보내고 공유한 본문과 해시가 달라진다.
  - 이전 노드가 하던 실행의 검토 기록도 읽는다: 한 번 쓰고 말 검증과 결과 조립을 모두 남겨야 한다.
  - 지운 키가 있는 설정 파일을 거절한다: 분석에 필요 없는 항목 때문에 서비스가 시작하지 못한다.
- 지운 것에 대한 결정은 [지운 기능의 결정](#지운-기능의-결정) 표에 있다.

**A251 — 비밀값이 있는 파일은 그 줄만 가리고 모델에 보인다. 어느 글자가 비밀값인지 정확히 모르면 전처럼 통째로 뺀다.** (기록 2026-12-23) REQ-011, REQ-057, NFR-006과 TC-1846~TC-1851에 대해 다음을 확정한다. A117과 A158의 "모델 입력에서 뺀다"와 A212의 읽기 도구 관문을 보완한다.

- 배경: 비밀값 한 줄 때문에 파일 전체를 읽지 못했다. 이 저장소에서 읽지 못한 파일 81개 가운데 62개가 비밀값 때문이었고, 그중 28개는 검사의 보고가 아니라 내장 패턴에 걸린 것이었다. `docs/API.md`와 `docs/EXECUTION.md`가 헤더 예시 한 줄로 빠져 문서 단계가 "일부"가 되었다.
- 결정:
  - 검사가 보고한 줄과 내장 패턴에 걸린 줄은 줄 전체를 `[REDACTED]`로 바꾼다. 줄은 지우지 않으므로 번호가 원본과 같다.
  - 그 값이나 값의 조각(`:`나 `@`로 나눈 것)이 또 나오는 줄도 전체를 가린다. 검사가 찾은 값 전체와 그 조각은 다른 파일과 명령의 출력에서도 가린다. 앞 조각이 글자만으로 된 낱말이면 사용자 이름으로 보고 찾지 않는다. `토큰:x-oauth-basic`에서는 앞 조각이 비밀값이다. 명령의 출력에서는 보고된 줄에서 값처럼 생긴 다른 글(따옴표 안, 대입의 오른쪽)도 전처럼 모두 가린다. 다른 파일에서는 그 글을 찾지 않는다. 찾으면 이 저장소에서 시험 자료의 `01234567` 같은 글 때문에 34개가 아니라 360개 파일의 줄이 가려진다.
  - 보고된 줄이나 내장 패턴의 줄이 있는 파일에서는 비밀번호나 토큰이라는 이름 뒤에 `=`나 `:`가 있는 줄도 모두 가린다. 설정 파일에는 비밀값이 모여 있고, 검사는 평범한 낱말로 된 비밀번호를 보고하지 않는다. 코드나 문서의 몇 줄이 더 가려지지만 예외는 두지 않는다. 글만 보고 함수 호출(`token = get(x)`)과 비밀번호(`hunter(2)x`)를 가를 수 없다. 그 값이 8자 이상이고 낱말이 아니면 그 파일의 다른 줄에서도 가린다. 낱말은 다른 줄에서 찾지 않는다.
  - 값은 추측하지 않는다. gitleaks는 일치의 줄과 열만 말하고 일치에는 이름(`api_key = "`)도 들어 있으므로, 템플릿이 `--redact=100`으로 값이 지워진 일치와 그 줄에서 값의 앞뒤 길이를 센다. 열로 구한 자리가 줄에서 센 길이와 맞고, 그 글이 보고된 entropy와 맞고, 읽음 검사도 같은 줄을 보고한 값만 안다고 본다. entropy만으로는 한 글자 옆의 글도 맞을 수 있다. gitleaks가 조각으로 자를 수 있는 큰 파일과 시험하지 않은 gitleaks 판의 값은 모르는 것으로 본다. gitleaks 8.30.1로 첫 줄과 뒤 줄, CRLF, 탭, 한글 뒤, 파일 끝, 두 줄에 걸친 대입, 한 줄의 두 값에서 자리가 모두 맞았다.
  - 값의 자리는 워커의 메모리로만 단계에 넘긴다(`analysis.TaskResult.SecretSpans`). envelope에 쓰면 비밀값의 정확한 위치와 길이가 보고서와 함께 남는다.
  - 모호하면 파일을 통째로 뺀다. 자리를 모르는 보고가 하나라도 있을 때, 값이나 그 조각이 8자보다 짧을 때, 값이 이웃 줄로 이어질 수 있을 때, 비밀 이름이 받은 값이 그 줄에서 끝나지 않을 때(빈칸뿐, `|`, 여는 괄호, 줄 잇기)다. 블록이나 식의 끝을 찾으려면 언어마다 문법을 알아야 한다. 짧은 값은 어느 파일에나 있는 글이라 찾아 가릴 수 없다. 8자는 명령의 출력에서 가리는 값의 하한과 같다.
  - 판단은 모두 원본 글에서 한다. 이미 가린 글에서 다시 판단하면 앞의 값이 지워진 자리 때문에 뒤의 값을 놓친다.
  - 가린 줄이 글이 있는 줄의 절반을 넘으면 파일 자체가 비밀값인 것으로 보고 통째로 뺀다.
  - 가린 줄을 보인 단계는 `model_input_secret_lines_hidden`을 남긴다. 예약 실행의 생략은 이 한계가 있는 보고서를 기준으로 받는다. 같은 소스에서는 같은 줄이 가려진다.
  - 보고서의 코드 발췌는 바꾸지 않는다. 비밀값이 보고되거나 발췌 패턴에 걸린 파일의 원문은 통째로 싣지 않는다(A106). 보고서는 오래 남고 내보내지므로 더 좁게 둔다.
- 결과: 같은 저장소에서 비밀값 때문에 읽지 못하는 파일이 62개에서 40개가 되었다. 25개는 이진 파일과 줄이 길어 검사하지 못한 파일이고, 둘은 대부분이 개인 키인 시험 파일이며, 13개는 비밀 이름이 있는 줄에서 값이나 식이 끝나지 않는 시험 코드와 스크립트다. 34개 파일에서 149줄을 가린다. `docs/API.md`는 9줄, `docs/EXECUTION.md`는 1줄이다.
- 한계: 검사도 내장 패턴도 알아보지 못한 비밀값은 가리지 못한다. 알려진 값의 일부만 떼거나 다른 부호로 바꿔 적은 줄도 그렇다.
- 대안:
  - 보고된 줄에서 값처럼 생긴 글을 모두 값으로 본다: 낱말처럼 생긴 비밀번호를 놓치거나, 이름과 함수까지 다른 파일에서 가린다.
  - 줄에서 값만 바꾼다: 같은 줄에 검사가 보고하지 않은 다른 비밀값이 있을 수 있고, 값의 끝을 한 글자라도 잘못 알면 나머지가 보인다.
  - 이름이 있는 줄마다 파일을 통째로 뺀다: `password: true`가 있는 안내 문서가 다시 빠진다.
  - 템플릿이 값을 찍는다: 원시 stdout이 산출물로 저장되므로 비밀값이 남는다.
  - 가린 줄을 지운다: 뒤의 줄 번호가 밀려 인용이 틀린다.
  - 읽음 검사만 보고한 줄도 쓴다: 조각을 잘라 만든 사본의 줄이라, 틀리면 비밀값이 그대로 보인다. 그런 파일은 드물다.

**A253 — 빌드·실행 준비 단계는 Playwright의 브라우저와 GitHub에서도 받는다.** (기록 2026-12-23) REQ-057과 TC-1855~TC-1857, TC-1859에 대해 다음을 확정한다. A201의 "정한 패키지 저장소"를 넓히고 A209의 "소스 호스트(GitHub)는 열지 않는다"를 바꾼다.

- 배경: 문서대로 설치하는 명령은 패키지 저장소 밖에서도 받는다. 브라우저 테스트와 확장 프로그램에 쓸 Chromium이나 GitHub 릴리스로 나누는 도구를 받지 못하면, 그것이 있어야 도는 기능을 뒤 단계가 끝까지 보지 못한다.
- 결정:
  - 통로의 [목록](EXECUTION.md#패키지-통로)에 Playwright의 브라우저와 GitHub의 주소를 더한다. 받는 도구가 실제로 거치는 주소만 넣는다. 소스 묶음을 주는 `codeload.github.com`은 CMake의 `FetchContent`, npm의 `github:` 의존성, pip에 적은 묶음 주소가 쓰고, `raw.githubusercontent.com`은 설치 스크립트가 쓴다.
  - 통로를 여는 조건, 오프라인 모드, 사설 주소 차단은 그대로다. 통로는 요청에 인증정보를 더하지 않는다.
  - 요청 기록에 주소마다 보낸 양과 받은 양을 더한다. 많이 보내는 것을 막지는 않는다.
  - 패키지를 설치하다가 받는 파일은 둘로 나눈다. Electron의 실행 파일과 uv의 Python은 GitHub에서 오고 없으면 프로젝트가 돌지 않으므로 받는다. 따로 받는 명령이 있거나(Playwright, Puppeteer) 받는 곳이 목록에 없는 것(Cypress, Sentry CLI)은 패키지 설치에서 뺀다.
  - Node의 `fetch`와 Electron의 설치는 알려 주어야 프록시를 쓰므로 `NODE_USE_ENV_PROXY`와 `ELECTRON_GET_USE_PROXY`를 준다. uv는 Python을 목록에 없는 곳에 먼저 물으므로 `UV_PYTHON_INSTALL_MIRROR`로 GitHub를 가리킨다.
- 이유:
  - 통로가 지키는 것은 사설망과 정하지 않은 주소에 닿지 않는 것이다. 전부터 열린 npm과 PyPI도 계정이 있으면 올릴 수 있는 곳이라, GitHub를 닫아도 자료가 나갈 길은 남아 있었다. 그래서 얼마나 나갔는지 기록에서 보이게 한다.
  - `PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD`와 `PUPPETEER_SKIP_DOWNLOAD`가 없으면 `npm install` 전체가 실패하는 프로젝트가 있다. `playwright-chromium` 1.58은 Ubuntu 26.04에 맞는 브라우저가 없어서, `puppeteer` 21은 브라우저를 주는 곳이 목록에 없어서 그렇다. 이 변수가 있어도 `npx playwright install chromium`은 브라우저를 받는다.
- 대안:
  - 모든 주소를 연다: 분석하는 코드가 아무 서버에나 자료를 보낼 수 있다.
  - 보내는 양에 상한을 둔다: 비밀값은 작아서 어떤 상한에도 걸리지 않는다.
  - 운영자가 브라우저와 도구를 노드에 설치한다: 프로젝트마다 다른 판을 맞춰야 한다. 설치된 Google Chrome은 확장 프로그램을 띄우는 `--load-extension`을 받지 않는다.
  - `PLAYWRIGHT_HOST_PLATFORM_OVERRIDE`를 늘 준다: Playwright가 지원하는 운영체제에서도 다른 배포판의 파일을 받는다. 지원하지 않는다고 할 때만 쓰라고 지침이 알린다.

**A254 — 격리 공간의 `/etc/machine-id`는 분석마다 새로 만든다.** (기록 2026-12-23) REQ-057과 TC-1858에 대해 다음을 확정한다.

- 결정: 한 분석의 모든 단계가 같은 값을 보고, 다른 분석은 다른 값을 본다. 노드의 값은 공간에 없다.
- 이유: 이 파일로 컴퓨터를 구분하는 프로그램은 파일이 없으면 실패하거나 멈춘다. 단계마다 값이 다르면 앞 단계가 홈에 남긴 자료를 다른 컴퓨터의 것으로 본다.
- 대안: 노드의 값을 보인다. 노드를 알아볼 수 있는 값이 분석하는 코드에 간다.

**A256 — 테스트와 앱 실행·QA의 상태도 기록으로 정하고, 돌리지 못한 테스트는 남은 일로 센다.** (기록 2026-12-23) REQ-044, REQ-055, REQ-056과 TC-1865~TC-1867, TC-1875에 대해 다음을 확정한다. A240, A243, A244를 보완한다.

- 배경: 같은 프로젝트를 두 번 분석하면 같은 일을 하고도 두 단계의 상태가 달라진다. 실패한 항목이나 찾은 문제가 있으면 `partial`이라 하는 대화가 있고, 돌리지 못한 테스트를 두고 `done`이라 하는 대화가 있다.
- 결정:
  - 받은 항목마다 테스트는 `checks`가 있으면, 앱 실행·QA는 해 본 기록이 있고 `not_tried`가 없으면 그 몫은 끝난 것이다. 대화가 `partial`이라 해도 같다. 실패한 항목, 찾은 문제, 저장하지 않은 화면은 남은 것이 아니다.
  - 테스트의 `suites`에 `could_not_run`이 남으면 대화가 `done`이라 해도 단계는 `partial`이다. 이름이 같은 기록 가운데 명령 번호가 가장 큰 것만 보므로, 나중에 돌려 `pass`나 `fail`로 적으면 남은 것이 아니다. 빈칸의 수만 다른 이름은 같은 이름이다. 보고서의 못 한 것도 같은 함수로 센다.
  - 남은 테스트는 그것을 적은 대화에만 한 번 알린다. 다른 묶음의 대화는 제 몫만 보고 끝난다.
  - `partial`이라 한 대화가 있고 단계에 남은 것이 있으면 규칙은 `stage_reported`다. 남은 것이 다른 대화의 몫이어도 같다. 코드 검토와 구현 확인에서 이런 경우의 규칙은 `stage_incomplete`에서 이것으로 바뀐다.
  - 대화가 모두 `done`이라 했고 돌리지 못한 테스트만 남았으면 규칙은 `stage_tests_not_run`이다. 예약 실행의 생략은 이 규칙을 받는다. 이런 단계가 없었으면 `completed`였을 보고서는 `completed`와 같이 판단한다.
- 이유: 무엇을 했는지는 기록에 있고, 그것을 무엇이라 부르는지는 대화마다 다르다. 테스트를 돌리지 못한 까닭은 소스, 설정, 노드의 도구에 있어 같은 입력이면 다시 만난다.
- 값: 같은 기록에서 보고서의 상태와 못 한 것의 수가 달라지므로 생성기 번호를 44로 올린다.
- 대안:
  - 지침의 끝내기 글만 고친다: 같은 일을 한 두 분석의 상태가 여전히 갈린다.
  - 돌리지 못한 테스트를 모든 대화에 알린다: 다른 묶음의 대화가 제 몫이 아닌 일에 시간을 쓴다.
  - 남은 테스트의 규칙을 `stage_incomplete`로 둔다: 그 노드에서 돌릴 수 없는 테스트가 하나만 있어도, 소스가 그대로인 예약 실행이 매번 분석한다.

**A257 — 한 분석에 다시 따지는 문제는 100개까지다.** (기록 2026-12-23) REQ-055와 TC-1868, TC-1869에 대해 다음을 확정한다. A214의 40개를 바꾼다.

- 결정:
  - 심각한 문제부터 100개를 다시 따진다. 보강할 부분은 그 뒤다(A265). 넘은 문제는 전과 같이 이유와 함께 "확인 못 함"이다.
  - 분석의 8시간과 종합의 15분은 그대로다. 시간이 모자라면 덜 심각한 문제부터 남는다.
- 이유: 문제 하나에 1.4~2분이 걸려 100개면 3시간 20분까지다. 40개를 넘은 문제를 모두 확인하지 못한 채 두는 것보다 그 시간을 쓰는 편이 낫다.
- 값: 문제가 많은 분석이 그만큼 길어진다. 재확인 도중에 시간이 끝난 단계는 `stage_incomplete`라 소스가 그대로여도 다음 예약 실행이 분석한다.
- 대안: 상한을 없앤다. 문제가 수백 개면 언제나 시간이 먼저 끝나, 소스가 그대로인 예약 실행이 매번 다시 분석한다.

**A258 — 모델은 8 MiB까지의 파일을 줄 범위로 읽고 찾는다.** (기록 2026-12-23) REQ-011, REQ-055, REQ-057, NFR-006과 TC-1870~TC-1872에 대해 다음을 확정한다. A212의 읽기 도구를 보완한다.

- 배경: 읽기 도구는 512 KiB가 넘는 파일을 열지 않았다. 명령이 없는 단계(환경 파악, 문서 읽기, 점검 목록, 종합)는 그런 설명서나 명세를 볼 길이 없어 `partial`로 끝난다.
- 결정:
  - 8 MiB까지의 파일은 짧은 파일과 같은 관문을 지나고, 비밀값이 있는 줄을 가리고, 줄 범위로 나간다. 한 번에 주는 양은 그대로다.
  - `search`는 512 KiB가 넘는 파일을 다른 파일을 모두 본 뒤에 찾는다.
  - 비밀정보 검사가 찾은 값도 8 MiB까지의 파일에서 꺼내 다른 파일과 명령의 출력에서 가린다.
  - 보고서에 싣는 원문(파일마다 512 KiB까지)과 문서 탐색의 예산(문서마다 512 KiB, 합계 4 MiB)은 그대로다. 큰 파일의 줄을 근거로 적은 문제에는 위치만 있고 원문은 없다.
- 이유:
  - 한 번 읽을 때마다 파일 전체의 해시를 확인하고 줄로 나눈다. 처음 읽을 때는 전체에서 비밀값을 찾는다. 8 MiB 파일에서 앞의 일은 0.02초, 뒤의 일은 길어야 4초가 걸렸다. 두 배가 되면 이 시간과 메모리도 두 배가 된다.
  - 큰 자료 파일이 코드보다 먼저 나오면 찾기의 시간과 200줄을 그 파일이 다 쓴다.
- 대안:
  - 부른 줄만 읽는다: 스냅샷의 해시와 같은지, 그 줄이 비밀값의 한가운데인지 알 수 없다.
  - 상한을 스냅샷의 파일 상한(16 MiB)과 같게 한다: 그만한 글 파일은 대개 자료를 쏟아 놓은 것이고, 명령이 있는 단계에서는 명령으로 볼 수 있다.

**A259 — 사용자가 읽는 글에 기록 양식의 낱말이 있으면 한 번 돌려보내 우리말로 다시 적게 한다.** (기록 2026-12-23) REQ-055, REQ-056과 TC-1873, TC-1874에 대해 다음을 확정한다.

- 배경: 종합의 글과 단계를 끝낸 이유에 "앱 실행·QA는 partial이다"처럼 양식의 값과 필드 이름이 섞여 나온다. 보고서를 읽는 사람은 양식도 명령 번호도 모른다.
- 결정:
  - `texts`의 `text`, `priorities`의 `reason`, `finish`의 `reason`과 `unblock`을 본다. 답에 낱말마다 대신 쓸 우리말을 준다.
  - 글은 넣은 채로 돌려보낸다. 다시 적지 않거나 다시 와도 그대로면 그 글을 쓴다. 글마다 한 번, `finish`는 대화마다 한 번이다. 대화에 남은 시간이 5분 아래면 돌려보내지 않는다. 글 때문에 단계의 상태가 달라지지 않는다.
  - 우리말로 쓴 글에서 홀로 선 낱말만 본다. 백틱으로 감싼 것, 더 긴 이름이나 경로의 일부, 다른 영어 낱말과 나란히 있어 한 이름으로 읽히는 것은 프로젝트의 말로 본다. 명령 번호는 이 분석에 있는 것만 본다.
  - 플랫폼이 이유에 적는 남은 일도 보고서에 보이는 이름으로 쓴다.
- 이유: 지침에만 적으면 지키지 않은 글이 그대로 보고서에 나온다. 한 번 돌려보내는 값은 답 하나다.
- 대안:
  - 플랫폼이 낱말을 바꿔 넣는다: "partial이다"가 "일부만 함이다"가 되고, 프로젝트에 있는 같은 이름까지 바뀐다.
  - 고칠 때까지 받지 않는다: 같은 글을 되풀이하는 모델은 종합의 글을 잃거나 단계를 끝내지 못한다.
  - 영어 낱말을 모두 돌려보낸다: 프로젝트와 도구의 이름을 쓸 수 없다.

**A261 — 전체 소스의 분석은 지난 분석의 보고서에서 막힌 곳, 해 보지 못한 것, 문서와 약속을 이어받고, 열세 단계가 모두 같은 지난 분석을 본다.** (기록 2026-12-24) REQ-055, REQ-056, REQ-058과 TC-1890~TC-1892, TC-1900, TC-1902에 대해 다음을 확정한다. A221이 점검 목록과 실행 방법만 이어 쓰던 것을 넓힌다.

- 배경: 같은 커밋을 두 번 분석해도 결과가 달라진다. 뒤의 분석은 지난번에 무엇을 못 했고 왜 못 했는지 모른 채 처음부터 한다.
- 결정:
  - 지난 분석은 저장된 점검 목록을 마지막으로 훑은 분석이다. 서버가 그 보고서에서 필요한 필드만 읽어, 목록과 달라진 파일을 보내는 답에 `earlier`로 함께 보낸다. 표나 열은 더하지 않는다.
  - 서버는 시도마다 한 번 보낸다. 받은 것은 환경 파악의 단계 기록에 남는다.
  - 목록, 달라진 파일과 합쳐 960 KiB까지 싣는다. 넘으면 해 보지 못한 것, 문서와 약속 전부, 막힌 곳 순으로 뺀다. 문서를 일부만 보내면 나머지는 없는 문서로 읽히므로 통째로 뺀다.
  - 해 보지 못한 것은 맡은 대화에 이유와 함께 알려 주기만 한다. 단계의 상태는 이번 기록으로 정한다.
  - 볼 범위를 좁힌 분석과 PR 분석은 이어받지 않는다. 보고서를 읽을 수 없으면 이어받지 않고 분석한다.
- 이유:
  - 달라진 파일이 점검 목록을 훑은 분석과 견준 것이다. 다른 분석의 보고서를 읽으면 "그 뒤 바뀐 것"의 기준이 어긋난다.
  - 보고서는 이미 저장되어 있고 바뀌지 않는다. 생성기 43의 보고서에도 같은 필드가 있다.
- 대안:
  - 막힌 곳과 약속을 프로젝트에 따로 저장한다: 사람이 고치는 것이 아닌데 보고서와 어긋날 수 있는 사본이 하나 더 생긴다.
  - 단계마다 서버에 묻는다: 도는 동안 다른 분석이 끝나면 단계마다 다른 분석을 본다.

**A262 — 빌드·실행 준비는 지난 막힌 곳마다 아직 막혔는지 풀렸는지 답한다.** (기록 2026-12-24) REQ-055, REQ-056과 TC-1893~TC-1895, TC-1901에 대해 다음을 확정한다.

- 배경: 저장된 실행 방법이 되면 준비 단계가 `done`으로 끝나, 지난번에 막힌 곳이 풀린 것처럼 보였다.
- 결정:
  - 기록 양식의 `build`에 `cleared`를 더한다. `works`에는 종료 코드 0으로 끝난 명령이 있어야 하고, `not_needed`는 이유로 충분하다. 지난 막힌 곳의 `id`만 받는다.
  - 답하지 않은 것은 끝내려 할 때 이름과 지난 이유를 보여 한 번 돌려보낸다. 그래도 남으면 `stage_incomplete`로 `partial`이다.
  - 답하지 않은 것은 플랫폼이 다시 해 보지 않았다는 말을 붙여 `blockers`에 옮겨 적는다. 단계를 하지 못했을 때도 옮긴다.
- 이유: 다음 분석은 바로 앞 분석의 보고서만 본다. 옮기지 않으면 한 분석이 말하지 않은 것은 그다음 분석부터 없던 것이 된다.
- 값: 답하지 않은 막힌 곳이 남은 분석은 소스가 그대로여도 다음 예약 실행이 다시 분석한다.
- 대안:
  - 답이 없으면 풀린 것으로 본다: 해 보지 않은 것을 보고서가 풀렸다고 말한다.
  - 답할 때까지 돌려보낸다: 답하지 않는 모델은 단계를 끝내지 못한다.

**A263 — 문서 읽기는 지난 분석 뒤 바뀐 문서만 다시 읽고, 다시 읽을 것이 없으면 모델을 부르지 않는다.** (기록 2026-12-24) REQ-055, REQ-058과 TC-1896~TC-1899, TC-1901에 대해 다음을 확정한다.

- 배경: 문서가 그대로여도 약속을 새로 뽑아 이름과 묶음이 바뀐다. 구현 확인의 결과를 앞 분석과 견줄 수 없다.
- 결정:
  - 다시 읽을 문서가 없으면 지난 문서 목록과 약속을 그대로 쓰고 `stage_documents_unchanged`를 남긴다. 예약 실행의 생략은 이 단계를 대화로 끝낸 `done`과 같이 본다.
  - 바뀐 문서가 있으면 나머지는 이미 적힌 채 시작한다. 바뀐 문서에 있던 약속은 다시 확인할 것으로 준다. 사라진 약속은 적지 않는다. 다시 적지 않은 약속은 한 번 묻고 상태는 낮추지 않는다.
  - 문서를 모두 다시 읽는 때는 넷이다. 달라진 파일을 다 알 수 없을 때, 지난 문서 읽기가 `done`이 아닐 때, `.codeye.yml`이 바뀌었을 때, 지금의 기록 양식에 맞지 않는 기록이 있을 때다. 이때도 지난 약속의 이름을 준다.
  - 지난번에 읽지 않고 넘긴 문서가 바뀐 것과, 약속이 없던 문서가 없어진 것으로는 대화를 열지 않는다.
  - 약속의 줄은 지금 소스에 맞춘다. 파일이 없어진 약속은 옮겨 적지 않는다.
- 이유:
  - 약속의 이름이 이어져야 두 분석의 구현 확인을 약속마다 견줄 수 있다.
  - 소스에 없는 줄을 가리키는 기록이 하나라도 있으면 보고서가 그 단계의 기록을 통째로 받지 않는다.
- 대안:
  - 문서를 매번 모두 읽고 지난 이름만 알려 준다: 약속을 다시 묶으면 이름을 이어 쓸 수 없고, 바뀌지 않은 문서에 시간을 쓴다.
  - 사라진 약속도 이유와 함께 적게 한다: 문서에 없는 약속을 보고서가 계속 보인다.

**A264 — 문제마다 얼마나 자주 생기는지를 적고, 드물거나 지금은 생기지 않는 문제는 결과 항목의 끝에 접는다.** (기록 2026-12-24) REQ-048, REQ-056, REQ-059, REQ-060과 TC-1905, TC-1908~TC-1913에 대해 다음을 확정한다.

- 배경: 분석이 찾는 문제는 대부분 사실이다. 그러나 손상된 파일이나 있을 수 없는 입력에서만 생기는 일과, 지금 틀린 동작이 없는 구조 의견이 자주 겪는 문제와 섞여 같은 무게로 보인다. 심각도는 겪었을 때 얼마나 큰지만 말한다.
- 결정:
  - 문제와 재확인의 판정에 `occurs`를 꼭 적는다. 값은 `usual`, `sometimes`, `rare`, `none`이다. 재확인의 값을 쓰고, 재확인이 판정을 남기지 않았으면 문제를 적은 단계의 값을 쓴다.
  - 접는 문제는 플랫폼이 정한다. `rare`와 `none`을 접고, 취약점은 `none`만 접는다. 심각도가 `high`나 `critical`인 문제와 값이 없는 옛 기록의 문제는 접지 않는다. 심각도와 결과 항목은 재확인을 거친 뒤의 것이다.
  - 모델에게는 접는다는 것을 알리지 않는다. 지침에는 값의 뜻만 있다.
  - 지우지 않는다. 접은 문제도 항목의 수와 요약의 수에 든다. 접은 수는 `folded`에 따로 있고, 확인 못 한 문제도 접었으면 여기에만 센다.
  - 접은 문제는 먼저 확인할 항목과 변경 줄 댓글에 들지 않는다. 결과 댓글의 수에는 들고, 그 가운데 몇 개가 접은 것인지 함께 적는다.
  - 접은 문제로 이어진 도구 결과도 먼저 확인할 항목에서 빠진다. 비밀정보 결과는 A217처럼 모델의 판단으로 빠지지 않는다.
- 이유:
  - 얼마나 자주 생기는지는 조건과 코드에서 답할 수 있다. 자리를 규칙으로 정하면 어느 모델이 맡아도 같은 값은 같은 자리에 놓인다.
  - 접는다는 것을 아는 모델은 보이고 싶은 문제의 값을 높여 적을 수 있다.
  - 취약점의 조건은 공격하는 사람이 일부러 하는 일이다. 일부러 해야 생긴다는 것이 드물다는 뜻이 아니다.
  - 크게 잃는 일은 드물어도 알아야 한다.
- 값: 생성기 44의 보고서부터 접는다. 이전 보고서는 저장된 순서와 수 그대로 열린다.
- 대안:
  - 드문 문제를 뺀다: 맞는 문제가 보고서에서 사라지고, 잘못 고른 값 하나가 문제를 숨긴다.
  - 심각도를 낮춘다: 드물지만 큰 문제가 작은 문제로 보인다.
  - 모델이 접을지 정한다: 같은 문제가 모델에 따라 다른 자리에 놓인다.

**A265 — 보강할 부분도 다시 따지고, 먼저 볼 문제의 후보는 플랫폼이 정한다.** (기록 2026-12-24) REQ-055, REQ-056, REQ-059와 TC-1906, TC-1907, TC-1913에 대해 다음을 확정한다. A202의 "보강할 부분은 거치지 않는다"를 바꾼다.

- 배경: 문제를 적은 대화는 크게 말하는 쪽으로 기운다. 얼마나 자주 생기는지는 따로 연 대화가 정해야 하는데 보강할 부분은 그런 대화가 없었다.
- 결정:
  - 재확인은 `improvement`도 받는다. 다른 문제를 모두 따진 뒤에 심각한 것부터 한다. 한 대화에 하나인 것과 100개(A257)는 그대로다.
  - 보강할 부분은 재현하지 않는다. 적힌 코드를 읽어 `confirmed_by_code`, `wrong`, `unconfirmed` 가운데 하나를 정한다. 판정에 따른 자리는 다른 문제와 같다.
  - 처음부터 보강할 부분으로 적힌 문제가 확인되어도 이어진 도구 결과를 기본 목록으로 올리지 않는다.
  - 종합은 먼저 볼 문제의 후보를 볼 순서대로 받는다. 후보는 접지 않은 확인된 문제다. 하나도 없으면 접지 않은 확인 못 한 문제, 그것도 없으면 접은 문제다. 순서는 심각한 것, 약속을 어긴 것, 자주 생기는 것 차례다.
  - 모델은 후보에서 고르고 까닭을 쓴다. 후보가 아닌 문제는 고칠 것과 함께 돌려보낸다.
  - 후보와 보고서의 자리는 같은 코드([`standing.go`](../internal/guide/standing.go))가 정한다.
- 이유: 하나를 고치면 여럿이 풀리는 것은 글을 읽어야 안다. 그래서 고르는 일은 모델에 남기고, 고를 수 있는 범위만 정한다.
- 값: 보강할 부분이 많은 분석은 재확인이 그만큼 길어진다. 시간이 모자라면 보강할 부분부터 남는다.
- 대안:
  - 적은 단계의 값을 그대로 쓴다: 크게 말한 값으로 자리가 정해진다.
  - 플랫폼이 먼저 볼 문제까지 정한다: 까닭이 같은 문제들이 따로따로 자리를 차지한다.

**A266 — 찾은 문제는 고쳐지거나 틀렸다고 밝혀질 때까지 다음 분석이 이어받고, 단계는 그것을 이미 적힌 것으로 안다.** (기록 2026-12-24) REQ-055, REQ-056, REQ-058과 TC-1915~TC-1918, TC-1921, TC-1922, TC-1924에 대해 다음을 확정한다. A261이 막힌 곳, 해 보지 못한 것, 문서와 약속을 이어받던 것을 넓힌다.

- 배경: 모델은 분석마다 다른 길로 코드를 본다. 다시 분석하면 고치지 않은 문제가 보고서에서 사라져, 고친 것인지 다시 찾지 못한 것인지 알 수 없다.
- 결정:
  - 지난 보고서에 서 있는 문제를 심각한 것부터 100개까지 `earlier.problems`로 보낸다. 틀림과 고쳐짐으로 끝난 것은 보내지 않는다. 사람이 숨긴 것은 그 표시와 함께 맨 뒤에 보낸다.
  - `id`, 식별, 처음 찾은 분석과 때를 그대로 옮긴다. 근거 명령의 번호는 그 명령을 돌린 분석의 id와 함께 `entry`와 `verdict` 밖에 둔다.
  - 걸린 코드가 바뀌었는지는 워커가 정한다. 문제와 지난 판정이 적은 파일이나 그것과 import로 바로 이어진 파일이 바뀌었으면 바뀐 것이다. 견줄 수 없어도 같다.
  - 남은 문제와 같은 `id`의 새 문제는 거절한다. 같은 곳에 같은 결과 항목의 문제를 적으면 대화마다 한 번만 같은 문제인지 묻는다.
  - 환경 파악의 단계 기록이 모두 담는다. 자리가 모자라면 해 보지 못한 것과 문서를 먼저 빼고, 문제를 빼면 뺀 수를 남긴다.
- 이유:
  - 다음 분석은 바로 앞 분석의 보고서만 본다. 한 분석이라도 옮기지 않으면 그 문제는 없던 것이 된다. 환경 파악의 기록은 모델이 없어도, 뒤에서 끊겨도 있다.
  - 분석마다 `C1`부터 다시 센다. 번호를 문제 안에 두면 이번 분석의 다른 명령이 근거로 보인다.
  - 막는 코드는 문제가 적힌 줄이 아니라 부르는 쪽에 생기는 일이 많다. 그래서 이어진 파일까지 본다.
  - 겹치는 줄에 다른 문제가 있을 수 있다. 답을 강제하면 맞는 문제를 버린다.
- 값: import 없이 이름으로만 이어진 코드가 바뀐 것은 알지 못하고 지난 판정이 남는다. 같은 문제를 다른 줄에 다른 이름으로 적으면 둘이 된다.
- 대안:
  - 다시 찾은 문제만 식별로 잇는다: 다시 찾지 못한 문제는 여전히 사라진다.
  - 지난 문제를 단계의 `problems`에 미리 적어 둔다: 이번에 찾은 것과 구분되지 않고, 하지 못한 단계에는 적을 곳이 없다.
  - 문제를 프로젝트에 따로 저장한다: 보고서와 어긋날 수 있는 사본이 하나 더 생긴다.

**A267 — 걸린 코드가 바뀐 문제만 다시 따지고, 고쳐짐은 바뀐 줄이나 실행이 보여 줄 때만 받는다.** (기록 2026-12-24) REQ-056, REQ-059와 TC-1918~TC-1920, TC-1923, TC-1924에 대해 다음을 확정한다. A202의 판정에 하나를 더한다.

- 배경: 남은 문제를 분석마다 다시 따지면 새 문제를 찾을 시간이 줄고, 바뀌지 않은 코드의 판정이 모델에 따라 흔들린다. 고친 문제에 쓸 판정이 없어 처음부터 틀린 문제와 섞인다.
- 결정:
  - 재확인은 걸린 코드가 바뀐 문제, 확인하지 못한 문제, 판정이나 `occurs`가 없는 문제만 새 문제와 함께 다시 따진다. 심각한 것부터이고 같으면 새 문제가 먼저다. 보강할 부분은 A265처럼 맨 뒤다. 100개는 합해 센다. 사람이 숨긴 문제는 따지지 않는다.
  - 다시 따지지 못한 문제는 지난 판정을 둔다. 플랫폼이 판정을 만들지 않는다. 바뀐 것은 다시 확인할 때까지 다음 분석에서도 바뀐 것이다.
  - 판정에 `fixed`를 더한다. 이어받은 문제이고, 걸린 코드가 바뀌었고, 바뀐 파일의 줄이나 끝까지 돈 명령이 근거로 있을 때만 받는다. 모자라면 `unconfirmed`다.
  - 새 `severity`를 적지 않은 판정은 지난 판정의 심각도를 쓴다.
  - 재확인 대화에는 지난 판정의 글과 위치, 바뀐 파일을 준다. 지난 명령은 주지 않는다. 그 번호는 이번 분석에서 다른 명령이고, 명령이 쓰던 파일은 지난 작업 사본에 있었다.
  - 종합은 남은 문제와 고쳐진 문제를 나누어 받는다. 먼저 볼 문제의 후보(A265)에는 남은 문제도 든다. 고쳐진 문제와 사람이 숨긴 문제는 들지 않는다.
- 이유:
  - 코드가 그대로면 판정이 달라질 까닭이 없다. 그 시간은 새 문제를 찾는 데 쓴다.
  - 틀림은 처음부터 문제가 아니었다는 뜻이다. 고친 것과 섞이면 무엇을 고쳤는지 보일 수 없다.
  - 바뀌지 않은 코드에서 일어나지 않게 된 문제는 지난 판정이 틀린 것이다.
- 값: 파일 하나가 바뀌면 그것과 이어진 파일의 문제도 다시 따진다. 여러 곳이 쓰는 파일이 바뀌면 재확인이 길어진다.
- 대안:
  - 남은 문제를 모두 다시 따진다: 문제가 쌓일수록 분석이 길어지고, 한 번의 틀린 판정이 맞는 문제를 없앤다.
  - 문제가 적힌 줄이 바뀐 것만 다시 따진다: 부르는 쪽에서 막은 문제가 계속 남는다.
  - 고쳐짐을 모델의 말로 받는다: 재현하지 못한 것이 고쳐진 것이 된다.

## 분석기

**A19 — 실제 분석기 판정 시점.** (기록 2026-11-18) 워커가 task를 시작한 뒤 모듈·도구 probe에서 미지원 입력이나 정책 제외를 확인할 수 있다. 이때 `running → unsupported/skipped_policy`를 기록한다. 두 상태는 종료 상태이며 성공 수에 포함되지 않는다. 상태 어휘와 기존 DB 행은 유지된다. [분석기](ANALYZERS.md)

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
- 자세한 동작: [분석기 팩 계약](ANALYZERS.md#분석기-팩-계약) · [관찰 envelope](ANALYZERS.md#관찰-envelope) · [규칙 문맥과 소스 안 억제](ANALYZERS.md#규칙-문맥과-소스-안-억제) · [공유 interpreter toolchain](ANALYZERS.md#공유-interpreter-toolchain)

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
- 자세한 동작: [저장소 코드 실행 허가](ANALYZERS.md#저장소-코드-실행-허가) · [신뢰와 실행 권한](EXECUTION.md#신뢰와-실행-권한)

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
- 자세한 동작: [C/C++ 팩](ANALYZERS.md#cc-팩) · [compile DB 매핑](ANALYZERS.md#compile-db-매핑) · [compile DB가 없을 때](ANALYZERS.md#compile-db가-없을-때) · [C/C++ 규칙 문맥과 억제](ANALYZERS.md#cc-규칙-문맥과-억제) · [C/C++ 엔진 중복](ANALYZERS.md#cc-엔진-중복) · [작업 사본 밖 파일 내용의 저장 차단](ANALYZERS.md#작업-사본-밖-파일-내용의-저장-차단)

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
- 자세한 동작: [Python 팩](ANALYZERS.md#python-팩) · [저장소 설정과 interpreter](ANALYZERS.md#저장소-설정과-interpreter) · [대상 Python 버전](ANALYZERS.md#대상-python-버전) · [타입 검사기 선택](ANALYZERS.md#타입-검사기-선택) · [Python 엔진 중복](ANALYZERS.md#python-엔진-중복) · [Python 소스 안 억제](ANALYZERS.md#python-소스-안-억제) · [Python 입력 보호](ANALYZERS.md#python-입력-보호)

**A26 — JS/TS 팩.** (기록 2026-11-18) REQ-007/008/012/013/015와 TC-111~113에 대해 기준 분석기는 ESLint 구문 규칙(`javascript.eslint`), 추가 깊이는 tsc와 type-aware ESLint로 하고, 세 작업 모두 저장소 코드를 실행하지 않는다.

- 근거:
  - 스냅샷에 node_modules가 없어 tsc는 실제 저장소에서 대부분 의존성 공백으로 끝난다(실측). 구문 규칙만이 모듈 전반에서 끝까지 실행된다.
  - 저장소 ESLint 설정은 실행 가능한 JS이므로 관리 설정과 `--no-config-lookup`·`--no-inline-config`·빈 suppressions 파일을 쓰고, plugin은 도구 디렉터리 절대 경로로만 읽는다.
  - 의존성 공백이 있는 tsc·type-aware 실행은 실패이며 진단을 모두 보류한다. 공백 실행의 TS2322가 의존성 누락의 결과였다(실측). 저장소 안 파일을 가리키는 import는 공백이 아니다([A180](DECISIONS.md)).
  - eslint JSON은 `-o` 파일이 아닌 stdout으로 받는다. `raw_ref`가 기록된 흐름에 묶여야 하기 때문이다.
  - tsconfig는 비신뢰 입력이다. `generateTrace`·`generateCpuProfile`은 값과 무관하게, emit·tsbuildinfo 경로와 읽기 경로 옵션은 스냅샷 밖일 때 거부하고 옵션 이름만 기록한다.
  - 저장소에서 온 위치 인자는 `./` 접두로 넘기고 eslint는 `--` 뒤에 둔다.
- 대안:
  - 공백 코드만 빼고 나머지를 결함으로 내는 안: 나머지 진단도 의존성 누락의 결과여서 버렸다.
  - 스냅샷 안 emit 경로를 모두 거부하는 안: 적용 플래그 아래에서 아무것도 쓰지 않음을 canary로 쟀고, 거부하면 outDir을 쓰는 대부분의 저장소가 tsc 대상에서 빠져 버렸다.
- 한계: 저장소 ESLint 설정을 따르는 실행은 없으므로 저장소가 정한 규칙·plugin의 결과는 보이지 않는다.
- 자세한 동작: [JS/TS 팩](ANALYZERS.md#jsts-팩) · [JS/TS 실행](ANALYZERS.md#jsts-실행) · [저장소 코드와 tsconfig 검사](ANALYZERS.md#저장소-코드와-tsconfig-검사) · [의존성 공백](ANALYZERS.md#의존성-공백) · [JS/TS 규칙 문맥과 억제](ANALYZERS.md#jsts-규칙-문맥과-억제)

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
  - unsafe·panic review는 clippy의 allow-by-default lint 여섯 개를 켜서 한다. 모듈은 가장 바깥 Cargo.toml마다 하나이고 `--workspace --all-targets`, 기본 feature, host target이다.
- 대안:
  - 운영자 레지스트리 캐시 플래그: cargo가 오프라인에서도 CARGO_HOME에 쓰므로 읽기 전용 캐시를 줄 수 없어 만들지 않았다.
  - `unwrap_used` 등 더 시끄러운 restriction lint: 테스트 코드에서 쏟아져 켜지 않았다.
- 자세한 동작: [Rust 팩](ANALYZERS.md#rust-팩) · [Rust 환경](ANALYZERS.md#rust-환경) · [링커와 `--toolchain-path`](ANALYZERS.md#링커와---toolchain-path) · [Rust 실행과 lint 수준](ANALYZERS.md#rust-실행과-lint-수준) · [unsafe·panic lint](ANALYZERS.md#unsafepanic-lint) · [Rust 규칙 문맥과 억제](ANALYZERS.md#rust-규칙-문맥과-억제)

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
- 자세한 동작: [compile DB 생성](ANALYZERS.md#compile-db-생성) · [도구 경로](ANALYZERS.md#도구-경로) · [Rust 환경](ANALYZERS.md#rust-환경)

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
- 자세한 동작: [구조·중복과 비밀값 팩](ANALYZERS.md#구조중복과-비밀값-팩) · [지표는 결함이 아니다](ANALYZERS.md#지표는-결함이-아니다) · [gitleaks](ANALYZERS.md#gitleaks) · [비밀값 처리](ANALYZERS.md#비밀값-처리) · [모델 입력의 비밀값 선별](ANALYZERS.md#모델-입력의-비밀값-선별)

**A43 — Rust와 JS/TS 의존성 받기.** (기록 2026-11-19) REQ-012/014/015, NFR-006과 TC-200~205에 대해 A42의 틀로 Rust는 공유 `CARGO_HOME`에, JS/TS는 attempt 실행 사본의 `node_modules`에 받는다. Rust 받기는 저장소 코드 실행 허가를 따르고 JS/TS 받기는 허가와 무관하다.

- 근거:
  - Rust는 `cargo fetch --locked --target <host>`로 공유 캐시(`rust/cargo`)에 받고 cargo check·clippy가 그 `CARGO_HOME`을 `--offline`으로 읽는다. `Cargo.lock`이 없으면 `generate-lockfile`로 만든 것을 task 디렉터리에 두고 분석기가 실행하는 동안만 사본에 놓는다. 실행 사본에 남기면 작업 사이 되돌리기가 지우고, 뒤 작업이 manifest에 없는 파일을 보게 된다.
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
- 자세한 동작: [의존성 준비](ARCHITECTURE.md#의존성-준비) · [Rust 받기](ANALYZERS.md#rust-의존성-받기) · [JS/TS 받기](ANALYZERS.md#jsts-의존성-받기) · [한계](ANALYZERS.md#의존성-받기의-한계)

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
- 자세한 동작: [Python 받기](ANALYZERS.md#python-의존성-받기) · [import·stub 공백](ANALYZERS.md#importstub-공백) · [의존성 준비](ARCHITECTURE.md#의존성-준비)

**A45 — 보고서 Markdown·HTML은 요약 보기를 기본으로 한다.** (기록 2026-11-19) REQ-009/012/027, NFR-007/008과 TC-220, TC-223~225에 대해 다음을 확정한다.

- 근거:
  - 첫 자체 분석의 보고서 Markdown이 19,096줄이었다.
  - 요약 보기는 렌더링이라 저장 본문·digest·JSON을 바꾸지 않고, 이전 리비전도 같은 요약으로 보인다. 요약의 경로 판단은 경로 규칙만 쓴다.
- 대안: 보고서 본문에 요약을 저장하는 안은 같은 사실을 두 번 저장하고 표시 규칙을 바꿀 때마다 builder를 올려야 한다.
- 자세한 동작: [내보내기 상세도](REPORT.md#내보내기-상세도)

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
- 자세한 동작: [GitHub 연결](GITHUB.md#pull-request-분석) · [결과 댓글](GITHUB.md#결과-댓글) · [PR 보고서](REPORT.md#pull-request-보고서) · [보안](SECURITY.md)

**A42 — 의존성 받기.** (기록 2026-11-19) REQ-004/014/015, NFR-006과 TC-194~199에 대해 분석기가 import를 풀 수 있도록 분석 전에 모듈마다 의존성을 받고, 분석기는 그 뒤에도 오프라인으로 받은 캐시만 읽는다.

- 근거:
  - import를 풀지 못하면 타입 검사가 실패하고(`dependency_unavailable`) 그 모듈의 정적 분석은 비어 있다. 운영자가 캐시를 미리 채우게 하는 대신 받는다. 받는 단계와 읽는 단계를 나눠, 받기가 실패해도 분석기의 실행 경로와 실패 사유는 받기가 없을 때와 같다.
  - 프로젝트 선택 `fetch_dependencies`(기본 켬, 로컬·Git 모두)와 노드 운영자 스위치가 둘 다 켜져야 한다. 노드 스위치는 `--dependency-fetch`이고, `codeye up`이 띄운 에이전트는 켬이다.
  - 분석 품질을 기본으로 두고 네트워크 접속은 노드 운영자가 끌 수 있다.
  - 빌드 스크립트와 달리 Git 저장소도 기본 켬인 것은 받기가 저장소 코드를 실행하지 않고 go.sum으로 검증하기 때문이다. 남는 영향은 모듈 이름이 proxy에 알려지는 것이다([보안](SECURITY.md#소스와-네트워크)).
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
- 자세한 동작: [의존성 준비](ARCHITECTURE.md#의존성-준비) · [Go 의존성 받기](ANALYZERS.md#go-의존성-받기) · [보고서 공백](REPORT.md#분석-범위와-한계)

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
- 자세한 동작: [작업 사본 되돌리기](ANALYZERS.md#실행-규칙) · [종료 등급과 결과](ANALYZERS.md#종료-등급과-결과) · [Python 결과 판정](ANALYZERS.md#python-결과-판정) · [모델 입력의 비밀값 선별](REVIEW.md#모델-입력의-비밀값-선별)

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
- 자세한 동작: [종료 등급과 결과](ANALYZERS.md#종료-등급과-결과), [cppcheck](ANALYZERS.md#cppcheck), [Java 팩](ANALYZERS.md#java-팩)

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
  - 규칙을 고치는 동안 보고 전용 자료가 일부 보여 분할이 지켜지지 않았다. 그 자료는 모두 개발 숫자로 세고 처음 보는 자료를 최종 보고 전용으로 따로 정했다([측정](ANALYZERS.md#opengrep-규칙-측정)).
- 자세한 동작: [Opengrep 패턴·taint 팩](ANALYZERS.md#opengrep-패턴taint-팩) · [SARIF 입력 어댑터](ANALYZERS.md#sarif-입력-어댑터) · [규칙 문맥과 억제](ANALYZERS.md#규칙-문맥과-억제) · [엔진 중복](ANALYZERS.md#엔진-중복-1) · [기본 심각도](ANALYZERS.md#기본-심각도)

**A61 — 도구 finding의 심각도는 분석기 팩의 표가 정한다.** (기록 2026-11-25) REQ-007/009/011/012/013, NFR-007과 TC-292, TC-300에 대해 다음을 확정한다.

- 정한 것:
  - 분석기 팩마다 규칙 계열 표가 도구 finding의 기본 심각도(`info`~`high`, `critical` 제외)를 정한다.
- 근거:
  - 표는 구조화 데이터(분석기 ID, envelope의 규칙 팩 ID·버전, 규칙 ID, 원시 등급)만 읽고 모델은 심각도를 정하지 않는다. 표에 없는 규칙, 표가 없는 분석기, 표의 규칙 팩 버전 목록에 없는 envelope은 `low`다. envelope의 규칙 팩 버전은 올리지 않았다. run 비교의 규칙 문맥(TC-104)이 그 버전에 묶여 있어 표만 바꿔도 이전 실행과의 비교가 끊기지 않게 하기 위해서다.
  - 발견 순위(PR 댓글, 요약의 우선순위, 보조 경로 발견 목록)는 검증 상태를 먼저 본다. 표가 도구 finding에 `high`를 줄 수 있어, 심각도를 먼저 보면 미검토 도구 finding이 지지된 발견을 짧은 목록 밖으로 밀어내기 때문이다.
  - run 비교에서 두 쪽이 다른 표를 썼으면 도구 finding의 심각도 차이는 발견의 변경이 아니라 도구 문맥 차이 `tool:<analyzer>:severity_table` 하나로 보고한다. 위치·규칙·메시지가 같은 진단들의 원시 등급이 다르면 한 도구 finding은 그중 높은 기본 심각도를 쓴다.
- 자세한 동작: [기본 심각도](ANALYZERS.md#기본-심각도)

**A62 — 시험·예제 등 배포 코드가 아닌 경로의 도구 진단은 기본 심각도를 낮춘다.** (기록 2026-11-25) REQ-007/009/011/013, NFR-007과 TC-301, TC-303에 대해 다음을 확정한다. A61의 기본 심각도 표를 보완한다.

- 정한 것:
  - 도구 진단의 파일이 시험·예제·벤치마크·생성물·외부 코드 경로이면, 규칙 계열의 표 심각도를 그 계열의 "배포 코드가 아닌 경로" 등급으로 낮춘다.
  - 경로의 종류는 파일 경로만 보는 공용 규칙(`record.PathClass`) 하나가 정한다.
- 자세한 동작: [기본 심각도(경로 규칙)](ANALYZERS.md#기본-심각도)

**A67 — GCC 분석의 복잡도 한도는 그 단위의 한계이고, 끝까지 분석한 단위를 실패로 만들지 않는다.** (기록 2026-11-26) REQ-007/008/012, NFR-006과 TC-320에 대해 다음을 확정한다. 이유: 실제 C 프로젝트의 분석기만 실행에서 GCC 작업이 모두 `gcc_analyzer_too_complex`로 실패했고, 끝까지 분석한 단위가 있어도 처리 파일이 0이었다([평가 결과](EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)).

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

[GCC 파일 디스크립터 검사](ANALYZERS.md#gcc-파일-디스크립터-검사)

**A68 — compile DB에 없는 C/C++ 소스에 다른 항목의 컴파일 인자를 빌려 주지 않는다.** (기록 2026-11-26) REQ-007/008, NFR-006에 대해 다음을 확정한다. compile DB 모드의 범위 안 소스 중 DB에 항목이 없는 것은 전과 같이 `not_in_compile_db`이며 처리 파일이 아니다.

1. **측정.** clangd 식 보간(같은 디렉터리와 가장 긴 공통 경로의 항목, 같은 확장자 우선)으로 C 사례 세 개의 빠진 소스에 인자를 만들어 cppcheck·clang-tidy를 제품 선택 그대로 실행했다.
   - 빠진 소스는 대부분 시험 코드와 시험 framework에 딸린 예제였다. 빌린 인자로는 framework 헤더를 찾지 못해 그 대부분이 clang-tidy 컴파일 오류로 끝났다.
   - 배포 코드 경로의 빠진 소스는 몇 개뿐이었고 컴파일되어 진단을 냈다. 꺼진 build 옵션의 소스, fuzz harness, 시험 프로그램처럼 구성한 build가 컴파일하지 않는 파일이다.
   - 수치는 [평가 결과](EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)에 있다.
2. **이유.** compile DB는 프로젝트가 구성한 build가 무엇을 어떤 인자로 컴파일하는지의 근거다.
   - 빌린 인자의 결과에는 그 근거가 없고, 시험 경로에서는 컴파일 오류만 늘었다.
   - 배포 코드 경로에서 더 얻는 진단은 구성한 build 밖의 코드이고 정밀도의 근거가 없다.
   - 빌린 인자의 관찰과 DB 근거의 관찰을 한 작업에 섞으면 처리 파일과 작업 상태의 뜻이 흐려진다.
3. **다시 볼 조건.** 넣는다면 같은 디렉터리의 항목만 빌리고, DB 근거의 작업 결과(상태·처리 파일·단위 상태)를 바꾸지 않는 별도 최선 노력 단계로 둔다. 배포 코드에서 그렇게 얻은 진단이 실제 문제라는 표본이 있을 때 한다.

[번역 단위 범위](ANALYZERS.md#번역-단위-범위와-생성-헤더)

**A69 — cargo check·clippy는 시험·벤치·예제 대상만 컴파일되지 않으면 그 종류를 빼고 다시 실행한다.** (기록 2026-11-26) REQ-007/008/012, NFR-006과 TC-322에 대해 다음을 확정한다. A27의 unsafe·panic review 항목이 정한 `--all-targets`는 기본 선택으로 유지한다.

- 이유: 실제 Rust 프로젝트의 분석기만 실행에서 cargo check·clippy가 `package_errors`로 실패했다. 원인은 안정 toolchain이 nightly 전용 벤치의 `#![feature]`를 거부한 것(E0554)이었다. 라이브러리와 바이너리는 컴파일되었는데 배포 코드의 결과가 실패한 작업에 갇혔다([평가 결과](EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)).

1. **조건.** 첫 실행이 exit 101이고 stdout을 끝까지 해석했으며, lint가 아닌 컴파일 오류의 대상 종류가 모두 `test`·`bench`·`example`이고, stderr가 다른 원인(toolchain, lockfile, 의존성, linker, manifest, build script, 문서 충돌)을 말하지 않을 때만 다시 실행한다. 대상 종류는 cargo JSON 레코드의 `target.kind`에서 읽고 stderr 문구로 추측하지 않는다.
2. **재실행.** 실패한 종류만 뺀 대상 플래그로 한 번만 실행하고, 결과는 재실행의 판정 그대로다. 새 target 디렉터리를 쓴다. 실패한 대상이 남긴 dep-info가 처리 파일로 읽히지 않게 하기 위해서다. 한계 `failing_target_kinds_excluded`와 `excluded_target_kinds`·`targets`·선택으로 무엇을 빼고 검사했는지 남긴다.
3. **채택하지 않은 안.**
   - 처음부터 `--lib --bins`만 검사하는 안: 컴파일되는 시험 코드의 진단과 처리 범위를 모든 프로젝트에서 잃는다.
   - nightly toolchain으로 바꾸는 안: 운영자가 정한 toolchain을 바꾸고 다른 결과를 낸다.
   - 첫 실행의 실패한 대상 오류를 성공한 envelope의 도구 오류로 싣는 안: envelope 계약(성공에는 도구 오류가 없음)에 어긋난다. 첫 실행의 원시 stream은 실행 기록으로 남는다.

[Rust 실행](ANALYZERS.md#rust-실행과-lint-수준)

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
- 자세한 동작: [Java 팩](ANALYZERS.md#java-팩) · [Java 로컬 클래스패스](ANALYZERS.md#java-로컬-클래스패스)

**A71 — cargo doc은 라이브러리 이름이 겹치는 패키지 쌍에서 더 깊은 쪽을 빼고 다시 실행한다.** (기록 2026-11-26) REQ-007/012, NFR-006과 TC-327에 대해 다음을 확정한다. A69와 같은 방식으로 재실행한다.

- 이유: 실제 Rust workspace에서 rustdoc 작업이 `doc_output_collision`으로 실패했다. C API 래퍼 패키지가 본 패키지와 같은 라이브러리 이름을 써서 cargo가 workspace 전체의 문서화를 거부했다([평가 결과](EVALUATION-RESULTS.md#분석기-실행-범위도구만-조건)).

1. **조건.** 첫 실행이 exit 101이고 stream을 끝까지 받았으며, stderr가 출력 이름 충돌만 말하고(toolchain, lockfile, 의존성, linker, manifest, build script, 컴파일 오류가 없음) 충돌한 패키지 쌍을 cargo 문구에서 읽을 수 있을 때만 다시 실행한다.
2. **뺄 패키지.** 각 쌍에서 manifest 디렉터리가 더 깊은 패키지를 뺀다. 깊이가 같으면 이름 순서가 뒤인 것을 뺀다. 저장소 루트의 패키지가 보통 본 라이브러리이고 하위의 같은 이름은 래퍼라는 관찰에 따른 규칙이며, 결정적이어서 같은 입력에서 같은 패키지를 뺀다.
3. **기록.** 한계 `doc_colliding_packages_excluded`, `excluded_packages`, 선택의 `--exclude`로 무엇을 빼고 문서화했는지 남긴다.
4. **채택하지 않은 안.** 패키지마다 따로 문서화하는 안: 같은 출력 경로를 쓰므로 실행마다 target 디렉터리를 나눠야 하고, 실행 수가 패키지 수만큼 는다.

**A117 — head 비밀정보 검사는 보통 검사 뒤에 읽음 표지를 붙인 겹치는 조각 사본을 한 번 더 검사하고, 읽었다고 보인 파일만 모델 입력이 될 수 있다.** (기록 2026-12-04) REQ-008·011·015·031과 TC-820~829, TC-834~838에 대해 head 검사는 gitleaks가 읽었다는 증거(조각마다 붙인 표지)가 있는 파일만 처리 파일로 세고, 증거가 없는 파일은 모델 입력에서 뺀다. A116이 버린 "큰 파일을 겹치는 조각으로 검사하는 안"을 head 검사에 한해 이 결정이 대신한다. merge base 검사는 바꾸지 않는다. 찾은 비밀값의 줄만 가리는 것은 [A251](#분석-단계)이 정한다.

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
  - 새 노드를 이 기능 이전의 controller 아래에서 돌리면 보고서가 뺀 파일을 보이지 않는다. controller를 먼저 올린다([운영](OPERATIONS.md#v013에서-올릴-때)).
- 자세한 동작: [gitleaks 읽음 증명 검사](ANALYZERS.md#gitleaks) · [모델 입력의 비밀값 선별](ANALYZERS.md#모델-입력의-비밀값-선별) · [선별의 한계](ANALYZERS.md#선별의-한계) · [검토의 비밀값 task 결과 처리](REVIEW.md#모델-입력의-비밀값-선별)

**A105 — Go 분석기 셋은 attempt마다 한 번 정한 빌드 캐시를 함께 쓰고, 노드는 프로젝트별 캐시를 attempt 사이에 남긴다(기본 켬).** (기록 2026-12-04) REQ-018·044, NFR-009·010과 TC-560~589·596·597에 대해 go vet·Staticcheck·errcheck가 attempt 하나의 빌드 캐시를 함께 쓰고, 노드는 프로젝트별 캐시를 attempt 사이에 남기며, 기본은 켬이고 에이전트 스위치로 끈다. [분석기 동시 실행](EXECUTION.md#분석기-동시-실행)이 남긴 "공유 빌드 캐시로 중복 타입 검사를 없애는 것"의 답이다.

- 근거:
  - 실제 도구로 잰 결과가 같고 이득이 크다. 이 저장소 이전 시점(Go 파일 285개)에서 세 도구 합계가 43초에서 attempt 안 공유 20초, 앞 attempt가 남긴 캐시 7초가 됐다. 모든 명령의 종료 코드·stdout·stderr가 이전 동작과 같았다([측정과 동일성](ANALYZERS.md#go-빌드-캐시)).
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
- 자세한 동작: [Go 빌드 캐시](ANALYZERS.md#go-빌드-캐시) · [OPERATIONS의 `agent.go_build_cache`](OPERATIONS.md) · [보안](SECURITY.md) · [분석기 task 결과 필드](API.md)

**A141 — 스냅샷에 있는 자산 파일의 부수효과 import는 의존성 공백이 아니다.** (기록 2026-12-12) REQ-007/013과 TC-1200~TC-1204에 대해 다음을 확정한다.

- 이유: Vite 프런트엔드가 의존성을 받은 뒤에도 `./styles/fonts.css` 같은 import 하나가 TS2882로 tsc와 type-aware ESLint를 `dependency_unavailable`로 끝내고, 모듈의 모든 타입 진단을 보류시켰다.

- TypeScript 6.0.3은 해석하지 못한 모든 부수효과 import를 TS2882로 보고하며, 없는 패키지·없는 파일·있는 자산 파일의 메시지가 같다. 진단 하나로는 가를 수 없으므로 진단의 파일, 메시지의 지정자, 스냅샷 manifest로 가른다. 상대 경로이고 스냅샷 안의 코드가 아닌 파일이면 자산이다.
- 자산 import는 공백도 관찰도 아닌 한계(`side_effect_asset_imports_unresolved`)다. 나머지 진단은 보고한다. 패키지·없는 파일·폴더·코드 파일·스냅샷 밖 경로는 전과 같이 공백이다. TS2882를 공백 코드에서 빼거나 `--noUncheckedSideEffectImports false`를 주는 방법은, 없는 패키지의 import까지 조용히 지우므로 택하지 않았다.
- 규칙 선택·도구 플래그·규칙 팩 ID는 같고 같은 입력에서 달라지는 것은 전에 `failed`였던 실행이 끝까지 가는 것뿐이다. 이전 실행에는 이 import가 있는 모듈의 관찰이 없었으므로 A26의 규칙 문맥과 A61·TC-104의 비교는 끊기지 않고, 규칙 팩 버전은 올리지 않는다. 보고서 생성기도 바뀌지 않는다.
- 같은 변경에서 errcheck의 링크 확인이 이 attempt의 의존성 작업이 설치한 `node_modules` 트리 안을 걷지 않게 했다(gitleaks와 같은 규칙). 전에는 JS 의존성을 받은 모든 저장소에서 `workspace_link_refused`로 실행되지 않았다. 저장소 자신의 트리의 링크는 그대로 거부한다.
- 자세한 동작: [의존성 공백](ANALYZERS.md#의존성-공백)

**A151 — Maven 모듈의 SpotBugs 컴파일 classpath는 `deps.java`가 POM을 읽어 받는다.** (기록 2026-12-12) REQ-007/008/012/014, NFR-006과 TC-1324~TC-1327에 대해 다음을 확정한다. [A70](DECISIONS.md)이 측정이 생길 때까지 미룬 전이 classpath다.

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
  - 형제 모듈 자신의 `provided` 의존성은 classpath에 없어 그 컴파일이 실패할 수 있다(`java_sibling_compilation_failed`). build 중 생성되는 소스(annotation processor, 템플릿, protobuf)는 없다. 이 가운데 템플릿 소스는 뒤에 [A153](DECISIONS.md)이 컴파일 문맥으로 넣었다.
  - annotation processor를 실행하지 않으므로(`-proc:none`) Lombok처럼 processor가 만드는 멤버에 기대는 소스는 JAR가 있어도 컴파일되지 않는다.
  - 저장소는 하나다. POM의 `<repositories>`, 인증이 필요한 저장소, 환경의 proxy는 쓰지 않는다.
  - 오프라인에서 `maven_repository_url`이 없으면 받지 않는다. `codeye doctor`의 Java 줄에 `dependency_source`가 빠진 것으로 나온다. PMD와 SpotBugs는 전과 같이 실행된다.
  - 의존성이 없던 Maven 모듈에는 건너뛴 `deps.java` 작업이 하나 는다. 받기가 실패한 모듈은 실패 작업이 하나 늘고 SpotBugs는 받은 JAR만으로 컴파일한다.
- SpotBugs의 규칙 선택과 플래그는 같다. 받은 classpath를 쓴 실행은 `rule_pack.selection`의 `java-classpath-sha256=<digest>`와 한계 `java_classpath_resolved_from_poms`가 그 차이를 기록한다. 규칙 팩 버전은 올리지 않는다.
- 자세한 동작: [Java 의존성 받기](ANALYZERS.md#java-의존성-받기), [Java 팩](ANALYZERS.md#java-팩), [오프라인 모드](OPERATIONS.md#오프라인-모드)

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
- 자세한 동작: [compile DB 생성](ANALYZERS.md#compile-db-생성), [compile DB가 없을 때](ANALYZERS.md#compile-db가-없을-때)

**A153 — `templating-maven-plugin`을 쓰는 Maven 모듈의 템플릿 소스는 SpotBugs 컴파일 문맥에 넣는다.** (기록 2026-12-13) REQ-007/008/012와 TC-1328에 대해 다음을 확정한다. [A151](DECISIONS.md)로 classpath를 받은 뒤에도 gson의 SpotBugs 여섯 개가 실패했다. gson 본체의 운영 소스가 `src/main/java-templates/.../GsonBuildConfig.java`의 클래스를 쓰는데, 이 소스는 build가 플러그인으로 `${project.version}`을 치환한 사본을 컴파일하는 것이라 `src/main/java`에 없다.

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
- 자세한 동작: [Java 팩](ANALYZERS.md#java-팩)

**A154 — compile DB 모드의 cppcheck에는 노드 플랫폼의 컴파일러 내장 매크로를 고정 표에서 준다.** (기록 2026-12-13) REQ-007/008과 TC-1329~1331에 대해 다음을 확정한다. CMake가 compile DB를 쓴 fmt, libuv, hiredis에서 Required인 cppcheck 작업이 `translation_unit_errors`로 실패했다. 원인은 저장소마다 `#error` 하나였다(byte order를 모름, 플랫폼을 모름, 포인터 크기를 모름). 컴파일러는 대상을 가리키는 매크로를 스스로 정의하지만 cppcheck는 하나도 정의하지 않고, compile DB 모드에서는 항목의 매크로만으로 한 가지 설정을 확인하기 때문이다.

- 근거:
  - 매크로는 노드 자신의 플랫폼 것이다. 이 팩은 이미 `--platform=native`로 분석하고 `target.platform`에 노드 플랫폼을 적는다. 새 가정을 더하지 않는다.
  - 고정 표에서 고른다. compile DB 항목의 컴파일러는 실행하지 않는다는 규칙([compile DB 생성](ANALYZERS.md#compile-db-생성))을 지키고, 같은 노드 플랫폼이면 어느 노드에서나 같은 입력이 된다.
  - 대상에 관한 사실만 준다(OS, 프로세서, 데이터 모델, byte order). 컴파일러 정체(`__GNUC__`, `__clang__`, `_MSC_VER`)는 주지 않는다. cppcheck가 읽지 못하는 컴파일러 확장 쪽 코드를 고르게 된다.
  - `-D`가 아니라 강제 include(`--include`)로 준다. compile DB 모드에서는 둘의 레코드가 같았다(hiredis, cppcheck 2.13.0과 2.22.0). 헤더는 매크로마다 `#ifndef`로 감싸 항목의 `-D`가 이기게 하고, 무엇을 주었는지가 scratch의 파일 하나로 남는다.
  - compile DB 모드에만 준다. 축소 모드는 cppcheck가 설정 조합을 스스로 찾고 `#error`로 끝나는 조합을 건너뛰어 이 실패가 없다. 거기에 매크로를 고정하면 찾는 조합이 준다(hiredis: 59개에서 9개, `-D` 실측).
  - 실측(cppcheck 2.13.0, 같은 규칙 선택, `preprocessorErrorDirective`는 셋 다 1건에서 0건): 레코드가 hiredis 126→164, libuv 82→1015, fmt 435→825. `#error` 하나가 그 단위의 나머지 분석을 가리고 있었다.
- 대안:
  - 항목의 컴파일러에 내장 매크로를 묻는 안(`cc -dM -E`): 가장 정확하지만 저장소가 고른 실행 파일을 실행한다. 하지 않는다.
  - `preprocessorErrorDirective`를 단위 하나의 실패로만 세는 안: 2.13.0과 2.22.0 모두 이 레코드에 단위(`file0`)를 적지 않아 어느 단위인지 알 수 없고, 알더라도 그 단위는 분석되지 않은 채다. 원인을 없애는 쪽을 택한다.
  - 축소 모드에도 주는 안: 위의 실측대로 확인하는 설정 조합이 준다.
  - 규칙 팩 버전을 올리는 안: 버전은 규칙 선택(켜는 검사, 검사 수준, 플랫폼)의 이름이고 그것은 같다. [A151](DECISIONS.md)·[A152](DECISIONS.md)처럼 selection의 항목으로 차이를 기록한다. 버전을 올리면 심각도 표의 버전 목록과 예제도 함께 바꿔야 하는데 규칙과 등급은 그대로다.
- 한계:
  - 교차 컴파일용 compile DB도 노드 플랫폼으로 분석한다(`--platform=native`와 같은 가정). 항목의 드라이버 이름은 기록만 하고 대상 선택에 쓰지 않는다.
  - windows 행은 `_WIN32`, `_WIN64`뿐이다. 프로세서와 데이터 모델 매크로는 MSVC와 MinGW가 다르고, 항목이 어느 쪽인지는 컴파일러를 실행하지 않고는 정할 수 없다.
  - 표에 없는 플랫폼은 전과 같다(`platform_macros=none`). 표에 없는 매크로(`__SIZEOF_INT128__`, `__GLIBC__`, 기능 시험 매크로 등)를 묻는 `#error`는 남는다.
  - 항목이 `-U`로 지운 매크로를 다시 정의한다.
  - 전에 `#error`에서 멈추던 단위가 끝까지 읽히므로 그 단위의 관찰과 구문 오류가 새로 보인다(fmt의 시험 소스 다섯 개: `syntaxError` 4건, `unknownMacro` 1건. 단위를 가리키므로 [A150](DECISIONS.md)대로 그 단위만 `failed_parse`다).
- 규칙 선택과 규칙 팩 버전은 같다. compile DB 모드의 모든 C/C++ run은 `rule_pack.selection`에 `platform-macros=<os>/<arch>-v1`이 붙어 이 변경 전의 run과 `rule_context_changed`이며, `target.properties.platform_macros`가 쓴 행을 적는다. 표를 바꾸면 표 버전을 올린다.
- 자세한 동작: [cppcheck의 플랫폼 매크로](ANALYZERS.md#cppcheck의-플랫폼-매크로)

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
- 자세한 동작: [타입 오류 패키지를 뺀 두 번째 실행](ANALYZERS.md#타입-오류-패키지를-뺀-두-번째-실행), [go vet](ANALYZERS.md#go-vet), [Staticcheck](ANALYZERS.md#staticcheck)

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
- 자세한 동작: [JS/TS 의존성 받기](ANALYZERS.md#jsts-의존성-받기)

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
  - 켜진 Git 프로젝트는 등록한 저장소의 build script·`build.rs`·proc macro·기존 테스트를 서비스 계정 권한으로 격리 없이 실행한다([보안](SECURITY.md)). 같은 저장소에 push할 수 있는 다른 사람의 브랜치와 PR도 같다.
  - 포크 판정은 GitHub가 고정 때 준 head 저장소 이름이다. 같은 저장소 이름이면 같은 저장소의 코드로 본다.
- 자세한 동작: [API](API.md#프로젝트-등록), [사용 안내서](GUIDE.md#프로젝트별-분석-선택)

**A158 — gitleaks의 공개용 값은 보고서에 싣지 않고, 그 파일은 모델 입력에서 계속 뺀다.** (기록 2026-12-14) REQ-007/012/015와 TC-1358~1360에 대해 다음을 확정한다.

- 이유: 기준선의 gitleaks 결과 84건 가운데 실제 비밀값은 없었다. 공개 식별자 5건(브라우저 확장 manifest의 `key`, Web Push VAPID 공개 키)과 자리표시자 2건(16진수 알파벳 등)이 `generic-api-key`로 보고됐다. 심어 둔 시험 저장소에서도 닮은 값 12개 가운데 manifest의 `key` 하나를 비밀값으로 보고했다([기준선](EVALUATION-RESULTS.md#모델-없이-잰-도구-분석의-기준선2026-12-13)).

- 결정:
  - gitleaks 설정(`Config`)은 바꾸지 않는다. 같은 설정이 HEAD 검사, 읽음 확인, PR의 merge base 검사를 정하고 그 결과가 모델 입력에서 뺄 파일을 정하기 때문이다.
  - 어댑터가 gitleaks 뒤에서 `generic-api-key`의 한 줄 탐지를 판정한다. 판정하는 값은 gitleaks가 보고한 열 범위의 마지막 값 토큰, 곧 일치한 값 자체다(gitleaks 8.30.1이 첫 줄 뒤의 열을 하나 크게 보고하므로 범위를 앞으로 한 바이트 넓힌다). 값은 프로세스 안에서만 읽고 기록하지 않는다. 공개용으로 보는 값은 셋이다.
    - 이름이 `manifest.json`이고 최상위 `manifest_version`이 숫자인 파일의 최상위 `key` 줄의 값이다. 그 값을 base64로 풀면 DER 공개 키(`x509.ParsePKIXPublicKey`)이거나, RSA 공개 키(SubjectPublicKeyInfo)의 틀로 시작하는 값이다. 뒤의 것은 잘리거나 손으로 만든 키다.
    - 개인 키(PKCS#1·PKCS#8)는 버전 정수로 시작하므로 이 틀에 맞지 않는다.
    - base64url로 풀어 P-256 위의 압축하지 않은 점(65바이트, `0x04`, 곡선 위)인 값(Web Push의 VAPID 공개 키, 구독의 `p256dh`). 개인 키는 32바이트이고 무작위 바이트가 곡선 위의 점일 확률은 무시할 만하므로 모양만으로 공개 키다. 줄의 이름은 보지 않는다.
    - 연속한 바이트 값의 묶음으로 된 알파벳(base64·16진수 알파벳, `Trim` 집합)이다.
  - 열이 없는 보고, 두 줄 이상의 일치, 값을 자르는 범위, 다른 규칙은 판정하지 않는다. 한 줄에 공개용 값과 실제 비밀값이 같이 있으면 gitleaks가 따로 보고하는 각 일치를 따로 판정한다.
  - 판정은 모든 scan이 끝나고 작업이 실패하지 않았으며 읽음 확인([A117](DECISIONS.md))이 그 파일을 끝까지 읽었다고 보인 뒤에만 적용한다. 그 밖에는 관찰을 그대로 둔다.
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
- 자세한 동작: [분석기](ANALYZERS.md#gitleaks), [보안](SECURITY.md#자격증명)

**A160 — dependency-cruiser의 관리 순환 규칙은 정적 import로 닫히는 순환만 보고하고, 순환마다 경로를 한 번 적는다.** (기록 2026-12-14) REQ-007/012와 TC-1356~1357에 대해 다음을 확정한다.

- 이유: 기준선에서 위치가 있는 순환 결과 18건 가운데 13건은 지연 `import()` 하나(코드 분할 경계)로만 닫히는 순환이었다. 결과는 간선마다 하나였고 경로가 없었다([기준선](EVALUATION-RESULTS.md#모델-없이-잰-도구-분석의-기준선2026-12-13)).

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
- 자세한 동작: [분석기](ANALYZERS.md#jsts-모듈-의존-규칙)

**A162 — 저장소 ESLint 설정이 없는 모듈에서 CODEYE 관리 설정은 밑줄로 시작하는 이름을 일부러 쓰지 않는 이름으로 본다.** (기록 2026-12-15) REQ-007과 TC-1379에 대해 다음을 확정한다. 기준선에서 판정한 ESLint 쓰지 않는 변수 결과의 상당수가 `_`로 시작하는 인자와 변수였다. 이 관례는 그 이름을 쓰지 않는다는 표시다.

- 결정:
  - 모듈 디렉터리나 그 위에 저장소의 ESLint 설정이 없으면, 기준선 관리 설정이 `no-unused-vars`(JS 파일)와 `@typescript-eslint/no-unused-vars`(TS 파일)에 `varsIgnorePattern`·`argsIgnorePattern`·`caughtErrorsIgnorePattern` `^_`를 준다. 저장소 설정은 `eslint.config.*`, `.eslintrc*`, `package.json`의 `eslintConfig`다.
  - 권장 설정 뒤에 두고 등급은 권장과 같은 `error`다. core 규칙은 typescript-eslint가 TS 파일에서 끄므로 JS 파일에만 준다.
  - 설정 여부는 스냅샷 manifest의 파일 이름과 `package.json`의 `eslintConfig` 키로만 보고 실행하지 않는다. 분석기는 보고서만 읽는 [저장소 설정 기록](ANALYZERS.md#저장소-설정-기록)(`toolsettings`)을 읽지 않는다(TC-1247). 그 선택을 쓴 작업은 `selection`에 적는다.
  - 규칙 팩 `codeye-js-eslint`를 v3으로 올린다. 심각도 표는 v2와 v3을 함께 읽는다.
- 근거: TypeScript의 쓰지 않는 인자 검사와 typescript-eslint 문서의 권장 옵션이 같은 관례를 따른다. 저장소가 자기 ESLint 설정을 두었으면 무엇을 골랐는지 실행하지 않고는 알 수 없으므로 권장 선택을 그대로 둔다.
- 한계: 메시지에 "Allowed unused … must match /^_/u." 꼬리가 붙어, 이전 실행과 비교하면 같은 쓰지 않는 변수 진단의 문장이 달라진다. 모듈 안 하위 디렉터리에만 있는 ESLint 설정은 보지 않는다.
- 자세한 동작: [JS/TS 규칙 문맥과 억제](ANALYZERS.md#jsts-규칙-문맥과-억제)

**A163 — 타입 선언이 없는 모듈의 import(TS7016)는 의존성 공백이 아니라 한계이고(A141을 넓힌다), 저장소가 고정한 판 줄을 벗어난 tsc의 진단은 참고로 접는다.** (기록 2026-12-15) REQ-007/012/013과 TC-1380·TC-1381·TC-1383~TC-1386에 대해 다음을 확정한다.

- 이유: strict 설정의 TS 모듈에서 타입 선언을 싣지 않은 의존성 하나의 import가 TS7016을 내면, 그 진단이 공백 코드라 tsc와 type-aware ESLint가 `dependency_unavailable`로 끝나고 모듈의 모든 타입 진단을 보류했다.
- 결정:
  - TS7016은 공백도 관찰도 아닌 한계 `untyped_modules_as_any`다. 나머지 진단은 보고한다. 같은 실행에 없는 패키지(TS2307 등)가 있으면 전처럼 공백이다. 7016은 type-aware ESLint의 관리 규칙이 어댑터에 알리도록 `jsts.GapCodes`에 남고 어댑터가 공백 판단 전에 가른다([A141](DECISIONS.md)의 TS2882와 같은 자리).
  - `any`에서 이어지는 진단(tsc TS7006, type-aware ESLint `no-unsafe-*`)도 보고한다.
  - tsc 작업은 저장소가 고정한 TypeScript 판을 자료로 읽는다(`jsts.RepositoryTypeScript`: 모듈 디렉터리부터 위로 가장 가까운, `typescript`를 적은 `package.json`과 그 디렉터리의 lockfile). 지정자는 하나의 판 줄만 읽는다. 정확한 판·`=`·`~`는 major.minor, `^`와 minor 없는 판은 major다. `>=5`, `^5 || ^6`, `*`, `latest`처럼 검사한 판을 허용할 수 있는 범위, 태그와 별칭, 읽을 수 없거나 지나치게 긴 값은 판을 정하지 않아 아무것도 접지 않는다. 판 숫자는 네 자리까지, 지정자는 64자까지 읽는다.
  - 검사한 tsc가 그 판 줄을 벗어나면 작업은 한계 `compiler_version_differs`와 envelope 속성 `repository_typescript`를 남긴다. 보고서는 그 작업에 두 판을 적은 정적 분석 공백 한 줄을 두고, 그 줄이 있는 작업의 진단만 참고 `compiler_version_differs`("저장소와 다른 컴파일러 판")로 접는다. 접는 것과 그 줄은 같은 조건으로 정하고, 두 판이 모두 보이지 않으면 접지 않는다. 생성기 37부터다.
  - tsc의 타입 진단에만 적용한다. type-aware ESLint와 Rust 도구 모음은 접지 않는다.
  - 풀 리퀘스트 실행은 분석한 스냅샷(head)의 고정을 읽는다. 풀 리퀘스트가 고정을 바꾸면 접히는 결과도 바뀌고, 공백 줄이 그 판을 보인다.
- 근거:
  - TS7016은 import가 JavaScript 파일로 해석되었고 선언만 없다는 뜻이다. 설치되지 않은 패키지는 TS2307이다(실제 tsc 6.0.3으로 확인). 모듈이 있으므로 프로그램의 다른 타입은 완전하다.
  - 의존성을 받은 실행에서 TS7016이 남으면 저장소 자신의 tsc와 type-aware lint도 같은 tsconfig에서 같은 `any`를 본다. 그래서 `any`에서 이어지는 진단도 CODEYE 환경의 부산물이 아니다.
  - 프로젝트 둘에서 정적 분석 기본 목록에 남은 tsc 타입 진단 10건(TS2345·TS2769·TS2322)을 의존성을 받은 저장소에서 다시 확인했다. 저장소의 컴파일러(TypeScript 5.9.3과 5.8.3)는 0건, CODEYE가 쓴 6.0.3은 3건과 7건을 냈다.
  - 열 건 모두 판의 차이에서 온 진단이고 그 저장소의 관리자가 볼 수 없는 결과였다([평가 결과](EVALUATION-RESULTS.md#코드-정리를-접은-뒤2026-12-15)).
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
- 자세한 동작: [의존성 공백](ANALYZERS.md#의존성-공백)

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
  - **작업 등급.** cgo 실행은 저장소가 정한 프로그램을 실행하지 않으므로 `pack.Task.RepositoryCode` 선언과 관계없다. 작업은 계획대로 읽기 전용 분석기(`Slots`)다. 쓰는 곳은 task temp와 [Go 빌드 캐시](ANALYZERS.md#go-빌드-캐시)뿐이다. 허용 목록이 출력 위치를 바꾸는 플래그(`-o`, `-M*`, `-save-temps`)를 막는다. 소유자 프로젝트 실측에서 작업 사본 변경 제약은 없었다.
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
- 자세한 동작: [cgo를 켠 확인](ANALYZERS.md#cgo를-켠-확인), [보안](SECURITY.md)

**A180 — 저장소 안 파일을 가리키는 import를 찾지 못하면 그 파일들만 판단하지 않는다(A141·A163을 넓힌다).** (기록 2026-12-18) REQ-007/013과 TC-1506~TC-1512, TC-1515에 대해 다음을 확정한다.

- 이유:
  - 모델 없이 돌린 이 저장소의 실행에서 웹 모듈의 tsc는 오류가 하나(`TS2307`, `./generated/doctor-validator.js`)였다. 의존성은 모두 받았다.
  - 그런데 tsc와 type-aware ESLint가 `failed`(`dependency_unavailable`)로 끝나, ESLint가 파일 180개에 낸 결과까지 버렸다.
- 원인:
  - `generated/doctor-validator.js`는 저장소가 빌드 때 만드는 파일이고 git이 무시한다. 스냅샷에는 없다.
  - TS2307은 공백 코드다. 공백이 하나라도 있으면 tsc·type-aware 실행은 실패이고 진단을 모두 보류한다([A26](DECISIONS.md)). A141(자산 import)과 A163(TS7016)은 공백이 아닌 경우를 가려냈지만, 상대 경로의 import 하나가 프로그램 전체를 실패시키는 경우는 가려내지 않았다.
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
- 자세한 동작: [의존성 공백](ANALYZERS.md#의존성-공백)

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
  - 2.4.1로 잰 이름 규칙([mypy 같은 이름 모듈](ANALYZERS.md#mypy-같은-이름-모듈)): 기준 디렉터리는 모듈 디렉터리와 src 배치의 `src`이다. 식별자가 아닌 디렉터리에서 이름이 끊기고, `__init__`이 있는 디렉터리만 이름에 든다.
  - 그래서 `my-app/corpus.py`와 `other-tool/corpus.py`, `2024/main.py`와 `main.py`, `foo/x.py`와 `foo-stubs/x.pyi`, src 배치의 `src/pkg`와 루트의 `pkg`가 같은 이름이다.
  - 같은 규칙을 몰라 처리 파일 대조가 `scripts-dev/check.py`를 `scripts-dev.check`로 찾았고, mypy가 검사한 파일을 처리하지 않은 파일로 셌다.
- 결정:
  - 실행 전에 mypy의 `crawl_up`과 같은 규칙으로 파일마다 모듈 이름과 기준 디렉터리를 계산한다. 이름이 겹치지 않으면 한 번 실행하고 기록은 이전과 바이트까지 같다(기존 replay 관찰 문서 67개를 비교했다).
  - 겹치면 같은 기준 디렉터리의 파일을 한 단위로 묶는다. 단위를 이름이 겹치지 않는 첫 묶음에 넣고, 없으면 새 묶음을 연다. 묶음마다 같은 플래그·캐시·한도로 mypy를 한 번 실행한다. 묶음은 16개까지이고 넘는 단위는 검사하지 않고 기록한다. 실행은 작업의 제한시간 하나를 나눠 쓴다.
  - 같은 디렉터리를 함께 두는 것은 import 해석 때문이다. 한 실행 안에서 import는 그 실행에 준 같은 이름의 파일로 풀린다. n번째 같은 이름 파일을 n번째 묶음에 두는 방식은 묶음 수가 가장 적지만, `other-tool/run.py`가 `my-app/corpus.py`를 읽어 없는 속성 오류를 냈다(실측). 단위끼리 서로 다른 이름으로 겹치면 가장 적은 수보다 많은 묶음을 쓸 수 있다.
  - 나눠 실행한 작업에는 `mypy_same_name_modules_split_runs`를 남긴다. 다른 묶음에만 있는 이름의 import는 풀리지 않을 수 있고, 진단은 함께 실행한 파일에 달릴 수 있다. 검사하지 않은 파일은 `mypy_same_name_modules_not_type_checked`와 대상 속성 `same_name_files_not_type_checked`에 남기고 처리하지 않은 계획 파일로 센다.
  - 계산이 mypy와 달라 나눈 뒤에도 중복이 나오면, 측정한 레코드 모양일 때만 뒤 파일을 빼고 그 묶음을 다시 실행한다(작업마다 4번). 그 밖이면 이전처럼 `mypy_failed`다.
  - 한 실행의 제한시간 초과, 확정되지 않은 정리, 취소는 기존 규칙대로 작업을 끝내고 뒤의 실행은 시작하지 않는다. 처리 파일 대조도 같은 이름 계산을 쓴다.
  - 판 번호: 규칙 팩 `codeye-python-mypy@1`의 선택(인자)은 그대로여서 올리지 않는다. 관찰 문서의 모양도 그대로다. 실행이 늘고 제약 코드와 대상 속성이 더해질 뿐이어서 스키마도 그대로다. 어댑터 판은 스텁 옆 소스를 뺀 변경([TC-1319](TESTING.md))처럼 올리지 않는다.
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
- 자세한 동작: [타입 검사기 선택](ANALYZERS.md#타입-검사기-선택) · [JS/TS 모듈 의존 규칙](ANALYZERS.md#jsts-모듈-의존-규칙) · [분석기 목적](ANALYZERS.md#분석기-목적)

## 모델 연결과 호출

**A39 — API 키 하나로 모델 설정.** (기록 2026-11-19) REQ-026/030, NFR-006/008과 TC-182~184에 대해 다음을 확정한다.

- 정한 것:
  - 모델은 provider ID, API 키, 선택 endpoint로 이뤄진 공급자 하나로 부를 수 있다.
  - 키는 파일에서 호출마다 읽어 OpenCode 설정으로만 넘긴다.
  - OpenCode가 시험한 릴리스가 아니어도 실행하되 기록한다.
  - 모델 실패는 분석을 막지 않는다.
- 자세한 동작: [모델 설정](REVIEW.md#모델-설정) · [OpenCode 어댑터 계약](REVIEW.md#opencode-어댑터-계약) · [실패와 task 결과](REVIEW.md#실패와-task-결과)

**A120 — OpenCode 2.x는 주 버전으로 실행 인자만 나눠 부른다. 2.4.5는 실모델 실행 뒤 시험한 릴리스 목록에 넣었다.** (기록 2026-12-05, 2026-12-07 갱신) REQ-026/027, NFR-006/008/010과 TC-920~922, TC-924~926, TC-929~931에 대해 다음을 확정한다.

- 정한 것:
  - `--version` 답을 두 형식(`1.19.6`, `opencode v2.4.5`)으로 읽는다.
  - 실행 인자는 주 버전 하나로 나눈다. 2 이상은 `--standalone`과 cwd다. 1.x로는 모델의 대화를 열지 않는다.
  - 관리형 설치는 확인한 OpenCode 실행 파일의 사본을 상태 디렉터리에 두고 부른다.
- 자세한 동작: [OpenCode 2.x](REVIEW.md#opencode-2x) · [OpenCode 판 고정](OPERATIONS.md#opencode-판-고정)

**A125 — 설정 파일에 등록한 모델은 도구 호출을 확인한 패키지일 때 플랫폼의 도구를 받고, 도구 호출이 되지 않는 모델은 연결 확인이 알린다.** (기록 2026-12-08) REQ-026·027, NFR-007·010과 TC-990, TC-992, TC-994에 대해 다음을 확정한다.

- 정한 것:
  - 설정 파일에서 고른 모델은 패키지(`@ai-sdk/openai-compatible`·`@ai-sdk/openai`·`@ai-sdk/anthropic`)와 OpenCode 2.x 조건을 채우면 플랫폼의 도구를 받는다. 조건에 맞지 않으면 대화를 열지 않는다(`model_tools_not_verified`).
  - 설정 파일 모델의 연결 확인은 도구를 실제로 쓰게 해 본다.
- 자세한 동작: [설정 파일의 등록 모델](REVIEW.md#설정-파일의-등록-모델) · [운영](OPERATIONS.md)

**A134 — OpenCode 연결 화면이 서비스 계정에서 찾은 실행 파일·설정 파일·로그인을 보여 주고, 관리자는 고르기만 한다(`GET /admin/opencode/detected`).** (기록 2026-12-09) REQ-026, NFR-006과 TC-1100~TC-1109에 대해 다음을 확정한다. 연결에 필요한 세 값(실행 파일 경로, 설정 파일, 모델)을 관리자가 절대 경로로 외워 입력하던 것을, 서비스가 찾은 목록에서 고르게 한다. 설치를 쉽게 하려는 소유자의 요구다.

- 결정:
  - 찾는 곳은 고정이다. 서비스 계정 홈의 `.opencode/bin/opencode`(설치 프로그램의 위치)와 서비스 프로세스 PATH의 절대 경로 디렉터리다. 실행 파일 이름은 `opencode`, Windows는 `.exe`다.
  - 같은 파일은 한 번만 세고 최대 8개에서 멈춘다. 설치 위치와 PATH를 합쳐 앞의 64개 디렉터리만 살핀다. 재귀 탐색은 없다.
  - 목록 만들기와 판 읽기는 같은 10초 기한 안에 끝난다. 파일 시스템 호출 하나가 돌아오지 않으면 후보 없이 돌아오고, 기다리던 고루틴은 공유 상태에 닿지 않는다.
  - 판은 OpenCode 복사본을 만들 때의 판 읽기(`--version`, 빈 임시 홈과 XDG 디렉터리, 자동 갱신 끔, 제한시간, 끝난 뒤 프로세스 그룹 정리)로만 읽고, 후보를 함께 돌려 전체 10초에서 끊는다. 서비스 계정의 OpenCode 홈에 닿지 않는다. 읽은 판이 시험한 판이면 `tested`, 아니면 `untested`, 읽지 못하거나 읽기가 패닉하면 `unknown`이다(`tested`로 남지 않고 서비스는 계속 돈다).
  - 기본 설정 파일은 등록 모델 목록이 읽는 파일(`opencode.json`, 없으면 `.jsonc`)이고 모델은 같은 목록을 이름만 싣는다. 로그인은 서비스 계정의 OpenCode 데이터 디렉터리가 있는지만 본다.
  - 관리자 전용 GET이고 감사 기록을 남기지 않는다(저장·연결 확인과 달리 설정을 바꾸지도 모델을 부르지도 않는다). 한 번에 하나만 돌고 다른 요청은 409다. 웹이 OpenCode를 관리하지 않는 설치는 409이고 화면은 그때 찾기를 요청하지 않는다.
  - 화면은 찾은 항목마다 **사용** 하나로 해당 칸만 채운다. 저장은 관리자의 다른 동작이고 손으로 입력하는 길은 그대로다. 아무것도 찾지 못하면 한 줄과 안내 링크 하나를 보인다.
- 근거: 관리자에게 가장 어려운 일은 서비스 머신에서 OpenCode가 어디에 있는지 찾는 것이었다. 서비스가 같은 계정으로 이미 아는 위치이므로 서비스가 알려 주는 편이 틀릴 일이 적다.
- 대안:
  - 후보를 사용자가 쓰기 전에 자동으로 적용하는 안: 여러 판이 있을 때 틀린 판을 조용히 고르고 설정 저장이 관리자의 동작이라는 규칙을 깬다.
  - 파일 시스템을 넓게 탐색하는 안: 오래 걸리고 서비스 계정이 읽을 수 있는 다른 사용자 자료를 훑게 된다.
  - 판을 읽지 않고 경로만 보이는 안: 지원하지 않는 판을 고르는 실수를 연결 확인까지 미룬다.
- 한계:
  - 서비스 관리자가 준 PATH가 짧으면 로그인 셸에서는 보이던 실행 파일이 목록에 없다. 그때는 경로를 직접 입력한다.
  - PATH에 있는 `opencode` 이름의 파일을 서비스 계정 권한으로 `--version` 인자만 주어 실행한다. 서비스가 평소 실행하는 것과 같은 후보이고 계정의 OpenCode 홈에는 닿지 않지만, PATH가 신뢰할 수 없는 디렉터리를 포함하면 그 파일이 실행된다. 이 실행은 버튼을 눌러서가 아니라 관리자가 연결 화면을 열 때 일어나므로, 서비스 PATH의 어느 디렉터리에든 `opencode`라는 이름의 파일이 있으면 그 순간 실행된다.
  - 로그인은 데이터 디렉터리가 있는지만 알 수 있어 유효한 로그인인지는 연결 확인으로만 안다.
  - 설정 파일이 서비스 계정 홈 밖에 있으면 경로를 싣지 않고(기존 목록과 같은 규칙) 사용 버튼도 없다. Windows와 macOS는 PATH와 `~/.opencode/bin`만 본다(Windows는 `.exe`).

**A136 — 공급자가 계속 실패하는 모델 호출은 OpenCode의 재시도 알림을 읽어 일찍 끝내고, 공급자가 답한 HTTP 상태와 오류 종류를 사유 옆에 남기며, 같은 실행의 뒤 호출은 그 결과로 바로 끝낸다.** (기록 2026-12-10) REQ-026, NFR-006과 TC-1130~TC-1137, TC-1139~TC-1148에 대해 다음을 확정한다.

- 이유:
  - 자체 서빙 모델의 앞단이 모든 요청에 HTTP 530으로 답하자, `codeye model probe`는 600초를 기다린 뒤 `model_timeout`만 말했고, 분석의 검토 호출(한 run에 99개)도 하나하나 제한시간을 다 썼다.
  - OpenCode 2.4.5는 첫 1초 안에 `retry` 이벤트로 상태 530, 오류 종류 `provider.internal`, 120초 뒤의 다음 시도 시각(`retryAfterMs: 120000`)을 표준 출력에 알렸다. CODEYE는 그 이벤트를 버렸고 표준 출력도 프로세스가 끝난 뒤에만 읽었다.
  - loopback 대역 서버에서 머리글 없는 530 `text/plain`은 2~12초 간격의 재시도 10번 뒤 약 80초에 상태 없는 `model_unavailable`로 끝났다. `Retry-After: 120`을 붙이면 같은 이벤트와 600초의 `model_timeout`이 나왔다.
- 결정:
  - executor에 실행 중 표준 출력을 보는 훅(`Spec.OnStdout`)을 더한다. 기록하는 출력·잘림·가림은 그대로다. 훅은 바이트를 남기지 않고 컨텍스트를 취소할 수만 있다. 그 취소는 다른 취소와 같은 프로세스 트리 정리를 거치고, 확인하지 못하면 `recovery_required`다.
  - 끝내는 규칙: 다음 알림에서 끝낸다.
    - 인증 실패(401·403·`provider.auth`)·없는 모델(404·`provider.no-route`)은 첫 알림.
    - 사용량 제한(429·`provider.rate-limit`·`provider.free-limit`)은 연속 세 번째 이상의 알림 가운데, 연속의 첫 알림에서 30초가 지난 알림.
    - 그 밖은 연속 두 번째 이상의 알림 가운데, 연속의 첫 알림에서 30초가 지난 알림.
    - 알린 다음 시도가 호출 기한 30초 전보다 늦으면 그 알림. 다음 시도는 `nextRetryAt`과 같은 이벤트의 시각의 차이고, 없으면 `error.retryAfterMs`나 위 수준의 `retryAfterMs`다.
  - 시간은 연속의 첫 알림과 지금 알림이 모두 OpenCode가 찍은 쓸 수 있는 시각(숫자이고 작업자 시계와 1분 안)을 가지면 그 시각으로, 아니면 작업자 시계로 잰다. 두 시계를 한 길이에 섞지 않는다.
  - 줄은 `type`부터 읽는다. `retry`가 아닌 줄은 다른 필드의 모양과 관계없이(읽을 수 없는 줄도) 횟수를 다시 센다. 알림의 다른 필드는 숫자나 숫자 문자열일 때만 읽고 아니면 없는 것으로 본다.
  - 사유는 기존 코드(`model_auth_failed`·`model_not_found`·`model_rate_limited`·`model_unavailable`)이고 새 사유 코드는 없다. 종류 없는 403·404도 마지막 오류 이벤트의 기존 분류와 같이 `model_auth_failed`·`model_not_found`로 끝내고 상태 403·404를 옆에 싣는다.
  - 상세는 HTTP 상태(100~599)와 OpenCode의 오류 종류(2.x `error.type`, 1.x `error.name`)뿐이다.
    - 종류는 CODEYE가 아는 목록에 있을 때만 그대로 싣고, 다른 종류는 고정값 `other`로 싣는다(상태는 그대로).
    - 아는 목록은 OpenCode 2.4.5 실행 파일에서 찾은 `provider.*` 오류 종류 이름과 1.x의 공급자 오류 이름 `APIError`·`ProviderAuthError`·`ProviderModelNotFoundError`·`ModelNotFoundError`다. 작업자, 기록 검증, 기록·보고서 schema, API와 화면이 같은 목록을 쓴다.
    - 응답 본문·문장·주소·호스트 이름·키는 남기지 않는다.
    - 같은 값(`provider_status`·`provider_error`)이 `codeye model probe`의 글과 `--json`, 확인 기록, 연결 화면 API(`GET /admin/opencode`)에 실린다.
    - 마지막 오류 이벤트로 끝난 호출도 같다. 알림 없이 시간이 다 된 호출은 `model_timeout`이고 상세가 없다.
  - 뒤 호출: 공급자 자체의 실패로 끝난 호출은 attempt scratch에 모델별 보류 파일을 남긴다. 보류가 걸린 동안 같은 attempt·같은 모델의 뒤 호출은 OpenCode를 띄우지 않고 같은 사유·상세와 `provider_failure_earlier`로 끝난다.
    - OpenCode가 인증 실패·없는 모델로 종류를 붙인 실패(`provider.auth`·`ProviderAuthError`·`provider.no-route`·`ProviderModelNotFoundError`·`ModelNotFoundError`)와 401은 attempt 끝까지 보류한다.
    - 요청마다 실패한 공급자는 바로 10분 보류한다. 재시도 알림이 연속 두 번 이상 온 뒤 끝난 호출이다. 알림으로 끝냈든 그 뒤의 마지막 오류로 끝났든 같다.
    - 요청 하나의 실패(종류 없는 403·404, 알림 하나 또는 알림 없이 끝난 사용량 제한·5xx)는 보류 없이 표시만 남긴다. 10분 안에 같은 attempt의 다른 호출이 같은 방식(사유·상태·종류가 같게)으로 실패하면 그때 10분 보류한다. 그 사이 수락된 답이 오면 표시를 지운다.
    - 이미 보낸 동시 호출은 각자 자기 알림으로 끝나고 서로 취소하지 않는다.
    - 요청 하나만 거절한 4xx, OpenCode 자신의 오류, 내용 거절은 보류를 남기지 않는다.
  - 막지 않는다: run을 시작하기 전의 확인을 더하지 않고, 도구 분석과 run의 나머지는 그대로 돌고, 하지 못한 단계는 이유와 할 일을 남긴다.
- 근거:
  - 보류의 범위는 실패가 뒤 호출에도 같으리라는 근거의 세기를 따른다. OpenCode가 붙인 인증·없는 모델 종류는 계정이나 모델 자체의 문제라 attempt 동안 바뀌지 않는다. 종류 없는 403·404는 앞단·프록시나 경로가 요청 하나를 거절한 것일 수도 있고, 요청 하나의 5xx는 순간 장애일 수 있어 두 번째로 같은 실패를 볼 때까지 뒤 호출을 막지 않는다. 종류 없는 403·404의 사유를 `model_unavailable`로 바꾸지 않은 것은, 마지막 오류 이벤트로 끝난 호출이 이미 그렇게 분류되고 있어 같은 응답이 경로에 따라 다른 사유가 되지 않게 하려는 것이다. 상태 403·404가 함께 실리므로 종류 없는 응답이었음을 읽을 수 있다.
  - 오류 종류를 아는 목록으로 묶은 것은 앞단이나 프록시가 쓴 임의의 문자열이 기록·보고서·화면에 글로 들어가지 않게 하려는 것이다. 모르는 종류라도 공급자가 답했다는 사실과 상태는 남는다.
  - 다른 머신의 OpenCode 시계가 틀어져도 30초 규칙이 몇 초 만에 끝내거나 끝없이 기다리지 않게 1분을 넘는 차이는 작업자 시계로 잰다. 다음 시도까지의 시간은 같은 이벤트 안의 두 시각의 차이라 시계 차이와 관계없다.
  - 사유 코드를 늘리면 schema·API·보고서 문구·화면이 모두 바뀐다. 공급자가 무엇을 답했는지는 상태 숫자와 종류로 충분히 말해지고, 기존 사유는 그대로 맞다.
  - 알림 수만 세면 재시도 간격에 따라 기다리는 시간이 2초에서 2분까지 달라진다. 2.4.5의 간격은 머리글이 없으면 2~12초, `Retry-After: 120`이면 120초다.
  - 두 번째 알림과 30초를 함께 요구해, 몇 번 실패한 뒤 답하는 공급자는 OpenCode의 재시도에 맡긴다. 대역 서버에서 530 세 번 뒤 정상 답은 바꾸기 전과 같이 약 17초에 성공했다.
  - 계속 실패하면 30초 남짓(대역 서버 37초, 바꾸기 전 80초)에, 120초를 기다리라는 알림이면 두 번째 알림인 약 2분(바꾸기 전 600초)에 끝낸다.
  - 사용량 제한은 기다리면 풀리는 경우가 많아 한 번 더 기다리고 `Retry-After`를 따른다. 기한 안에 다음 시도가 오지 못하면 기다릴 이유가 없다.
  - 보류를 attempt scratch의 파일로 두어 프로세스 전역 상태가 없고 노드가 여럿이어도 바꿀 것이 없다. 사용 불가의 보류에 끝을 둔 것은 짧은 장애 하나가 긴 run의 모델 작업을 모두 지우지 않게 하려는 것이다.
- 대안:
  - 첫 알림에서 끝내는 안: 측정한 순간 장애도 실패가 된다.
  - 시간 없이 연속 두 번째 알림에서 끝내는 안(처음 구현): 머리글 없는 530에서 2초 만에 끝나 OpenCode가 견디던 짧은 장애(530 세 번 뒤 답)를 실패로 만들고 10분 보류까지 건다.
  - 기다림이 길면(예: 60초 넘게) 첫 알림에서 끝내는 안: `Retry-After: 120`의 순간 장애를 실패로 만든다. 기한과 견주는 규칙이 같은 효과를 기한이 짧은 호출에만 준다.
  - 새 사유 코드(`model_provider_failing` 등): 위 근거로 하지 않았다.
  - 종류 없는 403·404와 요청 하나의 5xx도 첫 실패에서 보류하는 안(처음 구현): 프록시가 요청 하나를 거절하거나 순간 장애가 한 번 나도 attempt 끝까지(403·404) 또는 10분 동안 그 모델의 호출을 모두 잃는다.
  - 종류 없는 403·404를 `model_unavailable`과 상태로 남기는 안: 위 근거로 하지 않았다.
  - 오류 종류를 형식(영문자로 시작하는 64자 이하)만 보고 싣는 안(처음 구현): 형식에 맞는 임의의 문자열이 그대로 실린다.
  - 실행 전 모델 확인을 필수로 해 run을 막는 안: 제품 방향(허용적인 기본값과 한계 기록)에 맞지 않는다.
  - 뒤 호출을 실행 전체에서 영구히 막는 안과 이미 보낸 동시 호출을 함께 취소하는 안: 앞의 것은 짧은 장애에 모델 작업을 모두 잃고, 뒤의 것은 각자 몇 초 안에 끝나므로 얻는 것이 없다.
- 한계:
  - 숫자(두 번째·세 번째 알림, 30초, 10분)는 측정 하나(530, `Retry-After` 유무)와 2.4.5의 재시도 간격에서 정했다. 30초 넘게 이어진 장애 뒤에 답할 공급자도 실패로 끝나고 10분 보류가 그 뒤 호출에 걸린다. 그 사이 공급자가 돌아와도 보류가 끝날 때까지 그 모델의 호출은 보내지 않는다.
  - 실행 중에 키를 바꾸어도 인증 실패의 보류는 그 attempt 끝까지 간다. 새 run(새 attempt)은 다시 부른다.
  - 1 MiB보다 긴 알림 줄은 진행으로 세므로 그 호출은 제한시간까지 기다릴 수 있다.
  - 두 번째 실패의 표시는 보류 파일 하나라, 동시에 끝난 두 호출이 서로의 표시를 덮어 두 번째 실패를 놓칠 수 있다. 그때는 세 번째 실패에서 보류된다. 다른 상태나 종류의 실패는 표시를 새로 시작한다.
  - 보류 파일은 링크를 따라가지 않고 일반 파일만 4 KiB까지 읽으며, FIFO·링크·큰 파일은 보류 없음으로 읽는다. 작업자와 같은 계정으로 도는 코드가 보류 파일을 위조할 수 있지만, 그런 코드는 지금도 호출 기록 자체를 고칠 수 있으므로 더 나빠지는 것은 없다.
  - 아는 오류 종류 목록은 OpenCode 2.4.5 실행 파일의 문자열에서 `provider.`로 시작하는 오류 종류 이름을 골라 만든 것이다(`provider.list`·`provider.get`처럼 API 이름으로 보이는 것은 뺐다). 다른 판이 새 종류를 쓰면 목록을 고칠 때까지 `other`로 실린다.
  - 실제 OpenCode 2.4.5와 loopback 대역 서버로 잰 시험은 TC-1142다.
- 자세한 동작: [공급자가 계속 실패할 때](REVIEW.md#공급자가-계속-실패할-때) · [실패와 task 결과](REVIEW.md#실패와-task-결과) · [OpenCode 연결 API](API.md)

**A182 — 한 대화에 메시지를 여러 번 보내는 호출은 OpenCode 2.x의 세션 이어 보내기로 하고, 관리 호출의 세션 저장소는 세션 디렉터리에 둔다. OpenCode 2.6.3을 시험한 판에 넣는다.** (기록 2026-12-18) REQ-026/027과 TC-1525~TC-1531에 대해 다음을 확정한다.

- 결정:
  - 세션 호출(`opencode.Config.OpenSession`, `Session.Send`, `Session.Close`)을 둔다. 메시지마다 OpenCode 프로세스 하나이고, 첫 메시지 출력의 `sessionID`를 다음 메시지가 `run --session`으로 잇는다. 메시지는 적힌 그대로 표준 입력으로 보내고 답은 `stop`으로 끝난 마지막 단계의 글이다.
  - OpenCode 2.x에서만 보낸다(1.x는 `session_opencode_unsupported`). 판이 바뀌면 세션이 끝난다.
  - 관리 호출의 실행별 홈은 프로세스가 끝날 때 지워지므로 세션 저장소를 세션 디렉터리의 `data`에 둔다(`executor.Spec.OpenCodeDataHome` → `XDG_DATA_HOME`). 공유 로그인(store, home)은 다른 모든 호출처럼 그 로그인의 저장소에 둔다.
  - 정리가 확인되지 않은 메시지 뒤, 그리고 모델을 실행했는데 세션 이름을 얻지 못한 첫 메시지 뒤에는 세션을 끝낸다. 새 세션으로 이어 보내면 앞 메시지의 맥락이 없는 대화가 조용히 시작되기 때문이다. 제한시간에 끊긴 메시지 뒤에는 이어 보낼 수 있다.
  - 세션 메시지의 제한시간은 메시지마다 2시간까지다.
  - 도구는 메시지마다 정하고, 공급자의 도구 호출 확인을 요구한다.
  - OpenCode 2.6.3을 시험한 판에 넣는다. 근거는 이 판과 가짜 upstream으로 통과한 어댑터 시험이다.
- 내장 도구: 2.6.3에서 도구를 끄는 것은 관리 설정의 최상위 `tools: {"*": false}`다. 제품의 호출에서 내장 도구는 모델에 광고되지 않고 불러도 실행되지 않는다(TC-1530).
- 자세한 동작: [세션 호출](REVIEW.md#세션-호출)

**A190 — 세션 호출의 한 단계에 5분 제한을 두고, 단계를 끝내지 못하는 모델은 attempt 끝까지 보류하고, 세션 답 앞의 생각 글을 뗀다.** (기록 2026-12-19) REQ-010, REQ-026/027, NFR-007과 TC-1584~TC-1586, TC-1592에 대해 다음을 확정한다.

- 결정:
  - 단계 제한: 세션 호출은 실행하는 동안 이벤트 줄을 지켜본다. 완성된 이벤트 줄이 5분(`SessionStepLimit`) 동안 없으면(시작부터 첫 이벤트까지 포함) 제한시간과 같은 프로세스 트리 정지와 정리 확인으로 끊는다.
    - 사유는 `model_step_timeout`이고 공급자 실패가 아니다(상태·종류 없음, 공급자 보류 없음).
    - 세션 ID와 끝낸 단계의 토큰은 `model_timeout`처럼 남고, 정리가 확인되면 세션은 다음 메시지를 받을 수 있다.
  - 보류: 단계를 하나도 끝내지 못하고 단계 제한에 끊긴 세션 호출은 표시 하나다. 한 attempt에서 사이에 단계를 끝낸 세션 호출 없이 표시가 넷(`stepStrikes`)이 되면 그 모델을 attempt 끝까지 보류한다.
    - 그 뒤 세션 호출은 프로세스 없이(`not_started`) 바로 `model_step_timeout`으로 끝난다.
    - 표시는 끊김마다 attempt scratch의 파일 하나여서 함께 도는 작업이 동시에 써도 잃지 않는다. 단계를 끝낸 호출은 표시를 지우고 보류는 지우지 않는다.
  - 답의 생각 글: 세션 답은 마지막 단계의 글에서 맨 앞의 생각 글 한 덩어리를 떼고 남은 글의 앞 공백을 지운 것이다.
    - 생각 글은 공백 뒤 `[THINK]` … `[/THINK]` 또는 `<think>` … `</think>`이고, 적힌 대소문자 그대로, 첫 닫는 태그까지다.
    - 닫는 태그가 없으면 답이 빈다. 태그로 시작하지 않는 글과 중간의 태그는 그대로다.
  - 빈 답: 세션 답 글이 비어 끝나면(`model_answer_empty`, 생각 글뿐인 답 포함) 실패한 메시지가 아니라 끝맺지 않은 답으로 읽는다.
- 운영자 설정은 두지 않는다. 5분과 네 번은 코드 상수이고 시험에서만 바꾼다.

**A195 — 작업이 한도로 직접 끝낸 프로세스는 그 작업이 결과에 적으면 성공의 근거로 받는다.** (기록 2026-12-19) REQ-010/022/026, NFR-008과 TC-1605~TC-1609에 대해 다음을 확정한다.

- 결정:
  - 세션 호출은 자기가 한도로 끝낸 모델 프로세스(또는 버전 확인 프로세스)의 식별자를 답에 싣는다(`opencode.Reply.Stopped`).
    - 조건은 정리가 `confirmed`이고, 상태가 `timed_out`(프로세스 타이머)이거나 `cancelled`이며, 그 호출 context의 원인이 호출 자신의 기한·단계 제한·도구 호출 예산·공급자 감시인 것이다.
    - attempt 취소처럼 호출자의 context가 끝낸 프로세스는 싣지 않는다.
  - 단계의 작업은 모든 메시지의 식별자를 모아 결과가 성공일 때만 작업 결과에 적는다(`analysis.TaskResult.StoppedAtLimit`). 실패·취소·복구 필요인 작업은 아무것도 적지 않는다.
  - 워커의 검사(`executionsSupportSuccess`)는 실행마다 규칙을 그대로 적용한다.
    - 다만 적힌 식별자(PID와 시작 시각이 모두 같음)의 실행이 `cancelled`나 `timed_out`이고, 정리가 `confirmed`이고, stdout이 잘리거나 불완전하지 않으면 받는다(`analysis.LimitStopped`).
    - 적히지 않은 프로세스, 다른 방식으로 끝난 프로세스(신호로 스스로 죽음, 시작 실패, 거부), 정리가 불확실한 프로세스, 잘린 stdout은 성공을 막는다.
  - 결과 manifest의 실행에 선택 필드 `stopped_at_limit`(`true`만 쓴다)을 둔다. 워커가 같은 규칙으로 받은 실행에만 붙는다. manifest 검증은 성공한 작업에 `exited`가 아닌 실행이 있으면 이 표시를 요구하고, 이 표시는 `cancelled`·`timed_out`이고 정리가 `confirmed`이며 stdout이 잘리지 않은 실행에만 허용한다. 보고서 생성기는 같은 검증으로 manifest를 읽는다.
  - 호환: `stopped_at_limit`을 모르는 controller는 그 manifest를 거절한다. 그래서 controller가 작업에 표지 `limit_stops: true`를 실을 때만(에이전트가 그대로 넘긴다) 워커가 `StoppedAtLimit`을 따른다. 표지가 없으면 워커는 그것을 지우고 그 작업을 `handler_error`로 끝내며 표시도 쓰지 않는다. 표지는 분석 환경 digest의 작업 필드에 든다.

**A196 — 출력 상한에서 멈춘 세션 메시지는 자기 사유로 끝난다.** (기록 2026-12-19) REQ-010, REQ-022, REQ-026/027, NFR-007과 TC-1611~TC-1613, TC-1616, TC-1618~TC-1619에 대해 다음을 확정한다.

- 결정:
  - 공급자가 출력 상한에서 멈춘 단계가 있는 세션 메시지는 `model_step_output_cap`(`opencode.ReasonStepOutputCap`)으로 끝난다. 공급자 실패가 아니고 보류도 없다.
    - 예외는 하나다. 상한에서 멈춘 단계가 모두 비었고(도구 호출이 없고, 글이 없거나 닫힌 맨 앞 생각 글 한 덩어리와 공백뿐) 메시지의 마지막 단계가 보통으로 끝난 메시지다. 그 메시지는 상한 단계가 없을 때와 같은 결과와 글을 갖는다. 글은 마지막 빈 상한 단계 뒤의 단계들 것만이다.
    - 생각 글을 여는 태그만 있고 닫는 태그가 없는 상한 단계는 빈 단계가 아니다. 이어 쓰기 글이 생각의 뒷부분일 수 있어 답으로 받지 않는다.
    - 답 글이 있었거나 도구를 부른 상한 단계가 있는 메시지, 마지막 단계가 상한 단계인 메시지, OpenCode의 `output-limit` 오류로 끝난 메시지는 `model_step_output_cap`이다.
    - 빈 상한 단계 뒤 공급자 오류 이벤트가 온 메시지는 그 공급자 실패다.
  - 상한에서 멈춘 호출은 단계 제한의 표시를 더하지도 지우지도 않는다. 빈 상한 단계 뒤 보통으로 끝나 답으로 받은 메시지는 표시를 지운다(A190).

**A197 — 플랫폼 도구가 아닌 도구 요청은 호출이 어떻게 끝났든 `policy_blocked`다.** (기록 2026-12-20) REQ-010, REQ-026, NFR-007과 TC-1630~TC-1635, TC-1638에 대해 다음을 확정한다.

- 결정:
  - 모델 호출의 출력은 프로세스가 어떻게 끝났든 같은 규칙으로 본다(`opencode.foreignRequest`). 받은 이벤트 줄을 순서대로 읽는다.
    - 플랫폼 도구(`codeye_*`, 도구를 연 호출만)가 아닌 도구 요청이나 권한 요청이 먼저 오면 호출은 `policy_blocked`다.
    - `error` 이벤트가 먼저 오면 그 분류(공급자 실패, 상한 멈춤 등)를 따른다. 공급자 장애 규칙은 호출의 HTTP 상태를 읽는다. 그래서 먼저 온 공급자 실패를 도구 요청이 가리지 않는다.
    - 읽을 수 없는 줄(끊겨 잘린 마지막 줄 등)은 건너뛴다. 잘린 줄 하나 때문에 한도 멈춤이 `model_output_invalid`가 되지 않는다.
  - 이 규칙은 시간 제한, 단계 제한, 도구 예산, 공급자 감시, 출력 상한 멈춤, 0이 아닌 종료 코드, 잘린 출력보다 앞선다.
    - 정리가 확인되지 않은 호출(`recovery_required`)과 attempt 취소(`cancelled`)는 자기 사유를 지킨다.
    - 0으로 끝났지만 도구 목록을 한 번도 받지 않은 호출도 출력에 그런 요청이 있으면 `policy_blocked`다. 요청이 없거나 오류 이벤트가 먼저면 `exploration_unavailable`이다.
  - 단계의 대화는 `policy_blocked`로 끝난 메시지를 다시 보내지 않고, 그 대화의 기록을 버린다.

**A81 — 모델의 추론 effort는 정하지 않으면 요청을 바꾸지 않는다.** (기록 2026-12-01) REQ-026·027, NFR-010과 TC-355·TC-356에 대해 다음을 확정한다.

- 정한 것: `agent.model.effort`를 둔다. 정하지 않으면 아무것도 보내지 않는다. 정한 값은 확인한 provider의 모델 `options`로만 보낸다.
- 자세한 동작: [모델 설정](REVIEW.md#모델-설정)

**A122 — OpenCode 설정 파일의 1.x·2.x 두 형식을 같은 내부 연결로 읽고, 연결 항목만 가져오며, 등록된 모델은 이름만 목록으로 보인다.** (기록 2026-12-07) REQ-026에 대해 다음을 확정한다.

- 정한 것: `provider`(1.x)와 `providers`(2.x)를 하나의 내부 연결(`ModelProvider`의 `NativeModel`)로 읽어 관리 설정을 한 경로(`managedOpenCodeEnv`)로 만든다.
  - 읽는 것은 패키지·주소·키·머리글·타임아웃·모델 ID·이름·`limit`·호환 설정뿐이다. 모델 목록은 이름만 보인다.
  - CODEYE 키 파일과 `auth.json`으로 부르는 길은 바뀌지 않는다.

- 근거:
  - `mcp`, `lsp`, 플러그인, 에이전트, 명령, 권한, `capabilities.tools`는 읽지 않는다. 읽지 않으므로 호출에 닿지 않고 OpenCode 내장 도구는 늘 끄고, 모델은 플랫폼의 도구만 받는다(A125, A201).
  - 실행 파일 형식이 받을 수 있는 호환 설정만 보낸다. 호환 설정은 `@ai-sdk/openai-compatible` 패키지에서만 받는다.
  - 모델 이름의 규칙은 `internal/modelid` 하나다. 관리형 프로필, 호출 기록 검증, 보고서 스키마의 `model` 길이(160)가 같은 말을 쓴다. 호출 기록이 거절할 이름은 설정할 때도 거절해야 한다.
  - 모델 목록은 이름만 싣는다(ID, 표시 이름, 공급자 표시 이름, 기본 여부). 표시 이름은 제어·서식(Cf)·줄 구분 문자를 버리고 128자까지다. 키·주소·머리글·파일 내용은 싣지 않는다.
  - 2.4.5는 provider ID가 `ollama`·`lmstudio`·`vllm`이면 선택한 provider 자신의 주소로 생존 확인 요청을 더 보낸다. 다른 세 ID에는 발견을 끄는 블록을 그대로 둔다.
- 한계:
  - 2.x 항목의 `canonical`, `body`, `tls`·전송 설정, 모델 `settings`는 옮기지 못해 그 항목은 고를 수 없다.
  - provider ID가 `openai`이면 2.4.5가 출력 상한을 지우므로 설정만으로 상한을 보낼 수 없다.
  - 지역 발견 provider ID의 시험은 선택한 provider의 기본 포트가 시험 환경에서 비어 있을 때만 그 포트를 지켜본다. 연결의 주체를 받은 뒤 `/proc`을 훑어 알아내므로 곧바로 열고 닫는 연결은 놓칠 수 있다.
- 자세한 동작:
  - [설정 파일의 등록 모델](REVIEW.md#설정-파일의-등록-모델): 두 형식의 대응표, 모델 이름 규칙과 오류 코드, 모델 목록, 출력 상한
  - [API](API.md)

**A129 — 서비스 계정의 OpenCode 로그인을 그대로 쓰는 방식(`agent.model.opencode_login`)을 둔다. 기본은 지금까지의 `managed`다.** (기록 2026-12-09) REQ-026에 대해 다음을 확정한다.

- 정한 것: OAuth·SSO·구독으로 OpenCode에 로그인한 계정이 키 파일을 따로 만들지 않고 분석을 돌릴 수 있게 두 모드를 더했다.
  - `store`: 서비스 계정의 OpenCode 데이터 디렉터리를 호출의 `XDG_DATA_HOME`으로 쓴다.
  - `home`: 계정의 홈을 호출의 `HOME`으로 쓴다.
  - CODEYE는 이 모드에서 키를 읽지 않고 호출 설정에 `apiKey`를 싣지 않는다. 도구 거부 설정과 요청 형식은 `managed`와 같다.
- 결정:
  - 모드는 `managed`·`store`·`home`이고 `store`만 `opencode_data_dir`을 받는다. 두 공유 모드는 CODEYE 키 파일과 함께 쓰지 못한다.
  - 공유 디렉터리는 서비스 계정 소유(POSIX)여야 하고 작업 공간·임시 디렉터리·보호 경로와 겹치면 호출 전에 거절한다. 공유 모드의 호출은 한계 `opencode_login_store`·`opencode_login_home`을 남기고 doctor는 `credential.state: opencode_login`으로 알린다.
  - 설정은 인스턴스 설정, 관리 화면·API, 노드 인자, 워커 hello, 연결 확인에 같은 값으로 흐른다.
- 근거: OpenCode 2.x는 로그인을 `opencode.db`에 두고 CODEYE는 이를 읽지 않아 OAuth 계정은 사용할 수 없었다. OpenCode가 직접 읽게 하면 CODEYE가 로그인 형식을 해석할 필요가 없다.
- 대안:
  - `opencode.db`를 CODEYE가 읽어 키를 꺼내는 안: OpenCode의 내부 형식에 묶이고 OAuth 토큰 갱신을 따로 구현해야 한다.
  - 기본을 공유 모드로 바꾸는 안: 격리가 약해지므로 운영자가 고를 때만 켠다.
- 한계:
  - 시험은 가짜 OpenCode와 임시 디렉터리로 한다.
  - 갱신 경합은 잠그지 않는다. 고정한 사본과 계정의 OpenCode가 데이터베이스 판이 다르면 실패할 수 있다.
  - CODEYE가 모르는 키는 출력에서 가리지 못한다. 확인한 판은 2.4.5이고, `home`은 기본이 아닌 XDG 위치를 따르지 않는다.
  - `home`은 OpenCode 2.x에서만 쓴다. 1.x는 `invalid_opencode_share`다.
    - 계정의 설정이 읽히므로 전용 deny 에이전트(`codeye-review`)로 호출한다(2.4.5로 확인).
    - 계정의 `~/.config/opencode/opencode.json`·`opencode.jsonc`(2.4.5가 읽는 파일)에 이름이 있는 MCP 서버를 `enabled: false`로 끈다. 대상은 `mcp.<이름>`·`mcp.servers.<이름>`·`servers`라는 이름의 서버다. 그 파일이 JSON으로 읽히지 않으면 호출을 거절한다.
    - 계정의 플러그인 디렉터리 플러그인의 실행과 플러그인·원격 설정이 더하는 서버는 막지 못한다.
    - `PATH`는 플러그인에 전달되지 않고 오프라인 보증이 약해진다. `{env:}` 참조는 빈 문자열이 된다.
  - `home`의 플랫폼 도구는 2.4.5에서 계정의 OpenAI 호환 공급자로 확인했다.
    - 공급자의 도구 호출이 검증된 경우에만 켠다. 설정의 검증된 패키지, 또는 항목 없는 `openai`·`anthropic`이다.
    - 그 밖의 공급자로는 단계의 대화를 열지 않는다(`model_tools_not_verified`).
  - 설정 파일이 있는 키 없는 모드는 파일의 `apiKey`만 읽지 않고 머리글은 `managed`처럼 읽어 보낸다. 게이트웨이가 머리글로 인증하는 경우가 있다.
  - 분석 소스 보호 목록(분석 대상 폴더가 될 수 없는 경로)은 모든 모드에서 OpenCode 인증 파일을 포함한다.
    - 공유 모드에서는 공유 디렉터리를 더한다. `store`는 데이터 홈의 `opencode`, `home`은 계정의 OpenCode 데이터·설정·상태·캐시·설치 디렉터리다.
    - 설정을 읽지 못하면 전부 보호한다. 아직 없는 경로는 가장 가까운 기존 상위 디렉터리를 풀어 비교한다.
    - 이는 호출의 실행기 보호 경로와 다른 목록이다.
- 자세한 동작: [OpenCode 로그인 방식](REVIEW.md#opencode-로그인-방식)

## 품질 평가

**A233 — 옛 AI 코드 검토를 재던 평가 도구와 사례를 지운다. 평가는 작은 앱의 분석과 도구 분석의 판정으로 한다.** (기록 2026-12-22) REQ-027, REQ-061, NFR-010과 TC-33, TC-1669, TC-1670에 대해 다음을 확정한다.

- 배경:
  - 이 도구와 사례는 함수 하나짜리 코드 쌍으로 AI 검토를 쟀다. 열세 단계의 빌드, 앱 실행, 부하 단계는 이것으로 재지 못한다(A204).
- 결정:
  - 평가 실행기와 채점기, 예산 relay, 합성 회귀 집합과 pull request 사례, 보류 집합, 프로젝트 규모 결함 집합을 지운다. 이것만 쓰던 검사와 시험도 지운다. 시험 번호는 [지운 시험](TESTING.md#지운-시험)에 남기고 다시 쓰지 않는다.
  - 지운 도구와 사례는 태그 `v0.2.10`의 소스에 있다. 잰 결과는 [평가 결과](EVALUATION-RESULTS.md)에 남고, 그 기록을 읽는 말은 [지난 평가의 용어](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION.md#지난-평가의-용어)에 있다.
  - 분석 지침의 변경은 A204대로 확인하고, 도구 분석의 결과는 [도구 분석의 판정](EVALUATION.md#도구-분석의-판정)대로 판정한다.
  - 유료 모델 호출의 원칙은 [평가 원칙](EVALUATION.md#평가-원칙)의 한 문단이다.
- 대안:
  - 사례를 새 분석의 평가에 쓰는 안: 실행할 앱과 견줄 문서가 없어 대부분의 단계가 할 일 없음이 된다.
- 비용: 유료 요청을 하나씩 막는 장치가 없어진다. 유료 모델로 잴 때는 지출을 막을 방법을 먼저 정한다.

## 보고서

**A55 — 실행 결과와 코드 검토를 같은 테스트 줄에서 연결한다.** REQ-009/010/011/012/013/014/027, TC-278, TC-279.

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
- 한계: 종합 첫머리의 문장 선택은 이후 A100이 저장 모델로 바꿨다. 이 결정의 방식은 수락된 검토 결과에서 핵심 문장을 고르고, 같은 동작의 코드 근거가 있으면 확인된 동작과 남은 조건을 함께 보이는 것이었다.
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
- 자세한 동작: [한계 코드](REPORT.md#한계-코드): 목록의 이름공간 `reasons`·`model_reasons`·`units`·`upstream`, 문구 규칙, 빠짐을 막는 시험

**A87 — 발견 카드의 판정·링크·수정 요청문은 기존 판정 API와 보고서 JSON만으로 웹에서 만든다. 수정 요청문은 A94가 서버로 옮겼다.** (기록 2026-12-02) REQ-029/036/038, NFR-005와 TC-435, TC-436에 대해 다음을 확정한다.

- 정한 것: 발견 카드의 판정과 링크는 새 API 없이 웹에서 처리한다. 쓰는 것은 기존 판정 API(`POST /projects/{id}/finding-reviews`), 비교 응답, 보고서 JSON이다. 수정 요청문은 A94가 서버의 builder로 옮겼다.

- 근거:
  - 판정 사유는 감사 기록이라 API가 필수로 받는다. 카드에서는 사유를 선택으로 두고, 비우면 고른 판정과 사유가 없다는 사실만 적은 고정 문장을 보낸다.
  - 판정 뒤 웹은 비교를 다시 읽을 뿐 보고서의 수·상태를 다시 계산하지 않는다. 카드는 게시 시점 판정과 현재 판정을 따로 적는다.
  - 링크는 run과 발견 ID(`#/projects/{id}/runs/{run}/findings/{발견 ID}`)이고 서버 경로를 늘리지 않는다. 화면이 그 run의 최신 리비전을 읽으므로 리비전은 넣지 않는다.
- 대안: API에서 사유를 선택으로 바꾼다. 이미 남은 감사 행의 뜻(사람이 쓴 이유)을 흐리고 비교·내보내기·검증을 함께 고쳐야 해서 택하지 않았다.
- 한계: 판정으로 발견이 다른 목록으로 옮겨 가는 배치는 현재 판정을 따르고, 보고서 집계는 게시 시점 값으로 남는다.
- 자세한 동작: [발견 카드의 동작](REPORT.md#발견-카드의-동작) · [발견 API](API.md#발견의-수정-요청문과-github-이슈)

**A93 — 원문 없는 인용.** (기록 2026-12-03) REQ-011/012/013, NFR-007과 TC-452, TC-453, TC-456에 대해 발췌 묶음은 보고서 발견이 보이는 인용부터 담고, 원문이 없는 인용은 이유를 보고서에 적는다. 모델 요청, 응답 검사, 검토 기록 형식은 바꾸지 않는다.

- 근거:
  - 인용이 많은 전체 조사·검증 기록에서 뒤쪽 후보의 인용이 창을 받지 못해, `supported` 발견의 근거가 원문 없이 위치만 보였다. 검토 기록은 설계대로 원문을 저장하지 않으므로 워커의 발췌 묶음 순서를 고쳤다. 발견 인용을 먼저 담되 뒤 종류에 바이트 바닥을 남기고 쓰지 않은 바닥은 넘긴다.
  - 판정은 검증 기록의 구조화된 값이고 원문이 보고서에 없다는 것은 표시의 한계다. 그래서 판정을 낮추거나 발견을 숨기는 대신 근거마다 이유와 보고서 한계로 드러낸다.
- 대안:
  - 검토 기록에 원문을 넣는다: 기록이 원문을 갖지 않는다는 노출 기록 규칙을 깨고 기록 크기 상한과 검사를 함께 바꿔야 해서 버렸다.
  - 바이트를 비율로 나눈다: 발견 인용이 적은 실행에서 바이트가 논다. 바닥과 이월을 택했다.
- 자세한 동작: [근거 발췌](REPORT.md#근거-발췌와-문서-대조)(담는 순서, 판과 관리 서버, 이유 코드) · [시험](TESTING.md)

**A94 — SARIF 내보내기와 발견의 GitHub 이슈.** (기록 2026-12-03) REQ-028/038/039, NFR-006과 TC-460~465에 대해 SARIF를 보고서 projection에서만 만드는 네 번째 내보내기 형식으로 두고, 수정 요청문과 이슈 본문은 서버의 builder 하나로 만들며, 발견의 GitHub 이슈는 플랫폼 계정으로 기본 코드 미포함, 발견 식별 하나에 하나만 만든다.

- 근거:
  - SARIF는 JSON·Markdown·HTML과 같은 권한·감사 행·코드 포함 projection을 쓴다. 보고서에 없는 값은 SARIF에도 없고 코드 미포함 SARIF에는 발췌·서술·식별 digest가 없다. 식별 digest는 열쇠 없는 digest라 짐작한 코드를 확인하는 데 쓸 수 있어서다.
  - 반증된 후보(`refuted`)는 지우지 않고 `kind: pass`로 둔다. 검토 결과로 남아야 하고 같은 식별의 다음 실행과 이어져야 해서다. 검증 전이거나 보류한 후보는 `kind: review`다. 경고 수를 늘리지 않으면서 후보를 숨기지도 않는다.
  - 실패·미지원·건너뛴 분석과 AI 검토는 `toolExecutionNotifications`와 `executionSuccessful: false`로 남기고 성공으로 바꾸지 않는다.
  - 수정 요청문(A87의 웹 함수)을 Go(`report.BuildFixRequest`)로 옮겨 복사하는 글과 이슈 본문이 같은 함수에서 나오게 했다. 이슈 본문은 서버가 만들어야 브라우저가 보낸 글이 GitHub로 나가지 않는다.
  - 이슈는 플랫폼 계정으로 만들고 사용자 토큰을 묻지 않는다. 이슈는 저장소를 볼 수 있는 모두에게 보이므로 기본 본문은 코드 미포함이고, 사용자가 미리 보기에서 "코드 발췌와 서술 포함"을 켜야 발췌와 서술이 실린다. CODEYE 프로젝트 이름은 어떤 이슈에도 넣지 않는다.
  - 중복을 막는 것은 `finding_issues`의 (프로젝트, fp2) 행이다. `Idempotency-Key`는 필수이지만 중복 방지는 행이 맡는다. 표지 검색은 색인이 늦은 검색 API 대신 이슈 목록으로 한다.
  - 저장 글은 분석한 저장소와 모델에서 오므로 GitHub에서 사람을 부르거나 다른 이슈·커밋을 참조하거나 링크·이미지·HTML·수식이 되면 안 된다. 멘션·이슈 참조·커밋 SHA·URL은 Markdown 해석 뒤의 글자에서 생겨 이스케이프로 막지 못하므로 보이지 않는 글자(U+2060)로 끊고, 나머지는 특수 문자를 모두 이스케이프한다. 복사하는 글에는 적용하지 않는다. 붙여 넣는 곳이 GitHub가 아닐 수 있고 원문을 바꾸면 코딩 도우미가 읽는 글이 달라져서다.
- 대안:
  - 카드를 열 때 수정 요청문을 미리 읽는다: 긴 보고서에서 요청이 많고 검색·열기가 서버에 묻지 않는다는 화면 규칙을 깨서 버렸다. 처음 복사하거나 미리 볼 때 읽는다.
  - 다른 선택(코드 포함 여부)으로 다시 보낸 이슈 요청을 409로 거절한다: 사용자가 앞선 선택을 기억해야 하고 다른 실행에서는 같은 요청을 다시 만들 수 없어 막힐 수 있다. 표지를 찾지 못했을 때만 행을 새 요청의 값으로 바꾼다.
  - 단어 경계에 기대 끊기, 고른 문자만 이스케이프하기: `_`·숫자가 단어 글자라 `x_https://`가 빠지고, 빠진 문자가 곧 우회 경로가 된다.
- 한계:
  - `kind`·`suppressions` 처리는 GitHub 문서에 없고, 위치 없는 결과는 보이지 않는다. CODEYE가 줄 내용 hash(`primaryLocationLineHash`)를 만들지 않으므로 업로드한 결과를 실행 사이에 잇는 일은 GitHub의 계산에 맡긴다.
  - 결과를 모르는 시도 뒤의 표지 검색은 최근 이슈 300개 안에서만 찾는다. 더 오래된 이슈는 찾지 못한다.
  - 이슈를 GitHub에서 지우거나 닫아도 연결은 남는다.
  - 적대적 입력 표는 GitHub의 Markdown 렌더링 API에서 안전하게 표시된다.
- 자세한 동작: [SARIF 내보내기](REPORT.md#sarif-내보내기) · [발견 카드의 동작](REPORT.md#발견-카드의-동작) · [발견에서 이슈 만들기](GITHUB.md#발견에서-이슈-만들기) · [API](API.md#발견의-수정-요청문과-github-이슈)

**A95 — 프로젝트 추세는 저장 테이블 없이 행과 불변 리비전에서 읽고, 게시 시점 수를 보이며, 일부 완료한 보고서도 비교해 양쪽이 모두 살펴본 항목만 세고 세지 않은 수를 함께 보인다.** (기록 2026-12-03) REQ-040, NFR-005/006과 TC-470~473에 대해 추세를 요청마다 행과 불변 리비전에서 계산하고, 게시 시점 판정으로 세며, 일부 완료한 보고서도 비교하되 양쪽이 모두 살펴본 항목만 세고 세지 않은 수를 함께 보인다.

- 근거:
  - 창(최근 run, 최신 리비전, 기본 기준)은 행만 읽는 한 문장이고 기본 기준은 비교와 같은 SQL 한 벌이다. 본문에서 얻는 값은 불변 리비전의 함수라 프로세스 안에 run·리비전을 열쇠로 보관하고 무효화하지 않는다.
  - 제한시간에 닿으면 계산한 점까지 돌려주고 나머지는 `not_computed_yet`(`partial: true`)로 둔다. 다음 요청이 보관한 값에서 이어 간다.
  - 조치 항목은 게시 시점 판정으로 센다(`summary.at_publication`). 지난 점이 오늘의 판정으로 바뀌면 추세가 스스로를 고쳐 쓴다. 현재 판정으로 센 값은 실행 화면의 비교에 있다.
  - 센 수는 비교의 수 그대로다: 해결은 `resolved_observed`만, 새로 생긴 것은 이유 없는 `new`만이고, `absent_unverified`와 `new_left_out`은 더하지 않고 따로 보인다.
  - 실제 보고서는 `partial`이 흔하다(정적 분석 작업 하나의 실패나 미지원 언어, 하지 않은 AI 검토). 이유 없는 항목만 세면 일부만 분석한 쪽의 공백이 새로 생긴 것이나 해결된 것으로 섞이지 않고, 사용을 막는 대신 한계를 함께 적는다.
  - 보고서 하나를 읽지 못하면 그 점만 `report_unreadable`, 그 run을 기준으로 둔 점은 `baseline_unreadable`이다. 많은 실행을 보이는 화면이라 한 보고서의 손상이 탭 전체를 막지 않게 한다. 실패는 그 요청 안에서만 기억해 고친 본문을 다음 요청이 다시 읽는다.
- 대안:
  - 게시 때 추세 행을 저장한다: 이미 게시된 리비전을 채울 migration·backfill이 필요하고, 비교가 파생 테이블을 두지 않는 이유(원천과 어긋날 위험)가 같다.
  - 제한시간에 닿으면 503으로 답한다: 큰 프로젝트의 첫 화면이 매번 같은 곳에서 끊긴다.
  - 둘 다 `completed`일 때만 센다: 더 보수적이지만 흔한 `partial` 실행의 추세가 비어 쓸모를 잃는다.
  - 읽지 못한 보고서에 비교 화면처럼 500 `REPORT_INVALID`로 답한다: 비교는 한 쌍만 보이므로 맞지만 추세에서는 손상된 보고서 하나가 고칠 때까지 탭을 비운다.
- 한계:
  - 기본 기준은 요청할 때 다시 고르므로, 먼저 요청한 실행이 나중에 게시되거나 기준 실행의 보고서가 정리되면 그 점의 기준과 새로 생긴 것·해결된 것이 바뀔 수 있다.
  - 보관한 값은 프로세스마다이고 재시작하면 비운다.
  - 추세는 run마다 독립된 두 리비전 비교이며 첫 발견 시각이나 연속 이력이 아니다.
- 자세한 동작:
  - [프로젝트 추세](REPORT.md#프로젝트-추세): 점·값의 원천, 비교하는 점과 하지 않는 점, 비용, 화면
  - [API](API.md#프로젝트-추세) · [시험](TESTING.md)

**A100 — 종합 첫머리는 생성기가 한 번 정해 저장하고 세 출력이 그리며, 생성기가 저장하는 문장은 합니다체로 쓰고, 접힌 발견의 이슈 번호는 비교 응답에서 읽는다.** (기록 2026-12-03) REQ-012, REQ-013, REQ-039와 TC-530~534에 대해 종합 첫머리를 생성기 29부터 `openingOf` 한 함수로 정해 `overview.opening`에 저장하고, 생성기가 저장하는 문장은 화면과 같은 합니다체로 쓰며, 접힌 발견 카드의 이슈 번호는 비교 응답(`findings[].issue`)에서 읽는다.

- 근거:
  - 첫머리를 Go 렌더러와 웹이 각자 같은 규칙으로 계산했을 때 규칙 하나를 고치면 두 곳을 같이 고쳐야 했고 실제로 어긋날 수 있었다. 저장 모델은 ID·비교 색인·코드·수만 담고 문장을 담지 않으므로 이름표를 고치거나 언어를 더해도 보고서를 다시 만들지 않는다.
  - 읽을 때는 모델의 구조만 확인하고 규칙으로 다시 정해 같은지 보는 확인은 생성기와 시험에서만 한다. 그래서 뒤의 릴리스가 이름표 목록이나 고르는 규칙을 바꿔도 저장 리비전의 첫머리가 계속 열린다. 읽을 때의 검증 범위는 이후 A107이 첫머리 밖의 모든 확인으로 넓혔다.
  - 생성기 28 이하 리비전은 모델이 있으면 거절하고 이전 규칙 그대로 그 자리에서 정한다. 그 리비전의 Markdown·HTML·코드 미포함 JSON은 바이트 단위로 이전과 같다.
  - 판정 뒤의 화면은 저장 목록에서 판정한 카드를 빼기만 한다. 순서를 바꾸거나 새 항목을 넣으면 화면이 저장한 모델과 다른 판단을 하게 된다.
  - 저장 문장(도구 진단 발견의 조건·영향·확인 방법, 기본 심각도 근거, 스냅샷 설명)은 생성기 버전을 올린 리비전부터 합니다체이고 이전 리비전은 저장된 문장 그대로 보인다. 이전 문장 목록(`legacyTemplates`, `severity.LegacyReasons`)을 지우면 이전 리비전의 코드 미포함 내보내기에서 그 문장이 생략으로 바뀌므로 고정 문구로 남긴다.
  - 이슈 번호를 카드마다 묻는 요청은 카드 수만큼 생기므로, 보고서 화면이 이미 읽는 비교 응답의 판정 오버레이에 번호와 주소를 싣는다. `finding_issues`를 한 번 읽을 뿐 GitHub를 호출하지 않는다.
- 대안:
  - 서버가 응답할 때 계산해 붙인다: JSON 내보내기는 저장 바이트와 digest를 그대로 내보내므로 화면에 전하려면 두 번째 응답이 필요하고 내보내기와 화면이 다른 원천을 읽게 된다.
  - 웹이 Go 규칙을 옮긴 코드를 계속 둔다: 시험으로 같음을 확인할 수 있지만 규칙이 두 벌로 남는다.
  - 읽을 때도 다시 정해 같은지 본다: 규칙이나 이름표 목록이 바뀌는 순간 이전 리비전이 보고서·비교·추세·PR 댓글·이슈 만들기에서 열리지 않는다.
  - 저장 문장을 평서형(~다)으로 맞춘다: 화면·내보내기의 이름표·안내가 합니다체이고 시험(`TestReaderTextIsPolite`)이 그것을 요구하므로 저장 문장만 다른 문체가 된다.
- 한계: 종합 결과 표의 영역별 사실과 도구 진단 접힘의 묶음은 Go와 웹이 따로 계산한다. GitHub에서 이슈를 닫거나 지워도 연결이 남는 것은 A94와 같다.
- 자세한 동작: [조치 항목 우선 배치](REPORT.md#조치-항목-우선-배치) · [문체](REPORT.md#문체) · [발견 카드의 동작](REPORT.md#발견-카드의-동작) · [API](API.md#get-runsidcomparison) · [시험](TESTING.md)

**A106 — 창을 받지 못한 발견 인용은 이유를 묶음에 적고, 자격증명 검사가 뺀 파일의 인용은 그 이유로 보이며, 인용 원문이 하나도 보이지 않는 `supported` 발견은 판정 옆에 그 사실을 적는다.** (기록 2026-12-04) REQ-011/012/013, NFR-007과 TC-590~595에 대해 A93을 다음과 같이 보탠다. 창을 받지 못한 발견 인용은 발췌 묶음 `0.5`의 `omitted`에 이유를 적고, 자격증명 검사의 URL 예외를 하나 두며, 원문이 하나도 보이지 않는 `supported` 발견에는 판정 옆에 표시를 붙인다. 판정·집계는 바꾸지 않는다.

- 근거:
  - 평가 측정에서 원문 없는 인용이 한 프로젝트의 파일 세 개에 몰렸고, 원인은 상한이 아니라 파일 전체 자격증명 검사(`sourceexcerpt.readLines`의 `safeText`, 모델 입력 검사보다 넓은 패턴)였다. 형식 문자열로 만든 접속 문자열(`scheme://%s:%s@`)처럼 자격증명이 아닌 줄도 걸린다. 세 파일의 바이트로 확인했고 걸린 것은 모두 형식 지정자나 중괄호 자리표시자였다.
  - 보고서 생성기는 원문을 다시 읽지 않아 창이 없는 까닭을 모르므로, 워커가 이유를 묶음(`0.5`의 `omitted`)에 적는다. 이유를 위한 8 KiB(창 약 4개 몫)는 창 상한을 384 KiB에서 376 KiB로 줄인다. 상한 때문에 빠진 창이 없었고, 빠진 인용마다 이유를 남기는 쪽이 낫다고 보았다.
  - 예외는 사용자 정보 URL 패턴에서 비밀번호 자리가 정확히 형식 지정자 하나이거나 빈 `{}`인 일치뿐이다. 실제 비밀번호가 `$`로 시작하거나 중괄호에 싸일 수 있어 `{name}`·`$NAME` 등은 예외에서 뺐다.
  - 이유 코드(`excerpt_credential_screen`, `excerpt_bundle_limit`)는 같은 입력에서 다른 보고서를 만드므로 생성기를 31로 올렸다. 검증은 두 코드를 생성기 31부터만 받고, 읽을 때는 코드만 확인한다(A100).
  - `supported`는 검증 기록의 구조화된 값이고 원문 부재는 표시의 한계다. 위치 있는 `code`·`document` 근거가 하나 이상이고 모두 원문이 없는 발견에만 "인용한 원문이 이 보고서에 없음"을 붙인다. 표시는 저장 근거에서 렌더러가 정하고, 생성기 30 이하 리비전에는 붙이지 않아 같은 바이트로 열린다.
  - 바뀐 곳은 워커가 모델 호출을 마친 뒤 만드는 발췌 묶음과 URL 예외, 묶음 검사, 보고서 생성·검증·렌더러, 웹뿐이다. 지시문·요청·검토 기록 형식·모델 입력 검사는 그대로다.
- 대안:
  - 걸린 줄만 뺀다: 값과 이름이 이웃한 줄에 있는 자격증명, 짝을 이루는 자격증명, 여러 줄 개인 키에서 한 줄을 놓치면 나머지가 보고서와 코드 포함 이슈 본문에 실린다. 줄 단위 검사는 하지 않기로 소유자가 정했다.
  - 상한을 늘린다: 원인이 상한이 아니었고 묶음 크기로 풀리지 않는다(384 KiB, 창 512개, 보고서 256 KiB 그대로).
  - 원문이 없으면 판정을 `inconclusive`로 낮춘다: 상태를 검증 기록이 아닌 표시 사정으로 바꾸게 된다.
  - 발견에 저장 필드를 더한다: 저장 근거만으로 정해지는 값이라 스키마를 늘릴 까닭이 없다.
- 한계:
  - 자격증명 모양의 글이 자리표시자 URL뿐인 파일은 이제 원문이 실린다. 그 파일에 어떤 패턴도 알아보지 못하는 다른 비밀이 있다면 이 검사가 처음부터 찾지 못하던 것이다.
  - 다른 패턴(`password` 대입 포함)에 걸린 파일은 계속 원문 없이 `excerpt_credential_screen`으로 남는다.
  - 판이 섞인 배포에서는 이유가 `excerpt_not_stored`로 남는다. 원문은 줄지 않는다.
  - 일부 인용에만 원문이 있는 발견에는 표시가 붙지 않는다.
- 자세한 동작:
  - [근거 발췌](REPORT.md#근거-발췌와-문서-대조): `0.5` 판, 이유 코드, URL 예외, 표시가 붙는 곳
  - [실행](EXECUTION.md) · [시험](TESTING.md)

**A107 — 저장 리비전은 읽을 때 구조만 확인하고, 규칙으로 정한 값과 정책 판단은 생성할 때만 확인하며, 운영자는 업그레이드 앞뒤로 `codeye report verify`로 모든 저장 리비전이 열리는지 확인한다.** (기록 2026-12-04) REQ-012/013, NFR-003/007과 TC-601~617에 대해 다음을 확정한다.

- 정한 것: A100의 "읽을 때는 모델의 구조만 확인한다"를 첫머리 밖의 모든 확인으로 넓힌다.
  - 읽을 때(`ValidateStored`)는 문서 모양, 닫힌 코드, 참조, 범위, 자기 목록을 세는 수만 확인한다.
  - 오늘의 규칙으로 다시 계산해 비교하는 확인과 내용 정책 판단은 생성할 때(`ValidateBuilt`)만 한다.

- 근거:
  - 읽을 때 저장 리비전을 오늘의 코드로 다시 계산하거나 오늘의 정책을 적용하면 뒤 릴리스가 규칙·패턴 하나를 고치는 순간 그 규칙이 닿는 리비전이 보고서·비교·추세·PR 댓글·이슈 만들기에서 열리지 않는다. 업그레이드한 뒤에야 알게 되고 사용자에게는 자료가 사라진 것과 같다.
  - 읽을 때 남기는 기준은 "이 함수의 규칙을 고치면 바뀌지 않은 저장 바이트의 판정이 달라지는가"다. 저장 바이트와 그 리비전을 쓴 생성기에 고정된 정의에만 달린 확인은 남기고, 이 릴리스의 규칙을 부르는 도우미의 답과 같은지 보는 확인(재계산)과 정책 판단은 생성할 때로 옮긴다. 옮긴 확인은 게시할 때 통과했고 저장 바이트는 digest CHECK와 수정 거부 트리거로 지켜지므로 잃는 것이 없다.
  - 내용 정책(비밀값 패턴, 도구 메모와 발췌의 자격증명 검사, 자격증명 파일 이름)은 생성할 때 집행하고 뒤에는 감사한다. `codeye report verify`가 열리는 리비전마다 오늘의 정책을 정보로 돌려 걸린 수와 코드를 알린다. 걸린 리비전을 지우는 길은 프로젝트 삭제뿐이고 볼 사람은 구성원 정리로 줄인다. 새 삭제 기능은 두지 않았다.
  - 업그레이드에서 읽을 때 남은 의존(이 패키지 밖의 규칙)을 잡는 수단이 `codeye report verify`이고 절차는 백업, 새 실행 파일로 확인, 업그레이드, 다시 확인이다.
- 대안:
  - 읽을 때도 다시 계산하고 규칙을 고칠 때마다 생성기 버전 가지를 더한다: 가지를 하나 빠뜨리면 그 전의 리비전이 열리지 않는다.
  - 이전 생성기의 코드로 다시 확인한다: 이전 생성기의 코드를 실행 파일에 남기지 않는다.
  - 읽을 때 오늘의 정책으로 그 리비전을 닫는다: 패턴을 넓힐 때마다 지난 보고서가 통째로 사라지고 도구 진단·판정 같은 다른 사실까지 잃는다.
  - 읽을 때 걸린 문장만 가린다: 읽기 결과가 규칙에 따라 바뀌어 출력 고정이 깨지고 정책 술어가 렌더러로 퍼진다. 코드 미포함 내보내기에는 처음부터 모델 문장·발췌·도구 원문이 없다.
  - 증거 경로 확인과 문서 공백 경로 모양을 생성할 때로 옮기고 읽을 때는 고정한 사본을 둔다: 증거 경로 확인은 경로를 쓰는 모든 곳의 안전 불변식(스냅샷 밖으로 나가지 않음)이라 읽을 때도 두는 것이 맞고, 두 함수 모두 넓어질 수는 있어도 좁아질 까닭이 없다. 대신 남은 의존 목록 전체를 소스 digest로 고정한다.
  - 확인을 `codeye doctor`에 넣는다: doctor는 몇 초 안에 끝나는 점검인데 모든 보고서를 그리는 일은 크기에 따라 오래 걸린다. 복원 전 검증에 넣으면 복원한 세트에만 쓰게 된다.
- 한계:
  - 본문 digest는 서명이 아니다. DB 소유자가 트리거를 끄고 본문과 digest를 함께 바꾸면 알 수 없고, 읽을 때 규칙을 다시 적용해도 막지 못한다.
  - 게시할 때의 패턴이 놓친 값이 든 리비전은 그 프로젝트 구성원에게 계속 보인다. `codeye report verify`가 알릴 뿐 리비전을 닫지 않는다.
  - 규칙을 바꾼 집합과 읽기·출력 경로의 호출 그래프 시험은 규칙 집합 필드, 인터페이스 타입 필드에 넣은 값, 오류가 아닌 인터페이스로 돌려준 값을 따라가지 못한다. 그래서 읽기·출력이 규칙에 기대지 않는다는 완전한 증명은 아니다.
  - 읽을 때 남은 의존(닫힌 코드 목록, 증거 경로 모양 등)은 생성기 버전 조건 없이 바꾸면 이전 리비전의 판정·표시를 바꾼다. 소스 digest 고정이 시험 실패로 알린다.
  - 이전 생성기가 쓴 리비전에는 저장 크기의 상한이 없어, `codeye report verify`는 리비전 하나마다 시간 상한을 둔다.
- 자세한 동작:
  - [생성할 때와 읽을 때의 검증](REPORT.md#생성할-때와-읽을-때의-검증): 읽을 때 남기는 확인, 저장 바이트 보호, 읽을 때 남은 의존
  - [저장 보고서 확인](OPERATIONS.md#저장-보고서-확인): 명령, 이유 코드, 내용 정책 감사, 종료 코드
  - [시험](TESTING.md): TC-601~617의 고정 리비전 출력 digest, 규칙을 바꾼 집합, 호출 그래프, 코드 미포함 projection

**A132 — 화면은 결과, 과정, 한계 순으로 놓고 설명 문단은 사용 안내로 옮긴다. 한계·실패·미실행·부분 표지는 접어도 건수와 함께 늘 보이고, 데스크톱에서는 창 너비를 쓰며 390px에서는 한 열이다.** (기록 2026-12-10) REQ-012/013/016, NFR-005와 TC-1070~TC-1088에 대해 웹 화면과 내보낸 HTML 보고서의 배치 규칙을 정한다.

- 범위: 프로젝트 목록·실행 화면·보고서 화면이 이 규칙을 따르고, 나머지 웹 화면과 내보낸 HTML 보고서도 이 규칙으로 고친다.
- 배경: 화면과 보고서에 안내문이 많아 결과를 찾기 어려웠다. 주 대상인 데스크톱 브라우저에서 내용이 창 가운데의 좁은 띠에 모여 있었다.

- 결정:
  - 내용은 세 등급으로 나눈다.
    - 화면에 남는 것: 결과(수, 상태, 발견·프로젝트 목록, 표), 지금 할 동작(입력란, 단추), 한계·실패·미실행·부분 표지, 입력 형식의 한 줄 요약(예: "서버 폴더의 절대 경로, Git 저장소, …/tree/브랜치, …/pull/번호").
    - 한 줄 접힘(`details`와 `summary`): 표지 뒤의 자세한 문장과 항목별 이유, 다음 실행을 낫게 하는 안내, 내보내기 설명 같은 보조 설명이다.
      - `summary` 한 줄에 무엇인지와 건수를 쓴다. 예: "이 서비스에서 지금 쓸 수 없는 것 · 쓸 수 없는 기능 1건", "분석 범위의 한계 3건"과 첫 문장, "더 나은 결과를 얻으려면 · 2건".
      - 이름이 필요한 접힘은 `aria-labelledby`로 `summary`를 가리킨다.
      - 마우스를 올려야 보이는 `title`도 접힘으로 친다. 그때도 핵심 낱말(예: 진행률의 "추정")은 화면에 남긴다.
    - 사용 안내 링크: 화면이 무엇인지, 어떻게 읽는지, 용어와 배지의 뜻처럼 쓸 때마다 다시 읽지 않는 문단이다. 화면에서 뺀 문단의 내용은 링크가 닿는 [GUIDE.md](GUIDE.md)의 절에 있어야 한다.
      - 주소는 `web/src/locales/ko.ts`의 `help`에 화면마다 `GUIDE.md#절` 하나로 둔다: `help.projects`·`help.run`·`help.report`. 이전 방식의 보고서 화면은 `help.earlierReport`다.
      - `web/src/helpLinks.test.ts`가 그 절이 있는지와 뺀 문단의 핵심 낱말이 그 절에 있는지 확인한다. 새 화면은 여기에 키와 시험 줄을 더한다.
      - 링크는 화면마다 하나만 보인다. 자리는 머리말 오른쪽(`.page-head` 안의 `.help-link`), 실행 화면의 갱신 방식 줄, 보고서 목차의 브랜드 줄(`.report-help`)이다. 목차가 탭 줄이 되는 좁은 보고서는 제목 부분의 `.report-help-narrow`다.
      - 나머지 화면의 키: 도구와 진단 파일 보기는 `help.tools`·`help.doctor`, 프로젝트 탭은 `help.runs`·`help.trend`·`help.members`·`help.audit`·`help.manage`, 관리 탭은 `help.adminUsers`·`help.adminService`·`help.adminRuntimes`·`help.adminOpenCode`·`help.adminProviders`·`help.adminAudit`, 계정의 Git 접근 토큰은 `help.account`다. `helpLinks.test.ts`는 `help`의 모든 키를 확인한다.
      - 주소가 바뀌는 탭(프로젝트 탭, `#/admin/<탭>`)은 각각 한 화면이다. 탭 안의 패널은 자기 제목과 링크를 한 줄(`<div class="page-head">`의 `h2`·`h3`과 `HelpLink`)에 둔다. 관리 화면은 머리말의 링크 하나가 열린 탭의 절을 가리킨다.
      - 분석 탭은 실행 화면의 링크를 쓰고 예약 패널에는 링크를 더하지 않는다. 화면 안에 따로 있던 안내 링크(OpenCode 연결의 찾지 못함 줄)는 화면의 링크로 합친다.
  - 모든 화면은 결과, 과정, 한계 순으로 놓는다. 결과는 보고서의 수(`ReportKeyFacts`), 먼저 확인할 항목과 전체 발견 목록, 프로젝트 목록의 행이다. 과정은 실행 상태 줄, 단계, 진행률, 실행 세부 정보다. 한계는 범위의 한계 문장, 분석 공백 목록, 쓸 수 없는 기능, 개선 안내다. 한계의 건수 한 줄은 결과 옆에 둘 수 있다(제목 옆 수의 "분석 공백", 개요 오른쪽 열 맨 위의 범위 한계 줄).
  - 한계·실패·미실행(제외·미지원·건너뜀)·부분 표지는 접거나 줄일 수 있지만 지우지 않는다.
    - 표지가 있던 곳에는 여전히 그려지고, 적어도 건수를 가진 한 줄이 아무것도 열지 않은 채 보인다.
    - 목록을 접으면 그 바깥에 성공하지 않은 항목의 이름과 상태를 남긴다. 실행 화면에서는 `StageDigest`와 `.stage-chip`이다.
    - 건수는 구조화 자료에서만 센다. 0건이면 줄을 그리지 않아도 되지만 0을 "모두 분석함"으로 바꿔 말하지 않는다.
    - 문장을 접으면 접힌 줄과 그 대상(표, 절)으로 가는 단추는 접힘 밖에 둔다.
  - 너비: `main`은 최대 1760px이고 양옆 여백은 `clamp(var(--s4), 2.6vw, 48px)`이다(`web/src/style.css`). 목록·표·카드는 그 너비를 쓴다.
    - 이어지는 문장은 읽기 좋은 길이를 지킨다. 전역은 `p { max-width: 80ch }`, 실행 문장 `.run-sentence`는 62rem이다.
    - 세 화면이 쓰는 공용 클래스와 구성 요소를 다시 쓰고 화면마다 새 배치 CSS를 더하지 않는다.
    - 머리말: `.page-head`(제목과 `.help-link` 한 줄, 남은 소개 문단은 그 아래 한 줄).
    - 탭·패널 제목 줄: 같은 `.page-head`. 안의 `h2`·`h3`은 여백이 없고 패널의 첫 줄이면 위 여백도 없다(`style.css`의 공용 규칙 두 줄). 링크는 `HelpLink`(`web/src/HelpLink.tsx`)로 그린다.
    - 목록 행: `ul.projects > li`(이름·소스 / 상태 / 동작의 3열 격자 `3fr 5fr 7.5rem`).
    - 카드 격자: `ol.stages`와 `li.stage.st-<상태>`(`repeat(auto-fill, minmax(21rem, 1fr))`, 실패·부분 카드는 사유를 펼친 채).
    - 두 열 띠: `.run`(1000px 이상에서 문장 왼쪽, 진행률과 단추 오른쪽), 끝난 실행의 한 줄 `.run-compact`.
    - 한계 줄과 접힘: `.limits-note`(경고 테두리의 `details`), `details.disclosure`, `details.improve`, `.stage-digest`·`.stage-chip`.
    - 보고서: 이 클래스는 `web/src/report.css`에 있다.
      - `.report-keyfacts`: `ReportKeyFacts`, `web/src/ReportLayout.tsx`.
      - `.report-overview-cols`와 `.report-overview-side`: 넓으면 `3fr 2fr` 두 열.
      - `.report-finding-index`: `ReportFindingIndex.tsx`. 넓으면 한 줄에 심각도·제목·위치·출처·검증 상태.
      - `.report-coverage-note`: `ReportCoverageNote`, `ReportActions.tsx`.
  - 보고서 클래스의 자리: 내보낸 HTML은 웹과 같은 클래스 이름과 구성(`.report-keyfacts`, `.report-overview-cols`와 `.report-overview-side`, `.report-finding-index`, `.report-coverage-note`)을 쓴다.
    - 두 곳에 거의 같은 규칙이 따로 있다. 웹은 `web/src/report.css`의 `.web-report` 아래, 내보낸 HTML은 `internal/report/reportui/export.css`의 `.review-theme.report-export` 아래다. 웹은 `export.css`를 읽지 않는다. 다른 값은 [내보낸 HTML의 배치](REPORT.md#내보낸-html의-배치)에 적었다.
    - 함께 쓰는 규칙은 `reportui`의 `:is(.web-report, .report-export)` 아래 하나로 합칠 수 있고, 그때도 웹에만 필요한 덮어쓰기는 `.web-report` 아래에 남긴다. `codeye-report` 컨테이너(`reportui/report.css`)는 이미 둘이 함께 쓴다.
  - 경계: 웹 앱은 창 너비로 나눈다.
    - 640px 이하(`@media (max-width: 640px)`)는 휴대폰 배치, 1000px 이상(`@media (min-width: 1000px)`)은 실행 화면의 두 열이다.
    - 보고서는 보고서 상자 너비(`@container codeye-report`)로 나눈다. 52rem 미만은 목차가 위쪽 탭 줄, 62rem 이상은 수가 제목 오른쪽, 66rem 이상은 개요 두 열과 발견 목록의 한 줄 행이다.
    - 이미 있는 경계(`style.css`의 760px, `web/src/report.css`의 480px, `reportui`의 31·32·36·57rem)는 그대로 두고, 새 경계를 더하지 않고 이 값들을 쓴다.
  - 목록 안의 토큰 입력란(`input[type='password']`)은 자기 열을 넘지 않는다(`max-width: 100%`). 390px 시험이 계정과 Git 공급자 화면에서 이 넘침을 찾았다.
  - 긴 양식: 공용 클래스 `.form-grid` 하나(`web/src/style.css`)를 쓴다.
    - 1000px 이상에서 `repeat(auto-fill, minmax(21rem, 1fr))` 격자가 된다. 칸(`.field`, 설정 패널의 한 부분인 `.form-cell`, `fieldset`)마다 이름표·입력·한 줄 도움말을 함께 둔다.
    - 그 밖의 자식(제출 단추, 보안·한계 줄, 삭제처럼 따로 선 부분)은 전체 폭을 쓴다. 입력과 선택 칸은 32rem을 넘지 않는다. 1000px 미만은 한 열이다.
    - 양식과 함께 읽는 상태(OpenCode의 찾은 목록과 연결 상태, 저장한 토큰의 상태)는 `.form-with-side`로 양식 옆에 둔다. 상태 열이 DOM에서 먼저이자 화면 왼쪽에 놓여 읽는 순서와 Tab 순서가 같다. 초점을 받는 칸에는 CSS `order`를 쓰지 않는다.
    - 도움말은 입력 형식 한 줄만 남기고 설명은 사용 안내 절로 옮긴다. 보안·한계 줄은 남긴다.
    - 쓰는 곳: 분석 시작의 고급 선택, OpenCode 연결, 언어 도구 경로, Git 공급자 추가, 사용자 추가, 비밀번호 변경(첫 비밀번호 포함), GitHub 권한, 구성원 추가, 프로젝트 등록, 프로젝트 설정, 예약.
  - 같은 클래스를 쓰는 다른 목록의 규칙이 안쪽 목록에 닿지 않게, 목록 행 규칙은 자식 선택자로 쓴다(`.report-finding-index > ul > li`). 발견 표의 열린 발견 안에서 발생 조건과 확인 방법이 낱말 하나씩 줄을 바꾸던 것을 1440px 화면에서 찾았다.
  - 휴대폰 너비(390px)는 한 열이고 수와 발견 목록이 먼저 온다(`.report-overview-cols`의 `order`). A144가 이 순서를 수, 먼저 확인할 항목, 발견 목록으로 바꿨다. 문서 가로 스크롤이 없어야 한다(`document.documentElement.scrollWidth <= clientWidth`). 긴 경로와 코드는 줄을 바꾸거나 자기 상자 안에서 스크롤한다. 요약은 짧아져도 되지만 표지 규칙은 같다.
  - 화면 문자열은 `web/src/locales/`에만 둔다. Go 렌더러와 함께 쓰는 문구(`internal/report/reportui/code_labels_ko.json`의 코드 문구, `reading_guide_ko.json`)는 배치 때문에 바꾸지 않는다. 화면을 줄이려고 문구를 줄일 때는 그 화면 전용 문자열만 바꾼다(예: 갱신 방식 "실시간 갱신", "끝남").
  - 내보낸 HTML 보고서도 같은 등급·순서·표지 규칙을 따른다. 다만 서비스 밖에서 혼자 열리는 파일이므로 사용 안내 링크로 옮길 문단(읽는 법)은 지우지 않고 접힌 한 줄로 남긴다.
    - 읽는 법은 표지 아래 "읽는 법 · 문단 N개" 닫힌 접힘이다. 절의 읽는 법 문단(정적 분석·구조·중복·비밀정보의 머리말, 지표의 뜻, 전체 보기 부록의 머리말)은 그 자리의 "이 절을 읽는 법 · 문단 N개" 닫힌 접힘이다. 접는 문단은 문구 키 목록으로 정하고(`render_export_layout.go`의 `guideLabelKeys`와 `measurement.meaning.*`), 단계 문장·한계·모델 해석 표시·공백 절 머리말은 접지 않는다.
    - 범위 한계 줄은 웹처럼 머리말·건수·첫 문장의 한 줄 접힘이지만 자리는 종합 첫머리(제목 옆 수와 먼저 확인할 항목 사이)다. 웹의 오른쪽 열 맨 위보다 먼저 읽히는 자리를 택했다.
    - 제목 옆 수, 두 열 종합, 전체 발견 목록과 그 행의 출처·검증 상태는 웹과 같다. 발견 목록의 행은 그 발견의 앵커가 파일 안에 있을 때만 링크다(요약 보기는 긴 목록을 묶어 앵커가 없는 발견이 있다).
    - 순서는 결과(수, 범위 한계 한 줄, 먼저 확인할 항목, 전체 발견 목록, 주요 분석 결과 표) 다음 분석 절, 분석 공백 절, 실행 기록 부록이다. 공백 절과 부록의 순서는 Markdown과 함께 쓰는 절 순서라 바꾸지 않았다.
    - 이 배치를 위해 Markdown·JSON·SARIF와 생성기 버전은 바꾸지 않는다. 고정 리비전의 HTML digest만 다시 고정했다.
- 근거:
  - 결과를 보러 온 사람이 매번 지나가야 하는 문단은 결과를 늦게 보이게 한다. 같은 설명은 한 곳(GUIDE.md)에 두면 화면과 문서가 어긋나지 않는다.
  - 실패·미지원·미실행을 성공으로 보이게 하지 않는다는 규칙 때문에 한계 표지는 접힘 안에 숨길 수 없다. 사용자가 열지 않으면 한계를 모른 채 결과를 믿는다.
  - 공용 클래스와 정해진 경계를 쓰면 여러 사람이 고친 화면이 같은 배치가 된다.
- 대안:
  - 안내문을 두고 글자만 줄이기: 결과를 찾는 시간이 그대로다.
  - 한계 표지까지 접기: 위의 규칙과 맞지 않는다.
  - 고정 폭(1360px)을 유지하기: 넓은 창의 많은 부분이 빈다.
  - 화면마다 배치 CSS: 화면마다 경계와 열 구성이 달라진다.
- 한계:
  - 배치 시험은 Chromium(Playwright)의 1920·1440·390px에서 한다. 키보드는 OpenCode 양식의 Tab 순서 하나를 시험한다(TC-1081).
  - 소유자가 승인한 것은 세 화면의 그림이다.
  - 사용 안내 링크는 저장소의 GUIDE.md를 연다. 인터넷이 없는 머신에서는 열리지 않는다.
  - 390px 가로 넘침 시험(TC-1073, TC-1081)은 예시 자료로 잰다. 실제 보고서의 더 긴 값이 넘침을 만들 수 있다.
  - 나머지 화면에서 바꾸지 않은 것:
    - 로그인·회원가입·서버 연결 실패 화면. 한 장의 입력 카드이고 뺄 안내 문단이 한두 줄이다.
    - 예약 패널의 한 줄 소개, 보고서의 비교 패널.
    - 중단 확인 패널과 중단 확인 요청. 되돌리기 어려운 동작의 확인이라 문장을 그대로 둔다.
  - 1440px와 390px에서 열어 보고 바꾸지 않은 것:
    - 보고서의 문서·비밀정보·AI 코드 검토 쪽. 결과가 먼저이고 남은 줄은 보안·출처·한계 표지다.
    - 발견 작업대, 보고서 검색, 종합 표, 용어집(이미 한 줄 접힘), 프로젝트 머리말.
    - 삭제 진행. 실패 사유 코드는 표지로 남긴다.
    - pull request 패널. 댓글 게시 실패와 변경 파일 우선 검토 줄은 표지다.
    - 불러오는 중과 불러오지 못함 상태. Go 의존성·코드의 강점·문서 대조는 각 쪽 안에서 보았다.
  - 비교 패널은 보고서 종합의 오른쪽 열에 있어 데스크톱에서도 좁다.
  - 내보낸 HTML(TC-1087, TC-1088)은 `examples/report.json`의 네 내보내기를 Chromium에서 390·1440px로 잰다. 인쇄는 `beforeprint` 뒤의 인쇄 매체 그림과 `page.pdf`의 그림으로 본다.
- 자세한 동작:
  - [프로젝트와 source root](GUIDE.md#프로젝트와-source-root) · [실행 화면 읽는 법](GUIDE.md#실행-화면-읽는-법) · [보고서 읽기](GUIDE.md#보고서-읽기)
  - [보고서 패널](REPORT.md#보고서-패널) · [내보낸 HTML의 배치](REPORT.md#내보낸-html의-배치) · [시험](TESTING.md): TC-1070~1088

**A143 — 생성기 36부터 모든 도구 결과와 AI 항목을 기본 목록과 참고로 나누고, 테스트·예제 코드는 경로 규칙 하나가 정하며, 저장소 설정은 자료로만 읽는다.** (기록 2026-12-14) REQ-007/012/013, NFR-006/007과 TC-1240~TC-1244·TC-1246·TC-1247·TC-1254·TC-1255·TC-1262·TC-1263에 대해 다음을 확정한다.

- 배경: 모델 없이 돌린 소유자 프로젝트 여섯 개의 기준선에서 정적 분석 진단은 만 오천여 건이었다. 독립 판정자가 표본 287건을 소스와 대조했다([평가 결과](EVALUATION-RESULTS.md)).
  - 대부분이 테스트·예제 코드의 진단, 저장소가 스스로 돌리지 않는 검사, 도구가 낮게 매긴 결과였다.
  - 첫 화면이 이 수를 그대로 보이면 관리자가 손볼 결과를 찾을 수 없다.
- 결정:
  - 생성기는 관찰과 발견마다 기본 목록인지, 참고면 이유 하나(`test_or_example_code`·`repository_turned_off`·`extra_check`·`tool_low_severity`·`deprecated_api`·`noisy_rule`·`less_complex`·`not_a_problem`·`merged_into_ai_item`·`unreviewed`)를 저장한다. 규칙 순서와 조건은 [기본 목록과 참고](REPORT.md#기본-목록과-참고)에 있다. 도구 발견은 자기 관찰의 등급을 따른다. 억제된 진단에는 등급이 없다.
  - 아무것도 지우지 않는다. 참고 결과는 관찰·발견·절의 자리를 그대로 가지고 화면과 내보내기에서 한 번 펼치면 보인다(A61의 "숨기지 않는다"를 따른다).
  - 테스트·예제 코드라는 까닭으로 참고에 가는 비밀정보 탐지는 두 종류의 규칙뿐이다.
    - 일반 규칙: `generic-*`, 엔트로피·키워드로 찾는 규칙.
    - 공급자가 없는 형식의 규칙: curl 명령의 비밀번호 `curl-auth-header`·`curl-auth-user`, 발급자와 무관한 JSON Web Token `jwt`·`jwt-base64`.
    - 공급자의 인증정보 형식을 찾는 규칙(코드 호스트 토큰, 클라우드·결제 키, 개인 키 등)의 탐지는 시험 경로에 있어도 실제 토큰일 수 있어 기본 목록에 남는다. 심어 둔 시험 저장소에서 `tests/`의 실제 공급자 토큰이 참고로 접혔다.
  - **테스트·예제 코드**의 경로 종류는 `record.ResultPathClass` 하나다. `record.PathClass`의 경로를 모두 포함하고 테스트 디렉터리·테스트 파일 이름·fixtures·testdata·생성 파일 이름을 더한다. `record.PathClass`는 바꾸지 않는다: 후보 검증 대상(A62), 기본 심각도의 경로 규칙, 출력 쪽 고정 사본(`secondaryPath`, A107)이 그대로라 이전 리비전과 검증 동작이 움직이지 않는다. 생성할 때 검증이 테스트·예제 코드의 진단이 그 등급인지 확인한다.
  - 복잡도는 제품 코드에서 가장 복잡한 함수 10개(`ComplexityDefaultTop`)만 기본 목록이다. 기준선에서 프로젝트마다 가장 복잡한 다섯 함수는 30개 중 24개가 나눌 가치가 있었고 기준을 막 넘은 18개는 하나도 그렇지 않았다. 10은 잰 다섯 위에 여유를 둔 값이다. 한쪽이 테스트 데이터인 중복은 테스트·예제 코드다.
  - 저장소 설정은 워커가 실행하지 않고 자료로 읽어 결과 manifest의 `tool_settings`에 싣는다(A25·A26). JS 설정과 pyright·mypy·golangci는 있는지만 본다. gitleaks 허용 목록은 경로만 쓰고 값 정규식은 쓰지 않는다. 이 기록은 **표시에만** 쓴다. 비밀값 선별, 모델 입력 보류, 비밀정보 탐지는 이 기록을 읽지 않는다(TC-1247). mypy를 계획할지도 이 기록이 정한다(A220). 기록이 없는 실행에서는 설정 규칙을 적용하지 않고 결과는 기본 목록에 남는다.
  - 결과 manifest는 엄격히 해석하므로 새 기록은 작업 표지(`tool_settings`)가 controller → 에이전트 → 워커로 전달될 때만 쓴다. 이전 워커가 표지 없는 작업을 받거나 새 워커가 이전 controller의 작업을 받아도 manifest가 거부되지 않는다. bandit 확신도(`raw_confidence`)도 같은 표지를 따른다.
  - **사용 중단 알림**(심각도 표의 `deprecated_api` 계열)은 참고 `deprecated_api`(사용 중단 API)다. 지금 동작은 맞고 버전을 올릴 때 볼 일이라 첫 목록에서 손볼 결과와 같은 무게가 아니다. 계열은 분석기 심각도 표 하나에서 읽으므로 규칙 목록을 따로 두지 않는다.
  - **bandit**은 errcheck·typed lint와 같은 원칙을 따른다.
    - 저장소가 bandit을 쓰지 않으면 위치가 없는 결과까지 모든 bandit 결과가 `extra_check`다. 쓰지 않는다는 것은 `.bandit`·`bandit.yaml`·pyproject `[tool.bandit]`이 없고 hook·CI 파일도 bandit을 부르지 않는 것이다.
    - 테스트·예제·fixture 경로의 bandit 설정은 시험 자료라 저장소의 실행을 설정하지 않는다. 위치가 없는 결과는 루트의 설정으로 판단한다.
    - 기준선에서 판정한 bandit 결과 45건 중 알 가치가 있는 것은 0건이었고 여섯 프로젝트 어느 것도 bandit을 쓰지 않았다. bandit이 `MEDIUM`·`MEDIUM`으로 낸 `B608`은 판정한 3건이 모두 틀렸고, 한 프로젝트의 기본 목록에 판정하지 않은 61건이 더 있었다.
    - 규칙을 하나씩 오탐 목록에 넣는 대신 저장소의 선택을 따른다.
    - 저장소가 bandit을 쓰면 결과마다 bandit의 확신도를 관찰에 남기고, 등급이나 확신도가 `LOW`이면 `tool_low_severity`다.
    - CODEYE가 정하는 심각도는 bandit 자신의 등급을 넘지 않는다(표의 `GradeCaps`). 판정한 기본 목록에서 bandit이 `MEDIUM`으로 낸 `B608`을 계열 등급 high로 올린 4건이 모두 틀렸다. 도구가 결과마다 매긴 등급보다 높게 볼 근거가 CODEYE에는 없다.
  - **오탐 목록**(`NoisyRules`)은 짧게 둔다. 규칙의 설계 때문에 기본 목록에서 틀린 결과가 맞은 결과보다 훨씬 많다고 잰 규칙만 넣고, 항목마다 이유와 측정을 [기본 목록과 참고](REPORT.md#기본-목록과-참고)에 적는다. 기본 목록을 다시 잴 때마다 목록을 다시 본다. 지금은 ESLint `no-control-regex` 하나다(판정 7건 모두 틀림. 제어 문자를 찾는 정규식은 대개 일부러 쓴다). ruff `B023`은 저장소가 flake8-bugbear를 켜지 않았으면 이미 `extra_check`·`repository_turned_off`라 넣지 않는다.
- 근거:
  - 규칙은 구조만 본다(경로, 분석기·규칙 ID, 도구 자신의 등급, 저장소가 그 규칙을 켰는지). 표본에 맞춰 규칙 하나하나를 고르지 않았다. 표본에 맞춘 규칙은 다음 저장소에서 틀린다.
  - 저장소가 끈 규칙과 저장소가 돌리지 않는 검사는 그 저장소의 관리자가 이미 내린 선택이다. CODEYE가 더 많은 검사를 돌리는 것은 좋지만 그 결과를 첫 화면에서 같은 무게로 세면 저장소의 선택과 다투게 된다.
  - 지시서의 경로 정의(테스트를 포함)를 용어 제안서의 "예제·외부·생성 파일"(테스트 제외)보다 앞에 둔다. 판정한 표본에서 테스트 파일의 정적 분석 진단은 손볼 가치가 거의 없었다.
  - 오탐 목록은 구조 규칙의 예외다. 넣는 기준을 "규칙의 설계 때문에 많이 틀린다는 측정"으로 좁히고 측정마다 다시 보므로, 한 저장소의 사정에 맞춘 목록으로 자라지 않는다. 명확한 근거가 없는 규칙(SQL 문자열 조립, 반복문 변수 캡처의 일부 등)은 넣지 않는다.
- 대안:
  - 규칙별 허용 목록: 표본에 맞추게 되고 다른 저장소에서 근거가 없다.
  - 틀림이 많은 규칙을 모두 오탐 목록에 넣는 안: 측정 표본이 작은 규칙까지 들어가 실제 결함을 접게 된다.
  - `record.PathClass`를 넓히는 안: 검증 대상과 기본 심각도가 함께 바뀌고 이전 리비전의 출력 고정이 깨진다.
  - ESLint 설정을 실행해 규칙을 읽는 안: 대상 저장소의 코드를 실행하게 된다.
- 한계:
  - 구조 규칙과 짧은 오탐 목록만으로는 정적 분석 기본 목록의 틀림을 10% 아래로, 알 가치를 50% 위로 올리지 못할 수 있다. 남는 결과의 다수는 틀리지는 않지만 손볼 가치가 작은 것이다. 측정값과 기준을 막는 규칙은 [평가 결과](EVALUATION-RESULTS.md)에 있다.
  - ruff의 `per-file-ignores`, ESLint 규칙 설정, gitleaks 값 조건은 읽지 않는다. 그 결과는 기본 목록에 남을 수 있다.
  - `#[cfg(test)]` 모듈처럼 제품 파일 안의 테스트 코드는 경로로 알 수 없다.
- 자세한 동작: [기본 목록과 참고](REPORT.md#기본-목록과-참고) · [저장소 설정 기록](ANALYZERS.md#저장소-설정-기록)

**A144 — 첫 화면은 영역별 기본 목록의 수를 한 번 세어 저장하고, 모든 출력이 그 수를 쓴다.** (기록 2026-12-14) REQ-012/013/015와 TC-1245·TC-1248~TC-1252·TC-1256~TC-1261에 대해 다음을 확정한다.

- 결정:
  - 생성기 36은 등급을 매긴 뒤 `summary.areas`(정적 분석·구조·중복·비밀정보·AI 코드 검토, 참고와 이유별·영역별 수, 분석 공백 수)를 한 번 센다. 웹 화면, 내보낸 HTML·Markdown, PR 결과 댓글이 이 수를 그대로 쓴다. 읽기 검증은 저장된 등급과 공백으로 다시 세어 같은지만 본다(A107의 "자기 목록을 세는 수").
  - **영역마다 수 하나.** 제목 옆 칸, 왼쪽 목록, 주요 분석 결과 표(영역마다 한 줄), 각 절의 첫 줄이 같은 기본 목록 수를 보인다. 참고 수는 절의 두 번째 수("기본 목록 N건 · 참고 M건")로만 나온다. 같은 영역을 다른 기준으로 센 수(작업 수, 원본 진단 수, 측정 수, 탐지 총수, 도구 진단 총수)는 첫 화면과 절 머리에 두지 않는다. 도구가 낸 원본 기록은 정적 분석 절의 접힌 줄 하나다.
  - **분석 공백 수 하나**(`gaps`): AI 검토가 실행되지 않은 실행에서 그 사실만 말하는 공백(AI 코드 검토 절의 공백, `model_not_performed`, `overlap_not_assessed`)을 뺀 수다. 그 사실은 AI 칸과 절이 한 번 말하고, 뺀 공백은 공백 절에 따로 접는다. PR 결과 댓글의 공백 목록도 같은 공백만 나열한다.
  - **실행하지 않은 AI 코드 검토**는 칸과 목록에서 0이 아니라 "—"이고, 절은 "실행 안 함" 한 줄이다. 0은 "검토해서 없었다"로 읽히기 때문이다.
  - **먼저 확인할 항목**은 모든 영역의 기본 목록에서 고른다.
    - 대상은 도구 결과와 확인된 AI 항목(재현됨·문제 의심)이다. 심각도 `info`는 뺀다. 심각도와 판단 순으로, 도구·규칙마다 하나, 10건까지다.
    - AI 검토에 대한 문장은 열기에 두지 않는다. 도구 진단 접기는 AI 검토가 진단을 분류한 실행에만 남는다. 분류와 이유를 보이는 자리다.
    - 목록이 있으면 결론은 "확인할 항목 없음"이 될 수 없다.
    - PR 줄 댓글은 목록의 AI 항목만 싣는다. 도구 결과는 이미 도구가 보고한 자리에 있다.
  - **같은 진단 묶기**: 발견 목록의 기본 목록에서 도구·규칙·메시지가 같은 도구 결과는 한 줄로 묶고 위치를 펼쳐 보인다. 목록 머리는 결과 수와 줄 수를 함께 적는다. 영역별 수와 품질 기준([평가 결과](EVALUATION-RESULTS.md))은 줄이 아니라 결과를 센다.
  - 좁은 화면(66rem 미만)의 한 열은 먼저 확인할 항목을 발견 목록보다 앞에 둔다. A132는 발견 목록을 먼저 두었지만, 먼저 확인할 항목이 모든 영역에서 고른 10건 이내의 목록이 된 뒤로는 그것이 휴대폰에서도 첫 할 일이다.
  - 정적 분석 규칙 표와 비밀정보 탐지 표는 기본 목록과 참고를 나눈다. 참고 탐지는 이유별로 접는다. 이것은 **표시**만 바꾼다. 모델 입력의 비밀값 선별과 보류는 등급을 읽지 않는다.
  - 참고는 한 줄로 접는다("참고 N", 펼치면 이유별 수). 발견 목록은 기본 목록만 펼치고 참고를 이유별로, 판정으로 숨긴 발견을 따로 접는다. AI 표시와 AI 판단 칩은 AI 항목에만 붙는다.
  - 이름 때문에 스냅샷에서 빠진 파일은 비밀정보 envelope의 `secret_named_files`(A159)로 보인다.
    - 탐지된 파일의 보고는 `secrets.withheld_detections`(규칙과 줄, 값 없음)이고 보통의 비밀정보 탐지처럼 기본 목록에 센다.
    - 검사하지 못한 파일만 `secrets.not_scanned_files`로 비밀정보 절의 한 줄(개수와 경로)이 된다. 목록이 없는 실행에서는 빠진 경로 전부가 검사 밖이다.
  - 먼저 확인할 항목에서 뺀 심각도 `info`의 수는 메모 `actions_info`로 적는다. 테스트·예제 코드의 항목은 참고라 들어가지 않는다. 정보 등급인지는 저장된 심각도로 정한다. 모델이 쓴 "영향 없음" 같은 서술은 보지 않는다(AGENTS: 상태·통계는 구조화 데이터에서).
- 근거: 같은 수를 출력마다 다시 세면 규칙이 바뀔 때 화면·내보내기·댓글이 서로 달라진다. 저장한 수는 그 리비전의 사실로 남는다. 한 영역이 자리마다 다른 수(예: 정적 분석 79·116/170·1,811·2,710)를 보이면 읽는 사람은 어느 것이 손볼 수인지 알 수 없다. AI 검토 없이 쓰는 사용자에게 열기의 AI 문장과 AI 때문의 공백은 손볼 것 없는 줄을 늘릴 뿐이다.
- 대안:
  - 첫 화면에 기본 목록 합계 하나만 두는 안은 영역별 품질이 다른 것을 가린다(정적 분석과 구조의 판정 결과가 크게 다르다).
  - 자리마다 다른 수를 두고 이름으로 구별하는 안: 이름을 읽고 비교해야 해서 쉬운 사용과 어긋난다.
  - 먼저 확인할 항목을 AI 항목만으로 두는 안: AI 검토 없이 쓰면 열기가 늘 비어 도구 결과가 보이지 않는다.
- 한계:
  - 발견 목록의 묶인 줄 수와 영역 수는 다르다(줄은 같은 진단을 합친 것이다). 머리가 둘을 함께 적는다.
  - 구조 영역의 의존 순환은 정적 분석 절의 의존 규칙 도구 결과로 나온다. 구조 수에 세지만 구조·중복 절에는 없다.
  - 생성기 35까지의 리비전은 저장한 수와 이전 배치로 읽는다. 화면 스타일만 달라져 고정한 HTML 출력 digest를 다시 잡았다.

**A145 — 보고서의 이름을 쉬운 말로 바꾼다.** (기록 2026-12-14) REQ-012, NFR-007과 TC-1253에 대해 다음을 확정한다.

- 정한 것:
  - AI 판단은 재현됨·문제 의심·판단 보류·문제 아님·미검토로 부른다.
  - 사람의 기록은 판정(오탐·위험 수용·수정함·다시 열기)이다.
  - 실행의 결론은 결론: 확인할 항목 있음·확인할 항목 없음·보류다.
  - 조치 항목은 먼저 확인할 항목, 원시 진단은 도구 진단, 인용한 근거는 근거 코드, 모델 후보는 AI 후보가 된다.
  - 읽는 법은 네 문장이다. 수정 요청문과 댓글의 단서 문장("모델의 확신은 측정한 정확도가 아닙니다" 등)은 뺐다.
- 근거: "판정"이 AI 열·사람 기록·품질 판정에 함께 쓰여 한 낱말이 세 개념을 가리켰다. "근거 있음"과 "조치"는 확정으로 읽혔다. "문제 의심"은 측정된 정확도에 맞는 겸손한 낱말이다. 모델의 확신을 정확도로 표현하지 않는다는 규칙은 숫자를 싣지 않는 것으로 지킨다.
- 범위: 화면 이름표(웹 locale, Go 이름표, 코드 문구 목록, 읽는 법)는 이전 리비전에도 바로 적용된다. 저장된 문장(발견의 고정 문장, 심각도 사유, 작업 제목)은 바꾸지 않았다. 바꾸려면 생성기 판을 올리고 코드 미포함 내보내기의 고정 문장 목록과 함께 다뤄야 한다.
- 한계: 용어 제안서의 나머지(절 리드, 빈 상태 문장, 이유 코드 꼬리표, 실행 화면 문장)는 A164가 다뤘다.

**A161 — 생성기 37부터 결함이 아니라 코드를 쓰는 방식에 관한 정적 분석 결과는 도구 자신의 분류로 참고 "코드 정리"(`tidy_up`)에 접는다.** (기록 2026-12-15) REQ-007/012/013, NFR-006과 TC-1376~TC-1378·TC-1382에 대해 다음을 확정한다.

- 배경: [A143](DECISIONS.md)의 기본 목록을 다시 쟀을 때 정적 분석 기본 목록의 틀림은 4.3%로 기준(10% 이하)을 채웠다. 알 가치가 있는 것은 15%로 기준(절반 이상)에 못 미쳤다([평가 결과](EVALUATION-RESULTS.md#기본-목록과-참고로-나눈-뒤)).
  - 남은 결과의 대부분은 옳지만 관리자가 손대지 않을 정리 항목이었다. 쓰지 않는 변수, 불필요한 이스케이프, `prefer-const`, 서식, 문서 링크 같은 것이다.
  - 오탐을 더 거르는 것으로는 이 비율이 오르지 않는다.
- 결정:
  - 정적 분석 결과의 등급에 마지막 규칙 하나를 더한다. 다른 참고 이유(테스트·예제 코드, 저장소가 끈 규칙, 추가 검사, 사용 중단 API, 오탐이 잦은 규칙, 도구 등급 낮음)가 맞지 않는 결과 가운데 코드 정리인 것은 참고 `tidy_up`이다. 화면 이름은 "코드 정리"다.
  - 코드 정리는 두 층으로 정한다. 도구마다 분류표는 [결함과 코드 정리](ANALYZERS.md#결함과-코드-정리)에 있다.
    - 첫째, 도구 자신이 규칙에 붙인 분류: ESLint 규칙의 `meta.type`이 `suggestion`·`layout`, Clippy lint 묶음 `style`·`complexity`·`pedantic`, rustc `nonstandard-style`, Staticcheck `S`·`ST`·`QF`, pycodestyle `E`·`W`(`E9` 실행 오류 제외), gofmt와 rustdoc 전체.
    - 둘째, 모든 도구의 쓰지 않는 지역 변수·인자·import: ESLint `no-unused-vars` 두 규칙, ruff `F401`·`F841`, rustc `unused_imports`·`unused_variables`·`unused_mut`, tsc `TS6133` 계열, pyright `reportUnusedImport`·`reportUnusedVariable`.
  - 쓰지 않는 **코드**는 기본 목록에 남는다: Staticcheck `U1000`, rustc `dead_code`, tsc `TS6138`, ESLint `no-unreachable`·`no-unused-private-class-members`. 덮어써 읽지 않는 값(Staticcheck `SA4006`, rustc `unused_assignments`, ESLint `no-useless-assignment`)도 남는다.
  - 도구의 분류를 따르고 CODEYE의 분석기 심각도 표는 이 구분을 바꾸지 않는다. 그래서 ESLint `no-empty`·`prefer-promise-reject-errors`·`no-case-declarations`, ruff `E711`·`E722`·`F842`, tsc `TS6199`, clippy `mut_mutex_lock`도 코드 정리다.
    - 예외는 보안 규칙 하나다. 심각도 표가 보안 계열(`injection`, `security_weakness`)로 둔 규칙과 보안 범주(`security`)의 도구 발견에 묶인 결과는 코드 정리가 아니다.
    - 다른 계열(예외 처리, 스타일 등)에는 예외가 없다. 표에 없는 규칙은 남는다.
  - 도구의 분류는 그 판에 고정한 표로 읽는다. ESLint는 관리 선택이 켜는 규칙 93개의 `meta.type`을 `@eslint/js` 10.0.1·`typescript-eslint` 8.73.0에서 읽은 표(`eslint.RuleTypes`)이고 실제 도구 시험이 설치된 규칙과 대조한다. Clippy는 clippy 0.1.99의 `clippy-driver -W help`가 보이는 묶음이다. 등급은 보고서 생성기가 정하므로 노드의 도구가 아니라 생성기의 표를 읽는다.
  - 생성기를 37로 올린다. 생성기 36까지의 리비전은 저장한 등급 그대로 읽고, `tidy_up`이 있는 생성기 36 리비전은 읽기 검증이 거부한다. 아무것도 지우지 않는다.
- 근거:
  - 규칙은 도구가 스스로 정한 분류와 구조 규칙(쓰지 않는 지역 이름)만 본다. 판정한 표본의 규칙을 하나씩 고르지 않았다. 그래서 판정이 사소함이었던 `no-useless-assignment`, `no-irregular-whitespace`, `SA4017`은 도구가 problem·버그로 분류해 기본 목록에 남는다.
  - 도구의 분류는 그 도구의 관리자가 규칙마다 정한 것이고 판이 바뀔 때 함께 바뀐다. 판을 고정한 표와 대조 시험이 그 변화를 드러낸다.
  - 심각도 표로 도구의 분류를 넘지 않는 것은 bandit의 등급을 CODEYE 표가 넘지 않는 것([A143](DECISIONS.md))과 같은 원칙이다. 표는 심각도를 위해 만든 것이고 규칙 ID와 접두사 패턴이 섞여 있어, 그것으로 예외를 만들면 도구가 정리로 분류한 규칙이 패턴 하나로 다시 남는다.
  - 보안 규칙만 예외로 둔다. 코드 정리는 위생이고, 보안 규칙은 도구가 무엇으로 부르든 위생이 아니다. ESLint는 `no-eval`·`no-implied-eval`·`no-new-func`·`no-script-url`을 `meta.type: suggestion`으로 분류하므로 예외가 없으면 eval 결과가 "코드 정리"로 접힌다.
- 대안:
  - CODEYE의 심각도 계열만으로 정하는 안: 계열 표는 심각도를 위해 만든 것이고 계열이 없는 규칙이 많다. 도구 자신의 분류가 더 넓고 판마다 검증된다.
  - 심각도 표가 중간 이상 계열에 둔 규칙을 모두 남기는 안: 처음 측정한 빌드가 이 예외를 두었지만 예외 처리·스타일 계열의 정리 결과까지 남기고, 접두사 패턴 때문에 쓰지 않는 이름(`F842`, `TS6199`)이 문서와 달리 남았다. 보안 계열만 남기는 좁은 예외로 바꿨다.
  - 규칙마다 판정한 표본으로 정하는 안: 표본에 맞추게 되고 다른 저장소에서 근거가 없다([A143](DECISIONS.md)과 같다).
  - 쓰지 않는 지역 이름을 기본 목록에 남기는 안: 기준선과 재측정에서 대부분 사소했다. 다만 ESLint는 쓰지 않는 함수 선언과 변수를 가르지 않아 숨은 죽은 코드도 함께 접힌다. 그 영향은 코드 정리 표본의 판정으로 잰다([평가 결과](EVALUATION-RESULTS.md)).
- 한계:
  - 도구의 분류는 결함 여부의 측정이 아니다. `suggestion`인 `@typescript-eslint/no-base-to-string`처럼 결함을 가리킬 수 있는 규칙도 접힌다.
  - 다른 판의 ESLint·Clippy가 새로 낸 규칙은 표에 없어 기본 목록에 남는다. 도구를 올리면 표를 다시 읽는다.
  - ruff의 pycodestyle 밖 스타일 linter(isort, pydocstyle 등)는 저장소가 켰을 때만 나오며 기본 목록에 남는다.
- 자세한 동작: [결함과 코드 정리](ANALYZERS.md#결함과-코드-정리) · [기본 목록과 참고](REPORT.md#기본-목록과-참고)

**A164 — 절 리드·빈 상태·이유 문구·실행 화면은 화면이 보이는 사실 하나를 짧게 말하고, 상태는 낱말 하나로 구별한다(A145를 잇는다).** (기록 2026-12-15) REQ-012, NFR-007과 TC-1396~1398에 대해 다음을 확정한다.

- 배경: 소유자는 CODEYE를 정적 분석·구조·중복·비밀정보·AI 코드 검토를 나란히 둔 일반 분석 플랫폼으로 보고, 문구는 짧은 일상어로, 부정형 이름과 덧붙인 단서 문장 없이 쓰라고 정했다.

- 이유 문구(코드 문구 목록): 괄호 꼬리표 130여 가지를 상태 낱말 하나로 모은다.
  - 낱말은 참고·실패·시간 초과·미지원·미실행·취소·정책 제외·설정 오류·미확인·미검토·일부만 검토·분석 공백이고, 그 밖에 원문 없음·찾지 못함·제외·보류가 있다.
  - "결함 아님"·"0건 통과 아님"·"AI 검토 성공으로 세지 않음"은 뺀다.
  - 80자를 넘던 문구는 한두 문장으로 줄였다. 운영자가 행동해야 하는 설정 키(`agent.model.timeout_seconds` 등)는 남겼다.
- 절 리드는 한 문장만 둔다("도구별 결과와 위치입니다.").
- 빈 상태: 도구 결과가 없다는 문장은 그 검사의 작업 상태로 고른다. 실행이 만들지 않은 깨끗한 결과를 말하지 않기 위해서다. 단서 문장을 덧붙이지 않는다.
  - 모든 작업이 끝났으면 그대로 쓴다("찾은 비밀정보가 없습니다.").
  - 일부만 끝났으면 검사한 범위로 한정한다("검사한 범위에서 찾은 비밀정보가 없습니다.").
  - 하나도 끝나지 않았으면 상태를 말한다. 진행 중·실패·취소·미지원·미실행 순으로 앞선 것 하나를 쓴다("검사 중입니다.", "검사하지 못했습니다.", "검사를 취소했습니다.", "이 검사는 지원하지 않습니다.", "검사하지 않았습니다.").
  - 끝난 작업은 성공했고 결과가 보고서에 들어온 작업이다. 성공했지만 결과가 들어오지 않은 작업은 실패로 센다. 작업이 없으면 미실행이다.
  - 적용하는 곳: 비밀정보 절, 정적 분석의 기본 목록과 발견 목록, 먼저 확인할 항목(모든 분석 작업과 요청된 AI 코드 검토), PR 댓글의 "변경 부분에서는 … 나오지 않았습니다", 이전 평면 배치의 발견·진단. AI 코드 검토 발견이 없다는 문장은 AI 검토 상태(일부만 받음·하지 못함·요청하지 않음)로 고른다. 구조·중복은 도구별 줄이 결과를 받은 도구에만 "기준에 해당하는 항목 없음"을 쓰므로 이미 이 규칙을 따른다.
  - 화면, 내보낸 Markdown·HTML, PR 댓글이 같은 규칙을 쓴다(`internal/report/check_coverage.go`, `web/src/checkCoverage.ts`). 저장된 작업 상태에서 고르는 표시 규칙이라 이전 리비전에도 적용된다.
- 낱말: "조치"는 먼저 확인할 항목, "부차 경로"는 테스트·예제 코드, "반증 검토"는 검증, 화면의 "모델에 보낸"은 "AI에 보낸"으로 바꾼다. 사람의 기록에만 쓰는 "판정"을 환경 결과 문장에서 뺐다. PR 댓글의 심각도 "치명"을 보고서와 같은 "매우 높음"으로 맞췄다.
- 실행 화면: 단계 상태는 계획 중·작업 없음·일부만 완료·단계 기록 없음, 목록은 "분석 기록 없음"·"시작 전"이다. 진행 문장은 지금 하는 일 하나만 말하고 내부 동작(분석 에이전트가 요청을 받기를 기다림, 가중치, 프로세스 확인 절차)은 세부 정보에만 둔다.
- 도구 화면의 "이 검사의 0건은 통과가 아닙니다."와 공백 링크의 "0건은 통과가 아님"을 뺀다. 상태 "✕ 없음"·"미지원"과 "분석 공백 보기"가 같은 사실을 말한다. 실패·미지원·미실행·건너뜀을 구별하라는 규칙은 부정형 문장 대신 상태 낱말이 지킨다.
- 상태 낱말은 작업 상태와 맞춘다. 저장소 코드 실행이 꺼졌거나 허용되지 않은 작업은 미지원, 할 일이 없어 건너뛴 AI 역할은 건너뜀이다. 두 맥락에서 상태가 다른 `dependency_unavailable`은 낱말을 붙이지 않는다. 이유 문구의 "분석 공백"은 분석 공백 절과 같은 뜻(그 범위를 분석하지 못했거나 일부만 분석함)이라 같은 낱말을 쓴다.
- 범위: 모두 표시 문구라 이전 리비전에도 바로 적용된다. 웹 locale과 Go 이름표의 같은 문구(분석 공백 이름 등)를 맞췄고, 이전 생성기 리비전의 고정 출력 digest를 다시 잡았다.
- 저장 문장: 생성기가 보고서에 저장하는 고정 문장도 같은 방식으로 줄인다. 생성기 37 리비전부터 적용한다. 생성기 37이 배포되기 전에 정한 것이라 생성기 판은 다시 올리지 않는다. 이전 리비전은 저장된 문장 그대로 보인다.
  - 도구 진단 발견: "도구가 보고한 진단입니다. 실제 영향은 검토하지 않았습니다(validation=unreviewed)."는 "도구가 보고한 진단입니다.", "도구 출력 스트림의 원시 진단입니다. 위치는 …로 지정합니다."는 "도구 출력에서 읽은 진단입니다."가 된다. 한계 두 문장은 "사람이나 AI가 검토하지 않았습니다.", "실행으로 재현하지 않았습니다."다. 검토 상태는 검증 상태 이름표(미검토)가 말한다.
  - 기본 심각도 근거는 어느 표로 정했는지만 말한다("'…'에 정한 등급입니다. 분석기 규칙 팩의 심각도 표로 정했습니다."). "구조화 데이터로만 정했고 이 위치의 영향은 검토하지 않았습니다. 도구가 표시한 원문 등급은 관찰에 그대로 남습니다." 같은 덧붙인 문장을 뺀다.
  - 로컬 경로 스냅샷 설명은 "로컬 경로를 복사해 고정한 스냅샷입니다. 복사하는 동안 파일이 바뀌지 않았는지 전후를 비교했습니다."다.
  - 생성기 29~36이 저장한 문장은 `earlierTemplates`와 `severity.EarlierReasons`에 남겨 그 리비전의 코드 미포함 내보내기가 그대로 보인다.
- 한계: 복구 확인 화면(recovery_required)과 운영자 확인 기록의 긴 설명, 프로젝트 설정 이름 "소스를 모델에 보냄", 계정·관리·프로젝트 설정 화면의 문구, 이전 평면 배치 보고서(`render.go`)의 고정 문구, 구조·중복 절 리드가 측정하지 않은 실행에도 보이는 점은 그대로 두었다.

**A165 — 생성기 36 이상 리비전은 실제로 보낸 모델 호출만 호출로 세고 보이며, 비밀정보 절은 소스를 모델에 보낸 실행에만 AI 입력을 말한다(A144·A164를 잇는다).** (기록 2026-12-16) REQ-012/015, NFR-007과 TC-1399~TC-1403에 대해 다음을 확정한다.

- 배경: 모델 없이 돌린 출시 후보 실행의 보고서가 "모델 호출 4회 / 상한 99회", 수백만 바이트의 요청 크기, "AI에 보내기 전에 검사했고 뺀 파일은 없습니다."를 보였다.
  - 호출 기록은 `model_not_configured` 결과에 모델과 요청 digest가 비어 있었다. 보내지 않은 요청이었다.
- 결정:
  - 요청 digest(`request_sha256`)가 있는 호출만 보낸 호출이다. AI 절의 호출 줄, 분석 종류별 상태 표의 모델 호출 수, 모듈별 검토 장부의 호출 수는 보낸 호출을 세고, 보낸 호출이 없으면 요청 크기를 보이지 않는다. 실행 기록은 보내지 않은 기록을 "보내지 않은 요청"으로 적는다.
  - 비밀정보 절의 AI 입력 문장은 AI 검토가 실행됐거나 보낸 호출이 있는 실행, 그리고 모델이 있는 검토를 탐지 실패가 막은 실행에만 보인다.
  - 표시 규칙이다. 저장된 `code_review.calls`·`request_bytes`, 장부의 `calls_used`·`request_bytes_sent`는 그대로이고 뜻(기록의 수와 합)도 같다. 생성기 판은 그대로다.
- 근거: 보내지 않은 요청을 호출로 세면 AI 없이 쓴 실행이 AI를 쓴 것처럼 읽힌다. 저장 값의 뜻을 바꾸면 이미 저장된 생성기 37 리비전의 읽기 검증과 문서의 정의가 함께 바뀌어야 한다. 화면은 저장된 호출 기록의 digest로 정확히 셀 수 있다.
- 대안: 생성기 37에서 저장 값을 보낸 호출만 세도록 바꾸는 안은 저장 값의 뜻을 바꾸고 이미 만든 리비전과 맞지 않는다.
- 한계:
  - 일부만 보낸 실행의 요청 크기 합계는 저장된 합(보내지 않은 기록의 크기 포함)을 그대로 보인다. 워커는 모델이 없을 때 호출을 모두 보내지 않으므로 이 경우는 공급자 실패 뒤의 기록뿐이고, 그 기록의 크기는 워커가 0으로 남긴다.
  - 워커는 모델이 없을 때도 호출 상한 칸을 쓴다. 장부의 `calls_used`와 상한 때문에 실행하지 못한 구간이다.
  - 생성기 35까지의 리비전은 이전 출력 그대로다.

**A166 — 공백 종류는 모두 한국어 이름을 갖고, toolchain 공백 줄은 두 Go 판을 적는다(생성기 38).** (기록 2026-12-17) REQ-007/012/013, NFR-007과 TC-1410~TC-1414에 대해 다음을 확정한다.

- 배경: 출시 직후 실행의 Markdown 공백 표가 `compiler_version_differs`를 이름 대신 코드로 보였다.
  - Go 모듈의 `go` 줄이 노드의 Go보다 높아 끝난 작업의 공백 줄은 무엇을 올려야 하는지 말하지 않았다.
- 결정:
  - 공백 코드의 한국어 이름은 Go 라벨(`gap.<코드>`)과 화면 `gapLabels`에 둔다. 빌더 소스에서 낼 수 있는 코드를 읽어 이름이 없으면 실패하는 시험을 둔다. 컴파일러 판 공백 줄은 이름 "저장소와 다른 컴파일러 판"과 사유 "저장소는 TypeScript 5.9, 검사는 6.0"을 쓴다. 저장 값은 그대로다.
  - `toolchain_unavailable`로 끝난 go vet·Staticcheck 작업이 남긴 go 명령 오류에서 요구 판과 실행 판을 읽어 공백 항목의 `toolchain`(`required`, `node`)에 싣는다. 이 필드는 생성기 38부터이고 검증이 이전 리비전과 판이 아닌 값을 거부한다. 사유 칸은 "모듈이 요구하는 Go는 1.27.5, 노드의 Go는 1.27.4입니다"다. 두 판을 읽지 못하면 이전 문장이다.
  - 노드가 보내는 문서는 바뀌지 않는다. go vet 문서(`DisallowUnknownFields`)는 새 필드를 거부하는 이전 컨트롤러가 있어 필드를 더하지 않고, 이미 `stderr_failures`·`tool_errors`에 기록된 오류 문장을 컨트롤러가 읽는다. `GOTOOLCHAIN=local`은 그대로이고 toolchain을 내려받지 않는다.
- 근거: 코드가 낱말 자리에 보이는 줄은 읽는 사람이 뜻을 알 수 없다. 두 판이 이미 기록에 있으니 새 노드 필드 없이 컨트롤러가 읽는 편이 이전 컨트롤러·노드 조합을 깨지 않는다.
- 대안: 노드가 envelope 속성에 판을 적는 안은 go vet 문서에 속성 칸이 없어 문서 형식을 바꿔야 하고 이전 컨트롤러가 거부한다.
- 한계:
  - 의존성 받기(`deps.go`)는 기록에 판을 남기지 않고 사유 코드만 남긴다. 그 기록의 한계 칸은 코드 형식이 판의 점을 허용하지 않아 이전 문장이다.
  - errcheck는 이 사유로 끝나지 않는다(`errcheck_packages_unavailable`). Rust toolchain 사유는 같은 오류 문장이 없어 이전 문장이다.

**A177 — 기본 목록은 저장소의 lint 설정이 실제로 켠 검사를 따른다. 설정 파일이 있다는 것만으로는 부족하다(A143을 좁힌다).** (기록 2026-12-18) REQ-007/012/013과 TC-1476~TC-1485에 대해 다음을 확정한다.

- 배경: 소유자 프로젝트 여섯 개의 정적 분석 기본 목록이 22건에서 253건으로 늘었다. 두 프로젝트가 그 사이 작은 lint 설정을 더했고, CODEYE는 "설정이 있다"를 "저장소가 이 검사를 돌린다"로 읽었다.
  - 한 프로젝트는 type-checked 규칙이 없는 ESLint 설정을 더해 type-aware ESLint 결과 40건이 기본 목록에 올랐다. 다른 프로젝트는 `tseslint.configs.recommended`(type-checked가 아님)로 12건이 올랐다.
  - 그 프로젝트는 `[tool.mypy]`에 `disable_error_code = ["var-annotated"]`를 두었는데 mypy 결과 169건이 기본 목록에 올랐다.
  - lint를 쓰기 시작한 프로젝트의 첫 화면이 더 나빠졌다.
- 사실: mypy 2.4.1, 같은 방식으로 받은 의존성, 같은 파일 목록으로 비교했다.
  - 저장소 설정으로 돌린 mypy는 오류 37건, CODEYE의 선택은 444건을 냈다. 저장소 쪽에만 있는 결과는 없었다.
  - 차이 407건은 저장소가 끈 `var-annotated` 116건, 저장소가 켠 `ignore_missing_imports`로 빠지는 import 오류 30건, CODEYE의 `--check-untyped-defs`로만 나온 261건이다. CODEYE는 import 오류를 결과가 아니라 공백으로 센다.
  - 기본 목록의 169건은 `var-annotated` 98, `--check-untyped-defs`로만 나온 것 64, 저장소 자신의 mypy도 내는 것 7이다.
- 결정:
  - **설정 기록의 옵션 판.** 워커는 설정 기록(`tool_settings`)에 판 `edition: 2`를 적고 다음을 더 읽는다. 여전히 실행하지 않고 자료로만 읽는다(A25·A26).
    - ESLint: 설정 글에서 주석을 뺀 뒤 type-checked 규칙의 표지를 찾는다. 타입 정보 없이는 type-checked 규칙이 돌지 않는다.
      - 표지는 parser의 타입 정보(`parserOptions.project`, `projectService`)와 type-checked preset의 이름이다.
      - preset 이름은 `recommendedTypeChecked`·`strictTypeChecked`·`stylisticTypeChecked`와 `…Only`, 이전 형식의 `plugin:@typescript-eslint/…-type-checked`·`recommended-requiring-type-checking`·`all`이다.
      - `disableTypeChecked`와 `recommended`는 표지가 아니다. 표지가 있으면 `options: ["type_checked"]`다.
    - mypy: mypy가 읽는 네 파일(`mypy.ini`·`.mypy.ini`·`pyproject.toml`·`setup.cfg`)을 읽는다.
      - 전역 절에서 `disable_error_code`(끈 코드), `check_untyped_defs`·`strict`, `ignore_errors`를 읽는다. `strict`는 같은 절이 `check_untyped_defs = false`를 두지 않으면 켬이다.
      - 모듈별 절(`[mypy-…]`, `[[tool.mypy.overrides]]`, 인라인 `overrides`)에서 같은 값과 모듈 패턴을 읽는다.
    - pyright: `pyrightconfig.json`과 `[tool.pyright]`에서 `false`나 `"none"`으로 둔 `report…` 규칙(끈 규칙). `pyrightconfig.json`은 pyright처럼 주석과 끝 쉼표를 허용해 읽는다.
    - 한 도구의 옵션을 읽지 못해도 같은 파일의 다른 도구 설정은 남는다. mypy 옵션(값의 종류가 틀림, 한도를 넘음)이나 `pyrightconfig.json`을 읽지 못하면 그 도구만 `options: ["undecided"]` 하나를 가진 설정이 된다. 이 값은 옵션 판의 mypy·pyright에만 있고 다른 칸과 함께 쓰지 않는다. 파일 전체를 읽지 못하는 경우(TOML·JSON 문법 오류, ruff 규칙 목록의 값이 목록이 아님 등)는 이전처럼 `unread`에 남는다.
  - **mypy의 추가 검사 사실.** 옵션 판을 받은 작업에서 저장소의 mypy 설정이 어딘가에서 타입 없는 함수 본문을 검사하지 않으면, mypy 작업은 실행을 한 번 더 한다.
    - 오류가 있는 마지막 검사 뒤에 같은 인자에서 `--check-untyped-defs`만 뺀 실행(`mypy.check.typed`)이다.
    - 이 실행에 없는 결과는 그 옵션으로만 나온 것이고 관찰에 `extra_option: "check_untyped_defs"`를 적는다.
    - 이 실행은 작업의 남은 시간을 나눠 쓴다. 성공한 작업의 실행은 모두 깨끗이 끝나야 하므로(결과 manifest의 규칙), 이 실행이 시간 초과나 잘린 출력으로 끝나면 다른 실행처럼 작업이 그 상태로 끝난다.
    - 그래서 마지막 검사가 걸린 시간의 두 배와 5초가 남았을 때만 시작한다. 오류 코드로 끝나면 표시만 하지 않는다.
  - **등급(옵션 판의 기록이 있을 때).**
    - type-aware ESLint: 결과에 적용되는 ESLint 설정 가운데 표지가 있는 것이 있을 때만 기본 목록이다. 없으면 `extra_check`다.
    - mypy: 그 파일의 mypy 설정(파일 위 가장 가까운 디렉터리에서 mypy가 고르는 순서의 첫 파일)이 그 모듈에서 끄는 코드나 `ignore_errors`면 `repository_turned_off`, `extra_option`이 있고 그 모듈에서 `check_untyped_defs`를 켜지 않았으면 `extra_check`다. 모듈 이름은 설정 디렉터리부터의 점 경로와 그 아래 디렉터리부터의 점 경로를 모두 후보로 본다.
    - pyright: 가장 가까운 pyright 설정(같은 디렉터리면 `pyrightconfig.json`)이 끈 규칙은 `repository_turned_off`다.
    - mypy·pyright 설정이 `undecided`면 읽지 못한 파일과 같다. 그 도구의 결과는 설정이 없는 것처럼 `extra_check`이고, 더 먼 설정 파일이 대신하지 않는다.
    - 새 참고 이유는 없다. 아무것도 지우지 않는다.
  - **호환.** controller는 작업에 `tool_options: true`를 싣고, 에이전트는 `tool_settings`와 함께 있을 때만 워커에 넘긴다. 워커는 그때만 옵션 판과 `extra_option`을 쓴다.
    - 이전 controller는 두 필드를 엄격히 거부하지만 받지 않는다. 이전 노드의 기록(판 없음)을 받은 새 controller는 A143의 규칙(설정이 있는지)을 그대로 쓴다.
    - 같은 입력이면 같은 보고서이므로 생성기 판(38)은 올리지 않는다. `extra_option`은 생성할 때 등급에만 쓰고 보고서에 저장하지 않는다.
  - 설정 기록을 읽는 패키지는 그대로 보고서·워커 실행·분석 manifest뿐이다(TC-1247). 워커 실행이 기록에서 "mypy 추가 실행을 할지"라는 값 하나를 정해 분석기에 넘긴다. 분석기의 검사 선택, 비밀값 선별, 후보 검증, 모델 입력은 바뀌지 않는다.
- 근거:
  - A143의 원칙(저장소의 선택을 따른다)은 그대로다. 저장소가 무엇을 켰는지 볼 수 있는 곳에서 "설정이 있다"를 그 선택으로 바꿨다.
  - mypy의 `--check-untyped-defs`로만 나온 결과는 결과만으로 알 수 없다. mypy 자신의 다른 실행으로 가르는 것이 정확하다.
    - mypy의 line coverage 보고서(타입 있는 함수의 줄 목록)로 가르는 안을 다섯 프로젝트에서 재 보았다. 이 저장소의 실행은 같은 이름의 모듈 오류로 멈춰 쓸 수 없었다.
    - 두 실행의 차이와 비교해 한 프로젝트에서 2건을 잘못 접고 다른 프로젝트에서 3건을 놓쳐 쓰지 않았다.
    - 옵션을 뺀 실행은 다섯 프로젝트 모두에서 옵션을 켠 실행에 없는 결과를 하나도 내지 않아 차집합이 깨끗하다.
  - 재생(아래 측정)에서 저장소의 mypy가 내는 7건은 그대로 남았고, 옮겨진 결과에서 고를 만한 결함은 찾지 못했다.
- 대안:
  - mypy를 저장소 설정으로 돌리는 안: 설정 파일이 plugin을 불러 저장소 코드를 실행할 수 있다(A26).
  - 저장소 설정을 CODEYE의 설정으로 옮겨 두 번째 실행에 쓰는 안: 모듈별 절과 우선순위를 mypy가 직접 적용해 더 정확하지만, 옮길 키의 목록과 검증이 커진다. 지금 차이의 대부분은 `--check-untyped-defs`와 끈 코드라 작은 방법을 골랐다.
  - ESLint 설정을 실행해 켠 규칙을 읽는 안: 대상 저장소의 코드를 실행하게 된다(A143과 같다).
- 한계:
  - 타입 정보를 쓰지 않는 ESLint 규칙(`javascript.eslint`)은 이 결정의 대상이 아니다. ESLint를 쓰지 않는 저장소나 그 규칙을 켜지 않은 저장소에서도 CODEYE가 고른 규칙의 결과가 기본 목록에 나온다. 여섯 프로젝트의 재실행에서 기본 목록 39건 가운데 22건이 그런 결과였다.
  - ESLint 설정이 공유 설정 패키지(`eslint-config-…`)를 불러 그 안에서 type-checked 규칙과 타입 정보를 켜면 글에서 보이지 않는다. 그 저장소의 type-aware 결과는 `extra_check`로 접힌다. 접힐 뿐 지우지 않는다.
  - mypy 모듈 패턴은 파일 경로의 점 경로로 맞추므로 mypy가 실제로 쓰는 모듈 이름과 다를 수 있다. 모듈별 `enable_error_code`가 전역에서 끈 코드를 다시 켜는 것은 읽지 않는다. 저장소가 CODEYE보다 더 엄격하게 켠 옵션(`disallow_untyped_defs`, `warn_return_any` 등)의 결과는 CODEYE의 실행에 없다. `follow_imports`·`python_version`·`plugins` 등 결과를 바꾸는 다른 옵션의 차이는 따르지 않는다.
  - 설정 글은 분석하는 저장소의 것이라 읽기와 맞추기에 한도를 둔다. 모두 정할 수 없는 경우라 설정이 없는 것처럼 "추가 검사"로 접힌다([저장소 설정 기록](ANALYZERS.md#저장소-설정-기록)).
    - mypy 파일 하나의 절·패턴·코드·값 줄이 512개를 넘거나 패턴 하나가 512바이트나 64부분을 넘으면 그 파일의 mypy를 `undecided`로 둔다. 같은 파일의 다른 도구는 남는다.
    - 모듈 이름이 64부분보다 깊은 파일은 모듈 절을 맞추지 않는다.
    - 읽지 못한 설정 파일이 mypy가 고른 파일보다 먼저 읽을 자리(더 가까운 디렉터리, 같은 디렉터리의 앞 순서)에 있으면 그 파일의 설정도 정하지 않는다.
  - pyright `typeCheckingMode`(basic·standard·strict·off)의 차이와 `executionEnvironments`·`ignore`는 읽지 않는다. 저장소가 basic이어도 CODEYE의 standard 결과는 기본 목록이다.
  - ESLint 표지 `project:`는 import resolver 설정(`settings['import/resolver'].typescript.project`)에도 맞아, 그런 저장소는 type-checked 규칙을 켜지 않아도 type-aware 결과가 기본 목록에 남는다. 기본 목록에 남기는 쪽으로 틀린다.
  - mypy 설정이 한도를 넘거나 읽히지 않으면 그 설정 아래의 mypy 결과는 모두 "추가 검사"다.
  - `pyproject.toml`에서 ruff 규칙 목록의 값이 목록이 아니면 이전처럼 파일 전체를 읽지 않는다. 그러면 같은 파일의 mypy·pyright 설정도 정하지 않는다. 이전 판과 같은 동작이다.
  - golangci-lint 설정은 있는지만 본다. 설정이 errcheck를 끄거나(`disable`, `default: none`) 기본 제외 규칙(닫기·출력 함수의 오류)을 두어도 CODEYE의 errcheck 결과는 기본 목록이다. YAML 해석기 없이 이 구조를 안전하게 읽을 수 없기 때문이다. 측정한 여섯 프로젝트 가운데 golangci 설정을 둔 곳은 없다.
- 자세한 동작: [기본 목록과 참고](REPORT.md#기본-목록과-참고) · [저장소 설정 기록](ANALYZERS.md#저장소-설정-기록) · [측정](EVALUATION-RESULTS.md#lint-설정을-따르게-한-뒤2026-12-18)

**A181 — AI 검토를 요청하지 않은 실행은 요청한 것이 모두 성공하면 `completed`다. 요청했으나 하지 못한 AI 검토는 그대로 `partial`이다(생성기 39).** (기록 2026-12-18) REQ-012/013, REQ-039와 TC-1516~TC-1524에 대해 다음을 확정한다.

- 배경: CODEYE는 일반 분석 플랫폼이고 AI 코드 검토는 그 선택 부분이다(소유자 결정).
  - 이전에는 AI 검토가 `performed`가 아니면 보고서가 `completed`일 수 없었다.
  - 모델 없이 돌린 소유자 프로젝트 여섯 개는 모두 `partial`·`inconclusive`였다. 원인에는 늘 검토 task 때문의 `required_task_not_succeeded`와 `ai_review_not_performed`가 있었다.
  - 스키마에는 `not_requested`가 있었으나 생성기가 쓰지 않았다.
- 요청하지 않음과 요청했으나 하지 못함을 가르는 사실:
  - 요청하지 않음: 노드에 모델이 없음(`model_not_configured`), 소스를 모델에 보내도록 승인하지 않음(`model_source_not_approved`).
    - `model_source_not_approved`는 프로젝트가 AI 검토를 끈 경우와 노드가 그 소스 root를 허가하지 않은 경우가 같은 사유다. 보고서는 둘을 구별하지 못하고 둘 다 요청하지 않음으로 보인다.
  - 요청했으나 하지 못함: 모델을 설정했지만 호출할 때 그 설정을 쓸 수 없음, 관리자가 그 사람에게 AI 검토를 제공하지 않음(`model_review_not_offered`), 공급자 실패, 호출 상한, 거절된 출력.
  - 이전에는 설정한 모델을 쓸 수 없을 때도 호출이 `model_not_configured`로 답했다. 이제 그 경우는 `model_configuration_unusable`이다.
    - 해당하는 경우: 설정 파일을 읽지 못하거나 형식이 틀림, 설정 값 오류, 서비스 설정에 모델이 있는데 풀어내지 못함.
    - 서비스 설정이 등록 모델만 있고 기본 모델을 고르지 않았거나(설정 화면의 "모델 미설정"과 같다) 예산 값만 있으면 모델이 없는 것이다.
    - 새 사유도 `unsupported`이고 요청을 보내지 않으므로 호출 상한에 세지 않는다(A180). 입력이 같은 예약 실행 생략에서는 되풀이되지 않는 사유다.
- 결정(생성기 39):
  - 다음 셋이 모두 맞으면 `coverage.ai_review.status`는 `not_requested`이고 사유는 없다.
    - 검토 task(`review.scope` 제외, 모델을 부르지 않는다)가 모두 `unsupported`(`model_not_configured`)이거나, `skipped_policy`이면서 사유가 `model_source_not_approved` 또는 그 결과의 생략이다.
      - 생략 사유는 `dependency_failed`, `no_review_scope`, `no_documents`, `documents_not_selected`, `no_environment_gap`, `no_tool_observations`, `leads_not_offered`, `no_leads`, `no_leads_resolved`, `leads_replaced_by_exploration`이다. 모두 검토 작업이 실제로 남기는 사유다.
    - 그 가운데 하나 이상이 앞의 두 사유다.
    - 보낸 검토 호출(요청 digest가 있는 호출)이 하나도 없다. 보낸 호출은 보고서의 `coverage.review_calls`와 그 attempt의 검토 기록(받아들였든 계보 검사로 뺐든)에서 센다. 하나라도 있으면 작업 행이 어떻든 요청한 검토이고 `partial`이다.
  - 그 실행의 검토 task는 필수 작업으로 세지 않는다. 그 task 때문에 `required_task_not_succeeded`·`ai_review_not_performed`가 남지 않고, 다른 원인이 없으면 `completed`다. task 행의 `required_for_verdict`와 `coverage.ai_review.required_tasks`는 저장된 사실 그대로다.
  - 결론(`completed` 보고서): 먼저 확인할 항목이 있으면 `attention_required`, 없으면 `no_actionable_findings`다. 모델이 없으므로 미검토 도구 결과는 결론을 보류하지 않는다. 위치를 확인하지 못한 진단과 문서 대조의 판단 불가는 전과 같이 보류다. `partial` 보고서의 결론 규칙은 바꾸지 않는다(요청한 것의 일부가 빠진 보고서는 전과 같이 보류다).
  - 종합 주의 항목에 `model_review_not_performed`·`review_scope_not_sent`·`review_primary_not_sent`를 두지 않는다. 화면과 내보내기의 AI 코드 검토 칸("요청하지 않음 · 모델 없음" 또는 "요청하지 않음")과 SARIF 실행 알림 `ai_review_not_requested`(수준 `note`)가 AI 코드 검토가 이번 실행에 없었다고 말한다. 둘 다 상태와 결론을 바꾸지 않는다. 검토 task의 공백은 전과 같이 "AI 코드 검토를 실행하지 않아 생긴 공백 N건" 한 줄 아래에 접힌다.
  - 실행 비교에서 한쪽이 `not_requested`이면 AI 검토 발견의 차이는 `model_review_not_requested`(해결로 볼 수 없는 이유, 새로 생긴 것의 표시)다. 해결도 악화도 아닌 다른 범위다.
  - 입력이 같은 예약 실행의 생략(A97): `completed` 보고서는 전부터 그대로 기준이 되므로, 이제 모델 없이 `completed`로 끝난 실행도 기준이 된다.
    - `partial` 보고서에서는 검토 작업 행이 기준을 막았다. `review.verify` 같은 행이 `dependency_failed`로 끝나고 그 사유는 되풀이되지 않는 사유다.
    - 생성기 39 이상의 `not_requested` 보고서에서는 검토 작업 행을 보지 않는다. 그 행은 모델 없음·소스 미승인과 그 결과이고, 생략 키에 attempt의 모델 설정 전체와 프로젝트의 선택이 들어 있어 같은 입력이면 같게 끝난다.
    - 모델을 설정한 뒤의 실행은 키가 달라 생략되지 않는다.
    - 한계 목록의 나머지 코드는 전과 같이 본다. 모델 없는 실행의 검토 기록이 남기는 `upstream_documents_failed` 같은 코드는 되풀이되는 사유로 등록돼 있지 않아 `partial` 보고서를 기준에서 뺀다.
  - 다른 `partial` 원인은 그대로다: 정적 분석 공백·미계획, 필수 도구 task 미성공, 산출물 누락·거부, 모듈 한도, 정리 미확인, `with-tests`의 테스트 결과.
  - 검증은 저장 시와 조회 시에 생성기 39 이상 보고서의 `not_requested`가 검토 task 행에서 나오는지, `completed` 보고서의 필수 작업(요청하지 않은 실행의 검토 task 제외)이 모두 성공했는지 다시 본다. 묶음 검사(`scripts/bundle_checks/report.py`)도 같다.
- 근거:
  - 상태는 구조화된 사실에서만 정한다. task 행의 상태와 사유가 요청 여부를 말하고, 모델 서술은 쓰지 않는다.
  - 실패를 성공으로 바꾸지 않는다. 설정한 모델을 쓸 수 없는 것은 요청한 검토의 실패라서 사유를 나눴다. 나누지 않으면 그 실패가 `completed`로 보인다.
  - 모델 없이 쓰는 사람에게 모든 보고서가 `partial`·보류이면 상태와 결론이 정보를 주지 못한다.
- 대안:
  - 계획에서 검토 task를 필수로 두지 않는다: 워커 계약이 바뀌고 옛 노드가 섞이면 같은 상황이 노드마다 달라진다. 보고서가 task 사실로 정하면 한 곳에서 정해진다.
  - 검토 task 행의 `required_for_verdict`를 고쳐 저장한다: DB 사실과 보고서가 달라진다.
  - 결론에서 미검토 도구 결과를 계속 보류로 센다: 모델 없는 실행은 도구 결과가 하나라도 있으면 늘 보류가 된다.
- 한계:
  - 생성기 38 이하의 리비전은 바꾸지 않고 이전 규칙으로 검증하고 그린다. 이 변경 전에 실행한 run을 다시 게시하면 설정한 모델을 쓸 수 없어 실패한 호출도 `model_not_configured`로 기록돼 있어 요청하지 않음으로 보일 수 있다.
  - 노드 운영자가 소스 root를 허가하지 않아 막힌 AI 검토도 요청하지 않음으로 보인다(위 `model_source_not_approved`).
  - 보고서는 게시한 attempt 하나의 산출물만 읽는다(생성기는 다른 attempt의 산출물을 거부한다). 모델이 있는 노드의 attempt 1이 호출을 보내고 lease를 잃은 뒤 모델이 없는 노드의 attempt 2가 `model_not_configured`로 끝나면, attempt 1의 호출은 `coverage.review_calls`에 오르지 않고 보고서는 attempt 2의 사실대로 `not_requested`다. task 행도 attempt 2의 상태다. 보고서가 말하는 범위는 게시한 attempt다.
  - 모델이 없는 실행의 검토 기록이 남기는 다른 한계 코드(`upstream_documents_failed` 등)는 그대로 한계 목록에 남는다. 상태와 결론은 바꾸지 않는다.
- 자세한 동작: [상태와 판정](REPORT.md#상태와-판정) · [AI 검토 상태](REPORT.md#ai-검토-상태)

**A192 — Opengrep 팩 `codeye-taint`의 결과는 기본 목록이 아니라 참고(`noisy_rule`)에 둔다.** (기록 2026-12-19) REQ-007/012, NFR-006과 TC-1593~TC-1595에 대해 다음을 확정한다.

- 배경: 팩은 한 파일 안에서 요청 입력이 위험한 호출에 닿는 흐름을 찾는 선택형 깊이 분석기이고 진단마다 분류가 필요하다([Opengrep 규칙 측정](ANALYZERS.md#opengrep-규칙-측정)).
  - 실제 애플리케이션 27개에서 진단 10건 중 실제 흐름은 0건이었다.
  - 소유자 프로젝트 여섯 개를 모델 없이 다시 실행했을 때 기본 목록의 Opengrep 10건(Go 경로 7, Go SQL 1, Go SSRF 1, JS SSRF 1)을 독립 판정자(AI 하나, 출처를 모르고 코드와 대조)가 모두 코드와 어긋난다고 봤다. 같은 실행의 다른 기본 목록 39건에는 어긋난 것이 없었다.
  - 실제 코드에서 이 팩의 기본 목록 결과는 20건 중 맞은 것이 0건이다([평가 결과](EVALUATION-RESULTS.md#도구-분석만-다시-잰-결과2026-12-19)).
- 결정:
  - 오탐 목록(`NoisyRules`, [A143](DECISIONS.md))에 `any.opengrep`의 모든 규칙을 한 항목으로 넣는다. 항목의 규칙이 비어 있으면 그 도구의 모든 규칙이라는 뜻이라, 팩에 나중에 더하는 규칙도 따른다. 기존 항목은 규칙 ID 하나에 그대로 맞는다.
  - 이유는 `noisy_rule`이고 이유를 정하는 순서는 그대로다. 테스트·예제 코드의 결과는 먼저 `test_or_example_code`다. 심각도, 도구의 진단, 관찰, `reference_by_reason`·`reference_by_area`의 수는 기존 오탐 규칙과 같게 동작한다.
  - 저장된 보고서는 그대로 읽힌다. `noisy_rule`은 생성기 36부터 있는 이유이고 읽기는 이유 코드만 보므로 새 생성기 번호를 만들지 않는다. 생성기 41로 만든 보고서의 기본 목록에 있는 Opengrep 행도 유효하다.
- 대안:
  - 심각도만 낮춘다: 이미 낮췄고(medium·low) 기본 목록에 놓이는 것은 심각도에 달려 있지 않다.
  - 분석기를 없앤다: 결과를 참고로 계속 볼 수 있게 둔다.
- 결과: 분석 단계가 확인한 문제로 이어진 행은 기본 목록에 놓인다([A217](#분석-단계)).

**A193 — 이름이 테스트 지원 파일임을 말하는 파일은 테스트·예제 코드다.** (기록 2026-12-19) REQ-012와 TC-1596~TC-1597에 대해 다음을 확정한다.

- 배경: 테스트·예제 코드의 경로 규칙(`record.ResultPathClass`)은 테스트 디렉터리와 `x_test.go`·`x.spec.ts` 같은 시험 파일 이름은 알았다. 제품 소스 디렉터리 안에 있으면서 이름만으로 테스트 지원 데이터나 대역임을 말하는 파일은 몰랐다.
  - 소유자 프로젝트 여섯 개를 모델 없이 다시 실행해 독립 판정자(AI 하나, 같은 지침으로 두 번)에게 기본 목록을 판정하게 했다.
  - 한 소유자 프로젝트의 기본 목록 12행 가운데 10행이 `<이름>-fixture.ts`라는 파일 하나에 있었다. 시험에서만 쓰는 대역이고, 두 판정자 모두 10건이 정확하지만 유지보수자가 고칠 것은 아니라고 봤다. 테스트 지원 파일이기 때문이다.
- 결정:
  - `ResultPathClass`가 파일 이름 규칙에 한 가지를 더한다. 마지막 확장자를 뺀 이름이 `fixture`·`fixtures`·`mock`·`mocks`이거나, `-`·`_`·`.` 뒤에 그 낱말로 끝나면 테스트 코드(`PathTest`)다. 이름 전체가 그 낱말이면(`fixtures.ts`, `mock.py`) 테스트 디렉터리 안의 `tests.rs`와 같은 방식으로 맞는다. 경로를 소문자로 바꿔 읽는 기존 규칙을 따르므로 대소문자는 가리지 않는다.
  - 낱말은 따로 서야 한다. `mockingbird.ts`, `hammock.ts`, `unmock.ts`, `fixtureless.ts`, 구분자 없는 `UserFixture.ts`, 확장자 없는 파일, `mock_x.go` 같은 앞붙임은 제품 코드다. `stub`·`fake`·`dummy`·`sample`은 측정 근거가 없어 넣지 않는다.
  - 워커와 보고서는 같은 함수 `record.ResultPathClass` 하나를 쓴다(보고서 등급, 생성할 때의 검증 `grade_validate.go`, AI 항목의 참고 등급). `record.PathClass`는 바꾸지 않아 후보 검증 대상과 기본 심각도는 그대로다.
  - 저장된 보고서는 그대로 읽힌다. 이유 코드(`test_or_example_code`)는 새로 생기지 않았고 읽기는 이유 코드만 보며 이 경로 규칙을 다시 계산하지 않는다. 그래서 생성기 번호를 올리지 않는다(A192와 같다). 규칙 전에 저장한 보고서에서 그런 파일의 진단이 기본 목록에 있어도 유효하고 그대로 보인다. 새로 만드는 보고서만 이 규칙으로 등급을 정한다.
- 대안:
  - stub·fake·dummy·sample 같은 낱말을 더 올린다: 측정 근거가 없다.
  - 생성기 번호를 올린다: 이유 코드가 같고 읽기 규칙이 달라지지 않아 이전 보고서와 구분할 이유가 없다.
- 결과: 이런 이름의 파일에 있는 결과는 참고의 "테스트·예제 코드"에 있다. 이름이 이 규칙을 피하는 테스트 지원 파일은 기본 목록에 남는다.

**A246 — 추세 그래프는 아주 큰 값 몇 개만 줄여 그리고 수는 그대로 적는다.** (기록 2026-12-23) REQ-040과 TC-1831, TC-1832에 대해 다음을 확정한다. A95를 보완한다.

- 배경: 높이가 가장 큰 값에 비례해서, 412건인 실행 하나가 있으면 6~14건인 나머지 실행이 모두 축에 붙어 차이가 보이지 않았다. 걸린 시간도 같다.
- 결정:
  - 값 몇 개가 나머지의 가장 큰 값보다 5배 이상 크면 그 값만 끊긴 자리 위에 줄여 그린다. 나머지는 높이의 70%를 쓰고 서로 비례한다. 줄인 값끼리도 큰 것이 위에 있다.
  - 줄이는 값은 0보다 큰 값의 4분의 1까지다. 그보다 많으면 그 크기가 보통이므로 줄이지 않는다.
  - 규칙은 세 칸(먼저 확인할 항목, 새로 생긴 것·해결된 것, 걸린 시간)에 같고 화면만의 규칙이다. API의 값과 표는 그대로다.
- 대안:
  - 로그 축: 0을 그릴 수 없고, 두 배 차이가 작아 보이며, 읽는 법을 따로 설명해야 한다.
  - 큰 값을 빼고 그린다: 눈에 띄어야 할 실행이 사라진다.

**A247 — 추세는 이전 점을 다시 세지 않고, 분석 방식이 바뀐 자리를 표시한다. 게시 시점의 수는 보고서에 저장된 수를 읽는다.** (기록 2026-12-23) REQ-040, REQ-013과 TC-1834, TC-1835에 대해 다음을 확정한다. A95를 보완한다.

- 배경:
  - 이전 방식의 분석은 도구 결과와 AI 후보를 세고, 열세 단계의 분석은 단계가 찾은 문제를 센다. 바뀐 자리에서 수가 크게 움직여도 코드가 달라진 것은 아니다. 그래프에는 선이 끊기는 것 말고 표시가 없었다.
  - 추세와 비교는 게시 시점의 수를 저장된 발견에서 다시 셌다. 세는 규칙을 고치면 이미 낸 보고서와 추세의 수가 어긋날 수 있었다.
- 결정:
  - 창에 두 방식이 함께 있으면 열세 단계만 남는 첫 실행의 왼쪽에 세로 점선을 긋고, 그 실행의 이름과 기준이 다르다는 문장을 보인다. 한 방식만 있으면 보이지 않는다.
  - 추세의 수와 비교 응답의 `summary.at_publication`은 저장된 `summary`다. `summary.current`만 읽을 때 센다.
- 대안:
  - 이전 점을 열세 단계의 기준으로 다시 센다: 이전 보고서에는 단계가 찾은 문제가 없어 셀 수 없다. 지난 점을 고쳐 쓰지 않는다는 A95와도 어긋난다.

**A268 — 지난 분석에서 이어진 문제도 이번 보고서의 발견이고, 고쳐진 문제는 틀린 문제와 따로 모은다.** (기록 2026-12-24) REQ-055, REQ-059, REQ-060과 TC-1925~TC-1929, TC-1932~TC-1934에 대해 다음을 확정한다. [A266, A267](#분석-단계)이 이어 온 문제를 보고서에 싣는다.

- 배경: 보고서의 수, 순서, 내보내기, 판정, 이슈는 모두 `findings`를 읽는다. 이어진 문제가 거기 없으면 사용자에게는 사라진 것과 같다.
- 결정:
  - 이어진 문제는 이름과 식별을 그대로 가진 발견이다. 처음 찾은 분석과 때, 이번에 어떻게 되었는지(`kept`, `confirmed`, `fixed`, `not_checked`), 근거 명령을 돌린 분석은 `problem.earlier`에 있다. 순서와 접기는 새 문제와 같다.
  - 다시 따지지 않은 문제는 지난 판정을 그대로 갖는다. 근거는 이번 환경 파악의 기록에 있는 그 문제이고, 지난 명령의 번호는 이번 명령과 섞이지 않게 따로 둔다. 화면은 근거를 만든 분석의 보고서로 이어 준다.
  - 고쳐진 문제는 `validation`이 `refuted`이고 `problem.verdict`가 `fixed`다. 결과 항목마다 `fixed_finding_ids`에 모으고 수에 넣지 않는다. 새 이슈는 거절하고, 화면에는 수정 요청문을 복사하는 단추가 없다.
  - 사람의 판정은 그 문제에 남긴 것이면 식별이 약하거나 겹쳐도 이어진다.
  - `analysis.earlier`가 이어받은 분석과 새로 찾음, 그대로, 다시 확인함, 고쳐짐, 다시 확인 못 함의 수를 말한다. 처음 분석한 보고서에는 이 필드가 없고 화면과 내보내기도 전과 같다.
- 이유:
  - `refuted`는 이미 모든 곳에서 살아 있는 문제가 아니다. 새 검증 상태를 만들면 그것을 모르는 곳 하나가 고쳐진 문제를 남은 문제로 보인다.
  - 틀림은 처음부터 문제가 아니었다는 뜻이다. 고친 것은 고친 사람에게 보여 줄 결과다.
- 대안:
  - 이어진 문제를 따로 목록으로 둔다: 심각한 지난 문제가 새로 찾은 작은 문제 뒤에 놓이고, 판정과 이슈를 잇는 길이 둘이 된다.
  - 다시 따지지 않은 문제를 확인 못 함으로 낮춘다: 코드가 그대로인데 분석할 때마다 판정이 약해진다.

**A269 — 비교는 이어진 문제를 이름으로 짝짓고, 추세는 이어진 문제를 세기 시작한 자리를 표시한다.** (기록 2026-12-24) REQ-012, REQ-040, REQ-060과 TC-1930, TC-1931, TC-1933에 대해 다음을 확정한다. [A207](#분석-단계)과 A247을 보완한다.

- 배경:
  - 한 함수에서 나온 문제 여럿은 식별이 같다. 식별로만 견주면 고쳐진 문제와 같은 함수의 새 문제가 하나의 "바뀜"이 된다.
  - 이어진 문제를 세면 추세의 수가 그때 찾은 문제에 아직 남은 문제를 더한 것이 된다. 수가 커져도 코드가 나빠진 것은 아니다.
- 결정:
  - 이번 분석이 이어받았고 기준에도 있는 문제는 발견 ID로 짝지어 저마다 항목을 갖는다. 고쳐진 것으로 정한 문제는 `resolved_observed`, 나머지는 `persisting`이나 `changed`다.
  - 지난 분석을 이어받은 분석은, 기준이 틀린 것으로 정한 문제를 사라진 것으로 세지 않는다. 넘겨받은 적이 없는 문제다.
  - 추세의 점마다 이어진 문제의 수를 주고, 처음 세기 시작한 실행의 왼쪽에 A247의 점선과 글을 둔다.
- 값: 사이의 분석이 고쳐진 것으로 정한 문제는 그보다 앞의 분석을 기준으로 고르면 `absent_unverified`다. 고쳐짐은 바로 다음 분석의 보고서에만 있다.
- 대안:
  - 식별에 문제의 이름을 넣는다: 이전 보고서와 견줄 수 없고, 사람의 판정이 모두 끊긴다.
  - 추세에서 이어진 문제를 뺀다: 남은 문제가 많아도 적어 보인다.

## 계정과 권한

**A35 — viewer의 코드 포함 내보내기.** (기록 2026-11-19) REQ-028/031, NFR-006과 TC-144에 대해 viewer도 `include_code=true` 내보내기를 할 수 있게 둔다.

- 정한 것: 모든 내보내기는 본문을 보내기 전에 같은 트랜잭션에서 `report.exported` 감사 행을 남긴다. 형식 세 가지 모두, 코드 포함 여부와 무관하다.
  - 감사 행에는 `format`, `include_code`, run·revision이 있다. 기록하지 못하면 본문을 보내지 않는다.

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

- 범위: A15의 loopback 전용, A36의 개인 사용자와 loopback 한정, A38, A39의 개인 모드 모델 검토 기본 허가, A40, A46의 개인 모드 전제를 바꾼다. 앞선 결정의 "개인 모드"는 `codeye up`·`start`가 띄운 서비스, "서버 모드"는 운영자가 따로 띄운 controller·노드로 읽는다. 이 결정의 사용자별 GitHub token과 서버 폴더 허가는 A54가 대체했다.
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
  - 다음은 문서에 적힌 사실이 아니라 추론이다. 시험은 가짜 GitHub API로 한다.
    - fine-grained 토큰 응답에 `X-OAuth-Scopes`가 없거나 비어 있다.
    - 설치 토큰이 설치하지 않은 공개 저장소를 읽는다.
    - 설치 토큰의 `GET /user`가 403이다.
    - 읽기 접근이 있는 classic 계정이 PR 대화에 댓글을 쓸 수 있다.
  - 잠긴 대화·상호작용 제한·조직 SSO 승인은 미리 알 수 없다. GHES는 같은 계약을 쓴다.
  - App 설치의 권한 목록(`permissions`)은 JWT가 없어 읽지 못한다. 설치 토큰을 플랫폼 토큰으로 넣은 경우에만 저장소 범위를 보이고 쓰기 권한은 `unknown`이다.
- 자세한 동작: [권한 확인](GITHUB.md#권한-확인) · [플랫폼 GitHub 계정](SECURITY.md#플랫폼-github-계정) · [계정과 관리자 API](API.md#계정과-관리자)

**A249 — 프로젝트의 소유자와 관리 담당은 자기 저장소의 GitHub 권한을, 권한마다 그 일을 실제로 하는 인증정보로 확인한다.** (기록 2026-12-23) REQ-047, REQ-053, NFR-006과 TC-1839~TC-1845에 대해 다음을 확정한다. A99를 보완한다.

- 배경: 권한 확인은 관리자 화면에만 있었고 플랫폼 토큰만 보았다. 프로젝트 소유자는 PR 댓글이나 이슈가 될지 관리자에게 물어야 했고, 개인 토큰으로 읽는 프로젝트의 읽기 권한은 관리자의 확인으로도 알 수 없었다.
- 결정:
  - 저장소·코드·PR 읽기와 멘션 작성자의 권한 조회는 소스를 읽는 인증정보로, 댓글과 이슈 쓰기는 플랫폼 토큰으로 확인하고 권한마다 어느 쪽인지 적는다. 소스를 읽는 인증정보는 실제 요청이 쓰는 함수가 고른다. 멘션은 플랫폼 계정을 부르는 것이라 플랫폼 토큰이 없으면 할 수 없다고 말한다.
  - 개인 토큰을 쓸 수 없으면 `missing`과 그 사유다. 분석도 같은 이유로 소스를 읽지 못한다. 플랫폼 토큰으로 바꿔 확인하지 않고, 확인이 토큰의 저장된 상태를 바꾸지 않는다.
  - 호스트와 저장소는 프로젝트에서만 읽는다. 요청에서 받으면 플랫폼 계정이 볼 수 있는 다른 저장소를 떠보는 창구가 된다.
  - scope, 토큰 종류, 계정 이름은 싣지 않는다. 관리 담당은 플랫폼 토큰의 관리자도 개인 토큰의 주인도 아니다. 관리자가 구성원이어도 답은 같다.
  - 화면은 **설정** 탭에 두고 단추를 눌러야 GitHub에 묻는다. 되는 기능은 한 줄로, 나머지는 사유와 할 수 없는 일, 주는 곳을 적는다.
  - 저장된 플랫폼 토큰이 없으면 쓰기와 멘션은 저장소를 읽었는지와 상관없이 `missing`(`no_credential`)이다. 관리자의 확인도 같다. 저장소를 볼 수 없다는 사유는 토큰을 저장하라는 답을 가린다.
- 대안:
  - 관리자의 경로를 소유자에게도 열기: 저장소를 요청에서 받고 scope와 계정을 답한다.
  - 권한마다가 아니라 토큰마다 결과를 주기: 사용자가 어느 기능이 어느 토큰을 쓰는지 알아야 읽을 수 있다.
  - 설정 탭을 열 때 바로 확인하기: 화면을 볼 때마다 계정의 요청 한도를 쓴다.
  - GitHub 저장소가 아닌 프로젝트에 새 사유 만들기: 발견의 이슈 단추가 같은 뜻으로 쓰는 `issue_not_github_repository`가 있다.
- 한계: 따로 설치한 노드는 그 머신의 인증정보 파일로 코드를 가져온다. 확인은 서비스 머신의 파일로 한다.
- 자세한 동작: [프로젝트의 권한 확인](GITHUB.md#프로젝트의-권한-확인) · [API](API.md#프로젝트의-github-권한) · [사용 안내서](GUIDE.md#이름-바꾸기-보관-삭제)

**A104 — 결과 댓글의 발견 링크와 변경 줄 댓글은 조치 항목만 검토 하나로 남기고, 위치는 patch에서만 정하며, 한 발견에는 PR마다 한 번만 남기고, 실패는 결과 댓글을 막지 않는다.** (기록 2026-12-03) REQ-048, NFR-006과 TC-550~556에 대해 변경 줄 댓글은 보고서가 조치 항목으로 세는 발견만 `event: COMMENT` 검토 하나로 보낸다. 위치는 GitHub의 patch에서만 정하고, 한 발견에는 PR마다 한 번만 달며, 줄 댓글의 실패는 결과 댓글을 막지 않는다. 결과 댓글은 나열한 발견마다 보고서 링크를 붙인다. PR 변경 내용의 모델 입력은 이 결정의 범위 밖이다.

- 근거:
  - 확인하지 않은 후보와 도구 진단까지 줄 댓글로 남기면 PR 작성자가 받는 알림 대부분이 검증되지 않은 글이 되어 줄 댓글을 무시하게 된다. 그것들은 결과 댓글과 보고서에 있다.
  - 실행에 고정한 변경 줄(`runs.pull_request.files[].lines`)은 추가한 줄만 담아 문맥 줄을 모르므로 위치에 쓰지 않는다. 게시할 때 `GET …/pulls/{n}/files`를 다시 읽는다. PR의 head가 분석한 커밋에서 바뀌었으면 patch가 다른 커밋의 것이라 남기지 않는다.
  - 한 시도의 줄 댓글을 검토 하나로 보내 작성자가 알림을 한 번 받게 한다. `position`은 문서가 닫히는 중이라 쓰지 않는다.
  - 상한은 프로젝트 설정 `analysis.inline_comment_limit` 하나(0~50, 기본 10, 0이면 끔)가 켜기와 함께 정한다. 결과 댓글을 켠 실행만 줄 댓글을 남긴다. 기본 상한 10, 최대 50, 결과 댓글을 켜면 기본으로 켜짐은 소유자 결정이다.
  - 줄 댓글은 영향·조건·개선 방향을 기본으로 싣는다. 이슈는 서술을 기본으로 빼지만(A94) 줄 댓글의 목적이 그 줄에서 무엇을 고칠지 알리는 것이기 때문이다. 소유자가 이 기본을 유지하기로 했다.
  - 한 발견에는 PR마다 한 번만 단다. 같은 발견에 알림을 거듭 보내지 않는 것이 이전 댓글이 이전 커밋의 줄에 남는 것보다 낫다고 보았다(소유자 결정).
    - fingerprint는 묶음 열쇠라 발견 하나와 1:1이 아니다. 그래서 같은 fingerprint의 항목과 기록된 행을 위치로 짝짓는다.
  - 결과를 모르는 실패는 행을 남기고, 뒤의 시도는 플랫폼 계정의 검토에서 표지를 먼저 찾아 이어받는다. 표지 없는 행은 마지막으로 쓴 지 5분(`settleSending`)이 지나야 지운다. lease(2분)가 끝난 뒤 다른 controller가 같은 실행을 잡아도 GitHub가 아직 만드는 중인 검토의 행을 지우고 다시 보내는 일이 없게 하기 위해서다.
  - 줄 댓글은 한 시도에 최대 45초(`InlineWindow`)만 써서 나머지가 결과 댓글의 몫이 된다. 줄 댓글만 다시 해야 하면 결과 댓글은 "아직 남기는 중"으로 먼저 게시된다.
  - 결과 댓글의 링크는 이슈 본문의 발견 링크와 같은 함수로 만든다. 공개 주소가 없거나 프로젝트가 `omit_comment_report_link`를 골랐으면 결과 댓글과 줄 댓글 모두 링크가 없다.
- 대안:
  - compare API로 분석한 커밋의 diff를 다시 얻기: PR diff와 같다는 문서를 찾지 못해 택하지 않았다. 새 push는 보통 새 실행을 부르므로 그 실행이 남긴다.
  - 줄 댓글마다 시도 횟수를 따로 두기: 줄 댓글을 `pending`으로 남겨 결과 댓글의 시도에 맡기는 쪽이 더 단순하다.
  - 코드 제안(suggestion) 블록: 자동 수정은 범위 밖이다.
- 한계:
  - 검토·댓글·답글을 지우거나 고치거나 접거나 해결로 표시하지 않는다(소유자 결정). 고쳐진 발견과 옮겨진 발견의 이전 줄 댓글은 이전 커밋의 줄에 남고, 게시 뒤의 사람 판정 변경은 보지 않는다.
  - 422 분할로 알림이 한 번보다 많이 갈 수 있다(소유자 결정). GitHub에서 줄 댓글을 지워도 다시 남기지 않는다.
  - 시험은 가짜 GitHub API로 한다. fine-grained 토큰의 검토 쓰기 권한(Pull requests 쓰기)은 문서 요약에 기댄다.
  - 5분은 이 서비스의 제한시간과 GitHub가 문서에 적은 10초에 기댄다. GitHub가 끊긴 요청을 그보다 오래 처리한 뒤 검토를 만들면 같은 발견이 두 번 달릴 수 있다.
- 자세한 동작: [변경 줄 댓글](GITHUB.md#변경-줄-댓글) · [결과 댓글](GITHUB.md#결과-댓글) · [pull request run](API.md#pull-request-run)

**A131 — 관리자가 화면에서 플랫폼 GitHub 토큰을 저장하고, 설정이 주는 토큰이 있으면 설정이 우선한다.** (기록 2026-12-09) REQ-042, NFR-006과 TC-1060~TC-1065에 대해 다음을 확정한다.

- 정한 것: 관리자는 **관리 > Git 공급자**에서 `git_hosts`의 호스트마다 토큰을 붙여 넣어 저장한다(`PUT /admin/github-credentials/token`). 자기가 저장한 항목을 지운다(`POST /admin/github-credentials/token/remove`).
  - 설정의 `token_env`·`token_file`은 그대로 쓴다.
- 배경: 설치 때 설정 파일을 고치고 환경변수나 `0600` 파일을 만들고 재시작하는 단계가 가장 어려운 준비였다.

- 저장은 서비스 시작과 같은 확인(`instance.ProbeGitHub`, 그 호스트 API에 `GET /user`)이 계정을 알려 줄 때만 한다.
  - 거부된 토큰(422), GitHub에 닿지 못한 경우(502), 한도 소진, 권한 없음은 아무것도 쓰지 않는다.
  - 확인하지 않은 토큰은 저장하지 않는다. 시작은 설정이 준 토큰을 닿지 못해도 확인 없이 저장하지만, 화면은 붙여 넣은 값이 맞는지 그 자리에서 알려 주는 것이 목적이다.
  - 호스트마다 1분 한도는 다시 확인과 같다.
- 항목은 기존 `github-platform.json`에 `source: "administrator"`로 쓴다. 설정이 준 토큰은 `platform`이다.
  - 같은 원자 쓰기를 쓰고 프로세스 안의 변경은 하나의 lock으로 직렬화한다. DB 변경과 새 REQ는 없다.
  - 감사는 닫힌 목록에 이미 있는 `account.github_token_set`·`account.github_token_removed`를 쓴다. 사용자별 토큰은 더 없고, 이 action이 서비스 토큰의 저장·삭제를 뜻하게 된다. 새 action은 DB 제약의 migration이 필요해 만들지 않았다.
  - 감사 행을 쓰지 못하면 파일을 이전 상태로 되돌린다.
- **시작의 규칙.** 시작이 `token_env`·`token_file`로 토큰을 받으면 그 값이 관리자의 토큰을 대신한다(설정이 우선).
  - 설정에 출처가 없거나 비어 있으면(변수 빔, 파일 없음·읽을 수 없음·모드 문제) 관리자의 토큰을 남기고 `GET /user`로 다시 확인한다. 거부(401)되면 지운다.
  - GitHub에 닿지 못하면 확인 없이 남기고 `stored_unchecked`로 보인다. 계정 이름은 이전 값이다.
  - `github.enabled: false`나 `git_hosts`에서 뺀 호스트는 저장된 항목을 지운다(문서의 기존 규칙).
  - 설정의 토큰이 거부되면 이전 관리자 토큰으로 되돌아가지 않고 항목이 지워진다.
- 근거: 설정이 우선인 것은 운영자가 파일로 관리하는 토큰이 화면의 붙여 넣기에 조용히 가려지면 시작마다 결과가 달라 보이기 때문이다. 화면은 설정에 출처가 있는 호스트에 이 사실을 한 줄로 알리고, `status`·`doctor`는 `config_replaces_at_start`로 보인다. 입력란을 막지 않은 것은 서비스의 환경변수가 `codeye status`에서 보이지 않아(systemd) 설정의 출처가 실제로 토큰을 주는지 알 수 없기 때문이다.
- 이전 바이너리는 `source` 필드를 읽지 않고 두 종류를 같게 읽는다. 파일은 읽히지만 그 바이너리의 시작은 설정에 출처가 없는 호스트의 항목을 지운다. 되돌릴 때는 토큰을 설정으로 옮긴다([플랫폼 GitHub 계정](GITHUB.md#플랫폼-github-계정)).
- 대안:
  - 설정이 없을 때만 화면 입력을 열기: 환경변수 가시성 문제로 틀리게 막을 수 있다.
  - 토큰을 DB에 두기: 백업·복원에 비밀이 섞이고 워커가 읽는 파일 경로와 달라진다.
  - 새 감사 action: migration이 필요하다.
  - 저장 전 확인을 생략하기: 잘못 붙여 넣은 값이 분석이 실패한 뒤에야 드러난다.
- 한계: 저장(컨트롤러)과 시작(별도 프로세스)의 파일 쓰기는 서로 잠그지 않는다. 시작이 GitHub를 확인하는 몇 초 사이에 저장하면 그 저장이 시작의 쓰기에 덮일 수 있고, 그때는 화면의 상태가 사실을 보인다. 시험은 `githubtest`의 가짜 GitHub API로 한다.
- 자세한 동작: [플랫폼 GitHub 계정](GITHUB.md#플랫폼-github-계정) · [보안](SECURITY.md#플랫폼-github-계정) · [API](API.md)

**A128 — 사용자가 선택으로 개인 Git 토큰을 저장하고, 소유한 프로젝트의 등록된 저장소는 그 토큰으로 읽는다.** (기록 2026-12-09, 소유자 결정 2026-12-09) REQ-053, NFR-006과 TC-998~TC-1019에 대해 다음을 확정한다.

- 배경: 플랫폼 계정에 읽기를 줄 수 없는 저장소(개인 계정의 비공개 저장소)를 분석하려면 관리자가 플랫폼 토큰을 바꿔야 했다.
- 정한 것: 사용자는 계정 화면에서 `git_hosts`의 호스트마다 개인 토큰을 저장할 수 있다(선택). 저장하지 않은 사용자는 이전과 같다. 소유자 결정이다.

- **쓰는 곳.** 그 사용자가 소유한 프로젝트의 등록된 저장소에서 소스 가져오기와 읽기 전용 GitHub 조회(PR 고정, 웹훅의 PR 조회)에만 쓴다.
  - 결과 댓글·줄 댓글·이슈·멘션 계정은 플랫폼 계정이다.
  - 누가 실행을 시작했든(구성원, 예약, 웹훅) 그 프로젝트의 현재 소유자 토큰이다. 배정이 새 Git 가져오기마다 소유자를 다시 읽는다.
  - 구성원 화면·프로젝트 정보는 "소유자 계정의 토큰으로 읽는다"만 보이고 계정 이름은 보이지 않는다.
- **순서와 실패.** 개인, 플랫폼, 익명 순서다. 개인 토큰이 있는 프로젝트는 그 토큰이 실패해도 플랫폼 토큰으로 다시 읽지 않는다.
  - 거부(401류)는 `git_personal_token_rejected`이고 저장된 상태를 `rejected`로 바꾼다.
  - 토큰은 받아들여졌으나 저장소가 보이지 않으면(not found·403) `git_personal_token_no_access`로 따로 두고 상태를 바꾸지 않는다. 유효한 토큰을 거부됨으로 보이지 않게 하기 위해서다.
  - 파일 항목을 읽지 못하면 `git_personal_token_unavailable`, 비활성 소유자는 `git_personal_token_owner_disabled`다.
  - 모두 `source_auth_required` 계열의 실패이고, 실행과 보고서는 쓴 인증정보의 종류와 호스트를 기록한다(보고서 생성기 35의 `inputs.source_credential`).
  - `platform`·`none`은 서비스 에이전트가 맡은 시도에만 적는다. 다른 노드가 가져온 시도는 그 노드가 자기 머신의 파일을 읽으므로 `unknown`이다.
  - 되돌리는 길은 토큰을 다시 저장하거나 지우는 것이다. 서비스 에이전트가 그 토큰으로 새 스냅샷을 가져오는 데 성공해도 `rejected`가 `valid`로 돌아간다(거부와 같은 서버 쪽 확인).
  - 비활성 소유자의 토큰은 관리자가 지울 수 있지만 읽을 수는 없다. 관리자에게는 호스트별 저장 수만 보인다.
  - 감사 행(`account.git_credential_*`)에는 호스트·결과·대상 user_id만 있고 GitHub 계정은 없다. 관리자가 감사 기록을 읽기 때문이다.
- **저장.** 토큰은 `<state>/secrets/github-users/<user_id>.json`에만 둔다. 0700/0600, 원자 쓰기, 플랫폼 파일과 같은 항목 형식 `source: "personal"`이다.
  - DB `user_git_credentials`(migration 0024)에는 호스트·계정·형식으로 본 종류·상태·마지막 결과와 시각만 있다.
  - 저장은 플랫폼 토큰과 같은 `GET /user` 확인이 계정을 알려 줄 때만 한다.
  - 저장과 다시 확인은 사용자·호스트마다 1분에 한 번이다. 거부된 저장도 시각(`user_git_credential_attempts`)을 남겨 첫 저장부터 센다.
  - 백업에는 비밀이 없어 복원한 서비스에서는 `unavailable`로 보이고 사용자가 다시 저장한다.
- **노드.** 토큰 파일은 서비스 머신에만 있고 서비스가 띄운 에이전트만 그 디렉터리를 받는다. 작업에는 종류와 소유자 ID만 있다.
  - 어느 노드가 그 에이전트인지는 노드가 알리는 능력이 아니라 서버의 사실 `nodes.service_agent`로 정한다.
  - `codeye up`·`start`가 상태 디렉터리의 에이전트 `node.json`에 적힌 노드에 표시를 붙인다. 철회되지 않은 표시는 하나다.
  - 배정은 그 노드에만 개인 토큰 작업을 주고, `git_personal_token_rejected`도 그 노드의 attempt에서 온 것만 저장된 상태를 바꾼다.
  - 고장 나거나 악의적인 원격 노드는 능력을 거짓으로 알려도 개인 토큰 작업을 받지 못한다(실행은 `personal_token_not_available_on_node`로 기다린다). 토큰이나 그 경로를 받지 못하며, 사용자의 저장된 상태를 바꾸지 못한다.
  - 원격 노드에 맡겨 실패시키는 대신 배정에서 거르는 것은, 먼저 물어본 원격 노드가 서비스 에이전트가 할 수 있었던 실행을 실패로 끝내지 않게 하기 위해서다.
  - 워커는 파일 경로 없이 개인 토큰 작업을 받으면 같은 사유로 끝낸다(이중 방어). `source:controller` 능력의 신뢰(폴더 루트 경로를 받음)는 바꾸지 않았다.
- **A53·A54와 다른 점.** 이 결정은 플랫폼 계정을 기본으로 두고 그 위에 선택을 더한다.
  - A53의 사용자별 token은 프로젝트와 무관하게 사용자의 token을 GitHub 호출에 썼다. A53은 구성원이 고른 저장소나 시작한 실행에 소유자의 token이 쓰일 수 있다는 이유로 "프로젝트 소유자의 token" 안을 기각했다. A54는 사용자별 token을 없애고 플랫폼 계정으로 바꿨다.
  - A53이 지목한 구멍(구성원이 소유자의 token을 다른 저장소로 향하게 함)은 이렇게 닫는다.
  - Git 프로젝트의 저장소 주소·호스트를 바꾸는 저장 계층의 유일한 경로(`ReviseProject`)는 소유자가 아니면 거부한다. 개인 토큰이 없을 때도 같다.
  - 구성원은 등록된 저장소 안의 브랜치와 PR만 고른다. PR은 그 저장소에서만 고정되고, 웹훅은 프로젝트의 저장소와 같은 배달만 받는다.
  - 같은 URL을 등록하거나 `open_existing`·`codeye up URL`로 여는 것은 호출자가 소유한 프로젝트만 다시 쓰고, 아니면 호출자의 새 프로젝트를 만든다.
  - 예약은 프로젝트의 현재 소스를 쓴다. 소유권을 넘기는 경로는 없다.
- 대안:
  - 실행을 시작한 사람의 토큰: 같은 프로젝트의 실행마다 읽히는 저장소 범위가 달라지고, 예약·웹훅에는 사람이 없다. 소유자가 프로젝트의 소스를 정하므로 소유자의 토큰이 맞다.
  - OAuth·GitHub App 사용자 인가: 앱 등록과 콜백 주소가 필요해 GHES·오프라인 설치와 개인 설치의 준비가 늘어난다. 토큰 붙여 넣기는 플랫폼 토큰과 같은 확인을 재사용한다.
  - 토큰을 DB에 두기: 백업·복원과 덤프에 비밀이 섞이고, 워커가 읽는 파일 경로와 달라진다(A131과 같은 판단).
  - 개인 토큰이 실패하면 플랫폼 토큰으로 넘어가기: 어느 계정으로 읽었는지가 실행마다 조용히 바뀌고, 사용자가 실패를 알 수 없다.
- 한계:
  - 서비스 에이전트가 맡은 시도의 플랫폼과 익명의 구분은 배정 때 컨트롤러가 플랫폼 파일에서 읽은 호스트 목록으로 정하므로, 그 순간과 워커가 파일을 읽는 순간 사이에 플랫폼 토큰이 바뀌면 기록과 실제가 다를 수 있다. 다른 노드의 시도는 `unknown`으로만 적고 그 노드가 실제로 무엇을 썼는지는 기록하지 않는다.
  - 기존 설치는 이 버전으로 올린 뒤 처음 `codeye up`·`start`를 실행해야 서비스 에이전트 표시가 붙는다. 그 전이나 표시가 실패했을 때(시작 출력이 이유를 한 줄로 알린다), 그리고 서비스 에이전트의 응답이 끊긴 동안 개인 토큰 프로젝트의 실행은 `personal_token_not_available_on_node`로 기다린다. 실행 화면은 이 사유를 다른 대기 사유처럼 보이고, 계정 화면은 토큰을 저장한 사용자에게 한 줄로 알린다(`personal_fetch_available`). 표시는 시작마다 다시 붙으므로 에이전트가 새 노드 ID로 등록하면 다음 시작이 옮긴다. 시작 없이 표시를 옮기는 길은 없다.
  - 토큰 종류는 글자 형식(`ghp_`, `github_pat_`)으로만 보인다. 권한 범위는 확인하지 않는다.
  - 시험은 `githubtest`의 가짜 GitHub API와 가짜 `git` 실행 파일로 한다.
- 자세한 동작: [개인 토큰](GITHUB.md#개인-토큰) · [보안](SECURITY.md#개인-git-토큰) · [API](API.md#개인-git-토큰)

## 폐쇄망 배포

**A47 — 폐쇄망 배포팩과 오프라인 모드.** (기록 2026-11-20) REQ-030, NFR-001/006과 TC-30, TC-240~245에 대해 배포팩은 저장소 스크립트가 만드는 정적 링크 실행 파일과 웹·문서 묶음이고, 오프라인 모드는 정책 엔진이 아니라 운영자가 적지 않은 곳(공개 레지스트리·github.com·공급자 공개 endpoint)을 기본값에서 빼는 스위치다.

- 근거:
  - 묶음은 `scripts/offline_pack.py`가 만든다. 묶음은 저장소·Go·Node가 있는 연결된 머신에서만 만들 수 있고 설치 머신의 실행 파일이 자기를 다시 묶을 일이 없다. 풀어 놓은 디렉터리가 설치이고 `codeye`는 옆의 `web/dist`를 찾는다.
  - migration과 검토 지침 팩은 이미 실행 파일에 embed되어 있다. 따로 파일로 싣지 않는 것은 실행 파일과 어긋날 사본을 만들지 않기 위해서이고, MANIFEST의 `embedded`가 이름과 hash를 적어 무엇이 들어 있는지 밝힌다.
  - `CGO_ENABLED=0`으로 만들고 ELF에 interpreter·dynamic section이 있으면 묶지 않는다. 실행 파일이 대상의 glibc와 무관하다(빈 chroot에서 실행을 확인했다).
  - 재현은 싼 만큼만 한다. 항목 순서·시각·소유자·gzip 헤더를 고정해 같은 commit·toolchain이면 같은 바이트가 된다. 서명은 운영자의 서명 체계에 맞출 일이라 sha256만 준다.
  - 오프라인은 운영자가 적은 미러·호스트·`base_url`은 그대로 쓰고 적지 않은 곳만 뺀다.
    - 빠진 곳은 시작하지 않은 작업(`skipped_policy`·`unsupported`)으로 보고서에 남는다: `offline_no_registry_configured`, `model_endpoint_not_configured`.
    - 운영자 모듈 캐시만 읽는 Go 받기에서 캐시에 없는 모듈은 받기를 시도한 것이므로 `failed`다. 모듈 이름이 `failed_items`에 남아 운영자가 캐시에 더할 것을 안다.
    - OS 수준 차단은 하지 않는다. Native 실행이기 때문이다([보안](SECURITY.md#소스와-네트워크)).
  - OpenCode가 시작할 때 보내는 npm 레지스트리 조회는 끌 설정이 없어 `npm_config_registry`를 loopback의 닫힌 포트로 둔다. 오프라인이 아닐 때도 같고, 조회가 실패해도 검토 호출은 끝까지 진행된다.
  - 도구마다 CA 설정이 달라 같은 합본 PEM을 다섯 변수로 준다. `SSL_CERT_FILE`이 시스템 CA를 대신하므로 합본을 요구한다. 인증서 검증을 끄는 설정은 두지 않는다.
  - 오프라인에서 GitHub.com은 이전 등록 여부와 관계없이 연결하지 않는다. 오프라인을 고른 설치가 모르고 github.com에 접속하지 않게 켜는 길을 두지 않았다. GHES 같은 내부 호스트는 `git_hosts`에 명시한 것만 쓴다. 저장된 github.com 인증정보는 시작할 때 허용된 호스트만으로 다시 쓰는 파일에서 빠진다.
- 대안:
  - `codeye pack` 명령: 실행 파일에 빌드 절차와 웹 빌드 호출이 들어간다. 설치 프로그램도 두지 않는다.
  - migration·지침 팩을 파일로 따로 싣는 안: 실행 파일과 어긋날 사본이 생긴다.
  - Go·Node 버전과 `node_modules`까지 고정하는 빌드 환경: 만들지 않는다.
  - 시스템 CA를 CODEYE가 읽어 합치는 안: OS마다 위치가 달라 채택하지 않았다.
  - 분석 도구를 묶음에 싣는 안: 라이선스·크기·OS별 빌드가 도구마다 달라 싣지 않고 `codeye tools --checklist`가 없는 도구와 옮기는 방법을 보인다.
- 한계:
  - 분석 도구·PostgreSQL·OpenCode의 호환은 정적 링크와 별개다.
  - 바이트 재현은 Go·Node·Vite 버전과 의존성 잠금이 같을 때만이고, `--skip-web-build`로 만든 묶음은 재현되지 않는다.
  - 오프라인이어도 저장소 코드 실행이 허가된 프로젝트의 build script 등은 OS 수준으로 막지 않아 나갈 수 있다.
- 자세한 동작: [폐쇄망 배포팩](OPERATIONS.md#폐쇄망-배포팩) · [오프라인 모드](OPERATIONS.md#오프라인-모드) · [운영자 CA](OPERATIONS.md#운영자-ca) · [보안](SECURITY.md#소스와-네트워크)

## 지운 기능의 결정

내용이 지워졌거나 뒤 결정이 통째로 바꾼 결정이다. 번호와 뜻은 바꾸지 않는다. 본문은 [태그 `v0.2.11`의 결정 기록](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/DECISIONS.md)에 있다.

| 번호 | 정했던 것 | 지운 것 |
|---|---|---|
| A21 | 단계를 기록하고 필수 검토 역할을 정한다. | A241 |
| A29 | 언어 지침은 범위 안의 언어 생태계로 고르고, 지침 파일에 평가·시험 사례의 내용을 쓰지 않는다. | A241 |
| A30 | 품질 평가 실행기와 채점기를 둔다. | A233 |
| A31 | 다섯 언어의 검토 입력을 구성한다. | A241 |
| A33 | 기본 검토 지침 2.0.0을 쓴다. | A241 |
| A37 | 검토를 모듈 단위로 나누고 호출 상한을 둔다. | A241 |
| A58 | 모듈의 파일 전체를 읽고 줄 범위로 인용하는 검토 입력을 쓴다. | A241 |
| A59 | 답의 형식 오류는 복구를 한 번 한 뒤 항목에서 정리하고, 일부만 판정한 검증도 보고서에 싣는다. | A241 |
| A63 | 검토 대상은 배포 코드이고, 판단 불가는 입력에 없는 것을 이름으로 적으며, 한 묶음은 부분마다 분류할 수 있다. | A241 |
| A64 | 독립 검토 쌍을 함께 실행하되 호출 상한의 판단은 계획 순서로 한다. | A241 |
| A65 | 해석 요청은 분류와 같은 우선순위로 관찰을 고르고, 배포 코드가 아닌 경로의 진단에 대한 가설은 조치 항목에서 뺀다. | A241 |
| A66 | 다 쓴 보류 분할은 `spent`로 옮기고, 선정 규칙을 먼저 고정한 새 보류 분할을 봉인한다. | A233 |
| A76 | 모델은 파일 도구를 쓰지 않고, 플랫폼이 해석하는 단서 후속 조사로 소스를 더 받는다. | A241 |
| A77 | 단서 후속 조사는 뒤 작업의 최대 호출이 남을 때만 실행한다. | A241 |
| A78 | 단서의 정의는 언어별 이름 찾기로 찾고, 읽지 못한 파일은 가시성 규칙이 허락할 때만 이유로 적는다. | A241 |
| A79 | 예산 relay의 두 번째 고정 upstream은 Anthropic Messages API다. | A233 |
| A80 | 코드 펜스 하나로 감싼 완전한 JSON 답은 펜스를 벗겨 읽는다. | A241 |
| A82 | 평가 relay는 요청마다 제품의 effort를 옮기고, 평가 실행기의 상한은 미리 기록한 계획 호출을 쓴다. | A233 |
| A85 | 검토의 조사·검증 호출은 플랫폼이 여는 읽기 도구 서버로 원문을 직접 읽고, 끌 수 있다. | A241 |
| A86 | 평가 relay는 Claude 모델의 직접 읽기 요청을 원문 그대로 전하고 토큰 종류별 단가로 정산한다. | A233 |
| A88 | 직접 읽기 여부는 검토 호출자가 반드시 답하고, 평가 실행기는 도구 없이 닿은 직접 읽기 요청에서 멈춘다. | A233, A241 |
| A90 | 평가 relay의 장부 하나의 상한은 USD 200이고, 적용하는 상한은 운영자가 정한다. | A233 |
| A91 | 평가 relay는 분해가 문서화된 청구 합계와 직접 호출 표시를 받고, 모르는 usage 필드는 거절한다. | A233 |
| A92 | 선언한 출력 상한은 32,000을 넘어도 그대로 보내고, 큰 effort의 Claude 호출에는 기본 상한과 제한시간을 정하며, 상한에서 멈춘 호출은 원인을 남긴다. | A233, A241 |
| A101 | 봉인 사례의 비교에서 차이가 확인되지 않아 검토는 effort를 보내지 않고 직접 읽기를 끄는 것을 기본으로 둔다. | A241 |
| A102 | 직접 읽는 검증이 앞 역할의 발췌와 같은 줄을 읽으면 그 발췌를 앞 역할의 것 그대로 기록한다. | A241 |
| A103 | 한 번 쓴 봉인 분할은 `spent`로 옮기고, 새 사례를 봉인하기 전에는 보류 분할을 비워 둔다. | A233 |
| A108 | 다른 검토 범위가 같은 결함을 적은 AI 검토 발견은 보고서가 구조 필드로만 하나로 합친다. | A241 |
| A118 | 조사 분리, 두 번째 결함 탐색, 저장소 지도, 지침 보충을 각자의 스위치로 켜는 비교 후보로 둔다. | A241 |
| A121 | 봉인 짝 측정 뒤에도 조사 분리, 두 번째 결함 탐색, 저장소 지도, 지침 보충은 기본으로 끈다. | A241 |
| A123 | 자체 서빙 모델의 평가는 relay가 비용 없는 upstream으로 받는다. | A233 |
| A124 | 완전한 답 뒤의 글과 끝 닫는 괄호의 틀림만 있는 답은 읽고 흔적을 남긴다. | A241 |
| A126 | 설정 파일 모델의 직접 회귀 실행은 직접 읽기를 켜고, 직접 읽었는지는 보고서로 확인한다. | A233 |
| A127 | 확인값 포장 없이 결과 객체만 돌려준 답은 `output_envelope_missing`으로 기록하고 복구 요청이 그 잘못을 지목한다. | A241 |
| A133 | 검토 지침은 단계의 작동, 집중할 일, 결과 내기의 세 부분으로 쓴다. | A241 |
| A142 | 주요 단위가 남아 있는 동안 부차 단위에 검토 slot을 쓰지 않는다. | A241 |
| A146 | 단서 후속 조사는 호출 상한의 약 10분의 1을 자기 몫으로 받고, 호출부 단서는 선언 안의 줄과 호출 줄에서도 해석한다. | A241 |
| A147 | 본문의 틀린 닫는 괄호 하나, 같은 답의 사본, null 멤버는 읽고, 읽지 못한 답은 글의 모양으로 기록한다. | A241 |
| A167 | AI 지적마다 모델이 재현 테스트를 쓰고 플랫폼이 실행해 재현을 정하는 실행기는 만들지 않는다. | A167 (만든 실행기를 지웠다. 재확인 단계의 재현은 A202) |
| A183 | 도구 서버에 긴 검토 세션을 위한 세션 프로필을 둔다. | A241 |
| A184 | 직접 검토 경로의 지침은 측정한 글을 그대로 옮긴 목록이고 답은 고정 규칙으로 읽는다. | A241 |
| A185 | 검토 경로 설정(`review_path`)을 두고 직접 경로는 직접 검토 세션을 계획한다. | A241 |
| A186 | 직접 검토의 후보를 독립 실행 두 번으로 다시 확인한다. | A241 |
| A187 | 보고서 생성기 40은 직접 검토 세션의 후보를 다시 확인 결과와 함께 AI 코드 검토 발견으로 싣는다. | A241 |
| A188 | 직접 경로에서 먼저 보여 줄 정적 분석 결과를 독립 실행 두 번으로 다시 확인한다. | A241 |
| A189 | 검토 경로의 기본을 `auto`로 두고 PR 실행은 발췌 경로를 지킨다. | A241 |
| A198 | 다시 확인하지 못한 직접 검토 발견은 기본 목록에 "다시 확인 못 함"으로 남긴다. | A241 |
| A199 | 기록 검증 하나 때문에 받은 검토 답을 버리지 않는다. | A241 |

## 변경 절차

영향 받는 요구 ID, 변경 이유, 대안, migration/호환 영향, 보안/품질/운영 비용, 수정할 schema/API/fixture/수용 테스트를 기록한다. 숫자 기본값을 바꿀 때 실제 측정과 단순 추정을 구분한다. 모든 질문을 사용자 폼 필수 입력으로 해결하려 하지 않는다. 새 결정은 다음 A 번호를 받고 이 문서의 주제 절에 넣는다. 기록일을 적는다.
