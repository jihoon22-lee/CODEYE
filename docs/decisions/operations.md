# 운영의 결정

한 머신에서 서비스를 띄우는 법, 노드를 여럿 쓰는 법, 인터넷이 없는 곳에 설치하는 법을 어떻게, 왜 정했는지 적는다. 번호로 찾으려면 [번호 찾아보기](../DECISIONS.md#번호-찾아보기)를 쓴다.

**차례**: [한 머신의 서비스 운영](#한-머신의-서비스-운영) · [여러 노드와 운영 수용](#여러-노드와-운영-수용) · [폐쇄망 배포](#폐쇄망-배포)

## 한 머신의 서비스 운영

**A32 — 개인 패키징과 운영.** (기록 2026-11-19) REQ-018/021/022, NFR-003/006/007과 TC-124~127, TC-32에 대해 다음을 확정한다.

1. **프로세스 관리.** `codeye start`가 controller와 로컬 에이전트를 setsid로 띄우고 pid와 프로세스 시작 시각을 0600 기록에 남긴다.
   - 신호는 pidfd를 연 뒤 시작 시각이 같을 때만 보낸다. pid가 재사용된 다른 프로세스에 신호가 가지 않게 하기 위해서다.
   - pidfd가 없는 커널에서는 신호를 보내지 않고 `recovery_required`로 남긴다. 강제 종료는 하지 않는다.
   - systemd·Windows Service 등록은 OS마다 달라 하지 않았다. A50이 Linux에서 이를 바꿨다. Windows는 빌드되며 명시적 미지원 오류를 낸다.
2. **데이터베이스.** 운영자가 준비한 PostgreSQL(`CODEYE_DATABASE_URL`)만 쓴다. A38이 관리형 모드를 구현해 기본으로 바꿨고, external 모드는 이 규칙 그대로다.
   - 관리형 모드를 넣으면 initdb·포트·버전 업그레이드·데이터 디렉터리 백업 책임이 CODEYE로 넘어온다. 그래서 설정에 이름만 두고 거부했다.
   - start는 migration을 하지 않는다. schema 변경은 운영자가 백업한 뒤 `codeye migrate`로만 한다.
3. **정지.** drain(SIGUSR1) → 시간 초과 때 취소(SIGTERM) → 에이전트 journal로 정리 판정 → controller 정지 순서다.
   - 에이전트가 끝나지 않으면 controller를 남긴다. 그래야 정리 보고를 계속 받을 수 있다.
   - 취소된 run은 에이전트 종료의 기존 의미대로 `failed`(`agent_shutdown`)다. 자동으로 다시 대기열에 넣지 않는다. 그 판단은 재시도가 이전 attempt 결과를 덮지 않는 규칙(REQ-035)과 함께 정해야 한다.
4. **저장 상한.** 적용은 claim 트랜잭션 한 지점이다.
   - 노드 영역은 controller가 노드 파일시스템을 볼 수 없어서 에이전트가 재고 heartbeat로 보고한다.
   - artifacts는 controller 저장소의 원천인 DB에서 sha256마다 한 번 센 크기 합으로 정한다.
   - 자동 삭제는 하지 않는다. 참조·pin·보존 규칙 없이 지우면 근거를 잃기 때문이다. 정리 정책은 A49가 정했다.
5. **백업 일관성.** export한 DB snapshot 하나에서 dump와 확정 산출물 목록을 함께 얻는다.
   - 큰 표의 실제 행 수는 일반 요청보다 오래 걸릴 수 있다. PostgreSQL 17.12에서 이벤트가 3,465만 건인 백업을 복원하자 데이터를 적재한 뒤 `events`의 행 수를 셀 때 일반 SQL 제한 15초를 넘겼다. 산출물과 행 수를 읽는 두 경로에 같은 집계 함수를 쓰고 읽기 전용 트랜잭션에서만 `SET LOCAL`로 문장 제한을 5분으로 정한다. 추정치로 대신하거나 일부 표를 생략하지 않는다. 실패하거나 취소되면 일부만 읽은 결과를 쓰지 않는다.
   - WSL2에서 다른 작업과 디스크를 공유하며 같은 백업을 빈 DB에 다시 복원했다. 이벤트 표와 기존 인덱스가 10.5 GiB였다. 백업은 112.6초, 복원은 1,291.7초였다. 17개 표의 행 수와 이벤트 순번·버전·본문 길이의 합이 원본과 일치했다. 데이터 적재만으로 [산출물 파일 10 GiB 시험](../TESTING.md#성능-측정)의 복원 목표인 10분을 넘겼다. DB 행이 많은 설치는 실제 백업 사본으로 시간을 재고 점검 시간을 정한다.
   - 산출물은 내용 주소이고 확정 뒤 바뀌지 않는다. 그래서 복사 시점이 달라도 hash로 같은 바이트임을 확인할 수 있다. 진단과 복원은 같은 방식으로 manifest 한 개를 읽는다. 복원은 hash를 확인한 산출물 목록의 바이트를 그대로 해석한다. 파일을 순서대로 확인해 작업마다 읽기 버퍼 하나를 재사용하고 읽기 사이에 취소를 확인한다.
   - DB 잠금이나 정지 강제는 개인 사용 중 백업을 막아 채택하지 않았다. 다만 정지 뒤 백업을 권장한다.
6. **복원.** 빈 DB, 빈 산출물 디렉터리, 새 `state_dir`에만 복원한다.
   - 병합이나 덮어쓰기는 ID 충돌과 근거 혼합 위험이 있어 하지 않는다.
   - 복원 중에는 다른 쪽에서 새 저장소를 쓰지 않고 DB 행도 아직 없으므로 파일마다 내용을 동기화한 뒤 디렉터리는 묶어 동기화한다. 한 곳이라도 실패하면 DB 복원을 시작하지 않는다. 운영 중인 산출물 업로드는 매번 디렉터리 동기화까지 마치고 키를 반환한다.
   - 복원 직후 노드·세션·쓰지 않은 토큰을 무효로 하고 `leased` attempt를 `recovery_required`로 둔다. 예약은 유지한다.
   - 철회된 노드의 `recovery_required` attempt를 운영자가 정리하는 길은 A48이 정했다.
7. **진단.** doctor는 선택 필드 `operations`만 더한다. `schema_version`은 0.1 그대로이고 `--config` 없는 출력은 바뀌지 않는다.

[운영](../OPERATIONS.md) · [사용 안내서](../GUIDE.md)

**A38 — `codeye up`과 관리형 PostgreSQL 기본.** (기록 2026-11-19) REQ-001/004/015, NFR-003/006과 TC-170~175에 대해 다음을 확정한다.

- 정한 것:
  - `codeye up` 한 명령이 설정·PostgreSQL·schema·controller·에이전트·프로젝트 등록과 분석 요청·로그인된 브라우저까지 한다.
  - `database.mode`의 기본은 CODEYE가 상태 디렉터리에 만드는 전용 PostgreSQL(`managed`)이다.
  - A32의 2와 A14·A15의 일부를 바꾼다. "개인 모드" 한정은 A53이 풀었다.
- 근거:
  - 첫 보고서까지 사람이 하는 단계가 많았다. PostgreSQL 준비·URL export·설정 작성·migrate·start·링크 파일 열기·root와 경로 입력이다. `start`·`stop`·`status`는 같은 핵심을 쓰고, 이미 실행 중인 프로세스는 그대로 쓴다.
  - 에이전트 argv가 설정과 달라지면 drain으로 실행 중인 작업을 끝내게 한 뒤 다시 띄운다. drain 시간 안에 끝나지 않으면 취소하지 않고 다시 하라고 알린다. 실행 중인 분석을 버리지 않기 위해서다.
  - 관리형 PostgreSQL은 설치된 프로그램(주 버전 14 이상)을 쓰고 내려받거나 시스템 서비스를 바꾸지 않는다. 배포팩에 서버 프로그램을 함께 싣는 부분은 [A130](#한-머신의-서비스-운영)이 바꿨다.
  - 명시한 프로그램 디렉터리가 조건을 채우지 않으면 다른 곳으로 넘어가지 않고 오류다. 사용자가 고른 경로를 조용히 바꾸지 않기 위해서다.
  - 데이터 디렉터리와 주 버전이 다른 프로그램은 거부한다. 올리는 길은 백업·복원이다.
  - 생성 비밀번호는 `<state_dir>/postgres/password`(0600)에 둔다. 그 cluster의 데이터 파일이 같은 디렉터리에 있어, 파일을 읽을 수 있는 사람은 비밀번호 없이도 데이터를 읽는다.
  - `codeye` 사용자는 전용 cluster의 superuser다. 권한을 나누는 이득이 작다. 비밀번호는 controller에 환경변수로만 주고 설정·로그·출력에 쓰지 않는다.
  - 관리형 모드의 `up`·`start`는 이전 schema에 migration을 적용한다. 데이터가 있으면 먼저 `pg_dump --format=custom` 사본을 쓰고, 실패하면 아무것도 바꾸지 않는다.
  - 이 사본은 같은 시점 백업 세트(A32)가 아니라 되돌림용 dump다. 백업 세트의 snapshot 쿼리가 이전 schema를 가정할 수 없기 때문이다.
  - 관리형 모드는 셸의 `PG*` 변수와 `CODEYE_DATABASE_URL`을 프로세스에서 지우고 알린다. 저장 계층의 fail closed는 그대로라 지운 뒤에야 연결한다. 셸 설정 때문에 시작하지 못하는 일이 없다.
  - `up`·`open`은 일회용 로그인 링크(10분, 한 번)를 출력하고 브라우저를 연다. 토큰이 터미널 기록에 남지만 한 번 쓰면 무효이고 10분 뒤 만료된다.
  - `up`이 띄운 controller의 세션은 7일(저장 계층 상한, `serve --session-ttl 168h`)이다.
  - `listen`을 적지 않았으면 7331이 쓰일 때 7340까지 다음 빈 포트를 쓰고 controller 기록에 남긴다. 적은 주소는 바꾸지 않는다.
- 기각한 대안:
  - 비밀번호를 사람이 관리하게 하는 안: 다시 수동 단계를 만든다. A32의 "상태 디렉터리에 DB 인증정보를 두지 않는다"를 관리형 모드에서 바꿨다.
  - PostgreSQL을 내려받거나 pg_upgrade로 올리는 안: A32 2의 우려(초기화·포트·버전·백업 책임)는 위 규칙과 기존 백업·복원으로 다룬다.
- 한계:
  - 링크 토큰이 터미널 기록에 남는다(한 번 쓰면 무효).
  - external 모드는 이전과 같다. 계속 `codeye migrate`만 schema를 바꾸고 `up`은 migration하지 않는다.
- 자세한 동작: [up, open, start, stop, status](../OPERATIONS.md#up-open-start-stop-status) · [관리형 PostgreSQL](../OPERATIONS.md#관리형-postgresql) · [사용 안내서](../GUIDE.md#첫-시작)

**A40 — 경로·Git 주소 하나, 프로젝트별 분석 선택, 다시 시도.** (기록 2026-11-19) REQ-001/004/015/026, NFR-006과 TC-185~188에 대해 다음을 확정한다.

- 정한 것:
  - 첫 화면과 `codeye up`은 절대 경로나 Git 주소 하나를 받는다.
  - 모델 전송·빌드 스크립트 실행은 프로젝트별 분석 선택으로 정한다.
  - 끝난 run은 다시 시도할 수 있다.
  - 홈 디렉터리 root, 공개 저장소만 허용, 개인 모드 전제는 A53·A54가 대체했다. 폴더는 서비스 계정이 읽는 경로이고, Git은 플랫폼 GitHub 계정으로 읽는다.
- 근거:
  - 입력란은 `/`로 시작하면 폴더, 그 밖에는 저장소 주소로 읽는다. 등록 뒤 바로 run을 요청하고, 진행 중인 run이 있으면 그것을 연다.
  - 같은 폴더·저장소는 같은 프로젝트다. 대소문자와 끝의 `/`·`.git`은 무시한다.
  - 분석 선택(`send_source_to_model`, `run_build_scripts`)은 프로젝트 설정 JSON에 둔다. 설정 revision이 이미 있어 migration이 없다.
  - claim이 run의 고정 revision에서 선택을 읽어 job에 싣는다. `--project-analysis-policy`로 뜬 노드는 그 선택만 따른다.
  - 기본값은 소스 종류로 정한다. 로컬 폴더는 사용자 자신의 코드이고, 꺼 두면 Rust·C/C++의 기준 분석이 빠진 보고서가 먼저 나오므로 둘 다 켬이다.
  - Git 저장소는 모델 전송 켬, 빌드 스크립트 끔이다. 남의 저장소 코드를 사용자 권한으로 격리 없이 실행하는 일은 사용자가 그 저장소를 보고 고르게 한다. 모델 전송은 사용자가 키를 둔 공급자 하나로만 가므로 켠다.
  - 빠진 분석은 보고서의 "더 나은 결과를 얻으려면"에서 "켜고 다시 시도"로 바로 바꾼다(새 revision과 `project.revised` 감사).
  - 이 안내는 보고서의 구조화된 공백(`gaps`의 code·detail·subject)에서만 만들고 모델 서술을 쓰지 않는다.
  - Git 브랜치가 비어 있으면 확보할 때마다 기본 브랜치를 정해 manifest의 `source_branch`에 남긴다.
  - 인증을 요구하는 응답은 `source_auth_required`, 연결 실패는 `source_unreachable`로 나눠 화면이 이유를 말하게 한다. GitHub는 없는 저장소와 비공개 저장소를 구별해 주지 않아 두 경우가 같은 사유다.
  - 다시 시도는 두 가지다. 고정 입력을 노드가 갖고 정리가 확인된 failed·cancelled run은 같은 run으로 다시 한다. 그 밖의 끝난 run은 저장된 요청으로 새 run(키 `retry:<run>:<version>`)을 만든다.
  - 프로젝트 설정이 run의 revision 뒤에 바뀌었으면 새 선택을 따르도록 새 run이다.
  - 상태·백업 디렉터리를 품은 폴더의 거절을 controller(등록 때)와 에이전트(소스 확보 전) 두 곳에 둔다. 등록을 우회한 프로젝트도 데이터 폴더를 읽지 못하게 하기 위해서다.
- 기각한 대안:
  - 등록 때 기본 브랜치를 정해 저장하는 안: 등록이 네트워크에 접근하지 않는 규칙(서버는 선언만 검사)을 깨고, 기본 브랜치가 바뀐 저장소를 따라가지 못한다.
- 한계:
  - `recovery_required` run은 다시 시도하지 않고 사람의 정리 확인(A48)을 쓴다.
  - 관리자 스위치나 별도 노드의 허가가 프로젝트 선택을 제한할 수 있다.
- 자세한 동작: [프로젝트별 분석 선택](../GUIDE.md#프로젝트별-분석-선택) · [프로젝트 등록](../API.md#프로젝트-등록) · [다시 시도](../API.md#다시-시도) · [서버 경로 접근](../SECURITY.md#서버-경로-접근) · [up](../OPERATIONS.md#up)

**A56 — 언어 도구 선택은 서비스 머신 단위로 저장한다.** REQ-004, NFR-006, TC-282. 관리 화면과 운영자 설정 파일은 같은 값을 사용한다.

- 관리형 워커는 작업을 시작할 때 수동 지정과 서비스가 시작 시 찾은 기본 경로를 읽어 해당 실행의 분석기와 테스트 도구를 선택한다.
- 이미 시작한 작업은 선택한 도구로 마친다.
- 독립 노드는 자체 도구를 선택한다.

**A135 — 사용자 unit으로 띄운 서비스는 1분마다 도는 감시 unit이 다시 띄우고, 다시 띄운 기록과 인증서 만료를 상태와 관리 화면에 보인다.** (기록 2026-12-10) NFR-003/006, REQ-022와 TC-1110~TC-1129에 대해 다음을 확정한다.

- 정한 것:
  - `codeye service install`은 본 unit `NAME.service`와 함께 감시 짝 `NAME-watch.service`(oneshot)·`NAME-watch.timer`를 쓴다. timer는 시작 1분 뒤, 그 뒤 1분마다 돈다. 본 unit은 enable만, timer는 enable과 시작까지 한다.
  - 본 unit에 `ExecReload=<codeye> start --config <설정> --requested-by-watch`와 `OOMPolicy=continue`를 더한다.
  - `Environment=` 값의 `$`는 그대로 두고 `%`만 `%%`로 쓴다(systemd.exec(5): 이 값에서 `$`는 특별한 뜻이 없다). 명령 줄의 `$`는 `$$`로 쓴다.
  - `-watch`로 끝나는 `--name`은 다른 설치의 감시 unit 이름과 겹치므로 거부한다.
  - 감시 unit의 `TimeoutStartSec`(600초)는 감시 자신의 제한된 대기의 합 555초를 덮는다. show 두 번 60초, 탐지 세 번 105초, 요청 360초, 잠금 대기 30초다.
  - `uninstall`은 timer를 먼저 끄고 세 파일을 지우며, `print`는 세 파일을 모두 보인다. 이전 판이 쓴 본 unit은 다시 `install`하면 새 내용으로 바뀐다.
  - 감시 명령 `codeye service watch --config <설정> --name NAME`은 프로세스가 살아 있는지만 본다. 대상은 controller·에이전트 기록과 관리형 PostgreSQL이다.
  - HTTP 응답이나 heartbeat가 늦은 것은 다시 띄울 이유로 쓰지 않는다. 느린 서비스를 되풀이해 다시 띄우지 않기 위해서다.
  - 안정 상태(unit 없음·`inactive`·운영자 정지 표지, 또는 모두 살아 있음)에서는 잠금 없이 한 줄만 출력한다. 그래서 그 순간 시작하는 `codeye up`·`start`·`stop`·백업이 감시 때문에 거부되지 않는다.
  - 무언가 죽어 보이거나 기록을 끝내야 할 때만 서비스 잠금을 잡고, 잠금 안에서 unit과 프로세스를 다시 본 뒤 정한다. 그 짧은 동안에는 같은 순간의 다른 명령이 잠금 때문에 거부될 수 있다.
  - 감시 둘은 겹치지 않는다. 감시 전용 잠금 파일(`run/service-watch.lock`, 기다리지 않는 flock)을 못 잡은 감시는 한 줄을 출력하고 0으로 끝난다.
  - 로그인 링크, 감사 기록, 도구 재탐색, 모델 확인은 이 길에서 일어나지 않는다.
  - 다시 띄우는 것은 무언가 죽었고, 운영자가 멈춘 표지가 없고, 다른 start·stop이 서비스 잠금을 잡고 있지 않을 때만이다.
    - unit이 `failed`이고 시작 중의 SIGTERM(`Result=signal`과 `ExecMainStatus=15`)이 아니면 `systemctl --user start NAME`이다.
    - unit이 `active`이면 `systemctl --user reload NAME`이다. reload는 ExecReload의 `codeye start`를 본 unit 안에서 돌려 죽은 것만 띄우고, 살아 있는 에이전트와 그 작업은 그대로 둔다.
    - restart는 쓰지 않는다. ExecStop의 `codeye stop`이 진행 중인 작업을 끝내기 때문이다.
    - unit이 `inactive`·`activating`·`deactivating`·`reloading`이거나 없으면 아무것도 하지 않는다.
  - 운영자가 멈춘 것을 두 길로 구별한다. `systemctl --user stop`은 unit을 `inactive`로 둔다. `codeye stop`은 운영자 정지 표지를 기록 파일에 남기고, 운영자가 부른 `codeye start`·`up`이 지운다.
  - 감시가 요청한 시작은 표지를 지우지 않는다. 감시는 서비스 잠금을 놓고 systemctl을 부르므로 그 사이 운영자가 `codeye stop`을 할 수 있기 때문이다. 표지가 있으면 그 시작은 1로 끝나고, 감시는 그 복구를 실패와 사유로 기록한다.
  - systemd가 ExecStop으로 부른 `codeye stop`은 `SERVICE_RESULT`가 비었거나 `success`일 때만 표지를 남긴다. OOM 뒤의 ExecStop(`oom-kill`)은 운영자의 정지가 아니기 때문이다.
  - 시작 중에 stop해 `failed (signal)`·`ExecMainStatus=15`가 된 unit은 운영자의 정지로 본다. 다른 신호(OOM의 SIGKILL)로 끝난 시작은 다시 띄운다.
  - 기록은 `<state_dir>/run/service-recovery.json`(0600) 하나다. 최근 20건의 자동 복구, 운영자 정지 표지, 자동 복구를 멈춘 사실을 둔다.
  - 시도 전에 `in_progress`로 먼저 쓰고, systemctl이 끝난 뒤 다시 살펴본 프로세스 상태로 결과를 정한다. systemctl의 종료 코드만으로 성공이라 하지 않는다.
  - 읽을 수 없거나 모르는 schema의 기록은 빈 기록으로 보지 않는다. 운영자 정지 표지가 있었는지 알 수 없으므로 감시는 복구하지 않고 1로 끝난다.
  - DB에 두지 않는 것은 내려간 것이 DB일 수 있기 때문이며 migration은 없다. `codeye status`와 `GET /admin/settings`의 `self_recovery`가 이 파일을 읽는다.
  - 되풀이 막기: 실패한 시도 뒤에는 2분, 두 번째 실패 뒤에는 4분을 기다린다. 최근 한 시간 안의 최신 시도 셋이 모두 실패했거나 한 시간에 여섯 번을 시도했으면 자동 복구를 멈춘다(`gave_up`).
  - 여섯 번 시도로 멈춘 것(`too_frequent`)은 한 시간 뒤 스스로 풀린다. 실패로 멈춘 것(`repeated_failures`)은 운영자가 띄울 때까지 그대로다.
  - 인증서 만료 경고 기간을 14일에서 30일로 늘린다. `codeye status`의 issue에 `tls_certificate_expiring`·`tls_certificate_expired`·`tls_certificate_unreadable`을 더한다(상태를 `degraded`로 바꾸지는 않는다). 관리 화면의 서비스 탭이 `GET /admin/settings`의 `tls`로 경고를 보인다.
- 근거:
  - 다른 프로그램이 메모리를 다 써 커널이 이 unit의 프로세스 하나를 죽이자, systemd가 unit 전체를 멈춰 `failed (Result: oom-kill)`로 두었다. 서비스는 사람이 다시 시작할 때까지 내려가 있었고 제품 어디에도 그 사실이 남지 않았다.
  - systemd 259에서 확인한 동작은 이렇다.
    - 기본(`OOMPolicy=stop`): 프로세스 하나가 OOM으로 죽으면 ExecStop을 `SERVICE_RESULT=oom-kill`로 실행한 뒤 남은 프로세스를 모두 끝내고 unit을 `failed`(`Result=oom-kill`)로 둔다.
    - `OOMPolicy=continue`: 죽은 프로세스만 없어지고 unit은 `active (exited)`, `Result=success` 그대로다. ExecStop은 돌지 않는다.
    - `Restart=on-failure`: oneshot·RemainAfterExit unit이 `oom-kill`로 `failed`가 되면 2초 뒤 다시 시작한다. 같은 원인이 남으면 끝없이 되풀이한다.
    - 프로세스가 밖에서 SIGKILL·SIGTERM으로 끝나도 unit은 `active (exited)`, `Result=success`로 남는다. systemd는 알아채지 않는다.
    - `ExecReload=`가 띄운 프로세스는 본 unit의 cgroup에 남는다. 다른 unit에서 `reload`·`start`를 불러도 같다.
    - `systemctl stop`: ExecStop이 `SERVICE_RESULT=success`로 돌고 unit은 `inactive`다.
    - `failed` unit에 `systemctl --user start`를 하면 그대로 다시 시작한다(`reset-failed`가 필요 없다).
    - timer의 `OnStartupSec=`가 이미 지난 manager에서 timer를 켜면 곧바로 한 번 돌고, 그 뒤 `OnUnitActiveSec=` 간격으로 돈다.
  - 감시 unit 하나로 두 경우(unit 전체가 `failed`, unit은 `active`인데 프로세스가 죽음)를 같은 길로 다루고 같은 기록을 남긴다. `Restart=on-failure`는 첫 경우만 다루고, 다시 시작한 사실을 제품이 알 수 없다. 오래된 systemd는 oneshot unit의 `Restart=`를 받지 않는 것으로 알려져 있다.
  - `OOMPolicy=continue`: 분석기와 빌드의 자식 프로세스가 본 unit의 cgroup 안에 있어, 기본값에서는 빌드 하나가 OOM으로 죽어도 PostgreSQL·controller·에이전트가 함께 멈췄다. 이제는 죽은 것만 없어진다. 그것이 분석 도구면 에이전트가 그 실행의 실패로 다루고, 서비스 프로세스면 감시가 1분 안에 다시 띄운다.
- 기각한 대안:
  - unit을 `Type=forking`·`notify`로 바꾸는 안: controller·에이전트·PostgreSQL 셋을 한 주 프로세스로 대표할 수 없고 `codeye start`의 구조를 바꿔야 한다.
  - 기록을 감사 로그에 두는 안: DB가 내려간 동안 쓸 수 없다.
- 한계:
  - `OOMPolicy=continue`에서는 unit 결과가 `success`로 남아 `oom-kill`은 journal에만 있다. 기록은 죽어 있던 프로세스를 적는다.
  - 프로세스가 살아 있지만 응답하지 않는 경우는 다시 띄우지 않는다.
  - `SERVICE_RESULT`를 넘기지 않는 오래된 systemd(232 이전)에서는 OOM 뒤의 ExecStop도 운영자 정지 표지를 남겨 다시 띄우지 않는다.
- 시험: TC-1127이 빌드한 감시 명령을 대리 본 unit과 실제 user manager에서 돌려 확인한다.
- 자세한 동작: [사용자 서비스](../OPERATIONS.md#사용자-서비스)

**A137 — 배포판 업그레이드는 새 배포판의 `codeye upgrade` 하나로 한다. 바꾸기 전에 모두 확인하고 이전 실행 파일로 백업하며, 바꾼 뒤 확인한 것만 성공으로 알린다.** (기록 2026-12-10) NFR-003/006과 TC-1150~TC-1169에 대해 다음을 확정한다.

- 정한 것:
  - 운영자가 새 배포판을 이전 배포판 옆에 풀고 그 디렉터리에서 `./codeye upgrade`를 실행한다. Linux에서만 동작한다.
  - 종료 코드: 0 올림, 2 사용법, 3 올릴 것이 없음, 4 바꾸기 전에 멈춤(서비스는 그대로), 5 바꾼 뒤에 실패. JSON 출력은 `schemas/upgrade.schema.json`이다.
  - 서비스는 `--name`의 사용자 unit에서 찾고, unit이 없으면 기록된 프로세스의 실행 파일이 이전 판이다. CODEYE가 쓰지 않은 같은 이름의 unit이나 다른 설정의 unit이면 멈춘다.
  - 새 업그레이드는 서비스가 돌고 있을 때만 시작한다. 백업과 확인이 돌고 있는 DB를 읽기 때문이다.
  - `database.mode: external`은 거부하고 손 절차를 안내한다. 그 schema 갱신은 운영자가 `codeye migrate`로 한다(`ensureSchema`).
  - 바꾸기 전 확인이 하나라도 실패하면 서비스는 그대로 두고 4다. 확인은 `SHA256SUMS`, 설정 읽기, 이전 배포판 디렉터리를 가리키는 설정 값, schema, 진행 중인 attempt, 저장 보고서 열기, 감시 잠금이다. 진행 중인 attempt는 기다리지 않고 거부한다. 노드 id를 읽을 수 없으면 `not_checked`로 적고 통과로 적지 않는다.
  - `--dry-run`은 이 확인만 하고 계획을 출력하며 아무것도 바꾸지 않는다.
  - 백업은 이전 실행 파일의 `codeye backup`으로 한다. `<backup_dir>/codeye-upgrade-<UTC>/`(0700)에 `backup/`, `config/<설정 파일 이름>`, `systemd/`를 둔다. 백업 명령이 0으로 끝난 것만으로 받아들이지 않고, `codeye restore`와 같은 `backup.Verify`를 이 프로세스에서 통과해야 한다.
  - 이전 판이 만든 세트도 이 판이 검사할 수 있다. 세트 형식 `codeye-backup/0.1`과 manifest 구조는 바뀌지 않았고, 이전 판들에는 복원 없이 세트만 검사하는 명령이 없다.
  - 이전 실행 파일이 없으면 새 실행 파일로 백업하고 알린다. 그 세트는 migration 전의 schema를 담고, 복원은 그 migration을 아는 실행 파일로 한다(`backup.Restore`는 세트의 migration이 실행 파일보다 새로울 때만 거부하고 migration하지 않는다).
  - 진행 기록 `<state_dir>/run/upgrade.json`(0600)이 단계를 남긴다. 단계는 `prepared` → `switching` → `started` → `finished`이고, 실패면 `restored`·`restore_incomplete`·`left_stopped`·`checks_failed`다.
  - 첫 정지 직전에 `switching`을 쓰지 못하면 아무것도 멈추지 않고 4로 끝난다. 디스크의 기록이 서비스를 건드렸다고 말하지 않으면 status와 다음 실행이 틀리게 읽기 때문이다.
  - `codeye status`가 끝나지 않은 기록을 issue `upgrade_unfinished`·`upgrade_checks_failed`·`upgrade_restore_incomplete`로 알린다.
  - unit이 있으면 이전 판을 `systemctl --user stop`으로 멈추고, unit을 새 실행 파일로 쓴 뒤 `systemctl --user start`한다. PATH와 설정 경로는 이전 unit의 것을 그대로 쓴다.
  - restart 대신 stop·start로 나눈다. 이전 판을 이전 판의 ExecStop이 멈추게 하고(daemon-reload 뒤의 restart는 새 실행 파일의 stop을 돌린다), unit 파일을 바꾸는 동안 서비스가 멈춰 있게 하기 위해서다.
  - 본 unit의 enable 상태는 운영자가 둔 그대로다. 감시 timer는 이전 설치에 없었을 때만 enable·시작한다.
  - unit이 없으면 이전 실행 파일의 `codeye stop` 뒤 새 실행 파일의 `codeye start`(`up`이 아니다)를 한다.
  - 프로세스가 모두 멈췄어도 `codeye stop`이 0이 아니게 끝났거나, unit이 ExecStop의 실패로 `failed`가 되었거나, unit이 active로 남았으면 새 판을 시작하지 않는다(5, `left_stopped`). 정리가 확인되지 않은 작업 위에 새 판이 lease를 다시 잡는 일을 운영자가 보기 전에 하지 않기 위해서다.
  - 이전 판이 멈추지 않고 계속 돌면 unit을 쓰지도 새 판을 시작하지도 않는다. 이전 판의 시작 경로를 한 번 불러 운영자 정지 표지를 지우고 unit을 `active`로 되돌린다. 모두 확인되면 `restored`, 아니면 `restore_incomplete`다.
  - 실행 내내 SIGHUP과 SIGPIPE를 무시한다. 첫 정지 전의 중단은 서비스를 바꾸지 않고 4로 끝난다. 첫 정지부터는 중단이 취소하지 않는 context로 돌아, 바꾸기와 뒤의 확인(또는 되돌리기)을 끝까지 한다.
  - 하위 명령은 허용 목록의 환경만 받는다. `HOME`, `USER`, `LOGNAME`, `LANG`, `TZ`, `TMPDIR`, `XDG_CONFIG_HOME`·`XDG_DATA_HOME`·`XDG_STATE_HOME`·`XDG_CACHE_HOME`·`XDG_RUNTIME_DIR`, 프록시와 CA 변수, unit이나 셸의 PATH다. 모델 키 변수, Git 토큰 변수, `CODEYE_DATABASE_URL`·`PG*`는 넘기지 않는다. 그래서 셸에 있던 키가 업그레이드 중에 저장되지 않는다(`codeye start`도 `WriteModelSecretFromEnv`로 환경의 키를 저장한다).
  - 업그레이드는 감시(A135)의 잠금(`run/service-watch.lock`)을 바꾸기 전 확인에서 잡아 끝까지 쥔다. 그동안 timer가 돌린 감시는 `another watch is running` 한 줄을 내고 0으로 끝난다. 잠금은 프로세스가 끝나면 풀리므로 업그레이드가 끊겨도 감시가 영원히 멈추지 않는다.
  - 잠금이 없으면 unit을 새로 쓰고 새 `codeye start`가 실패했을 때, 감시가 같은 시작을 다시 요청하고 복구로 기록한다. 끝에 서비스를 멈춰 둘 때는 `codeye stop`의 운영자 정지 표지(`codeye_stop`)를 그대로 쓴다. 다른 표지나 잠금을 새로 두지 않는다.
  - 바꾼 뒤 확인이 하나라도 실패하면 서비스는 돌게 둔 채 5이고 기록은 `checks_failed`다. 행 수는 직접 센다. 두 번째 백업을 하지 않는다.
  - 줄어든 행 수는 실패로 알린다. 잃은 행을 찾는 것이 이 확인의 목적이고, 판단은 백업과 비교한 운영자가 한다. 운영자는 `codeye upgrade --accept-checks`로 기록을 `finished`로 바꾼다.
  - `schema`, `reports_after`, `record`의 실패는 받아들이지 않는다. 원인을 고치거나 백업을 복원한다.
  - 새 시작이 실패하면 schema가 올라갔는지를 DB에서 정한다. 읽지 못하면 올라간 것으로 본다.
    - 올라가지 않았고 이전 실행 파일이 있으면 unit 파일을 되돌리고 이전 판을 다시 시작한다(`restored` 또는 `left_stopped`).
    - 올라갔거나 이전 실행 파일이 없으면 이전 판을 띄우지 않고 멈춰 둔다(`left_stopped`). 이전 실행 파일은 새 schema에서 시작하지 않기 때문이다.
  - 다시 실행하면 진행 기록을 보고 이어 하거나 처음부터 한다. 기록의 백업이 6시간보다 오래되었거나 기록 뒤에 서비스가 돌았을 수 있으면 새로 백업한다. 6시간은 하루 안의 짧은 중단은 그대로 잇고, 그보다 긴 공백에는 사용자의 변경이 끼었을 수 있다고 보는 경계다.
  - 이 명령은 아무것도 지우지 않는다. 업그레이드는 데이터를 스스로 되돌리지 않는다.
- 근거:
  - 설치한 서비스를 새 배포판으로 올리는 일은 손으로 여덟 단계쯤이어서 설치와 운영이 너무 복잡했다.
  - 이전 실행 파일로 백업해야 문서의 되돌리기(백업 당시의 실행 파일로 복원)가 그대로 된다.
  - 모든 확인을 바꾸기 전에 하면 실패의 대부분은 서비스를 건드리지 않고 끝난다. 바꾼 뒤의 실패는 schema가 올라갔는지에 따라 할 수 있는 일이 다르므로 그 둘을 나눈다.
  - 손 절차는 그대로 둔다. 외부 DB나 이 명령이 거부하는 경우의 길이다.
- 기각한 대안:
  - 진행 중인 작업이 끝나기를 기다리는 안: 끝이 정해지지 않은 기다림이 생긴다. 거부하고 다시 실행하게 한다.
  - 실패하면 백업을 자동 복원하는 안: 복원은 새 `state_dir`를 요구하고 업그레이드 뒤의 데이터를 잃으므로 운영자가 정한다.
  - 감시 timer를 업그레이드 동안 끄는 안: 이미 돌고 있는 감시를 막지 못하고, 업그레이드가 끊기면 timer가 꺼진 채 남는다.
  - 멈추기가 0이 아니게 끝나도 프로세스가 모두 멈췄으면 경고로 적고 새 판을 시작하는 안: `recovery_required`(정리를 확인하지 못한 취소)를 운영자가 보기 전에 새 판이 그 위에서 작업을 다시 잡는다.
  - 백업 성공을 이전 판의 별도 검사 명령으로 확인하는 안: 이전 판들에는 그런 명령이 없고, 세트 형식이 같으므로 이 판의 `backup.Verify`가 `restore`와 같은 검사를 한다.
- 한계:
  - unit으로 띄운 서비스의 프로세스는 unit의 cgroup에 있어 `systemctl stop` 뒤에 남지 않는다. 그래서 "멈추기에 실패한 뒤 이전 판이 그대로 다 돎" 경로는 unit 없는 설치나 unit 밖에서 띄운 서비스에서만 일어난다.
  - 이전 배포판의 `codeye backup`이 `--output`과 `--format json`을 알아야 한다(v0.1.0부터 있다).
  - 다른 머신의 노드는 올리지 않는다.
- 자세한 동작: [배포판 업그레이드](../OPERATIONS.md#배포판-업그레이드)

**A130 — PostgreSQL 서버 프로그램을 배포팩에 싣고, 설치된 PostgreSQL은 그대로 쓸 수 있다.** (기록 2026-12-09) REQ-001/004/030, NFR-006과 TC-1040~1045에 대해 다음을 확정한다.

- 정한 것:
  - 배포 파일을 풀고 `./codeye up`만 하면 되도록, 소스에서 최소 구성으로 빌드한 PostgreSQL 17.12 프로그램을 팩의 `postgres/`에 싣는다.
  - A38의 "설치된 프로그램만 쓴다"를 이 범위에서 바꾼다. 내려받기 금지, 명시한 디렉터리의 배타성, 주 버전 거부, 백업·복원은 그대로다.
- 근거:
  - 첫 시작의 가장 큰 걸림이 PostgreSQL 설치(권한·버전·패키지 이름)였다. 배포 파일에 두면 일반 계정 하나로 시작하고, 폐쇄망에서도 팩 하나로 시작한다. 설치 때 내려받지 않는다.
  - 찾는 순서는 새 설치에서 번들이 먼저, 기존 cluster에서는 같은 주 버전의 설치본이 먼저(이전 동작 유지)다. 번들은 주 버전이 같을 때만 쓴다. 명시한 설정이 있으면 번들을 보지 않는다.
  - 번들은 `<실행 파일 디렉터리>/postgres/bin`이라 `web/dist`처럼 실행 파일 옆의 배포 구조에 기댄다. 실행 파일만 복사한 경우는 이전과 같다.
  - external 모드는 번들을 쓰지 않는다. 번들이 OpenSSL 없이 빌드되어 `pg_dump`가 `sslmode=require` 이상의 TLS 연결을 하지 못한다. 관리형 cluster는 `127.0.0.1`과 Unix socket만 쓰므로 영향이 없다.
  - 번들은 AlmaLinux 8(glibc 2.28) 이미지에서 빌드해 glibc 2.28 이상 배포판(UBI 8.10 포함)에서 돈다.
  - 빌드와 증명은 [postgres-bundle 워크플로](../../.github/workflows/postgres-bundle.yml)가 한다. 소스·zlib·이미지의 해시와 다이제스트를 고정한다. 팩은 게시한 번들을 `scripts/postgres_bundle.json`의 SHA-256으로만 받는다.
  - 이미지의 패키지 버전을 고정하지 않아 같은 입력의 재빌드가 같은 바이트라는 보장이 없다. 그래서 팩 빌드는 번들을 다시 만들지 않는다. 해시가 없으면 `offline_pack.py build --postgres-bundle`이 실패한다.
  - 번들에 `psql`을 넣어(0.5 MB) doctor의 프로그램 목록과 연결 확인을 바꾸지 않았다.
- 기각한 대안:
  - 설치 때 내려받는 안: 외부 다운로드를 조용히 쓰지 않는 방침과 폐쇄망에 맞지 않는다.
  - 미리 빌드된 배포본(바이너리 아카이브): 필요한 프로그램(`initdb`·`pg_dump` 등)이 빠졌거나, glibc 2.34 이상을 요구하거나, 17이 없거나, 많은 공유 라이브러리를 끌고 왔다. 지원 범위의 가장 낮은 배포판(UBI 8.10, glibc 2.28)에서 돌 수 있어야 해서 쓰지 않았다.
  - OpenSSL을 넣는 안: 라이브러리와 보안 갱신 책임이 팩으로 온다. 관리형 cluster에 TLS가 필요 없어 넣지 않았고, 그 결과가 위의 external 모드 제한이다.
  - 시스템 패키지(deb·rpm): 배포판마다 다르고 root가 필요하다.
- 한계:
  - 번들은 `C` 로케일(CODEYE cluster와 같다), ICU·readline·OpenSSL·libxml·확장(contrib) 없이 만든다. `psql`에 줄 편집이 없다.
  - amd64·arm64 번들은 `postgres-bundle` 워크플로가 빌드·증명해 사전 릴리스(`postgres-bundle-17.12-1`)로 게시한다.
  - 번들의 주 버전(17)이 기존 cluster와 다르면 시작하지 않고 `database.postgres_bin_dir`를 안내한다. 주 버전을 올리는 길은 백업·복원이다.
- 자세한 동작: [프로그램 찾기와 번들](../OPERATIONS.md#관리형-postgresql) · [배포팩](../OPERATIONS.md#폐쇄망-배포팩) · [첫 시작](../GUIDE.md#첫-시작)

## 여러 노드와 운영 수용

**A48 — 사람의 정리 확인으로 `recovery_required`를 끝낸다.** (기록 2026-11-20) REQ-021/022, NFR-003과 TC-246·TC-247에 대해 다음을 확정한다. A32 6과 A40의 열린 항목(정리를 확인하지 못한 실행의 복구)을 닫는다. 확인 뒤 다시 실행하는 3은 작업을 모두 마친 run에 한해 A140이 바꿨다.

1. **증거는 사람의 확인이다.** 노드가 정리를 확인하지 못한 attempt는 시간이 지나도 깨끗한 것으로 바꾸지 않는다. 노드 사망·철회·복원 fence, 확인할 수 없는 프로세스 그룹이 그런 경우다.
   - `POST /runs/{id}/recover`(본문 `{"cleanup_confirmed": true}`만 받는다)와 `codeye run recover --id RUN --confirm-cleanup`이 "그 attempt의 프로세스가 노드에 남지 않았다"는 확인을 받는다.
   - 확인이 없으면 API는 400, CLI는 종료 코드 2다.
   - 한 트랜잭션이 attempt를 `released`·`confirmed`로 두고 예약을 풀고 남은 task를 닫고 run을 `failed`로 바꾼다(이벤트 `attempt.cleanup_confirmed`, 사유 `operator_confirmed`).
   - 같은 트랜잭션에 `run.recovery_confirmed` 감사 행을 쓴다. 누가 언제 확인했는지가 증거다.
2. **누가 확인하나.** 그 프로젝트를 실행할 수 있는 사용자(재시도와 같은 권한)와 운영자 CLI다.
   - 개인 모드 사용자가 직접 정리할 수 없으면 쓸 수 없는 제품이 되므로 관리자 전용으로 두지 않았다.
   - 웹은 확인 상자를 체크해야 단추가 켜진다.
3. **확인 뒤 다시 실행.** 확인 뒤 기존 재시도 규칙(A40)으로 다시 넣는다.
   - 고정 snapshot을 heartbeat가 신선한 노드가 갖고 있으면 같은 run, 아니면 같은 요청의 새 run이다.
   - 운영자 CLI는 요청자 대신 넣는다(감사 행위자 `system`).
   - 요청자가 권한을 잃었으면 확인은 남고 run은 보통의 `failed`이며 출력이 `not_queued`와 사유를 적는다.
4. **재시도의 snapshot 보유.** 재시도가 snapshot을 "가진 노드"로 세는 것은 철회되지 않고 heartbeat가 신선한(`NodeStaleAfter`) 노드뿐이다.
   - 죽은 노드에 묶인 같은 run은 영원히 대기하기 때문이다.
   - 노드가 고정 snapshot을 읽지 못하고 `snapshot_unavailable`로 끝내면 그 노드의 위치 기록을 지운다.

- 기각한 대안: 일정 시간 뒤 자동 해제, 노드 재등록 때 자동 해제. 둘 다 확인되지 않은 정리를 깨끗하다고 간주해 같은 작업이 두 번 실행될 수 있다.
- migration 0013이 감사 action을 더한다.
- 자세한 동작: [실행](../EXECUTION.md#장애-처리) · [API](../API.md#정리-확인)

**A139 — 정리를 확인하지 못한 까닭을 닫힌 코드로 끝까지 싣고, `recovery_required` 화면은 원인을 둘로 나눠 말한다.** (기록 2026-12-12) REQ-021/022, NFR-005와 TC-1174~TC-1181에 대해 다음을 확정한다.

- 정한 것:
  - 까닭은 자유 문장이 아니라 닫힌 코드 목록이다. `nodeproto.CleanupNoteCodes`에 실행기의 13개와 에이전트의 5개가 있다([결과 상태](../EXECUTION.md#결과-상태)).
  - 까닭은 실행기 → 워커의 `process_ended` → 에이전트 journal → 결과 manifest의 실행 기록 → 완료 요청(작업 키와 함께, 최대 32개) → `attempts.cleanup_notes`(migration 0025)·`attempt.finished` → run 화면 `recovery`·`codeye run status`로 간다.
  - 각 단계는 목록 밖의 코드를 버리고, 그 때문에 기록·완료를 거절하지 않는다. 결과 manifest만은 검증 규칙으로 막으며, 워커가 manifest에 쓰기 전에 걸러 낸다.
  - 필드가 없는 이전 journal·manifest·행은 "까닭이 기록되지 않음"으로 읽는다.
  - 까닭은 완료 digest에 들어간다. 까닭이 없으면 digest가 이전과 바이트까지 같아, 이전 노드의 재전송도 같은 영수증을 받는다.
  - 원인은 저장하지 않고 attempt에서 정한다. 완료 보고(digest)가 있으면 `cleanup_unconfirmed`, 없으면 lease가 만료된 것이므로 `lease_expired`다. `recovery_required` attempt를 만드는 길은 이 둘뿐이다.
  - 화면은 원인을 쉬운 말로, 까닭을 코드마다 쉬운 말 한 문장으로 보인다. 코드와 작업 키는 기술 세부 정보에만 둔다. 모르는 원인·코드는 중립 문장이다.
  - "마지막 단계"는 아직 돌던 단계가 있을 때 그 마지막 것만 말하고, 모든 단계가 끝났으면 말하지 않는다.
  - 확인 권한이 없는 사람에게도 원인과 까닭은 보인다.
  - 보고서와 보고서 생성기는 바뀌지 않는다. 생성기는 manifest의 실행 기록에서 필요한 필드만 옮긴다.
  - journal 압축은 끝나지 않은 attempt의 "소스 확보가 정리를 확인하지 못함" 기록도 다시 쓴다. 그래야 압축 뒤의 재시작 복구와 완료의 까닭이 그 불확실성을 잃지 않는다.
- 이유:
  - 화면이 원인과 다르게 "분석하던 컴퓨터가 응답하지 않아"라고 말했고, 모든 단계가 끝났는데도 앞에서 스스로 실패한 단계를 "마지막 단계"로 적은 일이 있었다(A138의 실행).
  - 목록 밖의 코드로 기록·완료를 거절하면 열린 intent나 lease 만료로 이어져, 원인이 틀린 더 나쁜 `recovery_required`가 된다.
- 한계: 완료를 끝낸 실행도 확인하면 처음부터 다시 실행되는 것과, 끝난 실행의 보고서가 확인 전까지 게시되지 않는 것은 A140이 다룬다.
- 자세한 동작: [결과 상태](../EXECUTION.md#결과-상태) · [lease와 만료](../EXECUTION.md#lease와-만료) · [중단 확인 필요](../GUIDE.md#중단-확인-필요) · [정리 확인](../API.md#정리-확인)

**A140 — 작업을 모두 마친 run은 정리 확인 전에 보고서를 게시하고, 확인은 그 run을 결과로 끝내며 다시 실행하지 않는다(A48을 다듬는다).** (기록 2026-12-12) REQ-021/022, NFR-003/005와 TC-1182~TC-1190에 대해 다음을 확정한다.

- 정한 것:
  - **"불확실하면 recovery_required로 남긴다"는 글자 그대로 지킨다.** 이런 run도 사람이나 노드가 정리를 확인할 때까지 `recovery_required`이고, attempt도 `recovery_required`(cleanup `uncertain`)다. 노드 예약과 노드의 작업 사본 보호도 그대로다.
  - 상태로 판단하는 모든 곳은 바뀌지 않으므로 이 run을 끝난 것으로 보지 않는다. 프로젝트 삭제, 소스 목록, 재시도 거절, 프로젝트·노드 실행 한도, 스케줄러, 보존 정리가 그렇다.
  - 보고서 게시는 run의 상태를 바꾸지 않고 version만 올린다. 화면이 새 보고서를 다시 읽게 하기 위해서다.
  - **"작업을 모두 마친" attempt**는 세 조건을 채운다. 노드가 완료를 `succeeded`나 `partial`로 보고했고, finalized 결과 manifest가 있고, 보고서 거절이 없다. 노드의 그 보고는 run이 `finalizing`이고 task가 모두 끝났을 때만 받는다.
  - 노드의 보고는 `attempts.completion_outcome`(migration 0026)에 남긴다. `completion_status`는 controller가 정한 run 상태라서 정리가 불확실하면 `recovery_required`가 되어 그 결과를 잃기 때문이다. 이 열이 생기기 전의 attempt는 NULL이고 이전처럼 다룬다.
  - **게시.** 게시기는 이런 run을 `finalizing`과 같은 입력으로 짓는다(최종 상태 미정).
  - 생성기는 이미 attempt의 cleanup `uncertain`을 받아 한계 `cleanup_uncertain`을 붙이고 상태를 `partial` 이하로 정한다. 그래서 생성기와 그 판(`BuilderVersion`)은 바뀌지 않는다. 같은 입력이면 같은 보고서다.
  - 게시는 평소처럼 pull request 댓글을 넣는다. 추세·기준선은 run 상태가 아니라 보고서 상태로 고르므로 이 보고서를 쓴다.
  - 입력이 같아 건너뛰기(A97)는 기준 run이 `completed`·`partial`이어야 하므로, 확인 전에는 이 run을 기준으로 삼지 않는다.
  - **미루는 경우.** 결과 manifest가 정리를 `confirmed`라 적었는데 attempt는 `uncertain`이면 게시를 확인 뒤로 미룬다. 거절은 기록하지 않고, 한 controller에서 manifest를 한 번만 읽는다.
  - 이 경우는 워커가 manifest를 쓴 뒤 에이전트가 자기 journal에서 불확실(열린 소스 확보, 끝 기록 없는 프로세스, 깨진 journal)을 찾아 완료를 `uncertain`으로 보낸 때다.
  - 생성기는 불확실한 attempt에 대해 정리를 확인했다는 manifest를 `cleanup_mismatch`로 받지 않고 task 행만으로 보고서를 짓는다(`internal/report/build_contributions.go`). 그러면 확인이 run을 분석 결과가 빠진 보고서로 끝내게 되기 때문에 미룬다.
  - 확인 뒤에는 attempt와 manifest가 모두 `confirmed`라 보통의 `finalizing` 게시이고 한계 `cleanup_uncertain`이 없다. 노드의 정리 확인 뒤 게시해 온 것과 같다.
  - **확인.** 사람의 확인(`POST /runs/{id}/recover`, `codeye run recover`)이나 소유 노드의 `confirmed` 정리 보고가 오면, 한 트랜잭션에서 attempt와 예약을 풀고 run을 `finalizing`으로 옮긴다(이벤트 `attempt.cleanup_confirmed`, 페이로드 `ends_with: results`).
  - 보고서가 이미 게시됐으면 같은 트랜잭션에서 그 보고서의 상태로 끝낸다(이벤트 `run.status`, 사유 `report_published_before_cleanup_confirmed`). 아직이면 게시기가 보통의 `finalizing` run처럼 게시하며 끝낸다.
  - 다시 실행하지 않는다. API는 200과 `retry: "finished"`, CLI는 `"retry": "finished"`다. 보관한 프로젝트도 같다. 감사 `run.recovery_confirmed`와 노드에 전하는 운영자 확인(A110)은 그대로다.
  - **나머지는 A48 그대로다.** lease 만료, 결과 manifest 없음, `failed`·`cancelled` 완료, 보고서 거절, NULL 결과의 attempt는 확인하면 run을 `failed`로 두고 다시 실행한다.
  - **상태 기계.** run 전이에 `recovery_required → finalizing` 하나를 더한다. DB의 `codeye_runs_guard`는 이 전이와 이어지는 `finalizing → completed·partial·failed`를 이미 허용하므로 바꾸지 않는다. 호출하는 쪽(확인 두 곳)이 위 조건을 확인한 뒤에만 이 전이를 쓴다.
  - **화면.** run 화면의 `recovery.on_confirm`(`finish`·`retry`)이 확인 전에 할 일을 말한다. `finish`면 화면은 보고서를 보이고, "분석은 끝났고 정리 확인만 남았다", "확인해도 다시 실행하지 않는다"고 말하며 단추는 **확인만 기록**이다. `codeye run status`는 `on confirm` 줄을 적는다.
- 이유: 작업을 모두 마치고 결과 manifest까지 올린 run이 정리 하나를 확인하지 못해 보고서 없이 기다렸고, 확인하면 A48 3에 따라 처음부터 다시 실행됐다(A138의 실행). 결과는 이미 있는데 사용자는 그것을 볼 수 없었고 같은 분석에 자원을 다시 썼다.
- 기각한 대안:
  - 게시와 함께 run을 `completed`·`partial`로 끝내고 attempt만 `recovery_required`로 남기는 안: run 상태로 판단하는 곳마다 attempt를 따로 봐야 하고, 하나라도 놓치면 확인되지 않은 정리를 끝난 것으로 다루게 된다.
  - 미루는 경우를 없애도록 생성기 규칙을 바꾸는 안: 생성기 판을 올려야 하므로 이 결정에서는 하지 않는다.
- 자세한 동작: [완료와 정리](../EXECUTION.md#완료와-정리) · [lease와 만료](../EXECUTION.md#lease와-만료) · [정리 확인](../API.md#정리-확인) · [중단 확인 필요](../GUIDE.md#중단-확인-필요)

**A49 — 보존 정리(retention).** (기록 2026-11-20) REQ-018, NFR-006/007과 TC-248에 대해 다음을 확정한다. A32 4의 "정리 정책은 후속"을 닫는다. 1의 자동 정리는 A98이 바꿨다.

1. **명시적 명령, 기본은 dry run.** `codeye cleanup --older-than 30d`가 지울 것을 보여 주고 `--apply`가 있을 때만 지운다. 기준은 1시간보다 짧을 수 없다.
   - A98이 controller와 노드의 주기적 정리를 더했다. 기본 방식 `report`는 세기만 하므로 "설정하지 않으면 아무것도 자동으로 지우지 않는다"는 그대로다.
2. **지우는 것.** 끝난 run(`completed`·`partial`·`failed`·`cancelled`·`skipped`)의 오래된 원시 산출물 내용이다. 역할은 `stdout`·`stderr`·`raw_output`·`other`다.
   - 노드에서는 오래된 snapshot 사본(`acquire-*`), 작업 사본(`ws-*`, 열린 journal attempt 것은 제외), 은퇴한 에이전트 디렉터리(`agent.retired-*`)를 지운다.
   - 보고서, 관찰(`observations`), manifest, DB 행은 남긴다. 보고서는 저장된 바이트로 그대로 열린다.
3. **지운 사실을 남긴다.** 행을 지우지 않고 `artifacts.content_removed_at`(한 번만 설정, migration 0013)을 적는다.
   - 한 건의 `storage.retention_applied` 감사 행이 개수·바이트·기준 일수를 담는다.
   - 실행 화면과 `GET /runs/{id}`의 `raw_evidence_removed_at`이 "원시 증거가 삭제됨"을 알린다.
   - 파일은 DB가 커밋된 뒤, 남은 행이 참조하지 않을 때만 지운다. 백업과 산출물 상한은 지운 내용을 세지 않는다.
4. **감사 기록은 지우지 않는다.** 감사 표는 append-only(TC-153)이고 정리 자체가 감사 대상이라 보존 정리 대상에서 뺐다.

- 기각한 대안: 상한 도달 때 오래된 것부터 자동 삭제. 사용자가 모르는 사이 근거가 사라진다.
- 자세한 동작: [운영](../OPERATIONS.md#보존-정리) · [보안](../SECURITY.md#보관과-삭제)

**A50 — 로그아웃 뒤 지속 실행은 systemd 사용자 unit.** (기록 2026-11-20) NFR-003과 TC-249에 대해 정한다. A32 1의 "systemd 등록은 하지 않았다"를 Linux에서 바꾼다.

- `codeye service install`이 `~/.config/systemd/user/<name>.service`에 oneshot unit을 쓰고 `systemctl --user enable`을 실행한다. unit은 `codeye start`·`codeye stop`을 실행한다(`RemainAfterExit=yes`, 절대 경로, 명시적 PATH, 정지 시간 = drain + 취소 + 60초).
- 바로 시작하지 않는다. 이미 `codeye up`으로 띄운 설치를 unit 밖에서 한 번 더 띄우지 않기 위해서다(시작은 `systemctl --user start`).
- `uninstall`은 설정 없이 동작하고 CODEYE가 쓴 unit만 지운다.
- `up --no-open` 대신 `start`를 쓴다. 로그인 링크가 journal에 남지 않게 하기 위해서다.
- 로그아웃 뒤 유지는 `loginctl enable-linger`가 필요하며 CODEYE가 바꾸지 않는다.
- root 권한의 시스템 unit과 Windows Service는 만들지 않는다.
- 자세한 동작: [운영](../OPERATIONS.md#사용자-서비스)

**A51 — 여러 노드 운영의 범위.** (기록 2026-11-20) REQ-018/019/021/022, NFR-002/003과 TC-21·TC-22·TC-250~254에 대해 다음을 확정한다.

1. **도구는 배정 기준이 아니다.** 배정은 `analysis:<profile>`, `source:local:<root>`(등록 token의 root 허가 포함), `source:git:<host>`, 고정 snapshot 위치만 본다.
   - 노드는 기준 분석기가 하나라도 쓸 수 있을 때만 `analysis:deep-review`를 알린다(`--advertise-without-baseline` 예외).
   - 그래서 도구가 하나도 없는 노드는 일을 받지 않는다. Python 도구만 있는 노드는 Go 프로젝트를 받아 Go 작업을 `unsupported`(`tool_not_configured`)로 끝낸다.
   - 언어·도구 단위 배정은 능력 이름과 claim 조건을 넓혀야 한다. 한 run이 여러 언어를 가지므로 "할 수 있는 노드"의 정의가 정해지지 않았다.
   - 운영자는 같은 root를 맡는 노드에 같은 도구를 둔다.
   - 빠진 도구는 보고서와 비교에서 성공으로 보이지 않는다.
2. **drain 중인 노드는 증감 계획에서 빠진다.** drain 중인 에이전트는 heartbeat에서 `worker_scaling`을 static으로, `analysis:*` 능력을 비워 보낸다.
   - 이유: 이 규칙이 없으면 controller가 drain 중인 노드에 `start_worker`를 계획했고, 노드가 적용하지 않은 그 시작이 `StartTimeout`(90초) 동안 pool 예산을 쥐었다.
   - 대기 run의 사유는 다른 노드가 없으면 `no_capable_node`다.
3. **활성 controller는 하나다.** 두 controller를 같은 DB에 띄우는 구성은 지원하지 않는다. sweep·증감 결정의 잠금(`SKIP LOCKED`)이 겹친 실행을 해치지 않게 한다.
4. **한 호스트 시험.** 여러 노드 시험은 한 WSL2 호스트의 노드 신원 여럿(각자 상태 디렉터리·도구·root), SIGSTOP/SIGKILL, 로컬 TCP 프록시 차단, PostgreSQL 정지로 한다.
   - 측정 시각은 이 호스트의 값이며 보장값이 아니다.
   - 여러 물리 노드, NFS, 실제 네트워크 분할은 실제 환경에서 시험한다([로드맵](../ROADMAP.md)).

[실행](../EXECUTION.md#여러-노드에서-확인한-것) · [운영](../OPERATIONS.md#장애-대응-runbook)

**A270 — lease는 컴퓨터가 잠깐 멈춰도 분석을 잃지 않을 만큼 길고, 그동안 노드는 보내기를 그치지 않는다.** (기록 2026-12-24) REQ-022, REQ-035, NFR-003과 TC-251, TC-252, TC-255, TC-1935에 대해 다음을 확정한다.

- 정한 것:
  - lease는 180초다. heartbeat 5초, 노드 stale 20초, 에이전트의 여유 10초는 그대로다. [자동 증감 정책](../EXECUTION.md#워커-풀과-자동-증감)도 이 값을 따른다. 대기 후보를 미리 거르는 일은 lease와 이전 세대 결과를 거절하는 규칙에 영향을 주지 않는다.
  - lease 길이를 lease마다 `lease_seconds`로 알린다. 이미 등록한 노드는 등록 때의 값을 저장하고 있어, 등록 응답만 바꾸면 새 길이를 따르지 않는다.
  - 노드는 attempt의 이벤트·산출물·완료를 lease 길이만큼 되풀이해 보낸다. 전에는 13초쯤 뒤에 그쳤다.
  - 워커는 에이전트가 프로세스의 시작과 끝을 기록했다는 답을 60초까지 기다린다. 전에는 5초였다. 에이전트가 끝나면 연결이 닫혀 바로 알게 된다.
- 이유:
  - 한 컴퓨터에서 메모리가 모자라 DB가 55초 동안 답하지 못했고, 90분 동안 아홉 단계를 마친 분석이 `recovery_required`로 끝났다. lease가 30초였다.
  - 분석 하나가 몇 시간 걸린다. 잠깐의 멈춤으로 잃는 시간이, 죽은 노드를 2분 30초 늦게 아는 것보다 훨씬 크다.
- 기각한 대안:
  - lease를 잃은 분석을 끝난 단계부터 잇는 것. 작업 사본과 모델의 대화가 노드에 있어, 멈춘 프로세스가 남지 않았다는 확인이 먼저다.
  - lease를 설정으로 두는 것. 운영자가 고를 근거가 없고 controller와 노드의 값이 어긋날 수 있다.
- 호환: 이전 controller는 `lease_seconds`를 보내지 않고, 노드는 등록 때의 값을 쓴다. 이전 노드는 모르는 필드를 무시하고 등록 때의 30초로 자기 작업을 먼저 멈춘다.
- 자세한 동작: [lease와 만료](../EXECUTION.md#lease와-만료) · [lease watchdog](../EXECUTION.md#lease-watchdog)

**A279 — 장시간 실행은 같은 유휴 시점끼리 비교하고 저장 한도와 실제 쓰기 실패를 따로 시험한다.** (기록 2026-12-25) REQ-018,022, NFR-007,009와 TC-1941~1943.

- 같은 워커 한 개가 같은 앱의 테스트까지 마치고 보고서를 읽은 뒤 3초 후에 controller·에이전트·워커의 RSS와 swap을 각각 잰다. 워커 수나 실행 중인 도구가 다르면 정상적인 메모리 차이가 누수로 보일 수 있다. 첫 한 시간은 준비 구간으로 빼고 다음 한 시간과 마지막 한 시간의 RSS 합계 중앙값을 비교한다. 5%는 검증 목표다. 공유 페이지가 중복 집계되고 다른 부하가 페이지를 밀어낼 수 있어 증가율 하나로 누수를 판정하지 않는다.
- 상한을 넘기면 배정을 멈추므로 쓰기 중 실패를 확인할 수 없다. 작은 전용 파일 시스템에 산출물을 쓰다가 공간이 부족해지도록 하고, 미완료 파일과 행이 없는지, 재시도와 기존 보고서 읽기가 가능한지 확인한다.
- 시험 설치가 정상 정지하지 못하면 임시 디렉터리를 지우기 전에 남은 데몬을 정리한다. 프로세스 이름만으로 대상을 정하면 다른 설치에 영향을 줄 수 있다. 전용 실행 파일의 경로와 파일을 대조하고 pidfd를 연 뒤 다시 확인한다. 제품의 정지·복구 절차, API와 DB 형식은 그대로다.

## 폐쇄망 배포

**A47 — 폐쇄망 배포팩과 오프라인 모드.** (기록 2026-11-20) REQ-030, NFR-001/006과 TC-30, TC-240~245에 대해 배포팩은 저장소 스크립트가 만드는 정적 링크 실행 파일과 웹·문서 묶음이고, 오프라인 모드는 정책 엔진이 아니라 운영자가 적지 않은 곳(공개 레지스트리·github.com·공급자 공개 endpoint)을 기본값에서 빼는 스위치다.

- 근거:
  - 묶음은 `scripts/offline_pack.py`가 만든다. 묶음은 저장소·Go·Node가 있는 연결된 머신에서만 만들 수 있고 설치 머신의 실행 파일이 자기를 다시 묶을 일이 없다. 풀어 놓은 디렉터리가 설치이고 `codeye`는 옆의 `web/dist`를 찾는다.
  - migration과 검토 지침 팩은 이미 실행 파일에 embed되어 있다. 따로 파일로 싣지 않는 것은 실행 파일과 어긋날 사본을 만들지 않기 위해서이고, MANIFEST의 `embedded`가 이름과 hash를 적어 무엇이 들어 있는지 밝힌다.
  - `CGO_ENABLED=0`으로 만들고 ELF에 interpreter·dynamic section이 있으면 묶지 않는다. 실행 파일이 대상의 glibc와 무관하다(빈 chroot에서 실행을 확인했다).
  - 재현은 싼 만큼만 한다. 항목 순서·시각·소유자·gzip 헤더를 고정해 같은 commit·toolchain이면 같은 바이트가 된다. 서명은 운영자의 서명 체계에 맞출 일이라 sha256만 준다.
  - 오프라인은 운영자가 적은 미러·호스트·`base_url`은 그대로 쓰고 적지 않은 곳만 뺀다.
    - 빠진 곳은 시작하지 않은 작업(`skipped_policy`·`unsupported`)으로 보고서에 남는다: `offline_no_registry_configured`, `model_endpoint_not_configured`.
    - 운영자 모듈 캐시만 읽는 Go 받기에서 캐시에 없는 모듈은 받기를 시도한 것이므로 `failed`다. 모듈 이름이 `failed_items`에 남아 운영자가 캐시에 더할 것을 안다.
    - OS 수준 차단은 하지 않는다. Native 실행이기 때문이다([보안](../SECURITY.md#소스와-네트워크)).
  - OpenCode가 시작할 때 보내는 npm 레지스트리 조회는 끌 설정이 없어 `npm_config_registry`를 loopback의 닫힌 포트로 둔다. 오프라인이 아닐 때도 같고, 조회가 실패해도 검토 호출은 끝까지 진행된다.
  - 도구마다 CA 설정이 달라 같은 합본 PEM을 다섯 변수로 준다. `SSL_CERT_FILE`이 시스템 CA를 대신하므로 합본을 요구한다. 인증서 검증을 끄는 설정은 두지 않는다.
  - 오프라인에서 GitHub.com은 이전 등록 여부와 관계없이 연결하지 않는다. 오프라인을 고른 설치가 모르고 github.com에 접속하지 않게 켜는 길을 두지 않았다. GHES 같은 내부 호스트는 `git_hosts`에 명시한 것만 쓴다. 저장된 github.com 인증정보는 시작할 때 허용된 호스트만으로 다시 쓰는 파일에서 빠진다.
- 대안:
  - `codeye pack` 명령: 실행 파일에 빌드 절차와 웹 빌드 호출이 들어간다. 설치 프로그램도 두지 않는다.
  - migration·지침 팩을 파일로 따로 싣는 안: 실행 파일과 어긋날 사본이 생긴다.
  - Go·Node 버전과 `node_modules`까지 고정하는 빌드 환경: 만들지 않는다.
  - 시스템 CA를 CODEYE가 읽어 합치는 안: OS마다 위치가 달라 채택하지 않았다.
  - 분석 도구를 묶음에 싣는 안: 라이선스·크기·OS별 빌드가 도구마다 달라 싣지 않고 `codeye tools --checklist`가 없는 도구와 옮기는 방법을 보인다.
- 한계:
  - 분석 도구·PostgreSQL·OpenCode의 호환은 정적 링크와 별개다.
  - 바이트 재현은 Go·Node·Vite 버전과 의존성 잠금이 같을 때만이고, `--skip-web-build`로 만든 묶음은 재현되지 않는다.
  - 오프라인이어도 저장소 코드 실행이 허가된 프로젝트의 build script 등은 OS 수준으로 막지 않아 나갈 수 있다.
- 자세한 동작: [폐쇄망 배포팩](../OPERATIONS.md#폐쇄망-배포팩) · [오프라인 모드](../OPERATIONS.md#오프라인-모드) · [운영자 CA](../OPERATIONS.md#운영자-ca) · [보안](../SECURITY.md#소스와-네트워크)
