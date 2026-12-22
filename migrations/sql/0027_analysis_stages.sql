-- CODEYE: tasks.stage에 열세 단계 분석의 일곱 단계를 더한다(결정 A203).
--
-- 다른 migration과 같은 규칙: BEGIN/COMMIT 없음, 비한정 이름(current_schema).
-- 0006의 값 여섯은 그대로 두고 structure, checklist, conformance, app, load, recheck, summary를 받는다.
-- 저장된 행은 바뀌지 않는다. 이전 실행은 저장된 단계로 그대로 보인다.
--
-- 0006이 열과 함께 만든 이름 없는 CHECK의 이름은 PostgreSQL의 규칙대로 tasks_stage_check다.

ALTER TABLE tasks DROP CONSTRAINT tasks_stage_check;
ALTER TABLE tasks ADD CONSTRAINT tasks_stage_check CHECK (stage IS NULL OR stage IN (
    'environment', 'documents', 'build', 'static_analysis', 'structure', 'checklist', 'test',
    'code_review', 'conformance', 'app', 'load', 'recheck', 'summary'));
