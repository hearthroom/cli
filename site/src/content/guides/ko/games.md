---
title: 게임 카드
---

# 게임 카드

채팅 페이지가 기존 모드든 샌드박스든 어떤 카드든 게임으로 제출할 수 있습니다. '게임' 목록에 올릴지는 심사자가 판단합니다. 샌드박스 카드는 규칙을 코드로 둘 수도 있습니다. 상태는 게임 코어가 관리하고, 모든 조작은 명령을 거쳐 처리됩니다. 모델 호출은 명령을 제안하는 것만 할 수 있으므로, 같은 턴은 몇 번을 다시 재생해도 똑같이 진행됩니다. 이 페이지의 명령으로 이 구조를 만들 수 있으며, 직접 만든 엔진을 써도 됩니다.

## 게임 만들기

```sh
hearthroom game init my-game --engine phaser
```

`game init`은 작게나마 플레이할 수 있는 게임이 들어 있는 새 폴더를 만듭니다. 일반 웹 페이지라면 `--engine dom`, 2D라면 `phaser`, 3D라면 `three`, 싱글 스레드 Godot 4 GDScript 웹 내보내기라면 `godot`을 고릅니다. 폴더에는 다음 파일이 들어 있습니다.

- `card.json`: `game` 선언과 에셋 호스팅 설정
- `rules.json`: 샌드박스 페이지 모드와 게임을 불러오는 실행 규칙
- `assets/game/definition.mjs`: 게임 정의. 초기 상태, 명령과 그 규칙을 담습니다
- `assets/components/`: 버전을 고정한 게임 코어와 엔진 어댑터. 버전은 `hearthroom.lock.json`에 기록됩니다
- `assets/manifest.json`: 에셋 목록. 파일마다 크기와 SHA-256이 들어 있습니다
- `contexts/`: 게임이 모델을 호출할 때 쓰는 context와 카드 도구
- `AGENTS.md`: 이 카드를 다루는 AI Agent를 위한 메모

게임 정의를 편집하고, `assets/` 아래의 파일을 추가하거나 바꿀 때마다 `hearthroom media manifest my-game`을 실행합니다.

## 게임 선언

```json
"game": {
  "engine": "phaser",
  "tags": [19, 21],
  "promoImages": ["promo/1.webp", "promo/2.webp"]
}
```

- `engine`에는 `dom`, `phaser`, `three`, `godot`, `none` 중 하나를 적습니다. 플레이어에게는 보이지 않습니다.
- `tags`는 게임 장르, `promoImages`는 홍보 이미지입니다. 둘 다 아래에서 설명합니다.

이미 있는 카드를 게임으로 제출하려면 그 카드의 `card.json`에 `game` 선언을 추가하고 push하십시오. 엔진을 쓰지 않는다면 `"engine": "none"`으로 적습니다. 채팅 페이지가 기존 모드인 카드는 그 모드를 그대로 유지하며, 컴포넌트, 카드 도구, context, 카드 변수가 필요하지 않습니다. 이런 카드에서는 `game check`와 `card push`가 게임 선언, 장르, 홍보 이미지만 검사합니다.

## 두 종류의 태그

게임 카드에는 두 가지가 모두 필요합니다.

- **소재**: `card.json`의 `tags`에 적습니다. 모든 공개 카드가 쓰는 것과 같습니다. 하나 이상은 플랫폼 목록에서 골라야 합니다. `hearthroom tags --preset --lang <language>`를 실행해 표시 이름을 적으십시오.
- **게임 장르**: `game.tags`에 Steam 태그 ID를 중요한 순서대로 1~20개 적습니다. 목록은 Steam의 태그 카탈로그 그대로이며, 언어별 이름도 Steam의 것을 씁니다. ID는 `https://store.steampowered.com/tagdata/populartags/english`의 `tagid` 값입니다. 목록에 없는 ID는 `game check`에서 거부됩니다.

카드를 플레이한 사람도 장르에 투표할 수 있으므로, 카드 페이지에 표시되는 장르는 시간이 지나면서 바뀔 수 있습니다. 성인 콘텐츠로 지정된 장르는 성인 콘텐츠를 켜지 않은 방문자에게는 보이지 않습니다.

## 컴포넌트

