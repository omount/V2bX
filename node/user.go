package node

import (
	"fmt"
	"time"

	"github.com/InazumaV/V2bX/api/panel"
	log "github.com/sirupsen/logrus"
)

func (c *Controller) reportUserTrafficTask() (err error) {
	var userTraffic []panel.UserTraffic
	var grants []string
	if c.apiClient.GrantMode() {
		c.grantMu.Lock()
		if c.closed {
			c.grantMu.Unlock()
			return nil
		}
		err = c.grantCore.CheckpointGrants(c.tag)
		grants = c.grantCore.OnlineGrants(c.tag, c.userList)
		c.grantMu.Unlock()
		if err == nil {
			err = c.apiClient.FlushGrants()
		}
		c.apiClient.MarkGrantMetered(err)
		if err != nil {
			log.WithError(err).Error("Grant delivery pending")
			return nil
		}
		c.reportAt.Store(time.Now().Unix())
	} else {
		userTraffic, _ = c.server.GetUserTrafficSlice(c.tag, true)
	}
	if len(userTraffic) > 0 {
		err = c.apiClient.ReportUserTraffic(userTraffic)
		if err != nil {
			log.WithFields(log.Fields{
				"tag": c.tag,
				"err": err,
			}).Info("Report user traffic failed")
		} else {
			log.WithField("tag", c.tag).Infof("Report %d users traffic", len(userTraffic))
			log.WithField("tag", c.tag).Debugf("User traffic: %+v", userTraffic)
		}
	}

	if onlineDevice, err := c.limiter.GetOnlineDevice(); err != nil {
		log.Print(err)
	} else if len(*onlineDevice) > 0 || c.apiClient.GrantMode() {
		// Only report user has traffic > 100kb to allow ping test
		var result []panel.OnlineUser
		var nocountUID = make(map[int]struct{})
		for _, traffic := range userTraffic {
			total := traffic.Upload + traffic.Download
			if total < int64(c.Options.DeviceOnlineMinTraffic*1000) {
				nocountUID[traffic.UID] = struct{}{}
			}
		}
		for _, online := range *onlineDevice {
			if _, ok := nocountUID[online.UID]; !ok {
				result = append(result, online)
			}
		}
		data := make(map[string][]string)
		if grants != nil {
			data["grants"] = grants
		}
		for _, onlineuser := range result {
			// json structure: { UID1:["ip1","ip2"],UID2:["ip3","ip4"] }
			uid := fmt.Sprint(onlineuser.UID)
			data[uid] = append(data[uid], onlineuser.IP)
		}
		if err = c.apiClient.ReportNodeOnlineUsers(data); err != nil {
			log.WithFields(log.Fields{
				"tag": c.tag,
				"err": err,
			}).Info("Report online users failed")
		} else {
			log.WithField("tag", c.tag).Infof("Total %d online users, %d Reported", len(*onlineDevice), len(result))
			log.WithField("tag", c.tag).Debugf("Online users: %+v", data)
		}
	}

	userTraffic = nil
	return nil
}

func userKey(u panel.UserInfo) string {
	return fmt.Sprintf("%q/%d/%d/%q/%d/%t/%q", u.Uuid, u.Id, u.SpeedLimit, u.Grant, u.DeviceLimit, u.Fallback, u.FallbackDomains)
}
func compareUserList(old, new []panel.UserInfo) (deleted, added []panel.UserInfo) {
	oldMap := make(map[string]int)
	for i, user := range old {
		key := userKey(user)
		oldMap[key] = i
	}

	for _, user := range new {
		key := userKey(user)
		if _, exists := oldMap[key]; !exists {
			added = append(added, user)
		} else {
			delete(oldMap, key)
		}
	}

	for _, index := range oldMap {
		deleted = append(deleted, old[index])
	}

	return deleted, added
}
