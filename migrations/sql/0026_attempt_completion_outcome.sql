-- CODEYE: 노드가 완료 보고에 적은 결과(A140).
--
-- 0001~0025와 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema), 외래키는 ON DELETE RESTRICT.
-- 기존 행은 바꾸지 않는다. 이전 행의 NULL은 "결과가 기록되지 않음"이다.

-- ---------------------------------------------------------------------------
-- attempts.completion_outcome: 완료 요청의 outcome
-- ---------------------------------------------------------------------------
-- completion_status는 완료를 받을 때 controller가 정한 run 상태라서, 정리를 확인하지 못한 완료에서는
-- recovery_required가 되고 노드가 알린 결과(succeeded·partial 등)가 남지 않는다. 이 값은 그 결과다.
-- 정리를 확인하지 못했어도 결과가 succeeded·partial이고 결과 manifest가 있는 attempt는 run을
-- recovery_required로 둔 채 보고서를 게시하고, 정리 확인이 그 run을 다시 실행하지 않고 끝낸다.
-- 값이 NULL인 이전 attempt는 지금까지처럼 확인 뒤 실패로 끝나고 다시 실행된다.

ALTER TABLE attempts
    ADD COLUMN completion_outcome text NULL
        CHECK (completion_outcome IS NULL OR completion_outcome IN ('succeeded', 'partial', 'failed', 'cancelled', 'skipped'));
