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
| `MOADM_PADDLE_API_KEY` | 없음 (SaaS Info 끔) | 값이 있으면 `/mcp`를 켭니다. 없으면 `/mcp`는 503 `SAASINFO_DISABLED`입니다 |
| `MOADM_PADDLE_ALLOWED_PRICE_IDS` | 없음 | 쉼표로 나눈 Paddle price id 목록. API key가 있으면 필수입니다 |
| `MOADM_PADDLE_ENV` | `sandbox` | `sandbox` 또는 `production` |
| `MOADM_PADDLE_BASE_URL` | `MOADM_PADDLE_ENV`의 Paddle API | 테스트용 주소. `production`이면 https만 됩니다 |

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

`/mcp`와 `/healthz`를 뺀 모든 경로의 앞에 `/v1`이 있습니다. 에러 본문은 `{"code", "message", "details"?}`입니다. 요청 본문은 최대 64KB입니다.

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
| POST | /mcp | SaaS Info MCP (Streamable HTTP, JSON 응답) | 계정의 키 + 연결된 Paddle 구독 |
| GET | /healthz | 서버 상태 | 없음 |

## SaaS Info MCP (`/mcp`)

클라우드/SaaS provider의 장단점, 특징, 커뮤니티 리뷰를 MCP tool 4개(`list_providers`, `get_provider`, `compare_providers`, `search_reviews`)로 줍니다.
데이터는 `internal/saasinfo/seed/data/*.json`입니다. 서버는 시작할 때 이 파일을 검사하고 DB의 SaaS Info 행을 바꿉니다. 검사에 실패하면 서버가 시작하지 않습니다.

사용 순서:

1. `secret/.env`에 `MOADM_PADDLE_*` 값을 넣고 서버를 시작합니다.
2. 사용자는 가입, 로그인 후에 `POST /v1/account/key`로 계정의 키를 받습니다.
3. 운영자는 그 계정을 Paddle 구독에 연결합니다. CLI는 서버와 같은 `MOADM_DB_PATH`(`secret/.env`도 읽음)를 씁니다.

   ```bash
   go run ./cmd/subscription link --email user@example.com --subscription sub_01abc...
   go run ./cmd/subscription list
   go run ./cmd/subscription unlink --email user@example.com
   ```

   - `--subscription` 값은 `sub_` 뒤에 소문자·숫자 1~64자여야 합니다 (예: `sub_01abc`).
   - 종료 코드: `0` 성공, `1` 실패(계정 없음, DB 오류 등), `2` 사용법 또는 형식 오류.

4. MCP 클라이언트는 `POST {MOADM_PUBLIC_BASE_URL}/mcp`에 아래 헤더를 보냅니다. 서버는 세션을 만들지 않습니다(stateless). 응답은 JSON입니다.

   ```text
   Authorization: Bearer mk_...
   Content-Type: application/json
   Accept: application/json, text/event-stream
   ```

| 상태 | code | 뜻 |
|------|------|----|
| 401 | `INVALID_ACCOUNT_KEY` | 계정의 키가 없거나 올바르지 않습니다 |
| 403 | `SUBSCRIPTION_REQUIRED` | 연결된 구독이 없거나, 구독 상태(`active`·`trialing` 외)나 price가 허용되지 않습니다 |
| 413 | `PAYLOAD_TOO_LARGE` | 요청 본문이 64KB보다 큽니다. 선언된 크기가 크면 인증 전에 거부합니다 |
| 405 | - | `GET /mcp`는 쓸 수 없습니다 (MCP SDK의 평문 응답) |
| 503 | `SUBSCRIPTION_CHECK_UNAVAILABLE` | Paddle을 확인할 수 없습니다 (`Retry-After: 60`) |
| 503 | `SAASINFO_DISABLED` | `MOADM_PADDLE_API_KEY`가 없습니다. 설정 상태이므로 `Retry-After`를 보내지 않습니다 |

- tool 입력이 틀리면 HTTP 200 안에 `isError: true` 결과가 옵니다. 인자 타입이 schema와 다르면 JSON-RPC 오류(-32602)가 옵니다.

- 구독 판정은 5분 동안 캐시합니다. Paddle이 실패하면 1시간 안의 판정을 다시 씁니다.
- 로컬 테스트에는 가짜 Paddle을 씁니다: `go run ./tools/fakepaddle -key test -sub sub_test=active:pri_test`, 그 뒤 `MOADM_PADDLE_BASE_URL=http://127.0.0.1:8090`.
- 운영 노트: MCP SDK는 loopback 주소(127.0.0.1, [::1])로 들어온 `/mcp` 요청의 `Host`가 localhost가 아니면 403을 줍니다 (DNS rebinding 보호). 같은 호스트의 리버스 프록시가 `Host`를 그대로 전달하면 `/mcp`가 403이 됩니다. 프록시가 `Host`를 `localhost`로 바꾸거나, loopback이 아닌 주소로 서버에 접속하게 하십시오.

### 시드 데이터 갱신

1. `internal/saasinfo/seed/data/{provider id}.json`을 고칩니다. 파일 1개가 provider 1개입니다.
2. 품질 검사를 실행합니다: `go test ./internal/saasinfo/seed/` (리뷰 8~10개, 게시일, 출처 host, 한국어 요약 등).
3. 서버를 다시 시작합니다. 서버는 시작할 때 SaaS Info 행을 한 트랜잭션으로 모두 바꿉니다. 계정, Kit, 구독 연결은 바뀌지 않습니다.

- `.gitignore`의 `data/` 규칙에는 `internal/saasinfo/seed/data/` 예외가 있습니다. 새 시드 파일도 git이 추적합니다.

## 설문 데이터

`internal/domain/survey/catalog/survey.json`이 질문, 조각, 조합 규칙을 정합니다. 코드는 이 파일의 내용을 모릅니다.

- 지금의 내용은 기획의 미확정 초안(`DOC.true-plan/unconfirmed/survey.md`)입니다. 기획이 바뀌면 이 파일만 고칩니다.
- 서버는 시작할 때 이 파일을 검사합니다. 위반(없는 조각 ID, 중복 ID, 잘못된 `showIf`, 모르는 규칙 타입 등)이 있으면 시작하지 않습니다.
- 조각의 `instruction`은 원격 조회로 사용자의 AI 도구에 그대로 전달됩니다. 이 파일의 변경은 PR 리뷰가 필요합니다.
