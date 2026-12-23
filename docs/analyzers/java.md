# Java 분석기

소스를 보는 PMD와 바이트코드를 보는 SpotBugs를 실행하는 법, 컴파일에 쓸 클래스패스를 정하는 법이다. 모든 분석기가 함께 따르는 규칙과 도구 설정은 [정적 분석기](../ANALYZERS.md)에 있다.

## Java 팩

- [PMD](https://docs.pmd-code.org/pmd-doc-7.29.0/pmd_userdocs_cli_reference.html)는 기준 소스 검사고 [SpotBugs](https://spotbugs.readthedocs.io/en/stable/running.html)는 바이트코드를 읽는 추가 검사다.
- 웹 서비스는 설치 설정의 `agent.tools.java`·`pmd`·`spotbugs`로 도구를 받는다.
- 절대 경로를 사용하고 설치한 JDK의 `java --version`으로 버전을 확인한다.
- 시험한 JDK는 Linux의 OpenJDK 17.0.21.1과 21.0.13.1이다.
- [PMD 배포](https://github.com/pmd/pmd/releases/tag/pmd_releases/7.29.0) · [SpotBugs 배포](https://github.com/spotbugs/spotbugs/releases/tag/4.10.5)

- 모듈 읽기:
  - Maven의 `pom.xml`과 정적으로 나열한 reactor 모듈, Gradle의 `build.gradle(.kts)`, `settings.gradle(.kts)`와 문자 그대로 적은 `include`를 읽는다.
  - 선택 범위의 Java 파일은 가장 가까운 모듈에 배정한다.
  - 환경 분석은 프로젝트의 빌드 종류와 빌드 루트, 읽은 컴파일러 release·source 및 Gradle toolchain 선언을 기록한다. 확인한 선언과 노드 관측 버전을 구분한다.
  - Gradle 실행으로 결정되는 모듈, POM profile과 외부 상속·변수는 평가하지 않는다.
- PMD는 선택한 파일의 읽기 목록과 CODEYE 지정 Best Practices·Error Prone·Multithreading 규칙을 사용한다.
  - 소스의 억제 표기는 적용한다. 캐시와 대상 프로젝트의 규칙·classpath를 사용하지 않는다.
  - 확인한 release가 있으면 Java 구문 버전으로 지정한다.
  - **구문 오류.** PMD는 파일마다 따로 해석한다.
    - 선택한 파일을 가리키는 구문 오류(`processingErrors`의 `ParseException`·`LexException`)는 그 파일만 처리 파일에서 뺀다.
    - 단위 `java_unparsable_files`, 제약 `unparsable_files_not_analyzed`, 대상 속성 `unparsable_files`로 남긴 채 나머지 파일의 결과로 성공한다.
    - 운영 소스의 release로 읽은 시험 소스가 더 새 문법을 쓰는 모듈이 이 경우다.
  - **실패.** 규칙 실행 오류, 구성 오류, 선택하지 않은 파일의 오류가 남거나 해석한 파일이 하나도 없으면 `pmd_processing_errors`로 실패한다.
  - **종료 코드.** 처리 오류가 없으면 0, 있으면 5여야 한다(7.29.0). 보고서와 어긋나면 `exit_status_mismatch`, 그 밖의 코드는 `pmd_failed`다.
- SpotBugs는 같은 JDK의 `javac`로 attempt 작업 사본의 검증된 소스를 컴파일한다.
  - 표준 `src/main/java`가 있으면 같은 모듈의 운영 소스를 컴파일 문맥으로 쓰고 결과의 근거는 사용자가 선택한 운영 소스에만 연결한다.
  - 프로젝트 빌드·플러그인·annotation processor와 저장소의 기존 class/JAR는 사용하지 않는다.
  - 클래스 산출물은 해당 작업의 임시 디렉터리에만 쓴다.
  - 모듈 기술자(`module-info.java`)는 javac에 넘기지 않고 클래스를 이름 없는 모듈로 컴파일한다.
    - 기술자를 넘기면 javac가 이름 있는 모듈로 컴파일해 모든 소스가 모듈 소스 경로에 있어야 하고 classpath의 JAR를 읽지 못한다. 모든 파일이 `file should be on source path, or on patch path for module`로 실패한다.
    - 뺀 수는 `java_module_descriptors_not_compiled`, 한계는 `java_module_descriptor_not_compiled`다.
  - SpotBugs는 같은 클래스의 바이트코드를 읽으며 모듈 경계(`exports`·`requires`)는 검사하지 않는다.
  - 기술자만 있는 모듈은 컴파일할 것이 없어 `unsupported`/`java_production_sources_unselected`다.
  - Maven 모듈의 POM이 `build/plugins`에 `templating-maven-plugin`을 적었으면 `src/main/java-templates` 아래 소스를 운영 소스와 함께 컴파일한다.
    - build는 이 디렉터리의 사본에서 `${...}`를 치환해 컴파일한다(예: gson의 `GsonBuildConfig.java`). 사본이 없으면 그 클래스를 쓰는 운영 소스가 컴파일되지 않는다.
    - CODEYE는 플러그인을 실행하지 않고 스냅샷의 파일을 치환 없이 컴파일한다. 문자열 안의 `${...}`는 그대로 문자열이고, 코드 자리의 `${...}`는 컴파일 오류(`java_compilation_failed`)로 드러난다.
    - 컴파일 문맥으로만 쓴다. 분석 대상이 아니며 이 파일에 대한 SpotBugs 보고는 `java_findings_outside_scope`로 센다. 수는 `java_template_context_files`(`java_compiler_context_files`에도 포함), 한계는 `java_template_sources_unfiltered`다.
    - 플러그인을 부모 POM이나 `pluginManagement`에만 적은 모듈, 디렉터리를 설정으로 바꾼 모듈, Gradle 모듈에는 적용하지 않는다. 디렉터리 안의 `module-info.java`는 뺀다.
    - [A153](../decisions/analyzers.md#분석기)
  - 모듈의 `deps.java` 기록이 쓸 수 있으면([Java 의존성 받기](dependencies.md#java-의존성-받기)) 그 classpath로 컴파일하고 같은 JAR를 SpotBugs의 보조 classpath로 준다.
    - JAR마다 캐시에서 한 번 읽어 기록의 SHA-256·크기와 비교한다. 매니페스트 `Class-Path`가 단순 파일 이름이 아닌 항목을 가리키면 쓰지 않는다.
    - 확인한 사본만 작업 디렉터리에 `auxiliary-NNN.jar`로 둔다. 합계는 512 MiB까지다.
    - 쓰지 못한 JAR와 풀지 못한 좌표는 `java_classpath_unresolved`로 세고, 받은 수는 `java_classpath_resolved`, 전체는 `java_classpath_dependencies`다. 한계 `java_classpath_resolved_from_poms`가 항상 남는다.
    - classpath가 가리키는 스냅샷의 다른 모듈은 운영 소스와 위의 템플릿 소스를 같은 JAR로 먼저 컴파일한다(`spotbugs.javac-siblings`). 그 클래스 디렉터리를 classpath 맨 앞에 둔다.
    - 수는 `java_sibling_modules`·`java_sibling_context_files`, 한계는 `java_sibling_modules_compiled_from_source`다.
    - 실패하면 `java_sibling_compilation_failed`, 운영 소스가 없는 모듈이면 `java_sibling_sources_unavailable`이다. 둘 다 failed다.
    - 관찰은 이 모듈의 선택한 소스에만 연결한다.
  - [A70](../decisions/analyzers.md#분석기), [A151](../decisions/analyzers.md#분석기)
- SpotBugs 결과:
  - XML 분석 오류·누락 클래스와 실패 코드는 별도 상태다.
  - 도구가 보고한 클래스와 스냅샷의 선택 소스가 유일하게 대응하는 위치만 근거가 된다.
  - 경로 범위 밖의 같은 모듈 운영 소스(컴파일 문맥)에 대한 보고는 관찰이 되지 않고 `java_findings_outside_scope`와 `observations_outside_scope_omitted`로 센다.
  - 선택한 소스의 보고인데 BugInstance 아래 줄 범위가 없는 것(클래스·메서드 수준 보고)은 `java_findings_location_unmapped`다.
  - 두 수는 보고서의 도구 행에만 남는다.
- 도구 진단은 스냅샷과 원시 stdout의 바이트 구간에 연결한다. 두 도구 모두 위치를 확인한 파일 수와 더 읽지 못한 범위를 보고한다.
- 모듈마다 선택한 스냅샷 파일 최대 4,096개를 처리한다. 파일당 2 MiB, 합계 64 MiB를 넘거나 UTF-8로 읽을 수 없는 소스는 제외 건수로 남긴다. 컴파일과 각 분석 명령은 각각 최대 2분이다.

### Java 로컬 클래스패스

- 의존성 받기가 켜진 Maven 모듈은 `deps.java`가 받은 classpath를 쓴다([Java 의존성 받기](dependencies.md#java-의존성-받기)). 이 절의 카탈로그는 그 기록이 없을 때(받기를 껐거나 건너뛰었거나 Gradle 모듈)의 경로다.
- 운영자가 준비한 소스 외부의 JSON 파일을 `agent.java_classpath_catalog` 또는 별도 노드의 `--java-classpath-catalog`로 지정한다.
- `artifacts`의 각 항목에 정확한 `groupId:artifactId:version`과 소문자 SHA-256을 넣는다.
- 절대 `path`로 저장된 JAR를 지정하거나, `maven_repository` 아래 표준 Maven 경로와 일치하는 JAR를 쓴다.
- 예시의 Commons Lang 3.17.0은 `org/apache/commons/commons-lang3/3.17.0/commons-lang3-3.17.0.jar`에 둔다.
- 카탈로그가 없으면 JDK의 타입만 사용한다.
- [클래스패스 예시](../../examples/java-classpath.json) · [Maven 아티팩트 좌표](https://maven.apache.org/repositories/artifacts.html)

- 선언 읽기:
  - Maven은 모듈 POM의 직접 `compile`·`provided` JAR 의존성을 읽는다. 같은 POM의 단일 속성 참조와 직접 버전 관리 항목을 인식한다.
  - Gradle은 최상위 `dependencies` 블록에서 `implementation`·`api`·`compileOnly`·`compileOnlyApi`의 한 줄 리터럴만 읽는다.
  - 부모 POM·BOM·전이 의존성·동적 버전·버전 카탈로그와 다른 모듈의 빌드 결과는 해석하지 않는다. [Gradle 의존성 선언](https://docs.gradle.org/current/userguide/declaring_dependencies_basics.html)
- JAR 확인:
  - 정확한 좌표와 체크섬을 확인한 일반 JAR만 사용한다. ZIP과 클래스 항목의 형식을 확인한다.
  - Maven 좌표 정보가 든 JAR는 선언과 일치하는 항목이 있어야 한다.
  - 외부 경로를 가리키는 매니페스트 클래스패스와 중복 타입이 있는 조합은 거부한다.
  - 확인한 사본만 작업별 임시 디렉터리에서 컴파일 클래스패스와 SpotBugs 보조 클래스패스로 넘긴다.
  - 의존성을 다운로드하거나 Maven·Gradle을 실행하지 않는다. [SpotBugs 명령행 옵션](https://spotbugs.readthedocs.io/en/stable/running.html)
- 보고서 기록:
  - 서로 다른 직접 선언 수, 카탈로그 지정 JAR·로컬 미러별로 검증된 JAR 수, 확인하지 못한 직접 의존성 수, 적용한 클래스패스의 다이제스트를 기록한다.
  - 확인하지 못한 전이 범위는 한계로 남는다.
  - 선택한 소스에 필요한 타입이 없으면 컴파일 실패 또는 SpotBugs의 누락 클래스 상태를 표시한다.

[PMD 분석기 계약](../../examples/analyzer-pmd.yaml) · [SpotBugs 분석기 계약](../../examples/analyzer-spotbugs.yaml) · [PMD 진단 예시](../../examples/observations-pmd.json) · [SpotBugs 진단 예시](../../examples/observations-spotbugs.json)
