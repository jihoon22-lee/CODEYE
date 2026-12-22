# 공용 장비 예약

카메라, 노트북, 공구처럼 여럿이 함께 쓰는 장비를 날짜별로 예약하고 대여·반납을 기록하는 웹 서비스입니다. Flask와 SQLite로 만들었고 서버 한 대에서 돕니다.

## 설치와 실행

Python 3.12 이상이 필요합니다.

```bash
python3 -m venv .venv
. .venv/bin/activate
pip install -r requirements.txt
cp .env.example .env
python -m equipbook init-db
python -m equipbook seed-demo
python -m equipbook serve
```

브라우저에서 <http://127.0.0.1:8570>을 엽니다. 멈출 때는 터미널에서 Ctrl+C를 누릅니다.

`seed-demo`는 둘러보기용 계정과 장비, 예약을 넣습니다. 사용자가 이미 있는 DB에는 넣지 않고 그렇다고 알립니다. 실제로 쓸 때는 이 단계를 건너뛰고 아래 `create-user`로 계정을 만드세요.

| 아이디 | 비밀번호 | 역할 |
|---|---|---|
| `manager` | `manager-demo` | 관리자 |
| `member1` | `member1-demo` | 회원 |
| `member2` | `member2-demo` | 회원 |

## 할 수 있는 일

### 회원

- 장비를 이름·코드로 찾고 분류로 좁혀 봅니다. 목록은 한 쪽에 10건씩 나옵니다.
- 장비 화면에서 날짜별 남은 수량을 보고 예약합니다. 시작일과 종료일도 사용하는 날로 셉니다.
- 한 번에 최대 14일까지 예약합니다. 남은 수량보다 많이 예약할 수 없고, 예약하지 못하면 까닭을 화면에 보여 줍니다.
- 대여 전 예약은 기간을 바꾸거나 취소할 수 있습니다. 대여를 시작한 예약은 취소할 수 없고 반납으로 끝냅니다.
- 자리가 없는 기간에는 빈자리 알림을 신청합니다. 겹치는 예약이 취소되어 자리가 나면 그 장비를 기다리던 사람 모두에게 알리고 신청을 지웁니다. 신청한 기간이 지나도 지워집니다.
- 다른 회원의 예약 내용과 연락처는 볼 수 없습니다.

### 관리자

- 예약 기간에 대여 처리를 하고, 돌아온 장비를 반납 처리합니다. 예약·기간 변경·취소·대여·반납은 모두 예약 화면의 이력에 남습니다.
- 찾아가지 않고 기간이 지난 예약은 "예약" 상태로 남습니다. 취소해서 정리합니다.
- 예약 관리 화면에서 상태와 기간으로 예약을 찾습니다. "CSV 내려받기"는 화면에서 고른 상태와 기간에 맞는 예약만 담습니다.
- 장비를 CSV로 한꺼번에 등록하고 고칩니다.
- 장비마다 설명서(PDF, TXT, 5MB 이하)를 하나씩 올립니다. 새로 올리면 앞의 파일을 바꿉니다.
- 사용 현황 화면에서 고른 달에 장비마다 예약이 몇 건 있었고 며칠을 썼는지 봅니다. 두 달에 걸친 예약은 그 달에 든 날만 셉니다.

## 장비 CSV

첫 줄은 열 이름입니다. `code`, `name`, `category`, `quantity`는 꼭 있어야 하고 `location`, `note`는 없어도 되고, 없으면 빈칸으로 저장합니다.

```csv
code,name,category,location,quantity,note
CA-101,미러리스 카메라,촬영,1층 장비실,2,배터리 2개 포함
```

