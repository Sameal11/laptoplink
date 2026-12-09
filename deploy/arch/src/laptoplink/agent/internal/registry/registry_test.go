package registry

import (
	"path/filepath"
	"testing"
	"time"
)

func TestRegistryLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.db")
	r, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	d := Device{ID: "id1", Name: "phone", CertSerial: "abc", ApprovalPubKey: []byte{1, 2, 3}, Permissions: []string{"ping", "files"}, CreatedAt: time.Now()}
	if err := r.Add(d); err != nil {
		t.Fatal(err)
	}
	if err := r.Add(Device{ID: "id2", Name: "x", CertSerial: "abc", ApprovalPubKey: []byte{1}, CreatedAt: time.Now()}); err == nil {
		t.Fatal("duplicate serial accepted")
	}
	got, err := r.GetBySerial("abc")
	if err != nil || got.ID != "id1" || !got.Has("files") || got.Has("shell") || got.Revoked() {
		t.Fatalf("got %+v err %v", got, err)
	}
	if _, err := r.GetBySerial("nope"); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	if err := r.Revoke("id1"); err != nil {
		t.Fatal(err)
	}
	if err := r.Revoke("zzz"); err != ErrNotFound {
		t.Fatal("revoke unknown should fail")
	}
	r.Close()
	r, err = Open(path) // persists
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	got, _ = r.Get("id1")
	if !got.Revoked() {
		t.Fatal("revocation lost after reopen")
	}
	if err := r.SetPermissions("id1", []string{"ping"}); err != nil {
		t.Fatal(err)
	}
	if err := r.Touch("id1"); err != nil {
		t.Fatal(err)
	}
	got, _ = r.Get("id1")
	if len(got.Permissions) != 1 || got.LastSeenAt.IsZero() {
		t.Fatalf("%+v", got)
	}
	if _, ok := r.Setting("unlock_enabled"); ok {
		t.Fatal("unexpected setting")
	}
	r.SetSetting("unlock_enabled", "0")
	r.SetSetting("unlock_enabled", "1")
	if v, _ := r.Setting("unlock_enabled"); v != "1" {
		t.Fatal("setting upsert failed")
	}
}
