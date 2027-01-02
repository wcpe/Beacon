# Beacon 一键打包 —— 控制面单二进制（内嵌前端）+ 三端 agent 插件 jar。
#
# 版本唯一来源为仓库根 VERSION（ADR-0007）：构建时注入控制面（-ldflags -X）与 agent（Gradle 读根 VERSION），三组件版本恒一致。
# 依赖：go、pnpm、JDK + apps/agent/gradlew；产物统一落 dist/（不入库）。
# 说明：打包目标兼容 Linux 与 Windows 本地及 CI 的 make；lint 目标支持 PowerShell 7 + make。

# 版本号（唯一来源，ADR-0007）
ifeq ($(OS),Windows_NT)
VERSION := $(strip $(shell powershell -NoProfile -Command "(Get-Content -Raw -LiteralPath VERSION).Trim()"))
else
VERSION := $(strip $(shell cat VERSION))
endif
# 控制面版本注入点（go 包路径）
VERSION_PKG := github.com/wcpe/Beacon/apps/server/internal/version
# 候选后缀（形如 rc.3）：候选构建经 `make build CANDIDATE=rc.3` 显式传入，本地构建留空。
# 注入的运行时版本为 $(VERSION)-$(CANDIDATE)（如 1.5.0-rc.3），使 --version 等位置一眼可辨（ADR-0092）。
# VERSION 本身保持 X.Y.Z，仍驱动产物文件名与发布校验。
CANDIDATE ?=
# 校验 CANDIDATE 必须是 rc.<正整数>：防止误传整串版本号（CANDIDATE=1.5.0-rc.3）
# 或已带后缀的串（rc.3-rc.3）而拼出 "1.5.0-1.5.0-rc.3" / "1.5.0-rc.3-rc.3"。
# 用 make 内建函数实现，不调用 grep/sed——Windows 本地 make 没有这些工具。
ifneq ($(CANDIDATE),)
# 必须恰为单个词，且以 rc. 开头。
ifneq ($(words $(CANDIDATE)),1)
$(error CANDIDATE 不能含空格（应形如 rc.3），实际 "$(CANDIDATE)")
endif
ifeq ($(filter rc.%,$(CANDIDATE)),)
$(error CANDIDATE 必须以 rc. 开头（应形如 rc.3），实际 "$(CANDIDATE)")
endif
# 序数不得为空（"rc." 会拼出 1.5.0-rc. 这种残缺串）。
CANDIDATE_SEQ := $(patsubst rc.%,%,$(CANDIDATE))
ifeq ($(CANDIDATE_SEQ),)
$(error CANDIDATE 序数不能为空（应形如 rc.3），实际 "$(CANDIDATE)")
endif
# 序数部分必须全为数字：逐位剥离 0-9，剥完必须为空（如 rc.3-rc.3 会残留 "-rc."）。
# 刻意写成扁平的逐层赋值而非嵌套 $(subst)：嵌套十层极易括号失配，且失配时报错点离现场很远。
CANDIDATE_SEQ := $(patsubst rc.%,%,$(CANDIDATE))
CANDIDATE_STRIP_0 := $(subst 0,,$(CANDIDATE_SEQ))
CANDIDATE_STRIP_1 := $(subst 1,,$(CANDIDATE_STRIP_0))
CANDIDATE_STRIP_2 := $(subst 2,,$(CANDIDATE_STRIP_1))
CANDIDATE_STRIP_3 := $(subst 3,,$(CANDIDATE_STRIP_2))
CANDIDATE_STRIP_4 := $(subst 4,,$(CANDIDATE_STRIP_3))
CANDIDATE_STRIP_5 := $(subst 5,,$(CANDIDATE_STRIP_4))
CANDIDATE_STRIP_6 := $(subst 6,,$(CANDIDATE_STRIP_5))
CANDIDATE_STRIP_7 := $(subst 7,,$(CANDIDATE_STRIP_6))
CANDIDATE_STRIP_8 := $(subst 8,,$(CANDIDATE_STRIP_7))
CANDIDATE_STRIP_9 := $(subst 9,,$(CANDIDATE_STRIP_8))
ifneq ($(CANDIDATE_STRIP_9),)
$(error CANDIDATE 序数只能为数字（应形如 rc.3），实际 "$(CANDIDATE)")
endif
# 序数不得以 0 开头（rc.0 与 rc.03 均非法），与 RC tag 规则 vX.Y.Z-rc.N 一致。
ifneq ($(filter 0%,$(CANDIDATE_SEQ)),)
$(error CANDIDATE 序数不得以 0 开头（应形如 rc.3），实际 "$(CANDIDATE)")
endif
endif
# 运行时版本：正式版本 +（可选）候选后缀。make 的 $(if) 在 CANDIDATE 为空时不产生尾随分隔符。
RUNTIME_VERSION := $(VERSION)$(if $(CANDIDATE),-$(CANDIDATE))
# 链接参数：注入运行时版本 + 裁剪符号表与调试信息（更小的发布二进制）
GO_LDFLAGS := -s -w -X $(VERSION_PKG).Version=$(RUNTIME_VERSION)
# 控制面入口
CMD := ./apps/server/cmd/beacon
# 产物输出目录（不入库）
DIST := dist
# 当前平台可执行后缀（Windows 为 .exe，其余为空）
GOEXE := $(shell command -v go >/dev/null 2>&1 && go env GOEXE)

