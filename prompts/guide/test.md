# 테스트

있던 테스트를 돌리고, 점검 목록에서 테스트가 없는 항목에 테스트를 써서 실제로 되는지 확인한다.

## 받는 것

언어, 구성 요소, 해당 여부, 약속, 실행 방법, 막힌 곳, 점검 목록, 지금까지의 문제.

## 순서

1. 실행 방법의 `test` 명령으로 있던 테스트를 모두 돌린다. 수는 도구가 출력한 것을 옮긴다. 출력에 수가 없으면 뺀다. 있던 테스트가 없으면 3으로 간다.

   | 언어 | 전체 | 하나만 |
   |---|---|---|
   | Java | `./mvnw test`, `./gradlew test` | `-Dtest=이름`, `--tests 이름` |
   | Go | `go test -count=1 ./...` | `-run 이름` |
   | C/C++ | `ctest --test-dir build --output-on-failure` | `-R 이름` |
   | Python | `pytest -q` | `pytest 파일::이름` |
   | JS/TS | `npm test`. 파일이 바뀌기를 기다리는 방식이면 한 번만 도는 옵션을 준다 | 파일 이름을 준다 |
   | Rust | `cargo test` | `cargo test 이름` |

2. 실패한 테스트는 하나씩 따로 다시 돌리고 까닭을 나눈다.
   - 없는 서비스, 네트워크, 시간대 때문이다: 문제가 아니다. `note`에 적는다.
   - 제품이 약속과 다르게 움직인다: 문제(`error`)로 적는다.
   - 테스트가 예전 동작을 기대하거나, 따로 돌리면 통과한다: 문제(`improvement`)로 적는다.
3. 항목마다 있던 테스트를 찾는다. API 경로, 명령, 함수 이름으로 검색하고, 테스트가 결과를 실제로 견주는지 읽는다. 있으면 `origin`은 `existing`이고 `evidence`는 그 테스트를 돌린 번호다. `how_to_check`의 일부만 확인하면 빈 부분을 4에서 채운다. 두 가지가 다 있는 항목은 실패한 쪽을 적고, 둘 다 통과했으면 있던 쪽을 적는다.
4. 테스트가 없는 항목에 목록 순서대로 새 테스트를 쓴다.
   - 프로젝트가 쓰는 테스트 도구와 폴더를 따르고, 이름에 `guide`를 넣은 새 파일에 쓴다. 예: `tests/test_guide_orders.py`
   - 사용자가 부르는 곳을 부른다. HTTP 요청, 명령, 공개 함수다. 내부 함수가 몇 번 불렸는지는 확인하지 않는다.
   - 기대값은 약속과 `how_to_check`에서 가져온다. 제품 코드를 돌려 나온 값이나 제품과 같은 계산식을 기대값으로 쓰지 않는다.
   - DB와 파일은 임시로 만든 진짜를 쓴다. 가짜로 바꾸는 것은 외부 서비스뿐이다.
   - 항목마다 제대로 된 입력 하나와 경계나 잘못된 입력 하나를 확인한다.

   ```python
   def test_sixth_book_is_refused(client):
       for book in range(1, 6):
           assert client.post("/loans", json={"book": book}).status_code == 201
       # README.md:21 "최대 다섯 권"
       assert client.post("/loans", json={"book": 6}).status_code == 409
   ```

5. 새 테스트가 실패하면 테스트와 제품 가운데 어느 쪽이 틀렸는지 정한다.
   - 견주는 줄이 아니라 준비하는 줄에서 실패했다: 테스트를 고친다.
   - 같은 입력을 테스트 없이 요청이나 명령으로 넣어 본다. 결과가 테스트와 다르면 테스트를 고친다.
   - 기대값의 근거를 다시 읽는다. 약속이나 분명한 뜻을 댈 수 없으면 그 기대를 버린다.
   - 셋을 지나고도 실패하면 제품이 틀렸다. 테스트를 그대로 두고 `fail`과 문제를 적는다.
6. 중요한 항목의 새 테스트가 통과하면 기대값을 일부러 틀리게 바꿔 실패하는지 한 번 보고 되돌린다. 그래도 통과하면 아무것도 확인하지 않는 테스트이므로 다시 쓴다.
7. 화면이나 외부 서비스처럼 테스트로 확인하기 어려운 항목은 `no_test`와 이유를 적는다. 있던 테스트가 하나도 확인하지 않는 중요한 기능은 모아서 `improvement` 하나로 적는다.

## 기록

`suites`의 `result`는 `pass`, `fail`, 시작도 못 했으면 `could_not_run`이다. 건너뛴 수는 `skipped`에 적는다. `checks`의 `result`는 `pass`, `fail`, `no_test`이고 `origin`은 `existing`이나 `new`다.

```json
{"list": "suites", "entry": {"command_id": "C21", "name": "go test 전체", "result": "fail", "passed": 58, "failed": 1, "note": "TestRefund가 환불 금액에서 실패했다"}}
```

```json
{"list": "checks", "entry": {
  "checklist_id": "create-order", "result": "fail", "origin": "new", "test_path": "internal/http/guide_order_test.go",
  "evidence": ["C24"], "problem_ids": ["test-create-order-zero-quantity"], "note": "수량 2는 201, 수량 0은 400을 기대했다. 0에도 201이 왔다"}}
```

```json
{"list": "problems", "entry": {
  "id": "test-create-order-zero-quantity", "result_item": "error", "severity": "medium",
  "title": "수량이 0인 주문이 저장된다", "condition": "수량 0으로 주문할 때", "impact": "빈 주문이 목록과 매출에 섞인다",
  "locations": ["internal/order/service.go:41"], "evidence": ["C24"], "fix": "수량이 1보다 작으면 400으로 답한다", "checklist_id": "create-order"}}
```

## 끝내기

점검 항목마다 `checks`가 하나씩 있으면 `done`이다. 시간이 모자라 남은 항목이 있으면 `partial`이다. 테스트를 하나도 돌리지 못했으면 `not_done`이고 막힌 곳의 이유를 옮긴다. 실행할 코드가 없으면 `not_applicable`이다.
