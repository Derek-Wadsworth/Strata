package db

import (
	"path/filepath"
	"testing"
	"time"
)

func TestOutboxAndRemoteCache(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "strata.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	id, err := d.EnqueueOutbox(OutboxPush, `{"root":"/tmp/r"}`, time.Now())
	if err != nil || id == 0 {
		t.Fatalf("enqueue: %d %v", id, err)
	}
	items, err := d.ListOutbox()
	if err != nil || len(items) != 1 {
		t.Fatalf("list: %v %v", items, err)
	}
	if err := d.MarkOutboxAttempt(id, "offline"); err != nil {
		t.Fatal(err)
	}
	items, _ = d.ListOutbox()
	if items[0].Attempts != 1 || items[0].LastError != "offline" {
		t.Fatalf("%+v", items[0])
	}
	n, _ := d.CountOutbox()
	if n != 1 {
		t.Fatalf("count=%d", n)
	}
	if err := d.DeleteOutbox(id); err != nil {
		t.Fatal(err)
	}
	n, _ = d.CountOutbox()
	if n != 0 {
		t.Fatalf("count after delete=%d", n)
	}

	now := time.Now()
	if err := d.PutRemoteCache("k", `{"ahead":1}`, now); err != nil {
		t.Fatal(err)
	}
	e, ok, err := d.GetRemoteCache("k")
	if err != nil || !ok || e.Body != `{"ahead":1}` {
		t.Fatalf("cache: %+v ok=%v err=%v", e, ok, err)
	}
}
