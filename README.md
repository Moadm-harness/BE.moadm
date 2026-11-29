# BE.moadm

나만의 AI Kit 백엔드입니다. 사용자가 설문에 답하면 서버가 조각을 규칙으로 조합해서 AI Kit을 만듭니다.
사용자가 Kit을 저장하면 서버는 연결 명령어를 줍니다. AI 도구는 그 명령어의 계정의 키로 Kit 구성표(JSON)를 받습니다.
AI 프리셋 마켓플레이스도 있습니다. 로그인 사용자가 프리셋(zip 파일 또는 공개 GitHub 저장소)을 등록하면 운영자가 심사합니다.
승인된 프리셋은 공개되고, 구매자는 결제(Paddle) 또는 0원 구매 뒤에 zip 파일을 제한 없이 다운로드합니다.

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

   Paddle 값은 선택입니다. 없어도 서버는 시작하고, Paddle이 필요한 기능만 503입니다 (아래 "Paddle 준비").

| 이름 | 기본값 | 규칙 |
|------|--------|------|
| `MOADM_PORT` | `8080` | 1~65535 |
| `MOADM_DB_PATH` | `./data/moadm.db` | 폴더가 없으면 서버가 만듭니다 |
| `MOADM_JWT_SECRET` | 없음 (필수) | 32바이트 이상 |
| `MOADM_KEY_ENCRYPTION_SECRET` | 없음 (필수) | 32바이트 이상, JWT 비밀값과 다른 값 |
| `MOADM_PUBLIC_BASE_URL` | `http://localhost:{MOADM_PORT}` | http(s) URL. 연결 명령어의 주소가 됩니다 |
| `MOADM_CORS_ALLOWED_ORIGINS` | 없음 (CORS 끔) | 쉼표로 나눈 출처 목록. `*`는 쓸 수 없습니다 |
| `MOADM_FE_BASE_URL` | 없음 (필수) | FE의 http(s) URL. 인증 메일의 링크가 `{MOADM_FE_BASE_URL}/verify-email?token=...`이 됩니다 |
| `MOADM_MAIL_DRIVER` | 없음 (필수) | `resend` 또는 `log`. `log`는 `MOADM_PUBLIC_BASE_URL`이 localhost일 때만 됩니다 (인증 링크가 로그에 남습니다) |
| `MOADM_RESEND_API_KEY`, `MOADM_RESEND_FROM` | 없음 | `MOADM_MAIL_DRIVER=resend`이면 필수. `MOADM_RESEND_FROM`은 Resend에서 인증한 도메인의 주소입니다 (예: `Moadm <no-reply@mail.example.com>`) |
| `MOADM_STORAGE_DIR` | `./data/files` | 프리셋 zip 파일 폴더. 없으면 서버가 만들고, 시작할 때 `tmp/` 폴더를 비웁니다 |
| `MOADM_PADDLE_API_KEY` | 없음 (SaaS Info·결제 끔) | Paddle Billing API 키. 없으면 `/mcp`는 503 `SAASINFO_DISABLED`, 유료 구매와 Paddle webhook은 503 `PAYMENT_DISABLED`입니다 |
| `MOADM_PADDLE_ALLOWED_PRICE_IDS` | 없음 | 쉼표로 나눈 Paddle price id 목록 (SaaS Info용). API key가 있으면 필수입니다 |
| `MOADM_PADDLE_ENV` | `sandbox` | `sandbox` 또는 `production`. 실제 결제에는 `production`을 씁니다 |
| `MOADM_PADDLE_BASE_URL` | `MOADM_PADDLE_ENV`의 Paddle API | 테스트용 주소 (예: `tools/fakepaddle`의 `http://127.0.0.1:8090`). `production`이면 https만 됩니다 |
| `MOADM_PADDLE_WEBHOOK_SECRET` | 없음 (결제 끔) | 값이 있으면 32바이트 이상. Paddle 알림 대상(notification destination)의 비밀 키 |

