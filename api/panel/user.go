package panel

import (
	"fmt"
	"strings"

	"encoding/json/jsontext"
	"encoding/json/v2"

	"github.com/vmihailenco/msgpack/v5"
)

type OnlineUser struct {
	UID int
	IP  string
}

type UserInfo struct {
	FallbackDomains []string `json:"fallback_domains" msgpack:"fallback_domains"`
	Fallback        bool     `json:"fallback" msgpack:"fallback"`
	Grant           string   `json:"grant" msgpack:"grant"`
	LeaseExpires    int64    `json:"lease_expires" msgpack:"lease_expires"`
	Id              int      `json:"id" msgpack:"id"`
	Uuid            string   `json:"uuid" msgpack:"uuid"`
	SpeedLimit      int      `json:"speed_limit" msgpack:"speed_limit"`
	DeviceLimit     int      `json:"device_limit" msgpack:"device_limit"`
}

type UserListBody struct {
	Users []UserInfo `json:"users" msgpack:"users"`
}

type AliveMap struct {
	Alive map[int]int `json:"alive"`
}

// GetUserList will pull user from v2board
func (c *Client) GetUserList() ([]UserInfo, error) {
	const path = "/api/v1/server/UniProxy/user"
	req := c.client.R()
	if c.FallbackOnly() {
		req.SetHeader("X-Grant-Fallback", "1")
	}
	if c.GrantMode() {
		req.SetHeader("X-Grant-Quota", "1").SetHeader("X-Grant-Protocol", "1").SetQueryParam("grant_version", "1")
		if revision := c.appliedRevision(); revision != "" {
			req.SetHeader("X-Grant-Applied", revision)
		}
	}
	r, err := req.SetHeader("If-None-Match", c.userEtag).
		SetHeader("X-Response-Format", "msgpack").
		SetDoNotParseResponse(true).
		Get(path)
	if r == nil || r.RawResponse == nil {
		return nil, fmt.Errorf("received nil response or raw response")
	}
	defer r.RawResponse.Body.Close()

	if c.GrantMode() && (r.Header().Get("X-Grant-Quota") != "1" || r.Header().Get("X-Grant-Protocol") != "1" || r.StatusCode() != 200) {
		return nil, fmt.Errorf("full grant snapshot required")
	}
	if c.FallbackOnly() && r.Header().Get("X-Grant-Fallback") != "1" {
		return nil, fmt.Errorf("missing fallback policy acknowledgement")
	}
	if r.StatusCode() == 304 {
		return nil, nil
	}

	if err = c.checkResponse(r, path, err); err != nil {
		return nil, err
	}
	userlist := &UserListBody{}
	if strings.Contains(r.Header().Get("Content-Type"), "application/x-msgpack") {
		decoder := msgpack.NewDecoder(r.RawResponse.Body)
		if err := decoder.Decode(userlist); err != nil {
			return nil, fmt.Errorf("decode user list error: %w", err)
		}
	} else {
		dec := jsontext.NewDecoder(r.RawResponse.Body)
		for {
			tok, err := dec.ReadToken()
			if err != nil {
				return nil, fmt.Errorf("decode user list error: %w", err)
			}
			if tok.Kind() == '"' && tok.String() == "users" {
				break
			}
		}
		tok, err := dec.ReadToken()
		if err != nil {
			return nil, fmt.Errorf("decode user list error: %w", err)
		}
		if tok.Kind() != '[' {
			return nil, fmt.Errorf(`decode user list error: expected "users" array`)
		}
		for dec.PeekKind() != ']' {
			val, err := dec.ReadValue()
			if err != nil {
				return nil, fmt.Errorf("decode user list error: read user object: %w", err)
			}
			var u UserInfo
			if err := json.Unmarshal(val, &u); err != nil {
				return nil, fmt.Errorf("decode user list error: unmarshal user error: %w", err)
			}
			userlist.Users = append(userlist.Users, u)
		}
	}
	if userlist.Users == nil {
		userlist.Users = []UserInfo{}
	}
	if c.GrantMode() {
		if err := c.queue.accept(userlist.Users, r.Header().Get("X-Grant-Revision")); err != nil {
			return nil, err
		}
	} else {
		for _, u := range userlist.Users {
			if u.Fallback || len(u.FallbackDomains) > 0 {
				return nil, fmt.Errorf("fallback requires grant mode")
			}
		}
		c.userEtag = r.Header().Get("ETag")
	}
	return userlist.Users, nil
}

// GetUserAlive will fetch the alive_ip count for users
func (c *Client) GetUserAlive() (map[int]int, error) {
	c.AliveMap = &AliveMap{}
	const path = "/api/v1/server/UniProxy/alivelist"
	r, err := c.client.R().
		ForceContentType("application/json").
		Get(path)
	if err != nil || r.StatusCode() >= 399 {
		c.AliveMap.Alive = make(map[int]int)
		return c.AliveMap.Alive, nil
	}
	if r == nil || r.RawResponse == nil {
		fmt.Printf("received nil response or raw response")
		c.AliveMap.Alive = make(map[int]int)
		return c.AliveMap.Alive, nil
	}
	defer r.RawResponse.Body.Close()
	if err := json.Unmarshal(r.Body(), c.AliveMap); err != nil {
		fmt.Printf("unmarshal user alive list error: %s", err)
		c.AliveMap.Alive = make(map[int]int)
	}

	return c.AliveMap.Alive, nil
}

type UserTraffic struct {
	Returned int64
	GrantID  string
	UID      int
	Upload   int64
	Download int64
}

func aggregateTraffic(userTraffic []UserTraffic) map[int][]int64 {
	data := make(map[int][]int64, len(userTraffic))
	for i := range userTraffic {
		row := userTraffic[i]
		pair := data[row.UID]
		if pair == nil {
			pair = make([]int64, 2)
		}
		pair[0] += row.Upload
		pair[1] += row.Download
		data[row.UID] = pair
	}
	return data
}

// ReportUserTraffic bills all active credentials for an account together.
func (c *Client) ReportUserTraffic(userTraffic []UserTraffic) error {
	if c.GrantMode() {
		return fmt.Errorf("legacy push disabled for grants")
	}
	data := aggregateTraffic(userTraffic)
	const path = "/api/v1/server/UniProxy/push"
	r, err := c.client.R().
		SetBody(data).
		ForceContentType("application/json").
		Post(path)
	err = c.checkResponse(r, path, err)
	if err != nil {
		return err
	}
	return nil
}

func (c *Client) ReportNodeOnlineUsers(data map[string][]string) error {
	const path = "/api/v1/server/UniProxy/alive"
	r, err := c.client.R().
		SetBody(data).
		ForceContentType("application/json").
		Post(path)
	return c.checkResponse(r, path, err)
}
