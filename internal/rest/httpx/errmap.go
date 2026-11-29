package httpx

import (
	"errors"
	"net/http"

	"github.com/Moadm-harness/BE.moadm/internal/domain/account"
	"github.com/Moadm-harness/BE.moadm/internal/domain/kit"
	"github.com/Moadm-harness/BE.moadm/internal/domain/preset"
	"github.com/Moadm-harness/BE.moadm/internal/domain/purchase"
	"github.com/Moadm-harness/BE.moadm/internal/domain/subscription"
	"github.com/Moadm-harness/BE.moadm/internal/domain/survey"
	"github.com/Moadm-harness/BE.moadm/internal/usecase"
)

var (
	ErrInvalidRequest   = errors.New("invalid request")
	ErrPayloadTooLarge  = errors.New("payload too large")
	ErrWebhookTooLarge  = errors.New("webhook payload too large")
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
	{usecase.ErrForbidden, errorSpec{http.StatusForbidden, "FORBIDDEN", "이 요청을 할 권한이 없습니다."}},
	{usecase.ErrEmailNotVerified, errorSpec{http.StatusForbidden, "EMAIL_NOT_VERIFIED", "이메일 인증이 필요합니다. 메일의 인증 링크를 여십시오."}},
	{kit.ErrNotFound, errorSpec{http.StatusNotFound, "KIT_NOT_FOUND", "Kit을 찾을 수 없습니다."}},
	{account.ErrEmailTaken, errorSpec{http.StatusConflict, "EMAIL_ALREADY_EXISTS", "이미 가입한 이메일입니다."}},
	{kit.ErrLimitExceeded, errorSpec{http.StatusConflict, "KIT_LIMIT_EXCEEDED", "Kit은 계정당 50개까지 저장할 수 있습니다."}},
	{ErrPayloadTooLarge, errorSpec{http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "요청 본문이 64KB보다 큽니다."}},
	{preset.ErrInvalidTitle, errorSpec{http.StatusBadRequest, "INVALID_REQUEST", "제목은 1~100자여야 합니다."}},
	{preset.ErrInvalidDescription, errorSpec{http.StatusBadRequest, "INVALID_REQUEST", "설명은 1~5000자여야 합니다."}},
	{preset.ErrInvalidPrice, errorSpec{http.StatusBadRequest, "INVALID_REQUEST", "가격은 0 또는 980~100000000 사이의 정수여야 합니다."}},
	{preset.ErrInvalidRejectReason, errorSpec{http.StatusBadRequest, "INVALID_REQUEST", "반려 사유는 1~1000자여야 합니다."}},
	{preset.ErrNotOwner, errorSpec{http.StatusForbidden, "FORBIDDEN", "이 프리셋의 판매자만 할 수 있습니다."}},
	{preset.ErrNotFound, errorSpec{http.StatusNotFound, "PRESET_NOT_FOUND", "프리셋을 찾을 수 없습니다."}},
	{preset.ErrVersionNotFound, errorSpec{http.StatusNotFound, "PRESET_VERSION_NOT_FOUND", "프리셋 버전을 찾을 수 없습니다."}},
	{preset.ErrVersionPending, errorSpec{http.StatusConflict, "VERSION_PENDING", "심사를 기다리는 버전이 이미 있습니다."}},
	{preset.ErrVersionNotPending, errorSpec{http.StatusConflict, "VERSION_NOT_PENDING", "심사를 기다리는 버전이 아닙니다."}},
	{preset.ErrFileTooLarge, errorSpec{http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "파일은 50MB 이하여야 합니다."}},
	{preset.ErrInvalidFile, errorSpec{http.StatusUnprocessableEntity, "INVALID_PRESET_FILE", "프리셋 파일이 받을 수 있는 zip 파일이 아닙니다."}},
	{preset.ErrInvalidRepository, errorSpec{http.StatusUnprocessableEntity, "INVALID_REPOSITORY", "저장소 주소는 https://github.com/{owner}/{repo} 형식이어야 하고 ref는 브랜치나 태그 이름이어야 합니다."}},
	{preset.ErrRepositoryNotFound, errorSpec{http.StatusUnprocessableEntity, "INVALID_REPOSITORY", "공개 GitHub 저장소 또는 ref를 찾을 수 없습니다."}},
	{preset.ErrUnsupportedSourceType, errorSpec{http.StatusUnprocessableEntity, "UNSUPPORTED_SOURCE_TYPE", "sourceType은 zip 또는 git이어야 합니다."}},
	{preset.ErrUpstreamFailed, errorSpec{http.StatusBadGateway, "UPSTREAM_ERROR", "GitHub에서 저장소를 받지 못했습니다. 잠시 후에 다시 시도하십시오."}},
	{purchase.ErrInvalidSignature, errorSpec{http.StatusUnauthorized, "INVALID_SIGNATURE", "webhook 서명이 올바르지 않습니다."}},
	{purchase.ErrOwnPreset, errorSpec{http.StatusForbidden, "OWN_PRESET", "자신의 프리셋은 구매할 수 없습니다."}},
	{purchase.ErrAlreadyPurchased, errorSpec{http.StatusConflict, "ALREADY_PURCHASED", "이미 구매한 프리셋입니다."}},
	{purchase.ErrPresetChanged, errorSpec{http.StatusConflict, "PRESET_CHANGED", "구매하는 중에 프리셋 정보가 바뀌었습니다. 다시 확인하고 구매하십시오."}},
	{purchase.ErrPaymentDisabled, errorSpec{http.StatusServiceUnavailable, "PAYMENT_DISABLED", "이 서버에서는 결제 기능을 쓸 수 없습니다."}},
	{purchase.ErrPaymentFailed, errorSpec{http.StatusBadGateway, "PAYMENT_ERROR", "결제를 시작하지 못했습니다. 잠시 후에 다시 시도하십시오."}},
	{ErrWebhookTooLarge, errorSpec{http.StatusRequestEntityTooLarge, "PAYLOAD_TOO_LARGE", "요청 본문이 1MB보다 큽니다."}},
	{ErrRouteNotFound, errorSpec{http.StatusNotFound, "NOT_FOUND", "요청한 경로가 없습니다."}},
	{ErrMethodNotAllowed, errorSpec{http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "이 경로에서 쓸 수 없는 메서드입니다."}},
	{usecase.ErrServiceBusy, errorSpec{http.StatusServiceUnavailable, "SERVICE_BUSY", "요청이 많습니다. 잠시 후에 다시 시도하십시오."}},
	{ErrSubscriptionRequired, errorSpec{http.StatusForbidden, "SUBSCRIPTION_REQUIRED", "SaaS Info를 쓰려면 허용된 구독이 필요합니다."}},
	{ErrSubscriptionCheckUnavailable, errorSpec{http.StatusServiceUnavailable, "SUBSCRIPTION_CHECK_UNAVAILABLE", "구독을 확인할 수 없습니다. 잠시 후에 다시 시도하십시오."}},
	{ErrSaaSInfoDisabled, errorSpec{http.StatusServiceUnavailable, "SAASINFO_DISABLED", "이 서버에서는 SaaS Info를 쓸 수 없습니다."}},
	{subscription.ErrInvalidInterval, errorSpec{http.StatusBadRequest, "INVALID_INTERVAL", "결제 주기는 month 또는 year여야 합니다."}},
	{usecase.ErrInvalidPayload, errorSpec{http.StatusBadRequest, "INVALID_PAYLOAD", "webhook 본문이 올바르지 않습니다."}},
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

// Why: a feature turned off by settings stays off, so a Retry-After would only make clients wait for nothing.
func settingDisabled(err error) bool {
	return errors.Is(err, ErrSaaSInfoDisabled) || errors.Is(err, ErrSubscriptionDisabled) || errors.Is(err, purchase.ErrPaymentDisabled)
}

func retryAfter(err error) string {
	if errors.Is(err, ErrSubscriptionCheckUnavailable) {
		return subscriptionRetryAfterSeconds
	}
	return retryAfterSeconds
}
