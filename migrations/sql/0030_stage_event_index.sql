-- 단계 표시에는 작업 생성 시각, 대화 진행, 기록을 마친 상태만 필요하다.
-- activity.go의 stageSelect에서 생성 시각과 진행 기록을 따로 읽는다.
CREATE INDEX events_stage_idx ON events (run_id, sequence)
    WHERE type = 'task.created' OR type = 'task.progress'
       OR (type = 'task.status' AND payload ? 'record_status');
