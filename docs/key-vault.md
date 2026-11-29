# Key Vault (`moadm-vault`)

`moadm-vault`는 PC에 설치하는 비밀값 관리 프로그램입니다. 비밀값은 마스터 비밀번호 없이 읽을 수 없습니다.
AI 도구는 사용자가 PC의 창에 비밀번호를 입력할 때만 원문을 받습니다. Moadm 서버는 사용자가 허용한 키만 요청마다 받고, 저장하지 않습니다.

```
AI 도구 ──stdio──> moadm-vault mcp (PC) ──HTTPS + Bearer 계정의 키──> Moadm 서버 POST /vault/mcp
                        │                                              │
                 암호화 파일 (PC)                                키는 메모리에서만 사용
```

## 만들기

```bash
go build -o moadm-vault.exe ./cmd/vault    # Windows
go build -o moadm-vault ./cmd/vault        # macOS, Linux
```

지원 OS: Windows, macOS, Linux. 비밀번호 창은 Windows는 기본 창, macOS는 `osascript`, Linux는 `zenity`(또는 호환 프로그램)를 씁니다. Linux에서 화면(`DISPLAY`, `WAYLAND_DISPLAY`)이 없으면 창을 띄울 수 없고, 비밀번호가 필요한 명령은 거부됩니다.

## 파일 위치

사용자 설정 폴더 아래의 `moadm-vault` 폴더를 씁니다.

| OS | 폴더 |
|----|------|
| Windows | `%AppData%\moadm-vault\` |
| macOS | `~/Library/Application Support/moadm-vault/` |
| Linux | `$XDG_CONFIG_HOME/moadm-vault/` (없으면 `~/.config/moadm-vault/`) |

| 파일 | 내용 |
|------|------|
| `vault.json` | 저장 파일. 값은 암호문만 있습니다. 원문과 마스터 비밀번호는 없습니다 |
| `vault.lock` | 여러 프로세스가 동시에 쓸 때의 잠금 파일 |
| `access.log` | 접근 기록 (JSON Lines). 값과 비밀번호는 없습니다 |

Unix에서 폴더는 0700, 파일은 0600입니다. Windows는 사용자 프로필 폴더의 권한(ACL)에 의존합니다.

## 명령

| 명령 | 동작 | 비밀번호 창 |
|------|------|------------|
| `init` | 마스터 비밀번호(8자 이상)를 정하고 저장 파일을 만듭니다 | 2회 (새 비밀번호 + 확인) |
| `passwd` | 마스터 비밀번호를 바꿉니다 | 3회 (현재 + 새 + 확인) |
| `set <이름>` | 새 비밀값을 등록합니다. 서버 전송은 꺼진 상태로 시작합니다 | 없음 |
| `list` | 이름, 서버 전송 허용(`on`/`off`), 등록·수정 시각을 보여 줍니다. 값은 보여 주지 않습니다 | 없음 |
| `get <이름>` | 원문을 stdout에 씁니다 (줄바꿈을 붙이지 않습니다) | 1회 |
| `update <이름>` | 값을 바꿉니다. 서버 전송 허용은 그대로입니다 | 1회 |
| `delete <이름>` | 비밀값을 지웁니다 | 1회 |
| `remote allow <이름>` | 서버 전송을 허용합니다 | 1회 |
| `remote deny <이름>` | 서버 전송을 금지합니다 | 없음 |
| `login <서버 주소>` | Moadm 계정의 키와 서버 주소를 저장합니다. 이미 있으면 바꿉니다 | 1회 |
| `mcp` | 로컬 MCP 서버(stdio)로 동작합니다 | 도구마다 다름 |

- 이름 규칙: 영문자로 시작하고 영문자, 숫자, 밑줄(`_`)만 씁니다. 최대 64자입니다 (`^[A-Za-z][A-Za-z0-9_]{0,63}$`).
- 값: 1~8192바이트의 UTF-8 문자열입니다.
- 비밀번호 창은 60초 동안 기다립니다. 틀린 비밀번호는 다시 묻지 않고 바로 실패합니다.
- 오류이면 stderr에 원인과 다음에 실행할 명령을 쓰고 exit 1로 끝납니다.

### 값 입력

`set`, `update`, `login`은 값을 명령 인자로 받지 않습니다 (셸 기록과 프로세스 목록에 남기 때문입니다).

- 터미널에서 실행하면 숨김 입력으로 받습니다 (입력이 화면에 보이지 않습니다).
- 파이프나 파일로 넣으면 stdin에서 읽습니다. 맨 앞의 UTF-8 BOM과 끝의 줄바꿈(`\n` 또는 `\r\n`) 1개를 지웁니다. 값이 줄바꿈으로 끝나야 하면 줄바꿈을 1개 더 넣습니다. 8192바이트를 넘으면 거부합니다 (값을 자르지 않습니다).

```bash
moadm-vault set GITHUB_TOKEN                 # 숨김 입력
moadm-vault set GITHUB_TOKEN < token.txt     # 파일에서
```

#### PowerShell 5.1 주의

Windows PowerShell 5.1은 파이프로 보내는 문자열을 `$OutputEncoding`(기본값 ASCII)으로 바꿉니다. 한글 같은 ASCII가 아닌 글자는 `?`로 바뀐 채로 저장됩니다. 프로그램은 바뀐 값을 원래 값과 구별할 수 없습니다.

- 숨김 입력(파이프 없이 실행)을 쓰십시오.
- 파이프를 써야 하면 먼저 `$OutputEncoding = [System.Text.UTF8Encoding]::new($false)`를 실행하십시오. 또는 PowerShell 7 이상이나 `cmd /c "moadm-vault set NAME < value.txt"`를 쓰십시오.
- `[Text.Encoding]::UTF8`은 BOM을 붙입니다. 프로그램은 맨 앞의 BOM 1개를 지웁니다.

## 서버 연결

1. Moadm 서버에서 계정의 키(`mk_...`)를 받습니다 (Kit 저장 → `POST /v1/kits/{kitId}/connection`).
2. `moadm-vault login https://moadm.example.com`을 실행하고 계정의 키를 입력합니다. 창에 서버 주소가 보입니다. 주소가 맞는지 확인하고 비밀번호를 입력하십시오.
3. 서버로 보낼 키를 허용합니다: `moadm-vault remote allow <이름>`.

