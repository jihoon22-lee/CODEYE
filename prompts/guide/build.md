# 빌드·실행 준비

문서대로 설치하고 빌드해 실제로 실행되는 방법을 찾는다. 테스트, 앱 실행·QA, 부하 테스트가 여기서 찾은 방법을 그대로 쓴다.

## 받는 것

언어, 구성 요소, 시작점, 해당 여부, 문서의 약속. 지난 분석이 있으면 저장한 실행 방법, 그때 막힌 곳, 뒤 단계가 그때 해 보지 못한 것과 이유가 함께 올 수 있다.

## 순서

1. 저장한 실행 방법이 있으면 설정과 서비스를 준비하고(4와 5) 그대로 해 본다. 되면 2를 건너뛴다.
2. 문서의 설치·빌드 명령을 적힌 그대로 실행한다. 문서에 없으면 아래에서 고른다. 프로젝트에 든 실행 파일(`./mvnw`, `./gradlew`)과 잠금 파일을 먼저 쓴다.

   | 언어 | 설치와 빌드 | 테스트까지 준비됐는지 |
   |---|---|---|
   | Java | `./mvnw -DskipTests package`, `./gradlew assemble` | `./mvnw test -Dtest=이름`, `./gradlew test --tests 이름` |
   | Go | `go mod download`, `go build ./...` | `go test -run '^$' ./...` |
   | C/C++ | `cmake -S . -B build && cmake --build build`, `make` | `ctest --test-dir build -N` |
   | Python | `python3 -m venv .venv`, `.venv/bin/pip install -e '.[dev]'` | `.venv/bin/pytest --collect-only -q` |
   | JS/TS | `npm ci`, `pnpm install --frozen-lockfile`, `npm run build` | 테스트 하나만 실행 |
   | Rust | `cargo fetch`, `cargo build` | `cargo test --no-run` |

3. 테스트, 규칙 검사, 타입 검사에 쓰는 개발용 패키지까지 지금 받는다. 내려받을 수 있는 단계는 여기뿐이고, 언어별 패키지 저장소, Playwright의 브라우저, GitHub에서 받을 수 있다. 표의 마지막 칸으로 테스트 도구까지 받아졌는지 확인한다.
   - 브라우저는 패키지와 함께 받아지지 않는다. 브라우저 테스트가 있거나 브라우저 확장 프로그램이면 `npx playwright install chromium`을 따로 한다(Python은 `.venv/bin/playwright install chromium`). 관리자 권한이 없으므로 `--with-deps`는 뺀다.
   - 프로젝트에 Playwright가 없으면 홈 폴더에 새 폴더를 만들고 거기서 `npm install playwright`부터 한다.
   - Playwright가 이 운영체제를 지원하지 않는다고 하면 앞에 `PLAYWRIGHT_HOST_PLATFORM_OVERRIDE=ubuntu24.04-x64`(ARM은 `ubuntu24.04-arm64`)를 붙인다.
   - 뒤 단계가 지난번에 해 보지 못한 것을 받았으면 이유를 읽고, 여기서 준비할 수 있는 도구, 브라우저, 시험 자료를 준비한다.
4. 설정이 필요하면 예시 설정(`.env.example`)을 보고 새 파일 `.env.guide`에 시험용 값을 채우고, 실행 명령이 그 파일을 읽게 한다. 실행 방법에는 설정의 이름만 적는다. 외부 서비스의 진짜 키가 있어야 하는 기능은 막힌 곳으로 적고 나머지를 계속한다.
5. DB 같은 다른 서비스가 필요하면 이 컴퓨터에 실행 파일이 있는지 보고 빈 것을 새로 띄운다. PostgreSQL은 `initdb`로 임시 폴더에 만들고 `postgres -D 폴더`로 띄운다. 뒤 단계가 다시 띄울 수 있게 띄우는 명령을 `services`에 적는다. SQLite처럼 파일로 쓰는 DB는 그대로 쓴다. 이미 돌고 있는 남의 DB에는 연결하지 않는다.
6. 구성 요소마다 한 번 실행한다.
   - 웹 앱, API 서버: 앱 시작으로 띄우고, 주소 하나가 제대로 답하는지 보고, 중지한다.
   - CLI: 도움말과 문서의 첫 예를 실행한다.
   - 라이브러리: 문서의 첫 예를 새 파일에 옮겨 실행한다.
   - 데스크톱 앱: 빌드한 뒤 `xvfb-run`이 있으면 그것으로 띄워 본다.
   - 브라우저 확장 프로그램: 3에서 받은 Chromium에 `--load-extension=빌드한 폴더`로 띄우는 스크립트를 쓴다(Playwright의 `launchPersistentContext`, `channel: 'chromium'`). 설치된 Google Chrome은 이 옵션을 받지 않는다.
