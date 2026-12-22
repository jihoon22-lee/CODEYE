-- CODEYE: 저장된 예약의 분석을 열세 단계 분석으로 바꾼다(결정 A235).
--
-- 다른 migration과 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema).
--
-- 새 실행 요청의 profile은 stages 하나다. 예약은 저장된 요청을 그대로 실행하므로 옛 이름을 담은 예약은 여기서
-- 바꾼다. 범위와 나머지 값, 주기, 켜짐, 다음 시각, version, 이미 정한 occurrence는 그대로다. 지운 예약은 다시
-- 실행되지 않으므로 바꾸지 않는다. 실행(runs)의 요청은 이력이며 바뀌지 않는다.

UPDATE schedules
SET run_request = jsonb_set(run_request, '{profile}', '"stages"')
WHERE deleted_at IS NULL
  AND run_request ->> 'profile' IN ('deep-review', 'with-tests', 'focused');
