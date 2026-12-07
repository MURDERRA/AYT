package userdata

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestFetchOptions_Defaults(t *testing.T) {
	opts := FetchOptions{}
	if opts.maxResultsOrDefault(200) != 200 {
		t.Errorf("maxResultsOrDefault(200) = %d, want 200", opts.maxResultsOrDefault(200))
	}
	if opts.timeoutOrDefault(90*time.Second) != 90*time.Second {
		t.Errorf("timeoutOrDefault(90s) = %v, want 90s", opts.timeoutOrDefault(90*time.Second))
	}
}

func TestFetchOptions_CustomValues(t *testing.T) {
	opts := FetchOptions{
		MaxResults: 50,
		Timeout:    30 * time.Second,
	}
	if opts.maxResultsOrDefault(200) != 50 {
		t.Errorf("maxResultsOrDefault(200) = %d, want 50", opts.maxResultsOrDefault(200))
	}
	if opts.timeoutOrDefault(90*time.Second) != 30*time.Second {
		t.Errorf("timeoutOrDefault(90s) = %v, want 30s", opts.timeoutOrDefault(90*time.Second))
	}
}

// TestFetchOptions_ZeroTimeout tests that zero timeout uses default
func TestFetchOptions_ZeroTimeout(t *testing.T) {
	opts := FetchOptions{
		MaxResults: 50,
		Timeout:    0,
	}
	if opts.timeoutOrDefault(90*time.Second) != 90*time.Second {
		t.Errorf("zero timeout should use default, got %v", opts.timeoutOrDefault(90*time.Second))
	}
}

// TestFetchOptions_ZeroMaxResults tests that zero max results uses default
func TestFetchOptions_ZeroMaxResults(t *testing.T) {
	opts := FetchOptions{
		MaxResults: 0,
		Timeout:    30 * time.Second,
	}
	if opts.maxResultsOrDefault(200) != 200 {
		t.Errorf("zero maxResults should use default, got %d", opts.maxResultsOrDefault(200))
	}
}

func TestFetchHistoryWithOptions_ContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Immediately cancel

	opts := FetchOptions{Browser: "firefox"}
	_, err := FetchHistoryWithOptions(ctx, opts)
	if err == nil {
		t.Error("expected error on cancelled context, got nil")
	}
	// Error is wrapped in search.SearchError which implements Unwrap()
	if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("expected context.Canceled or DeadlineExceeded, got %v", err)
	}
}

func TestFetchWatchLaterWithOptions_ContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	opts := FetchOptions{Browser: "firefox"}
	_, err := FetchWatchLaterWithOptions(ctx, opts)
	if err == nil {
		t.Error("expected error on cancelled context, got nil")
	}
}

func TestFetchLikedVideosWithOptions_ContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	opts := FetchOptions{Browser: "firefox"}
	_, err := FetchLikedVideosWithOptions(ctx, opts)
	if err == nil {
		t.Error("expected error on cancelled context, got nil")
	}
}
