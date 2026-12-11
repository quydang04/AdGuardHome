package filtering

import (
	"context"
	"os"
	"slices"
	"time"

	"github.com/AdguardTeam/AdGuardHome/internal/schedule"
	"github.com/AdguardTeam/golibs/logutil/slogutil"
)

// resetMissingFilterTimestamps clears LastUpdated on enabled filters whose
// local cache files do not exist so tryRefreshFilters fetches them right away.
func (d *DNSFilter) resetMissingFilterTimestamps(list []FilterYAML) {
	if d.conf.DataDir == "" {
		return
	}

	for i := range list {
		if !list[i].Enabled {
			continue
		}

		if _, err := os.Stat(list[i].Path(d.conf.DataDir)); err != nil {
			list[i].LastUpdated = time.Time{}
		}
	}
}

// ApplyImported copies the user-editable settings from src, which is expected
// to be the configuration produced by a settings import, into the running
// filter, and re-initializes the filter lists.  It doesn't write the
// configuration file.
func (d *DNSFilter) ApplyImported(ctx context.Context, src *Config) {
	blockedServices := src.BlockedServices
	if blockedServices != nil && (blockedServices.Schedule == nil || blockedServices.IDs == nil) {
		sched := blockedServices.Schedule
		if sched == nil {
			sched = schedule.EmptyWeekly()
		}
		ids := slices.Clone(blockedServices.IDs)
		if ids == nil {
			ids = []string{}
		}
		blockedServices = &BlockedServices{
			Schedule: sched,
			IDs:      ids,
		}
	}

	rewrites := cloneRewrites(src.Rewrites)
	normalizedRewrites := make([]*LegacyRewrite, 0, len(rewrites))
	for i, rw := range rewrites {
		if err := rw.normalize(ctx, d.logger); err != nil {
			d.logger.WarnContext(
				ctx,
				"skipping invalid imported rewrite",
				"index", i,
				slogutil.KeyError, err,
			)

			continue
		}

		normalizedRewrites = append(normalizedRewrites, rw)
	}

	func() {
		d.confMu.Lock()
		defer d.confMu.Unlock()

		c := d.conf
		c.ProtectionEnabled = src.ProtectionEnabled
		c.FiltersUpdateIntervalHours = src.FiltersUpdateIntervalHours
		c.FilteringEnabled = src.FilteringEnabled
		c.RewritesEnabled = src.RewritesEnabled
		c.SafeBrowsingEnabled = src.SafeBrowsingEnabled
		c.ParentalEnabled = src.ParentalEnabled
		c.BlockingMode = src.BlockingMode
		c.BlockingIPv4 = src.BlockingIPv4
		c.BlockingIPv6 = src.BlockingIPv6
		c.BlockedServices = blockedServices
		c.ParentalBlockHost = src.ParentalBlockHost
		c.SafeBrowsingBlockHost = src.SafeBrowsingBlockHost
		c.BlockedResponseTTL = src.BlockedResponseTTL
		c.SafeBrowsingCacheSize = src.SafeBrowsingCacheSize
		c.SafeSearchCacheSize = src.SafeSearchCacheSize
		c.ParentalCacheSize = src.ParentalCacheSize
		c.CacheTime = src.CacheTime
		c.Rewrites = normalizedRewrites
		c.SafeSearchConf = src.SafeSearchConf
	}()

	filters := slices.Clone(src.Filters)
	for i := range filters {
		filters[i].white = false
	}
	d.resetMissingFilterTimestamps(filters)

	whitelistFilters := slices.Clone(src.WhitelistFilters)
	for i := range whitelistFilters {
		whitelistFilters[i].white = true
	}
	d.resetMissingFilterTimestamps(whitelistFilters)

	d.conf.filtersMu.Lock()
	d.conf.Filters = filters
	d.conf.WhitelistFilters = whitelistFilters
	d.conf.UserRules = slices.Clone(src.UserRules)
	d.conf.filtersMu.Unlock()

	d.EnableFilters(true)

	if cb := d.conf.OnBlockedServicesChanged; cb != nil {
		cb()
	}

	// Download any enabled filter lists whose cache files are not yet on disk.
	go d.tryRefreshFilters(true, true, false)
}
