// 通知中心文案（铃铛迷你中心 + /notifications 全量页）：审批闭环事件的本地化渲染。
// 后端只存结构化快照（type+summary+reason），标题与类型文案全部由前端按 type 渲染。
export const notifications = {
  // 页面标题（/notifications 页大标题与浏览器标签共用）
  title: '通知中心',
  // /notifications 页说明：交代深链与已读语义
  pageDesc: '审批闭环事件的操作员收件箱。点击通知行标记已读并跳转到关联对象；告警类运维信号在告警事件页处理。',
  // 铃铛下拉的双 Tab
  tabs: {
    notifications: '通知',
    alerts: '告警',
  },
  // 按 type 渲染的本地化标题（行首主标题）
  types: {
    'approval.requested': '新审批申请',
    'approval.decided': '审批已裁决',
    'approval.finished': '审批执行完成',
    'approval.expired': '审批已过期',
  },
  // 通知级别（行内级别徽章）
  level: {
    info: '提示',
    warning: '警告',
    critical: '严重',
  },
  // 已读状态过滤
  status: {
    all: '全部',
    unread: '未读',
    read: '已读',
  },
  // 类型过滤
  filterStatus: '已读状态',
  filterType: '通知类型',
  // 操作
  actions: {
    markRead: '标记已读',
    markAllRead: '全部已读',
    viewAll: '查看全部',
    openRef: '查看详情',
  },
  // 空态（按过滤状态区分）
  empty: '暂无通知',
  emptyUnread: '没有未读通知',
  emptyRead: '没有已读通知',
  loading: '加载中…',
  loadError: '通知加载失败',
  // 列表卡标题与计数
  listTitle: '通知列表',
  total: '共 {{total}} 条',
  // 全部已读反馈
  readAllDone: '已将 {{count}} 条通知标记为已读',
  readAllNoop: '没有未读通知',
  // 未读视觉锚点（读屏用；视觉上是小圆点）
  unreadMark: '未读',
  // 相对时间（扫读用；绝对时间放悬浮提示）——与审批页同分档，输出跟随字典语言
  timeAgo: {
    justNow: '刚刚',
    minutes: '{{count}} 分钟前',
    hours: '{{count}} 小时前',
    days: '{{count}} 天前',
  },
} as const
