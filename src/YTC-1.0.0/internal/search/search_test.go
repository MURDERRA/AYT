package search

import (
	"strings"
	"testing"
)

func TestIsBotCheckError(t *testing.T) {
	tests := []struct {
		stderr string
		want   bool
	}{
		{"ERROR: [youtube] dQw4w9WgXcQ: The page needs to be reloaded.", true},
		{"ERROR: Sign in to confirm you're not a bot", true},
		{"Sign in to confirm you're not a bot. See https://...", true},
		{"ERROR: [youtube] xyz: Requested format is not available.", false},
		{"ERROR: [youtube] xyz: Video unavailable.", false},
		{"", false},
		{"WARNING: something else\nERROR: [youtube] abc: HTTP Error 403", false},
	}
	for _, tt := range tests {
		if got := IsBotCheckError(tt.stderr); got != tt.want {
			t.Errorf("IsBotCheckError(%q) = %v, want %v", tt.stderr, got, tt.want)
		}
	}
}

func TestFirstLine(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"\n\n  \n", ""},
		{"hello", "hello"},
		{"\nERROR: something\nmore", "ERROR: something"},
		{longLine(300), longLine(200) + "…"},
	}
	for _, tt := range tests {
		if got := firstLine(tt.in); got != tt.want {
			t.Errorf("firstLine(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func longLine(n int) string {
	s := make([]byte, n)
	for i := range s {
		s[i] = 'a'
	}
	return string(s)
}

func TestStreamFormats(t *testing.T) {
	video := streamFormats(false)
	if len(video) < 2 {
		t.Fatalf("video formats: ожидалось минимум 2 варианта, got %v", video)
	}
	if video[0] != "bestvideo[ext=mp4]+bestaudio[ext=m4a]/best[ext=mp4]/best" {
		t.Errorf("первый video-формат = %q, want основной DASH-формат", video[0])
	}
	// Последний fallback — универсальный best.
	if video[len(video)-1] == "" {
		t.Errorf("последний video-формат пустой")
	}

	audio := streamFormats(true)
	if len(audio) < 2 {
		t.Fatalf("audio formats: ожидалось минимум 2 варианта, got %v", audio)
	}
	for _, f := range audio {
		if f == "bestvideo[ext=mp4]+bestaudio[ext=m4a]/best[ext=mp4]/best" {
			t.Errorf("audio-режим не должен содержать video-формат: %v", audio)
		}
	}
}

func TestStreamFallbackClients(t *testing.T) {
	if len(streamFallbackClients) < 2 {
		t.Fatalf("ожидался хотя бы один fallback-клиент, got %v", streamFallbackClients)
	}
	if streamFallbackClients[0] != "" {
		t.Errorf("первый клиент должен быть дефолтным (пустая строка), got %q", streamFallbackClients[0])
	}
}

func TestBuildStreamArgs(t *testing.T) {
	// Дефолтный клиент: без --extractor-args
	args := buildStreamArgs("https://youtu.be/abc", "best", "", "firefox", "")
	joined := strings.Join(args, " ")
	if !contains(args, "-g") || !contains(args, "-f") {
		t.Errorf("args должны содержать -g и -f: %v", args)
	}
	if strings.Contains(joined, "extractor-args") {
		t.Errorf("дефолтный клиент не должен добавлять extractor-args: %v", args)
	}
	if !strings.Contains(joined, "--cookies-from-browser firefox") {
		t.Errorf("должен быть --cookies-from-browser firefox: %v", args)
	}
	if args[len(args)-1] != "https://youtu.be/abc" {
		t.Errorf("URL должен быть последним аргументом: %v", args)
	}

	// Fallback-клиент: добавляется extractor-args
	args = buildStreamArgs("https://youtu.be/abc", "best", "/tmp/c.txt", "", "tv,android_vr")
	joined = strings.Join(args, " ")
	if !strings.Contains(joined, "--extractor-args youtube:player_client=tv,android_vr") {
		t.Errorf("fallback-клиент должен добавить extractor-args: %v", args)
	}
	if !strings.Contains(joined, "--cookies /tmp/c.txt") {
		t.Errorf("должен быть --cookies /tmp/c.txt: %v", args)
	}
	if strings.Contains(joined, "cookies-from-browser") {
		t.Errorf("без browser не должно быть cookies-from-browser: %v", args)
	}
}

func contains(args []string, v string) bool {
	for _, a := range args {
		if a == v {
			return true
		}
	}
	return false
}
