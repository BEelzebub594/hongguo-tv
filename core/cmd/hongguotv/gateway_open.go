package main

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/beilunyang/openhongguo/adapters"
	"github.com/beilunyang/openhongguo/sdk"
)

// appDataDir is set in main from the -data-dir flag. The open-gateway keeps
// its anonymous device profile beside the other app data (separate file from
// the legacy MiniReel identities, so both gateways never share a device).
var appDataDir string

var (
	openGatewayMu     sync.Mutex
	openGatewayClient *sdk.Client
	openGatewayDir    string
)

func openGatewayClientFor(dataDir string) (*sdk.Client, error) {
	openGatewayMu.Lock()
	defer openGatewayMu.Unlock()
	if openGatewayClient != nil && openGatewayDir == dataDir {
		return openGatewayClient, nil
	}
	dir := dataDir
	if dir == "" {
		dir = os.TempDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("open gateway data dir: %w", err)
	}
	profile := filepath.Join(dir, "open-gateway-device.json")
	client, err := adapters.NewClient(profile, sdk.Options{RetryAttempts: 2})
	if err != nil {
		return nil, fmt.Errorf("open gateway client: %w", err)
	}
	openGatewayClient, openGatewayDir = client, dataDir
	return client, nil
}

// openGatewaySeriesDetail is the backup gateway for the episode directory.
// It uses the openhongguo protocol stack (independent host/version/signing/
// anonymous device from the App protocol used by passportClient.seriesDirectory).
func openGatewaySeriesDetail(ctx context.Context, seriesID string) (SeriesDetailResult, error) {
	if !validID(seriesID) || seriesID == "0" {
		return SeriesDetailResult{}, errors.New("series_id 无效")
	}
	client, err := openGatewayClientFor(appDataDir)
	if err != nil {
		return SeriesDetailResult{}, err
	}
	series, err := client.GetSeries(ctx, seriesID)
	if err != nil {
		return SeriesDetailResult{}, fmt.Errorf("open gateway detail: %w", err)
	}
	if series == nil || series.ID != seriesID {
		return SeriesDetailResult{}, errors.New("open gateway detail: identity mismatch")
	}
	page, err := client.ListEpisodes(ctx, seriesID, sdk.EpisodeOptions{})
	if err != nil {
		return SeriesDetailResult{}, fmt.Errorf("open gateway episodes: %w", err)
	}
	if page == nil || len(page.Items) == 0 {
		return SeriesDetailResult{}, errors.New("open gateway detail: empty episodes")
	}
	items := make([]sdkEpisode, 0, len(page.Items))
	for _, item := range page.Items {
		items = append(items, sdkEpisode{Number: item.Number, ID: item.ID, Title: item.Title, Playable: item.Playable})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Number < items[j].Number })

	drama := Drama{
		SeriesID:             series.ID,
		Title:                series.Title,
		Cover:                series.CoverURL,
		Intro:                series.Description,
		PlayCount:            series.PlayCount,
		EpisodeCount:         len(items),
		AccessibleEpisodeCnt: len(items),
	}
	seen := make(map[string]bool, len(items))
	for i, item := range items {
		number := item.Number
		if number <= 0 {
			number = i + 1
		}
		// The app expects a contiguous 1-based directory; reject partial lists
		// instead of silently playing the wrong episode.
		if number != i+1 || !validID(item.ID) || item.ID == "0" || seen[item.ID] {
			return SeriesDetailResult{}, errors.New("open gateway detail: incomplete or unordered directory")
		}
		seen[item.ID] = true
		drama.VidList = append(drama.VidList, item.ID)
		title := item.Title
		if title == "" {
			title = fmt.Sprintf("第%d集", number)
		}
		drama.Episodes = append(drama.Episodes, Episode{Index: number, VideoID: item.ID, Title: title, Locked: !item.Playable})
	}
	if !completeSeriesDirectory(drama) {
		return SeriesDetailResult{}, errors.New("open gateway detail: directory rejected")
	}
	drama.Vid = drama.VidList[0]
	return SeriesDetailResult{Drama: drama}, nil
}

// sdkEpisode flattens the SDK model fields used by the directory adapter.
type sdkEpisode struct {
	Number   int
	ID       string
	Title    string
	Playable bool
}

