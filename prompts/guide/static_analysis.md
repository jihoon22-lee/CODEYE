# 정적 분석

도구가 찾은 것을 코드에서 직접 읽고, 사용자에게 해가 되는 것만 골라 문제로 적는다.

## 받는 것

언어, 구성 요소, 실행 방법, 막힌 곳, 빌드에서 찾은 문제. 플랫폼이 돌린 도구 결과가 함께 오면 결과마다 id, 도구, 규칙, 위치, 메시지가 있다.

## 순서

1. 도구 결과가 있으면 도구마다 `tools`에 하나씩 적고 3으로 간다.
2. 도구 결과가 없으면 직접 돌린다. 프로젝트에 설정 파일이 있는 도구부터 그 설정대로 쓴다. 설치되지 않은 도구는 `missing`으로 적고 다음 도구를 쓴다.

   | 언어 | 도구 |
   |---|---|
   | Java | 컴파일러의 `-Xlint:all`, 빌드 파일에 설정된 SpotBugs·PMD |
   | Go | `go vet ./...`, `staticcheck ./...` |
   | C/C++ | 컴파일러의 `-Wall -Wextra`, `clang-tidy`, `cppcheck --enable=warning` |
   | Python | `ruff check`, 설정된 `mypy`나 `pyright`, `bandit -r` |
   | JS/TS | `npx --no-install tsc --noEmit`, `npx --no-install eslint .` |
   | Rust | `cargo clippy --all-targets` |
   | 비밀정보 | `gitleaks dir . --redact`. 없으면 `password`, `secret`, `token`, `PRIVATE KEY`를 검색한다 |

   직접 돌린 결과의 id는 `도구:규칙:경로:줄`로 짓는다. 예: `ruff:F821:src/orders.py:88`
3. 비밀정보, 보안 규칙, 정의되지 않은 이름과 타입 오류, 무시한 오류와 닫지 않은 자원, 나머지 순으로 읽는다. 모양과 이름에 관한 규칙은 마지막에 본다.
4. 결과마다 그 줄이 든 함수를 읽고 차례로 묻는다. 넘긴다는 답이 하나라도 나오면 `skip`이고, 넷을 다 지나면 `fix`다.
   - 제품 코드인가? 테스트, 예제, 자동으로 만든 파일이면 넘긴다. 비밀정보는 어디에 있든 본다.
   - 어떤 입력이나 상태가 이 줄에 닿는가? 부르는 곳을 검색해도 닿는 길이 없으면 넘긴다.
   - 닿으면 사용자가 무엇을 겪는가? 겪는 일이 없으면 넘긴다. 다만 쓰지 않는 코드, 곧 없어질 함수, `any`로 가린 종류처럼 다음에 고칠 때 틀리게 하는 것은 규칙마다 문제 하나(`improvement`)로 모아 적고 `fix`로 판단한다.
   - 앞이나 부르는 쪽에서 이미 막고 있지 않은가? 막고 있으면 넘긴다.
5. 다음 결과는 꼭 코드를 읽고 정한다: 정의되지 않은 이름, 빠진 `await`, 무시한 저장·파일·결제의 오류, 항상 참이거나 거짓인 조건, 범위를 벗어난 접근, 잠그지 않은 공유 값, 문자열로 이어 만든 SQL과 셸 명령, 실제 값으로 보이는 키.
6. 고칠 것은 문제를 먼저 기록하고 판단의 `problem_id`에 적는다. 원인이 같은 결과가 여럿이면 문제 하나에 모은다.
7. 규칙과 넘기는 이유가 모두 같은 결과는 판단 하나에 모은다. 읽지 않은 결과를 함께 넣지 않는다.

비밀정보가 실제로 쓰이는 값이면 `vulnerability`로 적되 값은 적지 않는다. 시험용이나 예시의 값이면 넘긴다. 내려받은 패키지의 알려진 취약점 목록은 다루지 않는다.

문서만 있는 프로젝트에서는 비밀정보와 문서 규칙 검사만 본다.

## 기록

`tools`의 `result`는 `ran` 돌았다, `failed` 돌다가 실패했다, `missing` 설치되지 않았다 가운데 하나다.

```json
{"list": "tools", "entry": {"name": "staticcheck", "result": "ran", "evidence": ["C11"], "note": "모든 Go 패키지"}}
```

```json
{"list": "judgements", "entry": {
  "id": "ignored-commit-error", "finding_ids": ["F12"], "verdict": "fix",
  "reason": "주문 저장의 Commit 오류를 버린다. 부르는 쪽은 성공으로 답한다", "problem_id": "static-create-order-commit-ignored"}}
```

```json
{"list": "problems", "entry": {
  "id": "static-create-order-commit-ignored", "result_item": "error", "severity": "high", "occurs": "sometimes",
  "title": "저장에 실패한 주문을 성공으로 답한다", "condition": "DB가 Commit을 거절할 때",
  "impact": "주문했다고 안내받았지만 주문이 없다", "locations": ["internal/order/store.go:74"],
  "fix": "Commit의 오류를 돌려주고 500으로 답한다"}}
```

넘긴 이유는 "문제없음"이 아니라 무엇을 보고 넘겼는지로 쓴다. 예: "길이를 41줄에서 먼저 확인한다".

## 끝내기

도구가 하나 이상 돌았고 받은 결과를 모두 판단했으면 `done`이다. 판단하지 못한 결과가 남으면 `partial`로 끝내고 어떤 규칙이 남았는지 적는다. 돌릴 수 있는 도구가 없으면 `not_done`이다.
