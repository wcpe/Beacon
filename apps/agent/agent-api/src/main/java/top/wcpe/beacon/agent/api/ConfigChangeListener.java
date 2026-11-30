package top.wcpe.beacon.agent.api;

import java.util.Set;

/**
 * 有效配置变更回调。
 *
 * <p><b>线程</b>：回调通常由 agent 的异步线程池执行，<b>但也可能在派发调用方线程上内联执行</b>——
 * 当重载超时预算被关闭（{@code config-reload-timeout-ms <= 0}）且未注入执行器时，
 * 派发会退化为内联，回调随即在交付命令执行线程上跑。因此<b>不要在回调里做重活</b>，
 * 请自行切到业务线程；阻塞超过重载超时会被计为本次重载失败。</p>
 *
 * <p><b>并发</b>：同一监听器实例可能被并发调用（批量派发与后续 reload 可能重叠），
 * 实现需保证线程安全 / 可重入。</p>
 *
 * <p><b>异常</b>：抛出的异常会被 agent 捕获并计为本次重载失败，不会外抛打断调用方；
 * 需要回传失败原因时请改用 {@link ReportingConfigChangeListener}。</p>
 */
public interface ConfigChangeListener {

    /**
     * @param changedDataIds 本次变更的 dataId 集合
     *                       <p><b>只读</b>：该集合可能与其它监听器共享同一实例（无前缀注册时会原样透传，
     *                       不做拷贝），且多个监听器是并发派发的。请勿对其 add / remove / clear，
     *                       否则会污染同一批其它插件的入参，并破坏本次重载报告的数据。</p>
     * @param newMd5         变更后整体 md5（小写 hex）
     */
    void onConfigChanged(Set<String> changedDataIds, String newMd5);
}
