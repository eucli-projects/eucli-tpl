# eucli-tpl

面向项目与文档初始化的平级双源模板安全实例化命令行工具（可执行程序与命令简称：`etpl`）。

## 定位

**负责**

- 维护完全平级、彼此独立的模板预设（不囤副本、不做预设嵌套），单预设可自由混配多条**本地路径指针**与 **GitHub 纯净代码源**。
- 免 `git clone` 直接通过 HTTP 下载 GitHub 单文件或纯净源码压缩包（天生不含 `.git` 历史；自动探测环境变量或本机 `gh` 登录态，公开仓零依赖直下、私有仓自动复用登录态）。
- 在落盘前执行严格两阶段安全预检与默认零静默覆盖写入，并提供自定义顶层导读（`portal`）、跨源检索（`search`）及自动同步派生 JSON 索引。

**绝不负责**

- 调用本地 `git` 客户端执行克隆，或开放任意外部命令执行。
- 篡改源模板目录或耦合其他独立工具服务。
- 默认静默覆盖目标目录中的已有文件。

## 场景速查

- **查找与安全实例化**：先看 `etpl portal`（顶层导读）或 `etpl guide`（离线内嵌指南），找模板用 `etpl search`，落盘前先跑 `etpl apply <预设> <目标目录> --dry-run` 走两阶段预检（默认零覆盖）。
- **混编本地与 GitHub 源**：用 `etpl preset set` / `add-entry` 登记本地路径或 GitHub 仓/子目录/单文件（免 `git clone`，自动探测 `GITHUB_TOKEN` / `GH_TOKEN` / `gh` 登录态）。
- **改动验收与造数**：统一走 [eucli-run.json](eucli-run.json) 动作（轻检本机跑 `verify-static` / `verify-unit` / `verify-fast`，重型 `verify-instances` / `verify-all` 默认经 `ci-route` 走云端 CI，离线用 `*-local`；模板树与冲突样本用 [测试数据生成器](.dev-tools/cmd/eucli-testdata/README.md) 生成）。

## 完整总目录

### 一、使用、设计与开发文档（[文档总索引](docs/README.md)）

| 章节 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [体系概览](docs/overview.md) | 平级零嵌套预设、双原生源指针（本地 + GitHub）与不囤副本的单一事实源心智 | 首次接触 `etpl` 或快速建立心智模型时 |
| [双源预设编排](docs/presets.md) | 单预设混配多条本地与 GitHub 条目、命令行与 JSON 写入、排除规则与乐观锁 | 登记模板预设、追加条目或通过 JSON 导入时 |
| [GitHub 纯净下载](docs/github.md) | 零 `git clone` 纯 HTTP 单文件/归档提取、自动凭据探测与公开/私有仓边界 | 配置 GitHub 公开/私有模板源或排查鉴权报错时 |
| [两阶段安全契约](docs/safety.md) | 隔离暂存、全量预检、符号链接与 Zip-Slip 拦截、默认零覆盖及失败零改动保证 | 理解安全底线或排查冲突与限额拦截时 |
| [导读、检索与退出码](docs/usage.md) | 自定义顶层导读、跨源检索、派生 JSON 索引维护、便携数据目录与语义退出码 | 日常管理大量预设或对接自动化流程时 |
| [构建与验证](docs/development.md) | 本地可复现编译、静态门禁、单元/契约/属性/E2E 测试与双平台云端 CI 协作流 | 修改源码、扩展能力或执行交付自验时 |

### 二、开发与治理支撑底座（[开发工具总索引](.dev-tools/README.md)）

