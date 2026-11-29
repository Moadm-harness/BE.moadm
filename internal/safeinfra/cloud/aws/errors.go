package aws

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/smithy-go"

	"github.com/Moadm-harness/BE.moadm/internal/safeinfra/cloud"
)

const maxMessageLength = 1024

var errorCodes = map[string]cloud.ErrorCode{
	"AuthFailure":                 cloud.CodeAuthFailed,
	"InvalidClientTokenId":        cloud.CodeAuthFailed,
	"SignatureDoesNotMatch":       cloud.CodeAuthFailed,
	"InvalidAccessKeyId":          cloud.CodeAuthFailed,
	"UnrecognizedClientException": cloud.CodeAuthFailed,
	"IncompleteSignature":         cloud.CodeAuthFailed,
	"MissingAuthenticationToken":  cloud.CodeAuthFailed,
	"ExpiredToken":                cloud.CodeAuthFailed,

	"UnauthorizedOperation": cloud.CodeAccessDenied,
	"AccessDenied":          cloud.CodeAccessDenied,
	"AccessDeniedException": cloud.CodeAccessDenied,
	"AllAccessDisabled":     cloud.CodeAccessDenied,

	"RequestLimitExceeded":      cloud.CodeThrottled,
	"Throttling":                cloud.CodeThrottled,
	"ThrottlingException":       cloud.CodeThrottled,
	"ThrottledException":        cloud.CodeThrottled,
	"RequestThrottled":          cloud.CodeThrottled,
	"RequestThrottledException": cloud.CodeThrottled,
	"TooManyRequestsException":  cloud.CodeThrottled,
	"SlowDown":                  cloud.CodeThrottled,

	"DBInstanceNotFound": cloud.CodeNotFound,
	"NoSuchBucket":       cloud.CodeNotFound,
	"NotFound":           cloud.CodeNotFound,

	"InvalidPaginationToken": cloud.CodeInvalidArgument,
	"InvalidNextToken":       cloud.CodeInvalidArgument,
}

var fallbackMessages = map[cloud.ErrorCode]string{
	cloud.CodeAuthFailed:      "AWS could not validate the credential",
	cloud.CodeAccessDenied:    "the credential is not allowed to perform this operation",
	cloud.CodeThrottled:       "AWS throttled the request; try again later",
	cloud.CodeNotFound:        "the resource does not exist",
	cloud.CodeInvalidArgument: "the page token is invalid or expired; start again without a cursor",
	cloud.CodeUpstream:        "AWS returned an error",
}

// Why: err.Error() of SDK errors includes the operation and request ID; only ErrorMessage() is returned.
func toCloudError(err error) error {
	if err == nil {
		return nil
	}
	var cerr *cloud.Error
	if errors.As(err, &cerr) {
		return cerr
	}
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code := codeFor(apiErr.ErrorCode())
		var re *awshttp.ResponseError
		if code == cloud.CodeUpstream && errors.As(err, &re) && re.HTTPStatusCode() == http.StatusNotFound {
			code = cloud.CodeNotFound
		}
		msg := clip(strings.TrimSpace(apiErr.ErrorMessage()), maxMessageLength)
		if msg == "" {
			msg = fallbackMessages[code]
		}
		return &cloud.Error{Code: code, Message: msg}
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &cloud.Error{Code: cloud.CodeUpstream, Message: "the AWS request timed out"}
	}
	if errors.Is(err, context.Canceled) {
		return &cloud.Error{Code: cloud.CodeUpstream, Message: "the AWS request was canceled"}
	}
	return &cloud.Error{Code: cloud.CodeUpstream, Message: "the AWS request failed; check the network and try again"}
}

func codeFor(apiCode string) cloud.ErrorCode {
	if c, ok := errorCodes[apiCode]; ok {
		return c
	}
	if strings.HasSuffix(apiCode, ".NotFound") || strings.HasSuffix(apiCode, ".Malformed") {
		return cloud.CodeNotFound
	}
	return cloud.CodeUpstream
}

// Why: AWS names, tags and messages are user-controlled text that reaches the model, so each is capped.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
