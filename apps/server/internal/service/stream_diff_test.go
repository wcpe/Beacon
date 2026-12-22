package service

import (
	"testing"

	"github.com/wcpe/Beacon/apps/server/internal/sse"
)

// TestDiffEventsTopologyBehind 仅拓扑摘要落后 → 补发 topology-changed，携带当前摘要（FR-29）。
func TestDiffEventsTopologyBehind(t *testing.T) {
	reported := ChannelMD5{Topology: "t0"}
	current := ChannelMD5{Topology: "t1"}
	got := DiffEvents(reported, current)
	if len(got) != 1 || got[0].Type != sse.EventTopologyChanged || got[0].MD5 != "t1" {
		t.Fatalf("仅拓扑落后应只补发 topology-changed(t1)，实际 %v", got)
	}
}

// TestDiffEventsTopologyUnchangedNoPush 拓扑摘要一致 → 不补发 topology-changed（未变更不推，FR-29）。
func TestDiffEventsTopologyUnchangedNoPush(t *testing.T) {
	same := ChannelMD5{Topology: "t"}
	if got := DiffEvents(same, same); len(got) != 0 {
		t.Fatalf("拓扑摘要一致不应补发事件，实际 %v", got)
	}
}
