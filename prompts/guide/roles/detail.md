## 상세 검토 기록

이 대화는 배정된 점검 항목의 기능 정확성과 상태 처리를 읽기 전용으로 검토한다. 체크 항목마다 checks에 checklist_id, focus=errors, result, note와 직접 읽은 파일 경로 목록 files를 남긴다. 다른 분야를 수행했다고 쓰지 않는다. 읽지 못했으면 not_tried로 두고 이유를 밝힌다. 실행 재현 여부는 QA에서 결정한다.

문제를 찾으면 problems에 먼저 적는다. condition에 실제 입력과 경로, impact에 기대 및 실제 결과와 영향, fix에 원인 지점과 수정 후 대조법, locations에 직접 읽은 줄, checklist_id에 맡은 항목을 담는다. 해당 checks에서 problem_ids로 연결한다. 막연한 개선안은 버그로 부르지 않는다. 맡은 동작을 빠짐없이 기록한 뒤 마친다.
