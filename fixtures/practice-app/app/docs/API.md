# JSON API

주소는 모두 `/api`로 시작합니다. 응답은 UTF-8 JSON이고 날짜는 `YYYY-MM-DD`입니다.

## 공통 규칙

- `POST`와 `PATCH`는 `Content-Type: application/json`으로 보냅니다. 다른 형식이면 415를 돌려줍니다. 보낼 내용이 없는 요청에도 이 머리글을 붙입니다.
- `/api/health`와 `/api/login`을 뺀 모든 주소는 로그인해야 쓸 수 있습니다. 로그인하면 쿠키를 받고, 그 쿠키를 다음 요청에 함께 보냅니다. 로그인하지 않으면 401입니다.
- 실패하면 `{"error": "까닭"}`을 돌려줍니다.

| 코드 | 뜻 |
|---|---|
| 400 | 값이 잘못됨 |
| 401 | 로그인하지 않았거나 아이디·비밀번호가 맞지 않음 |
| 403 | 관리자만 할 수 있는 일 |
| 404 | 없거나 볼 수 없는 자료 |
| 409 | 남은 수량이나 예약 상태 때문에 할 수 없음 |
| 415 | JSON이 아닌 요청 |

## 주소

| 요청 | 하는 일 |
|---|---|
| `GET /api/health` | 서버와 DB가 동작하면 `{"status": "ok"}` |
| `POST /api/login` | `username`, `password`로 로그인 |
| `GET /api/items` | 장비 목록. `q`, `category`, `sort`, `page` |
| `GET /api/items/{id}/availability` | `from`부터 `to`까지 날짜별 남은 수량. 최대 62일 |
| `POST /api/items/{id}/waitlist` | 빈자리 알림 신청. `start_date`, `end_date` |
| `GET /api/bookings` | 예약 목록. 회원은 자기 예약, 관리자는 전체. `status`로 고름. 최근 시작일부터 100건 |
| `POST /api/bookings` | 예약. `item_id`, `start_date`, `end_date`, `quantity`(기본 1), `purpose`(200자 이하) |
| `GET /api/bookings/{id}` | 예약 하나. 예약한 사람과 관리자 |
| `PATCH /api/bookings/{id}` | 기간 변경. `start_date`, `end_date`. 예약한 사람과 관리자, 대여 전만 |
| `POST /api/bookings/{id}/cancel` | 취소. 예약한 사람과 관리자, 대여 전만 |
| `POST /api/bookings/{id}/checkout` | 대여 처리. 관리자, 예약 기간에만 |
| `POST /api/bookings/{id}/return` | 반납 처리. 관리자, 대여 중만 |

`GET /api/items`의 `sort`는 `code`, `name`, `category`, `quantity` 가운데 하나이고 한 쪽에 50건씩 돌려줍니다.

예약의 `status`는 `reserved`(예약), `out`(대여 중), `returned`(반납), `cancelled`(취소)입니다.

## 예시

```bash
curl -c cookies.txt -H 'Content-Type: application/json' \
  -d '{"username": "member1", "password": "member1-demo"}' \
  http://127.0.0.1:8570/api/login

curl -b cookies.txt -G --data-urlencode 'category=촬영' -d sort=name \
  http://127.0.0.1:8570/api/items

curl -b cookies.txt -H 'Content-Type: application/json' \
  -d '{"item_id": 6, "start_date": "2030-05-02", "end_date": "2030-05-03", "quantity": 2}' \
  http://127.0.0.1:8570/api/bookings
```

예약에 성공하면 201과 함께 예약을 돌려줍니다.

```json
{
  "id": 8,
  "item": {"id": 6, "code": "CA-006", "name": "삼각대"},
  "user": {"id": 2, "name": "회원 가", "contact": "내선 201"},
  "start_date": "2030-05-02",
  "end_date": "2030-05-03",
  "quantity": 2,
  "purpose": "",
  "status": "reserved",
  "created_at": "2030-04-20 09:30:00"
}
```

위 예약 뒤에 `/api/items/6/availability?from=2030-05-03&to=2030-05-04`를 부르면 이렇게 돌려줍니다. `min_free`는 기간 내내 빌릴 수 있는 수량입니다.

```json
{
  "item_id": 6,
  "min_free": 3,
  "days": [
    {"date": "2030-05-03", "free": 3},
    {"date": "2030-05-04", "free": 5}
  ]
}
```
