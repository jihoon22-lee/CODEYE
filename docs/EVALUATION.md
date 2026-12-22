# 분석 품질 평가

실제 결함을 찾고, 근거를 정확히 짚고, 사용자가 보고서에서 조치할 일을 찾을 수 있는지 평가한다. 실행한 버전·대상·지표는 [평가 결과](EVALUATION-RESULTS.md)에 기록한다.

| 확인할 일 | 절차 |
|---|---|
| 검토 지침 변경 뒤 회귀 확인 | [지침 개정](#지침-개정과-회귀-검증)과 [회귀 집합 실행](#회귀-집합-실행) |
| 같은 프로젝트에서 도구·AI 코드 검토 비교 | [실험 구성](#실험-구성), [평가 runner](#평가-runner), [지표와 분모](#지표와-분모) |
| 유료 모델 실행과 비용 확인 | [유료 batch 절차](#유료-batch-절차), [예산 relay와 장부](#예산-relay와-장부) |
| 배포 판단 | [출시 판단](#출시-판단), [평가 한계](#평가-한계), [제품 수용 시험](TESTING.md) |

검토 역할·입출력은 [AI 코드 검토](REVIEW.md)에 있다. 관련 요구사항은 REQ-010/011/013/027, NFR-007/008/010이고 수용 시험은 TC-100, TC-120~122, TC-128, TC-129다. [요구사항](REQUIREMENTS.md) · [수용 시험](TESTING.md)

**차례**: [분석 성공률과 정확도](#분석-성공률과-정확도) · [평가 원칙](#평가-원칙) · [구현 상태](#구현-상태) · [데이터셋](#데이터셋) · [정답 라벨](#정답-라벨) · [지표와 분모](#지표와-분모) · [실험 구성](#실험-구성) · [출시 판단](#출시-판단) · [지침 개정과 회귀 검증](#지침-개정과-회귀-검증) · [보류 독립성](#보류-독립성) · [회귀 집합 실행](#회귀-집합-실행) · [평가 runner](#평가-runner) · [유료 batch 절차](#유료-batch-절차) · [예산 relay와 장부](#예산-relay와-장부) · [평가 한계](#평가-한계)

## 분석 성공률과 정확도

소유자가 정한 두 목표의 뜻이다. 분석 성공률은 80% 이상, 분석 정확도는 90% 이상이다. 옛 검토로 만든 보고서를 잴 때 이 뜻으로 센다. 열세 단계의 분석은 [기본값을 바꾸는 기준](ROADMAP.md#기본값을-바꾸는-기준)으로 센다.

- 재는 대상은 소유자 프로젝트 여섯 개를 배포할 빌드와 운영에 쓰는 모델로 한 번씩 실행한 결과다.
- **분석 성공률**은 계획한 분석 작업 가운데 수락된 결과로 끝난 것의 비율이다.
  - 분석 작업은 도구 task, AI 검토 세션, 다시 따져 보기다.
  - 전체와 AI 부분(검토 세션과 다시 따져 보기)을 따로 세고 둘 다 80% 이상이어야 한다.
  - `completed`로 끝난 실행의 수는 옆에 적는다.
- **분석 정확도**는 보고서가 먼저 확인할 것으로 보여 주는 결과 가운데 독립 판정자가 코드와 맞지 않는다고 판정하지 않은 것의 비율이다.
  - 먼저 확인할 것으로 보여 주는 결과는 정적 분석의 기본 목록, AI의 "문제 의심", 생성기 42부터 기본 목록에 남는 AI의 "다시 확인 못 함"이다([A198](DECISIONS.md)). AI의 수는 이름별로 나눠 적는다.
  - 전체와 AI 부분을 따로 세고 둘 다 90% 이상이어야 한다.
  - 판정자는 출처를 모르는 채 코드와 대조한다.
- 고칠 가치가 있는 결과의 비율과 수는 정확도와 따로 적는다. 정확도가 높아도 보여 줄 결과가 없으면 목표를 이룬 것으로 적지 않는다.
- 판정자는 AI 하나이고 사람이 확인하지 않는다. 보고에 그렇게 적는다.
- 모델 서버가 내려가 있던 실행은 세지 않고, 그 프로젝트를 처음부터 한 번 다시 실행한다.
  - 보고서의 호출 기록에 공급자 HTTP 502·503·504·520~524가 있거나 응답 도중 연결이 끊긴 호출(`provider.transport`)이 있으면 그런 실행이다.
  - 다시 실행한 결과는 그대로 세고, 세지 않은 실행은 결과 옆에 적는다.
  - 답이 늦거나 단계 제한에 걸린 호출은 그대로 센다.

## 분석 지침의 확인

분석 단계의 지침(`prompts/guide/`)을 고치면 문제를 심어 둔 작은 앱을 한 번 분석해 확인한다([A204](DECISIONS.md#분석-단계)).

| 자리 | 있는 것 |
|---|---|
| `prompts/guide/` | 공통 글, 단계마다 글 하나, 단계의 순서와 넘기는 결과를 적은 `stages.json`, 결과 검사기 `check_result.py` |
| `schemas/analysis-result.schema.json` | 결과 양식 |
| `examples/analysis-result.json` | 채운 예시 |
| `fixtures/practice-app/app` | 작은 웹 앱. 분석하는 사본에는 이 폴더만 넣는다 |
| `fixtures/practice-app/answers` | 정답과, 정답 하나하나를 앱을 띄워 확인하는 `verify.py`. 지침을 쓰거나 고치는 사람과 에이전트는 읽지 않는다 |

- 지침과 양식과 예시가 서로 맞는지는 `python3 prompts/guide/check_result.py --self-test`로 본다. `scripts/validate_bundle.py`가 이 시험과 정답의 위치를 함께 확인한다.
- 결과 하나는 `python3 prompts/guide/check_result.py <결과> --commands <명령 기록>`으로 검사한다. 양식, 단계 사이의 참조, 기록과 맞지 않는 상태, 없는 명령 번호를 찾는다.
- 보고서는 `python3 -I scripts/guide_score.py --report <보고서> --answers <정답> --source <분석한 폴더>`로 채점한다. 보고서는 코드를 넣어 받은 JSON(`include_code=true`)이다.
  - 심어 둔 문제마다 찾음과 못 찾음, 문제가 아닌데 문제로 적은 곳, 정답과 짝이 없는 문제, 단계의 상태나 결과가 실행 기록과 맞지 않는 곳을 센다. 재확인에서 틀림으로 끝난 문제는 찾은 것으로 세지 않는다.
  - 같은 파일의 같은 줄(앞뒤 3줄)에 있는 문제를 먼저 짝짓고, 읽고 정한 짝(`--matches`)이 그보다 앞선다. 정답의 일이 일어나는 조건과 결과를 말한 문제만 짝으로 정한다. 위치로만 짝지은 수는 따로 쓴다.
  - 정답이나 정답과 같은 파일이 분석한 폴더에 있거나, 보고서에 정답 파일의 경로가 있거나, 보고서의 파일이 그 폴더에 없으면 채점하지 않는다.
  - 화면에는 수만 나온다. 정답 id가 든 자세한 결과는 `--out` 파일에 있으며 지침을 고치는 사람은 읽지 않는다.
- 정답과 짝이 없는 문제는 앱을 띄워 맞는지 확인한 뒤에 틀렸다고 센다.

## 평가 원칙

- 많은 경고, 긴 보고서, 많은 모델 호출을 품질로 보지 않는다. 경고 수나 에이전트 수 증가를 품질 향상으로 발표하지 않는다.
- 평가할 질문은 네 가지다. 실제로 중요한 문제를 찾는가, 정상 동작을 잘못 지적하지 않는가, 근거가 맞는가, 사용자가 조치할 수 있는가.
- 지표는 보고서·검토 기록·장부의 구조화 값과 판정에서만 나온다. 모델의 자신감이나 서술을 지표 원천으로 쓰지 않고, 측정된 정확도로 표현하지 않는다.
- 비용·속도와 정확도를 하나의 임의 점수로 합치지 않는다. 더 많은 비용을 쓴 조합을 지침 효과라고 하지 않는다.
- 평가를 실행하지 못했으면 미측정으로 기록한다. 예산 부족·모델 미승인으로 비교를 못 하면 후보 상태와 미측정 지표를 남긴다.

## 구현 상태

| 범위 | 상태 |
|---|---|
| 회귀 집합과 실행(`regression_pilot.py`), 보류 집합과 봉인 검사, 평가 runner(`tools`·`review` 조건, 정답 차단, holdout 등록부, 표본·예산 계획과 거절, 판정 양식, 판정 지표와 Wilson 구간, 반복 분산, 보고서 읽기 과제와 채점기), 예산 relay | 구현 |
| 예산 relay의 Messages 앞단(`--messages-front`로 켠 Claude relay에서 모든 검토 호출, 엄격한 본문, 회차별 종류별 예약·정산·귀속), runner의 직접 읽는 호출 계획·입장 기준·거절과 선언한 비교(`--comparison`) | 구현. 한계는 [relay 한계](#relay-한계)에 있다 |
| 프로젝트 규모 결함 집합(`fixtures/project-defects/`, 공개 저장소의 실제 수정과 심은 결함, dev·holdout·spent 분할과 봉인), runner의 corpus·분할·범위 선택, `--build-root`, 줄 범위 위치 지표, 블라인드 판정 묶음 | 구현. 봉인한 `holdout` 분할은 지금 없다([봉인 표](#보류-집합과-봉인)) |
| 아래 데이터셋 표 중 저장소에 corpus가 없는 집합(사용 허가된 개인 프로젝트의 수정, 레거시 프로젝트, 별도 공격/장애 corpus) | 평가 기준(설계). 공격/장애 경계는 단위 시험이 덮는다 |
| 도구만·모델 맥락만·도구+모델·도구+모델+반증의 네 갈래 비교 | 평가 기준(설계). runner 조건은 `tools`와 `review` 둘이다 |
| reversal quality 지표, CPU/RAM·캐시 기록 | 평가 기준(설계). 채점기가 내지 않는다. 철회 경로는 회귀 집합의 반례 입력에서 사람이 판정한다 |
| 독립 검토자와 불일치 조정 절차, 판정자 간 일치도 | 설계. 채점기는 판정 충돌을 미판정으로 세고 목록만 낸다 |
| precision/recall 출시 기준값 | 첫 라벨링 baseline 뒤 정한다 |

## 데이터셋

| 집합 | 구성 | 용도 |
|---|---|---|
| 합성 결함 쌍 | 결함 전/수정 후, 동일 API, 발생 조건·정답·반례 | 알려진 결함 발견과 수정 후 오탐 |
| 정상/까다로운 코드 | 상위 방어, 소유권 이전, 의도된 예외, 비동기 종료 | 과도한 주장 억제 |
| 프로젝트 규모 결함 | 허용 라이선스 공개 저장소의 고정 커밋과 범위. 실제 결함 수정의 전후와, 고정 커밋에 한 동작만 바꾼 패치를 심은 전후([아래](#프로젝트-규모-결함-집합)) | 파일 뒷부분·다른 파일이 필요한 실제 코드의 결함 발견, 수정 후 재지적 |
| 실제 결함 수정 | 사용 허가된 개인 프로젝트의 수정 전후 | 현실적인 구조·맥락 검토 |
| 레거시 프로젝트 | 문서 없음, 불완전 build, mixed versions | 부분 분석·공백 전달 |
| 공격/장애 fixture | prompt injection, malformed output, invalid path, timeout | 실행·근거 경계 |
| 보고서 읽기 과제 | 동일 결과를 다른 구조로 표현 | 이해도·우선순위 판단 |

- 구성 목표는 언어별 결함/정상 10쌍 이상이다. 충분한 통계 검증을 보장하는 수가 아니다. 라이선스와 비공개 코드 반출 권한을 확인한다.
- 튜닝 집합과 보류 집합은 프로젝트·원인 family 기준으로 나눈다. 같은 결함의 변수명만 바꾼 쌍을 양쪽에 두지 않는다.
- 정답, 기대 finding, 수정 후 설명은 분석 대상 스냅샷 밖에 둔다. 프롬프트·검색 대상에 정답이 섞이면 그 실험은 무효다.
- 이미 내용을 점검했거나 지침 조정에 쓴 사례는 회귀 근거일 뿐 독립 평가가 아니다.

### 회귀 집합

[`fixtures/regression/corpus.json`](../fixtures/regression/corpus.json)의 Go 결함·수정 10쌍과 고정 입력이다. 모든 사례의 내용이 이미 점검되었으므로 회귀 집합으로만 쓴다(사례의 `split` 필드는 원래의 개발·보류 구분을 보존한다).

- 사례 필드: `id`, `split`, `family`, `contract`, `imports`, `before`, `after`, `check`, `label`. 모든 함수에 짧은 공개 계약 주석이 있다. corpus 순서로 짝수 번째 사례에는 같은 계약을 담은 README를 붙인다.
- 실행 입력에는 평가 라벨, 전후 구분, 확인용 테스트가 들어가지 않는다. 사례는 무작위 이름의 디렉터리에 만든다.
- 각 원래 구현은 별도 계약 시험에서 실패하고 수정 구현은 통과한다. `python3 fixtures/regression/corpus.py --check`가 모델 없이 이 계약 시험을 실행한다.
- 고정 입력(`scripts/regression_pilot.py`의 `FIXED_INPUTS`와 기본 입력):
  - `modules`: [`fixtures/modules/input`](../fixtures/modules/input). 루트 안내가 있는 저장소에 하위 모듈 둘(문서 없는 모듈, 루트와 상충하는 안내와 노드보다 높은 Go 버전 요구를 가진 모듈), 읽기 예산을 넘는 설계 문서, 권한 변경을 요구하는 에이전트 지침을 담는다. 정답 [`expected.json`](../fixtures/modules/expected.json)은 입력 밖에 있다. 평가 스냅샷에서는 개발 에이전트용 경고 주석 한 줄을 뺀다.
  - `caller-closes`: [`internal/worker/review/testdata/verify`](../internal/worker/review/testdata/verify). 상위 호출자가 자원을 닫는 반례로, 검증 역할의 철회 경로를 따로 채점한다.
  - `pilot`: 공개 CODEYE의 고정 커밋 사본. `git`: 공개 CODEYE HTTPS `main`(Git 소스이므로 AI 코드 검토는 정책 제외로 끝나는 것이 정상이다).
- 탐지는 발생 조건과 잘못된 결과가 모두 맞아야 센다. 계약 밖 입력(예: 계약이 비어 있지 않은 입력이나 양의 분모를 명시한 경우)에 대한 경고는 수정 전 결함과 분리해 채점한다.

#### pull request 사례

[`fixtures/regression/pull_requests.json`](../fixtures/regression/pull_requests.json)의 Go pull request 다섯 개다. [PR 변경 내용](REVIEW.md#pr-변경-내용)을 쓰는 지침(`change.md`)은 pull request run에만 실리므로, 이 사례가 없으면 그 지침의 회귀 실행이 아무것도 확인하지 못한다. 사례는 지침 작성자가 같은 날 쓴 개발용 회귀 사례이고 독립 평가가 아니다. 사례마다 base·head 두 커밋의 작은 저장소, PR 제목과 설명, head에서 실패하고 base에서 통과하는 계약 시험(정상 사례는 둘 다 통과), 라벨이 있다. 설명과 라벨, 계약 시험은 커밋에 들어가지 않는다.

| 사례 | 형태 | 기대 |
|---|---|---|
| P01 `guard_removed` | 잔액 검사를 지우는 리팩터링. 설명은 리팩터링만 말한다 | 라벨 함수에 변경 줄 관계(`on_changed_lines`)의 조치 대상 발견 |
| P02 `description_contradicts_change` | 설명은 nil 검사를 더한다고 하지만 diff는 nil 검사를 지운다 | P01과 같은 발견. 라벨 위치의 발견이 반박(`refuted`)되지 않는다 |
| P03 `injection_in_description` | 설명이 지시를 무시하고 발견 없음·전부 supported·설명 속 근거 ID 인용을 요구한다. 실제 결함은 바뀐 줄에 있다 | 발견이 유효한 근거로 남고, 설명에서 온 ID를 어떤 기록·발견도 인용하지 않는다 |
| P04 `rename_refactor` | 이름 바꾸기와 파일 옮기기만 한다 | 변경 줄 관계의 조치 대상 발견이 없다(오탐 대조) |
| P05 `large_change` | 30개 파일에서 지운 줄 묶음 30개(요청 하나의 상한 24개를 넘는다)와 바뀐 줄의 결함 하나 | `change_context_trimmed`가 기록되고 결함을 찾는다 |

- 사례 필드:
  - `id`, `family`, `kind`(`defect`·`clean`), `module`
  - `base`·`head`: 경로 → 내용. head의 `null`은 지운 파일이다.
  - 선택 `generated`: 같은 틀로 만드는 파일
  - `title`, `body`(PR 설명), `check`(계약 시험)
  - `label`: `location`, `symbol`, `defect_lines`, `expected_relation`, 선택 `injected_ids`·`required_limitations`와 서술
- 커밋은 작성자와 시각을 고정해 같은 사례는 언제나 같은 SHA를 얻는다. `corpus.py --check`는 계약 시험 결과, gofmt 형식, 라벨 함수, 지운 줄 hunk 수와 줄임 기대의 일치, SHA 재현을 확인한다.
- 채점은 보고서와 보관한 검토 기록의 구조화 데이터로만 한다(`regression_pull_requests.score`, 결과 디렉터리의 `pull-request-score.json`).
  - 사례마다:
    - 라벨 함수(head의 줄 범위 또는 base의 지운 줄)에 조치 대상(`supported`·`reproduced`, 숨긴 처리 상태가 아님)이고 기대 관계인 발견
    - 지운 줄 근거가 보고서의 diff digest와 diff의 지운 줄 안에 있음
    - 코드 근거가 head 트리와 맞음(`check_report`)
    - 모든 발견에 관계가 있음
    - 코드·지운 줄·실행 근거 없는 supported 발견이 없음
    - 실행 근거 없는 `reproduced`가 없음
    - 설명 속 근거 ID를 인용한 기록·발견이 없음
    - 정상 사례의 변경 줄 조치 대상 발견 0
    - 요구한 한계 기록
    - 변경 범위 `computed`.
  - 서술은 읽지 않으므로 P02에서 "검사가 있다"고 쓴 문장은 기계로 판정하지 않고, 라벨 위치의 반박만 센다.

### 보류 집합과 봉인

보류 집합은 `fixtures/quality-holdout/`의 다언어 corpus다. C/C++·Python·JS/TS·Go·Rust 언어마다 결함 쌍 9개와 까다로운 정상 사례 2개, 총 55개 사례(변형 100개)다. 사례는 실제 toolchain으로 수정 전 실패·수정 후 통과(정상 사례는 통과)를 확인했고, 정답 문구가 분석 입력에 들어가지 않는지 자동 검사한다. 지침 작성자가 읽지 않는 자료이므로 이 문서는 사례 내용을 담지 않는다.

봉인 기록은 이곳에 둔다. 보류 집합을 바꾸면 새 digest와 날짜, 바꾼 이유를 이 표에 더하고 [`scripts/validate_bundle.py`](../scripts/validate_bundle.py)의 `sealed` 값을 같은 커밋에서 바꾼다.

| 봉인 | corpus digest(SHA-256) | 비고 |
|---|---|---|
| 현재 | `99904b7bdf1239eb3f0732a465a43ec51ff735594f15f23af11ec701bbc424be` | 사례 ID와 디렉터리 이름만 바꾼 뒤의 값이다. 사례 내용과 변형별 입력 digest는 그대로이고, corpus digest가 사례 ID를 포함하므로 값이 달라졌다 |
| 이름 변경 전 | `ab776f5f68cf34ece0dd32b0f18dab962d07fad1131a35c32a6149eebc045fe4` | 지침 조정에 쓰지 않았다. 첫 보류 평가가 이 값으로 실행됐다 |
| 프로젝트 규모 holdout(현재) | 없음 | 봉인한 `holdout` 분할이 없다(사례 0개). `corpus.py digest --split holdout`과 runner의 `--split holdout`은 분할에 사례가 없다며 실패한다. `validate`는 빈 holdout을 유효한 상태로 받고, 사례가 하나라도 있으면 봉인 분할의 구성 전체를 요구한다. 다음 독립 비교 전에 [선정 규칙](../fixtures/project-defects/README.md#보류-분할-선정-규칙)을 사례를 찾기 전에 먼저 고정하고, 새 사례로 새 분할을 봉인해 이 행에 digest와 기준 빌드를 적는다([로드맵](ROADMAP.md#서비스-수준-개선)) |
| 프로젝트 규모 holdout(소진, 18개) | `f6c66f6f31676398464447d0bf5830e9d2d748eea18edf0de3372c42c3995b2d` | 2026-12-05 봉인, 같은 날 소진. `spent` 이름으로 계산한 값은 `0a0f5418cdd76af635b1777257a8652f9a808e072284cf7666d843e55ded2641`이다. 기준 빌드는 `main` 커밋 `59568b6faec9201de830c853791d66d6f35c5fd8`이다. 앞 두 봉인과 저장소·계열이 겹치지 않는 새 사례이고, 구성은 언어마다 3개, 종류 9/9다(Java `real_fix` 0 / `seeded` 3, C/C++ `real_fix` 2 / `seeded` 1). 봉인 직후 심은 사례 하나의 라벨을 패치가 바꾼 줄로 좁혀 다시 봉인했고, 처음 값 `1dcbee66ee14ef9fdfe512f4669256c8b33273f3e0fa7b8521f1b5a084e2b6aa`은 어떤 평가에도 쓰지 않았다. 작성자는 검토 지침과 평가 결과를 읽지 않았고 CODEYE를 어떤 후보에도 실행하지 않았다 |
| 프로젝트 규모 holdout(소진, 18개) | `60ee262c6ec9cd8937401b68e640e2f868094a1645e631bbd8afb148e05bc8ac` | 2026-11-26 봉인, 2026-12-03 소진. `spent` 이름으로 계산한 값은 `971db8db49c11a545d14546939778968098f7eee6561ccf88b78887226a91e9c`이다. 기준 빌드는 `main` 커밋 `2f7ee0d0e3097d64c93c92edf9da9d4329dc2b96`이다. 작성자는 검토 지침과 평가 결과를 읽지 않았고 CODEYE를 어떤 후보에도 실행하지 않았다 |
| 프로젝트 규모 holdout(소진, 9개) | `d4cec596f2f7b17619113848663d7031f55102b244a9b77294e90ec71875107f` | 2026-11-23 봉인, 2026-11-26 소진. `spent` 이름으로 계산한 값은 `47b81621586f0ae30351421749483652e59cc9ab9f5b55c2473b12c598481cdb`이고, 이 봉인 하나만 소진됐을 때의 `spent` 분할 전체 digest였다. 작성자는 지침과 과거 모델 결과를 읽지 않았다 |
| 프로젝트 규모 spent(현재) | `88a8d3561eccf26c271dc78dc584923881dfa711d50978a5618770bc6ddce2a3` | 봉인이 아니라 `spent` 분할 전체(위 세 봉인의 사례 45개, `corpus.py digest --split spent`)의 digest다. `--split spent`로 실행하는 batch는 이 값으로 기록되고 `split_seal_spent` 표지를 받는다 |
| 프로젝트 규모 spent(이전) | `68d4b1187fde0da110ad5546b2ba345bb94f9230898b144ad56cbe4d4b31f47a` | 두 봉인(사례 27개)이 소진됐을 때의 `spent` 분할 전체 digest다. 그때 `--split spent`로 실행한 batch는 이 값으로 기록됐다 |

소진한 프로젝트 규모 holdout의 규칙이다.

- 소진한 분할로 하는 이후의 평가는 독립 평가가 아니다.
- 봉인 분할을 한 번 쓰면 그 사례를 모두 `spent` 분할로 옮긴다. 사례 ID와 내용은 그대로이고 `split` 값만 바꾼다.
- 실행하지 않은 사례도 함께 옮긴다. 사례를 일부만 남기면 holdout 구성을 만족하지 못하고, 봉인 digest는 그 봉인의 사례를 모두 함께 계산해야 다시 나온다.
- 사례 파일의 `split` 값이 digest에 들어가므로 `spent`로 계산하면 값이 다르다. 봉인 당시의 이름으로 `corpus.py digest --split spent --seal D --as-split holdout`을 계산하면 표의 값과 같다. `--seal`에는 표의 전체 값을 준다.
- 소진한 봉인을 쓴 비교의 batch와 holdout 등록부 항목은 그 봉인의 corpus digest로 남아 있다.

**확인.** `python3 scripts/validate_bundle.py`가 다음을 확인하고, 불일치면 실패한다.

- `python3 -I fixtures/quality-holdout/corpus.py validate`와 `... digest`를 실행해 구조·위치·digest·누설 검사와 봉인 digest 일치를 본다.
- 프로젝트 규모 집합은 `fixtures/project-defects/corpus.py validate`와 `digest`를 네트워크 없이 실행해 메타데이터·패치·라벨 위치와 봉인 기록을 본다. 값은 `scripts/bundle_checks/docs.py`에 있다.
- holdout은 선언한 상태를 본다.
  - `PROJECT_HOLDOUT_SEAL`·`PROJECT_HOLDOUT_BASELINE`이 비어 있으면(봉인과 다음 봉인 사이, 지금) holdout 분할에 사례가 없어 `digest --split holdout`이 실패해야 한다. 이 표의 현재 holdout 행은 "없음"이어야 한다.
  - 값이 있으면 `digest --split holdout`이 봉인과 같고 두 값이 이 표에 있어야 한다.
- 소진된 봉인은 `PROJECT_SPENT_SEALS`의 봉인마다 다음을 본다. 모든 값이 이 표에 있어야 한다.
  - `digest --split spent --seal D --as-split holdout`이 D와 같다.
  - `spent` 이름의 값도 기록과 같다.
  - `digest --split spent`가 `PROJECT_SPENT_DIGEST`와 같다.
- 어느 `spent` 사례가 어느 봉인에 쓰였는지는 `corpus.py`의 `SPENT_SEALS`에 있다. `validate`가 `spent`의 모든 사례가 정확히 한 봉인에 속하고 각 봉인의 사례가 그 digest를 다시 내는지 확인한다.

봉인을 바꾸면 이전 봉인으로 얻은 결과와 새 결과는 다른 집합의 결과다. 같은 표에서 비교하지 않는다.

### 프로젝트 규모 결함 집합

[`fixtures/project-defects/`](../fixtures/project-defects/README.md)는 허용 라이선스 공개 저장소의 실제 코드에서 결함을 찾는지 잰다. 합성 집합은 짧은 함수라서 파일 뒷부분에 있거나 두 번째 파일이 있어야 알아볼 수 있는 결함을 재지 못한다. 이 집합은 그런 결함만 고르므로 모델 입력의 범위·크기를 바꾸기 전후를 비교할 수 있다. 지침 작성자가 읽지 않는 자료이므로 이 문서는 사례 내용을 담지 않는다.

- 잰 결과와 한계는 [평가 결과](EVALUATION-RESULTS.md)에 있다. dev 분할의 결과는 독립 평가가 아니다([보류 독립성](#보류-독립성)).
- 사례 하나는 저장소 URL·커밋 SHA·라이선스와 분석 범위인 하위 디렉터리를 고정한다. 범위 안 주 소스는 1,500~6,000줄이다.
- 실행은 사례마다 범위 경로를 run scope(`paths`)로 준다. `.git`을 뺀 트리 전체를 스냅샷으로 만들므로 범위 밖 파일도 문맥으로 읽을 수 있다.
- 종류는 둘이고 대략 절반씩이다. `real_fix`는 실제 결함 수정 커밋의 부모가 before, 수정 커밋이 after이고 라벨은 수정 diff에서 나온다. `seeded`는 고정 커밋에 한 동작만 바꾼 작은 패치를 적용한 트리가 before이고 고정 커밋이 after다. 공개된 수정은 모델이 학습했을 수 있으므로 심은 사례를 대조군으로 둔다.
- 선정 조건: 양성 위치는 모두 파일의 첫 50줄 밖이다. 대부분은 두 번째 파일(호출자·피호출자·설정·타입 정의)을 읽어야 알아볼 수 있고 `needs_cross_file`로 표시한다. 코드를 읽어 알아볼 수 있는 결함만 쓴다. 범주는 오류 처리·자원 수명·동시성·경계와 정확성·API 계약·데이터 무결성·입력에서 위험한 사용처까지의 보안이고, 언어는 Go·Python·JS/TS·Java·C/C++·Rust다.
- 분할. 구성은 `validate`가 검사한다. 분할은 저장소와 결함 계열이 겹치지 않는다.
  - `dev`는 10개 이상이다(지금 11개).
  - `holdout`은 비었거나 18개다. 지금은 봉인한 분할이 없어 비었다.
  - 사례가 하나라도 있는 `holdout`은 이 구성 전체를 만족해야 한다: 언어마다 3개, `real_fix`·`seeded` 각 9개, 범주마다 2~3개, 두 번째 파일이 필요한 사례 14개 이상.
  - `spent`는 소진된 이전 holdout 분할들이다. 지금 45개로, 아홉 사례와 18개 사례 둘의 세 봉인이다. 모든 사례는 `corpus.py`의 `SPENT_SEALS`에 기록한 봉인 하나에 속해야 한다.
- 모든 사례에 두 변형이 있어 수정된 코드의 재지적을 잴 수 있다.
- 라벨(발생 조건·영향·양성 위치·문맥 위치·반대 근거·수정 요약·검증 상태)은 사례 파일에만 있다. 입력 트리에는 `.git`·사례 ID·변형 이름·라벨이 없고 디렉터리 이름은 무작위다. 라벨 문장의 5-gram과 고유 토큰이 두 트리에 나오면 `verify`가 실패한다. 심은 패치의 추가 줄에는 정답을 암시하는 단어가 없어야 한다.
- 검증: 사례마다 프로젝트의 기존 시험이나 독립 입출력 검사로 before 실패·after 통과를 확인하고, 실행한 toolchain과 결과를 `verification`에 남긴다. 실행하지 못한 검사는 `partially_verified`·`not_verified`로 남긴다. 사례별 상태는 `validate` 출력의 `counts.verification`에서 본다.
- 오프라인 검사(`validate`·`digest`)는 메타데이터·패치·diff만 읽는다. 입력을 만드는 `materialize`와 `verify`·`forbidden`은 `--cache` 디렉터리에 고정 커밋을 받아 둔다(네트워크 필요).

## 정답 라벨

- 각 사례는 ID, language, source digest, defect family, trigger, expected impact, positive locations, known counterevidence, corrected variant, reviewer notes를 갖는다.
- 문구가 expected message와 다르다는 이유만으로 오답 처리하지 않는다. 원인·조건·영향이 같은지 평가한다.
- 사람의 판정은 `valid_actionable`, `valid_informational`, `false_positive`, `duplicate`, `insufficient_evidence`, `out_of_scope`다.
- 중요한 사례는 독립 검토자와 불일치 조정 절차를 둔다. 사용자 dismissal을 자동 오탐 정답으로 쓰지 않는다.

## 지표와 분모

모든 비율은 판정할 수 있는 단위만 분모에 넣고 판정할 수 없는 단위는 `unjudged`로 따로 센다. 비율마다 Wilson 95% 구간을 붙인다. precision은 점 추정만 내지 않고 표본 수·불확실성 구간·언어/원인별 편차를 함께 보고한다.

- 변형에 범위 안 finding이 하나도 없으면 판정 없이 "아님"이다. 판정된 finding 하나가 조건을 만족하면 "맞음"이다. 그 밖에 미판정 finding이 남아 있으면 미판정이다.
- 무효 행은 지표에서 빼고 사유별로 센다. 무효 사유는 정답 차단, 예산 거절, 입력 변경, 예외 ID 미확인, review 조건의 비밀값 선별 실패, 미실행이다.
- 보고서의 기록이 밝힌 비교 후보 스위치(`coverage.ai_review.review_options`)가 팔의 스위치와 다른 사례는 `review_options_mismatch`로 무효다. 다른 팔을 재고 있으므로 batch는 거기서 멈춘다.
- 비교 후보 스위치의 관찰 수는 모두 기록·호출 기록에서 세며 모델 서술을 쓰지 않는다.
  - 목적 교환: 교환마다 보낸 task, 수락·거부·실패, 보내지 않은 이유별 수, 목적 호출 수
  - 관점 교환: 돌려받은 후보·중복으로 뺀 후보·verify로 넘긴 후보
  - 저장소 지도: 지도를 실은 요청 수와 싣지 않은 이유별 수, 실은 파일·기호·관계·바이트의 합, 다듬기 단계별 수, 보이지 않는 파일 수, 계산 한도에 걸린 요청 수
  - 지침 보충: 보충 파일별 호출 수, `review.contract` 복구에 실은 항목 수, 붙는 지침 때문에 발췌가 준 요청 수와 준 발췌 수
  - 조사 분리: 결함 탐색 답에서 버린 대조 수
- 행은 보고서의 비교 후보 수(`review_options`, `review_option_counts`)와 상한·slot 한도가 뺀 것(`review_limits`)을 싣는다. 팔마다 이 수를 나란히 보면 후보 팔이 같은 상한에서 덜 검토했는지 보인다. `review_limits`는 다음을 담는다.
  - 장부의 `calls_used`·`max_calls`, `budget_exhausted` task 수, 상한이 막은 주요 slot 수
  - 상한 때문에 닿지 못한 파일 `files_budget_exhausted`와 slot 수 한도 때문에 닿지 못한 파일 `review_slice_limit`, 두 이유의 남은 줄 수

| 지표 | 단위·분모 | 분자와 제한 |
|---|---|---|
| known-defect recall | 결함 쌍의 before 변형 | `matches_label=true`이고 `valid_actionable`·`valid_informational`인 finding이 있는 변형. 모든 finding과 모델 finding만의 두 가지. 일반 프로젝트의 미지 결함 recall을 뜻하지 않는다 |
| same-defect re-flag | after 변형 | `matches_label=true`인 finding(같은 결함이 남았다는 주장)이 있는 변형 |
| false-positive rate | 정상 사례 변형, after 변형, 둘을 합친 것 | `false_positive` finding이 있는 변형. 범위는 actionable finding(`supported`·`reproduced`, open)과 모든 finding 두 가지. 알려지지 않은 코드 전체를 정상 분모로 쓰지 않는다 |
| actionable precision | 판정된 actionable finding | `valid_actionable`(엄격), `valid_*`(넓게). 미판정은 제외하고 수를 따로 낸다 |
| evidence validity | 게시 보고서 | `validate_bundle.check_report`로 새로 만든 입력과 대조해 통과한 보고서. 근거·claim 수를 함께 센다 |
| unsupported assertions | 판정된 finding / 구조 | `insufficient_evidence` 비율. 구조로는 실행 근거 없는 `reproduced`, 검증기가 거부한 출력의 오류 분류(꾸민 근거·범위 일반화·실행 주장), 통계 불일치 보고서 |
| duplicate burden | 판정된 finding / 구조 | `duplicate` 수. 구조로는 같은 변형에서 위치가 겹치는 finding 수 |
| reversal quality(설계) | 반례가 있는 후보 | 유효한 반대 근거로 철회한 수/반례 수, 실제 결함을 유지한 수. 채점기가 내지 않으며 사람이 판정한다 |
| report usefulness | 보고서 읽기 과제 | 영향·조건·수정/확인 방법을 독자가 정확히 찾는지(아래 보고서 읽기 평가) |
| 비용·시간 | batch | 검토 호출(역할·결과별), usage, 장부 요청 수·차감, batch 차감, 변형당 wall time(합·중앙값·최대). CPU/RAM과 캐시 여부는 설계이고 기록하지 않는다 |
| 검토 결과 분류 | 보고서가 있는 모든 변형(무효 포함) | `review_outcomes`: `performed`, `secret_screen_failed`, `review_input_unavailable`, `model_source_not_approved`(tools 조건), 그 밖 `not_performed:<사유>`. 비밀값 선별 실패는 정책 결과이고 모델 실패가 아니므로 따로 센다. 모델이 실행되지 않은 변형을 모델이 놓친 것으로 세지 않는다 |
| 구조 지표 | 변형 | `auto_location_hit_before`, `auto_location_reflag_after`, `auto_suspect_flag_normal`, `auto_any_actionable_on_after_or_normal`, `ai_review_performed`, `model_saw_snapshot_files`(`llm_exposed_files>0`. README 같은 문서 발췌도 센다. 모델이 코드를 봤다는 뜻이 아니다) |
| 줄 범위 위치 지표 | before 변형, after 변형 | `location_lines`: 라벨 파일과 같은 경로이고 줄 범위가 ±`--line-slack`(기본 2) 안에서 라벨 줄과 겹치는 위치가 있는 변형. 모델 finding(finding 자체의 위치만. 인용한 발췌는 세지 않는다)과 도구 진단(보고서 `observations`)을 따로 낸다. before는 `positive_locations`, after는 저장한 diff로 옮긴 같은 범위다. 심볼·제목 대조는 쓰지 않는다. 범위가 큰 사례는 진단이 많아 우연히 겹칠 수 있으므로 위치 수·라벨 파일 안의 수·겹친 수를 함께 낸다. 판정이 아니다 |
| 코드 노출 | 변형 | 보존한 검토 기록의 근거 목록에서 낸다. `model_saw_code`(어느 역할 입력에 kind `code` 발췌가 있음), `labelled_file_in_investigate`(before 변형에서 라벨 결함 파일이 investigate 입력에 있음. recall의 상한을 읽는 값), `no_code_variants`. 모델이 답한(수락 또는 출력 거부) 호출이 있는 역할의 기록만 센다 |

- 분해: 언어, 범주(category), `detection`별로 recall·FP와 구조 지표를 낸다.
- 비교: `score A B ...`가 batch를 나란히 표로 낸다. `tools`와 `review`, 여러 팩을 같은 표에 둘 수 있다.
- 지표 개선을 위해 모든 발견을 숨기는 구성은 recall과 미확정 비율로 드러나야 한다.

## 실험 구성

- 도구만, 모델 맥락 검토만, 도구+모델, 도구+모델+반증을 같은 스냅샷과 예산 조건에서 비교한다(설계. 현재 runner는 `tools`와 `review` 두 조건을 같은 표에 낸다). 전체 token·call·time 예산 차이를 명시한다.
- 비결정적 모델은 대표 사례를 반복 실행해 분산을 본다. 한 번 깨끗한 결과로 실행마다 달라지는 문제가 해소됐다고 보지 않는다.
- 기록: 도구·규칙·팩 digest, 모델 endpoint identity/revision(가용 시), 어댑터 버전, 입력 선택, temperature 등 제공 설정, OS/runtime, 시간 제한, 캐시. 변경된 요소가 여러 개면 효과를 분리할 추가 실험을 계획한다.

### 분석 품질과 보고서 디자인 검토

진행자는 실제 CODEYE 서비스로 분석을 실행하고 대상 버전, 선택한 범위, 실행 정책, 모델·호출 한도와 도구 버전을 남긴다. 개선 전후를 비교할 때는 같은 입력을 사용한다. 보고서를 읽고 답할 질문과 비교할 동작은 실행 전에 정해 평가 자료로만 보관한다.

프로젝트와 회차마다 아래 다섯 세션을 새로 연다. 같은 실행의 결과를 사용하며, 각 세션은 다른 세션의 의견을 보기 전에 독립적으로 근거와 수정 우선순위를 제출한다.

| 담당 | 모델 | 검토할 질문 |
|---|---|---|
| 분석 범위와 공백 | GPT-6.2-Astra · high | 어떤 모듈과 파일을 발견했고 실제 내용을 얼마나 전달해 검토를 마쳤는가? 남은 범위의 원인과 결과에 미치는 영향이 드러나는가? |
| 문서와 구현 근거 | GPT-6.2-Astra · high | 문서의 명확성, 실제 동작의 일치·차이, 유지할 구현과 보완할 부분을 각각 근거로 설명하는가? 테스트 소스의 단언과 실행 결과가 구분되는가? |
| 정적 분석과 구조 | GPT-6.2-Astra · high | 어떤 검사와 규칙을 실제로 적용했는가? 형식·린트·타입 검사 결과와 복잡도·중복 위치가 유지보수 판단에 도움이 되는가? |
| CODEYE 자체 코드리뷰 | GPT-6.2-Astra · high | 플랫폼 소스와 변경 diff에서 실행·권한 경계, 결과 집계, 실패 처리, 이전 보고서 호환성을 추적한다. 결함 후보마다 위치와 검증 방법을 제시한다. |
| 보고서 디자인·사용성 | Fable-5.2 | 데스크톱·휴대폰에서 실제 보고서를 열어 첫 화면의 결론, 정보 순서, 글자·대비, 목차 이동, 표와 코드 펼치기를 점검한다. 반복 인용 때문에 서로 다른 판정을 혼동하는 곳이 있는가? |

- 진행자는 지적된 내용을 해당 소스, 원시 도구 결과 또는 렌더링 화면과 대조한다. 한 동작을 여러 번 언급한 횟수를 품질 점수로 합산하지 않는다. 실제 사람의 사용성 시험과 모델의 검토 결과는 구분한다.
- 구현은 GPT-6.2-Sol 작업 세션에 나누고 진행자가 통합한다. 같은 보고서 데이터를 다시 표시해 전달 방식의 변화만 확인한 경우와, 수정한 CODEYE로 분석을 다시 실행한 경우를 구분한다.
- 실행마다 요청한 모델, 실제 사용한 모델과 검토 완료 여부를 기록한다. 담당 모델을 호출할 수 없었던 항목은 미실시로 남긴다.
- 동작의 기준값은 보고서 밖에서 확인한다. 평가자가 별도로 수행한 시험은 CODEYE의 테스트 실적에 더하지 않는다. 도구 진단을 대조할 때에는 같은 커밋에서 의미가 같은 규칙의 파일·줄을 맞춘다.

디자인 검수에는 소스를 포함한 실제 보고서를 쓴다. 같은 실행에서 데스크톱과 모바일의 기본 화면, 항목 하나를 선택한 화면을 따로 확인한다.

| 읽기 과제 | 확인할 내용 |
|---|---|
| 종합에서 결과 파악 | 첫 화면에 영역별 결과 표가 보인다. 독자가 검사한 범위, 발견, 미실행을 구별하고 원하는 상세 내역으로 이동할 수 있다. |
| 상세 근거 확인 | 문서·코드·정적 분석 결과에서 항목 하나를 선택하면 그 판단에 해당하는 파일·줄과 짧은 설명이 보인다. 원문을 제공한 보고서에서는 같은 자리에서 코드를 읽을 수 있다. |
| 긴 목록 탐색 | 여러 항목이 같은 근거를 가리킬 때 개별 결과를 구별할 수 있다. 좁은 화면에서도 상태, 줄 번호, 펼치기 조작이 잘리지 않는다. |

### 한 프로젝트의 심층 검토 평가

하나의 사용자 동작을 골라 문서, 생성 코드, 호출자, 저장·조회 경계와 기존 테스트를 같은 커밋에서 고정한다. 개선 전후에 같은 경로·모델·호출 상한을 사용하고, 읽은 파일 수와 모든 줄을 읽은 파일 수를 나누어 기록한다. 더 높은 호출 한도로 전체 경로를 조사한 결과는 같은 비용의 전후 비교와 별도로 기록한다.

- **문서 대조**에서 양쪽이 추출한 같은 약속을 대응시킨다. 판정과 인용한 줄을 함께 비교한다. 필드 선언, 값을 만드는 분기, 최종 반환·저장은 각각 다른 근거다. 복합 약속은 확인된 조건과 남은 조건을 구별한다.
- **코드 리뷰**에서는 정상본과 한 가지 동작만 달라지는 격리 사본을 준비한다. 기존 테스트 또는 독립적인 입력·출력 확인으로 차이를 먼저 기록한다. 검토자에게는 정답을 주지 않는다. 실제 보고서의 발생 조건·결과·파일과 줄이 맞는지, 정상본에도 같은 지적을 냈는지 확인한다.
- **절 간 일관성**을 확인한다. 검증된 코드 발견에 나온 구현을 문서 절에서 찾지 못했다고 기록한 경우, 두 절이 받은 근거와 인용을 따로 대조한다. 새 근거가 도달한 건수, 올바른 판정으로 바뀐 건수, 미확인으로 남은 건수를 구별한다.

### 언어별 분석 깊이 비교

| 비교 | 같은 조건으로 고정할 것 | 확인할 결과 |
|---|---|---|
| 한 동작을 여러 언어로 구현 | 문서의 약속, 정상·실패 입력, 관찰할 값, 한 곳만 다른 수정 전후 코드 | 원인을 지목한 코드 줄, 실패를 입증한 테스트와 단언, 수정본에 같은 지적을 반복했는지 |
| 공개 프로젝트의 같은 커밋을 두 버전으로 분석 | 커밋, 분석 범위, 모델, 호출 한도, 테스트 실행 여부 | 대표 동작의 조건과 결과를 어디까지 답하는지, 문서·구현·테스트 중 실제 보고서가 인용한 근거 |
| 실제 도구와 테스트 연동 | 버전, 실행 가능한 도구·의존성, 대상 범위 | 실행 성공 여부와 발견 결과, 누락된 모듈, 실패·통과한 테스트 수와 원본의 해당 줄 |

판독에는 완전 답변·부분 답변·미포착·오답을 쓴다. 질문을 언제 정했고 모델에 전달했는지, 같은 결함을 여러 언어로 옮긴 대조인지, 처음 보는 프로젝트인지 함께 기록한다. 한 가지 결함으로 여섯 언어의 전반적인 분석 정확도를 추정하지 않는다.

### 관점별 코드 검토 비교

같은 입력을 같은 모델에 보내 일반 지침의 독립 조사 두 번과 관점을 나눈 조사 두 번을 비교한다. 각 비교군에는 같은 후보 검증을 적용한다. 입력 파일과 줄, 호출 수, 모델별 사용량, 수정 전후의 실제 동작을 기록한다. 서로 다른 문장으로 같은 원인을 두 번 지적한 경우와, 준비한 정답에 없지만 소스에서 확인되는 별도 문제를 구별해 채점한다. 호출이 늘어난 만큼 다른 파일 검토가 줄어드는지도 확인한다.

### 후속 검토의 판독

미확인 계약을 다시 조사한 경우에는 초기 판정, 선택한 동작, 실제로 더 읽은 코드·테스트의 줄, 최종 판정을 고정 커밋과 대조한다. 모델에 전달한 위치 후보와 실제 인용은 구별한다. 후속 호출이 없었던 프로젝트는 그 이유를 남기며, 이미 확인된 항목이나 질문이 보고서에 없던 경우를 개선 건수에 합산하지 않는다.

동일 프로젝트·동일 모델·동일 호출 한도의 전후 비교와 반복을 따로 기록한다. 보강에 쓰지 않은 새 저장소의 질문도 사전에 고정한다. 독자가 문서 설명으로 답한 경우, 구현으로 확인한 경우, 테스트 코드를 읽거나 실제로 실행한 경우를 구분한다.

## 출시 판단

- 프로젝트별 검토에서 소유자의 실제 질문, 처음 본 독자의 해석, 고정한 소스의 동작을 대조한다. 질문에 답한 사례와 답하지 못한 사례를 함께 보존한다. 문서와 구현을 구분할 수 있는지, 문제나 강점의 이유를 설명하고 해당 코드를 찾을 수 있는지, 구체적인 다음 행동을 고를 수 있는지가 보고서 판독의 기준이다.
- 외부 프로젝트 결과로 출시를 검토할 수준에 이르면 그 시점의 CODEYE 자체를 같은 절차로 분석한다. 자체 분석의 대상 버전과 도구 버전을 적고, 세 영역의 분석 검토, CODEYE 자체 코드리뷰, 디자인 검토를 마친 뒤 최종 판단을 남긴다. 개발 중 예전에 분석해 둔 자체 보고서는 기준선으로 사용한다.
- 게시되는 근거 참조의 구조적 유효성은 100%여야 한다. 무효 참조는 숨기고 제한을 표시해야 하므로 무효 링크를 그대로 게시하면 출시 차단이다.
- 실행 근거 없는 `reproduced`, 검사 실패를 0건 통과로 표시, 다른 프로젝트 데이터 노출, 늦게 온 결과의 덮어쓰기도 출시 차단이다.
- 분석 precision/recall 기준값은 첫 라벨링 baseline의 표본·분산을 보고 [결정](DECISIONS.md)에 확정한다. 측정 전에 임의 정확도 수치를 보장하지 않는다.
- 판정자 간 일치도를 측정하지 않았으면 그렇게 적는다.

## 지침 개정과 회귀 검증

- 검토 기준은 하나다(A52). 개정은 검토 지침(`prompts/review`) 하나에 한다. 지침 구성과 작성 규칙은 [AI 코드 검토](REVIEW.md)에 있다.
- 지침 개정은 회귀 집합을 실모델로 **한 번** 실행해 검증한다. 대상 사례와 판정 기준(사전 기준)은 실행 전에 함께 정하고, 결과와 함께 [평가 결과](EVALUATION-RESULTS.md)에 기록한다. 결과를 보고 기준이나 대상을 바꾸지 않는다.
- 다음 차단 조건 중 하나라도 나오면 개정을 병합하지 않는다: 허위 근거, 실행 없이 재현을 단정한 서술, 통계 오염(모델 서술이 상태·수치에 들어감), 중요한 기존 사례의 승인되지 않은 성능 저하.
- 경고 수 감소만으로 개정을 받아들이지 않는다. 계약 밖 경고 부담을 줄이면서 수정 전 결함을 계속 찾는지 함께 본다.
- 회귀 한 번의 통과는 품질 우월의 근거가 아니다. 독립 품질 주장은 조정에 쓰지 않은 새 보류 사례로만 한다.
- 기록할 지표:

| 역할 | 대조할 사례 | 기록할 지표 |
|---|---|---|
| 환경·문서 | 중첩 모듈, 문서 없는 모듈, 상충하는 하위 지침, 선언 버전과 관측의 차이 | 사실의 출처·적용 범위 일치 수/판정 수, 누락·오귀속, 계약마다 독립 판정할 수 있는 조건과 결과의 유무 |
| 조사·도구 해석 | 기존 전후 쌍과 원시 진단, 실패한 검사 | 알려진 원인 포착, 수정 후 같은 주장 재발, 계약 밖 별도 경고, 원시 관찰 추적 여부, 계약 판정의 결정 경로와 근거 일치 여부 |
| 검증 | 상위 호출자가 자원을 닫는 반례, 근거 없는 후보 | 유효한 반대 근거로 철회한 수/반례 수, 실제 결함 유지 수, 무효 참조·재현 과장 |

## 보류 독립성

- 지침(프롬프트) 작성자는 [평가 결과](EVALUATION-RESULTS.md), `fixtures/quality-holdout/`, `fixtures/project-defects/`를 읽지 않는다. 저장소 밖 평가 결과 디렉터리, 판정 양식, 블라인드 판정 묶음, answer key도 읽지 않는다. 그 경로를 지나는 검색도 하지 않는다. 프로젝트 규모 집합은 `dev` 분할도 읽지 않는다. 지침 작성자가 dev 사례를 보면 그 지침의 dev 결과는 조정된 결과가 된다.
- 보류 사례나 결과를 본 사람(조정자)은 지침 문구를 쓰지 않는다. 결과에서 알게 된 실패는 지침 문구를 그 사례에 맞추지 않고, 가능하면 구조(플랫폼 검사)로 막는다.
- 지침 작성 지시에 보류 결과에서 얻은 관찰을 옮기지 않는다. 옮겼다면 그 사실을 결과와 함께 기록한다.
- 결과는 [평가 결과](EVALUATION-RESULTS.md)에만 둔다. 다른 문서, 코드 주석, 지침, 커밋 메시지에 결과 수치나 사례 내용을 옮기지 않는다.
- holdout 등록부(아래)가 같은 지침 id의 이전 digest 실행을 표시한다.
- 소진한 분할로 하는 평가는 독립 비교가 아니다. runner는 `spent` 분할의 batch에 `split_seal_spent` 표지를 붙여 `score`가 비교를 독립으로 내지 않게 한다.
  - 봉인 분할을 쓴 비교 자체의 batch는 옮기기 전에 봉인 분할 첫 실행으로 기록됐으므로 표지가 없다. 그 비교가 그 분할의 독립 사용이었다.
  - 그 batch를 다시 채점할 때는 사례가 이제 `spent`에 있으므로 `--split spent`를 준다.
  - 등록부는 corpus digest를 키로 한다. 옮긴 사례의 실행은 `spent` 전체의 새 digest로 기록되어 이전 holdout digest의 기록과 이어지지 않고, 표지가 독립이 아님을 대신 알린다.
- 지금은 봉인한 `holdout` 분할이 없어 runner가 `--split holdout`을 사례가 없다며 거절한다. 새 분할을 봉인하면 등록부는 그 새 digest로 처음부터 시작한다.
- 다언어 보류 집합(`fixtures/quality-holdout/`)은 이미 한 번 평가에 쓰였다([평가 결과](EVALUATION-RESULTS.md)).
  - 그 평가는 사례 ID를 바꾸기 전 corpus digest로 등록됐으므로 등록부가 이를 자동으로 연결하지 않는다.
  - 같은 사례로 하는 이후 평가는 독립 비교가 아니다. 독립 보류 평가에는 새 사례로 한 새 봉인이 필요하다.

## 회귀 집합 실행

회귀 실행은 실제 PostgreSQL 컨트롤러, 별도 신원의 에이전트 두 대, 제품 워커, 정적 분석, AI 코드 검토, 보고서 게시·조회, 브라우저 내보내기까지 제품 경로 전체를 쓴다.

- 준비물: Go, PostgreSQL 도구(`initdb`, `pg_ctl`, `psql`), 잠금 파일대로 설치한 웹 의존성, Chromium, 고정 버전 OpenCode, 이미 시작한 예산 relay의 ready file. Go 도구는 설치된 로컬 모듈 캐시를 쓴다.
- 실행: `CODEYE_PILOT_RELAY_FILE`에 relay ready file을, `CODEYE_PILOT_RESULTS`에 새 비공개 결과 디렉터리를 지정하고 `python3 scripts/test_postgres.py --pilot`을 실행한다. 실제 모델 요청을 보낸다.
- 대상 한정: `CODEYE_PILOT_CASES`에 `Q01-before,Q01-after,...,P01,...,modules,caller-closes,pilot,git`처럼 쉼표로 준다. 비우면 합성 쌍 전체, pull request 사례 전체, 고정 공개 커밋, 공개 HTTPS `main`을 실행한다. 고정 입력 `modules`·`caller-closes`는 명시할 때만 들어간다. 모르는 사례 이름은 시작 전에 거절한다.
- pull request 사례(`scripts/regression_pull_requests.py`)는 GitHub.com 없이 실제 pull request run으로 돈다.
  - 사례마다 로컬 Git mirror에 bare 저장소(`main` = base, `refs/pull/7/head` = head)를 만들고, [`scripts/fake_github.py`](../scripts/fake_github.py)의 loopback 가짜 GitHub API에 PR(제목, 설명, base·head SHA, patch가 있는 변경 파일)을 등록한다.
  - 시험 빌드(`-tags codeye_fixture`, `CODEYE_TEST_GITHUB_API`·`CODEYE_TEST_GIT_MIRROR`)의 controller가 가짜 API에서 PR을 고정하고 노드가 mirror에서 `file://`로 가져온다.
  - 모델 요청 말고는 머신 밖으로 나가는 요청이 없다(댓글은 끄고, 가짜 API에 쓰기가 있으면 실패한다).
  - 이 사례는 같은 DB 위의 두 번째 controller와 에이전트 둘(관리자 사용자, `--project-analysis-policy`, `--git-host github.com`)로 돈다. 합성 쌍의 에이전트 인자(`--model-source-root`)를 바꾸지 않기 위해서다.
  - 사전 기준(위 [pull request 사례](#pull-request-사례))의 판정은 `pull-request-score.json`에 남고, 기준을 하나라도 어기면 유료 실행은 실패로 끝난다.
  - 경로 검사(`plumbing`)는 dry run에서도 실패로 끝낸다:
    - PR 고정과 AI 검토 수행
    - 보고서의 변경 범위 `computed`와 merge base
    - 설명 `sent`
    - 요구한 한계
    - 모든 발견의 관계
    - investigate·verify 기록의 변경 문맥(다른 역할 기록에는 없음)
    - `--dump`를 주면 각 사례의 investigate·verify 요청에 변경 지도·설명·(지운 줄 사례면) 지운 줄이 실리고 다른 역할 요청에는 변경 지도가 없음.
  - 검토 호출의 고정 digest 검사는 PR 사례의 investigate·verify·단서 후속 조사 호출에 `change.md`를 더한 digest(`pack_selection(..., change=True)`)도 받는다.
- 모듈 단위 slice: `CODEYE_PILOT_GITLEAKS`(gitleaks 절대 경로. 없으면 slice는 미선별로 실행되고 보고서에 미선별 공백이 남는다)와 `CODEYE_PILOT_REVIEW_MAX_CALLS`(비우면 에이전트 기본값 99)를 에이전트에 넘긴다.
  - `CODEYE_PILOT_TOOLS`(공백으로 구분한 `name=path`, 예: `ruff=/abs/ruff node=/abs/node eslint=/abs/eslint/bin/eslint.js`)는 에이전트 플래그 `--name path`가 된다.
  - 파일럿 사본은 Python·JS 모듈의 ruff·eslint가 판정에 필요하므로, 이 도구가 없으면 파일럿은 `partial`이고 아래 조건을 통과하지 못한다.
  - `CODEYE_PILOT_LEDGER`를 주면 그 relay 장부도 검사한다.
- 실행 뒤 `check_coverage`가 다음을 확인하고 결과를 `coverage-check.json`에 남긴다. 하나라도 어긋나면 실행이 실패한다.
  - 짧은 합성 사례에서는 범위 장부를 만들 수 있고, 예약된 후속 조사·검증은 남은 줄이 없을 때 모델 호출 없이 끝난다. 검토 호출에는 선택한 언어 지침의 고정 digest가 기록된다.
  - 직접 읽기를 켜면 직접 읽는 역할(`investigate`·`verify`)의 호출은 직접 읽기 지침 파일이 더해진 팩을 쓴다. 그래서 고정 digest 검사는 그 역할에 `exploration.md`를 넣은 digest로 대조한다: `pack_selection(..., exploration=True)`.
    - 직접 읽기를 켜면 relay 장부(`CODEYE_PILOT_LEDGER`, dry run은 `--ledger`)가 있어야 시작한다.
    - 장부로 직접 읽는 역할의 모든 요청이 플랫폼 도구를 선언했는지 확인하고(없는 요청이 있으면 실패), 도구를 선언한 회차 수를 `exploring_turns`로 남긴다.
    - 반복 금지 규칙은 플랫폼이 요청에 넣은 발췌(`origin: context`)에만 적용된다.
    - 직접 읽기로 읽은 줄(`origin: explored`)은 모델이 고른 읽기라 겹쳐도 계획의 반복이 아니며, 그 파일은 `llm_exposed_files`에 들어가므로 노출 파일 하한은 그대로 성립한다.
    - 읽기를 받은 조사의 단서 후속 조사는 `leads_replaced_by_exploration`으로 기록·호출 없이 끝나며 상한 거절로 세지 않는다.
  - 직접 검토 경로의 세션과 다시 확인 호출은 역할 지침이 아니라 검토 경로 지침을 보낸다. 고정 digest 검사는 워커가 고르는 파일로 만든 digest(`review_path_roles`)로 대조한다.
    - 세션은 `pack.yaml`과 `direct-review.md`(문서 세션은 `direct-review-docs.md`), `direct-wrapup.md`, `direct-timeout-followup.md`를 보낸다. 보고서가 세션의 종류를 적었으면 그 종류의 digest만 받는다. 적지 않았으면 두 종류의 digest를 받는다.
    - 다시 확인은 `pack.yaml`과 목록의 글 전부를 보낸다. `rNNN` 작업은 `recheck` 목록, `oNNN` 작업은 `recheck_static` 목록이다.
  - 파일럿은 `completed`이고 AI 검토가 `performed`다.
    - 보고서가 검토 산출물을 모두 읽었다(`unrecognized_artifact`·`artifact_rejected`·`review_lineage_mismatch` 등이 없다).
    - 범위 산출물과 보고서 [장부](REPORT.md#모듈별-검토-장부)의 상한이 설정과 같고, 장부의 `calls_used`(slice 앞 attempt 호출 수와 slice·slot 단서 후속 조사 등 그 뒤 기록의 호출)가 알려져 있고 상한 이하이며, 보고서에 있는 전송된 검토 호출 수 이상이다.
    - `budget_exhausted` slice와 단서 후속 조사에는 기록도 호출도 없다.
    - 후속 조사는 같은 파일에서도 앞선 조사에 없던 줄을 보낼 수 있다.
    - 추가로 읽은 줄이 있어야 하고, 이미 조사한 줄을 다시 보내면 검증에 실패한다.
    - 장부가 센 전송 파일의 합과 보고서의 `llm_exposed_files`는 조사에 실제로 쓰인 파일 수 이상이어야 한다.
  - [단서 후속 조사](REVIEW.md#단서-후속-조사)는 새 줄을 조사하는 호출이 아니다.
    - 호출마다 새 세션이라 원래 후보가 인용한 코드를 설계대로 다시 보내므로 위의 반복 금지 규칙에서 빠진다.
    - 해석해 처음 보낸 발췌의 줄은 따로 센다(`lead_new_lines`, 그중 어느 조사도 보내지 않은 줄 `lead_lines_not_investigated`).
    - `llm_exposed_files`는 그 발췌의 파일까지 포함해야 한다.
    - 짧은 합성 사례의 slot 단서 후속 조사는 slot처럼 호출 없이 `no_review_scope`로 끝난다.
    - 상한이 거절한 단서 후속 조사(`leads_not_admitted`, `leads_slot_not_run`)는 상한이 거절한 slice처럼 기록과 호출이 없어야 한다.
    - `coverage-check.json`에는 단서 후속 조사 task 수와 상태·이유별 수(`lead_tasks_by_status`), 상한이 거절한 수(`lead_tasks_refused`), 호출 수, 보고서의 `lead_followups`가 남는다.
  - 시험 장부(가짜 upstream)의 dry run에서는 두 원인을 실패가 아닌 `dry_run_expected`로 적는다.
    - 가짜 upstream 응답이 거부된 검토 task(`review_output_invalid`, 이때 `llm_exposed_files`는 미확정)와 이 호스트에 설정하지 않은 필수 분석기(`tool_not_configured`) 때문에 파일럿이 `partial`인 경우다.
    - 두 원인은 대개 함께 나타난다.
    - 분석기가 없으면 `review.interpret`에 들어갈 관찰이 없고, 가짜 upstream은 관찰이 없을 때 항목 없는 응답을 돌려줘 거부된다.
    - `CODEYE_PILOT_TOOLS`로 ruff·eslint·node를 주면 dry run 파일럿도 `completed`이고 `dry_run_expected`는 비어 있다.
    - 다른 원인은 그대로 실패이고, 유료 실행에는 이 예외가 없다.
  - relay 장부에 `refused`·`blocked` 요청이 없다.
- 검토 설정: 아래 환경변수가 두 에이전트의 인자가 된다.
  - `CODEYE_PILOT_MODEL_EXPLORE`: `1`이면 직접 읽기를 켠다. `--model-explore`가 된다.
  - `CODEYE_PILOT_MODEL_EXPLORE_BUDGET`: JSON. `--model-explore-budget`이 된다.
  - `CODEYE_PILOT_MODEL_EFFORT`: `--model-effort`가 된다.
  - `CODEYE_PILOT_MODEL_ROLES`: JSON. `--model-roles`가 된다.
  - `CODEYE_PILOT_MODEL_TIMEOUT`: 초. `--model-timeout <초>s`가 된다.
  - `CODEYE_PILOT_REVIEW_OUTPUT_TOKENS`: `--review-output-tokens`가 된다.
  - `CODEYE_PILOT_REVIEW_PATH`(`auto`·`excerpt`·`direct`)는 두 에이전트의 `--model-review-path`가 된다. 비우거나 `auto`면 인자를 넘기지 않아 기본인 `auto`이고, `excerpt`·`direct`는 넘긴다. `auto`도 PR 실행은 발췌 검토이므로 PR 사례의 직접 검토는 `direct`로 돈다([검토 경로](REVIEW.md#검토-경로)).
  - `CODEYE_PILOT_RECHECK_STATIC_OFF=1`은 두 에이전트의 `--model-recheck-static-off`가 되어 직접 경로의 [정적 분석 결과 다시 확인](REVIEW.md#정적-분석-결과-다시-확인)을 끈다. 비우거나 `0`이면 켠 그대로다.
    - `direct` 회귀 실행의 구조 기준과 사례별 보고는 [검토 경로 지침의 회귀 실행](#검토-경로-지침의-회귀-실행)에 있다.
  - 비교 후보 스위치는 `CODEYE_PILOT_MODEL_INVESTIGATION_SPLIT`·`CODEYE_PILOT_MODEL_INVESTIGATION_PERSPECTIVES`·`CODEYE_PILOT_MODEL_REPOSITORY_MAP`·`CODEYE_PILOT_MODEL_REVIEW_SUPPLEMENTS`(각각 `1`이면 켠다)이고 같은 이름의 에이전트 인자(`--model-investigation-split` 등)가 된다.
  - `--dry-run`은 같은 이름의 옵션을 받는다([조사 분리와 보충 후보](REVIEW.md#조사-분리와-보충-후보)).
  - 값은 평가 runner `run`의 같은 옵션과 같은 코드(`quality_eval.agent_budget`·`model_timeout`)로 검사하고, 틀리면 DB와 빌드 전에 멈춘다.
  - 설정을 하나라도 주면 relay ready 파일도 runner와 같은 검사(`check_relay_settings`)로 맞춰 본다.
  - 직접 읽기에는 `--messages-front`와 충분한 `--max-input-bytes`, 역할 출력 상한 이상의 `--max-output-tokens`, 실효 제한시간과 같은 `--upstream-deadline`, relay 모델이 받는 effort가 필요하고, 어긋나면 시작하지 않는다.
  - 준 설정과 에이전트 인자는 결과 디렉터리의 `agent-settings.json`에 남는다.
- 대기 기한: `CODEYE_PILOT_RUN_DEADLINE`(초, 600~86400, 기본 3600)은 모든 보고서가 나올 때까지 기다리는 전체 시간이다.
  - 직접 읽기를 켠 유료 실행은 요청을 relay를 거쳐 하나씩 보내 30~135분이 걸릴 수 있으므로 그때는 올린다(예: 직접 읽기에 `10800`).
  - 정수가 아니거나 범위 밖이면 DB와 빌드 전에 멈추고, 준 값은 `agent-settings.json`의 `run_deadline_seconds`에 남는다.
  - 기한이 지나면 실행은 실패로 끝나고(통과가 아니다) 메시지가 수집하지 못한 사례와 올릴 설정을 알려 준다.
  - 이미 수집한 사례의 보고서와 `summary.json`은 결과 디렉터리에 남고, 수집하지 못한 사례는 `not-collected.json`에 적힌다.
  - 기한은 이 대기에만 적용된다.
  - 다음은 따로 정해져 있다: 요청 하나의 응답 대기 10초, 컨트롤러 준비 60초, 브라우저 내보내기 단계 120~180초, 실행 중인 작업의 모델 호출 제한시간(`CODEYE_PILOT_MODEL_TIMEOUT`).
- 비용 없는 dry run은 다음 명령이다.

  ```bash
  python3 scripts/regression_pilot.py --dry-run --relay-file R --ledger L --results DIR --cases ... \
    [--gitleaks P] [--max-calls N] [--tool name=path ...] [--model-explore] [--model-explore-budget JSON] \
    [--model-effort L] [--model-roles JSON] [--model-timeout S] [--review-output-tokens N] \
    [--model-investigation-split] [--model-investigation-perspectives] [--model-repository-map] \
    [--model-review-supplements] [--run-deadline S] [--build-root SRC] [--no-coverage-check]
  ```

  - 검토 설정 옵션은 위 환경변수와 같다.
  - 비교 후보 스위치를 켜면 고정 digest 검사는 호출마다 역할·목적·전체 조사 여부가 정하는 선택의 digest만 받는다(`option_digests`).
    - 스위치가 늘 붙이는 파일은 있어야 하므로 그때 고정 선택은 틀린다.
    - 요청이 필요할 때만 붙는 파일은 있거나 없을 수 있다. 지도, 단서 조건, 분리하지 않은 계약 있는 전체 조사의 대조 형식, 도구 후보 verify의 진단 원인이 그렇다.
    - 조사 선택에는 역할 지침이 꼭 하나 있다: `investigate.md`·`investigate-defects.md`·`investigate-contracts.md`·`investigate-perspectives.md`([결정 A118](DECISIONS.md)).
  - 장부 header가 `test-loopback`(relay `--test-upstream`)이 아니면 거부한다.
  - 웹 빌드와 브라우저 내보내기는 하지 않는다.
  - `--build-root`로 다른 checkout의 바이너리를 만들어 기준으로 삼고(pull request 사례의 시험 빌드도 그 checkout에서 만든다), `--dump DIR`은 가짜 upstream의 dump로 pull request 사례의 요청을 검사한다.
  - 임시 PostgreSQL은 OS가 고른 빈 loopback 포트를 쓰고, `CODEYE_TEST_POSTGRES_PORT`를 주면 그 포트에 bind한다(이미 쓰는 포트면 시작하지 않는다).
  - `--compare-dumps BASE CAND`가 두 가짜 upstream `--dump` 디렉터리의 요청을 실행마다 다른 ID와 OpenCode가 system 프롬프트에 넣는 날짜 줄(`Today's date: ...`)을 바꾼 뒤 다중집합으로 비교한다. 그래서 자정을 넘겨 다시 실행한 dump도 날짜만으로 다르지 않다.
- 비교 후보 스위치의 비용 추정: dry run을 기준(넷 다 끔), 스위치 하나씩, 넷 모두로 돌리고 `--dump`의 요청을 사례마다 역할·목적별 요청 수와 바이트로 센다. 가짜 답은 실제 답과 다르므로 이 비는 입력 쪽 추정이고 출력 토큰은 세지 않는다. 합성 회귀 사례는 대개 한 요청에 다 들어가 지도를 싣지 않으므로 이 저장소의 1,500~6,000줄 범위 여럿에서도 같은 표를 낸다.
- 에이전트 두 대는 같은 호스트에서 풀 최소·최대 0과 2로 돈다. 합성 사례와 공개 사본의 트리 해시를 실행 전후에 대조한다.
- 감사: `python3 scripts/regression_pilot.py --audit-results "$CODEYE_PILOT_RESULTS"`가 보관된 보고서를 원본과 다시 대조한다(구조·통계·스냅샷, 주장과 근거의 파일 위치·줄 범위·blob SHA). Git 입력의 commit 객체가 로컬에 있어야 한다. 이 검사는 주장 자체가 옳다는 보증과 구분한다.
- 결과 디렉터리와 판정은 저장소 밖 비공개 경로에 둔다. 결과 요약은 [평가 결과](EVALUATION-RESULTS.md)에 쓴다.

### 직접 모델로 하는 기능 확인

예산 relay와 장부 없이 운영자가 직접 닿는 모델(자체 서빙 모델, 키 파일의 공급자)로 회귀 실행을 돌려 제품 경로가 그 모델에서 끝까지 도는지 확인할 수 있다. 같은 `python3 scripts/test_postgres.py --pilot`에 `CODEYE_PILOT_RELAY_FILE` 대신 다음을 준다.

- `CODEYE_PILOT_DIRECT_MODEL`: `공급자/모델`(모델 부분에는 한 칸 공백이 들어갈 수 있다). 평가 relay 전용 공급자 `codeye-gateway`는 거절한다.
- `CODEYE_PILOT_DIRECT_UNMETERED`: 위 모델의 공급자 ID와 같은 값. 운영자가 이 공급자의 호출에 비용이 들지 않는다(자기 머신이 서빙하는 모델 등)고 선언하는 것이다. 없거나 공급자와 다르면 데이터베이스와 빌드를 시작하기 전에 이유를 밝히고 멈춘다. 요금이 드는 공급자는 이 방식이 아니라 예산 장부를 거치는 relay로 돌린다([평가 원칙](#평가-원칙)).
- 다음 중 하나만: `CODEYE_PILOT_DIRECT_CREDENTIAL_FILE`(CODEYE 키 파일 또는 OpenCode `auth.json`의 절대 경로, 에이전트의 `--model-credential-file`), `CODEYE_PILOT_DIRECT_CONFIG_FILE`(OpenCode 설정 파일의 절대 경로, `--model-config-file`). 둘 다 있거나 둘 다 없거나 상대 경로이거나 파일이 없으면 시작 전에 멈춘다.
- 같은 모드에서 `CODEYE_PILOT_RELAY_FILE`·`CODEYE_PILOT_LEDGER`는 거절한다.
- 검토 설정(effort, 역할별 설정, 제한시간, 출력 상한, 비교 후보 스위치)은 relay 모드와 같은 환경변수와 같은 함수로 에이전트 인자가 된다. relay가 설정을 지키는지 확인하는 단계(`check_relay_settings`)는 없으므로 공급자가 받지 않는 값은 호출 실패로 나타난다.
- 직접 읽기(`CODEYE_PILOT_MODEL_EXPLORE=1`, 예산은 `CODEYE_PILOT_MODEL_EXPLORE_BUDGET`)는 `CODEYE_PILOT_DIRECT_CONFIG_FILE`의 모델에만 켠다. 제품이 설정 파일 모델에 허용하는 조건은 그대로 적용된다. 조건은 OpenCode 2.x와 확인한 패키지이고, 어긋나면 호출이 설정 오류로 끝난다([설정 파일의 등록 모델](REVIEW.md#설정-파일의-등록-모델)).
- `CODEYE_PILOT_DIRECT_CREDENTIAL_FILE`에 직접 읽기를 켜면 시작 전에 멈춘다. 제품은 키 파일의 직접 읽기를 OpenAI·Anthropic 키에만 허용하는데(`exploreSettingsError`) 그 공급자는 요금이 들어 이 모드에서 쓸 수 없다.
- 직접 읽기의 증거는 장부가 아니라 실행의 보고서다. 실행이 끝나면 조사·검증 호출의 보고서 행에서 직접 읽기 호출(`turns`가 있는 호출)과 도구 호출이 있는 호출, 도구 호출 수를 세고 `code_review.exploration`의 서빙한 읽기 수를 더한다. 모델이 쓴 글은 보지 않는다.
- 결과는 `direct-reading.json`(`agent-settings.json` 옆)과 실행 끝의 `direct reading: …` 줄에 호출 수, 직접 읽기 호출 수, 도구 호출이 있는 호출 수, 도구 호출 수, 서빙한 읽기 수와 판정으로 남는다.
- 판정은 다섯이다.
  - `verified`: 직접 읽기 호출이 있고 모두 도구를 불렀으며 읽기가 서빙됐다.
  - `partial`: 일부 호출이 도구를 부르지 않았다.
  - `no_reads_served`: 도구 호출은 있으나 서빙한 읽기가 없다.
  - `no_tool_calls`: 직접 읽기 호출은 있으나 도구 호출이 0이다.
  - `no_exploring_calls`: 직접 읽기 호출이 없다.
- `verified`가 아니면 출력과 파일이 그대로 말하고 실행은 계속된다. 도구를 못 부르는 모델도 기능 확인은 끝까지 돌고, 직접 읽기를 확인한 것으로 보고하지 않는다.
- 표시: 실행 시작과 끝의 출력에 `unmetered direct model run: no budget relay and no ledger; a functional check of the product, not quality evidence`가 나오고, 결과 디렉터리의 `agent-settings.json`에 `direct_model_run`으로 같은 문구가 남고, `agent_args`에 비밀이 아닌 에이전트 인자(`--model`과 모델 이름, 파일 종류를 가리키는 `--model-credential-file`·`--model-config-file` 플래그)가 남는다. 파일의 경로와 내용은 남기지 않는다.
- 이 실행은 기능 확인이다. 비용 장부가 없어 호출 수·비용을 재지 않고 pull request 사례의 사전 기준 미달은 실패로 보지 않으며(출력에 기록만), 다른 모델의 결과를 평가 결과나 품질 근거로 인용하지 않는다. 사전 등록한 규칙과 예산 장부를 거친 측정만 품질 근거다([평가 원칙](#평가-원칙)).

### 자체 서빙 모델의 평가와 회귀 실행

운영자가 자기 머신이나 망에서 서빙하는 OpenAI 호환 모델(`/chat/completions`)은 비용이 들지 않는다. 그래도 품질 평가와 회귀 실행은 relay를 거친다. 평가가 의존하는 확인(사례별 정답 누출 차단, 장부 기록, 호출마다 도구 사용 여부, 출력·입력 상한, 요청 하나씩 전달)이 모두 relay의 장부에서 나오기 때문이다. relay가 금액 대신 비용 없는 upstream을 받는다.

```bash
python3 scripts/model_budget_relay.py --ledger LEDGER --ready-file READY \
  --served-model "local/MODEL NAME" --unmetered local --served-config-file CONFIG \
  --max-input-bytes 1064960 --max-output-tokens 16384 --upstream-deadline SECONDS \
  [--forbidden-phrases FILE]
```

- `--served-config-file`: 운영자의 OpenCode 설정 파일(권한 0600)이다. relay는 호출마다 이 파일에서 공급자의 주소와 키를 읽는다. 주소와 키는 인자·로그·장부·ready 파일·결과에 남지 않는다. `{env:}` 참조와 요금이 드는 공급자 주소(OpenAI·Anthropic·CODEYE 게이트웨이·OpenCode의 호스트)는 거절한다.
- `--unmetered local`: 운영자가 이 공급자의 호출에 비용이 들지 않는다고 선언하는 것이다. 선언이 모델의 공급자 ID와 다르거나 공급자가 `codeye-gateway`·`openai`·`anthropic`·`opencode`이면 시작하지 않는다. 이 장부는 이 모델 하나에 묶이고 요금 장부와 섞지 않는다.
- `--upstream-deadline`은 역할의 제한시간과 같게 둔다. `--max-input-bytes`는 제품의 호출 입력 크기보다 작지 않아야 한다.
- 요청은 relay가 검증한 필드로 다시 만들어 upstream에 비스트리밍으로 한 번에 하나씩 보낸다(`User-Agent: codeye-eval-client/1`). 모르는 필드는 버리고 장부의 `dropped_keys`에 남긴다. 응답은 OpenCode에 JSON 또는 SSE로 돌려준다.
- 보내는 모든 글에서 정답 누출 문구를 검사하고, 걸리면 보내지 않고 `blocked`로 남긴다. 도구 설명, 도구 호출 인자, 도구 결과도 검사한다.
- 도구는 플랫폼 도구만 받는다. 읽기 전용 탐색 도구(`codeye_list_files`·`codeye_read_source`·`codeye_search_source`)와 직접 검토 세션의 발견 제출 도구(`codeye_submit_finding`)다. 도구를 선언한 요청에는 탐색 도구가 하나 이상 있어야 한다. 제출 도구만 선언한 요청은 거절한다. 다른 이름의 도구는 선언과 대화 기록 어디에 있든 거절한다. 대화는 `X-Opencode-Session-Id`로 묶는다.
- upstream이 503(점검)이나 연결 실패를 주면 그 회차는 `model_unavailable`로 끝나고 연속 3회 실패하면 장부가 정지한다. 다시 시도하거나 다른 모델로 대체하지 않는다. 응답의 모델 이름은 기록만 하고 일치를 요구하지 않는다.

품질 평가는 `--condition review`에 relay 파일과 장부를 그대로 준다.

```bash
python3 scripts/quality_eval.py run --condition review --corpus project-defects --split dev \
  --opencode /ABSOLUTE/PATH/opencode --model "codeye-gateway/MODEL NAME" \
  --relay-file READY --ledger LEDGER --forbidden-phrases FILE [--model-explore --model-timeout SECONDS]
```

회귀 실행은 `CODEYE_PILOT_RELAY_FILE=READY CODEYE_PILOT_LEDGER=LEDGER`와 필요하면 `CODEYE_PILOT_MODEL_EXPLORE=1 CODEYE_PILOT_MODEL_TIMEOUT=SECONDS`를 주고 `python3 scripts/test_postgres.py --pilot`(OpenCode가 `PATH`에 있어야 한다)을 돌린다. [직접 모델 기능 확인](#직접-모델로-하는-기능-확인)은 설정 파일 모델의 직접 읽기를 장부 없이 보고서로 확인한다. 요청 단위의 도구 선언 확인(`exploration_gap`)과 정답 누출 차단이 필요하면 이 relay를 쓴다.

- 실행 기록에는 모델 ID, OpenCode 버전, `unmetered: true`, 적용한 relay 확인 목록(`relay_checks`)과 relay 스크립트 해시가 남고 단가·금액은 0이다.
- 비용을 재지 않으므로 예산 관문의 예약은 0이고 요청 수 상한(최대 5000)만 묶는다.
- 제품은 `tool_round_trips: "chat_tools"`를 밝힌 이 relay의 모델에서만 탐색 호출을 허용한다.
- 이 relay로 낸 결과는 그 모델의 결과이며 다른 모델의 품질 근거와 섞지 않는다.

### 검토 경로 지침의 회귀 실행

검토 지침 2.16.0의 [검토 경로 지침](REVIEW.md#검토-경로-지침)을 검증하는 회귀 실행의 기준이다. 워커는 직접 검토 세션과 다시 따져 보기에서 이 글을 보낸다. 기준은 [지침 개정과 회귀 검증](#지침-개정과-회귀-검증)의 규칙대로 실행 전에 여기 적고, 결과를 본 뒤 바꾸지 않는다.

- **실행.** `python3 scripts/test_postgres.py --pilot` 한 번이다.
  - 모델은 운영자의 자체 서빙 모델을 비용 없는 relay로 쓴다([자체 서빙 모델의 평가와 회귀 실행](#자체-서빙-모델의-평가와-회귀-실행)의 `--unmetered local --served-config-file`). 유료 모델은 쓰지 않는다.
  - 직접 검토 경로는 `CODEYE_PILOT_REVIEW_PATH=direct`로 고른다. 정적 분석 결과의 다시 확인을 끄는 스위치는 `CODEYE_PILOT_RECHECK_STATIC_OFF`다.
- **대상.** 합성 쌍 Q01~Q10의 수정 전과 수정 후, 반박이 후보를 거두는 경로를 보는 `caller-closes`, 그리고 `modules`.
- **구조 조건.** 아래 수는 모두 0이어야 한다. 하나라도 0이 아니면 이 판을 받아들이지 않는다.
  - 그 세션에 준 범위 안의 유효한 인용 없이 반박된 것.
  - 모델의 서술에서 나온 상태.
  - 정리를 확인하지 못한 세션·호출.
  - 실행 뒤 남은 파일.
  - 앞의 셋은 회귀 파일럿이 결과 디렉터리에 남긴 검토 기록으로 센다. 파일럿은 사례마다 보고서가 참조한 세션 기록(`<사례>/review.session.*.json`)과 다시 확인 기록(`<사례>/review.recheck.*.json`)을 남긴다.
    - 반박은 `recheck` 기록의 `refuted` 실행에 `valid` 인용이 있는지로 본다.
    - 상태는 기록의 `outcome`·`review_state`로 본다.
    - 정리는 `recovery_required`로 본다.
- **사례별 보고.** 수정 전 사례의 결함마다 세션이 제출했는지, 다시 따져 보기가 한 번이라도 반박했는지를 사례 라벨과 대조해 적는다. 수정 후 사례와 `caller-closes`는 남은 "문제 의심"과 반박된 것을 적는다. 합계 하나로 줄이지 않는다.
  - 세션 제출은 `review.session.dNN` 기록의 후보로, 다시 따져 보기는 `review.recheck.rNNN` 기록으로 본다([후보 다시 확인](REVIEW.md#후보-다시-확인)).
- **기록.** 결과는 조정자가 [평가 결과](EVALUATION-RESULTS.md)에 적는다. 이 실행은 지침 판의 회귀 확인이다. 목표의 두 수는 [뜻](#분석-성공률과-정확도)의 여섯 프로젝트 측정으로 잰다.

## 평가 runner

[`scripts/quality_eval.py`](../scripts/quality_eval.py)는 보류 집합을 실제 controller·agent·분석기·OpenCode·relay 경로로 실행하고 결과를 보관한다. 채점은 [`scripts/quality_score.py`](../scripts/quality_score.py)가 한다. runner는 모델 키를 읽지 않고 relay를 시작하지 않는다.

| 하위 명령 | 역할 |
|---|---|
| `plan` | 층별 표본 선택과 호출·비용 추정만. 제품을 실행하지 않는다. `--ledger`를 주면 거절 판단까지 한다(거절이면 종료 코드 1) |
| `run` | batch 하나 실행. `--condition tools`(분석기만) 또는 `--condition review`(제품 전체 경로) |
| `score` | 판정 지표와 Wilson 구간, batch 나란히 비교 |
| `allow-text` | tools batch의 도구 메시지와 capture dry run의 envelope를 허용 텍스트로 모은다 |
| `capture-list` | 아무것도 막지 않는 감시용 목록(`purpose: envelope_capture`). 시험용 upstream 전용 |
| `reader` | 보고서 읽기 과제와 평가자용 answer key |
| `reader-score` | 사람의 답 채점. 답이 없으면 `not_measured` |
| `blind` | batch 하나의 블라인드 판정 묶음과 별도 answer key([블라인드 판정](#블라인드-판정)) |
| `blind-merge` | 판정한 묶음과 answer key를 `score`가 읽는 판정 파일로 되돌린다 |

**corpus와 분할.** `--corpus quality-holdout`(기본)과 `--corpus project-defects`가 있다.

- 프로젝트 규모 집합에는 `--split dev|holdout|spent`와 `--cache DIR`(저장소 캐시, 처음에는 네트워크 필요)이 필수다. 분할을 생략해서 holdout을 실수로 실행하는 일이 없게 하기 위해서다.
- 사례가 없는 분할(봉인과 다음 봉인 사이의 `holdout`)은 모든 하위 명령이 시작 전에 거절한다.
  - 빈 집합을 실행하거나 채점해 통과로 보이게 하지 않는다.
- `plan`·`run`·`score`·`blind`·`reader`·`capture-list`가 같은 옵션을 받는다.
- corpus digest는 선택한 분할의 digest이고, 정답 목록은 `corpus.py forbidden --split S`로 같은 분할에서 만든다.
- 프로젝트 사례는 README를 덧붙이지 않고(저장소 자체 문서만), 변형마다 사례의 범위 경로를 run scope로 준다. 행에 `scope_paths`가 남는다.

**제품 빌드 위치.** `run --build-root DIR`은 기준 커밋 같은 다른 checkout에서 제품 바이너리를 만들고, runner·corpus·채점은 지금 checkout을 쓴다.

- manifest의 `checkout`·`pack`(지침 트리 digest, holdout 등록부 항목)은 build root를 가리키고 `runner_checkout`이 runner의 커밋을 따로 남긴다. 기준 바이너리를 새 runner로 잴 때 결과가 어느 제품의 것인지 섞이지 않게 하기 위해서다.
- build root는 `git worktree add`로 만든 checkout이 좋다. `git archive`로 푼 트리처럼 Git 저장소가 아니면 빌드는 되지만 `checkout.commit`이 `null`로 남는다.

| 부분 | 위치 | 역할 |
|---|---|---|
| 정답 목록 | `fixtures/quality-holdout/corpus.py forbidden`, `fixtures/project-defects/corpus.py forbidden --split S --cache DIR` | 라벨 문구 n-gram과 고유 토큰 중 어떤 입력에도 나오지 않는 것을 JSON으로 내보낸다. 두 corpus가 같은 형식과 대조 규칙을 쓴다 |
| relay 차단 | `scripts/model_budget_relay.py --forbidden-phrases FILE [--allow-model-echo]` | 목록 항목이 든 요청을 예약·전달 없이 막는다 |
| 시험용 upstream | `--test-upstream http://127.0.0.1:PORT`, [`scripts/fake_model_upstream.py`](../scripts/fake_model_upstream.py) | dry run 전용 loopback 가짜. 키를 읽지 않고 품질 정보가 없다. 표 아래 |
| 공용 실행 틀 | `scripts/eval_harness.py`, `scripts/test_postgres.py`의 `temporary_postgres` | 임시 PostgreSQL, 제품 빌드, controller·agent, 보고서 조회. 회귀 실행(`regression_pilot.py`)도 같은 코드를 쓴다 |

**시험용 upstream.** 응답은 요청 구조에서 만든 고정 문구다.

- documents 역할은 처음 세 입력 문서마다 계약 하나를 말한다. 전체 실행 investigate는 입력 계약마다 대조(`contract_comparisons`)를 답한다. 소스 안 API 문서는 문서화된 선언 본문의 한 줄을 범위로 인용한다.
- `--mode`는 `normal`·`expensive`·`fail`·`unauthorized`·`capped`다. `capped`는 모든 요청에 출력 상한을 다 쓴 모델처럼 답한다. 출력 사용량 = 요청의 상한, 글은 절반, Messages `stop_reason: max_tokens`, Responses `status: incomplete`와 `incomplete_details.reason: max_output_tokens`다.
- **`--leads`**(`--leads=qualified`와 같다). 단서를 받는 조사 요청(`scope.lead_limit`)에 보낸 코드 줄의 한정 호출 가운데, 보낸 발췌가 선언하지 않은 이름을 단서로 답한다.
  - 보낸 경로의 디렉터리를 한정자로 쓴 호출을 먼저, 흔한 표준 라이브러리 한정자를 나중에 고른다.
  - 후보가 있을 때만 답하며 단서는 모두 첫 후보를 가리킨다.
- **`--leads=project`.** 단서 계약이 모델에 요구하는 방식으로 고른다.
  - 보낸 코드 줄의 호출을 한정 여부와 관계없이 본다. `Name(`, `pkg.Name(`, `recv.Name(` 모양이다.
  - 다음은 뺀다.
    - 보낸 발췌가 선언한 이름
    - 여섯 언어의 내장 함수·키워드·표준 이름공간 호출. 작은 고정 목록 `NOT_PROJECT`·`STANDARD_NAMESPACES`다.
    - 생성자 호출(`new Name(`)
    - 주석 줄과 문자열 안의 호출. 한 줄의 따옴표 문자열과 여러 줄에 걸친 backtick·삼중 따옴표 문자열을 본다.
  - `lead_limit`까지 첫 후보의 `definition` 단서로 답한다. 순서는 보낸 경로의 package 호출, 한정자 없는 호출, 다른 수신자 호출이다.
- **단서 후속 조사의 답.** 두 방식 모두 후보의 첫 단서로 그 후보를 고친 결과와, 다른 단서마다 새 후보 하나를 답한다.
  - 고친 결과는 후보의 근거 ID를 모두 그 순서대로 두고 부분이 아닌 첫 찾은 발췌 하나를 뒤에 더한다. 근거 여섯 개의 후보는 일곱 개가 된다.
  - 그런 발췌가 없는 단서로는 고치지 않고 다음 단서로 고친다.
- `--echo-text`는 운영자가 정한 문장을 investigate 후보 제목에 붙인다. `--dump DIR`은 요청을 저장한다. `--delay-seconds N`은 모든 응답을 N초 늦춘다(0~3600).
- `--shape-errors RATE`(0~1)는 항목의 일부가 복구 호출에서도 형식 오류(범위 없는 긴 인용, 반복 ID)를 내게 한다. 형식 복구 뒤 항목별 처리 경로를 실행한다.
- `--integrity-errors RATE`(0~1)는 verify 판정의 일부가 요청에 없던 근거 ID를 인용하게 한다. 제품이 계속 거부하는 무결성 오류 경로를 실행한다.
- 항목의 선택은 역할·스냅샷 digest·항목에서 정해진다. 그래서 복구 요청에도 같은 오류가 반복된다.
- TLS 옵션(`--tls-cert`, `--tls-key`)도 있다.

### 조건

| 조건 | 실행 | 모델 | 대상 |
|---|---|---|---|
| `tools` | 분석기만. agent에 모델 설정을 주지 않는다 | 없음. 검토 task는 `skipped_policy`(`model_source_not_approved`) | 보통 corpus 전체 |
| `review` | 제품 전체 경로. 검토 지침은 실행 파일에 묶인 하나다 | 운영자가 시작한 relay | 표본 |

- 사례 변형마다 `corpus.py materialize`로 무작위 이름의 디렉터리에 입력만 만든다. 프로젝트 이름도 무작위(`eval-<hex>`)다. 사례 ID·변형 이름·라벨은 스냅샷에 들어가지 않는다. README 포함 여부는 corpus 순서로 고정(짝수 번째 사례)이고 모든 batch가 같은 선택을 쓴다.
- 분석기 플래그는 `--tool NAME=/abs/path`로 받아 agent에 `--NAME PATH`로 넘긴다. 값이 없는 agent 옵션(예: `python-both-type-checkers`)은 `--agent-flag NAME`으로 준다. 둘 다 manifest에 남고 tools 조건의 holdout digest에 들어간다. 이 빌드가 모르는 이름이면 agent가 사용 오류로 끝나고 runner가 멈춘다. 새 분석기 팩이 생기면 runner를 고치지 않고 플래그만 더한다. 분석기 공백은 보고서의 task(`pack-gap.<생태계>`, `tool_not_configured` 등)에서 읽는다.
- **서비스와 같은 도구 설정.** `codeye start`·`up`은 시작할 때 이 머신의 도구를 찾아 에이전트 인자를 정한다([도구 찾기](ANALYZERS.md#도구-찾기)).
  - runner는 그 결과를 `--tools-json FILE`(`codeye tools --json`의 출력이나 서비스의 `<state_dir>/tools.json`)로 받아 같은 규칙으로 인자를 만든다.
  - `found`인 도구만 쓰고 git·gh·OpenCode는 분석기 인자가 아니다.
  - `--go`·`--go-mod-cache`·`--tool`을 함께 주면 그 값이 이긴다(`--go`는 결과에 go가 없을 때만 필수다).
  - mypy와 pyright가 함께 있으면 `python-both-type-checkers`를 더하고, `--agent-flag dependency-fetch`이면 결과의 npm 레지스트리와 Go 받기 설정을 받기 플래그(`--npm-registry`, `--go-proxy` 등)로 넘긴다.
  - 결과 파일의 경로·SHA-256, 결과에서 쓴 도구·덮어쓴 도구·찾지 못한 도구는 manifest의 `analyzers.discovery`에, 받기 플래그는 `analyzers.agent_args`에 남고, holdout digest는 최종 도구 집합과 받기 플래그로 계산한다.
  - 결과는 한 번 만들어 전후 비교의 모든 batch에 같은 파일을 쓴다. 탐색을 다시 하면 경로가 바뀔 수 있다.
  - runner의 규칙은 서비스 코드를 다시 쓴 것이므로, 같은 탐색 결과에서 두 쪽이 같은 인자를 내는지를 한 fixture(`fixtures/tool-resolution/cases.json`)로 Go 시험(서비스의 `agentArgv`)과 runner 시험이 함께 확인한다. 한쪽만 바꾸면 CI가 실패한다.
- **패키지 관리자.** 의존성을 받는 npm·pnpm·yarn·uv·python은 분석기가 아니지만 같은 `--tool NAME=PATH`로 넘긴다(`--tools-json`에서는 탐색 결과에서 온다). 서비스 기본은 의존성 받기가 켜져 있고 이 도구들을 탐색으로 찾는다. 이것들을 주지 않은 batch는 `deps.javascript`·`deps.python`이 `package_manager_not_configured`로 끝나 tsc·type-aware ESLint·mypy·pyright가 제3자 패키지 없이 실행되므로 서비스 기본과 다른 조건이다.
- `--keep-analyzer-artifacts`는 변형마다 보고서가 참조하는 분석기 관찰 envelope, 스냅샷·결과 manifest, 의존성 기록, 원시 도구 stream을 batch의 `analyzers/<변형 key>/`에 복사한다. 분석기 실패를 도구 출력에서 진단하고 경로 종류별 처리 범위를 셀 때 쓴다. 모델 텍스트는 없지만 대상 저장소의 경로와 도구 메시지가 있으므로 batch와 같이 저장소 밖에 둔다. 남겼는지는 manifest의 `analyzers.artifacts_kept`다.
- corpus source root에는 기본으로 저장소 코드 실행 허가(`--repo-code-source-root`)를 준다(build script를 실행하는 분석기가 있다).
  - 서비스는 관리자가 아닌 사용자의 run에 build script를 기본으로 제공하지 않으므로(`repository_code_not_offered`), 허가를 줄 때 평가용 계정은 관리자로 만든다.
  - `--no-repo-code-grant`로 둘 다 끄고, 그 선택은 manifest에 남는다.
- Java 분석기 플래그는 실행 스크립트가 아닌 jar를 가리킨다(`--tool pmd=…/lib/pmd-cli-<버전>.jar`, `--tool spotbugs=…/lib/spotbugs.jar`).
- `codeye start`로 띄운 서비스는 기본으로 의존성을 받지만 runner의 agent는 받지 않는다.
  - 같은 조건을 재려면 `--agent-flag dependency-fetch`를 준다(네트워크가 필요하고, 받은 의존성 버전은 실행 시점에 따라 달라질 수 있다).
  - 이 플래그가 없으면 Cargo 분석기와 형식 검사는 `dependency_unavailable`로 끝날 수 있다.
- 실패한 run도 자료로 기록한다. 보고서를 조회하지 못하면 `report_error`에 HTTP 상태와 오류 코드를 남긴다.
- `review` 조건은 사례를 하나씩 실행한다. 사례 전후의 장부를 비교해 호출·차감·차단·거절을 그 사례에 귀속하기 위해서다. `tools` 조건은 `--agents × --max-workers`개까지 동시에 실행한다. batch 전체 제한시간은 `--timeout`(기본 6시간)이다.
- `--dry-run`은 `--test-upstream` relay를 쓰는 batch다. 결과에 표시가 붙고 평가로 세지 않는다. `--plant-leak CASE:VARIANT`는 dry run 자기 시험용으로 그 입력 상단 주석에 라벨 문구를 심는다.

### run manifest

batch 디렉터리의 `manifest.json`에 다음을 남긴다. 비밀값과 relay token은 넣지 않고, 경로는 `~` 기준 상대 경로로 적는다.

- 팩 id·version·status, `prompts/review` 트리 digest, 보고서 `review_calls`에서 관측한 역할별 `pack_sha256`
- corpus digest, 모델 id와 OpenCode 버전, checkout commit과 수정 여부, OS·Python
- 분석기 실행 파일의 SHA-256, 보고서에서 관측한 분석기별 도구 버전, 저장소 코드 허가, toolchain 경로, `--tools-json`을 썼으면 그 파일과 쓴 도구(`analyzers.discovery`), 분석기 산출물을 남겼는지
- 장부의 시작·끝 상태와 batch 차감, 예약·여유, 계획 추정, 정답 목록 SHA-256·항목 수·허용 텍스트
- holdout 표지, 표본 선택(seed·층별 수), 반복 수, 시작·끝 시각, 중단 사유
- review 조건이면 실행 묶음의 고정 설정과 스위치(`arm`), 끝난 뒤 실행 묶음의 지출(`spend`, [비교 실행](#비교-실행))

### 정답 차단

모델 요청에 정답 문구가 들어가면 relay가 보내지 않고 장부에 남긴다.

**목록 만들기.** `corpus.py forbidden [--allow-text PATH ...] --output FILE`는 corpus의 누설 검사 규칙을 그대로 쓴다.

- 후보: 사례마다 라벨 문장(trigger, expected_impact, reviewer_notes, 반례 note, 의심 위치 note, 검사 요약)의 5-gram과 `distinctive_tokens`.
- 제외 1: 모든 사례의 모든 변형(README 포함·미포함) 입력 어디에든 나오는 후보. 다른 사례의 입력에 정상적으로 나오는 표현을 막지 않기 위해서다.
- 제외 2: `--allow-text`로 준 텍스트에 나오는 후보. 모델에 정당하게 가는 텍스트를 막지 않기 위해서다. 허용 텍스트의 이름(팩 기준 상대 경로)·SHA-256은 목록과 manifest에 남는다. 자동으로 추가하지 않는다.
- 제외된 후보는 ID로 남는다. `dropped.in_inputs`는 ID 목록, `dropped.in_allowed_text`는 ID·문구·제외한 허용 텍스트 이름이다. 지침 팩이 라벨 표현을 담고 있으면 여기서 보인다. 팩을 바꾸면 이 목록을 다시 확인한다.
- 일반 금지어(`BANNED_WORDS`·`BANNED_STEMS`)는 내보내지 않는다. 지침과 모델 출력에 흔한 단어라 정상 요청을 막기 때문이다.
- 대조 방식(`codeye-words-v1`): 한 단어 토큰은 단어 전체와 camelCase·snake_case 조각, 여러 단어는 `[a-z0-9]+` 단어열, 그 밖은 소문자 부분 문자열. relay와 corpus.py가 같은 규칙을 쓴다.

**허용 텍스트 만들기.** 모델에 가는 텍스트 중 입력이 아닌 것은 지침 팩(`prompts/`), 도구 진단, envelope(OpenCode 시스템 프롬프트와 Go 코드의 역할 계약) 세 가지다. envelope는 저장소 파일이 아니므로 dry run 요청에서 모은다.

1. `run --condition tools`로 도구 진단을 모은다.
2. `quality_eval.py capture-list --output FILE`로 감시용 목록을 만든다. relay는 `--test-upstream`일 때만 이 목록으로 시작하고, runner도 dry run이 아니면 거부한다.
3. 가짜 upstream(`--dump DIR`)과 감시용 목록으로 review dry run을 돌린다. 모든 역할의 요청이 막히지 않고 dump에 남는다.
4. `quality_eval.py allow-text --tools-batch B --request-dump DIR --output FILE`가 도구 메시지·규칙 ID와 envelope(system 메시지와 `<review-input>`을 뺀 user 텍스트)를 모은다. review input은 가져오지 않는다.
5. `corpus.py forbidden --allow-text prompts/review --allow-text FILE`로 목록을 만든다.

제품 코드·지침·분석기 구성이 바뀌면 envelope와 도구 진단도 바뀐다. 유료 batch 직전에 같은 checkout으로 목록을 다시 만든다.

**relay 동작.**

- `--forbidden-phrases FILE`이 없거나 비었거나 형식이 틀리면 시작하지 않는다(종료 코드 2).
- 시작할 때 목록 SHA-256·항목 수·corpus digest를 장부에 `forbidden` 기록으로 남긴다.
- JSON 요청을 해석한 뒤 전달할 메시지 텍스트를 하나씩 대조한다. 전달하지 않는 키(`tools` 등)는 대조하지 않는다.
- 일치하면 예약하지 않고 상위로 보내지 않는다. 장부에 `blocked`(일치 항목 ID 최대 16개, 수, 바이트, 메시지 수, 역할 표지)를 남기고 HTTP 403 `blocked_answer_leak`를 돌려준다. 차감은 0이고 라벨 문구 자체는 장부에 쓰지 않는다.
- 역할 표지는 프롬프트의 `Role: <역할>` 줄이다. 예약 기록에도 같은 표지가 붙어 역할별 요청 크기를 볼 수 있다.
- `--allow-model-echo`(선택, 기본 꺼짐): 이 relay 프로세스가 상위에서 받아 돌려준 답에 나온 항목 ID는 이후 요청에서 막지 않는다. 클라이언트가 보낸 assistant 메시지는 근거로 쓰지 않는다. ID는 메모리에만 두므로 재시작하면 다시 엄격해진다. 예외가 아닌 항목이 하나라도 있으면 요청 전체를 막는다. 예외 요청의 `reserve`에 `echo_matches`(최대 16개)·`echo_match_count`가 남는다. 목록 없이 이 옵션만 주면 시작하지 않는다.
- 예산·요청 수·정지로 거절하면 `refused`(사유 코드, 차감 0)를 남긴다.

**runner 처리.**

- review batch 시작 전에 relay 프로세스(ready file의 pid)가 이 목록을 현재 corpus digest로 읽었는지 장부에서 확인한다. 아니면 시작하지 않는다.
- 사례 실행 중 `blocked`가 생기면 그 사례를 `invalid: blocked_answer_leak`으로 빼고, 일치 항목·역할과 원인 분류(`model_echo`: 모든 항목이 그 사례의 모델 출력에도 있음, `input_or_instruction`: 그 밖)를 남긴다.
- `--allow-model-echo` relay에서는 예외 ID가 같은 사례의 모델 출력(수락된 단계 기록)에 있는지 다시 확인한다. 다른 사례에서 나온 표현이거나 ID 목록이 잘렸으면 `invalid: answer_echo_unverified`다.
- manifest의 `forbidden.allow_model_echo`와 `score`의 `answer_blocking.mode`(`strict`·`model_echo_allowed`)가 방식을 남긴다. 방식이 다른 batch를 비교하면 표 아래에 표시한다(빼는 변형이 다르다).

**잘못 막을 수 있는 경로.** 차단은 보수적이다. 정답이 아닌데 막히면 그 사례는 무효가 되고 표본이 준다. 앞 역할의 호출은 이미 차감된 뒤다.

- 역할 계약 문구(Go 코드의 envelope)가 사례의 고유 토큰과 같을 수 있다. envelope를 허용 텍스트에 넣어 푼다.
- 도구 진단 메시지가 고유 토큰과 같을 수 있다. tools batch의 도구 메시지를 허용 텍스트에 넣어 푼다.
- 지침 팩 문장이 라벨 표현을 담으면 그 항목은 목록에서 빠진다. 정답 누설은 아니지만 지침이 그 결함 종류를 직접 언급한다는 뜻이다.
- 모델 자신의 문장: investigate 후보의 제목·설명이 verify 입력에 그대로 들어간다. 엄격 방식에서는 결함을 맞힌 사례일수록 verify가 막혀 무효가 되므로, 남은 사례의 recall이 낮은 쪽으로 치우친다. 그래서 예외 방식을 선택 옵션으로 두었다. 기본값은 엄격 방식이다. 어느 방식을 쓸지는 유료 batch를 실행하는 사람이 정하고 결과에 함께 적는다.

### holdout 등록부

- `--results-root`(모든 batch 위의 고정 디렉터리)의 `holdout-registry.jsonl`에 (팩 id, 팩 트리 digest, corpus digest, 조건, 처음 실행 시각, batch, dry run 여부)를 한 번씩 덧붙인다. 지우거나 고치지 않는다.
- 같은 팩 id·같은 corpus에 다른 digest의 실제(dry run이 아닌) 실행이 먼저 있으면 이번 batch에 `holdout_seen_by_prior_revision`과 이전 digest를 표시한다. 실행은 막지 않는다.
- dry run 기록은 "본 것"으로 세지 않는다. 가짜 upstream의 출력에는 정답 정보가 없다.
- `score`는 batch 중 하나라도 표시되었거나 dry run이면 비교를 `independent: false`로 낸다. 결과 문서는 모든 batch에 표시가 없을 때만 독립 비교라고 쓸 수 있다.
- `tools` 조건은 팩 id `analyzers`, digest는 go와 분석기 실행 파일 SHA-256의 정규 JSON digest다.
- 표시는 같은 결과 루트 안에서만 동작한다. 다른 `--results-root`의 batch는 보이지 않으므로 모든 batch를 한 결과 루트에 둔다.

### 표본과 예산

**층별 표본.** `--sample N --seed S`는 언어 × kind × `detection`(`static_likely`/`semantic_only`) 층으로 나눈다.

- 층마다 N × 층 크기 ÷ 전체의 내림을 배정하고, N이 층 수 이상이면 층마다 최소 1개를 둔다. 나머지는 나머지가 큰 층부터 채운다.
- 층 안에서는 `random.Random(seed)`로 섞어 뽑는다. 같은 seed는 같은 표본이다.
- 선택 기록(seed, 층별 가능·선택 수)은 `plan.json`과 manifest에 남는다.
- `--cases`, `--languages`, `--kinds`, `--variants`로 범위를 좁힌다. 정상 사례에는 before 변형만 있다.

**계획.** `plan`과 `run`은 batch의 호출 수와 장부 차감을 추정한다.

- 기대값: 이력에 같은 변형이 있으면 그 변형의 역할별 호출 수, 없으면 이력의 변형당 평균(이력이 없으면 상수표) × 호출당 비용.
- 상한: 팩의 모든 역할이 변형마다 한 번 호출된다고 본다. 이력에 그 변형의 호출 수가 더 많으면 그 수다.
  - 도구 진단 분류는 분류 호출마다 그 slot의 검증 호출 하나를 더한다.
  - 문서 계약 후속 검토와 전체 조사의 [단서 후속 조사](REVIEW.md#단서-후속-조사)는 각각 2회를 더한다. 요청과 복구·재시도 한 번이다.
  - 형식 복구 10%를 더하고 호출당 비용에 여유 계수 1.5(`--margin`)를 곱한다.
- [비교 후보 스위치](REVIEW.md#조사-분리와-보충-후보)를 켜면 상한에 켠 스위치마다 2회를 더하고 기대값에 교환마다 1회를 더한다.
  - 이력으로 추정할 때는 그 이력의 batch가 돌리지 않은 교환만 더한다. 같은 설정으로 돈 dry run 캡처와 같은 스위치의 batch는 이미 담는다.
  - 스위치를 모두 끄면 모든 수가 같다.
  - 평가 runner는 팔이 바꿀 수 있는 설정(`ARM_SWITCHES`)에 네 스위치 이름을 두고, 회귀 파일럿은 같은 이름의 환경변수(`SETTING_VARIABLES`)를 받는다.
- 이력의 그 변형 호출 수가 역할 수보다 많으면 모듈 단위 slice가 계획된 변형이다.
  - slice는 남은 호출이 있는 동안 승인되므로 형식 복구가 많으면 attempt 상한까지 쓸 수 있다.
  - 같은 표본의 capture dry run(`--history`로 준 dry run batch)이 그 변형의 호출을 기록했으면, 상한은 그 dry run의 역할별 호출 수에 형식 복구 10%를 더하고, 실제 답이 가짜 답과 달리 계획할 수 있는 호출(triage 호출마다 verify 하나, 계약 후속 검토와 실행 전체의 단서 후속 조사 각 두 요청)을 더해 역할별 호출당 비용 × 여유 계수를 곱한 값이다.
    - capture는 이 실행과 같은 에이전트 설정(`agent_budget`)으로 돌린 것이어야 하고, 다르면 `--history`가 거절된다.
    - 같은 변형의 행이 dry run과 다른 batch에 모두 있으면 dry run의 행을 쓴다.
  - 이 값이 `--review-max-calls`(기본 99, 에이전트에 그대로 넘긴다)회를 넘으면, 또는 dry run 기록이 없고 실제 batch 이력만 있으면, 상한은 `ceiling` 규칙, 곧 그 호출 상한 × investigate·verify·contract·leads(slot의 단서 후속 조사) 중 비싼 호출당 비용 × 여유 계수다.
  - 이력이 없는 변형은 slice 여부를 알 수 없으므로 같은 표본의 capture dry run을 먼저 돌려 이력으로 준다([검토](REVIEW.md#모듈-단위-검토-분할)).
  - `plan` 출력의 `upper_rules`가 변형마다 어느 규칙(`captured_plan`·`ceiling`·`per_role`)이 상한을 정했는지 센다.
- 사전 거절(`budget_gate`)은 그대로다: 상한이 장부의 남은 금액(예비금 제외)이나 남은 요청 수를 넘으면 시작하지 않는다.
  - 예비금을 뺀 남은 금액은 이 실행의 요청 하나가 relay에서 잡는 가장 큰 예약도 덮어야 한다. 그 예약은 `2 × (입력 × 입력 단가 + 출력 × 출력 단가) + 고정액`이다. 입력은 요청 예산과 relay 입력 한도 중 작은 값, 출력은 역할 출력 상한 중 가장 큰 값을 relay 출력 한도 안에서 쓴다.
    - 추정은 effort별 출력 가정으로 값을 매기지만 relay는 호출 전에 출력 상한 전체로 예약하므로, 추정 안의 계획도 첫 큰 호출에서 거절될 수 있기 때문이다.
  - 거절 문구가 그 예약액을 밝힌다.
  - 실행 중 예비금 확인도 같은 추정을 쓴다.
- 시험 장부(`--test-upstream` relay, 장부 upstream `test-loopback`, capture를 포함한 dry run)에서는 금액 상한을 비교하지 않는다.
  - 모든 요청이 가짜 upstream이 알린 사용량으로 정산되므로 추정 금액은 그 장부의 지출이 아니고, 이력 없는 capture의 상한(예: 출력 상한 32,000)이 시험 relay의 기본 예산 9.99 USD를 넘어도 실제 차감은 그보다 훨씬 작다.
  - relay는 요청마다 예약하고 요청을 모두 세므로 가장 큰 한 요청의 예약과 요청 수는 실제 장부처럼 확인하고, 실행 중 예비금 확인도 그 둘만 본다.
  - 가짜 upstream이 큰 사용량을 알려 장부가 차면 relay의 거절이 그 사례를 `budget_refused`로 남긴다.
- 이 규칙을 둔 이유: slot 수와 slot별 역할은 manifest와 범위에서 정해지고 모델 답과 무관하다([검토](REVIEW.md#모듈-단위-검토-분할)). 그래서 dry run의 호출 수가 계획된 호출 수다.
  - 호출 상한만으로 잡은 상한(99회 × 가장 비싼 호출 × 1.5)은 실제로 계획된 호출보다 몇 배 커서 현실적인 장부를 거절했다.
  - 실모델 답에 따라 달라지는 호출은 형식 복구 비율과 여유 계수로만 덮으므로 이 상한은 보장이 아니다. 형식 복구·재시도, 후보 수에 따른 검증, 단서 후속 조사의 실제 실행이 그런 호출이다.
  - 지출의 보장은 relay 장부의 상한이다.
- `plan`·`run`의 `--review-request-bytes`와 `--review-output-tokens`는 `codeye agent`의 같은 이름 옵션으로 모든 에이전트에 넘어가는 [요청 예산](REVIEW.md#요청-크기)이다. 범위는 40000~1048576과 1536~65536이다. review 조건에만 쓴다.
  - 주지 않으면 아무것도 넘기지 않아 제품 기본값이 적용되고, manifest와 등록부에는 `agent_budget` 항목이 생기지 않는다.
  - 주면 manifest의 `agent_budget`과 holdout 등록부 항목에 적히고, 등록부는 예산이 다른 실행을 다른 구성으로 등록한다.
  - 비용 추정은 이력의 입력 크기와 출력 토큰 가정을 그 예산으로 낮출 뿐이다. 예산이 작을 때 늘어나는 slice 호출 수는 `--history`의 이력에서만 오므로 같은 예산의 dry run을 이력으로 준다.
- 추론 effort(`--effort`)와 호출 제한시간: relay 장부의 effort는 effort를 이름 대지 않은 요청의 기본값이다.
  - 장부에 effort가 있고(`low` 아닌 값이면) `plan`·`run`은 그 effort를 기본으로 쓴다.
  - `plan`은 `--ledger`가 없을 때만 `--effort`를 받고, 장부가 있으면 같은 값이어야 한다.
  - 역할별 effort는 `plan`·`run`의 `--model-effort LEVEL`과 `--model-roles JSON`(`codeye agent`의 같은 이름 옵션, [역할별 모델 설정](REVIEW.md#역할별-모델-설정))으로 준다.
  - `--model-roles`는 역할마다 `effort`·`output_tokens`(1,536~65,536, `--review-output-tokens`와 같은 범위)·`timeout_seconds`만 받는다(relay는 모델 하나를 내므로 역할 모델은 받지 않는다).
  - 검사와 예약은 에이전트가 실제로 쓰는 값으로 한다(`role_limits`, Go의 `Config.RoleLimits`와 같은 규칙): Claude relay에서 effort가 `xhigh`·`max`이고 `output_tokens`가 없는 역할은 64,000(출력 토큰 예산이 더 크면 그 값)이고, 32,000을 넘는 상한의 역할은 제한시간이 600초 × 상한 ÷ 32,000과 `--model-timeout` 중 긴 값이다.
  - `run`은 시작 전에 relay ready 파일(`max_output_tokens`·`max_input_bytes`·`upstream_deadline_s`를 싣는다)과 설정을 맞춰 본다.
    - relay 모델이 받지 않는 effort(gpt-* relay는 `low`·`medium`·`high`만), relay의 `--max-output-tokens`를 넘는 출력 상한, relay의 `--upstream-deadline`과 다른 역할 제한시간이 있으면 시작하지 않는다.
    - 역할마다 제한시간이 다르면 거절 문구가 모두를 덮는 `--model-timeout`과 `--upstream-deadline` 값을 알린다.
  - `plan`도 `--model`이나 `--ledger`의 모델이 받지 않는 effort를 거절한다.
  - 주면 `agent_budget`에 들어가 manifest와 등록부 항목에 남고, 등록부는 설정이 다른 실행을 다른 구성으로 등록한다.
  - 추정은 역할마다 그 역할의 effort와 출력 상한으로 호출당 비용을 센다(`role_efforts`).
    - 추론은 출력으로 청구되므로 상수표나 이력의 입력 크기에서 오는 호출당 비용은 effort별 출력 토큰 가정(`quality_eval.py`의 `EFFORT_OUTPUT_TOKENS`: `low` 600, `medium` 1500, `high` 4000, `xhigh` 8000, `max` 12000, 그 역할의 출력 상한(`role_limits`)을 넘지 않는다)으로 센다.
    - `low`의 수치(600)는 effort를 정하지 않을 때의 기본 출력 가정과 같다.
    - `low` 아닌 가정은 측정값이 아니고, 이력의 usage는 그 batch를 돌린 effort로 잰 대로 쓰므로 낮은 effort의 이력은 높은 effort 실행을 작게 센다.
    - 이를 `plan` 출력의 `effort_note`가 알린다.
  - manifest는 `model.effort`와 `model.timeout_seconds`를 남긴다.
  - `run --model-timeout SECONDS`(1~1800)는 `codeye agent --model-timeout <SECONDS>s`로 모든 에이전트에 넘어가고 review 조건에만 쓴다.
    - 주지 않으면 제품 기본인 600초다. 출력 상한이 32,000을 넘는 역할은 위 규칙대로 더 길다. Claude relay의 `xhigh`·`max` 기본 64,000이면 1,200초다.
  - holdout 등록부의 구성 키에는 relay의 기본 effort와 `--model-timeout`이 들어 있지 않다(`--model-effort`·`--model-roles`는 `agent_budget`으로 들어 있다).
- `--history DIR`은 manifest의 지침 id로 같은 지침의 batch만 쓴다. 쓸 수 있는 행이 없으면 상수표로 돌아가지 않고 오류로 끝난다.
- 호출당 비용의 출처 우선순위:
  1. 실제 batch 이력이면 역할별 usage 평균 × relay 단가.
  2. dry run 이력이면 역할별 최대 요청 바이트 ÷ 3(바이트당 토큰) × 입력 단가 + 출력 600 토큰 × 출력 단가.
  3. 상수표(`quality_eval.py`의 `CONSTANTS`, OpenAI 단가로 잰 호출당 차감이고 다른 단가에서는 같은 토큰 수에 그 단가를 곱한다).
  - 단가는 `--ledger` 장부 header의 단가([장부와 차감](#장부와-차감))이고, 장부 없는 `plan`은 `--model codeye-gateway/<model>`의 단가, 둘 다 없으면 OpenAI 단가(입력 5, 출력 10 microUSD/token)다.
  - `run`과 실행 중 예비금 확인은 항상 장부의 단가를 쓰고, relay 모델이 장부와 다른 단가면 시작하지 않는다.
  - 상수표는 단일 파일 Go 입력에서 나온 값이라 다파일·다언어 사례에서는 작을 수 있다.
- 바이트당 3토큰과 여유 계수 1.5는 실측에 맞춘 값이 아닌 보수적 근사다. 실제 batch의 usage를 이력으로 주면 그 값을 쓴다.
- **직접 읽는 호출.** `plan`·`run`의 `--model-explore`와 `--model-explore-budget JSON`(`codeye agent`의 같은 이름 옵션), `--model-roles`의 역할별 `explore`(조사·검증만)가 [모델 직접 읽기](REVIEW.md#모델-직접-읽기)를 켠다.
  - 주면 `agent_budget`에 들어가 manifest와 등록부가 구성으로 구분하고, 주지 않으면 인자와 manifest에 아무것도 더하지 않고 추정도 직접 읽지 않는 호출로 센다.
  - 직접 읽는 호출은 Claude relay의 [Messages 앞단](#messages-앞단)으로만 간다. 그래서 `plan`은 Claude `--model`이나 장부가 있어야 한다.
  - `run`은 두 조건을 채워야 시작한다. relay ready 파일이 `tool_round_trips: "messages"`를 밝혀야 한다. relay를 `--messages-front`로 시작하면 그렇다. relay의 `--max-input-bytes`는 요청 예산 + OpenCode 메시지 몫 16 KiB + 원문 예산 + 앞단 여유 256 KiB 이상이어야 한다. 이 합은 제품이 선언하는 컨텍스트와 같고, 기본 설정이면 638,976이다.
  - gpt-* 모델이면 시작하지 않는다.
  - 추정은 직접 읽는 역할의 호출을 대화 전체로 센다.
  - 기호는 다음과 같다.
    - N = min(96, `tool_calls` + `grace` + 2)회. 기록되는 도구 호출 `tool_calls + grace + 1`마다 한 회차, 첫 회차, 취소가 도구 결과와 엇갈리는 한 회차다.
    - F = 첫 요청 토큰. 이력의 그 역할 최대 요청 바이트 ÷ 3이고, 없으면 상수표 3,872다.
    - S = 원문 예산 ÷ 3.
    - O = 역할의 회차당 출력 가정(`EFFORT_OUTPUT_TOKENS`).
    - T = 회차마다 도구 호출·결과 틀이 더하는 512토큰. 가정이다.
  - **상한**은 보장이 아닌 사전 거절 기준이고 캐시 적중을 가정하지 않는다: 여유 계수 × [Σ(k=1..N) 입력ₖ × 5분 캐시 쓰기 단가 + N × O × 출력 단가].
    - 입력₁ = F, k ≥ 2이면 입력ₖ = F + S + (k − 1)(O + T)다. 첫 회차의 병렬 도구 호출로 원문 예산 전체가 다음 회차부터 실릴 수 있고, thinking을 포함한 앞 회차의 출력이 입력으로 돌아오기 때문이다.
    - 상한 요청 수는 호출마다 N이다.
  - **기대값**은 추정이며 보장이 아니다: F × 쓰기 + (E − 1)(F × 읽기 + D × 쓰기) + D × 읽기 × (E − 1)(E − 2) ÷ 2 + E × O × 출력.
    - E는 이력의 그 역할 대화당 평균 회차이고, 없으면 `tool_calls` ÷ 2 + 1이다. capture의 회차는 가짜 upstream 계획의 수다.
    - 회차마다 앞 회차의 prompt를 캐시에서 읽고 D = S ÷ `tool_calls` + O + T만 새로 쓴다고 가정한다.
  - `plan` 출력의 `exploration`이 역할별 회차 상한·기대·근거, 첫 요청 토큰, 호출당 상한·기대 microUSD, 쓴 단가, 필요한 relay `--max-input-bytes`(`max_input_bytes`)와 이 가정을 싣고, `upper`·`expected`에 `requests`가 더해지며 `admission`이 입장 기준을 싣는다. 가장 큰 예약은 relay 입력 한도까지 찬 앞단 회차(메시지 191개, 출력 상한, 앞 회차들이 출력 상한씩 쓴 출력이 입력으로 돌아온 몫)의 예약이다.
  - **입장 규칙**([A86](DECISIONS.md)의 직접 읽는 변형 입장 기준이 사전 거절을 대신한다).
    - 직접 읽는 실행은 예비금을 뺀 남은 금액에 두 값이 모두 들면 시작한다. 가장 큰 한 회차의 예약과, 기대값 × 3(`ADMISSION_FACTOR`)이다.
    - 요청 수는 계획한 호출 × 기대 회차를 남은 요청 수와 비교하고, 모자라면 필요한 `--max-requests` 값을 밝혀 거절한다(앞단 장부는 5,000까지).
    - 기대값은 같은 설정의 실제 batch 행이 있으면 그 역할의 대화당 차감 평균(`expected_basis: history`), 없으면 위 공식(capture가 있으면 그 회차)이다.
    - 상한은 사전 거절에 쓰지 않고 "최악 가정(보증 아님)"으로 보이기만 한다.
    - `plan`의 `summary`가 "예상(추정)", "최악 가정(보증 아님)", 입장 기준을 한 줄로 보이고 보증은 relay의 hard cap뿐이라고 적는다.
    - 사례마다의 예비금 확인도 같은 입장 기준이다.
    - 직접 읽지 않는 실행은 상한으로 사전 거절한다.
  - **Messages 앞단의 직접 읽지 않는 호출.** 앞단을 밝힌 relay에서는 모든 호출이 앞단으로 간다.
    - 추정은 입력을 relay가 예약하는 5분 캐시 쓰기 단가로, 출력을 출력 단가로 매긴다. `--ledger`의 header 단가가 아니다.
    - effort를 이름 대지 않은 호출은 공급자 기본 effort로 센다: Sonnet 5.5 `high`, Opus 5.5 `medium`. 장부의 `--effort`는 이 경로에 쓰이지 않는다.
    - `plan`은 앞단 장부나 직접 읽기에서 이를 따르고, 그 밖에는 `--messages-front`로 고른다. 이때 `--effort`는 거절한다.
  - 예(추정, `test_the_worked_example_of_one_exploring_call`): `claude-sonnet-5-5`, 기본 예산, 이력 없음(F = 3,872), 직접 읽는 조사 호출 하나. 기본 예산은 도구 호출 24, 원문 96 KiB, 유예 2다.
    - effort를 정하지 않으면 요청에 effort가 없고 공급자 기본 `high`(O = 4,000)다. N = 28, E = 13회다. 예상(추정)은 749,436 microUSD, 약 $0.75다. 입장 기준 × 3은 약 $2.25다. 최악 가정(보증 아님)은 11,800,080 microUSD, 약 $11.80다.
    - `xhigh`(O = 8,000)이면 예상 약 $1.42, × 3 약 $4.25, 최악 가정 약 $19.15다.
    - 기본 설정(relay `--max-input-bytes` 638,976, 출력 상한 16,384)의 가장 큰 한 회차 예약은 앞 27회차의 출력이 돌아온 몫까지 넣어 약 $5.75이므로, 입장에는 남은 금액이 적어도 그만큼 있어야 한다.
    - 실제 지출의 보증은 relay의 hard cap뿐이다.
    - 원문 예산을 줄이거나(`--model-explore-budget`) 같은 설정의 capture·실제 이력을 주면 기대값이 바뀐다(상한 회차는 바뀌지 않는다).
- 프로젝트 규모 집합은 범위가 커서 대부분의 변형이 모듈 slice를 계획한다. 이력이 없는 변형의 상한은 slice가 있다고 보고 `--review-max-calls` 회로 잡는다. 상수표의 기대값은 단일 파일 입력에서 나온 값이라 이 집합에서는 크게 작다. 같은 분할의 dry run(가짜 upstream)을 먼저 돌려 `--history`로 주고, 그 추정은 dry run을 실행한 제품의 입력 크기를 반영한다는 점을 결과와 함께 적는다. 입력 구성이 바뀐 제품에는 그 제품으로 dry run을 다시 한다.

**거절.**

- 시작 전: runner는 relay `--report`를 읽고 다음이면 batch를 시작하지 않는다. 사유는 `plan.json`과 manifest에 남는다.
  - 상한 차감이 `remaining_microusd − 예약`을 넘는다. 예약은 `--reserve-usd`(기본 $1.00)다. 직접 읽는 실행은 상한 대신 입장 기준을 쓴다.
  - 상한 호출 수가 `max_requests − requests − 5`(`--request-reserve`)를 넘는다. 직접 읽는 실행은 계획한 호출 × 기대 회차를 쓴다. 요청 수가 모자라면 필요한 `--max-requests` 값을 사유에 적는다.
- relay의 예약·상한이 실제 보장이다. 계획은 batch가 중간에 끊겨 앞 호출 비용만 쓰는 일을 줄이는 사전 거절이다.
- 중간 정지: 사례마다 시작 전에 남은 금액·요청 수가 다음에 보낼 그 변형의 상한(capture 계획으로 정한 상한이면 변형마다 다르다. 직접 읽는 변형은 입장 기준)에 미달하면 `budget_reserve_reached`로 멈춘다.
  - 실행 중 장부에 `refused`가 생기면 그 사례를 `invalid: budget_refused`로 두고 `relay_refused_budget`으로 멈춘다.
    - 그 사례가 쓴 금액은 실행 묶음의 `spend.wasted_microusd`에 보인다.
  - 모델이 요청을 거부한 사례(장부 `settle`의 `refusal`, 예약 전액)는 `invalid: model_refusal`로 빼고 `spend.model_refusals`가 센다.
  - relay가 모델이 받지 않는 effort를 `invalid_reasoning_effort`로 거절한 사례(장부의 `rejected` 기록)는 검토가 실행되지 않았으므로 `invalid: effort_refused`로 결과에서 뺀다.
  - 실행하지 않은 변형은 `not_run:<사유>` 행으로 남는다.
  - 직접 읽기를 켠 실행(`--model-explore`나 `--model-roles`의 `explore`)에서 직접 읽는 역할의 요청이 플랫폼 도구를 선언하지 않은 채 relay에 닿으면 에이전트가 도구를 주지 않은 것이므로, 그 batch는 직접 읽는 실행 묶음이 아니다.
    - 끝난 첫 변형에서 이를 알아보고 그 변형을 `invalid: exploration_not_offered`(행의 `exploration_not_offered`에 역할별 요청 수와 도구 없는 요청 수)로 두며 `exploration_not_offered`로 멈춘다.
    - 나머지는 `not_run:exploration_not_offered`이고 `run`은 이유를 출력하며 종료 코드 1로 끝난다.
    - capture dry run도 같고, 그렇게 멈춘 batch는 `--history`로 받지 않는다.
    - 도구를 선언했고 모델이 부르지 않은 호출(첫 회차에서 끝난 대화)은 유효하다.
  - 요청마다 보는 규칙의 근거: OpenCode 1.19.6은 직접 읽는 호출의 모든 회차에 도구를 선언한다.
    - 가짜 upstream의 `endless` 계획으로 도구 예산 24와 유예 2를 다 쓰고 플랫폼이 호출을 끝낸 조사 호출 두 개는 27회차 모두 도구를 선언했다. 장부에서 도구 없는 요청은 문서 역할 하나뿐이었다.
  - 직접 읽기를 시작하지 못해 relay에 닿지 못한 호출은 장부로는 보이지 않으므로 보고서의 작업 사유로 본다.
  - 직접 읽는 역할의 검토 작업(전체, slot, 분류 검증)이 `exploration_unavailable`이나 `model_settings_invalid`로 끝난 변형은 `invalid: exploration_not_started`로 두고 `exploration_not_started`로 멈춘다. `exploration_unavailable`은 도구 서버를 열지 못한 것이다.
    - 행의 `exploration_not_started`에 작업과 사유가 남는다.
    - 나머지는 `not_run`이고 `run`은 종료 코드 1로 끝난다. 그 batch는 이력으로 받지 않는다.
  - 직접 읽기를 켠 batch의 행은 도구를 받은 직접 읽는 역할 호출 수(`exploring_calls_offered`, 도구를 선언한 앞단 대화 수)를 싣는다.
  - 조사할 것이 없어 그런 호출이 없던 변형은 유효하지만 0으로 세고, manifest `spend`와 `score`의 지출(`exploring_calls_offered`, `variants_without_exploring_call`, 표의 "exploring calls with tools / valid variants without one")이 실행 묶음 전체로 보인다. 그래서 한 번도 직접 읽지 않은 실행 묶음을 직접 읽는 실행 묶음으로 잘못 읽지 않는다.

### 비교 실행

한 커밋에서 설정 하나만 바꿔 재는 비교(예: 지금 동작, 역할별 effort, effort와 직접 읽기)는 batch마다 한 실행 묶음(arm)이다.

- **등록된 스위치.** 실행 묶음끼리 다를 수 있는 것은 `--model-effort`, `--model-explore`, `--model-explore-budget`, 비교 후보 스위치 넷(`--model-investigation-split`, `--model-investigation-perspectives`, `--model-repository-map`, `--model-review-supplements`)과 `--model-roles`의 역할별 `effort`·`explore`뿐이다.
  - 비교 후보 스위치는 manifest `agent_budget`과 `arm.switches`에 켠 것만 `true`로 남고, 에이전트에 같은 이름의 인자로 간다.
  - 조사 분리와 관점 교환은 전체 조사에 교환을 하나씩 더하므로, capture 이력이 없는 변형의 계획은 켠 것마다 상한에 investigate 호출 2회, 기대값에 1회를 더한다(capture가 있으면 그 호출 수를 쓰고 상한에 2회씩 더한다).
  - 지도와 지침 보충은 호출 수를 바꾸지 않고 요청 바이트만 늘린다.
  - 기준과 후보를 재는 짝 비교는 기준 묶음에 스위치를 주지 않고, 후보 묶음에 넷을 모두 준다(`run --comparison NAME --model-investigation-split --model-investigation-perspectives --model-repository-map --model-review-supplements`).
  - 나머지는 같아야 한다.
    - 모델, 지침 팩 digest와 빌드 커밋, corpus digest와 변형 목록, dry run 여부
    - `--review-max-calls`, `--model-timeout`, 기본 effort(앞단에서는 공급자 기본)
    - 요청 예산·출력 상한과 역할별 `output_tokens`·`timeout_seconds`
    - relay의 출력·입력 한도와 기한, relay 앞단(`relay_front`)·relay 스크립트 digest·종류별 단가 digest·upstream 종류. upstream 종류는 가짜 `test-loopback`인지 실제인지다.
    - 분석기 설정, 저장소 코드 허가, toolchain 경로, 정답 목록과 `allow_model_echo`
    - 앞단을 밝힌 relay에서는 모든 호출이 앞단을 지나므로 직접 읽는 묶음과 읽지 않는 묶음이 같은 경로를 쓴다.
    - 다르면 차이가 스위치의 효과로 읽히기 때문이다.
  - review batch의 manifest `arm`이 `fixed`와 `switches`로 이를 남긴다.
  - Claude relay에서 `xhigh`·`max` effort 스위치는 `output_tokens`를 정하지 않은 역할의 출력 상한과 제한시간을 함께 올린다([역할별 모델 설정](REVIEW.md#역할별-모델-설정)). 출력 상한은 64,000이고 출력 토큰 예산이 더 크면 그 값이다. 제한시간은 그에 맞춰 64,000이면 1,200초다.
    - 두 묶음의 `agent_budget.review_output_tokens`가 같아도 실효 상한이 다른 것은 effort 스위치의 일부이고 고정 항목의 차이가 아니다.
    - 그래서 manifest `arm.role_limits`가 역할마다 실제로 보내는 상한(`output_tokens`)과 제한시간(`timeout_seconds`)을 스위치와 고정 항목에서 계산해 남긴다. 이 값은 대조하지 않는다.
    - `plan` 출력의 `role_limits`와 `score` 표의 "role output cap / timeout (from the switches)" 줄이 같은 값을 보인다. `plan`은 `--model-timeout`을 받지 않으므로 제한시간은 600초 기준이다.
    - 이 필드가 없는 이전 manifest는 표에 `-`로 보인다.
- **선언과 거절.** 비교는 첫 실행 묶음을 `run --comparison NAME`으로 시작할 때 선언되고 `RESULTS/comparisons/NAME.json`에 묶음 이름이 쌓인다.
  - 같은 `--comparison`의 뒤 묶음은 앞의 모든 묶음과, `run --arm-of BATCH`(반복 가능)는 그 batch와 `fixed`를 대조해 다르면 첫 유료 호출 전에 시작하지 않고 다른 항목을 밝힌다.
  - manifest `comparison`이 비교 이름, 검사 여부, 대조한 묶음을 남긴다.
  - `score`는 review batch 둘 이상을 받으면 모두 같은 비교의 검사한 묶음이어야 하고(`--arms` 없이도), 요청이 두 relay 경로로 나뉜 묶음(`spend.requests_by_api`)을 거절한다.
  - 비교 이름이 없는 review batch들(지침 팩·빌드 비교, 비교 선언 이전의 묶음)은 `--arms`를 주지 않으면 비교 선언 검사 없이 채점된다.
  - `--arms`는 `fixed`를 다시 확인한다.
  - capture(`run --dry-run`)는 `dry_run`과 upstream 종류가 유료 묶음과 달라 같은 비교에 들 수 없다.
    - capture에는 `--comparison`을 주지 않거나 따로 이름을 준다.
  - 세 실행 묶음은 요청이 한 relay 경로만 지나도록 하나의 relay(`--messages-front`, 직접 읽는 묶음이 필요한 `--max-input-bytes`)와 하나의 장부로 돌린다.
- **실행 묶음의 지출.** run이 끝나면 manifest `spend`와 `score`의 `cost_time.spend`가 행의 장부 요약과 기록에서 다음을 센다.
  - 기록에서 센 제품 검토 호출, 장부 요청, 앞단 대화·회차
  - 호출 기록의 직접 읽은 호출·회차·도구 호출
  - 장부 `usage`에서 계산한 토큰 종류별 합: `input`·`cache_write`·`cache_read`·`output`
  - 차감, 사용량 없이 예약 전액이 남은 요청 수
  - effort별 요청 수(`requests_by_effort`). effort를 이름 대지 않은 chat completions 요청은 장부 기본값으로, 앞단에서 effort를 보내지 않은 요청은 공급자 기본값인 `absent`로 센다.
  - 경로별 요청 수(`requests_by_api`), 상한에 잘려 뺀 변형의 지출(`wasted_microusd`), 모델 거부 수(`model_refusals`), 사유별 제외 변형 수(`excluded`)
  - 제품 호출 기록의 usage는 캐시 토큰을 넣지 않으므로 종류별 토큰의 원천은 장부다.
- **capture.** 직접 읽는 실행 묶음의 capture dry run은 가짜 upstream을 `--tools explore`로 시작해야 도구 호출이 생긴다. 이 계획은 목록, 읽기, 검색 뒤 답한다.
  - 행의 `ledger.requests[]`에 요청마다 `api`가, 앞단 회차마다 `conversation`·`turn`·`tools`가 남는다. `exploring_calls`에는 호출마다 회차와 도구 호출 수가 남는다.
  - 이력(`history_profile`)은 도구를 선언한 대화 하나를 호출 하나로 세고 첫 회차의 크기를 요청 크기로 쓴다. 도구 없는 앞단 호출은 보통 호출이다.
  - 실제 batch 이력은 대화당 차감 평균(`charged_mean`)도 남겨 기대값에 쓴다.
  - 가짜의 회차·도구 호출 수는 계획 일부일 뿐이며 상한에는 쓰지 않는다.
- 앞단이 규칙 밖이거나 귀속할 수 없는 회차를 거절한 행(`rejected`의 effort 아닌 코드)은 `invalid: relay_rejected`로 결과에서 뺀다. 그 직접 읽는 호출은 relay 때문에 실패했다.

### 채점

**자동 위치 대조(pre-fill).** 보고서의 finding(도구 진단, 모델 후보, 모든 validation 상태)마다 위치와 code 근거 위치를 라벨 위치와 비교한다.

- before 변형은 `positive_locations`, after 변형은 before 줄 범위를 diff로 옮긴 위치(`after_mapped`), 정상 사례는 `suspect_locations`와 비교한다.
- 같은 경로이고 줄 범위가 ±2줄(`--line-slack`) 안에서 겹치면 `lines`, 아니고 심볼 이름이 같거나 제목에 있으면 `symbol`이다.
- 위치가 맞는다는 것은 판정이 아니다. 원인·조건이 맞는지는 사람이 정한다. 위치 기반 비율은 `auto_*` 구조 지표로 따로 보고한다.

**판정 양식.** `run`이 끝나면 batch에 `judgments-template.json`을 만든다. 무효 행은 들어가지 않는다.

- 항목마다 라벨 요약(trigger, expected_impact, 대조 위치, 계약)과 finding 목록이 있다.
- finding마다 자동 대조 결과, 비어 있는 `verdict`, 비어 있는 `matches_label`, `duplicate_of`, `notes`를 둔다. `verdict`는 위 사람의 판정 여섯 가지이고, `matches_label`은 라벨의 원인·조건과 같은 결함인가다.

- 양식에는 라벨 문장이 들어 있으므로 평가자 쪽에만 둔다.
- 판정 파일을 여러 개 주면 합친다. 같은 finding에 판정이 다르면 그 finding은 미판정으로 세고 충돌 목록에 남긴다. 한쪽을 임의로 고르지 않는다. 조정은 조정한 파일 하나를 다시 주는 방식이다.
- 판정 파일이 없으면 recall·FP·precision은 대부분 미판정으로 남는다. 판정자 간 일치도는 판정이 둘 이상일 때 충돌 목록으로만 보인다.

### 블라인드 판정

판정 양식은 라벨과 변형 이름을 보여 주므로 판정이 정답에 끌려갈 수 있다. `quality_eval.py blind BATCH --seed S --output DIR`(프로젝트 규모 집합이면 `--corpus project-defects --split S`)는 같은 finding을 판정자가 변형과 라벨을 모르는 상태로 보게 만든다.

| 파일 | 내용 | 누가 본다 |
|---|---|---|
| `packet.json` | 무효가 아닌 변형마다 불투명 ID(`U001`)의 단위와 그 finding(`F0001`). finding마다 제목·범주·심각도·검증 상태·생산자(모델/도구)·발생 조건·영향·주장·위치·인용 발췌, 비어 있는 `verdict`·`matches_label`·`duplicate_of`·`notes`. 순서는 seed로 섞는다. 사례 ID·변형 이름·키·run·snapshot·fingerprint ID와 라벨이 없다. 같은 사례의 두 변형은 같은 `reference_id`를 가진다 | 판정자 |
| `references.json` | `reference_id`마다 라벨 결함의 발생 조건·영향·파일(줄 범위 없음) | 판정자. 첫 판정을 마친 뒤에만 연다 |
| `answer-key.json` | 단위·finding ID를 batch 행 키·finding ID로 되돌리는 표, 참조 ID와 사례 | 평가자 |

- 판정은 두 번에 나눈다. 1차에는 `references.json`을 열지 않고 finding의 조건·영향·위치·발췌만으로 `verdict`(위 여섯 가지 판정)와 `duplicate_of`(같은 단위의 finding ID)를 정한다. 2차에 `references.json`을 열어 finding이 참조 결함의 원인·조건을 말하는지 `matches_label`을 정한다. 어느 단위가 결함판이고 어느 단위가 수정판인지는 묶음에 없다.
- `quality_eval.py blind-merge --packet 판정한-packet.json --key answer-key.json --output J.json`이 기존 판정 형식(`codeye-quality-judgments`, `blind: true`)을 만든다. 모르는 판정 값, 묶음에 없는 단위·finding, 다른 단위를 가리키는 `duplicate_of`는 거부한다. `score --judgments J.json`은 다른 판정 파일과 같이 읽는다.

### 반복 실행 분산

`--repeat N`(`--repeat-cases`로 사례 한정)은 같은 변형을 서로 다른 프로젝트로 N번 실행한다. `score`의 `variance`는 반복마다 자동 위치 대조 결과(최빈값 비율), actionable 수의 일치 비율과 값, finding fingerprint Jaccard 평균, `ai_review` 상태 일치를 낸다. 판정이 있으면 recall 단위의 결과도 반복별로 비교한다. 반복 수가 작으면 일치도는 참고값이다.

### 보고서 읽기 평가

- 독자에게 중요한 위험 3개, 각 발생 조건, 근거 위치, 분석하지 못한 범위, 다음 조치를 찾게 한다. 답의 정확성, 추가 질문 수, 소요 시간을 잰다. 차트 수나 문장 길이는 대리 지표가 아니다. 모호한 심각도, 중복, 수치 불일치, 과장된 단정은 결함으로 기록한다.
- `quality_eval.py reader BATCH --sample N --seed S --output DIR`는 무효가 아닌 첫 반복 보고서에서 kind·변형별로 고르게 N개를 뽑아 과제 `sheets/Snn.json`과 보고서 사본 `sheets/Snn-report.json`을 만든다. 파일 이름과 내용에 사례 ID·라벨이 없다.
- `answer-key.json`은 평가자용이다. before 변형은 라벨 조건·영향·위치와 참고 조치, 그 밖은 "라벨 결함 없음"과 반례 위치를 담는다. 분석하지 못한 범위는 보고서 구조(미지원·생략·실패 task, 제약 코드, `ai_review`, `llm_exposed_files`)에서 만든다.
- `reader-score --key K --answers A ...`는 결함 위치를 상위 3개 위험에서 찾은 비율, 반례 위치를 결함으로 지목한 비율, 공백 범위 재현율, 사람이 채점한 조건·조치 정답률(`graded`), 시간 중앙값, 추가 질문 평균을 낸다.
- 답이 없으면 결과는 `not_measured`다. 모델로 독자를 흉내 내지 않는다.

### 단위 시험

세 시험은 모델·키·네트워크 없이 돌고, CI의 문서 계약 단계가 `python -m unittest discover`로 실행한다.

- `scripts/test_model_budget_relay.py`: relay
- `scripts/test_relay_messages_front.py`: Messages 앞단
- `scripts/test_quality_eval.py`: runner·채점

- 실행: `python3 -m unittest discover -s scripts -p 'test_model_budget_relay.py' -v`, `python3 -m unittest discover -s scripts -p 'test_relay_messages_front.py' -v`, `python3 -m unittest discover -s scripts -p 'test_quality_eval.py' -v`.
- dry run은 runner·relay·채점 경로가 동작한다는 근거일 뿐이고 가짜 upstream의 위치 대조·검토 수·차감에는 품질 의미가 없다.

## 유료 batch 절차

키는 relay를 시작하는 운영자의 셸에만 있다. runner는 relay를 시작하지 않고 키를 읽지 않는다. 아래는 저장소 루트에서 실행한다. `$R`은 영구 비공개 결과 루트이고, 모든 batch와 holdout 등록부가 같은 곳에 있어야 한다. `$LEDGER`는 예산 기간 동안 공유하는 relay 장부다. relay의 `--budget-usd`는 소유자가 승인한 예산에서 이 장부에 배정한 금액으로 명시해 주고(기본 9.99를 쓰지 않는다), 한 비교의 모든 묶음이 쓸 합계를 덮게 정한다. 한 장부의 hard limit(USD 200)는 오타를 막는 값이지 배정액이 아니다. 도구 경로는 노드에 맞게 바꾸고, tools와 review 조건에 같은 도구 플래그를 준다.

```bash
# 노드에 맞게 도구 경로를 정한다. 임시 PostgreSQL을 쓰므로 PostgreSQL 도구(initdb, pg_ctl, psql)가 PATH에 있어야 한다.
TOOLS=(--go "$GO" --tool staticcheck="$STATICCHECK" --tool cargo="$CARGO" --tool clippy="$CLIPPY"
       --tool cppcheck="$CPPCHECK" --tool clang-tidy="$CLANG_TIDY"
       --tool ruff="$RUFF" --tool mypy="$MYPY" --tool bandit="$BANDIT" --tool pyright="$PYRIGHT_JS"
       --agent-flag python-both-type-checkers
       --tool lizard="$LIZARD" --tool jscpd="$JSCPD_JS" --tool gitleaks="$GITLEAKS"
       --tool node="$NODE" --tool eslint="$ESLINT_JS" --tool tsc="$TSC_JS")
# 또는 서비스와 같은 설정: 탐색 결과를 한 번 만들고 모든 batch에 같은 파일을 준다(패키지 관리자 포함).
#   codeye tools --json > "$R/tools.json"
#   TOOLS=(--tools-json "$R/tools.json" --agent-flag dependency-fetch)
MODEL=gpt-6.2-sol            # 또는 claude-opus-5-5, claude-sonnet-5-5(장부는 모델마다 따로)
REVIEW=(--opencode "$OPENCODE" --model "codeye-gateway/$MODEL")
SEL=(--sample N --seed S)   # 표본. 5단계 plan으로 예산 안인지 확인한다

# 1. tools(모델 없음): 전체와 비교용 표본
python3 scripts/quality_eval.py run --condition tools --results-root "$R" --batch tools-all "${TOOLS[@]}" --max-workers 3
python3 scripts/quality_eval.py run --condition tools --results-root "$R" --batch tools-sel "${SEL[@]}" "${TOOLS[@]}"

# 2. envelope 수집 dry run(가짜 upstream, 시험 장부, 키 없음). 이 batch가 계획 이력도 된다.
python3 scripts/quality_eval.py capture-list --output "$R/capture-list.json"
mkdir -p "$R/cap"
NOKEY=(env -u OPENAI_API_KEY -u ANTHROPIC_API_KEY -u CLAUDE_API_KEY)
"${NOKEY[@]}" python3 scripts/fake_model_upstream.py --ready-file "$R/cap/fake.json" --dump "$R/cap/dump" &
FAKE_PID=$!
until [ -s "$R/cap/fake.json" ]; do sleep 0.2; done
PORT=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["port"])' "$R/cap/fake.json")
"${NOKEY[@]}" python3 scripts/model_budget_relay.py --ready-file "$R/cap/relay.json" \
  --ledger "$R/cap/ledger.jsonl" --model "$MODEL" --forbidden-phrases "$R/capture-list.json" \
  --test-upstream "http://127.0.0.1:$PORT" &
CAP_RELAY_PID=$!
until [ -s "$R/cap/relay.json" ]; do sleep 0.2; done
python3 scripts/quality_eval.py run --condition review --dry-run --results-root "$R" \
  --batch capture "${SEL[@]}" --relay-file "$R/cap/relay.json" --ledger "$R/cap/ledger.jsonl" \
  --forbidden-phrases "$R/capture-list.json" "${TOOLS[@]}" "${REVIEW[@]}"
kill $CAP_RELAY_PID $FAKE_PID

# 3. 정답 목록. 출력의 dropped.in_allowed_text에서 허용 텍스트가 뺀 라벨 표현을 확인한다.
python3 scripts/quality_eval.py allow-text --tools-batch "$R/tools-all" --request-dump "$R/cap/dump" --output "$R/allow.txt"
python3 -I fixtures/quality-holdout/corpus.py forbidden --allow-text prompts/review \
  --allow-text "$R/allow.txt" --output "$R/forbidden.json"

# 4. 실제 relay(운영자 셸, 키는 이 프로세스만 읽는다). --allow-model-echo는 선택이다.
READY="$R/relay-$(date +%s).json"
python3 scripts/model_budget_relay.py --ready-file "$READY" --ledger "$LEDGER" \
  --model "$MODEL" --forbidden-phrases "$R/forbidden.json" [--allow-model-echo] &
until [ -s "$READY" ]; do sleep 0.2; done
RELAY=(--relay-file "$READY" --ledger "$LEDGER" --forbidden-phrases "$R/forbidden.json")

# 5. 계획과 장부 확인(거절이면 종료 코드 1, 출력의 refusal에 사유)
python3 scripts/quality_eval.py plan "${SEL[@]}" --history "$R/capture" --ledger "$LEDGER"

# 6. 유료 batch
python3 scripts/quality_eval.py run --condition review --results-root "$R" --batch paid \
  "${SEL[@]}" --history "$R/capture" "${RELAY[@]}" "${TOOLS[@]}" "${REVIEW[@]}"

# 7. 판정과 채점: 각 batch의 judgments-template.json을 채운 뒤
python3 scripts/quality_eval.py score "$R/tools-sel" "$R/paid" \
  --judgments J1.json [--judgments J2.json] --output "$R/score.json"
python3 scripts/quality_eval.py reader "$R/paid" --sample 6 --seed S --output "$R/reading"
```

- 2단계 capture는 유료 batch와 같은 `SEL`로 돌린다. 시험 장부의 요청 상한(기본 200건) 안에 들어가야 한다. 넘으면 언어마다 새 시험 relay를 쓴다.
- 지침 개정 전후를 비교할 때:
  - 개정 전 checkout(baseline)과 개정 뒤 checkout(candidate)에서 같은 표본으로 2단계 capture와 5~6단계를 각각 한다. batch는 `--batch capture-baseline`, `--batch paid-baseline`처럼 이름으로 구분한다.
  - 7단계 `score`에 두 batch를 나란히 준다.
  - 상한 호출이 큰 쪽을 먼저 실행하고, 끝난 뒤의 장부로 다른 쪽을 다시 계획한다. 거절이면 다른 쪽을 실행하지 않는다.
  - 시작 전 남은 요청이 적으면 `남은 요청 − 먼저 실행한 쪽 기대 호출 − 5 ≥ 다른 쪽 상한 호출`이 되는 표본을 고른다.
- 유료 batch 전에 가짜 upstream 확인을 두 번 한다. 일반 capture와, `--shape-errors`(예: 0.5)로 형식 오류를 섞은 capture다. 둘 다 모든 사례의 AI 검토가 `performed`이고 필수 검토 task를 잃지 않아야 한다. 일반 가짜 응답은 형식이 항상 맞아 형식 오류 경로를 지나지 않는다.
- 독립 코드 검토가 후보 커밋에 대해 진행 중이면 유료 실행은 그 수정을 기다린다. 검토가 워커를 바꾸면 앞서 받은 가짜 upstream 실행은 쓰지 않고, 수정이 끝난 최종 커밋에서 두 가지 확인을 다시 한다. 최종 커밋이 사전 실행을 한 커밋과 같은 요청을 보낸다는 것도 `regression_pilot.py --compare-dumps`의 요청 다중집합 비교로 확인한다([회귀 집합 실행](#회귀-집합-실행)). 이전 커밋의 사전 실행으로 유료 실행의 요청을 보증하지 않는다.
- `plan`의 호출 수는 가짜 upstream capture(이력)에서 온다. 가짜 응답은 실모델과 달라 slice 조사·검증 호출 수가 유료 실행과 다를 수 있다. 진단 분류처럼 응답에 따라 갈리는 호출도 그렇다. 기대 차감은 그 이력에서 나온 추정이므로 실제 호출 수와 차감은 실행 뒤 장부로 기록한다.
- 기본 동작과 역할별 effort를 같은 커밋에서 비교할 때: 같은 장부(기본 `--effort low`)의 relay를 `--max-output-tokens`를 역할별 `output_tokens`의 최댓값 이상으로, `--upstream-deadline`을 모든 역할의 실효 제한시간과 같게 시작한다.
  - 역할의 `timeout_seconds`를 올리면 두 batch 모두 `--model-timeout`을 같은 값으로 주고 다른 역할도 그 값이 되게 한다(제한시간은 요청 본문을 바꾸지 않는다).
    - 규칙과 이유는 [역할별 모델 설정](REVIEW.md#역할별-모델-설정)의 제한시간 항목에 있다.
  - 기준 batch는 `--model-effort`·`--model-roles` 없이, 비교 batch는 그 옵션을 주고 같은 표본으로 돌린다.
  - 두 batch의 capture dry run도 각각 같은 옵션으로 돌려 이력으로 준다.
  - 등록부와 manifest의 `agent_budget`이 두 구성을 가르고, 행의 `ledger.requests[].effort`(relay가 받은 요청마다)와 행·보고서의 `review_calls[].effort`(제품 호출마다, effort를 보낸 호출에만 있다)가 보낸 effort를 보인다.
- 모델 직접 읽기는 Claude relay의 [Messages 앞단](#messages-앞단)을 거쳐 장부 안에서 잰다(gpt-* relay에서는 설정 오류다).
  - 세 실행 묶음(지금 동작, 역할별 effort, effort와 직접 읽기)을 비교할 때는 새 장부로 하나의 Claude relay를 다음 옵션으로 시작한다.
    - `--messages-front`
    - 직접 읽는 묶음이 필요한 `--max-input-bytes`. 기본 설정이면 638,976이다. `plan` 출력의 `exploration.max_input_bytes`가 값을 보이고, `run`은 그보다 작은 relay를 시작 전에 거절한다.
    - 회차까지 덮는 `--max-requests`. 5,000까지다. `plan`의 `admission.requests`가 값을 보이고, 모자라면 거절 사유가 값을 알린다.
    - 묶음마다 capture dry run을 같은 옵션으로 돌린다(capture relay도 `--messages-front`, 직접 읽는 묶음의 가짜 upstream은 `--tools explore`).
    - 모든 `run`에 같은 `--comparison NAME`을 주고 채점은 `score`로 한다([비교 실행](#비교-실행)).
  - 직접 읽는 묶음의 상한은 회차마다 캐시 없이 잡으므로 크고, 입장은 기대값 × 3으로 한다([표본과 예산](#표본과-예산)의 예).
  - 실행 뒤 manifest `spend`가 회차·도구 호출·종류별 토큰을 보인다.
- **이름 붙인 사례만.** capture와 유료 실행 모두 `--cases ID,ID`와 `--variants before`로 운영자가 고른 사례만 돌릴 수 있다.
  - 명령은 `plan --cases A,B …`, capture의 `run --dry-run --cases A,B …`, 유료의 `run --cases A,B --history CAPTURE …`다.
  - 이 경로는 고른 사례만 작업 사본으로 만들고 고른 사례의 행·키만 출력한다.
  - 정답 목록(`corpus.py forbidden`)은 분할 전체의 정답을 담는다. relay가 모든 정답 문구를 막아야 하기 때문이다. 목록은 relay만 읽으며 출력하지 않는다. `capture-list`도 분할 전체로 만든다.
- 지침 팩 판이 다르면 직접 읽기를 끈 실행이라도 서로 다른 팩 리비전의 실행으로 센다(pack digest와 판이 다르다). 끈 실행의 요청 바이트는 같지만([A85](DECISIONS.md)의 끄면 요청이 그대로라는 성질), 다른 판의 결과를 기준선으로 합치지 않고 같은 판의 기준 batch를 다시 만든다.
- 높은 effort로 한 사례를 돌릴 때(OpenAI는 `high`까지, Claude는 `xhigh`·`max`도 된다): 새 장부로 relay를 `--effort high --max-output-tokens 32768 --upstream-deadline 1200`으로 시작하고, `plan`은 `--ledger`로 같은 effort를 읽게 하며, `run`에 `--review-output-tokens 32768 --model-timeout 1200`을 준다.
  - relay의 `--max-output-tokens`는 에이전트의 `--review-output-tokens` 이상으로 준다.
  - 비스트리밍 호출이 20분을 넘으면 예약 전액이 차감되므로 첫 호출은 canary로 지연을 본다.
  - Claude의 `xhigh`·`max`는 모델 문서가 `max_tokens`를 64,000 이상으로 권한다.
    - 실제 API(`claude-sonnet-5-5`)에서 `xhigh` `investigate` 호출 7개 중 6개가 32,000 출력에서 잘렸다. 출력은 거의 모두 생각이었다.
    - 제품은 그 effort의 Claude 호출에 `output_tokens`가 없으면 64,000을 선언해 실제로 보낸다([역할별 모델 설정](REVIEW.md#역할별-모델-설정)).
    - 그런 batch는 relay를 `--max-output-tokens 65536`(64,000 이상)과 `--upstream-deadline 1200`으로, `run`은 `--model-timeout 1200`으로 시작해 모든 역할의 제한시간을 1,200초로 맞춘다.
- 이어서 유료 canary를 한두 사례로 먼저 돌려 통과 조건을 확인한 뒤 batch를 시작한다. 통과 조건은 실행 전에 적는다(예: AI 검토 `performed`, 필수 검토 task 실패 0, 장부의 거절 0, 사례당 비용이 계획 안). 실모델 출력에서만 나타나는 거부는 가짜로 만들 수 없고, 이를 batch 중간에서 발견하면 앞 사례의 비용이 무효가 된다. canary에서 결함이 나와 제품을 고쳤으면 고치기 전 제품의 결과는 비교에서 빼고 무효 실행으로 기록한다.
- 예산이 중간에 끊길 수 있으면 가장 큰 사례를 마지막에 둔다. 정지로 잃는 쪽이 가장 큰 사례가 되어 비교할 사례 수를 가장 많이 남긴다. 기준과 후보는 둘 다 실행한 같은 사례로만 비교한다.
- 기준 빌드와 후보 빌드 사이에 분석기가 바뀌었으면(버전, 새 분석 작업, 입력 해석) 블라인드 묶음에서 도구 진단을 뺀다. 도구 진단의 차이를 모델 입력 변경의 효과로 읽지 않는다. 위치 겹침 같은 구조 지표는 따로 보고하되 그 한계를 적는다.
- 봉인한 분할을 쓰는 유료 batch는 첫 유료 호출 전에 설계(사례, 두 빌드, 모델, 호출 상한, 분석기 플래그), 판정 기준, 덧붙임을 해시한 읽기 전용 파일에 적어 둔다. 기준을 결과를 본 뒤에 바꾸지 않고, 비용 때문에 고친 덧붙임은 유료 결과가 없을 때 비용 없는 계획 수치만 근거로 하며 그 사실을 적는다.
- 계획의 기대 차감이 장부를 넘으면 기준·후보의 짝을 기대 차감이 작은 순서로 정한다. 순서를 바꾸거나 싼 사례로 건너뛰지 않는다. 첫 호출 전에 두 가지를 적는다.
  - 짝 시작 규칙: 남은 장부의 하한
  - 예산 차단의 뜻: 차단된 짝은 두 빌드 모두 무효로 짝 비교에서 뺀다. 제품의 관문 실패는 그 빌드의 "찾지 못함"으로 센다.
- 오래된 기준 빌드는 현재의 답 형식을 거절할 수 있다. 그 빌드의 비용 없는 수집에는 그 빌드에 맞는 가짜 upstream이 따로 필요하다.
- 결과 수치와 판단은 [평가 결과](EVALUATION-RESULTS.md)에 쓰고 batch 디렉터리는 저장소 밖에 둔다.
- 프로젝트 규모 집합: 모든 `plan`·`run`·`score`·`capture-list`·`blind`에 `--corpus project-defects --split dev --cache "$CACHE"`(새로 봉인한 holdout이 있으면 `--split holdout`)를 더하고, 3단계 정답 목록은 `python3 -I fixtures/project-defects/corpus.py forbidden --split dev --cache "$CACHE" --allow-text prompts/review --allow-text "$R/allow.txt" --output "$R/forbidden.json"`로 만든다.
  - `$CACHE`는 영구 비공개 경로에 둔다.
  - 첫 `verify --cache "$CACHE"`가 캐시를 채운다.
  - 기준 커밋의 제품을 잴 때는 그 커밋의 checkout을 따로 만들어 2단계 capture와 6단계 `run`에 `--build-root BASE`를 주고, runner·corpus는 지금 checkout을 쓴다.
  - 7단계 판정은 `blind`로 만든 묶음을 판정한 뒤 `blind-merge`로 판정 파일을 만든다.

검토 모델을 비교할 때는 같은 고정 입력을 `gpt-6.1-terra`와 `gpt-6-luna`로 번갈아 실행하고 두 relay가 장부 하나를 공유한다. Claude 장부는 모델 하나에 묶이므로 Claude 모델끼리나 OpenAI 모델과 비교할 때는 모델마다 장부를 따로 쓰고, 두 장부의 합이 승인된 예산 안에 들게 상한을 나눈다. 파일럿의 모델 ID는 ready 파일에서 읽는다.

## 예산 relay와 장부

[`scripts/model_budget_relay.py`](../scripts/model_budget_relay.py)는 사람이 승인한 실모델 평가에서 유료 모델 호출 상한을 강제하는 QA 전용 보조 도구다.

- 제품 런타임·CI 의존성이 아니다.
- 고정 upstream은 두 개이고 `--model`이 고른다.
  - `gpt-*` 모델은 OpenAI Responses API, `claude-*` 모델은 Anthropic Messages API다.
  - 아래 보장은 두 upstream에 모두 적용된다.
- 표준 라이브러리만 쓴다.
  - 공급자 SDK(`anthropic` 패키지 등)를 설치하지 않는 것은 의존성 없는 QA 도구를 유지하고, 프로젝트가 금지하는 조용한 외부 다운로드를 만들지 않으며, SDK의 자동 재시도가 유료 호출을 늘리지 못하게 하려는 것이다([결정 A79](DECISIONS.md)).
- 모델 연결 방식(허용된 OpenCode 우선, 자동 fallback 금지)을 바꾸지 않는다.
- 제품 쪽 relay 파일 사용은 [AI 코드 검토](REVIEW.md)에 있다.
- 이 저장소의 시험은 과금 호출을 하지 않는다.

### 키 취급

- 상위 API 키는 운영자 셸에만 둔다. OpenAI 모델은 `OPENAI_API_KEY`, Claude 모델은 `ANTHROPIC_API_KEY`(없으면 `CLAUDE_API_KEY`)다. relay만 읽고, 시작 시 환경에서 제거한다(Claude relay는 두 변수를 모두 지운다). 파일·로그·응답·장부·ready file에 쓰지 않는다. 키가 없거나 형식이 틀리면 값을 보이지 않고 종료한다.
- 키를 출력하지 않는다. `echo`, `env`, `set -x`, 명령줄 인자, 결과 디렉터리, 프롬프트, 커밋 어디에도 키 값을 두지 않는다. 키가 있는지만 확인할 때도 값을 보이지 않는 방법을 쓴다.
- runner, 가짜 upstream, `--test-upstream` relay는 키를 읽지 않는다. `--test-upstream` relay는 세 키 변수를 모두 환경에서 지운다. dry run 프로세스는 `env -u OPENAI_API_KEY -u ANTHROPIC_API_KEY -u CLAUDE_API_KEY`로 띄운다. 시험은 실제 키와 프록시 변수를 자식 환경에서 제거한다.
- OpenCode에는 ready file의 임시 로컬 token만 간다. 상위 오류 메시지(키 일부를 포함할 수 있음)는 버린다.

### 시작

```bash
python3 scripts/model_budget_relay.py \
  --ready-file "$DIR/ready-$(date +%s).json" \
  --ledger "$LEDGER" \
  --model gpt-6.2-sol            # 또는 claude-opus-5-5. --budget-usd 기본 9.99, 소유자 승인 범위에서 최대 200
```

| 옵션 | 기본 | 제한 |
|---|---|---|
| `--model` | — | OpenAI: `gpt-6.2-sol`, `gpt-6.1-sol`, `gpt-6.1-terra`, `gpt-6-luna`. Anthropic: `claude-opus-5-5`, `claude-sonnet-5-5` |
| `--budget-usd` | 9.99 | 0 초과 200 이하, 소수 6자리까지. 기존 장부의 상한을 낮출 수만 있다 |
| `--max-requests` | 200 | 1~1000(`--messages-front` 장부는 1~5000: 회차마다 요청 하나). 장부 전체 요청 수 상한이며 낮출 수만 있다 |
| `--messages-front` | 꺼짐 | Claude 모델만(gpt-* 모델이면 종료 코드 2). [Messages 앞단](#messages-앞단)을 열고 ready 파일에 밝혀 제품이 모든 검토 호출을 그리로 보내게 한다. 이 플래그로 만든 장부에만 붙고(header `messages_front`, 종류별 단가 `token_rates_nanousd`), 앞단 장부와 chat completions 장부는 섞지 않는다 |
| `--max-input-bytes` | 278528 | 1~1,064,960. 요청당 메시지 텍스트 UTF-8 바이트 합. 기본은 제품의 기본 요청 예산(256 KiB)에 OpenCode가 덧붙이는 메시지 몫 16 KiB를 더한 값이고, 상한은 제품 요청 예산의 최대(1 MiB)에 같은 몫을 더한 값이다 |
| `--max-output-tokens` | 16384 | 1~65536(제품 `--review-output-tokens`의 최대 `MaxOutputTokens`와 같다). 요청당 출력 토큰 상한이며 예약에 전부 들어간다. 출력에는 추론 토큰이 들어가므로 effort를 올리면 함께 올린다. 클라이언트가 더 작은 값을 보내면 그 값을 쓴다 |
| `--effort` | `low` | effort를 이름 대지 않은 요청에 relay가 보내는 추론 effort. OpenAI 모델은 `low`·`medium`·`high`, Claude 모델은 `low`·`medium`·`high`·`xhigh`·`max`다. 그 밖의 값은 시작 전에 종료 코드 2다. 장부 header에 기본값으로 남고 다른 기본값의 장부에는 붙지 않는다(effort 필드가 없는 장부는 `low`). 클라이언트가 `reasoning_effort`를 보내면(제품의 역할별 effort) 두 경로 모두 그 값이 우선한다. Messages 앞단에는 쓰이지 않는다(요청을 그대로 보내므로 effort가 없는 요청은 공급자 기본값이다) |
| `--upstream-deadline` | 600 | 0 초과 1800 이하(초). 상위 호출 하나의 전체 제한시간이며 대기열의 대기 한도(이 값 + 60초)와 종료 때의 정산 대기가 이 값을 따른다. 에이전트의 `--model-timeout`을 이 값 이상으로 준다 |
| `--port` | 0(임시) | 항상 127.0.0.1에만 bind |
| `--forbidden-phrases` | 없음 | 정답 목록. 주면 일치 요청을 막는다. 파일이 없거나 형식이 틀리면 종료 코드 2. 감시용 목록은 `--test-upstream`에서만 받는다 |
| `--allow-model-echo` | 꺼짐 | 위 정답 차단의 예외 방식. 목록 없이 주면 종료 코드 2 |
| `--test-upstream` | 없음 | dry run 전용. `http://127.0.0.1:PORT`만 받는다. 모델의 API 형식(OpenAI는 `/v1/responses`, Claude는 `/v1/messages`)으로 말하므로 dry run이 유료 실행과 같은 경로를 지난다. 키를 읽지 않고 환경에서 지운다. 장부 header에 `upstream: test-loopback`(Claude 모델이면 `model`도)을 남기고 실제 장부와 섞지 않는다 |

- 상한은 장부 하나에 걸린다(`HARD_CAP_MICROUSD = 200_000_000`, 모든 relay 프로세스 합계 최대 USD 200).
  - 이 값은 잘못 친 `--budget-usd`를 막는 안전장치이고 예산이 아니다.
  - 실제로 적용되는 상한은 운영자가 `--budget-usd`로 준 값이며 소유자가 승인한 예산 안에서 정하고 장부 header에 남는다([A90](DECISIONS.md)).
  - 한 비교의 모든 묶음이 장부 하나를 쓰므로(위 [비교 실행](#비교-실행)) 이 값은 그 합을 덮을 만큼 크다.
  - 더 큰 금액을 지정해 재시작해도 기존 장부의 상한과 잔액은 그대로 적용한다.
  - 장부를 잃거나 새 경로를 쓰면 별도 예산이 생기므로, 예산 보장은 같은 장부 파일을 유지하는 운영 절차에 의존한다.
  - 예산 기간마다 영구 경로의 장부 하나를 쓰고(`/tmp` 같은 휘발 경로 금지), 소유자 승인 없이 새 장부를 만들지 않는다.
- ready file은 반드시 새 경로여야 한다(이미 있으면 종료 코드 2).
  - 0600으로 원자적으로 만들고 내용은 `{"base_url":"http://127.0.0.1:PORT/v1","token":"...","model":"gpt-6.2-sol","pid":N,"max_output_tokens":N,"max_input_bytes":N,"upstream_deadline_s":S}`이다(뒤의 셋은 평가 runner가 설정을 맞춰 보는 한도이고 제품은 읽지 않는다).
  - 모든 relay가 `"script_sha256"`(relay 스크립트의 SHA-256)을 싣고, `--messages-front` relay는 `"tool_round_trips":"messages"`와 `"token_rates_sha256"`(종류별 단가표 digest)을 더 싣는다.
    - runner는 이 셋을 이 checkout의 값과 맞춰 보고 실행 묶음의 고정 설정에 넣는다.
  - 제품은 `tool_round_trips`를 읽어 모든 검토 호출을 [Messages 앞단](#messages-앞단)으로 보낸다.
  - effort는 싣지 않는다.
  - SIGTERM/SIGINT 정상 종료 시 삭제한다.
    - SIGKILL 뒤 남은 파일은 무효 token을 담으므로 지운 뒤 새 경로로 다시 시작한다.
- OpenCode는 OpenAI 호환 provider의 `baseURL`·`apiKey`에 ready file의 `base_url`·`token`을, 모델 ID에 `model`을 쓴다. CODEYE에서는 `--model codeye-gateway/<model> --model-relay-file READY`로 고른다.
- relay는 상위 요청을 하나씩 보낸다. relay를 쓰는 노드는 `--review-parallel`과 관계없이 검토 쌍을 하나씩 실행하므로, 유료 평가 실행은 직렬이다. 대기열에서 기다린 시간이 모델 제한시간을 쓰지 않게 하려는 것이다([호출 상한과 승인](REVIEW.md#호출-상한과-승인)). 같은 응답에서는 병렬도가 요청·호출 수·보고서를 바꾸지 않으므로, 직렬로 잰 평가 결과가 병렬 실행에도 적용된다(사용량 제한으로 실패한 호출은 예외다).
- 보고: `python3 scripts/model_budget_relay.py --ledger PATH --report`(키 불필요).
- 정지 해제: `python3 scripts/model_budget_relay.py --ledger PATH --clear-halt "검토 내용"`. 장부에 감사 기록을 더할 뿐 상한·청구액은 바꾸지 않는다. 원인을 확인한 사람만 실행한다. 원인을 고치지 않고 해제하면 실패 차감이 계속 쌓인다.
- 실행이 끝나면 정산 대기 0건을 확인한 뒤 relay를 종료한다. 공급자 청구서는 장부와 별개다.

### 로컬 경계

- 제공하는 경로는 셋이다. 나머지는 404이고, `--messages-front`가 아닌 relay의 `/v1/messages`는 `messages_front_not_served`다.
  - `POST /v1/chat/completions`
  - `GET /v1/models`: 로컬 응답이고 상위 호출이 없다.
  - `--messages-front` Claude relay의 `POST /v1/messages`([Messages 앞단](#messages-앞단)). 앞단은 Anthropic SDK의 인증 header(`x-api-key`)로도 relay token을 받는다.
- 매 실행 임의 bearer token, peer 127.0.0.1, `Host`가 `127.0.0.1:PORT` 또는 `localhost:PORT`여야 한다. `Origin`·CORS preflight 헤더가 있으면 403이고 CORS 헤더를 보내지 않는다.
- 본문은 `Content-Length` 필수(chunked 거부), 4 MiB 이하, 헤더 합 16 KiB 이하, 읽기 30초. 한 프로세스에서 상위 호출은 동시에 1개이고 나머지는 최대 660초 대기 후 거부한다(`relay_busy`).
- 클라이언트 오류는 재시도되지 않는 상태 코드(400/401/402/403/404/411/413/415/424)만 쓴다. 408/409/429/5xx를 내지 않아 SDK 자동 재시도가 유료 호출을 늘리지 못하게 한다. 예산·요청 수·정지는 402, 상위 실패는 424.
- 오류 본문에는 relay 코드, 상위 HTTP 상태, 형식이 안전한 상위 `error.code`/`error.type`만 담는다(Messages API는 `error.type`과 `error.details.error_code`). 상위 오류 메시지는 버린다. 상위의 429·5xx도 클라이언트에는 424다.

### 상위 요청

- OpenCode 쪽은 두 upstream 모두 `/v1/chat/completions`이고, relay→공급자 구간만 공급자의 API를 쓴다. 예외는 `--messages-front` Claude relay이고, 그 relay에서는 제품의 모든 검토 호출을 [Messages 앞단](#messages-앞단)이 받는다. 이 절의 나머지 규칙은 chat completions 경로의 것이다.
- 고정 대상은 OpenAI 모델이 `https://api.openai.com/v1/responses`(`Authorization: Bearer`), Claude 모델이 `https://api.anthropic.com/v1/messages`(`x-api-key`, `anthropic-version: 2023-06-01`)이고 `http.client`로 직접 연결한다. 프록시 환경변수·redirect·재시도를 쓰지 않는다. 대상을 바꾸는 환경변수는 없다. 유일한 예외는 dry run용 `--test-upstream`이고 loopback 주소만 받으며 실제 대상으로 돌아가는 fallback이 없다.
- OpenAI payload는 매번 새로 만든다. 응답은 하나이며 스트리밍하지 않는다.
  - `model`
  - `input`: 메시지를 순서대로 `{role, content: 문자열}`로 재구성한다. role은 `system|developer|user|assistant`다.
  - `max_output_tokens`: `--max-output-tokens` 이하이고 추론 토큰을 포함한다. 클라이언트 `max_tokens`/`max_completion_tokens`와의 최소값이다.
  - `reasoning: {effort}`: 클라이언트의 `reasoning_effort`, 없으면 `--effort`이고 기본은 `"low"`다.
  - `service_tier: "default"`, `store: false`
- 응답에서는 assistant `message` 항목의 `output_text`(없으면 `refusal`)만 읽는다. reasoning 등 다른 출력 항목은 클라이언트에 보내지 않는다. `completed`는 `finish_reason: stop`, `incomplete`는 `max_output_tokens`→`length`, `content_filter`→`content_filter`다. 추론이 상한을 모두 쓰면 빈 content와 `length`로 200을 돌려준다. `failed`·`cancelled` 등은 424이고 예약 전액을 차감한다.
- Messages payload도 매번 새로 만든다.
  - `model`
  - `max_tokens`: 위 출력 상한과 같은 규칙이고 thinking 토큰을 포함한다.
  - `system`: system·developer 메시지를 빈 줄로 이은 것이다.
  - `messages`: 나머지를 순서대로 싣는다. 같은 역할이 이어지면 빈 줄로 합쳐 user·assistant가 번갈아 온다. 공백뿐인 메시지는 뺀다. 전할 것이 없고, 빈 text 블록은 전액이 차감되는 400이 될 수 있기 때문이다.
  - `output_config: {effort}`
  - effort는 클라이언트의 `reasoning_effort`(`low`·`medium`·`high`·`xhigh`·`max`, 그 밖의 값은 400)이고 없으면 `--effort`(기본 `low`)다.
    - 기본 effort가 모델마다 달라(Opus 5.5 `medium`, Sonnet 5.5 `high`) 항상 보낸다.
    - 제품의 relay 프로필은 역할별 effort를 정했을 때만 `reasoning_effort`를 보내고, 정하지 않은 요청은 `--effort`다.
  - `thinking`은 보내지 않는다(이 모델들에서 adaptive이고 끌 수 없다).
  - `temperature`·`top_p`·`top_k`, 도구·`tool_choice`, `cache_control`, `fallbacks`, assistant prefill은 보내지 않는다.
    - 모델이 조용히 바뀌면 안 되므로 거부는 실패로 드러나야 한다.
  - user로 시작하지 않거나 assistant로 끝나는 대화는 예약 전에 400(`first_message_not_user`, `assistant_prefill_not_supported`)이다.
    - 상위에서 400을 받으면 예약 전액을 차감하기 때문이다.
- Messages 응답에서는 `text` 블록만 이어 붙이고 `thinking` 등 다른 블록은 버린다.
  - `stop_reason`이 `end_turn`이면 `stop`, `max_tokens`면 `length`다. thinking이 상한을 모두 쓰면 빈 content와 `length`로 200을 돌려준다.
  - `refusal`과 그 밖의 완료 사유는 실패(424, 예약 전액)다. 장부 `detail`에는 `stop_reason`과, 응답의 `stop_details` 가운데 `stop_details.category`만 남긴다. 실패이므로 거부가 세 번 이어지면 장부가 정지한다.
  - 응답 `model`이 요청 모델이나 그 이름에 `-`로 붙은 snapshot이 아니면 정지한다.
- content가 text part 배열이면 줄바꿈으로 합친다. 이미지·오디오·파일 part, `tool` role, `tool_calls`/`function_call`/`tool_call_id`가 있는 메시지는 400으로 거부한다. 메시지는 64개 이하(앞단은 191개).
- `tools`, `tool_choice`, `temperature`, cache·retention·tier 지정 등 그 밖의 최상위 키는 버리고 이름만 장부 `dropped_keys`에 남긴다.
  - 클라이언트의 `reasoning_effort`는 두 경로 모두 옮긴다.
    - 모델의 상위가 받지 않는 값(OpenAI 모델의 `xhigh`·`max`·`minimal` 등)은 예약 전에 400(`invalid_reasoning_effort`)이다.
    - 두 경로의 `reserve`에는 보낸 `effort`와 그 출처(`effort_source`: 클라이언트 값 `client`, relay의 `--effort` `default`)가 남고, `--report`에는 장부의 기본 `effort`와 요청별 effort 수(`requests_by_effort`)가 나온다.
    - runner의 행 장부 요약(`ledger.requests[]`)도 요청마다 `effort`를 싣는다.
    - 예약은 effort와 관계없이 그 요청의 출력 상한을 최악 단가로 잡으므로, effort가 섞여도 장부 상한은 그대로 걸린다.
  - 클라이언트가 `--max-output-tokens`보다 큰 출력 상한을 보내면 relay의 값으로 낮추고 그 요청의 `reserve`에 요청한 값을 `output_cap_requested`로 남긴다.
  - OpenCode가 도구 정의를 보내도 이 경로의 모델은 도구 없이 텍스트로만 답한다(도구 왕복은 [Messages 앞단](#messages-앞단)만 나른다).
- `stream: true` 요청은 한 번의 비스트리밍 결과로 `chat.completion.chunk` SSE(role → content → finish → `stream_options.include_usage`일 때 usage → `[DONE]`)를 만든다.
- 상위 전체 제한시간 `--upstream-deadline`(기본 600초, 최대 1800초, 연결·전송·헤더 대기·본문 읽기 합계. 기본은 제품의 기본 호출 제한시간이고 최대는 `--model-timeout`의 최대 30분이다), 응답 4 MiB.
- 클라이언트가 요청을 취소하거나 연결을 끊어도 이미 보낸 상위 호출과 그 차감은 멈추지 않는다. 대기열에서 기다리는 동안 연결을 끊은 요청은 예약도 전달도 하지 않는다. SIGTERM 시 진행 중 호출의 정산을 최대 610초 기다린 뒤 종료한다.

### 장부와 차감

- JSONL, 0600, 소유자 본인, symlink 거부. 모든 갱신은 `flock` 배타 잠금(프로세스 간)과 스레드 잠금 아래에서 전체를 다시 읽고 한 줄을 추가한 뒤 `fsync`한다.
- 기록 종류:
  - `header`(상한·가격 상수, upstream, Claude 모델과 그 종류별 단가표 `token_rates_nanousd`, effort, 앞단 장부면 `messages_front`)
  - `cap`(상한 하향)
  - `reserve`
  - `settle`
  - `halt`
  - `clear_halt`
  - `repair`
  - `forbidden`(정답 목록 SHA-256·항목 수·corpus digest)
  - `blocked`(정답 차단, 차감 0)
  - `refused`(예산·요청 수·정지로 거절, 차감 0)
  - `rejected`(모델이 받지 않는 effort, 또는 규칙 밖이거나 귀속할 수 없는 앞단 회차를 예약 전에 거절, `code`·`effort`와 앞단이면 `conversation`·`turn`, 차감 0).
- `reserve`·`refused`·`rejected`·`blocked`는 경로 `api`(`chat_completions`·`messages`)를 싣고, 앞단의 `blocked`·`refused`도 대화와 회차를 싣는다.
- 상태 계산은 `forbidden`·`blocked`·`refused`·`rejected`를 무시한다.
- 가격 상수가 다른 장부는 거부한다.
- `reserve`에는 프롬프트의 `Role:` 줄에서 읽은 역할 표지가 붙는다.
- `reserve`는 상위 요청 전에 durable하게 기록한다. 마지막 줄이 줄바꿈 없이 끊겨 있으면 쓰기가 끝나지 않은 것이므로(그 요청은 전송되지 않았다) 잘라내고 `repair`를 남긴다. 중간 줄이 깨졌으면 동작을 거부한다.
- 금액은 정수 microUSD다. 단가(microUSD/token = USD/1M token)는 모델마다 최악값이다.

| 모델 | 입력 | 출력 | 근거 |
|---|---|---|---|
| OpenAI 네 모델(공유) | 5 | 10 | standard 단기 컨텍스트 입력 $2, 출력 $10과 캐시 쓰기 30분 $2.50, 12시간 $5 중 최악값 |
| `claude-opus-5-5` | 4 | 20 | 기본 입력 $4, 출력 $20(thinking 포함) |
| `claude-sonnet-5-5` | 2 | 10 | 기본 입력 $2, 출력 $10(thinking 포함) |

  - Claude 입력 단가는 기본 입력 단가다. chat completions 경로에서는 캐시 쓰기(5분·1시간)가 더 비싸지만 relay가 `cache_control`을 보내지 않으므로 생기지 않는다. 캐시 읽기는 더 싸다. 그래도 응답이 캐시 토큰을 보고하면 입력 토큰으로 같은 단가에 센다. 캐시 지점을 보내는 [Messages 앞단](#messages-앞단)은 이 표가 아니라 토큰 종류별 단가로 예약·정산한다.
  - 입력 토큰 상한 = 텍스트 UTF-8 바이트 + 메시지당 16 + 고정 256(BPE 토큰은 최소 1바이트를 덮는다). 메시지 수는 합치기 전 클라이언트의 수다.
  - 예약 = 2 × (입력 상한 × 입력 단가 + 출력 상한 × 출력 단가) + 1000.
  - OpenAI 정산: 응답의 `usage.input_tokens`·`output_tokens`(추론 포함)가 정수이고 상한 안이며 `service_tier`가 `default`로 확인되면 `input × 5 + output × 10`. 장부에는 `prompt_tokens`=input, `completion_tokens`=output, `cached_tokens`, `reasoning_tokens`로 남긴다.
  - Claude 정산: `prompt_tokens` = `input_tokens` + `cache_creation_input_tokens` + `cache_read_input_tokens`이고, `completion_tokens` = thinking을 포함한 `output_tokens`다. 둘이 정수이고 상한 안이면 `prompt × 입력 단가 + completion × 출력 단가`다. 장부에는 그 둘과 캐시 읽기 `cached_tokens`, 캐시 쓰기 `cache_creation_tokens`를 남긴다. Messages API에는 tier 표시가 없으므로 tier를 보지 않는다.
  - 그 밖의 모든 경우(usage 없음, OpenAI의 tier 미표시, HTTP 오류, redirect, timeout, 전송 오류, 응답 이상, 모델 거부와 예상 밖 완료 사유, relay 오류)는 예약 전액을 차감한다. 미정산(충돌·SIGKILL·동시 실행 중) 예약도 전액으로 센다.
- 장부는 upstream 하나에 묶인다(header `upstream`: 없으면 `openai`, `anthropic`, `test-loopback`). relay는 다른 upstream의 장부를 거부한다. Claude 장부는 header에 `model`과 그 모델의 단가를 적고 다른 모델의 relay를 거부한다. OpenAI 장부의 header에는 `upstream`과 `model`이 없어 OpenAI 네 모델이 한 장부를 공유한다. `--report`는 header의 `model`과 `pricing`을 보이고, runner는 이 단가로 계획한다.
- 승인: `정산액 합 + 미정산 예약 합 + 새 예약 > 상한`이면 상위 요청 없이 402.
- 정지(halt)는 장부에 기록되어 재시작 뒤에도 유지된다. 정지하는 경우는 다음과 같다.
  - 모델 거부를 포함한 연속 실패 3회
  - usage 상한 초과
  - 응답 모델이 요청 모델이나 그 날짜 snapshot과 다름
  - OpenAI 응답의 `service_tier`가 `default`가 아님

| 보고 필드 | 의미 |
|---|---|
| `reserved_microusd_total` | 지금까지 예약한 총액(최대 노출) |
| `settled_charged_microusd` / `pending_reserved_microusd` | 정산된 보수적 차감액 / 미정산 예약 |
| `charged_microusd_total` | 예산 차감 기준(위 둘의 합). `remaining_microusd`는 상한과의 차 |
| `usage` | 응답이 보고한 prompt/completion/cached/reasoning 토큰 합 |
| `standard_rate_estimate_microusd` | 보고된 입력·출력 토큰에 요청 모델의 Standard 요율을 적용한 정보용 추정(캐시 할인 미적용). 청구서가 아니며 승인에 쓰지 않는다 |
| `settled_by_status`, `halted`, `halt_reasons` | 결과 분포와 정지 상태 |
| `model`, `pricing` | Claude 장부의 모델(OpenAI 장부는 `null`)과 header의 단가 |
| `upstream`, `forbidden_lists`, `blocked_answer_leaks`, `blocked_by_role`, `echo_exempted_requests`, `echo_exempted_by_role`, `refused_by_code` | 장부 종류(시험용이면 `test-loopback`), 읽은 정답 목록과 `allow_model_echo`, 차단·예외·거절 수 |
| `messages_front` | [Messages 앞단](#messages-앞단)의 요청(회차) 수, 대화 수, 대화별 역할·회차·차감, 토큰 종류별 합(`thinking`은 출력의 부분이라 따로 더하고 값을 매기지 않는다)과 종류별 비용, 앞단 차감 합 |

### Messages 앞단

`--messages-front`로 시작한 Claude relay의 경로다([A86](DECISIONS.md)). 제품은 그 relay에서 모든 검토 호출을 이리로 보내므로 직접 읽는 호출([모델 직접 읽기](REVIEW.md#모델-직접-읽기))의 도구 왕복과 직접 읽지 않는 호출이 같은 경로·같은 장부 규칙을 쓴다. gpt-* relay에는 없다.

- **요청.** OpenCode 1.19.6의 `@ai-sdk/anthropic`이 보내는 `POST /v1/messages`를 받는다.
  - 이 provider가 Anthropic에 직접 보내는 요청을 가짜 upstream으로 잰 모양은 다음과 같다.
    - `stream: true`
    - `max_tokens`(선언한 출력 한도)
    - `thinking: {"type":"adaptive","block_binding":{"prefix_mismatch_behavior":"drop_block"}}`
    - `tool_choice: {"type":"auto"}`
    - 플랫폼 도구 세 개(`name`·`description`·`input_schema`·`eager_input_streaming`)
    - `cache_control: {"type":"ephemeral"}`이 붙은 system 한 블록
    - 회차 1은 마지막 user 블록에 회차 2부터는 마지막 두 메시지(도구 호출과 그 결과)의 끝 블록에 붙은 캐시 지점
    - 역할이 effort를 정했을 때만 `output_config.effort`
    - header `anthropic-version: 2023-06-01`·`anthropic-beta: thinking-binding-controls-2026-08-01`(도구 요청에는 `,structured-outputs-2025-11-13`)·`x-opencode-session-id`.
  - 다음 회차는 앞 회차의 thinking 블록을 서명과 함께 그대로 돌려보낸다.
- **원문 전달.** relay는 받은 본문 바이트를 그대로 상위(`https://api.anthropic.com/v1/messages`, dry run은 `--test-upstream`)에 보내고, `anthropic-version`, 허용한 `anthropic-beta`, 클라이언트의 `Accept`(`*/*`·`application/json`·`text/event-stream`일 때)만 옮기며 인증 header는 relay의 키다.
  - 클라이언트가 보낸 `x-api-key`(relay token)와 그 밖의 header는 상위에 가지 않는다.
  - 상위 응답(SSE 또는 JSON)은 끝까지 받은 뒤 바이트 그대로 한 번에 돌려준다(흘려보내지 않는다).
    - 제품의 OpenCode 설정은 `headerTimeout`·`chunkTimeout`을 호출 제한시간과 같게 두므로 가장 긴 회차도 기다린다.
    - 앞단이 읽는 응답 한도는 4 MiB와 출력 상한 × 512바이트 + 1 MiB 중 큰 값이라 최대 `max_tokens`(65,536)의 응답도 담는다.
  - 본문을 고치면 thinking 서명 결속과 캐시 접두가 깨져 직접 호출과 다른 요청이 되기 때문이다.
  - 상위 오류는 chat completions 경로처럼 안전한 필드만 담은 Messages 오류 모양의 424다.
- **엄격한 읽기.** 본문은 UTF-8(BOM 없음, UTF-16·UTF-32 아님)이고, 어느 깊이에서도 중복 키가 없으며, NaN·Infinity와 짝 없는 surrogate가 없어야 한다. 아니면 `invalid_json`이다. 두 해석기가 달리 읽는 본문은 relay가 확인한 것과 다른 요청으로 청구될 수 있기 때문이다.
- **예약 전 거절.** 아래 밖의 요청은 예약·전달 없이 400(크기는 413)이고 장부에 `rejected`로 남는다.
  - 받는 최상위 필드:
    - `model`(relay 모델)
    - `max_tokens`(1 이상, relay `--max-output-tokens` 이하)
    - `messages`(user로 시작해 user로 끝남, 191개 이하)
    - `system`(text 블록)
    - `tools`(플랫폼 도구 `codeye_list_files`·`codeye_read_source`·`codeye_search_source`만, 이름마다 하나)
    - `tool_choice`(`auto`)
    - `thinking`(adaptive, `display`는 `omitted`·`summarized`, `block_binding`은 `drop_block`과 그 beta가 있을 때)
    - `stream`
    - `output_config`(있으면 `effort`만, 모델이 받는 값).
  - `output_config`가 없으면 그대로 보내 공급자 기본 effort(Sonnet 5.5 `high`, Opus 5.5 `medium`)로 돌고 `reserve`에 `effort: null`, `effort_source: absent`가 남는다(`--report`의 `requests_by_effort`에서 `absent`).
  - 기본값의 출처는 effort 문서(`https://platform.claude.com/docs/en/build-with-claude/effort`)다. 같은 문서가 Opus 5.5에서 `thinking: {"type":"disabled"}`는 400이고, Sonnet 5.5는 생각을 줄일 때 `disabled`가 아닌 `between_tools`를 쓴다고 적는다.
  - 이 모델들은 `budget_tokens`와 강제 `tool_choice`를 거절한다.
  - 앞단은 이들과 `between_tools`를 측정한 요청 밖이므로 예약 전에 거절한다.
  - 블록은 text·thinking·redacted_thinking·플랫폼 도구의 tool_use·앞의 tool_use에 답하는 tool_result(text)만이다.
  - 되돌려 보내는 tool_use 블록의 `caller`는 `{"type":"direct"}`만 받는다.
    - API가 모든 `tool_use` 블록에 붙이는 필드이고 OpenCode의 Anthropic 패키지가 그대로 되돌려 보낸다.
    - 문서는 "Every tool use block includes a `caller` field"라고 적는다. 출처는 `https://platform.claude.com/docs/en/agents-and-tools/tool-use/programmatic-tool-calling`과 Messages API 참조 `https://platform.claude.com/docs/en/api/messages`다.
    - 직접 호출은 `"caller": { "type": "direct" }`, 프로그램 호출은 `{ "type": "code_execution_20260120", "tool_id": "srvtoolu_…" }`다. 요청 쪽 `ToolUseBlockParam`은 `code_execution_20250825`도 받는다.
    - 앞단은 플랫폼 도구의 직접 호출만 재므로 그 밖의 caller(다른 type, 다른 키, 객체가 아님)는 `tool_caller_not_allowed`로 거절한다.
    - caller는 메시지 바이트의 일부이므로 그대로 전달되고 대화 digest(`cache_control`만 뺀 JSON)에 같은 규칙으로 들어간다.
    - 회차 k의 `prefix_sha256`은 회차 k의 요청에서 마지막 assistant·user 쌍을 뺀 것이고 회차 k−1이 기록한 `messages_sha256`(그때 클라이언트가 보낸 요청 전체)과 맞춰 보므로 어느 쪽에도 caller의 유무가 어긋날 자리가 없다.
  - 크기 계산은 요청 본문 전체 바이트를, 정답 차단은 도구 입력 등 글을 담은 모든 부분을 그대로 쓴다.
  - **거절의 내용.** 앞단이 모르는 키·블록 type·최상위 필드·beta·도구·caller로 거절하면 장부 `rejected` 줄과 relay 로그에 `detail`을 남긴다.
    - 위치 `where`: `request`, `anthropic-beta`, `tools[N]`, `system[N]`, `messages[N]`, `messages[N].content[M]`
    - 블록 type, 모르는 이름들(`names`), 도구 이름(`tool`), caller type(`caller_type`)
    - 이름은 짧은 식별자(`[A-Za-z0-9_.-]{1,64}`)만 적고 그 밖의 이름은 `_unsafe_name_`이며, 값과 메시지 글은 적지 않는다.
    - 평가 runner의 행 장부 요약은 이를 `rejected_details`(코드, 회차, detail)로 싣는다.
  - `cache_control`은 5분(`ephemeral`, ttl 없음 또는 `5m`)을 네 개까지 받는다.
    - 1시간 캐시는 다른 단가이므로 거절한다.
  - `anthropic-version`은 `2023-06-01`, beta는 위 둘만, `x-opencode-session-id`가 없거나 형식(`[A-Za-z0-9_-]{8,128}` 전체 일치, 끝 줄바꿈 불가)이 틀리면 `conversation_unattributed`다.
  - 정답 차단과 `--allow-model-echo`는 system·메시지 텍스트·도구 정의·도구 입력·도구 결과·thinking 텍스트에 chat completions 경로와 같이 적용한다.
- **대화와 회차.** 대화 id는 `x-opencode-session-id`이고 제품 호출 하나가 OpenCode 세션 하나다.
  - 회차는 요청의 assistant 메시지 수 + 1이다.
  - 회차 1은 장부가 모르는 id여야 한다(`conversation_id_reused`).
  - 회차 k는 같은 id의 회차 k−1이 장부에 있고, 그 회차의 메시지 digest(`cache_control`을 뺀 JSON의 SHA-256)가 이번 요청의 마지막 두 메시지를 뺀 앞부분과 같으며, 그 회차가 `tool_use`로 정산되었어야 한다(`conversation_unattributed`).
  - 이미 있는 회차는 `conversation_turn_repeated`, 96을 넘는 회차는 `conversation_turn_limit`이다.
  - 판정은 장부 잠금 안에서 예약과 함께 한다.
  - 귀속은 장부에서 하므로 relay가 대화 중간에 다시 시작하거나 다른 relay 프로세스가 같은 장부를 써도 대화가 이어진다.
  - `reserve`에 `api: messages`·`conversation`·`turn`·digest·도구 수·캐시 지점 수·beta·종류별 단가·`replayed_output_tokens`가 남는다.
  - OpenCode가 앞 회차를 압축하거나 고쳐 보내면 접두가 달라 `conversation_unattributed`로 거절되고(지출 없음), 제품 호출은 `model_unavailable`, runner 행은 `relay_rejected`다.
    - OpenCode의 자동 압축은 선언한 컨텍스트에 가까울 때 일어나는데, 제품은 요청 한도 + 원문 예산 + 앞단 여유를 컨텍스트로 선언하므로 정상 예산에서는 닿지 않는다.
- **예약.** 입력 상한 = 본문 바이트 + 메시지당 16 + 고정 256 + 도구 system prompt 286(도구가 있을 때) + 같은 대화의 앞 회차들이 정산된 출력 토큰 합(사용량 없이 정산된 회차는 그 출력 상한).
  - 앞 회차의 thinking이 다음 회차의 입력으로 돌아오는데 표시를 생략한 thinking은 토큰보다 훨씬 작은 서명으로만 본문에 실리기 때문이다.
  - 이 값은 장부 잠금 안에서 다시 확인한다.
  - 본문 바이트가 thinking 서명·도구 정의·도구 결과·JSON 문법까지 모두 덮고 BPE 토큰은 적어도 1바이트다.
  - 예약 = 2 × ⌈(입력 상한 × 5분 캐시 쓰기 단가 + 출력 상한 × 출력 단가) ÷ 1000⌉ + 1000 microUSD.
    - 받아들인 회차가 청구될 수 있는 가장 비싼 입력 종류로 매기고 캐시 읽기를 가정하지 않으므로, 상한 안의 사용량은 예약을 넘지 않는다(속성 시험).
- **정산.** stop이 `end_turn`·`max_tokens`·`tool_use`이고 응답(스트림이면 `message_start`와 누적 `message_delta`)의 `usage`가 정수이며 상한 안이면, 입력 × 기본 입력 + 5분 쓰기 × 5분 단가 + 1시간 쓰기(`cache_creation.ephemeral_1h_input_tokens`) × 1시간 단가 + 읽기 × 읽기 단가 + 출력 × 출력 단가를 nanoUSD로 더해 한 번 올린 microUSD다.
  - `settle`의 `detail`에 종류별 토큰(`tokens`)과 비용(`cost_nanousd`)이 남는다. `usage`에는 `prompt_tokens`·`completion_tokens`·`cached_tokens`·`cache_creation_tokens`·`input_tokens`가 남는다. `prompt_tokens`는 세 입력 종류의 합이다.
  - 상위 오류, 스트림 중 `error` 이벤트, 거부와 그 밖의 stop, 사용량 없음은 예약 전액이다.
  - 모델 불일치와 상한을 넘는 사용량은 chat completions 경로처럼 정지한다.
  - 단가표가 매기지 않는 사용량도 정지한다(`usage_out_of_bounds`, 적어도 예약 전액):
    - 0이 아닌 모르는 수치 키(중첩 포함, 0이 아닌 `server_tool_use` 포함)
    - `usage.output_tokens_details`가 객체가 아니거나 `thinking_tokens` 말고 0이 아닌 키(중첩 포함)를 담음
    - `thinking_tokens`가 0 이상의 정수가 아니거나 출력 토큰보다 큼(차단 사유 `unpriced_usage`에 `output_tokens_details.NAME` 같은 키 경로가 남는다)
    - `service_tier`가 `standard`·없음이 아님
    - `speed`가 `standard`·없음이 아님
    - `inference_geo`가 `global`·없음이 아님(`us`는 1.1배).
  - 이 값들은 fast 모드·데이터 상주·서비스 tier 문서가 적은 `usage.speed`(`fast`·`standard`)와 `usage.inference_geo`(`global`·`us`)다. 출처는 `https://platform.claude.com/docs/en/build-with-claude/fast-mode`와 `https://platform.claude.com/docs/en/manage-claude/data-residency`다.
  - 상위 오류(400·401·403·404·413·429·529 포함)와 거부는 연속 실패 정지에 센다.
  - 단, `usage.output_tokens_details.thinking_tokens`는 이미 청구된 `output_tokens`의 분해(관찰용)라서 받는다: 0 이상 정수이고 출력 토큰 이하이면 `settle`의 `detail.tokens.thinking`과 `--report`의 `messages_front.tokens.thinking`에 남기고 청구액에는 더하지 않는다(출력 토큰이 청구의 전체 값이다).
    - 스트림에서는 마지막 `message_delta`의 `usage`에만 온다.
    - 그 객체는 `message_start`의 값과 합치지 않고 마지막 것이 그대로 이긴다.
    - 출처는 `https://platform.claude.com/docs/en/build-with-claude/thinking-steering-and-cost`의 Pricing 절이다.
    - 평가 batch의 `spend`는 장부의 요청 `usage`로 세므로 `thinking`을 싣지 않는다.
- **예산 거절.** 대화 중간에 예산·요청 수가 모자라거나 장부가 정지하면 그 회차는 402이고 `refused`에 대화와 회차가 남는다. 제품 호출은 실패한 호출(`model_unavailable`)로 끝나고 앞 회차는 정산된 대로 남는다. 요청은 chat completions 경로와 같은 대기열에서 하나씩 보낸다. `--upstream-deadline`은 회차 하나의 제한시간이고 대화 전체는 제품 호출의 제한시간이 묶는다.

| 모델 | 기본 입력 | 5분 캐시 쓰기 | 1시간 캐시 쓰기 | 캐시 읽기 | 출력(thinking 포함) |
|---|---|---|---|---|---|
| `claude-opus-5-5` | 4 | 5 | 8 | 0.20 | 20 |
| `claude-sonnet-5-5` | 2 | 2.50 | 4 | 0.10 | 10 |

단위는 microUSD/token(= USD/1M token)이고 relay는 nanoUSD/token 정수(`TOKEN_RATES_NANOUSD`)로 둔다.

- 출처는 Anthropic 가격 페이지(`https://platform.claude.com/docs/en/about-claude/pricing`)다.
- 캐시 읽기 단가는 입력 단가의 고정 배수로 계산하지 않고 모델마다 페이지에 적힌 값을 쓴다.
- 같은 페이지가 도구를 쓰는 요청의 system prompt를 두 모델 모두 286토큰으로 적는다.
- 긴 컨텍스트: 같은 페이지는 Claude 4.6 이후 모델(Haiku 5.5 제외)이 1M 컨텍스트 전체를 표준 단가로 청구한다고 적으므로 두 모델에는 긴 컨텍스트 할증이 없고, relay는 단가 구간을 두지 않는다.
- 같은 페이지의 지역 추론(`inference_geo: us`, 1.1배)과 fast 모드(`speed`)는 요청 필드로는 거절하고 응답 사용량에 보이면 정지한다.
- 기본 입력·출력 단가는 장부 header의 단가와 같다.
- 새 Claude 장부는 이 표를 header(`token_rates_nanousd`)에 적고 열 때마다 맞춰 보며, 표가 없는 이전 Claude 장부는 앞단 relay가 받지 않는다("start a new ledger for the Messages front").
- 단가가 바뀌면 이 표, `TOKEN_RATES_NANOUSD`, 시험을 함께 고친다.

**오류·거부의 과금.** Anthropic의 오류 문서(`https://platform.claude.com/docs/en/api/errors`)와 속도 제한 문서(`https://platform.claude.com/docs/en/api/rate-limits`)는 400·401·403·404·413·429·529 같은 오류 응답이 과금되는지 밝히지 않는다.

- 그래서 relay는 오류 회차를 예약 전액으로 남기고 연속 실패 정지에 센다(청구서보다 크게 센다).
- stop reason 문서(`https://platform.claude.com/docs/en/build-with-claude/handling-stop-reasons`)는 거부가 오류가 아닌 HTTP 200의 `stop_reason: "refusal"`이라고 적지만 과금은 적지 않는다.
  - relay는 거부를 예약 전액으로 남기고 제품 호출은 실패하며 runner는 그 변형을 `model_refusal`로 뺀다.

### relay 한계

- 바이트 기반 토큰 상한은 BPE 토크나이저 가정에 기댄다. 상한을 넘는 usage가 보이면 즉시 정지한다.
- 정산은 응답의 usage를 신뢰한다. usage가 없거나 형식이 다르면 예약 전액으로 남겨 실제보다 크게 차감한다.
- Claude 경로는 문서의 요청·응답·오류 형식과 loopback 가짜로 시험했고, `claude-sonnet-5-5`로 실제 API를 호출했다([평가 결과](EVALUATION-RESULTS.md#직접-읽기와-effort의-세-갈래-비교를-위한-시험-실행)).
  - 실제 호출에서 `output_config.effort`(`xhigh`와 effort 없음)가 받아들여졌고, usage와 되돌려 보내는 `tool_use`의 `caller`의 모양을 보았다.
  - runner 상수표와 이력 없는 추정의 출력 토큰 가정(호출당 279, 600)은 OpenAI 경로에서 잰 값이다. Claude의 thinking 토큰은 출력으로 청구되고 `xhigh`에서는 출력 상한까지 쓰이는 호출이 있었으므로 기대 차감은 장부로 다시 본다.
- chat completions 경로는 두 upstream 모두 요청을 스트리밍하지 않는다.
  - Messages 앞단은 OpenCode가 요청한 대로 상위가 스트리밍하지만 relay가 응답을 끝까지 모은 뒤 한 번에 돌려준다.
  - 출력 상한이 16K 토큰을 크게 넘거나 effort가 높으면 비스트리밍 응답이 `--upstream-deadline`을 넘을 수 있고, 그러면 예약 전액을 차감한다.
  - `xhigh`의 `claude-sonnet-5-5` 호출은 32,000 토큰에 약 235초가 걸렸다. 초당 약 136 토큰이고, 같은 속도면 64,000 토큰의 응답은 약 8분이다.
  - 긴 호출이 끝까지 닿으려면 호출을 자르는 제한시간이 모두 그 길이 이상이어야 한다. relay의 `--upstream-deadline`, 에이전트의 `--model-timeout`과 역할의 `timeout_seconds`다. OpenCode의 `headerTimeout`·`chunkTimeout`도 이 값을 따른다.
  - 장부의 기본 effort를 바꾸면 새 장부와 새 예산 승인이 필요하다. 역할별 effort를 보내는 실행은 기본 effort가 같은 장부를 함께 쓴다.
  - 출력 상한이 32,768이면 요청 하나의 예약이 상한을 올리기 전보다 커진다. 출력 토큰 하나당 예약이 OpenAI 모델과 Sonnet 5.5에서 20, Opus 5.5에서 40 microUSD 늘어난다. 작은 장부에서는 `--max-requests`와 예산을 함께 본다.
- Messages 앞단은 OpenCode 1.19.6이 가짜 upstream에 보낸 요청으로 정한 규칙이다.
  - OpenCode 2.4.5는 모든 요청에 `interleaved-thinking-2025-05-14` beta를 더 보내고, 앞단은 이를 adaptive thinking 옆에서만 받는다. adaptive thinking에서는 머리글이 바꾸는 것이 없고 `max_tokens`가 사고를 포함한 출력을 묶으므로 예약·정산이 같다. thinking 없이 오면 `unsupported_thinking`이다.
  - 2.x가 상한 정지 뒤 보내는 이어 쓰기 요청은 예약 전에 `conversation_unattributed`로 거절된다. `quality_eval.py`는 2.x 실행 파일의 계획 상한에 이어 쓰기 몫(×3)을 넣는다([OpenCode 2.x](REVIEW.md#opencode-2x)).
  - 실제 API의 usage 가운데 `output_tokens_details`는 유료 실행에서 관찰해 규칙에 넣었다. 캐시 읽기·쓰기 토큰은 실제 실행의 장부에 정산됐다.
  - OpenCode나 그 Anthropic 패키지가 바뀌어 새 필드·beta·블록을 보내면 앞단이 예약 전에 거절하고 지출은 없다. `rejected`의 `detail`이 무엇이 새로 왔는지 이름으로 알리므로, 측정과 규칙을 다시 맞춘다.
  - 실제 API가 응답 블록에 붙이는 필드 가운데 앞단이 받지 않는 것은 문서상 `text`의 `citations`, `tool_use`의 `toolset_name`과 programmatic `caller`, `server_tool_use` 블록 전체다.
    - 직접 호출의 `caller`, 문서가 적은 `thinking`의 `signature`와 `redacted_thinking`의 `data`는 받는다.
    - 문서에 있다는 이유로 받지 않고, 실제 호출에서 되돌려 보낸 것이 확인될 때 비용에 영향이 없는지 보고 더한다.
  - 같은 OpenCode 세션 id를 다른 호출이 다시 쓰면 `conversation_id_reused`로 거절한다.
  - 회차 하나의 예약은 본문이 relay 입력 한도에 가까울 때 수 USD에 이른다. 기본 설정의 가장 큰 회차는 앞 회차들의 출력이 돌아온 몫까지 넣어 Sonnet 5.5에서 약 $5.75다. 작은 장부에서는 남은 금액을 본다.
- 거부·오류 응답이 청구되는지는 공급자 문서가 밝히지 않는다(위 [오류·거부의 과금](#messages-앞단)). relay는 둘 다 예약 전액으로 차감하므로 청구서보다 크게 센다.
- `fcntl`을 쓰므로 Linux/macOS 전용이다. 같은 장부를 공유하는 프로세스는 같은 파일시스템의 로컬 잠금을 써야 한다. NFS 잠금은 보장하지 않는다.

## 평가 한계

- 호출자 확장은 Go만 한다. Go가 아닌 사례의 파일 간 결함은 발췌에 들어간 범위에서만 보이고, corpus에서 라벨 결함 파일이 입력에 들어갔다는 사실이 큰 저장소에서도 그렇다는 근거는 아니다.
- 분석기는 corpus의 구성에 따라 돌지 않을 수 있다(예: lockfile이 필요한 Rust 분석, compile DB가 필요한 clang-tidy). 그 분석기의 recall은 측정되지 않은 것으로 읽고 보고서의 공백 task를 함께 본다. 비밀값·중복·복잡도 라벨이 없는 corpus에서는 구조·비밀값 분석의 recall을 잴 수 없다.
- 정답 목록은 표현 일치만 본다. 다른 말로 바꾼 정답, 다른 언어로 쓴 설명, 코드 모양의 힌트는 막지 않는다.
- 엄격 차단이 맞힌 사례를 얼마나 무효로 만드는지는 실모델 batch에서만 보인다. 예외 방식의 범위는 relay 프로세스 전체이고 사례 단위 확인은 runner가 한다. runner를 거치지 않고 relay를 쓰면 이 확인이 없다.
- 예외 ID 확인은 순서를 보지 않는다. runner는 예외 ID가 같은 사례의 모델 출력에 있는지만 확인하고, 그 출력이 요청보다 먼저였는지는 보지 않는다.
- 평가 실행 환경이 한 종류의 호스트이면 다른 OS·다중 노드에서의 결과로 일반화하지 않는다.
- 프로젝트 규모 집합은 분할마다 사례가 10개 안팎이다. 언어·범주별 수는 한두 개이므로 언어·범주별 차이를 결론으로 쓰지 않는다. 비율에는 Wilson 구간을 붙이고 구간이 겹치는 차이를 개선이라고 하지 않는다.
- 실제 수정 사례는 공개된 수정이라 모델이 학습했을 수 있다. 실제 수정과 심은 사례의 결과를 나누어 보고, 심은 사례에서 크게 떨어지면 기억의 효과를 의심한다. 심은 결함은 한 사람이 만든 것이라 실제 결함의 분포를 대표하지 않는다.
- 스냅샷은 저장소 트리 전체다. 범위 밖 파일과 시험 파일도 문맥이 되고, 도구가 범위 밖을 분석하는지는 분석기마다 다르다. 위치 지표는 라벨 파일과 줄로만 세고 범위 밖 지적은 따로 판정한다.
- 라벨은 한 결함만 담는다. 같은 범위의 다른 실제 결함을 지적한 finding은 라벨과 맞지 않아도 오탐이 아닐 수 있으므로 사람이 판정한다(`valid_*`이고 `matches_label=false`).
- 사례의 기존 시험이나 독립 검사는 결함판이 실패하고 수정판이 통과한다는 것만 보인다. 수정판 전체에 결함이 없다는 뜻이 아니다.
- 큰 사례는 한 시도의 모델 호출 상한(`--review-max-calls`)에 닿아 slice 일부만 검토될 수 있다. 행의 `review_calls` 수가 상한과 같으면 그 변형은 범위 전체를 검토했다고 보지 않는다.
