package node

import (
	"errors"
	"github.com/InazumaV/V2bX/api/panel"
	log "github.com/sirupsen/logrus"
	"time"
)

type grantMeter interface {
	SetCreditSource(string, func(string, int64) (int64, error))
	SetGrantSink(string, func([]panel.UserTraffic) error)
	CheckpointGrants(string) error
	OnlineGrants(string, []panel.UserInfo) []string
}

func (c *Controller) prepareGrantNode(n *panel.NodeInfo) error {
	m, ok := c.server.(grantMeter)
	if !ok || c.server.Type() != "xray" || n.Type != "vless" {
		return errors.New("grant metering requires single Xray VLESS core")
	}
	if n.PullInterval <= 0 || n.PullInterval > 29*time.Second || n.PushInterval <= 0 || n.PushInterval > 30*time.Second {
		return errors.New("grant intervals must be positive: pull <=29s, push <=30s")
	}
	if err := c.apiClient.FlushGrants(); err != nil {
		return err
	}
	n.FallbackOnly = c.apiClient.FallbackOnly()
	c.grantCore = m
	c.reportAt.Store(time.Now().Unix())
	return nil
}

func grantUsers(list []panel.UserInfo, now, synced, reported int64) []panel.UserInfo {
	if now-synced >= 120 || now-reported >= 120 {
		return []panel.UserInfo{}
	}
	return validUsers(list, now)
}

func (c *Controller) expireGrants() error {
	c.grantMu.Lock()
	defer c.grantMu.Unlock()
	if c.closed {
		return nil
	}
	active := grantUsers(c.userList, time.Now().Unix(), c.grantedAt, c.reportAt.Load())
	if len(active) != len(c.userList) {
		c.replaceGrants(active)
	}
	return nil
}

func (c *Controller) refreshGrants() error {
	// No network operations under the expiry lock.
	users, err := c.apiClient.GetUserList()
	if err != nil || users == nil {
		if c.apiClient.FallbackOnly() {
			c.grantMu.Lock()
			if !c.closed {
				c.apiClient.ClearAppliedGrant()
				c.replaceGrants(nil)
			}
			c.grantMu.Unlock()
		}
		log.WithError(err).Warn("Grant refresh unavailable")
		return nil
	}
	c.grantMu.Lock()
	defer c.grantMu.Unlock()
	if c.closed {
		return nil
	}
	c.grantedAt = time.Now().Unix()
	reported := c.reportAt.Load()
	c.replaceGrants(grantUsers(users, c.grantedAt, c.grantedAt, reported))
	if !c.closed && c.grantedAt-reported < 120 {
		c.apiClient.MarkGrantApplied()
	}
	return nil
}

func (c *Controller) replaceGrants(users []panel.UserInfo) {
	if err := c.applyUsers(users); err != nil {
		// A partially applied snapshot cannot safely keep serving old users.
		c.closed = true
		stopErr := c.server.DelNode(c.tag)
		log.WithError(err).WithField("stop_error", stopErr).Error("Grant sync failed; node quarantined")
	}
}