- 실제 환경 변수가 `secret/.env`의 값보다 우선입니다.
- Railway Free/Hobby 플랜은 밖으로 나가는 SMTP 포트를 막습니다. 메일은 Resend HTTP API로 보냅니다.
- `MOADM_KEY_ENCRYPTION_SECRET`을 바꾸면 저장된 계정의 키를 복호화할 수 없습니다. 사용자는 키 교체(`POST /v1/account/key`)로 새 키를 받아야 합니다.
- 결제는 `MOADM_PADDLE_API_KEY`와 `MOADM_PADDLE_WEBHOOK_SECRET`이 모두 있을 때만 켜집니다. 하나라도 없으면 유료 구매와 Paddle webhook은 503 `PAYMENT_DISABLED`입니다 (설정 상태이므로 `Retry-After`를 보내지 않습니다). 프리셋 등록·심사·조회, 0원 구매, 다운로드는 그대로 동작합니다.
- `MOADM_PADDLE_WEBHOOK_SECRET`이 32바이트보다 짧거나 `CHANGE_ME_`로 시작하면 서버가 시작하지 않습니다 (약한 비밀값은 위조된 결제 알림을 허용하기 때문입니다).
- API key를 설정하면 SaaS Info 규칙에 따라 `MOADM_PADDLE_ALLOWED_PRICE_IDS`도 필요합니다. 마켓플레이스 결제만 쓸 때도 같습니다.

### Paddle 준비

1. Paddle 대시보드의 Developer tools > Authentication에서 API 키를 만듭니다 → `MOADM_PADDLE_API_KEY`.
   - 기본값은 sandbox API입니다. 실제 결제에는 live 키와 `MOADM_PADDLE_ENV=production`을 씁니다.
2. Developer tools > Notifications에서 알림 대상을 만듭니다.
   - 주소: `{MOADM_PUBLIC_BASE_URL}/v1/webhooks/paddle`
   - 이벤트: `transaction.completed`, `adjustment.created`, `adjustment.updated`
   - 알림 대상의 비밀 키(`pdl_ntfset_...`) → `MOADM_PADDLE_WEBHOOK_SECRET`
3. Checkout settings에서 Default payment link를 설정하고 승인을 받습니다. 없으면 거래를 만들 수 없습니다.

- 서버는 구매마다 Paddle 거래(`txn_...`)를 만들고 `paddleTransactionId`로 돌려줍니다. FE는 `Paddle.Checkout.open({ transactionId })`로 결제 창을 엽니다.
- 프리셋 가격은 0원 또는 980원(Paddle의 KRW 최소 결제 금액)~100,000,000원입니다. 1~979원은 등록과 수정에서 400 `INVALID_REQUEST`입니다.

### 운영자 지정

운영자 화면은 없습니다. DB에서 계정의 `is_admin`을 1로 바꿉니다. 바로 적용됩니다 (서버는 요청마다 이 값을 읽습니다).

```bash
sqlite3 ./data/moadm.db "UPDATE accounts SET is_admin = 1 WHERE email = 'admin@example.com';"
```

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

### Paddle 없이 로컬에서 결제 흐름 확인

`tools/fakepaddle`은 Paddle API(구독 조회, 거래 생성)를 흉내 내는 테스트용 서버입니다. loopback 주소에서만 실행됩니다.

```bash
go build -o fakepaddle.exe ./tools/fakepaddle
./fakepaddle.exe -key test-paddle-key                                 # 127.0.0.1:8090 (-addr로 바꿈)
MOADM_PADDLE_WEBHOOK_SECRET=... ./fakepaddle.exe -sign < event.json   # Paddle-Signature 헤더 값을 출력
```

- 서버에는 `MOADM_PADDLE_API_KEY`(`-key`와 같은 값), `MOADM_PADDLE_ALLOWED_PRICE_IDS`(예: `pri_test`), `MOADM_PADDLE_BASE_URL=http://127.0.0.1:8090`, `MOADM_PADDLE_WEBHOOK_SECRET`(32바이트 이상, `-sign`과 같은 값)을 줍니다.
- fakepaddle은 `Authorization`이 `Bearer {-key}`인 `POST /transactions`에 201과 새 `txn_...`을 줍니다.
- `-sign`은 실행한 시각으로 서명합니다. 서버는 5분보다 오래된 서명을 거부합니다.

## 검사

```bash
go build ./...
go vet ./...
go test ./...
golangci-lint run
```

