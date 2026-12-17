package panel

import "testing"

func TestLeaseAggregation(t *testing.T) {
	rows := aggregateTraffic([]UserTraffic{{UID: 1, Upload: 2, Download: 5}, {UID: 2, Upload: 4}, {UID: 1, Upload: 10, Download: 6}})
	if len(rows) != 2 || rows[1][0] != 12 || rows[1][1] != 11 || rows[2][0] != 4 {
		t.Fatal("incorrect per-account billing")
	}
}
