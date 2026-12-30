package runtime

import (
	"errors"
	"testing"
	"time"
)

// 模拟两个请求已完成数据库校验，较早的注册等到新代次提交后才进入注册表。
func TestLateRegistrationKeepsNewerIdentity(t *testing.T) {
	r := NewRegistry()
	now := time.Now()
	next := Instance{Namespace: "test", ServerID: "entry", Address: "entry.example", IdentityEpoch: 3, IdentityStatus: "verified", PlayerCount: 7}
	if _, err := r.Register(&next, time.Minute, now); err != nil {
		t.Fatal(err)
	}
	stale := next
	stale.IdentityEpoch = 2
	stale.PlayerCount = 1
	if _, err := r.Register(&stale, time.Minute, now.Add(time.Second)); err == nil {
		t.Error("stale registration accepted")
	}
	if got := r.Get(next.Namespace, next.ServerID); got.IdentityEpoch != 3 || got.PlayerCount != 7 || !got.LastHeartbeat.Equal(now) {
		t.Error("late registration replaced current facts")
	}
}

func TestLateObservationDoesNotChangeRuntimeFacts(t *testing.T) {
	r := NewRegistry()
	now := time.Now()
	current := Instance{Namespace: "dev", ServerID: "edge", Role: "bungee", IdentityEpoch: 5, IdentityStatus: "verified", Capacity: 20, Backends: []string{"original"}, PlayerCount: 4}
	if _, err := r.Register(&current, time.Minute, now); err != nil {
		t.Fatal(err)
	}
	for _, obs := range []*IdentityObservation{
		{Role: "bungee", Epoch: 4, Status: "verified"},
		{Role: "bukkit", Epoch: 6, Status: "verified"},
	} {
		if _, err := r.HeartbeatObserved("dev", "edge", now.Add(time.Second), obs); !errors.Is(err, ErrIdentityChanged) {
			t.Fatal(err)
		}
		links := []string{"replacement"}
		if err := r.ReportObserved("dev", "edge", obs, MetricsObservation{PlayerCount: 10, Backends: &links}); !errors.Is(err, ErrIdentityChanged) {
			t.Fatal(err)
		}
		capacity := 7
		if err := r.DeclareObserved("dev", "edge", obs, &capacity, nil); !errors.Is(err, ErrIdentityChanged) {
			t.Fatal(err)
		}
	}
	got := r.Get("dev", "edge")
	if got.IdentityEpoch != 5 || got.PlayerCount != 4 || got.Capacity != 20 || len(got.Backends) != 1 || got.Backends[0] != "original" || !got.LastHeartbeat.Equal(now) {
		t.Error("stale observation changed runtime facts")
	}
}
