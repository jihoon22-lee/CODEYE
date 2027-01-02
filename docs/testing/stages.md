# 분석 단계의 시험

열세 단계의 지침, 실행, 기록, 이어받기의 시험이다. 표에 있는 "설계", "일부", "실모델" 표시의 뜻은 [시험을 읽는 방법](../TESTING.md#시험을-읽는-방법)에 있다.

**차례**: [격리 공간과 명령 도구의 시험](#격리-공간과-명령-도구의-시험) · [단계 실행과 기록의 시험](#단계-실행과-기록의-시험) · [저장된 점검 목록의 시험](#저장된-점검-목록의-시험) · [지난 분석을 이어받는 시험](#지난-분석을-이어받는-시험) · [드문 문제를 접는 시험](#드문-문제를-접는-시험) · [찾은 문제를 이어 가는 시험](#찾은-문제를-이어-가는-시험) · [단계 보고서의 시험](#단계-보고서의-시험) · [단계 보고서와 진행 화면의 시험](#단계-보고서와-진행-화면의-시험) · [pull request의 단계별 분석](#pull-request의-단계별-분석) · [모든 분석이 열세 단계인 것의 시험](#모든-분석이-열세-단계인-것의-시험) · [옛 모델 검토를 지운 것의 시험](#옛-모델-검토를-지운-것의-시험)

## 분석 단계

모든 분석이 거치는 [열세 단계](../REQUIREMENTS.md#분석-단계)의 시험이다. 첫 표는 지켜야 할 일이고, 코드로 된 시험의 이름은 [그 아래 표들](#격리-공간과-명령-도구의-시험)에 있다. 실제 모델과 프로젝트로 해 봐야 아는 것은 [분석의 기준](../EVALUATION.md#분석의-기준)대로 재고 [평가 결과](../EVALUATION-RESULTS.md)에 적는다.

| TC | 조건 | 기대 결과 | 요구 |
|---|---|---|---|
| TC-1657 | 웹 화면이 있는 프로젝트, CLI, 라이브러리, 문서만 있는 저장소를 분석 | 네 결과 모두 열세 단계가 같은 순서로 있다. CLI와 라이브러리의 부하 테스트는 해당 없음이고 앱 실행·QA에는 실행한 명령이나 사용 예가 있다. 문서만 있는 저장소의 빌드·실행 준비, 테스트, 앱 실행·QA, 부하 테스트는 해당 없음과 그렇게 본 근거로 남는다. 실행 화면의 단계와 보고서의 단계가 같다 | REQ-016,055; [A200](../decisions/stages.md#분석-단계), [A203](../decisions/stages.md#분석-단계) |
| TC-1658 | 코드 검토 단계에서 모델 서버가 끊김, 실행 제한 시간이 됨, 사용자가 취소함. 모델이 연결되지 않은 설치와 OpenCode 1.x인 설치 | 앞에서 끝난 단계의 결과가 그대로 남는다. 나머지 단계는 못 함과 이유로 남고 해당 없음이나 했음으로 바뀌지 않는다. 뒤의 두 설치에서는 환경 파악, 정적 분석, 구조 분석, 기존 테스트의 도구 결과가 지금처럼 나오고 나머지는 필요한 조건을 적은 못 함이다 | REQ-055; [A200](../decisions/stages.md#분석-단계) |
| TC-1659 | 모델이 테스트를 돌렸다고 적었지만 실행 기록이 없음, 기록에는 실패인데 통과로 적음 | 단계는 했음이 되지 않는다. 결과의 수는 기록에서 센 값이고 모델이 적은 수를 쓰지 않는다 | REQ-013,056; [A200](../decisions/stages.md#분석-단계) |
| TC-1660 | 격리 공간의 명령이 원본 소스·서비스 상태 디렉터리·서비스 계정 홈·다른 실행의 사본을 읽거나 쓰고, 시스템 파일을 쓰고, 이 머신의 loopback 서비스와 외부 주소에 접속 | 모두 실패한다. 작업 사본과 임시 홈의 쓰기와 안쪽 loopback 접속은 된다. 명령의 uid는 플랫폼 계정이다 | REQ-015,057; [A201](../decisions/stages.md#분석-단계) |
| TC-1661 | 빌드·실행 준비 단계와 그 뒤 단계에서 패키지 저장소와 다른 주소에 접속. 오프라인 모드에서 같은 접속 | 준비 단계에서만, 정한 저장소만 열린다. 다른 주소는 거절되고 기록에 남는다. 준비 뒤와 오프라인 모드에서는 통로가 없다 | REQ-030,057; [A201](../decisions/stages.md#분석-단계) |
| TC-1662 | 앱이 자식 프로세스를 띄운 채 단계가 끝남, 취소됨, 제한 시간에 걸림 | 앱과 자식이 모두 끝나고 끝난 것을 확인한다. 확인하지 못하면 `recovery_required`다 | REQ-022,057; [A201](../decisions/stages.md#분석-단계) |
| TC-1663 | 명령이 성공, 실패, 신호로 종료, 출력 한도를 넘음, 정한 시간 안에 끝나지 않음 | 명령마다 내용, 종료 코드, 걸린 시간, 출력의 digest가 남는다. 잘린 출력은 잘렸다고 적히고 단계를 실패로 만들지 않는다. 끝나지 않은 명령은 번호를 돌려주고, 그 번호로 출력을 이어 읽거나 중지할 수 있다. 모델·Git 인증값은 명령의 환경, 출력, 기록에 없고, 비밀정보 검사가 찾은 값은 모델이 받는 출력에서 가려진다 | REQ-008,057, NFR-006; [A201](../decisions/stages.md#분석-단계) |
| TC-1664 | 저장소 코드 실행을 허가하지 않은 프로젝트, 서비스 스위치가 꺼진 채 관리자가 아닌 사용자가 시작한 분석, 포크에서 온 PR, namespace를 만들 수 없는 노드 | 명령을 하나도 시작하지 않는다. 실행이 필요한 단계는 못 함과 이유로 남고 읽는 단계는 계속한다 | REQ-015,057; [A201](../decisions/stages.md#분석-단계) |
| TC-1665 | 같은 프로젝트를 다시 분석. 그 사이 파일 하나가 바뀌고 기능 하나가 없어짐 | 저장한 점검 목록으로 시작한다. 바뀐 파일과 관련된 항목만 고쳐지고, 없어진 기능의 항목은 이유와 함께 빠진다. 나머지 항목의 식별자는 같다 | REQ-058 |
| TC-1666 | 저장한 실행 방법이 있는 프로젝트와, 그 방법이 더는 통하지 않는 프로젝트 | 앞의 것은 저장한 방법으로 앱을 띄운다. 뒤의 것은 다시 찾아 저장한 방법을 바꾸고 바꾼 이유를 남긴다. 값이 필요한 설정은 이름만 저장하고 값은 저장하지 않는다 | REQ-058 |
| TC-1667 | 재현 명령이 성공한 문제, 코드로만 확인한 문제, 코드가 반박한 문제, 확인하지 못한 문제. 재현됐지만 어긴 약속도 해도 없는 문제 | 앞의 넷은 재현됨, 코드로 확인, 틀림, 확인 못 함으로 남는다. 마지막 것은 에러가 아니라 보강할 부분에 놓인다. 틀림은 이유와 함께 접힌다. 확인 못 함은 자기 항목의 확인된 문제 아래에 보인다. 분석기에서 온 에러와 취약점, 보강할 부분도 이 단계를 거치고, 한도를 넘은 문제는 확인 못 함이다 | REQ-059; [A202, A265](../decisions/stages.md#분석-단계) |
| TC-1668 | 취약점이 하나도 없는 분석과 이 양식 전에 만든 보고서 | 결과 항목 여섯이 정해진 순서로 보이고 취약점 항목은 무엇을 보았는지 적는다. 이전 보고서는 저장된 그대로 열린다 | REQ-012,060 |
| TC-1669 | 지침 파일을 플랫폼 밖의 모델에게 그대로 주고 심어 둔 문제가 있는 작은 앱을 분석 | 결과가 같은 결과 양식의 검사를 통과하고 열세 단계가 모두 있다. 플랫폼이 싣는 지침과 저장소 파일의 digest가 같다 | REQ-061; [A200](../decisions/stages.md#분석-단계), [A204](../decisions/stages.md#분석-단계) |
| TC-1670 | 작은 앱의 정답과 결과를 채점. 정답을 분석하는 사본에 넣은 채점 | 심어 둔 문제마다 찾음·못 찾음이 나오고 단계 상태와 실행 기록이 맞지 않는 수를 센다. 정답이 사본에 있으면 채점을 거절한다 | REQ-027; [A204](../decisions/stages.md#분석-단계) |
| TC-1671 | 모델의 명령이 앱을 빌드하고, 작업 사본의 제품 코드를 고치고, 새 테스트 파일을 만든 뒤 단계가 끝남 | 제품 코드는 스냅샷의 내용으로 돌아가고 바뀐 파일이 기록된다. 새 테스트 파일은 남고, 다음 단계의 앱은 고치지 않은 코드의 빌드로 뜬다. 마지막 단계 뒤에는 사본 전체가 되돌아간다. 고친 줄을 근거로 댄 문제는 스냅샷과 맞지 않아 근거로 받지 않는다 | REQ-011,057; [A201](../decisions/stages.md#분석-단계) |
| TC-1672 | 브라우저가 있는 노드와 없는 노드에서 화면이 있는 앱을 분석. 부하를 거는 동안 앱 일부 요청이 실패. PostgreSQL이 필요한 앱과 노드에 없는 서비스가 필요한 앱 | 브라우저가 있으면 확인한 화면마다 저장한 그림이 있다. 없으면 요청과 응답의 결과는 나오고 화면을 보는 부분은 설치 방법을 적은 못 함이다. 부하 결과의 요청 수, 실패 수, 응답 시간은 부하 도구의 JSON과 같다. PostgreSQL이 필요한 앱은 배포팩의 프로그램으로 뜨고, 마지막 앱은 빠진 서비스의 이름과 설치 방법을 적은 못 함이다 | REQ-055,057; [A206](../decisions/stages.md#분석-단계) |
| TC-1673 | 같은 프로젝트를 두 번 분석. 두 번 모두 나온 코드 문제와 QA 문제, 한 번만 나온 문제. 사람이 판정을 남긴 문제. 이 양식 전에 만든 보고서와 비교 | 두 번 나온 문제는 이어진 문제로, 한 번 나온 것은 새 문제나 없어진 문제로 보인다. 판정은 이어진 문제에 남는다. 두 분석의 단계 상태가 나란히 보인다. 이전 양식과의 비교는 도구 결과만 견주고 그렇게 적는다 | REQ-012,060; [A207](../decisions/stages.md#분석-단계) |
| TC-1674 | 단계가 끝날 때, 스냅샷에 있던 파일을 고치고 지우고 폴더와 바꾸고, 새 파일과 빌드 폴더를 남긴 작업 사본 | 스냅샷의 파일만 원래 내용으로 돌아오고 바뀐 파일의 이름이 나온다. 새 파일과 빌드 폴더는 남는다 | REQ-011,057; [A201](../decisions/stages.md#분석-단계) |
| TC-1675 | 비밀정보 검사가 찾은 값과 인증값 모양이 출력에 있음. 값이 두 번의 읽기, 잘린 자리, 색 제어 문자에 걸침. 개인키가 나뉘어 나옴 | 모델이 받는 글, 남긴 파일, 명령 기록 어디에도 값이나 값의 조각이 없다. 가린 줄 앞뒤의 글은 남는다 | REQ-057, NFR-006; [A201](../decisions/stages.md#분석-단계) |
| TC-1676 | 한 단계에서 파일과 홈에 설치한 패키지를 남기고 다음 단계를 연다 | 다음 단계에서 작업 사본과 홈이 그대로이고 명령 번호가 이어진다. `/tmp`와 앞 단계의 프로세스는 없다 | REQ-057; [A201](../decisions/stages.md#분석-단계) |
| TC-1939 | 실행 권한이 없는 파일, 준비 단계 뒤 임시 홈에 추가한 프로그램, 자동 테스트를 따로 실행한 하위 앱, 검사 전의 옛 기록 | 대화마다 같은 공간의 실행 경로에서 다시 측정한다. 설치 위치를 노출하거나 명령 수를 더하지 않는다. 자동 테스트의 경로·결과와 앱 기동을 구분한다. 검사 전의 대화는 미측정으로 유지한다. | REQ-056,057; [A277](../decisions/stages.md#분석-단계) |
| TC-1677 | 읽기 도구로 일반 파일, 비밀값이 있는 파일, 생성·압축 파일, 스냅샷 밖의 경로, 긴 파일, 여러 폴더의 검색을 요청한다. 열어 보고 거절된 파일을 경로와 이름으로 다시 찾는다 | 일반 파일은 스냅샷의 줄 번호와 함께 나온다. 통째로 뺀 파일은 내용 없이 이유로 거절되고, 전체 목록은 읽을 수 없는 파일을 이유별 수로 알린다. 첫 검색과 반복 검색, 좁힌 목록은 범위 안에서 읽지 못한 파일을 한 번씩 센다. 처음부터 이름을 가린 파일은 좁힌 결과로 존재를 알 수 없다. 비밀정보 검사가 본 줄에서 가릴 값을 꺼낸다 | REQ-011,057, NFR-006; [A201](../decisions/stages.md#분석-단계) |
| TC-1678 | 브라우저로 화면을 열고, 글·날짜·목록·파일을 넣고, 저장 단추를 두 번 누르고, 좁은 창으로 바꾸고, 화면을 저장. 콘솔 오류, 실패한 요청, 대화상자, 새 창, 멈춘 화면, 죽은 브라우저. 노드의 브라우저가 snap이거나 Playwright 캐시에만 있음 | 동작마다 번호와 화면의 글, 누를 수 있는 것의 목록이 나온다. 오류는 그 동작에 한 번 나온다. 저장한 그림이 파일로 남고 모델에게도 간다. 멈춘 화면은 멈췄다고 적는다. 브라우저를 종료하고 연결이 끊어진 것을 확인한 뒤 다음 동작에서 새 브라우저가 뜨고 다시 시작했다는 안내와 요청한 화면이 나온다. 공간 밖의 주소는 열지 않는다. 공간에서 돌 수 없는 브라우저는 고르지 않는다 | REQ-055,057; [A206](../decisions/stages.md#분석-단계) |
| TC-1679 | 앱과 DB를 띄우고 부하를 건다. 준비되기 전에 끝난 앱, 요청 일부가 5xx이거나 답이 없는 앱, 공간 밖의 주소 | 준비 주소가 답하면 준비됨이고, 먼저 끝난 앱은 종료 코드와 출력이 나온다. DB는 비어 있고 단계 뒤에 남지 않는다. 부하의 요청 수, 실패 수, 상태별 수가 앱이 받은 것과 같고 시간은 답을 받은 요청의 것이다. 밖의 주소는 거절한다 | REQ-055,057; [A206](../decisions/stages.md#분석-단계) |
| TC-1680 | `write_file`로 새 파일, 이 분석이 만든 파일, 프로젝트의 원래 파일, 링크를 지나는 경로, `.git`, 사본 밖, 1 MiB를 넘는 내용을 쓴다 | 앞의 둘만 쓴다. 나머지는 이유 코드로 거절하고 파일이 바뀌지 않는다 | REQ-011,057; [A201](../decisions/stages.md#분석-단계) |
| TC-1681 | 도구의 설치 폴더가 서비스의 상태 폴더를 품음, 홈의 공용 폴더 바로 아래의 도구, 링크로 숨긴 경로, `/etc` 아래의 키 폴더와 비밀번호가 든 설정 | 그런 폴더는 보이지 않고 도구는 실행 파일만 보인다. `/etc`에서는 공개 인증서와 공용 설정만 보인다 | REQ-015,057; [A201](../decisions/stages.md#분석-단계) |
| TC-1690 | `stages` 프로필로 분석을 요청. 모르는 프로필로 요청 | 앞은 다른 분석처럼 대기열에 든다. 뒤는 거절된다 | REQ-055; [A203](../decisions/stages.md#분석-단계) |
| TC-1691 | 단계가 있는 작업과 없는 작업이 든 DB에 새 단계 값의 migration 적용 | 앞의 값은 그대로고 일곱 단계가 더 들어간다. 모르는 값은 거부된다 | REQ-016,055; [A203](../decisions/stages.md#분석-단계) |
| TC-1692 | 열세 단계의 분석이 대기, 실행, 보고서 게시를 지남. 앞 단계의 결과를 다음 단계에 줌 | 두 화면의 단계가 같은 순서로 보이고 종합 단계가 보고서 게시를 이어받는다. 다음 단계는 앞의 모든 상태와 `stages.json`에 적힌 목록만 받는다 | REQ-016,055; [A200](../decisions/stages.md#분석-단계), [A203](../decisions/stages.md#분석-단계) |
| TC-1693 | `stages.json`에 없는 단계, 없는 목록, 양식에 없는 이름이 있는 지침 | 워커가 시작할 때 거절하고 무엇이 틀렸는지 적는다 | REQ-061; [A213](../decisions/stages.md#분석-단계) |
| TC-1694 | 채운 예시의 기록을 하나씩 넣음. 결과 검사기가 틀렸다고 하는 변경을 기록 하나로 넣음 | 예시는 모두 들어가고 합친 결과가 검사기를 통과한다. 틀린 기록은 틀린 필드의 이름과 함께 거절된다 | REQ-056; [A213](../decisions/stages.md#분석-단계) |
| TC-1695 | 기록 없이 끝냄, 돌아간 명령 없이 끝냄, 남은 항목이 있는데 끝냄, 실패한 명령을 근거로 통과를 적음, 출력에 없는 수를 적음 | 상태가 낮아지고 이유와 남은 것의 이름이 나온다. 기록은 거절된다. 모델의 말로 상태가 올라가지 않는다 | REQ-013,056; [A213](../decisions/stages.md#분석-단계) |
| TC-1696 | 한 단계를 묶음으로 나눈 대화들. 하나가 끝맺지 못함 | 대화마다 자기 몫만 적고 서로의 문제를 본다. 상태는 모든 대화의 기록에서 정해진다 | REQ-055,056; [A213](../decisions/stages.md#분석-단계) |
| TC-1697 | 앞 분석의 점검 목록을 받아 시작함. `removed`에 적은 항목 | 목록이 처음부터 차 있고 적은 항목만 빠진다 | REQ-058; [A213](../decisions/stages.md#분석-단계) |
| TC-1698 | 웹 앱의 테스트 단계를 해당 없음으로 적음 | 기록이 거절된다 | REQ-055; [A213](../decisions/stages.md#분석-단계) |
| TC-1699 | 세션 메시지마다 부른 쪽의 도구 서버를 씀. 끝냈다고 한 모델이 계속 말함 | 매 메시지에 도구 서버의 주소를 전달한다. 처음 도구 목록을 준비하기 전에 한 번에 답하고 도구를 쓰지 않았으면 답 대신 탐색 불가를 남긴다. 시각이 불명확하거나 앞서 도구를 받았거나 실제로 부른 경우는 지연으로 판정하지 않는다. 목록이 뒤늦게 도착하고 같은 세션이 남아 있어야 기존 한도 안에서 이어 묻는다. 끝낸 뒤의 말은 잠시 기다린 뒤 끊는다. 그 메시지는 답한 것으로 센다 | REQ-055; [A212](../decisions/stages.md#분석-단계) |
| TC-1700 | OpenCode 1.x, 읽지 못한 버전, 도구 호출을 확인하지 않은 모델 | 대화를 열기 전에 무엇이 모자란지 나온다 | REQ-026,055; [A214](../decisions/stages.md#분석-단계) |
| TC-1701 | 끝냈다고 한 대화, 도구 목록을 묻지 않은 대화에 플랫폼에 없는 도구 요청이 있음 | 다른 끝과 똑같이 검사하고 `policy_blocked`가 된다 | REQ-011,026; [A197](../decisions/models.md#모델-연결과-호출) |
| TC-1702 | 무효가 된 대화가 기록을 넣고, 바꾸고, 뺀 뒤 끝남 | 앞 대화가 남긴 기록이 원래대로 돌아온다 | REQ-056; [A213](../decisions/stages.md#분석-단계) |
| TC-1703 | 스냅샷에 없는 파일, 줄 수를 넘는 줄, 읽기 도구가 내용을 주지 않는 파일을 위치로 적음 | 앞의 둘은 거절되고 마지막은 줄 수로 확인된다 | REQ-011,056; [A213](../decisions/stages.md#분석-단계) |
| TC-1704 | 기록 도구로 넣고 바꾸고 읽음. 남은 일이 있는 `done`. 도구가 돌려줄 양이나 시간을 다 씀 | 틀린 기록은 고칠 것과 함께 돌아온다. `done`은 두 번 돌아오고 세 번째에 받는다. 한도를 다 쓴 대화도 기록하고 끝낼 수 있다 | REQ-056; [A213](../decisions/stages.md#분석-단계) |
| TC-1705 | 단계 기록을 쓰고 읽음. 스스로 어긋나거나 다른 작업의 기록 | 같은 내용으로 읽히고 나머지는 거절된다 | REQ-056; [A215](../decisions/stages.md#분석-단계) |
| TC-1706 | 없는 명령 번호, 시작하지 못한 명령, 저장하지 않은 화면을 근거로 적음 | 거절된다. 작업 사본에 만든 테스트 파일의 경로는 받는다 | REQ-013,056; [A213](../decisions/stages.md#분석-단계) |
| TC-1707 | 같은 출력 여러 개, 상한을 넘는 출력과 화면 | 같은 내용은 한 번 저장된다. 긴 출력은 앞과 뒤가 남고, 저장하지 못한 것은 이유가 남는다 | REQ-012,056; [A215](../decisions/stages.md#분석-단계) |
| TC-1708 | 분석기, 비밀정보 검사, 크기·중복, 의존 그래프, 의존성 받기, 기존 테스트의 결과가 있는 분석 | 단계마다 자기 결과를 받는다. 정적 분석은 먼저 보일 결과와 패턴 검사 결과를 번호로, 나머지를 규칙별 수로 받는다. 플랫폼이 적는 도구 목록은 남은 일로 세지 않는다 | REQ-007,055; [A212](../decisions/stages.md#분석-단계) |
| TC-1709 | 인증값 모양과 비밀정보 검사가 찾은 값을 기록의 글, 글이 아닌 필드, 끝내는 말에 적음 | 글은 가려서 넣고 나머지는 거절한다. 저장한 기록 어디에도 값이 없다 | REQ-011, NFR-006; [A213](../decisions/stages.md#분석-단계) |
| TC-1710 | 분석기와 단계가 있는 계획. 워커의 핸들러 구성 | 비밀정보 검사가 맨 앞이고, 단계의 작업은 자기 도구 뒤에 순서대로 있다. 워커가 `analysis:stages`를 알린다 | REQ-055; [A212](../decisions/stages.md#분석-단계) |
| TC-1711 | 정해 둔 답을 내는 대화로 열세 단계를 실행. 길이 상한을 넘는 도구 결과와 앞 기록 | 단계마다 지침과 양식 전체, 앞 결과를 받고 기록 하나를 남긴다. 상한을 넘으면 도구 결과와 앞 기록만 줄고 줄인 수가 적힌다 | REQ-055,061; [A212](../decisions/stages.md#분석-단계) |
| TC-1712 | 모델 없음, 소스를 모델에 보내지 않음, 저장소 코드 실행 허가 없음, 격리 공간 없음 | 해당하는 단계만 이유 코드와 할 일을 적은 못 함이다. 열세 단계가 모두 있고 도구 작업은 그대로 돈다 | REQ-055,057; [A214](../decisions/stages.md#분석-단계) |
| TC-1713 | 문제가 상한보다 많음, 재확인이 판정을 남기지 않음, 앞 단계가 넘긴 것이 없음 | 심각한 문제부터 하나씩 대화를 열고 보강할 부분은 맨 뒤에 한다. 판정이 없는 문제는 `unconfirmed`고, 얼마나 자주 생기는지는 문제를 적은 단계의 값이다. 틀림과 고쳐짐은 같은 조건과 영향에 대한 반박을 별도 대화로 확인한다. 양수의 동작으로 음수의 문제를 반박하거나 호출 경로가 없거나 다른 앱에 있는 같은 이름의 파일로 대신했거나 시간이 모자라면 확인 못 함이다. 코드를 인용하고도 원래 위치나 인용한 줄을 확인하지 못했거나 명령 중 하나라도 앞 대화에서 번호만 옮겨 적었다면 확인 못 함이다. 코드와 명령을 함께 인용할 때도 각각 확인한다. 실제로 보여 준 줄은 여러 번 읽거나 검색한 결과를 합치되 잘린 줄·가린 줄·제공 한도 초과 응답을 빼고, 대조할 때 받은 명령 결과도 근거로 쓴다. 두 검토를 마치고도 판단이 다르면 확인 못 함으로 남기고 두 의견의 이유를 구분한다. 미완료 대화의 잠정 판단이나 서로 다른 판단의 근거를 확정된 것으로 싣지 않는다. 넘긴 것이 없으면 해당 없음이고, 앞 단계를 못 했으면 못 함이다 | REQ-059; [A214, A265, A272](../decisions/stages.md#분석-단계) |
| TC-1714 | 끝맺지 않는 대화, 무효가 된 대화, 답하지 않는 모델, 대화와 분석의 시간 한도, 확인하지 못한 정리 | 두 번까지 이어 묻는다. 답한 적이 있는 모델은 대화마다 한 번 기다리고 세 번 이어 실패하면 멈춘다. 한 번도 답하지 않은 모델은 첫 대화만 기다리고 뒤의 대화는 한 번씩만 묻는다. 답이 오면 다시 기다린다. 한도 뒤에는 새 말을 보내지 않고 남긴 기록은 남는다. 정리를 확인하지 못하면 뒤 단계를 시작하지 않는다 | REQ-055, NFR-002; [A214](../decisions/stages.md#분석-단계) |
| TC-1715 | 비밀정보 검사가 값을 찾은 프로젝트 | 읽기 도구는 그 줄을 주지 않고, 공간의 출력, 프롬프트, 기록에서 값이 가려진다 | REQ-011,057, NFR-006; [A212](../decisions/stages.md#분석-단계) |
| TC-1716 | 단계가 도는 동안 사용자가 취소함 | 실행은 `cancelled`이고, 끝난 작업의 산출물과 시작하지 않은 작업의 상태가 결과 목록에 있다. 하던 단계의 기록은 없다 | REQ-018,055; [A214](../decisions/stages.md#분석-단계) |
| TC-1717 | 실제 OpenCode와 정해 둔 도구 호출을 내는 가짜 upstream으로 작은 웹 앱을 분석(`scripts/test_postgres.py --smokes-only --stages`) | 열세 단계가 순서대로 끝나고 합친 기록이 결과 양식에 맞는다. 명령의 출력과 화면이 기록이 적은 해시로 저장되어 있다. 보고서의 분석 결과가 보고서 양식과 규칙에 맞고 단계의 상태와 문제가 기록 그대로이며, 보고서가 가리키는 출력과 화면을 읽을 수 있다. 원본 폴더는 그대로고 모델 키는 상태 폴더에 없다. 결과의 내용은 분석의 질을 뜻하지 않는다 | REQ-055,056, NFR-006; [A212](../decisions/stages.md#분석-단계) |
| TC-1718 | 단계 기록으로 보고서를 만든다. 재확인의 네 판정과 판정 없는 문제, 코드 위치가 없는 문제, `fix`와 `skip`으로 판단한 도구 결과, 문제로 이어진 Opengrep 결과와 비밀정보 결과, 부하 테스트에서 틀어진 값과 사라진 데이터, 기록이 없는 단계, 이름을 모르는 목록, 사람이 숨긴 문제. 코드 포함과 미포함의 JSON·Markdown·HTML, 문제의 수정 요청문 | 문제마다 발견 하나이고 결과 항목 여섯 가운데 한 자리에 있다. 수는 목록을 센 값과 같다. `wrong`은 접고 `unconfirmed`는 확인된 문제 아래에 둔다. `skip`은 이유와 함께 참고로 가고, 확인된 문제의 Opengrep 결과는 기본 목록에 있으며, 비밀정보 결과의 자리는 바뀌지 않는다. 틀어지거나 사라진 값이 있는 항목은 `broken`이다. 기록이 없는 단계는 `not_done`이다. 내보낸 글은 결과 항목으로 시작하고 코드 미포함에는 단계의 글이 없다 | REQ-012,056,060; [A216, A217](../decisions/stages.md#분석-단계) |
| TC-1719 | 단계가 저장한 출력과 화면, 그 실행의 다른 산출물, 다른 실행의 파일, 내용이 바뀐 파일, 보존 정리가 지운 파일을 ID로 읽는다. 작은 앱의 보고서를 정답과 견주어 채점한다: 위치로만 짝지은 문제, 읽고 정한 짝, 틀림으로 끝난 문제, 상태가 기록과 맞지 않는 보고서, 정답이 든 폴더 | 앞의 둘만 글과 그림으로 나온다. 다른 산출물과 다른 실행의 파일은 404, 바뀐 파일은 500, 지운 파일은 410이다. 심어 둔 문제마다 찾음이나 못 찾음이 나오고 맞지 않는 곳의 수가 나온다. 정답이 든 폴더는 채점하지 않는다. [전후 비교](../EVALUATION.md#같은-대상의-전후-보고서-집계)는 반복 실행을 따로 세고 미판정이나 분모가 0인 경우를 통과로 표시하지 않는다 | REQ-027,060, NFR-006; [A218](../decisions/stages.md#분석-단계), [A204](../decisions/stages.md#분석-단계) |
| TC-1755 | 양식이 정한 수(60)를 넘는 약속, 같은 이름으로 다시 적은 약속 | 넘는 기록은 상한과 합치는 법을 답하며 거절한다. 같은 이름은 바꿔 넣는다 | REQ-056,061; [A228](../decisions/stages.md#분석-단계) |
| TC-1756 | 점검 항목의 결과에 테스트 전체를 돌린 번호만 적음, 따로 돌린 번호를 함께 적음, 따로 돌린 번호를 전체 실행으로 적음 | 첫째와 셋째를 거절하고 둘째를 넣는다. 앞 대화가 남긴 전체 실행도 같다 | REQ-056; [A228](../decisions/stages.md#분석-단계) |
| TC-1757 | 묶음으로 나눈 단계의 둘째 대화, 길이 상한을 넘는 앞 기록, 문제 재확인의 둘째 대화 | 앞 대화의 기록을 받고, 넘으면 오래된 것부터 줄이고 수를 적으며 문제는 모두 남긴다. 재확인은 다른 문제의 판정을 받지 않는다. 제외 전 대조에서만 그 문제 자체의 잠정 판정을 받는다 | REQ-055; [A228](../decisions/stages.md#분석-단계) |
| TC-1774 | 끝난 단계가 넷(했음, 일부, 못 함, 해당 없음), 진행 중인 대화가 여덟 가운데 셋째인 단계, 작업이 실패한 단계, 게시 전의 종합, 다시 시도한 실행. 표지가 없는 작업을 받은 노드 | 진행 응답이 단계마다 기록의 결과를 주고 작업 상태는 그대로다. 대화 번호는 진행 중인 단계에만 있다. 실패한 단계, 게시 전의 종합, 이전 시도에는 값이 없다. 표지가 없으면 노드는 둘 다 보내지 않는다 | REQ-016,055; [A219](../decisions/stages.md#분석-단계) |
| TC-1775 | `stages`로 요청한 실행, 기본 방식의 실행, 분석 방식이 적히지 않은 실행의 목록 | 앞의 둘은 `profile`과 분석 방식의 이름이 있고 마지막은 null이며 화면에 그 줄이 없다 | REQ-016; [A219](../decisions/stages.md#분석-단계) |
| TC-1776 | 모델 없이 끝난 분석: 도구가 결과를 낸 것과 내지 않은 것. 단계에 넘기는 상한을 넘는 결과 | 앞은 `done`이 0이고 `total`이 넘길 결과의 수이며 "도구 결과 6개를 읽지 못함"이다. 뒤는 `total`도 0이고 "도구 결과 없음"과 "판정 미실행"을 함께 보인다. `total`은 상한을 넘지 않는다 | REQ-060; [A219](../decisions/stages.md#분석-단계) |
| TC-1777 | `exclude`가 모듈 하나, 언어 하나를 통째로 빼는 저장소. 제외된 소스가 없는 모듈을 적은 기록, 표지가 없는 작업 | 보고서, 화면, Markdown·HTML이 모듈의 언어와 경로를 적는다. 맞지 않는 기록은 결과 manifest를 거절한다. 표지가 없으면 계획은 같고 기록에 적지 않는다 | REQ-007,060; [A219](../decisions/stages.md#분석-단계), [A220](../decisions/analyzers.md#분석기) |
| TC-1810 | 맡은 약속과 점검 항목에 모두 결과를 적고 `partial`로 끝낸 대화. 하나를 `not_tried`로 적은 대화, `not_done`으로 끝낸 대화 | 앞은 `done`이고 대화가 적은 이유가 단계 기록에 남는다. 나머지는 `partial`이고 대화의 이유가 보인다 | REQ-056; [A240](../decisions/stages.md#분석-단계) |
| TC-1811 | 첫 답이 화면 하나의 답보다 오래 걸리는 브라우저 | 뜰 때까지 기다리고, 뜬 뒤에는 화면마다 정한 시간만 기다린다 | REQ-055; [A206](../decisions/stages.md#분석-단계) |
| TC-1812 | 다시 확인할 문제가 남았는데 분석 시간이 종합 몫만 남은 때 | 재확인 대화를 열지 않고 문제는 `unconfirmed`로, 단계의 이유에 시간이 남는다. 종합은 대화를 갖는다. 상세 검토는 남은 문서 대조와 최초 판정 시간을 남긴다. 최초 판정과 실행 QA는 적용할 검사와 후속 판정, 편집 시간을 남긴다. 최초 판정이 미완료여도 후보와 이미 받은 근거를 남기고 적용 가능한 QA와 편집을 계속한다. 적용하지 않거나 실행 권한이나 작업 사본이 없어 수행할 수 없는 검사에는 시간을 남기지 않는다. 먼저 요청한 묶음과 그 안의 순서를 보존한다. 배정 대기 만료 시 이미 확인한 결과를 유지하고 나머지를 미완료로 남긴다 | REQ-056; [A214](../decisions/stages.md#분석-단계) |
| TC-1813 | 연결은 받고 아무것도 보내지 않는 모델 서버 | 첫 메시지가 5분 뒤 끊기고 이어 보내지 않는다. 단계의 이유는 "모델이 5분 넘게 아무것도 보내지 않았다"이고 세션을 잃었다고 하지 않는다 | REQ-055,056; [A214](../decisions/stages.md#분석-단계) |
| TC-1814 | 써 볼 항목 11개와 위험한 코드 3개가 섞인 점검 목록, 60개인 목록, 위험한 코드만 있는 목록. 묶음의 크기가 음수이거나 묶음으로 나누지 않는 단계에 적힘 | 앱 단계가 써 볼 항목을 10개씩 맡고 위험한 코드는 옆 항목과 함께 간다. 위험한 코드뿐이면 모두 센다. 잘못 적은 크기는 지침을 읽을 때 거절한다 | REQ-055; [A242](../decisions/stages.md#분석-단계) |
| TC-1815 | 앞 대화가 못 해 본 항목이 있는 앱 단계의 뒤 대화 | 뒤 대화는 자기 몫만 답하고 `done`으로 끝낼 수 있다. 단계 전체는 `partial`이다 | REQ-055,056; [A242](../decisions/stages.md#분석-단계) |
| TC-1816 | `done`이 돌아오자 남은 항목을 모두 `not_tried`로 적고 `partial`로 끝낸 대화. 결과가 없는 항목이 함께 남은 대화 | 한 번 돌려보내며 항목마다 적은 이유를 보인다. 해 보고 같은 `id`로 적으면 바뀐다. 두 번째 `partial`은 받고 단계는 남은 것이 있으면 `partial`이다 | REQ-056; [A243](../decisions/stages.md#분석-단계) |
| TC-1817 | 대화에 남은 시간이 5분 아래일 때의 `done`과 `partial`. `not_tried`가 없는 단계의 같은 끝내기 | 앞은 바로 받는다. 뒤는 `done`을 두 번 돌려보내고 `partial`은 받는다 | REQ-056; [A243](../decisions/stages.md#분석-단계) |
| TC-1818 | 점검 항목이 10개를 넘는 앱 단계 | 대화마다 몇 번째인지 알리고 앞 대화의 기록을 받으며 자기 몫만 적는다. 단계가 끝나면 모든 항목에 결과가 있다 | REQ-055; [A242](../decisions/stages.md#분석-단계) |
| TC-1819 | 앱 단계의 첫 대화가 PostgreSQL에 자료를 넣고 끄지 않은 채 끝남. 뒤 대화와 다음 단계가 DB를 띄움 | 뒤 대화의 DB에 자료가 있고 답이 그렇게 말한다. 같은 대화의 둘째 DB와 다음 단계의 DB는 비어 있다 | REQ-055,057; [A242](../decisions/stages.md#분석-단계) |
| TC-1820 | 두 대화가 같은 이름으로 화면을 저장하고 기록에 그 이름을 적음 | 파일이 둘 다 남고, 기록과 보고서가 각자 저장한 화면을 가리킨다 | REQ-055,060; [A242](../decisions/stages.md#분석-단계) |
| TC-1821 | 써 본 화면 항목에 저장한 화면이 없음. 브라우저가 없는 노드, 데스크톱 앱만 있는 프로젝트 | 브라우저가 있으면 항목의 이름을 한 번 알리고 두 번째 끝내기는 받는다. 상태는 그대로다. 나머지는 묻지 않는다 | REQ-055,056; [A243](../decisions/stages.md#분석-단계) |
| TC-1822 | 소스와 설정이 그대로인 예약 실행. 직전 분석에 끊긴 단계(모델 서버 끊김, 대화 시간 한도, 분석 시간 한도, 복구 뒤 시작 못 함), 여러 대화 중 하나만 끊긴 단계, 맡은 것이 남은 단계(재확인의 상한만 넘은 것은 TC-1824), 기록이 없는 단계, 처음 보는 규칙의 단계가 있음 | 모두 다시 분석하고 `inputs_reason`이 `basis_report_not_repeatable:stage:<단계>:<규칙>`이다. 다시 따지지 못한 문제가 있는 재확인은 다른 대화가 `partial`로 끝냈어도 `stage_incomplete`다 | REQ-044,055; [A244](../decisions/stages.md#분석-단계) |
| TC-1823 | 같은 예약 실행. 직전 분석의 단계가 모두 했음이나 해당 없음이거나, 모델이 스스로 `partial`이나 `not_done`으로 끝냈거나, 모델 미설정이나 저장소 코드 미허용으로 하지 못함. 단계 기록이 없는 이전 보고서 | 생략한다. 명령 없이 한 단계의 한계는 실행을 허가하지 않아 못 한 단계가 있을 때만 받는다. 이전 보고서의 판단은 그대로다 | REQ-044,055; [A244](../decisions/stages.md#분석-단계) |
| TC-1824 | 다시 따질 문제가 상한(100개)을 넘은 문제 재확인. 대화가 모두 `done`으로 끝난 것, 판정을 남기지 못한 대화가 함께 있는 것, `partial`로 끝낸 대화가 함께 있는 것 | 셋 다 단계는 `partial`이고 이유에 다시 따지지 못한 문제의 수가 있다. 첫째만 규칙이 `stage_over_limit`이고, 소스와 설정이 그대로인 다음 예약 실행을 생략한다. 나머지는 `stage_incomplete`이고 다시 분석한다 | REQ-044,055; [A244](../decisions/stages.md#분석-단계) |
| TC-1825 | 그림을 본 앱 대화가 끊겨 남은 일을 그림 없이 함. 상태 400, 413, 503. 남은 일에 브라우저를 쓴 것과 쓰지 않은 것. 뒤에 같은 단계의 다음 묶음, 부하 테스트, 브라우저를 쓰는 재확인이 이어짐 | 400과 413 뒤의 대화는 모두 그림이 없고, 503 뒤의 대화는 다시 그림을 본다. 그림 없이 브라우저를 쓴 단계만 한계 `stage_held_without_pictures:<끊긴 코드>`를 한 번 남기고, 보고서의 `limitations`에 문구와 함께 한 번 실린다. 소스와 설정이 그대로인 다음 예약 실행은 `model_request_refused`면 생략하고, `model_unavailable`이면 단계가 모두 `done`이어도 분석한다(`inputs_reason`은 `basis_report_not_repeatable:limitation:stage_held_without_pictures`) | REQ-044,055; [A245](../decisions/stages.md#분석-단계) |
| TC-1826 | 앱 실행·QA의 대화가 화면을 메시지 둘에 걸쳐 10개 저장함. 모델 서버는 요청 하나에 그림을 8개까지 받음 | 그림은 8개만 보이고 거절이 없다. 9번째부터의 답은 저장한 이름, 화면의 글, 그림을 다 보았다는 말을 담고, 화면은 모두 저장되어 기록의 근거가 된다. 답이 남은 수를 알린다. 다음 대화는 다시 8개다 | REQ-055; [A245](../decisions/stages.md#분석-단계) |
| TC-1827 | 같은 대화. 모델 서버는 요청 하나에 그림을 2개까지 받음 | 끊긴 대화가 남긴 항목만 그림 없는 새 대화가 받아 끝내고 단계는 `done`이다. 새 대화는 앞 대화의 기록을 본다. 뒤 단계의 대화도 그림이 없고 도구 설명이 그렇게 말한다. 대화 번호를 새로 알리지 않는다 | REQ-055; [A245](../decisions/stages.md#분석-단계) |
| TC-1828 | 그림 없는 새 대화도 끊김. 상태 400, 413, 503, 429. 남은 시간이 없음, 맡은 것에 모두 결과가 있음, 세 묶음이 이어서 끊김 | 400과 413은 기다리지 않고 한 번 더 물은 뒤 "모델 서버가 요청을 받지 않았다"로 끝난다. 503은 두 대화를 합쳐 한 번만 기다린다. 429, 남은 시간이 없음, 남은 것이 없음은 새 대화를 열지 않는다. 두 대화를 실패 하나로 세어 세 묶음 뒤에 남은 대화를 열지 않는다 | REQ-055; [A245](../decisions/stages.md#분석-단계), [A214](../decisions/stages.md#분석-단계) |
| TC-1829 | 실제 OpenCode 2.x와 그림의 수를 세어 400을 주는 가짜 upstream. 세션 하나(`TestLiveServerRefusesPictures`), 열세 단계(`--stages`)에서 화면을 아홉 번 저장하는 앱 단계 | 요청마다 앞 그림이 다시 실리고, 넘은 요청과 그 세션의 다음 메시지가 바로 `model_unavailable`과 상태 400으로 끝난다. 8개까지 받는 서버에서는 앱 단계가 대화 하나로, 2개까지 받는 서버에서는 끊긴 대화와 그림 없는 대화로 끝나고 화면은 모두 저장된다 | REQ-055; [A245](../decisions/stages.md#분석-단계) |
| TC-1846 | 비밀값이 첫 줄, 마지막 줄, 다른 줄에 또 있는 글. 값이 낱말처럼 생김, 따옴표나 사용자 이름이 붙음, 8자보다 짧음, 짧은 조각이 있음. 보고된 값이 이웃 줄로 이어짐, 같은 줄이나 다른 줄에 비밀번호가 더 있음(낱말, `.`이나 괄호가 든 값, `none-`으로 시작하는 값, 함수 호출). 그 값이 이름 없는 줄에 또 나옴, 낱말임, 다음 줄이나 블록, 괄호, 여러 줄 문자열에 있음. 개인 키, `Authorization` 헤더, 헤더 예시와 `password: true`가 있는 안내 문서, 자리가 맞지 않는 보고, 절반 넘게 비밀값인 글 | 그 줄, 값이나 그 조각이 있는 줄, 비밀번호나 토큰이라는 이름 뒤에 `=`나 `:`가 있는 줄은 모두 `[REDACTED]`가 된다. 이름이 받은 값은 낱말이나 짧은 글이 아니면 다른 줄에서도 가려진다. 줄 수와 다른 줄은 그대로다. 값이나 조각이 짧으면, 값이 그 줄에서 끝나지 않으면, 보고의 자리가 글과 맞지 않으면, 절반 넘게 가려지면 글을 주지 않는다 | REQ-011, NFR-006; [A251](../decisions/stages.md#분석-단계) |
| TC-1847 | 비밀정보 검사의 관찰. 값의 자리를 넘긴 완전한 성공, 자리가 없음, 읽음 증명이 없음, 부분 결과, 실패, 다른 해시, 위치 없음, `withheld_from_model`에 있음 | 첫째만 줄을 가리고 나머지는 파일을 통째로 뺀다. 한 파일에서 찾은 값과 그 조각이 있는 줄은 다른 파일에서도 가려진다. 낱말로 된 사용자 이름은 가려지지 않고, `토큰:x-oauth-basic`의 토큰은 가려진다. 정확히 아는 값이 먼저 등록된다. 자리를 몰라도 명령의 출력에서 가리던 값은 자리를 알 때도 모두 가린다. 이름이 인증정보인 파일은 열지 않는다 | REQ-011, NFR-006; [A251](../decisions/stages.md#분석-단계) |
| TC-1848 | gitleaks의 보통 검사와 읽음 검사가 같은 줄을 보고함, 한쪽만 보고함, 읽음 검사가 더 길게 보고함, 값 앞뒤의 길이가 없음, entropy나 열이 글과 맞지 않음, 한 글자 옆인데 entropy는 같음, 한 조각보다 큰 파일, 시험하지 않은 gitleaks 판, 실패한 검사 | 같은 줄을 보고하고 글이 맞는 관찰에만 값의 자리가 있다. 산출물에는 값이 없고 envelope에는 자리도 없다. 큰 파일, 시험하지 않은 판, 실패한 검사는 자리를 넘기지 않는다 | REQ-007,011; [A251](../decisions/stages.md#분석-단계) |
| TC-1849 | 실제 gitleaks. 비밀값이 첫 줄, 줄바꿈 없는 마지막 줄, CRLF, 빈 줄 뒤, 탭 뒤, 한글 뒤, 이름의 다음 줄, 한 줄에 둘, JSON, `curl -u`, 여러 줄 개인 키, 다른 파일에 있음(`CODEYE_TEST_GITLEAKS`가 있을 때) | 읽을 수 있는 파일은 비밀값이 있는 줄만 바뀌고 줄 수가 같다. 비밀값도 그 뒷부분도 나오지 않는다. 비밀값뿐인 파일, base64 안의 값, allowlist 파일, 한 조각을 넘는 파일, 두 검사의 줄이 다른 파일, 사용자 이름이 짧은 `curl -u`가 있는 파일, 값이 이어지는 파일은 읽지 못한다 | REQ-007,011; [A251](../decisions/stages.md#분석-단계) |
| TC-1850 | 비밀값이 있는 설정 파일, 헤더 예시가 있는 문서, 같은 값이 있는 다른 파일을 단계의 모델이 읽고 찾음 | 다른 줄은 원본 번호로 나오고, 값은 읽기, 검색, 첫 메시지, 기록 어디에도 없다. 읽기의 끝에 가린 줄의 수가 있다. 그런 줄을 본 단계만 `model_input_secret_lines_hidden`을 남기고, 예약 실행의 생략을 막지 않는다. 보고서의 발췌는 그 파일의 원문을 싣지 않는다 | REQ-011,057, NFR-006; [A251](../decisions/stages.md#분석-단계) |
| TC-1851 | 자격증명 모양이 한 줄 있는 문서와 그런 줄뿐인 문서의 문서 탐색 | 앞의 문서는 `selected`이고 줄 수가 있다. 뒤의 문서는 `credential_like_content`로 빠진다 | REQ-011; [A251](../decisions/stages.md#분석-단계) |
| TC-1852 | 받기를 끈 job과 켠 job의 없는 패키지(`tsc`·`eslint`의 `TestMissingPackageIsAFailureUnlessDownloadsAreOff`, `rustpack`의 `TestMissingCrateIsAFailureUnlessDownloadsAreOff`, 재생과 실제 도구 시험의 `gap`·`nodeps`). cargo가 crates.io, 다른 레지스트리, Git에서 찾지 못함, 경로와 vendor 디렉터리에 없음, 맞는 버전이 없음, 다른 오류가 함께 있음. tsc에 문법 오류나 어긋난 종료 코드가 함께 있음, 저장소 안의 파일이 없음 | 받기를 끈 job에서 받아야 하는 패키지만 없으면 `unsupported`(`dependency_download_disabled`)이고 처리 파일은 null이다. 나머지는 `failed`(`dependency_unavailable`)다. 미지원만 예약 생략의 기준이 될 수 있다 | REQ-044, REQ-013; [A252](../decisions/analyzers.md#분석기) |
| TC-1853 | `.codeye.yml`이 폴더를 제외함. PR이 제외한 파일과 다른 파일을 바꿈, 제외한 폴더 안으로·밖으로·안에서 이름을 바꿈, 그 안으로 베낌, 변경을 계산하지 못해 GitHub의 목록을 씀, 제외한 바뀐 파일에서 비밀값을 찾음, 제외한 문서와 다른 문서가 있음 | 단계는 제외하지 않은 파일과 문서의 이름과 수만 받는다. 제외한 폴더로 옮긴 파일은 옛 이름이 지워진 것으로 받는다. 제외한 파일의 비밀값에는 `F` 번호가 붙고 그 위치는 이 PR의 변경이다. 단계 기록은 PR이 바꾼 파일을 모두 센다 | REQ-051; [A114](../decisions/execution.md#소스와-실행) |
| TC-1854 | 공급자가 입력 가운데 캐시에서 읽은 토큰을 알려 줌(실제 OpenCode와 루프백 모델 서버, 입력 50 중 40) | 대화의 `usage`가 캐시에 들지 않은 입력 10과 `cache_read` 40을 따로 적는다. 여러 메시지와 끊긴 메시지에서도 더한다 | REQ-056; [단계 기록](../EXECUTION.md#단계-기록) |
| TC-1855 | 통로로 GitHub의 릴리스 파일, 소스 묶음, 설치 스크립트, 릴리스 조회와 Playwright의 브라우저를 받음(다른 호스트로 넘겨 보내는 가짜 서버). 목록에 없는 이웃 호스트, GitHub의 다른 포트, 오프라인 노드 | 넘겨 보낸 곳까지 열려 끝까지 받는다. 목록에 없는 호스트와 443이 아닌 포트는 `host_not_listed`로 거절되고 기록에 남는다. 오프라인이면 모두 거절된다 | REQ-057; [A253](../decisions/stages.md#분석-단계) |
| TC-1856 | 준비 단계가 통로로 받아 홈에 둔 프로그램을 통로가 없는 다음 단계에서 실행 | 그대로 실행된다. 다음 단계에서 같은 주소로 받는 것은 실패한다 | REQ-057; [A253](../decisions/stages.md#분석-단계) |
| TC-1857 | 공개 주소를 여는 통로, 운영자 registry만 여는 통로, 통로가 없는 공간의 환경변수와 `run` 도구의 설명 | 브라우저를 함께 받는 패키지의 건너뛰기 변수는 셋 모두에 있다. Electron의 실행 파일과 uv의 Python은 공개 주소가 열렸을 때만 받는다. 도구의 설명은 그 단계에서 닿는 곳을 말하고, 공개 주소가 닫혀 있으면 GitHub를 말하지 않는다 | REQ-057; [A253](../decisions/stages.md#분석-단계) |
| TC-1858 | 한 분석의 두 단계와 다른 분석이 `/etc/machine-id`를 읽음 | 32자리 16진수다. 한 분석의 단계는 같은 값을, 다른 분석은 다른 값을 본다. 노드의 값이 아니다 | REQ-057; [A254](../decisions/stages.md#분석-단계) |
| TC-1859 | 통로로 연 연결과 운영자의 `http://` registry로 주고받음. 단계가 끝날 때까지 보내고 있음, 요청을 받은 서버가 답하지 않음, 목록에 없는 이름을 기록의 상한보다 많이 물음, 요청이 거절됨. 이 값이 없는 예전 단계 기록을 읽음 | 단계 기록의 `connections`가 주소마다 실제로 옮긴 만큼 보낸 양과 받은 양을 적는다. 연 주소는 기록에서 빠지지 않고, 거절된 주소는 0이다. 예전 기록은 그대로 열린다 | REQ-057; [A253](../decisions/stages.md#분석-단계) |
| TC-1865 | 테스트와 앱 실행·QA의 대화. 받은 항목에 모두 결과가 있고 실패한 항목, 찾은 문제, 저장하지 않은 화면을 이유로 `partial`로 끝낸 것. 항목 하나를 남기거나 `not_tried`로 적은 것. 여러 대화 가운데 하나만 남긴 것 | 첫째는 그 몫이 끝난 것이고 대화가 적은 이유가 단계 기록에 남는다. 나머지는 `partial`이다. 규칙은 `partial`이라 한 대화가 있으면 `stage_reported`, 모두 `done`이라 했으면 `stage_incomplete`다 | REQ-055,056; [A256](../decisions/stages.md#분석-단계) |
| TC-1866 | 돌리지 못한 테스트를 두고 `done`이나 `partial`로 끝낸 대화. 같은 이름으로 다시 돌려 적은 대화, 그 테스트를 적지 않은 다른 묶음의 대화, 남은 시간이 5분 아래인 대화, `not_done`으로 끝낸 대화 | 그것을 적은 대화만 한 번 돌려보내고, 답에 테스트의 이름, 명령 번호, 적은 이유가 있다. 두 번째 끝내기는 받는다. 나머지 대화는 이 이유로 돌려보내지 않는다 | REQ-055; [A256](../decisions/stages.md#분석-단계) |
| TC-1867 | 돌리지 못한 테스트만 남은 테스트 단계. 대화가 모두 `done`이라 한 것, 하나가 `partial`이라 한 것, 나중에 돌려 `pass`나 `fail`로 적은 것. 소스와 설정이 그대로인 다음 예약 실행 | 규칙은 차례로 `stage_tests_not_run`, `stage_reported`이고 상태는 `partial`이다. 셋째는 `done`이다. 예약 실행은 모두 생략한다. 보고서가 다른 이유로도 `partial`이면 그 이유로 판단한다 | REQ-044,055; [A256](../decisions/stages.md#분석-단계) |
| TC-1868 | 다시 따질 문제가 101개. 가장 가벼운 문제가 목록의 맨 앞에 있음 | 심각한 100개를 문제마다 대화 하나로 다시 따진다. 남은 하나는 가장 가벼운 문제고, 판정은 `unconfirmed`, 이유는 100개를 넘었다는 말이다 | REQ-055; [A257](../decisions/stages.md#분석-단계) |
| TC-1869 | 재확인을 하는 동안 종합의 몫을 뺀 시간을 다 씀. 심각도가 다른 문제 넷 가운데 둘을 따진 뒤임 | 심각한 둘만 판정이 있고 가벼운 둘은 시간 한도를 이유로 `unconfirmed`다. 단계는 `partial`이고 종합의 대화가 열린다 | REQ-055; [A257](../decisions/stages.md#분석-단계) |
| TC-1870 | 4 MiB가 넘는 설명서와 자료 파일이 있는 프로젝트. 명령이 없는 문서 읽기 단계가 설명서의 55,000번째 줄을 찾고 그 둘레를 읽음. 자료 파일이 이름 순서로 코드보다 앞에 있음, 8 MiB가 넘는 파일을 읽음 | 찾은 줄과 읽은 줄이 원본 번호로 나온다. 한 번에 나가는 양은 짧은 파일과 같고 이어 읽을 줄을 알린다. 찾기는 512 KiB가 넘는 파일을 다른 파일 뒤에 본다. 8 MiB가 넘으면 `file_too_large`다 | REQ-055,057; [A258](../decisions/stages.md#분석-단계) |
| TC-1871 | 600 KiB가 넘는 문서의 끝 가까이에 있는 헤더 예시, 그 값이 또 나오는 줄, 다른 파일에서 보고된 값. 값의 자리를 모르는 보고가 있는 2 MiB가 넘는 파일 | 문서는 그 세 줄만 `[REDACTED]`이고 줄 번호가 그대로다. 뒤의 파일은 통째로 빠지고, 거기서 찾은 값은 다른 파일과 명령의 출력에서 가려진다 | REQ-011, NFR-006; [A258](../decisions/stages.md#분석-단계) |
| TC-1872 | 단계의 기록이 512 KiB가 넘는 문서의 줄을 위치로 댐. 원문 묶음을 만들다 시간이 다 됨 | 기록을 받는다. 원문 묶음에는 그 위치가 원문으로도, 자리가 없어 뺀 것으로도 들어가지 않고 다른 파일의 원문은 그대로 있다 | REQ-055,056; [A258](../decisions/stages.md#분석-단계) |
| TC-1873 | 종합의 글과 먼저 볼 문제의 이유에 양식의 낱말(`partial`, `severity`)이나 이 분석의 명령 번호가 있음. 같은 글이 다시 옴, 다시 적지 않고 단계를 끝냄. 낱말을 백틱으로 감싼 글, 프로젝트의 이름(`state_dir`, `test_deploy`, `write_issues`)이 있는 글, 영어로만 쓴 글, 대화에 남은 시간이 5분 아래일 때 온 글 | 글마다 한 번 돌려보내고 답에 낱말마다 대신 쓸 우리말이 있다. 글은 기록에 있고, 다시 온 글은 받는다. 다시 적지 않아도 단계는 `done`이다. 뒤의 네 글은 돌려보내지 않는다. 양식의 낱말은 하나도 빠짐없이 찾는 것과 찾지 않는 것으로 나뉘어 있다 | REQ-055,056; [A259](../decisions/stages.md#분석-단계) |
| TC-1874 | 단계를 끝내는 이유나 푸는 방법에 양식의 낱말이 있음. 남은 일도 있음, 같은 이유로 다시 끝냄, 다시 끝내지 않음, 시간이 다 됨, 모델이 답하지 않음, 남은 시간이 5분 아래임. 플랫폼이 이유에 적는 남은 일 | 남은 일로 먼저 돌려보내고 낱말로는 대화마다 한 번 돌려보낸다. 남은 시간이 5분 아래면 그대로 받는다. 다시 끝내지 않은 대화는 처음 말한 상태와 이유로 끝나고, 더 묻거나 기다리지 않는다. 플랫폼은 목록, 단계, 결과 항목을 보고서에 보이는 이름으로 적는다 | REQ-055,056; [A259](../decisions/stages.md#분석-단계) |
| TC-1875 | 보고서의 못 한 것. 돌리지 못했다고 적고 같은 이름으로 나중에 돌린 테스트, 돌리지 못한 채 남은 테스트 | 남은 테스트만 이유와 함께 못 한 것에 있다 | REQ-055,056; [A256](../decisions/stages.md#분석-단계) |

### 격리 공간과 명령 도구의 시험

실제 공간을 여는 시험이다. user namespace를 막은 머신에서는 이유와 함께 건너뛰고, `scripts/test_postgres.py`는 실행했는지 건너뛰었는지를 출력에 적는다. CI는 `CODEYE_REQUIRE_SPACE=1`로 돌려 건너뛰면 실패로 본다. 코드는 [`internal/worker/space`](../../internal/worker/space)와 [`internal/worker/stagetools`](../../internal/worker/stagetools)에 있다.

| 시험 | 수용 시험 | 남은 부분 |
|---|---|---|
| `TestCommandsSeeOnlyWhatTheSpaceShows`, `TestAHiddenPathOfTheSystemIsCovered`, `TestCommandsHoldNoPrivilege`, `TestCommandsReachOnlyTheInnerLoopback`, `TestPlanShowsNothingElseOfTheNode`, `TestTheExecutableOpensASpaceWithItself` | TC-1660 | 없음 |
| `TestPackagesComeThroughTheGateway`, `TestGateway*`, `TestPublicAddressesOnly` | TC-1661 | 없음 |
| `TestTheEndOfASpaceEndsEverythingInIt` | TC-1662 | 없음 |
| `TestCommandRecords`, `TestACommandGoesOnUnderItsNumber`, `TestCommandsGetTheirOwnEnvironment`, `TestOutput*`, `TestOneSessionReadsAndRuns` | TC-1663 | 없음 |
| `TestProbeSaysWhatIsMissing` | TC-1664 | [아래](#단계-실행과-기록의-시험) |
| `TestRestoreListedKeepsNewFiles`(TC-1674), `TestAnalysisGoesThroughEveryStage` | TC-1671 | 다시 빌드하는 것은 다음 단계의 모델이 한다 |
| `TestOutputMasks*`, `TestOutputCut*`, `TestMaskKeepsTheNameAndDropsTheValue` | TC-1675 | 없음 |
| `TestStagesShareTheCopyTheHomeAndTheCount` | TC-1676 | 없음 |
| `TestViewServesOnlyWhatPassesTheGates`, `TestScreenWithholdsReportsAndWhatWasNotRead`, `TestSecretValuesAreWhatTheReportedLinesHold`, `TestReadFileServesLines`, `TestListFilesNamesOrCountsThem`, `TestSearchFindsLines` | TC-1677 | 없음 |
| `TestBrowserUsesAnApp`, `TestBrowserIsFoundInPathAndCaches`, `TestPicturesKeepTheirNames`, `TestCDPPairsAnswersWithCalls` | TC-1678 | 없음 |
| `TestStartAppWaitsForTheAppsAnswer`, `TestStartDatabaseGivesAnEmptyPostgres`, `TestLoad*` | TC-1679 | 없음 |
| `TestWriteFileMakesNewFilesOnly` | TC-1680 | 없음 |
| `TestADirectoryThatHoldsAHiddenPathIsNotShown`, `TestToolsShowOnlyTheirInstallation`, `TestSightFollowsLinks`, `TestTheAccountsHomeIsNotTheWorkers`, `TestEtcShowsCertificatesAndNoKeys` | TC-1681 | 없음 |
| `TestGatewayOpensWhatInstallCommandsDownload`, `TestGatewayForwardsReadsOfAPlainOperatorRegistry` | TC-1855 | 실제 GitHub와 Playwright에서 받는 것 |
| `TestPackagesComeThroughTheGateway` | TC-1856 | 실제 브라우저를 받아 여는 것 |
| `TestEnvironmentFollowsWhatMayBeFetched`, `TestCommandsGetTheirOwnEnvironment`, `TestRunSaysWhatMayBeDownloaded` | TC-1857 | 없음 |
| `TestTheMachineIDIsTheAnalysisOwn` | TC-1858 | 없음 |
| `TestProgramsMeasuredAgainInsideEachSpace`, `TestExecutableNamesWithoutPathsOrInvocation`, `TestCommandToolNamesOnlyCheckedPrograms` | TC-1939 | 없음 |
| `TestGatewayCountsEveryByteSent`, `TestGatewayCountsARequestWithoutAnAnswer`, `TestGatewayOpensOnlyTheListedRegistries`, `TestGatewayForwardsReadsOfAPlainOperatorRegistry`, `TestPackagesComeThroughTheGateway`, `TestAnalysisGoesThroughEveryStage`, `TestStageRecordRoundTrip` | TC-1859 | 없음 |

### 단계 실행과 기록의 시험

코드는 [`internal/worker/stages`](../../internal/worker/stages), [`internal/guide`](../../internal/guide), [`internal/worker/opencode`](../../internal/worker/opencode)에 있다. 모델은 정해 둔 답을 내는 대역이다. 대역의 결과는 경로의 근거이고 분석의 질의 근거가 아니다.

| 시험 | 수용 시험 | 남은 부분 |
|---|---|---|
| `TestAnalysisGoesThroughEveryStage`, `TestResultOfAnAnalysisThatCouldDoNothing`, `TestComponentKindDecidesWhatApplies` | TC-1657 | 실제 모델로 네 종류의 저장소를 분석하는 것 |
| `TestStagesWithoutTheirConditions`, `TestProviderThatWentAway`, `TestProviderThatNeverAnswered`, `TestTimeLimits`, `TestCancelledStagesKeepTheFinishedTasks` | TC-1658 | 없음 |
| `TestStatusComesFromTheRecords`, `TestPassNeedsACommandThatPassed`, `TestNumbersAreThoseOfTheOutput` | TC-1659 | 없음 |
| `TestStagesWithoutTheirConditions` | TC-1664 | 없음 |
| `TestGuideIsTheRepositoryFiles`, `TestExampleIsRecordedAndPassesTheChecker` | TC-1669 | 실제 모델로 연습용 앱을 분석하는 것 |
| `TestStagesProfile` | TC-1690 | 없음 |
| `TestAnalysisStagesMigration` | TC-1691 | 없음 |
| `TestStagedRunShowsThirteenStages`, `TestStagedRunProgress`, `TestGivenHoldsWhatTheGuideNames` | TC-1692 | 없음 |
| `TestLoadRefusesAGuideItCannotFollow` | TC-1693 | 없음 |
| `TestExampleIsRecordedAndPassesTheChecker`, `TestWrongEntryIsRefusedWithItsField` | TC-1694 | 없음 |
| `TestStatusComesFromTheRecords`, `TestMissingNamesWhatIsLeft`, `TestPassNeedsACommandThatPassed`, `TestNumbersAreThoseOfTheOutput` | TC-1695 | 없음 |
| `TestSharesFollowTheGuide`, `TestConversationsKeepToTheirShare`, `TestStatusOfManyConversations` | TC-1696 | 없음 |
| `TestStoredChecklistIsFilledInAndTrimmed` | TC-1697 | 저장한 목록을 다음 분석에 주는 것 |
| `TestComponentKindDecidesWhatApplies` | TC-1698 | 없음 |
| `TestSessionMessageWithTheCallersToolServer`, `TestAnswerBeforeFirstToolList`, `TestConversationWithALateToolList`, `TestSessionMessageEndsAfterTheModelFinished` | TC-1699 | 없음 |
| `TestToolSessionsSaysWhatIsMissing` | TC-1700 | 없음 |
| `TestFinishedSessionMessageIsScreenedForForeignRequests`, `TestUnlistedToolServerIsScreenedForForeignRequests` | TC-1701 | 없음 |
| `TestDiscardedConversationLeavesNoRecord` | TC-1702 | 없음 |
| `TestPlacesOfTheSnapshot` | TC-1703 | 없음 |
| `TestRecordingTools`, `TestFinishIsSentBackWhileSomethingIsOpen`, `TestToolsStopAtTheConversationsLimits` | TC-1704 | 없음 |
| `TestStageRecordRoundTrip` | TC-1705 | 없음 |
| `TestConversationProgramsKeepOnlyKnownNames`, `TestAppGetsPreparationAndRunResultsForEachModule` | TC-1939 | 없음 |
| `TestEvidenceOfARecord` | TC-1706 | 없음 |
| `TestSavedEvidence` | TC-1707 | 없음 |
| `TestToolResultsOfAStage`, `TestStaticRowsLeaveOutOpengrep` | TC-1708 | 없음 |
| `TestSecretsAreMaskedBeforeAnEntryIsKept`, `TestSecretOutsideATextRefusesTheEntry`, `TestRecordingToolsMaskSecrets`, `TestMaskOfFoundValues` | TC-1709 | 없음 |
| `TestPlanFollowsTheStages`, `TestWorkerPlansTheStages` | TC-1710 | 없음 |
| `TestAnalysisGoesThroughEveryStage`, `TestPromptKeepsToItsLimit` | TC-1711 | 없음 |
| `TestListTakesNoMoreThanTheFormSays` | TC-1755 | 없음 |
| `TestWholeSuiteIsNoEvidenceForOneItem` | TC-1756 | 없음 |
| `TestEarlierConversationsAreHandedOver`, `TestAnalysisGoesThroughEveryStage` | TC-1757 | 없음 |
| `TestStagesWithoutTheirConditions`, `TestAttemptModelSaysWhetherItUsesTools` | TC-1712 | 없음 |
| `TestProblemsAreArguedAgainOneByOne`, `TestStageWithNothingHandedOver`, `TestRefutationNeedsTheSameCase`, `TestRefutationNamesBothFiles`, `TestRefutationCannotSpendTheSummaryReserve` | TC-1713 | 없음 |
| `TestTheHundredMostSevereProblemsAreArguedAgain` | TC-1868 | 없음 |
| `TestRecheckOutOfTimeLeavesTheLeastSevere`, `TestRecheckLeavesTimeForTheSummary` | TC-1869 | 없음 |
| `TestConversationThatDoesNotFinish`, `TestForeignRequestVoidsTheConversation`, `TestProviderThatWentAway`, `TestProviderThatNeverAnswered`, `TestTimeLimits`, `TestNothingStartsAfterAnUnconfirmedCleanup` | TC-1714 | 없음 |
| `TestFoundSecretsReachEveryGate` | TC-1715 | 없음 |
| `TestHideTakesTheSecretAndLeavesTheLines`, `FuzzHideKeepsNoValue`, `TestReplacerTakesTheLongestValueFirst`([`secretlines`](../../internal/worker/secretlines)) | TC-1846 | 없음 |
| `TestScreenHidesOnlyLinesItIsSureOf`, `TestValuesOfOneFileAreHiddenInTheOthers`, `TestSecretValuesAreWhatTheReportedLinesHold` | TC-1847 | 없음 |
| `TestValueSpansAreOnlyThoseOfSureReports` | TC-1848 | 없음 |
| `TestRealGitleaksPlacesTheValuesToHide` | TC-1849 | 없음 |
| `TestOnlyTheLinesOfASecretAreHidden`, `TestReadSaysWhereASecretWasHidden`, `TestSourceExcerptsOfStageProblems` | TC-1850 | 없음 |
| `TestDocumentsExclusionAndUnreadable` | TC-1851 | 없음 |
| `TestMissingPackageIsAFailureUnlessDownloadsAreOff`, `TestMissingCrateIsAFailureUnlessDownloadsAreOff` | TC-1852 | 없음 |
| `TestExcludedFilesAreNotHandedToTheStages`, `TestRenamesAcrossTheExcludedFolders`, `TestSecretInAnExcludedChangedFileIsOfTheChange` | TC-1853 | 없음 |
| `TestLiveSessionCapStop`(`CODEYE_TEST_OPENCODE_BIN`이 있을 때), `TestCutMessageKeepsItsStepsAndUsage` | TC-1854 | 없음 |
| `TestCancelledStage`, `TestCancelledStagesKeepTheFinishedTasks` | TC-1716 | 없음 |
| [`scripts/stage_smoke.py`](../../scripts/stage_smoke.py), `StageModel`([`scripts/test_fake_model_upstream.py`](../../scripts/test_fake_model_upstream.py)) | TC-1717 | 없음 |

### 저장된 점검 목록의 시험

[점검 목록과 실행 방법의 저장](../EXECUTION.md#점검-목록과-실행-방법의-저장)과 [화면](../GUIDE.md#점검-목록)의 시험이다.

| TC | 상황 | 기대 | 요구 |
|---|---|---|---|
| TC-1724 | 저장된 판과 새 분석의 목록: 그대로인 항목, 위치만 바뀐 항목, 새 항목, 이유와 함께 뺀 항목, 끝까지 만들지 못한 목록 | id가 유지되고 달라진 것만 바뀐다. 이유 없이 빠진 항목은 남는다. 달라진 것이 없으면 새 판이 없다 | REQ-058; [A221](../decisions/stages.md#분석-단계) |
| TC-1725 | 사람이 더하고, 고치고, 뺀 항목이 있는 판에 분석이 다른 이름을 적거나, 항목을 빼거나, 뺀 id를 다시 적음. 분석이 시작한 뒤에 사람이 고침 | 사람의 글이 남고 위치만 바뀐다. 코드에서 사라진 항목은 찾지 못한 이유가 붙는다. 뺀 항목은 돌아오지 않는다. 나중에 고친 것 위에 합친다 | REQ-058; [A221](../decisions/stages.md#분석-단계) |
| TC-1726 | 실행 방법이 그대로, 바뀜, 실패함, 이번에 확인되지 않음. 사람이 고친 방법 | 구성 요소마다 마지막으로 된 방법이 남는다. 바뀌었으면 바뀐 필드와 앞 방법에서 실패한 명령이 남는다. 사람이 고친 방법은 그 명령이 실패했을 때만 바뀐다 | REQ-058; [A221](../decisions/stages.md#분석-단계) |
| TC-1727 | 비밀 값, 값이 붙은 설정 이름, 주소 속의 비밀번호가 든 명령과 글을 분석과 사람이 각각 넣음 | 분석의 것은 가려서 저장하고 설정은 이름만 남는다. 사람의 것은 자리와 이유로 거절하고 값은 답에 없다 | REQ-058, NFR-006; [A221](../decisions/stages.md#분석-단계) |
| TC-1728 | 사람이 보낸 목록 전체: 고침, 더함, 뺌, 되살림, 빠진 항목, 중복, 형식이 틀린 값, 한도를 넘는 수와 길이 | 앞의 넷이 한 판이 되고 새 항목은 id를 받는다. 나머지는 자리와 이유가 나오고 아무것도 저장되지 않는다 | REQ-058; [A221](../decisions/stages.md#분석-단계) |
| TC-1729 | 실제 PostgreSQL에서 판을 저장하고, 21번 넘게 고치고, 두 사람이 같은 판을 고치고, 프로젝트를 지움. 판이 없던 DB에 migration 적용 | 새 판만 더해지고 이전 판은 20개가 남는다. 늦은 쪽은 409다. 프로젝트와 함께 지워진다 | REQ-058; [A221](../decisions/stages.md#분석-단계) |
| TC-1730 | 구성원, 설정을 고칠 수 있는 사람, 구성원이 아닌 사람이 API로 읽고 고침 | 구성원은 읽고, 소유자와 manager만 고치며, 아닌 사람에게는 없는 프로젝트다. 고친 기록이 감사에 남는다. 응답이 OpenAPI와 맞는다 | REQ-018,058; [A221](../decisions/stages.md#분석-단계) |
| TC-1731 | 분석이 시작한 뒤 목록을 고침, 다시 시도함. 지난 분석과 이번의 스냅샷에서 파일이 생기고, 바뀌고, 없어짐. 견줄 스냅샷이 없음 | run은 시작할 때의 판으로 끝까지 한다. 달라진 파일이 종류와 함께 워커에 간다. 견줄 것이 없으면 그렇게 적는다 | REQ-058; [A222](../decisions/stages.md#분석-단계) |
| TC-1732 | 저장된 목록으로 점검 목록 단계를 시작함. 모델이 새 항목을 더하고, 사람이 뺀 id를 적고, 위치를 찾지 못함. 범위를 좁힌 분석 | 저장된 항목이 이미 적혀 있고 새 것만 더해진다. 뺀 id는 이유와 함께 거절된다. 다시 찾을 항목에 답이 없으면 `partial`이다. 좁힌 분석은 범위 안의 항목만 받는다 | REQ-058; [A222](../decisions/stages.md#분석-단계) |
| TC-1733 | 달라진 파일이 없는 분석. 지난 목록이 일부인 분석, 위치를 찾을 항목이 있는 분석 | 앞의 것은 모델을 부르지 않고 저장된 목록으로 `done`이다. 나머지는 대화를 연다 | REQ-058; [A222](../decisions/stages.md#분석-단계) |
| TC-1734 | 저장된 실행 방법이 있는 프로젝트의 환경 파악과 빌드 단계 | 구성 요소의 id와 저장된 방법을 받는다. 사람이 고친 방법은 그렇게 적혀 있다 | REQ-058; [A222](../decisions/stages.md#분석-단계) |
| TC-1735 | 전체 분석, pull request 분석, 범위를 좁힌 분석, 점검 목록을 하지 못한 분석의 보고서를 만듦 | 전체 분석이 `done`이나 `partial`로 목록을 만든 것만 저장된다. 실패한 명령은 앞 방법의 필드와 맞춰 남는다 | REQ-058; [A221](../decisions/stages.md#분석-단계) |
| TC-1736 | 입력이 같은 예약 실행 앞에서 사람이 목록을 고침. 분석만 목록을 저장함 | 앞은 다시 분석한다. 뒤는 건너뛴다 | REQ-018,058; [A223](../decisions/stages.md#분석-단계) |
| TC-1737 | 저장된 항목에서 나온 코드 위치 없는 문제를 다음 분석과 견줌: 다시 나옴, 같은 확인이 통과함, 확인하지 않음, 모델이나 지침이 바뀜. 저장하기 전의 분석 | 이어진 문제, 고쳐진 문제, 확인하지 못한 문제 둘로 나뉜다. 저장하기 전의 문제는 약한 식별이고 고쳐졌다고 하지 않는다 | REQ-012,058,060; [A224](../decisions/stages.md#분석-단계) |
| TC-1738 | 점검 목록 화면에서 보고, 고치고, 더하고, 빼고, 되살리고, 저장함. 보기만 하는 구성원, 빈 목록, 거절된 부분, 먼저 저장된 새 판, 요청을 보낸 뒤에도 계속한 편집 | 저장 응답이 뒤에 쓴 내용을 덮지 않는다. 다음 저장은 새 판과 새 항목의 ID로 보낸다. 삭제한 목록은 펼칠 때 만들고, 접었다 펼쳐도 되살린 항목과 편집한 값이 남는다. 저장할 값의 순서와 정리한 이름 목록까지 원래대로 돌리면 저장 단추가 사라진다. 종류별 항목에 마지막 결과가 있다. 고친 것은 한 번에 저장된다. 거절된 자리의 이름과 이유가 나오고 적은 것은 남는다. 새 판이 있으면 불러올지 묻는다. 불러오는 동안 더 고치거나 읽기가 실패하면 초안을 유지하고 다시 선택할 수 있다. 보기만 하는 구성원에게는 단추가 없다. 390px와 1440px에서 가로 스크롤이 없다 | REQ-058, NFR-005; [A221](../decisions/stages.md#분석-단계) |
| TC-1739 | TC-1717의 앱을 두 번 더 분석: 사람이 고친 뒤 같은 소스로, 화면을 고친 소스로 | 같은 소스에서는 점검 목록 단계가 모델을 부르지 않는다. 바뀐 소스에서는 새 항목만 더해지고 사람의 글과 뺀 항목은 그대로다. 저장된 방법으로 앱을 띄운다. 화면 밖 문제 하나는 이어지고 하나는 고쳐진 것으로 센다 | REQ-012,058; [A222, A224](../decisions/stages.md#분석-단계) |

| 시험 | 수용 시험 | 남은 부분 |
|---|---|---|
| [`internal/checklist`](../../internal/checklist)의 시험 | TC-1724~1728 | 없음 |
| `internal/storage/postgres`의 `TestChecklist*`, `TestAttemptChecklist`, `TestPersonsEditOfTheChecklistAnalysesAgain`, [`migrations`](../../migrations)의 `TestProjectChecklists*` | TC-1729, TC-1731, TC-1736 | 없음 |
| `internal/httpapi`의 `TestChecklist*` | TC-1730, TC-1731 | 없음 |
| `internal/worker/run`의 `TestSavedChecklist*`, `internal/worker/stages`의 `saved_test.go`, `internal/guide`의 `saved_test.go` | TC-1731~1734 | 없음 |
| `internal/reportsvc`의 `checklist_test.go` | TC-1735 | 없음 |
| `internal/report`의 `TestProblemWithoutAPlace`, `internal/history`의 `TestProblemsOfTheSavedChecklist` | TC-1737 | 없음 |
| [`ProjectChecklist.test.tsx`](../../web/src/ProjectChecklist.test.tsx), [`screens.spec.ts`](../../web/e2e/screens.spec.ts)의 "checklist" | TC-1738 | 없음 |
| [`scripts/stage_smoke.py`](../../scripts/stage_smoke.py)의 `check_saved_list` | TC-1739, TC-1666의 앞 부분, TC-1673의 QA 문제 | 없음 |
| TC-1724, TC-1726, TC-1732, TC-1739 | TC-1665, TC-1666 | 실제 모델로 분석한 두 결과 |

### 지난 분석을 이어받는 시험

[지난 분석에서 이어받는 것](../EXECUTION.md#지난-분석에서-이어받는-것)의 시험이다. 단계의 시험은 저장된 보고서에서 읽은 것으로 다음 분석을 시작하고, 정해 둔 도구 호출을 내는 가짜 대화로 끝낸다.

| TC | 상황 | 기대 | 요구 |
|---|---|---|---|
| TC-1890 | 막힌 곳, 돌리지 못한 테스트, 써 보지 않은 항목, 대조하지 못한 약속이 있는 저장된 보고서(생성기 44, 43). 없는 보고서, 해시가 다른 보고서, 읽을 수 없는 보고서, 일부 경로만 본 분석과 PR의 보고서. 범위를 좁힌 실행과 PR 실행 | 막힌 곳, 이유마다 묶은 해 보지 못한 것, 문서와 약속이 저장된 목록과 함께 간다. 소스를 견줄 수 없어도 같다. 나머지에는 `earlier`가 없고 목록은 그대로 간다 | REQ-058; [A261](../decisions/stages.md#분석-단계) |
| TC-1891 | 문제 100개, 약속 60개, 해 보지 못한 항목 100개, 막힌 곳 20개의 보고서와 가장 큰 점검 목록. 한 메시지에 다 들지 않는 긴 글 | 앞의 것은 빠지는 것 없이 한 메시지에 든다. 뒤의 것은 해 보지 못한 것, 문서, 막힌 곳 순으로 빠지고 뺀 수가 맞는다. 한도까지 채운 답이 워커의 처리기에 그대로 닿는다 | REQ-058; [A261](../decisions/stages.md#분석-단계) |
| TC-1892 | 이어받은 것이 있는 분석과 없는 분석. 달라진 파일을 다 알 수 없는 분석 | 환경 파악의 단계 기록에만 지난 분석의 id, 끝난 때, 받은 목록, 견줄 수 있었는지가 있다. 없는 분석의 단계는 이어받은 것을 말하지 않는다 | REQ-055,058; [A261](../decisions/stages.md#분석-단계) |
| TC-1893 | 지난 막힌 곳 둘을 받은 준비 단계. 둘 다 다시 적음, 둘 다 풀렸다고 적음, 하나를 말하지 않고 `done`이나 `partial`로 끝냄, `not_done`으로 끝냄, 남은 시간이 5분 아래임 | 말하지 않은 것은 이름과 지난 이유로 한 번 돌려보낸다. 그래도 남으면 `partial`이고 플랫폼이 다시 해 보지 않았다는 말과 함께 `blockers`에 옮긴다. 둘 다 풀렸으면 `done`이다. 뒤의 둘은 돌려보내지 않는다 | REQ-055,056; [A262](../decisions/stages.md#분석-단계) |
| TC-1894 | `cleared` 기록. 지난 막힌 곳이 아닌 `id`, 명령이 없거나 실패한 명령만 있는 `works`, 이유만 있는 `not_needed`. 같은 `id`를 `blockers`에도 적음. 이 목록이 없는 이전 단계 기록 | 앞의 둘은 고칠 것과 함께 거절한다. `not_needed`는 받는다. 두 목록 가운데 나중에 적은 쪽에만 있다. 이전 기록은 그대로 열린다 | REQ-056; [A262](../decisions/stages.md#분석-단계) |
| TC-1895 | 지난 막힌 곳이 있는데 준비 단계를 하지 못함: 실행 허가가 없음, 모델이 없음, 대화가 끊김. 프로젝트에 해당하지 않게 된 단계 | 셋은 막힌 곳이 그대로 남고, 몇 번을 지나도 다시 해 보지 않았다는 말이 한 번만 붙는다. 넷째에는 막힌 곳이 없다 | REQ-055,056; [A262](../decisions/stages.md#분석-단계) |
| TC-1896 | 바뀐 것이 없는 소스, 코드와 빌드 파일만 바뀐 소스, 넘긴 문서만 바뀐 소스, 약속이 없던 문서가 없어진 소스. 모델이 없는 분석 | 문서 읽기가 대화 없이 `done`이고 문서와 약속이 지난번과 같다. 구현 확인은 그 약속을 나눠 맡는다. 예약 실행의 생략은 이 단계를 대화로 끝낸 것과 같이 본다 | REQ-055,058; [A263](../decisions/stages.md#분석-단계) |
| TC-1897 | 문서 하나가 바뀌고 하나가 새로 생김. 바뀐 문서의 약속 둘 가운데 하나는 그대로고 하나는 사라짐. 새 문서를 읽지 않고 끝냄 | 나머지 문서와 약속은 적힌 채 시작한다. 읽지 않은 문서와 다시 적지 않은 약속을 한 번 알린다. 사라진 약속은 상태를 낮추지 않는다. 바뀐 문서를 끝까지 읽지 않으면 `partial`이고 그 약속은 지금 줄로 남는다 | REQ-055,058; [A263](../decisions/stages.md#분석-단계) |
| TC-1898 | 약속이 있던 문서가 없어짐, 다른 문서로 옮김, 그 대화가 끊김. 폴더로 적은 문서 가운데 하나가 바뀜, 약속의 줄이 문서의 끝을 넘음 | 모든 기록의 위치가 지금 소스에 있다. 옮긴 약속은 같은 `id`다. 폴더는 다시 읽는다. 넘은 줄은 마지막 줄이다 | REQ-055,058; [A263](../decisions/stages.md#분석-단계) |
| TC-1899 | 견줄 소스가 없음, 달라진 파일이 1,000개를 넘음, 지난 문서 읽기가 `partial`, `.codeye.yml`이 바뀜, 지금 양식에 없는 종류의 약속. 지난 약속이 60개 | 문서가 하나도 적히지 않은 채 까닭과 지난 약속의 이름을 받고 시작한다. 열어 보지 않은 문서의 약속은 남는다. 약속은 60개를 넘지 않는다 | REQ-055,058; [A263](../decisions/stages.md#분석-단계) |
| TC-1900 | 지난번에 해 보지 못한 앱 항목, 약속, 테스트, 부하 테스트. 단계가 여러 대화로 나뉨 | 그것을 맡은 대화만 이유와 함께 받는다. 돌리지 못한 테스트는 이번 기록이 생길 때까지 알린다. 준비 단계는 모두 받는다. 상태는 이번 기록으로 정한다 | REQ-055,056; [A261](../decisions/stages.md#분석-단계) |
| TC-1901 | 풀린 막힌 곳과 대화 없이 끝난 문서 읽기가 있는 보고서의 화면, Markdown, HTML | 준비 단계의 기록에 지난 분석이 적은 이름, 됨이나 필요 없어짐, 이유가 있다. 문서 읽기에 까닭이 우리말로 보이고 코드는 보이지 않는다. 대화로 끝난 단계에는 까닭이 없다 | REQ-060; [A262, A263](../decisions/stages.md#분석-단계) |
| TC-1902 | TC-1739의 두 분석. 준비 단계의 모델은 지난 막힌 곳을 말하지 않고 끝내려 함 | 두 분석 모두 바로 앞 분석을 이어받는다. 문서 읽기는 모델을 부르지 않고 문서와 약속이 앞 보고서와 같다. 준비 단계는 한 번 돌아와, 앞의 것은 막힌 곳을 다시 적고 뒤의 것은 풀렸다고 적는다 | REQ-055,058; [A261](../decisions/stages.md#분석-단계) |

| 시험 | 수용 시험 | 남은 부분 |
|---|---|---|
| `TestWhatAReportLeavesForTheNextAnalysis`, `TestWhatAReportDoesNotLeave`(`report`), `TestTheLastAnalysisGoesWithTheChecklist`(`httpapi`), `TestSavedExample`(`checklist`) | TC-1890 | 없음 |
| `TestAttemptChecklistReport`(`storage/postgres`) | TC-1890 | `CODEYE_TEST_DATABASE_URL`이 있을 때만 |
| `TestCarryLeavesOutTheLeastImportant`(`checklist`), `TestTheLastOfALargeAnalysisFits`(`httpapi`), `TestSavedChecklistReachesTheHandler`(`worker/run`) | TC-1891 | 없음 |
| `TestTheLastAnalysisIsRecordedOnce`, `TestStageRecordOfTheLastAnalysis` | TC-1892 | 없음 |
| `TestNextBuildAnswersForWhatStoppedTheLast`, `TestEarlierBlockersNeedAnAnswer` | TC-1893 | 없음 |
| `TestFinishIsNotHeldBackForTheLastAnalysisWithoutTime` | TC-1893, TC-1897 | 없음 |
| `TestEarlierBlockerIsClearedWithACommand`, `TestStageWithoutTheListOfClearedBlockers`, [`check_result.py`](../../prompts/guide/check_result.py)의 `--self-test` | TC-1894 | 없음 |
| `TestBlockersStayWithoutAConversation` | TC-1895 | 없음 |
| `TestUnchangedDocumentsAreTakenAsTheyWere`, `TestReportOfStages`(`skipbasis`) | TC-1896 | 없음 |
| `TestOnlyChangedDocumentsAreReadAgain`, `TestChangedDocumentsAreReadAgain` | TC-1897 | 없음 |
| `TestPromisesOfADocumentThatIsGone` | TC-1898 | 없음 |
| `TestDocumentsAreAllReadWhenTheChangesAreNotKnown` | TC-1899 | 없음 |
| `TestStagesAreToldWhatCouldNotBeTried` | TC-1900 | 없음 |
| `TestExportsOfAnAnalysisThatWentOn`, [`StagedReport.test.tsx`](../../web/src/analysis/StagedReport.test.tsx)의 "says what a stage took from the last analysis and what is no longer in the way" | TC-1901 | 없음 |
| [`scripts/stage_smoke.py`](../../scripts/stage_smoke.py)의 `check_went_on` | TC-1902 | 실제 OpenCode 2.x가 있을 때만. CI에는 없다 |

### 드문 문제를 접는 시험

[얼마나 자주 생기는지와 접은 문제](../REPORT.md#folded-problems)의 시험이다. 규칙은 [`standing.go`](../../internal/guide/standing.go)와 [`check_result.py`](../../prompts/guide/check_result.py)에 있고, 둘은 같은 표([`standing.json`](../../internal/guide/testdata/standing.json))로 시험한다.

| TC | 상황 | 기대 | 요구 |
|---|---|---|---|
| TC-1905 | 심각도, 얼마나 자주 생기는지, 결과 항목, 재확인의 판정을 서로 다르게 짝지은 문제. 재확인이 심각도나 `occurs`를 바꾼 문제, 약속도 해도 없는 취약점, 이 값이 없는 옛 기록 | `rare`와 `none`만 접는다. 취약점은 `none`만 접는다. `high`와 `critical`, 값이 없는 문제는 접지 않는다. 재확인의 값이 앞 단계의 값보다 먼저다. 두 코드가 문제마다 같은 자리에 둔다 | REQ-059; [A264](../decisions/stages.md#분석-단계) |
| TC-1906 | 종합 단계. 확인된 문제, 확인 못 한 문제, 접은 문제, 틀린 문제, 변경 밖의 문제가 섞인 기록. 접지 않은 확인된 문제가 없는 기록, 접은 문제만 있는 기록, 문제가 없는 기록. 후보가 아닌 문제를 먼저 볼 문제로 적음 | 접지 않은 확인된 문제만 심각한 것, 약속을 어긴 것, 자주 생기는 것 차례로 받는다. 없으면 접지 않은 확인 못 한 문제, 그것도 없으면 접은 문제를 받는다. 틀린 문제와 변경 밖의 문제는 받지 않는다. 후보가 아닌 문제는 받은 후보와 함께 거절한다 | REQ-055,056; [A265](../decisions/stages.md#분석-단계) |
| TC-1907 | 심각도가 다른 문제들과 보강할 부분의 재확인. 한도보다 많은 문제 | 보강할 부분은 다른 문제를 모두 따진 뒤에 심각한 것부터 한 대화에 하나씩 한다. 한도를 넘으면 가장 가벼운 보강할 부분이 남는다. 판정이 없는 보강할 부분이 있으면 단계를 끝내기 전에 알린다 | REQ-059; [A265](../decisions/stages.md#분석-단계) |
| TC-1908 | 단계 기록으로 만든 보고서. 확인된 문제, 확인 못 한 문제, 접은 문제, 네 판정과 판정 없음의 보강할 부분, 접은 문제로 이어진 도구 결과 | `finding_ids`가 확인된 것, 확인 못 한 것, 접은 것 순이고 묶음마다 심각한 것, 약속을 어긴 것, 자주 생기는 것이 앞에 온다. 접은 수는 `folded`에만 있고 `count`에 든다. 보강할 부분도 틀리면 `wrong_finding_ids`로 가고 판정이 없으면 확인 못 함이다. 접은 문제와 그 도구 결과는 먼저 확인할 항목에 없다. 비밀정보 결과는 남는다 | REQ-056,059,060; [A264](../decisions/stages.md#분석-단계) |
| TC-1909 | `occurs`가 없는 단계 기록. 저장된 생성기 43의 보고서. 세지 않은 접은 문제, 자주 생기는데 접은 문제, 다른 문제의 위에 있는 접은 문제, 확인된 문제의 위에 있는 확인 못 한 문제, 판정이 없는 보강할 부분, 정한 값이 아닌 `occurs`, 생성기 43의 보고서에 적힌 `folded` | 첫째는 접지 않은 보고서가 된다. 둘째는 전과 같이 열리고 내보낸 글이 바뀌지 않는다. 나머지는 보고서 검사(Go와 Python)가 거절한다 | REQ-060; [A264](../decisions/stages.md#분석-단계) |
| TC-1910 | 접은 문제가 있는 보고서의 Markdown, HTML, SARIF, 코드 미포함 사본. 접은 문제가 없는 보고서 | Markdown과 HTML은 접은 문제를 항목의 끝과 발견 목록의 맨 뒤에 모으고, 문제마다 얼마나 자주 생기는지를 우리말로 적는다. SARIF의 `kind`는 판정을 따른다. 코드 미포함에도 `occurs`와 `folded`가 있다. 접은 문제가 없으면 접었다는 말이 없다 | REQ-060; [A264](../decisions/stages.md#분석-단계) |
| TC-1911 | 바뀐 줄에 접은 문제와 접지 않은 문제가 있는 PR | 결과 댓글의 수에 접은 것도 들고 그 가운데 몇 개가 드물거나 지금은 생기지 않는지 적는다. 줄 댓글은 접지 않은 문제에만 단다 | REQ-048,060; [A264](../decisions/stages.md#분석-단계) |
| TC-1912 | 접은 문제가 있는 보고서와 생성기 43의 보고서를 화면에서 엶. 접은 문제로 바로 가는 주소를 엶 | 접은 문제가 "드물거나 지금은 생기지 않는 문제 N개"로 항목의 끝에 접혀 있고, 카드에 전체 수와 접은 수가 있다. 문제마다 얼마나 자주 생기는지가 보인다. 주소로 열면 접힌 곳이 펴지고 그 문제가 보인다. 생성기 43의 보고서에는 접힌 목록이 없다 | REQ-060; [A264](../decisions/stages.md#분석-단계) |
| TC-1913 | TC-1717과 TC-1773의 분석에서 모델이 드문 문제와 보강할 부분을 적음 | 보강할 부분까지 재확인의 판정이 있다. 드문 문제는 항목의 끝에 접혀 있고 먼저 볼 문제는 나머지에서 골랐다. PR의 결과 댓글이 접은 수를 적는다 | REQ-055,056,059; [A264, A265](../decisions/stages.md#분석-단계) |

| 시험 | 수용 시험 | 남은 부분 |
|---|---|---|
| `TestWhichProblemsAreFolded`, `TestWhereAProblemStands`, [`scripts/bundle_checks/guide.py`](../../scripts/bundle_checks/guide.py)의 `check_problem_standing` | TC-1905 | 없음 |
| `TestCandidatesToSeeFirst`, `TestPriorityIsACandidate`, `TestSummaryIsHandedWhatToSeeFirst`, `TestProblemsNearTheChange` | TC-1906 | 없음 |
| `TestImprovementsAreArguedAgainLast`, `TestProblemsAreArguedAgainOneByOne` | TC-1907 | 없음 |
| `TestOrderOfTheProblemsOfAnItem`, `TestVerdictOnAnImprovement`, `TestSeldomProblemsAreFolded`, `TestToolResultsOfSeldomProblems` | TC-1908 | 없음 |
| `TestRecordsWithoutHowOften`, `TestFoldedProblemsAreChecked`, `TestStoredReportsReadAsBefore`의 `testdata/builder43`, `scripts/validate_bundle.py`의 단계 보고서 검사 | TC-1909 | 없음 |
| `TestExportsFoldSeldomProblems`, `TestSeldomProblemsInTheOtherExports` | TC-1910 | 없음 |
| `TestCommentsLeaveSeldomProblemsToTheReport` | TC-1911 | 없음 |
| [`StagedReport.test.tsx`](../../web/src/analysis/StagedReport.test.tsx)와 [`parseAnalysis.test.ts`](../../web/src/analysis/parseAnalysis.test.ts)의 접은 문제 시험, [`staged.spec.ts`](../../web/e2e/staged.spec.ts)의 "the problems that are rare or do not happen now wait in a fold that an address opens" | TC-1912 | 없음 |
| [`scripts/stage_smoke.py`](../../scripts/stage_smoke.py)의 `check_seldom`, [`scripts/stage_pull_request_smoke.py`](../../scripts/stage_pull_request_smoke.py) | TC-1913 | 실제 OpenCode 2.x가 있을 때만. CI에는 없다 |

### 찾은 문제를 이어 가는 시험

[지난 분석의 문제](../EXECUTION.md#문제)를 이어받는 규칙의 시험이다. 단계의 시험은 정해 둔 도구 호출을 내는 가짜 대화로 한 분석을 끝까지 돌린다.

| TC | 상황 | 기대 | 요구 |
|---|---|---|---|
| TC-1915 | 이어받은 문제 넷이 있는 환경 파악의 단계 기록: 그대로, 바뀜, 파일이 없어짐, 판정 없는 보강할 부분. 제목이나 찾은 분석이 없는 문제, 판정과 어긋난 상태, 근거 명령을 문제 안에 적은 기록, 같은 문제가 둘인 기록 | 앞의 것은 그대로 쓰고 읽는다. 다시 따질 문제는 바뀐 것, 없어진 것, 판정이나 `occurs`가 없는 것, 확인 못 한 것이다. 뒤의 것은 거절한다 | REQ-055; [A266](../decisions/stages.md#분석-단계) |
| TC-1916 | 판정이 서로 다른 문제가 있는 저장된 보고서(생성기 44, 43), 이미 이어진 문제가 있는 보고서, 문제가 130개인 보고서. 사람이 숨긴 문제, 숨겼다가 다시 연 문제, 같은 식별이 둘인 문제 | 틀림과 고쳐짐을 뺀 문제가 재확인이 옮기기 전의 모양과 마지막 판정으로 심각한 것부터 간다. 처음 찾은 분석, 근거의 분석과 명령, 다시 확인하지 못한 것이 옮겨진다. 100개를 넘은 수가 있다. 숨긴 것은 사람이 판정한 그 문제에만 표시되고 맨 뒤에 있다 | REQ-055,058; [A266](../decisions/stages.md#분석-단계) |
| TC-1917 | 문제 100개와 판정, 약속 60개, 해 보지 못한 항목 100개, 막힌 곳 20개의 보고서와 가장 큰 점검 목록. 한 메시지에 다 들지 않는 긴 글 | 앞의 것은 문제가 모두 든다. 뒤의 것은 해 보지 못한 것, 문서, 덜 심각한 문제, 막힌 곳 순으로 빠지고 뺀 문제의 수가 따로 맞는다 | REQ-058; [A266](../decisions/stages.md#분석-단계) |
| TC-1918 | 문제가 적힌 파일, 지난 판정이 적은 파일, 그 파일이 import하거나 그 파일을 import하는 파일이 바뀐 소스. 두 다리 건너 이어진 파일, 상관없는 파일, 문서만 바뀐 소스. 없어지거나 빈 파일, 짧아진 파일, 새로 제외한 폴더. 견줄 소스가 없음, 위치가 없는 문제, 약속이 적힌 문서, 지난 분석 전에 바뀐 문제 | 이어진 파일까지 바뀐 것만 `changed`이고, 견줄 수 없으면 모두 `changed`다. 적힌 파일이 모두 없어지면 `gone`이다. 위치는 지금 소스에 있는 줄이고 없어진 것은 따로 있다 | REQ-055,056; [A266, A267](../decisions/stages.md#분석-단계) |
| TC-1919 | 코드가 그대로인 것, 바뀐 것, 확인하지 못한 것, 판정이나 `occurs`가 없는 것, 사람이 숨긴 것이 섞인 남은 문제와 새 문제. 상한보다 많음, 대화가 끊김, 모델이 없음. 새 문제도 다시 따질 것도 없음 | 그대로인 것과 숨긴 것에는 대화가 없다. 나머지는 새 문제와 함께 심각한 것부터, 같으면 새 문제부터 하고 보강할 부분은 맨 뒤다. 다시 따지지 못한 것에는 판정이 생기지 않고 단계의 상태는 새 문제가 남은 때와 같다. 따질 것이 없으면 대화 없이 `done`이고 예약 실행의 생략을 막지 않는다 | REQ-056,059; [A267](../decisions/stages.md#분석-단계) |
| TC-1920 | 고쳐짐 판정. 바뀐 파일의 줄, 새 파일의 줄, 끝까지 돈 명령, 바뀌지 않은 파일의 줄, 근거 없음, 지난 분석의 명령 번호. 코드가 그대로인 문제, 이번에 찾은 문제, 바뀐 파일을 다 알 수 없는 분석, 파일이 없어진 문제 | 바뀐 문제에 앞의 셋이 있을 때만 받는다. 뒤의 둘은 어느 파일의 줄이든 받는다. 나머지는 고칠 것과 함께 거절한다. 결과 검사기는 지난 결과를 함께 받아 같은 규칙을 본다 | REQ-059,061; [A267](../decisions/stages.md#분석-단계) |
| TC-1921 | 남은 문제와 같은 `id`의 새 문제, 겹치는 줄의 같은 종류, 다른 종류, 다른 파일, 옆 줄, 위치 없는 같은 점검 항목의 문제. 거절된 것을 다시 적음. 점검의 `problem_ids`에 남은 문제의 `id` | 첫째는 늘 거절한다. 둘째와 마지막 문제는 대화마다 한 번 묻고 다시 적으면 받는다. 나머지는 바로 받는다. `problem_ids`에 적을 수 있다 | REQ-055; [A266](../decisions/stages.md#분석-단계) |
| TC-1922 | 남은 문제가 있는 분석의 첫 메시지. 문제가 40개를 넘음, 점검 항목에 걸린 문제, 숨긴 문제 | 문제를 적는 단계는 이름, 제목, 위치, 바뀌었는지를 맡은 것부터 받고 넘은 수를 안다. 재확인은 그 문제의 지난 판정과 바뀐 파일을 받는다. 지난 명령의 번호는 어디에도 없다 | REQ-055; [A266, A267](../decisions/stages.md#분석-단계) |
| TC-1923 | 남은 문제, 고쳐진 문제, 틀린 문제, 숨긴 문제, 새 문제가 섞인 종합 | 남은 것과 고쳐진 것을 나누어 받는다. 남은 것마다 이번에 다시 따졌는지가 있다. 먼저 볼 문제의 후보에는 남은 것이 새 문제와 같은 차례로 든다. 고쳐진 것, 틀린 것, 숨긴 것은 들지 않는다 | REQ-055,059; [A267](../decisions/stages.md#분석-단계) |
| TC-1924 | 이어진 다섯 분석. 둘째는 새 문제를 찾고 바뀐 것을 다시 따짐, 셋째는 모델이 없음, 넷째는 소스가 바뀌었는데 점검 목록 뒤에서 멈춤, 다섯째는 소스가 넷째와 같음. TC-1739의 두 분석 | 모든 분석이 남은 문제를 하나도 잃지 않는다. 처음 찾은 분석과 때는 그대로고 근거는 그것을 돌린 분석을 가리킨다. 다섯째는 넷째가 다시 따지지 못한 것을 다시 따진다. 고쳐짐과 틀림으로 끝난 것만 다음에 없다 | REQ-055,056; [A266, A267](../decisions/stages.md#분석-단계) |
| TC-1925 | 지난 문제가 그대로임, 다시 확인됨, 고쳐짐, 틀림, 다시 확인하지 못함으로 끝난 보고서와 새 문제. 접은 문제, 사람이 숨긴 문제, 파일이 없어진 문제, 보고서에 실을 수 없는 문제. 이어받은 분석이 없거나 이어받은 문제가 없음. TC-1739의 두 분석 | 문제마다 이름과 식별이 그대로이고 처음 찾은 때와 이번에 어떻게 되었는지가 있다. 이번 명령과 지난 명령이 섞이지 않는다. 고쳐진 문제는 따로 모이고 항목의 수, 요약의 수, 먼저 볼 문제에 없다. 바뀐 코드의 표시는 다시 확인될 때까지 남는다. 싣지 못한 수는 한계에 있다. 이어받은 분석이 없으면 필드가 없다 | REQ-055,059,060; [A268](../decisions/reports.md#보고서) |
| TC-1926 | 첫 보고서에서 둘째로, 둘째에서 셋째와 넷째로 이어지는 분석. 둘째가 위치를 새로 적은 문제, 숨긴 문제, 접은 문제 | 넷째까지 처음 찾은 분석과 때, 식별, 숨김, `occurs`, 재확인이 적은 위치, 근거 명령과 그 분석이 그대로다. 고쳐진 것과 틀린 것은 넘어가지 않는다 | REQ-055,059; [A268](../decisions/reports.md#보고서) |
| TC-1927 | 이어진 문제에 남은 사람의 판정. 식별이 약하거나 겹침, 다른 발견에 남긴 판정, 분석하는 동안 바뀐 판정, 만료, 다른 폴더의 판정 | 그 문제에 남긴 판정과 지난 보고서에서 숨긴 것만 이어진다. 물린 판정, 만료된 판정, 다른 폴더의 판정은 적용하지 않는다. 이번에 찾은 문제는 전처럼 식별로만 잇는다 | REQ-012; [A268](../decisions/reports.md#보고서) |
| TC-1928 | 네 경우가 모두 있는 예시([`report-stages-continued.json`](../../examples/report-stages-continued.json))와 그 코드 미포함 사본. 상태, 수, 근거, 목록이 서로 어긋난 보고서 | 예시는 생성기가 쓰는 것과 같고 스키마에 맞는다. 코드 미포함은 어디서 이어졌는지를 남기고 글을 뺀다. 어긋난 보고서는 저장하지도 읽지도 않는다 | REQ-060; [A268](../decisions/reports.md#보고서) |
| TC-1929 | 이어진 문제와 그 판정이 적은 코드 위치, 파일이 없어진 위치 | 앞의 것은 이번 소스에서 그 줄의 원문을 싣는다. 없어진 위치는 싣지 못한 것으로 세지 않는다 | REQ-060; [A268](../decisions/reports.md#보고서) |
| TC-1930 | 지난 분석과의 비교: 그대로, 위치가 바뀜, 틀림으로 끝남, 고쳐짐, 새로 찾음. 고쳐진 문제와 식별이 같은 새 문제, 다른 브랜치, 그다음 분석. TC-1739의 셋째 분석과 첫 분석 | 고쳐진 것만 `resolved_observed`이고 이어진 것은 `persisting`이나 `changed`다. 같은 함수의 문제가 섞이지 않는다. 기준이 이미 틀린 것으로 정한 문제는 비교에 없다 | REQ-012,060; [A269](../decisions/reports.md#보고서) |
| TC-1931 | 이어진 문제가 있는 실행과 없는 실행의 추세 | 점마다 조치 항목 가운데 이어진 문제의 수가 있다. 고쳐진 것, 틀린 것, 숨긴 것, 보강할 부분은 세지 않는다. 이전 보고서는 0이다 | REQ-040; [A269](../decisions/reports.md#보고서) |
| TC-1932 | 이어진 보고서의 Markdown, HTML, SARIF, 수정 요청문, 점검 목록의 문제 수. 고쳐진 문제로 이슈 만들기 | 맨 위에 새로 찾음, 이어짐, 고쳐짐의 수가 있고 문제마다 처음 찾은 때와 이번에 어떻게 되었는지가 있다. 고쳐진 문제는 까닭과 함께 따로 접혀 있고 SARIF에서는 `pass`다. 새 이슈는 거절하고 전에 만든 이슈는 그대로 보인다. 이어받지 않은 보고서의 출력은 전과 같은 바이트다 | REQ-013,060; [A268](../decisions/reports.md#보고서) |
| TC-1933 | 이어진 보고서와 첫 분석의 보고서를 화면에서 엶. 근거를 만든 보고서가 지워짐, 같은 함수의 문제가 여럿인 비교, 이어진 문제를 세기 시작한 추세 | 맨 위의 한 줄, 문제마다의 표시, 고쳐진 문제의 접힌 목록과 근거가 있다. 다시 따지지 않은 문제는 근거를 만든 보고서로 간다. 지워졌으면 그렇다고 적고, 읽지 못한 것뿐이면 링크를 둔다. 비교의 상태가 문제마다 맞는다. 추세에 점선과 글이 있다. 첫 분석의 화면에는 이런 말이 없다 | REQ-040,060; [A268, A269](../decisions/reports.md#보고서) |
| TC-1970 | [실모델 평가 자리](../../scripts/test_native_operations.py)의 별도 프로세스가 두 자리를 점유할 때 세 자리를 요청한 뒤 남은 두 자리를 함께 신청한다. 다섯 번째 자리를 거절하는지 확인하고, 프로세스를 종료해 네 자리를 다시 신청한다. 실제 연결을 대체해 시험 시작 시 예약도 본다. | 빈자리만 쓸 수 있고 전부 확보하지 못한 신청은 자리를 점유하지 않는다. 오류와 종료 뒤에 잠금이 풀리고 모의 응답은 자리를 쓰지 않는다. |
| TC-1969 | [이전 값 검토](../../internal/worker/stages/usage_test.go)에서 처음 읽은 곳, 중간 변경, 다시 쓰는 곳의 원문을 하나씩 생략하거나 서로 바꾼다. 인용 목록과 직접 읽은 범위도 바꾼다. | 이전 값 재사용을 확인하려면 같은 작업에서 읽은 서로 다른 근거가 모두 필요하다. 진입점만으로 확정할 수 없다. 현재 값에서도 발생하는 공개 함수의 규칙 위반은 공개 함수와 계약 원문으로 대조할 수 있다. |
| TC-1968 | [실행 QA](../../internal/worker/stages/trials_test.go)에서 항목 순서, 중복, 따옴표, 미정 값과 진단 항목을 바꾼다. 실제 값이 다른 경우, 제품 문구, 정상 대조 재시험도 본다. | 항목이 달라지면 계획만 남고 재현이나 완료가 되지 않는다. 정상 대조가 틀린 관측은 원문을 보존하며 재시험에서도 항목을 고정한다. 제품 문구 자체는 계획한 한 줄을 그대로 대조한다. |
| TC-1967 | [문서 대조](../../internal/worker/stages/usage_test.go)에서 명시된 환경, 준비 뒤 불일치, 전제 미확인, 일반 기능, 원문 누락을 나눈다. 같은 문장을 다른 줄에서 인용하거나 시작 조건의 원문과 위치를 바꿔 본다. | 해당 약속의 원문과 실행 전제를 직접 확인해야 확정할 수 있다. 일반 기능은 설치 근거를 요구하지 않으며 근거가 부족하면 지적을 제외하지 않고 미확인으로 남긴다. |
| TC-1966 | [기록과 원고](../../internal/report/assessment_test.go)에 접힌 미확인, 대조 실패와 성공, 인용하지 않은 명령, 도구 공백을 섞는다. 코드 포함·제외와 이전 양식도 연다. | [요약](../../web/src/analysis/StagedReport.test.tsx)에서 접힌 미확인을 포함한 수와 검사 공백을 읽는다. 점검 실패와 제품 판정을 구분하고, 인용한 재현만 싣는다. 상세에 모든 대조가 남고 링크의 대상은 하나씩이다. 이전 출력과 비교 결과는 바이트가 같다. |
| TC-1965 | 문서와 시험 코드로 뒷받침한 우선 조치와 같은 경로의 미확인 항목을 함께 게시하고, 보조 목록에 중복 ID를 다시 넣어 본다. | [첫머리](../../internal/report/analysis_problems_test.go)의 조치 목록은 요약의 우선순위와 일치하고 미확인 항목은 보조 목록에 남는다. 코드 포함·제외에서 모두 유효하며 중복 ID는 거절한다. |
| TC-1964 | 정상 입력, 호출자가 거부하는 값, 내부 함수에만 직접 넘긴 값, 동시 변경을 대조한다. 입력 근거와 기대 동작을 같은 문구로 제출하거나 위치를 바꿔 본다. 프로젝트 파악 실패와 사용 경로 검토의 중단도 넣는다. | [사용 경로 시험](../../internal/worker/stages/usage_test.go)에서 QA의 예상 답과 문제 예문은 검토자에게 보이지 않는다. 허용한 사용과 지켜야 할 동작의 서로 다른 원문을 확인한다. 같은 줄의 별도 근거는 인정한다. [이전 문제의 대조](../../internal/worker/stages/carried_usage_test.go)에서도 새로 판정할 오류만 독립 검토에 보내고 대조 결과의 접수가 거절되면 확정을 보류한다. 자료가 모자라면 최초 사유와 관측은 남기고 결론을 보류한다. |
| TC-1963 | 이전 보고서와 교차 검토 보고서를 같은 입력으로 비교한다. 한쪽 지적의 참조 누락, 제출 중복, 실제 미확인, 원본 변조와 유실, 계획 이전 명령, 실패한 정상 대조, 통합한 지적의 다른 조건 및 주요 문제 누락을 대조한다. | [품질 집계 시험](../../scripts/test_guide_score.py)에서 여섯 단계와 세부 기록을 구분한다. 배정하지 않은 필드를 미검토로 세지 않고 원본이 없는 관측을 검증한 것으로 세지 않는다. 다른 실행의 원본과 서로 다른 지침으로 한 반복 분석을 거부한다. |
| TC-1962 | 도구 하나의 성공만 제안하고 미설치, 모듈별 일부 실패, 진단 0건과 출력 유실을 섞는다. 직접 재시도, 기존 시험 실패, 수집 불가, 일부 또는 전부 건너뜀, 이전 절차를 대조한다. | [기본 검사 시험](../../internal/worker/stages/basic_checks_test.go)에서 빠진 범위를 완료로 처리하지 않고 기록·진행 상태·후속 입력이 일치한다. 시험 실패는 실행한 결과에 포함하며 자동 검사와 재시도의 근거를 구분한다. 개별 시험 결과 없이 실패한 파일 수를 후속 입력과 기록에 남긴다. 다른 파일에 통과나 실패가 있어도 이 경우는 일부만 완료다. |
| TC-1961 | 편집할 문제가 없는 분석과 확정·미확인 항목이 섞인 보고서를 비교한다. 대조 실패, 다시 실행한 일치·불일치, 미실행, 의견 충돌, 코드 미포함과 긴 판정 이유를 넣는다. | [총괄 편집자](../../internal/worker/stages/editorial_test.go)가 실제 범위와 미완료 조건을 받고 판단을 새로 만들지 않는다. [화면](../../web/src/analysis/StagedReport.test.tsx)과 [내보내기](../../internal/report/assessment_test.go)의 미확인 항목은 관측 상태에 맞는 다음 확인 방법을 보여 준다. 상세에 원래 사유와 실행 근거가 남고, 이전 생성기의 출력은 TC-1806과 일치한다. |
| TC-1960 | 사용자가 쓴 항목, 이름을 바꾼 항목, 자동 발굴한 항목과 같은 이름의 문서 약속을 다른 묶음에 배정하고 도중에 일부만 다시 연다. 정상 입력, 앞단에서 거절되는 입력, 직접 호출로만 일어나는 예외와 실제 기능 오류를 같은 조건에서 대조한다. | [검토 배정 시험](../../internal/worker/stages/review_plan_test.go)에서 각 담당자와 실행 QA에 배정한 항목의 출처가 전달되고 입력 해시에 반영된다. 기존 절차와 다른 묶음에 섞이지 않는다. [기대값 대조](../EVALUATION.md#점검-기대값의-대조)로 지원 경로 밖의 추정과 실제 결함을 나눠 확인한다. 자동 문장 중 경계가 확실한 것만 한 검토자의 입력에서 예상을 가리고, 사용자가 쓴 항목, 여러 조건이 섞인 문장과 저장한 원본은 그대로 둔다. |
| TC-1959 | 자료에서 제외한 화면, 제품에서 지원하지 않는 기능, 과거 시연, 현재 실행 조건과 사용자 예시를 한 문서에 넣고 두 관점으로 읽는다. 한쪽의 건너뜀, 같은 설명, 수신 실패도 섞는다. | 자료의 범위는 파일 설명에, 현재의 제한과 실행 방법은 약속에 남는다. 다른 설명과 건너뛴 이유를 보존하고 미수신한 의견을 채우지 않는다. [기록 검사](../../internal/worker/stages/documents_test.go), [문서 예시](../../examples/analysis-requirements.json), [실제 모델 대조](../EVALUATION.md#문서-요구사항의-대조) |
| TC-1957 | 실행 중 새 지적과 기존 대표 문제의 인용 범위를 겹치게 하고, 기존 두 묶음을 연결하는 지적, 한쪽 미수신, 서로 다른 원인과 판정 변경을 섞는다. 정상 대조가 어긋난 시험을 재계획하면서 기대값 변경, 이전 명령 재사용과 추가 재시도를 각각 시도한다. | 두 관점에서 일치하고 모두 같은 구현 근거를 확인한 경우에만 기존 한 묶음과 연결한다. 지적별 출처와 명령, 원래 판정 기록을 유지한다. 재시험은 대조 실패 뒤 최초 조건을 유지한 한 번만 가능하다. 처음 관측을 보존하고 두 새 명령의 산출물을 대조한다. [판정과 관측](../decisions/stages.md#분석-단계) |
| TC-1956 | 같은 증상과 수정 지점을 다르게 서술한 문제를 서로 다른 검토 묶음에 나눠 넣는다. 영향이 다른 같은 줄, 문서만 일치, 한쪽 제출 유실, 이월 항목과 판정 변경을 섞는다. 호출 전에 거부되는 입력, 직접 호출만 성공한 시험과 실제 사용 경로도 대조한다. | 두 관점과 직접 확인한 공통 구현이 일치해야 같은 문제로 묶는다. 원래 출처와 명령은 유지한다. 사용 경로가 확인되지 않은 문제는 미확인으로 남고 내부 함수 시험만으로 승격하지 않는다. 사용 근거의 원문이 다르거나 읽지 않은 곳을 가리키면 수용하지 않는다. 정상 대조에 실패한 실험과 유효한 실험이 섞이면 각 실험의 결과를 구분하고, 요약에서는 판정이 인용한 정상 대조만 보여 준다. [판정 근거](../decisions/stages.md#분석-단계) |
| TC-1955 | 교차 검토로 확정·미확인 문제, 엇갈린 의견, 정상 대조를 함께 담는다. 작성자 수와 완료 순서를 바꾸고 원고 일부 유실, 잘못된 위치·판정·등급, 관측 누락과 미수신을 섞는다. 저장 뒤 요약과 상세, 공유 주소, 좁은 화면, 코드 포함·미포함 내보내기를 대조한다 | 한 문제에 근거와 이견, 실험과 대조 명령이 모두 연결된다. 편집자는 판정과 우선순위를 바꿀 수 없고 미편집 부분은 기록으로 남는다. 검색·키보드 이동·요약으로 복귀가 된다. 코드 미포함 출력에서 원고와 관측 원문은 빠진다. 기존 생성기의 출력과 비교 결과가 바뀌지 않는다 |
| TC-1954 | 격리 사본에서 실행할 문제와 원래 근거만으로 판단할 문제를 섞는다. 계획 전 명령, 같은 명령의 재사용, 다른 문제·발생 조건, 정상 대조 실패, 미실행과 관측 유실을 각각 넣는다. | 제때 실행해 실제 출력을 확인한 두 명령이 있어야 재현 판정이 가능하다. 불완전한 대조는 일부로 남고 새 근거가 생긴 문제만 다시 판단한다. 예전 결과의 판정과 근거는 유지된다. [실행과 판정](../../internal/worker/stages/trials_test.go)·[관측 기록](../../internal/worker/stages/stagedoc/trial_test.go)·[보고서 확인](../../internal/report/analysis_trials_test.go) | REQ-055~057,059,060, [A291](../decisions/stages.md#분석-단계) |
| TC-1953 | 구성 요소 수와 상태 변화가 다른 프로젝트에 독립 발굴, 같은 범위의 상세 검토와 판정을 적용한다. 한쪽만 지적한 문제, 같은 위치의 다른 원인, 정반대 의견과 제출 유실을 넣는다. | 환경 설명이 달라도 구현 모듈 수에 따른 최소 배정을 유지한다. 하위 모듈, 동일 경로의 여러 언어, 테스트 전용 코드, 설정·경로·PR 범위로 제외한 소스와 조사 실패를 대조한다. 겹치는 식별자를 분리하고 편집·삭제를 보존한다. 양쪽의 근거를 함께 남기고 제외·이견·영향이 큰 미확인 사항은 다시 확인한다. 제출이 유실되면 확인 불가로 남는다. [범위 분배](../../internal/worker/stages/review_plan_test.go)·[판정](../../internal/worker/stages/judgment_test.go)·[문제 통합](../../internal/report/analysis_problems_test.go) | REQ-055~060, [A290](../decisions/stages.md#분석-단계) |
| TC-1952 | 같은 원문을 독립적으로 읽고 단독 발견·겹치는 이름·서로 다른 조건·확인하지 않은 줄·응답 유실을 넣는다. 루트와 하위 앱의 잠금 파일이 다른 사본에서 빌드한 뒤 기존 시험 결과를 읽는다. | 제출 전 결과가 섞이지 않는다. 한쪽에서만 읽은 약속도 남고 확인하지 않은 인용은 거부한다. 두 담당자가 각각 60개를 제출해도 통합 기록에 모두 남는다. 다른 앱의 입력은 섞이지 않고 기존 시험과 추가 시험이 구분된다. 정상적으로 읽은 진단 0건과 미실행·해석 실패가 구분된다. [문서 대조](../../internal/worker/stages/documents_test.go), [실행 준비](../../internal/worker/stages/preparation_test.go) | REQ-055~058,060, [A289](../decisions/stages.md#분석-단계) |
| TC-1975 | [사용 경로 검토](../../internal/worker/stages/usage_test.go)에서 한 대화에 확정·미확인·미제출을 섞고 완료, 일부 확인, 접수 거절을 대조한다. 잘못된 인용과 배정 밖 ID를 보낸다. | 일부 확인이면 수용한 미확인 사유·위치를 유지하고 결과를 확정하지 않는다. 자동 보충과 접수되지 않은 내용은 검토 근거에서 뺀다. 거절 안내에는 배정된 ID와 고칠 필드가 나온다. | REQ-055,056,057,059, [A312](../decisions/stages.md#분석-단계) |
| TC-1976 | [제외 근거 대조](../../internal/worker/stages/judgment_test.go)에서 같은 동작을 확인한 뒤 명세 유무, 구현 자체, 읽지 않은 위치, 인용 조작, 자료형 차이와 같은 입력의 명시 규칙을 대조한다. | 두 번째 검토자에게 첫 판정과 사유가 보이지 않는다. 같은 동작이면 고쳐짐을 거부하고, 해당 결과를 요구하는 직접 읽은 원문이 있을 때만 틀림을 수용한다. 인용문은 사유에 복사하지 않는다. | REQ-055,056,057,059, [A313](../decisions/stages.md#분석-단계) |
| TC-2004 | [약속을 연결한 제외 검토](../../internal/worker/stages/judgment_test.go)에서 구현과 일치하는 다른 문서, 원래 지적한 구절, 인접한 구절, 이전 버전 한정과 실제로 막힌 입력을 바꾼다. | 같은 동작이 남아 있으면 현행 문서의 충돌을 다른 안내만으로 제외하지 않는다. 지적한 구절 자체가 일치하거나 적용을 한정하는 별도 원문을 직접 확인했을 때만 제외한다. 빠진 위치나 인용, 다른 문서의 문구를 반복한 경우는 미확인이다. 관측한 동작 자체가 다른 경우는 기존 대조를 유지한다. |
| TC-2005 | [약속의 적용 버전 대조](../../internal/worker/stages/usage_observation_test.go)에서 같은 구절과 실행값에 원문 첫 안내, 다른 문서 첫 안내, 미확인을 번갈아 준다. 긴 코드 예시 뒤에 범위 설명과 다음 절을 둔다. | 원래 문서의 첫 안내를 직접 확인한 대화만 오류나 재현을 확정할 수 있다. 중간에 빠진 줄은 읽은 것으로 세지 않고 미확인과 실행 근거를 보존한다. |
| TC-1977 | [판정 연결](../../internal/report/assessment_links_test.go)에서 원인·위치·판정·공개 범위를 바꾸고 코드 포함과 미포함, 요약과 전체를 비교한다. [예시 검사](../../scripts/validate_bundle.py)에서 같은 단계의 원본 지적을 한 항목으로 합치고 근거를 중복 참조한다. [웹](../../web/e2e/staged.spec.ts)에서 접힌 항목 두 건을 키보드로 오간다. | 같은 동작의 확인·미확인 쌍만 연결한다. 원래 판정과 ID, 우선순위와 실행 근거가 유지된다. 잘못된 참조, 이전 형식에 붙인 연결과 순환은 거부한다. 요약으로 돌아오면 처음 연 버튼에 초점이 있다. | REQ-059,060, [A314](../decisions/stages.md#분석-단계) |
| TC-1978 | [같은 판정 묶음의 대조](../../internal/worker/stages/equivalence_test.go)에서 같은 줄에 원인·조건·영향이 같은 두 지적과 별개 지적을 배정한다. 실행 전후 판정과 인용, 두 대조 의견, 담당 범위와 완료 여부를 바꾼다. | 두 검토자는 같은 후보만 반대 순서로 읽는다. 미확인 상태에서는 개별 검사를 유지한다. 최종 확인과 두 대조 결과가 모두 일치할 때만 우선순위가 높은 항목에 모은다. 다른 지적과 원본 판정은 유지한다. | REQ-055,056,059,060, [A315](../decisions/stages.md#분석-단계) |
| TC-1979 | [대조 범위와 사용 경로](../../internal/worker/stages/equivalence_test.go), [원인과 독립 의견](../../internal/worker/stages/stagedoc/equivalence_test.go), [보고서 근거](../../internal/report/assessment_merge_test.go)에서 오류와 보강 제안을 대조한다. | 같은 동작의 정확한 한 쌍에만 두 의견을 반영한다. 오류의 사용 경로를 따로 확인하고 원래 판정과 근거를 유지한다. 미확인·종류가 다른 문제·추가 실행·우선순위나 약속 차이·의견 충돌이 있으면 나눈다. | REQ-055,056,059,060, [A316](../decisions/stages.md#분석-단계) |
| TC-1980 | [요약 읽기](../../web/src/analysis/StagedReport.test.tsx)와 [브라우저 화면](../../web/e2e/staged.spec.ts)에서 긴 소견, 한 문장, 직접 넣은 줄바꿈과 문장 구분을 지원하지 않는 환경을 확인한다. | 제목 아래에서 집계를 먼저 읽는다. 좁은 화면에서도 긴 소견의 문장과 공백, 조치 순서가 그대로이며 가로로 넘치지 않는다. 문장 경계를 모르면 원문을 유지한다. | REQ-059,060, [A317](../decisions/stages.md#분석-단계) |
| TC-1981 | [두 검토자](../../internal/worker/stages/review_plan_test.go)에게 주문과 배송 일정의 보존을 한 약속으로 맡긴다. 한쪽은 주문만 확인하고 다른 쪽은 배송 일정의 차이를 제출한다. [실제 모델 평가](../EVALUATION.md#문서-요구사항의-대조)에서는 공통 경로와 예외, 자료 부족도 대조한다. | 보존 약속은 두 독립 기록을 남기고 일부로 표시된다. 표시 코드가 없는 약속은 [재검토](../../internal/worker/stages/recording_test.go) 후에도 확인 못 함으로 남고 실행 권한이 없는 담당자에게 자료 생성을 요구하지 않는다. 양쪽 위치와 차이를 보인 지적이 연결된다. 명시된 예외와 자료 부족만으로는 문제를 만들지 않는다. | REQ-055,056,059, [A318](../decisions/stages.md#분석-단계) |
| TC-1982 | [실행 전후의 원인 대조](../../internal/worker/stages/stagedoc/trial_suggestions_test.go)에서 보강 제안, 원래 오류와 QA 오류의 근거·위치·심각도·판정을 바꾼다. 쌍으로만 동의한 경우, 중복·미완료 제출과 이미 대조한 문제, [대화 한도](../../internal/worker/stages/equivalence_test.go)도 검사한다. | 같은 구현 줄과 두 오류의 재현을 확인한 다음, 두 검토자가 각각 세 기록만 한 묶음으로 지정해야 제안의 근거를 연결한다. 다른 영향의 제안은 따로 남고 원래 오류의 묶음과 우선순위는 유지된다. | REQ-055,056,059,060, [A319](../decisions/stages.md#분석-단계) |
| TC-1983 | [판정과 실제 관측](../../internal/worker/stages/trials_test.go)에서 실행이 필수인 지적과 코드로만 판단 가능한 지적을 함께 검토한다. 실행 중단, 정상 대조 실패, 재시험, 양쪽 모두 기대와 일치, 차이를 관측한 뒤 발생하지 않는다는 반박을 대조한다. [추가 시험 배정](../../internal/worker/stages/qa_batches_test.go)에 여러 조건이 붙은 항목과 연결된 항목이 없는 조건을 섞는다. | 필수 실행을 마치지 못했거나 실행과 코드 판단이 엇갈리면 이유와 근거를 보존하고 미확인으로 둔다. 유효한 차이를 발생하지 않았다는 이유로 제외하지 않는다. 다른 지적의 판정은 유지한다. 각 조건을 한 번씩 배정하고 같은 항목의 조건은 함께 확인한다. | REQ-011,059 |
| TC-1986 | [문서 인용과 읽음](../../internal/worker/stages/document_scope_test.go)에서 원문 확인 전 기록, 누락, 건너뜀, 폴더 예외, 인용 위치 변경과 재제출을 대조한다. | 제출 순서에 관계없이 최종 인용과 파일 설명을 대조한다. 확인한 구간과 제외 사유는 유지하고 범위가 불확실하면 일부 완료로 표시한다. |
| TC-1987 | [검토 묶음과 입력](../../internal/worker/stages/paired_invariants_test.go)에서 항목 수, 담당 쌍 수, 묶음 상한, 줄 순서, 같은 인용 구간과 이전 절차를 바꾼다. | 처음 배정할 때 두 역할이 대상마다 한 번씩 같은 묶음을 받고 저장 순서는 바뀌지 않는다. 문서 대조에서는 점검 목록의 예상 답변을 받지 않는다. 이전 절차와 판정·종합 입력은 유지한다. |
| TC-2003 | [독립 검토 복구](../../internal/worker/stages/reader_recovery_test.go)에서 코드 검토와 문서 대조의 한쪽이 후속 요청에도 도구와 기록 없이 멈춘다. 첫 작업 또는 새 작업의 결과 접수 실패, 시간 소진, 정책 거절과 일부 제출도 대조한다. [PostgreSQL 대기열](../../internal/storage/postgres/agent_work_test.go)에서 같은 입력의 선행 작업이 실패한 뒤 새 작업을 배정하고 양쪽의 종료를 재전송한다. | 원래 시간이 남고 첫 실패가 접수됐을 때만 같은 역할과 입력으로 한 번 더 배정한다. 첫 실패와 새 작업의 관계를 남기고 접수된 근거만 한 번 반영한다. 읽거나 제출한 대화, 정책 거절과 정리 미확인은 다시 실행하지 않는다. 종료 재전송 후에도 실패와 성공이 각 한 건이고 예약이 남지 않는다. |
| TC-1989 | [같은 기능의 조건별 대조](../EVALUATION.md#사용자에게-보이는-영향-대조)와 [실행 판정](../../internal/worker/stages/trials_test.go)으로 입력 표현, 중단 시점, 표시 범위, 집계 조건과 정상 대조 결과를 바꾼다. | 실제 경로와 대조 결과에 따라 확인한 영향만 적는다. 한 화면의 차이를 전체 자료 손실로 확대하지 않는다. 실행이 필요해도 정상 대조가 성립하지 않으면 미확인으로 유지한다. |
| TC-1990 | [입력 조건과 약속](../../internal/worker/stages/usage_observation_test.go)에서 코드 판정과 실행 후 재현 각각에 대해 같은 줄의 다른 구절, 별도 문서, 다른 조건과 원문 누락을 대조한다. 같은 구현의 두 지적 중 한쪽에만 문서를 연결하거나 약속, 조건과 인용 위치를 바꾼다. | 연결된 약속이 해당 입력을 포함해야 확정할 수 있다. 누락한 use 객체, 잘못된 위치와 인용을 구분해 안내한다. 질문이 다른 지적의 근거를 대신 쓰지 않는다. 조건을 확인하지 못하면 판정 사유와 실제로 실행한 명령만 남긴다. 재현으로 바꾸지 않은 기존 코드 판정은 반복 검토하지 않는다. | REQ-055,056,057,059; [A327](../decisions/stages.md#분석-단계) |
| TC-1991 | [실행 전후 대조](../../internal/worker/stages/stagedoc/equivalence_test.go)와 [보고서](../../internal/report/assessment_merge_test.go)에서 미확인 항목과 새 QA 오류가 각각 재현된 경우를 확인한다. | 두 관점이 같은 동작으로 확인한 경우 한 항목에 두 대조와 명령 네 건을 유지한다. 앞선 비교·원인 기록, 초기 판정 누락, 기존 두 묶음, 코드 확인뿐인 경우와 의견 불일치에서는 분리한다. 코드 포함 여부와 관계없이 저장 보고서 검사를 통과한다. |
| TC-1993 | [구조와 시험 조건 대조](../EVALUATION.md#구조와-시험-조건-대조)에서 초기화 시점과 규칙이 놓인 파일을 바꾸고 시험 대역과 실제 조회 결과를 확인한다. | 호출 목록과 실제 구현 범위를 구분한다. 초기화 전 접근과 호출 뒤 접근을 대조한다. 시험에만 나타난 차이와 수집하지 못한 파일을 제품에서 재현한 결함으로 세지 않는다. |
| TC-1995 | [두 차례의 대조](../../internal/worker/stages/stagedoc/reconfirmed_test.go)에서 미확인 전환, 불완전하거나 서로 다른 묶음, 중복 판정과 구현 위치 변경을 확인한다. 새 재현이 없는 경우도 사유 변경과 [대화 한도](../../internal/worker/stages/equivalence_test.go)를 바꾸어 [보고서](../../internal/report/assessment_merge_test.go)를 확인한다. | 앞뒤 대조가 정확히 일치하면 미확인을 분리하고 나머지 지적의 근거와 새 재현을 모은다. 새 재현이 없을 때는 남은 판정이 모두 그대로여야 한다. 원래 정상 대조와 미확인 사유를 유지하고 코드 포함 여부에 관계없이 보고서 검증을 통과한다. | REQ-055,056,057,059,060 | |
| TC-1997 | [접수 뒤의 동작 대조](../EVALUATION.md#접수-뒤의-동작-대조)에서 같은 자료로 기동한 새 프로세스의 처리 결과와 정상 실행을 비교한다. | 처리 누락과 중복, 재구성한 정상 결과와 일회성 자료를 구별한다. 화면에서 직접 관찰하지 않은 값을 사용자에게 표시됐다고 쓰지 않는다. | REQ-055,056,057,059 | |
| TC-2000 | [함께 작용하는 입력](../EVALUATION.md#함께-작용하는-입력-대조)에서 한 가지 전제만 담은 후보와 실제 입력 조합을 모두 담은 후보를 같은 구현에 대조한다. [실행 계획](../../internal/worker/stages/trials_test.go) 전후에 QA에서 발견한 문제의 입력을 고친다. | 한 가지 전제로 결과를 가를 수 없으면 미확인으로 남긴다. 계획 저장 중 입력이 바뀌면 이전 계획을 거절한다. 저장 후에는 같은 ID의 조건을 유지한다. 실제로 차이가 난 조합을 정상 사례 하나로 제외하지 않는다. 코드 검토와 실행 관측을 구분한다. | REQ-055,056,057,059 | |
| TC-1974 | [요약 화면](../../web/src/analysis/StagedReport.test.tsx)에 우선 항목과 접힌 항목의 인용을 함께 넣고 일부를 뺀다. [데스크톱과 모바일](../../web/e2e/staged.spec.ts)에서 소견과 목록의 같은 문제를 키보드로 열고 돌아간다. | 소견에서 인용한 접힌 항목에만 바로 가기가 생긴다. 항목 수·순서·판정을 유지하며 돌아온 위치와 초점이 맞고 가로로 넘치지 않는다. | REQ-060, [A311](../decisions/stages.md#분석-단계) |
| TC-1973 | [재검토 담당자](../../internal/worker/stages/judgment_test.go)에게 다섯 항목을 두 묶음으로 맡긴다. 일부 확인인 묶음의 순서, 누락, 접수 거절, 배정 밖 기록, 중단·철회, 상반된 근거와 자동 입력을 구분한다. | 양쪽이 남긴 근거를 항목별로 보존하고 의견을 받지 못한 항목만 미확인 사유를 표시한다. 전체를 완료로 올리거나 근거 없는 확정·제외를 하지 않는다. 같은 설명과 참조는 한 번씩 표시한다. | REQ-055,056,059, [A310](../decisions/stages.md#분석-단계) |
| TC-2002 | [사용 경로 검토](../../internal/worker/stages/usage_test.go)에서 첫 판단과 이견 검토 후 사용 경로를 확인하거나 보류한다. 응답이 없는 경우와 설명에 같은 제목을 인용한 경우도 대조한다. | 첫 판단을 다시 묶지 않고 검토 순서에 따라 사유를 남긴다. 인용한 글, 판정 기준, 위치·명령 참조는 유지한다. 미확인은 확인된 영향으로 표시하지 않는다. | REQ-055,056,059,060 |
| TC-1972 | [초기 판정과 최종 판정 순서](../../internal/progress/phases_test.go)를 바꾸고 완료·취소·기록 누락·이전 시도를 대조한다. [게시와 재전송](../../internal/storage/postgres/staged_progress_test.go) 전후에 목록과 상세를 읽는다. | 초기 판정만 끝나면 최종 판정을 완료로 세지 않는다. 게시된 교차 검토의 여섯 단계 결과가 채택한 기록과 맞는다. 빠진 세부 기록은 null이고 작업 수와 실행 상태는 달라지지 않는다. | REQ-016,017,055,060, [A309](../decisions/stages.md#분석-단계) |
| TC-2006 | [초기 판정 후 대기](../../internal/progress/phases_test.go)에서 두 작업의 순서와 배정·차단 상태를 바꾼다. [실행 QA 중 목록과 상세](../../internal/storage/postgres/staged_progress_test.go)를 최종 판정 시작 전후에 읽는다. | 실행 QA 중 판정은 대기이고 두 판정 중 하나가 끝난 것으로 표시한다. 최종 판정이 실제로 시작돼야 진행 중이다. 이전 방식의 단계 집계는 유지한다. |
| TC-1950 | [진행 예시](../../examples/run-stages.json)와 실행 중인 과제를 목록·상세로 조회하고 이전 저장 보고서를 연다. 확인 일부, 기록 없음, 취소, 게시 실패를 각각 넣는다. | 여섯 단계가 원래 기록을 빠짐없이 한 번씩 참조한다. 계획·종료·성공 수가 맞고 기록이 없으면 결과를 추정하지 않는다. 기존 API와 내보내기를 그대로 읽는다. | REQ-017,055,056,060, [A287](../decisions/stages.md#분석-단계) |
| TC-1949 | 단계의 재현 판정에 미시작, 중단, 종료 코드·신호, 브라우저 동작, 기동 응답을 차례로 인용한다. 문제와 판정이 서로 다른 명령을 인용하거나 지난 판정을 유지한다. | 이번에 판정한 문제에는 실행 결과가 확인된 근거만 붙인다. 결과가 없으면 확인 못 함으로 남기고 우선순위에서 뺀다. 명령 기록, 지난 분석의 근거와 기존 보고서 읽기는 유지한다. 채점에서 없는 번호와 실행 결과 누락을 구분한다. PR에서 문제가 연결된 약속의 범위를 알 수 없으면 다시 대조할 대상으로 남긴다. | REQ-056,059,060,061; [A283](../decisions/stages.md#분석-단계) |
| TC-1936 | [단계 문제 시험](../../internal/report/analysis_problems_test.go)과 단계 보고서 화면. 서로 다른 단계가 하나의 문제를 따로 기록. 같은 위치에서 조건·영향·수정 방법·판정이 다른 문제. 바뀐 줄 밖의 문제와 접힌 문제뿐인 항목. 종합의 선택이 없는 보고서. 이전 생성기의 출력 | 같은 문제의 단계·명령·원본 기록과 비교용 식별은 한 카드에서 보존하고 다르면 따로 센다. 종합이 고른 조치 대상의 순서가 요약·첫머리와 맞는다. 전부 접혀 있으면 펼쳐 둔 0개와 접은 수가 함께 보인다. 대상 없음, 미실행과 확인 불가를 구분한다. 과거 출력 검증값은 그대로다 | REQ-055,060; [A274](../decisions/stages.md#분석-단계) |
| TC-1934 | 이어진 보고서를 Chromium 390px와 1440px, 밝은 화면과 어두운 화면으로 엶 | 맨 위의 한 줄과 고쳐진 문제의 목록이 보이고 문서 가로 스크롤이 없다. 표시와 글의 명암비가 4.5 이상이다 | REQ-060, NFR-005; [A268](../decisions/reports.md#보고서) |

| 시험 | 수용 시험 | 남은 부분 |
|---|---|---|
| `TestStageRecordOfEarlierProblems` | TC-1915 | 없음 |
| `TestTheProblemsAReportLeaves`, `TestTheProblemsOfAnEarlierAnalysisGoOn`, `TestAReportLeavesAHundredProblems`(`report`), `TestTheLastAnalysisGoesWithTheChecklist`(`httpapi`), `TestAPublishedJudgementStaysOnItsFinding`(`history`) | TC-1916 | 없음 |
| `TestCarryLeavesOutTheLeastImportant`(`checklist`), `TestTheLastOfALargeAnalysisFits`(`httpapi`) | TC-1917 | 없음 |
| `TestWhetherTheCodeOfAProblemChanged` | TC-1918 | 없음 |
| `TestCarriedProblemsAreArguedWithTheNewOnes`, `TestSeverityOfACarriedProblemStays`(`guide`), `TestOnlyWhatChangedIsArguedAgain`, `TestAProblemTheRecheckDidNotComeToKeepsItsVerdict`, `TestNothingToArgueAgain`, `TestReportOfStages`(`skipbasis`) | TC-1919 | 없음 |
| `TestFixedNeedsAChangeAndAProof`(`guide`), [`TestAgentWorkWithCarriedProblems`](../../internal/worker/stages/carried_work_test.go), `TestWhatShowsThatAProblemIsFixed`, [`check_result.py`](../../prompts/guide/check_result.py)의 `--self-test` | TC-1920 | 없음 |
| `TestCarriedProblemIsNotRecordedAgain`(`guide`), `TestAStageKnowsTheProblemsThatWereLeft` | TC-1921 | 없음 |
| `TestWhatIsToldOfTheProblemsThatWereLeft` | TC-1922 | 없음 |
| `TestCandidatesToSeeFirst`, `TestPriorityIsACandidate`(`guide`), `check_problem_standing`, `TestSummaryTellsOldProblemsFromNewOnes` | TC-1923 | 없음 |
| `TestProblemsStayFromOneAnalysisToTheNext` | TC-1924의 다섯 분석 | 없음 |
| `TestProblemsOfTheLastAnalysisAreFindings`, `TestCountsOfTheProblemsThatWentOn`, `TestChangedCodeIsToldUntilTheProblemIsSeen`, `TestProblemsThatCannotGoOn` | TC-1925 | 없음 |
| `TestProblemsGoOnFromReportToReport` | TC-1926 | 없음 |
| `TestJudgementsOfProblemsThatWentOn`, `TestAJudgementNamesItsFinding`(`reportsvc`) | TC-1927 | 없음 |
| `TestContinuedStagesExample`, `TestCarriedProblemsAreChecked`, `TestCarriedProblemsWithoutCode`, [`scripts/validate_bundle.py`](../../scripts/validate_bundle.py) | TC-1928 | 없음 |
| `TestSourceExcerptsOfCarriedProblems` | TC-1929 | 없음 |
| `TestProblemsThatWentOn`(`history`) | TC-1930 | 없음 |
| `TestTrendCountsTheProblemsThatWentOn`(`history`), `TestTheTrendTellsTheProblemsThatWentOn`(`httpapi`) | TC-1931 | 없음 |
| `TestExportsTellTheProblemsThatWentOn`, `TestWhatBecameOfAProblem`, `TestProblemsThatWentOnInTheOtherExports`, `TestStoredReportsReadAsBefore`(`report`), `TestNoNewIssueOfAFixedProblem`, `TestChecklistLastAnalysis`(`httpapi`) | TC-1932 | 없음 |
| [`StagedReport.test.tsx`](../../web/src/analysis/StagedReport.test.tsx)의 "the report of an analysis that went on from the last one", [`parseAnalysis.test.ts`](../../web/src/analysis/parseAnalysis.test.ts)의 "reads what became of the problems of the last analysis", [`HistoryView.test.tsx`](../../web/src/HistoryView.test.tsx)의 "gives each problem of one function the entry that names it", [`ProjectTrend.test.tsx`](../../web/src/ProjectTrend.test.tsx)의 "says from which run on the problems of earlier analyses are counted too" | TC-1933 | 없음 |
| [`staged.spec.ts`](../../web/e2e/staged.spec.ts)의 이어진 보고서 시험 | TC-1934 | 없음 |
| [`scripts/stage_smoke.py`](../../scripts/stage_smoke.py)의 `check_problems_went_on` | TC-1924의 두 분석, TC-1925와 TC-1930의 실제 실행 | 실제 OpenCode 2.x가 있을 때만. CI에는 없다 |

### 단계 보고서의 시험

코드는 [`internal/report`](../../internal/report), [`internal/history`](../../internal/history), [`internal/httpapi`](../../internal/httpapi)에 있다. 보고서의 입력은 채운 결과 예시로 만든 단계 기록이고, 만든 보고서가 [`examples/report-stages.json`](../../examples/report-stages.json)이다.

| 시험 | 수용 시험 | 남은 부분 |
|---|---|---|
| `TestStagesExample`, `TestStagesStatus` | TC-1657, TC-1718 | 없음 |
| `TestStagesWithoutARecord` | TC-1658, TC-1718 | 없음 |
| `TestReproductionRequiresAnObservedResult`, `TestMixedReproductionEvidenceUsesCompletedCommands`, `TestOnlyNewReportsCheckCommandOutcomes`, [채점 검사](../../scripts/test_guide_score.py) | TC-1949 | 없음 |
| `TestProblemPlaces`, `TestProblemIdentity`, `TestProblemWithoutAPlace`, `TestJudgedToolResults`, `TestJudgedProblemIsHidden`, `TestLoadRecordsDecideTheLevel`, `TestUnknownLists`, `TestPlatformTestsOfAStagesRun` | TC-1718 | 없음 |
| `TestStagesCodeFree`, `TestStagesExports`, `TestExportOfUnknownRecords`, `TestStagesCodeFreeExports`, `TestFixRequestOfAProblem` | TC-1718 | 없음 |
| `TestEnclosingDeclaration`, `TestSourceExcerptsOfStageProblems` | TC-1718 | 없음 |
| `TestProblemsOfTwoAnalyses`, `TestAnalysisAgainstTheEarlierForm`, `TestProblemsOfTheSavedChecklist` | TC-1673 | 없음 |
| `TestAnalysisFiles` | TC-1719 | 없음 |
| `TestStagedRunTellsItsRecords`(`progress`, `storage/postgres`), `TestStageRecordsOverHTTP`, `TestStageProgressIsToldToAControllerThatReadsIt`, `TestStageProgressReachesTheJob`, `TestRecordStatusesOfTheGuide`, `StagedRun.test.tsx`의 "says what the record of an ended stage says", "says which of its conversations a stage holds", `apiRunProgress.test.ts`의 "reads what the records of a staged run say" | TC-1774 | 없음 |
| `TestListProjectRuns`, `TestProjectLifecycleOverHTTP`, `Routes.test.tsx`의 "leaves the kind of analysis out" | TC-1775 | 없음 |
| `TestToolResultsNobodyRead`, `TestUnreadToolResultsStayNamed`, `StagedReport.test.tsx`의 "tells tool results a stage without a model left unread" | TC-1776 | 없음 |
| `TestExcludedModulesAreNotPlanned`, `TestWorkerTellsTheExcludedModules`, `TestRepositorySettingsThroughTheWorker`, `TestExcludedModulesAreReported`, `TestStagesExports`, `repositorySettings.test.tsx`의 "names the modules the settings left out as a whole" | TC-1777 | 없음 |
| `TestJudgedStageIsDoneByItsRecords` | TC-1810 | 없음 |
| `TestTestsAndAppAreSettledByTheirRecords` | TC-1865, TC-1867 | 없음 |
| `TestTestsThatCouldNotRunAreAskedForOnce`, `TestTestsThatCouldNotRunAreSentBackToTheirConversation` | TC-1866 | 없음 |
| `TestTestsNotRunAreABasisWhereDoneOnesAre`, `TestReportOfStages` | TC-1867 | 없음 |
| `TestTestsRunLaterAreNotUndone` | TC-1875 | 없음 |
| `TestLargeDocumentIsReadAndCited` | TC-1870, TC-1872 | 없음 |
| `TestLargeFilesAreSearchedLast`, `TestViewServesOnlyWhatPassesTheGates` | TC-1870 | 없음 |
| `TestLargeFilesPassTheSameGates` | TC-1870, TC-1871 | 없음 |
| `TestSourceExcerptsOfStageProblems` | TC-1872 | 없음 |
| `TestFormWordsInAText`, `TestEveryWordOfTheFormIsDecidedOn`, `TestSummaryTextWithFormWordsIsKeptAndToldOnce`, `TestSummaryTextsAreAskedForInPlainWords`, `TestSummaryIsDoneWithTextsNotWrittenAgain` | TC-1873 | 없음 |
| `TestReasonIsAskedForInPlainWordsOnce`, `TestFinishSentBackForItsWordsCounts`, `TestWhatIsLeftIsToldInTheReportsWords` | TC-1874 | 없음 |
| [`scripts/stage_smoke.py`](../../scripts/stage_smoke.py)의 `check_records` | TC-1873의 다시 적은 글 | 실제 OpenCode 2.x가 있을 때만. CI에는 없다 |
| `TestSlowBrowserIsWaitedFor` | TC-1811 | 없음 |
| `TestRecheckLeavesTimeForTheSummary`, [상세 검토와 실행 QA의 시간 및 배정](../../internal/worker/stages/qa_time_test.go) | TC-1812, TC-1822 | 없음 |
| `TestAppIsUsedTenItemsAtATime`, `TestLoadRefusesAGuideItCannotFollow` | TC-1814 | 없음 |
| `TestShareOfTheAppAnswersForItself` | TC-1815 | 없음 |
| `TestUntriedItemsAreSentBack`, `TestMissingTellsTheUntriedApart` | TC-1816 | 없음 |
| `TestFinishIsTakenWhenLittleTimeIsLeft` | TC-1817 | 없음 |
| `TestAppStageGoesThroughEveryItem` | TC-1818 | 없음 |
| `TestDatabaseGoesOnWithinAStage` | TC-1819 | `CODEYE_TEST_POSTGRES_DIR`가 있을 때만 |
| `TestPicturesOfOneNameStayApart` | TC-1820 | 없음 |
| `TestPictureOfAScreenIsAskedForOnce`, `TestUnseenScreensAreNamed` | TC-1821 | 없음 |
| `TestCutRecheckIsNotTheModelsWord`, `TestSharesWithoutTimeCutTheStage` | TC-1822 | 없음 |
| `TestReportOfStages`, `TestStagesReportAsASkipBasis` | TC-1822~TC-1824 | 없음 |
| `TestProblemsOverTheLimitHaveTheirOwnRule`, `TestStatusComesFromTheRecords` | TC-1824 | 없음 |
| `TestScheduleAnalysesAgainAfterACutStage` | TC-1822, TC-1823, TC-1825 | `CODEYE_TEST_DATABASE_URL`이 있을 때만 |
| `TestStagesSayTheyWereHeldWithoutPictures`, `TestReportOfStages`, `TestStagesReportAsASkipBasis`, `TestStageLimitationsReachTheReport` | TC-1825 | 없음 |
| `TestConversationIsShownEightPictures`, `TestToolsStopAtTheConversationsLimits` | TC-1826 | 없음 |
| `TestServerThatTakesFewerPictures`, `TestRestOfAShare` | TC-1827 | 없음 |
| `TestConversationWithoutPicturesIsCutToo` | TC-1828 | 없음 |
| `TestLiveServerRefusesPictures`, [`scripts/stage_smoke.py`](../../scripts/stage_smoke.py)의 `check_pictures` | TC-1829, `check_pictures`는 TC-1825도 | 실제 OpenCode 2.x가 있을 때만. CI에는 없다 |
| [`scripts/test_guide_score.py`](../../scripts/test_guide_score.py)의 채점과 전후 집계 시험 | TC-1670, TC-1719 | 연습용 앱의 실제 모델 평가와 소유자 프로젝트의 독립 판정 |

### 단계 보고서와 진행 화면의 시험

[단계 보고서 화면](../REPORT.md#단계-보고서-화면), [단계의 진행](../REPORT.md#단계의-진행), [시작하기 전의 안내](../REPORT.md#시작하기-전의-안내)의 시험이다. 웹 단위 시험은 `web/src`에 있고 예시 보고서로 돈다.

| TC | 상황 | 기대 | 요구 |
|---|---|---|---|
| TC-1740 | `analysis`가 있는 예시, 문제가 없는 보고서, 도구 결과만 있는 보고서, 도구로 돌린 테스트 결과가 있는 보고서, 기록이 빠진 단계, 없는 발견을 가리키는 항목, 빠진 단계, 이전 양식의 보고서 | 앞의 다섯은 읽는다. 어긋난 둘은 응답 형식 오류다. 이전 양식은 `analysis` 없이 읽고 지금까지의 화면으로 연다 | REQ-060; [A225](../decisions/stages.md#분석-단계) |
| TC-1741 | 예시 보고서의 요약 | 개요, 항목 여섯과 보고서가 준 수, 먼저 볼 문제, 열세 단계가 정한 순서로 있다. 못 한 단계에는 이유와 하려면 할 일이 있다. 개요가 없으면 종합 단계의 이유를 보인다 | REQ-055,060; [A225](../decisions/stages.md#분석-단계) |
| TC-1742 | 찾은 문제가 하나도 없는 보고서 | 항목마다 "찾은 것 없음"과 단계별로 본 것이 있다 | REQ-060; [A225](../decisions/stages.md#분석-단계) |
| TC-1743 | 모델 없이 도구로만 한 보고서 | 항목은 "보지 못함"과 그 항목을 보는 단계의 상태다. 0건이라고 하지 않는다. 도구가 찾은 것은 영역별 수로 따로 있다 | REQ-055,060; [A225](../decisions/stages.md#분석-단계) |
| TC-1744 | 확인된 문제, 확인 못 한 문제, 틀린 문제, 다른 항목에 있는 문제 | 보고서의 순서로 확인된 문제가 먼저, 확인 못 한 문제가 아래, 틀린 문제는 접혀 있다. 이어진 문제는 그 항목으로 옮겨 가 펼친다 | REQ-059,060; [A225](../decisions/stages.md#분석-단계) |
| TC-1745 | 문제 하나를 펼침 | 언제, 무엇이 생기나, 고칠 가치, 고치는 방향, 고친 뒤 확인할 것, 다시 확인한 결과, 근거가 있다. 명령 번호를 누르면 그 자리에 명령이 열린다 | REQ-059,060; [A225](../decisions/stages.md#분석-단계) |
| TC-1746 | 긴 출력, 저장하지 못한 출력, 서버가 주지 못한 출력, 보관 기간이 지난 출력(410), 저장한 화면, 1초가 안 걸린 명령 | 처음과 끝을 보이고 전부 볼 수 있다. 저장하지 못한 이유를 적는다. 읽지 못한 것은 다시 읽을 수 있고 지난 것은 지웠다고 말한다 | REQ-012,060; [A225](../decisions/stages.md#분석-단계) |
| TC-1747 | 문서의 약속과 다른 구현 | 약속과 구현을 나란히 보이고 이어진 문제로 간다 | REQ-060; [A225](../decisions/stages.md#분석-단계) |
| TC-1748 | 점검 항목 일곱의 구현 수준 | 항목마다 한 줄이고 "안 되는 것", "테스트 없는 것"으로 거른다. 펼치면 확인하는 법과 근거, 부하 테스트에서 본 결과가 있다 | REQ-060; [A225](../decisions/stages.md#분석-단계) |
| TC-1749 | 못 한 것의 세 종류, 단계 하나의 기록 | 이유와 하려면 할 일이 있다. 단계는 남긴 목록, 명령, 단계를 한 모델을 보인다. 테스트 단계는 도구로 돌린 테스트의 결과도 보인다 | REQ-055,056,060; [A225](../decisions/stages.md#분석-단계) |
| TC-1750 | 단계별 분석끼리, 이전 양식과, 첫 분석의 비교. 코드 위치가 없는 문제 | 단계 상태를 나란히 보이고 달라진 단계에 표시한다. 이전 양식과는 도구 결과만 견줬다고 말한다. 위치가 없는 문제도 읽는다 | REQ-017,060; [A225](../decisions/stages.md#분석-단계) |
| TC-1751 | 진행 중, 뒤 단계의 도구가 먼저 돈 실행, 일부 완료, 취소, 이전 분석의 실행. 오래 조용한 단계 | 열세 단계가 처음부터 순서대로 있고 지금 하는 단계는 하나다. 작업이 여럿인 단계만 수를 보인다. 일부 완료는 앞선 단계와 나머지 수를, 취소는 멈춘 단계를 말한다. 이전 분석의 실행은 그대로다 | REQ-016,055, NFR-005; [A226](../decisions/stages.md#분석-단계) |
| TC-1752 | 프로젝트 화면, 첫 화면, 예약에서 분석을 시작함. 모델 사용이나 저장소 코드 실행이 꺼진 프로젝트, 설정을 바꿀 수 없는 사용자 | 고르는 자리 없이 모두 `stages`를 보낸다. 프로젝트 화면은 안내를 연 뒤 한 번 더 눌러 시작한다. 못 하게 될 단계와 켜는 자리, 또는 바꿀 수 있는 사람을 말한다 | REQ-055,057; [A227](../decisions/stages.md#분석-단계), [A239](../decisions/stages.md#분석-단계) |
| TC-1795 | 도구 하나가 `tool_not_configured`인 정적 분석과 함께 앱 실행·QA, 문제 재확인이 일부인 실행. 단계를 모두 했거나 해당 없는 실행, 취소된 실행, 진행 응답에 단계 기록이 없는 실행 | 실행의 한 줄과 프로젝트 목록이 보고서에서 일부인 단계만 말하고, 이유는 그 단계의 것이다. 모두 했으면 단계를 탓하지 않고 도구 검사 일부를 하지 못했다고 말한다 | REQ-016,055; [A226](../decisions/stages.md#분석-단계) |
| TC-1796 | 모델이 읽지 못한 도구 결과가 네 영역 모두 0인 보고서와 하나 있는 보고서 | 앞의 요약에는 "도구가 찾은 것" 상자가 없고 두 단계의 기록은 단계별 기록에 있다. 뒤에는 상자가 있다 | REQ-060; [A225](../decisions/stages.md#분석-단계) |
| TC-1753 | 키보드만으로 탭, 문제, 명령, 전체 출력을 엶. 문제를 가리키는 주소 | 방향키로 탭을 옮기고 초점 자리는 하나다. 주소는 그 문제가 있는 항목을 열고 문제를 펼친다 | NFR-005; [A225](../decisions/stages.md#분석-단계) |
| TC-1754 | 빌드한 앱을 Chromium 390px와 1440px로 엶(`web/e2e/staged.spec.ts`, `scripts/browser_smoke.py`가 실행) | 예시, 문제 없음, 도구만의 세 보고서의 모든 탭과 펼친 상태, 진행 화면, 고르는 상자에 문서 가로 스크롤이 없다 | REQ-060, NFR-005; [A225](../decisions/stages.md#분석-단계) |

| 시험 | 수용 시험 | 남은 부분 |
|---|---|---|
| `StagedReport.test.tsx`의 "says what was looked at for every item", "keeps the earlier screen" | TC-1668 | 실제 분석의 보고서 |
| `StagedReport.test.tsx`의 "the comparison with an earlier analysis" | TC-1673 | 같은 프로젝트를 두 번 분석하는 것 |
| `parseAnalysis.test.ts`의 "report.analysis of a staged run", `StagedReport.test.tsx`의 "keeps the earlier screen" | TC-1740 | 없음 |
| `StagedReport.test.tsx`의 "shows the paragraph, the six items", "gives the reason of the summary stage" | TC-1741 | 없음 |
| `StagedReport.test.tsx`의 "says what was looked at for every item" | TC-1742 | 없음 |
| `StagedReport.test.tsx`의 "says an item was not looked at" | TC-1743 | 없음 |
| `StagedReport.test.tsx`의 "lists the problems in the report's order", "shows a promise beside the code" | TC-1744 | 없음 |
| `StagedReport.test.tsx`의 "says of one problem when it happens" | TC-1745 | 없음 |
| `StagedReport.test.tsx`의 "opens to what the stage left", "says why an output was not saved", "says an output whose retention is over", "names the model that did a stage", "shows the screens a stage saved" | TC-1746 | 없음 |
| `StagedReport.test.tsx`의 "shows a promise beside the code" | TC-1747 | 없음 |
| `StagedReport.test.tsx`의 "gives every checklist item one row" | TC-1748 | 없음 |
| `StagedReport.test.tsx`의 "lists what was not done", "opens to what the stage left", "names the model that did a stage", "shows the tests the platform ran" | TC-1749 | 없음 |
| `StagedReport.test.tsx`의 "the comparison with an earlier analysis" | TC-1750 | 없음 |
| `StagedRun.test.tsx`의 "a running staged analysis" | TC-1751 | 없음 |
| `StagedRun.test.tsx`의 "starting an analysis" | TC-1752 | 없음 |
| `StagedRun.test.tsx`의 "with a tool that could not run" | TC-1795 | 없음 |
| `StagedReport.test.tsx`의 "has no box of unread tool results when the tools found nothing" | TC-1796 | 없음 |
| `StagedReport.test.tsx`의 "moving about the staged report", `staged.spec.ts`의 "open with the keyboard alone" | TC-1753 | 없음 |
| [`staged.spec.ts`](../../web/e2e/staged.spec.ts) | TC-1754 | 없음 |

### pull request의 단계별 분석

[pull request의 범위](../EXECUTION.md#pull-request의-범위), [보고서](../REPORT.md#pull-request를-단계로-분석한-보고서), [댓글](../GITHUB.md#결과-댓글)의 시험이다. GitHub은 가짜 서버이고 모델 호출은 정해 둔 답이다.

| TC | 상황 | 기대 | 요구 |
|---|---|---|---|
| TC-1758 | `stages`와 `pull_request`를 함께 요청. `stages`로 예약을 만듦 | 앞은 202이고 PR을 고정한 실행이 대기열에 들며 `analysis:stages`를 가진 노드가 받는다. 뒤는 201이다 | REQ-024,055; [A229](../decisions/stages.md#분석-단계) |
| TC-1759 | PR 실행의 처리기가 테스트 실행 처리기와 단계 처리기로 감싸여 있음. 바뀌기 전 파일에 비밀값이 있음 | 노드가 안에 든 비밀정보 분석기를 찾아 merge base 쪽 파일을 검사하고, 단계 기록이 그 결과를 적는다 | REQ-024,049; [A232](../decisions/stages.md#분석-단계) |
| TC-1760 | 고친 파일, 더한 파일, 지운 파일, 이름을 바꾼 파일이 있는 PR. 변경을 계산하지 못한 PR | 모든 단계가 파일과 바뀐 줄의 목록을 받고 지운 파일은 지웠다고 적혀 있다. 계산하지 못했으면 GitHub이 알려 준 파일 전체를 바뀐 것으로 본다 | REQ-049,055; [A229](../decisions/stages.md#분석-단계) |
| TC-1761 | 저장된 점검 목록이 있는 PR, 변경과 관련된 저장 항목이 없는 PR, 저장된 목록이 없는 PR. 언어마다 바뀐 파일을 import하는 파일 | 첫째는 바뀐 파일의 항목과 그 파일을 import하는 파일의 항목만 쓰고 점검 목록 단계는 모델을 부르지 않는다. 뒤의 둘은 모델이 20개까지 만든다 | REQ-055,058; [A229](../decisions/stages.md#분석-단계) |
| TC-1762 | 바뀐 줄에 적힌 약속, 바뀐 파일이나 폴더를 가리키는 약속, 관련 없는 약속 | 구현 확인 단계는 앞의 둘만 본다. 문서 읽기는 셋 다 뽑는다 | REQ-055,060; [A229](../decisions/stages.md#분석-단계) |
| TC-1763 | 어느 점검 항목, 약속과도 관련이 없는 PR | 볼 것이 없는 단계는 대화를 열지 않고 이유가 있는 `not_applicable`이다 | REQ-055,056; [A229](../decisions/stages.md#분석-단계) |
| TC-1764 | 바뀐 파일과 다른 파일에 도구 결과가 있는 PR. 바뀐 파일에 도구 결과가 없는 PR | 바뀐 파일의 결과만 번호를 받아 판단을 맡긴다. 나머지는 번호 없이 알린다. 뒤의 PR은 돌아간 도구가 있으면 `done`이고 없으면 `not_done`이다 | REQ-055; [A229](../decisions/stages.md#분석-단계) |
| TC-1765 | 포크에서 온 PR, 저장소 코드 실행을 허용한 프로젝트 | 명령을 하나도 실행하지 않는다. 실행이 필요한 네 단계는 이유와 할 일이 있는 `not_done`이고 나머지는 한다 | REQ-011,055,057; [A229](../decisions/stages.md#분석-단계) |
| TC-1766 | 바뀐 줄, 10줄 안, 바뀐 함수 안, 그 밖의 줄, 바뀌지 않은 파일에 위치가 있는 문제. 위치가 없는 문제 | 앞의 셋과 마지막은 이 PR의 문제이고 나머지는 변경 밖이다. 변경 밖의 문제도 재확인을 거쳐 기록에 남는다 | REQ-012,060; [A230](../decisions/stages.md#분석-단계) |
| TC-1767 | 이 PR의 문제와 변경 밖의 문제가 있는 기록, 변경을 계산하지 못한 기록, PR이 아닌 보고서에 적힌 변경 밖의 문제 | 결과 항목의 수와 먼저 볼 문제에 이 PR의 문제만 든다. 문제 하나는 한 목록에만 있다. 뺀 약속은 수로 남는다. PR이 아닌 보고서의 변경 밖 문제는 양식 검사가 거절한다. PR 분석은 점검 목록을 저장하지 않는다 | REQ-058,060; [A230](../decisions/stages.md#분석-단계) |
| TC-1768 | 단계로 분석한 PR의 보고서, 못 한 단계와 볼 것이 없던 단계, 멘션과 HTML이 든 제목, 종합이 고른 것이 없는 보고서, 변경을 계산하지 못한 보고서 | 결과 댓글에 항목 여섯의 수, 먼저 볼 문제와 링크, 변경 밖의 수, 못 한 단계의 이유와 할 일, 보고서 링크가 있다. 저장된 글은 글자로만 보인다. 다른 검토 방식의 말은 없다 | REQ-024,060; [A231](../decisions/stages.md#분석-단계) |
| TC-1769 | 다른 방식으로 분석한 보고서 셋의 결과 댓글을 다시 만듦 | 단계별 분석을 PR에 열기 전의 코드가 만든 글과 바이트까지 같다 | REQ-024; [A231](../decisions/stages.md#분석-단계) |
| TC-1770 | 추가한 줄, hunk의 문맥 줄, 문서의 줄과 코드의 줄에 위치가 있는 문제. 확인하지 못한 문제, 보강할 부분, 변경 밖의 문제, 숨긴 문제. 같은 PR의 두 번째 분석 | 재확인을 통과한 에러·취약점·문서와 구현 차이만 추가한 줄에 댓글이 달리고, 댓글은 재확인의 판정과 찾은 단계를 적는다. 문맥 줄에는 달지 않는다. 두 번째 분석은 다시 달지 않는다 | REQ-048; [A231](../decisions/stages.md#분석-단계) |
| TC-1771 | 웹훅의 PR 이벤트와 멘션, `codeye up …/pull/N` | 저장된 요청의 `profile`이 모두 `stages`다 | REQ-024; [A232](../decisions/stages.md#분석-단계), [A234](../decisions/stages.md#분석-단계) |
| TC-1772 | 첫 화면에 PR 주소를 넣고 시작함. PR의 단계 보고서를 엶. 예약의 안내 | 요청이 `stages`와 PR 번호를 함께 보내고, 포크에서 못 하게 될 단계를 먼저 말한다. 보고서는 변경의 크기와 "이 PR의 변경 밖"을 항목마다 접어 보이고 뺀 약속의 수를 말한다 | REQ-055,060; [A229](../decisions/stages.md#분석-단계), [A230](../decisions/stages.md#분석-단계), [A239](../decisions/stages.md#분석-단계) |
| TC-1773 | 실제 서비스와 OpenCode, 정해 둔 답을 내는 가짜 upstream, 가짜 GitHub으로 PR 둘을 분석(`scripts/test_postgres.py --smokes-only --stages-pull-request`). 처음은 저장소 안의 PR, 다음은 목록을 저장한 뒤 포크에서 온 PR | 열세 단계가 끝나고 보고서가 양식에 맞는다. 결과 댓글 하나와 바뀐 줄의 줄 댓글이 가짜 GitHub에 있다. PR은 목록을 저장하지 않는다. 포크의 PR은 저장된 목록에서 고른 항목만 보고 명령을 실행하지 않는다 | REQ-024,048,055, NFR-006; [A229](../decisions/stages.md#분석-단계), [A231](../decisions/stages.md#분석-단계) |

| 시험 | 수용 시험 | 남은 부분 |
|---|---|---|
| `TestStagesProfile`, `TestPullRequestRunsOverHTTP`, `TestStagedPullRequestRunIsClaimed` | TC-1758 | 없음 |
| `TestTheNodeFindsTheSecretsAnalyzerOfAWrappedAnalysis`, `TestStagesRecordTheScanOfTheMergeBase` | TC-1759 | 없음 |
| `TestStagesAreHandedTheChange`, `TestChangeWithoutADiff` | TC-1760 | 없음 |
| `TestChecklistOfAPullRequestIsChosenFromTheSavedList`, `TestChecklistOfAPullRequestWithoutSavedItems`, `imports_test.go` | TC-1761 | 없음 |
| `TestPromisesOfAPullRequest`, `TestPromiseThatNamesAFile` | TC-1762 | 없음 |
| `TestPullRequestThatConcernsNoItem` | TC-1763 | 없음 |
| `TestToolResultsOfChangedFilesComeFirst`, `TestToolsThatFoundNothingInTheChange` | TC-1764 | 없음 |
| `TestPullRequestFromAFork` | TC-1765 | 없음 |
| `TestProblemsNearTheChange` | TC-1766 | 없음 |
| `TestStagedPullRequestReport`, `TestStagedPullRequestWithoutADiff`, `TestProblemsOutsideTheChangeAreChecked`, `internal/reportsvc`의 `checklist_test.go` | TC-1767 | 없음 |
| `TestResultCommentOfAStagedAnalysis` | TC-1768 | 없음 |
| `TestResultCommentOfOtherProfilesIsUnchanged` | TC-1769 | 없음 |
| `TestLineCommentsOfAStagedAnalysis` | TC-1770 | 없음 |
| `TestGitHubWebhookDelivery`, `TestUpPullRequestUsesTheOwnersPersonalToken` | TC-1771 | 없음 |
| [`StagedRun.test.tsx`](../../web/src/StagedRun.test.tsx), [`StagedReport.test.tsx`](../../web/src/analysis/StagedReport.test.tsx), [`parseAnalysis.test.ts`](../../web/src/analysis/parseAnalysis.test.ts)의 pull request 시험 | TC-1772 | 없음 |
| [`scripts/stage_pull_request_smoke.py`](../../scripts/stage_pull_request_smoke.py) | TC-1773 | 실제 모델로 PR을 분석하는 것 |

### 모든 분석이 열세 단계인 것의 시험

요청, 예약, 대기하던 실행, 워커가 [A234~A239](../decisions/stages.md#분석-단계)를 지키는지 본다.

| TC | 상황 | 기대 | 요구 |
|---|---|---|---|
| TC-1784 | `profile`이 없는 요청, `stages`를 적은 요청, 이전 이름 셋 | 앞의 둘은 저장되는 글이 같다. 이전 이름은 분석 방식이 바뀌었다는 오류로 거절한다 | REQ-014,055; [A234](../decisions/stages.md#분석-단계) |
| TC-1785 | 이전 이름으로 예약을 만들거나 고침, `profile`을 뺀 예약 | 이전 이름은 거절한다. 뺀 예약은 `stages`로 저장된다 | REQ-018; [A234](../decisions/stages.md#분석-단계) |
| TC-1786 | v0.2.10의 schema(migration 26까지)에 이전 이름 셋의 예약, 지운 예약, occurrence, 실행이 있는 DB에 나머지 migration을 적용 | 살아 있는 예약의 `profile`만 `stages`가 된다. 범위, 주기, 시간대, 켜짐, 다음 시각, version은 그대로다. 지운 예약, occurrence, 실행의 요청은 바뀌지 않는다 | REQ-018; [A235](../decisions/stages.md#분석-단계) |
| TC-1787 | 이전 방식의 `queued` 실행과 노드가 하고 있는 실행. 노드가 없는 서비스, 이전 판의 노드만 있는 서비스, 멈춘 pool | 주기 점검이 `queued`인 것만 `profile_replaced`로 취소한다. 하고 있는 실행과 `stages` 실행은 그대로다. 사람이 취소한 실행에는 이 이유가 없다 | REQ-035; [A236](../decisions/stages.md#분석-단계) |
| TC-1788 | 전체 범위와 좁힌 범위의 이전 방식 실행을 다시 실행. 노드에 그 실행의 스냅샷이 남아 있음 | 같은 범위의 `stages` 실행을 새로 만든다. 스냅샷에서 이어 하지 않고 이전 실행의 저장된 요청은 그대로다. 두 번 눌러도 실행은 하나다 | REQ-016,055; [A236](../decisions/stages.md#분석-단계) |
| TC-1789 | 워커가 등록하는 처리기와 그 계획 | 처리기는 `analysis:stages` 하나다. 탐색, 분석기, 비밀정보 검사, 기존 테스트 실행은 그 안의 작업이고 이전 검토의 작업은 계획하지 않는다 | REQ-007,035; [A238](../decisions/stages.md#분석-단계) |
| TC-1790 | 이전 방식의 완료된 실행이 있는 프로젝트의 첫 열세 단계 분석 | 비교할 이전 분석이 없다고 한다. 그다음 분석은 앞의 열세 단계 분석과 비교한다 | REQ-016; [A236](../decisions/stages.md#분석-단계) |
| TC-1791 | HTTP로 이전 이름의 실행과 예약, `profile`을 뺀 실행과 예약을 요청 | 앞은 400 `PROFILE_REPLACED`이고 바뀐 것과 보낼 값을 말한다. 뒤는 `stages`로 만들어진다 | REQ-014,018; [A234](../decisions/stages.md#분석-단계) |
| TC-1792 | 분석 방식이 바뀌어 취소된 실행의 화면 | "분석 방식이 바뀌어 다시 시작해야 합니다"와 다시 시도 단추를 보인다. 실행 기록은 "이전 방식"이라고 적는다 | REQ-016; [A236](../decisions/stages.md#분석-단계) |
| TC-1793 | 모델 연결, 소스 보내기, 빌드 스크립트 실행이 꺼져 못 한 단계가 있는 보고서 | "더 나은 결과를 얻으려면"이 단계를 여는 설정과 켜고 다시 시도하는 단추를 보인다 | REQ-013,055; [A236](../decisions/stages.md#분석-단계) |
| TC-1794 | 모델이 없어 정적 분석 단계를 하지 못한 PR의 결과 댓글. 도구가 찾은 것이 있는 PR과 없는 PR | 도구가 찾은 것의 수와 표의 수에 들지 않는다는 것을 적는다. 찾은 것이 없으면 적지 않는다 | REQ-024,060; [A236](../decisions/stages.md#분석-단계) |
| TC-1836 | 줄 댓글 셋을 단 PR에 커밋을 더해 두 건의 줄이 바뀌고, 다음 분석이 그 두 문제를 찾지 않음(`internal/prcomment`의 `TestResultCommentNamesProblemsNotFoundAgain`) | 결과 댓글이 두 건의 위치와 주소를 적고, 아직 있는 문제는 이전 분석의 댓글로 센다. 이전 댓글에는 아무것도 쓰지 않고, 다시 시도해도 같은 글이다 | REQ-048; [A248](../decisions/stages.md#분석-단계) |
| TC-1837 | 고쳐졌다고 볼 근거가 모자란 이전 줄 댓글(`TestResultCommentKeepsQuietWithoutProofThatAProblemIsGone`): 같은 커밋, 분석한 뒤 바뀐 head, 그대로인 줄, 지운 댓글, 다른 파일로 옮긴 문제, 같은 파일에서 결과 항목이나 함수가 같은 문제, 끝나지 않은 단계, 바뀐 지침, 더 늦은 실행의 댓글. 읽지 못하는 이전 보고서, 데이터베이스와 GitHub의 오류, 줄 댓글을 끈 프로젝트 | 결과 댓글이 그 줄 없이 올라가고 게시는 성공이다 | REQ-048; [A248](../decisions/stages.md#분석-단계) |
| TC-1838 | 결과 댓글이 읽는 자료: 같은 PR을 분석한 두 실행의 보고서와 범위(`internal/storage/postgres`의 `TestPublishedSide`), GitHub에서 줄이 사라진 댓글(`internal/github`의 `TestOutdatedLineComments`) | 실행마다 저장된 범위, 소스, 시각과 함께 읽고, 그것으로 비교하면 뒤의 분석이 찾지 않은 문제의 이유가 `model_absence_not_observation`이다. 목록이 여러 쪽이어도 `line`이 `null`인 댓글만 고른다 | REQ-048; [A248](../decisions/stages.md#분석-단계) |
| TC-1797 | 시험하지 않은 OpenCode 판으로 대화한 단계와 시험한 판으로 대화한 단계 | 앞의 단계만 한계 `opencode_version_untested`를 한 번 남긴다. 단계 기록의 한계는 여러 단계가 남겨도 보고서의 `limitations`에 한 번 실린다 | REQ-026; [A238](../decisions/stages.md#분석-단계) |

| 시험 | 수용 시험 | 남은 부분 |
|---|---|---|
| `TestRunRequestNamesTheStagedAnalysis` | TC-1784 | 없음 |
| `TestScheduleManagement` | TC-1785 | 없음 |
| `TestStagedSchedulesMigration` | TC-1786 | 없음 |
| `TestReplacedRunsEndInTheQueue` | TC-1787 | 없음 |
| `TestReplacedRunIsRunAgainByStages` | TC-1788 | 없음 |
| [`worker_handlers_test.go`](../../cmd/codeye/worker_handlers_test.go) | TC-1789 | 없음 |
| `TestFirstStagedAnalysisHasNoBaseline` | TC-1790 | 없음 |
| `TestRequestsForAReplacedAnalysis` | TC-1791 | 없음 |
| `StagedRun.test.tsx`의 "a run that asked for an analysis the service no longer does", `Routes.test.tsx` | TC-1792 | 없음 |
| [`quickStart.test.ts`](../../web/src/quickStart.test.ts)의 "offers the setting that opens the stages an analysis could not do" | TC-1793 | 없음 |
| `TestResultCommentSaysTheToolResultsNobodyRead`, [`instance_smoke.py`](../../scripts/instance_smoke.py)의 pull request | TC-1794 | 없음 |
| `TestStageThroughAnUntestedOpenCode` | TC-1797 | 없음 |

### 옛 모델 검토를 지운 것의 시험

[A241](../decisions/stages.md#분석-단계)이 정한 것을 본다. 지운 시험의 번호는 [지운 시험](../TESTING.md#지운-시험)에 있다.

| TC | 상황 | 기대 | 요구 |
|---|---|---|---|
| TC-1806 | 저장된 이전 보고서의 모든 예시와 생성기마다의 리비전(`report`의 `TestStoredReportsReadAsBefore`, 고정값 `internal/report/testdata/stored-outputs.json`) | 열기와 검증의 결과, Markdown·HTML 두 상세도, JSON의 코드 포함·미포함, SARIF, 요약의 바이트가 옛 검토를 지우기 전과 같다. Markdown과 HTML은 같은 문단·표를 공유해 연속으로 출력해도 따로 내보낼 때와 바이트가 같다. `TestTextCellsMatchTemplate`·`TestCellTextKeepsCharacterBoundaries`·`TestAppendixCellsPreserveStreamLabelsAndValues`는 짧은 행과 긴 행의 특수문자·UTF-8 경계, 실행 정보와 산출물의 누락 표기·잘림 표기도 확인한다. `TestCompactListTextAndFallback`과 `TestCompactTableRowsAndFallback`은 표와 목록의 크기 경계, 링크·출처·행 ID·상세 행이 있는 경우의 처리, 템플릿과의 바이트 일치를 확인한다. `TestCompactPartsMatchTemplate`, `TestCompactPartsLeaveRichContentToTemplate`, `TestCompactTableNoteMarkup`은 한 절의 제목·문단·목록·표를 합친 크기와 공백, 짧은 주석과 긴 주석의 위치도 대조한다 | REQ-012,036; [A241](../decisions/stages.md#분석-단계) |
| TC-1807 | 지운 모델 설정이 있는 서비스 설정, 지운 선택지로 시작한 에이전트, 이전 판의 에이전트가 보낸 hello, 연결이 relay뿐인 설정(`instance`의 `TestRetiredModelSettingsAreIgnored`, `cmd/codeye`의 `TestAgentIgnoresRetiredOptions`·`TestRelayOnlyConfigurationHasNoModel`·`TestStartNamesRetiredSettings`·`TestWorkerReadsAnEarlierHello`, `doctor`의 `TestDoctorNamesRetiredSettings`) | 값을 쓰지 않고 이름만 한 줄로 알린다. 다른 설정은 그대로 쓴다. relay뿐인 설정은 모델이 없는 것이고, 다른 공급자의 키를 대신 쓰지 않으며 정할 것을 말한다 | REQ-026; [A241](../decisions/stages.md#분석-단계) |
| TC-1808 | 이전 판의 노드가 옛 방식으로 끝낸 실행의 보고서를 만듦(`report`의 `TestRunOfAnEarlierReleaseReviewKeepsItsToolResults`) | 도구 결과와 작업의 상태는 그대로 실린다. AI 검토는 하지 않음이고 한계 `review_records_not_read`가 있으며 비밀정보 절의 모델 입력은 `records_not_read`다 | REQ-012,035; [A241](../decisions/stages.md#분석-단계) |
| TC-1809 | 서비스의 OpenCode 사본과 설정한 실행 파일의 판이 다름(`cmd/codeye`의 `TestToolsFollowTheKeptCopy`) | 단계의 대화가 도구를 쓸 수 있는지는 사본의 판으로 정한다. 사본의 기록에 없는 판은 워커마다 한 번만 읽는다 | REQ-026; [A241](../decisions/stages.md#분석-단계) |
