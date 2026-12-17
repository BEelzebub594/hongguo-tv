package sdk

import (
	"context"
	"fmt"

	"github.com/beilunyang/openhongguo/internal/protocol"
	"github.com/beilunyang/openhongguo/internal/protocol/sign"
)

// RawSeriesDetail invokes the current series detail endpoint and returns the raw JSON body.
func (c *Client) RawSeriesDetail(ctx context.Context, seriesID string) ([]byte, error) {
	if !validID(seriesID) {
		return nil, fmt.Errorf("invalid series ID %q", seriesID)
	}
	return withFreshDevice(ctx, c, false, func(ctx context.Context) ([]byte, error) {
		p, err := c.ensureSearchGuest(ctx)
		if err != nil {
			return nil, err
		}
		body, err := protocol.SeriesBody(seriesID)
		if err != nil {
			return nil, err
		}
		ticket := c.clock().UnixMilli()
		rawQuery, headers := sign.SignPOST(protocol.PathSeries, protocol.DeviceQueryPairs(c.identity(p)), ticket, p.DeviceID, protocol.VersionName, body, nil)
		raw, _, err := c.doRaw(ctx, "POST", c.apiOrigin+protocol.PathSeries+"?"+rawQuery, anonymousHeaders(c, p, ticket, headers), body)
		if err != nil {
			return nil, err
		}
		return raw, nil
	})
}

// RawSeriesBatch invokes the current batch series detail endpoint and returns the raw JSON body.
func (c *Client) RawSeriesBatch(ctx context.Context, seriesIDs []string) ([]byte, error) {
	if len(seriesIDs) == 0 {
		return nil, fmt.Errorf("no series IDs")
	}
	body, err := protocol.SeriesBatchBody(seriesIDs)
	if err != nil {
		return nil, err
	}
	return withFreshDevice(ctx, c, false, func(ctx context.Context) ([]byte, error) {
		p, err := c.ensureSearchGuest(ctx)
		if err != nil {
			return nil, err
		}
		ticket := c.clock().UnixMilli()
		rawQuery, headers := sign.SignPOST(protocol.PathSeriesBatch, protocol.DeviceQueryPairs(c.identity(p)), ticket, p.DeviceID, protocol.VersionName, body, nil)
		raw, _, err := c.doRaw(ctx, "POST", c.apiOrigin+protocol.PathSeriesBatch+"?"+rawQuery, anonymousHeaders(c, p, ticket, headers), body)
		if err != nil {
			return nil, err
		}
		return raw, nil
	})
}

// RawSeasonsPlan invokes the current season-relation plan feed and returns the raw JSON body.
func (c *Client) RawSeasonsPlan(ctx context.Context, seriesID string) ([]byte, error) {
	if !validID(seriesID) {
		return nil, fmt.Errorf("invalid series ID %q", seriesID)
	}
	return withFreshDevice(ctx, c, false, func(ctx context.Context) ([]byte, error) {
		p, err := c.ensureSearchGuest(ctx)
		if err != nil {
			return nil, err
		}
		ticket := c.clock().UnixMilli()
		rawQuery, headers := sign.SignGET(protocol.SignedSeasonPairs(c.identity(p), seriesID, randomUUID()), ticket, p.DeviceID, protocol.VersionName, nil)
		raw, _, err := c.doRaw(ctx, "GET", c.apiOrigin+protocol.PathPlan+"?"+rawQuery, anonymousHeaders(c, p, ticket, headers), nil)
		if err != nil {
			return nil, err
		}
		return raw, nil
	})
}
