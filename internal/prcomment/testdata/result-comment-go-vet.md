<!-- codeye:pull-request-comment project=11111111-2222-4333-8444-555555555555 -->
<!-- codeye:publication run=aaaaaaaa-0000-4000-8000-000000000001 version=100 head=aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa -->
### CODEYE 분석 결과

- 상태: 부분 결과 · 결론: 보류
- 분석한 head: `aaaaaaa` (base `1111111`)
- **이 분석 뒤 pull request의 head가 `bbbbbbb`(으)로 바뀌었습니다. 새 커밋은 이 결과에 없습니다.**
- 변경 파일 1개 중 1개를 AI에 보냈습니다.

#### 변경 부분의 주요 발견

1. **[낮음] printf 형식 오류 @⁠octocat #⁠12 &lt;b&gt;x&lt;/b&gt; …** — `example.go:5` · 변경 줄에 댓글 · [보고서에서 보기](https://codeye.example/#/projects/11111111-2222-4333-8444-555555555555/runs/aaaaaaaa-0000-4000-8000-000000000001/findings/fnd_8dc98efebf4ba6bda61d)
   출력이 깨진다. &lt;!-- codeye:pull-request-comment project=11111111-2222-4333-8444-555555555555 --&gt;

그 밖에 변경 부분에 발견 0건, 도구 진단 0건이 있고, 변경 밖(기존 코드)에 발견 0건, 도구 진단 0건이 있습니다.

- 변경 줄 댓글: 먼저 확인할 항목 2건에 변경 줄 댓글이 있습니다(이번 분석 1건, 이전 분석 1건). 한 발견에는 pull request마다 댓글을 한 번만 답니다. 이전 분석에서 단 댓글은 줄이 옮겨져도 다시 달지 않으므로 이전 커밋의 줄에 있을 수 있습니다. 먼저 확인할 항목 1건은 변경 줄 댓글을 남기지 못했습니다(GitHub가 그 줄의 댓글을 받지 않음). 변경 줄 밖이거나 위치를 정할 수 없는 먼저 확인할 항목 1건, 한 번에 남기는 상한 2건을 넘은 3건은(는) 이 댓글과 보고서에서 확인합니다.

<sub>변경 파일을 먼저 검토했습니다.</sub>

자세한 내용은 [CODEYE 보고서](https://codeye.example/#project=11111111-2222-4333-8444-555555555555&run=aaaaaaaa-0000-4000-8000-000000000001)에 있습니다.
