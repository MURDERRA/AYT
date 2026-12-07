package ytapi

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRetryWithBackoff_SuccessOnFirstTry(t *testing.T) {
	ctx := context.Background()
	callCount := 0
	err := retryWithBackoff(ctx, 3, 10*time.Millisecond, func() error {
		callCount++
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if callCount != 1 {
		t.Errorf("expected 1 call, got %d", callCount)
	}
}

func TestRetryWithBackoff_SuccessOnRetry(t *testing.T) {
	ctx := context.Background()
	callCount := 0
	err := retryWithBackoff(ctx, 3, 10*time.Millisecond, func() error {
		callCount++
		if callCount < 2 {
			return errors.New("temporary error")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if callCount != 2 {
		t.Errorf("expected 2 calls, got %d", callCount)
	}
}

func TestRetryWithBackoff_AllAttemptsFail(t *testing.T) {
	ctx := context.Background()
	callCount := 0
	err := retryWithBackoff(ctx, 3, 10*time.Millisecond, func() error {
		callCount++
		return errors.New("persistent error")
	})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if callCount != 3 {
		t.Errorf("expected 3 calls, got %d", callCount)
	}
}

func TestRetryWithBackoff_ContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	callCount := 0
	err := retryWithBackoff(ctx, 3, 10*time.Millisecond, func() error {
		callCount++
		if callCount == 1 {
			cancel()
		}
		return errors.New("error")
	})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", err)
	}
}

func TestRetryWithBackoff_ContextTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	callCount := 0
	err := retryWithBackoff(ctx, 3, 10*time.Millisecond, func() error {
		callCount++
		return errors.New("error")
	})
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Errorf("expected context.DeadlineExceeded or context.Canceled, got %v", err)
	}
}

func TestRetryWithBackoff_ExponentialBackoff(t *testing.T) {
	ctx := context.Background()
	var delays []time.Duration
	start := time.Now()
	err := retryWithBackoff(ctx, 3, 10*time.Millisecond, func() error {
		delays = append(delays, time.Since(start))
		return errors.New("error")
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if len(delays) != 3 {
		t.Errorf("expected 3 attempts, got %d", len(delays))
	}
	// Check approximate backoff: ~0, ~10ms, ~30ms (0 + 10 + 20)
	if delays[1] < 10*time.Millisecond {
		t.Errorf("second attempt should be after ~10ms, got %v", delays[1])
	}
	if delays[2] < 30*time.Millisecond {
		t.Errorf("third attempt should be after ~30ms, got %v", delays[2])
	}
}