// openGatewayPlaybackOptions is the backup playback gateway. The SDK resolves
// the episode through the current App transport (V5 player endpoint) with its
// own anonymous profile, derives the CENC key locally, and returns options in
// the same shape as the built-in MiniReel sources.
func openGatewayPlaybackOptions(ctx context.Context, vid, codecMode, contentType string) ([]miniReelOption, error) {
	if !miniReelIDRE.MatchString(vid) {
		return nil, errors.New("invalid playback episode")
	}
	if _, err := normalizeMiniReelCodecMode(codecMode); err != nil {
		return nil, err
	}
	client, err := openGatewayClientFor(appDataDir)
	if err != nil {
		return nil, err
	}
	started := time.Now()
	pb, err := client.ResolvePlayback(ctx, vid, sdk.PlaybackOptions{})
	if err != nil && !errors.Is(err, sdk.ErrDRMProtected) {
		return nil, fmt.Errorf("open gateway playback: %w", err)
	}
	if pb == nil {
		return nil, errors.New("open gateway playback: empty model")
	}
	var key []byte
	if pb.Protected {
		contentKey, keyErr := sdk.ContentKey(pb)
		if keyErr != nil {
			return nil, fmt.Errorf("open gateway key: %w", keyErr)
		}
		key, err = hex.DecodeString(strings.TrimSpace(contentKey.Hex))
		if err != nil || len(key) == 0 {
			return nil, errors.New("open gateway key: invalid key material")
		}
	}
	options := make([]miniReelOption, 0, len(pb.Streams))
	for _, stream := range pb.Streams {
		if stream.URL == "" || !strings.HasPrefix(stream.URL, "https://") || stream.HLS || stream.Dash {
			continue
		}
		if miniReelIsByteVC2(stream.Codec) {
			continue
		}
		height := stream.Height
		if height <= 0 {
			if m := miniReelDefinitionRE.FindStringSubmatch(stream.Definition); len(m) > 1 {
				height, _ = strconv.Atoi(m[1])
			}
		}
		if height <= 0 {
			continue
		}
		quality := strconv.Itoa(height) + "P"
		codec := stream.Codec
		if codec == "" {
			codec = "bytevc1"
		}
		options = append(options, miniReelOption{
			URL:      stream.URL,
			Key:      key,
			Codec:    codec,
			Width:    stream.Width,
			Height:   height,
			Quality:  quality,
			Duration: pb.DurationSeconds,
		})
	}
	if len(options) == 0 {
		return nil, errors.New("open gateway playback: no compatible stream")
	}
	log.Printf("[hg-gateway] open backup resolved %s streams=%d protected=%v in %s", vid, len(options), pb.Protected, time.Since(started).Round(time.Millisecond))
	return options, nil
}

// openGatewaySeasonRows maps openhongguo's season relation into the core's
// internal season row shape. Playable seasons get their first episode VID so
// the existing reciprocal/current-season checks work unchanged.
func openGatewaySeasonRows(ctx context.Context, seriesID string) ([]seasonRow, error) {
	client, err := openGatewayClientFor(appDataDir)
	if err != nil {
		return nil, err
	}
	album, err := client.Seasons(ctx, seriesID)
	if err != nil {
		return nil, err
	}
	if album == nil || len(album.Seasons) == 0 {
		return nil, errors.New("open gateway seasons: empty")
	}
	rows := make([]seasonRow, 0, len(album.Seasons))
	seen := make(map[string]bool, len(album.Seasons))
	for _, season := range album.Seasons {
		if !validID(season.SeriesID) || season.SeriesID == "0" || season.Index <= 0 || seen[season.SeriesID] {
			continue
		}
		seen[season.SeriesID] = true
		drama := Drama{
			SeriesID:     season.SeriesID,
			Title:        season.Title,
			Cover:        season.CoverURL,
			EpisodeCount: season.EpisodeCount,
			SeasonIndex:  season.Index,
			MultiSeason:  true,
		}
		if season.EpisodeCount > 0 {
			if page, listErr := client.ListEpisodes(ctx, season.SeriesID, sdk.EpisodeOptions{}); listErr == nil && page != nil && len(page.Items) > 0 {
				episodes := make([]Episode, 0, len(page.Items))
				for _, item := range page.Items {
					if validID(item.ID) && item.ID != "0" {
						episodes = append(episodes, Episode{Index: item.Number, VideoID: item.ID, Title: item.Title, Locked: !item.Playable})
					}
				}
				sort.SliceStable(episodes, func(i, j int) bool { return episodes[i].Index < episodes[j].Index })
				for _, episode := range episodes {
					drama.VidList = append(drama.VidList, episode.VideoID)
				}
				if len(drama.VidList) > 0 {
					drama.Vid = drama.VidList[0]
				}
				drama.Episodes = episodes
				if len(episodes) > 0 {
					drama.EpisodeCount = len(episodes)
					drama.AccessibleEpisodeCnt = len(episodes)
				}
			}
		}
		rows = append(rows, seasonRow{Drama: drama})
	}
	if len(rows) == 0 {
		return nil, errors.New("open gateway seasons: no valid rows")
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].SeasonIndex < rows[j].SeasonIndex })
	return rows, nil
}

// openGatewaySeriesSeasons is the backup for /api/v1/series/seasons.
func openGatewaySeriesSeasons(ctx context.Context, seriesID string) (SeriesSeasonsResult, error) {
	rows, err := openGatewaySeasonRows(ctx, seriesID)
	if err != nil {
		return SeriesSeasonsResult{}, err
	}
	out := SeriesSeasonsResult{Items: make([]SeriesSeason, 0, len(rows)), Source: "open-gateway"}
	for _, row := range rows {
		drama := row.Drama
		playable := validID(drama.Vid) && drama.Vid != "0" && drama.EpisodeCount > 0
		item := SeriesSeason{Drama: drama, Label: fmt.Sprintf("第%d季", drama.SeasonIndex), Playable: playable}
		if !playable {
			item.Upcoming = true
			item.Vid = ""
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}
