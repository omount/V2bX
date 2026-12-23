package panel

import (
	"regexp"
	"strings"
)

func (c *Client) FallbackOnly() bool { return c.queue != nil && c.queue.fallbackOnly }

// Once a failed pull revokes the active snapshot, stop advertising it.
func (c *Client) ClearAppliedGrant() {
	c.queue.mu.Lock()
	defer c.queue.mu.Unlock()
	c.queue.applied = 0
}

var fallbackLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func validFallbackDomains(u UserInfo) bool {
	if !u.Fallback {
		return len(u.FallbackDomains) == 0
	}
	if len(u.FallbackDomains) == 0 {
		return false
	}
	for _, host := range u.FallbackDomains {
		labels := strings.Split(host, ".")
		if len(host) > 253 || len(labels) < 2 {
			return false
		}
		for _, label := range labels {
			if !fallbackLabel.MatchString(label) {
				return false
			}
		}
		// A numeric final label would permit IP literals.
		if labels[len(labels)-1][0] < 'a' {
			return false
		}
	}
	return true
}
