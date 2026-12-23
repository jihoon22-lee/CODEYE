# 테스트

있던 테스트가 믿을 만한지 보고, 점검 항목마다 새 테스트로 값을 넣어 본다. 읽어서는 맞아 보여도 돌리면 드러난다.

## 받는 것

이번에 볼 점검 항목 묶음, 언어, 구성 요소, 해당 여부, 약속, 실행 방법, 막힌 곳, 지금까지의 문제. 앞 묶음의 `suites`, `checks`, `problems`가 함께 올 수 있다. 지난 분석이 해 보지 못한 항목과 그 이유도 올 수 있다. 그대로 건너뛰지 말고 그 이유를 없애고 해 본다.

## 순서

1과 2는 분석 전체에서 한 번만 한다. 받은 `suites`에 전체를 돌린 기록이 있으면 1을, 조건을 바꿔 돌린 기록이 있으면 2를 건너뛴다. 테스트에 필요한 서비스는 대화마다 다시 띄운다.

1. 있던 테스트를 모두 돌리고 바로 `suites`에 적는다. 있던 테스트가 없으면 3으로 간다.

   | 언어 | 전체 | 하나만 | 조건을 바꿔 |
   |---|---|---|---|
   | Java | `./mvnw test`, `./gradlew test` | `-Dtest=이름`, `--tests 이름` | `-Dsurefire.runOrder=random` |
   | Go | `go test -count=1 ./...` | `-run 이름` | `-race -shuffle=on -count=2` |
   | C/C++ | `ctest --test-dir build` | `-R 이름` | `--schedule-random`, `-fsanitize=address,undefined`로 따로 빌드 |
   | Python | `pytest -q` | `pytest 파일::이름` | 파일을 거꾸로 나열 |
   | JS/TS | `npm test` | 파일 이름 | `--randomize`(jest), `--sequence.shuffle`(vitest) |
   | Rust | `cargo test` | `cargo test 이름` | `-- --test-threads=1` |

2. 숨은 실패를 찾는다. 돌릴 때마다 `suites`에 하나씩 적는다.
   - 조건을 바꿔 다시 돌린다. 표의 마지막 칸으로 한 번, 먼 시간대(`TZ=Pacific/Kiritimati`)로 한 번 한다.
   - 건너뛴 테스트는 이유를 읽고, 건너뛰기를 뺀 사본을 새 파일로 돌린다.
   - 실패는 하나씩 따로 돌려 까닭을 나눈다. 약속과 다르게 움직이거나 순서, 시간대, 동시 실행에 따라 결과가 달라지는 제품은 `error`다. 낡은 기대값과 서로 기대는 테스트는 `improvement`다. 없는 서비스나 네트워크 때문이면 `note`에만 적는다.
3. 항목마다 있던 테스트를 검색해 견주는 줄을 읽는다. 이름에 `guide`가 든 파일은 앞 묶음이 쓴 것이다. 견주는 줄이 없거나, 성공 코드만 보거나, 확인할 코드를 가짜로 바꾼 테스트는 없는 것으로 세고 파일마다 하나씩 `improvement`로 적는다. 기대값이 약속과 다르면 약속대로 새 테스트를 쓴다.
4. 항목마다 새 테스트를 쓴다. 제대로 된 입력 하나와 아래에서 맞는 경우 둘 이상을 넣는다. 있던 테스트가 이미 확인하는 경우는 그 테스트만 따로 돌리고, 빠진 경우만 쓴다.

   | 경우 | 넣어 볼 것 |
   |---|---|
   | 경계 | 한도-1, 한도, 한도+1, 0, 음수 |
   | 계산 | 여러 개의 합, 나누어떨어지지 않는 수 |
   | 다시 읽기 | 바꾼 뒤 상세, 목록, 합계가 모두 맞는지 |
   | 거듭함과 순서 | 같은 일 두 번, 취소한 뒤 다시 |
   | 날짜 | 월말, 자정 앞뒤 |
   | 글자 | 한글, 이모지, 따옴표, 앞뒤 공백 |

   - 이름에 `guide`를 넣은 새 파일에 프로젝트의 테스트 도구로 쓴다. 예: `tests/test_guide_orders.py`
   - HTTP 요청, 명령, 공개 함수를 부른다. DB와 파일은 임시로 만든 진짜를 쓰고 외부 서비스만 가짜로 바꾼다.
   - 기대값은 돌리기 전에 약속과 `how_to_check`에서 정한다. 계산은 손으로 한다. 제품이 낸 값을 기대값으로 쓰지 않는다.

   ```python
   def test_loan_limit(client):
       codes = [client.post("/loans", json={"book": b}).status_code for b in range(1, 7)]
       assert codes == [201] * 5 + [409]  # README.md:21 "최대 다섯 권"
   ```

