<!-- codeye:pull-request-comment project=11111111-2222-4333-8444-555555555555 -->
<!-- codeye:publication run=aaaaaaaa-0000-4000-8000-000000000001 version=100 head=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -->
### CODEYE 분석 결과

- 상태: 부분 결과 · 결론: 보류
- 정적 분석 3 · 구조 0 · 중복 0 · 비밀정보 0 · AI 코드 검토 — · 참고 2
- 분석한 head: `aaaaaaa` (base `1111111`)
- **이 분석 뒤 pull request의 head가 `bbbbbbb`(으)로 바뀌었습니다. 새 커밋은 이 결과에 없습니다.**
- AI 검토를 하지 않아 변경 파일 2개는 정적 분석만 거쳤습니다.
- 삭제된 파일 1개는 검토하지 않았습니다.
- GitHub이 파일 1개의 변경 줄을 주지 않아 그 파일은 파일 단위로 셌습니다.

#### 변경 부분의 주요 발견

1. **[높음] go vet copylocks: return copies lock value: example.test/probe/bad.T contains sync.Mutex** — `bad/bad.go:10` · 변경 줄에 댓글 · [보고서에서 보기](https://codeye.example/#/projects/11111111-2222-4333-8444-555555555555/runs/aaaaaaaa-0000-4000-8000-000000000001/findings/fnd_b5df3f00a2c19083cac3)
   도구가 보고한 진단입니다.
2. **[높음] go vet copylocks: Copy passes lock by value: example.test/probe/bad.T contains sync.Mutex** — `bad/bad.go:10` · [보고서에서 보기](https://codeye.example/#/projects/11111111-2222-4333-8444-555555555555/runs/aaaaaaaa-0000-4000-8000-000000000001/findings/fnd_fd0cef568f28821757c6)
   도구가 보고한 진단입니다.

그 밖에 변경 부분에 발견 1건, 도구 진단 1건이 있고, 변경 밖(기존 코드)에 발견 2건, 도구 진단 2건이 있습니다.

- 변경 줄 댓글: 먼저 확인할 항목 2건에 변경 줄 댓글이 있습니다(이번 분석 1건, 이전 분석 1건). 한 발견에는 pull request마다 댓글을 한 번만 답니다. 이전 분석에서 단 댓글은 줄이 옮겨져도 다시 달지 않으므로 이전 커밋의 줄에 있을 수 있습니다. 먼저 확인할 항목 1건은 변경 줄 댓글을 남기지 못했습니다(GitHub가 그 줄의 댓글을 받지 않음). 변경 줄 밖이거나 위치를 정할 수 없는 먼저 확인할 항목 1건, 한 번에 남기는 상한 2건을 넘은 3건은(는) 이 댓글과 보고서에서 확인합니다.

#### 분석 공백

- 환경: 탐색 작업이 계획되지 않음 (1)
- 문서: 탐색 작업이 계획되지 않음 (1)
- 구조·중복: 분석 작업이 계획되지 않음 (1)
- 비밀정보: 분석 작업이 계획되지 않음 (1)
- 보고서 전체: 확인된 테스트 결과 없음 (1)

<sub>변경 파일을 먼저 검토했습니다.</sub>

자세한 내용은 [CODEYE 보고서](https://codeye.example/#project=11111111-2222-4333-8444-555555555555&run=aaaaaaaa-0000-4000-8000-000000000001)에 있습니다.
