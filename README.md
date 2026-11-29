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
2. `CHANGE_ME_`로 시작하는 값 4개를 바꿉니다. 값이 `CHANGE_ME_`로 시작하면 서버가 시작하지 않습니다.

   ```bash
   openssl rand -base64 48   # MOADM_JWT_SECRET
   openssl rand -base64 48   # MOADM_KEY_ENCRYPTION_SECRET (JWT 비밀값과 다른 값)
   ```

   `MOADM_PADDLE_API_KEY`와 `MOADM_PADDLE_WEBHOOK_SECRET`은 Paddle 대시보드에서 받습니다 (아래 "Paddle 준비").

| 이름 | 기본값 | 규칙 |
|------|--------|------|
| `MOADM_PORT` | `8080` | 1~65535 |
| `MOADM_DB_PATH` | `./data/moadm.db` | 폴더가 없으면 서버가 만듭니다 |
| `MOADM_JWT_SECRET` | 없음 (필수) | 32바이트 이상 |
| `MOADM_KEY_ENCRYPTION_SECRET` | 없음 (필수) | 32바이트 이상, JWT 비밀값과 다른 값 |
| `MOADM_PUBLIC_BASE_URL` | `http://localhost:{MOADM_PORT}` | http(s) URL. 연결 명령어의 주소가 됩니다 |
| `MOADM_CORS_ALLOWED_ORIGINS` | 없음 (CORS 끔) | 쉼표로 나눈 출처 목록. `*`는 쓸 수 없습니다 |
| `MOADM_STORAGE_DIR` | `./data/files` | 프리셋 zip 파일 폴더. 없으면 서버가 만들고, 시작할 때 `tmp/` 폴더를 비웁니다 |
| `MOADM_PADDLE_API_KEY` | 없음 (필수) | Paddle Billing API 키 |
| `MOADM_PADDLE_WEBHOOK_SECRET` | 없음 (필수) | 32바이트 이상. Paddle 알림 대상(notification destination)의 비밀 키 |
| `MOADM_PADDLE_API_BASE` | `https://api.paddle.com` | https URL. sandbox는 `https://sandbox-api.paddle.com`. http는 loopback 호스트만 허용 |

- 실제 환경 변수가 `secret/.env`의 값보다 우선입니다.
- `MOADM_KEY_ENCRYPTION_SECRET`을 바꾸면 저장된 계정의 키를 복호화할 수 없습니다. 사용자는 키 교체(`POST /v1/account/key`)로 새 키를 받아야 합니다.
- Paddle 값 2개가 없으면 마켓플레이스를 쓰지 않아도 서버가 시작하지 않습니다 (빈 webhook 비밀값은 위조된 결제 알림을 허용하기 때문입니다).

### Paddle 준비

1. Paddle 대시보드의 Developer tools > Authentication에서 API 키를 만듭니다 → `MOADM_PADDLE_API_KEY`.
2. Developer tools > Notifications에서 알림 대상을 만듭니다.
   - 주소: `{MOADM_PUBLIC_BASE_URL}/v1/webhooks/paddle`
   - 이벤트: `transaction.completed`, `adjustment.created`, `adjustment.updated`
   - 알림 대상의 비밀 키(`pdl_ntfset_...`) → `MOADM_PADDLE_WEBHOOK_SECRET`
3. Checkout settings에서 Default payment link를 설정하고 승인을 받습니다. 없으면 거래를 만들 수 없습니다.

- 서버는 구매마다 Paddle 거래(`txn_...`)를 만들고 `paddleTransactionId`로 돌려줍니다. FE는 `Paddle.Checkout.open({ transactionId })`로 결제 창을 엽니다.
- Paddle의 KRW 최소 결제 금액은 980원입니다. 1~979원인 프리셋은 Paddle이 거래를 거부할 수 있습니다 (`502 PAYMENT_ERROR`).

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

`cmd/paddlestub`은 Paddle API를 흉내 내는 E2E 전용 서버입니다. loopback 주소에서만 실행됩니다.

