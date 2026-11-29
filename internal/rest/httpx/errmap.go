package httpx

import (
	"errors"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrPayloadTooLarge  = errors.New("payload too large")
	ErrRouteNotFound    = errors.New("route not found")
	ErrMethodNotAllowed = errors.New("method not allowed")
)

const retryAfterSeconds = "5"

type errorSpec struct {
	status  int
	code    string
	message string
}

var internalError = errorSpec{http.StatusInternalServerError, "INTERNAL_ERROR", "서버 내부 오류가 발생했습니다."}

var errorTable = []struct {
	err  error
	spec errorSpec
}{
	{ErrInvalidRequest, errorSpec{http.StatusBadRequest, "INVALID_REQUEST", "요청 형식이 올바르지 않습니다."}},
	{account.ErrInvalidEmail, errorSpec{http.StatusBadRequest, "INVALID_EMAIL", "이메일 형식이 올바르지 않습니다."}},
	{account.ErrInvalidPassword, errorSpec{http.StatusBadRequest, "INVALID_PASSWORD", "비밀번호는 8바이트 이상 72바이트 이하여야 합니다."}},
	{kit.ErrInvalidKitName, errorSpec{http.StatusBadRequest, "INVALID_KIT_NAME", "Kit 이름은 1~50자이고 제어 문자를 쓸 수 없습니다."}},
	{survey.ErrInvalidAnswers, errorSpec{http.StatusBadRequest, "INVALID_ANSWERS", "설문 답변이 올바르지 않습니다."}},
	{usecase.ErrInvalidCredentials, errorSpec{http.StatusUnauthorized, "INVALID_CREDENTIALS", "이메일 또는 비밀번호가 올바르지 않습니다."}},
	{usecase.ErrUnauthorized, errorSpec{http.StatusUnauthorized, "UNAUTHORIZED", "로그인이 필요합니다."}},
	{usecase.ErrInvalidAccountKey, errorSpec{http.StatusUnauthorized, "INVALID_ACCOUNT_KEY", "계정의 키가 올바르지 않습니다."}},
	{usecase.ErrForbidden, errorSpec{http.StatusForbidden, "FORBIDDEN", "이 요청을 할 권한이 없습니다."}},
	{kit.ErrNotFound, errorSpec{http.StatusNotFound, "KIT_NOT_FOUND", "Kit을 찾을 수 없습니다."}},
	{account.ErrEmailTaken, errorSpec{http.StatusConflict, "EMAIL_ALREADY_EXISTS", "이미 가입한 이메일입니다."}},
	{kit.ErrLimitExceeded, errorSpec{http.StatusConflict, "KIT_LIMIT_EXCEEDED", "Kit은 계정당 50개까지 저장할 수 있습니다."}},
	{ErrPayloadTooLarge, errorSpec{http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "요청 본문이 64KB보다 큽니다."}},
	{ErrRouteNotFound, errorSpec{http.StatusNotFound, "NOT_FOUND", "요청한 경로가 없습니다."}},
	{ErrMethodNotAllowed, errorSpec{http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "이 경로에서 쓸 수 없는 메서드입니다."}},
	{usecase.ErrServiceBusy, errorSpec{http.StatusServiceUnavailable, "SERVICE_BUSY", "요청이 많습니다. 잠시 후에 다시 시도하십시오."}},
}

func lookupError(err error) (errorSpec, bool) {
	for _, e := range errorTable {
		if errors.Is(err, e.err) {
			return e.spec, true
		}
	}
	return internalError, false
}
