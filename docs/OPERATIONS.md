# 배포와 운영

Linux 한 머신에서는 `codeye up`으로 웹 서버, 에이전트, 관리형 PostgreSQL을 함께 띄운다. 서비스를 실행하는 Linux 일반 계정이 소스 폴더와 분석 도구를 읽을 수 있어야 한다. 설치와 첫 분석은 [사용 안내서](GUIDE.md#첫-시작)를 따른다.

| 하려는 일 | 절차 |
|---|---|
| 새 설치·업그레이드 | [설치와 첫 분석](GUIDE.md#첫-시작) · [배포판 업그레이드](#배포판-업그레이드) |
| 서버 설정·운영 | [서비스 설정 파일](#서비스-설정-파일) · [시작·정지·상태](#up-open-start-stop-status) |
| 다른 머신에 서비스 | [TLS 수신](#tls-수신) · [받는 주소](#받는-주소) · [계정과 관리자 CLI](#계정과-관리자-cli) |
| 설치와 도구 점검 | [지원 범위](#지원-범위) · [격리 공간에 필요한 것](#격리-공간에-필요한-것) · [codeye tools](#codeye-tools) · [codeye doctor](#codeye-doctor) |
| 보관·복구 | [저장 영역과 상한](#저장-영역과-상한) · [백업과 복원](#백업과-복원) · [장애 대응](#장애-대응-runbook) |
| 여러 노드·인터넷 없는 머신 | [서버·노드 배포](#서버노드-배포) · [폐쇄망 배포팩](#폐쇄망-배포팩) |

관련 요구사항은 REQ-018·021·022, NFR-003·006·007이며 수용 시험은 [시험](TESTING.md)의 TC-32, TC-124~127, TC-170~175, TC-246~255, TC-1040~1045에 있다. [보안 경계와 보관 정책](SECURITY.md) · [실행기와 워커 정책](EXECUTION.md)

**차례**

- 설치와 설정: [지원 범위](#지원-범위) · [구성 요소와 수동 실행](#구성-요소와-수동-실행) · [격리 공간에 필요한 것](#격리-공간에-필요한-것) · [codeye tools](#codeye-tools) · [codeye doctor](#codeye-doctor) · [서비스 설정 파일](#서비스-설정-파일)
- 실행과 DB: [up, open, start, stop, status](#up-open-start-stop-status) · [관리형 PostgreSQL](#관리형-postgresql) · [외부 PostgreSQL](#외부-postgresql) · [배포판 업그레이드](#배포판-업그레이드)
- 보관과 복구: [저장 영역과 상한](#저장-영역과-상한) · [백업과 복원](#백업과-복원) · [관측성](#관측성) · [장애 대응 runbook](#장애-대응-runbook) · [보존 정리](#보존-정리) · [사용자 서비스](#사용자-서비스)
- 배포: [배포 전 점검](#배포-전-점검) · [서버·노드 배포](#서버노드-배포) · [폐쇄망 배포팩](#폐쇄망-배포팩)

## 지원 범위

배포 파일은 Linux x86-64용과 ARM64용 정적 실행 파일 및 웹 화면을 제공한다. Docker·Podman·Kubernetes 없이 실행한다. 아래는 시험한 환경이다.

| 환경 | 실행한 시험 |
|---|---|
| WSL2 Linux(커널 6.18), PostgreSQL 17.10 | 시작·재사용·정지, 웹과 로컬 에이전트, 관리형 DB의 백업·복원. 출력한 로그인 링크를 Playwright Chromium에서 열었다 |
| Ubuntu 24.04 CI | Go 시험·vet, 웹 시험·빌드, 관리형 PostgreSQL을 쓰는 `codeye up` smoke |
| Linux ARM64(QEMU 에뮬레이션) | 배포 실행 파일 시작, PostgreSQL migration과 웹 서비스 실행 |
| PostgreSQL 번들(amd64): UBI 8.10(glibc 2.28)과 Ubuntu 24.04 컨테이너, 네트워크 없음, 일반 사용자, 설치된 PostgreSQL 없음 | 번들의 `initdb`(scram, C 로케일, UTF8), 소켓 전용 기동, `pg_isready`, `psql`, `pg_dump -Fc`, `pg_restore`, 정지(TC-1044). 번들을 담은 팩의 설치와 `up`(TC-1045) |
| Red Hat UBI 8.10 사용자 공간, WSL2 커널, PostgreSQL 17 | 일반 계정으로 오프라인 시작, 읽기 전용 폴더와 격리된 테스트 NFSv4.1 분석, 로그인·웹·HTML 보고서. [소스 확보 시험](TESTING.md#소스-확보) |
| Windows Server 2025 CI | Go 단위 시험·vet·빌드. Windows의 `doctor`는 동작하고 Linux용 서비스 명령은 미지원 오류를 반환한다 |

Linux 프로세스 관리는 `flock`·`setsid`와 `pidfd_open`(Linux 5.3 이상 또는 배포판의 백포트)을 사용한다. 기존 프로세스를 확인할 수 없는 커널에서는 `stop`이 신호를 보내지 않고 `not_signalled_unsupported`와 `recovery_required`를 반환한다.

## 구성 요소와 수동 실행

`codeye up`·`codeye start`는 아래 명령을 묶은 것이다. 개별 실행도 같은 계약을 따른다.

```text
codeye migrate                                   # 외부 PostgreSQL schema 적용
codeye user create [--name NAME] [--username NAME [--password-file PATH]] [--admin]   # 수동으로 띄운 controller의 관리자 생성
codeye source-root add --label LABEL --path ABSOLUTE_DIR
codeye source-root grant --root ROOT_ID --user USER_ID
codeye provider add --kind github|ghes --host HOST [--api-url https://HOST/api/v3]
codeye login-link --user USER_ID [--output .codeye/login-link] [--origin http://127.0.0.1:7331 | https://HOST[:PORT]]
codeye serve [--listen 127.0.0.1:7331] [--web-dir web/dist] [--artifact-dir .codeye/artifacts] [--reconcile-interval 5s]
             [--tls-cert CERT.pem --tls-key KEY.pem --public-origin https://HOST[:PORT]... | --plain-http [--public-origin http://HOST[:PORT]]...]
             [--local-listen 127.0.0.1:PORT] [--state-dir DIR] [--session-ttl 12h] [--user USER_ID [--login-link-file .codeye/login-link]]
             [--retention-mode off|report|apply] [--retention-every 24h] [--retention-older-than 720h]
codeye node token create --pool NAME [--source-root ID[,ID...]] [--output .codeye/enroll-token] [--ttl 10m]
codeye agent --controller URL --state-dir DIR [--enroll-token-file PATH] [--autoscale --max-workers N] ...
```

- `serve`는 controller API, 노드 프로토콜(등록·claim·lease·산출물), 풀 자동 증감, 프로젝트 예약을 실행한다. 등록된 노드가 없으면 run은 `queued`로 남고 `waiting_reason`이 `execution_unavailable`이다.
- `serve --listen`이 loopback이 아니면 `--tls-cert`, `--tls-key`, `--public-origin`이 모두 있거나 `--plain-http`가 있어야 한다. 아니면 종료 코드 2로 시작하지 않는다. 셋 중 일부만 주는 것도 loopback에서 같은 오류다. [TLS 수신](#tls-수신)을 본다.
- `--local-listen`은 loopback 수신 주소를 하나 더 연다(같은 머신의 에이전트·명령용, 평문 loopback 규칙). `--state-dir`은 플랫폼 GitHub 인증정보·도구 기록·데이터 폴더 검사에 쓰는 상태 디렉터리다. 없으면 플랫폼 인증정보를 읽을 수 없고 `GET /setup`의 모델·도구가 null이다.
- 로그인 링크와 등록 토큰은 0600 파일에만 쓴다. 표준 출력에는 토큰을 쓰지 않는다. DB에는 SHA-256만 저장한다.
- 에이전트의 옵션은 모두 `codeye agent --help`에 있다. 다음도 포함한다.
  - 의존성 받기: `--dependency-fetch`, `--dependency-*`, `--go-proxy`, `--npm-registry`, `--pip-index-url`, `--maven-repository-url` 등
  - Go 빌드 캐시: `--go-build-cache`, `--go-build-cache-max-bytes`
  - 모델 호출 제한시간 `--model-timeout`, 보호 폴더 `--protected-dir`
  - 명령이 정의한 플래그는 모두 그 명령의 사용법에 나온다. `cmd/codeye`의 사용법 시험이 이를 지킨다.
  - 각 옵션의 규칙은 [실행의 명령](EXECUTION.md#명령)에 있다.
  - `up`·`start`는 이것들을 [서비스 설정 파일](#서비스-설정-파일)과 상태·백업 디렉터리에서 정해 넘긴다.
  - 풀의 최소·최대와 전역 상한은 `codeye pool set`, `codeye scheduler set`으로 조정한다.
  - 노드 철회는 `codeye node revoke --id NODE_ID`다.
- 다른 머신의 노드는 [서버·노드 배포](#서버노드-배포)를 본다.

### 계정과 관리자 CLI

`codeye up`은 처음 실행할 때 관리자를 자동 생성한다. [링크로 로그인하거나 본인 이메일에 관리자 권한 부여하기](GUIDE.md#첫-관리자-로그인)

운영자 CLI는 DB에 직접 접근하며 감사 기록에는 행위자 `operator_cli`로 남는다. 사용자는 `--id USER_ID` 또는 `--username NAME` 중 하나로 가리킨다.

대상 DB는 이렇게 정한다.

- `--config PATH`를 주거나 `CODEYE_DATABASE_URL`이 없으면 서비스 설치의 DB(`--config`의 기본값은 `up`·`status`와 같은 설정 파일 경로)를 쓴다.
- 별도로 띄운 controller처럼 `CODEYE_DATABASE_URL`을 주고 `--config`가 없으면 그 URL을 쓴다.
- 관리형 PostgreSQL이 떠 있지 않으면 DB를 새로 띄우지 않고 `the service's database is not running`과 `codeye start`를 안내하며 종료 코드 1로 끝난다.
- 이 선택은 `user`, `login-link`, `source-root`, `provider add`, `node token`·`node list`·`node revoke`, `pool`, `scheduler`에 같다.
- `login-link`는 서비스 DB를 쓸 때 `--output`·`--origin`의 기본값이 `start`와 같은 로그인 링크 파일과 서비스 주소다.

```text
codeye user create --username admin --admin --name "운영 담당"   # 비밀번호를 터미널에서 두 번 입력. 서비스가 떠 있는 설치라면 --config PATH를 줄 수 있다
codeye user create --username dana --password-file ./dana.pw     # 파일은 group·other 접근 불가(0600·0400)
codeye user passwd --username dana [--must-change]                # 새 비밀번호, 그 사용자의 모든 세션 폐기
codeye user list                                                  # {"items":[…]}. hash는 출력하지 않는다
codeye user admin --username dana --set | --unset
codeye user disable --username dana                               # 모든 세션과 쓰지 않은 링크 폐기
codeye user enable --username dana                                # 다시 사용(이전 세션·링크는 살아나지 않음, 이전 비밀번호는 통함)
codeye user enable --username dana --reset-password               # 다시 사용과 비밀번호 재설정을 한 번에(링크는 login-link처럼 파일로)
codeye user passwd --id USER_ID --email owner@example.test        # 링크 전용 계정(첫 관리자)에 이메일·비밀번호 지정, 한 번만
codeye user create [--name NAME]                                  # 사용자 이름 없는 로그인 링크 전용 사용자
```

- 비밀번호는 인자·환경변수로 받지 않는다. 터미널이면 입력을 숨기고 두 번 확인한다(Linux). 터미널이 아니면 표준 입력의 첫 줄, 또는 `--password-file`의 첫 줄을 읽는다. 비밀번호 파일은 일반 파일이어야 하고 group·other가 접근할 수 없어야 한다. 출력과 오류 문구에는 비밀번호를 넣지 않는다.
- `user create --username`은 비밀번호를 요구한다. 비밀번호 없이 사용자 이름만 가진 계정을 만들고 링크를 주려면 관리자 API(`POST /admin/users`)를 쓴다.
- 마지막 활성 관리자는 `user disable`, `user admin --unset`이 종료 코드 1로 거부한다.
- `user enable`은 비활성 동안 남아 있던 구성원 자격·소유 프로젝트·관리자 역할을 다시 적용한다. 다른 관리자가 `admin.json`의 첫 관리자를 비활성화하면 `codeye up`이 시작을 거부하므로 웹이나 `user enable --id`로 되살린다.
- `user passwd --email`은 사용자 이름도 이메일도 없는 계정에만 쓴다. 이후에도 `codeye open`·`login-link`가 발급하는 링크는 그 계정을 로그인시킨다.
- 첫 관리자가 이메일을 정할 때 확인 메일은 보내지 않고, 정한 이메일은 바꿀 수 없다. 이메일을 정한 계정은 보통 계정이 되어 다른 관리자가 비밀번호를 재설정할 수 있다. 그때도 서비스 머신의 운영자가 `codeye open`으로 받는 링크가 이 계정을 되찾는 길이다.
- 관리자가 비밀번호를 잊으면 서비스 머신에서 `codeye open --no-open`으로 새 링크를 받아 들어간다. 새 비밀번호는 서비스 머신에서 `codeye user passwd --id USER_ID`로 정하고, ID는 `codeye user list`로 본다.
- 관리자 역할은 프로젝트를 열지 않는다. 운영자가 다른 사람의 프로젝트를 봐야 하면 프로젝트 manager가 구성원으로 추가한다.
- 관리자 API의 사용자 생성·재설정이 주는 로그인 링크는 응답에만 있다. 관리자는 메신저 등 신뢰하는 경로로 사용자에게 전달하고, 10분 안에 쓰이지 않으면 다시 재설정한다.

### TLS 수신

LAN 등 loopback이 아닌 주소로 받으려면 `serve`가 TLS를 직접 종료한다.

```text
codeye serve --listen 0.0.0.0:8443 --tls-cert /etc/codeye/tls/cert.pem --tls-key /etc/codeye/tls/key.pem --public-origin https://codeye.example:8443
```

- `--tls-cert`는 PEM 인증서 체인, `--tls-key`는 그 개인키다. 키 파일 mode가 group·other에 열려 있으면(예: 0640) 시작하지 않는다. 인증서·키를 읽지 못한 오류 문구는 파일 내용을 담지 않는다.
- `--public-origin`은 사용자가 브라우저에 입력하는 `https://HOST[:PORT]`다. 여러 번 줄 수 있고 첫 값이 알려 줄 주소다. path·query·사용자 정보는 받지 않는다. 이 머신의 이름과 주소는 따로 주지 않아도 받는다([받는 주소](#받는-주소)). 인증서의 이름이 브라우저가 연 host와 맞아야 경고 없이 연결한다.
- TLS 1.2 이상, HTTP/1.1이다. 세션 cookie는 `__Host-codeye_session`(Secure)이고 HSTS(`max-age=31536000`)를 보낸다. 같은 포트로 평문 HTTP 요청을 보내면 API를 주지 않는다.
- 인증서 갱신은 재시작으로 반영한다. 서비스는 시작할 때 인증서 파일을 읽는다.
  - `codeye status`(JSON의 `tls`)와 `codeye doctor --config`(`operations.tls`)는 설정한 `tls_cert` 파일에서 가장 먼저 만료되는 인증서를 본다. 체인 파일이면 중간·루트 인증서도 포함한다.
  - 그 인증서의 만료일 `not_after`, 남은 날 `days_remaining`, 어느 인증서인지(`subject`, 파일 안의 `position`/`chain_length`)를 보인다.
  - 상태는 `valid`, 30일 미만이면 `expiring`(텍스트에 `WARNING`), 지났으면 `expired`, 파일이 없거나 인증서가 없으면 `unreadable`이다. `valid`가 아니면 `status`의 `issues`에 `tls_certificate_expiring`·`tls_certificate_expired`·`tls_certificate_unreadable`이 붙는다(이것만으로 상태가 `degraded`가 되지는 않는다).
  - 관리 화면의 **관리 > 서비스** 탭 맨 위가 같은 날짜를 보이고(`GET /admin/settings`의 `tls`), 30일 안이면 경고, 지났으면 더 강한 경고를 보인다.
  - 개인키나 내용은 출력하지 않는다.
  - `status`는 파일을 읽으므로 갱신한 파일의 날짜를 보이지만 실행 중인 서비스는 재시작 전까지 이전 인증서를 쓴다.
  - 절차와 `tailscale cert` 예는 [안내서](GUIDE.md#인증서-파일로-tls-제공하기와-갱신)에 있다.
- Host 검사는 노드 경로에도 적용되므로 노드 에이전트도 `--controller https://HOST[:PORT]`(public origin)로 접속한다.
- TLS를 앞단 reverse proxy에서 종료하는 배포는 지원하지 않는다. 서버가 forwarded 헤더를 읽지 않아 접속 주소별 로그인 제한과 Origin·Host 검사가 맞지 않는다.
- `codeye up`도 같은 수신을 한다. `codeye up --listen 0.0.0.0:7443 --tls-cert … --tls-key … --public-origin https://HOST:7443`이 설정 파일에 값을 저장하고 controller에 넘긴다.
  - 같은 머신의 에이전트와 명령은 loopback 주소(`local_listen`, 기본 공개 포트 + 1)로 붙는다.
  - 기존 설치의 `listen`을 loopback이 아닌 주소로 바꾸면 이 로컬 에이전트의 controller 주소가 `127.0.0.1:<포트 + 1>`로 달라진다.
  - 이 에이전트(`--controller-sources`)는 다음 셋이 모두 맞을 때만 같은 노드로 인정해 주소만 갱신한다. 저장된 노드 신원 `node.json`의 controller가 loopback 주소다. 새 주소도 loopback이다. 새 주소가 controller 프로세스 기록이 적은 주소와 같다. 이 기록은 `run/controller.json`의 `origin`이고 에이전트에 `--controller-record`로 넘긴다.
  - 두 번째 노드를 등록하지 않으며 `local_listen`을 고정할 필요가 없다.
  - 기록이 없거나, 다른 주소이거나, 임의의 loopback 포트이면 `node.json belongs to a different --controller`로 거부한다. 그 포트에서 듣는 다른 프로그램에 노드 secret을 보내지 않으려는 것이다. loopback이 아닌 주소나 로컬이 아닌 에이전트도 같이 거부한다.
  - 출력하는 로그인 링크와 "Other people open …" 줄은 알려 줄 주소를 쓰고, 그 아래에 받는 주소 전부를 묶어 출력한다.
- **평문 HTTP.** 믿을 수 있는 LAN에서는 `--plain-http`(설정 `plain_http: true`)로 TLS 없이 받는다. `0.0.0.0`·`[::]`에도 `--public-origin`이 필요 없다. 시작할 때 `plain HTTP on ADDR … sign-in cookies and passwords travel unencrypted on this network` 한 줄을 출력한다. 세션 cookie는 `codeye_session`이고 Secure가 아니며 HSTS를 보내지 않는다.
- `codeye login-link --origin`은 `https://HOST[:PORT]`와 평문 HTTP의 `http://HOST[:PORT]`(loopback이 아닌 host)도 받는다.

### 받는 주소

사람이 서비스를 여는 주소는 네트워크마다 다르다(LAN, VPN, 이 머신의 이름). loopback이 아닌 주소(`0.0.0.0` 포함)로 들으면 controller는 다음 Host를 모두 받는다. 따로 정할 것은 없다.

- 이 머신의 이름과 주소에 listen 포트를 붙인 것.
  - `localhost`와 모든 loopback 주소(`127.0.0.0/8`, `::1`)
  - 호스트 이름과 `호스트이름.local`
  - `/etc/resolv.conf`의 search domain을 붙인 이름. 예: Tailscale MagicDNS의 `main.tail1234.ts.net`
  - 네트워크 인터페이스의 모든 주소(IPv4, 대괄호의 IPv6). 인터페이스는 몇 초마다 다시 읽으므로 서비스가 뜬 뒤에 켠 VPN 주소도 받는다.
  - 이름은 대소문자만 무시하고 정확히 같아야 한다. 앞부분만 같은 이름(`main.evil.example`)은 받지 않는다.
  - 기본 포트(평문 80, TLS 443)면 포트 없는 Host도 받는다. DNS는 묻지 않는다.
- `--public-origin`(설정 `public_origins`)의 Host. 이 머신의 것이 아닌 주소, 예를 들어 다른 머신이 포트를 전달해 주는 주소나 DNS 이름을 더한다.

loopback으로만 들으면(`--listen` 없는 기본 `codeye up`) 다른 사람이 닿을 수 없으므로 loopback 이름(`127.0.0.1`, `localhost`, `[::1]`, 듣는 주소)과 `--public-origin`의 Host만 받는다. 호스트 이름이나 다른 인터페이스 주소는 받지 않는다. 그 이름을 `127.0.0.1`로 풀리게 만든 웹 페이지가 들어오지 못하게 하려는 것이다.

상태를 바꾸는 요청의 `Origin`은 그 요청의 scheme + Host와 같아야 한다. 받는 주소 A로 연 화면이 받는 다른 주소 B의 Origin을 보내면 거절한다. 세션 cookie는 연 주소마다 따로다.

`codeye up`은 받는 주소를 묶어 출력하고 관리 화면의 "이 서비스가 받는 주소"도 같다.

- 순서는 설정한 주소, LAN, VPN(Tailscale `100.64.0.0/10`·`fd7a:115c:a1e0::/48`, 이름이 `tailscale`·`wg`·`zt`·`tun`인 인터페이스), 이 머신 이름, 이 머신에서만(loopback)이다.
- 컨테이너 bridge(`docker*`, `br-*`, `veth*`, `virbr*`, `cni*`, `podman*` 등)와 link-local 주소는 보이지 않을 뿐 받는다.
- 특정 주소를 들으면 그 주소와 설정한 주소만 보인다.
- 알려 줄 주소(`Other people open …`, `service_origin`)는 첫 설정 주소, 없으면 첫 LAN, VPN, 이름 주소다.
- 관리 화면에서 만든 로그인 링크는 관리자가 지금 연 주소를 쓴다. 관리자가 loopback으로 열었으면 알려 줄 주소를 쓴다.

받지 않는 Host의 요청은 403 `HOST_REJECTED`다.

- 브라우저가 연 화면이면 쓴 주소, 받는 주소, 그 주소를 더하는 명령(`codeye up --public-origin http://그주소:PORT`, 이미 설정한 주소도 함께)을 한국어 화면으로 보이고, API는 같은 내용을 `message`와 `details`(`host`, `accepted_origins`, `add_command`)로 준다.
- 쓴 주소는 `host[:port]` 모양일 때만 되풀이한다.
- 받는 주소 목록은 Host를 틀린 누구에게나 보이므로 이 머신의 인터페이스 주소가 드러난다([보안](SECURITY.md#네트워크와-브라우저)).
- `codeye up --public-origin …`만 주면 `public_origins`만 바꾸고(그 값으로 바꾼다) 듣는 방식은 그대로 둔다.
- 실행 중인 controller의 인자가 설정과 달라지면 `up`이 controller만 다시 띄운다(에이전트와 실행 중인 작업은 그대로).

## 격리 공간에 필요한 것

모델의 명령이 도는 [격리 공간](EXECUTION.md#격리-공간)은 Linux 커널의 기능만 쓴다. 설치할 것도 관리자 권한도 필요 없다. 다만 아래 설정이 일반 계정의 user namespace를 막지 않아야 한다.

| 설정 | 필요한 값 | 막혔을 때의 코드 |
|---|---|---|
| `user.max_user_namespaces` | 0보다 큼. RHEL 계열에서 0으로 둔 머신이 있다 | `space_namespace_denied` |
| `kernel.unprivileged_userns_clone`(Debian 계열의 옛 커널에 있다) | 1 | `space_namespace_denied` |
| `kernel.apparmor_restrict_unprivileged_userns`(Ubuntu 23.10 이상) | 0, 또는 codeye 실행 파일에 `userns`를 허용하는 AppArmor 프로필 | `space_namespace_denied`, `space_mount_denied` |

- 컨테이너 안에서 서비스를 돌리면 그 컨테이너가 user namespace와 `/proc` 마운트를 허용해야 한다. `/proc`의 일부를 가린 컨테이너에서는 `space_proc_denied`다.
- 막힌 노드에서는 실행이 필요한 단계만 못 함으로 남고 나머지 분석은 계속한다.
- 읽기 전용 마운트는 커널 5.12부터 한 번에 만든다. 그 전 커널에서는 마운트마다 다시 만든다.

### 앱 화면 시험의 브라우저

앱의 화면을 여는 단계는 노드에 있는 Chromium 계열 브라우저를 격리 공간 안에서 쓴다([동작](EXECUTION.md#브라우저의-동작)). 내려받지 않는다. 다음 순서로 찾아 처음 쓸 수 있는 것을 쓴다.

1. `agent.tools.browser`에 적은 실행 파일. 쓸 수 없으면 다른 것을 찾지 않는다.
2. `agent.toolchain_path`의 `chromium`, `chromium-browser`, `google-chrome`, `google-chrome-stable`, `chrome`.
3. 배포판이 두는 자리(`/usr/lib/chromium`, `/usr/lib64/chromium-browser`, `/opt/google/chrome` 등).
4. 서비스 계정의 Playwright와 Puppeteer 캐시(`~/.cache/ms-playwright`, `~/.cache/puppeteer`)에서 가장 새 것.

snap으로 설치한 Chromium은 snap 서비스가 있어야 뜨므로 공간에서 쓰지 못하고 건너뛴다. 브라우저가 없으면 배포판의 Chromium이나 Google Chrome 패키지를 설치하거나, 서비스 계정에서 `npx playwright install chromium`을 실행한다. 브라우저가 쓰는 시스템 라이브러리는 노드에 있어야 한다.

## codeye tools

```text
codeye tools [--config PATH] [--json | --checklist]
```

이 머신에서 CODEYE가 쓸 수 있는 도구를 찾아 표로 보인다. 찾은 도구는 경로·버전을, 없는 도구는 한 줄 추가 방법을 보인다.

- `--json`은 같은 결과를 [tools schema](../schemas/tools.schema.json)의 문서로 낸다.
- `--config`(또는 기본 설정 파일)의 `agent.go`·`agent.tools`·`agent.model.opencode`는 탐색보다 우선하고, 설정 파일 없이도 동작한다.
- 설정이 있고 그 `state_dir`가 이미 있으면 결과를 `<state_dir>/tools.json`에 쓴다. 그 밖에는 아무것도 만들거나 설치하지 않는다.
- 탐색 규칙은 [도구 찾기](ANALYZERS.md#도구-찾기)다.
- 종료 코드는 도구가 없어도 0이고, 설정 오류만 2다.
- `--checklist`는 폐쇄망용 Markdown 점검표다([분석 도구 옮기기](#분석-도구-옮기기)).
- 설정이 있으면 표 아래 한 줄(`--json`은 `opencode_copy`)이 서비스의 OpenCode 사본 상태를 보인다([OpenCode 판 고정](#opencode-판-고정)). 이 값은 `tools.json`에 쓰지 않는다.

```text
TOOL         STATUS  VERSION   WHERE / HOW TO ADD
go           found   1.27.4    ~/.local/bin/go
cppcheck     missing -         not found - `micromamba install -p ~/.local/share/codeye-tools/cpp cppcheck` (or ...) or set `agent.tools.cppcheck`
toolchain path /usr/bin:/bin: cmake, make, cc, c++, ar found; ninja missing
```

표 아래 줄은 `agent.toolchain_path`에서 찾은 시스템 build 도구다(`tools.json`의 `toolchain_path`). 실행하지 않고 있는지만 본다. C/C++ [compile DB 생성](ANALYZERS.md#compile-db-생성)에는 cmake, make 또는 ninja, C/C++ 컴파일러가 이 경로에 있어야 하고, 없으면 줄 끝에 필요한 것을 적는다. C 코드를 빌드하는 Rust build script도 이 경로의 `cc`·`ar`를 쓴다.

관리자는 **관리 > 언어 도구 경로**에서 로컬 분석에 사용할 Python, JDK, Go, Cargo, Node.js를 변경할 수 있다. 시작 시 기록한 자동 탐색 경로가 각 입력란 아래 표시된다. 서비스 계정으로 실행할 수 있는 도구를 지정한다. [지원 경로와 설정 파일 키](GUIDE.md#언어-도구-경로)

시작할 때(`codeye start`·`up`)도 같은 탐색을 하고 같은 표를 출력한다.

## codeye doctor

```text
codeye doctor [--format text|json] [--work-dir DIR] [--timeout 5s] [--config PATH]
```

호스트·도구·디스크·DB를 검사한다. 실제 모델 요청은 하지 않는다. 모델 연결은 `codeye model probe`(실제 추론을 요청하므로 비용이 들 수 있다)로 확인한다. [schema](../schemas/doctor.schema.json)와 [합성 예시](../examples/doctor.json)가 있다.

**검사 항목(12개).**

- `host`, `work_disk`
- 도구 검사 다섯 개: `git`, `go`, `node`, `rust`(cargo), `opencode_cli`
- `postgres_client`(`psql`), `analyzers`, `configured_tools`, `build_tools`, `database`

검사 항목의 규칙은 이렇다.


- `build_tools`는 `agent.toolchain_path`에서 compile DB 생성 도구를 찾는다. cmake, make 또는 ninja, C/C++ 컴파일러다. 있으면 `available`(`compile_db_generation_ready`), 없으면 `unavailable`(`build_tools_missing`)이고 막지 않는다.
- 도구는 PATH만 보지 않고 [도구 찾기](ANALYZERS.md#도구-찾기)와 같은 탐색으로 찾으므로 doctor가 보는 도구가 에이전트가 쓸 도구다.
- 보고서의 `tools` 배열에 이 탐색의 도구별 결과(경로 없이 상태·버전·시험한 계열 여부)를 싣고, 텍스트 출력은 `codeye tools`와 같은 표를 더한다.
- `schema_version`은 `0.1`이다.
- host에는 OS·arch·논리 CPU와, Linux에서는 RAM·디스크 관측치를 기록한다. Linux 밖에서는 RAM·디스크가 null이다. null은 관측값이 없다는 뜻이고 자원 한도와 관계없다.

| 상태 | 뜻 |
|---|---|
| `available` | 해당 probe 범위를 확인했다 |
| `unavailable` | 실패했거나 실행할 수 없다 |
| `not_configured` | DB 설정(`CODEYE_DATABASE_URL`)이 없다 |
| `unverified` | 계약이나 능력을 확인하지 않았다 |

- `version_only`는 버전 문자열만 확인했다는 뜻이다. 언어 어댑터 지원, 분석 품질, OS 호환성 인증이 아니다. 시험한 계열인지는 `tools[].version_tested`가 따로 알려 준다.
- `analyzers`는 기준 분석기(go vet, cppcheck, ruff, ESLint, cargo check) 중 하나라도 쓸 수 있으면 `available`이다. 하나도 없으면 분석이 모든 도구를 실행하지 않음으로 기록하므로 `unavailable`(`no_baseline_analyzer`)이다. `configured_tools`는 설정 파일에 적은 도구 경로가 모두 쓸 수 있는지 본다.
- 모델 연결과 프로세스 제어는 doctor의 검사 항목이 아니다.
- **종료 코드.** 0은 이 모드에서 중요한 항목이 모두 정상, 1은 중요한 항목이 실패, 2는 사용법·출력 오류다. 이 값은 분석 run 상태와 무관하다.
  - 중요한 항목은 보고서의 `checks[].blocking`이 `true`인 것이다.
  - 작업 디스크를 쓸 수 없음, `CODEYE_DATABASE_URL`을 주었는데 질의가 실패함, 쓸 수 있는 기준 분석기가 하나도 없음, 설정에 적은 도구를 쓸 수 없음이 여기에 든다.
  - `--config`의 `database.mode`가 `external`인데 DB 설정이 없는 것도 포함한다.
  - 찾지 못한 선택 도구(git, rust, psql 등)와 DB를 설정하지 않은 상태는 상태만 표시하고 종료 코드를 바꾸지 않는다.
- `--timeout`은 probe별 제한이며 기본 5초, 최대 1분이다. 여러 probe를 순서대로 실행하므로 전체 시간 제한은 아니다.
- 작업 디스크 probe는 작업 디렉터리를 만들고 임시 파일 쓰기, sync, 읽기, 삭제를 확인한다. `--work-dir`를 생략하면 `.codeye-doctor-*` 디렉터리를 만들고 끝나면 지운다. 설정이 있으면 서비스가 쓰는 디스크인 `state_dir` 안에, 없으면 시스템 임시 디렉터리에 만든다. 현재 디렉터리에는 아무것도 만들지 않는다. `--work-dir DIR`를 주면 그 디렉터리를 쓰고 남긴다. 분석 대상 프로젝트 경로를 지정하지 않는다. 같은 경로의 기존 파일을 덮어쓰지 않는다.
- 도구는 찾은 실행 파일을 argv로 호출한다(`psql`만 PATH). 임시 cwd/home, 제한된 환경, 출력 상한을 쓰고 계정 credential을 상속하지 않는다. 실행 파일 자체는 운영자가 신뢰하는 설치여야 한다. 이는 OS 샌드박스가 아니다.
- 원시 stdout/stderr, 실행 경로, DSN, 비밀번호를 결과에 넣지 않는다. 버전은 숫자 부분만 기록하고 실패는 고정 reason으로 표시한다. timeout은 종료를 확정하지 않고 `recovery_required`다. probe의 process group 중지는 실행기의 취소 계약을 대체하지 않는다.
- **DB 검사.** `CODEYE_DATABASE_URL`에 명시한 PostgreSQL URL만 검사한다. argv에 URL을 넣는 옵션은 없다.
  - URL에는 host·user·database가 필요하고 `sslmode`, `sslrootcert`만 허용한다. 기본 TLS는 verify-full이며 `sslmode=disable`은 `127.0.0.1`/`::1`만 허용한다.
  - 인증정보는 psql 자식 환경에만 전달한다. 사용자 psqlrc, PGSERVICE, 기존 PGPASS, 운영 DB 환경을 상속하지 않는다.
  - `psql -X -w`로 비대화형 읽기 쿼리 `SELECT current_setting('server_version')`만 수행한다. psql이 없으면 실패로 표시한다.
  - TCP 포트가 열렸다는 이유로 DB 정상이라고 표시하지 않는다. DB 생성과 migration은 하지 않는다.

**`--config` 운영 점검.** 서비스 설정 파일이 있으면 선택 필드 `operations`가 붙는다. 종료 코드 규칙은 위와 같다. 웹 화면은 이 값을 보이지 않는다.

- `--config`를 생략하면 `up`·`status`와 같은 기본 설정 경로를 쓴다. 그 파일이 없으면(설치 전의 머신) `operations` 없이 머신만 점검한다.
- `CODEYE_DATABASE_URL`이 있고 `--config`가 없으면 기본 설정을 읽지 않고 그 URL의 DB를 점검한다. 운영자 명령과 같은 규칙이다.
- 명시한 `--config`나 있는 기본 설정이 읽히지 않거나 잘못되면 파일 이름과 줄을 말하고 종료 코드 2다.

`operations`의 필드는 이렇다.

- `storage[]`: 다섯 영역마다 다음 값을 싣는다.
  - `status`: `within_limit`·`over_limit`·`no_limit`·`unmeasured`
  - `bytes`, `limit_bytes`, `incomplete`
  - `filesystem_available_bytes`: statfs 값. Linux 밖에서는 null
  - `enforcement`: `claim_refusal_node_heartbeat`·`claim_refusal_database_accounting`
- `backup`: `backup_dir`에서 manifest 형식이 맞는 가장 최근 완성 세트를 본다. `status`는 `not_configured`·`none`·`unreadable`·`recent`·`stale`(7일 초과)이고 `latest`, `created_at`, `age_seconds`가 붙는다. 세트의 hash 검증은 restore가 한다.
- `processes`: [프로세스 상태 일관성](#프로세스-상태-일관성) 검사. `status`는 `consistent`·`inconsistent`·`unsupported`, 역할별 상태, `issues`다. start·stop이 진행 중이면 `operation_in_progress`이고 에이전트 lock은 확인하지 않는다.
- `retention`: 설정한 주기적 [보존 정리](#보존-정리)의 `mode`·`every_hours`·`older_than_days`(기본값을 채운 값). doctor는 DB를 열지 않으므로 정리 결과는 `codeye status`와 관리자 화면에서 본다.
- `opencode`: `credential`은 에이전트가 시작할 때와 같은 방법으로 모델을 정해 CODEYE가 읽을 수 있는 키가 있는지 말한다.
  - `state`는 다음 넷 가운데 하나이고 키 값은 담지 않는다.
    - `found`: `source`가 `config`·`state_secret`·`opencode_auth`·`opencode_config`·`relay` 가운데 하나
    - `not_needed`
    - `missing`: `reason`이 `no_key`, 또는 OpenCode 2.x의 `opencode.db`가 있을 때 `opencode_store_not_read`
    - `not_configured`: `model_not_configured`·`model_unresolved`
  - `copy`는 [서비스 사본](#opencode-판-고정)의 `status`(`none`·`in_use`·`unused`), 원본·사본의 경로와 릴리스, 사본 SHA-256, `source_changed`, `reason`이다.
  - 텍스트 출력은 `model_key …`와 `opencode copy …` 두 줄이다.

`operations`는 schema의 선택 속성 하나다. 상태와 필드의 조합(`unmeasured`면 `bytes`가 null, `consistent`면 문제 없음 등)은 `if/then`으로 묶었다. 웹의 Ajv strict 검증기도 이 schema로 생성한다.

## 서비스 설정 파일

기본 경로는 `$XDG_CONFIG_HOME/codeye/config.json`이며 `XDG_CONFIG_HOME`이 없으면 `~/.config/codeye/config.json`이다. `up`·`open`·`start`·`stop`·`status`·`backup`·`restore` 등 서비스 명령은 모두 `--config PATH`를 받는다.

- `codeye up`은 파일이 없으면 `{"schema_version": "0.1"}`만 담아 만든다(디렉터리 0700, 파일 0600).
  - 그 뒤 자기가 다루는 필드만 고친다. `--offline`의 `offline`, `--postgres-bin-dir`의 `database.postgres_bin_dir`, `--listen`·`--tls-cert`·`--tls-key`·`--public-origin`·`--plain-http`의 수신 필드다.
  - 다른 필드와 순서는 그대로이고 기본값은 쓰지 않는다.
  - 고친 결과가 검증을 통과할 때만 바꾼다(같은 디렉터리의 rename, symlink면 그 대상).
- 형식은 JSON 하나다. 알 수 없는 필드, 뒤에 붙은 값, 상대 경로, 정리되지 않은 경로는 거부한다.
- 오류 메시지에는 설정 경로나 거부된 값을 넣지 않는다.
- 예시는 [examples/config.json](../examples/config.json)이고, 이 빌드의 도구 이름으로 읽힌다는 시험이 있다. 코드는 [internal/instance/config.go](../internal/instance/config.go)다.

| 필드 | 기본값 | 검증 |
|---|---|---|
| `schema_version` | (필수) | `"0.1"` |
| `state_dir` | `$XDG_STATE_HOME/codeye`, 없으면 `~/.local/state/codeye` | 절대 경로. 0700으로 만들고, 소유자가 다르거나 symlink면 거부한다. source root를 품으면 안 된다 |
| `listen` | `127.0.0.1:7331`(쓰이고 있으면 7340까지 다음 빈 포트) | IP와 0이 아닌 포트. loopback이 아니면 TLS 필드나 `plain_http`가 있어야 한다. 적으면 그 주소만 쓴다. 기본값에서 옮긴 주소는 controller 기록(`run/controller.json`의 `listen`)에 남고 `stop`·`status`·`open`이 그것을 쓴다. `up --listen`이 저장한다 |
| `tls_cert`, `tls_key` | 빈 값 | 둘 다 절대 경로(PEM). 있으면 `public_origins`(`https://`)가 하나 이상 필요하고 `plain_http`와 함께 쓰지 않는다. `up --tls-cert`·`--tls-key`가 저장한다([TLS 수신](#tls-수신)) |
| `public_origins` | 없음 | 다른 사람이 여는 주소 중 이 머신의 것이 아닌 주소의 목록(최대 20). TLS면 `https://HOST[:PORT]`, 평문이면 `http://HOST[:PORT]`이고 첫 값이 알려 줄 주소다. TLS나 `plain_http` 없이는 받지 않는다. `up --public-origin`(여러 번)이 저장한다([받는 주소](#받는-주소)) |
| `plain_http` | false | true면 loopback이 아닌 `listen`을 TLS 없이 받는다(시작할 때 한 줄 경고). `up --plain-http`가 저장한다 |
| `local_listen` | `127.0.0.1:<listen 포트 + 1>`(TLS이거나 `listen`이 loopback이 아닐 때만 쓴다) | loopback 주소와 0이 아닌 포트. 이 머신의 에이전트와 명령이 controller에 붙는 주소 |
| `web_dir` | 실행 파일 옆 `web/dist`, 없으면 `../web/dist`(`index.html`이 있을 때), 아니면 빈 값(API만) | 빌드된 `web/dist`의 절대 경로 |
| `database.mode` | `managed` | `managed`(상태 디렉터리의 PostgreSQL, [관리형 PostgreSQL](#관리형-postgresql)) 또는 `external`(`CODEYE_DATABASE_URL`) |
| `database.postgres_bin_dir` | 빈 값 | managed: 처음 찾는 곳이다. 적은 디렉터리에 필요한 프로그램이 없으면 다른 곳을 찾지 않고 오류다. external: `pg_dump`·`pg_restore`가 있는 절대 경로. PATH에서 찾지 않는다. 백업·복원에 필요하다 |
| `source_roots[]` | 없음(0~32개). 홈 디렉터리는 적지 않아도 root `home`이다(설정에 쓰지 않는다. 적은 root가 홈을 덮거나 홈이 상태 디렉터리 안이면 더하지 않는다) | `label`(1~100자, 앞뒤 공백 없음), 절대 `path`. label과 path는 서로 유일해야 한다. root는 `state_dir` 안이면 안 된다(홈처럼 `state_dir`를 품는 root는 된다. 그 안의 데이터 폴더를 품는 프로젝트는 거부한다). 선택 `repository_code`·`model_review`는 받기만 하고 `up`이 띄운 에이전트는 쓰지 않는다. 프로젝트별 분석 선택과 관리자 스위치가 정한다([안내서](GUIDE.md#프로젝트별-분석-선택)). 웹 또는 CLI에서 처음 입력한 읽을 수 있는 경로는 DB에 매핑을 저장한다 |
| `offline` | false | true면 [오프라인 모드](#오프라인-모드). `codeye up --offline`이 이 값을 저장한다 |
| `ca_bundle` | 빈 값 | 시스템 CA와 운영자 CA를 합친 PEM 파일의 절대 경로([운영자 CA](#운영자-ca)) |
| `git_hosts` | `["github.com"]`(필드가 없을 때, 오프라인이면 `[]`) | 서로 다른 DNS 호스트 이름(선택 포트) 0~16개, 소문자로 바꾼다. `up`·`start`가 호스트마다 provider를 등록하고(`github.com`은 `github`, 그 밖은 `ghes`) 찾은 git과 함께 에이전트에 `--git`·`--git-host`로 넘긴다. 빈 목록이면 Git 주소를 받지 않는다. 오프라인에서는 여기에 명시한 호스트만 사용한다 |
| `github.enabled`, `github.token_env`, `github.token_file` | `true`, 없음, 없음 | `token_env`의 키는 `git_hosts`의 호스트, 값은 토큰을 받을 환경변수 이름이다. `token_file`의 값은 토큰만 담은 파일의 절대 경로이며 서비스 계정만 읽을 수 있어야 한다(group·other가 읽을 수 있으면 거부하고 `chmod 600`을 안내한다). systemd 사용자 서비스에는 셸 환경변수가 없으므로 `token_file`을 쓴다. 한 호스트에 둘 다 있으면 변수를 먼저 읽는다. 설정 없이도 관리자가 웹에서 토큰을 저장할 수 있으며, 설정이 토큰을 주는 시작은 그 값으로 바꾼다. [플랫폼 GitHub 계정](GITHUB.md#플랫폼-github-계정) |
| `agent.name` | `local` | 100자 이하 |
| `agent.max_workers` | min(4, 논리 CPU 수/2), 최소 1 | 1~16. 에이전트는 `--autoscale --max-workers N`으로 시작하고, `up`·`start`가 `default` 풀의 최대 워커 수를 같은 값으로 둔다 |
| `agent.analyzer_slots` | 에이전트가 쓸 수 있는 CPU 수(`GOMAXPROCS`, 컨테이너 CPU 할당량을 따름) ÷ `agent.max_workers`, 1~4 | 1~64. attempt 하나가 함께 실행하는 읽기 전용 분석기의 슬롯 수이고 에이전트의 `--analyzer-slots`로 간다. 1이면 모든 작업을 하나씩 실행한다. 한 머신의 합은 많아야 `max_workers` × 이 값이므로 메모리가 작은 머신은 낮춘다. 보고서 내용은 값과 관계없이 같다([분석기 동시 실행](EXECUTION.md#분석기-동시-실행)) |
| `agent.toolchain_path` | `/usr/bin:/bin`(Linux) | 절대 경로 목록. 워커 `PATH`이며, 저장소 코드 실행 허가를 받은 작업(Rust build script, C/C++ compile DB 생성)이 cmake·make·ninja·`cc`·`ar` 같은 시스템 build 도구를 여기서 찾는다 |
| `agent.java_classpath_catalog` | 비어 있음 | SpotBugs가 사용할 로컬 JAR 카탈로그의 절대 경로. [형식과 사용법](ANALYZERS.md#java-로컬-클래스패스) |
| `agent.go`, `agent.go_mod_cache` | 빈 값 | 절대 경로. 비우면 [탐색](ANALYZERS.md#도구-찾기)이 찾은 go와 그 모듈 캐시를 쓴다 |
| `agent.tools` | 빈 값 | 이 빌드의 분석기·toolchain 플래그 이름(`staticcheck`, `node`, `ruff` 등)이나 `browser`([앱 화면 시험의 브라우저](#앱-화면-시험의-브라우저))를 키로, 실행 파일의 절대 경로를 값으로. 모르는 이름은 거부한다. 적지 않은 도구는 탐색이 찾은 것을 쓰고, 적은 값은 항상 우선한다 |
| `agent.python_both_type_checkers` | false | mypy·pyright를 모두 실행. 탐색은 둘 다 찾으면 켠다 |
| `agent.go_build_cache` | 없음(켜짐, 상한 10 GiB) | `enabled`, `max_bytes`. 프로젝트별 Go 빌드 캐시를 켜고 상한을 정한다. [표 아래](#agentgo_build_cache) |
| `agent.dependencies` | 없음(의존성 받기 켜짐) | 의존성 받기를 켜고 받을 곳·캐시·제한을 정한다. [표 아래](#agentdependencies) |
| `agent.auto_detect` | true | `false`이면 도구를 탐색하지 않고 위 명시 설정만 쓴다 |
| `agent.model` | 탐색한 실행 파일과 서비스 계정의 설정 | 모델 실행 파일·설정·키 파일·호출 상한을 정한다. [표 아래](#agentmodel) |
| `quota.*_bytes` | 0(상한 없음) | `snapshot`·`workspace`·`cache`·`logs`·`artifacts`, 음수 거부 |
| `retention.mode`, `retention.every_hours`, `retention.older_than_days` | `report`, 24, 30 | 주기적 [보존 정리](#보존-정리). mode는 `off`(정리를 돌리지 않는다)·`report`(대상을 세어 결과만 남기고 아무것도 지우지 않는다)·`apply`(기본값이 아니다. 기준보다 오래된 원시 도구 출력의 내용과 파일, 노드의 snapshot·작업 사본, 은퇴한 에이전트 디렉터리를 지운다), 주기 1~720시간, 기준 1~36500일(0이나 빈 값은 기본값, 범위 밖은 설정 오류). controller와 `up`·`start`가 띄운 에이전트가 같은 값을 쓴다. 기본값이면 명령줄에 아무것도 더하지 않는다 |
| `backup_dir` | 빈 값(백업은 `<state_dir>-backups`에 만든다) | 절대 경로. `state_dir` 안이거나 `state_dir`를 포함하면 거부 |
| `stop.drain_timeout_seconds` | 300 | 1~86400 |
| `stop.cancel_timeout_seconds` | 90 | 45~3600 |

표에서 줄인 세 키의 내용이다.

### agent.go_build_cache

- `enabled`: 기본 true다. false면 에이전트에 `--go-build-cache=false`를 준다. 그러면 Go 분석기 셋이 attempt 하나의 캐시만 함께 쓰고 프로젝트 캐시를 남기지 않는다.
- `max_bytes`: 모든 프로젝트 캐시 합의 상한이다. 0 또는 없음이면 10 GiB이고 음수는 거부한다. 에이전트의 `--go-build-cache-max-bytes`로 간다.
- 실제 상한은 이 값과 `quota.cache_bytes`의 4분의 1 가운데 작은 값이다. quota가 없으면 캐시와 남은 디스크 공간을 합한 것의 4분의 1을 쓴다.
- 캐시는 `<state_dir>/agent/cache/go-build`에 있고 `cache` 영역에서 가장 낮은 순위다.
- 에이전트가 정상 종료하지 않았거나 호스트가 다시 부팅되면 시작할 때 모든 프로젝트 캐시를 지운다.
- 결과는 켜고 꺼도 같다([Go 빌드 캐시](ANALYZERS.md#go-빌드-캐시), A105).

### agent.dependencies

프로젝트별로 끄는 것은 "고급"의 "의존성 받기"다([의존성 준비](ARCHITECTURE.md#의존성-준비)).

| 키 | 기본값과 규칙 |
|---|---|
| `enabled` | true. false면 에이전트에 `--dependency-fetch`를 주지 않는다 |
| `cache_dir` | 절대 경로. 기본 `<state_dir>/cache/deps` |
| `go_proxy`·`go_sumdb`·`go_private`·`go_noproxy`·`go_nosumdb` | 비우면 탐색이 읽은 사용자 `go env` 값, 그것도 없으면 Go 기본값 |
| `npm_registry` | 인증정보 없는 http(s) URL. 비우면 탐색이 읽은 사용자 npm 레지스트리, 그것도 없으면 npm 기본값 |
| `pip_index_url` | Python 패키지 index. 비우면 PyPI. 인증정보가 든 URL은 설정 오류 |
| `maven_repository_url` | Java 의존성을 받을 Maven 저장소. 비우면 Maven Central. 인증정보가 든 URL은 설정 오류 |
| `timeout_seconds` | 600 |
| `total_timeout_seconds` | 1200 |
| `max_download_bytes` | 2 GiB |

### agent.model

[모델 설정](GUIDE.md#모델-설정) · [검토 설정 해석](REVIEW.md#모델-설정)

- **실행 파일과 설정.**
  - `opencode`, `config_file`(OpenCode JSON/JSONC), `credential_file`(CODEYE 키 파일 또는 OpenCode `auth.json`)은 절대 경로다.
  - `name`으로 모델을 지정한다.
  - `relay_file`은 설정·인증 파일의 대안이다.
- **OpenCode 로그인.** `opencode_login`(`managed`·`store`·`home`, 기본 `managed`)은 서비스 계정의 OpenCode 로그인을 그대로 쓰는 방식이다. `opencode_data_dir`(절대 경로, `store`만)은 그 데이터 디렉터리다. 두 방식은 `credential_file`·`relay_file`과 함께 쓰지 못한다([OpenCode 로그인 방식](REVIEW.md#opencode-로그인-방식)).
- **호출 크기와 시간.**
  - `timeout_seconds`: 호출당 1~1800초, 기본 600.
  - `review_max_calls`: attempt당 15~2,013회, 기본 99.
  - `review_request_bytes`: 요청당 40,000~1,048,576바이트, 기본 262,144. 에이전트의 `--review-request-bytes`로 간다.
  - `review_output_tokens`: 호출당 출력 1,536~65,536 토큰, 기본 16,384. 에이전트의 `--review-output-tokens`로 간다.
- **동시 실행.** `review_parallel`은 attempt 안에서 함께 실행할 검토 쌍 수 1~16(기본 4)이고 에이전트의 `--review-parallel`로 간다.
  - 호출 수와 비용은 같고 같은 비용을 더 짧은 시간에 쓴다.
  - 공급자 사용량 제한(HTTP 429)에 걸리면 낮춘다.
  - `relay_file`을 쓰면 1로 실행한다([호출 상한과 승인](REVIEW.md#호출-상한과-승인)).
- **검토 경로.** `review_path`는 `auto`(기본, 키가 없을 때도), `excerpt`, `direct`이고 `excerpt`·`direct`만 에이전트의 `--model-review-path`로 간다.
  - `recheck_static_off: true`는 직접 경로의 정적 분석 결과 다시 확인을 끄고 `--model-recheck-static-off`로 간다.
  - 발췌 검토만 쓰려면 `review_path: excerpt`를 넣는다. [검토 경로](REVIEW.md#검토-경로) · [v0.2.6에서 올릴 때](#v026에서-올릴-때)
  - 직접 경로가 쓰는 설정은 모델, 모델 전체의 `effort`, `review_parallel`, `recheck_static_off`, 그리고 세션 역할 `roles.session`·`roles.recheck`의 `effort`·`output_tokens`다. `review_max_calls`, `timeout_seconds`, `review_output_tokens`, `review_request_bytes`, 발췌 역할의 `roles`, `explore`·`explore_budget`, 비교 후보 옵션은 발췌 경로에만 쓰인다. 직접 경로의 시간은 메시지마다 정해져 있다. 모델이 한 단계를 5분 안에 끝내지 못하면 끊는 [단계 제한](REVIEW.md#세션-호출)도 운영자 설정이 아니다. [직접 경로에 닿는 설정](REVIEW.md#검토-경로)
- **effort와 역할.** `effort`는 검토 호출의 추론 effort 기본값이다. `roles`는 역할별 `effort`·`model`·`output_tokens`(1,536~65,536)·`timeout_seconds`다. 둘은 `--model-effort`·`--model-roles`로 간다.
  - 직접 경로의 세션 역할 `session`(직접 검토 세션)과 `recheck`(다시 확인)는 `effort`와 `output_tokens`만 받는다. 정하지 않으면 세션 메시지는 모델 자신의 출력 한도로 나간다.
    - 자체 서빙 추론 모델이 한 단계에서 생각을 멈추지 않으면 5분 단계 제한까지 기다리게 된다. `output_tokens`로 한 단계를 묶으면 그 단계가 짧게 끝나고, 다시 확인은 그 실행을 세 번까지 새로 한다.
    - 너무 작게 잡으면 정상인 단계도 잘린다. 모델이 보통 쓰는 생각 길이보다 넉넉하게 잡는다.
    - 상한에서 멈춘 호출은 기록에 `model_step_output_cap`과 `model_output_cap_reached`로 남는다. 생각만 하다 상한에 닿은 단계 뒤 OpenCode의 이어 쓰기가 답하면 그 답을 받고 `model_output_cap_reached`만 남는다([세션 호출](REVIEW.md#세션-호출), [결정 A196](DECISIONS.md)).
  - Anthropic 키 파일(OpenAI 호환 아님)이나 `relay_file`의 Claude 모델에 가는 `xhigh`·`max` 검토 호출은 `output_tokens`가 없으면 64,000이다.
  - 32,000을 넘는 상한의 호출은 제한시간도 그에 비례해 길어진다([역할별 모델 설정](REVIEW.md#역할별-모델-설정)).
- **비용.** 비용을 낮추려면 출력 상한·요청 크기와 호출 상한을 줄인다([안내서](GUIDE.md#모델-검토-설정), [요청 크기](REVIEW.md#요청-크기)).
  - 일반 분석은 최대 207회, 확장 분석은 그보다 높은 설정값까지 쓸 수 있다.
  - 도구 진단 분류는 같은 상한 안에서 호출을 더 쓴다. 모듈 slice가 먼저 받는다. slice가 상한에 다 들어가지 않을 때만 분류에 정해진 몫을 남긴다. 그 몫은 남은 호출 16회마다 한 쌍, 최소 한 쌍이다. [호출 비용](REVIEW.md#호출-비용)
  - 단서 후속 조사도 같은 상한을 쓰고 가장 먼저 빠진다. 뒤에 오는 검증·계약 후속 검토·slice·분류의 호출이 남을 때만 실행된다([단서 후속 조사](REVIEW.md#후속-조사-계획과-호출-상한)).

### 설정 파일의 규칙

- 설정에는 DB URL이나 토큰을 쓰지 않는다. external 모드의 DB 연결은 실행할 때의 환경변수 `CODEYE_DATABASE_URL`만 쓰고, `codeye` 프로세스 환경에 `PG*` 변수가 있으면 DB 열기를 거부한다(fail closed). 관리형 모드의 비밀번호는 상태 디렉터리의 `postgres/password`에만 있다.
- 설정 파일을 읽거나 해석하지 못한 오류는 파일 경로를 말하고, 문법 오류면 줄·열도 말한다. 기본 경로, `--config`, 복원본 중 어느 파일인지 알아야 하기 때문이다.
  - `--config` 값은 접속 URL과 비밀번호일 수 있다. 그래서 `://`나 `@`가 없는 일반 경로이면서 실제 있는 파일이거나 기본 경로일 때만 그대로 보인다. 그 밖의 값은 `(the --config value, not shown …)`로 바꾼다.
  - 공개 주소의 `user:password@`도 되풀이하지 않는다.
  - 웹의 설정 저장 경로(`EditFileChecked`)는 서버 경로를 응답에 싣지 않는다.
- Git 저장소는 프로젝트로 등록한다(`codeye up https://github.com/OWNER/REPO` 또는 화면). 비공개 저장소는 승인된 호스트와 플랫폼 계정을 설정한다. [Git 연결](GITHUB.md)
- `agent.model.opencode_login`이 `store`·`home`이면 서비스 계정의 OpenCode 로그인 파일(`opencode.db`, `auth.json`)을 호출이 직접 읽고 갱신할 수 있다. 이 파일은 백업에 들어가지 않고 CODEYE가 만들거나 지우지 않는다. 호출 기록과 보고서에 한계 `opencode_login_store`·`opencode_login_home`이 남는다.
- 모델 API 키는 설정 파일에 쓰지 않는다. `<state_dir>/secrets/model.json`(0600, 디렉터리 `secrets/` 0700)이나 `agent.model.credential_file`, 사용자의 OpenCode `auth.json`에서 워커가 모델을 호출할 때마다 읽는다. 에이전트 인자에는 키 파일 경로만 있다. 백업은 산출물과 DB만 담으므로 키 파일은 백업에 들어가지 않는다. 복원한 설치에서는 키를 다시 둔다(`codeye up`).
- **설정 파일에 등록한 모델 고르기.** OpenCode 1.x(`provider`)·2.x(`providers`) 형식의 설정 파일에 등록한 모델은 서비스 설정에서 `{"agent": {"model": {"config_file": "/절대/경로/opencode.json", "name": "공급자/모델"}}}`로 고른다.
  - 모델 이름 안에는 한 칸 공백을 쓸 수 있다(예 `local/Local LLM`). `name`을 비우면 파일의 `model`을 쓴다.
  - 서비스 설정을 바꾸지 않고 확인하려면 `codeye model probe --executable 절대경로 --opencode-config-file 절대경로 --model 공급자/모델`을 쓴다(파일에 키가 없으면 `--credential-file`을 더한다).
  - `GET /admin/opencode`는 같은 파일의 등록 모델을 이름만 싣는다. 파일을 정하지 않았으면 서비스 계정의 `~/.config/opencode/opencode.json`에서 읽고, 없으면 `.jsonc`에서 읽는다. 먼저 있는 하나만 읽고 합치지 않는다.
  - `GET /admin/opencode/detected`는 서비스 계정이 가진 것을 찾아 보인다. 아무것도 적용하지 않는다([A134](DECISIONS.md)).
    - 설치 프로그램의 위치와 서비스 프로세스 PATH에서 `opencode` 실행 파일을 찾는다. 고정된 목록이고 재귀 탐색은 없다. 앞의 64개 디렉터리만 보고 최대 8개를 찾는다.
    - 찾은 파일은 `--version`으로 읽는다. OpenCode 복사본을 만들 때와 같은 방식이다. 빈 임시 홈과 XDG 디렉터리, 자동 갱신 끔, 제한시간 10초, 끝난 뒤 프로세스 그룹 정리다.
    - 기본 설정 파일과 그 등록 모델, OpenCode 데이터 디렉터리가 있는지를 알린다.
    - 서비스 계정의 OpenCode 홈·설정·로그인을 읽거나 쓰지 않는다.
    - `codeye doctor`와 시작 출력에는 이 찾기가 없다. 실행 파일을 못 찾으면 시작 출력이 같은 두 위치를 들어 알린다.
  - 워커는 시작할 때 그 파일을 정하고 관리 화면은 요청마다 다시 읽으므로, 이 파일을 새로 두거나 바꾼 뒤에는 서비스를 다시 시작(`codeye stop`, `codeye up`)해야 돌고 있는 워커가 본다.
  - 목록이 500개 또는 살핀 5000개 항목에서 잘리면(`models_truncated`) 파일의 기본 모델이 목록에 없을 수 있고, 그 모델은 직접 입력해 쓸 수 있다.
  - 호환 설정을 쓰는 2.x 항목을 1.x 실행 파일로 부르면 `model_compatibility_unsupported`, 이름 형식 오류는 `model_name_invalid`다([설정 파일의 등록 모델](REVIEW.md#설정-파일의-등록-모델)).
  - 직접 읽기(`agent.model.explore`)는 설정 파일의 모델도 OpenCode 2.x에서 패키지가 `@ai-sdk/openai-compatible`·`@ai-sdk/openai`·`@ai-sdk/anthropic`이면 쓸 수 있다. 그 밖의 패키지와 1.x 실행 파일은 이유를 밝힌 `model_settings_invalid`다.
  - 모델이 도구 호출을 할 수 있는지는 `codeye up`과 `codeye model probe`의 확인 출력에 `direct reading OK`·`NOT CONFIRMED`·`FAILED`로 보인다. `--json`에서는 `explore_check`다. 이 확인은 서비스 시작을 막지 않는다.
  - 서비스 설정을 바꾸기 전에는 `codeye model probe --executable 절대경로 --opencode-config-file 절대경로 --model 공급자/모델 --explore`로 켜 본다([A125](DECISIONS.md)).
  - 검토 경로 `agent.model.review_path`는 `auto`(기본), `excerpt`(발췌 검토), `direct`(직접 검토 세션)다. 키가 없으면 `auto`다. 바꾼 값은 다음 분석부터 쓴다. [검토 경로](REVIEW.md#검토-경로)
    - `auto`는 OpenCode 2.x이고 도구 호출을 확인한 공급자인 노드에서 직접 경로로 검토한다. 그 밖과 PR 실행은 발췌 경로로 검토하고 그 이유를 기록과 보고서에 남긴다.
    - `auto`는 실제로 호출하는 OpenCode의 판을 워커당 한 번 읽는다. 서비스 사본을 쓰면 사본의 판이다.
  - 직접 경로는 보고서가 먼저 보여 줄 정적 분석 결과도 기본으로 다시 확인한다. `agent.model.recheck_static_off: true`로 끈다([정적 분석 결과 다시 확인](REVIEW.md#정적-분석-결과-다시-확인)).
- **OpenCode 2.x로 넣은 키.** 2.x는 `opencode auth login`으로 넣은 키를 `opencode.db`에 두고 `auth.json`에 쓰지 않는다. CODEYE는 이 데이터베이스를 읽지 않는다.
  - 2.x로 넣은 키는 `agent.model.credential_file`이나 `<state_dir>/secrets/model.json`에 둔다.
  - 또는 `agent.model.opencode_login`을 `store`·`home`으로 해 OpenCode가 그 데이터베이스를 직접 쓰게 한다. 그때 doctor의 `credential.state`는 `opencode_login`이고 `login`이 모드다.
  - `home`은 OpenCode 2.x에서만 쓴다. 계정 설정의 `{env:이름}`은 서비스의 깨끗한 실행 환경에서 비어 있다. 그래서 환경변수로만 공급하는 키는 동작하지 않는다([OpenCode 로그인 방식](REVIEW.md#opencode-로그인-방식)).
  - 읽을 수 있는 키가 없는데 `opencode.db`가 있으면 그렇다고 알린다. `up`·`start`·`codeye model probe`의 모델 줄과 `codeye doctor --config`의 `operations.opencode.credential`(`state: missing`, `reason: opencode_store_not_read`)이다. 파일은 있는지만 보고 열지 않는다([모델 설정](REVIEW.md#모델-설정)).

### OpenCode 판 고정

CODEYE는 OpenCode 실행 파일을 버전과 함께 부르고 시험한 릴리스(`1.19.5`·`1.19.6`·`2.4.5`·`2.6.3`)가 아니면 그 검토 단계에 `opencode_version_untested`를 남긴다. 바뀐 판은 요청 모양과 비용이 다를 수 있다([OpenCode 2.x](REVIEW.md#opencode-2x)).

OpenCode 판마다 잰 품질·비용은 [평가 결과](EVALUATION-RESULTS.md)에 있다.

관리형 설치(`codeye up`·`codeye start`)는 확인한 실행 파일의 사본을 상태 디렉터리에 두고 그 사본을 부른다. 사용자가 OpenCode를 갱신해도 서비스의 판은 운영자가 바꿀 때까지 그대로다.

- **바뀌는 경로.** CODEYE의 실행은 자동 갱신을 끈다(관리 설정 `autoupdate: false`, `OPENCODE_DISABLE_AUTOUPDATE=1`). 같은 실행 파일을 사용자가 자기 설정으로 쓰면(`opencode`, `opencode serve`, `opencode upgrade`) OpenCode 기본값대로 그 파일이 새 판으로 바뀐다. 기본 위치 `~/.opencode/bin/opencode`가 그런 파일이다.
- **서비스 사본.** `up`·`start`는 설정한(`agent.model.opencode`) 또는 찾은 실행 파일(원본)이 `--version`에 OpenCode 릴리스로 답할 때만 `<state_dir>/opencode/bin/` 아래로 복사한다.
  - 새 사본은 먼저 `bin/`의 임시 이름(`.taking-*`)으로 쓴다.
  - 그 파일의 SHA-256이 원본과 같고, `#!`로 시작하지 않고, 같은 릴리스로 답하면 SHA-256 앞 16자로 이름 붙인 자기 폴더 `bin/<16자>/opencode`로 옮긴다.
  - 그 다음 기록 `<state_dir>/opencode/copy.json`을 rename으로 쓴다. 기록에는 원본 경로와 symlink를 푼 실제 파일, 원본 릴리스·SHA-256, 사본 경로·릴리스·SHA-256, 시각이 들어간다.
  - 기록까지 써야 서비스가 그 사본을 쓴다.
  - 쓰던 사본을 덮어쓰지 않으므로 어느 순간에 멈춰도 기록이 가리키는 사본은 제자리에 있다.
  - 복사를 시작할 때(서비스 잠금 아래) 기록이 가리키지 않는 사본 폴더와 `.taking-*` 파일을 지운다. 어느 단계든 실패하면 임시 파일을 지운다.
  - `--version` 확인은 30초로 제한하고, 출력을 쥔 채 남은 자식 프로세스는 2초 뒤 기다리지 않고 프로세스 그룹째 끝낸다(Unix; Windows는 기다림만 2초로 끊는다).
  - 사본 파일은 0500, 디렉터리는 0700이다.
  - 에이전트의 모델 호출과 서비스 설정으로 부르는 `codeye model probe`가 사본을 부른다. 아무것도 내려받지 않는다.
- **사본을 쓰는 조건.** 모델을 정할 때마다(`up`·`start`, `codeye model probe`, 관리 화면의 OpenCode 연결) 기록이 `kept`이고, 설정의 원본 경로가 기록과 같고, 사본의 SHA-256이 기록과 같아야 사본을 쓴다.
  - 사본이 없거나 바뀌었거나 다른 원본이 설정되었거나 복사가 실패했거나 기록이 없으면 원본을 부르고, 원본을 부르는 경우 그 검토 단계에 `opencode_copy_unused`(참고)를 남긴다.
  - 예외는 상태 디렉터리가 없는 호출(설치가 아님)과 실행 파일을 직접 받은 에이전트(아래)로, 사본 확인이 없어 표시가 남지 않는다.
  - 기록이 없는 설치(사본 기록을 만들지 않는 이전 빌드가 만든 설치, 첫 복사의 기록 쓰기가 실패한 설치)는 다음 `up`·`start`가 사본을 만든다.
  - 기록이 가리키는 사본이 없거나(복사 도중 멈춘 경우) SHA-256이 다를 수 있다. 그러면 `up`·`start`는 지금 원본의 SHA-256이 기록의 원본 SHA-256과 같을 때만 새로 뜬다. 같은 바이트, 같은 릴리스라는 뜻이다.
  - 원본이 그 사이 다른 판으로 바뀌었으면 새로 뜨지 않고 기록을 그대로 둔다. 이때 사본은 상태 `unused`(쓰지 않음)가 되어 호출은 원본을 부르며 `opencode_copy_unused`를 남기고, 그 이유는 쓰던 사본이 없거나 달라졌고 원본이 그 뒤 바뀌었다고 말한다.
  - `up`·`start`는 `codeye up --refresh-opencode`로 새 판을 복사하라고 출력한다(판을 바꾸는 결정은 운영자 몫이다).
  - `up`·`start`가 띄운 에이전트의 워커는 attempt마다 모델을 다시 정하고 모델 호출마다 사본의 SHA-256을 다시 확인한다.
  - Linux·macOS·FreeBSD·NetBSD는 파일의 크기·수정 시각·장치·inode·상태 변경 시각(ctime)이 모두 같으면 앞서 잰 값을 쓴다. ctime은 되돌릴 수 없다. 그래서 바뀌지 않은 사본은 stat 한 번이다.
  - Windows와 그 밖의 OS는 기억하지 않고 확인할 때마다 파일 전체를 읽는다(OpenCode 2.4.5 실행 파일 크기만큼 호출마다 읽는다).
  - 호출 중에 사본이 바뀌었으면 그 호출과 attempt의 남은 호출은 원본을 부르고 `opencode_copy_unused`를 남긴다. 확인과 실행 사이에 바꾸는 것까지 막지는 않는다.
  - `codeye agent --opencode`로 직접 띄운 에이전트(설치 설정 `--model-instance-config` 없이)는 준 경로를 그대로 부르고 호출마다의 사본 확인이 없다. 그 경로가 사본이어도 바뀐 것을 알아채지 못하고, `--opencode-copy-unused`를 주었을 때만 `opencode_copy_unused`를 남긴다. 이는 제한이다([보안](SECURITY.md)).
- **원본이 바뀌면.** `up`·`start`는 원본의 SHA-256이 기록과 다르거나, 원본 경로의 symlink가 다른 파일을 가리키거나, 원본이 없어졌으면 그렇다고 출력하고 사본을 그대로 쓴다.
  - 새 판은 `codeye up --refresh-opencode`가 같은 확인을 거쳐 다시 복사한다.
  - 다시 복사가 실패하면 쓰던 사본과 기록은 그대로 두고 그 이유를 출력한다. 서비스는 뜨지만 `up --refresh-opencode`는 종료 코드 5로 끝난다.
  - 5는 서비스가 뜨지 못한 1, 사용법 오류 2와 구분한다. 0~4는 `codeye agent`와 워커의 종료 코드가 이미 쓴다.
  - 새 사본을 놓은 뒤 기록을 쓰지 못한 경우도 새 사본을 지우고 `could not write its record` 문장으로 따로 알리며 같은 종료 코드다.
  - `codeye tools`와 `codeye doctor --config`가 원본 경로, 원본 릴리스, 사본 경로·릴리스·SHA-256, `source_changed`를 보인다. 두 명령은 아무것도 복사하지 않는다.
    - `codeye tools`는 설정이 있을 때 표 아래 줄과 `--json`의 `opencode_copy`에, doctor는 `operations.opencode.copy`에 싣는다.
    - 원본 릴리스는 도구 탐색이 같은 파일을 찾았을 때만 나온다.
- **자동 갱신이 사본을 바꾸는가.** 바꾸지 않는다. CODEYE의 실행은 자동 갱신을 끈다. 끄지 않아도 두 판의 갱신 코드는 실행 파일 위치로 설치 방법을 고른다.
  - 1.19.6은 실행 경로에 `.opencode/bin`이나 `.local/bin`이 있으면 curl 설치로 본다. 그 갱신은 `~/.opencode/bin`에 쓴다.
  - 2.4.5는 curl 설치 경로와 같을 때만 curl로 본다.
  - 그 밖은 패키지 관리자 목록에서 찾고, 없으면 갱신하지 않는다.
  - `<state_dir>/opencode/bin/<SHA-256 앞 16자>/opencode`는 어느 쪽에도 들지 않는다.
  - 서비스 계정의 프로세스가 사본을 일부러 바꾸는 것은 파일 모드로 막지 못한다. 그 변경은 다음에 모델을 정할 때 SHA-256 불일치로 드러난다.
- **복사할 수 없으면.** 쓰던 사본이 없을 때 다음 경우에는 실패 기록(이유 포함)을 남기고 원본으로 실행한다. 검토 단계에는 `opencode_copy_unused`가 남는다.
  - 디스크·권한 문제, 원본이나 새 사본의 버전 확인 실패, 실행 스크립트 원본
  - 이때 `up`·`start`는 실패하지 않고, 다음 `up`·`start`마다 다시 시도한다. 고정된 판이 없어 지킬 것이 없고 확인 비용이 작기 때문이다.
  - 쓰던 사본이 없어졌거나 깨졌을 때 다시 복사가 실패하면 기록은 지우지 않는다. 원본이 기록의 원본 SHA-256과 같은지 가려야 하기 때문이다.
  - 유효한 사본이 있으면 `--refresh-opencode` 없이는 다시 복사하지 않는다. 유효한 사본은 기록이 `kept`이고 파일의 SHA-256이 기록과 같은 것이다.
- **실행 스크립트 원본.** 내용이 `#!`로 시작하는 원본(npm 등이 까는 launcher 스크립트)은 복사하지 않는다. 사본은 스크립트만 고정하고 스크립트가 부르는 실제 실행 파일은 그대로 바뀌기 때문이다.
  - 실패 기록의 이유는 `the source is a launcher script`이고 호출의 `opencode_copy_unused` 이유에도 그대로 나온다.
  - 운영자는 `agent.model.opencode`에 실제 실행 파일을 준다.
  - 다른 실행 파일을 부르는 바이너리 shim은 내용으로 알아낼 수 없어 그대로 복사된다. 그 경우 호출마다 남는 OpenCode 판 기록과 `opencode_version_untested`가 판이 바뀐 것을 드러낸다.
- **다른 PATH.** 설정에 `agent.model.opencode`가 없으면 원본은 PATH에서 찾는다. 대화형 셸의 `up`과 다른 PATH로 뜬 서비스(systemd unit의 `start`)는 다른 원본을 볼 수 있고, 그러면 기록의 원본과 달라 같은 환경에서 `up --refresh-opencode`를 할 때까지 `opencode_copy_unused`가 남는다. 경로를 설정에 적으면 생기지 않는다.
- **명시한 경로는 그대로.** `codeye agent --opencode PATH`, `codeye model probe --executable PATH`는 준 실행 파일을 그대로 부른다.
- **Windows·macOS.** 서비스 사본은 `up`·`start`가 도는 곳, 곧 Linux에만 있다. 다른 OS에서는 `instance.Supported()`와 서비스 잠금이 지원하지 않는다고 답하므로 `up`·`start`가 사본 단계에 닿지 않는다. 그 OS를 위한 코드는 컴파일하고 `go vet`로 살피지만 도달하지 않는다. Windows의 읽기 전용 속성 생략과 SHA-256 확인만 하는 사본 보호, 확인마다 파일 전체 읽기, macOS의 같은 모드와 기억 규칙이 그 코드다.
- **판을 올릴 때.** 새 판을 원본 위치에 두고 `codeye model probe --executable 원본 --model PROVIDER/MODEL [--credential-file PATH]`로 확인한 뒤 `codeye up --refresh-opencode`. 다시 복사하면 이전 사본 폴더는 지워지므로 되돌릴 판은 따로 보관한다.
- **시스템 설정 디렉터리.** OpenCode는 시스템 설정 디렉터리의 설정을 CODEYE의 관리 설정보다 나중에 적용하고, 2.x는 그 안의 plugin도 실행한다.
  - 디렉터리는 Linux `/etc/opencode`, macOS `/Library/Application Support/opencode`와 관리 환경설정 `ai.opencode.managed`, Windows는 워커의 `%ProgramData%\opencode`와 `C:\ProgramData\opencode` 둘 다다.
  - 거기서 도구 권한을 열면 모델 호출의 도구 차단이 풀린다.
  - CODEYE는 1.x의 모든 호출에 이 디렉터리를 대신하는 변수(`OPENCODE_TEST_MANAGED_CONFIG_DIR`, 실행별 빈 디렉터리)를 준다.
  - 2.x에는 그런 변수가 없으므로 그 디렉터리에 항목이 하나라도 있거나 디렉터리가 아니거나 목록을 읽을 수 없으면 모델을 호출하지 않고 그 검토 단계를 `opencode_system_config_present`(미지원)로 끝낸다.
  - macOS 관리 환경설정 파일은 변수로 가릴 수 없어 1.x와 2.x 모두 그 파일이 있으면 같은 사유로 끝낸다.
  - 호출마다 디렉터리 목록만 보고 파일 내용은 읽지 않는다.
  - `codeye doctor`의 `opencode_cli`(`unavailable`, 막지 않음), `codeye tools`의 표, `codeye model probe`가 이를 보인다. 운영자는 그 디렉터리를 옮기거나 지우거나 OpenCode 1.19.x를 쓴다.
- **로컬 모델 서버 조회.** OpenCode 2.x는 시작할 때 127.0.0.1의 11434·1234·8000에 로컬 모델 서버가 있는지 묻는다. CODEYE의 2.x 호출은 관리 설정에서 고른 provider가 아닌 `ollama`·`lmstudio`·`vllm`의 `baseURL`을 비워 이 조회를 끈다. 시험은 TC-926이다.

## up, open, start, stop, status

```text
codeye up     [PATH | GIT-URL] [--config PATH] [--postgres-bin-dir DIR] [--no-open] [--no-probe] [--offline] [--refresh-opencode]    # 종료 코드 5: 서비스는 도는데 새 사본을 못 뜸
              [--listen ADDR] [--tls-cert PEM --tls-key PEM --public-origin https://HOST[:PORT]... | --plain-http [--public-origin http://HOST[:PORT]]...]
codeye open   [--config PATH] [--no-open]
codeye start  [--config PATH]
codeye stop   [--config PATH] [--format text|json]
codeye status [--config PATH] [--format text|json]
```

시작 순서: `up`·`start`는 PostgreSQL 프로그램 찾기와 DB 단계를 가장 먼저 한다. DB를 쓸 수 없으면 도구 탐지나 모델 요청 없이 바로 실패한다.

- 그다음 도구를 찾고, OpenCode의 서비스 사본을 확인하거나 처음 만들고(`--refresh-opencode`면 다시 복사, [OpenCode 판 고정](#opencode-판-고정)), 모델을 정한다.
- 모델 연결 확인이 필요하면(마지막 확인과 설정이 다를 때) 요청을 보내기 전에 모델과 최대 소요 시간, `--no-probe`로 건너뛸 수 있다는 안내를 한 줄 출력한다.
- `codeye start`(systemd unit)의 확인은 60초로 제한한다.
- 단계마다 시간 예산이 따로 있다. DB 10분, 확인은 모델 호출 제한시간, 그 뒤 단계 10분이다. 그래서 느린 공급자가 뒤 단계를 막거나 DB를 멈추지 않는다.
- 60초 제한에 걸리면 서비스는 그대로 뜨고 `not verified … cut off after 1m0s and is not recorded`를 출력한다. 결과는 기록하지 않고 다음 `codeye up`이 다시 확인한다.
- 호출 자체가 실패한 확인은 `failed`로 기록된다. 공급자 때문에 실패했으면 공급자의 HTTP 상태와 오류 종류도 함께 기록·출력한다.
  - 공급자가 계속 실패하면 OpenCode의 재시도 알림으로 확인이 일찍 끝난다. 60초 제한보다 다음 시도가 늦으면 첫 알림에서 끝난다. 그래서 같은 사유가 잘리지 않고 나온다. [공급자가 계속 실패할 때](REVIEW.md#공급자가-계속-실패할-때)
- `codeye model probe`는 서비스 설정의 모델을 확인하면 그 결과를 같은 곳에 기록하므로 다시 확인하면 `up`과 설정 화면의 상태가 갱신된다.

`codeye --help`는 명령을 세 묶음으로 보인다.

1. 자주 쓰는 명령: 서비스 띄우기와 분석, 다른 머신에 열기, open·status·stop·tools·doctor
2. 운영: 백업·복원, 정리, 사용자 서비스, 실행 복구, 모델 확인
3. 따로 띄운 controller와 노드의 관리 명령

`codeye COMMAND --help`(또는 `-h`)는 그 명령의 사용법만 보이고 0으로 끝난다. `codeye user --help`는 user 명령 모두를 보인다.

### 상태 디렉터리

배치는 모두 0700 디렉터리, 0600 파일이다.

| 경로 | 내용 |
|---|---|
| `run/controller.json`, `run/agent.json` | pid, 프로세스 시작 시각(`/proc/PID/stat` starttime), 실행 파일, 빌드(`version`), 인수, 기록 시각 |
| `run/enroll-token` | 일회용 등록 토큰. 등록·heartbeat 확인 직후, 그리고 실패한 start의 끝에 지운다 |
| `admin.json` | 관리자 사용자 ID(`up`·`start`·`open`이 로그인시키는 사용자) |
| `login-link` | 일회용 로그인 링크(`codeye start`가 쓴다) |
| `postgres/data` | 관리형 PostgreSQL cluster(`initdb`가 만든 0700 디렉터리). `codeye.conf`는 시작마다 다시 쓰는 listen 주소·포트·socket 설정이다 |
| `postgres/password` | 관리형 PostgreSQL의 생성 비밀번호(0600) |
| `postgres/run` | 관리형 PostgreSQL의 Unix socket 디렉터리 |
| `logs/postgres.log` | 관리형 PostgreSQL 로그 |
| `instance.lock` | up·start·stop·backup·restore의 상호 배제 |
| `logs/controller.log`, `logs/agent.log` | 자식 프로세스 출력(O_APPEND) |
| `agent/` | 에이전트 상태 디렉터리(journal, node.json, 작업 사본) |
| `artifacts/` | controller 산출물 저장소 |
| `secrets/model.json` | 모델 API 키 파일(`codeye up`이 환경변수에서 쓴다). 워커의 모델 호출만 읽는다 |
| `secrets/github-platform.json` | 호스트별 플랫폼 GitHub 인증정보(0600). 컨트롤러와 워커의 Git 소스 확보만 읽는다. 백업에 포함하지 않는다 |
| `secrets/github-users/<user_id>.json` | 사용자의 호스트별 개인 Git 토큰(디렉터리 0700, 파일 0600, 원자 쓰기). 컨트롤러(저장·확인·PR 조회)와 서비스가 띄운 에이전트의 워커만 읽는다. 백업에 포함하지 않는다([개인 토큰](GITHUB.md#개인-토큰)) |
| `run/setup.json` | 화면의 설치 정보(`GET /setup`): 모델 ID와 마지막 확인 결과, git 사용 가능 여부와 호스트, 백업 디렉터리. 키는 없다 |
| `tools.json` | `codeye up`·`start`가 마지막으로 찾은 도구([codeye tools](#codeye-tools)) |
| `run/model-probe.json` | 마지막 모델 확인의 설정 지문(모델 ID·경로·키 파일 시각과 크기)과 결과. 키에서 나온 값은 없다 |

### start

`codeye start`는 서비스를 띄운다. 이미 실행 중인 것은 그대로 쓴다.

- 서비스 lock(`instance.lock`)을 잡는다.
- 관리형 모드면 PostgreSQL을 띄운다([관리형 PostgreSQL](#관리형-postgresql)).
- 상태를 검사한다([일관성](#프로세스-상태-일관성)).
  - 기록 없는 프로세스가 에이전트 lock이나 설정에 적은 `listen` 포트를 쥐고 있으면 거부한다.
  - `listen`을 적지 않았고 기본 포트를 다른 프로그램이 쓰면 7340까지 다음 빈 포트를 쓴다.
  - 기록의 프로세스가 끝났거나 pid가 다른 프로세스로 재사용됐으면 기록만 지운다(신호 없음).
- controller와 에이전트 중 이미 실행 중인 것은 그대로 쓴다. 둘 다 실행 중이고 에이전트 argv가 설정과 같으면 아무것도 띄우지 않고 종료 코드 0이다.

그 뒤 순서는 다음과 같다.

1. schema가 이 바이너리의 migration(`codeye version --json`의 `migrations`)과 같은지 확인한다. external 모드에서 뒤처진 schema는 `run "codeye migrate" explicitly` 오류로 끝난다. 관리형 모드에서 이전 버전이면 migration을 적용한다. 이미 적용된 migration이 있으면 먼저 `pg_dump --format=custom`으로 `<백업 디렉터리>/codeye-pre-migrate-<UTC>/database.dump`(0600)를 쓴다. dump가 실패하면 schema를 바꾸지 않는다. 바이너리보다 새 schema나 적용 이력 불일치는 거부한다.
2. 관리자 사용자를 준비한다. 설정의 source root를 label로 등록하고 `quota.artifacts_bytes`를 적용한다. 승인된 Git 호스트의 `github.token_env`(변수) 또는 `github.token_file`(파일)을 읽어 토큰을 확인하고 플랫폼 인증정보 파일을 교체한다.
   - 이번 시작에 토큰이 없으면(변수가 비었거나 파일이 없거나 읽을 수 없음) 이전 시작이 저장한 그 호스트의 인증정보를 지우지 않고 그 사실을 출력한다(`status`·`doctor`에는 `stored_unchecked`).
   - 없애려면 호스트의 `token_env`·`token_file`을 설정에서 지우거나 `github.enabled: false`로 두고 다시 시작한다. 변수만 비우는 것으로는 없어지지 않는다.
   - 거부된 토큰, 설정에서 빠진 호스트, `github.enabled: false`는 저장된 인증정보도 지운다.
3. 등록이 필요한지 정한다. 처음 시작했거나, 노드가 철회됐거나, DB가 노드를 모르거나(복원 뒤), source root 집합이 바뀌었으면 다시 등록한다. 다시 등록하기 전에 에이전트 journal에 끝나지 않은 작업이 없는지 확인한다. 이전 노드는 철회하고, 이전 `agent/`는 `agent.retired-<ns>`로 이름만 바꾼다(삭제하지 않는다). 등록 토큰은 10분짜리 일회용이며 0600 파일로만 전달한다.
4. `codeye serve --session-ttl 168h --state-dir <state_dir>`을 setsid로 띄운다. 브라우저 세션은 7일이다.
   - 설정의 수신 필드가 있으면 `--tls-cert`·`--tls-key` 또는 `--plain-http`, 설정한 주소마다 `--public-origin`, `--local-listen`도 준다.
   - 상태 디렉터리는 경로로 등록, `GET /setup`, 플랫폼 GitHub 인증정보, 데이터 폴더 검사에 쓴다.
   - 환경은 PATH·HOME·LANG·TZ와 `CODEYE_DATABASE_URL`뿐이다.
   - `/api/v1/ready`를 30초까지 기다린다. 기록에 listen 주소와 argv를 남긴다.
   - 실행 중인 controller의 기록 argv가 설정에서 만든 argv와 다르면(예: `public_origins`를 바꿈) controller만 SIGTERM으로 멈추고(45초) 다시 띄운다. 에이전트는 그대로 두고 다시 붙는다.
5. `codeye agent`를 띄운다. 노드 heartbeat를 최대 120초 기다린다.
   - 에이전트에는 PATH·LANG과 HOME·XDG 설정·데이터 디렉터리를 전달한다. 워커는 분석별 임시 HOME을 쓰며 DB 인증정보를 받지 않는다.
   - 에이전트는 `--model-instance-config`의 서비스 설정에서 새 분석의 모델을 읽는다.
   - 프로젝트 분석 선택과 배정의 관리자 정책을 따르며 상태·백업 폴더와 겹치는 소스는 거부한다.
   - 이미 실행 중인 에이전트의 시작 인자가 바뀌면 drain하고, `stop.drain_timeout_seconds` 안에 끝났을 때 다시 띄운다. 시간이 지나면 에이전트가 진행 중인 작업을 끝낸 뒤 종료한다.
6. 실패하면 이 명령이 띄운 프로세스를 역순으로 SIGTERM하고 45초 기다린다. 끝나지 않은 프로세스의 기록은 지우지 않는다. 이 명령이 띄운 관리형 PostgreSQL은 다른 CODEYE 프로세스가 없으면 다시 멈춘다.

성공하면 새 로그인 링크를 `login-link`에 쓴다.

### up

`codeye up [PATH|GIT-URL]`은 start와 같은 순서를 밟은 뒤 로그인 링크를 출력하고 브라우저를 연다.

- **설정 파일.** 파일이 없으면 `schema_version`만 담아 만든다(디렉터리 0700, 파일 0600). 자신이 다루는 필드(새 source root, `database.postgres_bin_dir`)만 고친다. 기본값을 파일에 쓰지 않고 다른 필드와 순서를 보존한다.
- **Git 주소.** `://`가 있거나, 있는 경로가 아니고 `HOST/OWNER/REPO` 모양이면 Git 주소다.
  - `https://`만 받는다. 없으면 붙인다.
  - 호스트가 `git_hosts`에 없거나, 저장소 주소 모양이 아니거나, git을 찾지 못했으면 아무것도 쓰거나 띄우기 전에 종료 코드 2로 끝난다.
  - `…/tree/BRANCH`는 그 브랜치, 그 밖에는 기본 브랜치다.

1. `--postgres-bin-dir`가 설정과 다르면 `database.postgres_bin_dir`에 저장한다.
2. PATH를 절대 경로로 해석해 서비스 계정으로 열어 확인한다. 상태·백업 디렉터리와 겹치는 경로는 거부한다. 기존 root 매핑을 재사용하거나 DB에 새 경로를 기록한다.
3. Go toolchain이 설정에 없으면 PATH의 `go`(symlink를 푼 절대 경로)를 쓴다. 설정 파일에는 쓰지 않는다. start도 같다. 실행 중인 에이전트와 argv를 비교하기 전에 적용하므로 `up` 뒤의 `start`가 에이전트를 다시 띄우지 않는다.
4. start와 같다. 이미 실행 중이면 바뀐 것만 반영한다.
5. 프로젝트를 찾고, 없으면 등록한다. 이름은 폴더·저장소 이름, 분석 선택은 소스 종류의 기본값이다.
   - PATH가 있으면 그 root·상대 경로의 프로젝트를 찾는다.
   - Git 주소면 같은 provider와 저장소의 프로젝트를 찾는다. 대소문자, 끝의 `/`, `.git`은 무시한다.
   - 그 프로젝트의 마지막 run이 대기·실행 중(`queued`·`preparing`·`running`·`finalizing`)이면 그 run을 쓴다.
   - 끝났거나 취소 중이거나 `recovery_required`이면 새 run을 쓴다. 새 run은 전체 범위의 [열세 단계 분석](GUIDE.md#열세-단계)이고 소스는 `latest_at_acquire`다.
   - 설정의 root 경로가 없어졌으면 시작은 하고 그 root의 프로젝트는 분석할 수 없다고 알린다.
6. 일회용 로그인 링크(10분)를 발급해 출력한다.
   - PATH가 있으면 `&project=<ID>&run=<ID>`를 붙인다. 웹 앱은 이 깊은 링크에서 canonical UUID인 두 키만 남긴다.
   - `--no-open`이 없으면 브라우저로 연다. `$BROWSER`, WSL이면 `wslview`·`explorer.exe`, 그다음 `xdg-open` 가운데 PATH에 있는 첫 프로그램을 띄우고 기다리지 않는다. WSL은 `WSL_DISTRO_NAME` 또는 `/proc/sys/kernel/osrelease`의 `microsoft`로 알아본다. 열지 못해도 실패가 아니다.
   - 로컬 폴더를 분석 대상으로 줬으면 run을 대기열에 넣은 뒤 그 폴더의 언어를 읽는다. 언어는 소스 파일 확장자로 정하고 숨김·`vendor`·`node_modules`·`testdata` 폴더는 뺀다.
   - 도구가 없어 건너뛸 분석기를 언어별로 `These analyzers will be skipped …` 아래에 도구 이름과 한 줄 설치 안내로 보인다. 프로젝트에 없는 언어는 나오지 않는다. 도구 표는 `codeye tools`와 같다.
   - 폴더 읽기는 항목 20만 개와 3초로 제한한다. Git 주소를 줬을 때는 폴더가 없어 이 목록이 나오지 않는다. 도구는 설치하거나 내려받지 않는다.

`codeye open`은 controller가 실행 중일 때 6단계만 한다.

### stop

신호는 pidfd로 보낸다. pidfd를 연 뒤 그 프로세스의 시작 시각이 기록과 같은지 확인하고 `pidfd_send_signal`을 호출한다. 그래서 재사용된 pid의 다른 프로세스에는 신호가 가지 않는다. 강제 종료(SIGKILL)는 하지 않는다.

1. 에이전트에 SIGUSR1(drain)을 보낸다. 에이전트는 새 claim을 멈추고 유휴 워커를 정리한다. 실행 중인 attempt는 끝까지 수행해 결과를 보고한 뒤 스스로 종료한다(exit 0).
2. `stop.drain_timeout_seconds` 안에 끝나지 않으면 SIGTERM을 보낸다. 에이전트는 실행 중인 작업을 취소하고 하위 프로세스 정리를 확인한다. 그 attempt는 `failed`(`agent_shutdown`)로 끝나고 run도 `failed`다. 성공으로 바꾸지 않고 자동으로 다시 대기열에 넣지 않는다. 다시 분석하려면 새 run을 요청한다.
3. 에이전트가 끝나면 에이전트 journal을 읽어 정리를 판정한다(`agent_cleanup`: `confirmed`·`uncertain`). 그다음 controller에 SIGTERM을 보낸다.
4. 관리형 모드에서 에이전트와 controller가 모두 멈췄으면 `pg_ctl stop -m fast`로 PostgreSQL을 멈춘다. 하나라도 남았으면 PostgreSQL도 남긴다.
   - `pg_ctl stop -w`는 `postmaster.pid`가 사라지면 돌아오지만 postmaster 프로세스는 그 직후에야 끝날 수 있다. 그래서 멈추기 전에 `postmaster.pid`의 PID와 그 프로세스의 시작 시각을 읽어 두고, `pg_ctl`이 성공한 뒤 같은 PID·시작 시각의 프로세스가 사라질 때까지 최대 10초 기다린다.
   - PID를 다른 프로세스가 얻었으면(시작 시각이 다름) 사라진 것으로 보고 그 프로세스에는 신호를 보내지 않는다.
   - 기한 안에 사라지지 않으면 추가 신호 없이 `stop_failed`로 알리고 `notes`에 확인하지 못했다고 적는다.
   - JSON의 `database`는 `stopped`·`not_running`·`left_running`·`stop_failed`, external이면 `external`이다.
   - 멈추지 않았거나 멈춘 것을 확인하지 못하면 결과는 `failed`다.
5. 결과는 `stopped`, `not_running`, `recovery_required`, `failed` 중 하나다. 종료 코드 0은 `stopped`·`not_running`일 때뿐이다.
   - 에이전트가 `cancel_timeout_seconds` 뒤에도 실행 중이면 `recovery_required`다. 이때 controller는 남겨 정리 보고를 받을 수 있게 한다.
   - journal 판정이 `uncertain`이면 `recovery_required`다.
   - 이 노드의 attempt가 DB에서 아직 `leased`·`recovery_required`이면 `recovery_required`다.
   - controller가 멈추지 않으면 `failed`다.

controller는 SIGTERM을 받으면 이 순서로 멈춘다. 노드의 작업(1~2단계)에는 영향이 없다.

1. HTTP 수신을 먼저 멈춘다. 진행 중 요청은 최대 10초 기다린다.
2. 백그라운드 루프를 취소한다. lease sweep, 예약 evaluation과 자동 증감, 보고서 게시와 PR 댓글, 웹훅 처리, 프로젝트 삭제, 보존 정리다.
3. 루프가 모두 돌아올 때까지 기다린 뒤 DB 연결을 닫고 종료한다.

루프의 한 걸음은 `storeTimeout`(15초) 제한을 따른다. 취소 뒤 20초 안에 돌아오지 않는 루프는 이름과 함께 `shutdown not clean` 로그로 남고, `server stopped:` 오류와 종료 코드 1이 된다.

JSON 출력은 `outcome`, `processes[]`(`state_before`, `action`, `state_after`), `in_flight_at_stop`, `attempts_after_stop`, `agent_cleanup`, `database`, `notes`를 담는다. DB가 없으면 진행 중 작업을 읽지 못했다고 `notes`에 적는다.

### status

`status`는 다음을 보여 준다.

- 프로세스별 상태, controller `/ready`, DB 연결
- 관리형 PostgreSQL. JSON `database`의 `mode`, `postgres`(`running`·`stopped`·`not_initialized`·`unavailable`), `port`, `version`, `bin_dir`, `source`, `data_dir`
- 노드 ID와 heartbeat 신선도, 워커 상태별 수, 이 노드의 진행 중 attempt, 저장 영역

상태는 `running`·`stopped`·`degraded`이며 `degraded`면 종료 코드 1이다. 다른 start·stop이 lock을 쥐고 있으면 `operation_in_progress`를 보고하고 에이전트 lock은 확인하지 않는다. 그 밖의 필드는 이렇다.

- JSON에는 이 명령의 빌드와 실행 파일(`binary`: `version`, `executable`)이 있다. 실행 중인 프로세스마다 시작한 빌드와 실행 파일(`processes[].version`, `executable`)도 있다.
  - 빌드 식별은 버전·커밋과 실행 파일 내용의 SHA-256 앞 12자리다. 작업 트리가 바뀐 채 빌드했으면 커밋 뒤에 `-dirty`가 붙는다.
  - 그래서 같은 버전을 다시 빌드한 것도 구별한다. 같은 파일이면 같은 값이라 `up`이 현재 프로세스를 다시 시작하지 않는다.
- 이 명령과 다른 빌드나 경로면 `binary_changed`가 `true`이고 텍스트에 `differs from this codeye; codeye up restarts it`가 붙는다([배포판 업그레이드](#배포판-업그레이드)).
- `git_hosts`의 호스트마다 `github[]`가 붙는다. 토큰 값은 없다.
  - 상태: `configured`·`stored_unchecked`·`missing`·`unreadable`
  - 출처: `env NAME`·`file PATH`·`stored`·`administrator`(관리자가 웹에서 저장)
  - 사유, 그리고 관리자 저장 토큰을 다음 시작에 바꿀 설정 출처 `config_replaces_at_start`
- `tls_cert`를 설정했으면 `tls`가 붙는다. 인증서 파일의 만료일과 남은 날이고, 30일 미만이면 경고한다.
- `self_recovery`는 [사용자 서비스](#사용자-서비스)의 감시가 남긴 기록이다.
  - `recoveries[]`: 최근 자동 복구. 알아챈 시각 `noticed_at`, 멈춰 있던 것 `found`, unit 결과 `unit_result`, 동작 `action`, 결과 `outcome`, 다시 실행된 시각 `running_again_at`, 사유 `detail`이다.
  - `operator_stop`: 운영자 정지 표지. `gave_up`: 자동 복구를 멈춘 사실. `record_unreadable`: 기록을 읽지 못함.
  - 텍스트에는 최근 다섯 건이 `recovery` 줄로 나온다. 실패나 멈춤은 `WARNING`과 함께 나온다.
  - issue: 최신 복구가 실패했고 서비스가 지금 `running`이 아니면 `service_recovery_failed`, 멈췄으면 `service_recovery_stopped`, 기록을 읽지 못하면 `service_recovery_record_unreadable`이다.
- `upgrade`는 끝나지 않은 [`codeye upgrade`](#codeye-upgrade)가 있을 때만 나온다. 텍스트는 `upgrade WARNING` 줄이다.
  - `run/upgrade.json`의 단계가 `switching`·`started`·`left_stopped`이면 단계 `phase`, 그 시각 `updated_at`, 이전·새 실행 파일 `from`·`to`, 백업 세트 `backup_set`, 업그레이드 로그 `log`를 싣는다. issue `upgrade_unfinished`가 붙는다.
  - 단계가 `checks_failed`(새 판이 돌지만 뒤의 확인이 실패)면 실패한 확인 `failed_checks`와 issue `upgrade_checks_failed`가 붙는다.
  - 단계가 `restore_incomplete`(이전 판을 되살렸지만 unit과 감시가 지키는 것이 확인되지 않음)면 남은 문제 `problems`와 issue `upgrade_restore_incomplete`가 붙는다.
  - 기록의 이전 판이 controller·에이전트 모두로 다시 돌면(`previous_release_runs`) issue 없이 `upgrade:` 정보 줄로만 보인다. 실패 뒤 운영자가 이전 판을 다시 띄운 경우다. `restore_incomplete`면 issue가 붙는다. 다음 업그레이드는 어차피 처음부터 한다.
- DB에 닿으면 `retention`이 붙고 텍스트에는 `retention` 줄들이 나온다. 설정의 방식·주기·기준, 최근 controller 정리와 노드마다 최근 정리, 지울 차례를 기다리거나 실패한 파일 수, 진행 중·실패한 프로젝트 삭제 수다. [보존 정리](#보존-정리)
- 이 필드들은 다른 필드의 뜻을 바꾸지 않는다.

### 실행 보기

서비스 머신의 운영자는 브라우저 없이 실행과 보고서를 본다. 설치의 DB는 다른 운영자 명령과 같은 규칙으로 고른다. `--config`의 기본값은 `up`·`status`와 같은 설정 파일이고, `CODEYE_DATABASE_URL`이 있고 `--config`가 없으면 그 URL이다. 관리형 DB가 떠 있지 않으면 새로 띄우지 않고 `codeye start`를 안내한다. 운영자는 모든 프로젝트의 실행을 본다. 삭제한 프로젝트의 실행은 보이지 않는다.

```text
codeye run list [--project PROJECT_ID] [--limit 20] [--format text|json]   # 최신 실행부터, 최대 1000개
codeye run status RUN_ID [--format text|json]
codeye run report RUN_ID [--format markdown|html|json|sarif] [--output FILE] [--revision N] [--detail summary|full] [--include-code]
```

- `list`는 실행 ID·상태·프로젝트·생성 시각·최신 보고서 판본과 결론(`quality_verdict`)을 보인다. `--format json`은 `{"items":[…]}`다.
- `status`의 텍스트는 상태, 끝난 작업 수, 대기 사유, 보고서를 요약하고 `--format json`은 API의 `GET /runs/{id}`와 같은 문서다.
- `report`는 API의 `GET /runs/{id}/report`와 같은 경로(`httpapi.RenderReport`)로 내보낸다.
  - 저장된 본문의 해시와 schema 검증을 통과하지 못하면 아무것도 쓰지 않고 종료 코드 1이다.
  - 기본은 Markdown을 표준 출력으로 내며 코드 증거는 `--include-code`를 줄 때만 넣는다.
  - `--output`의 파일은 0600으로 새로 만들고 이미 있으면 덮어쓰지 않는다.
  - 내보내기는 끝까지 전달한 뒤(표준 출력으로 썼거나 파일을 만들었을 때) 감사 기록(`report.exported`)에 행위자 `operator_cli`로 남는다. 검증·렌더링에 실패했거나 `--output` 파일이 이미 있어 거부한 요청은 기록하지 않는다.
  - 파일을 쓴 뒤 기록에 실패하면 그 사실을 알리고 종료 코드 1이다(API의 내보내기는 본문을 보내기 전에 기록한다).
  - `--revision`을 생략하면 최신 판본이다.
- 종료 코드: 0 성공, 1 읽기 실패(없는 실행·프로젝트, 게시된 보고서 없음, 검증 실패, DB 사용 불가), 2 사용법 오류.

### 저장 보고서 확인

이 실행 파일이 저장된 모든 보고서 리비전을 API처럼 열 수 있는지 확인한다. 업그레이드 앞뒤에 쓴다([배포판 업그레이드](#배포판-업그레이드)). DB는 [실행 보기](#실행-보기)와 같은 규칙으로 고르고 관리형 DB를 새로 띄우지 않는다.

```text
codeye report verify [--config PATH] [--project PROJECT_ID] [--after REPORT_ID] [--limit N] [--failures 20] [--timeout 2h] [--revision-timeout 5m] [--strict-policy] [--format text|json]
```

- 리비전마다 JSON·Markdown·HTML(두 상세 수준)·SARIF를 코드 포함·미포함으로 모두 메모리에서 만들고 버린다.
  - 경로는 `codeye run report`·`GET /runs/{id}/report`와 같은 `httpapi.RenderReport`다. 저장 바이트의 SHA-256 대조, 엄격한 해석, [저장 리비전 검증](REPORT.md#생성할-때와-읽을-때의-검증), projection을 거친다.
  - 저장 본문을 읽는 다른 곳도 같은 `report.OpenStored`로 SHA-256을 먼저 대조한 뒤 읽는다. 비교, 추세, 발견 판정 기록, 이슈 만들기와 그 선점 확인, PR 댓글과 미리보기다.
  - 몇 필드만 읽는 건너뛰기 기준과 언어 목록도 대조를 먼저 한다.
- 읽기만 한다. ID 한 쪽(200개)과 본문 하나마다 읽기 전용 트랜잭션을 쓰고 보통의 읽기 외의 잠금을 잡지 않으므로 서비스가 도는 중에도 된다. 감사 행이나 확인 표시를 쓰지 않는다.
- **메모리와 시간.** 리비전은 하나씩 확인하고 내보내기 형식은 차례로 하나씩 만든다. 형식마다 API처럼 저장 바이트에서 다시 해석하고 결과는 다음 형식 전에 버린다.
  - 그래서 한 때 메모리에 있는 것은 본문 하나, 해석한 보고서 하나와 그 projection, 만든 내보내기 하나, ID 한 쪽, 실패·정책 목록이다. 목록은 생성기마다 `--failures`개까지다. 본문 크기의 몇 배이고 리비전 수에는 비례하지 않는다.
  - 발견 하나의 영향 문장만 키운 생성기 31 예시(저장 리비전 검증을 통과하는 문서)에서 측정한 값(이 개발 PC, 한 번 실행)은 아래와 같고, 영향 문장 크기에 선형이다.

  | 영향 문장 | 본문 | Markdown(전체) | HTML(전체) | SARIF | JSON(projection) | 해석·검증 |
  |---|---|---|---|---|---|---|
  | 1 KiB | 98 KB | 6.0 ms | 10.0 ms | 0.3 ms | 1.7 ms | 1.0 ms |
  | 10 KiB | 109 KB | 4.4 ms | 5.6 ms | 0.2 ms | 1.7 ms | 1.1 ms |
  | 100 KiB | 217 KB | 5.9 ms | 7.4 ms | 0.3 ms | 2.3 ms | 1.6 ms |
  | 1 MiB | 1.3 MB | 21.5 ms | 10.6 ms | 0.3 ms | 9.4 ms | 7.8 ms |
  | 4 MiB | 5.1 MB | 61.5 ms | 21.3 ms | 0.3 ms | 40.1 ms | 39.9 ms |

  - 새 보고서의 크기는 생성 때의 상한(분석기 산출물·발췌·모델 출력의 상한)이 묶는다. 이전 생성기가 쓴 리비전에는 저장 크기의 상한이 따로 없고(PostgreSQL 값 하나의 1 GB가 끝), 그 생성기의 입력 상한이 묶었을 뿐이다.
  - 그래서 리비전 하나의 확인(모든 형식과 내용 정책)에 시간 상한 `--revision-timeout`(기본 5분)을 둔다.
  - 넘으면 그 리비전은 `render_timeout`으로 실패하고 확인은 거기서 멈춘다. 결과는 `complete: false`이고 `stopped_at`과 `last_report_id`가 그 ID다. 종료 코드는 1이고 표준 오류에 `--after`로 이어 읽는 안내가 나온다.
  - 렌더러는 중간에 멈출 수 없으므로 끝나지 않은 확인 옆에서 다른 리비전을 더 읽지 않고, 프로세스는 결과를 쓰고 바로 끝난다.
  - 전체 시간은 `--timeout`(기본 2시간)이 DB 읽기에 건다.
- 순서는 보고서 ID 순이다. `--limit N`은 N개에서 멈추고 마지막 ID(`last_report_id`)를 알린다. `--after ID`는 그 다음부터 이어 읽는다. `--project`는 한 프로젝트만 본다. 삭제 중인 프로젝트의 리비전도 지워지기 전까지는 확인한다(확인 중에 지워진 것은 `gone`으로 센다).
- 출력은 ID·버전·수·이유 코드뿐이다. 보고서 내용, 소스 발췌, 인증정보, 검증 오류 문장은 넣지 않는다.
  - 텍스트는 생성기 버전마다 리비전·연 수·실패 수·이유를 보인다. 이어서 실패한 리비전의 보고서·실행 ID, 리비전, 생성기, 이유를 생성기마다 `--failures`개까지 보인다.
  - `--format json`은 [`schemas/report-verify.schema.json`](../schemas/report-verify.schema.json)이다. [예시](../examples/stored-report-verify.json)
  - 생성기 버전은 행의 `builder_version`에서 읽으므로 본문이 깨져도 묶인다.
- 이유 코드:
  - `digest_mismatch`: 바이트가 행의 SHA-256과 다르다. DB 밖에서 바이트가 바뀐 것이므로 백업에서 복원한다.
  - `not_a_report`: 보고서 문서로 해석되지 않는다.
  - `invalid`: 저장 리비전 검증 실패
  - `render_failed`: 검증은 통과했지만 한 형식의 렌더링이 실패했다. `format`에 그 형식이 있다.
  - `render_panic`: 렌더링이 멈췄다.
  - `render_timeout`: `--revision-timeout` 안에 확인이 끝나지 않았다. 확인도 거기서 멈춘다.
  - `invalid`와 `render_*`는 이 실행 파일이 그 리비전을 열지 못한다는 뜻이다. 업그레이드하기 전이면 업그레이드를 멈추고 리비전 ID와 함께 알린다. 업그레이드 전 실행 파일로도 실패하면 저장 자료 자체의 문제다.
- DB schema: 이 명령이 읽는 열은 `reports` 표를 만든 migration 0005의 것뿐이다. 그래서 이 실행 파일의 migration이 아직 적용되지 않은 DB(`outdated`, 업그레이드 전의 운영 DB나 복원한 사본)도 읽고, 텍스트에 그 사실을 적는다. 뒤 릴리스가 migration한 DB(`newer`), 적용 이력이 맞지 않는 DB(`inconsistent`), `reports` 표가 없는 DB는 읽지 않고 이유(`refused_because`)를 알린다.
- **오늘의 내용 정책.** 열리는 리비전마다 오늘의 생성 시 내용 정책을 한 번 더 돌린다: 비밀값 패턴(`record.Sensitive`)을 모델 문장과 인용한 값(문서 공백의 기본값)에, 자격증명 검사를 도구 메모와 보이는 소스 발췌에, 자격증명 파일 이름 검사를 발췌의 경로에.
  - 규칙으로 정한 값(요약, 종합 블록, 경로 분류 등)은 다시 계산하지 않는다.
  - 생성기 버전마다 오늘의 정책이면 거절됐을 리비전 수(`policy.refused`), 코드별 수, 처음 `--failures`개의 ID와 코드를 싣고, 맞은 글·경로·발췌는 싣지 않는다.
  - 코드:
    - `secret_in_text`(모델 문장이나 문서 공백의 기본값이 비밀값 패턴에 맞음)
    - `credential_in_tool_note`(도구 메모가 자격증명 검사에 걸림)
    - `credential_in_excerpt`(보이는 발췌가 발췌의 자격증명 검사에 걸림)
    - `credential_path`(발췌 경로가 자격증명 파일 이름이거나 자격증명 모양을 담음)
  - 이것은 정보일 뿐이다. 그 리비전은 게시될 때의 정책을 통과했고 지금도 열리며([A107](DECISIONS.md#보고서)), 기본 종료 코드는 바뀌지 않는다.
  - `--strict-policy`를 주면 그런 리비전이 하나라도 있을 때 종료 코드가 1이다.
- **정책에 걸린 리비전을 어떻게 하나.** 그 리비전은 계속 그 프로젝트의 구성원에게 열린다.
  - 코드 포함 보기·내보내기는 프로젝트 읽기 권한자에게만 열리고, 코드 미포함 내보내기는 모델 문장·발췌·도구 원문을 싣지 않는다([코드 미포함 내보내기](REPORT.md#코드-미포함-내보내기)).
  - 읽을 사람을 줄이려면 프로젝트 구성원을 정리한다(`DELETE /projects/{id}/members/{uid}`).
  - 리비전 하나나 run 하나만 지우는 기능은 없다. 보고서는 고칠 수 없고(`reports_immutable`), 보존 정리도 보고서를 지우지 않는다([보존 정리](#보존-정리)).
  - 저장된 보고서를 지우는 길은 프로젝트 삭제(`DELETE /projects/{id}`, 백그라운드 작업이 그 프로젝트의 보고서까지 지운다)뿐이다. 이전 백업에는 남는다.
  - 실제 비밀값이 원본 저장소에 있었다면 보고서와 별개로 그 값을 회전한다.
- 종료 코드는 운영 CLI의 셋이다.
  - 0: 모든 리비전이 열림. 읽은 것이 없어도 0이다. `--strict-policy`이면 내용 정책에 걸린 리비전도 없어야 한다.
  - 1: 하나 이상 실패, 읽는 중 DB 오류, DB에 닿지 못함, schema 때문에 거부(`outcome`이 `refused`이고 이유는 `refused_because`), `--strict-policy`의 정책 걸림
  - 2: 사용법 오류

### 프로세스 상태 일관성

`start`·`status`·`doctor --config`는 기록, 살아 있는 프로세스, 에이전트 상태 lock(`agent/agent.lock`), listen 주소를 대조한다.

| 문제 | 뜻 |
|---|---|
| `stale_record` | 기록의 프로세스가 끝났거나 pid가 재사용됐다(`exited`·`pid_reused`) |
| `agent_running_without_record` | 기록 없는 프로세스가 에이전트 lock을 쥐고 있다 |
| `listen_in_use_without_record` | 기록 없는 프로세스가 설정에 적은 listen 주소를 쓰고 있다(적지 않은 기본 주소는 검사하지 않는다) |
| `partially_running` | controller와 에이전트 중 하나만 실행 중이다 |
| `record_unreadable` | 기록이나 lock을 읽지 못했다 |

기록되지 않은 프로세스에는 어떤 명령도 신호를 보내지 않는다.

## 관리형 PostgreSQL

`database.mode`가 `managed`(기본)이면 CODEYE가 상태 디렉터리에 전용 PostgreSQL cluster를 만들고 띄운다. 코드는 [internal/instance/pgcluster.go](../internal/instance/pgcluster.go)다. PostgreSQL 서버 프로그램은 배포팩의 `postgres/`에 들어 있다. 설치 때 내려받지 않고, 설치된 PostgreSQL을 쓸 수도 있다([A130](DECISIONS.md)).

**프로그램 찾기.** PostgreSQL 14 이상의 `initdb`·`pg_ctl`·`postgres`·`pg_dump`·`pg_restore`가 같은 디렉터리에 있어야 한다. 설치된 PostgreSQL을 쓰려면 그 프로그램이 있는 디렉터리를 지정한다. Ubuntu에서는 `sudo apt install postgresql`로 설치한다. 지정은 `up --postgres-bin-dir`, `database.postgres_bin_dir`, 환경변수 `CODEYE_POSTGRES_BIN_DIR` 순으로 본다. 지정한 위치에 필요한 프로그램이 없으면 오류에 이유를 표시하고 다른 곳을 찾지 않는다. 지정이 없으면 이 순서로 찾는다.

1. 데이터 디렉터리가 이미 있으면 그 `PG_VERSION`과 같은 주 버전의 설치된 프로그램을 먼저 쓴다.
   - 찾는 곳은 PATH, `/usr/lib/postgresql/*/bin`, `/usr/pgsql-*/bin`, `/usr/local/pgsql/bin`이다.
   - 없으면 실행 파일 옆 `postgres/bin`의 번들이 같은 주 버전일 때 쓴다.
   - 둘 다 아니면 시작하지 않고 `database.postgres_bin_dir`로 그 주 버전의 프로그램을 지정하라는 오류를 낸다. 번들의 주 버전도 오류에 적는다.
2. 새 설치(데이터 디렉터리 없음)는 번들을 먼저 쓴다. 번들이 없거나 쓸 수 없으면 설치된 프로그램 가운데 가장 높은 주 버전을 고른다.
3. 실행 파일만 옮겨 놓아 `postgres/`가 옆에 없으면 번들 없이 설치된 프로그램만 찾는다. 아무것도 없으면 오류가 "배포팩의 `postgres/` 디렉터리가 실행 파일 옆에 없음"과 설치된 프로그램을 가리키는 방법을 알린다. 번들의 프로그램 일부가 없거나 실행되지 않으면 그 이유를 오류에 적는다.

- `database.mode: external`은 번들을 쓰지 않는다. `pg_dump`·`pg_restore`는 `database.postgres_bin_dir`에서만 찾는다.
- 번들은 OpenSSL 없이 만들어서 `sslmode=require` 같은 TLS 연결을 할 수 없다. 관리형 cluster는 `127.0.0.1`에서만 받으므로 TLS가 필요 없다.
- `status`의 `database.source`와 `doctor`의 `offline.postgres.source`는 어디서 찾았는지를 보인다. 값은 `--postgres-bin-dir`, `database.postgres_bin_dir`, `CODEYE_POSTGRES_BIN_DIR`, `PATH`, `system`, `bundled`다.

**번들.** `postgres/`는 PostgreSQL 소스(17.12)를 최소 구성으로 빌드한 것이다. 어느 디렉터리에 풀어도 동작하고 libc 밖의 공유 라이브러리가 필요 없다.

- 들어 있는 것: `initdb`·`pg_ctl`·`postgres`·`pg_dump`·`pg_restore`·`pg_isready`·`psql`, `libpq`, 확장 모듈, `share` 파일, 라이선스 고지(`postgres/licenses/`, 팩의 `THIRD_PARTY_NOTICES/postgres/`).
- 빌드는 glibc 2.28 계열 이미지(AlmaLinux 8, 다이제스트 고정)에서 한다.
- 실행 파일의 RUNPATH가 `$ORIGIN/../lib`다.
- ICU·readline·OpenSSL·libxml 등은 뺐다. zlib은 정적으로 연결했다.
- 번들은 [postgres-bundle 워크플로](../.github/workflows/postgres-bundle.yml)(`scripts/postgres_bundle_build.sh`)가 만들어 증명하고 GitHub 사전 릴리스로 게시한다.
- 배포팩은 그 게시본을 `scripts/postgres_bundle.json`에 고정한 SHA-256으로만 받고 다시 빌드하지 않는다. 이미지의 패키지 버전을 고정하지 않아, 같은 소스를 다시 빌드한 결과가 바이트까지 같다는 보장이 없기 때문이다.

한계:

- 로케일은 `C`만 쓴다(CODEYE의 cluster와 같다).
- TLS·ICU 정렬·XML·확장(contrib)은 없다.

**데이터와 포트.**

- CODEYE는 `<state_dir>/postgres/data`에 UTF-8 cluster와 전용 DB를 만들고 인증 비밀번호를 `postgres/password`(0600)에 저장한다.
- 다시 시작할 때 데이터와 프로그램의 주 버전이 달라졌다면 이전 버전의 프로그램을 지정한다.
- PostgreSQL을 올리려면 이전 버전에서 백업하고 새 `state_dir`에 복원한다.
- 수신 주소는 `127.0.0.1`이다. 이전 포트나 55432부터 첫 빈 포트를 쓴다.
- 문제는 `<state_dir>/logs/postgres.log`에서 확인한다.

**환경.** PostgreSQL 프로그램은 `LC_ALL=C`, `LANG=C`, 프로그램 디렉터리와 `/usr/bin:/bin`의 PATH만 받는다. 셸의 `PG*` 변수와 `CODEYE_DATABASE_URL`은 이 모드의 모든 서비스 명령이 프로세스에서 지우고 `note: ignoring … from the environment`로 알린다. 저장 계층의 fail closed 규칙은 그대로다.

**명령별 동작.**

| 명령 | 관리형 PostgreSQL |
|---|---|
| `up`, `start` | 없으면 초기화, 멈춰 있으면 시작, DB가 없으면 생성, schema 맞춤 |
| `stop` | controller와 에이전트가 모두 멈춘 뒤 `pg_ctl stop -m fast` |
| `status`, `open` | 실행 중이면 연결한다. 시작하지 않는다 |
| `backup` | 멈춰 있으면 띄워 백업하고 다시 멈춘다. `pg_dump`는 cluster의 프로그램이다 |
| `restore` | 새 `state_dir`에 cluster와 빈 DB를 만들고 복원한다. 띄운 PostgreSQL은 끝나면 멈춘다 |
| `doctor --config` | 실행 중이면 그 cluster를 진단한다. 시작하지 않는다 |

## 외부 PostgreSQL

기존 서버를 쓰려면 CODEYE 전용의 빈 DB와 schema owner 계정을 준비한다. 서비스 설정의 `database.mode`를 `external`로 바꾸고, 백업·복원에 사용할 `pg_dump`·`pg_restore`의 절대 디렉터리를 `database.postgres_bin_dir`로 지정한다. 데이터베이스 URL은 저장소 바깥의 읽기 제한 파일에 두고, 서비스 명령을 실행하는 셸에서 `CODEYE_DATABASE_URL`로 전달한다.

```sh
export CODEYE_DATABASE_URL="$(cat ~/.config/codeye/database-url)"
codeye migrate
codeye up
```

연결 예는 `postgresql://USER:PASSWORD@127.0.0.1:5432/DBNAME?sslmode=disable`이다. loopback 밖에서는 `sslmode`를 생략해 기본 `verify-full`을 쓴다. `PG*` 변수는 연결을 열기 전에 셸에서 제거한다. 이후 schema 갱신은 백업 후 `codeye migrate`로 적용한다.

## 배포판 업그레이드

새 배포판을 이전 배포판과 다른 디렉터리에 풀고 그 디렉터리에서 `codeye upgrade`를 실행한다.

- 바꾸기 전에 모두 확인하고, 이전 실행 파일로 백업한다.
- 이전 판을 멈추고 새 판을 시작한다. 사용자 unit이 있으면 unit으로 시작한다.
- 결과를 확인한다. 아무것도 지우지 않는다.
- 묶음과 그 안의 파일 확인은 묶음의 `INSTALL.md`를 따른다.
- 이 명령이 거부하는 경우(외부 PostgreSQL 등)는 [손으로 올리기](#손으로-올리기)를 따른다.

```sh
tar xzf codeye-VERSION-linux-amd64.tar.gz -C /절대/경로/배포판들
cd /절대/경로/배포판들/codeye-VERSION-linux-amd64
./codeye upgrade --dry-run   # 확인과 계획만, 아무것도 바꾸지 않는다
./codeye upgrade
```

**판마다의 DB migration**(`codeye version --json`의 `migrations`)과 올릴 때 읽을 절이다. 이전 판에서 올릴 때는 그 판부터 위로 모든 절을 함께 확인한다. 두 판의 수가 다르면 그 사이의 migration이 적용된다.

| 판 | migration | 이 판에서 올릴 때 |
|---|---|---|
| v0.2.11 | 28 | [v0.2.11에서 올릴 때](#v0211에서-올릴-때) |
| v0.2.10 | 26 | [v0.2.10에서 올릴 때](#v0210에서-올릴-때) |
| v0.2.9 | 26 | [v0.2.9에서 올릴 때](#v029에서-올릴-때) |
| v0.2.8 | 26 | [v0.2.8에서 올릴 때](#v028에서-올릴-때) |
| v0.2.7 | 26 | [v0.2.7에서 올릴 때](#v027에서-올릴-때) |
| v0.2.6 | 26 | [v0.2.6에서 올릴 때](#v026에서-올릴-때) |
| v0.2.5 | 26 | [v0.2.5에서 올릴 때](#v025에서-올릴-때) |
| v0.2.4 | 26 | [v0.2.4에서 올릴 때](#v024에서-올릴-때) |
| v0.2.3 | 26 | [v0.2.3에서 올릴 때](#v023에서-올릴-때) |
| v0.2.2 | 24 | [v0.2.2에서 올릴 때](#v022에서-올릴-때) |
| v0.2.1 | 24 | [v0.2.1에서 올릴 때](#v021에서-올릴-때) |
| v0.2.0 | 23 | [v0.2.0에서 올릴 때](#v020에서-올릴-때) |
| v0.1.0~v0.1.3 | 16 | [v0.1.3에서 올릴 때](#v013에서-올릴-때) |

같은 설정·상태 디렉터리로 시작하면 계정, 프로젝트, 게시된 보고서와 기존 도구 경로를 이어서 사용한다.

기존 설치에서 쓰던 Linux 계정으로 작업한다. 같은 설정 파일, `state_dir`와 DB를 사용하면 기존 웹 계정·프로젝트·실행·보고서를 열 수 있다. 기본 경로를 썼다면 `HOME`, `XDG_CONFIG_HOME`, `XDG_STATE_HOME` 값도 기존 실행 환경과 맞춘다. `state_dir`에 관리형 PostgreSQL 데이터와 산출물이 있으므로 배포판을 푸는 위치와 구분한다. 외부 PostgreSQL은 기존 연결 설정 `CODEYE_DATABASE_URL`을 사용한다. [서비스 설정 파일](#서비스-설정-파일) · [상태 디렉터리](#상태-디렉터리)

### codeye upgrade

```text
codeye upgrade [--config PATH] [--name codeye] [--dry-run | --accept-checks] [--format text|json]
```

새 배포판의 실행 파일로 실행한다. Linux에서만 동작한다. 결정은 [A137](DECISIONS.md)에 있다.

- **찾는 서비스.**
  - `--name`(기본 `codeye`)의 사용자 unit `~/.config/systemd/user/<name>.service`가 CODEYE가 쓴 것이면 그 unit의 실행 파일·`--config`·PATH를 읽는다.
  - `--config`를 주지 않으면 unit의 설정을 쓰고, unit이 없으면 기본 설정 경로를 쓴다. 주어진 `--config`가 unit의 설정과 다르면 다른 설치의 unit이므로 멈춘다.
  - unit이 없으면 기록된 controller·에이전트의 실행 파일(`codeye status`의 `executable`)이 이전 판이다.
  - 이미 이 실행 파일과 빌드로 돌면 올릴 것이 없다고 하고 3으로 끝난다. 서비스가 돌고 있지 않으면 이전 판으로 시작한 뒤 다시 실행하라고 한다.
  - `database.mode: external`은 거부한다. schema 갱신을 운영자가 `codeye migrate`로 하므로 손 절차를 쓴다.
- **순서.**

  | 단계 | 하는 일 | 실패하면 |
  |---|---|---|
  | 확인 | 실행 파일 옆 `SHA256SUMS`의 모든 파일(없으면 확인하지 않았다고 적는다), 이 배포판으로 설정 읽기, 설정의 `web_dir`·`database.postgres_bin_dir`가 이전 배포판 안을 가리키지 않음, DB schema가 이 배포판보다 새롭지 않음, 진행 중인 작업 없음(에이전트의 노드 id가 없거나 읽을 수 없으면 이유와 함께 `not_checked`), 저장된 보고서를 모두 엶([저장 보고서 확인](#저장-보고서-확인)과 같은 확인, 읽기만), 감시 잠금(돌고 있는 감시는 60초까지 기다린다) | 서비스를 그대로 두고 4 |
  | 백업 | `<backup_dir>/codeye-upgrade-<UTC>/backup`에 이전 실행 파일의 `codeye backup`, 옆에 `config/`(설정 사본)과 `systemd/`(unit 사본). 이전 실행 파일이 없으면 이 실행 파일로 백업하고 알린다(그 세트는 업그레이드 전 schema를 담고 이 배포판이나 더 새 배포판으로 복원한다). 새 배포판을 이전 배포판 위에 풀어 같은 경로가 다른 빌드가 된 경우도 이전 실행 파일이 없는 것으로 다룬다. 백업 명령의 종료 코드만 믿지 않는다: 세트와 manifest가 있고 `codeye restore`가 복원 전에 하는 검사(`backup.Verify`: manifest, dump와 산출물 목록, 모든 산출물 내용의 sha256)를 통과해야 한다. 그다음 표마다 행 수를 센다 | 서비스를 그대로 두고 4 |
  | 진행 기록 | `<state_dir>/run/upgrade.json`(0600)에 이전·새 실행 파일, 백업 경로와 시각, 감시 timer의 그때 상태, 바꾸기 전 schema와 행 수, 단계 `prepared`. 첫 정지 직전에 단계가 `switching`이 된다. 단계별 줄은 `<업그레이드 디렉터리>/logs/upgrade.log`에도 남는다. `switching`을 쓰지 못하면 아무것도 멈추지 않는다 | 4 |
  | 멈추기 | unit이 있으면 `systemctl --user stop <name>`(이전 실행 파일의 `codeye stop`). 그 뒤 unit을 다시 읽어 아직 active 쪽이면 한 번 더 멈춘다. 그래도 도는 프로세스가 있거나 unit이 없으면 이전 실행 파일의 `codeye stop`. 관리형 PostgreSQL은 `postmaster.pid`의 pid가 postgres로 살아 있지 않다는 것이 확실할 때만 멈춘 것으로 본다 | 아래 실패 처리, 5 |
  | unit 쓰기 | unit이 있으면 `service install`과 같은 세 파일을 새 실행 파일로 쓴다. PATH와 설정 경로는 이전 unit의 것을 그대로 써 본 unit은 실행 파일 경로만 바뀐다(감시가 없던 판의 unit에는 `ExecReload`·`OOMPolicy` 줄과 감시 짝이 더해진다). daemon-reload. 본 unit은 파일을 제자리에 쓰므로 enable 상태가 그대로다(업그레이드가 enable하지 않는다). 감시 timer는 이전 설치에 없었을 때만 `enable --now`하고, 있었으면 그 상태(꺼 두었으면 꺼진 채)로 둔다. 출력이 한 일을 적는다 | 아래 실패 처리, 5 |
  | 시작 | unit이 있으면 `systemctl --user start <name>`, 없으면 새 실행 파일의 `codeye start`(`up`이 아니다). 관리형 DB면 새 `start`가 migration 전 사본을 쓰고 schema를 올린다([관리형 PostgreSQL](#관리형-postgresql)) | 아래 실패 처리, 5 |
  | 뒤의 확인 | controller·에이전트가 새 실행 파일과 빌드로 돎, PostgreSQL이 돎, schema `current`, 저장된 보고서를 모두 엶, 센 표마다 행 수가 줄지 않음(늘어난 것은 그 사이의 사용·예약으로 알리기만 한다), 서비스 주소가 답함, 서비스가 쓰는 PostgreSQL 프로그램(`database.source`와 디렉터리, 실행 중인 postmaster의 실행 파일), 이 사용자의 프로세스 가운데 이전 배포판 디렉터리의 실행 파일로 도는 것(PostgreSQL 포함), unit이 있으면 unit의 실행 파일과 감시 timer `active`(운영자가 꺼 둔 timer는 그대로인 것을 알리고 통과). 행 수가 준 표는 표마다 앞 → 뒤 수와 새 판이 돌고 있다는 것, 사용자의 삭제나 다른 운영 명령도 수를 줄인다는 것을 적어 실패로 알린다(백업과 비교해 판단한다) | 새 판은 돈 채 5, 기록 `checks_failed` |

- **실패 처리.** 새 판이 시작하지 않으면 schema가 올라갔는지를 DB에서 정하고, 그에 따라 이전 판을 다시 띄우거나 멈춰 둔다.
  - 바꾸기 전 schema가 이미 최신이면 올라가지 않은 것으로 본다. schema를 읽지 못하면 올라간 것으로 본다.
  - 올라가지 않았고 이전 실행 파일이 있으면 남은 것을 멈춘다. 백업해 둔 unit 파일을 제자리에 다시 쓰고 이전 판을 다시 시작한다. 이전 설치에 감시가 없었으면 새 timer를 끄고 파일은 남긴다.
  - 올라갔으면 이전 실행 파일은 새 schema에서 시작하지 않는다. 그래서 이전 판을 띄우지 않고 서비스를 `codeye stop`으로 멈춰 둔다. 운영자 정지 표지가 남아 감시도 다시 띄우지 않는다.
  - schema를 읽지 못해 올라간 것으로 본 경우에는 이전 판의 시작 명령을 먼저 해 보라고 함께 적는다. 올라갔으면 `database schema is newer`로 거부하고, 그때 백업을 복원한다.
  - 출력이 그 상태(`state`: `running_old`, `stopped` 등)와 할 일(원인을 고친 뒤 다시 실행, 또는 백업 복원)을 알린다.
- **멈추기의 문제.** 이전 판이 다 멈추지 않거나 깨끗하게 멈추지 않으면 새 판을 시작하지 않는다.
  - **이전 판이 그대로 돌 때**(그 사이 들어온 작업 등): unit을 쓰거나 새 판을 시작하지 않는다.
    - 그 `codeye stop`이 남긴 운영자 정지 표지와 `inactive`·`failed`가 된 unit 때문에 감시가 이전 판을 지켜 주지 않게 된다.
    - 그래서 이전 판의 시작을 한 번 불러 표지를 지우고 unit을 `active`로 되돌린 뒤 그것을 확인한다. unit이면 아직 이전 판의 unit을 `systemctl --user start`하고, 아니면 이전 실행 파일의 `codeye start`를 부른다.
    - 모두 확인되면 기록은 `restored`다. 확인되지 않으면 `rollback` 단계를 실패로 알리고 할 일을 적는다. 기록은 `restore_incomplete`가 되고 `codeye status`가 issue `upgrade_restore_incomplete`로 알린다.
    - unit으로 띄운 서비스의 프로세스는 unit의 cgroup에 있어 `systemctl stop` 뒤에 남지 않는다. 그래서 이 경우는 unit 없는 설치나 unit 밖에서 띄운 서비스에서 일어난다.
  - **프로세스는 다 멈췄지만 문제가 남았을 때**: 새 판을 그 위에 시작하지 않고 멈춘 채 5로 끝난다(`left_stopped`).
    - 문제는 `codeye stop`이 0이 아니게 끝난 것(로그의 `outcome:`, 예: `recovery_required`), unit이 ExecStop의 실패로 `failed`가 된 것, unit이 active로 남은 것이다.
    - 첫 정지가 일부를 남기고 문제를 알렸다가 되돌리기의 정지가 나머지를 멈춘 경우에도 그 문제를 가져간다. 그래서 이전 판도 다시 시작하지 않는다.
  - **정리하는 법**은 출력의 `next`가 적는다.
    1. 정지 출력에서 attempt와 run을 찾는다. unit이면 `journalctl --user -u <name>`과 업그레이드 디렉터리의 `logs/stop.log`에 있다.
    2. `recovery_required`로 남은 run마다 그 노드에 프로세스가 남지 않은 것을 확인한다.
    3. 이전 실행 파일의 `codeye run recover --id RUN_ID --confirm-cleanup --config <설정>`을 실행한다. 멈춘 DB를 그 명령을 위해 띄운다.
    4. 같은 명령을 다시 실행하면 새 판을 시작한다.
- **끊김과 중단.** 터미널이나 SSH가 끊겨도 계속되고, 첫 정지부터는 Ctrl-C로도 멈추지 않는다.
  - 실행 내내 SIGHUP과 SIGPIPE를 무시한다.
  - 하위 명령(`codeye`, `systemctl`, PostgreSQL 프로그램)은 각자의 프로세스 그룹에서 돌아 Ctrl-C를 직접 받지 않는다.
  - 첫 정지 전의 Ctrl-C나 SIGTERM은 서비스를 바꾸지 않고 4로 끝난다. 검사한 백업과 `prepared` 기록은 남는다. 다음 실행은 새 확인과 새 백업으로 처음부터 한다.
  - 첫 정지부터는 중단해도 멈추지 않는다. stderr에 한 번 알리고 바꾸기와 뒤의 확인(또는 되돌리기)을 끝까지 한다.
  - SIGKILL이나 전원 끊김으로 끝나면 `codeye status`가 `upgrade` 항목과 issue `upgrade_unfinished`(단계와 그 시각)로 알린다. 같은 명령을 다시 실행하면 이어서 한다.
- **되돌리기.** 업그레이드는 데이터를 스스로 되돌리지 않는다. 업그레이드 전 상태로 되돌리려면 서비스를 멈추고, 새 빈 `state_dir`를 가리키는 설정으로 이전 실행 파일의 `codeye restore --from <백업 세트>`를 실행한 뒤 그 설정으로 이전 판을 시작한다([복원 실행](#복원-실행)). 업그레이드 뒤에 생긴 실행·보고서·판정·계정 변경은 잃는다. 출력의 `next`가 정확한 명령을 적는다.
- **다시 실행.** 같은 명령을 다시 실행하면 진행 기록을 보고 이어 하거나 처음부터 한다. 이어 할 때는 기록이 얼마나 오래되었는지와 백업 시각을 출력한다.
  - **이어 하는 경우.** 진행 기록이 이 실행 파일을 가리키고 끝나지 않았을 때다(`switching`·`started`·`left_stopped`). 감시 잠금을 먼저 잡고 지금 상태에서 이어 한다.
    - 새 판이 돌면 뒤의 확인만 한다. 일부만 돌면 멈추기부터 한다.
    - 아무것도 돌지 않으면 서비스를 건드리기 전에 읽기만 하는 확인을 다시 한다. `SHA256SUMS`, 관리형 DB를 잠깐 띄워 schema가 새롭지 않음, 이 노드에 `recovery_required`를 포함해 끝나지 않은 attempt가 없음, 저장 보고서를 모두 엶이다. 실패하면 아무것도 바꾸지 않고 4로 끝난다.
    - 기록의 백업이 6시간보다 오래되었으면 새로 백업하고(업그레이드 디렉터리의 `backup-<UTC>`) 행을 다시 센 뒤 이어 한다. 기록 뒤에 서비스가 돌았을 수 있을 때(운영자 정지 표지가 없거나 기록보다 뒤의 것)도 같다.
    - schema가 이미 올라갔으면 이전 판이 그 DB로 돌 수 없었다. 그래서 기록의 백업을 그대로 둔다.
    - 손으로 `codeye stop`을 해 `active (exited)`로 남은 unit은 먼저 멈춘 뒤 시작한다.
  - **처음부터 하는 경우.**
    - 이전 판이 그대로 다 돌고 있으면 아무것도 바뀌지 않았으므로 처음부터 하며 새 백업을 만든다.
    - `prepared` 기록(서비스를 건드리기 전에 끝난 실행), 끝난 기록(`finished`·`restored`), 기록이 없음일 때도 처음부터 한다.
  - **다른 배포판의 끝나지 않은 기록.** 서비스가 돌지 않을 때 이 배포판이 이어받는다. 예: X로 올리다 멈춰 둔 뒤 X+1을 풀어 실행한 경우다.
    - 감시 잠금을 잡은 뒤 위의 확인을 한다. schema가 이 배포판보다 새로우면 아무것도 바꾸지 않고 4로 끝난다.
    - 기록의 백업을 되돌리는 길로 둔 채 이 배포판을 시작한다.
    - 서비스가 돌고 있으면 처음부터 한다.
    - `--dry-run`은 이때 schema를 읽으려고 DB를 띄우지 않는다.
- **뒤의 확인이 실패한 업그레이드.** 새 판은 돌고 기록은 `checks_failed`다. `codeye status`가 issue `upgrade_checks_failed`와 `upgrade WARNING` 줄로 알린다.
  - 같은 명령을 다시 실행하면 확인만 되풀이한다.
  - 줄어든 행 수처럼 다시 해도 같은 결과가 나오는 확인은 백업과 비교해 판단한 뒤 `codeye upgrade --accept-checks`로 끝낸다.
  - `--accept-checks`는 이 배포판이 돌고 기록이 이 배포판의 `checks_failed`일 때만 기록을 `finished`로 바꾼다. 다른 것은 바꾸지 않는다. `--dry-run`과 함께 쓸 수 없다.
  - 기록은 실패한 확인의 이름을 갖는다. 받아들일 때와 `codeye status`가 그 이름을 보인다.
  - 받아들이는 것은 운영자가 판단할 수 있는 확인이다. 행 수, 주소, PostgreSQL 프로그램, 이전 배포판 디렉터리의 프로세스, 감시 timer다.
  - 다음이 실패에 들어 있으면 거부한다. 원인을 고치거나 백업을 복원한다.
    - `schema`: schema가 `current`가 아님
    - `reports_after`: 저장 보고서를 열지 못함
    - `record`: 기록을 쓰지 못함
- **환경.** 이 명령이 부르는 `codeye backup`·`stop`·`start`는 아래 변수만 받는다.
  - `HOME`, `USER`, `LOGNAME`, `LANG`, `TZ`, `TMPDIR`, `XDG_*` 디렉터리 변수
  - 프록시와 CA 변수: `HTTP_PROXY`·`HTTPS_PROXY`·`NO_PROXY`와 소문자 `http_proxy`·`https_proxy`·`no_proxy`, `SSL_CERT_FILE`·`SSL_CERT_DIR`. 셸에서 띄운 서비스가 Git과 모델 연결에 쓰던 것이다.
  - PATH: unit이 있으면 unit의 PATH, 없으면 실행한 셸의 PATH

  셸에 있는 모델 키·Git 토큰·`CODEYE_DATABASE_URL`·`PG*`는 넘기지 않는다. 그래서 업그레이드 중에 키가 저장되지 않는다(`start`도 환경의 모델 키를 저장한다). `github.token_env`로만 토큰을 주던 설치는 unit으로 띄울 때처럼 시작 출력이 `token_env_empty`를 알리고 저장된 인증정보가 남는다.
- **감시와의 관계.** 업그레이드는 확인부터 끝까지 감시 잠금(`run/service-watch.lock`)을 쥔다. 그동안 timer가 돌린 감시는 `service watch: another watch is running` 한 줄을 출력하고 0으로 끝나므로 이전 판을 다시 띄우지도, 복구를 기록하지도 않는다. 업그레이드 프로세스가 끝나면(끊겨도) 잠금이 풀린다. 끝에 서비스를 멈춰 둘 때는 `codeye stop`의 운영자 정지 표지가 남는다. [자동 복구](#자동-복구)
- **출력.** 텍스트는 단계마다 한 줄과 요약(이전 → 새 판, schema 앞 → 뒤, 백업 경로, PostgreSQL 프로그램, 감시 timer, 이전 배포판 디렉터리를 더 쓰지 않는지, 서비스 상태, 다음 할 일)이다. `--format json`은 `schemas/upgrade.schema.json`이고 예시는 `examples/upgrade.json`이다.
- **종료 코드.** 0 올림(결과 `upgraded`, `--dry-run`이면 확인이 모두 통과), 2 사용법, 3 올릴 것이 없음, 4 바꾸기 전에 멈춤(서비스는 그대로), 5 바꾼 뒤에 실패.
- **이전 배포판 디렉터리.** 뒤의 확인이 그 디렉터리에서 도는 이 사용자의 프로세스가 없다고 하면 서비스는 더 쓰지 않는다. 지우는 것은 운영자가 하며, 백업의 되돌리기에 이전 실행 파일이 필요하므로 그 백업이 필요 없을 때 지운다.
- **시험.** [시험](TESTING.md)의 TC-1150~TC-1169다.

### 손으로 올리기

`codeye upgrade`가 거부하는 설치(외부 PostgreSQL 등)나 단계를 직접 하려는 운영자를 위한 절차다.

1. 머신의 OS와 CPU에 맞는 새 묶음과 SHA-256 검증 파일을 받아 기존 배포판과 다른 디렉터리에 푼다. 묶음의 `INSTALL.md`에 따라 압축 파일과 내용물을 확인한다. 이전 배포판의 실행 파일과 웹 파일은 복구에 쓸 수 있게 보관한다.
2. 경로를 자신의 설치에 맞게 지정하고 이전 배포판으로 상태를 확인한 뒤 백업한다. 정지(`stop`)는 선택이다. 정지한 뒤 백업하면 실행 중이던 run이 `recovery_required`로 남지 않는다. 정지하면 종료 코드 0과 `stopped` 또는 `not_running`을 확인하고, `recovery_required`나 `failed`면 문제를 먼저 해결한다. `backup`이 출력한 백업 세트 경로를 기록하고 설정 파일도 접근이 제한된 곳에 별도로 보관한다. [장애 대응](#장애-대응-runbook) · [백업과 복원](#백업과-복원)

   ```sh
   old=/절대/경로/이전-배포판
   new=/절대/경로/새-배포판
   config=/절대/경로/config.json
   "$old/codeye" status --config "$config" --format json
   "$old/codeye" stop --config "$config" --format json   # 선택
   "$old/codeye" backup --config "$config"
   ```

   백업한 뒤 새 실행 파일이 저장된 보고서를 모두 여는지 업그레이드 전에 확인한다. [저장 보고서 확인](#저장-보고서-확인)
   - 읽기만 하므로 운영 중인 DB에 그대로 써도 된다. 새 배포판의 migration이 더 있으면 schema는 `outdated`로 나온다.
   - 관리형 DB는 떠 있어야 한다. 서비스를 정지했다면 이전 배포판으로 `start`한 뒤 실행한다.
   - 운영 DB를 건드리고 싶지 않으면 백업 세트를 다른 `state_dir`(외부 DB면 빈 전용 DB)에 복원해 그 사본에 실행한다. [복원 실행](#복원-실행)
   - 종료 코드가 0이 아니면 업그레이드를 멈추고 실패한 리비전 ID와 이유 코드를 알린다.

   ```sh
   "$new/codeye" report verify --config "$config"
   ```

3. 설정과 파일을 새 배포판에 맞춘다. [플랫폼 GitHub 계정](GITHUB.md#플랫폼-github-계정) · [오프라인 모드](#오프라인-모드)
   - `web_dir`를 지정했다면 같은 설정 파일에서 새 배포판의 `web/dist` 절대 경로를 가리키게 한다. 필드를 생략한 설치는 새 실행 파일 옆의 `web/dist`를 찾는다.
   - 플랫폼 GitHub를 사용하면 시작 환경에 이전과 같은 `github.token_env` 변수를 전달하거나 `github.token_file`의 파일을 그대로 둔다. 시작할 때 이 값으로 GitHub 인증 파일을 다시 쓰기 때문이다.
   - 값이 없으면 저장된 인증정보가 남는다. 관리자가 웹에서 저장한 토큰은 설정이 토큰을 주지 않는 한 `GET /user`로 확인한 뒤 남는다.
   - 모델 인증 파일, TLS 파일, CA, 웹훅 secret도 사용 중인 경로에 둔다. 오프라인 설정은 기존 설정 파일에서 이어진다.
4. DB schema를 맞춘다. [관리형 PostgreSQL](#관리형-postgresql) · [외부 PostgreSQL](#외부-postgresql)
   - 관리형 PostgreSQL은 기존 cluster의 주 버전과 맞는 서버 프로그램을 계속 쓴다. CODEYE의 DB schema가 뒤처졌으면 새 `up` 또는 `start`가 dump를 만든 뒤 schema를 갱신한다.
   - 두 배포판의 migration 번호가 같고 DB의 적용 이력이 일치하면 그대로 시작한다.
   - external 모드에서 schema 갱신이 필요하면 정상 백업을 확인한 뒤 같은 `CODEYE_DATABASE_URL`로 `"$new/codeye" migrate`를 먼저 실행한다.
5. 새 배포판으로 기존 설정을 열고 상태를 확인한다.
   - 아래 `up`에는 프로젝트 경로를 넘기지 않는다. 시작 시 모델 확인 요청을 생략하려면 `--no-probe`를 함께 준다.
   - 정지하지 않은 서비스에서 `up`·`start`를 실행해도 된다.
   - 실행 중인 controller·에이전트의 실행 파일 경로나 빌드(`status`의 `version`·`binary`)가 새 실행 파일과 다르면 에이전트는 진행 중인 작업을 끝낸 뒤 새 실행 파일로 다시 시작한다. 기다리는 시간은 최대 `stop.drain_timeout_seconds`다. controller도 새로 시작한다. 구성이 바뀐 경우와 같은 경로다.

   ```sh
   "$new/codeye" up --config "$config" --no-open &&
     "$new/codeye" status --config "$config" --format json
   ```

   systemd 사용자 unit으로 운영하면 unit에 실행 파일 절대 경로가 저장된다. [사용자 서비스](#사용자-서비스)
   - `"$new/codeye" service install --config "$config"`가 기존 unit을 새 경로로 갱신한다. 이전 unit이 다른 실행 파일을 가리켰으면 경고한다.
   - 그다음 `systemctl --user restart codeye`를 실행한다.
   - 다른 unit 이름을 쓰는 설치는 같은 이름을 `--name`과 systemctl 명령에 지정한다.
6. `status`에서 controller·에이전트·DB가 정상인지 확인한다. `"$new/codeye" report verify --config "$config"`를 다시 실행해 migration 뒤에도 저장된 모든 리비전이 열리는지(schema `current`, 종료 코드 0) 확인한다. 이전에 쓰던 서비스 주소에서 기존 웹 계정으로 로그인해 같은 프로젝트와 보고서를 연다. 관리자용 링크는 `up` 출력에서 받거나 `"$new/codeye" open --config "$config" --no-open`으로 새로 발급한다.

복구가 필요하면 새 서비스를 정지하고 준비해 둔 배포판·설정 사본과 백업 세트를 사용한다. 변경 전 상태로 복구할 때는 백업 당시의 바이너리로 새 `state_dir`에 세트를 복원한다. 외부 PostgreSQL은 빈 전용 DB도 준비한다. 새 schema를 적용한 DB에서는 이전 바이너리가 시작하지 않는다(schema `newer`). 자동 migration 전의 dump는 DB만 담으므로 DB와 보고서 산출물을 함께 복원할 때는 `codeye backup`으로 만든 전체 세트를 쓴다. [백업과 복원](#백업과-복원)

### v0.2.11에서 올릴 때

v0.2.11에서 v0.3.0으로 올릴 때 확인할 것이다.

- **migration 하나를 적용한다.** 29는 저장된 예약의 분석 방식을 바꾼다. 저장된 실행과 보고서는 바뀌지 않는다.
- **모든 분석이 열세 단계를 거친다.** 테스트 포함, 확장 코드 검토처럼 분석 방식을 고르는 자리가 없다. 분석 하나가 몇 시간 걸린다. [열세 단계](GUIDE.md#열세-단계) · [결정 A234](DECISIONS.md#분석-단계)
- **올리기 전에 두 설정을 본다.** 꺼져 있으면 그 단계가 못 함으로 남는다.
  - 모델 연결: `codeye model probe`로 확인한다. 도구를 쓰는 대화에는 OpenCode 2.x가 필요하다.
  - 관리자가 아닌 사용자의 저장소 코드 실행: 기본은 꺼짐이다. 그 사용자의 분석에서도 빌드, 테스트, 앱 실행, 부하 테스트를 하려면 **관리 > 서비스**에서 켠다. [결정 A237](DECISIONS.md#분석-단계)
- **예약은 그대로 돈다.** 주기, 범위, 다음 시각은 같고 분석 방식만 열세 단계가 된다. 걸리는 시간이 길어지므로 여러 예약의 시각을 띄워 놓는다.
- **기다리던 분석은 취소된다.** 올리기 전에 요청해 아직 시작하지 않은 분석은 사유 `profile_replaced`로 끝나고, 화면이 "분석 방식이 바뀌어 다시 시작해야 합니다"라고 말한다. **다시 시도**를 누르면 같은 범위를 새로 분석한다. 돌고 있던 분석은 서비스를 멈출 때 끝나기를 기다리고, `stop.drain_timeout_seconds`를 넘기면 실패로 끝난다. 이것도 **다시 시도**가 새 분석을 만든다. [결정 A236](DECISIONS.md#분석-단계)
- **API를 부르는 스크립트를 고친다.** 요청에서 `profile`을 빼거나 `stages`를 보낸다. `deep-review`, `with-tests`, `focused`는 400 `PROFILE_REPLACED`다. [실행 요청](API.md#실행-요청과-취소)
- **이전 보고서는 그대로 열린다.** 새 방식의 첫 분석에는 비교할 이전 분석이 없다. 이전 방식의 실행을 비교 기준으로 고르면 도구 결과만 견준다.
- **`agent.model`의 `review_*` 값은 지우지 않아도 된다.** 열세 단계는 쓰지 않는다. [모델 검토 설정](GUIDE.md#모델-검토-설정)
- **노드를 따로 둔 설치는 controller와 노드를 함께 올린다.** `analysis:stages`를 알리지 않는 v0.2.10 이하의 노드는 새 분석을 받지 않는다. 그런 노드만 있으면 분석은 `no_capable_node`로 기다린다. [결정 A238](DECISIONS.md#분석-단계)
- **되돌리기는 백업 복원뿐이다.** migration을 적용한 DB에서는 v0.2.11 실행 파일이 시작하지 않는다(schema `newer`). 업그레이드가 만든 백업 세트를 v0.2.11 실행 파일로 새 `state_dir`에 복원하며, 올린 뒤에 생긴 실행·보고서·판정은 잃는다.

### v0.2.10에서 올릴 때

v0.2.10에서 v0.2.11로 올릴 때 확인할 것이다.

| | v0.2.10 | v0.2.11 |
|---|---|---|
| migration | 26 | 28 |
| 보고서 생성기 | 42 | 43 |
| 검토 지침 | 2.16.0 | 2.16.0 |

- **migration 둘을 적용한다.** 27은 작업의 단계 이름에 [단계별 분석](EXECUTION.md#분석-단계-실행)의 단계를 더하고, 28은 [저장된 점검 목록](EXECUTION.md#점검-목록과-실행-방법의-저장)의 표를 만든다. 저장된 실행과 보고서는 바뀌지 않는다. 생성기 42 이하 리비전은 그대로 열린다. `codeye upgrade`가 올리기 전에 모두 열어 본다.
- **설정은 고치지 않아도 된다.** 기본 분석은 v0.2.10과 같다. 단계별 분석은 첫 화면, 프로젝트 화면, 예약에서 고른다.
- **단계별 분석을 쓰려면 셋을 확인한다.**
  - 프로젝트의 **저장소 코드 실행**이 켜져 있어야 빌드, 테스트, 앱 실행, 부하 테스트를 한다. 꺼져 있으면 그 단계들이 못 함으로 남는다.
  - 노드가 [격리 공간](#격리-공간에-필요한-것)을 만들 수 있어야 한다. 화면을 여는 단계에는 Chromium 계열 브라우저도 있어야 한다.
  - 모델은 도구를 쓸 수 있어야 한다. 모델이 없으면 도구가 찾은 결과만 보고서에 남는다.
- **노드를 따로 둔 설치는 controller를 먼저(또는 함께) 올린다.** 이전 controller는 새 단계 이름과 단계 기록을 받지 않는다. 한 머신의 `codeye up` 설치는 controller와 에이전트를 함께 올린다.
- **되돌릴 때.** migration 28을 적용한 DB에서는 v0.2.10 실행 파일이 시작하지 않는다. 올리기 전의 백업 세트를 새 `state_dir`에 복원한다([백업과 복원](#백업과-복원)).

### v0.2.9에서 올릴 때

v0.2.9에서 v0.2.10으로 올릴 때 확인할 것이다.

| | v0.2.9 | v0.2.10 |
|---|---|---|
| migration | 26 | 26 |
| 보고서 생성기 | 41 | 42 |
| 검토 지침 | 2.16.0 | 2.16.0 |

- **적용할 migration이 없다.** 저장된 생성기 41 이하 리비전은 그대로 열린다. `codeye upgrade`가 올리기 전에 모두 열어 본다.
- **설정은 고치지 않아도 된다.**
- **보고서 생성기가 42가 된다.** 새 보고서에서 다시 확인하지 못한 직접 검토 발견(`not_rechecked`, `not_run`)은 기본 목록에 "다시 확인 못 함"으로 남는다. 문제 의심 수, 조치 항목 수, 먼저 확인할 항목에는 들지 않는다([직접 검토](REPORT.md#직접-검토), [결정 A198](DECISIONS.md)). 이미 저장된 보고서는 바뀌지 않는다. 생성기 40·41 리비전에서 이 발견은 그대로 참고 "다시 확인 못 함"으로 보인다.
- **노드가 v0.2.10이면 controller의 판과 상관없이 바뀌는 것.** 기록 검증에 걸린 항목 하나 때문에 다시 확인의 답을 버리지 않는다([기록 쓰기](REVIEW.md#후보-다시-확인), [결정 A199](DECISIONS.md)).
  - 기록이 받지 않는 인용과 질문은 싣지 않고 수로만 센다. 그래도 다시 확인 기록이 인용·질문·근거 글 때문에 거절되면 그 부분을 빼고 한 번 더 쓴다(`review_record_reduced`). 다른 부분 때문에 거절된 기록은 다시 쓰지 않는다.
  - 끝내 거절된 기록은 `review_record_invalid`와 걸린 부분의 코드(`review_record_part_*`) 하나를 남긴다.
  - 기록에 필드가 더해지지 않았다. 그래서 v0.2.9 controller도 이 기록을 읽는다. v0.2.9 controller의 보고서에는 새 제한 코드가 이름 없이 코드 그대로 보인다.
- **노드를 따로 둔 설치는 어느 순서로 올려도 된다.** 이 판은 controller가 작업에 싣는 표지를 더하지 않았다. 보고서 생성기는 controller에 있고, 노드의 기록 모양은 그대로다. 한 머신의 `codeye up` 설치는 controller와 에이전트를 함께 올린다.
- **되돌릴 때.** 실행 파일만 v0.2.9로 되돌릴 수 있다([같은 schema의 이전 빌드로 되돌릴 때](#같은-schema의-이전-빌드로-되돌릴-때)).
  - v0.2.9 실행 파일은 생성기 42 리비전 가운데 다시 확인하지 못한 직접 검토 발견이 기본 목록에 있는 리비전을 열지 못한다. 화면·API·내보내기·비교·추세에서 `invalid`이고, `codeye report verify`도 `invalid`다.
  - 그런 발견이 없거나 시험·예제 코드(`test_or_example_code`)에만 있는 생성기 42 리비전은 v0.2.9도 연다.
  - 리비전 자체는 바뀌지 않으므로 다시 v0.2.10으로 올리면 그대로 열린다.

### v0.2.8에서 올릴 때

v0.2.8에서 v0.2.9로 올릴 때 확인할 것이다.

| | v0.2.8 | v0.2.9 |
|---|---|---|
| migration | 26 | 26 |
| 보고서 생성기 | 41 | 41 |
| 검토 지침 | 2.16.0 | 2.16.0 |

- **적용할 migration이 없다.** 저장된 리비전은 그대로 열린다. `codeye upgrade`가 올리기 전에 모두 열어 본다.
- **설정은 고치지 않아도 된다.** 직접 경로의 세션 역할 `session`·`recheck`은 이제 `effort`와 `output_tokens`를 받는다. 정하지 않으면 v0.2.8과 같이 모델 자신의 출력 한도로 나간다. [agent.model](#agentmodel) · [역할별 모델 설정](REVIEW.md#역할별-모델-설정)
- **노드를 따로 둔 설치는 controller를 먼저(또는 함께) 올린다.** 한 머신의 `codeye up` 설치는 controller와 에이전트를 함께 올리므로 따로 할 일이 없다.
  - controller는 claim으로 내주는 작업에 표지 `session_cap_stops: true`를 싣는다. 이 표지는 그 controller가 새 멈춤 사유 `model_step_output_cap`을 읽는다는 뜻이다([결정 A196](DECISIONS.md)).
  - v0.2.9 노드는 표지가 있을 때만 출력 상한에서 멈춘 세션 메시지를 `model_step_output_cap`으로 기록한다. 그때 직접 검토 세션은 그 첫 메시지를 다시 보내고, 다시 확인은 그 실행을 세 번까지 새로 한다.
  - v0.2.8 controller 뒤의 v0.2.9 노드는 표지를 받지 못한다. 그 메시지를 v0.2.8과 같이 `model_output_incomplete`로 기록하고, 다시 보내거나 다시 하지 않는다. v0.2.8 controller의 기록 검사가 이 기록을 받는다.
  - v0.2.9 controller 뒤의 v0.2.8 노드는 모르는 필드인 표지를 무시하고 v0.2.8과 같이 돈다. 어느 순서로 올려도 기록이 버려지지 않는다.
- **노드가 v0.2.9이면 controller의 판과 상관없이 바뀌는 것.** 둘 다 출력 상한에 닿은 세션 메시지의 규칙이다([세션 호출](REVIEW.md#세션-호출)).
  - 생각만 하다 상한에 닿은 단계(빈 상한 단계) 뒤 마지막 단계가 보통으로 끝난 메시지는 받은 메시지다. 기록에 제한 `model_output_cap_reached`가 붙는다. v0.2.8에서는 `model_output_incomplete`였다.
  - 상한에서 멈춘 호출은 단계 제한의 표시를 지우지 않는다. 표시를 더하지도 않는다. v0.2.8에서는 끝낸 단계가 있어 표시를 지웠다.
- **플랫폼 도구가 아닌 도구 요청은 호출이 어떻게 끝났든 막는다.** 이것도 노드가 v0.2.9이면 controller의 판과 상관없이 바뀐다([OpenCode 어댑터 계약](REVIEW.md#opencode-어댑터-계약), [결정 A197](DECISIONS.md)).
  - 모델 호출의 출력에 플랫폼 도구가 아닌 도구 요청이나 권한 요청이 있으면 그 호출은 `policy_blocked`다. 제한시간, 단계 제한, 도구 예산, 출력 상한, 0이 아닌 종료 코드로 끝났어도 같다. 그 요청보다 먼저 온 공급자 오류는 그 공급자 실패로 남는다.
  - 직접 검토 세션은 첫 메시지, 다시 보낸 메시지, 후속 가운데 하나라도 `policy_blocked`로 끝나면 `failed`다. 그 세션의 제출은 후보가 되지 않는다.
  - 다시 확인은 그런 호출이 나온 실행을 다시 하지 않고 그 실행의 실패로 센다. 다른 실행은 그대로 돈다.
  - 기록의 모양은 그대로여서 v0.2.8 controller도 이 기록을 읽는다.
- **되돌릴 때.** 실행 파일만 v0.2.8로 되돌릴 수 있다([같은 schema의 이전 빌드로 되돌릴 때](#같은-schema의-이전-빌드로-되돌릴-때)).
  - v0.2.8 실행 파일은 `model_step_output_cap` 호출의 `output_cap`과 다시 확인 실행의 셋째 시도를 모른다.
  - 설정에 `roles.session`·`roles.recheck`을 넣었다면 v0.2.8은 그 설정을 거절한다. 되돌리기 전에 지운다.

### v0.2.7에서 올릴 때

v0.2.7에서 v0.2.8로 올릴 때 확인할 것이다.

| | v0.2.7 | v0.2.8 |
|---|---|---|
| migration | 26 | 26 |
| 보고서 생성기 | 41 | 41 |
| 검토 지침 | 2.16.0 | 2.16.0 |

- **적용할 migration이 없다.** 저장된 리비전은 그대로 열린다. `codeye upgrade`가 올리기 전에 모두 열어 본다.
- **분석 동작은 v0.2.7과 같다.** 달라진 것은 프로젝트 **설정** 탭의 분석 선택이다. 저장된 프로젝트의 선택은 그대로다. [프로젝트별 분석 선택](GUIDE.md#프로젝트별-분석-선택)
- **되돌릴 때.** 실행 파일만 v0.2.7로 되돌릴 수 있다([같은 schema의 이전 빌드로 되돌릴 때](#같은-schema의-이전-빌드로-되돌릴-때)).

### v0.2.6에서 올릴 때

v0.2.6에서 v0.2.7로 올릴 때 확인할 것이다.

| | v0.2.6 | v0.2.7 |
|---|---|---|
| migration | 26 | 26 |
| 보고서 생성기 | 38 | 41 |
| 검토 지침 | 2.15.0 | 2.16.0 |

- **적용할 migration이 없다.** 저장된 생성기 38 이하 리비전은 그대로 열린다. `codeye upgrade`가 올리기 전에 모두 열어 본다.
- **노드를 따로 둔 설치는 controller를 먼저(또는 함께) 올린다.** 세션이 한도로 끝낸 프로세스를 성공으로 받는 규칙은 controller가 작업에 `limit_stops`를 실을 때만 쓴다([A195](DECISIONS.md)).
- **되돌릴 때.** 실행 파일만 v0.2.6으로 되돌릴 수 있다. v0.2.6 실행 파일은 생성기 39~41 리비전과 결과 manifest의 `stopped_at_limit`을 모른다([같은 schema의 이전 빌드로 되돌릴 때](#같은-schema의-이전-빌드로-되돌릴-때)).

- **AI 검토의 기본 경로가 직접 검토가 된다.** 설정에 `agent.model.review_path`가 없으면 `auto`로 읽는다. 설정 파일은 고치지 않아도 된다. [검토 경로](REVIEW.md#검토-경로)
  - OpenCode 2.x이고 도구 호출을 확인한 공급자인 노드에서는 모델이 코드를 직접 읽는 세션으로 검토하고, 찾은 결과마다 두 번 따로 다시 확인한다.
  - OpenCode 설정 파일의 모델이면 패키지가 `@ai-sdk/openai-compatible`·`@ai-sdk/openai`·`@ai-sdk/anthropic`이어야 한다.
  - 판은 서비스가 실제로 부르는 OpenCode의 판이다. 서비스 사본이면 사본의 판이다.
  - 올린 뒤 첫 분석부터 조건이 맞으면 직접 검토 경로를 쓴다.
- **PR 실행과 조건이 맞지 않는 노드는 v0.2.6과 같이 발췌 검토다.** 그 이유(`review_path_pull_request`, `review_path_opencode_unsupported` 등)가 기록과 보고서에 남는다. 모델이 없으면 v0.2.6과 같이 AI 검토 없이 끝난다.
- **실행이 길어진다.** 모델이 느리면 AI 검토만으로 한 실행이 몇 시간 걸릴 수 있다.
  - 세션은 하나에 40분까지이고, 마무리 후속 10분은 따로다. 6개까지 `review_parallel`(기본 4)만큼 함께 돈다.
  - 그 뒤의 다시 확인은 후보와 정적 분석 결과마다 두 번 따로 한다. 실행 하나에 질문 10분, 답하기와 비교 15분, 후속마다 10분까지다. 단계 시작 뒤 4시간 안에 시작한 것만 한다.
  - 모델이 한 단계를 5분 안에 끝내지 못하면 그 단계를 끊는다. 이 [단계 제한](REVIEW.md#세션-호출)은 운영자 설정이 아니다.
- **발췌 경로의 한도 설정은 직접 경로에 닿지 않는다.** `review_max_calls`(호출 상한), `timeout_seconds`, `review_output_tokens`, `review_request_bytes`, `roles`의 역할별 값, `explore`·`explore_budget`은 직접 경로의 세션과 다시 확인에 쓰이지 않는다. 모델과 모델 전체의 `effort`, `review_parallel`은 쓰인다. 호출 수로 비용을 묶어 두었다면 직접 경로에서는 그 상한이 걸리지 않는다는 점을 확인한다.
- **보고서가 먼저 보여 줄 정적 분석 결과도 다시 확인한다.** 직접 경로에서만이다. `agent.model.recheck_static_off: true`로 끈다([정적 분석 결과 다시 확인](REVIEW.md#정적-분석-결과-다시-확인)).
- **되돌리려면** 설정에 `agent.model.review_path: excerpt`를 넣고 서비스를 다시 시작한다. 다음 분석부터 발췌 검토로 돈다.
- **올리는 중에 돌던 실행.** 실행은 계획한 경로로 끝난다. 이전 판이 발췌 경로로 계획한 실행은 업그레이드 뒤에 이어져도 발췌 검토로 끝나고 기록에 `review_path_changed`를 남긴다.

### v0.2.5에서 올릴 때

v0.2.5에서 v0.2.6으로 올릴 때 확인할 것이다.

| | v0.2.5 | v0.2.6 |
|---|---|---|
| migration | 26 | 26 |
| 보고서 생성기 | 38 | 38 |
| 검토 지침 | 2.15.0 | 2.15.0 |

v0.2.5보다 이전 판에서 올릴 때는 아래의 이전 판 절도 함께 확인한다.

- **적용할 migration이 없다.** 두 판의 migration 번호와 생성기 판이 같다. 저장된 보고서는 그대로 열린다.
- **정적 분석 기본 목록이 짧아진다.** 새 실행부터 저장소가 끈 mypy·pyright 규칙, CODEYE가 추가한 옵션으로만 나온 mypy 결과, 타입 정보를 쓰는 규칙을 켜지 않은 저장소의 type-aware ESLint 결과는 참고 묶음에 있다([A177](DECISIONS.md)). 이전 실행과 비교하면 기본 목록의 수가 크게 줄 수 있다. 줄어든 수는 접힌 결과이고 고쳐진 결함의 수와 다르다.
- **cgo가 필요한 Go 프로젝트.** 노드의 도구 경로(`--toolchain-path`)에 `cc`가 있고 프로젝트가 저장소 코드 실행을 허가하면 cgo를 켜고 다시 분석한다([cgo를 켠 확인](ANALYZERS.md#cgo를-켠-확인)). 모듈이 요구하는 Go보다 노드의 Go가 낮으면 v0.2.5와 같이 `toolchain_unavailable`이다. CODEYE는 toolchain을 내려받지 않는다.
- **기존 테스트 실행.** 테스트가 서비스 계정의 uid로 실행된다. util-linux 2.36 미만인 노드는 v0.2.5와 같이 격리 안의 root로 실행하고 `test_ran_as_namespace_root`를 남긴다([A178](DECISIONS.md)). 에이전트의 상태 디렉터리에 짧은 임시 폴더 `t/`가 생긴다.
- **노드를 따로 둔 설치.** controller와 노드를 함께 올린다. 노드만 이전 판이면 기본 목록은 이전 규칙을 따른다.
- **되돌릴 때.** migration 번호와 생성기 판이 같아 실행 파일만 v0.2.5로 되돌릴 수 있다. [같은 schema의 이전 빌드로 되돌릴 때](#같은-schema의-이전-빌드로-되돌릴-때)
- **업그레이드 뒤 첫 예약 실행은 분석한다.** 워커 실행 파일이 바뀌어 비교 키가 달라진다. [입력이 같은 예약 실행의 생략](EXECUTION.md#입력이-같은-예약-실행의-생략)

### v0.2.4에서 올릴 때

v0.2.4에서 v0.2.5로 올릴 때 확인할 것이다.

| | v0.2.4 | v0.2.5 |
|---|---|---|
| migration | 26 | 26 |
| 보고서 생성기 | 37 | 38 |
| 검토 지침 | 2.15.0 | 2.15.0 |

v0.2.4보다 이전 판에서 올릴 때는 아래의 이전 판 절도 함께 확인한다.

- **적용할 migration이 없다.** 두 판의 migration 번호가 같다.
- **보고서 생성기가 38이 된다.** 새 리비전은 Go toolchain 공백에 모듈이 요구하는 판과 노드의 판을 싣는다([A166](DECISIONS.md)). 저장된 생성기 37 이하 리비전은 그대로 열린다. 올리기 전에 `codeye report verify`로 확인한다. `codeye upgrade`도 같은 확인을 한다.
- **이전 리비전의 표시.** 컴파일러 판 공백 줄은 이전 리비전에서도 이름과 두 판으로 보인다. 저장된 값은 바뀌지 않는다.
- **되돌릴 때.** migration 번호가 같아 실행 파일만 v0.2.4로 되돌릴 수 있다. v0.2.4 실행 파일은 생성기 38 리비전의 `toolchain` 필드를 모른다. [같은 schema의 이전 빌드로 되돌릴 때](#같은-schema의-이전-빌드로-되돌릴-때)
- **노드를 따로 둔 설치.** 이 판은 노드가 올리는 기록을 바꾸지 않는다. 두 판은 controller가 저장된 go 명령 오류에서 읽는다.
- **업그레이드 뒤 첫 예약 실행은 분석한다.** 워커 실행 파일이 바뀌어 비교 키가 달라진다. [입력이 같은 예약 실행의 생략](EXECUTION.md#입력이-같은-예약-실행의-생략)

### v0.2.3에서 올릴 때

v0.2.3에서 v0.2.4로 올릴 때 확인할 것이다. 기능마다 자세한 내용은 연결한 문서에 있다.

| | v0.2.3 | v0.2.4 |
|---|---|---|
| migration | 26 | 26 |
| 보고서 생성기 | 36 | 37 |
| 검토 지침 | 2.15.0 | 2.15.0 |

v0.2.3보다 이전 판에서 올릴 때는 아래의 이전 판 절도 함께 확인한다.

- **적용할 migration이 없다.** 두 판의 migration 번호가 같아 새 `up`·`start`가 schema를 올리지 않는다.
- **보고서 생성기가 37이 된다.** 새 리비전은 정적 분석의 코드 정리 항목과 저장소와 다른 컴파일러 판의 tsc 진단을 참고로 접고, 도구 진단의 저장 문장이 짧다. [A161](DECISIONS.md)~[A164](DECISIONS.md)
  - 저장된 생성기 36 이하 리비전은 그대로 열리고 그때의 목록과 문장으로 읽힌다.
  - 올리기 전에 `codeye report verify`로 확인한다. `codeye upgrade`도 같은 확인을 한다.
- **이전 리비전의 표시가 일부 달라진다.** 생성기 36 리비전도 분석 공백 수 하나, 실행하지 않은 AI 절의 첫 줄, 보낸 모델 호출 수를 새 규칙으로 보인다([A165](DECISIONS.md)). 저장된 값은 바뀌지 않는다.
- **화면과 보고서의 문구가 바뀐다.** 이유 문구와 빈 상태 문장이 짧다. 화면 문구로 결과를 찾는 스크립트가 있으면 새 문구에 맞춘다. 코드와 API 필드는 그대로다. [빈 상태](REPORT.md#빈-상태)
- **되돌릴 때.** migration 번호가 같아 실행 파일만 v0.2.3으로 되돌릴 수 있다. [같은 schema의 이전 빌드로 되돌릴 때](#같은-schema의-이전-빌드로-되돌릴-때)
- **노드를 따로 둔 설치는 controller를 먼저(또는 함께) 올린다.** 한 머신의 `codeye up` 설치는 controller와 에이전트를 함께 올린다.
- **업그레이드 뒤 첫 예약 실행은 분석한다.** 워커 실행 파일이 바뀌어 비교 키가 달라진다. [입력이 같은 예약 실행의 생략](EXECUTION.md#입력이-같은-예약-실행의-생략)

### v0.2.2에서 올릴 때

v0.2.2에서 v0.2.3으로 올릴 때 확인할 것이다. 기능마다 자세한 내용은 연결한 문서에 있다.

| | v0.2.2 | v0.2.3 |
|---|---|---|
| migration | 24 | 26 |
| 보고서 생성기 | 35 | 36 |
| 검토 지침 | 2.15.0 | 2.15.0 |

v0.2.2보다 이전 판에서 올릴 때는 아래의 이전 판 절도 함께 확인한다.

- **migration 0025·0026이 적용된다.** 두 migration은 `attempts`에 열 둘을 더할 뿐이고 기존 행은 바꾸지 않는다. 정리를 확인하지 못한 까닭 `cleanup_notes`와 노드가 알린 결과 `completion_outcome`이다. 관리형 PostgreSQL이면 새 `up`·`start`(그리고 `codeye upgrade`)가 migration 전에 DB 전체의 `pg_dump` 사본을 쓰고 `database schema migrated from 24 to 26`을 출력한다. 외부 PostgreSQL은 `codeye backup` 뒤 `codeye migrate`를 직접 실행한다. [끝난 실행의 정리 확인](EXECUTION.md#완료와-정리)
- **보고서 생성기가 36이 된다.** 새 리비전은 도구 결과를 기본 목록과 참고로 나누고 영역별 수를 한 번 세어 저장한다([A143](DECISIONS.md)·[A144](DECISIONS.md)). 저장된 생성기 35 리비전은 그대로 열리고 그때의 수와 목록으로 읽힌다. 새 실행 파일이 저장된 보고서를 모두 여는지는 올리기 전에 `codeye report verify`로 확인한다. `codeye upgrade`도 같은 확인을 한다.
- **되돌리기는 백업 복원뿐이다.** 0026을 적용한 DB에서는 v0.2.2 실행 파일이 시작하지 않는다(schema `newer`). 업그레이드가 만든 백업 세트를 v0.2.2 실행 파일로 새 `state_dir`에 복원하며, 올린 뒤에 생긴 실행·보고서·판정은 잃는다.
- **빌드 스크립트 실행의 기본값.** 프로젝트 소유자가 새로 등록하는 Git 저장소는 빌드 스크립트 실행이 기본으로 켜져 Rust 분석(cargo check·Clippy·cargo doc)이 설정 없이 돈다. 이미 등록한 프로젝트는 저장된 선택 그대로다. 다른 사용자의 프로젝트는 관리 설정(`others_build_scripts`)이 그대로 정하고, fork에서 온 PR head는 언제나 저장소 코드를 실행하지 않는다(`repository_code_from_fork`). [A157](DECISIONS.md) · [소스와 네트워크](SECURITY.md#소스와-네트워크)
- **새 바깥 목적지: Maven 저장소.** 의존성 받기가 켜진 프로젝트의 Maven 모듈은 `deps.java` 작업이 POM을 읽어 JAR를 받는다. 기본 목적지는 Maven Central이고 `agent.dependencies.maven_repository_url`로 바꾼다. 받기를 끈 노드와 프로젝트는 이전과 같다. [A151](DECISIONS.md) · [Java 의존성 받기](ANALYZERS.md#java-의존성-받기)
- **이름으로 뺀 비밀정보 파일의 검사.** `.env`처럼 이름 때문에 스냅샷에서 빠지는 파일을 소스를 읽는 동안 gitleaks로 검사하고, 위치와 규칙만 남긴다. 파일 내용은 스냅샷·작업 사본·모델 입력에 들어가지 않는 것이 이전과 같다. [A159](DECISIONS.md)
- **노드를 따로 둔 설치는 controller를 먼저(또는 함께) 올린다.** 새 노드는 controller가 요청할 때만 새 필드(bandit의 신뢰도 등)를 쓰고, 새 controller는 fork PR의 제공에서 빌드 스크립트를 빼므로 이전 노드도 fork 코드를 실행하지 않는다. 한 머신의 `codeye up` 설치는 controller와 에이전트를 함께 올린다.
- **opengrep은 배포팩에 없다.** 설치하지 않은 노드에서는 opengrep 작업이 `tool_not_configured`로 끝난다. 측정은 [평가 결과](EVALUATION-RESULTS.md)의 "opengrep을 더한 측정"에 있다.
- **업그레이드 뒤 첫 예약 실행은 분석한다.** 워커 실행 파일이 바뀌어 비교 키가 달라지므로 입력이 같은 예약 실행도 예약마다 한 번은 분석한다. [입력이 같은 예약 실행의 생략](EXECUTION.md#입력이-같은-예약-실행의-생략)

### v0.2.1에서 올릴 때

v0.2.1(migration 24, 보고서 생성기 35, 검토 지침 2.15.0)에서 v0.2.2(migration 24, 생성기 35, 지침 2.15.0)로 올릴 때 확인할 것이다. 기능마다 자세한 내용은 연결한 문서에 있다.

세 값은 두 판이 같다.

- migration: `migrations/sql/`의 마지막이 0024다(`codeye version --json`의 `migrations`).
- 생성기: `report.BuilderVersion`
- 지침: `prompts/review/pack.yaml`의 `version`

- **적용할 migration이 없다.** 두 판의 migration 번호가 같으므로 새 `up`·`start`가 schema를 올리지 않고, 저장된 보고서의 리비전은 같은 생성기 판이다. 새 실행 파일이 저장된 보고서를 모두 여는지는 `codeye report verify`로 올리기 전에 확인한다. `codeye upgrade`도 같은 확인을 한다.
- **새 배포판 폴더에서 `./codeye upgrade`로 올릴 수 있다.** v0.2.1에는 이 명령이 없다. 명령은 새 배포판의 실행 파일에 들어 있으므로 풀어 둔 v0.2.2 폴더에서 실행한다. [배포판 업그레이드](#배포판-업그레이드) · [codeye upgrade](#codeye-upgrade)
  - 사용자 unit이 있으면 `service install`과 같은 세 파일을 새 실행 파일로 다시 쓴다.
  - 이때 v0.2.1의 unit에는 없던 감시 짝(`<name>-watch.service`·`.timer`)과 본 unit의 `ExecReload`·`OOMPolicy=continue`가 더해진다.
  - 감시 timer는 이전 설치에 없었으므로 업그레이드가 `enable --now`한다.
  - 손으로 올리면 [손으로 올리기](#손으로-올리기) 5단계의 `service install`을 다시 실행해야 이것이 생긴다(`install`도 timer를 `enable --now`한다).
  - `service install`을 하지 않으면 v0.2.1의 unit 그대로이고 자동 복구가 없다.
- **올린 뒤 감시가 1분마다 돈다.** [자동 복구](#자동-복구)
  - 서비스가 정상이면 `service watch: running` 한 줄만 남기고 아무것도 쓰지 않는다. 운영자가 멈춘 서비스는 다시 띄우지 않는다.
  - 멈추거나 죽은 것을 알아챈 경우만 서비스를 다시 띄우고 `<state_dir>/run/service-recovery.json`에 적는다.
  - 기록은 `codeye status`의 `self_recovery`와 **관리 > 서비스** 탭에 보인다. 인증서 만료가 30일 안이면 `status`의 issue와 같은 탭이 경고한다.
  - 감시를 끄려면 `systemctl --user disable --now <name>-watch.timer`를 실행한다. 이후의 `codeye upgrade`는 꺼 둔 timer를 그대로 두지만, `codeye service install`은 timer를 다시 켠다.
- **호출 기록에 선택 필드가 더해진다.** 공급자 때문에 끝난 모델 호출의 검토 기록에 `provider_status`(HTTP 상태)·`provider_error`(오류 종류)와 보내지 않은 호출의 `provider_failure_earlier`가 든다. 다른 호출과 이 필드가 없던 기록은 그대로이고, 보고서의 호출 목록이 이 필드를 보인다. [공급자가 계속 실패할 때](REVIEW.md#공급자가-계속-실패할-때)
- **노드를 따로 둔 설치는 controller를 먼저(또는 함께) 올린다.** 한 머신의 `codeye up` 설치는 controller와 에이전트를 함께 올린다.
  - v0.2.1의 controller는 노드가 올린 검토 기록을 엄격한 디코더로 읽는다(`domain.DecodeStrict`). 모르는 필드가 있으면 거절한다.
  - v0.2.2 노드는 controller의 표지 없이 새 필드를 기록에 쓴다.
  - 그래서 v0.2.2 노드가 v0.2.1 controller 아래에서 공급자 때문에 끝난 호출을 한 번이라도 기록하면 그 기록은 거절된다. 보고서에 `artifact_rejected:<task>` 제약이, AI 검토의 그 단계에 `result_rejected`가 남는다. 공급자 실패가 없는 기록은 영향이 없다.
  - 반대로 v0.2.1 노드와 v0.2.2 controller는 이 필드가 선택이라 읽는 데 문제가 없다.
- **되돌릴 때.** migration 번호가 같으므로 실행 파일만 v0.2.1로 되돌릴 수 있다. [같은 schema의 이전 빌드로 되돌릴 때](#같은-schema의-이전-빌드로-되돌릴-때)
  - v0.2.2가 만든 리비전에 공급자 때문에 끝난 호출이 있으면 v0.2.1은 그 리비전을 열지 못한다.
  - 감시 unit은 새 배포판의 실행 파일 경로를 가리킨다. 그 배포판 폴더를 쓰지 않게 되면 `systemctl --user disable --now <name>-watch.timer`로 감시를 끈다.
- **업그레이드 뒤 첫 예약 실행은 분석한다.** 워커 실행 파일이 바뀌어 비교 키가 달라지므로 입력이 같은 예약 실행도 예약마다 한 번은 분석한다. [입력이 같은 예약 실행의 생략](EXECUTION.md#입력이-같은-예약-실행의-생략)

### v0.2.0에서 올릴 때

v0.2.0(migration 23, 보고서 생성기 34, 검토 지침 2.14.0)에서 v0.2.1(migration 24, 생성기 35, 지침 2.15.0)이나 v0.2.2(세 값이 v0.2.1과 같다)로 올릴 때 확인할 것이다. v0.2.2로 올릴 때는 [v0.2.1에서 올릴 때](#v021에서-올릴-때)도 함께 확인한다. 기능마다 자세한 내용은 연결한 문서에 있다.

- **migration 0024(개인 Git 토큰)가 적용된다.** [개인 토큰](GITHUB.md#개인-토큰)
  - 더하는 것: 표 `user_git_credentials`(토큰 없는 메타데이터), 저장·다시 확인 한도의 `user_git_credential_attempts`, 시도의 인증정보 열, 노드의 `service_agent` 표시, 감사 action 세 개
  - 기존 행은 바뀌지 않는다. 개인 토큰을 저장하지 않은 사용자는 v0.2.0과 같다.
  - 관리형 PostgreSQL이면 새 `up`·`start`가 migration 전에 DB 전체의 `pg_dump` 사본을 쓰고 `database schema migrated from 23 to 24`를 출력한다. 사본을 쓰지 못하면 schema를 바꾸지 않고 멈춘다.
  - 외부 PostgreSQL은 `codeye backup` 뒤 `codeye migrate`를 직접 실행한다.
- **되돌리기는 백업 복원뿐이다.** 0024를 적용한 DB에서는 v0.2.0 실행 파일이 시작하지 않는다(schema `newer`). [플랫폼 GitHub 계정](GITHUB.md#플랫폼-github-계정)
  - 위 2단계에서 만든 백업 세트를 v0.2.0 실행 파일로 새 `state_dir`(외부 DB면 빈 전용 DB)에 복원한다. 올린 뒤에 생긴 실행·보고서·판정·계정 변경은 잃는다.
  - 보고서 생성기는 35이고 Git 스냅샷의 리비전에 `inputs.source_credential`을 쓴다. 그래서 생성기 34 이하의 실행 파일은 그 리비전을 열지 못한다. 폴더 소스의 리비전은 그대로 열린다.
  - 관리자가 화면에서 저장한 플랫폼 GitHub 토큰은 되돌린 v0.2.0의 시작이 설정에 출처가 없는 항목으로 보고 지운다. 되돌릴 때는 그 토큰을 설정(`github.token_env`·`token_file`)으로 옮긴다.
- **올린 뒤 `codeye up` 또는 `start`를 한 번은 실행한다.** 위 5단계의 `up`이 이 일을 한다. [개인 토큰](GITHUB.md#개인-토큰)
  - 이 명령이 로컬 에이전트의 노드에 `service_agent` 표시를 붙이고 에이전트에 `--git-user-credential-dir`를 준다. systemd unit의 `ExecStart`가 `start`이므로 unit을 다시 시작해도 같다.
  - 표시가 붙기 전에는 개인 토큰으로 읽는 프로젝트의 실행이 `personal_token_not_available_on_node`로 기다린다. 개인 토큰을 저장한 사용자가 없는 동안에는 이 표시가 필요한 작업이 없다.
  - 붙이지 못하면 시작 출력이 이유를 한 줄로 알린다.
- **배포팩에 PostgreSQL 프로그램이 들어 있다.** 팩의 `postgres/`에 PostgreSQL 17.12의 서버 프로그램이 있다. 기존 설치는 이 번들로 바뀌지 않는다. [관리형 PostgreSQL](#관리형-postgresql) · [A130](DECISIONS.md)
  - 기존 데이터 디렉터리가 있으면 그 `PG_VERSION`과 같은 주 버전의 설치된 프로그램(PATH, `/usr/lib/postgresql/*/bin` 등)을 먼저 쓴다. 번들은 그 주 버전이 17일 때만 쓴다.
  - 데이터 디렉터리가 17이 아니고 같은 주 버전의 설치본도 없으면 시작하지 않는다. `database.postgres_bin_dir`로 그 주 버전의 프로그램을 지정하라는 오류를 낸다.
  - `database.postgres_bin_dir`(또는 `--postgres-bin-dir`, `CODEYE_POSTGRES_BIN_DIR`)를 이미 지정했다면 그 위치만 쓰고 번들을 찾지 않는다.
  - `database.mode: external`은 번들을 쓰지 않는다.
  - 어느 프로그램을 쓰는지는 `status`의 `database.source`로 확인한다.
- **OpenCode 로그인 방식.** `agent.model.opencode_login`의 기본값은 `managed`이고 필드가 없는 설정도 `managed`다. 기존 모델 설정(`credential_file`, `config_file`, `relay_file`, `name`)과 호출의 요청·인자·환경은 바뀌지 않는다. `store`·`home`은 관리 화면이나 설정으로 고를 때만 쓰이고, 그때 보고서에 한계(`opencode_login_store`·`opencode_login_home`)가 남는다. [OpenCode 로그인 방식](REVIEW.md#opencode-로그인-방식)
- **업그레이드 뒤 첫 예약 실행은 분석한다.** 워커 실행 파일이 바뀌어 비교 키가 달라지므로 입력이 같은 예약 실행도 예약마다 한 번은 분석한다. 워커 실행 파일에는 검토 지침 2.15.0과 보고서 생성기 35가 들어 있다. 그 뒤 입력이 같으면 다시 `skipped`(`inputs_unchanged`)로 끝날 수 있다. [입력이 같은 예약 실행의 생략](EXECUTION.md#입력이-같은-예약-실행의-생략)
- **노드를 따로 둔 설치.** 서비스 머신의 에이전트는 `up`·`start`가 새 실행 파일로 다시 시작한다. 다른 머신의 노드는 개인 토큰 작업을 받지 않는다. 그 실행은 `personal_token_not_available_on_node`로 기다린다. 노드도 같은 판으로 올린다.
- **화면과 내보낸 HTML은 배치만 바뀐다.** 저장 본문·집계·판정은 그대로이고 렌더링은 요청할 때 하므로 이미 게시된 보고서도 새 배치로 열리고 내보내진다. Markdown·JSON·SARIF는 그대로다. 설명 문단은 화면에서 사용 안내 링크로 바뀐다. [A132](DECISIONS.md)

### v0.1.3에서 올릴 때

v0.1.3(migration 16, 보고서 생성기 19)에서 v0.2.0(migration 23, 생성기 34)이 되며 바뀐 것이다. v0.1.3에서 v0.2.1이나 v0.2.2로 올릴 때는 [v0.2.0에서 올릴 때](#v020에서-올릴-때)도 함께 확인한다(v0.2.2는 [v0.2.1에서 올릴 때](#v021에서-올릴-때)도). 기능마다 자세한 내용은 연결한 문서에 있다.

- **적용되는 migration.** 다음 일곱 개가 차례로 적용된다. 표·열·제약·트리거를 더하며, 각 파일의 머리말대로 기존 행은 바꾸지 않는다.

  | migration | 담는 것 |
  |---|---|
  | `0017_project_lifecycle` | 프로젝트 이름 바꾸기·보관·삭제, 실행 기록 목록 |
  | `0018_finding_issues` | 발견에서 만든 GitHub 이슈의 연결 |
  | `0019_account_recovery_and_github_checks` | 링크 전용 계정의 이메일 로그인, 비활성 사용자 다시 켜기, 플랫폼 GitHub 인증정보 확인 기록 |
  | `0020_skip_unchanged_scheduled_runs` | 입력이 같은 예약 실행의 생략(run 상태 `skipped`) |
  | `0021_background_delete_and_retention` | 프로젝트의 백그라운드 삭제, 주기적 보존 정리 |
  | `0022_pull_request_line_comments` | PR 변경 줄 댓글 |
  | `0023_operator_recoveries` | 운영자의 복구 확인을 노드에 전하는 기록 |

- **자동으로 남는 사본.** 관리형 PostgreSQL이면 새 `up`·`start`가 migration 전에 DB 전체의 `pg_dump` 사본을 `<backup_dir>/codeye-pre-migrate-<UTC>/database.dump`에 쓴다.
  - 그 경로와 `database schema migrated from 16 to 23`을 출력한다. v0.2.1이나 v0.2.2로 올리면 16에서 24다.
  - 사본을 쓰지 못하면 schema를 바꾸지 않고 시작을 멈춘다.
  - 이 사본은 DB만 담고 `codeye restore`가 읽는 백업 세트가 아니다. `pg_restore`로 빈 DB에 넣는다.
  - 외부 PostgreSQL에는 자동 사본이 없다. `codeye backup` 뒤 `codeye migrate`를 직접 실행한다.
- **되돌리기는 백업 복원뿐이다.** v0.1.3 실행 파일은 자기보다 새 schema의 DB에서 시작하지 않는다(`database schema is newer than this codeye binary`).
  - v0.1.3으로 돌아가려면 위 2단계에서 만든 백업 세트를 v0.1.3 실행 파일로 새 `state_dir`(외부 DB면 빈 전용 DB)에 복원한다([복원 실행](#복원-실행)).
  - 업그레이드 뒤에 생긴 실행·보고서·판정·계정 변경은 그 세트에 없으므로 잃는다.
  - 새 보고서만 옮겨 열 수도 없다. v0.1.3은 저장된 보고서를 모르는 필드를 거절하는 해석기로 읽고, 생성기 29부터는 모든 리비전에 `overview.opening`이 있다.
  - 아래 [같은 schema의 이전 빌드로 되돌릴 때](#같은-schema의-이전-빌드로-되돌릴-때)의 조치는 migration 번호가 같은 빌드 사이의 것이라 v0.1.3에는 해당하지 않는다.
- **저장 보고서 확인을 앞뒤로.** 업그레이드 전에 새 실행 파일로 `report verify`를 실행해 v0.1.3이 만든 리비전(생성기 19 이하)을 새 실행 파일이 모두 여는지 본다. 이때 schema는 `outdated`로 읽는다. 업그레이드 뒤에 다시 실행한다. 위 2·6단계다.
- **controller를 먼저, 노드를 그 뒤에.** 한 머신의 `codeye up` 설치는 controller와 에이전트를 함께 올리므로 따로 할 일이 없다.
  - 다른 머신에 노드 에이전트를 따로 설치했다면 controller(`up`·`start`를 실행한 머신)를 먼저 올리고 노드를 곧 이어 올린다. [에이전트 갱신](#장애-대응-runbook)
  - 예: 비밀정보 분석기가 읽었다고 보이지 않은 파일을 모델 입력에서 빼는 노드([A117](DECISIONS.md))를 그 처리를 모르는 이전 controller 아래에서 돌린다고 하자. 노드는 파일을 뺀다. 그러나 그 controller의 보고서는 비밀값 선별 상태를 "screened"로 보이고 뺀 파일 목록을 보이지 않는다. 새 이유가 든 검토 기록은 받지 못할 수 있다.
  - **v0.1.3 노드와 새 controller.** 노드는 작업의 모르는 필드를 무시하고 분석한다. 그 노드가 맡은 run에는 v0.1.3 뒤에 더한 노드 쪽 기능이 없다.
    - PR 검토는 변경 내용 없이 한다. [PR 변경 내용](REVIEW.md#pr-변경-내용)
    - 저장소 설정 파일을 읽지 않는다. 보고서 `repository_settings`가 `not_recorded`다.
    - 입력을 알리지 않으므로 예약 실행을 생략하지 않는다.
    - Go 빌드 캐시·분석기 동시 실행·노드 보존 정리가 없다.
    - 운영자의 복구 확인에 답하지 않는다. 보호는 유지된다.
  - **새 노드와 v0.1.3 controller.** 지원하지 않는다. v0.1.3 controller는 노드 요청 본문을 모르는 필드를 거절하며 읽고, 새 이벤트(`inputs_identified`)와 경로(`snapshot-releases`, `retention-sweeps`)를 모른다.
    - 알려진 것은 입력 보고가 거절되면 워커가 그냥 분석한다는 것, 그리고 controller의 표지가 없으면 노드가 이전 형태로 일한다는 것이다.
    - 표시용 발췌 묶음은 `job.source_excerpt_editions`가 없으면 이전 판(창 128개 이하)만 쓴다.
    - 저장소 설정 파일은 `job.repository_settings`가 없으면 읽지 않는다.
    - PR의 지운 줄은 `removed_scan`이 없으면 하나도 보내지 않는다.
- **노드의 gitleaks.** PR 실행의 AI 코드 검토는 PR이 지운 줄을 함께 받는다. 노드는 그 파일의 merge base 판을 gitleaks로 검사해 깨끗한 파일의 지운 줄만 보낸다. gitleaks가 없는 노드(`--gitleaks` 또는 서비스가 찾은 도구)는 지운 줄을 보내지 않고 보고서 변경 범위에 `base_not_scanned`(`tool_not_configured`)를 남긴다. [분석기](ANALYZERS.md)
- **서비스가 OpenCode 실행 파일의 사본을 둔다.** [OpenCode 판 고정](#opencode-판-고정)
  - 관리형 설치의 `up`·`start`는 버전 확인을 통과한 OpenCode를 `<state_dir>/opencode/`에 복사하고 워커는 그 사본을 부른다.
  - 첫 `up` 뒤에는 사용자가 OpenCode를 갱신해도(`opencode upgrade` 등) 서비스가 쓰는 판은 그대로다.
  - 새 판을 쓰려면 확인한 뒤 `codeye up --refresh-opencode`를 실행한다. 다시 복사가 실패하면 쓰던 사본을 유지하고 종료 코드 5다.
  - 대화형 셸의 `up`과 다른 PATH로 뜬 systemd 서비스가 서로 다른 원본을 보면 원본이 기록과 달라 `opencode_copy_unused`가 남는다. 설정의 `agent.model.opencode`에 경로를 적어 둔다.
- **OpenCode 2.x를 지원한다.** 서비스 머신의 OpenCode가 2.x로 갱신되어 있어도 검토가 `opencode_version_unsupported`로 끝나지 않는다. 시험한 릴리스는 `1.19.5`·`1.19.6`·`2.4.5`·`2.6.3`이고 그 밖의 판은 `opencode_version_untested`를 남긴다.
  - 2.x에서는 `/etc/opencode` 같은 시스템 설정 디렉터리에 항목이 있으면 도구 차단을 보장할 수 없어 호출하지 않고 `opencode_system_config_present`로 끝난다(검토가 모두 같은 사유로 끝나면 이 디렉터리부터 본다).
  - 2.x는 `opencode auth login`의 키 저장소(`opencode.db`)를 읽지 않으니 키는 CODEYE의 키 파일이나 설정 파일로 준다(읽을 키가 없고 그 저장소가 있으면 `up`·`start`·`model probe`가 `opencode_store_not_read`로 알린다).
  - provider ID가 `openai`인 모델은 OpenCode 2.x가 선언한 출력 상한을 요청에서 지우며 그 사실이 `model_setting_not_applied`로 남는다. [OpenCode 2.x](REVIEW.md#opencode-2x)
- **등록된 모델 고르기와 기본 설정 파일.** OpenCode 설정 파일(1.x `provider`, 2.x `providers` 형식)에 등록한 모델을 서비스 설정의 `agent.model.config_file`과 `name`으로 고르거나 **관리 > OpenCode 연결**의 목록에서 고른다.
  - `config_file`을 비우면 서비스 계정의 기본 `~/.config/opencode/opencode.json`(없으면 `.jsonc`)을 읽는다.
  - 기본 설정 파일은 워커가 시작할 때 정해지므로 새로 두거나 바꾼 뒤에는 서비스를 다시 시작해야 돌고 있는 워커가 본다.
  - 가져오는 것은 고른 모델의 연결(주소, 키, 머리글, 제한시간, 호환 설정)뿐이다.
  - 키·토큰 모양의 모델 이름은 설정 저장과 연결 확인에서 `model_name_invalid`로 거부되므로, 이전에 그런 이름을 저장해 두었다면 바꾼다. [모델 설정](GUIDE.md#모델-설정)
- **업그레이드 뒤 첫 예약 실행은 분석한다.** 어느 업그레이드 뒤에도 예약마다 첫 실행은 한 번 분석한다. [입력이 같은 예약 실행의 생략](EXECUTION.md#입력이-같은-예약-실행의-생략)
  - migration 전의 run에는 입력 기록이 없다(`basis_key_missing`).
  - 워커 실행 파일과 보고서 생성기 판도 비교 키에 들어 있다(`inputs_changed:environment`, `basis_builder_differs`).
  - 그 뒤 입력이 같은 예약 실행은 `skipped`(`inputs_unchanged`)로 끝날 수 있다.
  - 생략은 서비스 전체는 관리 > 서비스에서, 예약마다는 `skip_unchanged`로 끈다.
- **기본으로 켜지는 동작.**
  - 분석할 저장소 루트에 `.codeye.yml`이 있으면 적용한다. 분석을 좁히기만 하고, 프로젝트 설정에서 무시하게 할 수 있다. [저장소 설정 파일](GUIDE.md#저장소-설정-파일codeyeyml)
  - 결과 댓글을 남기는 PR 실행은 변경 줄 댓글도 남긴다. 기본 최대 10개이고 프로젝트 설정 **고급 > 변경 줄 댓글**에서 정한다. [변경 줄 댓글](GITHUB.md#변경-줄-댓글) · [권한 확인](GITHUB.md#권한-확인)
    - fine-grained 토큰은 Pull requests: Read and write가 있어야 한다. 없으면 줄 댓글만 실패로 남고 결과 댓글은 게시된다.
    - 관리 > Git 공급자의 **권한 확인**으로 미리 본다.
  - 보존 정리가 `report` 방식으로 돈다. 대상을 세기만 하고 아무것도 지우지 않는다. [보존 정리](#보존-정리)
  - 노드가 프로젝트마다 Go 빌드 캐시를 유지한다(10 GiB와 `quota.cache_bytes`의 4분의 1 중 작은 값까지, `agent.go_build_cache`). [Go 빌드 캐시](ANALYZERS.md#go-빌드-캐시)
  - 한 실행 안에서 읽기 전용 분석기가 함께 돈다(`agent.analyzer_slots`). 메모리가 작은 머신은 낮춘다. [분석기 동시 실행](EXECUTION.md#분석기-동시-실행)
  - 프로젝트 삭제는 백그라운드 작업으로 진행된다. 크기 때문에 거절하던 `PROJECT_TOO_LARGE_TO_DELETE`는 없다.

### 같은 schema의 이전 빌드로 되돌릴 때

migration 번호가 같은 이전 빌드로 실행 파일만 되돌릴 때의 조치다. DB는 그대로 쓰지만 새 빌드가 쓴 기록 일부를 이전 빌드가 읽지 못한다.

**PR 설명을 고정한 run과 이전 배포판.** 보고서 생성기 33부터 controller는 pull request run을 고정할 때 PR 설명을 run의 고정 기록(`runs.pull_request` JSON)에 `body`(잘렸으면 `body_truncated`)로 함께 저장한다([PR 변경 내용](REVIEW.md#pr-변경-내용)).

- 이보다 이전 배포판의 controller는 이 기록을 모르는 필드를 거절하는 엄격한 디코더(`domain.ParsePullRequest`)로 읽으므로, 설명이 비어 있지 않은 PR run의 고정 기록을 읽지 못한다.
- 그 controller에서는 그런 run이 대기 중이면 노드에 배정되지 않고 대기열에 남는다(claim).
- 작업은 끝났지만 보고서를 아직 게시하지 않은 run은 게시가 `invalid`로 실패한다.
- 결과 댓글은 게시 대기 목록을 읽는 단계가 오류로 끝나므로 그 run뿐 아니라 같은 때 대기 중인 다른 PR run의 댓글도 게시되지 않는다.
- run 조회(`GET /runs/{id}`)와 댓글 미리보기처럼 고정 기록을 읽는 요청도 그 run에서 오류로 끝난다.
- 이미 게시한 보고서 리비전의 내용은 바뀌지 않는다. 설명이 비어 있는 PR run과 PR이 아닌 run은 영향이 없다.
- 노드에서 계산한 변경 문맥(`change_context`)이 든 검토 기록은 controller가 그 기록을 읽는다고 알린 run에서만 생기므로(`change_context` 표지), 섞인 판 사이에서는 문제가 되지 않는다.
- DB 변경을 담지 않은 판이라 migration 없이 이전 실행 파일로 되돌릴 수 있다.
- 위 run을 다시 읽어야 하면 되돌리기 전에 대기 중인 PR run을 끝내거나 취소하고, 백업한 뒤 다음처럼 두 필드를 지운다. 지운 run의 설명은 복구되지 않는다. 이미 만든 보고서는 그대로다.

```sql
UPDATE runs SET pull_request = pull_request - 'body' - 'body_truncated' WHERE pull_request ? 'body';
```

**저장소 설정 파일과 이전 배포판.** 보고서 생성기 34부터 프로젝트 분석 선택에 `ignore_repository_settings`가 생겼고, controller는 claim 응답의 `job.repository_settings`로 자기 보고서 생성기가 result manifest의 저장소 설정 기록을 읽는다고 알린다([A114](DECISIONS.md)).

- 워커는 이 표지가 있는 run에서만 설정 파일(PR이면 기준 커밋의 파일)을 읽어 적용하고 기록을 싣는다.
- 표지가 없는 이전 controller에 붙은 새 노드는 설정 파일을 읽지 않고 기록도 싣지 않으므로, 그 run은 설정 파일이 없던 때와 똑같이 분석되고 result manifest도 거절되지 않는다.
- 이전 controller는 분석 선택을 엄격하게 읽으므로 `ignore_repository_settings: true`를 저장한 프로젝트의 선택 전체를 꺼짐(모두 `false`)으로 읽는다.
- 되돌리기 전에 그 프로젝트들의 **저장소 설정 파일 적용**을 눌러 스위치를 끄면 필드가 저장되지 않는다. DB 변경은 없다.

**생성기 34의 보고서와 되돌린 실행 파일.** 저장된 보고서 리비전은 `report.OpenStored`로만 열리고, 이 경로는 모르는 필드를 거절하는 엄격한 디코더(`report.Decode`)를 쓴다.

- 생성기 34는 설정 파일이 있든 없든 모든 리비전에 `repository_settings` 절을 쓰므로, 생성기 33 이하의 실행 파일로 되돌리면 생성기 34가 만든 리비전은 하나도 열리지 않는다.
- 보고서 화면·API·내보내기·비교·추세가 그 리비전에서 `invalid`로 끝나고, `codeye report verify`는 `not_a_report`로 나열한다.
- 리비전 자체는 바뀌지 않으므로 다시 새 배포판으로 올리면 그대로 열린다.
- 이전 판에 머물러야 하면 필요한 프로젝트를 다시 분석해 이전 생성기의 리비전을 만든다.
- 생성기 34의 리비전을 지우지 않는다.

**복구한 모델 답의 표지와 되돌린 실행 파일.** 모델 답을 복구해 읽은 호출이 있는 리비전은 `coverage.review_calls[].output_recovered`와 `code_review.recovered_calls`를 싣는다([A124](DECISIONS.md)).

- 두 객체 schema는 `additionalProperties: false`이고 `report.Decode`는 모르는 필드를 거절하므로, 이 필드가 없던 이전 실행 파일은 그런 리비전을 열지 못한다(화면·API·내보내기·비교·추세에서 `invalid`, `codeye report verify`는 `not_a_report`).
- 복구한 호출이 없는 리비전에는 이 필드가 없어 이전 실행 파일도 연다.
- 리비전 자체는 바뀌지 않으므로 다시 올리면 그대로 열린다.
- 검토 기록은 이전 실행 파일도 읽는다(`output_errors`는 코드 문자열 목록이다).

**공급자 실패 상세의 표지와 되돌린 실행 파일.** 공급자 때문에 끝난 모델 호출은 검토 기록의 `calls[]`와 보고서의 `coverage.review_calls[]`에 `provider_status`·`provider_error`·`provider_failure_earlier`를 싣는다([A136](DECISIONS.md)).

- 두 객체 schema는 `additionalProperties: false`다. controller는 검토 기록을 `domain.DecodeStrict`로, 저장 보고서를 `report.Decode`로 읽어 모르는 필드를 거절한다.
- 이 필드가 없던 v0.2.1은 그런 호출이 든 리비전을 열지 못한다. 화면·API·내보내기·비교·추세에서 `invalid`이고, `codeye report verify`는 `not_a_report`다.
- 그런 호출의 검토 기록을 올린 노드의 단계는 `artifact_rejected:<task>`와 `result_rejected`가 된다.
- 공급자 때문에 끝난 호출이 없는 리비전과 기록에는 이 필드가 없어 v0.2.1도 연다. 리비전 자체는 바뀌지 않으므로 다시 올리면 그대로 열린다.

**PR이 지운 줄의 merge base 검사와 이전 배포판.** 이 검사(A116)를 하는 controller는 PR 작업에 `removed_scan`을 실어 보내고, 노드는 그때만 검사하고 지운 줄을 보낸다.

- 그 검토 기록에는 `change_context.base_scan`과 새 이유(`base_secret`·`base_not_scanned`)·제약(`removed_lines_secret_scanned`)이 들 수 있다.
- 이전 배포판의 controller는 검토 기록을 엄격하게 읽으므로, 되돌린 뒤에는 그런 기록을 가진 run의 보고서를 다시 만들 수 없다(이미 게시한 리비전은 그대로 열린다).
- 노드만 이전 배포판이면 merge base 검사 없이 패턴 검사만 거친 지운 줄을 보내고 새 controller가 그 기록을 읽는다.
- 마이그레이션은 없다.
- 지운 줄이 모델에 가려면 노드에 gitleaks가 설정되어 있어야 한다. `--gitleaks`, 또는 서비스가 찾은 도구다. [분석기](ANALYZERS.md)
- 없으면 PR의 지운 줄은 보내지 않고 보고서 변경 범위에 `base_not_scanned`(`tool_not_configured`)로 남는다.

**표시용 발췌 묶음과 이전 controller.** 새 노드가 이전 controller에 붙어도 발췌가 사라지지 않는다. controller만 되돌리면 새 판의 묶음은 읽지 못한다. [근거 발췌](REPORT.md#근거-발췌와-문서-대조)

- controller는 claim 응답의 `job.source_excerpt_editions`로 자기 보고서 생성기가 읽는 표시용 발췌 묶음의 판을 알린다.
- 워커는 거기에 있는 판만 쓴다. 이 필드가 없는 이전 controller에는 이전 판(창 128개 이하)만 쓴다.
- controller만 이전 배포판으로 되돌린 보고서에는 `source_excerpts_unreadable:<이유>`가 붙는다. 일반 한계 `controller_holds_no_snapshot_bytes`는 붙지 않는다. `edition_unknown`은 워커가 더 새것이라는 뜻이다.

## 저장 영역과 상한

| 영역 | 측정 대상 | 적용 근거 |
|---|---|---|
| `snapshot` | `agent/data/acquire-*`(그 안의 `workspace` 제외) | 에이전트가 직접 잰다. heartbeat `storage_quota_exceeded` |
| `workspace` | `agent/data/acquire-*/workspace`, `agent/data/ws-*` | 같음 |
| `cache` | `agent/workers`(워커 home·scratch), `agent/t`(테스트 명령의 home·temp), `agent/cache`(프로젝트별 [Go 빌드 캐시](ANALYZERS.md#go-빌드-캐시) `agent/cache/go-build` 포함), 받은 의존성(`state_dir/cache/deps` 또는 `agent.dependencies.cache_dir`), `agent.go_mod_cache`. 겹치는 디렉터리는 한 번만 센다 | 같음. 아래 `cache` 영역의 규칙 |
| `logs` | `state_dir/logs` | 같음(`--storage-log-dir`) |
| `artifacts` | controller 산출물 | DB 집계. `artifacts`에서 sha256마다 한 번 센 크기 합 |

`cache` 영역의 규칙:

- 의존성 받기는 시작할 때 이 영역을 재고 남은 공간만큼만 받는다.
- 프로젝트 Go 빌드 캐시는 이 영역의 가장 낮은 순위다.
- 캐시 합이 quota의 4분의 1을 넘거나 영역이 quota의 90% 이상이면 에이전트가 쓰지 않는 캐시를 오래된 순으로 지운다.
- 영역이 90% 이상인 동안 새 attempt는 프로젝트 캐시를 받지 않는다.
- 의존성 받기는 공간이 모자라면 먼저 쓰지 않는 빌드 캐시를 지우게 한 뒤 다시 잰다.
- 그래도 모자라는 것은 실행 중인 attempt가 쓰는 캐시가 차지한 동안뿐이다. 그때는 `cache_quota_exceeded`로 기록된다.

- 측정은 symlink를 따라가지 않고 파일 자체 크기를 센다. 읽지 못한 항목이 있으면 `incomplete`로 표시한다.
- 에이전트는 30초마다 잰다. 사용량이 상한 이상인 영역을 heartbeat에 보낸다. 상한이 없으면 필드를 보내지 않아 heartbeat 바이트가 바뀌지 않는다. 그 사이의 사용량은 반영되지 않는다.
- **거절 지점.** `ClaimAttempt` 트랜잭션 안에서 판정한다.
  - 노드가 보고한 영역이 하나라도 있으면 그 노드는 새 claim을 받지 않는다(204).
  - `artifact_quota_bytes`가 있고 확정 산출물 합이 그 이상이면 어떤 노드도 새 claim을 받지 않는다.
  - 대기 중인 run의 `progress.waiting_reason`은 `storage_quota_exceeded`다.
  - 판정 순서는 기존 검사(`request_unavailable`부터 `project_limit`까지) 뒤에 `pool_paused` → 전역 상한 `capacity_full` → 산출물 상한 또는 "여유 있는 호환 노드가 모두 저장 상한"이면 `storage_quota_exceeded` → 그 밖의 여유 부족 `capacity_full`이다.
- **보호.** 실행 중인 attempt는 중단하지 않는다. 그래서 그 attempt의 업로드로 상한을 넘을 수 있다. 확정된 산출물과 보고서는 지우지 않는다.
- **받은 의존성.** `cache/deps`는 run이 끝나도 남아 다음 run이 다시 받지 않게 한다. 자동으로 지우지 않는다. 공간이 필요하면 에이전트를 멈춘 뒤 그 디렉터리를 지운다. 파일은 쓰기 가능하게 받으므로 일반 삭제로 지워진다. 다음 run은 처음부터 다시 받는다.
- **정리.** 상한에 닿았다고 따로 지우지 않는다. 공간은 [보존 정리](#보존-정리)로 비운다.
  - `codeye cleanup`의 dry run으로 대상을 확인하고 `--apply`로 한 번 지운다.
  - 또는 주기적 정리를 `apply`로 켠다. `apply`는 기본값이 아니고, 오래된 원시 도구 출력과 노드 사본을 지운다.
  - 참조 없는 임시 업로드(DB 기록 전에 실패한 업로드 파일) 정리는 없다.
- **측정과 적용의 구분.** `status`는 영역별 `basis`(`node_heartbeat`·`database_accounting`)를 보여 준다. `doctor`는 디렉터리를 지금 직접 재므로 적용 값과 다를 수 있다. 특히 artifacts의 디렉터리 크기와 DB 집계는 다르다.
- 상한 조정: 설정을 바꾸고 `codeye stop`·`codeye start`. 운영자 CLI `codeye scheduler set --artifact-quota-bytes N`(0이면 제거)도 있다.

저장은 [migration 0009](../migrations/sql/0009_storage_quota.sql)의 `nodes.storage_quota_exceeded`(영역 배열, 기본 빈 배열)와 `scheduler_limits.artifact_quota_bytes`(NULL 또는 양수)를 쓴다.

## 백업과 복원

```text
codeye backup  [--config PATH] [--output DIR] [--format text|json]
codeye restore [--config PATH] --from DIR [--format text|json]
```

백업은 전체 세트만 만든다. 코드는 [internal/backup](../internal/backup/backup.go), [internal/pgtool](../internal/pgtool/pgtool.go)다.

- 세트에는 프로젝트 이름·경로·보고서와 웹 계정의 비밀번호 해시 등 운영 데이터가 들어 있다.
- 설정 파일, 모델·GitHub 인증 파일, TLS 키 등은 세트에 없다. 별도로 보관한다.
- 사용자의 개인 Git 토큰(`secrets/github-users/`)도 세트에 없다.
  - 복원한 서비스에서는 그 토큰이 계정 화면에 `unavailable`(읽을 수 없음)로 보인다.
  - 그 사용자의 프로젝트는 플랫폼 토큰으로 넘어가지 않고 `git_personal_token_unavailable`로 실패한다.
  - 사용자가 토큰을 다시 저장하거나 지운다. 같은 머신에서 파일을 옮겨 둘 수도 있으나 권장하지 않는다.
- 백업 디렉터리 보호(권한·위치·외부 보관)는 운영자 책임이다.

한계: 증분, 압축, 암호화, 보존 개수, 자동 예약 백업은 없다.

### 백업

출력 디렉터리는 없거나 비어 있어야 한다. 기본 위치는 `<backup_dir>/codeye-<UTC 시각>`이고 설정이 없으면 `<state_dir>-backups` 아래에 둔다. 서비스 운영 중에도 백업할 수 있다. 정지 뒤 백업하면 진행 중인 실행의 복구가 필요 없다.

- DB 덤프와 확정 산출물 목록은 같은 논리 시점에 읽는다.
- 파일마다 SHA-256과 크기를 확인해 복사하며, 마지막에 `manifest.json`을 쓴다. manifest가 있는 세트만 유효하다.
- 백업이 끝났어도 text·JSON 안내를 출력하지 못하면 명령은 종료 코드 1을 반환하고 표준 오류에 저장한 경로를 남긴다.
- 백업은 서비스 lock을 잡아 start·stop·restore와 겹치지 않는다.
- `pg_dump`의 주 버전은 DB 서버와 같거나 높아야 한다.

**인증정보.**

- `pg_dump`·`pg_restore`는 관리형 cluster의 프로그램 디렉터리, external 모드면 `database.postgres_bin_dir`에서만 찾는다.
- argv에는 플래그와 파일 경로만 들어간다. 연결 정보는 자식 환경의 `PGHOST`·`PGPORT`·`PGUSER`·`PGPASSWORD`·`PGDATABASE`·`PGSSLMODE`·`PGSSLROOTCERT`로만 전달한다.
- `PGPASSFILE=/dev/null`로 사용자 `.pgpass`를 읽지 않게 하고, cwd는 임시 디렉터리다.
- 오류 문구의 비밀번호는 `[REDACTED]`로 바꾼다.
- URL 규칙은 controller와 같다. loopback만 `sslmode=disable`, 그 외는 `verify-full`이다.

### 복원 실행

새 `state_dir`를 지정한 복원용 설정 파일을 따로 준비한다. 외부 DB라면 빈 전용 DB를 만들고 `CODEYE_DATABASE_URL`을 복원 대상에 맞춘다. 복원 뒤 외부 DB의 schema 갱신이 필요하면 `up` 전에 같은 URL로 `codeye migrate`를 실행한다.

```sh
codeye restore --config "$HOME/.config/codeye/restored.json" --from /mnt/backup/codeye-restore-point
```

복원이 끝나면 `codeye up --config "$HOME/.config/codeye/restored.json"`으로 시작한다.

### 복원 전 검증

- 대상 설치가 실행 중이거나 불일치하면 거부한다. 대상 `state_dir`에 `agent/node.json`이나 `admin.json`이 있으면 거부한다. 새 `state_dir`가 필요하다.
- 세트 검증: manifest를 엄격하게 읽고 형식을 확인한다. dump와 목록의 hash·크기, 목록 정렬, 각 내용의 hash·크기, 총계를 확인한다. 하나라도 다르면 대상에 아무것도 쓰지 않는다.
- manifest의 migration 버전이 이 바이너리보다 높으면 거부한다. 낮으면 복원 뒤 관리형 모드의 `up`·`start`가 migration을 적용하고(먼저 `pg_dump` 사본), external 모드의 start는 `codeye migrate`를 요구한다.
- 대상 DB의 현재 schema에 표가 하나라도 있으면 거부한다(`not empty`). 대상 산출물 디렉터리에 파일이 있으면 거부한다. 병합이나 덮어쓰기는 ID 충돌과 근거 혼합 위험이 있어 하지 않는다.

### 복원과 fencing

1. 내용을 산출물 저장소의 쓰기 경로(`artifactstore.Put`)로 넣는다.
2. `pg_restore --list` 결과에서 `SCHEMA public`·`COMMENT ON SCHEMA public` 항목을 뺀다. 그 목록으로 `pg_restore --use-list --exit-on-error --single-transaction --no-owner --no-privileges`를 실행한다.
3. 복원된 행 수가 manifest와 같은지 비교한다. 확정 산출물 행마다 내용이 있는지 다시 hash해 확인한다.
4. **fence.** 한 트랜잭션에서 모든 노드를 철회하고 그 워커를 `stopped`로 둔다. 모든 세션을 철회하고, 쓰지 않은 로그인 토큰을 사용 처리하고, 쓰지 않은 등록 토큰을 철회한다. `leased` attempt는 lease를 지금으로 끝낸 뒤 기존 만료 경로(`ExpireAttempt`)로 `recovery_required`로 둔다. 예약은 유지한다. 대기 중인 run, 예약, 이미 만든 예약 회차는 그대로라서 같은 회차가 다시 만들어지지 않는다.
5. `admin.json`에 manifest의 사용자 ID를 쓴다.

실패하면 복원 과정에서 쓴 대상 산출물을 비운다. `pg_restore`가 성공한 뒤 다른 단계에서 실패했다면 새 빈 DB와 새 `state_dir`를 준비해 다시 복원한다.

복원 뒤 `codeye up`(또는 `start`)은 새 노드로 등록한다. 이전 노드 credential과 세션은 거부된다. 이전 epoch의 lease 갱신은 `ErrStaleAttempt`다. 복원 시점에 실행 중이던 run은 `recovery_required`로 남고 예약을 쥔다. 원본 설치의 그 프로세스가 끝났는지(원본을 `codeye stop`했는지) 확인한다. 그 뒤 실행 화면의 "확인을 기록하고 다시 실행"이나 `codeye run recover --id RUN_ID --confirm-cleanup`으로 정리를 확인하면 예약이 풀리고 같은 요청의 새 run이 들어간다. 정지 뒤에 백업하면 이 경우가 생기지 않는다.

## 관측성

**측정 대상(설계 계약).** 웹/API 지연, queue wait, active/idle/draining workers, capacity 부족 이유, attempt retry, stale write 거부, tool failure/parser failure, 모델 latency/429/timeouts, artifact queue/용량, 보고서 생성 실패를 측정한다. endpoint별 모델 사용량은 공급자가 제공한 값과 추정치를 구분한다. 코드·프롬프트 전문을 일반 운영 로그에 넣지 않는다.

**지금 구현된 것.** 메트릭 수집·내보내기 endpoint는 없다. 운영자가 볼 수 있는 값은 다음이다.

- `codeye status`와 `GET /api/v1/ready`(DB 연결, schema 상태, 503 사유 `database_unavailable`·`schema_outdated`·`schema_newer`·`schema_inconsistent`).
- run의 이벤트와 진행률, `waiting_reason`(`execution_unavailable`, `pool_paused`, `capacity_full`, `project_limit`, `storage_quota_exceeded` 등), 노드 heartbeat와 워커 상태(`codeye node list`, `codeye pool list`).
- 모든 응답의 `X-Request-ID`, `state_dir/logs/controller.log`·`agent.log`. 로그와 출력에 DB 비밀번호와 토큰은 나오지 않는다.

## 장애 대응 runbook

상황마다 운영자가 보는 것, 할 일, 확인 방법을 적는다. "훈련" 열은 `scripts/test_postgres.py --ops-drill`(TC-255)과 `--multinode`(TC-250~254)의 결과다. 시간은 한 WSL2 호스트에서 잰 값이고 보장값이 아니다.

| 상황 | 보이는 것 | 할 일 | 확인 | 훈련 |
|---|---|---|---|---|
| 모델 endpoint 실패 | `codeye model probe`가 `FAILED at request: …`. run은 `partial`이고 모델이 하는 단계에 "모델이 답하지 않았다"가 남는다. [표 아래](#모델-endpoint-실패) | 공급자 상태·키 파일·`base_url`을 고친다. 재시작은 필요 없다(키 파일은 호출마다 읽는다). 고친 뒤 다시 시도 | `model probe`가 `OK`, 다음 run의 단계에 그 이유가 없다 | D1: HTTP 500에서 run 704초, 열세 단계가 모두 못 함이고 정적 분석의 발견은 남음 |
| 노드 offline(사망) | `codeye node list`의 `last_heartbeat_at`이 20초보다 오래됨. 실행 중이던 run은 lease 만료 뒤 `recovery_required`. [표 아래](#노드-offline사망) | 노드가 돌아오면 기다린다. 돌아오지 않으면 프로세스가 없는지 확인한 뒤 `codeye run recover --id RUN_ID --confirm-cleanup` | 출력의 `retry`가 `same_run`·`new_run`이고 그 run이 끝난다. 감사 `run.recovery_confirmed` | D2·TC-251: SIGKILL 뒤 `recovery_required` 34~35초, 확인 뒤 다른 노드에서 끝남 |
| 노드와 controller 사이 연결 끊김 | 노드 stale, 노드 로그 `heartbeat_failed`·`lease_lost`. run은 `recovery_required` | 연결을 복구한다. 노드가 돌아오면 정리 보고로 run이 `failed`가 된다. 같은 run은 그 사이 다른 노드에서 실행되지 않는다 | 노드 로그 `cleanup_reported accepted=true`, run `failed`, `POST /runs/{id}/retry`로 다시 실행 | TC-252: 차단 → `lease_lost` 19초, 복구 → `failed` 1초 미만 |
| DB unavailable | `GET /api/v1/ready`가 503 `database_unavailable`, 화면·API가 503. 노드 로그 `heartbeat_failed reply_code=unavailable` | PostgreSQL을 되살린다. controller·에이전트는 재시작하지 않아도 다시 연결한다. lease 여유(20초)보다 오래 끊겼으면 진행 중 작업은 에이전트가 멈췄고 DB가 돌아온 뒤 `failed`가 된다 | `/ready` 200, `codeye doctor`의 database `available`, 정합성 질의(아래) 0건, 새 run이 끝남 | D3: 8초 중단은 작업이 그대로 끝남. 40초 중단은 `lease_lost` 20초, DB 복귀 뒤 4.7초에 `failed` |
| 도구 버전이 바뀜·도구가 사라짐 | 비교의 차이 행 `tool:<analyzer>:version`. 사라진 도구의 작업은 `unsupported`(`tool_not_configured`), 그 진단은 `absent_unverified`(사유 `check_failed`)이며 `resolved_observed`가 아니다 | 의도한 변경이면 둔다. 아니면 에이전트의 도구 경로를 고치고 다시 띄운다 | `codeye tools`·`doctor`의 도구 버전, 다음 비교 | D4: ruff 0.16.3→0.16.4 차이 행, ruff를 뺀 run의 진단 1건 `absent_unverified` |
| 작업 중 max workers 축소 | `codeye pool list`의 `capacity_state=over_target_draining`, `drain_worker` 명령 | 기다린다. 실행 중 작업은 끝까지 돈다. 급하면 run을 취소한다(강제 종료는 없다) | 상태가 `healthy`, 워커 수 ≤ 새 상한, 취소 명령 없음 | D5: 축소 0.4초 뒤 drain, 두 run 모두 첫 attempt로 끝남 |
| 산출물·노드 저장 상한 도달 | 대기 run의 `storage_quota_exceeded`, `codeye status`의 `exceeded`. 기존 보고서는 열린다 | 상한을 올리거나 [보존 정리](#보존-정리)로 공간을 비운다 | 대기 run이 시작됨 | D6: 상한 해제 뒤 바로 시작. D9: 40일 지난 원시 산출물 정리 0.1초 |
| 실행 중 백업을 복원함 | 복원본에서 그 run이 `recovery_required`(fence `runs_recovery_required`) | 원본 설치가 멈췄는지 확인한 뒤 정리를 확인한다(`codeye run recover --id RUN_ID --confirm-cleanup --config PATH`, 복원본의 설정) | 새 run이 끝나고 예약이 풀림 | D7: 백업 0.1~0.3초, 복원 0.2~0.4초(작은 데이터), CLI로 확인 뒤 새 run |
| 사용자 비활성화·구성원 제거 | `codeye user disable`, `DELETE /projects/{id}/members/{user}` | — | 다음 요청이 401(비활성)·404(구성원 아님), 열린 SSE는 `event: closed`(`unauthenticated`·`access_revoked`) | D8: 두 stream이 0.5초 안에 닫힘 |
| 노드 철회 | `codeye node revoke --id NODE_ID`. 실행 중 에이전트는 작업을 취소하고 종료 코드 4로 끝난다 | 그 노드의 run은 정리 보고를 못 보내므로 `recovery_required`로 남는다. 노드 프로세스가 끝났는지 확인하고 정리를 확인한다 | `node list`의 `revoked_at`, run이 다시 실행됨 | D8: 철회 4.9초 뒤 종료 코드 4, 남은 프로세스 없음 |
| 에이전트 갱신 | — | `SIGUSR1`(`codeye up`의 에이전트는 `codeye stop`)로 drain → 종료(코드 0) → 바이너리 교체 → 같은 `--state-dir`·`--controller`로 시작. 등록 token은 필요 없다 | `node list`의 같은 `id`와 `protocol_version`, 새 run을 받음 | TC-254: 다시 빌드 7.5초, 시작 → run 끝 5.2초 |
| stop이 `recovery_required` | `codeye stop`의 `outcome` | `status`·로그 확인 후 `codeye stop` 반복. 프로세스를 강제 종료하지 않는다. 끝내 남은 run은 위 "노드 offline"처럼 정리를 확인한다 | `status`가 `stopped` | TC-125 |
| NFS 지연 | 소스 확보 timeout, `source_unstable` | 원본 경로·권한을 확인한다 | 다음 run의 확보 | — |

**DB 정합성 질의.** DB가 돌아온 뒤 sweep(5초) 한 번이 지나면 다음이 모두 0이어야 한다.

```sql
SELECT count(*) FROM attempts WHERE status='leased' AND expires_at < clock_timestamp();
SELECT count(*) FROM capacity_reservations c JOIN attempts a ON a.id=c.attempt_id
 WHERE c.released_at IS NULL AND a.status='released';
SELECT count(*) FROM runs r WHERE r.status='running'
 AND NOT EXISTS (SELECT 1 FROM attempts a WHERE a.run_id=r.id AND a.status='leased');
```

**하지 않는 것.** 두 controller를 같은 DB에 띄우지 않는다(지원하지 않음, A51). 정리를 확인하지 못한 run을 시간이 지났다고 다시 실행하지 않는다. 노드 프로세스를 원격으로 죽이지 않는다(SSH 없음).

표에서 줄인 두 행의 자세한 내용이다.

### 모델 endpoint 실패

- `codeye model probe`는 공급자가 답했으면 `(the model provider answered HTTP 530, provider.internal)`처럼 상태와 오류 종류를 붙인다.
- run은 정적 분석을 마치고 `partial`이 된다.
- 모델이 하는 단계는 못 함이나 일부로 끝나고 이유와 푸는 방법을 적는다. 응답이 없으면 "모델이 답하지 않았다", 인증을 거부하면 "모델 공급자가 인증 정보를 거부했다"다.
- 처음부터 답하지 않는 공급자는 첫 대화만 10분까지 기다리고 run이 12분쯤에 끝난다. 분석하다가 내려간 공급자는 대화마다 10분까지 기다리고, 세 대화가 이어서 실패하면 남은 단계를 묻지 않고 끝낸다. [분석 단계 실행](EXECUTION.md#분석-단계-실행)

### 노드 offline(사망)

- 그 노드만 할 수 있는 run은 `node_stale`·`no_capable_node`로 기다린다.
- 노드가 돌아오면 에이전트가 정리 보고를 보낸다. run이 `failed`가 되고 다시 시도할 수 있다.
- 돌아오지 않으면 그 노드에 그 run의 프로세스(`codeye worker`와 자식)가 없는지 확인한다. 그 뒤 `codeye run recover --id RUN_ID --confirm-cleanup`을 실행한다. 실행 화면의 확인 상자와 "확인을 기록하고 다시 실행"으로도 한다.

## 보존 정리

오래된 원시 산출물과 노드의 사본을 지우는 정리다. 두 가지 길이 있고 대상 규칙은 같다. controller와 노드 에이전트가 주기적으로 돌리는 정리와 운영자가 한 번 실행하는 `codeye cleanup`이다.

### 주기적 정리

설정 파일의 `retention`(위 [서비스 설정 파일](#서비스-설정-파일))이 정한다. 따로 띄운 controller는 `codeye serve --retention-mode report|apply|off --retention-every 24h --retention-older-than 720h`, 노드 에이전트는 `codeye agent`의 같은 플래그다. 주기는 1~720시간(에이전트는 1분부터), 기준은 1시간~36500일이고 범위 밖이면 시작하지 않는다.

- **기본은 `report`다.** 기준보다 오래된 대상을 세어 결과를 남기기만 하고 파일도 행도 지우지 않는다.
  - 앞서 `apply`가 지울 차례에 넣어 둔 파일도 지우지 않는다. 그 파일은 지울 차례를 기다리는 수(`files_queued`)로 보인다.
  - 그래서 배포판을 올려도 `apply`를 적기 전에는 지워지는 것이 없다.
  - `report`도 일은 한다. controller는 1분마다 할 차례인지 DB에서 확인하고 주기마다 오래된 원시 산출물 행을 최대 100,000개까지 센다.
  - 노드 에이전트는 시작 1분 뒤와 그 뒤 주기마다 자기 상태 디렉터리를 훑어 오래된 사본의 수와 크기를 재고 결과를 controller에 보낸다.
  - 이것도 원하지 않으면 `off`다.
- **`apply`는 켜야만 지운다.** 기본값이 아니다. [대상과 남기는 것](#대상과-남기는-것)
  - controller는 기준보다 오래된 끝난 run의 원시 도구 출력(`stdout`·`stderr`·`raw_output`·`other`) 내용과 그 파일을 지운다.
  - 노드 에이전트는 기준보다 오래된 snapshot 사본·작업 사본·은퇴한 에이전트 디렉터리를 지운다.
  - 지운 원시 출력은 되돌릴 수 없고 그 run은 "원시 증거가 삭제됨"으로 보인다.
  - 켜려면 `"retention": {"mode": "apply"}`(필요하면 `older_than_days`)를 적고 `codeye stop`·`codeye start`(또는 `up`)로 다시 시작한다. 먼저 `report`의 결과나 `codeye cleanup`의 dry run으로 대상을 확인한다.
- **controller.** 1분마다 할 차례인지 DB에서 확인한다. advisory lock으로 한 번에 하나만 돈다.
  - 할 차례는 직전 정리가 `every`보다 오래됐을 때, 또는 `apply`에서 상한에 닿아 남은 것이 있고 1분이 지났을 때다.
  - 한 번에 최대 1,000행씩 20번, 30초 안에서 끝낸다.
  - 대상은 `codeye cleanup`과 같다. 게시를 기다리는 run의 내용은 뺀다. 게시를 기다리는 run은 마지막 시도의 결과를 받았지만 보고서나 게시 거절이 아직 없는 run이다.
  - `apply`는 행에 `content_removed_at`을 적고 남은 행이 참조하지 않는 내용을 지울 차례(`retention_files`)에 넣는다. 그 뒤 같은 정리에서 200개씩 파일을 지운다.
  - 감사 `storage.retention_applied`(행위자 `system`)가 개수·바이트·기준 일수를 남긴다.
- **노드.** 에이전트가 시작 1분 뒤 첫 정리를 하고 그 뒤 `every`마다 한다. 대상은 `codeye cleanup --agent-state-dir`와 같다.
  - `apply`가 지운 것이 있고 상한에 닿았으면 1분 뒤 다시 한다. 지운 것 없이 상한에 닿았으면 다음 주기에 한다.
  - 디렉터리 훑기는 한 번에 1분, 200,000항목까지이고 거기서 멈추면 결과에 `more`와 `scan_cut_short`가 남는다(센 수는 일부다).
  - 대상을 고르는 데는 각 디렉터리의 바로 아래 항목만 보고, 크기는 그 뒤 남길 것을 뺀 대상만 남은 한도 안에서 잰다. 끝까지 보지 못한 디렉터리는 오래됐다고 판단하지 않는다.
  - `apply`의 정리 동안은 새 작업을 받지 않는다(훑기 1분과 지우기 30초까지).
  - 실행 중인 attempt가 있으면 snapshot 사본은 남긴다(`snapshots_kept_busy`).
  - 그 밖의 규칙은 하나다. 정리가 확인된 attempt의 것이라고 journal로 보일 수 없는 디렉터리는 나이만으로 지우지 않고 남기며, 결과의 `detail`에 `<종류>_kept_<이유>`로 센다.
  - 작업 사본(`ws-<attempt>`)은 journal이 그 attempt를 정리 확인(`confirmed`)으로 끝났다고 보일 때만 지운다.
    - 끝나지 않은 것은 `in_use`다.
    - 정리가 확인되지 않은 채 끝난 것은 `awaiting_operator`다. 그 run은 운영자의 확인을 기다린다.
    - journal이 모르는 것은 `unknown`이다.
    - journal 압축은 정리를 기다리는 attempt와, 작업 사본이 남아 있는 정리 확인된 attempt를 기록으로 둔다.
  - 운영자가 확인하고 노드가 닫은 attempt(`operator_confirmed`)의 작업 사본은 보통 규칙(나이)으로 지워진다.
    - `report`의 결과와 `codeye cleanup`의 목록은 그것을 `operator_confirmed`로 풀린 대상으로 센다. 종류는 `workspace_operator_confirmed`·`snapshot_operator_confirmed`·`retired_agent_operator_confirmed`다.
    - 다른 attempt가 정리를 기다리지 않을 때만 digest 없는 snapshot 사본과 은퇴한 디렉터리도 풀린다.
  - 정리를 기다리는 attempt가 있는 동안 digest 없는 snapshot 사본도 남긴다(`snapshot_kept_awaiting_operator`). 이 사본은 확정되기 전에 멈춘 소스 받기의 것이다. 첫 시도는 `acquire-*/workspace`에서 일하고 journal은 그 사본을 적지 않기 때문이다. 워커는 실패한 받기의 사본을 스스로 지우지 않는다.
  - 은퇴한 에이전트 디렉터리는 그 안의 journal이 모든 attempt를 정리 확인으로 보이고 모든 작업 사본을 알 때만 지운다. journal을 읽지 못하면 `unreadable`, journal 없이 사본이 있으면 `unknown`으로 남긴다.
  - 하위 항목을 읽을 수 없는 디렉터리는 자기 수정 시각으로 판단하지 않고 `unreadable`로 남긴다.
  - 프로젝트 [Go 빌드 캐시](ANALYZERS.md#go-빌드-캐시)는 그 프로젝트의 attempt가 기준보다 오래 시작하지 않았으면 `go_build_cache`로 세고 `apply`에서 지운다.
    - 그 프로젝트의 attempt를 워커가 쥐고 있으면 남긴다(`go_build_cache_kept_in_use`).
    - 캐시는 다시 만들 수 있으므로 지워도 다음 분석이 cold로 시작할 뿐이다.
    - 이와 별도로 에이전트는 5분마다 캐시 상한(위 `agent.go_build_cache`)과 `cache` 영역 상한을 보고 쓰지 않는 캐시를 오래된 순으로 지운다. 이것은 상한 유지라서 `report`에서도 한다.
  - **한계.** 다음 경우 그 작업 사본은 정리가 확인됐어도 `unknown`으로 계속 남는다. journal 파일이 없을 때, 또는 이전 빌드의 에이전트가 journal을 압축하며 작업 사본이 남은 attempt의 기록을 버렸을 때다. 지금의 압축은 작업 사본이 있는 동안 그 기록을 남긴다.
    - controller에 attempt의 정리 상태를 물을 노드 경로는 없다. 운영자가 `codeye cleanup`의 남긴 목록(`node_data.kept`)으로 확인하고, 그 run이 운영자 확인을 기다리지 않으면 손으로 지운다.
    - 운영자가 `codeye run recover`로 확인한 attempt는 노드가 그 확인을 받아 journal에 닫는 기록(`operator_confirmed`)을 남기면 보호가 끝난다([운영자 복구 확인](#운영자-복구-확인), A110).
    - 재등록 검사(`codeye start`의 journal 검사)는 기다리는 attempt로 재등록을 막지 않는다. 그 attempt를 닫는 journal 기록이 없어, 한 번 막으면 운영자가 디렉터리를 손으로 옮기기 전까지 계속 막히기 때문이다. 대신 은퇴한 디렉터리를 위 규칙으로 지킨다.
    - 닫는 기록이 없는 동안(노드가 아직 답하지 않았거나 기록된 프로세스가 살아 있음) 그 attempt의 작업 사본은 `awaiting_operator`로 남고, 주기적 정리는 digest 없는 snapshot 사본을, `codeye cleanup`은 모든 snapshot 사본을 남긴다.
  - **snapshot 해제.** snapshot 사본은 지우기 전에 controller에 묻는다(`POST /nodes/{id}/snapshot-releases`).
    - 끝나지 않은 run이 쓰는 사본은 남긴다(`snapshots_kept_needed`).
    - 지워도 된다고 답한 사본은 controller가 그 노드의 위치 기록을 먼저 지운다. 그래서 같은 snapshot의 다시 시도는 사라진 사본을 찾지 않고 소스를 새로 받는다.
    - 해제와 다시 시도는 같은 위치 행의 잠금으로 서로를 기다려, 해제가 이 판단을 하는 사이에 다시 시도가 끼어들지 못한다.
    - 폐기되지 않은 어떤 노드에도 위치 기록이 없는 snapshot에 묶여 대기하는 run은 controller가 `snapshot_unavailable`로 끝낸다. run 화면의 소스 단계에 그 사유가 보이고, 그 run의 다시 시도는 소스를 새로 받는다.
    - controller에 닿지 못하면 snapshot 사본은 남기고 `partial`(`controller_unreachable`)이다.
    - 한 번에 64개 디렉터리, 30초까지다. 결과는 `POST /nodes/{id}/retention-sweeps`로 보낸다.
- **보이는 것.** 정리마다 `retention_sweeps` 행이 남는다(방식, 기준, 대상 수와 바이트, 지운 수와 바이트, 실패 수, 남은 것이 있는지, 종류별 수).
  - 결과는 `succeeded`·`partial`·`failed`·`interrupted`이고, 다 하지 못했으면 사유(`storage_error`, `artifact_store_unavailable`, `backup_in_progress`, `artifact_files_busy`, `artifact_files_not_removed`, `controller_stopped`, `controller_unreachable`, `node_data_unreadable`, `node_data_not_removed`)가 있다.
  - `codeye status`(text·JSON의 `retention`), 관리자 화면의 서비스 탭, `GET /api/v1/admin/retention`이 최근 controller 정리와 노드마다 최근 정리, 지울 차례를 기다리거나 실패한 파일 수, 진행 중·실패한 프로젝트 삭제 수를 보인다.
  - 노드마다 정리의 `detail`에 운영자를 기다리는 attempt 수(`attempts_awaiting_operator`)와 운영자가 확인한 attempt 수(`attempts_operator_confirmed`)가 0이 아닐 때 있다. `codeye status`가 그것과 풀린 디렉터리 수를 한 줄로 보인다. 정리 시점의 수다.
  - 노드가 아직 답하지 않은 복구 확인은 `codeye status`의 "operator recoveries", `GET /admin/retention`의 `operator_recoveries`, `GET /runs/{id}`의 `operator_recoveries`에 보인다. 웹의 실행 화면도 "중단 확인과 노드의 답"으로 그린다. 노드 이름은 관리자에게만 보인다. [실행 화면](REPORT.md#웹-화면)
  - `codeye doctor`는 DB를 열지 않으므로 설정만 보인다.
  - 1시간 넘게 끝나지 않은 controller 정리는 다음 정리가 `interrupted`(`controller_stopped`)로 닫는다.
- **백업·업로드와 겹칠 때.** 산출물 파일 잠금 하나를 셋이 나눠 쓴다.
  - 백업은 스냅샷을 잡기 전에 공유 잠금을 잡고 복사가 끝날 때까지 쥔다. 풀지 못하면 그 DB 연결을 닫아 잠금을 쥔 채 pool로 돌아가지 않게 한다.
  - 노드가 올린 산출물의 행을 확정하는 트랜잭션도 공유 잠금을 잡고 파일이 그대로 있는지 확인한다. 그 사이 파일이 지워졌으면 행을 적지 않고 다시 시도할 수 있는 `UNAVAILABLE`(503)로 답하고, 노드 에이전트는 같은 바이트를 다시 올린다.
  - 파일을 지우는 쪽(이 정리, 프로젝트 삭제, `codeye cleanup`)은 배치마다 그 잠금을 배타로 최대 2초 시도하고 참조 확인과 파일 삭제를 그 안에서 한다. 잡지 못하면 지우지 않고 다음 차례를 기다린다.
  - 백업은 잠금을 쥔 동안 표지 잠금도 쥐므로, 쥔 쪽이 백업이면 `backup_in_progress`, 업로드 확정이 이어지는 것처럼 다른 작업이면 `artifact_files_busy`다.
  - 그래서 확정된 산출물 행은 언제나 파일과 함께 있고, 백업 세트는 DB가 가리키는 파일을 모두 담는다.
  - 파일을 지우는 중에 백업을 시작하면 백업이 최대 2분 기다리고, 그래도 잡지 못하면 "artifact files are being removed; try the backup again"으로 거부한다.

### codeye cleanup

```text
codeye cleanup [--config PATH | --artifact-dir DIR] [--agent-state-dir DIR] [--older-than 30d] [--apply] [--format text|json]
```

기본은 dry run이다. 지울 것을 그대로 보여 주고 아무것도 바꾸지 않는다. `--apply`가 있을 때만 지운다.

- 오래됐지만 남기는 노드 디렉터리는 이유와 함께 따로 보인다(`node_data.kept`). 규칙은 위 노드 정리와 같다. `codeye cleanup`은 snapshot digest를 모르므로 정리를 기다리는 attempt가 있으면 snapshot 사본을 모두 남긴다.
- `--apply`가 행을 표시하며 풀어 준 내용은 주기적 정리와 같은 지울 차례(`retention_files`)에 넣고 거기서 지운다.
- 지우지 못했거나 잠금이 풀리지 않아 닿지 못한 파일은 차례에 남아(`busy_reason`) 다음 `codeye cleanup --apply`나 `apply` 정리가 지우며, 앞서 남은 차례도 함께 지운다.
- `--older-than`은 `30d` 같은 일 수나 Go duration(`36h`)이며 1시간~36500일이다.
- 노드 데이터의 훑기는 주기적 정리와 달리 끝까지 한다.

| 어디서 | 대상 |
|---|---|
| `codeye up` 서비스(`--config` 또는 기본 설정) | 서비스 lock을 잡고 그 DB(관리형이면 필요할 때 띄웠다가 멈춘다), `<state_dir>/artifacts`, `<state_dir>/agent`와 은퇴한 `agent.retired-*` |
| controller 호스트 | `--artifact-dir DIR`와 `CODEYE_DATABASE_URL` |
| 노드 | `--agent-state-dir DIR`. DB가 필요 없다 |

```text
codeye cleanup --close-recovered-attempt ATTEMPT_ID [--operator-checked] [--config PATH]
```

운영자가 이미 확인한 attempt의 노드가 메시지를 받을 수 없을 때 쓴다. 그 attempt를 가진 에이전트 디렉터리의 journal에 닫는 기록을 직접 남긴다. [운영자 복구 확인](#운영자-복구-확인)

- 메시지를 받을 수 없는 경우는 에이전트가 교체되어 이전 상태가 `agent.retired-*`가 되었거나, 노드가 철회되었거나 멈춰 있을 때다.
- 아무것도 지우지 않는다.
- 노드의 검사와 같은 검사를 하고, 검증할 수 없으면 거부하며 코드와 손으로 볼 것을 말한다.
- `--operator-checked`는 그것을 손으로 확인했다는 운영자의 단언이다. 기록된 프로세스가 살아 있으면 이것으로도 닫히지 않는다.
- 다른 옵션과 함께 쓸 수 없다.

### 운영자 복구 확인

정리가 확인되지 않은 채 끝난 attempt(노드 사망·철회·연결 끊김·`uncertain` 보고)의 run은 `recovery_required`로 운영자를 기다린다. 끝까지의 순서는 다음과 같다.

1. **손으로 확인한다.** 그 노드에서 그 run의 프로세스(워커 `codeye worker`와 그 자식)가 없는지 본다.
   - `ps`, 작업 사본 `<agent>/data/ws-<attempt>` 안에서 일하는 프로세스, 첫 시도라면 `acquire-*/workspace`를 본다.
   - 있으면 끝내고 다시 본다.
   - 지울 것은 이 단계에서 지우지 않아도 된다. 작업 사본은 살펴볼 자료이고, 확인은 사본을 지우지 않는다.
2. **복구를 확인한다.** `codeye run recover --id RUN_ID --confirm-cleanup`을 실행한다. 웹의 복구 확인으로도 하며, 프로젝트 실행 권한이 필요하다. run이 `failed`가 되고 같은 요청이 다시 대기열에 들어간다. 출력(`node_copies`)과 웹의 결과 문구가 다음을 말한다.
   - 그 노드의 사본은 노드가 확인을 받고 기록된 프로세스가 없음을 확인한 뒤에야 보호가 끝난다.
   - 보존 정리 기간(`retention.older_than`)이 확인 시각부터 지나야 지울 수 있다.
   - `report` 방식은 아무것도 지우지 않는다.
3. **노드가 알게 된다.** controller가 그 확인을 attempt를 돌린 노드에 다음 heartbeat 응답으로 알린다([실행](EXECUTION.md#운영자-복구-확인을-노드가-알게-하는-길)).
   - 노드는 자기 attempt인지, journal에 기록된 프로세스(작업과 worker)가 모두 사라졌는지, 기록되지 않은 것이 없는지 스스로 확인한 뒤에만 journal에 닫는 기록을 남긴다. 오프라인이던 노드는 돌아오면 받는다.
   - `codeye run status RUN_ID`의 `recovery attempt …` 줄과 웹 실행 화면의 "중단 확인과 노드의 답"(노드 이름은 관리자에게만)이 노드의 답과 확인 방식을 보인다:
     - 아직 답 없음
     - `acknowledged (verification …)`(방식과, 완전하지 않으면 보지 않은 것을 말한다)
     - `recovery_processes_alive`(기록된 프로세스가 아직 살아 있다. 노드는 닫지 않고 1분마다 다시 확인한다)
     - `unverifiable`(코드와 함께)
     - `rejected`
4. **노드가 스스로 닫지 못한 것(`unverifiable`).** 관리자가 `codeye run status RUN_ID`, `codeye status`(operator recoveries)나 `GET /runs/{id}`의 `operator_recoveries`에서 어느 attempt가 어떤 코드(`process_identity_missing`·`source_open`·`journal_torn`·`nothing_to_check`·`group_not_checkable`·`attempt_not_finished` 등)로 멈춰 있는지 본다.
   - 그 노드의 셸에서 `codeye cleanup --close-recovered-attempt ATTEMPT_ID`를 실행하면 같은 이유와 손으로 볼 것(예: "check `ps` for processes using <작업 사본 경로>")이 나온다.
   - 손으로 확인한 뒤 `--operator-checked`를 더해 다시 실행하면 journal에 운영자의 단언이 기록되고 controller에는 `operator_asserted`로 보인다.
   - 기록된 프로세스가 살아 있으면 이 단언으로도 닫히지 않는다(프로세스를 끝내거나, 이 attempt의 것이 아니라면 사본을 손으로 지운다).
   - API로 이것을 강제하는 길은 없다.
5. **보호가 끝난다.** 닫힌 attempt의 작업 사본은 `awaiting_operator`가 아니고 일반 규칙을 따른다. 확인 자체는 아무것도 지우지 않는다.
   - 사본의 나이는 디렉터리의 수정 시각과 확인 시각 가운데 늦은 쪽부터 센다.
   - 확인한 지 한 주기가 지나지 않았으면 `<종류>_kept_grace`로 남는다.
   - 지난 뒤 `report` 방식은 그것을 `operator_confirmed`로 풀린 대상으로 센다(`workspace_operator_confirmed`·`snapshot_operator_confirmed`·`retired_agent_operator_confirmed`). `apply` 방식의 주기적 정리와 `codeye cleanup --apply`가 지운다.
   - 다른 attempt가 정리를 기다리지 않을 때만 digest 없는 snapshot 사본도 풀린다.
6. **노드가 메시지를 받을 수 없을 때.** 에이전트가 교체되어 이전 상태 디렉터리가 `agent.retired-*`가 되었거나 노드가 철회·정지되어 돌아오지 않으면 노드는 확인을 받지 못한다(`codeye run status`가 `has not acknowledged`로 남는다).
   - 4의 명령이 그 attempt를 가진 에이전트 디렉터리를 찾아 같은 검사(controller가 기록한 노드·worker·lease epoch가 그 디렉터리의 신원·journal과 같음)를 하고 journal에 닫는 기록을 남기고 controller에 알린다.
   - 에이전트의 상태 lock을 확인하고 쓰는 동안 쥐므로 에이전트가 실행 중이면 거부하고 그 사이 시작할 수도 없다.
   - 철회된 노드의 은퇴한 디렉터리에 남은 정리 보고(그 노드가 확인받을 수 없는 보고)는 닫은 attempt의 것이면 디렉터리를 붙잡지 않는다.
   - 다른 머신에 있는 노드의 디렉터리는 그 머신에서 `--config`로 설치를 가리켜야 하고, 그럴 수 없으면 그 머신의 노드가 돌아오기를 기다리거나 사본을 손으로 지운다.

한계:

- 노드의 확인은 journal이 기록한 프로세스만 본다. 기록되지 않은 프로세스나 다른 group으로 빠져나간 후손은 보지 못한다.
- 상태 줄의 수는 마지막 정리 시점의 것이다.
- 이 확인(run의 해제)은 구성원도 요청할 수 있다. 노드가 검증하지 못한 것을 닫는 단언은 노드의 로컬 셸을 가진 운영자만 할 수 있다.
- Windows에서는 process group을 볼 수 없어 자동으로 닫는 확인의 방식이 `identity_windows_job`이고 Linux 값과 다르다. worker와 작업의 식별 정보가 사라졌는지만 보고, 작업이 속한 job object의 후손은 보지 않는다.

### 대상과 남기는 것

- **산출물.** 끝난 run(`completed`·`partial`·`failed`·`cancelled`·`skipped`)의 기준보다 오래된 원시 역할 `stdout`·`stderr`·`raw_output`·`other`의 내용만 지운다. 행은 남기고 `content_removed_at`을 한 번만 적는다(migration 0013). 커밋된 다음 남은 행이 참조하지 않는 파일만 지운다. 빈 내용은 지우지 않는다. `codeye cleanup`의 감사 `storage.retention_applied`는 행위자 `operator_cli`다.
- **노드 데이터.** 기준보다 오래된 snapshot 사본(`data/acquire-*`)과 작업 사본(`data/ws-*`), 은퇴한 에이전트 디렉터리.
  - 다음은 지우지 않고 이유와 함께 보인다. 규칙은 위 [주기적 정리](#주기적-정리)의 노드 규칙이고, 운영자가 확인한 뒤 손으로 지운다.
    - journal이 정리 확인으로 끝났다고 보이지 않는 attempt의 작업 사본. 끝나지 않음, 확인을 기다림, journal이 모름이다.
    - 그런 attempt가 있는 동안의 snapshot 사본, 그런 journal을 가진 은퇴한 디렉터리
    - 읽을 수 없는 디렉터리
  - `codeye cleanup`은 에이전트가 실행 중이면(state lock) snapshot 사본을 남긴다. 실행 중인 attempt가 그 안에서 일할 수 있기 때문이다.
  - 기준보다 오래 쓰지 않은 프로젝트 Go 빌드 캐시(`agent/cache/go-build/<project>`, 종류 `go_build_cache`)도 에이전트가 멈춰 있을 때만 지운다. 어느 프로젝트의 attempt가 실행 중인지는 실행 중인 에이전트만 알므로, 실행 중이면 남기고 그렇다고 적는다.
  - symlink는 따라가지 않는다.
  - `codeye cleanup`이 지운 사본을 고정 snapshot 재시도가 찾으면 `snapshot_unavailable`로 끝나고 다음 재시도는 소스를 다시 받는다(주기적 정리는 위처럼 먼저 묻는다).
  - 입력이 같아 생략된 예약 실행은 확보한 사본을 그 자리에서 지운다. 지우지 못하면 워커 로그에 `skipped_snapshot_not_removed`와 그 오류가 남고 이 정리가 회수한다.
- **남기는 것.** 프로젝트 Go 빌드 캐시는 위 규칙으로만 지운다.
  - 보고서. 저장된 바이트로 그대로 열린다. 최신 게시 보고서도 같다.
  - 관찰(`observations`)
  - `source_manifest`·`result_manifest`. 비교 기준과 같은 snapshot의 다시 실행이 쓴다.
  - run·이벤트·사람의 판정
  - 감사 행. append-only라 정리 대상이 아니다.
  - 서비스 로그, 받은 의존성(`cache/deps`)
- **삭제한 프로젝트.** 프로젝트 삭제([API](API.md#프로젝트-관리))는 DB 행과 controller의 산출물 파일을 백그라운드 작업으로 지운다.
  - 지우지 못한 파일은 삭제 작업에 남아(`project_deletion_files`) 그 삭제가 `failed`(`artifact_files_not_removed`)로 보이고, 권한을 고친 뒤 다시 시도하면 다시 지운다.
  - 노드의 snapshot 사본과 작업 사본은 프로젝트를 알지 못하는 디렉터리라 삭제가 건드리지 않는다.
  - 노드의 프로젝트 Go 빌드 캐시도 삭제가 건드리지 않는다. 더 쓰이지 않으므로 캐시 상한이 오래된 순으로, 보존 정리가 기준 나이 뒤에 지운다.
  - 삭제한 프로젝트의 run은 다시 시도할 길이 없으므로, 기준 시각이 지나면 노드의 주기적 정리(켜 두었을 때의 `apply`)나 `codeye cleanup --apply`가 다른 사본과 똑같이 지운다. 기본 `report`에서는 디스크에 남고 정리 결과의 대상 수에 보인다.
- **보이는 것.** 지운 run의 `GET /runs/{id}`에 `raw_evidence_removed_at`이 생기고 실행 화면이 "원시 증거가 삭제됨"을 보인다. 백업은 지운 내용을 담지 않고 "내용 없는 행"으로 센다. 산출물 상한은 지운 내용을 세지 않는다.

## 사용자 서비스

```text
codeye service install|uninstall|print|watch [--config PATH] [--name codeye]
```

Linux의 systemd 사용자 인스턴스에 `codeye up` 서비스 unit과 그 감시 짝을 둔다.

- `print`는 세 파일을 출력만 한다.
- `install`은 `$XDG_CONFIG_HOME/systemd/user/`(없으면 `~/.config/systemd/user/`)에 `<name>.service`, `<name>-watch.service`, `<name>-watch.timer`를 쓴다. 그 뒤 `systemctl --user daemon-reload`, 본 unit의 `enable`, timer의 `enable --now`를 실행한다.
  - 본 unit은 시작하지 않는다. 시작은 `systemctl --user start <name>`으로 한다. 이미 `codeye up`으로 띄운 설치를 unit 밖에서 한 번 더 띄우지 않기 위해서다.
  - timer는 곧바로 돌지만 본 unit이 시작되지 않은 동안에는 아무것도 하지 않는다.
- `uninstall`은 설정 없이 timer를 먼저 끄고 본 unit을 `disable --now`한 뒤 세 파일을 지운다.
- 두 명령 모두 CODEYE가 쓴 파일(첫 줄 표지)만 바꾸거나 지운다. 셋 가운데 하나라도 CODEYE가 쓰지 않은 파일이면 아무것도 쓰지 않는다.
- 이전 판이 쓴 unit(감시 짝 없음)은 다시 `install`하면 새 내용으로 바뀌고 감시 짝이 생긴다.

- **unit 내용.** 본 unit은 `Type=oneshot`·`RemainAfterExit=yes`이고 `ExecStart=<codeye> start --config <설정>`, `ExecStop=<codeye> stop --config <설정>`, `ExecReload=<codeye> start --config <설정>`, `OOMPolicy=continue`다.
  - 경로는 절대 경로이고 systemd 특수 문자(`%`, `$`)를 escape한다.
  - PATH는 install할 때의 PATH를 적는다. 사용자 manager는 로그인 셸의 PATH를 읽지 않는다.
  - `Environment=`에서는 `%`만 `%%`로 쓰고 `$`는 그대로 둔다(systemd.exec(5)).
  - `--name`은 `-watch`로 끝날 수 없다. 다른 설치의 감시 unit 이름이기 때문이다.
  - 감시 unit의 시작 제한시간은 600초다. 감시의 제한된 대기 합(555초)을 덮는다.
  - 정지 제한시간은 `stop.drain_timeout_seconds + cancel_timeout_seconds + 60`초다.
- `start`를 쓰는 것은 로그인 링크가 journal에 남지 않게 하기 위해서다. 링크는 `codeye open`으로 새로 받는다.
- 배포판을 올릴 때는 새 배포판의 `codeye upgrade`가 이전 unit의 PATH와 설정으로 세 파일을 새 실행 파일로 다시 쓰고 unit을 멈췄다 시작한다([배포판 업그레이드](#배포판-업그레이드)).
- 로그아웃 뒤에도 유지하려면 `loginctl enable-linger <사용자>`가 필요하다. CODEYE는 이것을 바꾸지 않는다.

### 자동 복구

`<name>-watch.timer`는 사용자 manager가 시작하고 1분 뒤, 그 뒤 1분마다 `<name>-watch.service`(`codeye service watch --config <설정> --name <name>`)를 돌린다([A135](DECISIONS.md)).

- **감시가 보는 것.** `codeye status`가 보는 것 가운데 프로세스가 살아 있는지만 본다. controller·에이전트의 기록과 관리형 PostgreSQL이다.
  - 기록을 잠금 없이 읽고, `systemctl show`로 unit을 물은 뒤, 프로세스를 살핀다.
  - 다음 경우에는 서비스 잠금을 잡지 않고 아무것도 쓰지 않으며 한 줄만 남긴다. 모두 살아 있을 때(`service watch: running`), unit이 없거나 `inactive`일 때, 운영자 정지 표지가 있을 때다.
  - 앞의 두 경우와 표지가 있는 경우에는 PostgreSQL도 살피지 않는다.
  - 무언가 죽어 보일 때만 서비스 잠금을 잠깐 잡고 unit과 프로세스를 다시 본 뒤 정한다. 그동안 같은 순간에 시작한 `codeye up`·`start`·`stop`·백업은 잠금이 바빠 거부될 수 있다.
  - 감시 둘은 겹치지 않는다. `run/service-watch.lock`을 못 잡은 감시는 `another watch is running` 한 줄로 끝난다.
  - 로그인 링크, 감사 기록, 도구 재탐색, 모델 확인은 이 길에서 일어나지 않는다.
- 무언가 죽었으면 본 unit에 요청해 다시 띄운다. 감시의 출력 한 줄이 죽은 것(예: `not running: agent`)과 부른 명령(예: `systemctl --user reload`)을 적는다. 프로세스는 감시 unit이 아니라 본 unit의 cgroup에 들어간다.
  - unit 전체가 `failed`로 끝났으면(예: 메모리 부족으로 `Result: oom-kill`) `systemctl --user start <name>`이다. 다시 시작하면 PostgreSQL이 스스로 복구하고 `start`가 남은 controller·에이전트 기록을 지운 뒤 띄운다.
  - unit이 `active`인데 프로세스가 죽었으면(systemd는 이것을 알아채지 않는다) `systemctl --user reload <name>`이다. 기록의 동작은 `reload_unit`이다. ExecReload의 `codeye start --requested-by-watch`가 죽은 것만 띄우고, 살아 있는 에이전트와 그 작업은 그대로 둔다.
  - 감시가 요청한 시작(ExecReload, 또는 감시가 기다리는 동안의 ExecStart)은 운영자 정지 표지를 지우지 않는다. 표지가 있으면 `not starting for the service watch: …` 한 줄을 남기고 시작하지 않는다.
    - 감시가 요청한 사이에 운영자가 `codeye stop`을 해도 서비스가 다시 뜨지 않는다. 감시는 그 복구를 실패와 사유로 기록한다.
    - 감시가 기다리는 동안 운영자가 `systemctl --user start <name>`을 하면 같은 작업으로 합쳐져 거부된다. 감시가 끝난 뒤 다시 한다.
    - 운영자가 직접 `systemctl --user reload <name>`을 해도 표지가 있으면 시작하지 않는다.
  - `OOMPolicy=continue`라서 커널이 이 unit의 프로세스 하나를 메모리 때문에 죽여도 unit 전체가 멈추지 않는다. 그 프로세스는 대개 에이전트가 돌린 분석 도구나 빌드다.
    - 죽은 것이 분석 도구면 에이전트가 그 실행의 실패로 다루고, 서비스 프로세스면 감시가 1분 안에 다시 띄운다.
    - 이때 unit 결과는 `success`로 남아 `oom-kill`은 `journalctl --user -u <name>`에만 있다.
- **다시 띄우지 않는 경우.**
  - 운영자가 멈췄을 때. `systemctl --user stop <name>`은 unit을 `inactive`로 두고, `codeye stop`은 상태 디렉터리에 정지 표지를 남긴다. 운영자가 부른 `codeye start`·`up`과 `systemctl --user start <name>`이 표지를 지운다.
  - 시작 중에 stop해 unit이 `failed (signal)`·`ExecMainStatus=15`(SIGTERM)로 끝났을 때. 다른 신호로 끝났으면 다시 띄운다. 예를 들어 시작 중 OOM의 SIGKILL이다.
  - unit이 시작·정지·reload 중일 때
  - 다른 `start`·`stop`·백업이 서비스 잠금을 쥐고 있을 때
  - unit이 없을 때

  systemd가 실패 뒤에 ExecStop으로 부른 `codeye stop`(`SERVICE_RESULT`가 `success`가 아님)은 표지를 남기지 않는다.
- **되풀이 막기.**
  - 실패한 시도 뒤에는 2분, 두 번째 실패 뒤에는 4분을 기다린다.
  - 한 시간 안의 최신 세 시도가 모두 실패했으면(`repeated_failures`) 자동 복구를 멈춘다. `codeye status`와 관리 화면이 이것을 경고로 보인다. 원인을 고친 뒤 `systemctl --user start <name>`으로 띄우면 감시가 다시 도는 것을 보고 멈춤을 푼다.
  - 복구는 되지만 곧 다시 죽어 한 시간에 여섯 번을 시도했으면(`too_frequent`) 멈췄다가 한 시간 뒤 다시 시도한다.
- **기록.** `<state_dir>/run/service-recovery.json`(0600)에 최근 20건을 둔다. DB가 내려간 동안에도 쓸 수 있도록 DB에 두지 않는다.
  - 요청 전에 `in_progress`로 쓰고, 요청 뒤 프로세스를 다시 살펴 `recovered`·`failed`로 정한다.
  - systemctl이 성공을 돌려줘도 프로세스가 돌지 않으면 `failed`다.
  - 감시가 요청 중에 끊기면 다음 감시가 그 기록을 끝낸다(`interrupted` 또는 확인한 `recovered`).
  - 기록 파일을 읽을 수 없거나 모르는 판이면 감시는 운영자의 정지인지 알 수 없다. 그래서 복구하지 않고 `not recovering` 한 줄과 함께 1로 끝난다. watch unit이 `failed`로 보이고 timer는 계속 돈다.
  - `codeye start`·`up`·`stop`이 파일을 새로 쓴다.
  - `codeye status`([status](#status)의 `self_recovery`)와 **관리 > 서비스** 탭이 이 파일을 읽는다.
- **한계.**
  - 프로세스가 살아 있지만 응답하지 않는 경우는 다시 띄우지 않는다.
  - `SERVICE_RESULT`를 넘기지 않는 오래된 systemd(232 이전)에서는 실패 뒤의 ExecStop도 정지 표지를 남겨 다시 띄우지 않는다.

## 배포 전 점검

- 인증과 접근: 브라우저 세션, Host/Origin 검사, loopback이 아니면 TLS 또는 명시적 평문 HTTP, 첫 관리자와 사용자 계정, 프로젝트 구성원([보안](SECURITY.md)).
- source root 권한과 `repository_code`·`model_review` 허가를 root마다 의도대로 정했다.
- 도구 사용 조건과 Native 신뢰 범위, timeout과 취소, 자원 reserve(`max_workers`, 머신에 남길 CPU·메모리).
- 모델 한도와 외부 통신 금지. 모델 설정이 없으면 AI 코드 검토가 실행되지 않는다.
- 백업 복원을 실제로 해 보았다. `backup_dir` 보호를 정했다.
- 내보내기에서 코드 발췌와 비밀값이 빠지는지 확인했다.
- `codeye doctor --config PATH`로 도구·DB·저장 상한을 확인했다.
- [예시 설정](../examples/platform.yaml)은 설계 예시이며 이 바이너리가 읽지 않는다. 출발점일 뿐이고 실제 머신 용량을 측정해 조정한다.

## 서버·노드 배포

controller 하나와 노드 에이전트(`codeye serve`·`codeye agent`)가 등록·heartbeat·lease·drain·재등록 없는 갱신을 한다. [runbook](#장애-대응-runbook) · [실행](EXECUTION.md#여러-노드에서-확인한-것)

여러 머신에 설치·등록하는 묶음과 아래의 나머지는 설계 계약이다.

- controller는 단일 활성 인스턴스로 시작한다. DB와 artifact store를 지정하고 노드 에이전트를 운영자가 직접 설치한다. 서버가 노드에 SSH하지 않는다. 에이전트는 서버에서 작업을 받아 간다.
- Windows Service나 승인된 작업 실행 방식, Linux systemd 등 로그아웃 뒤에도 지속 실행되는 방법을 환경에 맞게 선택한다. `codeye up` 서비스에는 [사용자 서비스](#사용자-서비스)가 있다.
- enrollment token은 짧은 수명의 1회용이며 node identity와 pool·신뢰 범위를 부여한다. 에이전트 업데이트는 drain → binary 교체 → protocol 확인 → 재등록 없이 복귀 순서를 따른다([runbook](#장애-대응-runbook)). 최소/최대 정책은 controller가 유지한다.
- 배포 manifest에 실제 OS/arch, 빌드 ABI, toolchain, DB, 모델 adapter 버전을 고정한다.
- 저장 위치: DB data, workspace, tool/runtime cache, 임시 결과는 로컬 디스크를 우선한다. NFS는 원본 source와 선택적 보관 산출물에 쓴다. DB data를 NFS로 옮기는 것은 별도 DB 운영 검증 없이 기본 지원하지 않는다. node cache를 공용 NFS에 두어 잠금·성능 문제가 생기는 것을 기본 설계로 삼지 않는다.
- 백업·복구 목표 시간은 실제 데이터 규모를 측정한 뒤 정한다. 복구 시험은 프로젝트·run·report·evidence 링크·ACL·예약 중복 방지를 확인한다. `codeye up` 서비스에서 구현한 같은 시점 백업과 lease 비복원 규칙을 서버에도 적용한다.
- 노드의 OpenCode 사본. 사본은 `up`·`start`가 그 머신의 상태 디렉터리에 만든다.
  - `--model-instance-config`로 서비스 설정을 받은 노드 에이전트(`codeye start`가 띄우는 것)가 `up`·`start`를 한 적 없는 상태 디렉터리를 가리키면 기록이 없어 그 노드의 모든 attempt가 원본을 부르고 검토 단계에 `opencode_copy_unused`를 남긴다.
  - 이 코드는 반복을 보장하지 못하는 기록이라 입력이 같은 예약 실행의 생략([실행](EXECUTION.md#입력이-같은-예약-실행의-생략))이 그 단계가 있는 run을 기준으로 쓰지 않는다. 한계로 둔다.
  - 그 머신에서 `codeye up`·`start`를 한 번 하면 사본이 생기고 표시도 사라진다.
  - 사본을 쓰는 attempt는 입력 키에 사본의 경로·시각 대신 릴리스와 SHA-256을 넣으므로, 같은 판을 다시 복사하거나 digest 폴더로 옮겨도 생략이 깨지지 않는다.
- 다중 사용자 권한과 감사 운영은 [보안](SECURITY.md)의 설계 계약을 따른다.

## 폐쇄망 배포팩

공개 배포 파일과 옆의 SHA-256 검증 파일을 인터넷이 연결된 머신에서 받아 함께 옮긴다. 설치 대상에서는 묶음의 `INSTALL.md`를 따라 검증하고 `./codeye up --offline`으로 실행한다. 운영자가 배포팩을 직접 만들 때는 연결된 빌드 머신에서 Go·Node와 [scripts/offline_pack.py](../scripts/offline_pack.py)를 쓴다. [배포 파일과 검증 파일](GUIDE.md#첫-시작)

```text
python3 scripts/offline_pack.py build [--out .codeye/pack] [--version V] [--goos linux] [--goarch amd64] [--skip-web-build] [--allow-dirty] [--postgres-bundle FILE]
python3 scripts/offline_pack.py verify codeye-VERSION-linux-amd64.tar.gz | 풀어 놓은 디렉터리
python3 scripts/offline_pack.py check-web web/dist
```

- `build`는 `npm --prefix web run build`(생략 가능), `CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-s -w -X main.buildVersion=… -X main.buildCommit=… -X main.buildTime=…"`, 웹 외부 주소 검사, 파일 hash, 묶음 쓰기 순이다. 작업 트리에 커밋하지 않은 변경이 있으면 `--allow-dirty` 없이는 만들지 않는다(그때 버전에 `-dirty`가 붙고 MANIFEST의 `dirty`가 true다).
- 버전은 `--version`을 주면 그 값, 아니면 `git describe --tags --always --dirty`(태그가 붙은 커밋을 깨끗한 작업 트리에서 만들면 태그 이름)이고, 빌드 시각은 commit 시각(`SOURCE_DATE_EPOCH`가 있으면 그것)이다.
- **재현성.** 같은 commit·같은 Go·Node 버전·같은 `web/node_modules`에서 두 번 만든 묶음은 바이트가 같다.
  - 항목 정렬, 모든 항목의 mtime을 빌드 시각으로, uid/gid 0, gzip 헤더의 시각 0·파일 이름 없음으로 쓴다.
  - `--skip-web-build`로 만들면 웹을 만든 Node 버전을 모르므로 MANIFEST의 `node_version`이 null이 되어 바이트가 다르다.
  - Go 버전, Node·Vite 버전, 의존성 잠금이 다르면 실행 파일·웹 산출물 바이트가 달라질 수 있다. 그것까지 고정하지 않는다.
  - 서명은 없다. 무결성은 sha256으로만 확인한다.

### 배포팩 내용

`codeye-VERSION-OS-ARCH.tar.gz`(최상위 디렉터리 하나)와 옆의 `.tar.gz.sha256`이다.

| 파일 | 내용 |
|---|---|
| `codeye` | 정적 링크 실행 파일(CGO 없음). `file`은 statically linked, `ldd`는 not a dynamic executable이고 ELF에 interpreter·dynamic section이 없다. build가 이를 검사해 동적이면 실패한다 |
| `web/dist/` | 빌드된 웹 화면. 외부 주소를 불러오지 않는다(아래) |
| `docs/` | 사용 안내서, 이 문서와 함께 읽는 주제 문서 |
| `CHANGELOG.md` | 배포판별 변경 이력 |
| `examples/config-offline.json` | 오프라인 설정 예시(`*.corp.example` 주소, 실제 주소 아님) |
| `INSTALL.md` | 설치 절차(확인, 놓을 곳, 설정, 점검, 실행) |
| `THIRD_PARTY_NOTICES/` | 함께 배포한 Go·웹 구성 요소의 라이선스 고지 |
| `MANIFEST.json` | `name`, `version`, `commit`, `dirty`, `build_time`, `os`, `arch`, `go_version`, `node_version`, `cgo_enabled`, `linking`, `embedded`, `not_included`, `files[]`(경로·크기·sha256·mode) |
| `SHA256SUMS` | 모든 파일과 MANIFEST.json의 sha256(`sha256sum -c`로 확인) |

- **실행 파일에 들어 있는 것.** DB migration(`migrations/sql`)과 검토 지침(`prompts/review`)은 Go embed로 실행 파일 안에 있다. MANIFEST의 `embedded`가 migration마다 이름·sha256, 지침의 id·version·파일 수·sha256을 적는다. `codeye version [--json]`이 실행 파일의 버전·commit·빌드 시각·Go 버전·OS/arch·최신 migration 번호를 보인다.
- **파일로 싣는 것.** 웹 화면, 문서, 설정 예시. `codeye`는 옆의 `web/dist`를 쓴다.
- **PostgreSQL 번들.** `offline_pack.py build --postgres-bundle 파일`은 게시된 번들 파일의 SHA-256이 `scripts/postgres_bundle.json`의 `bundles`에 고정한 값과 같을 때만 `postgres/`로 푼다.
  - 라이선스 고지를 `THIRD_PARTY_NOTICES/postgres/`에 두고, MANIFEST의 `postgres_bundle`에 버전·아키텍처·번들 SHA-256·glibc 하한을 적는다.
  - 고정한 해시가 없으면(게시 전) 빌드가 이유를 밝히고 실패한다.
  - 옵션 없이 빌드하면 PostgreSQL이 없는 팩이고 `not_included`에 PostgreSQL이 남는다.
  - 같은 번들이면 팩은 바이트까지 같다.
- **싣지 않는 것**(`not_included`). 분석 도구, 언어 toolchain, OpenCode, 프로젝트 의존성, 그리고 번들 없이 빌드한 팩의 PostgreSQL. 운영자가 따로 옮긴다([분석 도구 옮기기](#분석-도구-옮기기)).
- **웹 화면이 외부를 부르지 않음.** 응답의 CSP가 `default-src 'self'`라 브라우저가 다른 출처를 불러오지 않는다.
  - 그와 별도로 `check-web`이 `web/dist`의 HTML·CSS·JS에서 `http(s)://`·`//host` 형태의 주소와 원격 source map을 찾는다.
  - 식별자·문구로만 쓰이는 주소 밖의 것이 있으면 실패한다. 그런 주소는 `www.w3.org`, `json-schema.org`, React 오류 안내 주소, `codeye.invalid`, 입력란 예시 `https://github.com/owner/repo`다.
  - CI의 웹 작업이 빌드 뒤 이 검사를 실행한다. `scripts/test_offline_pack.py`가 글꼴·CDN·`@import`·`url()`·`fetch`·원격 source map 각각이 실패하는지 시험한다.

### 오프라인 모드

설정 `"offline": true` 또는 `codeye up --offline`(처음 한 번 주면 설정 파일에 `"offline": true`로 저장된다)이다. 에이전트는 `--offline`으로 받는다. 오프라인 모드가 바꾸는 것:

| 대상 | 오프라인이 아닐 때 | 오프라인 |
|---|---|---|
| Go 모듈 | `go_proxy`, 없으면 사용자 `go env`의 GOPROXY, 없으면 `proxy.golang.org`. checksum DB 기본 `sum.golang.org` | 설정·사용자 `go env`가 정한 proxy만 쓴다. 없으면 운영자 모듈 캐시(`agent.go_mod_cache`)만 읽고, 캐시에 없는 모듈은 `failed`(`offline_no_registry_configured`)이고 `failed_items`에 모듈 이름이 남는다. 캐시도 없으면 받지 않는다(`skipped_policy`, 같은 이유). `go_sumdb`를 정하지 않았으면 `GOSUMDB=off`(go.sum이 여전히 검증하며, go.sum에 없는 hash는 `go_sum_incomplete`). `go_proxy: "off"`이면 받기를 시작하지 않고 같은 이유다 |
| npm·pnpm·yarn | `npm_registry`, 없으면 사용자 npm 설정, 없으면 `registry.npmjs.org` | 설정이나 사용자 npm 설정의 레지스트리가 없으면 설치하지 않는다(`offline_no_registry_configured`) |
| Python | `pip_index_url`, 없으면 PyPI | `pip_index_url`이 없으면 받지 않는다(같은 이유) |
| Java(Maven) | `maven_repository_url`, 없으면 Maven Central | `maven_repository_url`이 없으면 받지 않는다(같은 이유). SpotBugs는 받기 전과 같이 JDK와 카탈로그의 타입만으로 컴파일한다 |
| Rust | crates.io 또는 저장소 Cargo 설정의 레지스트리 | 받지 않는다(같은 이유). cargo에는 CODEYE의 미러 설정이 없다 |
| Git | `git_hosts` 기본 `["github.com"]` | `git_hosts`에 명시한 호스트만 쓴다. 기본값은 빈 목록이다 |
| GitHub | 명시한 `github.token_env`와 승인된 GitHub.com/GHES API를 사용 | `git_hosts`에 지정한 GHES의 인증정보만 읽는다. GitHub.com은 이전 등록 여부와 관계없이 연결하지 않는다 |
| 모델 | OpenCode 설정, API 방식 `auth.json`, CODEYE 키 파일, 환경변수 키 또는 relay | OpenCode 설정의 `options.baseURL`, CODEYE 키 파일의 `base_url`, 또는 relay에 운영자의 주소를 명시한다. 필요한 인증 파일은 명시한 경로에서 읽는다. 주소가 없으면 `model_endpoint_not_configured`가 보고서에 남는다 |

- 관리형 서비스는 시작할 때 controller에 오프라인 Git 호스트와 CA를 전달한다. 화면용 설정 요약 파일을 읽지 못해도 이 정책을 적용한다. 기존 큐에서 허용되지 않은 호스트의 새 Git 확보는 기다리며, 이미 보관한 스냅샷은 원격 확보 없이 다시 사용할 수 있다.
- 도구 탐지는 원래 이 머신의 파일과 `--version` 실행만 한다. 오프라인 모드와 관계없이 네트워크를 쓰지 않는다.
- CODEYE에는 telemetry·업데이트 확인·원격 규칙 다운로드가 없다. 웹 화면도 외부를 부르지 않는다.
- OpenCode 1.19.5는 플러그인을 꺼도 시작할 때마다 npm 레지스트리에 `GET /@opencode-ai%2fplugin`을 보낸다. 2.4.5는 보내지 않는다.
  - CODEYE는 OpenCode 실행 환경에 `npm_config_registry=http://127.0.0.1:9/`를 넣어 이 요청을 loopback의 닫힌 포트로 보낸다. 요청은 즉시 실패하고 검토는 계속된다. 오프라인이 아닐 때도 같다.
  - 자동 업데이트·모델 목록 받기·공유·기본 플러그인은 원래 끈다. [검토](REVIEW.md)
- **여전히 나갈 수 있는 것.** 확실히 막으려면 OS 방화벽이나 네트워크 정책을 둔다.
  - 저장소 코드 실행이 허가된 프로젝트의 build script·proc macro·설정 프로그램. Native 실행이라 OS 수준으로 막지 않는다.
  - ESLint 설정이 불러오는 plugin이 스스로 하는 접속
  - 운영자가 설정한 미러·endpoint·Git 호스트

### 미러

언어별 미러 주소는 `agent.dependencies`에 적는다. 인증정보가 든 URL은 설정 오류다.

| 생태계 | 설정 | 미러가 줄 것 |
|---|---|---|
| Go | `go_proxy`(예: `https://mirror.corp.example/go`), 필요하면 `go_sumdb`(운영자 sumdb 또는 `off`), `go_private`·`go_noproxy`·`go_nosumdb` | GOPROXY 프로토콜(`/<module>/@v/list`, `.info`, `.mod`, `.zip`). 정적 파일로 충분하다 |
| npm·pnpm·yarn 1 | `npm_registry`(예: `https://mirror.corp.example/npm/`) | npm 레지스트리 문서와 tarball |
| Python | `pip_index_url`(예: `https://mirror.corp.example/pypi/simple`) | PEP 503 simple index와 wheel(소스 배포판은 쓰지 않는다) |
| Java(Maven) | `maven_repository_url`(예: `https://mirror.corp.example/maven2`) | Maven 저장소 배치의 `.pom`·`.jar`와 각 파일의 `.sha1`. 정적 파일로 충분하다. `.sha1`이 없는 파일은 쓰지 않는다 |
| Rust | 없음 | 오프라인에서 받지 않는다. 내부 레지스트리 설정은 없다 |
| Git | `git_hosts` 기본 `["github.com"]` | `git_hosts`에 명시한 호스트만 쓴다. 기본값은 빈 목록이다 |

Go만 미러가 없어도 쓸 수 있는 길이 있다. 연결된 머신에서 `go mod download`로 채운 모듈 캐시를 옮겨 `agent.go_mod_cache`에 적으면 그 캐시를 읽기 전용 file proxy로 쓴다.

### 모델 endpoint

OpenCode 설정 파일의 선택한 공급자에 `options.baseURL`로 운영자의 주소를 적는다. 기존 OpenAI 호환 키 파일을 쓸 때는 `<state_dir>/secrets/model.json`(0600)에 `base_url`로 적는다. 관리자 화면의 연결 확인과 `codeye model probe`는 지정한 endpoint에 실제 요청을 보낸다.

```json
{"schema_version": "0.1", "provider": "openai", "api_key": "...", "base_url": "https://llm.corp.example/v1"}
```

relay(`agent.model.relay_file`)를 쓰면 relay의 upstream이 운영자의 endpoint여야 한다. 오프라인 모드는 relay가 어디로 보내는지 검사하지 않는다.

### 운영자 CA

`"ca_bundle": "/절대/경로.pem"`은 운영자 CA를 신뢰하게 한다. 시스템 CA와 운영자 CA를 합친 PEM 파일을 준다(RHEL은 `/etc/pki/tls/certs/ca-bundle.crt`가 `update-ca-trust` 뒤의 합본이다). 에이전트는 `--ca-bundle`로 받고 시작할 때 파일을 읽어 인증서가 하나도 없거나 8 MiB를 넘으면 시작하지 않는다. 인증서 검증을 끄는 설정은 없고 두지 않는다.

CODEYE는 자식 프로세스 환경에 다섯 변수를 같은 파일로 넣는다. 의존성 받기(go, npm·pnpm·yarn, pip·uv, cargo), 소스 확보의 git, AI 코드 검토의 OpenCode가 받는다. CODEYE 프로세스 자신은 미러·모델에 직접 TLS로 접속하지 않는다.

| 변수 | 읽는 도구 | 확인 |
|---|---|---|
| `SSL_CERT_FILE` | Go(`go mod download`), OpenSSL을 쓰는 도구, uv | 시스템 CA를 **대신**한다. 그래서 합본이어야 한다 |
| `NODE_EXTRA_CA_CERTS` | npm, pnpm, yarn, OpenCode(Bun) | 기본 CA에 **더한다** |
| `GIT_SSL_CAINFO` | git | |
| `PIP_CERT` | pip | |
| `CARGO_HTTP_CAINFO` | cargo | 오프라인에서는 cargo가 받지 않는다 |

`scripts/offline_smoke.py`가 각 도구를 사설 CA의 HTTPS 미러에 대고 변수 있이·없이 실행해, 있으면 성공하고 없으면 인증서 검증 오류로 실패함을 확인한다(결과는 [시험](TESTING.md)의 TC-243).

### 오프라인 준비 점검

`codeye doctor --config PATH`는 `offline` 절을 더한다(텍스트 출력은 "Offline readiness"). 오프라인 모드가 꺼져 있어도 보인다. 실패해도 종료 코드를 바꾸지 않는다.

- `enabled`, `ca_bundle`. `ca_bundle`의 `status`는 다음 가운데 하나다.
  - `not_configured`
  - `available`: `certificates`에 인증서 수
  - `unavailable`: `ca_bundle_unreadable`. 읽을 수 없거나 인증서가 없다.
- `destinations[]`: 이 설정으로 CODEYE가 접속할 곳마다 다음을 싣는다. 오프라인인데 `builtin_default`가 남으면 그것이 공개 서비스다.
  - `kind`: `go_proxy`·`go_sumdb`·`npm_registry`·`pip_index`·`crates_registry`·`maven_repository`·`git_host`·`github_api`·`model_endpoint`
  - `value`
  - `origin`: `config`·`user_go_env`·`user_npm_config`·`model_key_file`·`relay_file`·`builtin_default`·`none`
  - 접속하지 않으면 `reason`
- `postgres`: 관리형 DB에 쓸 PostgreSQL 프로그램(`initdb`, `pg_ctl`, `postgres`, `pg_dump`, `pg_restore`, `psql`)을 찾았는지, 버전, 찾은 곳 `source`다. 배포팩의 번들은 `bundled`다. 번들은 `psql`도 담으므로 이 목록은 그대로다. external 모드에서는 번들을 찾지 않는다.
- `languages[]`: Go·Python·JS/TS·Rust·C/C++·Java·공통·모델마다 없는 도구와 의존성 준비 상태.

schema는 [doctor schema](../schemas/doctor.schema.json)의 `offline`, 예시는 [examples/doctor.json](../examples/doctor.json)이다.

### 분석 도구 옮기기

분석 도구는 묶음에 없다. 연결된 머신에서 같은 OS/arch로 받은 것을 옮기거나 내부 미러에서 설치한다. 놓을 곳은 [도구 찾기](ANALYZERS.md#도구-찾기)의 도구 prefix `~/.local/share/codeye-tools`와 PATH다. prefix 안은 `bin`, `go/bin`, `node/node_modules`, `cpp/bin`이다. 다른 곳이면 `agent.tools`에 절대 경로를 적는다.

`codeye tools --checklist [--config PATH]`는 Markdown 점검표를 낸다. `--json`과 함께 쓸 수 없다.

- 도구마다 찾았는지, 버전과 CODEYE가 시험한 계열(`tested 2026.2` 등)을 적는다.
- 없으면 폐쇄망에서 옮기는 방법을 적는다. 예: `uv tool install mypy --index-url <internal index>`, `npm install --prefix ~/.local/share/codeye-tools/node --registry <internal registry> typescript`, Rust standalone installer
- 도구를 옮긴 뒤 다시 실행해 빈 칸을 지운다.
- `gh`는 선택이며 온라인에서만 쓴다. 오프라인 모드는 GitHub을 쓰지 않으므로 옮기지 않아도 된다.

- Python 도구의 venv를 다른 경로로 복사하면 옛 interpreter 경로를 가리켜 거부된다. 내부 index로 그 머신에서 `uv tool install`한다.
- Opengrep은 릴리스 실행 파일 하나다(LGPL-2.1). 연결된 머신에서 같은 플랫폼 파일(Linux x86-64는 `opengrep_linux_x86`)을 받아 `~/.local/share/codeye-tools/bin/opengrep`으로 옮기고 실행 권한을 준다. 분석은 규칙을 CODEYE가 쓴 로컬 파일로만 넘기므로 폐쇄망에서도 레지스트리가 필요 없다. [Opengrep 설치](ANALYZERS.md#opengrep-설치)
- 시험한 계열과 다른 버전도 쓰지만 보고서와 점검표가 "시험하지 않은 버전"으로 표시한다.

### 배포팩 오프라인 시험

`scripts/offline_smoke.py --pack 묶음 --postgres-bin-dir DIR`가 배포팩을 오프라인으로 점검한다. Linux에서 root 없이 손으로 실행하며 CI는 돌리지 않는다.

- 묶음을 빈 디렉터리에 풀고 그 실행 파일만으로, 새 HOME·설정·상태 디렉터리로 실행한다.
- 전체를 새 user·network namespace(`unshare -rn`, loopback만 있음)에서 돌려 외부 접속이 즉시 실패하게 한다.
- `strace -f -e trace=connect`로 모든 connect를 기록한다.
- resolv.conf의 nameserver 주소를 namespace의 loopback에 붙인 DNS 기록기로 모든 이름 조회를 기록한다.
- 결과는 [시험](TESTING.md)의 TC-240~245와 [변경 이력](../CHANGELOG.md)에 있다.
