// 审批中心统一的「文档」入口：页头右侧操作区里的一个描边小按钮，点击在新窗口打开对应章节。
//
// 只做「跳到文档」一件事：按钮文字走 i18n（delivery.approvals.docButton），
// 页面功能的解释由 PageHeader 的 description 承担，这里不再叠一层悬停提示。
//
// 锚点约定：文档正文的目标标题都加了显式英文 id（如 `## 3. 审批生命周期与 MCP {#approvals}`），
// 因此这里只拼英文锚点，标题措辞以后再改也不会把这些链接改断。
import { ExternalLink } from 'lucide-react'
import { useTranslation } from 'react-i18next'

import { Button } from '@beacon/ui'

// 使用者文档站（Docusaurus，路由前缀 /docs；只有 wiki 等使用者文档进站）
const DOCS_WIKI = 'https://beacon.wcpe.top/docs/wiki'
// 审批中心 → 文档章节
const APPROVALS_DOC = `${DOCS_WIKI}/approval-lifecycle-and-mcp#approvals`

export default function DocHelp() {
  const { t } = useTranslation()
  return (
    <Button asChild variant="outline" size="sm">
      {/* 链接即按钮本体：键盘 Enter 可直接打开，外链图标提示会开新窗口 */}
      <a href={APPROVALS_DOC} target="_blank" rel="noreferrer">
        {t('delivery.approvals.docButton')}
        <ExternalLink className="size-3.5" aria-hidden />
      </a>
    </Button>
  )
}
