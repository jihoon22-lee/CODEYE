# 환경 파악

이 프로젝트가 무엇으로 만들어졌고 무엇이 실행되는지 파일을 읽어 정한다. 뒤 단계는 여기서 정한 종류와 해당 여부를 따른다.

## 받는 것

프로젝트의 파일. 파일 목록이나 언어 통계 같은 도구 결과가 함께 오면 그것부터 읽는다.

## 순서

1. 맨 위 폴더와 그 아래 한 층의 파일 목록을 본다. 내려받은 패키지, 빌드 결과, 옮겨 온 남의 코드(`node_modules`, `vendor`, `third_party`, `dist`, `target`)는 뺀다.
2. 빌드 파일을 열어 언어와 버전을 적는다. 버전은 파일에 적힌 그대로 옮기고, 적힌 곳이 없으면 `unknown`으로 적고 `location`에 빌드 파일을 적는다.

   | 언어 | 버전이 적힌 곳 |
   |---|---|
   | Java | `pom.xml`의 `maven.compiler.release`, `build.gradle`의 `toolchain`·`sourceCompatibility` |
   | Go | `go.mod`의 `go`·`toolchain` |
   | C/C++ | `CMakeLists.txt`의 `CMAKE_CXX_STANDARD`, `Makefile`의 `-std=` |
   | Python | `pyproject.toml`의 `requires-python`, `.python-version` |
   | JS/TS | `package.json`의 `engines`, `.nvmrc`, TypeScript는 `devDependencies` |
   | Rust | `Cargo.toml`의 `rust-version`·`edition`, `rust-toolchain.toml` |

3. 따로 실행하거나 따로 배포하는 부분을 구성 요소로 나누고 `kind`를 정한다. 한 저장소에 여럿이면 모두 적는다.

   | `kind` | 고르는 기준 |
   |---|---|
   | `web_app` | 사람이 브라우저로 보는 화면이 있다. 화면과 서버를 한 번에 띄우면 하나로 적는다 |
   | `api_server` | 화면 없이 HTTP나 gRPC 요청을 받는다 |
   | `cli` | 터미널에서 명령으로 쓴다 |
   | `library` | 다른 코드가 가져다 쓴다 |
   | `desktop_app` | 자기 창을 띄운다 |
   | `worker` | 큐나 정해진 시간에 따라 혼자 돈다 |
   | `documents` | 프로젝트 전체에 실행할 코드가 없고 글만 있다 |
   | `other` | 위에 맞는 것이 없다. `role`에 무엇인지 쓴다 |

4. 구성 요소마다 시작점을 찾아 그 줄을 연다. `main` 함수, 서버를 여는 코드, `package.json`의 `bin`과 `scripts`, `pyproject.toml`의 `scripts`를 본다. 라이브러리는 밖에 내보이는 모듈이 시작점이다.
5. 실행이 필요한 네 단계가 해당하는지 정한다.

   | `stage` | `applies`가 `true`인 때 |
   |---|---|
   | `build` | 실행할 코드가 있다. 컴파일하지 않는 언어도 설치와 실행 준비가 있으므로 해당한다 |
   | `test` | 실행할 코드가 있다. 테스트가 아직 없어도 해당한다 |
   | `app` | 화면, API, 명령이 있거나 라이브러리를 불러 쓸 수 있다 |
   | `load` | 요청을 받는 자기 서버 코드가 있다. CLI, 라이브러리, 데스크톱 앱, 자기 서버 없이 파일만 내려 주는 웹 앱은 해당하지 않는다 |

   이 컴퓨터에서 실행하지 못할 것 같아도 `true`다. Windows 앱이나 DB가 없는 앱도 `true`로 적고, 못 한 이유는 그 단계가 적는다.

## 기록

```json
{"list": "languages", "entry": {"name": "Go", "version": "1.23", "location": "go.mod:3"}}
```

```json
{"list": "components", "entry": {"id": "order-api", "kind": "api_server", "path": "cmd/api", "role": "주문을 받아 DB에 저장하는 HTTP 서버"}}
```

```json
{"list": "entry_points", "entry": {"id": "order-api-main", "component_id": "order-api", "location": "cmd/api/main.go:18", "note": "설정을 읽고 8080 포트로 서버를 연다"}}
```

```json
{"list": "applicability", "entry": {"stage": "load", "applies": true, "reason": "HTTP 요청을 받는 서버가 있다", "locations": ["cmd/api/main.go:31"]}}
```

## 끝내기

구성 요소를 하나 이상 적고 네 단계의 해당 여부를 모두 적었으면 `done`이다. 읽지 못한 폴더가 있으면 `partial`로 끝내고 폴더 이름을 이유에 적는다.
