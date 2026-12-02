package top.wcpe.beacon.agent.kit;

import top.wcpe.beacon.agent.api.AgentUnavailableException;
import top.wcpe.beacon.agent.api.BeaconAgent;
import top.wcpe.beacon.agent.api.BeaconAgentProvider;
import top.wcpe.beacon.agent.api.ConfigChangeListener;
import top.wcpe.beacon.agent.api.DataIdPrefix;
import top.wcpe.beacon.agent.api.EffectiveConfig;
import top.wcpe.beacon.agent.api.ListenerHandle;

import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

/**
 * 配置变更订阅句柄（{@link AutoCloseable}，由调用方保管并 {@link #close()}）。
 *
 * <p>封装下游订阅样板，解决两类竞态：</p>
 * <ul>
 *   <li><b>注册即重放</b>：底层 {@link EffectiveConfig#onChange} 只回调「之后」的变更，
 *       首次注册成功时本句柄会用「当前有效配置」立即重放一次，下游无需自行先读一遍再订阅。</li>
 *   <li><b>转可用补注册</b>：subscribe 时若 agent 尚未就绪，本句柄不会丢订阅，而是延迟到 agent
 *       由不可用转可用时（含 reload 后的新门面实例）补注册底层监听并重放当前值。</li>
 * </ul>
 *
 * <p><b>前缀过滤订阅</b>（{@code subscribeConfig(pathPrefix, listener)}）：前缀在句柄里**存住**，
 * 重放与补注册都按它裁剪——补注册不会把前缀弄丢（那会让插件某次 agent reload 后又开始被全量唤醒，
 * 属最难复现的一类回归）。重放同理只给匹配的 dataId；前缀**零匹配时干脆不回调**，不拿空基线打扰下游。
 * 无前缀（null/空）的订阅行为完全不变：重放全量，哪怕当前一项都没有也照常回调一次。</p>
 *
 * <p>补注册由下游周期调用 {@link #pump()} 驱动——kit 不自起线程、不碰调度（零三方依赖约束）。
 * 下游在其既有 tick / 心跳里顺手调一次即可，成本极低、线程切换留在下游可控处。</p>
 *
 * <p>本句柄方法线程安全：内部对状态变更同步，便于「下游 tick 线程驱动 pump」与
 * 「agent 异步线程触发底层回调」并存。回调本身仅转发，重活仍需下游自行切线程。</p>
 */
public final class BeaconSubscription implements AutoCloseable {

    /**
     * 基线重放的最大连续尝试次数。
     *
     * <p>下游监听器持续抛异常时，若每轮 tick 都重试会以 tick 频率冲击下游代码；
     * 取 3 次既给瞬时故障留出恢复窗口，又不至于长期骚扰调用方。</p>
     */
    private static final int MAX_REPLAY_ATTEMPTS = 3;

    /** 下游传入的变更监听器（重放与透传都回调它）。 */
    private final ConfigChangeListener listener;

    /** 过滤前缀；null/空表示不过滤（老语义）。补注册与重放都依赖它，故必须存住。 */
    private final String pathPrefix;

    /** 当前已注册的底层监听句柄；未注册时为空。 */
    private ListenerHandle handle;

    /** 已注册监听所对应的底层 EffectiveConfig 实例；用于识别 agent 换实例（reload）。 */
    private EffectiveConfig boundConfig;

    /**
     * 当前绑定是否已完成基线重放。
     *
     * <p>与 {@link #boundConfig} 分开记：注册成功不等于重放成功。若只看 handle/boundConfig，
     * 「绑定成功但重放抛异常」或「前缀零匹配跳过重放」都会被后续 pump 误判为幂等空操作，
     * 导致基线永久丢失且句柄永不自我修复。</p>
     */
    private boolean replayed;

    /**
     * 基线重放的连续失败次数。
     *
     * <p>下游监听器持续抛异常时，若每轮 tick 都重试重放，会以 tick 频率反复冲击下游代码。
     * 故设上限：达到 {@link #MAX_REPLAY_ATTEMPTS} 后放弃本次绑定的基线重放（置位 replayed），
     * 让句柄回到稳定状态；后续真实配置变更仍能经底层监听到达下游。
     * 门面换实例（reload）时该计数随 {@link #forgetBinding()} 归零。</p>
     */
    private int replayAttempts;

    /** close 后置位，拒绝后续补注册与重放。 */
    private boolean closed;

