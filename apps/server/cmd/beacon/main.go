// 命令 beacon 是控制面入口：装配依赖并启动 HTTP 服务。
package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"gorm.io/gorm"

	beacon "github.com/wcpe/Beacon"

	"github.com/wcpe/Beacon/apps/server/internal/auth"
	"github.com/wcpe/Beacon/apps/server/internal/authz"
	"github.com/wcpe/Beacon/apps/server/internal/config"
	"github.com/wcpe/Beacon/apps/server/internal/embedweb"
	"github.com/wcpe/Beacon/apps/server/internal/handler"
	"github.com/wcpe/Beacon/apps/server/internal/httpx"
	"github.com/wcpe/Beacon/apps/server/internal/metrics"
	"github.com/wcpe/Beacon/apps/server/internal/pkg/lockguard"
	"github.com/wcpe/Beacon/apps/server/internal/pkg/log"
	"github.com/wcpe/Beacon/apps/server/internal/repository"
	"github.com/wcpe/Beacon/apps/server/internal/runtime"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/alert"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/bootwatch"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/healthview"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/longpoll"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/metricwindow"
	"github.com/wcpe/Beacon/apps/server/internal/runtime/roster"
	"github.com/wcpe/Beacon/apps/server/internal/secret"
	"github.com/wcpe/Beacon/apps/server/internal/server"
	"github.com/wcpe/Beacon/apps/server/internal/service"
	"github.com/wcpe/Beacon/apps/server/internal/store"
	"github.com/wcpe/Beacon/apps/server/internal/update"
	"github.com/wcpe/Beacon/apps/server/internal/version"
)

func main() {
	// 单进程自替换模型（FR-119，见 ADR-0053）：正常退出与自替换重启均返回 nil（exit 0），致命错误 exit 1。
	// 进程崩溃的自动重启交外部监督（docker restart / systemd Restart=，见 docs/OPERATIONS.md）。
	if err := run(); err != nil {
		slog.Error("Beacon 退出", "错误", err)
		os.Exit(1)
	}
}

// keyDirectoryForDatabase 返回控制面持久数据目录同级的密钥目录。
func keyDirectoryForDatabase(database config.DatabaseConfig) (string, error) {
	if database.Driver == "sqlite" {
		dsn := strings.TrimPrefix(database.DSN, "file:")
		if index := strings.IndexByte(dsn, '?'); index >= 0 {
			dsn = dsn[:index]
		}
		if strings.TrimSpace(dsn) == "" || dsn == ":memory:" {
			return "", fmt.Errorf("sqlite 内存数据库不能持久化加密密钥")
		}
		absolute, err := filepath.Abs(dsn)
		if err != nil {
			return "", fmt.Errorf("解析 sqlite 数据文件目录失败: %w", err)
		}
		return filepath.Join(filepath.Dir(absolute), "secrets"), nil
	}
	workingDirectory, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("读取控制面数据目录失败: %w", err)
	}
	return filepath.Join(workingDirectory, "secrets"), nil
}

// prepareStartup 完成服务装配前的自替换检查、首启配置释放与环境加载。
func prepareStartup(cfgPath, selfPath string, selfErr error) error {
	if selfErr != nil {
		slog.Warn("解析自身可执行路径失败，跳过换版自检与自替换", "错误", selfErr)
	} else {
		update.CheckAndAutoRollback(selfPath)
	}

	released, err := config.EnsureConfigFile(cfgPath, beacon.ConfigExampleYAML)
	if err != nil {
		return err
	}
	if released {
		slog.Warn("首次启动：已释放 config.yml（含随机管理员口令与签名密钥，sqlite 可直接运行），请打开它查看 auth.password 后登录管理台", "文件", cfgPath)
	}
	return config.LoadDotEnv(".env")
}

func loadRunConfig(cfgPath string) (config.Config, string, error, error) {
	selfPath, selfErr := os.Executable()
	if err := prepareStartup(cfgPath, selfPath, selfErr); err != nil {
		return config.Config{}, "", selfErr, err
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return config.Config{}, "", selfErr, err
	}
	return cfg, selfPath, selfErr, nil
}

// mcpApprovalDecideEnabled 判定是否放行 MCP 机器主体的审批决定能力（FR-223）：
// 仅当 MCP 入口启用且显式开启 mcp.allow-approval-decide 时成立；抽出以免 run 判定点越限。
func mcpApprovalDecideEnabled(cfg config.MCPConfig) bool {
	return cfg.Enabled && cfg.AllowApprovalDecide
}

// mcpProductionModeEnabled 判定是否进入 MCP 生产模式（FR-237）：
// 仅当 MCP 入口启用且显式开启 mcp.production-mode 时成立；
// 与 mcpApprovalDecideEnabled 同口径抽出，避免 run 判定点越限。
func mcpProductionModeEnabled(cfg config.MCPConfig) bool {
	return cfg.Enabled && cfg.ProductionMode
}

// configureMCPApprovalPolicy 只在启动时装配三个独立的开关，不从非生产状态推导开发模式。
func configureMCPApprovalPolicy(cfg config.MCPConfig, developmentMode bool, registry *authz.ApprovalRegistry) {
	auth.SetMCPApprovalDecide(mcpApprovalDecideEnabled(cfg))
	auth.SetMCPProductionMode(mcpProductionModeEnabled(cfg))
	if cfg.DevelopmentModeEnabled(developmentMode) {
		registry.SetMCPDevelopmentPolicy(server.MCPDevelopmentOperationAllowed)
		slog.Warn("MCP 开发免审已开启：本部署已授权的 MCP 新申请将自动执行，包含关键风险操作，仅限隔离开发环境")
	}
}

// 旧配置保留显式的单连接限制，仅在启动时提醒，不输出数据库路径或连接串。
func logSQLitePoolHint(db config.DatabaseConfig) {
	if !db.IsSingleConnectionSQLiteFile() {
		return
	}
	defaults := config.Default().Database
	slog.Warn("文件型 SQLite 仅配置一个连接，并发请求可能排队；请评估调整连接池并重启",
		"建议最大连接数", defaults.MaxOpenConns, "建议最大空闲连接数", defaults.MaxIdleConns)
}

// logDevelopmentMode 在全局开发模式开启时打一行启动警示（启动项，运行时不可热改）。
func logDevelopmentMode(enabled bool) {
	if enabled {
		slog.Warn("全局开发模式已开启（development-mode=true）：仅限隔离开发环境，部分功能会放宽人工步骤")
	}
}
func runApprovalWorker(ctx context.Context, worker *service.ApprovalWorker) {
	if err := worker.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("审批执行器异常退出", "错误", err)
	}
}

