# 결정 기록

확정된 제품 결정(D), 설계 기본안과 구현 결정(A), 결정을 바꾸는 절차를 모은다. ID는 바꾸지 않는다. 각 결정은 영향 받는 요구 ID([요구사항](REQUIREMENTS.md))와 수용 시험 ID([시험](TESTING.md))를 적는다.

날짜: A11~A13의 날짜는 원래 결정 기록의 날짜다. A14 이후의 날짜는 결정을 처음 기록한 커밋의 날짜(기록일)다.

**차례**: [제품 결정](#제품-결정) · [설계 기본안](#설계-기본안) · [기반·진단·개발 저장소](#기반진단개발-저장소) · [저장과 API](#저장과-api) · [소스와 실행](#소스와-실행) · [노드 프로토콜](#노드-프로토콜) · [한 머신의 서비스 운영](#한-머신의-서비스-운영) · [여러 노드와 운영 수용](#여러-노드와-운영-수용) · [진행 단계 기록](#진행-단계-기록) · [분석 단계](#분석-단계) · [분석기](#분석기) · [모델 검토](#모델-검토) · [품질 평가](#품질-평가) · [보고서](#보고서) · [계정과 권한](#계정과-권한) · [폐쇄망 배포](#폐쇄망-배포) · [변경 절차](#변경-절차)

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
  - `exclude`는 도구 실행 시간을 줄이지 않는다. 기존 테스트는 `exclude`의 영향을 받지 않는다. 문서 탐색의 산출물과 PR의 변경 계산은 제외한 파일도 담는다. 단계에 주는 문서 목록과 바뀐 파일 목록에서는 뺀다. 문제가 PR의 변경 안인지는 제외한 파일까지 보고 가른다. 비밀정보 검사가 제외 경로도 보기 때문이다.
  - `disable_rules`의 분석기 이름이 틀리면 거절로 알리지만, 그 도구에 없는 규칙 ID는 따로 알리지 않는다. 제품은 대부분의 도구에서 어떤 규칙이 있는지 모르고, 규칙은 도구의 판마다 다르다. 보고서의 규칙별 뺀 진단 수가 0으로 남는다.
  - 제외 파일은 검토의 초점 파일이 되지 않아 보통 보류 이유도 남지 않는다. 지운 줄 검사에 이르면 이유는 `repository_settings`다.
  - PR이 지운 줄의 merge base 비밀정보 검사(A116)는 설정을 보지 않는다. 노드는 기준 커밋의 설정을 그 검사보다 먼저 읽는다.
  - 도구별 처리 파일 수(`coverage.tools[].processed_files`)는 도구가 읽은 대로 제외 파일을 세고 머리 수 `tool_processed_files`만 뺀다. 분석기가 처리 경로를 남기지 않으면 그 수는 미상이다.
  - 규칙 ID가 실제 도구에 있는지는 확인하지 않는다(숨긴 수 0으로 보인다).
  - 단서 후속 조사의 닫힌 세계는 제외 파일을 세계 밖으로 본다. 제외 파일만 부르는 호출이 있으면 "다른 호출 없음"이 틀릴 수 있다. 보고서의 모델 검토 범위 수는 검토 보기에서 센다.
  - 지원하지 않는 YAML 문법은 파일 전체를 거절한다.
  - 보고서 생성기 34는 모든 리비전에 `repository_settings` 절을 쓰므로 되돌린 실행 파일은 그 리비전을 열지 못한다(다시 올리면 열린다). 스위치를 저장한 프로젝트는 되돌리기 전에 스위치를 끄고 다시 저장한다([운영](OPERATIONS.md)).
- 자세한 동작: [실행](EXECUTION.md#저장소-설정-파일-해석과-적용), 보고서의 기록과 비교는 [보고서](REPORT.md#저장소-설정), 사용자 안내는 [사용 안내서](GUIDE.md#저장소-설정-파일codeyeyml)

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

**A20 — 단계 기록과 검토 대상 없음.** (기록 2026-11-18) REQ-005/013/016/022와 TC-96~99에 대해 다음을 확정한다. 검토 역할에 관한 2와 4의 대상은 A241이 지웠다.

1. 표시 단계는 워커가 계획 시 task마다 선언하고 서버가 enum을 검증해 한 번만 저장한다.
   - key 접두어로 추정하거나 migration에서 채우지 않는다.
   - 단계가 없는 task가 하나라도 있으면 실행 전체를 `not_recorded`로 표시한다.
   - 재시도에서 저장값이 NULL이면 새 워커의 선언을 한 번 기록하고 이벤트를 남긴다.
2. 검토할 대상이 없어 생략한 역할에 새 task 상태를 만들지 않는다.
   - `skipped_policy`와 통제된 사유 코드(`no_documents`, `no_tool_observations`, `no_environment_gap`)를 쓰고 정책 제외 `model_source_not_approved`와 구분한다.
   - 이 상태는 모델 검토 성공으로 세지 않는다.
   - 기각한 대안: `not_applicable` 상태 추가. DB check·상태 schema·OpenAPI·전이표·보고서를 함께 바꾸는 비용에 비해 구분 정보가 사유 코드와 같다.
3. 탐색 사실만 남은 실행은 의미 있는 결과가 있으므로 `failed`가 아니라 `partial`이다.
4. 지침은 run 프로필 enum으로 고르지 않는다. A52가 노드 운영자의 지침 선택도 없앴다. 검토 지침은 하나다.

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
  - 에러, 취약점, 문서와 구현 차이에 들어갈 문제는 모두 이 단계를 거친다. 분석기에서 온 것도 같다. 보강할 부분은 거치지 않는다.
  - 한 분석에서 다시 따지는 문제의 수에는 한도가 있다. 심각한 것부터 하고, 한도를 넘은 문제는 확인 못 함이다. 한도는 손 시험에서 정한다.
  - 확인 못 함으로 끝난 문제는 자기 항목에 그대로 두고 확인된 문제 아래에 보인다([A198](#보고서)과 같은 규칙). 틀림으로 끝난 문제는 지우지 않고 이유와 함께 접어 둔다.

**A203 — 분석 단계와 화면의 진행 단계는 같은 것이다. `tasks.stage`의 값을 열세 단계로 넓힌다.** (기록 2026-12-22) REQ-016, REQ-055와 TC-1657에 대해 다음을 확정한다.

- 결정:
  - 지금 있는 값 `environment`, `documents`, `build`, `static_analysis`, `test`, `code_review`를 환경 파악, 문서 읽기, 빌드·실행 준비, 정적 분석, 테스트, 코드 검토에 그대로 쓴다. `structure`, `checklist`, `conformance`, `app`, `load`, `recheck`, `summary`를 더한다.
  - `source`(소스 가져오기)는 열세 단계 앞에 따로 보인다. `report`는 종합 단계가 이어받는다.
  - DB의 값 제약을 넓히는 migration을 더하고, OpenAPI의 단계 목록과 진행 화면을 함께 고친다. 이전 실행은 저장된 단계로 그대로 보인다. 구버전 controller는 모르는 값을 거부하므로 controller를 워커보다 먼저 올린다.
- 대안: 진행 단계와 별도로 새 이름을 둔다. 같은 화면에 두 가지 단계가 보이고 상태를 두 번 정하게 된다.

**A204 — 분석 지침의 변경은 심어 둔 문제가 있는 작은 앱을 한 번 분석해 확인한다.** (기록 2026-12-22) REQ-027, REQ-061과 TC-1669, TC-1670에 대해 다음을 확정한다. 합성 회귀 집합을 남기는 부분은 A233이 대체했다.

- 배경: 지금의 합성 회귀 집합은 함수 하나짜리 코드 쌍이라 빌드, 앱 실행, 부하 단계를 시험하지 못한다.
- 결정:
  - 설치와 실행이 몇 분 안에 끝나는 작은 웹 앱을 저장소에 둔다. 읽어서, 돌려 보아서, 문서와 견주어서, 부하를 걸어서 찾을 수 있는 문제를 고루 심는다.
  - 무엇을 심었는지는 정답에만 적는다. 정답은 분석하는 사본 밖에 둔다. 지침을 쓰거나 고치는 사람과 에이전트는 정답을 읽지 않는다.
  - 한 번 분석해 결과 양식이 검사를 통과하는지, 단계의 상태가 실행 기록과 맞는지, 심어 둔 문제 가운데 몇 개를 찾았는지 센다.
  - 합성 회귀 집합은 옛 검토 경로가 남아 있는 동안 그 지침(`prompts/review/`)에만 쓴다.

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
  - 단계가 적은 문제는 재확인에서 틀림으로 끝난 것만 접는다. 확인하지 못한 문제는 확인된 문제 아래에 둔다.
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

**A227 — 단계별 분석은 고르는 방식으로 두고, 못 하게 될 단계를 시작하기 전에 말한다.** (기록 2026-12-22) REQ-055, REQ-057과 TC-1752에 대해 다음을 확정한다. 고르는 방식으로 두는 부분은 A234와 A239가 대체했다.

- 결정:
  - 기본값은 `deep-review` 그대로다. 첫 화면, 프로젝트 화면, 예약에서 `stages`를 고른다. pull request 분석에서 고르는 것은 [A229](#분석-단계)가 정한다.
  - 몇 시간 걸린다는 것과 무엇을 하는지를 고르는 자리에 한 줄로 적는다.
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
  - 변경 줄 댓글은 `reproduced`나 `confirmed_by_code`인 에러, 취약점, 문서와 구현 차이에만 단다. 추가하거나 고친 줄에 위치가 있어야 한다. 보강할 부분은 결과 댓글의 수로만 있다.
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

**A232 — 고르지 않은 pull request 실행의 분석 방식은 한 상수에서 읽고, 기준 커밋의 검사는 감싼 처리기 안의 분석기도 찾는다.** (기록 2026-12-22) REQ-024, REQ-049와 TC-1759, TC-1771에 대해 다음을 확정한다. 분석 방식을 상수에서 읽는 부분은 A234가 대체했다.

- 결정:
  - 웹훅과 CLI가 만드는 PR 실행은 `domain.PullRequestProfile`을 쓴다. 값은 `deep-review`다. 웹과 API에서는 실행마다 고른다.
  - 단계 처리기와 테스트 실행 처리기는 안에 든 처리기를 `Unwrap`으로 내놓는다. 노드는 그 안에서 비밀정보 분석기를 찾아 바뀌기 전 파일을 검사하고, 제외한 모듈도 같은 방식으로 읽는다. 기준 커밋의 설정은 분석 방식과 관계없이 적용한다.
- 이유: 기본값을 바꿀 때 웹훅과 CLI가 어긋나지 않는다. 처리기를 하나 더 감쌀 때마다 검사가 조용히 빠지는 일을 막는다.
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
- 영향받는 결정: [모델 검토](#모델-검토)와 [품질 평가](#품질-평가)의 여러 결정은 대상이 없어졌다. 없어진 부분은 그 결정의 첫 문단이 말한다.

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
  - 심각한 문제부터 100개를 다시 따진다. 넘은 문제는 전과 같이 이유와 함께 "확인 못 함"이다.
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

**A45 — 검토 우선순위와 요약 보기.** (기록 2026-11-19) REQ-009/012/027, NFR-007/008과 TC-220~226에 대해 모델 검토는 주요 코드를 먼저 보고 부차 경로(예제·시험 입력·의존성·생성물)는 남는 slot에만 배정하며, 보고서 Markdown·HTML은 기본을 요약 보기로 한다. 첫 자체 분석 실행에서 모델이 주요 코드 대신 `fixtures/`를 검토했고 보고서 Markdown이 19,096줄이었다. 모델 검토의 우선순위는 A241이 지웠다. 요약 보기는 그대로다.

- 근거:
  - 계획은 manifest·scope·상수만으로 slot 수를 정한다. 식은 `min(96, c0 + max(2, ⌈c0/8⌉))`이고, c0는 계획 때 순서로 채운 조각 수(`slotSlack`)다.
  - 파일은 정적 분석 뒤의 `review.scope`가 도구 진단을 보고 채운다. 진단을 아는 쪽은 실행 때뿐이고, task key가 진단에 따라 달라지면 재시도에서 고아 task가 생긴다.
  - 우선순위로 바뀐 묶음이 slot 수를 넘으면 디렉터리 경계, 그다음 순위 경계를 차례로 풀어 맞춘다. 상한 96에서는 경계를 풀지 않고 뒤를 버린다. 큰 저장소에서 응집을 잃는 것보다 뒤 slot을 버리는 편이 낫다.
  - slot 상한을 32에서 96으로, 호출 상한 최댓값을 207(15 + 96 × 2)로 맞췄다. 기본 상한 99에서 승인되는 slot은 많아야 42개이고, 이전에는 slot 32개가 먼저 다해 99를 다 쓰지 못했다. 큰 저장소의 기본 비용이 늘 수 있고, 줄이려면 운영자가 상한을 낮춘다.
  - 부차 경로 조각과 생성 파일 표지는 한 곳(`record.DefaultSecondary`)에 두고 worker 설정으로 바꿀 수 있다. 주요 파일이 남는 한 부차 파일은 slot을 받지 않고, overview 조사도 같은 분류로 순회한다.
  - 요약 보기는 렌더링이라 저장 본문·digest·JSON을 바꾸지 않고, 이전 리비전도 같은 요약으로 보인다. 요약의 경로 판단은 경로 규칙만 쓴다.
  - 확장 코드 검토는 작업 키를 선택한 범위와 스냅샷에서 정하고 노드 상한은 실행 승인에만 적용한다. 노드 설정만으로 작업 키를 늘리면 낮은 상한의 노드에서 재시도할 때 이전 작업 행이 남는다.
  - 범위 산출물은 파일마다 분류·순위·이유를 싣고, 요청 범위와 수락된 범위를 재현 가능한 기록으로 보이게 한다. 줄 단위 기록은 각 모듈에 첫 원문 발췌를 배정한 뒤 남은 파일과 줄을 채운다.
- 대안:
  - 부차 파일을 아예 빼는 안: 시험 입력 자체의 결함(예: 잘못된 fixture)을 볼 길이 막힌다.
  - 보고서 본문에 요약을 저장하는 안: 같은 사실을 두 번 저장하고 표시 규칙을 바꿀 때마다 builder를 올려야 한다.
  - 계획 때 slice 목록을 정하는 안: 위 고아 task 문제 때문에 slot 수만 정한다.
- 한계:
  - 큰 저장소에서는 slot 상한 96 밖의 파일이 검토되지 않고(`review_slice_limit`), 기본 호출 상한 99로는 slot이 더 일찍 다한다.
  - "더 나은 결과를 얻으려면"의 필요 상한은 장부로 센 추정이며, 상한을 올려도 slot 상한 밖 파일에는 닿지 않는다.
- 자세한 동작: [내보내기 상세도](REPORT.md#내보내기-상세도) · [모듈별 검토 장부](REPORT.md#모듈별-검토-장부)

**A142 — 주요 단위가 남아 있는 동안 부차 단위에 slot을 쓰지 않고, 주요 파일이 없는 모듈은 부차다(A45를 다듬는다).** (기록 2026-12-12) REQ-009/027, NFR-007과 TC-1220~TC-1225에 대해 다음을 확정한다. 이 배정은 A241이 지웠다.

- 근거:
  - 큰 저장소의 실행에서 앞의 slot 일곱 개가 모두 `fixtures/` 아래 시험 입력 모듈의 첫 단위였고, 호출 상한에 막힌 slot에 주요 제품 코드가 있었다. A45는 주요를 먼저 본다고 정했으나 실행 때 배정이 두 곳에서 어긋났다.
  - 실행 때 배정은 overview가 보여 주지 않은 모듈마다 첫 단위를 분류와 관계없이 한 번에 배정한 뒤에야 분류별로 채웠다. 주요 모듈이 모두 overview에 있고 시험 입력 모듈이 없으면 그 첫 단위가 처음 slot을 받는다.
  - 이제 분류마다(주요, 그다음 부차) 모듈의 첫 단위, 파일의 첫 단위, 남은 단위를 차례로 배정한다. 폭 우선은 분류 안에서 그대로다.
  - 모듈 분류가 디렉터리만 보면 `.`가 언제나 주요가 되어, 시험 입력만 든 루트 모듈(`cpp:.`, `rust:.`)이 주요 묶음에 들어갔다. 이제 모듈은 주요 파일이 하나라도 있을 때만 주요다. overview 순회는 주요 파일을 모두 돈 뒤 부차 파일을 돈다.
  - 계획 때 `packSlots`는 이미 주요 조각을 부차보다 앞에 두므로, 계획 slot 수와 task key를 정하는 규칙은 바꾸지 않는다. 이 변경이 고치는 것은 실행 때 채우는 순서와 overview 순회이고, 두 순서가 같은 규칙을 따른다.
  - 계획 slot 수를 세는 모의(`planSlicesFor`)는 overview의 이전 순회(디렉터리의 분류만으로 묶음을 나눈 순서)를 그대로 쓴다. 수가 task key를 정하고 재시도가 처음 계획한 key를 다시 올리므로, overview 순회가 바뀌어도 수가 바뀌면 안 된다.
  - 장부의 모듈 분류는 디렉터리 분류가 아니라 파일 수로 정한다(범위 산출물의 모양은 그대로). 이전 산출물은 그런 루트 모듈을 주요로 기록했고 그대로 읽힌다.
- 대안:
  - 부차 모듈의 slot 수를 상한으로 막는 안: 새 설정이 필요하고, 호출이 남으면 부차도 읽는다는 A45와 어긋난다.
  - 시험 입력을 계획에서 빼는 안: 시험 입력 자체의 결함을 볼 길이 막힌다.
- 한계:
  - 오래된 산출물과 실행 중이던 재시도는 이전 순서로 만든 slot 배정을 그대로 가진다.
  - 생성 표지(첫 10줄)로만 부차인 파일은 경로로 순서를 정하는 overview 순회에 쓰이지 않는다(원문을 읽기 전에 정하는 순서다). 그 파일은 slot 배정과 장부에서 부차로 다뤄진다.
  - 계획 slot 수의 모의가 overview의 이전 순회를 쓰므로, 주요와 부차 파일이 섞인 모듈이 있는 저장소에서는 모의가 가정하는 overview 앞부분이 실제와 조금 다를 수 있다. 수는 어림이고 여유 slot이 그 차이를 받는다.

**A46 — GitHub pull request 분석과 결과 댓글.** (기록 2026-11-20) REQ-024/025, NFR-006과 TC-227~236에 대해 pull request는 run을 넣을 때 controller가 한 번 고정하고, 변경 파일을 먼저 검토하며, 결과 댓글은 선택이고 PR마다 하나다. 개인 모드의 token 출처(`gh` 로그인 등)와 개인·서버 모드 구분은 A53·A54가 플랫폼 GitHub 계정으로 대체했다. 변경 파일을 먼저 검토하는 부분은 A241이 지웠다. 단계가 볼 범위는 A229가 정한다.

- 근거:
  - controller가 GitHub API로 base/head SHA, head 저장소, 변경 파일·상태·변경 줄을 읽어 `runs.pull_request`(migration 12, 바꾸지 않음)에 쓰고, 노드는 `refs/pull/N/head`를 받아 고정 SHA를 확인한다. 노드가 API를 부르게 하면 token이 API용으로도 노드에 가고 run의 사실이 attempt마다 달라질 수 있다. idempotency digest는 보낸 body만 다뤄 같은 키의 반복이 GitHub 상태에 따라 충돌로 바뀌지 않는다.
  - token은 해당 호스트와 두 경로(소스 확보, API client)에만 간다. API client는 redirect를 따르지 않고 다른 origin의 page 주소를 쓰지 않는다.
  - 검토 순서에서 tier(변경 → 같은 폴더 → 나머지)를 A45의 분류·순위보다 앞에 둔다. PR이 fixtures의 파일만 바꿔도 그 파일이 먼저다. PR이 아닌 run은 tier가 없다. 보고서는 발견·진단을 변경된 줄·변경 파일·기존 코드로 나누고, patch가 없는 파일은 파일 단위로 센다. 요약은 저장소의 나머지를 같은 깊이로 검토하지 않았을 수 있다고 적는다.
  - 결과 댓글은 기본 끔이고 프로젝트마다 기억한다(`analysis.comment_on_pull_request`). 보고서 게시 transaction이 outbox 행을 만들고 controller가 lease로 게시한다. 실패는 run의 댓글 상태로만 남고 분석 상태를 바꾸지 않는다. 본문은 구조화된 보고서에서만 만들어 코드·도구 원문·증거·비밀정보를 싣지 않는다. dry run은 같은 렌더러로 GitHub에 쓰지 않는다.
  - 새 push는 사용자가 다시 요청하고, 그 run의 비교 기준은 같은 pull request의 이전 run이다. 외부 fork의 PR도 같은 정책으로 분석하며, 저장소 코드를 실행하는 분석은 Git 프로젝트에서 기본 끔(A40)이라 자동으로 실행되지 않는다.
- 대안:
  - credential helper를 여는 안: 사용자 설정의 helper를 부르게 되어 A16의 사용자 Git 설정 차단과 맞지 않는다.
  - 한 사람의 token을 서버가 모든 사용자에게 쓰는 안: 권한 경계가 그 사람의 권한이 된다.
  - pull request를 주기적으로 확인하는 polling: 만들지 않았다.
- 한계:
  - 변경 파일을 먼저 볼 뿐 저장소 전체를 같은 깊이로 검토했다고 하지 않는다.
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

**A41 — 실제 저장소에서 한 단위가 작업 전체를 실패시키지 않게.** (기록 2026-11-19) REQ-007/008/009/013/014/015/031, NFR-006/008과 TC-189~193에 대해 작업 사이에 작업 사본을 되돌리고, 쓸 수 없는 비밀값 선별은 미선별로 다뤄 검토를 건너뛰지 않으며, 파일마다 해석하는 도구는 구문 분석하지 못한 파일만 뺀다. 비밀값 작업이 쓸 수 없을 때 검토를 건너뛰던 규칙(A28의 모델 입력 선별 항목, A37의 선별 관문 항목)을 바꾼다.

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

**A117 — head 비밀정보 검사는 보통 검사 뒤에 읽음 표지를 붙인 겹치는 조각 사본을 한 번 더 검사하고, 읽었다고 보인 파일만 모델 입력이 될 수 있다.** (기록 2026-12-04) REQ-008·011·015·031과 TC-820~840에 대해 head 검사는 gitleaks가 읽었다는 증거(조각마다 붙인 표지)가 있는 파일만 처리 파일로 세고, 증거가 없는 파일은 모델 입력에서 뺀다. A116이 버린 "큰 파일을 겹치는 조각으로 검사하는 안"을 head 검사에 한해 이 결정이 대신한다. merge base 검사는 바꾸지 않는다. 찾은 비밀값의 줄만 가리는 것은 [A251](#분석-단계)이 정한다.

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

**A180 — 저장소 안 파일을 가리키는 import를 찾지 못하면 그 파일들만 판단하지 않는다. 모델을 쓸 수 없는 실행은 호출 상한을 쓰지 않는다(A141·A163을 넓힌다).** (기록 2026-12-18) REQ-007/013, REQ-015와 TC-1506~TC-1515에 대해 다음을 확정한다. 호출 상한 부분은 A241이 지웠다.

- 이유:
  - 모델 없이 돌린 이 저장소의 실행에서 웹 모듈의 tsc는 오류가 하나(`TS2307`, `./generated/doctor-validator.js`)였다. 의존성은 모두 받았다.
  - 그런데 tsc와 type-aware ESLint가 `failed`(`dependency_unavailable`)로 끝나, ESLint가 파일 180개에 낸 결과까지 버렸다.
  - 같은 실행에서 `review.investigate`·`review.verify` 작업 몇십 개가 `budget_exhausted`(`review_budget_exhausted`)였고, 나머지 검토 작업은 `unsupported`(`model_not_configured`)였다.
- 원인 1:
  - `generated/doctor-validator.js`는 저장소가 빌드 때 만드는 파일이고 git이 무시한다. 스냅샷에는 없다.
  - TS2307은 공백 코드다. 공백이 하나라도 있으면 tsc·type-aware 실행은 실패이고 진단을 모두 보류한다([A26](DECISIONS.md)). A141(자산 import)과 A163(TS7016)은 공백이 아닌 경우를 가려냈지만, 상대 경로의 import 하나가 프로그램 전체를 실패시키는 경우는 가려내지 않았다.
  - 같은 실행의 `tsc.m05`는 원인이 다르다. `node:test`의 타입 정의(`@types/node`)가 없어 TS2591이다. 설치되지 않은 패키지이므로 전과 같이 공백이다.
- 원인 2:
  - 에이전트는 모델이 없어도 호출기를 둔다. 호출기는 요청을 보내지 않고 `model_not_configured`로 답한다.
  - 호출 상한은 요청을 보내기 전에 task 키 한 줄을 세고, 호출이 끝난 뒤에도 지우지 않았다. 보내지 않은 호출이 slice마다 한 줄씩 쌓여 상한(99)에서 예비를 뺀 문턱에 닿았다. 그 뒤의 slice가 `review_budget_exhausted`였다.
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
- 결정(호출 상한):
  - 보내지 않은 호출(요청 digest가 없고 작업이 `unsupported`로 끝나는 답: 모델 미설정, 키 없음 등)은 호출이 끝난 뒤 계수 파일에서 그 task의 마지막 한 줄을 지운다. 계수를 쓰는 때와 같은 잠금 아래에서 한다.
  - 모델이 쓸 수 있는 실행은 달라지지 않는다. 보낸 호출은 실패해도 센다.
  - 모델을 쓸 수 없는 실행의 slice는 모두 `unsupported`(`model_not_configured`)다. `review_budget_exhausted`는 모델이 있는 실행에서만 나온다.
- 근거:
  - 소유자의 규칙은 한 부분의 실패가 한 언어의 결과 전체를 없애지 않고 빠진 것을 한 줄로 보이는 것이다([도구 분석의 품질](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/ROADMAP.md#도구-분석의-품질)). Go(A155)와 파일 단위(A150)가 같은 방향이다.
  - 저장소 안 파일은 플랫폼이 받을 수 있는 의존성이 아니다. 저장소가 만들거나 빠뜨린 파일이다.
  - 닫힘을 쓰는 불변식은 실측으로 확인한다. 없는 모듈의 실행에서 보고한 결과는 모두 모듈이 있는 실행(타입을 쓴 stub)에서도 나온다. 이 저장소의 사본에서는 웹 모듈의 tsc가 `failed`에서 `succeeded`(파일 167개 중 25개를 판단하지 않음)로, type-aware ESLint가 `failed`·결과 0건에서 `succeeded`·결과 1,110건으로 바뀌었다.
- 대안:
  - 진단이 난 파일만 뺀다: `b.ts`처럼 모듈을 import하지 않는 파일의 `any` 결과가 샌다(위 실측).
  - ESLint의 문구("could not be resolved", "error typed")로 `any`에서 온 진단만 가른다: 문구가 규칙마다 다르고(`on an any value`), 컴파일러 판에 묶인다.
  - TS2307을 공백 코드에서 빼거나 `noImplicitAny`를 끈다: 없는 패키지까지 조용히 지우고 저장소 설정을 바꾼다(A141·A163과 같은 이유로 택하지 않는다).
  - 모델이 없으면 호출기를 두지 않는다: 보고서의 호출 기록(보내지 않은 호출, A165)이 사라진다.
- 한계:
  - 별칭(`paths`, `#imports`)과 workspace 형제 패키지로 가져오는 파일은 닫힘이 따라가지 못한다. 그런 import를 찾지 못하면 전과 같이 공백이다.
  - 닫힘은 `import`·`export ... from`·`import()`·`require()`의 상대 경로 문자열을 글자 그대로 읽는다. 주석 안의 import 문도 센다(더 많이 뺀다). 파일은 2MB, 20,000개까지 읽는다.
  - 판단하지 않는 파일에는 `any`와 무관한 실제 결과도 있다. 위 실험에서 `b.ts`의 `TS2322`는 모듈이 있어도 나온다. 보고서에서는 빠지고 원시 출력에 남는다.
  - 가져오는 파일이 많은 모듈을 없애면 절반을 넘어 전체가 실패한다. 이 문턱은 실측이 아니라 정한 값이다.
  - 호출 상한: 계수 파일을 다시 쓰는 동안 같은 잠금 밖의 쓰기는 없다는 가정에 기댄다(계수는 모두 같은 잠금 아래에서 쓴다). 모델 없는 실행이 이미 저장한 보고서는 바꾸지 않는다.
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

## 모델 검토

**A21 — 단계 기록과 필수 검토 역할.** (기록 2026-11-18) REQ-009/010/011/013/027과 TC-97에 대해 다음을 확정한다. 이 기록과 역할은 A241이 지웠다. 저장된 보고서는 그대로 읽는다.

1. 단계 기록은 같은 media type의 schema `0.2`다. 단계마다 자기 호출만 담고, 읽은 앞 단계·탐색·도구 산출물을 SHA-256으로 묶는다. 보고서는 이 값과 수락한 산출물을 대조한다.
   - 기각한 대안: 이전 팩의 `0.1` 기록에 팩 필드를 더하는 안. 그 기록·요청 바이트를 바꾼다.
   - 기각한 대안: 앞 단계 호출을 누적하는 안. 기록이 커지고 앞 단계 결과를 다시 검증해야 한다.
   - A52가 `0.1` 기록과 그 decoder를 지웠다.
2. 필수 검토 역할은 계획된 `review.*` task의 `required_for_verdict`로 정한다.
   - 환경 영향과 정적 진단 해석은 필수가 아니다. 문서 검토는 계획 시 범위 안에 안내 문서가 있을 때만 필수다.
   - 필수 task가 없으면 `not_performed`다.
   - 다섯 역할 key가 없는 계획을 이전 팩의 세 역할로 해석하던 규칙은 A52가 지웠다. 검토 task가 없는 계획은 필수 역할이 없다.
3. 실행·재현 주장 거부는 정규식 휴리스틱이다. 놓친 주장이 있어도 상태·재현·통계는 구조화 기록에서만 정하므로 모델 서술이 판정을 바꾸지 못한다.

**A29 — 언어 지침 선택과 사례 없는 지침.** (기록 2026-11-18) REQ-027과 TC-100에 대해 언어 지침은 스냅샷 scope 안의 소스 생태계로 고르고(분석기 팩의 공백 계획과 같은 `pack.InScope` 하나), 지침 파일에는 평가·시험 사례의 내용을 쓰지 않는다. 이 지침은 A241이 지웠다.

- 근거:
  - 새 판별을 만들지 않고 분석기 팩이 이미 쓰는 범위 판별을 쓴다. 소스 확장자로 세고 data·vendor 디렉터리는 빼며 build 파일만으로는 생태계가 들어오지 않는다. 언어 생태계마다 지침이 있음을 시험으로 고정했다.
  - 역할별 digest는 `pack.yaml`과 고른 파일만 덮으므로 (역할, 생태계 조합)마다 다르다. 호출 기록의 `pack_files`가 쓴 언어 지침을 보이므로 기록 schema에 같은 사실을 담는 필드를 두지 않았다.
  - 사례 ID, fixture 경로와 식별자, 특정 문서·재시도 횟수·버전 조합을 지침에 쓰면 평가 사례에 맞춘 지침이 된다. 예시가 필요하면 사례 없는 규칙으로 쓴다.
- 대안:
  - 모든 언어 지침을 항상 붙이는 안은 요청을 늘리고 범위 밖 언어의 관점을 섞어 버렸다.
  - 지침을 Go 하나로 두는 안은 다른 언어 스냅샷에 맞지 않아 버렸다.
- 한계:
  - 범위 안 생태계가 늘면 지침이 커져 요청 한도 안의 코드 자리가 준다.
  - 이 결정 시점에 다섯 생태계가 모두 범위에 있으면 지침이 7,370바이트 늘어, 합성 최악 입력의 검증 역할이 최대 길이 후보 6개 중 1개를 보내지 못했다. 그 후보는 `unreviewed`(`verification_budget_exceeded`)로 남고 task는 `review_input_incomplete`로 실패하며 성공으로 바꾸지 않는다.
  - `bundle_test.go`는 사례 ID와 fixture 이름만 검사한다. 같은 뜻의 다른 문장은 지침 검토에서 확인한다.

**A31 — 다섯 언어 검토 입력.** (기록 2026-11-19) REQ-004/009/027과 TC-123에 대해 발췌의 종류(code·test·config)는 경로만으로 정하고, Go가 아닌 언어의 파일은 그 생태계가 범위 안에 있을 때만 모델 입력에 넣으며, 언어 지침은 입력에 있는 언어가 아니라 범위 안 생태계로 고른다(A29). 이 입력은 A241이 지웠다.

- 근거:
  - 종류 판별 규칙(`record/source.go`)은 review 입력 선택과 worker·보고서 decoder가 함께 쓴다. code는 `pack.SourceFiles`와 같은 소스 확장자이고 시험이 두 표를 같게 묶는다. Go 규칙은 바뀌지 않아 이전 기록이 그대로 읽힌다.
  - 다른 언어 파일은 그 생태계 manifest의 가장 깊은 디렉터리로 묶고, 순회는 생태계마다 첫 묶음부터 돈다. 호출자 확장은 Go만 한다(`caller_expansion_go_only`).
  - Go가 아닌 파일은 모든 깊이의 `build`·`dist`·`target`·`coverage`·`htmlcov`·`site-packages`·`venv`·`__pycache__`·`third_party` 아래에서 뺀다. 중첩 산출물을 모델에 보내지 않기 위해서다. 같은 이름의 소스 디렉터리도 빠지는 비용을 받아들이고, 빠진 범위 안 소스는 `source_in_excluded_directories`로 기록한다. Go는 internal/build 같은 패키지가 흔해 이 규칙에서 뺐다.
- 대안:
  - 역할 입력에 있는 언어만 언어 지침으로 고르는 안은 시험 구현 뒤 버렸다. 큰 다섯 언어 최악 입력에서 verify는 두 규칙 모두 최대 후보 6개 중 5개를 보냈고, 조사 역할은 입력에 다섯 언어가 모두 있어 지침이 줄지 않았다. 줄어든 것은 한도 압박이 없던 해석 역할(32,223→26,676바이트)뿐이었다. 압박을 줄이지 못하고 digest 조합만 늘린다.
- 한계:
  - 제외 규칙이 `pack.InScope`보다 넓어 언어 지침은 붙지만 그 언어 코드가 없는 요청이 생길 수 있다.

**A33 — 기본 검토 팩 2.0.0.** (기록 2026-11-19) REQ-010/011/013/027, NFR-007/008/010과 TC-100, TC-128·TC-129에 대해 소유자가 검토 팩을 하나로 합치기로 하여 다섯 역할 지침을 기본으로 쓰고, 이전 팩의 정밀도 규칙을 다섯 역할 지침에 대조해 옮기며, 지침 개정은 기본 회귀 집합 실행 한 번으로 검증한다. 세 역할 이전 팩의 유지는 A52가 대체해 지웠다. 회귀 집합으로 검증하는 부분은 A233이 대체했다. 이 지침은 A241이 지웠다.

- 근거:
  - 기본 팩 선택의 근거는 보류 평가의 두 팩 비교다([평가 결과](EVALUATION-RESULTS.md)). 이 근거로 다섯 역할 지침이 더 우월하다고 표시하지 않는다.
  - 규칙 통합은 팩마다 따로 고치고 비교하는 대신 이전 팩의 규칙을 다섯 역할 지침에 대조해 옮기는 것이다. 기준은 다섯 역할 지침에 없고, 근거 없는 보고나 실행 주장을 막는 정밀도 규칙이거나 개발 입력에서 관찰한 오탐 유형을 다루는 것이다. 평가 결과를 읽지 않은 작성자가 대조했고 재현율·수정 조언 항목은 요청 크기를 늘리므로 옮기지 않았다.
  - JSON이 아닌 응답은 항목 정보가 없으므로 형식 복구 대신 한 번 재시도한다(단계당 최대 3회). verify에서 요청에 플랫폼이 넣은 관찰 ID만 틀린 항목은 그 ID를 빼고도 판정 규칙을 통과할 때만 받아들이고 `evidence_id_dropped`를 남긴다. 후속 호출이 형식 외의 이유로 실패하면 수락한 판정은 유지하고 나머지를 격리하며(`verification_call_failed`) 판정을 만들거나 미완료를 완료로 바꾸지 않는다.
  - 지침 교체마다 두 팩을 나란히 비교하지 않는다. 기본 팩 개정은 기본 회귀 집합(`fixtures/regression/`)을 사전 기준으로 실행하고, 독립 품질 주장은 새 보류 사례로만 한다. 2.0.0은 같은 팩 id의 다른 digest이므로 보류 집합 재실행은 `holdout_seen_by_prior_revision`이다.
- 대안:
  - 디렉터리·id 이름을 바꾸는 안은 기존 기록의 팩 대조와 운영자 설정을 깨므로 버렸다(당시).
  - 요청에 없던 ID까지 모두 빼는 안은 지어낸 근거를 받아들이는 길을 열어 버렸다.
  - 지침·계약 문구로 오류를 막는 안은 보류 평가의 독립성을 지키기 위해 버렸다.
  - 횟수 제한 없는 재시도는 비용 상한이 없어 버렸다.
- 자세한 동작: [평가](EVALUATION.md)

**A37 — 모듈 단위 검토 분할과 호출 상한.** (기록 2026-11-19) REQ-009/012/027, NFR-007/008과 TC-160~169에 대해 overview(전체 역할 다섯 개)가 보내지 못하는 코드·테스트 파일을 모듈 단위 slice로 나눠 slice마다 investigate·verify 한 쌍으로 검토하고, 호출 수는 노드 운영자가 정하는 attempt당 상한(기본 99)으로 묶으며, 비밀값 선별 완료를 slice 실행의 조건으로 두지 않는다. 이 분할과 상한은 A241이 지웠다.

- 근거:
  - slice 요청은 overview의 요청 생성기·계약 문자열·지침 팩을 그대로 쓰므로 지침 문구와 digest는 바뀌지 않는다.
  - 계획은 manifest·scope·상수로만 정한다. 재시도는 task 행을 queued로 되돌리고 남은 task가 있으면 완료를 거절하므로, 호출 상한이 task key를 정하면 상한을 바꾼 재시도에서 고아 task가 생긴다(`coverageSlotPlan`). 실행 때 `review.scope`가 overview가 실제로 보낸 파일을 slice에서 뺀다.
  - slice는 판정 필수가 아니다. 필수로 두면 상한보다 큰 저장소가 모두 `partial`이 되어 run 상태가 의미를 잃는다. 검토하지 못한 범위는 task 상태와 범위 산출물로 남고, 거절된 slice는 진행 단계의 `code_review`를 `partial`로 남긴다.
  - 기본 상한 99는 처음 기본값 33이 파일럿 Go 모듈 67개 파일 중 34개를 28회 호출로 검토하는 데 그쳐 올린 값이다. 기본 설정만으로 중간 규모 저장소의 대부분을 검토하게 하기 위해서다.
  - 같은 회귀 실행에서 실모델 호출 55회의 비용은 보고된 사용량으로 약 USD 0.94, 보수적 장부 차감으로 USD 2.02였다. 99회를 다 쓰는 run은 그 대략 두 배(약 USD 1.7, 장부 차감 약 USD 3.6)다.
  - 전체 역할은 최대 15회이고 모든 slice보다 먼저 실행되므로 잘리지 않는다. slice는 계획 순서대로 남은 호출이 입장 예비(2) 이상일 때 승인한다. 계수는 attempt scratch의 파일이라 전역·프로세스 간 상태가 없다. 같은 attempt의 slice는 계획 순서의 결정 규칙으로 함께 실행한다(A64).
  - 비밀값 선별 완료를 slice의 조건으로 두면 gitleaks가 없는 설치에서 추가 검토가 전혀 실행되지 않았다.
  - 범위 작업과 slice는 전체 역할과 같은 규칙으로 선별 결과를 읽는다. 미선별이면 기본 읽기 필터만 거친 입력을 보내고, 범위 산출물(`screen: not_screened`)·기록·보고서가 미선별임을 밝힌다([모델 입력의 비밀값 선별](REVIEW.md#모델-입력의-비밀값-선별)).
  - 선별 결과를 쓸 수 없을 때의 처리는 A41이 정한다.
  - 범위 산출물은 어떤 slice보다 먼저 쓰이고 승인은 실행 중에 정해지므로 승인된 slice 목록을 싣지 않는다. 승인 결과는 slice task 상태에서 읽는다. 계획 밖 파일은 모듈별 `files_not_planned`로, 계획에 있지만 overview가 보내지 못한 파일은 `overview_not_sent`로 센다.
  - 보고서 장부의 `calls_used`는 기록 합이 아니라 범위 산출물의 `calls_before_slices`에 slice 기록의 호출을 더한다. 기록 없이 실패한 전체 역할의 호출도 들어가므로 상한 대비 사용량을 보고서만으로 확인할 수 있다. 장부와 화면은 이 범위를 "모델에 보냄"으로만 부르고 검증 범위라고 하지 않는다.
  - 보고서 builder 버전은 입력 digest에 들어가고 게시 루프는 보고서가 있는 attempt를 다시 빌드하지 않으므로, 같은 입력의 본문이 달라지는 변경은 builder 버전을 올린다. 장부는 builder 6 이상에서만 허용한다.
- 대안:
  - 예약을 따로 두는 안보다 전체 역할을 먼저 실행하는 순서가 단순해서 택했다.
  - 최악 사례로 미리 승인하는 안은 상한의 대부분을 쓰지 않아 버렸다.
- 한계:
  - 실제 사용량으로 승인하므로 승인되는 마지막 slice가 형식 복구 횟수에 따라 run마다 달라질 수 있다. 그 결과는 slice task 상태로 보인다.
  - 실제 비용은 모델·저장소 크기·형식 복구 횟수에 따라 다르다. 낮추려면 운영자가 상한을 정한다([안내서](GUIDE.md)).
- 자세한 동작: [보고서](REPORT.md)

**A39 — API 키 하나로 모델 설정.** (기록 2026-11-19) REQ-026/030, NFR-006/008과 TC-182~184에 대해 다음을 확정한다. 예산 relay로 부르는 길은 A241이 지웠다.

- 정한 것:
  - 모델은 provider ID, API 키, 선택 endpoint로 이뤄진 공급자 하나로 부른다.
  - 키는 파일에서 호출마다 읽어 OpenCode 설정으로만 넘긴다.
  - OpenCode가 시험한 릴리스가 아니어도 실행하되 기록한다.
  - 모델 실패는 분석을 막지 않는다.

- 근거:
  - 예산 relay(`codeye-gateway`)는 이 공급자 설정의 한 사례다. 그 프로필의 `OPENCODE_CONFIG_CONTENT`는 바이트가 같아야 해서 `TestRelayProfileUnchanged`가 고정한다(회귀 파일럿과 평가 스크립트의 relay 경로를 바꾸지 않기 위해서다). 모델 ID는 `PROVIDER/MODEL`이면 받는다.
  - 키는 relay token과 같은 자리(`OPENCODE_CONFIG_CONTENT`의 provider `options.apiKey`)로만 들어가고 기록에서 가린다. 에이전트·워커에는 키 파일 경로만 간다(argv·Hello·로그에 키 없음). 호출마다 읽으므로 키 교체가 재시작 없이 적용된다.
  - 키는 설정 파일이 아니라 상태 디렉터리(`secrets/model.json`)에 둔다. 설정 파일은 예시로 복사·공유되기 쉽고 상태 디렉터리는 0700이며 백업에 들어가지 않는다.
  - OpenCode 1.19.5의 오프라인 모델 목록에 `gpt-6.2-sol`이 없고 목록 갱신은 꺼져 있으므로(`OPENCODE_DISABLE_MODELS_FETCH`) provider의 `models`에 모델을 항상 선언한다. 목록에 있는 모델은 목록의 한도·추론 정보를 유지하고, 없는 모델은 기본값(추론 표시 없음, 출력 한도는 OpenCode 기본)으로 간다.
  - 모델 실패는 오류 이벤트의 HTTP 상태로 `model_auth_failed`·`model_not_found`·`model_rate_limited`·`model_unavailable`로 나눈다. 키 파일을 쓸 수 없으면 `unsupported`(`model_credential_unavailable`)다.
  - 시작 전 확인(`codeye model probe`)이 실패해도 시작을 막지 않는다. 정적 분석은 끝나며 보고서가 검토 미수행과 사유를 적는다. 다른 모델로 자동 전환하지 않는다(REQ-030).
  - 시험한 릴리스는 근거와 함께 목록으로 둔다(1.19.5·1.19.6·2.4.5). 실제 호출이 새 릴리스로 수락된 근거가 생기면 목록에 더하고, 릴리스 형식이 아닌 `--version` 응답만 거부한다(2.x는 A120). OpenCode는 자주 갱신되고, 사용을 막기보다 한계를 기록하는 쪽이 제품 방향이다.
- 대안:
  - 키를 에이전트 환경변수로 넘기는 안은 모든 자식 프로세스 환경과 진단 출력에 퍼질 수 있어 버렸다.
  - 시험하지 않은 OpenCode 릴리스를 막는 안은 버렸다. 응답 수집 규칙(이벤트 형식, workspace 확인)은 그대로라 형식이 바뀐 릴리스는 `model_output_invalid`로 드러난다.
- 한계:
  - OpenCode 프로세스의 환경에는 키가 있어 같은 계정은 `/proc/PID/environ`으로 읽을 수 있다. relay token과 같은 수준이고 서비스 계정 안의 한계로 받아들인다.
  - 호출 제한시간 기본은 추정값이다.
- 자세한 동작: [모델 설정](REVIEW.md#모델-설정) · [OpenCode 어댑터 계약](REVIEW.md#opencode-어댑터-계약) · [실패와 task 결과](REVIEW.md#실패와-task-결과)

**A120 — OpenCode 2.x는 주 버전으로 실행 인자만 나눠 부른다. 2.4.5는 실모델 실행 뒤 시험한 릴리스 목록에 넣었다.** (기록 2026-12-05, 2026-12-07 갱신) REQ-026/027, NFR-006/008/010과 TC-920~931에 대해 다음을 확정한다. 1.x로 부르는 부분은 A241이 지웠다.

- 정한 것:
  - `--version` 답을 두 형식(`1.19.6`, `opencode v2.4.5`)으로 읽는다.
  - 실행 인자는 주 버전 하나로 나눈다. 1은 `--pure`·`--dir`, 2 이상은 `--standalone`과 cwd다.
  - 관리형 설치는 확인한 OpenCode 실행 파일의 사본을 상태 디렉터리에 두고 부른다.

- 근거:
  - 서비스 머신의 OpenCode가 1.19.6에서 2.4.5로 스스로 갱신되자 새 버전 답을 읽지 못해 모든 검토 호출이 `opencode_version_unsupported`로 끝났다.
  - 2.x에는 `--pure`·`--dir`이 없어 1.x 인자로는 실행이 실패하고, `--standalone`이 없으면 떠 있는 사용자 서버에 붙을 수 있다. 그 밖의 차이(오류 이벤트, `retry`, 첨부 블록)는 같은 코드가 두 모양을 다 읽는다.
  - 시험한 릴리스 목록에는 실제 호출이 그 릴리스로 수락된 근거가 있을 때만 더한다(A39의 시험한 릴리스 목록 규칙).
  - 2.4.5는 합성 회귀 집합 전체(27사례, 기본 검토 설정, 모델 `claude-sonnet-5-5`, 평가 relay Messages 앞단)에서 모든 사례의 AI 검토가 수행되었다. 호출 59회 중 58회가 첫 답으로 수락되고, 1회는 내용 검사(`evidence_id_duplicate`)에서 거부되어 재시도로 수락되었다. 어댑터·전송 실패는 없었다.
  - 사본은 사용자의 갱신과 서비스가 쓰는 판을 가른다. 판을 바꾸는 결정은 운영자에게 남기려는 것이다.
  - 시스템 설정 디렉터리(`/etc/opencode` 등)는 CODEYE의 관리 설정보다 나중에 적용되어 도구 권한을 열 수 있고, 2.x는 그 안의 plugin도 실행한다. 1.x는 그 디렉터리를 대신하는 변수로 막는다.
  - 변수가 없는 2.x는 도구 차단이 지켜지는지 모르는 채 호출하지 않고 `opencode_system_config_present`(미지원)로 끝낸다. 머신 관리자의 설정을 대신 지우지 않고 미지원으로 드러내는 편이 기록 원칙에 맞다.
  - 2.x의 자식 서버 비밀번호는 `/proc/<pid>/environ`에서 같은 계정(또는 root)만 읽을 수 있고 다른 계정의 요청은 401이었다. 다른 계정이 닿지 못하므로 막지 않고 같은 계정 안의 한계로 적는다.
- 대안:
  - 3 이상의 주 버전은 2.x 인자로 부르고 결과는 untested로 남긴다. 목록에 없는 2.x는 계속 `opencode_version_untested`다.
  - `#!`로 시작하는 실행 스크립트 원본은 복사하지 않는다. 사본이 스크립트만 고정하고 실제 실행 파일은 그대로 바뀌기 때문이다.
  - 2.x 키 저장소(`opencode.db`)는 열지 않는다. 읽을 키가 없는데 그 파일이 있으면 `opencode_store_not_read`로 알리고 키는 CODEYE 키 파일로 둔다.
  - 원본이 그 사이 다른 판으로 바뀌었으면 사본이 없어도 자동으로 다시 뜨지 않는다. 판을 올리는 결정은 `codeye up --refresh-opencode`로 운영자가 한다.
- 한계:
  - 2.4.5는 자체 서빙 OpenAI 호환 모델 하나로 2.x 형식 설정 파일의 등록 모델을 골라 기능을 확인했다(A122, [평가 결과](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#자체-서빙-모델로-한-opencode-2x-기능-확인2026-12-07)). 품질 측정은 1.19.6과 `claude-sonnet-5-5`로 한 것이다.
  - 2.x의 provider ID `openai` 호출은 선언한 출력 상한이 요청에서 지워져 `output_cap` 없이 `model_setting_not_applied`를 남기고, 비용이 상한으로 묶이지 않는다.
  - 상한 정지 뒤 2.x의 이어 쓰기로 호출 하나가 요청 셋을 쓸 수 있다. relay 장부 상한은 요청별 예약이라 넘지 않는다.
  - 사본은 `up`·`start`가 도는 Linux에만 있다. Windows·macOS용 코드는 도달할 수 없다.
  - 바이너리 shim은 내용으로 알아낼 수 없어 그대로 복사된다. 호출마다의 판 기록이 그 확인이다.
- 자세한 동작: [OpenCode 2.x](REVIEW.md#opencode-2x) · [OpenCode 판 고정](OPERATIONS.md#opencode-판-고정)

**A52 — 검토 기준은 하나만 둔다.** (기록 2026-11-20) REQ-010/011/013/027, NFR-007/010과 TC-100, TC-129에 대해 다음을 확정한다. A20 4, A21 1·2와 A29·A31·A33의 이전 팩 유지를 바꾼다. 이 지침은 A241이 지웠다.

1. **지침 하나.** 검토 지침은 `prompts/review`(id `review`, version 2.0.0) 하나다.
   - 노드 플래그·워커 Hello·개인 설정·회귀 실행에서 지침을 고르는 설정을 없앴다.
   - 세 역할(context·investigate·verify) 이전 팩, 그 기록 schema `0.1`과 decoder·보고서 조립 경로, 그 팩의 고정 시험, 두 팩 비교 도구도 지웠다.
   - 당시 제품을 쓴 사람이 없어 저장된 기록·설정과 호환할 필요가 없었다. 두 기준을 함께 두면 지침 개정·시험·보고서 해석이 모두 두 갈래가 된다.
2. **이름은 기능으로.** 디렉터리·Go 패키지(`reviewpack`)·예시(`examples/review`)·작업 사본 파일(`review.*`)·schema `$defs`·코드 식별자에서 팩 세대를 나타내던 표시를 뺐다.
   - 지침 본문은 공통 지침 제목과 역할 지침 머리말의 팩 이름만 바꿨고 다른 줄은 바이트 단위로 같다.
   - 그래서 역할별 digest와 요청의 지침 해시는 바뀌고 입력 해시는 같다(`TestGoReviewInputsUnchanged`).
3. **보고서 builder 10.** 코드 분석 절의 팩 구분(`pack`)을 지우고 호출 행의 `pack_id`·`pack_version`을 필수로 했다. 계획 여부는 역할 목록으로 읽는다. 검토 task가 없는 계획은 필수 역할이 없고 AI 검토는 `not_performed`다. 지침을 읽지 못한 검토 task의 사유는 `review_instructions_invalid`다.
4. **개정과 보류 평가.** 지침 개정은 이 지침 하나에 하고 기본 회귀 집합의 실행 한 번으로 검증한다(A33의 회귀 검증). holdout 등록부에서 이전 id로 기록된 실행은 같은 지침의 이전 digest 실행으로 본다. 평가 runner의 id 대조는 보류 자료의 이름 변경과 함께 바꾼다. 이 항목의 회귀 집합과 등록부는 A233이 지웠다.
5. **표시 검사.** `scripts/bundle_checks/docs.py`가 추적하는 모든 텍스트 파일의 내용과 경로에서 팩 세대·작업 단계 표시를 찾으면 실패한다. 외부 계약의 버전(`/api/v1`, upstream 경로, 모듈 버전, 분석기 형식 ID, `schema_version` 값)과 대소문자를 구분하는 회귀 사례 이름은 허용 목록으로 둔다.

[평가](EVALUATION.md)

**A58 — 모듈의 파일 전체를 읽고 줄 범위로 인용하는 검토 입력.** (기록 2026-11-23) REQ-009/010/011/012/027, NFR-007/008과 TC-161, TC-167, TC-287에 대해 다음을 확정한다. 이 입력은 A241이 지웠다.

- 정한 것:
  - 검토 요청의 크기를 노드 운영자가 정하는 요청 예산 하나로 묶는다.
  - 코드는 파일 전체 단위로 보내고, 모델은 줄 범위로 인용한다.
  - 요청 한도 40,000바이트(소유자 승인), relay 모델 출력 한도, 호출 제한시간 180초를 바꾼다.
  - 결정적 계획(slot 수와 작업 키)과 실행 때의 너비 우선 배정은 유지한다.

- 근거:
  - 기본 예산(262,144바이트·16,384토큰)은 한 모듈의 보통 크기 파일 여러 개가 한 요청에 들어가도록 고른 값이다. 품질·비용 측정에서 나온 값이 아니다. 최소 예산(40,000바이트·1,536토큰)의 상한은 이전 고정 요청과 같아 작은 예산도 유효한 요청을 만든다.
  - 코드 원문·단위·발췌 수·서술·후보 수의 상한은 모두 한 규칙(`Budget.limits`)에서 나온다. 예산은 노드 설정이고 계획(slot 수와 작업 키)과 무관하다.
  - 파일 전체를 읽고 줄 범위로 인용하면 후보·판정·보고서 발췌가 좁힌 범위를 가리킨다.
  - 근거 ID는 위치에 묶이므로 verify가 만든 범위가 앞 단계 발췌와 같은 ID일 수 있다. 그때 verify는 앞 단계 항목을 그대로 보내고 기록한다. 워커가 기록을 쓰기 전에 `record.CarriesUpstreamEvidence`로 확인하고 보고서도 같은 검사를 쓴다. 감싸는 선언이 앞 단계의 파일 단위와 같아 `origin: declaration`으로 기록되고 보고서가 `review_lineage_mismatch`로 verify를 제외하던 실행을 이 규칙으로 막는다.
  - 문서 계약 대조의 코드 근거는 후보처럼 좁힌 범위를 저장한다. 파일 전체 단위는 같은 파일의 문서 줄도 담아, 단위 전체로는 "구현이 인용한 문서와 겹치면 안 됨"과 "문서화된 API 본문 안"을 함께 만족할 수 없기 때문이다. 거부 조건은 고정 코드로 복구 요청에 보낸다. 대조는 선택 항목이라 복구 뒤에도 틀린 대조만 빼고 `contract_comparison_omitted`를 남긴다.
- 대안:
  - 파일 하나의 단위를 이어서 배정하는 깊이 우선 배정은 버렸다. 합성 slice 예시(최소 예산, 호출 상한 15)에서 보낸 파일이 39개에서 28개로 줄었다. 너비 우선은 39개를 모두 보내고 89줄 파일은 71줄까지 보낸다(이전 50줄 창은 50줄).
  - 보고서가 위치만 같으면 출처 표시가 달라도 받게 하는 안은 기록이 앞 단계 근거를 바꿔 적는 것을 허용하므로 버렸다.
  - 형식 복구 전에 틀린 대조를 바로 빼는 안은 모델이 고칠 기회를 버리므로 버렸다.
  - 검증기에 `workflow_reading`을 알릴 보고서 필드를 더하는 안은 보고서 schema를 바꾸므로 하지 않았다.
- 한계:
  - 기본 예산과 호출 제한시간 600초는 추정값이다.
  - 보고서 검증기는 0.7 기록이 HTTP 코드와 테스트를 함께 읽었는지 보고서 본문만으로 알 수 없다.
  - 선언 경계 판별은 Go 외 언어에서 구문 분석이 아니다(외부 파서·cgo를 들이지 않는다).

**A59 — 형식 오류는 복구 한 번 뒤 항목에서 정리하고, 일부만 판정한 검증도 보고서에 싣는다.** (기록 2026-11-24) REQ-010/011/012/013/027, NFR-007과 TC-288에 대해 모든 출력 오류 코드를 무결성과 형식으로 나누고, 형식 오류는 형식 복구 한 번 뒤에도 남으면 플랫폼이 그 항목 안에서 정리하거나 그 항목만 빼서 단계를 유지하며, 일부 후보만 판정한 verify는 task를 `failed`로 두되 보고서가 수락된 판정을 싣는다. A58이 정한 "후보 오류는 응답을 거부한다"와 "interpret의 한계 항목 하나가 틀리면 응답 전체를 거부한다"를 바꾼다. 이 처리는 A241이 지웠다.

- 근거:
  - 실제 모델 검토에서 verify의 두 호출이 모두 `citation_range_missing`(범위 없는 긴 발췌 인용)을 내고 후보 하나가 격리되어 필수 verify가 `failed`로 끝났다. 보고서는 수락된 판정까지 버리고 모델 발견 9건을 모두 `unreviewed`로 게시했다. 그때까지의 실제 모델 실패는 모두 같은 모양이었다. 모델이 실제로 보낸 발췌를 가리켰지만 인용 형식이나 항목 하나의 규칙이 틀렸고, 그 하나가 단계 전체를 잃게 했다.
  - 무결성은 플랫폼이 받을 수 없는 내용(요청에 없던 ID·관찰, 보내지 않은 줄, 실행 주장, 넓힌 범위, 모델의 `critical`, 근거 없는 판정, 읽을 수 없는 결과)이고 처리는 그대로다. 형식은 실제로 보낸 발췌를 가리키는 인용의 정밀도 문제나 항목 하나의 규칙 위반이다. 등록하지 않은 코드는 무결성으로 다룬다.
  - 긴 인용의 정리: verify 근거와 반대 근거는 같은 후보가 인용한 범위가 그 발췌 안에 있으면 그 범위로, 없으면 보낸 발췌 전체로 정리한다. 조사 후보와 해석 가설은 정리하지 않고 뺀다. 후보의 근거는 결함의 위치인데 파일 전체는 위치를 말하지 않기 때문이다.
  - 문서·manifest 근거에 붙인 범위는 형식 오류(`citation_range_invalid`)이고 복구 뒤에는 범위를 지우고 그 근거 ID로 받는다. 이전에는 그런 ID를 요청에 없던 ID로 보아 단계를 잃을 수 있었다.
  - 항목을 빼서 environment·interpret가 비면 응답은 거부되고 그 선택 역할은 실패한다. 두 역할의 기록은 항목이 하나 이상이어야 하고, 이를 바꾸면 기록 schema가 바뀌므로 유지했다.
  - 뺀 항목은 그 절의 분석 공백이다. 모델 후보나 가설을 뺀 보고서는 조치 항목이 없어도 `inconclusive`다. 뺀 후보가 무엇이었는지 확인되지 않았기 때문이다.
  - 판정하지 못한 후보가 남은 verify는 task 상태를 정직하게 `failed`(`review_output_incomplete`, 예산으로 보내지 못한 후보는 `review_input_incomplete`)로 둔다. 보고서는 그 task의 수락 기록이 계보 검사를 통과하면 판정을 발견에 싣고 판정하지 못한 후보만 `unreviewed`로 둔다. `coverage.ai_review`에서 그 task는 `accepted_incomplete`이고 수락으로 센다. 필수 task가 실패했으므로 보고서는 `partial`이고 조치 항목이 없으면 판정은 `inconclusive`다.
  - 보고서 생성기 버전을 올렸다. 같은 사실에서 판정·발견·한계가 달라지기 때문이다. 검토 기록 schema는 필드와 형식이 바뀌지 않아 유지했다. 이 개정의 지침·역할 계약 변경은 긴 발췌의 유효한 인용 규칙을 적는 것이다.
- 대안:
  - 복구 전에 바로 정리하는 안은 모델이 고칠 기회를 버리므로 버렸다.
  - 80줄을 넘는 범위를 앞 80줄로 자르는 안은 모델이 가리킨 줄이 잘릴 수 있어 버렸다. 보낸 발췌 전체는 그 줄을 모두 담는다.
  - 반대 근거를 후보의 범위로 정리하는 안은 그 범위가 반박하는 줄을 담는다는 보장이 없어 버렸다.
  - `ai_review`를 `partial`로 두는 안은 수락한 판정이 있는데도 검토가 일부만 수행된 것처럼 보이게 하고, 보고서 상태·공백·한계가 이미 미완을 나타내므로 버렸다.
- 한계:
  - 조사 후보와 해석 가설은 정리하지 않고 뺀다. 반대 근거를 발췌 전체로 정리하는 판정은 한계 코드로 밝힌다.
  - 항목을 빼서 environment·interpret가 비면 그 선택 역할이 실패한다.
- 자세한 동작: [보고서](REPORT.md)

**A61 — 모든 도구 진단을 묶어 분류하고, 도구 finding의 심각도는 분석기 팩의 표가 정한다.** (기록 2026-11-25) REQ-007/009/010/011/012/013/027, NFR-007과 TC-292~300에 대해 다음을 확정한다. 모델의 분류는 A241이 지웠다. 심각도 표는 그대로다.

- 정한 것:
  - 분석기 팩마다 규칙 계열 표가 도구 finding의 기본 심각도(`info`~`high`, `critical` 제외)를 정한다.
  - 해석 역할이 다루지 못한 모든 도구 진단은 계획된 분류 slot이 묶음 단위로 모델에 보내 `problem`·`harmless`·`unclear`로 나눈다.
  - 분류 slot은 모듈 slice가 쓰고 남은 호출을 쓴다.
  - 이전의 "도구 finding은 모두 `low`"를 바꾼다. A37의 결정적 계획, A45의 slot 계획, A59의 출력 오류 처리, TC-102(도구별 finding 유지)는 유지한다.

- 근거:
  - 해석 역할(`review.interpret`) 한 번이 관찰 8개만 다루어 나머지 진단이 조치 항목에 오르지 못했다.
  - 표는 구조화 데이터(분석기 ID, envelope의 규칙 팩 ID·버전, 규칙 ID, 원시 등급)만 읽고 모델은 심각도를 정하지 않는다. 표에 없는 규칙, 표가 없는 분석기, 표의 규칙 팩 버전 목록에 없는 envelope은 `low`다. envelope의 규칙 팩 버전은 올리지 않았다. run 비교의 규칙 문맥(TC-104)이 그 버전에 묶여 있어 표만 바꿔도 이전 실행과의 비교가 끊기지 않게 하기 위해서다.
  - slot 수는 진단 수를 계획 때 알 수 없으므로 적격 소스 파일 수로만 정한다. 묶음 배정은 분석기 산출물이 정해진 뒤 실행 때 하고, 묶음이 없는 slot은 모델을 부르지 않는다.
  - 병합(`cross_tool`)은 분류 요청에만 쓰고 도구 finding은 도구마다 남긴다(TC-102).
  - 무해 판단은 도구 finding을 숨기지 않고 이유와 인용을 붙인다. 생성기 36부터 무해·반증 묶음의 진단과 기본 목록 AI 항목이 된 묶음의 진단은 참고로 접힌다. 접을 뿐 지우지 않으며 모든 결과는 한 번 펼치면 보인다(A143). 지지된 문제 묶음은 후보 `triage_N`이 되어 같은 slot의 verify가 검증하고, 반증된 묶음은 접힌 도구 진단의 반증 칸에 둔다. 도구 진단·모델 후보·검증 판정은 서로 다른 기록이고 관찰 ID로 연결된다.
  - 보고서의 분류 수(`code_review.diagnostic_triage`)는 보고서 자신의 관찰과, 수락되고 계보 검사를 통과한 기록의 구조화 필드에서 센다. 모델이 쓴 숫자는 쓰지 않는다.
  - 측정한 품질 향상은 모듈 slice가 호출 20회 안에서 모든 줄을 보낸 데서 나왔으므로, 분류가 그 몫을 먼저 쓰지 않게 했다.
  - 분류가 먼저 호출을 쓰던 가짜 upstream 실행(상한 20)에서는 slice가 하나도 들어가지 못했다(새로 보낸 줄 0). 바꾼 뒤에는 slice 5개(새 줄 441)와 분류 slot 1개가 들어갔다. 상한 99에서는 slice가 30개에서 41개로 늘고 분류한 진단이 851개에서 493개로 줄었다.
  - 발견 순위(PR 댓글, 요약의 우선순위, 보조 경로 발견 목록)는 검증 상태를 먼저 본다. 표가 도구 finding에 `high`를 줄 수 있게 되어, 심각도를 먼저 보면 미검토 도구 finding이 지지된 발견을 짧은 목록 밖으로 밀어내기 때문이다.
  - run 비교에서 두 쪽이 다른 표를 썼으면 도구 finding의 심각도 차이는 발견의 변경이 아니라 도구 문맥 차이 `tool:<analyzer>:severity_table` 하나로 보고한다. 위치·규칙·메시지가 같은 진단들의 원시 등급이 다르면 한 도구 finding은 그중 높은 기본 심각도를 쓴다.
- 대안:
  - 분류에 늘 최저 몫을 두는 안: slice가 다 들어가는 경우에도 slice를 줄여 모든 줄을 보내지 못하게 한다. 그래서 필요량이 남은 호출을 넘을 때만 호출 16회마다 분류 쌍 하나를 몫으로 뗀다(상한 20에서 한 쌍, 기본 99에서 다섯 쌍).
  - 심각도를 먼저 보는 발견 순위는 위 이유로 버렸다.
- 한계:
  - 위치·단위가 없거나 비밀값 선별이 보류한 파일의 진단, slot을 다 써서 남은 묶음은 분류하지 않고 한계 코드로 남는다. 깨끗하다고 보이지 않는다.
  - slice가 상한을 거의 다 쓰면(남은 호출이 둘 미만) 분류는 하나도 실행되지 않는다.
- 자세한 동작: [기본 심각도](ANALYZERS.md#기본-심각도) · [보고서](REPORT.md#도구-진단-분류)

**A62 — 시험·예제 등 배포 코드가 아닌 경로의 도구 진단은 기본 심각도를 낮추고 분류에서 뒤에 둔다.** (기록 2026-11-25) REQ-007/009/010/011/013, NFR-007과 TC-301~303에 대해 다음을 확정한다. A61의 기본 심각도 표를 보완한다. 분류 순서는 A241이 지웠다. 기본 심각도는 그대로다.

- 정한 것:
  - 도구 진단의 파일이 시험·예제·벤치마크·생성물·외부 코드 경로이면, 규칙 계열의 표 심각도를 그 계열의 "배포 코드가 아닌 경로" 등급으로 낮춘다.
  - 분류 묶음은 심각도가 높은 순 다음에 배포 코드의 묶음을 먼저 둔다.
  - 경로의 종류는 파일 경로만 보는 공용 규칙(`record.PathClass`) 하나가 정한다.

- 근거:
  - A61의 표는 경로를 보지 않았다. 실제 프로젝트 하나를 실제 모델로 돌려 독립 판정자가 분류 결정을 소스와 대조한 결과, 진단 대부분이 시험·예제 코드였고 기본 심각도가 배포 코드와 같았다([평가 결과](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#분류-묶음의-독립-판정)).
  - 도구 finding의 심각도와 분류 계획의 순서가 같은 경로 종류를 읽어야 한다. 보고서 생성기는 노드 설정이나 파일 머리의 생성 표지를 볼 수 없어 파일 경로만 쓴다.
  - 규칙 변경은 `severity_table`의 경로 규칙 버전으로 기록하고, run 비교는 그 값이 다르면 심각도 차이를 발견의 변경이 아니라 도구 문맥 차이 하나로 보고한다(A61의 run 비교 규칙). 표마다 버전을 올리는 대신 규칙 버전을 한곳에 둔 것은 모든 분석기 표를 건드리지 않기 위해서다.
  - 결정적 규칙만 더하고 검토 지침과 역할 계약은 바꾸지 않았다. 유료 회귀 실행 없이 모델 입력을 바꾸지 않기 위해서다.
  - 분류 계획의 slot 수와 작업 키, 묶음을 담는 한도, 요청의 `default_severity`는 그대로다. 담지 못한 묶음은 분류하지 않음으로 남는다.
- 대안:
  - 배포 코드가 아닌 경로의 진단을 모두 `info`로 내리는 안은 시험 코드의 동시성·널 역참조 같은 진짜 문제를 지나치게 숨겨 버렸다.
  - 벤치마크 디렉터리(`benchmark`·`benchmarks`·`benches`)를 기본 보조 경로 규칙(`DefaultSecondary`)에 넣는 안: 검토 우선순위와 범위 산출물(모델 입력의 순서)이 바뀐다. Go의 벤치마크는 `_test.go`라 시험 규칙이 이미 덮는다.
  - 시험 경로여도 도구 진단을 지우거나 접지 않는다.
- 한계:
  - 파일 경로 규칙은 배포 코드와 시험 코드를 완전히 가르지 않는다. 규칙이 시험으로 보지 않는 시험 보조 코드(규칙이 없는 이름의 시험 도구 디렉터리)는 배포 코드로 남고, 배포 코드가 `vendor`나 `gen`이라는 이름의 디렉터리에 있으면 낮아진다.
  - 시험 코드의 진짜 결함이 `low`로 보이는 것이 이 규칙의 비용이다. 진단은 접히지 않고 분류 몫의 뒤에서 처리된다. 분류 몫이 작으면(호출 상한 20에서 한 쌍) 그 몫이 배포 코드의 진단에 먼저 쓰인다.
  - 모델이 `unclear`로 남긴 시험 코드 진단을 모델이 판정하게 하려면 지침을 고쳐야 한다([로드맵](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/ROADMAP.md#분석-단계로-다시-세우기)).
- 자세한 동작: [기본 심각도(경로 규칙)](ANALYZERS.md#기본-심각도) · [보고서](REPORT.md#도구-진단-분류)

**A64 — 독립 검토 쌍을 함께 실행하되, 호출 상한의 판단은 계획 순서로 정한다.** (기록 2026-11-25) REQ-012/013/018/022, NFR-008/009/010과 TC-312~314에 대해 다음을 확정한다. 이 실행은 A241이 지웠다.

- 정한 것:
  - 전체 역할 다섯 개와 `review.scope`는 차례대로 실행한다.
  - 그 뒤 서로의 출력을 읽지 않는 단위(slice 쌍, `review.contract`, 분류 쌍)는 노드의 병렬도(기본 4)까지 함께 실행한다.
  - 호출 상한의 모든 판단은 계획 순서에서 앞선 단위의 호출만 세어 순차 실행과 같은 결론을 낸다.
  - 계수 파일과 승인 문턱(A37), 분류 몫(A45), 계획 순서(A61)는 유지한다.

- 근거:
  - slice가 많은 run은 모델 응답을 하나씩 기다리느라 대부분의 시간을 썼다. 요청 생성기·역할 계약 문자열·지침 팩은 바꾸지 않았으므로 모델 입력은 같다.
  - 판단은 앞선 단위의 호출과 자기 단위의 호출만 센다. 끝나지 않은 앞 단위에는 task 상한(쌍 6, `review.contract` 2, `record.TaskMaxCalls`)까지의 범위를 둔다. 범위 전체가 문턱의 한쪽에 있으면 바로 정하고, 걸쳐 있으면 기다린다. 계수는 상한을 넘는 호출을 거절하므로(`review_call_cap_exceeded`) 역할이 호출을 더 하도록 바뀌어도 가정이 조용히 깨지지 않는다.
  - 이 규칙은 앞 단위의 최종 호출 수로 내린 판단과 같다. 계획 순서에 대한 귀납으로 요청·응답·상태·보고서가 순차 실행과 같고 상한도 넘지 않으며, 가장 앞의 끝나지 않은 단위는 바로 정하므로 교착이 없다.
  - 결정 규칙의 상태(단위 목록, 끝난 단위, 대기 신호)는 attempt마다 하나이고 task context로만 전한다. 계수 파일의 읽기·쓰기와 판단은 한 잠금 아래에서 하고, 분류 몫을 정하는 첫 입장과 작업 사본 복원도 잠금으로 직렬화한다. 전역·프로세스 간 상태는 더하지 않았다. 서버의 task 상태 변경은 기존 잠금 순서(project → run → attempt → task)를 따라 run 행에서 차례로 처리되어 교착이 없다.
  - 기본 병렬도 4는 공급자 동시 요청(worker 수 × 4)과 OpenCode 프로세스 메모리를 작게 유지하는 값이다. 가짜 upstream(답마다 5초) 측정에서 상한 99의 검토 쌍 구간이 752초에서 264초로 줄었고, 상한 20은 상한 근처의 대기로 123초에서 76초로만 줄었다. 이보다 큰 기본값은 사용량 제한에 걸릴 가능성만 높인다.
  - 예산 relay는 요청을 하나씩 처리하고 relay 대기열에서 기다린 시간이 모델 제한시간을 쓰므로, 모델이 relay인 attempt는 병렬도 1로 실행한다. 에이전트 플래그(hello)의 relay와 서비스가 attempt마다 설정 파일에서 고르는 relay가 모두 해당한다. 서비스의 에이전트는 모델 플래그 없이 시작하므로 hello만 보면 이 경우를 놓친다. 유료 평가 실행은 이 경로라 직렬이다.
  - HTTP 429는 `model_rate_limited`로 해당 task를 실패시키고 다시 보내지 않는다. 그래서 재시도 폭주는 없다. 비용은 병렬도와 관계없이 같고 쓰는 속도만 빨라진다.
- 대안:
  - 실제로 쓴 호출만 세는 안은 완료 순서에 따라 승인되는 쌍이 달라져 버렸다.
  - 쌍마다 최악의 6회를 미리 떼어 두는 안은 순차 실행이 승인했을 쌍을 거절해 상한을 남겨 버렸다.
  - 쌍마다 고정 몫을 나눠 주는 안은 형식 복구가 몫 안에서 잘려 결과가 순차 실행과 달라져 버렸다.
- 한계:
  - 상한 근처에서 뒤 단위가 앞 단위를 기다리는 것이 이 규칙의 비용이다.
  - 병렬도를 높이면 사용량 제한(429)으로 실패하는 task가 늘 수 있다. 그런 실패는 실행 환경의 조건이라 순차 실행과 결과가 다를 수 있다. 그때는 병렬도를 낮춘다.
  - relay가 요청을 함께 처리할 때 장부의 상한과 사례별 귀속을 지키는 일은 [로드맵](ROADMAP.md#후속-선택-작업)에 있다.
  - 병렬도를 싣지 않은 hello는 1로 읽어 이전 worker와 같게 동작한다.
- 자세한 동작: [메모리 예약](EXECUTION.md) · [잠금 순서](ARCHITECTURE.md)

**A76 — 모델의 소스 탐색은 OpenCode 파일 도구가 아니라 플랫폼이 해석하는 단서 후속 조사로 한다.** (기록 2026-11-26) REQ-009/010/011/012/013/027, NFR-007/008과 TC-335~339에 대해 다음을 확정한다. 도구 반복을 막은 부분은 모델 직접 읽기(A85)가 대신했고, 단서 후속 조사는 A241이 지웠다. 단계의 모델은 A201의 도구로 읽는다.

- 정한 것:
  - 조사 역할이 후보와 함께 단서(최대 셋)를 남기면 플랫폼이 고정 스냅샷에서 가리키는 코드를 결정적으로 찾는다.
  - 조사마다 계획된 후속 조사 한 번이 그 코드를 보내 최종 후보를 받는다.
  - [로드맵](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/ROADMAP.md#분석-단계로-다시-세우기)의 후보 "모델의 읽기 전용 소스 탐색"을 구현한다. 비용과 계약에 관한 결정이다.

- 근거:
  - 도구 반복은 읽기 k번에 요청 k+1번이 들고 k를 미리 알 수 없다. 예산 relay가 요청마다 최악(입력·출력 한도 전체)으로 예약하므로 예약과 호출 상한의 계획이 그 상한에 묶인다. 단서 후속 조사는 단서를 남긴 조사 task마다 보통 요청 1번(복구나 재시도까지 2번)이고 계획 때 task로 정해져 상한의 승인 순서에 자리가 있다.
  - 도구 반복은 다섯 계약을 깬다. 단서 후속 조사는 요청을 플랫폼이 만들므로 다섯이 그대로다.
    - 한 메시지를 모아 받는 계약: 도구 호출은 `policy_blocked`다.
    - 요청 digest: 요청 하나가 호출 하나다.
    - 플랫폼이 발급하는 인용 ID: 모델이 연 파일의 줄에는 근거 ID가 없다.
    - 노출 기록: 보낸 것이 요청 전에 정해져야 한다.
    - 비밀값 선별: 모델이 고른 경로를 열기 전에 걸러야 한다.
  - 단서는 후보가 기대는 확인하지 않은 전제를 이어 읽는 수단이고 그 자체로 발견이 아니다. 그래서 후보를 가리키지 않는 단서는 빠진다(`review_lead_omitted`).
  - 정의 단서는 인용한 줄에서 실제로 부르는 대상에만 묶는다. 이름만 같은 다른 선언을 보내면 모델이 틀린 코드로 후보를 고치므로 찾지 못한 것으로 남긴다. 단서 계약 문장이 찾을 수 있는 것과 없는 것을 모델에 말한다.
  - 후속 조사는 후보를 지우지 않고 반박한다. 모델 판단 하나로 후보가 검증 없이 사라지면 LLM 서술이 결과를 정하기 때문이다. 반박한 후보는 그대로 verify로 가고, 반박 이유와 인용한 줄이 반대 근거로 실린다. 반박은 선언 전체인 찾은 발췌의 줄을 인용해야 한다(`lead_contest_evidence_not_resolved`).
  - 선언 전체가 한 창에 들지 않거나 조사 요청의 발췌와 겹치는 정의는 부분 창으로 보내고 요청·기록·지침 입력 설명에서 부분 창으로 표시한다. 보이지 않는 줄이 조건을 바꿀 수 있기 때문이다.
  - 생성 파일의 본문은 호출부 단서에서도 읽지 않고, 호출부 단서의 확장 읽기는 그 단서의 scan 한도(파일 80개·8 MiB)를 함께 쓴다.
- 대안: OpenCode 파일 도구로 모델이 직접 탐색하게 하는 안은 위의 비용·계약 문제로 버렸다. 조건과 비용을 계약 안에서 지키는 직접 읽기는 별도 결정(A85)이다.
- 한계:
  - Python·JavaScript 선언의 끝은 구문 분석이 아니라 토큰으로 정한다.
  - 단서 계약 문장이 말하는 찾을 수 있는 것(프로젝트 함수, 수신 타입이 정해진 메서드, 프로젝트 package로 가는 호출) 밖의 표준 라이브러리·외부 모듈·인터페이스·함수 값을 통한 호출은 찾지 못한다(`lead_definition_not_found`).
- 자세한 동작: [보고서](REPORT.md#단서-후속-조사)

**A77 — 단서 후속 조사는 뒤 작업 전부의 최대 호출이 남을 때만 실행하고, 실행되지 않은 것만으로 단계를 낮추지 않으며, 찾은 선언은 한 창이면 전체를 보낸다.** (기록 2026-11-26) REQ-009/012/013/018/027, NFR-007과 TC-335·336에 대해 다음을 확정한다. 입장 규칙은 A146이 대체했다. 후속 조사는 상한의 몫에서 센다. 이 후속 조사는 A241이 지웠다.

- 정한 것:
  - 후속 조사는 자기 두 호출 뒤에도 계획 순서에서 뒤에 오는 일 전부의 최대 호출이 남을 때만 입장한다(A146이 대체).
  - 입장 거절·읽을 것 없음은 단계·판정을 낮추지 않는다.
  - 찾은 선언은 한 창에 들고 조사 요청이 그 줄을 보내지 않았으면 전체를 보낸다.
  - A64의 결정 규칙, A37의 계수 파일, A61의 분류 몫은 유지한다.

- 근거:
  - 입장 예비를 slot마다 2회만 남기면 뒤 작업이 복구나 재시도를 쓸 때 후속 조사가 그 호출을 가져가 다른 task의 결과가 단서 없는 실행과 달라진다(package 12개의 호출 사슬, 상한 17·18, 모든 verify의 첫 답이 `model_output_invalid`일 때 확인). 최대 호출을 남기면 기존 검증·계약 후속 검토·slice·분류는 어떤 답이 와도 호출을 잃지 않는다. 계획된 줄을 덮는 일이 더 깊은 읽기보다 먼저다.
  - 전체 조사의 후속 조사는 `review.scope`보다 먼저 실행되므로 줄이 계획될 slot을 같은 계산(`scopeDoc`)으로 미리 구한다. 입력은 스냅샷, 수락된 조사 기록, 설정한 상한, 분석기 결과이고 후속 조사 기록은 입력이 아니다. 계산하지 못하면 계획된 slot마다 조사·검증의 최대 호출을 남긴다.
  - 입장 거절이나 찾을 단서 없음을 낮춤으로 세면 빠짐없이 끝난 검토 단계가 단서를 받았다는 이유만으로 `partial`이 된다(package 16개의 호출 사슬, 상한 16). 모델은 표준 라이브러리·외부 모듈·다른 package 타입의 메서드를 흔히 단서로 남기고 이것은 정적 연결로 찾을 수 없다. 가짜 upstream dry run에서 `no_leads_resolved`만으로 코드 분석 단계가 `partial`이 되었다. 이런 task는 성공이 아니라 `skipped_policy`와 이유로 남고 찾지 못한 단서는 이유별로 센다.
  - 상한이 거절한 후속 조사(`leads_not_admitted`)는 찾은 단서를 읽지 못한 것이라 "읽을 것이 없음"과 다르다. 단계·판정·AI 검토 상태와 역할의 분석 공백은 낮추지 않지만(`domain.SkipKeepsStage`) 보고서 요약의 성공하지 않은 작업 목록에는 이유와 함께 실린다.
  - 선언 창: 호출 연결은 24줄·1,500바이트를 넘는 Go 함수에 끝 반환 줄만 남기지만(계약 대조용) 단서의 창은 60줄·2,400바이트다. 요청은 어느 줄을 앞서 보냈는지 표시하지 않으므로 겹친 줄을 그대로 보내면 그 줄만 인용한 고침·반박이 새 줄 규칙으로 빠진다. 규칙을 설명하는 대신 겹친 줄을 보내지 않아 따를 필요가 없게 했다. 호출부와 Go 호출자 확장 창은 호출 줄을 하나라도 보냈으면 그 위치가 이미 요청에 있던 것이다(나머지만 보내면 호출 없는 조각이 호출부로 선다).
  - 고친 후보는 원래 후보의 인용을 모두 그 순서대로 앞에 두어야 한다. 보고서 발견의 위치는 첫 인용에서 오므로 순서가 바뀌면 발견이 원래 후보의 코드를 떠난다. 새 근거는 그 후보를 가리키는 단서의 선언 전체인 찾은 발췌 안에 있고 하나 이상이 조사 요청에 없던 줄이어야 한다. 이 규칙이 없으면 새 코드를 읽지 않고 후보의 글만 약하게 바꿔 verify에 보낼 수 있다. 새 근거 둘은 서로 다른 단서에서 올 수 있다(계약 문장·지침이 막지 않아 모델이 피할 수 없는 거부가 되기 때문이다). 원래 후보가 근거 여섯 개를 모두 썼어도 고칠 수 있도록 고친 후보만 8개까지 인용한다.
  - 고침 규칙을 어긴 결과는 복구 없이 그 결과만 빠지고 원래 후보가 그대로 검증되어 잃는 판정이 없다. 반박과 더한 후보는 빠지면 판정이나 후보를 잃으므로 복구를 거친다. 후보에는 심각도가 없어(verify가 정한다) 심각도 비교 규칙은 두지 않고, 기록의 `original`과 `record.LeadFollowupMatches`가 원래 글과 인용 규칙을 본다.
  - 호출부 창은 부르는 줄과 앞뒤 세 줄이라 앞쪽 검사가 창 밖에 있을 수 있고 반박은 그런 창 하나로도 선다. 창을 넓히면 요청마다 찾은 발췌가 커지고 `new_lines`가 늘므로 그대로 두고, verify의 감싼 선언 단계(`enclosingDeclarations`)를 반박이 인용한 찾은 발췌에도 적용한다.
- 대안:
  - 입장 예비를 slot마다 2회만 남긴다: 위 이유로 버렸다.
  - 계획 시점의 slot 수(최대 96·999)를 늘 남긴다: 거의 모든 프로젝트에서 전체 조사의 후속 조사를 막아 기능이 실행되지 않는다.
  - 인용 순서가 틀린 고침을 바로잡아 받는다: 모델의 답을 플랫폼이 고쳐 쓰는 것이다.
  - 입장 거절을 낮춤으로 센다: 위 이유로 버렸다.
  - 호출부 창을 넓힌다: 위 이유로 버렸다.
- 한계:
  - 이 예약은 후속 조사를 작은 프로젝트에서만 실행한다. scripted caller에서 기본 상한 99는 줄이 계획된 slot 11개까지 실행했고 23개부터는 하나도 실행하지 않았다. 상한 20은 slot 5개에서도 실행하지 않았다. 큰 프로젝트에서 쓰려면 줄이 계획된 slot의 조사·검증 최대 호출이 모두 들어가도록 상한을 올린다. 어느 경우든 slice 승인과 다른 task·단계 상태는 단서가 없을 때와 같았다.
  - 선언이 한 verify 단위를 넘으면 verify도 반박이 인용한 창만 본다.
- 자세한 동작: [구조](ARCHITECTURE.md#검토-대상이-없는-역할)

**A146 — 단서 후속 조사는 상한의 약 10분의 1을 자기 몫으로 받고(A77을 고친다), 호출부 단서는 선언 안의 줄과 호출 줄에서도 해석한다.** (기록 2026-12-12) REQ-009/012/013/018/027, NFR-007과 TC-1270~1276에 대해 다음을 확정한다. 이 후속 조사는 A241이 지웠다.

- 정한 것:
  - 후속 조사는 상한에서 따로 떼어 둔 몫(`record.LeadShare`)에서만 호출을 센다. 다른 모든 작업은 상한에서 몫을 뺀 만큼에서만 센다.
  - 후속 조사는 앞선 후속 조사가 쓴 몫에 자기 두 번을 더해 몫 안일 때 입장한다. 뒤 작업의 최대 호출은 따지지 않는다.
  - A64의 결정 규칙, A37의 계수 파일, A61의 분류 몫은 유지한다.

- 근거:
  - 여덟 실행에서 해석된 단서 8개가 모두 실행되지 못했다. A77의 규칙은 줄이 계획된 뒤의 slot마다 6회를 남기라고 하므로 뒤 slot이 열다섯 개를 넘는 계획(상한 99에서 뒤 slot 63개와 분류 24묶음이면 남길 호출이 525회)에서는 후속 조사가 입장할 수 없었다. 실제 후속 조사는 slot당 평균 2.3회쯤 쓴다.
  - 몫은 상한만의 함수다. 그래서 모든 판단이 계획 순서에서 앞선 단위의 호출만 세고(A64) 병렬 실행이 순차 실행과 같다. 후속 조사 호출을 다른 작업의 계수에서 빼므로 후속 조사 결과가 뒤 slice의 승인을 바꾸지 않고, 후속 조사를 켠 실행과 끈 실행에서 다른 작업의 결과가 같다(A77이 지키려던 것을 몫이 지킨다).
  - 값: 상한의 10분의 1을 2회(후속 조사 한 번)의 배수로 내리고 적어도 2회로 한다. 새 설정은 두지 않는다.
  - 상한에서 몫을 뺀 값이 전체 역할 상한 15회에 모자라면 몫을 두지 않는다. 상한 99회는 8회(4번분), 207회는 20회(10번분)이고, 상한 15·16회는 몫이 없어 후속 조사가 입장하지 못한다.
  - 상한은 어느 쪽 풀에서도 넘지 않는다. 후속 조사는 몫 이하, 다른 작업은 상한 − 몫 이하다.
  - 쓰지 않은 몫은 다른 작업에 돌려주지 않는다. 돌려주려면 뒤 후속 조사가 몫을 쓸지 먼저 알아야 하므로 계획 순서의 결정 규칙으로는 정할 수 없다. 대가로 후속 조사가 없거나 적게 쓴 실행에서 상한의 약 10분의 1이 쓰이지 않고, slice 수가 그만큼 준다(상한 20회에서 slice 쌍 하나).
  - 전체 조사의 후속 조사는 같은 몫에서 세고 전체 역할 상한 15회 안에서 verify의 3회를 남기는 기존 한도를 그대로 지킨다.
  - 호출부 단서가 선언 본문의 줄이나 호출 줄을 가리키는 것은 모델이 흔히 하는 인용이다(해석 못 한 단서 62개 가운데 22개). 선언 안의 줄은 그 함수의 호출부로, 호출만 하는 줄은 정의 단서로 읽고 그 표시는 새 필드 없이 `need`(모델의 값)와 목표의 `origin: context`로 남긴다. 부르지도 선언하지도 않는 줄은 모델의 오류로 남긴다.
  - 읽기 한도는 이름이 든 파일을 먼저 읽고, 이름이 든 파일이 읽히지 않고 남았을 때만 이유로 삼는다. 비밀 파일은 읽지 않고 이름 검색에만 바이트를 쓴다(닫힌 세계와 같다).
- 대안:
  - 후속 조사를 상한의 한 풀에서 세고 입장 문턱만 낮추는 안: 후속 조사가 쓴 호출이 뒤 slice의 호출을 줄이므로 순서에 따라 slice가 후속 조사와 경쟁하고, 뒤 작업이 복구를 쓰면 상한을 지킬 방법이 없다.
  - 쓰지 않은 몫을 돌려주는 안: 위 이유로 버렸다.
- 한계:
  - 호출부 단서의 선언 본문 줄은 Go와, 호출 연결이 선언에 묶는 언어에서만 해석된다. C·C++은 호출이 헤더 원형에 묶여 찾지 못한다.
  - 호출부를 찾았을 때 읽지 못한 보류 파일의 수는 기록에 남기지 않는다(기록에 둘 자리가 없다).
  - import 별칭을 거듭 다시 내보내 부르는 호출부는 이름이 없는 파일에 있어 읽기 한도가 먼저 찰 수 있다.

**A78 — 정의 단서는 단서 전용의 언어별 이름 찾기로 묶고, 읽지 못한 파일은 앵커 언어의 가시성 규칙이 허락할 때만 이유가 된다.** (기록 2026-11-27) REQ-009/010/011, NFR-009와 TC-340~351에 대해 다음을 확정한다. A76의 "호출 대상만 찾는다"를 여섯 언어로 넓힌 것이고, Go·Java의 정의 단서와 모든 호출부 단서는 그대로다. 이 단서는 A241이 지웠다.

- 정한 것:
  - Python·JavaScript·TypeScript·Rust·C·C++의 정의 단서는 공유 호출 연결(`sourceCalls`)이 아닌 단서 전용 층이 묶는다.
  - 찾지 못한 정의 단서가 읽지 못한 파일의 이유를 받는 것은, 앵커 언어의 가시성 규칙이 그 파일에 호출 이름의 정의를 허락할 때뿐이다.

- 근거:
  - 호출 연결은 계약 대조·문서 대조·호출부 단서가 함께 쓴다. 규칙을 넓히면 단서와 관계없는 요청이 바뀌므로 단서 전용 층을 따로 둔다. 단서를 묻지 않는 dry run의 요청 dump는 바뀌지 않는다.
  - 틀린 binding은 후속 조사가 틀린 코드로 후보를 반박하게 하므로, 정하지 못하면 묶지 않는다(`lead_ambiguous`, `lead_definition_not_found`). 선언의 일부를 전체로 표시하지 않고 부분 발췌로 보낸다. 이름 범위는 넓게 읽는다(넓은 범위는 묶지 않음으로 끝나고, 좁은 범위는 틀린 binding을 만든다).
  - 이름을 읽기만 하는 곳은 막지 않는다. 읽기는 binding을 바꾸지 않고, 막으면 콜백으로도 넘기는 export 함수가 정의로 서지 못한다. 대입·재선언·import만 막는다.
  - 읽지 못한 파일의 이유는 가시성 규칙이 정한다. 같은 디렉터리나 import 줄 규칙은 내장 이름의 호출에도 옆 파일의 보류를 이유로 붙였다. 언어가 정의하는 이름은 언어마다 160개 이하의 고정 목록이다. 새 이유 코드는 없다.
  - 닫힌 세계는 다른 소스가 그 이름을 선언하거나 쓰는지 보려고 앵커 언어의 스냅샷 소스를 모두 읽되 아무것도 보내지 않으므로 모델 입력의 경계는 그대로다. 보낼 수 없는 소스(범위 밖, PR 변경 밖, 부차 경로, 생성 파일)도 실행되거나 링크되는 코드라 정의로 센다. 읽지 못한 소스로 세면 변경하지 않은 C 소스 하나만으로 모든 헤더 원형 단서가 원형만 간다.
  - 보류 소스는 이름 검색에만 쓰고 그 이름이 든 것만 답을 막는다. 전부 막으면 보류 소스 하나가 그 언어의 모든 원형 단서를 원형만 보내게 한다. 바이트 검색은 온전한 단어로 한다(부분 문자열이면 `rate`가 `generate`에 들어 거의 모든 소스를 토큰으로 나눈다).
  - C·C++ 원형의 정의는 닫힌 세계가 답할 때만 정한다. 찾은 정의가 시험용 대역일 수 있고 빌드가 쓰는 정의가 모르는 소스에 있을 수 있기 때문이다. 그 정의와 헤더 원형은 한 binding의 두 목표(정의 먼저, 원형은 부분 발췌)이고 둘째 목표는 모호함을 만들지 않는다.
  - 헤더 앵커는 C++ 규칙(overload, 이름공간, 클래스)으로 읽는다. 어느 번역 단위가 포함하는지 모르므로 더 엄격한 쪽을 택하고, 포함된 헤더는 포함한 파일의 언어를 따른다. 시스템 include는 읽지 않고 읽기를 멈추지도 않는다.
  - 이름공간 범위의 선언 지정자 함수형 매크로(`API(int) foo(int x)`)를 형식의 일부로 읽는 이유는 DLL로 빌드하는 C 라이브러리가 공개 API 전체를 이렇게 선언하기 때문이다. 대문자 이름 관례를 표지로 쓴다.
  - 메서드 호출(`this`·`self`·클래스 이름)은 실행 때 그 이름에 답할 것이 클래스의 선언 하나뿐일 때만 묶는다. 하위 클래스 재정의, 인스턴스나 클래스에 하는 쓰기, 같은 이름의 다른 선언, 클래스를 고치는 코드가 답을 바꾸기 때문이다. 넓게 막는 것은 묶지 않음으로 끝난다.
  - 인스턴스에 이름을 계산해 쓰거나 합치는 것(`this[k] =`, `setattr(self, k, v)`)은 막지 않는다. 그것까지 막으면 옵션을 인스턴스에 복사하는 생성자가 하나라도 있는 프로젝트에서 메서드를 묶지 못한다. 이름을 계산한 `setattr`은 수신 값이 클래스로 보일 때만 막는다(정하지 못한 수신 값을 모두 막으면 직렬화기·ORM이 있는 프로젝트의 메서드가 하나도 묶이지 않는다).
  - Python 파일 수준의 동적 바인딩 확인은 이름을 읽지 않는 `self` 호출에 쓰지 않고, 앵커 파일의 `exec`·`eval`과 클래스 decorator도 메서드 규칙을 막지 않는다(막으면 다른 객체의 `__dict__`를 읽거나 decorator를 쓰는 프레임워크의 클래스가 모두 빠진다).
  - JavaScript·TypeScript는 정규식 리터럴과 JSX가 흔해서, 파일 전체를 읽지 않으면 그런 파일의 단서를 모두 버린다. 그래서 `/`와 `<`를 언어의 어휘 규칙으로 읽고, 나눗셈과 정규식을 가리지 못하면 파일을 읽지 않는다(나눗셈을 정규식으로 잘못 읽으면 그 줄의 대입을 숨겨 틀린 binding이 된다). 템플릿 `${…}`와 JSX `{…}` 식은 코드로 읽는다(불투명하게 두면 안의 호출·대입을 놓친다).
  - 해석기는 대상 프로젝트의 소스를 그대로 읽는다. review task의 panic은 worker가 task 실패(`handler_error`)로 바꾸지만 그 역할의 결과를 잃으므로, 새 토크나이저와 언어별 찾기마다 fuzz 대상을 두고(CI는 seed만 실행) 모든 fixture 파일의 모든 접두를 읽는 시험을 CI에서 돌린다.
  - 한 단서의 읽기는 번역 단위·다른 소스의 정의·import 따라가기를 단서마다 한 번 구해 나눠 쓴다. 호출 200개를 인용한 단서가 호출마다 같은 소스를 다시 읽으면 15초가 걸렸다. 한도는 확인마다 두므로 단서의 답이 앞 단서가 쓴 양에 달라지지 않는다.
- 대안:
  - 공유 호출 연결의 규칙을 넓힌다: 위 이유로 버렸다.
  - 보낼 수 없는 소스를 범위 밖으로 표시한다: 사용자가 쓸모없이 범위를 넓히므로 생성 파일(`lead_generated_file`)·크기(`lead_scan_limit`) 이유로 구별한다.
  - 따옴표 include를 경로 끝이 같은 다른 디렉터리에서 고른다: 빌드의 include 경로를 짐작하는 것이라 포함한 파일 옆에서만 찾는다.
  - 닫힌 세계에 가져오지 않은 submodule을 넣는다: 플랫폼이 가져오지 않으므로 `.gitmodules`가 있는 저장소는 모든 언어에서 이 확인을 잃는다.
  - 한도를 task 전체가 나눠 쓴다: 단서의 답이 앞 단서가 쓴 양에 달라진다.
  - 헤더 앵커를 C 규칙으로 읽는다: C++에서 포함될 때의 overload를 놓친다.
- 한계:
  - 메서드 규칙은 선언을 따르는 정의 찾기다. 상속한 메서드는 묶지 않고(`lead_definition_not_found`), 실행 때 인스턴스 속성이 메서드를 가리는 경우는 보지 못한다.
  - 보지 못하는 것: 클래스로 보이지 않는 수신 값에 하는 `setattr`, 다른 클래스의 static 메서드에 클래스를 `this`·`self`로 넘기는 호출, 속성 사전의 별칭·계산한 키, 문자열 더하기·식별자 escape·NFKC 철자·import 상수로 만든 이름, `mock.patch.object`, 프레임워크의 클래스 확장(`Job.extend`)과 객체 리터럴이 빌린 메서드, `exec`·`eval`이 실행하는 코드, 매크로가 만드는 C 정의.
  - C·C++: 시스템 헤더 이름공간으로 가는 인자 의존 찾기와 읽지 못한 따옴표 헤더가 둔 매크로·overload는 보지 못하고, 둘 다 대문자인 머리(`int API(x) FOO(int y)`)는 앞 이름의 선언으로 읽으며, K&R 정의는 읽지 않는다.
  - JSX 요소로 쓴 component(`<Card />`)는 그 이름의 호출로 세지 않는다.
  - 가져오지 않은 submodule, 따르지 않은 링크, 특수 파일 안의 정의는 보지 못한다. 한 언어의 소스가 64 MiB를 넘거나 한 확인이 토큰으로 나눌 소스가 200개를 넘으면 답하지 않는다(`lead_scan_limit`).

**A118 — 조사 분리, 관점별 두 번째 결함 탐색, 저장소 지도, 지침 보충은 각자의 스위치로 켜는 비교 후보이고, 넷을 끄면 계획과 모든 모델 요청이 이 기능 전과 바이트까지 같다.** (기록 2026-12-05) REQ-009/010/011/012/013/026/027, NFR-007/008/010에 대해 다음을 확정한다. 이 후보와 스위치는 A241이 지웠다.

- 정한 것:
  - 네 장치를 서로 독립인 기본 꺼짐 설정으로 둔다. 소유자가 새로 봉인할 분할에서 지금 동작과 이 후보 하나를 짝으로 재게 하기 위해서다.
  - 요구는 REQ-052, 수용 시험은 TC-850~869다([요구사항](REQUIREMENTS.md), [시험](TESTING.md)).
  - 계약과 비용에 관한 결정이다. 기본값은 [A121](DECISIONS.md)이 정했다.

- 근거:
  - 네 스위치(`agent.model.investigation_split`, `investigation_perspectives`, `repository_map`, `review_supplements`)는 직접 읽기 스위치(A85)와 같은 길로 전달된다. 계획(task 키)은 스위치와 무관하고 새 task를 만들지 않는다.
  - 조사 분리의 두 교환은 새 task가 아니라 같은 task·기록 안에 둔다. 계획이 설정에 따라 바뀌면 고정 스냅샷 재시도의 task 키가 어긋나고, 대조·probe를 읽는 곳(`review.contract`의 검증과 새 구현 근거 검사, `leadsCallLimit`, 보고서의 문서 대조, `review.scope`가 빼는 보낸 줄)이 모두 전체 조사 기록에 묶여 있다. 문서 검토의 `workflow_selection` 호출이 한 기록 안의 두 번째 호출의 선례다.
  - 문서 대조 교환에도 결함 탐색과 같은 코드 발췌를 보낸다. 로드맵의 완료 조건(문서 대조의 근거가 줄지 않는다) 때문이고, `review.contract`가 새 구현을 전체 조사 기록의 근거와 비교하므로 대조 호출이 보지 못한 발췌가 "이미 본 코드"가 되면 후속 검토가 그 계약을 풀지 못한다.
  - 결함 탐색 답에 실린 대조와 probe는 그 항목만 버리고 답을 받는다. 답 전체를 거부하면 결함 후보까지 잃는다. 문서 대조 교환이 실패해도 결함 탐색 결과로 task를 수락하고 한계를 남기며, 대조 없는 수락 계약은 수행이 아니라 미확인으로 보인다.
  - 관점 교환의 중복은 보고서의 같은 결함 접기(A108)와 같은 줄 기준(`record.NarrowedOverlap`)으로 verify 전에 뺀다. 조사 단계의 후보에는 분류가 없어(verify가 정한다) 줄 기준만 쓴다. 뺀 후보는 `dropped`에 남아 측정에서 셀 수 있다.
  - 목적 교환의 호출은 호출 상한(`max_calls`) 밖이고 교환마다 자기 몫 2회로만 묶는다(`record.IsPurposeTask`). 스위치를 켜도 같은 상한에서 slot·단서 후속 조사·문서 계약 후속 검토·분류 slot의 승인과 해석·verify의 자리가 끈 실행과 같아, 켜서 기본이 검토하던 것이 줄지 않는다.
  - 저장소 지도는 두 번째 해석기를 만들지 않는다. 파일·모듈·순서는 검토 코드 묶음(`codeGroupsFor`), 호출 관계는 단서 해석이 쓰는 호출 연결(`sourceCalls.from`)만 쓰고, 기호는 고정 키워드 표가 읽는다(이름을 정의에 묶지 않으므로 해석기가 아니다). 지도는 근거가 아니어서 인용할 수 없다.
  - 기존 지침 파일과 계약 문자열은 고치지 않는다. 새 파일은 스위치를 켠 요청에만 붙고 그 호출의 digest와 `pack_files`에 든다. 검토 기준은 계속 하나다(A52).
  - 기록 schema 판과 보고서 생성기 판(34)은 올리지 않고 migration도 없다. 새 필드는 선택 필드이고 이미 받던 입력의 기록·보고서는 그대로다.
- 대안:
  - 조사 분리를 새 task로 나눈다: 위 이유로 버렸다.
  - 문서 대조 호출에 코드 일부만 보낸다: 대조가 인용할 수 있는 구현이 줄고 후속 검토가 계약을 풀지 못한다.
  - 목적 호출을 먼저 상한에서 빼고 뒤의 필요를 보장한다: 목적 교환이 전체 조사 안에서 slot 계획보다 먼저 돌아 뒤의 필요를 최악으로 미리 잡아야 하므로, 상한이 묶일 때 목적 교환을 거의 보내지 못한다.
  - 상한을 목적 몫만큼 늘린다: 쓰지 않은 몫이 slot을 더 승인해 기본보다 더 검토하게 한다.
  - slot 조사에 분리와 관점 교환을 한다: slot마다 호출이 늘어 기본 상한 99에서 승인되는 slot이 약 절반이 된다(slot 30개면 최대 60회 추가).
  - 분류까지 맞춰 중복을 뺀다: 관점 교환의 후보를 모두 verify로 보내고 보고서의 접기에 맡겨야 하는데, 접기의 같은 범위 규칙과 verify 비용이 바뀌므로 생성기 결정이 필요하다. 측정에서 이 손실이 보이면 정한다.
  - 하지 않는 것: 새 task·역할·모델 도구, 두 번째 해석기, 진단 단서의 플랫폼 추적, verify·단서 후속 조사·분류·해석에 지도 싣기, 웹 화면에서 스위치 바꾸기, 역할 상한·후속 조사 입장·slot 계획 변경.
  - 조사 분리를 채택하면 `investigate.md`를 `investigate-defects.md`·`investigate-contracts.md` 둘로 바꾸고, 채택하지 않으면 두 파일을 지운다.
- 한계:
  - 결함 탐색에서 문서 대조가 빠지면 계약을 따라 진입점에서 결과까지 읽던 일이 사라져 문서와 다른 동작에서 나오던 후보가 줄 수 있다. 문서 대조 호출은 결함 후보를 모르므로 결함과 대조를 함께 볼 때 얻던 연결을 잃을 수 있다.
  - 관점 교환은 근거가 약한 후보를 늘려 verify 부담과 오탐을 늘릴 수 있다. 줄 기준만으로 중복을 빼므로 같은 좁힌 줄의 다른 분류 결함이 빠질 수 있다.
  - 지도는 보이지 않는 코드에 대한 추측 후보와 `inconclusive`를 늘리거나 기호를 근거처럼 다루게 할 수 있다. 남는 자리가 적은 요청에서는 실리지 않아 효과가 없을 수 있고, 지도가 단서로 내는 효과는 후속 조사가 실행될 때만 나타난다. Go의 같은 package 안 파일 사이 호출과 import 관계는 지도에 없다.
  - 지침 보충은 `inconclusive`를 줄이는 대신 근거가 약한 지지·기각을 늘릴 수 있고, 지침이 길어져 다른 지시가 묽어질 수 있다. 붙는 지침은 먼저 자리를 받아 상한 가까운 요청에서 발췌를 밀어낼 수 있다(한계 `review_supplements_trimmed_input`).
  - 목적 교환이 호출 상한 밖이라 상한이 작은 run에서도 보내지고, run의 모델 호출은 상한보다 많아야 4회 많다. 직접 읽기를 함께 켜면 교환마다 각자의 탐색 예산을 쓴다.

**A124 — 완전한 답 뒤의 글과 끝 닫는 괄호의 틀림만 있는 모델 답은 읽고, 읽은 호출에 흔적을 남긴다.** (기록 2026-12-07) REQ-010·011, NFR-007과 TC-352, TC-980~985에 대해 다음을 확정한다. 이 읽기는 A241이 지웠다.

- 정한 것: A80의 펜스 벗기기와 정규 JSON 읽기가 실패한 응답 가운데 다음을 읽는다.
  - 완전한 JSON 객체 하나 뒤에 글만 붙은 것.
  - 본문이 온전하고 끝 닫는 괄호 묶음만 틀린 것. 틀림은 삭제·삽입 수의 최소로 잰다.
  - 답 바로 뒤의 닫는 펜스 역따옴표나 홑따옴표 하나를 더한 것.
  - 읽은 호출은 `output_errors`·기록의 한계·보고서의 복구 호출 수로 흔적을 남긴다.

- 근거:
  - 자체 서빙 모델은 형식을 지키는 힘이 약하다. 한 분석에서 호출 99회 중 48회가 거부되었고 37회가 `output_not_json`이었으며, 거부마다 재시도 호출이 호출 상한에서 나갔다. 합성 회귀 집합의 답 79개 가운데 62개는 그대로 읽혔고, 8개는 완전한 답 뒤에 글이 붙었고 9개는 끝 닫는 괄호 묶음만 틀렸다. 본문 중간이 틀린 답과 답 앞에 글이 붙은 답은 없었다.
  - 읽는 것은 완전하고 하나로 정해지는 답뿐이다. 답 뒤의 글은 답 바깥이라 내용에 닿지 않고, 끝 닫는 괄호는 본문이 끝난 뒤의 묶음이라 값을 바꾸지 않는다. 읽은 결과는 역할 계약(알 수 없는 필드 거부, 필수 목록)과 원문 기준 출력 한도를 그대로 거치고, 거부되면 그 이유로 거부되며 복구 흔적은 남지 않는다.
  - 자체 서빙 모델의 두 번째 측정(답 147개)에서 그대로 읽히지 않은 47개를 처음 규칙은 32개, 이 규칙은 43개 읽었다([같은 답을 두 규칙에 다시 통과시킨 결과](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#같은-답을-두-규칙에-다시-통과시킨-결과)).
    - 처음 규칙(묶음을 통째로 버리고 다시 더하는 수로 재고 낱글자를 버리지 않음)으로 읽히지 않고 남는 15개의 모양은 다음과 같았다.
    - 마지막 묶음이 필요한 괄호보다 둘 많은 `]}}`(열린 것은 `{` 하나, 5개), 묶음 앞쪽에 하나 많은 `}]}}`(1개), 열지 않은 펜스를 닫는 역따옴표 1~3개(3개, 하나는 뒤에 빈 줄과 요약글), 뒤에 홑따옴표 하나(2개), 문자열 안에서 끝남(2개), 본문 중간의 구문 오류(1개), 추론 끝 표지와 둘째 완전한 답(1개).
    - `]}}` 모양은 앞의 79개에서 남는 하나와 같다.
    - 이 규칙이 읽지 않는 넷은 문자열 안에서 끝난 둘, 본문 중간의 오류, 둘째 답이다.
  - 고치는 괄호 수에 한도(삭제 2·삽입 2·합 3)를 둔 이유는 측정한 틀림이 하나 모자람, 하나·둘 남음, 종류가 다름이었기 때문이다. 종류가 틀린 괄호 뒤에 하나가 더 모자란 경우도 같은 끝맺음의 실수다.
  - 묶음의 틀림은 묶음을 필요한 괄호로 바꾸는 삭제와 삽입의 최소 수(정렬)로 잰다. "통째로 버리고 다시 더한다"로 세면 `]}}`가 `{`에서 3+1이 되어 읽히지 않지만 실제로는 삭제 둘이다.
  - 한도는 새로 읽는 모양(삭제 2·삽입 0)과 전부터 읽던 가장 틀린 모양(삭제 1·삽입 2)을 덮는 가장 작은 값이다. 결과는 늘 필요한 닫는 괄호 그대로다.
  - 그보다 많이 고쳐야 하는 응답은 구조가 상했고, 열린 컨테이너를 어떻게 닫을지는 읽기가 아니라 추측이다.
  - 답 바로 뒤의 낱글자 둘은 읽는다. 둘 다 글자 세 개 이하이고 답 바깥이라 둘째 답을 숨길 수 없다. 글이 이어지면 기존 글 검사를 그대로 거친다.
    - 연 적 없는 닫는 펜스: 역따옴표 1~3개다. 응답의 어느 줄도 펜스로 시작하지 않을 때만이고, 뒤에는 빈 줄로 시작하는 글만 허용한다.
    - 닫는 괄호 바로 뒤의 홑따옴표 하나: 뒤에 아무것도 없을 때만이다.
  - 둘째 답을 글로 오해하지 않도록 맨 JSON 뒤의 글은 빈 줄로 시작해야 하고 JSON을 잇는 문자로 시작하면 안 된다. 펜스 줄, `{`로 시작하는 줄, 객체를 열 수 있는 `{`, `"workspace_proof"`를 담으면 거부한다. 줄 하나만 바꾸면 `{"a":[1,2}` 뒤의 `b:3}}`를 글로 오해할 수 있기 때문이다.
  - A80의 펜스와 달리 글을 버리거나 괄호를 바꾸므로 흔적을 남긴다: `output_trailing_text_dropped`·`output_closers_repaired`(분류표의 "복구" 분류)와 기존 한계 `review_output_degraded`. 새 한계 코드와 새 기록 필드는 없다. 버린 글과 바꾼 괄호는 저장하지 않고 프롬프트·로그·보고서에 가지 않는다.
- 기각한 대안: 다음은 읽지 않고 거부한다. 이런 응답은 둘째 답이거나 값이 끝나지 않아 고치는 일이 추측이 된다. 열린 컨테이너를 추측으로 닫는 일반 복구는 하지 않는다.
  - 답 앞의 글, 펜스 블록 둘, 첫 객체 뒤의 둘째 객체, `json` 아닌 펜스 표지, 닫히지 않은 펜스, 펜스 안의 글.
  - 본문 중간의 오류, 문자열 안이나 쉼표 뒤에서 끝난 응답, 한도를 넘는 고침(삭제 3 이상·삽입 3 이상·합 4 이상).
  - 추론 끝 표지 뒤의 둘째 답, 역따옴표 4개 이상이나 빈 줄 뒤 펜스, 홑따옴표 뒤에 글이 이어지는 응답.
  - 출력 한도에서 잘린 호출(`model_output_incomplete`).
- 한계:
  - 틀린 괄호가 본문 안쪽의 실수였다면 쌓인 순서대로 닫은 결과가 모델이 뜻한 구조와 다를 수 있다. 역할 계약을 거치므로 맞지 않는 구조는 거부되지만 맞는 다른 구조는 가려내지 못한다.
  - 정렬로 재므로 필요한 괄호가 한두 개 더 있어야 하는 묶음에 제자리의 괄호가 하나 있으면 읽는다(삽입 2). 그 괄호를 모델이 다른 컨테이너에 썼을 수 있고 읽은 구조는 모델이 뜻한 것과 다를 수 있다. 역할 계약이 맞지 않는 구조는 거른다.
  - 버린 낱글자가 정말 닫는 펜스·따옴표인지, 모델이 쓰다 만 다른 글자인지는 알 수 없다. 읽은 답은 완전하고 글자 수가 셋 이하라는 점에만 근거한다.
  - 한 멤버를 온전히 쓰고 깨끗하게 멈췄으나 닫는 괄호가 둘 이하로 모자란 답(`…],"limits":["x"]`)은 닫아서 읽는다. 그 뒤에 모델이 쓰려던 것은 알 수 없다.
  - 이 위험은 호출의 흔적과 보고서 수로만 드러나며, 복구한 호출이 얼마나 되는지는 실행 기록에서 센다. 검토 지침은 바꾸지 않았다.
  - 두 객체 schema가 `additionalProperties: false`라서 `output_recovered`·`recovered_calls`가 없던 이전 실행 파일은 복구한 호출이 있는 보고서 리비전을 열지 못한다. 보고서 생성기 판은 올리지 않았다.
  - 연결 확인(`codeye model probe`)도 같은 읽기를 쓰므로 복구한 답은 확인을 통과한다.
- 자세한 동작: [AI 검토 상태](REPORT.md#ai-검토-상태) · [운영](OPERATIONS.md#같은-schema의-이전-빌드로-되돌릴-때)

**A125 — 설정 파일에 등록한 모델도 OpenCode 2.x에서 검증한 패키지로 직접 읽고, 도구 호출이 되지 않는 모델은 연결 확인이 알린다.** (기록 2026-12-08) REQ-026·027, NFR-007·010과 TC-990~994에 대해 다음을 확정한다. 직접 읽기는 A241이 지웠다. 연결 확인이 도구 호출을 보는 부분은 그대로다.

- 정한 것:
  - 설정 파일에서 고른 모델의 조사·검증 호출이 패키지(`@ai-sdk/openai-compatible`·`@ai-sdk/openai`·`@ai-sdk/anthropic`)와 OpenCode 2.x 조건을 채우면 플랫폼의 읽기 도구를 받는다.
  - 이 범위에서 A85의 "확인하지 않은 종류는 설정 오류", A122의 "도구는 항상 끈다", A123의 "설정 파일의 일반 모델은 계속 탐색할 수 없다"를 대신한다.
  - 직접 읽지 않는 호출의 요청은 바뀌지 않는다. 평가기의 직접 모델 실행은 이 설정 파일 모델의 직접 읽기를 A126에서 켠다.

- 근거:
  - 흔한 설치는 자체 서빙 모델을 설정 파일에서 가져와 직접 읽기를 쓸 수 없었다. 세 패키지를 설정 파일 항목으로 OpenCode 2.4.5와 가짜 upstream에서 확인했고(chat completions `tool_calls`, Responses, Messages), 확인한 것만 허용한다.
  - 도구는 다른 종류와 같은 길(`mcp.codeye`, `codeye_*`만 허용)로 가고 모델 항목은 그 호출에서만 도구 호출을 선언한다. 파일의 `mcp`·권한·플러그인은 읽지 않아 A122의 보장(파일 수정 없음, 다른 도구·웹·쓰기 없음)이 그대로다.
  - 판은 `--version`을 불러야 알므로 설정 검사는 패키지만 보고 호출은 판을 안 뒤, 실행기는 마지막으로 같은 조건을 본다. 1.x는 확인하지 않아 거절한다.
  - 도구 호출이 안 되는 모델은 연결 확인이 도구 왕복 호출을 더해 알린다. 판정은 도구 서버가 서빙한 범위로 하고 모델의 말은 쓰지 않는다.
- 대안:
  - 번들 패키지를 모두 허용하는 안: 확인하지 않은 선로라 이유를 밝혀 거절한다.
  - 도구가 안 되면 직접 읽기 없이 보내는 안: 조용한 대체를 하지 않는다. 호출은 자기 이유로 실패하거나 도구 호출 0으로 기록된다.
  - 도구 왕복 실패로 연결 확인을 실패시키는 안: 직접 읽기 없이는 쓸 모델이므로 `verified`와 종료 코드는 평범한 답만 따른다.
- 한계:
  - 파일의 `limit.context`는 그대로 가서 작은 컨텍스트의 모델은 탐색 중 압축될 수 있다.
  - 새 한계 코드는 없다. 도구를 부르지 않은 호출은 기록에 `turns` 1 이상·빈 `tool_calls`로, 보고서에는 호출 수만 세고 도구 호출 0으로 보인다. 도구 왕복 결과는 `up`·`model probe` 출력에만 있고(`--json`의 `explore_check`는 계약 밖의 진단) 확인하지 못한 왕복은 `not_checked`로 보여 기록되지 않은 것으로 다룬다.
  - 도구 왕복은 모델 전체 설정의 모델로 하며 역할별 모델은 확인하지 않는다. 운영자 화면의 연결 확인은 도구 왕복을 하지 않아 그 기록만으로는 직접 읽기 확인이 끝나지 않는다.
- 자세한 동작: [설정 파일의 등록 모델](REVIEW.md#설정-파일의-등록-모델) · [운영](OPERATIONS.md)

**A127 — 확인값 포장 없이 결과 객체만 돌려준 답은 그 원인(`output_envelope_missing`)으로 기록하고, 복구 요청이 그 잘못을 지목한다.** (기록 2026-12-08) REQ-010·011, NFR-007과 TC-996·TC-997에 대해 다음을 확정한다. 이 읽기는 A241이 지웠다.

- 정한 것:
  - 답이 JSON 객체 하나인데 `workspace_proof`도 `result`도 없으면(요청한 결과 객체만 돌려준 답) `output_envelope_missing`(무결성)이다. 전에는 `output_not_json`으로 남았고, 복구 요청은 그것이 JSON이 아니었다고만 말했다.
  - 답은 여전히 거부한다. 확인값을 채우거나 결과 객체를 포장 없이 받지 않는다. 확인값 불일치(`workspace_unreachable`)의 뜻도 바뀌지 않는다.
  - 직접 읽는 호출의 요청 끝 문장은 마지막 메시지가 `workspace_proof`와 `result`를 모두 가진 JSON 객체 하나여야 한다고 쓴다.

- 근거:
  - 직접 읽지 않는 호출과 읽는 호출은 첨부(`identity.txt`)·OpenCode 인자·역할 지침이 같고 메시지의 끝 문장만 다르다. 읽는 호출은 "마지막 메시지는 그 JSON 객체여야 한다"고만 써서, "그 JSON 객체"가 앞 문장의 포장 객체인지 요청한 결과 객체인지 가려지지 않았다. 도구를 선언한 호출에서만 결과 객체만 돌려주는 답이 나타난 것과 맞는 읽기다.
  - 거부 원인을 기록에 바로 남기면 JSON이 아니어서 거부된 답과 포장을 빠뜨린 답을 가를 수 있고, 복구 요청은 JSON이었다는 사실과 고치는 방법(같은 결과를 `result`에 넣고 `identity.txt`의 값을 `workspace_proof`에 적는다)을 말할 수 있다.
  - 호출 방식과 지침 묶음은 바뀌지 않으므로 검토 지침의 버전·digest도 그대로다.
- 대안:
  - 포장 없는 결과 객체를 받는 안: 확인값은 이 호출과 이 입력에 묶은 무결성 검사이므로 채우거나 건너뛰지 않는다.
  - 지침 묶음(`prompts/review/`)에 포장 문장을 더하는 안: 도구를 선언하지 않은 호출에서는 같은 현상이 없었고 원인이 요청의 끝 문장에 있어, 모든 호출의 digest를 바꾸는 쪽을 택하지 않았다.
  - 같은 `output_not_json`에 설명만 더하는 안: 기록이 원인을 말하지 못한다.
- 한계:
  - 현상과 바꾼 뒤의 재실행은 [도구를 선언한 호출의 답 모양](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#도구를-선언한-호출의-답-모양)과 [바꾼 뒤의 재실행](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#포장-없는-답의-기록과-재시도-요청을-바꾼-뒤의-재실행)에 있다.
  - 요청 크기 어림(`fits`)은 이 복구 문장의 길이를 따로 세지 않는다. 문장은 복구 요청 몫으로 남겨 둔 여유 안에 들어가지만, 그 여유를 다른 복구 내용이 거의 다 쓴 요청은 이 문장 때문에 `review_input_too_large`로 끝날 수 있다.
  - `workspace_proof`나 `result` 중 하나라도 있는 답이 틀린 경우는 이전 그대로(`output_not_json` 또는 `workspace_unreachable`)다.

**A133 — 검토 단계의 지침은 같은 세 부분(단계의 작동, 집중할 일, 결과 내기)으로 쓰고, 결과 내기는 그 단계의 검사가 쓰는 거부 코드를 이름으로 적는다.** (기록 2026-12-09) REQ-010·011·027·052와 TC-1090에 대해 다음을 확정한다. 이 지침은 A241이 지웠다.

- 검토 지침 2.15.0의 다음 파일은 `## 단계의 작동`, `## 집중할 일`, `## 결과 내기`를 이 순서로 한 번씩 갖는다.
  - 공통 지침 `00-core.md`, 역할 지침 여덟.
  - 조사 분리 세 파일(`investigate-defects.md`·`investigate-contracts.md`·`investigate-perspectives.md`).
  - 직접 읽기 `exploration.md`, 변경 `change.md`.
- 세 부분의 내용:
  - 단계의 작동: 받는 입력, 플랫폼이 정하는 것, 복구가 어떻게 오는지.
  - 집중할 일: 그 단계에서 볼 것과 하지 않을 것.
  - 결과 내기: 필드의 뜻, 개수와 인용의 한계, 어기면 받는 거부 코드.
- 여러 단계에 같은 규칙은 공통 지침에 한 번만 둔다: 포장(`workspace_proof`·`result`), 인용, 실행 주장, 복구 범위.
- JSON 골격은 지금처럼 Go 계약 문장에만 있다. 지침 파일은 필드 이름과 거부 코드를 정확히 적지만 JSON 리터럴을 다시 싣지 않는다.
- 플랫폼에 대한 문장은 코드(`internal/worker/review`의 검사)에 맞췄다. 바뀐 문장:
  - 조사·해석·단서 후보의 `mechanism`은 필수다(`mechanism_missing`). 선택은 분류(triage)의 문제 항목뿐이다.
  - 환경·해석은 항목이 하나 이상 있어야 한다(`no_items`). 이전 공통 지침의 "결과가 없으면 빈 목록"은 이 두 역할에서 틀렸다.
  - 영역 지침이 존재하지 않는 출력 필드를 이름으로 들던 문장을 역할 계약을 가리키는 문장으로 바꿨다.
  - verify의 심각도를 [보고서의 심각도](REPORT.md) 기준(high·medium·low·info)으로 적었다. 공통 지침의 "심각도를 다시 정하지 않는다"는 도구 진단의 기본 심각도에 대한 문장으로 좁혔다.
  - 과거형 실행 동사가 코드 흐름 설명에서도 `execution_claim`으로 거부된다는 점을 적었다.

- 근거:
  - 이전 역할 지침은 파일마다 순서와 깊이가 달랐다. 거부 코드는 대개 적혀 있지 않아, 중형 모델은 복구 요청을 받고서야 규칙을 알았다. 거부 코드를 단계 안에 적으면 첫 답에서 지킬 수 있고, 복구 요청의 코드와 지침의 문장이 같은 이름으로 이어진다.
  - 같은 제목은 단계를 넘나드는 사람과 모델이 같은 자리에서 같은 종류의 규칙을 찾게 한다. 시험(`TestStageInstructionsHaveThreeParts`)이 제목을 고정한다.
  - 조사 분리 세 파일은 `investigate.md`의 문단을 그대로 나눠 가지므로(TC-857) 함께 다시 썼다.
- 대안:
  - JSON 골격을 지침에 다시 싣는 안: Go 계약 문장과 두 벌이 되고, 크기 예산이 가장 빠듯한 조사 요청이 더 커진다.
  - 보충 지침 다섯(`repository-map.md`·`diagnostic-cause.md`·`snapshot-answers.md`·`leads-conditions.md`·`contract-comparison.md`)도 세 부분으로 바꾸는 안: 단계가 아니라 한 단계에 붙는 짧은 보충이라 제목이 오히려 길이만 늘린다. 그대로 두었다.
- 한계:
  - 역할마다 받는 지침 바이트가 늘었다. Go 하나를 고른 팩 텍스트(공통·역할·영역·언어, 계약 문장 제외)의 바이트는 다음과 같다. 여섯 언어를 모두 고르면 각 행에 9,386바이트가 더해지고, 차이는 같다.

    | 역할 | 2.14.0 | 2.15.0 | 차이 |
    |---|---:|---:|---:|
    | environment | 8,770 | 9,216 | +446 |
    | documents | 11,835 | 12,223 | +388 |
    | investigate | 11,690 | 11,819 | +129 |
    | interpret | 8,747 | 9,501 | +754 |
    | leads | 10,020 | 11,219 | +1,199 |
    | triage | 12,053 | 12,550 | +497 |
    | verify | 11,064 | 12,513 | +1,449 |
    | contract | 9,550 | 10,114 | +564 |

  - 크기의 최악 경우:
    - 최소 예산의 합성 최악 입력에서 verify가 보내는 후보가 6개 중 5개에서 4개로 줄었다. 나머지는 `unreviewed`(`verification_budget_exceeded`)다.
    - 최소 요청 바이트에 기본 출력 토큰을 짝지은 경우는 6개 중 2개로 그대로다.
    - 여섯 언어를 모두 고른 최소 예산의 전체 조사는 발췌가 10개(9,990바이트)에서 9개(9,396바이트)로 줄었다.
    - 모든 언어의 기본 예산 최악 경우(`TestReviewRequestSizeWorstCaseAllLanguages` 첫 경우)는 조사 발췌가 19개에서 18개로 줄었다.
    - 같은 짝에서 Go 하나의 전체 조사 요청은 여유가 거의 없다. 공통·조사·영역 지침의 합이 10,213바이트에서 통과하고 10,288바이트에서 실패함을 쟀다. 약 75바이트만 더 커져도 `TestReviewRequestSizeWorstCase/40000-0`이 `review_input_too_large`로 실패한다. 그래서 조사 지침은 거의 늘지 않게 줄여 썼다. 이 자리에 규칙을 더하려면 예산을 바꾸거나 다른 문장을 줄여야 한다.
    - 여섯 생태계가 모두 범위에 있으면 이 짝의 전체 조사는 2.14.0에서도 2.15.0에서도 `review_input_too_large`다.
  - 실제 모델 회귀 실행에서 차단 조건이 나오지 않았다([평가 결과](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#단계별-지침-개정의-회귀-실행검토-지침-2150-2026-12-09)).
  - 스위치를 끈 요청의 바이트도 바뀌었다. 고정 digest(`testdata/request-digests.json`)와 Go 입력 고정값(`TestGoReviewInputsUnchanged`)은 지침 부분만 새로 고정했고, 입력 부분의 digest는 그대로다.

**A63 — 검토 대상은 배포 코드이고, 판단 불가는 입력에 없는 것을 이름으로 적으며, 한 묶음은 부분마다 분류할 수 있다.** (기록 2026-11-25) REQ-009/010/011/012/013, NFR-007과 TC-307~311에 대해 다음을 확정한다. 도구 진단 분류의 출력 오류 처리와 분류 순서는 이 결정이 바꾼다(A59·A61·A62). 이 검토는 A241이 지웠다.

- 정한 것:
  - 조사·검증 후보는 배포 코드의 결함으로 한정한다. 그 경로만 인용한 후보는 검증하지 않고 따로 센다.
  - 분류의 판단 불가 답은 입력에 없는 것을 이름으로 적게 한다.
  - 한 묶음의 진단을 부분마다 분류할 수 있게 한다.

- 근거:
  - 실제 모델로 잰 집계에서 모델 발견 일부가 시험·예제 코드의 것이었고 검증 호출과 후보 자리를 차지하며 보고서를 흐렸다.
  - 입력에 판단할 코드가 있는데도 판단 불가로 답한 묶음이 있었다. 그래서 `unclear` 답은 `missing`에 입력에 없는 것을 하나씩 적게 하고, 플랫폼이 정확히 확인할 수 있는 경우(Go의 같은 디렉터리·package 최상위 선언 하나)만 형식 오류로 되돌린다. 복구 뒤에도 같은 답이면 그 답을 모델의 답으로 남기고 한계 `triage_unclear_definition_in_request`를 붙인다. 형식 오류가 단계를 잃게 하지 않는다는 규칙을 따라 아무것도 빼지 않는다.
  - 문제 묶음 하나가 같은 규칙의 무해한 진단을 함께 문제로 게시했다. 부분 분류는 묶음 구조(기록 schema 0.7·0.8)를 바꾸지 않고 부분마다 묶음 하나를 저장해, 모든 진단이 정확히 한 묶음에 속하게 한다.
  - 경로 규칙은 확실한 것만 센다. 이 규칙은 후보를 검증에서 빼므로 틀리면 배포 코드를 가린다. 소스 트리 안의 `test`·`demo`·`gen`·`build` 같은 이름은 배포 코드로 둔다.
  - 시험·예제 경로의 진단도 모델이 분류한다. 측정한 17건은 모두 무해했지만 실패해야 할 단언을 가리는 버린 오류 같은 시험 코드의 진짜 문제는 일반 규칙으로 판정해야 한다.
  - "값을 대입하고 쓰지 않음" 계열 진단은 알려진 결함 위에 있었고, 분류 답이 함수와 기호를 맞게 짚고도 영향 서술이 틀려 결함이 보고되지 않았다. 요청에 `rule_families`를 싣고 지침이 짝에서 쓰였어야 할 자리를 찾아 구체적 입력과 결과로 적게 한다. 서술의 규칙이라 플랫폼은 내용을 검사하지 않는다.
  - 보고서는 그 후보를 지우지 않는다. 기존의 예제·시험 경로 접힘에 고정 문구로 싣고 수를 적되 조치 항목·미확정 후보·우선순위·PR 댓글 목록에는 넣지 않는다. 모델이 낸 것을 숨기지 않기 위해서다.
  - 배포 코드가 없는 검토 범위(예제만 있는 저장소, 시험만 바꾼 PR)에서는 그 코드가 대상이므로 아무것도 가리지 않는다. 이 조건은 한 함수(`record.ShippedSourceIn`)가 정해 워커·기록 검증·보고서가 같은 값을 얻는다.
- 대안:
  - 형식 오류로 복구를 부르는 안: 호출 상한이 모듈 slice의 몫이어서 버렸다.
  - 후보를 검증 없이 `test_gap`으로 게시하는 안: 범주는 verify 판정이 정하므로 모델의 범주를 플랫폼이 만들게 된다. 덮지 않는 배포 코드를 인용하는 `test_gap` 관찰은 그대로 후보다.
  - 검증은 하되 조치 항목에서만 빼는 안: 측정한 검증 호출·자리 비용이 그대로 남는다.
  - 시험·예제 경로의 묶음을 분류하지 않는 안: 위의 이유로 버렸다.
  - 계획에서 묶음을 더 잘게 나누거나 진단마다 묶음을 두는 안: 같은 함수 안의 두 진단은 나눌 수 없고(단위 경계는 휴리스틱) 묶음당 출력 한도 가정과 요청의 묶음 수를 넘는다.
  - `unclear` 확인을 다른 언어까지 넓히는 안: 선언 이름 색인을 정확히 만들 수 없다.
- 한계:
  - 소스 트리 안의 시험 보조 코드는 배포 코드로 남아 검증되고, 소스 트리 밖의 `examples/`·`tests/`·`benchmarks/`·`vendor` 아래 배포 코드의 후보는 검증 없이 부차 목록에만 남는다.
  - Go 정의 확인은 같은 디렉터리·package의 전체 선언이 요청의 단위에 있을 때만 잡는다. 빌드 조건이 붙은 파일은 색인하지 않고 메서드·한정 이름·여러 선언은 확인하지 않는다.
  - 부분 답은 묶음당 출력 토큰 가정(1,024)을 넘길 수 있고 잘린 답은 `output_not_json` 재시도가 받는다.
  - `candidate_not_shipped` 한계를 가진 검증 기록은 이전 decoder가 읽지 못할 수 있다. 같은 서비스의 워커와 보고서 생성기가 함께 나가므로 새 decoder가 이전 기록을 읽는지만 본다.
- 자세한 동작: [경로 종류 규칙](ANALYZERS.md#기본-심각도) · [예제·시험 경로 후보의 보고](REPORT.md#도구-진단-분류)

**A65 — 해석 요청은 분류와 같은 우선순위로 관찰을 고르고, 배포 코드가 아닌 경로의 진단에 대한 해석 가설은 조치 항목이 아니다.** (기록 2026-11-25) REQ-009/010/011/012/013, NFR-006/007과 TC-315~317에 대해 다음을 확정한다. 이 해석 요청은 A241이 지웠다.

- 정한 것:
  - 해석 요청의 관찰은 도구 진단 분류가 묶음을 줄 세우는 비교 하나로 고른다. 배포 코드가 먼저다.
  - 가설의 관찰과 근거가 모두 배포 코드가 아닌 경로에 있는 해석 가설은 검증은 거치되 조치 항목·판정·우선순위에는 넣지 않는다.
  - 조사 후보에 쓰는 같은 기준(A63)을 해석 가설에 적용하고, 분류 순서(A62)를 해석 요청의 관찰 선택에도 쓴다.

- 근거:
  - 실제 모델로 잰 집계에서 게시된 모델 발견 중 시험 파일에 관한 것이 모두 해석 역할에서 나왔다. 해석 요청이 관찰 8개를 경로 순으로 골라 시험 파일의 진단이 먼저 해석·검증되어 `supported` 가설이 되었고 배포 코드의 진단은 분류를 기다렸다.
  - 선택과 계획의 정렬이 같은 함수를 쓰므로 두 역할이 모든 진단을 한 번만 다루고 하나도 빠지지 않는다. 관찰의 한도(8)와 줄 창(4)·요청 필드는 그대로이고 지침도 바꾸지 않는다.
  - 보고서는 지지된 가설도 경로 휴리스틱(`productLocation`)으로만 가려, 확실한 경로 규칙(`PathClass`)과 달랐다. 소스 트리 밖 `benchmarks/`·`example/`, 다른 언어의 시험 파일이 그런 경우다.
  - 요약의 조치 항목 수·판정·우선순위·PR 댓글 목록은 이 휴리스틱도 쓰지 않아, 시험 파일의 지지된 가설이 판정을 올리고 우선순위를 차지할 수 있었다.
  - 가설을 한계 `hypothesis_not_shipped`로 표시하고 기존 한계 코드 방식을 따른다. 결정은 가설 자신의 관찰·인용에서 보고서가 다시 정하고, 검증이 더한 근거나 호출자 확장은 쓰지 않는다. 확장이 배포 코드여도 가설이 무엇에 대한 것인지를 바꾸지 않기 때문이다.
  - 분류 문제 후보(`triage_N`)는 이 결정을 받지 않는다. 시험 코드 진단에도 진짜 문제(실패해야 할 단언을 가리는 버린 오류)가 있을 수 있어 분류가 낮은 우선순위로 묻고 지지되면 조치 항목이 된다.
  - 제품이 OpenCode를 실행할 때 실행기는 환경을 처음부터 만들고 `HOME`·`TMPDIR`을 실행별 디렉터리로 둔다. 가짜 upstream smoke 전체와 `codeye tools`는 사용자 홈의 OpenCode 상태 두 곳을 열지 않는다(그 갱신은 같은 머신의 별도 `opencode serve`가 낸 것). 그래서 제품은 바꾸지 않았다.
- 대안:
  - 가설을 검증에서 빼는 안: 같은 verify 호출에 함께 실려 호출이 줄지 않고 모델 판정이라는 정보를 잃는다.
  - 가설을 지우는 안: 모델이 낸 것을 숨기지 않는다는 규칙에 어긋난다.
  - 카드에서만 빼고 요약 수는 두는 안: 시험 파일의 가설로 판정이 `attention_required`가 되는 문제가 남는다.
  - 새 보고서 필드를 두는 안: schema만 키운다.
  - 관찰을 묶음으로 키워 정렬하는 안: 묶음 단위는 파일이 아니라 검토 단위이고 위치 없는 관찰은 묶음이 없다.
  - 실행별 `XDG_*`를 따로 두는 안: Linux에서 `HOME` 기본값과 같은 경로라 효과가 없다.
- 한계:
  - 해석 지침은 관찰의 경로 종류를 모르므로 시험 파일의 가설을 덜 내게 하는 개정은 하지 않았다.
  - 확실하지 않은 경로(소스 트리 안의 `test` 디렉터리 등)는 배포 코드로 남아 그 가설은 조치 항목이 될 수 있다.
  - 이 한계가 없는 이전 리비전의 `hypothesis_not_shipped` 문자열은 모델 문장일 수 있어, 읽을 때 뺀 뒤 검증한다(Go 판독기와 웹 파서가 같은 표를 쓴다).
  - OpenCode 상태 격리는 Linux의 OpenCode 1.19.6에서 추적한 것이다. `codeye doctor`도 같은 탐지 코드를 거친다.
- 자세한 동작: [보고서의 예제·시험 경로 항목](REPORT.md#도구-진단-분류) · [실행기의 환경](EXECUTION.md)

**A109 — PR 실행의 AI 검토는 노드가 계산한 변경 지도·지운 줄과 PR 설명을 받고, 그 밖의 요청은 바이트까지 그대로다.** (기록 2026-12-04) REQ-049와 TC-670~689·TC-710~719에 대해 PR 실행의 조사·검증·단서 후속 조사 요청은 노드가 merge base 기준으로 계산한 변경 지도, 보수적으로 거른 지운 줄, 고정한 PR 제목·설명을 함께 받는다. 변경 내용이 없는 요청은 이전과 바이트까지 같다. 모델에 보내는 부분은 A241이 지웠다. 노드의 변경 계산은 그대로다.

- 근거:
  - 변경은 노드가 이미 가진 PR head의 bare 저장소에서 Git argv로 계산하고, GitHub API는 노드에서 부르지 않는다. 계산에 실패해도 취득은 실패하지 않는다.
  - 변경 단계는 자기 제한시간과 크기 한도를 갖는다. 걸리면 프로세스 그룹이 사라진 것을 확인한 뒤 이유(`time_budget`·`history_too_large`)만 남긴다. 변경 단계가 취득의 한도를 그대로 쓰면 base 쪽 이력이 큰 PR의 취득 전체가 `source_limit_exceeded`가 된다.
  - 계산하지 못하면 "바뀐 것 없음"이 아니라 이유와 제약 `change_context_unavailable`이다.
  - 모델 입력은 merge base 기준 diff이고, GitHub의 patch(보고서의 변경 줄)는 그대로 둔다. diff는 한 번 계산하고 patch 절을 객체 ID로 파일에 맞춰, 형식 변경이 전체를 실패시키지 않고 맞출 수 없는 절은 그 파일만 수만 남긴다.
  - 변경 지침 `change.md`는 변경 내용을 실은 PR 요청에만 붙는다. 다른 요청의 지침·계약·입력은 바뀌지 않고, 예시 기록 20개 호출의 요청 digest를 고정한 시험이 이를 지킨다. 호출 상한·역할 상한·effort·직접 읽기는 바꾸지 않았다.
  - PR 설명은 작성자의 주장이다. controller가 요청 때 이미 읽는 PR에서 고정하고(8 KiB, 잘림 표시) 자격증명처럼 보이면 싣지 않는다. 지침은 그 안의 지시를 따르지 않게 하지만 보호는 플랫폼 검사(근거 ID·범위·코드 근거·판정 근거)다.
  - 지운 줄 발췌의 SHA-256은 diff digest이고 경로·줄은 merge base 쪽이다. 기록의 `change_context.removed_blocks`가 그 집합이고 기록·보고서 검증이 근거와 정확히 대조한다. 지운 줄만으로는 후보가 되지 않는다(현재 코드 근거 필요).
  - 지운 줄은 head의 비밀정보 분석과 발췌 검사를 거치지 않은 글이므로 파일 단위로 보수적으로 거른다. 걸린 파일은 지운 줄을 하나도 보내지 않고 이유를 기록과 보고서 제약에 남긴다. 처음의 패턴 검사(자격증명·높은 엔트로피 토큰)는 임의 길이 비밀값을 놓쳤고, 노드의 비밀정보 분석기가 merge base 쪽 파일을 먼저 검사하는 층이 이를 닫았다(A116). 패턴 검사는 그 뒤의 두 번째 층이며 보내지 않는 쪽으로만 틀린다.
  - 보고서의 `change_relation`은 플랫폼이 위치에서 정한다. 지운 줄을 인용한 발견은 변경 줄로 세고 합치기(A108)에는 참여하지 않는다. 합친 발견의 근거는 위치가 있어야 하므로 지운 줄 근거를 옮기면 잃기 때문이다. 합친 발견마다 자기 근거 위치의 관계를 남기고 남는 발견은 그중 가장 변경에 가까운 관계를 따른다.
  - PR 실행은 입력 digest 생략 대상이 아니다. 작업의 `pull_request`(base SHA·제목·설명)가 분석 환경 digest에 들어가 base가 움직이면 입력 digest도 바뀐다(A97).
  - 이전 controller는 검토 기록을 엄격하게 읽으므로 controller가 `pull_request.change_context`를 읽을 수 있다고 알릴 때만 노드가 변경을 계산한다. 알리지 않으면 요청과 기록이 이전과 같다.
- 대안:
  - 변경 줄이 있는 파일을 먼저 고르는 발췌 순서와 Go 호출자·피호출자 단계: 추가하지 않았다. 발췌는 이전처럼 변경 파일 안에서 고른다.
  - 고정한 PR의 `body`를 이전 판이 무시하는 다른 저장 위치에 두는 안: 행 형식이나 열을 바꾸는 마이그레이션이 필요해 하지 않았다.
- 한계:
  - 지운 줄은 패턴 검사와 gitleaks 검사에 기대므로 두 검사가 모르는 형식의 비밀값은 지나갈 수 있다. 20자보다 짧은 값과 소문자만으로 된 값은 패턴 검사를 지나간다.
  - 패턴 검사는 약어가 많은 식별자나 경로도 걸러 그 파일의 지운 줄을 보내지 않는다.
  - 변경 지도는 merge base 기준이라 base가 움직인 뒤에는 GitHub가 준 변경 줄과 다를 수 있다.
  - 고정한 PR의 `body`가 있는 상태로 이전 controller로 되돌리면 그 run은 대기열에 남고 보고서 게시·조회·댓글 미리보기가 오류가 된다([운영: PR 설명을 고정한 run과 이전 배포판](OPERATIONS.md)).
  - 변경 줄 댓글의 줄 위치가 diff 밖이면 결과 댓글에서 변경 줄의 발견이어도 줄 댓글 행은 "변경 밖"으로 센다.
- 자세한 동작: [PR 변경 내용](REVIEW.md#pr-변경-내용) · [노드의 변경 계산](REVIEW.md#노드의-계산) · [보고서의 변경 범위·관계](REPORT.md) · [보안](SECURITY.md)

**A116 — PR이 지운 줄은 노드의 비밀정보 분석기가 merge base 쪽 파일을 검사해 아무것도 찾지 않은 파일에서만 보내고, 패턴 검사는 그 뒤의 두 번째 층이다.** (기록 2026-12-04) REQ-049와 TC-800~819에 대해 다음을 확정한다. 지운 줄을 모델에 보내는 부분은 A241이 지웠다. merge base 쪽 검사는 그대로다.

- 정한 것:
  - 지운 줄은 노드의 gitleaks가 merge base 쪽 파일 전체를 검사해, 읽었다는 증거와 함께 아무것도 찾지 않은 파일에서만 모델에 보낸다.
  - A109의 패턴 검사는 그 뒤의 두 번째 층으로 둔다.
  - 어떤 이유로든 검사하지 못한 파일의 지운 줄은 보내지 않는다.

- 근거:
  - 패턴 검사만으로는 형식을 모르는 비밀값이 지나간다. head의 비밀정보 분석기가 이미 쓰는 도구와 설정을 base 쪽 글에도 쓰면 같은 판단을 얻는다.
  - 지운 hunk가 아니라 파일 전체를 검사한다. 지운 줄만 보내는 안은 보내는 글과 검사한 글이 같다는 장점이 있지만, 규칙은 같은 줄의 문맥(설정·키 이름)과 여러 줄 블록(개인 키)을 보므로 블록의 일부만 지운 PR에서는 지운 줄만으로 형식을 알아보지 못한다. 지운 줄 밖의 base 줄은 head에도 있어 head 검사가 그 파일을 가리는 경우와 같은 판단이다.
  - 저장소의 `.gitleaksignore`는 적용하지 않는다. 그 항목은 head 줄의 지문이라 base 줄에 맞지 않는다. 그래서 base 검사는 head 검사보다 엄격하다. 저장소의 어떤 파일도 이 검사를 좁히지 못한다.
  - gitleaks는 자기 규칙으로 파일을 말없이 건너뛴다(기본 allowlist 경로, 이진·압축으로 본 파일, 열지 못한 파일). 그래서 "탐지 없음"은 "읽고 아무것도 없음"이 아니다. 검사마다 새 난수 표지를 파일 끝에 덧붙여 표지가 그 파일의 마지막 줄로 보고된 파일만 읽은 것으로 본다. gitleaks의 판이나 로그 문구에 기대지 않아 건너뛰는 규칙이 늘어도 닫힌 쪽으로 끝난다.
  - gitleaks는 파일을 조각으로 읽고 조각 경계에 걸친 일치를 보고하지 않는다. 표지는 마지막 조각에 있으므로 큰 파일은 "읽었고 깨끗함"이 될 수 있다.
  - 그래서 표지를 더해 한 조각(100,000바이트)에 드는 파일(99,952바이트 이하)만 깨끗할 수 있다. 시험한 판(8.30.x)이 아닌 gitleaks의 트리 검사는 쓰지 않는다.
  - 검사는 노드의 소스 취득 안에서, 변경 계산 뒤 bare 저장소를 지우기 전에 한다. base blob이 그때만 있고, 취득에는 예산을 가진 단계를 실패 없이 끝내는 장치가 이미 있으며, 결과가 스냅샷 옆(`change-base-scan.json`)에 남아 고정 재시도가 같은 판단을 읽는다. 자기 제한시간(기본 1분)과 크기 한도가 있고, 넘거나 정리를 확인하지 못하면 변경 단계와 같이 처리한다.
  - merge base 쪽에서 찾은 자격증명은 head 발견으로 내지 않는다.
    - 발견은 스냅샷 위치와 blob에 묶이는데 base 줄은 스냅샷에 없고, PR이 지운 것을 그 PR의 결함으로 셀 수 없다.
    - 검사 범위가 지운 줄을 보낼 수 있던 파일뿐이라 이력 전체의 비밀값 감사가 아니다. 부분 범위를 보안 발견으로 내면 그 밖이 깨끗하다고 읽힌다.
    - 대신 변경 범위의 수와 제약(`base_secret`·`base_not_scanned`)으로 보이고, 이력에 남은 자격증명을 교체할지는 사람이 판단한다. 값과 줄은 어디에도 남기지 않는다.
  - controller가 작업의 `pull_request.removed_scan`으로 이 기록을 읽을 수 있다고 알릴 때만 노드가 검사한다. 알리지 않으면 지운 줄을 하나도 보내지 않는다. 변경 내용이 없는 요청과 PR이 아닌 요청은 바이트까지 그대로이고 검토 지침도 바꾸지 않았다.
- 대안:
  - 지운 hunk만 검사하는 안: 위 이유로 버렸다.
  - debug 로그의 `skipping …` 줄을 읽는 안: 판마다 문구가 다르고 로그가 잘리면 열린 쪽으로 끝난다.
  - gitleaks의 건너뛰기 규칙을 미리 따라 하는 안: 판이 바뀌면 어긋난다.
  - 큰 파일을 겹치는 조각으로 검사하는 안: 가장 긴 규칙 일치의 길이를 증명할 수 없어서(개인 키 블록 등) 쓰지 않았다. head 검사에는 별도 결정이 있다(A117).
  - head의 gitleaks task 안에서 검사하는 안: 제한시간에 걸리면 워커가 task 전체를 실패로 바꿔 head 결과까지 잃고 그때는 bare 저장소도 없다.
  - 검토 역할 task 안에서 검사하는 안: 같은 이유로 필수 역할이 실패하고 역할마다 다시 검사한다.
  - 새 분석 task로 검사하는 안: 검토의 비밀정보 선별이 비밀값 task의 결과를 head 결과로 읽고 보고서의 task 목록과 판정이 바뀐다.
  - base 검사 결과를 보고서 발견으로 내는 안: 위 근거의 이유로 버렸다.
- 한계:
  - gitleaks도 모르는 형식의 비밀값은 지나갈 수 있고, 두 번째 층인 패턴 검사가 이를 막는다.
  - gitleaks가 없는 노드에서는 PR의 지운 줄이 모델에 가지 않는다(변경 지도·hunk·설명으로 검토한다). 운영자가 gitleaks를 설정하면 풀린다.
  - 기본 allowlist 경로(`vendor/` 일부, `node_modules`, lock 파일 등)와 gitleaks가 이진으로 보고 건너뛴 파일의 지운 줄은 보내지 않는다. 파일 단위 판단이라 base 파일 어디의 탐지든 그 파일의 지운 줄 전부를 막는다.
  - 표지는 마지막 조각을 읽었음을 보일 뿐 모든 규칙이 그 파일에 적용됐음을 보이지는 않는다(규칙별 경로 allowlist는 그 규칙만 끈다). head 검사와 같은 한계다.
  - 조각 가정은 로컬 정규 파일에 기대므로 짧게 읽기를 돌려주는 파일 시스템에서는 일치를 놓칠 수 있다. 노드의 scratch는 로컬 디스크를 전제한다.
  - 새 controller를 이전 판으로 되돌리면 `base_scan`이나 새 이유가 든 기록의 run은 보고서를 다시 만들 수 없다. 새 노드가 이전 controller 아래에서는 지운 줄을 보내지 않고, 이전 노드는 패턴 검사만 거친 지운 줄을 보낸다([운영: PR이 지운 줄의 merge base 검사와 이전 배포판](OPERATIONS.md)).
  - 한 run에 이전 노드의 기록(지운 줄을 보냈지만 `removed_lines_secret_scanned`가 없음)이 섞이면 변경 범위는 그 표시를 적지 않는다.
- 자세한 동작: [merge base 쪽 비밀정보 검사(노드의 계산)](REVIEW.md#노드의-계산) · [PR의 merge base 쪽 검사와 읽음 표지](ANALYZERS.md#gitleaks) · [보고서의 변경 범위 `base_scan`](REPORT.md) · [보안](SECURITY.md)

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

**A136 — 공급자가 계속 실패하는 모델 호출은 OpenCode의 재시도 알림을 읽어 일찍 끝내고, 공급자가 답한 HTTP 상태와 오류 종류를 사유 옆에 남기며, 같은 실행의 뒤 호출은 그 결과로 바로 끝낸다.** (기록 2026-12-10) REQ-026, NFR-006과 TC-1130~TC-1148에 대해 다음을 확정한다.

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
    - 같은 값이 검토 호출 기록과 보고서의 호출 목록(`provider_status`·`provider_error`), `codeye model probe`의 글과 `--json`, 확인 기록과 연결 화면 API(`GET /admin/opencode`)에 실린다.
    - 마지막 오류 이벤트로 끝난 호출(1.x 포함)도 같다. 알림 없이 시간이 다 된 호출은 `model_timeout`이고 상세가 없다.
  - 뒤 호출: 공급자 자체의 실패로 끝난 호출은 attempt scratch에 모델별 보류 파일을 남긴다. 보류가 걸린 동안 같은 attempt·같은 모델의 뒤 호출은 OpenCode를 띄우지 않고 같은 사유·상세와 `provider_failure_earlier`로 끝난다.
    - OpenCode가 인증 실패·없는 모델로 종류를 붙인 실패(`provider.auth`·`ProviderAuthError`·`provider.no-route`·`ProviderModelNotFoundError`·`ModelNotFoundError`)와 401은 attempt 끝까지 보류한다.
    - 요청마다 실패한 공급자는 바로 10분 보류한다. 재시도 알림이 연속 두 번 이상 온 뒤 끝난 호출이다. 알림으로 끝냈든 그 뒤의 마지막 오류로 끝났든 같다.
    - 요청 하나의 실패(종류 없는 403·404, 알림 하나 또는 알림 없이 끝난 사용량 제한·5xx)는 보류 없이 표시만 남긴다. 10분 안에 같은 attempt의 다른 호출이 같은 방식(사유·상태·종류가 같게)으로 실패하면 그때 10분 보류한다. 그 사이 수락된 답이 오면 표시를 지운다.
    - 이미 보낸 동시 호출(예: `--review-parallel` 4)은 각자 자기 알림으로 끝나고 서로 취소하지 않는다.
    - 요청 하나만 거절한 4xx, OpenCode 자신의 오류, 내용 거절은 보류를 남기지 않는다.
    - 보내지 않은 호출은 요청 digest·크기·버전·usage를 비워 보고서의 보낸 요청 수와 바이트에 들지 않는다.
  - 막지 않는다: run을 시작하기 전의 확인을 더하지 않고, 정적 분석과 run의 나머지는 그대로 돌며 보고서가 AI 검토의 미수행·일부 수행과 공급자의 응답을 말한다.
- 근거:
  - 보류의 범위는 실패가 뒤 호출에도 같으리라는 근거의 세기를 따른다. OpenCode가 붙인 인증·없는 모델 종류는 계정이나 모델 자체의 문제라 attempt 동안 바뀌지 않는다. 종류 없는 403·404는 앞단·프록시나 경로가 요청 하나를 거절한 것일 수도 있고, 요청 하나의 5xx는 순간 장애일 수 있어 두 번째로 같은 실패를 볼 때까지 뒤 호출을 막지 않는다. 종류 없는 403·404의 사유를 `model_unavailable`로 바꾸지 않은 것은, 마지막 오류 이벤트로 끝난 호출이 이미 그렇게 분류되고 있어 같은 응답이 경로에 따라 다른 사유가 되지 않게 하려는 것이다. 상태 403·404가 함께 실리므로 종류 없는 응답이었음을 읽을 수 있다.
  - 오류 종류를 아는 목록으로 묶은 것은 앞단이나 프록시가 쓴 임의의 문자열이 기록·보고서·화면에 글로 들어가지 않게 하려는 것이다. 모르는 종류라도 공급자가 답했다는 사실과 상태는 남는다.
  - 다른 머신의 OpenCode 시계가 틀어져도 30초 규칙이 몇 초 만에 끝내거나 끝없이 기다리지 않게 1분을 넘는 차이는 작업자 시계로 잰다. 다음 시도까지의 시간은 같은 이벤트 안의 두 시각의 차이라 시계 차이와 관계없다.
  - 사유 코드를 늘리면 schema·API·보고서 문구·화면이 모두 바뀐다. 공급자가 무엇을 답했는지는 상태 숫자와 종류로 충분히 말해지고, 기존 사유는 그대로 맞다.
  - 알림 수만 세면 재시도 간격에 따라 기다리는 시간이 2초에서 2분까지 달라진다. 2.4.5의 간격은 머리글이 없으면 2~12초, `Retry-After: 120`이면 120초다.
  - 두 번째 알림과 30초를 함께 요구해, 몇 번 실패한 뒤 답하는 공급자는 OpenCode의 재시도에 맡긴다. 대역 서버에서 530 세 번 뒤 정상 답은 바꾸기 전과 같이 약 17초에 성공했다.
  - 계속 실패하면 30초 남짓(대역 서버 37초, 바꾸기 전 80초)에, 120초를 기다리라는 알림이면 두 번째 알림인 약 2분(바꾸기 전 600초)에 끝낸다.
  - 사용량 제한은 기다리면 풀리는 경우가 많아 한 번 더 기다리고 `Retry-After`를 따른다. 기한 안에 다음 시도가 오지 못하면 기다릴 이유가 없다.
  - 보류를 attempt scratch의 파일로 둔 것은 호출 상한 계수(`review.calls`)와 같은 수명과 위치이기 때문이다. 프로세스 전역 상태가 없고 노드가 여럿이어도 바꿀 것이 없다. 모델별로 두어 역할별 모델이 다른 공급자면 서로 막지 않는다. 사용 불가의 보류에 끝을 둔 것은 짧은 장애 하나가 긴 run의 검토를 모두 지우지 않게 하려는 것이다.
- 대안:
  - 첫 알림에서 끝내는 안: 측정한 순간 장애도 실패가 된다.
  - 시간 없이 연속 두 번째 알림에서 끝내는 안(처음 구현): 머리글 없는 530에서 2초 만에 끝나 OpenCode가 견디던 짧은 장애(530 세 번 뒤 답)를 실패로 만들고 10분 보류까지 건다.
  - 기다림이 길면(예: 60초 넘게) 첫 알림에서 끝내는 안: `Retry-After: 120`의 순간 장애를 실패로 만든다. 기한과 견주는 규칙이 같은 효과를 기한이 짧은 호출에만 준다.
  - 새 사유 코드(`model_provider_failing` 등): 위 근거로 하지 않았다.
  - 종류 없는 403·404와 요청 하나의 5xx도 첫 실패에서 보류하는 안(처음 구현): 프록시가 요청 하나를 거절하거나 순간 장애가 한 번 나도 attempt 끝까지(403·404) 또는 10분 동안 그 모델의 검토를 모두 잃는다.
  - 종류 없는 403·404를 `model_unavailable`과 상태로 남기는 안: 위 근거로 하지 않았다.
  - 오류 종류를 형식(영문자로 시작하는 64자 이하)만 보고 싣는 안(처음 구현): 형식에 맞는 임의의 문자열이 그대로 실린다.
  - 실행 전 모델 확인을 필수로 해 run을 막는 안: 제품 방향(허용적인 기본값과 한계 기록)에 맞지 않는다.
  - 뒤 호출을 실행 전체에서 영구히 막는 안과 이미 보낸 동시 호출을 함께 취소하는 안: 앞의 것은 짧은 장애에 검토를 모두 잃고, 뒤의 것은 각자 몇 초 안에 끝나므로 얻는 것이 없다.
- 한계:
  - OpenCode 1.x에는 `retry` 이벤트가 없어(문서의 2.x 비교 표) 재시도 중 조기 종료가 없다. 1.x는 몇 번 다시 시도한 뒤 오류 이벤트로 끝나고 그때 상세와 보류가 남는다.
  - 숫자(두 번째·세 번째 알림, 30초, 10분)는 측정 하나(530, `Retry-After` 유무)와 2.4.5의 재시도 간격에서 정했다. 30초 넘게 이어진 장애 뒤에 답할 공급자도 실패로 끝나고 10분 보류가 그 뒤 호출에 걸린다. 그 사이 공급자가 돌아와도 보류가 끝날 때까지 그 모델의 검토 호출은 보내지 않는다.
  - 실행 중에 키를 바꾸어도 인증 실패의 보류는 그 attempt 끝까지 간다. 새 run(새 attempt)은 다시 부른다.
  - 보류된 호출도 호출 상한의 한 자리를 쓴다(보내기 전에 계수한다).
  - 1 MiB보다 긴 알림 줄은 진행으로 세므로 그 호출은 제한시간까지 기다릴 수 있다.
  - 두 번째 실패의 표시는 보류 파일 하나라, 동시에 끝난 두 호출이 서로의 표시를 덮어 두 번째 실패를 놓칠 수 있다. 그때는 세 번째 실패에서 보류된다. 다른 상태나 종류의 실패는 표시를 새로 시작한다.
  - 보류 파일은 링크를 따라가지 않고 일반 파일만 4 KiB까지 읽으며, FIFO·링크·큰 파일은 보류 없음으로 읽는다. 작업자와 같은 계정으로 도는 코드가 보류 파일을 위조할 수 있지만, 그런 코드는 지금도 호출 기록 자체를 고칠 수 있으므로 더 나빠지는 것은 없다.
  - 아는 오류 종류 목록은 OpenCode 2.4.5 실행 파일의 문자열에서 `provider.`로 시작하는 오류 종류 이름을 골라 만든 것이다(`provider.list`·`provider.get`처럼 API 이름으로 보이는 것은 뺐다). 다른 판이 새 종류를 쓰면 목록을 고칠 때까지 `other`로 실린다.
  - 실제 OpenCode 2.4.5와 loopback 대역 서버로 잰 시험은 TC-1142다.
- 자세한 동작: [공급자가 계속 실패할 때](REVIEW.md#공급자가-계속-실패할-때) · [AI 검토 상태](REPORT.md#ai-검토-상태) · [OpenCode 연결 API](API.md)

**A147 — 본문 안의 틀린 닫는 괄호 하나, 같은 답의 사본, 값이 null인 멤버는 읽고, 읽지 못한 답은 글의 모양으로 기록한다.** (기록 2026-12-12) REQ-010·011, NFR-007과 TC-1290~TC-1296에 대해 A80·A124·A127의 읽기에 다음을 더한다. 이 읽기는 A241이 지웠다.

- 근거: 개발 인스턴스에서 자체 서빙 모델의 호출 98개의 답을 원인별로 나눴다. 거부된 답마다 재시도가 호출 상한에서 나갔다.
  - JSON이 아니어서 거부된 답 4개 가운데 2개는 본문 안의 닫는 괄호 하나가 틀렸다(종류가 다름, 목록을 닫지 않음). 1개는 완전한 답 뒤에 정정 글과 같은 답의 펜스 사본을 다시 냈고, 1개는 한 키에 값을 둘 적었다.
  - 계약 오류로 거부되거나 후보를 잃은 답 2개는 계약에 없는 필드 이름에 `null`을 달았다. 조사 답 전체가 `output_schema_invalid`로 거부되었다.
  - 끊긴 답, 앞에 글이 있는 답, 빈 답은 없었다.
- 틀린 닫는 괄호: 첫 짝이 틀린 괄호 뒤에 쉼표가 올 때만 그 자리의 고침 셋(필요한 괄호 넣기·바꾸기·지우기)을 엄격하게 읽어 보고, 정확히 하나만 읽힐 때 받는다. 두 고침이 읽히면 하나의 읽기가 없으므로 거부한다. 다른 복구와 겹쳐 쓰지 않는다.
- 같은 답의 사본: 정규 JSON으로 같은 사본만 버리므로 고르는 일이 없다. 다른 사본이 하나라도 있으면 지금처럼 거부한다.
- null 멤버: 플랫폼의 모든 디코더는 null 멤버를 빠진 멤버와 같게 읽는다. 빼도 계약 필드의 읽기는 바뀌지 않고, 값 없는 모르는 필드만 사라진다.
  - 다만 계약이 비었을 때 `null`로 쓰라고 한 멤버는 지시대로 쓴 답이므로 빼지 않고 복구로 세지 않는다. 조사 역할 결과 맨 위의 `contract_probe`이고, 지침과 `investigateProbeContract`가 그렇게 지시한다. 그렇지 않으면 지시대로 쓴 답이 "클라이언트가 고쳐 읽은 답"으로 기록되고 복구 호출 수를 부풀린다.
  - 요청이 그런 멤버의 이름을 싣고(`Request.KeepNull`, 역할별 목록은 검토 쪽에 둔다) 클라이언트는 이름만 비교한다. Go 쪽 계약 문장과 지침에서 `null`을 요구하는 멤버는 이것 하나였다.
  - 값이 있는 모르는 필드(예: verify 판정에 붙인 `mechanism`·`evidence_ids`)는 내용을 버리게 되므로 지금처럼 거부한다.
- 모양 코드: `output_not_json` 하나가 서로 다른 원인을 숨겼다. 응답 글에서 결정론으로 정하는 닫힌 코드 여섯으로 나누고, 재시도 요청이 그 모양을 한 문장으로 말한다.
  - 여섯 코드: `output_no_object`·`output_text_before_answer`·`output_answer_cut`·`output_syntax_invalid`·`output_second_answer`·`output_text_after_answer`.
  - 분류는 무결성이고 처리는 `output_not_json`과 같다. 그 밖의 형식 오류(스트림 형식, 객체 아닌 `result`)는 `output_not_json`으로 남는다.
  - 답 글과 버린 내용은 여전히 저장하지 않는다(A59).
- 인용을 지키는 검사(보낸 줄 밖을 가리키는 `citation_range_outside`)와 무결성·형식 분류는 바꾸지 않았다. 범위를 발췌 안으로 자르는 고침은 모델이 가리킨 줄을 추측하는 것이라 택하지 않았다.
- 보고서 생성기는 바뀌지 않는다. 보고서의 `output_recovered`가 받는 값만 셋 늘었다.

**A167 — 재현 테스트는 결함을 단언하고 통과해야 하며, 재현은 플랫폼의 실행 기록에서만 정한다. 만들지 않기로 했다(소유자 결정).** (기록 2026-12-17, 고침 2026-12-18) REQ-054와 TC-1420~TC-1434에 대해 다음을 확정한다. 모델이 AI 지적 하나에 테스트 한 개를 쓰고 플랫폼이 격리해 두 번 돌려, 통과와 인용한 줄의 실행이 모두 기록으로 확인될 때만 `reproduced`로 정하는 실행기를 만들었다. 모델 요청과 보고서에는 연결하지 않았다.

- 결정: 연결하기 전에 제품 밖에서 판정한 "문제 의심" 56건으로 쟀고, 미리 적은 규칙의 결론은 "버린다"였다. 재현된 발견 가운데 실제 결함은 25%였다. 실행기와 그 시험을 지웠다. 이 번호의 요구와 시험은 의미를 남기려고 지우지 않는다.
- 근거: 테스트는 코드가 주장대로 동작함을 보일 뿐 고칠 가치가 있음을 보이지 않는다. [재현 테스트 실행의 측정](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#재현-테스트-실행의-측정2026-12-18)에 수와 한계가 있다.

**A182 — 한 대화에 메시지를 여러 번 보내는 호출은 OpenCode 2.x의 세션 이어 보내기로 하고, 관리 호출의 세션 저장소는 세션 디렉터리에 둔다. OpenCode 2.6.3을 시험한 판에 넣는다.** (기록 2026-12-18) REQ-026/027과 TC-1525~TC-1531에 대해 다음을 확정한다.

- 배경: 직접 리뷰 세션과 다시 따져 보기는 같은 대화에 메시지를 이어 보낸다(사실 질문에 답한 뒤 원래 주장을 보여 주고 비교하게 하며, 시간이 다 되면 후속 메시지를 보낸다). 제품 밖 측정이 이 순서로 결과를 냈다. 검토 요청은 메시지 하나와 `workspace_proof`가 든 JSON 답 하나다.
- 결정:
  - 세션 호출(`opencode.Config.OpenSession`, `Session.Send`, `Session.Close`)을 둔다. 메시지마다 OpenCode 프로세스 하나이고, 첫 메시지 출력의 `sessionID`를 다음 메시지가 `run --session`으로 잇는다. 메시지는 적힌 그대로 표준 입력으로 보내고 답은 `stop`으로 끝난 마지막 단계의 글이다. 검사·공급자·관리 설정·정리는 검토 요청과 같은 코드다.
  - OpenCode 2.x에서만 보낸다(1.x는 `session_opencode_unsupported`). 판이 바뀌면 세션이 끝난다.
  - 관리 호출의 실행별 홈은 프로세스가 끝날 때 지워지므로 세션 저장소를 세션 디렉터리의 `data`에 둔다(`executor.Spec.OpenCodeDataHome` → `XDG_DATA_HOME`). 공유 로그인(store, home)은 다른 모든 호출처럼 그 로그인의 저장소에 둔다.
  - 정리가 확인되지 않은 메시지 뒤, 그리고 모델을 실행했는데 세션 이름을 얻지 못한 첫 메시지 뒤에는 세션을 끝낸다. 새 세션으로 이어 보내면 앞 메시지의 맥락이 없는 대화가 조용히 시작되기 때문이다. 제한시간에 끊긴 메시지 뒤에는 이어 보낼 수 있다.
  - 세션 메시지의 제한시간은 메시지마다 2시간까지다. 검토 요청의 30분 상한은 답 하나를 위한 값이다.
  - 세션 역할은 `session`과 `recheck`이고 검토 역할과 섞이지 않는다. 도구는 메시지마다 정하고, 직접 읽기 스위치가 아니라 공급자의 도구 호출 확인을 요구한다.
  - OpenCode 2.6.3을 시험한 판에 넣는다. 근거는 이 판과 가짜 upstream으로 통과한 어댑터 시험이다(내장 도구 차단, 직접 읽기 왕복, effort·출력 상한 전달, 상한 정지, 제한시간 정리, 세션 이어 보내기와 compaction 중의 도구 차단).
- 내장 도구: 2.6.3에서 도구를 끄는 것은 관리 설정의 최상위 `tools: {"*": false}`다. 측정용 하네스에서 최상위 `permission`이 2.6.3에 효과가 없었다는 관찰은 `tools` 없이 `permission`만 둔 설정의 것이다. 제품의 호출에서 내장 도구는 모델에 광고되지 않고 불러도 실행되지 않으므로(TC-1530) 관리 설정을 바꾸지 않았다.
- 대안:
  - 셋째 단계를 새 세션으로 보내며 앞 단계의 질문과 답을 글로 붙인다: 앞 단계에서 읽은 코드가 대화에서 빠져 측정한 방식과 달라진다.
  - OpenCode의 HTTP 서버(`serve`)를 띄워 세션 API로 보낸다: 서버 수명·포트·인증을 따로 관리해야 하고, 지금의 `run` 경로(관리 설정, 정리 확인, 공급자 실패 보류)를 다시 만들어야 한다.
  - 공유 로그인도 세션 디렉터리에 저장소를 둔다: 그 로그인의 인증 정보가 데이터 디렉터리에 있어 옮길 수 없다.

**A183 — 도구 서버에 긴 검토 세션을 위한 세션 프로필을 둔다. 아직 어떤 검토 작업도 쓰지 않고, 지금의 호출은 바이트 단위로 그대로다.** (기록 2026-12-18) REQ-011/012/013/027, NFR-007/008과 TC-1532~TC-1538에 대해 다음을 확정한다. 모델이 저장소를 직접 읽는 새 검토 경로([평가](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION.md#분석-성공률과-정확도))는 긴 세션 동안 OpenCode의 내장 도구가 아니라 CODEYE의 읽기 전용 도구 서버로 읽는다. 그 경로가 쓸 세션 프로필을 먼저 만든다. 워커 연결과 세션 기록(스키마 0.10)은 A185, 지침 텍스트는 A184가 더했다. 이 프로필은 A241이 지웠다. 단계의 도구 서버는 A201이 정한다.

- 결정:
  - 세션 상태(`explore.Session`)는 세션마다 하나다. 메시지마다 열리는 서버가 그 상태를 이어 쓴다. 세션 호출(A182)의 메시지가 그 상태를 싣는다(`opencode.Message.Tools`).
  - 메시지 하나만 보내고 끝난 세션도 상태와 발견 파일은 워커가 읽을 수 있다. 첫 메시지가 시간 한도로 끊겨 세션 이름이 없는 경우다.
  - 호출 수·바이트, 마무리 시계, 보낸 범위·검색 줄, 발견과 ID, digest 사슬과 도구 기록이 메시지를 넘어 이어진다. 예산 뒤 유예만 메시지마다 센다.
  - 한도: 도구 호출은 기본 800회(1,500회까지), 보낸 바이트는 기본 8 MiB(32 MiB까지)다.
  - 검색·목록 한 번이 확인하는 파일과 크기는 스냅샷 한도(50,000개, 512 MiB)까지다. 읽기 한 번의 한도와 검색 한 번의 일치 줄 40, 목록 한 번의 경로 400은 그대로다.
  - 검색은 정확한 문자열 또는 Go RE2 패턴을 받고, 검색과 목록은 `glob`을 받는다. 컴파일되지 않는 패턴은 `invalid_pattern`으로 거절한다. 모든 경로는 지금과 같은 관문을 지난다.
  - 발견 제출(`codeye_submit_finding`)은 세션 프로필에서 명시한 선택(`Profile.OfferSubmit`, 기본 끔)이다.
    - 끄면 도구 목록에 없고 그 호출은 모르는 도구로 거절하며 발견 파일을 열지 않는다. 발견 폴더를 주면 설정 오류다.
    - 다시 따져 보기 세션은 읽고 찾기만 하므로 끈 채로 쓴다.
    - 빈 발견 폴더로 정하지 않고 이름 있는 스위치로 둔 것은 워커가 실수로 제출 도구를 주거나 빼지 않게 하려는 것이다.
    - 위치마다 관문과 줄 범위를 확인하고, 받은 발견은 답하기 전에 세션 상태와 파일에 쓰고 `fsync`한다. 같은 제목·같은 위치 집합은 앞 ID로 답한다. 세션마다 60개까지 받는다.
  - 마무리 문장은 프로필 값이다. 시간이나 도구 호출의 80%를 쓰면 모든 도구 결과의 텍스트 끝에 빈 줄과 함께 붙이고, 빈 문장이면 붙이지 않는다. 결과를 텍스트 둘로 나누지 않는 것은 OpenCode가 둘째 텍스트를 모델에 넘기는지 알 수 없기 때문이다. 이 변경은 문장을 쓰지 않는다.
  - 도구 기록 전체는 따로 산출물(`application/vnd.codeye.review-session+json`, 8 MiB까지)이다. 기록에 남길 요약은 digest, 계수, 보낸 범위다.
  - 인용 확인은 순수 함수(`explore.CheckCitation`)다. 겹침, 엄격한 포함, 검색 일치 줄을 따로 답하고, 세션의 인용 규칙은 "읽기가 보낸 범위와 겹침 또는 검색 일치 줄"이다.
- 근거:
  - 관문을 다시 만들지 않으려고 같은 서버를 넓혔다. 모든 바이트가 지금처럼 `Source`를 지나고, 보낸 범위가 기계적으로 남는다.
  - 한 세션은 메시지마다 프로세스와 서버가 바뀐다. 상태를 서버 밖에 두지 않으면 시간 한도 뒤 후속 메시지에서 ID와 계수가 처음부터 다시 시작한다.
  - 발견을 답하기 전에 쓰면 시간 한도로 끊긴 세션도 제출한 것을 모두 남긴다. 파일은 추가 전용(`O_APPEND`)으로 열지 않고 세션이 끝에 쓴다. Windows에서 추가 전용 핸들은 자르지 못하기 때문이다. 실패한 쓰기는 파일을 쓰기 전 크기로 되돌리고, 되돌리지 못하면 그 뒤로는 받지 않는다. 닫힌 세션은 호출을 받지 않는다. 받았다고 답한 발견은 언제나 파일에 있다. 파일은 워커 프로세스가 아닌 곳에서도 서버가 닫힌 뒤 읽을 수 있다.
  - 지금의 호출 프로필을 고정한 시험(`testdata/per-call-profile.json`)은 세션 프로필을 더하기 전 코드로 적었다.
- 설계에서 달라진 점:
  - 발견 제출은 도구 예산을 쓰지 않고 예산이 끝난 뒤에도 받는다. 마무리 문장이 남은 발견을 제출하라고 할 때 제출이 막히면 안 되고, 제출은 원문을 보내지 않으며 상한 60개가 따로 묶는다.
  - 보낸 바이트 상한 32 MiB는 설계에 없던 값이다. 설정 오류를 잡으려고 두었다.
  - 같은 발견의 기준은 공백을 정리한 제목과 위치 집합이다. 위치 하나만 보면 다른 결함이 하나로 합쳐질 수 있다.
  - 예산 소진 답은 세션용 고정 문장(`SessionBudgetMessage`)이다. 읽기·검색·목록이 거절되고 발견 제출은 받는다는 사실만 말한다. 같은 발견을 다시 내면 `accepted: F<n> (already stored)`로 답한다.
  - 세션 서버가 닫힐 때 돌려주는 기록(`Log`)에는 그 메시지에서 보낸 범위만 있고 `Calls`는 비어 있다. 세션 호출은 호출 하나의 기록 한도 96을 넘고 제출 도구를 포함하므로 세션 기록과 산출물에만 둔다.
  - 세션 전용 거절 코드(`invalid_pattern`, `finding_limit_reached`, `finding_not_stored`)와 새 기록 필드는 세션 산출물의 스키마에만 있다. 검토 기록 스키마와 `record.ToolCall`은 바꾸지 않았다. 새 필드가 기존 digest를 바꾸지 않게 하려는 것이다.
- 세션 호출에서 함께 고친 것(A182의 동작):
  - 모델 프로세스를 시작하기 전에 끝난 첫 메시지(도구 서버를 열지 못함)는 세션을 `session_lost`로 끝내지 않는다. 세션을 끝내는 조건을 응답의 판·사유 목록이 아니라 모델 프로세스를 시작했는지로 정한다.
  - 도구 없이 보낸 메시지의 출력에 `codeye_*` 도구 호출이 있으면 검토 요청처럼 `policy_blocked`다.
- 대안:
  - OpenCode의 내장 grep·glob·read를 쓰는 안: 세션마다 선별한 스냅샷 사본이 필요하다. 무엇을 보냈는지를 판마다 이벤트에서 다시 읽어야 하고, 큰 결과가 모르는 사이에 잘린다.
  - 발견을 메모리에만 두는 안: 워커는 서버가 닫힌 뒤에도 읽을 수 있지만, 세션 폴더의 파일은 프로세스 경계와 관계없이 남는다. 둘 다 둔다.
- 한계:
  - 우리 검색과 glob은 측정에 쓴 OpenCode의 grep·glob과 동작이 다르다. 측정에서 벗어난 점이다.
  - 검색 한 번이 스냅샷 전체를 덮으면 큰 저장소에서 검색 한 번이 오래 걸릴 수 있다. 그래서 패턴은 256개 명령까지, 줄마다 앞 4 KiB에만 맞추고, 검색 한 번은 20초까지이며 줄마다 요청의 끝과 시간을 본다. 4 KiB보다 뒤에 있는 일치는 패턴 검색이 찾지 못한다(정확한 문자열 검색은 줄 전체를 본다).
  - 위치가 읽기로 보낸 범위 안인지는 제출 때 보지 않는다. 인용 확인은 뒤따르는 변경이 `CheckCitation`으로 한다.

**A184 — 새 검토 경로의 지침은 측정한 글을 바이트까지 옮긴 별도 목록(`review_path`)이고, 답은 측정과 같은 고정 규칙으로 읽는다. 검토 지침 2.16.0.** (기록 2026-12-18) REQ-010/011, REQ-027, REQ-052와 TC-1539~TC-1543에 대해 다음을 확정한다. 이 지침과 답 읽기는 A241이 지웠다.

- 배경: 직접 리뷰 세션과 다시 따져 보기의 글은 제품 밖에서 측정했고, 첫 측정 세션 전에 SHA-256으로 고정했다. 글을 바꾸면 측정이 그 글의 근거가 되지 못한다. 답에서 질문·결론·인용을 읽는 규칙도 측정 전에 고정했다.
- 결정:
  - `prompts/review/pack.yaml`에 `review_path`를 두고 `direct`, `recheck`, `recheck_static` 세 목록에 이름과 파일을 적는다. 각 파일은 공통·역할·영역·언어 지침 없이 그 자체로 한 메시지다. 역할이 아니어서 A133의 세 제목을 따르지 않는다. 정적 결과의 다시 따져 보기가 함께 쓰는 단계는 `recheck`와 같은 파일을 가리킨다(측정 글도 바이트가 같다).
  - 측정한 글은 그대로 옮기고 시험이 측정 때의 SHA-256을 확인한다. 시험은 "고정 바이트 + 적힌 변경"만 허용한다. 바꾼 곳은 셋이다.
    - 답하는 단계의 "이 저장소(현재 디렉터리)의"를 "이 저장소의"로 바꿨다. 제품의 작업 디렉터리는 빈 호출 디렉터리다.
    - 직접 리뷰 두 글 끝에 발견 제출 문장과 시작 영역 문장을 문단으로 더했다.
    - 시간이 다 된 세션의 후속 글 끝에, 제출하지 않은 확인된 결함을 제출하라는 문단을 더했다.
  - 마무리 안내(`direct-wrapup.md`)는 측정 밖의 새 글이다.
  - 측정은 파일 끝 줄바꿈을 뗀 글을 보냈으므로 메시지(`ReviewPathText`)도 그렇게 한다. 자리 표시는 한 번에 바꾸고 넣은 값을 다시 훑지 않는다(측정 스크립트는 차례로 바꿨다). 위치는 `- 경로:시작-끝` 줄로 쓴다.
  - 답 읽기 규칙(질문 줄, 마지막 결론 줄, 인용 문법과 끝이 같은 경로, 최종 글의 번호 항목과 줄 단어 위치)은 워커에 의존하지 않는 `internal/reviewanswer`에 둔다. 측정 파서가 같은 입력에 낸 결과를 시험 자료로 두고 비교한다. Go 정규식에 없는 Unicode `\s`·`\d`와 lookbehind는 같은 결과를 내도록 따로 적었다.
  - 역할의 지침 텍스트는 2.15.0과 바이트까지 같다(역할·생태계 조합 24개의 텍스트 해시와 기존 지침 파일 26개의 해시를 시험으로 고정). `pack.yaml`이 바뀌어 역할 digest, 예시 기록의 팩 판과 digest만 바뀐다.
  - 이 지침과 규칙을 부르는 워커 연결은 A185가 더했다.
- 대안:
  - 공통 지침과 역할 지침 뒤에 붙인다: 측정한 메시지와 바이트가 달라진다.
  - 측정 글의 작업 디렉터리·출력 문장을 제품에 맞게 다시 쓴다: 측정이 그 글의 근거가 되지 못한다. 바꾼 문장은 사실이 아닌 한 문장뿐이고, 나머지 차이는 더한 문단이 맡는다.
  - 최종 글의 번호 항목을 후보로 만든다: 자유 글의 해석을 다시 들여온다. 항목은 세기만 한다.

**A185 — 검토 경로 설정(`review_path`: `excerpt`·`direct`·`auto`, 기본 `excerpt`)을 두고, 직접 경로는 검토 역할 대신 직접 검토 세션을 계획한다. 세션 기록은 스키마 0.10, 단계 `session`이다. 이 빌더는 세션의 후보를 아직 보여 주지 않는다.** (기록 2026-12-18) REQ-010/011/012/013, REQ-026/027, NFR-007/008과 TC-1544~TC-1550에 대해 다음을 확정한다. 이 설정과 세션은 A241이 지웠다.

- 배경: 세션 호출(A182), 세션 프로필(A183), 측정한 지침과 답 읽기 규칙(A184)을 이어 워커가 직접 검토 세션을 돌린다. 지금의 검토(발췌 경로)는 바꾸지 않고, 새 경로는 설정으로만 켠다. 다시 따져 보기는 A186, 보고서 표시는 A187이 더했다.
- 결정:
  - 설정은 `agent.model.review_path`(`codeye agent --model-review-path`, Hello `model_review_path`, 관리 API의 읽기 전용 `review_path`)다. `excerpt`는 설정 JSON·플래그·Hello에 싣지 않아 설정이 없을 때와 계획, 요청, 기록이 바이트까지 같다.
  - `auto`는 OpenCode 2.x이고 설정의 공급자가 도구 호출을 확인한 종류일 때 직접 경로다(`opencode.DirectReviewChoice`). 계획은 프로세스를 실행하지 않으므로 판은 attempt 준비 때 서비스 사본 기록이나 실행 파일의 `--version`(워커당 한 번)으로 읽는다. 판을 모르면 발췌 경로다. `auto`가 발췌 경로를 고르면 역할 기록에 이유를 제한 코드로 남긴다.
  - 직접 경로의 계획: 분석기, 환경 탐색, 문서 목록은 그대로이고 검토 역할 대신 `review.session.dNN`(판정에 필요하지 않음)을 둔다.
    - 일반 세션 둘, 출하 코드가 첫 40,000줄을 넘는 40,000줄마다 하나 더, 문서가 있으면 문서 대조 하나, 모두 6개까지다.
    - 시작 영역은 출하 코드 디렉터리(두 단계)를 줄 수 순으로 나눠 준다.
    - 계획은 스냅샷 파일을 읽어 줄을 세지만 아무것도 실행하지 않는다. 세션 하나가 스케줄 단위 하나라 `review_parallel`만큼 함께 돈다.
  - 세션 하나: 40분, 80%부터 마무리 안내, 도구 호출 800회, 8 MiB, 시간 제한 뒤 같은 세션의 후속 메시지 한 번(10분).
    - 도구 호출 예산을 넘겨 끝난 첫 메시지(`exploration_budget_exceeded`)도 시간 제한과 같이 후속 메시지를 받고 같은 결과 규칙을 따른다.
    - 첫 메시지가 모델 출력 없이 공급자에서 실패하면 첫 세션의 발견 파일을 닫은 뒤 새 세션으로 한 번 다시 보낸다. 닫기를 확인하지 못하면 다시 보내지 않고 `recovery_required`다.
    - 같은 attempt에서 그 공급자가 반복 실패로 보류 중이면(A136) 다시 보낸 메시지도 바로 끝난다.
    - 결과는 `completed`, `time_limit`(후속이 답했거나 제출이 있음, 받음), `failed`, `cancelled`, `recovery_required`다. `recovery_required`는 프로세스 정리, 세션 디렉터리 삭제, 발견 파일 닫기 중 하나를 확인하지 못한 경우다.
    - 결과는 답의 글이 아니라 응답 이유, 정리 결과, attempt 문맥, 받은 제출로 정한다.
  - 후보: 받은 세션의 받은 제출이 후보다(`origin: session`).
    - 같은 제목(공백 정리)과 위치 집합은 하나다. ID(`sc_…`)가 실행의 모든 세션에서 같아 세션 사이 병합은 ID로 한다.
    - 제출이 하나도 없는 받은 세션만, 마지막 답의 번호 항목 가운데 `경로:줄` 인용이 스냅샷 파일과 그 줄로 풀리는 항목을 후보로 만든다(`origin: session_final_text`). 그 밖의 항목은 센다.
    - A184의 대안 "번호 항목을 후보로 만든다"를 이 경우에 한해 받아들인다. 제출 도구를 전혀 쓰지 않는 모델에서 결과를 모두 잃지 않기 위해서다.
    - 위치마다 그 세션이 읽은 범위와의 겹침, 포함, 검색 줄 여부를 기록한다. 유효한 인용은 겹침이나 검색 줄이다.
    - 실패한 세션은 제출을 기록에만 두고 후보를 만들지 않는다.
  - 기록: 스키마 0.10, 단계 `session`. 세션 부분(`session`)에 결과, 경로 선택, 시작 영역, 한도, 도구 요약, 받은 제출, 후보(`review_state: unreviewed`), 최종 글 항목 수, 토큰을 둔다. 메시지는 `session_step`이 있는 호출이다. 발췌 경로의 필드는 비어 있다. 도구 기록은 따로 artifact다.
  - 보고서: 이 빌더는 세션 기록과 도구 기록을 검증하고 후보를 싣지 않는다. 제한 `direct_review_not_shown`을 싣고 AI 검토는 `not_performed`, 이유 `direct_review_not_shown`이다. A187이 후보를 싣게 바꿨다.
- 기본값: 이 결정의 기본 `excerpt`는 A189에서 `auto`로 바뀌었다.
- 대안:
  - 직접 경로에서도 발췌 경로의 역할을 함께 돌린다: 비용이 두 배이고 두 결과를 섞는 규칙이 다시 필요하다. 설정으로 경로를 고른다.
  - `auto`의 판 확인을 계획 때 한다: 계획은 프로세스를 실행하지 않는다는 처리기 계약을 깬다.
  - 세션 사이 병합을 위한 마지막 작업을 둔다: 세션이 끝나기를 기다리는 장벽 단위가 생긴다. 같은 내용이면 같은 ID라 병합은 읽는 쪽이 한다.
  - 실패한 세션의 제출도 후보로 만든다: 결과 정의(A185의 `failed`)와 어긋난다. 기록에만 남긴다.

**A186 — 직접 경로의 후보를 두 번의 독립 실행으로 다시 확인하고(`review.recheck.rNNN`, 기록 스키마 0.10, 단계 `recheck`), 직접 검토 세션의 계획·결과·기록 규칙을 고친다(A185를 고친다).** (기록 2026-12-19) REQ-010/011/012/013, REQ-026/027, NFR-007/008과 TC-1546~TC-1549, TC-1551~TC-1557에 대해 다음을 확정한다. 이 재확인은 A241이 지웠다.

- 배경: 직접 경로에서 후보를 가려내는 검증은 다시 확인뿐이다. 측정한 지침(A184의 묶음 `review_path.recheck`)과 답 읽기 규칙으로 플랫폼이 결론과 인용을 읽고 판단은 구조화 데이터로만 한다. A185의 독립 검토에서 계획·결과·기록 크기의 허점이 나와 함께 고친다.
- 결정(다시 확인):
  - 작업: 세션 뒤에 `review.recheck.r001`~`r030`(판정에 필요하지 않음)을 둔다.
    - 각 slot은 스케줄 단위 하나이고, 모든 세션 단위가 끝난 뒤 시작하며(장벽이 세션만 기다림) `review_parallel`만큼 함께 돈다.
    - slot k는 받은 세션들의 서로 다른 후보 가운데 심각도, 계획 순서, ID 순으로 k번째다. 후보가 없으면 `skipped_policy`(`no_recheck_candidate`, 할 일 없음)다.
    - 30개를 넘는 후보와 단계 시작 뒤 4시간이 지나 시작한 slot은 실행하지 않고 기록한다(`recheck_candidates_over_limit`, `not_run`/`recheck_wall_time`).
  - 실행: 후보마다 독립 실행 둘. 실행마다 새 질문 호출(도구 없음, 10분)과 새 세션(읽기·검색·목록만, 제출 도구 없음)을 쓴다.
    - 답하기와 비교는 합쳐 15분이다. 후속(질문 형식, 답하기가 한도에 닿은 뒤의 비교, 한도, 형식)은 한 번씩 10분이다.
    - 실행 1이 유효하게 반박하면 실행 2는 보내지 않는다. 일시적인 공급자 실패나 시간 한도로 실패한 실행은 한 번 더 한다.
  - 판단: 결론은 마지막 `결론:` 줄, 인용은 비교와 그 후속의 `경로:줄`이다.
    - 인용마다 스냅샷, 줄 범위, 그 실행의 세션이 읽은 범위(겹침·포함)와 검색 줄을 검사한다. 끝이 같은 경로로 푼 것은 그렇게 기록한다. 유효한 인용은 겹침이나 검색 줄이다.
    - 반박에 유효한 인용이 없으면 `undetermined`(`refutation_citation_invalid`)다.
    - 결합은 반박 하나면 `refuted`, 두 실행 모두 `stands`면 `supported`, 둘 다 답했으면 `inconclusive`, 그 밖은 `not_rechecked`(후보 `unreviewed`)다.
    - 모델의 근거 글(`reason_text`)은 걸러서 설명으로만 둔다.
  - 기록: 단계 `recheck`의 `recheck` 부분에 대상, 결합 결과, 후보 수, 실행을 둔다.
    - 대상은 종류, 세션 작업, 후보 ID 또는 관측 ID, 그 기록의 SHA-256, 심각도다.
    - 실행은 결과, 모델의 결론 단어, 실패 이유, 다시 함, 후속, 질문, 인용, 근거 글, 도구 요약이다.
    - 반박 줄은 `origin: cited` 근거 발췌다. 호출에는 `session_step`과 `run`이 있다. 대상 세션 기록은 같은 digest로 상류에 있다.
    - 같은 모양이 정적 분석 결과의 다시 확인(`target.kind: observation`)을 담는다.
  - 정리와 취소는 세션과 같다(`recovery_required`, `cancelled`). 보고서는 이 빌더에서 기록을 검증하고 제한만 싣는다.
  - 도구 사용: 답하기 세션에 코드가 한 줄도 주어지지 않은 실행은 결론 단어와 관계없이 실패(`recheck_no_tool_use`)이고 다시 하지 않는다.
    - 주어진 줄은 읽기로 준 줄 범위와 검색 결과 줄의 합(`code_lines_served`)이다. 거절된 호출과 목록은 세지 않는다. 호출을 시도한 것만으로는 코드를 읽은 것이 아니기 때문이다.
    - `undetermined`로 두지 않는다. `undetermined`는 답한 결과라서, 그런 실행 둘이 `inconclusive`로 합쳐져 기록이 받아지고 정적 행이라면 근거 없이 참고로 옮겨지기 때문이다.
    - 기록 검증은 `code_lines_served`가 0인 답한 실행을 거부한다. 그래서 `supported`는 늘 두 실행이 모두 코드를 받았다는 뜻이다.
  - 도구 예산에 끊긴 답하기: 코드를 읽었으면 결론은 그대로 답한 것으로 세고(반박은 여전히 유효한 인용이 있어야 한다) 실행에 `answers_budget_cut`, 기록에 제한 `recheck_answers_budget_cut`을 남긴다. 조사가 끊긴 사실은 조용히 묻히지 않는다. `answers_cut`만 있으면 시간 한도다.
  - 실패의 갈래: 일시적인 실패(`opencode.TransientFailure`)만 한 번 더 한다. 도구 호출 예산에서 끝난 실행은 다시 하지 않는다.
    - 되풀이될 실패로 실행 1이 끝나면 실행 2를 시작하지 않고 결합은 `not_rechecked`다.
    - 되풀이될 실패: 인증 실패, 없는 모델, 쓸 수 없는 설정(`model_not_configured`·`model_configuration_unusable`·`model_endpoint_not_configured`·`model_name_invalid`·`model_compatibility_unsupported`·`invalid_opencode_share`), 지침 오류 `review_instructions_invalid`, `exploration_unavailable`, 세션이나 세션 상태를 열지 못함 `review_input_unavailable`, 그 밖에 일시적이지 않은 공급자 답.
    - 모델의 행동(질문 없음, 읽지 못한 답, 도구를 쓰지 않음, 예산에서 끝남)으로 끝난 실행 1 뒤에는 실행 2가 돈다.
  - 호출 전 실패: 세션을 열지 못해 호출 하나 없이 실패한 실행도 기록에 남는다. 호출이 없는 실행은 실패한 실행뿐이다.
  - 취소: 입력을 읽다가 attempt 취소로 멈춘 slot과 세션 작업은 `cancelled`로 끝난다.
  - 세션 수: slot은 세션 수를 attempt 일정이 가진 계획의 세션 작업 키에서 읽는다. 세션 배치를 다시 계산하면 스냅샷의 모든 출하 코드 파일을 다시 읽어야 해서다. 일정 없이 차례로 돌 때만 다시 계산하고, 그 계산도 파일마다 줄 수를 한 번만 센다.
  - 직접 경로를 골랐는데 세션을 하나도 계획하지 못해 발췌 경로처럼 계획하면 역할 기록마다 `review_path_no_session`을 남긴다(`auto`가 발췌 경로를 고를 때처럼). 조용히 바꾸지 않는다.
  - 인용의 뜻: 유효한 인용은 인용한 줄이 그 실행의 세션에 실제로 주어졌다는 것을 증명할 뿐 그 줄이 주장과 관련 있다는 것은 증명하지 않는다. 그래서 반박 줄을 근거 발췌로 남기고 보고서가 보여 주어 읽는 사람이 판단한다.
  - 시간 한도의 뜻: 4시간은 시작을 막는 문이다. 시작한 slot은 끝까지 가므로 단계는 4시간을 넘을 수 있다. 가장 늦은 경우는 4시간 직전에 시작한 slot 하나의 몫으로, 실행 둘과 실행마다 한 번의 다시 하기가 모두 한도까지 가면 약 4시간 20분이 더해진다.
- 결정(직접 검토 세션, A185를 고친다):
  - 시작 영역은 기록 규칙(경로, 비밀정보 모양 아님)으로 거른다. 거르지 않으면 받은 세션도 기록 검사에서 `review_record_invalid`로 끝나 발견을 모두 잃었다.
  - 두 단계로 자른 영역이 일반 세션보다 적으면 6단계까지 더 내려간다. 그래도 적으면 같은 영역을 두 세션까지만 주고, 영역 수의 두 배를 넘는 일반 세션은 계획하지 않으며 `plain_wanted`·`plain_planned`와 `session_areas_fewer`를 남긴다. 같은 영역의 세션 둘은 서로 독립인 두 번의 읽기이지만 셋부터는 같은 곳을 다시 읽는 비용이 크다.
  - 문서 대조 세션은 문서(Java API 문서 포함)가 있으면 코드가 없어도 계획한다. 코드도 문서도 없으면 발췌 경로처럼 계획한다.
  - 코드를 한 줄도 받지 못한 세션은 `failed`(`session_no_tool_use`)다. 읽기로 준 줄과 검색 결과 줄이 없는 경우이고, 거절된 호출과 목록만 있는 경우도 든다.
  - 원문 읽기가 실패한 세션(세션 요약이나 후속의 `exploration_source_failed`)도 `time_limit`이 아니라 `failed`다.
  - 최종 글 항목은 그 세션의 도구가 보여 준 줄과 겹치는 위치일 때만 후보다.
  - 세션 후보(`origin: session`)는 발견 ID만 가리키고 글을 다시 싣지 않는다. 그래도 기록이 1 MiB를 넘으면 주장·이유를 240바이트로 자르고 뒤의 발견부터 빼서라도 기록을 남긴다(`texts_cut`, `findings_dropped`, `session_texts_cut`).
  - 출력 없는 첫 메시지의 다시 보내기는 일시적인 공급자 실패에만 한다(`opencode.TransientFailure`). 인증 실패, 없는 모델, 요청 거절은 다시 보내도 같다.
- 대안:
  - slot 수를 후보 수에 맞춰 세션 뒤에 계획한다: 계획은 실행 전에 정해지는 키 목록이라 세션 결과를 볼 수 없다. 30개를 늘 두고 남는 slot은 할 일 없음으로 끝낸다.
  - 실행 2를 늘 보낸다: 유효한 반박 하나로 결과가 정해지므로 호출만 늘린다.
  - 실패한 실행 1 뒤에는 늘 실행 2를 보내지 않는다: 실행 2의 반박은 여전히 결과를 정하므로 모델의 행동으로 끝난 실행 1 뒤에는 보낸다. 설정이나 인증처럼 똑같이 되풀이될 실패 뒤에만 보내지 않는다.
  - 도구를 쓰지 않은 답을 `undetermined`로 둔다: 답한 결과로 세어 근거 없는 `inconclusive`와 정적 행의 이동을 만든다. 실패로 둔다.
  - 시간 한도를 실행 중에도 적용한다: 시작한 실행을 잘라 결과 없는 기록이 늘어난다. slot 시작 때만 본다.
  - 세션 후보에 글을 그대로 둔다: 최악의 경우 기록이 한도를 넘어 40분 결과를 잃는다.

**A188 — 직접 경로에서 보고서가 먼저 보여 줄 정적 분석 결과를 두 번의 독립 실행으로 다시 확인하고(`review.recheck.oNNN`), 그 결과로 행의 자리를 정한다.** (기록 2026-12-19) REQ-010/011/012/013, REQ-026/027, NFR-007/008과 TC-1567~TC-1569에 대해 다음을 확정한다. 재확인은 A241이 지웠다. 저장된 보고서의 자리는 그대로다.

- 배경: 정적 분석 영역의 기본 목록에는 코드에서 일어나지 않는 결과가 섞인다. 직접 경로는 이미 코드를 읽는 세션으로 후보를 다시 확인한다(A186). 같은 방법을 기본 목록의 정적 행에 쓰면 도구 진단을 바꾸지 않고 행의 자리만 고칠 수 있다.
- 결정:
  - 범위: 직접 경로에서만 한다. 검토 경로 설정 옆의 스위치 `recheck_static_off`(설정 `agent.model.recheck_static_off`, `codeye agent --model-recheck-static-off`, Hello `model_recheck_static_off`)로 끄고 기본은 켬이다. 끄는 값만 두므로 이전 설정과 Hello는 켬으로 읽힌다. 끄면 정적 slot을 계획하지 않는다.
  - 대상: 보고서가 정적 분석 영역의 기본 목록에 먼저 보여 줄 행이다. 구조 측정, 중복, 비밀정보는 대상이 아니다.
    - 행은 보고서의 도구 발견 하나다. 디코더의 묶음이고, 위치가 스냅샷과 같은 관측만 든다. 기록은 그 발견의 첫 관측 ID를 대상으로 쓴다.
    - 먼저 보여 줄지는 보고서의 등급 함수를 그대로 부르는 공용 함수(`report.StaticRowsShownFirst`, `report.GoVetRowsShownFirst`)가 정한다. 워커와 보고서가 같은 규칙을 쓰기 위해서다.
    - 저장소의 분석기 설정 기록은 이때도 보고서 패키지만 만들고 읽는다(TC-1247). 워커는 그 값을 열어 보지 않고 규칙에 돌려준다.
  - 모델에 보내지 않는 파일의 행과 읽기 도구가 거절할 경로(비밀정보처럼 보이는 경로 등)의 행은 다시 확인하지 않고 자리에 그대로 둔다. 고를 때 빼므로 slot도 실패 기록도 없고, 그 수는 정적 기록의 `withheld_rows`에 남는다.
  - 사람이 이미 처리한 행도 다시 확인한다. 워커는 처리 결과를 보지 않기 때문이다. 보고서는 그런 행을 전처럼 가린다.
  - 고르기: 후보처럼 심각도, 계획 순서, 관측 ID 순으로 slot `o001`~`o030`이 하나씩 맡는다. 30개를 넘는 행과 4시간 시작 문 뒤의 행은 다시 확인하지 않는다(기록 `recheck_candidates_over_limit`, `not_run`/`recheck_wall_time`). 행이 없는 slot은 `skipped_policy`(`no_static_recheck_row`)다.
  - 실행: A186과 같다. 글은 묶음 `review_path.recheck_static`의 것을 바꾸지 않고 채운다. 실행 1이 유효하게 반박하지 않는 한 실행 2는 늘 돈다. 아래 배치가 두 실행 모두 `stands`를 요구하기 때문이다.
  - 배치: 보고서는 `recheck.outcome`만 읽는다.

    | `recheck.outcome` | 행 |
    |---|---|
    | `supported` | 기본 목록에 남는다 |
    | `refuted` | 참고로 간다(반박, 고유 이유 코드) |
    | `inconclusive` | 참고로 간다(확인되지 않음, 고유 이유 코드) |
    | `not_rechecked`(`undetermined`+실패, `stands`+실패 포함), `not_run`, `cancelled`, `recovery_required`, 기록 없음 | 자리에 그대로 있다 |

    실행 하나의 `undetermined`만으로는 옮기지 않는다. 두 실행이 모두 답해야(`inconclusive`) 옮긴다. 코드를 받지 않은 답은 실패이므로(A186) 근거 없이 옮기는 일은 없다. 도구 예산에 끊긴 실행은 답한 것으로 세고 기록의 `recheck_answers_budget_cut`으로 드러난다. 도구의 원래 진단은 바꾸거나 지우지 않는다.
  - 이 배치 규칙은 정적 행 39개를 측정해 골랐다([평가 결과](EVALUATION-RESULTS.md#정적-분석-기본-목록을-다시-따져-보기2026-12-18)).
  - 기록: A186의 0.10 기록을 그대로 쓴다. slot `oNNN`은 대상 종류 `observation`과만 짝이 되고, 상류는 계획의 분석기 작업뿐이다. 대상은 분석기 작업 키, 관측 ID, 그 분석기 관측 artifact의 SHA-256, 행의 기본 심각도다. `candidates`는 다시 확인할 수 있는 먼저 보여 줄 정적 행 수다. 검증은 `record_sha256`을 그 기록의 상류와만 비교하므로, 행의 자리를 정하는 쪽은 그 값을 같은 시도에서 받아진 분석기 artifact와 비교해야 한다.
  - 보고서(생성기 41, TC-1570~TC-1571): 묶인 기록만 행을 옮긴다([보고서](REPORT.md#정적-분석-결과-다시-확인)).
    - 반박은 `recheck_refuted`(다시 확인: 문제 아님), 확인되지 않음은 `recheck_inconclusive`(다시 확인: 판단 보류)로 후보와 같은 이유 코드와 이름을 쓴다.
    - 이유는 행의 관찰 가운데 기본 목록에 있던 것에만 적는다. 다른 이유로 이미 참고인 관찰은 그 이유를 지킨다.
    - 행의 수는 후보의 수와 따로 `code_review.static_recheck`에 둔다. 답 없이 끝난 정적 slot은 후보 slot처럼 AI 검토를 `partial`로 둔다.
- 대안:
  - 후보 slot 30개를 정적 행과 나눠 쓴다: 후보와 정적 행이 서로의 자리를 빼앗는다. 종류마다 30개를 둔다.
  - 워커가 등급 규칙을 따로 구현한다: 보고서 규칙이 바뀌면 두 쪽이 어긋난다. 보고서 패키지의 새 파일에 공용 함수를 두고 보고서의 등급 함수를 부른다.
  - 실행 하나의 `undetermined`로도 옮긴다: 실행 하나의 판단으로 도구 결과를 내리게 된다. 두 실행이 모두 답한 결과만 쓴다.
  - 행의 진단을 고치거나 지운다: 도구 진단과 모델 판단을 분리하는 규칙에 어긋난다. 자리만 바꾼다.

**A189 — 검토 경로의 기본을 `auto`로 바꾼다. 키가 없는 설정도 `auto`이고, `auto`는 PR 실행에서 발췌 경로를 지킨다.** (기록 2026-12-19) REQ-010/011/012/013, REQ-026/027, NFR-007/008과 TC-1577~TC-1579에 대해 다음을 확정한다. 이 설정은 A241이 지웠다.

- 배경: 직접 검토 세션(A185), 후보 다시 확인(A186), 보고서 표시(A187), 정적 분석 결과 다시 확인(A188)이 모두 들어왔다.
  - 로드맵은 새 경로를 측정이 목표를 넘을 때 기본으로 한다. 측정은 업그레이드 뒤의 서비스와 똑같이 돌아야 하고, 그런 서비스의 설정에는 `review_path` 키가 없다. 그래서 기본값 자체가 직접 경로를 골라야 한다.
- 결정:
  - 기본은 `auto`다. 설정 JSON, `codeye agent --model-review-path`, Hello `model_review_path`, 관리 API의 `review_path`에서 값이 없으면 `auto`이고(이전 감독자의 Hello가 실은 `auto`도 같게 읽는다), `auto`는 싣지 않는다. 명시한 `excerpt`·`direct`는 뜻이 그대로이고 플래그와 Hello에 실린다. 이전 판이 쓴 설정과 저장한 설정은 키가 없으므로 `auto`로 읽는다. 프로젝트나 실행에는 경로 설정이 따로 없다.
  - `auto`의 조건은 `opencode.DirectReviewChoice`의 주석 한 곳에 순서대로 둔다: 모델 설정, home 로그인의 공급자, 판을 앎, 2.x 이상, 공급자를 읽음, 직접 읽기 설정, 도구 호출 확인, PR 실행 아님. 처음 어긋난 조건의 이유로 발췌 경로를 고르고 역할 기록마다 그 이유를 제한으로 남긴다. 조용히 바꾸지 않는다.
  - 판은 호출이 실제로 쓰는 실행 파일의 판이다. 서비스 사본이 돌면 사본 기록의 판(예: PATH의 실행 파일이 다른 판이어도 사본의 2.4.5)이다. 설정 파일의 모델, 확인한 패키지, 관리형 로그인, 2.4.5 사본이면 직접 경로다(`TestDefaultReviewPathOnTheKeptCopy`).
  - 시험하지 않은 2.x 판도 직접 경로다. 사용을 막지 않고 호출에 `opencode_version_untested`가 남는다(허용적인 기본값과 한계 기록).
  - PR 실행: `auto`는 발췌 경로를 지키고 `review_path_pull_request`를 남긴다. 발췌 경로는 PR이 바꾼 파일을 먼저 검토하는데, 직접 경로의 세션은 어느 파일이 바뀌었는지 듣지 않기 때문이다. 명시한 `direct`는 PR에서도 직접 경로다. PR 댓글은 두 경로를 모두 싣는다.
  - 실행 프로필: `deep-review`, `focused`(전용 워커가 없어 같은 처리기다), `with-tests` 모두 `auto`를 따른다. `with-tests`의 테스트는 경로와 관계없이 돌고 보고서에 실린다. 관찰한 테스트 결과를 검토에 쓰는 것은 발췌 경로의 검증 역할뿐이고 직접 경로의 세션은 받지 않는다.
  - 모델이 없으면 바뀌는 것이 없다. 실행은 전처럼 AI 검토 없이 끝난다.
  - 입력이 같은 예약 실행의 생략(A97)에서 `review_path_configured`와 `review_path_pull_request`는 같은 입력이면 되풀이되는 것이다. 실행 종류와 설정이 키에 있기 때문이다.
    - OpenCode 판과 모델 설정을 그때 읽어 정하는 `review_path_opencode_unknown`·`review_path_opencode_unsupported`·`review_path_tools_not_verified`·`review_path_tools_verified`는 `opencode_version_unsupported`처럼 되풀이된다고 보지 않는다.
    - 경로 이유 상수는 `Reason` 이름으로 두어 코드 검사가 찾는다. 워커의 `review_path_`·`session_`·`recheck_` 상수를 검사가 못 찾으면 시험이 실패한다.
  - 직접 경로에 닿는 설정을 문서에 그대로 적는다. 이 변경은 새 동작을 더하지 않는다.
    - 쓰이는 것: 모델, 모델 전체의 `effort`(세션·다시 확인 메시지에도 간다), `review_parallel`, `recheck_static_off`.
    - 쓰이지 않는 것: `review_max_calls`(세션과 다시 확인은 호출 상한을 세지 않는다), `timeout_seconds`(메시지마다 정한 시간, 그 안의 단계 제한 5분은 A190의 코드 상수), `review_output_tokens`·`review_request_bytes`, `roles.<역할>`의 값, `explore`·`explore_budget`, 비교 후보 옵션.
    - 발췌 경로의 호출 상한으로 비용을 묶은 운영자는 업그레이드 안내에서 그 상한이 직접 경로에 걸리지 않는다는 것을 읽는다.
  - 계획한 경로는 실행 끝까지 간다.
    - 업그레이드 전에 발췌 경로로 계획한 실행이 업그레이드 뒤에 이어지면(이제 `auto`가 직접 경로를 고르는 노드) 역할은 계획대로 돌고 기록마다 `review_path_changed`를 남긴다. 전에는 `review_path_no_session`이 남아 읽을 것이 없었다는 잘못된 이유가 되었다.
    - 반대로 직접 경로로 계획한 세션과 다시 확인 작업은 발췌 경로에서 `review_path_changed`로 실패한다.
- 대안:
  - `auto`에 시험한 OpenCode 판만 받는 조건을 더한다: 새 2.x 판으로 올린 노드가 목록을 고칠 때까지 발췌 경로로 돌아간다. 막지 않고 한계를 기록한다.
  - PR 실행도 직접 경로로 한다: 바뀐 파일을 먼저 보지 않는 PR 검토가 된다. 세션이 바뀐 파일을 듣게 되면 다시 본다([평가](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION.md#분석-성공률과-정확도)).
  - `with-tests`는 발췌 경로를 지킨다: 테스트 결과를 검토에 쓰지 않는 차이보다 직접 경로의 이득을 택한다. 차이는 문서에 적는다.
  - 기본은 그대로 두고 서비스 설정에 `review_path`를 쓴다: 측정이 업그레이드한 서비스와 다르게 돌고, 운영 설정을 고쳐야 한다.

**A190 — 세션 호출의 한 단계에 5분 제한을 두고, 끊긴 첫 메시지를 새 세션에 다시 보내며, 단계를 끝내지 못하는 모델은 attempt 끝까지 보류하고, 세션 답 앞의 생각 글을 뗀다.** (기록 2026-12-19) REQ-010, REQ-026/027, NFR-007과 TC-1584~TC-1592에 대해 다음을 확정한다. 첫 메시지를 다시 보내는 부분은 A241이 지웠다. 단계 제한과 보류, 생각 글을 떼는 규칙은 그대로다.

- 배경: 직접 경로를 자체 서빙 모델(OpenCode 2.4.5)로 돌렸을 때, 모델이 긴 되풀이 생각에 빠지면 한 단계가 몇 분이고 열려 있었다.
  - 40분 검토 세션 셋에서 도구 호출 없는 한 단계가 430초, 1,218초, 1,558초(한 단계에 생각 토큰 57,882개)였다. 셋 가운데 둘이 제출 0건으로 `failed`/`model_timeout`으로 끝났다. 10분 후속 메시지도 셋 가운데 둘이 토큰 없이 멈췄다.
  - 마무리 안내는 도구 결과에 붙어 가므로 한 단계에 갇힌 세션은 그것을 보지 못했다(`wrap_up_call` 없음).
  - 도구 없는 다시 확인 질문 호출 넷은 첫 단계에서 8분 넘게 아무 출력이 없었다. 같은 설정의 건강한 단계는 2~40초(가장 길게 130초)였다.
  - 한 단계를 묶는 것이 없어 폭주한 단계 하나가 세션 전체를 먹고, 답을 끝내지 못하는 모델은 실행마다 몇 시간을 썼다.
  - 이 모델은 도구를 쓸 때 생각을 답 글 앞에 `[THINK]` 덩어리(2만~19만 8천 자)로 넣었다.
- 결정:
  - 단계 제한: 세션 역할(`session`, `recheck`)의 호출은 실행하는 동안 이벤트 줄을 지켜본다. 완성된 이벤트 줄이 5분(`SessionStepLimit`) 동안 없으면(시작부터 첫 이벤트까지 포함) 제한시간과 같은 프로세스 트리 정지와 정리 확인으로 끊는다.
    - 사유는 `model_step_timeout`이고 공급자 실패가 아니다(상태·종류 없음, 공급자 보류 없음).
    - 세션 ID와 끝낸 단계의 토큰은 `model_timeout`처럼 남고, 정리가 확인되면 세션은 다음 메시지를 받을 수 있다. 답은 끊기 전에 단계를 하나라도 끝냈는지 말한다.
  - 직접 검토 세션: 첫 메시지가 단계 제한에 끊기면 그 OpenCode 세션을 닫고, 새 세션에 같은 첫 메시지를 남은 시간으로 보낸다(`session_step` `restart`).
    - 조건은 프로세스가 실제로 돌았고, 정리가 확인됐으며, 다시 보낸 횟수가 2(`SessionRestarts`)보다 적고, 세션 작업의 첫 보내기부터 잰 40분 가운데 5분 이상이 남은 것이다.
    - 도구 상태(받은 제출, 보낸 범위, 도구 호출 예산, 마무리 시계, 도구 기록)는 같은 것을 잇는다.
    - 다시 보낼 수 없으면 다른 한도처럼 마무리 안내를 켜고 후속 메시지를 보내며 결과 규칙은 그대로다.
    - 다시 보낸 메시지가 한도가 아닌 이유로 끝나도 한도에 닿은 세션으로 보아 앞의 제출을 잃지 않는다. 보류로 보내지 않은 첫 메시지의 세션은 `model_step_timeout`으로 실패한다.
    - 기록은 `restarts`와, 단계 제한에 끊기거나 보류로 보내지 않은 메시지가 있으면 제한 `session_step_cut`을 담는다.
    - 공급자 실패 뒤 한 번 다시 보내기는 그대로이고 따로다. 세션 작업의 시간은 40분과 후속 10분 안이다(공급자 실패 뒤 다시 보내기는 따로).
  - 다시 확인: 답하기 메시지의 단계 제한은 `model_timeout`과 같은 한도 갈래이고 실행에 `answers_step_cut`을 더 남긴다. 비교가 끊기면 한도 후속을 보낸다.
    - 질문 호출과 한도·형식 후속이 끊기면 실행이 `model_step_timeout`으로 실패하고, 일시적인 실패라 한 번 더 한다. 기록에는 제한 `recheck_step_cut`이 남는다.
    - 코드 줄 없는 답은 실패, 반박에는 유효한 인용, 결합 결과, 4시간 시작 문, 되풀이될 실패 뒤 실행 2 생략은 그대로다.
  - 보류: 단계를 하나도 끝내지 못하고 단계 제한에 끊긴 세션 호출은 표시 하나다. 한 attempt에서 사이에 단계를 끝낸 세션 호출 없이 표시가 넷(`stepStrikes`)이 되면 그 모델을 attempt 끝까지 보류한다.
    - 그 뒤 세션 호출은 프로세스 없이(`not_started`) 바로 `model_step_timeout`으로 끝나고 앞선 결과 때문임을 기록한다(`step_limit_earlier`, 요청 digest·크기·버전·usage 없음).
    - 표시는 끊김마다 attempt scratch의 파일 하나여서 함께 도는 작업이 동시에 써도 잃지 않는다. 단계를 끝낸 호출은 표시를 지우고 보류는 지우지 않는다.
    - 보류로 끝난 호출은 세션을 다시 보내거나 후속을 받지 않는다. 다시 확인에서는 되풀이될 실패라 다시 하지 않고 실행 2도 시작하지 않는다.
  - 답의 생각 글: 세션 역할 호출의 답은 마지막 단계의 글에서 맨 앞의 생각 글 한 덩어리를 떼고 남은 글의 앞 공백을 지운 것이다.
    - 생각 글은 공백 뒤 `[THINK]` … `[/THINK]` 또는 `<think>` … `</think>`이고, 적힌 대소문자 그대로, 첫 닫는 태그까지다.
    - 닫는 태그가 없으면 답이 비고 쓰는 작업의 빈 답 규칙을 따른다. 태그로 시작하지 않는 글과 중간의 태그는 그대로다.
    - 질문 호출의 답이 답하기 메시지에 그대로 들어가고 질문·인용·결론을 글에서 읽으므로, 앞의 생각 글이 숨긴 주장과 거짓 질문·인용을 실어 나르지 않게 한다. 토큰 수는 바뀌지 않는다.
  - 빈 답: 세션 역할 호출의 답 글이 비어 끝나면(`model_answer_empty`, 생각 글뿐인 답 포함) 두 흐름은 그것을 실패한 메시지가 아니라 내용 없는 답으로 읽는다.
    - 직접 검토 세션에서는 스스로 끝난 첫 메시지·다시 보낸 메시지·후속처럼 판단하고(원문 읽기 실패와 코드 없는 세션 규칙은 그대로), 받은 제출이 후보가 된다. 세션의 결과는 제출 도구로 낸 것이고 상태는 구조화 데이터로 정하므로 빈 마지막 글이 제출을 잃게 하지 않는다.
    - 다시 확인에서는 빈 질문 답이 질문 없음(형식 후속 한 번), 빈 답하기가 보통 답(비교로 감), 빈 비교·한도 답이 결론 없음(형식 후속 한 번)이다.
    - 호출 기록의 결과는 `model_answer_empty` 그대로이고 검토 요청은 바뀌지 않는다.
  - 보고서는 세 코드의 쉬운 이름만 더한다. 보고서 규칙은 바뀌지 않아 생성기 번호를 올리지 않는다. 보고서의 호출 목록에는 `step_limit_earlier`를 싣지 않는다(호출 결과 코드로 읽힌다).
- 하지 않는 것: 운영자 설정은 두지 않는다. 5분, 두 번, 네 번은 코드 상수이고 시험에서만 바꾼다. 검토 요청(발췌 경로)의 호출은 바이트까지 그대로이고 단계 제한도 생각 글 떼기도 없다. 새 지침 글은 없다. 같은 첫 메시지를 다시 보낼 뿐이다.
- 남는 위험: 첫 메시지가 단계 제한에 끊길 때까지 코드를 한 줄도 읽지 못한 세션은 `session_no_tool_use`로 실패하고 사유가 `model_step_timeout`으로 바뀌지 않는다(제한 `session_step_cut`이 끊김을 알린다). 이벤트 없이 끊긴 첫 메시지는 세션 이름이 없어 같은 세션으로 후속을 보낼 수 없다(`session_lost`). 다시 보내기는 새 세션이라 이 경우에도 돈다.

**A195 — 세션·다시 확인 작업이 한도로 직접 끝낸 프로세스는 그 작업이 결과에 적으면 성공의 근거로 받는다.** (기록 2026-12-19) REQ-010/022/026, NFR-008과 TC-1605~TC-1609에 대해 다음을 확정한다. 세션과 다시 확인 작업은 A241이 지웠다. 한도로 끝낸 프로세스를 받는 규칙은 단계의 작업이 쓴다.

- 배경: 직접 경로의 세션은 플랫폼이 한도(단계 제한, 메시지 시간 제한, 도구 호출 예산)로 끊어도 제출이 있으면 `time_limit`으로 받고, 작업은 `succeeded`를 돌려준다(A185·A186·A190).
  - 그런데 워커의 일반 검사는 기록된 실행 가운데 `exited`가 아닌 것이 하나라도 있으면 성공을 `failed`/`handler_error`로 낮춘다. 한도로 끊긴 세션에는 플랫폼이 OpenCode 프로세스를 직접 끝낸 실행이 늘 있다.
  - 실제 모델 실행의 세션 작업 하나는 `exited` 셋, 단계 제한으로 끝난 `cancelled`(`context_cancelled`) 하나, 시간 제한으로 끝난 `cancelled`(`context_deadline`) 둘이었고 모두 정리가 확인됐다. 기록은 `time_limit`, 제출 3, 후보 1이었다.
  - 보고서는 세션을 받음으로 셌는데(`sessions.accepted` 1, `time_limit` 1) 작업은 `failed`/`handler_error`였고 단계도 실패로 셌다. "제출한 것은 남는다"는 설계와 작업 상태가 어긋났다.
- 노출을 코드에서 따져 본 결과: 세 경우 모두 실제다.
  - 시간 제한으로 끝난 세션: 첫 메시지·다시 보낸 메시지·후속이 끊기고 제출이 있다.
  - 다시 보낸 뒤 완료한 세션: 첫 메시지가 단계 제한에 끊기고 다시 보낸 메시지가 답했다.
  - 끊긴 단계가 있는 다시 확인: 끊긴 답하기 뒤의 비교, 끊긴 비교 뒤 답한 한도 후속, 끊겨 실패한 뒤 다시 한 실행, 실패한 실행 옆에서 다른 실행이 반박한 slot.
  - 같은 꼴이 둘 더 있다. 공급자가 반복 실패해 감시가 끝낸 첫 메시지를 새 세션으로 다시 보낸 경우와, 버전 확인이 자기 제한시간에 끊긴 메시지다.
- 결정:
  - 세션 역할 호출은 자기가 한도로 끝낸 모델 프로세스(또는 버전 확인 프로세스)의 식별자를 답에 싣는다(`opencode.Reply.Stopped`).
    - 조건은 정리가 `confirmed`이고, 상태가 `timed_out`(프로세스 타이머)이거나 `cancelled`이며, 그 호출 context의 원인이 호출 자신의 기한·단계 제한·도구 호출 예산·공급자 감시인 것이다.
    - attempt 취소처럼 호출자의 context가 끝낸 프로세스와 원문 읽기 실패로 끝낸 프로세스는 싣지 않는다. 원문 읽기 실패는 한도가 아니라 플랫폼의 실패이고 세션은 그 이유로 실패한다.
  - 세션·다시 확인 작업은 모든 메시지의 식별자를 모은다(`roleStage.stopped`). 결과가 성공일 때만 작업 결과에 적는다(`analysis.TaskResult.StoppedAtLimit`). 성공은 `completed`·`time_limit` 세션, `supported`·`refuted`·`inconclusive` slot이다.
    - 그 메시지들은 모두 끝난 이유와 함께 기록의 호출로 남고 결과 판단에 들어갔기 때문이다. 실패·취소·복구 필요인 작업은 아무것도 적지 않는다.
  - 워커의 검사(`executionsSupportSuccess`)는 실행마다 이전 규칙을 그대로 적용한다.
    - 다만 적힌 식별자(PID와 시작 시각이 모두 같음)의 실행이 `cancelled`나 `timed_out`이고, 정리가 `confirmed`이고, stdout이 잘리거나 불완전하지 않으면 받는다(`analysis.LimitStopped`).
    - 적히지 않은 프로세스, 다른 방식으로 끝난 프로세스(신호로 스스로 죽음, 시작 실패, 거부), 정리가 불확실한 프로세스, 잘린 stdout은 예전처럼 성공을 막는다. 이렇게 하는 handler는 세션과 다시 확인뿐이다.
  - 결과 manifest의 실행에 선택 필드 `stopped_at_limit`(`true`만 쓴다)을 둔다. 워커가 같은 규칙으로 받은 실행에만 붙는다. manifest 검증은 성공한 작업에 `exited`가 아닌 실행이 있으면 이 표시를 요구하고, 이 표시는 `cancelled`·`timed_out`이고 정리가 `confirmed`이며 stdout이 잘리지 않은 실행에만 허용한다. 보고서 builder는 같은 검증으로 manifest를 읽는다. 표시가 없는 manifest는 이전과 같다.
  - 호환: 이전 controller의 보고서 builder는 결과 manifest를 엄격히 읽어 `stopped_at_limit`을 모르고, 성공한 작업의 `cancelled` 실행도 거절한다. 그러면 그 attempt의 manifest 전체가 거절된다. 그래서 controller가 작업에 표지 `limit_stops: true`를 실을 때만(에이전트가 그대로 넘긴다) 워커가 `StoppedAtLimit`을 따른다. 표지가 없으면 워커는 그것을 지우고 이전처럼 그 작업을 `handler_error`로 끝내며 표시도 쓰지 않는다(`repository_settings`·`tool_settings`와 같은 방식, A114·A143). 표지는 분석 환경 digest의 작업 필드에 든다.
  - 판 번호: 결과 manifest의 `schema_version`(0.1)은 그대로다. 필드는 선택이고 이전 manifest는 그대로 읽히기 때문이다. 보고서 스키마와 생성기 번호도 그대로다. 보고서의 실행 목록은 이 표시를 옮기지 않고, 세션 수·단계 상태·AI 검토 상태는 이제 같은 작업 상태에서 나온다.
- 대안:
  - 검사가 `context_cancelled`·`context_deadline`을 모두 받는다: 어떤 handler든 한도 아닌 취소를 성공으로 바꿀 수 있어 검사가 전부 약해진다.
  - 세션이 끊긴 실행을 기록에서 뺀다(`unreported`도 쓰지 않음): 실행 기록은 워커가 직접 남기고 handler가 지울 수 없다. 지우면 정리 확인의 근거도 사라진다.
  - 작업 제약 코드 하나로 "한도로 끊긴 실행이 있다"고만 적는다: 어느 실행인지 말하지 않아, 같은 작업의 다른 원인으로 끝난 실행까지 덮는다.
  - 보고서가 직접 경로 세션 수를 기록 대신 작업 상태로 센다: 워커의 다시 확인은 세션 기록으로 후보를 고르므로, 보고서만 바꾸면 모든 다시 확인 slot이 계보 불일치로 버려진다. 이 결정 뒤에는 이 경우의 기록과 작업 상태가 같다. 남는 어긋남은 검사가 세션이 설명하지 않은 이유(적지 않은 정지, 잘린 stdout)로 성공을 막을 때뿐이다. 그때 작업 목록은 실패를, 세션 목록은 기록의 결과를 보인다. 이 경우를 고치는 것은 다시 확인의 후보 선택까지 함께 바꿀 때 한다.
- 결과: 한도로 끝난 세션과 다시 확인은 기록이 말하는 대로 `succeeded`이고 제약(`session_time_limit`, `session_step_cut`, `recheck_step_cut` 등)을 그대로 남긴다. 결과 manifest에서 그 실행은 `cancelled`·`timed_out`로 보이고 `stopped_at_limit`이 붙는다.

**A196 — 세션 역할도 effort와 출력 상한을 정하고, 출력 상한에서 멈춘 세션 메시지는 자기 사유로 끝나 새로 시도한다.** (기록 2026-12-19) REQ-010, REQ-022, REQ-026/027, NFR-007과 TC-1610~TC-1619에 대해 다음을 확정한다. 역할 설정, 선언한 출력 상한, 다시 확인의 새 시도, `session_cap_stops` 표지는 A241이 지웠다. 상한에서 멈춘 메시지의 사유는 그대로다.

- 배경: 직접 경로의 세션 역할 호출(`review.session.dNN`의 `session`, `review.recheck.rNNN`·`oNNN`의 `recheck`)은 모델 자신의 출력 한도로 나갔다.
  - 자체 서빙 추론 모델에서 요청의 출력 상한 칸에 131,072가 실렸다.
  - `agent.model.review_output_tokens`는 이 호출에 쓰이지 않았다. `agent.model.roles`는 두 역할을 거절했다(`roles.recheck is not a review role`). 운영자가 한 단계의 출력을 묶거나 이 역할에 따로 effort를 줄 수 없었다.
  - 그 모델은 가끔 한 단계 안에서 생각을 멈추지 않았다. 끊는 것은 5분 단계 제한(A190)뿐이었고, 다시 확인은 그 실행을 한 번 더 할 뿐이었다.
  - 끊김이 연달아 넷이면 attempt 전체가 보류되어 뒤의 호출을 보내지 않았다. 새로 하면 몇 초에 끝났을 실행이 끊길 때마다 5분을 썼다. 그러다 다시 확인 단계 전체가 멈출 수 있었다.
  - 출력 상한을 두면 같은 폭주 단계가 1분 남짓에 답 글 없이 끝난다. 그 메시지 앞의 메시지들이 쓴 시간은 그대로 든다.
  - OpenCode가 상한에 닿은 답 뒤에 이어 쓰기를 두 번까지 요청한다. 폭주한 메시지 하나는 상한 길이의 요청을 세 번까지 쓴다. 세 시도면 아홉 번까지다.
- OpenCode가 알리는 모양(2.4.5, 2.6.3, 루프백의 가짜 chat completions 서버, 유료 호출 없음, `TestLiveSessionCapStop`):
  - 상한에서 멈춘 단계는 `step_finish`(`reason: "length"`, 그 단계의 토큰)이고 생각만 한 단계에는 글 이벤트가 없다.
  - OpenCode는 같은 프로세스 안에서 이어 쓰기 요청을 두 번까지 보낸다.
  - 이어 쓰기가 답하면 요청은 둘이고 프로세스는 0으로 끝난다.
  - 이어 쓰기가 도구를 부르면 OpenCode가 도구 결과를 실어 한 번 더 요청하고, 요청 셋 만에 0으로 끝난다.
  - 이어 쓰기 단계들은 `length`가 아닌 `step_finish`로 보통처럼 끝난다.
  - 셋 다 상한에 닿으면 `error`(`type: "output-limit"`)를 내고 1로 끝난다. 도구를 쓰는 메시지도 같았다.
  - 전에는 이 메시지가 검토 요청처럼 `model_output_incomplete`(상한 표시)로 끝났다. 세션 기록에는 선언한 상한이 없었다.
- 결정:
  - 역할 설정: `agent.model.roles`와 `--model-roles`가 `session`·`recheck`의 `effort`와 `output_tokens`(다른 역할과 같은 범위)를 받는다.
    - `model`은 거절한다. 검토 경로 선택(`DirectReviewChoice`)과 공급자 보류·단계 제한 보류는 모델 자체를 기준으로 하기 때문이다.
    - `timeout_seconds`도 거절한다. 세션 메시지는 늘 자기 제한시간을 싣고 그것이 역할의 호출 제한시간을 대신하므로 적용될 곳이 없다.
    - `explore`는 조사·검증 역할만 받는다.
    - 셋 모두 조용히 무시하지 않는다. 설정 오류(`model_settings_invalid`)가 어느 설정인지 밝힌다.
  - 호출: 세션 역할 호출은 역할의 effort(없으면 `agent.model.effort`)를 보낸다.
    - `output_tokens`가 있으면 검토 역할과 같은 길로 그 호출의 출력 상한을 선언한다(`executor.ModelProvider.OutputTokens` → 모델 항목의 `limit.output`, relay는 relay 프로필). 답의 `OutputCap`이 그 값이다.
    - `output_tokens`가 없으면 아무것도 바뀌지 않는다. Claude `xhigh`·`max`의 64,000 기본 상한도 세션 역할에는 넣지 않는다.
    - 상한을 실을 수 없는 종류는 `model_setting_not_applied`를 남기고 상한 없이 보낸다.
  - 사유: 공급자가 출력 상한에서 멈춘 단계가 있는 세션 메시지는 `model_step_output_cap`(`opencode.ReasonStepOutputCap`)으로 끝난다.
    - 예외는 하나다. 상한에서 멈춘 단계가 모두 비었고(도구 호출이 없고, 글이 없거나 닫힌 맨 앞 생각 글 한 덩어리와 공백뿐) 메시지의 마지막 단계가 보통으로 끝난 메시지다. 그 메시지는 상한 단계가 없을 때와 같은 결과와 글을 갖는다. 글은 마지막 빈 상한 단계 뒤의 단계들 것만이다.
    - 생각 글을 여는 태그만 있고 닫는 태그가 없는 상한 단계는 빈 단계가 아니다. 이어 쓰기는 그 생각을 잇는다. 그래서 다음 단계의 글은 여는 태그 없는 생각의 뒷부분일 수 있다. 그 글을 답으로 받으면 생각을 결론으로 읽게 된다.
    - 빈 단계에는 이을 글이 없다. 그래서 이어 쓰기의 답은 조각이 아니라 처음부터 낸 답이다. 이 답을 버리면 정상 답을 버리고 실행을 새로 하게 된다.
    - 이런 메시지는 `model_step_output_cap`이다. 상한 단계에 답 글이 있었거나 도구를 부른 메시지, 마지막 단계가 상한 단계인 메시지, OpenCode의 `output-limit` 오류로 끝난 메시지다. 상한이 자른 글을 잇는 이어 쓰기 글은 조각일 수 있어 답으로 받지 않는다.
    - 빈 상한 단계 뒤 답한 메시지도 상한 단계가 있었음을 남긴다. 답의 `CappedSteps`가 그 수다. 기록에 `model_output_cap_reached` 제한이 붙는다. 호출 결과와 `output_cap`은 상한 단계가 없을 때와 같다(새 기록 필드는 없다).
    - `model_step_output_cap`은 빈 답·단계 제한과 다른 사유다. 공급자 실패가 아니다(상세·보류 없음).
    - 상한 표시(`OutputCapReached`, `CapStopped`)가 남는다. 그래서 기록에 `model_output_cap_reached` 제한과 호출의 `output_cap`이 붙는다.
    - 빈 상한 단계 뒤 공급자 오류 이벤트가 온 메시지는 그 공급자 실패다. 프로세스가 0으로 끝나든 1로 끝나든 사유·상세·보류가 같다. 빈 단계는 읽기를 멈추지 않으므로 그 뒤의 오류가 메시지의 결과다. 글이 있던 상한 단계 뒤의 오류는 상한 멈춤이다. 빈 상한 단계 뒤 오류 이벤트 없이 1로 끝난 메시지도 상한 멈춤이다.
    - 보고서의 `model_output_cap_reached` 이름은 "출력 상한에 닿음"이다. 답이 잘렸는지는 호출 결과가 말한다. 이 이름은 빈 상한 단계 뒤 받은 메시지에도 맞다.
    - 토큰은 끝낸 모든 단계의 합이다. 검토 요청은 그대로 `model_output_incomplete`다.
  - 다시 확인: 실행의 어느 메시지든 이 사유로 끝나면 그 실행은 실패하고 새 질문 호출과 새 세션으로 다시 한다.
    - 한 실행은 세 번(`record.RecheckCapTries`)까지 한다. 셋째 시도는 바로 앞 시도가 상한에서 멈췄을 때만 한다. 다른 일시적인 실패는 첫 시도 뒤 한 번만 다시 한다.
    - 답하기가 상한에서 멈추면 한도 갈래가 아니라 이 갈래다.
    - 메시지별 제한시간과 4시간 시작 문은 그대로이고 새 한도는 없다.
    - 세 번 모두 상한이면 실행은 `model_step_output_cap`으로 실패한다. 실행 2는 그대로 돈다.
  - 직접 검토 세션: 첫 메시지가 이 사유로 끝나고 정리가 확인되면 단계 제한에 끊긴 것처럼 다룬다.
    - 같은 다시 보내기 한도(둘, 남은 시간 5분 이상) 안에서 새 OpenCode 세션에 같은 첫 메시지를 보낸다. 더 보낼 수 없으면 후속을 보낸다.
    - 결과 규칙(`time_limit`, 앞의 제출 유지)도 같다. 제한 `session_step_cut`은 단계 제한에만 붙는다.
  - 보류: 상한에서 멈춘 호출(`model_step_output_cap`)은 단계 제한의 표시를 더하지도 지우지도 않는다.
    - 그 `step_finish`는 상한이 끝낸 것이라 모델이 단계를 마친 증거가 아니고, 단계 제한에 끊긴 것도 아니기 때문이다.
    - 빈 상한 단계 뒤 보통으로 끝나 답으로 받은 메시지는 단계를 끝낸 호출이라 표시를 지운다.
    - 단계 제한, 표시 수, 보류는 그 밖에 바뀌지 않는다.
  - 기록: 호출의 `output_cap`은 결과 `model_output_incomplete`나 `model_step_output_cap`에서만 받는다(`record.ValidCallOutputCap`, 스키마, 보고서 스키마).
    - 다시 확인 기록은 실행의 셋째 시도를 바로 앞 시도에 상한 호출이 있을 때만 받는다. 호출 상한은 36이다(`RecheckMaxCalls`).
    - 스키마의 호출 `attempt` 최대 7은 발췌 기록의 호출에만 건다. 전에는 다시 확인 기록에도 걸려, 호출이 여덟 개 이상인 다시 확인 기록이 스키마를 통과하지 못했다.
  - 호환: 이전 controller의 기록 검사는 `model_step_output_cap`의 `output_cap`과 셋째 시도를 거절해 그 기록 전체를 버린다.
    - 그래서 controller가 작업에 표지 `session_cap_stops: true`를 실을 때만 이 사유를 쓴다. 에이전트는 표지를 그대로 넘긴다. 워커는 그것을 `analysis.Job.SessionCapStops`로 handler에 준다.
    - 표지가 없으면 handler는 상한에서 멈춘 메시지를 `model_output_incomplete`로 읽고 기록한다. 상한은 그대로 남고, 이전 검사도 이 기록을 받는다. 세션을 다시 보내거나 실행을 다시 하지 않는다.
    - 표지와 상관없이 모든 controller에서 바뀌는 것이 둘 있다. 둘 다 이전 검사가 받는 기록이라 표지에 묶지 않는다.
      - 빈 상한 단계 뒤 마지막 단계가 보통으로 끝난 메시지는 받은 메시지다. 기록에 `model_output_cap_reached`가 붙는다(전에는 `model_output_incomplete`였다).
      - 상한에서 멈춘 호출은 단계 제한의 표시를 지우지 않는다(전에는 끝낸 단계가 있어 지웠다).
    - A114·A143·A195와 같은 방식이다. 표지는 분석 환경 digest의 작업 필드에 든다.
  - 판 번호: 기록 스키마 0.10, 보고서 스키마, 생성기 번호는 그대로다.
    - 새 값은 선택이고 이전 기록은 그대로 읽힌다.
    - 보고서는 새 코드의 쉬운 이름을 더한다. `model_output_cap_reached`의 이름은 "출력 상한에 닿음"으로 고친다. 이름은 보여 줄 때만 쓰여 생성기 번호와 상관없다.
- 대안:
  - 빈 상한 단계 뒤 이어 쓰기가 답한 메시지도 `model_step_output_cap`으로 끝낸다: 이을 글이 없는 이어 쓰기 답은 조각이 아닌데도 버리게 된다. 그 실행을 새로 하는 데 다시 상한 길이의 요청을 쓴다. 2.4.5·2.6.3 모두 이어 쓰기가 답하거나 도구를 부른 뒤 답하면 0으로 끝나 그 답을 그대로 읽을 수 있다.
  - 상한 단계에 답 글이 있어도 뒤의 답을 받는다: 뒤의 글이 앞의 잘린 글을 잇는 조각일 수 있어 결론으로 읽으면 안 된다.
  - 상한 멈춤을 `TransientFailure`에 넣는다: 직접 검토 세션의 공급자 실패 다시 보내기와 다시 확인의 한 번 다시 하기가 같이 바뀐다. 셋째 시도도 구분할 수 없다. 따로 둔다.
  - 답하기의 상한 멈춤을 한도 갈래(`limitReached`)로 보낸다: 이어 쓰기 조각 뒤의 비교를 결론으로 읽게 된다. 실행을 새로 한다.
  - 상한 멈춘 호출이 표시를 지운다: 폭주하는 모델이 상한과 단계 제한을 번갈아 내면 보류에 닿지 않는다. 표시를 더한다: 단계 제한이 아닌 것을 보류의 근거로 쓰게 된다. 둘 다 하지 않는다.
  - 표지 없이 쓴다: 이전 controller 아래에서 상한이 한 번만 나도 다시 확인 기록이 통째로 버려진다.
  - 세션 역할에 `model`·`timeout_seconds`를 받는다: 역할 모델이 경로 선택의 공급자 확인을 비켜 간다. 제한시간은 적용될 곳이 없어 조용히 무시된다.
- 남는 위험:
  - 키 파일 provider에서 상한을 정하면 문맥 한도도 검토 역할의 계산값(요청 바이트 + 16,384 + 상한, 도구를 쓰는 메시지는 직접 읽기 예산 96 KiB와 262,144를 더함)이 된다.
    - 이 값은 대개 모델의 실제 문맥보다 커서, 긴 세션에서 OpenCode가 대화를 요약하지 않고 공급자가 너무 긴 요청을 거절하는 쪽으로 갈 수 있다.
    - OpenCode 2.x의 OpenAI는 상한을 싣지 않는데(`model_setting_not_applied`) 관리 설정은 이 문맥을 그대로 선언한다.
    - OpenCode 설정 파일의 모델은 파일에 문맥 한도가 있으면 그 값을 쓴다(`TestSessionRoleCapAndEffortReachTheCall`).
  - 다시 확인 slot 하나의 가장 늦은 경우가 시도 넷의 몫에서 여섯의 몫으로 늘었다. 메시지별 제한시간과 4시간 시작 문은 상수 그대로다.
  - 빈 상한 단계 뒤의 답은 생각을 잃고 OpenCode의 이어 쓰기 지시("Break the remaining work into smaller pieces")를 받은 뒤 낸 것이다. 같은 메시지를 새로 했을 때보다 얕을 수 있다. 결과 사유는 보통이고, 기록의 `model_output_cap_reached`로만 구분된다.

**A197 — 플랫폼 도구가 아닌 도구 요청은 호출이 어떻게 끝났든 `policy_blocked`다.** (기록 2026-12-20) REQ-010, REQ-026, NFR-007과 TC-1630~TC-1638에 대해 다음을 확정한다.

- 배경: 모델 호출은 OpenCode의 JSON 이벤트 출력을 읽는다.
  - 플랫폼 도구(`codeye_*`, 도구를 연 호출만)가 아닌 `tool_use`와 `permission` 이벤트가 있으면 호출은 `policy_blocked`로 끝난다.
  - 이 규칙은 출력을 끝까지 읽는 경우, 곧 프로세스가 0으로 끝나고 출력이 잘리지 않은 경우에만 적용되었다.
  - 제한시간·단계 제한·도구 예산·공급자 감시가 끊은 호출, 0이 아닌 코드로 끝난 호출, 잘린 출력은 그 끝난 방식의 사유를 받았다. 출력 상한에서 멈춘 단계에 글이 있으면 읽기가 그 자리에서 멈춰 뒤의 이벤트를 보지 않았다.
  - 그래서 같은 도구 요청이 들어 있는 출력이라도 제한에 걸리면 보통의 한도 멈춤으로 읽혔다. 직접 검토 세션에서는 앞의 제출이 남고 세션이 `time_limit`으로 받아들여졌다. 같은 출력이 0으로 끝났다면 `policy_blocked`였다.
  - 한도로 끝난 메시지는 다시 보내기, 후속, 다시 확인의 셋째 시도로 이어진다. 그래서 이 차이가 결과를 크게 바꿨다.
- 결정:
  - 모델 호출의 출력은 프로세스가 어떻게 끝났든 같은 규칙으로 본다(`opencode.foreignRequest`). 받은 이벤트 줄을 순서대로 읽는다.
    - 플랫폼 도구가 아닌 도구 요청이나 권한 요청이 먼저 오면 호출은 `policy_blocked`다.
    - `error` 이벤트가 먼저 오면 기존 분류(공급자 실패, 상한 멈춤 등)를 따른다. 공급자 장애 규칙은 호출 기록의 HTTP 상태를 읽는다. 그래서 먼저 온 공급자 실패를 도구 요청이 가리지 않는다.
    - 읽을 수 없는 줄(끊겨 잘린 마지막 줄 등)은 건너뛴다. 잘린 줄 하나 때문에 한도 멈춤이 `model_output_invalid`가 되지 않는다.
    - OpenCode 2.4.5와 2.6.3은 거절한 도구 요청의 `tool_use` 줄을 다음 공급자 요청 전에 출력한다. 그 요청이 제한시간까지 붙잡혀 프로세스가 끝나도 그 줄은 받은 출력에 있다(`TestLiveLimitEndedMessageIsScreened`, 루프백의 가짜 서버).
  - 이 규칙은 시간 제한, 단계 제한, 도구 예산, 공급자 감시, 출력 상한 멈춤, 0이 아닌 종료 코드(오류 이벤트 없음, 표준 오류의 사용량 제한 문장 포함), 잘린 출력보다 앞선다.
    - 정리가 확인되지 않은 호출(`recovery_required`), attempt 취소(`cancelled`), 원문 읽기 실패(`exploration_source_failed`)는 자기 사유를 지킨다. 앞의 둘은 결과보다 정리와 취소를 먼저 확인해야 해서다. 원문 읽기 실패는 플랫폼의 실패라서다.
    - 0으로 끝났지만 도구 목록을 한 번도 받지 않은 직접 읽기 호출도 출력에 그런 요청이 있으면 `policy_blocked`다. 요청이 없거나 오류 이벤트가 먼저면 `exploration_unavailable`이다. 요청이 있는데도 `exploration_unavailable`로 남기면, 다시 보낸 메시지가 그렇게 끝난 세션이 `time_limit`으로 받아들여진다. 같은 요청이 `policy_blocked`보다 부드러운 결과를 받게 된다.
  - 끝까지 읽는 경우에도 출력 상한에서 멈춘 단계, 512 KiB를 넘은 글, `stop`이 아닌 마침 이유에서 읽기가 멈추면 나머지 출력을 같은 규칙으로 본다(`opencode.limitStop`). 세션 메시지·발췌 경로의 검토 요청·직접 읽기 요청이 같다.
  - `policy_blocked`로 끝난 호출은 보통으로 끝난 `policy_blocked` 호출과 같게 다룬다. 새 결과를 만들지 않는다.
    - 직접 검토 세션은 그 메시지를 다시 보내지 않고 후속도 보내지 않는다.
    - 다시 확인은 그 실행을 다시 하지 않는다. 모델 행동의 실패로 실행이 실패한다.
    - 단계 제한 표시는 보통의 `policy_blocked` 호출처럼 단계를 끝냈으면 지우고, 끝내지 못했으면 더하지 않는다.
    - 공급자 보류를 남기지 않는다. 호출 기록에 HTTP 상태·상한이 없다.
    - 호출이 한도로 끝낸 프로세스는 그대로 답에 싣는다(`Reply.Stopped`). 그 호출을 결과 판단에 넣은 작업이 성공하면 그 프로세스를 적는다(A195).
  - 직접 검토 세션에서 첫 메시지·다시 보낸 메시지·후속 가운데 하나라도 `policy_blocked`로 끝나면 세션은 `failed`(`policy_blocked`)이고 제출과 마지막 글의 항목은 후보가 되지 않는다(`sessionOutcome`).
    - 세션은 한 대화다. 막힌 메시지 안에서 낸 제출은 남길 수 없다. 첫 메시지가 막히면 이미 모든 제출을 버리므로, 뒤의 메시지도 같은 규칙을 따른다. 전에는 다시 보낸 메시지나 후속이 막혀도 제출이 있으면 `time_limit`이었다.
    - 순서: 정리 불확실(`recovery_required`), 취소, 원문 읽기 실패가 이것보다 앞선다. 이것은 코드를 받지 못한 세션(`session_no_tool_use`)보다 앞선다.
    - 앞의 셋은 결과보다 먼저 확인해야 하는 사실이다. 도구 요청은 코드를 받았는지와 관계없이 세션을 무효로 한다.
    - 실패한 세션이므로 한도로 끝낸 프로세스를 작업 결과에 적지 않는다. 다른 실패한 세션과 같다.
  - `policy_blocked` 규칙 자체는 바뀌지 않는다. OpenCode가 거절한 도구 요청도 요청이고, 허용하는 도구는 늘지 않는다.
  - 호환: 기록의 모양과 결과 코드는 그대로다. 이전 controller도 `policy_blocked` 호출과 제출이 있는 `failed` 세션을 이미 읽는다. 기록 검사는 세션 결과를 호출에서 끌어내지 않는다(받은 세션은 `completed`·`time_limit`, 실패한 세션은 후보 없음만 요구). 그래서 표지가 필요 없다.
- 대안:
  - 한도로 끝난 호출은 그대로 두고 보통으로 끝난 호출만 본다: 같은 출력이 제한에 걸린 덕분에 더 나은 결과를 받는다. 모델이 오래 걸릴수록 규칙이 약해진다.
  - 출력의 어디에 있든 도구 요청을 공급자 오류보다 앞세운다: 먼저 온 공급자 실패를 가려 공급자 장애 판단과 보류가 달라진다. 보통으로 끝난 호출의 순서 규칙과도 어긋난다.
  - 끝까지 읽은 출력도 처음부터 다시 본다: 지금은 순서 위반으로 `model_output_invalid`인 출력 일부가 `policy_blocked`로 바뀐다. 읽기가 한도에서 멈춘 경우만 나머지를 본다.
  - 요청된 도구의 이름을 호출 기록에 싣는다: 기록은 엄격히 읽힌다(`record.Decode`). 그래서 이전 controller가 새 필드가 있는 기록 전체를 버린다. 표지와 스키마·API·예시·검증 스크립트 변경이 함께 필요해 따로 한다.

**A199 — 기록 검증 하나 때문에 받은 답을 버리지 않는다. 워커는 기록 검증과 같은 항목 검사로 싣고, 끝내 거절되면 걸린 부분을 코드로 남긴다.** (기록 2026-12-21) REQ-010, REQ-026/027, NFR-008과 TC-1639~TC-1644에 대해 다음을 확정한다. 이 기록을 만드는 일은 A241이 지웠다.

- 배경: 다시 확인의 답에서 읽은 항목 하나가 기록 검증에 걸리면 기록 전체가 거절됐다.
  - `host.example:0` 같은 글은 인용 모양이라 0번 줄 인용으로 읽혔다. 워커는 그 인용을 실었고 기록 검증은 1보다 작은 줄을 받지 않았다.
  - 그래서 받은 답이 사라지고 작업은 `review_record_invalid`로 실패했다. 어느 규칙이 막았는지 남지 않았다.
  - 질문 번호 0은 1로 바꿔 실었다. 너무 긴 숫자는 넘쳐 그럴듯한 번호가 될 수 있었다.
- 결정:
  - 항목 검사를 기록 패키지가 내보낸다(`CheckRecheckCitation`, `CheckRecheckQuestion`, `CheckRecheckReason`, `CheckSessionFinding`, `CheckFinalTextCandidate`). 기록 검증이 같은 함수를 부른다. 워커는 실을 때 이 검사로 거르고, 걸린 항목은 세기만 한다(`citations_withheld`, `question_count`, `final_text_unsubmitted`). 근거 글은 비운다.
  - 반박의 유효한 인용은 실은 인용에서만 센다. 인용을 모두 잃은 반박은 `undetermined`(`refutation_citation_invalid`)다. 결합 결과는 늘 실행에서 정한다.
  - 기록 검증은 오류에 고정된 부분 이름을 단다(`citation`, `question`, `text`, `candidate`, `call`, `other`). 이름은 검증이 그 부분의 검사를 부르는 자리에서 붙인다. 메시지를 읽지 않는다(`record.BlockedPart`).
  - 다시 확인의 첫 쓰기가 인용·질문·근거 글 때문에 거절되면 모든 실행에서 그 부분을 빼고 한 번 더 쓴다. 남은 기록은 `review_record_reduced`와 부분 코드를 단다. 기록 검증의 규칙은 하나도 느슨하게 하지 않는다.
  - 끝내 거절된 기록은 다시 확인·세션·발췌 경로 모두 `review_record_invalid`와 부분 코드 하나(`review_record_part_*`)를 남긴다. 검증 메시지는 작업 결과에 싣지 않는다.
  - 세션 발견은 도구 서버가 받을 때 같은 한도로 검사하므로 기록 쓰기에서 다시 거르지 않는다. 세션 후보는 하나씩만 거르고 한꺼번에 버리지 않는다.
  - 번호 읽기는 `int`를 넘는 숫자를 -1로 읽는다. 측정 파서의 결과(`measured-rules.json`)에는 그런 입력이 없어 측정 규칙과 어긋나지 않는다.
  - 호환: 기록에 필드를 더하지 않았다. 이전 controller도 새 기록을 그대로 읽는다.
- 대안:
  - 기록 검증을 워커에 맞춰 느슨하게 한다: 0번 줄 같은 값이 보고서까지 간다.
  - 걸린 항목을 센 필드를 기록에 더한다: 기록은 엄격히 읽혀 이전 controller가 새 기록 전체를 버린다. 있는 셈으로 충분하다.
  - 0번 질문을 1번으로 고쳐 싣는다: 모델이 쓰지 않은 번호를 만든다.
  - 걸린 부분을 검증 메시지로 알린다: 메시지에 모델의 글이 들어갈 수 있고 닫힌 코드 집합이 아니다.

## 품질 평가

**A30 — 품질 평가 runner.** (기록 2026-11-19) REQ-006/011/013/027, NFR-010과 TC-120~122에 대해 정답 차단은 모델로 가는 모든 텍스트가 지나는 relay에서 하고 일치한 요청은 고치지 않고 막으며, 예산의 보장은 relay의 예약·상한이고 runner의 계획은 사전 거절이며, 지표의 분모는 사람이 판정한 단위로 한다. 이 도구와 사례는 A233이 지웠다.

- 근거:
  - 입력을 제출 전에 runner가 검사하면 agent와 OpenCode가 실제로 만든 프롬프트를 볼 수 없다. 그래서 relay에서 막는다.
  - 일치한 요청을 가리거나 고쳐 보내면 실험 입력이 바뀐다. 막힌 사례는 무효로 빼고 차단 수를 따로 보고한다. 모델이 앞 역할에서 쓴 표현이 다음 역할 입력에 들어가는 경우도 기본값은 막는 것이다.
  - 결함을 맞힌 사례일수록 막혀 recall이 낮게 치우치므로, relay가 직접 돌려준 답의 ID만 예외로 하는 `--allow-model-echo`를 선택 옵션으로 두고 runner가 사례 단위로 다시 확인한다. 방식은 manifest와 채점 결과에 남는다.
  - dry run은 relay의 명시적 `--test-upstream`(loopback만)과 가짜 upstream으로 한다. 환경변수나 기본값 변경은 두지 않았고, 시험 장부는 header에 표시되어 실제 장부와 서로 거부한다.
  - 사례별 장부 귀속을 위해 review 조건은 사례를 하나씩 실행한다. 상한 추정은 팩의 모든 역할이 변형마다 호출되고 형식 복구 10%와 여유 1.5배가 붙는다고 본다.
  - 지표 분모는 사람이 판정한 단위이고 미판정 수를 함께 낸다. 위치 자동 대조는 판정이 아닌 구조 지표다. 비용·시간과 정확도는 한 점수로 합치지 않는다.
  - 비밀값 선별 실패로 `skipped_policy`가 된 검토 역할은 정책 결과로 따로 세고 모델 실패로 세지 않는다. 보고서의 `llm_exposed_files`는 수만 주고 README 같은 문서 발췌도 세므로 코드 노출의 지표로 쓰지 않고, 코드 노출은 보존한 검토 기록의 근거 목록(경로·종류)에서 낸다.
  - 평가 검사기(`scripts/bundle_checks/report.py`의 `check_report`)는 제품의 보고서 검증과 같은 계약을 쓴다. 원시 관찰 stream은 stdout·stderr를 모두 허용하고(cppcheck는 stderr에 쓴다), 기록된 규칙 문맥은 digest만 요구한다.
- 대안:
  - runner의 제출 전 검사, 일치한 요청을 가려 보내는 안: 위 이유로 택하지 않았다.
  - holdout 재사용을 막는 안: 막지 않고 표시한다. 같은 팩 id에 다른 digest의 실제 실행이 먼저 있으면 `holdout_seen_by_prior_revision`이 붙고, 그 batch를 포함한 비교는 독립 비교가 아니다. dry run은 본 것으로 세지 않는다.
  - 보고서 읽기를 모델로 흉내 내는 안: 사람의 답이 있을 때만 측정한다.
- 한계:
  - 사전 거절은 보장이 아니다. 지출의 보장은 relay의 예약·상한이다.
  - 정답 차단 목록은 라벨 문구 중 입력과 명시한 허용 텍스트(지침·도구 진단·역할 계약 envelope)에 없는 것만 담는다.

**A79 — 예산 relay의 두 번째 고정 upstream은 Anthropic Messages API다.** (기록 2026-11-30) REQ-027, NFR-010과 TC-79·TC-121·TC-182에 대해 `--model`이 upstream을 정한다. `gpt-*`는 OpenAI Responses API, `claude-opus-5-5`·`claude-sonnet-5-5`는 `https://api.anthropic.com/v1/messages`(`anthropic-version: 2023-06-01`)로 가고, A30의 relay 보장은 두 upstream에 모두 그대로다. 소유자가 Claude로 하는 유료 평가 실행에 예산을 주었다. 이 relay는 A233이 지웠다.

- 근거:
  - 대상은 고정이고 `http.client`로 직접 연결하며 프록시·redirect·재시도가 없다. 대상을 바꾸는 환경변수나 옵션은 없다. 키는 `ANTHROPIC_API_KEY`(없으면 `CLAUDE_API_KEY`)에서 한 번 읽고 두 변수를 환경에서 지운다.
  - payload는 모델이 조용히 바뀌는 길을 두지 않는다. `fallbacks`, sampling, 도구, `cache_control`, assistant prefill은 보내지 않고, `refusal`과 `end_turn`·`max_tokens`가 아닌 완료 사유는 실패(예약 전액, 재시도되지 않는 424)이며, 다른 모델 이름의 응답은 정지다.
  - 기본 effort가 모델마다 달라(Opus 5.5 `medium`, Sonnet 5.5 `high`) chat completions 경로는 effort를 항상 보내고 장부 `reserve`의 `effort_source`에 출처(`client`·`default`)를 남긴다.
  - Claude 장부의 header는 모델과 그 단가를 적고 다른 모델의 relay를 거부한다. OpenAI 장부의 header는 이전과 같아 기존 장부가 그대로 열린다. runner의 계획·사전 거절·예비금 확인은 장부 header의 단가를 쓴다.
  - 제품 쪽 변경은 relay 모델 허용 목록(`executor.MeteredModel`)에 두 Claude 모델을 더한 것뿐이다. relay 프로필(`OPENCODE_CONFIG_CONTENT`)의 모양은 그대로다.
- 대안:
  - 공급자 SDK(`anthropic` 패키지) 사용: relay는 의존성 없는 표준 라이브러리 도구여야 하고, 프로젝트는 조용한 외부 다운로드를 금지하며, SDK의 자동 재시도는 relay의 "재시도 없음"과 맞지 않는다.
  - `thinking`을 보내 끄는 안: 이 모델들에서 adaptive이고 Opus 5.5에서 `disabled`는 400이라 비워 둔다.
- 한계:
  - A82가 effort를 요청마다 옮기도록 바꿨고(클라이언트의 `reasoning_effort`가 우선), A86의 Messages 앞단은 캐시 쓰기 단가를 포함한 종류별 단가로 예약·정산한다. 이 결정의 단일 입력 단가는 앞단을 쓰지 않는 chat completions 경로의 것이다.
  - 그 경로는 `cache_control`을 보내지 않아 캐시 쓰기가 없으므로 입력 단가로 세고, 보고된 캐시 토큰도 입력 토큰으로 같은 단가에 센다.

**A80 — 코드 펜스 하나로 감싼 완전한 JSON 답은 펜스를 벗겨 읽고 흔적을 남기지 않는다.** (기록 2026-11-30) REQ-010·011, NFR-007과 TC-352에 대해 다음을 확정한다. 모델은 "JSON 객체 하나"를 요구받아도 답을 ` ```json ` 블록으로 감싸는 일이 잦고, 이런 답은 JSON이 아니라고 거부되어 `output_not_json` 재시도(역할당 호출 한 번)를 쓰고 역할을 실패시킬 수 있었다. 이 읽기는 A241이 지웠다.

1. **규칙.** 앞뒤 공백을 자른 답이 줄 하나의 세 역따옴표(뒤에 `json` 표지, 대소문자 무관, 또는 표지 없음)로 열고, 줄 하나의 세 역따옴표로 끝나며, 그 사이에 세 역따옴표로 시작하는 줄이 없을 때만 안의 내용을 읽는다. 구현은 `internal/worker/opencode`의 `unfence`다. 줄 끝 CRLF와 뒤의 공백은 받는다.
2. **좁게 둔 이유.** 펜스 앞뒤의 글이나 블록 둘은 모델이 어느 쪽이 답인지 정하지 않았다는 뜻이고, 닫히지 않은 펜스는 출력이 잘렸을 수 있다는 뜻이다. 이들을 짐작으로 읽으면 실패를 성공으로 바꾸게 된다. (완전한 답 뒤에 글만 있는 경우는 A124가 바꿨다. 답 앞의 글, 블록 둘, 닫히지 않은 펜스에 대한 이 판단은 그대로다.) `json` 아닌 표지는 모델이 그 내용을 JSON 답으로 쓰지 않았다는 신호라 받지 않는다. 맨 JSON 안의 펜스 줄도 그대로 거부한다. 그 밖의 맨 JSON 답의 처리는 바뀌지 않았다.
3. **뒤의 검사는 같다.** 벗긴 내용에 정규 JSON, `result`가 객체, 확인값 일치(틀리면 이전 이유 그대로), 확인값이 `result`에 없음, 출력 한도(펜스를 포함한 원문 길이)를 적용한다. 답을 읽는 곳은 이 한 곳이다. 검토 단계는 `opencode`가 돌려준 `result`만 받으므로 다른 곳에 같은 처리가 필요 없다.
4. **흔적은 남기지 않는다.** `review_output_degraded`와 호출의 `output_errors`는 플랫폼이 항목을 고치거나 뺀 형식 오류의 흔적이다. 펜스는 내용을 바꾸지 않고 답은 완전하며 이후 검사를 모두 거치므로 사용자가 알아야 할 한계가 없다. 한계를 남기면 모든 보고서에 소음이 되고, `output_errors`에 새 코드를 두면 분류표와 기록 규칙을 바꾸게 된다. 기록 schema는 그대로다. 펜스가 얼마나 흔한지는 기록에서 알 수 없다. 필요해지면 호출 수준의 표지를 기록 schema 변경으로 더한다.
5. **한계.** 답 앞에 설명 문장을 둔 답은 여전히 재시도한다(답 뒤의 글은 A124가 읽는다). 검토 지침은 바꾸지 않았다.

**A81 — 역할별 추론 effort·모델·출력 상한·제한시간은 정하지 않으면 요청이 그대로인 스위치다.** (기록 2026-12-01) REQ-026·027, NFR-010과 TC-355·TC-356에 대해 다음을 확정한다. 역할별 설정은 A241이 지웠다. `agent.model.effort`는 그대로다.

- 정한 것: `agent.model.effort`(모든 검토 호출)와 `agent.model.roles.<역할>`을 둔다. 역할 필드는 `effort`·`model`·`output_tokens`·`timeout_seconds`다. 기본값에서는 요청을 바이트 단위로 바꾸지 않는다.
  - 역할 출력 상한은 호출의 상한일 뿐 답의 크기를 바꾸지 않는다. 역할 모델은 같은 provider만 받는다. effort는 provider별로 확인한 모델 `options`로만 보낸다.
  - A92가 출력 상한의 범위와 자동 상한·제한시간을 바꿨다. 범위는 1,536~65,536이고, Claude 모델의 `xhigh`·`max` 호출은 상한을 정하지 않으면 64,000이다. 분리는 그대로다.

- 근거:
  - 소유자가 한 커밋에서 세 가지(지금 동작, 역할별 effort, 역할별 effort와 직접 읽기)를 재기로 했으므로 새 설정은 기본값에서 지금 요청을 바꾸지 않아야 한다.
  - `--variant`는 OpenCode 목록에 없는 모델에서 아무것도 하지 않았고 목록의 Claude 모델에서는 thinking 표시도 바꿨다. 그래서 effort는 모델 `options`로 보내고, 옵션 이름은 SDK 패키지별로 가짜 upstream에서 확인한 것만 쓴다.
  - 확인하지 않은 패키지와 키 없는 모델에는 보내지 않고 `model_setting_not_applied`를 남긴다. 짐작한 키는 공급자가 조용히 무시하거나 거부하는데 기록에서 어느 쪽인지 알 수 없다.
  - 운영자 OpenCode 설정의 모델 `options`는 옮기지 않는다. 옮기면 기본값에서도 요청이 바뀐다.
  - 역할의 `output_tokens`는 추론과 답을 합친 출력 한도이고 서술 길이와 후보 수는 계속 `review_output_tokens`가 정한다(소유자 확정). effort와 함께 답 요구까지 커지면 늘린 몫을 답이 다시 쓰고 effort 비교에 지침 변화가 섞인다.
  - 키 파일 하나와 relay 하나는 provider·모델 하나를 낸다. 다른 provider나 relay가 내지 않는 역할 모델은 설정 오류(`model_settings_invalid`)로 모델 전체를 쓰지 않고 다른 곳으로 보내지 않는다(소유자 확정). 호출마다 `model_not_configured`로 실패하는 대신 시작할 때 사유를 보인다.
  - 호출 기록과 보고서는 실제로 보낸 effort만 싣는다. 보내지 않으면 필드가 없어 이전과 바이트가 같고, 이전 decoder와 생성기는 이 필드가 있는 기록을 받지 않았으므로(엄격 decode) 같은 입력이 다른 보고서가 되지 않는다. 그래서 schema 버전과 생성기 버전은 올리지 않았다(소유자 확정).
  - 연결 확인(`probe`)은 역할 설정을 받지 않고 모든 호출의 effort만 받는다. 공급자가 그 값을 받는지 확인하는 몫이다(소유자 확정).
- 대안:
  - `--variant`로 effort를 보내는 안, 확인하지 않은 패키지에 짐작한 옵션을 보내는 안: 위 이유로 택하지 않았다.
  - effort를 정할 때 출력 상한과 제한시간을 자동으로 올리는 안: 이 결정은 올리지 않았고 A92가 높은 effort의 Claude 호출에 한해 바꿨다.
  - 다른 provider의 역할 모델을 받는 안: 소유자가 같은 provider만 받기로 확정했다.
- 한계:
  - 어떤 effort 값을 받는지는 공급자가 판단한다. CODEYE는 OpenCode가 값을 그대로 옮기게 하는 데까지 맡는다.
  - 설정은 설정 파일에서 바꾼다.

**A82 — 평가 relay는 요청마다 제품의 effort를 옮기고, runner의 상한은 capture dry run이 기록한 계획 호출을 쓴다.** (기록 2026-12-01) REQ-027, NFR-010과 TC-357에 대해 다음을 확정한다. 이 relay와 runner는 A233이 지웠다.

- 정한 것: A30·A79를 고쳐 relay가 두 경로 모두 클라이언트의 `reasoning_effort`를 옮긴다. 모델의 상위가 받지 않는 값은 예약 전에 400으로 거부한다.
  - runner는 slice가 계획된 변형의 사전 거절 상한을 같은 표본의 capture dry run이 기록한 호출 수로 정한다.
  - A86이 직접 읽는 변형의 사전 거절을 기대값 × 3과 가장 큰 한 회차 입장 기준으로 바꿨다. 직접 읽지 않는 실행의 규칙은 그대로다.

- 근거:
  - 이전에는 OpenAI 경로가 클라이언트의 effort를 버리고 `--effort`로 고정했다. 역할별 effort를 재려면 요청마다 옮겨야 한다. 장부 header의 effort는 effort를 이름 대지 않은 요청의 기본값이 되고, 기본값이 다른 장부는 이전처럼 거부한다(소유자 확정).
  - 예약은 effort와 무관하게 그 요청의 출력 상한을 최악 단가로 잡는다. effort가 섞여도 장부 하나의 상한과 예약 규칙은 바뀌지 않는다. relay의 `--max-output-tokens`보다 큰 상한을 보낸 요청은 이전처럼 낮추되 요청한 값을 `output_cap_requested`로 남겨 잘림을 effort 탓으로 잘못 읽지 않게 한다.
  - 거부한 effort 요청은 장부에 `rejected`로 남아 runner가 그 변형을 `effort_refused`로 결과에서 뺀다. relay 모델이 받지 않는 effort나 relay보다 큰 역할 출력 상한이 설정에 있으면 runner는 시작하지 않는다.
  - relay의 `--upstream-deadline`은 모든 역할의 실효 제한시간과 같아야 한다. 더 길면 클라이언트가 버린 답을 relay가 기다리며 비용을 치르고 다음 요청을 막으며, 더 짧으면 클라이언트가 기다리는 느린 호출을 끊고 예약 전액을 차감한다. runner가 시작 전에 검사한다.
  - slot과 그 역할은 manifest와 범위에서 정해지므로 같은 표본의 capture dry run이 기록한 호출 수가 계획이다. 호출 상한 × 가장 비싼 호출 × 여유 계수는 99회 상한에서 실제 계획보다 몇 배 커서 현실적인 장부를 거절했다.
- 대안:
  - 이전 상한(호출 상한 × 가장 비싼 호출 × 여유 계수)을 그대로 쓰는 안: 위 이유로 현실적인 장부를 거절한다. dry run 기록이 없는 경우(실제 batch 이력만, 또는 이력 없음)에는 이전 규칙을 그대로 쓴다.
  - runner가 역할 모델을 받는 안: relay가 한 모델만 내므로 받지 않는다.
- 한계:
  - 상한은 보장이 아니다. 실모델 답에 따라 달라지는 호출은 형식 복구 비율과 여유 계수로만 덮고, 지출의 보장은 장부 상한이다.
  - 남은 금액은 이 실행의 가장 큰 요청 하나의 relay 예약도 덮어야 한다. 추정은 effort별 출력 가정이지만 예약은 출력 상한 전체이기 때문이다.

**A85 — 모델 직접 읽기는 플랫폼이 호출 하나 동안 여는 도구 서버로 하고, 끄면 요청이 그대로인 스위치다.** (기록 2026-12-01) REQ-009/010/011/012/013/026/027, NFR-007/008/010과 TC-380~389에 대해 다음을 확정한다. 이 직접 읽기는 A241이 지웠다. 단계의 도구는 A201이 정한다.

- 정한 것: 조사·검증 호출이 플랫폼의 읽기 도구 세 가지(목록·검색·읽기)로 고정 스냅샷을 직접 읽는다. 스위치를 끄면 관리 설정·argv·프롬프트·기록이 이 기능 전과 같다.
  - A76의 도구 반복 판단(직접 읽기 금지의 계약)을 대신한다. 직접 읽지 않는 조사가 쓰는 A76의 단서 후속 조사는 그대로다. 평가 relay 부분은 A86이 고쳤다.
  - 계약과 비용에 관한 결정이며 직접 읽기가 발견을 늘린다는 품질 주장이 아니다.

- 근거:
  - 소유자가 effort와 직접 읽기를 나란히 재기로 해서 스위치로 둔다.
  - A76이 막았던 계약은 도구 호출 단위로 지킨다. 수집은 마지막 답만 받고 플랫폼 도구가 아닌 도구는 `policy_blocked`다. 요청 digest는 처음 보낸 프롬프트의 값이고 도구 호출은 순서대로 기록되어 digest로 묶인다. 인용 ID는 플랫폼이 읽기마다 발급하며 보낸 범위만 인용할 수 있고, 노출 기록은 보낸 범위를 모두 `origin: explored` 발췌로 남긴다.
  - 상한은 플랫폼의 계수가 정한다. 서버가 잠금 아래에서 호출과 바이트를 세고 예산과 유예를 넘기면 모델 호출을 취소한다. 기록이 담는 96을 넘는 설정은 시작 때 거부하므로 기록되지 않는 도구 호출은 없다.
  - 안전 관문은 검토 입력과 단서 후속 조사가 쓰는 함수와 같고 시험·문서·설정·vendored 코드 같은 관련성 기준만 일부러 넓다. 기록 검사가 도구 호출을 거부하면 자유 형식 인자를 지우거나 호출을 뺀 기록을 저장하고(`exploration_record_reduced`) 뺀 검색이 보여 준 파일과 줄은 `search_shown`에 남겨 노출 기록이 완전하다.
  - 읽기를 제공받은(근거 ID가 있는) 조사는 같은 코드를 두 방법으로 두 번 읽지 않도록 단서를 풀지 않는다(`leads_replaced_by_exploration`). 요청이나 도구 호출만으로 대체를 정하면 아무것도 읽지 않은 조사의 단서를 잃는다.
  - 직접 읽기 지침(`exploration.md`)과 도구·인자 설명·예산 소진 답은 평가 결과와 보류 자료를 읽지 않은 작성자가 설계 요구와 도구 서버의 동작만으로 썼다. 지침 파일이 지침 팩에 더해져 pack digest와 판은 바뀌지만 직접 읽지 않는 요청의 지침 문장은 그대로다.
- 대안:
  - OpenCode의 `steps`로 단계를 묶는 안: 플랫폼의 계수가 상한이어야 기록과 예산이 어긋나지 않는다.
  - 도구 호출을 옮기는 것을 확인하지 않은 provider 종류에서 직접 읽기를 대신 보내는 안: 설정 오류로 끝내고 직접 읽기 없이 조용히 보내지 않는다.
- 한계:
  - 이 결정 당시 예산 relay는 요청마다 최악을 예약하고 단계 수를 미리 알 수 없어 relay를 거친 직접 읽기를 설정 오류로 멈췄다. 지금은 Messages 앞단을 밝힌 Claude relay만 회차마다 예약·정산하며 나르고(A86), 그 밖의 relay는 그대로 설정 오류다.
  - OpenCode 1.19.6이 도구 호출을 옮기는 것을 가짜 upstream으로 확인한 키 파일의 `openai`(Responses)와 `anthropic`(Messages)만 직접 읽는다. 다른 종류는 설정 오류다. 설정 파일에 등록한 모델은 OpenCode 2.x와 확인한 패키지에서 직접 읽는다(A125).
  - 직접 읽기 호출은 호출 상한에서 한 번으로 센다. 도구 단계마다 공급자 요청이 하나 들고 입력이 커지지만 그 수는 예산으로만 묶이고 공급자 비용의 상한은 미리 정하지 않는다.
  - 도구 읽기의 무결성 실패는 플랫폼 읽기처럼 작업 실패다.
- 자세한 동작: [보고서](REPORT.md#모델-직접-읽기) · [보안](SECURITY.md)

**A86 — 평가 relay는 Claude 모델의 직접 읽기를 Messages 앞단으로 받아 원문 그대로 전하고, 회차마다 토큰 종류별 단가로 예약·정산·귀속한다.** (기록 2026-12-02) REQ-026/027, NFR-007/010과 TC-420~429에 대해 다음을 확정한다. 이 relay는 A233이 지웠다.

- 정한 것: `--messages-front`로 시작한 Claude relay는 `POST /v1/messages`를 연다. 제품은 그 relay에서 직접 읽든 아니든 모든 검토 호출을 이 앞단으로 보낸다.
  - relay는 요청 본문을 고치지 않고 상위에 전한다. 회차마다 예약하고 종류별 단가로 정산하며 같은 OpenCode 세션의 대화로 귀속한다.
  - A85의 "relay를 거친 직접 읽기는 설정 오류"와 A82의 직접 읽는 변형 사전 거절을 이 결정이 대신한다.
  - 비용 계약에 관한 결정이며 직접 읽기의 품질 효과는 유료 실행에서 잰다.

- 근거:
  - 소유자가 한 커밋의 세 실행 묶음(지금 동작, 역할별 effort, effort와 직접 읽기)을 `claude-sonnet-5-5`로 재기로 했고, 모든 유료 호출은 장부를 거쳐야 한다.
  - 모든 호출이 한 경로를 쓴다. 묶음마다 운반 경로가 다르면 경로 차이가 스위치의 효과로 읽힌다.
  - 본문을 고치면 thinking 블록의 서명 결속과 캐시 접두가 깨져 직접 호출과 다른 요청이 된다. 그래서 relay가 바꾸는 것은 인증 header뿐이고, 규칙 밖의 요청은 예약 전에 400·413으로 거절한다.
  - 두 해석기가 다르게 읽을 수 있는 본문(중복 키, NaN, 짝 없는 surrogate 등)은 장부가 확인하지 않은 것을 청구받을 수 있어 `invalid_json`으로 거절한다.
  - 예약은 입력 상한 전체를 5분 캐시 쓰기 단가(입력이 청구될 수 있는 가장 비싼 종류)로 잡고 캐시 읽기를 가정하지 않아, 받아들인 회차의 정산은 예약을 넘지 않는다. 앞 회차의 thinking은 서명으로만 본문에 실려 돌아오므로 앞 회차들의 정산 출력 토큰을 입력 상한에 더한다.
  - 귀속을 장부에서 하므로(대화 id와 앞 회차 메시지 digest) 장부가 나눌 수 없는 지출이 없고, relay가 다시 시작하거나 다른 relay 프로세스가 같은 장부를 써도 대화가 이어진다.
  - 직접 읽는 변형의 상한은 캐시 적중이 없고 모든 회차가 원문 예산 전체를 싣는다는 최악 가정이라 실제 대화와 멀다. 그래서 가장 큰 한 회차의 예약이 남은 금액에 들고 기대값 × 3이 들 때 시작한다. 지출의 보증은 relay의 hard cap뿐이다.
  - 오류 응답과 거부의 과금은 공급자 문서가 밝히지 않으므로 예약 전액으로 남기고 연속 실패 정지에 센다. 모델 거부(HTTP 200, `stop_reason: refusal`)도 예약 전액이며 제품 호출은 실패한다.
- 대안:
  - 실행 묶음마다 다른 경로(직접 읽는 묶음만 앞단, 나머지는 chat completions): 경로 차이가 스위치 효과와 섞여 버렸다. 앞단을 밝히지 않은 relay는 이전과 바이트까지 같은 chat completions 경로를 그대로 쓴다.
  - Responses API의 도구 왕복: 요청 형식과 캐시 과금이 달라 같은 장부 규칙으로 잴 수 없다. gpt-* relay는 `--messages-front`를 받지 않고(종료 코드 2) 거기서 직접 읽기를 켜면 설정 오류다.
  - 본문을 relay가 다시 만드는 안: 위 서명 결속 때문에 택하지 않았다.
  - 직접 읽는 변형에도 상한으로 사전 거절하는 안(A82): 최악 가정이 현실적인 장부를 거절한다.
- 한계:
  - 앞단의 규칙은 OpenCode 1.19.6이 가짜 upstream에 보낸 요청으로 정했다. 새 필드·beta·블록은 예약 전에 거절되고(지출 없음) 장부 `rejected`가 무엇이 새로 왔는지 이름으로 알린다.
  - 기대값은 추정이다. 대화 중간에 예산·요청 수가 모자라면 그 회차는 402이고 제품 호출은 `model_unavailable`로 끝나며, 앞 회차는 정산된 대로 남고 그 변형은 `budget_refused`로 빠진다.
  - OpenCode가 앞 회차를 압축하거나 고쳐 보내면 `conversation_unattributed`로 거절된다(지출 없음). 제품이 컨텍스트를 넉넉히 선언하므로 정상 예산에서는 압축에 닿지 않는다.
  - relay는 상위 응답을 끝까지 받은 뒤 한 번에 돌려준다. 대화 전체의 제한시간은 제품 호출의 제한시간이 묶는다.
  - 단가표가 없는 모델은 앞단을 열지 않고, 단가표가 없는 이전 Claude 장부는 앞단 relay가 받지 않는다.

**A88 — 직접 읽기 여부는 검토 호출자의 필수 답이고, 평가 runner는 도구 없이 닿은 직접 읽기 요청에서 멈추며, 시험 장부는 금액 추정으로 거절하지 않는다.** (기록 2026-12-02) REQ-026/027, NFR-007/010과 TC-437·438에 대해 다음을 확정한다. 평가 runner와 장부 부분은 A233이 지웠다. 나머지는 A241이 지웠다.

- 정한 것: 검토 작업은 직접 읽기 여부와 예산을 `review.Caller.Exploration(scratch, role)`으로 묻는다.
  - runner는 직접 읽기를 켠 batch에서 도구 정의 없이 relay에 닿은 직접 읽기 요청을 보면 멈춘다.
  - `test-loopback` 장부는 가장 큰 한 요청의 예약과 요청 수만 확인한다.
  - A85의 스위치, A82의 사전 거절, A86의 앞단을 보탠다.

- 근거:
  - 선택 기능을 형식 단언으로 찾던 방식은 호출자를 감싸는 쪽(에이전트의 시도별 호출 선택)이 메서드를 빠뜨리면 조용히 꺼졌다. 실제로 `codeye agent`의 워커가 `--model-explore`·`agent.model.explore`를 받고도 도구를 주지 않았다. 필수 메서드는 그런 호출자를 빌드에서 막고, scratch를 받으므로 답이 그 시도의 검토 호출이 쓰는 설정과 같다.
  - 직접 읽는 호출의 모든 회차가 도구를 선언한다. 도구 예산과 유예를 다 쓴 마지막 회차도 그렇다(가짜 upstream으로 확인).
    - 그래서 "도구를 받고 부르지 않음"(유효)과 "도구를 받지 못함"(무효)은 장부만으로 갈린다. 도구 없이 닿은 batch는 직접 읽는 실행 묶음이 아니므로 끝난 첫 변형에서 멈춘다.
  - relay에 닿기 전에 직접 읽기를 시작하지 못한 호출은 장부에 없으므로 작업 사유(`exploration_unavailable`, `model_settings_invalid`)로 보고 `exploration_not_started`로 무효로 두고 멈춘다.
  - `test-loopback` 장부는 가짜 upstream의 사용량으로 정산하므로 금액 추정은 그 장부의 지출이 아니다. 이력 없는 capture의 상한이 시험 relay의 기본 예산을 넘어 거절되던 것을 푼다. 실제 장부의 규칙은 그대로다.
  - 회귀 실행(`regression_pilot.py`, `test_postgres.py --pilot`)도 평가 runner와 같은 검토 설정을 같은 검사 코드로 받아 에이전트에 넘기고 결과 옆에 남긴다. 그래야 지침·설정 변경의 회귀 검증이 유료 비교와 같은 구성으로 돈다.
- 대안:
  - 시험 relay의 `--budget-usd`를 올리라는 안내: hard cap(당시 25 USD)보다 큰 상한의 capture를 풀지 못해 택하지 않았다.
  - 선택 메서드를 형식 단언으로 찾는 방식: 위 이유로 필수 메서드로 바꿨다.
- 한계:
  - 제품 경로는 빌드한 에이전트·워커로 세 경로를 확인한다(TC-437).
    - 에이전트 플래그로 켠 경로.
    - 서비스가 띄우는 대로 `--model-instance-config`만 주고 설정 파일의 `agent.model.explore`와 역할별 끔을 시도마다 읽는 경로.
    - 끈 경로.
    - OpenCode가 없는 CI에서는 이 smoke를 건너뛰고(마지막 PASS 줄이 밝힌다) 두 경로를 다루는 단위 시험만 돈다.
  - 직접 읽는 호출이 없던 변형은 유효하되 도구를 받은 호출 수 0으로 센다. 직접 읽는 회귀 실행은 장부 없이 시작하지 않는다.

**A90 — 평가 relay의 장부 하나당 hard limit는 USD 200이고, 적용되는 상한은 운영자가 `--budget-usd`로 정한 값이다.** (기록 2026-12-03) REQ-026, NFR-010과 TC-79에 대해 다음을 확정한다. 이 relay는 A233이 지웠다.

1. **안전장치이지 예산이 아니다.** `HARD_CAP_MICROUSD`는 잘못 친 `--budget-usd`(자릿수 오타)를 시작 전에 막는 값이다. 실제로 적용되는 상한은 운영자가 `--budget-usd`로 준 금액이며 소유자가 승인한 예산 안에서 정하고, 장부 header의 `cap_microusd`에 남는다. 기본값 9.99는 그대로이고 더 큰 금액은 명시해야 한다.
2. **25에서 200으로.** 한 번의 batch가 작던 때는 USD 25로 충분했다. 한 비교의 여러 묶음은 장부 하나를 함께 써야 하고 소유자가 더 큰 모델 예산을 승인했으므로, 직접 읽는 묶음의 입장 기준(기대값 × 3)이 25를 넘는 계획이 거절되던 것을 200으로 올려 푼다.
3. **그대로 두는 것.** 200을 넘는 `--budget-usd`는 거절하고, 기존 장부는 더 큰 값으로 재시작해도 자기 상한과 잔액을 유지하며, header가 200을 넘는 장부는 200으로 줄여 읽는다. 금액은 정수 microUSD라 값을 키워도 넘침이 없고 예약은 상한과 요청 수로 막는다. 요청 수 상한(`HARD_MAX_REQUESTS` 1,000, 앞단 장부 5,000)은 바꾸지 않았다.

**A91 — 이미 청구된 합계의 문서화된 분해와 직접 호출의 `caller`는 받고, 모르는 usage·필드는 계속 거절하며 무엇이 모르는 것인지 남긴다.** (기록 2026-12-03) REQ-026, NFR-010과 TC-445·446에 대해 A86의 단가표가 매기지 않는 usage 정지를 고쳐, `usage.output_tokens_details.thinking_tokens`(0 이상의 정수, 출력 토큰 이하)는 청구액을 바꾸지 않고 `detail.tokens.thinking`에 남기며, 되돌려 보내는 `tool_use`의 `caller`는 `{"type":"direct"}`만 받는다. 이 relay는 A233이 지웠다.

- 근거:
  - 모델 문서(Pricing 절)는 `output_tokens`가 청구의 전체이고 `thinking_tokens`는 그 안의 읽기 전용 분해라고 적는다.
    - 실제 Anthropic API(`claude-sonnet-5-5`, Messages 앞단)에서 생각을 많이 쓴 `documents` 호출이 이 객체를 담아 왔다. relay는 모르는 usage로 보아 `usage_out_of_bounds`로 정지하고 예약 전액(828,350 microUSD)을 차감했다.
  - `caller`는 API가 모든 `tool_use` 블록에 붙이는 필드이고 OpenCode의 Anthropic 패키지가 그대로 되돌려 보낸다. 이 필드 때문에 대화의 회차 2가 `unsupported_block_field`로 거절되었다.
    - 가짜 upstream이 이 필드를 내지 않아 dry run이 놓쳤다. 그래서 가짜 upstream은 모든 `tool_use`에 `caller`를 싣고, 생각 블록이 있는 응답에 이 분해를 실제 모양대로 싣는다.
  - 앞단은 플랫폼 도구의 직접 호출만 재므로 프로그램 호출(code execution) `caller`는 `tool_caller_not_allowed`로 거절한다. 응답 블록에 API가 붙이는 필드는 문서가 밝히고 비용에 영향이 없을 때만 받는다.
  - 모르는 키·블록 type·필드·beta·도구·caller로 거절하면 장부 `rejected` 줄에 위치와 안전한 이름(`detail`)을 남겨, 다음에 모르는 것을 유료 호출을 다시 하지 않고 장부에서 읽는다. 값과 메시지 글은 남기지 않는다. `unpriced_usage`는 중첩 키를 `output_tokens_details.NAME` 경로로 남긴다.
- 대안:
  - 모든 모르는 키를 받는 안: 청구되는 새 수치를 놓칠 수 있어 버렸다. 문서가 청구된 합계의 분해라고 밝힌 키만 받는다.
- 한계:
  - 그 객체의 다른 0이 아닌 키, 정수가 아니거나 음수인 값, 출력보다 큰 `thinking_tokens`, 객체가 아닌 값은 이전처럼 `usage_out_of_bounds`이고 적어도 예약 전액이다.
  - 스트림에서는 마지막 `message_delta`의 `usage`가 객체를 통째로 가져오며 `message_start`의 값과 합치지 않는다.

**A92 — 선언한 출력 상한은 32,000을 넘어도 실제로 보내고, Anthropic 키 파일·평가 relay로 가는 Claude 모델의 `xhigh`·`max` 호출은 상한을 정하지 않으면 64,000과 그에 맞는 제한시간을 쓰며, 상한에서 멈춘 호출은 원인을 남긴다.** (기록 2026-12-03) REQ-026·027, NFR-010과 TC-448~451에 대해 다음을 확정한다. 평가 relay와 runner는 A233이 지웠다. 출력 상한 설정과 그에 맞춘 제한시간은 A241이 지웠다.

- 정한 것: A81의 "역할 출력 상한은 1,536~32,000만 받는다"와 "effort를 정해도 상한과 제한시간을 자동으로 올리지 않는다"를 이 결정이 바꾼다.
  - 역할 출력 상한은 1,536~65,536이다. OpenCode의 출력 최대값은 32,000보다 큰 상한을 선언한 호출에만 올리고, 제한시간은 선언한 상한을 따른다.
  - 답의 크기는 계속 `review_output_tokens`가 정한다. A81의 분리는 그대로다.

- 근거:
  - 실제 API(`claude-sonnet-5-5`, 평가 relay)에서 `xhigh` 실행의 slot `investigate` 호출 7개 중 6개가 출력 32,000 토큰에서 `stop_reason: max_tokens`로 끝났다. 그중 31,000~32,000이 생각이었고 호출당 약 235초였다.
    - 분석한 사례가 모두 `required_review_incomplete`로 `partial`이었다. 같은 호출이 공급자 기본 effort에서는 13,000~26,000 토큰으로 끝났다.
    - 모델 문서는 `xhigh`·`max`에 `max_tokens` 64,000 이상을 권한다.
  - 상한을 선언하지 않은 호출은 OpenCode가 32,000을 보낸다. 최대값 변수를 모든 호출에 두면 그 호출의 요청이 바뀌므로 32,000보다 큰 상한을 선언한 호출의 환경에만 넣고, 그 밖의 호출은 환경·설정·argv·요청이 이전과 바이트까지 같다. 운영자 OpenCode 설정의 `limit.output`은 운영자의 값이라 바꾸지 않는다.
  - 범위의 상한 65,536은 출력 토큰 예산과 평가 relay `--max-output-tokens`의 최대와 같아 설정·전송·예약·추정이 한 값이 된다.
  - 기본값은 effort를 Claude 모델에 실제로 싣는 provider 종류(Anthropic 키 파일, 평가 relay의 `claude-` 모델)에만 둔다. provider 이름이 아니라 호출이 쓰는 종류로 정한다.
  - 제한시간은 측정한 출력 속도(초당 약 136 토큰)에서 64,000 토큰이 약 8분이므로 상한을 따라 길어진다. 평가 relay의 기한은 모든 역할의 실효 제한시간과 같아야 한다는 A82의 규칙은 그대로이고 runner가 같은 계산으로 검사한다.
  - 상한에서 멈춘 호출은 `model_output_incomplete`로 남고 성공이 되지 않으며, 선언한 상한을 `output_cap`으로 기록한다.
- 대안:
  - 64,000(권장값)만 받는 범위: 이미 65,536까지 받는 출력 토큰 예산과 다른 범위를 하나 더 둘 뿐이다.
  - 직접 정한 상한이 64,000보다 작으면 설정 오류로 막는 안: "사용을 막지 않고 한계를 기록한다"는 방향에 맞지 않고 작은 상한을 의도적으로 재는 실험도 막는다. 설정은 받고 `model settings:` 줄이 권장값보다 작다고 알린다.
  - router, 운영자 OpenCode 설정(별칭의 `id`가 다른 모델일 수 있다), `openai_compatible` 키 파일, OpenAI 모델에도 기본값을 두는 안: effort가 실리는지 모르는데 상한과 제한시간만 두 배가 된다. OpenAI 모델은 relay가 `xhigh`·`max`를 받지 않고 필요한 출력 크기를 모른다. 확인 화면이 `output_tokens`를 직접 주라고 알린다.
  - 연결 확인(`codeye model probe`)에도 같은 기본값을 두는 안: 답이 작고 시작 화면이 알린 대기 시간을 지켜야 하므로 바꾸지 않는다.
  - 길어진 기본 제한시간을 relay 기한과 다르게 허용하는 안: relay가 더 길면 버려진 답을 기다려 비용을 치르고 다음 요청을 막으며, 더 짧으면 기다리는 느린 호출을 끊고 예약 전액을 차감한다.
  - 상한에서 멈춘 호출을 다른 effort나 더 큰 상한으로 다시 보내는 안: 큰 예약을 한 번 더 쓰고 측정하는 설정을 바꾸므로 소유자가 정한다.
- 한계:
  - 평가 runner의 effort별 출력 가정(`EFFORT_OUTPUT_TOKENS`, `xhigh` 8,000)은 측정한 값보다 작다. relay 예약은 출력 상한 전체이므로 지출의 보장은 그대로다.
  - 상한을 선언하지 않은 호출에 OpenCode가 보낸 값은 CODEYE가 알 수 없어 기록하지 않는다. OpenCode는 `model_context_window_exceeded`도 `length`로 바꾸므로 드물게 그 경우도 같은 한계로 남는다.
  - 설정을 바꾸지 않아도 요청이 바뀌는 경우가 둘이다. 둘 다 설정한 값이 실제로 쓰이지 않던 경우다.
    - 상한을 정하지 않은 `xhigh`·`max` 호출: 64,000과 1,200초.
    - `review_output_tokens`가 32,000보다 큰 relay 호출: 전에는 32,000이 나갔다. 32,768이면 기본 600초가 615초가 되어 평가 relay의 `--upstream-deadline`도 615여야 한다.

**A101 — 봉인 비교 뒤에도 검토 기본값은 지금 동작이다(effort를 보내지 않고 직접 읽기를 끈다).** (기록 2026-12-03) REQ-026·027, NFR-010에 대해 다음을 확정한다. A81·A85가 스위치로 둔 역할별 effort와 직접 읽기의 기본값을 정한다. 이 설정들은 A241이 지웠다.

1. **결정.** 세 구성을 한 빌드(`7bfd3bdc`)와 `claude-sonnet-5-5`로 봉인한 `holdout` 분할 18사례에서 한 번씩 비교했다. 지금 동작(A), 역할별 effort(B), 역할별 effort와 직접 읽기(C)다.
   - 사전에 정한 규칙은 라벨 결함 발견의 엇갈린 사례가 후보 쪽으로 적어도 5 대 1인 것이다. B와 C 모두 이 규칙으로 더 낫다고 보이지 않았고, 규칙대로 기본값은 A로 남는다.
   - B·C가 2~3사례 앞선 것은 개선이나 경향으로 보고하지 않는다. 스위치는 그대로 두고 운영자가 켤 수 있다.
2. **다시 볼 조건.** 아래 셋을 다룬 뒤 새 봉인 사례로 사전에 등록한 비교를 다시 해야 기본값을 바꾼다. 이번 봉인 분할은 쓴 것이라 다시 독립 비교에 쓰지 않는다.
   - 직접 읽기 팔에서 필수 검토가 끝나지 않는 사례.
   - 같은 보고서 안의 중복 finding.
   - 인용 원문이 저장되지 않은 finding([로드맵](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/ROADMAP.md#서비스-수준-개선)).
3. **판정 방식.** 판정 방식이 설계와 달랐던 점(판정자를 사례마다 새 인스턴스로 나눔, 모델 finding만 판정, 판정 중 격리 검사 수정)과 수치는 [평가 결과](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#직접-읽기와-effort의-세-갈래-봉인-비교)에 있다.

[평가 결과](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#직접-읽기와-effort의-세-갈래-봉인-비교) · [로드맵](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/ROADMAP.md#서비스-수준-개선)

**A102 — 직접 읽는 검증의 읽기가 앞 역할의 발췌와 정확히 같은 줄을 받으면 그 발췌를 앞 역할의 항목 그대로 기록한다.** (기록 2026-12-03) REQ-010/011/027과 TC-540~542에 대해 다음을 확정한다. 이 읽기는 A241이 지웠다.

- 정한 것: A85의 "노출 기록은 보낸 범위를 모두 `origin: explored` 발췌로 남긴다"에 예외를 보탠다.
  - 검증 task는 계보 검사가 쓰는 앞 기록을 호출 전에 정한다. 앞 기록은 조사, 받아들인 후속 조사, 해석, 분류 slot의 분류 기록이다.
  - 읽은 범위가 그중 한 항목과 같은 경로·blob·줄이면 그 항목(출처 표시·심볼 포함)을 기록한다.
  - 보고서는 계보 검사로 제외한 검토 기록의 호출도 호출 목록과 직접 읽기 수에 남긴다(생성기 30).

- 근거:
  - 근거 ID는 (snapshot, 경로, blob, 행 범위)로 정해져 읽기의 ID가 앞 역할 발췌의 ID와 같을 수 있다. 이전에는 기록에 없는 앞 역할의 발췌와 같은 범위를 `explored`로 더했고, 계보 검사는 앞 역할과 ID가 같은 항목이 그 항목 그대로이기를 요구하므로 필수 검증이 `review_lineage_mismatch`로 실패했다. 직접 읽기를 켠 측정 실행 일부에서 AI 코드 검토가 `required_review_incomplete`로 수행되지 않았다.
  - 줄과 원문이 같은 발췌이므로 감싸는 선언·확장 창·좁힌 인용이 앞 역할의 발췌와 같을 때 이미 쓰는 규칙과 같다. 도구 호출은 같은 근거 ID로 그 읽기를 가리키고 모델 요청·지침·역할 상한은 바뀌지 않는다.
  - 계보 검사(`record.CarriesUpstreamEvidence`)와 보고서의 같은 검사는 바꾸지 않았다. 출처 표시만 `explored`로 바꾼 항목과 다른 줄·blob·종류의 항목은 워커와 보고서가 계속 거부한다.
  - 보고서가 제외한 검증 대화는 끝까지 진행되어 청구되었는데 호출 목록에서 사라졌다. 실패는 버리지 않고 기록한다는 규칙에 따라 제외한 기록의 호출을 그 task의 `task_key`로, 기록에 적힌 결과·모델·effort·지침·요청 SHA-256·도구 호출 수와 digest 그대로 올린다. 계약 대조 task가 이미 그렇게 해 왔고 모든 검토 task로 넓힌다. 내용(후보·판정·근거·노출 파일 목록)은 쓰지 않고 `llm_exposed_files`는 모름(null)이다.
  - 같은 입력이 다른 보고서가 되므로 생성기 버전을 30으로 올렸다. 읽을 때의 검증은 바뀌지 않아 저장된 리비전은 그대로 읽힌다.
- 대안:
  - 앞 역할의 좁힌 범위(`cited`)도 앞 역할의 항목으로 바꿔 기록하는 안: 기록이 그 범위를 담은 발췌를 함께 가져야 하므로(`checkCitedRanges`) 택하지 않았다.
- 한계:
  - 앞 역할의 좁힌 범위와 정확히 같은 줄의 읽기는 이전처럼 `explored`로 남고 계보 검사가 그 검증 task를 실패로 끝낸다. 검증 요청이 그 범위를 보내지 않았으므로 모델이 같은 줄을 고를 일은 드물다고 보고 남긴 한계다.
  - 바꾸어 기록한 항목은 직접 읽기 발췌 상한(288)이 아니라 인용 근거 256개 상한에 든다.
- 자세한 동작: [AI 검토 상태](REPORT.md#ai-검토-상태)

**A103 — 쓰인 봉인 분할도 `spent`로 옮기고, 새 사례를 봉인하기 전에는 holdout 분할이 비어 있다.** (기록 2026-12-03) REQ-027, NFR-010과 TC-283·318에 대해 다음을 확정한다. 이 사례들은 A233이 지웠다.

- 정한 것: A101의 비교에 쓴 `holdout` 분할 18개를 A66과 같이 `spent`로 옮긴다. 사례 ID·내용·라벨은 그대로이고 `split` 값만 바꾼다.
  - 새 사례를 봉인할 때까지 비어 있는 holdout을 유효한 상태로 받는다.
  - A66의 봉인 digest와 구성 검사 규칙을 이 결정이 바꾼다. 제품 동작은 바뀌지 않고 평가 자료와 도구만 바뀐다.

- 근거:
  - 이름을 바꾸지 않는 이유는 A66과 같다. ID는 의미를 유지하고 새 사례는 언어마다 이어지는 번호를 쓴다.
  - `spent`에 두 봉인의 사례가 섞이므로 분할 전체를 봉인 당시의 이름으로 계산해도 어느 봉인도 다시 나오지 않는다.
    - 어느 사례가 어느 봉인에 쓰였는지를 `corpus.py`의 `SPENT_SEALS`(봉인 digest → 사례 ID)에 둔다. 봉인 하나의 사례만 계산한다: `digest --split spent --seal D --as-split holdout`.
    - 분할 전체에 `--as-split`만 주면 거부한다.
  - 봉인 표에는 봉인마다 `spent` 이름의 같은 사례 digest와 `spent` 전체의 현재 digest를 함께 적어, 이전에 `--split spent`로 기록한 batch도 어느 집합의 결과인지 찾을 수 있다.
  - 빈 holdout에는 최소 사례 수를 두지 않는 대신 사례가 하나라도 있으면 18개 구성 전체(`holdout_composition`)를 요구하므로 앞으로 채울 분할의 검사는 약해지지 않는다. 사례가 없는 분할에는 digest가 없다.
  - 봉인 검사는 선언한 상태를 확인한다. `PROJECT_HOLDOUT_SEAL`·`PROJECT_HOLDOUT_BASELINE`이 `None`이면 holdout에 사례가 없고 평가 문서의 현재 holdout 행이 "없음"이어야 한다. 값이 있으면 digest가 봉인과 같고 "없음" 행이 없어야 한다. 봉인 없이 사례가 생기거나 봉인이 있는데 분할이 비면 실패한다.
- 대안:
  - 사례 파일에 봉인 표시 필드를 더하는 안: 사례 digest가 바뀌어 봉인을 다시 낼 수 없다.
  - 빈 분할을 실행·채점해 통과로 두는 안: `digest`·`validate`·`verify`·`forbidden`은 빈 분할에서 실패하고 runner는 `--split holdout`을 사례가 없다며 시작하지 않는다. 빈 집합이 통과로 보이지 않게 한다.
- 한계:
  - A101의 비교 batch는 옮기기 전에 봉인 분할의 첫 실행으로 기록되어 `split_seal_spent` 표지가 없다. 다시 채점할 때는 `--split spent`를 준다. 옮긴 사례의 이후 batch는 그 표지를 받고, 새로 봉인하는 분할은 새 digest로 등록부를 처음부터 시작한다.
  - 다음 독립 비교 전에 선정 규칙을 먼저 고정하고 새 사례 18개로 holdout을 봉인해야 한다.

**A121 — 봉인 짝 측정 뒤에도 검토 기본값은 지금 동작이고, 조사 분리·관점별 두 번째 결함 탐색·저장소 지도·지침 보충은 기본으로 꺼진 채 명시적으로 켜는 설정으로 남는다.** (기록 2026-12-05) REQ-052, REQ-026·027, NFR-010에 대해 A118이 "그 측정이 다른 결론을 낼 때까지 그대로"라고 둔 기본값을 정한다. 제품 코드와 모델 요청은 바뀌지 않는다. 이 설정들은 A241이 지웠다.

- 근거:
  - 지금 동작(A)과 네 스위치를 함께 켠 구성(X)을 한 빌드(`2456cbad`, 검토 지침 2.14.0, OpenCode 1.19.6)와 `claude-sonnet-5-5`로 돌렸다.
    - 새로 봉인한 `holdout` 분할에서 사례마다 짝으로 한 번씩 실행해 맹검 판정했다.
    - 18사례 중 17사례를 실행했다. 하나는 사전에 정한 짝 시작 규칙으로 실행하지 않았다.
  - 사전에 등록한 규칙의 네 조건 가운데 라벨 결함 발견의 엇갈린 사례(X만 : A만이 적어도 5 : 1)와 근거 없는 단언(A + 2 이하)이 성립하지 않았고, 정밀도와 비용·시간 조건은 성립했다. 규칙대로 X는 A보다 낫다고 보이지 않았고 기본값은 A로 남는다. 같다거나 나쁘다는 판정이 아니며 경향으로 보고하지 않는다.
  - 네 스위치와 2.14.0의 보충 지침 파일은 그대로 두어 운영자가 켤 수 있다. 끄면 요청이 이 기능 전과 바이트까지 같다는 A118의 성질은 그대로다.
  - 이번 봉인 분할은 쓴 것이라 18사례 모두 `spent`로 옮겼고(A103의 절차, 실행하지 않은 사례도 함께) 다시 독립 비교에 쓰지 않는다.
- 대안:
  - 채택하지 않은 장치의 지침 파일을 삭제하는 안(로드맵에 있던 항목): 지우면 켤 수 있는 설정이 지침 없이 남거나 설정까지 지워야 하는데, 이 측정은 그 어느 쪽의 근거도 주지 않는다.
  - 스위치 하나를 따로 버리거나 기본으로 켜는 안: 측정은 네 스위치를 함께 켠 결과이므로 근거가 없다.
- 한계:
  - 기본값을 바꾸려면 새 사례로 새 분할을 봉인하고 사전에 등록한 규칙으로 짝 측정을 다시 해야 한다.
  - 측정은 네 스위치를 함께 켠 결과다.
- 자세한 동작:
  - [평가 결과의 "사전 규칙에 따른 결정"](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#검토-비교-후보-네-스위치의-봉인-짝-측정): 수치와 두 판독
  - [실행 중의 사고와 두 덧붙임](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#실행-중의-사고와-두-덧붙임)

**A129 — 서비스 계정의 OpenCode 로그인을 그대로 쓰는 방식(`agent.model.opencode_login`)을 둔다. 기본은 지금까지의 `managed`다.** (기록 2026-12-09) REQ-026에 대해 다음을 확정한다.

- 정한 것: OAuth·SSO·구독으로 OpenCode에 로그인한 계정이 키 파일을 따로 만들지 않고 검토를 돌릴 수 있게 두 모드를 더했다.
  - `store`: 서비스 계정의 OpenCode 데이터 디렉터리를 호출의 `XDG_DATA_HOME`으로 쓴다.
  - `home`: 계정의 홈을 호출의 `HOME`으로 쓴다.
  - CODEYE는 이 모드에서 키를 읽지 않고 호출 설정에 `apiKey`를 싣지 않는다. 도구 거부 설정과 요청 형식은 `managed`와 같다.
- 결정:
  - 모드는 `managed`·`store`·`home`이고 `store`만 `opencode_data_dir`을 받는다. 두 공유 모드는 CODEYE 키 파일·relay와 함께 쓰지 못한다.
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
  - `home`의 직접 읽기는 2.4.5에서 계정의 OpenAI 호환 공급자로 확인했다. 도구는 세 읽기 도구뿐이다.
    - 공급자의 도구 호출이 검증된 경우에만 켠다. 설정의 검증된 패키지, 또는 항목 없는 `openai`·`anthropic`이다.
    - 그 밖은 직접 읽기 없이 호출하며 한계 `opencode_login_home_direct_reading_off`를 남긴다.
  - 설정 파일이 있는 키 없는 모드는 파일의 `apiKey`만 읽지 않고 머리글은 `managed`처럼 읽어 보낸다. 게이트웨이가 머리글로 인증하는 경우가 있다.
  - 분석 소스 보호 목록(분석 대상 폴더가 될 수 없는 경로)은 모든 모드에서 OpenCode 인증 파일을 포함한다.
    - 공유 모드에서는 공유 디렉터리를 더한다. `store`는 데이터 홈의 `opencode`, `home`은 계정의 OpenCode 데이터·설정·상태·캐시·설치 디렉터리다.
    - 설정을 읽지 못하면 전부 보호한다. 아직 없는 경로는 가장 가까운 기존 상위 디렉터리를 풀어 비교한다.
    - 이는 호출의 실행기 보호 경로와 다른 목록이다.
- 자세한 동작: [OpenCode 로그인 방식](REVIEW.md#opencode-로그인-방식)

**A122 — OpenCode 설정 파일의 1.x·2.x 두 형식을 같은 내부 연결로 읽고, 연결 항목만 가져오며, 등록된 모델은 이름만 목록으로 보인다.** (기록 2026-12-07) REQ-026에 대해 다음을 확정한다.

- 정한 것: `provider`(1.x)와 `providers`(2.x)를 하나의 내부 연결(`ModelProvider`의 `NativeModel`)로 읽어 관리 설정을 한 경로(`managedOpenCodeEnv`)로 만든다.
  - 읽는 것은 패키지·주소·키·머리글·타임아웃·모델 ID·이름·`limit`·호환 설정뿐이다. 모델 목록은 이름만 보인다.
  - CODEYE 키 파일, `auth.json`, relay, 1.x 형식 설정의 요청·argv·환경은 바뀌지 않는다.

- 근거:
  - `mcp`, `lsp`, 플러그인, 에이전트, 명령, 권한, `capabilities.tools`는 읽지 않는다. 읽지 않으므로 호출에 닿지 않고 도구는 항상 끈다. 직접 읽기를 켠 호출만 플랫폼의 도구 세 가지를 받는다(A125).
  - 실행 파일 형식이 받을 수 있는 호환 설정만 보낸다. 2.x 실행 파일은 모두 받고, 1.x 실행 파일은 요청을 바꾸지 않는 `reasoningField`, `max_tokens`인 `maxTokensField`, `options.includeUsage`로 옮길 수 있는 `streamUsage`만 받는다. 그 밖의 설정은 요청이 달라지므로 호출하지 않는다(`model_compatibility_unsupported`). 호환 설정은 `@ai-sdk/openai-compatible` 패키지에서만 받는다.
  - 모델 이름의 규칙은 `internal/modelid` 하나다. 관리형 프로필, 호출 기록 검증, 보고서·기록 스키마의 `model` 길이(160)가 같은 말을 쓴다. 호출 기록이 거절할 이름은 설정할 때도 거절해야 한다. 기록 검증이 영숫자와 `._-`만 받던 때에는 공백이 있는 모델의 모든 호출이 기록에서 거부되어 검토가 끝나지 못했다.
  - 모델 목록은 이름만 싣는다(ID, 표시 이름, 공급자 표시 이름, 기본 여부). 표시 이름은 제어·서식(Cf)·줄 구분 문자를 버리고 128자까지다. 키·주소·머리글·파일 내용은 싣지 않는다.
  - 2.4.5는 provider ID가 `ollama`·`lmstudio`·`vllm`이면 선택한 provider 자신의 주소로 생존 확인 요청을 더 보낸다. 다른 세 ID에는 발견을 끄는 블록을 그대로 둔다.
- 대안:
  - 1.x 실행 파일이 받지 못하는 호환 설정을 버리고 호출하는 안: 요청이 설정과 달라지므로 호출하지 않고 `model_compatibility_unsupported`로 끝낸다.
- 한계:
  - 2.x 항목의 `canonical`, `body`, `tls`·전송 설정, 모델 `settings`는 옮기지 못해 그 항목은 고를 수 없다.
  - provider ID가 `openai`이면 2.4.5가 출력 상한을 지우므로 설정만으로 상한을 보낼 수 없다.
  - 지역 발견 provider ID의 시험은 선택한 provider의 기본 포트가 시험 환경에서 비어 있을 때만 그 포트를 지켜본다. 연결의 주체를 받은 뒤 `/proc`을 훑어 알아내므로 곧바로 열고 닫는 연결은 놓칠 수 있다.
  - 실모델 기능 확인은 자체 서빙 OpenAI 호환 모델 하나로 했다. 연결 확인은 2.4.5와 1.19.6에서 통과했고, 호출 동안 MCP 서버 프로세스가 없고 요청의 도구 수가 0이었다. 2.4.5의 합성 회귀 집합 호출 63회 중 46회가 수락됐다([평가 결과](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#자체-서빙-모델로-한-opencode-2x-기능-확인2026-12-07)).
- 자세한 동작:
  - [설정 파일의 등록 모델](REVIEW.md#설정-파일의-등록-모델): 두 형식의 대응표, 모델 이름 규칙과 오류 코드, 모델 목록, 출력 상한
  - [API](API.md)

**A123 — 자체 서빙 모델의 평가와 회귀 실행은 relay가 비용 없는 upstream으로 받고, 평가기 안의 직접 모드로 만들지 않는다.** (기록 2026-12-07) REQ-026에 대해 다음을 정한다. 요금이 드는 경로(`gpt-*`, `claude-*`, Messages 앞단)의 요청·장부·기록은 바뀌지 않는다. 이 relay와 평가기는 A233이 지웠다.

1. **relay를 거친다.** 평가의 도구 사용 확인(`exploration_gap`, `check_coverage`)은 relay 장부의 호출별 대화·도구 수를 읽는다. 직접 모드는 선로를 볼 수 없어 이 확인과 정답 누출 차단·입력 상한을 잃으므로, relay에 `--served-model`·`--unmetered`·`--served-config-file`을 더했다.
2. **비용 없음의 선언.** 운영자가 `--unmetered 공급자`로 선언해야 하고, `codeye-gateway`·`openai`·`anthropic`·`opencode`와 그 호스트는 선언해도 거절한다. 장부는 새 종류 `self-served`로 한 모델에 묶이며 금액 상한은 0, 요청 수만 묶는다.
3. **도구 앞단.** `chat_tools`는 chat completions의 `tool_calls` 왕복을 받는 relay 앞단이다. 제품은 이 앞단을 밝힌 relay에서만 비 Anthropic 모델의 직접 읽기를 허용한다. 설정 파일의 일반 모델은 relay에서 계속 탐색할 수 없다.
   - A125가 OpenCode 2.x와 확인한 패키지의 직접 실행에서 허용한다. 평가기의 직접 모델 실행도 설정 파일 모델에는 직접 읽기를 켠다(A126).
4. **한계.** 응답 모델 이름은 기록만 한다. upstream은 비스트리밍으로 한 번에 하나만 부른다. 도구 왕복은 OpenCode 2.4.5에서 가짜 upstream과 자체 서빙 모델 하나의 회귀 사례로 확인했다. 설정 파일의 `compatibility`는 relay 프로필에서 적용되지 않는다.

[모델 연결](REVIEW.md)

**A126 — 직접 모델 회귀 실행은 설정 파일 모델의 직접 읽기를 켜고, 직접 읽기는 장부가 아니라 보고서로 확인한다.** (기록 2026-12-08) REQ-026, TC-956·TC-995에 대해 다음을 확정한다. 이 실행기는 A233이 지웠다.

- 정한 것: `CODEYE_PILOT_DIRECT_CONFIG_FILE`의 모델에는 직접 읽기(`CODEYE_PILOT_MODEL_EXPLORE`와 그 예산)를 켤 수 있다.
  - 실행이 끝나면 보고서의 호출 행과 `code_review.exploration`으로 직접 읽기가 있었는지 세어 `direct-reading.json`과 출력에 남긴다.
  - 키 파일에 직접 읽기를 켠 실행은 제품 규칙을 밝히고 시작 전에 멈춘다. relay 모드와 제품 코드는 바뀌지 않는다.

- 근거:
  - 직접 읽기 거절은 확인이 relay 장부(요청마다 도구 선언)에 기대어 있었기 때문이다. A125가 설정 파일 모델의 직접 읽기를 열었고 자체 서빙 모델을 쓰는 운영자는 relay 없이 같은 경로를 돈다. 제품의 호출 기록이 호출마다 `turns`·도구 호출 수를 남기고 보고서가 그것을 `review_calls`와 `exploration`으로 싣는다. 모델의 말이 아닌 구조화된 기록이다.
  - 제품은 키 파일의 직접 읽기를 OpenAI·Anthropic 키에만 허용한다(`exploreSettingsError`). 그 공급자는 요금이 들어 직접 모델 모드가 이미 거절하므로 키 파일은 거절을 유지하고 그 규칙을 이유에 적는다.
  - 도구를 못 부르는 모델이 기능 확인 전체를 막으면 허용적인 기본값에 어긋난다. 그래서 실행은 계속하되 판정을 `verified`로 부르지 않고 출력과 파일에 이유를 적는다.
- 대안:
  - 직접 읽기를 계속 거절하는 안: 설정 파일 모델의 직접 읽기를 회귀 집합으로 볼 길이 없다.
  - 도구 호출이 0이면 실행을 실패시키는 안: 도구 호출을 못 하는 모델의 나머지 경로 확인까지 잃는다. 판정을 따로 남기는 쪽을 택했다.
  - 요청 단위의 도구 선언 확인을 직접 모드에도 두는 안: 선로를 볼 수 없어 불가능하다. relay가 필요하면 relay를 쓴다.
- 한계:
  - 보고서는 요청이 도구를 선언했는지를 보지 못한다. 도구를 선언하고 한 번도 부르지 않은 호출과 직접 읽기가 꺼진 호출은 `turns`로만 구분한다. 요청 단위 확인과 정답 누출 차단은 직접 모드에 없다.
  - 서빙한 읽기 수는 보고서 `exploration`의 역할별 값을 더한 것이고 `verified`는 도구 호출이 있는 호출과 읽기 서빙이 있다는 뜻일 뿐 읽은 내용의 질을 말하지 않는다.
  - 시험은 합성 보고서 집합이다. 자체 서빙 모델 하나로 직접 읽기를 켠 전체 회귀 집합 실행의 판정은 `partial`이었다. 직접 읽기 호출 69회 가운데 21회가 도구를 불렀고 읽기 76건이 서빙됐다([평가 결과](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION-RESULTS.md#설정-파일-모델의-직접-읽기-회귀-실행opencode-245-2026-12-08)).
- 자세한 동작: [설정 파일의 등록 모델](REVIEW.md#설정-파일의-등록-모델)

**A66 — 소진된 보류 분할은 `spent`로 옮기고, 선정 규칙을 먼저 고정한 holdout 분할을 봉인한다.** (기록 2026-11-26) REQ-027, NFR-010과 TC-283·318에 대해 한 번의 평가에 쓰여 봉인이 소진된 프로젝트 규모 `holdout` 분할은 상태를 이름으로 하는 `spent` 분할로 옮기고, 독립 평가가 필요하면 선정 규칙을 사례를 찾기 전에 커밋한 새 `holdout` 분할을 봉인한다. 평가 자료와 도구만 바뀌고 제품 동작은 바뀌지 않는다. 이 사례들은 A233이 지웠다.

- 근거:
  - 쓴 사례로 하는 이후 평가는 독립 평가가 아니다. 독립 주장에는 처음 보는 사례와 새 봉인이 필요하다.
  - 도구의 `--split holdout`은 봉인 분할을 가리키고 소진된 사례는 `spent`가 된다. 사례 ID(`PD-<언어>-NN`)는 바꾸지 않고 새 사례는 언어마다 이어지는 번호를 쓴다. 날짜나 차수를 이름에 쓰지 않는다.
  - 선정 규칙(구성·균형, 저장소·사례 형태·최근성, 제외, 고정한 검색 질의와 후보 순서, 멈춤 규칙)은 사례 폴더의 README에 먼저 커밋한다. 후보는 질의 결과 순서의 첫 적합 후보이고 건너뛴 이유는 코드로 기록한다. 사례 작성자는 검토 지침·평가 결과를 읽지 않고 CODEYE를 어떤 후보에도 실행하지 않는다. 규칙을 쓴 뒤의 해석 정리는 README의 규칙 변경 기록에 남긴다.
  - 사례 파일의 `split` 값이 사례 digest에 들어가므로 `spent`의 digest는 이름을 옮기기 전과 다르다. `corpus.py digest --split spent --as-split holdout`이 봉인 당시의 이름으로 다시 계산해 봉인 값과 같음을 `scripts/bundle_checks/docs.py`가 확인한다. 봉인 값은 평가 문서의 봉인 표와 그 파일의 상수가 같아야 하고, 표에 없으면 검사가 실패한다.
  - holdout 등록부는 corpus digest를 키로 하므로 새 digest로 처음부터 시작한다. `spent` 분할의 batch에는 `split_seal_spent` 표지를 붙여 `score`가 그 비교를 독립으로 내지 않는다.
  - `validate`는 holdout이 있으면 18개, 언어마다 3개, 종류 9/9, 같은 언어에서 범주가 다르고 범주마다 2~3개, 두 번째 파일이 필요한 사례 14개 이상을 확인한다(`holdout_composition`). 분할 이름은 `dev`·`holdout`·`spent` 셋이다.
- 대안:
  - 소진된 사례 일부를 holdout에 남기는 안: 쓴 사례가 섞여 독립성을 되살리지 못한다.
  - 소진된 사례를 `dev`에 합치는 안: 조정에 쓰는 분할에 이미 평가한 사례가 섞여 두 분할의 의미가 흐려진다.
  - 기존 후보를 읽어 보고 고르는 안: 규칙을 먼저 고정하는 목적에 어긋난다.
- 한계:
  - 독립성은 선정 규칙과 작성자의 비열람에 기댄다. 실제 수정은 2026-01-01 이후 병합으로 모델의 기억 가능성을 줄일 뿐 없애지 못한다.
  - 선정 질의가 제목에 "fix"가 있는 PR과 별 수가 중간인 저장소로 기운다. 심은 Java 사례는 의존성 없는 라이브러리 쪽으로 더 기운다. `real_fix` 네 개는 한 파일 안에서 알아볼 수 있다.
  - 일부 사례의 검사는 프로젝트의 시험이 아니라 독립 검사이거나 외부 부품을 대체한 harness이고, 일부 프로젝트 시험은 이 노드에서 실행하지 못했다(사례마다 `verification.summary`).
  - 규칙을 쓴 뒤 정리한 해석이 선정을 바꾼 것(라이선스 선언 충돌의 범위, 배포 코드 자리, 범주 판정, 검사의 대체물)은 규칙 변경 기록에 있고, 어느 하나가 뒤집히면 사례가 바뀐다. 사례를 바꾸면 새 봉인이 필요하다.
**A233 — 옛 AI 코드 검토를 재던 평가 도구와 사례를 지운다. 평가는 작은 앱의 분석과 도구 분석의 판정으로 한다.** (기록 2026-12-22) REQ-027, REQ-061, NFR-010과 TC-33, TC-1669, TC-1670에 대해 다음을 확정한다. 제품이 relay 파일을 읽는 기능과 TC-437은 A241이 지웠다.

- 배경:
  - 이 도구와 사례는 발췌 검토와 코드를 직접 읽는 검토를 쟀다. 분석은 열세 단계로 바뀌었다. 함수 하나짜리 코드 쌍으로는 빌드, 앱 실행, 부하 단계를 재지 못한다(A204).
  - 채점기와 relay는 옛 검토의 요청과 기록 모양에 묶여 있다.
- 결정:
  - 평가 실행기와 채점기, 예산 relay, 합성 회귀 집합과 pull request 사례, 보류 집합, 프로젝트 규모 결함 집합을 지운다. 이것만 쓰던 검사와 시험도 지운다. 지운 시험의 번호는 [시험](TESTING.md) 표에 남기고 다시 쓰지 않는다.
  - 지운 도구와 사례는 태그 `v0.2.10`의 소스에 있다. 잰 결과는 [평가 결과](EVALUATION-RESULTS.md)에 남고, 그 기록을 읽는 말은 [지난 평가의 용어](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION.md#지난-평가의-용어)에 있다.
  - 분석 지침의 변경은 A204대로 확인하고, 도구 분석의 결과는 [도구 분석의 판정](EVALUATION.md#도구-분석의-판정)대로 판정한다. 옛 검토 지침(`prompts/review/`)은 고치지 않는다.
  - 유료 모델 호출의 원칙은 [평가 원칙](EVALUATION.md#평가-원칙)의 한 문단이다.
  - 제품이 relay 파일을 읽는 기능은 그대로다. 발췌 검토의 제품 경로 시험은 시험이 쓴 relay 파일로 가짜 upstream을 부른다(TC-437).
- 영향받는 결정: A30, A66, A79, A82, A86, A90, A91, A103, A123, A126은 대상이 없어졌다. A33, A52, A88, A92, A204는 평가에 관한 부분만 없어졌다.
- 대안:
  - 사례를 새 분석의 평가에 쓰는 안: 실행할 앱과 견줄 문서가 없어 대부분의 단계가 할 일 없음이 된다.
  - 도구만 남기는 안: 옛 검토의 기록을 읽는 코드라 그 검토의 코드를 지우면 돌지 않는다.
- 비용: 유료 요청을 하나씩 막는 장치가 없어진다. 유료 모델로 잴 때는 지출을 막을 방법을 먼저 정한다.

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

**A108 — 다른 검토 범위가 같은 결함을 적은 AI 검토 발견은 보고서가 구조 필드로만 하나로 합치고, 합친 발견을 잃지 않게 남긴다.** (기록 2026-12-04) REQ-010·011·012·013·028·029·048과 TC-630~644에 대해 다음을 확정한다. 합치는 일은 A241이 지웠다. 저장된 보고서의 합친 발견은 그대로 읽는다.

- 정한 것: 서로 다른 검토 범위(전체 조사와 모듈 묶음, 또는 두 묶음)의 조사 후보가 같은 결함이면 보고서 생성기가 하나의 발견으로 합친다.
  - 합치는 기준은 후보가 좁혀 인용한 줄의 겹침과 구조 필드뿐이다. 합친 발견은 남는 발견 아래에 전부 남긴다.
  - 모델에 보내는 것(검토 지침, 요청 구성, 역할 상한)은 바꾸지 않는다.

- 근거:
  - 검토 범위마다 그 범위의 verify가 후보를 판정하고 범위 사이에서 합치는 단계가 없었다. fingerprint는 묶음 키이고 모델 후보의 식별은 인용 경로·심볼과 원인 분류라 같은 결함의 두 후보도 인용한 줄이 다르면 다른 값이 된다.
  - 같은 18개 프로젝트의 세 구성에서 판정자가 같은 보고서의 다른 발견과 중복으로 본 모델 발견은 기본 196건 중 10건, 역할별 effort 218건 중 8건, effort와 모델 직접 읽기 226건 중 37건이었다.
    - 직접 읽기의 37쌍 중 28쌍은 전체 조사와 묶음 조사(또는 두 묶음)의 조사 후보다. 그 모든 쌍에서 묶음 후보의 인용 줄이 전체 조사가 받은 발췌와 겹쳤다.
    - 나머지는 도구 진단 분류·해석 후보가 낀 쌍이었다.
  - 합치는 규칙은 두 후보가 스스로 좁혀 인용한 줄(`origin: cited`와 한 줄짜리 발췌를 통째로 인용한 줄)이 합집합의 2/5 이상 겹치고 범주·검증 상태·게시 시점 판정이 같을 때이다. 여러 줄 창을 통째로 인용한 것은 결함이 어느 줄에 있는지 말하지 않으므로 세지 않는다. 처음의 줄 비교는 창 전체 인용도 세어, 두 후보가 같은 창의 다른 줄을 말해도 합칠 수 있었다.
  - 후보 규칙을 같은 자료로 쟀다. 채택한 규칙은 판정자의 중복 쌍 28개 가운데 22개를 합치고 잘못 합친 쌍이 0이며, 중복이 아닌 쌍 128개가 모두 같은 발췌 창을 인용했다고 놓아도 합치는 수가 0이다. 판정자가 중복이라 하지 않은 쌍의 겹침은 최대 0.19로 기준 0.4와 떨어져 있다. 첫 인용 범위만 보는 규칙은 같은 함수의 다른 조건·다른 실패 경로를 가진 서로 다른 결함을 잘못 합쳤다.
  - 같은 저장 보고서 54개에 다시 적용하면(모델 호출 없음) 직접 읽기 구성에서 판정자의 중복 37건 중 20건이 없어지고, 합친 20건은 모두 판정자의 중복이었다. 기본·effort 구성은 아무것도 합치지 않는다.
  - 남는 발견은 심각도가 높은 쪽, 같으면 발견 ID가 앞선 쪽이어서 호출 순서가 결과를 바꾸지 않는다. 남는 발견의 필드는 하나도 바꾸지 않는다. 합친 발견의 근거를 남는 발견에 더하면 그 발견의 verify가 보지 않은 근거가 카드·SARIF·고칠 요청에 나타나고 합친 발견의 문장이 보고서에서 사라진다. 합친 발견은 `merged_findings`에 문장·근거·fingerprint까지 따로 두고 닫힌 펼침으로 보인다.
  - 검증 상태와 판정이 같은 것만 합치므로 합쳐서 상태가 올라가지 않고, 사람의 판단이 다른 발견에 숨지 않는다. 합친 발견의 fingerprint와 이슈, 줄 댓글의 행은 잃지 않게 남겨, 합치기가 풀려도 다시 달지 않고 비교의 두 식별이 유지된다.
  - 합치는 판단은 경로·좁힌 줄 범위·근거 종류·범주·검증 상태·판정·범위로만 하고 제목·문장은 쓰지 않는다. 좁힌 줄은 생성할 때 검토 기록에서 읽고 보고서에 저장하지 않으므로 저장 리비전은 다시 합치지 않는다. 바뀐 것은 controller의 보고서 생성기와 비교·판정·댓글뿐이고 워커 기록과 요청은 그대로다.
- 대안:
  - verify 앞에서 후보를 합치는 안: verify 입력을 바꾸므로 유료 회귀 측정 없이는 하지 않는다.
  - 제목·문장 유사도: 구조 필드가 아니다.
  - 좁힌 줄 규칙에 fingerprint의 심볼을 함께 요구하는 안: 이 자료에서 조건에 맞는 쌍의 심볼이 모두 비어 쓸 수 없었다.
  - 두 후보의 인용 줄 수에 상한을 두는 안: 중복 쌍의 인용 줄 수가 17~154줄이라, 잘못 합침을 줄이는 상한은 재현율도 함께 잃는다(20줄이면 합치는 쌍이 28개 중 1개).
  - 분류·해석 후보가 낀 중복(직접 읽기 9건, 기본 10건, effort 8건)을 겹침으로 합치는 안: 진단 한 줄만 인용한 후보와 함수를 넓게 인용한 후보라 겹침이 낮고, 겹침 기준으로 잡으면 다른 결함을 함께 합친다.
- 한계:
  - 기준(2/5)과 좁힌 줄이라는 두 번째 키는 이 18개 프로젝트에서 정하고 같은 자료로 쟀다(표본 안).
  - 합칠지는 플랫폼의 발췌 창이 아니라 모델이 고른 줄 범위에 달려 있다. 모델이 줄을 좁히지 않으면 같은 결함도 합치지 않고, 같은 줄을 좁혀 가리킨 다른 결함은 합칠 수 있다.
  - 직접 읽기에서 남는 중복 17건은 분류 후보가 낀 9건과 범주가 다르거나 겹침이 기준 아래인 조사 후보 8건이다.
    - 근본 원인은 입력 쪽이다. 묶음 조사가 전체 조사가 이미 읽은 코드를 다시 읽고, 분류 slot이 조사 후보를 모른다.
    - 묶음 범위에서 직접 읽은 범위 빼기, 분류 요청에 조사 후보 알리기, 범위 사이 verify는 모델 입력의 변경이라 소유자의 결정과 회귀 측정이 필요하다.
  - 추세는 합치기 시작한 점을 표시만 하고 그 전 점을 다시 세지 않는다.
  - 지운 줄을 인용한 발견은 합치기에 참여하지 않는다(A109).
  - 합친 발견의 검토는 비교 응답의 펼침 항목에만 보이고 남는 발견의 판정·집계에는 쓰지 않는다.
- 자세한 동작: [같은 결함의 검토 결과 합치기](REPORT.md#같은-결함의-검토-결과-합치기) · [프로젝트 추세](REPORT.md#프로젝트-추세)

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

**A187 — 보고서 생성기 40은 직접 검토 세션의 후보를 다시 확인 결과와 함께 AI 코드 검토 발견으로 싣고, 직접 경로의 AI 검토 상태를 세션과 다시 확인의 수로 정한다.** (기록 2026-12-19) REQ-010/012/013, REQ-026/027, NFR-007/008과 TC-1549, TC-1558~TC-1563에 대해 다음을 확정한다. 이 발견과 상태를 만드는 일은 A241이 지웠다. 저장된 보고서는 그대로 읽는다.

- 배경: 생성기 39는 세션 기록을 검증하고 `direct_review_not_shown`만 실었다. 다시 확인(A186)이 후보마다 플랫폼이 정한 결과를 남기므로 보고서가 그것을 보일 수 있다. 상태와 통계는 구조화 데이터에서만 정한다.
- 결정:
  - 받은 세션의 후보마다 발견 하나(`review_sc_…`). 같은 후보 ID는 한 발견이고 가장 앞 slot의 글을 쓴다. 범주·심각도는 모델이 제출한 값이며 측정값이 아니다.
  - `findings[].recheck`에 결과, 실행 수, 반박 근거 줄, 반박한 실행의 질문, 낸 세션을 싣는다. 검증 상태는 `supported`·`refuted`·`inconclusive`는 그대로, 답 없는 slot과 slot 밖은 `unreviewed`다.
  - 기본 목록은 `supported`(문제 의심)뿐이다. 나머지는 참고 `recheck_refuted`·`recheck_inconclusive`·`recheck_not_done`이다. 지우지 않는다.
  - `code_review.review_path`, `sessions`, `recheck`, `session_list`, `session_coverage`를 함께 싣는다. 결과별 수의 합은 후보 수, 세션 결과의 합은 계획 수이며, 읽기 검증이 발견과 다시 대조한다. 건너뛴 slot(`no_recheck_candidate`)은 계획이 아니다.
  - AI 검토 상태: 모든 세션을 받고 계획한 slot이 모두 답했으면 `performed`, 받은 세션이 있으면 `partial`, 없으면 `not_performed`. slot 한도 밖의 후보는 한계이고 상태를 바꾸지 않는다. 보고서 상태와 결론 규칙은 생성기 39 그대로다.
  - AI가 읽은 범위는 세션 도구 기록(기록이 SHA-256으로 가리킨 artifact)에서 읽는다. 온전하지 않으면 읽지 않은 파일을 말하지 않고 노출 파일 수는 모름이다.
  - 반박 근거 줄과 세션 후보 위치는 발췌 묶음에 들어간다.
  - 발견 식별은 후보 ID에서 만들어 실행 사이 비교가 제목과 위치가 같은 후보를 같은 발견으로 본다.
- 대안:
  - 기록 없는 후보마다 slot 순서를 다시 계산한다: 워커의 순서 규칙을 보고서에 복제하게 된다. 기록이 없는 slot이 있으면 그 후보들을 `not_rechecked`로 둔다(두 경우 모두 "다시 확인 못 함").
  - `inconclusive`를 기본 목록에 둔다: 측정 대상(정확도)은 `supported`만이다.
  - 다시 확인 못 한 후보가 있으면 AI 검토를 `partial`로 한다: 30개 한도는 계획한 제한이고 실행 실패가 아니다.
- 결과: 생성기 39 이하의 리비전은 그대로 읽히고 그려진다. 발췌 경로 실행은 생성기 번호 말고 같다.

**A198 — 다시 확인하지 못한 직접 검토 발견은 기본 목록에 "다시 확인 못 함"으로 남는다.** (기록 2026-12-21) REQ-012, REQ-013, REQ-027과 TC-1647~TC-1651에 대해 다음을 확정한다. 이 발견을 만드는 일은 A241이 지웠다. 저장된 보고서는 그대로 읽는다.

- 배경:
  - 생성기 40과 41은 다시 확인 결과가 `not_rechecked`·`not_run`인 발견을 참고 `recheck_not_done`으로 보냈다. 기본 목록에는 `supported`만 있었다.
  - 이런 발견은 반박된 적이 없다. slot의 실행이 답 없이 끝났거나 slot이 시작하지 못했다. 참고로 보내면 모델의 답이 아니라 플랫폼의 실패가 발견을 가린다.
  - 정적 분석 행은 다시 확인하지 못해도 기본 목록에 남는다([A188](DECISIONS.md)). 같은 경우를 두 가지로 다뤘다.
- 결정:
  - 생성기 42부터 `not_rechecked`·`not_run`인 발견은 기본 목록에 남고 참고 이유가 붙지 않는다. 검증 상태는 `unreviewed`이고 이름은 "다시 확인 못 함"이다. 답으로 끝난 실행 수를 함께 보인다("확인 2번 중 1번 답함"). 시작하지 못한 slot의 발견은 이름만 보인다.
  - "문제 의심"은 그대로 두 실행이 모두 선다고 답한 발견(`supported`)뿐이다. 다시 확인하지 못한 발견은 문제 의심 수, 조치 항목 수(`actionable_findings`), 먼저 확인할 항목(`priorities`)에 들지 않는다. 보고서 상태와 결론은 미검토 도구 결과와 같은 규칙으로 정한다.
  - 판단 보류(`inconclusive`)는 참고 `recheck_inconclusive`에 남는다. 두 실행이 모두 답했고 함께 서지 않은 결과다.
  - 시험·예제 코드의 발견은 그대로 `test_or_example_code`다.
  - 생성기 41까지의 리비전은 저장된 그대로 읽히고 그려진다. `recheck_not_done`은 그 리비전에 남는다.
  - [분석 정확도](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/EVALUATION.md#분석-성공률과-정확도)의 "먼저 확인할 것으로 보여 주는 결과"에 이 발견이 든다. 생성기 42부터의 보고서에서 세고, 수는 "문제 의심"과 "다시 확인 못 함"으로 나눠 적는다. 생성기 41까지의 보고서로 잰 수는 그 보고서가 보여 준 대로 센 것이다.
- 대안:
  - 답 없이 끝난 실행을 한 번 더 시도한다: 다시 확인의 실행 수 규칙이 바뀐다. 발견이 기본 목록에 남으면 가려지지 않는다.
  - 판단 보류도 기본 목록에 둔다: 두 실행이 답한 결과를 보고서가 뒤집게 된다.

**A192 — Opengrep 팩 `codeye-taint`의 결과는 기본 목록이 아니라 참고(`noisy_rule`)에 둔다.** (기록 2026-12-19) REQ-007/012, NFR-006과 TC-1593~TC-1595에 대해 다음을 확정한다.

- 배경: 팩은 한 파일 안에서 요청 입력이 위험한 호출에 닿는 흐름을 찾는 선택형 깊이 분석기이고 진단마다 분류가 필요하다([Opengrep 규칙 측정](ANALYZERS.md#opengrep-규칙-측정)).
  - 실제 애플리케이션 27개에서 진단 10건 중 실제 흐름은 0건이었다.
  - 소유자 프로젝트 여섯 개를 모델 없이 다시 실행했을 때 기본 목록의 Opengrep 10건(Go 경로 7, Go SQL 1, Go SSRF 1, JS SSRF 1)을 독립 판정자(AI 하나, 출처를 모르고 코드와 대조)가 모두 코드와 어긋난다고 봤다. 같은 실행의 다른 기본 목록 39건에는 어긋난 것이 없었다.
  - 실제 코드에서 이 팩의 기본 목록 결과는 20건 중 맞은 것이 0건이다([평가 결과](EVALUATION-RESULTS.md#도구-분석만-다시-잰-결과2026-12-19)).
- 결정:
  - 오탐 목록(`NoisyRules`, [A143](DECISIONS.md))에 `any.opengrep`의 모든 규칙을 한 항목으로 넣는다. 항목의 규칙이 비어 있으면 그 도구의 모든 규칙이라는 뜻이라, 팩에 나중에 더하는 규칙도 따른다. 기존 항목은 규칙 ID 하나에 그대로 맞는다.
  - 이유는 `noisy_rule`이고 이유를 정하는 순서는 그대로다. 테스트·예제 코드의 결과는 먼저 `test_or_example_code`다. 심각도, 도구의 진단, 관찰, `reference_by_reason`·`reference_by_area`의 수는 기존 오탐 규칙과 같게 동작한다.
  - 워커의 정적 다시 확인 slot(`review.recheck.oNNN`, [A188](DECISIONS.md))은 보고서의 `StaticRowsShownFirst`가 고른 행에만 쓴다. Opengrep 행은 먼저 보이지 않으므로 그 함수에서 빠지고 워커에 둘째 규칙은 없다.
  - 저장된 보고서는 그대로 읽힌다. `noisy_rule`은 생성기 36부터 있는 이유이고 읽기는 이유 코드만 보므로 새 생성기 번호를 만들지 않는다. 생성기 41로 만든 보고서의 기본 목록에 있는 Opengrep 행도 유효하다.
- 대안:
  - 기본 목록에 두고 정적 다시 확인에 맡긴다: 모델이 없거나 발췌 경로를 쓰는 실행의 보고서는 이 행을 먼저 보인다. 다시 확인은 모델이 있는 직접 경로에서만 돈다.
  - 심각도만 낮춘다: 이미 낮췄고(medium·low) 기본 목록에 놓이는 것은 심각도에 달려 있지 않다.
  - 분석기를 없앤다: 결과를 참고로 계속 볼 수 있게 둔다.
- 결과: AI 코드 검토의 다시 확인이 지지해도 Opengrep 행은 참고에서 올라오지 않는다. 분석 단계가 확인한 문제로 이어진 행은 기본 목록에 놓인다([A217](#분석-단계)).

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
  - 정적 다시 확인에 맡긴다: 모델이 있는 직접 경로에서만 돌고 결과를 받아도 행은 기본 목록에 남는다.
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

## 변경 절차

영향 받는 요구 ID, 변경 이유, 대안, migration/호환 영향, 보안/품질/운영 비용, 수정할 schema/API/fixture/수용 테스트를 기록한다. 숫자 기본값을 바꿀 때 실제 측정과 단순 추정을 구분한다. 모든 질문을 사용자 폼 필수 입력으로 해결하려 하지 않는다. 새 결정은 다음 A 번호를 받고 이 문서의 주제 절에 넣는다. 기록일을 적는다.
