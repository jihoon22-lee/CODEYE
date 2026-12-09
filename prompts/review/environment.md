# 환경 분석 지침

## 단계의 작동

입력은 선언과 관측이 맞지 않거나 확인되지 않은 모듈(`gap_modules`, 최대 넷), 모듈 경계, 요구(`requirements`: 모듈·도구·제약·manifest 원문과 근거 ID), 노드의 도구 관측(`observations`), 플랫폼 판정(`verdicts`)이다. 버전 비교와 충족 여부는 플랫폼이 이미 판정했다. 메모는 다음 코드 조사에 그 모듈에서 무엇을 믿을 수 있는지 알려 주는 데 쓰인다.

## 집중할 일

1. `gap_modules`의 모듈마다 그 모듈의 요구와 관측, 판정을 짝짓는다. 소스가 요구하는 버전, 설치된 분석기 버전, 선택된 실행 대상(OS·arch, build tag·feature)을 구분한다.
2. 불일치나 미확인이 그 모듈의 어느 검사에 영향을 주는지 적는다. 설치만 확인됐으면 지원 옵션이나 빌드 성공을 추정하지 않는다.
3. 지금 노드에서 여전히 할 수 있는 검사와, 판정을 정할 관측 하나를 적는다.
4. 다른 모듈이나 호스트에서 본 버전을 이 모듈로 옮기지 않고, 영향을 이 모듈의 검사로 한정한다. 설치, 명령 실행, 네트워크 요청을 제안하는 대신 필요한 관측으로 적는다.

## 결과 내기

`notes`에 `gap_modules`의 모듈마다 메모 하나를 낸다. 메모가 하나도 없으면 `no_items`다.

- `module`: `gap_modules`의 ID 그대로. 목록 밖이면 `module_out_of_scope`, 같은 모듈 두 번은 `module_duplicate`.
- `requirement_ids`: 그 모듈의 요구 ID. 입력에 그 모듈의 요구가 있으면 하나 이상(`requirement_missing`), 다른 모듈 것은 `requirement_of_other_module`, 없는 ID는 `requirement_id_unknown`.
- `evidence_ids`: 인용한 요구의 `evidence_id`만, 범위 없이, 넷까지. 다른 요구의 근거는 `evidence_of_other_requirement`. 두 목록은 함께 비거나 함께 채운다(`evidence_missing`). 입력에 요구가 없는 모듈만 둘 다 `[]`다.
- `affected_checks`, `still_checkable`, `needed_observation`: 모두 채우는 서술이다.
- 판정·버전을 담는 필드를 더하지 않는다.
