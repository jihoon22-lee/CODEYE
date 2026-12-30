# 부하 테스트

요청이 몰릴 때 값이 틀어지는지, 어디서 느려지거나 실패하는지, 껐다 켜도 저장한 것이 남는지 확인한다.

## 받는 것

구성 요소, 해당 여부, 약속, 실행 방법, 막힌 곳, 흐름, 위험한 곳, 점검 목록, 앱 실행·QA의 결과, 지금까지의 문제.

## 순서

1. 앱을 실행 방법대로 띄운다. 디버그 방식은 쓰지 않는다. 외부 서비스를 부르는 요청은 뺀다.
2. 자료가 늘 때 느려지는 요청을 찾는다. 자료를 10건쯤 넣고 읽기 요청을 모두 한 번씩 보낸다. 1000건쯤으로 늘려 다시 보낸다. API로 넣는 것이 느리면 DB에 직접 넣는다.

   ```sh
   for p in /orders '/orders?q=a'; do curl -s -o /dev/null -w "$p %{time_total}\n" "localhost:8080$p"; done
   ```

3. 함께 바꾸면 틀어지는 값을 찾는다. 저장하는 요청과 위험한 곳에서 둘 이상 고른다. 로그인한 상태로 하나를 보내 성공하는지 본 뒤, 같은 대상에 20개를 한꺼번에 보내 성공한 수를 세고 값을 다시 읽어 견준다. 맞으면 새 대상으로 두 번 더 한다. 하나마다 `concurrent_checks`에 적는다.

   | 대상 | 맞는 결과 |
   |---|---|
   | 늘거나 주는 수 | 성공한 수만큼만 바뀐다 |
   | 한도가 있는 것 | 성공이 남은 수를 넘지 않는다 |
   | 하나뿐이거나 한 번뿐인 것 | 하나만 성공한다 |
   | 읽기만 하는 서버 | 서로 다른 요청의 답이 섞이지 않는다 |

   ```sh
   seq 20 | xargs -P 20 -I{} curl -s -o /dev/null -w '%{http_code}\n' -X POST localhost:8080/orders -d 'item=1' | sort | uniq -c
   ```

4. 부하를 걸 대상을 2개에서 4개 고른다. 2에서 가장 느리거나 크게 느려진 것, 저장하는 것 하나, 시간이나 처리량의 약속이 있는 것이다. 맞는 응답인지 먼저 본다.
5. 동시 요청을 1, 5, 20, 50으로 늘리며 단마다 `measurements`에 하나씩 적는다. 실패가 1%를 넘거나 `p95_ms`가 첫 단의 10배를 넘으면 멈춘다.
6. 단끼리 견주어 까닭이 되는 코드를 찾는다.

   | 보이는 것 | 볼 곳 |
   |---|---|
   | 처리 수가 늘지 않는다 | 잠금, DB 연결 수 |
   | 동시 1에서도 느리거나 자료와 함께 느려진다 | 되풀이 조회, 색인 없는 검색, 한도 없는 목록 |
   | 실패가 생긴다 | 앱 출력의 첫 오류. 429는 정상, 401은 내 잘못이다 |
   | 멈춘 뒤에도 느리다 | 끝나지 않은 일, 쌓인 메모리 |

7. 껐다 켜 본다. 저장한 자료를 적어 두고, 저장하는 요청에 작은 부하를 건 채로 앱을 중지하고 다시 띄운다. 적어 둔 자료와 끄기 전에 성공으로 답한 저장이 남았는지 읽는다. 접수 뒤 처리할 일이 있으면 재시작 전후에 그 일이 끝나는 조건도 대조한다. 문서에서 한 번의 실행 동안만 유지한다고 정한 자료는 복구 대상에서 뺀다. `recovered`는 지켜야 할 상태와 후속 동작을 확인했을 때만 쓴다.
8. 문제를 적는다. 코드 위치를 찾지 못했으면 `checklist_id`를 꼭 적는다.
   - 값이 틀어지거나, 실패하거나, 멈추거나, 저장한 것을 잃는다: `error`
   - 문서가 약속한 시간이나 처리량에 못 미친다: `doc_gap`
   - 자료가 늘면 크게 느려지거나 동시 5에서 이미 처리 수가 늘지 않는다: `improvement`
9. 앱과 서비스를 모두 중지한다.

`measurements`의 수는 부하 도구의 출력만 옮긴다. 필수 값이 없는 단은 적지 않는다. 셸로 잰 시간은 대상을 고르는 데만 쓴다. 부하 도구가 없으면 `hey`, `ab`, `k6`를 찾고, 그것도 없으면 4에서 6을 빼고 `partial`로 끝낸다.

## 기록

`concurrent_checks`의 `result`는 `correct` 맞다, `broken` 틀어졌다. `restart_checks`는 `recovered` 그대로다, `data_lost` 잃었다, `did_not_restart` 다시 뜨지 않았다. 계정이나 자료가 없으면 만들어서 하고, 그래도 할 수 없을 때만 둘 다 `not_tried`와 `note`를 적는다.

```json
{"list": "concurrent_checks", "entry": {
  "id": "uploads-together", "checklist_id": "upload-photo", "result": "broken", "action": "서로 다른 회원 20명이 사진을 한 장씩 함께 올림",
  "expected": "201이 20개, 저마다 자기 사진", "actual": "201이 20개, 6명에게 남의 사진이 보임", "evidence": ["C50"], "problem_ids": ["load-upload-photo-mixed"]}}
```

```json
{"list": "problems", "entry": {
  "id": "load-upload-photo-mixed", "result_item": "error", "severity": "high", "occurs": "sometimes",
  "title": "함께 올린 사진이 서로 바뀐다", "condition": "여럿이 같은 초에 사진을 올릴 때", "impact": "내 앨범에 남의 사진이 들어간다",
  "locations": ["internal/photo/store.go:44"], "evidence": ["C50"], "fix": "임시 파일 이름을 시각 대신 난수로 짓는다", "checklist_id": "upload-photo"}}
```

```json
{"list": "measurements", "entry": {
  "command_id": "C52", "checklist_id": "list-orders", "target": "GET /orders", "concurrency": 20, "requests": 1000, "failures": 0,
  "requests_per_second": 212.4, "p50_ms": 88.1, "p95_ms": 164.9, "note": "주문 1000건"}}
```

```json
{"list": "restart_checks", "entry": {"id": "orders-after-kill", "stored": "주문 12건", "result": "recovered", "evidence": ["C55"], "note": "201로 답한 것이 모두 있다"}}
```

## 끝내기

`concurrent_checks`를 적었고, 대상마다 두 단 이상 쟀고, 껐다 켰으면 `done`이다. 일부만 했으면 `partial`이다. 앱을 띄우지 못했으면 `not_done`이고 막힌 곳의 이유를 옮긴다. 요청을 받는 서버가 없으면 `not_applicable`이다.
