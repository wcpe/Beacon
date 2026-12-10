// English notification-center copy, mirroring the simplified-Chinese source key for key.
// The backend stores structured snapshots only (type+summary+reason); titles render client-side by type.
export const notifications = {
  title: 'Notifications',
  pageDesc:
    'Operator inbox for approval lifecycle events. Click a row to mark it read and jump to the linked object; operational alerts are handled on the alert events page.',
  tabs: {
    notifications: 'Notifications',
    alerts: 'Alerts',
  },
  types: {
    'approval.requested': 'New approval request',
    'approval.decided': 'Approval decided',
    'approval.finished': 'Approval finished',
    'approval.expired': 'Approval expired',
  },
  level: {
    info: 'Info',
    warning: 'Warning',
    critical: 'Critical',
  },
  status: {
    all: 'All',
    unread: 'Unread',
    read: 'Read',
  },
  filterStatus: 'Read status',
  filterType: 'Notification type',
  actions: {
    markRead: 'Mark read',
    markAllRead: 'Mark all read',
    viewAll: 'View all',
    openRef: 'Open detail',
  },
  empty: 'No notifications yet',
  emptyUnread: 'No unread notifications',
  emptyRead: 'No read notifications',
  loading: 'Loading…',
  loadError: 'Failed to load notifications',
  listTitle: 'Notification list',
  total: '{{total}} total',
  readAllDone: 'Marked {{count}} notifications as read',
  readAllNoop: 'No unread notifications',
  unreadMark: 'Unread',
  timeAgo: {
    justNow: 'just now',
    minutes: '{{count}} min ago',
    hours: '{{count}} hr ago',
    days: '{{count}} d ago',
  },
  // Browser push (PR-D): shared by the bell menu footer row and the ops settings section.
  push: {
    label: 'Browser push',
    desc: 'Get browser notifications for new events while the page is in the background',
    enablePrompt: 'Enable alerts',
    enableHint: 'Browser permission is required before push can work',
    deniedHint: 'Notifications are blocked by the browser. Unblock this site in browser settings and reload the page.',
    unsupported: 'This browser does not support the Notification API',
    grantedHint: 'Permission granted. Notifications fire only while the page is hidden.',
    categories: 'Categories',
    approvalEvents: 'Approval events',
    approvalEventsDesc: 'Lifecycle notifications for approval requests, decisions, executions and expirations',
    criticalAlerts: 'Critical alerts',
    criticalAlertsDesc: 'Critical-level alert events (e.g. instances going dark)',
    alertTitle: 'Critical alert: {{subject}}',
    settingsSection: 'Browser notifications',
  },
} as const
