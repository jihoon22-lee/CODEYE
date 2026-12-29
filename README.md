# CODEYE

CODEYE는 프로젝트 이해부터 보고서 작성까지 여섯 단계로 분석하는 자체 호스팅 플랫폼입니다.

- 어느 모델이 맡아도 같은 순서로 분석하고 같은 항목으로 결과를 냅니다.
- 모델이 별도 작업 사본에서 빌드하고, 테스트하고, 코드를 읽고, 앱을 띄워 써 보고, 부하를 겁니다.
- 결과마다 근거가 된 파일과 줄, 실행한 명령을 함께 보입니다.
- Linux에서 Docker 없이 실행합니다.

## 설치

Linux(WSL2 포함)의 일반 계정에서 실행합니다. 배포 파일에 CODEYE 실행 파일, 웹 화면, PostgreSQL 서버 프로그램이 들어 있어 따로 설치할 것이 없습니다. 이미 설치된 PostgreSQL도 쓸 수 있습니다. [준비물과 지원 범위](docs/GUIDE.md#준비물)

| Linux CPU | CODEYE v0.3.2 | 검증 파일 |
|---|---|---|
| x86-64 (`amd64`) | [다운로드](https://github.com/jihoon22-lee/CODEYE/releases/download/v0.3.2/codeye-v0.3.2-linux-amd64.tar.gz) | [SHA-256](https://github.com/jihoon22-lee/CODEYE/releases/download/v0.3.2/codeye-v0.3.2-linux-amd64.tar.gz.sha256) |
| ARM64 (`arm64`) | [다운로드](https://github.com/jihoon22-lee/CODEYE/releases/download/v0.3.2/codeye-v0.3.2-linux-arm64.tar.gz) | [SHA-256](https://github.com/jihoon22-lee/CODEYE/releases/download/v0.3.2/codeye-v0.3.2-linux-arm64.tar.gz.sha256) |

배포 파일과 검증 파일을 같은 폴더에 받고 아래를 실행합니다. ARM64는 `amd64`를 `arm64`로 바꿉니다.

```sh
sha256sum -c codeye-v0.3.2-linux-amd64.tar.gz.sha256 &&
  tar --keep-old-files -xzf codeye-v0.3.2-linux-amd64.tar.gz &&
  cd codeye-v0.3.2-linux-amd64 &&
  sha256sum -c SHA256SUMS &&
  ./codeye up
```

- **이전 배포판을 쓰고 있다면** 진행 중인 분석이 끝난 뒤 새 배포판을 다른 폴더에 풀고 그곳에서 `./codeye upgrade --dry-run`으로 확인합니다. 관리형 PostgreSQL을 쓰면 `./codeye upgrade`가 백업 후 서비스를 멈추고 DB를 갱신한 뒤 새 판을 시작합니다. 외부 PostgreSQL을 쓰면 [수동 절차](docs/OPERATIONS.md#배포판-업그레이드)를 따릅니다. [v0.3.1에서 올릴 때](docs/OPERATIONS.md#v031에서-올릴-때)
- **인터넷이 없는 머신**에는 배포 파일과 검증 파일을 함께 옮기고 압축을 푼 폴더의 `INSTALL.md`를 따릅니다. [폐쇄망 배포팩](docs/OPERATIONS.md#폐쇄망-배포팩)

## 첫 분석

1. `up`이 관리자 화면을 엽니다. 브라우저가 열리지 않으면 터미널의 로그인 링크를 엽니다. 새 링크는 `./codeye open`으로 받습니다.
2. 맨 위 입력란에 서버 폴더 경로, GitHub 저장소 주소 또는 PR 주소를 넣습니다. 서비스 계정이 읽을 수 있어야 합니다.
3. **분석**을 누릅니다. 몇 시간 걸리고, 끝나면 그 화면에 보고서가 열립니다.

[첫 시작과 프로젝트 등록](docs/GUIDE.md#첫-시작) · [보고서 읽기](docs/GUIDE.md#보고서-읽기)

그다음에 할 수 있는 일입니다.

- **비공개 저장소.** Git 저장소는 `git`이 필요합니다. 플랫폼 GitHub 계정에 읽기 권한을 줍니다. [플랫폼 GitHub 계정](docs/GITHUB.md#플랫폼-github-계정)
- **공유.** 프로젝트와 보고서 공유는 프로젝트의 구성원 설정에서 합니다. [다른 사람 초대](docs/GUIDE.md#다른-사람-초대)
- **언어 도구.** **관리 > 언어 도구 경로**에서 Python, JDK, Go, Rust(Cargo), Node.js를 고릅니다. 다음 로컬 분석부터 적용됩니다. [언어 도구 경로](docs/GUIDE.md#언어-도구-경로) · [첫 관리자 로그인](docs/GUIDE.md#첫-관리자-로그인)
- **모델.** 빌드, 테스트, 코드 검토, 앱 실행은 모델이 합니다. **관리 > OpenCode 연결**에서 서버의 OpenCode를 설정하고, OpenCode 설정 파일(1.x·2.x 형식)에 등록한 모델을 목록에서 고릅니다. 모델이 없으면 도구로 하는 검사만 하고 나머지 단계는 못 함으로 남습니다. [모델 설정](docs/GUIDE.md#모델-설정)
  - OpenCode 2.x가 필요합니다. 시험한 판은 2.4.5·2.6.3·2.6.7입니다. 다른 2.x도 실행하고 보고서에 한계를 남깁니다.

## 분석하는 것

Java, Go, Python, JavaScript·TypeScript, C/C++, Rust를 분석합니다. 단계마다 하는 일은 [분석 과정](docs/GUIDE.md#분석-과정)에 있습니다. [분석기 목록](docs/ANALYZERS.md#분석기-목록)

| 알고 싶은 것 | 보고서에서 보는 곳 |
|---|---|
| 무엇부터 볼까 | 요약의 **먼저 볼 문제** |
| 무엇이 잘못됐나 | **에러**, **취약점**, **보강할 부분**. 문제마다 언제, 얼마나 자주 생기는지와 고치는 방향, 근거가 있습니다. 드물거나 지금은 생기지 않는 문제는 목록 끝에 접혀 있습니다 |
| 기능이 되는가 | **구현 수준**. 기능마다 테스트와 앱에서 해 본 결과가 있습니다 |
| 문서대로 동작하는가 | **문서와 구현 차이** |
| 무엇을 못 봤나 | **못 한 것과 이유**. 하려면 무엇이 필요한지 적혀 있습니다 |
| 지난 분석 뒤 무엇이 달라졌나 | 요약의 **새로 찾음**, **이어짐**, **고쳐짐**. 같은 프로젝트를 다시 분석하면 지난 문제가 그대로인지, 고쳐졌는지 알려 줍니다 |

[보고서 읽기](docs/GUIDE.md#보고서-읽기) · [다시 분석한 보고서](docs/GUIDE.md#다시-분석한-보고서) · [언어별 분석과 테스트](docs/GUIDE.md#언어별-분석과-테스트)

- Java는 Maven·Gradle 모듈과 JDK 요구 버전을 찾습니다. PMD로 소스를, SpotBugs로 이번 분석에서 컴파일한 클래스를 검사합니다.
- 정기 분석을 예약할 수 있습니다.
- GitHub PR은 고정한 커밋과 그 변경 내용을 분석합니다. 설정하면 댓글 멘션으로 부르고 결과 댓글과 변경 줄 댓글을 받습니다.
- 보고서는 웹에서 읽거나 HTML·Markdown·JSON·SARIF로 내려받습니다. 발견에서 GitHub 이슈를 만들 수 있습니다.

[사용 안내서](docs/GUIDE.md) · [GitHub 연동](docs/GITHUB.md) · [변경 이력](CHANGELOG.md)

## 빌드와 검증

```bash
go build -o bin/codeye ./cmd/codeye
npm --prefix web ci
npm --prefix web run build
./bin/codeye doctor --format json
```

`doctor`가 종료 코드 1로 끝나면 중요한 항목이 실패한 것입니다. 중요한 항목은 작업 디스크, 지정한 DB, 기준 분석기, 설정에 적은 도구입니다. 찾지 못한 선택 도구는 상태만 표시합니다. [codeye doctor](docs/OPERATIONS.md#codeye-doctor)

```bash
go test ./...
npm --prefix web test
python3 scripts/validate_bundle.py
```

시험별 준비물과 CI 범위는 [수용 시험](docs/TESTING.md#시험-실행-방법)에 있습니다.

## 문서

| 알고 싶은 것 | 문서 |
|---|---|
| 설치하고 쓰는 방법 | [사용 안내서](docs/GUIDE.md) · [운영](docs/OPERATIONS.md) |
| 제품 범위와 계획 | [요구사항](docs/REQUIREMENTS.md) · [로드맵](docs/ROADMAP.md) · [변경 이력](CHANGELOG.md) |
| 내부 동작 | [아키텍처](docs/ARCHITECTURE.md) · [실행·노드·스케줄링](docs/EXECUTION.md) · [API](docs/API.md) |
| 분석과 결과 | [분석기](docs/ANALYZERS.md) · [모델 연결](docs/REVIEW.md) · [보고서·화면](docs/REPORT.md) · [품질 평가](docs/EVALUATION.md) |
| 보안과 연동 | [보안](docs/SECURITY.md) · [GitHub 연동](docs/GITHUB.md) |
| 개발 규칙과 근거 | [개발 에이전트 지침](AGENTS.md) · [수용 시험](docs/TESTING.md) · [결정 기록](docs/DECISIONS.md) |

기계 판독 계약과 예시는 [OpenAPI](api/openapi.yaml) · [스키마](schemas) · [입출력 예시](examples)에 있습니다. 라이선스는 소유자가 결정합니다.
