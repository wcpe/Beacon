package top.wcpe.beacon.agent.api;

import java.util.Map;
import java.util.Optional;
import java.util.function.Function;

/**
 * Beacon agent 对业务插件暴露的总门面：读有效配置 + 查服务发现 + 节点自声明。
 *
 * <p>边界（见 ADR-0086 与 architecture-invariants §1）：<b>只读 + 节点自声明的窄写入面</b>——
 * 只读部分不写控制面状态。节点自声明仅限本节点容量、标签与业务就绪事实。
 * 业务插件不能修改管理侧排空指令、配置、小区或其它节点。</p>
 */
public interface BeaconAgent {

    /** 当前 agent 身份（namespace/serverId/role/group/zone）。 */
    AgentIdentity identity();

    /** 有效配置只读视图。 */
    EffectiveConfig config();

    /** 服务发现查询（同步 HTTP，请在异步线程调用）。 */
    Discovery discovery();

    /**
     * 跨服消息中间件门面（FR-26）：定向 / RPC / 主题 / 按玩家寻址的通用传输。
     *
     * <p>始终返回非 null；模块未开启或控制面不可达时其 {@link Messaging#isAvailable()} 为 false，
     * 业务插件据此优雅降级。</p>
     */
    Messaging messaging();

    /**
     * 本机调度 / 健康门面（FR-148）：取调度候选与健康事实的唯一入口。
     *
     * <p>始终返回非 null；控制面不可用时按本地快照 fail-static 降级，绝不阻塞玩家链路（见 {@link BeaconScheduling}）。</p>
     */
    BeaconScheduling scheduling();

    /**
     * 本节点自声明门面（FR-243，见 ADR-0086）：在运行期刷新自己的容量与自定义标签。
     *
     * <p>始终返回非 null；尚未注册成功 / 控制面不可达时返回降级实现，
     * 其 {@link SelfDeclaration#declare(NodeDeclaration)} 一律返回
     * {@link DeclarationOutcome.Status#UNAVAILABLE}（可重试），业务侧据此优雅降级。
     * 未注册期间发起的声明（最近一次）会在注册成功后由 agent 自动补报一次。</p>
     */
    SelfDeclaration declaration();

    /**
     * 为当前后端绑定一个业务状态提供方。仅在异步线程上串行调用。
     * 参数为当前排空操作号。尚未收到有效指令时为 null，收到解除指令时为空串。
     * 关闭句柄后停止上报。业务侧应独立保留人工排空状态，失联时不得自行解除已知排空。
     *
     * <p>每次返回 ready 和 admissionsClosed 两个布尔值，以及 players、activeRooms、
     * reservations 和 pendingWrites 四个整数。-1 表示未知，不能据此安全停服。
     * ready 表示业务依赖就绪，排空完毕时仍需保持为真。admissionsClosed 仅在所有入口关闭后为真。</p>
     *
     * @param provider 本机准入开关与计数采样器
     * @return 仅解除本次绑定的句柄
     * @throws UnsupportedOperationException 当前实现没有此能力
     * @throws IllegalStateException 已绑定、已停机或当前身份不支持上报
     */
    default AutoCloseable bindServing(Function<String, Map<String, Object>> provider) {
        throw new UnsupportedOperationException("此版本未提供业务就绪上报");
    }

    /**
     * agent 当前是否已连上控制面。
     *
     * <p>false 表示正在用本地快照 fail-static 运行——配置仍可读，但可能非最新。</p>
     */
    boolean connected();

    /** 当前有效配置整体 md5；尚无有效配置时为空。可用于业务侧判断是否已收敛。 */
    Optional<String> effectiveMd5();

    /**
     * 有界等待 agent 首次注册成功（控制面权威应答返回、zone 已按响应回填）。
     *
     * <p>阻塞当前线程至多 {@code timeoutMillis} 毫秒；已就绪则立即返回。等待判据是「首次注册成功」
     * 而非「zone 非空」——未指派 zone 是合法终态。{@code timeoutMillis <= 0} 表示不阻塞、只查当前是否已就绪。</p>
     *
     * <p><b>线程纪律</b>：本方法是本门面上<b>唯一会阻塞调用线程</b>的原语，且 {@code timeoutMillis}
     * 由调用方决定、可设成任意大。因此<b>禁止在 MC 主线程调用</b>，请在异步线程使用——
     * 与 {@link Discovery} 各方法的线程约束一致。在主线程调用会让一次等待直接变成服务器卡顿，
     * 违背「fail-static 不阻断玩家进服」的硬边界。</p>
     *
     * <p><b>中断语义</b>：等待被中断时，实现会恢复中断标志并返回当前就绪状态，
     * <b>不抛 interrupt 异常</b>；调用方若需要感知中断，请自行在返回后检查
     * {@link Thread#isInterrupted()}。</p>
     *
     * @return true=已就绪（注册成功过）；false=超时仍未就绪（如控制面不可用）
     */
    boolean awaitRegistered(long timeoutMillis);
}