| 模块 / 清单 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [共享支撑底座 (`common/`)](.dev-tools/common/README.md) | 零依赖公共支撑：自隔离会话、进程树回收、零污染守卫、造数路径守卫与 CI 路由 | 维护或扩展仓库级验证原子时 |
| [跨平台动作执行器 (`run-actions`)](.dev-tools/cmd/run-actions/README.md) | 按 `eucli-run.json` 顺序编排薄封装动作并带循环调用栈保护 | 维护分层验证入口时 |
| [云端 CI 路由器 (`ci-route`)](.dev-tools/cmd/ci-route/README.md) | 将 `verify-all` / `verify-instances` 默认路由云端 CI（跑完自动归档日志）并保留 `*-local` 兜底 | 排查云端验证路由或离线兜底时 |
| [云端日志滚动档案 (`ci-logs`)](.dev-tools/cmd/ci-logs/README.md) | 增量拉取最近 100 次云端测试与发版完整日志、作业耗时与汇总索引，自适应单仓/多分支空间落点并自带局部忽略 | 定期复盘云端耗时瓶颈、偶发抖动与历史失败根因时 |
| [测试数据生成器 (`eucli-testdata`)](.dev-tools/cmd/eucli-testdata/README.md) | 确定性外部目录业务测试数据生成器（`list` / `generate` / `clean`） | 准备双源/冲突/坏源/压力隔离样本时 |
| [动作编排清单 (`eucli-run.json`)](eucli-run.json) | 底层验证原子与分层组合编排（`verify-fast` / `verify-all` / `*-local` / `ci-*`） | 执行本地构建、测试或云端 CI 路由验收时 |
| [发布通道清单 (`eucli-cli.json`)](eucli-cli.json) | `eucli-cli` 跨平台打包与版本校验清单 | 本地打包或核对发版产物清单时 |
| [模板对齐印记 (`eucli-templates.json`)](eucli-templates.json) | 记录本仓对齐的上游通用地基与测试治理底座三段式版本 | 比对上游模板演进与按差量对齐升级时 |

### 三、独立验证原子（均可独立直调且自带负向反证）

| 验证原子 | 干嘛的 | 覆盖边界 |
| --- | --- | --- |
| [静态文档体检 (`verify-doc-check`)](.dev-tools/cmd/verify-doc-check/README.md) | `edm` 严格一跳文档门禁与双项负向反证 | 死链、野文档、一跳深度与依赖锚点 |
| [静态密钥扫描 (`verify-secret-scan`)](.dev-tools/cmd/verify-secret-scan/README.md) | `gitleaks` 三模式脱敏扫描与陷阱负向反证 | 工作区、暂存区、全历史与官方规则继承 |
| [静态代码检查 (`verify-static-lint`)](.dev-tools/cmd/verify-static-lint/README.md) | `gofmt`、`go build`、`go vet` 与 `golangci-lint` | 根 CLI 模块与 `.dev-tools` 双模块基线门禁 |
| [单一事实源基线 (`verify-ssot`)](.dev-tools/cmd/verify-ssot/README.md) | 通用基线 + 模板提示：核对现存根清单版本一致性并输出五类单一事实源按仓核查方向 | 跨清单版本漂移/畸形清单拦截及 `template_baseline` 定制引导 |
| [多栈 Lint 配置基线 (`verify-lint-baseline`)](.dev-tools/cmd/verify-lint-baseline/README.md) | 通用基线 + 模板提示：递归扫描核对 Rust/TS/Python 严格 Lint 配置基线（`LINT-09/10/11`） | 嵌套子项目覆盖、纯 Go 自动跳过与 `template_baseline` 定制引导 |
| [硬编码超时反模式基线 (`verify-timeout-baseline`)](.dev-tools/cmd/verify-timeout-baseline/README.md) | 通用基线 + 模板提示：全仓扫描非测试 Go 与 JS/TS 裸写硬编码超时（`AP-01`） | Go `http.Client.Timeout` / `context.WithTimeout`、JS/TS `AbortSignal.timeout` 拦截 |
| [测试体系元自检 (`verify-test-system`)](.dev-tools/cmd/verify-test-system/README.md) | 校验测试治理体系自身全部技术栈无关硬规范 | 隔离、原子、`.golangci.yml`/密钥/Git/CI (`CI-01`/`CI-02`)、行数上限 (`SIZE-01`)、一跳文档与洁净度 |
| [隔离与进程树自检 (`verify-isolation`)](.dev-tools/cmd/verify-isolation/README.md) | 真实探针黑盒验证五项隔离与进程树不变量 | 并发、锁/端口冲突、优先级、孙进程清零与零污染 |
| [业务造数端到端验收 (`verify-testdata`)](.dev-tools/cmd/verify-testdata/README.md) | 校验业务造数确定性、真实 `etpl` 消费（双源/冲突/坏源/压力）、路径守卫与 `clean` | 全生命周期与源码树零污染 |
| [可复现构建验收 (`verify-repro-build`)](.dev-tools/cmd/verify-repro-build/README.md) | 双目录独立缓存验证正式 `etpl` 二进制 SHA-256 逐字节一致 | 校验 `./cmd/etpl` 可复现构建、`--version` 探针与零污染 |
| [性能基准验收 (`verify-benchmark`)](.dev-tools/cmd/verify-benchmark/README.md) | 预热加多轮采样的中位数/P95 性能门禁原子 | 内置自基准与外部命令基准、绝对阈值与基线 JSON 回归门禁 |

