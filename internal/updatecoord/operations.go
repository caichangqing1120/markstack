package updatecoord

import (
	"context"
	"time"

	"markstack/internal/updater"
)

// StartCheck begins a Check operation unless closed or busy. It cancels any
// pending refresh and discards the previous offer and prepared package.
func (c *Controller) StartCheck(service Service, options CheckOptions) bool {
	if service == nil || options.Delivery.Post == nil {
		return false
	}
	c.mu.Lock()
	if c.closed || c.busyLocked() {
		c.mu.Unlock()
		return false
	}
	refreshCancel := c.refreshCancel
	c.refreshCancel = nil
	prepared := c.prepared
	c.prepared = nil
	c.offer = nil
	c.err = nil
	c.progress = updater.Progress{}
	c.phase = Checking
	c.automatic = options.Automatic
	c.prompt = false
	c.checkGen++
	gen := c.checkGen
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	state := c.snapshotLocked()
	apply := c.apply
	c.mu.Unlock()
	if refreshCancel != nil {
		refreshCancel()
	}
	if prepared != nil {
		prepared.Close()
	}
	if apply != nil {
		apply(state)
	}
	go func() {
		offer, err := service.Check(ctx)
		options.Delivery.Post(func() {
			defer callInvalidate(options.Delivery)
			c.finishCheck(ctx, cancel, gen, service, offer, err, options)
		})
	}()
	return true
}

func (c *Controller) finishCheck(ctx context.Context, cancel context.CancelFunc, gen uint64, service Service, offer *updater.Offer, err error, options CheckOptions) {
	c.mu.Lock()
	if c.closed || gen != c.checkGen {
		c.mu.Unlock()
		cancel()
		return
	}
	c.cancel = nil
	switch {
	case ctx.Err() != nil:
		c.phase = Canceled
	case err != nil:
		c.phase, c.err = Failed, err
	case offer == nil:
		c.phase = Current
	default:
		c.phase, c.offer = Available, offer
	}
	phase := c.phase
	automatic := c.automatic
	state := c.snapshotLocked()
	apply := c.apply
	c.mu.Unlock()
	cancel()
	if apply != nil {
		apply(state)
	}
	if phase == Available && automatic && options.AutoUpdate {
		c.StartDownload(service, DownloadOptions{
			Automatic: true, AutoUpdate: options.AutoUpdate, Source: resolveSource(options.Source), Delivery: options.Delivery,
		})
	}
}

// StartDownload begins a Prepare operation for the current offer.
func (c *Controller) StartDownload(service Service, options DownloadOptions) bool {
	if service == nil || options.Delivery.Post == nil {
		return false
	}
	c.mu.Lock()
	if c.closed || c.busyLocked() || c.offer == nil || c.prepared != nil {
		c.mu.Unlock()
		return false
	}
	c.phase = Downloading
	c.err = nil
	c.progress = updater.Progress{}
	c.automatic = options.Automatic
	c.downloadGen++
	gen := c.downloadGen
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.downloading = true
	done := make(chan struct{})
	c.downloadDone = done
	offer := c.offer
	state := c.snapshotLocked()
	apply := c.apply
	c.mu.Unlock()
	if setter, ok := service.(SourceSetter); ok {
		setter.SetSource(options.Source)
	}
	if apply != nil {
		apply(state)
	}
	go func() {
		defer close(done)
		var last time.Time
		var previous updater.Progress
		prepared, err := service.Prepare(ctx, offer, func(progress updater.Progress) {
			if progress.Delta != previous.Delta || progress.Source != previous.Source || progress.Fallback != previous.Fallback || progress.Applying || progress.Done == progress.Total || time.Since(last) >= 70*time.Millisecond {
				last, previous = time.Now(), progress
				options.Delivery.Post(func() {
					c.mu.Lock()
					if c.closed || gen != c.downloadGen || !c.downloading {
						c.mu.Unlock()
						return
					}
					c.progress = progress
					state := c.snapshotLocked()
					apply := c.apply
					c.mu.Unlock()
					if apply != nil {
						apply(state)
					}
					callInvalidate(options.Delivery)
				})
			}
		})
		if !options.Delivery.Post(func() {
			defer callInvalidate(options.Delivery)
			c.finishDownload(ctx, cancel, gen, prepared, err, options)
		}) {
			if prepared != nil {
				prepared.Close()
			}
			cancel()
		}
	}()
	return true
}

func (c *Controller) finishDownload(ctx context.Context, cancel context.CancelFunc, gen uint64, prepared *updater.Prepared, err error, options DownloadOptions) {
	c.mu.Lock()
	if c.closed || gen != c.downloadGen {
		c.mu.Unlock()
		cancel()
		if prepared != nil {
			prepared.Close()
		}
		return
	}
	c.cancel, c.downloading, c.downloadDone = nil, false, nil
	switch {
	case ctx.Err() != nil:
		if prepared != nil {
			prepared.Close()
		}
		c.phase = Canceled
	case err != nil:
		if prepared != nil {
			prepared.Close()
		}
		c.phase, c.err = Failed, err
	default:
		c.phase, c.prepared = Ready, prepared
		c.prompt = options.Automatic && options.AutoUpdate
	}
	state := c.snapshotLocked()
	apply := c.apply
	c.mu.Unlock()
	cancel()
	if apply != nil {
		apply(state)
	}
}

