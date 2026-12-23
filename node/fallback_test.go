package node

import (
	"github.com/InazumaV/V2bX/api/panel"
	"testing"
)

func TestFallbackChangeReplacesConnections(t *testing.T) {
	a := panel.UserInfo{Fallback: true, FallbackDomains: []string{"a.example.org"}}
	b := a
	b.FallbackDomains = []string{"b.example.org"}
	d, n := compareUserList([]panel.UserInfo{a}, []panel.UserInfo{b})
	if len(d) != 1 || len(n) != 1 {
		t.Fatal("stale domains")
	}
}
