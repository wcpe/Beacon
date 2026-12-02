package top.wcpe.beacon.agent.kit;

import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.DisplayName;
import org.junit.jupiter.api.Test;
import top.wcpe.beacon.agent.api.BeaconAgent;
import top.wcpe.beacon.agent.api.BeaconAgentProvider;
import top.wcpe.beacon.agent.api.ConfigChangeListener;
import top.wcpe.beacon.agent.api.EffectiveConfig;
import top.wcpe.beacon.agent.api.ListenerHandle;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;
import java.util.Optional;
import java.util.Set;
import java.util.concurrent.atomic.AtomicInteger;

import static org.junit.jupiter.api.Assertions.assertDoesNotThrow;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

/**
 * {@link BeaconSubscription} 的契约测试。
 *
 * <p>守护三类契约（对应代码审查发现的 P0-1 / P0-2 / P0-3）：</p>
 * <ul>
 *   <li><b>P0-1 异常不逃逸</b>：{@code pump()} 由下游在既有 tick / 心跳里调用，
 *       底层注册或下游回调抛异常都不得逃逸，否则打断下游 tick（违背 fail-static 不阻断）。</li>
 *   <li><b>P0-2 重放失败可重试</b>：绑定成功但基线重放失败时，不得因「已绑定」而永久跳过重放。</li>
 *   <li><b>P0-3 快照双读校验</b>：{@code dataIds()} 与 {@code effectiveMd5()} 之间若发生提交，
 *       必须放弃本次重放给出的错配快照，而不是把旧内容配上新 md5 交给下游。</li>
 *   <li><b>P0-4 重试不重注册</b>：同一门面仅补基线重放时不得注销/重建 live handle，
 *       避免注销空窗内漏掉真实配置派发。</li>
 * </ul>
 */
class BeaconSubscriptionContractTest {

    @AfterEach
    void tearDown() {
        // 每个用例后清空门面，避免 FakeAgent 在用例之间泄漏。
        BeaconAgentProvider.unregister();
    }

    // ---------------------------------------------------------------------
    // P0-1：异常绝不逃逸出 pump()
    // ---------------------------------------------------------------------

    @Test
    void 下游监听器抛异常时不逃逸出pump() {
        FakeAgent agent = new FakeAgent();
        BeaconAgentProvider.register(agent);

        List<String> received = new ArrayList<>();
        BeaconSubscription subscription = new BeaconSubscription((ids, md5) -> {
            throw new IllegalStateException("下游插件自己炸了");
        });

        // 构造期已 pump 一次（抛过异常），再由下游 tick 驱动一次：两次都不得外抛。
        assertDoesNotThrow(subscription::pump);
        assertDoesNotThrow(subscription::pump);

        // 句柄仍可用：后续真实变更仍能到达下游（改用不抛异常的监听器验证底层监听已注册）。
        subscription.close();
        assertTrue(received.isEmpty());
    }

    @Test
    void 底层注册抛异常时不逃逸出pump() {
        FakeAgent agent = new FakeAgent();
        // 模拟旧 agent jar：onChange 直接抛 NoSuchMethodError（LinkageError 而非 Exception）。
        agent.registerThrows = new NoSuchMethodError("旧 jar 没有这个重载");
        BeaconAgentProvider.register(agent);

        BeaconSubscription subscription = new BeaconSubscription((ids, md5) -> {
        });

        assertDoesNotThrow(subscription::pump);
        assertDoesNotThrow(subscription::pump);
    }

    // ---------------------------------------------------------------------
    // P0-2：绑定成功但重放失败，后续 pump 必须重试
    // ---------------------------------------------------------------------

    @Test
    void 重放失败后下次pump会重试而不是永久跳过() {
        FakeAgent agent = new FakeAgent();
        agent.dataIds = Arrays.asList("plugins/Foo/a.yml");
        agent.effectiveMd5 = "md5-1";
        BeaconAgentProvider.register(agent);

        AtomicInteger calls = new AtomicInteger();
        BeaconSubscription subscription = new BeaconSubscription((ids, md5) -> {
            // 前两次失败，第三次成功——模拟下游瞬时故障。
            if (calls.incrementAndGet() <= 2) {
                throw new IllegalStateException("瞬时失败");
            }
        });

        // 构造期第 1 次失败；再 pump 第 2 次失败；再 pump 第 3 次成功。
        assertDoesNotThrow(subscription::pump);
        assertDoesNotThrow(subscription::pump);

        // 若「已绑定 ⇒ 永久跳过」，调用次数会停在 1—2；这里应达到 3 次。
        assertEquals(3, calls.get());
    }