// RefreshPending checks whether a newer offer appeared while an offer is
// already known, chaining an automatic download when appropriate.
func (c *Controller) RefreshPending(service Service, options RefreshOptions) bool {
	if service == nil || options.Delivery.Post == nil {
		return false
	}
	c.mu.Lock()
	if c.closed || c.refreshCancel != nil {
		c.mu.Unlock()
		return false
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.refreshCancel = cancel
	c.refreshGen++
	gen := c.refreshGen
	state := c.snapshotLocked()
	apply := c.apply
	c.mu.Unlock()
	if apply != nil {
		apply(state)
	}
	go func() {
		offer, err := service.Check(ctx)
		options.Delivery.Post(func() {
			defer callInvalidate(options.Delivery)
			c.finishRefresh(ctx, cancel, gen, service, offer, err, options)
		})
	}()
	return true
}

func (c *Controller) finishRefresh(ctx context.Context, cancel context.CancelFunc, gen uint64, service Service, offer *updater.Offer, err error, options RefreshOptions) {
	c.mu.Lock()
	if c.closed || gen != c.refreshGen {
		c.mu.Unlock()
		cancel()
		return
	}
	canceled := ctx.Err() != nil
	if !canceled {
		c.refreshCancel = nil
	}
	if canceled || err != nil || offer == nil || !options.AutoUpdate || c.prompt || c.busyLocked() {
		state := c.snapshotLocked()
		apply := c.apply
		c.mu.Unlock()
		cancel()
		if apply != nil {
			apply(state)
		}
		return
	}
	if c.offer != nil && offer.Version == c.offer.Version {
		if c.prepared == nil {
			c.automatic = true
		}
		state := c.snapshotLocked()
		apply := c.apply
		c.mu.Unlock()
		cancel()
		if apply != nil {
			apply(state)
		}
		if state.Prepared == nil && state.Offer != nil && state.Offer.Version == offer.Version && state.Automatic {
			c.StartDownload(service, DownloadOptions{
				Automatic: true, AutoUpdate: options.AutoUpdate, Source: resolveSource(options.Source), Delivery: options.Delivery,
			})
		}
		return
	}
	prepared := c.prepared
	c.prepared = nil
	c.offer = offer
	c.prompt = false
	c.automatic = true
	c.phase = Available
	c.err = nil
	state := c.snapshotLocked()
	apply := c.apply
	c.mu.Unlock()
	cancel()
	if prepared != nil {
		prepared.Close()
	}
	if apply != nil {
		apply(state)
	}
	c.StartDownload(service, DownloadOptions{
		Automatic: true, AutoUpdate: options.AutoUpdate, Source: resolveSource(options.Source), Delivery: options.Delivery,
	})
}

// StopAutomatic cancels an automatic check or pending refresh and clears the
// prompt flag while keeping the panel state consistent.
func (c *Controller) StopAutomatic() {
	c.mu.Lock()
	var cancel, refreshCancel context.CancelFunc
	if c.automatic && c.cancel != nil {
		cancel = c.cancel
	}
	if c.refreshCancel != nil {
		refreshCancel = c.refreshCancel
		c.refreshCancel = nil
	}
	c.automatic = false
	c.prompt = false
	state := c.snapshotLocked()
	apply := c.apply
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if refreshCancel != nil {
		refreshCancel()
	}
	if apply != nil {
		apply(state)
	}
}

// SetPrompt updates the prompt flag without emitting a state snapshot.
func (c *Controller) SetPrompt(prompt bool) {
	c.mu.Lock()
	c.prompt = prompt
	c.mu.Unlock()
}

// Reset clears offers, prepared packages and in-flight operations.
func (c *Controller) Reset() {
	c.mu.Lock()
	c.checkGen++
	c.refreshGen++
	c.downloadGen++
	cancel, refreshCancel := c.cancel, c.refreshCancel
	prepared := c.prepared
	c.cancel, c.refreshCancel = nil, nil
	c.downloading = false
	c.downloadDone = nil
	c.phase = Idle
	c.err = nil
	c.offer = nil
	c.prepared = nil
	c.progress = updater.Progress{}
	c.automatic = false
	c.prompt = false
	state := c.snapshotLocked()
	apply := c.apply
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if refreshCancel != nil {
		refreshCancel()
	}
	if prepared != nil {
		prepared.Close()
	}
	if apply != nil {
		apply(state)
	}
}

// Close permanently stops in-flight operations. When keepPrepared is true the
// prepared package is retained for the install path.
func (c *Controller) Close(keepPrepared bool) {
	c.mu.Lock()
	c.closed = true
	c.checkGen++
	c.refreshGen++
	c.downloadGen++
	cancel, refreshCancel := c.cancel, c.refreshCancel
	done := c.downloadDone
	prepared := c.prepared
	if !keepPrepared {
		c.prepared = nil
	}
	c.cancel, c.refreshCancel = nil, nil
	c.downloading = false
	c.downloadDone = nil
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if refreshCancel != nil {
		refreshCancel()
	}
	if done != nil {
		<-done
	}
	if prepared != nil && !keepPrepared {
		prepared.Close()
	}
}