## API

`/mcp`, `/vault/mcp`, `/healthz`를 뺀 모든 경로의 앞에 `/v1`이 있습니다. 에러 본문은 `{"code", "message", "details"?}`입니다.
요청 본문은 최대 64KB입니다. 예외: 프리셋 제출 2개는 파일 50MB + 1MB, Paddle webhook은 1MB입니다.

| Method | Path | 설명 | 인증 |
|--------|------|------|------|
| POST | /v1/auth/signup | 가입. 인증 메일을 보냅니다. 응답의 `verificationEmailSent`가 `false`이면 메일 발송이 실패한 것입니다 (가입은 성공합니다) | 없음 |
| POST | /v1/auth/verify-email | 인증 링크의 토큰으로 이메일 인증. 본문 `{"token"}`. 토큰은 한 번만 쓰고 24시간 뒤 만료됩니다. 잘못된 토큰은 400 `INVALID_VERIFICATION_TOKEN` | 없음 |
| POST | /v1/auth/verify-email/resend | 인증 메일 다시 보내기. 본문 `{"email"}`. 형식이 맞으면 항상 202입니다 (가입 여부로 상태 코드가 달라지지 않습니다). 같은 계정은 60초에 한 번만 보냅니다 | 없음 |
| POST | /v1/auth/login | 로그인 (JWT 발급, 24시간). 이메일 인증 전이고 비밀번호가 맞으면 403 `EMAIL_NOT_VERIFIED` | 없음 |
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
| GET | /v1/presets | 공개 프리셋 목록 (최신순, `cursor`·`limit` 1~100) | 없음 |
| GET | /v1/presets/{presetId} | 공개 프리셋 상세 | 없음 |
| POST | /v1/presets | 프리셋 등록 + 첫 버전 제출 (multipart: `title`, `description`, `priceKrw`(0 또는 980~100000000), `sourceType`=`zip`\|`git`, `file` 또는 `repoUrl`·`repoRef`) | JWT |
| PATCH | /v1/presets/{presetId} | 제목·설명·가격(0 또는 980~100000000)·`listed` 수정 (재심사 없음) | JWT (판매자) |
| DELETE | /v1/presets/{presetId} | 프리셋 삭제 (soft delete. 기존 구매자는 계속 다운로드) | JWT (판매자) |
| POST | /v1/presets/{presetId}/versions | 새 버전 제출 (심사 대기 버전은 1개만) | JWT (판매자) |
| GET | /v1/account/presets | 내 프리셋 (최신 버전과 반려 사유 포함) | JWT |
| POST | /v1/presets/{presetId}/purchases | 구매 (0원은 바로 `paid`, 유료는 Paddle 거래와 `pending`. 결제가 꺼져 있으면 유료는 503 `PAYMENT_DISABLED`) | JWT |
| GET | /v1/account/purchases | 내 구매 목록 | JWT |
| GET | /v1/presets/{presetId}/download | 승인된 최신 zip 다운로드 | JWT (paid 구매자·판매자·운영자) |
| GET | /v1/admin/preset-versions | 심사 목록 (`status`=`pending`(기본)\|`approved`\|`rejected`) | JWT (운영자) |
| GET | /v1/admin/preset-versions/{versionId}/download | 심사용 파일 다운로드 | JWT (운영자) |
| POST | /v1/admin/preset-versions/{versionId}/approve | 승인 | JWT (운영자) |
| POST | /v1/admin/preset-versions/{versionId}/reject | 반려 (`{"reason"}` 1~1000자) | JWT (운영자) |
| POST | /v1/webhooks/paddle | Paddle 결제·환불 알림 (결제가 꺼져 있으면 본문을 읽지 않고 503 `PAYMENT_DISABLED`) | `Paddle-Signature` |
| POST | /mcp | SaaS Info MCP (Streamable HTTP, JSON 응답) | 계정의 키 + 연결된 Paddle 구독 |
| POST | /vault/mcp | Key Vault MCP (Streamable HTTP, stateless, JSON 응답). 도구 `vault_check` | 계정의 키 (`Bearer mk_...`) |
| GET | /healthz | 서버 상태 | 없음 |

### 프리셋 파일 규칙

