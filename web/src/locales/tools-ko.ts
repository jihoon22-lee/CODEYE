// Korean texts of the tools screen, keyed by the tool name the service reports (internal/toolfind).
// group: the language group the tool serves ('common' for tools of every language); purpose: one
// line on what it does; loses: what a user loses while it is missing. A name not listed here still
// shows, in the common group, with the service's own wording.

export type ToolGroup = 'common' | 'go' | 'python' | 'javascript' | 'java' | 'cpp' | 'rust';

// The order of the groups on the screen when no project says otherwise.
export const TOOL_GROUPS: readonly ToolGroup[] = ['common', 'go', 'python', 'javascript', 'java', 'cpp', 'rust'];

export type ToolText = { group: ToolGroup; purpose: string; loses: string };

export const toolGroupNames: Record<ToolGroup, string> = {
  common: '공통', go: 'Go', python: 'Python', javascript: 'JS/TS', java: 'Java', cpp: 'C/C++', rust: 'Rust',
};

export const toolTexts: Record<string, ToolText> = {
  git: { group: 'common', purpose: 'Git 저장소를 가져옵니다.', loses: '저장소 주소로는 분석할 수 없습니다. 서버 폴더 경로는 분석할 수 있습니다.' },
  gh: { group: 'common', purpose: 'GitHub pull request를 읽고 결과를 남깁니다.', loses: 'pull request 주소를 분석하거나 결과를 pull request에 남길 수 없습니다.' },
  opencode: { group: 'common', purpose: '모델이 코드를 읽고 검토하게 합니다.', loses: 'AI 검토 없이 도구가 찾은 결과만 보고서에 실립니다.' },
  gitleaks: { group: 'common', purpose: '소스에 남은 비밀정보(키·토큰·비밀번호)를 찾습니다.', loses: '비밀정보 검사를 하지 않습니다.' },
  opengrep: { group: 'common', purpose: '여러 언어에 공통인 규칙으로 위험한 코드 패턴을 찾습니다.', loses: '언어 공통 패턴 검사를 하지 않습니다.' },
  lizard: { group: 'common', purpose: '함수의 길이와 복잡도를 잽니다.', loses: '복잡도 측정을 하지 않습니다.' },
  jscpd: { group: 'common', purpose: '여러 곳에 복사된 코드를 찾습니다.', loses: '중복 코드 검사를 하지 않습니다.' },
  go: { group: 'go', purpose: 'Go 코드를 빌드하고 go vet으로 검사합니다.', loses: 'Go 코드의 빌드 확인과 go vet 검사를 하지 않습니다.' },
  errcheck: { group: 'go', purpose: '처리하지 않은 오류 반환값을 찾습니다.', loses: '무시된 오류 검사를 하지 않습니다.' },
  staticcheck: { group: 'go', purpose: 'Go 코드의 버그와 잘못된 API 사용을 찾습니다.', loses: 'Go 정적 분석의 대부분을 하지 않습니다.' },
  python: { group: 'python', purpose: 'Python 프로젝트의 환경과 의존성을 읽습니다.', loses: 'Python 의존성을 준비하지 못해 일부 검사가 덜 정확합니다.' },
  uv: { group: 'python', purpose: 'Python 의존성을 따로 떨어진 환경에 설치합니다.', loses: 'Python 의존성을 준비하지 못해 타입 검사가 덜 정확합니다.' },
  ruff: { group: 'python', purpose: 'Python 코드의 규칙 위반과 흔한 버그를 찾습니다.', loses: 'Python 린트 검사를 하지 않습니다.' },
  mypy: { group: 'python', purpose: 'Python 타입 오류를 찾습니다.', loses: 'mypy 타입 검사를 하지 않습니다.' },
  pyright: { group: 'python', purpose: 'Python 타입 오류를 찾습니다.', loses: 'pyright 타입 검사를 하지 않습니다.' },
  bandit: { group: 'python', purpose: 'Python 코드의 보안 취약 패턴을 찾습니다.', loses: 'Python 보안 패턴 검사를 하지 않습니다.' },
  'import-linter': { group: 'python', purpose: 'Python 모듈 사이의 의존 규칙을 검사합니다.', loses: 'Python 모듈 의존 규칙 검사를 하지 않습니다.' },
  node: { group: 'javascript', purpose: 'JavaScript·TypeScript 도구를 실행합니다.', loses: 'JS/TS 검사를 하나도 하지 않습니다.' },
  npm: { group: 'javascript', purpose: 'npm 프로젝트의 의존성을 설치합니다.', loses: 'npm을 쓰는 프로젝트의 의존성을 준비하지 못합니다.' },
  pnpm: { group: 'javascript', purpose: 'pnpm 프로젝트의 의존성을 설치합니다.', loses: 'pnpm을 쓰는 프로젝트의 의존성을 준비하지 못합니다.' },
  yarn: { group: 'javascript', purpose: 'Yarn 프로젝트의 의존성을 설치합니다.', loses: 'Yarn을 쓰는 프로젝트의 의존성을 준비하지 못합니다.' },
  eslint: { group: 'javascript', purpose: 'JavaScript·TypeScript 코드의 규칙 위반을 찾습니다.', loses: 'JS/TS 린트 검사를 하지 않습니다.' },
  tsc: { group: 'javascript', purpose: 'TypeScript 타입 오류를 찾습니다.', loses: 'TypeScript 타입 검사를 하지 않습니다.' },
  'dependency-cruiser': { group: 'javascript', purpose: 'JS/TS 모듈 사이의 의존 규칙과 순환을 검사합니다.', loses: 'JS/TS 모듈 의존·순환 검사를 하지 않습니다.' },
  java: { group: 'java', purpose: 'Java 프로젝트를 빌드하고 분석기를 실행합니다.', loses: 'Java 검사를 하나도 하지 않습니다.' },
  pmd: { group: 'java', purpose: 'Java 코드의 규칙 위반을 찾습니다.', loses: 'Java 규칙 검사를 하지 않습니다.' },
  spotbugs: { group: 'java', purpose: '컴파일된 Java 코드에서 버그 패턴을 찾습니다.', loses: 'Java 버그 패턴 검사를 하지 않습니다.' },
  gcc: { group: 'cpp', purpose: 'C 코드를 GCC 분석기로 검사합니다.', loses: 'GCC 분석기 검사를 하지 않습니다.' },
  cppcheck: { group: 'cpp', purpose: 'C/C++ 코드의 버그와 정의되지 않은 동작을 찾습니다.', loses: 'cppcheck 검사를 하지 않습니다.' },
  'clang-tidy': { group: 'cpp', purpose: 'C/C++ 코드의 규칙 위반과 버그를 찾습니다.', loses: 'clang-tidy 검사를 하지 않습니다.' },
  cargo: { group: 'rust', purpose: 'Rust 프로젝트를 빌드하고 검사합니다.', loses: 'Rust 검사를 하나도 하지 않습니다.' },
  clippy: { group: 'rust', purpose: 'Rust 코드의 흔한 실수를 찾습니다.', loses: 'clippy 검사를 하지 않습니다.' },
};

// The language group of an ecosystem a report names (internal/worker/discovery/envdoc).
export function groupOfEcosystem(ecosystem: string): ToolGroup | null {
  return (TOOL_GROUPS as readonly string[]).includes(ecosystem) && ecosystem !== 'common' ? ecosystem as ToolGroup : null;
}