서버 주소 규칙: `https://호스트[:포트]`만 받습니다. `http`는 `localhost`와 loopback 주소(`127.0.0.0/8`, `::1`)에만 쓸 수 있습니다. 사용자 정보, 쿼리, `#`, 경로(`/` 제외)는 거부합니다. 주소는 저장 파일에만 있고 계정 MAC으로 묶입니다. 환경 변수는 읽지 않습니다.

## AI 도구에 연결

AI 도구의 MCP 설정에 `moadm-vault mcp`를 stdio 서버로 넣습니다.

```json
{
  "mcpServers": {
    "moadm-vault": { "command": "C:\\Tools\\moadm-vault.exe", "args": ["mcp"] }
  }
}
```

| 도구 | 입력 | 출력 | 비밀번호 창 |
|------|------|------|------------|
| `vault_list_secrets` | 없음 | `{secrets:[{name, remoteAllowed}], remote:{connected, reason, hint}}` | 없음 |
| `vault_get_secret` | `{name}` | `{name, value}` | 호출마다 |
| 서버 도구 (`vault_check` 등) | 서버 도구와 같음 | 서버 결과 (보낸 값과 계정의 키는 `[REDACTED]`) | 프로세스마다 1회 |

- AI 도구가 처음으로 도구 목록을 요청하면 서버 연결을 위한 창이 1회 뜹니다. 그 뒤의 서버 도구 호출에는 창이 없습니다.
- 연결이 15초 안에 끝나지 않으면 먼저 로컬 도구 2개를 답하고, 연결한 뒤에 `tools/list_changed`를 보냅니다.
- 실행 중에 새로 허용하거나 값을 바꾼 키가 필요하면 창이 1회 더 뜹니다.
- 서버 도구에는 그 도구가 요구한 이름(`_meta["moadm/requiredSecrets"]`) 중에서 서버 전송이 허용된 키만 붙습니다.