- zip 파일만 받습니다 (50MB 이하, 항목 1~10,000개). GitHub 저장소는 서버가 등록할 때 archive zip으로 내려받아 같은 규칙으로 검사합니다.
- 거부하는 zip: zip64, 여러 디스크로 나눈 zip, 앞에 데이터를 붙인 zip(자동 압축 해제 형식), 항목 사이에 빈틈이 있는 zip, 위험한 이름(`..` 조각, `/`로 시작, 드라이브 접두사 `C:`, NUL)의 항목.
- 서버는 압축을 풀지 않습니다. symlink 항목은 거부하지 않으므로, 구매자는 신뢰할 수 있는 도구로 압축을 풉니다.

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

`POST /vault/mcp`의 예외:

- 인증 실패는 다른 경로와 같은 401 `INVALID_ACCOUNT_KEY` JSON입니다. 그 뒤의 오류(본문 64KB 초과 413, `Content-Type`이 `application/json`이 아니면 415, `Accept`에 `application/json`과 `text/event-stream`이 둘 다 있지 않으면 400)는 MCP SDK의 평문 응답입니다.
- 브라우저에 CORS를 허용하지 않습니다. `GET`/`DELETE /vault/mcp`는 405입니다.
- `tools/call`의 `params._meta["moadm/secrets"]`(이름 → 값)로 받은 비밀값은 도구가 선언한 이름(`tools/list`의 `_meta["moadm/requiredSecrets"]`)만 도구에 전달합니다. 서버는 값을 저장하거나 로그에 쓰지 않습니다. PC 쪽 사용법은 [docs/key-vault.md](docs/key-vault.md)에 있습니다.

## 설문 데이터

`internal/domain/survey/catalog/survey.json`이 질문, 조각, 조합 규칙을 정합니다. 코드는 이 파일의 내용을 모릅니다.

- 지금의 내용은 기획의 미확정 초안(`DOC.true-plan/unconfirmed/survey.md`)입니다. 기획이 바뀌면 이 파일만 고칩니다.
- 질문은 FE 퀴즈(`tool`, `goal`, `screen`, `level`, `pain`)와 같은 id와 문구입니다. FE 질문이 바뀌면 이 파일도 같이 고치고 `version`을 올립니다. 질문에서 빠진 조각은 지우지 않습니다. 이미 저장된 Kit이 그 조각을 쓰기 때문입니다.
- 서버는 시작할 때 이 파일을 검사합니다. 위반(없는 조각 ID, 중복 ID, 잘못된 `showIf`, 모르는 규칙 타입 등)이 있으면 시작하지 않습니다.
- 조각의 `instruction`은 원격 조회로 사용자의 AI 도구에 그대로 전달됩니다. 이 파일의 변경은 PR 리뷰가 필요합니다.

## Safe Infra MCP (`cmd/safeinfra`)

사용자의 AWS 자원을 MCP로 조회하는 별도 서버입니다. 위의 `cmd/server`와 다른 실행 파일이고, DB 파일과 환경 변수도 다릅니다.
지금은 묶음 1/4입니다: AWS 조회와 크리티컬 작업 차단만 있습니다. GCP 조회, 수정 도구, Paddle 구독 확인은 아직 없습니다 (구독 확인은 항상 허용합니다).

### 설정

이 서버는 env 파일을 읽지 않습니다. 프로세스 환경 변수만 읽습니다. 예시는 `.env.example`의 뒤쪽 구역에 있습니다.