```bash
go build -o paddlestub.exe ./cmd/paddlestub
./paddlestub.exe -addr 127.0.0.1:8090                      # MOADM_PADDLE_API_BASE=http://127.0.0.1:8090
MOADM_PADDLE_WEBHOOK_SECRET=... ./paddlestub.exe -sign < event.json   # Paddle-Signature 헤더 값을 출력
```

## 검사

```bash
go build ./...
go vet ./...
go test ./...
golangci-lint run
```

## API

모든 경로의 앞에 `/v1`이 있습니다. 에러 본문은 `{"code", "message", "details"?}`입니다.
요청 본문은 최대 64KB입니다. 예외: 프리셋 제출 2개는 파일 50MB + 1MB, Paddle webhook은 1MB입니다.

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
| GET | /v1/presets | 공개 프리셋 목록 (최신순, `cursor`·`limit` 1~100) | 없음 |
| GET | /v1/presets/{presetId} | 공개 프리셋 상세 | 없음 |
| POST | /v1/presets | 프리셋 등록 + 첫 버전 제출 (multipart: `title`, `description`, `priceKrw`, `sourceType`=`zip`\|`git`, `file` 또는 `repoUrl`·`repoRef`) | JWT |
| PATCH | /v1/presets/{presetId} | 제목·설명·가격·`listed` 수정 (재심사 없음) | JWT (판매자) |
| DELETE | /v1/presets/{presetId} | 프리셋 삭제 (soft delete. 기존 구매자는 계속 다운로드) | JWT (판매자) |
| POST | /v1/presets/{presetId}/versions | 새 버전 제출 (심사 대기 버전은 1개만) | JWT (판매자) |
| GET | /v1/account/presets | 내 프리셋 (최신 버전과 반려 사유 포함) | JWT |
| POST | /v1/presets/{presetId}/purchases | 구매 (0원은 바로 `paid`, 유료는 Paddle 거래와 `pending`) | JWT |
| GET | /v1/account/purchases | 내 구매 목록 | JWT |
| GET | /v1/presets/{presetId}/download | 승인된 최신 zip 다운로드 | JWT (paid 구매자·판매자·운영자) |
| GET | /v1/admin/preset-versions | 심사 목록 (`status`=`pending`(기본)\|`approved`\|`rejected`) | JWT (운영자) |
| GET | /v1/admin/preset-versions/{versionId}/download | 심사용 파일 다운로드 | JWT (운영자) |
| POST | /v1/admin/preset-versions/{versionId}/approve | 승인 | JWT (운영자) |
| POST | /v1/admin/preset-versions/{versionId}/reject | 반려 (`{"reason"}` 1~1000자) | JWT (운영자) |
| POST | /v1/webhooks/paddle | Paddle 결제·환불 알림 | `Paddle-Signature` |
| GET | /healthz | 서버 상태 | 없음 |

### 프리셋 파일 규칙

- zip 파일만 받습니다 (50MB 이하, 항목 1~10,000개). GitHub 저장소는 서버가 등록할 때 archive zip으로 내려받아 같은 규칙으로 검사합니다.
- 거부하는 zip: zip64, 여러 디스크로 나눈 zip, 앞에 데이터를 붙인 zip(자동 압축 해제 형식), 항목 사이에 빈틈이 있는 zip, 위험한 이름(`..` 조각, `/`로 시작, 드라이브 접두사 `C:`, NUL)의 항목.
- 서버는 압축을 풀지 않습니다. symlink 항목은 거부하지 않으므로, 구매자는 신뢰할 수 있는 도구로 압축을 풉니다.

## 설문 데이터

`internal/domain/survey/catalog/survey.json`이 질문, 조각, 조합 규칙을 정합니다. 코드는 이 파일의 내용을 모릅니다.

- 지금의 내용은 기획의 미확정 초안(`DOC.true-plan/unconfirmed/survey.md`)입니다. 기획이 바뀌면 이 파일만 고칩니다.
- 서버는 시작할 때 이 파일을 검사합니다. 위반(없는 조각 ID, 중복 ID, 잘못된 `showIf`, 모르는 규칙 타입 등)이 있으면 시작하지 않습니다.
- 조각의 `instruction`은 원격 조회로 사용자의 AI 도구에 그대로 전달됩니다. 이 파일의 변경은 PR 리뷰가 필요합니다.
