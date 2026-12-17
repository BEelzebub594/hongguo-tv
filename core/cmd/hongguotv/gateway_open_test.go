package main

import (
	"context"
	"errors"
	"testing"
)

// The backup gateway is called only after every built-in source failed, and its
// options are returned unchanged to the shared quality/decrypt pipeline.
func TestSourceSequenceFallsBackToOpenGateway(t *testing.T) {
	called := 0
	sources := miniReelPlaybackSources{
		tabEndpoint:       "",
		legacyEndpoints:   nil,
		singleEndpoint:    "",
		register:          nil,
		registerSingle:    nil,
		registeredSingle:  nil,
		mobileV5:          nil,
		memory:            nil,
		openGateway: func(ctx context.Context, vid, codecMode, contentType string) ([]miniReelOption, error) {
			called++
			if vid != "7570957250957691928" {
				t.Fatalf("unexpected vid %q", vid)
			}
			return []miniReelOption{{URL: "https://example.invalid/a.mp4", Key: make([]byte, 16), Codec: "bytevc1", Width: 720, Height: 720, Quality: "720P"}}, nil
		},
	}
	sequence := newMiniReelSourceSequence(sources, "7570957250957691928", "default", "1004", "")
	options, err := sequence.next(context.Background())
	if err != nil {
		t.Fatalf("next: %v", err)
	}
	if called != 1 {
		t.Fatalf("open gateway called %d times, want 1", called)
	}
	if len(options) != 1 || options[0].Quality != "720P" || options[0].Key == nil {
		t.Fatalf("unexpected options: %+v", options)
	}

	// A failing backup returns an error instead of a nil success.
	sequence = newMiniReelSourceSequence(miniReelPlaybackSources{
		openGateway: func(context.Context, string, string, string) ([]miniReelOption, error) {
			return nil, errors.New("backup down")
		},
	}, "7570957250957691928", "default", "1004", "")
	if _, err := sequence.next(context.Background()); err == nil {
		t.Fatal("expected error when backup gateway fails")
	}
}