# 仅在构建控制面时检查实际 Go 目标，工具和通用 Java 插件可独立使用。
ifneq ($(filter build package,$(MAKECMDGOALS)),)
CONTROL_TARGET := $(shell go env GOOS)-$(shell go env GOARCH)
ifeq ($(filter $(CONTROL_TARGET),linux-amd64 linux-arm64 windows-amd64),)
$(error 不支持的控制面目标 $(CONTROL_TARGET)，仅支持 linux-amd64、linux-arm64 和 windows-amd64)
endif
endif

# 仅发布三种平台的共享与内嵌包，库模块与验收桩不进入产品目录。
BUKKIT_SHARED_JAR := apps/agent/agent-bukkit/build/libs/BeaconAgent-$(VERSION)-shared.jar
BUKKIT_EMBEDDED_JAR := apps/agent/agent-bukkit/build/libs/BeaconAgent-$(VERSION)-embedded.jar
BUKKIT_SHARED_WITH_DEPS_JAR := apps/agent/agent-bukkit-standalone/build/libs/BeaconAgent-$(VERSION)-shared-with-deps.jar
BUKKIT_STANDALONE_JAR := apps/agent/agent-bukkit-standalone/build/libs/BeaconAgent-$(VERSION)-standalone.jar
BUNGEE_SHARED_JAR := apps/agent/agent-bungee/build/libs/BeaconAgentProxy-$(VERSION)-shared.jar
BUNGEE_EMBEDDED_JAR := apps/agent/agent-bungee/build/libs/BeaconAgentProxy-$(VERSION)-embedded.jar
BUNGEE_SHARED_WITH_DEPS_JAR := apps/agent/agent-bungee-standalone/build/libs/BeaconAgentProxy-$(VERSION)-shared-with-deps.jar
BUNGEE_STANDALONE_JAR := apps/agent/agent-bungee-standalone/build/libs/BeaconAgentProxy-$(VERSION)-standalone.jar
VELOCITY_SHARED_JAR := apps/agent/agent-velocity/build/libs/BeaconAgentVelocity-$(VERSION)-shared.jar
VELOCITY_EMBEDDED_JAR := apps/agent/agent-velocity/build/libs/BeaconAgentVelocity-$(VERSION)-embedded.jar
VELOCITY_SHARED_WITH_DEPS_JAR := apps/agent/agent-velocity-standalone/build/libs/BeaconAgentVelocity-$(VERSION)-shared-with-deps.jar
VELOCITY_STANDALONE_JAR := apps/agent/agent-velocity-standalone/build/libs/BeaconAgentVelocity-$(VERSION)-standalone.jar

