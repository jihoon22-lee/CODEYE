# 보고서와 화면

종합에서 결과를 읽는 순서는 [보고서 패널](#보고서-패널)에 있다. [분석 종류별 절](#분석-종류별-절), [테스트 결과](#테스트-결과), [run 비교](#run-비교), [내보내기](#markdown과-html-렌더링)에서 각 결과의 표시 규칙과 근거를 확인한다. HTTP 계약은 [API](API.md), 분석 입력과 관찰은 [모델 연결](REVIEW.md)과 [분석기](ANALYZERS.md), 실행·완료는 [실행](EXECUTION.md)을 따른다.

**차례**: [보고서 문서](#보고서-문서) · [보고서 구성](#보고서-구성) · [분석 종류별 절](#분석-종류별-절) · [상태와 판정](#상태와-판정) · [집계](#집계) · [기본 목록과 참고](#기본-목록과-참고) · [분석 범위와 한계](#분석-범위와-한계) · [발견 항목 읽기](#발견-항목-읽기) ·
[코드 미포함 내보내기](#코드-미포함-내보내기) · [Markdown과 HTML 렌더링](#markdown과-html-렌더링) · [발견 식별 fp2](#발견-식별-fp2) · [run 비교](#run-비교) · [사람 판정](#사람-판정) · [프로젝트 추세](#프로젝트-추세) · [용어와 문체](#용어와-문체) · [웹 화면](#웹-화면) · [설계 계약(미구현)](#설계-계약미구현) · [접근성](#접근성) · [사용자 수용 기준](#사용자-수용-기준)

## 보고서 문서

보고서는 run의 리비전마다 저장하는 구조화 JSON 한 벌이다. 형식의 기준은 [보고서 스키마](../schemas/report.schema.json)와 [발견 스키마](../schemas/finding.schema.json)이고 생성 코드는 [`internal/report`](../internal/report/build.go)다.

| 항목 | 현재 값과 규칙 |
|---|---|
| `schema_version` | `0.1`. 새 필드는 모두 선택 필드다. |
| `demo` | 제품이 게시한 보고서는 항상 `false`다. [`examples/report.json`](../examples/report.json)은 현재 builder가 실제 worker 파이프라인과 대본 모델 응답으로 만든 합성 예시(`demo: true`)이고, [`examples/report-go-vet.json`](../examples/report-go-vet.json)은 builder 1 시절의 실제 코드 미포함 내보내기다(분석 종류별 절 없음). |
| `builder.id` / `builder.version` | `codeye-report` / `43`. 생성 시점의 버전을 저장한다. 이전 보고서에 없는 필드는 비워 두고, 화면은 저장된 절과 근거만 표시한다. |
| `builder.input_digest` | run·snapshot·attempt 사실, task 행, 결과 manifest, 산출물 행, 게시 시점 판정 집합과 builder ID·버전·스키마 버전을 SHA-256으로 계산한다. 프로젝트 정보가 있으면 프로젝트명·소스 경로·분석 시작 및 종료 시각을 포함한다. PR 실행에는 고정한 PR 정보도 포함한다. 보고서 ID·리비전·보고서 생성 시각은 제외한다. |
| `export.include_code` | 저장본은 `true`다. 코드 미포함 내보내기는 같은 저장본의 projection이며 `false`다. |

보고서 builder는 I/O를 하지 않고 모델을 부르지 않는다. 게시 서비스 [`internal/reportsvc`](../internal/reportsvc/publisher.go)가 DB 행과 산출물 바이트를 읽어 크기·SHA-256을 다시 확인한 뒤 넘긴다. 저장할 때는 생성 검증 `ValidateBuilt`를, 읽을 때는 저장 리비전 검증 `ValidateStored`를 거친다. 두 검증은 [생성할 때와 읽을 때의 검증](#생성할-때와-읽을-때의-검증)에 있다. 저장 본문이 검증에 실패하면 조회는 500 `REPORT_INVALID`로 끝나며 깨진 본문을 내보내지 않는다.

### 생성할 때와 읽을 때의 검증

저장된 리비전은 뒤의 릴리스에서도 그대로 열려야 한다. 그래서 검증을 둘로 나눈다([A107](DECISIONS.md#보고서)).

- **생성 검증(`ValidateBuilt`).** `Build`·`Marshal`(게시 서비스가 저장하는 바이트)과 시험이 부른다.
  - 읽을 때의 확인 전부에 더해, 생성기가 이 릴리스의 규칙으로 정한 값이 오늘의 계산과 같은지 본다.
    - `summary`: `ComputeSummary`
    - 두 절의 발견 집계 합, `quality_verdict`, `with-tests`의 `coverage.test_status`
    - 종합 블록 `overviewOf`와 첫머리 `openingOf`
    - 관찰의 `path_class`, `candidate_not_shipped`·`hypothesis_not_shipped` 표시
    - 지표 묶음의 최댓값·임계값, 도구 진단 분류의 대상·버킷·수, 검토 장부의 상태, 관련 위치를 남기는 분석기
  - 정책 판단도 여기서만 한다.
    - 비밀값 패턴: `record.Sensitive`
    - 실행 주장 문구와 길이 상한: `record.ProseText`
    - 자격증명 파일 이름: `SafePath`
    - 발췌 창의 크기·위치와 자격증명 검사
    - 원천 종류: `SourceKind`
    - 문서 주장의 범위, 사용자 안내 문서 판정, 완료 주장 문구, 통찰 항목의 수 상한과 인용 규칙
- **저장 리비전 검증(`ValidateStored`).** 저장 보고서를 읽는 모든 곳(보고서·내보내기, 비교, 추세, 발견 판정 기록, 이슈 만들기와 그 선점 확인, PR 댓글과 미리보기, `codeye run report`, `codeye report verify`)은 `report.OpenStored`로 읽는다.
  - 이 함수는 본문의 SHA-256을 행의 `body_sha256`과 먼저 대조하고(다르면 `digest_mismatch`로 아무것도 쓰지 않는다) 그다음 `Unmarshal`(엄격한 해석과 이 검증)을 부른다.
  - 몇 필드만 읽는 건너뛰기 기준과 언어 목록은 `CheckStoredDigest`로 대조만 먼저 한다.
  - 패키지 밖에서 `report.Unmarshal`을 쓰거나 `reports.body`를 `body_sha256` 없이 읽는 질의를 시험이 막는다.
  - 코드 미포함 내보내기는 `MarshalStored`로 오늘의 projection을 같은 검증으로 확인한다.
  - **확인 대상.**
    - 문서의 모양과 그 리비전을 쓴 생성기의 닫힌 코드 목록·버전 조건
    - 해석되는 참조(작업·산출물·관찰·발견·근거·우선순위·첫머리의 ID)
    - 범위(줄 번호, 색인)
    - 자기 목록을 세는 수(정적 분석 행의 수, 지표 묶음 수와 `summary.metric_observations`, PR 항목 수, 장부·후속 조사·직접 읽기의 수 합, 첫머리의 수)
    - 종합 블록의 내부 일관성
      - 있는 절마다 한 줄이고 다른 줄은 없음
      - 줄의 상태는 그 절의 단계 상태
      - 목록 길이를 세는 수(요구사항·메모·의존성, 문서·읽은 문서·읽지 않은 문서·계약·충돌·질문·지시 메모, 도구·관찰·지표, 탐지·파일, 호출, 빈칸)는 그 목록의 길이
      - 음수 없음
      - 주의 항목은 종합의 줄을 가리키고 양수이며 코드가 겹치지 않고 목록을 세는 주의(`secrets_detected`·`analysis_gaps`·`document_conflicts`)는 그 목록과 같음
    - 표시가 붙을 수 있는 발견의 종류
    - 코드 미포함 규칙
    - 렌더러가 기대는 발췌 모양(1부터 시작하는 줄, 범위만큼의 줄, NUL·제어 문자 없음)
    - 깨끗한 판정은 `completed`에만이라는 규칙
  - 오늘의 규칙으로 다시 계산해 같은지 보지 않는다.
  - 도구 진단 분류는 `triaged`(분류 묶음이 가리킨 관찰 수)와 `triaged + interpreted ≤ diagnostics ≤ 관찰 수`만 본다.
  - 표시 종류는 모양만 본다(`path_class`는 위치 있는 생성기 23 이상의 관찰에만 코드 모양으로 있다).
  - 분류하는 수(조치 가능, 미확정, 배포 코드 아닌 진단 등)와 어떤 수·주의를 싣는지는 규칙이라 보지 않고, 수가 빠진 것도 오류가 아니다.

- 두 검증은 한 함수(`validateReport`)이고, 규칙에 기대는 확인은 이 릴리스의 규칙 집합(`rules`)을 매개변수로 받을 때만 한다.
- 저장 리비전 검증은 규칙 집합을 받지 않으므로 읽는 경로가 규칙에 기댈 수 없다.
- 전역 변수가 아니라 매개변수로 둔 것은 `-race`·병렬 시험에서 바꾼 규칙이 새지 않게 하려는 것이다.
- 읽을 수 없는 보고서(`digest_mismatch`, 해석·검증 실패)는 호출자가 알리던 대로 알린다:
  - 내보내기·이슈 화면·비교는 `REPORT_INVALID`
  - 추세는 그 점의 `report_unreadable`
  - 발견 판정과 이슈 선점은 검증 실패(`ErrInvalid`, 422)
  - PR 댓글은 `report_invalid`와 미리보기 오류
  - 건너뛰기 기준은 분석
  - 언어 목록은 언어 없음
- 저장소는 판정 기록·이슈 선점·PR 댓글에 행의 `body_sha256`을 함께 넘긴다.

- **읽을 때 남은 의존.** 읽는 경로와 출력 경로가 쓰는 이 패키지 밖의 규칙은 생성기 버전 조건 없이 바꾸면 이전 리비전의 판정이나 표시를 바꾼다:
  - 닫힌 코드 목록(상태, 분류, 단계 상태, 첫머리 코드, 탐색 거절 코드, 후속 조사 이유·처리, 노력 수준, 출력 상한, 장부 상한)
  - `ExcerptID`와 `record`의 키·코드 모양
  - 문서 공백의 경로·기호 모양(`envdoc`)
  - Go 패키지 그래프·시험 결과·Go 시험 실패 문서의 모양 확인(`gograph.Validate`, `resultdoc.ValidateCases`, `faildoc`)
  - 증거 경로의 모양(`domain.ValidateEvidencePath`: 상대 경로, 4096바이트 이하, 역슬래시·콜론·제어 문자·빈 칸·`.`·`..` 없음)
  - 관련 진단 메모의 글자 확인(`obsdoc.SafeText`, 상한 `relatedNoteBytes` 8192)
  - 저장소 주소 해석(`domain.RepositoryHost`)
  - Go 그래프의 순환·간접 경로 계산(`gograph.Cycle`·`Indirect`)
- 이 목록은 소스 digest로 고정되어 고치면 시험이 실패한다([TC-616](TESTING.md)).
- 값을 빼거나 모양을 좁히거나 상한을 낮추려면 둘 중 하나를 한다. 이전 생성기의 리비전에는 이전 규칙을 쓰도록 생성기 버전 조건을 두거나, 이전 규칙을 이 패키지에 복사한다.
- 출력 경로에서 오늘의 규칙을 쓰는 것은 코드 미포함 projection이 요구사항 제약을 비밀값 패턴으로 가리는 것 하나다. 이 규칙은 더 가리는 쪽으로만 바뀐다([TC-617](TESTING.md)).
- 생성기 28 이하의 첫머리 대체 경로(`decideOpening`)는 고치면 이전 리비전의 첫머리가 바뀌므로 고정 출력 digest 시험이 드러낸다.
- 출력 경로 밖에서 저장 리비전에 오늘의 계산을 쓰는 곳은 리비전을 열리지 않게 하지 않는다. 그런 곳은 다음과 같다.
  - 비교 화면에서 지금의 판정으로 센 수: 그 생성기의 규칙(`ComputeSummaryAt`). 게시 시점의 수와 추세의 수는 저장된 `summary`를 읽는다([A247](DECISIONS.md#보고서)).
  - PR 댓글의 짧은 목록: `FindingNotShipped`·`FindingHypothesisNotShipped`
  - 비교의 도구 지문·억제 계산
- 업그레이드에서 이런 남은 의존을 잡는 것이 `codeye report verify`다.

- 읽기에서 생성으로 옮긴 확인은 그 리비전이 게시될 때 생성 검증을 통과했다.
- 저장 바이트는 두 장치가 지킨다. `reports_body_digest` CHECK는 삽입 때 `body_sha256 = sha256(body)`를 요구한다. 수정 거부 트리거는 UPDATE를 늘 막고 DELETE는 프로젝트 삭제 중에만 허용한다.
- 본문을 읽는 모든 곳은 읽을 때마다 바이트의 SHA-256을 행의 값과 다시 비교한다(`OpenStored`).
- 내용 정책은 생성할 때 집행한다. 비밀값 패턴, 도구 메모와 발췌의 자격증명 검사, 자격증명 파일 이름이 여기에 든다.
- 저장된 리비전에 오늘의 정책을 적용하면 무엇이 걸리는지는 `codeye report verify`가 코드만으로 알린다(`report.ContentPolicy`). 이 확인은 리비전을 닫지 않는다.
- 렌더러와 JSON projection도 생성기의 규칙을 부르지 않는다.
- 이전 생성기가 그릴 때 쓴 규칙(부차 경로, 제3자 디렉터리)은 이 패키지에 복사해 둔다.
- 규칙을 바꾼 집합으로 그려도 저장 리비전의 출력이 같은 바이트인지는 생성기 19·23·28~32 고정 리비전의 출력 digest 고정 시험이 확인한다.
- 업그레이드 앞뒤로 모든 저장 리비전이 열리는지는 운영자가 [`codeye report verify`](OPERATIONS.md#저장-보고서-확인)로 확인한다.
- [검증](../internal/report/validate.go) · [규칙 집합](../internal/report/validate_rules.go)

### 게시와 리비전

1. 노드가 스냅샷을 고정하고 원시 stdout/stderr, 관찰 문서, 결과 manifest를 올린다. 모든 task가 실패해도 실행한 task가 있으면 결과 manifest 업로드를 시도한다.
2. 관리 서버의 게시 루프(기본 2초 간격, attempt 완료를 접수하면 즉시 한 번)가 release와 정리 확인(`cleanup_state=confirmed`)을 마친 현재 attempt 중 아직 보고서도 거부 기록도 없는 것을 고른다. 대상 run 상태는 `finalizing`, 완료 접수 뒤 취소 처리 중인 run, `failed`, `cancelled`다.
3. task 성공 여부는 PostgreSQL task 행에서 읽는다. 결과 manifest의 run·attempt·epoch·스냅샷·task 식별자와 산출물 참조를 저장된 행과 대조한다. manifest가 DB가 성공으로 기록하지 않은 task를 성공이라고 주장하면(`task_status_upgrade`) manifest를 거부한다. 거부된 manifest는 보고서를 막지 않는다. 보고서는 DB task 행만으로 만들고 거부 사유를 한계에 남긴다.
4. 같은 트랜잭션에서 현재 epoch·release·정리·manifest·run 상태를 다시 확인하고 보고서 본문, run 종결 상태, `report.published` 이벤트를 함께 저장한다.
5. 같은 run에서 같은 `input_digest`의 보고서가 이미 있으면 그 리비전을 그대로 쓴다. 리비전 번호는 run마다 1부터 빈틈없이 오른다. 동시 게시는 유일 제약으로 하나만 성공하고 나머지는 다음 패스에서 다시 읽는다.
6. 스냅샷을 고정한 뒤 실패·취소된 실행도 확인할 수 있는 사실을 담아 해당 상태의 보고서를 게시한다. 스냅샷 고정 전에 끝난 실행은 보고서 없이 run 상태와 사유로만 추적한다.
7. 저장 오류로 멈추면 다음 패스에서 다시 시도한다. 검증할 수 없는 입력(소스 manifest 없음·무결성 실패, task key 없음, builder 입력 거부)은 attempt마다 한 번 거부로 기록하며, `finalizing`이던 run은 `failed`가 된다.

**builder 버전을 올리면.** 버전은 `input_digest`에 들어가므로 같은 사실이라도 새 builder의 입력은 다른 digest가 된다. 게시 루프는 이미 보고서가 있는 attempt를 다시 빌드하지 않는다. 따라서 게시된 리비전은 바뀌지 않고, 새 builder는 그 뒤에 게시되는 보고서에만 적용된다. 재시도로 새 attempt가 생기면 그 attempt의 보고서가 다음 리비전이 된다. 비교는 리비전마다 저장된 `builder.version`을 읽어 처리 방식을 고른다([발견 식별](#발견-식별-fp2)).

### 내보내기 형식

JSON·Markdown·자체 포함 HTML·SARIF는 같은 리비전의 같은 projection에서 만든다. Markdown·HTML·SARIF는 요청 시점에 저장본에서 렌더링하며 run에서 다시 빌드하지 않는다. Markdown과 HTML은 기본이 요약 보기이고 `detail=full`이면 모든 행을 싣는다([내보내기 상세도](#내보내기-상세도)). JSON과 SARIF는 언제나 전체다. 모든 형식이 같은 `summary`와 같은 projection JSON digest를 보여준다. 경로·헤더는 [API](API.md)에 있다.

### SARIF 내보내기

`format=sarif`는 코드 검사 도구와 SARIF 보기 도구가 읽는 SARIF 2.1.0 로그 하나다. 생성 코드는 [`sarif.go`](../internal/report/sarif.go), 결정은 [A94](DECISIONS.md#보고서)다. 예시는 코드 포함 [`report.sarif`](../examples/report.sarif)와 코드 미포함 [`report-nocode.sarif`](../examples/report-nocode.sarif)다. 둘 다 [`examples/report.json`](../examples/report.json)의 현재 출력이다.

| SARIF | 값 |
|---|---|
| `runs` | run 하나. `tool.driver`는 `CODEYE`(버전은 보고서 생성기 버전)이고 규칙은 모두 driver에 있다. 분석기마다 run을 나누지 않는다. |
| `rules[].id` | 도구 진단은 `<분석기>/<규칙>`(예: `go.staticcheck/SA4006`, 첫 관찰의 도구와 규칙), AI 코드 검토 발견은 `codeye.review/<category>`, 관찰이 없는 도구 발견은 `codeye.tool/<category>`. projection과 실행이 바뀌어도 같다. |
| `results[]` | 발견 하나가 결과 하나다. 결과 수는 `summary.total_findings`와 같다. `message`는 projection의 제목(코드 미포함은 고정 형식 제목)이다. |
| `level` | `critical`·`high` → `error`, `medium` → `warning`, `low`·`info` → `note`. `kind`가 `fail`이 아니면 SARIF 규칙대로 `none`이다. |
| `kind` | `refuted` → `pass`(검토해 성립하지 않음). 검증하지 않았거나(`unreviewed`) 판단을 보류한(`inconclusive`) AI 코드 검토 후보 → `review`(사람 확인 필요). 도구 진단과 `supported`·`reproduced` 발견 → `fail`. |
| `suppressions` | 게시 시점 사람 판정이 숨김 판정(`accepted_risk`, `false_positive`, `suppressed`, `fixed_by_user`)인 발견에만 `kind: external`, `status: accepted`. 모델의 반증은 억제가 아니다. |
| `locations`, `relatedLocations` | 경로는 스냅샷 상대 경로를 세그먼트마다 퍼센트 인코딩한 URI이고 `uriBaseId: SRCROOT`다. 줄 범위가 없거나 올바르지 않으면 `region`을 두지 않는다(파일 전체). 근거·반대 근거 위치와 도구가 준 보조 위치를 `relatedLocations`에 `role`과 함께 싣는다. 보고서에 흐름 기록이 없으므로 `codeFlows`는 없다. |
| `partialFingerprints` | 코드 포함 내보내기에만 `codeyeFindingFingerprint/v1`에 저장된 식별(`fp2:…`, 이전 생성기의 식별은 저장된 그대로)을 싣는다. 코드 미포함 내보내기는 [같은 이유](#코드-미포함-내보내기)로 싣지 않는다. |
| `properties` | 결과마다 `findingId`, `origin`(`tool_diagnostic` 또는 `ai_code_review`), `validation`, `severity`, `category`, `disposition`, 관찰 ID. 출처는 `fingerprint_basis.producer`, 없으면(코드 미포함, 이전 생성기) 발견 ID(`review_…`)로 정한다. run에는 보고서 ID·리비전·상태·품질 판정·projection digest·`summary`·한계 코드를 싣는다. |
| `invocations[0]` | `executionSuccessful`은 보고서 상태가 `completed`일 때만 참이다. 성공하지 않은 task(실패·시간 초과·미지원·정책 제외 등), 성공하지 않은 분석기 행, 수행하지 않았거나 일부만 수행한 AI 검토를 `toolExecutionNotifications`로 싣는다. descriptor ID는 사유 코드(없으면 `task_<상태>`)이고 필수 task의 실패는 `error`, 선택 task의 정책 제외는 `note`, 나머지는 `warning`이다. |
| `versionControlProvenance` | Git 소스이면 등록한 저장소 주소와 고정 커밋. 로컬·NFS 폴더는 없다. |

코드 미포함 SARIF는 코드 미포함 JSON과 같은 projection이라 도구 원문·모델 서술·심볼·식별·설정 digest가 없다. 발췌(`snippet`)는 어느 쪽에도 싣지 않는다. [SARIF 2.1.0 schema](../schemas/third_party/sarif-schema-2.1.0.json)는 OASIS 공식 파일을 바꾸지 않고 [고지](../schemas/third_party/sarif-schema-2.1.0.NOTICE.txt)와 함께 두었고, `scripts/validate_bundle.py`가 두 예시를 이 schema로 검증한다(빌드·시험 중 내려받지 않는다).

**알려진 한계.** GitHub 문서는 결과의 `kind`와 `suppressions` 처리를 적지 않으며, 결과를 맞추는 데 `partialFingerprints`의 `primaryLocationLineHash`만 쓴다고 적는다. CODEYE는 소스 원문이 없어 그 값을 만들지 않으므로 API로 올리면 GitHub가 실행마다 같은 결과를 다른 경고로 볼 수 있다. 위치가 없는 결과는 GitHub에 표시되지 않는다.

## 보고서 구성

| 필드 | 내용 |
|---|---|
| `id`, `run_id`, `revision`, `created_at` | 리비전 식별과 게시 시각 |
| `status`, `quality_verdict` | [상태와 판정](#상태와-판정) |
| `inputs` | `snapshot_id`, `source_kind`(git·local), 고정 방식 설명, `commit_sha`(Git만), `manifest_sha256`, `profile`, 생성기 35부터 Git 스냅샷을 가져온 인증정보 `source_credential`(`kind`: `personal`·`platform`·`none`·`unknown`(서비스 에이전트가 아닌 노드가 자기 인증정보로 가져옴), `host`. 토큰과 계정은 없다. 식별 표의 **소스 인증**과 기술 표에 보인다, [개인 토큰](GITHUB.md#개인-토큰)) |
| `attempt` | 보고서가 설명하는 attempt의 ID·번호·lease epoch·완료 시 run 상태·정리 상태·사유 |
| `summary` | [집계](#집계) |
| `coverage` | [분석 범위와 한계](#분석-범위와-한계) |
| `tasks` | DB task 행: key, 상태, `required_for_verdict`, 사유 코드 |
| `executions` | task 안의 프로세스 실행: argv, 작업공간 상대 cwd, 환경변수 이름, 종료 코드, 정리, stdout/stderr 산출물과 잘림 여부, 시각 |
| `artifacts` | attempt 산출물의 ID·task·role·media type·SHA-256·크기·수락한 decoder. 원시 바이트는 넣지 않는다. |
| `observations` | 원시 도구 진단. 뒤 단계가 고쳐 쓰지 않는다. |
| `findings` | 발견 항목과 후보. [발견 항목 읽기](#발견-항목-읽기) |
| `limitations` | 한계 코드 목록(`code` 또는 `code:detail`) |
| `overview`, `environment`, `documents`, `static_analysis`, `metrics`, `secrets`, `code_review`, `gaps` | [분석 종류별 절](#분석-종류별-절)(builder 5부터) |
| `analysis` | 단계 분석(`stages`)의 첫 부분. [분석 결과](#분석-결과)(builder 43부터, `stages`에만) |

실행 기록은 절대 경로를 싣지 않는다. 검증이 cwd는 작업공간 상대 경로(또는 `[REDACTED]`)인지, argv에 절대 경로가 없는지 확인한다.

관찰은 원시 산출물에 묶인다. `raw_ref`는 그 task 실행의 원시 stream 산출물 ID, SHA-256, stream 순번, JSON pointer, 바이트 범위를 가리킨다. 위치는 도구가 확정한 줄 범위를 쓰고, 경로와 blob hash가 snapshot manifest와 일치할 때만 `evidence_state`가 `verified_against_source_manifest`다. 일치하지 않으면 `source_manifest_mismatch`, 확인할 수 없으면 `unresolved`이며 그 위치는 발견에 연결하지 않는다. `location_state`는 분석기 decoder가 준 값을 그대로 싣는다([분석기](ANALYZERS.md)).

## 분석 종류별 절

builder 5부터 보고서는 위 필드에 더해 분석 종류마다 한 블록을 싣는다. 기존 필드(`observations`, `findings`, `coverage`, `summary`, `tasks`, `limitations`)의 모양과 값은 그대로이며 새 블록은 모두 선택 필드다. 블록은 관찰과 발견을 ID로만 가리키고 본문을 복사하지 않는다. builder 4 이하 리비전에는 블록이 없고 다시 빌드하지 않으며, 세 형식과 웹 화면은 그 리비전을 [이전 평면 배치](#markdown과-html-렌더링)로 보여준다.

| 순서 | 절 | 블록 | 담는 것 |
|---|---|---|---|
| 1 | 종합 | `overview` | 절마다 단계 상태와 수(`sections[]`: `key`, `state`, `counts`), 먼저 볼 항목(`attention[]`: `section`, `code`, `count`), 생성기 29부터 종합 첫머리의 화면용 모델(`opening`, [조치 항목 우선 배치](#조치-항목-우선-배치)) |
| 2 | 환경 | `environment` | 탐색 결과 수락 여부(`discovery`), 모듈·manifest, 모듈이 선언한 도구 요구, 노드가 관측한 도구·분석기 버전, 요구별 판정, 의존성 받기 결과(`dependencies`, builder 7부터, 의존성 task가 없으면 생략), 모델 해석(`model`, `notes`)과 그 근거 목록 |
| 3 | 문서 | `documents` | 문서 목록과 읽음·예산 초과·제외 상태, 읽기 예산, 모듈별 적용 문서, 겹치는 안내, 모델 해석(계약·충돌·질문·지침 메모)과 근거 목록 |
| 4 | 정적 분석 | `static_analysis` | 생태계(`languages[].ecosystem`)별, 그 안에서 분석기 task별 한 행: 목적, 작업 상태·사유, 결과 수락 여부, exit class, 규칙 팩, 범위·처리 파일 수, 규칙별 관찰 수, 관찰·발견 ID |
| 5 | 구조·중복 | `metrics` | 복잡도·중복 분석기 작업과 측정값(이름·단위·임계값·최댓값·관찰 ID), Go 내부 패키지 의존 관계 |
| 6 | 비밀정보 | `secrets` | 비밀정보 분석기 task, 탐지마다 규칙·위치·근거 상태·관찰 ID·도구 발견 ID, 모델 입력에서 비밀값을 걸렀는지(`model_input`) |
| 7 | AI 코드 검토 | `code_review` | 지침 팩, 역할별 결과, 호출 수·수락 수·요청 바이트, 모델에 노출한 파일 수, 해석 한계, 모델 후보 발견 ID, slice가 계획된 실행이면 [모듈별 검토 장부](#모듈별-검토-장부)(`ledger`), 분류 slot이 계획된 실행이면 [도구 진단 분류](#도구-진단-분류)(`diagnostic_triage`, builder 22부터), 단서 후속 조사가 계획된 실행이면 [단서 후속 조사](#단서-후속-조사)(`lead_followups`, builder 26부터), 직접 읽은 호출이 있으면 [모델 직접 읽기](#모델-직접-읽기)(`exploration`, builder 27부터) |
| 8 | 분석 공백 | `gaps` | 분석하지 못했거나 일부만 분석한 범위(`section`, `code`, 선택 `subject`·`detail`). 비어 있으면 생략한다. |

모듈 한도 공백의 `subject`는 검사기 또는 생태계 이름과 모듈 경로이고 `detail`은 공개 스키마가 허용하는 단일 코드 또는 null이다. 한 작업이 여러 모듈을 생략해도 각 경로가 남으며, 작업 키에 쓰인 하이픈이나 점은 사유 코드의 형식에 영향을 주지 않는다. 생성 결과는 공개 스키마와 대조한다([TC-354](TESTING.md)).

"이전 실행과 비교"는 저장 문서의 절이 아니다. 비교는 요청마다 계산하므로([run 비교](#run-비교)) 웹 화면만 종합 아래에 그 결과를 따로 보여주고, 내보내기에는 넣지 않는다.

정적 분석 화면과 HTML·Markdown은 알려진 분석기·규칙에 한 문장 설명을 붙인다. 같은 분석기·규칙의 위치는 한 행에서 읽으며, 확인한 위치와 원시 진단을 상세 근거에서 볼 수 있다. 사용자가 정의한 의존 규칙은 규칙 이름과 해당 분석 방식으로 설명한다. 코드 미포함 내보내기에도 규칙 설명과 분석기 출처가 표시된다.

- 정적 진단의 `related_locations`에는 도구가 보고한 관련 위치와 메모가 붙는다.
  - 가정과 분기 위치를 주 진단에서 읽으며 진단 수는 한 건이다.
  - 관련 위치를 싣는 분석기는 cppcheck, clang-tidy, GCC 분석기, Opengrep이다.
- Opengrep의 관련 위치(`kind=tool_flow_step`)는 요청 입력이 들어온 곳부터 위험한 호출까지 도구가 보고한 데이터 흐름 단계를 순서대로 담고, 문구는 단계 번호와 종류만 적은 고정 문장이다([Opengrep 패턴·taint 팩](ANALYZERS.md#opengrep-패턴taint-팩)).
- Opengrep 진단의 제목은 규칙 설명의 첫 문장(CWE 포함)이다.
- 규칙별 진단 묶음에는 설명의 앞 100자가 나온다.
- Opengrep 진단으로 만든 결함 후보는 설명의 앞 두 문장(위험과 그 이유)을 영향으로, 나머지(고치는 방법)를 개선 방향으로 싣는다.
  - 두 문장 모두 고정 문구라 코드 없는 보고서에도 남는다.
  - 검토가 근거 있음으로 판정한 후보의 조치 카드에 이 영향과 개선 방향이 나온다.
- 구조·중복 절의 `go_package_dependencies`에는 확인된 패키지·테스트 소비자와 의존 관계, 운영 코드의 순환을 뒷받침하는 import 줄이 있다.
  - 적용 패키지와 사용한 빌드 구성을 함께 읽는다. [Go 패키지 관계](ANALYZERS.md#go-내부-패키지-의존-관계)

- **분할.** 모든 관찰은 정적 분석·지표·비밀정보 중 정확히 한 절에 한 번 들어간다.
  - 진단은 정적 분석 행
  - 지표 관찰은 지표 묶음
  - 비밀정보 분석기의 관찰은 탐지 목록
- 모든 발견은 정적 분석(도구 발견)과 코드 분석(모델 후보) 중 정확히 한 곳에 들어간다.
  - 비밀정보 탐지의 도구 발견은 정적 분석 쪽에 두고 탐지는 그 발견을 `finding_id`로 가리킨다.
- 두 절의 발견 집계를 같은 함수(`ComputeSummary`)로 계산해 더하면 `summary`와 같아야 한다.
- 정적 분석 행의 규칙별 수 합은 그 행의 관찰 수와 같다.
- 지표 묶음의 최댓값·임계값은 관찰에서 다시 계산한 값과 같아야 한다.
- 종합 블록은 다른 절에서 순수 함수로 다시 계산한 값과 같아야 한다.
- 분할과 규칙별 수 합은 생성할 때와 읽을 때 모두 확인한다.
- 다시 계산한 값과의 비교는 생성 검증 `ValidateBuilt`만 한다. 두 절의 집계 합, 지표 묶음, 종합 블록이 여기에 든다([생성할 때와 읽을 때의 검증](#생성할-때와-읽을-때의-검증)).

**분석기 목적.** 관찰이 어느 절에 들어갈지는 분석기 envelope의 `analyzer.purpose`로 정한다. 값은 `metrics`, `secrets`이고 없으면 진단이다([분석기](ANALYZERS.md#분석기-목적)). 생태계도 수락한 envelope의 `analyzer.ecosystem`에서 읽는다. go vet 문서는 `go`다. 수락한 결과가 없는 task 행은 생태계를 모르므로 생태계 없는 묶음에 둔다.

**단계 상태.** 절의 `stage`는 진행 화면과 같은 분류기 `progress.TaskStage`로 task 행의 단계 열에서 계산한다.

- 값은 진행 단계 상태와 같다: `plan_pending`, `no_tasks`, `waiting`, `running`, `succeeded`, `skipped`, `failed`, `cancelled`, `partial`.
- 단계별 상태 수 `counts`, 사유 코드 `reasons`, task 수, 성공 수를 함께 싣는다.
- 단계 열이 없는 task가 하나라도 있으면 `not_recorded`("세부 단계 미기록")다.
- 지표·비밀정보 절은 정적 분석 단계 중 그 목적의 task만 센다.
- 미실행·미지원·실패 task는 "실행하지 않음"이나 해당 상태로 보이고 0건으로 읽히지 않는다.

**모델 해석.** 환경·문서·AI 코드 검토 절의 모델 문장은 단계 연결 검사를 통과해 수락된 역할 기록에서 한 번씩만 가져온다. 역할이 수행되지 않았으면(`model.state: not_performed`와 사유 코드) 모델 문장은 하나도 없다. 문장은 그 절의 JSON 근거 목록에 있는 근거 ID만 인용할 수 있다. 환경과 문서 절은 각 항목에서 파일과 줄 범위를 보여 주고, 근거 ID와 blob SHA-256은 JSON에 보존한다. 화면과 내보내기는 모델 해석을 플랫폼 판정과 구분한다. 모델 해석은 상태·수·판정의 원천이 아니다.

**고정 문구.** 절의 제목·상태·수 이름·먼저 볼 항목 문장은 구조화 값에서 만든 템플릿이다. Go 렌더러는 [`messages_ko.go`](../internal/report/messages_ko.go), 웹은 [`report-ko.ts`](../web/src/locales/report-ko.ts)에 있으며 모르는 코드는 원문 그대로 보인다. 사유·한계·단위 코드의 문구는 두 곳에 두지 않고 [코드 문구 목록](../internal/report/reportui/code_labels_ko.json) 하나에 있다([한계 코드](#한계-코드)).

**코드 미포함.** projection은 모델 문장을 모두 생략 문구로 바꾸고, 모듈 요구의 제약 문자열은 버전 제약 형식일 때만 남긴다. 경로·줄 번호·코드·수·blob hash는 남는다. 비밀정보 탐지는 처음부터 값과 그 일부·hash를 싣지 않는다.

예시는 [`examples/report.json`](../examples/report.json)과 [`examples/report.md`](../examples/report.md)이다. `fixtures/modules/input`을 대상으로 이전 방식의 분석이 만든 합성 예시(`demo: true`)다. 저장된 보고서가 그대로 열리고 같은 내용으로 내보내지는지 이 예시로 시험한다([TC-1806](TESTING.md)).

### 분석 결과

`stages` 실행의 보고서는 `analysis`로 시작한다. 열세 단계의 기록([분석 단계 실행](EXECUTION.md#분석-단계-실행))을 모아 플랫폼이 만들고, 모양은 [`report.schema.json`](../schemas/report.schema.json)의 `analysis`, 채운 예시는 [`report-stages.json`](../examples/report-stages.json)이다.

| 필드 | 담는 것 |
|---|---|
| `overview` | 종합 단계가 쓴 개요 |
| `results` | 결과 항목 여섯: `error`, `vulnerability`, `implementation`, `doc_gap`, `improvement`, `not_done`. 늘 이 순서로 보인다. |
| `priorities` | 먼저 볼 문제와 그 까닭, 볼 순서대로 |
| `stages` | 열세 단계의 상태, 까닭, 푸는 법, 상태를 정한 규칙, 한 일의 수, 다른 자리에 없는 기록(`records`) |
| `checklist` | 점검 항목마다 구현 수준과 테스트·코드 검토·앱 확인의 결과, 이어진 문제 |
| `promises` | 문서의 약속마다 대조한 결과와 구현한 위치, 이어진 문제 |
| `recipes` | 부품마다 확인한 설치·빌드·테스트·시작·중지 방법과 성공한 명령 |
| `commands` | 실행한 명령, 앱, 브라우저 동작, 부하. 저장한 출력과 화면은 산출물 ID로 가리킨다. |

- **수.** 모든 수는 플랫폼이 기록에서 센다. 글(`text`, `overview`, `reason`)은 모델이 쓰고 수의 원천이 되지 않는다.
- **빈 항목.** 문제가 없는 결과 항목에도 무엇을 얼마나 보았는지(`looked_at`)가 있다. 보지 못한 단계는 `done`이 0이다. 정적 분석 단계의 `total`은 그 단계에 넘길 도구 결과의 수다. 도구가 찾은 것이 없으면 `total`이 0이고, 모델이 없어 읽지 못했으면 `total`은 있고 `done`이 0이다.
- **못 한 것.** `not_done.parts`는 끝내지 못한 단계(`stage`), 빌드와 실행을 막은 것(`blocker`), 해 보지 못한 확인(`check`)이다. 해당 없는 단계는 `not_applicable`에 따로 둔다. 기록이 없는 단계는 `recorded: false`이고 상태는 `not_done`이다.
- **구현 수준.** 테스트나 앱 확인에서 실패한 것이 있으면 `broken`, 실패 없이 된 것이 있으면 `works`, 해 본 것이 없으면 `unchecked`다. 부하 테스트에서 함께 바꾼 값이 틀어졌거나(`concurrent_checks`의 `broken`) 다시 띄운 뒤 저장한 것이 사라졌으면(`restart_checks`의 `data_lost`) 그 기록의 `checklist_id`가 가리키는 항목도 `broken`이다. 기록에 `checklist_id`가 없으면 그 기록의 문제(`problem_ids`)가 가리키는 항목으로 본다. 부하 테스트에서 값이 맞았다는 기록만으로는 `works`가 되지 않는다. 드러낸 문제가 모두 틀림으로 끝난 실패는 세지 않는다.
- **코드 미포함.** 글은 생략 문구가 되고 `stages[].records`는 빠진다. 상태, 수, 경로, 줄, ID는 남는다.

**문제.** 단계가 적은 문제는 `findings`에 한 건씩 들어가고 ID는 `problem_<문제 id>`다. `finding.problem`에는 적은 단계, 결과 항목, 재확인 판정과 이유, 어긴 약속, 사용자가 겪는 일, 이어진 점검 항목과 명령이 있다.

| 재확인 판정 | `validation` | 자리 |
|---|---|---|
| `reproduced` | `reproduced` | `finding_ids`, 심각도 순 |
| `confirmed_by_code` | `supported` | `finding_ids`, 심각도 순 |
| `unconfirmed`, 판정 없음 | `inconclusive` | `finding_ids`의 끝, 확인된 문제 아래 |
| `wrong` | `refuted` | `wrong_finding_ids`, 참고(`recheck_refuted`) |
| 보강할 부분(재확인하지 않는다) | `unreviewed` | `improvement.finding_ids` |

- 어긴 약속도 사용자가 겪는 일도 비어 있는 문제는 `improvement`로 옮기고, 옮기기 전 항목을 `recorded_item`에 남긴다.
- 재확인이 바꾼 심각도는 발견에 적용하고 처음 값을 `recorded_severity`에 남긴다.
- 사람의 판정으로 숨긴 문제는 `hidden_finding_ids`로 옮기고 수에서 뺀다.
- 코드 위치가 없는 문제는 `locations`가 비고, 근거가 된 명령이 `problem.commands`에 있다. 앱 실행·QA와 부하 테스트에서 찾은 것에는 `checklist_id`도 있다. 식별은 [발견 식별 fp2](#발견-식별-fp2)를 따른다.

**정적 분석의 판단.** 도구 결과마다 단계의 판단이 `observations[].judgement`에 붙는다(`verdict`: `fix`·`skip`, `reason`, 이어진 문제 `finding_id`). 기본 목록에 미치는 영향은 [기본 목록과 참고](#기본-목록과-참고)에 있다.

**저장한 파일.** `commands[].output`과 `screen`의 `artifact_id`로 명령의 출력과 화면을 [분석 파일 경로](API.md#get-runsidanalysis-filesartifact_id)에서 읽는다. 저장하지 못한 것에는 `artifact_id` 대신 이유 `not_saved`가 있다.

**다른 필드.** `stages` 실행의 보고서에서 다음 필드는 단계의 기록을 따른다.

| 필드 | 규칙 |
|---|---|
| `coverage.ai_review` | 해당하는 단계가 모두 `done`이면 `performed`, 일부만 했으면 `partial`, 한 단계도 하지 못했으면 `not_performed`다. 그래서 끝내지 못한 단계가 있는 보고서는 `partial`이다. |
| `code_review.finding_ids` | 단계가 적은 문제의 발견. `required_tasks`는 비어 있다. |
| `coverage.llm_exposed_files` | null이다. 모델이 도구로 직접 읽은 파일은 세지 않는다. |
| `summary.pending_candidates` | 확인하지 못한 문제를 센다. 보강할 부분과, 단계가 판단해 문제로 옮기거나 고치지 않아도 된다고 한 도구 결과는 세지 않는다. |
| `summary.priorities` | 확인된 문제와 기본 목록의 도구 결과에서 고른다. 문제가 대신하는 도구 결과는 따로 넣지 않는다. |
| `gaps` | 모델 역할, 문서 찾기, 플랫폼의 테스트 실행에 관한 공백은 싣지 않는다. 그 일은 단계가 답한다. |
| `secrets.model_input` | `masked_in_records`. 비밀정보 검사가 찾은 값은 단계의 글과 명령 출력에서 가려진다. |

### 이전 방식의 모델 검토

열세 단계 이전의 분석은 역할마다 모델에 따로 물었다(`review.*` 작업). 그 보고서에는 아래 일곱 절의 필드가 있다. [모듈별 검토 장부](#모듈별-검토-장부) · [도구 진단 분류](#도구-진단-분류) · [단서 후속 조사](#단서-후속-조사) · [모델 직접 읽기](#모델-직접-읽기) · [직접 검토](#직접-검토) · [정적 분석 결과 다시 확인](#정적-분석-결과-다시-확인) · [조사 분리와 보충 후보](#조사-분리와-보충-후보)

- 이 절들은 저장된 필드의 뜻과, 그 보고서를 읽을 때의 검증을 적는다. 생성기 번호는 그 필드를 쓰기 시작한 판이다. 지금의 분석은 이 필드를 만들지 않는다. 정적 분석 단계의 판단은 `observations[].judgement`에 있다([분석 결과](#분석-결과)).
- 저장된 보고서는 그때의 내용 그대로 열리고 내보내지고 검증된다. 다시 만들지 않는다. 그 검토가 어떻게 동작했는지는 [v0.2.11의 모델 검토 문서](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/REVIEW.md)에 있다.
- 업그레이드할 때 이전 노드가 하고 있던 이전 방식의 실행은 도구 결과로 보고서를 만든다. 그 검토의 기록은 읽지 않는다. 한계 `review_records_not_read`가 남고, AI 검토 상태는 `not_performed`, 비밀정보 절의 `model_input`은 `records_not_read`다([A241](DECISIONS.md)).

### 모듈별 검토 장부

builder 6부터 보고서는 검토할 파일을 모듈 묶음(slice)으로 나눈 산출물을 읽는다. slice 기록(review 기록 0.3)은 자기 slice task에 붙은 것만 받고, 검토 범위 산출물(`application/vnd.codeye.review-scope+json` 0.1~0.3)은 `review.scope`에 붙은 것만 받는다. 둘 다 attempt·snapshot manifest와 대조한다. 범위 산출물 0.3에서는 overview와 slice의 실제 발췌 줄도 대조한다. slice verify는 자기 slice investigate의 후보만 이어받는다.

- **발견.** slice 후보는 `review_sNNN_<후보 ID>`(예: `review_s002_investigate_1`)로 코드 분석 절의 발견 분할에 들어간다. 판정은 같은 slice의 verify 기록에서만 온다. 계획되지 않은 slice 키의 발견은 검증에서 거부한다.
- **호출과 노출.** `review_calls[]`는 검토 호출과 해당 작업 키를 최대 2,013개까지 싣는다. `llm_exposed_files`는 모델에 보낸 서로 다른 경로 수이며 후속 조사와 최종 문서 대조의 요청도 포함한다. `ai_review`는 필수 작업 상태를 집계한다.
- **역할과 장부.** 코드 분석 절의 `roles`는 전체 역할과 계획된 선택 작업 `review.contract`를 싣는다. `review.scope`와 slice task는 장부에 있다. 최종 문서 대조가 실제로 보낸 호출과 요청 바이트는 장부의 전체 사용량에 포함된다. 모듈 행은 전체 검토와 slice에 계획된 발췌 범위의 검토를 센다.

`code_review.ledger`는 `review.scope`가 계획된 실행에 있다. 줄 범위를 기록하는 worker는 작은 프로젝트에서도 대상 소스가 있으면 이 작업을 계획한다.

| 필드 | 뜻 |
|---|---|
| `scope` | `review.scope` task와 결과. 범위 산출물을 받았으면 `accepted`, 아니면 작업 상태·사유(예: `skipped` / `model_source_not_approved`) |
| `max_calls`, `max_request_bytes` | 범위 산출물이 기록한 attempt 호출 상한과 요청 크기 상한. 산출물이 없으면 `null` |
| `extended_coverage` | 확장 코드 검토를 요청했고 줄 장부가 있는 경우 `true`. 일반 모드에서는 생략 |
| `calls_used` | slice 앞 호출 수(범위 산출물의 `calls_before_slices`, attempt 호출 기록에서 셈. 기록 없이 실패한 전체 역할 호출도 들어간다)와 slice 기록의 호출 합. 범위 산출물이 없으면 전체 역할 기록에서 센다. 호출했을 수 있는 검토 task에 쓸 수 있는 기록이 없으면 `null` |
| `request_bytes_sent` | 모든 검토 기록의 요청 크기 합(프롬프트 바이트). 같은 조건에서 `null`이며, 값이 있으면 `code_review.request_bytes`와 같다 |
| `status` | `complete`(줄 장부의 모든 대상 파일의 전체 원문 줄을 수락된 조사 응답에서 다룸. 이전 장부는 파일을 보냈고 확인 역할이 끝난 경우), `overview_only`(성공한 slice investigate가 없다), 그 밖은 `partial` |
| `modules[]` | 범위 산출물의 모듈마다 한 행(모듈 ID 순) |

- 모듈 행은 `module_id`, `discovered`(모듈 탐색이 같은 ID를 찾았는지), `files_eligible`과 그 파일을 한 번씩 나눈 수를 싣는다.
  - `files_sent_to_model`
  - `files_withheld`(비밀값 탐지, 또는 비밀정보 분석기가 읽었다고 보이지 않음)
  - `files_unreadable`
  - `files_budget_exhausted`(호출 상한으로 거절된 slot의 주요 파일)
  - `files_not_planned`(slot이 남지 않은 주요 파일)
  - `files_secondary_not_reached`(builder 8부터: 거절됐거나 slot이 남지 않은 부차 파일)
  - `files_not_sent`(그 밖: overview가 보내지 못했거나 slot이 실패·생략됨)
- 일곱 수의 합은 `files_eligible`이다.
- builder 8부터 schema 0.2 범위 산출물은 다음 수도 싣고 0인 수는 생략한다.
  - `class`: `primary`·`secondary`. 모든 행에 함께 있다.
  - `files_secondary`: 부차 경로·생성 파일 수
  - `files_secondary_sent`: 그중 보낸 파일
- 부차 모듈의 대상 파일은 모두 부차다.
- 장부의 `primary_slots_budget_exhausted`는 호출 상한으로 거절된 주요 파일 slot 수다(보통 slot마다 호출 2회).
- 주요 파일의 `files_budget_exhausted`가 있으면 반드시 있고, 분류가 없는 장부에는 없다.
- 파일은 수락된 검토 기록 하나라도 그 파일의 발췌를 보냈으면 보낸 것으로 센다.
- verify가 반대 근거로 보낸 시험 파일 발췌도 들어가므로, 상한으로 거절된 slice의 파일도 보낸 쪽에 들 수 있다.
- `bytes_sent`는 실제 요청의 발췌가 아니라 보낸 파일의 범위 산출물 계획 바이트(첫 50줄, 파일당 2,400바이트 이하)의 합이다.
- `files_truncated`는 발췌가 파일 끝까지 닿지 않은 보낸 파일이다.
- `files_with_completed_review`는 보낸 파일 중 검증 역할 기록까지 수락된 파일(overview 파일은 전체 verify, slice 파일은 그 slice의 verify)이다.
- `slices[]`는 그 모듈 파일을 가진 slice task마다 `task_key`·`status`·`reason`이며 task 행과 같아야 한다.
- 분류가 있는 장부의 표(세 형식과 웹)는 모듈 뒤에 분류 열, 미계획 뒤에 "테스트·예제 코드·예산 밖"(`files_secondary_not_reached`) 열을 더해 행의 합이 대상 수와 맞게 보인다.
- 분류가 없는 장부의 표는 그대로다.

**파일과 줄.** builder 16부터 범위 산출물 0.3은 `files[]`를 싣는다.

- `total_lines`는 스냅샷 원문 줄 수다. 읽을 수 없거나 보류된 파일은 대신 `reason`을 싣는다.
- 보류 이유는 비밀값 탐지면 `secret_file_withheld`, 비밀정보 분석기가 읽었다고 보이지 않으면 `source_file_not_secret_scanned`다([A117](DECISIONS.md)).
- `sent_lines`는 기록된 조사 요청에 들어간 줄의 합집합, `reviewed_lines`는 응답이 수락된 조사에 들어간 줄의 합집합이다.
- `remaining[]`은 수락 범위 밖의 줄과 이유를 원래 줄 번호로 기록한다.
- `investigation`은 응답 수락, 수락되지 않은 요청, 요청 여부 미확인, 미요청을 구분한다.

모듈 행의 `files_requested`와 `files_accepted`는 각각 요청과 수락에 코드 발췌가 하나 이상 있는 파일을 센다. `files_sent_to_model`은 이 장부에서 `files_requested`와 같다. `bytes_sent`는 범위 산출물에서 크기를 대조할 수 있는 발췌의 합이다. `files_with_completed_review`는 수락된 조사 파일 중 실제 검증 결과에서 후보의 긍정·반대 근거가 된 파일을 센다. 후보가 없어 확인 역할이 모델 호출 없이 끝났다면 0이다. 모든 줄이 수락 범위에 들어갔더라도 줄마다의 해석이나 결함 유무는 측정할 수 없다.

- **종합과 공백.** 장부에 모듈 행이 있으면 종합의 코드 분석 줄에 `files_sent_to_model`과 `files_not_sent_to_model`(대상 파일 − 보낸 파일)이 더해지고, 보내지 못한 파일이 있으면 먼저 볼 항목 `review_scope_not_sent`가 생긴다.
- builder 8부터 부차 파일이 있으면 `primary_modules`·`primary_files`·`primary_files_sent_to_model`·`secondary_files`·`secondary_files_not_reached`가 더해지고, 먼저 볼 항목은 보내지 못한 주요 파일만 세는 `review_primary_not_sent`다.
- 분석 공백에는 모듈마다 `review_scope_budget_exhausted`·`review_scope_not_planned`·`review_scope_secondary_not_reached`·`review_scope_withheld`·`review_scope_unreadable`·`review_scope_not_sent`(대상 모듈 ID), 범위 산출물을 받지 못했으면 `review_scope_<결과>`(`review.scope`, 사유)가 들어간다.

**검증.** 장부는 builder 6 이상이고 `review.scope` task가 있을 때만 있어야 하며, 있으면 반드시 있어야 한다. 분류는 builder 8 이상에서 모든 행에 함께 있거나 함께 없고, 부차 수는 대상·보낸 파일을 넘지 않는다. 저장 시와 조회 시에 다음을 확인한다.

- 모듈 행의 합
- 잘림·검증 완료 수가 보낸 파일 이하일 것
- 상한 초과 파일이 있으면 그런 slice가 있을 것
- 상태가 행과 task 행에서 다시 계산한 값과 같을 것
- `calls_used`가 `review_calls` 수 이상일 것
- 호출의 `task_key`가 같은 역할의 계획된 task일 것

장부는 모듈 ID·task 키·코드·수만 담으므로 코드 미포함 projection에서도 그대로다. 세 형식과 웹 화면은 장부의 같은 수를 보인다.

- **비밀값 선별 상태.** builder 6부터 비밀정보 절의 `model_input`에 `screened`(완료된 탐지로 걸렀고 뺀 파일 없음)가 있다.
- builder 5는 이 경우를 `not_screened`로 읽었다.
- 비밀값 작업이 실행됐지만 결과를 쓸 수 없어(실패·부분 결과) 미선별로 검토한 실행도 `not_screened`다.
  - 그 결과가 보고한 파일을 뺐어도(`secret_files_withheld`) `withheld`보다 `not_screened`가 앞선다.
  - 나머지 입력은 거르지 않았기 때문이다.
- Markdown과 웹은 이때 쓸 수 없던 작업과 상태·사유를 적는다(예시 `internal/report/testdata/report-screen-unusable.json`).
- 이전 worker가 검토를 건너뛴 실행(`secret_screen_failed`)은 그대로 `screen_failed`로 읽는다.
- 비밀값 분석기가 읽었다고 보이지 않은 파일을 뺀 기록(`files_not_secret_scanned_withheld`, [A117](DECISIONS.md))도 `withheld`로 읽는다.
- 그 한계가 없던 기록은 읽는 법이 같으므로 생성기 판은 그대로다.

- 예시는 [`examples/report-slices.json`](../examples/report-slices.json)과 [`examples/report-slices.md`](../examples/report-slices.md)이다.
- `fixtures/modules/slices/input`을 호출 상한 15로 실행해(작업마다 대본 응답 1회, 모델 호출 없음) 계획한 slot 9개 중 `review.scope`가 6개를 채우고, 그중 3개가 승인되고 3개가 `budget_exhausted`로, 빈 slot 3개가 `no_review_scope`로 끝난 합성 예시다.
- 이전 생성기가 쓴 같은 예시는 `internal/report/testdata/builder23`·`builder28`~`builder32`에 남아 계속 읽히는지 시험한다.
- 이 예시와 [`examples/report.md`](../examples/report.md)의 Markdown은 요약 보기다.

### 도구 진단 분류

builder 22부터 분류 slot(`review.triage.tNNN`·`review.verify.tNNN`)이 계획된 보고서의 코드 분석 절은 `diagnostic_triage`를 싣는다. 이전 리비전에는 없고 화면은 이전처럼 분석기·규칙별 도구 진단만 보인다. [검증](../internal/report/review_triage.go)

| 필드 | 내용 |
|---|---|
| `tasks` | 분류·검증 task마다 상태와 결과(`accepted`·`skipped`·`not_succeeded` 등). task 행과 같아야 한다 |
| `diagnostics` | 보고서의 대상 진단 수: 정적 분석 절의 진단 분석기 행(지표·비밀정보 제외)의 관찰 중 억제되지 않은 것 |
| `triaged` | 그중 수락되고 계보 검사를 통과한 분류 기록의 분류된 묶음에 든 진단 수 |
| `interpreted` | 분류되지 않았고 해석 역할 후보의 발견이 다룬 진단 수 |
| `groups[]` | 분류된 묶음: `task_key`, `group_id`, `classification`(`problem`·`harmless`·`unclear`), `bucket`, `observation_ids`, `cross_tool`, 모델의 `reason`(무해·판단 불가), 인용한 코드 위치 `locations`, 문제 묶음의 발견 `finding_id` |
| `limitations` | 수락된 분류 기록의 공개 한계 코드(예: `diagnostics_outside_triage_slots`, `diagnostic_groups_not_triaged`) |

- 수는 모두 보고서 자신의 관찰·발견과 수락된 기록의 구조화 필드에서 센다. 모델이 쓴 숫자는 쓰지 않는다. `diagnostics - triaged - interpreted`는 분류하지 않은 진단이며 깨끗하다는 뜻이 아니다. slot이 모두 생략·상한·실패·계보 거부여도 이 차이로 남는다.
- `bucket`은 분류와 발견에서 정한다. `harmless`는 무해, 검증이 `refuted`로 판정한 문제는 `refuted`, 그 밖의 문제와 `unclear`는 `attention`이다. 검증은 이 규칙을 다시 계산해 대조한다.
- 문제 묶음은 코드 분석 절의 발견 `review_tNNN_triage_N`이 되고 그 slot 검증의 판정을 싣는다. 도구 발견은 바뀌지 않으며 묶음의 관찰마다 도구 발견이 그대로 남는다. 두 도구가 함께 든 묶음 `cross_tool`도 도구 발견은 도구마다 남는다(TC-102).
- 코드 미포함 내보내기는 `reason`을 생략 문구로 바꾸고 위치·수·코드는 남긴다.
- 종합의 코드 분석 수에 다음이 더해진다.
  - `diagnostics`: 분류 대상 도구 진단
  - `diagnostics_triaged`: 그중 모델이 답한 진단, 판단 보류 포함
  - `diagnostics_not_shipped`: builder 23부터, 시험·예제 등 배포 코드가 아닌 경로의 진단이 있을 때 그중 그 경로의 진단
- 도구 진단 접힘의 제목은 `problem`·`harmless`로 판정한 진단과 `unclear`로 판단을 보류한 진단을 따로 센다.
- builder 24부터 AI 코드 검토 절과 종합은 `candidates_not_shipped`를 싣는다. 인용한 코드·시험 근거가 모두 배포 코드가 아닌 경로에 있어 검증에 보내지 않은 조사 후보의 수다. 종합의 이름은 "시험·예제 등 배포 코드가 아닌 경로만 인용해 검증하지 않은 모델 후보"다.
  - 보고서는 이 결정을 후보의 기록된 근거에서 다시 정한다. 검증이 실패했거나 없어도 같다.
  - 검토 범위에 배포 코드가 없으면 아무 후보도 가리지 않고 코드 분석 절의 `subject`가 `non_shipped`다. 예제만 있는 저장소, 시험만 바꾼 PR이 그렇다.
  - 표지가 근거와 맞지 않는 보고서는 거부한다.
  - 그 후보는 지워지지 않는다.
  - 검증 상태 `unreviewed`와 한계 `candidate_not_shipped`를 가진 발견으로 남는다.
  - 웹·Markdown·HTML의 "예제·시험 입력 등에서 발견한 항목" 접힘에 제목·위치와 고정 문구로 나온다. 문구는 "검증하지 않음: 배포 코드가 아닌 경로의 줄만 인용한 조사 후보라 검증 요청에 보내지 않았다"다. 접힘의 요약에 그 수가 붙는다.
  - 조치 항목과 미확정 후보(요약의 `pending_candidates`)로 세지 않고 우선순위에 오르지 않는다. 그래서 `quality_verdict`와 `status`를 바꾸지 않는다. 판정은 후보를 낸 AI 코드 검토가 없는 실행과 같다.
  - PR 댓글의 짧은 목록에는 오르지 않는다.
  - 코드 미포함 내보내기는 제목 대신 위치와 같은 고정 문구를 남긴다.
  - `candidates_not_shipped`는 이 발견의 수와 같아야 한다(검증이 확인한다).
- builder 25부터 해석 가설 `review_interpret_N` 가운데 가설의 관찰이 모두 시험·예제·벤치마크·생성물·외부 코드 경로에 있고, 가설이 인용한 코드·시험 근거도 모두 그런 경로에 있는 것은 발견에 한계 `hypothesis_not_shipped`를 갖는다([A65](DECISIONS.md)).
  - 이 가설은 검증을 그대로 거친다. 검증 상태는 모델 검증의 결과이고 바뀌지 않는다: `supported`·`inconclusive`·`refuted`, 실패하면 `unreviewed`.
  - 조치 항목 카드, 요약의 `actionable_findings`·`pending_candidates`·`priorities`와 그에 따른 `quality_verdict`, PR 댓글의 짧은 목록에는 들지 않는다. 웹·Markdown·HTML의 "예제·시험 입력 등에서 발견한 항목" 접힘에 검증 상태와 함께 실린다.
  - 접힘의 요약에는 그 수가, 행에는 고정 문구("조치 항목 아님: …")가 붙는다.
  - 반증된(`refuted`) 가설은 기존 반증 목록에 있고 `hypotheses_not_shipped`에 세지 않는다.
  - 보고서는 이 결정을 가설의 관찰 위치와 가설 자신의 인용(첫 주장의 근거)에서 다시 정한다.
  - 검증이 더한 근거나 호출자 확장은 결정을 바꾸지 않고, 검증이 성공·불완전·실패·부재 어느 경우든 같다.
  - 검토 범위에 배포 코드가 없으면(`subject: non_shipped`) 아무 가설도 가리지 않는다.
  - 표지가 근거와 맞지 않거나 수가 다르거나 builder 25 이전 보고서에 있으면 거부한다.
  - 코드 분석 절의 `hypotheses_not_shipped`와 종합의 같은 이름의 수("시험·예제 등 배포 코드가 아닌 경로의 도구 진단에 대한 모델 해석 가설")가 그 수다.
  - 조사 후보의 `candidate_not_shipped`와 달리 검증은 하고 결과를 숨기지 않는다.
  - 가설 자신의 관찰과 인용이 모두 그런 경로에 있으면 검증의 지지 근거가 배포 코드여도 조치 항목에서 빠진다. 그 발견은 예제·시험 경로 목록에 검증 결과와 함께 계속 보인다.
  - 시험 코드의 진단이 배포 코드의 결함을 가리키면 그 배포 코드를 인용하는 발견으로 드러난다고 본다. 조사 후보나 분류 문제 후보가 그 발견이다. 조사 후보의 결정과 같은 기준이다.
  - 웹 화면은 이 한계와 `candidate_not_shipped`를 그대로 읽고 같은 경로를 다시 추측하지 않는다. 프로젝트 첫 화면, 조치 목록, 요약, 코드 분석 절이 그렇다.
  - 이 한계가 없는 이전 리비전만 화면의 경로 규칙을 쓴다.
  - builder 25 이전·24 이전 리비전에서 이 문자열은 모델 문장일 뿐이어서 검증도 처리도 하지 않는다. Go 판독기와 웹 파서가 같은 규칙으로 그 문자열을 뺀다.
- builder 23부터 도구 진단 접힘과 그 분류 결과별 구간은 배포 코드가 아닌 경로의 진단이 하나라도 있으면 "경로별: 시험·예제 등 배포 코드가 아닌 경로 N건, 배포 코드 M건" 한 줄을 보인다.
  - 구간은 확인이 필요한 진단, 반증된 진단, 무해하다고 판단한 진단, 분류하지 않은 진단이다.
  - 수는 관찰의 `path_class`에서 센다. `path_class`는 배포 코드가 아닌 경로의 종류이고, 위치가 있고 배포 코드가 아닐 때만 있다.
  - 분류하지 않은 진단 구간에도 같은 줄이 있어 호출 상한에 밀린 진단이 어느 경로의 것인지 보인다. 웹·Markdown·HTML이 같은 값을 읽고 builder 22 이전 리비전에는 이 줄이 없다.

### 단서 후속 조사

builder 26부터 단서 후속 조사가 계획된 보고서의 코드 분석 절은 `lead_followups`를 싣는다. 작업은 `review.leads`·`review.leads.sNNN`이다. 이전 리비전에는 없다. 단서를 받은 조사 기록과 후속 조사 기록(review 기록 0.9)은 자기 task에 붙은 것만 받는다. 후속 조사 기록은 같은 조사 기록의 후보·단서와 `record.LeadFollowupMatches`로 대조한다. [검증](../internal/report/review_leads.go)

| 필드 | 내용 |
|---|---|
| `leads_asked`, `leads_resolved` | 수락된 조사 기록이 남긴 단서와 그중 플랫폼이 스냅샷에서 찾은 단서 |
| `leads_unresolved` | 찾지 못한 단서의 이유별 수(`lead_definition_not_found`·`lead_secret_withheld` 등). `leads_asked = leads_resolved + 합`이다 |
| `tasks_planned`, `tasks_run`, `tasks_accepted` | 계획된 후속 조사 task, 그중 `coverage.review_calls`에 호출이 하나 이상 있는 task, 결과를 받아들인 task |
| `tasks_not_run` | 호출이 없는 task의 이유별 수(이유가 없으면 상태). `leads_not_offered`(요청이 단서를 받지 않음), `no_leads`(받았지만 남기지 않음), `no_leads_resolved`, `leads_not_admitted`(상한), `leads_slot_not_run`(slot 조사가 상한으로 실행되지 않음), `leads_replaced_by_exploration`(조사가 [직접 읽기](#모델-직접-읽기)함), 조사가 실행되지 않은 이유, 호출 전의 실패 이유다. task 행과 같아야 한다 |
| `calls` | `coverage.review_calls` 가운데 후속 조사 task의 호출 수 |
| `new_excerpts`, `new_lines` | 수락된 후속 조사가 새로 보낸 찾은 발췌, 그 줄 가운데 따라간 조사 기록의 발췌에 없던 줄을 파일마다 한 번 센 수(여러 후속 조사가 같은 줄을 보내도 한 번) |
| `dispositions` | 수락된 후속 조사 뒤 후보의 처리별 수(`kept`·`refined`·`contested`·`added`) |

- 수는 모두 기록과 task 행에서 센다. 모델이 쓴 숫자는 쓰지 않는다. 검증(생성할 때와 읽을 때 모두)이 task 행, AI 검토 항목, 호출 목록과 다시 대조하고, 맞지 않거나 builder 26 이전 리비전에 있으면 거부한다.
- 수락된 후속 조사의 최종 후보가 그 조사의 발견이 되고 같은 조사의 검증 판정을 싣는다. 후속 조사가 실행되지 않았거나 실패하면 조사의 후보가 그대로 발견이 된다.
- 고친 후보의 발견은 `lead_refinement`를 가져 무엇이 바뀌었는지 보인다. 후속 조사 task, 고치기 전 조사 후보 ID, 단서, 원래 후보의 제목이 들어 있다. 원래 후보의 글 전체는 후속 조사 기록에 있다.
- 검증은 이 표시가 조사 후보의 발견에만 있고, 그 발견의 slot과 같은 후속 조사 task가 성공했으며, 표시의 수가 `dispositions.refined`와 같은지 본다.
- 코드 미포함 내보내기는 원래 제목을 생략 문구로 바꾼다. 반박한 후보(`contested`)도 발견이고, 검증이 반박을 받아들였으면 다른 반박된 후보처럼 `refuted`로 실린다.
- 장부의 `calls_used`는 slot 후속 조사 기록의 호출을 slice처럼 더하고, 전체 조사의 후속 조사 호출은 `calls_before_slices`에 들어 있다.
- Markdown·HTML의 코드 분석 절과 웹 보고서 패널의 코드 분석 탭에 "단서 후속 조사" 단락이 있고, 찾지 못한 단서와 호출하지 않은 후속 조사는 공유 사유 문구(`code_labels_ko.json`)와 함께 따로 센다. 고친 발견의 카드와 상세는 "단서 후속 조사가 고친 후보" 줄에 원래 후보 ID, 단서, task와 원래 제목을 보인다.

### 모델 직접 읽기

builder 27부터 모델이 도구로 코드를 직접 읽은 호출이 있는 보고서의 코드 분석 절은 `exploration`을 싣는다. 직접 읽은 호출이 없으면 필드가 없고, 이전 리비전에는 없다. [검증](../internal/report/review_exploration.go)

| 필드 | 내용 |
|---|---|
| `run` | 실행 전체의 수. `roles`의 합이고, `lines_read`·`files_read`만 실행 전체에서 한 번씩 센다 |
| `roles[]` | 직접 읽은 역할(`investigate`, `verify` 순)마다 같은 수와 `role` |
| `calls`, `tool_calls` | 직접 읽기 호출 수와 그 도구 호출 수. `coverage.review_calls`의 `turns`가 있는 호출과 그 `tool_calls`의 합과 같다 |
| `reads_requested`, `reads_served`, `reads_refused` | 읽기 요청, 그중 범위를 보낸 읽기, 거절된 읽기 |
| `searches` | 검색 호출 수 |
| `lines_read`, `files_read` | 보낸 읽기의 범위를 파일마다 합쳐 센 줄과 파일(요청으로 읽은 줄) |
| `refusals` | 아무것도 보내지 않은 도구 호출의 거절 코드별 수 |

- `coverage.review_calls`의 직접 읽기 호출은 다음을 싣는다. 직접 읽지 않은 호출에는 없다.
  - `turns`: 응답 단계 수
  - `tool_calls`: 도구 호출 수
  - `tool_calls_sha256`: 기록의 도구 호출 digest
- 수는 모두 검토 기록의 도구 호출에서 센다. 모델이 쓴 숫자는 쓰지 않는다. 검증(생성할 때와 읽을 때 모두)이 호출 목록과 다시 대조하고, 수가 맞지 않거나, 직접 읽기 호출이 있는데 필드가 없거나, builder 27 이전 리비전에 직접 읽기 필드가 있으면 거부한다.
- 요청으로 읽은 줄은 [모듈별 검토 장부](#모듈별-검토-장부)의 보낸 파일·줄과 따로 센다. 장부는 계획된 발췌만 세므로 직접 읽기로만 읽은 파일은 장부에서 보낸 파일이 되지 않는다.
- `llm_exposed_files`(모델에 노출한 파일 수)는 직접 읽기로 읽거나 검색 결과로 줄을 받은 파일도 센다. PR 절의 "모델에 보낸 파일"도 같고, 도구가 보낸 범위와 검색 일치 파일은 작업이 실패·취소·제한시간으로 끝난 기록에서도 센다. 검색 기록은 파일마다 일치 줄 번호(`hit_lines`)를 남겨 어느 줄을 보냈는지 남는다.
- Markdown·HTML의 코드 분석 절과 웹 보고서 패널의 코드 분석 탭은 장부 다음에 "모델 직접 읽기" 단락으로 실행 전체의 수, 역할별 표, 거절 사유별 표를 보인다.
- 직접 읽는 조사의 후속 조사 task는 `tasks_not_run.leads_replaced_by_exploration`으로 센다([단서 후속 조사](#단서-후속-조사)).

### 직접 검토

생성기 40부터 직접 검토 세션이 계획된 실행의 보고서는 세션의 후보를 AI 코드 검토 발견으로 싣는다. 세션은 모델이 도구로 코드를 읽고 문제를 제출한 대화 하나다. 발견에는 다시 확인 결과가 붙는다. 다시 확인은 그 후보만 받은 새 대화 둘이 코드에서 반박을 찾는 일이다. 이전 생성기는 세션 기록을 검증하고 제한 `direct_review_not_shown`만 실었고, 그 리비전은 저장된 그대로 읽히고 그려진다. 발췌 경로 실행의 보고서는 생성기 번호, 그 번호를 담은 입력 digest, 아래 "먼저 확인할 항목"의 규칙 말고는 이전 생성기와 같다([TC-1562](TESTING.md)). [검증](../internal/report/review_direct.go) · [결정 A187](DECISIONS.md)

- **발견.** 받은 세션(`completed`, `time_limit`)의 후보마다 발견 하나다.
  - ID는 `review_` + 후보 ID(`sc_…`)다. 같은 후보를 여러 세션이 냈으면 한 발견에 그 세션들을 `recheck.sessions`로 적는다.
  - 글은 가장 앞 slot의 세션이 제출한 것이다.
  - 제목·주장·이유·범주·심각도는 모델이 제출한 값 그대로이며 측정한 사실이 아니다. 심각도 이유는 "AI가 매긴 심각도입니다."다.
  - 위치는 제출한 줄 범위이고 근거 발췌가 붙는다.
- **다시 확인 결과(`findings[].recheck`).** `outcome`, `runs_done`, `runs_planned`, `refuting_evidence_ids`, `questions`, `sessions`다. `runs_done`은 답으로 끝난 실행이다. `runs_planned`는 slot이 필요로 한 실행이다: 둘, 첫 실행이 반박하면 하나, slot 밖이면 0.

| `outcome` | 뜻 | 검증 상태 | 목록 |
|---|---|---|---|
| `supported` | 두 실행 모두 주장이 선다고 답했다 | `supported`(문제 의심) | 기본 목록, 먼저 확인할 항목 |
| `refuted` | 한 실행이 그 실행이 읽은 코드를 인용해 반박했다 | `refuted` | 참고 `recheck_refuted`(다시 확인: 문제 아님) |
| `inconclusive` | 두 실행 모두 답했지만 함께 서지 않았다 | `inconclusive` | 참고 `recheck_inconclusive`(다시 확인: 판단 보류) |
| `not_rechecked` | slot이 답 없이 끝났다(실패, 취소, 정리 불확실, 쓸 수 없는 기록) | `unreviewed` | 기본 목록(다시 확인 못 함) |
| `not_run` | slot 한도(30) 밖이거나 단계 시간 한도로 시작하지 않았다 | `unreviewed` | 기본 목록(다시 확인 못 함) |

  - 아무것도 지우지 않는다. 시험·예제 코드의 후보는 반박되지 않았으면 다른 결과처럼 `test_or_example_code`다.
  - 생성기 42부터 `not_rechecked`·`not_run`인 발견은 기본 목록에 "다시 확인 못 함"으로 남는다([A198](DECISIONS.md)). 생성기 40·41은 이 발견을 참고 `recheck_not_done`으로 보냈다. 그 리비전은 저장된 그대로 읽고 그린다.
  - 반박된 발견은 반박한 실행의 유효한 인용 줄을 근거로 싣고 화면이 그 줄의 코드를 보인다. 근거 필드는 `counterevidence_ids`, `refuting_evidence_ids`다.
  - 80줄을 넘는 인용은 기록에 발췌가 없어 경로와 줄 범위만 보인다.
  - `questions`는 반박한 실행의 질문이다. 모델 글이고 코드 미포함 내보내기에는 없다. 근거 글 `reason_text`는 싣지 않는다.
  - 기록이 없는 후보는 계획한 slot마다 기록이 있으면 slot 밖(`not_run`)이다. 기록 없이 끝난 slot이 있으면 어느 후보였는지 알 수 없어 `not_rechecked`다. 둘 다 "다시 확인 못 함"으로 보인다. 시간 한도로 시작하지 않은 slot(`budget_exhausted`)은 `not_run`으로 센다.
  - 식별(fp2)은 후보 ID에서 만든다. 제목과 위치가 같으면 실행이 달라도 같은 발견으로 비교한다.
- **수(`code_review`).** 상태와 통계의 유일한 원천이고 읽기 검증이 발견과 다시 대조한다.
  - `review_path`: 실행한 경로와 이유. 필드는 `setting`, `path`, `reason`이다. `auto`가 골랐으면 그 이유다.
    - 생성기 41부터 어느 세션 기록도 남지 않아 설정과 이유를 모르면 `setting`과 `reason`이 없고 계획된 세션 작업이 보여 주는 `path`만 있다.
    - 생성기 40은 이때 `direct`·`review_path_configured`를 적었다.
  - `sessions`: `planned`, `accepted`, `completed`, `time_limit`, `failed`, `cancelled`, `recovery_required`, `not_run`.
    - `planned`는 세션 작업 수이고 여섯 결과의 합이다. `accepted`는 `completed` + `time_limit`이다.
    - 기록 없이 끝난 작업은 작업 상태로 센다. 시작하지 않은 작업(`skipped_policy`, `unsupported`, `budget_exhausted`)은 `not_run`이고 사유는 작업의 사유다. 취소면 `cancelled`, 그 밖은 `failed`다.
  - `recheck`: `candidates`, `planned`, `answered`, `supported`, `refuted`, `inconclusive`, `not_rechecked`, `not_run`, `runs_planned`, `runs_answered`, `runs_failed`.
    - `candidates`는 받은 세션의 서로 다른 후보다. 다섯 결과(`supported`~`not_run`)의 합이 `candidates`다.
    - `planned`는 후보가 있던 slot이고 30 이하다. `no_recheck_candidate`로 건너뛴 slot은 계획이 아니다.
  - 계획한 분석 중 받은 결과로 끝난 비율은 (`sessions.accepted` + `recheck.runs_answered`) / (`sessions.planned` + `recheck.runs_planned`)로 글 없이 계산한다.
  - 기록이 없는 후보는 다시 확인의 slot 순서로 자기 slot을 찾는다. 순서는 심각도 높음·보통·낮음·그 밖, 세션이 낸 순서, ID다. 계획한 slot 밖이거나 slot이 시작 전에 시간 한도로 멈췄으면 `not_run`, slot이 쓸 수 있는 기록 없이 끝났으면 `not_rechecked`다.
  - `session_list`: 세션마다 slot, 종류, 결과·사유, 시간 한도, 시작 영역, 도구 호출·읽기·검색·제출 수, 후보 수, 잘라 뺀 발견 수.
- **분석 공백.** 직접 경로에는 역할 작업이 없으므로 "AI 검토 작업이 계획되지 않음"을 남기지 않는다. 결과를 받지 못한 세션마다 공백 하나다. 코드는 `session_failed`, `session_cancelled`, `session_recovery_required`, `session_not_run`이고 주제는 세션 작업 키다. 모델에 소스를 보내도록 승인되지 않아 AI 검토를 요청하지 않은 실행처럼 AI 검토가 돌지 않았으면 이 공백은 공백 수에 들지 않는다.
- **먼저 확인할 항목.** 생성기 40부터 참고로 간 발견은 문제 의심(`supported`)이어도 조치 항목 수와 먼저 확인할 항목에 들지 않고 결론을 정하지 않는다.
  - 생성기 42부터 기본 목록의 "다시 확인 못 함"은 남은 후보(`pending_candidates`)로 센다. 문제 의심 수, 조치 항목 수, 먼저 확인할 항목에는 들지 않는다.
  - 참고로 간 발견은 `findings[].reference`가 있는 것이다. 조치 항목 수는 `actionable_findings`, 먼저 확인할 항목은 `priorities`다.
  - 시험·예제 코드만 근거로 든 문제 의심이 그렇다.
  - 이전 생성기의 리비전은 그때 규칙대로 센다(`ComputeSummaryAt`).
- **AI 검토 상태.**
  - 계획한 세션이 모두 받아지고 계획한 slot이 모두 답으로 끝나면 `performed`다.
  - 받은 세션이 하나라도 있으면 `partial`(`required_review_incomplete`)이다. 생성기 41부터 정적 분석 행의 slot도 계획한 일이어서 답 없이 끝나면 `partial`이다.
  - 받은 세션이 없으면 `not_performed`(`review_results_not_accepted`)다.
  - slot 밖의 후보는 한계 `recheck_candidates_over_limit`이고 그것만으로 `partial`이 되지 않는다.
  - 모델이 없는 실행은 그대로 `not_requested`다.
  - 보고서 상태와 결론 규칙은 같다. 판단 보류·다시 확인 못 함 후보와 미검토 도구 결과가 남으면 먼저 확인할 항목이 없을 때 결론은 보류다.
- **AI가 읽은 범위(`session_coverage`).** 발췌 경로의 모듈별 검토 장부 대신이다. 이 범위는 보낸 것만 말하고 "이해함"이나 "검토함"을 말하지 않는다. 도구를 쓴 세션의 기록이 없거나 잘렸으면 `complete: false`이고, 읽지 않은 파일을 적지 않고 한계 `session_coverage_incomplete`를 남긴다. 기록이 SHA-256으로 가리킨 세션 도구 기록에서 다음을 싣는다.
  - 파일마다 읽기가 보낸 줄 범위(합침)와 읽은 세션
  - 검색 줄만 보인 파일 수
  - 어느 세션도 읽지 않은 출하 코드 파일. 정렬하고 이름은 200개까지, 수는 전부 싣는다.
- **모델에 노출한 파일(`llm_exposed_files`).** 세션과 다시 확인의 도구 기록에서 읽기가 보낸 파일과 검색 결과에 줄이 나온 파일의 합집합이다. 도구를 쓴 작업의 기록이 온전하지 않으면 모름(null)이다. 다시 확인 작업도 실행마다 도구 기록을 남기고, 정적 분석 행의 다시 확인도 같은 방식으로 센다.
- **다른 절.** 문서 절은 플랫폼의 문서 목록과 문서 대조 세션의 발견, 환경 절은 플랫폼 탐색만, 도구 진단은 AI 분류 없는 도구 결과다. 세션과 다시 확인의 호출은 `coverage.review_calls`에 역할 `session`·`recheck`와 작업 키로 오른다.
- **화면과 내보내기.** 웹 화면, HTML·Markdown 보고서(전체·요약)와 PR 댓글이 같은 말로 보인다. [보고서 문구](../internal/report/messages_ko.go) · [화면 문구](../web/src/locales/report-ko.ts)
  - 발견마다 다시 확인 결과를 보인다: "다시 확인: 문제 의심" 같은 결과, 확인한 실행 수, 찾은 AI 코드 검토 순번. 반박된 발견은 다시 확인한 질문과 문제가 아니라는 근거로 든 줄을 보인다. 참고 이유는 "다시 확인: 문제 아님", "다시 확인: 판단 보류"다.
  - 발견 목록은 기본 목록의 "다시 확인 못 함" 발견에 판단 대신 그 이름을 보이고, 답으로 끝난 실행 수를 함께 적는다("확인 2번 중 1번 답함"). 시작하지 못한 slot의 발견은 이름만 보인다. PR 댓글은 찾은 문제 줄에서 이 수를 문제 의심 옆에 적고, 참고에는 문제 아님과 판단 보류만 센다.
  - 생성기 40·41의 리비전은 참고 이유 "다시 확인 못 함"을 그대로 보인다.
  - 코드 분석 절은 역할 표 대신 다음을 보인다.
    - 실행한 경로: "AI가 저장소를 직접 읽음"
    - 세션과 다시 확인의 수
    - AI 코드 검토 목록: 순번, 종류, 결과, 시간 한도, 도구 사용, 찾은 문제. 세션의 실제 걸린 시간은 기록에 없어 시간 한도만 보인다.
    - "AI가 읽은 범위": 읽은 제품 코드 파일 수와 줄, 파일별 읽은 줄, 읽지 않은 파일. 읽지 않은 파일은 200개까지 이름을 적고 나머지는 "외 N개"로 센다.
  - AI 검토를 요청하지 않은 실행(예: 소스 미승인)은 이 부분을 그리지 않는다.
  - JSON 내보내기는 위 필드를 그대로 싣고, 코드 미포함 내보내기는 `questions`만 뺀다.
  - PR 댓글은 찾은 문제 수를 다시 확인 결과별로 한 줄에 적고, 목록의 발견마다 다시 확인 결과를 적는다. 참고로 간 발견은 세기만 하고 나열하지 않는다. 결과를 받은 세션이 없으면 그 줄이 없고, 화면과 보고서는 AI 검토를 하지 못했다는 줄 아래에 세션 표를 남긴다.

### 정적 분석 결과 다시 확인

생성기 41부터 직접 경로가 정적 분석 행을 다시 확인한 실행의 보고서는 그 결과로 행의 자리를 정한다. 도구의 진단은 바꾸거나 지우지 않는다. 정적 다시 확인 기록이 없는 실행은 생성기 40과 번호 말고 같다([TC-1571](TESTING.md)). 스위치를 끈 실행과 발췌 경로가 그렇다. 생성기 42부터는 다시 확인하지 못한 제품 코드 발견의 자리만 다르다([A198](DECISIONS.md)). [배치](../internal/report/review_static.go) · [행 고르기](../internal/report/static_recheck_rows.go) · [결정 A188](DECISIONS.md)

- **행과 묶기.** 행은 보고서의 도구 발견 하나다. 기록(`review.recheck.oNNN`)은 `record_sha256`이 같은 시도에서 받은 그 분석기 관찰 artifact의 digest와 같고, `observation_id`가 이 보고서의 그 작업 관찰이며, 그 관찰을 가진 도구 발견에 다른 기록이 아직 없을 때만 묶인다. 묶이지 않은 기록은 자리를 바꾸지 않고 한계 `review_lineage_mismatch:<작업 키>`로 남는다.
- **배치.** `recheck.outcome`만 읽는다.

| `recheck.outcome` | 행 | 참고 이유 |
|---|---|---|
| `supported` | 기본 목록에 남는다 | — |
| `refuted` | 참고로 간다 | `recheck_refuted`(다시 확인: 문제 아님) |
| `inconclusive` | 참고로 간다 | `recheck_inconclusive`(다시 확인: 판단 보류) |
| `not_rechecked`, `not_run`, 기록 없음, 묶이지 않은 기록 | 자리에 그대로 있다 | — |

  - 옮길 때는 행의 관찰 가운데 기본 목록에 있던 것에 그 이유를 적는다. 이미 다른 이유로 참고인 관찰은 그 이유를 지킨다. 그래서 보고서가 어차피 접는 행(시험 코드, 사람이 처리한 행)은 그 이유 그대로이고 다시 확인 결과만 보인다.
  - 행의 도구 발견은 `findings[].recheck`를 싣는다(`sessions`는 빈 목록). 반박된 행은 반박한 실행의 질문과 인용 줄을 후보처럼 싣고, 인용 줄은 발견의 반대 근거다.
  - 모델에 보내지 않는 파일과 읽기 도구가 거절하는 파일의 행은 다시 확인하지 않고 자리에 그대로 있다. 그 수는 `withheld`다.
- **수(`code_review.static_recheck`).** 후보의 수 `code_review.recheck`와 따로 센다. 필드는 `rows`, `withheld`, `planned`, `answered`, `supported`, `refuted`, `inconclusive`, `not_rechecked`, `not_run`, `runs_planned`, `runs_answered`, `runs_failed`다. 다섯 결과의 합이 `rows`다.
  - `rows`: 다시 확인할 수 있던 먼저 보일 행
  - `planned`: 행이 있던 slot, 30 이하
  - `not_rechecked`: 답 없이 끝난 slot과 묶이지 않은 기록
  - `not_run`: slot 밖의 행과 시간 한도로 시작하지 않은 slot
  - 첫 화면의 영역 수, 먼저 확인할 항목, 결론, PR 댓글, 내보내기는 모두 배치를 따른다. 참고로 간 행은 조치 항목이 아니다.
  - 답으로 끝난 다시 확인이 있는 행은 같은 결과의 후보처럼 센다. `supported`는 조치 항목이고 먼저 확인할 항목에 들 수 있다. `refuted`는 조치 항목도 미확정 후보도 아니고 반박된 수로 센다. `inconclusive`는 미확정 후보다. 답으로 끝난 다시 확인이 없는 행은 미확정 후보다. 이전 생성기의 리비전과 그 이력 수는 그때 규칙대로 센다(`ComputeSummaryAt`).
  - 모든 정적 slot이 행 없이 끝난 실행(`no_static_recheck_row`)에는 `static_recheck`가 없고 그 줄도 없다.
- **조사가 끊긴 실행(`findings[].recheck.investigation_cut`).** 실행의 답하기가 세션의 도구 호출 한도에서 끝나 그때까지 읽은 것으로 결론을 냈으면 참이다. 후보와 정적 행 모두에 쓰고 "도구 사용 한도에서 조사를 마침"으로 보인다. 결론은 그대로 센다.
- **표시.** 정적 분석 표의 메시지 칸 옆에 다시 확인 결과를 짧게 붙이고, 행 상세에 다시 확인 결과, 질문, 반박 줄을 한 줄씩 보인다. 도구의 메시지는 그대로다. 한 표 행이 같은 규칙·위치의 다른 메시지 발견을 함께 묶으면 각 다시 확인 줄이 어느 메시지에 대한 것인지 적는다. 코드 분석 절은 다시 확인한 정적 분석 결과의 수를 한 줄로 보인다. PR 댓글도 같은 수를 한 줄로 적는다.

### 조사 분리와 보충 후보

비교 후보 스위치(조사 분리, 저장소 지도, 보충 지침)를 하나라도 켠 실행의 보고서는 `coverage.ai_review.review_options`와 코드 분석 절의 `review_options`를 싣는다. `coverage.ai_review.review_options`는 켠 이름의 정렬된 목록이다. 모두 끈 실행에는 두 필드가 없어 보고서가 그대로다. 두 필드에는 생성기 번호 조건이 없다. 새 필드는 생성기 34가 받지 않던 기록 필드에만 있다. [검증](../internal/report/review_options.go)

| 필드 | 내용 |
|---|---|
| `options` | `coverage.ai_review.review_options`와 같은 목록 |
| `passes[]` | 전체 조사의 목적 교환마다(`contract_comparisons`, `defect_perspectives` 순): 보낸 task 수 `sent`, `accepted`·`rejected`·`failed`, 보내지 않은 이유별 수 `not_sent`, 호출 수 `calls`, 관점 교환의 돌려받은 후보 `candidates_returned`·중복으로 뺀 후보 `duplicates_dropped`·verify로 넘긴 후보 `candidates_kept` |
| `repository_map` | 지도를 고려한 조사 요청 수 `requests`와 상태별 수 `states`(`sent`·`not_needed`·`no_room`·`failed`), 실은 지도의 파일·기호·관계·바이트 합, 보이지 않는 파일 수 합, 다듬어 뺀 기호·관계·파일 합, 계산 한도에 걸린 요청 수 |
| `supplements` | 보충 지침 파일별로 그것을 실은 호출 수 `calls`, 보충 지침 때문에 발췌가 준 조사 요청 수와 준 발췌 수, `review.contract` 복구 요청에 실어 보낸 항목 수 |
| `comparisons_out_of_place` | 조사 분리의 결함 탐색 답에 실려 버린 문서 대조·계약 확인 수. 0이면 없다 |

- 수는 모두 검토 기록(`review_options`, `passes`, `repository_map`, `supplement_trimmed_excerpts`, `supplement_repair_items`, `out_of_place_comparisons`, 호출의 `pack_files`)에서 센다. 모델 서술은 쓰지 않는다. 계보가 맞지 않아 제외한 기록은 세지 않는다.
- 검증은 두 목록이 같고 정렬된 알려진 이름인지, 수가 음수가 아니고 이유·상태가 알려진 코드인지 확인한다.
- `coverage.review_calls`의 목적 호출은 `purpose`(`contract_comparisons`·`defect_perspectives`)를 싣고 `review.investigate` task에 속한다. 목적 호출은 호출 상한 밖이라 모듈별 검토 장부의 `calls_used`에 들지 않는다. 장부 검증의 "`calls_used`가 보낸 호출 수 이상" 비교도 이 두 목적의 호출을 빼고 센다. 문서 검토의 `workflow_selection` 호출은 상한 안이라 센다. 절의 목적 교환 표 아래 단락이 이를 적는다.
- Markdown·HTML의 코드 분석 절은 "비교 후보 설정" 단락으로 켠 설정, 목적 교환 표, 지도와 보충 지침의 수를 보인다. 웹 화면에는 이 단락이 없다.

### 의존성 목록

builder 7부터 환경 절은 `deps.*` task마다 한 행(`environment.dependencies[]`, key 순서)을 싣는다([의존성 준비](ARCHITECTURE.md#의존성-준비)). 의존성 task가 계획되지 않은 run에는 필드가 없고 보고서는 builder 6과 같은 모양이다.

- 행 필드: `task_key`, `task_status`, `task_reason`, 기록 수락 여부 `result`(`accepted`, `result_rejected`, `result_missing`), 그리고 수락한 기록의 `module`·`ecosystem`·`path`·`manager`·`manager_version`·`state`·`reason`·`pinned`·`lockfile`·`declared`·`prepared`·`failed`·`cache_kind`·`failed_items`·`limitations`. 기록을 수락하지 못했으면 기록 필드는 null이고 task 상태·사유만 보인다.
- 기록은 `DependenciesDecoder`가 attempt·snapshot·task와 대조한다. 기록의 `task_status`가 task 행과 다르면 거부한다. 관찰·발견·도구 coverage에는 더하지 않는다.
- 종합의 환경 절 수에 `dependencies`(의존성 task 수)와 `dependencies_prepared`(성공한 task 수)가 더해진다. 의존성 task가 없으면 두 수는 없다.
- 공백(`gaps`, 절 `environment`):
  - `dependencies_not_prepared`: 성공하지 않은 의존성 task. 받을 것이 없어 건너뛴 task는 넣지 않는다. `subject`는 task key, `detail`은 사유다.
  - `dependencies_not_fetched`: 그 생태계의 의존성 task가 없는데(의존성 받기가 꺼져 있었다) 분석기가 의존성을 풀지 못했다.
    - 분석기 task가 `dependency_unavailable`, `go_modules_not_cached`, `dependency_download_disabled`로 끝났다. `detail`은 그 사유다. 뒤의 둘은 [받기를 끈 노드의 없는 모듈](ANALYZERS.md#받기를-끈-노드의-없는-모듈)이다.
    - 또는 Python 타입 검사기가 성공했지만 coverage에 `import_unresolved` 단위와 `third_party_packages_not_installed`가 있다(`detail` `imports_unresolved`).
    - `subject`는 분석기 task key다.
    - `go_modules_not_cached`와 `dependency_download_disabled` task는 실패가 아니라 미지원이다. 읽는 법의 "필수 분석 작업" 줄에서 실패 수가 아닌 미지원 수로 센다.
    - 성공하지 않은 필수 task가 이런 미지원뿐이면 그 줄은 주의 색이다. 실패가 하나라도 있으면 실패 색이다(`render_reading.go`).
    - 보고서 상태 `partial`과 한계 `required_task_not_succeeded`는 그대로다.
  - `dependency_versions_not_pinned`: lockfile이 버전을 고정하지 않아 받는 도구가 버전을 골랐다. 받은 것이 있는 기록(`prepared`·`partial`)에만 단다. 받기 전에 건너뛴 기록은 `pinned`가 false여도 달지 않는다.
  - `lockfile_not_frozen`: lockfile이 package.json과 맞지 않아 고정하지 않은 설치로 받았다(A156, [JS/TS 의존성 받기](ANALYZERS.md#jsts-의존성-받기)). 그 기록에는 `dependency_versions_not_pinned` 대신 이 공백을 단다. `subject`는 task key다.
- 의존성 목록은 판정 규칙을 바꾸지 않는다. JS/TS 분석기가 저장소 안 파일을 가리키는 import를 찾지 못했으면(scope `import`) 없는 모듈마다 한 줄, 코드 `repository_import_unresolved`다. 의존성 task는 필수가 아니므로 실패해도 그것만으로 보고서가 `partial`이 되지 않는다. 의존성이 없어 분석기가 실패하면 그 분석기 task가 판정에 반영된다.
- Markdown·HTML은 환경 절에 모듈·받는 도구·결과·받은 수·사유·한계 표를 보인다.


### pull request 보고서

builder 9부터 [pull request run](GITHUB.md#pull-request-분석)의 보고서는 `pull_request` 절을 싣는다. 다른 run에는 이 필드가 없고 input digest도 이 절이 없던 때와 같다. 예시는 [`examples/report-pull-request.json`](../examples/report-pull-request.json)이다. 합성 go vet 사실에 pull request를 고정한 것이다.

- 고정값:
  - `number`, `url`, `title`
  - `repository`: HOST/OWNER/REPO
  - `head_repository`: fork면 다르다.
  - `base_ref`·`head_ref`, `base_sha`·`head_sha`, `resolved_at`
  - `head_analyzed`: snapshot의 commit이 고정한 head와 같은지
- 파일 수:
  - `changed_files`: GitHub의 수
  - `files_listed`: 목록에 온 수. 잘렸으면 `files_truncated`
  - `files_removed`
  - `review.reviewable`: head에 있는 변경 파일
  - `review.in_snapshot`: snapshot이 읽을 수 있는 파일로 가진 것. 나머지는 비밀정보·생성·cache 경로, 링크 규칙으로 빠졌다.
  - `review.sent_to_model`: 검토 기록이 보낸 것으로 보여 주는 변경 파일. 검토 기록의 호출 중 실제로 요청을 보낸 것(request digest)이 없으면 null이다. 모델이 없거나 소스 전송을 끈 경우다. 이때 요약은 "0개를 보냈다" 대신 정적 분석만 거쳤다고 쓴다.
  - 보내지 못한 경로 `review.not_sent`(최대 50개)와 `review.not_sent_total`
- 나누기: 발견과 도구 진단(지표·억제 진단 제외)을 위치로 나눈다.
  - `changed_lines`: pull request가 더하거나 바꾼 head 쪽 줄과 겹친다.
  - `changed_file`: GitHub이 patch를 주지 않은 변경 파일. 파일 단위로 변경에 넣는다.
  - `changed_file_other_lines`: 변경 파일의 다른 줄, 기존 코드
  - `elsewhere`: 변경하지 않은 파일
  - `line_basis`는 `lines`, `files`(patch가 하나도 없다), `mixed`이고 `files_without_lines`가 patch 없는 파일 수다.
  - 변경 부분의 항목은 `items`(종류, ID, 위치, 경로·줄)에 있다.
- 요약: 종합 절 첫 문단 뒤에 다음을 적는다.
  - pull request 번호와 브랜치·SHA
  - 모델에 보낸 변경 파일 수, 검토하지 않은 삭제 파일, snapshot에 없는 변경 파일, 목록이 잘렸는지
  - 나눈 기준, 변경 부분과 기존 부분의 수
  - 변경 파일을 먼저 검토했으며 저장소의 나머지는 같은 깊이로 검토하지 않았을 수 있다는 문장
- 해석 메모(`coverage.notes`) `pull_request_focus`가 이 요약과 같은 뜻이다.
- 코드 미포함 내보내기에도 절이 그대로 있다. 절은 경로·줄·수·SHA만 담는다.
- 비교는 이 절을 읽지 않는다. [기본 기준](#기본-기준)이 같은 pull request의 이전 run이기 때문이다.

#### 변경 범위

builder 33부터 `pull_request.change`가 모델이 본 변경 내용을 적는다([PR 변경 내용](REVIEW.md#pr-변경-내용), [A109](DECISIONS.md)). 단계로 분석한 PR의 값은 [아래](#pull-request를-단계로-분석한-보고서)에 있다. 이전 방식의 검토가 있는 보고서에서는 수락한 검토 기록의 `change_context`에서 만든 값이고 다음과 같다.

- 노드가 diff의 일부를 남기지 못하면(`change_files_truncated`·`change_hunks_not_computed`·`change_removed_lines_not_kept`) 그 코드도 `limitations`에 든다.
  - 지운 줄을 싣지 않은 파일이 있으면 이유마다 `removed_lines_withheld:<이유>`(`file_deleted`·`not_in_snapshot`·`secret_file`·`not_secret_scanned`·`not_source`·`base_secret`·`base_not_scanned`·`repository_settings`·`credential_pattern`·`high_entropy`)가 든다.
  - 지운 줄을 실었으면 `removed_lines_pattern_screened`가 든다.
  - 그 줄을 노드의 비밀정보 분석기가 merge base 쪽에서 검사했으면 `removed_lines_secret_scanned`도 든다.
- `base_scan`(선택)은 기록의 `change_context.base_scan`이다([A116](DECISIONS.md)).
  - 필드는 지운 줄을 보낼 수 있던 파일 수 `files`, 그 merge base 쪽 내용을 gitleaks가 검사한 결과, `analyzer`다.
  - 검사 결과는 `clean`, 비밀값을 찾은 `flagged`와 탐지 수 `findings`, 검사하지 못한 `not_scanned`와 이유 `not_scanned_reasons`다.
  - 찾은 것은 head의 발견이 아니라 이 변경 범위의 제약으로만 적는다. 찾은 파일은 앞 20개의 base 경로와 규칙 ID(`flagged_files`)만 싣고 값과 줄은 싣지 않는다.
  - 저장소 이력에 남은 자격증명을 교체할지 사람이 판단할 수 있게 하기 위해서다.
  - `removed_lines_secret_scanned`는 지운 줄을 보낸 모든 기록이 가질 때만 든다(이전 노드의 기록이 섞이면 빠진다).
  - 검사하지 못한 이유는 문구로 적는다.
  - 세 렌더러와 웹이 변경 범위 문단에 수와 이유를 적는다.
  - 검사 기록이 없는 이전 기록에서 만든 보고서에는 없다.
- `state`:
  - `computed`: 노드가 merge base부터 계산
  - `unavailable`: `unavailable`이 이유
  - `not_recorded`: 변경 내용을 계산하지 않는 노드이거나 검토 요청이 없음
- `computed`이면 다음을 싣는다.
  - `merge_base`, `diff_sha256`, `files_changed`·`lines_added`·`lines_removed`
  - 요청이 실은 가장 작은 단계 `level`: `full`·`map`·`files`·`counts`·`none`
  - 가장 많이 실은 파일 수 `files_listed`. 저장소 설정이 제외한 파일은 들지 않는다
  - 제목·설명 상태 `description`: `sent`·`truncated`·`withheld`·`none`
  - 실은 지운 줄 블록 수 `removed_blocks`
- `limitations`는 기록의 변경 내용 제약(정렬)이다.
- 발견마다 `change_relation`이 있다.
  - `on_changed_lines`(`changed_lines` 범위이거나 PR이 지운 줄을 인용)
  - `in_changed_file`(`changed_file`·`changed_file_other_lines`)
  - `outside_change`(`elsewhere`)
  - 위치에서 플랫폼이 정하며 모델의 서술은 쓰지 않는다.
  - 지운 줄을 인용한 발견은 현재 줄이 바뀌지 않았어도 변경 줄의 발견이고 `items`에 든다.
  - 합친 발견(`merged_findings[]`)은 자기 근거 위치로 정한 `change_relation`을 따로 갖는다.
  - 남는 발견의 관계와 PR 절의 범위·위치(`items`)는 자신과 합친 발견 중 변경에 가장 가까운 것이다. 가까운 순서는 `on_changed_lines` > `in_changed_file` > `outside_change`다. 합친 발견이 정했으면 `change_relation_from`이 그 발견 ID다.
  - Markdown·HTML·웹은 관계 뒤에 "합친 결과 ID의 근거 위치에서"를, 합친 결과 펼침에 그 결과의 관계를 보인다.
  - 결과 댓글의 순서와 위치는 PR 절의 `items`를 따른다.
  - 줄 댓글의 자리는 남는 발견 자신의 첫 위치이므로, 그 위치가 diff 밖이면 결과 댓글에서 변경 줄의 발견으로 올라도 줄 댓글 행은 "변경 밖"으로 센다.
- 지운 줄 근거는 `kind: removed`이고 위치·blob·발췌가 없으며 `removed`(merge base 쪽 경로·줄과 diff digest)를 갖는다. 스냅샷 위치(`locations`)에 넣지 않는다. 지운 줄을 인용한 발견은 [합치기](#같은-결함의-검토-결과-합치기)에 참여하지 않는다.
- 종합 절의 PR 문단 뒤에 변경 범위 문장과 제약이 붙는다. Markdown·HTML·웹은 발견 상세에 변경과의 관계를 보인다. PR 설명 원문은 보고서에 싣지 않는다.
- 읽을 때는 구조만 본다. 관계가 위치 규칙과 맞는지는 생성할 때만 바꿔 시험하는 규칙(`rules.changeRelation`)으로 확인한다(A107). builder 32 리비전은 `testdata/builder32`의 고정 출력대로 열린다.
- PR 결과 댓글은 변경 줄(지운 줄 포함)의 발견을 변경 파일의 다른 발견보다 먼저 나열하고, 그 안에서 검증 단계·심각도 순이다.

#### pull request를 단계로 분석한 보고서

`stages`로 분석한 PR의 보고서는 [분석 결과](#분석-결과)와 `pull_request` 절을 함께 싣는다. 단계가 본 것이 [바뀐 것과 관련된 것](EXECUTION.md#pull-request의-범위)뿐이므로 뜻이 다른 곳이 있다([A230](DECISIONS.md)). 예시는 [`report-stages-pull-request.json`](../examples/report-stages-pull-request.json)이다.

- 결과 항목의 문제는 이 PR의 것과 그 밖의 것으로 나뉜다. 위치가 모두 변경 밖인 문제는 `outside_finding_ids`에 있고 `count`와 `finding_ids`, `priorities`에 들지 않는다. 화면과 내보내기는 "이 PR의 변경 밖 N건"으로 접어 보인다. 나누는 근거는 단계 기록의 `change.near`다.
- `analysis.promises`에는 변경과 관련된 약속과 문제가 가리키는 약속만 있다. 뺀 수는 `doc_gap.promises.outside_change`에 있고, 못 한 것으로 세지 않는다.
- `pull_request.change`는 단계 기록에서 만든다.
  - `computed`면 `level`이 `map`이고, 바뀐 줄을 계산하지 못했으면 `files`다. 지운 줄과 PR의 제목·설명은 단계에 주지 않으므로 `removed_blocks`는 0, `description`은 `none`이다.
  - `unavailable`이면 GitHub이 알려 준 파일 전체를 변경으로 보았다는 뜻이다.
- `review.sent_to_model`은 null이다. 단계는 모델에 파일을 골라 보내지 않고 모델이 저장소를 직접 읽는다.
- 분석 결과의 첫머리에 PR과 커밋, 바뀐 파일과 줄의 수를 적고, 종합 절에 이 PR의 문제 수와 변경 밖의 수를 적는다.
- 해석 메모는 `pull_request_focus` 대신 `pull_request_change_only`다.

### 저장소 설정

builder 34부터 모든 보고서의 `repository_settings`가 저장소 설정 파일(`.codeye.yml`)이 run에 한 일을 적는다([사용 안내서](GUIDE.md#저장소-설정-파일codeyeyml), [A114](DECISIONS.md)). 워커가 result manifest에 남긴 기록에서 만들고, 수는 생성기가 스냅샷 manifest와 관찰에서 다시 센다.

- `state`:
  - `applied`
  - `absent`: 루트에 파일 없음
  - `ignored_by_project`: 프로젝트 스위치. 파일 digest는 남긴다. PR 기준 커밋을 읽지 못했으면 `unavailable`이 아니라 digest 없는 이 상태다.
  - `rejected`: 파일 전체 거절, `reason`
  - `unavailable`: PR의 base 파일을 읽지 못함, `reason`
  - `not_recorded`: 설정을 읽지 않는 워커이거나 result manifest를 받지 못함
- `source`는 `head`(스냅샷) 또는 `base`(PR의 `base_sha`)다. PR은 `head_sha256`과 `pull_request_change`를 더한다. `pull_request_change`는 `changed`·`unchanged`·`unknown`이다.
- `exclude[]`는 패턴마다 처음 맞은 파일 수 `files`와 그 파일 위의 도구 진단 수 `observations`다.
- `include`는 경로 목록과 요청 범위에서 밖에 남은 파일 수 `outside_files`와 진단 수다.
- `disable_rules[]`는 규칙마다 뺀 진단 수다. 제외 파일 위의 것은 제외 쪽에서 센다.
- `excluded_modules[]`는 소스가 모두 `exclude`에 걸려 분석기 작업을 계획하지 않은 모듈의 언어 `ecosystem`과 경로 `path`(저장소 루트는 `.`)다. 그런 모듈이 없거나 노드가 알리지 않은 보고서에는 없다. 화면과 Markdown·HTML 내보내기는 "제외 설정으로 분석하지 않은 모듈" 표로 보인다.
- `excluded_files`·`suppressed_observations`는 그 합이고 `suppressed_findings`는 뺀 진단만으로 된 도구 발견 수다.
- `rejected[]`는 받아들이지 않은 항목(키·분석기·위치·안전한 값·이유), `ignored_files`는 읽지 않은 같은 이름의 하위 파일이다.
- 비밀정보 분석기의 관찰은 거르지 않는다. 모델 발견도 거르지 않는다(제외 파일은 검토 입력에 없다).
- 문서 탐색은 유효 범위 전체를 기록하므로, 설정이 제외한 문서는 문서 절 `items[]`에서 `selected` 대신 `status: excluded`·`reason: repository_settings`로 보인다. 검토는 그 문서를 읽지 않는다.
- 걸러 낸 관찰은 `observations`·발견·집계·SARIF에 없다. 제외 파일은 머리 수 `tool_processed_files`에서 빠지거나(처리 경로가 없으면 미상) 한계 `repository_settings_excluded_files:<n>`으로 남는다. 끈 규칙은 `repository_settings_rules_disabled`, 거절은 `repository_settings_rejected`, PR base를 읽지 못함은 `repository_settings_unavailable`이다.
- 도구별 행(`coverage.tools[].processed_files`·`processed_paths`)은 도구가 실제로 읽은 파일을 그대로 세므로 제외 파일도 들어 있다. "분석한 파일" 머리 수만 제외 파일을 뺀다.
- PR 실행에서 제외 파일의 지운 줄은 모델에 보내지 않는다. 제외 파일은 검토의 초점 파일이 되지 않으므로 보통은 보류 이유도 남지 않고, 지운 줄 검사에 이르면 이유는 `repository_settings`다. 그 파일의 merge base 쪽 내용은 설정과 관계없이 비밀정보 분석기가 검사한다([A116](DECISIONS.md)).
- 생성기는 기록을 스냅샷 manifest의 `.codeye.yml` 항목(브랜치·로컬 run의 상태와 digest, PR run의 head digest와 `pull_request_change`)과 대조하고 맞지 않으면 결과 manifest를 거절한다.
  - `absent`는 항목이 없을 때만 맞는다.
  - `applied`·`ignored_by_project`는 그 항목의 digest로만 맞는다.
  - `pull_request_change`는 두 digest로 정해지는 값이어야 한다.
  - 워커가 적은 제외 파일 수가 다시 센 수와 같아야 한다.
  - `excluded_modules`의 모듈마다 `exclude`에 걸린 그 언어의 소스 파일이 그 경로에 있어야 한다.
- 비교·추세에서 비밀정보 분석기의 발견은 설정의 영향을 받지 않는다(제외 경로에서 새로 생긴 키는 이유 없는 `new`, 사라진 키는 `resolved_observed`).
- 새 제외로 사라진 발견은 해결로 세지 않고 추세의 해결 수에도 들지 않는다.
- 발견 fingerprint는 설정과 관계없이 같다.
- 개요에는 파일이 있었거나 PR이 파일을 바꿀 때 `repository_settings` 줄과 주의 항목이 있다. 줄은 제외 파일·패턴·끈 규칙·뺀 진단·거절 항목 수를 센다.
- 제외 파일 수와 뺀 진단 수, base를 읽지 못함은 첫 화면의 범위 문장에, PR이 파일을 바꿈은 알림에 나온다. Markdown·HTML은 종합 바로 뒤에 "저장소 설정" 절을, 웹은 종합 화면에 같은 내용을 보인다.
- 기록이 스냅샷(제외 파일 수)이나 run(PR 여부·base SHA)과 맞지 않으면 result manifest를 `repository_settings_mismatch`로 거절한다.

## 상태와 판정

상태와 판정은 구조화된 사실로만 정한다. 모델 서술은 원천이 아니다.

| `status` | 조건(위에서부터 처음 맞는 것) |
|---|---|
| `cancelled` | run이 취소로 끝났다. |
| `failed` | run이 실패했거나, 수락된 결과 manifest와 함께 성공하고 거부되지 않은 task가 하나도 없다. |
| `partial` | 필수 task 미성공(정적 분석이 모두 실패하고 탐색만 성공한 실행도 여기다), 성공한 필수 task의 산출물 누락, 산출물 거부, 검사기 모듈 한도로 일부 미분석, 정적 분석 공백(`static_analysis_gap`) 또는 미계획(`static_analysis_not_planned`), 정리 미확인, `with-tests`의 테스트 결과가 `passed`가 아닌 경우, 또는 AI 검토가 `performed`도 `not_requested`도 아니다(요청한 AI 검토를 하지 못했거나 일부만 했다). |
| `completed` | 위 어느 것도 아니다. |

| `quality_verdict`(화면: 결론) | 조건(처음 맞는 것) |
|---|---|
| `attention_required`(확인할 항목 있음) | 먼저 확인할 항목이 있거나, 문서와 구현 대조에서 불일치·부분 일치가 확인됐다. 문서 대조 결과는 발견 건수와 별도로 센다. 확인할 항목이 없고 근거가 부족한 문서 계약만 남으면 판정을 보류한다. |
| `inconclusive`(보류) | 상태가 `completed`가 아니거나, AI 검토가 `performed`도 `not_requested`도 아니거나, 미확정 후보(AI 검토를 요청하지 않은 실행에서는 세지 않는다)나 위치 미확인 진단이 남아 있거나, 형식 복구 뒤 근거 위치를 확정하지 못해 뺀 모델 후보·해석 가설이 있다(한계 `review_candidate_omitted`·`interpretation_items_omitted`). |
| `no_actionable_findings`(확인할 항목 없음) | 확인한 범위에서 먼저 확인할 항목을 찾지 못했다. |

`completed` 보고서는 필수 task가 모두 성공하고 AI 검토가 `performed` 또는 `not_requested`여야 한다. 검증이 이 규칙과 판정 규칙을 저장 시와 조회 시에 다시 확인한다.

**AI 검토를 요청하지 않은 실행(생성기 39부터, [A181](DECISIONS.md)).** 이 규칙은 `analysis`가 없는 보고서의 것이다. 열세 단계의 보고서는 모델이 하는 단계를 못 하면 그 단계의 이유와 함께 `partial`로 남는다([분석 결과](#분석-결과)).
- 노드에 모델이 없거나(`model_not_configured`) 소스를 모델에 보내도록 승인하지 않은(`model_source_not_approved`) 실행은 AI 검토가 `not_requested`이고 사유는 없다.
  - 조건: 검토 task가 모두 이 두 사유로 끝났거나 그 결과로 생략됐고, 보낸 검토 호출이 하나도 없다.
    - 검토 task에서 `review.scope`는 뺀다. 생략은 `dependency_failed`, `no_review_scope` 같은 것이다.
    - 보낸 호출은 요청 digest가 있는 호출이다. 보낸 호출이 하나라도 있으면 요청한 검토이고 `partial`이다.
  - 보고서는 게시한 attempt의 산출물만 읽는다. lease를 잃은 앞 attempt가 보낸 호출은 `coverage.review_calls`에 없다.
  - 프로젝트가 AI 검토를 끈 경우와 노드가 소스 root를 허가하지 않은 경우는 사유가 같아 구별하지 않는다. 둘 다 요청하지 않음이다.
- 그 실행의 검토 task는 필수 작업으로 세지 않는다. `required_task_not_succeeded`와 `ai_review_not_performed`가 그 task 때문에 남지 않고, 다른 원인이 없으면 보고서는 `completed`다. task 행과 `coverage.ai_review.required_tasks`는 저장된 사실(`required_for_verdict`, 상태, 사유) 그대로다.
- `completed` 보고서의 결론은 먼저 확인할 항목이 있으면 `attention_required`, 없으면 `no_actionable_findings`다. 모델이 도구 결과를 검토하지 않으므로 미검토 도구 결과는 결론을 보류하지 않는다. 위치를 확인하지 못한 진단은 그대로 보류다. `partial` 보고서의 결론 규칙은 위 표와 같다.
- 종합 주의 항목에 `model_review_not_performed`, `review_scope_not_sent`·`review_primary_not_sent`를 두지 않는다. AI 코드 검토 칸과 줄("요청하지 않음 · 모델 없음" 또는 "요청하지 않음")과 SARIF의 알림(`ai_review_not_requested`, 수준 `note`)이 AI 코드 검토가 이번 실행에 없었다는 것을 말한다. AI 검토 task의 공백은 "AI 코드 검토를 실행하지 않아 생긴 공백 N건" 한 줄 아래에 접힌다.
- 요청했으나 하지 못한 AI 검토는 그대로 `partial`이다: 설정한 모델을 쓸 수 없음(`model_configuration_unusable`), 관리자가 제공하지 않음(`model_review_not_offered`), 공급자 실패, 호출 상한, 거절된 출력. 생성기 38 이하의 리비전은 이전 규칙으로 검증하고 그린다. 검토가 수행되지 않은 보고서의 builder 문구에는 "검토 완료", "문제 없음" 같은 완료 주장을 넣지 못한다. 검토 기록이 없거나 필수 도구 결과가 누락되면 `no_actionable_findings`를 게시할 수 없다.

### AI 검토 상태

- `coverage.ai_review.status`는 필수 검토 task가 실제로 수락됐는지를 나타낸다.
  - task 행이 성공하고 등록된 decoder가 그 결과 바이트를 수락해야 수락으로 센다.
  - task가 성공해도 결과를 수락하지 못하면 미수행이다.
- 예외는 일부 후보만 판정한 verify다(생성기 21부터, A59).
  - verify task가 판정하지 못한 후보 때문에만 실패했고(`review_output_incomplete`, `review_input_incomplete`, 전체와 slice) 그 수락 기록이 계보 검사를 통과하면 결과는 `accepted_incomplete`이고 수락으로 센다.
  - 그 판정은 발견에 실리고 판정하지 못한 후보만 사유와 함께 `unreviewed`다.
  - task는 실패로 남으므로 보고서는 `partial`이고, 한계 `review_verification_incomplete`와 분석 공백 `role_accepted_incomplete`(절 `code_review`)가 남는다.
  - 생성기 20 이하의 보고서가 `accepted_incomplete`를 가지거나 그 결과와 한계가 어긋나면 검증 실패다.
  - 모듈별 장부의 검증 완료 파일 수는 이 미완 verify를 완료로 세지 않는다.

| 상태 | 뜻 |
|---|---|
| `performed` | 필수 검토 task가 하나 이상이고 모두 수락됐다. |
| `partial` | 일부만 수락됐다(`reason: required_review_incomplete`). |
| `not_performed` | 필수 검토 task가 계획되지 않았거나(`review_tasks_not_planned`) 수락된 것이 없다(`review_results_not_accepted`). 생성기 39의 직접 경로 실행은 이유가 `direct_review_not_shown`이었다. 생성기 40부터 직접 경로는 세션과 다시 확인의 수로 정한다([직접 검토](#직접-검토)). |
| `not_requested` | 생성기 39부터: 이 실행은 AI 검토를 요청하지 않았다(모델 없음 또는 소스 미승인, 위 조건). 사유는 없다. 생성기 38 이하는 쓰지 않았다. |

필수 역할은 계획에서 정한다.

- `required_for_verdict`인 `review.*` task가 필수다. 나머지는 `optional_tasks`에 결과·사유와 함께 적으며 수행으로 세지 않는다.
- 검토 task가 없는 계획은 필수 역할이 없고 AI 검토는 `not_performed`(`review_tasks_not_planned`)다.
- task별 `result`는 `accepted`, `accepted_incomplete`, `not_planned`, `not_succeeded`, `result_missing`, `result_rejected`, `skipped`다. `accepted_incomplete`는 일부 후보만 판정한 verify, `skipped`는 정책 생략이다.

- `coverage.review_calls`는 검토 기록이 있는 리비전에서 호출마다 역할·모델·OpenCode 버전·지침 id·version·digest·요청 SHA-256·호출 결과를 실제 담당 역할에 한 번씩 싣는다.
- 호출이 추론 effort를 보냈으면 `effort`도 싣고, 보내지 않은 호출과 이 필드가 없는 기록의 호출에는 없다.
- Markdown·HTML의 호출 줄은 모델 뒤에 `effort`를 보인다.
- 공급자가 출력 상한에서 멈춘 호출은 선언한 상한을 `output_cap`에 싣고 호출 줄에 "출력 상한 N 소진"을 보인다. 상한을 선언하지 않은 호출은 OpenCode가 보낸 값을 확실히 알 수 없어 둘 다 없다.
- 그 호출이 있으면 보고서 한계에 `model_output_cap_reached`가 남는다. 검증은 결과가 `model_output_incomplete`인 호출에만 이 필드를 받는다.
- 모델 공급자 때문에 끝난 호출은 OpenCode가 알린 HTTP 상태를 `provider_status`에, 오류 종류를 `provider_error`에 싣는다([공급자가 계속 실패할 때](REVIEW.md#공급자가-계속-실패할-때), A136).
  - 대상 결과는 `model_unavailable`·`model_rate_limited`·`model_auth_failed`·`model_not_found`다.
  - `provider_error`는 아는 목록의 이름이고 목록 밖은 `other`다.
  - 같은 실행의 앞선 호출이 그렇게 끝나 보내지 않은 호출은 `provider_failure_earlier: true`를 싣는다. 이 호출은 요청 digest와 OpenCode 버전이 비어 있다.
  - 호출 줄은 "공급자 HTTP 530 · 공급자 오류 `provider.internal`", "앞선 호출의 공급자 실패로 보내지 않음"을 보인다. 웹 화면의 호출 기록도 같다.
  - AI 검토 절은 상태 줄 아래에 상태·종류마다 "모델 공급자 응답: HTTP 530 `provider.internal` · 이 응답으로 끝난 호출 N개 · 그 때문에 보내지 않은 호출 M개"를 한 줄씩 보여 AI 검토가 수행되지 않았거나 일부만 된 이유를 말한다. 저장 본문의 호출 필드에서 그리므로 생성기 번호 조건이 없다.
  - 검증은 이 필드를 그 네 결과의 호출에만 받는다. 이 필드가 없는 기록과 보고서는 바이트까지 같다.
- 웹 화면의 호출 목록은 effort를 보이지 않는다.
- 보고서 검증은 schema와 같은 effort 값만 받는다.
- 클라이언트가 답의 형식을 고쳐 읽은 호출은 `output_recovered`를 싣는다. 값은 `output_trailing_text_dropped`, `output_closers_repaired`, `output_inner_closer_repaired`, `output_repeated_answer_dropped`, `output_null_members_dropped`다.
- `code_review.recovered_calls`가 그런 수락 호출의 수를 `accepted_calls`와 따로 센다. 그 호출은 `accepted_calls`에도 든다.
- Markdown 개요 줄이 수를 말하고 한계 `review_output_degraded`가 함께 남는다.
- 해당 호출이 없으면 두 필드가 없고, 그 입력의 보고서는 바이트까지 같다.
- 호출 결과가 `accepted`여도 후보의 판정은 `refuted`일 수 있다.
- 수락한 응답이 실제 실행이나 사람의 확인을 대신하지 않는다.
- 단계 연결 검사는 앞 역할의 기록과 맞지 않는 검토 기록을 뺐다(`review_lineage_mismatch:<task>`).

- 생성기 30부터 단계 연결 검사로 제외한 검토 기록(`review_lineage_mismatch:<task>`)도 호출은 남긴다.
- 그 기록의 호출은 그 task의 `task_key`로 기록에 적힌 결과 그대로 `coverage.review_calls`에 오르고, 직접 읽기 수(`code_review.exploration`), 요청 바이트(`code_review.request_bytes`, 장부의 `request_bytes_sent`)와 장부의 호출 수에 든다.
- 후보·판정·근거는 쓰지 않고, 모델에 보낸 파일 수(`llm_exposed_files`)는 모름(null)으로 남는다.
- 모델 요청은 했고 비용이 들었으므로 기록에 남은 호출을 보고서에서 빼지 않는다.
- 그 전 생성기는 이런 기록의 호출을 목록에서 뺐다(계약 대조 task만 남겼다).
- 저장된 리비전은 그대로 읽히고 그려진다(A102).

생성기 14부터 HTTP 경로 보충 선택을 호출했으면 문서 역할의 호출 내역에 `purpose=workflow_selection`을 표시한다. 상세의 모델 호출 기록과 전체 호출 수에 포함한다. 보충 응답이 실패해도 먼저 수락한 문서 응답을 보존한다.

## 집계

`summary`의 모든 숫자는 `findings`와 `observations`에서 한 함수(`ComputeSummary`)로 계산한다. 저장된 값이 재계산과 다르면 검증 실패다. LLM 서술은 숫자를 만들 수 없다.

| 필드 | 계산 |
|---|---|
| `total_findings` | 발견 항목 전체 수. 숨김 판정 항목도 포함한다. |
| `actionable_findings` | `supported`·`reproduced`이면서 숨김 판정이 아닌 항목 |
| `pending_candidates` | `unreviewed`·`inconclusive` 항목(숨김 판정 포함) |
| `refuted_findings` | `refuted` 항목 |
| `raw_observations` | 원시 도구 진단 수 |
| `unresolved_observations` | 위치를 snapshot manifest로 확인하지 못한 진단(`evidence_state`가 `verified_against_source_manifest`가 아님) |
| `metric_observations` | 원시 진단 중 구조 지표(복잡도·중복) 수. 0이면 생략한다. 결함이 아니다. |

| `hidden_findings` | 게시 시점 판정이 `accepted_risk`, `false_positive`, `suppressed`, `fixed_by_user`인 항목 수. 0이면 생략한다. 전체 수와 비교에는 남는다. |
| `priorities` | 우선 확인할 항목 ID 최대 5개. 숨김이 아닌 먼저 확인할 항목을 먼저, 그다음 숨김이 아닌 남은 후보를 두고, 같은 묶음 안에서는 심각도, 첫 위치(경로·시작 줄), ID 순이다. 생성기 36부터 참고 항목은 넣지 않는다. 생성기 42부터 기본 목록의 "다시 확인 못 함"도 넣지 않는다. |
| `areas` | 생성기 36부터. 영역별 기본 목록의 수와 참고의 수(아래 [기본 목록과 참고](#기본-목록과-참고)). `ComputeSummary`가 아니라 등급을 매긴 뒤 한 번 센다. |

구조·중복 관찰의 `metric.excerpt`와 `metric.counterpart_excerpt`는 스냅샷에서 검증한 위치에 저장된 짧은 발췌가 있을 때만 코드 포함 내보내기에 들어간다. 구조·중복 및 정적 분석의 결과 표에서 개별 상세를 열어 발췌와 줄 번호를 확인한다. 종합과 정적 분석 상세는 진단 작업 가운데 결과를 수락한 작업을 같은 방식으로 집계한다. 구조·중복 측정과 비밀 탐지는 각각의 절에서 확인한다.

원시 진단 수와 원인별 항목 수를 나란히 보여 중복 제거를 설명한다. 한 개의 100점 품질 점수는 만들지 않는다. 같은 항목은 한 번만 센다. 검증 산출물이 없거나 선행 기록이 바뀌면 조사 단계의 후보는 미검증으로 남는다.

## 기본 목록과 참고

**무엇을 하는가.** 생성기 36부터 보고서는 도구 결과(관찰과 그 발견)와 AI 코드 검토 항목마다 **기본 목록**인지 **참고**인지를 정해 저장한다(`observations[].reference`, `findings[].reference`). 결정은 [A143](DECISIONS.md), [A144](DECISIONS.md)다.

- 기본 목록은 관리자가 손볼 만한 결과이고, 참고는 한 번 접어 둔 결과다.
- 참고는 이유 코드 하나를 가진다.
- 어떤 결과도 지우지 않는다. 참고 결과도 관찰·발견·절의 자리를 그대로 가지고, 화면과 내보내기에서 한 번 펼치면 보인다.
- 등급은 구조화 데이터(경로, 분석기·규칙 ID, 도구 자신의 등급, 저장소 설정 기록, 분류 결과, AI 판단)로만 정한다. 모델 서술은 등급을 정하지 않는다.

**참고 이유.** 위에서부터 처음 맞는 이유 하나를 쓴다.

| 참고 이유 | 화면 이름 | 조건(위에서부터 처음 맞는 것) |
|---|---|---|
| `test_or_example_code` | 테스트·예제 코드 | 결과의 파일(구조 지표는 맞은편 파일까지)이 테스트·예제 코드다. AI 항목은 검토가 그 까닭으로 보류한 것도 포함한다. 비밀정보 탐지는 일반 규칙(`generic-api-key` 등 `generic-*`)과 공급자가 없는 형식의 규칙(`curl-auth-header`·`curl-auth-user`·`jwt`·`jwt-base64`)만 해당한다. 공급자의 인증정보 형식(코드 호스트 토큰, 클라우드·결제 키, 개인 키 등)은 어느 경로에서든 기본 목록이다. |
| `less_complex` | 덜 복잡한 함수 | 복잡도 결과 중 제품 코드에서 가장 복잡한 함수 10개(`ComplexityDefaultTop`) 밖이다. |
| `not_a_problem` | 문제 아님 | AI 판단이 문제 아님인 AI 항목, 또는 분류가 무해나 반증으로 둔 묶음의 도구 진단이다. 생성기 43부터 정적 분석 단계가 고치지 않아도 된다고(`skip`) 판단한 도구 결과도 여기에 들고 단계가 적은 이유를 옆에 보인다. |
| `merged_into_ai_item` | AI 항목으로 합침 | 분류가 문제로 본 묶음이 기본 목록의 AI 항목이 되었다. 그 AI 항목이 이 진단을 대신한다. |
| `compiler_version_differs` | 저장소와 다른 컴파일러 판 | 생성기 37부터. 진단을 낸 tsc 작업이 저장소가 고정한 TypeScript 판 줄을 벗어난 판으로 검사했다. 아래 [컴파일러 판](#compiler-version-and-tidy-up) 목록을 본다. |
| `repository_import_unresolved` | 저장소 안에서 찾지 못한 모듈 | JS/TS 분석 작업이 저장소 안 파일을 가리키는 import를 찾지 못해 그 파일과 이를 가져오는 파일을 판단하지 않았다(생성 파일, 빌드 산출물). `subject`는 `작업 key · 지정자 · 처음 import한 파일`이고 더 있으면 ` · +N`이 붙는다. 나머지 파일의 결과는 그대로다([A180](DECISIONS.md)). |
| `repository_turned_off` | 저장소가 끈 규칙 | 저장소 설정이 그 규칙을 끄거나 그 위치를 뺀다: ruff `ignore`·`extend-ignore`나 그 규칙을 고르지 않는 `select`, clippy `allow`, `.gitleaks.toml` 허용 경로와 `.gitleaksignore` 항목. 옵션 판의 설정 기록이 있으면 mypy `disable_error_code`(전역과 그 모듈의 절)와 `ignore_errors`, pyright에서 `false`·`"none"`으로 둔 규칙도 해당한다. |
| `extra_check` | 추가 검사 | 저장소가 스스로 돌리지 않는 검사다: 설정 파일이 없는 pyright·mypy·typed ESLint, golangci-lint 설정이 없는 errcheck, 테스트·예제·fixture 밖의 설정·hook·CI 어디에도 없는 bandit, 저장소 lint 표에 없는 CODEYE의 clippy lint, ruff 설정이 없는 저장소에서 ruff 기본 선택(E4·E7·E9·F) 밖의 규칙. 옵션 판의 설정 기록이 있으면 type-checked 규칙의 표지가 없는 ESLint 설정 아래의 typed ESLint 결과, 그리고 CODEYE의 `--check-untyped-defs`로만 나온 mypy 결과(관찰의 `extra_option`)도 해당한다. 단, 그 모듈의 mypy 설정이 `check_untyped_defs`나 `strict`를 켰으면 해당하지 않는다. |
| `deprecated_api` | 사용 중단 API | 분석기 심각도 표가 사용 중단(`deprecated_api`) 계열로 둔 규칙이다(staticcheck `SA1019`, pyright `reportDeprecated`, typed ESLint `@typescript-eslint/no-deprecated` 등). |
| `noisy_rule` | 오탐이 잦은 규칙 | 아래 오탐 목록에 있는 규칙이다. Opengrep 팩의 모든 규칙이 여기에 든다. 단계의 재확인이 문제를 확인한 결과는 기본 목록으로 올라간다(아래 [단계의 판단](#stage-judgement)). |
| `tool_low_severity` | 도구 등급 낮음 | 도구 자신이 낮게 매겼다: bandit을 쓰는 저장소에서 bandit `issue_severity`나 `issue_confidence`가 `LOW`다. |
| `tidy_up` | 코드 정리 | 생성기 37부터. 도구 자신의 분류가 결함이 아니라 코드를 쓰는 방식에 관한 것이라고 하는 정적 분석 결과다. 아래 [코드 정리](#compiler-version-and-tidy-up) 목록을 본다. |
| `unreviewed` | 미검토 | 검증이 닿지 않은 AI 후보다. |
| `recheck_refuted` | 다시 확인: 문제 아님 | 생성기 40부터. 다시 확인이 반박한 직접 검토 발견이다([직접 검토](#직접-검토)). 생성기 43부터 단계의 재확인에서 틀림(`wrong`)으로 끝난 문제와 그 문제로 이어진 도구 결과도 여기에 든다. |
| `recheck_inconclusive` | 다시 확인: 판단 보류 | 생성기 40부터. 다시 확인이 판단을 보류한 직접 검토 발견이다. |
| `recheck_not_done` | 다시 확인 못 함 | 생성기 40·41에만 있다. 다시 확인하지 못한 직접 검토 발견이다(slot 밖, 시간 한도, 답 없이 끝난 slot). 생성기 42부터 이 발견은 기본 목록에 남는다([A198](DECISIONS.md)). |

<a id="stage-judgement"></a>

**단계의 판단과 기본 목록**(생성기 43부터, [A217](DECISIONS.md#분석-단계)). 정적 분석 단계가 판단한 도구 결과는 다음 순서로 처음 맞는 자리에 놓인다.

1. 비밀정보 결과는 모델의 판단으로 자리가 바뀌지 않는다.
2. `noisy_rule`이 아닌 이유로 이미 참고인 결과는 그 이유 그대로 참고다.
3. 이어진 문제가 재현됐거나 코드로 확인됐으면 기본 목록이다. `noisy_rule`인 Opengrep 결과도 올라간다.
4. 이어진 문제가 틀림으로 끝났으면 참고(`recheck_refuted`)다.
5. 고치지 않아도 된다고(`skip`) 판단했으면 참고(`not_a_problem`)다.
6. 고칠 것으로(`fix`) 판단했거나 판단하지 않은 결과는 위 표의 규칙이 정한 자리 그대로다.

단계가 적은 문제는 틀림으로 끝난 것만 참고다. 테스트 코드에 있는 문제도 기본 목록에 둔다.

<a id="compiler-version-and-tidy-up"></a>

**저장소와 다른 컴파일러 판**(`compiler_version_differs`, [A163](DECISIONS.md)).

- 같은 작업에 두 판을 적은 정적 분석 공백 한 줄이 있고, 그 줄이 있는 작업의 진단만 접는다.
- 공백 표에서 그 줄의 종류는 "저장소와 다른 컴파일러 판", 사유 칸은 "저장소는 TypeScript 5.8, 검사는 6.0"이다. 두 판은 줄의 대상(`tsc.m01 · TypeScript 5.8 · 6.0`)에서 읽어 그린다. 저장하는 값은 바뀌지 않는다.
- 저장소의 컴파일러는 내지 않을 수 있는 진단이다.
- 저장소의 범위가 검사한 판을 허용하면(`>=5`, `^5 \|\| ^6`, `*`, `latest`) 접지 않는다.
- type-aware ESLint는 접지 않는다.
- 판을 읽는 규칙은 [저장소와 다른 컴파일러 판](ANALYZERS.md#의존성-공백)에 있다.

**코드 정리**(`tidy_up`, [A161](DECISIONS.md)).

- 접는 것: ESLint `meta.type`의 `suggestion`·`layout`, clippy `style`·`complexity`·`pedantic`, rustc `nonstandard-style`, Staticcheck `S`·`ST`·`QF`, pycodestyle `E`·`W`(`E9` 제외), gofmt, rustdoc, 그리고 모든 도구의 쓰지 않는 지역 변수·인자·import.
- 남는 것: 쓰지 않는 코드(`U1000`, `dead_code`). 보안 계열 규칙(`injection`, `security_weakness`)과 보안 범주 발견의 결과는 도구 분류와 관계없이 남는다.
- CODEYE 심각도 표는 이 구분을 바꾸지 않는다.
- 생성기 36 리비전은 이 이유를 갖지 않고 저장된 등급 그대로 읽는다.
- 분류표는 [결함과 코드 정리](ANALYZERS.md#결함과-코드-정리)에 있다.

**오탐 목록**(`NoisyRules`)은 규칙의 설계 때문에 기본 목록에서 틀린 결과가 맞은 결과보다 훨씬 많다고 잰 규칙만 담는다. 한 프로젝트 사정으로 넣지 않는다. 항목마다 이유와 측정을 적고, 기본 목록을 다시 잴 때마다 목록을 다시 본다.

| 규칙 | 이유 | 측정 |
|---|---|---|
| ESLint·typed ESLint `no-control-regex` | 정규식의 제어 문자를 모두 보고한다. 제어 문자를 찾는 코드는 대개 일부러 그렇게 쓴다(입력 걸러내기, 터미널 출력 처리). | 소유자 프로젝트 여섯 개의 기본 목록에서 판정한 7건이 모두 틀림([평가 결과](EVALUATION-RESULTS.md)) |
| `any.opengrep`의 모든 규칙(`codeye-taint` 팩에 더하는 규칙도 모두 포함, [A192](DECISIONS.md)) | 한 파일 안에서 요청 입력이 위험한 호출에 닿는 흐름만 본다. 값을 미리 검사하거나 고정한 값이거나 요청이 아닌 곳(git 출력, 검증한 설정, 디렉터리 훑기)에서 온 값을 흐름으로 보고하는 일이 잦다. | [Opengrep 규칙 측정](ANALYZERS.md#opengrep-규칙-측정), [평가 결과](EVALUATION-RESULTS.md) |

테스트·예제 코드의 Opengrep 결과는 먼저 `test_or_example_code`다(이유는 위에서 아래 순서로 하나만 정한다). 참고로 간 Opengrep 결과도 진단·관찰·심각도를 그대로 갖고 `reference_by_reason`·`reference_by_area`에 센다. AI 코드 검토의 다시 확인이 지지해도 참고에서 올리지 않는다([A192](DECISIONS.md)). 분석 단계가 확인한 결과만 [기본 목록으로 올라간다](#stage-judgement).

ruff `B023`(반복문 변수 캡처)는 목록에 넣지 않는다. 저장소가 flake8-bugbear를 켜지 않았으면 이미 참고에 간다. ruff 설정이 없으면 `extra_check`, 설정이 `B`를 고르지 않으면 `repository_turned_off`다.

**도구 자신의 확신도.** bandit은 결과마다 등급 `issue_severity`와 확신도 `issue_confidence`를 매긴다. 워커는 작업 표지 `tool_settings`가 있을 때 확신도를 관찰의 `raw_confidence`로 싣는다. 보고서는 생성기 36부터 이 값을 표시 등급에만 읽는다. CODEYE가 정하는 bandit 결과의 심각도는 bandit 자신의 등급을 넘지 않는다([분석기](ANALYZERS.md#기본-심각도)).

**테스트·예제 코드**는 경로만 보는 규칙 하나 `record.ResultPathClass`가 정한다. 다음 경로가 들어간다.

- 후보 검토와 기본 심각도에 쓰는 `record.PathClass`가 정하는 경로 전부: 테스트·예제·벤치마크·생성·외부 코드
- 어느 깊이에서든 fixtures·testdata·tests·`__tests__`·e2e·mocks 디렉터리
- 소스 트리 표지(src·lib·main·internal·pkg·app·cmd·include·source) 밖의 test·spec·examples·samples·demo·benchmarks 디렉터리
- `conftest.py`·`test_*`·`*_test.*`·`*-test.*`·`*_smoke.*`·`*.test.*`·`*.spec.*`·`*Test.java` 같은 이름
- 테스트 지원 파일 이름([A193](DECISIONS.md)). 확장자를 뺀 이름이 `fixture`·`fixtures`·`mock`·`mocks`이거나 `-`·`_`·`.` 뒤에 그 낱말로 끝나는 파일이다.
  - 해당: `list-view-fixture.ts`·`user_fixtures.py`·`api.mock.ts`·`client_mock.go`·`data.fixture.json`
  - 해당 없음: `mockingbird.ts`·`hammock.ts`·`fixtureless.ts`·`UserFixture.ts`, `mock_x.go` 같은 앞붙임, stub·fake·dummy·sample
- 생성 파일 이름: `.pb.go`·`_pb2.py`·`.min.js`·`_generated.` 등

`record.PathClass`는 그대로 두므로 검증 대상과 기본 심각도는 바뀌지 않는다. 이전 리비전의 화면은 그 리비전이 저장한 값과 출력 쪽의 고정 사본(`secondaryPath`)을 쓴다.

**저장소 설정 기록.** 워커는 스냅샷에 포함된 설정 파일을 실행하지 않고 자료로 읽어 결과 manifest의 `tool_settings`에 싣는다([분석기](ANALYZERS.md#저장소-설정-기록)). 대상은 pyproject.toml, ruff.toml, setup.cfg, mypy.ini, pyrightconfig.json, package.json, Cargo.toml, 루트의 `.gitleaks.toml`·`.gitleaksignore`, `.golangci.*`, ESLint 설정이다. 보고서는 이 기록을 표시 등급에만 쓴다.

**설정이 켠 검사를 따른다**([A177](DECISIONS.md)). type-aware ESLint·mypy·pyright는 설정 파일이 있다는 것만으로 그 검사를 돌린다고 보지 않는다. 타입 정보를 쓰지 않는 ESLint 규칙(`javascript.eslint`)과 Staticcheck·go vet의 결과는 저장소 설정으로 등급을 나누지 않는다.

- 기록이 옵션 판(`edition: 2`)이면 위 표의 옵션 규칙을 쓴다. 판이 없는 기록(이전 노드)은 설정이 있는지만 본다.
- typed ESLint는 결과에 적용되는 ESLint 설정 하나라도 type-checked 규칙의 표지를 보여야 기본 목록이다. 표지는 타입 정보 `parserOptions.project`·`projectService`와 type-checked preset 이름이다. 공유 설정 패키지 안에서 켠 것은 보이지 않아 추가 검사로 접힌다.
- mypy는 파일 위 가장 가까운 설정을 mypy의 순서로 하나 고르고 그 모듈에 맞는 절까지 적용한다. 순서는 `mypy.ini`, `.mypy.ini`, `pyproject.toml`, `setup.cfg`다. 한도를 넘거나 값이 틀려 읽지 못한 설정(`undecided`)이나 너무 깊은 경로처럼 정할 수 없으면 설정이 없는 것처럼 추가 검사다. 더 먼 설정이 대신하지 않는다.
- pyright 설정을 읽지 못하면(`undecided`) 그 아래 pyright 결과도 추가 검사다. 한 도구의 설정을 읽지 못해도 같은 파일의 다른 도구 설정은 그대로 쓴다.
- 관찰의 `extra_option`은 생성할 때 등급에만 쓰고 보고서에 저장하지 않는다. 같은 입력이면 같은 보고서라 생성기 판은 그대로다.
- 비밀값 선별, 모델 입력 보류, 비밀정보 탐지 결과는 이 기록을 읽지 않으며 저장소의 허용 목록이 그것을 느슨하게 하지 않는다.
- 기록이 없는 실행(이전 워커)에서는 설정을 보는 규칙을 적용하지 않고 결과는 기본 목록에 남는다.
- 기록이 manifest와 맞지 않으면 한계 `result_manifest_rejected:tool_settings_mismatch`를 남기고 기록 없이 만든다.

**영역별 수(`summary.areas`).** 숨김 판정이 아닌 발견과 구조 지표 관찰을 한 번씩 센다.

| 결과 | 세는 곳 |
|---|---|
| 참고 | `reference`. 이유별 수는 `reference_by_reason`, 영역별 수는 `reference_by_area` |
| AI 코드 검토 절의 발견 | `code_review` |
| 도구 발견 | 첫 관찰의 영역. 비밀정보 작업이면 `secrets`, 의존성 규칙 분석기면 `structure`, 그 밖은 `static_analysis` |
| 구조 지표 | 중복(`duplicated_lines`)이면 `duplication`, 아니면 `structure` |

- `gaps`는 모든 출력이 보이는 분석 공백의 수 하나다.
- AI 코드 검토가 실행되지 않은 실행에서 그 사실만 말하는 공백(AI 코드 검토 절의 공백, `model_not_performed`, `overlap_not_assessed`)은 세지 않는다. AI 코드 검토의 칸과 줄이 그 사실을 말한다.
- 화면의 첫 줄, 내보낸 HTML·Markdown, PR 결과 댓글이 이 수를 그대로 쓴다. 다시 세지 않는다.
- 분석 범위의 한계 줄("분석 공백이 N건 있습니다."), 검토 범위와 집계의 문장, 분석 종류별 상태 표, 요약·전체 배치의 분석 공백 절도 같은 수다.
- 뺀 공백은 요약 문장 한 줄("AI 코드 검토를 실행하지 않아 생긴 공백 N건은 분석 공백 절에 따로 있습니다.")과 분석 공백 절의 접힌 표로 남는다.
- 읽기 검증은 저장된 등급과 공백으로 다시 세어 같은지만 본다.

**영역마다 수 하나.** 한 영역의 수는 어디서나 같은 저장된 기본 목록의 수다.

| 자리 | 보이는 것 |
|---|---|
| 제목 옆 칸 | 영역별 기본 목록 수와 분석 공백 수. AI 코드 검토가 실행되지 않았으면 0이 아니라 "—" |
| 왼쪽 목록 | 절 옆에 같은 수. 구조·중복 절은 "구조 · 중복"(예: 13 · 34), AI 코드 검토가 실행되지 않았으면 "—" |
| 주요 분석 결과 표 | 영역마다 한 줄("기본 목록 N건 · 참고 M건"). 환경·문서·기존 테스트 줄은 그대로, 분석 공백 줄은 공백 수 |
| 각 절의 첫 줄 | "기본 목록 N건 · 참고 M건". 구조·중복 절은 "구조: … · 중복: …" |

참고 수는 각 절에서 두 번째 수로만 보인다. 구조·비밀정보 절의 작업·측정·탐지 집계 표와 첫 화면의 작업 수·주요 진단 수 줄은 그리지 않는다. 정적 분석 절에서 도구가 낸 모든 기록은 "도구가 낸 원본 기록 N건 보기"로 접힌다.

AI 코드 검토가 실행되지 않았으면 그 절의 첫 줄은 상태 한 줄이다.

- AI 검토를 요청하지 않은 실행(생성기 39부터): 모델이 없으면 "요청하지 않음 · 모델 없음", 아니면 "요청하지 않음"
- 그 밖에 모델이 없으면 "실행 안 함 · 모델 없음". 필수 검토 작업이 `model_not_configured`이고 보낸 호출이 없는 경우다.
- 결과를 받지 못했으면 "실행 안 함 · 받은 결과 없음"
- 그 밖은 "실행 안 함"
- 조사 요청 수와 "AI 코드 검토 결과가 없습니다."는 그리지 않는다. 그 문장은 검토가 실행되고 찾은 것이 없을 때만 쓴다. 내보내기는 실행 기록만 그 아래에 접는다.
- 분석 종류별 상태 표의 AI 행과 AI 절의 상태 표시도 단계 상태(예: 일부만 완료) 대신 같은 낱말("– 실행 안 함 · 모델 없음")을 보인다.
- 검토 범위와 집계는 "AI 검토를 하지 못했습니다."를 한 번만 쓴다.
- 분석 공백 절은 그 사실만 말하는 공백을 "AI 코드 검토를 실행하지 않아 생긴 공백 N건"으로 따로 접는다.

**보낸 호출만 호출이다.** 요청 digest(`request_sha256`)가 있는 호출만 보낸 호출이다. 모델이 없거나 앞선 공급자 실패로 보내지 않은 기록에는 digest가 없다. 생성기 36부터 AI 절의 호출 줄, 분석 종류별 상태 표의 "모델 호출", 모듈별 검토 장부의 호출 수는 보낸 호출을 세고, 보낸 호출이 없으면 요청 크기 합계를 보이지 않는다. 실행 기록의 호출 목록은 보내지 않은 기록을 "보내지 않은 요청"으로 적는다. 저장된 `code_review.calls`·`request_bytes`와 장부의 `calls_used`·`request_bytes_sent`는 그대로이고 뜻도 같다(기록의 수와 합). 결정: [A165](DECISIONS.md).

**비밀정보 절의 AI 문장.** 생성기 36부터 AI 입력에 관한 문장 `secrets.model_input`은 두 경우에만 보인다. 예는 "AI에 보내기 전에 검사했고 뺀 파일은 없습니다."다.

- 소스를 모델에 보낸 실행. AI 검토가 실행됐거나 보낸 호출이 있는 경우다.
- 모델이 있는 검토를 탐지 실패가 막은 실행

그 밖의 실행에서 비밀정보 절은 AI를 말하지 않는다. 기본 목록이 비고 참고에 탐지가 있으면 탐지 위치 아래는 "기본 목록에 탐지가 없습니다. 참고 N건은 아래에 있습니다."이다. 일부 작업만 끝났으면 "검사한 범위에서 …"로 시작한다. 요약 배치의 탐지 표도 경로가 아니라 저장된 등급으로 기본 목록과 참고를 나눈다.

**화면.** 제목 옆 칸 아래 접힌 **참고 N** 줄을 펼치면 이유별 수가 나온다. 발견 목록은 기본 목록을 심각도 순으로 펼치고, 참고 발견을 이유별로, 판정으로 숨긴 발견을 따로 접는다. 정적 분석 절의 언어별 규칙 표는 기본 목록의 진단만 보이고 참고 진단을 "참고로 접은 진단"으로 접는다. 비밀정보 절의 탐지 표는 기본 목록의 탐지만 보이고 참고 탐지를 이유별로 접는다. 구조·중복 절의 복잡도 표는 기본 목록을 먼저 보이고 참고를 접는다. AI 표시는 AI 항목에만 붙는다. 도구 행에는 AI 판단 칩이 없다. 생성기 35까지의 리비전은 발견·심각도·문제 아님 수와 모든 발견 목록을 이전처럼 보인다.

**같은 진단 묶기.** 발견 목록의 기본 목록에서 도구·규칙·메시지가 같은 도구 결과는 한 줄로 묶고 "같은 진단 N곳"을 펼치면 위치가 나온다. 목록 머리는 결과 수와 줄 수를 함께 적는다("기본 목록 N건 · 같은 진단을 묶어 M줄"). 영역별 수와 품질 기준은 줄이 아니라 결과를 센다([평가 결과](EVALUATION-RESULTS.md)의 판정도 결과 단위다). 코드 미포함 내보내기는 메시지를 싣지 않으므로 묶지 않는다.

**먼저 확인할 항목**(생성기 36부터)은 모든 영역의 기본 목록에서 고른다.

- 들어가는 것: 숨김 판정이 아니고 참고가 아닌 결과. AI 항목은 재현됨·문제 의심만.
- 빼는 것: 심각도 `info`(그 수는 메모 `actions_info`로 적는다: "심각도 ‘정보’ N건은 아래 목록에 있습니다."). 테스트·예제 코드의 결과는 이미 참고다.
- 순서: 심각도, 같은 심각도에서는 판단(재현됨, 문제 의심, 도구 결과) 순. 도구 결과는 도구·규칙마다 하나만 두고 10건(`OpeningFirstMax`)까지다.
- 첫 문장은 "기본 목록에서 심각도가 높은 결과 N건입니다."이고, 없으면 "기본 목록에 먼저 볼 결과가 없습니다."다. 이 문장은 모든 분석 작업과 요청된 AI 코드 검토가 끝났을 때만 쓴다. 일부만 끝났으면 "분석한 범위에서 …", 하나도 끝나지 않았으면 그 상태를 쓴다(아래 [빈 상태](#빈-상태)). AI 코드 검토에 대한 문장은 두지 않는다. 그 사실은 AI 칸과 절이 말한다. 분석 범위의 한계 줄에서도 모델 실행 상태 메모를 뺀다.
- 도구 결과의 칸은 판단 자리에 "도구"를 적고, 도구 발견의 틀 문장(조건·영향·개선 방향)을 싣지 않는다. 링크는 "결과 자세히 보기"다.
- 도구 진단 접기는 AI 검토가 진단을 분류한 실행에만 남는다. 그 분류와 이유를 보이는 자리이고 도구 진단을 다시 세는 자리가 아니다.
- 결론: 먼저 확인할 항목이 있으면 "확인할 항목 없음"이 아니라 "확인할 항목 있음"이다. "보류"는 그대로 보류다.
- PR 변경 줄 댓글은 저장된 목록의 AI 항목만 싣는다. 도구 결과는 이미 도구가 보고한 자리에 있다.
- 정보 등급 여부는 저장된 심각도로 정하고 서술은 보지 않는다.

**이름으로 뺀 비밀정보 파일.** 비밀 파일 정책이나 인증정보 디렉터리 규칙으로 스냅샷에서 빠진 파일은 소스 확보가 비밀정보 분석기로 검사하고, 분석기 envelope의 `secret_named_files`가 그 결과를 싣는다([A159](DECISIONS.md)). 생성기는 이를 이렇게 옮긴다.

- 탐지된 파일(`flagged`)의 보고는 `secrets.withheld_detections`(작업, 경로, 규칙, 줄)가 된다. 값은 어디에도 없다. 관찰이 없는 비밀정보 탐지이며 기본 목록에 들어 비밀정보 영역의 수, 먼저 확인할 항목의 비밀정보 메모, 절의 탐지·파일 수에 센다. 탐지 표에는 같은 행으로 "스냅샷 밖 파일" 표시와 함께 놓인다.
- 검사하지 못한 파일(`not_scanned`)은 `secrets.not_scanned_files`에 정렬해 싣고, 비밀정보 절이 "비밀정보 검사 밖의 파일 N개: 경로"로 한 줄에 말한다. 비밀정보 작업이 목록을 싣지 않았으면(이전 워커, 실패한 작업) 스냅샷에서 뺀 경로 전부가 검사 밖이다.
- 깨끗한 파일(`clean`)은 보고서에 나오지 않는다.

## 분석 범위와 한계

| `coverage` 필드 | 내용 |
|---|---|
| `scope_mode` | `full` 또는 `paths` |
| `inventory_files` | snapshot manifest에 포함된 파일 수(언어 무관) |
| `tool_processed_files` | 분석기 task가 모두 처리 파일 수를 알려 줄 때만 숫자다. 처리 경로를 모두 기록했으면 경로 합집합 크기(여러 도구가 읽은 파일을 한 번만 셈), 아니면 합이다. 모르면 null이며 0이 아니다. |
| `llm_exposed_files` | 모델에 보낸 파일 수. 검토 task가 계획되지 않았으면 0, 계산할 수 없으면 null(미확인)이다. |
| `test_status` | 기존 테스트의 확인된 실행 상태. [테스트 결과](#테스트-결과) |
| `notes` | 해석 메모 코드: `inventory_counts_all_included_files`, `tests_not_planned`, `tool_processed_files_unknown`, `tool_reported_zero_is_not_clean`(도구가 0건을 보고한 것은 결함 없음이 아니다), `pull_request_change_only`(PR을 단계로 분석해 변경과 관련된 것만 봄), `pull_request_focus`(pull request 실행은 변경 파일을 먼저 검토했다, [pull request 보고서](#pull-request-보고서)) |
| `ai_review`, `review_calls` | [AI 검토 상태](#ai-검토-상태) |
| `tools` | 분석기 task마다 한 행 |

- 도구 행은 task key, 분석기 ID, 도구 버전, exit class, 부분 파싱 여부, 범위·처리·제외·미목록 파일 수, 패키지 상태별 수, stderr 실패·분석기 오류 수, 행별 한계를 담는다.
- 공백 종류는 화면 `web/src/locales/report-ko.ts`와 Go 렌더러 `messages_ko.go`에 모두 한국어 이름이 있다. 빌더가 낼 수 있는 공백 코드에 이름이 없으면 시험이 실패한다: `TestEveryGapCodeHasKoreanLabel`, 웹의 `gapLabels.test.tsx`. 코드가 낱말 자리에 그대로 보이지 않는다.
- Go toolchain 판(생성기 38부터, [A166](DECISIONS.md)). `toolchain_unavailable`로 끝난 Go 작업이 기록한 go 명령 오류에서 두 판을 읽으면 그 공백 항목이 `toolchain`(`required`, `node`)을 싣는다.
  - 오류 예: `go.mod requires go >= 1.27.5 (running go 1.27.4; GOTOOLCHAIN=local)`
  - 이때 사유 칸은 "모듈이 요구하는 Go는 1.27.5, 노드의 Go는 1.27.4입니다"다.
  - 두 판을 읽지 못하면 사유는 기본 문장 "노드의 toolchain이 없거나 모듈 요구보다 낮아 실행하지 못함"이다.
  - 생성기 37 이하 리비전은 이 필드가 없고, 있으면 검증이 거부한다.
  - go vet과 Staticcheck가 이 필드를 얻는다. errcheck는 `errcheck_packages_unavailable`로 끝나 해당하지 않는다. 의존성 받기(`deps.go`)와 Rust toolchain 사유는 판을 기록하지 않아 기본 문장이다.
- 성공한 분석기 task가 일부 단위를 빼고 분석했으면 정적 분석 공백이 단위마다 한 줄 생긴다. 필드는 `coverage.units_not_analyzed`이고, Go 분석기의 [두 번째 실행](ANALYZERS.md#타입-오류-패키지를-뺀-두-번째-실행)이 이 필드를 쓴다.
  - 코드는 패키지 전체를 뺐으면 `packages_not_analyzed`, 그 테스트 파일만 뺐으면 `package_tests_not_analyzed`다.
  - `subject`는 `작업 key · 디렉터리`, `detail`은 사유(`failed_typecheck`, `imports_failed_package`, `tests_failed_typecheck`)다.
  - 이 공백은 판정 규칙을 바꾸지 않는다.
- Markdown·HTML의 도구 표는 단위 상태(패키지 상태별 수, "분석 완료, 진단 있음: 2"처럼 문구와 수)와 한계를 문구로 보인다.
- 분석 종류별 절의 정적 분석·구조 지표 행과 웹 화면의 같은 행은 이 둘을 **범위 단위와 한계** 접힘에 문구와 코드로 모은다. 두 번 말하지 않도록 행의 사유와 같은 한계, 그 행의 줄에 이미 쓴 `format_input_limit`·`functions_measured`·제외 디렉터리 수·`no_file_reached_clone_thresholds`는 뺀다.
- 처리 경로(`processed_paths`)는 성공·수락된 task의 경로만 싣고, 비교가 사라진 발견의 위치를 다시 검사했는지 판단할 때 쓴다.
- 규칙 문맥(`rule_context`: 규칙 팩·버전·선택·저장소 설정 처리·소스 안 억제 처리)의 정의와 분석기별 값은 [분석기](ANALYZERS.md)에 있다.

**크기·모듈 한도로 뺀 것.**

- 보고서 한계에는 파일 크기로 제외한 개수가, 분석 공백의 환경 항목에는 제외한 각 파일의 경로가 나온다.
- 파일별 크기 제외는 시도 결과·보고서 상태·품질 판정을 바꾸지 않는다. 개별 경로와 크기는 산출물의 스냅샷 파일 목록(`source_manifest`)에 있다.
- 정적 분석 항목에는 검사기 이름과 검사하지 못한 각 모듈 경로가 나온다.
- 의존성 준비에서 빠진 모듈은 환경 항목, 테스트 계획에서 빠진 모듈은 보고서 항목에 나온다.
- 세 목록은 실행 횟수와 성공한 필수 작업 수에 더하지 않는다.

### 테스트 결과

종합의 **기존 테스트** 표에서 실행기별 통과·실패·건너뜀과 실패한 케이스를 확인한다. 구조화된 결과를 기록한 실행은 명령의 종료 상태와 개별 테스트 결과를 함께 보여준다. 위치를 확인한 실패는 실제 파일과 줄로 연결한다. 코드 미포함 내보내기는 개별 케이스 이름을 생략하고 집계를 남긴다.

문서 대조에서는 인용한 테스트 근거 안에 이번 실행이 확인한 케이스의 줄이 있을 때 **인용한 테스트의 실행 결과**를 표시한다. 전체 스위트가 통과했더라도 위치가 연결되지 않은 기능에는 통과 판정을 붙이지 않는다.

프로필이 `with-tests`인 보고서는 종합의 **기존 테스트** 행에서 실행 결과로 이동한다. 표에서 테스트 종류와 모듈, 성공·실패·미실행 상태, 기록한 종료 코드와 사유를 확인한다. 문서나 코드 분석에서 인용한 테스트는 테스트 실행 집계와 별개로 읽는다.

빌더는 접수한 테스트 작업과 결과 manifest의 `test.run`을 대조한다. 정상 종료와 정리가 확인된 실행 중 접수 상태가 성공이고 종료 코드가 0이면 해당 작업은 통과다. 접수 상태가 실패이고 종료 코드가 양수거나 구조화된 결과에서 실패한 케이스를 확인했으면 실패다. `no_tests_executed`는 미실행으로 분류한다. 확인된 실패가 하나라도 있으면 `coverage.test_status`는 `failed`다. 모두 통과하면 `passed`, 일부만 통과하면 `partial`, 확인된 통과·실패가 없으면 `not_run`이다. 정책·도구·격리로 검사하지 못한 사유는 작업 행에 남는다.

빌더 18부터 완료된 Go stdout의 실패 이벤트와 고정 스냅샷의 테스트 선언을 대조한 뒤 실행별 `executions[].go_test_failures`에 최대 64개를 저장한다. 각 항목은 `name`, 스냅샷 상대 `path`, 선언 `line`을 담는다. 이름과 선언 위치를 확인할 수 없는 명령 실패에도 작업 상태와 종료 코드는 남는다. 실패 로그 문장과 패키지명은 발췌와 모델 요청에서 제외한다. 코드 미포함 내보내기에는 이름을 생략하고 경로·줄·실행 상태를 보존한다. 실패 위치를 추가로 수락해도 테스트 상태나 발견 집계는 같다. [실행과 근거 수집](EXECUTION.md#기존-테스트-실행)

### 빈 상태

도구 결과가 없다는 문장은 그 검사의 작업 상태로 고른다. 실행이 만들지 않은 깨끗한 결과를 말하지 않는다.

- 모든 작업이 끝났으면 그대로 쓴다("찾은 비밀정보가 없습니다.").
- 일부만 끝났으면 "검사한 범위에서 …"로 한정한다.
- 하나도 끝나지 않았으면 상태 하나를 쓴다. 진행 중·실패·취소·미지원·미실행 순으로 앞선 것이다("검사 중입니다.", "검사하지 못했습니다.", "검사를 취소했습니다.", "이 검사는 지원하지 않습니다.", "검사하지 않았습니다.").
- 끝난 작업은 성공했고 결과가 보고서에 들어온 작업이다. 작업이 없으면 미실행이다.
- 비밀정보 절, 정적 분석의 기본 목록과 발견 목록, 먼저 확인할 항목, PR 댓글, 이전 평면 배치의 발견·진단에 쓴다. 먼저 확인할 항목과 PR 댓글은 모든 분석 작업과 요청된 AI 코드 검토를 함께 본다. AI 코드 검토 발견이 없다는 문장은 AI 검토 상태로 고른다. 실행되지 않은 AI 코드 검토는 발견이 없다는 문장 대신 상태 한 줄을 쓴다([영역마다 수 하나](#기본-목록과-참고)).
- 비밀정보 절에서 기본 목록이 비고 참고에만 탐지가 있으면 없다는 문장 대신 참고가 아래에 있다고 쓴다.

### 한계 코드

- `limitations`와 `notes`는 코드만 저장한다.
- 사유·한계·도구 행의 단위 코드의 한국어 문구는 하나의 [코드 문구 목록](../internal/report/reportui/code_labels_ko.json)에 있고, Go 렌더러(Markdown·HTML)와 웹 화면이 같은 파일을 읽는다([A72](DECISIONS.md)).
- 목록이 담는 것:
  - `reasons`: 작업 사유·한계
  - `model_reasons`: `reasons` 뒤에 찾는 AI 검토 역할 수준의 사유
  - `units`: 도구 행의 단위 카운터 키. 문구가 없으면 `reasons`의 문구를 쓴다.
  - `upstream`: `upstream_<역할>_<상태>`처럼 부분으로 만든 코드
- 분석기·검토가 낼 수 있는 코드에 문구가 없으면 시험이 실패한다([TC-329](TESTING.md)).
- 문구가 없는 코드는 여전히 그대로 보인다.
- 웹 화면(실행 화면과 보고서)은 일부 코드의 문구 뒤에 사용자가 어디서 조치하는지 알리는 웹 전용 힌트(`stages.reasonHints`)를 " — "로 붙이고, 내보내기는 붙이지 않는다.
- 코드 뒤에 `:` 상세가 오면 문구 뒤 괄호에 붙는다(`static_analysis_gap:go` → "… (go)", Go와 웹이 같다). 상세가 목록에 있는 코드면 코드 대신 그 문구를 잇는다(`stage_held_without_pictures:model_request_refused` → "… (참고). 이유: 모델 서버가 요청을 받지 않음 …"). 잇는 말은 목록의 `detail`이다.
- 발견 항목의 한계에 든 코드도 같은 문구로 보이고 저장된 문장은 그대로 보인다.
- 문구는 일어난 일을 한 문장으로 쓰고 끝에 상태 낱말 하나를 괄호로 붙인다. 낱말은 참고·실패·시간 초과·미지원·미실행·취소·정책 제외·설정 오류·미확인·미검토·일부만 검토·분석 공백(그리고 원문 없음·찾지 못함·제외)이다. "결함 아님"·"0건 통과 아님" 같은 부정 설명은 붙이지 않고, 실패·미지원·미실행·미검토는 상태 낱말로 구별해 성공처럼 쓰지 않는다([A164](DECISIONS.md)).
- Markdown은 문구 뒤에 코드를 코드 범위로, HTML과 웹은 문구에 코드를 `title`로 붙이고(웹의 접힌 목록은 작은 코드도 함께) 보인다.
- 문구는 표시에만 쓰이고 저장 본문에 들지 않으므로 builder 버전과 무관하다. 렌더링은 요청 시점에 하므로 이미 게시된 리비전에도 지금 문구가 적용된다.
- 문구는 명사형("~함·~않음 (뜻)") 한 말투로 쓴다.
- 두 맥락에서 쓰이는 코드(`workspace_drift`, `snapshot_integrity_failed`, `lockfile_outdated`, `manifest_invalid`, `dependency_unavailable`)는 어느 맥락에서나 맞는 중립 문구다.
- 화면 안내(명령형)는 목록에 넣지 않고 웹 전용 힌트로 둔다.
- 설정 키(`agent.dependencies.go_proxy` 등)는 내보내기 독자에게도 도움이 되므로 문구에 남긴다.
- Go 패키지 그래프의 한계(`graph.limit.*`)와 검토 장부의 줄 사유(`ledger.line_reason.*`)는 해당 절에서만 나오므로 각자의 문구 맵을 쓴다.

- **빠짐을 막는 시험.** Go 시험([TC-329](TESTING.md))이 `internal/worker`·`internal/domain`·`internal/report`의 비테스트 소스를 AST로 읽어, 사유·한계·카운터 키가 선언되는 자리에서 코드를 모은다.
  - `Reason`·`Lim`·`Unit`·`Package`·`TU` 등으로 시작하는 상수
  - `Reason`·`Limitations` 필드
  - 한계 목록에 대한 대입·append·보조 함수 호출, 사유를 받는 호출
  - `Units`·`Packages`의 키
- 각 코드는 문구가 있거나 이유를 적은 제외 목록에 있어야 하고, 쓰이지 않는 제외 항목도 실패한다.
- 제외 목록에는 보고서 독자에게 문구 없이 나올 수 없다고 코드에서 확인한 것만 둔다. 내부 처리기 오류, 호출 기록의 `output_errors`에만 남는 코드, `PublicLimitations`가 거르는 탐색 기록, 어느 분석기도 내지 않는 상수, 단위 이름 같은 명사가 그렇다.
- 이 시험이 보지 못하는 것은 부분으로 만든 코드, 보조 함수가 돌려주는 리터럴, 변수를 거친 값이다. `upstream_*`는 틀로 처리한다.
- 그래서 저장된 예시 보고서와 관찰 문서(`examples/report*.json`, `observations-*.json`)의 한계·사유·단위에도 문구가 있어야 한다.
- 웹은 같은 파일을 가져오는지, 맵이 사본이 아닌지, 같은 저장 예시를 읽는지 시험한다.

주요 보고서 수준 코드는 다음과 같다. 분석기·검토 단계가 더하는 코드는 해당 문서에 있다.

| 코드 | 뜻 |
|---|---|
| `ai_review_not_performed`, `ai_review_partial` | 필수 AI 검토가 수행·검증되지 않았거나 일부만 검증됐다. |
| `review_verification_incomplete` | 검증 task가 일부 후보만 판정하고 끝났다. 수락한 판정은 발견에 싣고 나머지 후보는 사유와 함께 미검토로 남겼다. |
| `review_candidate_omitted`, `interpretation_items_omitted`, `document_items_omitted`, `environment_notes_omitted` | 형식 복구 뒤에도 규칙을 통과하지 못한 모델 출력 항목을 뺐다. 각각 AI 코드 검토·문서·환경 절의 분석 공백으로도 보인다. |
| `result_manifest_unavailable`, `result_manifest_rejected:<사유>` | 결과 manifest가 없거나 거부돼 DB task 행만 보여준다. |
| `required_task_not_succeeded` | 성공하지 않은 필수 task가 있다. AI 검토를 요청하지 않은 실행의 검토 task는 세지 않는다. |
| `analysis_artifact_missing:<task>`, `artifact_rejected:<task>` | 분석 산출물을 읽지 못했거나 검증에 실패해 그 task 결과를 뺐다. |
| `unrecognized_artifact:<task>` | decoder가 없는 JSON 산출물이 있다(결과에 반영하지 않음). |
| `task_not_in_result_manifest:<task>`, `artifact_status_differs_from_accepted_task:<task>` | manifest와 DB 행이 어긋나 DB 행을 따랐다. |
| `static_analysis_gap:<생태계>` | 범위에 그 언어 소스가 있으나 노드에 분석기가 없다. |
| `static_analysis_not_planned` | 범위에 지원 언어 소스가 없어 분석기 task를 계획하지 않았다. |
| `cleanup_uncertain` | 하위 프로세스 정리를 확인하지 못했다. 작업을 모두 마친 run은 정리 확인을 기다리는 동안(`recovery_required`) 이 한계와 함께 바로 게시되고, 확인 뒤에 게시돼도 결과 manifest가 확인하지 못한 정리를 적고 있으면 한계가 남는다. manifest가 정리를 확인했다고 적었으면 게시는 확인 뒤로 미뤄지고 이 한계 없이 게시된다(A140). |
| `controller_holds_no_snapshot_bytes` | 고정 snapshot에서 수집한 표시용 코드 발췌를 사용할 수 없다. 이전 워커에서 생성했거나 읽을 수 있는 위치가 없는 보고서에 표시한다. |
| `source_excerpts_unreadable:<이유>` | 관리 서버가 이 시도의 표시용 발췌 묶음을 읽지 못해 보고서에 원문이 없다. `edition_unknown`은 워커가 관리 서버보다 새 배포판이라는 뜻이다([근거 발췌](#근거-발췌와-문서-대조)). |
| `review_evidence_excerpt_missing` | 생성기 28부터, AI 검토 발견의 인용 일부가 원문 없이 위치와 이유(`excerpt_omitted`)만 있다([근거 발췌](#근거-발췌와-문서-대조)). 판정은 그대로다. |
| `required_tests_not_performed` | `with-tests`가 요청한 테스트 일부 또는 전체에서 확인된 결과가 없다. |
| `test_execution_unverified` | 성공으로 접수된 테스트 작업의 명령 종료 코드를 확인하지 못했거나 하위 프로세스 정리를 확인하지 못했다. |
| `run_cancelled`, `run_failed` | 실행이 취소·실패했다. |
| `review_records_not_read` | 이전 배포판의 AI 검토로 돌던 실행이라 그 검토의 기록은 읽지 않고 도구 결과만 실었다([이전 방식의 모델 검토](#이전-방식의-모델-검토)). |
| `review_lineage_mismatch:<task>` | 단계 연결 검사로 그 검토 기록을 쓰지 않았다(호출은 남긴다, [AI 검토 상태](#ai-검토-상태)). |
| `model_output_cap_reached` | 모델 호출이 선언한 출력 상한에서 멈췄다. 검토 기록의 한계에서 옮긴다([AI 검토 상태](#ai-검토-상태)). |
| `repository_settings_excluded_files:<n>`, `repository_settings_rules_disabled`, `repository_settings_rejected`, `repository_settings_unavailable` | 저장소 설정 파일이 파일을 제외하거나 규칙을 껐거나, 항목을 거절했거나, PR base의 파일을 읽지 못했다([저장소 설정](#저장소-설정)). |
| `compile_db_generated`, `compile_db_generation_partial`, `compile_db_generation_not_allowed`, `cmake_not_found`, `cmake_generator_not_found`, `make_not_found`, `autoreconf_not_found`, `configure_shell_not_found`, `compile_db_commands_not_static`, `compile_db_dry_run_errors`, `repository_code_executed` 등 | C/C++ [compile DB 생성](ANALYZERS.md#compile-db-생성) 작업(`compile-db`)의 제약. 이 작업은 관찰 envelope를 쓰지 않으므로 builder가 결과 manifest의 그 task 제약 중 `cmake_*`·`compile_db_*`(`compile_db_generator_cmake` 제외)와 `repository_code_executed`를 보고서 한계로 옮긴다. |

**compile DB 생성 작업.** `compile-db` task는 분석기 task가 아니므로 정적 분석 절의 도구 행이 되지 않는다(산출물이 없다는 `result_missing` 공백도 생기지 않는다). 성공하지 않았으면 분석 공백 `compile_db_not_generated`(절 `static_analysis`, `subject` `compile-db`, `detail`은 task 사유)가 생긴다. 이 task가 없는 이전 worker의 기록에서 만든 보고서에는 이 공백이 없다.

### 현재 보고서에 없는 것

- **builder 4 이하 리비전의 탐색 결과.** `env.discover`와 `docs.discover`의 산출물은 `EnvironmentDecoder`([`environment.go`](../internal/report/environment.go))가 attempt·snapshot·probe 실행 기록과 대조해 검증한다. builder 5부터 그 결과가 환경·문서 절이 되지만, 이전 리비전은 다시 빌드하지 않으므로 산출물 행과 task 상태·사유로만 보인다. 관찰·발견·도구 행에 더하지 않는 것은 같다.
- **원본 파일 전체.** 인용 위치와 저장한 발췌를 표시한다. 발췌가 없는 이전 리비전은 위치를 표시한다.
- **결함 영역별 절.** 절은 분석 종류(환경·문서·정적 분석·구조·중복·비밀정보·AI 코드 검토)로 나눈다. 발견의 `category`(정확성·동시성 등) 축마다 수행한 검사와 제한을 보여주는 절은 없고, 발견 목록이 category로 묶일 뿐이다.
- **Markdown·HTML의 일부 필드.** 두 형식은 도구 행의 `rule_context`, `hidden_findings`, 현재 판정을 렌더링하지 않는다. 판정은 게시 시점 값만 보인다. JSON과 [비교 응답](#run-비교)에서 읽는다.

### 근거 발췌와 문서 대조

- **원천.** 표시용 발췌는 워커가 크기와 blob SHA-256을 대조한 고정 스냅샷에서 가져온다. 단계가 적은 문제의 위치와 재확인 판정의 위치도 같은 방법으로 발췌한다.
- **건너뛰는 파일.** 워커는 비밀값 탐지 결과가 가리키는 파일, 자격증명 경로나 패턴에 해당하는 파일, 바이너리를 건너뛴다.
  - 자격증명 패턴은 파일 어디에서든 한 번만 걸려도 그 파일의 모든 줄을 싣지 않는다.
  - 모델은 [비밀값이 든 줄을 가린 글](REVIEW.md#가린-줄)을 읽고, 발췌의 패턴(접속 문자열의 `사용자:비밀번호@` 모양, `token = "…"` 등)은 모델 입력 검사보다 넓다. 그래서 모델이 읽고 인용한 파일도 원문 없이 남을 수 있다.
  - 그런 인용은 생성기 31부터 이유 `excerpt_credential_screen`으로 보인다.
- **형식 지정자 URL 예외.** 관리 서버가 발췌 묶음 판 `0.5`를 읽는다고 알리면 비밀번호 자리가 정확히 형식 지정자 하나이거나 빈 `{}`인 URL(`postgres://%s:%s@` 등)은 세지 않는다([보안](SECURITY.md), [결정 A106](DECISIONS.md#보고서)).
  - 형식 지정자는 `%s`·`%v`·`%d`·`%q`와 `%[2]s` 같은 색인형이고 사용자 자리는 무엇이든 된다.
  - 다음은 예외가 아니다. 실제 비밀번호가 그런 모양일 수 있기 때문이다.
    - `{name}`·`$NAME`·`${NAME}`
    - 다른 글자가 붙은 지정자 `%sabc`, 이스케이프한 `%%s`
    - 낱말 `PASSWORD`, `changeme`와 꺾쇠 `<password>`
  - 이 예외는 사용자 정보 URL 패턴 하나에만 적용하고 다른 패턴(`password` 대입 포함)·모델 입력 검사·비밀값 탐지 파일·자격증명 경로 규칙은 그대로이며 검사는 파일 전체 단위다.
  - 도구 원문 검사(`SafeDiagnosticText`)와 경로 검사(`SafePath`)는 이전 패턴을 쓴다.
  - 이전 관리 서버의 묶음 검사는 그런 창을 거절해 묶음 전체를 잃으므로 워커는 관리 서버가 `0.5`를 알릴 때만 이 예외를 쓴다.
- **묶음 검사와 창 크기.** 발췌 묶음 검사(`Check`)는 이전 판의 `omitted`, 모르는 이유, 스냅샷에 없는 파일, 자격증명 경로, 창이 있는 인용, 중복을 거절한다.
  - 도구 진단은 표시 줄 주변 최대 9줄을 저장한다.
  - 모델 인용은 인용의 첫 줄부터 끝까지 최대 50줄을 연속해서 저장한다.
  - 검토 기록 0.7의 인용은 워커가 좁힌 줄 범위(최대 80줄)이므로 대개 인용 전체가 보이고, 더 긴 인용은 앞부분만 보인다.
  - JSON 문자열로 인코딩한 크기가 1,800바이트를 넘기기 전의 마지막 완전한 줄에서 멈춘다.
  - 생성기 18은 검증한 문서 인용의 전체 구간이 최대 40줄·2,000바이트에 맞을 때 마지막 인용 줄까지 저장할 수 있다.
  - 이 문서 전용 창은 `source-excerpts` 산출물 `0.3`의 `kind: document` 항목으로 분리한다.
- **묶음 상한과 판.** 한 시도의 바이트 상한은 384 KiB다(창 하나는 원문 1,800바이트와 경로·줄을 더해 약 2 KB까지).
  - 창 수는 `0.1`~`0.3`이 128개, `0.4`·`0.5`가 512개다.
  - `0.5`는 `0.4`에 `omitted` 목록을 더한 판이다. 창을 받지 못한 발견 인용(경로·blob·첫 줄)과 이유를 적는다.
    - `credential_screen`: 자격증명 검사가 그 파일 전체를 뺌
    - `bundle_limit`: 읽을 수 있었으나 묶음의 바이트·창 수 상한에 자리가 없음
  - 관리 서버가 `0.5`를 알리면 워커는 창에 쓸 바이트에서 8 KiB(약 50개)를 이 목록 몫으로 남긴다. 창의 상한은 그만큼 줄어든다. 목록이 있을 때만 `0.5`로 쓴다.
  - 관리 서버는 claim 응답의 `job.source_excerpt_editions`로 읽을 수 있는 판을 알린다([실행](EXECUTION.md)).
  - 워커는 거기에 `0.4`가 있고 창이 128개를 넘을 때만 `0.4`로 쓰고(문서 창도 담을 수 있다), 그 밖에는 128개 안에서 이전 판으로 쓴다.
  - `0.5`도 관리 서버가 알릴 때만 쓴다.
  - 그래서 이 필드를 보내지 않거나 `0.5`를 모르는 이전 관리 서버도 새 워커의 묶음을 읽고(빠진 인용의 이유는 `excerpt_not_stored`), 이전 워커의 묶음을 읽는 새 관리 서버도 그 인용을 `excerpt_not_stored`로 적는다.
- **읽지 못한 묶음.** 관리 서버가 읽지 못한 묶음은 발췌 없이 한계 `source_excerpts_unreadable:<이유>`(`edition_unknown`, `item_count`, `binding_mismatch`, `invalid_item`, `syntax`, `oversize`)를 남기고, 일반 한계 `controller_holds_no_snapshot_bytes`는 붙이지 않는다.
  - 업그레이드는 관리 서버가 먼저다([운영](OPERATIONS.md#배포판-업그레이드)).

워커가 창을 담는 순서는 다음과 같다([결정 A93](DECISIONS.md#보고서)).

1. 먼저 보고서 발견이 보이는 인용(후보와 검증 판정이 인용한 줄)을 창 수 상한의 절반까지 담는다.
2. 이어서 문서 대조의 사용 흐름 세 위치
3. 그 밖의 모델 인용(강점·문서 대조·문서 품질 등) 64개
4. 도구 진단 문맥
5. 마지막에 앞에서 자리를 받지 못한 창을 같은 순서로 다시 담는다.

- 각 종류는 뒤 종류의 바이트 바닥을 남긴다.
  - 사용 흐름 8 KiB(창 셋)
  - 그 밖의 모델 인용 32 KiB(약 15개)
  - 도구 진단 64 KiB(9줄 창 약 30개 이상)
- 그래서 발견 인용은 첫 단계에서 최대 280 KiB(근거 원문이 2 KB에 가까우면 약 140개)를 쓰고, 뒤 종류가 쓰지 않은 바닥은 다음 종류와 마지막 단계로 넘어간다.
- 바이트가 모자라 들어가지 못한 창은 끝난 것으로 치지 않아 남는 자리가 있는 뒤 단계가 다시 담는다.
- 끝내 들어가지 못한 발견 인용은 `0.5`의 `omitted`에 남아 보고서에서 `excerpt_bundle_limit`이다(이전 판의 묶음에서는 `excerpt_not_stored`).
- 단계마다 기록·관찰 문서별 목록에서 하나씩 번갈아 담으므로 인용이 많은 기록 하나가 다른 기록의 자리를 다 쓰지 않는다.
- 직접 읽기로 받은 줄의 인용도 같은 인용으로 담는다.
- 이전 워커는 모델 인용 64개를 기록별로 번갈아 담은 뒤 도구 진단으로 128개를 채웠다.

**원문 없는 인용(생성기 28).** 코드 포함 보고서에서 위치가 있는 발견의 `code`·`document` 근거에 발췌가 없으면 근거의 `excerpt_omitted`가 이유를 적는다.

| 이유 | 경우 |
|---|---|
| `excerpt_not_stored` | 발췌 묶음에 그 인용의 창이 없고 더 구체적인 이유를 모르는 경우(읽을 수 없거나 크기·모델 입력 검사로 뺀 파일, 묶음 없음, 이유를 적지 않는 이전 판의 묶음) |
| `excerpt_credential_screen`(생성기 31부터) | 인용 경로가 자격증명 경로이거나 묶음이 그 인용을 `credential_screen`으로 적은 경우(파일 전체를 뺐으므로 원문은 고정 커밋에서 직접 연다) |
| `excerpt_bundle_limit`(생성기 31부터) | 묶음이 `bundle_limit`으로 적은 경우 |
| `excerpt_secret_withheld` | 비밀값 탐지가 가리킨 파일 |
| `excerpt_report_budget` | 보고서의 발췌 원문 상한(256 KiB)을 다 써서 저장된 창(문서 인용의 전체 창 포함)을 싣지 못한 경우 |

- 상한은 AI 검토 발견의 근거가 먼저 쓰고, 이어서 도구 발견과 절의 근거가 쓴다.
- AI 검토 발견에 이런 근거가 하나라도 있으면 한계 `review_evidence_excerpt_missing`을 남긴다.
- 검증(생성할 때와 읽을 때 모두)은 생성기 28부터 이유 없이 원문이 빠진 근거, 발췌가 있는 근거나 코드 미포함 내보내기의 이유, 모르는 이유 코드, 한계 없는 AI 검토 발견의 이유를 거부한다.
- 판정(`validation`)은 검증 기록의 구조화된 값이라 그대로 둔다.
- 원문이 없다고 `supported`를 낮추지 않고 그 사실을 근거와 한계에 드러낸다.
- Markdown·HTML·웹은 원문 자리에 이유 문구를 보인다.
- 생성기 31부터는 위치 있는 `code`·`document` 근거가 하나 이상이고 그 모두에 원문이 없는 `supported` AI 검토 발견의 판정 옆에 "인용한 원문이 이 보고서에 없음"을 붙인다(코드 포함 보고서).
  - 붙는 곳은 Markdown·HTML의 조치 카드, 발견 카드, 후보 목록 줄, 전체 발견 상세와 웹의 조치 카드·조치 목록 줄·발견 카드·발견 상세다.
  - 종합 첫머리의 결정 카드와 표의 판정 칸에는 붙이지 않는다.
  - 판정 값과 집계는 그대로이고, 읽는 사람이 판정의 근거 줄을 보고서에서 확인할 수 없다는 표시다.
  - 이 표시는 저장된 근거에서 렌더러가 정하며 생성기 30 이하의 리비전에는 붙이지 않는다(같은 리비전은 같은 바이트로 열린다).
- 이유가 없는 이전 리비전(생성기 27 이하)의 코드 포함 보고서에서 원문이 없는 위치는 `excerpt_not_stored`로 읽는다.
- 코드 미포함 내보내기는 발췌와 함께 이유를 생략한다.
- [생성](../internal/report/insights.go) · [검증](../internal/report/validate.go)

관리 서버는 시도와 스냅샷이 일치하는 산출물을 확인한 뒤 인용 위치에 발췌를 붙인다. 발췌 산출물 `0.2` 이상에서는 같은 시작 줄에도 도구 문맥과 모델 인용이 각각 있을 수 있다. 같은 시작 줄을 가리키는 모델 인용은 저장한 공통 범위에서 각각의 인용 끝 줄까지 사용한다. 이전 산출물(`0.1`)과 이전 보고서는 당시 저장한 문맥을 읽는다. 인용과 발췌의 줄 범위가 다르면 실제 저장된 줄을 표시하고 사용할 수 있는 경우 고정 커밋의 인용 범위로 연결한다. 화면을 열 때 스냅샷이나 Git에서 원문을 다시 가져오지 않는다. 보고서에 붙이는 발췌 원문 상한은 256 KiB이며 코드 미포함 내보내기는 발췌 필드를 생략한다.

문서 절은 실제 인용된 파일 경로별로 읽는다. 문서마다 **문서와 구현**에 동작과 저장된 대조 상태·이유를, **문서 품질**에 명확성·설명 범위 등의 모델 해석을 표시한다. 하나의 판단이 여러 문서를 인용하면 각 문서의 목록에서 같은 상세로 이동할 수 있다. 인용의 정확한 줄 범위는 해당 문서의 원문 발췌로 연결한다. 같은 발췌 또는 같은 줄을 그대로 포함한 공통 발췌는 문서 절에서 한 번 표시한다. 발췌가 없는 리비전이나 코드 미포함 내보내기는 인용 위치와 대조 상태를 보여 준다. 문서 대조는 도구 진단이나 발견 건수에 합산하지 않는다. 문서와 구현 사이에 불일치 또는 부분 일치가 있으면 종합에서 해당 범위를 확인할 수 있다.

AI 코드 검토 절은 주요 경로의 근거로 지지하거나 재현한 조치 항목을 심각도순으로 먼저 표시한다. 추가 확인이 필요한 후보, 시험·예제 경로의 항목, 기각된 후보, 처리 상태가 기록된 항목은 각각 해당 목록에서 확인한다. 저장된 구현 관찰은 **코드에서 관찰한 동작**을 펼쳐 모듈 범위와 인용 위치를 확인한다. AI 코드 검토가 수락되지 않은 경우는 그 절에서 해당 상태를 표시한다. 수락된 검토가 있고 조치 항목이 없으면 검토한 주요 경로를 기준으로 설명한다.

같은 문서 계약에 연결하여 전체 검토가 함께 읽은 조회 처리기·변경 처리기·테스트 단언의 위치가 있으면 **함께 읽은 코드와 테스트**에서 확인한다. 웹·HTML에서는 동작 상세와 종합의 해당 사용 흐름에서 펼칠 수 있으며 Markdown에서는 같은 인용을 읽을 수 있다. 테스트 실행 상태는 분석 기록에서 확인한다. 코드 미포함 내보내기는 파일·줄과 세 근거 ID를 보존한다. [API 응답](API.md#보고서-경로)

- 선택 작업 `review.contract`가 처음에 미확인으로 기록한 항목 하나를 같은 문서와 적용 범위에서 다시 대조해 일치·부분 일치·불일치로 판정하면 `documents.comparisons[].followup`이 `true`다.
- 보고서 작성 시 같은 시도와 스냅샷의 수락된 문서·전체 조사 및 사용한 모듈 검토가 연결되는지 확인한다.
- 새 구현 위치와 함께 인용한 테스트 코드는 발췌와 줄 위치를 보이며, 테스트의 실행 상태는 실행 기록에서 결정한다.
- 기록이 없거나 남은 예산이 부족하거나 전송 정책·범위에 막히거나 선행 기록이 맞지 않으면 기존 판정과 이유를 유지한다.
- 이전 리비전에는 필드가 없다.
- 최종 대조가 여전히 미확인이어도 새 구현 줄을 인용했으면 `additional_observation`에 확인한 범위와 최종 대조가 인용한 코드·테스트 근거를 순서대로 싣는다.
- 처음 조사에서 읽었던 호출부가 새 구현과 함께 인용되면 두 위치를 모두 읽을 수 있다.
- 상세에서 두 설명이 공유하는 인용은 한 번 표시한다.
- 원래 판정·이유·근거와 미확인 수를 유지한다.
- 테스트만 인용하거나 처음 조사와 같은 줄만 인용했을 때는 추가 관찰을 싣지 않는다.
- 코드 미포함 내보내기는 추가 대조 여부, 판정, 적용 범위 및 문서·코드·테스트 위치를 유지하고 서술과 원문을 생략한다.

## 발견 항목 읽기

발견 항목 하나는 "어떤 조건에서 무엇이 잘못되는지"를 근거와 함께 적는다. 화면과 내보내기에서 다음 순서로 읽는다.

| 필드 | 읽는 법 |
|---|---|
| `title` | 구체적인 결과와 조건. "코드를 개선하세요" 같은 제목은 쓰지 않는다. |
| `category` | `correctness`, `error_handling`, `concurrency`, `resource_lifecycle`, `data_integrity`, `api_contract`, `security`, `maintainability`, `performance`, `test_gap` |
| `severity`, `severity_reason` | 심각도와 그 이유 |
| `validation` | 검증 상태(아래) |
| `disposition` | 게시 시점의 사람 판정. 현재 판정은 비교 응답에서 따로 읽는다. |
| `conditions` | 발생 조건. `verified`(근거 ID 필수) 또는 `assumed`(남은 전제) |
| `impact` | 사용자·데이터·서비스·운영 영향과 범위 |
| `locations` | snapshot ID·경로·줄 범위·선택 심볼 |
| `claims` | 주장과 근거 ID. `observed`(수집한 사실) 또는 `inferred`(추론) |
| `evidence` | 근거. `code`·`document`는 snapshot 위치와 blob SHA-256, `tool`·`execution`은 attempt 산출물과 task 실행 ID(`execution`은 종료 상태 필수) |
| `counterevidence_ids` | 반대 근거. 확인한 방어 코드나 배제한 가능성 |
| `observation_ids` | 이 항목을 만든 원시 도구 진단 |
| `recommendation` | 변경 방향과 호환성·부작용 고려 |
| `verification` | 회귀 시험 입력·조건 또는 검토 절차 |
| `limitations` | 이 항목의 한계 |

근거는 수집 계층(검증된 산출물을 읽는 decoder)만 만든다. 코드 근거의 경로·hash가 snapshot manifest에 없거나, 도구 근거가 이 attempt의 산출물·task 실행에 묶이지 않으면 그 산출물을 거부한다. 다른 출처의 위치는 격리한다. 억제된 관찰과 구조 지표 관찰로는 발견을 만들 수 없다. schema 검증이나 근거 확인에 실패한 주장은 본문에 확정적으로 싣지 않는다.

### 발견 문장의 내부 식별자

- 모델은 입력에서 본 후보 ID(`investigate_3`, `interpret_1`, `triage_2`)와 근거 ID(`ev_` 뒤 16진수 24자)를 문장에 쓰기도 한다.
  - 이 ID는 읽는 사람에게 뜻이 없다.
- 생성기 28부터 AI 검토 발견의 문장(제목, 영향, 심각도 사유, 조건, 주장, 권고와 고려 사항, 확인 방법, 한계)에서 이 보고서의 ID와 같은 ASCII 식별자 토큰을 그 대상으로 바꾼다.
  - 같은 검토 범위(전체 조사, 같은 모듈 묶음 `sNNN`, 같은 분류 slot `tNNN`)의 후보 ID는 그 발견의 제목을 ‘…’로 감싸 쓴다.
  - 근거 ID는 인용 여부와 관계없이 이 실행의 검토 기록에 있는 근거(문맥·선언·직접 읽기 포함)면 `경로:시작-끝`으로 쓴다.
  - 발견 ID(`review_…`)와 모듈 묶음을 붙인 후보 ID(`s002_investigate_1`)는 어느 발견에서도 그 발견을 가리킨다.
  - 다른 검토 범위의 맨 후보 ID, 단서 ID(`lead_N`), 발견이 되지 않은 후보의 ID는 바꾸지 않는다.
  - 제목 안의 후보 ID는 다른 제목을 끌어오지 않고 "다른 검토 후보"로 쓴다.
  - 토큰은 영문·숫자·밑줄의 최대 연속이므로 `investigate_30`이나 `my_investigate_3`은 `investigate_3`이 아니고, 한국어 조사가 붙은 `investigate_3과`는 `investigate_3`이다.
  - 이 보고서에 없는 ID와 도구 발견의 문장은 그대로 둔다.
  - 백틱으로 감싼 코드(인라인과 펜스 블록) 안은 바꾸지 않는다.
  - 후보 제목에서 온 주장과 단서 후속 조사가 고치기 전의 제목(`lead_refinement.original_title`)은 제목처럼 쓴다(다른 후보는 "다른 검토 후보").
- 한계: 분석한 코드의 식별자가 우연히 이 보고서의 후보 ID와 같으면 함께 바뀐다.
- 지문(fp2)은 문장을 쓰지 않으므로 바뀌지 않는다.
- 모델 요청과 응답 검사, 검토 기록은 그대로다.

### 같은 결함의 검토 결과 합치기

전체 조사(`review.investigate`)와 모듈 묶음 조사(`review.investigate.sNNN`)는 각자의 verify 호출로 검증되고, 한 verify는 자기 범위의 후보만 본다. 모델 직접 읽기를 켜면 묶음이 전체 조사가 이미 읽은 코드를 다시 읽어 같은 결함을 다시 적을 수 있다. 두 판정이 모두 근거 있음이면 같은 결함이 발견 두 개가 된다. 생성기 32부터 보고서는 이런 발견을 하나로 합친다. 코드는 [`review_fold.go`](../internal/report/review_fold.go), 결정은 [A108](DECISIONS.md)이다. 판단은 구조화 필드로만 하고 제목·문장의 유사도는 쓰지 않는다.

- **합치는 조건.**
  - 두 발견이 모두 조사 후보에서 온 발견이고(`review_investigate_N`, `review_sNNN_investigate_N`)
  - 서로 다른 검토 범위(전체 조사와 묶음, 또는 두 묶음)이며
  - 검증 상태가 같고 `supported` 또는 `inconclusive`이고
  - `category`가 같고
  - 게시 시점 판정과 그 version이 같고
  - 두 후보가 **좁혀 인용한 줄**이 두 집합의 합집합의 2/5 이상 겹칠 때다.
  - 좁혀 인용한 줄은 후보가 받은 발췌 안에서 자기 줄 범위(`ID:시작-끝`)로 가리킨 `code` 줄(검토 기록의 `origin: cited`)과, 한 줄짜리 발췌를 통째로 인용한 그 줄이다.
  - 플랫폼이 보낸 여러 줄 창(문맥·머리·선언·직접 읽기)을 통째로 인용한 것은 결함이 그 창의 어느 줄에 있는지 말하지 않으므로 세지 않고, 그런 인용만 있는 후보는 합치지 않는다.
  - 같은 창을 인용했어도 좁힌 줄이 다르면 합치지 않는다.
  - 이 줄은 생성할 때 검토 기록에서 읽고 보고서에 저장하지 않는다.
  - 해석 가설·도구 진단 분류 발견(관찰 ID가 있다), 단서 후속 조사가 고친 후보, `refuted`·`unreviewed` 발견, 도구 발견은 합치지 않는다.
  - 같은 범위의 후보 둘은 모델이 나눠 적고 verify가 따로 판정했으므로 합치지 않는다.
- **남는 발견.** 심각도가 높은 쪽, 같으면 발견 ID가 앞서는 쪽이 남는다. 호출 순서나 목록 순서는 영향이 없다.
  - 남는 발견은 다른 범위의 발견을 범위마다 하나까지 받는다.
  - 남는 발견의 필드는 하나도 바꾸지 않는다. 제목·판정·심각도·조건·식별(fingerprint)은 물론 `evidence`·`counterevidence_ids`·`locations`도 자기 verify가 정한 그대로다.
  - 그래서 합쳐도 검증 상태가 올라가지 않고, 카드의 인용·"외 N곳"·고칠 요청·SARIF 결과와 관련 위치·원문 없는 인용 안내는 남는 발견 자신의 근거만 쓴다.
- **잃지 않는 것.** 합친 발견은 남는 발견의 `merged_findings`에 남는다.
  - 합친 발견마다 ID 순으로 남는 것:
    - 발견 ID, 조사 task(`task_key`)
    - 제목·조건·영향. 모델 서술이고, 코드 미포함 내보내기에서는 생략 문구다.
    - 심각도
    - 지닌 근거 항목 `evidence`: ID·종류·스냅샷 위치·blob, 발췌 없음
    - 그 판정의 반대 근거 ID, fingerprint와 그 basis
  - 문장은 생성할 때 발견의 문장과 같은 정책(길이, 비밀정보, 실행 주장)을 통과해야 한다.
  - 코드 미포함 내보내기는 다른 식별처럼 fingerprint와 basis, 근거 위치의 기호 이름을 싣지 않는다.
  - Markdown·HTML(두 화면)과 웹의 발견 카드, 조치 카드는 "같은 결함으로 합친 다른 검토 범위의 결과 · N건"을 접힌 펼침으로 보이고, 펼치면 합친 결과마다 제목, 조건, 영향, 근거 위치(반대 근거 표시), 검토 task와 심각도가 나온다.
  - 이 위치는 남는 발견의 근거로 그리지 않는다.
- **집계.** 합친 발견은 `findings`에 없으므로 총계·조치·미확정 수에 들지 않는다.
  - 코드 분석 절의 `code_review.merged_findings`가 합친 수다. 보고서와 웹은 코드 분석 결과 앞에 "다른 검토 범위가 같은 결함으로 낸 결과 N건을 한 발견에 합쳤습니다…" 한 줄을 적는다.
  - 같은 입력을 생성기 31로 만든 보고서보다 수가 줄 수 있다.
  - [프로젝트 추세](#프로젝트-추세)는 점마다 `report.merged_findings`를 싣는다. 표의 조치 항목 옆에 "같은 결함으로 합친 결과 N건은 한 번만 셈"을, 그런 점이 있으면 위에 세는 방식이 바뀌었다는 안내를 적는다.
  - 그래서 합치기 시작한 실행에서 조치 항목이 줄어도 해결로 읽히지 않는다. 새로 생긴 것·해결된 것은 합친 발견도 비교하므로 바뀌지 않는다.
- **비교·판정·이슈.** 합친 발견의 fingerprint도 그 보고서에 있는 것으로 센다.
  - 비교는 `merged_findings`마다 남는 발견의 ID와 합친 발견의 심각도·첫 근거 위치로 발생 하나를 더하므로, 실행마다 남는 쪽이 바뀌거나 생성기 31 기준과 비교해도 두 식별 모두 유지(`persisting`)다.
  - 판정이 한 발견에만 적용되는 조건(`DispositionCarries`)과 현재 판정 겹침은 합친 발견까지 센 수(`FingerprintOccurrences`)를 쓴다.
  - 판정이 다른 두 발견은 합치지 않으므로 사람 판단이 다른 발견에 숨지 않는다.
  - 합친 발견의 fingerprint에 걸린 사람의 검토는 비교 응답의 `findings[].merged[]`로 그 합친 결과의 펼침 항목에 "이 결과에 남긴 검토: …(위 발견에는 적용하지 않음)"으로 보이고, 남는 발견의 현재 판정과 집계에는 쓰지 않는다.
  - 남는 발견에 내린 검토는 그 발견에만 적용된다.
  - 남는 발견의 fingerprint에 만든 이슈가 없으면 합친 발견의 fingerprint로 만든 이슈를 남는 발견에 보이고, 둘 다 있으면 남는 발견에는 자기 이슈를, 펼침 항목에는 합친 발견의 이슈를 보인다.
- **pull request 줄 댓글.** 남는 발견에 댓글을 달 때 합친 발견마다 그 fingerprint의 다음 발생 번호로 행을 함께 기록한다. 행의 위치는 댓글의 줄과 같다. 댓글에 그 행의 표지도 넣는다.
  - 그래서 다음 실행에서 합치기가 풀려 합친 발견이 따로 실리거나 같은 fingerprint의 발생이 둘이 되어도 이미 단 댓글로 세고 다시 달지 않는다.
  - 남는 발견의 fingerprint로 맞는 행이 없으면 합친 발견의 fingerprint로 이전 실행이 남긴 행을 찾는다. 그 fingerprint의 발견이 직접 있으면 그쪽이 먼저다.
- **검증.** 읽을 때는 구조만 본다.
  - 생성기 32 이상, 조사 발견에만, 근거 있음·판단 보류 발견에만
  - 다른 범위의 계획된 조사 task, ID 순·중복 없음, 목록에 없는 발견 ID
  - 문장이 있음. 코드 미포함이면 생략 문구다.
  - 근거가 스냅샷 위치를 가짐, 반대 근거가 그 근거 안, 코드 포함 여부와 식별의 일치
  - 합친 수가 음수가 아니고 생성기 32 이상에만 있음
- 문장의 내용 정책, 합친 수가 발견의 `merged_findings` 수와 같은지, 이 규칙으로 다시 합칠 것이 남지 않았는지는 생성할 때만 확인한다([A107](DECISIONS.md)).
- **한계.** 기준(2/5)과 좁힌 줄이라는 두 번째 키의 근거는 [A108](DECISIONS.md)에 있다. 두 번째 키 때문에 합칠지는 플랫폼의 발췌 창이 아니라 모델이 스스로 고른 줄 범위에 달려 있다. 모델이 줄을 좁히지 않고 창을 통째로 인용하면 같은 결함도 합치지 않는다.

### 심각도

| 값 | 기준 |
|---|---|
| `critical` | 현실적인 조건에서 광범위하고 중대한 영향 |
| `high` | 중요한 경로의 심각한 실패 |
| `medium` | 제한된 조건의 실질적 결함 |
| `low` | 영향이 낮은 개선 |
| `info` | 설명·관찰 |

영향이 크다는 가정만으로 `critical`로 올리지 않는다. 도구 발견의 심각도는 분석기 팩의 [기본 심각도](ANALYZERS.md#기본-심각도) 표가 정한다(builder 22부터. 그 전은 모두 `low`). 시험·예제·벤치마크·생성물·외부 코드 경로의 진단은 builder 23부터 표의 "배포 코드가 아닌 경로" 등급으로 낮추고, 낮춘 발견의 심각도 사유가 그렇게 적는다. 도구 행의 `severity_table`이 쓰인 표와 경로 규칙을 가리킨다. 모델 검증은 `critical`을 정하지 않는다.

### 검증 상태

| 값 | 화면 이름(AI 판단) | 뜻 |
|---|---|---|
| `unreviewed` | 미검토 | 검토 전 후보. 도구 진단에서 만든 항목은 항상 이 값이다(생성기 36부터 화면은 도구 행에 이 칩을 붙이지 않는다). |
| `supported` | 문제 의심 | AI가 근거 코드를 들어 문제로 봤다. |
| `reproduced` | 재현됨 | 실행으로 재현했다. 실행 근거가 없으면 검증 실패다. |
| `refuted` | 문제 아님 | AI가 반대 근거를 찾았다. |
| `inconclusive` | 판단 보류 | 판단할 근거가 부족하다. |

도구 진단·모델 후보·재현된 결함·사람의 판단은 서로 다른 기록이다. 도구가 보고했다는 사실은 실제 결함 확정과 같지 않다. 검증 상태와 검토 우선순위는 별개다. 영향이 클 수 있지만 미확정인 후보도 우선 확인 목록에 들 수 있다.

- 발견을 줄 세우거나 개수로 자르는 목록(요약의 `priorities`, PR 댓글의 발견, 보조 경로 발견 목록)은 검증 상태를 먼저 본다(검증하지 않은 조사 후보와 배포 코드가 아닌 경로의 해석 가설은 `priorities`와 PR 댓글에 들지 않는다).
- **순서.**
  1. `reproduced`
  2. `supported`(요약의 `priorities`는 이 둘을 한 상태로 보고 심각도로 줄 세운다. 저장된 이전 보고서의 요약을 검사가 다시 계산하기 때문이다)
  3. 검증 전이거나 판단을 보류한 분류 문제(`review_tNNN_…`의 `unreviewed`·`inconclusive`)
  4. 그 밖의 `unreviewed`·`inconclusive`(도구 finding·모델 후보)
  5. `refuted`
- 심각도는 같은 상태 안에서만 본다.
- 도구 finding은 기본 심각도 표로 `high`일 수 있지만 검토 전이므로, 지지된 발견을 짧은 목록 밖으로 밀어내지 않는다.
- 조치 카드와 확인 필요 후보 목록은 이미 한 상태만 담으므로 심각도 순이다.
- PR의 변경 줄 댓글은 조치 카드와 같은 목록(`report.ActionItems`: 요약의 `actionable_findings` 규칙, 주요 경로 먼저, 심각도 순)에서 변경 줄 위에 있는 것만 상한까지 남긴다([변경 줄 댓글](GITHUB.md#변경-줄-댓글)).
- 모델의 숫자 confidence를 정확도처럼 표시하지 않는다.
- 검증 상태와 근거 종류로 정성적 근거 수준을 보여준다.

## 코드 미포함 내보내기

`include_code=false`가 기본이다. 저장본을 바꾸지 않고 다음 projection을 만든다([`Project`](../internal/report/validate.go)).

- 관찰의 `raw_message`를 모두 null로 만든다. Markdown·HTML은 그 자리에 "(코드 미포함: 생략)"을 쓴다.
- 발견 제목을 고정 형식으로 바꾼다: `<도구> <규칙> 진단 (<경로>:<줄>)` 또는 `<category> 항목 (<경로>:<줄>)`.
- 심각도 이유·영향·개선·확인·한계·조건·근거 설명 중 builder의 고정 문구가 아닌 것은 생략 문구로 바꾸고, 주장(`assertion`)은 모두 생략한다. 서술에 섞인 코드 인용도 이렇게 빠진다.
- 위치와 근거 위치의 심볼 이름을 지운다.
- `analysis`와 `finding.problem`, `observations[].judgement`의 글을 생략 문구로 바꾸고 단계의 원래 기록(`records`)을 뺀다([분석 결과](#분석-결과)).
- `fingerprint`, `fingerprint_basis`, `disposition_version`을 싣지 않는다. 키 없는 digest는 짧은 코드 줄을 추측해 맞춰 볼 수 있는 확인 수단이 되기 때문이다. 식별과 현재 판정은 프로젝트 권한을 검사하는 비교·판정 API로만 읽는다. 프로젝트별 키로 감싼 식별자는 키 수명 관리가 필요해 만들지 않았다.
- 도구 행 `rule_context`의 `config_paths`·`config_digest`를 지운다. 설정 바이트의 digest도 같은 이유로 추측 확인 수단이 된다.
- 분석 종류별 절의 모델 문장(환경 메모, 문서 계약·충돌·질문·지침 메모, 진단 해석의 한계, 도구 진단 분류의 이유)을 생략 문구로 바꾸고, 모듈 요구의 제약 문자열은 버전 제약 형식이 아니면 지운다([분석 종류별 절](#분석-종류별-절)).

스키마의 code-free 규칙과 [`scripts/validate_bundle.py`](../scripts/validate_bundle.py)의 부정 사례가 식별·규칙 문맥 규칙을, `ValidateBuilt`와 `ValidateStored`가 절의 모델 문장 규칙을 강제한다. 경로·줄 번호·규칙 ID·산출물 hash는 남는다. 비밀값과 그 일부·hash는 처음부터 저장하지 않는다([분석기](ANALYZERS.md)). 코드 포함 내보내기는 같은 프로젝트를 읽을 수 있는 사용자에게 저장된 도구 메시지·검토 문구·심볼을 그대로 준다. 내보내기 다운로드도 요청마다 프로젝트 권한을 검사한다.

## Markdown과 HTML 렌더링

두 형식은 같은 view 모델에서 만든다. 분석 종류별 절이 있는 리비전은 상세도가 둘이다([내보내기 상세도](#내보내기-상세도)). 표지에는 프로젝트명, 등록한 Git URL 또는 로컬·NFS 경로, 실행 상태와 기록된 종료 또는 게시 시각을 표시한다. 시작·종료는 해당 시도의 워커 자원 배정과 반납 시각이다. HTML은 커밋을 표지에 두고 run·attempt·snapshot·digest가 있는 기술 상세를 접어 둔다. 배너는 부분·실패·취소 결과임을 첫머리에 알린다.

- **분석 종류별 절이 있는 리비전.** 절의 순서:
  1. 종합([조치 항목 우선 배치](#조치-항목-우선-배치): 조치와 확인 알림 한 목록, 문서 대조, 접힌 후보·도구 진단, HTML은 전체 발견 목록, 주요 결과 표와 접힌 범위·집계)
  2. 환경
  3. 문서
  4. 정적 분석(언어와 검사 목적별 실행 결과·진단·도구 발견)
  5. 구조·중복
  6. 비밀정보
  7. AI 코드 검토(역할·AI 코드 검토 발견·진단 해석의 한계)
  8. 분석 공백
  9. 기술 부록(실행 기록, 산출물, 식별자)
  10. projection JSON digest
  - 각 절의 처음에 수행 결과를 표시한다.
  - 전체 분석기 작업의 집계는 구조·중복과 비밀 탐지를 포함한다고 표시하고 펼쳐 볼 수 있게 둔다.
  - 환경 메모와 문서 해석의 인용 위치에서 허용된 발췌와 고정 Git 커밋의 원본을 열 수 있다.
  - 로컬 및 코드 미포함 보고서에서는 파일과 줄 범위를 확인할 수 있다.
  - HTML은 절 목차와 절마다 `id`를 두고, 집계의 수 칸에 `data-count`를 붙인다.
- **이전 리비전(builder 4 이하).** 상세도와 관계없이 요약 표, 우선 확인 목록, AI 검토(필수·선택 task와 모델 호출), 분석 범위와 도구 표, 작업 상태, 발견 항목, 원시 도구 관찰, 실행 기록, 산출물, 한계와 공백, projection JSON digest 순의 평면 배치다. 사유·한계·단위 코드는 현재의 [코드 문구](#한계-코드)로 보이고 도구 표에 한계 열이 있다. [`testdata`](../internal/report/testdata/report-go-vet.md)가 현재 출력을 고정한다.

### 조치 항목 우선 배치

분석 종류별 절이 있는 리비전의 Markdown·HTML·웹 화면은 같은 저장 필드를 개발자가 먼저 고칠 것부터 읽는 순서로 놓는다. 저장 본문·집계·판정은 바뀌지 않으며 새 문장은 고정 문구와 저장 필드에서만 만든다. 점수·신뢰도·심각도 변경은 없다. builder 4 이하에서는 평면 배치를 유지하며 읽는 법과 한글 집계 이름을 제공한다.

- **한 모델을 세 출력이 그린다.** 생성기 29부터 무엇을 어떤 순서로 보일지는 생성기가 한 번 정해 `overview.opening`에 저장한다([`overview_opening.go`](../internal/report/overview_opening.go)의 `openingOf`).
  - 모델은 ID·비교 색인·코드·수만 담고 문장은 담지 않는다:
    - 첫 문장의 종류(`lead`)
    - 이어지는 문단(`notes[]`: 부분 검토, AI 검토 미요청·미수행·일부, 검토 사유, 검토 범위, 결함 없음이 아니라는 안내, 후보·보조·불일치 수, 알림만 있음)
    - 조치 카드의 발견 ID 순서(`actions`)
    - 확인 알림(`notices`)
    - 문서 불일치 색인(`mismatches`)
    - 후보(`candidates`)와 부차 경로 항목(`secondary`)
    - 범위 주의(`coverage`)
    - 검토 범위에서 펼칠 남은 항목(`remaining_attention`, `remaining_priorities`)
  - Markdown·HTML([`render_actions.go`](../internal/report/render_actions.go))과 웹([`ReportActions.tsx`](../web/src/ReportActions.tsx))은 이 모델을 각자의 이름표 목록으로 글로 바꿀 뿐 다시 고르지 않는다.
  - 검토 사유(`review_reason`)는 이름표가 있는지와 상관없이 구조화 기록에서 고른 코드(처음 기록된 필수 작업 사유, 없으면 AI 검토 자체의 사유)이고, 이름표가 없는 코드는 세 출력 모두 코드 그대로 보인다.
  - 모델과 같은 규칙으로 다시 정하는 확인은 생성기와 시험에서만 한다.
  - 저장 리비전을 읽을 때 검증기·웹 파서·bundle 검사는 구조만 확인한다. 생성기 29 리비전에 모델이 있음, 아는 코드, 있는 발견 ID와 그 목록에 맞는 검증 상태, 중복 없음, 범위 안의 불일치 색인, 개요에 있는 알림, 목록 길이와 같은 수다.
  - 그래서 뒤의 릴리스가 규칙이나 이름표 목록을 바꿔도 저장 리비전은 계속 열린다.
  - 같은 예제를 세 경로로 그린 결과를 시험이 비교한다(`render_opening_test.go`가 `testdata/opening-outputs.json`을 쓰고 `reportOpening.test.tsx`가 읽는다).
  - 게시 뒤 사람이 판정하면 웹은 그 발견을 저장 목록에서 빼기만 하고 순서를 바꾸거나 다시 계산하지 않는다.
  - 문단의 수는 게시 시점 값 그대로이고, 모든 카드가 판정되면 빈 목록 대신 판정한 수를 적는다.
  - 그래서 세 출력은 같은 저장 모델을 그리고, 화면은 판정을 빼는 일만 더한다.
  - 생성기 28 이하 리비전에는 모델이 없으므로 있는 것처럼 읽지 않는다.
    - Go 렌더러는 이전과 같은 규칙(이름표가 있는 사유를 고름)으로, 웹은 이전 규칙 그대로 현재 판정을 뺀 뒤 그 자리에서 정한다(요소 속성 `data-opening="derived"`).
    - 모든 카드가 판정되면 이전처럼 첫머리를 다시 정하며, 문구도 이전 화면과 같다.
    - 그 리비전의 Markdown·HTML·코드 미포함 JSON은 바이트 단위로 이전과 같다.
  - 종합 결과 표와 도구 진단 접힘의 묶음은 Go와 웹이 따로 계산한다.

| 순서 | 내용 |
|---|---|
| 1 | **읽는 법과 분석 범위.** 읽는 법을 펼치면 도구 진단, AI 코드 검토, AI 판단(재현됨·문제 의심·판단 보류·문제 아님·미검토), 참고의 뜻을 확인할 수 있다. 표지의 실행 상태와 부분·실패·취소 안내는 그대로 맨 위에 있다. 바로 아래 한 줄이 분석하지 못한 범위(미성공 필수 작업, 분석 공백, AI에 보내지 못한 파일, AI 검토 미수행·일부)를 쓰고 상태 표로 연결한다. 해당하는 것이 없으면 이 줄은 없다. 웹 화면은 읽는 법을 펼침으로 두지 않고 [사용 안내의 보고서 읽기](GUIDE.md#보고서-읽기)로 연결하며, 범위 줄은 머리말·건수·첫 문장이 한 줄로 보이고 펼치면 전체가 나오는 접힘이다([A132](DECISIONS.md)). 내보낸 HTML은 서비스 밖에서 혼자 열리므로 읽는 법을 지우지 않고 "읽는 법 · 문단 N개"라는 닫힌 한 줄로 두며, 범위 줄은 웹과 같은 한 줄 접힘으로 종합의 첫머리에 둔다([HTML 배치](#내보낸-html의-배치)). |
| 2 | **먼저 확인할 항목.** 조치와 확인 알림을 한 목록으로 표시한다. `supported`·`reproduced` 발견 중 숨김 판정이 아니고, 도구 발견과 중복되지 않으며 주요 경로에 있는 것을 카드로 보인다. 심각도 순이고 같은 심각도에서는 `reproduced`가 앞선다. 종합 표의 "주요 코드 조치" 수와 같은 발견이다. 카드는 제목, 검증 상태와 심각도, 확인된 발생 조건과 가정, 영향, 저장된 코드 발췌 또는 위치, 개선 방향, 확인 방법, 판단 범위(기록된 한계), 근거·반대 근거로 가는 링크를 담는다. 두 검토 역할이 같은 가정을 다시 서술할 수 있으므로, 한국어 발생 조건은 연속 공백과 양끝 공백을 정리하고 끝의 마침표(`.`·`。`)를 지운 뒤 끝말 “하는 경우”를 “한다”로 바꿔 비교하며, 상태와 비교 문장이 모두 같을 때만 첫 원문을 표시한다. 카드 다음 번호부터 비밀정보 탐지, 환경 요구 불일치, 문서 간 충돌을 표시하며 각 알림은 해당 분석 절로 연결한다. |
| 3 | **문서와 구현이 다른 곳.** 문서 대조의 `mismatch`·`partial`을 불일치부터 보인다. 카드는 문서가 약속한 동작(제목), 구현에서 관찰한 동작, 적용 범위, 문서 위치와 코드 위치, 문서 절의 대조 근거 링크이며 모델 해석이라는 표시를 단다. 5건을 넘으면 나머지는 접는다. |
| 4 | **후보와 도구 진단.** 접힌 **추가 확인이 필요한 후보**는 주요 경로의 `inconclusive`·`unreviewed` 모델 후보로 제목, 상태, 위치, 기록된 확인 방법을 보인다. 접힌 **테스트·예제 코드의 항목**은 부차 경로의 같은 종류와 근거로 지지한 항목이다(builder 24부터 검증하지 않은 조사 후보, builder 25부터 배포 코드가 아닌 경로의 도구 진단에 대한 해석 가설을 모델 검증 결과 그대로의 상태와 함께 포함한다). 접힌 **도구 진단**은 분석기·규칙별 한 행(건수, 심각도, 규칙 설명)이고 펼치면 위치(최대 25곳, 나머지는 정적 분석 절과 JSON)가 나온다. `diagnostic_triage`가 있으면 제목이 "도구 진단 M건 중 N건 분류"이고 확인이 필요한 진단·검증에서 반증된 진단·무해하다고 판단한 진단·분류하지 않은 진단 순으로 나눈 뒤 그 안에서 분석기·규칙별로 묶는다. 행은 기본 심각도를 보이고 펼치면 묶음의 분류, 무해·판단 불가의 이유와 인용 위치, 문제 묶음의 발견으로 가는 링크가 위치 목록 앞에 나온다. 지지된 문제 묶음은 2의 조치 항목 카드로도 보인다. |
| 5 | 분석 범위: 주요 분석 결과 표(영역별 상태), 문서 대조와 판단 근거, 검토 범위와 집계(접힘), 이어서 환경·문서·정적 분석 등의 절과 부록. 주요 분석 결과 표 하나를 본문에 둔다. 나머지 집계와 상단에서 다루지 않은 주의 사항·우선 발견은 검토 범위에서 펼친다. |

검증 결과가 미확정이면 “판단 보류”, 도구 진단을 모델이 분류할 근거가 부족하면 “판단할 수 없음”으로 구분한다. 독자가 읽는 문장에는 한글 상태·사유를 쓰고 원시 키는 기술 기록이나 요소의 속성에 둔다.

조치 항목이 없을 때의 문구는 검토 상태에 따라 다르다. 수락한 검토가 있고 찾지 못했으면 "주요 코드에서 먼저 확인할 항목이 없습니다", AI에 보낸 주요 코드 파일 수, "검토한 범위에 문제 의심·재현됨 항목이 없습니다"를 쓴다. AI 검토를 수행하지 못했거나 실행이 실패·취소됐으면 "조치 항목을 판단하지 못했다"고 쓰며 빈 목록을 확인한 결과로 읽히지 않게 한다. 조치 항목이 없어도 후보·부차 경로 항목·문서 불일치가 있으면 그 수를 같은 자리에 적는다. 코드 미포함 내보내기는 서술과 발췌를 생략하고 위치·검증 상태·심각도만 보이며, 생략 안내는 카드마다 반복하지 않고 한 번 쓴다.

#### 내보낸 HTML의 배치

내보낸 HTML(요약·전체, 코드 포함·미포함)은 웹 보고서와 같은 클래스 이름과 구성으로 결과, 과정, 한계 순서를 따른다([A132](DECISIONS.md)). Markdown과 저장 본문은 이 배치와 상관없이 그대로다.

- **제목 옆 수(`.report-keyfacts`).** 반증되지 않은 발견 수, 심각도별 수, 반증됨 수, 분석 공백 수를 저장된 `findings`와 `gaps`에서 센다. 공백이 있으면 경고 테두리를 두고, 0개는 0으로 보이며 "모두 분석함"으로 쓰지 않는다. 보고서 상자(내보낸 파일에서는 창 전체)가 62rem 이상이면 제목 오른쪽, 그보다 좁으면 표지 아래에 놓는다.
- **종합(`.report-overview-cols`).**
  - 범위 한계 한 줄 `.report-coverage-note`가 맨 위에 있다. 머리말·건수·첫 문장을 보이고 펼치면 전체 문장이다. 상태 표 링크는 접힘 밖에 있다.
  - 66rem 이상에서는 왼쪽에 먼저 확인할 항목, 오른쪽 `.report-overview-side`에 주요 분석 결과 표와 접힌 판단 근거·검토 범위를 둔다. 그 아래 전체 너비에 모든 발견 목록 `.report-finding-index`를 둔다.
  - 목록은 발견마다 한 줄에 심각도·제목·위치·출처(도구 또는 AI 코드 검토)·검증 상태를 보이며 반증된 발견도 남긴다. 발견에 이 파일 안의 앵커가 있으면 그 발견으로 간다.
  - 66rem 미만은 한 열이고 먼저 확인할 항목, 발견 목록, 주요 분석 결과 표 순이다. 생성기와 관계없는 화면 규칙이다(A144).
- **읽는 법 문단.** 보고서의 읽는 법은 표지 아래 닫힌 한 줄이다. 정적 분석·구조·중복·비밀정보 절의 읽는 법 문단(`static.lead`·`metrics.lead`·`secrets.lead`, 지표의 뜻)과 전체 보기 부록의 머리말은 그 자리의 "이 절을 읽는 법 · 문단 N개" 닫힌 한 줄로 접는다. 단계 문장, 한계, 모델 해석 표시, 공백 절의 머리말은 접지 않는다.
- **너비.** 페이지는 웹과 같이 최대 1760px(110rem)까지 넓어진다. 390px에서도 문서 가로 스크롤이 없고, 긴 경로와 코드는 줄을 바꾸거나 자기 상자 안에서 스크롤한다. 결과 목록의 좁은 검증 상태 칸에서 긴 상태 문구는 칸 안에서 줄을 바꾼다. 휴대폰 너비에서도 표지의 상태 문장과 코드 미포함 안내를 숨기지 않는다.
- **인쇄.** 인쇄할 때 접힘을 모두 펼친다(`beforeprint`). 발견 목록과 수도 인쇄된다.
- 웹과 같은 배치 규칙은 [`export.css`](../internal/report/reportui/export.css)에 `.review-theme.report-export` 아래로 따로 있고, 대부분 웹의 `.web-report` 규칙과 값이 같다. 다른 점은 다음과 같다.
  - 내보낸 파일의 표지에 줄이 더 많아 수가 차지하는 행이 6줄이다. 웹은 5줄이다.
  - 오른쪽 열의 첫 요소 위 여백이 1rem이다. 웹은 .6rem이다.
  - 발견 목록의 제목은 단추가 아닌 문서 안 링크 `a.fi-title`이고 머리글은 `h3`이다. 웹은 `h6`이다.

HTML·웹은 접힌 블록을 `details`로 만들고 링크 대상이 접힌 블록 안에 있으면 둘러싼 블록을 연다. 휴대폰 너비에서는 카드의 라벨과 값이 한 열로 쌓이고, 검증 상태·심각도·줄 번호·펼침 단추가 잘리지 않으며, 긴 경로와 코드는 줄바꿈하거나 자기 창 안에서 스크롤한다.

### 내보내기 상세도

Markdown과 HTML의 기본은 요약 보기(`detail=summary`)다. 요약 보기는 렌더링만 바꾸며 저장 본문·digest·JSON 내보내기는 같다. 근거를 선별하는 규칙은 [`render_overview.go`](../internal/report/render_overview.go)에 있다.

- **분석 결과.** `analysis`가 있는 보고서는 두 상세도 모두 이 절로 시작한다. 종합의 글과 먼저 볼 문제, 결과 항목 여섯, 점검 목록, 열세 단계의 상태, 실행 방법 순이다. 요약 보기는 테스트 묶음, 견준 기록, 부하와 동시 변경, 다시 띄운 뒤 확인의 기록까지 보이고, 전체 보기는 모든 기록과 실행한 명령의 표를 더한다. 이름을 모르는 목록도 필드 이름과 함께 표로 보인다. 그 아래 절에는 도구의 결과와 문제마다의 근거가 있다. 코드는 [`render_analysis.go`](../internal/report/render_analysis.go)다.
- **종합.** [조치 항목 우선 배치](#조치-항목-우선-배치) 아래에서 결과 표에 환경·문서·정적 분석·구조·중복·비밀정보·AI 코드 검토·선택한 테스트·공백을 기록이 있는 순서대로 보여 준다. 문서를 읽은 수와 구현 대조 결과, 기준을 넘은 복잡도 함수 수와 보고된 중복 쌍 수, 주요 코드와 시험·예제의 조치 수를 구분한다. 모델 조사 기록은 수락된 발췌에 포함된 파일과 줄을 표시한다. 각 행에서 관련 상세로 이동할 수 있다.
- **문서 대조와 판단 근거.** 종합의 선택 항목에서 설명서와 구현 인용, 판단 이유, 프로젝트 사용 흐름을 펼친다. 루트 README의 저장된 소개는 표지에서 펼친다. 문서 대조는 불일치, 일부 일치, 일치, 미확인 순으로 살펴보고 각 항목에서 적용 범위를 확인한다. 설명서의 저장된 발췌에서 JavaScript 리터럴 호출과 `//=>` 출력 또는 Python 리터럴 `assert`를 정확히 짝지을 수 있으면 예시 옆에 보여 준다. 예시는 문서에 적힌 내용이며 판정이나 집계에 반영하지 않는다.
- **코드 분석.** 주요 코드의 근거를 확인한 발견, 추가 확인 후보, 시험·예제의 항목을 표에서 판정·심각도·위치와 함께 읽는다. 웹과 HTML의 요약에서 선택한 행을 열면 저장된 발췌, 영향, 권고와 확인 방법을 볼 수 있다. 기각된 후보와 처리 상태가 기록된 발견은 접힌 행에서 확인한다. 장부를 펼치면 모듈별 집계와 파일별 줄 범위가 한 번씩 나온다. 요청된 단서가 없으면 후속 조사 기록을 한 줄로 접는다.
- **정적 분석.** 언어에서 정적 규칙·타입/컴파일·형식과 기타 검사별로 어떤 도구가 실행됐는지 읽는다. 결과를 수락한 성공에는 진단 결과와 처리 파일 범위를 표시하고, 실패·미지원은 사유를, 작업 기록이 없는 검사 목적은 미계획으로 표시한다. 상태·사유·버전·규칙 팩이 같은 분석기 작업은 함께 표시하며 모듈별 작업과 보존된 처리 파일을 펼쳐 확인한다. 타입 정보를 사용하는 ESLint와 독립적인 타입 검사는 각각 구분한다. 규칙별 진단은 주요 경로 순으로 표시하며 개별 진단과 도구 발견은 전체 보기와 JSON에서 확인할 수 있다.
- **지표·비밀정보.** 복잡도와 중복 측정 도구의 상태, 처리 또는 전달 파일 수, 기준과 제외 범위를 읽는다. 복잡도는 함수 수가 기록됐으면 함께 보이고, 높은 값부터 함수 시작 줄을 보여 준다. 중복 쌍이 저장된 줄 범위를 공유하면 한 묶음에 표시하며, 펼치면 각 쌍의 위치를 확인할 수 있다. 상대 위치를 별도 필드에 저장하지 않은 이전 보고서는 원시 기록을 구분해서 제공한다. 코드 미포함 내보내기는 확인된 양쪽 위치와 측정값을 유지한다. 요약에는 높은 측정값이 있는 위치와 묶음부터 표시한다. 비밀정보는 주요 경로 탐지만 표로 보이고 부차 경로 탐지는 규칙별 수로 적는다.
- **환경·문서.** 부차 경로 아래의 모듈·요구·판정·문서·문서 모듈·지침 겹침은 표에서 빼고 수로 적는다. 판정은 충족·불일치를 한 줄씩, 판단 불가는 도구·이유별로 묶는다. 불일치는 부차 모듈이어도 보인다. 읽지 않은 문서는 상태별로 묶는다.
- **공백·부록.** 공백은 분석 영역, 종류, 사유별로 묶어 대상과 수를 한 번 표시한다. 해당 검사에서는 실패·미지원 상태를 표시하고 "분석 공백 보기"로 공백에 연결한다. 공백 기록이 없는 이전 보고서는 검사에 저장된 사유를 표시한다. 요약 부록에서 실행·산출물 집계와 작업 식별자를 확인할 수 있다.
- **부차 경로.** 경로 판단은 기본 부차 경로 규칙(`record.DefaultSecondary`)을 경로에만 적용한다. 생성 파일 표지는 보지 않는다. 장부 행은 builder 8부터는 저장된 `class`를, 그 전에는 같은 경로 규칙을 쓴다.
- **근거.** "코드 보기"와 "문서 보기"에 파일과 줄 범위를 붙인다. 웹과 HTML의 상세 행에서 저장된 발췌를 보고서 안에서 읽는다. GitHub.com·GHES 고정 커밋 링크가 함께 있으면 펼친 곳에서 커밋의 인용 줄도 열 수 있다. 저장된 발췌가 없고 링크가 있으면 고정 커밋의 인용 줄을 새 탭에서 연다. 저장한 발췌가 인용 범위의 일부일 때는 실제 발췌 줄 범위를 표시한다. 종합과 문서 대조 항목에는 내부 범위 표기를 붙이지 않는다.
- **판단 방식.** 종합의 주요 코드 근거가 있는 발견은 검증 상태에 따라 "코드 검토로 확인" 또는 "실행으로 재현"으로 표시한다. 지지·판단 보류 발견의 기록에 서술형 한계가 있으면 첫 한계를 "판단 범위"로 보여 준다. 지지된 발견은 원래 권고를 "조건 확인 후 조치"로 표시하고, 판단 보류 발견은 기록된 확인 방법을 표시한다. 이전 리비전에도 적용하며 저장된 판정과 집계는 보존한다. 코드에서 확인한 동작은 저장된 강점의 제목과 효과를 함께 보여 주며 해당 구성 요소의 적용 범위가 기록되어 있으면 함께 표시한다. 같은 문구가 반복되면 한 번만 표시한다. 확인할 조건이 함께 있어도 제목과 효과를 먼저 읽을 수 있다.
- **용어 풀이.** 웹과 HTML의 종합에서 선택한 판단·이유·확인 방법에 실제 나온 기술 용어와 인용 위치만 접힌 "용어 풀이"에 표시한다. HTTP 상태 코드 설명은 응답·코드 문맥에서만 제공한다. 두 화면은 같은 로컬 용어 목록을 쓰며, 코드 미포함 HTML에서는 생략한 문장을 용어 선택에 쓰지 않는다. 판단 근거가 부족할 때는 AI 검토 상태와 번역할 수 있는 기록 사유를 이용해 설명한다.
- **코드 미포함.** 경로와 줄 범위 및 구조화된 검토 상태를 표시한다. 원문 메시지, 모델 서술, 코드 발췌와 원본 링크는 코드 미포함 정책을 따른다.

전체 보기는 개별 도구 진단과 발견, 작업·실행·산출물의 전체 행을 표시한다.

같은 도구 관찰을 참조하거나 정확히 같은 코드 근거와 확인한 규칙을 설명하는 발견은 요약에서 한 번 센다. 묶인 기록은 별도로 열 수 있으며 JSON과 전체 내보내기에서 원래 발견을 읽을 수 있다. `with-tests`를 선택한 실행에서는 테스트 미실행·결과 미확인·일부 통과·명령 실패·통과를 구분한다. 테스트 종류, 작업 사본의 상대 경로, 종료 코드와 사유는 테스트 상세에서 확인한다.

문서 절은 파일마다 한 표에 문서와 구현의 대조, 문서 품질, 계약과 질문을 모은다. 행을 열면 저장된 구현 발췌를 읽는다. 구현을 대조하지 못한 항목은 인용한 문서 원문과 저장된 이유를 보여 준다. 여러 문서에 걸친 항목은 원래 결과로 연결한다. 같은 파일에 범위와 본문이 일치하는 저장 발췌가 있으면 전체 원문은 공통으로 열 수 있다. 코드 발견에 정확한 위치나 발췌 안의 고유한 이름이 있으면 주변 줄과 함께 보여 준다. 유일한 위치를 고를 수 없으면 저장된 범위를 강조 없이 열어 준다.

문서 절의 **검색한 안내 문서에서 찾지 못한 CLI 기능**은 스냅샷에서 확인한 공개 선언, 리터럴 기본값이 있는 경우 그 값, 검색한 문서와 전체 줄 범위를 보여 준다. 명시한 문서에서 이름 표기를 찾지 못한 결과다. 이 밖의 문서나 사용법의 의미는 해당 범위에 들지 않는다. 코드 미포함 내보내기에는 선언과 문서 위치가 남고 이름과 기본값은 빠진다. [코드에서 출발하는 문서 검색](ARCHITECTURE.md#코드에서-출발하는-문서-검색) · [탐색 산출물 예시](../examples/documentation-gaps.json)

항목이 없으면 "결함이 없다는 뜻이 아니다"를, 관찰이 없으면 "도구가 0건을 보고한 것과 분석하지 않은 범위는 다르다"를 함께 쓴다. 실행하지 않은 도구 행은 진단 수 대신 "실행하지 않음"을 쓴다.

- **Markdown.** 모든 동적 값은 이스케이프한 평문이거나 코드 span이다. CommonMark 문장부호에 역슬래시, HTML 메타문자에 entity, 표의 `|`에 이스케이프를 붙이고 줄바꿈·제어 문자는 공백으로 바꾼다. 코드 span의 fence는 값 안의 가장 긴 backtick 연속보다 길다. 도구 문자열이 링크·이미지·HTML·표 구조를 만들 수 없다.
- **HTML.** 절이 있는 보고서의 표지에 프로젝트, 등록된 분석 대상, 실행 상태, 기록된 종료 또는 게시 시각(UTC), Git 커밋을 표시한다. 종료한 일부 완료 실행의 상태는 "일부 검사 미완료로 종료"로 보이며 날짜는 "종료 시각"으로 표시한다. 넓은 화면에는 옆 목차를 두고 좁은 화면에서는 위쪽의 목차를 펼쳐 절로 이동한다. 종합의 배치는 [내보낸 HTML의 배치](#내보낸-html의-배치)에 있다. 목차는 스크롤 위치와 문서 내부 링크를 따라 현재 절을 표시한다. 이전 평면 배치 리비전은 저장한 HTML의 렌더링 형식을 유지한다.
- **화면 색.** 자체 포함 HTML은 여는 사람의 시스템 설정(`prefers-color-scheme`)에 따라 밝거나 어둡게 보인다. 스크립트 없이 CSS로만 고르며 웹 화면과 같은 [색 토큰](#화면-테마와-색)을 쓴다.
- **인쇄.** 자체 포함 HTML과 웹 보고서는 시스템 설정과 화면 색 선택에 상관없이 흰 종이에 밝은 색으로 인쇄한다. 접힌 분석 내용과 근거를 펼치고 화면용 탐색과 조작 버튼을 숨긴다. 코드와 표는 인쇄 너비에 맞게 줄을 바꾸며 코드 행을 유지한다.
- **자체 포함 파일.** `html/template`의 문맥별 escaping을 쓴다. CSS, 아이콘, 글꼴 부분 집합과 목차 갱신 스크립트를 HTML에 넣는다. 절이 있는 보고서의 응답 헤더와 `<meta>` CSP는 글꼴 데이터 URL과 SHA-256 해시를 명시한 목차 스크립트 하나를 허용한다. 외부 자산 요청은 기본 차단한다. 응답 헤더의 `frame-ancestors 'none'`은 다른 페이지에 삽입되는 것을 막는다. 긴 표와 코드는 가로 스크롤 영역에 둔다.
- 모델 서술과 코드 안의 HTML·스크립트는 렌더링하지 않고 이스케이프한다. 외부 이미지 로딩과 자동 링크 fetch는 하지 않는다.

### 화면 테마와 색

웹 앱, 웹 보고서, 자체 포함 HTML은 색·글꼴 토큰 파일 [`tokens.css`](../internal/report/reportui/tokens.css) 하나를 함께 쓴다. 웹은 이 파일을 번들에 넣고, HTML 내보내기는 다른 CSS보다 먼저 파일에 넣는다. 토큰은 CSS `light-dark()`로 밝은 값과 어두운 값을 함께 갖는다. 그 밖의 스타일시트는 색을 직접 쓰지 않고 토큰만 쓴다. 토큰은 `--cy-*`, 웹의 별칭 `--text`·`--accent` 등, 보고서의 별칭 `--report-*`다.

- **고르는 방법.** 기본은 시스템 설정이다. 웹에서는 계정 메뉴의 **화면 색**에서 시스템 설정을 따름·밝게·어둡게를 고르고, 선택은 그 브라우저의 `localStorage`(`codeye.theme`)에 남는다. 같은 출처의 작은 스크립트([`theme.js`](../web/public/theme.js))가 화면을 그리기 전에 `<html data-theme>`를 정하므로 깜박임이 없고 인라인 스크립트도 없다. 웹 보고서는 앱과 같은 테마를 쓴다. 자체 포함 HTML은 여는 사람의 시스템 설정을 따르고 인쇄는 흰 종이다.
- **표지.** 눈 모양 SVG 하나 [`eye.svg`](../internal/report/reportui/icons/eye.svg)를 머리글, 파비콘 `/favicon.svg`, 보고서 표지에 같이 쓴다. 강조색은 짙은 초록 `#116955`(어두운 테마 `#63c3a5`)이고 링크·주 단추·선택에만 쓴다. 진행 중과 정보 상태는 파란 계열이다.
- **상태 색.** 성공·주의·실패·정보·중립(미실행·건너뜀·알 수 없음)마다 글자색, 옅은 배경, 테두리색이 있다. 상태는 늘 기호와 글자를 함께 보이며 테두리색은 두 번째 단서다.
- **글꼴.** 앱과 보고서 모두 동봉한 Noto Sans KR 부분 집합을 쓰고 그 밖의 글자는 시스템 글꼴을 쓴다. 고정폭은 시스템 글꼴 목록(`ui-monospace` 등)이며 글꼴 파일을 더 받지 않는다.

아래는 토큰 값으로 계산한 대비(WCAG 2 상대 휘도, 밝게 / 어둡게)다.

| 조합 | 밝게 | 어둡게 |
|---|---|---|
| 본문 글자 / 표면 | 16.5:1 | 13.1:1 |
| 보조 글자 / 바탕·표면·오목 면 | 7.0 · 7.6 · 6.7:1 | 8.2 · 7.4 · 6.4:1 |
| 강조(링크) / 표면, 옅은 강조 배경 | 6.6 · 5.6:1 | 7.3 · 5.4:1 |
| 주 단추 글자 / 강조 | 6.6:1 | 8.1:1 |
| 상태 글자 / 그 옅은 배경(성공·주의·실패·정보·중립) | 5.7 · 6.1 · 6.2 · 5.6 · 6.1:1 | 7.1 · 7.4 · 6.8 · 7.3 · 6.9:1 |
| 상태 테두리 / 표면(성공·주의·실패·정보·중립) | 3.5 · 3.4 · 4.6 · 3.8 · 3.8:1 | 4.9 · 4.9 · 4.1 · 4.3 · 3.9:1 |
| 상태 테두리 / 그 옅은 배경 | 3.1 · 3.0 · 3.9 · 3.3 · 3.4:1 | 4.0 · 4.1 · 3.7 · 3.7 · 3.3:1 |
| 입력 테두리 / 표면 | 4.3:1 | 4.8:1 |
| 초점 테두리 / 표면, 바탕 | 5.9 · 5.5:1 | 6.9 · 7.6:1 |
| 코드 글자, 줄 번호 / 코드 배경 | 14.4 · 5.1:1 | 14.4 · 6.3:1 |

구분선(`--cy-line`)은 장식이므로 3:1 대상이 아니다(1.4 · 1.6:1). 비활성 단추는 투명도를 낮추지 않고 보조 글자와 오목 면 색을 쓴다.

### 화면 자산

- 웹과 절이 있는 HTML은 Tabler Core 1.7.5의 카드·버튼·배지·탐색 스타일과 Tabler Icons 3.52.0의 윤곽 아이콘 중 사용하는 항목을 함께 번들한다.
- CSS는 보고서에만 적용하도록 범위를 제한했다.
- MIT 고지는 코드와 함께 보관하며 HTML 파일에서도 하단의 "화면 자산 라이선스"에서 확인할 수 있다.
- [Tabler Core 원본](https://github.com/tabler/tabler/tree/4257ebcd1cd5494f71b84c485fd15749fc6d5f92)
- [Tabler Icons 원본](https://github.com/tabler/tabler-icons/releases/tag/v3.52.0)
- [Tabler Core 라이선스](../internal/report/reportui/LICENSE.tabler-core)
- [Tabler Icons 라이선스](../internal/report/reportui/LICENSE.tabler-icons)
- [Bootstrap 기반 스타일 라이선스](../internal/report/reportui/LICENSE.bootstrap)

Noto Sans KR 2.004-H2를 FontTools 4.68.0으로 글꼴 굵기 400–750, KS X 1001 완성형 한글 2,350자, 기본 한글 자모, 라틴 문자와 구두점에 맞춰 WOFF2로 줄였다. 그 밖의 글자는 시스템 글꼴을 사용한다. 웹은 서비스에 동봉한 글꼴을, HTML 내보내기는 파일에 내장된 글꼴을 사용한다. [글꼴 원본](https://github.com/google/fonts/tree/b38c5c93af322c45f633e17ac440ec1e6c94d489/ofl/notosanskr), [SIL Open Font License](../internal/report/reportui/LICENSE.noto-sans-kr)

## 발견 식별 fp2

발견 식별 규칙은 [`internal/report/fingerprint.go`](../internal/report/fingerprint.go) 한 곳에만 있다. 분석기 decoder는 `ToolFingerprint`, 모델 후보는 같은 파일의 함수를 부르며 자체 해시를 만들지 않는다.

```
fingerprint = "fp2:" + sha256( NUL로 이은 [
  "codeye-fingerprint", "fp2", producer, analyzer, rule,
  paths(정렬·중복 제거, 줄바꿈으로 이음), symbols(같음), context, condition ])
move_key    = 같은 식에서 첫 값을 "codeye-move-key"로, paths를 빈 값으로 바꾼 것
```

| 입력 | 도구 발견 | 모델 후보 |
|---|---|---|
| producer / analyzer | `tool` / 분석기 ID(예: `go.vet`) | `model` / `review` |
| rule | 도구 규칙 ID | 원인 분류 `candidate:<검증기 category>`(판정이 있을 때), 없으면 `candidate:unclassified` |
| paths | 진단 위치의 snapshot 상대 경로 | 후보가 인용한 코드·테스트 발췌의 경로 집합(없으면 문서 경로) |
| symbols | 둘러싼 심볼(분석기가 줄 때만) | 인용 발췌의 심볼 집합 |
| context | `unavailable` | `unavailable` |
| condition | 정규화한 도구 메시지: 파일 위치(`a.go:12:3`)→`<pos>`, `line N`→`line <n>`, 공백 압축 | 연결된 도구 관찰의 (도구, 규칙, 경로, 정규화 메시지) 집합 |

**단계가 적은 문제**(생성기 43부터, [A207](DECISIONS.md#분석-단계), [A216](DECISIONS.md#분석-단계)). producer는 `model`, analyzer는 `stages`이고 condition은 비어 있다.

| 문제 | rule | paths | symbols | 식별 |
|---|---|---|---|---|
| 코드 위치가 있고 둘러싼 선언을 찾음 | `candidate:<category>` | 문제의 파일 | 위치를 둘러싼 선언의 이름(단계 기록의 `symbols`) | 강함. 사람의 판정이 이어진다 |
| 코드 위치가 있고 선언이 없음 | `candidate:<category>` | 문제의 파일 | 없음 | 약함 |
| 코드 위치가 없음 | `check:<단계>.<실패한 확인의 결과>`, 이어진 확인이 없으면 `check:<단계>.problem` | 없음 | 점검 항목 id, 없으면 문제 id | 저장된 점검 목록의 항목이면 강함, 아니면 약함([A224](DECISIONS.md#분석-단계)) |

- 선언의 이름은 플랫폼이 스냅샷의 줄에서 읽는다. 모델이 적은 이름은 쓰지 않는다.
- 같은 함수에 있는 같은 종류의 문제 둘은 식별이 같고, 비교에서 모호한 묶음이 된다.
- 저장된 점검 목록의 항목은 다음 분석에서도 같은 id다. 분석이 그 항목을 받고 시작했으면 `analysis.checklist[].saved`가 `true`다. 이번 분석이 새로 만든 항목의 id는 다음 분석이 저장된 목록으로 받은 뒤부터 강한 식별이 된다.

**공통 규칙.**

- 줄·열 번호, snapshot·run·attempt ID, 모델이 쓴 제목·서술, 근거 인용 순서는 입력이 아니다. 줄 이동이나 제목 변경은 같은 식별을 유지한다.
- 프로젝트와 source variant는 해시 입력이 아니라 비교 범위다. 판정은 프로젝트 단위, 기준 보고서는 source variant 단위로 찾는다.
- 한 보고서 안에서 식별은 유일하지 않다(같은 파일·규칙·메시지의 진단 두 개). 비교와 판정은 식별을 묶음 키로 다루고 하나씩 짝짓지 않는다.
- 보고서에는 `fingerprint`와 `fingerprint_basis`(scheme, producer, analyzer, rule, paths, symbols, context, move_key)를 저장한다. 정규화한 condition은 도구 원문이므로 저장하지 않고 해시에만 쓴다.
- 코드 문맥 해시는 없다(`context: unavailable`). 관리 서버는 snapshot 원문을 갖지 않고 현재 산출물이 정규화 문맥을 싣지 않는다. 그래서 같은 파일·규칙·메시지의 진단은 같은 식별을 공유하고 모호한 묶음이 된다.
- **약한 식별.** 심볼도 연결 관찰도 없는 모델 후보는 경로만으로 식별된다(`move_key` 비어 있음). 같은 파일의 서로 다른 문제가 같은 식별을 가질 수 있다.
- builder 2 이하 보고서의 식별(`go-vet-fp-v1:…` 등)은 저장된 그대로 읽는다. 다시 계산하거나 변환하지 않는다.
- 새 분석기 decoder는 `ToolFingerprint`로 식별을 만들고 성공한 작업의 `processed_paths`를 채워야 그 분석기의 사라진 발견이 `resolved_observed`가 될 수 있다. 채우지 않으면 사라진 발견은 항상 `location_not_inspected`다.

## run 비교

비교는 같은 프로젝트의 게시된 두 리비전을 대조한다. 저장 테이블 없이 요청마다 불변 보고서 본문과 run 사실로 다시 계산한다([`internal/history`](../internal/history/compare.go), 순수 함수). 비교는 불변 보고서에서 결정적으로 계산되므로 파생 테이블은 원천과 어긋날 위험만 더한다. 경로·권한은 [API](API.md)에 있고 응답 예시는 [`examples/comparison.json`](../examples/comparison.json)이다.

### 기본 기준

기준을 지정하지 않으면 같은 프로젝트에서 이 run보다 먼저 만든 run 중 다음을 모두 만족하는 가장 최근 run의 가장 최근 리비전이다.

- source variant가 같다. 그 run의 프로젝트 설정 `source`(Git 저장소+브랜치 또는 source root+경로)가 같다.
- 요청의 `profile`과 `scope`가 같다.
- 같은 pull request다. pull request run은 같은 번호의 pull request run만, 다른 run은 pull request가 없는 run만 기준으로 삼는다.
- 보고서가 `completed` 또는 `partial`이고 builder 3 이상이다. `failed`·`cancelled` 보고서는 기본 기준이 아니며, 명시하면 비교할 수 있다.

응답의 `baseline.selection`은 `default` 또는 `explicit`이다. 기준이 없으면 `comparable=false`, `not_comparable_reason=no_baseline`이다. 한쪽이라도 builder 3 미만이면 `comparable=false`, `not_comparable_reason=fingerprint_scheme_differs`이고 run 차이(`builder_version` 등)만 보여준다.

**단계로 분석한 보고서의 비교**([A207](DECISIONS.md#분석-단계)).

- 두 쪽 모두 `analysis`가 있으면 모든 발견을 비교하고(`compared: all_results`) `stages`에 두 분석의 단계 상태를 나란히 싣는다. 한쪽에만 있는 단계는 다른 쪽이 null이다.
- 한쪽에만 있으면 도구 결과만 비교한다(`compared: tool_results`). 모델이 적은 발견은 세지 않고 `stages`는 비어 있다.
- 저장된 점검 항목에서 나온 코드 위치 없는 문제는 다시 해 본 결과로 고쳐짐을 센다. 이번 분석이 같은 모델과 지침으로 그 항목의 같은 확인을 다시 해 통과했으면 `resolved_observed`다. 다시 해 보지 않았으면 `absent_unverified`다.

  | 실패했던 확인 | 통과로 보는 결과 |
  |---|---|
  | 테스트(`check:test.fail`) | 그 항목의 테스트가 `pass` |
  | 앱 확인(`check:app.fail`) | 그 항목의 앱 확인이 `pass` |
  | 부하에서 틀어진 값(`check:load.broken`) | 그 항목의 함께 바꿔 본 결과가 모두 `correct` |

- 단계가 적은 문제의 이유는 그 문제를 적은 단계가 정한다. 관찰한 쪽에서 그 단계가 못 함이나 해당 없음이면 `model_review_not_performed`, 일부면 `model_review_partial`, 모델이나 지침이 다르면 `rules_changed`다. 단계가 같은 조건으로 끝났는데 다시 나오지 않은 문제는 `model_absence_not_observation`이다.

### 항목 상태

| 상태 | 조건 |
|---|---|
| `new` | 이번에만 있다. 기준 run이 이 위치를 같은 방식으로 볼 수 없었다면 `reason`에 그 이유를 단다. |
| `persisting` | 양쪽에 있고 개수·심각도·검증 상태·영역이 같다. 줄 위치만 다르면 `changes: ["lines"]`인 persisting이다. |
| `changed` | 양쪽에 있고 `count`·`severity`·`validation`·`category` 중 하나가 다르다(`changes`에 적는다). |
| `resolved_observed` | 기준에만 있고 아래 조건을 모두 확인했다. 도구 발견과, 저장된 점검 항목을 다시 해 본 [단계의 문제](#기본-기준)만 가능하다. |
| `absent_unverified` | 기준에만 있고 아래 조건 중 하나라도 확인되지 않는다. `reason`이 필수다. |

**도구 발견의 `resolved_observed` 조건.**

- 이번 run이 같은 source variant·scope에서 같은 분석기를 성공적으로 실행했다. task 성공, 성공 exit class, 부분 파싱 아님, 산출물 거부 아님, 처리 파일 수 확인이 모두 맞아야 한다.
- 그 분석기의 `processed_paths`가 발견의 모든 경로를 포함한다.
- 도구 버전이 양쪽에서 알려져 있고 같다.
- 규칙 문맥이 양쪽에서 알려져 있고 같다.
- 이번 run의 도구가 그 진단을 소스 안 억제로 숨겼다고 보고하지 않았다.
- 이번 run의 도구가 그 규칙의 억제를 보고하지 않는 방식도 아니다. 그 방식은 `source_suppressions=honored`이거나 그 규칙이 `unreported_suppression_rules`에 있는 경우다.

단일 파일의 도구 발견을 비교할 때 두 실행에 그 파일을 처리한 성공 행이 있으면 도구 버전, 규칙 문맥과 억제 처리도 해당 행을 기준으로 확인한다. 처리 경로를 일부만 기록한 성공 행은 함께 비교한다. 두 실행 중 한쪽에서 파일을 처리한 행을 확인할 수 없으면 분석기 전체의 규칙 문맥을 사용한다.

같은 식별의 진단을 이번 실행의 성공 행이 계속 관찰하고 있으면 발견 목록에서 사라져도 `absent_unverified`로 남긴다. 예를 들어 관리 JS와 구문 검사에서 같은 호출을 지적해 한 건만 표시해도 원시 진단은 유지된다.

**사라짐은 해결이 아니다.** 도구 실패·산출물 거부·부분 파싱·미계획·범위 축소·파일 미분석·도구 버전이나 규칙 문맥 변경·버전 미상·source variant 차이 때문에 사라진 발견은 `absent_unverified`와 이유로 남는다. 모델이 후보를 다시 내지 않은 것은 관찰이 아니므로 `resolved_observed`가 되지 않는다. 모델 후보의 해결은 사람 판정(`fixed_by_user`), 도구 관찰, 저장된 점검 항목의 확인이 통과한 기록으로만 남는다.

### 이유 코드와 우선순위

| `reason` | 뜻 |
|---|---|
| `source_variant_differs` | 두 run의 source variant가 다르다. |
| `excluded_by_repository_settings` | 관찰한 쪽 저장소 설정 파일이 발견 경로를 제외했다(분석하지 않음, new에서는 기준 쪽이 제외했다). 모델 후보에도 쓴다. |
| `rule_disabled_by_repository_settings` | 관찰한 쪽 저장소 설정 파일이 그 분석기의 규칙을 껐다. |
| `scope_reduced` | 관찰한 쪽 scope가 발견 경로를 덮지 않는다. |
| `check_not_run` | 관찰한 쪽에 그 분석기 결과가 없고 task도 계획되지 않았다. |
| `check_failed` | 계획했지만 수락된 결과가 없거나, 실행이 실패해 위치를 검사하지 못했다. |
| `location_not_inspected` | 분석기는 성공했지만 처리 경로가 발견 경로를 포함하지 않는다. |
| `suppressed_in_source` | 관찰한 쪽 도구가 같은 fp2의 진단을 억제됨으로 보고했다(new에서는 기준 쪽이 억제했다). |
| `active_observation_remains` | 현재 보고서의 발견 목록에서 사라졌지만 성공한 도구 작업의 원시 관찰에 같은 fp2의 활성 진단이 남아 있다. |
| `rules_unknown`, `rules_changed` | 도구 버전을 모르거나 다르다. 모델 후보에서는 역할·모델·지침 digest가 다르면 `rules_changed`다. |
| `rule_context_unknown`, `rule_context_changed` | 한쪽 규칙 문맥을 모르거나(문맥이 없는 행, 저장소 설정을 읽으면서 파일을 기록하지 못함) 규칙 팩·버전·선택·저장소 설정 모드·설정 digest·억제 처리 중 하나가 다르다. |
| `source_suppressions_hidden` | 현재 쪽 도구가 그 규칙의 억제를 적용하고 숨긴 진단을 보고하지 않는다(예: staticcheck U1000). |
| `model_review_not_performed`, `model_review_partial` | 관찰한 쪽 AI 검토가 수행되지 않았거나 일부만 수행됐다. |
| `model_review_not_requested` | 관찰한 쪽 실행이 AI 검토를 요청하지 않았다(`not_requested`). 해결도 악화도 아닌 다른 범위다. |
| `model_absence_not_observation` | AI 검토는 같은 조건으로 수행됐지만 다시 내지 않은 것은 해결 관찰이 아니다. |

도구 발견의 이유는 다음 순서로 처음 맞는 하나다: source variant → 저장소 설정(제외 → 끈 규칙) → scope → 미실행·실패 → 위치 미검사 → `suppressed_in_source` → `active_observation_remains` → 도구 버전 → 규칙 문맥 → `source_suppressions_hidden`.

go vet 문서에는 규칙 팩이 없어 builder 4 decoder가 `codeye-go-vet-default` v1을 합성해 행에 쓰고, 문맥이 없는 builder 3 go vet 행은 비교가 같은 문맥을 합성한다. 그래서 builder 3과 4의 go vet 보고서는 서로 비교된다. 다른 분석기의 문맥 없는 행은 `rule_context_unknown`이다.

### 모호한 묶음과 이동 후보

- `ambiguous`: 한쪽에 같은 식별의 발견이 여럿이면 true다. 상태는 묶음 전체로 정하고 하나씩 짝짓지 않는다.
- `move_candidates`: `move_key`가 같고 경로만 다른 새 항목과 사라진 항목을 서로 가리킨다. 이동·이름 변경 후보로만 보여주고 자동으로 합치거나 판정을 옮기지 않는다.

### 차이 목록과 집계

- `differences`는 값이 다른 항목만 싣는다. 키는 다음과 같다.
  - `source_variant`, `source_revision`(커밋 SHA 또는 manifest digest), `profile`, `scope`, `builder_version`
  - `repository_settings`: 상태와 설정 파일 digest 앞 12자. 생성기 33 이하 리비전 쪽은 값이 없다.
  - `tool:<analyzer>:version|rule_context|severity_table|result|processed_files`
  - `ai_review`, `review:<role>`(모델·지침 digest)
  - `analysis_model`, `analysis_guide`: 단계들이 쓴 모델과 effort, 단계 지침의 digest 앞 12자. `analysis`가 없는 쪽은 값이 없다.
- 화면은 비교 대상의 환경·규칙·범위 차이를 이 목록으로 상단에 보인다. 문서 대조 호출의 차이는 `review:contract`에 기록한다. 발견의 비교는 발견을 만드는 역할들의 모델과 지침을 사용한다.
- `rule_context` 차이 값은 `pack@version [선택] config=<모드>[:설정 digest 앞 12자|:unrecorded] suppressions=<모드>[ unreported=<규칙,…>]`이고 문맥이 없는 행은 `unknown`이다.
  - 설정 digest 앞부분은 코드 미포함 내보내기에서 빼는 값이지만, 비교 응답은 코드 포함 보고서를 읽을 수 있는 같은 프로젝트 읽기 권한자에게만 가고 이미 fp2 식별을 싣는다.
- `severity_table` 차이 값은 분석기 행이 적용한 기본 심각도 표 ID이고 표가 없는 행(builder 21 이전)은 `none`이다.
  - builder 23부터 `+<경로 규칙>`이 붙는다. 예: `codeye-go-vet-default/1+paths.2`. builder 23 보고서는 `+paths.1`이다.
  - 표나 경로 규칙의 버전만 달라도 값이 다르다.
  - 두 쪽의 표가 다르면 도구 발견의 심각도 차이는 이 표 차이 하나로 보고 발견별 `changes`에 `severity`를 넣지 않는다. 같은 식별의 도구 발견은 `persisting`으로 남는다. 모델 발견과 같은 표를 쓴 두 쪽의 심각도 차이는 그대로 변경이다.
- `counts`는 entry(식별) 단위 상태 수다. `unidentified`는 fp2 식별이 없어 비교하지 않은 발견 수(현재·기준)다.
- 비교는 두 리비전 사이만 본다. 첫 발견 시각과 run 사이 연속 이력은 계산하지 않는다. [프로젝트 추세](#프로젝트-추세)도 run마다 기본 기준과의 이 비교를 하나씩 쓴다.

## 사람 판정

사람 판정(disposition)은 발견 식별에 이유·기간·범위·기록자와 함께 남긴다. 경로·헤더·오류는 [API](API.md)에 있고 예시는 [`examples/finding-reviews.json`](../examples/finding-reviews.json)이다.

### 판정 기록

판정 값은 `open`, `acknowledged`, `accepted_risk`, `false_positive`, `fixed_by_user`, `suppressed` 중 하나다. 판정 기록 하나는 프로젝트·fingerprint의 다음 version(1부터 빈틈없이 증가)이며 다음을 갖는다.

- 사유: 필수, 공백 제외 1..2000자
- 선택 만료 시각: 미래 시각만
- 선택 경로 범위: snapshot 상대 경로 접두사. 그 경로와 그 아래에만 적용한다. glob은 받지 않는다.
- 기록자, 기록 시각(DB 시각)
- 사람이 판단한 게시 보고서의 발견: `run_id`, `revision`, `finding_id`. 그 본문에 같은 fingerprint로 있어야 한다.

`open`은 만료·경로 범위를 갖지 않는다. 판정 행은 수정·삭제·TRUNCATE할 수 없고(DB trigger) 이 행들이 감사 기록이다. 판정 기록 권한은 프로젝트 소유자·manager·runner이고 viewer는 읽기만 한다.

### 적용 규칙

적용하는 판정은 fingerprint마다 최신 version 하나다.

| `review_match` | 뜻 | 현재 판정 |
|---|---|---|
| `none` | 판정 없음 | `open` |
| `applied` | 적용 중 | 판정 값 |
| `candidate` | 같은 식별이 그 리비전에 여럿이거나 식별이 약하다. 사람이 그 발견에서 다시 판정해야 적용된다. | `open` |
| `expired` | 만료 시각이 지났다(DB 시각 기준) | `open` |
| `out_of_scope` | 경로 범위가 발견 경로를 모두 덮지 않는다 | `open` |
| `reverted` | 최신 판정이 `open`이다 | `open` |

판정이 직접 가리킨 발견(같은 run·리비전·finding ID)에는 식별이 약하거나 모호해도 현재 판정으로 적용한다. 그 밖에는 그 리비전에 같은 식별이 하나뿐이고 식별이 약하지 않을 때만 자동 적용한다.

이 규칙의 결과로 다음 제약이 생긴다.

- 모호한 묶음에서 한 발견을 판정한 뒤 같은 묶음의 다른 발견을 판정하면 앞의 판정은 후보(열림)로 돌아간다. 이후 run의 게시 시점에도 그 묶음에는 고정되지 않는다.
- 원인 분류·경로·심볼이 모두 같은 다른 모델 후보가 이후 리비전에 하나만 있으면 강한 단일 일치로 보아 판정을 이어받는다. 원인 분류는 검증기 category 수준이라 같은 심볼의 서로 다른 결함을 구분하지 못한다.

### 게시 시점 판정과 현재 판정

- **게시 시점.** 보고서를 만들 때 프로젝트의 fingerprint별 최신 판정을 위 규칙(직접 지정 예외 없이)으로 발견의 `disposition`·`disposition_version`에 고정한다. 판정 집합은 `input_digest`에 들어가며, 이후 판정이 바뀌어도 그 리비전 본문은 바뀌지 않는다. 과거 리비전을 열면 그 리비전의 게시 시점 판정이 보인다.
- **현재.** 비교 응답의 `findings[]`가 발견마다 `publication_disposition`, `current_disposition`, `review_match`, 최신 `review`를 따로 준다.
- **집계.** 숨김 판정(`accepted_risk`, `false_positive`, `suppressed`, `fixed_by_user`)은 조치 집계와 우선 확인에서 빠지고 `hidden_findings`로 센다. `total_findings`·원시 진단·비교에는 그대로 남는다. 비교 응답의 `summary.at_publication`은 저장된 `summary`이고, `summary.current`는 지금의 판정으로 그 생성기의 규칙에 따라 센다.
- 일괄 판정, 이동 후보로의 판정 이전, 첫 발견 시각 이력은 없다.

## 프로젝트 추세

프로젝트를 반복해서 분석하는 사람이 코드가 나아지는지 한눈에 보도록 최근 실행마다 조치 항목, 새로 생긴 것과 해결된 것, 분석 시간을 보인다(REQ-040, A95). 경로는 `GET /projects/{id}/trend`([API](API.md#프로젝트-추세))이고 예시는 [`examples/project-trend.json`](../examples/project-trend.json)이다. 계산은 [`internal/history/trend.go`](../internal/history/trend.go)와 [`internal/httpapi/trend.go`](../internal/httpapi/trend.go)에 있다.

| 값 | 원천 |
|---|---|
| 점 | 실행 기록과 같은 run(pull request run·경로 범위 run 포함), 최신순 최근 `limit`개(기본 20, 최대 50). 입력이 같아 생략된 `skipped` run은 분석하지 않았으므로 점이 아니다. 그 입력의 결과는 기준 run의 점이다([실행](EXECUTION.md#입력이-같은-예약-실행의-생략)). 상태·요청·시작·종료 시각과 걸린 시간은 실행 기록과 같은 규칙이다. |
| 조치 항목 | 그 run의 최신 게시 리비전의 게시 시점 집계(저장된 `summary.actionable_findings`, 비교 응답의 `summary.at_publication`과 같다). 리비전에 고정된 판정으로 센 값이라 이후의 판정이 과거 점을 바꾸지 않는다. 현재 판정으로 다시 센 값은 실행 화면의 비교에서 본다. |
| 합친 결과 | 그 리비전이 [같은 결함으로 합친](#같은-결함의-검토-결과-합치기) AI 검토 발견의 수(`report.merged_findings`, 생성기 32부터, 그 전은 0). 합친 결함은 조치 항목에 한 번만 세므로 생성기 31 이하 리비전보다 조치 항목이 줄 수 있다. 화면은 그 점의 조치 항목 옆에 수를 적고, 그런 점이 있으면 표 위에 세는 방식이 바뀌었다고 적는다. 새로 생긴 것·해결된 것은 영향이 없다. |
| 기준이 바뀔 때 | 기본 기준은 요청할 때 고른다. 먼저 요청한 실행이 나중에 게시되거나 기준 실행의 보고서가 정리되면 그 점의 기준과 새로 생긴 것·해결된 것이 바뀔 수 있다(판정은 바꾸지 않는다). |
| 기준 | 비교 화면의 기본 기준과 같은 정의(같은 SQL 한 벌)다. 같은 source variant·profile·scope·pull request의 직전 completed·partial fp2 보고서다. |
| 새로 생긴 것·해결된 것 | 그 기준과의 비교(`internal/history.Compare`)의 entry 상태 수(`change.counts`)에서 온다. 새로 생긴 것(`change.new`)은 이유가 없는 `new`만이고, 이유가 붙은 것(기준이 같은 조건으로 볼 수 없던 것)은 `change.new_left_out`으로 따로 준다. 해결된 것은 `resolved_observed`만이고 `absent_unverified`는 더하지 않고 따로 보인다. |

**비교하는 점과 하지 않는 점.** 그 run과 기준이 둘 다 게시된 보고서(`completed`·`partial`)를 갖고 둘 다 fp2이면 센다. 아니면 숫자 대신 처음 맞는 이유 하나를 싣는다.

| 이유 | 뜻 |
|---|---|
| `no_report` | 게시된 보고서가 없다(대기·진행 중이거나 스냅샷 고정 전에 끝난 run). |
| `report_failed`, `report_cancelled` | 실패·취소한 run이다. 집계도 싣지 않는다(0건으로 읽히지 않게). |
| `no_baseline` | 같은 조건의 이전 보고서가 없다. |
| `fingerprint_scheme_differs` | 한쪽이 fp2 이전 보고서다. |
| `report_unreadable` | 이 run의 보고서를 더는 읽을 수 없다(본문 검증 실패, 창을 읽은 뒤 삭제·보존 기한 정리, run 요청을 해석할 수 없음). `report`는 null이다. |
| `baseline_unreadable` | 기준 run의 보고서를 더는 읽을 수 없다. 이 run의 집계는 그대로 보인다. |
| `not_computed_yet` | 요청의 제한시간 전에 계산하지 못했다. 응답은 `partial: true`이고 다시 요청하면 보관한 값에서 이어 간다. |

한 run의 보고서를 읽지 못해도 추세 전체는 실패하지 않는다. 그 점과 그 run을 기준으로 둔 점만 이유를 갖고, 읽지 못한 것은 보관하지 않아 고친 뒤 다시 읽는다. 서버는 그 리비전을 로그에 남긴다. 비구성원만 프로젝트 전체의 404다(A95).

**일부 완료한 쪽이 있는 비교.** 보고서는 `partial`이 흔하다. 정적 분석 작업 하나의 실패, 미지원 언어, 하지 않은 AI 검토가 그 원인이다. 그래서 한쪽이 `partial`이어도 비교하되, 양쪽이 모두 같은 조건으로 살펴본 항목만 센다.

- 새로 생긴 것은 이유가 없는 `new`, 해결된 것은 `resolved_observed`뿐이다.
- 그 옆에 다음을 적는다: 이 실행이나 기준 실행이 일부 완료라는 것, 기준이 볼 수 없던 새 항목의 수(`new_left_out`), 사라졌지만 해결을 확인하지 못한 수(`absent_unverified`). 자리는 그래프의 "*", 점의 이름, 표의 "세지 않은 것" 칸이다.
- 둘 다 `completed`여도 세지 않은 것이 있으면 같이 적는다.

추세는 run마다 독립된 두 리비전 비교이며 첫 발견 시각이나 run 사이의 연속 이력이 아니다(A95).

- **비용.** 창은 행만 읽는 한 문장이다(보고서 본문 없음).
- 본문에서 얻는 값(리비전의 집계·AI 검토 상태, 쌍의 비교 수)은 불변 리비전의 함수이므로 서버 프로세스 안에 run·리비전을 열쇠로 보관하고 무효화하지 않는다.
- 새 게시는 새 열쇠이고, 판정은 게시 시점 값을 바꾸지 않는다.
- 처음 요청은 필요한 본문을 하나씩 최대 2×`limit`번 읽고 얻은 값을 곧바로 보관한다.
- 요청 전체의 제한시간(20초)에 닿으면 계산한 점과 `not_computed_yet` 점을 `partial: true`로 돌려주고, 다음 요청이 이어 간다.
- 보관은 항목 수(8192)로 제한하고(가장 오래된 것부터 고리 순서로 잊는다) 재시작하면 비운다.
- 제한시간은 서버의 쓰기 제한(30초) 안에 답이 나가도록 정했다.
- controller가 여럿이어도 같은 값을 각자 다시 계산할 뿐이다.
- 저장 테이블은 만들지 않는다.

**화면.** 프로젝트 화면의 "추세" 탭이다. 첫 화면(분석 탭)에는 차트를 두지 않는다는 원칙을 지키고, 탭을 열 때 그 코드와 자료를 읽는다. 그래프는 SVG 한 장의 세 칸(조치 항목, 새로 생긴 것·해결된 것, 걸린 시간)이고 왼쪽이 오래된 실행이다.

- 조치 항목은 완료한 실행이 채운 원 ●, 일부 완료한 실행이 빈 삼각형 △이고 점 위에 수를 적는다. 보고서 없음·실패·취소는 0의 자리가 아니라 축 아래의 ✕로 그린다. 선은 각 실행을 그 기준 실행과 잇는다. 그래서 경로 범위나 pull request처럼 조건이 다른 실행과는 이어지지 않는다.
- 이전 방식의 분석과 열세 단계의 분석은 세는 것이 다르다. 둘이 함께 보이면 열세 단계만 남는 첫 실행의 왼쪽에 세로 점선을 긋고, 그 실행의 이름과 세는 기준이 다르다는 것을 그래프 위에 적는다(A247).
- 새로 생긴 것은 가운데 선 위로 "+N", 해결된 것은 아래로 "−N" 막대다. 세지 않은 것이 있는 비교는 "+N*"이다. 비교하지 않은 실행은 "–"이다. 색은 뜻을 되풀이할 뿐이고 모양·방향·부호가 뜻을 나른다. 색은 공유 토큰을 쓰므로 밝은 테마와 어두운 테마가 같다.
- 실행마다 그 열 전체가 링크다. 링크 이름은 SVG `<title>` 하나이고 마우스를 올리면 같은 글이 보인다.
  - 비교한 실행은 그 실행 화면을 기준과 함께 "이전 실행과 비교"에 초점을 두고 연다(`…/runs/{run}/compare/{기준}/comparison`). 비교하지 않은 실행은 실행 화면을 연다.
  - 키보드로 왼쪽부터 차례로 가고, 초점은 열 테두리로 보이며, 링크 이름은 요청 시각("12월 2일 09:00 실행")·상태·수·세지 않은 것·이유·걸린 시간을 모두 말한다.
  - x축에는 짧은 날짜(월/일)만 적는다.
  - 그래프의 기호(✕, –, *, +N, −N)와 날짜 형식은 이름표 목록([`trend-ko.ts`](../web/src/locales/trend-ko.ts))에 있다.
- 열은 실행마다 최소 32px(누르기 쉬운 크기)이고, 가장 긴 값 이름표(예: "+4321*")가 들어가도록 넓힌다. 수는 줄여 쓰지 않는다. 실행이 많아 화면보다 넓어지면 실행 부분만 가로로 움직이고 페이지는 옆으로 밀리지 않는다. 칸 이름과 왼쪽 축의 수는 그 자리에 남는다. 처음에는 최신 실행이 보이고, "최근 50개 보기"로 오래된 실행이 더해져도 보던 자리를 지킨다. 실행이 몇 개뿐이면 화면 폭에 맞춰 모두 보인다.
- 높이는 가장 큰 값에 비례한다. 값 몇 개(칸마다 0보다 큰 값의 4분의 1까지)가 나머지의 가장 큰 값보다 5배 이상 크면 그 값만 줄여 그린다. 줄인 값은 점선 위의 점이나 끊긴 막대이고, 적힌 수는 그대로다. 왼쪽 축은 줄인 가장 큰 값과 나머지의 가장 큰 값을 함께 적고, 그런 값이 있을 때만 범례에 설명이 있다(A246). 걸린 시간 칸의 이름은 가장 오래 걸린 실행의 시간을 적는다.
- 그래프 아래에 같은 값의 표(최신순)가 있다. 좁은 화면에서는 다른 표처럼 칸마다 머리글을 붙인 행으로 쌓인다. 비교하지 않은 행은 세 칸을 합쳐 "셈하지 않음: 이유"를 적는다. 비교한 행의 "세지 않은 것" 칸은 일부 완료한 쪽과 세지 않은 수를, 없으면 "없음"을 적는다. 기준 칸은 기준 실행 화면과 "비교 보기"(점과 같은 주소)로 간다.
- 실행이 없으면 없다고, 하나뿐이면 한 번 더 분석하라고, 비교한 실행이 없으면 같은 조건으로 보고서가 있는 실행이 둘 있어야 센다고 적는다. 더 오래된 실행이 있으면 "최근 50개 보기"가 있고, 50개를 보여도 더 있으면 그렇다고 적는다. 다시 읽는 동안 탭은 바쁨(`aria-busy`)을 알리고 보이던 추세를 그대로 둔다. 제한시간으로 일부만 계산된 답이면 "일부만 계산됐습니다"와 "다시 불러오기"가 나온다.
- 새로 생긴 것과 해결된 것의 목록은 그 실행 화면에 열린 보고서의 "이전 실행과 비교"에서 본다. 점이 연 주소(`…/comparison`)는 보고서의 첫 화면 대신 그 절을 펼치고, 비교를 읽은 뒤(실패해도) 한 번 그 절을 화면에 보이고 제목에 초점을 둔다. 자리 표시 상태에서 이동하면 내용이 들어오며 화면이 밀리므로 기다리고, 이후 다시 읽어도 초점을 가져가지 않는다. 주소에 기준을 실으므로 추세가 센 쌍과 같은 쌍이 열린다.

## 용어와 문체

### 용어

읽는 사람이 보는 이름은 웹 화면, 웹 보고서, HTML·Markdown 내보내기, pull request 댓글에서 같다. 이름은 이름표 목록([`ko.ts`](../web/src/locales/ko.ts), [`report-ko.ts`](../web/src/locales/report-ko.ts), [`messages_ko.go`](../internal/report/messages_ko.go), [코드 문구 목록](../internal/report/reportui/code_labels_ko.json))에서만 정하고, 저장된 보고서 JSON에는 이름을 넣지 않는다. 그래서 이전 생성기의 보고서도 지금 이름으로 보인다.

| 용어 | 뜻 | 나오는 곳 |
|---|---|---|
| 프로젝트 | 등록한 소스와 그 분석·보고서 | 머리글 메뉴, 위치 표시 |
| 분석 | 새 분석 시작, 분석 설정, 예약 | 프로젝트 탭 |
| 실행 기록 | 프로젝트의 실행 목록 | 프로젝트 탭 |
| 추세 | 실행별 먼저 확인할 항목, 새로 생긴 것과 해결된 것, 걸린 시간 | 프로젝트 탭 |
| 설정 | 이름 바꾸기, 보관, 삭제 | 프로젝트 탭(소유자·manager) |
| 실행 | 분석 한 번. 요청 시각으로 부른다("12월 2일 12:22 실행") | 실행 화면, 위치 표시 |
| 소스 준비 · 환경 · 문서 · 빌드 · 기존 테스트 실행 · 정적 분석 · AI 코드 검토 · 보고서 작성 | 실행의 단계. 지금 하는 일 문장은 동사로 말한다("분석기를 실행하고 있습니다") | 실행 화면의 세부 단계, 프로젝트 목록 |
| 종합 · 환경 · 문서 · 정적 분석 · 구조·중복 · 비밀정보 · AI 코드 검토 · 분석 공백 | 보고서의 절 | 보고서 탭과 목차, 내보내기의 절 제목, 주요 분석 결과 표의 행 |
| AI 검토 | 모델이 환경·문서·코드를 읽고 판단하는 작업 전체 | 관리 설정, 도구 화면, 사유 문구, 개선 안내, 비교의 차이 목록 |
| AI 코드 검토 | AI 검토 가운데 코드를 읽고 후보를 찾아 근거로 검증하는 부분 | 절·단계·결과 표의 행 이름, pull request 댓글 |
| AI 코드 검토 범위 | 모델에 발췌를 보낸 파일·줄의 범위. 검증된 범위가 아니다 | 주요 분석 결과 표의 행 |
| AI 코드 검토 역할 | 환경 해석, 문서 해석, 후보 탐색, 진단 해석, 진단 분류, 검증, 문서 동작 추가 대조, 단서 후속 조사 | AI 코드 검토 범위와 실행 기록 |
| 도구 진단 | 정적 분석 도구가 규칙에 걸린 위치로 보고한 것. 결함 확인이 아니다 | 정적 분석 절, 종합의 접힌 도구 진단 |
| AI 후보 | AI가 코드나 문서를 읽고 낸 의심 | AI 코드 검토 절, 종합 |
| 재현됨 · 문제 의심 · 판단 보류 · 문제 아님 · 미검토 | AI 판단(`validation`, [검증 상태](#검증-상태)). AI 항목에만 붙는다 | 발견 카드, 발견 목록, 읽는 법 |
| 먼저 확인할 항목 | 재현됨·문제 의심인 주요 코드의 항목(`actionable_findings`). 생성기 36부터 심각도 정보와 테스트·예제 코드는 빠진다 | 종합, 추세, PR 댓글 |
| 기본 목록 · 참고 | 손볼 만한 결과와 한 번 접어 둔 결과([기본 목록과 참고](#기본-목록과-참고)) | 첫 화면의 수, 발견 목록, PR 결과 댓글 |
| 정적 분석 · 구조 · 중복 · 비밀정보 · AI 코드 검토 | 첫 화면의 영역(`summary.areas`) | 제목 옆 수, 내보내기 머리, PR 결과 댓글 |
| 테스트·예제 코드 | 테스트, 테스트 데이터, 예제, 벤치마크, 생성·외부 코드의 파일(`record.ResultPathClass`) | 참고 이유 |
| 저장소가 끈 규칙 | 저장소 설정이 끄거나 뺀 규칙·위치. 표시에만 쓴다 | 참고 이유 |
| 결론: 확인할 항목 있음 · 확인할 항목 없음 · 보류 | 실행의 결론(`quality_verdict`) | 실행 기록, 실행 화면, 내보내기 머리, PR 결과 댓글 |
| 근거 코드 | AI가 근거로 든 파일·줄 | 발견 카드, 수정 요청문 |
| 모델 직접 읽기 | 모델이 조사 중 스냅샷 파일을 직접 읽은 기록([모델 직접 읽기](#모델-직접-읽기)) | AI 코드 검토 범위와 실행 기록 |
| 열림 · 확인함 · 위험 수용 · 오탐 · 수정함 · 숨김 | 사람이 기록한 판정([판정](#사람-판정)). "판정"은 사람의 기록에만 쓰고 AI 쪽은 "AI 판단"이라 부른다 | 웹의 비교와 판정 화면, 발견 카드, Markdown·HTML 내보내기, 수정 요청문. 이름은 [코드 문구 목록](../internal/report/reportui/code_labels_ko.json)의 `dispositions` 하나에서 Go 렌더러와 웹이 함께 읽는다. 발견 카드의 빠른 판정 단추도 같은 이름이고, 열림으로 되돌리는 단추만 동작 이름 "다시 열기"다 |
| 분석 공백 | 분석하지 못했거나 일부만 분석한 범위. 0건은 통과가 아니다 | 분석 공백 절, 개선 안내 |

화면 이름은 "AI"를 쓴다("AI 후보", "AI 판단", "AI에 보낸 파일"). "모델"은 모델 설정과 기록에 남긴다. 보고서의 "읽는 법"은 이 표의 도구 진단, AI 코드 검토, AI 판단 다섯과 참고를 네 문장으로 풀이한다([읽는 법 문구](../internal/report/reportui/reading_guide_ko.json)).

### 문체

- 읽는 사람이 보는 문장은 합니다체로 쓴다.
  - 웹 화면, 웹 보고서, HTML·Markdown 내보내기, pull request 댓글, 사유·한계 문구와 웹의 안내가 모두 같다.
- 이름표, 표 머리글, 표지와 상태 글자는 명사구로 쓰고, 사유·한계 문구는 "…생략함 (미실행)"처럼 명사형으로 끝낸다.
- 모델이나 도구가 쓴 글(발견 제목, 발생 조건, 도구 메시지)은 자료이므로 바꾸지 않는다.
- 생성기가 보고서 JSON에 넣는 문장(도구 진단 발견의 조건·영향·확인 방법, 기본 심각도 근거, 스냅샷 설명 등)은 저장 자료라 생성기 버전을 올리지 않고는 바꾸지 않는다.
  - 생성기 29부터 이 문장도 합니다체로 쓰고, 영어 낱말은 한국어로 바꾸며(`snapshot`→스냅샷, `stream`→스트림 등) 뜻·코드·구조화 필드는 그대로 둔다(`stored_text_test.go`가 검사한다).
  - 이전 리비전의 문장은 저장된 그대로 보이며, 코드 미포함 내보내기가 이전 문장을 고정 문구로 알아보도록 이전 문장 목록을 남긴다(`stored_text_legacy.go`, `severity.LegacyReasons`).
- 이름표 목록의 문장 끝은 시험이 검사한다(`internal/report/vocabulary_test.go`, `web/src/vocabulary.test.tsx`).

## 웹 화면

웹은 `codeye serve`가 같은 origin에서 제공하는 단일 화면 앱([`web/src`](../web/src/App.tsx))이다. 모든 상태·수·판정은 서버 응답의 구조화 값이다. 화면 문자열은 [`web/src/locales`](../web/src/locales/ko.ts)에 분리되어 있다.

### 공통 표시 규칙

- 서버 응답은 화면에 쓰기 전에 형식을 검증한다. 예상과 다른 응답은 "응답 형식 오류"이고 추측해서 표시하지 않는다. 보고서는 항목 수·관찰 수·구조 지표 수가 `summary`와 맞지 않으면 거부하고, 비교는 `counts`가 entry 상태 수와 맞지 않으면 거부한다.
- run 상태·단계 상태·비교 상태·판정·사유는 열린 문자열이다. 모르는 값은 원문과 "알 수 없음"으로 보이고 성공·해결·숨김으로 읽지 않는다.
- 단계 상태와 실행 상태는 글자에 기호(◷ 대기, ◉ 진행 중, ✓ 성공, ✕ 실패, △ 일부만 완료 등)를 붙여 보이며 색만으로 구분하지 않는다. 비교 상태와 판정은 글자로 보인다.
- 새 분석을 시작해도 이전 게시 보고서를 감추지 않는다. 현재 실행과 마지막 게시 보고서를 함께 보인다.
- 연결이나 조회가 실패하면 마지막으로 받은 값과 확인 시각을 유지하고 재시도 경로를 보여준다. 오류에는 서버가 준 요청 ID를 함께 보인다.
- 모델 토큰 수·heartbeat·경과 시간은 완료율의 근거가 아니다.
- 불러오는 동안에는 나올 내용의 모양(목록 행, 표, 글 덩어리)을 한 자리 표시를 보이고, 그 글자 대안은 "불러오는 중…" 문장이다. 막대는 장식이라 보조 기술에 읽히지 않고, `prefers-reduced-motion: reduce`에서는 움직이지 않는다. 목록이 비면 비었다고 글로 말하고, 읽지 못하면 원인, 서버가 준 요청 ID, 다시 불러오기를 한 상자에 보인다.
- 화면의 각 부분은 구분선으로 나눈 구역이다. 카드 모양은 발견 항목과 할 일(개선 안내, 한 번만 보이는 링크)과 화면 전체가 한 상태인 경우(로그인, 연결 불가, 그리지 못한 화면)에만 쓴다.
- 접기는 앱과 보고서 모두 같은 표시를 쓴다. 요약 맨 앞의 꺾쇠는 닫혀 있으면 오른쪽, 열리면 아래를 가리킨다. 단추 모양 요약의 끝에 붙은 꺾쇠(근거 발췌 보기)는 열리면 위아래가 뒤집힌다. 메뉴(계정 메뉴, 내보낸 보고서의 절 메뉴)는 아래로 펼치는 메뉴 표시를 쓴다.
- 좁은 화면(640px 이하)에서 사용자·구성원·감사 기록·Git 공급자·도구 표는 옆으로 잘리지 않고 칸마다 머리글을 붙인 행으로 쌓인다.
  - 값이 빈 칸은 그 줄을 그리지 않는다.
  - 표의 머리글은 보이지 않게 남는다. 표에 명시한 표 역할 `table`·`rowgroup`·`row`·`columnheader`·`cell`이 쌓인 뒤에도 칸과 머리글을 이어 보조 기술이 칸마다 머리글을 읽는다.
  - 칸 앞에 보이는 머리글은 대체 글자가 비어 두 번 읽히지 않는다.
  - 행의 단추는 이름에 그 행의 사람을 담는다("dana 비활성화").
  - 프로젝트와 관리 화면의 탭, 보고서의 절 목록은 줄을 바꾸지 않고 옆으로 움직인다. 고른 탭은 화면 안에 있고, 옆으로 더 있는 쪽 끝에 화살표가 보인다.
- 불러오는 중 자리 표시의 알림 영역(`role="status"`)은 빈 채로 붙고 그다음에 "불러오는 중…"을 채운다. 글자를 담은 채 붙은 알림 영역은 화면 낭독기가 읽지 않을 수 있기 때문이다.
- 처리 중인 단추는 "등록 중…"처럼 글자가 바뀌고 `aria-busy`와 작은 회전 표시가 붙는다(움직임을 줄인 설정에서는 멈춘 표시). 쓸 수 없는 단추는 흐리게 하지 않고 읽을 수 있는 글자색으로 두며, 이유가 있으면 옆에 적는다.

### 세션

- 첫 화면은 세션 확인 중, 서버 연결 불가(재시도 버튼), 로그인 필요(링크 거부·만료·로그아웃 사유), 로그인됨 중 하나다.
- 로그인 링크의 토큰은 URL fragment에서 읽은 즉시 주소창에서 지운다.
- 인증 절차는 [API](API.md)에 있다.
- 머리글은 한 줄이다.
  - 표지, 메뉴 "프로젝트"와 "도구"(`codeye up`이 기록한 도구가 있으면 언어별 도구 표, 없으면 환경 진단 파일 보기), 관리자에게는 "관리", 그리고 계정 메뉴가 있다.
  - 계정 메뉴는 이름이 적힌 단추(펼침 상태를 `aria-expanded`로 알린다)와 그 아래 작은 패널이며, 패널 첫 줄은 모든 너비에서 로그인한 사람(표시 이름, 로그인 아이디, 관리자 표지)이고, 그 아래에 "비밀번호 바꾸기", 화면 색 선택, 로그아웃이 있다.
  - Esc로 닫으면 초점이 단추로 돌아가고, 초점이나 클릭이 밖으로 나가면 붙잡지 않고 닫힌다.
  - 휴대폰에서는 서비스 이름과 계정 이름을 접어 머리글이 한 줄에 들어간다.
  - 비밀번호를 정해야 하는 세션은 메뉴 없이 로그아웃 단추만 보인다.
- 로그인 화면과 연결 불가 화면은 터미널에서 실행할 명령(`codeye open`, `codeye up`)을 복사 단추와 함께 보인다.
- 브라우저 탭 제목은 보고 있는 화면·프로젝트·실행 상태를 따른다.

### 화면 주소

모든 화면은 주소의 fragment(`#/…`)에 자기 위치를 둔다. 서버는 어느 주소에나 같은 앱을 주므로 서버 경로가 늘지 않는다([`router.ts`](../web/src/router.ts)).

| 주소 | 화면 |
|---|---|
| `#/projects` | 프로젝트 목록 |
| `#/projects/{id}`, `…/runs`, `…/trend`, `…/members`, `…/audit`, `…/manage` | 프로젝트와 그 탭(분석, 실행 기록, 추세, 구성원, 감사 기록, 설정) |
| `#/projects/{id}/runs/{run}`, `…/compare/{run}` | 한 실행과 보고서, 고른 비교 기준 |
| `…/runs/{run}/findings/{발견 ID}`, `…/compare/{run}/findings/{발견 ID}` | 그 실행의 보고서를 발견 하나에서 연다([발견 카드의 동작](#발견-카드의-동작)) |
| `…/runs/{run}/comparison`, `…/compare/{run}/comparison` | 그 실행의 보고서를 "이전 실행과 비교"에 초점을 두고 연다([프로젝트 추세](#프로젝트-추세)) |
| `#/tools`, `#/doctor`, `#/account`, `#/admin`, `#/admin/{탭}` | 도구, 환경 진단 파일, 계정, 관리와 그 탭 |

- 화면이나 탭을 바꾸면 브라우저 기록에 남아 뒤로·앞으로 가기가 그 화면으로 돌아간다. 새로 고침과 복사한 주소는 같은 화면을 연다. 모르는 주소는 프로젝트 목록이다.
- 권한은 주소가 아니라 서버가 정한다.
  - 볼 수 없거나 삭제된 프로젝트의 주소는 "찾을 수 없습니다. 삭제되었거나 볼 권한이 없습니다."와 목록으로 돌아가는 링크를 보인다. 서버가 404로 답한 경우다.
  - 연결 오류나 서버 오류는 "프로젝트를 불러오지 못했습니다"와 오류 내용, 다시 불러오기를 보인다.
  - 프로젝트를 열 때마다 서버에서 다시 읽으므로, 다른 탭이나 다른 사람이 바꾸거나 지운 프로젝트가 목록의 옛 값으로 열리지 않는다. 지워졌으면 목록에서도 빠진다.
  - 목록을 새로 읽으면 새 첫 쪽이 덮는 범위에서 사라진 프로젝트도 빠진다.
  - 다른 프로젝트의 실행 ID를 붙인 주소는 그 실행의 상태·제목을 보이지 않고 그 실행을 더 읽지 않는다.
  - 이미 연 탭에 로그인 링크(`#launch=…`)를 붙여 넣어도 처음 열 때처럼 토큰을 주소에서 지운 뒤 로그인한다.
- `codeye up`이 주는 이전 형식의 링크(`#project=ID&run=ID`)도 연다. 로그인 토큰(`#launch=…`)은 읽은 즉시 지우고 주소를 그 실행의 주소로 바꾼다. 이전 형식을 새 주소로 바꿀 때는 기록을 늘리지 않는다.
- 화면마다 자기 내용만 보인다.
  - 프로젝트 목록(`#/projects`)에만 빠른 시작·등록 양식과 프로젝트 목록이 있다.
  - 프로젝트 화면은 위치 표시(프로젝트 › 이름), 머리글, 탭과 그 탭의 내용만 보인다. 머리글은 이름·소스·내 역할과 "새로 분석"이다.
  - 실행 화면은 탭 대신 위치 표시(프로젝트 › 이름 › 실행 기록 › 요청 시각)와 그 실행·보고서만 보이고 예약은 없다.
  - 위치 표시의 실행 이름은 보는 사람의 시간대로 적은 요청 시각이다. 예는 "12월 2일 12:22 실행"이고 올해가 아니면 연도를 앞에 붙인다. 실행을 읽는 동안은 "실행"이다. 실행 ID는 실행 세부 정보에 남는다.
  - "프로젝트 정보"와 "분석 설정" 접기는 머리글 아래 한 줄에 놓인다. 보고서의 절 탭이 그 아래 단계의 탐색이다.
  - 관리 화면은 제목과 한 줄 안내 다음에 탭을 두고, 서비스 주소는 "서비스" 탭에 있다.
- 화면이 바뀌면 키보드 초점이 새 화면의 제목으로 간다. 같은 화면 안에서 탭만 바꾸면 초점은 누른 탭에 남는다. 처음 연 화면은 초점을 옮기지 않는다.

### 프로젝트 목록과 단계 표시

목록은 구분선으로 나눈 행이다. 각 프로젝트 행은 이름(없으면 소스 요약), 소스 요약, 대표 실행 상태, 실제 진행 중인 단계 이름, "최근 보고서" 링크를 보여준다. 상태는 모두 같은 왼쪽 선에 기호와 글자로 놓인다. 대표 실행 선택과 단계 상태 계산은 서버가 하며([API](API.md)), 목록과 실행 상세는 같은 서버 집계를 읽는다. 실행은 [열세 단계](REQUIREMENTS.md#분석-단계)의 이름으로 보이고, 이전 방식으로 분석한 실행은 다음 이름으로 보인다.

| 화면 단계 | 볼 수 있는 일 |
|---|---|
| 소스 준비 | Git 또는 로컬 입력 고정 |
| 환경 | 모듈과 런타임·도구 조건 확인 |
| 문서 | README·하위 지침·설계 문서의 계약 확인 |
| 빌드·기존 테스트 실행 | 계획된 실행에만 나타난다 |
| 정적 분석 | 계획한 분석기 실행 |
| AI 코드 검토 | 독립 후보 조사와 호출부·반례 검증 |
| 보고서 작성 | 관찰·후보·범위를 묶어 게시 |

- 단계는 사용자가 읽는 순서로 놓는다. 실행 화면에서는 단계마다 카드이고 넓은 화면에서는 격자, 390px 같은 좁은 화면에서는 한 열이다. 실제로 둘 이상이 실행 중이면 모두 "진행 중"으로 보여준다. `no_tasks` 단계는 숨긴다.
- 실패·부분·취소 단계(또는 모르는 상태)가 있으면 주의 항목으로 보여준다. 진행 중 단계가 없는 대기 실행은 대기 사유를, 계획이 정해지기 전이면 "계획 중"을, 대기 중 단계가 있으면 그 단계를 보여준다. 대기열에 있다는 이유로 소스 준비를 시작했다고 표시하지 않는다.
- 단계 이름은 [분석 단계](REQUIREMENTS.md#분석-단계)의 이름이다. 끝내지 못한 단계는 셋까지 이름을 모두 적고, 넷부터는 "끝내지 못함: 빌드·실행 준비 외 3개 단계"처럼 한 번에 말한다. [단계의 진행](#단계의-진행)
- 단계 안에 성공과 실패·미지원·제외가 섞이면 "일부만 완료"와 각각의 건수를 보인다. 문서가 없어 문서 단계를 생략했으면 그 사유를 함께 보인다. 취소·복구 중에는 마지막 확인 단계와 시각을 유지한다.
- 단계 이름은 [용어](#용어)의 이름이고, 진행 문장은 동사로 말한다("분석기를 실행하고 있습니다"). 작업과 단계의 사유는 [코드 문구 목록](../internal/report/reportui/code_labels_ko.json)의 글로 보이며, 서버가 선언한 사유마다 글이 있는지 시험한다. 이 화면이 모르는 사유는 코드만 보이지 않고 "이 화면이 모르는 사유 (코드)"로 보인다.
- 나머지 활성 실행이 있으면 그 수를 함께 보인다. 실행 기록이 없으면 "· 분석 기록 없음", 단계 근거가 없는 실행은 "단계 기록 없음"과 확인 가능한 실행 상태를 보인다.
- "최근 보고서" 링크는 목록 자료가 가리키는 마지막 게시 보고서의 실행 화면(`#/projects/{id}/runs/{run}`)을 앱 안에서 연다. 그 화면은 그 실행의 최신 보고서 리비전을 보인다. 리비전에 고정된 HTML 내보내기는 실행 화면의 내보내기에서 받는다.
- 목록 위의 이름 검색란(보이는 글은 "프로젝트 이름 일부", 접근성 이름은 "이름으로 찾기")은 입력을 잠시 멈추면 서버에 이름 일부로 다시 묻는다. "보관된 프로젝트"를 켜면 보관한 프로젝트만 보이고 각 행에 "보관됨" 표지가 붙는다.
- 목록은 대표 실행이나 다른 활성 실행이 끝나지 않은 프로젝트가 있을 때만 5초마다 다시 조회한다. 탭이 숨겨지면 멈추고 다시 보이면 이어간다. 실패하면 마지막 값과 확인 시각을 유지하고 간격을 두 배씩 최대 60초까지 늘린다. 실행 요청·상태 변경·더 보기·프로젝트 등록이 조회를 다시 시작한다.

### 프로젝트 등록과 상세

- 등록 필수 입력은 Git URL+브랜치 또는 source root+상대 경로다.
- 이름은 비워 두면 서버가 정한다.
- 첫 화면은 모든 사용자에게 같고, 폴더 경로·Git 주소 입력과 분석 단추를 맨 위에, 프로젝트 목록을 그 아래 행으로 둔다.
- 빠른 시작이나 등록을 마치면 그 프로젝트(빠른 시작은 그 실행)의 화면으로 가고, 등록만 했으면 프로젝트 화면이 등록했다고 알린다.
- 프로젝트 화면은 이름·소스·내 역할과 주된 동작 "새로 분석"을 머리에 둔다(다른 탭에서는 "새로 분석…"이 분석 탭으로 옮겨 시작 단추에 초점을 둔다).
  - 그 아래에 실행을 막는 기능 공백(`execution_unavailable`, `report_unavailable`)을 보이고, 소스 상태(등록만 확인한 소스는 미검증), 프로젝트 ID, 설정 리비전, `source_access_unverified`는 "프로젝트 정보"에 접어 둔다.
- 프로젝트를 고르면 최근 실행(링크가 가리킨 실행이 있으면 그 실행)을 바로 열고, 다른 실행을 보고 있으면 "최근 실행 보기"를 보인다.
- 분석 탭에는 실행 패널과 예약 패널을 둔다.
- 실행 화면에는 예약 패널이 없고, 실행이 보고서와 함께 끝나면 상태·사유·시간·링크·다시 시도가 한 줄로 줄고 단계 목록은 "세부 단계"로 접히며 그 옆에 성공하지 못한 단계의 이름과 상태가 남는다(보고서 없이 끝난 실패·취소 실행은 단계 목록이 펼쳐진 채 남는다. 끝나지 못한 이유를 거기서 읽기 때문이다).
- 탭은 "분석", "실행 기록", "추세"([프로젝트 추세](#프로젝트-추세)), "구성원"이고, 소유자·manager에게는 "감사 기록"과 "설정"이 더 있다.

### 실행 기록과 설정

- **실행 기록** 탭은 프로젝트의 실행을 구분선으로 나눈 최신순 행으로 보인다. 자료는 `GET /projects/{id}/runs`이고 20개씩 "더 보기"로 읽는다.
  - 행마다 보이는 것: 상태 배지(기호와 글자), "보고서 열기" 또는 "열기" 링크, 요청 시각, 시작 방식(직접 요청·예약 시각·pull request 번호·웹훅), 분석 방식, 걸린 시간, 품질 판정, 소스 버전 앞 12자
  - 보고서가 없으면 품질 판정 자리에 "보고서 없음"이다. 모르는 값은 "아직 없음"이다.
  - 실행 ID는 보이지 않고 링크가 그 실행의 주소를 연다. 지금 보고 있는 실행은 표시가 붙는다.
- 실행이 보고서와 함께 끝나면 실행 화면에 "비교 기준"이 나와 같은 프로젝트에서 보고서가 있는 다른 실행을 고르게 한다. 고를 수 있는 실행은 실행 기록의 첫 쪽이다.
  - 진행 중인 실행에는 나오지 않는다. 고를 실행이 없으면 선택지는 나오지 않는다.
  - "자동"은 서버의 기본 기준이다([run 비교](#run-비교)).
  - 고른 기준은 주소 `…/compare/{run}`에 남고 비교 패널이 그 기준으로 다시 읽는다.
- **설정** 탭은 분석 선택(소스를 모델에 보냄, 저장소의 빌드 스크립트 실행, 의존성 받기), 이름 바꾸기, 보관과 보관 풀기, 저장소 설정 파일 무시, 삭제를 둔다. 분석 선택 밖의 것은 소유자·manager만 보이고, 삭제는 소유자만 한다.
  - 분석 선택은 소유자·manager가 켜고 끈다. 저장할 때마다 선택 전체를 `PUT /projects/{id}/analysis`로 보내고 다음 분석부터 적용한다. 서비스가 이 사용자에게 막은 선택(`not_offered`, `node_disabled`)은 등록 화면과 같은 이유와 함께 잠긴다. 다른 구성원에게는 저장된 값이 잠긴 상자로 보인다.
  - 보관한 프로젝트는 이름 옆에 "보관됨"을, 상세에 보관 시각과 "새 분석을 받지 않습니다"를 보이고 새로 분석 단추를 막는다.
  - 관리할 수 있는 사람에게는 설정 탭에서 보관을 풀 수 있다고, 그 밖의 사람에게는 소유자나 manager가 풀 수 있다고 적는다.
  - 예약은 "보관으로 멈춤"으로 보이고, 등록 양식 대신 보관 중에는 예약을 만들거나 켤 수 없다는 안내가 나온다.
  - 실행과 보고서는 그대로 열린다.
  - 빠른 시작의 입력이 보관한 프로젝트와 맞으면 실행을 요청하지 않는다. 보관된 프로젝트라는 안내와 그 프로젝트를 여는 링크를 보인다. 관리할 수 있으면 보관 풀기 링크다.
- 삭제 화면은 지워지는 것과 남는 것을 적고, 프로젝트 이름을 그대로 입력해야 단추가 켜진다.
  - 지워지는 것: 프로젝트 설정과 구성원, 모든 실행·보고서·비교 기록·사람 판정, 예약, 산출물 파일, CODEYE가 남긴 pull request 댓글·웹훅 처리 기록
  - 남는 것: 감사 기록의 삭제 사실, GitHub에 이미 올라간 댓글, 원본 폴더·저장소
  - 끝나지 않은 실행이 있으면 서버가 거절하고 그 이유를 보인다.
  - 삭제 뒤에는 목록으로 돌아가 "‘이름’ 프로젝트를 삭제했습니다."를 알린다. 지우지 못한 파일이 있으면 그 수와, 서비스 로그에 파일마다 위치를 남겼으니 서비스 관리자에게 알리라는 안내를 함께 보인다.
  - 한 번에 지울 수 없을 만큼 큰 프로젝트는 아무것도 지우지 않았다고 알리고 보관을 권한다.
  - manager에게는 삭제 단추 대신 "삭제는 프로젝트 소유자만 할 수 있습니다." 안내가 보인다.

### 실행 상세

- 웹의 수동 실행은 `latest_at_acquire`로 소스를 고정하고 열세 단계를 모두 한다([시작하기 전의 안내](#시작하기-전의-안내)). 범위는 전체 또는 입력한 경로다. 응답을 받지 못해 같은 요청을 다시 보내면 Idempotency-Key를 재사용한다.
- 실행 상태는 글자 배지로 보인다. 알 수 없는 상태는 원문과 안내를 함께 보인다.
- **지금 하는 일 한 문장.** 배지 아래에 지금 하는 일을 쉬운 말로 한 문장 쓴다.
  - 구조화된 실행 문서(run 상태, 단계 상태와 개수, 대기 사유)에서만 만들며 모델 문장이나 자유 문장을 읽지 않는다.
  - 진행 중인 단계마다 "소스 사본을 준비하고 있습니다", "분석기를 실행하고 있습니다. 검사 12개 중 5개 끝남", "모델이 코드를 검토하고 있습니다. 검토 작업 6개 중 2개 끝남", "보고서를 작성하고 있습니다"처럼 말하고, 둘 이상이 함께 진행 중이면 모두 말한다.
  - "N개 중"은 계획이 확정됐을 때만 쓴다.
  - 대기 중이면 대기 사유 문구가 그 문장이다.
  - 모르는 단계·사유·상태 코드는 본문에 나오지 않고 중립 문장이며 원문은 실행 세부 정보에서 본다.
  - 이 문장은 진행 막대의 글자 대안(`aria-labelledby`)이다.
  - 진행률에는 "추정"을 붙이고, 분모가 계획에 따라 바뀔 수 있다고 적는다.
  - 진행 막대·백분율·추정 설명은 노드가 일하고 있는 실행에만 있고, 끝난 실행과 취소 처리 중·`recovery_required` 실행에는 없다.
  - 그런 실행에서 저장된 상태가 아직 진행 중인 단계는 "멈추는 중"(취소 처리 중), "중단 여부 미확인"(`recovery_required`)으로 적는다.
- **경과 시간.**
  - 진행 중인 실행은 "시작한 지 12분", 대기 중이면 "대기 3분째"를 보이며 추가 요청 없이 5초마다 다시 센다. 앞은 노드가 맡은 시각부터, 뒤는 대기열에 마지막으로 들어간 이벤트부터 센다.
  - 시각은 브라우저 시계가 아니라 서버가 실행을 읽은 시각 `progress.checked_at`에 이 화면이 받은 뒤 지난 시간을 더해 계산한다. 그래서 두 시계가 달라도 맞는다.
  - 끝난 실행은 "걸린 시간 12분 30초"(`duration_seconds`)만 보이고 타이머가 없다.
  - `recovery_required` 실행도 흐르는 시간 없이 "마지막 진행 기록 …"만 보인다.
  - 시각이 없는 구버전 서버에서는 경과 시간을 보이지 않는다.
- **조용한 실행 안내.** 노드가 맡은 실행에서 마지막 진행 기록이 오래되면 안내를 보인다. 노드가 맡은 실행은 준비·진행·보고서 작성·취소 처리 중인 실행이다. 마지막 진행 기록은 서버가 받은 마지막 이벤트 `progress.last_event_at`이다.
  - 첫 문장: "N분째 새 진행 기록이 없습니다. 마지막 진행 기록은 HH:MM입니다(이 화면의 시간대 기준)." 길면 N시간째, N일째로 쓰고 다른 날의 기록은 날짜가 붙는다.
  - 큰 빌드나 긴 모델 호출처럼 조용한 단계도 있어 기다려도 된다는 말
  - 취소할 수 있다는 말. 권한이 없으면 누가 할 수 있는지 적는다.
  - 서비스 관리자에게는 서비스 머신에서 `codeye status`로 분석 에이전트를 확인하라는 말
  - 멈췄다고 단정하지 않는다. 조용한 단계는 단계마다 다르므로 문턱도 다르다. 이 값은 판단이며 측정값이 아니다.

  | 진행 중인 단계 | 안내를 보이는 문턱 |
  |---|---|
  | 소스 준비, 환경, 보고서 작성, 취소 처리 | 3분 |
  | 문서, 정적 분석 | 5분 |
  | 빌드, 기존 테스트 실행 | 10분 |
  | AI 코드 검토, 모르는 단계 | 15분 |

  둘 이상이 함께 진행 중이면 가장 긴 문턱을 쓴다. 이 화면이 서버 응답을 받지 못하는 동안(연결 오류, 숨긴 탭)은 안내하지 않는다. 그때의 조용함은 실행이 아니라 화면의 것이다. 대기 중·끝난·`recovery_required` 실행에는 안내가 없다.
- **끝나지 못한 이유 한 줄.** 실패·일부 완료·취소·`recovery_required`(방어적으로 run 상태 `timed_out`)는 배지 바로 아래에 첫 비성공 단계와 그 사유를 한 줄로 쓴다.
  - 단계는 고정된 순서에서 처음으로 실패·일부·취소인 단계이고, 사유는 그 단계의 첫 사유 코드를 [코드 문구 목록](../internal/report/reportui/code_labels_ko.json)의 문장(끝의 괄호 설명은 한 줄에서 뺀다. 단계 행에는 전체 문구가 있다)과 웹 힌트로 쓴다.
  - 단계가 모두 "제외"뿐인 일부 완료 실행은 제외된 단계와 그 사유를 말한다.
  - 문구가 없는 코드는 원문 없이 "설명하지 못하는 코드"라고 적고 단계 목록에서 본다.
  - 시간 초과 건수는 단계의 상태별 건수에서 온다.
  - 일부 완료는 끝나지 못한 단계를 말하고 보고서가 있으면 "끝난 부분의 결과는 보고서에서 볼 수 있습니다"를 붙인다.
  - 한 줄 아래에 단계 목록으로(목록을 열고 초점을 옮긴다), 보고서가 있으면 보고서의 빠진 부분 탭으로 가는 링크가 있다.
- **취소의 흐름.** 취소를 요청하면 run 상태(`cancel_requested`, `cancelling`)에서 정해지는 순서 목록이 "취소 요청 접수 → 실행 중인 도구를 멈추고 정리 확인 → 취소됨으로 기록"의 어디인지 보인다. 새로 고쳐도 같다. 이미 취소를 요청했으면 취소 단추는 이유와 함께 비활성이고 다시 시도도 취소가 끝난 뒤라고 이유와 함께 비활성이다. 대기 중 run은 곧바로 취소되고 취소 처리는 `recovery_required`로 끝날 수 있으므로 목록은 그 둘을 단계로 그리지 않는다. 행동할 수 없는 사람에게는 단추 대신 누가 할 수 있는지가 보인다.
- **확인 요청(`recovery_required`).** 상태 배지는 "중단 확인 필요"다.
  - 화면은 다음을 쉬운 말로 쓴다.
    - 일어난 일: 분석을 맡은 컴퓨터에서 하던 일이 완전히 멈췄는지 서비스가 확인하지 못했다.
    - 확인의 뜻: 그 컴퓨터에서 이 분석의 프로그램이 더 돌지 않는다는 것을 알리는 일이다.
    - 그다음: 확인하면 같은 입력으로 처음부터 다시 실행하려고 한다. 다시 실행하지 못하면 확인만 기록되고 실행은 "실패"로 끝난다.
  - 보관한 프로젝트는 다시 실행하지 않는다고 단추를 누르기 전에 말하고, 단추는 "확인만 기록"이다.
  - 시스템 용어(`recovery_required`, lease)와 노드에서 확인하는 방법은 "기술 세부 정보" 접힘에 둔다.
  - 확인 상자를 체크해야 "확인을 기록하고 다시 실행"이 켜지고 그 확인은 감사 기록에 남는다.
  - 권한이 없는 사람에게는 누가 확인할 수 있는지만 보인다.
- **중단 확인과 노드의 답.** 사람이 이 실행의 시도가 멈췄다고 확인한 기록이 있으면 실행 화면이 확인마다 노드의 답을 쉬운 말로 보인다([운영자 복구 확인](OPERATIONS.md#운영자-복구-확인)). 기록은 `GET /runs/{id}`의 `operator_recoveries`이고, 모양은 다른 안내와 같은 알림이다.
  - 답의 종류: 아직 받지 않음, 받아서 작업 사본의 보호를 끝냄(받은 경우 검사 방법), 기록된 프로세스 N개가 아직 살아 있음, 스스로 검사할 수 없음(운영자가 노드에서 닫아야 함), 거부
  - 사유 코드, 확인·답 시각, 시도 ID가 함께 있고 모르는 답이나 검사 방법은 원문으로 보인다.
  - 노드 이름·ID·lease epoch는 API가 보낸 경우(관리자)에만 보이고 화면이 따로 묻지 않는다.
  - 확인이 없으면 이 부분이 없다.
- 상태 배지와 문장 아래에 진행 막대와 숫자, 품질 판정, 단계 목록을 먼저 보여주고, 실행 ID·상태 코드·version·요청(직접 요청 또는 예약 시각)·요청·시작·종료·마지막 진행 기록·서버 확인 시각·종료 task 수/전체 수·snapshot·계획 revision과 종료 가중치/계획 가중치·가중치 근거·분모 변경 이력과 사유는 "실행 세부 정보"에 접어 둔다. 다시 시도·취소 단추는 보고서보다 앞에 있다. 단계 이름은 [용어](#용어)의 이름이다(소스 준비, 환경, 문서, 빌드, 기존 테스트 실행, 정적 분석, AI 코드 검토, 보고서 작성). 지금 하는 일 문장은 동사로 말한다.
- 단계 목록은 단계마다 실제 버튼으로 펼친다(키보드 조작). 펼치면 종료 수/계획 수, 성공 수, 시작·종료 시각을 보인다. 단계 옆에 종료 상태별 건수와 사유 문구를 붙인다.
- 스크린 리더용 실시간 영역은 첫 화면을 읽을 때는 말하지 않고(오래전에 끝난 실행을 열 때 알리지 않는다), 그 뒤 상태와 지금 하는 단계(개수 없이), 끝났을 때의 결과와 실패 이유 줄이 바뀔 때만 읽는다. 백분율·개수·시계의 변화는 읽지 않는다. 진행 막대의 전환 효과는 `prefers-reduced-motion: reduce`에서 꺼진다. 탭 제목은 "분석 중 42% · 프로젝트 · CODEYE"처럼 상태와 진행 중일 때의 백분율을 따르며 주소로 연 실행도 같다.
- 갱신 방식(실시간 연결, 연결 중, polling 대체, 숨김으로 일시 중지, 5초 polling)을 글자로 보인다. 연결이 끊기면 오류 줄에 마지막 확인 시각을 유지한다. 종료된 실행은 자동 갱신을 멈춘다.
- 취소는 확인 단계를 거친다. 취소 요청 뒤에는 "취소 요청됨"을 보인다. 취소 응답은 실제 프로세스 종료를 뜻하지 않으므로 상태 갱신으로 결과를 확인한다.

### 시작하기 전의 안내

모든 분석이 열세 단계다. 분석 방식이나 테스트 포함을 고르는 자리는 없고, 시작하는 자리마다 무엇을 하는지와 못 하게 될 단계를 먼저 말한다([A239](DECISIONS.md#분석-단계)).

| 자리 | 시작하는 방법 |
|---|---|
| 첫 화면 | 입력 칸 아래에 안내가 늘 보이고 단추를 한 번 누른다. pull request 주소를 넣으면 바뀐 파일과 관련된 것만 본다는 것과 포크에서 못 하게 될 단계를 함께 말한다 |
| 프로젝트 화면과 실행 화면 | "새로 분석"이 안내와 "분석 시작"이 있는 상자를 연다. 초점이 "분석 시작"에 있다 |
| 예약 등록 | 등록 양식에 안내가 늘 보인다 |

- 안내의 첫 줄이 무엇을 하는지와 몇 시간 걸린다는 것을 말한다.
- 이 프로젝트에서 못 하게 될 단계를 시작하기 전에 말하고 켜는 자리로 간다.
  - 모델을 쓰지 않으면 도구가 하는 일만 하고 나머지는 못 함으로 남는다.
  - "저장소의 빌드 스크립트 실행"이 꺼져 있으면 빌드·실행 준비, 테스트, 앱 실행·QA, 부하 테스트가 못 함으로 남는다.
  - 설정을 바꿀 수 있는 사람에게는 프로젝트 설정이나 서비스 관리로 가는 링크를, 그 밖의 사람에게는 누가 바꿀 수 있는지를 보인다. 첫 화면에서는 그 자리에서 켤 수 있다.
- 구현은 [`StagedNote.tsx`](../web/src/StagedNote.tsx), 시험은 TC-1752다.

### 단계의 진행

[실행 상세](#실행-상세)의 화면은 열세 단계를 다음과 같이 보인다([A226](DECISIONS.md#분석-단계)).

- 단계 목록은 소스 준비와 번호가 붙은 열세 단계다. 시작 전부터 모두 순서대로 보인다.
- 지금 하는 단계는 하나다. 진행 중으로 온 단계가 여럿이면 순서가 앞선 것이다. 비밀정보 검사처럼 뒤 단계의 도구가 먼저 돌았으면 그 단계는 "먼저 시작함"과 끝난 수를 보인다.
- 작업이 둘 이상인 단계는 "10개 중 6개 끝남"을 붙인다. 수는 서버가 센 단계의 작업 수다.
- 대화를 여럿 여는 단계는 지금 하는 대화를 "8묶음 중 3번째"로 붙인다.
- 끝난 단계는 단계 기록이 말한 결과(했음, 일부, 못 함, 해당 없음)와 걸린 시간을 보인다. 결과를 받지 못한 단계는 "끝남"이고, 작업을 하나도 실행할 수 없던 단계는 "못 함"과 이유다. 실패한 도구 작업의 수는 결과 옆에 따로 있다.
- 프로젝트 목록은 일부나 못 함으로 끝난 단계의 이름을 "끝내지 못함"에 적는다.
- 일부 완료로 끝난 실행의 한 줄은 일부나 못 함으로 끝난 단계의 이름과 앞선 단계의 이유를 말한다: "끝나지 못한 곳: 앱 실행·QA, 문제 재확인. 앱 실행·QA의 사유: …"
  - 단계의 상태와 이유는 보고서의 것이다. 보고서를 읽기 전에는 진행 응답의 `record_status`로 이름만 말한다.
  - 도구 하나를 실행하지 못한 것은 그 단계의 줄과 기록에서 보인다. 단계 기록이 했음이면 이 줄과 프로젝트 목록은 그 단계를 말하지 않는다.
  - 해당하는 단계를 모두 했는데 필수 도구 작업이 빠져 보고서가 `partial`이면 "해당하는 단계는 모두 했습니다. 도구 검사 일부를 하지 못했습니다."라고 말한다.
- "보고서에서 빠진 부분 보기"는 "못 한 것과 이유"를 연다.
- 조용한 실행 안내의 문턱은 소스 준비 3분, 테스트·코드 검토·구현 확인·앱 실행·QA·문제 재확인 60분, 나머지 단계 30분이다. 대화 번호를 알리는 단계는 대화를 시작할 때마다 기록이 남으므로 30분이다.

### 보고서 패널

- 종료된 실행에 게시 보고서가 있으면 최신 리비전의 코드 포함 JSON을 자동으로 읽는다(같은 프로젝트 읽기 권한자 전용).
- 프로젝트와 실행을 함께 지정한 공유 링크에서는 보고서가 화면에 그려진 뒤 제목으로 초점을 옮기고 종합의 시작을 표시한다.
- 사용자가 먼저 다른 곳으로 이동하거나 화면을 조작하면 현재 위치와 초점을 유지한다.
- 브라우저 탭이 숨겨져 있으면 화면이 다시 보일 때 한 번 이동한다.
- 실행 중에는 진행 상태를 표시한다.
- 보고서 아래의 "더 나은 결과를 얻으려면" 상자는 분석 공백에서 할 일을 만든다. 상자는 제목과 건수만 보이게 접혀 있고, 관리자에게 전달할 항목은 머리말을 한 번만 쓴다.
  - 못 한 단계는 그 단계를 여는 설정으로 잇는다: 모델 연결, 소스를 모델에 보내기, 저장소의 빌드 스크립트 실행(`web/src/improve.ts`).
  - 프로젝트 선택으로 풀 수 있는 것에는 "켜고 다시 시도" 단추를 두고, 서버에서 할 일은 서버 운영자가 무엇을 하면 되는지 말로 적는다.
  - 서비스를 다시 시작하는 명령은 관리자에게만 접어서 보이고(도구 화면과 같다), 관리자가 아닌 사용자에게는 관리자에게 요청하라고 적는다.
- 보고서를 읽는 동안과 읽지 못했을 때는 다른 화면과 같은 자리 표시와 실패 상자(원인, 요청 ID, "보고서 다시 가져오기")를 쓴다.
- 왼쪽 목차가 "분석 보고서"라고 말하므로 보고서 제목 위에는 같은 표지를 다시 쓰지 않는다.
- 내보내기 단추는 형식 이름을 원래 표기대로 쓴다(JSON, Markdown, HTML, SARIF, Markdown 전체, HTML 전체).

보고서는 실행 화면의 폭을 다 쓴다. 배치 규칙은 [A132](DECISIONS.md)와 [A144](DECISIONS.md)다.

- 제목 옆에 발견(반증 제외)·심각도별·반증됨·분석 공백의 수를 둔다.
- 넓은 화면의 종합은 먼저 확인할 항목과 범위의 한계·주요 분석 결과 표·접은 묶음을 두 열로 놓는다. 그 뒤 전체 발견 목록을 전체 너비로 둔다. 목록은 심각도 순, 한 줄에 하나, 반증 포함이다.
- 좁은 화면은 한 열이고 수, 먼저 확인할 항목, 발견 목록 순이다.
- 다른 프로젝트나 최근 보고서는 위치 표시의 "프로젝트"로 목록에 돌아가 고른다.
- 종합 표의 상태는 글자와 도형, 테두리 모양으로 구분한다.
- 비밀정보 행은 탐지가 보고되면 **탐지 있음**, 검사를 완료하고 탐지가 0건이면 **탐지 없음**을 표시한다. 검사 범위에서 Git 이력이 빠진 경우 함께 적는다.
- 영역 탐색에는 이름과 기록된 대표 수치를 표시한다.

AI 코드 검토 절에서는 표의 항목을 선택해 위치와 근거를 확인한다. 넓은 화면은 목록 옆에서 상세를 읽고 좁은 화면은 선택한 결과만 표시하고 **결과 목록**으로 돌아간다. 키보드로 행을 골라 열 수 있다. 발췌와 저장 원문을 전환할 수 있다. 좁은 화면에서 긴 줄은 기본으로 접어 표시하고 **줄바꿈**을 끄면 가로로 스크롤할 수 있다. 웹과 HTML에는 기록된 시각을 UTC로 표시한다. 짧게 표시한 발췌와 넓은 인용 범위는 따로 적는다.

| 읽는 순서 | 화면에서 볼 수 있는 내용 |
|---|---|
| 종합 | 표지에서 등록 경로, 상태, 시각과 커밋을 읽고 소개는 필요할 때 펼친다. 바로 아래에 분석하지 못한 범위 한 줄, 조치 카드와 확인 알림을 묶은 목록, 문서와 구현이 다른 곳, 접힌 후보와 도구 진단이 오고([조치 항목 우선 배치](#조치-항목-우선-배치)) 카드의 단추로 AI 코드 검토·문서 탭의 해당 근거로 이동한다. 그 뒤의 결과 표에서 영역별 집계를 읽고 상세로 이동한다. **문서 대조와 판단 근거** 또는 **분석 상태와 통계**를 펼쳐 근거와 작업 기록을 더 읽을 수 있다. [종합 화면](../web/src/ReportOverviewTable.tsx) |
| 환경·문서 | 언어·모듈·의존성, 문서가 약속한 동작과 대조한 구현을 읽는다. Python docstring은 실제 `.py` 줄로, npm 예제는 해당 안내와 진입점으로 연결한다. [분석 종류별 절](#분석-종류별-절) |
| 정적 분석·구조·중복 | 도구 실행 상태, 규칙과 처리 범위를 살핀다. 구조·중복 절에서 복잡도·중복의 근거 줄과 Go 패키지 관계를 연다. [분석 종류별 절](#분석-종류별-절) |
| AI 코드 검토 | 주요 경로의 발견을 먼저 보여 준다. 경로와 줄을 열고 고정 Git 커밋으로 이동할 수 있다. 긴 목록과 부차 경로는 접혀 있고 선택한 절의 사람 판정 필터를 적용할 수 있다. [발견 항목 읽기](#발견-항목-읽기) |
| 테스트 | `with-tests`의 작업별 상태, 개별 케이스 수와 확인된 실패 위치를 연다. [테스트 결과](#테스트-결과) |
| 부록·비교 | 부록에 검토 호출과 범위, 작업, 원시 관찰과 한계를 모은다. 웹의 **이전 실행과 비교**에서 두 실행의 차이를 확인한다. [run 비교](#run-비교) |
| 내보내기 | 현재 리비전의 JSON·Markdown·HTML·SARIF를 받는다. 코드 포함 여부와 요약·전체 출력을 선택할 수 있으며, 처음에는 코드가 제외된다. [내보내기 상세도](#내보내기-상세도) |

웹의 **보고서 검색**은 현재 리비전의 문서 대조와 발견에서 제목·경로·규칙을 찾고 해당 근거로 이동한다. 코드 포함 상태에서는 관련 서술과 저장 발췌도 검색한다. [검색 화면](../web/src/ReportSearch.tsx)

넓은 화면은 옆에, 좁은 화면은 위쪽에 탭을 둔다. 방향키와 Home·End로 탭을 선택한다. 프로젝트 정보가 없는 이전 보고서는 절별로 펼쳐 본다. 절도 없는 리비전은 기존 집계·발견·작업 표를 표시한다. 저장된 일곱 블록의 분할이나 집계가 맞지 않으면 응답 형식 오류를 표시한다. [화면 구성](../web/src/ReportSections.tsx) · [데이터 검사](../web/src/parseReportSections.ts)

### 단계 보고서 화면

보고서에 [`analysis`](#분석-결과)가 있으면 이 화면을 쓰고, 없으면 [보고서 패널](#보고서-패널)의 화면을 그대로 쓴다. 표지, 검색, 내보내기, 발견마다의 동작, 화면 주소는 두 화면이 같다. 구현은 [`web/src/analysis`](../web/src/analysis), 결정은 [A225](DECISIONS.md#분석-단계)다.

| 탭 | 보이는 것 |
|---|---|
| 요약 | 종합 단계의 개요, 결과 항목 여섯, 먼저 볼 문제, 열세 단계의 상태 |
| 에러, 취약점, 보강할 부분 | 본 것 한 줄과 문제 목록 |
| 구현 수준 | 점검 항목마다 한 줄: 구현 수준, 코드 검토, 테스트, 써 본 결과. "안 되는 것"과 "테스트 없는 것"으로 거른다. 펼치면 확인하는 법, 항목마다의 근거, 부하 테스트에서 함께 바꾸거나 껐다 켜 본 결과가 있다 |
| 문서와 구현 차이 | 문서의 약속과 구현을 나란히 놓은 목록과 이어진 문제 |
| 못 한 것과 이유 | 끝내지 못한 단계, 빌드와 실행을 막은 것, 해 보지 못한 확인. 도구 결과에서 빠진 범위는 접혀 있다 |
| 단계별 기록 | 단계마다 상태, 걸린 시간, 명령·화면·문제의 수. 펼치면 그 단계가 남긴 목록, 저장한 화면, 명령, 단계를 한 모델 |
| 이전 실행과 비교 | 두 분석의 단계 상태를 나란히 놓은 표와 [run 비교](#run-비교) |

어느 탭에서나 아래에 접힌 **실행 정보**가 있다. 실행의 식별 값, 도구 작업, 보고서의 [한계](#한계-코드)가 있다.

**요약.** 여섯 항목과 열세 단계는 늘 같은 순서로 있다.

- 수는 보고서가 준 것이고 화면이 세지 않는다.
- 문제가 없는 항목은 "찾은 것 없음"과 무엇을 몇 개 중 몇 개 보았는지를 적는다. 그 항목을 보는 단계가 하나도 돌지 않았으면 "보지 못함"과 그 단계들의 상태를 적는다. 탭의 수도 이때는 "–"다.
- 하지 못한 단계는 상태 아래에 이유와 하려면 할 일을 적는다. 바로 위 단계와 이유가 같으면 "위와 같은 이유"다.
- 모델이 읽지 못한 도구 결과가 있으면 영역별 수를 항목 아래에 따로 보이고 그 결과가 있는 단계 기록으로 간다. 네 영역이 모두 0이면 보이지 않는다.

**문제.**

- 확인된 문제가 먼저, 확인 못 한 문제가 그 아래다. 다시 보니 틀린 것과 사람이 숨긴 것은 접혀 있다.
- 펼치면 언제, 무엇이 생기나, 고칠 가치, 고치는 방향, 고친 뒤 확인할 것, 다시 확인한 결과, 근거 순이다. 고칠 가치는 어긴 약속과 사용자에게 생기는 일을 따로 적는다.
- 근거의 명령 번호를 누르면 그 자리에서 명령, 종료 코드, 저장한 출력, 화면이 열린다. 코드 위치는 Git 소스이면 고정한 커밋의 그 줄로 간다. 위치가 없는 문제는 점검 항목의 이름을 보인다.

**명령과 출력.**

- 출력과 화면은 [분석 파일](API.md#get-runsidanalysis-filesartifact_id)에서 읽는다.
- 긴 출력은 처음과 끝을 보이고 "전부 보기"로 편다.
- 저장하지 못한 출력은 이유를, 보관 기간이 지난 출력은 그렇다고 적는다. 읽지 못했으면 다시 읽을 수 있다.
- 1초가 안 걸린 명령은 "1초 미만"이다.
- 테스트 단계의 기록에는 그 단계가 시작하기 전에 도구로 돌린 테스트의 결과와 실패한 테스트도 있다.

**비교.** 두 쪽이 모두 열세 단계의 분석이면 단계 상태를 나란히 놓고 달라진 단계에 표시한다. 한쪽이 이전 방식이면(`compared`가 `tool_results`) 도구 결과만 견줬다고 적는다.

### 비교와 판정 화면

보고서 패널은 표시 중인 리비전의 비교를 따로 읽는다. 실패해도 보고서는 그대로 보이고 다시 읽기 버튼이 나온다. 그사이 새 리비전이 게시되어도 표시 중인 리비전의 비교를 읽는다.

- 기준 run·리비전·게시 시각·선택 방식, 비교 불가 사유, run 차이 목록, 상태별 수, 식별 없는 발견 수, 기준에만 있던 발견(상태·생산자·분석기·규칙·기준 위치·이유·이동 후보 수), 판정 반영 집계(게시 시점/현재의 전체·조치·숨김 수)를 보인다.
- 발견을 펼치면 맨 위에 [발견 카드의 동작](#발견-카드의-동작)이 있고, 아래에 비교 상태와 새 항목의 이유·변경 항목·모호성·이동 후보, 판정 적용 여부 설명, 최신 판정의 사유·version·기록자·시각·만료·경로·판정한 run과 리비전을 보인다. 요약 줄은 현재 판정이 게시 시점 판정과 다르면 "게시 시점 X → 현재 Y"를, 비교를 읽기 전에는 이 리비전의 판정을 보인다.
- 자세한 판정 양식(판정 선택, 필수 사유, `open`이 아닐 때 선택 만료일·선택 경로)은 `can_review`일 때 "만료일·적용 경로를 정하거나 다른 판정 고르기" 접힘 안에 있다. 권한 안내와 식별 없음 안내는 카드 맨 위에 한 번 나온다. native 양식 요소라 키보드로 조작한다. 만료일은 그날 현지 시각 끝으로 보내고, 과거 날짜와 빈 사유는 보내기 전에 막는다.
- 같은 요청(본문과 전제 조건)에는 같은 Idempotency-Key를 다시 쓴다. 409 `CONFLICT`면 최신 비교를 다시 읽어 다음 시도가 새 version을 쓰게 한다. 결과를 알 수 없는 오류면 다시 보내도 중복되지 않는다고 안내한다. 카드의 빠른 판정과 자세한 양식이 같은 요청 규칙을 쓴다.
- 판정 화면은 최신 판정만 보여준다. 감사 이력 목록 화면은 없고 API로 이력을 읽는다.

### 발견 카드의 동작

발견 카드(목록의 카드와 AI 코드 검토 탭의 상세)는 펼치면 맨 위에서 그 발견을 처리한다. 화면 구현은 [`FindingActions.tsx`](../web/src/FindingActions.tsx), 수정 요청문과 이슈 본문의 builder는 [`fix_request.go`](../internal/report/fix_request.go)다. 판정은 기존 비교·판정 API, 수정 요청문과 GitHub 이슈는 [발견 API](API.md#발견의-수정-요청문과-github-이슈)를 쓴다. 결정은 [A87](DECISIONS.md#보고서)과 [A94](DECISIONS.md#보고서)다.

- **판정.** "이 보고서(리비전 N) 게시 시점"과 "현재 프로젝트 판정"을 따로 적는다. 앞은 발견의 `disposition`, 뒤는 비교 응답의 `current_disposition`이다.
  - 다르면 이 보고서의 집계가 게시 시점 판정으로 계산한 값 그대로라는 안내가 붙는다.
  - 비교를 읽는 중이거나 읽지 못하면 그렇게 적고 게시 시점 판정만 보인다.
  - `can_review`이고 식별이 있으면 단추가 있다: 오탐 `false_positive`, 위험 수용 `accepted_risk`, 사용자가 수정함 `fixed_by_user`, 다시 열기 `open`. 다시 열기는 열린 발견에는 없다.
  - 단추는 `aria-expanded`·`aria-controls`로 양식을 가리킨다.
  - 단추를 누르면 선택 사유 칸과 "판정 기록"이 나오고 Esc나 "취소"로 닫으며, 닫으면 초점이 양식을 연 단추로 돌아간다.
  - 사유를 비우면 "발견 카드에서 '오탐' 판정을 기록함(사유 입력 없음)" 같은 고정 문장을 사유로 보낸다.
  - 빠른 판정은 만료와 경로 범위를 두지 않는다.
  - 현재 판정(만료되지 않은 최신 판정)에 만료일이나 적용 경로가 있으면 양식에 "여기서 기록하면 만료일과 적용 경로가 없는 판정으로 바뀝니다"와 자세한 양식으로 유지하거나 정하라는 안내가 나온다.
  - 저장에 실패하면 양식과 적은 사유가 남고 오류가 알림으로 나오며, 같은 내용으로 다시 보내면 같은 Idempotency-Key를 쓴다.
  - 기록하면 비교를 다시 읽고, 다시 읽기가 끝날 때까지 그 카드의 판정 단추는 쉰다(옛 version으로 보내는 두 번째 요청을 막는다).
  - 판정 때문에 발견이 다른 목록(처리 상태가 기록된 발견, 판정으로 숨긴 발견)으로 옮겨 가면 그 자리를 열어 초점을 두고, 화면 낭독기에는 보고서 화면의 알림 영역이 기록 결과를 한 번 알린다.
  - 다시 읽기가 실패하면 이 이동은 취소되어 나중에 다시 읽어도 화면이 움직이지 않는다.
  - 보고서 본문·집계는 바뀌지 않는다.
- **발견 링크.** "발견 링크 복사"는 `#/projects/{id}/runs/{run}/findings/{발견 ID}` 전체 주소를 복사한다.
  - 비교 기준을 직접 골라 둔 화면이면 `…/compare/{run}/findings/{발견 ID}`로 그 기준을 싣고, 자동 기준이면 짧은 형식이다.
  - 발견을 연 주소에서 비교 기준을 바꾸면 주소에 발견이 남는다.
  - 복사 성공은 상태 알림, 실패는 오류 알림(`role="alert"`)으로 나온다.
  - 이 주소를 열면 그 run의 최신 리비전을 읽고 발견이 있는 절·탭·접힘(판정으로 숨긴 목록 포함)을 열어 카드로 이동해 초점을 두고, 카드에 테두리와 "링크한 발견" 표지를 붙인다.
  - 새로 고쳐도 같다.
  - 그 리비전에 없는 발견이면 리비전 번호와 ID를 적은 알림이, 보고서에는 있지만 화면 목록에 없는 발견이면 JSON 내보내기를 보라는 알림이, 보고서가 아직 없거나 게시되지 않은 run이면 그 사실을 적은 안내가 나온다.
  - 링크에는 리비전을 넣지 않는다.
- **단계가 적은 문제.** 수정 요청문에 문제를 적은 단계, 재확인 판정과 이유, 어긴 약속, 사용자가 겪는 일, 근거가 된 명령을 더한다.
- **수정 요청문.** "수정 요청문 복사"는 코딩 도우미나 이슈에 붙여 넣을 Markdown 글을 복사하고, 같은 글을 "수정 요청문 미리 보기" 접힘에 보인다.
  - 글은 복사 단추에 포인터나 초점이 닿거나 처음 복사하거나 미리 볼 때 서버(`GET /runs/{id}/findings/{fid}/fix-request`)에서 읽고, 현재 판정이 바뀌기 전까지 다시 읽지 않는다.
  - 카드를 열기만 해서는 서버에 묻지 않는다.
  - 읽는 사이에 브라우저가 복사를 허락하지 않으면 미리 보기를 펼쳐 선택하게 한다.
  - 읽지 못하면 그 이유를 오류 알림으로 보이고 아무것도 복사하지 않는다.
  - 글은 모델 호출 없이 저장 보고서(코드 포함)의 구조화 필드와 Go 이름표 목록([`messages_fix_request_ko.go`](../internal/report/messages_fix_request_ko.go))에서만 만든다.
  - 순서는 다음과 같다.
    1. 제목
    2. 출처: 프로젝트, 실행·리비전, 발견 ID, 링크, 고정 입력, 커밋
    3. 위치: 경로와 줄 범위
    4. 검증 상태: 검증 값과 뜻, 출처 구분(도구 진단·AI 코드 검토 후보), 심각도와 근거, 판정이 있으면 게시 시점과 현재, "모델의 확신은 측정한 정확도가 아닙니다"
    5. 문제: 영향
    6. 발생 조건: 확인·가정
    7. 인용한 근거: 주장, 근거 설명과 위치, 저장 발췌, 반대 근거
    8. 판단 범위: 기록된 한계
    9. 개선 방향
    10. 고친 뒤 확인할 것
  - 출처 구분은 `fingerprint_basis.producer`이고, 그것이 없는 코드 미포함 보고서에서는 발견 ID의 `review_` 접두로 정한다.
  - 판정과 한계는 Go 보고서의 같은 이름표(예: "열림", "사용자가 수정함")로 적는다.
  - 저장 발췌는 그 안의 백틱보다 긴 fence로 감싼다.
  - 저장된 글이 붙여 넣은 글에서 절이나 코드 블록을 만들지 못하게, 제목·영향·조건·주장·근거 설명·경로·한계·확인 방법·심각도 근거는 줄바꿈과 연속 공백을 공백 하나로 줄여 한 줄로 쓴다.
  - 개선 방향은 빈 줄로 나뉜 문단을 지키고 문단마다 한 줄로 쓰며, `#`, 백틱 세 개, `~~~`로 시작하는 문단 앞에는 `\`를 붙여 글자로 보이게 한다.
  - 위치의 줄 범위가 없거나 올바르지 않은 발견은 경로만 적는다.
  - fingerprint 같은 식별 digest는 넣지 않는다.
  - 복사하는 글은 저장 글을 그대로 두고, GitHub 이슈 본문만 아래 규칙을 더 따른다.
- **GitHub 이슈.** 카드의 "GitHub 이슈" 접힘을 처음 열 때 서버(`GET …/issue`)에서 상태를 읽는다.
  - 같은 발견 식별(fp2)에 만든 이슈가 있으면 어느 실행에서 만들었든 "이슈 #N" 링크(새 창, 저장소 이름)와 만든 사람·시각을 보이고, 접힘 제목에도 "이슈 #N"을 붙인다.
  - 만들 수 없으면 단추 대신 이유(로컬·NFS 폴더 프로젝트, 식별이 없는 이전 발견, 플랫폼 인증정보 없음, viewer, 그리고 GitHub가 답한 토큰 거부·이슈 쓰기 권한 없음·이슈 꺼짐·보관된 저장소·저장소 없음)를 한 문장으로 보인다.
  - 모르는 이유는 "지금은 이 발견의 GitHub 이슈를 만들 수 없습니다"다.
  - 만들 수 있으면 만들 곳(저장소), 플랫폼 계정으로 만든다는 안내, "코드 발췌와 서술 포함" 선택(기본 꺼짐), 서버가 만든 제목과 본문 전체의 미리 보기, "이 내용으로 GitHub 이슈 만들기" 단추가 있다.
  - 선택을 바꾸면 그 projection의 미리 보기를 다시 읽고, 읽는 동안 단추는 쉰다.
  - 단추는 미리 본 내용을 그대로 보내는 확인 단계다.
  - 만들면 "이슈 #N" 링크와 상태 알림이 나온다.
  - 결과를 모르는 실패(연결 끊김, 502, 503)는 오류 알림과 "다시 눌러도 이슈를 두 번 만들지 않습니다"를 보이고, 다시 누르면 같은 Idempotency-Key를 보낸다.
  - 409는 다른 요청이 만드는 중이라는 안내다.
  - 422 거절은 그 이유가 단추를 대신한다.
  - 접힘·단추·선택 상자는 키보드로 다루고, 좁은 화면에서는 미리 보기가 줄을 바꿔 가로로 넘치지 않는다.
- **접힌 카드의 이슈 번호.** 그 발견 식별로 만든 이슈가 있으면 접힌 발견 카드의 머리와 결과 목록의 행에도 "이슈 #N" 링크(새 창)가 보인다. 값은 보고서 화면이 이미 한 번 읽는 비교 응답의 `findings[].issue`([API](API.md#get-runsidcomparison))에서 오며 카드마다 따로 묻지 않고 GitHub도 호출하지 않는다. 링크를 눌러도 카드나 행이 펼쳐지지 않는다. 카드에서 이슈를 만들면 비교를 다시 읽어 표지가 붙는다. 비교를 읽지 못하면 표지는 없고 펼친 카드의 "GitHub 이슈" 접힘이 그대로 상태를 보인다.
- **GitHub에 나가는 글.** 이슈 제목과 본문은 수정 요청문과 같은 builder가 만들고 저장 글에 다음을 더한다.
  - 분석한 저장소나 모델에서 온 글(제목, 영향, 조건, 주장, 근거 설명, 경로, 한계 이름표의 세부 값, 개선 방향, 확인 방법, 심각도 근거)은 먼저 GitHub가 연결하는 글을 끊는다.
  - 다음 자리에 보이지 않는 글자 U+2060을 넣어 멘션(`@사람`, `@조직/팀`), 이슈 참조(`#12`, `owner/repo#12`, `GH-12`), 커밋 참조, 자동 링크가 생기지 않는다.
    - `@`와 `#` 뒤, `GH-` 번호 앞
    - URL scheme(`https:`, `mailto:` 등)과 `www` 뒤. 앞 글자가 무엇이든 그렇다: `x_https://`, `1http://`, `_www.`
    - 16진수 7자 이상의 연속(커밋 SHA로 읽히는 글)에는 6자마다 넣는다.
  - 그다음 ASCII의 GitHub Markdown 특수 문자 ``\ ` * _ { } [ ] ( ) # + - . ! | < > ~ & = : "``를 모두 역슬래시로 이스케이프해 강조, 링크, 표, HTML, 주석, 개체 참조가 글자로만 보인다.
  - 수식(`$…$`, `$$…$$`)은 모든 `$` 앞에 U+2060을 넣어 막는다.
  - GitHub는 역슬래시로 이스케이프한 `$`, `&#36;`, `$` 뒤의 U+2060으로는 수식을 그대로 그린다.
  - CODEYE가 붙이는 식별자(실행·스냅샷·발견 ID, 커밋 SHA)는 끊지 않고 code span에 넣어 `git show <sha>`처럼 그대로 복사할 수 있다.
  - 이슈에는 CODEYE 프로젝트 이름을 넣지 않는다.
  - 저장 발췌는 이스케이프하지 않고 그 안의 가장 긴 백틱 연속보다 긴 fence 안에 둔다(fence 안은 Markdown이 아니다).
  - 링크는 CODEYE가 만든 두 가지뿐이다:
    - 위치마다 분석한 커밋의 저장소 위치 링크(`https://{host}/{owner}/{repo}/blob/{commit}/{경로}#L{시작}-L{끝}`, 코드 미포함 본문에도 있다. 경로·저장소 이름은 영문·숫자·`-._~` 밖의 모든 바이트를 percent-encoding해 주소 하나로만 읽힌다)
    - 서비스 공개 주소의 발견 링크(프로젝트가 보고서 링크 생략을 고르지 않았을 때)
  - 본문 끝에는 숨은 표지 `<!-- codeye:finding-issue id=<임의 ID> -->`가 붙는다.
  - 저장 글 안의 같은 표지 모양은 위 규칙으로 글자가 되므로 표지로 읽히지 않는다.
  - 제목은 `[CODEYE] `와 발견 제목이며, 같은 끊기를 하고 백틱을 `'`로 바꾼 뒤 200자에서 자른다.
  - 본문이 60,000바이트를 넘으면 글자 경계에서 자르고, 잘린 곳이 코드 블록 안이면 블록을 닫은 뒤 잘렸다는 고정 문장과 표지를 붙인다.
  - 이 규칙은 표 기반 적대 시험(`fix_request_hostile_test.go`)이 필드 종류마다 확인한다.
  - 시험의 검사기는 허용한 링크를 그 줄에서 지운 뒤 나머지를 검사하고, 앞에 U+2060이 없는 `$`를 수식으로 본다.

### 예약 화면

프로젝트 구성원에게 예약 목록을 보여준다. 목록은 cron, 시간대, 겹침·놓침 정책, 활성 여부, 다음 실행 시각, 마지막·대기 occurrence와 사유를 담는다. 다음 실행 시각은 서버 값이다. `can_manage`이면 등록과 삭제(`If-Match`)를 제공한다. 등록은 브라우저 시간대가 기본값이고, 같은 본문 재시도는 같은 Idempotency-Key를 쓴다. 예약 수정은 API만 있고 화면은 없다. 예약의 의미는 [API](API.md)에 있다.

### 환경 진단 화면

- 서비스의 **도구** 화면은 찾은 도구를 언어 묶음(공통, Go, Python, JS/TS, Java, C/C++, Rust)으로 나눠 보이고, AI 검토를 쓸 수 있는지 보여 준다.
- 묶음 순서는 이 사용자가 읽을 수 있는 프로젝트의 최근 보고서에 나온 언어(`GET /setup?include=project_languages`, [API](API.md#설치-정보))를 따른다.
  - 그 언어의 묶음을 먼저 펼쳐 "내 프로젝트" 표지를 붙이고, 공통 묶음을 펼치고, 나머지는 "N개 중 M개 찾음"만 보이게 접는다.
  - 언어를 모르면(이전 서버, 보고서 없음) 고정 순서로 모두 펼친다.
- 각 도구 행은 이름, 하는 일 한 줄, 상태(기호와 글자), 찾았으면 버전, 없거나 쓸 수 없으면 잃는 것을 보인다. 상태 "✕ 없음"이 그 검사를 하지 않는다는 것을 말하므로 덧붙인 설명 문장은 없다([A164](DECISIONS.md)).
- 한국어 문구는 도구 이름을 열쇠로 한 표([`tools-ko.ts`](../web/src/locales/tools-ko.ts))에 있고, 표에 없는 도구도 공통 묶음에 이름과 함께 나온다.
- CODEYE는 도구를 설치하지 않으며 서버 운영자가 추가하면 다음 서비스 시작이나 다시 찾기에서 찾는다는 문장을 맨 위에 둔다.
- 도구 위치와 설치 명령은 관리자에게만, 설치 명령은 접힌 채 복사할 수 있게 보인다.
- 관리자는 **OpenCode 연결**을 열어 서비스 머신의 경로를 저장하고 모델 응답을 확인한다.
- [관리자 설정](GUIDE.md#관리자-화면에서-연결하기)

`codeye doctor --format json`이 만든 파일(최대 1 MiB)을 브라우저 안에서만 읽어 호스트와 검사 결과 표를 보여준다. 업로드·저장하지 않는다. 검증기는 빌드 시 스키마에서 생성하며 브라우저에서 `eval`·`new Function`을 쓰지 않는다.

## 설계 계약(미구현)

다음은 화면·보고서 설계 목표이며 현재 구현되어 있지 않다.

- **추가 운영 화면.** GitHub App 등록 연결 진단, 운영자 노드·풀·도구 설정. 풀·노드 관리는 현재 CLI에서 하고 모델 연결은 웹 관리자 화면에서 설정한다. 등록의 설명·첨부·관심 영역과 자동 탐색의 후속 조정은 선택 기능으로 설계한다.
- **결함 영역별 표시.** 정확성, 오류·취소, 동시성, 자원 수명, 데이터·인터페이스 계약, 소스 보안, 구조·유지보수성, 성능 구조, 테스트 공백 축마다 발견뿐 아니라 수행한 검사·검토와 제한을 표시하고 수행하지 않은 영역을 녹색으로 칠하지 않는다. 지금 보고서는 [분석 종류별 절](#분석-종류별-절)로 나누고 발견을 category로 묶는다. 종합의 신규·지속 항목 수도 저장 문서에는 없고 화면의 비교 결과에서만 읽는다.
- **코드 뷰.** 기본 코드 뷰는 분석한 snapshot이며 현재 브랜치의 최신 파일로 자동 연결하지 않는다. 파일·행·심볼·related flow를 연결하고 원시 진단과 해석을 펼친다. snapshot이 만료되면 source unavailable을 표시하고 다른 버전 소스로 대체하지 않는다. 흐름이 도구가 생성한 경로인지 모델이 추정한 경로인지 표시한다. 비밀정보 발견은 마스킹된 위치와 조치만 보여준다.
- **판정 일괄 적용, 판정 감사 이력 화면, 이동 후보 판정 이전, 첫 발견 시각.**

## 접근성

구현된 것:

- 색상 외에 글자·기호로 상태를 구분한다(NFR-005).
- 모든 조작은 키보드로 할 수 있다. 펼침은 실제 버튼(`aria-expanded`)이나 `details` 요소를 쓰고, 양식은 native 요소를 쓴다. 본문 바로가기 링크를 둔다.
- 상태 변화는 `role="status"`·`aria-live`로, 오류는 `role="alert"`로 알린다.
- 긴 코드와 표는 가로 스크롤 영역에 둔다. 보고서의 발견은 검색어로 거를 수 있다. 분석 종류별 절은 `details` 요소이고 종합의 절 버튼은 실제 버튼이다.
- 조회 실패에는 재시도 경로를 둔다.
- 화면이 바뀌면 초점이 새 화면의 제목으로 간다([화면 주소](#화면-주소)).
- 화면과 HTML 내보내기는 외부 CDN·폰트를 쓰지 않는다. 첫 화면에는 차트 대신 실행 상태와 행동 우선순위를 둔다.
- 화면의 색 대비. 앱·웹 보고서·HTML 내보내기가 같은 토큰을 쓰므로 [화면 테마와 색](#화면-테마와-색)의 계산값이 밝은 테마와 어두운 테마 모두에 적용된다. 본문·표지 글자는 4.5:1 이상(가장 낮은 조합은 어두운 테마 옅은 강조 배경의 강조 글자 5.4:1), 입력 테두리·초점 표시·상태 테두리는 3:1 이상이다. 초점은 모든 단추·링크·입력·펼침 요소에 3px 테두리로 보인다.
- 화면을 그리다 오류가 나면 머리글과 메뉴는 남고 그 화면 자리에 "이 화면을 그리지 못했습니다"와 다시 불러오기 단추가 나온다(`role="alert"`). 예외 문구는 보이지 않는다. 다른 화면으로 가면 다시 그린다.
- `prefers-reduced-motion: reduce`에서는 단추 색 전환, 펼침 화살표 회전, 진행 막대 전환이 없다.
- 그래프는 추세 탭에만 있고 같은 값의 표를 함께 둔다. 점은 키보드로 가는 링크이며 이름이 모든 값을 말하고, 뜻은 모양·방향·부호로 나른다([프로젝트 추세](#프로젝트-추세)).

요구(미구현):

- 큰 표와 목록의 페이지 처리. 프로젝트 목록과 실행 기록만 "더 보기" cursor 방식이고 보고서의 표는 나누지 않는다.

## 사용자 수용 기준

예시 보고서를 처음 보는 개발자가 짧게 읽고 핵심 위험, 근거, 미확인 범위, 수정·검증 방법을 찾을 수 있는지로 평가한다. 읽기 시간은 실측한 값이 있을 때만 기준으로 쓴다. 보고서 장식이나 경고 수를 전달 품질로 평가하지 않는다. 출력 구조의 기준 예시는 합성 예시 [`examples/report.md`](../examples/report.md)다.

관련 요구사항·수용 시험:

- REQ-028, REQ-029, NFR-005
- NFR-006: 판정 감사 기록 일부
- TC-14
- TC-31: 코드 미포함 내보내기에 식별 없음
- TC-80~TC-84: 게시·판정 규칙·재생성 동일성·동시 게시·권한과 escaping
- TC-90~TC-92: 근거 보고서와 화면
- TC-98: 대표 실행과 단계 표시
- TC-130~TC-134: 분석 종류별 절

요구사항 정의는 [요구사항](REQUIREMENTS.md), 수용 시험 정의는 [시험](TESTING.md)에 있다.
