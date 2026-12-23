# 기반의 결정

환경 진단, 개발 저장소의 CI, 데이터를 저장하는 방식, API를 어떻게, 왜 정했는지 적는다. 번호로 찾으려면 [번호 찾아보기](../DECISIONS.md#번호-찾아보기)를 쓴다.

**차례**: [기반·진단·개발 저장소](#기반진단개발-저장소) · [저장과 API](#저장과-api)

## 기반·진단·개발 저장소

**A11 — 첫 실행 기반의 경계.** (2026-11-17) REQ-004/026/030, NFR-001/006에 대해 버전·접근·인증 query의 실측과 미검증 능력을 분리한다.

- 실행 기반의 첫 구성은 doctor와 로컬 진단 파일 뷰어다. 저장 계층과 인증 API 없이 동작하는 임시 in-memory run API를 두지 않는다.
- `start`를 정적 데모 서버 의미로 쓰지 않는다. 지금의 `start`는 개인 모드 supervisor다(A32).
- 진단 schema·예시·validator와 TC-36~39가 이 경계를 고정한다. 상세 근거는 [운영](../OPERATIONS.md)을 따른다.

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
- 실행 범위는 [시험](../TESTING.md)에 있다.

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
- 오류·호환·migration 세부는 [아키텍처](../ARCHITECTURE.md)를 따른다.

**A15 — 개인 모드 인증.** (기록 2026-11-18) loopback 전용 `codeye serve`를 제공한다.

- controller+agent를 함께 띄우는 `start`는 별도 supervisor 명령이다(A32에서 구현).
- CLI에서 발급하는 일회용 launch link는 0600 파일에 저장하며 DB에는 token hash만 보관한다. `codeye up`·`open`은 터미널에 출력한다(A38).
- 세션 cookie·same-origin Host/Origin·CSRF를 강제하고 비구성원은 404로 존재를 숨긴다.
- migration 0002는 forward migration이며 배포/doctor에서 자동 적용하지 않는다.
- source 접근은 declared_unverified이고 worker 연결 전 queued를 성공으로 바꾸지 않는다.
- 브라우저 CSP 호환을 위해 JSON validator는 빌드 시 생성한다.
- [API](../API.md)를 따른다.

**A260 — 프로젝트의 분석 선택은 바뀐 것만 보내고, 서버는 저장된 값에서 그것만 바꾼다.** (기록 2026-12-24) REQ-014, REQ-015와 TC-1881, TC-1882에 대해 다음을 확정한다.

- 배경: 화면이 가진 선택 전체를 보내면, 그 사이에 다른 탭이나 다른 관리자가 바꾼 선택이 알림 없이 돌아간다. 꺼 둔 저장소 코드 실행도 그렇게 도로 켜진다.
- 결정: `PATCH /projects/{id}/analysis`는 보낸 선택만 바꾼다. 서버는 프로젝트 행을 잠근 채 저장된 값을 읽고 쓴다. 웹 화면과 `codeye up --comment`는 바뀐 선택만 저장한다. `PUT`은 선택 전체를 바꾸는 요청으로 그대로 둔다.
- 이유: 선택은 서로 기대지 않는 값이라 둘 다 남는 것이 두 사람이 바란 결과다. 같은 선택을 바꾸면 나중에 온 것이 남고, 저장한 화면이 그 값을 보인다.
- 대안:
  - 점검 목록과 예약처럼 읽은 뒤에 바뀌었으면 409로 거절한다: 상자 하나를 바꾸려는 사람이 상관없는 변경 때문에 다시 눌러야 한다.
  - `PUT`이 보내지 않은 선택을 그대로 두게 한다: 필드를 빼서 기본값으로 되돌리던 요청의 뜻이 바뀐다.
