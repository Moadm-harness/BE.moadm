package httpx

import (
	"errors"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrPayloadTooLarge  = errors.New("payload too large")
	ErrRouteNotFound    = errors.New("route not found")
	ErrMethodNotAllowed = errors.New("method not allowed")

	ErrSubscriptionRequired         = errors.New("subscription required")
	ErrSubscriptionCheckUnavailable = errors.New("subscription check unavailable")
	ErrSaaSInfoDisabled             = errors.New("saas info disabled")
	ErrSubscriptionDisabled         = errors.New("subscription disabled")
)

const retryAfterSeconds = "5"

// Why: the subscription verifier backs off Paddle for 30s after a failure, so retrying sooner gets the same 503.
const subscriptionRetryAfterSeconds = "60"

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
	{account.ErrInvalidVerificationToken, errorSpec{http.StatusBadRequest, "INVALID_VERIFICATION_TOKEN", "인증 링크가 올바르지 않거나 만료되었습니다."}},
	{kit.ErrInvalidKitName, errorSpec{http.StatusBadRequest, "INVALID_KIT_NAME", "Kit 이름은 1~50자이고 제어 문자를 쓸 수 없습니다."}},
	{survey.ErrInvalidAnswers, errorSpec{http.StatusBadRequest, "INVALID_ANSWERS", "설문 답변이 올바르지 않습니다."}},
	{usecase.ErrInvalidCredentials, errorSpec{http.StatusUnauthorized, "INVALID_CREDENTIALS", "이메일 또는 비밀번호가 올바르지 않습니다."}},
	{usecase.ErrUnauthorized, errorSpec{http.StatusUnauthorized, "UNAUTHORIZED", "로그인이 필요합니다."}},
	{usecase.ErrInvalidAccountKey, errorSpec{http.StatusUnauthorized, "INVALID_ACCOUNT_KEY", "계정의 키가 올바르지 않습니다."}},
	{usecase.ErrEmailNotVerified, errorSpec{http.StatusForbidden, "EMAIL_NOT_VERIFIED", "이메일 인증이 필요합니다. 메일의 인증 링크를 여십시오."}},
	{kit.ErrNotFound, errorSpec{http.StatusNotFound, "KIT_NOT_FOUND", "Kit을 찾을 수 없습니다."}},
	{account.ErrEmailTaken, errorSpec{http.StatusConflict, "EMAIL_ALREADY_EXISTS", "이미 가입한 이메일입니다."}},
	{kit.ErrLimitExceeded, errorSpec{http.StatusConflict, "KIT_LIMIT_EXCEEDED", "Kit은 계정당 50개까지 저장할 수 있습니다."}},
	{ErrPayloadTooLarge, errorSpec{http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "요청 본문이 64KB보다 큽니다."}},
	{ErrRouteNotFound, errorSpec{http.StatusNotFound, "NOT_FOUND", "요청한 경로가 없습니다."}},
	{ErrMethodNotAllowed, errorSpec{http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "이 경로에서 쓸 수 없는 메서드입니다."}},
	{usecase.ErrServiceBusy, errorSpec{http.StatusServiceUnavailable, "SERVICE_BUSY", "요청이 많습니다. 잠시 후에 다시 시도하십시오."}},
	{ErrSubscriptionRequired, errorSpec{http.StatusForbidden, "SUBSCRIPTION_REQUIRED", "SaaS Info를 쓰려면 허용된 구독이 필요합니다."}},
	{ErrSubscriptionCheckUnavailable, errorSpec{http.StatusServiceUnavailable, "SUBSCRIPTION_CHECK_UNAVAILABLE", "구독을 확인할 수 없습니다. 잠시 후에 다시 시도하십시오."}},
	{ErrSaaSInfoDisabled, errorSpec{http.StatusServiceUnavailable, "SAASINFO_DISABLED", "이 서버에서는 SaaS Info를 쓸 수 없습니다."}},
	{subscription.ErrInvalidInterval, errorSpec{http.StatusBadRequest, "INVALID_INTERVAL", "결제 주기는 month 또는 year여야 합니다."}},
	{usecase.ErrInvalidPayload, errorSpec{http.StatusBadRequest, "INVALID_PAYLOAD", "webhook 본문이 올바르지 않습니다."}},
	{usecase.ErrInvalidSignature, errorSpec{http.StatusUnauthorized, "INVALID_SIGNATURE", "webhook 서명이 올바르지 않습니다."}},
	{usecase.ErrSubscriptionRequired, errorSpec{http.StatusForbidden, "SUBSCRIPTION_REQUIRED", "구독이 필요합니다."}},
	{subscription.ErrNotFound, errorSpec{http.StatusNotFound, "SUBSCRIPTION_NOT_FOUND", "유효한 구독이 없습니다."}},
	{subscription.ErrCancellationAlreadyScheduled, errorSpec{http.StatusConflict, "CANCELLATION_ALREADY_SCHEDULED", "구독 취소가 이미 예약되어 있습니다."}},
	{subscription.ErrNoScheduledCancellation, errorSpec{http.StatusConflict, "NO_SCHEDULED_CANCELLATION", "예약된 구독 취소가 없습니다."}},
	{subscription.ErrSameInterval, errorSpec{http.StatusConflict, "SAME_INTERVAL", "지금과 같은 결제 주기입니다."}},
	{subscription.ErrNotChangeable, errorSpec{http.StatusConflict, "SUBSCRIPTION_NOT_CHANGEABLE", "예약된 변경이 있거나 결제가 밀린 구독은 결제 주기를 바꿀 수 없습니다."}},
	{usecase.ErrPaymentProvider, errorSpec{http.StatusBadGateway, "PAYMENT_PROVIDER_ERROR", "결제 서비스 요청이 실패했습니다. 잠시 후에 다시 시도하십시오."}},
	{ErrSubscriptionDisabled, errorSpec{http.StatusServiceUnavailable, "SUBSCRIPTION_DISABLED", "이 서버에서는 구독 기능을 쓸 수 없습니다."}},
}

func lookupError(err error) (errorSpec, bool) {
	for _, e := range errorTable {
		if errors.Is(err, e.err) {
			return e.spec, true
		}
	}
	return internalError, false
}

func retryAfter(err error) string {
	if errors.Is(err, ErrSubscriptionCheckUnavailable) {
		return subscriptionRetryAfterSeconds
	}
	return retryAfterSeconds
}
