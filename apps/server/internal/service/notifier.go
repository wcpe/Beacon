package service

import (
	"github.com/wcpe/Beacon/apps/server/internal/runtime/longpoll"
)

// PushRecorder 是推送计数的窄接口（由 metrics 实现，可选注入；未注入即不计数）。
type PushRecorder interface {
	IncPushNotify()
}

// ChangeNotifier 在拓扑 / 命令待办变更（事务提交后）唤醒对应 waiter。
// 拓扑（namespace 级）与命令（serverId 级）各持独立 Hub，互不触发无谓重算。
type ChangeNotifier struct {
	topologyHub *longpoll.Hub // 拓扑 watch 唤醒集合（namespace 级，FR-29）
	commandHub  *longpoll.Hub // 命令待办唤醒集合（serverId 级，FR-39）
	metrics     PushRecorder  // 可选，推送计数（见 ADR-0020）
}

// NewChangeNotifier 构造唤醒器（topologyHub 拓扑、commandHub 命令待办，互相独立）。
func NewChangeNotifier(topologyHub, commandHub *longpoll.Hub) *ChangeNotifier {
	return &ChangeNotifier{topologyHub: topologyHub, commandHub: commandHub}
}

// SetMetrics 注入推送计数器（启动时装配；未注入则不计数）。
func (n *ChangeNotifier) SetMetrics(m PushRecorder) {
	n.metrics = m
}

// recordPush 在每次唤醒触发时累加推送计数（注入了才计）。
func (n *ChangeNotifier) recordPush() {
	if n.metrics != nil {
		n.metrics.IncPushNotify()
	}
}

// NotifyTopologyChange 唤醒该 namespace 全部拓扑 watch waiter（FR-29）。
// 实例上线/下线/改派 zone 时由变更点调用；被唤醒方重算拓扑摘要、真变才推 topology-changed。
func (n *ChangeNotifier) NotifyTopologyChange(ns string) {
	n.recordPush()
	n.topologyHub.NotifyNamespace(ns)
}

// NotifyCommand 唤醒某 serverId 的命令待办 waiter（FR-39，见 ADR-0027）：建命令提交后调用，
// 该 agent 的 SSE 流被唤醒即发 command-pending，agent 拉 /commands 执行。
// agent 离线则无 waiter（信号自然丢弃），命令留待其重连时主动拉取或超时清理。
func (n *ChangeNotifier) NotifyCommand(ns, serverID string) {
	n.recordPush()
	n.commandHub.Notify(ns, []string{serverID})
}
