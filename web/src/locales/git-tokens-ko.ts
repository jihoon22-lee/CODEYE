// Korean texts of the personal Git access token panel on the account screen (docs/GITHUB.md#개인-토큰).
// States and check results are the service's structured codes.

export const gitTokensKo = {
  title: 'Git 접근 토큰',
  hint: '내가 소유한 프로젝트의 소스를 이 토큰으로 읽습니다. 저장한 값은 다시 보이지 않습니다.',
  loadFailed: 'Git 접근 토큰을 불러오지 못했습니다.',
  empty: '설정된 Git 호스트가 없습니다.',
  states: {
    none: '○ 토큰 없음',
    valid: '✓ 저장됨',
    rejected: '✗ 거부됨',
    unavailable: '⚠ 읽을 수 없음',
  } as Record<string, string>,
  stateUnknown: (raw: string) => `알 수 없는 상태 (${raw})`,
  login: (login: string) => `계정 ${login}`,
  kinds: { classic: 'classic', fine_grained: 'fine-grained' } as Record<string, string>,
  tokenInput: (host: string) => `${host} 개인 토큰`,
  save: '저장하고 확인',
  saving: '확인하는 중…',
  check: '다시 확인',
  checkFor: (host: string) => `${host} 개인 토큰 다시 확인`,
  remove: '지우기',
  removeFor: (host: string) => `${host} 개인 토큰 지우기`,
  saved: (host: string) => `${host} 토큰을 저장했습니다.`,
  checked: (host: string) => `${host} 토큰을 다시 확인했습니다.`,
  removed: (host: string) => `${host} 토큰을 지웠습니다.`,
  fetchUnavailable: '⚠ 지금은 서비스의 분석 에이전트가 개인 토큰을 쓸 수 없어, 개인 토큰으로 읽는 분석은 기다립니다.',
  wait: (seconds: number) => `⏳ ${seconds}초 뒤에 다시 할 수 있습니다.`,
  errors: {
    GITHUB_TOKEN_REFUSED: '✗ GitHub가 토큰을 거부했습니다. 저장하지 않았습니다.',
    GITHUB_FORBIDDEN: '✗ GitHub가 이 토큰으로 계정 정보를 읽지 못하게 했습니다. 저장하지 않았습니다.',
    GITHUB_RATE_LIMITED: '◷ GitHub 요청 한도에 걸렸습니다. 저장하지 않았습니다.',
    GITHUB_UNAVAILABLE: '⚠ GitHub에 닿지 못해 토큰을 확인하지 못했습니다. 저장하지 않았습니다.',
    GIT_PERSONAL_TOKEN_UNAVAILABLE: '⚠ 저장한 토큰을 읽을 수 없습니다. 다시 저장하거나 지우세요.',
    INVALID_REQUEST: '한 줄의 토큰만 붙여 넣으세요.',
  } as Record<string, string>,
};