| 이름 | 기본값 | 규칙 |
|------|--------|------|
| `SAFEINFRA_ENV` | `prod` | `dev` 또는 `prod` |
| `ADDR` | `:8080` | 듣는 주소. `cmd/server`와 함께 실행하면 다른 포트로 바꿉니다 (예: `:8081`) |
| `PUBLIC_BASE_URL` | 없음 (필수) | 이 서버의 공개 http(s) URL. MCP resource는 `{PUBLIC_BASE_URL}/mcp`입니다 |
| `FE_BASE_URL` | 없음 (필수) | FE 주소. 로그인 링크와 동의 화면이 이 주소를 가리킵니다. CORS는 이 출처만 허용합니다 |
| `DATABASE_PATH` | `./safeinfra.db` | SQLite 파일. 서버가 시작할 때 마이그레이션을 실행합니다 |
| `JWT_SECRET` | 없음 (필수) | 32바이트 이상 |
| `CREDENTIAL_MASTER_KEY` | 없음 (필수) | 정확히 32바이트의 표준 base64 (`openssl rand -base64 32`) |
| `MAIL_DRIVER` | 없음 (필수) | `smtp`, `resend` 또는 `log`. `log`는 `SAFEINFRA_ENV=dev`일 때만 됩니다 (로그인 토큰이 로그에 남습니다) |
| `SMTP_HOST`, `SMTP_PORT`, `SMTP_FROM` | 없음 | `MAIL_DRIVER=smtp`이면 필수 |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | 없음 | 선택. 설정하면 2개를 함께 설정합니다 |
| `RESEND_API_KEY`, `RESEND_FROM` | 없음 | `MAIL_DRIVER=resend`이면 필수. `RESEND_FROM`은 Resend에서 인증한 도메인의 주소입니다 |

- 필수 값이 없거나 형식이 틀리면 서버가 시작하지 않습니다.
- Railway Free/Hobby 플랜은 밖으로 나가는 SMTP 포트를 막습니다. 이 플랜에서는 `MAIL_DRIVER=resend`를 씁니다 (HTTPS로 보냅니다).
- `CREDENTIAL_MASTER_KEY`를 바꾸면 저장된 AWS 키를 복호화할 수 없습니다. 키 교체 절차는 아직 없습니다. 사용자는 키를 삭제하고 다시 등록해야 합니다.
- 서버 인스턴스는 1개만 실행합니다 (SQLite, 연결 1개).

### 실행

```bash
go run ./cmd/safeinfra
```

Windows에서는 `go build -o safeinfra.exe ./cmd/safeinfra` 후에 실행하는 것을 권장합니다.

### 사용 순서

1. 사용자가 `POST /auth/login-links`에 이메일을 보냅니다. 서버가 로그인 링크(`{FE_BASE_URL}/auth/verify?token=...`)를 메일로 보냅니다. 링크는 15분 동안, 1번만 쓸 수 있습니다. 처음 보는 이메일은 링크를 확인할 때 계정이 생깁니다.
2. FE가 `POST /auth/login-links/verify`로 토큰을 보내고 JWT(15분)와 refresh token(30일, 쓸 때마다 교체)을 받습니다.
3. 사용자가 `POST /cloud-credentials`로 AWS access key를 등록합니다. 서버는 STS로 키를 확인한 뒤에 secret을 AES-256-GCM으로 암호화해서 저장합니다. 응답과 로그에는 secret이 없습니다.
4. MCP 클라이언트가 `{PUBLIC_BASE_URL}/mcp`에 연결합니다. 토큰이 없으면 서버가 401과 OAuth 메타데이터 주소를 줍니다. 클라이언트는 동적 등록(`/oauth/register`), 인가(`/oauth/authorize`, PKCE S256), 토큰 교환(`/oauth/token`)을 합니다. 사용자는 FE 동의 화면(`{FE_BASE_URL}/oauth/consent?request_id=...`)에서 승인합니다.

### API

에러 본문은 `{"code", "message"}`입니다. OAuth endpoint의 에러는 `{"error", "error_description"}`입니다. 요청 본문은 최대 1MB입니다.

| Method | Path | 설명 | 인증 |
|--------|------|------|------|
| POST | /auth/login-links | 로그인 링크 메일 요청 (이메일당 1분에 1번) | 없음 |
| POST | /auth/login-links/verify | 링크 토큰 확인, JWT 발급 | 없음 |
| POST | /auth/refresh | JWT 재발급 | refresh token |
| GET | /cloud-credentials | 내 AWS 키 목록 (마스킹) | JWT |
| POST | /cloud-credentials | AWS 키 등록 | JWT |
| DELETE | /cloud-credentials/{id} | 내 AWS 키 삭제 | JWT |
| GET | /.well-known/oauth-protected-resource | MCP 자원 메타데이터 | 없음 |
| GET | /.well-known/oauth-authorization-server | 인가 서버 메타데이터 | 없음 |
| POST | /oauth/register | 동적 클라이언트 등록 | 없음 |
| GET | /oauth/authorize | 인가 요청 (FE 동의 화면으로 302) | 없음 |
| GET | /oauth/authorize/requests/{id} | 동의 화면용 요청 정보 | JWT |
| POST | /oauth/authorize/requests/{id}/decision | 승인 또는 거부 | JWT |
| POST | /oauth/token | 토큰 교환과 갱신 | 없음 (공개 클라이언트) |
| POST | /mcp | MCP (Streamable HTTP) | OAuth Bearer |