    BeaconSubscription(ConfigChangeListener listener) {
        this(null, listener);
    }

    /** @param pathPrefix 过滤前缀（null/空=不过滤），随句柄保存，补注册与重放都按它裁剪 */
    BeaconSubscription(String pathPrefix, ConfigChangeListener listener) {
        this.listener = listener;
        this.pathPrefix = pathPrefix;
        // 构造即尝试注册一次：若 agent 已就绪则立即注册底层监听并重放当前值；
        // 未就绪则什么都不做，等下游 pump 驱动补注册。
        pump();
    }

    /**
     * 推进订阅状态：若 agent 已就绪而本句柄尚未绑定到其当前门面，则注册底层监听并重放一次当前值。
     *
     * <p>由下游在既有 tick / 心跳里周期调用，用于补上「subscribe 时 agent 未就绪」「agent reload 换新门面」
     * 与「绑定仍在但基线重放未完成」三类竞态。已绑定、门面未变且基线完成时本方法为幂等空操作。close 后为空操作。</p>
     */
    public synchronized void pump() {
        if (closed) {
            return;
        }
        if (!BeaconAgentProvider.isAvailable()) {
            // agent 不在场：丢弃可能已失效的旧绑定（旧门面实例已注销，其监听无意义），
            // 等其再次就绪时重新补注册重放。
            forgetBinding();
            return;
        }

        BeaconAgent agent;
        EffectiveConfig config;
        try {
            agent = BeaconAgentProvider.get();
            config = agent.config();
        } catch (AgentUnavailableException ignored) {
            // isAvailable 与 get 之间发生注销的竞态：本轮放弃，下轮 pump 再试。
            forgetBinding();
            return;
        }

        if (handle != null && config == boundConfig && replayed) {
            // 已绑定到当前门面且基线已重放完毕，无需重复注册。
            // 必须把 replayed 纳入判据：否则「绑定成功但重放未完成」会被误判为幂等空操作，
            // 基线永久丢失（见下方 replayCurrent 失败/零匹配分支）。
            return;
        }
        // 只有绑定对象本身变化（首次注册 / reload 换门面）才注销旧监听；同一门面只补基线重放时必须保留
        // live handle。否则 unregister/register 之间存在空窗，fireChanged 一旦在此时快照监听表，本次派发会漏掉
        // 该插件，而交付热重载不回写有效配置 store，基线重放也无法事后补救这次通知。
        // 换门面时重置失败计数；同一门面上的重放重试必须沿用计数，否则永远攒不到上限，
        // 会以 tick 频率持续冲击下游代码。
        if (config != boundConfig) {
            replayAttempts = 0;
            forgetBinding();
        }
        if (handle == null) {
            // 注册与重放整体兜 Throwable：本方法由下游在既有 tick / 心跳里周期调用，
            // 任何异常逃逸都会打断下游 tick，违背 fail-static 不阻断的硬边界。
            // 两类已知抛出点：registerTo 在旧 agent jar 上抛 NoSuchMethodError；
            // replayCurrent 内部回调下游插件代码，抛异常是常态。
            try {
                handle = registerTo(config);
            } catch (Throwable t) {
                // 注册失败：不置位 boundConfig，下轮 pump 重试。
                forgetBinding();
                return;
            }
        }
        try {
            replayCurrent(agent, config);
        } catch (ConcurrentSnapshotMismatchException retryable) {
            // 快照不可信：保留监听绑定，下一轮 pump 立即重试（这是瞬时竞争，不消耗失败预算）。
            boundConfig = config;
            replayed = false;
            return;
        } catch (Throwable t) {
            // 下游监听器抛异常：基线未能交付。计一次失败，未达上限则下轮重试；
            // 达上限则放弃重放并置位 replayed，避免以 tick 频率反复冲击下游代码。
            boundConfig = config;
            replayAttempts++;
            if (replayAttempts < MAX_REPLAY_ATTEMPTS) {
                replayed = false;
            } else {
                replayed = true;
            }
            return;
        }
        boundConfig = config;
        replayed = true;
    }