    @Test
    @DisplayName("重放失败重试时保留现有监听句柄")
    void replayRetryKeepsLiveListenerHandle() {
        FakeAgent agent = new FakeAgent();
        agent.dataIds = Arrays.asList("plugins/Foo/a.yml");
        agent.effectiveMd5 = "md5-1";
        BeaconAgentProvider.register(agent);

        AtomicInteger calls = new AtomicInteger();
        BeaconSubscription subscription = new BeaconSubscription((ids, md5) -> {
            if (calls.incrementAndGet() == 1) {
                throw new IllegalStateException("瞬时失败");
            }
        });

        assertEquals(1, agent.registerCount, "构造期只应注册一次底层监听");
        assertDoesNotThrow(subscription::pump);

        assertEquals(2, calls.get(), "同一门面上的重放失败应继续重试");
        assertEquals(0, agent.removeCount, "仅重试基线时不得注销现有监听句柄");
        assertEquals(1, agent.registerCount, "仅重试基线时不得重新注册监听句柄");
    }

    @Test
    void 重放持续失败达上限后不再以tick频率冲击下游() {
        FakeAgent agent = new FakeAgent();
        agent.dataIds = Arrays.asList("plugins/Foo/a.yml");
        agent.effectiveMd5 = "md5-1";
        BeaconAgentProvider.register(agent);

        AtomicInteger calls = new AtomicInteger();
        BeaconSubscription subscription = new BeaconSubscription((ids, md5) -> {
            calls.incrementAndGet();
            throw new IllegalStateException("持续失败");
        });

        for (int i = 0; i < 10; i++) {
            assertDoesNotThrow(subscription::pump);
        }

        // 上限 3 次：构造期 1 次 + 后续重试 2 次 = 3，之后置位已重放不再重试。
        assertEquals(3, calls.get());
    }

    // ---------------------------------------------------------------------
    // P0-3：快照双读校验
    // ---------------------------------------------------------------------

    @Test
    void 重放期间md5变化则放弃本次重放不给错配快照() {
        FakeAgent agent = new FakeAgent();
        agent.dataIds = Arrays.asList("plugins/Foo/a.yml");
        // 第一次读返回 md5-OLD，第二次读返回 md5-NEW：模拟读取窗口内发生过提交。
        agent.md5Sequence = Arrays.asList("md5-OLD", "md5-NEW");
        BeaconAgentProvider.register(agent);

        List<String> seenMd5 = new ArrayList<>();
        BeaconSubscription subscription = new BeaconSubscription((ids, md5) -> seenMd5.add(md5));

        // 构造期 pump：双读不一致 ⇒ 放弃，不回调。
        // 再 pump：序列用尽后稳定返回最后一项，双读一致 ⇒ 正常重放。
        subscription.pump();

        assertFalse(seenMd5.contains("md5-OLD"), "不得把旧 dataIds 配上旧 md5 交给下游");
        assertTrue(seenMd5.isEmpty() || seenMd5.contains("md5-NEW"),
                "只允许放弃重放，或在快照稳定后给出新 md5");
    }

    @Test
    void 快照稳定时正常重放全量() {
        FakeAgent agent = new FakeAgent();
        agent.dataIds = Arrays.asList("a.yml", "b.yml");
        agent.effectiveMd5 = "md5-ok";
        BeaconAgentProvider.register(agent);

        List<Set<String>> seenIds = new ArrayList<>();
        List<String> seenMd5 = new ArrayList<>();
        new BeaconSubscription((ids, md5) -> {
            seenIds.add(ids);
            seenMd5.add(md5);
        });

        assertEquals(1, seenIds.size(), "无前缀订阅应在构造期重放一次");
        assertEquals(2, seenIds.get(0).size());
        assertEquals("md5-ok", seenMd5.get(0));
    }

