# 실행의 결정

소스를 받는 법, 도구와 프로젝트의 테스트를 실행하는 법, 예약 분석을 건너뛰는 때, 서버와 노드의 통신을 어떻게, 왜 정했는지 적는다. 번호로 찾으려면 [번호 찾아보기](../DECISIONS.md#번호-찾아보기)를 쓴다.

**차례**: [소스와 실행](#소스와-실행) · [노드 프로토콜](#노드-프로토콜)

## 소스와 실행

**A16 — 소스 보존 경계.** (기록 2026-11-18) source root는 열린 디렉터리 핸들에서 하위 경로를 해석하고 플랫폼 data root는 승인 source root 전체의 밖에 둔다. Git은 승인 HTTPS 또는 명시적 local root에서 plumbing 명령으로만 객체를 읽는다. 스냅샷 입력 digest는 `manifest.json` 전체 bytes의 hash로 정한다.

- 근거:
  - 경로 검증은 친절한 오류용일 뿐이어서 실제 열기를 같은 핸들 안에서 다시 한다. 검증 뒤의 symlink 교체도 root 밖으로 나가지 못한다.
  - digest가 limitations·시각·branch까지 묶으므로 보존한 스냅샷의 재시도는 원본을 다시 확보하지 않고 같은 digest를 유지한다.
- 한계:
  - fetch 용량 감시는 polling 기반 soft limit이다. timeout·취소·용량 중지는 정리 완료를 확정하지 않고 `recovery_required`로 격리한다.
  - 노드별 private Git credential·CA profile과 스냅샷의 노드 간 이동은 없다.
- 자세한 동작: [아키텍처](../ARCHITECTURE.md#소스-확보와-스냅샷)

**A17 — 종료 관측과 실행 경계.** (기록 2026-11-18) NativeExecutor는 argv·cwd·env로 실행하고, 실행 결과(outcome)와 정리(cleanup) 결과를 따로 기록한다. 정리를 확인하지 못하면 `uncertain`으로 남긴다.

- 근거:
  - Linux는 leader PID를 reap하기 전까지 유지해 group 신호의 PID 재사용 위험을 줄인다. `/proc` 관측이 실패해도 알려진 group은 종료하되 정리는 `uncertain`이다.
  - Windows는 suspended로 만들고 Job에 연결한 뒤 resume하므로 Job 밖에서 자식이 생기지 않는다.
  - `OnStarted`는 제한시간이 적용되는 사후 알림이다. callback 실패가 이미 실행된 코드의 부재를 뜻하지 않으므로 워커는 job을 넘기기 전에 journal에 적는다.
- 한계:
  - 경로 검증과 env 제거는 OS sandbox가 아니다. CPU·메모리 한도는 advisory다.
  - session·group을 떠난 자손은 신호를 보내지 않고 생존만 본다. 그 관측은 reap 뒤 짧은 창 안에서 한다(A138).
- 자세한 동작: [실행](../EXECUTION.md#native-실행기)

**A138 — 떨어져 나간 자손의 생존은 reap 뒤 1초 창 안에서 다시 보고 판정한다(A17을 다듬는다).** (기록 2026-12-12) REQ-022, NFR-003과 TC-1172·TC-1173에 대해 다음을 확정한다.

- 정한 것:
  - 탈출 후보의 생존은 `terminate`가 아니라 reap 뒤(`afterReap`)에서 본다.
  - group probe와 같은 1초 창 안에서 group이 비고 모든 후보가 끝나면 `confirmed`다. 창이 끝날 때 살아 있는 후보가 있으면 `escaped_descendant_alive`다.
  - 후보가 없으면 group이 비는 즉시 끝나 기다림이 늘지 않는다. 주 프로세스를 reap하지 못한 실행은 이 판정 없이 `uncertain`이다.
  - 창은 새 설정을 만들지 않고 group probe의 1초를 함께 쓴다. 길이는 A271이 60초로 바꿨다. 더 늦게 끝나는 자손은 여전히 `uncertain`이고, 그런 경우가 까닭과 함께 관측되면 창을 다시 정한다.
- 이유:
  - 모든 작업을 마친 실행이 정상 종료한 모델 호출 프로세스 하나의 정리 `uncertain` 때문에 보고서 없이 `recovery_required`로 끝난 일이 있었다. 실행기가 까닭을 버려 원인은 남지 않았다. A139가 그 까닭을 남긴다.
  - 주 프로세스가 정상 종료한 뒤 group에 남은 구성원의 자식이 setsid로 떨어져 나가 있으면, 실행기는 그 자식을 탈출 후보로 기록하고 구성원이 죽은 직후 한 번만 생존을 봤다.
  - 부모가 죽은 것을 알아차리고 0.3초 뒤 스스로 끝나는 자식도 그 순간에는 살아 있어 `escaped_descendant_alive`였다.
  - 주 프로세스의 직접 자식은 주 프로세스가 끝나는 순간 부모가 바뀌어 탈출 후보로 잡히지 않는다. 정상 종료한 실행에서 이 까닭이 나오려면 이런 구성원이 있어야 한다.
  - 보장은 약해지지 않는다. 관측은 여전히 "살아 남은 자손을 보지 못했다"이고, 짧게 기다린 뒤에 할 뿐이다.
  - 후보는 PID와 starttime으로 확인하고, 읽을 수 없는 후보는 살아 있는 것으로 센다. 떨어져 나간 프로세스에는 신호를 보내지 않는다. 다른 session의 프로세스를 죽이지 않기 위해서다.
  - 출력 pipe를 쥔 경우(`output_pipe_held_open`, 3초)와 `/proc` 조사 실패(`proc_scan_failed`)는 그대로 `uncertain`이다.
- 기각한 대안:
  - 탈출 후보에게 신호 보내기: A17의 경계를 넘는다.
  - 창을 설정으로 열기: 근거 없는 조절 값을 늘린다.
- 자세한 동작: [Linux 프로세스 종료](../EXECUTION.md#linux-프로세스-종료)

**A271 — 프로그램이 끝나기를 60초까지 기다린 뒤에 정리를 확인하지 못했다고 판정한다(A138을 다듬는다).** (기록 2026-12-24) REQ-022, NFR-003과 TC-1172·TC-1173에 대해 다음을 확정한다.

- 정한 것:
  - A138의 창은 60초다. 전에는 1초였다. 강제 종료한 뒤 격리 단위가 비기를 기다리는 시간도 60초다. 전에는 10초였다.
  - 모두 끝나면 바로 판정하는 것과, 창이 끝날 때 살아 있는 자손을 `uncertain`으로 두는 것은 A138 그대로다. 평소의 기다림은 늘지 않는다.
- 이유:
  - 메모리가 모자란 컴퓨터에서 모델 프로그램의 떨어져 나간 자손이 1초 안에 끝나지 못했다. 까닭은 `escaped_descendant_alive`였고, 분석의 남은 네 단계가 시작하지 않았다.
  - 여기서 `uncertain`이 되면 몇 시간짜리 분석이 거기서 끝난다. 1분을 더 기다리는 값이 훨씬 작다.
- 기각한 대안: 자손에게 신호를 보내는 것과 창을 설정으로 여는 것은 A138과 같은 이유로 하지 않는다.
- 자세한 동작: [Linux 프로세스 종료](../EXECUTION.md#linux-프로세스-종료)

**A89 — 한 attempt 안의 읽기 전용 분석기는 분석기 슬롯 안에서 함께 실행하고, 그 밖의 task는 계획 위치에서 혼자 실행한다.** (기록 2026-12-02) REQ-018, NFR-009와 TC-440~443에 대해 분석기 서술의 `Slots`가 1 이상인 task만 계획에서 이어진 구간 안에서 함께 실행하고, 구간 뒤에 작업 사본을 한 번 되돌린다.

- 근거:
  - run 시간은 task 시간의 합이고, 정적 분석 task가 대부분이며 그중 Go 셋(go vet, Staticcheck, errcheck)이 약 6할이다. 노드·워커 사이의 병렬은 이미 있어 바꾸지 않는다.
  - 결과가 순차 실행과 같다. task마다 기록·산출물·상태·사유를 따로 남기고 보고서는 계획 순서와 ID로 정렬하므로 완료 순서가 들어가지 않는다. 함께 실행해서 생기는 설명되지 않는 차이가 있는 분석기는 `Slots` 0이다.
  - 구간 안에서 task마다 되돌리면 형제가 읽는 파일을 지우거나 다시 쓸 수 있고 한계가 먼저 끝난 task에 붙는다. 그래서 구간이 끝난 뒤 한 번 되돌린다.
  - 기본 슬롯 수는 CPU ÷ 워커 수를 1~4로 자른 값이라 워커가 모두 바빠도 슬롯 합이 CPU 수를 넘지 않는다. CPU 수는 컨테이너 할당량을 따르는 Go의 `GOMAXPROCS`다. 값은 에이전트 설정이고 프로세스 전역 상태가 아니다.
- 대안:
  - 쓰는 task를 구간 끝으로 옮기는 안은 버렸다. 되돌리기가 남기는 데이터 디렉터리로 뒤 task가 보는 사본이 달라질 수 있어 순차 실행과 같다고 보장하지 못한다.
  - Rust 셋(저장소 코드를 실행하고 `Cargo.lock`을 사본에 둔다)과 Opengrep(규칙별 제한시간에 걸린 규칙을 조용히 버려 CPU 경쟁이 발견을 바꾼다)은 `Slots` 0으로 두었다.
  - 메모리 무게, cgroup으로 거는 OS 한도, 노드 전체 슬롯 semaphore는 만들지 않았다.
- 한계:
  - 이득은 구간 안의 가장 긴 task(이 표본에서는 Staticcheck)와 슬롯 수에 묶인다. 메모리는 세지 않는다.
  - 제한시간은 벽시계이므로 함께 도는 도구 때문에 제한에 걸릴 수 있고, 그때는 숨지 않고 `timed_out`이다.
  - 등급이 틀려 작업 사본이 바뀌면 구간의 모든 task에 한계가 붙고 어느 task인지는 가리지 못한다.
  - Go 셋의 중복 타입 검사는 이 결정이 아니라 A105의 Go 빌드 캐시가 줄인다.
- 자세한 동작: [실행](../EXECUTION.md#분석기-동시-실행), 등급 표는 [분석기](../ANALYZERS.md#동시-실행-등급)

**A97 — 소스·도구·설정이 직전 분석과 같은 예약 실행은 분석하지 않고 `skipped`로 끝낸다.** (기록 2026-12-03) REQ-044와 TC-490~497에 대해 비교 키(`inputs_digest`)가 같고 기준 run이 믿을 만하면 분석하지 않고, 기준 run을 가리키는 새 종료 상태 `skipped`로 끝낸다. 수동 실행·다시 시도·PR·webhook 실행은 생략하지 않는다. 열세 단계의 상태를 어떻게 보는지는 A244가 정한다.

- 근거:
  - 같은 입력의 분석은 같은 정적 분석 결과를 다시 만들고 모델 검토 비용만 더 쓴다. 그래서 서비스 설정 `schedule_skip_unchanged`의 기본은 켬이다.
  - 소스 내용 digest는 스냅샷 manifest의 digest가 아니라 요청·고정 시각을 뺀 canonical JSON의 digest다. manifest digest는 시각을 담아 확보마다 다르다.
  - 키는 기록된 구조화 사실의 SHA-256이다. 사람의 판정은 넣지 않는다. 판정은 보고서를 다시 만들지 않고 현재 판정으로 적용되므로, 넣으면 판정 하나가 다음 예약 실행 전체를 다시 돌린다.
  - 결정은 워커가 소스를 확보한 뒤 controller가 run 잠금과 lease fencing 아래 한 번 정하고 attempt 행에 저장한다. 재전송과 controller 재시작 뒤에도 같은 결정이므로 같은 occurrence가 두 번 실행되거나 두 번 생략되지 않는다. occurrence 상태에 새 값을 넣지 않은 것은 occurrence가 결정 뒤 불변이고 run이 이미 있기 때문이다.
  - 기준은 같은 예약이 만든 앞선 run 중 생략되지 않은 가장 최근 run 하나이고, 허용 목록에 이름이 있는 사유만 다시 나온다고 본다(기본 거부). 덜 생략하는 어긋남은 분석을 한 번 더 할 뿐이지만 잘못된 생략은 오래된 결과를 이 입력의 결과로 보인다.
  - 최대 나이(`schedule_skip_max_age_hours`, 기본 168시간)는 키에 들어가지 않는 바깥 입력(원격 의존성 저장소, 공급자 쪽 모델)이 바뀌었을 수 있는 기간을 한정한다.
  - 분석한 run도 생략하지 않은 이유의 코드(`inputs_reason`)를 남긴다. 이 기록이 없으면 예약이 왜 계속 분석하는지 알 수 없다.
- 대안:
  - 사유 이름 규칙(`_unavailable`·`_unreachable`로 끝나지 않는 `unsupported`·`skipped_policy` 사유는 다시 나온다고 봄)은 시간 초과·예산·상한 같은 일시적 사유를 이름만으로 거르지 못해 버렸다.
  - 내려받기 캐시의 내용은 키에 넣지 않고 경로만 넣는다. 캐시에 없던 것은 반복되지 않는 빈칸으로 끝나 기준이 되지 않는다.
  - 끄려면(같은 입력의 모델 검토를 매번 받고 싶을 때) 예약의 `skip_unchanged: false`나 서비스 설정으로 끈다.
- 한계:
  - 실행 파일을 같은 크기·같은 수정 시각으로 바꾸면 알아차리지 못한다(도구 버전은 시작 때 확인한 값이다).
  - 도구 경로·수정 시각이 키에 있어 다른 노드에 배정된 연이은 실행은 보통 생략하지 않는다.
  - `dependency_unavailable`은 실패 task로 끝나므로 의존성 받기 없이 분석해 이 사유가 나오는 프로젝트는 생략되지 않는다(Go는 A112가 닫는다).
  - 키에 없는 바깥 입력은 최대 나이로만 한정한다. 모델 검토는 같은 입력에서도 결과가 달라질 수 있고, 생략은 그 차이를 다시 뽑지 않겠다는 선택이다.
  - hello·job·모델 설정에 새 필드가 생기면 키에 넣을지 뺄지 정해야 시험이 통과한다.
  - 이전 클라이언트가 모르는 종료 상태 값이 하나 늘었다.
  - Go 빌드 캐시는 키에 넣지 않는다(A105).
- 자세한 동작: [실행](../EXECUTION.md#입력이-같은-예약-실행의-생략)

**A112 — 의존성을 받지 않는 노드에서 Go 모듈 캐시에 없는 모듈은 노드의 성질로 보고 `unsupported`(`go_modules_not_cached`)로 끝내며, 그 판단의 근거인 프로젝트 몫의 캐시 상태를 분석 환경 digest에 넣는다.** (기록 2026-12-04) REQ-044, REQ-014와 TC-731·732에 대해 A97의 한계 "`dependency_unavailable`은 실패 task로 끝나므로 생략되지 않는다"를 Go에 한해 닫는다.

- 근거:
  - go vet·Staticcheck·errcheck는 `GOPROXY=off`·`-mod=readonly`·`GOSUMDB=off`로 실행하므로 읽는 모듈 버전은 `go.sum`이 가리키는 것뿐이다. 받기를 끈 노드의 결과는 소스, 도구 체인, `go.sum`이 가리키는 버전의 캐시 유무로 정해진다. 앞의 둘은 이미 키에 있고 셋째를 오프라인 모듈 사실로 더한다.
  - 캐시 전체가 아니라 프로젝트가 가리키는 모듈의 사실만 넣는다. 자동으로 찾은 캐시는 사용자의 실제 `GOMODCACHE`라서 전체를 넣으면 다른 프로젝트의 `go get` 하나가 모든 프로젝트의 생략을 막는다.
  - 미지원으로 바꾸는 조건은 기록된 사실과 go의 오류 출력이 함께 설명할 때만이다. 둘 중 하나만 보면 같은 이름이 다음 실행에서 캐시에 생겼는지 모르거나, 사실이 놓친 원인의 실패를 미지원으로 바꾼다.
  - 받기를 켠 job의 모듈 없음, 시간 초과, 비정상 종료, 설명되지 않는 모듈 오류는 그대로 `failed`이고 `internal/skipbasis`는 `dependency_unavailable`을 계속 거부한다. 새 사유 `go_modules_not_cached`만 허용 목록(`offline_modules`)에 넣었다.
- 대안:
  - 사유는 그대로 두고 상태만 `unsupported`로 바꾸는 안은 받기를 켠 실패와 같은 코드를 쓰게 되어 허용 목록이 둘을 가리지 못해 버렸다.
  - 노드의 모듈 캐시 전체 목록을 키에 넣는 안은 위 이유로 버렸다.
  - 다른 언어는 이 결정에 넣지 않았다. cargo의 오프라인 crate 없음, tsc·type-aware ESLint의 `node_modules` 없음은 A252가 정한다.
- 한계:
  - 캐시 파일의 내용은 첫 byte를 읽을 수 있는지 말고는 보지 않는다. 같은 이름으로 손상된 파일은 `verifying module` 실패나 이름 없는 오류가 되어 기준이 되지 않는다.
  - 사실은 쓸 수 있는 파일의 존재만 담으므로 크기·내용이 같은 채 바뀐 캐시는 알아차리지 못하고, 최대 나이가 이를 한정한다.
  - 기존 테스트 실행(`with-tests`)의 Go 테스트는 이 판단을 하지 않는다.
- 자세한 동작: [분석기](../analyzers/dependencies.md#받기를-끈-노드의-없는-모듈), 키의 구성은 [실행](../EXECUTION.md#입력이-같은-예약-실행의-생략)

**A252 — 의존성을 받지 않는 job에서 Rust, tsc, type-aware ESLint에 없는 패키지는 `unsupported`(`dependency_download_disabled`)로 끝낸다.** (기록 2026-12-23) REQ-044, REQ-013과 TC-1852에 대해 A112가 Go에 한해 닫은 한계를 나머지 언어에서도 닫는다.

- 근거:
  - 이 도구들은 받기를 끈 job에서 노드 쪽 의존성을 읽지 않는다. cargo는 빈 scratch `CARGO_HOME`을, tsc와 ESLint는 스냅샷에 없는 `node_modules`를 본다. 결과는 소스와 도구로 정해지고 둘은 이미 생략 키에 있다. Go처럼 캐시 상태를 키에 더할 것이 없다.
  - 받기를 켠 실패(다시 하면 될 수 있다)와 다른 코드를 쓴다. 허용 목록은 새 코드만 받고 `dependency_unavailable`은 계속 거부한다.
  - 판정은 도구의 오류가 모두 이 원인일 때만이다. cargo 1.99의 문장은 찾은 곳을 말한다(`location searched: crates.io index`, `` `<이름>` index``, `you are in the offline mode (--offline)`). 경로와 vendor 디렉터리는 받기와 상관없으므로 실패로 남는다.
  - 저장소 안의 파일을 찾지 못한 import로 끝난 tsc·ESLint는 받기를 켜도 풀리지 않으므로 바꾸지 않는다.
- 대안: 사유를 `go_modules_not_cached`와 합치는 안은 두 코드의 조건(캐시 사실이 키에 있음)이 달라 버렸다.
- 한계: cargo가 문장을 바꾸면 전처럼 실패로 끝난다.
- 자세한 동작: [분석기](../analyzers/dependencies.md#받기를-끈-노드의-없는-모듈)

**A114 — 저장소 설정 파일 `.codeye.yml`은 그 프로젝트의 분석을 좁히기만 하고, 효과는 모두 구조화 데이터로 보고서에 남으며, PR 실행은 base의 설정을 쓴다.** (기록 2026-12-04) REQ-051과 TC-760~768, TC-770~777, TC-779, TC-780에 대해 저장소 루트의 `.codeye.yml` 하나가 `exclude`·`include`·`disable_rules`로 분석을 좁히게 한다. [아키텍처](../ARCHITECTURE.md#기본-제외-정책)가 설계 계약으로 남긴 "생성 헤더·vendored code 같은 예외를 사용자가 추가하는 기능"의 답이다.

- 근거:
  - 키는 넷(`version`·`exclude`·`include`·`disable_rules`)뿐이다. 도구·명령·모델·예산·네트워크·비밀정보 분석처럼 플랫폼 권한이나 실행되는 것을 바꾸는 키는 두지 않았다. 심각도 바꾸기와 경로별 규칙은 발견을 숨기지 않고 다르게 보이게 하는 기능이라 효과를 수로 말하기 어려워 뺐다.
  - 제외와 끄기는 입력이 아니라 분류다. 파일은 작업 사본에 그대로 있으므로 `build.rs`를 숨기면 저장소 코드 실행 선언이 빠지고 `vendor/`를 숨기면 받을 필요 없던 의존성을 받는 등, 좁히는 파일이 실행을 넓힐 수 있다. 그래서 도구는 같은 입력으로 돌고 보고서 생성기가 출력 쪽에서 거른다.
  - 제외한 파일은 "분석하고 깨끗함"이 아니라 "분석하지 않음"이다. 수는 생성기가 스냅샷 manifest와 관찰에서 다시 세고, 기록이 어긋나면 result manifest를 `repository_settings_mismatch`로 거절한다.
  - 비밀정보 분석은 설정 밖이다. 끌 수 없고 제외 경로도 검사하며, 비밀정보로 모델 입력에서 뺀 파일은 그대로 빠진다.
  - PR 실행은 head가 아니라 base 커밋의 파일을 쓴다. base는 지금 대상 브랜치가 받아들인 설정이고, merge base를 찾지 못해도(A109의 `merge_base_not_found`) 읽을 수 있다.
  - 순서는 프로젝트 스위치(`analysis.ignore_repository_settings`) → run 요청 범위 → 파일이다. 파일은 스위치와 요청을 넓히지 못한다.
  - 설정이 적용되지 않으면 모델 요청은 설정이 없을 때와 바이트까지 같다. 모델에게 제외 사실을 말하지 않는다.
- 대안:
  - head의 파일을 쓰는 안은 PR이 자기 변경 파일을 제외해 검토를 피할 수 있어 버렸다.
  - 제외 파일을 manifest에서 지워 넘기는 안은 위 이유(실행을 넓힘)로 버렸다.
  - `gopkg.in/yaml.v3`는 alias 확장·tag·merge key를 끄는 설정이 없어 같은 거절 규칙을 다시 짜야 하고 의존성이 하나 늘어, 쓰는 문법만 직접 해석한다.
  - 비용 한도 없는 glob은 사용자 저장소가 controller CPU를 몇 분씩 쓰게 할 수 있어 버렸다.
  - 모든 run의 result manifest에 늘 기록을 싣는 안은 이전 controller가 그 manifest를 거절하게 해 버렸다. controller가 알리는 표지(`job.repository_settings`)가 있을 때만 워커가 읽고 기록한다.
- 한계:
  - `exclude`는 도구 실행 시간을 줄이지 않는다. 기존 테스트는 `exclude`의 영향을 받지 않는다. 문서 탐색의 산출물과 PR의 변경 계산은 제외한 파일도 담는다. 단계에 주는 문서 목록과 바뀐 파일 목록에서는 뺀다. 문제가 PR의 변경 안인지는 제외한 파일까지 보고 가른다. 비밀정보 검사가 제외 경로도 보기 때문이다.
  - `disable_rules`의 분석기 이름이 틀리면 거절로 알리지만, 그 도구에 없는 규칙 ID는 따로 알리지 않는다. 제품은 대부분의 도구에서 어떤 규칙이 있는지 모르고, 규칙은 도구의 판마다 다르다. 보고서의 규칙별 뺀 진단 수가 0으로 남는다.
  - PR이 지운 줄의 merge base 비밀정보 검사(A116)는 설정을 보지 않는다. 노드는 기준 커밋의 설정을 그 검사보다 먼저 읽는다.
  - 도구별 처리 파일 수(`coverage.tools[].processed_files`)는 도구가 읽은 대로 제외 파일을 세고 머리 수 `tool_processed_files`만 뺀다. 분석기가 처리 경로를 남기지 않으면 그 수는 미상이다.
  - 규칙 ID가 실제 도구에 있는지는 확인하지 않는다(숨긴 수 0으로 보인다).
  - 지원하지 않는 YAML 문법은 파일 전체를 거절한다.
  - 보고서 생성기 34는 모든 리비전에 `repository_settings` 절을 쓰므로 되돌린 실행 파일은 그 리비전을 열지 못한다(다시 올리면 열린다). 스위치를 저장한 프로젝트는 되돌리기 전에 스위치를 끄고 다시 저장한다([운영](../OPERATIONS.md)).
- 자세한 동작: [실행](../EXECUTION.md#저장소-설정-파일-해석과-적용), 보고서의 기록과 비교는 [보고서](../REPORT.md#저장소-설정), 사용자 안내는 [사용 안내서](../GUIDE.md#저장소-설정-파일codeyeyml)

**A109 — PR 실행의 변경은 노드가 merge base 기준으로 계산한다.** (기록 2026-12-04) REQ-049와 TC-670~674, TC-686~689, TC-710~714에 대해 다음을 확정한다.

- 정한 것:
  - 노드가 merge base 기준으로 바뀐 파일과 줄, 줄이 지워진 자리를 계산해 스냅샷 옆에 둔다. 단계에는 지운 줄의 글과 PR 설명을 보내지 않는다.
- 자세한 동작: [PR 변경 내용](../REVIEW.md#pr-변경-내용) · [노드의 계산](../REVIEW.md#노드의-계산) · [보고서의 변경 범위](../REPORT.md) · [보안](../SECURITY.md)

**A116 — PR이 줄을 지운 파일은 노드의 비밀정보 분석기가 merge base 쪽 파일 전체를 검사한다.** (기록 2026-12-04) REQ-049와 TC-800~804, TC-807, TC-813~817, TC-819에 대해 다음을 확정한다.

- 정한 것:
  - 노드의 gitleaks가 merge base 쪽 파일 전체를 검사하고, 읽었다는 증거가 없는 파일은 검사하지 않은 것으로 센다. 값은 남기지 않고 결과는 보고서의 변경 범위에 싣는다.
- 자세한 동작: [merge base 쪽 비밀정보 검사](../REVIEW.md#노드의-계산) · [PR의 merge base 쪽 검사와 읽음 표지](../analyzers/structure.md#gitleaks) · [보고서의 변경 범위 `base_scan`](../REPORT.md) · [보안](../SECURITY.md)

**A159 — 이름 때문에 스냅샷에서 뺀 파일은 소스 확보가 비밀정보 분석기로 검사하고 결과만 넘긴다.** (기록 2026-12-14) REQ-003/007/012/015와 TC-1361~1363에 대해 다음을 확정한다.

- 정한 것:
  - 이름으로 빼는 파일을 읽는 곳은 소스 확보뿐이므로 확보가 검사한다. 대상은 `secret_file_policy`로 뺀 일반 파일이다.
  - 로컬 확보는 복사와 같은 신원 확인(같은 파일, 같은 크기·수정 시각)으로 그 파일을 읽는다. Git 확보는 저장소를 지우기 전에 그 object를 한 번의 제한된 묶음으로 읽는다.
  - credential 디렉터리와 그 안의 파일, 이름 때문에 뺀 폴더는 읽지 않고 이유와 함께 적는다.
  - 바이트는 확보 root의 `withheld-scan/tree`에만 쓴다. 이곳은 스냅샷과 작업 사본 밖이다.
  - 노드의 비밀정보 분석기로 검사한 뒤 스냅샷을 확정하기 전에 지운다. 분석기는 PR merge base 검사와 같은 `BaseScanner`이고, HEAD 검사의 설정과 읽음 표지를 쓴다.
  - 지우지 못하면 확보가 실패하고 확보 root를 지운다. 정리를 확인하지 못한 프로세스는 `recovery_required`다.
  - 파일마다 결과를 manifest 옆 `withheld-scan.json`에 남기고 manifest digest에 묶는다. 결과는 `clean`, 규칙과 줄의 `flagged`, 이유가 있는 `not_scanned`다.
  - `not_scanned`의 이유: `tool_not_configured`, `time_budget`, `size_budget`, `path_not_read`, `scan_failed`, `unreadable`, `directory_not_scanned`, `credential_directory_not_scanned`.
  - 고정 재시도의 `Load`가 다시 읽는다. 값, 그 일부, hash는 어디에도 없다.
  - gitleaks 작업이 이 결과를 envelope의 `secret_named_files`에 싣고 한계 `secret_named_files_flagged`·`secret_named_files_not_scanned`를 남긴다. 스냅샷 파일이 아니므로 관찰·발견·처리 파일이 되지 않는다. 보고서가 이 목록을 보이는 방법은 A144가 정한다.
  - 예산은 파일 하나가 분석기의 한 조각(gitleaks 99,952바이트) 이하, 합계 16 MiB, 4,096개, 시간 1분(Git은 남은 확보 시간의 절반 이하)이다. 넘으면 `size_budget`·`time_budget`이고 확보는 계속된다.
- 근거:
  - 커밋된 `.env`의 키가 스냅샷 제외(`secret_file_policy`) 때문에 검사되지 않았고, 보고서는 그 사실을 말하지 않았다. 같은 파일을 gitleaks로 직접 검사하면 찾는다([기준선](../EVALUATION-RESULTS.md#모델-없이-잰-도구-분석의-기준선2026-12-13)).
  - 제외는 그 파일이 도구와 모델에 가지 않게 하려는 것이고 검사하지 않으려는 것이 아니다. 확보 안에서 검사하면 스냅샷·작업 사본 분리와 모델 입력 경계가 그대로이고, PR merge base 검사([A116](#소스와-실행))가 이미 같은 방식을 쓴다.
- 대안:
  - 그 파일을 스냅샷이나 따로 둔 사본에 남겨 gitleaks 작업이 읽게 하는 안: 비밀값이 실행 내내, 고정 재시도용 캐시에까지 디스크에 남는다. 택하지 않았다.
  - 탐지를 관찰로 넣는 안: 관찰의 위치는 스냅샷 파일의 digest에 묶여 있어 뺀 파일을 가리킬 수 없고, 그 불변식을 풀면 근거 검증이 약해진다. 택하지 않았다.
  - manifest 항목에 결과를 넣는 안: manifest는 스냅샷의 내용이고 분석 입력 키([A97](#소스와-실행))가 된다. 노드의 도구 유무에 따라 같은 소스의 키가 달라진다. 택하지 않았다.
  - 검사하지 않고 보고서에 "N개 파일을 검사하지 않았다"만 적는 안: 확보 안의 검사가 경계를 지키므로 더 좁은 대안을 택했다. 검사하지 못한 파일은 그렇게 적힌다.
- 한계:
  - 비밀정보 분석기가 없는 노드는 모든 파일이 `tool_not_configured`이고, gitleaks 작업이 계획되지 않은 실행(모델 입력이 될 파일이 없는 저장소)에는 결과가 envelope에 실리지 않는다.
  - 이진 키 저장소(`*.p12`, `*.jks`)는 분석기가 읽었다고 보이지 않으면 `path_not_read`다. credential 디렉터리 안은 검사하지 않는다.
- 자세한 동작: [보안](../SECURITY.md#소스와-네트워크), [분석기](../analyzers/structure.md#gitleaks)

**A178 — 기존 테스트는 격리 안에서 플랫폼 계정으로, 짧은 temp 아래에서, launcher의 자식으로 실행하고, 실행 방식 탓의 결과 오류를 고친다.** (기록 2026-12-18) REQ-014, REQ-015와 TC-1486~TC-1495에 대해 다음을 확정한다.

- 정한 것:
  - reporter를 정하지 않은 `node --test` 스크립트에 `NODE_OPTIONS=--test-reporter=tap`을 준다. 스크립트가 `--test-reporter`를 정하면 두지 않는다. 두 reporter가 목적지 없이 겹치면 node가 테스트 전에 멈추기 때문이다.
  - unittest의 `Ran 0 tests`·`NO TESTS RAN`·종료 코드 5는 `no_tests_executed`다. 셋 중 하나라도 다르면 전과 같다.
  - loopback을 올린 namespace root가 `unshare --user --map-user=<uid> --map-group=<gid>`로 안쪽 user namespace를 만들고 그 안에서 테스트를 실행한다.
  - 테스트는 플랫폼 계정의 uid·gid를 보고 네트워크·마운트·PID namespace를 바꿀 권한이 없다. 네트워크(loopback만), 자기 PID namespace, 취소·제한시간의 전체 종료와 정리 확인은 그대로다.
  - `test.isolation-account` 확인이 실패하는 노드는 전과 같이 namespace root로 실행하고 `test_ran_as_namespace_root`를 남긴다. util-linux 2.36 미만이거나 커널이 중첩 user namespace를 막은 노드다.
  - launcher `sh`가 PID namespace의 1번으로 남고 테스트를 자식으로 실행한다. bash·zsh는 `-c`의 마지막 명령을 exec하므로 테스트 뒤에 `exit $?`를 둔다.
  - 신호로 끝난 테스트는 종료 코드 128+신호 번호로 남고 상태는 실패다. launcher가 죽으면 namespace의 모든 프로세스가 끝나는 것은 같다.
  - 테스트 명령의 환경에 `USER`·`LOGNAME`(플랫폼 계정 이름)을 준다.
  - 에이전트가 워커마다 `<에이전트 상태 디렉터리>/t/<영숫자 4자>`를 만들어 hello `test_temp_root`로 준다. 테스트 명령은 그 아래 `r<숫자>/home|tmp`를 쓴다(실행기의 `TempPrefix`). 워커의 runner는 그 경로만 temp 상위로 인정한다.
  - 이 디렉터리는 정리가 확인된 attempt 끝에 비우고, 워커 디렉터리를 지우는 때에 지운다.
  - 에이전트가 죽어 남은 디렉터리는 이름으로 워커를 알 수 없다. 재시작 복구가 이전 워커의 프로세스가 하나도 남지 않았음을 확인한 때에만 새 워커 전에 모두 지우고, 불확실하면 남긴다.
  - `TMPDIR`은 에이전트 상태 디렉터리보다 최대 23바이트 길다.
  - 실패한 테스트의 출력이 도구 자신의 문구로 노드에 없는 것을 말할 때만 사유를 바꾼다. 상태는 `failed` 그대로다. 같은 형식의 `test_dependencies_unavailable`이 이미 있다.
    - 결과가 없는 `go test`의 `go: … requires go >= … (running go …; GOTOOLCHAIN=local)` 줄은 `toolchain_unavailable`이다.
    - 통과가 없는 Playwright의 `browserType.launch: Executable doesn't exist at …/ms-playwright/…`는 `test_tool_unavailable`이다.
- 이유: `with-tests` 실행에서 프로젝트가 아니라 CODEYE의 실행 방식 때문에 틀린 테스트 결과가 나왔다. 원인은 이렇다.
  - `node --test`: Node 24.18.0은 stdout이 파이프여도 spec reporter를 쓴다. TAP만 읽는 CODEYE는 13개가 통과한 실행을 `test_results_unavailable`로 남겼다.
  - unittest: Python 3.12 이상은 테스트가 없으면 `NO TESTS RAN`과 종료 코드 5로 끝난다. CODEYE는 이를 `test_command_failed`로 셌다. pytest의 같은 경우는 이미 `no_tests_executed`였다.
  - 테스트는 user namespace의 root(uid 0)로 실행됐다. root는 자기 계정 파일의 권한 비트를 무시하므로 권한·소유자를 보는 테스트가 실패했다.
  - 테스트 명령이 PID namespace의 1번 프로세스였다(launcher가 `exec`). 자기 PID를 보는 테스트가 자기를 init으로 여겨 실패했다.
  - 테스트 환경에 `USER`가 없어 현재 사용자 이름을 `USER`로 찾는 테스트가 실패했다.
  - 테스트의 temp가 `<state>/agent/workers/<id>/scratch/<attempt>/tmp/codeye-exec-*/tmp`로 깊어 UNIX 소켓 경로가 107바이트를 넘었다(`AF_UNIX path too long`).
  - 개발자가 자기 계정으로 테스트를 돌리는 환경이 프로젝트가 기대하는 환경이다.
  - 안쪽 user namespace의 프로세스는 바깥 namespace에 아무 권한이 없으므로 격리는 약해지지 않는다. root가 무시하던 권한 비트를 다시 따르므로 파일 접근은 좁아진다.
  - 짧은 temp를 상태 디렉터리 안에 두어 CODEYE가 소유하고 지우는 저장소 밖으로 나가지 않는다.
- 기각한 대안:
  - OS temp(`/tmp`): 짧지만 CODEYE가 소유하고 정리하는 저장소 밖이다.
  - 바깥 namespace에서 바로 계정을 대응시키기: loopback을 올릴 권한이 없다.
  - 소켓 경로를 줄이는 심볼릭 링크: pytest의 `tmp_path`처럼 경로를 푸는 도구에서 효과가 없다.
- 한계:
  - 상태 디렉터리가 깊으면 temp 아래 소켓 경로가 여전히 한도를 넘을 수 있다(`test_command_failed`, 출력에 `AF_UNIX path too long`).
  - 플랫폼 계정이 실제 root면 테스트도 root다. 보조 그룹은 안쪽 namespace에서 `nogroup`으로 보인다.
  - 정리가 불확실한 attempt가 운영자 확인을 기다리는 동안에는 죽은 에이전트의 `t/` 디렉터리가 남는다.
  - 사유를 바꾸는 문구는 두 가지뿐이다. 그 밖의 환경 부족(브라우저 실행 라이브러리, 다른 언어의 낮은 toolchain)은 `test_command_failed`로 남는다.

**A275 — 긴 Go 테스트는 독립된 패키지를 나눠 실행한다.** (기록 2026-12-25) REQ-014, TC-1937.

- 재귀 패턴 하나에 테스트 패키지가 4개 이상이면 각 패키지는 9분 안에 끝나도 순서대로는 30분을 넘길 수 있다. 하나에서 시간 초과가 나도 이미 읽은 결과와 아직 돌릴 범위를 구분하도록 [작업을 나눈다](../EXECUTION.md#기존-테스트-실행).
- 실행기와 보고서가 같은 스냅샷과 범위로 묶음을 다시 만든다. 실패 위치와 stdout을 다른 묶음에 옮기지 않는다. 기존 모듈 키에 선택적인 묶음 번호를 추가한다. 옛 키의 해석과 내보내기는 유지한다([저장 보고서](../REPORT.md#테스트-결과)).
- 케이스는 확인된 건수만 합친다. 실행마다 사유와 정리 결과를 보존하고 시간 초과가 테스트 실패나 전체 통과로 바뀌지 않게 한다.

**A278 — 워커 준비 시간은 첫 메시지부터 재고 같은 도구의 버전은 한 번 확인한다.** (기록 2026-12-25) REQ-018,022,035와 TC-21,23,1940.

- 워커가 `hello`를 읽지 않으면 전송 자체가 막힐 수 있다. 전송과 `ready` 수신에 같은 60초 한도를 적용하고 두 경우를 로그에서 구분한다. 목격한 오류 원문이나 설정값을 로그에 옮기지 않는다.
- [Rust 검사기](../analyzers/rust.md#도구와-rustup-proxy-거부)는 같은 워커를 구성할 때만 같은 도구의 확인된 버전을 공유한다. 실행과 출력·정리가 모두 확인되어야 한다. 다른 워커가 쓴 버전이나 실패한 확인 결과를 보관하지 않는다.
- 재시도와 작업 소유권은 기존 [배정 절차](../EXECUTION.md#배정과-자원-회계)를 따른다. 시작 사유와 소요 시간은 [운영 안내](../OPERATIONS.md#장애-대응-runbook)에서 확인한다.

## 노드 프로토콜

**A280 — 배정 응답을 다시 받으면 실행하기 전에 소유권을 확인한다.** (기록 2026-12-26) REQ-022, NFR-003과 TC-1170~1171, TC-1944~1946.

- 배정을 확정한 뒤 응답이 끊겨도 같은 key는 최초 배정을 돌려준다. 서버가 503으로 답했다는 사실만으로 배정이 없었다고 보고 새 key를 만들면 기존 작업이 만료될 때까지 묶인다. 일시 오류는 다음 idle 보고까지 같은 key를 유지한다.
- 최초 응답을 다시 받는 것은 lease 갱신이 아니다. 재시도한 배정과 안전하게 실행할 수 있는 시간이 지난 배정은 기존 heartbeat로 소유권을 확인한 뒤 전달한다. 매번 배정에 왕복을 더하거나 두 컴퓨터의 시계를 비교할 필요가 없다. 실행 전에 취소를 알았으면 워커가 취소 명령을 기다릴 이유가 없다.
- 배정 기록을 쓰거나 빌드 캐시를 확인할 때도 워커가 종료되거나 취소가 올 수 있다. 작업을 넘기기 직전에 워커가 아직 등록돼 있는지, 같은 시도의 취소를 받았는지, 시간이 남았는지 확인한다. 그때까지 진행 중인 배정은 drain이 기다린다. 이미 실행한 작업의 정리는 계속 journal의 프로세스 기록으로 확인한다.
- 워커별 작업 전달과 취소를 순서대로 쓴다. 한 워커가 읽지 못해도 다른 워커나 heartbeat가 그 쓰기를 기다리지 않는다. 종료 요청을 쓰는 시간도 기존 워커 종료 대기 시간과 같은 3초로 한정한다.
- 이미 정리한 취소·건너뜀도 같은 소유자의 확인 재전송을 받는다. 다른 노드, 다른 epoch, 확인하지 못한 정리의 처리와 기존 메시지·스키마·lease·heartbeat 주기는 그대로다.

**A18 — 노드 프로토콜 계약과 migration 0003.** (기록 2026-11-18) REQ-018/019/022/035, NFR-002/003/006, TC-21에 대해 노드 HTTP를 다음으로 확정한다.

1. capacity는 bytes 단위(`memory_available_bytes`/`disk_available_bytes`)다. 명령 cursor는 노드별 단조 `sequence`(`last_command_sequence`)이며 command_id로 중복 제거한다.
2. claim 응답은 `{lease, job}`이고 lease에 claim 직후 `run_version`을 넣는다. complete·이벤트는 body의 `worker_id`와 인증 노드로 소유자를 대조한다.
3. 별도 snapshot 경로와 3단계 artifact upload 대신 `snapshot_fixed` 이벤트와 attempt 범위 단일 PUT을 쓴다. manifest bytes를 먼저 artifact로 올리고 그 hash가 snapshot digest와 같아야 한다.
4. 노드 경로는 Bearer만 받고 Origin이 있으면 거부한다. 다른 노드의 attempt는 404, 소유권·epoch·만료 불일치는 409 `STALE_ATTEMPT`다.
5. 자원 회계에서 CPU는 정책 예산(활성 예약 전체 차감)이다. 메모리·disk는 관측 여유에서 마지막 heartbeat 이후 예약만 뺀다.
6. 대기 사유와 프로젝트의 `execution_unavailable`은 저장 데이터에서 계산한다.

- 기각한 대안: OpenAPI 초안의 MB 단위·command ID cursor·lease 단독 응답. 단위 혼동, cursor 순서 보장 불가, job 재조회 왕복 때문이다.
- migration 0003은 forward 전용이다. migration 0002 시점의 run 본문은 digest가 정확히 일치하는 scope=full 세 형태만 복원한다. 그 시점의 Git snapshot(digest=commit)은 수정하지 않고 재시도 불가로 둔다.
- 비용은 claim 직렬화(전역 limits 행 잠금)이며 단일 controller 규모에서 허용한다.
- 상세 계약은 [API](../API.md)와 [실행](../EXECUTION.md)을 따른다.