컴포넌트는 다시 쓸 수 있는 부품입니다. 핵심 컴포넌트 5종(`game-core`, `engine-phaser`, `engine-three`, `engine-godot`, `multi-context-table`)의 안정 버전은 `official/*`에 있고, 그 밖의 기능 컴포넌트(UI, 입력, AI 보조, 템플릿, 사운드·효과 및 같은 SemVer 라인의 핵심 개발 버전)는 `community/*`에 있습니다. 자세한 내용은 [컴포넌트 소스](/ko/guides/sources/)를 참고하십시오.

```sh
hearthroom component search --source official
hearthroom component search --source community
hearthroom component add official/engine-three --dir my-game
hearthroom component add community/virtual-input --dir my-game
hearthroom component ls my-game
hearthroom component lock my-game
```

`component add <id>[@version]`은 고정된 커밋의 컴포넌트를 내려받아 모든 파일을 SHA-256으로 검사한 뒤 `assets/components/`에 복사하고, 검증된 매니페스트를 `.hearthroom/component-manifests/`에 캐시하며 `hearthroom.lock.json`에 기록하고 `assets/manifest.json`을 자동으로 갱신합니다(`--no-manifest`로 생략 가능). 버전을 지정하지 않으면 다른 컴포넌트에도 맞는 최신 버전을 가져옵니다. 공식 소스나 커뮤니티 소스의 컴포넌트에 대한 의존성도 함께 설치됩니다. `official/<name>`과 `community/<name>`은 같은 컴포넌트이며, `official/*`은 안정 버전, `community/*`는 최신 버전입니다. 카드에는 둘 중 하나만 들어가고, 다른 컴포넌트가 어느 쪽을 요구하든 카드에 있는 것을 사용합니다. 바꾸려면 다른 쪽을 추가하면 기존 것을 대체합니다. 카드에 있는 것이 너무 오래되면 같은 소스에서 모든 컴포넌트에 맞는 버전으로 올립니다. 새 버전에서 플레이어의 저장 형식이 바뀌면 명령이 먼저 멈추고, `--accept-save-format`을 붙이면 계속합니다. 추가된 파일은 카드의 일부가 되며, 카드의 호스팅 방식을 따릅니다.

버전은 `hearthroom component update`를 실행할 때만 바뀌며 캐시와 `assets/manifest.json`도 함께 갱신됩니다. `component verify`는 온라인에 접속하지 않고 설치된 파일을 잠금 파일과 대조하고, `component remove <id>`는 컴포넌트를 제거한 뒤 `assets/manifest.json`을 갱신하며, `component restore`는 잠금 파일의 커밋(오프라인에서는 `--source-dir`)에서 빠진 파일이나 매니페스트 캐시를 복구합니다. 컴포넌트마다 인터페이스를 자세히 설명하는 Agent 가이드가 있고, 그 파일은 `component.json`에 지정되어 있습니다.

컴포넌트는 카드를 빌드할 때 추가됩니다. 컴포넌트의 코드는 카드 자체 스크립트의 일부로 실행되며, 플레이 중에 컴포넌트 소스에서 무언가를 불러오는 일은 없습니다.

## 에셋 호스팅

게임 파일을 어디에서 제공할지는 `card.json`에서 정합니다. 카드 하나에는 한 가지 호스팅만 씁니다. 모든 주소를 에셋 매니페스트에서 가져온다면(게임 코어에서는 `game.assets.url(key)`) 호스팅을 바꿔도 게임 코드를 고칠 필요가 없습니다.

### 보관함

```json
"hosting": { "assets": "library" }
```

`card push`는 `assets/`를 보관함에 올리고 그 주소를 사용합니다. 파일은 보관함 저장 용량에 포함됩니다.

- 보관함의 파일은 `import()`로 불러오거나, `fetch`로 가져오거나, WebGL 텍스처로 쓸 수 있습니다. 이미지는 `crossOrigin = "anonymous"`를 지정해 불러오십시오. 지정하지 않으면 텍스처로 쓸 수 없습니다.
- 보관함 주소에서 Web Worker를 바로 시작할 수는 없습니다. `blob:` URL에서 워커를 시작하고, 그 안에서 `importScripts`, `import()` 또는 `fetch`로 보관함 파일을 불러옵니다.

### GitHub

```json
"hosting": { "assets": "github", "github": { "repo": "owner/repo", "ref": "main", "root": "assets" } }
```

