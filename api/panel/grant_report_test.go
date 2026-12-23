package panel

import (
	"reflect"
	"testing"
)

func TestGrantReport(t *testing.T) {
	dir := t.TempDir()
	q, err := openQueue(dir, 7)
	if err != nil {
		t.Fatal(err)
	}
	rows := []UserTraffic{{UID: 1, GrantID: "free", Upload: 10}, {UID: 1, GrantID: "vip", Download: 20}}
	if err = q.enqueue(rows, 100); err != nil {
		t.Fatal(err)
	}
	b := q.first()
	if len(b.Items) != 2 || b.Items[0].RawU != 10 || b.Items[1].RawD != 20 || b.Items[0].GrantID == b.Items[1].GrantID {
		t.Fatal(b)
	}
	q, err = openQueue(dir, 7)
	if err != nil || !reflect.DeepEqual(b, q.first()) {
		t.Fatal("lost batch", err)
	}
	if q.ack("wrong") == nil {
		t.Fatal("accepted wrong ack")
	}
	if err = q.ack(b.BatchID); err != nil {
		t.Fatal(err)
	}
	q, err = openQueue(dir, 7)
	if err != nil || q.first() != nil {
		t.Fatal("ack not durable")
	}
	if err = q.enqueue(rows, 101); err != nil || q.first().Items[0].Seq <= b.Items[1].Seq {
		t.Fatal("sequence reuse")
	}
	if q.enqueue([]UserTraffic{{UID: 1, Download: 1}}, 102) == nil {
		t.Fatal("untagged traffic")
	}
}