### `remote.reason`

| reason | 뜻 | 다음 행동 |
|--------|----|----------|
| `idle` | 아직 연결을 시작하지 않았습니다 | 도구 목록을 요청합니다 |
| `connecting` | 연결하는 중입니다 | PC의 비밀번호 창을 확인합니다 |
| `connected` | 서버 도구를 쓸 수 있습니다 | - |
| `not_initialized` | 저장 파일이 없습니다 | `moadm-vault init` 후 MCP 서버를 다시 연결합니다 |
| `not_logged_in` | 계정이 없습니다 | `moadm-vault login <서버 주소>` 후 다시 연결합니다 |
| `insecure_url` | 저장된 주소가 규칙에 맞지 않습니다 | `moadm-vault login <서버 주소>` 후 다시 연결합니다 |
| `locked` | 창을 취소했거나 시간이 지났거나 비밀번호가 틀렸습니다 | 30초 뒤에 MCP 서버를 다시 연결합니다 |
| `account_tampered` | 저장된 계정 정보가 바뀌었습니다 | `moadm-vault login <서버 주소>` 후 다시 연결합니다 |
| `server_unreachable` | 서버에 연결할 수 없습니다 (401 포함) | 주소, 네트워크, 계정의 키를 확인하고 `vault_list_secrets`를 다시 호출합니다 |

## 접근 기록

`access.log`의 한 줄은 동작 1회입니다: `{"time","action","names","channel","result"}`.

- `action`: `init`, `passwd`, `login`, `set`, `get`, `update`, `delete`, `remote_allow`, `remote_deny`, `unlock`, `remote_send`
- `channel`: `cli`, `mcp`
- `result`: `ok`, `ok:remote_allow_cleared`, `denied:wrong_password`, `denied:canceled`, `denied:timeout`, `denied:unavailable`, `error:not_found`, `error:account_tampered`, `error`
- 접근 기록을 쓸 수 없으면 원문 조회(`get`, `vault_get_secret`)와 서버 전송(`remote_send`)을 거부합니다.

## 서버 쪽 (`POST /vault/mcp`)

- 인증: `Authorization: Bearer <계정의 키>`. 없거나 틀리면 401 `INVALID_ACCOUNT_KEY`입니다.
- 키 전달: `tools/call`의 `params._meta["moadm/secrets"]` = `{이름: 값}`. 서버는 도구가 선언한 이름의 1~8192바이트 문자열만 도구에 넘기고 나머지는 버립니다. 값은 디스크, DB, 로그에 쓰지 않습니다.
- 진단 도구 `vault_check`: `MOADM_DIAG_SECRET`을 요구합니다. 받은 키의 이름만 `{receivedSecretNames:[...]}`로 반환합니다.

확인 순서: `moadm-vault set MOADM_DIAG_SECRET` → `moadm-vault remote allow MOADM_DIAG_SECRET` → AI 도구에서 `vault_check` 호출.

## 알려진 한계