파일은 공개 GitHub 저장소에 그대로 둡니다. `card push`를 실행하면 CLI가 `ref`를 커밋으로 고정하고, 에셋 매니페스트의 각 파일이 그 커밋에 같은 크기와 SHA-256으로 존재하는지 확인합니다. 각 파일에는 플랫폼이 서명합니다. 업로드는 하지 않으며, 플랫폼은 사본을 보관하지 않습니다. 이 방식으로 시작하려면 `game init --hosting github --repo owner/repo`를 사용합니다.

- 파일은 카드 자체 주소의 `/gh/` 아래에서 제공됩니다. `<img>`, `<audio>`나 엔진의 이미지 로더로 불러오는 이미지와 오디오는 플레이어의 지역에서 가능하면 GitHub에서 바로 받아 올 수 있습니다. 스크립트, `fetch`와 XHR 요청, JSON, WASM, 스타일, 글꼴은 항상 카드 자체 주소를 거쳐 가져옵니다.
- JavaScript 진입 파일은 각각 하나의 파일로 번들링하십시오. 상대 경로 `import` 문도, 아틀라스나 스타일시트의 `url()` 같은 다른 파일 안의 상대 경로도 해석되지 않습니다. 각 파일은 매니페스트 키로 불러옵니다.
- `raw.githubusercontent.com`이나 다른 호스트로 보내는 `fetch`는 샌드박스가 차단합니다. 매니페스트 주소를 사용하십시오.
- 공개 저장소에서 Git이 추적하는 파일만, 파일당 100 MiB까지 지원합니다. Git LFS, 릴리스 첨부 파일, 비공개 저장소는 지원하지 않습니다. 허용되는 형식은 보관함과 같습니다.
- 공개 저장소는 누구나 내려받을 수 있습니다. 세계관, 표시 규칙, 프롬프트는 저장소에 두지 마십시오. GitHub는 성적인 콘텐츠를 허용하지 않으며, 트래픽이 지나치게 많은 저장소를 제한하거나 삭제할 수 있습니다. 저장소가 사라지면 게임 파일도 함께 사라집니다.

홍보 이미지는 어느 호스팅을 쓰든 보관함에 올라갑니다.

## 홍보 이미지

`game.promoImages`에는 카드 폴더 안의 이미지를 표시 순서대로 1~8장 지정합니다. 형식은 PNG, JPEG, WebP이고, 장당 2 MiB까지이며, 16:9 비율에 긴 변 1280 px 이상을 권장합니다. `card push`가 이 이미지를 보관함에 올립니다. 홍보 이미지는 카드와 함께 심사되고, 게임 표시가 확인되면 카드 페이지에 나타납니다. 그 전까지는 작성자에게만 보입니다. 사이트의 카드 편집기에서는 순서를 바꿀 수 있지만 추가하거나 삭제할 수는 없습니다.

`promoImages`를 생략하면 이미 저장된 홍보 이미지가 그대로 유지됩니다. 게임 제출를 철회하려면 `"game": null`로 설정하고 push하십시오. 다시 제출할 때 `promoImages`를 생략하면 저장된 이미지를 같은 순서로 다시 쓰고, 새 목록을 적으면 새 이미지로 바뀝니다.

## 검사와 재생

```sh
hearthroom game check my-game
hearthroom game test my-game --log commands.json --replies tool-calls.json
hearthroom game preview my-game
```

`game check`는 문제마다 파일과 코드를 함께 알려 줍니다. 검사 대상은 게임 선언과 장르, 컴포넌트에 필요한 기능, 잠금 파일과 파일 해시, 에셋 매니페스트, 홍보 이미지, 샌드박스에서 접근할 수 없는 호스트, GitHub 호스팅에서의 상대 경로 import, `sdk.save.set`에 리터럴로 넘긴 값 중 키당 제한인 64 KiB를 넘는 값, 그리고 월드 모드 카드에서 메인 채팅에 둔 카드 도구 단계(월드 모드 카드에서는 context 단계를 사용합니다)입니다. 저장소를 복제한 직후처럼 `.hearthroom/component-manifests/`가 비어 있으면 `game check`가 `hearthroom.lock.json`의 고정 커밋에서 캐시를 자동으로 채웁니다(`--offline`으로 네트워크 호출을 끌 수 있으며 로컬 소스는 `--source-dir` 사용). `card push`가 직접 막는 것은 게임 선언과 장르, 잠금 파일, 에셋 매니페스트, 홍보 이미지 문제입니다(`--refresh-manifest`를 주면 push 전에 `assets/manifest.json`을 자동으로 갱신). 나머지는 `game check`만 검사하므로 push하기 전에 실행하십시오.