5. 새 테스트가 실패하면 어느 쪽이 틀렸는지 정한다. 준비하는 줄에서 실패했거나, 같은 입력을 직접 넣은 결과가 테스트와 다르거나, 기대값의 근거를 댈 수 없으면 테스트를 고친다. 아니면 제품이 틀렸다. 테스트를 두고 `fail`과 문제를 적는다.
6. 모두 통과하면 기대값 하나를 틀리게 바꿔 실패하는지 보고 되돌린다.
7. 테스트로 확인하기 어려운 항목은 `no_test`와 이유를 적는다. 돈, 데이터, 권한을 다루는데 있던 테스트가 없는 항목은 모아서 `improvement` 하나로 적고 `id`에 그 첫 항목의 이름을 넣는다.

## 기록

`suites`의 `result`는 `pass`, `fail`, 시작도 못 했으면 `could_not_run`이다. 건너뛴 수는 `skipped`에 적는다. `checks`의 `origin`은 `existing`이나 `new`다. 둘 다 있으면 실패한 쪽을, 둘 다 통과했으면 `existing`을 적는다. `evidence`에는 이 항목의 테스트를 따로 돌린 번호를 적는다. `suites`의 번호만으로는 안 된다. `note`에는 넣은 값과 나온 것을 적는다.

```json
{"list": "suites", "entry": {"command_id": "C21", "name": "go test 전체", "result": "fail", "passed": 58, "failed": 1, "note": "TestRefund가 환불 금액에서 실패했다"}}
```

```json
{"list": "checks", "entry": {
  "checklist_id": "create-order", "result": "fail", "origin": "new", "test_path": "internal/http/guide_order_test.go",
  "evidence": ["C24"], "problem_ids": ["test-create-order-zero-quantity"], "note": "수량 2는 201, 재고와 같은 수량은 201, 수량 0은 400을 기대했다. 0에도 201이 왔다"}}
```

```json
{"list": "problems", "entry": {
  "id": "test-create-order-zero-quantity", "result_item": "error", "severity": "medium", "occurs": "rare",
  "title": "수량이 0인 주문이 저장된다", "condition": "수량 0으로 주문할 때", "impact": "빈 주문이 목록과 매출에 섞인다",
  "locations": ["internal/order/service.go:41"], "evidence": ["C24"], "fix": "수량이 1보다 작으면 400으로 답한다", "checklist_id": "create-order"}}
```

## 끝내기

받은 항목마다 `checks`가 하나씩 있고, 있던 테스트가 있으면 1과 2의 기록도 있으면 `done`이다. 실패한 테스트나 찾은 문제가 있어도 `done`이다. 남은 항목이나 `could_not_run`으로 남은 테스트가 있으면 `partial`이다. 돌리지 못한 테스트를 나중에 돌리면 같은 `name`으로 적는다. 테스트를 하나도 돌리지 못했으면 `not_done`이고 막힌 곳의 이유를 옮긴다. 실행할 코드가 없으면 `not_applicable`이다.