# 控制面 Go 模块路径（goimports 本地导入分组前缀，与 go.mod 一致）
GOIMPORTS_LOCAL := github.com/wcpe/Beacon
ifeq ($(OS),Windows_NT)
GO_FORMAT_CHECK := pwsh -NoProfile -File scripts/check-go-format.ps1 $(GOIMPORTS_LOCAL)
MKDIR_DIST := powershell -NoProfile -Command "New-Item -ItemType Directory -Force -Path '$(DIST)' | Out-Null"
COPY_TO_DIST = powershell -NoProfile -Command "Copy-Item -LiteralPath '$(1)' -Destination '$(DIST)' -Force"
LIST_DIST := powershell -NoProfile -Command "Get-ChildItem -LiteralPath '$(DIST)'"
REMOVE_DIST := powershell -NoProfile -Command "if (Test-Path -LiteralPath '$(DIST)') { Remove-Item -LiteralPath '$(DIST)' -Recurse -Force }"
GRADLE_BUILD := cd apps/agent && ./gradlew.bat build
GRADLE_CLEAN := cd apps/agent && ./gradlew.bat clean
else
GO_FORMAT_CHECK := bash scripts/check-go-format.sh $(GOIMPORTS_LOCAL)
MKDIR_DIST := mkdir -p $(DIST)
COPY_TO_DIST = cp $(1) $(DIST)/
LIST_DIST := ls -l $(DIST)
REMOVE_DIST := rm -rf $(DIST)
GRADLE_BUILD := cd apps/agent && ./gradlew build
GRADLE_CLEAN := cd apps/agent && ./gradlew clean
endif
# 发布校验参数由调用方显式传入，VERSION 仍是唯一版本来源。
RELEASE_CHECK := scripts/release/release_check.sh
RELEASE_TEST := scripts/release/test_release_check.sh
RELEASE_PROMOTE_TEST := scripts/release/test_promote_ga.sh
OPS_TEST := scripts/ops/test_onboard_servers.sh
RELEASE_VERSION_FILE ?= VERSION
RELEASE_RC_TAG ?=
RELEASE_GA_TAG ?= v$(VERSION)
RELEASE_ASSETS_DIR ?= $(DIST)
RELEASE_RC_ASSETS_DIR ?=
RELEASE_RC_COMMIT ?=
RELEASE_GA_COMMIT ?=

.DEFAULT_GOAL := help
.PHONY: help version lint web build agent package clean release-test release-check release-verify-rc release-verify-ga

# 列出可用目标
help:
	@echo "Beacon build (version $(VERSION)) - targets:"
	@echo "  make package   full build (current platform): control-plane + all three agents -> $(DIST)/"
	@echo "  make build     control-plane binary only (current platform, embeds web + injects version)"
	@echo "  make agent     all platform agent jars (gradle build)"
	@echo "  make web       build apps/web/dist only (embedded into control-plane)"
	@echo "  make lint      Go static checks: gofmt + goimports + golangci-lint (CRLF-safe, mirrors CI)"
	@echo "  make release-test       run release shell contract tests"
	@echo "  make release-check      statically validate VERSION, tag formats and GA workflow"
	@echo "  make release-verify-rc  validate real RC tag identity and closed asset set"
	@echo "  make release-verify-ga  compare GA assets to RC baseline and validate real tags"
	@echo "  make clean     remove $(DIST)/ and agent build outputs"

# 打印当前版本号
version:
	@echo $(VERSION)

# Go 本地一键静态检查 —— 镜像 CI 的 lint job（golangci-lint + gofmt + goimports）。
# 提交前必跑（见 .claude/rules/static-analysis.md §2）。
# CRLF 安全：.golangci.yml 的 formatters 不启用 gofmt/goimports，本目标把格式化交给下方
# 平台脚本，对本次改动的 .go 文件去 CR 后校验（快、等价 CI 的 LF 检查）。
lint:
	@echo "==== golangci-lint run（配置见 .golangci.yml）===="
	golangci-lint run ./...
	@$(GO_FORMAT_CHECK)
	@echo "==== 带 e2e / loadtest 标签的编译检查 ===="
	go vet -tags e2e ./...
	go vet -tags "e2e loadtest" ./...
	@echo "==== Go 静态检查全部通过 ===="

# 发布校验全部委托给 POSIX sh 脚本，避免依赖 Python 或 jq。
release-test:
	sh $(RELEASE_TEST)
	sh $(RELEASE_PROMOTE_TEST)

