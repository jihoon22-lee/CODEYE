// Strings of the actions on one finding card (FindingActions.tsx): the judgement, the link to the
// finding, the fix request the server builds and the GitHub issue. The disposition names are the
// shared names of ko.history.dispositions; the open button names the action ("다시 열기").
import { codeLabels } from './codeLabels';

const names = codeLabels.dispositions;

export const findingActionsKo = {
  group: (title: string) => `발견 처리: ${title}`,
  // judgement
  judgement: '판정',
  atPublication: (revision: number) => `이 보고서(리비전 ${revision}) 게시 시점`,
  current: '현재 프로젝트 판정',
  same: '게시 시점과 현재 판정이 같습니다.',
  differs: '게시 뒤 판정이 바뀌었습니다. 이 보고서의 집계는 게시 시점 판정으로 계산한 값 그대로입니다.',
  currentLoading: '현재 판정을 불러오는 중입니다…',
  currentFailed: '현재 판정을 불러오지 못했습니다. 이 보고서의 게시 시점 판정만 표시합니다.',
  currentMissing: '현재 판정 정보에 이 발견이 없습니다.',
  choices: { false_positive: names.false_positive, accepted_risk: names.accepted_risk, fixed_by_user: names.fixed_by_user, open: '다시 열기' } as Record<string, string>,
  choiceLabel: (choice: string, title: string) => `${choice}: ${title}`,
  form: (choice: string) => `${choice} 판정 기록`,
  reason: '사유(선택)',
  reasonHint: '비워 두면 사유를 입력하지 않았다는 고정 문장으로 기록합니다. 기록은 고치거나 지울 수 없는 감사 이력입니다.',
  defaultReason: (choice: string) => `발견 카드에서 '${choice}' 판정을 기록함(사유 입력 없음)`,
  replacesScope: '지금 판정에는 만료일이나 적용 경로가 있습니다. 여기서 기록하면 만료일과 적용 경로가 없는 판정으로 바뀝니다. 만료일과 적용 경로를 유지하거나 정하려면 아래의 자세한 양식을 쓰세요.',
  save: '판정 기록',
  saving: '기록하는 중…',
  cancel: '취소',
  saved: (choice: string) => `'${choice}' 판정을 기록했습니다. 목록 위치가 바뀌면 이 발견으로 다시 이동합니다.`,
  // link and fix request
  share: '링크와 수정 요청문',
  linked: '링크한 발견',
  copyLink: '발견 링크 복사',
  copyLinkLabel: (title: string) => `발견 링크 복사: ${title}`,
  linkCopied: '발견 링크를 복사했습니다.',
  linkCopyFailed: '자동으로 복사하지 못했습니다. 이 주소를 선택해 복사하세요:',
  // fix request
  copyRequest: '수정 요청문 복사',
  copyRequestLabel: (title: string) => `수정 요청문 복사: ${title}`,
  requestCopied: '수정 요청문을 복사했습니다. 코딩 도우미나 이슈에 붙여 넣으세요.',
  copyFailed: '자동으로 복사하지 못했습니다. 아래에 펼친 글을 선택해 복사하세요.',
  requestLoading: '수정 요청문을 만드는 중입니다…',
  requestFailed: '수정 요청문을 가져오지 못했습니다.',
  requestPreview: '수정 요청문 미리 보기',
  // the finding the address names
  notInRevision: (revision: number, id: string) => `이 보고서(리비전 ${revision})에는 링크한 발견(${id})이 없습니다. 다른 실행이나 리비전의 발견이거나 잘못된 링크입니다.`,
  notShown: (id: string) => `링크한 발견(${id})은 이 보고서에 있지만 화면의 발견 목록에 나오지 않는 항목입니다. JSON 내보내기에서 확인하세요.`,
  noReportYet: '링크한 발견은 이 실행의 보고서가 게시되면 열립니다. 아직 게시된 보고서가 없습니다.',
  noReport: '이 실행에는 게시된 보고서가 없어 링크한 발견을 열 수 없습니다.',
};