`game test`에는 Node.js가 필요합니다. 브라우저 없이 명령 로그와 기록해 둔 모델의 도구 호출을 게임 정의에 대해 재생하고, 최종 상태의 해시를 출력합니다. 로그와 응답이 같으면 Node, Phaser, Three.js 어디에서든 같은 해시가 나옵니다. 로그는 명령 배열이거나, 문자열 `seed`와 `commands` 배열을 가진 객체입니다. 각 명령에는 `name`, `args`와 선택 항목인 `source`가 있습니다. 기록된 도구 호출에는 `name`, `args`, `valid: true`가 있습니다.

`game preview`는 내장된 합성 SDK로 전체 화면 게임을 로컬 오프라인 환경에서 실행하고(AI 호출은 로컬 모의 응답으로 크레딧 미사용), `preview/game-shots/`에 모바일(`390x844`, 터치 에뮬레이션)과 데스크톱(`1440x900`) 스크린샷 및 `report.json`을 저장하며 콘솔 오류·예외·에셋 요청 실패를 출력합니다. `--serve`를 붙이면 직접 열어볼 수 있는 로컬 URL을 유지하고, `--players N`(`2..32`, `--open` 병용 가능)을 붙이면 내장 로컬 멀티플레이 방 시뮬레이터로 다인 동작을 확인할 수 있습니다(`--check`와 함께 사용 불가).

### 처음 달라진 단계 찾기

`assets/game/definition.mjs`에서 `export default`로 게임 정의를 내보내세요. 규칙을 바꾸기 전에 첫 줄을, 바꾼 뒤에 둘째 줄을 실행하세요. 두 번 모두 같은 가상 입력을 사용하고 새 파일 이름을 지정하세요.

```sh
hearthroom game test my-game --log commands.json --trace before.json
hearthroom game test my-game --log commands.json --trace after.json
hearthroom game compare before.json after.json
```

단계별로 명령 이름, 이벤트 이름, 변경된 필드 경로를 기록합니다. 매 단계에서 `score`가 숫자라면 두 테스트에 모두 `--trace-value /score`를 추가해 점수도 비교할 수 있습니다. 이름과 키, 데이터는 공개 가능한 것만 사용하세요. `game compare`는 로컬 파일만 읽으며 카드를 실행하거나 AI를 호출하지 않습니다. AI 도우미에게는 `--json` 출력을 전달하세요.

## 공개

```sh
hearthroom card push my-game --create
hearthroom card rate my-game
hearthroom card submit my-game
```

옵션 없이 push하면 바로 플레이할 수 있는 비공개 체험 카드에 올라갑니다. `--create`를 붙이면 이 카드가 내 카드로 남으며, 심사를 신청하려면 이렇게 해야 합니다. `--to <roleId>`는 이미 보유한 카드를 덮어써 갱신합니다. 공개된 카드를 갱신할 때는 기존 공개 버전이 읽는 파일을 덮어쓰지 않도록 `card.json`에 새 `media.folder`를 지정하고, 이전 contexts를 비우려면 `"contexts": []`를 적으며, 홍보 이미지를 교체하려면 `game.promoImages`에 이미지를 1장 이상 지정하십시오. `card submit`은 마지막으로 push한 버전을 제출합니다.

게임 표시는 카드와 함께 심사됩니다. 심사자는 직접 플레이해 보고 게임인지 판단합니다. 게임 표시가 확인되지 않은 카드도 평소의 규칙에 따라 심사되고 공개되며, '게임' 목록에만 올라가지 않습니다. 새 버전은 매번 다시 확인을 거치며, 확인이 끝날 때까지는 공개 중인 버전이 게임 표시를 유지합니다.

## AI Agent와 함께 작업하기

[Hearthroom 스킬](https://github.com/hearthroom/skills)에는 Claude Code, Codex 같은 Agent를 위한 게임 카드 스킬이 들어 있습니다. Agent에게 이 페이지, 카드 폴더의 `AGENTS.md`, 사용하는 각 컴포넌트의 Agent 가이드를 건네십시오. 이 페이지의 모든 명령은 `--json`을 지원합니다.
