package search

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSearchError_Error(t *testing.T) {
	err := &SearchError{
		Op:    "search",
		Query: "test query",
		Err:   errors.New("some error"),
	}
	expected := "search: search \"test query\": some error"
	if err.Error() != expected {
		t.Errorf("Error() = %q, want %q", err.Error(), expected)
	}
}

func TestSearchError_Unwrap(t *testing.T) {
	baseErr := errors.New("base error")
	err := &SearchError{
		Op:  "search",
		Err: baseErr,
	}
	if !errors.Is(err, baseErr) {
		t.Error("Unwrap() should return base error")
	}
}

func TestSearchError_Is(t *testing.T) {
	err1 := &SearchError{Op: "search"}
	err2 := &SearchError{Op: "stream"}
	if !errors.Is(err1, err2) {
		t.Error("Is() should return true for same error type")
	}
}

func TestIsRetriableError(t *testing.T) {
	tests := []struct {
		err  error
		want bool
		desc string
	}{
		{nil, false, "nil error"},
		{errors.New("timeout"), true, "timeout"},
		{errors.New("connection refused"), true, "connection"},
		{errors.New("network error"), true, "network"},
		{errors.New("rate limit exceeded"), true, "rate limit"},
		{errors.New("HTTP 429"), true, "429"},
		{errors.New("503 service unavailable"), true, "503"},
		{errors.New("502 bad gateway"), true, "502"},
		{errors.New("504 gateway timeout"), true, "504"},
		{errors.New("video unavailable"), false, "non-retriable"},
		{errors.New("private video"), false, "private"},
		{errors.New("geo blocked"), false, "geo"},
	}
	for _, tt := range tests {
		got := isRetriableError(tt.err)
		if got != tt.want {
			t.Errorf("isRetriableError(%q) = %v, want %v (%s)", tt.err, got, tt.want, tt.desc)
		}
	}
}

func TestSearchContextCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Nanosecond)
	cancel() // Immediately cancel

	// Search with cancelled context should return context canceled error
	_, err := Search(ctx, "test", 10, "", "")
	var se *SearchError
	if !errors.As(err, &se) {
		t.Fatalf("expected SearchError, got %T: %v", err, err)
	}
	// Context can be cancelled either at start (cmd.Start fails) or during streaming
	if !errors.Is(se.Err, ErrContextCanceled) && !errors.Is(se.Err, context.DeadlineExceeded) {
		t.Errorf("expected ErrContextCanceled or context.DeadlineExceeded, got %v", se.Err)
	}
	if se.Retriable {
		t.Error("context canceled should not be retriable")
	}
}

func TestSearchErrorRetriableFlag(t *testing.T) {
	// Test that SearchError preserves Retriable flag
	se := &SearchError{
		Op:        "test",
		Err:       errors.New("timeout"),
		Retriable: true,
	}
	if !se.Retriable {
		t.Error("Retriable should be true")
	}
}

func TestErrNoResults(t *testing.T) {
	err := ErrNoResults
	if err == nil {
		t.Error("ErrNoResults should not be nil")
	}
	if err.Error() != "no results" {
		t.Errorf("ErrNoResults error message = %q, want \"no results\"", err.Error())
	}
}

func TestErrContextCanceled(t *testing.T) {
	err := ErrContextCanceled
	if err == nil {
		t.Error("ErrContextCanceled should not be nil")
	}
	if err.Error() != "context canceled" {
		t.Errorf("ErrContextCanceled error message = %q, want \"context canceled\"", err.Error())
	}
}

// TestResultViewCountStr tests the ViewCountStr formatting
func TestResultViewCountStr(t *testing.T) {
	tests := []struct {
		count int64
		want  string
	}{
		{0, "0 просм."},
		{999, "999 просм."},
		{1_000, "1.0K просм."},
		{1_500, "1.5K просм."},
		{1_000_000, "1.0M просм."},
		{2_500_000, "2.5M просм."},
		{1_000_000_000, "1.0B просм."},
	}
	for _, tt := range tests {
		r := Result{ViewCount: tt.count}
		got := r.ViewCountStr()
		if got != tt.want {
			t.Errorf("ViewCountStr(%d) = %q, want %q", tt.count, got, tt.want)
		}
	}
}

// TestResultDurationStr tests the DurationStr formatting
func TestResultDurationStr(t *testing.T) {
	tests := []struct {
		duration int
		want     string
	}{
		{0, "live"},
		{30, "0:30"},
		{90, "1:30"},
		{3661, "1:01:01"},
		{7200, "2:00:00"},
	}
	for _, tt := range tests {
		r := Result{Duration: tt.duration}
		got := r.DurationStr()
		if got != tt.want {
			t.Errorf("DurationStr(%d) = %q, want %q", tt.duration, got, tt.want)
		}
	}
}
