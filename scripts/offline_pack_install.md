# CODEYE {{version}} 설치 ({{os}}/{{arch}})

이 묶음에는 `codeye` 실행 파일, 빌드된 웹 화면, 사용·운영 문서, 오프라인 설정 예시가 있다. 배포판의 아키텍처를 확인하고, 분석할 폴더를 읽을 수 있는 Linux 일반 계정으로 실행한다. {{postgres_requirement}} 프로젝트별 분석 도구, `git`, OpenCode는 필요에 따라 따로 준비한다. [준비물과 설치](../docs/GUIDE.md#첫-시작)

## 파일 확인

묶음과 옆의 SHA-256 검증 파일을 같은 폴더에 둔다. 인터넷 없는 머신으로 옮길 때도 두 파일을 함께 복사한다. 배포판마다 별도 디렉터리에 푼다.

```sh
sha256sum -c {{top}}.tar.gz.sha256 &&
  tar --keep-old-files -xzf {{top}}.tar.gz &&
  cd {{top}} &&
  sha256sum -c SHA256SUMS
```

풀어 놓은 실행 파일과 옆의 `web/dist`를 함께 둔다. `./codeye version`에서 버전과 커밋을 확인할 수 있다. 이번 배포의 변경 사항은 묶음의 [변경 이력](../CHANGELOG.md)에 있다.

## 기존 설치를 올릴 때

이전 배포판으로 서비스를 쓰고 있으면 `./codeye up` 대신 이 폴더에서 다음을 실행한다. 이전 배포판의 폴더는 그대로 둔다.

```sh
./codeye upgrade --dry-run
./codeye upgrade
```

`--dry-run`은 확인과 계획만 보인다. `upgrade`는 확인한 뒤 이전 실행 파일로 백업하고, 서비스를 멈추고 이 배포판으로 시작하며(사용자 unit이 있으면 unit으로), 결과를 확인한다. 기존 계정, 프로젝트, 보고서는 같은 설정과 상태 디렉터리로 이어진다. 출력이 백업 위치와 되돌리는 법을 알린다. 종료 코드 0이 아니면 출력의 상태와 다음 할 일을 따른다. [배포판 업그레이드](../docs/OPERATIONS.md#배포판-업그레이드)

## 실행

1. 푼 폴더에서 시작한다. `up`이 데이터베이스, 웹 서버, 로컬 에이전트를 시작한다.

   ```sh
   ./codeye up
   ```
2. 브라우저가 열리고 관리자로 로그인된다. 열리지 않으면 터미널의 링크를 연다. 링크를 다시 받으려면 `./codeye open`을 실행한다.
3. 첫 화면 맨 위 입력란에 절대 경로, HTTPS 저장소·브랜치·PR 주소를 넣고 **분석**을 누른다.
4. 실행 화면에서 진행을 보면 끝난 뒤 그 화면에 보고서가 열린다.

이메일과 비밀번호 정하기, 모델 연결, 비공개 저장소, 다른 사용자 초대는 [그다음에 할 수 있는 일](../docs/GUIDE.md#첫-시작)에 있다. 다른 사용자는 서비스 주소의 가입 화면에서 이메일과 비밀번호로 계정을 만들고, 이메일 계정을 관리자로 올리려면 **관리 > 사용자**에서 **관리자로 지정**을 누른다.

{{postgres_hint}} 설정은 기본적으로 `~/.config/codeye/config.json`, 관리형 DB와 분석 데이터는 `~/.local/state/codeye`에 저장된다. [서비스 설정 파일](../docs/OPERATIONS.md#서비스-설정-파일)

## 분석 도구 확인

`./codeye tools --checklist`로 이 머신에서 사용 가능한 분석기를 확인한다. **관리 > 언어 도구 경로**에서 이 머신의 Python, JDK, Go, Rust(Cargo), Node.js 실행 파일이나 설치 디렉터리를 지정할 수 있다. 다음 로컬 분석부터 적용된다. [언어 도구 설정](../docs/GUIDE.md#언어-도구-경로)

Java 프로젝트는 JDK와 PMD를 준비하고 바이트코드 검사에는 SpotBugs를 추가한다. **테스트 포함 분석**은 해당 언어의 빌드 도구와 테스트 의존성을 사용한다. [언어별 분석과 테스트](../docs/GUIDE.md#언어별-분석과-테스트)

## 인터넷 없는 머신

오프라인으로 설치할 때는 처음부터 아래 명령으로 실행한다. `--offline`은 설정에 저장된다. 미러·운영자 CA·모델 주소가 필요하면 `examples/config-offline.json`을 참고해 새 설정 파일을 준비하거나 기존 설정에서 필요한 항목을 편집한다. 예시의 주소와 경로는 설치할 머신에 맞춘다.

```sh
config="${XDG_CONFIG_HOME:-$HOME/.config}/codeye/config.json"
./codeye up --config "$config" --offline
./codeye doctor --config "$config"
./codeye tools --config "$config" --checklist
```

`doctor`의 **Offline readiness**에서 미러, CA, PostgreSQL을 확인한다. `tools --checklist`는 추가할 분석 도구를 보여 준다. [폐쇄망 배포팩](../docs/OPERATIONS.md#폐쇄망-배포팩)
