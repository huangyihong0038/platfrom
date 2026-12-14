// This file implements retry classification and exponential backoff.

package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"mainplatform/module/llmprovider/internal/engine/model"
)

type ExponentialRetryPolicy struct {
	maxRetries int
	initial    time.Duration
	maximum    time.Duration
}

func DefaultRetryPolicy() ExponentialRetryPolicy {
	return ExponentialRetryPolicy{maxRetries: 2, initial: 500 * time.Millisecond, maximum: 5 * time.Second}
}

func NewExponentialRetryPolicy(maxRetries int, initial, maximum time.Duration) (ExponentialRetryPolicy, error) {
	if maxRetries < 0 || initial < 0 || maximum < initial {
		return ExponentialRetryPolicy{}, fmt.Errorf("invalid LLM retry count or backoff bounds")
	}
	return ExponentialRetryPolicy{maxRetries: maxRetries, initial: initial, maximum: maximum}, nil
}

func (p ExponentialRetryPolicy) ShouldRetry(err error, attempt int) bool {
	
	if err == nil || attempt < 1 || attempt > p.maxRetries ||
		errors.Is(err, context.Canceled) || errors.Is(err, model.ErrQuotaUnavailable) {
		return false
	}

	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && (dnsErr.IsTemporary || dnsErr.IsNotFound) {
    	return true
	}
	
	var upstream *model.APIError
	if errors.As(err, &upstream) {
		status := upstream.StatusCode
		return status == http.StatusTooManyRequests || status == http.StatusRequestTimeout ||
			(status >= 500 && status < 600)
	}
	var timeout interface{ Timeout() bool }
	return errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout())
}

func (p ExponentialRetryPolicy) Backoff(attempt int) time.Duration {
	delay := p.initial
	if delay == 0 || attempt < 1 {
		return 0
	}
	for i := 1; i < attempt && delay < p.maximum; i++ {
		if delay > p.maximum/2 {
			return p.maximum
		}
		delay *= 2
	}
	return delay
}
