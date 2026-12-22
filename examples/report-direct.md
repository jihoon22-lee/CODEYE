# CODEYE 분석 보고서

| 항목 | 값 |
|---|---|
| 진행 상태 | 부분 결과 |
| 결론 | 확인할 항목 있음 |
| 보고서 작성 시각 | 2026\-11\-18T01\:02\:03Z |

> 일부 검사를 마치지 못했습니다\.

**정적 분석** 3 · **구조** 0 · **중복** 0 · **비밀정보** 0 · **AI 코드 검토** 1 · 분석 공백 8

참고 5 (테스트·예제 코드 3 · 다시 확인\: 문제 아님 1 · 다시 확인\: 판단 보류 1)

<details>
<summary>읽는 법</summary>

도구 진단은 분석기가 규칙에 걸린 위치를 알린 것입니다\. 실제 문제인지는 코드를 보고 판단합니다\.

AI 코드 검토는 AI가 코드를 읽고 낸 후보와 그 판단입니다\.

AI 판단\: ‘재현됨’\(실행해서 재현\) · ‘문제 의심’\(근거 코드를 들어 문제로 봄\) · ‘판단 보류’ · ‘문제 아님’\(반대 근거를 찾음\) · ‘미검토’\(판단하지 않음\)\.

테스트·예제 코드와 저장소가 끈 규칙의 결과는 ‘참고’로 접어 두었습니다\.

</details>

