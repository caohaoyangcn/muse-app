package providers

import (
	"time"

	"muse-app/backend/scrape"
)

const (
	javBusRequestsPerMinute = 5
	javBusRequestInterval   = time.Minute / javBusRequestsPerMinute
)

// globalJavBusRequestLimiter is shared by every JavBus instance so extra
// provider objects cannot bypass the site's request budget.
var globalJavBusRequestLimiter scrape.Limiter = scrape.NewLimiter(javBusRequestInterval, scrape.DefaultJitter)
