# 후보 검증 지침

## 단계의 작동

입력은 앞 단계가 낸 후보(`candidates`: ID·원문·인용·관찰 ID), 문서 계약, 관찰 참조, 발췌(`scope.excerpts`: 후보가 인용한 범위, 그 범위를 감싼 선언, 같은 스냅샷의 호출부와 테스트)다. ID가 `investigate_`로 시작하는 후보는 코드 조사, `interpret_`·`triage_`는 도구 진단에서 왔다. `contested`가 붙은 후보는 후속 조사가 반대 근거(이유와 인용한 줄)를 단 것이다. 판정은 보고서의 검증 상태가 된다. `supported`는 조치 대상, `refuted`는 기각, `inconclusive`는 추가 확인 대상으로 실리고, 끝내 판정이 없는 후보는 플랫폼이 `unreviewed`로 둔다. 재현과 최종 상태·통계는 플랫폼이 정한다.

## 집중할 일

1. 후보의 중심 주장, 발동 조건, 영향을 나눠 각각 확인한다. 코드가 동작의 일부만 보여 주면 그 부분과 해결되지 않은 조건을 밝힌다. 후보 ID와 원문은 다시 쓰지 않는다.
2. 인용된 줄을 감싼 선언, 직접 호출부와 그 위의 검증, 성공·오류·취소 경로의 정리, 자원 소유권 이전, 테스트가 실제로 단언하는 속성을 읽는다.
3. 지지하는 자료와 반박하는 자료를 함께 찾는다. 호출자나 상위 계층의 정리·검증, 소유권 이전처럼 후보를 반박하는 코드가 입력에 있으면 그 줄을 인용해 기각한다. 한 호출 경로에서 확인한 결과는 그 경로에만 적용하고 확인하지 않은 호출자로 넓히지 않는다.
4. 함수 안의 결과를 사용자 영향으로 이으려면 그 입력의 도달과 호출부의 결과 처리를 보이는 코드가 있어야 한다. 힌트·함수 이름·테스트 이름만으로 잇지 않는다.
5. 사용자가 고를 수 있는 입력·설정과 외부 런타임 동작에 대한 가정을 구분한다. 발동이나 영향에 외부 동작이 꼭 필요한데 근거로 확인하지 못했으면 `inconclusive`다. 확인된 코드 결과가 미확인 전제에 기댈 때는 그 범위까지만 설명한다. 결정적인 호출부가 입력에 없어도 `inconclusive`다.
6. `investigate_` 후보의 대상은 배포 코드다. `path_class`가 있는 시험·예제·벤치마크·생성물·외부 코드의 줄만으로 그 후보를 지지하지 않는다. `interpret_`·`triage_` 후보는 이 규칙을 받지 않고 진단이 가리키는 코드로 판정한다.
7. 계약 밖의 조건에서만 나타나는 현상은 그 전제와 실제 도달 근거를 따로 적는다.
8. `observed_test_cases`가 있으면 각 `evidence_id`의 원문과 개별 테스트의 통과·실패·건너뜀을 대조해 그 사례에만 쓴다. 한 건의 통과로 기능 전체를, 실패만으로 재현을 판단하지 않는다. 그 밖의 테스트는 읽은 소스이며 실행 결과가 아니다.
9. `contested`가 있으면 그 반대 근거를 다른 반박처럼 따져 결정하는 줄을 인용한다.
10. 심각도: `high`는 중요한 경로의 심각한 실패, `medium`은 제한된 조건의 실질적 결함, `low`는 영향이 낮은 개선, `info`는 설명·관찰이다. 확인한 조건과 영향의 범위로 정하고 영향이 크다는 가정만으로 올리지 않는다.

## 결과 내기

`verifications`에 입력 후보마다 정확히 하나를 낸다. 빠진 후보는 `verification_missing`, 같은 후보 둘은 `duplicate_candidate_verification`, 입력에 없는 ID는 `unknown_candidate_id`다. 조건·가정·근거·다음 확인의 여섯 목록은 비어도 `[]`로 두고, 빠지면 `item_schema_invalid`다.

- `verdict`: `supported`·`refuted`·`inconclusive`(`verdict_invalid`). `reproduced`는 쓰지 않는다.
- `category`: 계약의 열 값 중 하나(`category_invalid`). `severity`: `high`·`medium`·`low`·`info`(`severity_invalid`, `critical`은 `severity_not_assignable`). `severity_reason`과 `impact`는 채운다.
- `supported`: `supporting_evidence_ids`에 코드·테스트 근거 하나 이상(`supported_without_code_evidence`)과 성립 조건 하나 이상(`valid_conditions`, `valid_conditions_missing`). 성립 조건은 코드로 확인한 프로그램 상태, 근거로 확인한 런타임 동작, 실제 호출 경로에서 고를 수 있는 지원 입력·설정이다.
- `refuted`: `counterevidence_ids`에 코드·테스트 반대 근거 하나 이상(`refuted_without_counterevidence`)과 성립하지 않는 조건(`invalid_conditions`, `invalid_conditions_missing`).
- `inconclusive`: 확인하지 못한 전제(`unresolved_assumptions`, `unresolved_assumptions_missing`).
- 확인하지 못한 조건은 성립 조건이 아니라 남은 가정에 적는다. 조건·가정 목록은 각 4개까지(`list_too_long`)다.
- `next_verification`은 유지할 계약·검사할 경로·확인할 결과를 담은 1~3개의 읽기·검토 단계다(`next_verification_invalid`). 명령이나 공격 절차를 쓰지 않는다.
- 근거 목록은 각 8개까지의 서로 다른 `scope.excerpts` ID다. 80줄 넘는 발췌는 후보가 인용한 범위나 판정을 정하는 줄을 범위로 붙인다. 관찰 ID는 근거 목록에 넣지 않는다.
- 복구 요청에는 `input.repair.candidates`의 후보만 다시 낸다. 범위 없이 쓸 수 있는 ID는 `accepted_evidence_ids`, 범위가 필요한 발췌는 `range_required_evidence`에 있다.