> **분석 범위의 한계** 분석 공백이 8건 있습니다\. [분석 범위와 상태 보기](#coverage)

<a id="overview"></a>

## 종합

<a id="actions"></a>

### 먼저 확인할 항목

기본 목록에서 심각도가 높은 결과 3건입니다\.

1. **The file handle leaks on error**

   <a id="action-review_sc_906af2840c91883b759a"></a>

   **문제 의심 · 인용한 원문이 이 보고서에 없음** · 심각도 높음

   - **발생 조건\(가정\)** When Read fails the handle stays open\.
   - **영향** When Read fails the handle stays open\.

   `bad/bad.go:3-5`

   _인용한 줄의 원문을 이 실행의 발췌 묶음에 저장하지 못해 위치만 보임 \(원문 없음\)_

   - **개선 방향** 적힌 위치의 코드에서 AI가 말한 조건이 생기는지 확인하세요\.
   - **확인 방법** 적힌 위치의 호출자와 테스트에서 이 조건을 확인하세요\.

   [근거와 반대 근거 보기 \(근거 1건 · 반대 근거 0건\)](#review_sc_906af2840c91883b759a)

2. **go vet copylocks\: return copies lock value\: example\.test/probe/bad\.T contains sync\.Mutex**

   <a id="action-fnd_b5df3f00a2c19083cac3"></a>

   **도구** · 심각도 높음

   `bad/bad.go:10-10`

   _인용한 줄의 원문을 이 실행의 발췌 묶음에 저장하지 못해 위치만 보임 \(원문 없음\)_


   [결과 자세히 보기](#fnd_b5df3f00a2c19083cac3)

3. **go vet printf\: fmt\.Printf format \%d has arg \"x\" of wrong type string**

   <a id="action-fnd_8460c938210a5292a675"></a>

   **도구** · 심각도 보통

   `bad/bad.go:12-12`

   _인용한 줄의 원문을 이 실행의 발췌 묶음에 저장하지 못해 위치만 보임 \(원문 없음\)_


   [결과 자세히 보기](#fnd_8460c938210a5292a675)

<a id="candidates"></a>

<details><summary>추가 확인이 필요한 후보 1건</summary>

판단 보류이거나 미검토인 AI 후보입니다\.

- **The retry limit is off by one** · 판단 보류 · 심각도 낮음 · `bad/bad.go:9-10`
  - **확인 방법** 적힌 위치의 호출자와 테스트에서 이 조건을 확인하세요\.
  - [근거 보기](#review_sc_bb2451f3b92e1aa1248f)

</details>

<a id="secondary-findings"></a>

<details><summary>테스트·예제 코드의 항목 1건</summary>

AI 판단은 항목마다 표시합니다\.

- **The test helper ignores the error** · 미검토 · 심각도 낮음 · `bad/bad_test.go:2-2`
  - **확인 방법** 적힌 위치의 호출자와 테스트에서 이 조건을 확인하세요\.
  - [근거 보기](#review_sc_1e9f49d799fa0eccac7e)

</details>

<a id="coverage"></a>

### 주요 분석 결과

| 영역 | 결과 | 상세 |
|---|---|---|
| 정적 분석 · 단계 기록 없음 | 기본 목록 3건 · 참고 2건 | [보기](#static_analysis) |
| 구조 · 단계 기록 없음 | 기본 목록 0건 | [보기](#metrics) |
| 중복 · 단계 기록 없음 | 기본 목록 0건 | [보기](#metrics) |
| AI 코드 검토 · 단계 기록 없음 | 기본 목록 1건 · 참고 3건 | [보기](#code_review) |
| 분석 공백 | 분석 공백 8건 | [보기](#gaps) |

<details><summary>문서 대조와 판단 근거</summary>

### The file handle leaks on error

문제 의심

> AI의 문서·코드 검토

When Read fails the handle stays open\.

**다음에 할 일** 적힌 위치의 코드에서 AI가 말한 조건이 생기는지 확인하세요\.

`bad/bad.go:3-5`

</details>

<details>
<summary>검토 범위와 집계</summary>

실행 부분 결과 · 결론 확인할 항목 있음

| 항목 | 수 |
|---|---|
| 도구가 보고한 항목 | 5 |
| 소스 위치를 확인하지 못한 항목 | 0 |
| 전체 발견 | 9 |
| 먼저 확인할 항목 | 1 |
| 판단 보류·미검토 후보 | 7 |
| 문제 아님 | 1 |

### 분석 종류별 상태

| 분석 | 상태 | 핵심 수 |
|---|---|---|
| 환경 | · 단계 기록 없음 | 분석 대상 모듈 0 · 선언 요구 0 · 충족 0 · 불일치 0 · 판단 불가 0 · AI 해석 메모 0 |
| 문서 | · 단계 기록 없음 | 발견 문서 0 · 읽은 문서 0 · 읽지 않은 문서 0 · 문서 없는 모듈 0 · 계약 0 · 충돌 0 · 질문 0 · 지침 메모 0 |
| 전체 분석기 작업 집계 \(구조·중복 및 비밀 탐지 포함\) | · 단계 기록 없음 | 분석 작업 1 · 성공 1 · 성공하지 않음 0 · 진단 5 · 발견 5 · 먼저 확인 0 · 남은 후보 5 |
| 구조·중복 | · 단계 기록 없음 | 측정 작업 0 · 기준 초과 측정 0 · 지표 종류 0 |
| 비밀정보 | · 단계 기록 없음 | 탐지 작업 0 · 탐지 0 · 파일 0 |
| AI 코드 검토 | · 단계 기록 없음 | 모델 호출 9 · 발견 4 · 먼저 확인 1 · 남은 후보 2 · 문제 아님 1 |
| [분석 공백](#gaps) | \- | 공백 8 |

### 추가 확인 기록

- 판단 보류·미검토 AI 후보가 5개 있습니다\.
  [보기](#static_analysis)
- 판단 보류·미검토 AI 후보가 2개 있습니다\.
  [보기](#code_review)
- go vet copylocks\: Copy passes lock by value\: example\.test/probe/bad\.T contains sync\.Mutex — 미검토 · 높음
  [보기](#fnd_fd0cef568f28821757c6)

</details>

<a id="repository_settings"></a>

## 저장소 설정

이 실행은 저장소 설정 파일을 읽지 않았습니다\.

<a id="environment"></a>

## 환경

상태\: · 단계 기록 없음 · 작업 0개

탐색 작업이 없어 결과가 없습니다\.

| 항목 | 수 |
|---|---|
| 분석 대상 모듈 | 0 |
| 선언 요구 | 0 |
| 충족 | 0 |
| 불일치 | 0 |
| 판단 불가 | 0 |
| AI 해석 메모 | 0 |

AI 해석 없음\: 이 역할의 작업이 계획되지 않음 \(미실행\)\.

<a id="documents"></a>

## 문서

상태\: · 단계 기록 없음 · 작업 0개

<details>
<summary>문서 탐색과 적용 범위</summary>

탐색 작업이 없어 결과가 없습니다\.

| 항목 | 수 |
|---|---|
| 발견 문서 | 0 |
| 읽은 문서 | 0 |
| 읽지 않은 문서 | 0 |
| 문서 없는 모듈 | 0 |
| 계약 | 0 |
| 충돌 | 0 |
| 질문 | 0 |
| 지침 메모 | 0 |

AI 해석 없음\: 이 역할의 작업이 계획되지 않음 \(미실행\)\.

</details>

<a id="static_analysis"></a>

## 정적 분석

기본 목록 3건 · 참고 2건

결과 확보 1/1개 작업

도구별 결과와 위치입니다\.

<details>
<summary>전체 분석기 작업 집계 \(구조·중복 및 비밀 탐지 포함\)</summary>

| 항목 | 수 |
|---|---|
| 분석 작업 | 1 |
| 성공 | 1 |
| 성공하지 않음 | 0 |
| 진단 | 5 |
| 발견 | 5 |
| 먼저 확인 | 0 |
| 남은 후보 | 5 |

</details>

| 도구 | 규칙 | 메시지 | 수 | 심각도 | 위치 | 상세 |
|---|---|---|---|---|---|---|
| `go.vet` | `copylocks` | Copy passes lock by value\: example\.test/probe/bad\.T contains sync\.Mutex | 2 | 높음 | `bad/bad.go:10-10` | [상세 보기](#static-detail-obs_67f58fb65302db399bb2) |
| `go.vet` | `printf` | fmt\.Printf format \%d has arg \"x\" of wrong type string | 1 | 보통 | `bad/bad.go:12-12` | [상세 보기](#static-detail-obs_8352168de05d1b2815a3) |

<a id="static-detail-obs_67f58fb65302db399bb2"></a>

<details>
<summary>copylocks · bad/bad\.go\:10\-10</summary>

`bad/bad.go:10-10`

이 위치에 저장된 코드 발췌가 없습니다\.

</details>

<a id="static-detail-obs_8352168de05d1b2815a3"></a>

<details>
<summary>printf · bad/bad\.go\:12\-12</summary>

`bad/bad.go:12-12`

이 위치에 저장된 코드 발췌가 없습니다\.

</details>

<details>
<summary>참고로 접은 진단</summary>

| 도구 | 규칙 | 메시지 | 수 | 심각도 | 위치 | 상세 |
|---|---|---|---|---|---|---|
| `go.vet` | `printf` | fmt\.Printf format \%s has arg 1 of wrong type int | 2 | 낮음 | `bad/bad_test.go:8-8` | [상세 보기](#static-detail-obs_bc956c2ff583a31b30fe) |

<a id="static-detail-obs_bc956c2ff583a31b30fe"></a>

<details>
<summary>printf · bad/bad\_test\.go\:8\-8</summary>

`bad/bad_test.go:8-8`

이 위치에 저장된 코드 발췌가 없습니다\.

</details>

</details>

### Go

### 정적 규칙

- **go vet go1\.27\.4** 진단 5건 · 대상 파일 7개 중 4개 처리 · 패키지의 타입 정보를 읽어 Go 규칙을 검사합니다\.

<details>
<summary>기록된 처리 파일 3개 보기</summary>

- `bad/bad.go`
- `bad/bad_test.go`
- `bad/x_test.go`

</details>

<details>
<summary>범위 단위와 한계 8개 보기</summary>

- Go\: build constraint로 제외된 파일이 있음 \(분석 공백\)
- Go\: cgo 파일은 분석하지 않음 \(분석 공백\)
- Go\: 노드 기본 GOOS/GOARCH와 기본 build tag만 분석함 \(분석 공백\)
- Go\: 오프라인 모듈 캐시가 없음 \(분석 공백\)
- Go\: go 명령이 보고하지 않은 파일이 있음 \(분석 공백\)
- 분석 완료, 진단 없음\: 1
- 분석 완료, 진단 있음\: 1
- 분석하지 않은 단위 \(분석 공백\)\: 2

</details>

### 타입·컴파일

- 이 실행에 계획된 검사 없음

### 형식

- 이 실행에 계획된 검사 없음

<details>
<summary>도구가 낸 원본 기록 5건 보기</summary>

| id | 작업 | 규칙 | 위치 | 위치 확인 | 메시지 |
|---|---|---|---|---|---|
| `obs_67f58fb65302db399bb2` | `go-vet` | `copylocks` | `bad/bad.go:10-10` | `verified_against_source_manifest` | Copy passes lock by value\: example\.test/probe/bad\.T contains sync\.Mutex |
| `obs_f0f3d4d047014cdcc1e4` | `go-vet` | `copylocks` | `bad/bad.go:10-10` | `verified_against_source_manifest` | return copies lock value\: example\.test/probe/bad\.T contains sync\.Mutex |
| `obs_8352168de05d1b2815a3` | `go-vet` | `printf` | `bad/bad.go:12-12` | `verified_against_source_manifest` | fmt\.Printf format \%d has arg \"x\" of wrong type string |
| `obs_bc956c2ff583a31b30fe` | `go-vet` | `printf` | `bad/bad_test.go:8-8` | `verified_against_source_manifest` | fmt\.Printf format \%s has arg 1 of wrong type int |
| `obs_086d9c44de2a2f2a5255` | `go-vet` | `printf` | `bad/x_test.go:8-8` | `verified_against_source_manifest` | fmt\.Printf format \%s has arg 2 of wrong type int |

</details>

### 전체 분석기 발견 기록 \(비밀 탐지 포함\)

<a id="fnd_b5df3f00a2c19083cac3"></a>

#### go vet copylocks\: return copies lock value\: example\.test/probe/bad\.T contains sync\.Mutex

- 동시성 · 심각도 높음 — 기본 심각도\: 규칙 계열 \'동시성\(경합, 잠금 복사, 공유 변수 포획\)\'에 정한 등급입니다\. 분석기 규칙 팩의 심각도 표로 정했습니다\.
- AI 판단 · 미검토 · 게시 시점 판정 · 열림
- 위치 · `bad/bad.go:10-10`
- 확인된 발생 조건 · go vet이 이 스냅샷 위치에 진단을 보고했습니다\.
- 영향 · 도구가 보고한 진단입니다\.
- 관찰 · go vet copylocks 진단\: return copies lock value\: example\.test/probe/bad\.T contains sync\.Mutex
- 근거 · 코드 · 진단 위치입니다\. 경로·blob 해시·줄 범위를 스냅샷과 대조했습니다\. `bad/bad.go:10-10 sha256 3672a7b8645c`
- 근거 · 도구 진단 · go vet 출력에서 읽은 진단입니다\. `0195f3a0-0000-7000-8000-00000000070e /example.test~1probe~1bad/copylocks/1`
- 개선 방향 · 도구 메시지와 해당 스냅샷 코드를 확인합니다\.
- 확인 방법 · 수정한 뒤 같은 argv로 go vet을 다시 실행해 진단이 사라지는지 확인합니다\.
- 한계와 공백 · 사람이나 AI가 검토하지 않았습니다\.
- 한계와 공백 · 실행으로 재현하지 않았습니다\.

<a id="fnd_fd0cef568f28821757c6"></a>

#### go vet copylocks\: Copy passes lock by value\: example\.test/probe/bad\.T contains sync\.Mutex

- 동시성 · 심각도 높음 — 기본 심각도\: 규칙 계열 \'동시성\(경합, 잠금 복사, 공유 변수 포획\)\'에 정한 등급입니다\. 분석기 규칙 팩의 심각도 표로 정했습니다\.
- AI 판단 · 미검토 · 게시 시점 판정 · 열림
- 위치 · `bad/bad.go:10-10`
- 확인된 발생 조건 · go vet이 이 스냅샷 위치에 진단을 보고했습니다\.
- 영향 · 도구가 보고한 진단입니다\.
- 관찰 · go vet copylocks 진단\: Copy passes lock by value\: example\.test/probe/bad\.T contains sync\.Mutex
- 근거 · 코드 · 진단 위치입니다\. 경로·blob 해시·줄 범위를 스냅샷과 대조했습니다\. `bad/bad.go:10-10 sha256 3672a7b8645c`
- 근거 · 도구 진단 · go vet 출력에서 읽은 진단입니다\. `0195f3a0-0000-7000-8000-00000000070e /example.test~1probe~1bad/copylocks/0`
- 개선 방향 · 도구 메시지와 해당 스냅샷 코드를 확인합니다\.
- 확인 방법 · 수정한 뒤 같은 argv로 go vet을 다시 실행해 진단이 사라지는지 확인합니다\.
- 한계와 공백 · 사람이나 AI가 검토하지 않았습니다\.
- 한계와 공백 · 실행으로 재현하지 않았습니다\.

<a id="fnd_8460c938210a5292a675"></a>

#### go vet printf\: fmt\.Printf format \%d has arg \"x\" of wrong type string

- 정확성 · 심각도 보통 — 기본 심각도\: 규칙 계열 \'API 오용\(잘못된 인자, 계약 위반\)\'에 정한 등급입니다\. 분석기 규칙 팩의 심각도 표로 정했습니다\.
- AI 판단 · 미검토 · 게시 시점 판정 · 열림
- 위치 · `bad/bad.go:12-12`
- 확인된 발생 조건 · go vet이 이 스냅샷 위치에 진단을 보고했습니다\.
- 영향 · 도구가 보고한 진단입니다\.
- 관찰 · go vet printf 진단\: fmt\.Printf format \%d has arg \"x\" of wrong type string
- 근거 · 코드 · 진단 위치입니다\. 경로·blob 해시·줄 범위를 스냅샷과 대조했습니다\. `bad/bad.go:12-12 sha256 3672a7b8645c`
- 근거 · 도구 진단 · go vet 출력에서 읽은 진단입니다\. `0195f3a0-0000-7000-8000-00000000070e /example.test~1probe~1bad/printf/0`
- 개선 방향 · 도구 메시지와 해당 스냅샷 코드를 확인합니다\.
- 확인 방법 · 수정한 뒤 같은 argv로 go vet을 다시 실행해 진단이 사라지는지 확인합니다\.
- 한계와 공백 · 사람이나 AI가 검토하지 않았습니다\.
- 한계와 공백 · 실행으로 재현하지 않았습니다\.

<a id="fnd_c39d18878ec1680dd258"></a>

#### go vet printf\: fmt\.Printf format \%s has arg 1 of wrong type int

- 정확성 · 심각도 낮음 — 기본 심각도\: 규칙 계열 \'API 오용\(잘못된 인자, 계약 위반\)\'에 정한 등급을, 이 위치가 시험·예제·벤치마크·생성물·외부 코드 경로여서 경로 규칙\(paths\.2\)에 따라 낮췄습니다\.
- AI 판단 · 미검토 · 게시 시점 판정 · 열림
- 위치 · `bad/bad_test.go:8-8`
- 확인된 발생 조건 · go vet이 이 스냅샷 위치에 진단을 보고했습니다\.
- 영향 · 도구가 보고한 진단입니다\.
- 관찰 · go vet printf 진단\: fmt\.Printf format \%s has arg 1 of wrong type int
- 근거 · 코드 · 진단 위치입니다\. 경로·blob 해시·줄 범위를 스냅샷과 대조했습니다\. `bad/bad_test.go:8-8 sha256 6a9cb4720a51`
- 근거 · 도구 진단 · go vet 출력에서 읽은 진단입니다\. `0195f3a0-0000-7000-8000-00000000070e /example.test~1probe~1bad/printf/1`
- 개선 방향 · 도구 메시지와 해당 스냅샷 코드를 확인합니다\.
- 확인 방법 · 수정한 뒤 같은 argv로 go vet을 다시 실행해 진단이 사라지는지 확인합니다\.
- 한계와 공백 · 사람이나 AI가 검토하지 않았습니다\.
- 한계와 공백 · 실행으로 재현하지 않았습니다\.

<a id="fnd_964e91b25519e6484c2c"></a>

#### go vet printf\: fmt\.Printf format \%s has arg 2 of wrong type int

- 정확성 · 심각도 낮음 — 기본 심각도\: 규칙 계열 \'API 오용\(잘못된 인자, 계약 위반\)\'에 정한 등급을, 이 위치가 시험·예제·벤치마크·생성물·외부 코드 경로여서 경로 규칙\(paths\.2\)에 따라 낮췄습니다\.
- AI 판단 · 미검토 · 게시 시점 판정 · 열림
- 위치 · `bad/x_test.go:8-8`
- 확인된 발생 조건 · go vet이 이 스냅샷 위치에 진단을 보고했습니다\.
- 영향 · 도구가 보고한 진단입니다\.
- 관찰 · go vet printf 진단\: fmt\.Printf format \%s has arg 2 of wrong type int
- 근거 · 코드 · 진단 위치입니다\. 경로·blob 해시·줄 범위를 스냅샷과 대조했습니다\. `bad/x_test.go:8-8 sha256 da4de28ec08e`
- 근거 · 도구 진단 · go vet 출력에서 읽은 진단입니다\. `0195f3a0-0000-7000-8000-00000000070e /example.test~1probe~1bad_test/printf/0`
- 개선 방향 · 도구 메시지와 해당 스냅샷 코드를 확인합니다\.
- 확인 방법 · 수정한 뒤 같은 argv로 go vet을 다시 실행해 진단이 사라지는지 확인합니다\.
- 한계와 공백 · 사람이나 AI가 검토하지 않았습니다\.
- 한계와 공백 · 실행으로 재현하지 않았습니다\.

<a id="metrics"></a>

## 구조·중복

구조\: 기본 목록 0건 · 중복\: 기본 목록 0건

상태\: · 단계 기록 없음 · 작업 0개

기준값을 넘은 측정값입니다\.

이 실행에 계획된 구조·중복 측정 없음

<a id="secrets"></a>

## 비밀정보

기본 목록 0건

상태\: · 단계 기록 없음 · 작업 0개

위치와 규칙만 적고 값은 저장하지 않습니다\.

탐지 작업이 실행되지 않아 AI 입력을 비밀값으로 거르지 않았습니다\.

### 탐지 작업

분석 작업이 계획되지 않음

### 탐지 위치

검사하지 않았습니다\.

<a id="code_review"></a>

## AI 코드 검토

조사 요청 0회 · 후보 검증 요청 0회

### 먼저 확인할 항목

<a id="review_sc_906af2840c91883b759a"></a>

#### The file handle leaks on error

- 자원 수명 · 심각도 높음 — AI가 매긴 심각도입니다\.
- AI 판단 · 문제 의심 · 인용한 원문이 이 보고서에 없음 · 게시 시점 판정 · 열림
- 다시 확인\: 문제 의심 · 확인 2번 중 2번 답함 · AI 코드 검토 d01, d02에서 찾음
- 위치 · `bad/bad.go:3-5`
- 발생 조건\(가정\) · When Read fails the handle stays open\.
- 영향 · When Read fails the handle stays open\.
- 검토 판단 · The file handle leaks on error
- 검토 판단 · the loop reads it
- 근거 · 코드 · AI가 적은 위치 `bad/bad.go:3-5 sha256 3672a7b8645c`
- 개선 방향 · 적힌 위치의 코드에서 AI가 말한 조건이 생기는지 확인하세요\.
- 확인 방법 · 적힌 위치의 호출자와 테스트에서 이 조건을 확인하세요\.

<details>
<summary>추가 확인이 필요한 후보</summary>

<a id="review_sc_bb2451f3b92e1aa1248f"></a>

#### The retry limit is off by one

- 정확성 · 심각도 낮음 — AI가 매긴 심각도입니다\.
- AI 판단 · 판단 보류 · 게시 시점 판정 · 열림
- 다시 확인\: 판단 보류 · 확인 2번 중 2번 답함 · AI 코드 검토 d01에서 찾음
- 위치 · `bad/bad.go:9-10`
- 발생 조건\(가정\) · It retries once more than configured\.
- 영향 · It retries once more than configured\.
- 검토 판단 · The retry limit is off by one
- 검토 판단 · the loop reads it
- 근거 · 코드 · AI가 적은 위치 `bad/bad.go:9-10 sha256 3672a7b8645c`
- 개선 방향 · 적힌 위치의 코드에서 AI가 말한 조건이 생기는지 확인하세요\.
- 확인 방법 · 적힌 위치의 호출자와 테스트에서 이 조건을 확인하세요\.

</details>

<details>
<summary>테스트·예제 코드의 항목</summary>

<a id="review_sc_1e9f49d799fa0eccac7e"></a>

#### The test helper ignores the error

- 테스트 공백 · 심각도 낮음 — AI가 매긴 심각도입니다\.
- AI 판단 · 미검토 · 게시 시점 판정 · 열림
- 다시 확인 못 함 · 확인 2번 중 1번 답함 · AI 코드 검토 d02에서 찾음
- 위치 · `bad/bad_test.go:2-2`
- 발생 조건\(가정\) · The helper drops the error\.
- 영향 · The helper drops the error\.
- 검토 판단 · The test helper ignores the error
- 검토 판단 · the loop reads it
- 근거 · 코드 · AI가 적은 위치 `bad/bad_test.go:2-2 sha256 6a9cb4720a51`
- 개선 방향 · 적힌 위치의 코드에서 AI가 말한 조건이 생기는지 확인하세요\.
- 확인 방법 · 적힌 위치의 호출자와 테스트에서 이 조건을 확인하세요\.

</details>

<details>
<summary>문제 아님</summary>

<a id="review_sc_586c0480989b28e7a0e9"></a>

#### The counter is written without a lock

- 동시성 · 심각도 보통 — AI가 매긴 심각도입니다\.
- AI 판단 · 문제 아님 · 게시 시점 판정 · 열림
- 다시 확인\: 문제 아님 · 확인 1번 중 1번 답함 · AI 코드 검토 d01에서 찾음
  - 다시 확인한 질문 · Where is the file closed?
  - 다시 확인한 질문 · Which caller reaches it?
- 위치 · `bad/bad.go:7-7`
- 발생 조건\(가정\) · Two callers can write it at once\.
- 영향 · Two callers can write it at once\.
- 검토 판단 · The counter is written without a lock
- 검토 판단 · the loop reads it
- 근거 · 코드 · AI가 적은 위치 `bad/bad.go:7-7 sha256 3672a7b8645c`
- 반대 근거\(확인한 방어 코드·배제한 가능성\) · 코드 · 다시 확인에서 문제가 아니라는 근거로 든 줄 `bad/bad.go:2-4 sha256 3672a7b8645c`
- 개선 방향 · 적힌 위치의 코드에서 AI가 말한 조건이 생기는지 확인하세요\.
- 확인 방법 · 적힌 위치의 호출자와 테스트에서 이 조건을 확인하세요\.

</details>

<details>
<summary>AI 코드 검토 범위와 실행 기록</summary>

기본 목록 1건 · 참고 3건

| 항목 | 수 |
|---|---|
| 모델 호출 | 9 |
| 발견 | 4 |
| 먼저 확인 | 1 |
| 남은 후보 | 2 |
| 문제 아님 | 1 |

### AI가 저장소를 직접 읽은 검토

AI가 저장소를 직접 읽음

AI 코드 검토 2번 중 2번 결과를 받음

찾은 문제 4건\: 문제 의심 1 · 문제 아님 1 · 판단 보류 1 · 다시 확인 못 함 1

다시 확인 7번 중 6번 답함

### AI 코드 검토

| 순번 | 종류 | 결과 | 시간 한도 | 도구 사용 | 찾은 문제 |
|---|---|---|---|---|---|
| d01 | 코드 | 끝남 | 40분 | 4번 \(읽기 1 · 검색 0\) | 3 |
| d02 | 코드 | 시간 한도에서 마무리 | 40분 | 3번 \(읽기 1 · 검색 0\) | 2 |

### AI가 읽은 범위

제품 코드 파일 1개 중 1개를 읽음 · 12줄

<details>
<summary>AI가 읽은 파일 1개</summary>

| 파일 | 읽은 줄 | 읽은 순번 |
|---|---|---|
| `bad/bad.go` | 1\-12 | d01, d02 |

</details>

</details>

<a id="gaps"></a>

## 분석 공백

분석 공백 8건

분석하지 못했거나 일부만 분석한 범위입니다\.

| 분석 | 공백 | 대상 | 세부 |
|---|---|---|---|
| 환경 | 탐색 작업이 계획되지 않음 | `env.discover` | \- |
| 환경 | AI 해석을 하지 않음 | `review.environment` | 이 역할의 작업이 계획되지 않음 \(미실행\) |
| 문서 | 탐색 작업이 계획되지 않음 | `docs.discover` | \- |
| 문서 | AI 해석을 하지 않음 | `review.documents` | 이 역할의 작업이 계획되지 않음 \(미실행\) |
| 구조·중복 | 분석 작업이 계획되지 않음 | `-` | \- |
| 비밀정보 | AI 입력을 비밀값으로 거르지 않음 | `-` | \- |
| 비밀정보 | 분석 작업이 계획되지 않음 | `-` | \- |
| 보고서 전체 | 확인된 테스트 결과 없음 | `-` | \- |

## 분석 입력과 실행 기록

아래는 위 절이 근거로 쓴 원 기록입니다\.

### AI 검토

상태: `partial` 필수 AI 검토 중 일부만 수락됨 \(일부만 검토\) `required_review_incomplete`

| task | 상태 | 결과 |
|---|---|---|

선택 검토 작업

| task | 상태 | 결과 |
|---|---|---|
| `review.recheck.r001` | `succeeded` | `accepted` |
| `review.recheck.r002` | `succeeded` | `accepted` |
| `review.recheck.r003` | `succeeded` | `accepted` |
| `review.recheck.r004` | `failed` | `not_succeeded` 다시 확인 실행이 답을 내지 못해 후보를 판단하지 못함 \(실패\) `recheck_run_failed` |
| `review.recheck.r005` | `skipped_policy` | `skipped` 다시 확인할 후보가 이 순번까지 없음 \(건너뜀\) `no_recheck_candidate` |
| `review.recheck.r006` | `skipped_policy` | `skipped` 다시 확인할 후보가 이 순번까지 없음 \(건너뜀\) `no_recheck_candidate` |
| `review.session.d01` | `succeeded` | `accepted` |
| `review.session.d02` | `succeeded` | `accepted` |

- 모델 호출 `session` · `fake/session` · OpenCode `2.4.5` · `accepted` · 지침 `review@2.16.0` `73a0915f2b7c6df470efae1c5df0f8b0b913396048c82ee38077e5d428928a70`
- 모델 호출 `session` · `fake/session` · OpenCode `2.4.5` · `accepted` · 지침 `review@2.16.0` `73a0915f2b7c6df470efae1c5df0f8b0b913396048c82ee38077e5d428928a70`
- 모델 호출 `recheck` · `fake/session` · OpenCode `2.4.5` · `accepted` · 지침 `review@2.16.0` `73a0915f2b7c6df470efae1c5df0f8b0b913396048c82ee38077e5d428928a70`
- 모델 호출 `recheck` · `fake/session` · OpenCode `2.4.5` · `accepted` · 지침 `review@2.16.0` `73a0915f2b7c6df470efae1c5df0f8b0b913396048c82ee38077e5d428928a70`
- 모델 호출 `recheck` · `fake/session` · OpenCode `2.4.5` · `accepted` · 지침 `review@2.16.0` `73a0915f2b7c6df470efae1c5df0f8b0b913396048c82ee38077e5d428928a70`
- 모델 호출 `recheck` · `fake/session` · OpenCode `2.4.5` · `accepted` · 지침 `review@2.16.0` `73a0915f2b7c6df470efae1c5df0f8b0b913396048c82ee38077e5d428928a70`
- 모델 호출 `recheck` · `fake/session` · OpenCode `2.4.5` · `accepted` · 지침 `review@2.16.0` `73a0915f2b7c6df470efae1c5df0f8b0b913396048c82ee38077e5d428928a70`
- 모델 호출 `recheck` · `fake/session` · OpenCode `2.4.5` · `accepted` · 지침 `review@2.16.0` `73a0915f2b7c6df470efae1c5df0f8b0b913396048c82ee38077e5d428928a70`
- 모델 호출 `recheck` · `fake/session` · OpenCode `2.4.5` · `accepted` · 지침 `review@2.16.0` `73a0915f2b7c6df470efae1c5df0f8b0b913396048c82ee38077e5d428928a70`

### 분석 범위

- scope: `full`
- inventory_files: 4
- tool_processed_files: 4
- llm_exposed_files: 1
- test_status: `not_run`
- 파일 수는 스냅샷에 든 모든 파일의 수임 \(참고\)
- 테스트 실행 작업이 계획되지 않음 \(미실행\)

| task | 도구 | 버전 | exit class | 범위 파일 | 처리 파일 | 제외 | 미목록 | 단위 상태 | 한계 |
|---|---|---|---|---|---|---|---|---|---|
| `go-vet` | `go.vet` | `go1.27.4` | `success_with_findings` | 7 | 4 | 3 | 2 | 분석 완료, 진단 없음\: 1 `analyzed_clean`; 분석 완료, 진단 있음\: 1 `analyzed_with_findings`; 분석하지 않은 단위 \(분석 공백\)\: 2 `not_analyzed` | Go\: build constraint로 제외된 파일이 있음 \(분석 공백\) `build_constraint_ignored_files`; Go\: cgo 파일은 분석하지 않음 \(분석 공백\) `cgo_disabled`; Go\: 노드 기본 GOOS/GOARCH와 기본 build tag만 분석함 \(분석 공백\) `default_build_context_only`; Go\: 오프라인 모듈 캐시가 없음 \(분석 공백\) `no_offline_module_cache`; Go\: go 명령이 보고하지 않은 파일이 있음 \(분석 공백\) `unlisted_go_files` |

### 작업 상태

| task | 필수 | 상태 | 사유 |
|---|---|---|---|
| `go-vet` | true | `succeeded` | 없음 |
| `review.recheck.r001` | false | `succeeded` | 없음 |
| `review.recheck.r002` | false | `succeeded` | 없음 |
| `review.recheck.r003` | false | `succeeded` | 없음 |
| `review.recheck.r004` | false | `failed` | 다시 확인 실행이 답을 내지 못해 후보를 판단하지 못함 \(실패\) `recheck_run_failed` |
| `review.recheck.r005` | false | `skipped_policy` | 다시 확인할 후보가 이 순번까지 없음 \(건너뜀\) `no_recheck_candidate` |
| `review.recheck.r006` | false | `skipped_policy` | 다시 확인할 후보가 이 순번까지 없음 \(건너뜀\) `no_recheck_candidate` |
| `review.session.d01` | false | `succeeded` | 없음 |
| `review.session.d02` | false | `succeeded` | 없음 |

### 실행 기록

| 실행 | 상태 | exit | 정리 | argv | cwd | stdout | stderr |
|---|---|---|---|---|---|---|---|
| `go-vet/go.list` | `exited` | `0` | `confirmed` | `go list -e -json=Dir,ImportPath,Name,GoFiles,CgoFiles,IgnoredGoFiles,TestGoFiles,XTestGoFiles,Incomplete,Error,DepsErrors ./...` | `.` | `0195f3a0-0000-7000-8000-00000000070c` | `0195f3a0-0000-7000-8000-00000000070d` |
| `go-vet/go.modedit` | `exited` | `0` | `confirmed` | `go mod edit -json` | `.` | `0195f3a0-0000-7000-8000-00000000070a` | `0195f3a0-0000-7000-8000-00000000070b` |
| `go-vet/go.version` | `exited` | `0` | `confirmed` | `go version` | `.` | `0195f3a0-0000-7000-8000-000000000708` | `0195f3a0-0000-7000-8000-000000000709` |
| `go-vet/go.vet` | `exited` | `0` | `confirmed` | `go vet -json ./...` | `.` | `0195f3a0-0000-7000-8000-00000000070e` | `0195f3a0-0000-7000-8000-00000000070f` |

### 산출물

| id | task | role | media | sha256 | bytes | decoder |
|---|---|---|---|---|---|---|
| `0195f3a0-0000-7000-8000-000000000706` | `-` | `source_manifest` | `application/vnd.codeye.snapshot-manifest+json` | `74b5b0f479db9bbb68fa856e105c0936c5d0fab1a5471cd9db107b471c851e9c` | 811 | `-` |
| `0195f3a0-0000-7000-8000-000000000719` | `-` | `result_manifest` | `application/vnd.codeye.result-manifest+json` | `b62d5f2c49f9349b51472a31d4d6b89d153ff8f907c07724cb7de3c0e9abcdcf` | 7228 | `-` |
| `0195f3a0-0000-7000-8000-000000000710` | `go-vet` | `observations` | `application/vnd.codeye.observations+json` | `75f9384ade457914d13a8277ed01a8e1296005951434fa8c7784fa3c9a734110` | 8146 | `application/vnd.codeye.observations+json;schema_version=0.1;kind=go_vet_observations` |
| `0195f3a0-0000-7000-8000-000000000708` | `go-vet` | `stdout` | `text/plain` | `a29205bd83967c2f70e6768fae009600038d6056499fa289de9d5f9b79beaef4` | 32 | `-` |
| `0195f3a0-0000-7000-8000-00000000070a` | `go-vet` | `stdout` | `text/plain` | `b8a368da5010751776991ffbe559eb90823e94f713dc8ec41155d7165aa2e405` | 66 | `-` |
| `0195f3a0-0000-7000-8000-00000000070c` | `go-vet` | `stdout` | `text/plain` | `091bad3641eee0ccfbcd736aee5207ac2eca849d5c9e39813d7a6e25def6fd77` | 345 | `-` |
| `0195f3a0-0000-7000-8000-00000000070e` | `go-vet` | `stdout` | `text/plain` | `07fbe1b05fd09b28f86a3f9c0b6317c12577c5639cef8e88ae021f5c6c99428e` | 1009 | `-` |
| `0195f3a0-0000-7000-8000-000000000709` | `go-vet` | `stderr` | `text/plain` | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` | 0 | `-` |
| `0195f3a0-0000-7000-8000-00000000070b` | `go-vet` | `stderr` | `text/plain` | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` | 0 | `-` |
| `0195f3a0-0000-7000-8000-00000000070d` | `go-vet` | `stderr` | `text/plain` | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` | 0 | `-` |
| `0195f3a0-0000-7000-8000-00000000070f` | `go-vet` | `stderr` | `text/plain` | `e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855` | 0 | `-` |
| `0195f3a0-0000-7000-8000-000000000901` | `review.session.d01` | `other` | `application/vnd.codeye.review+json` | `93d8026b2be1d2ae58c125e97589e88886f09059e4161650673e9c2c9570c9f6` | 2841 | `application/vnd.codeye.review+json;schema_version=0.10` |
| `0195f3a0-0000-7000-8000-000000000902` | `review.session.d01` | `other` | `application/vnd.codeye.review-session+json` | `7da85a9b0d3575074b41ead764eb7109ac484c877dd758b6af89d97a3fd0bbee` | 626 | `application/vnd.codeye.review-session+json;schema_version=0.1` |
| `0195f3a0-0000-7000-8000-000000000903` | `review.session.d02` | `other` | `application/vnd.codeye.review+json` | `2df44733cc95e7ea7108724dd8c382339651fd6982c03964d8d71b8a64e7012f` | 2411 | `application/vnd.codeye.review+json;schema_version=0.10` |
| `0195f3a0-0000-7000-8000-000000000904` | `review.session.d02` | `other` | `application/vnd.codeye.review-session+json` | `35f966c18f8258321cdfef080408afc19353b3c1b4aad4f327a51bf52a84148f` | 561 | `application/vnd.codeye.review-session+json;schema_version=0.1` |
| `0195f3a0-0000-7000-8000-000000000905` | `review.recheck.r001` | `other` | `application/vnd.codeye.review+json` | `6f889fb5fc92d17565ef4de559fc05f53edb9e8a0f968a1414db5eb82a882066` | 2932 | `application/vnd.codeye.review+json;schema_version=0.10` |
| `0195f3a0-0000-7000-8000-000000000906` | `review.recheck.r001` | `other` | `application/vnd.codeye.review-session+json` | `f6fd9da281b8a212b7f33f251d077296e7e787e72cb9e58a21b85a73724988dd` | 433 | `application/vnd.codeye.review-session+json;schema_version=0.1` |
| `0195f3a0-0000-7000-8000-000000000907` | `review.recheck.r002` | `other` | `application/vnd.codeye.review+json` | `d8788e441cd4b3ec58f78dc5ff3f8112c1e6766f5e9331026d20639d528ec253` | 2362 | `application/vnd.codeye.review+json;schema_version=0.10` |
| `0195f3a0-0000-7000-8000-000000000908` | `review.recheck.r002` | `other` | `application/vnd.codeye.review-session+json` | `f6fd9da281b8a212b7f33f251d077296e7e787e72cb9e58a21b85a73724988dd` | 433 | `application/vnd.codeye.review-session+json;schema_version=0.1` |
| `0195f3a0-0000-7000-8000-000000000909` | `review.recheck.r003` | `other` | `application/vnd.codeye.review+json` | `a92511082809da3e03c38f81ea710e7c5a2546110fefc0a596b9998a21312a3a` | 2946 | `application/vnd.codeye.review+json;schema_version=0.10` |
| `0195f3a0-0000-7000-8000-00000000090a` | `review.recheck.r003` | `other` | `application/vnd.codeye.review-session+json` | `f6fd9da281b8a212b7f33f251d077296e7e787e72cb9e58a21b85a73724988dd` | 433 | `application/vnd.codeye.review-session+json;schema_version=0.1` |
| `0195f3a0-0000-7000-8000-00000000090b` | `review.recheck.r004` | `other` | `application/vnd.codeye.review+json` | `167bdcd94bb6ce014c6011a46a3f60d98bb64d616861d677cd22e806fdaeb6ea` | 2750 | `application/vnd.codeye.review+json;schema_version=0.10` |
| `0195f3a0-0000-7000-8000-00000000090c` | `review.recheck.r004` | `other` | `application/vnd.codeye.review-session+json` | `f6fd9da281b8a212b7f33f251d077296e7e787e72cb9e58a21b85a73724988dd` | 433 | `application/vnd.codeye.review-session+json;schema_version=0.1` |

### 한계와 공백

- 필수 AI 검토 중 일부만 검증됨 \(일부만 검토\)
- 고정 스냅샷에서 표시할 발췌를 확보하지 못함 \(참고\)
- AI 발견의 인용 일부는 원문 없이 위치만 있음 \(원문 없음\)

<details>
<summary>발견별 기술 참조</summary>

| 발견 | 제목 | 근거 | 관련 도구 진단 |
|---|---|---|---|
| `review_sc_906af2840c91883b759a` | The file handle leaks on error | `ev_1a72315b185618ea4f7299ac` | `-` |
| `review_sc_586c0480989b28e7a0e9` | The counter is written without a lock | `ev_2bf17b4d58c14b27f15e1dab, ev_db5066f5bd15af580357eb94` | `-` |
| `review_sc_bb2451f3b92e1aa1248f` | The retry limit is off by one | `ev_8349dea619052be98a7bf44c` | `-` |
| `fnd_b5df3f00a2c19083cac3` | go vet copylocks\: return copies lock value\: example\.test/probe/bad\.T contains sync\.Mutex | `ev_b5df3f00a2c19083cac3_code, ev_f0f3d4d047014cdcc1e4_tool` | `obs_f0f3d4d047014cdcc1e4` |
| `fnd_fd0cef568f28821757c6` | go vet copylocks\: Copy passes lock by value\: example\.test/probe/bad\.T contains sync\.Mutex | `ev_fd0cef568f28821757c6_code, ev_67f58fb65302db399bb2_tool` | `obs_67f58fb65302db399bb2` |
| `fnd_8460c938210a5292a675` | go vet printf\: fmt\.Printf format \%d has arg \"x\" of wrong type string | `ev_8460c938210a5292a675_code, ev_8352168de05d1b2815a3_tool` | `obs_8352168de05d1b2815a3` |
| `review_sc_1e9f49d799fa0eccac7e` | The test helper ignores the error | `ev_94fe980d22f5f5a83df7fdba` | `-` |
| `fnd_c39d18878ec1680dd258` | go vet printf\: fmt\.Printf format \%s has arg 1 of wrong type int | `ev_c39d18878ec1680dd258_code, ev_bc956c2ff583a31b30fe_tool` | `obs_bc956c2ff583a31b30fe` |
| `fnd_964e91b25519e6484c2c` | go vet printf\: fmt\.Printf format \%s has arg 2 of wrong type int | `ev_964e91b25519e6484c2c_code, ev_086d9c44de2a2f2a5255_tool` | `obs_086d9c44de2a2f2a5255` |

</details>

### 기술 상세

| 항목 | 값 |
|---|---|
| report | `0195f3a0-0000-7000-8000-000000000704` rev `1` |
| digest | `057de69ebaae` |
| status | `partial` |
| quality\_verdict | `attention_required` |
| run | `0195f3a0-0000-7000-8000-000000000701` |
| attempt | `0195f3a0-0000-7000-8000-000000000702` #`1` epoch `1` |
| snapshot | `0195f3a0-0000-7000-8000-000000000703` manifest `74b5b0f479db` |
| profile | `deep-review` |
| created\_at | `2026-11-18T01:02:03Z` |
| export | 코드 포함 내보내기\(권한 있는 사용자 전용\) |

digest sha256: `057de69ebaaedd22497767f857c383024f5ab3172454005521688a8e4e7e89a9`
