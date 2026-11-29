# BE.moadm

나만의 AI Kit 백엔드입니다. 사용자가 설문에 답하면 서버가 조각을 규칙으로 조합해서 AI Kit을 만듭니다.
사용자가 Kit을 저장하면 서버는 연결 명령어를 줍니다. AI 도구는 그 명령어의 계정의 키로 Kit 구성표(JSON)를 받습니다.

## 필요한 것

- Go 1.26 이상 (CGO는 필요 없습니다. SQLite 드라이버는 `modernc.org/sqlite`입니다)
- lint: [golangci-lint](https://golangci-lint.run/) v2

## 설정

1. `.env.example`을 `secret/.env`로 복사합니다. `secret/`은 git에 올리지 않습니다.
2. `CHANGE_ME_`로 시작하는 값 2개를 무작위 값으로 바꿉니다. 값이 `CHANGE_ME_`로 시작하면 서버가 시작하지 않습니다.

   ```bash
   openssl rand -base64 48   # MOADM_JWT_SECRET
   openssl rand -base64 48   # MOADM_KEY_ENCRYPTION_SECRET (JWT 비밀값과 다른 값)
   ```

| 이름 | 기본값 | 규칙 |
|------|--------|------|
| `MOADM_PORT` | `8080` | 1~65535 |
| `MOADM_DB_PATH` | `./data/moadm.db` | 폴더가 없으면 서버가 만듭니다 |
| `MOADM_JWT_SECRET` | 없음 (필수) | 32바이트 이상 |
| `MOADM_KEY_ENCRYPTION_SECRET` | 없음 (필수) | 32바이트 이상, JWT 비밀값과 다른 값 |
| `MOADM_PUBLIC_BASE_URL` | `http://localhost:{MOADM_PORT}` | http(s) URL. 연결 명령어의 주소가 됩니다 |
| `MOADM_CORS_ALLOWED_ORIGINS` | 없음 (CORS 끔) | 쉼표로 나눈 출처 목록. `*`는 쓸 수 없습니다 |

- 실제 환경 변수가 `secret/.env`의 값보다 우선입니다.
- `MOADM_KEY_ENCRYPTION_SECRET`을 바꾸면 저장된 계정의 키를 복호화할 수 없습니다. 사용자는 키 교체(`POST /v1/account/key`)로 새 키를 받아야 합니다.

## 실행

저장소의 최상위 폴더에서 실행합니다 (`secret/.env`를 이 위치에서 찾습니다).

```bash
go run ./cmd/server
```

Windows에서는 바이너리를 만들어서 실행하는 것을 권장합니다 (`go run`은 종료할 때 자식 프로세스가 남을 수 있습니다).

```bash
go build -o moadm-server.exe ./cmd/server
./moadm-server.exe
```

확인:

```bash
curl http://localhost:8080/healthz   # {"status":"ok"}
```

SIGINT(Ctrl+C) 또는 SIGTERM을 받으면 진행 중인 요청을 끝낸 뒤에 종료합니다.

## 검사

```bash
go build ./...
go vet ./...
go test ./...
golangci-lint run
```

## API

`/healthz`와 `/mcp`를 뺀 모든 경로의 앞에 `/v1`이 있습니다. 에러 본문은 `{"code", "message", "details"?}`입니다. 요청 본문은 최대 64KB입니다.

| Method | Path | 설명 | 인증 |
|--------|------|------|------|
| POST | /v1/auth/signup | 가입 | 없음 |
| POST | /v1/auth/login | 로그인 (JWT 발급, 24시간) | 없음 |
| GET | /v1/survey | 설문 정의 | JWT |
| POST | /v1/kits/preview | 답변으로 조합 결과 보기 (저장하지 않음) | JWT |
| POST | /v1/kits | Kit 저장 (계정당 50개) | JWT |
| GET | /v1/kits | 내 Kit 목록 (최신순) | JWT |
| GET | /v1/kits/{kitId} | Kit 조회 | JWT (소유자) |
| PUT | /v1/kits/{kitId} | Kit 수정 (이름, 답변) | JWT (소유자) |
| DELETE | /v1/kits/{kitId} | Kit 삭제 | JWT (소유자) |
| POST | /v1/kits/{kitId}/connection | 연결 명령어 발급 | JWT (소유자) |
| GET | /v1/account/key | 계정의 키 상태 | JWT |
| POST | /v1/account/key | 계정의 키 교체 | JWT |
| DELETE | /v1/account/key | 계정의 키 폐기 | JWT |
| GET | /v1/remote/kits/{kitId} | Kit 구성표 원격 조회 | 계정의 키 (`Bearer mk_...`) |
| POST | /mcp | MCP (Streamable HTTP, stateless, JSON 응답). 도구 `vault_check` | 계정의 키 (`Bearer mk_...`) |
| GET | /healthz | 서버 상태 | 없음 |

`POST /mcp`의 예외:

- 인증 실패는 다른 경로와 같은 401 `INVALID_ACCOUNT_KEY` JSON입니다. 그 뒤의 오류(본문 64KB 초과 413, `Content-Type`이 `application/json`이 아니면 415, `Accept`에 `application/json`과 `text/event-stream`이 둘 다 있지 않으면 400)는 MCP SDK의 평문 응답입니다.
- 브라우저에 CORS를 허용하지 않습니다. `GET`/`DELETE /mcp`는 405입니다.
- `tools/call`의 `params._meta["moadm/secrets"]`(이름 → 값)로 받은 비밀값은 도구가 선언한 이름(`tools/list`의 `_meta["moadm/requiredSecrets"]`)만 도구에 전달합니다. 서버는 값을 저장하거나 로그에 쓰지 않습니다. PC 쪽 사용법은 [docs/key-vault.md](docs/key-vault.md)에 있습니다.

## 설문 데이터

`internal/domain/survey/catalog/survey.json`이 질문, 조각, 조합 규칙을 정합니다. 코드는 이 파일의 내용을 모릅니다.

- 지금의 내용은 기획의 미확정 초안(`DOC.true-plan/unconfirmed/survey.md`)입니다. 기획이 바뀌면 이 파일만 고칩니다.
- 서버는 시작할 때 이 파일을 검사합니다. 위반(없는 조각 ID, 중복 ID, 잘못된 `showIf`, 모르는 규칙 타입 등)이 있으면 시작하지 않습니다.
- 조각의 `instruction`은 원격 조회로 사용자의 AI 도구에 그대로 전달됩니다. 이 파일의 변경은 PR 리뷰가 필요합니다.
