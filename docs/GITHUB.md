# GitHub.com·GHES 연결

승인된 호스트의 공개 저장소와 PR은 익명으로 읽을 수 있다. 비공개 저장소와 그 PR을 읽거나 결과 댓글을 게시할 때는 호스트별 플랫폼 GitHub 계정을 쓴다. 플랫폼 계정이 볼 수 없는 자기 저장소는 프로젝트 소유자가 계정 화면에 저장한 개인 토큰으로 읽을 수 있다([개인 토큰](#개인-토큰)). CODEYE 웹 계정은 프로젝트의 열람·실행 권한을 정한다.

**차례**: [저장소 등록](#저장소-등록) · [플랫폼 GitHub 계정](#플랫폼-github-계정) · [개인 토큰](#개인-토큰) · [권한 확인](#권한-확인) · [pull request 분석](#pull-request-분석) · [결과 댓글](#결과-댓글) · [변경 줄 댓글](#변경-줄-댓글) · [발견에서 이슈 만들기](#발견에서-이슈-만들기) · [저장소 웹훅](#저장소-웹훅) · [범위](#범위) · [다중 사용자 설치 (설계 계약)](#다중-사용자-설치-설계-계약)

## 저장소 등록

첫 화면 맨 위 입력란에 HTTPS 저장소·브랜치·PR 주소를 넣고 **분석**을 누른다. `git`이 설치되어 있어야 한다. GitHub.com은 온라인 설치에서 기본으로 승인된다. GHES는 관리자가 **관리 > Git 공급자 > 호스트 추가**에서 승인하거나 서비스 설정 `git_hosts`에 적는다. [서비스 설정](OPERATIONS.md#서비스-설정-파일)

```sh
codeye up https://github.com/OWNER/REPO                # 기본 브랜치
codeye up https://github.com/OWNER/REPO/tree/release   # 지정한 브랜치
codeye up https://github.com/OWNER/REPO/pull/123       # pull request
```

일반 분석은 워커가 저장소를 가져오는 시점에 커밋을 고정한다. 브랜치를 비워 두면 당시의 기본 브랜치를 사용한다. URL에는 사용자 이름·토큰과 같은 인증정보, query, fragment를 넣을 수 없다. 승인된 HTTPS 주소만 사용하고 리다이렉트는 따르지 않는다. 워커는 임시 bare 저장소에서 Git 객체를 읽어 분석 사본을 만들며 `.git`·hooks·Git 필터를 사용하지 않는다. [소스 확보와 스냅샷](ARCHITECTURE.md#git-확보)

별도로 실행한 노드에서는 `codeye provider add --kind github --host github.com`처럼 공급자를 등록하고 `codeye agent`에 `--git /abs/git --git-host github.com`을 준다. GHES 공급자는 `--kind ghes --host HOST`를 쓴다. 기본 API 주소는 GitHub.com에서 `https://api.github.com`, GHES에서 `https://HOST/api/v3`이다. [서버·노드 배포](OPERATIONS.md#서버노드-배포)

## 플랫폼 GitHub 계정

1. 플랫폼 계정에 대상 저장소 내용과 PR의 읽기 권한을 준다. 결과 댓글을 게시하려면 댓글 쓰기 권한도, 발견에서 이슈를 만들려면 이슈 쓰기 권한(fine-grained 토큰의 Issues: Read and write, classic 토큰의 `repo` 또는 공개 저장소의 `public_repo`)도 준다.
2. 토큰을 서비스에 준다. 두 방법 중 하나다.
   - **화면에서 저장(가장 쉬운 방법).** 서비스 설정의 `git_hosts`에 호스트(기본 `github.com`)가 있으면, 관리자가 웹의 **관리 > Git 공급자 > 플랫폼 GitHub 인증정보**에서 그 호스트의 입력란에 토큰을 붙여 넣고 **저장하고 확인**을 누른다.
     - 서비스는 먼저 그 호스트의 API에 `GET /user`를 보내 토큰의 계정을 확인하고, 계정을 알려 줄 때만 저장한다.
     - 설정 파일 수정, 환경변수, 재시작이 필요 없고 다음 분석부터 쓴다.
     - 토큰은 저장한 뒤 화면에 다시 나오지 않는다. 관리자가 저장한 토큰은 **지우기**로 지운다.
     - GitHub가 토큰을 거부하면(401) 저장하지 않는다. GitHub에 닿지 못하면 확인하지 못한 토큰을 저장하지 않고 그렇게 알린다.
     - GHES 호스트는 `git_hosts`에 있고 서비스 시작이 그 provider를 등록해 두어야 한다.
   - **설정으로 공급.** 서비스 설정의 `git_hosts`에 호스트를, `github.token_env`에 호스트별 토큰을 전달할 환경변수 이름을 적는다. 토큰 값은 해당 환경변수에 공급하고 `codeye up` 또는 `codeye start`를 실행한다. 온라인 설치의 예시다.

   ```json
   {
     "schema_version": "0.1",
     "git_hosts": ["github.com", "git.example.test"],
     "github": {
       "token_env": {
         "github.com": "CODEYE_PLATFORM_GITHUB_TOKEN",
         "git.example.test": "CODEYE_PLATFORM_GHES_TOKEN"
       }
     }
   }
   ```

   systemd 사용자 서비스(`codeye service install`)는 셸의 환경변수를 받지 않는다. 이 경우 `token_env` 대신 `token_file`을 쓴다. 토큰만 담은 파일을 서비스 계정이 만들고 group·other의 접근을 막는다(`chmod 600`). group·other가 읽을 수 있으면 CODEYE는 그 파일을 거부하고 고치는 명령을 알려 준다. 토큰은 출력·로그·`status`에 나오지 않는다.

   ```json
   {
     "schema_version": "0.1",
     "git_hosts": ["github.com"],
     "github": {"token_file": {"github.com": "/home/user/.config/codeye/github-token"}}
   }
   ```

   **설정이 화면보다 우선한다.** 시작이 `token_env`·`token_file`로 토큰을 받으면 그 값이 관리자가 화면에서 저장한 토큰을 대신한다. 설정에 출처가 없거나 그 출처가 비어 있으면(변수가 비었거나 파일이 없거나 읽을 수 없음) 저장한 토큰이 그대로 남고 이번 시작에 `GET /user`로 다시 확인한다. 화면은 설정에 출처가 있는 호스트에 이 사실을 한 줄로 알린다.

3. 시작 출력이나 **도구** 화면에서 호스트와 플랫폼 계정 이름을 확인한다.
   - `codeye status`와 `codeye doctor --config`는 호스트별 인증정보 상태를 보인다. 값은 보이지 않는다. `configured`는 저장됨, `missing`은 토큰 출처는 있으나 저장된 것이 없음, `unreadable`은 저장된 파일이나 토큰 파일을 읽을 수 없음이다.
   - 관리자는 웹의 **관리 > Git 공급자 > 플랫폼 GitHub 인증정보**에서 같은 상태와 사유, 마지막 확인(서비스 시작이나 관리자가 저장된 토큰으로 보낸 `GET /user`의 결과·시각·주체)을 본다. **다시 확인**은 같은 요청을 한 번 더 보내고(호스트마다 1분에 한 번) 인증정보 파일은 바꾸지 않는다.
   - 토큰의 scope와 저장소별 권한은 같은 화면의 **권한 확인**에서 본다([권한 확인](#권한-확인)).
   - 토큰을 바꿀 때는 시작 환경의 값을 교체하고 다시 시작 명령을 실행한다.
   - 설치의 플랫폼 토큰 사용을 끄려면 `github.enabled: false`를 설정한다.

서비스는 시작 시 호스트별 `GET /user`로 계정을 확인한다. 401로 거부된 토큰은 저장하지 않는다(관리자가 저장한 토큰도 시작의 확인에서 거부되면 지운다. GitHub에 닿지 못했다면 확인하지 않은 채 남긴다). 인증이 필요한 소스에서 읽기 권한을 확인하지 못하면 `source_auth_required`, 연결에 실패하면 `source_unreachable`이 보고된다. `GH_TOKEN`·`GITHUB_TOKEN`은 설정에 지정한 경우에만 사용하며 `gh` 로그인은 사용하지 않는다. 단일 객체 형식의 이전 사용자별 토큰 파일은 읽지 않으며, 그 사용자가 [개인 토큰](#개인-토큰)을 저장하면 새 형식으로 바뀐다.

워커는 토큰 파일의 경로만 받고 소스를 가져올 때마다 읽어 해당 호스트의 HTTPS 요청 header로만 보낸다.

- header는 git 환경변수(`GIT_CONFIG_COUNT`의 `http.https://<호스트>/.extraHeader`)로 가서 URL·argv·작업 사본에 남지 않는다. 분석기와 모델은 토큰을 받지 않는다.
- 토큰은 `<state_dir>/secrets/github-platform.json`(권한 `0600`)에 저장된다. 이 파일은 컨트롤러와 에이전트가 읽는 사본이며 재부팅 뒤의 유일한 사본일 수 있다.
- 그래서 이번 시작에 설정이 준 토큰이 없으면(변수가 비었거나 `token_file`이 없거나 읽을 수 없거나 group·other가 읽을 수 있음) 이전 시작이 저장한 그 호스트의 항목을 그대로 두고 `no token on this start … keeping the credential stored by an earlier start, not checked now`를 출력한다.
- 관리자가 저장한 항목은 이 경우에도 `GET /user`로 다시 확인한다. 그 외의 유지한 항목에는 `unchecked` 표지가 붙고 `status`·`doctor`가 `stored_unchecked`(`no_token_last_start`)로 보인다.
- 토큰 파일이 문제면 저장된 항목이 있어도 `token_file=token_file_mode` 같은 값으로 따로 보인다.
- 유지한 토큰은 이번에 확인하지 않으므로 폐기됐다면 인증이 필요한 소스에서 `source_auth_required`가 보고된다.

**저장된 인증정보를 없애려면** 관리자가 화면에서 저장한 토큰은 **지우기**로 지운다. 설정이 준 토큰은 설정에서 그 호스트의 `token_env`·`token_file` 항목을 지우거나 `git_hosts`에서 호스트를 빼거나 `github.enabled: false`로 두고 `codeye up`·`start`를 다시 실행한다.

- 변수만 비우거나 토큰 파일만 지우는 것으로는 없어지지 않는다(저장된 사본이 남는다).
- 거부된 토큰(401)은 저장하지 않고 저장돼 있던 항목도 지운다.
- 환경변수의 토큰이 거부되거나 형식이 틀리면 `token_file`로 넘어가지 않고 그 사유로 끝난다.
- 저장된 파일을 읽을 수 없을 때는 파일을 건드리지 않고 알리기만 한다(화면의 저장도 거부한다).
- 저장 항목의 `source` 필드는 설정이 준 토큰이면 `platform`, 화면에서 저장했으면 `administrator`다. 필드를 모르는 이전 바이너리는 둘을 같게 읽어 파일을 그대로 쓸 수 있다. 다만 그 바이너리의 시작은 설정에 출처가 없는 호스트의 항목을 지우며, 관리자가 저장한 것도 지운다. 이전 바이너리로 되돌릴 때는 화면에서 저장한 토큰을 설정으로 옮긴다.
- `token_file`은 일반 파일이어야 한다(링크·디렉터리·파이프는 거부).
- `token_env`에는 변수 **이름**만 적는다. 토큰처럼 보이는 값(`ghp_…`, `github_pat_…` 등)이나 64자보다 긴 값은 설정 검증이 값을 되풀이하지 않고 거부한다.
- 복원했다면 시작 환경에서 다시 공급한다.

## 개인 토큰

플랫폼 계정에 읽기를 줄 수 없는 자기 저장소(개인 GitHub 계정의 비공개 저장소 등)는 프로젝트 소유자의 개인 접근 토큰으로 읽는다. 선택이며, 저장하지 않으면 플랫폼 토큰(없으면 익명)으로 읽는다. 결정은 [A128](DECISIONS.md#계정과-권한)이다.

**저장.** 웹의 계정 화면 **Git 접근 토큰**에서 호스트(설정의 `git_hosts`)마다 토큰을 붙여 넣고 **저장하고 확인**을 누른다.

- 플랫폼 토큰과 같은 확인(그 호스트 API에 `GET /user`)이 계정을 알려 줄 때만 저장한다. 거부(401)·권한 없음·한도 소진·GitHub에 닿지 못함은 아무것도 저장하지 않는다.
- 화면은 상태(`none` 없음, `valid` 저장됨, `rejected` 거부됨, `unavailable` 읽을 수 없음)와 토큰이 답한 GitHub 계정, 토큰 글자의 형식으로 본 종류(classic·fine-grained)를 보인다. 토큰은 다시 보이지 않는다.
- 저장과 **다시 확인**은 같은 `GET /user`를 보내고 사용자·호스트마다 1분에 한 번이다(거부된 저장도 센다). **지우기**는 파일의 항목과 DB 행을 함께 지운다. 지우면 그 호스트의 소유 프로젝트는 플랫폼 토큰으로 돌아간다. `git_hosts`에서 빠진 호스트의 토큰도 지울 수 있다.
- 서비스의 에이전트가 지금 개인 토큰을 쓸 수 없으면(표시가 없거나 응답이 끊김) 토큰을 저장한 사용자의 화면에 한 줄로 알린다. 그동안 개인 토큰으로 읽는 분석은 기다린다.
- 토큰에는 저장소 내용 읽기만 있으면 된다(fine-grained 토큰의 Contents: Read와 Metadata, PR 분석은 Pull requests: Read. classic 토큰은 `repo`).

**어디에 쓰는가.**

- 그 사용자가 **소유한** 프로젝트의, 등록된 저장소에서만 쓴다. 소스 가져오기와 읽기 전용 GitHub 조회(PR 번호의 고정, 웹훅이 받은 PR과 멘션 작성자의 저장소 권한 조회)다. PR 결과 댓글·줄 댓글·이슈를 쓰는 계정과 멘션으로 부르는 계정은 언제나 플랫폼 계정이다.
- 누가 실행을 시작했든 소유자의 토큰이다. 구성원이 시작한 실행, 예약, 웹훅이 모두 같다. 구성원 화면과 프로젝트 정보에는 "이 프로젝트는 소유자 계정의 토큰으로 소스를 읽습니다"만 보이고 소유자의 GitHub 계정은 보이지 않는다.
- 소유자가 아닌 사람은 Git 프로젝트의 저장소 주소나 호스트를 바꿀 수 없다. 구성원이 같은 URL을 등록하면 그 사람의 새 프로젝트가 되고, 그 프로젝트는 그 사람의 토큰(없으면 플랫폼 토큰)으로 읽는다. 구성원은 등록된 저장소 안에서 브랜치와 PR을 고를 수 있다.
- 소유자는 실행을 맡길 때마다 다시 읽는다. 소유권을 바꾸는 경로는 없다. 그런 경로가 생기면 그때의 소유자 토큰을 쓴다.

**순서와 실패.** 개인 토큰, 플랫폼 토큰, 익명 순서다. 개인 토큰이 있는 프로젝트는 그 토큰이 실패해도 플랫폼 토큰으로 다시 읽지 않는다.

| 사유 | 뜻 |
|---|---|
| `git_personal_token_rejected` | Git 호스트가 토큰을 거부했다(401류). 저장된 상태가 `rejected`가 된다 |
| `git_personal_token_no_access` | 토큰은 받아들여졌지만 그 계정에 저장소가 보이지 않는다(not found·403). 상태는 바꾸지 않는다 |
| `git_personal_token_unavailable` | 서비스가 토큰 파일의 항목을 읽지 못했다(복원 뒤 등) |
| `git_personal_token_owner_disabled` | 소유자 계정이 비활성이다. 그 토큰은 쓰지 않는다 |
| `personal_token_not_available_on_node` | 개인 토큰 작업이 서비스 머신이 아닌 노드에 닿았다(보통은 배정이 막는다). 대기 사유로는 서비스 에이전트가 없거나 응답이 끊겨 기다리는 중이다 |

- PR을 고정하는 요청은 같은 경우에 422 `GIT_PERSONAL_TOKEN_REJECTED`, 409 `GIT_PERSONAL_TOKEN_UNAVAILABLE`·`GIT_PERSONAL_TOKEN_OWNER_DISABLED`로 답한다.
- 실행 화면과 보고서의 원천 정보는 쓴 인증정보(또는 쓰려 한 인증정보)의 종류와 호스트를 보인다. 종류는 `personal`·`platform`·`none`이고, 서비스 에이전트가 아닌 노드가 가져왔으면 `unknown`이다.
- 서비스 에이전트가 그 토큰으로 다시 가져오는 데 성공하면 `rejected`는 `valid`로 돌아간다. 되돌아가는 길은 토큰을 다시 저장하거나 지우는 것이다.
- 계정 이름은 소유자 자신의 계정 화면에만 있다.
- 비활성 소유자의 토큰은 관리자가 지울 수 있다(`POST /admin/users/{id}/git-credentials/remove`). 관리자는 토큰을 읽지 못하고 호스트별 저장 수만 본다.

**저장과 전달.**

- 토큰은 `<state_dir>/secrets/github-users/<user_id>.json`에 호스트별로 둔다. 디렉터리는 `0700`, 파일은 `0600`이고 원자적으로 쓴다. 항목 형식은 플랫폼 파일과 같고 `source: "personal"`이다. DB `user_git_credentials`에는 호스트·계정·종류·상태·확인 시각만 있다.
- 이 디렉터리는 서비스가 띄운 에이전트만 받는다(`--git-user-credential-dir`).
- 배정은 개인 토큰이 필요한 새 Git 가져오기를 서비스의 에이전트로 표시된 노드(`nodes.service_agent`)에만 준다. 노드가 스스로 알리는 능력만으로는 받지 못한다. 다른 노드만 있으면 실행은 `personal_token_not_available_on_node`로 기다린다.
- `codeye up`·`start`는 시작마다 이 표시를 붙인다. 에이전트가 새 노드 ID로 등록했으면 표시를 그 노드로 옮긴다. 붙이지 못하면 시작 출력이 이유를 한 줄로 알린다.
- 노드 프로토콜의 작업에는 종류와 소유자 ID만 있고 토큰은 없다. 워커는 작업마다 그 소유자의 파일 경로를 받아 가져올 때 그 호스트 항목 하나만 읽고, 플랫폼 토큰과 같은 git 환경변수 header로 보낸다.
- 백업은 비밀을 담지 않는다. 복원한 서비스에서는 상태가 `unavailable`로 보이고 사용자가 토큰을 다시 저장한다.

## 권한 확인

관리자는 **관리 > Git 공급자 > 플랫폼 GitHub 인증정보**의 **권한 확인**에서 호스트와 저장소(`OWNER/REPO`, 비우면 토큰만)를 골라 플랫폼 계정이 그 저장소에서 CODEYE의 기능을 쓸 수 있는지 본다. 실행이나 단추를 누르기 전에 무엇이 막힐지 알기 위한 화면이며, 결과는 실행을 막지 않는다. API는 `GET /api/v1/admin/github-credentials/permissions?host=…&repository=…`이다. [API](API.md#계정과-관리자)

프로젝트의 소유자와 관리 담당은 프로젝트의 **설정** 탭에서 자기 저장소를 확인한다([프로젝트의 권한 확인](#프로젝트의-권한-확인)).

| 권한 | CODEYE가 하는 일 | 없으면 | 주는 곳 |
| --- | --- | --- | --- |
| `read_repository` | 저장소 정보 읽기(`GET /repos/{owner}/{repo}`) | 이 저장소를 분석할 수 없다 | 저장소 접근(fine-grained: 저장소 선택과 Metadata) |
| `read_contents` | 분석할 코드 가져오기 | 코드를 가져와 분석할 수 없다 | classic `repo`(공개 저장소는 scope 없이도), fine-grained Contents: Read |
| `read_pull_requests` | PR 분석의 PR·변경 파일 읽기 | PR 분석을 요청할 수 없다 | classic `repo`, fine-grained Pull requests: Read |
| `write_pull_request_comments` | PR 결과 댓글 쓰기·고치기, 변경 줄 댓글(검토) 만들기 | PR에 결과 댓글과 변경 줄 댓글을 남길 수 없다 | classic `repo`(공개 저장소는 `public_repo`), fine-grained Issues 또는 Pull requests: Read and write(변경 줄 댓글은 Pull requests: Read and write) |
| `write_issues` | 발견에서 이슈 만들기 | 발견에서 GitHub 이슈를 만들 수 없다 | classic `repo`(공개 저장소는 `public_repo`), fine-grained Issues: Read and write, 저장소의 Issues 켜기 |
| `read_collaborator_permission` | 웹훅 멘션 작성자의 저장소 권한 조회 | PR 댓글 멘션으로 분석을 요청할 수 없다 | classic `repo`, fine-grained Metadata |

권한마다 상태와 사유가 있다.

| 상태 | 뜻 |
|---|---|
| `granted` | 가능 |
| `missing` | 쓸 토큰이 없거나 GitHub가 막는다고 분명히 알려 줌 |
| `unknown` | GitHub가 알려 주지 않아 모름 |
| `not_checked` | 확인이 그 전에 멈춤 |

`unknown`과 `not_checked`는 가능으로 보이지 않는다. 사유는 그 상태를 정한 사실이다. 예: `classic_scope_missing`, `issues_disabled`, `github_forbidden`, `token_permissions_not_exposed`, `github_rate_limited`. 토큰 종류는 GitHub의 응답으로 정하고 토큰 글자로 추측하지 않는다.

**확인하는 방법.** CODEYE는 **쓰기로 시험하지 않는다**. 시험 댓글·시험 이슈를 만들지 않고 GET 요청만 보낸다.

1. `GET /user`로 계정과 토큰 종류를 본다.
   - 응답의 `X-OAuth-Scopes` 헤더가 scope를 하나 이상 나열하면 classic 토큰이고 그 값이 scope 목록이다.
   - 헤더가 없거나 비어 있으면 scope로 판단하지 않고 `other`로 둔다. 비어 있는 헤더가 "scope 없음"을 뜻한다는 GitHub 문서를 찾지 못했으므로, 잘못 `missing`으로 단추를 감추지 않으려는 것이다.
   - 403이면 GitHub App 설치 토큰인지 보려고 `GET /installation/repositories`를 읽는다. 설치에 저장소가 없으면 두 쓰기 권한이 `missing`(`installation_excludes_repository`)이다. 읽기는 아래 요청으로 GitHub에 묻는다. 공개 저장소는 읽을 수 있기 때문이다.
2. 저장소를 주면 다음을 차례로 보낸다.
   - `GET /repos/{owner}/{repo}`: 비공개 여부, 보관, Issues 켜짐
   - `GET …/commits?per_page=1`
   - `GET …/pulls?state=all&per_page=1`
   - `GET …/issues?state=all&per_page=1`: Issues가 켜져 있을 때
   - `GET …/collaborators/{계정}/permission`

   읽기가 성공하면 그 권한은 `granted`, 403·404이면 `missing`이다. 저장소 자체를 읽지 못하면(403·404) 모든 권한이 `missing`이다. 빈 저장소의 commits(409)는 `unknown`(`repository_empty`)이다.
3. 쓰기 권한은 시험하지 않고 다음 순서로 정한다.
   1. 저장된 토큰이 없으면 저장소를 읽었는지와 상관없이 `missing`(`no_credential`)이다. `read_collaborator_permission`도 같다.
   2. 보관된 저장소는 `missing`(`repository_archived`)이다.
   3. Issues가 꺼진 저장소의 `write_issues`는 `missing`(`issues_disabled`)이다.
   4. 이슈 목록 읽기가 거부되면 `write_issues`가 `missing`이다.
   5. PR 목록과 이슈 목록이 모두 거부되면 `write_pull_request_comments`가 `missing`이다.
   6. 그 밖에 classic 토큰은 `repo`가 있거나 공개 저장소에 `public_repo`가 있으면 `granted`(`classic_scope`), 아니면 `missing`(`classic_scope_missing`)이다.
   7. classic이 아닌 토큰은 `unknown`(`token_permissions_not_exposed`)이다.
4. 어느 요청이든 401이면 남은 요청을 보내지 않고 나머지 권한이 `missing`(`token_refused`)이다. rate limit, 연결 실패·시간 초과(확인 전체 20초)를 만나면 남은 요청을 보내지 않고 나머지 권한을 `not_checked`와 그 사유로 둔다.

결과는 저장하지 않는다(그때의 사실이라 DB에 두면 말없이 낡는다). 같은 호스트·저장소·토큰의 결과를 controller 프로세스마다 30초 동안 다시 쓰고, 동시에 들어온 같은 확인은 하나만 GitHub에 묻는다. controller가 여럿이면 각자 묻는다(공유 상태를 두지 않는다). 화면과 API의 `checked_at`이 GitHub에 물은 시각이다. 연결 실패·시간 초과로 멈춘 확인은 다시 쓰지 않고 다음 확인이 GitHub에 다시 묻는다. 토큰과 그 일부는 응답·로그·감사 어디에도 없다. 아무것도 바꾸지 않는 확인이라 감사하지 않는다.

**발견의 이슈 단추.** 이슈를 만들 수 있는 사용자가 발견 카드의 **GitHub 이슈 만들기**를 펼치면 같은 확인(10초 제한, 같은 30초 재사용)으로 `write_issues`를 본다. `missing`이면 단추 대신 이유를 보이고(이슈 쓰기 권한 없음, 저장소의 이슈 꺼짐, 보관된 저장소, 저장소 없음, 토큰 거부), `unknown`·`not_checked`이면 단추를 그대로 두고 확인하지 못했다는 말을 덧붙인다. 그때는 GitHub가 만들 때 판단한다. viewer의 카드는 GitHub에 묻지 않는다.

**GitHub 문서의 사실과 추론.** 다음은 GitHub REST 문서에 적힌 동작이다. 참고한 문서:

- [OAuth app scope](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/scopes-for-oauth-apps)
- [fine-grained 토큰에 필요한 권한](https://docs.github.com/en/rest/authentication/permissions-required-for-fine-grained-personal-access-tokens)
- [이슈 만들기](https://docs.github.com/en/rest/issues/issues#create-an-issue)
- [REST 문제 해결](https://docs.github.com/en/rest/using-the-rest-api/troubleshooting-the-rest-api)
- [App 설치](https://docs.github.com/en/rest/apps/installations#list-repositories-accessible-to-the-app-installation)

문서에 적힌 내용:

- `X-OAuth-Scopes`는 토큰이 가진 scope를 나열한다.
- `repo`는 공개·비공개 저장소의 읽기·쓰기를, `public_repo`는 공개 저장소의 읽기·쓰기를 준다.
- pull 권한이 있으면 이슈를 만들 수 있고 Issues가 꺼진 저장소는 410이다.
- fine-grained 토큰의 이슈 만들기는 Issues 쓰기, 댓글 쓰기·고치기는 Issues 또는 Pull requests 쓰기, PR 목록·파일은 Pull requests 읽기, commits는 Contents 읽기, 저장소 정보와 협업자 권한 조회는 Metadata 읽기가 필요하다.
- `X-Accepted-GitHub-Permissions`는 엔드포인트에 필요한 권한을 알려 줄 뿐 토큰이 가진 권한은 알려 주지 않는다.
- 권한이 모자란 토큰은 "Resource not accessible by …"로 거부되고, 볼 수 없는 비공개 자원은 404다.
- `GET /app`과 `GET /repos/{owner}/{repo}/installation`은 App의 JWT가 있어야 하고, 설치의 저장소 목록은 `total_count`·`repositories`·`repository_selection`을 준다.

다음은 추론이다.

- fine-grained 토큰의 응답에는 `X-OAuth-Scopes`가 없거나 비어 있다(그래서 비어 있는 헤더도 classic으로 보지 않는다).
- 설치 토큰은 설치하지 않은 공개 저장소를 읽을 수 있다.
- GitHub 문서에서 토큰이 자기 fine-grained 권한을 읽는 REST 경로를 찾지 못했다. 그래서 `unknown`이다.
- 읽기 접근이 있는 classic 토큰 계정은 PR 대화에 댓글을 쓸 수 있다(문서는 댓글 작성자 조건을 적지 않는다).
- 설치 토큰은 `GET /user`가 403이다.
- 분석의 Git 가져오기는 commits API와 같은 Contents 읽기로 허용된다.
- 빈 저장소의 commits는 409다.
- GHES는 같은 REST 계약을 쓴다.

**한계.**

- 확인은 그 시점의 사실이다. 권한을 바꾸면 30초 뒤 다시 확인한다.
- 잠긴 PR 대화, 저장소의 상호작용 제한, 조직의 SSO 승인처럼 요청마다 다른 거부는 미리 알 수 없다. 그때는 그 기능이 사유를 보인다.
- fine-grained 토큰과 설치 토큰의 쓰기 권한은 GitHub가 알려 주지 않아 `unknown`이다.
- CODEYE는 GitHub App 자격증명(App 키·JWT)을 갖지 않으므로 App의 설치 권한 목록(`permissions`)은 읽지 않는다.
- 설치 토큰을 플랫폼 토큰으로 넣은 경우에만 설치가 덮는 저장소를 보인다. `all`·`selected`와 확인한 저장소의 포함 여부다.
- 설치 토큰은 1시간 뒤 만료되므로 플랫폼 토큰으로 오래 쓸 수 없다.
- SARIF는 파일로 내보내기만 하고 code scanning에 올리지 않으므로 그 권한은 확인하지 않는다.

### 프로젝트의 권한 확인

프로젝트의 **설정** 탭 **GitHub 권한**에서 **권한 확인**을 누르면 그 프로젝트의 저장소를 같은 방법으로 확인한다. 화면을 여는 것만으로는 GitHub에 묻지 않는다. 폴더 프로젝트에는 이 자리가 없다. API는 `GET /api/v1/projects/{id}/github-permissions`이다. [API](API.md#프로젝트의-github-권한)

권한마다 그 일을 실제로 하는 인증정보로 확인하고, 어느 쪽인지 `credential`에 적는다.

| 권한 | 확인에 쓰는 인증정보 |
|---|---|
| `read_repository`, `read_contents`, `read_pull_requests` | 소스를 읽는 인증정보다. 소유자의 개인 토큰이 있으면 `personal`, 없으면 `platform`, 둘 다 없으면 `none`(익명)이다 |
| `write_pull_request_comments`, `write_issues` | 언제나 플랫폼 토큰이다. 없으면 `none`이고 `missing`(`no_credential`)이다 |
| `read_collaborator_permission` | 소스를 읽는 인증정보다. 멘션은 플랫폼 계정을 부르는 것이라, 플랫폼 토큰이 없으면 댓글과 이슈처럼 `none`이고 `missing`(`no_credential`)이다 |

- 개인 토큰을 쓸 수 없으면 그 토큰이 하는 읽기는 `missing`이고 사유는 `git_personal_token_unavailable`이나 `git_personal_token_owner_disabled`다. 분석과 같이 플랫폼 토큰으로 바꿔 확인하지 않는다.
- 서비스가 플랫폼 인증정보 파일을 읽지 못하면 플랫폼 토큰이 하는 일과 멘션은 `not_checked`(`credential_file_unreadable`)다.
- 호스트와 저장소는 프로젝트에서만 읽는다. 요청으로 다른 저장소를 넣을 수 없다.
- GitHub 저장소가 아니거나 그 호스트의 GitHub API를 쓸 수 없으면(오프라인 정책 포함) GitHub에 묻지 않고 `issue_not_github_repository`로 답한다.
- scope, 토큰 종류, 계정 이름은 답에 없다. 플랫폼 토큰은 관리자가 **관리 > Git 공급자**에서, 개인 토큰은 소유자가 계정 화면의 **Git 접근 토큰**에서 바꾼다. [결정 A249](DECISIONS.md#계정과-권한)

## pull request 분석

`https://github.com/OWNER/REPO/pull/123`과 `/files`가 붙은 브라우저 주소를 모두 쓸 수 있다. 저장소의 프로젝트에 PR 분석을 요청하며 없으면 프로젝트를 등록한다. 예약은 브랜치 분석에 사용한다.

- 요청할 때 base·head SHA와 변경 파일을 고정한다. PR 목록은 최대 3,000개이며 목록이 잘리면 표시한다. 워커는 base 저장소의 `refs/pull/N/head`에서 고정한 커밋을 확인한다. ref가 움직이면 고정한 SHA를 직접 가져오고 확보할 수 없으면 실패 사유를 남긴다.
- 보고서는 이 PR의 문제와 변경 밖에서 찾은 문제를 나눈다. [단계로 분석한 PR의 보고서](REPORT.md#pull-request를-단계로-분석한-보고서)
- 워커는 base 커밋도 가져와 merge base부터 head까지의 변경을 Git으로 계산한다. 변경은 파일과 바뀐 줄의 범위다. 계산하지 못하면 이유를 보고서에 남기고, GitHub이 알려 준 파일 전체를 바뀐 것으로 본다.
- 첫 화면, `codeye up`, 웹훅이 만드는 분석은 모두 같다. [열세 단계](REQUIREMENTS.md#분석-단계)를 거치고, 단계마다 바뀐 것과 관련된 것만 본다. 무엇이 관련되는지는 플랫폼이 변경에서 계산한다([pull request의 범위](EXECUTION.md#pull-request의-범위)).
  - 모델은 바뀐 파일과 줄의 목록을 받고 저장소를 직접 읽는다. 지운 줄과 PR 제목·설명은 모델에 보내지 않는다.
  - 저장소 설정은 기준 커밋의 것을 쓰고, 바뀌기 전 파일의 비밀정보 검사도 같은 방식으로 한다.
  - 포크에서 온 PR은 빌드·실행 준비, 테스트, 앱 실행·QA, 부하 테스트가 이유와 할 일을 적은 못 함으로 남고 나머지 단계는 그대로 한다.
- 새 커밋을 push한 뒤 같은 주소로 다시 분석하면 새 head를 고정한다. 비교 기준은 같은 PR의 이전 실행이다. 수동으로 요청한 포크 PR도 base 저장소의 PR ref를 통해 분석한다. 소유자가 등록한 Git 프로젝트는 저장소 코드 실행이 기본으로 켜져 있다. 같은 저장소 안의 PR head는 그 선택을 따르고, 포크에서 온 PR head(GitHub가 head 저장소를 주지 않는 경우 포함)는 선택과 관계없이 저장소 코드를 실행하지 않으며 사유 `repository_code_from_fork`를 남긴다. 관리자가 아닌 사용자가 시작한 run은 관리자 스위치가 함께 허용해야 한다. [프로젝트별 분석 선택](GUIDE.md#프로젝트별-분석-선택)

읽을 수 없는 PR과 토큰 거부, 권한 부족, rate limit, API 연결 실패는 요청 결과의 사유에서 확인한다. [PR API](API.md#pull-request-run)

## 결과 댓글

- **켜기**는 PR 주소를 입력한 뒤 **고급 > pull request에 결과 댓글 남기기**를 선택하거나 `codeye up --comment …/pull/N`을 실행한다. 프로젝트별로 기억하며 기본은 꺼져 있다. `--comment=false`로 끈다.
- **댓글의 보고서 링크**는 공개 주소를 설정한 서비스에서 기본으로 포함한다. 링크는 서비스 주소를 공개하며 보고서를 열려면 로그인해야 한다. **고급 > 댓글의 보고서 링크 > 링크 생략**을 선택하거나 프로젝트 설정의 `analysis.omit_comment_report_link`를 `true`로 저장한다. 현재 설정을 미리보기와 이후 게시·재시도에 적용한다. [프로젝트 분석 설정 예시](../examples/project-analysis.json)
- **미리 보기**는 보고서의 PR 줄에서 **미리 보기**를 누르거나 `codeye up --dry-run-comment …/pull/N`을 실행한다. CLI는 보고서를 기다려 본문을 터미널에 출력한다(`--comment-wait` 기본 1시간). 미리 보기는 게시나 프로젝트 설정 변경 없이 확인하는 경로다.

CODEYE는 보고서가 게시된 뒤 댓글을 보낸다. PR별로 플랫폼 계정이 작성한 CODEYE 댓글 하나를 갱신하고, 이전 분석이 더 최근 댓글을 덮지 않게 한다. 게시 version은 run 생성 시각(마이크로초)이다. 같은 PR의 더 늦은 run이 게시했거나 GitHub의 댓글 version이 더 크면 이 run의 댓글 상태는 `superseded`다. 댓글 실패는 별도 상태와 사유로 기록되며 게시된 보고서는 유지된다. 연결·rate limit 오류는 1분부터 최대 30분 간격까지 지연을 늘려 최대 6회 재시도한다. 댓글 상태는 `GET /api/v1/runs/{id}`의 `pull_request.comment`에서도 확인할 수 있다.

댓글에는 분석한 head SHA, 결과 항목의 수, 먼저 볼 문제, 못 한 단계, [변경 줄 댓글](#변경-줄-댓글)의 결과가 담긴다.

- 기준 커밋의 [저장소 설정 파일](GUIDE.md#저장소-설정-파일codeyeyml)을 적용한 실행은 그 사실과 설정이 분석에서 뺀 변경 파일 수·보고서에서 뺀 도구 진단 수를 적는다.
- 기준 커밋의 파일을 읽지 못한 실행은 설정 없이 분석했다는 것을 적는다.
- PR이 설정 파일을 바꾸면 이번 분석은 기준 커밋의 설정을 썼다는 것을 적는다.
- 설정 파일의 글(패턴·경로)은 댓글에 싣지 않는다. 설정이 없거나 무시한 실행의 댓글은 그대로다.
- 공개 주소를 설정했고 링크를 생략하지 않았으면 끝에 보고서 링크가, 나열한 발견마다 그 발견의 보고서 링크(`…/#/projects/{프로젝트}/runs/{실행}/findings/{발견}`)가 붙는다.
- 공개 주소가 없으면 링크 없이 "자세한 내용은 CODEYE 보고서에 있습니다"라고만 쓴다.
- 코드 원문·도구 원문·비밀값은 생략하며 멘션과 자동 링크는 글자로 표시한다.
- 미리 보기는 아무것도 남기지 않으므로 줄 댓글의 결과를 말하지 않는다.

본문은 보고서의 [분석 결과](REPORT.md#분석-결과)에서 만든다([A231](DECISIONS.md#분석-단계)). 코드: [`internal/prcomment/staged.go`](../internal/prcomment/staged.go).

- 결과 항목 여섯의 수를 표로 싣는다. 이 PR의 문제만 세고, 재확인하지 못한 문제의 수를 옆에 적는다.
- 먼저 볼 문제를 싣는다. 종합 단계가 고른 것이고, 고른 것이 없으면 확인된 에러·취약점·문서와 구현 차이가 심각한 순서로 온다.
- [이 PR의 변경 밖](REPORT.md#pull-request를-단계로-분석한-보고서)에서 찾은 문제는 수만 적는다.
- 정적 분석 단계를 하지 못했으면 도구가 찾은 것의 수를 표 아래에 적는다. 모델이 읽지 않은 결과라 표의 수에는 없다.
- 못 한 단계와 일부만 한 단계를 이유, 할 일과 함께 적는다. 이유가 같은 단계는 한 줄로 묶는다. 이 변경에서 볼 것이 없던 단계는 이름만 적는다.
- 이전 분석이 단 줄 댓글 가운데 닫아도 될 만한 것을 주소와 함께 적는다. 아래가 모두 맞는 것만 10건까지 적고 나머지는 수로 적는다([A248](DECISIONS.md#분석-단계)).
  - 다른 커밋에 단 댓글이고, 그 줄이 분석한 head의 변경에 보이지 않는다(GitHub의 outdated). 분석한 뒤 head가 바뀌었으면 적지 않는다.
  - 그 문제를 찾았던 단계가 이번에 같은 모델과 지침으로 끝까지 했고 같은 문제를 찾지 않았다.
  - 같은 파일에서 결과 항목이나 함수가 같은 다른 문제를 이번에 찾지 않았다. 같은 문제를 다르게 부른 것일 수 있어서다.
- 분석한 head, 설정 파일, 줄 댓글의 결과, 보고서 링크는 위와 같다. 댓글은 PR마다 하나이므로 다른 방식의 분석이 남긴 댓글도 이 댓글로 바뀐다.
- 이전 방식의 실행이 남긴 보고서는 그때의 모양으로 올린다.

## 변경 줄 댓글

결과 댓글을 남기는 PR 실행은 변경 줄 위에 있는 먼저 확인할 항목을 그 줄의 댓글로도 남긴다(REQ-048, 결정 A104). 모든 줄 댓글은 pull request 검토(review) **하나**에 event `COMMENT`로 담겨 작성자는 알림을 한 번 받는다. 결과 댓글을 남기지 않는 실행은 줄 댓글도 남기지 않는다.

- **무엇을.** 보고서가 먼저 확인할 항목으로 세는 발견(요약의 `actionable_findings`)만 남긴다.
  - 그 조건은 검증 `supported`·`reproduced`, 숨김 판정이 아님, 배포 코드가 아닌 경로의 해석 가설이 아님이다. 도구 발견과 같은 것을 읽은 모델 발견은 한 번만 센다.
  - 도구 진단(도구 발견)이든 AI 코드 검토 발견이든 같은 규칙이다.
  - 순서는 종합의 조치 카드와 같다. 주요 경로가 먼저이고, 그 안에서 심각도, 같은 심각도에서 재현이 먼저이며, 그 밖에는 보고서의 순서다.
  - 확인하지 않은 후보와 도구 진단은 결과 댓글에만 있다.
  - `stages`의 보고서에서는 문제 재확인을 통과한(`reproduced`, `confirmed_by_code`) 이 PR의 에러, 취약점, 문서와 구현 차이다. 심각한 것부터 단다. 보강할 부분과 확인하지 못한 문제, 변경 밖의 문제에는 달지 않는다([A231](DECISIONS.md#분석-단계)).
- **어디에.** 발견의 첫 줄 범위 위치를 분석한 head의 diff 위에 놓는다.
  - 위치는 플랫폼 계정으로 읽은 `GET /repos/{o}/{r}/pulls/{n}/files`(쪽마다 100개, 최대 3,000개)의 `patch`에서만 정한다.
  - 각 hunk의 head 쪽 줄(추가한 줄과 바뀌지 않은 문맥 줄)이 댓글을 받는 줄이고, 지운 줄만 있는 hunk는 줄이 없다. 이름을 바꾼 파일은 새 경로로 찾는다.
  - 발견의 범위가 처음 겹치는 hunk 안으로 줄여 여러 줄 댓글(`start_line`~`line`, `side: RIGHT`)로, 한 줄이면 `line`만 보낸다.
  - 다음은 줄 댓글을 남기지 않고 결과 댓글에 "변경 줄 밖이거나 위치를 정할 수 없는 먼저 확인할 항목 N건"으로 센다. hunk와 겹치지 않는 위치, `patch`가 없는 파일(이진·큰 diff), 목록에 없는 3,000개 너머의 파일, 지운 파일, 생성기 3 이전 보고서처럼 fp2 식별이 없는 발견이다.
  - `stages`의 문제는 추가하거나 고친 줄에 위치가 있을 때만 단다. hunk의 문맥 줄에는 달지 않는다. 위치가 여럿이면 그런 줄에 있는 첫 위치에 단다(문서와 코드가 어긋난 문제는 문서의 줄이 첫 위치일 때가 많다).
  - 분석 뒤 PR의 head가 바뀌었으면 GitHub의 patch가 분석한 커밋의 것이 아니므로 줄 댓글을 남기지 않는다(`skipped`, `head_moved`).
  - 위치를 추측해 만들지 않는다.
- **몇 개.** 한 실행이 남기는 줄 댓글은 프로젝트 설정 `analysis.inline_comment_limit` 이하다. 같은 실행의 이전 시도가 남긴 것도 센다. 기본은 10, 범위는 0~50이고 0이면 끈다.
  - 넘는 것은 결과 댓글에 "상한 N건을 넘은 M건"으로 센다.
  - 설정은 웹의 **고급 > 변경 줄 댓글**이나 `PUT /api/v1/projects/{id}/analysis`로 바꾼다. 웹의 선택은 프로젝트 설정 따르기, 남기기(최대 10건), 남기지 않기다.
  - 프로젝트 관리자만 바꿀 수 있고, 결과 댓글의 링크 선택처럼 그 뒤의 게시·재시도에 적용된다.
- **글.** 짧은 제목, 심각도, 검증 상태와 그 뜻, 출처가 도구 진단인지 AI 코드 검토 후보인지, 영향, 발생 조건(최대 2개), 수정 요청문의 개선 방향 첫 문단, CODEYE의 발견 링크, "CODEYE의 자동 검토(AI 코드 검토)가 남긴 댓글"이라는 안내다.
  - `stages`의 문제는 검증 상태와 출처 대신 재확인의 판정과 찾은 단계를 적는다. 안내는 "CODEYE 분석이 남긴 댓글입니다."이고 검토 본문은 "CODEYE가 다시 확인한 문제 N건을 변경 줄에 남겼습니다"로 시작한다.
  - 저장된 글은 코드 블록을 빼고 code span을 `…`로 바꾼 뒤 한 줄로 줄여 400자에서 자르고 [GitHub에 나가는 글](#발견에서-이슈-만들기)과 같은 함수로 멘션·이슈/커밋 참조·URL·HTML·수식·Markdown을 모두 글자로 만든다.
  - 그 함수는 저장된 글의 양방향 제어 문자(U+202A–202E, U+2066–2069, U+200E·200F·061C)와 폭 없는·보이지 않는 문자(U+200B–200D, U+2060–2064, U+FEFF, U+180E)를 먼저 지우므로, 남는 보이지 않는 문자는 CODEYE가 끊으려고 넣은 U+2060뿐이다.
  - 코드 발췌·근거·도구 원문·주장·fingerprint는 싣지 않고(도구 발견의 제목에는 도구 메시지가 들어 있다) 코드 제안(suggestion) 블록도 만들지 않는다.
  - 링크는 CODEYE의 발견 링크 하나이며 공개 주소가 없거나 프로젝트가 보고서 링크 생략을 골랐으면 없다.
  - 검토 본문은 "CODEYE AI 코드 검토가 먼저 확인할 항목 N건을 변경 줄에 남겼습니다"로 시작하는 짧은 글과 숨은 표지다.
  - 비밀 탐지와 관련된 발견은 저장된 글을 하나도 싣지 않는다.
  - 보고서에는 처음부터 비밀 값이 없다(비밀 탐지 도구는 고정 문형으로 규칙·파일·줄·entropy만 출력하고, 모델은 탐지가 있는 파일을 읽지 않는다).
  - 그 위에 비밀 탐지 도구의 발견과 탐지가 있는 파일에 위치한 발견은 제목 대신 "비밀값 탐지와 관련된 발견"이라는 고정 제목과 "보고서에서 확인하라"는 고정 문장, 링크만 싣는다.
  - 다른 발견도 근거·발췌·주장은 읽지 않는다(도구 발견의 제목에는 도구 메시지가 들어 있다).
  - 보고서는 역할에 따라 감추는 필드가 없다. 프로젝트를 읽을 수 있는 사람은 누구나 코드 포함 보고서를 받을 수 있고, 줄 댓글은 그보다 적게 싣는다.
- **경로.** 발견의 위치는 저장소 스냅샷의 경로이고 GitHub 파일 목록의 `filename`도 저장소 경로다. PR 실행은 Git 프로젝트만 하며 Git 프로젝트에는 하위 디렉터리 범위가 없다(상대 경로는 로컬·NFS 폴더 프로젝트에만 있다). 경로는 그대로 같아야 하고, 맞지 않는 경로(`./a.go`, `/a.go`, 다른 디렉터리)는 추측하지 않고 변경 줄 밖으로 센다.
- **공개 저장소에서 보이는 것.** 줄 댓글은 기본으로 영향·발생 조건·개선 방향의 서술을 싣는다.
  - 공개 저장소라면 저장소를 읽을 수 있는 누구나 이 서술을 그 줄 옆에서 읽는다. 결함이 무엇이고 어떤 조건에서 생기는지가 고치기 전부터 공개된다는 뜻이다.
  - 발견에서 이슈 만들기는 서술을 기본으로 빼지만 줄 댓글은 기본으로 싣는다.
  - 이를 원하지 않으면 프로젝트 설정 **고급 > 변경 줄 댓글 > 남기지 않기**로 줄 댓글을 끈다. API로는 `PUT /api/v1/projects/{id}/analysis`의 `inline_comment_limit: 0`이다. 그러면 결과 댓글만 남는다.
  - 결과 댓글의 보고서 링크는 별도 선택인 보고서 링크 생략으로 뺀다.
- **한 번만.** 한 발견에는 PR마다 줄 댓글을 한 번만 단다.
  - 보내기 전에 줄 댓글마다 DB 행(`pull_request_inline_comments`: 프로젝트, PR, 발견 식별 fp2, ordinal, 커밋, 발견 자신의 경로와 줄 범위, 댓글을 붙인 줄, 임의 ID)을 잡고, GitHub가 검토를 만들면 검토·댓글 ID를 적는다.
  - fingerprint는 묶음 열쇠다(한 파일에서 같은 규칙·메시지의 진단 둘은 같은 fingerprint). 그래서 행은 프로젝트·PR·fp2·ordinal마다 하나이고, ordinal(1, 2, …)이 같은 fingerprint의 occurrence를 가른다.
  - 실행마다 같은 fingerprint의 먼저 확인할 항목 k개를 이 PR에 기록된 그 fingerprint의 행 r개와 짝짓는다. 같은 파일에서 겹치는 줄, 같은 파일에서 가까운 줄, 다른 파일 순으로 짝지으므로 실제로 댓글을 받은 항목이 자기 행을 가진다.
  - 짝지은 항목은 이미 단 것이고, r개를 넘는 항목은 새 occurrence라 다음 ordinal로 (변경 줄 위에 있고 상한 안이면) 단다.
  - 줄만 밀린 발견 하나(k=1, r=1)는 다시 달지 않고, 같은 발견이 하나 더 생기면(k=2, r=1) 기록된 행과 짝지어지지 않은 쪽에 하나를 단다.
  - 이 PR에 이미 줄 댓글이 있는 occurrence는 어느 실행이 남겼든 다시 보내지 않는다. 뒤의 커밋에서 줄이 밀렸든, 다른 hunk나 파일로 옮겨졌든, 고쳐져 보고서에서 사라졌다가 다시 나타났든 같다. 지금은 변경 줄 밖에 있어도 같다.
  - 모든 먼저 확인할 항목은 `posted`, `already_posted`, `outside_changes`, `over_limit`, `not_posted` 가운데 하나에만 들어가 다섯 수의 합이 먼저 확인할 항목 수다(끈 프로젝트는 모두 0).
  - 결과 댓글의 "변경 줄에 댓글" 표시는 기록된 행과 짝지어졌거나 이번에 단 항목에만 붙는다.
  - 결과 댓글은 이것을 "이전 분석 N건"으로 세고, 그 댓글이 이전 커밋의 줄에 있을 수 있다고 적는다(GitHub는 그 줄이 바뀐 댓글을 outdated로 보일 수 있다).
  - 경로와 줄은 기록으로만 남는다.
  - 다른 실행이 아직 보내는 중인 발견은 보내지 않고 이 실행의 `not_posted`와 사유 `being_sent_elsewhere`로 센다. 그것만이 이유이면 상태는 `failed`가 아니라 `skipped`(이 PR의 줄 댓글이 따로 있으면 `partial`)다.
  - 보고서에서 그 발견의 글을 만들 수 없으면 `comment_unavailable`이다.
  - 여러 실행이 같은 occurrence를 함께 잡을 때 교착되지 않도록 행은 fingerprint·ordinal 순서로 넣는다.
  - 행을 읽은 뒤 다른 실행이 같은 fingerprint의 occurrence를 먼저 잡았으면(그 실행은 항목을 달리 짝지었을 수 있다) 이 시도는 그 fingerprint를 하나도 보내지 않고 자기 claim을 풀며 `being_sent_elsewhere`로 센다. 다음 시도가 그때의 행으로 다시 짝짓는다.
  - 결과 댓글의 재시도, 같은 head의 다음 실행, 새 커밋의 실행 모두 같다.
  - 고쳐져 보고서에 없는 발견에는 새로 남기지 않는다. 숨은 표지에는 fingerprint를 넣지 않는다.
  - 보고서가 [같은 결함으로 합친](REPORT.md#같은-결함의-검토-결과-합치기) 발견에 댓글을 달 때는 합친 발견마다 그 fingerprint의 다음 ordinal로 행을 함께 잡고(댓글의 줄과 같은 위치) 댓글에 그 행의 표지도 넣어, 검토가 만들어지면 같은 댓글로 기록한다(시도 결과를 모를 때도 표지로 찾는다).
  - 그래서 다음 실행에서 합치기가 풀려 합친 발견이 따로 실려도, 같은 fingerprint의 발견 둘이 따로 실려도 이미 단 것으로 센다.
  - 남는 발견의 fingerprint로 맞는 행이 없으면 합친 발견의 fingerprint로 이전 실행이 남긴 행을 그 발견의 것으로 짝짓는다(그 fingerprint의 항목이 직접 있으면 그쪽이 먼저).
  - 합친 발견의 행도 보통 행과 같은 스키마다.
- **결과를 모를 때.** 시간 초과·끊긴 연결·5xx, 그리고 CODEYE가 읽을 수 없는 2xx 응답(JSON이 아니거나 8 MiB를 넘어 쓸 수 있는 검토 ID가 없음)처럼 GitHub가 검토를 만들었는지 모르는 실패 뒤에는 행을 `sending`으로 둔다.
  - 그 뒤의 모든 시도는 무엇을 정하거나 보내기 전에 플랫폼 계정의 검토 목록(`GET …/pulls/{n}/reviews`)에서 숨은 표지(`<!-- codeye:line-review batch=… -->`, 임의 ID만)를 먼저 찾아 이어받는다.
  - 검토 작성자는 플랫폼 토큰의 `GET /user` 로그인과 대소문자 없이 그대로 비교한다. 플랫폼 인증정보는 개인 토큰이라 둘이 같다.
  - GitHub App으로 쓴 검토의 작성자는 `앱이름[bot]`으로 보인다. CODEYE는 App 자격증명을 쓰지 않으므로 이 경우는 생기지 않는다. App 자격증명을 더한다면 비교할 로그인도 `앱이름[bot]`이어야 한다. 그렇지 않으면 이어받기가 자기 검토를 찾지 못해 5분 뒤 같은 발견을 다시 보낸다.
  - 표지를 찾지 못한 행은 데이터베이스 시계로 마지막으로 쓴 지 5분이 지난 것만 지우고 그 발견을 다시 정한다.
  - 더 젊은 행은 그대로 두어 아무도 그 발견을 다시 보내지 않는다.
  - 이 실행의 젊은 행이 남아 있으면 줄 댓글은 다음 시도(1분부터)로 미루고, 마지막 시도라면 그 발견을 `review_outcome_unknown`으로 세고 나머지를 보낸다.
  - 결과 댓글은 어느 경우에도 그 시도에 게시된다.
  - 남은 행은 뒤의 실행이 같은 방법으로 정리한다.
  - GitHub가 분명히 거절한 행(403, 422, rate limit)은 보낸 시도가 바로 지운다.
- **보내는 중인 행과 lease.** 결과 댓글의 게시는 실행마다 lease 2분으로 한 controller가 잡는다.
  - 게시 차례 하나는 2분 제한시간 안에서 최대 10개 실행을 차례로 처리하고, GitHub 요청 하나는 30초에서 끊으며, 검토를 만든 뒤의 DB 기록은 15초에서 끊는다.
  - 한 시도의 검토 요청은 422 분할로 최대 10번이라 30초씩이면 5분이 되므로, 줄 댓글은 행을 잡을 때부터 따로 2분 제한시간(lease와 같음) 안에서 보낸다.
  - 그래서 행을 잡은 시도는 누가 불렀든 잡은 뒤 2분 안에 마지막 요청을 끝내고(제한시간에 클라이언트가 끊음) 2분 15초 안에 기록을 마친다.
  - GitHub는 처리에 10초를 넘는 API 요청을 끝낸다고 문서에 적는다([REST API 문제 해결](https://docs.github.com/en/rest/using-the-rest-api/troubleshooting-the-rest-api), 이 시간은 바뀔 수 있다고 함).
  - 지켜야 하는 순서는 이렇다.
    1. 첫 controller가 행을 잡고 검토 요청을 보낸다(예: 차례 시작 1분 59초).
    2. 2분에 제한시간이 클라이언트를 끊고 lease도 끝난다.
    3. GitHub는 아직 검토를 만들고 있다.
    4. 다른 controller가 같은 실행을 잡아 검토 목록을 읽으면 표지가 아직 없다.
    5. 여기서 행을 지우면 같은 발견을 다시 보내 같은 줄 댓글이 둘 생긴다.
    6. 표지를 찾지 못한 행은 5분(2분 15초 + GitHub의 10초 + 2분 넘는 여유)보다 젊으면 지우지 않으므로 두 번째 controller는 보내지 않고 다음 시도로 미룬다.
  - 행이 있는 동안 같은 발견의 행을 다시 잡을 수 없으므로(유일성) 어느 controller도 그 발견을 두 번 보내지 않는다.
  - 나이는 데이터베이스 시계로 재므로 controller 사이의 시계 차이와 상관없다.
- **실패.** 줄 댓글의 실패는 실행과 보고서를 바꾸지 않고 결과 댓글을 막지 않는다.
  - 결과 댓글은 매 시도 줄 댓글 뒤에 그 결과를 적어 게시·갱신된다.
  - 줄 댓글은 실행마다 한 시도에 최대 45초(`InlineWindow`: 파일 목록, 이어받기, claim과 검토 요청)를 쓰고(닫아도 될 만한 이전 줄 댓글을 고르는 시간도 여기에 든다), 그 시간에 끊긴 요청은 결과를 모르는 것으로 남는다.
  - 그래서 결과 댓글이 늦어지는 것은 그 시도에서 최대 45초이고, 게시 차례의 2분 가운데 나머지는 결과 댓글의 몫이다(한 차례가 실행 여러 개를 잇달아 처리하는 것은 줄 댓글과 상관없다).
  - 줄 댓글만 다시 해야 하면(rate limit, 결과를 모름) 결과 댓글은 "아직 남기는 중"이라고 적어 그 시도에 게시되고, 결과 댓글 행은 댓글 ID·주소를 가진 채 `pending`으로 남는다(API의 `comment.state`는 `pending`, `url`은 게시된 댓글).
  - 다음 시도가 줄 댓글을 다시 하고 결과 댓글을 고친다.
  - 결과 댓글 자신의 시도 횟수와 대기는 줄 댓글과 상관없이 같은 규칙이다(최대 6번, 대기는 1분에서 두 배씩 30분까지, `internal/prcomment/poster.go`).
  - GitHub가 검토 하나를 422로 거절하면 절반씩 나눠(만든 순서대로) 다시 보내 거절된 댓글만 빼고(한 시도에 최대 10번 요청), 빠진 것은 `not_posted`와 `review_rejected`로 센다.
  - 문서가 검토 만들기의 422에 "the endpoint has been spammed"를 함께 적으므로, 메시지가 spam·abuse·rate limit을 말하는 422는 사용 한도(`github_rate_limited`)로 보고 나누지 않는다.
  - 나눈 두 반쪽이 한 댓글도 가려내지 못한 채(두 반쪽 모두 둘 이상) 둘 다 거절되고 그 시도에 만든 검토가 없으면 끝점이 막힌 것으로 보고 같은 사용 한도로 다시 시도한다.
  - 마지막 시도에서는 그 뒤가 없으므로 끝까지 나눈다.
  - 403이면 [권한 확인](#권한-확인)(읽기 요청만, 10초)이 `write_pull_request_comments`를 `missing`이라고 알려 준 사유(`classic_scope_missing`, `repository_archived`, `installation_excludes_repository` 등)를, 아니면 `review_write_forbidden`을 남긴다.
  - rate limit과 연결 실패는 결과 댓글의 재시도 규칙(1분부터 최대 30분, 6회)으로 다시 하고, 마지막 시도에서는 줄 댓글을 그 사유로 끝낸 뒤 결과 댓글을 게시한다.
  - 결과는 `GET /api/v1/runs/{id}`의 `pull_request.comment.inline`(`state`, `limit`, `posted`, `already_posted`, `outside_changes`, `over_limit`, `not_posted`, `reason`, `review_url`)과 실행 화면의 pull request 줄에 보인다.
  - `posted`는 GitHub가 만들었다고 답한 검토의 댓글만 센다. [API](API.md#pull-request-run)
- **하지 않는 것.** CODEYE는 GitHub의 검토·댓글·답글을 지우거나 고치거나 접거나(minimize) 해결로 표시하지 않는다. 고쳐진 발견의 이전 줄 댓글도 그대로 남고, 닫아도 될 만한 것은 [결과 댓글](#결과-댓글)이 알려 준다. 줄 댓글을 GitHub에서 지운 뒤 다시 분석해도 그 발견에는 다시 남기지 않는다(DB의 기록을 믿는다).

**GitHub 문서의 사실과 추론.** 다음은 GitHub REST 문서에 적힌 사실이다. 참고한 문서:

- [검토 만들기](https://docs.github.com/en/rest/pulls/reviews#create-a-review-for-a-pull-request)
- [검토 댓글 만들기](https://docs.github.com/en/rest/pulls/comments#create-a-review-comment-for-a-pull-request)
- [PR 파일 목록](https://docs.github.com/en/rest/pulls/pulls#list-pull-requests-files)
- [검토 목록](https://docs.github.com/en/rest/pulls/reviews#list-reviews-for-a-pull-request)
- [검토의 댓글 목록](https://docs.github.com/en/rest/pulls/reviews#list-comments-for-a-pull-request-review)

문서에 적힌 내용:

- 검토 만들기는 `POST /repos/{o}/{r}/pulls/{n}/reviews`이다. 본문 필드는 다음과 같다.
  - `commit_id`: 없으면 최신 커밋
  - `body`: `COMMENT`·`REQUEST_CHANGES`면 필수
  - `event`: `APPROVE`·`REQUEST_CHANGES`·`COMMENT`, 비우면 `PENDING`
  - `comments[]`: `path`·`body` 필수, 그 밖에 `line`·`side`·`start_line`·`start_side`·`position`
- 답은 200·403·422("Validation failed, or the endpoint has been spammed")이고 응답에 `id`·`html_url`·`commit_id`·`state`가 있다.
- 이 경로는 알림을 보내며 빨리 많이 만들면 secondary rate limit을 받을 수 있다.
- 검토 댓글의 `line`은 "pull request diff에서 댓글이 적용되는 blob의 줄, 여러 줄이면 범위의 마지막 줄", `start_line`은 여러 줄 댓글의 첫 줄, `side`는 `LEFT`(지운 줄)·`RIGHT`(추가한 줄과 바뀌지 않은 줄)이고 `position`은 닫히는 중이라 `line`을 쓰라고 한다.
- PR 파일 목록은 최대 3,000개, 쪽마다 기본 30개(최대 100개)이고 `patch`는 필수 필드가 아니다.
- 검토 목록은 시간 순이고 `user.login`·`body`·`commit_id`를 준다.
- 검토의 댓글 목록은 `id`·`path`·`line`·`start_line`·`body`·`html_url`을 준다.

GitHub.com의 응답에서 확인한 내용(2026-12-23, 공개 저장소의 pull request 셋):

- PR의 줄 댓글 목록(`GET /repos/{o}/{r}/pulls/{n}/comments`)에서 `line`이 `null`인 댓글은 모두 outdated다. outdated인데 `line`이 있는 댓글도 하나 있었다(닫아도 될 만한 것으로 적지 않는다). 검토 하나의 댓글 목록은 문서와 달리 `line`을 주지 않았다.

다음은 추론이다.

- 줄이 diff에 없거나 범위가 hunk를 넘으면 검토 전체가 422이고 응답이 어느 댓글인지 알려 주지 않는다(그래서 나눠 보낸다).
- `start_line`이 `line`과 같으면 거절될 수 있다(그래서 한 줄에는 `line`만 보낸다).
- 검토 하나의 댓글 수와 본문 크기 상한은 문서에 없다(상한 50과 글 400자로 작게 둔다).
- fine-grained 토큰의 검토 만들기는 Pull requests 쓰기, 검토·파일 목록은 Pull requests 읽기라는 것은 [fine-grained 권한 표](https://docs.github.com/en/rest/authentication/permissions-required-for-fine-grained-personal-access-tokens)의 요약에 따른다.
- 그러면 Issues 쓰기만 가진 fine-grained 토큰은 결과 댓글은 쓰고 줄 댓글은 403일 수 있다.
- `commit_id`에 분석한 head를 주면 GitHub가 그 커밋의 diff로 줄을 읽는다고 본다(head가 바뀐 PR에는 보내지 않는다).
- GHES는 같은 REST 계약을 쓴다.

**한계.**

- "spammed" 422의 실제 메시지 문구는 문서에 없어 spam·abuse·rate limit이라는 낱말로 가린다.
- 거절될 줄 둘이 첫 분할의 두 반쪽에 하나씩 있으면 막힌 끝점과 구별되지 않아 마지막 시도 전까지 사용 한도로 다시 시도하고, 마지막 시도에서 나눠 가려낸다.
- 같은 fingerprint의 occurrence 짝짓기는 위치로만 하므로, 같은 파일의 같은 발견 둘이 서로 자리를 바꾸면 어느 것이 댓글을 받았는지 바뀌어 보일 수 있다(새 댓글은 생기지 않는다).
- 한 번 단 발견은 줄이 옮겨져도 새 줄에 다시 달지 않으므로, 그 줄 댓글은 이전 커밋의 줄에 남아 GitHub가 outdated로 접을 수 있다. CODEYE는 이전 줄 댓글을 해결로 표시하거나 접지 않는다.
- 결과 댓글이 닫아도 될 만하다고 적는 이전 줄 댓글에는 이미 닫은 대화도 있을 수 있다. GitHub REST의 응답에 대화를 닫았는지가 없다.
- 사람이 게시 뒤에 바꾼 판정(오탐 등)은 게시 시점 보고서의 판정만 본다.
- GitHub가 검토 하나를 422로 거절해 나눠 보내면 성공한 조각마다 검토가 하나씩 생겨 작성자에게 알림이 한 번보다 많이(거절된 댓글 하나에 대략 조각 수의 log2만큼) 갈 수 있다.
- PR 정보를 읽은 뒤 파일 목록을 읽기 전에 head가 바뀌면 알아채지 못한다(두 요청 사이).
- 보내는 중인 행을 지우는 5분은 이 서비스의 제한시간과 GitHub가 문서에 적은 10초에 기댄다.
- GitHub가 클라이언트가 끊은 요청을 5분 넘게 처리한 뒤에 검토를 만들면 같은 발견이 두 번 달릴 수 있다.
- 결과를 모르는 행이 있으면 줄 댓글의 결과가 최대 몇 분 늦게 결과 댓글에 반영된다.
- 이어받기는 검토 목록의 앞 1,000개(오래된 순)만 본다.

## 발견에서 이슈 만들기

보고서의 발견 카드에서 **GitHub 이슈 만들기**를 누르면 프로젝트의 GitHub 저장소에 그 발견의 이슈를 플랫폼 GitHub 계정으로 만든다. 사용자의 Git 토큰을 묻지 않는다. 프로젝트 소유자·manager·runner가 만들 수 있고 viewer는 만든 이슈를 볼 수만 있다. GitHub.com과 GHES가 같은 경로(`POST /repos/{owner}/{repo}/issues`)를 쓴다. [API](API.md#발견의-수정-요청문과-github-이슈)

- **본문.** 화면의 수정 요청문과 같은 builder가 만든다. 무엇이 잘못됐는지, 분석한 커밋의 위치 링크, 발생 조건, 인용한 근거, 검증 상태와 출처 구분(도구 진단·AI 코드 검토 후보)과 사람의 판정, 고친 뒤 확인할 것, CODEYE의 발견 링크(공개 주소를 설정했고 프로젝트가 보고서 링크 생략을 고르지 않았을 때)를 담는다. 만들기 전에 화면에서 제목과 본문 전체를 미리 본다.
  - "코드 발췌와 서술 포함"은 기본이 꺼짐이고, 그러면 코드 미포함 projection에서 만들어 이슈에는 발견 제목, 위치와 분석한 커밋의 위치 링크, 심각도, 검증 상태와 출처 구분, 사람의 판정, 고정 문구, CODEYE의 실행·리비전·스냅샷·발견 ID와 커밋, 발견 링크만 남는다.
  - 발생 조건·주장·근거 설명·발췌·개선 방향 같은 서술과 코드는 켤 때만 실린다. 공개 저장소의 이슈 목록에 결함의 자세한 내용을 사용자가 고르지 않은 채 내보내지 않기 위해서다.
  - 위치 링크는 꺼져 있어도 둔다. 이슈는 그 저장소 안에 있고 이슈를 읽는 사람은 그 줄을 이미 읽을 수 있다.
  - CODEYE의 프로젝트 이름은 어떤 이슈에도 넣지 않는다. 이슈가 이미 그 저장소에 있으므로 필요 없고, 서비스 안의 이름표를 공개 이슈에 내보낼 까닭이 없다.
- **GitHub에 나가는 글.** 분석한 저장소나 모델에서 온 글은 글자로만 보이게 바꾼다.
  - GitHub Markdown의 특수 문자를 모두 역슬래시로 이스케이프한다.
  - 다음을 보이지 않는 글자(U+2060)로 끊는다. 멘션(`@사람`, `@조직/팀`), 이슈·커밋 참조(`#12`, `owner/repo#12`, `GH-12`, 16진수 7자 이상), URL이다. URL은 앞 글자와 상관없이 끊으며 `x_https://`·`_www.`도 끊는다.
  - 모든 `$` 앞에도 같은 글자를 넣어 수식이 되지 않게 한다.
  - CODEYE가 붙이는 실행·스냅샷·발견 ID와 커밋은 끊지 않고 code span에 넣어 그대로 복사할 수 있다.
  - 링크는 CODEYE가 만든 두 가지(분석한 커밋의 위치, 발견 링크)뿐이다.
  - 코드 발췌는 그 안의 가장 긴 backtick보다 긴 fence 안에 둔다. 비밀값은 처음부터 보고서에 없다.
  - 본문은 60,000바이트에서 자르고 제목은 200자에서 자른다.
- **한 발견에 이슈 하나.** 같은 발견 식별(fp2)의 발견에는 다른 실행에서도 "이슈 #N"이 보이고 다시 만들지 않는다. 두 번 누르거나 시간 초과 뒤 다시 눌러도 이슈는 하나다.
  - 본문 끝의 숨은 표지는 CODEYE가 고른 임의 ID만 담으며, 결과를 모른 채 끝난 뒤의 재시도는 플랫폼 계정이 만든 최근 이슈에서 이 표지를 먼저 찾는다.
  - 이슈를 GitHub에서 지우거나 닫아도 CODEYE의 연결은 남는다.
  - 만든 이슈의 번호는 접힌 발견 카드와 결과 목록의 행에도 링크로 보이며, 보고서 화면이 읽는 비교 응답 하나에서 오므로 GitHub를 호출하지 않는다([발견 카드의 동작](REPORT.md#발견-카드의-동작)).
  - 이슈를 만든 발견이 다음 보고서에서 다른 발견에 [합쳐지면](REPORT.md#같은-결함의-검토-결과-합치기) 그 이슈는 남는 발견에(남는 발견의 식별에 이슈가 없을 때) 그리고 합친 결과의 펼침 항목에 보인다.
- **만들 수 없을 때.** 화면은 이유를 그대로 말한다. 로컬·NFS 폴더 프로젝트와 GitHub API가 없는 호스트, 식별이 없는 이전 보고서의 발견, 플랫폼 인증정보 없음은 단추 대신 이유를 보인다. 펼칠 때 [권한 확인](#권한-확인)이 이슈 쓰기 권한이 없다고 분명히 알려 주면(classic scope 없음, 이슈 목록 읽기 거부, 이슈 꺼짐, 보관, 저장소 없음, 토큰 거부) 그것도 단추 대신 이유로 보인다. GitHub가 거절하면 토큰 거부, 이슈 쓰기 권한 없음, 저장소의 이슈 꺼짐, 보관된 저장소, 저장소 없음, rate limit, 연결 실패를 구분한다.
- **기록.** 만들거나 이전 시도의 이슈를 연결하면 감사 행 `finding_issue.created`(발견 식별, 실행·리비전·발견 ID, 호스트·저장소·이슈 번호, 코드 포함 여부)를 남긴다. 제목과 본문은 감사 행에 넣지 않는다. 프로젝트를 삭제하면 연결도 지워지며 GitHub의 이슈는 남는다.

## 저장소 웹훅

저장소 웹훅은 한 CODEYE 프로젝트에 연결한다. GitHub에서 수신 주소에 접근할 수 있어야 한다. 수동·예약 분석에는 웹훅이 필요 없다.

1. CODEYE 프로젝트를 등록하고 프로젝트 ID와 실행 권한이 있는 활성 사용자 ID를 확인한다. `codeye user list`에서 사용자 ID를, GitHub REST `GET /repos/OWNER/REPO`의 `id`에서 숫자 저장소 ID를 확인한다.
2. `<state_dir>/secrets/github-webhooks/<project_id>.json`을 만든다(권한 `0600`, 디렉터리 `0700`). 프로젝트마다 32바이트 이상의 별도 임의 secret을 쓴다.

   ```json
   {
     "host": "github.com",
     "repository": "OWNER/REPO",
     "repository_id": 123456,
     "actor_user_id": "d5e1f3cc-3271-4ce4-b7cd-c5d9867eab7a",
     "secret": "REPLACE_WITH_AN_INDIVIDUAL_RANDOM_SECRET",
     "pull_requests": true,
     "mentions": true
   }
   ```

3. 저장소의 **Settings > Webhooks**에서 Payload URL을 `<CODEYE 주소>/api/v1/github/webhooks/<project_id>`, 콘텐츠 유형을 `application/json`, Secret을 설정 파일과 같은 값으로 지정한다. `pull_requests`에는 **Pull requests**, `mentions`에는 **Issue comments** 이벤트를 선택한다.

- `pull_requests`는 열기·다시 열기·새 커밋·검토 준비 이벤트를 처리한다.
- `mentions`는 PR의 새 댓글에서 한 줄로 입력한 `@플랫폼-GitHub-로그인`을 처리한다. 인용·코드·봇·플랫폼 계정 자신의 댓글을 건너뛰고 작성자의 `write`·`admin` 권한을 확인한다. 이를 위해 플랫폼 토큰이 있어야 하고, 프로젝트의 소스를 읽는 계정(소유자의 개인 토큰이 있으면 그 계정, 없으면 플랫폼 계정)은 PR 읽기와 [저장소 권한 조회](https://docs.github.com/en/rest/collaborators/collaborators#get-repository-permissions-for-a-user)가 가능해야 한다.
- CODEYE에서 실행을 요청한 계정으로 `actor_user_id`를 기록하고 대기열에 넣기 직전에 그 권한을 다시 확인한다.
- 자동 분석은 닫힌 PR·draft·포크 PR·다른 SHA로 바뀐 이벤트를 건너뛴다.

서명과 저장소를 확인해 전달을 기록하면 202를 반환한다.

- 같은 배달 ID의 같은 내용은 202, 다른 내용은 409다.
- 배달 ID(`X-GitHub-Delivery`)는 GitHub가 보내는 UUID여야 한다. 대소문자를 가리지 않고 소문자로 저장하며, UUID가 아니거나 없으면 서명 확인 뒤 저장 단계에서 422 `VALIDATION_FAILED`다.
- 전달을 처리할 때 같은 PR head나 댓글로 중복 실행을 만들지 않으며 연결·rate limit 오류는 최대 5회 시도한다. 처리 상태는 `github_webhook_deliveries`에서 확인한다.
- 설정 파일을 제거하면 새 전달을 받지 않고 아직 처리하지 않은 전달도 건너뛴다.
- 보관한 프로젝트로 온 전달은 실행을 만들지 않고 재시도하지 않는 `project_archived`로 남는다.
- 프로젝트를 삭제하면 이 설정 파일과 전달 기록도 함께 지워진다. GitHub 저장소의 웹훅 설정은 저장소 관리자가 지운다. [웹훅 API](API.md#github-저장소-웹훅)

## 범위

제공하는 경로는 저장소 읽기, 브랜치·PR 분석, 결과 댓글과 변경 줄 댓글, 발견에서 이슈 만들기, 플랫폼 계정과 프로젝트의 권한 확인, 저장소 웹훅이다. GitHub.com과 GHES는 같은 경로를 쓴다. CI 결과 수집과 workflow·status check 생성은 제품 범위 밖이다. 시험은 [연동 시험](TESTING.md#연동)에 있다.

## 다중 사용자 설치 (설계 계약)

조직 단위 GitHub App 연동과 polling은 설계 계약이다. [로드맵](ROADMAP.md#github-연결)

### 역할

운영자가 App과 webhook을 설정하고 저장소 관리자가 대상 저장소에 App을 설치한다. 플랫폼은 연결 상태를 안내하며 저장소 권한은 GitHub에서 관리한다.

### 연결 상태

저장소·브랜치 읽기, PR 조회, 댓글 쓰기, webhook 확인과 보고서 주소 접근을 개별 진단한다. 저장소를 읽을 수 있으면 수동·예약 분석을 제공한다.

### 권한과 자격증명

저장소 내용·PR 읽기와 선택적인 댓글 쓰기 권한을 요청한다. App 키와 게시 인증정보는 관리 서버가 보관하고 워커에는 저장소와 기간을 제한한 읽기 인증정보를 준다. [보안](SECURITY.md)

### webhook 처리

서명·installation·repository·전달 ID를 검증한 뒤 의도를 저장하고 응답한다. 응답 목표는 2초 이내다. 후속 처리기가 권한과 SHA를 확인해 PR 분석을 요청한다.

### 이벤트와 명령

설정한 PR 이벤트와 권한 있는 사용자의 PR 댓글 명령을 처리한다. 초안에는 `@codeye analyze`, `@codeye analyze deep`, `@codeye analyze tests`가 있다.

### 실패

권한을 철회하면 연결 경고를 표시하고 새 분석을 중지한다. 진행 중인 닫힌 PR의 상태와 종료 사유는 기록하며 보고서 권한은 CODEYE 프로젝트에서 확인한다.
