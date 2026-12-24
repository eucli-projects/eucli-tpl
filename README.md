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
- **改动验收与造数**：统一走 [eucli-run.json](eucli-run.json) 动作（轻检本机跑 `verify-static` / `verify-unit` / `verify-fast`，重型 `verify-e2e` / `verify-all` 默认经 `ci-route` 走云端 CI，离线用 `*-local`；模板树与冲突样本用 [开发工具总索引](.dev-tools/README.md) 中的 `eucli-testdata`）。

## 完整总目录

### 一、使用、设计与开发文档（[文档总索引](docs/README.md)）

| 章节 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [体系概览](docs/overview.md) | 平级零嵌套预设、双原生源指针（本地 + GitHub）与不囤副本的单一事实源心智 | 首次接触 `etpl` 或快速建立心智模型时 |
| [双源预设编排](docs/presets.md) | 单预设混配多条本地与 GitHub 条目、命令行与 JSON 写入、排除规则与乐观锁 | 登记模板预设、追加条目或通过 JSON 导入时 |
| [GitHub 纯净下载](docs/github.md) | 零 `git clone` 纯 HTTP 单文件/归档提取、自动凭据探测与公开/私有仓边界 | 配置 GitHub 公开/私有模板源或排查鉴权报错时 |
| [两阶段安全契约](docs/safety.md) | 隔离暂存、全量预检、符号链接与 Zip-Slip 拦截、默认零覆盖及失败零改动保证 | 理解安全底线或排查冲突与限额拦截时 |
| [导读、检索与退出码](docs/usage.md) | 自定义顶层导读、跨源检索、派生 JSON 索引维护、便携数据目录与语义退出码 | 日常管理大量预设或对接自动化流程时 |
| [构建与验证](docs/development.md) | 本地可复现编译、静态门禁、单元/属性/E2E 测试与双平台云端 CI 协作流 | 修改源码、扩展能力或执行交付自验时 |

### 二、开发工具与仓库清单

| 工具 / 清单 | 干嘛的 | 什么时候翻阅 |
| --- | --- | --- |
| [开发工具总索引](.dev-tools/README.md) | 独立 Go 工具模块索引：`verify-static-lint`、`verify-secret-scan`、`eucli-testdata`、`verify-testdata`、`verify-repro-build` 与 `ci-route` | 执行静态门禁、生成模板/冲突样本、跑沙箱/可复现验证或自测工具链时 |
| [动作编排清单 (`eucli-run.json`)](eucli-run.json) | 底层验证原子与分层组合编排（`verify-fast` / `verify-all` / `*-local` / `ci-*`） | 执行本地构建、测试或云端 CI 路由验收时 |
| [发布通道清单 (`eucli-cli.json`)](eucli-cli.json) | `eucli-cli` 跨平台打包与版本校验清单 | 本地打包或核对发版产物清单时 |

## 发布（Release）

- **默认方式（云端发布）**：在 GitHub Actions 手动触发 [`.github/workflows/release.yml`](./.github/workflows/release.yml)（或命令行执行 `gh workflow run release.yml -f dry_run=true` 预演、`gh workflow run release.yml` 正式发布）。底层调用 Layer-2 领域发布仓 `eucli-projects/eucli-cli-release-workflows/.github/workflows/release-cli.yml@main`（运行时动态拼接 Layer-1 纯核 `eucli-projects/release-workflows`），构建产物后发布到本仓 GitHub Releases 并原子更新 `eucli-projects/eucli-cli-release` 的 `catalog.json`；组织公开仓自动继承 `INDEX_REPO_TOKEN`。
- **可选方式（本地发布）**：仅在明确要求本地执行时，使用同一套零依赖 Layer-2 领域引擎 `eucli-projects/eucli-cli-release-workflows`（`node <eucli-cli-release-workflows>/bin/cli-release.mjs --core <release-workflows> --repo . ...`，运行时拼接 Layer-1 纯核 `eucli-projects/release-workflows`），不使用已退役的旧版外部发布 CLI。

<!-- edm-dep: eucli-run.json @ d62086ee0a5a -->
