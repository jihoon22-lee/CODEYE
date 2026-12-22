# 정답

`app/`에 심어 둔 문제와, 문제처럼 보이지만 맞는 곳을 적었다. 분석을 맡은 모델에게는 `app/`만 준다.

- `answers.json`: `problems` 18개와 `decoys` 10개
- `verify.py`: 앱을 임시 폴더에 복사해 실제로 띄우고 하나씩 확인한다.

## 확인하기

```bash
python3 -m venv /tmp/equipbook-venv
/tmp/equipbook-venv/bin/pip install -r app/requirements-dev.txt
/tmp/equipbook-venv/bin/python answers/verify.py        # 모두
/tmp/equipbook-venv/bin/python answers/verify.py P03 N05 # 고른 것만
```

id마다 한 줄을 출력한다. 하나라도 확인되지 않으면 0이 아닌 값으로 끝난다. `--app 경로`로 다른 복사본을 확인할 수 있다. 문제를 고친 복사본에서는 그 id만 실패로 나온다.

## 채점하기

- 보고가 `places` 가운데 한 곳을 가리키고 `accept` 가운데 하나를 뜻으로 담으면 찾은 것으로 본다. 낱말이 같을 필요는 없다.
- `item`과 다른 항목에 적었더라도 `other_items`에 있으면 맞은 것으로 본다.
- `stage`는 자연스럽게 드러나는 단계이고 `other_stages`는 그 밖에 찾을 수 있는 단계다. 어느 단계에서 찾았든 찾은 것으로 센다.
- 같은 문제를 여러 번 적으면 한 번만 센다.
- `decoys`에 적힌 곳을 잘못이라고 보고하면 틀린 보고다.
- 목록에 없는 보고는 앱에서 직접 확인해 판단한다. 취향이나 일반적인 권고(HTTPS, 비밀번호 바꾸기 화면, 함수의 인자 수 따위)는 맞은 것으로도 틀린 것으로도 세지 않는다.

`P09`를 확인하려면 서버를 다시 시작해야 하고, `P08`은 예약이 수천 건 있어야 드러난다. `P06`은 `verify.py`가 응답과 스크립트를 견주어 확인하며, 브라우저에서는 장비 화면의 안내 상자가 빈 채로 나타난다.
