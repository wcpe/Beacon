// 浏览器推送设置 UX（PR-D）：铃铛菜单底部行（紧凑）与运维设置页分区（完整）共用一套逻辑——
// 同一个偏好存储（useNotificationPrefs）+ 同一个权限读取（useNotificationPermission），
// 两处入口天然互相同步。
// 权限三态交互（spec）：
// - default：显「开启提醒」按钮调 requestPermission()，授权后自动置 enabled=true；
// - denied ：禁用开关 + 引导文案（需在浏览器站点设置中解除阻止）；
// - granted：正常开关。unsupported（无 API）降级为说明文案。
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { BellOff, BellRing } from 'lucide-react'

import { Button, Switch } from '@beacon/ui'

import { patchNotificationPrefs, useNotificationPrefs } from '../../state/notification-prefs'
import { useNotificationPermission, type NotificationPermissionState } from './use-notification-permission'

/** 图标选择：推送已生效（总开关开 + 已授权）显 BellRing，其余显 BellOff */
function pushActiveIcon(active: boolean) {
  return active ? BellRing : BellOff
}

/** 申请授权并在通过时自动打开总开关（spec：授权后自动置 enabled=true） */
async function requestAndEnable(requestPermission: () => Promise<NotificationPermissionState>): Promise<void> {
  const result = await requestPermission()
  if (result === 'granted') {
    patchNotificationPrefs({ enabled: true })
  }
}

/**
 * 铃铛菜单底部推送行（紧凑形态）：
 * default 态用「开启提醒」按钮替换开关位（授权后自然过渡为开关）；
 * denied/unsupported 开关禁用或不渲染，只留一行小字引导。
 */
export function PushMenuRow() {
  const { t } = useTranslation()
  const prefs = useNotificationPrefs()
  const { permission, requestPermission } = useNotificationPermission()
  const [requesting, setRequesting] = useState(false)
  const active = prefs.enabled && permission === 'granted'
  const Icon = pushActiveIcon(active)

  return (
    <div className="border-t border-border/60 px-3 py-2" data-slot="push-menu-row" data-permission={permission}>
      <div className="flex items-center gap-2">
        <Icon className={`size-3.5 shrink-0 ${active ? 'text-brand' : 'text-ink-4'}`} aria-hidden />
        <span className="min-w-0 flex-1 truncate text-[12px] font-medium text-ink-2">
          {t('notifications.push.label')}
        </span>
        {permission === 'default' ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            className="h-6 gap-1 px-2 text-[11px]"
            disabled={requesting}
            data-slot="push-enable-button"
            onClick={() => {
              setRequesting(true)
              void requestAndEnable(requestPermission).finally(() => {
                setRequesting(false)
              })
            }}
          >
            {t('notifications.push.enablePrompt')}
          </Button>
        ) : (
          <Switch
            checked={prefs.enabled}
            disabled={permission !== 'granted'}
            aria-label={t('notifications.push.label')}
            data-slot="push-master-switch"
            onCheckedChange={(checked) => {
              patchNotificationPrefs({ enabled: checked })
            }}
          />
        )}
      </div>
      {permission === 'denied' ? (
        <p className="mt-1 text-[10px] leading-4 text-ink-4" data-slot="push-denied-hint">
          {t('notifications.push.deniedHint')}
        </p>
      ) : null}
      {permission === 'unsupported' ? (
        <p className="mt-1 text-[10px] leading-4 text-ink-4" data-slot="push-unsupported-hint">
          {t('notifications.push.unsupported')}
        </p>
      ) : null}
    </div>
  )
}

/**
 * 运维设置页「浏览器通知」分区（完整形态）：
 * 总开关 + 权限状态说明 + 分类子开关（审批事件 / 严重告警；
 * 子开关仅在总开关开且已授权时可交互，禁用期间保留用户选择不清除）。
 */
