# HTTP API와 이벤트

관리 서버(`codeye serve`, `codeye up`·`codeye start`가 띄우는 controller)가 제공하는 HTTP API와 실행 이벤트 스트림의 규칙이다. 필드와 응답 형식의 기계 판독 기준은 [`api/openapi.yaml`](../api/openapi.yaml)이다. 이 문서는 필드를 되풀이하지 않고 OpenAPI가 표현하지 못하는 규칙을 적는다. 보고서 내용·비교 상태·판정 적용 규칙과 화면은 [보고서와 화면](REPORT.md), 노드 프로토콜의 lease·fencing·완료 절차는 [실행](EXECUTION.md), 위협 모델과 비밀정보 정책은 [보안](SECURITY.md)에 있다.

**차례**: [구현 범위](#구현-범위) · [공통 규칙](#공통-규칙) · [인증](#인증) · [오류](#오류) · [멱등성과 동시 변경](#멱등성과-동시-변경) · [목록과 pagination](#목록과-pagination) · [자원 개요](#자원-개요)
· [프로젝트 등록](#프로젝트-등록) · [프로젝트 관리](#프로젝트-관리) · [실행 요청과 취소](#실행-요청과-취소) · [실행 조회와 진행](#실행-조회와-진행) · [실행 이벤트 스트림](#실행-이벤트-스트림) · [예약](#예약)
· [보고서 경로](#보고서-경로) · [비교와 판정 경로](#비교와-판정-경로) · [구성원](#구성원) · [계정과 관리자](#계정과-관리자) · [노드 API 요약](#노드-api-요약) · [호환과 버전](#호환과-버전)

## 구현 범위

| 필요한 정보 | 어디서 확인하나 |
|---|---|
| 사용 가능한 경로 | [자원 개요](#자원-개요)와 OpenAPI에서 `x-codeye-status: implemented`로 표시한 operation. [계약 시험](../internal/httpapi/contract_test.go)이 서버 라우트와 대조한다. |
| 사용자 로그인과 권한 | [인증](#인증). 이메일·비밀번호 또는 일회용 링크로 세션을 만든다. 관리자도 프로젝트 구성원 권한으로 보고서를 읽는다. |
| 관리자·노드 운영 | [계정과 관리자](#계정과-관리자), [노드 API](#노드-api-요약), [운영 CLI](OPERATIONS.md). 관리자는 Git 호스트와 서비스 설정을 관리한다. |
| GitHub 웹훅 | [프로젝트별 수신 주소와 이벤트](#github-저장소-웹훅) |

프로젝트의 분석 선택은 `PATCH/PUT /projects/{id}/analysis`로 변경한다. 일반 설정 변경, 연결 진단·브랜치 조회, 개별 task·로그 조회, 첫 발견 시각의 이력, 판정 일괄 적용, 풀·노드 관리 웹 API와 provider 단위 웹훅은 설계 단계다.

## 공통 규칙

| 항목 | 규칙 |
|---|---|
| 기본 경로 | `/api/v1`. 그 밖의 `/api` 경로는 404 |
| 본문 | JSON, UTF-8. 요청 `Content-Type`은 `application/json`(charset는 생략 또는 utf-8)만 받는다. 다르면 415 |
| 엄격한 해석 | 알 수 없는 필드, 중복 key, 형식이 틀린 JSON은 400 `INVALID_REQUEST` |
| 크기 | 사용자 요청 본문 최대 64 KiB, 넘으면 413 |
| 경로 ID | `{id}` 자리는 정규형 UUID여야 한다. 아니면 404(존재 여부와 구분하지 않음) |
| 시각 | ISO 8601 UTC. 판단에 쓰는 시각(세션 만료, 판정 만료, 예약 시각, 단계 시작·종료)은 DB 시각이다. |
| 단위 | 용량은 bytes, 제한시간은 seconds |
| 메서드 | 경로는 있으나 메서드가 다르면 405와 `Allow` 헤더 |
| 응답 헤더 | 모든 응답에 `X-Request-ID`(오류 envelope의 `request_id`와 같음), CSP `default-src 'self'` 계열, `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Cross-Origin-Opener-Policy`·`Cross-Origin-Resource-Policy: same-origin`. API 응답은 `Cache-Control: no-store` |
| 정적 파일 | 같은 origin에서 빌드된 웹 앱을 제공한다. SPA fallback이 있고 symlink·`..` 탈출은 404, 디렉터리 목록은 없다. 웹 디렉터리가 없으면 API만 동작하고 다른 경로는 503이다. |

## 인증

클라이언트가 인증하는 절차와 헤더를 적는다. 이 보호가 막는 위협, 쿠키·링크 파일의 운영 경계, 로그인 제한과 비밀번호 저장 방식은 [보안](SECURITY.md)에 있다. listen 주소는 IP와 0이 아닌 포트여야 하며, loopback이 아니면 TLS 설정(`--tls-cert`, `--tls-key`, 하나 이상의 `--public-origin`)이 모두 있거나 `--plain-http`가 있어야 서버가 시작한다. `--local-listen`은 같은 머신의 에이전트·명령용 loopback 수신 주소를 하나 더 연다.

### 일회용 로그인 링크

- `codeye start`, `codeye serve --user`, `codeye login-link`가 일회용 launch token(32 byte 난수, base64url 43자, 10분, 한 번만 교환)을 발급해 `<origin>/#launch=<token>` 링크를 0600 파일에 쓴다. `codeye up`·`codeye open`은 같은 링크를 터미널에 출력하고 브라우저로 연다(A38). DB에는 SHA-256만 저장한다. CLI 사용법은 [사용 안내](GUIDE.md)에 있다.
- `codeye up PATH`의 링크는 토큰 뒤에 깊은 링크 `&project=<ID>&run=<ID>`를 붙인다. 웹 앱은 토큰을 지울 때 이 두 키(canonical UUID)만 fragment에 남기고 그 프로젝트와 실행을 연다.
- 관리자 API의 사용자 생성과 비밀번호 재설정도 같은 링크를 응답의 `login_link`로 한 번 준다. 경로는 [계정과 관리자](#계정과-관리자)에 있다. 이 링크의 origin은 관리자가 지금 연 주소, 곧 그 요청의 scheme + Host다. 공개 서비스를 loopback 주소로 열었으면 알려 줄 주소인 `service_origin`이다.
- 토큰은 URL fragment에 있으므로 HTTP 요청·서버 로그에 실리지 않는다. 웹 앱은 fragment를 읽은 즉시 주소창에서 지우고 `POST /session`으로 교환한다.
- 세션 수명은 12시간이다. `codeye up`·`start`가 띄우는 controller(`codeye serve --session-ttl 168h`)는 7일이다(저장 계층의 상한과 같다).

### 회원가입

`POST /account/register`에 `{email, password}`를 보낸다. 이메일은 앞뒤 공백을 제거하고 소문자로 저장한다. 이메일은 ASCII 주소와 점으로 구분된 DNS 도메인을 사용하며 최대 254자다. 비밀번호는 12~256자이며 이메일과 같거나 한 문자만 반복하면 거절한다. Origin을 검사한다.

성공하면 일반 사용자와 첫 세션을 함께 저장하고 201 `SessionView`와 세션 cookie를 준다. 같은 주소로 가입한 계정이 있으면 동시 요청에서도 409 `EMAIL_TAKEN`을 응답한다. 잘못된 형식은 400 `INVALID_REQUEST`, 주소나 비밀번호 규칙 위반은 422 `VALIDATION_FAILED`다. 이메일 확인 절차는 없다.

### 세션

- `POST /session`은 `{launch_token}`, `{email, password}`, `{username, password}` 중 하나를 받는다. 섞거나 일부만 보내면 400이다.
  - launch token: 토큰을 소비하고 같은 트랜잭션에서 세션을 만든다. 잘못된·사용한·만료된 토큰은 모두 401 `launch token is invalid, used or expired`다. Host·Origin 검사에 걸린 요청은 토큰을 소비하지 않는다. 교환의 잠금 순서는 user(FOR SHARE)→token→session이고, 사용자 비활성화(user FOR UPDATE→세션 폐기)와 직렬화되므로 둘이 경합해도 유효한 세션이 남지 않는다.
  - 비밀번호: 이메일의 앞뒤 공백과 대소문자, 기존 사용자 이름의 대소문자는 무시한다. 없는 사용자·틀린 비밀번호·비활성·비밀번호 없는 사용자는 모두 같은 401 `login identifier or password is incorrect`다. 실패가 한도를 넘으면 429 `RATE_LIMITED`이고 `Retry-After` 헤더와 `details.retry_after_seconds`가 같은 초다. 429 동안은 맞는 비밀번호도 거절한다. 서버의 KDF 계산 자리가 3초 안에 나지 않으면 503 `UNAVAILABLE`이고 시도로 세지 않는다.
- 응답은 201 [`SessionView`](../api/openapi.yaml)와 세션 cookie다. 이메일로 가입한 계정은 `email`을 포함한다. `password_reset`은 관리자가 한 가장 최근의 비밀번호 재설정(재설정 뒤 30일 동안, 아니면 null)이며 `reset_at`, `reset_by_user_id`, `reset_by_username`을 담는다. 로그인 횟수와 무관하게 30일 동안 나오고 지우는 경로는 없다.
- cookie는 평문(loopback과 공개 평문 HTTP)에서 `codeye_session`, TLS에서 `__Host-codeye_session`(Secure)이다. HttpOnly, SameSite=Strict, Path=/이고 위의 세션 수명이 지나면 끝난다. 쓰는 동안 늘어나지 않는다. 만료는 DB 시각으로 판단한다. TLS 서버는 평문 이름의 cookie를 읽지 않는다.
- `GET /session`은 같은 형태의 현재 세션을 준다.
- `DELETE /session`은 세션을 폐기하고 cookie를 지운다. 응답은 204이고 CSRF가 필요하다.
- 사용자 비활성화(`codeye user disable`, `POST /admin/users/{id}/disable`)와 비밀번호 재설정은 그 사용자의 모든 세션을 폐기한다. 되살리기(`POST /admin/users/{id}/enable`)는 폐기한 세션을 되돌리지 않는다.

### 비밀번호 변경

- `POST /session/password` `{current_password?, new_password}`. CSRF가 필요하다. 비밀번호가 있는 사용자(`has_password: true`)는 `current_password`가 필수이고 없으면 400이다. 비밀번호가 없는 사용자는 세션만으로 처음 정한다.
- 새 비밀번호가 규칙(12~256자, 이메일·사용자 이름·표시 이름과 다름, 한 문자 반복 아님)을 어기면 422 `VALIDATION_FAILED`이고 시도로 세지 않는다. 현재 비밀번호가 틀리면 403 `PASSWORD_INCORRECT`이고 로그인 실패 한도에 센다(넘으면 429). 로그인 링크 전용 계정, 확인 뒤 비밀번호가 바뀐 경우는 409다.
- 성공하면 200 `SessionView`(`must_change_password: false`, `has_password: true`)이고 그 사용자의 다른 세션과 쓰지 않은 로그인 링크는 모두 끝난다. 이 세션과 cookie는 그대로다.
- `must_change_password`가 true인 세션은 `GET/DELETE /session`과 `POST /session/password`만 쓸 수 있다. 다른 사용자 경로(이벤트 스트림 포함)는 403 `PASSWORD_CHANGE_REQUIRED`다.

### 링크 전용 계정의 이메일

- `POST /session/email` `{email, new_password}`(CSRF 필요). 사용자 이름도 이메일도 없는 로그인 링크 전용 계정(`codeye up`이 만드는 첫 관리자)이 앞으로 로그인할 이메일과 비밀번호를 정한다. 확인 메일은 보내지 않는다.
- 규칙은 회원가입과 같다. 정규화한 주소가 다른 계정에 있으면 409 `EMAIL_TAKEN`, 주소나 비밀번호 규칙 위반은 422 `VALIDATION_FAILED`, KDF 계산 자리가 나지 않으면 503이다. 이미 사용자 이름이나 이메일이 있는 계정은 409 `CONFLICT`다(이메일은 한 번 정하면 바꿀 수 없다).
- 성공하면 200 `SessionView`(`email`, `has_password: true`)이고 그 사용자의 다른 세션과 쓰지 않은 로그인 링크는 끝난다. 이 세션은 그대로다. 운영자가 이후 `codeye open`·`login-link`로 발급하는 링크는 계속 이 계정으로 로그인시킨다(A96). 감사 `auth.login_email_set`.

### 개인 Git 토큰

사용자 자신의 개인 Git 접근 토큰이다(선택, [개인 토큰](GITHUB.md#개인-토큰), A128). 모두 세션이 필요하고 상태를 바꾸는 요청은 CSRF·Origin 검사를 거친다. 호스트는 경로가 아니라 본문에 둔다. 형식은 OpenAPI의 `GitCredential`과 [`examples/accounts.json`](../examples/accounts.json)의 `git_credentials`다. 어떤 응답도 토큰이나 그 일부를 담지 않는다.

| 경로 | 본문 | 결과 |
|---|---|---|
| `GET /account/git-credentials` | — | `{items: GitCredential[]}`. 설정의 `git_hosts`와 토큰을 저장한 호스트마다 `{host, state, login, token_kind, last_check, saved_at, can_save, check_available_at}`. `state`는 `none`·`valid`·`rejected`·`unavailable`(행은 있으나 이 서비스가 토큰 파일을 읽지 못함). 자기 항목만 보인다 |
| `PUT /account/git-credentials` | `{host, token}` | 200 `GitCredential`(`state: "valid"`). 호스트 API가 계정을 알려 줄 때만 저장한다. 표 아래 |
| `POST /account/git-credentials/check` | `{host}` | 200 `GitCredential`. 저장한 토큰으로 `GET /user`를 한 번 더 보낸다. 거부되면 `rejected`, 계정을 알려 주면 `valid`이고 한도·연결 실패는 상태를 바꾸지 않는다. 1분 한도(429), 저장한 토큰이 없으면 404, 파일을 읽지 못하면 409 `GIT_PERSONAL_TOKEN_UNAVAILABLE`. 감사 `account.git_credential_checked`(host, status) |
| `POST /account/git-credentials/remove` | `{host}` | 200 `GitCredential`(`state: "none"`). 파일 항목과 행을 함께 지운다. 그 호스트의 소유 프로젝트는 플랫폼 토큰으로 돌아간다. 설정의 `git_hosts`에서 빠진 호스트도 지우며, 그때 답은 `can_save: false`인 같은 모양이다. 저장한 토큰이 없으면 404. 감사 `account.git_credential_removed`(host, user_id) |

**`PUT /account/git-credentials`의 규칙.**

- 호스트는 `git_hosts`에 있어야 한다. 아니면 404다.
- 그 호스트 API에 `GET /user`를 보내 계정을 알려 줄 때만 `secrets/github-users/<user_id>.json`에 쓰고 DB 행을 만든다.
- 다음 경우는 어느 것도 저장하지 않는다.
  - 거부: 422 `GITHUB_TOKEN_REFUSED`
  - 권한 없음: 422 `GITHUB_FORBIDDEN`
  - 한도 소진: 503 `GITHUB_RATE_LIMITED`
  - GitHub에 닿지 못함·provider 미등록: 502 `GITHUB_UNAVAILABLE`
  - 형식 오류: 400
- 같은 사용자·호스트의 마지막 저장·다시 확인 시도(거부된 저장 포함)에서 1분 안이면 GitHub에 묻지 않는다. 429 `RATE_LIMITED`와 `Retry-After`를 준다.
- 예전 형식의 사용자 파일은 새 형식으로 바뀐다.
- 감사 `account.git_credential_saved`(host)

**응답 필드.**

- 프로젝트 보기(`Project`)의 `owner_personal_token`은 소유자가 그 프로젝트 호스트의 개인 토큰을 저장했는지다. 구성원에게도 이 사실만 보이고 계정 이름은 없다.
- 목록과 각 항목(저장·다시 확인·지우기의 답 포함)의 `personal_fetch_available`은 지금 개인 토큰으로 가져올 수 있는 서비스 에이전트가 있는지다(표시됨, 철회되지 않음, heartbeat가 신선함, 개인 토큰 폴더를 받음). false인 동안 개인 토큰으로 읽는 run은 `personal_token_not_available_on_node`로 기다리고, 계정 화면은 토큰을 저장한 사용자에게 이를 한 줄로 알린다.
- 실행 보기 `RunView`의 `source_credential`은 Git 가져오기에 쓰거나 쓰려 한 인증정보 `{kind, host}`다.
  - `kind`는 `personal`·`platform`·`none`·`unknown`이다.
  - 아직 맡지 않았거나 Git이 아니면 null이다.
  - `platform`·`none`은 서비스 에이전트가 맡은 시도에만 적는다. 다른 노드는 자기 머신의 인증정보 파일을 읽으므로 `unknown`이다.
- 개인 토큰이 있는 프로젝트의 PR 고정은 그 토큰으로 묻는다. 거부되면 플랫폼 토큰으로 다시 묻지 않고 422 `GIT_PERSONAL_TOKEN_REJECTED`, 파일을 읽지 못하면 409 `GIT_PERSONAL_TOKEN_UNAVAILABLE`, 소유자가 비활성이면 409 `GIT_PERSONAL_TOKEN_OWNER_DISABLED`다([pull request run](#pull-request-run)).

### CSRF

`X-CODEYE-CSRF` 값은 base64url(SHA-256(`"codeye-csrf\0"` + 세션 토큰))이다. 세션 토큰을 가진 서버만 계산할 수 있고 `SessionView`의 `csrf_token`으로 전달한다. 웹 앱은 이 값을 메모리에만 둔다. 세션이 필요한 상태 변경 요청, 곧 POST·PATCH·PUT·DELETE에 필수다. 없거나 틀리면 403 `CSRF_REJECTED`다.

### Host와 Origin

- 받는 `Host`는 듣는 주소에 따라 다르다.
  - loopback이 아닌 주소로 들으면 이 머신의 이름과 주소에 listen 포트를 붙인 값과 `--public-origin`의 host다. 이 머신의 이름과 주소는 `localhost`, loopback 주소, 호스트 이름, 인터페이스 주소다([받는 주소](OPERATIONS.md#받는-주소)).
  - loopback으로만 들으면 loopback 이름(`127.0.0.1`, `localhost`, `[::1]`, 듣는 주소)과 `--public-origin`의 host만이다.
  - 기본 포트(평문 80, TLS 443)면 포트 없는 Host도 받는다.
- 상태 변경 요청의 `Origin`은 그 요청의 scheme + Host(`http://` 또는 `https://`)와 정확히 같아야 한다.
- TLS는 모든 응답에 `Strict-Transport-Security: max-age=31536000`을 보낸다.
- `--local-listen`의 loopback 수신 주소는 평문 loopback 규칙을 따른다. 규칙은 요청이 들어온 수신 주소가 정한다.
- Host 위반은 정적 파일을 포함한 모든 요청에서 403 `HOST_REJECTED`다. `message`는 쓴 주소, 받는 주소, 그 주소를 더하는 `codeye up --public-origin …` 명령을 한국어로 말하고 `details`에 `host`(`host[:port]` 모양일 때만), `accepted_origins`, `add_command`가 있다. 브라우저가 연 화면(Accept에 `text/html`, `/api` 밖)이면 같은 내용의 HTML이다. Origin 위반과 `same-origin`이 아닌 `Sec-Fetch-Site`는 403 `ORIGIN_REJECTED`다. `POST /session`도 Origin 검사를 받는다.
- CORS 허용 헤더를 보내지 않는다(same-origin만).

### 관리자와 비밀번호 변경 대기

- 관리자 경로(`/admin/…`, `GET /audit`)는 세션 사용자가 활성 관리자여야 한다. 아니면 403 `FORBIDDEN`이다. 저장 계층이 같은 트랜잭션에서 다시 확인한다.
- 관리자 역할은 프로젝트 권한을 주지 않는다. 관리자도 구성원이 아닌 프로젝트는 404다.
- 검사 순서는 Host → Origin(상태 변경) → 세션 cookie → CSRF(상태 변경) → 비밀번호 변경 대기 → 관리자 → 본문 형식 → 처리다.

### 노드 경로

노드 경로는 `Authorization: Bearer <node_secret>`만 받는다. cookie를 읽지 않고 CSRF를 쓰지 않는다. `Origin` 헤더가 있으면 403 `ORIGIN_REJECTED`다. 토큰을 query parameter에 넣지 않는다. 사용자 경로는 Bearer를 받지 않는다. 자세한 규칙은 [노드 API 요약](#노드-api-요약)에 있다.

## 오류

오류 응답은 `{"error":{"code","message","retryable","request_id","details"}}`다. `message`는 고정 문구이며 SQL·DSN·경로·토큰·stack을 넣지 않는다. 다른 사용자의 경로·저장소 존재는 오류로 드러내지 않는다.

| 상태 | code |
|---|---|
| 400 | `INVALID_REQUEST`: JSON 형식, 알 수 없는 필드, 중복 key, `Idempotency-Key`·`If-Match`·cursor·query 형식 오류, 알 수 없는 query parameter. `PROFILE_REPLACED`: 요청의 `profile`이 이전 이름이다([실행 요청](#실행-요청과-취소)) |
| 401 | `UNAUTHENTICATED`. 노드 경로는 `NODE_UNAUTHENTICATED` |
| 403 | `FORBIDDEN`(구성원이지만 역할 부족, 관리자 아님), `HOST_REJECTED`, `ORIGIN_REJECTED`, `CSRF_REJECTED`, `PASSWORD_CHANGE_REQUIRED`, `PASSWORD_INCORRECT` |
| 404 | `NOT_FOUND`: 없음·비구성원·허가 없는 source root·없는 provider·UUID 아님을 구분하지 않는다. `FINDING_NOT_FOUND`(그 리비전에 없는 발견), `NOT_A_PULL_REQUEST_RUN`(pull request run이 아닌 run의 댓글 미리 보기) |
| 405 | `METHOD_NOT_ALLOWED` |
| 409 | 현재 상태와 충돌. code는 표 아래 |
| 410 | `RAW_EVIDENCE_REMOVED`: [보존 정리](OPERATIONS.md#보존-정리)가 지운 분석 파일 |
| 411 | `LENGTH_REQUIRED`(노드 산출물 업로드) |
| 413 | `PAYLOAD_TOO_LARGE` |
| 415 | `UNSUPPORTED_MEDIA_TYPE` |
| 429 | `RATE_LIMITED`(`retryable=true`, `Retry-After`, `details.retry_after_seconds`): 로그인과 비밀번호 변경의 실패 한도, 관리자의 GitHub 인증정보 다시 확인과 토큰 저장(호스트마다 1분) |
| 422 | 의미 제약 위반과 처리할 수 없는 요청. code는 표 아래 |
| 500 | `INTERNAL`, `REPORT_INVALID`(저장된 보고서가 검증에 실패) |
| 502 | `GITHUB_UNAVAILABLE`(`retryable=true`): pull request 확인이나 발견 이슈 만들기에서 GitHub API에 닿지 못했거나 알 수 없는 응답 |
| 503 | `UNAVAILABLE`(`retryable=true`). DB 오류 뒤에는 202를 반환하지 않는다. 이벤트 스트림 상한 초과도 503이다. `GITHUB_RATE_LIMITED`(`retryable=true`)는 GitHub API rate limit 소진이다. |

**409 code.**

- `IDEMPOTENCY_CONFLICT`: 같은 키, 다른 요청
- `CONFLICT`: version 불일치 등 현재 상태와 충돌
- `STALE_ATTEMPT`: 노드 fencing
- `PROJECT_ARCHIVED`: 보관한 프로젝트의 새 run·예약
- `PROJECT_HAS_ACTIVE_RUNS`: 정리 확인을 기다리는 run이 있는 프로젝트의 삭제
- `EMAIL_TAKEN`: 다른 계정의 이메일
- `RESET_NOT_APPLICABLE`: 링크 전용 사용자를 재설정과 함께 되살림
- `RUN_NOT_FINISHED`: 끝나지 않은 run의 다시 시도
- `RUN_NOT_RECOVERY_REQUIRED`: 정리 확인을 기다리지 않는 run의 확인
- `ISSUE_IN_PROGRESS`(`retryable=true`): 같은 발견의 이슈를 다른 요청이 만드는 중
- `GIT_PERSONAL_TOKEN_UNAVAILABLE`·`GIT_PERSONAL_TOKEN_OWNER_DISABLED`: 소유자의 개인 Git 토큰을 읽지 못함·소유자가 비활성([개인 Git 토큰](#개인-git-토큰))

**422 code.**

- `VALIDATION_FAILED`: 의미 제약
- `SOURCE_UNSUPPORTED`: ssh·scp·`git://`, 그리고 오프라인 모드에서 허용되지 않은 Git 호스트의 새 소스 확보
- `ATTACHMENTS_UNSUPPORTED`
- 폴더 경로의 `FOLDER_NOT_READABLE`·`FOLDER_NOT_FOUND`·`FOLDER_HOLDS_CODEYE_DATA`([프로젝트 등록](#프로젝트-등록))
- 노드 `INTEGRITY_MISMATCH`·`PROTOCOL_UNSUPPORTED`
- pull request run의 `PULL_REQUEST_UNSUPPORTED`·`PULL_REQUEST_NOT_FOUND`·`GITHUB_TOKEN_REFUSED`·`GITHUB_FORBIDDEN`·`GIT_PERSONAL_TOKEN_REJECTED`([pull request run](#pull-request-run))
- 발견 이슈의 `ISSUE_UNAVAILABLE`(`details.reason`, [발견의 수정 요청문과 GitHub 이슈](#발견의-수정-요청문과-github-이슈))

**규칙.**

- 프로젝트 구성원이 아니면 403이 아니라 404다(존재 비노출). 관리자도 같다. 구성원의 역할 부족만 403이다. 권한이 철회되면 그 뒤 요청은 404다.
- 상태를 바꾼 요청의 감사 기록을 쓰지 못하면 변경은 커밋되지 않고 503이다.

## 멱등성과 동시 변경

| 대상 | 헤더 | 규칙 |
|---|---|---|
| 실행 요청 `POST /projects/{id}/runs` | `Idempotency-Key` 필수 | 1..200자의 보이는 ASCII. 같은 사용자·프로젝트에서 같은 키와 같은 본문은 같은 run, 다른 본문은 409 `IDEMPOTENCY_CONFLICT`. 서버·DB 재시작 뒤에도 유지된다. |
| 예약 생성 | `Idempotency-Key` 필수 | 같은 키와 같은 정규화 정의는 같은 예약, 다른 정의는 409 `IDEMPOTENCY_CONFLICT` |
| 예약 변경·삭제 | `If-Match: "N"` 필수 | N은 예약 version(`ETag`). 불일치 409 `CONFLICT`, 헤더 없음·형식 오류 400 |
| 판정 기록 | `Idempotency-Key` 필수, 그리고 `If-Match: "N"`(현재 판정 version) 또는 `If-None-Match: *`(첫 판정) 중 하나만 | 같은 키·같은 요청 재전송은 같은 행 200, 다른 요청은 409 `IDEMPOTENCY_CONFLICT`, version 불일치 409 `CONFLICT`, 전제 조건 헤더 없음 400 |
| 발견의 GitHub 이슈 만들기 | `Idempotency-Key` 필수 | 이슈는 프로젝트·발견 식별(fp2)마다 하나다. 키와 상관없이 이미 있으면 그 이슈와 200, 다른 요청이 만드는 중이면 409 `ISSUE_IN_PROGRESS`. 결과를 모른 채 끝난 시도 뒤의 재시도는 이슈 표지를 먼저 찾는다([발견의 수정 요청문과 GitHub 이슈](#발견의-수정-요청문과-github-이슈)). |
| 노드 요청 | 경로별 | claim의 `Idempotency-Key`, attempt 이벤트의 `client_event_id`, 산출물의 `client_artifact_id`([노드 API 요약](#노드-api-요약)) |

`If-Match`는 `"N"`(강한 ETag)과 따옴표 없는 N을 모두 받는다. 웹 앱은 응답을 잃은 뒤 다시 보낼 때 같은 키를 다시 쓴다.

## 목록과 pagination

- `GET /projects`: `?cursor&limit`(1..100, 기본 20), 최신순 keyset. 응답은 `{items, next_cursor}`이고 마지막 페이지의 `next_cursor`는 null이다. 형식이 틀린 cursor는 400이다.
  - `name`으로 거른다. 이름 일부이고 대소문자를 무시하며 200자까지다.
  - `archived`로 거른다. 기본은 `false`이고 `true`면 보관한 프로젝트만이다([프로젝트 관리](#프로젝트-관리)).
- `GET /projects/{id}/runs`: `?cursor&limit`(1..100, 기본 20), 요청 시각과 ID의 최신순 keyset. cursor는 앞 페이지의 `next_cursor`를 그대로 보낸다. 형식이 틀린 cursor와 모르는 query 인자는 400이다.
- `GET /projects/{id}/finding-reviews`: `?cursor&limit`(1..200, 기본 50). cursor는 fp2 fingerprint이며 `fingerprint`와 함께 쓸 수 없다.
- `GET /admin/users`: `?cursor&limit`(1..200, 기본 50), 생성순 keyset. cursor는 앞 페이지의 `next_cursor`(사용자 ID)다.
- `GET /audit`, `GET /projects/{id}/audit`: `?since&until&actor&action&cursor&limit`를 받고 `/audit`은 `project`도 받는다. id 내림차순인 최신순 keyset이고 cursor는 앞 페이지의 `next_cursor`(행 id 문자열)다. `since`는 포함, `until`은 제외하는 RFC 3339 시각이다. 모르는 action·형식 오류는 400이다.
- `GET /source-roots`, `GET /providers`, `GET /projects/{id}/schedules`, `GET /runs/{id}/reports`, `GET /projects/{id}/members`, `GET /admin/source-roots`, `GET /admin/providers`는 `{items, …}` 객체를 준다. 맨 배열을 반환하는 경로는 없다.

## 자원 개요

권한 열의 "구성원"은 프로젝트 소유자와 manager·runner·viewer 역할이다. 소유자는 모든 프로젝트 권한을 갖는다. 관리자는 관리자 경로만 더 쓸 수 있고 프로젝트 권한은 없다.

| 메서드·경로 | 권한 | 결과 |
|---|---|---|
| `GET /health` | 없음 | 프로세스 생존. DB readiness와 다르다. |
| `GET /ready` | 없음 | 200 `{status:"ready", schema_version}` 또는 503 `{status:"not_ready", reason}`. reason: `database_unavailable`, `schema_outdated`, `schema_newer`, `schema_inconsistent`. 읽기 전용이며 migration을 바꾸지 않는다. |
| `POST /account/register` | Origin | [회원가입](#회원가입) |
| `POST/GET/DELETE /session` | Origin / 세션 / 세션+CSRF | [세션](#세션) |
| `POST /session/password` | 세션+CSRF(변경 대기 세션 포함) | [비밀번호 변경](#비밀번호-변경) |
| `POST /session/email` | 세션+CSRF | [링크 전용 계정의 이메일](#링크-전용-계정의-이메일) |
| `GET /source-roots` | 세션 | 이 사용자에게 허가된 root의 `{id, label}`만. 서버 경로는 보이지 않는다. |
| `GET /providers` | 세션 | `{id, kind(github·ghes), host}` |
| `POST /projects`, `GET /projects`, `GET /projects/{id}` | 세션(+CSRF) | 등록 201+`Location`(`open_existing`이고 같은 폴더·저장소면 200과 그 프로젝트), 허가된 목록·상세. 항목마다 호출자의 `role`(`owner`·`manager`·`runner`·`viewer`), `can_run`, `can_manage`, `can_delete`, `archived_at`, `analysis` |
| `PATCH /projects/{id}`, `PUT /projects/{id}/archived` | 소유자·manager(+CSRF) | 이름 바꾸기, 보관과 보관 풀기. 200과 프로젝트([프로젝트 관리](#프로젝트-관리)) |
| `DELETE /projects/{id}` | 소유자(+CSRF) | 영구 삭제 요청. 202 `ProjectDeletion`, 지우는 일은 백그라운드([프로젝트 관리](#프로젝트-관리)) |
| `GET /project-deletions`, `GET /project-deletions/{id}`, `POST /project-deletions/{id}/retry` | 소유자·삭제를 요청한 사람·관리자(+CSRF) | 삭제 진행과 실패한 삭제의 다시 시도([프로젝트 관리](#프로젝트-관리)) |
| `GET /projects/{id}/runs` | 구성원 | 실행 기록, 최신순([프로젝트 관리](#프로젝트-관리)) |
| `PATCH/PUT /projects/{id}/analysis` | 소유자·manager(+CSRF) | 보낸 분석 선택만(`PATCH`) 또는 전체를(`PUT`) 바꾼 새 설정 revision. 200과 프로젝트([프로젝트 등록](#프로젝트-등록)) |
| `GET/PUT /projects/{id}/checklist` | 구성원 / 소유자·manager(+CSRF) | 점검 목록과 실행 방법의 최신 판, 사람이 고친 새 판([점검 목록](#점검-목록)) |
| `GET /setup` | 세션 | 이 사용자에게 맞춘 첫 화면 정보([설치 정보](#설치-정보)) |
| `GET/POST /projects/{id}/members`, `PUT/DELETE /projects/{id}/members/{uid}` | 소유자·manager | [구성원](#구성원) |
| `GET /projects/{id}/github-permissions` | 소유자·manager | 이 프로젝트의 저장소에서 CODEYE의 GitHub 일을 할 수 있는지([프로젝트의 GitHub 권한](#프로젝트의-github-권한)) |
| `GET /projects/{id}/audit` | 소유자·manager | 그 프로젝트의 감사 기록([계정과 관리자](#계정과-관리자)) |
| `/admin/…`, `GET /audit` | 관리자 | [계정과 관리자](#계정과-관리자) |
| `POST /projects/{id}/runs` | 소유자·manager·runner | 202 `{id, status, version, url}`+`Location` |
| `GET /runs/{id}`, `GET /runs/{id}/events` | 구성원 | [실행 조회와 진행](#실행-조회와-진행), [실행 이벤트 스트림](#실행-이벤트-스트림) |
| `POST /runs/{id}/cancel` | 소유자·manager·runner(+CSRF) | 상태를 바꿨으면 202, 이미 종료·취소 중이면 200(현재 상태). `recovery_required` run과 해제되지 않은 attempt가 남은 `queued` run은 409 `CONFLICT` |
| `POST /runs/{id}/retry` | 소유자·manager·runner(+CSRF) | 202 `{id, status, version, url, retry}`+`Location`([다시 시도](#다시-시도)) |
| `POST /runs/{id}/recover` | 소유자·manager·runner(+CSRF) | 202 또는 200([정리 확인](#정리-확인)) |
| `GET /runs/{id}/report`, `GET /runs/{id}/reports` | 구성원 | [보고서 경로](#보고서-경로) |
| `GET /runs/{id}/analysis-files/{artifact_id}` | 구성원 | 분석 단계가 저장한 명령 출력이나 화면([분석 파일](#get-runsidanalysis-filesartifact_id)) |
| `GET /runs/{id}/comparison` | 구성원 | [비교와 판정 경로](#비교와-판정-경로) |
| `GET /projects/{id}/trend` | 구성원 | 최근 실행의 추세([프로젝트 추세](#프로젝트-추세)) |
| `GET /runs/{id}/pull-request-comment` | 구성원 | pull request run의 결과 댓글을 게시하지 않고 렌더링한 미리 보기([pull request run](#pull-request-run)) |
| `GET /runs/{id}/findings/{fid}/fix-request`, `GET/POST /runs/{id}/findings/{fid}/issue` | 구성원 / 소유자·manager·runner(+CSRF) | [발견의 수정 요청문과 GitHub 이슈](#발견의-수정-요청문과-github-이슈) |
| `GET/POST /projects/{id}/finding-reviews` | 구성원 / 소유자·manager·runner | [비교와 판정 경로](#비교와-판정-경로) |
| `GET/POST /projects/{id}/schedules`, `PATCH/DELETE /projects/{id}/schedules/{sid}` | 구성원 / 소유자·manager | [예약](#예약) |
| `POST /github/webhooks/{project_id}` | GitHub 서명 | [GitHub 저장소 웹훅](#github-저장소-웹훅) |
| `/nodes/…`, `/attempts/…` | 노드 Bearer | [노드 API 요약](#노드-api-요약) |

## 프로젝트 등록

- 본문은 `{name?, source | local_path, analysis?, description?, attachment_ids?}`다. `source`와 `local_path` 중 정확히 하나를 준다(둘 다·둘 다 없음은 400). 첨부는 받지 않는다(`attachment_ids`가 비어 있지 않으면 422 `ATTACHMENTS_UNSUPPORTED`). 빈 이름은 422다.
- **local 소스**: 기존 source root ID와 그 아래의 상대 경로를 받는다. 경로는 `.`이거나, 절대 경로·드라이브·역슬래시·`..`·빈 구간이 없어야 한다. 등록되지 않은 root는 404다.
- **서버 폴더**는 `local_path`로 서비스 계정이 읽을 수 있는 서버 절대 경로를 보낸다. 상대 경로로 등록한 기존 `source`도 읽는다. 대상이 없으면 `FOLDER_NOT_FOUND`, 읽을 권한이 없으면 `FOLDER_NOT_READABLE`, 보호된 데이터 폴더와 겹치면 `FOLDER_HOLDS_CODEYE_DATA`다.
- **CODEYE 데이터 폴더**(state 디렉터리가 있는 controller): 프로젝트 폴더가 상태 디렉터리나 백업 디렉터리를 품거나 그 안에 있으면, `local_path`든 root와 상대 경로든 symlink를 푼 뒤 422 `FOLDER_HOLDS_CODEYE_DATA`다. `message`는 문제의 두 폴더를 적고 프로젝트가 든 하위 폴더를 고르라고 안내한다. 노드도 소스를 확보하기 전에 같은 검사를 하고 실패 사유는 `source_holds_codeye_data`다.
- `open_existing`(기본 `local_path`는 true, `source`는 false)이 true이고, 요청자가 같은 root와 경로 또는 같은 provider와 저장소 주소(대소문자, 끝의 `/`·`.git` 무시)의 프로젝트를 소유하면 200과 그 프로젝트를 준다. 웹의 첫 화면은 둘 다 true로 보낸다. 두 사용자가 같은 소스로 등록하면 각자 자기 프로젝트를 소유한다.
- **git 소스**: 승인된 provider와 `https://<provider host>/<owner>/<repo>[.git]`. 브랜치는 선택이며 `git check-ref-format`의 부분집합을 만족해야 한다. 비우면 소스를 확보할 때마다 저장소의 기본 브랜치(`git ls-remote --symref … HEAD`)를 쓰고 보고서 입력에 그 브랜치와 커밋을 남긴다. ssh·scp·`git://`는 422 `SOURCE_UNSUPPORTED`다. 등록된 호스트의 플랫폼 GitHub 계정으로 비공개 저장소를 읽는다. 인증 실패는 `source_auth_required`, 연결 실패는 `source_unreachable`이다.
- **analysis**: `{send_source_to_model, run_build_scripts, fetch_dependencies?, comment_on_pull_request?, omit_comment_report_link?, inline_comment_limit?, ignore_repository_settings?}`(OpenAPI `AnalysisChoices`).
  - 앞의 둘은 있어야 한다(아니면 422 `VALIDATION_FAILED`).
  - 분석 선택 필드의 객체가 아니면(JSON이 아님, 다른 타입, 모르는 필드, 필드 값의 타입이 다름) 다른 요청 본문처럼 400 `INVALID_REQUEST`다.
  - 뒤의 넷은 pull request 댓글과 저장소 설정 파일의 선택이다([pull request run](#pull-request-run)).
  - 없으면 등록 기본값이다. 로컬 폴더와 Git 저장소 모두 `send_source_to_model: true`, `run_build_scripts: true`다([A157](decisions/analyzers.md#분석기)). Git 저장소는 이 값을 설정의 `analysis`에 저장한다. 로컬 폴더는 저장하지 않으며 읽을 때의 기본값이 같다.
  - `analysis`를 기록하지 않은 기존 설정을 읽을 때의 기본값은 그대로다. 로컬 폴더는 둘 다 `true`, Git 저장소는 `run_build_scripts: false`다. 그래서 이미 등록한 프로젝트의 run은 바뀌지 않는다.
  - `GET /setup`의 `analysis_defaults`는 등록 기본값에 요청자의 제공 범위(관리자가 아닌 사용자에게는 관리자 스위치)를 적용한 값이다.
  - `fetch_dependencies`는 선택이고 없으면 `true`다(두 종류 모두). 설정에는 `false`일 때만 쓴다.
  - 이 선택은 노드 운영자 스위치(`--dependency-fetch`)와 함께 모든 노드에서 의존성 받기를 정한다([의존성 준비](ARCHITECTURE.md#의존성-준비)). 빌드·실행 준비 단계가 받는 것은 `run_build_scripts`가 정한다([패키지 통로](EXECUTION.md#패키지-통로)).
  - 설정의 `analysis`에 저장하고 응답의 `analysis`로 보인다.
  - `--project-analysis-policy`로 띄운 노드(`codeye up`이 띄운다)는 로컬·Git 모두 이 선택과, 배정의 `offered`(관리자가 아닌 사람이 시작한 run에 관리자 스위치가 허용한 것)를 함께 따른다.
  - 그 밖의 노드는 운영자의 root별 허가(`--model-source-root`·`--repo-code-source-root`)를 상한으로 이 선택을 따른다.
  - `/projects/{id}/analysis`가 바꾸고(설정의 나머지는 그대로, 새 revision, `project.revised` 감사), 그 뒤의 run이 새 선택을 따른다.
    - `PATCH`는 보낸 선택만 바꾸고 나머지는 저장된 값을 그대로 둔다. 두 사람이 서로 다른 선택을 동시에 바꿔도 둘 다 남는다. 하나도 보내지 않으면 400 `INVALID_REQUEST`다. 웹 화면은 이 요청으로 바뀐 선택만 보낸다.
    - `PUT`은 분석 선택 전체를 교체한다. 보내지 않은 선택 필드는 기본값으로 돌아간다.
- 등록은 소스 위치의 선언이다. Git 서버에는 분석 시 연결한다. 로컬 절대 경로는 등록 시 존재와 읽기 권한을 확인하고, 워커는 확보할 때 symlink·junction 경계를 다시 검사한다([실행](EXECUTION.md)). 이름이 없으면 경로 마지막 구간, root label, 저장소 이름 순으로 정한다. 저장되는 설정 revision 1은 `{"config_version":1,"source":…,"analysis"?,"description"?}`이다. `analysis`는 요청에 있거나 Git 저장소일 때 있다.
- 파일이 커서 빠지면 `source_manifest.entries[].excluded_reason`은 `file_size_limit_exceeded`다. 보고서의 `limitations`에는 같은 코드 뒤에 콜론과 파일 수를 붙이며, 파일마다 환경 공백의 `subject`에 스냅샷 상대 경로를 담는다. 확보가 항목 수나 전체 용량 때문에 중단되면 실행 사유는 `source_entries_limit_exceeded` 또는 `source_bytes_limit_exceeded`다. 적용한 한도와 측정값은 워커 로그에 있다. Git fetch 용량 중단은 `source_limit_exceeded`다.
- 모듈 한도로 빠진 도구 작업의 사유는 `analyzer_module_limit_exceeded`다. 관찰 산출물에는 선택 필드 `coverage.omitted_modules`로 상대 경로 배열이 들어간다. 보고서 공백은 같은 코드를 사용하며 `subject`는 `검사기 이름 · 모듈 경로`, `detail`은 null이다.
- 분석하지 못한 단위는 관찰 산출물의 선택 필드 `coverage.units_not_analyzed`에 64개까지 담는다. 항목은 `unit`·`path`·`scope`·`reason`이다.
  - Go 분석기 작업(go vet·Staticcheck·errcheck)이 타입 검사에 실패한 패키지를 빼고 성공하면 그 패키지를 적는다. `scope`는 `package`·`test_files`다([두 번째 실행](analyzers/go.md#타입-오류-패키지를-뺀-두-번째-실행)).
  - 보고서 공백은 한 항목에 한 줄이다. 코드는 `packages_not_analyzed`·`package_tests_not_analyzed`, `subject`는 `작업 key · 디렉터리`, `detail`은 사유다.
  - JS/TS 분석기(tsc·type-aware ESLint)는 저장소 안 파일을 찾지 못한 import마다 `scope` `import`를 적는다. `unit`은 지정자, `path`는 import한 파일, `reason`은 `module_not_found`다.
  - 보고서는 없는 모듈마다 `repository_import_unresolved` 한 줄을 둔다([A180](decisions/analyzers.md#분석기)).
- 의존성 준비와 테스트의 미실행 목록은 결과 manifest의 `tasks[].omitted_modules`에 정렬된 스냅샷 상대 경로 배열로 담는다. `deps.<생태계>.omitted`·`test.<생태계>.omitted` 작업의 상태는 `unsupported`이고 각각 `dependency_module_limit_exceeded`·`test_module_limit_exceeded`를 기록한다. 보고서는 각 경로를 환경·보고서 공백의 `subject`에 `생태계 · 모듈 경로`로 표시한다. [결과 manifest 예시](../examples/result-manifest-module-limit.json)
- 결과 manifest의 실행 기록에는 선택 필드 `tasks[].executions[].stopped_at_limit`가 있고 값은 `true`만 쓴다([결정 A195](decisions/models.md#모델-연결과-호출)).
  - 작업의 handler가 자기 호출을 한도로 직접 끝냈고 결과 판단에 넣었다고 적은 실행이다.
  - `cancelled`·`timed_out`이고 정리가 `confirmed`이며 stdout이 잘리지 않은 실행에만 붙는다.
  - `succeeded` 작업이 `exited`가 아닌 실행을 가질 수 있는 유일한 경우다.
  - 노드는 controller가 claim 응답의 job에 `limit_stops: true`를 실을 때만 이 필드를 쓴다.
  - 이 필드가 없는 manifest는 이전과 같이 읽는다.
- Go 분석기 task(go vet·Staticcheck·errcheck)는 결과 manifest에 선택 필드 `tasks[].build_cache`(`scope` `attempt`·`project`, `state` `cold`·`warm`, `bytes_before` 0 이상, 선택 `reason`, 선택 `discarded`)를 담는다.
  - attempt에서 한 번 정하므로 같은 attempt의 Go task는 같은 값이다(`discarded`는 실패한 task에만).
  - `warm`은 쓰지 않은 항목을 정리한 뒤에도 앞 attempt가 남긴 캐시 항목이 하나 이상 있었다는 뜻이고 도구가 그 항목을 읽었는지는 말하지 않는다.
  - `attempt` 범위는 늘 `cold`·0이다.
  - `reason`은 `attempt` 범위에만 있고 프로젝트 캐시를 쓸 수 있었는데 쓰지 않은 이유다(`cache_area_full`, `disk_space_low`, `lock_unavailable`, `discard_pending`, `unavailable`).
  - `discarded: true`는 `project` 범위에만 있고 그 task가 실패해 캐시를 다음 사용 전에 비우게 했다는 뜻이다.
  - 노드 경로는 담지 않는다. 보고서는 쓰지 않는다([Go 빌드 캐시](analyzers/go.md#go-빌드-캐시), A105).
- 프로젝트 응답의 `source_status`는 등록만 확인한 소스이므로 `declared_unverified`다. 실행별 배치 가능 여부는 대기 사유로 따로 보고한다. `capability_gaps`의 값은 다음과 같다.
  - `source_access_unverified`: 항상
  - `execution_unavailable`: 철회되지 않은 등록 노드가 없음
  - `report_unavailable`: 게시된 보고서가 없음

## 프로젝트 관리

이름 바꾸기, 보관, 삭제와 실행 기록이다. 형식은 OpenAPI `Project`·`RunListItem`·`ProjectDeletion`이고 예시는 [`examples/project-lifecycle.json`](../examples/project-lifecycle.json)이다. 보관과 삭제를 나눈 이유는 [결정 기록](DECISIONS.md)의 A83에 있다.

| 경로 | 권한 | 본문 | 결과 |
|---|---|---|---|
| `GET /projects/{id}/runs` | 구성원 | — | `{items, next_cursor}`. 실행 기록, 최신순 |
| `PATCH /projects/{id}` | 소유자·manager | `{name}` | 200과 프로젝트. 같은 이름이면 바꾸지 않는다 |
| `PUT /projects/{id}/archived` | 소유자·manager | `{archived: true\|false}` | 200과 프로젝트. 이미 그 상태면 바꾸지 않는다 |
| `DELETE /projects/{id}` | 소유자 | — | 202 `ProjectDeletion` |
| `GET /project-deletions` | 세션 | — | `{items}`. 호출자가 소유했거나 요청한 삭제(관리자는 모두) 중 진행 중·실패한 것과 30일 안에 끝난 것, 최신순 100개 |
| `GET /project-deletions/{id}` | 소유자·요청한 사람·관리자 | — | `ProjectDeletion`. 그 밖에는 404 |
| `POST /project-deletions/{id}/retry` | 소유자·요청한 사람·관리자 | — | 200 `ProjectDeletion`. `failed`만 받고 그 밖은 409 `CONFLICT` |

- 권한 오류는 다른 프로젝트 경로와 같다. 비구성원(관리자 포함)은 404, viewer·runner의 이름 바꾸기·보관은 403, 소유자가 아닌 사람의 삭제는 403이다. 본문 형식 오류는 400, 빈 이름·200자 초과·제어 문자는 422 `VALIDATION_FAILED`다. 이름은 앞뒤 공백을 지우고 저장한다. 이름 규칙(글자 수로 200자)은 등록과 같다.
- **실행 기록**: 항목의 필드는 다음과 같다.
  - `id`, `status`, `has_report`, `report_revision`
  - `profile`: 요청의 분석 방식. 요청에 적히지 않은 run은 null이다.
  - `trigger`: 수동·예약·웹훅. `GET /runs/{id}`와 같은 형식이다.
  - `pull_request`: 고정한 번호 또는 null
  - `created_at`: 요청 시각
  - `started_at`: 노드가 마지막 시도를 맡은 시각. 같은 스냅샷으로 다시 실행한 run은 결과를 만든 시도의 시각이다.
  - `finished_at`: 종료 상태 run의 마지막 기록 시각
  - `duration_seconds`: 두 시각이 다 있을 때만 있다. 결과를 만든 시도의 실행 시간이며 앞선 시도와 그 사이 대기는 들지 않는다.
  - `source_revision`: 고정한 스냅샷의 digest
  - `quality_verdict`: 게시된 최신 보고서의 판정
  - 입력이 같아 생략된 `skipped` run에만 `basis_run_id`(보고서가 그대로 유효한 run)가 있고, 그 run은 스냅샷·보고서가 없다([입력이 같은 예약 실행의 생략](EXECUTION.md#입력이-같은-예약-실행의-생략)).
  - 상태·시각·판정은 모두 run 행, 이벤트, 보고서 행에서 읽는다. 아직 모르는 값은 null이며 추정하지 않는다.
- **보관**: `archived_at`에 시각을 남기는 되돌릴 수 있는 상태다.
  - 보관한 프로젝트는 기본 목록(`archived=false`)에서 빠지고 `?archived=true`에 나온다.
  - 새 run(직접 요청, 다시 시도, pull request run, GitHub 웹훅)은 409 `PROJECT_ARCHIVED`이고, 웹훅 배달은 재시도하지 않는 `project_archived`로 기록된다.
  - 예약 occurrence는 run을 만들지 않고 `skipped`(`project_archived`)로 남는다.
  - 예약을 새로 만들거나 꺼진 예약을 켜는 요청도 409 `PROJECT_ARCHIVED`다(끄기·삭제·다른 변경은 받는다).
  - 정리 확인(`recovery_required`)은 그대로 기록되지만 다시 큐에 넣지는 않는다. 작업을 모두 마친 run은 보관 여부와 관계없이 결과로 끝난다([정리 확인](#정리-확인)).
  - 같은 `Idempotency-Key`로 보관 전에 만든 run을 다시 물으면 그 run을 준다.
  - 보관 전에 받은 run은 취소하지 않고 끝까지 진행한다.
  - 실행·보고서·비교·구성원·감사 기록 읽기와 사람의 판정은 그대로다.
  - 감사는 `project.archived`, `project.unarchived`다.
- **이름 바꾸기**: 감사 `project.renamed`(detail `name`, `previous_name`). 설정 revision은 바뀌지 않는다.
- **삭제**: 영구적이고 되돌릴 수 없다.
  - 요청은 정리 확인을 기다리는 run(`recovery_required`)이 있으면 409 `PROJECT_HAS_ACTIVE_RUNS`이고 아무것도 바꾸지 않는다(그 run의 정리를 먼저 확인한다).
  - 받아들이면 한 트랜잭션에서 다음을 하고 202 `ProjectDeletion`으로 답한다.
    - 프로젝트에 삭제 표시 `deleted_at`을 한다.
    - 삭제 작업 행 `project_deletions`를 만든다.
    - 대기 run은 `cancelled`, 시도 중인 run은 `cancel_requested`로 바꾼다. 이벤트 payload는 `reason: project_deleted`다.
    - 감사 `project.deletion_requested`(detail `name`, `runs`)를 남긴다.
  - 그 순간부터 프로젝트는 목록·읽기·새 run·예약 회차·웹훅·보고서 게시·pull request 댓글에서 사라지고(모두 404 또는 건너뜀), 웹훅 설정 파일(`secrets/github-webhooks/<id>.json`)도 지운다.
  - 이름은 바로 다시 쓸 수 있다.
  - 같은 요청을 다시 보내면 같은 삭제를 202로 돌려준다.
- **백그라운드 삭제**: controller가 삭제 작업을 짧은 트랜잭션 단위로 진행한다(`FOR UPDATE SKIP LOCKED`라 controller가 둘이어도 한 작업은 한 곳에서만 돈다. 재시작하면 DB에 남은 단계부터 잇는다).
  - 단계(`phase`):
    1. `cancelling_runs`(run이 모두 끝나기를 기다림. 노드가 취소를 확인하면 넘어가고, 정리 확인을 기다리는 run이 생기면 `waiting_reason: run_recovery_required`와 `blocking_runs`로 멈춰 운영자의 `codeye run recover`를 기다린다).
    2. `collecting_files`(다른 행이 참조하지 않을 수 있는 산출물 내용을 모음).
    3. `deleting_rows`(표마다 한 번에 5,000행씩, `step`/`steps`가 지금 표).
    4. `removing_files`(다른 프로젝트가 같은 내용을 쓰면 남기고(`files_kept`) 나머지 파일을 지움. 산출물 파일 잠금이 2초 안에 풀리지 않으면 지우지 않고 기다린다. 쥔 쪽이 백업이면 `backup_in_progress`, 업로드 확정 같은 다른 작업이면 `artifact_files_busy`다).
    5. `finishing`(설정 revision과 프로젝트 행을 지우고 감사 `project.deleted`(행위자 `system`, detail `name`, `runs`)를 남김).
    6. `done`.
  - `state`는 `running`·`failed`·`completed`이고, 행과 파일이 모두 사라진 뒤에만 `completed`다.
- **실패와 다시 시도**: 삭제는 다음 경우 `failed`가 된다.
  - 지우지 못한 파일이 남음: `artifact_files_not_removed`
  - 지우는 동안 새 행이 계속 생겨 행 단계를 10번 다시 시작함: `rows_keep_appearing`. `conflict_table`은 마지막에 행을 더한 표다.
  - DB 오류가 5번 이어짐: `storage_error`
  - 산출물 저장소가 없음: `artifact_store_unavailable`
  - 실패한 삭제는 `POST /project-deletions/{id}/retry`가 멈춘 단계부터 다시 시작한다. 감사는 `project.deletion_retried`(detail `failure`)다.
  - 실패한 동안에도 프로젝트는 숨겨진 채다.
  - 산출물 사용량은 행에서 계산하므로 행이 지워지는 만큼 한 번만 줄어든다.
- 삭제 중에 프로젝트를 가리키는 행을 만드는 쓰기(새 run, 구성원, 판정, 예약 회차, 웹훅 배달, 보고서 게시, 댓글)는 같은 트랜잭션에서 프로젝트 행을 잠그고 삭제 표시를 확인한다. 그래도 새 행이 마지막 단계와 겹치면 외래 키 위반을 받은 단계가 행 단계를 처음부터 다시 한다. 서비스 감사 기록의 그 프로젝트 행은 지우지 않는다. 노드에 남은 스냅샷 사본과 작업 사본은 노드의 [보존 정리](OPERATIONS.md#보존-정리)가 회수한다. 분석한 원본 폴더와 저장소는 건드리지 않는다. 이유는 [결정 기록](DECISIONS.md)의 A98이다.
- 삭제를 요청한 뒤 그 프로젝트와 run의 모든 경로는 404다. 노드 경로는 run이 끝날 때까지 그대로 받는다.

### 점검 목록

프로젝트가 분석 사이에 간직하는 점검 목록과 실행 방법이다. 분석이 언제 읽고 쓰는지는 [실행](EXECUTION.md#점검-목록과-실행-방법의-저장)에, 형식은 OpenAPI `ProjectChecklist`·`ProjectChecklistEdit`와 [`examples/project-checklist.json`](../examples/project-checklist.json)에 있다. 노드는 `snapshot_fixed`의 답(`checklist`, OpenAPI `SavedChecklist`)으로 run이 시작한 판, 달라진 파일, [지난 분석이 남긴 것](EXECUTION.md#지난-분석에서-이어받는-것)을 받는다.

- `GET /projects/{id}/checklist`는 최신 판이다. 저장한 것이 없으면 `revision`이 0이고 목록이 비어 있다.
  - `author`는 이 판을 만든 분석(`run_id`)이나 사람(`user_id`, 표시 이름 `name`)이다.
  - `last_analysis`는 이 목록을 마지막으로 훑은 분석의 최신 보고서에서 읽은 항목별 결과다. `problems`는 그 항목에서 드러난 문제의 수이고 틀리거나 고쳐진 문제와 사람이 숨긴 문제는 세지 않는다. 그런 분석이 없거나 보고서를 읽을 수 없으면 `null`이고 목록은 그대로 보인다.
- `PUT /projects/{id}/checklist`는 고친 목록 전체를 새 판으로 저장한다. 200은 저장한 뒤의 최신 판이다.
  - `revision`은 읽은 판 번호다. 그 뒤에 분석이나 다른 사람이 새 판을 만들었으면 409 `CONFLICT`이고 아무것도 바뀌지 않는다.
  - 읽은 판의 모든 항목이 `items`나 `removed`에 있어야 한다. 빠진 항목은 `left_out`으로 거절한다. 말없이 사라지는 항목이 없다.
  - `items`에 id 없이 보낸 항목은 새 항목이다. 서버가 이름으로 id를 정한다. `removed`에 있던 id를 `items`에 넣으면 되살린다.
  - `recipes`에서 빼면 그 구성요소의 실행 방법을 지운다.
  - 바뀐 것이 없으면 새 판도 감사 기록도 만들지 않는다.
- 받지 못하는 부분이 있으면 아무것도 저장하지 않고 422 `VALIDATION_FAILED`이며 `details.faults`가 자리(`field`)와 이유(`reason`)를 준다. 보낸 값은 되돌려 주지 않는다.

  | reason | 뜻 |
  |---|---|
  | `required` | 이름, 확인 방법, 실행 방법의 명령 가운데 있어야 할 것이 비었다 |
  | `invalid` | 종류, id, 위치의 형식이 틀렸다 |
  | `duplicate` | 같은 항목이나 구성요소가 두 번 있다 |
  | `unknown` | 뺀다고 한 항목이 목록에 없다 |
  | `left_out` | 읽은 판의 항목이 빠졌다. `field`가 그 id다 |
  | `too_long`, `too_many` | 한 항목 16 KiB, 목록 512 KiB, 항목 200개, 뺀 항목 400개, 실행 방법 50개를 넘었다 |
  | `secret_value` | 비밀로 보이는 값이 들었다. 명령에서는 `$이름`으로 설정을 가리킨다 |
  | `setting_value` | 설정에 이름 말고 값이 들었다 |

- 본문은 1 MiB까지 받는다. 새 판마다 감사 `project.checklist_saved`(detail `revision`)를 남긴다. 분석이 만든 판에는 감사 기록이 없고 판의 `author`가 그 run이다.

### 프로젝트의 GitHub 권한

`GET /projects/{id}/github-permissions`는 이 프로젝트의 저장소에서 CODEYE의 GitHub 일을 할 수 있는지 확인한다. 권한과 상태, 확인하는 방법은 [권한 확인](GITHUB.md#권한-확인), 권한마다 쓰는 인증정보는 [프로젝트의 권한 확인](GITHUB.md#프로젝트의-권한-확인)에 있다.

- 응답: `{host, repository, unavailable_reason, checked_at, capabilities: [{name, state, reason, credential}]}`. [예시](../examples/accounts.json)의 `project_github_permissions`
- `credential`: 그 일을 하는 인증정보. `platform`(플랫폼 토큰)·`personal`(소유자의 개인 토큰)·`none`(저장된 토큰 없음)
- `reason`: 관리자의 확인과 같은 사유에 `git_personal_token_unavailable`·`git_personal_token_owner_disabled`·`credential_file_unreadable`이 더 있다.
- GitHub 저장소가 아니거나 그 호스트의 GitHub API를 쓸 수 없으면 200이고 `unavailable_reason`이 `issue_not_github_repository`, `capabilities`가 빈 목록, `checked_at`이 null이다. GitHub에 묻지 않는다.
- `checked_at`은 GitHub에 물은 시각이다. 두 인증정보로 물었으면 이른 쪽이고, 묻지 않았으면 null이다.
- 소유자와 manager만 부른다. runner·viewer는 403, 구성원이 아니면 관리자도 404다.
- 호스트와 저장소는 프로젝트에서 읽는다. query가 있으면 400이다.
- GitHub에는 GET 요청만 보낸다. 저장하지 않으며, 같은 호스트·저장소·토큰은 관리자의 확인과 함께 30초 동안 같은 결과를 쓴다. 확인 전체에 20초 제한이 있다.
- scope, 토큰 종류, 계정 이름은 답에 없다. 감사하지 않는다.

## 실행 요청과 취소

요청 본문은 다음 형태다.

```json
{"profile":"stages","source_policy":"latest_at_acquire","scope":{"kind":"full"}}
```

- `profile`은 `stages` 하나다. 모든 분석이 [열세 단계](REQUIREMENTS.md#분석-단계)를 차례로 거친다. 필드를 빼면 `stages`이고, 저장한 요청에는 그 값이 들어간다. `pull_request`와 함께 보내면 바뀐 것과 관련된 것만 본다([pull request의 범위](EXECUTION.md#pull-request의-범위)).
- 이전 이름 `deep-review`, `with-tests`, `focused`는 400 `PROFILE_REPLACED`다. `profile`을 빼거나 `stages`를 보낸다. 그 밖의 이름은 422 `VALIDATION_FAILED`다. 이전 이름으로 저장된 run, 보고서, 예약 이력은 그 이름 그대로 읽는다([A234](decisions/stages.md#분석-단계)).
- `scope.kind`는 `full` 또는 `paths`다. 형식은 OpenAPI가 정한다.
- `scope.kind=paths`에는 다음 실행이 확보할 스냅샷의 파일이나 폴더를 `scope.paths`에 최대 100개까지 적는다. 경로는 프로젝트 기준이며 고정한 시점의 로컬 사본 또는 등록 브랜치의 Git 커밋에서 찾는다. 기존 보고서 리비전은 이전 실행의 스냅샷과 범위를 보존한다.
- `scope.review_coverage: "extended"`는 받아서 요청에 남기지만 열세 단계의 분석은 쓰지 않는다. 이전 분석 방식의 검토 폭을 정하던 값이다.
- 저장소 코드 실행이 허용된 run은 작업 사본에서 지원하는 기존 테스트도 실행한다. 게시 결과의 `coverage.test_status`와 `test.*` 작업, `test.run` 실행 행에서 확인한 범위와 종료 결과를 읽을 수 있다. [보고서 판정](REPORT.md#상태와-판정)
- 클라이언트는 raw shell 명령이나 임의 자격증명을 run 요청에 넣지 못한다. 프로젝트에 저장된 승인 설정을 서버가 해석한다.
- 요청은 영속 큐에 들어가고 202를 반환한다. 202는 실행이 시작됐다는 뜻이 아니다. 등록된 노드가 없으면 run은 `queued`에 머물고 `waiting_reason`이 `execution_unavailable`이다.
- 배정 시점(claim)에 서버가 요청자의 권한을 다시 확인한다.
- 수동 새로 분석과 다시 시도는 별도 동작이다([다시 시도](#다시-시도)).
- `pull_request: {number, comment?}`를 더하면 pull request run이다([pull request run](#pull-request-run)).
- 취소 재호출은 멱등이며 이미 종료된 run은 현재 상태를 반환한다. 취소 응답이 202여도 실제 프로세스가 끝났다는 뜻이 아니다. 정리 확인 절차는 [실행](EXECUTION.md)에 있다.

### 다시 시도

`POST /runs/{id}/retry`는 끝난 run(`failed`·`cancelled`·`partial`·`completed`·`skipped`)을 다시 실행한다. 생략된 run의 다시 시도는 늘 새 수동 run이고 입력이 같아도 분석한다.

- `retry: "same_run"`: `failed`·`cancelled` run의 스냅샷을 철회되지 않고 heartbeat가 신선한 노드가 갖고 있고, 모든 attempt의 정리가 확인됐고, 그 뒤 프로젝트 설정이 바뀌지 않았으면 그 run 자체를 같은 스냅샷으로 다시 큐에 넣는다. 응답의 `id`는 같은 run이다.
- `retry: "new_run"`: 그 밖에는 저장된 같은 요청으로 새 run을 만든다. 소스를 다시 확보한다(소스 확보 실패, 도구를 설치하거나 분석 선택을 바꾼 뒤의 부분 완료). 이전 이름의 `profile`로 만든 run은 늘 이 경우이고, 같은 범위와 pull request를 `stages`로 분석한다. 같은 run version에 대한 반복 요청은 같은 새 run을 준다. 응답과 `Location`은 새 run이다.
- 아직 끝나지 않았거나 `recovery_required`인 run은 409 `RUN_NOT_FINISHED`, 보관한 프로젝트는 409 `PROJECT_ARCHIVED`, viewer는 403이다. 어느 경우든 성공하면 `run.requested` 감사(`trigger: "retry"`)를 남긴다. 클라이언트는 응답의 run을 따라간다. `recovery_required`는 [정리 확인](#정리-확인)을 쓴다.

### 정리 확인

`recovery_required` run의 화면(`GET /runs/{id}`, SSE `run.view`)에는 왜 기다리는지를 말하는 `recovery`가 있다(A139). 다른 상태에서는 필드가 없다.

- `attempt_id`: 확인을 기다리는 attempt.
- `cause`: `lease_expired`(노드가 완료를 보고하기 전에 응답을 멈춰 lease가 만료됨) 또는 `cleanup_unconfirmed`(노드가 완료를 보고했지만 실행한 프로그램이 모두 끝났는지 확인하지 못함). 열린 문자열이다.
- `cleanup_notes`: `cleanup_unconfirmed`일 때 노드가 보낸 까닭. 항목은 `code`(닫힌 목록, [실행](EXECUTION.md#결과-상태))와, 한 작업의 프로그램이 까닭일 때 그 작업의 `task_key`다. 까닭이 기록되지 않았으면(이전 노드) 빈 배열이고 `lease_expired`에서도 빈 배열이다.
- `on_confirm`: 정리 확인이 run에 할 일(A140). `finish`는 attempt가 작업을 모두 마쳤다는 뜻(노드의 완료 `succeeded`·`partial`, 결과 manifest 있음, 보고서 거절 없음)이고, 확인은 run을 그 결과로 끝내며 다시 실행하지 않는다. `retry`는 run을 `failed`로 두고 다시 실행한다. 열린 문자열이고, 이 필드가 없는 이전 서버는 늘 다시 실행한다.
- `on_confirm`이 `finish`인 run은 기다리는 동안에도 보고서가 게시된다(한계 `cleanup_uncertain`). 결과 manifest가 정리를 확인했다고 적은 경우만은 게시가 확인 뒤로 미뤄진다([완료와 정리](EXECUTION.md#완료와-정리)). run의 `report`와 `GET /runs/{id}/report`, 실행 목록의 `has_report`, `codeye run report`로 읽는다. run은 확인 전까지 `recovery_required`이고 노드 예약도 그대로이며, 게시는 run의 `version`을 올린다.
- 운영자 CLI `codeye run status`도 같은 원인과 까닭, 확인이 할 일(`on confirm`)을 적는다. `--format json`은 같은 `recovery`를 싣는다.

`POST /runs/{id}/recover`는 `recovery_required` run에 대해 "그 attempt의 프로세스가 노드에 남지 않았다"는 사람의 확인을 받는다(A48).

- 본문은 정확히 `{"cleanup_confirmed": true}`다. `Content-Type: application/json`이 없으면(본문 없는 요청 포함) 415, 빈 본문·`false`·`{}`·다른 필드는 400 `INVALID_REQUEST`다. 권한은 [다시 시도](#다시-시도)와 같다(프로젝트 실행 권한, viewer는 403).
- 한 트랜잭션에서 attempt를 `released`·`confirmed`로 두고 예약을 풀고 run을 정한다(이벤트 `attempt.cleanup_confirmed`, 사유 `operator_confirmed`). `run.recovery_confirmed` 감사(`detail`: `epoch`, `status`)를 남긴다.
- `on_confirm`이 `finish`였으면 run은 `finalizing`으로 가고, 보고서가 이미 게시됐으면 같은 트랜잭션에서 그 보고서의 상태(`completed`·`partial`·`failed`)로 끝난다. 아직이면 게시기가 게시하면서 끝낸다. 다시 넣지 않으며 200과 `Location`, 본문은 확인한 run의 ack에 `retry: "finished"`와 `attempt_id`·`epoch`를 더한 것이다.
- 그 밖에는 남은 task를 닫고 run을 `failed`로 바꾼 뒤 다시 시도와 같은 규칙으로 다시 넣는다. 202와 `Location`, 본문은 다시 실행할 run의 ack에 `retry`(`same_run`·`new_run`), 확인한 `attempt_id`·`epoch`를 더한 것이다. 확인은 기록됐지만 다시 넣지 못했으면 200과 `retry: "not_queued"`(본문의 run은 확인한 `failed` run)다.
- `recovery_required`가 아닌 run은 409 `RUN_NOT_RECOVERY_REQUIRED`다. 같은 확인을 두 번 보내면 두 번째가 409다.
- 노드가 확인을 알게 되는 길은 다음과 같다([실행](EXECUTION.md#운영자-복구-확인을-노드가-알게-하는-길), A110).
  - 같은 트랜잭션에서 attempt를 돌린 노드·worker·lease epoch와 함께 확인을 `attempt_operator_recoveries`에 기록한다.
  - 그 노드가 다음 heartbeat 응답의 `operator_recoveries`로 받는다.
  - 노드는 스스로 검증했을 때만 journal에 닫는 기록을 남겨 작업 사본의 보호를 끝낸다. 검증 조건은 자기 attempt이고, 기록된 프로세스(작업과 worker)가 없고, 기록되지 않은 것이 없는 것이다.
  - 검증할 수 없으면 코드 `unverifiable`로 보호를 유지한다. 그때 보호를 끝내는 길은 API가 아니라 노드의 로컬 셸에서 하는 운영자의 명시적 단언이다.
  - 보호가 끝난 사본은 확인 시각부터 보존 정리 기간이 지난 뒤에야 지울 수 있다. 확인 자체는 아무것도 지우지 않는다.
- run 화면(`GET /runs/{id}`, SSE `run.view`)의 `operator_recoveries`가 노드의 답을 보인다. 항목은 `attempt_id`, `run_id`, `confirmed_at`, `node_state`(`pending`·`acknowledged`·`recovery_processes_alive`·`unverifiable`·`rejected`), `node_code`, `verification`, `processes_alive`, `answered_at`이다.
  - 노드를 가리키는 `node_id`·`node_name`·`lease_epoch`는 관리자에게만 있다. run 화면은 구성원에게 attempt의 노드를 다른 곳에서도 보이지 않는다.
  - 운영자 CLI(`codeye run status`)와 관리자 전용 `GET /admin/retention`(`operator_recoveries_open`, 최근 20개의 `operator_recoveries`)은 늘 노드를 보인다.
  - 확인한 run이 없으면 필드가 없다.
- 운영자 CLI는 `codeye run recover --id RUN_ID --confirm-cleanup`이다([실행](EXECUTION.md#등록-토큰과-운영자-명령)).
- 노드가 메시지를 받을 수 없거나 검증하지 못했을 때는 그 노드의 셸에서 `codeye cleanup --close-recovered-attempt ATTEMPT_ID [--operator-checked]`가 같은 검사를 하고 닫는다. 메시지를 받을 수 없는 경우는 은퇴한 에이전트 디렉터리와 철회된 노드다([운영](OPERATIONS.md#운영자-복구-확인)).

### pull request run

승인된 GitHub 호스트(GitHub.com·GHES)의 Git 저장소 프로젝트는 누가 등록했든 `{"profile":"stages","source_policy":"latest_at_acquire","scope":{"kind":"full"},"pull_request":{"number":7,"comment":true}}`처럼 pull request 하나를 분석한다. 동작과 근거는 [GitHub 연결](GITHUB.md#pull-request-분석)에 있다.

- controller가 대상 호스트의 플랫폼 GitHub 인증정보로 pull request의 base/head SHA, head 저장소(fork), 변경 파일과 변경 줄을 읽는다. 인증정보가 없으면 익명으로 읽는다. 읽은 값은 run의 `runs.pull_request`에 한 번 고정하고 바꾸지 않는다. 노드는 `refs/pull/N/head`를 받아 고정한 head SHA를 분석한다. 202 뒤에 head가 움직여도 이 run은 고정한 head다.
- `comment`는 이 run이 결과 댓글을 남길지다. 없으면 프로젝트 `analysis.comment_on_pull_request`(기본 `false`)를 따른다. 화면은 기억된 값과 다를 때 `PATCH /projects/{id}/analysis`로 먼저 기억시키고, `codeye up --comment`는 HTTP를 거치지 않고 같은 저장 절차로 새 설정 revision을 남긴다. 둘 다 다른 선택 필드는 그대로 둔다.
- `analysis.omit_comment_report_link`(boolean, 없으면 `false`, `true`일 때만 저장)를 켜면 결과 댓글·줄 댓글과 미리 보기에서 서비스 주소로 가는 보고서·발견 링크를 뺀다. 끄면(기본) 공개 주소가 설정된 서비스는 링크를 싣는다.
- `analysis.ignore_repository_settings`는 boolean이고 없으면 `false`이며 `true`일 때만 저장한다([저장소 설정](REPORT.md#저장소-설정), A114).
  - 켜면 그 프로젝트의 run이 저장소 루트의 `.codeye.yml`을 읽기는 하되 적용하지 않는다. 보고서 `repository_settings.state`는 `ignored_by_project`다.
  - 끄면(기본) 파일을 적용한다.
  - 문자열 등 boolean이 아닌 값은 400 `INVALID_REQUEST`다.
  - 노드 작업에는 켤 때만 같은 이름의 필드로 실린다.
- 결과 댓글을 남기는 run은 변경 줄 위의 먼저 확인할 항목을 검토 하나의 줄 댓글로도 남긴다. 상한은 프로젝트 `analysis.inline_comment_limit`(정수 0~50, 없으면 10, 0이면 끔, 10이 아닐 때만 저장)이고 게시·재시도 때의 현재 값을 쓴다. 범위 밖 값은 422 `VALIDATION_FAILED`다([변경 줄 댓글](GITHUB.md#변경-줄-댓글)).
- idempotency 비교는 보낸 body로만 한다. 같은 키의 반복은 GitHub에 다시 묻지 않고 같은 run을 준다. 새 push 뒤의 새 분석은 새 키(새 run)다.
- 거절: viewer는 GitHub에 묻기 전에 403이다. 승인된 GitHub API를 사용할 수 없는 프로젝트(Git 저장소가 아님, 승인되지 않았거나 오프라인 정책이 막는 호스트)는 422 `PULL_REQUEST_UNSUPPORTED`, GitHub이 플랫폼 계정에 보여 주지 않는 번호는 422 `PULL_REQUEST_NOT_FOUND`, 거부된 token은 422 `GITHUB_TOKEN_REFUSED`, 권한 부족은 422 `GITHUB_FORBIDDEN`, rate limit은 503 `GITHUB_RATE_LIMITED`, 연결 실패는 502 `GITHUB_UNAVAILABLE`이다. 예약은 `pull_request`를 받지 않는다(422 `VALIDATION_FAILED`).
- `GET /runs/{id}`의 `pull_request`가 고정한 값과 댓글 상태(`comment.state`: `not_requested`·`waiting_for_report`·`pending`·`posted`·`superseded`·`failed`, `reason`, `url`, `attempts`, `next_attempt_at`, `inline`)다.
  - `inline`은 줄 댓글의 결과 `{state, limit, posted, already_posted, outside_changes, over_limit, not_posted, reason, review_url}`이고(`state`: `off`·`nothing`·`posted`·`partial`·`skipped`·`failed`·`pending`) 게시 시도가 줄 댓글에 닿기 전에는 `null`이다.
  - 수는 먼저 확인할 항목인 발견의 수이며(`stages`의 보고서에서는 재확인을 통과한 이 PR의 에러·취약점·문서와 구현 차이 가운데 [접지 않은 것](REPORT.md#folded-problems)) `posted`는 GitHub가 만들었다고 답한 것만 센다.
  - `already_posted`는 이전 run이 이 pull request에 이미 줄 댓글을 단 occurrence다(같은 fingerprint의 먼저 확인할 항목은 기록된 행과 위치로 짝지어 행 수만큼이 이미 단 것이고, 넘는 것만 새로 단다. 줄이 옮겨졌어도 다시 달지 않는다).
  - 다섯 수(`posted`, `already_posted`, `outside_changes`, `over_limit`, `not_posted`)의 합은 먼저 확인할 항목 수다(`off` 제외).
  - `not_posted`에는 사유가 있다. 다른 run이 보내는 중이면 `being_sent_elsewhere`이고 그것뿐이면 상태는 `skipped`다. 글을 만들 수 없으면 `comment_unavailable`이다.
  - 줄 댓글만 다시 해야 할 때 결과 댓글은 이미 게시되어 `comment.state`는 `pending`, `comment.url`은 게시된 댓글이고 `inline.state`는 `pending`이다.
  - pull request run이 아니면 필드가 없다.
- `GET /runs/{id}/pull-request-comment[?revision=N]`은 게시할(또는 게시한) 댓글 본문을 렌더링해 `{run_id, report_revision, format:"markdown", body, head_sha, current_head_sha, head_moved, comment}`로 준다. GitHub에 쓰지 않고, 현재 head와 결과 댓글은 대상 호스트의 플랫폼 계정으로 확인하고 게시한다. 게시에 필요한 토큰이 없으면 `failed`, `github_token_missing`이 기록된다. pull request run이 아니면 404 `NOT_A_PULL_REQUEST_RUN`이다.
- 보고서에는 `pull_request` 절이 생긴다([보고서](REPORT.md#pull-request-보고서)). 결과 댓글 게시는 보고서 게시와 별개라 실패해도 run 상태와 보고서를 바꾸지 않는다.

### GitHub 저장소 웹훅

`POST /github/webhooks/{project_id}`는 `application/json` 본문을 최대 2 MiB 받는다. `X-Hub-Signature-256`으로 원본 바이트의 HMAC을 확인하고, `X-GitHub-Event`와 `X-GitHub-Delivery`를 저장한다. 세션 cookie 대신 서명으로 인증하며 브라우저 Origin은 403이다.

202는 저장된 전달 또는 기존 전달과 같은 재전송을 뜻한다.

- 같은 ID에 다른 이벤트나 본문은 409다.
- 설정되지 않은 프로젝트는 404다.
- `application/json`이 아닌 본문은 415다.
- 2 MiB 초과는 413다.
- 틀린 서명은 401이다.
- 본문의 저장소 ID·이름이 설정과 다르면 422 `VALIDATION_FAILED`다.
- `X-GitHub-Delivery`가 UUID 글자(대소문자 무관, 소문자로 저장)가 아니거나 없으면 서명 확인 뒤 저장할 때 422 `VALIDATION_FAILED`다.
- 댓글 명령을 받는 설정에서 `issue_comment`가 왔는데 그 호스트의 플랫폼 GitHub 계정이 설정되지 않았으면 503 `UNAVAILABLE`(재시도 가능)이다.

프로젝트·PR·댓글 작성자 권한을 후속 처리에서 확인한 뒤 분석을 요청한다. 처리 정책과 파일 설정은 [저장소 웹훅](GITHUB.md#저장소-웹훅)에 있다.

### 설치 정보

`GET /setup`은 로그인한 사용자의 분석 기본값, Git 호스트 목록, 모델 상태와 도구 정보를 준다. 도구 경로와 힌트는 관리자에게만 표시한다.

- 관리형 설치의 모델 상태는 저장된 OpenCode 설정을 읽는다. 일반 계정은 모델을 쓸 수 있는지를 보고, 관리자는 모델 ID와 최근 연결 확인 결과도 본다.
- `available`은 `git_url`, `local_path`, `pull_requests`, `model_review`, `build_scripts`, `fetch_dependencies`별 가용 여부와 사유를 담는다. 절대 경로 등록은 해당 경로를 서비스 계정이 실제로 읽을 수 있는지 확인한다.
- `github_connections`는 호스트별 `enabled`, `host`, `token`(설정 여부), 선택 `account` 및 `reason`이다. 서비스 시작 시 확인한 상태로 토큰 값은 포함하지 않는다. [플랫폼 GitHub 계정](GITHUB.md#플랫폼-github-계정)
- 오프라인에서는 설정한 GHES가 `git.hosts`에 표시된다. `readable_folders`는 이전 클라이언트용 필드이며 빈 배열이다.
- `include=project_languages`를 주면 `project_languages`가 더해진다.
  - 이 사용자가 소유하거나 구성원인 보관되지 않은 프로젝트 가운데 최근 보고서가 새로운 20개의 마지막 게시 보고서에서, 환경 절의 범위 안 모듈과 정적 분석 절의 언어 묶음이 이름 붙인 생태계(`go`, `python`, `javascript`, `java`, `cpp`, `rust` 등)를 정렬해 중복 없이 담는다.
  - 언어 공통 도구 묶음(`any`)과 모델 문장은 읽지 않는다.
  - 보고서가 없으면 빈 배열이고, 관리자 권한만으로는 다른 사람의 프로젝트가 세어지지 않는다.
  - 본문이 8 MiB를 넘거나 해석되지 않는 보고서는 아무 언어도 더하지 않는다.
  - 보고서는 바뀌지 않으므로 한 번 읽은 보고서(run과 리비전)의 언어는 서비스 프로세스가 기억해 다시 읽지 않는다.
  - 보고서를 읽는 비용이 있어 도구 화면만 요청하며, 매개변수가 없으면 필드도 없다.
  - 언어를 읽다 실패하면 `/setup`은 실패하지 않고 이 필드만 빠진다.
  - 다른 `include` 값이나 반복은 400 `INVALID_REQUEST`다.
  - 예시는 [`examples/shared-service.json`](../examples/shared-service.json)의 `setup_member_after`다.

## 실행 조회와 진행

실행에 고정한 `analysis_revision`이 있으면 [역할별 기록](EXECUTION.md#프로젝트-이해와-빌드기본-검사)을 사용한다. 원래 약속 목록은 최대 60개, 두 담당자의 제출을 통합한 목록은 최대 120개다. 기존 저장 보고서의 바이트와 상태를 그대로 둔다.

[실행 예시](../examples/run-stages.json)의 `progress.phases`와 프로젝트 `activity.phases`는 같은 여섯 단계를 준다. 단계별 분석 이외의 실행, 단계 정보가 없는 실행과 이전 서버에는 필드가 없다. 각 원본 키는 기존 `stages`에서 그대로 찾는다.

| key | 화면 | 단계 기록 |
|---|---|---|
| understanding | 프로젝트 이해 | environment, documents |
| preparation | 빌드·기본 검사 | build, static_analysis |
| structure | 구조 분석 | structure |
| analysis | AI 코드 분석 | checklist, code_review, conformance, recheck |
| qa | 실행 QA | test, app, load |
| report | 보고서 작성 | summary와 게시 상태 |

`planned`, `finished`, `succeeded`는 해당 기록의 task 수다. 계획 전 분모는 null이다. 실행 중인 작업이 없고 미완료 작업이 대기 중이면 `state`는 waiting이다. `record_status`는 하나라도 미기록이면 null이다. 다만 현재 시도에 교차 검토 보고서가 게시되면 보고서처럼 누락된 세부 기록을 `not_done`으로 합산한다. 세부 `stages`의 누락 값은 계속 null이다. 해당 없음은 빼고 모두 했으면 done, 전혀 못 했으면 not_done, 일부만 했으면 partial이다. 모두 해당 없으면 not_applicable이다. 이전 test에 섞인 시험은 분리해 세지 않는다.

`GET /runs/{id}`의 문서는 SSE `run.view` 이벤트와 같다. 주요 필드의 의미는 다음과 같다. 형식은 OpenAPI의 `RunView`와 [`examples/run-progress.json`](../examples/run-progress.json)을 따른다. 입력이 같아 생략된 run은 [`examples/run-skipped.json`](../examples/run-skipped.json), 진행 중인 단계별 분석은 [`examples/run-stages.json`](../examples/run-stages.json)이다.

| 필드 | 규칙 |
|---|---|
| `status`, `version` | run 상태와 낙관적 version |
| `event_sequence` | 문서를 읽은 시점의 run 이벤트 순번. 이벤트 스트림의 cursor다. |
| `trigger` | 직접 요청 `{kind:"manual"}`, 예약 `{kind:"schedule", schedule_id, scheduled_for}`, GitHub 웹훅 `{kind:"github_webhook"}` |
| `created_at`, `started_at`, `finished_at`, `duration_seconds` | 실행 기록의 같은 이름 필드와 같은 값이다. 요청 시각, 노드가 마지막 시도를 맡은 시각(그 전에는 null), 종료 상태인 run의 마지막 기록 시각(그 전에는 null), 둘 다 있을 때의 차이(초). 화면은 진행 중인 run의 경과 시간을 이 시각과 `progress.checked_at`(서버 시계)으로 계산한다. 대기 중인 run이 기다린 시간은 `progress.last_event_at`부터 센다(다시 대기열에 들어간 run은 그 이벤트가 대기 시작이다). |
| `snapshot_id` | 고정된 snapshot이 없으면 null |
| `inputs_reason` | 입력이 같은 예약 실행의 생략에서 이 run이 생략하지 않고 분석한 이유의 코드(예: `inputs_changed:source`, `basis_report_not_repeatable:limitation:analysis_artifact_missing`, `basis_report_not_repeatable:stage:app:stage_cut_short`, `not_scheduled`, `inputs_unknown`). 생략했거나 아직 정하지 않았으면 null이다. 코드 목록은 [실행](EXECUTION.md#입력이-같은-예약-실행의-생략)에 있다. |
| `skip` | `skipped` run에만 있다. `{reason: "inputs_unchanged", basis_run_id, basis_report}`이고 `basis_report`는 기준 run의 최신 리비전 `{revision, url}`(지워졌으면 null)이다. 생략된 run은 `completed`가 아니며 보고서를 복사하지 않는다([실행](EXECUTION.md#입력이-같은-예약-실행의-생략)). |
| `quality_verdict`, `report` | 최신 게시 리비전의 판정과 `{revision, status, sha256, url}`. 판정은 저장된 보고서에서만 읽으며 run 상태로 추측하지 않는다. |
| `progress.stage` | run 상태와 같다. 활성 분석 역할을 뜻하지 않는다. 세부 단계는 `progress.stages`다. |
| `progress.completed_tasks`, `total_tasks` | 종료 task 수(성공·실패·제외 포함)와 등록된 task 수. task가 등록되기 전에는 `total_tasks`가 null이다. |
| `progress.detail`, `stages`, `last_event_at`, `checked_at` | [단계 집계](#단계-집계). `checked_at`은 서버가 집계한 시각이다. |
| `progress.plan_revision`, `planned_weight`, `finished_weight`, `weight_basis`, `estimated_percent`, `plan_changes` | [계획 revision과 가중 진행률](#계획-revision과-가중-진행률) |
| `progress.waiting_reason` | [대기 사유](#대기-사유). `queued`일 때만 값이 있다. |
| `raw_evidence_removed_at` | [보존 정리](OPERATIONS.md#보존-정리)가 이 run의 원시 산출물 내용을 지운 마지막 시각. 지운 적이 없으면 null. 보고서는 그대로다. |
| `pull_request` | pull request run에만 있다. 고정한 pull request와 결과 댓글 상태([pull request run](#pull-request-run)) |
| `source_credential` | Git 가져오기에 쓴(또는 쓰려다 실패한) 인증정보의 종류(`personal`·`platform`·`none`·`unknown`)와 호스트. 배정할 때 정하고 바뀌지 않는다. 아직 맡지 않았거나 Git이 아니면 null([개인 Git 토큰](#개인-git-토큰)) |

### 단계 집계

`progress.stages`와 프로젝트 `activity.stages`는 같은 함수([`internal/progress`](../internal/progress/progress.go))가 저장된 기록에서 계산한다. 단계 순서, 단계 상태(`plan_pending`, `no_tasks`, `waiting`, `running`, `succeeded`, `skipped`, `failed`, `cancelled`, `partial`)의 판정 조건, `source`·`report` 단계, 단계 기록과 재시도 규칙은 [아키텍처](ARCHITECTURE.md)에 있다. 응답에서 지켜야 할 것은 다음과 같다.

- `detail`은 `recorded` 또는 `not_recorded`다. 단계 키 없이 기록된 task가 있는 실행은 `not_recorded`이고 `stages`는 빈 배열이다. 클라이언트는 단계를 추정하지 않는다.
- 단계 항목은 `key`, `state`, `planned`, `finished`, `succeeded`, `counts`, `reasons`, `started_at`, `finished_at`, `record_status`, `conversation`이다.
  - `planned`는 계획이 확정된 뒤에만 숫자이고 `source`·`report`는 항상 null이다.
  - `finished`는 종료 task 수(성공·실패·제외 포함), `succeeded`는 그중 성공 수다.
  - `counts`는 0이 아닌 비성공 종료 상태별 건수(`failed`, `timed_out`, `cancelled`, `unsupported`, `skipped_policy`, `budget_exhausted`)다.
  - `reasons`는 종료 task의 사유 코드를 중복 제거·정렬한 목록이다.
  - 시각은 서버가 task 전이를 수용한 DB 시각이다.
  - `record_status`는 끝난 단계의 기록이 말한 결과 `done`, `partial`, `not_done`, `not_applicable`이다. 작업의 상태인 `state`와 따로다. 앱을 띄우지 못한 단계는 `state`가 `succeeded`이고 `record_status`가 `not_done`이다. 단계별 분석이 아니거나 끝나지 않은 단계와 기록을 남기지 못한 단계에서는 null이다. 교차 검토의 `recheck`는 최종 판정을 사용한다. 초기 판정만 남으면 초기 `done`을 `partial`로 표시한다. 게시 뒤에는 보고서가 채택한 세부 결과를 사용한다. 이 값이 없는 이전 게시나 게시 전에는 노드가 보낸 기록 상태만 읽고 상태가 없으면 null이다.
  - `conversation`은 대화를 여럿 여는 단계가 지금 하는 대화의 `{number, total}`이다. 대화가 하나인 단계와 진행 중이 아닌 단계에서는 null이다.
  - 역할별 분석에서 `recheck`는 초기 판정과 최종 판정을 집계한다. 초기 판정만 끝나고 최종 판정이 배정을 기다리면 `state=waiting`, `finished=1`, `planned=2`다. 초기 판정의 시작 시각이 남아 있어도 진행 중으로 표시하지 않는다.
- `key`와 `state`는 열린 문자열로 다룬다. 모르는 값을 성공으로 읽지 않는다.
- 노드 이벤트 `task_created`의 선택 필드 `stage`가 알 수 없는 값이면 422다.

### 대표 실행과 프로젝트 activity

`GET /projects`, `GET /projects/{id}`, `POST /projects` 응답의 각 프로젝트는 `activity`를 갖는다. 목록 응답에 요약이 들어 있어 프로젝트마다 상세를 따로 요청할 필요가 없다. 형식은 [`examples/project-activity.json`](../examples/project-activity.json)이고, 대표 run을 고르는 우선순위는 [아키텍처](ARCHITECTURE.md)에 있다.

- `run`은 대표 run의 `{id, status, requested_at}`이고 실행 기록이 없으면 null이다. 그때 `detail`도 null이고 `stages`는 빈 배열이다.
- `other_active_runs`는 대표가 아닌 활성 run 수다. `waiting_reason`은 대표 run이 `queued`일 때만 값이 있다.
- `last_report`는 프로젝트의 마지막 게시 보고서 `{run_id, revision, published_at}`이다. 화면은 이 run·리비전에 링크를 고정한다.
- `last_event_at`은 대표 run의 마지막 이벤트 시각, `checked_at`은 서버가 집계한 시각이다.
- `last_run`은 가장 최근에 요청한 run의 ID·상태다.
- 권한 없는 프로젝트의 run ID·단계·사유는 반환하지 않는다.

### 계획 revision과 가중 진행률

- 계획 확정은 현재 attempt가 run을 `running`으로 옮긴 이벤트다. 그 이벤트 순번 이전에 만든 task가 revision 1의 계획이다. 확정 전(`queued`, `preparing`, `running`에 도달하지 못한 종료)에는 `plan_revision`·`planned_weight`·`finished_weight`·`weight_basis`·`estimated_percent`가 null이고 `plan_changes`는 빈 배열이다.
- 확정 뒤 만든 task마다 revision이 1 오른다. 확정 뒤 만든 task는 생성 이벤트 순번이 확정 이벤트보다 큰 task다.
- 그때 `plan_changes`에 `revision`, `reason: task_added`, `stage`, `weight`, `planned_weight`, `recorded_at`을 남긴다. `planned_weight`는 변경 뒤 분모, `recorded_at`은 DB 시각이다. 화면은 분모가 바뀐 이유를 이 목록으로 보여준다.
- `estimated_percent = 종료된 task 가중치 / 현재 계획 가중치 × 100`(소수 첫째 자리 반올림)이다. 종료는 성공·실패·제외·취소 등 모든 종료 상태다. 분모가 0이면 null이다.
- 가중치는 워커가 task를 만들 때 선택 필드 `weight`로 선언한 값이다. 범위는 1..1000이고 없으면 1이다.
  - 같은 key 재사용에서 다른 가중치는 409, 범위 밖은 422다.
  - 저장값이 없을 때 처음 선언하면 `task.weight_recorded` 이벤트를 남긴다.
  - `weight_basis`는 `task_count`·`declared`·`mixed`다. 각각 선언 없음(작업 수 비율), 모두 선언, 일부 선언이다.
  - 제품 handler는 가중치를 선언하지 않으므로 실제 run의 `weight_basis`는 `task_count`다.
- heartbeat, 모델 토큰, 경과 시간은 근거가 아니다. 보고서 게시(`report` 단계)는 퍼센트에 들지 않는다.
- 재시도한 run은 새 attempt가 `running`에 도달하면 revision 1부터 다시 센다.
- 잔여 시간 추정은 제공하지 않는다.

### 대기 사유

`progress.waiting_reason`은 `queued`일 때만 값이 있다. 저장된 노드·능력·허가·snapshot 위치·한도에서 읽을 때마다 계산하고 예측하지 않는다. 검사 순서와 각 조건은 [실행](EXECUTION.md)에 있다.

- 값은 `request_unavailable`, `execution_unavailable`, `snapshot_unavailable`, `node_stale`, `no_capable_node`, `personal_token_not_available_on_node`, `capacity_full`, `project_limit`, `pool_paused`, `storage_quota_exceeded`다.
- `personal_token_not_available_on_node`는 소유자의 개인 토큰으로 가져와야 하는데 서비스 머신의 에이전트가 없거나 그 일을 할 수 없다는 뜻이다.
- 호환 노드에 여유가 있으면 null이다.
- 대기 사유는 이벤트를 만들지 않으므로 클라이언트가 다시 읽어야 바뀐 값을 본다.

## 실행 이벤트 스트림

`GET /runs/{id}/events`는 그 run의 저장된 이벤트를 `text/event-stream`으로 보낸다. 상태의 원천은 `GET /runs/{id}`와 `run.view` 문서이고, 이벤트 행은 무효화 신호다. 예시는 [`examples/run-events.txt`](../examples/run-events.txt)다.

### 메시지

```text
retry: 3000

id: 22
data: {"run_id":"…","sequence":22,"version":14,"type":"task.created","at":"…","task_id":"…","key":"stage.code_review","required":true,"stage":"code_review","weight":20}

event: run.view
data: {…GET /runs/{id}와 같은 문서…}

event: heartbeat
data: {"run_id":"…"}
```

- **이벤트 행**은 이름 없는 메시지다. `id`는 그 run 안의 이벤트 순번이고 run 안에서 단조 증가한다. 이벤트와 DB 상태는 같은 트랜잭션에서 기록한다. 순번을 DB 행 ID와 섞어 쓰지 않는다.
- `type`은 저장된 이벤트 종류다: `run.queued`, `attempt.leased`, `snapshot.fixed`, `snapshot.confirmed`, `task.created`, `task.status`, `task.stage_recorded`, `task.weight_recorded`, `task.progress`, `run.status`, `run.cancel_requested`, `run.retried`, `run.failed`, `attempt.finished`, `attempt.expired`, `attempt.cleanup_confirmed`, `artifact.finalized`, `report.published`, `report.rejected` 등. 클라이언트는 모르는 종류를 무시할 수 있어야 한다.
- `data`는 `run_id`, `sequence`, `version`(그 이벤트 뒤 run version), `type`, `at`(DB 시각)과 payload의 허용 필드만 담는다. 허용 목록은 OpenAPI `RunEventData`의 `x-codeye-payload-fields`이며, 서버 코드와 같은지 [`scripts/validate_bundle.py`](../scripts/validate_bundle.py)가 확인한다. 문자열은 100자 이하만 싣는다. 노드·워커 식별자, digest, 경로, 로그, 자격증명은 보내지 않는다. 거대한 로그를 상태 이벤트에 넣지 않는다.
- **제어 메시지**(`run.view`, `heartbeat`, `state.resync`, `closed`)는 `id`가 없어 cursor를 움직이지 않는다. heartbeat는 SSE 주석이 아니라 이름 있는 이벤트다(브라우저 EventSource는 주석을 전달하지 않는다). 기본 15초 동안 아무것도 보내지 않았을 때 보내며 진행률을 바꾸지 않는다.

### 행 묶음과 run.view

- 행 묶음(최대 200개)을 보낸 뒤 `run.view`를 읽어 보낸다.
- 행을 보낸 뒤와 view를 읽기 전 사이에 커밋된 이벤트는 view에 이미 반영되어 있다. 그래서 view의 `event_sequence`까지의 행을 먼저 보내고 view를 보낸다. `run.view`의 `event_sequence`는 그 연결에서 보낸 마지막 행 순번과 같고, view가 보낸 행보다 앞서지 않는다.
- 그 행을 읽지 못하거나 순번이 끊기면 view를 보내지 않고 `state.resync`(`view_unavailable` 또는 `gap`)로 끝낸다.

### cursor와 재접속

- 시작 위치는 `?cursor=N`(0 이상 정규형 정수) 또는 `Last-Event-ID` 헤더다. 둘 다 있으면 재접속한 브라우저가 보낸 `Last-Event-ID`가 우선한다. 둘 다 없거나 형식이 틀리면 400이다.
- 서버는 N 다음 순번부터 보낸다. 다음 경우에는 `event: state.resync`와 `reason`을 보내고 연결을 닫는다.

| reason | 조건 | 함께 오는 값 |
|---|---|---|
| `gap` | 순번이 빠졌다. | `head`, `expected` |
| `cursor_ahead` | cursor가 run의 최신 순번보다 크다. | `head` |
| `cursor_expired` | cursor가 최신보다 1000개 넘게 뒤처졌다. | `head` |
| `view_unavailable` | 상태 문서를 읽지 못했다. | — |

- 클라이언트는 resync를 받으면 `GET /runs/{id}`로 다시 읽고 그 `event_sequence`로 다시 연결한다.
- 이벤트는 지우지 않는다. 그래서 `cursor_expired`는 보관 만료가 아니라 재전송 상한이다.

### 권한·세션·자원

- 첫 읽기에서 프로젝트 ACL을 확인한다. 읽을 수 없는 run은 스트림을 열기 전에 일반 404다. 세션이 없으면 401이다.
- poll마다 짧은 트랜잭션으로 세션과 ACL을 다시 확인한다. poll 간격은 기본 1초이고 poll 사이에 DB 연결을 잡고 있지 않는다.
- 로그아웃·세션 만료·사용자 비활성화는 `event: closed`(`reason: unauthenticated`)로 끝난다. 구성원 제거·프로젝트 삭제는 `closed`(`access_revoked`)로 끝난다.
- 저장소 오류가 30초 넘게 이어지면 `closed`(`unavailable`)다.
- 동시 스트림은 세션 사용자별 4개, 전체 32개다. 사용자별 상한을 먼저 확인하므로 한 사용자가 전체 상한을 모두 차지할 수 없다. 넘으면 그 사용자만 503 `UNAVAILABLE`(재시도 가능)을 받는다. 모든 종료 경로에서 슬롯을 반환한다.
- 스트림은 30분 뒤 닫힌다. 클라이언트는 다시 읽고 새 연결에서 다시 인증받는다. 서버의 읽기 제한시간은 스트림마다 해제하고 쓰기 제한시간은 쓸 때마다 연장한다. 서버 종료(shutdown)를 시작하면 열린 스트림을 먼저 닫는다.
- 이 값들은 `httpapi.StreamConfig`의 기본값이며 CLI 플래그로 바꿀 수 없다.

### 클라이언트 규칙

웹 클라이언트([`web/src/runStream.ts`](../web/src/runStream.ts))는 다음을 지킨다. 다른 클라이언트도 같은 규칙을 따라야 같은 상태로 복원된다.

- 첫 `GET /runs/{id}`의 `event_sequence`에서 연결한다. 응답에 `event_sequence`가 없는 서버면 스트림 없이 polling한다.
- 이벤트 행으로는 cursor만 옮긴다. 순번이 이어지지 않으면 연결을 닫고 다시 읽은 뒤 연결한다. 건너뛰지 않는다.
- 받은 `run.view`와 GET 문서는 `event_sequence`가, 그다음 `version`이 작아지면 적용하지 않는다.
- 재연결은 클라이언트가 맡는다. resync·closed·오류·종료 상태·탭 숨김·화면 이탈 때 EventSource를 닫아 브라우저가 오래된 cursor로 스스로 재시도하지 않게 한다.
- 열렸던 연결이 끝나면(30분 상한, 서버 재시작) 바로 다시 읽고 연결한다. heartbeat나 `run.view` 없이 연속 3번을 넘으면 실패로 본다.
- 열리지 않은 연결(503 상한, 401, 404 포함)이나 45초 무응답은 5초 polling으로 바꾸고, 30초·60초·120초 뒤 최대 3번 다시 연결을 시도한다. `closed`를 받으면 GET 한 번으로 401·404를 오류로 보인다.
- 대기 사유는 이벤트가 없으므로, 연결 중에도 `queued`이면 5초마다 GET한다.
- EventSource가 없는 환경은 polling만 쓴다. polling도 같은 version 기반 API를 쓴다.

## 예약

예약은 시간대와 cron으로 일반 분석 요청을 만든다. 실행 요청은 수동 요청과 같은 enqueue 경로를 쓴다. 예시는 [`examples/schedules.json`](../examples/schedules.json)이다.

### 경로

| 경로 | 권한 | 요청 조건 | 응답 |
|---|---|---|---|
| `GET /projects/{id}/schedules` | 구성원 | — | `{items, can_manage}`. 비구성원 404 |
| `POST /projects/{id}/schedules` | 소유자·manager | `Idempotency-Key` 필수 | 201, `Location`, `ETag: "1"` |
| `PATCH /projects/{id}/schedules/{sid}` | 소유자·manager | `If-Match: "N"` 필수, 바꿀 필드 1개 이상 | 200, 새 `ETag`. 불일치 409 `CONFLICT` |
| `DELETE /projects/{id}/schedules/{sid}` | 소유자·manager | `If-Match: "N"` 필수 | 204. 소프트 삭제이며 대기 occurrence는 `cancelled`(`schedule_deleted`) |

- 본문의 필드:
  - `cron`, `timezone`
  - 선택 `overlap`: 기본 `coalesce_latest`
  - 선택 `misfire`: 기본 `latest_once`
  - 선택 `enabled`
  - 선택 `skip_unchanged`: `true`·`false`. 생략·`null`이면 서비스 설정을 따른다. PATCH의 `skip_unchanged: null`은 서비스 설정을 따르게 되돌린다.
  - `run`: 수동 요청과 같은 계약(`profile`, `source_policy: latest_at_acquire`, `scope`). 이전 이름의 `profile`은 400 `PROFILE_REPLACED`다
- 정책을 생략하면 기본값이고 빈 문자열은 오류다.
- cron·시간대·정책 오류와 9년 안에 한 번도 발생하지 않는 표현은 422 `VALIDATION_FAILED`다. 프로젝트당 살아 있는 예약이 50개를 넘으면 409다.
- 첫 occurrence는 생성 시각 이후이며 과거를 소급 실행하지 않는다. 예약을 다시 켜거나 cron·시간대를 바꾸면 그 시각 이후부터 다시 센다.
- 예약 수정은 API만 있고 웹 화면은 등록·삭제만 제공한다.

### 예약의 의미

cron 문법과 시간대, 일광 절약 시간 처리, 겹침 정책(`coalesce_latest`·`skip`·`queue`), 놓친 예약 정책(`latest_once`·`skip`), occurrence 생성과 다중 controller 안전성, occurrence 상태·사유는 [실행](EXECUTION.md)에 있다. API에서 보이는 결과는 다음과 같다.

- 목록의 `next_run_at`, `last_occurrence`, `pending_occurrence`는 서버가 DB 시각으로 결정한 값이다.
  - `last_occurrence`의 필드는 `scheduled_for`, `state`, `reason`, `missed_from`, `decided_at`, `run_id`, `run_status`, `basis_run_id`, `inputs_reason`이다.
  - `run_status`는 그 occurrence가 만든 run의 지금 상태다. run이 입력이 같아 생략됐으면 `skipped`이고, `basis_run_id`가 보고서가 그대로 유효한 run이다.
  - 분석했으면 `inputs_reason`이 생략하지 않은 이유의 코드다.
- 예약의 `skip_unchanged`는 예약 자체의 선택이고 `null`이면 없음이다. `skips_unchanged`는 서비스 설정을 합친 지금 적용되는 값이다.
- 예약이 만든 run은 `GET /runs/{id}`의 `trigger`가 `{kind:"schedule", schedule_id, scheduled_for}`이고 `run.queued` 이벤트도 같은 출처를 싣는다.
- occurrence마다 예약의 actor 권한을 다시 검사하므로, 권한을 잃은 actor의 예약은 run을 만들지 않고 `skipped` occurrence로 남는다.

## 보고서 경로

교차 검토 실행의 `GET /api/v1/runs/{run_id}/report`는 생성기 46부터 `analysis.assessment`를 제공한다. `revision`의 절차·보고서 버전과 지침 해시는 접수 시점에 고정한 값이다. `phases`는 [진행 조회의 단계](#실행-조회와-진행)와 같은 순서로 완료 상태를 담는다. `actions`와 `investigate`는 각각 먼저 조치할 문제와 먼저 확인할 문제의 ID다. `cases[].finding_id`와 같은 `findings[].id`에서 판정과 심각도를 읽는다. 상세 형식은 [요약 결과와 상세 결과](REPORT.md#요약-결과와-상세-결과)와 [응답 예시](../examples/report-assessment.json)에 있다. 이전 절차로 접수한 실행은 이 객체가 없다. `include_code=false`이면 편집 문장과 상반된 의견 원문을 빼고 시험값을 생략 표시로 바꾼다.

생성기 49부터 `analysis.assessment.cases[]`의 미확인 항목에 `related_finding_id`가 있을 수 있다. 예를 들어 `{"finding_id":"problem_loan-screen","related_finding_id":"problem_loan-limit"}`은 화면에서 조건을 확인하지 못한 항목이 별도 판정에서 확인한 대출 한도 동작을 가리킨다. 한 쌍의 두 항목이 모두 공개 목록에 있어야 한다. 각 항목의 판정과 우선순위는 자신의 `finding_id`로 읽는다. 코드 미포함 응답에도 두 ID가 남는다. 이전 생성기의 응답에는 이 필드가 없다.

프로젝트 구성원은 실행의 보고서를 조회하거나 게시된 리비전을 선택해 내려받을 수 있다. 보고서의 분석 항목과 화면 구성은 [보고서와 화면](REPORT.md)에서 설명한다.

### GET /runs/{id}/report

| query | 값 | 기본 |
|---|---|---|
| `revision` | 1 이상 정수 | 최신 리비전 |
| `format` | `json`, `markdown`, `html`, `sarif` | `json` |
| `include_code` | `true`, `false` | `false`(코드 미포함) |
| `detail` | `summary`, `full` | `summary`(요약 보기) |

- `detail`은 Markdown·HTML의 상세도다([내보내기 상세도](REPORT.md#내보내기-상세도)). `summary`는 긴 목록을 묶어 대표 항목을 보여 준다. `full`은 개별 진단·발견·작업의 전체 행을 싣는다. JSON과 SARIF는 언제나 전체이므로 `detail`이 바뀌어도 같은 바이트다. 다른 값은 400이다.
- `sarif`는 SARIF 2.1.0 로그다([SARIF 내보내기](REPORT.md#sarif-내보내기)). 권한·감사(`report.exported`, 형식 `sarif`)·코드 포함 여부 규칙은 다른 형식과 같다.
- 다른 query parameter는 400이다. 프로젝트 구성원이 아니면 404이고, 권한은 요청마다 확인한다.
- 성공한 요청마다 본문을 보내기 전에 `report.exported` 감사 행을 쓴다. 행에는 형식, 코드 포함 여부, run·revision이 들어간다. 쓰지 못하면 503이다([결정](DECISIONS.md) A35).
- 웹 화면의 보고서 조회도 이 경로를 JSON, 코드 포함으로 쓰므로 볼 때마다 행이 남는다.
- 저장된 본문을 엄격하게 다시 해석·검증하고 저장된 SHA-256과 대조한다. 실패하면 500 `REPORT_INVALID`이며 본문을 보내지 않는다.

| 응답 헤더 | 값 |
|---|---|
| `Cache-Control` | `private, no-store` |
| `X-CODEYE-Report-Revision` | 리비전 번호 |
| `X-CODEYE-Report-SHA256` | 요청한 projection의 JSON 문서 SHA-256. Markdown·HTML 본문에도 같은 digest가 찍혀 JSON 내보내기와 대조할 수 있다. |
| `X-CODEYE-Include-Code` | `true` 또는 `false` |
| `ETag` | 실제로 보낸 응답 바이트의 SHA-256 |
| `Content-Type` | `application/json`, `text/markdown`, `text/html`, `application/sarif+json`(모두 `charset=utf-8`) |
| `Content-Disposition` | Markdown·HTML은 첨부 파일 `codeye-report-<run>-r<N>[-nocode][-full].md|.html`, SARIF는 `codeye-report-<run>-r<N>[-nocode].sarif` |
| `Content-Security-Policy` | HTML은 외부 자산을 차단하고 절 목차 스크립트의 SHA-256 해시를 허용하는 보고서 전용 정책 |

`include_code=true`는 게시된 발췌, 도구 메시지, 검토 문구를 반환한다. 조회 시에는 스냅샷이나 Git에서 소스 파일을 다시 읽지 않는다.

### GET /runs/{id}/reports

게시된 리비전 목록이다. 항목마다 `id`, `revision`, `status`, `quality_verdict`, `sha256`(저장 본문 해시), `size_bytes`, `created_at`을 주고, 함께 `latest_revision`, `formats`, `default_include_code: false`, `default_baseline`(`{run_id, revision, url}` 또는 null)을 준다. 비구성원은 404다.

### GET /runs/{id}/analysis-files/{artifact_id}

분석 단계가 저장한 파일 하나를 바이트로 준다. `artifact_id`는 보고서의 `analysis.commands[].output`과 `screen`에 있다([분석 결과](REPORT.md#분석-결과)).

- 명령의 출력은 `text/plain; charset=utf-8`, 화면은 `image/png`로 보낸다. 출력이 HTML이나 스크립트처럼 생겨도 글로 보낸다.
- 그 실행의 단계가 저장한 파일만 준다. 도구 출력, 소스 목록 같은 다른 산출물과 다른 실행의 파일은 404 `NOT_FOUND`다.
- 보존 정리가 지운 파일은 410 `RAW_EVIDENCE_REMOVED`다. 보고서의 글과 수는 그대로 남는다.
- 보내기 전에 크기와 SHA-256을 확인한다. 저장한 내용과 다르면 500 `INTERNAL`이고 바이트를 보내지 않는다.
- 헤더는 `Cache-Control: private, no-store`, `ETag`(내용의 SHA-256)다. query parameter는 없고 감사 행도 없다.

### 분석 근거 필드

[단계 산출물](EXECUTION.md#단계-기록)의 선택 필드 `conversations[].programs`는 대화 시작 시 격리 공간에서 확인한 실행 파일 이름을 `found`·`missing`으로 나눈다. 필드가 없으면 측정하지 않았다. 안에서 확인한 프로그램 목록은 내부 기록에만 두며, 보고서 API의 명령 수·성공 횟수에는 포함하지 않는다.

아래 필드는 근거가 있을 때만 있다. 이전 리비전에는 없을 수 있다. 전체 구조는 [보고서 스키마](../schemas/report.schema.json)에 있다.

| 필드 | 해석 |
|---|---|
| `analysis`, `findings[].problem`, `observations[].judgement` | 열세 단계의 상태와 결과 항목 여섯, 문제마다의 단계·재확인 판정·어긴 약속·명령, 도구 결과에 대한 정적 분석 단계의 판단(생성기 43부터). 생성기 44부터 문제마다 얼마나 자주 생기는지(`problem.occurs`)와 항목마다 접은 문제의 수(`folded`)가 있다. [분석 결과](REPORT.md#분석-결과) |
| `analysis.earlier`, `findings[].problem.earlier`, `analysis.results.*.fixed_finding_ids` | 이어받은 지난 분석과 새로 찾음·그대로·다시 확인함·고쳐짐·다시 확인 못 함의 수, 문제마다 처음 찾은 분석과 이번에 어떻게 되었는지, 고쳐진 문제(생성기 44부터). 이어받은 분석이 없으면 셋 다 없다. [지난 분석에서 이어진 문제](REPORT.md#carried-problems) |
| `observations[].metric.counterpart` | 중복된 코드의 두 번째 블록. 첫 블록은 같은 관찰의 `location`이다. |
| `observations[].path_class` | 생성기 23부터. 관찰 위치의 파일이 배포 코드가 아닐 때 그 종류(`test`·`example`·`benchmark`·`generated`·`vendored`). 파일 경로만으로 정하며 배포 코드, 위치 없는 관찰, 이전 리비전은 생략한다. 도구 finding의 기본 심각도와 도구 진단 접힘의 경로별 수가 이 값을 읽는다. [기본 심각도](ANALYZERS.md#기본-심각도) |
| `observations[].related_locations` | C/C++ 도구가 원래 진단과 연결한 보조 위치·가정. 코드 미포함 응답은 위치와 유형을 남긴다. |
| `metrics.go_package_dependencies` | Go 모듈의 import 관계와 줄 위치. 목록 조사가 끝나면 `unlisted_files`로 목록에 없던 후보 파일 수를 표시한다. |
| `coverage.tools[].severity_table` | 생성기 22부터 그 도구 finding의 심각도를 정한 기본 심각도 표(`<규칙 팩>/<표 버전>`, 생성기 23부터 배포 코드가 아닌 경로를 낮추는 경로 규칙이 `+paths.1`처럼 붙는다). 표가 없으면 생략하고 finding은 `low`다. [기본 심각도](ANALYZERS.md#기본-심각도) |
| `analysis.priorities` | 단계 보고서의 먼저 볼 문제와 이유다. [생성기 45부터](REPORT.md#folded-problems) 최대 일곱 개다. 그중 즉시 조치 대상인 앞의 다섯 개까지 같은 순서로 `summary.priorities`와 `overview.opening.actions`에 싣는다. 독립적인 도구 결과는 첫머리에 더 있을 수 있다. |
| `overview.opening` | 생성기 29부터 필수. 종합 첫머리의 화면용 모델이다. `lead`(`actions`·`none_found`·`no_review_evidence`·`not_assessed`), `notes[]`(`code`와 필요할 때 `count`·`reason`·`scope`), 먼저 확인할 발견 ID `actions`, 알림 코드 `notices`, 비교 불일치 색인 `mismatches`, 조사 후보 ID `candidates`, 보조 발견 ID `secondary`, 범위 주의 코드 `coverage`, 남은 항목 `remaining_attention`·`remaining_priorities`를 담는다. 문장은 담지 않으며 Markdown·HTML·웹이 같은 모델을 그린다. 이전 리비전에는 없고 화면이 이전처럼 정한다. [먼저 확인할 항목의 배치](REPORT.md#조치-항목-우선-배치) |
| `documents.documentation_gaps` | 공개 CLI 선언의 `source`와 이름을 검색한 안내 문서 `searched`를 함께 제공한다. 코드 미포함 응답은 `symbol`과 `default`를 생략하고 선언 위치와 검색 범위를 보존한다. |
| `executions[].go_test_failures` | 실패한 Go 테스트의 선언 경로와 줄. 코드 포함 응답에는 확인한 테스트 이름도 들어간다. 배열이 없으면 실행 상태·종료 코드와 `coverage.test_status`를 읽는다. [예시](../examples/go-test-failures.json) |

[나눠 실행한 Go 테스트](EXECUTION.md#기존-테스트-실행)는 `test.go`나 `test.go.m01` 같은 모듈 작업 키 뒤에 `.p01`부터 `.p08`까지 묶음 번호를 붙인다. `executions`에서 묶음별 `test.run`을 구분한다. [결과 예시](../examples/test-results-go.json)처럼 실행마다 별도로 기록하므로 전체 건수는 `test_cases`가 있는 실행끼리만 더한다. 집계가 없는 묶음은 작업의 상태와 사유를 참조한다.

[unittest 탐색](EXECUTION.md#기존-테스트-실행)에서는 첫 시작점의 키가 `test.python` 또는 `test.python.m01` 등이다. 같은 모듈의 추가 시작점에는 `.dir01`부터 `.dir64`까지 붙인다. [별도 폴더의 결과](../examples/test-results-python.json)도 각자 실행한 `test.run`과 연결한다. 최상위 파일 전용 키 `test.python-root`와 pytest에는 폴더 번호가 없다.

**테스트 케이스.** 생성기 19부터 `executions[].test_cases`는 이번 `test.run`에 연결된 `runner`, `counts.{passed,failed,skipped}`를 제공한다. 코드 포함 응답의 선택 필드 `cases`는 최대 128개이며 검증한 위치만 경로·줄을 갖는다. 전체 개수는 표본 길이와 다를 수 있다. 코드 미포함 응답에서는 `cases`를 생략한다. [보고서 스키마](../schemas/report.schema.json)

**발췌와 내보내기.** 발췌는 고정 스냅샷에 저장한 원문이다.

- 도구 진단 문맥은 최대 9줄이다. 문제가 인용한 코드는 최대 50줄·JSON 인코딩 1,800바이트다.
- `include_code=true` 응답은 원문이 없는 인용에 이유 `excerpt_omitted`를 싣는다. 이유 코드와 창을 고르는 순서는 [근거 발췌](REPORT.md#근거-발췌와-문서-대조)에 있다.
- `include_code=false`는 발췌와 그 이유를 생략하고 경로·줄·근거 참조를 보존한다. [코드 미포함 응답](REPORT.md#코드-미포함-내보내기)

**실행 정보.** 보고서의 선택 필드 `project`는 해당 실행의 `name`, `source`(Git 주소 또는 서버 경로), `started_at`, `finished_at`을 담는다. 시간은 워커 배정과 반납의 UTC 시각이다. 이전 리비전에서 누락된 값은 조회 시 추정하지 않는다.

### 이전 보고서의 필드

열세 단계 이전의 분석이 만든 리비전에만 있는 필드다. 저장된 값을 그대로 준다. 뜻은 [보고서 문서의 이전 보고서](REPORT.md#이전-보고서)에 있다.

| 필드 | 설명 |
|---|---|
| `documents.quality`, `documents.comparisons`, `code_review.strengths` | [문서 대조](REPORT.md#이전-보고서의-문서-대조)와 모델 해석. 문장마다 근거 ID가 있다. 형식 복구 뒤에 뺀 항목은 그 절의 `gaps[]`에 있다. |
| `documents.evidence[].directive_path`, `package_reference` | docstring을 가리킨 원래 문서, 사용 예제와 이어진 로컬 npm 패키지의 manifest와 진입 파일 |
| `findings[].recheck`, `code_review.review_path`·`sessions`·`recheck`·`session_list`·`session_coverage` | [직접 검토](REPORT.md#직접-검토) |
| `code_review.static_recheck`, `findings[].recheck.investigation_cut`, 관찰의 `reference` `recheck_inconclusive` | [정적 분석 결과 다시 확인](REPORT.md#정적-분석-결과-다시-확인) |
| `code_review.diagnostic_triage` | [도구 진단 분류](REPORT.md#도구-진단-분류) |
| `code_review.lead_followups`, `findings[].lead_refinement` | [단서 후속 조사](REPORT.md#단서-후속-조사) |
| `findings[].merged_findings`, `code_review.merged_findings` | [같은 결함의 검토 결과 합치기](REPORT.md#같은-결함의-검토-결과-합치기). 합친 발견은 `findings`와 집계에 없다. 항목의 `evidence`에는 발췌가 없고, 코드 미포함 응답은 `title`·`condition`·`impact`를 생략 문구로 바꾸고 `fingerprint`를 뺀다. |
| `code_review.subject`, `code_review.candidates_not_shipped` | 검토 범위에 배포 코드가 없었는지(`non_shipped`), 배포하지 않는 경로만 인용해 검증하지 않은 후보의 수 |
| `coverage.ai_review`의 `accepted_incomplete` | 후보의 일부만 판정한 검증 작업. 한계 `review_verification_incomplete`가 함께 있다. |

## 비교와 판정 경로

비교 상태·이유·판정 적용 규칙은 [보고서와 화면](REPORT.md)에 있다. 응답 형식은 OpenAPI `RunComparison`과 [`examples/comparison.json`](../examples/comparison.json), [`examples/finding-reviews.json`](../examples/finding-reviews.json)이다.

### GET /runs/{id}/comparison

- query는 다음과 같다. 모르는 parameter·반복 parameter는 400, `baseline` 없이 `baseline_revision`만 있으면 400이다.
  - `revision`: 생략하면 최신
  - `baseline`: 기준 run ID
  - `baseline_revision`: 생략하면 기준 run의 최신
- 권한은 프로젝트 읽기(viewer 포함)다. 비구성원 404, 게시 보고서가 없는 run 404, 기준 run이 다른 프로젝트이거나 없으면 404, 자기 자신을 기준으로 주면 422다.
- 비교는 요청마다 저장된 게시 보고서에서 다시 계산한다. 응답은 다음을 담는다.
  - 현재 리비전의 `run_id`·`project_id`·`revision`·`report_created_at`
  - `baseline`: `run_id`, `revision`, `report_created_at`, `selection` 또는 null
  - 비교 결과: `comparable`, `not_comparable_reason`, `compared`(`all_results`·`tool_results`), `differences`, `stages`(두 분석의 단계 상태), `counts`, `entries`, `unidentified`
  - 판정 오버레이: `findings`, `summary.at_publication`, `summary.current`
  - `can_review`, 그리고 DB 시각인 `checked_at`
- `entries`는 식별마다 하나다. 지난 분석에서 [이어진 문제](REPORT.md#carried-problems)는 이름으로 짝지어 저마다 하나이므로 `fingerprint`가 같은 항목이 여럿일 수 있다. `current[]`와 `baseline[]`의 `finding_id`로 구분한다.
- 발견 목록에서 사라진 도구 진단이 현재 실행의 원시 관찰에 남아 있으면 `{"state":"absent_unverified","reason":"active_observation_remains"}`로 표시한다.
- 한쪽이 AI 검토를 요청하지 않은 이전 실행이면(`coverage.ai_review.status: not_requested`) 다른 쪽에만 있는 AI 검토 발견은 `absent_unverified` 또는 `new`이고 `reason`은 `model_review_not_requested`다. 해결이나 악화로 세지 않는다([A181](decisions/reports.md#보고서)).
- 판정 오버레이의 `findings[]` 항목은 그 발견 식별(fp2)로 이 프로젝트에서 만든 GitHub 이슈가 있으면 `issue`(`number`, `url`)를 담고, 없으면 필드를 생략한다.
  - 값은 만든 상태(`created`)의 `finding_issues` 행에서 한 번의 조회로 읽으며 GitHub를 호출하지 않는다.
  - 식별이 없는 발견에는 붙지 않는다.
  - 웹은 이 값으로 접힌 발견 카드와 결과 행에 "이슈 #N" 링크를 보이고 카드마다 따로 요청하지 않는다.
  - 이전 보고서의 합친 발견(`findings[].merged_findings`)은 식별을 따로 갖는다. 발견의 식별에 이슈가 없으면 합친 발견의 식별로 만든 첫 이슈를 담는다.
  - 합친 발견이 있으면 항목은 `merged[]`(합친 발견마다 `finding_id`, `fingerprint`, 그 식별의 최신 `review`와 `review_match`, `issue`)도 담는다.
  - 그 검토는 보이기만 하고 이 발견의 `current_disposition`과 `summary`에는 쓰지 않는다([같은 결함의 검토 결과 합치기](REPORT.md#같은-결함의-검토-결과-합치기)).

### 프로젝트 추세

`GET /projects/{id}/trend?limit=N`은 최근 run마다 게시 시점 먼저 확인할 항목, 걸린 시간, 기본 기준과의 새로 생긴 것·해결된 것을 준다. 뜻과 비교 규칙은 [보고서와 화면](REPORT.md#프로젝트-추세)에 있다. 점의 `report.merged_findings`는 [이전 보고서](#이전-보고서의-필드)가 합친 발견의 수이고 다른 보고서에서는 0이다. `report.carried_findings`는 먼저 확인할 항목 가운데 지난 분석에서 이어진 문제의 수다. 형식은 OpenAPI `ProjectTrend`와 [`examples/project-trend.json`](../examples/project-trend.json)이다.

- 권한은 실행 기록과 같다(구성원, viewer 포함). 비구성원은 404다.
- 입력이 같아 생략된 `skipped` run은 점이 아니다. 분석하지 않았으므로 그릴 값이 없고, 기준 run의 점이 그 입력의 결과다. 실행 기록에는 남는다.
- `limit`은 1..50(기본 20)이고 그 밖·모르는 parameter·반복 parameter는 400이다. cursor는 없다. 응답은 `{project_id, limit, points, more, partial}`이고 `points`는 실행 기록과 같은 최신순, `more`는 더 오래된 run이 있다는 뜻이다.
- 점의 필드:
  - `run_id`, `status`, `pull_request`, `profile`, `scope`(`full`·`paths`)
  - 실행 기록과 같은 `created_at`·`started_at`·`finished_at`·`duration_seconds`
  - `report`: 최신 게시 리비전의 `revision`·`status`·`quality_verdict`·`published_at`·`ai_review`·`summary`. 없으면 null이다. `ai_review`가 `not_performed`·`partial`이면 `status`는 늘 `partial` 이하다. `not_requested`는 AI 검토를 요청하지 않은 이전 실행이다.
  - `baseline`: `GET /runs/{id}/comparison`의 기본 기준과 같은 `run_id`·`revision`과 그 보고서의 `status`(`completed`·`partial`). 없으면 null이다.
  - `comparable`
  - `not_comparable_reason`: `no_report`·`not_computed_yet`·`report_unreadable`·`report_failed`·`report_cancelled`·`no_baseline`·`fingerprint_scheme_differs`·`baseline_unreadable`
  - `change`: 비교하지 않으면 null이다.
- `summary`는 게시 시점 집계이며 failed·cancelled 보고서는 null이다. `change.counts`는 같은 쌍의 비교 응답 `counts`와 같다. `change.new`는 이유가 없는 `new`, `change.new_left_out`은 이유가 있는 `new`의 수이고 합이 `counts.new`다. 해결된 것은 `counts.resolved_observed`다. 한쪽이 `partial`이어도 둘 다 보고서가 있고 fp2이면 비교한다.
- 응답에는 `partial`이 있다. 요청 전체의 제한시간(20초, 서버의 쓰기 제한 30초보다 짧게) 전에 모든 점을 계산하지 못하면 `true`이고 그 점은 `not_computed_yet`이다. 다시 요청하면 서버가 보관한 값에서 이어 간다.
- 한 run의 보고서를 읽을 수 없으면(본문 검증 실패, 창을 읽은 뒤 삭제·보존 기한 정리, run 요청 해석 실패) 그 점은 `report_unreadable`(`report: null`), 그 run을 기준으로 둔 점은 `baseline_unreadable`이다. 추세 전체를 실패로 답하지 않는다. 비구성원만 404다.

### GET /projects/{id}/finding-reviews

- `?fingerprint=<fp2>`: 그 식별의 모든 판정 version(최신 먼저).
- `?cursor=<fp2>&limit=N`: fingerprint별 최신 version을 cursor pagination으로. `limit`은 1..200(기본 50).
- 응답은 `{items, next_cursor, can_review}`다. 권한은 구성원(viewer 포함)이고 비구성원은 404다.

### POST /projects/{id}/finding-reviews

- 본문은 `fingerprint`, `disposition`, `reason`, 선택 `expires_at`, 선택 `path_prefix`, `run_id`, `revision`, `finding_id`다.
- 권한은 소유자·manager·runner다. viewer 403, 비구성원 404.
- 사유 없음, 2000자 초과, 과거 만료, `open`에 만료·경로 지정, 그 리비전 본문에 같은 fingerprint의 발견이 없음은 422 `VALIDATION_FAILED`다.
- 새 version이면 201, 같은 키·같은 요청의 재전송이면 기존 행과 200이다. 둘 다 `ETag: "<version>"`을 준다. 헤더 규칙은 [멱등성과 동시 변경](#멱등성과-동시-변경)에 있다.

### 발견의 수정 요청문과 GitHub 이슈

발견 하나의 수정 요청문과 GitHub 이슈 본문은 서버의 한 builder([`fix_request.go`](../internal/report/fix_request.go))가 저장 보고서의 구조화 필드와 고정 문구로만 만든다. 화면의 "수정 요청문 복사"와 이슈 본문이 같은 글이고, 이슈 본문은 [GitHub에 쓰는 규칙](REPORT.md#발견-카드의-동작)을 더 따른다. 결정은 [A94](decisions/reports.md#보고서)다. 발견 ID가 그 리비전에 없으면 404 `FINDING_NOT_FOUND`다.

| 경로 | 권한 | 결과 |
|---|---|---|
| `GET /runs/{id}/findings/{fid}/fix-request[?revision=N&current=D]` | 프로젝트 읽기 | `{run_id, revision, finding_id, format:"markdown", title, body}`. `current`는 화면이 읽은 비교의 현재 판정(판정 값 중 하나)이며 판정 줄에만 쓰인다. 감사 행은 없다. |
| `GET /runs/{id}/findings/{fid}/issue[?revision=N&include_code=B]` | 프로젝트 읽기 | `{issue, can_create, unavailable_reason, preview, github_permission}`. 만든 이슈가 있으면 그 이슈를, 없으면 만들 수 있는지와 만들 이슈를 준다. 표 아래 |
| `POST /runs/{id}/findings/{fid}/issue` `{revision, include_code}` | 소유자·manager·runner(viewer 403) | 201 새로 만듦(`created`) 또는 이전 시도의 이슈를 찾아 연결함(`adopted`), 200 이미 있음(`existing`). `Idempotency-Key` 필수. 성공하면 `finding_issue.created` 감사 행. |

**이슈 조회(`GET …/issue`).**

- 같은 발견 식별에 만든 이슈가 있으면 어느 실행에서 만들었든 `issue`다. 번호·주소·저장소·만든 사람·시각·만든 실행과 발견을 담는다.
- 없으면 만들 수 있는지와 이유, 만들 이슈의 제목·본문(`include_code` projection)을 준다.
- `github_permission`(`{capability: write_issues, state, reason, token_kind, checked_at}`)은 이슈가 없고 이 사용자가 만들 수 있을 때만 [권한 확인](GITHUB.md#권한-확인)의 결과다. 10초 제한이고 30초 동안 재사용한다.
  - `missing`이면 `can_create: false`와 그 이유다.
  - `unknown`·`not_checked`면 만들 수 있는 그대로다.
  - 그 밖에는 null이고 GitHub에 묻지 않는다.

**만들 수 없는 이유**(`unavailable_reason`, 그리고 POST 422 `ISSUE_UNAVAILABLE`의 `details.reason`):

- `issue_not_github_repository`(로컬·NFS 폴더, GitHub API가 없는 호스트)
- `issue_no_fingerprint`(fp2 식별이 없는 이전 생성기 발견)
- `issue_finding_fixed`(다시 확인하니 [고쳐진 문제](REPORT.md#carried-problems))
- `github_token_missing`(그 호스트의 플랫폼 인증정보 없음)
- `issue_role_required`(viewer, GET만)
- 그리고 GitHub가 답한 이유:
  - `github_unauthorized`(토큰 거부)
  - `issue_write_forbidden`(플랫폼 계정에 이슈 쓰기 권한 없음, 403)
  - `issues_disabled`(저장소의 이슈가 꺼짐: 저장소 정보의 `has_issues=false` 또는 만들기의 410)
  - `repository_archived`
  - `repository_not_found`
  - `repository_moved`(저장소 주소가 redirect로 답함: 이름이 바뀌었거나 옮겨짐. redirect는 따라가지 않는다)
  - `issue_rejected`(GitHub가 이슈 자체를 거절함: 검증 실패, 너무 큰 본문 등 그 밖의 4xx).

이 이유들은 다시 보내도 같은 답이라 다시 시도할 수 없다고 답한다.

- rate limit은 503 `GITHUB_RATE_LIMITED`(`Retry-After`), 연결 실패·시간 초과·알 수 없는 응답은 502 `GITHUB_UNAVAILABLE`이고 둘 다 다시 시도할 수 있다.
- 다른 요청이 만드는 중이거나, 결과를 모르는 시도 뒤 GitHub가 만들기를 끝낼 시간(45초) 안이면 409 `ISSUE_IN_PROGRESS`다.
- 만든 이슈의 `include_code`는 실제로 보낸 시도의 선택이다.

**한 번만 만들기.** 이슈 연결은 `finding_issues`의 프로젝트·fingerprint 행 하나다.

- 요청은 먼저 이 행을 3분 동안 잡고(`creating`), GitHub 호출을 트랜잭션 밖에서 하고, 만든 이슈의 번호·주소와 감사 행을 한 트랜잭션에 적는다(`created`).
- 본문 끝의 숨은 표지 `<!-- codeye:finding-issue id=<행 ID> -->`는 그 행의 임의 ID만 담는다.
- GitHub가 분명히 거절하면 행을 지운다. 단, 이어받은 행은 앞선 시도가 이슈를 만들었을 수 있으므로 어떤 경우에도 지우지 않는다.
- GitHub에 보내기 전의 일시 실패(연결 실패, rate limit, 플랫폼 계정 이름을 읽지 못함)는 행을 남기고 잡은 시간을 바로 끝낸다.
- 만들기를 보낸 뒤 결과를 모르면 45초(`findingissue.Settle`) 더 잡아 두어 GitHub가 저장을 끝낼 때까지 다음 요청이 409를 받는다.
- 다음 요청은 그 행을 이어받아 플랫폼 계정이 그 저장소에 만든 최근 이슈 300개에서 표지를 찾고(작성자가 플랫폼 계정이고 pull request가 아닌 것만), 있으면 새로 만들지 않고 연결한다.
- 이어받은 행은 앞선 시도가 보낸 실행·리비전·발견·저장소·코드 포함 여부를 그대로 두므로, 연결한 이슈의 기록과 감사 행은 GitHub에 실제로 있는 이슈를 말한다(재시도에서 코드 포함을 바꿔도 마찬가지다).
- 표지를 찾지 못했을 때만 행을 새 요청의 값으로 바꾼 뒤 만든다.
- 표지 검색은 검색 색인이 아니라 이슈 목록(`creator=<플랫폼 계정>`)으로 하므로 방금 만든 이슈도 보인다.
- 브라우저가 응답을 기다리지 않고 떠나도 만들기와 기록은 끝까지 진행한다.

## 구성원

형식은 OpenAPI `Member`와 [`examples/accounts.json`](../examples/accounts.json)이다.

| 경로 | 본문 | 결과 |
|---|---|---|
| `GET /projects/{id}/members` | — | `{items}`. 소유자, manager, runner, viewer 순, 그 안에서 사용자 이름 순 |
| `POST /projects/{id}/members` | `{email, role}` 또는 `{username, role}` | 200 `Member`. 이메일이나 기존 사용자 이름으로 구성원을 추가하거나 역할을 바꾼다 |
| `PUT /projects/{id}/members/{uid}` | `{role}` | 200 `Member`. 사용자 ID로 구성원을 추가하거나 역할을 바꾼다 |
| `DELETE /projects/{id}/members/{uid}` | — | 204. 구성원이 아니었으면 아무것도 바꾸지 않고 204 |

- 권한은 소유자와 manager다. viewer·runner 403, 비구성원(관리자 포함) 404.
- `role`은 `manager`, `runner`, `viewer`이고 그 밖은 422다. 소유자는 바꾸거나 제거할 수 없다(409). 없거나 비활성인 사용자는 404다.
- 역할 확인이 먼저라 viewer·runner는 계정 존재와 무관하게 403이다. manager에게는 없는·비활성·형식이 틀린 식별자가 모두 같은 404다. 이메일의 앞뒤 공백과 대소문자, 기존 사용자 이름의 대소문자는 무시하되 완전히 일치해야 한다. [결정 기록](DECISIONS.md)
- 변경과 감사 기록(`project.member_set`, `project.member_removed`, detail에 이전 역할)은 같은 트랜잭션이다. 제거된 사용자의 다음 요청은 404이고 열린 이벤트 스트림은 다음 poll에서 `closed`(`access_revoked`)로 끝난다.

## 계정과 관리자

관리자 경로는 활성 관리자의 세션이 필요하다. 관리자 역할은 어떤 프로젝트도 열지 않는다. 형식은 OpenAPI의 `UserView`, `UserWithLink`, `AuditPage`와 [`examples/accounts.json`](../examples/accounts.json)이다.

| 경로 | 본문 | 결과 |
|---|---|---|
| `GET /admin/users` | — | `{items: UserView[], next_cursor}`. hash·salt는 없다 |
| `POST /admin/users` | `{username, display_name?, is_admin?}` | 201 `{user, login_link}`. 비밀번호 없는 계정(`must_change_password: true`)과 일회용 로그인 링크. 쓰인 이름 409 |
| `POST /admin/users/{id}/disable` | — | 200 `UserView`. 모든 세션과 쓰지 않은 로그인 링크 폐기. 마지막 활성 관리자 409. 이미 비활성이면 변경 없이 200 |
| `POST /admin/users/{id}/enable` | `{reset_password}`(필수 boolean) | 200 `{user, login_link}`. 비활성 사용자를 다시 사용하게 한다. 표 아래 |
| `PUT /admin/users/{id}/admin` | `{is_admin}` | 200 `UserView`. 마지막 활성 관리자 해제·비활성 사용자 지정 409 |
| `POST /admin/users/{id}/password-reset` | — | 200 `{user, login_link}`. 비밀번호 삭제, 모든 세션과 이전 로그인 링크 폐기, 새 로그인 링크. 자기 자신과 로그인 링크 전용 사용자는 각각 409, 비활성 사용자는 404. 링크로 시작한 세션은 비밀번호 변경에 묶이고 그 세션의 감사 행에 `link_issued_by`가 붙는다 |
| `GET /admin/source-roots` | — | `{items: AdminSourceRoot[]}`: `{id, label, path, everyone, created_at, grants: [{user_id, username, granted_at}]}`. 서버 경로는 관리자에게만 보인다 |
| `POST /admin/source-roots` | `{path, label?, everyone?}` | 201 `AdminSourceRoot`. 절대 경로의 있는 폴더여야 한다(422 `FOLDER_NOT_FOUND`). CODEYE 데이터 디렉터리 안은 422 `FOLDER_HOLDS_CODEYE_DATA`, 같은 경로·이름 409. label을 비우면 폴더 이름. 감사 `source_root.added`(와 `source_root.everyone_set`) |
| `PUT /admin/source-roots/{rid}/everyone` | `{everyone}` | 204. 모두에게 열거나 닫는다(사용자별 grant는 그대로). 감사 `source_root.everyone_set` |
| `PUT/DELETE /admin/source-roots/{rid}/grants/{uid}` | — | 204. 이미 그 상태면 변경 없이 204 |
| `GET /admin/providers` | — | `{items: [{id, kind, host, api_url}]}` |
| `POST /admin/providers` | `{host}` | Git host 승인. 새로 더하면 201, 이미 있으면 200(`AdminProvider`). `github.com`은 `github`, 그 밖은 `ghes`. 형식 오류 422. 감사 `provider.added` |
| `GET /admin/github-credentials` | — | `{managed, check_interval_seconds, items: GitHubCredential[]}`. `git_hosts`와 토큰 출처를 설정했거나 저장된 항목이 있는 호스트별 플랫폼 GitHub 인증정보의 `codeye status`와 같은 상태(`configured`·`stored_unchecked`·`missing`·`unreadable`)·사유·토큰 파일 상태·출처, 승인된 provider 종류, 마지막 확인(`result`, `checked_at`, `checked_by`: `start`·`administrator`), 다시 확인 가능 여부와 시각, 그 호스트에 개인 토큰을 저장한 계정 수(`personal_tokens`, 누구인지는 없음). 토큰은 없다. 설치를 관리하지 않는 controller는 `managed: false`와 빈 목록 |
| `POST /admin/github-credentials/check` | `{host}` | 200 `GitHubCredential`. 서비스 시작과 같은 확인(저장된 토큰으로 `GET /user`)을 한 번 더 한다. 인증정보 파일은 바꾸지 않는다. 호스트마다 마지막 시도에서 1분 안이면 429 `RATE_LIMITED`와 `Retry-After`, 모르는 호스트 404, 저장된 토큰이 없거나 설치를 관리하지 않으면 409. 감사 `github.credential_checked` |
| `PUT /admin/github-credentials/token` | `{host, token}` | 200 `GitHubCredential`(`source: "administrator"`). 관리자가 호스트의 플랫폼 토큰을 설정 파일 대신 저장한다. 표 아래 |
| `POST /admin/users/{id}/git-credentials/remove` | `{host}` | 200 `{user_id, host, removed: true}`. 관리자가 다른 계정의 개인 Git 토큰(파일 항목과 행)을 지운다. 비활성 소유자의 프로젝트를 플랫폼 토큰으로 다시 읽게 할 때 쓴다. 토큰은 읽지 못하고 응답에도 없다. 없으면 404. 감사 `account.git_credential_removed`(host, user_id) |
| `POST /admin/github-credentials/token/remove` | `{host}` | 200 `GitHubCredential`. 관리자가 저장한 토큰(`source: "administrator"`)만 지운다. 설정이 준 토큰이나 저장된 토큰이 없으면 409, 모르는 호스트 404. 감사 `account.github_token_removed`(host) |
| `GET /admin/github-credentials/permissions?host=H&repository=OWNER/REPO` | — | 200 `GitHubPermissionCheck`. 플랫폼 인증정보가 저장소에서 할 수 있는 일을 GET 요청만으로 확인한다. 표 아래 |
| `GET /admin/runtime-paths` | — | 관리자에게 로컬 도구의 수동 지정 값(`paths`), 시작 시 찾은 기본값(`automatic_paths`), `auto_detect`와 `editable`을 반환한다. |
| `PATCH /admin/runtime-paths` | `{"paths":{"java":"/opt/jdk-21","go":""}}` | Python·JDK·Go·Cargo·Node 중 보낸 키만 한 번에 저장한다. 빈 문자열은 수동 지정을 해제한다. 일반 사용자 또는 CSRF 오류는 403, 별도 controller는 409, 알 수 없는 키는 400, 실행 파일 확인 실패는 422와 해당 키를 반환한다. 값이 바뀐 저장은 감사 `service.settings_set`을 남기고, 남기지 못하면 저장을 되돌리고 503이다([감사](SECURITY.md#감사)). [사용 안내서](GUIDE.md#언어-도구-경로) |
| `GET /admin/opencode` | — | 저장한 경로와 모델, 수정 가능 여부, 현재 선택된 모델과 연결 확인 결과, 설정 파일의 등록 모델. 표 아래 |
| `PUT /admin/opencode` | `{executable, config_file, credential_file, model, opencode_login?, opencode_data_dir?}` | 관리형 서비스의 로컬 OpenCode 설정을 교체한다. 표 아래 |
| `GET /admin/opencode/detected` | — | 서비스 계정이 이 머신에서 쓸 수 있는 것을 찾아 알린다. 아무것도 적용하지 않는다. 표 아래 |
| `POST /admin/opencode/probe` | — | 저장된 설정으로 합성 입력을 한 번 보낸다. 보내기 전에 감사 `service.settings_set`을 남기며, 남기지 못하면 보내지 않고 503이다. 응답의 `probe`와 `reason`으로 결과를 확인한다. 확인이 모델 공급자 때문에 실패했으면(`reason`이 `model_unavailable`·`model_rate_limited`·`model_auth_failed`·`model_not_found`) 응답과 `GET /admin/opencode`가 OpenCode가 알린 공급자의 HTTP 상태 `provider_status`(100~599)와 오류 종류 `provider_error`(아는 목록의 이름, 목록 밖은 `other`)를 싣고, 없으면 두 필드를 생략한다. 응답 본문·주소는 싣지 않는다([A136](decisions/models.md#모델-연결과-호출)). [관리자 설정](GUIDE.md#관리자-화면에서-연결하기) |
| `GET /admin/settings` | — | `ServiceSettings`: `{others_model_review, others_build_scripts, schedule_skip_unchanged, schedule_skip_max_age_hours, updated_at, service_origin, service_addresses, tls, self_recovery}`. 표 아래 |
| `PUT /admin/settings` | `{others_model_review?, others_build_scripts?, schedule_skip_unchanged?, schedule_skip_max_age_hours?, review_workflow?, max_active_agents?, max_model_requests?}`(하나 이상) | 200 `ServiceSettings`. 앞의 둘은 관리자가 아닌 사람이 시작한 run에 다음 배정부터 적용한다. 예약 설정은 입력이 같은 예약 실행의 생략(기본 켬)과 기준 보고서의 최대 나이(1..8760시간, 기본 168, 밖이면 400)이고 다음 결정부터 적용한다. 바뀐 값이 있을 때만 감사 `service.settings_set` |
| `GET /audit` | — | 전체 감사 기록 `AuditPage` |
| `GET /admin/retention` | — | `RetentionStatus`: 이 controller의 보존 정리 설정(`mode`, `every_seconds`, `older_than_seconds`), 최근 controller 정리와 노드마다 최근 정리(`RetentionSweep`), 지울 차례를 기다리거나 실패한 파일 수(`files_queued`, `files_failed`), 진행 중·실패한 프로젝트 삭제 수([운영](OPERATIONS.md#보존-정리)). 정리의 `detail` 키는 표 아래 |

표에서 줄인 경로의 자세한 내용이다.

**`POST /admin/users/{id}/enable`.**

- 이전 세션과 로그인 링크는 살아나지 않는다. 구성원 자격·소유 프로젝트·관리자 역할이 다시 적용된다.
- `reset_password: false`면 이전 비밀번호가 다시 통하고 `login_link`는 null이다.
- `true`면 같은 트랜잭션에서 비밀번호 재설정을 해 `login_link`를 준다. `POST /admin/users/{id}/password-reset`과 같은 링크·만료·감사다.
- 링크 전용 사용자에게 `true`는 409 `RESET_NOT_APPLICABLE`이고 사용자는 비활성으로 남는다.
- 이미 활성이면 `false`는 변경 없이 200, `true`는 재설정이다.
- 없는 사용자는 404다.
- 감사: `user.enabled`(되살렸을 때), `auth.password_reset`(재설정했을 때)

**`PUT /admin/github-credentials/token`.**

- `host`는 설정의 `git_hosts`에 있어야 한다. 아니면 404다.
- 서비스 시작과 같은 확인(그 호스트 API에 `GET /user`)이 계정을 알려 줄 때만 인증정보 파일에 저장한다.
- 다음 경우는 어느 것도 저장하지 않는다.
  - 거부된 토큰: 422 `GITHUB_TOKEN_REFUSED`
  - 권한 없음: 422 `GITHUB_FORBIDDEN`
  - 한도 소진: 503 `GITHUB_RATE_LIMITED`
  - GitHub에 닿지 못했거나 알 수 없는 응답(확인하지 못한 토큰), 또는 provider 미등록: 502 `GITHUB_UNAVAILABLE`
- 토큰 형식이 틀리면 400이다.
- 호스트마다 마지막 시도에서 1분 안이면 429 `RATE_LIMITED`와 `Retry-After`다. 다시 확인과 같은 한도다.
- 설치를 관리하지 않거나 저장된 파일을 읽을 수 없으면 409다.
- 토큰은 응답·오류·로그·감사에 없다.
- 감사 `account.github_token_set`(host, login)

**`GET /admin/github-credentials/permissions`.** 규칙은 [권한 확인](GITHUB.md#권한-확인)에 있다.

- 응답: `{host, repository, checked_at, token_kind, scopes, account, installation, capabilities: [{name, state, reason}]}`
- 승인된 호스트의 플랫폼 인증정보가 저장소에서 할 수 있는 일을 확인한다. `repository`를 빼면 토큰만 확인한다. GitHub에는 GET 요청만 보낸다.
- 권한 이름: `read_repository`·`read_contents`·`read_pull_requests`·`write_pull_request_comments`·`write_issues`·`read_collaborator_permission`
- 상태: `granted`·`missing`·`unknown`·`not_checked`
- `token_kind`: `none`·`classic`·`app_installation`·`other`·`unknown`. `scopes`는 classic 토큰만, `installation`은 설치 토큰만 있다.
- 저장하지 않는다. 같은 호스트·저장소·토큰은 30초 동안 같은 결과(같은 `checked_at`)다.
- 확인 전체에 20초 제한이 있다.
- 잘못된 query는 400, 승인되지 않은 호스트는 404, 그 호스트의 API를 쓸 수 없으면 409다.
- 감사하지 않는다.

**`GET /admin/opencode`.** [모델 설정](REVIEW.md#모델-설정)

- 인증 파일 내용은 전달하지 않는다.
- 설정 파일에 `agent.model.effort`가 있으면 `effort`를 읽기 전용으로 싣는다.
- 모델 이름이 형식에 맞지 않으면 `reason: model_name_invalid`다.
- **등록 모델 `models`.** 선택한 OpenCode 설정 파일이 등록한 모델이다. 항목은 `{id, name, provider, default}`이고 `PROVIDER/MODEL`, 모델과 공급자의 표시 이름, 파일 자체의 기본 모델인지를 뜻한다.
  - 이름만 싣는다. 키·주소·머리글·파일 내용은 싣지 않는다.
  - 1.x의 `provider`와 2.x의 `providers`를 모두 읽고, 쓸 수 없는 항목은 뺀다.
  - 목록은 제공자마다 한 번만 읽는다. 500개를 싣거나 5000개 항목을 살피면 멈추고 `models_truncated: true`로 알린다. 쓸 수 없는 항목도 살핀 수에 든다.
  - 잘린 목록에는 파일의 기본 모델이 빠질 수 있다. 그 모델은 `model`에 직접 넣어 쓸 수 있다.
  - 관리형 설치가 아니면 `models`는 빈 배열이다.
  - `GET /setup`은 모델을 목록으로 읽지 않는다.
- **`models_source`.** 읽은 곳이다.
  - `config_file`: 저장한 파일
  - `default_config`: 설정 파일을 고르지 않았을 때의 서비스 계정 기본 설정 `opencode.json`, 없으면 `opencode.jsonc`. `models_file`에 그 경로를 싣는다. 서비스 계정 홈 아래면 `~/`로 줄이고, 홈 밖이면 파일 이름만 싣고 경로는 싣지 않는다.
  - `none`
  - 읽을 파일이 있는데 읽지 못하면 `models_error: unreadable`이다.

**`PUT /admin/opencode`.**

- 경로는 절대 경로 또는 서비스 계정의 `~/`로 입력한다. 빈 값은 설치 기본값을 쓴다.
- 저장은 모델을 호출하지 않으며 새 분석부터 적용된다.
- 값이 바뀐 저장은 감사 `service.settings_set`을 남기고, 남기지 못하면 저장을 되돌리고 503이다([감사](SECURITY.md#감사)).
- 설정 파일의 effort와 제한시간은 바꾸지 않고 그대로 둔다.
- 등록 모델이 있고 기본 모델이 없는 설정 파일은 `model`이 비어 있어도 저장한다. 응답은 `configured: false`, `reason: model_not_configured`이고 `models`로 고를 수 있다.
- 모델 이름이 형식에 맞지 않으면 422 `VALIDATION_FAILED`에 `details.reason: model_name_invalid`다.
- `opencode_login`(`managed`·`store`·`home`)과 `opencode_data_dir`(절대 경로, `store`만)은 선택이다. 빠지면 저장된 값을 유지한다.
- 다음은 422 `VALIDATION_FAILED`다. 모르는 모드, 인증 파일과의 조합, `store`가 아닌 모드의 데이터 디렉터리, 상대 경로.
- 응답과 GET은 두 필드를 항상 싣는다(기본 `managed`, `""`). 데이터 디렉터리를 쓸 수 없으면 `reason: opencode_data_dir_unavailable`이다.

**`GET /admin/opencode/detected`.** 관리자만 부르고 읽기만 하며 감사 기록이 없다([A134](decisions/models.md#모델-연결과-호출)).

- `executables`: 설치 프로그램의 `~/.opencode/bin/opencode`와 서비스 프로세스 PATH의 디렉터리에서 찾은 실행 파일이다. 최대 8개, `{path, version, support}`다.
  - `path`는 실행 파일 칸에 그대로 넣는 값이다. 서비스 계정 홈 아래면 `~/`, 그 밖은 절대 경로다.
  - `version`은 `--version`이 답한 판이다. 못 읽으면 `""`다.
  - `support`는 `tested`·`untested`·`unknown`이다. 각각 시험한 판, 읽었으나 시험하지 않은 판, 판을 읽지 못함이다.
- `config_file`: `{exists, name, path, models, models_truncated, models_error}`. 서비스 계정의 기본 설정 파일(`opencode.json`, 없으면 `opencode.jsonc`)이 있는지와, 있으면 이름·설정 파일 칸에 넣는 `path`(홈 밖이면 생략)·등록한 모델이다. 모델은 `GET /admin/opencode`의 `models`와 같은 이름만의 목록이다.
- `login`: `{store_found}`. OpenCode 데이터 디렉터리가 있는지만 알린다. `store`·`home` 로그인의 전제이고 내용은 읽지 않는다.
- 같은 때 한 번만 실행한다. 이미 실행 중이면 409 `CONFLICT`(재시도 가능)다. 웹이 OpenCode를 관리하지 않는 설치도 409다.

**에이전트 작업.** 역할별 분석을 선택한 뒤 접수한 실행은 `analysis_revision`에 `workflow_version`, `report_version`, `guide_sha256`을 돌려준다. `progress.agents`에 현재 세대의 사용 중인 자리, 대기·종료·실패 작업 수, 정리 확인이 필요한 작업, 대기 사유와 역할·자원별 점유를 반환한다. `wait_ms`와 `work_ms`는 작업별 시간의 합이라 동시에 진행한 경우 경과 시간보다 길 수 있다. 사용 중인 자리에 정리 미확인도 포함한다.

관리자는 `PUT /admin/settings`에서 `review_workflow`, `max_active_agents`와 `max_model_requests` 중 바꿀 값만 보낸다. GET과 PUT의 `agent_queue`는 [전체와 노드별 점유 예시](../examples/agent-queue.json)와 같다. 닫힌 작업은 과제별 기록에서 읽는다. [노드의 작업 배정](EXECUTION.md#에이전트-작업-배정)은 기존 attempt 이벤트 경로에 `kind=agent_work`로 요청한다. `operation=acquire`의 응답이 같은 작업 id와 세대의 running일 때만 시작한다. 완료 요청은 `operation=finish`와 결과를 담는다.

**`GET /admin/settings`.** 아래 필드는 읽기만 하며 감사를 남기지 않는다.

- `service_addresses`: 이 서비스가 받는 주소 전부다(`{origin, kind}`). kind는 `configured`·`this_machine`·`name`·`lan`·`vpn`이다.
- `tls`: controller가 서비스하는 인증서 파일의 만료다. `codeye status`의 `tls`와 같은 모양이고 요청마다 파일을 읽는다. 30일 안이면 `expiring`, 지났으면 `expired`다. TLS가 없으면 null이다.
- `self_recovery`: 사용자 서비스 감시의 기록(`{recoveries[], operator_stop, gave_up, record_unreadable}`, [자동 복구](OPERATIONS.md#자동-복구))이다. 설치의 상태 디렉터리 없이 띄운 controller는 null이다.

**`GET /admin/retention`의 정리 `detail`.**

- 키는 `^[a-z][a-z_]{0,39}$`이고 32개까지, 값은 0 이상의 수다. 키가 40자까지이므로 `<종류>_<이유>`의 이름은 짧게 짓는다.
- 노드는 운영자의 복구 확인과 관련해 `attempts_awaiting_operator`·`attempts_operator_confirmed`(0이 아닐 때만)와 확인으로 풀린 대상 수 `workspace_operator_confirmed`·`snapshot_operator_confirmed`·`retired_agent_operator_confirmed`를 더한다.
- controller 정리의 키:
  - `raw_rows`: 기준보다 오래된 원시 산출물 행
  - `marked_rows`·`queued_contents`: `apply`가 표시한 행과 지울 차례에 넣은 내용
  - `files_kept`: 다른 행이 다시 참조하거나 빈 내용이라 남긴 파일
- 노드 정리의 키:
  - 대상 종류별 수: `snapshot`, `workspace`, `retired_agent`
  - 남긴 이유: `snapshots_kept_busy`, `snapshots_kept_needed`, `snapshots_kept_unconfirmed`, 그리고 `<종류>_kept_<이유>`
  - `<이유>`의 값:
    - `in_use`: 끝나지 않은 attempt
    - `awaiting_operator`: 정리 확인 없이 끝난 attempt
    - `unknown`: journal이 모르는 attempt, journal 없음
    - `unreadable`: 읽을 수 없는 디렉터리나 journal
  - 디렉터리 훑기가 상한에 닿았음: `scan_cut_short`와 `more`
- 지울 차례를 기다리는 파일 수는 정리의 `detail`이 아니라 `RetentionStatus.files_queued`다.

**공통 규칙.**

- 로그인 링크(`login_link.url`, `expires_at`)는 응답에 한 번만 나온다. 관리자는 링크를 사용자에게 안전한 경로로 전달하고, 사용자는 링크로 로그인한 뒤 `POST /session/password`로 비밀번호를 정한다. 그 전에는 다른 경로가 403 `PASSWORD_CHANGE_REQUIRED`다.
- source root와 provider는 위의 웹 경로나 운영자 CLI(`codeye source-root add`, `codeye provider add`)로 더한다.
- 웹에서 더한 root는 `codeye up`이 띄운 에이전트가 배정에서 경로를 받아 바로 읽는다. 이 에이전트의 능력은 `source:controller`다. 따로 띄운 노드는 자기 등록에 든 root만 읽는다.
- `codeye up`은 첫 관리자(링크 전용 계정)와 로그인 링크를 만든다. 그 관리자는 `POST /session/email`로 이메일과 비밀번호를 정한다. controller를 따로 띄운 운영자는 `codeye user create --admin`, 비밀번호 직접 지정은 `codeye user passwd`를 쓴다([운영](OPERATIONS.md#계정과-관리자-cli)).
- 감사 기록 항목은 `id`(문자열), `occurred_at`, `actor_kind`, `actor_user_id`, `actor_username`, `actor_node_id`, `action`, `target_type`, `target_id`, `project_id`, `request_id`, `detail`이다. action 목록과 detail 규칙은 [보안](SECURITY.md#감사)에 있다.

## 노드 API 요약

노드 에이전트가 관리 서버에서 작업을 받는 경로다. SSH 원격 실행은 없다. 상태 전이·lease·fencing·정리 확인의 규칙은 [실행](EXECUTION.md)에 있고 필드는 OpenAPI를 따른다.

| 경로 | 요약 |
|---|---|
| `POST /nodes/enroll` | 운영자 CLI가 발급한 만료·1회용·철회 가능 등록 토큰(pool·승인 source root에 묶임)으로 등록하고 `node_secret`을 한 번 받는다. 서버는 hash만 저장한다. `protocol_version`은 서버가 지원하는 값(현재 `0.1`)과 정확히 같아야 하며, 다르면 422 `PROTOCOL_UNSUPPORTED`이고 작업을 주지 않는다. |
| `POST /nodes/{id}/heartbeat` | 관측한 워커·능력·용량과 `last_command_sequence`를 보고하고 그 cursor 이후 명령을 받는다. `capacity.cpu_cores`는 [대기 시간에 따라 줄일 수 있는 배정 예산](EXECUTION.md#대기-시간에-따른-배정-조절)이다. |
| `POST /nodes/{id}/claims` | idle 워커 ID와 `Idempotency-Key`로 작업을 요청한다. 응답은 `{lease, job}`이다. 같은 키의 응답은 최초 배정이므로 다시 받았을 때는 실행 전 attempt heartbeat로 아직 소유하는지 확인한다. |
| `POST /attempts/{id}/heartbeat` | node·worker·epoch로 lease를 연장하고 취소 요청 여부를 받는다. |
| `POST /attempts/{id}/events` | `client_event_id`로 멱등. `snapshot_fixed`, `task_created`(선택 `stage`·`weight`), `task_status`(선택 `record_status`), `task_progress`(단계의 지금 대화 번호와 전체 수), `run_advance`, `inputs_identified`(소스 확보 뒤 `snapshot_fixed` 전에 attempt마다 한 번 보내는 분석 입력 digest. 응답의 `inputs_decision`이 `skip`이면 `basis_run_id`가 있고 워커는 결과 `skipped`로 끝낸다. [입력이 같은 예약 실행의 생략](EXECUTION.md#입력이-같은-예약-실행의-생략)). 응답에 run 이벤트 순번과 version이 있다. |
| `PUT /attempts/{id}/artifacts/{client_artifact_id}` | 크기·SHA-256 헤더와 바이트를 대조해 저장한다. `Content-Length`가 없으면 411, 불일치는 422 `INTEGRITY_MISMATCH`. 같은 재전송은 같은 201이다. 확정 직전에 파일이 제거됐으면 503 `UNAVAILABLE`(`retryable: true`)이고 같은 바이트를 다시 보낸다. |
| `POST /attempts/{id}/complete` | epoch·정리 상태·결과 manifest를 확인하고 결과를 접수한다. 접수된 성공은 `finalizing`을 거쳐 보고서 게시에서 종결된다. 결과 `skipped`는 `inputs_identified`의 답이 `skip`이었던 attempt만 보낼 수 있고 run은 `skipped`가 된다. 선택 필드 `cleanup_notes`(`[{task_key?, code}]`, 최대 32개)는 `cleanup_state: "uncertain"`의 까닭이다. controller는 닫힌 목록 밖의 코드와 중복을 버리고 `confirmed`의 까닭은 적지 않으며, 그것 때문에 완료를 거절하지 않는다. 까닭이 있으면 완료 digest에 들어가고, 없으면 digest가 이전과 같다(A139). |
| `POST /attempts/{id}/cleanup` | `recovery_required` attempt의 실제 정리 확인. 이미 해제하고 확인한 attempt는 취소·건너뜀으로 끝난 뒤에도 같은 소유자의 재전송에 기존 상태를 돌려준다. |
| `POST /nodes/{id}/snapshot-releases` | 보존 정리가 지우려는 snapshot 사본의 manifest digest(최대 200)를 묻는다. 끝나지 않은 run이 쓰는 것은 남기고, 나머지는 그 노드의 위치 기록을 같은 트랜잭션에서 지운 뒤 `released`로 돌려준다 |
| `POST /nodes/{id}/retention-sweeps` | 노드가 끝낸 보존 정리 한 번의 결과(방식, 기준, 대상·지운 디렉터리 수와 바이트, 결과와 사유)를 남긴다. 202 |

- 인증 실패와 철회된 노드는 401 `NODE_UNAUTHENTICATED`다. 경로의 node ID가 인증한 노드와 다르거나 다른 노드의 attempt면 404다. 다른 worker·이전 epoch·만료·종료된 attempt는 409 `STALE_ATTEMPT`다.
- 워커에게 node secret을 주지 않고 에이전트가 중계한다.
- 에이전트가 워커에 넘기는 job의 허가 두 개 `allow_model_review`, `allow_repository_code`는 노드 설정, 프로젝트의 분석 선택, 배정의 `offered`가 모두 허용할 때만 참이다([claim](EXECUTION.md#claim)). 포크에서 온 PR head의 저장소 코드는 허용하지 않는다. run 요청은 이 둘을 정하지 않는다.
- `allow_dependency_fetch`는 운영자 스위치와 프로젝트 선택 `fetch_dependencies`가 둘 다 켜졌을 때만 참이다([의존성 준비](ARCHITECTURE.md#의존성-준비)).

heartbeat에는 선택 필드가 둘 있다([실행](EXECUTION.md#운영자-복구-확인을-노드가-알게-하는-길)).

- 응답의 `operator_recoveries`: 운영자가 복구를 확인한 이 노드의 attempt다. 항목은 `attempt_id`·`node_id`·`worker_id`·`lease_epoch`·`confirmed_at`이고 한 응답에 최대 100개다.
- 요청의 `operator_recovery_results`: 그 답이다. 항목은 `attempt_id`·`state`·`code`·`verification`·`processes_alive`이고 최대 100개다.
- 노드가 답할 때까지 제안은 계속 온다. `acknowledged`·`rejected`로 답한 것은 오지 않는다.
- 이전 controller는 제안하지 않고 이전 에이전트는 응답의 필드를 읽지 않는다. 그래서 어느 쪽이 이전 버전이어도 이전처럼 동작한다.

## 호환과 버전

- 응답 필드는 추가만 한다. 웹은 `activity`, `event_sequence`, `trigger`, 계획 필드가 없는 서버에서도 동작한다(polling, 표시 생략).
- enum 값을 추가하면 구버전 UI가 모르는 값을 "알 수 없음"과 원문으로 안전하게 표시해야 한다. 필수 필드 추가나 의미 변경은 API·스키마 버전 정책을 따른다.
- 모호한 버전을 자동 추정해 실제 API 호출을 반복하지 않는다.
- 노드 프로토콜은 등록 때 정확한 버전 일치를 요구한다. 범위 협상은 없다.
- 구버전 컨트롤러는 `task_created`의 `stage`·`weight`를 거부하므로 업그레이드할 때 컨트롤러를 워커보다 먼저 올린다.
- 서버는 migration 이력이 바이너리의 최신과 정확히 같을 때만 시작한다. 더 새 schema의 DB에서 이전 바이너리는 시작하지 않는다(`schema_newer`). 운영 절차는 [운영](OPERATIONS.md)에 있다.

관련 요구사항·수용 시험은 다음과 같다. 요구사항 정의는 [요구사항](REQUIREMENTS.md), 수용 시험 정의는 [시험](TESTING.md)에 있다.

- 요구사항: REQ-013, REQ-016, REQ-017, REQ-022, REQ-023, NFR-003, NFR-004
- TC-25: 예약
- TC-46~TC-52: loopback 보호, 일회용 토큰과 세션, 선언 등록, ACL 404/403, 멱등 202와 DB 실패 503, readiness, 정적 파일 경계
- TC-99: 단계 집계, SSE 순번 누락, 계획 분모 변경
- TC-140~TC-157: 경로별 격리와 감사, 비밀번호 로그인과 제한, 관리자, TLS, 재설정 기록, 이름으로 구성원 추가
