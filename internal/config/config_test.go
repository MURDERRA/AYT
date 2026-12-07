package config

import "testing"

func TestQualityBitrates(t *testing.T) {
	for i, q := range Qualities {
		if q.Bitrate < 0 {
			t.Fatalf("Quality[%d] %s has negative bitrate: %d", i, q.Label, q.Bitrate)
		}
	}
	// Audio-only quality should have a low bitrate
	audioOnly := Qualities[len(Qualities)-1]
	if audioOnly.Bitrate != 160 {
		t.Fatalf("expected audio-only bitrate=160, got %d", audioOnly.Bitrate)
	}
	// 4K should have the highest bitrate
	maxBitrate := Qualities[0].Bitrate
	for _, q := range Qualities {
		if q.Bitrate > maxBitrate {
			maxBitrate = q.Bitrate
		}
	}
	if maxBitrate != 25000 {
		t.Fatalf("expected max bitrate=25000 (4K), got %d", maxBitrate)
	}
}
