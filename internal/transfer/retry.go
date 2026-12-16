package transfer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const maxHTTPAttempts = 3
const maxRetryDelay = 2 * time.Second

// DoWithRetry retries safe GET requests after transient request failures or
// HTTP 408, 429, and 5xx responses. The caller owns the returned response.
// Other status codes and malformed successful responses are never retried.
func DoWithRetry(ctx context.Context, client *http.Client, req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet {
		return nil, errors.New("retry helper only supports GET requests")
	}
	if client == nil {
		return nil, errors.New("HTTP client is required")
	}
	for attempt := 0; attempt < maxHTTPAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		resp, err := client.Do(req.Clone(ctx))
		if ctx.Err() != nil {
			if resp != nil {
				_ = resp.Body.Close()
			}
			return nil, ctx.Err()
		}
		if err == nil && !retryableStatus(resp.StatusCode) {
			return resp, nil
		}
		if err != nil && resp != nil {
			_ = resp.Body.Close()
			resp = nil
		}
		if err != nil && !retryableNetworkError(err) {
			return nil, err
		}
		if attempt == maxHTTPAttempts-1 {
			if err != nil {
				return nil, fmt.Errorf("HTTP request failed after %d attempts: %w", maxHTTPAttempts, err)
			}
			return resp, nil
		}
		delay := retryDelay(attempt, resp)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if err := waitRetry(ctx, delay); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("HTTP retry loop ended unexpectedly")
}

func retryableStatus(status int) bool {
	return status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status >= 500 && status <= 599
}

func retryableNetworkError(err error) bool {
	if errors.Is(err, context.Canceled) {
		return false
	}
	var networkError net.Error
	return errors.As(err, &networkError) && (networkError.Timeout() || networkError.Temporary())
}

func retryableBodyError(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || retryableNetworkError(err)
}

func retryDelay(attempt int, resp *http.Response) time.Duration {
	defaultDelay := time.Duration(100<<attempt) * time.Millisecond
	if resp == nil {
		return defaultDelay
	}
	value := strings.TrimSpace(resp.Header.Get("Retry-After"))
	if value == "" {
		return defaultDelay
	}
	var delay time.Duration
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 {
		if seconds > int64(maxRetryDelay/time.Second) {
			return maxRetryDelay
		}
		delay = time.Duration(seconds) * time.Second
	} else if date, err := http.ParseTime(value); err == nil {
		delay = time.Until(date)
	} else {
		return defaultDelay
	}
	if delay < 0 {
		return 0
	}
	if delay > maxRetryDelay {
		return maxRetryDelay
	}
	return delay
}

func waitRetry(ctx context.Context, delay time.Duration) error {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}
