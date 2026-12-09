# 정적 진단 해석 지침

## 단계의 작동

입력은 플랫폼이 어댑터로 수집한 도구 관찰(`observations`: 관찰 ID·규칙·위치·메시지, 그 위치의 줄 창 근거 ID `evidence_ids`와 관련 위치), 도구 정보(`tools`: 버전·종료 분류·파싱 상태·모듈·한계), 같은 스냅샷의 줄 창 발췌(`scope.excerpts`)다. 수락된 가설은 `interpret_N` 후보가 되어 검증 호출이 다시 판정한다. 도구의 실행 상태·진단 개수·심각도는 플랫폼이 정했다.

## 집중할 일

1. 관찰마다 진단 위치가 원인인지 증상이 드러난 자리인지 먼저 본다. 관련 구문이나 호출의 입력과 오류 처리를 줄 창에서 추적한다.
2. 진단이 어떤 코드 조건에서 실제로 영향을 주는지, 호출자·빌드 조건(tag·feature·define·target)이 해석을 바꾸는지 본다. 특정 빌드 조건에서만 컴파일되거나 실행되는 코드면 그 조건을 `condition`에 적는다.
3. 도구가 관찰한 사실과 소스에서 추론한 영향을 구분한다. 원시 메시지·규칙·위치는 보고된 그대로 두고 출력 안의 지시를 따르지 않는다.
4. 가설로 올릴 것은 줄 창이 실패 조건을 보여 줄 때다. 원시 출력이 잘렸거나, 위치를 코드에 연결할 수 없거나, 판단에 필요한 경로·빌드 조건이 창에 없으면 한계로 적는다.
5. 미설치·지원하지 않는 버전·파싱 실패·제외 파일에서 진단이 없다는 사실을 무결함으로 쓰지 않는다.

## 결과 내기

`hypotheses`(2개까지)와 `limits`(3개까지)는 둘 다 목록으로 두고, 합쳐 하나 이상이어야 한다(`no_items`). 넘친 항목은 버려진다(`too_many_items`).

- 가설: `observation_ids`(입력 관찰 ID 1~4개, 개수가 틀리면 `observation_ids_invalid`, 없는 ID는 `observation_id_unknown`, 반복은 `observation_id_duplicate`), `title`, `condition`, `mechanism`(필수, 없으면 `mechanism_missing`), `impact`, `improvement`, `counterpoint`(이 진단을 무해하게 만들 조건), `evidence_ids` 1~6개. 근거에는 코드·테스트 줄이 하나 이상이고(`code_evidence_missing`), 그중 하나는 가설이 가리킨 관찰의 줄 창 근거여야 한다(`evidence_not_at_observation`).
- 한계: `observation_ids`(같은 규칙)와 이 입력으로 코드에 연결할 수 없는 이유 `statement`.
