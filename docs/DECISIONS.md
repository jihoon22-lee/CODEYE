# 결정 기록

확정된 제품 결정(D), 설계 기본안과 구현 결정(A), 결정을 바꾸는 절차를 모은다. ID는 바꾸지 않는다. 각 결정은 영향 받는 요구 ID([요구사항](REQUIREMENTS.md))와 수용 시험 ID([시험](TESTING.md))를 적는다.

날짜: A11~A13의 날짜는 원래 결정 기록의 날짜다. A14 이후의 날짜는 결정을 처음 기록한 커밋의 날짜(기록일)다.

**이 문서**: [제품 결정](#제품-결정) · [설계 기본안](#설계-기본안) · [번호 찾아보기](#번호-찾아보기) · [지운 기능의 결정](#지운-기능의-결정) · [변경 절차](#변경-절차)

구현 결정(A)의 본문은 주제별 문서에 있다. 번호를 알면 [번호 찾아보기](#번호-찾아보기)를 쓴다.

| 문서 | 다루는 것 |
|---|---|
| [분석 단계](decisions/stages.md) | [분석 단계](decisions/stages.md#분석-단계) · [진행 단계 기록](decisions/stages.md#진행-단계-기록) |
| [분석기](decisions/analyzers.md) | [정적 분석 도구의 실행과 결과](decisions/analyzers.md#분석기) |
| [모델](decisions/models.md) | [모델 연결과 호출](decisions/models.md#모델-연결과-호출) · [품질 평가](decisions/models.md#품질-평가) |
| [보고서](decisions/reports.md) | [보고서의 내용과 화면, 비교와 추세](decisions/reports.md#보고서) |
| [실행](decisions/execution.md) | [소스와 실행](decisions/execution.md#소스와-실행) · [노드 프로토콜](decisions/execution.md#노드-프로토콜) |
| [운영](decisions/operations.md) | [한 머신의 서비스 운영](decisions/operations.md#한-머신의-서비스-운영) · [여러 노드와 운영 수용](decisions/operations.md#여러-노드와-운영-수용) · [폐쇄망 배포](decisions/operations.md#폐쇄망-배포) |
| [계정과 권한](decisions/accounts.md) | [계정, 구성원, 토큰과 연동](decisions/accounts.md#계정과-권한) |
| [기반](decisions/foundation.md) | [기반·진단·개발 저장소](decisions/foundation.md#기반진단개발-저장소) · [저장과 API](decisions/foundation.md#저장과-api) |

## 제품 결정

| ID | 결정 | 이유/결과 |
|---|---|---|
| D01 | 이름 CODEYE | 사용자 선택. 이름 탐색을 다시 열지 않음 |
| D02 | 독립 분석·검토·보고서 | 기존 CI 연결/수집은 범위 밖 |
| D03 | Native 기본, Container 선택 | 개인 PC·폐쇄망에서 컨테이너 없이 사용 |
| D04 | 소스·문서 자동 파악 | 설명·첨부를 강제하지 않아 레거시도 사용 |
| D05 | 초기 CVE 제외 | 패키지 선언은 환경 파악에만 사용 |
| D06 | 단일 머신→여러 노드 | 초기부터 API agent·lease·capacity 계약 |
| D07 | 최소/최대 자동 증감 | 단순 병렬 개수 설정만으로 대체하지 않음 |
| D08 | Git 브랜치 최신/로컬 복사 | 분석 입력 고정, 재시도와 새로 분석 구분 |
| D09 | 플랫폼 SSH 없음 | 운영자가 서비스를 띄우고 API로 연결 |
| D10 | 허용된 OpenCode 우선 | 허용되지 않은 직접 API나 외부 모델로 우회 금지 |
| D11 | 별도 벤치마킹 문서 없음 | 조사 결과는 CODEYE 요구·설계·계약에 통합 |
| D12 | 모델 작업마다 별도 지침과 입출력 계약을 둔다 | 환경·문서의 사실 수집, 코드 후보 조사, 도구 관찰 해석과 반증을 각각 평가할 수 있게 한다. 지금은 단계마다 지침과 결과 양식이 있다(D14). [분석 단계 실행](EXECUTION.md#분석-단계-실행) |
| D13 | 프로젝트마다 실행 단계를 시각적으로 표시한다 | 목록에서 현재 작업을 구분하고 상세에서 미실행·실패·재시도를 설명한다. [보고서와 화면](REPORT.md) |
| D14 | 분석 지침이 제품의 중심이다. 모든 분석이 같은 열세 단계를 거치고 같은 결과 양식을 채운다 | 모델과 세션마다 분석 방식이 달라지는 것을 없앤다. 플랫폼은 지침을 실행하고 보여 주는 수단이다. 단계 수는 늘리지 않고 새 검사는 맞는 단계 안에 넣는다. [분석 단계](REQUIREMENTS.md#분석-단계) |
| D15 | 모델이 원본과 떨어진 작업 사본에서 직접 실행한다. 웹·앱 실행과 QA, 부하 테스트까지가 최종 목표다 | 읽기만 해서는 구현 수준과 실제 동작을 알 수 없다. 아직 하지 못하는 단계도 결과에서 빼지 않고 못 함과 이유로 남긴다. [분석 단계](REQUIREMENTS.md#분석-단계) |

## 설계 기본안

| ID | 선택 | 대안과 조정 조건 |
|---|---|---|
| A01 | Go control/agent/worker | OS 프로세스 제어와 API 계약 공유. 환경 검증에서 큰 제약이 나오면 재검토 |
| A02 | React·TS 정적 UI | 복잡한 보고서·상태 탐색 요구. Node 서버는 운영 필수 아님 |
| A03 | PostgreSQL 단일 backend | 개인 설치 비용을 감수하고 분산 상태의 일관성 확보. 이중 DB 구현은 초기 제외 |
| A04 | 한 attempt는 한 node | 복구·workspace 일관성 단순화. 여러 run 분산만 우선 |
| A05 | local artifact store+API | NFS가 없어도 노드 확장. 대형 운영에서 object store 추가 |
| A06 | 벡터 DB 비필수 | 심볼·경로·문서 검색으로 시작, 실제 컨텍스트 품질 부족을 측정한 뒤 확장 |
| A07 | 검토 역할 분리 | 후보와 반증을 분리하되 다중 모델 필수화 안 함 |
| A08 | 단일 점수 미제공 | 발견·근거·분석 공백을 지표로 제공 |
| A09 | 기본 report JSON/MD/HTML | 고정된 JSON 본문을 PostgreSQL에 저장하고 동일 revision에서 Markdown·HTML을 렌더링한다. 코드 제외가 기본이며 열람 권한을 요청마다 확인한다. [보고서와 화면](REPORT.md) |
| A10 | OS능력 기반 자원 enforcement | hard limit와 admission을 구분, 컨테이너 요구로 우회하지 않음 |

이 기본안은 구현 시 합리적 근거와 계약/테스트 수정으로 변경할 수 있다. 사용자가 확정한 제품 요구를 기술 편의 때문에 바꾸지 않는다.

## 번호 찾아보기

번호를 누르면 본문이 있는 주제로 간다. D01~D15는 [제품 결정](#제품-결정), A01~A10은 [설계 기본안](#설계-기본안)에 있다.

| 번호 | 정한 것 |
|---|---|
| [A11](decisions/foundation.md#기반진단개발-저장소) | 첫 실행 기반의 경계 |
| [A12](decisions/foundation.md#기반진단개발-저장소) | 모델 사용량과 선택 |
| [A13](decisions/foundation.md#기반진단개발-저장소) | 개발 저장소의 CI 범위 |
| [A14](decisions/foundation.md#저장과-api) | 저장 불변조건 |
| [A15](decisions/foundation.md#저장과-api) | 개인 모드 인증 |
| [A16](decisions/execution.md#소스와-실행) | 소스 보존 경계 |
| [A17](decisions/execution.md#소스와-실행) | 종료 관측과 실행 경계 |
| [A18](decisions/execution.md#노드-프로토콜) | 노드 프로토콜 계약과 migration 0003 |
| [A19](decisions/analyzers.md#분석기) | 실제 분석기 판정 시점 |
| [A20](decisions/stages.md#진행-단계-기록) | 단계 기록 |
| [A22](decisions/analyzers.md#분석기) | 분석기 팩 계약 |
| [A23](decisions/analyzers.md#분석기) | 저장소 코드 실행 허가 |
| [A24](decisions/analyzers.md#분석기) | C/C++ 팩 |
| [A25](decisions/analyzers.md#분석기) | Python 팩 |
| [A26](decisions/analyzers.md#분석기) | JS/TS 팩 |
| [A27](decisions/analyzers.md#분석기) | Rust 팩 |
| [A28](decisions/analyzers.md#분석기) | 구조·중복·비밀값 팩 |
| [A32](decisions/operations.md#한-머신의-서비스-운영) | 개인 패키징과 운영 |
| [A34](decisions/reports.md#보고서) | 분석 종류별 절 |
| [A35](decisions/accounts.md#계정과-권한) | viewer의 코드 포함 내보내기 |
| [A36](decisions/accounts.md#계정과-권한) | 로그인 계정, 재설정, 관리자 권한, TLS 수신 |
| [A38](decisions/operations.md#한-머신의-서비스-운영) | `codeye up`과 관리형 PostgreSQL 기본 |
| [A39](decisions/models.md#모델-연결과-호출) | API 키 하나로 모델 설정 |
| [A40](decisions/operations.md#한-머신의-서비스-운영) | 경로·Git 주소 하나, 프로젝트별 분석 선택, 다시 시도 |
| [A41](decisions/analyzers.md#분석기) | 실제 저장소에서 한 단위가 작업 전체를 실패시키지 않게 |
| [A42](decisions/analyzers.md#분석기) | 의존성 받기 |
| [A43](decisions/analyzers.md#분석기) | Rust와 JS/TS 의존성 받기 |
| [A44](decisions/analyzers.md#분석기) | Python 의존성 받기 |
| [A45](decisions/analyzers.md#분석기) | 보고서 Markdown·HTML은 요약 보기를 기본으로 한다 |
| [A46](decisions/analyzers.md#분석기) | GitHub pull request 분석과 결과 댓글 |
| [A47](decisions/operations.md#폐쇄망-배포) | 폐쇄망 배포팩과 오프라인 모드 |
| [A48](decisions/operations.md#여러-노드와-운영-수용) | 사람의 정리 확인으로 `recovery_required`를 끝낸다 |
| [A49](decisions/operations.md#여러-노드와-운영-수용) | 보존 정리(retention) |
| [A50](decisions/operations.md#여러-노드와-운영-수용) | 로그아웃 뒤 지속 실행은 systemd 사용자 unit |
| [A51](decisions/operations.md#여러-노드와-운영-수용) | 여러 노드 운영의 범위 |
| [A52](decisions/foundation.md#기반진단개발-저장소) | 검토 기준은 하나만 두고, 이름에 세대 표시를 두지 않는다 |
| [A53](decisions/accounts.md#계정과-권한) | 모드 대신 권한: `codeye up` 하나의 웹 서비스 |
| [A54](decisions/accounts.md#계정과-권한) | 플랫폼 계정으로 소스를 읽는다 |
| [A55](decisions/reports.md#보고서) | 실행 결과와 코드 검토를 같은 테스트 줄에서 연결한다 |
| [A56](decisions/operations.md#한-머신의-서비스-운영) | 언어 도구 선택은 서비스 머신 단위로 저장한다 |
| [A57](decisions/analyzers.md#분석기) | 저장소 코드 실행 허가 아래의 build 문맥 |
| [A60](decisions/analyzers.md#분석기) | SARIF 입력 어댑터와 CODEYE 규칙의 Opengrep 파일 안 taint 팩 |
| [A61](decisions/analyzers.md#분석기) | 도구 finding의 심각도는 분석기 팩의 표가 정한다 |
| [A62](decisions/analyzers.md#분석기) | 시험·예제 등 배포 코드가 아닌 경로의 도구 진단은 기본 심각도를 낮춘다 |
| [A67](decisions/analyzers.md#분석기) | GCC 분석의 복잡도 한도는 그 단위의 한계이고, 끝까지 분석한 단위를 실패로 만들지 않는다 |
| [A68](decisions/analyzers.md#분석기) | compile DB에 없는 C/C++ 소스에 다른 항목의 컴파일 인자를 빌려 주지 않는다 |
| [A69](decisions/analyzers.md#분석기) | cargo check·clippy는 시험·벤치·예제 대상만 컴파일되지 않으면 그 종류를 빼고 다시 실행한다 |
| [A70](decisions/analyzers.md#분석기) | SpotBugs 컴파일은 모듈 기술자를 빼고, 전이 classpath는 Java 의존성 받기로 미룬다 |
| [A71](decisions/analyzers.md#분석기) | cargo doc은 라이브러리 이름이 겹치는 패키지 쌍에서 더 깊은 쪽을 빼고 다시 실행한다 |
| [A72](decisions/reports.md#보고서) | 사유·한계·단위 코드의 한국어 문구는 하나의 목록을 Go 렌더러와 웹이 함께 읽는다 |
| [A81](decisions/models.md#모델-연결과-호출) | 모델의 추론 effort는 정하지 않으면 요청을 바꾸지 않는다 |
| [A83](decisions/accounts.md#계정과-권한) | 보관은 되돌릴 수 있는 상태, 삭제는 한 트랜잭션의 완전한 제거다 |
| [A84](decisions/accounts.md#계정과-권한) | 운영자 CLI의 서비스 DB, 모든 프로젝트 읽기, 오류의 설정 경로, 저장된 GitHub 인증정보 유지 |
| [A87](decisions/reports.md#보고서) | 발견 카드의 판정·링크·수정 요청문은 기존 판정 API와 보고서 JSON만으로 웹에서 만든다. 수정 요청문은 A94가 서버로 옮겼다 |
| [A89](decisions/execution.md#소스와-실행) | 한 attempt 안의 읽기 전용 분석기는 분석기 슬롯 안에서 함께 실행하고, 그 밖의 task는 계획 위치에서 혼자 실행한다 |
| [A93](decisions/reports.md#보고서) | 원문 없는 인용 |
| [A94](decisions/reports.md#보고서) | SARIF 내보내기와 발견의 GitHub 이슈 |
| [A95](decisions/reports.md#보고서) | 프로젝트 추세는 저장 테이블 없이 행과 불변 리비전에서 읽고, 게시 시점 수를 보이며, 일부 완료한 보고서도 비교해 양쪽이 모두 살펴본 항목만 세고 세지 않은 수를 함께 보인다 |
| [A96](decisions/accounts.md#계정과-권한) | 첫 관리자의 이메일 로그인, 비활성 사용자 되살리기, 웹의 GitHub 인증정보 상태 |
| [A97](decisions/execution.md#소스와-실행) | 소스·도구·설정이 직전 분석과 같은 예약 실행은 분석하지 않고 `skipped`로 끝낸다 |
| [A98](decisions/accounts.md#계정과-권한) | 프로젝트 삭제는 늘 백그라운드 작업이고, 보존 정리는 controller와 노드가 주기적으로 하며 기본은 세기만 한다 |
| [A99](decisions/accounts.md#계정과-권한) | 플랫폼 GitHub 인증정보의 권한 확인은 읽기 요청만으로 하고, 모르는 권한은 가능으로 보이지 않으며, 실행을 막지 않는다 |
| [A100](decisions/reports.md#보고서) | 종합 첫머리는 생성기가 한 번 정해 저장하고 세 출력이 그리며, 생성기가 저장하는 문장은 합니다체로 쓰고, 접힌 발견의 이슈 번호는 비교 응답에서 읽는다 |
| [A104](decisions/accounts.md#계정과-권한) | 결과 댓글의 발견 링크와 변경 줄 댓글은 조치 항목만 검토 하나로 남기고, 위치는 patch에서만 정하며, 한 발견에는 PR마다 한 번만 남기고, 실패는 결과 댓글을 막지 않는다 |
| [A105](decisions/analyzers.md#분석기) | Go 분석기 셋은 attempt마다 한 번 정한 빌드 캐시를 함께 쓰고, 노드는 프로젝트별 캐시를 attempt 사이에 남긴다(기본 켬) |
| [A106](decisions/reports.md#보고서) | 창을 받지 못한 발견 인용은 이유를 묶음에 적고, 자격증명 검사가 뺀 파일의 인용은 그 이유로 보이며, 인용 원문이 하나도 보이지 않는 `supported` 발견은 판정 옆에 그 사실을 적는다 |
| [A107](decisions/reports.md#보고서) | 저장 리비전은 읽을 때 구조만 확인하고, 규칙으로 정한 값과 정책 판단은 생성할 때만 확인하며, 운영자는 업그레이드 앞뒤로 `codeye report verify`로 모든 저장 리비전이 열리는지 확인한다 |
| [A109](decisions/execution.md#소스와-실행) | PR 실행의 변경은 노드가 merge base 기준으로 계산한다 |
| [A110](decisions/accounts.md#계정과-권한) | 운영자의 복구 확인은 노드 heartbeat로 노드에 닿고, 노드가 기록된 프로세스를 스스로 확인한 뒤 journal에 닫는 기록을 남기며, 그것은 보호를 끝낼 뿐 아무것도 지우지 않는다 |
| [A112](decisions/execution.md#소스와-실행) | 의존성을 받지 않는 노드에서 Go 모듈 캐시에 없는 모듈은 노드의 성질로 보고 `unsupported`(`go_modules_not_cached`)로 끝내며, 그 판단의 근거인 프로젝트 몫의 캐시 상태를 분석 환경 digest에 넣는다 |
| [A114](decisions/execution.md#소스와-실행) | 저장소 설정 파일 `.codeye.yml`은 그 프로젝트의 분석을 좁히기만 하고, 효과는 모두 구조화 데이터로 보고서에 남으며, PR 실행은 base의 설정을 쓴다 |
| [A116](decisions/execution.md#소스와-실행) | PR이 줄을 지운 파일은 노드의 비밀정보 분석기가 merge base 쪽 파일 전체를 검사한다 |
| [A117](decisions/analyzers.md#분석기) | head 비밀정보 검사는 보통 검사 뒤에 읽음 표지를 붙인 겹치는 조각 사본을 한 번 더 검사하고, 읽었다고 보인 파일만 모델 입력이 될 수 있다 |
| [A120](decisions/models.md#모델-연결과-호출) | OpenCode 2.x는 주 버전으로 실행 인자만 나눠 부른다. 2.4.5는 실모델 실행 뒤 시험한 릴리스 목록에 넣었다 |
| [A122](decisions/models.md#모델-연결과-호출) | OpenCode 설정 파일의 1.x·2.x 두 형식을 같은 내부 연결로 읽고, 연결 항목만 가져오며, 등록된 모델은 이름만 목록으로 보인다 |
| [A125](decisions/models.md#모델-연결과-호출) | 설정 파일에 등록한 모델은 도구 호출을 확인한 패키지일 때 플랫폼의 도구를 받고, 도구 호출이 되지 않는 모델은 연결 확인이 알린다 |
| [A128](decisions/accounts.md#계정과-권한) | 사용자가 선택으로 개인 Git 토큰을 저장하고, 소유한 프로젝트의 등록된 저장소는 그 토큰으로 읽는다 |
| [A129](decisions/models.md#모델-연결과-호출) | 서비스 계정의 OpenCode 로그인을 그대로 쓰는 방식(`agent.model.opencode_login`)을 둔다. 기본은 지금까지의 `managed`다 |
| [A130](decisions/operations.md#한-머신의-서비스-운영) | PostgreSQL 서버 프로그램을 배포팩에 싣고, 설치된 PostgreSQL은 그대로 쓸 수 있다 |
| [A131](decisions/accounts.md#계정과-권한) | 관리자가 화면에서 플랫폼 GitHub 토큰을 저장하고, 설정이 주는 토큰이 있으면 설정이 우선한다 |
| [A132](decisions/reports.md#보고서) | 화면은 결과, 과정, 한계 순으로 놓고 설명 문단은 사용 안내로 옮긴다. 한계·실패·미실행·부분 표지는 접어도 건수와 함께 늘 보이고, 데스크톱에서는 창 너비를 쓰며 390px에서는 한 열이다 |
| [A134](decisions/models.md#모델-연결과-호출) | OpenCode 연결 화면이 서비스 계정에서 찾은 실행 파일·설정 파일·로그인을 보여 주고, 관리자는 고르기만 한다(`GET /admin/opencode/detected`) |
| [A135](decisions/operations.md#한-머신의-서비스-운영) | 사용자 unit으로 띄운 서비스는 1분마다 도는 감시 unit이 다시 띄우고, 다시 띄운 기록과 인증서 만료를 상태와 관리 화면에 보인다 |
| [A136](decisions/models.md#모델-연결과-호출) | 공급자가 계속 실패하는 모델 호출은 OpenCode의 재시도 알림을 읽어 일찍 끝내고, 공급자가 답한 HTTP 상태와 오류 종류를 사유 옆에 남기며, 같은 실행의 뒤 호출은 그 결과로 바로 끝낸다 |
| [A137](decisions/operations.md#한-머신의-서비스-운영) | 배포판 업그레이드는 새 배포판의 `codeye upgrade` 하나로 한다. 바꾸기 전에 모두 확인하고 이전 실행 파일로 백업하며, 바꾼 뒤 확인한 것만 성공으로 알린다 |
| [A138](decisions/execution.md#소스와-실행) | 떨어져 나간 자손의 생존은 reap 뒤 1초 창 안에서 다시 보고 판정한다(A17을 다듬는다) |
| [A139](decisions/operations.md#여러-노드와-운영-수용) | 정리를 확인하지 못한 까닭을 닫힌 코드로 끝까지 싣고, `recovery_required` 화면은 원인을 둘로 나눠 말한다 |
| [A140](decisions/operations.md#여러-노드와-운영-수용) | 작업을 모두 마친 run은 정리 확인 전에 보고서를 게시하고, 확인은 그 run을 결과로 끝내며 다시 실행하지 않는다(A48을 다듬는다) |
| [A141](decisions/analyzers.md#분석기) | 스냅샷에 있는 자산 파일의 부수효과 import는 의존성 공백이 아니다 |
| [A143](decisions/reports.md#보고서) | 생성기 36부터 모든 도구 결과와 AI 항목을 기본 목록과 참고로 나누고, 테스트·예제 코드는 경로 규칙 하나가 정하며, 저장소 설정은 자료로만 읽는다 |
| [A144](decisions/reports.md#보고서) | 첫 화면은 영역별 기본 목록의 수를 한 번 세어 저장하고, 모든 출력이 그 수를 쓴다 |
| [A145](decisions/reports.md#보고서) | 보고서의 이름을 쉬운 말로 바꾼다 |
| [A150](decisions/analyzers.md#분석기) | PMD와 cppcheck도 구문을 해석하지 못한 파일만 뺀다(A41의 한계를 바꾼다) |
| [A151](decisions/analyzers.md#분석기) | Maven 모듈의 SpotBugs 컴파일 classpath는 `deps.java`가 POM을 읽어 받는다 |
| [A152](decisions/analyzers.md#분석기) | CMake 프로젝트가 없는 C/C++ 저장소는 make 미리 실행으로 compile DB를 만든다 |
| [A153](decisions/analyzers.md#분석기) | `templating-maven-plugin`을 쓰는 Maven 모듈의 템플릿 소스는 SpotBugs 컴파일 문맥에 넣는다 |
| [A154](decisions/analyzers.md#분석기) | compile DB 모드의 cppcheck에는 노드 플랫폼의 컴파일러 내장 매크로를 고정 표에서 준다 |
| [A155](decisions/analyzers.md#분석기) | Go 분석기는 타입 검사를 통과하는 패키지를 한 번 더 분석해 결과를 낸다(A41의 go vet·Staticcheck 규칙을 바꾼다) |
| [A156](decisions/analyzers.md#분석기) | JS/TS의 lockfile이 package.json과 맞지 않으면 작업 사본에서 고정하지 않은 설치를 한 번 더 한다 |
| [A157](decisions/analyzers.md#분석기) | 소유자가 등록하는 프로젝트는 Git 저장소도 빌드 스크립트 실행이 기본으로 켜진다 |
| [A158](decisions/analyzers.md#분석기) | gitleaks의 공개용 값은 보고서에 싣지 않고, 그 파일은 모델 입력에서 계속 뺀다 |
| [A159](decisions/execution.md#소스와-실행) | 이름 때문에 스냅샷에서 뺀 파일은 소스 확보가 비밀정보 분석기로 검사하고 결과만 넘긴다 |
| [A160](decisions/analyzers.md#분석기) | dependency-cruiser의 관리 순환 규칙은 정적 import로 닫히는 순환만 보고하고, 순환마다 경로를 한 번 적는다 |
| [A161](decisions/reports.md#보고서) | 생성기 37부터 결함이 아니라 코드를 쓰는 방식에 관한 정적 분석 결과는 도구 자신의 분류로 참고 "코드 정리"(`tidy_up`)에 접는다 |
| [A162](decisions/analyzers.md#분석기) | 저장소 ESLint 설정이 없는 모듈에서 CODEYE 관리 설정은 밑줄로 시작하는 이름을 일부러 쓰지 않는 이름으로 본다 |
| [A163](decisions/analyzers.md#분석기) | 타입 선언이 없는 모듈의 import(TS7016)는 의존성 공백이 아니라 한계이고(A141을 넓힌다), 저장소가 고정한 판 줄을 벗어난 tsc의 진단은 참고로 접는다 |
| [A164](decisions/reports.md#보고서) | 절 리드·빈 상태·이유 문구·실행 화면은 화면이 보이는 사실 하나를 짧게 말하고, 상태는 낱말 하나로 구별한다(A145를 잇는다) |
| [A165](decisions/reports.md#보고서) | 생성기 36 이상 리비전은 실제로 보낸 모델 호출만 호출로 세고 보이며, 비밀정보 절은 소스를 모델에 보낸 실행에만 AI 입력을 말한다(A144·A164를 잇는다) |
| [A166](decisions/reports.md#보고서) | 공백 종류는 모두 한국어 이름을 갖고, toolchain 공백 줄은 두 Go 판을 적는다(생성기 38) |
| [A175](decisions/analyzers.md#분석기) | JS/TS 의존성 설치는 실행 링크를 만들고, 링크 훑기가 그 링크도 판정한다 |
| [A176](decisions/analyzers.md#분석기) | 테스트를 실행하는 노드는 `tsconfig.json`이 없어도 실행할 테스트 스크립트가 있는 JS/TS 설치 루트의 의존성을 받는다 |
| [A177](decisions/reports.md#보고서) | 기본 목록은 저장소의 lint 설정이 실제로 켠 검사를 따른다. 설정 파일이 있다는 것만으로는 부족하다(A143을 좁힌다) |
| [A178](decisions/execution.md#소스와-실행) | 기존 테스트는 격리 안에서 플랫폼 계정으로, 짧은 temp 아래에서, launcher의 자식으로 실행하고, 실행 방식 탓의 결과 오류를 고친다 |
| [A179](decisions/analyzers.md#분석기) | cgo 없이 타입 검사에 실패한 Go 패키지는 저장소 코드 실행 허가와 C 컴파일러가 있을 때 cgo를 켜고 한 번 더 확인한다(A155를 넓힌다) |
| [A180](decisions/analyzers.md#분석기) | 저장소 안 파일을 가리키는 import를 찾지 못하면 그 파일들만 판단하지 않는다(A141·A163을 넓힌다) |
| [A181](decisions/reports.md#보고서) | AI 검토를 요청하지 않은 실행은 요청한 것이 모두 성공하면 `completed`다. 요청했으나 하지 못한 AI 검토는 그대로 `partial`이다(생성기 39) |
| [A182](decisions/models.md#모델-연결과-호출) | 한 대화에 메시지를 여러 번 보내는 호출은 OpenCode 2.x의 세션 이어 보내기로 하고, 관리 호출의 세션 저장소는 세션 디렉터리에 둔다. OpenCode 2.6.3을 시험한 판에 넣는다 |
| [A190](decisions/models.md#모델-연결과-호출) | 세션 호출의 한 단계에 5분 제한을 두고, 단계를 끝내지 못하는 모델은 attempt 끝까지 보류하고, 세션 답 앞의 생각 글을 뗀다 |
| [A191](decisions/analyzers.md#분석기) | 모듈이 요구하는 Go가 노드의 Go보다 높으면, 노드의 Go 모듈 캐시에 이미 있는 toolchain을 직접 실행해 그 모듈의 Go 작업을 돈다 |
| [A192](decisions/reports.md#보고서) | Opengrep 팩 `codeye-taint`의 결과는 기본 목록이 아니라 참고(`noisy_rule`)에 둔다 |
| [A193](decisions/reports.md#보고서) | 이름이 테스트 지원 파일임을 말하는 파일은 테스트·예제 코드다 |
| [A194](decisions/analyzers.md#분석기) | mypy가 같은 이름의 모듈 때문에 멈추는 범위는 모듈 이름이 겹치지 않는 묶음으로 나눠 묶음마다 실행한다 |
| [A195](decisions/models.md#모델-연결과-호출) | 작업이 한도로 직접 끝낸 프로세스는 그 작업이 결과에 적으면 성공의 근거로 받는다 |
| [A196](decisions/models.md#모델-연결과-호출) | 출력 상한에서 멈춘 세션 메시지는 자기 사유로 끝난다 |
| [A197](decisions/models.md#모델-연결과-호출) | 플랫폼 도구가 아닌 도구 요청은 호출이 어떻게 끝났든 `policy_blocked`다 |
| [A200](decisions/stages.md#분석-단계) | 단계마다 새 대화로 시작하고, 앞 단계에서 이어받는 것은 저장한 결과뿐이다 |
| [A201](decisions/stages.md#분석-단계) | 모델의 명령은 플랫폼의 명령 도구로만 받고 격리 공간에서 실행한다. 모델을 부르는 OpenCode는 그 공간 밖에 있다 |
| [A202](decisions/stages.md#분석-단계) | 문제 재확인은 실행으로 재현하고, 재현과 고칠 가치를 따로 적는다. A167의 "만들지 않는다"를 이 단계에 한해 대신한다 |
| [A203](decisions/stages.md#분석-단계) | 분석 단계와 화면의 진행 단계는 같은 것이다. `tasks.stage`의 값을 열세 단계로 넓힌다 |
| [A204](decisions/stages.md#분석-단계) | 분석 지침의 변경은 심어 둔 문제가 있는 작은 앱을 한 번 분석해 확인한다 |
| [A205](decisions/stages.md#분석-단계) | 새 분석에는 분석 종류를 고르는 자리가 없다. 실행이 필요한 단계는 지금 있는 저장소 코드 실행 허가를 따른다 |
| [A206](decisions/stages.md#분석-단계) | 브라우저는 노드에 있는 것을 쓰고, 부하 도구와 PostgreSQL은 배포팩의 것을 쓴다 |
| [A207](decisions/stages.md#분석-단계) | 새 결과의 문제는 지금의 발견으로 저장해 이력, 비교, 사람의 판정을 그대로 잇는다 |
| [A208](decisions/stages.md#분석-단계) | 브라우저는 플랫폼이 디버깅 파이프로 직접 다루고, 모델은 한 동작씩 부른다 |
| [A209](decisions/stages.md#분석-단계) | 격리 공간은 codeye 실행 파일이 직접 만들고, 보여 줄 노드 경로는 한 검사만 정한다 |
| [A212](decisions/stages.md#분석-단계) | 단계는 기존 작업의 핸들러를 감싼 새 프로필이고, 자기 작업 사본에서 명령을 돌린다 |
| [A213](decisions/stages.md#분석-단계) | 기록은 하나씩 검사해 넣고, 단계의 상태는 모델의 제안을 플랫폼이 낮추기만 한다 |
| [A214](decisions/stages.md#분석-단계) | 못 한 단계는 그 단계만 이유와 할 일로 남기고, 취소한 분석도 끝난 단계를 보고서로 낸다 |
| [A215](decisions/stages.md#분석-단계) | 명령 출력과 화면은 앞뒤를 남겨 산출물로 저장하고, 단계 기록이 해시로 가리킨다 |
| [A216](decisions/stages.md#분석-단계) | 문제의 식별은 플랫폼이 찾은 선언의 이름으로 가른다 |
| [A217](decisions/stages.md#분석-단계) | 도구 결과의 자리는 단계의 판단을 따르고, 구현 수준은 실행으로만 정한다 |
| [A218](decisions/stages.md#분석-단계) | 저장한 명령 출력과 화면은 보고서를 읽는 사람이 ID로 읽는다 |
| [A219](decisions/stages.md#분석-단계) | 진행 응답은 끝난 단계의 기록이 말한 결과와 지금 대화의 번호를 준다. 노드가 더 적는 것은 controller가 읽는다고 할 때만 적는다 |
| [A220](decisions/analyzers.md#분석기) | 결과가 보고서에 남지 않거나 다른 분석기와 겹치는 작업은 계획하지 않는다. 의존 그래프는 좁힌 범위에서도 통째로 든 모듈을 본다 |
| [A221](decisions/stages.md#분석-단계) | 점검 목록과 실행 방법은 프로젝트의 판으로 덧붙여 저장하고, 사람이 적은 것이 이긴다 |
| [A222](decisions/stages.md#분석-단계) | 분석은 시작할 때 고정한 판에서 이어서 하고, 달라진 파일이 없으면 목록을 만들려고 모델을 부르지 않는다 |
| [A223](decisions/stages.md#분석-단계) | 예약 실행의 비교 키에는 사람이 고친 판만 넣는다 |
| [A224](decisions/stages.md#분석-단계) | 저장된 점검 항목의 id는 강한 식별이고, 같은 확인이 통과하면 고쳐진 것으로 센다 |
| [A225](decisions/stages.md#분석-단계) | 단계별 분석의 보고서는 결과 항목 여섯을 탭으로 하고, 빈 항목은 무엇을 보았는지 말한다 |
| [A226](decisions/stages.md#분석-단계) | 단계별 분석의 진행 화면은 지금 하는 단계를 하나만 보이고, 작업이 끝난 것을 성공이라고 하지 않는다 |
| [A227](decisions/stages.md#분석-단계) | 못 하게 될 단계를 분석을 시작하기 전에 말한다 |
| [A228](decisions/stages.md#분석-단계) | 묶음으로 나눈 단계의 뒤 대화는 앞 대화의 기록을 받는다. 테스트도 점검 항목마다 따로 확인한다 |
| [A229](decisions/stages.md#분석-단계) | pull request도 열세 단계를 모두 거치고, 단계마다 볼 것은 플랫폼이 변경에서 계산해 정한다 |
| [A230](decisions/stages.md#분석-단계) | 변경 밖에서 찾은 문제는 버리지 않고 이 PR의 문제와 나눠 보인다 |
| [A231](decisions/stages.md#분석-단계) | 단계로 분석한 pull request의 댓글은 분석 결과에서 만들고, 변경 줄에는 재확인을 통과한 문제만 단다 |
| [A232](decisions/stages.md#분석-단계) | 기준 커밋의 검사는 감싼 처리기 안의 분석기도 찾는다 |
| [A233](decisions/models.md#품질-평가) | 옛 AI 코드 검토를 재던 평가 도구와 사례를 지운다. 평가는 작은 앱의 분석과 도구 분석의 판정으로 한다 |
| [A234](decisions/stages.md#분석-단계) | 모든 분석은 열세 단계다. 이전 이름의 요청은 무엇이 바뀌었는지 말하며 거절한다 |
| [A235](decisions/stages.md#분석-단계) | 저장된 예약의 분석 방식은 migration이 바꾼다 |
| [A236](decisions/stages.md#분석-단계) | 올릴 때 기다리던 이전 방식의 실행은 이유와 함께 취소하고, 다시 실행하면 같은 범위의 새 분석이 된다 |
| [A237](decisions/stages.md#분석-단계) | 관리자가 아닌 사용자의 저장소 코드 실행(`others_build_scripts`)은 기본 끔을 지킨다 |
| [A238](decisions/stages.md#분석-단계) | 워커는 단계별 분석 처리기 하나만 알린다 |
| [A239](decisions/stages.md#분석-단계) | 시작 단추는 하는 일과 못 하게 될 단계를 먼저 보이고, 한 번 더 누르면 시작한다 |
| [A240](decisions/stages.md#분석-단계) | 코드 검토와 구현 확인의 상태는 기록만으로 정한다 |
| [A241](decisions/stages.md#분석-단계) | 역할마다 모델에 한 번씩 묻던 옛 검토를 지운다. 이미 낸 보고서는 그대로 읽는다 |
| [A242](decisions/stages.md#분석-단계) | 앱 실행·QA는 점검 목록을 10개씩 나눠 묶음마다 대화를 연다. 앞 대화가 만든 자료를 뒤 대화가 이어 쓴다 |
| [A243](decisions/stages.md#분석-단계) | 해 보지 않은 항목이 남은 끝내기는 `partial`이어도 한 번 돌려보내고, 항목마다 모델이 적은 이유를 보인다 |
| [A244](decisions/stages.md#분석-단계) | 끊긴 단계가 있는 분석은 예약 실행을 생략할 기준이 되지 않는다. 모델이 스스로 끝낸 `partial`과 `not_done`은 기준이 된다 |
| [A245](decisions/stages.md#분석-단계) | 대화 하나에 그림은 8개까지 보이고, 모델 서버가 그림을 본 대화를 끊으면 남은 일을 그림 없이 한 번 더 맡긴다 |
| [A246](decisions/reports.md#보고서) | 추세 그래프는 아주 큰 값 몇 개만 줄여 그리고 수는 그대로 적는다 |
| [A247](decisions/reports.md#보고서) | 추세는 이전 점을 다시 세지 않고, 분석 방식이 바뀐 자리를 표시한다. 게시 시점의 수는 보고서에 저장된 수를 읽는다 |
| [A248](decisions/stages.md#분석-단계) | 고쳐진 것으로 보이는 이전 줄 댓글은 결과 댓글이 알려 주고, 닫는 것은 사람이 한다 |
| [A249](decisions/accounts.md#계정과-권한) | 프로젝트의 소유자와 관리 담당은 자기 저장소의 GitHub 권한을, 권한마다 그 일을 실제로 하는 인증정보로 확인한다 |
| [A251](decisions/stages.md#분석-단계) | 비밀값이 있는 파일은 그 줄만 가리고 모델에 보인다. 어느 글자가 비밀값인지 정확히 모르면 전처럼 통째로 뺀다 |
| [A252](decisions/execution.md#소스와-실행) | 의존성을 받지 않는 job에서 Rust, tsc, type-aware ESLint에 없는 패키지는 `unsupported`(`dependency_download_disabled`)로 끝낸다 |
| [A253](decisions/stages.md#분석-단계) | 빌드·실행 준비 단계는 Playwright의 브라우저와 GitHub에서도 받는다 |
| [A254](decisions/stages.md#분석-단계) | 격리 공간의 `/etc/machine-id`는 분석마다 새로 만든다 |
| [A256](decisions/stages.md#분석-단계) | 테스트와 앱 실행·QA의 상태도 기록으로 정하고, 돌리지 못한 테스트는 남은 일로 센다 |
| [A257](decisions/stages.md#분석-단계) | 한 분석에 다시 따지는 문제는 100개까지다 |
| [A258](decisions/stages.md#분석-단계) | 모델은 8 MiB까지의 파일을 줄 범위로 읽고 찾는다 |
| [A259](decisions/stages.md#분석-단계) | 사용자가 읽는 글에 기록 양식의 낱말이 있으면 한 번 돌려보내 우리말로 다시 적게 한다 |
| [A260](decisions/foundation.md#저장과-api) | 프로젝트의 분석 선택은 바뀐 것만 보내고, 서버는 저장된 값에서 그것만 바꾼다 |
| [A261](decisions/stages.md#분석-단계) | 전체 소스의 분석은 지난 분석의 보고서에서 막힌 곳, 해 보지 못한 것, 문서와 약속을 이어받고, 열세 단계가 모두 같은 지난 분석을 본다 |
| [A262](decisions/stages.md#분석-단계) | 빌드·실행 준비는 지난 막힌 곳마다 아직 막혔는지 풀렸는지 답한다 |
| [A263](decisions/stages.md#분석-단계) | 문서 읽기는 지난 분석 뒤 바뀐 문서만 다시 읽고, 다시 읽을 것이 없으면 모델을 부르지 않는다 |
| [A264](decisions/stages.md#분석-단계) | 문제마다 얼마나 자주 생기는지를 적고, 드물거나 지금은 생기지 않는 문제는 결과 항목의 끝에 접는다 |
| [A265](decisions/stages.md#분석-단계) | 보강할 부분도 다시 따지고, 먼저 볼 문제의 후보는 플랫폼이 정한다 |
| [A266](decisions/stages.md#분석-단계) | 찾은 문제는 고쳐지거나 틀렸다고 밝혀질 때까지 다음 분석이 이어받고, 단계는 그것을 이미 적힌 것으로 안다 |
| [A267](decisions/stages.md#분석-단계) | 걸린 코드가 바뀐 문제만 다시 따지고, 고쳐짐은 바뀐 줄이나 실행이 보여 줄 때만 받는다 |
| [A268](decisions/reports.md#보고서) | 지난 분석에서 이어진 문제도 이번 보고서의 발견이고, 고쳐진 문제는 틀린 문제와 따로 모은다 |
| [A269](decisions/reports.md#보고서) | 비교는 이어진 문제를 이름으로 짝짓고, 추세는 이어진 문제를 세기 시작한 자리를 표시한다 |
| [A270](decisions/operations.md#여러-노드와-운영-수용) | lease는 컴퓨터가 잠깐 멈춰도 분석을 잃지 않을 만큼 길고, 그동안 노드는 보내기를 그치지 않는다 |
| [A271](decisions/execution.md#소스와-실행) | 프로그램이 끝나기를 60초까지 기다린 뒤에 정리를 확인하지 못했다고 판정한다(A138을 다듬는다) |
| [A272](decisions/stages.md#분석-단계) | 틀림과 고쳐짐은 같은 문제의 반박을 별도 대화에서 대조한 뒤 확정한다 |
| [A273](decisions/foundation.md#저장과-api) | 실행 등록은 프로젝트를 공유 잠금하고 고유 키로 한 번만 기록한다. 연결 풀 상한은 12개다 |
| [A274](decisions/stages.md#분석-단계) | 단계 보고서는 문제와 우선순위를 한 번 정한다 |
| [A275](decisions/execution.md#소스와-실행) | 긴 Go 테스트는 독립된 패키지를 나눠 실행한다 |
| [A276](decisions/analyzers.md#분석기) | Cargo 작업 공간과 별도 앱을 실행 단위로 구분한다 |
| [A277](decisions/stages.md#분석-단계) | 프로그램은 대화의 격리 공간에서 확인한다 |
| [A278](decisions/execution.md#소스와-실행) | 워커 준비 시간은 첫 메시지부터 재고 같은 도구의 버전은 한 번 확인한다 |
| [A279](decisions/operations.md#여러-노드와-운영-수용) | 장시간 실행은 같은 유휴 시점끼리 비교하고 저장 한도와 실제 쓰기 실패를 따로 시험한다 |
| [A280](decisions/execution.md#노드-프로토콜) | 배정 응답을 다시 받으면 실행하기 전에 소유권을 확인한다 |
| [A281](decisions/execution.md#소스와-실행) | CPU와 메모리를 기다리는 시간이 길어지면 새 배정을 줄인다 |
| [A282](decisions/execution.md#소스와-실행) | Python 모듈 최상위와 tests 디렉터리의 unittest를 따로 확인한다 |
| [A283](decisions/stages.md#분석-단계) | 이번에 재현한 문제는 인용한 명령의 결과를 확인한다 |
| [A284](decisions/foundation.md#저장과-api) | 실행 상태·이력·이벤트를 읽고 공유 잠금을 풀 때 쓰기 확정을 기다리지 않는다 |
| [A285](decisions/foundation.md#저장과-api) | 단계 표시에서 작업 생성 시각과 단계 기록을 부분 인덱스로 읽는다 |
| [A286](decisions/stages.md#분석-단계) | 같은 대상의 전후 보고서에서 표시한 문제와 제외한 문제를 따로 평가한다 |
| [A287](decisions/stages.md#분석-단계) | 분석을 여섯 단계로 읽고 근거는 원래 기록에 연결한다 |
| [A288](decisions/execution.md#노드-프로토콜) | 작업 사본의 소유와 에이전트 자리 배정을 분리한다 |
| [A289](decisions/stages.md#분석-단계) | 요구사항의 원문과 실행 단위별 준비 결과를 보존한다 |
| [A290](decisions/stages.md#분석-단계) | 독립적으로 발굴한 점검 대상과 판단 근거를 대조한다 |
| [A291](decisions/stages.md#분석-단계) | 실행 전에 조건을 정하고 관측으로 달라진 판정만 갱신한다 |
| [A292](decisions/stages.md#분석-단계) | 요약과 상세의 판단은 공유하고 설명만 편집한다 |
| [A293](decisions/stages.md#분석-단계) | 검토 묶음 간 영향을 대조하고 사용자가 도달할 경로를 확인한다 |
| [A294](decisions/stages.md#분석-단계) | 실행 중 다시 찾은 지적을 연결하고 정상 대조 기록을 보존한다 |
| [A295](decisions/execution.md#소스와-실행) | Python 기존 시험에서 같은 모듈의 src 배치를 인식한다 |
| [A296](decisions/stages.md#분석-단계) | 검토 자료의 범위와 제품의 지원 범위를 구분한다 |
| [A297](decisions/stages.md#분석-단계) | 점검 방법에 적힌 예상과 제품이 보장하는 결과를 따로 확인한다 |
| [A298](decisions/stages.md#분석-단계) | 소견에는 살펴본 기능을 밝히고 미확인 문제는 다음 확인 방법으로 안내한다 |
| [A299](decisions/stages.md#분석-단계) | 기본 검사에서 배정한 작업과 확인한 결과를 대조한다 |
| [A300](decisions/stages.md#분석-단계) | 지침이 요구한 검토와 제출 내역, 관측 근거를 구분해 평가한다 |
| [A301](decisions/stages.md#분석-단계) | 허용된 사용 조건과 기대 동작의 근거를 따로 읽는다 |
| [A302](decisions/stages.md#분석-단계) | 우선 조치와 보조 목록에는 같은 문제를 한 번만 적는다 |
| [A303](decisions/stages.md#분석-단계) | 요약에서 판정의 근거와 확인 범위를 바로 읽는다 |
| [A304](decisions/stages.md#분석-단계) | 문서 불일치는 해당 약속의 원문과 실행 전제를 대조한다 |
| [A305](decisions/stages.md#분석-단계) | 자체 시험에서 비교할 항목을 실행 전에 정한다 |
| [A306](decisions/stages.md#분석-단계) | 변경 전 값을 다시 쓰는 경로의 근거를 확인한다 |
| [A307](decisions/stages.md#분석-단계) | 실모델 평가는 시험 서비스와 별도 검증의 자리를 함께 센다 |
| [A308](decisions/execution.md#소스와-실행) | 패키지 밖의 Node.js 시험을 명시적으로 선택한다 |
| [A309](decisions/stages.md#분석-단계) | 게시한 교차 검토의 진행 결과는 보고서가 채택한 기록으로 계산한다 |
| [A310](decisions/stages.md#분석-단계) | 독립 재검토의 제출 여부는 항목별로 판정한다 |
| [A311](decisions/stages.md#분석-단계) | 소견에서 인용한 접힌 문제는 근거로 바로 연결한다 |
| [A312](decisions/stages.md#분석-단계) | 사용 경로를 일부 확인한 경우에도 미확인 근거를 보존한다 |
| [A313](decisions/stages.md#분석-단계) | 실제 동작을 제외하려면 같은 입력과 결과를 명시한 약속을 확인한다 |
| [A314](decisions/stages.md#분석-단계) | 같은 동작에서 확인한 사실과 확인할 조건은 연결하고 판정을 유지한다 |
| [A315](decisions/stages.md#분석-단계) | 한 판정 묶음에서 원인과 조건, 영향이 일치한 지적도 독립적으로 대조한다 |
| [A316](decisions/stages.md#분석-단계) | 같은 수정을 제안한 보강 기록의 근거를 확인된 오류에 연결한다 |
| [A317](decisions/stages.md#분석-단계) | 웹 요약에서 항목 수를 먼저 보이고 긴 소견을 문장 사이에서 나눈다 |
| [A318](decisions/stages.md#분석-단계) | 공통으로 보장하는 동작은 적용 대상마다 결과를 확인한다 |
| [A319](decisions/stages.md#분석-단계) | QA에서 재현된 오류와 보강 제안은 세 기록을 함께 대조한다 |
| [A320](decisions/stages.md#분석-단계) | 실행을 요청한 문제는 대조 결과가 있어야 확정한다 |
| [A321](decisions/execution.md#소스와-실행) | unittest가 자동으로 들어가지 않는 폴더를 별도 시작점으로 삼는다 |
| [A322](decisions/execution.md#소스와-실행) | 기존 시험에서 Windows 드라이브를 가리고 임시 폴더의 짧은 경로를 제공한다 |
| [A323](decisions/stages.md#분석-단계) | 문서를 읽은 범위와 인용한 구간을 함께 확인한다 |
| [A324](decisions/stages.md#분석-단계) | 독립 검토의 묶음을 먼저 정하고 문서 대조는 원문을 기준으로 삼는다 |
| [A325](decisions/analyzers.md#분석기) | 패키지 관리자가 명시한 버전 불일치를 설치 실패 원인으로 구분한다 |
| [A326](decisions/stages.md#분석-단계) | 입력부터 결과까지의 변환과 사용자에게 보이는 영향을 분리해서 확인한다 |
| [A327](decisions/stages.md#분석-단계) | 문서에 근거한 실행 재현은 정상 대조와 다른 입력까지 약속에 포함되는지 확인한다 |
| [A328](decisions/stages.md#분석-단계) | 실행 전 미확인 지적을 처음 재현한 뒤 같은 동작의 근거로 연결한다 |
| [A329](decisions/execution.md#소스와-실행) | pnpm 작업 공간에서 하위 패키지의 같은 시험을 한 번만 실행한다 |
| [A330](decisions/stages.md#분석-단계) | 구조에서 관찰한 관계와 실제 경로에서 확인한 영향을 구분한다 |
| [A331](decisions/execution.md#소스와-실행) | pytest가 반복하는 준비 실패의 출력량을 줄이고 판정은 유지한다 |
| [A332](decisions/stages.md#분석-단계) | 실행 전후에 같은 문제로 확인한 근거와 미확인 조건을 분리한다 |
| [A333](decisions/execution.md#소스와-실행) | uv 작업 공간의 공통 패키지를 재사용하고 pytest의 시험 폴더를 나눠 실행한다 |
| [A334](decisions/stages.md#분석-단계) | 접수 시점에서 후속 처리가 끝날 때까지 상태를 대조한다 |
| [A335](decisions/execution.md#소스와-실행) | 하위 시험 명령에 등록된 패키지 관리자와 설치된 브라우저를 연결한다 |
| [A336](decisions/analyzers.md#분석기) | 타입 검사에서 로컬 자산으로 확인한 경로 별칭을 구분한다 |
| [A337](decisions/stages.md#분석-단계) | 여러 입력과 처리 순서가 함께 만드는 발생 조건을 대조한다 |
| [A338](decisions/execution.md#소스와-실행) | pytest의 시험 준비·정리 오류를 실패 합계 안에서 구분한다 |
| [A339](decisions/stages.md#분석-단계) | 도구를 쓰지 않고 기록도 남기지 않은 독립 검토를 한 번 더 배정한다 |
| [A340](decisions/stages.md#분석-단계) | 다른 문서와 일치해도 원래 지적한 약속과의 차이를 확인한다 |
| [A341](decisions/stages.md#분석-단계) | 문서에서 인용한 절이 현재 입력에 적용되는지 확인한 뒤 오류를 확정한다 |
| [A342](decisions/stages.md#분석-단계) | 최종 판정이 실행 근거를 기다릴 때는 세부 기록도 대기로 표시한다 |

## 지운 기능의 결정

내용이 지워졌거나 뒤 결정이 통째로 바꾼 결정이다. 번호와 뜻은 바꾸지 않는다. 본문은 [태그 `v0.2.11`의 결정 기록](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/DECISIONS.md)에 있다.

| 번호 | 정했던 것 | 지운 것 |
|---|---|---|
| A21 | 단계를 기록하고 필수 검토 역할을 정한다. | A241 |
| A29 | 언어 지침은 범위 안의 언어 생태계로 고르고, 지침 파일에 평가·시험 사례의 내용을 쓰지 않는다. | A241 |
| A30 | 품질 평가 실행기와 채점기를 둔다. | A233 |
| A31 | 다섯 언어의 검토 입력을 구성한다. | A241 |
| A33 | 기본 검토 지침 2.0.0을 쓴다. | A241 |
| A37 | 검토를 모듈 단위로 나누고 호출 상한을 둔다. | A241 |
| A58 | 모듈의 파일 전체를 읽고 줄 범위로 인용하는 검토 입력을 쓴다. | A241 |
| A59 | 답의 형식 오류는 복구를 한 번 한 뒤 항목에서 정리하고, 일부만 판정한 검증도 보고서에 싣는다. | A241 |
| A63 | 검토 대상은 배포 코드이고, 판단 불가는 입력에 없는 것을 이름으로 적으며, 한 묶음은 부분마다 분류할 수 있다. | A241 |
| A64 | 독립 검토 쌍을 함께 실행하되 호출 상한의 판단은 계획 순서로 한다. | A241 |
| A65 | 해석 요청은 분류와 같은 우선순위로 관찰을 고르고, 배포 코드가 아닌 경로의 진단에 대한 가설은 조치 항목에서 뺀다. | A241 |
| A66 | 다 쓴 보류 분할은 `spent`로 옮기고, 선정 규칙을 먼저 고정한 새 보류 분할을 봉인한다. | A233 |
| A76 | 모델은 파일 도구를 쓰지 않고, 플랫폼이 해석하는 단서 후속 조사로 소스를 더 받는다. | A241 |
| A77 | 단서 후속 조사는 뒤 작업의 최대 호출이 남을 때만 실행한다. | A241 |
| A78 | 단서의 정의는 언어별 이름 찾기로 찾고, 읽지 못한 파일은 가시성 규칙이 허락할 때만 이유로 적는다. | A241 |
| A79 | 예산 relay의 두 번째 고정 upstream은 Anthropic Messages API다. | A233 |
| A80 | 코드 펜스 하나로 감싼 완전한 JSON 답은 펜스를 벗겨 읽는다. | A241 |
| A82 | 평가 relay는 요청마다 제품의 effort를 옮기고, 평가 실행기의 상한은 미리 기록한 계획 호출을 쓴다. | A233 |
| A85 | 검토의 조사·검증 호출은 플랫폼이 여는 읽기 도구 서버로 원문을 직접 읽고, 끌 수 있다. | A241 |
| A86 | 평가 relay는 Claude 모델의 직접 읽기 요청을 원문 그대로 전하고 토큰 종류별 단가로 정산한다. | A233 |
| A88 | 직접 읽기 여부는 검토 호출자가 반드시 답하고, 평가 실행기는 도구 없이 닿은 직접 읽기 요청에서 멈춘다. | A233, A241 |
| A90 | 평가 relay의 장부 하나의 상한은 USD 200이고, 적용하는 상한은 운영자가 정한다. | A233 |
| A91 | 평가 relay는 분해가 문서화된 청구 합계와 직접 호출 표시를 받고, 모르는 usage 필드는 거절한다. | A233 |
| A92 | 선언한 출력 상한은 32,000을 넘어도 그대로 보내고, 큰 effort의 Claude 호출에는 기본 상한과 제한시간을 정하며, 상한에서 멈춘 호출은 원인을 남긴다. | A233, A241 |
| A101 | 봉인 사례의 비교에서 차이가 확인되지 않아 검토는 effort를 보내지 않고 직접 읽기를 끄는 것을 기본으로 둔다. | A241 |
| A102 | 직접 읽는 검증이 앞 역할의 발췌와 같은 줄을 읽으면 그 발췌를 앞 역할의 것 그대로 기록한다. | A241 |
| A103 | 한 번 쓴 봉인 분할은 `spent`로 옮기고, 새 사례를 봉인하기 전에는 보류 분할을 비워 둔다. | A233 |
| A108 | 다른 검토 범위가 같은 결함을 적은 AI 검토 발견은 보고서가 구조 필드로만 하나로 합친다. | A241 |
| A118 | 조사 분리, 두 번째 결함 탐색, 저장소 지도, 지침 보충을 각자의 스위치로 켜는 비교 후보로 둔다. | A241 |
| A121 | 봉인 짝 측정 뒤에도 조사 분리, 두 번째 결함 탐색, 저장소 지도, 지침 보충은 기본으로 끈다. | A241 |
| A123 | 자체 서빙 모델의 평가는 relay가 비용 없는 upstream으로 받는다. | A233 |
| A124 | 완전한 답 뒤의 글과 끝 닫는 괄호의 틀림만 있는 답은 읽고 흔적을 남긴다. | A241 |
| A126 | 설정 파일 모델의 직접 회귀 실행은 직접 읽기를 켜고, 직접 읽었는지는 보고서로 확인한다. | A233 |
| A127 | 확인값 포장 없이 결과 객체만 돌려준 답은 `output_envelope_missing`으로 기록하고 복구 요청이 그 잘못을 지목한다. | A241 |
| A133 | 검토 지침은 단계의 작동, 집중할 일, 결과 내기의 세 부분으로 쓴다. | A241 |
| A142 | 주요 단위가 남아 있는 동안 부차 단위에 검토 slot을 쓰지 않는다. | A241 |
| A146 | 단서 후속 조사는 호출 상한의 약 10분의 1을 자기 몫으로 받고, 호출부 단서는 선언 안의 줄과 호출 줄에서도 해석한다. | A241 |
| A147 | 본문의 틀린 닫는 괄호 하나, 같은 답의 사본, null 멤버는 읽고, 읽지 못한 답은 글의 모양으로 기록한다. | A241 |
| A167 | AI 지적마다 모델이 재현 테스트를 쓰고 플랫폼이 실행해 재현을 정하는 실행기는 만들지 않는다. | A167 (만든 실행기를 지웠다. 재확인 단계의 재현은 A202) |
| A183 | 도구 서버에 긴 검토 세션을 위한 세션 프로필을 둔다. | A241 |
| A184 | 직접 검토 경로의 지침은 측정한 글을 그대로 옮긴 목록이고 답은 고정 규칙으로 읽는다. | A241 |
| A185 | 검토 경로 설정(`review_path`)을 두고 직접 경로는 직접 검토 세션을 계획한다. | A241 |
| A186 | 직접 검토의 후보를 독립 실행 두 번으로 다시 확인한다. | A241 |
| A187 | 보고서 생성기 40은 직접 검토 세션의 후보를 다시 확인 결과와 함께 AI 코드 검토 발견으로 싣는다. | A241 |
| A188 | 직접 경로에서 먼저 보여 줄 정적 분석 결과를 독립 실행 두 번으로 다시 확인한다. | A241 |
| A189 | 검토 경로의 기본을 `auto`로 두고 PR 실행은 발췌 경로를 지킨다. | A241 |
| A198 | 다시 확인하지 못한 직접 검토 발견은 기본 목록에 "다시 확인 못 함"으로 남긴다. | A241 |
| A199 | 기록 검증 하나 때문에 받은 검토 답을 버리지 않는다. | A241 |

## 변경 절차

영향 받는 요구 ID, 변경 이유, 대안, migration/호환 영향, 보안/품질/운영 비용, 수정할 schema/API/fixture/수용 테스트를 기록한다. 숫자 기본값을 바꿀 때 실제 측정과 단순 추정을 구분한다. 모든 질문을 사용자 폼 필수 입력으로 해결하려 하지 않는다. 새 결정은 다음 A 번호를 받고 `docs/decisions/`의 주제 파일에 넣은 뒤 [번호 찾아보기](#번호-찾아보기)에 한 줄을 더한다. 기록일을 적는다.
