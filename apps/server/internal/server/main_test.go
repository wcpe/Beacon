package server

import (
	"os"
	"testing"
)

// TestMain 把配置下发能力开关**在本包测试里默认打开**（FR-284）。
//
// 理由：本包数百条用例覆盖的都是「能力已经装配好」之后的语义——路由存在、MCP 工具可调、
// 审计覆盖集对账等。开关的默认值（关闭）属于生产配置的取向，不是这些用例要验证的前提；
// 若让它们跑在关闭态下，等于把「半数用例失效」误当成「新功能生效」。
//
// 真正验证关闭态行为的用例（feature_gate_test.go）自己显式 SetConfigDeliveryFeature(false)
// 并在结束时恢复，用例之间互不影响。
//
// 用 TestMain 而不是在几十个文件里逐个补开关：漏一个就是一个静默失效的用例，
// 而这类漏写在「新增测试文件」时会反复发生。
func TestMain(m *testing.M) {
	SetConfigDeliveryFeature(true)
	os.Exit(m.Run())
}