// run 完成配置加载、依赖装配与服务启动，返回首个致命错误。
func run() error {
	options, err := parseCLI(os.Args[1:], os.Stderr)
	if err != nil {
		return err
	}
	if options.showVersion {
		_, err = fmt.Fprintln(os.Stdout, version.Version)
		return err
	}

	// 进程启动时间：供控制面自身状态页眉计算运行时长（FR-33）。在 run 入口记录，尽量贴近真实启动点。
	startedAt := time.Now().UTC()

	cfg, selfPath, selfErr, err := loadRunConfig(options.configPath)
	if err != nil {
		return err
	}

	log.Setup(cfg.Log.Level)
	slog.Info("Beacon 控制面启动中", "版本", version.Version, "监听地址", cfg.HTTPAddr)
	logSQLitePoolHint(cfg.Database)

	// 管理面鉴权：单操作者认证器（凭据/密钥走配置，env 注入）
	authn, err := auth.New(cfg.Auth.Username, cfg.Auth.Password, cfg.Auth.Secret,
		time.Duration(cfg.Auth.TokenTTLSec)*time.Second)
	if err != nil {
		return err
	}

	db, err := store.Open(cfg.Database)
	if err != nil {
		return err
	}
	defer store.Close(db)
	if err := service.ReconcileSystemExecutions(db, selfPath, version.Version); err != nil {
		return fmt.Errorf("对账系统执行记录失败: %w", err)
	}
	update.SetUpdateSuccessObserver(func(targetVersion string) {
		if err := service.MarkSystemExecutionSucceeded(db, targetVersion); err != nil {
			slog.Error("写入系统升级成功对账失败", "目标版本", targetVersion, "错误", err)
		}
	})

	// 装配：repository → service → handler（手工注入，不引 DI 框架）
	auditRepo := repository.NewAuditLogRepository(db)

	// 运维设置 store（FR-61，见 ADR-0038）：热改项真源由 config.yml 移到 DB store。
	// 启动载入全量缓存 + 首启种子（store 缺该 key 才用 config.yml 值填），之后 store 为热改项真源。
	// 须在各热改消费者（健康扫描 / 采样 / 长轮询 / 告警 / 反向抓取）装配前就绪并注入。
	settingsService, err := service.NewSettingsService(db, repository.NewSettingRepository(db), auditRepo)
	if err != nil {
		return err
	}
	if err := settingsService.SeedFromConfig(cfg); err != nil {
		return err
	}
	// 回放「锁内 DB 访问守卫」开关（code review P2-3）：该设置经 Update 热改时只推原子标志、
	// 不落任何进程外状态；若启动时不按 store 现值回放，则「热开 → 重启」后设置页仍显示 true
	// 而守卫实际关闭——运维据显示值判断防护已开，是典型的静默背离。
	lockguard.SetEnabled(settingsService.GetBool(service.SettingLockDBGuardEnabled))
	settingsHandler := handler.NewSettingsHandler(settingsService)

	// 热冷归档核心（FR-151，见 ADR-0066）：第二个独立归档连接 + 任务表 + 后台工作器。
	// 归档库不可达时降级——archiveDB=nil，overview 标不可用、拒绝创建任务，绝不阻断控制面启动（fail-static）。
	archiveDB, archiveInfo := openArchiveConn(cfg.Database, cfg.Archive)
	defer store.Close(archiveDB) // nil 安全（不可达降级时 archiveDB=nil）
	archiveService := service.NewArchiveService(db, archiveDB, archiveInfo,
		repository.NewArchiveJobRepository(db), settingsService, auditRepo)
	// 「持锁期间 DB 访问」守卫的第二份装配（P1-3）：归档域的三处锁内 DB（CreateJob / RetryJob /
	// CancelJob）此前落在观测面之外，故「系统性防护」在第二处服务上不成立。这里补挂一份，
	// 同样默认关、经 debug.lock-db-guard-enabled 热开，装配失败只记日志（见方法内说明）。
	archiveService.AttachLockDBGuard()
	// 归档管理面 handler（FR-153，见 spec §5）：挂 /admin/v2/archive/*，薄接 archiveService。
	v2ArchiveHandler := handler.NewV2ArchiveHandler(archiveService)

	nsRepo := repository.NewNamespaceRepository(db)
	// 环境服务（含改名 / 删除守卫，FR-53）依赖注册表 / zone 指派 / 配置仓库查在用数据，
	// 故其构造延后到 registry、assignRepo、configRepo 就绪之后（见下方）。

	// agent 运行配置下发（FR-277）：两级作用域（namespace 默认 + server 覆盖）的读写 + 审计，
	// 挂 /admin/v2/agent-settings（管理面）与 /beacon/v2/agent/settings（数据面拉取）。
	// 与 setting 表分开：那张是控制面自身热改项，语义与安全边界都不同（见 model.AgentSetting 注释）。
	agentSettingsService := service.NewAgentSettingsService(db, repository.NewAgentSettingRepository(db), auditRepo, nsRepo)
	v2AgentSettingsHandler := handler.NewV2AgentSettingsHandler(agentSettingsService)
	agentSettingsHandler := handler.NewAgentSettingsHandler(agentSettingsService)

	// 审批凭据加密密钥由数据目录同级 secrets 持久文件统一管理；目录或文件异常时拒绝启动。
	keyDirectory, err := keyDirectoryForDatabase(cfg.Database)
	if err != nil {
		return err
	}
	credentialCipher, err := secret.LoadOrCreateCipher(filepath.Join(keyDirectory, "approval-credential-encryption.key"))
	if err != nil {
		return err
	}

	assignRepo := repository.NewZoneAssignmentRepository(db)
	// 实例区服归属真源（server.zone_id）：注册回填与归属查询都读它；旧 zone_assignment 已退役
	placementRepo := repository.NewServerPlacementRepository(db)
	// 主动下线拒绝态（FR-49）：server_offline 仓库，供注册前查拒绝表与下线/取消下线落库
	offlineRepo := repository.NewServerOfflineRepository(db)

	// 注册/健康运行态：内存注册表 + 健康扫描（注册/健康的内存真源）
	registry := runtime.NewRegistry()

	// 环境服务（FR-53）：registry / placementRepo 就绪后构造，供删除守卫查在用数据
	nsService := service.NewNamespaceService(db, nsRepo, placementRepo, registry, auditRepo)
	if err := nsService.SeedDefaults(); err != nil {
		return err
	}
	nsHandler := handler.NewNamespaceHandler(nsService)
	v2ControlPlaneService := service.NewV2ControlPlaneService(db)
	v2ControlPlaneService.SetRuntimeRegistry(registry)
	v2ControlPlaneHandler := handler.NewV2ControlPlaneHandler(v2ControlPlaneService)
	topologyApplyHandler := handler.NewTopologyApplyHandler(service.NewTopologyApplyService(db))

	// env 展示维度（FR-178，见 v2-zone-authority.md §3.4/§4.1）：env 增删改 + 整体替换 env→namespace 映射。
	// env 是纯展示 / 过滤维度，不参与隔离判定 / 调度 / 配置作用域链；复用 nsRepo 解析映射 namespace 名与校验存在性。
	envService := service.NewEnvService(db, repository.NewEnvRepository(db), nsRepo, auditRepo)
	envHandler := handler.NewEnvHandler(envService)

	// 心跳周期为启动项；注册守卫和回包与健康扫描共用运行时阈值。
	heartbeatInterval := time.Duration(cfg.Health.HeartbeatIntervalSec) * time.Second
	currentTTL := func() time.Duration {
		return time.Duration(settingsService.GetInt(service.SettingHealthTTLSec)) * time.Second
	}

	// 告警事件留痕（FR-89，ADR-0041）：把每条告警额外落 alert_event 供管理台「事件」页历史信息流。
	alertEventService := service.NewAlertEventService(db, repository.NewAlertEventRepository(db), auditRepo)

	// 站内通知中心（PR-C）：操作员单收件箱真源 + 审批闭环产生器挂钩 + 进程内 SSE 变更推送。
	// 与 alert_event 正交不混表：告警记系统健康事实，通知记工作流状态变化（铃铛双 Tab 并存）。
	notificationService := service.NewNotificationService(db, repository.NewNotificationRepository(db), auditRepo)

	// 并发身份冲突检测（FR-177，spec §4.5）：bootId 活跃注册表（进程内真源，map+锁，不引中间件）+
	// 冲突窗口从设置 store 热读 + 冲突告警复用告警留痕出口。装配后 register/report 路径即启用往复检测。
	bootRegistry := bootwatch.New()
	v2ControlPlaneService.SetConflictWatch(
		bootRegistry,
		func() time.Duration {
			return time.Duration(settingsService.GetInt(service.SettingIdentityConflictWindowSec)) * time.Second
		},
		alertEventService,
	)
	// 健康告警通道（FR-28，ADR-0019）：站内信常驻；webhook 通道恒挂载、靠设置 store 的 url 空与否动态启停（FR-61）；
	// persist 通道把告警额外留痕（FR-89，落库失败仅 WARN、不阻断扫描，见 Dispatcher 兜错）。
	inbox := alert.NewInboxAlerter(cfg.Alert.InboxCapacity)
	// 先留痕再请求外部通道，避免慢回调期间实例已恢复而事件还未写入。
	alertChannels := []alert.Alerter{inbox, alert.NewPersistAlerter(alertEventService), alert.NewWebhookAlerter(settingsService)}
	// 健康告警分发器提到变量：关停时要 drain，不能让它随进程退出静默吞掉最后一批告警。
	healthAlertDispatcher := alert.NewDispatcher(alertChannels...)
	// 健康阈值 / 扫描周期由健康扫描器每轮从设置 store 读、热生效（FR-61）。
	healthScanner := runtime.NewHealthScanner(
		registry, settingsService, healthAlertDispatcher)

	// 可观测性指标（注册/健康 gauge 抓取时读内存注册表；发布/推送 counter 由事件处自增，见 ADR-0020）
	metricsSet := metrics.New(registry)

	instanceService := service.NewInstanceService(db, registry, placementRepo, offlineRepo, auditRepo, heartbeatInterval, currentTTL())
	instanceService.SetTTLProvider(currentTTL)
	// 机器注册通道（FR-222，见 specs/internal-trust-channel.md）：默认关闭；仅显式开启时，受信内部调用方
	// （命中 X-Beacon-Token 共享 token，由 agentTokenMiddleware 判定并透传）经 v1 数据面挂载端点
	// /beacon/v1/agent/data-plane/attach（FR-233 更名后的规范路径，见 ADR-0084；旧名
	// /beacon/v1/agent/register 为兼容别名，同组同 handler）提交的注册才直落 active 并绑定 serverId。
	// 启动校验（config.validate）已保证开启时 agent-token 为强随机值；
	// 分配 / 换区 / 默认入口仍走各自审批，不受本开关影响。
	instanceService.SetMachineRegisterAllowed(cfg.MCP.AllowMachineRegister)
	zoneService := service.NewZoneService(db, assignRepo, auditRepo, registry)
	v2ControlPlaneService.SetLegacyZoneService(zoneService)
	// 发现/实例视图按小区默认入口标 zoneDefaultEntry（FR-48）：真源为 v2 server.is_default_entry（ADR-0067），
	// 管理台分配勾选 / toggle 的默认入口经此下发给 BC fallback 注入。
	instanceService.SetDefaultEntryResolver(v2ControlPlaneService.DefaultEntryServerIDs)
	instanceService.SetLobbyClusterMemberResolver(v2ControlPlaneService.LobbyClusterMemberServerIDs)

	// 负载指标看板（FR-32，ADR-0023）：metric_sample 仓库 + 服务（聚合实时读注册表、趋势查库降采样）
	metricRepo := repository.NewMetricSampleRepository(db)
	metricService := service.NewMetricService(registry, metricRepo)
	metricHandler := handler.NewMetricHandler(metricService)
	// 采样器：按间隔对在线实例采样落库 + 按保留期清理（开关 / 间隔 / 保留期从设置 store 读、热生效，FR-61）。
	// 恒启动常驻：每轮读 metric.enabled，false 则跳过本轮采样 / 清理（不再启动期一次性决定起不起）。
	metricSampler := service.NewMetricSampler(registry, metricRepo, settingsService)

	// 控制面自身状态页眉（FR-33）：DB 连通经底层连接池 Ping（不经 GORM 业务路径），在线实例数读内存注册表。
	// 注意这里取的是**原生池**（GetDBConn 的逃生口）：它仍供自观测页读池统计（Stats 是非阻塞的）。
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("获取底层连接池失败: %w", err)
	}
	// 进程 CPU% 采样器（gopsutil）：后台每 5 秒采样一次写入内存，端点请求只读缓存，
	// 不再每次现算（避免基线随请求间隔漂移导致失真，也省掉请求路径上的系统调用）。
	cpuSampler := service.NewGopsutilCPUSampler()
	// 关停时停掉后台采样协程（Stop 可重复调用、对 nil 采样器安全）：
	// 此前 Stop 全仓只有测试调用，后台 ticker 协程只能随进程退出被 OS 回收，
	// 自更新 / 回滚重启路径下同一进程内的协程生命周期也不受控。
	// 接在这里（run 返回前执行）的语义是「HTTP 已优雅关停、协程仍在运行」，正是设计要求的位置。
	defer cpuSampler.Stop()
	// 连通探测注入**带预算**的探测器（P1-1）：原生 `(*sql.DB).Ping()` 在池被占满时无界等待，
	// 而本端点恰是排障时最需要可用的——事故症状会在这里原样复现。经 store.NewBoundedPinger
	// 拿到包装层（继承 call 预算），拿不到时它自行回退到原生池的 PingContext（仍可被 ctx 中断）。
	// 采样器启用状态从设置 store 读、热生效（FR-61）：metric.enabled 改了页眉即反映新值。
	logDevelopmentMode(cfg.DevelopmentMode)

	systemService := service.NewSystemService(version.Version, startedAt, store.NewBoundedPinger(db), registry,
		func() bool { return settingsService.GetBool(service.SettingMetricEnabled) }, cpuSampler)
	// 全局开发模式供系统状态与前端只读查询；启动期固定，运行期不热改。
	systemService.SetDevelopmentMode(func() bool { return cfg.DevelopmentMode })
	systemHandler := handler.NewSystemHandler(systemService)

	// 流量调度（FR-10）：drain 标记落 DB + 落位建议（query-only），控制面只给决策不执行玩家连接（ADR-0017）
	drainRepo := repository.NewServerDrainRepository(db)
	schedulingService := service.NewSchedulingService(db, drainRepo, auditRepo, registry)
	v2ControlPlaneService.SetLegacySchedulingService(schedulingService)

	// 拓扑 watch（FR-29）：namespace 级唤醒 Hub；实例上线/下线/改派时唤醒订阅方
	topologyHub := longpoll.NewHub()
	// 命令待办（FR-39）：serverId 级唤醒 Hub；建命令时唤醒目标 agent 的 SSE 流
	commandHub := longpoll.NewHub()
	notifier := service.NewChangeNotifier(topologyHub, commandHub)
	notifier.SetMetrics(metricsSet)
	v2ControlPlaneService.SetChangeNotifier(notifier)
	zoneService.SetNotifier(notifier)
	// 实例注册/下线唤醒拓扑 watch；健康扫描转 lost/offline 也唤醒（FR-29）
	instanceService.SetNotifier(notifier)
	healthScanner.SetTopologyNotifier(notifier)
	// FR-232：实例由非 online 恢复为 online（心跳 / 重注册）时自动消解其未恢复告警。
	instanceService.SetRecoverySink(alertEventService)

	// 单条 SSE 推送流（FR-24）：合并拓扑 watch（FR-29）与命令待办通知。
	// 保活间隔取长轮询挂起上限（longpoll.max-hold-ms）：从设置 store 读、热生效（FR-61）。
	streamService := service.NewStreamService(registry, topologyHub, commandHub, settingsService)

	// v1 数据面身份绑定（issue #146）：v1 组只挂共享 token，token 通过仅代表「某台已接入的 agent」，
	// 请求里的 namespace / serverId 又是自报可伪造的。故这些端点在 handler 内各自再取一次 DB 权威身份
	// 并收敛归属，杜绝任一 agent 冒充另一台（顶替心跳、抢别人待办命令）。
	// 注入的校验器与 v2 上报端点同源（service.V2ControlPlaneService.AuthenticateAgentReport）。
	agentHandler := handler.NewAgentHandler(instanceService, settingsService)
	streamHandler := handler.NewStreamHandler(instanceService, streamService)
	agentHandler.SetReportAuthenticator(v2ControlPlaneService)
	streamHandler.SetReportAuthenticator(v2ControlPlaneService)
	// 实例视图渲染健康原因（FR-81）须读当前健康阈值（设置 store 热改项 FR-61），故注入 settingsService。
	instanceHandler := handler.NewInstanceHandler(instanceService, settingsService)
	topologyService := service.NewTopologyService(registry)
	topologyHandler := handler.NewTopologyHandler(topologyService)
	zoneHandler := handler.NewZoneHandler(zoneService, v2ControlPlaneService)
	schedulingHandler := handler.NewSchedulingHandler(schedulingService, v2ControlPlaneService)
	auditService := service.NewAuditService(auditRepo)
	auditHandler := handler.NewAuditHandler(auditService, settingsService)
	alertHandler := handler.NewAlertHandler(inbox)
	alertEventHandler := handler.NewAlertEventHandler(alertEventService)
	authHandler := handler.NewAuthHandler(authn, service.NewAuthAuditService(auditRepo))

	// 管理面 API 密钥（FR-42，见 ADR-0026）：运行时创建/吊销/重置 + 只读角色，落库只存哈希。
	// apiKeyService 同时作为 API 密钥校验器注入鉴权中间件（真源在库、查库比对哈希、不引会话存储）。
	apiKeyRepo := repository.NewAPIKeyRepository(db)
	apiKeyService := service.NewAPIKeyService(db, apiKeyRepo, auditRepo)
	apiKeyService.SetCredentialCipher(credentialCipher)
	apiKeyHandler := handler.NewAPIKeyHandler(apiKeyService)

	// 统一审批核心（FR-206/207）：先落审批请求与审计，再由注册表按 operationKind 调用受控执行适配器。
	approvalRegistry := authz.NewApprovalRegistry()
	approvalService := service.NewApprovalService(db, repository.NewApprovalRequestRepository(db), auditRepo, approvalRegistry)
	// 通知中心产生器挂钩（PR-C）：审批创建 / 决策 / 执行完成 / 过期迁移四个事务点同事务写通知，
	// 写入失败仅 WARN 不阻断审批主流程；变更帧在各事务提交成功后发布。
	approvalService.SetNotificationService(notificationService)
	sensitiveAccessGrants := service.NewSensitiveAccessGrantService(repository.NewSensitiveAccessGrantRepository(db))
	approvalService.SetSensitiveAccessGrantStore(repository.NewSensitiveAccessGrantRepository(db))
	service.RegisterMessagePayloadApprovalAdapter(approvalRegistry, repository.NewMessageRepository(db), sensitiveAccessGrants)
	v2ControlPlaneService.SetApprovalService(approvalService)
	apiKeyService.SetApprovalService(approvalService)
	service.RegisterV2ControlPlaneApprovalAdapters(approvalRegistry, v2ControlPlaneService)
	service.RegisterMCPArchiveApproval(approvalRegistry, archiveService)
	service.RegisterAPIKeyApprovalAdapters(approvalRegistry, apiKeyService)
	// MCP OAuth 客户端的高危生命周期同样只能由审批 worker 应用；协议端点在受信反代配置完成前保持未挂载。
	mcpOAuthService := service.NewMCPOAuthService(db, repository.NewMCPOAuthRepository(db), auditRepo)
	mcpOAuthService.SetApprovalService(approvalService)
	service.RegisterMCPOAuthApprovalAdapters(approvalRegistry, mcpOAuthService)
	mcpOAuthHandler := handler.NewMCPOAuthHandler(mcpOAuthService)
	// MCP 入口部署配置只读视图（启动项、无写入端点）：始终装配，使 MCP 未启用时
	// 管理台也能读到 enabled=false 并展示配置指引。
	mcpConfigHandler := handler.NewMCPConfigHandler(cfg.MCP, cfg.DevelopmentMode, server.MCPToolNames)
	mcpProxyPolicy, err := server.NewMCPProxyPolicy(
		cfg.MCP.Enabled, cfg.MCP.PublicBaseURL, cfg.MCP.TrustedProxyCIDRs,
		server.MCPProxyOptions{
			AllowInsecureInternal: cfg.MCP.AllowInsecureInternal,
			AllowedHosts:          cfg.MCP.AllowedHosts,
		},
	)
	if err != nil {
		return err
	}
	configureMCPApprovalPolicy(cfg.MCP, cfg.DevelopmentMode, approvalRegistry)
	mcpToolRegistry := server.NewMCPToolRegistry(approvalService, apiKeyService, v2ControlPlaneService, settingsService)
	mcpProtocolHandler := server.NewMCPProtocolHandler(mcpProxyPolicy, mcpOAuthService, mcpOAuthService, mcpToolRegistry)
	approvalWorker := service.NewApprovalWorker(approvalService)
	approvalHandler := handler.NewApprovalHandler(approvalService, apiKeyService)
	notificationHandler := handler.NewNotificationHandler(notificationService)

	// 命令仓库 + 服务：承载 agent 共享命令生命周期（拉取 / 过期 / 归属校验），由各业务命令复用。
	// 建命令提交后经 notifier 唤醒目标 agent 的 SSE 流发 command-pending。
	commandRepo := repository.NewAgentCommandRepository(db)
	commandService := service.NewAgentCommandService(db, commandRepo, auditRepo)
	commandService.SetNotifier(notifier)
	mcpToolRegistry.SetAgentCommandService(commandService)
	// Deprecated: 直读改造后，浏览（fs-browse）与实时日志（tail-logs）都不再走「申请-批准-消费」链路，
	// 对应审批入口（RequestBrowseApproval / RequestTailLogsApproval / ConsumeApprovedBrowse / ConsumeApprovedLogs）
	// 已无 handler 调用。这里**保留注册**而不是注销，原因：
	//  1) 库中可能仍存在改造前创建、尚未执行的审批单，注销适配器会让它们执行失败（worker 找不到适配器），
	//      历史单据的落地 / 回放能力随之丢失；
	//  2) 注销后该操作类型从审批中心的操作枚举里消失，历史单据的详情展示会退化成未知操作；
	//  3) 注册本身不产生新单据——没有任何 handler 能创建这类申请，故不会被「批准出永无人消费的审批单」。
	// fs-browse 与 tail-logs 均只保留旧票据兼容注册，新的读取路径走直读与专项审计；
	// 注销适配器会让历史单据执行失败并在审批中心退化为未知操作，故继续保留。
	// 待确认历史单据可下线后再统一注销（属产品决策，不在本次修复范围）。
	service.RegisterAgentCommandApprovalAdapters(approvalRegistry, commandService, sensitiveAccessGrants)
	commandHandler := handler.NewCommandHandler(commandService)
	v2ControlPlaneService.SetDirectoryResyncCommandPort(commandRepo, notifier)
	commandHandler.SetReportAuthenticator(v2ControlPlaneService)

	browseHandler := handler.NewBrowseHandler(commandService, instanceService)
	browseHandler.SetReportAuthenticator(v2ControlPlaneService)

	// 多级灰度文件同步中心（FR-129/FR-131）：当前切片只装配任务真源、目标规划、控制动作与管理台 SSE。
	fileSyncService := service.NewFileSyncService(db, repository.NewFileSyncRepository(db), instanceService, auditRepo, service.NewFileSyncEventHub())
	fileSyncService.SetCommandQueue(commandRepo, notifier)
	fileSyncHandler := handler.NewFileSyncHandler(fileSyncService)
	// v1 数据面四条 file-sync 端点同样要求权威身份：共享 token 下不校验即可用他人 taskId 写清单/灌 blob/改任务状态。
	fileSyncHandler.SetReportAuthenticator(v2ControlPlaneService)

	// 取 agent 日志（FR-88，见 ADR-0040）：编排取自身脱敏日志的命令-回传周期（触发 + 单活跃限速 + 回传转存瞬态 + 查询）。
	// 复用同一 agent_command 通路（tail-logs 类型），命令提交后经 notifier 唤醒目标 agent。
	agentLogService := service.NewAgentLogService(db, commandRepo, auditRepo)
	agentLogService.SetNotifier(notifier)
	agentLogService.SetApprovalService(approvalService)
	agentLogService.SetSensitiveAccessGrants(sensitiveAccessGrants)
	// Deprecated: 日志正文改为直读（/admin/v1/instances/{serverId}/logs 直读 + 专项审计）后，
	// RequestTailLogsApproval / ConsumeApprovedLogs 已无 handler 调用。保留适配器注册仅为兼容
	// 改造前已创建、尚未执行的 tail-logs 审批单（注销会让它们无法落地，且历史单据展示退化为未知操作）。
	// 注册本身不产生新单据——没有入口能创建这类申请。
	service.RegisterAgentLogApprovalAdapter(approvalRegistry, agentLogService, sensitiveAccessGrants)
	agentLogHandler := handler.NewAgentLogHandler(agentLogService, instanceService)
	agentLogHandler.SetReportAuthenticator(v2ControlPlaneService)

	// 控制面自观测页（FR-82）：聚合控制面进程内部运行态——DB 连接池（与 FR-33 同一 sqlDB）、
	// 长轮询四通道挂起数（配置 / 文件 / 拓扑 / 命令 Hub）、注册表规模（按健康状态）、命令队列深度（按状态）。
	// 只读、不参与决策；区别于 FR-33 页眉条与 FR-32 agent 网络负载。
	observabilityService := service.NewObservabilityService(sqlDB, registry, topologyHub, commandHub, commandRepo)

	// P4 指标采样入库（FR-144，见 v2-metrics-health-scheduling.md §4）：agent 5s 批上报 → 接收端只校验 +
	// 更 60s 内存窗口 + 非阻塞入队 → 后台写入池事务批插当日日表。请求 goroutine 不碰 DB、队列满回 429 背压。
	// 60s 窗口是「每实例最新指标」内存真源（独立锁），供后续健康计算与 dashboard 实时读消费。
	// 写入通道按路由键分发（§4.3）：指标 / 健康快照 / 调度决策各注册自己的 flusher、各自攒批互不阻塞。
	metricWindow := metricwindow.New(metricwindow.DefaultCapacity)
	metricSampleV2Repo := repository.NewMetricSampleV2Repository(db)
	asyncDailyWriter := service.NewAsyncDailyWriter()
	service.RegisterFlusher(asyncDailyWriter, service.RouteKindMetricSample, metricSampleV2Repo.FlushDaily)
	metricIngestService := service.NewMetricIngestService(metricWindow, service.MetricSampleEnqueuer{Writer: asyncDailyWriter})
	v2MetricsHandler := handler.NewV2MetricsHandler(metricIngestService)
	// 写入失败累计丢弃计数暴露到 /system 自观测（错误不静默，ADR-0057）。
	observabilityService.SetMetricWriteDiscardCounter(asyncDailyWriter)
	observabilityHandler := handler.NewObservabilityHandler(observabilityService)

	// 控制面自身健康进抓取端点（FR-82 的数据面投影，见 ADR-0091）：
	// 把 /system 自观测页已有的内部运行态（连接池 / 长轮询 / 命令队列 / 写入丢弃）也暴露成
	// Prometheus 指标，使「池枯竭、队列积压、数据被丢弃」这些故障前兆在监控上可见——
	// 此前它们只在管理台页面里，而 Prometheus 抓不到鉴权链内的端点。
	//
	// 关键约束：**抓取路径不触达 DB**。命令队列深度源自一次 DB GROUP BY，而抓取端点
	// 默认无鉴权且不限流，放进抓取路径等于让外部请求速率驱动数据库查询。故这里拆两条路：
	// 内存类字段（连接池 / 长轮询 / 丢弃计数）抓取时现读；命令队列改由后台刷新器周期写缓存。
	//
	// 同理也**不读注册表**：本闭包不输出任何注册表字段（实例数与健康分布由抓取端点上的
	// registryCollector 自己导出，见 metrics 包），故取 SnapshotForScrape 而非
	// SnapshotWithoutCommandCounts——后者的 StatusCounts() 是一次持读锁全表遍历 + map 分配
	// （1000 台实测 54µs），白读一遍只会在每次 scrape 上重复付出。
	metricsSet.SetSelfHealthSource(func() metrics.SelfHealth {
		snap := observabilityService.SnapshotForScrape()
		return metrics.SelfHealth{
			DBPoolMaxOpen:        snap.DBPool.MaxOpenConnections,
			DBPoolOpen:           snap.DBPool.OpenConnections,
			DBPoolInUse:          snap.DBPool.InUse,
			DBPoolIdle:           snap.DBPool.Idle,
			DBPoolWaitCount:      snap.DBPool.WaitCount,
			DBPoolWaitDuration:   float64(snap.DBPool.WaitDurationMs) / 1000, // 毫秒 → 秒（Prometheus 惯例基本单位）
			LongpollTopology:     snap.Longpoll.Topology,
			LongpollCommand:      snap.Longpoll.Command,
			MetricWriteDiscarded: snap.MetricWriteDiscarded,
			// 写入队列深度：429 背压出现前唯一的预警信号（此前只能等数据被丢弃才知道出过问题）。
			// 读的是有界 channel 的 len()，O(1) 且并发安全。
			WriteQueueDepth:    asyncDailyWriter.QueueDepths(),
			WriteQueueCapacity: asyncDailyWriter.QueueCapacity(),
		}
	})
	commandCountRefresher := service.NewCommandCountRefresher(commandRepo, metricsSet)

	// P4b 装配：健康域（FR-147，见 v2-metrics-health-scheduling.md §3.3/§4.4）。
	// 健康权重版本化存储与热更：启动载入最新 rev（表空种子默认配置 rev=1、operator=system），
	// PUT 校验 → 事务内写设置镜像 + 插入新 rev + 写审计 → 提交后内存原子替换（下一轮健康计算生效）。
	healthWeightsService, err := service.NewHealthWeightsService(
		db, repository.NewHealthWeightsRepository(db), repository.NewSettingRepository(db), auditRepo)
	if err != nil {
		return err
	}
	// 健康视图内存真源（§3.6）+ 健康计算轮（§4.4）：每 5s 锁外读 DB 事实、聚合 60s 指标窗口、
	// 整批替换全实例视图；每 6 轮（30s）把全量视图转快照行经异步写入通道落 health_snapshot 日表
	// （flusher 注册必须先于 asyncDailyWriter.Start）。计算轮 goroutine 在下方随关停信号统一启动。
	healthViewStore := healthview.NewStore()
	servingService, err := service.NewServingService(db, registry)
	if err != nil {
		return fmt.Errorf("读取受管节点准入登记失败: %w", err)
	}
	healthViewStore.SetAdmission(servingService.AdmissionReason)
	servingHandler := handler.NewServingHandler(servingService)
	v2ControlPlaneService.SetHealthViews(healthViewStore)
	healthSnapshotRepo := repository.NewHealthSnapshotRepository(db)
	service.RegisterFlusher(asyncDailyWriter, service.RouteKindHealthSnapshot, healthSnapshotRepo.FlushDaily)
	healthComputeService := service.NewHealthComputeService(repository.NewHealthFactsRepository(db),
		metricWindow, healthViewStore, healthWeightsService, service.HealthSnapshotEnqueuer{Writer: asyncDailyWriter},
		alertEventService)
	// 管理面只读查询（§5.2）：实时走内存视图 + 60s 窗口，回放走快照 / 指标日表（缺表跳过、禁隐式建表）。
	healthQueryService := service.NewHealthQueryService(healthViewStore, metricWindow, healthSnapshotRepo, metricSampleV2Repo,
		service.WithServerScopeLookup(repository.NewServerScopeRepository(db)))
	v2ControlPlaneHandler.SetHealthQuery(healthQueryService)
	v2HealthHandler := handler.NewV2HealthHandler(healthQueryService, healthWeightsService, settingsService)
	// FR-230：告警详情聚合内嵌该服近期状态，复用健康查询服务。
	alertEventHandler.SetHealthQuery(healthQueryService)
	// 指标上报响应回填自身健康视图（§5.1 self）：接收端注入视图存储，尚无视图时响应 null。
	metricIngestService.SetHealthViews(healthViewStore)

	// 命令观测 / 审查（FR-104，增强 FR-17/FR-82）：复用同一 commandRepo，只读查询 + 聚合控制面↔agent 命令的双向生命周期。
	// 区别于 FR-82 控制面健康（仅命令队列计数）——本服务把队列升级为逐条 + 历史过滤 + 趋势；绝不带出瞬态敏感内容（投影在 repo 排除）。
	commandObserveService := service.NewCommandObserveService(commandRepo)
	commandObserveHandler := handler.NewCommandObserveHandler(commandObserveService)

	// P4b 装配点：调度域（FR-146）
	// 调度决策日表落库（见 v2-metrics-health-scheduling.md §3.4/§4.3）：决策行复用同一异步写入
	// 通道（sched_decision 路由独立攒批），trace_id 唯一键幂等去重、跨日按 ts_ms 拆表。
	schedDecisionRepo := repository.NewSchedDecisionV2Repository(db)
	service.RegisterFlusher(asyncDailyWriter, service.RouteKindSchedDecision, schedDecisionRepo.FlushDaily)
	// 决策服务在健康视图内存真源上纯内存决策（§4.6，随机决胜用默认时钟种子源）；
	// 健康视图与健康域计算轮填充的 Store 为同一实例（单一真源，§4.5）。
	schedulingV2Service := service.NewSchedulingV2Service(healthViewStore, nil)
	schedulingV2Service.SetDecisionEnqueuer(service.SchedDecisionEnqueuer{Writer: asyncDailyWriter})
	// 准入作用域（FR-244）的判定真源 = 节点自声明标签（FR-243 写进注册表的 `Metadata`）。
	// 只读接入；未装配时带非空作用域的决策请求按 503 报出（当前状态），不静默忽略作用域。
	schedulingV2Service.SetDeclarationLabels(service.RegistryDeclarationLabels{Registry: registry})
	v2SchedHandler := handler.NewV2SchedHandler(schedulingV2Service)
	warmup, err := service.NewDirectoryWarmup(db, registry, currentTTL())
	if err != nil {
		return err
	}
	warmup.Views = healthViewStore
	agentHandler.Warmup, v2SchedHandler.Warmup = warmup, warmup
	v2ControlPlaneService.DirectoryWarmup = warmup
	// 决策记录管理面查询（§5.2）：跨日并表列表 / 详情 / 概览，只读、查询侧不隐式建日表。
	schedDecisionQueryService := service.NewSchedDecisionQueryService(schedDecisionRepo)
	schedDecisionAdminHandler := handler.NewSchedDecisionAdminHandler(schedDecisionQueryService, settingsService)

	// P5a 装配点：连接明细采集（FR-145，见 v2-connection-message-storage.md §3.2/§4.1）。
	// proxy 上报 open/close 事件 → 接收端只校验 + 更内存名册 + 非阻塞入队 → 后台写入池按 conn_id 内嵌时间
	// 事务批插当日日表；同驱动「玩家 → 所在服」名册（供按玩家寻址消息解析）与孤儿会话对账（proxy 重启补 close）。
	connDetailRepo := repository.NewConnDetailRepository(db)
	service.RegisterFlusher(asyncDailyWriter, service.RouteKindConnEvent, connDetailRepo.FlushDaily)
	playerRoster := roster.NewStore()
	connIngestService := service.NewConnIngestService(service.ConnEventEnqueuer{Writer: asyncDailyWriter}, playerRoster, connDetailRepo)
	connIngestService.SetTimingProvider(func() (time.Duration, int) {
		return time.Duration(settingsService.GetInt(service.SettingConnectionClockSkewWarnSec)) * time.Second,
			settingsService.GetInt(service.SettingArchiveRetentionConnDetail)
	})
	v2ConnectionHandler := handler.NewV2ConnectionHandler(connIngestService)

	// P5a 装配点：跨服消息控制面中转（FR-149/150，见 v2-connection-message-storage.md §4.2、ADR-0063）。
	// send 上行 → 内存投递队列（每服有界），poll 长轮询下行，ack 回执；accepted→dispatched→终态状态机
	// 由中转维护、终态一次性经 message_trace 路由把 msg_trace + msg_payload 同事务落库。按玩家寻址查上面的名册，
	// 跨域放行查 v2ControlPlaneHandler 的 namespace_trust(capability=message)。请求 goroutine 全程不碰 DB。
	messageRepo := repository.NewMessageRepository(db)
	service.RegisterFlusher(asyncDailyWriter, service.RouteKindMessageTrace, messageRepo.FlushDaily)
	messageRelay := service.NewMessageRelay(service.MessageRecordEnqueuer{Writer: asyncDailyWriter})
	// 广播寻址（FR-180）复用健康视图内存真源解析当前在线服集合（与调度决策同一份事实，读深拷贝无锁嵌套）。
	messageService := service.NewMessageService(messageRelay, playerRoster, v2ControlPlaneService, healthViewStore)
	v2MessageHandler := handler.NewV2MessageHandler(messageService)

	// P5a 装配点：玩家名册读端点（GET /beacon/v2/agent/player-roster，ADR-0063 决策 4）。
	// 与连接采集 / 跨服消息共用同一份内存名册（单一真源）：返回调用方所属 namespace 的
	// 「玩家名 → 所在 serverId」快照，供 agent 侧 roster() 门面取数并在本地做 zone / 服过滤；
	// 只读内存、不建仓库不落库，故无需 flusher 注册（无写入通道顺序约束）。
	v2RosterHandler := handler.NewV2RosterHandler(playerRoster)

	// MCP 工具调用流水（FR-240，见 mcp-invocation-audit.md §3.5）：middleware 在请求路径上只做
	// 「生成 UUIDv7 + 解析参数顶层键 + 打包一行 + 非阻塞入队」（纯内存、无 DB IO），DB 写全在后台写入协程。
	// 注意装配顺序：flusher 注册必须先于下方 asyncDailyWriter.Start（写入通道的 panic 守卫）。
	mcpInvocationRepo := repository.NewMCPInvocationRepository(db)
	service.RegisterFlusher(asyncDailyWriter, service.RouteKindMCPInvocation, mcpInvocationRepo.FlushDaily)
	mcpInvocationService := service.NewMCPInvocationService(asyncDailyWriter, mcpInvocationRepo)
	mcpInvocationService.SetApprovalReader(repository.NewApprovalRequestRepository(db))
	mcpInvocationHandler := handler.NewMCPInvocationHandler(mcpInvocationService)

	// 连接明细 / 消息元数据 / payload 查看管理面查询装配（FR-145/149/150，见 §5.2）：复用 P5a 的
	// connDetailRepo / messageRepo / auditRepo；查询侧请求 goroutine 可读 DB（读非采集面），但仍走
	// 游标分页 + 逐表短路防全量扫描；payload 受控查看先写 message.payload.view 审计后返回内容。
	connQueryService := service.NewConnQueryService(connDetailRepo)
	v2ConnectionAdminHandler := handler.NewV2ConnectionAdminHandler(connQueryService, settingsService)
	messagePayloadService := service.NewMessagePayloadService(messageRepo, auditRepo)
	messagePayloadService.SetNamespaceRepository(nsRepo)
	messageQueryService := service.NewMessageQueryService(messageRepo)
	v2MessageAdminHandler := handler.NewV2MessageAdminHandler(
		messageQueryService,
		messagePayloadService,
		settingsService,
	)
	v2MessageAdminHandler.SetSensitiveAccessApproval(approvalService, sensitiveAccessGrants)
	mcpToolRegistry.SetSensitiveReadServices(messagePayloadService)
	// 告警事件能力（FR-157 / FR-229 的 MCP 面）：只读列表走 reads，单条 / 批量处置走 registry 直执服务。
	mcpToolRegistry.SetAlertEventService(alertEventService)
	mcpToolRegistry.SetNotificationService(notificationService)
	observationScopeResolver := service.NewObservationScopeResolver(repository.NewEnvRepository(db), nsRepo)
	mcpToolRegistry.SetReadServices(server.NewMCPReadServices(v2ControlPlaneService, topologyService, healthQueryService, messageQueryService, connQueryService, commandObserveService, schedDecisionQueryService, auditService, alertEventService, observationScopeResolver))
	// 工具调用流水写入方（FR-240）：装配在注册表构造之后、HTTP 对外之前；写入不阻塞调用主路径。
	mcpToolRegistry.SetInvocationRecorder(mcpInvocationService)
	v2HealthHandler.SetObservationScopeResolver(observationScopeResolver)
	schedDecisionAdminHandler.SetObservationScopeResolver(observationScopeResolver)
	auditHandler.SetObservationScopeResolver(observationScopeResolver)
	alertHandler.SetObservationScopeResolver(observationScopeResolver)
	alertEventHandler.SetObservationScopeResolver(observationScopeResolver)
	commandObserveHandler.SetObservationScopeResolver(observationScopeResolver)
	v2ConnectionAdminHandler.SetObservationScopeResolver(observationScopeResolver)
	v2MessageAdminHandler.SetObservationScopeResolver(observationScopeResolver)

	// 冷查询双连接注入（FR-152，见 ADR-0066 决策 5）：把 P6a 的归档连接注入 6 个查询 repo，
	// includeArchived 时对热 / 冷两连接同构查询后应用层归并。archiveDB 可能为 nil（不可达降级）——
	// repo 侧 HasArchive 判空，冷查询前上层返 503，绝不静默只返回热库结果（fail-static 不阻断热查询）。
	//
	// 注意：这里注入的是**带运行期预算**（秒级）的连接，对「取连接」「小查询」合适，但不能直接用于
	// 冷查询——冷查询是无 LIMIT 的全区间读，秒级预算会把它变成「不可用」，而 v2-hot-cold-archive §4.4
	// 承诺「可能较慢」。故冷查询的归档侧由 repository 层**按次**绑定长期限
	// （repository.withColdArchiveBudget，见 cold_query.go 的 coldQueryArchiveTimeout）。
	// **不要**改成本处一次性绑定：`WithContext` 绑的 ctx 过期即永久失效，会让冷查询在进程启动
	// N 分钟后全部失败。
	auditRepo.SetArchiveDB(archiveDB)
	metricSampleV2Repo.SetArchiveDB(archiveDB)
	healthSnapshotRepo.SetArchiveDB(archiveDB)
	schedDecisionRepo.SetArchiveDB(archiveDB)
	connDetailRepo.SetArchiveDB(archiveDB)
	messageRepo.SetArchiveDB(archiveDB)

	// 陈旧命令后台清理（FR-39）：周期把创建超期仍未终结的命令标 expired，避免放弃的命令滞留。
	commandSweeper := service.NewCommandSweeper(commandService)
	// 过期审批迁移清理：周期把到期仍 pending 的审批迁移为 expired（与人工惰性过期同事务路径），
	// 避免无人决策的申请长期滞留在 pending 视图。
	approvalExpireSweeper := service.NewApprovalExpireSweeper(approvalService)
	// 失联孤儿告警后台清理（FR-232 降噪）：周期把「不在运行时注册表 + 不在 server 表活动目录 + 超阈值」的实例
	// 未处理告警自动消解（处理外部删除实例留下的永久 open 告警）。在册实例即使离线再久也绝不会被自动关闭。
	alertOrphanSweeper := service.NewAlertOrphanSweeper(
		repository.NewAlertOrphanRepository(db),
		repository.NewAlertEventRepository(db),
		registry,
		settingsService,
	)

	// 控制面在线更新核心（FR-97/FR-119，见 ADR-0044/ADR-0053）：按渠道查 Release → 下载 → SHA256 → 落位 pending → 主进程自替换重启。
	// updateRestartCh 是「更新就绪请求重启」的进程内信号：更新服务落位 pending 成功后关闭它，
	// run 的 select 据此优雅关停后执行自替换（rename 让位 + spawn 新进程），本进程随后退出（exit 0）。
	// 出站经 internal/httpx 工厂（带代理 + 超时，FR-98）；代理地址由触发端点（FR-99）从设置 store 读后传入。
	updateRestartCh := make(chan struct{})
	rollbackCh := make(chan struct{})
	updateService := update.NewService(update.Config{
		// 当前运行版本（候选构建带 -rc.N 后缀，如 "1.5.0-rc.2"）：判新比较与对外展示同源（ADR-0092）。
		CurrentVersion: version.Version,
		PendingPath:    resolvePendingPath(),
		RunPath:        selfPath,
		NewHTTPClient:  httpx.NewClient,
		// 仅关一次：sync.Once 保证多次触发不重复关闭 channel（panic 防护）。
		RequestRestart:  sync.OnceFunc(func() { close(updateRestartCh) }),
		RequestRollback: sync.OnceFunc(func() { close(rollbackCh) }),
		Audit:           auditRepo,
	})
	// HTTP 触发面（FR-99，见 ADR-0044）：把更新核心接到 admin 端点——检查（只读、服务端缓存 + ?force 刷新）/
	// 状态（读内存进度）/ 触发应用（写、readonly 403 + 审计）。渠道 / 代理 / 缓存 TTL 从设置 store 读、热生效（FR-101）。
	updateAPIService := service.NewUpdateService(updateService, settingsService)
	mcpToolRegistry.SetUpdateService(updateAPIService)
	mcpToolRegistry.SetManagementServices(server.MCPManagementServices{
		Inbox:    service.NewMCPObserveInbox(inbox),
		AgentLog: agentLogService,
		Env:      envService, Namespace: nsService, AgentSettings: agentSettingsService, Instances: instanceService,
		Scheduling: schedulingService, Metrics: metricService, Weights: healthWeightsService,
		Archive: archiveService, System: systemService, Observability: observabilityService,
		Invocations: mcpInvocationService,
		FileSync:    fileSyncService,
	})
	updateAPIService.SetApprovalService(approvalService)
	settingsService.SetApprovalService(approvalService)
	// agent 运行配置高危键（override.command-whitelist 等）的下发走审批链路（FR-277 #4）：
	// 注入审批核心并登记执行适配器，缺一不可——只注入不登记会在批准后无处执行，
	// 只登记不注入则申请入口永远拿不到票据。
	agentSettingsService.SetApprovalService(approvalService)
	service.RegisterAgentSettingsApprovalAdapter(approvalRegistry, agentSettingsService)
	service.RegisterSystemOperationApprovalAdapters(approvalRegistry, updateAPIService, settingsService, db)
	updateHandler := handler.NewUpdateHandler(updateAPIService)
	slog.Info("控制面在线更新核心已就绪",
		"初始阶段", string(updateService.Snapshot().Phase), "pending 路径", resolvePendingPath())

	// 内嵌前端：去掉 apps/web/dist 前缀后交给 SPA 处理器
	dist, err := fs.Sub(beacon.WebDist, "apps/web/dist")
	if err != nil {
		return err
	}
	router := server.NewRouter(server.Handlers{
		Serving: servingHandler, Namespace: nsHandler, Env: envHandler, V2: v2ControlPlaneHandler, V2Metrics: v2MetricsHandler, V2Health: v2HealthHandler, V2Sched: v2SchedHandler, V2Connection: v2ConnectionHandler, V2Message: v2MessageHandler, V2Roster: v2RosterHandler, V2ConnectionAdmin: v2ConnectionAdminHandler, V2MessageAdmin: v2MessageAdminHandler, V2Archive: v2ArchiveHandler, V2AgentSettings: v2AgentSettingsHandler, AgentSettings: agentSettingsHandler, SchedDecision: schedDecisionAdminHandler,
		Agent: agentHandler, Stream: streamHandler, Instance: instanceHandler, Topology: topologyHandler, TopologyApply: topologyApplyHandler, Zone: zoneHandler, Scheduling: schedulingHandler,
		Audit: auditHandler, Alert: alertHandler, AlertEvent: alertEventHandler, Metric: metricHandler, System: systemHandler, Observability: observabilityHandler, CommandObserve: commandObserveHandler, Update: updateHandler, Auth: authHandler, APIKey: apiKeyHandler, MCPOAuth: mcpOAuthHandler, MCPConfig: mcpConfigHandler, MCPProtocol: mcpProtocolHandler, MCPInvocation: mcpInvocationHandler, Approval: approvalHandler, Notification: notificationHandler, Command: commandHandler, Browse: browseHandler, FileSync: fileSyncHandler, AgentLog: agentLogHandler, Settings: settingsHandler, HTTPMetrics: metricsSet, Web: embedweb.Handler(dist),
	}, cfg.AgentToken, authn, apiKeyService, auditRepo)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		// ReadTimeout 限制客户端读取请求体的总时间，防止慢速客户端（slowloris）长时间占用连接导致 FD 耗尽。
		// SSE / 长轮询端点无请求体（GET），不受此超时影响。
		ReadTimeout: 30 * time.Second,
		// IdleTimeout 限制 keep-alive 空闲连接的存活时间，防止空闲连接不释放导致连接耗尽。
		// 不设 WriteTimeout：SSE 长连接与长轮询需要无限写时间，全局 WriteTimeout 会误杀这些连接。
		IdleTimeout: 120 * time.Second,
	}

	// 抓取端点独立监听（见 ADR-0090）。构造细节见 newMetricsServer。
	metricsSrv := newMetricsServer(cfg.MetricsEndpoint, metricsSet)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// 关停信号 ctx 作所有请求的根 context（fix-b）：Ctrl+C / SIGTERM 时取消所有在途请求——
	// SSE / 长轮询等长连接据 r.Context() 即时退出、连接随之 drain，Shutdown 不必干等到 35s 超时（"关不掉"观感）。
	srv.BaseContext = func(net.Listener) context.Context { return ctx }
	// 抓取端点同样挂关停 ctx：关停时在途抓取即时取消，不必等 Shutdown 超时。
	setBaseContext(ctx, metricsSrv)
	// 异步在线更新下载挂到关停信号 ctx（fix-b）：Ctrl+C / 关停时取消进行中的下载，下载不再脱离进程生命周期。
	updateAPIService.SetBaseContext(ctx)

	// 启动后台健康扫描（随关停信号取消退出）
	go healthScanner.Run(ctx)

	// 启动审批执行器：批准请求只在 HTTP 请求内标记 executing，由此 worker 异步执行并随进程关停。
	go runApprovalWorker(ctx, approvalWorker)

	// 启动后台指标采样器（FR-32）：恒常驻，每轮从设置 store 读 metric.enabled 决定本轮是否采样 / 清理（FR-61）。
	// 不再启动期一次性决定起不起——运维改 metric.enabled 即热生效停 / 起采样，免重启。
	go metricSampler.Run(ctx)

	// 启动异步日表写入通道（FR-144）：每路由多 worker 共享该路由有界队列，攒批事务批插当日日表，随关停信号退出。
	asyncDailyWriter.Start(ctx)

	// 启动命令队列计数刷新器（见 ADR-0091）：抓取路径不查库，该值由后台周期写缓存。
	go commandCountRefresher.Run(ctx)

	// 启动热冷归档后台工作器（FR-151，见 ADR-0066）：每日 schedule-hour-utc 自动归档 + 手动任务搬运，随关停信号退出。
	// 归档库不可达时 Run 内部直接返回不启动搬运循环（overview 仍标不可用）。
	go archiveService.Run(ctx)

	// P5a：进程启动期从 status=open 连接行重建「玩家 → 所在服」名册（FR-145，spec §4.1），并启动孤儿会话对账 worker
	// （消费 proxy 重启对账请求补 close，DB 写全在后台、请求线程不碰 DB），随关停信号退出。
	connIngestService.RebuildRoster()
	go connIngestService.Run(ctx)

	// P5a：启动消息中转清理轮（FR-149，spec §4.2）：周期推进 TTL 过期 / 重投 / ack 超时，把终态消息经写入通道落库，随关停信号退出。
	go messageRelay.Run(ctx)

	// 启动健康计算轮（FR-147）：每 5s 重算全实例健康视图、每 30s 全量快照经写入通道落库，随关停信号退出。
	go healthComputeService.Run(ctx)

	// 启动陈旧命令清理器（FR-39/FR-46）：常驻 hygiene，随关停信号退出
	go commandSweeper.Run(ctx)

	// 启动过期审批迁移清理器：常驻 hygiene，把到期 pending 审批迁移为 expired 并写审计，随关停信号退出
	go approvalExpireSweeper.Run(ctx)
	// 启动失联孤儿告警清理器（FR-232 降噪）：常驻 hygiene，把外部删除实例的未处理告警自动消解，随关停信号退出
	go alertOrphanSweeper.Run(ctx)
	// 容量 2 而非 1：有两个监听器（业务主服务 + 抓取端点）各自可能上报错误。
	// 容量 1 时若两者同时失败，第二个发送方会阻塞在 channel 上——进程仍会因读到首个错误而
	// 正常退出（不会挂死），但那一条错误被静默丢弃，而这恰恰是最需要同时看到两条信息的场景
	// （例如同一次端口冲突让两个监听器都起不来）。多一个缓冲位即消除该丢弃。
	errCh := make(chan error, 2)
	go func() {
		slog.Info("HTTP 服务已就绪", "地址", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	// 抓取端点监听（见 ADR-0090）：与主服务同时起，错误一并进 errCh。详见 serveMetricsEndpoint。
	// 鉴权判据走 metricsAuthEnabled——它与实现同口径，理由见该函数注释。
	serveMetricsEndpoint(metricsSrv, metricsAuthEnabled(cfg.MetricsEndpoint.BearerToken), errCh)

	// 关停时补投告警：三个分支（正常退出 / 自更新重启 / 手动回滚）都会走到本函数返回，
	// 用 defer 覆盖全部，避免逐个分支重复。
	//
	// 为什么必须 drain：告警走有界异步队列（见 alert.Dispatcher.DispatchAsync），
	// 退出瞬间队列里可能还压着「已接受但未发出」的告警——而那一刻往往正是最需要留痕的一批
	// （一批目标刚全部失败）。不 drain 就等于静默吞掉它们。
	//
	// 用独立的短超时而不复用 HTTP 的 35s 预算：webhook 通道默认 3s、可配 60s，
	// 给它一个上限即可，不该让告警 drain 拖长整体关停。
	defer drainAlertDispatchers(healthAlertDispatcher)

	select {
	case <-ctx.Done():
		slog.Info("收到关停信号，开始优雅关停")
		// 正常关停（管理员 / docker stop 介入）= 新版已被接受：确认更新成功、清理 sentinel 与 .old（FR-119，见 ADR-0053）。
		if selfErr == nil {
			update.ConfirmUpdateSuccess(selfPath)
		}
		// 给关停一个上限：略大于长轮询上限，到点强制结束
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		return shutdownAll(shutdownCtx, srv, metricsSrv)
	case <-updateRestartCh:
		// 更新已落位 pending，优雅关停释放端口后自替换二进制并重启（FR-119，见 ADR-0053）：
		// rename 让位三步换二进制 + spawn 新进程，本进程随后退出（exit 0）；换失败就地回退、重启旧版兜底。
		slog.Info("更新已就绪，优雅关停后自替换二进制并重启")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		if err := shutdownAll(shutdownCtx, srv, metricsSrv); err != nil {
			return err
		}
		if selfErr != nil {
			return fmt.Errorf("自替换失败：无法解析自身可执行路径: %w", selfErr)
		}
		return update.SwapAndRespawn(selfPath, resolvePendingPath(), updateService.Snapshot().TargetVersion, version.Version)
	case <-rollbackCh:
		// 手动回滚已触发（FR-120）：优雅关停释放端口后回退到上一版本（.old → 运行路径）并重启旧版。
		slog.Info("手动回滚已触发，优雅关停后回退到上一版本并重启")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
		defer cancel()
		if err := shutdownAll(shutdownCtx, srv, metricsSrv); err != nil {
			return err
		}
		if selfErr != nil {
			return fmt.Errorf("回滚失败：无法解析自身可执行路径: %w", selfErr)
		}
		return update.RollbackAndRespawn(selfPath)
	case err := <-errCh:
		return err
	}
}

// shutdownAll 依次优雅关停主服务与抓取端点（见 ADR-0090），返回首个错误。
//
// 为什么抓取端点也必须关停、不能随进程退出：
//   - 自更新 / 回滚分支（SwapAndRespawn / RollbackAndRespawn）会 spawn 新进程接手，新进程要重新绑定
//     同一抓取端口；本进程若不先释放，新进程 bind 失败——表现为"更新后抓取端点起不来"。
//   - 关停信号分支下，进程退出虽会由 OS 回收端口，但先关停可让在途抓取收到明确结束而非被硬断。
//
// 先关 metricsSrv：它只有短请求（返回一次文本快照即结束），几乎瞬间完成，不会占用共享的超时预算；
// 而主服务可能还在等 30s 长轮询 drain，放在后面关才能拿到完整的剩余预算。
//
// 两者都失败时返回**主服务的错误**（而非字面意义上的"第一个"）：关闭顺序是先 metricsSrv，若按
// 顺序取首错就会把抓取端点的失败报上去。但主服务才是承载管理台与 agent 数据面的那个，它 drain
// 被截断意味着在途的长轮询与 SSE 被硬断；而抓取端点的失败最多是这一次抓取少了一帧数据。故
// 主服务错误优先，只有它成功时才回落到 metricsSrv 的错误（两条都仍会被关停尝试，不受取值影响）。
func shutdownAll(ctx context.Context, srv, metricsSrv *http.Server) error {
	// metricsErr 暂存而不立即返回：主服务的关停无论如何都要执行，且其错误优先（见 preferShutdownError）。
	var metricsErr error
	if metricsSrv != nil {
		metricsErr = metricsSrv.Shutdown(ctx)
	}
	return preferShutdownError(srv.Shutdown(ctx), metricsErr)
}

// drainAlertDispatchers 关停时把两个告警分发器里排队与在途的告警投完。
//
// 三重取舍：
//   - **不对每个分发器各起一个超时**：两者共用同一个预算，避免关停时长叠加；
//   - **失败只 WARN 不返回错误**：告警是旁路，drain 超时不得改变进程退出码——
//     这跟「告警不得阻断主流程」是同一条原则，只是发生在退出阶段；
//   - **逐个串行 drain**：并发 drain 会让两个分发器争抢同一批 webhook 连接，
//     反而更容易一起超时。
//
// 丢弃条数一并记录：drain 期间若队列曾溢出，运维需要知道「这次关停到底少了多少条」。
func drainAlertDispatchers(dispatchers ...*alert.Dispatcher) {
	if len(dispatchers) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, d := range dispatchers {
		if d == nil {
			continue
		}
		if err := d.Shutdown(ctx); err != nil {
			slog.Warn("告警分发器 drain 未在期限内完成（旁路，不影响退出）", "错误", err, "累计丢弃", d.Dropped())
			continue
		}
		if dropped := d.Dropped(); dropped > 0 {
			slog.Warn("本次运行期间有告警被丢弃（队列溢出或关停后提交）", "累计丢弃", dropped)
		}
	}
}

// preferShutdownError 在两次关停都失败时挑出该上报的那个：主服务错误优先，它成功才回落到抓取端点错误。
// 为什么单独拆出来而不是内联在 shutdownAll 里：这条优先级是**有意为之的反直觉选择**
// （字面读"返回首个错误"会以为先关的 metricsSrv 优先），值得被单测直接锁死。而真去构造
// "两个 http.Server 同时关停失败"来测，代价高且脆弱——两者的失败都表现为 ctx.Err()，无法
// 区分究竟哪一个被上报。把选择逻辑收敛成一个纯函数后，"优先级对不对"与"两次关停确实都执行了"
// 这两件事就能分别验证，各自都不依赖替身的行为细节。
func preferShutdownError(mainErr, metricsErr error) error {
	if mainErr != nil {
		return mainErr
	}
	return metricsErr
}

// newMetricsServer 按配置构造抓取端点的独立监听器；listen-addr 为空时返回 nil（表示不启动该端点）。
//
// 为什么抓取端点要与业务主端口分离：主端口默认 `:8848` 是全网卡绑定且承载管理台与 agent 数据面，
// 挂在其上等于「主端口可达即可匿名读到组织拓扑与容量画像」，且无法单独收敛。独立监听后
// 默认只绑回环，暴露面收敛成一个可单独收紧的地址（见 ADR-0090）。
//
// 超时口径与主服务**刻意不同**：这里设了 WriteTimeout，主服务不设（见主服务构造处的说明）。
// 差别只有一个来源——本端点没有 SSE 与长轮询，每次抓取返回一次文本快照即结束，不存在任何
// 「合法地长时间不写完」的连接，故写上限不会误杀正常请求。不设的后果是：一个连上却不读响应的
// 客户端能让 handler 的 Write 一直阻塞、goroutine 挂住，而本端点也没有 httpx.StallWriter 的
// 慢写兜底——被挂住的请求会吃掉 shutdownAll 共用的 35s 关停预算，使「抓取是短请求、几乎瞬间
// 完成、不占用共享预算」这个前提失效，主服务的长轮询 drain 随之拿不到剩余预算。
func newMetricsServer(cfg config.MetricsEndpointConfig, m *metrics.Metrics) *http.Server {
	addr := strings.TrimSpace(cfg.ListenAddr)
	if addr == "" {
		return nil
	}
	return &http.Server{
		Addr:              addr,
		Handler:           m.EndpointHandler(cfg.BearerToken),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		// 与 ReadTimeout 同量级：抓取是纯短响应，实测响应体仅 ~11KiB（空注册表 11.0KiB，
		// 1000 台实例 12.2KiB）。30s 写完这点字节相当于只要 ~0.4KB/s 的链路即可满足，
		// 对正常抓取足够宽裕，不会误杀慢速网络上的请求。
		WriteTimeout: 30 * time.Second,
		// 抓取是短请求（返回一次文本快照即结束），无长连接与 SSE，故可安全设 IdleTimeout。
		IdleTimeout: 120 * time.Second,
	}
}

// setBaseContext 给监听器挂关停信号 ctx（nil 监听器直接跳过）。
func setBaseContext(ctx context.Context, srv *http.Server) {
	if srv != nil {
		srv.BaseContext = func(net.Listener) context.Context { return ctx }
	}
}

// metricsAuthEnabled 判断抓取端点是否真的会启用 Bearer 鉴权，供启动日志如实上报。
//
// 判据必须与实现**同口径**：metrics.EndpointHandler 先对 token 做 TrimSpace 再判空，故纯空白
// token（如 " "）在实现侧等于「未配置凭据」——端点会放行任何匿名请求。若这里用裸 `!= ""`，
// 这种配置会打出「鉴权=true」，运维据此以为已有凭据保护、不再追加网络层防护，而端点其实是
// 敞开的（正是 ADR-0090 要消除的那种暴露形态）。故判据同样先 TrimSpace 后判空。
//
// 拆成具名函数而非内联表达式：这条等式（日志判据 == 实现判据）是安全属性，值得被单测直接锁住。
func metricsAuthEnabled(token string) bool {
	return strings.TrimSpace(token) != ""
}

// serveMetricsEndpoint 异步拉起抓取端点监听（nil 即不启动）。
//
// 绑定失败必须与主服务同等对待、进 errCh 终止进程：静默降级会让「以为在抓、实际没在抓」
// 持续到有人发现看板没数据，比直接启动失败更难排查。
func serveMetricsEndpoint(srv *http.Server, authEnabled bool, errCh chan<- error) {
	if srv == nil {
		return
	}
	go func() {
		slog.Info("抓取端点已就绪", "地址", srv.Addr, "鉴权", authEnabled)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("抓取端点监听失败（地址 %s）: %w", srv.Addr, err)
		}
	}()
}

