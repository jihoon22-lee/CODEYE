// Wording of the run screen's status sentence, elapsed time, quiet notice, failure headline and
// cancel flow. Plain words: no internal terms (plan revision, weight, task keys).

export const runProgressKo = {
  // Verb phrase of each stage while it runs, and the noun a count is given in.
  stagePhrases: {
    source: { now: '소스 사본을 준비하고 있습니다.', unit: null },
    environment: { now: '프로젝트의 언어와 도구 환경을 확인하고 있습니다.', unit: '확인 항목' },
    documents: { now: '프로젝트 문서를 읽고 있습니다.', unit: '문서 작업' },
    build: { now: '빌드를 실행하고 있습니다.', unit: '빌드 작업' },
    test: { now: '기존 테스트를 실행하고 있습니다.', unit: '테스트 작업' },
    static_analysis: { now: '분석기를 실행하고 있습니다.', unit: '검사' },
    code_review: { now: 'AI가 코드를 검토하고 있습니다.', unit: '검토 작업' },
    report: { now: '보고서를 작성하고 있습니다.', unit: null },
  } as Record<string, { now: string; unit: string | null }>,
  stageUnknownNow: '분석의 한 단계를 진행하고 있습니다.',
  alsoRunning: (phrase: string) => `함께 ${phrase}`,
  count: (unit: string, finished: number, planned: number | null) => (planned === null ? `${unit} ${finished}개 끝남.` : `${unit} ${planned}개 중 ${finished}개 끝남.`),
  stageNoun: (name: string) => `${name} 단계`,
  stageNounUnknown: '알 수 없는 단계',

  // Run-level sentences when the stages do not say more.
  queued: '분석 시작을 기다리고 있습니다.',
  queuedUnknownReason: '분석 시작을 기다리고 있습니다.',
  preparing: '소스 사본을 준비하고 있습니다.',
  planning: '분석할 일을 정하고 있습니다.',
  between: '다음 단계로 넘어가고 있습니다.',
  finalizing: '보고서를 작성하고 있습니다.',
  runningUnrecorded: (tasks: string) => `분석을 진행하고 있습니다. 작업 ${tasks}`,
  cancelRequested: '취소 요청을 받았습니다.',
  cancelling: '실행 중인 도구를 멈추고 있습니다.',
  completed: '분석이 끝났습니다.',
  completedReport: '분석이 끝났습니다. 보고서를 볼 수 있습니다.',
  skipped: '소스·도구·설정이 직전 예약 분석과 같아 그 보고서를 그대로 씁니다.',
  skippedBasis: (revision: number) => `같은 입력의 보고서(리비전 ${revision}) 열기`,
  skippedBasisGone: '그 실행의 보고서는 더 이상 없습니다. 새로 분석하려면 다시 시도를 누르세요.',
  unknownStatus: '이 화면이 모르는 상태입니다.',
  loading: '실행 상태를 불러오는 중입니다.',

  // Estimate label next to the percent: the denominator can change while the run is planned.
  estimate: '추정',
  estimateNote: '추정치입니다. 할 일이 더해지면 줄어들 수 있습니다.',

  // Elapsed time.
  timing: {
    waiting: (span: string) => `대기 ${span}째`,
    waitingJustNow: '방금 대기열에 들어갔습니다',
    running: (span: string) => `시작한 지 ${span}`,
    runningJustNow: '방금 시작했습니다',
    requested: (span: string) => `요청한 지 ${span}`,
    took: (span: string) => `걸린 시간 ${span}`,
    lessThanMinute: '1분 미만',
    minutes: (n: number) => `${n}분`,
    hours: (h: number, m: number) => (m === 0 ? `${h}시간` : `${h}시간 ${m}분`),
    days: (d: number, h: number) => (h === 0 ? `${d}일` : `${d}일 ${h}시간`),
    dated: (month: number, day: number, clock: string) => `${month}월 ${day}일 ${clock}`,
    seconds: (n: number) => `${n}초`,
    minutesSeconds: (m: number, s: number) => (s === 0 ? `${m}분` : `${m}분 ${s}초`),
  },

  // No new progress record for a while. It says what the page knows, not that the run is stuck.
  quiet: {
    title: (span: string) => `${span}째 새 진행 기록이 없습니다.`,
    // The time is in the viewer's time zone; a record from another day carries its date.
    last: (when: string) => `마지막 진행 기록은 ${when}입니다(이 화면의 시간대 기준).`,
    reassure: '빌드나 AI 검토는 한동안 기록 없이 진행되기도 합니다.',
    cancelOption: '기다리지 않으려면 분석을 취소할 수 있습니다.',
    cancelNotAllowed: '취소는 소유자·관리 담당·실행 담당이 할 수 있습니다.',
    admin: '서비스 관리자라면 서비스가 도는 컴퓨터에서 codeye status로 분석 에이전트의 상태를 확인할 수 있습니다.',
    cancelling: '취소 정리가 오래 걸리고 있습니다.',
  },

  // The one-line reason under the status badge.
  headline: {
    failed: '분석이 실패했습니다.',
    timedOut: '시간이 초과되어 분석이 끝나지 못했습니다.',
    partial: '일부만 끝났습니다.',
    cancelled: '분석이 취소되었습니다.',
    // The run asked for an analysis this service no longer does; it ended without starting.
    profileReplaced: '분석 방식이 바뀌어 다시 시작해야 합니다.',
    // By the cause the server gives (recovery.cause); the first is for a cause this screen does
    // not know or a server that does not say.
    recovery: '분석하던 컴퓨터에서 작업이 모두 멈췄는지 확인하지 못했습니다.',
    recoveryUnresponsive: '분석하던 컴퓨터가 응답하지 않아, 작업이 모두 멈췄는지 확인하지 못했습니다.',
    recoveryCleanup: '분석하던 컴퓨터가 작업을 마쳤다고 알렸지만, 그 작업이 실행한 프로그램이 모두 끝났는지 확인하지 못했습니다.',
    // The attempt finished with results (recovery.on_confirm finish): only the cleanup
    // confirmation is left. The report is out, or not yet: it comes shortly, or after the
    // confirmation when the analysis result did not record the uncertain cleanup itself.
    recoveryFinished: '분석은 끝났고 보고서를 볼 수 있습니다. 분석하던 컴퓨터에서 프로그램이 모두 끝났는지 확인만 남았습니다.',
    recoveryFinishedNoReport: '분석은 끝났습니다. 분석하던 컴퓨터에서 프로그램이 모두 끝났는지 확인만 남았습니다. 보고서는 곧 나오거나 확인 뒤에 나옵니다.',
    noStage: '어느 단계에서 멈췄는지 기록이 없습니다.',
    failedAt: (noun: string) => `멈춘 곳: ${noun}.`,
    notFinished: (noun: string) => `끝나지 못한 곳: ${noun}.`,
    lastStage: (noun: string) => `마지막 단계: ${noun}.`,
    reason: (text: string, hint: string | null) => (hint === null ? `사유: ${text}.` : `사유: ${text}. ${hint}.`),
    reasonText: (text: string) => `사유: ${text}.`,
    skippedAt: (noun: string) => `제외된 곳: ${noun}.`,
    reasonUnknown: '사유: 이 화면이 모르는 코드입니다.',
    timedOutCount: (n: number) => `시간 초과 ${n}건.`,
    reportKept: '끝난 부분의 결과는 보고서에서 볼 수 있습니다.',
    reportNone: '보고서는 만들어지지 않았습니다.',
    reportSoFar: '그때까지의 결과는 보고서에서 볼 수 있습니다.',
    toStages: '단계별 결과 보기',
    toGaps: '보고서에서 빠진 부분 보기',
    gapsLoading: '보고서를 불러오는 중입니다. 잠시 뒤 다시 눌러 주세요.',
    gapsFailed: '보고서를 불러오지 못했습니다. 보고서 영역의 다시 가져오기를 먼저 눌러 주세요.',
  },

  // Cancel flow: the states the run passes through, from its status.
  cancelFlow: {
    label: '취소 진행',
    requested: '취소 요청 접수',
    requestedNow: '분석 에이전트가 요청을 받으면 다음으로 넘어갑니다.',
    stopping: '실행 중인 도구를 멈추고 정리 확인',
    stoppingNow: '남은 프로세스가 없는지 확인하고 있습니다.',
    done: '취소됨으로 기록',
    current: '지금',
    finished: '끝남',
    waiting: '아직',
    cancelButtonUnavailable: '지금 상태에서는 취소할 수 없습니다.',
    cancelButtonDone: '취소를 이미 요청했습니다. 정리가 끝날 때까지 기다려 주세요.',
    retryButtonWait: '취소가 끝난 뒤에 다시 시도할 수 있습니다.',
  },

  // Who may act, shown instead of a control the viewer may not use.
  who: {
    retry: '🔒 다시 시도는 소유자·관리 담당·실행 담당이 할 수 있습니다.',
    recover: '🔒 이 확인은 소유자·관리 담당·실행 담당이 할 수 있습니다.',
  },

  // recovery_required in the user's question.
  recovery: {
    title: '분석하던 컴퓨터에서 작업이 끝났는지 확인해 주세요',
    // What happened, by the cause the server gives (recovery.cause). what is for a cause this
    // screen does not know or a server that does not say.
    what: '무슨 일이 있었나요? 분석을 맡은 컴퓨터에서 하던 작업이 완전히 멈췄는지 서비스가 확인하지 못했습니다.',
    whatUnresponsive: '무슨 일이 있었나요? 분석을 맡은 컴퓨터가 한동안 응답하지 않았습니다. 그래서 그 컴퓨터에서 하던 작업이 완전히 멈췄는지 서비스가 확인하지 못했습니다.',
    whatCleanup: '무슨 일이 있었나요? 분석을 맡은 컴퓨터는 작업을 마쳤다고 알렸습니다. 그런데 그 작업이 실행한 프로그램 가운데 끝났는지 확인하지 못한 것이 있습니다.',
    whatFinished: '무슨 일이 있었나요? 분석은 모두 끝났고, 그 결과로 보고서를 만들었습니다. 다만 분석을 맡은 컴퓨터가 그 작업이 실행한 프로그램 가운데 끝났는지 확인하지 못한 것이 있습니다. 보고서의 한계에도 이 점이 적혀 있습니다.',
    whatFinishedNoReport: '무슨 일이 있었나요? 분석은 모두 끝났습니다. 다만 분석을 맡은 컴퓨터가 그 작업이 실행한 프로그램 가운데 끝났는지 확인하지 못한 것이 있습니다. 보고서는 곧 나오며, 몇 분이 지나도 보이지 않으면 확인한 뒤에 나옵니다.',
    // Why the node could not confirm it (recovery.cleanup_notes), one plain sentence per code.
    why: '확인하지 못한 까닭',
    notes: {
      escaped_descendant_alive: '실행한 프로그램이 따로 떼어 띄운 하위 프로그램이 잠시 기다린 뒤에도 아직 돌고 있었습니다. 서비스는 이렇게 떨어져 나간 프로그램을 멈추지 않습니다.',
      output_pipe_held_open: '프로그램이 끝난 뒤에도 무언가가 그 출력을 계속 붙잡고 있었습니다.',
      main_process_not_reaped: '실행한 프로그램이 끝났다는 것을 운영체제에서 받아 내지 못했습니다.',
      process_group_still_present: '실행한 프로그램이 끝난 뒤에도 함께 띄운 프로그램이 남아 있었습니다.',
      processes_remain_after_kill: '강제로 멈춘 뒤에도 남은 프로그램이 있었습니다.',
      proc_scan_failed: '돌고 있는 프로그램 목록을 읽지 못해, 남은 것이 없는지 볼 수 없었습니다.',
      containment_query_failed: '프로그램이 끝난 뒤 함께 띄운 프로그램이 남았는지 확인하지 못했습니다.',
      termination_not_confirmed: '프로그램이 끝났다는 확인을 받지 못했습니다.',
      terminate_job_failed: 'Windows에서 이 작업의 프로그램 묶음을 멈추지 못했습니다.',
      job_query_failed: 'Windows에서 이 작업의 프로그램 묶음이 비었는지 확인하지 못했습니다.',
      job_processes_remain_after_kill: 'Windows에서 강제로 멈춘 뒤에도 이 작업의 프로그램이 남아 있었습니다.',
      job_processes_remain: 'Windows에서 이 작업의 프로그램이 끝난 뒤에도 남은 프로그램이 있었습니다.',
      suspended_process_not_reaped: 'Windows에서 시작하지 못하고 멈춰 둔 프로그램이 끝났는지 확인하지 못했습니다.',
      source_acquire_unfinished: '소스 사본을 가져오기 시작했지만 끝났다는 기록이 없습니다.',
      source_acquire_uncertain: '소스 사본을 가져오던 프로그램이 끝났는지 확인하지 못했습니다.',
      process_end_not_recorded: '시작한 프로그램이 끝났다는 기록이 없습니다.',
      journal_torn: '분석하던 컴퓨터의 작업 기록 끝부분이 깨져, 일부 기록이 빠졌을 수 있습니다.',
      note_not_recorded: '프로그램이 끝났는지 확인하지 못했지만, 그 까닭은 기록되지 않았습니다.',
    } as Record<string, string>,
    noteUnknown: '이 화면이 모르는 까닭입니다.',
    noNotes: '까닭은 기록되지 않았습니다.',
    meaning: '확인한다는 것은 그 컴퓨터에서 이 분석의 프로그램이 더 돌고 있지 않다는 것을 알고 있다고 알리는 일입니다. 모르면 서비스를 운영하는 분에게 문의해야 합니다.',
    after: '그다음에는? 확인을 기록하면 같은 입력으로 분석을 처음부터 다시 실행하려고 합니다. 다시 실행하지 못하면 확인만 기록되고 이 실행은 "실패"로 끝납니다. 확인 기록은 감사 기록에 남습니다.',
    afterArchived: '이 프로젝트는 보관되어 있어, 확인을 기록해도 분석을 다시 실행하지 않습니다. 이 실행은 "실패"로 끝나며, 보관을 풀면 새로 분석할 수 있습니다. 확인 기록은 감사 기록에 남습니다.',
    // The attempt finished with results: confirming ends the run with them, archived or not.
    afterFinish: '그다음에는? 확인을 기록해도 분석을 다시 실행하지 않습니다. 이 실행은 보고서의 결과(완료나 일부 완료 등)로 끝나고, 보고서는 그대로 남습니다. 확인하기 전까지 이 실행은 그 컴퓨터의 자리를 계속 차지합니다. 확인 기록은 감사 기록에 남습니다.',
    recordOnly: '확인만 기록',
    unconfirmedStage: '? 중단 여부 미확인',
    stoppingStage: '■ 멈추는 중',
    lastRecord: (when: string) => `마지막 진행 기록 ${when}`,
    technical: '기술 세부 정보',
    // The system's terms, by cause, inside the disclosure.
    technicalBody: '상태 이름은 recovery_required입니다. 분석을 맡은 노드에서 하위 프로세스가 끝났는지 확인하지 못한 상태입니다. 노드에서 codeye status나 작업 관리자로 이 실행의 프로세스가 남아 있지 않은지 볼 수 있습니다.',
    technicalUnresponsive: '상태 이름은 recovery_required, 원인은 lease_expired입니다. 분석을 맡은 노드가 한동안 응답하지 않아 lease가 만료됐고, 그 노드에서 하위 프로세스가 끝났는지 확인하지 못한 상태입니다. 노드에서 codeye status나 작업 관리자로 이 실행의 프로세스가 남아 있지 않은지 볼 수 있습니다.',
    technicalCleanup: '상태 이름은 recovery_required, 원인은 cleanup_unconfirmed입니다. 노드가 attempt의 완료를 보고했지만 정리 결과가 uncertain이었습니다. 아래는 노드가 보낸 까닭 코드와 그 프로세스를 실행한 작업입니다. 노드에서 codeye run status나 작업 관리자로 이 실행의 프로세스가 남아 있지 않은지 볼 수 있습니다.',
    technicalNote: (task: string | null, code: string) => (task === null ? `시도 전체: ${code}` : `작업 ${task}: ${code}`),
    check: '그 컴퓨터에 이 분석의 프로그램이 남아 있지 않음을 확인했습니다',
    note: '확인하기 전에는 다시 실행하지 않습니다. 같은 컴퓨터에서 이전 작업이 계속 돌고 있으면 새 작업과 겹칠 수 있기 때문입니다.',
  },

  // The operator's recovery confirmations of this run (operator_recoveries of GET /runs/{id}) and
  // what the node that ran each attempt answered. The node appears only when the server sent it
  // (administrators).
  operatorRecoveries: {
    title: '중단 확인과 노드의 답',
    intro: '사람이 이 실행의 시도가 멈췄다고 확인한 기록입니다. 그 시도를 맡았던 노드가 확인을 받아 남은 프로세스가 없음을 검사하기 전까지는 그 노드의 작업 사본을 지우지 않고 보호합니다.',
    confirmed: (when: string) => `${when}에 확인`,
    answered: (when: string) => `노드의 답 ${when}`,
    attempt: '시도',
    node: (name: string) => `노드 ${name}`,
    leaseEpoch: (epoch: number) => `lease epoch ${epoch}`,
    states: {
      pending: '노드가 아직 이 확인을 받지 않았습니다. 받을 때까지 작업 사본은 보호됩니다.',
      acknowledged: '노드가 확인을 받았습니다. 작업 사본의 보호가 끝났고, 확인 시각부터 보존 정리 기간이 지나면 지울 수 있습니다.',
      unverifiable: '노드가 이 시도를 스스로 검사할 수 없어 작업 사본을 계속 보호합니다. 노드에서 직접 확인한 뒤 운영자가 codeye cleanup --close-recovered-attempt로 닫아야 합니다.',
      rejected: '노드가 기록과 다르다며 이 확인을 거부했습니다. 작업 사본은 계속 보호됩니다.',
    } as Record<string, string>,
    processesAlive: (n: number) => `노드에 이 시도의 기록된 프로세스 ${n}개가 아직 살아 있습니다. 작업 사본은 계속 보호되고 노드가 다시 검사합니다.`,
    stateUnknown: (raw: string) => `이 화면이 모르는 노드의 답입니다 (${raw}).`,
    // Why the node rejected a confirmation or could not check the attempt (node_code).
    codes: {
      unknown_attempt: '노드의 기록에 없는 시도입니다.',
      node_mismatch: '다른 노드에 보낸 확인입니다.',
      worker_mismatch: '노드의 기록과 워커가 다릅니다.',
      epoch_mismatch: '노드의 기록과 lease epoch이 다릅니다.',
      attempt_not_finished: '노드에서 이 시도가 아직 끝나지 않았습니다.',
      journal_write_failed: '노드가 확인을 기록하지 못했습니다. 노드 데이터 폴더의 빈 공간과 권한을 확인하세요.',
      process_identity_missing: '시작한 작업 가운데 프로세스를 알아볼 기록이 없는 것이 있습니다.',
      source_open: '소스를 가져오던 일이 끝났다는 기록이 없습니다.',
      journal_torn: '노드의 기록 끝부분이 잘려 있습니다.',
      nothing_to_check: '검사할 기록이 남아 있지 않습니다.',
      group_not_checkable: '프로세스 그룹에 남은 프로세스가 있는지 볼 수 없습니다.',
      process_identity_unsupported: '이 운영체제에서는 프로세스를 알아볼 수 없습니다.',
      process_table_unreadable: '노드의 프로세스 목록을 읽지 못했습니다.',
    } as Record<string, string>,
    code: (code: string) => `사유 코드 ${code}`,
    verifications: {
      identity_and_group: '기록된 모든 프로세스와 그 프로세스 그룹이 비어 있음을 노드가 검사했습니다.',
      identity_windows_job: '기록된 모든 프로세스가 끝났음을 노드가 검사했습니다. job object 안의 하위 프로세스는 에이전트가 다시 시작한 뒤라 검사하지 못했습니다.',
      operator_asserted: '노드가 검사하지 못한 것을 운영자가 노드에서 직접 확인했다고 밝혔습니다. 노드가 검증한 것은 아닙니다.',
      already_confirmed: '노드 자신의 정리 확인이나 앞선 운영자 확인으로 이미 닫혀 있었습니다.',
    } as Record<string, string>,
    verificationUnknown: (raw: string) => `검사 방법: ${raw}`,
  },

  // Details disclosure rows.
  details: {
    requestedAt: '요청 시각',
    startedAt: '시작 시각',
    finishedAt: '끝난 시각',
    lastRecord: '마지막 진행 기록',
    checkedAt: '서버 확인',
    statusCode: '상태 코드',
    lastAnswer: '이 화면이 서버 응답을 받은 시각',
  },
};
