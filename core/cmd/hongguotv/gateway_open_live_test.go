package main

import (
	"context"
	"os"
	"testing"
	"time"
)

// Opt-in live check for the backup openhongguo gateway (detail + playback).
// Never logs signed URLs or keys.
func TestOpenGatewayLiveDetailAndPlayback(t *testing.T) {
	if os.Getenv("HONGGUO_LIVE_OPEN_GATEWAY") != "1" {
		t.Skip("live open gateway verification is opt-in")
	}
	dir := t.TempDir()
	prev := appDataDir
	appDataDir = dir
	defer func() { appDataDir = prev }()

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	detail, err := openGatewaySeriesDetail(ctx, "7570951847943359513")
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if detail.EpisodeCount != len(detail.VidList) || len(detail.VidList) == 0 {
		t.Fatalf("unexpected directory size: count=%d vids=%d", detail.EpisodeCount, len(detail.VidList))
	}
	options, err := openGatewayPlaybackOptions(ctx, detail.VidList[0], "default", "1004")
	if err != nil {
		t.Fatalf("playback: %v", err)
	}
	if len(options) == 0 {
		t.Fatal("no playback options")
	}
	if options[0].Key == nil || len(options[0].Key) == 0 {
		t.Fatal("missing content key on protected sample")
	}
	for _, option := range options {
		if option.URL == "" || option.Quality == "" || option.Height <= 0 {
			t.Fatalf("incomplete option: %+v", struct{ Q string; H int }{option.Quality, option.Height})
		}
	}
	t.Logf("backup gateway ok: episodes=%d streams=%d", len(detail.VidList), len(options))
}