- 마스터 비밀번호를 잊으면 복구할 수 없습니다.
- 셸이 있는 프로그램은 저장 파일을 직접 지울 수 있습니다. 유출은 없지만 값은 사라집니다.
- MCP 프로세스가 잠금 해제된 동안, 서버 전송이 허용된 키는 그 프로세스의 메모리에 있습니다. Go에서는 메모리의 값을 확실히 지울 수 없습니다.
- 키의 원문은 TLS로 Moadm 서버에 갑니다. 서버 운영자를 신뢰해야 합니다.
- 저장 파일의 공개 키(`recipient`)를 바꾸면, 그 뒤에 등록한 값은 공격자가 읽을 수 있습니다. 다음 잠금 해제 때 검출하지만 그때는 이미 유출된 뒤입니다.
- 저장 파일을 이전 복사본으로 되돌리면 이전의 서버 허용 상태가 돌아옵니다.
- 다른 프로그램이 비슷한 창을 띄워 비밀번호를 가로챌 수 있습니다. Linux와 macOS에서 창은 외부 프로그램(`zenity`, `osascript`)을 씁니다.
- 공개 키만으로 서버 허용이 꺼진 키의 값을 다른 값으로 바꿀 수 있습니다. 그 뒤에 사용자가 `remote allow`를 하면 그 값이 서버로 갑니다 (다른 비밀값은 나가지 않습니다). `access.log`도 같은 OS 사용자가 고칠 수 있습니다.
- 결과 가리기는 최선의 노력입니다. 인코딩된 값(Base64 등)은 찾지 못합니다. 아주 짧은 값은 결과의 다른 글자도 가립니다.
- 창을 취소한 뒤 30초 동안은 서버 연결용 창이 다시 뜨지 않습니다.
- MCP가 `locked`, `not_logged_in`, `not_initialized`이면, 조치한 뒤에 AI 도구에서 MCP 서버를 다시 연결해야 합니다. 목록 도구는 창을 띄우지 않고, 대부분의 AI 도구는 도구 목록을 다시 요청하지 않습니다.
- `tools/list_changed`를 무시하는 AI 도구는 15초 뒤에 연결된 서버 도구를 다음 도구 목록 요청까지 보지 못합니다.
- 창 2개가 이어지면 요청이 최대 120초 걸립니다 (연결 창 + `vault_get_secret` 창).
- 저장 파일의 잠금을 5초 안에 얻지 못하면 그 명령은 실패합니다. 다시 실행하십시오.
- stdin 입력의 끝 줄바꿈 1개와 맨 앞의 BOM은 지워집니다.

## Windows 수동 확인 목록

자동 테스트는 가짜 창과 임시 폴더를 씁니다. 아래 항목은 사용자가 Windows에서 직접 확인합니다.

| # | 확인 | 방법 | 기대 결과 |
|---|------|------|----------|
| 1 | 실제 비밀번호 창 | `moadm-vault init` | 창 2개가 차례로 뜹니다. 제목 `moadm-vault`, 입력이 가려집니다 |
| 2 | 창의 문구 | `moadm-vault get NAME`, `moadm-vault login https://...` | 동작, 이름, 서버 주소, "요청한 곳: 터미널 명령"이 보입니다 |
| 3 | 취소 | 창에서 "취소" | exit 1, "비밀번호 입력을 취소했습니다", `access.log`에 `denied:canceled` |
| 4 | 60초 시간 초과 | 창을 60초 동안 둡니다 | 창이 닫히고 "비밀번호 입력 시간(60초)이 지났습니다", `denied:timeout` |
| 5 | `set`의 숨김 입력 | 터미널에서 `moadm-vault set NAME` | 입력한 글자가 화면에 보이지 않습니다 |
| 6 | AI 도구 연결 | MCP 설정에 `moadm-vault mcp`를 넣고 AI 도구를 시작 | 도구 목록 요청 때 창 1회 (요청한 곳: AI 도구 (MCP)), 그 뒤 `vault_check`가 창 없이 동작합니다 |
| 7 | 다른 OS 사용자 | 다른 Windows 계정으로 `vault.json`을 엽니다 | 열 수 없습니다 (`icacls "%AppData%\moadm-vault\vault.json"`로 권한 확인) |
| 8 | PowerShell 5.1 | `"한글값" \| moadm-vault set K` (기본 `$OutputEncoding`) | 값이 `?`로 바뀌어 저장됩니다 (위 "PowerShell 5.1 주의"의 한계 확인) |

미검증: 화면이 없는 Linux에서의 거부(EC-09)는 자동 테스트가 감지 함수만 확인합니다.
