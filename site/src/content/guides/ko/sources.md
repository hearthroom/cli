---
title: 컴포넌트 소스
---

# 컴포넌트 소스

소스는 게임 컴포넌트를 모아 둔 공개 GitHub 저장소입니다. ['컴포넌트' 페이지](https://sukisuki.ai/components)는 컴포넌트를 소스별로 보여 주고, `hearthroom component`는 소스에서 컴포넌트를 설치합니다.

| 소스 | 범위 및 관리 | 표시 대상 |
| --- | --- | --- |
| 공식 소스(`official/*`) | 핵심 컴포넌트 5종(`game-core`, `engine-phaser`, `engine-three`, `engine-godot`, `multi-context-table`)의 안정 버전. Hearthroom 팀이 검증된 커뮤니티 릴리스에서 수동 승격 | 모든 사용자. 컴포넌트 목록에 기본으로 표시됩니다 |
| 커뮤니티 소스(`community/*`) | 모든 컴포넌트의 기본 반복 개발 소스(UI, 입력, AI 보조, 템플릿, 사운드·효과 및 동일 SemVer 라인의 핵심 5종 최신 개발 버전). 커뮤니티 메인테이너가 검토·병합 후 자동 태그·등록 | 모든 사용자. 컴포넌트 목록에 기본으로 표시됩니다 |
| 기타 소스 | 저장소 소유자가 관리하는 컴포넌트 | 해당 소스를 추가한 계정 |

무엇을 받아들일지는 소스마다 정하며, README와 기여 안내에 적어 둡니다. 컴포넌트 목록에는 각 컴포넌트가 어느 소스에서 왔는지 표시됩니다.

## 소스 추가

['컴포넌트' 페이지](https://sukisuki.ai/components)를 열고 '소스 추가'를 누른 다음, 저장소를 `owner/repo` 형식이나 GitHub 주소로 입력합니다. 소스가 사이트의 소스 페이지 링크를 공유하는 경우도 있습니다. 그 링크를 열고 '이 소스 추가'를 눌러도 됩니다. 명령줄에서는 다음과 같이 합니다.

```sh
hearthroom component source add github:owner/repo
hearthroom component source ls
hearthroom component source rm github:owner/repo
```

`source add`에는 소스 페이지 링크도 넣을 수 있습니다. 소스 목록은 계정에 저장되므로, 웹사이트에서 추가한 소스는 CLI에서 바로 쓸 수 있고 그 반대도 마찬가지입니다. 한 계정에 추가할 수 있는 소스는 20개까지입니다. 소스 이름은 `official`, `community`, `gh`가 아니어야 하며 소스 목록에 이미 있는 이름과도 달라야 합니다. 소스를 제거해도 카드에 이미 들어 있는 컴포넌트 파일은 그대로 남습니다.

로그인하면 아직 추가하지 않은 소스의 페이지도 열어 컴포넌트를 둘러볼 수 있습니다. 그 소스에서 설치하려면 소스 목록에 추가해야 합니다.

<a id="create"></a>

## 소스 만들기

1. 공개 GitHub 저장소를 만들고 루트에 `hearthroom-source.json`을 둡니다.

   ```json
   {
     "protocol": 1,
     "name": "my-parts",
     "title": { "zh-Hant": "我的組件", "en": "My components" },
     "owner": "your-author-name",
     "contact": "https://github.com/owner/repo/issues",
     "license": "MIT",
     "components": ["components/door"]
   }
   ```

   `name`은 소스의 짧은 이름으로, 영문 소문자, 숫자, 하이픈으로 된 2–32자입니다. `license`는 컴포넌트가 자체 라이선스를 지정하지 않았을 때 적용되는 SPDX ID입니다. `components`에는 각 컴포넌트 폴더를 200개까지 나열합니다.

2. 각 컴포넌트 폴더에 `component.json`을 둡니다. `id`는 `<source name>/<component name>`입니다. 그 밖에 시맨틱 버전 형식의 `version`, `kind`(`core`, `engine-adapter`, `ui`, `library`, `template`, `asset-pack` 중 하나. 카드 스크립트가 호출하고 자체 화면이 없는 기능은 `library`), `engine`(`phaser`, `three`, `godot`, `dom`, `none` 중 하나), 적어도 `zh-Hant`와 `en`으로 쓴 `title`과 `summary`, `rating`, `entry` 파일, `requires`와 `provides` 목록, AI Agent를 위한 `agentGuide` 파일을 적습니다. 전체 항목은 [컴포넌트 스키마](https://github.com/hearthroom/components/blob/main/contracts/schemas/component.schema.json)에 있으며, `authors`, `cover`, `saveVersion`도 필수입니다.

3. 소스 페이지에 쓸 `README.md`를 루트에, 컴포넌트 페이지에 쓸 `README.md`를 각 컴포넌트 폴더에 작성합니다. `README.zh-Hant.md`, `README.zh-Hans.md`, `README.en.md`, `README.ja.md`, `README.ko.md`는 해당 언어의 방문자에게 표시되고, 없으면 `README.md`가 대신 쓰입니다. 파일마다 64 KiB까지입니다. 사이트는 Markdown만 표시하고, 삽입된 HTML은 텍스트로 처리하며, 상대 링크와 상대 경로 이미지는 같은 커밋의 GitHub 주소로 바꿉니다. 루트 README에는 이 소스가 무엇을 받아들이고 어떻게 기여할 수 있는지 적으십시오.

4. 저장소 루트에서 `hearthroom component pack`을 실행합니다. 각 `component.json`의 `files`에 모든 파일의 크기와 SHA-256을 기록하고, 소스 인덱스 `hearthroom-index.json`을 생성한 뒤, 사이트의 소스 페이지 링크를 출력합니다. 링크는 `https://sukisuki.ai/components/sources/gh/owner/repo`와 같은 형식입니다. 갱신된 `component.json` 파일과 인덱스를 커밋하십시오.

5. 릴리스마다 `<component name>@<version>` 형식으로 태그를 붙입니다. 예를 들면 `door@1.0.0`입니다. 설치할 때는 기본 브랜치가 아니라 태그를 기준으로 하므로, 인덱스에 올라 있더라도 태그가 없는 버전은 아직 설치할 수 없습니다.

6. 소스 페이지 링크나 `component source add` 명령을 공유합니다.

`hearthroom component pack --check`는 파일과 인덱스를 쓰지 않고 검사만 하므로 CI 작업에 알맞습니다. 직접 운영하는 소스는 사이트가 기본 브랜치의 인덱스를 읽어 약 10분마다 갱신합니다.

소스의 컴포넌트는 같은 저장소의 컴포넌트, 그리고 공식 소스나 커뮤니티 소스에 공개된 컴포넌트에 의존할 수 있습니다. 다른 사람의 소스에 대한 의존성은 자동으로 설치되지 않으므로, 카드 작성자가 `component add`로 추가합니다.

<a id="submit"></a>

## 커뮤니티 소스와 공식 소스에 제출

새 컴포넌트와 일상적인 업데이트는 **커뮤니티 소스**(`hearthroom/components-community`)에 제출합니다. 시작하기 전에 [AI 제출 가이드(`AGENTS.md`)](https://github.com/hearthroom/components-community/blob/main/AGENTS.md)와 [기여 안내(`CONTRIBUTING.md`)](https://github.com/hearthroom/components-community/blob/main/CONTRIBUTING.md)를 읽어 보십시오. **공식 소스**(`hearthroom/components`)는 검증된 커뮤니티 태그에서 수동 승격한 핵심 컴포넌트 5종의 안정 버전만 유지합니다.

| | 공식 소스(`official/*`) | 커뮤니티 소스(`community/*`) |
| --- | --- | --- |
| 저장소 | [hearthroom/components](https://github.com/hearthroom/components) | [hearthroom/components-community](https://github.com/hearthroom/components-community) |
| 범위 | 핵심 컴포넌트 5종 안정 버전(`game-core`, `engine-phaser`, `engine-three`, `engine-godot`, `multi-context-table`) | 모든 컴포넌트와 활발한 반복 개발(동일 SemVer 라인의 핵심 5종 포함) |
| 라이선스 | MIT. 함께 넣은 에셋은 각자의 라이선스를 명시합니다 | MIT, Apache-2.0, BSD-2-Clause, BSD-3-Clause 중 하나 |
| 검토 및 게시 | 팀이 검증된 커뮤니티 핵심 태그를 수동 승격 | 커뮤니티 메인테이너 승인·병합 후 워크플로가 자동으로 `<name>@<version>` 태그 생성 및 목록 등록 |
| 유지 관리 | Hearthroom 팀 | 컴포넌트 작성자와 커뮤니티 메인테이너 |

1. [hearthroom/components-community](https://github.com/hearthroom/components-community)를 포크하고 `components/` 아래에 컴포넌트 폴더를 추가한 다음 `hearthroom-source.json`에 등록합니다.
2. 저장소 루트에서 `hearthroom component submit --to community components/<name>`을 실행합니다. 저장소의 CI와 같은 검사를 실행하고, 다음 단계와 Pull Request를 열 주소를 출력합니다.
3. 갱신된 `component.json`과 `hearthroom-index.json`을 커밋하고 Pull Request를 엽니다.

CI를 통과하고 커뮤니티 메인테이너가 승인·병합하면 워크플로가 자동으로 `<name>@<version>` 태그를 붙이고 컴포넌트 목록에 게시합니다. 새 버전은 매번 새 Pull Request로 제출합니다. 같은 버전 번호를 다른 내용에 다시 쓸 수는 없습니다. 버전이 철회되더라도 이미 그 파일을 포함한 카드에는 파일이 그대로 남습니다.