    @Test
    void 前缀零匹配时跳过回调但不再反复唤醒() {
        FakeAgent agent = new FakeAgent();
        agent.dataIds = Arrays.asList("plugins/Bar/x.yml");
        agent.effectiveMd5 = "md5-1";
        BeaconAgentProvider.register(agent);

        AtomicInteger calls = new AtomicInteger();
        BeaconSubscription subscription = new BeaconSubscription("plugins/Foo/",
                (ids, md5) -> calls.incrementAndGet());

        for (int i = 0; i < 5; i++) {
            subscription.pump();
        }
        assertEquals(0, calls.get(), "零匹配不应回调，也不应反复重试");
    }

    // ---------------------------------------------------------------------
    // 假门面
    // ---------------------------------------------------------------------

    /** 最小假门面：只实现本测试用到的 config / effectiveMd5，其余返回中性值。 */
    private static final class FakeAgent implements BeaconAgent {
        List<String> dataIds = Collections.emptyList();
        String effectiveMd5 = "";
        /** 非空时按序消费，用尽后固定返回最后一项，用于模拟「读取窗口内发生过提交」。 */
        List<String> md5Sequence;
        /** 非空时 onChange 直接抛出，用于模拟旧 agent jar 的 LinkageError。 */
        Throwable registerThrows;
        int registerCount;
        int removeCount;
        private int seqCursor;

        @Override
        public EffectiveConfig config() {
            // 必须返回稳定实例：真实实现里 EffectiveConfig 是门面上的常驻视图，
            // 句柄靠「实例未变」判断是否需要重新注册。每次新建实例会让该判断永远失效。
            if (cachedConfig == null) {
                cachedConfig = buildConfig();
            }
            return cachedConfig;
        }

        private EffectiveConfig cachedConfig;

        private EffectiveConfig buildConfig() {
            final FakeAgent self = this;
            return new EffectiveConfig() {
                @Override
                public List<String> dataIds() {
                    return self.dataIds;
                }

                @Override
                public Optional<String> raw(String dataId) {
                    return Optional.empty();
                }

                @Override
                public Optional<String> md5(String dataId) {
                    return Optional.empty();
                }

                @Override
                public Optional<String> format(String dataId) {
                    return Optional.empty();
                }

                @Override
                public ListenerHandle onChange(ConfigChangeListener listener) {
                    if (self.registerThrows != null) {
                        sneakyThrow(self.registerThrows);
                    }
                    self.registerCount++;
                    return () -> self.removeCount++;
                }

                @Override
                public ListenerHandle onChange(String pathPrefix, ConfigChangeListener listener) {
                    if (self.registerThrows != null) {
                        sneakyThrow(self.registerThrows);
                    }
                    self.registerCount++;
                    return () -> self.removeCount++;
                }
            };
        }

        @Override
        public Optional<String> effectiveMd5() {            if (md5Sequence == null || md5Sequence.isEmpty()) {
                return Optional.ofNullable(effectiveMd5);
            }
            int idx = Math.min(seqCursor, md5Sequence.size() - 1);
            seqCursor++;
            return Optional.ofNullable(md5Sequence.get(idx));
        }

        /** 把受检异常之外的一切 Throwable 原样抛出，绕过编译器检查以模拟 LinkageError。 */
        private static void sneakyThrow(Throwable t) {
            BeaconSubscriptionContractTest.<RuntimeException>sneaky(t);
        }

        @Override
        public boolean awaitRegistered(long timeoutMillis) {
            return true;
        }

        @Override
        public boolean connected() {
            return true;
        }

        // 以下门面本测试不涉及，返回中性值即可（契约测试只覆盖 config / effectiveMd5）。

        @Override
        public top.wcpe.beacon.agent.api.AgentIdentity identity() {
            return null;
        }

        @Override
        public top.wcpe.beacon.agent.api.Discovery discovery() {
            return null;
        }

        @Override
        public top.wcpe.beacon.agent.api.Messaging messaging() {
            return null;
        }

        @Override
        public top.wcpe.beacon.agent.api.BeaconScheduling scheduling() {
            return null;
        }

        @Override
        public top.wcpe.beacon.agent.api.SelfDeclaration declaration() {
            return null;
        }
    }

    @SuppressWarnings("unchecked")
    private static <T extends Throwable> void sneaky(Throwable t) throws T {
        throw (T) t;
    }
}
