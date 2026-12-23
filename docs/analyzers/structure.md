# 구조·중복·비밀값 분석기

함수의 복잡도(lizard), 겹치는 코드(jscpd), 비밀값(gitleaks)을 찾는 법이다. 모든 분석기가 함께 따르는 규칙과 도구 설정은 [정적 분석기](../ANALYZERS.md)에 있다.

**차례**: [지표는 결함이 아니다](#지표는-결함이-아니다) · [lizard](#lizard) · [jscpd](#jscpd) · [gitleaks](#gitleaks) · [비밀값 처리](#비밀값-처리) · [모델 입력의 비밀값 선별](#모델-입력의-비밀값-선별) · [선별의 한계](#선별의-한계)

## 구조·중복과 비밀값 팩

언어와 무관한(`ecosystem: any`) 추가 깊이 분석기 셋이다. **lizard**는 함수 복잡도, **jscpd**는 중복 블록, **gitleaks**는 비밀값을 본다. 공통 실행부는 `internal/worker/analysis/anypack`, 빌트인 연결은 `builtin/any_ecosystem.go`다.

- 셋 다 추가 깊이이므로 이 플래그만으로는 분석 capability를 광고하지 않는다. 경로가 없으면 작업은 계획되고 `unsupported`(`tool_not_configured`)다.
- 저장소 코드를 실행하지 않는다(`RepositoryCode=false`). lizard는 넘긴 파일의 구문만 세고, jscpd는 토큰을 비교하고, gitleaks는 파일 바이트를 정규식으로 검사한다.
- 환경 공통값에 더해 lizard는 `PYTHONDONTWRITEBYTECODE=1`·`PYTHONNOUSERSITE=1`·`PYTHONIOENCODING=utf-8`을 받는다. jscpd는 `JSCPD_NO_TIPS=1`과 scratch를 가리키는 `JSCPD_CACHE_DIR`·`XDG_CACHE_HOME`을 받는다.
- 네트워크를 쓰지 않는다. jscpd의 semantic 모드(모델 내려받기)는 켜지 않는다.
- **계획.** 분석 하나당 작업 하나(`lizard`, `jscpd`, `gitleaks`, 모듈 `.`, 패턴은 범위 루트)다. lizard·jscpd는 범위에 지원 언어 소스(`pack.SourceFiles`)가 있고 그 도구가 받을 파일이 하나 이상이면 언어와 관계없이 계획한다.
- **gitleaks 계획.** gitleaks는 모델 입력의 비밀값 선별이기도 하다.
  - 그래서 언어 조건 대신 범위에 모델 입력이 될 수 있는 파일이 하나라도 있으면 계획한다(`envdoc.ModelInputPath`).
  - 모델 입력이 될 수 있는 파일은 지원 언어 소스, 안내 문서(README·AGENTS·CONTRIBUTING 등 문서 분류), 모듈 manifest다.
  - 문서·설정만 있는 스냅샷의 문서도 내장 민감값 패턴 외에 gitleaks 선별을 받는다.
  - gitleaks를 설정하지 않았으면 작업은 계획되고 `unsupported`(`tool_not_configured`)로 끝나 공백이 보인다. 이때 단계의 대화는 `model_input_not_secret_screened`를 남기고 진행한다.
- **입력 파일.**
  - lizard와 jscpd는 C/C++, Python, JS/TS, Go, Rust, Java 소스만 받는다. lizard는 reader가 있는 확장자만 받는다.
  - 숨김 디렉터리, `testdata`, `vendor`, `node_modules` 아래 파일은 `excluded_data_directory`로 센다.
  - `third-party`·`third_party`·`thirdparty`라는 디렉터리 아래 외부 코드도 넘기지 않고 `excluded_third_party_directory`로 따로 센다. 디렉터리 이름의 대소문자는 무시한다.
  - gitleaks는 범위의 모든 포함 파일(설정·문서·데이터 포함)을 본다.
- **링크.** 스냅샷은 symlink를 복사하지 않는다. 작업 사본에 링크나 특수 파일이 생기면 도구를 시작하지 않는다.
  - lizard·jscpd·gitleaks는 `failed`/`workspace_link_refused`다. lizard·jscpd는 넘길 파일과 조상을, gitleaks는 검사 루트 아래 전체를 본다.
  - errcheck도 모듈을 읽기 전에 작업 사본 전체를 확인하며 `unsupported`/`workspace_link_refused`다. `go list`가 링크를 따라 작업 사본 밖의 패키지를 읽지 않게 하기 위해서다.
  - gitleaks와 errcheck는 이 attempt의 의존성 작업이 설치한 `node_modules` 트리(`depdoc.InstalledTrees`)의 안은 걷지 않는다. 패키지 관리자가 만든 링크이고 Go 패키지가 아니기 때문이다.
  - 저장소 자신의 트리와 설치를 기록하지 않은 `node_modules`의 링크는 그대로 거부한다.
  - gitleaks `--follow-symlinks`와 jscpd `followSymlinks`는 꺼져 있다.
- **사본 밖 결과.** 선택된 스냅샷 파일이 아닌 경로의 결과는 버리고 경로·문구를 저장하지 않으며 작업은 `result_outside_snapshot`으로 실패한다. 도구 오류 문구는 고정이고 건수만 담는다. lizard와 jscpd는 목록에 없는 파일의 결과를 형태 오류로 본다.
- **argv.** lizard·jscpd는 저장소 경로를 argv에 넣지 않고 scratch 목록·설정 파일로 넘긴다. gitleaks는 범위 루트를 `--` 뒤에 `.` 또는 `./<root>`로 넘긴다.
- stream에 남는 저장소 유래 문자열은 경로, 줄 번호, 규칙 이름, lizard 함수 이름, entropy뿐이다. 함수 이름 자체가 민감한 저장소는 관찰 문구를 비우는 코드 제외 내보내기를 쓴다.

### 지표는 결함이 아니다

lizard·jscpd가 내는 것은 구조 지표다. 지표는 임계값을 넘은 측정값일 뿐이고 결함, finding, 결함 수, 정적 분석 단계가 판단할 번호가 되지 않는다(결정 A28).

- envelope 관찰의 선택 필드 `metric{name, value, threshold, unit}`. `unit`은 `count`·`lines`·`tokens`이고 `value >= threshold`이며 억제될 수 없다.
- `obsdoc.Document.Active()`는 지표 관찰을 세지 않는다. 지표만 있는 성공은 `success_without_findings`이고, 지표만 있는데 `success_with_findings`를 주장하면 무효다.
- 보고서 decoder는 지표를 finding으로 만들지 않고, 지표를 `observation_ids`로 인용한 finding이 있는 보고서는 무효다. `summary.metric_observations`는 `raw_observations` 중 지표 관찰 수이며 0이면 생략한다. 화면·Markdown·HTML은 "구조 지표" 표지를 붙이고, 웹 parser는 요약의 수와 `metric`을 가진 관찰 수가 다르면 보고서를 거부한다([보고서](../REPORT.md)).
- 정적 분석 단계는 지표 관찰을 받지 않는다. 구조 분석 단계가 구조의 근거로 받는다. envelope에는 제약 `metrics_not_defects`가 남는다.
- 지표는 `attention`을 만들지 않는다. 위치를 확인하지 못한 지표(예: `source_drift`)는 미해결로 세어 판정을 `inconclusive`로 둔다.
- 중복 블록의 상대 위치는 생략 가능한 보고서 필드다. 이전 보고서에서 이 위치를 기록하지 않았으면 저장한 첫 위치와 당시 측정값을 표시한다.

| 분석기 | 지표 | 임계값(규칙 팩 v2) | 근거 |
|---|---|---|---|
| lizard | `cyclomatic_complexity`(count) | CCN ≥ 16 | lizard 기본 경고 "CCN > 15"와 같음 |
| jscpd | `duplicated_lines`(lines) | minLines 10, minTokens 100, mode `mild` | 기본값(5줄·50토큰)은 짧은 반복까지 잡아 지표가 흐려짐 |
| jscpd | 파일 크기 | 1,000,000바이트 이하, UTF-8 | jscpd가 조용히 건너뛰는 파일은 넘기지 않고 `skipped_too_large`·`skipped_not_utf8`로 셈 |

임계값과 데이터 디렉터리 제외 목록은 고정이며 프로젝트별 조정 설정은 없다. 넘었다고 결함이 아니고, 못 넘었다고 구조가 좋다는 뜻도 아니다.

### lizard

- argv: `--xml --no-gitignore --input_file <scratch>/analyzers/lizard/files.txt`.
  - `--xml`은 함수 이름(`fn(...) at file:line`), NCSS, CCN과 분석한 모든 파일을 준다.
  - CSV는 쓰지 않는다. `long_name`이 매개변수 기본값까지 복사해 그 안의 비밀값이 stream에 남기 때문이다.
  - `-E` 확장(`-Eduplicate` 등)은 켜지 않는다.
- XML 모드는 자체 임계값과 관계없이 exit 0이므로 CODEYE가 임계값을 적용한다. 완전하게 파싱한 함수 수는 임계값 미만까지 포함해 `functions_measured`로 센다. Latin-1 파일도 해독해 측정한다.
- 규칙 문맥:
  - `repository_config=overridden`, `config_files=[]`.
  - `source_suppressions=honored`. `#lizard forgive`와 `GENERATED CODE` 표지가 함수를 기록 없이 숨긴다. 제약 `in_source_suppressions_honored`를 남긴다.
  - `whitelizard.txt`는 XML에 영향이 없다.
  - 함수 끝 줄은 기록하지 않는다(`function_end_lines_not_recorded`).

| 종료/출력 | 결과 |
|---|---|
| exit 0, XML 완전, 넘긴 파일 수 = 분석 파일 수 | 성공(`success_without_findings`) |
| exit 0이지만 XML 손상·모양 오류·파일 수 불일치 | `failed`/`output_unparsed` |
| exit ≠ 0 | `failed`/`lizard_failed` |
| 출력 잘림 | `failed`/`output_truncated` |
| 읽을 파일 없음 | `unsupported`/`no_analyzable_files` |

### jscpd

- argv: `<node> <run-jscpd.js> --config <scratch>/analyzers/jscpd/jscpd.json`.
  - 설정의 `path`에 넘길 파일의 절대 경로를 적는다. `output`은 scratch이고 `reporters=[xcode]`, `absolute`, `noGitignore`, `noTips`, `noColors`를 켠다.
  - json 보고기는 중복된 소스 텍스트를 복사하므로 쓰지 않는다. xcode는 경로와 줄 범위만 stdout에 쓴다.
  - complexity·dead-code·semantic·history 모드는 켜지 않는다.
- `--config`를 주면 저장소 `.jscpd.json`, `.config/jscpd.json`, `package.json`의 `"jscpd"` 키를 읽지 않는다(`repository_config=overridden`, `config_files=[]`). `jscpd:ignore-start`/`jscpd:ignore-end`는 블록을 기록 없이 숨기므로 `source_suppressions=honored`이고 사라진 지표를 개선으로 읽지 않는다.
- 중복이 있든 없든 exit 0이다.
  - xcode 줄 `… Found N lines (s-e) duplicated on file …`의 N이 지표 값이다. N은 end−start이고 N < minLines는 형태 오류다.
  - 열은 기록하지 않는다(`clone_columns_not_recorded`).
  - 두 블록의 스냅샷 위치를 각각 검증한다. 새 보고서에서 확인된 상대 블록은 `observation.metric.counterpart`에 남는다.
- 처리 파일은 CODEYE가 넘긴 목록이다(`processed_paths_from_input_list`). 임계값에 닿는 파일이 없으면 stderr "analyzed no files"를 `no_file_reached_clone_thresholds`로 남긴다.

| 종료/출력 | 결과 |
|---|---|
| exit 0, 레코드 수 = `Found N clones.` | 성공(`success_without_findings`) |
| 알 수 없는 stdout 줄, 요약 불일치 | `failed`/`output_unparsed` |
| 알 수 없는 stderr | `failed`/`jscpd_failed`(도구 오류 `tool_stderr`) |
| exit ≠ 0 | `failed`/`jscpd_failed` |
| 비교할 파일 없음 | `unsupported`/`no_analyzable_files` |

### gitleaks

gitleaks 탐지는 미검토 낮음 보안 finding이다. 비밀값 엔진은 gitleaks 하나이며, Python 팩은 하드코딩 암호 규칙(bandit B105~B107, ruff S)을 고르지 않는다. 다른 분석기가 같은 줄을 보고하더라도 finding 묶음 키에 분석기가 들어가므로 합치지 않는다.

- 버전: `gitleaks version`의 한 줄을 읽는다.
  - 배포 페이지의 실행 파일이 내는 `8.30.1`과 Makefile 빌드가 내는 `v8.30.1`을 같은 판으로 읽는다.
  - 버전 ldflags 없이 만든 빌드의 `version is set by build process`와 그 밖의 출력은 알아보지 못한다. 그때 도구 찾기는 `unusable`이고 작업은 `unsupported`(`tool_not_configured`)다.
- argv(범위 루트마다): `dir --no-banner --no-color --log-level info --redact=100 --config <scratch>/analyzers/gitleaks/codeye-gitleaks.toml --gitleaks-ignore-path <scratch>/analyzers/gitleaks/ignore --ignore-gitleaks-allow --max-archive-depth 0 --max-decode-depth 5 --exit-code 3 --report-format template --report-template <scratch>/analyzers/gitleaks/report.tmpl --report-path - -- ./<root>`.
  - 보고서는 stdout으로 받는다.
  - 기본 JSON 보고서의 `Match`·`Line`은 가려도 주변 텍스트를 담을 수 있어 쓰지 않는다.
- CODEYE 설정은 기본 규칙 확장(`[extend] useDefault = true`)이고 `--config`가 저장소 `.gitleaks.toml`을 대신한다. 사본 밖 `[extend] path`도 따라가지 않는다.
- 인라인 `gitleaks:allow`는 무시한다(`source_suppressions=disabled`).
- 실행 전에 범위 루트에 링크가 없는지 걸어서 확인한다.
  - 이번 attempt의 `deps.javascript`가 `installed_dirs`로 적은 실제 디렉터리는 건너뛴다. 설치 트리는 스냅샷 파일이 아니고, pnpm 배치는 링크를 쓴다.
  - gitleaks 기본 allowlist가 `node_modules`를 읽지 않는다.
- **`.gitleaksignore`는 따른다.**
  - gitleaks는 검사 루트의 `.gitleaksignore`를 항상 읽고 끌 수 없다. 그래서 `repository_config=honored`이고 그 파일을 `config_files`에 넣는다.
  - 스냅샷 사본에서 미리 읽어, `:`로 나눈 필드 중 하나라도 `/`·`\`로 시작하거나 `..` 구간·NUL이 있으면 gitleaks를 시작하지 않는다.
  - 그때 결과는 `failed`/`repository_config_rejected`와 `rejected_option_gitleaksignore`이며 항목 값은 기록하지 않는다.
- 기본 전역 allowlist(이미지·글꼴·문서 확장자, `go.mod`·`go.sum`, `vendor/modules.txt`·일부 vendor 경로, `node_modules`, lock 파일 등)에 걸린 파일은 보통 검사에서 gitleaks가 읽지 않는다.
  - 그 텍스트 파일은 아래 읽음 검사가 allowlist에 걸리지 않는 이름으로 따로 선별한다.
  - 보고가 없으면 처리 파일(`screened_default_allowlist`), 보고가 있으면 처리 파일이 아니고 모델 입력에서 빠진다(`flagged_default_allowlist`, 한계 `default_allowlist_files_flagged`).
    - 이 보고는 선별에만 쓰고 발견으로 내지 않는다.
  - checksum manifest(`go.sum`, `go.work.sum`, `package-lock.json`, `npm-shrinkwrap.json`, `yarn.lock`, `pnpm-lock.yaml`, `deno.lock`, `Pipfile.lock`, `poetry.lock`, `verification-metadata.xml`; `HashManifests`)에서는 일반 규칙 `generic-api-key`의 보고를 버린다.
    - 이 규칙이 hash에 맞기 때문이다(`golang.org/x/oauth2 v0.21.0 h1:<hash>`).
  - 나머지 기본 allowlist 파일(`vendor/`·`node_modules/`·virtualenv `lib` 아래 파일, `go.mod`, svg 등)은 모든 규칙으로 선별한다.
  - 제공자 규칙(`aws-access-token`, `private-key` 등)의 보고는 어느 파일에서나 선별에 쓴다.
  - `uv.lock`, `Cargo.lock`, `composer.lock`, `Gemfile.lock`은 기본 allowlist에 없어 보통 검사가 모든 규칙으로 읽는다.
  - 사본의 선별 이름은 allowlist에 걸리지 않고 경로 규칙 다섯의 판단이 원래 경로와 같은 첫 이름이다.
    - 경로 규칙 다섯은 `.php`, `.tf`·`.hcl`, `.yaml`·`.yml`, `nuget.config`, `.p12`·`.pfx`다.
    - 후보 순서는 디렉터리를 버린 이름, `codeye-`를 앞에 붙인 이름, 뒤에 `.codeye`를 붙인 이름, 점을 `_`로 바꾸고 확장자를 붙인 이름, `codeye-screen`과 확장자다.
    - 맞는 이름이 없으면 읽지 않은 파일(`allowlist_name_unscreenable`)이다.
  - 저장소 `.gitleaksignore`는 이 선별에 쓰지 않는다.
  - allowlist 경로의 텍스트가 아닌 파일은 `skipped_default_allowlist`다.
- 이진 파일도 검사하지만 UTF-8 텍스트가 아닌 파일은 처리 파일로 주장하지 않는다(`binary_files_not_claimed_processed`). 압축은 풀지 않고(depth 0) 인코딩된 값은 5단계까지 해독한다. git 이력은 검사하지 않는다(`history_not_scanned`).
- **PR의 merge base 쪽 검사**([A116](../decisions/execution.md#소스와-실행), [PR 변경 내용](../REVIEW.md#pr-변경-내용)).
  - 이 task와 따로, 노드가 PR 소스를 취득하는 중에 돈다.
    - 줄을 지운 파일의 merge base 쪽 파일 전체를 scratch 트리에 쓴다.
    - 같은 gitleaks를 같은 argv·템플릿으로 한 번 돌린다. 설정은 같은 설정에 읽음 표지 규칙 하나를 더한 것이다.
    - 루트는 `.`이고 설정·템플릿·빈 무시 디렉터리는 트리 밖에 둔다.
  - gitleaks는 이진으로 보이는 파일 등을 말없이 건너뛰므로, 검사마다 새 난수 표지를 모든 파일 끝에 한 줄로 덧붙이고 그 표지가 그 파일의 마지막 줄로 보고된 파일만 읽은 것으로 본다.
    - 읽은 것으로 보이지 않은 파일은 탐지가 없어도 검사하지 않은 파일(`path_not_read`)이다.
  - 트리에는 `.gitleaksignore`를 쓰지 않고 저장소의 무시 목록도 적용하지 않는다.
  - 기본 allowlist 경로는 읽지 않으므로 검사하지 않은 파일이다.
  - 표지를 더해 한 조각(100,000바이트)을 넘는 base 파일은 쓰지 않고(`size_budget`), 8.30.x가 아닌 gitleaks의 트리 검사는 쓰지 않는다(`scan_failed`).
  - `version`이 시험한 형식이 아니거나, 종료 코드(0은 탐지 없음, 3은 탐지 있음)·템플릿 레코드·트레일러 수가 맞지 않거나, 보고가 4 MiB를 넘거나, 주지 않은 경로를 보고하면 검사가 아니다.
  - 결과는 task 관찰이 아니다. 파일 수와 규칙이 단계 기록의 `base_scan`에 남는다.
  - 실행은 실행기를 거치고 취득 intent가 감싼다.
  - **대상과 blob.**
    - 검사할 파일은 변경 내용(`change-context.json`)에서만 고른다.
    - 지운 hunk가 아니라 파일 전체를 검사한다. 규칙이 같은 줄의 문맥(설정·키 이름)과 여러 줄 블록(개인 키)을 보기 때문이다.
    - 저장소의 `.gitleaks.toml`·`.gitleaksignore`나 다른 설정 파일은 대상 선택에도 설정에도 쓰이지 않는다. 트리에 들어간 `.gitleaks.toml`보다 명시한 `--config`가 앞선다.
    - base blob은 변경 계산이 같은 bare 저장소에 받아 둔 것을 쓴다. 없으면 같은 원격(promisor)에서 크기를 먼저 보고 받는다.
  - **읽음 표지.**
    - 표지는 `codeyereadmark`와 16바이트 hex이고 설정에 더한 규칙 `codeye-read-mark`가 그것만 맞춘다.
    - 표지 보고는 탐지가 아니고 마지막 조각을 읽었다는 것뿐이다. 모든 규칙이 그 파일에 적용됐다는 뜻은 아니다. 규칙별 경로 allowlist는 그 규칙만 끈다. head 검사와 같은 한계다.
    - 다른 줄의 표지는 읽은 것이 아니다. 트리에 없는 파일의 표지는 검사 전체를 `scan_failed`로 만든다.
    - 표지 보고가 4 MiB를 넘으면 검사 전체가 `size_budget`이다. 1 KB가 넘는 경로의 파일이 수천 개인 PR이 그렇다.
    - gitleaks의 판이나 로그 문구에 기대지 않으므로 건너뛰는 규칙이 늘어도 닫힌 쪽으로 끝난다.
  - **조각 크기.** 표지 줄은 많아야 48바이트라 base 파일은 99,952바이트까지(`gitleaks.Analyzer.MaxFileBytes`, `source.BaseScanner.MaxFileBytes`)이고 그 크기의 파일은 한 조각이다.
    - 첫 읽기가 로컬 정규 파일에서 요청한 만큼 돌려준다는 가정에 기대므로, 짧게 읽기를 돌려주는 파일 시스템(네트워크)에서는 일치를 놓칠 수 있다(노드의 scratch는 로컬 디스크를 전제한다).
    - 표지를 더한 크기가 100,000바이트를 넘는 파일은 표지가 보고돼도 읽은 것으로 보지 않는다. 표지 자체가 경계에 걸리면 `path_not_read`다(닫힌 쪽).
  - **결과와 이유.** 검사하지 못한 파일의 이유는 `tool_not_configured`(노드에 gitleaks 없음), `time_budget`, `size_budget`, `blob_unavailable`, `path_not_read`, `scan_failed`, `not_recorded`(결과가 없거나 깨진 고정 스냅샷)다.
    - 트리 작업 디렉터리 `base-scan/`은 검사 뒤 지운다. 지우지 못하면 base 글이 스냅샷 옆에 남지 않도록 취득이 `source_unavailable`로 실패한다. 취득의 정리가 root째 지운다.
    - 정리를 확인하지 못한 경우(`recovery_required`)만 트리가 bare 저장소와 함께 `recovery-required` 표지와 남는다. 자동으로 지우는 코드는 없으며 운영자가 복구할 때 그 root를 지운다.
    - gitleaks는 실행기가 argv·cwd(트리)·명시 환경·제한시간·출력 상한으로 실행하고 개별 프로세스는 취득 intent가 감싼다.
- **이름으로 뺀 파일의 검사**([A159](../decisions/execution.md#소스와-실행)).
  - 스냅샷이 이름 때문에 빼는 일반 파일(`secret_file_policy`: `.env`, `*.pem`, `credentials.json` 등)은 소스 확보가 읽는 동안 검사한다.
    - 검사는 위 merge base 검사와 같은 트리 검사다. 설정·읽음 표지·조각 크기가 같다.
    - 트리는 확보 root의 `withheld-scan/`이고 스냅샷을 확정하기 전에 지운다. 지우지 못하면 확보가 실패한다.
  - 결과는 manifest 옆 `withheld-scan.json`에 남는다. 이 파일은 manifest digest에 묶인다.
    - 파일마다 `clean`, `flagged`(규칙과 줄), `not_scanned`(이유)다.
    - gitleaks task가 envelope의 `secret_named_files`로 싣는다.
    - 이 파일들은 스냅샷 파일이 아니므로 관찰·발견·처리 파일이 아니다.
    - 한계는 `secret_named_files_flagged`(탐지 있음)와 `secret_named_files_not_scanned`(검사하지 못한 항목 있음)다.
  - 검사하지 못한 이유:
    - merge base 검사의 이유 `tool_not_configured`, `time_budget`, `size_budget`, `path_not_read`, `scan_failed`.
    - `unreadable`(읽지 못함), `directory_not_scanned`(이름 때문에 뺀 폴더, credential 디렉터리), `credential_directory_not_scanned`(Git이 하나씩 적는 credential 디렉터리 안의 파일).
  - 예산은 파일 하나가 99,952바이트 이하, 합계 16 MiB, 4,096개, 1분이다. Git은 남은 확보 시간의 절반 이하다.
  - 시험은 TC-1361~1363이다.
- **공개용 값**([A158](../decisions/analyzers.md#분석기)).
  - `generic-api-key`의 한 줄 탐지 가운데 일치한 값 자체가 공개용인 것은 관찰로 내지 않는다. 값은 보고한 열 범위의 마지막 값 토큰이다. 공개용 값은 다음이다.
    - 이름이 `manifest.json`이고 `manifest_version`이 있는 파일의 최상위 `key`가 DER 공개 키이거나 RSA 공개 키의 틀인 값.
    - P-256 위의 압축하지 않은 점(Web Push의 VAPID 공개 키, `p256dh`).
    - 연속한 바이트로 된 알파벳(base64·16진수 알파벳).
  - 모든 scan과 읽음 증명 검사가 끝나고 작업이 실패하지 않았으며 그 파일을 읽었다고 보였을 때만 뺀다. 그 밖에는 관찰로 남는다.
  - CODEYE 설정은 바꾸지 않는다. 그래서 보통 검사, 읽음 증명 검사, merge base 검사, 이름으로 뺀 파일의 검사가 찾는 것은 이 규칙과 관계없다.
  - 공개용 값만 탐지된 파일은 처리 파일이 아니고(`flagged_public_value`) envelope의 `withheld_from_model`에 있다. 모델 입력 선별과 보고서의 코드 발췌는 이 목록을 작업 결과와 관계없이 통째로 뺀다. 한계 `public_values_not_reported`, rule pack 선택 `public-values=not-reported`.
- **읽음 증명 검사(head 검사)**([A117](../decisions/analyzers.md#분석기)).
  - gitleaks 8.30.1은 파일을 조각으로 읽는다.
    - 먼저 100,000바이트를 읽고, 빈 줄이 나올 때까지 최대 25,000바이트를 더 읽은 뒤 자른다(`sources/file.go`·`common.go`).
    - 경계에 걸친 일치는 보고되지 않고, 내용으로 이진·압축으로 본 파일과 열지 못한 파일은 말없이 건너뛴다.
  - 그래서 보통 검사가 성공하면 같은 task가 한 번 더 검사한다.
    - 범위의 비어 있지 않은 UTF-8 텍스트 파일을 manifest로 확인한 스냅샷 바이트에서 task scratch의 사본 트리(`analyzers/gitleaks/read/`)로 옮긴다.
    - 실행 이름은 `gitleaks.read`이고 묶음이 여럿이면 `gitleaks.read.b01`…이다.
    - 사본은 파일마다 줄 단위로 자른 조각(많아야 99,952바이트)이고 이어지는 조각은 32,767바이트 이상 겹친다.
    - 조각 [a, b)는 99,952바이트(표지 줄을 더해 100,000바이트 이하) 안에 드는 만큼의 줄을 담고, 다음 조각은 a 뒤의 줄 [u, v) 가운데 v−1+32,768(`pieceOverlap`) 이후의 첫 줄 시작(없으면 파일 끝)이 b 이하인 마지막 줄의 끝 v에서 시작한다.
    - 한 조각에 드는 파일은 조각 하나다.
    - 사본은 sync하지 않고 쓴다.
    - 조각마다 끝에 난수 읽음 표지 한 줄을 붙이고(16진 숫자 16개를 두 번씩 섞은 것이라 entropy가 늘 같다), 모든 조각의 표지가 그 조각의 마지막 줄로 보고된 파일만 읽은 것이다.
  - argv는 보통 검사와 같고 `--timeout <초>`를 `--` 앞에 더하며, 설정은 보통 검사의 설정에 표지 규칙 하나를 더한 것이다.
  - **증명되는 범위.** 시작한 줄에서 끝나는 일치(길이와 상관없음)와 길이가 32,768바이트 이하인 일치는 그 일치를 통째로 담은 조각에서 찾는다.
    - 해독한 글의 일치는 그 글을 해독한 원문 구간으로 센다.
    - CODEYE 설정(기본 규칙 222개 중 정규식 221개)을 정규식 구문 트리로 재면 줄바꿈을 지날 수 있는 규칙은 162개이고 상한이 있는 것은 모두 1,213바이트 이하다(가장 긴 것 `grafana-api-key`).
      - 상한 없이 여러 줄을 지날 수 있는 규칙은 12개다: `private-key`, `curl-auth-header`, `curl-auth-user`, `jwt-base64`, `kubernetes-secret-yaml`, `generic-api-key`, `jwt`, `facebook-page-access-token`, `flyio-access-token`, `freemius-secret-key`, `nuget-config-password`, `yandex-access-token`.
    - 개인 키 블록은 RSA 16,384비트 PEM도 약 12.6 KB라 상한 안이다.
    - 조각의 처음과 끝은 글의 처음과 끝이라 `$`·`\z`가 조각 끝에서도 맞고, 그런 일치는 더 많이 가리는 쪽으로만 틀린다.
    - 같은 조각에서 같은 규칙의 다른 일치가 겹쳐 앞서고 entropy·allowlist로 버려지는 경우는 gitleaks의 보통 조각에도 있는 성질이라 막지 않는다.
    - **남는 한계: 한 조각을 넘는 파일에서 여러 줄에 걸치고 32,768바이트보다 긴 일치는 놓칠 수 있다**(상한 없는 여러 줄 규칙 12개, `large_files_read_in_pieces`).
  - **합치기.**
    - 조각의 보고는 원래 경로·줄로 바꾸고, 다음 조각의 첫 줄보다 앞에서 시작한 보고만 쓴다.
    - 기본 allowlist 밖 파일의 보고에는 저장소 `.gitleaksignore`의 지문을 그대로 따른다.
    - 보통 검사의 관찰과 (경로, 규칙, 시작 줄)로 하나씩 짝지어, 짝이 없는 것만 관찰로 더한다.
    - 짝이 있고 읽음 검사의 끝 줄이 더 뒤이면 그 관찰을 읽음 검사의 넓은 범위로 바꾼다. 마지막 줄이 보통 검사의 조각 경계에 걸친 일치가 그렇다. 그 밖의 보통 검사 관찰은 바뀌지 않는다.
    - 읽음 검사 stdout의 레코드는 저장 전에 바이트 순으로 정렬하므로 같은 입력은 같은 stdout을 저장한다. stderr에는 gitleaks의 시각 로그가 있어 실행마다 다르다.
  - **처리 파일.** `processed_paths`는 읽었다고 보인 파일 가운데 allowlist 선별에 걸리지 않은 것이고, `target.properties`의 `read_proof=marked_pieces`·`piece_overlap_bytes=32768`이 이 의미를 알린다.
    - 읽지 않은 텍스트 파일은 단위로 센다:
      - `not_shown_read`(표지가 보이지 않음)
      - `line_too_long_for_pieces`(긴 줄과 그 뒤 32,768바이트를 한 조각에 담을 수 없음, 대략 줄바꿈 포함 67,185바이트를 넘는 줄 뒤에 글이 더 있음)
      - `allowlist_name_unscreenable`
      - `read_check_time_budget`
      - `read_check_size_budget`(사본 2 GiB 초과)
      - `read_check_failed`(묶음의 종료 코드·로그·트레일러 불일치나 주지 않은 경로의 보고)
    - 하나라도 있으면 한계 `files_not_shown_read`가 남고 그 파일은 모델 입력에서 뺀다([모델 입력의 비밀값 선별](#모델-입력의-비밀값-선별)).
    - **조각으로 자를 수 없는 조건.** 어떤 줄 [u, v)에서 v−1+32,768 이후의 첫 줄 시작(없으면 파일 끝)이 u보다 99,952바이트 넘게 뒤에 있을 때다.
      - 그러면 그 줄의 끝에서 시작하는 32,768바이트 이하의 여러 줄 일치를 통째로 담는 줄 단위 조각이 없어, 어떤 자르기로도 위 범위를 지킬 수 없다.
      - 이 조건이 거짓이면 자르기는 언제나 끝난다.
      - 조각에 들지 않는 67,185~99,952바이트의 줄도 이 조건에 들며, 모델 입력에서 빼는 쪽으로만 틀린다.
    - **단위와 한계.** 0이 아닐 때만 센다.
      - 단위: `scanned_text`(allowlist 밖, 읽음), `screened_default_allowlist`, `flagged_default_allowlist`, `skipped_default_allowlist`, `not_text`, `skipped_empty`와 위의 읽지 않은 이유.
      - 한계: `files_not_shown_read`(읽지 않은 텍스트 파일이 있고 모델 입력에서 뺌), `default_allowlist_files_flagged`, `large_files_read_in_pieces`(한 조각을 넘는 파일을 겹치는 조각으로 읽음).
  - **예산.** 묶음은 조각 바이트 32 MiB, 표지 보고의 예상 크기는 stdout 한도의 1/4 이하이고 모델 입력 경로를 먼저 검사한다.
    - 모든 묶음이 보통 검사 한 번의 제한시간(`Settings.Timeout`)을 나눠 쓰고 남은 시간이 1초 미만이면 그 묶음부터 `read_check_time_budget`이며, 사본을 쓴 뒤에 잰 남은 시간을 gitleaks `--timeout`으로 준다.
    - 사본 크기 한도 2 GiB는 원본 바이트로 세며, 겹침 때문에 실제로 쓰는 바이트는 한 조각을 넘는 파일에서 약 1.5배까지다.
    - gitleaks가 스스로 멈춘 묶음과 그 뒤 묶음의 파일은 `read_check_time_budget`이고 task는 성공한다.
      - 부분 검사에서는 규칙 일부만 돌았을 수 있어 그 묶음의 표지는 하나도 믿지 않는다.
    - gitleaks 판이 표지 보고의 모양을 바꾸면 그 묶음은 `read_check_failed`가 되어 그 파일을 보내지 않는다.
    - 시험하지 않은 판에서도 읽음 검사는 같고 `tool_version_untested`가 남는다.
    - 실행기 제한시간(그보다 30초 김)을 넘거나, 취소되거나, 정리를 확인하지 못하거나, stdout이 잘리면 보통 검사와 같은 실패다.
    - 읽음 검사할 파일이 있는데 하나도 읽었다고 보이지 않으면 task는 `failed`(`files_not_shown_read`)다.
    - 사본은 어느 길에서도 envelope를 쓰기 전에 지우고, 지우지 못하면 `failed`(`read_copy_not_removed`)다.
  - **잰 시간.** 이 저장소(2,764개)에서 보통 검사 3.3초, 읽음 검사 4.6초(gitleaks 3.7초). 22,112개 파일(이 저장소 8벌)에서 보통 검사 28.2초, 읽음 검사 38.2초(gitleaks 30.6초, 사본 쓰기·지우기 약 7.5초).
  - **실도구 시험.** CI의 packages 부분이 gitleaks 8.30.1을 Go 모듈로 설치해(`go install`, Go checksum database 확인, 판 문자열 확인) `CODEYE_TEST_GITLEAKS`로 실도구 시험을 돌린다.
  - PR의 merge base 쪽 검사는 파일을 조각으로 나누지 않는다. 한 조각에 드는 파일(99,952바이트 이하)만 깨끗하다고 본다([A116](../decisions/execution.md#소스와-실행), [A117](../decisions/analyzers.md#분석기)).
- 열은 기록하지 않는다(`secret_columns_not_recorded`). 8.30은 첫 줄 뒤에서 열을 1씩 크게 보고하고, 큰 파일 경계의 동작은 알 수 없다. 위치는 줄 범위뿐이다. 열은 [값의 자리](#모델-입력의-비밀값-선별)를 구할 때만 쓰고, 그때는 줄에서 센 앞뒤 길이로 한 번 더 확인한다.

| 종료/로그 | 결과 |
|---|---|
| exit 0, 로그 "no leaks found", 레코드 0, 종료 레코드 `findings:0` | 성공(`success_without_findings`) |
| exit 3, 로그 "leaks found: N" = 레코드 수 N > 0 | 성공(`success_with_findings`) |
| exit 1, 건너뛴 경로·오류 로그 | `failed`/`scan_incomplete`(루트별 도구 오류) |
| 종료 코드·로그·레코드 수 불일치 | `failed`/`exit_status_mismatch` |
| 템플릿 레코드 손상, 종료 레코드 없음 | `failed`/`output_unparsed` |
| 선택된 스냅샷 파일이 아닌 결과 | 레코드를 버리고 `failed`/`result_outside_snapshot` |
| 그 밖의 종료 코드 | `failed`/`gitleaks_failed` |

### 비밀값 처리

원래 비밀값, 그 일부, 소문자형, hex, hash는 다음 어디에도 없어야 한다. executor가 저장하는 stdout·stderr 산출물, envelope와 보고서, 전체·코드 제외 내보내기(JSON, HTML, Markdown), DB 행, 로그, 웹 UI, CODEYE가 만드는 모델 입력이다.

- gitleaks는 CODEYE 보고 템플릿으로만 출력한다.
  - 템플릿은 규칙, 파일, symlink 표시, 줄·열, entropy와 값의 앞뒤에 있는 글의 길이만 찍는다. 길이는 `--redact=100`이 값을 `REDACTED`로 바꾼 `.Match`(`value_before`·`value_after`)와 `.Line`(`line_before`·`line_after`)에서 센다. `.Secret`·`.Fingerprint`·커밋·작성자는 읽지 않는다. `validate_bundle`이 템플릿 상수를 검사한다.
  - `--redact=100`은 로그도 가린다.
  - 로그 수준은 info로 고정한다. debug·trace는 원문과 해독값을 찍는다. `-v`는 주지 않는다.
- 관찰 문구는 고정 템플릿 `secret detected by gitleaks rule <rule> (value withheld)`이며 entropy와 위치도 넣지 않는다.
- fingerprint는 `report.ToolFingerprint(analyzer, rule, path, "", 고정 문구)`다. 비밀값 hash를 쓰지 않는다. 같은 파일에서 같은 규칙이 두 번 탐지되면 fingerprint가 같은 finding 두 개가 되고, 사람의 판정은 이월되지 않으며, run 비교는 `ambiguous`로 표시한다.
- 이 팩의 관찰에는 코드가 없다. lizard 산출물은 함수 이름·줄·지표, jscpd 산출물은 경로·줄 범위만 담는다.
- 비밀값 finding 위치의 `blob_sha256`은 파일 전체 hash이며 스냅샷 manifest에도 이미 있다. 짧은 비밀값 한 줄만 담은 파일은 내용을 추측해 대조할 수 있다. 코드 제외 내보내기에서도 지우지 않는다.
- 비밀값 분석기는 envelope의 `analyzer.purpose=secrets`로 판별한다([분석기 목적](../ANALYZERS.md#분석기-목적)). 도구 이름 목록을 두지 않는다.

### 모델 입력의 비밀값 선별

비밀값 분석기(`purpose=secrets`인 descriptor와 envelope)의 결과가 모델에 가릴 줄과 읽지 못할 파일을 정한다. 규칙은 [`internal/worker/sourceview/screen.go`](../../internal/worker/sourceview/screen.go)에, 결과별 처리는 [모델 연결](../REVIEW.md#모델-입력의-비밀값-선별)에 있다.

분석기 쪽에서 지켜야 할 것은 다음과 같다.

- 비밀값 작업은 모든 단계의 대화보다 먼저 끝난다. 비밀값 작업이 `succeeded`가 아니거나 계획에 없으면 `model_input_not_secret_screened`가 남는다.
- 실패·부분 envelope라도 해석되면 그 관찰 경로는 모델 입력에서 통째로 뺀다.
- 관찰의 값이 파일의 어느 바이트인지 정확히 알 때만 그 자리를 `analysis.TaskResult.SecretSpans`에 관찰 ID로 넣는다. 자리가 있는 관찰만 [줄을 가리고](../REVIEW.md#가린-줄), 하나라도 없는 파일은 통째로 뺀다([A251](../decisions/stages.md#분석-단계)).
  - 이 필드는 워커의 메모리에만 있다. envelope, 노드 이벤트, 로그에는 쓰지 않는다. 저장하는 gitleaks 출력에 있는 것은 줄·열과 앞뒤 길이뿐이고 값은 없다.
  - gitleaks는 보통 검사의 줄과 열, 일치에서 값의 앞뒤 길이로 자리를 구한다([`value.go`](../../internal/worker/analysis/gitleaks/value.go)). 그 자리에서 줄의 처음과 끝까지의 길이가 `.Line`에서 센 길이와 같아야 한다. 한 글자라도 옆이면 맞지 않는다. 그 자리의 스냅샷 글은 보고된 entropy와도 맞아야 한다.
  - 읽음 검사도 같은 줄을 보고해야 한다. 읽음 검사만 보고했거나 더 길게 보고한 것, 부호를 풀어 찾은 값, 한 조각(약 100 KB)보다 큰 파일의 값, 8.30이 아닌 gitleaks가 찾은 값에는 자리가 없다.
- "완전한 성공"은 `succeeded`, 부분 파싱 아님, parse OK다.
- 비밀값 결과의 문구는 모델에 가지 않는다. 정적 분석 단계는 고정된 문구와 위치만 받는다.

### 선별의 한계

- gitleaks 기본 allowlist에 걸린 텍스트 파일(`go.mod`·`go.sum`, lock 파일, `vendor/` 일부, svg 등)은 읽음 검사가 다른 이름으로 선별만 한다.
  - 보고가 있으면 모델 입력에서 빼지만 발견으로 내지 않는다. 보고서에는 수로만 보이고 경로·규칙 ID는 보이지 않는다.
  - checksum manifest(위 목록)에 붙여 넣은 일반 모양 비밀값은 찾지 않는다.
  - 저장소 `.gitleaksignore`는 이 선별에 쓰지 않는다.
  - `node_modules` 아래 설치 트리는 스냅샷 파일이 아니라 범위 밖이다.
- `read_proof`가 있는 성공 envelope에서 처리 파일이 아닌 범위 안 파일은 모델 입력에서 뺀다.
  - 긴 줄 때문에 조각으로 자를 수 없는 파일(한 줄 JSON·압축된 스크립트 등, `line_too_long_for_pieces`)도 여기에 든다.
  - 뺀 파일에서 끌어낸 사실(환경 문서의 요구 문자열 등)은 모델 입력에 남을 수 있다.
  - 읽음 표지가 없는 envelope는 탐지 파일만 통째로 뺀다.
  - 읽기 도구의 거절 `secret_withheld`는 [통째로 뺀 파일](../REVIEW.md#가린-줄) 모두에 쓴다.
  - 이진·UTF-8이 아닌 파일은 처리 파일이 아니지만 읽기 도구가 원래 그런 파일을 보여 주지 않으므로 잃는 것이 없다.
- 한 조각을 넘는 파일에서 여러 줄에 걸치고 32,768바이트보다 긴 일치는 놓칠 수 있다(위 읽음 증명 검사).
- 저장소 `.gitleaksignore`가 숨긴 탐지도 같다. 저장소가 받아들인 값으로 보고 따르며 그 파일은 digest와 함께 규칙 문맥에 남는다. 그래서 무시 항목이 숨긴 탐지의 파일은 모델 입력이 될 수 있다(기본 allowlist 파일의 선별에는 무시 항목을 쓰지 않는다).
- 비밀값 규칙이 모르는 형식(임의 문자열 암호)과 git 이력 안의 지운 비밀값은 선별되지 않는다.
- 값의 자리를 모르는 보고에서는 보고된 줄에서 비밀값일 수 있는 글(따옴표 안, 대입의 오른쪽, URL의 비밀번호)을 값으로 보고 다른 파일에서 찾는다. 값의 일부만 떼어 쓴 줄은 찾지 못한다.
- pyright 메시지의 문자열 literal 값처럼 다른 분석기의 진단 문구는 이 팩이 가리지 않는다. 탐지된 값과 같은 글만 모델 입력에서 가린다.