7. 지난 분석의 막힌 곳을 받았으면 하나씩 다시 해 본다. 저장한 실행 방법이 그대로 되어도 빼놓지 않는다. 아직 막혔으면 같은 `id`로 `blockers`에, 이제 되거나 필요 없어졌으면 `cleared`에 적는다.
8. 실패의 까닭을 나눈다.

   | 까닭 | 할 일 |
   |---|---|
   | 도구·서비스·필요한 버전이 이 컴퓨터에 없다, 네트워크나 권한이 막혔다 | 막힌 곳으로 적는다 |
   | 저장소에 있어야 할 파일이 없다 | 예시로 만들 수 있으면 만들고, 없으면 파일 이름을 막힌 곳에 적는다 |
   | 문서의 명령이 틀렸거나 문서에 없는 일을 더 해야 했다 | 되는 방법으로 계속하고 문제(`doc_gap`)로 적는다 |
   | 프로젝트의 코드가 컴파일되지 않거나 시작하다 죽는다 | 문제(`error`)로 적는다 |

9. 성공한 명령만 모아 실행 방법을 적는다. 새 폴더에서 처음부터 해도 되는 순서여야 한다. 필요 없는 필드는 뺀다.

## 기록

`steps`의 `result`는 `pass`나 `fail`이다. `blockers`에는 끝까지 풀지 못한 것만 적는다. `cleared`에는 지난 분석의 막힌 곳만 적는다. `works`는 막혔던 일을 다시 해 성공한 명령이 근거로 있어야 하고, 그 일이 없어졌으면 `not_needed`다.

```json
{"list": "steps", "entry": {"command_id": "C2", "purpose": "문서대로 DB 표 만들기", "result": "fail", "note": "DATABASE_URL이 없어 멈췄다"}}
```

```json
{"list": "recipes", "entry": {
  "component_id": "order-api", "install": "go mod download", "build": "go build -o bin/api ./cmd/api", "test": "go test ./...",
  "start": "set -a; . ./.env.guide; exec ./bin/api", "ready_check": "http://127.0.0.1:8080/health", "stop": "중지 도구로 끝낸다",
  "settings": ["DATABASE_URL"], "services": ["PostgreSQL: postgres -D .guide/pg -p 5433"], "evidence": ["C1", "C4", "C6"]}}
```

```json
{"list": "blockers", "entry": {"id": "redis-missing", "title": "알림 작업을 띄우지 못했다", "reason": "Redis 실행 파일이 없다", "unblock": "이 컴퓨터에 Redis를 설치하고 다시 분석한다", "evidence": ["C7"]}}
```

```json
{"list": "cleared", "entry": {"id": "mail-server-missing", "result": "works", "reason": "가짜 메일 서버를 띄우니 가입 메일이 왔다", "evidence": ["C9"]}}
```

```json
{"list": "problems", "entry": {
  "id": "build-install-steps-migrate-missing", "result_item": "doc_gap", "severity": "medium", "occurs": "usual",
  "title": "문서대로 하면 표가 없어 서버가 죽는다", "condition": "README의 명령만 차례로 실행할 때",
  "impact": "처음 설치한 사람이 앱을 띄우지 못한다", "locations": ["README.md:12-18"], "evidence": ["C4"],
  "fix": "README에 make migrate를 넣는다", "promise_id": "install-steps"}}
```

## 끝내기

모든 구성 요소의 실행 방법을 적었고, 지난 분석의 막힌 곳을 모두 다시 해 보았고, 막힌 곳이 없으면 `done`이다. 일부만 되면 `partial`이다. 아무것도 실행하지 못했거나 실행 허가가 없으면 `not_done`이다. 문서만 있는 프로젝트는 `not_applicable`이다.
