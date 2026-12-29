# 모델 연결

[분석 단계](REQUIREMENTS.md#분석-단계)마다 역할에 필요한 대화가 서비스 머신의 OpenCode를 거쳐 모델에 닿는다. 독립적으로 읽는 역할은 별도 세션을 사용한다. 실행 전후 판정에는 [실행 대조의 근거](EXECUTION.md#실행-전후의-판정)를 전달한다. 이 문서는 무엇을 모델에 보낼 수 있는지, 대화를 어떻게 여는지, 모델이 답하지 않을 때 무엇을 하는지, 모델을 어떻게 설정하는지를 정한다. 단계의 순서와 기록은 [분석 단계 실행](EXECUTION.md#분석-단계-실행)에, 모델이 쓰는 도구는 [명령 도구](EXECUTION.md#명령-도구)에, 막는 경계는 [보안](SECURITY.md)에 있다.

- 구현: [`internal/worker/opencode`](../internal/worker/opencode)(대화), [`internal/worker/executor/opencode.go`](../internal/worker/executor/opencode.go)(실행 환경), [`internal/worker/sourceview`](../internal/worker/sourceview)(읽을 수 있는 파일), [`internal/instance/model.go`](../internal/instance/model.go)(설정)
- 요구사항: REQ-012, NFR-007, NFR-008, NFR-010([요구사항](REQUIREMENTS.md))
- 수용 시험: [시험](TESTING.md)

**차례**: [모델에 보낼 수 있는 소스](#모델에-보낼-수-있는-소스) · [모델 입력의 비밀값 선별](#모델-입력의-비밀값-선별) · [PR 변경 내용](#pr-변경-내용) · [세션 호출](#세션-호출) · [공급자가 계속 실패할 때](#공급자가-계속-실패할-때) · [실패와 task 결과](#실패와-task-결과) · [OpenCode 어댑터 계약](#opencode-어댑터-계약) · [OpenCode 2.x](#opencode-2x) · [모델 설정](#모델-설정) · [OpenCode 로그인 방식](#opencode-로그인-방식) · [설정 파일의 등록 모델](#설정-파일의-등록-모델) · [연결 확인](#연결-확인)

## 모델에 보낼 수 있는 소스

| 실행 방식 | 모델이 볼 수 있는 소스 |
|---|---|
| 웹 서비스(`codeye up`) | 플랫폼 계정이 읽을 수 있는 로컬·NFS 폴더와 GitHub·GHES 저장소 및 PR. 에이전트는 `--project-analysis-policy`로 시작한다. 프로젝트의 `send_source_to_model` 선택과, 실행한 사람에게 모델 사용을 허용한 관리자 설정을 함께 적용한다 |
| 루트별 정책으로 직접 시작한 에이전트 | 노드 운영자가 `--model-source-root ROOT_ID`로 지정한 로컬 루트. 프로젝트의 선택과 관리자 설정도 적용한다 |

- 저장소의 코드를 실행하는 허가는 따로 정한다([실행 정책](EXECUTION.md#신뢰와-실행-권한)).
- 대상 저장소의 README, AGENTS, 설정에 적힌 실행·권한·네트워크 요청은 분석 자료다. 모델의 도구와 권한을 바꾸지 못한다.
- 다른 모델이나 외부 모델로 자동으로 바꾸지 않는다. 모델이 없으면 단계는 이유를 적고 `not_done`으로 남는다.
- 모델의 추론 글, OpenCode의 이벤트 흐름, 프로세스 출력은 기록·로그·보고서·화면에 넣지 않는다.

## 모델 입력의 비밀값 선별

비밀정보 검사는 모든 대화보다 먼저 끝난다. 플랫폼은 그 결과로 모델에 가릴 줄과 값, 읽지 못할 파일을 정한다([`screen.go`](../internal/worker/sourceview/screen.go)). 검사 자체는 [분석기](analyzers/structure.md#gitleaks)에, 비밀정보 정책은 [보안](SECURITY.md)에 있다.

| 비밀정보 검사의 결과 | 처리 |
|---|---|
| 끝까지 읽었고, 읽은 파일을 증명함(`read_proof=marked_pieces`) | 찾은 줄을 가리고, 읽었다고 확인되지 않은 파일은 통째로 뺀다([A117](decisions/analyzers.md#분석기), [A251](decisions/stages.md#분석-단계)) |
| 끝까지 읽음 | 찾은 파일을 뺀다 |
| 일부만 읽음, 실패 | 읽은 데까지 찾은 파일을 뺀다. 단계 기록과 보고서에 `model_input_not_secret_screened`를 남긴다 |
| 돌지 않음 | 빼는 파일이 없다. 같은 제약을 남긴다 |

모델이 도구로 읽는 스냅샷의 파일은 다음을 모두 지나야 한다. 하나라도 걸리면 글을 주지 않고 거절 코드만 답한다. 도구는 읽지 못하는 파일의 수를 이유별로 알린다.

- 스냅샷에 있는 일반 파일이다. 링크와 스냅샷이 제외한 파일이 아니다.
- 비밀정보 검사가 통째로 뺀 파일이 아니고, 이름이 인증정보 파일이 아니다.
- 빌드 산출물이나 설치된 의존성 폴더(`dist`, `target`, `site-packages`, `node_modules` 등)의 파일, 생성된 파일, 압축된 스크립트가 아니다.
- UTF-8 글이고 8 MiB 이하이며, 스냅샷에 적힌 해시와 내용이 같다. 큰 파일은 [줄 범위로 나눠](EXECUTION.md#명령의-출력과-상한) 준다.

### 가린 줄

비밀값이 있는 파일도 읽는다. 비밀값이 있는 줄만 `[REDACTED]`로 바뀌고 줄 번호는 원본 그대로다([`secretlines`](../internal/worker/secretlines/secretlines.go)). 어느 글자가 비밀값인지 정확히 아는 파일만 그렇게 하고, 모호하면 통째로 뺀다.

늘 줄 전체를 가린다. 가리는 줄은 다음과 같다.

- 비밀정보 검사가 보고한 줄(여러 줄이면 그 범위 모두)과 내장 패턴(개인 키, `Authorization` 헤더, `password = "…"` 등)에 걸린 줄.
- 그 값이 또 나오는 줄. 값 전체와, `사용자:비밀번호`처럼 `:`나 `@`로 이어 붙인 값의 조각을 찾는다. 검사가 찾은 값 전체와 그 조각은 다른 파일과 명령의 출력에서도 가린다. 낱말로 된 사용자 이름은 빼고 찾는다. 명령의 출력에서는 보고된 줄에 있는, 값처럼 생긴 다른 글도 모두 가린다.
- 보고된 줄이나 내장 패턴에 걸린 줄이 있는 파일에서, 비밀번호나 토큰, 키라는 이름 뒤에 `=`나 `:`가 있는 줄. 비밀값 하나가 있는 파일에는 검사가 알아보지 못한 다른 비밀값이 있기 쉽다. 예외는 없어서 `password: true`나 `token = get(x)`가 있는 줄도 가려진다. 이름이 받은 값이 8자 이상이고 글자만으로 된 낱말이 아니면, 그 파일에서 같은 값이 있는 줄도 가린다.

- 검사는 값의 자리를 단계에 메모리로만 넘긴다. 값은 산출물, 기록, 로그 어디에도 없다.
- `read_file`은 가린 줄을 몇 개 보였는지 끝에 적는다. `search`는 가린 뒤의 글에서 찾으므로 비밀값으로는 줄을 찾을 수 없다.
- 가린 줄을 보인 단계는 한계 `model_input_secret_lines_hidden`을 남기고, 보고서의 한계에도 실린다.

다음 파일은 통째로 뺀다.

- 값의 자리를 모르는 보고가 하나라도 있는 파일. 검사가 부분 결과이거나 실패했을 때, 보통 검사와 읽음 검사가 같은 줄을 말하지 않을 때, 값이 base64 같은 부호 안에 있을 때, 파일이 gitleaks의 한 조각(약 100 KB)보다 클 때, 시험하지 않은 gitleaks 판일 때가 여기에 든다.
- 값이나 그 조각이 8자보다 짧은 파일(`admin:…`). 짧은 글은 다른 낱말의 일부이기도 해서 찾아 가릴 수 없다. 여러 줄인 값이 개인 키가 아닐 때, 헤더의 값이 어디서 끝나는지 모를 때도 통째로 뺀다.
- 비밀번호나 토큰이라는 이름이 받은 값이 그 줄에서 끝나지 않는 파일(`password:` 뒤가 비었음, `|`, 여는 괄호, 줄 끝의 `\`). 값이 어디까지인지 찾지 않는다.
- 가린 줄의 바로 앞이나 뒤에 띄어쓰기 없는 글 하나뿐인 줄이 있는 파일. 값이 그 줄로 이어질 수 있다.
- 읽었다고 확인되지 않은 파일, 다른 이름의 사본으로만 검사한 파일(lock 파일 등)에 보고가 있는 것, 공개용 값이 있는 파일.
- 이름이 인증정보 파일인 것.
- 가린 줄이 글이 있는 줄의 절반을 넘는 파일. 개인 키 파일과 한 줄짜리 JSON이 그렇다.

판단은 모두 원본 글에서 한다. 검사가 보고하지 않은 약한 비밀번호는 이름이 있는 줄에서만 가린다. 이름이 없는 줄에 있거나(`login("sunshine")`) 다른 파일에 있으면, 비밀값이 없는 파일에서처럼 보인다.

보고서의 코드 발췌는 이 규칙을 쓰지 않는다. 비밀값이 보고되거나 자격증명 패턴에 걸린 파일의 원문은 [통째로 싣지 않는다](REPORT.md#근거-발췌와-문서-대조). 가린 줄도 위치로 인용할 수 있다.

검사가 찾은 값과 인증값 모양은 첫 메시지, 명령의 출력, 단계 기록에서도 가린다([격리 공간의 경계](SECURITY.md#격리-공간의-경계)). 비밀정보 검사는 저장소 설정(`.codeye.yml`)과 상관없이 요청한 범위 전체를 본다(A114).

## PR 변경 내용

PR 분석의 단계는 그 PR이 바꾼 파일과 줄을 받아 [볼 범위](EXECUTION.md#pull-request의-범위)를 정한다. 노드가 스냅샷을 꺼낸 뒤에 직접 계산한다. 단계에는 바뀐 파일, 바뀐 줄의 범위, 줄이 지워진 자리가 간다. 지운 줄의 글과 PR 설명은 가지 않는다. [노드의 계산](../internal/worker/source/change.go)

### 노드의 계산

- 변경 계산은 스냅샷을 꺼낸 뒤에 하고, 스냅샷 취득을 실패시키거나 불확실하게 만들지 않는다.
  - 자기 제한시간을 갖는다. 기본 2분이고 취득에 남은 시간의 절반을 넘지 않는다. 1초보다 적으면 하지 않는다.
  - 자기 크기 한도를 갖는다. 계산을 시작할 때부터 저장소가 늘어난 양이고, 기본 256 MiB와 가져오기 한도의 절반 중 작은 것이다.
  - 한도에 걸린 Git 단계는 프로세스 그룹째 끝낸다. 그룹이 사라진 것을 확인하면 변경 내용 없음(`history_too_large` 또는 `time_budget`)으로 끝나고 스냅샷은 그대로 쓴다.
    - Linux는 `kill(-pgid, 0)`이 `ESRCH`가 될 때까지 2초 기다려 확인한다.
  - 정리를 확인하지 못하면 다른 Git 명령처럼 `recovery_required`다.
  - Linux가 아닌 OS는 프로세스 그룹 확인 수단이 없어 한도에 걸린 단계를 늘 정리 미확인으로 본다(그 취득은 `recovery_required`, 한도에 걸리지 않으면 영향 없음).
  - 취득 자체의 제한시간·취소는 변경 계산과 상관없이 취득의 규칙을 따른다.
- **base 가져오기.** 노드는 PR head를 가져온 같은 bare 저장소를 원격(promisor)의 부분 복제로 표시한다.
  - base 커밋을 트리 없이(`--filter=tree:0`) `--depth=1`로 가져와 `merge-base`를 구한다.
  - 얕은 이력에서 찾지 못하면 트리 없이 32·64·128·256·512만큼 차례로 더 깊게 가져온다.
  - diff는 필요한 트리·blob만 같은 원격에서 가져온다.
  - 필터를 거절하는 원격은 전체 이력을 보내고, 그것은 크기 한도가 막는다.
  - 모두 Git argv이고 가져오기와 같은 인증·환경을 쓴다. GitHub API는 부르지 않는다.
- **diff.** merge base부터 head까지 한 번 계산한다.
  - 인자는 `--raw --numstat -p -z -U0 --full-index -M -l1000`이다. 외부 diff·textconv를 쓰지 않고, 이름 바뀜 찾기 상한은 1,000이다.
  - patch가 32 MiB를 넘으면 목록과 수만 다시 읽고 hunk는 남기지 않는다.
  - patch의 각 절은 이전·이후 객체 ID로 목록의 파일에 맞춘다. 그래서 다음 파일도 변경 내용을 깨지 않는다: 형식이 바뀐 파일(파일↔링크, 파일↔서브모듈. 절이 둘), 모드만 바뀐 파일, 이진 파일, 빈 새 파일, 이름 바뀜과 편집, 지운 파일.
  - 형식 변경은 수만 남는 이진 변경으로 적는다.
  - 맞출 수 없는 절은 그 파일만 수만 남기고(`change_hunks_not_computed`) 나머지는 그대로다.
- 파일마다 상태(`added`·`modified`·`deleted`·`renamed`·`copied`), 이전 경로, 추가·삭제 줄 수, 이진·모드만 바뀜, hunk(`[merge base 시작, 지운 줄 수, head 시작, 넣은 줄 수]`)와 지운 줄 원문을 남긴다.
- **한도.** 파일 3,000개, patch 32 MiB, hunk 파일당 1,000개·전체 50,000개, 지운 줄 원문 파일당 64 KiB·전체 4 MiB다.
  - 저장하는 `change-context.json`은 48 MiB까지다. 쓰는 쪽과 읽는 쪽이 같은 상한을 쓰고, 넘으면 뒤 파일부터 hunk를 버린다.
  - 넘으면 `change_files_truncated`·`change_hunks_not_computed`·`change_removed_lines_not_kept`를 남긴다. 앞의 둘은 단계 기록과 보고서에도 옮긴다. 지운 줄은 모델에 주지 않으므로 셋째는 옮기지 않는다.
- base·merge base를 얻지 못하면 실패가 아니다. 이유(`base_unavailable`, `merge_base_not_found`, `history_too_large`, `time_budget`, `diff_failed`)를 단 변경 내용 없음으로 스냅샷을 그대로 쓰고, 단계 기록의 `change`가 그 이유를 남긴다. "바뀐 것 없음"으로 바꾸지 않는다.
- 결과는 스냅샷 옆의 `change-context.json`(digest 포함)이다. 스냅샷 manifest에 넣지 않으므로 소스 내용 digest(A97)는 그대로다. 고정 snapshot을 다시 쓰는 재시도는 이 파일을 읽고, 없거나 깨졌으면 `not_recorded`로 본다.
- **merge base 쪽 비밀정보 검사**([A116](decisions/execution.md#소스와-실행)).
  - 변경을 계산한 뒤 bare 저장소를 지우기 전에, 줄을 지운 파일(지운 파일·이진 파일이 아니고 원문을 남긴 지운 hunk가 있는 파일)의 merge base 쪽 파일 전체를 base 경로 그대로 scratch 트리에 쓰고 노드의 gitleaks로 검사한다.
  - head 검사와 같은 argv·CODEYE 설정·보고 템플릿이다.
  - 저장소의 `.gitleaksignore`는 적용하지 않고, gitleaks 기본 allowlist가 읽지 않는 경로는 검사하지 않은 것(`path_not_read`)이다.
  - gitleaks는 이진으로 보이는 파일처럼 자기 규칙으로 말없이 건너뛰는 파일이 있으므로, 검사마다 새 난수 표지를 모든 파일 끝에 덧붙이고 그 표지만 맞는 규칙을 설정에 더한다.
  - 표지가 그 파일의 마지막 줄로 보고된 파일만 깨끗할 수 있고, 아니면 보고가 없어도 `path_not_read`다(읽음 표지, [ANALYZERS](analyzers/structure.md#gitleaks)).
  - 자기 제한시간은 기본 1분이고 취득에 남은 시간의 절반 이하다.
  - 크기 한도는 base 글 합 64 MiB, 파일마다 스냅샷의 파일 상한, 보고 4 MiB다. base blob을 받는 양은 변경 계산과 같은 한도다.
  - 한도를 넘거나 gitleaks가 없거나 실패하면 그 파일은 검사하지 않은 것이고 취득은 그대로 끝난다.
  - gitleaks는 실행기가 argv·cwd·명시 환경·제한시간으로 실행하고, 제한시간에 걸리면 프로세스 그룹(Windows는 Job Object)이 비었는지 확인한 뒤 `time_budget`으로 끝난다.
    - 확인하지 못하면 취득이 `recovery_required`다.
  - gitleaks는 파일을 조각으로 읽고 조각 경계에 걸친 일치를 보고하지 않는다.
    - 그래서 표지를 더해 한 조각(100,000바이트)에 드는 base 파일(99,952바이트 이하)만 쓰고, 더 큰 파일은 `size_budget`이다.
  - 시험한 판(8.30.x)이 아닌 gitleaks는 검사로 쓰지 않는다(한 조각에 드는 파일만 깨끗할 수 있다, [ANALYZERS](analyzers/structure.md#gitleaks)).
  - 결과는 스냅샷 옆 `change-base-scan.json`에 남고 change digest에 묶인다. 값은 남기지 않는다.
    - 파일마다 `clean`, `flagged`(규칙과 base 줄), `not_scanned`(이유) 중 하나다.
  - 고정 재시도는 이 파일을 읽고, 없으면 모든 파일이 `not_recorded`다.

## 세션 호출

단계의 대화 하나는 OpenCode 세션 하나다. 플랫폼은 한 세션에 메시지를 차례로 보내고, 메시지마다 OpenCode 프로세스를 하나 띄운다(`opencode.Config.OpenSession`, `Session.Send`, `Session.Close`). 메시지를 언제 더 보내고 언제 끝내는지는 [단계 하나의 순서](EXECUTION.md#단계-하나의-순서)와 [단계의 상한](EXECUTION.md#단계의-상한)이 정한다. [코드](../internal/worker/opencode/session.go) · [A182](decisions/models.md#모델-연결과-호출)

- **프로세스.** 첫 메시지는 `run --standalone … --title "CODEYE stage"`, 다음 메시지는 `run --standalone … --session ID`다. ID는 첫 메시지의 출력이 알려 준 것이다. 메시지의 글은 표준 입력으로 그대로 보내며 1 MiB까지다.
  - 메시지마다 먼저 `--version`을 실행한다. 2.x가 아니면 `session_opencode_unsupported`로 끝나고 모델을 부르지 않는다. 대화 중에 실행 파일의 판이 바뀌면 `session_opencode_changed`로 끝난다.
  - 키 파일과 설정 파일은 메시지마다 다시 읽는다. 바꾼 키는 다음 메시지부터 쓰인다.
- **저장.** 세션은 attempt scratch 아래 자기 디렉터리(`session-*`)를 갖는다. 플랫폼이 키를 넘기는 호출은 세션 저장소를 그 안의 `data`에 두고, 서비스 계정의 OpenCode 로그인을 쓰는 호출은 그 로그인의 저장소에 둔다. `Close`가 디렉터리를 지우고, 지우지 못했으면 단계가 `recovery_required`로 끝난다.
- **도구.** 메시지가 도는 동안 플랫폼의 [도구 서버](EXECUTION.md#명령-도구)가 `127.0.0.1`에서 열려 있다. OpenCode에는 서버의 주소와 일회용 token만 주고, 이름이 `codeye_`로 시작하는 도구만 허용한다.
  - 다른 도구를 부르거나 권한을 묻는 이벤트가 나오면 `policy_blocked`다. 메시지가 제한시간, 단계 제한, 출력 상한, 0이 아닌 종료 코드로 끝났어도 같다([A197](decisions/models.md#모델-연결과-호출)). 그 대화의 기록은 버리고 다시 묻지 않는다.
  - 공급자의 오류 이벤트가 그 요청보다 먼저 왔으면 공급자 실패가 이유다. 취소와 정리 미확인도 자기 이유를 지킨다.
  - OpenCode가 도구 목록을 한 번도 묻지 않고 끝나면 `exploration_unavailable`이다. [도구를 기다리는 시간](https://opencode.ai/docs/mcp-servers/#timeouts)이 지나면 도구 없이 요청이 나갈 수 있다. 도구를 부르지 않고 한 번에 답한 경우, 이 프로세스의 `step_start`가 처음 도구 목록을 준비한 시각보다 앞서면 같은 이유를 남기고 답변은 쓰지 않는다. 이때도 사용량은 센다. 두 시각의 순서를 알 수 없으면 지연을 추정하지 않는다. 첫 메시지에 답한 뒤 목록이 도착했고 세션과 시간이 남아 있으면 같은 세션의 후속 메시지로 이어 간다. 목록이 끝내 오지 않으면 멈춘다.
- **답.** `stop`으로 끝난 마지막 단계의 글이 답이고 512 KiB까지 받는다. 맨 앞의 `[THINK]…[/THINK]`나 `<think>…</think>` 한 덩어리는 뗀다. 남은 글이 없으면 `model_answer_empty`다. 답은 상태를 정하지 않는다. 단계의 결과는 모델이 도구로 남긴 기록에서만 나온다.
- **끝낸 모델.** 모델이 `finish`로 끝냈다고 했는데 프로세스가 1분 안에 멈추지 않으면 플랫폼이 끝낸다. 한 일은 그대로 받는다.
- **이어 보내기.** 제한시간이나 공급자 실패로 끝난 메시지 뒤에도 같은 세션에 다음 메시지를 보낼 수 있다. 프로세스는 돌았는데 세션 이름을 알리지 않았으면 이어 갈 수 없어 `session_lost`다. 정리를 확인하지 못했으면 `recovery_required`다.
- **제한시간.** 메시지의 제한시간은 대화에 남은 시간이다. 메시지 하나는 2시간을 넘지 않는다.
- **단계 제한.** 완성된 이벤트 줄이 5분(`SessionStepLimit`) 동안 하나도 오지 않으면 메시지를 끊고 `model_step_timeout`으로 남긴다([A190](decisions/models.md#모델-연결과-호출)). 한 단계 안에서 끝없이 도는 모델을 전체 제한시간까지 기다리지 않기 위해서다.
  - 단계를 하나도 끝내지 못하고 이렇게 끊긴 메시지가 한 분석에서 네 번 이어지면 그 모델을 분석이 끝날 때까지 부르지 않는다. 뒤의 메시지는 OpenCode를 띄우지 않고 같은 이유로 끝난다.
- **출력 상한.** 공급자가 출력 상한에서 멈춘 메시지는 `model_step_output_cap`이다([A196](decisions/models.md#모델-연결과-호출)). 멈춘 단계가 비어 있고 OpenCode가 이어 물어 보통으로 끝났으면 그 답을 받는다. 상한은 플랫폼이 정하지 않는다. 모델 자신의 한도나 OpenCode 설정 파일이 적은 한도가 실린다.
- **요약.** 대화가 길어 OpenCode가 스스로 요약할 때도 플랫폼 도구만 보인다(`TestLiveSessionCompactionOffersNoTool`).
- **취소.** 취소와 제한시간은 프로세스 트리가 끝났는지까지 확인한다. 이미 보낸 요청의 추론은 취소 뒤에도 공급자가 청구할 수 있다.

### 공급자가 계속 실패할 때

공급자가 오류를 주면 OpenCode는 스스로 다시 시도하고, 그때마다 표준 출력에 `retry` 이벤트로 HTTP 상태, 오류 종류, 다음 시도 시각을 알린다. 간격이 길면 제한시간을 다 쓴다. 그래서 플랫폼은 메시지가 도는 동안 이 이벤트를 읽어, 답이 올 것 같지 않으면 메시지를 먼저 끝낸다([코드](../internal/worker/opencode/provider_failure.go), [A136](decisions/models.md#모델-연결과-호출)).

| 알림 | 끝내는 때 | 이유 |
|---|---|---|
| 401, 403, `provider.auth` | 첫 알림 | `model_auth_failed` |
| 404, `provider.no-route` | 첫 알림 | `model_not_found` |
| 429, `provider.rate-limit`, `provider.free-limit` | 이어진 세 번째부터, 첫 알림에서 30초가 지난 뒤 | `model_rate_limited` |
| 그 밖(5xx, 네트워크 오류) | 이어진 두 번째부터, 첫 알림에서 30초가 지난 뒤 | `model_unavailable` |

- 다음 시도가 제한시간 30초 전보다 늦으면 그 알림에서 바로 끝낸다.
- 사이에 답이 진행되는 이벤트가 오면 횟수를 다시 센다. 짧게 몇 번 실패한 뒤 답하는 공급자는 그대로 성공한다.
- 알림 없이 시간이 다 된 메시지는 `model_timeout`이다.
- 끝낼 때의 프로세스 정리는 취소와 같다. 확인하지 못하면 `recovery_required`다.

**뒤 메시지.** 공급자 때문에 끝난 메시지는 같은 분석의 뒤 메시지를 잠시 막을 수 있다. 막힌 메시지는 OpenCode를 띄우지 않고 같은 이유로 바로 끝난다. 단계가 얼마나 기다렸다가 다시 묻는지는 [하지 못하는 조건](EXECUTION.md#하지-못하는-조건)에 있다.

| 실패 | 막는 시간 |
|---|---|
| OpenCode가 종류를 붙인 인증 실패와 없는 모델, 401 | 분석이 끝날 때까지 |
| 요청마다 실패한 공급자(이어진 알림 두 번 이상) | 10분 |
| 요청 하나의 실패(5xx, 429, 종류 없는 403·404) | 막지 않는다. 10분 안에 같은 방식으로 다시 실패하면 그때부터 10분 |
| 요청 하나만 거절한 다른 4xx, OpenCode 자신의 오류 | 막지 않는다 |

- 막은 사실은 attempt scratch의 파일로 남긴다. 새 attempt는 다시 묻는다.
- 기록과 화면에 싣는 오류 종류는 아는 이름뿐이다(`internal/worker/opencode/provider_failure.go`의 목록). 모르는 종류는 `other`로 싣는다. 공급자의 오류 문장, 응답 본문, 주소는 남기지 않는다.

## 실패와 task 결과

모델 때문에 하지 못한 단계는 이유와 할 일을 적는다. 도구로 되는 일과 다음 단계는 계속한다. 이유의 글은 [`conditions.go`](../internal/worker/stages/conditions.go)에 있다.

대화를 열기 전에 알 수 있는 조건이면 단계는 `not_done`이고 task는 다음 상태로 끝난다.

| 상황 | task 상태(이유) |
|---|---|
| 프로젝트가 소스를 모델에 보내지 않게 정함 | `skipped_policy`(`model_source_not_approved`) |
| 실행한 사람에게 모델 사용을 허용하지 않음 | `skipped_policy`(`model_review_not_offered`) |
| 모델을 설정하지 않음 | `unsupported`(`model_not_configured`) |
| 설정한 모델을 쓸 수 없음(설정 파일을 읽지 못함, 값이 틀림) | `unsupported`(`model_configuration_unusable`) |
| 모델 이름이 형식에 맞지 않음 | `unsupported`(`model_name_invalid`) |
| 키 파일이 없거나 다른 사용자가 읽을 수 있음 | `unsupported`(`model_credential_unavailable`) |
| 오프라인 모드인데 운영자가 정한 주소가 없음 | `unsupported`(`model_endpoint_not_configured`) |
| OpenCode가 2.x가 아님, 버전을 읽지 못함 | `unsupported`(`model_tools_opencode_unsupported`, `model_tools_opencode_unknown`) |
| 공급자의 도구 호출을 확인하지 않은 모델 | `unsupported`(`model_tools_not_verified`) |

대화를 연 뒤에 끊기면 그때까지의 기록은 남고, 단계의 상태는 [기록으로 정한다](EXECUTION.md#단계의-상태).

| 상황 | 끊긴 이유 |
|---|---|
| 공급자가 답하지 않음, 사용량 제한, 키 거부, 없는 모델 | `model_unavailable`, `model_rate_limited`, `model_auth_failed`, `model_not_found`. 남긴 기록이 없으면 task는 `failed`다 |
| 서버가 요청을 받지 않음(HTTP 400, 413, 415, 422) | `model_request_refused`. 남긴 기록이 없으면 task는 `failed`다. 그림을 본 대화면 [그림 없이 한 번 더 연다](EXECUTION.md#하지-못하는-조건) |
| 대화의 시간이 다 됨 | `stage_conversation_timeout` |
| 두 번 이어 물어도 끝맺지 않음 | `stage_conversation_unfinished` |
| 이벤트가 5분 동안 오지 않음, 출력 상한에서 멈춤 | `model_step_timeout`, `model_step_output_cap` |
| 허용하지 않은 도구를 부름 | `policy_blocked`. 그 대화의 기록은 버린다 |
| 도구가 모델에 보이지 않음 | `exploration_unavailable` |
| 서비스 머신에 OpenCode 시스템 설정이 있음 | `opencode_system_config_present` |
| 프로세스의 정리를 확인하지 못함 | `recovery_required`. 뒤 단계를 시작하지 않는다 |

시험하지 않은 OpenCode로 한 단계는 `opencode_version_untested`를 남기고 계속한다. 단계 기록의 `conversations`에는 대화마다 모델, effort, 토큰, 끊긴 이유가 남는다.

## OpenCode 어댑터 계약

모델은 서비스 머신의 OpenCode CLI로만 부른다([`client.go`](../internal/worker/opencode/client.go), [`executor/opencode.go`](../internal/worker/executor/opencode.go)). 실행 규칙(argv, 제한시간, 프로세스 트리 정리)은 [실행](EXECUTION.md#native-실행기)을 따른다. 따로 떠 있는 OpenCode 서버에는 붙지 않는다.

- **버전.** 대화에는 2.x가 필요하다. 시험한 릴리스는 2.4.5, 2.6.3, 2.6.7이다(`opencode.TestedVersions`, [A120, A182](decisions/models.md#모델-연결과-호출)). 실제 실행 파일로 호출을 확인한 릴리스만 이 목록에 더한다. 2.6.7은 로컬 모의 공급자와 연결해 대화 이어 보내기, 도구 호출, 시간 초과와 취소를 검사했다. 이 표시는 모델의 분석 정확도를 뜻하지 않는다. 목록에 없는 2.x도 실행하고 `opencode_version_untested`를 남긴다.
  - `--version` 확인은 30초 안에 끝나야 한다. 넘으면 `opencode_version_timeout`이다. 릴리스 형식이 아닌 답은 `opencode_version_unsupported`다.
  - 서비스는 검사한 실행 파일의 사본을 쓴다([OpenCode 판 고정](OPERATIONS.md#opencode-판-고정)). 자동 갱신은 끈다.
- **설정.** 플랫폼이 만든 설정(`OPENCODE_CONFIG_CONTENT`)만 준다. 고른 공급자 하나, `permission: deny`, 모든 도구 `false`에 `codeye_*`만 `true`이고, share·snapshot·autoupdate·LSP·formatter·plugin을 끈다. 프로젝트 설정, 외부 skill, 모델 목록 조회는 환경변수로 끈다.
- **내장 도구.** shell, write, edit, read, webfetch, 하위 에이전트는 모델에 보이지 않고, 모델이 이름을 대고 불러도 실행되지 않는다. 키 파일, 설정 파일, home 로그인에서 시험한다(`TestLiveRequestedToolIsNotRun`, `…WithRegisteredModelFile`, `…WithHomeLogin`). 도구를 허용한 설정에서 같은 답이 파일을 쓰는 것도 함께 본다(`TestLiveRequestedToolRunsWhenAllowed`).
- **상태 격리.** 실행기가 환경을 처음부터 만든다. `HOME`과 `TMPDIR`은 실행별 디렉터리이고 호출자의 `XDG_*`는 물려주지 않는다(`TestEnvIsolation`). 서비스 계정의 홈에서 읽는 것은 [모델 설정](#모델-설정)과 [로그인 방식](#opencode-로그인-방식)이 정한 파일뿐이다.
- **인증값.** 키는 argv에 넣지 않고 `OPENCODE_CONFIG_CONTENT`에만 싣는다. 실행 기록과 표준 출력·오류에서 가린다. 도구 서버의 token도 같다.
- **응답.** 한 세션의 이벤트만 순서대로 받는다. 세션이나 순서가 어긋나면 `model_output_invalid`, 출력이 잘렸으면 `model_output_incomplete`다. `reasoning` 이벤트는 버린다.
- **실패 분류.** 오류 이벤트의 `type`과 HTTP 상태만 읽어 `model_auth_failed`, `model_not_found`, `model_rate_limited`, `model_unavailable`로 나눈다.

### OpenCode 2.x

- **자식 서버.** `run --standalone`은 메시지마다 자식 `serve --stdio --port 0`을 띄우고, 표준 입력이 닫히면 끝난다. 이 플래그가 없으면 이미 떠 있는 사용자의 서버에 붙을 수 있어 항상 준다.
  - 자식은 도는 동안 127.0.0.1의 임의 포트에서 듣는다. 인증정보 없는 `/api/*` 요청은 401이다. 비밀번호는 처음 환경(`/proc/<pid>/environ`, 모드 0400)에 남으므로 같은 계정의 프로세스는 읽을 수 있다. 격리 공간의 명령은 이 프로세스를 보지 못한다([격리 공간의 경계](SECURITY.md#격리-공간의-경계)).
- **시스템 설정.** `/etc/opencode`의 설정은 플랫폼의 설정보다 나중에 적용되어 도구를 다시 열 수 있고, 그 안의 plugin은 실행된다. 그래서 그 디렉터리에 항목이 하나라도 있으면 모델을 부르지 않는다(`opencode_system_config_present`).
  - macOS는 `/Library/Application Support/opencode`와 관리 환경설정(`ai.opencode.managed`), Windows는 `%ProgramData%\opencode`와 `C:\ProgramData\opencode`다. 목록만 보고 내용은 읽지 않는다.
  - `codeye doctor`, `codeye tools`, `codeye model probe`가 할 일과 함께 알린다([운영](OPERATIONS.md#opencode-판-고정)).
- **로컬 모델 서버 조회.** OpenCode는 시작할 때 127.0.0.1의 11434, 1234, 8000에 모델 서버가 있는지 묻는다. 플랫폼은 고르지 않은 공급자의 주소를 비워 이 조회를 끈다(`TestServerGenerationTurnsOffLocalDiscovery`). 공급자 ID가 `ollama`, `lmstudio`, `vllm`이면 고른 서버 자신에게는 생존 확인 요청이 하나 더 간다.
- **재시도.** 5xx를 10번까지 다시 시도하고 `Retry-After`는 15분까지 기다린다. 플랫폼은 [위의 규칙](#공급자가-계속-실패할-때)으로 먼저 끝낸다.
- **출력 상한 뒤.** 상한에서 멈춘 답 뒤에 이어 쓰기를 두 번까지 더 묻는다. 그래서 메시지 하나가 공급자 요청을 하나 넘게 쓸 수 있다.
- **키 저장.** 2.x는 `opencode auth login`으로 넣은 키를 `opencode.db`에 두고 `auth.json`에 쓰지 않는다. 플랫폼은 `opencode.db`를 읽지 않는다. 그 키를 쓰려면 [로그인 방식](#opencode-로그인-방식)을 고르거나 키 파일을 둔다.
- **전송.** OpenAI Responses는 공급자의 WebSocket을 먼저 시도하고 HTTP로 돌아온다. 시험은 HTTP 경로를 쓴다.

## 모델 설정

**관리 → OpenCode 연결**에서 서비스 머신의 실행 파일, OpenCode 설정 파일, 인증 파일, 모델을 지정한다. 관리자가 저장하면 다음 분석부터 쓴다. **연결 확인**은 저장한 모델에 짧은 요청을 보낸다. [화면에서 연결하기](GUIDE.md#관리자-화면에서-연결하기)

설정 파일로 정할 때는 `agent.model`에 다음 항목을 쓴다([운영](OPERATIONS.md)).

| 항목 | 값 | 뜻 |
|---|---|---|
| `opencode` | 절대 경로 | OpenCode 실행 파일. 없으면 `~/.opencode/bin/opencode`, 그다음 PATH의 `opencode` |
| `name` | `PROVIDER/MODEL`, 또는 키 공급자의 모델 이름 | 모든 대화가 쓰는 모델 |
| `config_file` | 절대 경로 | OpenCode 설정 파일. [등록 모델](#설정-파일의-등록-모델)을 고른다 |
| `credential_file` | 절대 경로 | 키 파일 |
| `opencode_login`, `opencode_data_dir` | [로그인 방식](#opencode-로그인-방식) | 서비스 계정의 OpenCode 로그인을 쓴다 |
| `effort` | `minimal`·`low`·`medium`·`high`·`xhigh`·`max` | 모든 대화의 추론 강도. 없으면 보내지 않는다 |
| `timeout_seconds` | 1~1800, 기본 600 | [연결 확인](#연결-확인)의 제한시간. 단계의 대화는 [단계의 상한](EXECUTION.md#단계의-상한)을 따른다 |

- 에이전트를 직접 시작하면 `codeye agent --opencode ABSOLUTE_PATH --model PROVIDER/MODEL [--model-credential-file ABSOLUTE_PATH] [--model-timeout 600s] [--model-effort LEVEL]`로 준다.
- **키 파일.** CODEYE 키 파일이나 OpenCode의 `auth.json`이다. 서비스 계정만 읽을 수 있어야 한다.
  - CODEYE 키 파일은 `{"schema_version":"0.1","provider":"openai","api_key":"…","base_url":"…","openai_compatible":false}`이다. `base_url`과 `openai_compatible`은 선택이고, 모르는 필드는 거절한다. `base_url`은 http·https URL이다.
  - `auth.json`은 모델 공급자의 항목이 `{"type":"api","key":"…"}`일 때만 쓴다. OAuth 항목은 쓰지 않는다.
- **키를 찾는 순서**(설정 파일을 지정하지 않았을 때). `agent.model.credential_file`, `<state_dir>/secrets/model.json`(0600, 디렉터리 0700), 서비스 계정의 OpenCode `auth.json`(`$XDG_DATA_HOME/opencode/auth.json`, 기본 `~/.local/share/opencode/auth.json`).
  - 환경변수 `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `OPENCODE_API_KEY` 가운데 처음 있는 것을 `codeye up`이 `secrets/model.json`에 쓴다. 같은 키면 다시 쓰지 않는다.
- **모델을 찾는 순서**(설정 파일을 지정하지 않았을 때). `agent.model.name`, 서비스 계정의 OpenCode 설정(`~/.config/opencode/opencode.json`, 없으면 `opencode.jsonc`)의 `model` 가운데 그 공급자의 것, 아래의 기본값.

| 공급자 | 키 환경변수 | 기본 모델 |
|---|---|---|
| `openai` | `OPENAI_API_KEY` | `gpt-6.2-sol` |
| `anthropic` | `ANTHROPIC_API_KEY` | `claude-opus-5-5` |
| `opencode`(OpenCode Zen) | `OPENCODE_API_KEY` | `gpt-6.1-sol` |

- **모델이 없을 때.** `agent.model`이 없고 키도 없으면 모델 없이 시작한다. 키를 쓸 수 없거나, 이름을 정할 수 없거나, OpenCode를 찾지 못해도 같다. 정적 분석은 그대로 돈다.
- **도구를 쓸 수 있는 모델.** 단계의 대화는 도구가 필요하다. 도구 호출을 확인한 연결만 쓴다: OpenAI·Anthropic 키, 설정 파일에 등록한 모델 가운데 패키지가 `@ai-sdk/openai-compatible`·`@ai-sdk/openai`·`@ai-sdk/anthropic`인 것, 같은 공급자의 OpenCode 로그인. 키 파일의 OpenAI 호환 주소와 키가 필요 없는 모델은 `model_tools_not_verified`다. 자체 서빙 모델은 설정 파일에 등록해 쓴다.
- **effort.** OpenCode 설정의 모델 옵션으로 싣는다. 값을 받는지는 공급자가 정하고, 받지 않으면 호출이 실패한다. 다른 값으로 바꿔 보내지 않는다.

  | 연결 | 상위로 나가는 값 |
  |---|---|
  | OpenAI 키, `@ai-sdk/openai` | `reasoning.effort` |
  | `@ai-sdk/openai-compatible` | `reasoning_effort` |
  | Anthropic 키, `@ai-sdk/anthropic` | `output_config.effort` |
  | 그 밖 | 보내지 않는다. 대화 기록에 effort가 없다 |

- **오프라인 모드.** 운영자가 적은 주소(설정 파일의 `options.baseURL`, 키 파일의 `base_url`)로만 부르고, 환경변수의 키를 저장하지 않는다([오프라인 모드](OPERATIONS.md#오프라인-모드)).
- **CA.** `ca_bundle`이 있으면 OpenCode에 `NODE_EXTRA_CA_CERTS` 등으로 준다.
- **더 쓰지 않는 설정.** 다음은 읽고 무시한다. 남아 있으면 `codeye doctor`와 시작할 때의 글이 이름을 한 줄로 알린다([A241](decisions/stages.md#분석-단계)).
  - `agent.model`의 `relay_file`, `roles`, `explore`, `explore_budget`, `investigation_split`, `investigation_perspectives`, `repository_map`, `review_supplements`, `review_path`, `recheck_static_off`, `review_max_calls`, `review_parallel`, `review_request_bytes`, `review_output_tokens`. 같은 뜻의 `codeye agent` 플래그도 같다.
  - `relay_file`로만 모델에 닿던 설정은 모델 없이 시작하고, 무엇을 정해야 하는지 말한다. 다른 키로 대신 부르지 않는다.

### OpenCode 로그인 방식

`agent.model.opencode_login`은 대화가 모델 인증정보를 얻는 길을 정한다([A129](decisions/models.md#모델-연결과-호출)). OpenCode에 OAuth·SSO·구독으로 로그인한 계정을 그대로 쓸 수 있다.

| 값 | 인증정보 | OpenCode의 환경 |
|---|---|---|
| `managed`(기본) | 키 파일, `auth.json`의 API 키, 설정 파일의 키, 환경변수 키를 CODEYE가 읽어 싣는다 | 메시지마다 새로 만든 홈과 데이터 디렉터리. 서비스 계정의 로그인은 보이지 않는다 |
| `store` | 서비스 계정의 데이터 디렉터리(`<XDG_DATA_HOME>/opencode`, 기본 `~/.local/share`)의 로그인을 OpenCode가 직접 읽는다. CODEYE는 키를 읽지 않는다 | `XDG_DATA_HOME`만 그 디렉터리다. 홈, 설정, 상태, 캐시는 메시지마다 새로 만든다 |
| `home` | 서비스 계정의 홈에서 OpenCode가 자기 설정, 로그인, 플러그인을 평소처럼 읽는다. `agent.model.name`이 없으면 그 계정의 기본 모델을 쓴다 | `HOME`(Windows는 `USERPROFILE`)이 계정의 홈이다. `TMPDIR`만 새로 만든다 |

- `opencode_data_dir`은 `store`에서만 쓰는 절대 경로다. 비우면 서비스 계정의 `XDG_DATA_HOME`이다.
- `store`·`home`은 `credential_file`과 함께 쓰지 못한다. 설정 파일과는 쓸 수 있다. 그 파일의 주소, 패키지, 머리글은 읽고 `apiKey`만 읽지 않는다.
- 공유 디렉터리는 서비스 계정의 것이어야 하고, 작업 공간이나 보호 경로와 겹치면 안 된다(`opencode_data_overlaps_workspace`). 다른 문제는 `invalid_opencode_share`로 모델을 부르기 전에 거절한다.
- **`home`의 도구 차단.** 계정의 설정이 `build` 에이전트에 shell과 edit을 허용하면 플랫폼의 `permission: deny`를 이긴다. 그래서 `home`의 대화는 전용 에이전트 `codeye-review`를 정의하고 `--agent`로 고른다. 이 에이전트에는 `codeye_*` 도구만 있다(`TestLiveRequestedToolIsNotRunWithHomeLogin`).
- **`home`의 MCP 서버.** `~/.config/opencode/opencode.json`과 `opencode.jsonc`에 이름이 있는 서버(`mcp.<이름>`, `mcp.servers.<이름>`)를 끈다. 그 파일을 JSON으로 읽지 못하면 거절한다.
- **`home`에서 끄지 못하는 것.** 계정의 `plugin/`·`plugins/` 디렉터리의 플러그인은 실행된다. 플러그인이나 원격 설정이 더하는 MCP 서버도 끄지 못한다. 운영자가 자기 계정에 둔 코드이고, 분석하는 저장소는 바꿀 수 없다.
- **`home`의 도구 쓰기.** 공급자의 패키지가 확인된 것이거나(설정 파일 또는 계정의 OpenCode 설정에서 읽는다) 공급자 이름이 `openai`·`anthropic`일 때만 대화를 연다. 아니면 `model_tools_not_verified`다.
- 계정 설정의 `{env:이름}`은 빈 문자열이 된다. 환경변수로만 주는 키는 `home`에서 동작하지 않는다.
- CODEYE는 로그인을 갱신하거나 고치지 않는다. 만료된 로그인은 `model_auth_failed`로 끝난다. CODEYE가 읽지 않은 키는 출력에서 가리지 못한다.
- 갱신 토큰을 쓰는 로그인은 서비스와 운영자의 OpenCode가 같은 데이터베이스를 함께 고칠 수 있다. 두 OpenCode의 판이 다르면 데이터베이스를 읽지 못할 수 있다.
- 신뢰할 수 없는 사용자가 쓰는 설치는 `managed`를 쓴다.
- 노드는 `codeye agent --opencode-login store --opencode-data-dir ABSOLUTE_PATH` 또는 `--opencode-login home`으로 받는다.
- 설정을 바꾸지 않고 확인하려면 `codeye model probe --executable ABSOLUTE_PATH --model PROVIDER/MODEL --opencode-login home`을 쓴다. `store`는 `--opencode-login store`이고, 다른 데이터 디렉터리를 쓰려면 `--opencode-data-dir ABSOLUTE_PATH`를 더한다.

### 설정 파일의 등록 모델

OpenCode 설정 파일에 등록된 모델을 고른다. 1.x 형식(`provider`)과 2.x 형식(`providers`)의 JSON·JSONC를 모두 읽는다([A122](decisions/models.md#모델-연결과-호출)). 읽는 것은 연결에 필요한 항목뿐이다. 파일의 `mcp`, `lsp`, 플러그인, 에이전트, 명령, 권한, `capabilities.tools`는 읽지 않아 대화에 닿지 않는다.

| 2.x 항목 | 대화에 주는 것 |
|---|---|
| `providers.<ID>.package` | 같은 값. 번들된 공급자 패키지만 받는다 |
| `settings.baseURL`·`apiKey`·`headers`·타임아웃 | 같은 이름 |
| `models.<ID>.modelID`·`name`·`limit` | 같은 값 |
| `compatibility`의 키 | 같은 값 |
| `canonical`, 비어 있지 않은 `body`, `tls` 등 그 밖의 `settings`, 모델 `settings`, `type`이 `chat`이 아닌 것, `disabled: true` | 그 항목은 고를 수 없다(`opencode_config_invalid`) |

- `agent.model.name`을 비우면 파일의 기본 `model`을 쓴다. 같은 ID가 두 형식에 있으면 2.x 항목을 쓴다.
- 인증 파일을 함께 지정하면 그 파일의 공급자 키를 쓴다.
- `{file:…}`로 적은 키와 머리글은 읽을 때 풀고, 그 파일은 분석할 소스에서 보호한다. `{env:…}`로 적은 키는 읽지 못하므로 인증 파일을 함께 지정한다.
- **모델 이름.** `공급자/모델`이고 전체가 160자까지다. 모델 부분에는 한 칸씩의 공백, `:`, `@`, `+`, 둘째 `/`를 쓸 수 있다. `#`은 쓸 수 없고, 인증값처럼 생긴 이름은 거절한다(`model_name_invalid`). 규칙은 [`internal/modelid`](../internal/modelid) 한 곳에 있다.
- **모델 목록.** 관리 화면과 `GET /admin/opencode`의 `models`는 등록 모델의 이름만 싣는다. 키, 주소, 머리글은 싣지 않는다. 500개 또는 살핀 항목 5,000개에서 멈추고 `models_truncated`로 알린다.
- 시작할 때 고른 기본 설정 파일은 서비스가 도는 동안 바뀌지 않는다. 파일을 새로 두거나 바꾼 뒤에는 `codeye stop`과 `codeye up`으로 다시 시작한다.
- 자체 서빙 모델은 `@ai-sdk/openai-compatible` 공급자로 등록하고 `options.baseURL`에 주소를 적는다. 선언한 `limit.output`은 `max_completion_tokens`로 실리고, `compatibility.maxTokensField`를 `max_tokens`로 적으면 그 이름으로 실린다. 공급자 ID가 `openai`면 OpenCode가 상한을 지우므로 다른 ID를 쓴다.

### 연결 확인

`codeye model probe`, `codeye up`의 시작 확인, 관리 화면의 **연결 확인**은 같은 방법으로 모델에 묻는다. 비용이 드는 실제 요청이다. 단계와 같은 대화를 열어 덧셈 하나를 묻고, 답의 수를 본다.

- 설정 파일의 모델이면 `codeye model probe`와 `codeye up`은 한 번 더 묻는다. 관리 화면은 첫 질문만 한다. 플랫폼 도구로 파일 하나를 읽고 답하게 하고, 도구 서버가 받은 호출로 판정한다. 결과는 `tool_check`에 싣고 확인의 성공과 종료 코드를 바꾸지 않는다.

  | `tool_check.status` | 뜻 |
  |---|---|
  | `verified` | 도구를 부르고 답했다 |
  | `no_tool_call` | 답은 했지만 도구를 부르지 않았다. 이 모델로는 단계가 기록을 남기지 못한다 |
  | `failed` | 호출이 실패했다. 이유가 함께 있다 |
  | `unsupported` | 이 연결로는 도구를 줄 수 없다. 규칙이 함께 있다 |
  | `not_checked` | 시간 안에 끝나지 않았다 |

- 실패하면 어디에서 멈췄는지(`configuration`, `credential`, `opencode`, `request`, `output`)와 이유 코드를 보인다. 공급자 때문이면 HTTP 상태와 오류 종류를 함께 보인다. `codeye model probe`는 종료 코드 1이고, 서비스와 분석은 그대로 돈다.
- `codeye up`은 모델 설정이 마지막 확인과 다를 때 한 번 확인하고 결과를 `<state_dir>/run/model-probe.json`에 둔다. 이 파일에는 키에서 나온 값이 없다.
- `codeye model probe --executable ABSOLUTE_PATH --model PROVIDER/MODEL [--opencode-config-file PATH] [--credential-file PATH | --opencode-login store|home [--opencode-data-dir PATH]]`는 서비스 설정 대신 준 값으로 확인한다. 연결을 정하는 옵션은 `--executable`과 `--model`이 함께 있어야 한다. 빠지면 모델을 부르지 않고 종료 코드 2로 알린다.

## 이전 보고서의 모델 검토

이전 방식의 분석이 만든 보고서에는 역할별 모델 검토의 결과가 있다. 그 보고서를 읽는 법은 [보고서](REPORT.md)의 [AI 검토 상태](REPORT.md#ai-검토-상태), [직접 검토](REPORT.md#직접-검토), [모델 직접 읽기](REPORT.md#모델-직접-읽기)에 있다. 저장된 보고서를 읽는 자료형은 [`internal/worker/review/record`](../internal/worker/review/record)에 있다. 그 검토가 어떻게 동작했는지는 [v0.2.11의 모델 검토 문서](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/REVIEW.md)에 있다.
