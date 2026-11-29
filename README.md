# BE.moadm

나만의 AI Kit 백엔드입니다. 사용자가 설문에 답하면 서버가 조각을 규칙으로 조합해서 AI Kit을 만듭니다.
사용자가 Kit을 저장하면 서버는 연결 명령어를 줍니다. AI 도구는 그 명령어의 계정의 키로 Kit 구성표(JSON)를 받습니다.
Kit 저장, 수정, 연결, 원격 조회는 유효한 Paddle 구독이 있는 계정만 쓸 수 있습니다. 서버는 Paddle webhook으로 구독 상태를 저장합니다.

## 필요한 것

- Go 1.26 이상 (CGO는 필요 없습니다. SQLite 드라이버는 `modernc.org/sqlite`입니다)
- lint: [golangci-lint](https://golangci-lint.run/) v2

## 설정

1. `.env.example`을 `secret/.env`로 복사합니다. `secret/`은 git에 올리지 않습니다.
2. `CHANGE_ME_`로 시작하는 값 6개를 바꿉니다. 값이 `CHANGE_ME_`로 시작하면 서버가 시작하지 않습니다.
   - 비밀값 2개는 무작위 값으로 바꿉니다.

     ```bash
     openssl rand -base64 48   # MOADM_JWT_SECRET
     openssl rand -base64 48   # MOADM_KEY_ENCRYPTION_SECRET (JWT 비밀값과 다른 값)
     ```

   - Paddle 값 4개(API key, webhook 비밀 키, 월 price ID, 연 price ID)는 Paddle 대시보드의 값으로 바꿉니다. Paddle을 호출하지 않는 로컬 개발에서는 테스트 값을 넣어도 서버가 시작합니다 (두 price ID는 서로 달라야 합니다).

| 이름 | 기본값 | 규칙 |
|------|--------|------|
| `MOADM_PORT` | `8080` | 1~65535 |
| `MOADM_DB_PATH` | `./data/moadm.db` | 폴더가 없으면 서버가 만듭니다 |
| `MOADM_JWT_SECRET` | 없음 (필수) | 32바이트 이상 |
| `MOADM_KEY_ENCRYPTION_SECRET` | 없음 (필수) | 32바이트 이상, JWT 비밀값과 다른 값 |
| `MOADM_PUBLIC_BASE_URL` | `http://localhost:{MOADM_PORT}` | http(s) URL. 연결 명령어의 주소가 됩니다 |
| `MOADM_CORS_ALLOWED_ORIGINS` | 없음 (CORS 끔) | 쉼표로 나눈 출처 목록. `*`는 쓸 수 없습니다 |
| `MOADM_PADDLE_API_KEY` | 없음 (필수) | Paddle API key |
| `MOADM_PADDLE_WEBHOOK_SECRET` | 없음 (필수) | Paddle webhook의 비밀 키. webhook 서명 검증에 씁니다 |
| `MOADM_PADDLE_PRICE_ID_MONTHLY` | 없음 (필수) | 월 결제 price ID (`pri_...`) |
| `MOADM_PADDLE_PRICE_ID_YEARLY` | 없음 (필수) | 연 결제 price ID. 월 price ID와 다른 값 |
| `MOADM_PADDLE_API_BASE_URL` | 없음 (Paddle production API) | sandbox는 `https://sandbox-api.paddle.com`. host만 있는 https URL (경로, query, fragment, userinfo 없음). `http`는 localhost와 loopback 주소에만 쓸 수 있습니다 |

- 실제 환경 변수가 `secret/.env`의 값보다 우선입니다.
- `MOADM_KEY_ENCRYPTION_SECRET`을 바꾸면 저장된 계정의 키를 복호화할 수 없습니다. 사용자는 키 교체(`POST /v1/account/key`)로 새 키를 받아야 합니다.
- Paddle 대시보드에서 webhook 주소를 `{서버의 공개 주소}/v1/webhooks/paddle`로 등록하고, 구독 이벤트(`subscription.*`)를 보내게 합니다.
- FE는 Paddle.js checkout의 `customData`에 `{"account_id": "<계정 ID>"}`를 넣습니다. 서버는 webhook의 `custom_data.account_id`로 구독의 계정을 찾습니다. 첫 webhook에 이 값이 없거나 없는 계정이면 구독을 저장하지 않습니다.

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

모든 경로의 앞에 `/v1`이 있습니다. 에러 본문은 `{"code", "message", "details"?}`입니다. 요청 본문은 최대 64KB입니다.

| Method | Path | 설명 | 인증 |
|--------|------|------|------|
| POST | /v1/auth/signup | 가입 | 없음 |
| POST | /v1/auth/login | 로그인 (JWT 발급, 24시간) | 없음 |
| GET | /v1/survey | 설문 정의 | JWT |
| POST | /v1/kits/preview | 답변으로 조합 결과 보기 (저장하지 않음) | JWT |
| POST | /v1/kits | Kit 저장 (계정당 50개) | JWT + 구독 |
| GET | /v1/kits | 내 Kit 목록 (최신순) | JWT |
| GET | /v1/kits/{kitId} | Kit 조회 | JWT (소유자) |
| PUT | /v1/kits/{kitId} | Kit 수정 (이름, 답변) | JWT (소유자) + 구독 |
| DELETE | /v1/kits/{kitId} | Kit 삭제 | JWT (소유자) |
| POST | /v1/kits/{kitId}/connection | 연결 명령어 발급 | JWT (소유자) + 구독 |
| GET | /v1/account/key | 계정의 키 상태 | JWT |
| POST | /v1/account/key | 계정의 키 교체 | JWT |
| DELETE | /v1/account/key | 계정의 키 폐기 | JWT |
| GET | /v1/remote/kits/{kitId} | Kit 구성표 원격 조회 | 계정의 키 (`Bearer mk_...`) + 구독 |
| GET | /v1/plans | 플랜과 Paddle price ID | 없음 |
| GET | /v1/subscription | 내 구독 (없으면 `null`) | JWT |
| POST | /v1/subscription/cancellation | 결제 기간 끝에 취소 예약 | JWT |
| DELETE | /v1/subscription/cancellation | 취소 예약 철회 | JWT |
| PATCH | /v1/subscription | 결제 주기 변경 (`interval`: `month` 또는 `year`) | JWT |
| GET | /v1/entitlements | 쓸 수 있는 제품 목록 (`ai-kit`) | JWT |
| POST | /v1/webhooks/paddle | Paddle webhook 수신 | `Paddle-Signature` |
| GET | /healthz | 서버 상태 | 없음 |

- 구독: 상태가 `active`, `trialing`, `past_due`인 구독이 있어야 합니다. 없으면 403 `SUBSCRIPTION_REQUIRED`입니다. 검사 순서는 인증(401), 구독(403), 요청 내용(400, 404, 409, 413)입니다.
- 비호환 변경: 구독이 없는 기존 계정은 Kit 저장, 수정, 연결, 원격 조회를 쓸 수 없습니다. Kit 조회, 목록, 삭제와 계정의 키 API는 구독 없이 쓸 수 있습니다.
- 결제 직후에는 webhook이 오기 전까지 Kit 저장이 403일 수 있습니다. FE는 `GET /v1/entitlements`를 다시 조회합니다.
- Paddle API 호출이 실패하면 취소, 철회, 주기 변경은 502 `PAYMENT_PROVIDER_ERROR`입니다.

## 설문 데이터

`internal/domain/survey/catalog/survey.json`이 질문, 조각, 조합 규칙을 정합니다. 코드는 이 파일의 내용을 모릅니다.

- 지금의 내용은 기획의 미확정 초안(`DOC.true-plan/unconfirmed/survey.md`)입니다. 기획이 바뀌면 이 파일만 고칩니다.
- 서버는 시작할 때 이 파일을 검사합니다. 위반(없는 조각 ID, 중복 ID, 잘못된 `showIf`, 모르는 규칙 타입 등)이 있으면 시작하지 않습니다.
- 조각의 `instruction`은 원격 조회로 사용자의 AI 도구에 그대로 전달됩니다. 이 파일의 변경은 PR 리뷰가 필요합니다.
