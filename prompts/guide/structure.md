# 구조 분석

코드의 짜임과 데이터의 흐름을 적고, 여러 파일을 견주어 서로 어긋난 곳을 찾는다. 파일 하나만 읽으면 맞아 보이는 잘못은 이 단계에서 드러난다.

## 받는 것

언어, 구성 요소, 시작점. 중복 검사, 복잡도, 수정 횟수 같은 도구 결과가 함께 올 수 있다.

## 순서

1. 시작점에서 불러 쓰는 코드를 따라가며 모듈로 묶는다. 폴더가 아니라 맡은 일로 나눈다. 보통 5개에서 20개다.
2. 데이터 흐름을 3개에서 7개 적는다. 입력, 검사, 처리, 저장, 응답의 줄을 차례로 연다. 로그인과 권한 확인, 저장하고 다시 읽기, 뒤에서 도는 작업은 있으면 꼭 넣는다.
3. 여러 곳을 견준다. 중복 검사 결과가 있으면 그 위치부터 본다. 아래 줄마다 대상을 고르고, 검색으로 나오는 곳을 모두 열고, 값과 조건을 나란히 놓는다.

   | 견줄 것 | 검색할 말 | 어긋난 모습 |
   |---|---|---|
   | 같은 규칙: 계산, 한도, 입력 검사, 권한 | 숫자, 필드, 오류 글 | 경계, 반올림, 조건이 다르다 |
   | 같은 자료를 쓰고 읽는 곳: 표, 파일, 캐시 | 표, 열, 키 | 한 곳만 검사한다. 함께 바꿀 것을 빠뜨린다 |
   | 주고받는 모양: 화면과 서버, 코드와 표 정의 | 필드, 상태값, 설정 | 이름, 단위, 종류가 다르다 |
   | 짝이 되는 일: 만들기와 지우기, 줄이기와 되돌리기 | 함수 이름 | 한쪽이 한 일을 다른 쪽이 되돌리지 않는다 |

   규칙은 5개 이상, 저장하는 자료는 모두 견준다. 하나마다 `comparisons`에 적는다.
   - `conflict`: 어긋났고 일부러 다르게 했다는 글도 없다. 문제를 먼저 적는다. 틀린 결과가 나오면 `error`, 권한 확인이 빠졌으면 `vulnerability`다.
   - `consistent`: 서로 맞는다. 그래도 같은 규칙이 여러 곳에 복사되어 있으면 `improvement`를 적는다.
4. 고치기 어렵게 하는 것을 찾는다: 여러 일을 하고 분기가 깊은 함수, 부르는 곳이 없는 코드, 서로를 부르는 모듈, 겹침을 막는 제약이나 찾는 열의 색인이 없는 표. 언제 무엇을 잃는지 말할 수 있으면 `improvement`로 적는다.
5. 여기서 정하지 못한 것은 위험한 곳으로 5개에서 15개 적는다. 뒤 단계가 이어받는다. "무엇이 어긋나면 어떤 일이 생기는지"로 쓴다.
   - `input_boundary`: 외부 입력을 바로 쓴다
   - `shared_state`: 전역 변수나 캐시를 동시에 쓴다
   - `data_storage`: 읽고 판단한 뒤 따로 쓴다. 도중에 멈추면 반만 남는다
   - `complexity`, `duplication`: 3과 4에서 의심만 남았다
   - `frequent_change`: 자주 고친 파일. `git log --since=1.year --name-only --pretty=format: | sort | uniq -c | sort -rn | head`
   - `other`: 돈, 시간, 권한 계산

문서만 있는 프로젝트에서는 문서 묶음을 모듈로, 읽는 순서를 흐름으로 적고, 같은 사실을 적은 문서끼리 견준다.

## 기록

```json
{"list": "modules", "entry": {"id": "order-store", "location": "order/store.go:22", "role": "주문을 저장하고 읽는다. db 모듈에 기댄다"}}
```

```json
{"list": "flows", "entry": {"id": "create-order", "description": "주문을 받아 로그인을 확인하고, 재고를 줄이고, 저장한다", "locations": ["http/routes.go:31", "order/store.go:61"]}}
```

```json
{"list": "problems", "entry": {
  "id": "structure-date-language-differ", "result_item": "error", "severity": "low", "occurs": "usual",
  "title": "화면과 메일의 날짜가 다른 언어로 나온다", "condition": "한국어 회원이 알림 메일을 받을 때",
  "impact": "메일의 날짜를 읽기 어렵다", "locations": ["web/format.go:12", "mail/format.go:27"], "fix": "메일도 회원의 언어로 적는다"}}
```

```json
{"list": "comparisons", "entry": {
  "id": "date-text", "subject": "날짜를 글로 바꾸는 방식", "result": "conflict", "locations": ["web/format.go:12", "mail/format.go:27"],
  "problem_ids": ["structure-date-language-differ"], "note": "화면은 회원의 언어로, 메일은 늘 영어로 적는다"}}
```

```json
{"list": "risks", "entry": {"id": "message-templates", "kind": "frequent_change", "reason": "알림 문구가 코드 안에 있어 문구를 바꿀 때마다 열두 곳을 고친다", "locations": ["notify/messages.go:20-180"]}}
```

## 끝내기

모든 구성 요소의 모듈과 주요 흐름을 적고, 3에서 해당하는 줄을 모두 견주어 적었으면 `done`이다. 읽지 못한 구성 요소가 있으면 `partial`로 끝내고 이름을 적는다.
