package main

import (
	"context"
	"errors"
	"time"
)

const deviceBindRetryInterval = 2 * time.Second

func waitForDeviceListener(ctx context.Context, interval time.Duration, open func() (*deviceService, error)) (*deviceService, error) {
	timer := time.NewTimer(interval)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			service, err := open()
			if err == nil || !retryableDeviceBind(err) {
				return service, err
			}
			timer.Reset(interval)
		}
	}
}

func startDelayedDeviceListener(ctx context.Context, open func() (*deviceService, error), ready func(*deviceService)) error {
	service, err := waitForDeviceListener(ctx, deviceBindRetryInterval, open)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	if err != nil {
		return err
	}
	if service.discovery != nil {
		defer service.discovery.Shutdown()
	}
	defer ready(nil)
	return service.run(ctx, func(ctx context.Context) error {
		if ctx.Err() == nil {
			ready(service)
		}
		<-ctx.Done()
		return nil
	})
}
