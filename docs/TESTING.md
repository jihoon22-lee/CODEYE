# 시험과 요구사항 추적

수용 시험(TC)의 정의, 요구사항과 시험의 연결, 시험을 실행하는 방법을 정한다. TC 번호와 뜻은 바꾸지 않는다. 요구사항 ID의 뜻은 [요구사항](REQUIREMENTS.md)에 있다.

**이 문서**: [시험을 읽는 방법](#시험을-읽는-방법) · [지운 시험](#지운-시험) · [요구사항 추적표](#요구사항-추적표) · [고위험 시나리오](#고위험-시나리오) · [시험 실행 방법](#시험-실행-방법) · [보조 검증과 제품 시험의 차이](#보조-검증과-제품-시험의-차이)

시험의 표는 주제별 문서에 있다.

| 문서 | 시험하는 것 |
|---|---|
| [실행](testing/execution.md) | [입력·환경](testing/execution.md#입력환경) · [저장](testing/execution.md#저장) · [소스 확보](testing/execution.md#소스-확보) · [실행기](testing/execution.md#실행기) · [노드·워커·스케줄러](testing/execution.md#노드워커스케줄러) · [의존성 준비](testing/execution.md#의존성-준비) · [도구 탐지](testing/execution.md#도구-탐지) |
| [분석 단계](testing/stages.md) | [열세 단계의 지침, 실행, 기록, 이어받기](testing/stages.md#분석-단계) |
| [분석기](testing/analyzers.md) | [정적 분석 도구의 실행과 결과](testing/analyzers.md#분석기) |
| [모델](testing/models.md) | [모델 연결](testing/models.md#모델-연결) · [평가](testing/models.md#평가) |
| [보고서와 화면](testing/reports.md) | [보고서·화면](testing/reports.md#보고서화면) · [이력·비교](testing/reports.md#이력비교) |
| [예약과 진행](testing/progress.md) | [예약·진행·SSE](testing/progress.md#예약진행sse) |
| [계정과 연동](testing/accounts.md) | [API·인증](testing/accounts.md#api인증) · [계정·권한·감사](testing/accounts.md#계정권한감사) · [연동](testing/accounts.md#연동) · [여러 사용자의 한 서비스](testing/accounts.md#여러-사용자의-한-서비스) |
| [운영](testing/operations.md) | [설치, 업그레이드, 백업, 진단](testing/operations.md#운영) |

## 시험을 읽는 방법

- 새 시험은 주제가 맞는 문서의 표에 더한다.
- 각 TC는 제품 경로에서 확인할 조건과 결과다. 보조 검사(문서 validator, fixture 검사)의 통과를 TC 통과로 보고하지 않는다([보조 검증과 제품 시험의 차이](#보조-검증과-제품-시험의-차이)).
- **설계(미구현)** 표시는 해당 기능이 없어 실행할 수 없는 시험이다. **일부** 표시는 `codeye up`의 한 서비스에서 일부 조건만 실행할 수 있다는 뜻이며 괄호 안에 남은 부분을 적는다.
- **실모델** 표시는 승인된 모델 연결이 있어야 하는 시험이다. CI는 모델을 호출하지 않는다.
- 실기 검증은 WSL2 호스트에서 했다. Windows는 CI가 Go 단위 시험을 돌린다.
- 요구 열이 그 시험의 연결이다. [요구사항 추적표](#요구사항-추적표)는 요구마다 대표 시험을 모은 것이다.

## 지운 시험

시험하던 기능을 지운 번호다. 번호는 다시 쓰지 않는다. 시험의 조건과 기대 결과는 [태그 `v0.2.11`의 시험 문서](https://github.com/jihoon22-lee/CODEYE/blob/v0.2.11/docs/TESTING.md)에 있다.

| 번호 | 시험하던 것 | 결정 |
|---|---|---|
| TC-85~90, 123, 128~129, 161~167, 190, 221~222, 267~269, 271, 280, 287~288, 312, 315, 540~542, 1090, 1138, 1220~1225, 1513~1514 | 역할마다 모델에 묻던 검토의 지침, 입력, 모듈 분할, 호출 상한, 우선순위 | [A241](decisions/stages.md#분석-단계) |
| TC-293~299, 302, 307, 309~311, 335~336, 338~351, 1270~1276 | 도구 진단의 분류와 단서 후속 조사 | [A238, A241](decisions/stages.md#분석-단계) |
| TC-352, 961, 980~985, 996~997, 1290~1296, 1639~1644 | 검토 답의 읽기와 복구, 검토 기록의 검사 | [A241](decisions/stages.md#분석-단계) |
| TC-34, 380, 382~385, 387~389, 422~423, 437, 455, 975, 991, 993, 1032, 1532~1533, 1535~1538 | 검토의 직접 읽기, 읽기 도구 앞단, 도구 서버의 세션 프로필 | [A238, A241](decisions/stages.md#분석-단계) |
| TC-448~449, 451, 923, 927, 1610, 1614~1615, 1617 | 검토의 출력 상한 | [A241](decisions/stages.md#분석-단계) |
| TC-454, 630~633, 639 | 같은 결함의 AI 검토 발견 합치기, 발견 문장의 내부 식별자 바꾸기 | [A241](decisions/stages.md#분석-단계) |
| TC-675~685, 715, 769, 778, 781, 805~806, 808~810, 812, 818, 830~831, 833, 839~840 | PR 변경 내용, 지운 줄, 저장소 설정, 읽지 않은 파일을 다루던 검토 입력 | [A241](decisions/stages.md#분석-단계) |
| TC-850~861, 863~864, 866~869 | 조사 분리, 관점 교환, 저장소 지도, 지침 보충의 비교 후보 | [A241](decisions/stages.md#분석-단계) |
| TC-1539~1549, 1551~1557, 1561, 1568~1569, 1577~1579, 1587~1591, 1636~1637 | 검토 경로 설정, 직접 검토 세션, 후보와 정적 분석 결과의 다시 확인 | [A241](decisions/stages.md#분석-단계) |
| TC-93~94, 100, 120~122, 226, 283~284, 318, 357, 420~421, 424, 426~429, 438, 445~446, 716~719, 811, 832, 865, 928, 956, 970~974, 995, 1623~1626 | 평가 실행기와 채점기, 평가 자료와 사례, 예산 relay | [A233](decisions/models.md#품질-평가) |
| TC-1420~1434 | 재현 테스트 실행기 | [A167](DECISIONS.md#지운-기능의-결정) |

## 요구사항 추적표

요구사항 문서의 모든 REQ·NFR은 이 표에 행이 있다. 표의 시험은 그 행의 요구 가운데 하나 이상을 자기 요구 열에 적은 시험이다. 여러 번호는 `REQ-001,004,005` 형식(쉼표, 공백 없음)이나 이어진 번호의 `REQ-001~003`(그 사이의 모든 번호)으로 적는다. `scripts/validate_bundle.py`는 요구마다 이 표에 행이 있는지, 표가 정의되지 않은 요구를 적지 않았는지, 이 표가 인용한 시험이 표 행으로 있는지 검사한다. 표의 시험이 그 요구를 자기 요구 열에 적었는지는 검사하지 않는다.

| 요구 | 주요 문서 | 수용 테스트 |
|---|---|---|
| REQ-001,004,005 | ARCHITECTURE, REVIEW, REPORT, OPERATIONS | TC-01,05,96,97,265, TC-1040~1045 |
| REQ-002,015 | ARCHITECTURE, EXECUTION, SECURITY | TC-02,04,17,266, TC-256, TC-259~264, TC-1077,1079, TC-1958,1971,1984,1985,1996,1998 |
| REQ-003 | ARCHITECTURE | TC-03,04,353 |
| REQ-006,007,008 | ARCHITECTURE, ANALYZERS | TC-06,07,08,354, TC-1580~1583, TC-1600~1604, TC-1938,1992,1999 |
| REQ-009,010,011 | REQUIREMENTS, REVIEW, ARCHITECTURE | TC-09,10,11,16, TC-1567, TC-1619, TC-1983 |
| REQ-012,013 | ARCHITECTURE, REPORT | TC-1558~1560,1562,1563, TC-1570~1576, TC-1647~1651, TC-12,13,15,130,134,353,354,530,531,533,534, TC-1072~1074, TC-1080~1088, TC-1567, TC-1806,1808,1961,1965,1966,1999 |
| REQ-014 | ARCHITECTURE, EXECUTION | TC-17,18,189, TC-1784,1791, TC-1937, TC-1938, TC-1948,1958,1971,1984,1985,1988,1992,1994,1996,1998,2001 |
| REQ-016,017,034 | API, REPORT | TC-26,98,99,390~393,395, TC-1070,1071,1073, TC-1075~1079,1081,1082,1087, TC-1774,1775,1788,1790,1792,1795, TC-1950,1951,1972,2006 |
| REQ-018,019 | ARCHITECTURE, EXECUTION | TC-21,24,440~443, TC-560~569, TC-571~589, TC-596~597, TC-1785,1786, TC-1941,1947, TC-1951,1970 |
| REQ-020,021 | EXECUTION | TC-19,20, TC-1947, TC-1951 |
| REQ-022,035 | ARCHITECTURE, EXECUTION, API | TC-18,21,22,23, TC-1605~1608, TC-1616, TC-1787,1789, TC-1935, TC-1940, TC-1944~1946, TC-1951,2003 |
| REQ-023 | EXECUTION | TC-25 |
| REQ-024,025 | GITHUB | TC-27,28,29, TC-227~236, TC-257,258, TC-1758,1759,1768,1769,1771,1794 |
| REQ-026 | REVIEW, OPERATIONS | TC-12,76,182,183,184,272,920~922,924~926,929,930,990,992,994, TC-1100~1109, TC-1130~1137,1139~1148, TC-1525~1531, TC-1550, TC-1584~1586,1592, TC-1605,1606,1609, TC-1611~1613,1616,1618,1619, TC-1630~1635,1638, TC-1797, TC-1807,1809 |
| REQ-027 | REVIEW, EVALUATION | TC-33,97,425,990,992,994, TC-1525,1526, TC-1534, TC-1567, TC-1586,1592, TC-1647,1970 |
| REQ-028,029 | ARCHITECTURE, REPORT | TC-14,31 |
| REQ-030 | SECURITY, OPERATIONS | TC-30,240~245, TC-1042 |
| REQ-031 | REPORT, SECURITY | TC-15,31,266 |
| REQ-032,033 | REQUIREMENTS | TC-35 |
| REQ-036,037 | API, REPORT | TC-360~365, TC-410,430,432,433,435,436,594, TC-1806 |
| REQ-038 | REPORT, API | TC-435,436,461,465,650 |
| REQ-039 | REPORT, GITHUB, API | TC-460~465, TC-532 |
| REQ-040 | REPORT, API | TC-470~473, TC-644, TC-1831, TC-1832, TC-1834, TC-1835, TC-1931, TC-1933 |
| REQ-041,042,043 | API, SECURITY, GITHUB, OPERATIONS | TC-480~482 |
| REQ-044 | EXECUTION, API | TC-490~497, TC-731~732, TC-1822~1825,1867 |
| REQ-045,046 | API, OPERATIONS | TC-500~510, TC-690~703 |
| REQ-047 | GITHUB, API | TC-520~523, TC-1839~1845 |
| REQ-048 | GITHUB, API, SECURITY | TC-550~556, TC-1770,1773,1836~1838,1911 |
| REQ-049 | GITHUB, REVIEW, REPORT, SECURITY | TC-670~674,686~689, TC-710~714, TC-800~804,807,813~817,819, TC-1759~1761 |
| REQ-051 | EXECUTION, ANALYZERS, REPORT, REVIEW, SECURITY, GITHUB, GUIDE | TC-760~768,770~777,779,780 |
| REQ-052 | REVIEW, REPORT | TC-862 |
| REQ-053 | GITHUB, SECURITY, API, EXECUTION, OPERATIONS, GUIDE, REPORT | TC-998~1019 |
| REQ-054 | DECISIONS | 없음(만들지 않는다) |
| REQ-055,056 | REQUIREMENTS, EXECUTION, ROADMAP | TC-1657~1659,1672, TC-1690~1717,1758,1760~1765,1774,1784,1788,1793,1810~1829,1865~1870,1872~1875,1892~1900,1902,1906,1908,1913,1915,1916,1918,1919,1921~1924,1936, TC-1950,1952~1957,1959~1964,1966,1967,1968,1969,1972,1973,1975,1976,1986,1987,1988,1989,1990,1991,1993,1995,1997,2000,2001,2002,2003,2004,2005,2006 |
| REQ-057 | REQUIREMENTS, EXECUTION, SECURITY, OPERATIONS, ROADMAP | TC-1660~1664,1671,1672,1674~1681,1855~1859,1870,1939, TC-1952~1954,1957,1958,1960,1962,1964,1967,1968,1969,1971,1975,1976,1984,1985,1989,1990,1991,1992,1993,1994,1995,1996,1997,1998,2000,2001 |
| REQ-058 | REQUIREMENTS, EXECUTION, API, GUIDE, ROADMAP | TC-1665,1666,1697,1724~1739,1890~1892,1896~1899,1902,1916,1917, TC-1952,1953,1959,1960,1986,1987,1989 |
| REQ-059 | REQUIREMENTS, REPORT, ROADMAP | TC-1667,1905,1907,1908,1913,1919,1920,1923,1925,1926,1949, TC-1953~1957,1961,1963,1964,1966,1967,1968,1969,1973,1975,1976,1977,1983,1987,1989,1990,1991,1993,1995,1997,2000,2002,2003,2004,2005 |
| REQ-060 | REQUIREMENTS, REPORT, GUIDE, ROADMAP | TC-1668,1673, TC-1740~1754, TC-1766~1768,1772, TC-1776,1777,1794,1796,1901,1908~1912,1925,1928~1930,1932~1934,1936,1949, TC-1950,1952~1957,1961,1963,1965,1966,1972,1974,1977,1989,1991,1995,2002 |
| REQ-061 | REQUIREMENTS, ROADMAP | TC-1669,1670,1920 |
| NFR-001,009 | EXECUTION, OPERATIONS | TC-17,18,23, TC-1941,1943,1946,1947 |
| NFR-002,003 | EXECUTION, API, OPERATIONS | TC-21,23,25,32, TC-1110~1121,1123,1126~1129, TC-1150~1169, TC-1944,1945 |
| NFR-004,005 | REPORT | TC-26, TC-1070~1085,1087,1088, TC-1751,1753,1754, [UI 성능](#고위험-시나리오) |
| NFR-006,007 | ARCHITECTURE, SECURITY | TC-02,15,22,31,32,170,171, TC-1086, TC-1122,1125, TC-1155,1163, TC-1550, TC-1584,1585, TC-1611~1613, TC-1618,1619, TC-1630~1633, TC-1638, TC-1942 |
| NFR-008,010 | REVIEW, EVALUATION | TC-11,12,24,33 |

주요 문서 열의 이름은 `docs/` 아래 같은 이름의 `.md` 파일이다. 이 표는 요구별 대표 시험이며, 나머지 연결은 영역별 표의 요구 열에 있다.

## 고위험 시나리오

**Lease partition:** A가 실행 중인 상태에서 controller 통신을 끊는다. agent가 마지막 갱신 뒤 안전 여유 안에 새 task를 멈추는지 확인한다. 종료 불확실한 test를 자동 중복 실행하지 않는지 확인한다. A의 이전 epoch 완료 요청은 거부되고 새 attempt 결과는 유지돼야 한다. 한 호스트에서는 로컬 TCP 프록시 차단·SIGSTOP·SIGKILL로 TC-251·TC-252이 실행한다.

**취소:** worker→shell→test→자식 프로세스 구조를 만든다. 정상 종료, 응답 없는 자식, agent crash, PID 재사용을 각각 시험한다. 종료된 process group/Job의 결과와 cleanup 상태를 검증하며 로그만 보고 성공 처리하지 않는다.

**소스 일관성:** 파일이 추가/삭제/수정되는 중 복사한다. 정상 안정 사본, 재시도 후 성공, source_unstable, 외부 링크 차단을 각각 확인한다. NFS 단순 복사가 원자적이라는 문구가 UI에 없어야 한다.

**UI 성능:** 큰 로그/다수 findings fixture에서 목록 페이지·검색·필터·키보드 이동을 시험한다. 정상 연결의 이벤트 반영 지연 목표를 측정하고 백엔드 처리 지연과 UI 지연을 구분한다. 결과는 OS·브라우저·데이터 크기와 함께 기록한다(NFR-004).

## 시험 실행 방법

[TC-1938](testing/analyzers.md)의 실제 도구 시험은 `CODEYE_TEST_CARGO`에 rustup 프록시를 거치지 않는 설치된 Cargo의 절대 경로를 설정하고 Linux에서 `go test -count=1 -run 'Test(RealNonMemberCrateIsNotClaimed|NestedApplicationUsesItsGeneratedLock)' ./internal/worker/analysis/rustpack ./internal/worker/testexec`로 실행한다. 시험이 만든 파일 레지스트리만 읽으며 인터넷을 쓰지 않는다.

[TC-1948](testing/execution.md)의 실제 unittest 실행은 Python 3과 네트워크를 격리할 수 있는 Linux에서 `go test -count=1 -v -run '^TestUnittestIncludesRootFailureNextToTestsDirectory$' ./internal/worker/testexec`로 확인한다. `go test -run '^$' -bench '^BenchmarkPythonModuleTestPlanning$' -benchmem ./internal/worker/testexec`는 모듈당 파일 98개를 가정한 실행 목록 작성 비용을 잰다. 파일 복사와 테스트 명령의 실행 시간은 제외한다.

[TC-1937](testing/execution.md)의 장시간 실행은 네트워크와 프로세스를 격리할 수 있는 Linux에서 `CODEYE_LONG_TESTS=1 go test -timeout=65m -count=1 -v -run '^TestGoPackagesKeepCompletedResults$' ./internal/worker/testexec`로 확인한다. 네 패키지를 각각 455초 이상 실행하고, 별도 묶음의 제한시간을 2초로 줄여 실제 중단과 정리를 검사한다. 기본 시험에서는 긴 네 패키지의 대기를 생략한다.

### 성능 측정

Linux에서 통합 시험과 같은 도구로 아래 명령을 하나씩 실행한다. 모두 임시 PostgreSQL을 만들고 지운다. 기존 서비스와 모델을 사용하지 않는다. 표준 출력은 JSON 배열이고 시간은 밀리초다. 시험 실패나 표본 누락은 실패로 처리한다.

```sh
python3 scripts/measure_performance.py verify --size 20
python3 scripts/measure_performance.py verify --size 4
python3 scripts/measure_performance.py backup --gib 1
python3 scripts/measure_performance.py backup --gib 10
python3 scripts/measure_performance.py backup --events --gib 1
python3 scripts/measure_performance.py backup --events --gib 10
python3 scripts/measure_performance.py api --pool 4
python3 scripts/measure_performance.py api --pool 12
python3 scripts/measure_performance.py contention --pool 4
python3 scripts/measure_performance.py contention --pool 4 --reverse
python3 scripts/measure_performance.py contention --pool 8 --writers 16
python3 scripts/measure_performance.py claims
python3 scripts/measure_performance.py stage-view --pool 12
python3 scripts/measure_performance.py cancel --cancel-count 1000
npm --prefix web run test:e2e -- measure.spec.ts
```

- 보고서 내보내기(TC-1571, TC-604~614)는 `go test ./internal/report -run '^$' -bench '^BenchmarkDistinctFindings$' -benchmem`으로도 잰다. 한 규칙에서 위치와 메시지가 다른 합성 진단 100·1,000·5,000건을 만든다. 준비를 마친 뒤 요약과 전체 각각에서 표시용 자료 구성과 Markdown·HTML 출력을 함께 잰다. 도구 실행 시간이나 실제로 발견한 문제 수에 넣지 않는다.
- 저장 보고서(TC-604~614)는 생성기 31의 예시에서 영향 문장을 키워 **합계** 500 MiB를 만든다. 하나에 20 MiB 또는 4 MiB다. 자료 준비를 뺀 확인 시간, 시험 프로세스의 CPU 시간과 누적 할당량(MiB), 준비 직후와 확인을 마친 뒤의 최대 RSS(MiB)를 구분한다. 두 RSS 값은 모두 프로세스 시작부터의 최고치다. 일반 보고서의 분포를 대표하지 않는다.
- 표가 많은 보고서(TC-1806)는 `GOMAXPROCS=2 go test -run '^$' -bench '^BenchmarkVerifyAnalysisReport$' -benchtime=32x -benchmem ./cmd/codeye`로 따로 잰다. 생성기 44의 단계 보고서 예시 하나를 매회 다시 열어 열두 가지로 내보내고 내용 정책까지 확인한다. DB 시간은 들어가지 않는다. 같은 입력과 도구로 리비전당 시간·할당 바이트·할당 횟수를 비교한다.
- 실행 등록·상태·이력 50건(TC-50, TC-99)은 클라이언트 1·4·8개로 각 조건의 첫 요청을 클라이언트마다 빼고 잰다. SSE는 작업 생성 응답부터 상태 수신까지다. 등록 경합은 한 프로젝트와 여덟 프로젝트에 80건씩 번갈아 보내며 반대 순서로도 잰다. 한 조건의 요청 수를 해당 묶음의 경과 시간 합으로 나눠 처리량을 구한다. 풀은 4·8·12로 비교한다. 마지막에는 한 키로 다시 보내 실행이 하나인지 검사한다. `--pool`을 4·8·12로 바꾸어 순서를 맞바꿔 측정한다. `--writers 16`에서는 클라이언트를 16개로 늘려 연결 12개도 다 쓸 수 있게 한다. `connections`는 그 묶음이 끝났을 때 열린 풀 연결 수다. 묶음마다 `poolMs`는 연결을 얻는 시간의 합이고 `cpuMs`는 로컬 HTTP 서버와 시험 클라이언트가 함께 쓴 CPU 시간이다. PostgreSQL은 별도 프로세스로 돈다. 요청 수로 나눠 비교한다. 실행 등록과 활성 실행 상태 조회의 DB 명령 수는 `claims`의 `enqueue`와 `active`에서 확인한다. 트랜잭션 시작과 끝을 포함한다. 측정용 기본값 4개로 이전판과 비교하고 서비스 기본 상한으로 잴 때는 `--pool 12`를 쓴다.
- `stage-view`(TC-98, TC-99, TC-1774)는 별도 DB에 다른 실행 5천 건의 합성 이벤트 77만 건을 넣고 진행 중인 한 실행의 작업을 23·115·506개로 늘린다. 작업은 워커 이벤트로 만들고 산출물 이벤트는 크기를 맞춘다. 조건마다 한 번 예열하고 100회씩 저장소 호출(`ms`)과 별도로 실행한 `EXPLAIN ANALYZE`의 SQL 시간(`sqlMs`), 공유 버퍼 적중(`hits`)·읽기(`reads`), 실행 계획에 나온 단계 인덱스 횟수(`indexScans`)를 남긴다. 입력 준비 시간은 제외한다. 실행 계획은 데이터와 DB 통계에 따라 달라진다.
- `claims`에서 실행 권한 갱신(`renew`, TC-62)은 트랜잭션 시작과 종료를 포함해 DB 명령 5개 이하다. 프로젝트와 실행 행을 순서대로 잠근 다음 시도 행을 잠근다. 갱신 문장에서 만료 시각을 확인한다.
- `claims`는 배정 뒤 실행 소유자가 이벤트를 읽을 때의 DB 명령 수도 검사한다(TC-99). 트랜잭션 시작과 종료를 포함해 새 이벤트가 있으면 4개, 마지막 순번까지 읽었으면 3개 이하다. 구성원은 현재 역할을 한 번 더 읽는다.
- 배정(TC-21, TC-73)은 노드가 읽을 수 없는 작업만 둔 대기열에서 후보 조회 횟수·행 수를 잰다. `miss`는 사용할 수 있는 소스 자체가 없는 노드, `mismatch`는 Git 호스트만 읽을 수 있는데 로컬 작업만 있는 경우다. 0·200·1,000·2,000개에서 한 번 예열하고 각각 11회 잰다. 후보가 하나라도 전송되거나 페이지를 두 번 이상 읽으면 실패다. 취소(TC-63)는 세 프로세스가 시작된 뒤 취소부터 실행기 반환까지 재고 모두 종료됐는지 확인한다.
- 웹은 빌드한 앱과 Chromium이 필요하다. 예시 응답으로 프로젝트 목록 첫 화면에서 가져온 모든 JS 파일을 더한다. 원본 650 KiB, gzip을 받는 브라우저의 전송량 180 KiB가 상한이다. 압축본이 없는 작은 파일은 두 합계에 모두 원본 크기를 쓴다. 점검 목록에서 입력부터 레이아웃 계산까지 5·200개, 200개와 접힌 삭제 항목 400개를 순서와 역순으로 각각 25번씩 잰다. 200개에서 p95 16 ms, 삭제 항목까지 있는 조건에서 25 ms 이내가 목표다. 출력에서 `MEASURE `로 시작하는 줄이 표본이다.
- 백업·복원(TC-32)은 임시 DB 두 개와 산출물 저장소를 쓴다. 먼저 작은 용량으로 확인한다. `--gib 10`은 16 MiB씩 내용 주소가 다른 파일 640개와 기존 보고서 등의 산출물 4개를 준비한다. 원본·백업·복원본과 DB를 위해 임시 디렉터리의 파일 시스템에 31 GiB 이상 여유를 둔다. 준비 시간은 빼고 백업(`backupMs`) 5분, 사전 검증을 포함한 복원(`restoreMs`) 10분 이내가 첫 목표다. `verifyMs`는 복원 시간에 포함된다. 복원된 산출물 수와 보고서 본문이 같고 이전 노드와 세션을 철회하고 실행 중인 시도를 차단해야 표본을 남긴다.
- 이벤트가 많은 DB(TC-32)는 `backup --events`로 따로 잰다. `stage-view`와 같은 합성 이력을 쓴다. `--gib 1`은 과거 실행 22,500건과 이벤트 3,465,000건, `--gib 10`은 그 열 배를 더한다. 진행 중인 실행과 게시된 보고서를 함께 백업한다. 1 GiB 시험은 임시 공간 6 GiB, 10 GiB 시험은 31 GiB 이상이 필요하다. 저장장치 부하가 크므로 운영 서비스와 떨어진 머신에서 한 조건씩 잰다. 이력 준비는 임시 DB의 기본 설정으로 전용 연결에서 실행한다. 이 연결을 닫은 뒤 [백업·복원](OPERATIONS.md#백업과-복원)의 실제 제한시간으로 잰다. 전체 시험 제한은 준비를 포함해 3시간이다.
  - `seedMs`는 이력 준비 시간, `slowestBatchMs`는 가장 오래 걸린 묶음의 입력 시간이다. `runs`와 `events`는 원래 있던 행을 포함한다. 원본 이벤트 표와 인덱스 크기는 `eventBytes`, 덤프는 `dumpBytes`, 산출물은 `bytes`다. 복원 뒤 마지막 묶음의 단계 상태와 행 수, 보고서 본문, 이전 실행의 차단을 검사한다.
  - `walCompression`은 새 복원 대상 DB의 쓰기 로그(WAL) 압축 설정이다. `clusterWalBytes`는 복원 전후 시험 클러스터의 WAL 기록 위치 차이다. 원본 DB의 백그라운드 작업도 포함될 수 있다.
  - 비교하려면 `backup --events`에 `--wal-zstd`를 붙여 새 복원 대상 DB에만 `wal_compression=zstd`를 설정한다. PostgreSQL에서 지원하지 않거나 적용되지 않으면 시험이 실패한다. [운영 환경에서 비교할 항목](OPERATIONS.md#복원-시간을-잴-때)을 함께 확인한다.
- 같은 머신에서 같은 도구 버전·CPU 한도(Go 기본 두 개)로 변경 전후를 잰다. 동시 작업과 메모리 압박이 다른 측정은 구분한다. p95는 오름차순 표본 수의 95%를 올림한 순위다. 정확도는 [평가](EVALUATION.md)에서 별도로 잰다.

**일반 부하에서 비교할 목표**다. 시간은 머신과 부하의 영향을 받으므로 시험 명령의 성공 여부와 나누어 기록한다.

| 조건 | 목표 |
|---|---|
| 저장 보고서 합계 500 MiB, 25개와 125개 | 각각 60초 이내, CPU 45초 이하, 누적 할당 10 GiB 이하, 최대 RSS는 각각 300 MiB와 120 MiB 이하. 확인 실패 0건 |
| 동시 요청 8개 | 등록 p95 150 ms 이하, 상태·이력은 각각 100 ms 이하. 활성 상태 조회는 DB 명령 7개 이하 |
| 같은 프로젝트에 동시 등록 8개 | 초당 60건 이상, p95 250 ms 이하 |
| 배정 불가 2,000건 | 중앙값 50 ms 이하, p95 100 ms 이하, 후보 전송 0건 |
| 취소 1,000회 | p95 200 ms 이하, 프로세스 잔존 0건 |
| 정상 연결에서 SSE | 작업 생성 응답부터 상태 수신까지 최대 2초. 브라우저에 표시되기까지는 이벤트를 기록한 시각부터 따로 잰다 |

### 장시간 실행과 저장 공간 부족

[운영 시험](testing/operations.md)의 TC-1941~1943은 Linux의 임시 설치와 별도 PostgreSQL을 쓴다. 위의 성능 측정 도구 외에 `pidfd`를 지원하는 커널과 Python, 네임스페이스를 열 수 있는 계정이 필요하다. 장시간 시험은 같은 디렉터리의 실제 Cargo, rustc, cargo-clippy를 쓴다.

```sh
python3 scripts/measure_performance.py disk-full
python3 -m unittest discover -s scripts -p test_native_operations.py -v
python3 scripts/soak_native.py --cargo "$(rustup which cargo)" > soak.jsonl
```

- `disk-full`은 전용 마운트 네임스페이스 안에 크기 2 MiB인 tmpfs를 만든다. 업로드 도중 실제 쓰기 실패를 확인하고 같은 ID로 재시도한다. 호스트의 빈 공간은 채우지 않는다.
- `soak_native.py`는 기본 86,400초 동안 120초 간격으로 하나씩 실행한다. 한 회차가 길어지면 끝나고 바로 다음 회차를 시작한다. 모델을 호출하지 않아 분석은 부분 완료일 수 있다. Cargo 검사·문서·Clippy·테스트의 성공과 통과한 테스트 한 건이 모두 필요하다. 실행 ID나 설정을 남기지 않고 표준 출력에 시작, 표본, 정상 종료 확인 후 집계를 한 줄씩 쓴다. 단위는 초와 KiB다.
- 유휴 상태를 먼저 기록하고 시도와 예약을 조회한다. 점검용 DB 연결은 최대 10초, 쿼리까지 15초다. 연결 끊김이나 시간 초과는 `db_probe_error`로 남기고 같은 조회만 최대 두 번 더 한다. 집계의 `probe_retries`는 점검 재시도 수다. 더 이상 확인할 수 없으면 중단한다. SQL 오류와 잘못된 결과는 다시 묻지 않는다.
- API 연결 실패나 502·503·504가 나오면 매번 `http_error`를 남긴다. 실행 등록과 상태 조회에 합계 600초를 쓴다. 등록 응답을 잃으면 같은 멱등 키와 본문으로 다시 요청한다. 실행 ID를 받으면 남은 시간에는 그 ID만 조회한다. 등록을 다시 확인하면 `enqueue_recovered`에 몇 번째 응답인지 기록한다. 요청당 제한은 10초 이내이고 대기는 1초씩 늘려 최대 5초다. 보고서 읽기는 같은 내용으로 최대 두 번 더 시도한다. 성공해도 해당 회차는 실패이고 `http_errors`에 오류 수가 남는다. 등록을 처음부터 다시 하거나 실패한 분석을 다시 실행하지 않는다.
- 등록 수와 시도 수는 각각 마친 회차 수와 같아야 한다. 회차 도중 등록·상태 확인이 끝내 실패하면 중단 직전의 등록·시도·정리·예약 개수를 `interrupted`에 남긴다. DB 점검도 실패하면 `database`가 `null`이다. 정지 명령의 응답을 받으면 `interrupted_cleanup`에서 정리 확인 여부, 원본 보존 여부와 남은 프로세스 수를 확인한다. 중단한 회차는 완료 표본에 넣지 않는다.
- 유휴 표본에 프로세스별 익명·파일 매핑 RSS(`anon_kib`, `file_kib`)와 호스트의 대기 비율(`pressure`)을 함께 남긴다. Linux가 제공하는 CPU some, 메모리·입출력 full의 10초와 60초 평균이며 읽을 수 없는 필드는 생략한다. 스왑과 함께 편차를 해석할 때 쓰며 RSS 합계의 수용 기준은 같다.
- `--seconds 360 --interval 60` 등으로 설치와 정리만 먼저 확인할 수 있다. 세 시간보다 짧은 표본에는 메모리 비교가 없다. 24시간 미만 실행은 그 길이로만 보고한다. 중단되면 마지막 집계가 없으며 정상 종료로 판정하지 않는다.

### Go 시험

```sh
go test ./...
```

- `go test -race -cover ./internal/agent`로 스냅샷 재사용과 사용 중인 캐시 보존을 확인한다(TC-585, TC-1947). 일반 시험의 에이전트는 모의 컨트롤러가 알린 실행 권한의 기한을 따른다. 만료 감시와 긴 작업의 갱신 시험에서는 양쪽에 같은 4초를 설정한다(TC-62, TC-1550). [만료 감시](EXECUTION.md#lease-watchdog)는 서버가 정한 시각 전에 프로세스가 끝났는지와 실제 정리 결과가 서버에 도착했는지를 따로 확인한다. 배정 직후 기록이 늦어져 안전하게 작업할 시간이 부족한 경우도 별도로 확인한다(TC-1946).
- `go test -cover ./internal/doctor ./internal/worker/executor`로 진단·실행기의 출력 검사도 커버리지를 켠 채 확인한다(TC-36, TC-56). 시험 바이너리를 다시 실행할 때는 보조 프로세스의 측정 자료를 시험용 임시 폴더에 따로 쓴다. 버전 문구와 표준 오류의 길이와 내용은 그대로 대조한다.
- 단위 시험은 외부 서비스 없이 실행된다. PostgreSQL이 필요한 저장·HTTP 통합 시험은 `CODEYE_TEST_DATABASE_URL`이 없으면 건너뛰며(skip, 실행 안 함) 통과로 세지 않는다. 격리된 시험용 DB URL을 직접 주거나 아래 `scripts/test_postgres.py`를 쓴다.
- Go toolchain은 시험 바이너리를 만든 것(`GOROOT/bin/go`)을 PATH 검색 없이 쓴다. `CODEYE_TEST_GO`로 바꿀 수 있다. `GOTOOLCHAIN=local`로 실행한다.
- 실도구 시험은 도구 경로 환경변수가 있을 때만 실행한다. 없으면 skip하고, 같은 판정 경로는 캡처한 실제 출력을 재생하는 시험이 검사한다.

| 변수 | 쓰는 시험 |
|---|---|
| `CODEYE_TEST_STATICCHECK`, `CODEYE_TEST_GOMODCACHE` | Staticcheck 실도구, 운영자 모듈 캐시 |
| `CODEYE_TEST_CPPCHECK`, `CODEYE_TEST_CLANG_TIDY` | C/C++ 팩 |
| `CODEYE_TEST_RUFF`, `CODEYE_TEST_MYPY`, `CODEYE_TEST_PYRIGHT`, `CODEYE_TEST_BANDIT` | Python 팩 |
| `CODEYE_TEST_NODE`, `CODEYE_TEST_ESLINT`, `CODEYE_TEST_TSC` | 공유 node toolchain probe, JS/TS 팩, pyright·jscpd |
| `CODEYE_TEST_JS_MODULES`, `CODEYE_TEST_CHROME` | Jest·Vitest·Playwright를 설치한 `node_modules`의 절대 경로다. Node와 npm은 PATH에서 찾는다. Chromium 실행 파일도 지정하면 Playwright가 격리된 loopback에서 연 시험 페이지를 실제로 읽는다(TC-279·1492). |
| `CODEYE_TEST_CARGO`, `CODEYE_TEST_CLIPPY`, `CODEYE_TEST_TOOLPATH` | Rust 팩(`CODEYE_TEST_TOOLPATH`에 링커 `cc`) |
| `CODEYE_TEST_JAVA`, `CODEYE_TEST_PMD`, `CODEYE_TEST_SPOTBUGS` | 설치한 Java 실행 파일과 분석기 JAR의 절대 경로(TC-277) |
| `CODEYE_TEST_JAVA_EXTERNAL_JAR` | 실제 Commons Lang 3.17.0 JAR로 Maven·Gradle 정적 클래스패스 연동 시험(TC-277) |
| `CODEYE_TEST_JAVA_CLASSPATH_CATALOG`, `CODEYE_TEST_COMMONS_TEXT`, `CODEYE_TEST_COMMONS_CSV` | 운영 노드 분석 경로의 공개 프로젝트 시험(TC-277). 카탈로그와 선택한 Apache Commons 1.13.0 체크아웃의 절대 경로를 지정한다. 카탈로그의 로컬 미러에 두 프로젝트가 선언한 컴파일 의존성을 준비한다. |
| `CODEYE_TEST_LIZARD`, `CODEYE_TEST_JSCPD`, `CODEYE_TEST_GITLEAKS` | 구조·중복·비밀값 팩. 시작 시 세 도구의 버전과 미설정 검사기를 함께 확인하려면 위의 `CODEYE_TEST_NODE`도 지정한다(TC-101). |
| `CODEYE_TEST_POSTGRES_DIR` | 격리 공간의 DB 시험(TC-1679, TC-1819)이 쓸 배포팩의 `postgres` 폴더 |
| `CODEYE_TEST_PG_BIN` | 백업·복원 시험의 `pg_dump` 위치(없으면 PATH) |
| `CODEYE_TEST_DEPS_NETWORK=1` | 공개 Go proxy와 PyPI에서 실제로 받는 의존성 시험(TC-199, TC-218). 네트워크가 필요하다 |
| `CODEYE_TEST_PYTHON` | 받은 트리를 읽는 실제 mypy 시험의 interpreter(TC-215) |
| `CODEYE_TEST_OPENCODE_BIN` | 실제 OpenCode를 쓰는 선택 실행 시험(`TestLive*`). 가짜 upstream은 시험이 직접 띄우고 유료 호출이 없다([모델 연결](REVIEW.md)) |

### 웹 시험

```sh
npm --prefix web ci
npm --prefix web test        # vitest 단위 시험
npm --prefix web run build   # tsc 검사와 정적 자산 빌드
```

Playwright 종단 시험(`web/e2e/`)은 `scripts/test_postgres.py`의 smoke가 실행한다. 예시 응답만 쓰는 화면 시험은 파일 안에서 시험을 나눠 `screens.spec.ts`는 세 묶음, `staged.spec.ts`는 두 묶음으로 돌린다. 묶음마다 워커는 최대 둘, 전체 제한시간은 90초다. 개별 시험 제한시간은 그대로이며 재시도하지 않는다. 어느 묶음이든 실패하면 전체 시험이 실패한다. 실제 서버와 데이터를 함께 쓰는 시험은 워커 하나로 실행한다.

`--web`이 `screens.spec.ts`와 `staged.spec.ts`(서버 없이 빌드한 앱과 예시 API 응답으로 연다)·`control.spec.ts`·`password.spec.ts`, `--nodes`와 `--web`을 함께 주면 `report.spec.ts`·`finding-actions.spec.ts`·`trend.spec.ts`, `--instance`가 `start.spec.ts`·`up.spec.ts`, `--web-service`가 `service.spec.ts`를 실행한다. 빌드된 `web/dist`와 `npx playwright install chromium`(web 디렉터리에서)이 필요하다.

### 문서·계약 검사

```sh
python3 -m pip install -r scripts/requirements.txt
python3 scripts/validate_bundle.py
```

문서 링크, JSON schema와 예시, 예시 계획의 DAG, 보고서 수치·근거 범위 참조, 지침 파일 참조, 요구사항 연결(요구사항 문서의 모든 REQ·NFR이 시험 행이나 추적표에 있고, 추적표에 자기 행이 있으며, 추적표가 정의되지 않은 요구를 적지 않는지. `REQ-001~003` 같은 범위는 그 사이의 모든 번호다)을 검사한다.

시험·요구·결정 번호가 겹치지 않는지, 결정 머리글과 추적표와 `docs/`의 문서 본문(봉인된 평가 결과 문서는 빼고)이 인용한 시험이 표에 있는지도 검사한다(`scripts/test_doc_ids.py`가 이 검사의 실패 입력을 시험한다). migration 번호의 중복·결번은 `migrations.Load`가 거부하고 `TestEmbeddedSetIsValid`가 지킨다. 보조 검사이며 제품 시험이 아니다.

### 통합 시험

```sh
python3 scripts/test_postgres.py --web --nodes --scheduler --instance --web-service
```

- 필요: PATH의 `initdb`·`postgres`·`psql`·`go`, `scripts/requirements.txt`의 Python 패키지(jsonschema 등). `--web`은 위 웹 빌드와 Chromium도 필요하다. 기존 DB 서비스를 쓰지 않고 loopback의 빈 포트에 임시 PostgreSQL을 만들고 끝나면 지운다.
- 기본 단계: `CODEYE_TEST_DATABASE_URL`을 준 `go test -race -count=1 -timeout=25m ./...`(package마다 25분), CLI 빌드, `codeye migrate` 두 번, `codeye doctor` schema 검증과 credential 비노출 확인. 모르는 선택지는 거부한다(오타로 smoke가 조용히 빠지지 않는다).
- `--go-shard 이름`: Go race 시험의 한 부분만 실행한다(CI가 부분마다 작업 하나를 쓴다).
  - 오래 걸리는 package(`internal/report` 두 부분)는 `go test -race -list .`가 내놓는 최상위 시험·fuzz·example 이름을 부분마다 걸리는 시간이 비슷하게 나눠(`SLOW_TESTS`의 측정 시간, 없는 이름은 1초로 센다. 시간은 나누는 데만 쓰고 이름이 빠지게 하지 않는다) `-run '^(이름|…)$'`로 고르고, 나머지 package는 모두 `packages` 부분이 실행한다.
  - 새 package는 따로 적지 않아도 `packages`에 들어간다. 이름이 하나도 없는 부분은 실패한다. `--list-go-shards`는 부분마다 package와 시험 이름을 JSON으로 출력한다.
- `--web`: 실제 `codeye serve`에 대한 브라우저 smoke(Playwright·Chromium).
- `--nodes`: 서로 다른 노드 신원 두 개의 Linux Native 수용 시험. `CODEYE_TEST_STATICCHECK`·`CODEYE_TEST_NODE`·`CODEYE_TEST_RUFF` 등 도구 변수가 있으면 실제 도구로도 실행하고, 없으면 해당 smoke를 SKIP으로 출력한다.
- `--scheduler`: 별도 DB에서 실제 controller·autoscaler와 `-tags codeye_fixture`로 빌드한 agent·worker(TC-71~75). fixture handler는 시험용이며 분석 결과가 아니다.
  - 저장소 시험은 조정 결과를 확정하기 전에 다른 DB 연결에서 상태를 갱신한다. 명령이 없을 때는 갱신이 진행되고 명령이 있을 때는 해당 노드가 잠겨 있다. 두 경우 모두 다른 controller는 그 pool을 건너뛴다(TC-71, TC-74).
- `--instance`: `codeye start`/`status`/`stop`, 백업·복원, 복원본 재시작(TC-125, TC-127, TC-32), 관리형 PostgreSQL의 `codeye up` 경로(TC-170~173, 웹 빌드가 있으면 TC-171의 Chromium 확인 포함), 경로·Git 주소 입력(TC-187, 웹 빌드가 있으면 TC-188의 Chromium 확인 포함, cargo가 있으면 빌드 스크립트 안내까지).
  - 관리형 cluster는 PATH의 PostgreSQL 프로그램으로 만든다. Linux 전용이며 모델 호출·다운로드가 없다.
- `--stages`: 정해 둔 도구 호출을 내는 가짜 upstream과 실제 OpenCode 2.x로 열세 단계를 끝까지 실행하고, 저장된 점검 목록과 앞 분석이 남긴 것으로 두 번 더 분석한다(TC-1717, TC-1739, TC-1902, TC-1913, TC-1924, TC-1925, TC-1930). 가짜 upstream이 받는 그림의 수를 줄여 가며 앱 단계와 그 한계를 본다(TC-1825, TC-1829). 유료 호출이 없다. OpenCode 2.x가 없으면 `SKIP`을 출력하고 마지막 줄이 건너뛴 것을 밝힌다. 격리 공간을 만들 수 없는 머신에서는 명령이 필요한 네 단계의 못 함을 확인하고 그렇게 적는다.
- `--stages-pull-request`: 같은 가짜 upstream과 OpenCode 2.x, 가짜 GitHub(`scripts/fake_github.py`)으로 pull request 둘을 열세 단계로 분석하고 댓글까지 확인한다(TC-1773). 유료 호출도 실제 GitHub으로 가는 요청도 없다. 건너뛰는 조건은 `--stages`와 같다.
- `--instance-model`: `codeye start`의 모델 설정과 웹에서 저장한 연결로 다시 분석하기(TC-184, TC-272). 실제 OpenCode(`~/.opencode/bin/opencode` 또는 `CODEYE_TEST_OPENCODE_BIN`)와 가짜 upstream을 쓰며 유료 호출이 없다. [시험한 판](REVIEW.md#opencode-어댑터-계약)에서는 미검증 안내가 없고 버전 응답만 2.99.0으로 바꾸면 안내가 남는지 확인한다. `CODEYE_SMOKE_REAL_MODEL_CREDENTIAL`에 0600 키 파일(`base_url` 없음)을 주면 그 키로 첫 부분(probe와 run 하나)만 실행한다(**실모델**, 비용 발생).
- `--web-service`: 여러 사용자의 한 서비스(TC-263). `codeye up`을 loopback 별칭(`127.0.0.2`)의 `--plain-http`와 자체 서명 TLS로 한 번씩 띄우고 Chromium 두 context(관리자와 다른 사용자)로 시작 화면·폴더 허용·GitHub 연결·관리 화면을 확인한다. 세 번째로 `--listen 0.0.0.0:PORT --plain-http`만으로 띄워 듣는 주소가 아닌 `127.0.0.2`로 로그인과 POST, 받지 않는 Host의 안내와 그 명령을 확인한다(TC-264). 가짜 GitHub(`scripts/fake_github.py`)를 쓰며 웹 빌드·Chromium·`openssl`이 필요하다. Linux 전용이다.
- `--multinode`: 별도 DB에서 한 호스트의 노드 신원 8개로 능력 배정·대기·노드 사망·분할·drain·에이전트 갱신(TC-250~254). 실제 go vet과 시험용 handler를 쓰고 `git`이 필요하다. ruff가 PATH에 없으면 "go 없는 노드"는 `--advertise-without-baseline`으로 띄운다. Linux 전용이며 6분 30초쯤 걸린다.
- `--ops-drill`: 운영 훈련 D1~D9(TC-255)와 실행 중 controller 종료·재시작(TC-1945). 자기 PostgreSQL cluster를 띄워 그것만 멈춘다(`pg_ctl` 필요). D1은 OpenCode가 없으면, D4는 ruff가 없으면 `NOT RUN`으로 기록한다. 약 27분(그중 D1이 13분) 걸려 CI에서는 실행하지 않는다.
- `--smokes-only`: Go 시험을 건너뛰고 고른 smoke만 다시 돌린다. 이때 마지막 줄은 저장 통합 시험을 실행했다고 주장하지 않는다.

### 그 밖의 보조 검사

```sh
python3 -m unittest discover -s fixtures/cleanup -p 'test_*.py' -v  # 합성 결함 전후
python3 -m unittest discover -s scripts -p test_offline_pack.py -v  # 배포팩 재현·검증·웹 외부 주소(TC-240·241)
python3 -m unittest discover -s scripts -p test_stage_labels.py -v  # 내용·경로의 단계·팩 세대 표시 검사와 허용 목록
python3 scripts/ci_coverage.py --go                                 # CI의 Linux 작업들이 모든 시험·smoke·검사를 한 번씩 고르는지
```

배포팩 전체 경로(TC-245, Linux, 수동):

```sh
python3 scripts/offline_pack.py build
python3 scripts/offline_smoke.py --pack .codeye/pack/codeye-VERSION-linux-amd64.tar.gz --postgres-bin-dir DIR
```

필요: `unshare`(비특권 user namespace), `strace`, `ip`, `openssl`, `git`, node와 npm, go와 그 모듈 캐시의 `github.com/google/uuid@v1.6.0`·`github.com/spf13/pflag@v1.0.6`(미러 내용을 이 캐시에서 복사한다), PostgreSQL 프로그램. OpenCode·pnpm·yarn·uv가 있으면 그 CA 확인도 한다. 모델 호출·외부 다운로드가 없다. `test_postgres.py`는 이 경로를 실행하지 않는다.

### CI가 실행하는 것

[`.github/workflows/verify.yml`](../.github/workflows/verify.yml)은 PR과 main push에서 아래 작업을 함께 실행한다. 모델 credential·모델 호출·배포가 없고 저장소 권한은 read-only다(A13). 여러 노드 작업을 뺀 Linux 작업은 모두 Go 1.27.4·Python 3.14.4·Node 24.18.0과 `scripts/requirements.txt`, PATH의 PostgreSQL 프로그램을 갖춘다(일부 Go 시험은 PATH의 node·npm·python3가 없으면 skip한다). 시간 상한은 작업의 `timeout-minutes`이며, 상한에 걸려 취소된 작업은 통과가 아니다.

| 작업 | 시간 상한 | 실행 내용 |
|---|---|---|
| Linux / Go race and database tests (`packages`, `report-1`·`report-2`) (ubuntu-24.04) | 부분마다 30분 | 부분마다 작업 하나. `scripts/test_postgres.py --go-shard 부분`: 임시 PostgreSQL을 준 Go race 시험의 그 부분, CLI 빌드, `codeye migrate` 두 번, `codeye doctor` schema 검증 |
| Linux / browser, node and service smokes (ubuntu-24.04) | 35분 | 웹 빌드, Playwright Chromium 설치, `scripts/test_postgres.py --smokes-only --web --nodes --instance --web-service`(`--nodes`의 브라우저 확인은 `--web`과 같이 돌 때만 실행된다) |
| Linux / scheduler smoke (ubuntu-24.04) | 20분 | `scripts/test_postgres.py --smokes-only --scheduler`(TC-71~75) |
| Linux / formatting, contracts and build (ubuntu-24.04) | 25분 | 웹 빌드(`test_offline_pack.py`의 화면 검사용), `gofmt`·`go vet`, `scripts/ci_coverage.py --go`(아래), scripts 단위 시험(`test_ci_coverage.py`, 배포팩 `test_offline_pack.py`, 표시 검사 `test_stage_labels.py`·`test_mode_names.py`, 번호 검사 `test_doc_ids.py` 포함), `validate_bundle.py`, cleanup fixture 시험, CLI 빌드 |
| Linux / several nodes on one host (ubuntu-24.04) | 15분 | `scripts/test_postgres.py --smokes-only --multinode`(TC-250~254). 6분쯤 걸린다. 러너에는 ruff가 없어 "go 없는 노드"를 `--advertise-without-baseline`으로 띄운다. IPv6 loopback이 없으면 IPv4 loopback(`127.0.0.1`·`127.0.0.2`)으로 바꿔 실행한다 |
| Windows / Go unit tests (windows-2025) | 25분 | `go test -count=1 -v ./...`, `go vet`, CLI 빌드만. DB 통합·smoke·실도구 시험은 없다 |
| Web / tests and build (ubuntu-24.04) | 10분 | `npm ci`, `npm test`, `npm run build`, 빌드한 화면의 외부 주소 검사(`offline_pack.py check-web web/dist`) |

Linux 검증을 여러 작업으로 나눴으므로 `scripts/ci_coverage.py`가 그 합이 전체와 같은지 검사한다. workflow를 읽어 matrix 값을 채운 뒤 다음 중 하나라도 어기면 실패한다.

- Go race 시험의 모든 부분(`go_shard_names`)과 `test_postgres.py`의 모든 smoke(`SMOKES`)를 Linux 작업 하나가 정확히 한 번 고른다.
- `scripts/test_*.py`(실행기인 `test_postgres.py`는 빼고)와 `fixtures/cleanup/test_*.py`는 unittest 줄 하나가 정확히 한 번 실행한다. `scripts/*_smoke.py`는 `SMOKES`의 모듈이다.
- `gofmt`·`go vet`·`validate_bundle.py`·CLI 빌드·이 검사 자신은 Linux 작업에서 정확히 한 번 돈다.
- 브라우저 smoke 앞에는 웹 빌드와 Chromium 설치가 있고, `--nodes`는 `--web`과 같이 돈다.
- matrix 작업은 `fail-fast: false`이고 `continue-on-error`가 없으며, 센 일을 하는 작업·단계에 조건(`if:`)이 없고, 그 줄은 `|| true` 같은 덧붙임 없이 그대로 돈다.
- CI에서 돌리지 않는 것(`--ops-drill`, `--instance-model`, `--stages`, `--stages-pull-request`, `test_opencode_policy.py`, `offline_smoke.py`)은 `CI_NOT_RUN`에 이유와 함께 적혀 있고, 거기 적힌 것을 CI가 고르면 그것도 실패다.
- `--go`는 `go list ./...`의 package마다 정확히 한 부분에 들고, 나눈 package의 `go test -race -list` 이름이 부분들에 빠짐없이 한 번씩 드는지도 확인한다.

새 smoke나 scripts 시험 파일을 더하면 CI 작업에 넣거나 이유를 적기 전까지 이 검사가 실패한다. `scripts/test_ci_coverage.py`가 부분·smoke·시험 파일·명령을 빼거나 겹치게 한 workflow를 이 검사가 잡는지 시험한다. 이 검사는 무엇을 고르는지를 본다. 고른 시험의 skip은 각 작업 로그의 SKIP 줄과 마지막 PASS 줄로 본다.

번들 빌드와 설치 확인은 별도 워크플로다. [`postgres-bundle.yml`](../.github/workflows/postgres-bundle.yml)(TC-1044)은 번들을 만들어 증명하고 수동 실행의 `publish`로 사전 릴리스를 만들며, [`install.yml`](../.github/workflows/install.yml)(TC-1045)은 게시한 번들로 만든 팩을 설치해 본다. 이 둘은 `verify.yml`이 아니라서 `ci_coverage.py`가 보지 않는다. `scripts/test_install_check.py`(TC-1043)는 verify의 문서·계약 작업이 실행한다.

CI 러너에는 go vet 말고 분석 도구가 없어 실도구 시험은 skip되고 재생 시험만 돈다.

### 공개 배포판 설치와 업그레이드

TC-170~173의 첫 실행·재시작과 TC-240·245의 배포팩 검증은 실제 릴리스 파일에서도 확인한다.

1. 공개 릴리스에서 각 CPU용 압축 파일과 같은 이름의 `.sha256`을 새 디렉터리에 내려받는다. `sha256sum -c <파일>.sha256`으로 전송을 확인하고 `python3 scripts/offline_pack.py verify <파일>.tar.gz`로 내부 목록과 파일 해시를 검증한다.
2. 해당 CPU에서 압축을 풀고 `./codeye version --json`의 버전·커밋을 릴리스 태그와 대조한다. 새 환경에서 `./codeye up`으로 시작해 브라우저 접속, 프로젝트 분석, 게시된 보고서 조회를 확인한다. 에뮬레이터에서 확인한 범위와 실제 호스트에서 확인한 범위를 구분해 기록한다.
3. 이전 공개 배포판으로 프로젝트와 보고서를 만든 뒤 새 배포판의 `./codeye upgrade`로 올린다([배포판 업그레이드](OPERATIONS.md#배포판-업그레이드)). 기존 보고서의 같은 리비전을 같은 옵션으로 JSON 내보냈을 때 바이트가 같은지 비교하고, 같은 프로젝트에서 새 분석과 HTML 내보내기가 되는지 확인한다.

## 보조 검증과 제품 시험의 차이

`scripts/validate_bundle.py`는 문서 링크·schema·예시·계획 DAG·보고서 수치·범위 참조를 검사한다. `fixtures/cleanup/test_cleanup.py`는 합성 결함 전후를 검사한다. 이들의 성공을 TC 전체 통과나 실제 분석 성능 확보로 보고하지 않는다. scripted caller나 fixture handler의 결과는 플랫폼 경로의 근거이지 지침 품질이나 분석 정확도의 근거가 아니다. 코드 시험 결과와 제품 분석 정확도 평가는 별도 결과로 보고한다([평가](EVALUATION.md)).
