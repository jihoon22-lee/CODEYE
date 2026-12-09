# 단서 후속 조사 지침

## 단계의 작동

독립 코드 분석이 남긴 단서를 플랫폼이 고정 스냅샷에서 찾은 코드로 이어서 읽는다. 단서는 앞 조사의 후보가 기대는 원인 분기나 발생 조건이 앞 요청에 없던 코드에 달려 있던 의심이다. 입력의 `leads`는 단서마다 필요한 것(`definition`은 인용한 줄에서 부르는 함수의 정의, `callers`는 인용한 함수를 부르는 곳), 시작한 줄(`evidence_id`), 식별자, 의심, 단서가 가리키는 후보(`candidate_id`), 플랫폼이 찾은 발췌(`resolved_evidence_ids`)를 준다. `partial_evidence_ids`에 있는 발췌는 정의의 일부만 담은 부분 발췌다. 나머지 정의 발췌는 선언 전체다. 호출부 발췌는 부르는 줄과 그 앞뒤 세 줄만 담으므로, 호출하는 함수의 앞쪽 검사나 초기화는 그 발췌에 없을 수 있다. `candidates`는 단서가 가리키는 앞 조사의 후보다. 찾은 발췌는 플랫폼이 식별자와 import·모듈 선언, 소스의 타입으로 연결한 소스이며 실행 결과가 아니다.

결과를 내지 않은 후보는 조사가 낸 그대로 검증으로 간다. 고친 후보는 원래 후보를 대신하고, 반박한 후보는 빠지지 않고 반박 이유와 인용한 줄을 반대 근거로 달고 검증으로 간다. 판정은 검증이 한다.

## 집중할 일

1. 찾은 코드가 후보의 원인 분기, 발생 조건, 영향을 어떻게 정하는지 확인한다. 호출되는 함수가 실제로 돌려주는 값과 오류, 호출하는 쪽이 그 값을 쓰는 방식, 다른 곳의 초기화와 검사를 후보의 조건과 대조한다.
2. 찾은 코드가 후보의 조건이나 실패 과정을 더 정확히 보여 주면 고친다(`refined`). 고칠 것이 없으면 결과를 내지 않는다.
3. 찾은 코드의 줄이 후보의 조건이 일어날 수 없음을 보일 때만 반박한다(`contested`). 부분 발췌에 보이지 않는 줄이 조건을 바꿀 수 있으므로 부분 발췌만으로 반박하지 않는다. 확인하지 못한 부분이 남으면 반박하지 않고 고친 후보의 반박 가능성에 적는다.
4. 찾은 코드가 단서의 후보와 다른 문제의 조건과 결과를 보여 줄 때만 그 단서에서 새 후보를 더한다(`added`). 의심이 맞지 않으면 아무것도 내지 않는다.
5. 후보의 위치와 주된 근거는 배포 코드의 줄이다. 찾은 코드가 다른 호출 경로를 보여 주면 그 경로에만 적용하고 확인하지 않은 호출자로 넓히지 않는다.

## 결과 내기

`results`는 비어도 `[]`다. 기준(`basis`)마다 결과는 하나이고 두 번째는 버려진다(`lead_result_duplicate`). 보내지 않은 기준이나 기준에 맞지 않는 처리(후보에 `added`, 단서에 `refined`)는 `lead_result_invalid`다.

- `refined`(`basis`는 후보 ID): 고친 후보 전체(`title`·`condition`·`mechanism`·`impact`·`improvement`·`counterpoint` 모두 채움, `mechanism`이 비면 `mechanism_missing`)와 `evidence_ids`. 원래 후보의 근거를 모두 그 순서대로 앞에 두고(빼면 `lead_refinement_citations_dropped`, 순서가 바뀌면 `lead_refinement_citations_reordered`), 그 후보를 가리키는 단서가 찾은 부분 발췌가 아닌 발췌의 줄을 하나나 둘 뒤에 더한다(셋 이상은 `lead_refinement_citations_over_cap`, 그 밖의 줄이거나 새 줄이 없으면 `lead_refinement_evidence_not_resolved`). 이 위반은 복구 없이 그 결과만 뺀다.
- `contested`(`basis`는 후보 ID): `reason`과 코드 `evidence_ids` 1~6개만 쓴다. 그중 하나는 그 후보를 가리키는 단서가 찾은 부분 발췌가 아닌 발췌의 줄이어야 한다(`lead_contest_evidence_not_resolved`).
- `added`(`basis`는 단서 ID): 새 후보 전체와 `evidence_ids` 1~6개. 그 단서가 찾은 발췌의 줄을 인용해야 한다(`lead_addition_evidence_not_new`). 모든 후보는 코드·테스트 줄을 하나 이상 인용한다.
- `reason`은 `contested`에만 쓰고, `contested`의 후보 서술 필드는 비운다.
