package top.wcpe.beacon.agent.core.transport

/** 单次请求的取消信号。停止与创建 HTTP 调用可以并发，先取消时后绑定的调用也不会发出。 */
class HttpCancellation {
    private var cancelled = false
    private var action: (() -> Unit)? = null

    fun bind(cancelCall: () -> Unit) {
        synchronized(this) {
            if (!cancelled) {
                check(action == null) { "取消信号不能由多个请求共享" }
                action = cancelCall
                return
            }
        }
        cancelCall()
    }

    fun cancel() {
        val callback =
            synchronized(this) {
                cancelled = true
                action.also { action = null }
            }
        callback?.invoke()
    }
}