// The GitHub issue of a finding (docs/GITHUB.md#발견에서-이슈-만들기). Every reason the server may
// give has its own sentence; an unknown one falls back to unavailable.
export const findingIssueKo = {
  fold: 'GitHub 이슈',
  loading: 'GitHub 이슈 상태를 확인하는 중입니다…',
  loadFailed: 'GitHub 이슈 상태를 확인하지 못했습니다.',
  retry: '다시 확인',
  existing: (n: number) => `이슈 #${n}`,
  existingLabel: (n: number, repository: string) => `GitHub 이슈 #${n} 열기 (${repository}, 새 창)`,
  // The link on a collapsed finding row (the comparison does not name the repository).
  rowLabel: (n: number) => `이 발견으로 만든 GitHub 이슈 #${n} 열기 (새 창)`,
  createdBy: (who: string, when: string) => who ? `${who}님이 ${when}에 만들었습니다.` : `${when}에 만들었습니다.`,
  otherRun: '이 발견과 같은 식별의 발견에서 만든 이슈입니다.',
  sentWithCode: (withCode: boolean) => withCode ? '코드 발췌와 서술을 포함해 보냈습니다.' : '코드 발췌와 서술 없이 보냈습니다.',
  target: (repository: string) => `만들 곳: ${repository}`,
  account: '이슈는 서비스의 플랫폼 GitHub 계정으로 만들어집니다.',
  includeCode: '코드 발췌와 서술 포함',
  includeCodeHint: '끄면 위치·검증 상태·심각도와 고정 문구만 보냅니다. 저장소를 볼 수 있는 모든 사람이 이슈를 읽을 수 있습니다.',
  previewLabel: '만들 이슈 미리 보기',
  previewTitle: '제목',
  previewBody: '본문',
  previewLoading: '미리 보기를 만드는 중입니다…',
  create: '이 내용으로 GitHub 이슈 만들기',
  createLabel: (title: string) => `이 내용으로 GitHub 이슈 만들기: ${title}`,
  creating: '이슈를 만드는 중입니다…',
  created: (n: number) => `GitHub 이슈 #${n}을 만들었습니다.`,
  adopted: (n: number) => `앞선 시도에서 만든 GitHub 이슈 #${n}을 찾아 연결했습니다.`,
  already: (n: number) => `이미 GitHub 이슈 #${n}이 있습니다.`,
  inProgress: '이 발견의 이슈를 만드는 중이거나, 앞선 시도의 결과를 GitHub에서 확인할 때까지 기다리는 중입니다. 1분쯤 뒤 다시 누르세요. 이슈를 두 번 만들지 않습니다.',
  retryNote: '결과를 확인하지 못했습니다. 다시 눌러도 이슈를 두 번 만들지 않습니다.',
  reasons: {
    issue_not_github_repository: '이 프로젝트는 GitHub 저장소가 아니어서(로컬·NFS 폴더 또는 GitHub API가 없는 호스트) 이슈를 만들 수 없습니다.',
    issue_no_fingerprint: '이 발견에는 이전 실행과 잇는 식별이 없어 이슈를 만들 수 없습니다. 새 실행의 보고서에서 만드세요.',
    issue_finding_fixed: '고쳐진 문제라서 이슈를 만들지 않습니다.',
    github_token_missing: '서비스에 이 GitHub 호스트의 플랫폼 인증정보가 없습니다. 운영자에게 연결 설정을 요청하세요.',
    issue_role_required: '이슈는 프로젝트 소유자·manager·runner만 만들 수 있습니다.',
    github_unauthorized: 'GitHub가 플랫폼 인증정보를 거부했습니다. 운영자에게 연결 설정을 확인해 달라고 요청하세요.',
    issue_write_forbidden: '플랫폼 GitHub 계정에 이 저장소의 이슈 쓰기 권한이 없습니다. 운영자에게 권한을 요청하세요.',
    issues_disabled: '이 저장소는 GitHub 이슈가 꺼져 있습니다.',
    repository_archived: '이 저장소는 보관(archived)되어 이슈를 만들 수 없습니다.',
    repository_not_found: '플랫폼 GitHub 계정으로 이 저장소를 찾을 수 없습니다.',
    repository_moved: '이 저장소의 이름이 바뀌었거나 다른 곳으로 옮겨졌습니다. 프로젝트의 저장소 주소를 새 주소로 고친 뒤 새 실행에서 만드세요.',
    issue_rejected: 'GitHub가 이 이슈를 받지 않았습니다(내용 검증 실패나 크기 제한). 다시 보내도 같은 결과입니다.',
  } as Record<string, string>,
  unavailable: '지금은 이 발견의 GitHub 이슈를 만들 수 없습니다.',
  // The permission check before the button (docs/GITHUB.md#권한-확인): the fact GitHub reported, and
  // what to do; unknown and not checked keep the button with a note.
  permissionFact: {
    classic_scope_missing: '플랫폼 토큰에 repo(공개 저장소는 public_repo) scope가 없습니다.',
    github_forbidden: 'GitHub가 플랫폼 토큰의 이슈 읽기를 거부했습니다(fine-grained 토큰이면 Issues 권한이 없습니다).',
    installation_excludes_repository: 'GitHub App 설치에 이 저장소가 들어 있지 않습니다.',
  } as Record<string, string>,
  permissionWhere: '관리자는 관리 > Git 공급자 > 권한 확인에서 이 저장소를 확인하고, 플랫폼 토큰에 이슈 쓰기 권한(classic 토큰의 repo, fine-grained 토큰의 Issues: Read and write)을 줄 수 있습니다.',
  permissionUnknown: 'GitHub가 플랫폼 토큰의 이슈 쓰기 권한을 알려 주지 않아 미리 확인하지 못했습니다. 만들 때 GitHub가 거부하면 그 이유를 보입니다.',
  permissionNotChecked: '플랫폼 토큰의 이슈 쓰기 권한을 확인하지 못했습니다(GitHub 연결·요청 한도). 만들 때 GitHub가 판단합니다.',
  permissionCheckedAt: (when: string) => `권한 확인: ${when}`,
};