// openArchiveConn 建立归档库连接（FR-151，见 ADR-0066）：不可达时 WARN + 返回 nil 连接，
// 归档能力降级为不可用、绝不阻断控制面启动（fail-static）；ArchiveInfo 恒返回供 overview 展示目标。
func openArchiveConn(mainDB config.DatabaseConfig, arc config.ArchiveConfig) (*gorm.DB, store.ArchiveInfo) {
	archiveDB, info, err := store.OpenArchive(mainDB, arc)
	if err != nil {
		slog.Warn("归档库不可达，归档能力降级不可用（不阻断控制面启动）",
			"目标模式", info.Mode, "库", info.Database, "错误", err)
		return nil, info
	}
	slog.Info("归档库已连接", "目标模式", info.Mode, "库", info.Database)
	return archiveDB, info
}

// resolvePendingPath 推导 pending 新二进制路径（运行二进制同目录 beacon.new[.exe]，FR-119/ADR-0053）。
// 更新服务据此原子落位，自替换时由 update.SwapAndRespawn rename 让位换上。
// 解析自身路径失败时回退到工作目录相对名（极少见；落位时若不可写会在更新阶段失败、不影响正常运行）。
func resolvePendingPath() string {
	suffix := ""
	if goruntime.GOOS == "windows" {
		suffix = ".exe"
	}
	self, err := os.Executable()
	if err != nil {
		return "beacon.new" + suffix
	}
	return filepath.Join(filepath.Dir(self), "beacon.new"+suffix)
}