### 四、按仓定制占位入口（运行即提示补全或删除）

| 占位入口 | 对应场景 | 处理方式 |
| --- | --- | --- |
| [功能正确性 (`verify-functional`)](.dev-tools/cmd/verify-functional/README.md) | 业务逻辑契约、异常分支、历史回归与属性/模糊测试 | 运行查看指引；适用时就地替换，不适用直接删除 |
| [数据迁移与恢复 (`verify-data-migration`)](.dev-tools/cmd/verify-data-migration/README.md) | 本地持久化跨版本升级（`schemaVersion`）、旧版兼容与局部损坏防护 | 运行查看指引；适用时就地替换，不适用直接删除 |
| [安全策略判定 (`verify-security-policy`)](.dev-tools/cmd/verify-security-policy/README.md) | Zip-Slip、符号链接拦截、路径穿越守卫与零覆盖策略判定 | 运行查看指引；适用时就地替换，不适用直接删除 |
| [云端构建缓存互通 (`verify-build-cache`)](.dev-tools/cmd/verify-build-cache/README.md) | 核对日常 CI 与发版流的 Go 依赖/编译缓存配置与互通 | 运行查看指引；适用时就地落实，不适用直接删除 |
| [路径与文件名函数化归口 (`verify-path-centralization`)](.dev-tools/cmd/verify-path-centralization/README.md) | 业务配置、预设、索引、锁文件等路径与文件名收敛到入口函数派生 | 运行查看指引；适用时就地替换，不适用直接删除 |

## 发布（Release）

- **默认方式（云端发布）**：在 GitHub Actions 手动触发 [`.github/workflows/release.yml`](./.github/workflows/release.yml)（或命令行执行 `gh workflow run release.yml -f dry_run=true` 预演、`gh workflow run release.yml` 正式发布）。底层调用 Layer-2 领域发布仓 `eucli-projects/eucli-cli-release-workflows/.github/workflows/release-cli.yml@main`（运行时动态拼接 Layer-1 纯核 `eucli-projects/release-workflows`），构建产物后发布到本仓 GitHub Releases 并原子更新 `eucli-projects/eucli-cli-release` 的 `catalog.json`；组织公开仓自动继承 `INDEX_REPO_TOKEN`。
- **可选方式（本地发布）**：仅在明确要求本地执行时，使用同一套零依赖 Layer-2 领域引擎 `eucli-projects/eucli-cli-release-workflows`（`node <eucli-cli-release-workflows>/bin/cli-release.mjs --core <release-workflows> --repo . ...`，运行时拼接 Layer-1 纯核 `eucli-projects/release-workflows`），不使用已退役的旧版外部发布 CLI。

<!-- edm-dep: eucli-run.json @ f55ed8a1afa1 -->