# 运维脚本的行为级回归测试：自带本地伪控制面，不接触真实控制面与外网，也不需要凭据。
ops-test:
	sh $(OPS_TEST)

release-check:
	sh $(RELEASE_CHECK) check --version-file "$(RELEASE_VERSION_FILE)" --version "$(VERSION)" --rc-tag "$(RELEASE_RC_TAG)" --ga-tag "$(RELEASE_GA_TAG)" --workflow .github/workflows/release.yml

release-verify-rc:
	sh $(RELEASE_CHECK) verify-rc --version-file "$(RELEASE_VERSION_FILE)" --version "$(VERSION)" --rc-tag "$(RELEASE_RC_TAG)" --ga-tag "$(RELEASE_GA_TAG)" --assets-dir "$(RELEASE_ASSETS_DIR)" --rc-commit "$(RELEASE_RC_COMMIT)"

release-verify-ga:
	sh $(RELEASE_CHECK) verify-ga --version-file "$(RELEASE_VERSION_FILE)" --version "$(VERSION)" --rc-tag "$(RELEASE_RC_TAG)" --ga-tag "$(RELEASE_GA_TAG)" --rc-assets-dir "$(RELEASE_RC_ASSETS_DIR)" --assets-dir "$(RELEASE_ASSETS_DIR)" --rc-commit "$(RELEASE_RC_COMMIT)" --ga-commit "$(RELEASE_GA_COMMIT)"

# 前端构建产物 apps/web/dist（被控制面 go:embed 内嵌；必须先于 build）
web:
	pnpm install --frozen-lockfile && pnpm --filter @beacon/web build

# 控制面单二进制（当前平台，内嵌已构建的 apps/web/dist + 注入版本）
build: web
	@$(MKDIR_DIST)
	go build -trimpath -ldflags "$(GO_LDFLAGS)" -o $(DIST)/beacon$(GOEXE) $(CMD)
	@echo "control-plane -> $(DIST)/beacon$(GOEXE)"

# 按本次版本精确选取产物，避免复用工作目录时把旧版带进发行目录。
agent:
	$(GRADLE_BUILD)
	@$(MKDIR_DIST)
	$(call COPY_TO_DIST,$(BUKKIT_SHARED_JAR))
	$(call COPY_TO_DIST,$(BUKKIT_EMBEDDED_JAR))
	$(call COPY_TO_DIST,$(BUKKIT_SHARED_WITH_DEPS_JAR))
	$(call COPY_TO_DIST,$(BUKKIT_STANDALONE_JAR))
	$(call COPY_TO_DIST,$(BUNGEE_SHARED_JAR))
	$(call COPY_TO_DIST,$(BUNGEE_EMBEDDED_JAR))
	$(call COPY_TO_DIST,$(BUNGEE_SHARED_WITH_DEPS_JAR))
	$(call COPY_TO_DIST,$(BUNGEE_STANDALONE_JAR))
	$(call COPY_TO_DIST,$(VELOCITY_SHARED_JAR))
	$(call COPY_TO_DIST,$(VELOCITY_EMBEDDED_JAR))
	$(call COPY_TO_DIST,$(VELOCITY_SHARED_WITH_DEPS_JAR))
	$(call COPY_TO_DIST,$(VELOCITY_STANDALONE_JAR))
	@echo "agents -> $(DIST) (Bukkit / BungeeCord / Velocity, shared / embedded / shared-with-deps / standalone)"

# 当前平台全量打包：控制面 + 三端 agent -> dist/
package: build agent
	@echo "==== package done (version $(VERSION)) -> $(DIST)/ ===="
	@$(LIST_DIST)

# 注：多平台控制面二进制不在本地交叉编译——sqlite 经 go-sqlite3 需 CGO，交叉编译会关 CGO 致 sqlite 失效。
# 多平台原生发布由 CI 完成（.github/workflows/release.yml：矩阵在各平台原生 runner 上 CGO=1 构建并发 Release）。

# 清理产物
clean:
	$(REMOVE_DIST)
	$(GRADLE_CLEAN)
