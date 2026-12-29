# Beacon 断连时的跨服消息

适用于同一命名空间内的一台 Velocity 和它管理的 Bukkit、Paper 或 Folia 后端。业务插件继续使用 BeaconAgent 的消息 API。默认只使用 HTTP。

## 控制面重启会影响什么

| 组件 | 恢复机制 | 测试边界 |
| --- | --- | --- |
| JM 控制面 | Worker 重新连接，管理操作暂时不可用 | 用独立控制面、数据库和测试节点模拟断线。仅分 namespace 不能隔离同一个进程的重启 |
| JM Worker | 守护进程模式可以重新接管，直接启动的进程会随 Worker 停机 | 独立 Worker 和独立工作目录，检查进程类型、服务单元和 cgroup。不能用共享 Worker 做重启演练 |
| Beacon 控制面 | 已运行的代理保留已接管目录，消息组件持续探测恢复 | 独立 Beacon、独立存储和独立接入凭据。不要通过停止共享服务或修改全机网络规则模拟断线 |
| Velocity、游戏 JVM | 它们承载玩家连接。停掉进程会使玩家断开 | 使用专用测试入口和后端。多人共用的 dev 不能充当故障注入环境 |

隔离验收可采用 `test` 名称，在独立进程、回环端口、数据目录和凭据下运行。测试用 JM 的 Worker 只管理这套副本。不要复制现有服务器身份文件，不要复用其他环境的数据库、队列和发布目标。

## 消息路径

1. 代理和后端先向 Beacon 注册并完成一次成功的消息轮询。正常通信走 HTTP。
2. 消息轮询或回执没有收到 HTTP 响应时，已启用且有有效授权的节点改用原生频道 `beacon:relay_v1`。存在连接的后端可直接联系代理。后端之间的消息经代理转发一次。控制面仍会被定期探测。
3. 收到有效 HTTP 响应后恢复主通道，并使旧轮询和待发任务失效。切换期间尚未完成的 RPC 会失败，发送结果不确定的旧消息不会自动跨通道重发。
4. 明确的 401、403、其他错误状态码、无效响应、撤权、停用消息或插件卸载均不会触发备用通道。没有成功接入记录的冷启动不能使用离线模式。

当前长轮询会等待最多 20 秒，网络超时和重试还会增加切换时间。所有参与节点都必须已进入降级状态。单边断网、切换瞬间和代理重启期间均无法保证送达。

**维护前要分别检查消息、目录和大厅。** Beacon 重启后，各后端可能先后完成注册。Velocity 恢复 HTTP 时会重新拉取目录，先前有玩家的连接仍缺失时会在正常同步间隔内再复查几次。旧名单只用来判断是否复查，不会给消失的后端重新授权。

在代理控制台用 `beacon status` 检查 HTTP 已就绪、受管服务器数量符合预期，并确认至少一个大厅候选可调度。用 `beacon servers` 逐台复核归属。若大厅候选仍为 `0/0`，即使旧连接能够往返消息，新玩家也可能收到“当前没有可用大厅”。此时应等候注册、健康采样和候选刷新，再进行下一次维护。

## 如何为独立 test 副本配置

两端在各自插件目录的 `config.yml` 中都需要启用 `messaging.enabled`。再创建同目录下的 `plugin-message.properties`，只写入本机身份、明确的类型列表以及对应环境变量名。以下仅以 Lodestone 切服相关消息为例。

Velocity 的示例文件位于 `plugins/beaconagentproxy/plugin-message.properties`。

```properties
enabled=true
namespace=test
server-id=sample-edge
types=lodestone:switch-request,lodestone:switch-result,lodestone:admission,lodestone:arrival-forward,lodestone:execution-result
peer.sample-green=BEACON_PM_SAMPLE_GREEN
peer.sample-blue=BEACON_PM_SAMPLE_BLUE
```

Paper 的示例文件位于 `plugins/BeaconAgent/plugin-message.properties`。Folia 使用自己的 server-id 和对应的变量名。

```properties
enabled=true
namespace=test
server-id=sample-green
types=lodestone:switch-request,lodestone:switch-result,lodestone:admission,lodestone:arrival-forward,lodestone:execution-result
peer.sample-edge=BEACON_PM_SAMPLE_GREEN
```

- 每条代理和后端链路使用独立随机密钥。密钥至少 32 字节，经 Base64 编码后由部署环境注入同一对端的两个进程，变量名以 `BEACON_PM_` 开头。后端只能配置一个上行代理。不要使用接入令牌，不提交实际密钥。
- 本地身份必须匹配控制面绑定。代理仅接受来自当前受管后端连接的帧，拦截玩家端同名频道。消息认证绑定命名空间、两跳之间的方向和完整消息。检查消息时间、来源、类型和重复 ID。单帧含签名最多 30 KiB。
- 首次安装和变更本地对端列表、密钥需要在独立实例启动时加载。`beacon reload` 只热切换代理已有的消息开关。通过 `beacon status` 查看 HTTP、降级、无可用玩家连接、已过期或停用状态。

## 能力边界

支持定向消息、RPC 和许可类型的无分区广播。广播仅覆盖同一代理下可达的许可后端。按玩家全局寻址、分区广播、全局名册、控制面持久回执和拓扑写入均不在本通道范围内。直连两端使用独立签名，代理验证来源后再按目标链路签名。在线玩家只负责承载已有游戏连接。

最近一次成功探测后最多允许离线运行 15 分钟。仅对已成功取得的同命名空间、同查询条件的 bungee/bukkit 目录提供最长 15 分钟的内存缓存。重新读取不会延长有效期。控制面返回空目录或明确拒绝时清理相应快照。没有玩家挂载的目标服无法通过此路径回答准入 RPC，不能据此跳过业务准入检查。

## 如何验收

在 `apps/agent` 下运行以下隔离测试。它们只启用测试进程中的临时 HTTP 服务和模拟游戏连接。

```bash
./gradlew --offline --max-workers=2 \
  :agent-core:test --tests '*PluginMessageRelayTest' --tests '*DiscoveryFallbackTest' \
  :agent-adapters:test --tests '*PluginMessageFailoverHttpTest' \
  :agent-velocity:test --tests '*VelocityPluginMessageLinkTest' \
  :agent-bukkit:test --tests '*BukkitPluginMessageLinkTest'
```

真机验收时，先在独立测试副本让两个测试账号分别保持后端连接。记录入口和后端 PID、当前落点及消息计数。仅中断该副本的 Beacon，等参与节点的状态均切到降级后再发送一条消息和一个 RPC。检查各收到一次、玩家仍在线。恢复该副本后检查 HTTP 回切、无重复派发。最后移除目标服玩家，确认准入明确失败。JM 断连与 Worker 重启分开演练，切勿将控制面恢复等同于玩家连接已验证。