- `code`는 영문 2~4자, 붙임표, 숫자 3~4자입니다. 이미 있는 코드면 그 장비를 새 내용으로 고칩니다.
- `category`는 촬영, 노트북, 음향, 공구, 기타 가운데 하나입니다. `quantity`는 1~1000입니다.
- 파일은 UTF-8로 저장합니다.
- 한 줄이라도 잘못되면 몇 번째 줄인지 알려 주고 파일 전체를 반영하지 않습니다.
- "장비 CSV 내려받기"로 받은 파일은 엑셀에서 바로 열립니다. 고친 뒤 그대로 다시 올릴 수 있습니다. 엑셀이 수식으로 읽는 글자로 시작하는 칸에는 작은따옴표를 붙여 내보내고, 다시 올릴 때 뗍니다.
- 수량을 줄여도 이미 잡힌 예약은 그대로 둡니다.

## 명령

| 명령 | 하는 일 |
|---|---|
| `python -m equipbook init-db` | DB를 만듭니다. 이미 있으면 데이터를 그대로 둡니다. |
| `python -m equipbook create-user 아이디 --name 이름 [--contact 연락처] [--role manager]` | 사용자를 만듭니다. 비밀번호는 실행한 뒤 입력하며 8자 이상입니다. |
| `python -m equipbook import-items 파일.csv` | 장비 CSV를 가져옵니다. |
| `python -m equipbook run-jobs` | 정기 작업을 지금 한 번 돌립니다. |
| `python -m equipbook serve` | 웹 서버와 정기 작업을 시작합니다. |

## 설정

환경변수나 실행하는 폴더의 `.env`로 바꿉니다. 둘 다 있으면 환경변수를 씁니다.

| 이름 | 기본값 | 뜻 |
|---|---|---|
| `DATA_DIR` | `data` | DB(`equipbook.db`), 설명서, 서명 키를 두는 폴더 |
| `HOST`, `PORT` | `127.0.0.1`, `8570` | 서버 주소 |
| `THREADS` | `8` | 요청을 처리하는 스레드 수 |
| `SECRET_KEY` | 비어 있음 | 로그인 쿠키 서명 키. 비워 두면 처음 시작할 때 만들어 `DATA_DIR/secret_key`에 두고 계속 씁니다. |
| `COOKIE_SECURE` | `0` | HTTPS 프록시 뒤에서 쓸 때 `1` |
| `SESSION_MINUTES` | `30` | 마지막으로 쓴 뒤 로그인이 풀리기까지의 시간(분) |
| `MAX_BOOKING_DAYS` | `14` | 한 번에 예약할 수 있는 최대 일수 |
| `JOB_INTERVAL_SECONDS` | `300` | 정기 작업 간격(초) |

날짜는 모두 서버의 현지 시각을 기준으로 합니다.

## 운영

- **정기 작업**: `serve`가 떠 있는 동안 정해진 간격으로 돕니다. 반납 기한이 지난 예약이 있으면 대여자에게 하루에 한 번 알림을 보냅니다.
- **백업**: 정기 작업이 하루에 한 번 DB를 `DATA_DIR/backups`에 복사하고 최근 7개를 남깁니다. 되돌릴 때는 서버를 멈추고 복사본을 `equipbook.db` 자리에 놓습니다.
- **로그인 보호**: 비밀번호를 5번 이어서 틀리면 그 계정을 5분 동안 잠급니다.
- **기한 지난 장비**: 반납할 때까지는 오늘도 나가 있는 것으로 셉니다.

## 개발

```bash
pip install -r requirements-dev.txt
python -m pytest
```

| 자리 | 내용 |
|---|---|
| `equipbook/web.py`, `api.py`, `cli.py` | 화면, JSON API, 명령 |
| `equipbook/bookings.py`, `availability.py`, `waitlist.py` | 예약 규칙, 남은 수량, 빈자리 알림 |
| `equipbook/items.py`, `csvio.py`, `manuals.py`, `reports.py` | 장비, CSV, 설명서, 사용 현황 |
| `equipbook/jobs.py` | 정기 작업 |
| `docs/API.md` | JSON API 설명 |