### MCP tool

모든 tool은 `credential_alias`(등록한 키의 별칭)와 `region`(예: `ap-northeast-2`)이 필수입니다.

| 종류 | tool | 동작 |
|------|------|------|
| 조회 | `aws_list_ec2_instances`, `aws_get_ec2_instance` | EC2 인스턴스 목록, 상세 |
| 조회 | `aws_list_s3_buckets`, `aws_get_s3_bucket` | 그 region의 S3 버킷 목록, 상세 |
| 조회 | `aws_list_rds_instances`, `aws_get_rds_instance` | RDS 인스턴스 목록, 상세 |
| 조회 | `aws_list_vpcs`, `aws_get_vpc`, `aws_list_subnets`, `aws_get_subnet`, `aws_list_security_groups`, `aws_get_security_group` | 네트워크 목록, 상세 |
| 크리티컬 | `aws_terminate_ec2_instance`, `aws_delete_s3_bucket`, `aws_delete_rds_instance`, `aws_delete_security_group` | AWS를 호출하지 않습니다. `CRITICAL_OPERATION_BLOCKED` 경고를 주고 감사 로그를 남깁니다 |

- 목록 tool은 `limit`(기본 50, 1~100)과 `cursor`를 받습니다. 결과에 `next_cursor`가 있으면 그 값으로 다시 호출합니다. `items`가 비어 있어도 `next_cursor`가 있으면 계속 호출합니다.
- tool 오류는 HTTP 200 안의 `isError: true` 결과입니다. 내용은 `{"code", "message"}`입니다.

| code | 뜻 |
|------|----|
| `CREDENTIAL_NOT_FOUND` | 그 별칭의 키가 없습니다 (다른 사용자의 별칭도 같습니다) |
| `CREDENTIAL_UNREADABLE` | 저장된 키를 복호화할 수 없습니다 |
| `INVALID_ARGUMENT` | `region`, `limit`, `cursor`, `id`의 형식이 틀립니다 |
| `CRITICAL_OPERATION_BLOCKED` | 크리티컬 tool입니다. 실행하지 않았습니다 |
| `SUBSCRIPTION_REQUIRED` | 구독이 없습니다 (지금은 나오지 않습니다) |
| `AWS_AUTH_FAILED`, `AWS_ACCESS_DENIED`, `AWS_THROTTLED` | AWS가 키, 권한, 호출 수를 거부했습니다 |
| `RESOURCE_NOT_FOUND` | 그 id의 자원이 없습니다 |
| `AWS_ERROR`, `INTERNAL_ERROR` | 그 밖의 AWS 오류 (30초 제한 포함), 서버 내부 오류 |

### 운영 노트

- 등록하는 AWS 키에는 읽기 권한만 주십시오. 필요한 권한: `sts:GetCallerIdentity`, `ec2:DescribeInstances`, `ec2:DescribeVpcs`, `ec2:DescribeSubnets`, `ec2:DescribeSecurityGroups`, `rds:DescribeDBInstances`, `s3:ListAllMyBuckets`.
- 실제 AWS 호출은 자동 테스트에 없습니다. 테스트는 가짜 AWS를 씁니다.
- IP 단위의 요청 제한은 없습니다. 로그인 링크 요청은 이메일당 1분에 1번입니다.
- refresh token을 다시 쓰면 401입니다. 처음 쓴 때부터 30초가 지난 뒤에 다시 쓰면 서버가 그 로그인에서 나온 토큰을 모두 폐기합니다.
- 위 SaaS Info MCP의 DNS rebinding 운영 노트는 이 서버의 `/mcp`에도 적용됩니다.
