// The analysis outside its report: what the start and schedule forms say of it, the names of its
// thirteen stages, and what the run screen says while one of them runs. The report and the run
// screen name a stage the same way.
export const analysisStagesKo = {
  phases: {
    understanding: '프로젝트 이해', preparation: '빌드·기본 검사', structure: '구조 분석',
    analysis: 'AI 코드 분석', qa: '실행 QA', report: '보고서 작성',
  },
  phaseList: '분석 단계',
  resultUnknown: '결과 미기록',
  choice: {
    label: '분석 방식',
    // Every profile a stored run can have, by its API value.
    names: { focused: '이전 방식', 'deep-review': '이전 방식', 'with-tests': '이전 방식(테스트 포함)', stages: '단계별 분석' } as Record<string, string>,
    line: '프로젝트를 이해하고 빌드와 기본 검사, 구조 분석, AI 코드 분석, 실행 QA를 거쳐 보고서를 작성합니다. 프로젝트 크기와 모델 속도에 따라 몇 시간 걸립니다.',
    pullRequest: 'pull request는 바뀐 파일과 관련된 것만 봅니다. 포크에서 온 pull request는 코드를 실행하지 않아 빌드·실행 준비, 테스트, 앱 실행·QA, 부하 테스트가 못 함으로 남습니다.',
    start: '분석 시작',
    startScoped: (n: number) => `선택한 경로 ${n}곳 분석 시작`,
    close: '닫기',
    codeOff: '"저장소의 빌드 스크립트 실행"이 꺼져 있어 빌드·실행 준비, 테스트, 앱 실행·QA, 부하 테스트는 못 함으로 남습니다.',
    modelOff: '모델을 쓰지 않아 도구가 하는 일만 하고, 나머지는 못 함으로 남습니다.',
    turnOn: '켜기',
    openManage: '프로젝트 설정에서 켜기',
    openAdmin: '관리 화면 열기',
    askManager: '프로젝트의 소유자나 관리 담당이 설정 탭에서 켤 수 있습니다.',
    askAdmin: '관리자에게 요청하세요.',
  },
  names: {
    source: '소스 준비',
    environment: '환경 파악',
    documents: '문서 읽기',
    build: '빌드·실행 준비',
    static_analysis: '정적 분석',
    structure: '구조 분석',
    checklist: '점검 목록 작성',
    test: '테스트',
    code_review: '코드 검토',
    conformance: '구현 확인',
    app: '앱 실행·QA',
    load: '부하 테스트',
    recheck: '문제 재확인',
    summary: '종합',
  } as Record<string, string>,
  phrases: {
    source: { now: '소스 사본을 준비하고 있습니다.', unit: null },
    environment: { now: '언어와 도구, 실행 방법을 파악하고 있습니다.', unit: '작업' },
    documents: { now: '문서를 읽고 약속한 기능을 적고 있습니다.', unit: '작업' },
    build: { now: '의존성을 받고 빌드해 앱을 띄워 보고 있습니다.', unit: '작업' },
    static_analysis: { now: '분석기를 돌리고 결과를 읽고 있습니다.', unit: '작업' },
    structure: { now: '크기와 중복, 모듈 사이의 관계를 보고 있습니다.', unit: '작업' },
    checklist: { now: '이 프로젝트에서 볼 것을 정하고 있습니다.', unit: '작업' },
    test: { now: '테스트를 돌리고 있습니다.', unit: '작업' },
    code_review: { now: '점검 목록에 따라 코드를 읽고 있습니다.', unit: '작업' },
    conformance: { now: '약속한 기능이 구현되어 있는지 확인하고 있습니다.', unit: '작업' },
    app: { now: '앱을 띄워 직접 써 보고 있습니다.', unit: '작업' },
    load: { now: '앱에 부하를 걸어 보고 있습니다.', unit: '작업' },
    recheck: { now: '찾은 문제를 하나씩 다시 확인하고 있습니다.', unit: '작업' },
    summary: { now: '결과를 모아 보고서를 만들고 있습니다.', unit: '작업' },
  } as Record<string, { now: string; unit: string | null }>,
  // What the record of an ended stage says became of it, the same words in the run and the report.
  recordStatus: { done: '했음', partial: '일부', not_done: '못 함', not_applicable: '해당 없음' } as Record<string, string>,
  recordIcon: { done: '✓', partial: '△', not_done: '✕', not_applicable: '–' } as Record<string, string>,
  // Without the record's word: that the tasks of a stage all ended says nothing of what the stage
  // could do, and a stage none of whose tasks could run was not done. Every stage is known from the
  // start: one that is not planned yet simply waits.
  states: { plan_pending: '◷ 대기', succeeded: '✓ 끝남', skipped: '✕ 못 함' } as Record<string, string>,
  // The unfinished stages of an ended run: by name up to three, then the first and how many others.
  several: (names: string[]) => names.length <= 3 ? names.join(', ') : `${names[0]} 외 ${names.length - 1}개 단계`,
  // An unfinished run every stage of which is done: some tool work the report asks for is missing.
  toolsOnly: '해당하는 단계는 모두 했습니다. 도구 검사 일부를 하지 못했습니다.',
  reasonOf: (name: string, reason: string) => `${name}의 ${reason}`,
  undone: (stages: string) => `끝내지 못함: ${stages}`,
  // A tool of a later stage that ran ahead of it (the secret check runs before every stage).
  ahead: '◔ 먼저 시작함',
  // A stage's work in the list: tasks the server counts, and the time.
  finishedOf: (finished: number, planned: number) => `${planned}개 중 ${finished}개 끝남`,
  // The conversation a stage of several holds: it splits its items among them.
  conversation: (number: number, total: number) => `${total}묶음 중 ${number}번째`,
  since: (clock: string) => `${clock} 시작`,
  took: (span: string) => `걸린 시간 ${span}`,
};
