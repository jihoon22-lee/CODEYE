# C/C++ 분석기

cppcheck, clang-tidy, GCC 검사와, 파일마다의 컴파일 명령을 적은 `compile_commands.json`(compile DB)을 쓰는 법이다. 모든 분석기가 함께 따르는 규칙과 도구 설정은 [정적 분석기](../ANALYZERS.md)에 있다.

**차례**: [compile DB 매핑](#compile-db-매핑) · [compile DB 생성](#compile-db-생성) · [compile DB가 없을 때](#compile-db가-없을-때) · [cppcheck](#cppcheck) · [clang-tidy](#clang-tidy) · [GCC 파일 디스크립터 검사](#gcc-파일-디스크립터-검사) · [C/C++ 규칙 문맥과 억제](#cc-규칙-문맥과-억제) · [번역 단위 범위와 생성 헤더](#번역-단위-범위와-생성-헤더) · [C/C++ 엔진 중복](#cc-엔진-중복) · [작업 사본 밖 파일 내용의 저장 차단](#작업-사본-밖-파일-내용의-저장-차단)

## C/C++ 팩

cppcheck가 기준 분석기이고 clang-tidy와 GCC가 추가 검사를 수행한다. Clang Static Analyzer(CSA)는 clang-tidy의 `clang-analyzer-*`로 실행한다. 세 작업 모두 `RepositoryCode=false`다. compile DB가 없는 CMake 프로젝트의 configure와, CMake 프로젝트가 없을 때 Makefile·autotools 프로젝트의 make 미리 실행은 분석기 작업이 아니라 그 앞의 [compile DB 생성](#compile-db-생성) 작업이다.

- **기준이 cppcheck인 이유.**
  - cppcheck는 compiler가 아니어서 모르는 헤더·매크로를 견디며 compile DB가 없어도 실행할 수 있는 유일한 C/C++ 도구다.
  - 단일 실행 파일과 자체 library 설정으로 동작해 대상 system header와 맞출 필요가 없다.
  - clang-tidy는 build flag가 필요한데 C/C++ 저장소는 대개 compile DB를 커밋하지 않는다.
  - `--clang-tidy`만 있는 노드는 분석 capability를 광고하지 않는다.
- **계획.** 범위에 C/C++ 파일이 하나라도 있으면 분석기마다 작업 하나(`cppcheck`, `clang-tidy`)를 계획한다. 헤더만 있으면 그 작업은 `unsupported`(`no_translation_units`)다. GCC는 범위에 `.c` 번역 단위가 있을 때 계획한다.
- **저장소 코드를 실행하지 않는 근거.**
  - cppcheck는 소스를 읽어 분석할 뿐 compile·link·실행하지 않고 CODEYE가 다시 쓴 compile DB를 데이터로 읽는다. library 설정은 설치본의 것이다. `--inline-suppr`·`--suppressions-list`·`--addon`·`--rule-file`·`--cppcheck-build-dir`은 쓰지 않는다.
  - clang-tidy는 frontend parse와 분석만 한다. plugin·`-load`·`-fplugin`·응답 파일·driver 설정은 허용 목록이 막는다. 저장소 `.clang-tidy`는 `--config`가 대체한다. `--load`와 캐시는 쓰지 않는다.
  - 두 도구는 자식 프로세스를 만들지 않고 파일을 쓰지 않는다.

### compile DB 매핑

스냅샷의 `compile_commands.json`은 원래 build 머신의 데이터다. 어댑터는 이를 작업 사본에 맞게 다시 써 task scratch(`<scratch>/work/compile_commands.json`)에 두고 도구는 그것만 읽는다. 항목의 compiler는 실행하지 않으며 driver 이름은 언어 모드만 정한다. GCC는 별도 DB 파일 없이 같은 매핑에서 허용된 인자만 가져온다.

- **원래 루트 추정.** 항목 파일 절대 경로의 접두어 중 스냅샷에 실제로 있는 파일에 가장 많이 맞는 것을 고른다. 동률이면 더 긴 접미어가 맞는 쪽이다. 추정한 루트는 다른 머신의 절대 경로이므로 기록하지 않는다. 추정하지 못하면 `compile_db_root_not_inferred`다.
- **경로 변환.** `directory`·`file`·`-I`·`-isystem`·`-iquote`·`-idirafter`·`-include`·`-imacros`를 그 루트 아래 스냅샷 경로로 바꾼다.
  - 상대 경로는 항목 `directory` 기준이다.
  - 원래 build 디렉터리(예: `_build/gen`)도 같은 규칙으로 작업 사본 경로가 된다.
  - include 디렉터리가 없으면 `include_dirs_not_in_snapshot`, 강제 include 파일이 없으면 `forced_include_files_not_in_snapshot`다.
  - 루트 밖 include 경로는 system 경로를 포함해 버린다(`include_paths_outside_snapshot`). 도구는 자기 system header를 쓴다.
  - Windows 경로의 `command`는 CommandLineToArgvW 규칙으로 나눈다.
- include 검색 디렉터리가 추정한 프로젝트 루트이면 `-I.`나 `-iquote .`도 작업 사본 루트의 절대 경로로 바꾼다. 루트를 가리키는 `.`은 디렉터리 인자에만 쓴다. 빈 include 인자와 제어 문자가 섞인 경로는 정규화 전에 버린다.
- **제한.** JSON이 아니거나 64 MiB, 100,000 항목, 항목당 4,096 인자를 넘으면 `compile_db_unreadable`로 실패한다. 둘 이상의 compile DB가 있으면 얕은 경로부터 읽고 `multiple_compile_dbs`를 남긴다.

| 항목 제외 사유 | 경우 |
|---|---|
| `entry_malformed` | `directory`·`file`·`command`/`arguments` 누락·타입 오류, 닫히지 않은 따옴표 |
| `directory_not_absolute` | `directory`가 절대 경로가 아님 |
| `file_outside_snapshot_root` | 파일이 추정 루트 밖 |
| `file_not_in_snapshot` | 루트 안이지만 스냅샷에 없음 |
| `data_directory` | 숨은·`testdata`·`vendor`·`node_modules` 아래 |
| `header_entry` | 헤더가 주 파일 |
| `not_cpp_source` | C/C++ 확장자가 아님 |
| `out_of_scope` | 작업 범위 밖 |
| `duplicate_entry` | 같은 파일의 두 번째 이후 항목(첫 항목만 씀) |
| `msvc_driver_unsupported`, `unsupported_driver` | `cl`·`clang-cl`, `nvcc`·형식이 맞지 않는 driver |
| `unsafe_argument` | 허용 목록을 지난 뒤에도 안전하지 않은 인자가 남은 항목 |

- 제외 수는 `target.properties.entries_excluded`와 제약 `compile_db_entries_excluded`·`duplicate_compile_db_entries`로 남는다.
- 범위 안 소스의 모든 항목이 제외되면 그 단위는 `compile_db_entry_excluded`, 항목이 없으면 `not_in_compile_db`이며 처리 파일이 아니다.
- compile DB에 없는 소스에 가까운 항목의 인자를 빌려 주지 않는다(clangd 식 보간). 그런 소스는 구성한 build가 컴파일하지 않는 파일(꺼진 build 옵션의 소스, 시험 framework에 딸린 예제)이다. 근거는 [A68](../decisions/analyzers.md#분석기)이다.

**flag 허용 목록.** 분석 의미를 바꾸는 인자만 남긴다.

- `-D`·`-U`: 이름 형식 검사, 값 1,024바이트 이하.
- `-std=`: 형식 검사.
- `-x`: `c`·`c++`·`c-header`·`c++-header`만.
- `--target=`: `^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`, 붙여서 출력.
- `-stdlib=`: `libc++`·`libstdc++`·`platform`만.
- `-O` 수준 하나.
- 언어 방언 `-f` 옵션(`-fno-exceptions`, `-fno-rtti`, `-fms-extensions`, `-funsigned-char` 등), `-m` target 옵션, `-ansi`·`-pthread`·`-nostdinc`·`-nostdinc++`, 매핑한 include 경로

그 밖은 버리고 범주별로 센다(`target.properties.flags_dropped`).

| 범주 | 예 | 제약 |
|---|---|---|
| `code_loading` | `-fplugin=`, `-fpass-plugin=`, `-Xclang -load`, `-Xanalyzer`, `-mllvm` | `code_loading_flags_dropped` |
| `response_file` | `@flags.rsp` | `response_files_dropped` |
| `driver_config`, `driver_mode`, `toolchain_path` | `--config=`, `--driver-mode=`, `-B`, `--sysroot`, `--gcc-toolchain`, `-resource-dir` | `compile_flags_dropped` |
| `modules`, `instrumentation`, `precompiled_header`, `backend_option`, `positional_argument`, `not_allowlisted` | `-fmodules`, `-fsanitize=`, `-include-pch`, `-Wa,` | `compile_flags_dropped` |
| 구조(세지만 보고하지 않음) | `-c`, `-o`, `-MD`, `-MF`, `-g`, `-W…`, 링커 인자 | — |

- 남기는 값은 고정 집합이나 엄격한 형식만 통과한다. `@`로 시작하는 원소는 어느 위치에도 남지 않는다(clang은 `@` 원소를 응답 파일로 펼친다). 그래도 안전하지 않은 인자가 남으면 그 항목은 `unsafe_argument`로 제외되고, 렌더링은 driver 다음 모든 원소가 옵션·절대 경로·언어 값인지 다시 검사한다.
- compiler wrapper `ccache`, `sccache`, `distcc`, `icecc`, `buildcache`, `colorgcc`는 argv[0]에서 벗긴다(`compiler_wrappers_stripped`).
- 출력 driver는 C++이면 `clang++`, 아니면 `clang`이다. driver 이름에 `++`가 있거나 `-x c++`이거나 확장자가 C++이면 C++이다.
- 저장소 driver 경로는 쓰지 않고 basename만 기록한다(`drivers`).
- 주 파일은 옵션 검사보다 먼저 알아본다. 그래서 `-x.c`, `--help.cpp` 같은 파일 이름도 파일로 분석한다. 주 파일, include 경로, `-p`, `--project=`, `--file-list=`와 목록의 각 줄은 모두 절대 경로다.

**저장소가 도구를 바꾸는 경로 차단.**

| 경로 | 막는 방법 |
|---|---|
| cppcheck가 cwd의 `std.cfg`·`posix.cfg` 등 library 설정을 읽음 | cwd는 task scratch의 빈 디렉터리 `cwd` |
| clang driver가 driver 경로 디렉터리의 `<triple>-<driver>.cfg`·`<driver>.cfg`를 읽음 | `--extra-arg-before=--no-default-config`, 출력 driver는 basename |
| 저장소 `.clang-tidy`(`Checks`, `WarningsAsErrors`, `HeaderFilterRegex`, `ExtraArgs`, `CheckOptions`) | inline `--config`로 모든 키 고정 |
| `CPATH`·`C_INCLUDE_PATH`·`CCC_OVERRIDE_OPTIONS` 등 환경변수 | `PATH`(도구 디렉터리)·`LANG=C.UTF-8`만 전달 |

### compile DB 생성

스냅샷에 `compile_commands.json`이 없고 CMake 프로젝트가 있으면, C/C++ 분석기 앞에 생성 작업 `compile-db`(단계 `build`, 판정 필수 아님) 하나를 계획한다(`cpp.WrapGeneration`). 순서는 탐색 → 의존성 받기 → `compile-db` → 분석기다. configure는 저장소의 `CMakeLists.txt`와 그 안의 `try_compile`·`try_run`·`execute_process`를 실행하므로 [저장소 코드 실행 허가](../ANALYZERS.md#저장소-코드-실행-허가)가 있어야 실행한다.

- **계획 조건.** 쓸 수 있는 C/C++ 분석기(cppcheck, clang-tidy, GCC 중 하나)가 있고, 정적 계획에 그 작업이 있고, 범위에 번역 단위가 있고, 스냅샷에 compile DB가 없어야 한다. 프로젝트는 상위 디렉터리에 `CMakeLists.txt`가 없는 가장 바깥 `CMakeLists.txt` 디렉터리 중 범위 안 번역 단위를 가진 것이다. 데이터 디렉터리(숨은·`testdata`·`vendor`·`node_modules`) 아래는 프로젝트가 아니다. 얕은 경로부터 최대 8개다. manifest와 범위만으로 정한다.
  - CMake 프로젝트가 하나도 없으면(POSIX 노드에서만) 같은 규칙으로 make 계열 프로젝트를 고른다. `configure.ac`·`configure.in`이 있는 디렉터리는 autotools 프로젝트, `Makefile`·`makefile`·`GNUmakefile`만 있는 디렉터리는 make 프로젝트이고, 같은 디렉터리에 둘 다 있으면 autotools다. 상위에 make 계열 프로젝트가 없는 가장 바깥 디렉터리만 고른다(하위 디렉터리의 Makefile은 상위의 재귀 make가 읽는다). CMake 프로젝트가 있는 스냅샷에서는 make 계열을 읽지 않는다.
- **허가가 없을 때.** 작업은 계획되어 빈틈이 보이고, 프로세스 없이 `unsupported`(`repository_code_not_allowed`, `repository_code_not_offered`, `repository_code_from_fork` 가운데 하나, 제약 `compile_db_generation_not_allowed`)로 끝난다.
- **도구.** cmake, 그리고 make(없으면 ninja)를 운영자의 `--toolchain-path`에서 찾는다. 다운로드하지 않는다.
  - cmake가 없으면 `unsupported`(`build_tool_not_configured`, 제약 `cmake_not_found`)다. make와 ninja가 모두 없으면 같은 사유에 `cmake_generator_not_found`다.
  - 자식 환경은 `PATH=<--toolchain-path의 절대 디렉터리>`와 `LANG=C.UTF-8`뿐이다. executor가 HOME·TMP를 task 전용으로 더한다. configure가 찾는 C/C++ 컴파일러도 이 PATH에서 찾는다.
  - 먼저 `cmake --version`을 빈 probe 디렉터리에서 실행한다. 시험한 계열은 4.2이며 밖이면 `tool_version_untested`를 남긴다.
  - make 계열 프로젝트는 cmake 없이 make를 찾는다. 없으면 `unsupported`(`build_tool_not_configured`, 제약 `make_not_found`)다. 먼저 `make --version`을 실행하며 시험한 계열은 GNU Make 4다.
  - autotools 프로젝트는 `sh`가 더 필요하다. 없으면 그 프로젝트는 제약 `configure_shell_not_found`다. 스냅샷에 `configure`가 없으면 `autoreconf`도 필요하다. 없으면 `autoreconf_not_found`다.
  - configure가 부르는 프로그램(컴파일러, sed, awk 등)도 같은 PATH에서 찾는다.
- **실행.** 프로젝트마다 `cmake -S <작업 사본>/<프로젝트> -B <작업 사본>/.codeye/compile-db/<n> -G "Unix Makefiles"|Ninja -DCMAKE_MAKE_PROGRAM=<절대 경로> -DCMAKE_EXPORT_COMPILE_COMMANDS=ON -DFETCHCONTENT_FULLY_DISCONNECTED=ON -DCMAKE_FIND_USE_PACKAGE_REGISTRY=OFF -DCMAKE_FIND_USE_SYSTEM_PACKAGE_REGISTRY=OFF -Wno-dev --no-warn-unused-cli`를 cwd=build 디렉터리, 제한시간 5분, 출력 1 MiB로 실행한다.
  - configure만 하며 target을 build하지 않는다.
  - 원본 사용자 경로와 스냅샷에서는 실행하지 않는다(스냅샷은 보호 경로).
  - 실행 전에 각 `CMakeLists.txt`를 manifest 해시와 대조한다(`snapshot_integrity_failed`).
- **make 계열의 실행.** 프로젝트마다 다음을 차례로 실행한다. 각각 제한시간 5분이며 아무것도 build하지 않는다.
  - autotools이고 스냅샷에 `configure`가 없으면 작업 사본의 프로젝트 디렉터리에서 `autoreconf -f -i`를 실행한다(execution `autoreconf.run`).
  - autotools이면 build 디렉터리(`.codeye/compile-db/<n>`)를 cwd로 `sh <프로젝트>/configure`를 실행한다(`configure.run`). 소스 트리 밖 configure여서 `config.h` 같은 생성 헤더가 build 디렉터리에 남는다.
  - `make -n -w -k`를 실행한다(`make.dry-run`. autotools는 build 디렉터리, make 프로젝트는 프로젝트 디렉터리가 cwd다. 출력 16 MiB까지 읽는다). `-n`은 명령을 실행하지 않고 인쇄만 하며, `-w`의 디렉터리 진입·이탈 줄로 재귀 make의 cwd를 따라간다. `-B`는 주지 않는다(automake의 재생성 규칙까지 다시 돌게 한다). 이미 build된 산출물은 스냅샷에 없으므로 미리 실행은 모든 컴파일 명령을 인쇄한다.
  - 인쇄된 줄에서 컴파일러 명령(`cc`·`gcc`·`g++`·`c++`·`clang`·`clang++`와 cross 접두사·버전 접미사, `ccache` 같은 감싸개와 `libtool --mode=compile` 뒤 포함)을 읽어 소스 파일마다 `[driver, flag..., -c, 소스]` 항목으로 `compile_commands.json`을 build 디렉터리에 쓴다. `-o`와 의존성 파일 flag(`-MD`·`-MF` 등)는 뺀다. 링크만 하는 명령과 다른 프로그램은 항목이 아니다.
  - shell이 계산해야 인수가 정해지는 명령(변수, 명령 치환, glob)은 추측하지 않고 세어서 뺀다(제약 `compile_db_commands_not_static`). automake가 소스 위치를 고르는 `` `test -f 'x.c' || echo 'srcdir/'`x.c `` 꼴 하나만 작업 사본의 파일 유무로 직접 정한다.
  - make가 만들 수 없는 target 때문에 0이 아닌 값으로 끝나도 인쇄된 명령은 쓴다(제약 `compile_db_dry_run_errors`).
  - 쓴 DB는 CMake가 쓴 DB와 같이 [매핑](#compile-db-매핑)과 flag 허용 목록을 지난다.
- **build 디렉터리 위치.** 작업 사본의 `.codeye/compile-db/<n>`이다. 스냅샷은 어떤 깊이의 `.codeye`도 담지 않고, task 사이 작업 사본 복원은 숨은 디렉터리를 남기며, 분석기는 이를 소스로 보지 않는다. configure가 쓴 헤더(`configure_file`)가 작업 사본 안에 있어 분석기가 include 경로로 읽을 수 있다. 다음 attempt는 새 작업 사본에서 다시 만든다.
- **결과.**
  - 모든 프로젝트가 읽을 수 있는 `compile_commands.json`을 쓰면 `succeeded`(제약 `compile_db_generated`, `compile_db_generator_cmake`)다.
  - make 계열은 제약이 `compile_db_generated`, `compile_db_generator_make`다. autotools 프로젝트가 있으면 `compile_db_generator_autotools`도 남는다.
  - 미리 실행이 오류 없이 끝났는데 읽을 수 있는 컴파일러 명령이 하나도 없으면 실패가 아니라 `unsupported`(`compile_commands_not_in_dry_run`)다. 기본 target이 C/C++ 소스를 컴파일하지 않는 Makefile이 이 경우다.
  - autoreconf·configure·make가 실패했거나 0이 아닌 값으로 끝나고 명령도 없으면 `failed`(`compile_db_generation_failed`)다.
  - 일부만 성공하면 `failed`(`compile_db_generation_failed`, 제약 `compile_db_generation_partial`)이고 분석기는 성공한 것을 쓴다.
  - 모두 실패하면 `failed`이며, configure가 모두 0으로 끝났는데 DB가 없으면 `compile_db_not_written`, 아니면 `compile_db_generation_failed`다.
  - 취소·timeout·정리 불확실은 각각의 사유로 끝난다.
  - 프로세스를 실행했으면 `repository_code_executed`를 남긴다.
  - 이 작업은 관찰 envelope를 쓰지 않는다.
  - 작업의 제약(`cmake_not_found`, `compile_db_generation_partial`, `repository_code_executed` 등)은 result manifest에 남고 보고서 builder가 보고서 한계로 옮기며, 성공하지 않은 작업은 분석 공백 `compile_db_not_generated`가 된다([한계 코드](../REPORT.md#한계-코드)).
  - 정적 분석 절의 도구 행은 아니다.
- **분석기에 넘기는 방법.** 작업은 attempt scratch에 기록(`<scratch>/compile-db/record.json`: snapshot digest, attempt, 프로젝트별 build 디렉터리·DB SHA-256·항목 수, CMake 입력 파일)을 남긴다.
  - 업로드하지 않는다.
  - 분석기는 기록의 snapshot·attempt가 맞을 때만 DB를 읽고, 파일 해시가 기록과 다르면 `snapshot_integrity_failed`로 실패한다(조용히 축소 모드로 바꾸지 않는다).
  - 읽은 DB는 스냅샷 DB와 같은 [매핑](#compile-db-매핑)과 flag 허용 목록을 지난다.
  - 항목 compiler는 실행하지 않는다.
  - 생성 build 디렉터리 아래 include 경로는 스냅샷에 없어도 없는 경로로 세지 않고 제약 `generated_include_dirs_used`를 남긴다.
- **envelope 기록.** CMake로 만든 DB는 아래 값을 남긴다.
  - `target.properties.compile_db_source=generated`, `compile_db_generator=cmake`, `compile_db_generator_version`
  - `rule_pack.selection`의 `compile-db=cmake-<버전>`
  - 제약 `compile_db_generated`·`compile_db_generator_cmake`. 일부 실패면 `compile_db_generation_partial`이다.
  - `rule_pack.config_files`는 스냅샷의 `CMakeLists.txt`·`*.cmake`와 SHA-256이다. 256개를 넘으면 목록 없이 `cmake_inputs_not_enumerated`다.

  make 계열은 다음만 다르다.
  - `cmake` 자리에 `make`와 make 버전이 온다.
  - 제약은 `compile_db_generator_make`와, 기록에 있으면 `compile_db_generator_autotools`·`compile_db_commands_not_static`·`compile_db_dry_run_errors`다.
  - `rule_pack.config_files`는 스냅샷의 Makefile·`*.mk`·`Makefile.am`·`Makefile.in`·`configure`·`configure.ac`·`*.m4`다. 256개를 넘으면 `build_inputs_not_enumerated`다.
- **한계.** 네트워크를 막지 않는다.
  - `FETCHCONTENT_FULLY_DISCONNECTED`는 FetchContent만 끊으며, configure 중의 `file(DOWNLOAD)`, `execute_process`로 부르는 git·curl, ExternalProject 설정은 노드 계정의 네트워크와 toolchain 경로의 프로그램으로 실행될 수 있다.
  - 이것이 허가가 필요한 이유다.
  - configure가 소스 트리에 쓴 파일은 작업 뒤 작업 사본 복원이 지우므로(`workspace_restored_after_task`·`workspace_leftovers_removed`) 분석기가 읽지 않는다.
  - build 디렉터리 밖에 생성 헤더를 쓰는 프로젝트는 그 헤더가 없는 단위가 `missing_include_files`일 수 있다.
  - 외부 패키지(`find_package`)가 노드에 없으면 configure가 실패할 수 있다.
    - 이때는 실패로 남고 분석기는 축소 모드다.
  - configure 결과는 노드의 컴파일러·system header에 따라 달라진다.
  - make 미리 실행도 저장소 코드를 실행한다. Makefile의 `$(shell ...)`, `+`로 시작하는 recipe, 재귀 make, autotools의 `autoreconf`·`configure`가 그렇다. CMake configure와 같은 허가가 필요한 이유다.
  - 미리 실행은 기본 target의 명령만 인쇄한다. 기본 target이 컴파일하지 않는 소스(시험, 선택 기능)는 DB에 없어 `sources_not_in_compile_db`로 남는다. build 중에 생성되는 소스·헤더는 만들지 않으므로 그것을 include하는 단위는 `missing_include_files`일 수 있다.
  - configure가 노드에 없는 라이브러리를 요구하면 실패한다. 이때는 실패로 남고 분석기는 축소 모드다.
  - Windows 노드에서는 make 계열을 읽지 않는다. Meson과 `bear`로 감싼 build는 생성하지 않는다. CMake·Makefile·autotools 프로젝트가 모두 없으면 분석기 제약 `compile_db_build_description_unsupported`가 남는다.

### compile DB가 없을 때

스냅샷 DB도 생성한 DB도 없을 때다. 분석기 제약이 이유를 말한다.

| 제약 | 경우 |
|---|---|
| `compile_db_build_description_unsupported` | CMake 프로젝트도 Makefile·autotools 프로젝트도 없다(Windows 노드에서는 CMake 프로젝트가 없다) |
| `compile_db_generation_not_allowed` | 저장소 코드 실행 허가가 없다 |
| `compile_db_generation_unavailable` | 생성 작업이 계획되지 않았거나(쓸 수 있는 C/C++ 분석기 없음) cmake·make·ninja가 toolchain 경로에 없거나 취소·timeout으로 끝났거나 make 미리 실행에 읽을 수 있는 컴파일러 명령이 없었다 |
| `compile_db_generation_failed` | configure(CMake, autotools)나 make 미리 실행이 실패했거나 DB를 쓰지 않았다 |

- clang-tidy와 GCC는 프로세스를 시작하지 않고 `unsupported`(`compile_db_missing`)로 끝난다.
- cppcheck는 **축소 모드**다. 범위 안 번역 단위를 `--file-list`로 주고 include 경로·매크로를 주지 않는다. 제약 `compile_db_missing`·`reduced_mode_no_build_flags`, `target.properties.mode=reduced`, 단위 상태 `analyzed_*_without_build_flags`로 남긴다. 이 결과는 정밀 분석 완료가 아니다. include 디렉터리가 여러 개인 프로젝트는 사용자 헤더를 찾지 못해 `missing_include_files`로 실패한다. include 경로는 추측하지 않는다.

### cppcheck

1. `cppcheck --version` → `Cppcheck 2.22.0`. XML의 `<cppcheck version>`이 이와 다르면 형태 오류다.
2. `cppcheck --xml-version=2 --enable=warning,performance,portability,information,missingInclude,style --check-level=normal --platform=native --error-exitcode=2 --include=<scratch>/work/codeye-platform-macros.h --project=<scratch>/work/compile_commands.json`. `--include`는 노드 플랫폼의 [플랫폼 매크로](#cppcheck의-플랫폼-매크로)이고 표에 없는 플랫폼에서는 주지 않는다. 축소 모드는 `--include` 없이 `--file-list=<scratch>/work/files.txt`다.

결과는 stderr의 XML(results version 2)과 stdout의 `Checking …` 진행 줄이다. 한 실행이 모든 단위를 본다.

- **XML 받기.** `--xml-version=2`로 받는다.
  - 2.22.0은 이 플래그와 `--output-format=xmlv2`에 같은 바이트를 낸다.
  - `--output-format`이 없는 판(배포판 패키지의 2.13.0 등)은 그 플래그를 `unrecognized command line option`으로 거부하고 exit 1로 끝난다. 그러면 어떤 파일도 읽기 전에 Required 작업이 `failed`(`cppcheck_failed`)가 된다. 그래서 `--xml-version=2`를 쓴다.
  - 2.22 밖의 판은 실행하고 `tool_version_untested`를 남긴다.
- **XML 읽기.** streaming decoder로 읽는다. 끝(`</results>`)이 없거나 알 수 없는 요소·속성이 있으면 형태 오류다.
- **종료 코드.** `--error-exitcode=2`는 레코드가 하나라도 있으면 exit 2다. 실행마다 나오는 `checkersReport` 요약만 있으면 exit 0이다. 그래서 종료 코드 대조에서 이 레코드는 세지 않는다.
- **범위 레코드.** information·missingInclude는 관찰이 아니라 도구 오류·제약이다.

| 관측 | 결과 |
|---|---|
| exit 0, `checkersReport`만 | succeeded / `success_without_findings` |
| exit 2, 검사 레코드 | succeeded / `success_with_findings` |
| exit 2, `missingInclude`(사용자 헤더) | failed / `missing_include_files`(configuration_error), 그 단위 `partial_missing_include`, 다른 관찰 보존 |
| `missingInclude`가 헤더 안(`file0` 없음) | 모든 단위 `possibly_partial_missing_include`, failed / `missing_include_files` |
| exit 2, `missingIncludeSystem`만 | 성공 가능, 제약 `system_includes_not_parsed` |
| exit 2, `syntaxError`·`internalError` 등이 단위를 가리킴 | 그 단위 `failed_parse`, 처리 파일에서 빠짐, 제약 `unparsable_files_not_analyzed`, 속성 `unparsable_files`. 다른 단위가 분석됐으면 성공하고 그 오류는 tool error로 남지 않는다 |
| 위 오류인데 분석된 단위가 없거나 오류가 단위를 가리키지 않음 | failed / `translation_unit_errors`. 분석된 단위가 없는 까닭이 나머지 단위의 include 누락이나 미처리이면 그 사유(`missing_include_files`·`translation_units_not_processed`)로 실패한다 |
| `toomanyconfigs`·`normalCheckLevelMaxBranches` 등 | 제약 `preprocessor_configurations_limited`·`check_level_branches_limited` |
| 단위가 `Checking` 줄에 없음 | failed / `translation_units_not_processed` |
| exit 1 + `cppcheck: error:`, signal | failed / `cppcheck_failed` |
| exit 0인데 레코드, exit 2인데 레코드 없음 | failed / `exit_status_mismatch` |
| XML 잘림·손상 | failed / `output_truncated`·`output_unparsed` |

cppcheck는 `--project`가 준 전처리 설정만 확인한다(`preprocessor_configs_checked`). 다른 `#ifdef` 조합은 확인하지 않는다.

#### cppcheck의 플랫폼 매크로

- 컴파일러는 대상을 가리키는 매크로(`__linux__`, `__x86_64__`, `__LP64__`, `__BYTE_ORDER__` 등)를 스스로 정의한다. cppcheck는 컴파일러가 아니어서 하나도 정의하지 않는다.
- compile DB 모드에서는 단위마다 그 항목의 매크로만으로 한 가지 설정을 확인한다. 그래서 이런 매크로로 플랫폼 코드를 고르는 헤더는 자신의 `#error`(알 수 없는 플랫폼)에 닿고, cppcheck는 그 단위를 거기서 그만 읽는다(`preprocessorErrorDirective`).
- 그래서 compile DB 모드에서는 노드 자신의 플랫폼 매크로를 고정 표에서 골라 작업 scratch의 헤더로 쓰고 `--include`로 준다([A154](../decisions/analyzers.md#분석기)). 노드 플랫폼은 `--platform=native`와 `target.platform`이 이미 가리키는 것이다.

| 노드 | 매크로 |
|---|---|
| linux | `__linux__`, `__linux`, `__gnu_linux__`, `__unix__`, `__unix`, `__ELF__` |
| darwin | `__APPLE__`, `__MACH__` |
| amd64 (linux, darwin) | `__x86_64__`, `__x86_64`, `__amd64__`, `__amd64` |
| arm64 (linux, darwin) | `__aarch64__`, darwin은 `__arm64__`, `__arm64`도 |
| linux, darwin 공통(LP64, little endian) | `__LP64__`, `_LP64`, `__CHAR_BIT__ 8`, `__SIZEOF_SHORT__ 2`, `__SIZEOF_INT__ 4`, `__SIZEOF_LONG__ 8`, `__SIZEOF_LONG_LONG__ 8`, `__SIZEOF_POINTER__ 8`, `__SIZEOF_SIZE_T__ 8`, `__ORDER_LITTLE_ENDIAN__ 1234`, `__ORDER_BIG_ENDIAN__ 4321`, `__ORDER_PDP_ENDIAN__ 3412`, `__BYTE_ORDER__ 1234` |
| windows (amd64, arm64) | `_WIN32`, `_WIN64`뿐. 프로세서와 데이터 모델 매크로는 MSVC와 MinGW가 달라 주지 않는다 |

- 값이 없는 매크로는 1이다. 매크로마다 `#ifndef`로 감싸므로 compile DB 항목이 `-D`로 준 정의가 이긴다.
- 표에 없는 플랫폼(그 밖의 OS, amd64·arm64 밖의 프로세서)에서는 헤더를 만들지 않고 `target.properties.platform_macros=none`이다. 매크로 없이 실행한다.
- 컴파일러의 정체(`__GNUC__`, `__clang__`, `_MSC_VER`)는 주지 않는다. cppcheck가 읽지 못하는 컴파일러 확장을 고르게 된다.
- 항목의 컴파일러는 실행하지 않는다(그 이름도 렌더링하지 않는다). 교차 컴파일용 DB도 노드 플랫폼으로 분석하며 이는 `--platform=native`와 같은 가정이다.
- 축소 모드에는 주지 않는다. compile DB가 없으면 cppcheck가 단위의 설정 조합을 스스로 찾고 `#error`로 끝나는 조합은 건너뛴다. 거기에 매크로를 고정하면 찾는 조합이 준다([A154](../decisions/analyzers.md#분석기)).
- envelope에는 `target.properties.platform_macros=<os>/<arch>`와 `rule_pack.selection`의 `platform-macros=<os>/<arch>-v<표 버전>`이 남는다. 표가 바뀌면 표 버전을 올린다. 규칙 팩 버전은 그대로다(규칙 선택은 같다). selection이 달라지므로 매크로 헤더가 없던 compile DB 모드 run과는 `rule_context_changed`다.

- 끝까지 읽히는 단위의 구문 오류는 그 단위만 `failed_parse`다.
- 실제 저장소에서 잰 레코드 수의 변화는 [A154](../decisions/analyzers.md#분석기)에 있다.

### clang-tidy

1. `clang-tidy --version` → `LLVM version 23.1.5`.
   - 배포판 빌드는 머리 줄 `LLVM (http://llvm.org/):` 없이 첫 줄에 이름을 붙여 낸다. 예: Ubuntu 24.04 패키지의 `Ubuntu LLVM version 18.1.3`.
   - 두 형식만 읽는다. 머리 줄 없는 맨 `LLVM version` 줄, 머리 줄 아래의 이름 붙은 줄, 버전 줄이 둘 이상인 출력, 개발 빌드(`23.1.5git`)는 알아보지 못한다.
   - 23.1 밖의 판은 실행하고 `tool_version_untested`를 남긴다.
2. 단위를 16개씩 묶어 실행한다(`clang-tidy.check.N`): `clang-tidy -p <scratch>/work --config=<inline YAML> --extra-arg-before=--no-default-config --use-color=false <단위 절대 경로>…`.
   - `--`는 쓰지 않는다. 쓰면 fixed compile DB 모드가 되어 `-p`를 무시한다.
   - inline 설정의 `ExcludeHeaderFilterRegex`는 LLVM 19부터 있는 키다. 그보다 앞선 판에는 빼고 준다.
   - 앞선 판은 모르는 키가 하나라도 있으면 설정 전체를 거부하고(`unknown key`, `invalid configuration specified`, exit 1) 어느 단위도 분석하지 않는다. 18.1.3이 그렇고 19.1.1은 받는다.
   - 그 판은 저장소 `.clang-tidy`에서도 이 키를 읽지 못한다. 그래서 읽는 키는 모두 고정된 그대로이고, 기록하는 규칙 선택에도 실제로 준 키만 남는다.

결과는 stdout의 진단 흐름(`file:line:col: level: message [check]`와 note)과 stderr의 진행·요약 줄이다.

- `--export-fixes`는 기록된 stream에 묶을 수 없어 쓰지 않는다.
- 컴파일 경고(`clang-diagnostic-*`)는 선택하지 않는다. 그래도 나온 것은 finding이 아니다(`compiler_warnings_ignored`).
- stderr `W warnings and E errors generated.`의 E는 한 실행 안에서 누적된다. `Error while processing F.`는 누적 수가 0을 넘은 뒤 모든 단위에 찍힌다.
- 그래서 단위 실패는 그 단위에서 누적 수가 늘었는지로 정한다. 단위가 하나인 실행은 오류 줄로 정한다.

| 관측 | 결과 |
|---|---|
| exit 0, 경고만 | succeeded / `success_with_findings` |
| exit 0, 진단 없음 | succeeded / `success_without_findings` |
| exit 1, 한 단위의 사용자 헤더 `file not found` | failed / `missing_include_files`(`failed_missing_include`), 다른 단위 관찰 보존 |
| exit 1, 구문·의미 오류 | failed / `translation_unit_errors`(`failed_compile`) |
| `Running without flags.`, compile DB 읽기 오류, `Error:`, crash·signal | failed / `clang_tidy_failed` |
| `Skipping F. Compile command not found.`, 단위 블록 없음 | failed / `translation_units_not_processed` |
| exit 0인데 오류 진단, exit 1인데 누적 오류 0 | failed / `exit_status_mismatch` |
| stdout 알 수 없는 줄·잘림 | failed / `output_unparsed`·`output_truncated` |
| compile DB 없음 | unsupported / `compile_db_missing`(프로세스 없음) |
| 범위 안 단위 0 | unsupported / `no_translation_units` |

cppcheck CTU와 clang-tidy CSA는 한 실행 안의 단위만 본다. clang-tidy는 16단위씩 나누므로 단위 사이 분석은 하지 않는다.

### GCC 파일 디스크립터 검사

GCC 13 이상이 설치된 노드에서 `gcc --version`을 확인한다. 한 C 번역 단위씩 실행한다. `.c` 파일이 compile DB에서 C++이나 헤더 언어로 지정되면 제외한다. compile DB가 없으면 `unsupported / compile_db_missing`이다.

- 설정한 GCC에 정제한 컴파일 인자와 `-fanalyzer -Wanalyzer-too-complex -fdiagnostics-format=json -fdiagnostics-column-unit=byte -fdiagnostics-color=never -fdiagnostics-show-option -S -o /dev/null` 및 작업 사본 파일의 절대 경로를 준다. `-S`의 컴파일러 프런트엔드는 실행되며 어셈블리 출력은 버린다. 프로젝트의 빌드 스크립트·컴파일러 wrapper·플러그인·응답 파일은 사용하지 않는다. 컴파일러 환경변수는 전달하지 않는다.
- 파일 디스크립터의 접근 모드·유형·상태 오류, 중복 닫기, 누수, 닫힌 디스크립터 사용, 확인하지 않은 디스크립터 사용 등 `-Wanalyzer-fd-*` 일곱 규칙만 게시한다. 다른 GCC 경고는 발견 수에서 제외한다. 닫은 디스크립터를 읽은 합성 예제를 GCC는 보고하고, 같은 입력을 기본 검사로 실행한 clang-tidy 21.1.8과 cppcheck 2.22.0은 보고하지 않는다. [관찰 예시](../../examples/observations-gcc-analyzer.json)
- 경고가 있어도 종료 코드 0이며 정상 예제는 게시할 경고가 없다. 실패한 단위, 시간 초과, 잘리거나 파싱할 수 없는 진단은 실패 또는 미완료 범위로 남긴다. 종료 코드가 성공한 단위의 분석 내용이 남을 수 있어도 실패한 작업 전체는 처리 완료로 기록하지 않는다.
- **복잡도 한도는 그 단위의 한계다.** GCC가 `-Wanalyzer-too-complex`로 한 단위의 경로 탐색을 일부 멈추면 그 단위는 `partial_too_complex`다.
  - 그 단위에서 찾은 진단은 남지만 처리 파일이 아니다.
  - 끝까지 분석한 단위가 하나라도 있으면 작업은 성공하고 한계 `gcc_analyzer_too_complex`와 `target.properties.units_too_complex`(한도에 걸린 단위 수)를 남긴다.
  - 모든 단위가 한도에 걸리면 끝까지 분석한 것이 없으므로 `failed / gcc_analyzer_too_complex`다.
  - 다른 단위의 컴파일 실패·시간 초과·출력 오류는 작업을 실패시키고 그 사유가 앞선다.
  - 탐색 한도(`--param analyzer-*`, `-fanalyzer-call-summaries`)는 GCC 기본값 그대로다.
  - [A67](../decisions/analyzers.md#분석기)
- 저장 stderr는 작업 사본에 위치를 확인한 진단의 구조화된 원문만 사용한다. 기본 진단과 상태 전이의 위치는 스냅샷 해시·줄 및 저장된 JSON의 바이트 범위에 연결한다. 컴파일 DB digest와 소스 안 억제 상태를 함께 기록한다. [GCC 13 정적 분석 옵션](https://gcc.gnu.org/onlinedocs/gcc-13.4.0/gcc/Static-Analyzer-Options.html)

**관련 위치.** C/C++ 진단의 관련 위치는 도구가 반환한 순서로 한 건의 상세에 표시한다.

- Cppcheck의 위치 설명, clang-tidy의 메모와 GCC 파일 디스크립터 경로를 보존한다.
- `clang-analyzer-*`가 명시한 가정과 분기 선택을 구분한다. 실제 실행에 대한 증거가 아니다.
- 각 위치에서 확인한 파일·줄 및 raw 스트림의 바이트 구간을 남긴다. 바이트 구간이 없는 산출물도 알려진 위치를 표시한다.
- 미해결 위치는 소스 발췌를 만들지 않는다.
- 코드 미포함 내보내기에서는 관련 메모와 코드 발췌를 제외한다.

### C/C++ 규칙 문맥과 억제

| | cppcheck `codeye-cpp-cppcheck` v1 | clang-tidy `codeye-cpp-clang-tidy` v1 |
|---|---|---|
| 선택 | `--enable=warning,performance,portability,information,missingInclude,style --check-level=normal --platform=native`. 표 아래 | `-*`와 고른 검사 계열. 표 아래 |
| `repository_config` | compile DB 모드 `honored`, `config_files`=compile DB. 축소 모드 `none` | `honored`, `config_files`=compile DB(`repository_clang_tidy_config=overridden`) |
| `source_suppressions` | `disabled`. `--inline-suppr`가 없으면 `// cppcheck-suppress`가 효력이 없음 | `honored`. NOLINT·NOLINTNEXTLINE·NOLINTBEGIN을 보고하거나 끌 옵션이 없음. stderr `Suppressed N warnings (K NOLINT)`의 K를 `nolint_suppressed`로 세고 제약 `nolint_suppressed_diagnostics` |

선택 행의 자세한 내용이다.

- **cppcheck.**
  - error 검사는 항상 켠다. information·missingInclude는 범위 판단에 쓴다.
  - style에서는 `redundantAssignment`만 관찰로 제공한다.
  - compile DB 모드는 여기에 `platform-macros=<os>/<arch>-v1`이 붙는다([플랫폼 매크로](#cppcheck의-플랫폼-매크로)).
- **clang-tidy.** `-*` 뒤에 다음을 고른다.
  - `clang-analyzer-*`. osx·optin·webkit·fuchsia·DeprecatedOrUnsafeBufferHandling·중복은 뺀다.
  - `bugprone-*`. 이름·형식·변환 계열과 중복은 뺀다.
  - `performance-*`. avoid-endl, enum-size는 뺀다.
  - `concurrency-thread-canceltype-asynchronous`, `misc-redundant-expression`, `misc-unconventional-assign-operator`, `misc-throw-by-value-catch-by-reference`
  - 고정 키: `WarningsAsErrors: ""`, `HeaderFilterRegex: .*`, `ExcludeHeaderFilterRegex: ""`, `SystemHeaders: false`, `FormatStyle: none`, `CheckOptions: {}`
  - 별칭 계열(`cert-*`, `hicpp-*`, `cppcoreguidelines-*`)은 고르지 않는다.

compile DB가 바뀌면 설정 digest가 바뀌어 이전 run과 `rule_context_changed`다. 사라진 clang-tidy finding은 언제나 `absent_unverified`이고, cppcheck는 같은 compile DB이면 `resolved_observed`가 될 수 있다.

범주:

| 도구 | 규칙 | 범주 |
|---|---|---|
| cppcheck | severity performance | performance |
| cppcheck | memleak·resourceLeak·mismatchAllocDealloc·doubleFree 계열 | resource_lifecycle |
| cppcheck | except·throw 계열 | error_handling |
| cppcheck | style | maintainability |
| cppcheck | 나머지 | correctness |
| clang-tidy | `performance-*` | performance |
| clang-tidy | `clang-analyzer-security.*`와 일부 bugprone | security |
| clang-tidy | Malloc·NewDelete·MismatchedDeallocator 계열 | resource_lifecycle |
| clang-tidy | `concurrency-*` | concurrency |
| clang-tidy | 예외·반환값 계열 | error_handling |
| clang-tidy | `deadcode` | maintainability |
| clang-tidy | 나머지 | correctness |

Cppcheck 2.22.0은 개별 규칙 이름으로 `redundantAssignment`를 켤 수 없어 `style` 그룹을 실행한다. 값이 사용되기 전에 같은 필드를 다시 쓰는 진단은 두 대입 위치와 함께 관찰로 남긴다. 나머지 style 결과는 원시 XML과 종료 코드 판단에 남고 관찰·발견 수에서는 제외한다.

### 번역 단위 범위와 생성 헤더

단위(`coverage.unit=translation_unit`)는 compile DB 모드에서 매핑된 단위, 축소 모드에서 범위 안 소스 파일이다.

| 상태 | 뜻 | 처리 파일 |
|---|---|---|
| `analyzed_clean`, `analyzed_with_findings` | 끝까지 분석함 | 예 |
| `analyzed_clean_without_build_flags`, `analyzed_with_findings_without_build_flags` | 축소 모드에서 분석함 | 예(성공한 작업만) |
| `partial_missing_include` | cppcheck가 사용자 헤더 없이 분석함 | 아니오 |
| `possibly_partial_missing_include` | 헤더 안 missingInclude는 포함한 단위 없이 한 번만 보고됨 | 아니오 |
| `failed_missing_include`, `failed_compile` | clang-tidy 컴파일 실패(작업 실패) | 아니오 |
| `failed_parse` | cppcheck가 구문을 해석하지 못함. 다른 단위의 결과는 그대로 쓴다([종료 등급과 결과](../ANALYZERS.md#종료-등급과-결과)) | 아니오 |
| `not_processed`, `unknown` | 출력이 처리를 보여 주지 않음, 실행이 끝나지 않음 | 아니오 |
| `partial_too_complex` | GCC가 복잡도 한도로 일부 경로 탐색을 멈춤(진단은 남음) | 아니오 |
| `not_in_compile_db`, `compile_db_entry_excluded` | compile DB에 없음, 모든 항목 제외 | 아니오 |

- 스냅샷 compile DB가 가리키는, configure가 build 디렉터리에 만드는 생성 헤더(`config.h` 등)가 스냅샷에 없으면 두 도구 모두 그 단위에서 `missing_include_files`(configuration_error)로 실패한다.
  - 찾지 못한 헤더는 도구 오류이며 결함이 아니다.
  - 다른 단위의 관찰은 남지만 처리 파일은 주장하지 않는다.
- 같은 헤더가 compile DB의 `-I`가 가리키는 위치에 스냅샷으로 있으면 성공한다.
  - 헤더 안 위치의 관찰은 남지만 헤더를 처리 파일로 주장하지 않는다.
- 생성 소스·생성 헤더가 없는 것은 범위 공백이다.
  - [compile DB 생성](#compile-db-생성)으로 만든 DB는 configure가 작업 사본 build 디렉터리에 쓴 헤더를 읽으므로 이 공백이 없다(`generated_include_dirs_used`).
- 같은 파일을 다른 매크로로 compile하는 두 번째 이후 항목은 분석하지 않는다.
- MSVC·nvcc 항목은 분석하지 않는다.

### C/C++ 엔진 중복

cppcheck(자체 parser·value flow)와 clang-tidy(clang AST matcher·CSA 기호 실행)는 서로 감싸지 않으므로 둘 다 실행한다. 다음 검사는 뺀다. 근거 fixture는 `fixtures/cpp/overlap/`이다.

- 기준 분석기가 같은 줄에서 함께 보고한 것만 보고한 clang-tidy 검사.
- clang-tidy 안에서 bugprone 검사와 같은 것만 보고한 Analyzer 검사.

| 제외한 clang-tidy 검사 | 같은 구성을 보고한 검사 |
|---|---|
| `bugprone-assert-side-effect` | cppcheck assignmentInAssert |
| `bugprone-suspicious-memset-usage` | cppcheck memsetZeroBytes, memsetValueOutOfRange |
| `clang-analyzer-core.BitwiseShift` | cppcheck shiftTooManyBits·integerOverflow, shiftNegative |
| `clang-analyzer-core.StackAddressEscape` | cppcheck returnDanglingLifetime, danglingLifetime, autoVariables |
| `clang-analyzer-cplusplus.InnerPointer` | cppcheck stlcstr·returnDanglingLifetime, invalidContainer |
| `clang-analyzer-cplusplus.Move` | clang-tidy `bugprone-use-after-move` |
| `clang-analyzer-security.FloatLoopCounter` | clang-tidy `bugprone-float-loop-counter` |

`bugprone-unused-return-value`, `clang-analyzer-unix.MismatchedDeallocator`, `clang-analyzer-security.ArrayBound`, `clang-analyzer-core.DivideZero`, `clang-analyzer-core.NullDereference`, `clang-analyzer-unix.Malloc`, `bugprone-unhandled-self-assignment`, `bugprone-standalone-empty`, `bugprone-branch-clone`, `bugprone-use-after-move`는 cppcheck와 같은 줄을 보고하기도 하지만 clang-tidy만 보고한 변형이 있어 남겼다.

### 작업 사본 밖 파일 내용의 저장 차단

저장소는 `#include "/etc/…"`나 `..`로 운영자 계정이 읽을 수 있는 파일을 도구가 읽게 만들 수 있다. clang-tidy는 진단마다 소스 줄을 찍고(`-fno-caret-diagnostics`로 없앨 수 없음), cppcheck XML은 메시지·`<symbol>`에 그 파일의 이름·token을 담는다. 그래서 실행 결과를 기록하기 전에 stream을 고친다(`cpp/sanitize.go`).

- clang-tidy stdout: 모든 snippet 줄을 지운다(`source_snippets=removed`). 위치가 작업 사본 밖인 진단은 note와 함께 지우고, 남긴 진단의 밖 note도 지운다.
- cppcheck stderr: 위치 하나라도 작업 사본 밖인 `<error>` 레코드를 지운다. id·severity·단위만 판정에 쓴다.
- 지운 오류는 메시지 없는 도구 오류(`compile_error`·`parse_error`, "message withheld")로 남고 그 단위는 실패한다. 수는 `target.properties.outside_records_dropped`와 제약 `outside_workspace_diagnostics_dropped`로 남고 종료 코드 대조는 지운 레코드도 센다.
- 허용하는 위치는 작업 사본과 clang 의사 파일(`<command line>`, `<built-in>`)뿐이다. system header 위치의 진단도 지운다.

남은 위험: 도구는 운영자 계정이 읽을 수 있는 모든 파일을 읽을 수 있고 막는 것은 저장뿐이다. 작업 사본 안 위치의 진단도 밖 파일에서 계산한 값(`#embed`와 `_Static_assert`, 밖 헤더 매크로 전개)을 담을 수 있다. 신뢰 경계가 다른 저장소는 별도 계정이나 노드에서 분석한다([보안](../SECURITY.md)).
