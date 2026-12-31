# JavaScript·TypeScript 분석기

타입 검사(tsc), ESLint, 모듈 의존 규칙 검사(dependency-cruiser)를 실행하는 법이다. 모든 분석기가 함께 따르는 규칙과 도구 설정은 [정적 분석기](../ANALYZERS.md)에 있다.

**차례**: [모듈과 tsconfig](#모듈과-tsconfig) · [JS/TS 실행](#jsts-실행) · [저장소 코드와 tsconfig 검사](#저장소-코드와-tsconfig-검사) · [의존성 공백](#의존성-공백) · [JS/TS 규칙 문맥과 억제](#jsts-규칙-문맥과-억제) · [JS/TS 엔진 중복](#jsts-엔진-중복) · [JS/TS 종료 코드와 결과](#jsts-종료-코드와-결과) · [JS/TS 모듈 의존 규칙](#jsts-모듈-의존-규칙)

## JS/TS 팩

ESLint 구문 규칙(기준), tsc, type-aware ESLint(추가 깊이)를 공유 `--node` toolchain으로 실행한다. 구현은 `internal/worker/analysis/{jsts,eslint,tsc}`, 결정은 [A26](../decisions/analyzers.md#분석기)이다. 세 작업 모두 `RepositoryCode=false`다.

- **기준이 ESLint 구문 규칙인 이유.**
  - 스냅샷은 `node_modules`를 항상 제외하므로 실제 저장소에서 tsc는 대부분 의존성 공백으로 끝난다.
  - 구문 규칙(`@eslint/js` recommended, TS 파일에는 typescript-eslint recommended)은 타입 정보 없이 JS·TS 모듈 모두에서 끝까지 실행된다.
  - `--node`와 `--eslint`만 있는 노드도 분석 capability를 광고한다.

### 모듈과 tsconfig

| 분석기 | 계획 단위 |
|---|---|
| ESLint 기준 | JS/TS 소스가 있는 모든 모듈 |
| tsc | `tsconfig.json`이 있는 모듈 |
| ESLint type-aware | `tsconfig.json`과 TS 소스가 있는 모듈 또는 `tsconfig.json` 없이 범위에 JS 소스가 있는 모듈 |

- `package.json`이 있는 디렉터리(testdata·숨김 디렉터리 제외)가 모듈이다.
  - 어느 모듈에도 속하지 않는 소스는 루트 모듈(`.`)에 둔다. 루트에 `package.json`이 없으면 `no_package_json_module` 제약을 남긴다.
  - 중첩 모듈의 파일은 그 모듈의 작업이 맡는다.
  - `jsts.PackageModules`는 env.discover의 모듈 탐지와 같은 결과를 내도록 시험으로 묶었다.
- tsconfig는 `<모듈>/tsconfig.json` 하나다. tsc와 TS용 type-aware 작업은 그 체인(`extends`·`references`)을 `config_files`에 기록한다.
- `tsconfig.json`이 없는 JS 모듈은 기준선과 선택 보강 작업을 받는다. 보강은 격리된 관리 프로그램에서만 `checkJs`를 켠다. 저장소 tsconfig가 `allowJs`·`checkJs`를 켜면 tsc가 따른다.
- 도구 스크립트는 같은 이름의 npm 패키지 안에 있어야 하고 `<node> <script> <args>`로 실행한다. `--node` 없이 도구만 지정하면 `toolchain_not_configured`다.

### JS/TS 실행

환경은 `PATH`=node 디렉터리, `LANG=C.UTF-8`(Windows는 `SystemRoot`)이고 cwd는 작업 사본의 모듈 디렉터리다. 설정 파일은 task scratch(`analyzers/<key>/cfg/`)에 둔다.

```text
eslint: <node> <eslint.js> --no-config-lookup -c <scratch>/cfg/eslint.config.cjs --no-inline-config
        --suppressions-location <scratch>/cfg/eslint-suppressions.json --no-warn-ignored
        --no-error-on-unmatched-pattern --format json -- <./경로...>
tsc:    <node> <tsc> --noEmit --pretty false --incremental false --composite false --ignoreDeprecations 6.0
        --noUnusedLocals false --noUnusedParameters false --noFallthroughCasesInSwitch false -p ./tsconfig.json [--showConfig]
```

- 실행 순서: eslint는 `eslint.version` → `eslint.check`, tsc는 `tsc.version` → `tsc.config`(`--showConfig`) → `tsc.check`.
- **solution 설정.** `files: []`와 `references`만 있는 설정은 tsc가 아무것도 검사하지 않고 exit 0을 낸다. 이때는 모듈 안 참조 프로젝트를 최대 8개까지 `tsc.config.rNN`·`tsc.check.rNN`으로 검사하고 `solution_config_references_checked`를 남긴다. 모듈 밖 참조와 상한 초과는 제약으로 남긴다.
- eslint JSON은 `-o` 파일이 아니라 stdout으로 받는다. 관찰의 `raw_ref`가 기록된 stream에 묶여야 하기 때문이다.
- ESLint와 tsc의 열은 UTF-16이며 스냅샷 원문(BOM 제외)으로 byte 열로 바꾼다.
- eslint는 `--cache`를 쓰지 않는다. tsc는 `--noEmit`에 `--incremental false --composite false`를 더한다(`--noEmit`만으로는 `tsconfig.tsbuildinfo`를 쓴다). `--build`는 쓰지 않는다.
- TypeScript 6의 폐기 옵션(`moduleResolution: node`, `baseUrl` 등)은 옵션 단계에서 검사를 멈추므로 `--ignoreDeprecations 6.0`으로 계속하고 type-aware 작업에서 보이면 `typescript_deprecations_ignored`를 남긴다.

### 저장소 코드와 tsconfig 검사

- **ESLint 설정.** 저장소 `eslint.config.*`·`.eslintrc.*`는 실행 가능한 JS이므로 `--no-config-lookup -c <관리 설정>`으로 읽지 않는다.
  - 관리 설정은 `@eslint/js`·`typescript-eslint`를 eslint와 같은 도구 `node_modules`의 절대 진입 경로로 `require`하고 저장소 `node_modules`에서 plugin·parser를 찾지 않는다.
  - `repository_config=overridden`과 `repository_eslint_config_not_loaded`를 기록한다.
  - 저장소 설정을 따르는 실행은 없으므로 저장소가 정한 규칙·plugin 결과는 보이지 않는다.
  - `.eslintignore`는 eslint 10이 읽지 않으며 `eslintignore_unsupported`로 남긴다.
  - `package.json`의 `eslintConfig`는 flat config가 읽지 않고, cwd의 `eslint-suppressions.json`은 관리 경로가 대신한다.
- **tsc.** `tsconfig.json`은 JSONC 데이터로 읽는다. tsc와 typescript-eslint `parserOptions.project` 프로그램은 tsconfig 언어 서비스 `plugins`를 읽지 않는다. `NODE_ENV`는 넘기지 않는다.
- **TS type-aware.** 관리 설정의 `project`는 `./tsconfig.json`, `tsconfigRootDir`는 모듈 디렉터리다. 절대 작업 경로의 `(`·`[`·`*`를 typescript-eslint가 glob으로 확장하므로 상대 경로를 쓴다. projectService 방식은 쓰지 않는다.
- **관리 JS 타입 보강.** `tsconfig.json`이 없는 모듈에서 범위 내 일반 `.js`·`.jsx`·`.mjs`·`.cjs` 파일만 스냅샷 해시와 대조해 별도 임시 디렉터리에 복제한다.
  - 링크, 벤더·생성·예제 경로, 최소화 파일과 ESLint 설정 파일을 입력으로 받지 않는다.
  - 선택한 파일과 운영자가 설치한 TypeScript의 ES2022·DOM 표준 타입 파일만 읽는 컴파일러를 사용한다.
  - 모듈 import·파일 경로와 패키지에 대한 타입 참조·`@types`·프로젝트 설정은 해석하지 않는다.
  - 관찰 문서에 `type_analysis=isolated_javascript_primitive_rejections`를 기록한다. 보고서에서 규칙 팩·표준 타입 가정·검사 한계를 확인할 수 있다.
- 관리 JS 타입 보강의 한도:
  - 모듈당 최대 48개 파일, 파일당 128 KiB, 소스 합계 1 MiB, 실행 단계당 25초다. Node old-space를 192 MiB로 제한한다.
  - 소스가 한도를 넘으면 `javascript_type_input_budget_exceeded`, 지원하지 않는 텍스트면 `javascript_type_input_unsupported`로 보강 작업을 건너뛴다.
  - `third-party`나 `third_party` 등 보강 대상이 아닌 파일은 관찰 문서에 제외 수를 남긴다.
  - 선택 범위의 JS 파일이 모두 제외되면 `javascript_type_no_eligible_files`로 표시한다.
  - 실행기 또는 도구가 실패하면 결과와 사유를 남긴다. 필수 구문 분석 작업은 따로 실행한다.
- **의존성 코드.** 모듈 경로나 그 상위에 `node_modules`가 있으면 tsc와 TS용 type-aware 작업은 실행 전에 `skipped_policy`(`node_modules_outside_snapshot`)다. 출처를 manifest에 묶을 수 없기 때문이다.
  - 예외는 이번 attempt의 `deps.javascript` 기록이 `installed_dirs`로 적은 디렉터리다. 링크가 아닌 실제 디렉터리일 때만 받아들인다([JS/TS 의존성 받기](dependencies.md#jsts-의존성-받기)).
  - 기준선과 관리 JS 타입 보강은 의존성 디렉터리를 사용하지 않는다.

tsc와 type-aware 작업은 실행 전에 tsconfig 체인 전체(루트, 로컬 `extends`, `references`)를 검사한다. 기록에는 옵션 이름만 남긴다(`tsconfig_option_<snake_name>`).

- **쓰기 옵션 → `skipped_policy`(`tsconfig_write_option`).**
  - `generateTrace`·`generateCpuProfile`은 값과 무관하게 거부한다.
  - `outDir`·`declarationDir`·`outFile`·`tsBuildInfoFile`은 적용 플래그 아래에서 아무것도 쓰지 않는다. 그래서 스냅샷 안을 가리키면 허용하고, 절대 경로이거나 스냅샷을 벗어나면 거부한다.
  - 실효 설정(`--showConfig`)에서 `noEmit`이 true가 아니거나 `incremental`·`composite`가 켜져 있으면 거부한다.
- **호스트 경로 → `skipped_policy`(`tsconfig_outside_snapshot`).**
  - 다음이 절대 경로이거나 정규화 후 스냅샷을 벗어나면 거부한다: `files`·`include`·`exclude`·`baseUrl`·`rootDir`·`rootDirs`·`typeRoots`, 경로 모양 `types`, `paths`(자기 `baseUrl` 또는 설정 디렉터리 기준), `extends`·`references`.
  - `${configDir}`는 검사 대상 설정 디렉터리로 푼다.
  - 작업 사본 안 symlink를 따라 밖으로 나가는 경로도 거부한다(`tsconfig_option_symlink`).
  - `--showConfig` 결과도 같은 검사를 거친다.
  - 루트 파일이 스냅샷 밖이면 `program_files_outside_snapshot`이다.
- **진단 본문.** 메시지의 작업·도구 경로는 표지로 바꾸고 남은 따옴표 안 절대 경로는 `[host path withheld]`로 바꾼다. 작업 사본 밖 설정 파일의 진단은 본문 없이 기록한다.
- **argv.** eslint는 `--` 뒤에 `./` 접두 경로를 둔다. tsc는 `--`를 받지 않으므로(TS5023) `-p` 값에 항상 `./`를 붙인다.

### 의존성 공백

해석되지 않는 모듈·타입은 coverage 공백이며 결함이나 clean으로 세지 않는다. 공백 코드는 `jsts.GapCodes`(TS2307, 2580, 2582, 2591, 2593, 2688, 2792, 2867, 2868, 2875, 2882, 6305, 7016, 7026)다. 7016은 type-aware ESLint의 관리 규칙이 어댑터에 알리도록 목록에 남지만 공백으로 세지 않는다(아래).

- **타입 선언이 없는 모듈은 공백이 아니다.** tsc와 type-aware ESLint는 TS7016을 한계 `untyped_modules_as_any`로 남기고 나머지 진단을 보고한다([A163](../decisions/analyzers.md#분석기)).
  - TS7016("Could not find a declaration file for module")은 import가 JavaScript 파일(의존성의 진입 파일이나 저장소 파일)로 해석되었지만 그 모듈에 타입 선언이 없어 타입이 `any`라는 뜻이다. 모듈은 있다.
  - 설치되지 않은 패키지는 TS2307이다.
  - 이 진단은 공백도 관찰도 아닌 한계로 남긴다. strict 설정에서 이 진단 하나로 실행 전체가 `dependency_unavailable`이 되면 모든 타입 진단을 잃기 때문이다.
  - `any`에서 이어지는 진단도 보고한다. 콜백 인자의 암묵적 any TS7006, type-aware ESLint의 `no-unsafe-*`다. 저장소 자신의 tsc와 type-aware lint가 같은 tsconfig에서 같은 `any`를 보기 때문이다.
  - 같은 실행에 없는 패키지가 있으면 공백이다.

- **저장소 안 파일을 찾지 못한 import는 공백이 아니라 그 파일들의 한계다**([A180](../decisions/analyzers.md#분석기)). tsc와 type-aware ESLint는 나머지 파일의 결과를 그대로 낸다.
  - 대상: 파일 단위 TS2307(값 import)과 `./`·`../`로 시작하는 TS2882(부수효과 import)가 스냅샷 안을 가리키고 `node_modules`를 지나지 않는 경우다.
    - 저장소가 빌드 때 만드는 파일(`generated/…`), 빌드 산출물(`dist`), 빠뜨린 파일이 여기에 든다.
    - 자산 파일은 아래 자산 규칙이 먼저 가른다.
  - 공백으로 남는 것: 패키지 지정자, 스냅샷 밖으로 나가는 경로, 절대 경로, 자산으로 확인하지 못한 별칭(`paths`, `#imports`), 같은 실행의 없는 패키지(TS2591 등)와 설정 오류.
  - 판단하지 않는 파일: import한 파일과, 그 파일을 상대 경로로 가져오는 파일 모두다. 없는 모듈의 값은 `any`가 되고 `any`는 export를 따라 번진다. tsc 6.0.3에서 없는 모듈을 import한 파일과 그 파일의 export를 쓰는 파일(없는 모듈을 import하지 않는다) 둘 다 TS7006이 나고, type-aware ESLint는 둘 다 `no-unsafe-*`를 낸다.
  - 그 파일들의 결과는 보고서에 넣지 않는다. 원시 출력에 있다. 단위 상태는 `dependency_gap`이고 처리한 파일에서 뺀다. 작업은 `succeeded`이고 한계 `repository_imports_unresolved`가 있다.
  - 없는 모듈과 import한 파일은 envelope의 `coverage.units_not_analyzed`에 64개까지 있다. scope `import`, `unit`은 지정자, `path`는 import한 파일, `reason`은 `module_not_found`다.
  - 보고서는 없는 모듈마다 정적 분석 공백 한 줄(`repository_import_unresolved`)을 둔다. 줄은 작업 key, 지정자, 처음 import한 파일이고 더 있으면 ` · +N`이 붙는다.
  - 판단하지 않는 파일이 검사한 파일의 절반을 넘으면(정확히 절반은 성공) `failed`(`dependency_unavailable`)다. 프로그램의 대부분이 타입을 잃어 남은 결과를 성공으로 말할 수 없다. 이때 import한 파일의 TS2307은 공백 `dependency` 도구 오류로 남는다.
  - 저장소 안 import의 영향 범위를 계산할 때는 별칭이나 workspace 형제 패키지로 가져오는 소스까지 따라가지 못한다. 닫힘은 상대 경로 문자열을 글자 그대로 읽어 주석 안의 import도 센다. 판단하지 않는 파일의 `any`와 무관한 결과도 함께 빠진다.
  - 이 규칙은 규칙 선택과 도구 플래그를 바꾸지 않으므로 규칙 팩 버전과 관계없다.
- **저장소와 다른 컴파일러 판**([A163](../decisions/analyzers.md#분석기)). 검사한 tsc가 저장소가 고정한 TypeScript 판 줄을 벗어나면, 그 작업의 진단을 참고로 접는다. tsc 작업에만 적용한다.
  - **저장소의 판.** 모듈 디렉터리나 그 위의 가장 가까운 `package.json`이 `dependencies`·`devDependencies`에 `typescript`를 적으면 읽는다(`jsts.RepositoryTypeScript`). 자료로만 읽고 실행하지 않는다.
    - 그 디렉터리의 lockfile이 하나로 정하는 판이 먼저다. `package-lock.json`의 `node_modules/typescript`, 또는 `pnpm-lock.yaml`의 `typescript` importer가 모두 같은 판일 때다.
    - 그런 판이 없으면 지정자가 허용하는 판이다.
  - **지정자.** 하나의 판 줄만 읽는다. 정확한 판·`=`·`~`는 major.minor, `^`와 minor가 없거나 `x`인 판은 major다(`^0.x`는 major.minor).
  - **판을 정하지 않는 값.** `>=5`, `^5 || ^6`, `*`, `latest` 같은 범위·태그, `workspace:`·별칭 지정자, 읽을 수 없거나 지나치게 긴 값.
  - **기록.** 검사한 tsc가 그 판 줄을 벗어날 때만 작업은 한계 `compiler_version_differs`와 envelope 속성 `repository_typescript`를 남긴다.
  - **보고서.** 그 작업에 두 판을 적은 정적 분석 공백 한 줄(`tsc.m01 · TypeScript 5.8 · 6.0`, 저장소 판이 앞)을 두고, 그 줄이 있는 작업의 진단만 참고 `compiler_version_differs`(저장소와 다른 컴파일러 판)로 접는다. 접는 것과 그 줄은 같은 조건이다.
  - **풀 리퀘스트.** 분석한 스냅샷(head)의 고정을 읽는다. 풀 리퀘스트가 고정을 바꾸면 접히는 결과도 바뀌고 공백 줄이 그 판을 보인다. base 리비전의 고정은 읽지 않는다.
  - **한계.**
    - type-aware ESLint는 접지 않는다. 그 규칙들은 타입 정보를 쓰지만 진단이 컴파일러 판의 차이에서 온다고 말할 근거가 없다.
    - 저장소가 설치한 컴파일러를 실행하지는 않는다.
    - Rust 도구 모음(`rust-toolchain.toml`)에는 같은 규칙이 없다.
- **부수효과 import의 자산 파일은 공백이 아니다.** 스타일시트·이미지·글꼴 같은 자산을 바인딩 없이 import한 TS2882는 한계 `side_effect_asset_imports_unresolved` 하나로 남는다. 나머지 타입 진단은 보류하지 않는다([A141](../decisions/analyzers.md#분석기)).
  - TypeScript 6.0.3은 바인딩 없는 import(`import "./styles/main.css"`)를 해석하지 못하면 모두 TS2882로 보고한다.
  - 없는 패키지, 없는 파일, 컴파일러가 읽지 않는 종류의 있는 파일의 메시지가 같다. 그래서 진단만으로는 가를 수 없다.
  - 값 import `import css from "./x.css"`는 TS2307이고 이 규칙 밖이다.
  - 그래서 진단의 파일, 메시지의 지정자, 스냅샷 manifest로 정한다. 다음을 모두 만족하면 자산 import다.
    - 상대 경로(`./`·`../`)이거나 아래 규칙으로 파일 하나를 가리키는 별칭이다. 파일명 뒤의 `?`·`#`부터는 번들러가 처리한다.
    - 스냅샷 안의 파일을 가리킨다.
    - 확장자가 TypeScript 코드(`.ts` `.tsx` `.mts` `.cts` `.js` `.jsx` `.mjs` `.cjs`)가 아니다.
  - 자산은 번들러가 읽는 파일이고 import는 타입을 더하지 않는다. 그래서 프로그램의 타입은 완전하다.
  - 이 진단은 공백도 관찰도 아니다. 원시 출력에는 그대로 있다.
  - 해당 검사에서 선택한 `tsconfig`에 직접 지정한 `compilerOptions.paths`를 확인한다([A336](../decisions/analyzers.md#분석기)). 예를 들어 `"@/*": ["./src/*"]`는 `import "@/style.css"`를 설정 폴더의 `src/style.css`에 연결한다. `baseUrl`이 있으면 그 경로를 기준으로 한다.
    - 정확한 이름을 먼저 찾고, 없으면 `/*`로 끝나는 폴더 중 가장 긴 접두사를 선택한다. 규칙 하나에 대상이 여러 개라면 더 넓은 규칙으로 대신 연결하지 않는다.
    - 설정을 상속하거나 다른 설정을 참조할 때, 경로 패턴이 복잡할 때는 별칭을 따라가지 않는다. tsc가 참조된 프로젝트를 따로 실행하면 각 실행의 설정을 구분한다.
  - 패키지, 폴더, 코드 파일, 스냅샷 밖의 경로와 절대 경로는 공백으로 남는다. 자산을 확인할 수 없는 별칭과 `*`만으로 연결한 파일, `node_modules` 아래로 연결한 별칭도 마찬가지다.
  - 스냅샷에 없는 파일의 상대 경로는 위의 저장소 안 import 규칙이 맡는다([A180](../decisions/analyzers.md#분석기)). 파일 하나가 없고 대부분의 파일이 영향을 받지 않으면 그 파일들만 판단하지 않는다.
  - 같은 규칙을 tsc와 type-aware ESLint가 쓴다.
  - 이 규칙은 규칙 선택과 도구 플래그를 바꾸지 않으므로 규칙 팩 버전과 관계없다.
- 공백이 있는 실행에서는 공백과 무관해 보이는 진단(TS2322 등)도 의존성 누락의 결과일 수 있다. 그래서 공백이 하나라도 있는 tsc 실행은 `failed`(`dependency_unavailable`, 받기를 끈 job의 없는 패키지는 `unsupported`/`dependency_download_disabled`)이고, 공백은 `dependency` tool error, 나머지 진단은 모두 `withheld` tool error로 남기며 관찰로 내지 않는다.
- type-aware 작업은 관리 규칙 `codeye/program-diagnostics`로 프로그램의 설정·전역 진단과 파일별 공백 코드를 보고받는다.
  - 보고 내용과 위치는 ESLint가 파일을 검사한 순서와 무관하다.
    - ESLint 10은 파일을 비동기로 읽고 읽기가 끝난 순서로 검사한다.
    - TypeScript 검사기는 일부 오류(예: `react/jsx-runtime`이 없다는 TS2875)를 처음 검사한 파일에 한 번만 붙인다.
  - 그래서 규칙은 program을 처음 만났을 때, 다른 규칙이 검사기에 묻기 전에, 검사할 파일을 경로 순서로 모두 검사해 파일별 공백 진단을 기록한다.
    - 그 뒤에 program의 진단을 모은다.
    - 이후 파일마다 그 기록을 보고한다.
  - program 진단은 검사할 파일 중 경로 순서로 처음이면서 program에 있고 구문 오류가 없는 파일에 붙는다.
  - 공백이나 설정 오류가 있으면 모든 진단을 보류한다(`diagnostics_withheld_incomplete_types`).
  - tsconfig가 로드되지 않으면("Unable to parse the specified 'tsconfig' file") 구문 오류가 아니라 `tsconfig_invalid`로 세고 진단을 보류한다.
- tsconfig 프로그램 밖 TS 파일은 type-aware 작업에서 `outside_tsconfig_program`(건너뜀)이다. `vite.config.ts`처럼 프로그램 밖 설정 파일에 ESLint가 내는 "not found in any of the provided project(s)"는 이 경우이며 한계 `files_outside_tsconfig_program`만 남기고 작업을 실패시키지 않는다.
- 구문 오류는 tsc가 타입 검사 전에 멈추므로 `syntax_errors`로 실패하고 구문 진단만 tool error로 남긴다.
- 의존성 받기가 꺼져 있으면 외부 패키지를 import하는 TS 모듈의 tsc·type-aware 결과는 대부분 공백(미지원)이고 기준선만 결과를 낸다.
- 받은 뒤에도 빌드 산출물을 가리키는 상대 경로 import(자기 패키지의 `..`·`dist`, 생성 파일)는 그 파일들의 한계로 남는다([A180](../decisions/analyzers.md#분석기)). 선언하지 않은 `@types`는 공백으로 남는다. 빌드는 하지 않는다.

### JS/TS 규칙 문맥과 억제

| 분석기 | 규칙 팩 | repository_config | config_files | source_suppressions |
|---|---|---|---|---|
| eslint | `codeye-js-eslint` v3 | `overridden` | `[]` | `disabled` |
| eslint-typed | `codeye-ts-eslint-typed` v1 | `honored`(tsconfig) | 체인(열거 가능할 때) | `disabled` |
| eslint-typed 관리 JS | `codeye-js-eslint-rejection-types` v1 | `overridden` | `[]` | `disabled` |
| tsc | `codeye-ts-tsc` v1 | `honored` | 체인과 참조 체인 | `honored` |

`selection`에는 plugin 버전(예: `@eslint/js@10.0.1 recommended`), 추가 규칙과 해당 범위, 끈 플래그를 적는다. plugin을 올리면 규칙 문맥이 바뀐다. [ESLint 관찰 예시](../../examples/observations-eslint.json)는 규칙 팩 v1 문맥의 예시다.

- **밑줄로 시작하는 이름.** 저장소에 ESLint 설정이 없으면 밑줄로 시작하는 쓰지 않는 이름을 보고하지 않는다([A162](../decisions/analyzers.md#분석기)).
  - 조건: 모듈 디렉터리나 그 위에 저장소의 ESLint 설정(`eslint.config.*`, `.eslintrc*`, `package.json`의 `eslintConfig`)이 없다.
  - 그때 기준선은 `no-unused-vars`(JS 파일)와 `@typescript-eslint/no-unused-vars`(TS 파일)에 `varsIgnorePattern`·`argsIgnorePattern`·`caughtErrorsIgnorePattern` `^_`를 준다.
  - 밑줄로 시작하는 변수·인자·잡은 오류는 일부러 쓰지 않는 이름이다. TypeScript의 쓰지 않는 인자 검사도 같은 관례를 따른다.
  - 설정 여부는 manifest의 파일 이름과 `package.json`의 키로만 본다. 실행하지 않고, 보고서만 읽는 [저장소 설정 기록](../ANALYZERS.md#저장소-설정-기록)은 쓰지 않는다.
  - 저장소 설정이 있으면 권장 선택 그대로 둔다. 그 설정이 무엇을 골랐는지 실행하지 않고는 알 수 없기 때문이다.
  - 이 선택을 쓴 작업은 `selection`에 그 사실을 적는다.
  - 이 선택은 규칙 팩 v3에 들어 있다. 메시지에 "Allowed unused … must match /^_/u." 꼬리가 붙으므로 v3 전 실행과 비교하면 같은 진단의 문장이 다르다.
- 기준선은 `.js`·`.jsx`·`.mjs`·`.cjs` 파일에 `prefer-promise-reject-errors`를 켠다.
  - 대상은 전역 `Promise.reject(value)`와, 전역 `new Promise`의 실행자에 전달된 거부 콜백을 직접 호출하는 코드다.
  - 문자열·객체 리터럴처럼 구문상 `Error` 객체가 될 수 없는 인자를 경고한다. 오류의 메시지와 스택이 필요한 곳에서 실패 원인을 추적하는 데 영향을 준다.
  - 인자가 없는 호출은 `allowEmptyReject=true`로 허용한다.
  - 변수·함수 반환값·멤버 접근의 타입은 추론하지 않는다. 예를 들어 HTTP 응답 본문에서 받은 문자열을 변수로 전달하면 이 규칙에서 경고가 없을 수 있다.
- 관리 JS 작업은 타입 정보로 확인한 거부 사유의 모든 타입이 원시값일 때만 `@typescript-eslint/prefer-promise-reject-errors` 경고를 남긴다.
  - HTTP 응답 본문에서 받은 문자열이 해당한다.
  - `Error`·객체·`any`·`unknown` 가능성이 있거나 인자가 없으면 보강 경고를 내지 않는다.
  - 두 작업이 성공했고 구문 진단과 보강 진단이 같은 경로·줄·바이트 열에서 확인되면 기준선 관찰을 인용하는 발견 한 건을 표시한다. 두 관찰과 원시 출력은 각각 보존한다.
  - 기준선 결과가 없거나 실패하면 검증된 보강 진단으로 발견을 만든다.

- ESLint 억제 계열: `eslint-disable`·`-line`·`-next-line`·블록, `/* eslint rule: off */`(기록 없이 진단을 지움), `/* eslint rule: error */`(선택 밖 규칙을 켬), `/* eslint-env */`, cwd의 `eslint-suppressions.json`. `--no-inline-config`와 빈 관리 suppressions 파일이면 모두 꺼져 억제가 0건이므로 `disabled`다. 그 실행에서 억제 메시지가 하나라도 나오면 `source_suppressions_not_disabled`로 실패한다. 없는 `--suppressions-location` 파일은 exit 2다.
- tsc의 `@ts-ignore`·`@ts-expect-error`·`@ts-nocheck`는 숨긴 진단을 보고하지 않으므로 `honored`다. 기준선 TS 규칙의 `@typescript-eslint/ban-ts-comment`가 이 주석을 볼 수 있다.

### JS/TS 엔진 중복

- typescript-eslint recommended의 eslint-recommended는 tsc가 검사하는 core 규칙 22개를 TS 파일에서 끈다.
  - 끄는 규칙: constructor-super, getter-return, no-array-constructor, no-class-assign, no-const-assign, no-dupe-args, no-dupe-class-members, no-dupe-keys, no-func-assign, no-import-assign, no-new-native-nonconstructor, no-new-symbol, no-obj-calls, no-redeclare, no-setter-return, no-this-before-super, no-undef, no-unreachable, no-unsafe-negation, no-unused-expressions, no-unused-vars, no-with.
- tsc의 `noUnusedLocals`·`noUnusedParameters`·`noFallthroughCasesInSwitch`는 저장소 설정과 무관하게 끈다. 기준선의 `@typescript-eslint/no-unused-vars`·`no-fallthrough`가 같은 구성을 보고한다.
- type-aware 규칙(`recommendedTypeCheckedOnly`)은 eslint-recommended를 빼서 기준선과 겹치지 않는다. async·경계 검사(no-floating-promises, no-misused-promises, require-await, no-unsafe-*)는 이 규칙이 맡는다.
- TypeScript의 Promise 거부 사유는 기존 `@typescript-eslint/prefer-promise-reject-errors`로 tsconfig 프로그램 안에서 검사한다. 기준선에는 이 검사가 없으므로 타입 검사 작업을 계획할 수 없거나 타입 공백으로 작업이 실패하면 TS 파일에서 해당 진단을 얻을 수 없다.
- JS 기준선은 core 규칙을 유지한다. no-undef는 이 관리 설정이 전역을 선언하지 않으므로 JS에서도 끈다.

### JS/TS 종료 코드와 결과

| 도구 | 종료 코드 | 판정 |
|---|---|---|
| eslint | 0 오류 없음(경고 가능), 1 오류 메시지(치명 구문 오류 포함), 2 crash·설정 오류·대상 없음 | exit 0인데 오류가 있거나 exit 1인데 오류가 없으면 `exit_status_mismatch`. 경고만 있는 성공은 `success_with_findings`이며 원문 등급은 `warning`이다. 2와 "Oops! Something went wrong!"는 `eslint_failed`. 해석하지 못한 파일(치명 메시지)은 `parse-error` 관찰 하나와 `parse_error` 단위, 제약 `unparsable_files_not_analyzed`이고 나머지 파일로 성공한다. 해석한 파일이 없으면 `parse_errors` |
| tsc | 0 진단 없음, 2 진단 있음(`--noEmit`), 1 명령행 오류·설정 로드 실패 | 레코드 유무와 0/2가 어긋나면 `exit_status_mismatch`. 그 밖은 `tsc_failed` |

- 파일 상태: eslint는 `linted_clean`·`linted_with_findings`·`parse_error`·`outside_tsconfig_program`·`not_linted`·`unknown`, tsc는 `checked`·`not_verified`·`dependency_gap`·`outside_tsconfig_program`이다. tsc의 `files_in_scope`는 모듈의 JS/TS 파일 수이고 프로그램 루트가 아닌 파일은 건너뜀으로 센다.
- 설정 오류(`tsconfig_invalid`), 패키지 extends 미해석(TS6053 → `tsconfig_extends_unresolved`), 입력 없음(TS18003 → `unsupported`/`no_input_files`)은 성공이 아니다.

### JS/TS 모듈 의존 규칙

[dependency-cruiser](https://github.com/sverweij/dependency-cruiser/blob/main/doc/cli.md)는 모듈 의존과 순환을 확인한다.

- 루트에 `.dependency-cruiser.json`이 있으면 선언된 JSON 규칙을 읽는다. 파일이 없으면 관리되는 순환 규칙을 사용한다.
- JavaScript·TypeScript 형식의 실행 가능한 설정과 webpack·resolver 등 프로젝트 모듈을 불러오는 옵션은 지원하지 않는다.
- 독립된 Node 도구 설치에 TypeScript가 있으면 TS 모듈도 읽을 수 있다.

- Node 권한 모드가 사본 디렉터리와 운영자 도구 설치만 읽게 한다.
- 별도 프로젝트 구성이나 설치된 프로젝트 의존성을 사용하지 않고, 일반적인 소스 상대 import를 해석한다.
- 해석하지 못한 의존성과 도구가 다루지 않은 파일은 별도로 센다.
- 좁힌 범위에서는 JS/TS 소스가 모두 범위 안에 있는 모듈만 분석한다([A220](../decisions/analyzers.md#분석기)). 모듈은 가장 가까운 상위 `package.json`의 디렉터리이고, 없으면 저장소 루트다.
  - 일부만 범위에 든 모듈의 파일은 넣지 않고 `dependency_sources_omitted`를 남긴다. 그런 모듈뿐이면 도구를 실행하지 않고 `dependency_graph_scope_requires_full`로 끝낸다.
- 규칙 결과는 도구의 JSON으로 읽는다. 선택 소스에서 유일한 import 위치를 확인하면 근거로 연결한다.

- **따르지 않은 대상.** 출력 `modules`에는 분석한 소스 말고도 따라가지 않은 import 대상(Node core 모듈, 해석하지 못한 이름, `doNotFollow`에 걸린 `node_modules` 패키지)이 항목으로 들어 있다. 이 항목은 소스가 아니므로 분석 소스로 세지 않고 `target.properties.dependency_targets_not_followed`로 센다. 이런 대상을 금지한 규칙(`dependencyTypes: ["core"]`, `couldNotResolve` 등)의 위반은 해당 import 줄의 관찰로 남긴다.
- **반복 항목.** dependency-cruiser는 따라가지 않기로 한 import 대상(`followable: false`. 예: TypeScript 파일이 import한 `.mjs`)을 대상 전용 항목으로 한 번 더 적는다(18.8.0). 그 파일을 직접 분석한 항목이 따로 있으면 대상 전용 항목은 같은 파일의 반복이므로 건너뛴다.
- 같은 소스가 분석한 항목으로 두 번 나오거나 형식이 맞지 않는 항목은 `output_unparsed`다.
- 분석한 소스가 하나도 없으면 `unsupported`(`dependency_cruiser_no_parsed_sources`)다.
- 어느 import에도 연결하지 못한 위반은 `target.properties.dependency_violation_unmapped`로 세고 제약 `dependency_violations_not_represented`를 남긴다(조용히 버리지 않는다).

- **관리 순환 규칙**([A160](../decisions/analyzers.md#분석기)).
  - 저장소 규칙이 없을 때의 규칙 `no-circular-dependencies`는 `viaOnly: {dependencyTypesNot: ["dynamic-import"]}`로 정적 import로 닫히는 순환만 보고한다. 선택에는 `no-circular-dependencies:static-imports`로 적는다.
  - 지연 `import()`로만 닫히는 순환(코드 분할 경계)은 보고하지 않는다.
  - 18.8.0에서는 지연 import가 같이 있어도 정적 순환은 그 순환의 다른 간선으로 보고된다.
- **순환 하나에 관찰 하나.** dependency-cruiser는 같은 순환을 간선마다 다시 보고한다.
  - `cycle`이 있는 위반은 규칙과, 가장 작은 경로에서 시작하도록 돌린 경로로 묶어 하나만 관찰로 남긴다. 합친 수는 `dependency_cycle_repeats_merged`로 센다.
  - 관찰은 그 모듈이 다음 모듈을 import한 줄에 놓는다.
  - 문구는 `Dependency rule violated: <규칙> (cycle: a.js -> b.js -> a.js)`다. 모듈이 32개를 넘으면 앞 32개와 모듈 수를 적는다.
  - 저장소가 선언한 순환 규칙에도 같다.

[분석기 계약](../../examples/analyzer-dependency-cruiser.yaml) · [관찰 예시](../../examples/observations-dependency-cruiser.json)