    /**
     * 向底层 {@link EffectiveConfig} 注册（**每次都带上本句柄的前缀**，补注册不得丢）。
     *
     * <p>无前缀时坚持走单参 {@code onChange(listener)}：那是老契约，任何版本的 agent 都有；
     * 新编译的插件若跑到旧 agent jar 上，走双参重载会抛 {@code NoSuchMethodError}。
     * 有前缀时才用双参——此时过滤能力本就是刚需，agent 太旧没这个能力也不该假装订阅成功。
     * （双参方法本身在 agent-api 里有 default 降级实现，见 {@link EffectiveConfig}。）</p>
     */
    private ListenerHandle registerTo(EffectiveConfig config) {
        return DataIdPrefix.isFiltering(pathPrefix)
                ? config.onChange(pathPrefix, listener)
                : config.onChange(listener);
    }

    /** 注销底层监听并清空绑定，重复调用安全。 */
    @Override
    public synchronized void close() {
        closed = true;
        forgetBinding();
    }

    /** 解绑当前底层监听（若有）。重放失败计数不在此清零：它描述「同一门面上的连续失败」，由调用方按换门面时机重置。 */
    private void forgetBinding() {
        if (handle != null) {
            handle.remove();
            handle = null;
        }
        boundConfig = null;
        replayed = false;
    }

    /**
     * 用当前有效配置向监听器重放一次，使订阅方拿到注册时的基线。
     *
     * <p>重放的过滤语义必须与底层派发**一致**，否则「注册即重放」会成为绕过过滤的后门：
     * 订阅了 {@code plugins/Foo/} 的插件在注册那一刻反而收到全量 dataId，等于白过滤。</p>
     * <ul>
     *   <li>无前缀：重放当前**全部** dataId（老行为不变）；整体 md5 尚未收敛时用空串占位，
     *       仍重放一次让下游知道「已订阅、当前为空」。</li>
     *   <li>有前缀：只重放匹配项；**零匹配则整次跳过**——没有基线可给，就不该拿一次无关回调
     *       把下游叫醒。跳过视为「重放已完成」，不再反复唤醒。</li>
     * </ul>
     *
     * <p><b>快照一致性</b>：{@code dataIds()} 与 {@code effectiveMd5()} 分属两个不同对象
     * （{@code EffectiveConfigView} 与 {@code BeaconAgentImpl} 的 store），无共享快照、无锁，
     * 两次读取之间可能被 apply 线程插入一次提交，得到「旧 dataIds + 新 md5」。
     * 下游若用 md5 判「已加载版本」，会把旧内容标成新 md5，后续真正的下一次变更被误判为
     * 已是最新而漏掉一次 reload。故此处做**双读校验**：先读 md5 → 读 dataIds → 再读 md5，
     * 两次 md5 不同即说明期间发生过提交，放弃本次重放（等真实派发或下轮 pump），
     * 以「不给出错配快照」优先于「一定要重放一次」。</p>
     *
     * <p>本方法不吞异常：下游监听器抛出的异常原样上抛给 {@link #pump()} 的统一兜底，
     * 由它决定重试，避免此处与 pump 各自维护一份异常策略。</p>
     */
    private void replayCurrent(BeaconAgent agent, EffectiveConfig config) {
        String md5Before = agent.effectiveMd5().orElse("");
        List<String> dataIds = config.dataIds();
        String md5 = agent.effectiveMd5().orElse("");
        if (!md5Before.equals(md5)) {
            // 读取窗口内发生过提交：本轮快照不可信，放弃重放（不置位 replayed，下一轮 pump 重试）。
            throw new ConcurrentSnapshotMismatchException();
        }
        Set<String> changed;
        if (DataIdPrefix.isFiltering(pathPrefix)) {
            changed = DataIdPrefix.filter(pathPrefix, dataIds);
        } else {
            changed = new LinkedHashSet<>(dataIds);
        }
        if (changed.isEmpty() && DataIdPrefix.isFiltering(pathPrefix)) {
            // 前缀零匹配：没有基线可给，跳过本次回调。这把「空基线是正常结论」表达清楚，
            // 使调用方据此置位「已重放」，避免反复唤醒下游。
            return;
        }
        listener.onConfigChanged(changed, md5);
    }

    /**
     * 重放期间检测到并发提交（两次 md5 读取不一致）。
     *
     * <p>包内私有：仅用于让 {@link #pump()} 把「快照不可信」与「下游插件抛异常」两类失败
     * 分开处理，不对外暴露。</p>
     */
    static final class ConcurrentSnapshotMismatchException extends RuntimeException {
        ConcurrentSnapshotMismatchException() {
            super("重放期间检测到并发提交，本轮快照不可信");
        }
    }
}
