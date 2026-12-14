export { default as AnchorRailLayout, AnchorSectionBlock, type AnchorSection } from './components/AnchorRailLayout'
export { default as AsyncSection } from './components/AsyncSection'
export { default as CardActionLink, type CardActionLinkProps } from './components/CardActionLink'
export { default as DataTable, type DataTableColumn } from './components/DataTable'
export { default as DestructiveConfirmDialog } from './components/DestructiveConfirmDialog'
export { default as JumpValue, type JumpValueProps } from './components/JumpValue'
export { default as MarkdownLite } from './components/MarkdownLite'
export { default as SectionHeader } from './components/SectionHeader'
export { default as SummaryStrip, type SummaryItem, type SummaryTone } from './components/SummaryStrip'
export { CardGridSkeleton, FormSkeleton, TableSkeleton, TileGridSkeleton } from './components/skeletons'
export { default as GaugeRing } from './components/dashboard/GaugeRing'
export { default as HealthBar, type HealthSegment } from './components/dashboard/HealthBar'
export { default as IconStat } from './components/dashboard/IconStat'
export { default as KpiCard, type KpiTone, type KpiTrend } from './components/dashboard/KpiCard'
export {
  // 组件名与上面的 KpiTrend（趋势方向）区分开：同名导出会让消费者拿到哪一个取决于顺序
  default as KpiTrendCard,
  type KpiTrendPoint,
  type KpiTrendProps,
  type KpiTrendSummaryRow,
} from './components/dashboard/KpiTrend'
export { default as MiniSparkline } from './components/dashboard/MiniSparkline'
export {
  countLevel,
  levelRing,
  levelSoft,
  levelSolid,
  levelText,
  ratioLevel,
  statusLevel,
  type HealthLevel,
} from './components/dashboard/health'

export {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogMedia,
  AlertDialogOverlay,
  AlertDialogPortal,
  AlertDialogTitle,
  AlertDialogTrigger,
} from './components/ui/alert-dialog'
export { Badge, badgeVariants } from './components/ui/badge'
export { Button, buttonVariants } from './components/ui/button'
export {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from './components/ui/card'
export { Checkbox } from './components/ui/checkbox'
export {
  Collapsible,
  CollapsibleChevron,
  CollapsibleContent,
  CollapsibleTrigger,
  SectionLabel,
} from './components/ui/collapsible'
export { Combobox, type ComboboxOption, type ComboboxProps } from './components/ui/combobox'
export {
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogOverlay,
  DialogPortal,
  DialogTitle,
  DialogTrigger,
} from './components/ui/dialog'
export {
  DropdownMenu,
  DropdownMenuCheckboxItem,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuPortal,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuShortcut,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from './components/ui/dropdown-menu'
export { Input } from './components/ui/input'
export { Label } from './components/ui/label'
export { PageHeader } from './components/ui/page-header'
export { ScrollArea, ScrollBar } from './components/ui/scroll-area'
export {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectLabel,
  SelectScrollDownButton,
  SelectScrollUpButton,
  SelectSeparator,
  SelectTrigger,
  SelectValue,
} from './components/ui/select'
export { Separator } from './components/ui/separator'
export {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from './components/ui/sheet'
export { Skeleton } from './components/ui/skeleton'
export { Switch } from './components/ui/switch'
export { Toaster } from './components/ui/sonner'
export { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from './components/ui/table'
export { Tabs, TabsContent, TabsList, TabsTrigger, tabsListVariants } from './components/ui/tabs'
export { Textarea } from './components/ui/textarea'
export {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from './components/ui/tooltip'
export { cn } from './lib/utils'
