package langtr

import (
	"context"
	"errors"
	"strconv"
)

type Kind int

const (
	ErrOther Kind = iota
	ErrNetwork
	ErrTimeout
	ErrCanceled
	ErrAuth
	ErrQuota
	ErrRateLimit
	ErrUnsupported
	ErrBadRequest
	ErrEmpty
	ErrEmptyResult
	ErrConfig
)

type Error struct {
	Kind    Kind
	Service string
	Detail  string
	Err     error
}

func (e *Error) Error() string {
	switch e.Kind {
	case ErrNetwork:
		return "连不上翻译服务，检查一下网络"
	case ErrTimeout:
		return "翻译服务没有响应，稍后再试"
	case ErrCanceled:
		return "已取消"
	case ErrAuth:
		return "密钥不对或已失效，去设置里重新填一下"
	case ErrQuota:
		return "翻译额度用完了，换个服务或充值"
	case ErrRateLimit:
		return "请求太频繁，等一会儿再试"
	case ErrUnsupported:
		return "这个语言方向不支持"
	case ErrBadRequest:
		return "翻译请求被服务拒绝了"
	case ErrEmpty:
		return "没有可翻译的文字"
	case ErrEmptyResult:
		return "服务返回了空译文"
	case ErrConfig:
		return "还没配置好翻译服务，去设置里填一下"
	}
	return "翻译失败"
}

func (e *Error) Unwrap() error { return e.Err }

func (e *Error) retryable() bool {
	switch e.Kind {
	case ErrNetwork, ErrRateLimit, ErrOther:
		return true
	}
	return false
}

func retryable(err error) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.retryable()
	}
	return false
}

func IsKind(err error, k Kind) bool {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind == k
	}
	return false
}

func ctxError(service string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Kind: ErrTimeout, Service: service, Err: err}
	}
	return &Error{Kind: ErrCanceled, Service: service, Err: err}
}

func statusError(service string, code int) error {
	kind := ErrOther
	switch {
	case code == 401 || code == 403:
		kind = ErrAuth
	case code == 429:
		kind = ErrRateLimit
	case code == 456:
		kind = ErrQuota
	case code == 400 || code == 422:
		kind = ErrBadRequest
	case code >= 500 && code <= 599:
		kind = ErrNetwork
	}
	return &Error{Kind: kind, Service: service, Detail: strconv.Itoa(code)}
}