export default function PushSettingsBlock() {
  const { t } = useTranslation()
  const prefs = useNotificationPrefs()
  const { permission, requestPermission } = useNotificationPermission()
  const [requesting, setRequesting] = useState(false)
  const interactive = prefs.enabled && permission === 'granted'

  return (
    <div className="grid gap-4 rounded-xl border border-border bg-card p-4 shadow-card" data-slot="push-settings-block">
      <div>
        <h3 className="text-[14px] font-semibold text-ink-1">{t('notifications.push.label')}</h3>
        <p className="mt-1 text-sm text-ink-3">{t('notifications.push.desc')}</p>
      </div>

      {/* 总开关行：default 态右侧替换为授权引导按钮 */}
      <div className="flex items-center gap-3 rounded-lg bg-surface-2 px-3 py-2.5">
        {prefs.enabled && permission === 'granted' ? (
          <BellRing className="size-4 shrink-0 text-brand" aria-hidden />
        ) : (
          <BellOff className="size-4 shrink-0 text-ink-4" aria-hidden />
        )}
        <div className="min-w-0 flex-1">
          <p className="text-[13px] font-medium text-ink-1">{t('notifications.push.label')}</p>
          <p className="text-[11px] text-ink-4" data-slot="push-permission-status">
            {permission === 'granted'
              ? t('notifications.push.grantedHint')
              : permission === 'denied'
                ? t('notifications.push.deniedHint')
                : permission === 'unsupported'
                  ? t('notifications.push.unsupported')
                  : t('notifications.push.enableHint')}
          </p>
        </div>
        {permission === 'default' ? (
          <Button
            type="button"
            size="sm"
            disabled={requesting}
            data-slot="push-enable-button"
            onClick={() => {
              setRequesting(true)
              void requestAndEnable(requestPermission).finally(() => {
                setRequesting(false)
              })
            }}
          >
            {t('notifications.push.enablePrompt')}
          </Button>
        ) : (
          <Switch
            checked={prefs.enabled}
            disabled={permission !== 'granted'}
            aria-label={t('notifications.push.label')}
            data-slot="push-master-switch"
            onCheckedChange={(checked) => {
              patchNotificationPrefs({ enabled: checked })
            }}
          />
        )}
      </div>

      {/* 分类子开关：仅总开关开 + 已授权时可交互；不可交互时保留既有选择 */}
      <div className="grid gap-2">
        <p className="text-[11px] font-medium text-ink-4">{t('notifications.push.categories')}</p>
        <label
          className={`flex items-center gap-3 rounded-lg border border-border/60 px-3 py-2 ${interactive ? 'cursor-pointer' : 'opacity-60'}`}
        >
          <Switch
            checked={prefs.approvalEvents}
            disabled={!interactive}
            aria-label={t('notifications.push.approvalEvents')}
            data-slot="push-approval-switch"
            onCheckedChange={(checked) => {
              patchNotificationPrefs({ approvalEvents: checked })
            }}
          />
          <span className="min-w-0 flex-1">
            <span className="block text-[13px] font-medium text-ink-1">{t('notifications.push.approvalEvents')}</span>
            <span className="block text-[11px] text-ink-4">{t('notifications.push.approvalEventsDesc')}</span>
          </span>
        </label>
        <label
          className={`flex items-center gap-3 rounded-lg border border-border/60 px-3 py-2 ${interactive ? 'cursor-pointer' : 'opacity-60'}`}
        >
          <Switch
            checked={prefs.criticalAlerts}
            disabled={!interactive}
            aria-label={t('notifications.push.criticalAlerts')}
            data-slot="push-critical-switch"
            onCheckedChange={(checked) => {
              patchNotificationPrefs({ criticalAlerts: checked })
            }}
          />
          <span className="min-w-0 flex-1">
            <span className="block text-[13px] font-medium text-ink-1">{t('notifications.push.criticalAlerts')}</span>
            <span className="block text-[11px] text-ink-4">{t('notifications.push.criticalAlertsDesc')}</span>
          </span>
        </label>
      </div>
    </div>
  )
}
