# 회귀 집합

검토 지침을 고칠 때 한 번 실행하는 개발용 회귀 사례다. 지침 작성자가 읽을 수 있는 사례이므로 독립 평가가 아니다. 실행 방법과 판정 기준은 [품질 평가](../../docs/EVALUATION.md#회귀-집합)에 있다.

| 파일 | 내용 |
|---|---|
| `corpus.json` | Go 결함·수정 10쌍(`Q01`~`Q10`, 변형 `before`·`after`) |
| `pull_requests.json` | Go pull request 다섯 개(`P01`~`P05`): base·head 커밋, PR 제목과 설명, 라벨 |
| `corpus.py` | 입력 생성(`materialize`, `pull_request_trees`, `pull_request_repository`)과 `--check` |

- 사례를 더하면 `python3 fixtures/regression/corpus.py --check`가 통과해야 한다. 결함·수정 쌍은 수정 전 계약 시험 실패와 수정 후 통과를, pull request 사례는 base 통과와 head 실패(정상 사례 `kind: clean`은 둘 다 통과), gofmt 형식, head의 라벨 함수, 지운 줄 hunk 수와 `required_limitations`의 일치, 커밋 SHA 재현을 확인한다.
- pull request 사례의 ID는 `P`와 두 자리 숫자다. 라벨·계약 시험·설명 외의 정답은 저장소와 커밋 어디에도 넣지 않는다(설명은 PR 설명으로 모델에 가는 입력이다).
- 실행: `scripts/regression_pilot.py`(`CODEYE_PILOT_CASES=P01,...`)가 사례를 가짜 GitHub API와 로컬 Git mirror로 실제 pull request run으로 돌리고 `pull-request-score.json`에 판정을 남긴다. 검토 경로는 `CODEYE_PILOT_REVIEW_PATH`(`auto` 기본·`excerpt`·`direct`, PR 사례의 직접 검토는 `direct`)로 바꾼다([평가](../../docs/EVALUATION.md)).
