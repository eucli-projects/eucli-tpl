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

## 导航

| 文档 / 清单 | 干嘛的 | 什么时候必读 |
| --- | --- | --- |
| [docs/README.md](./docs/README.md) | 对外文档总索引：核心理念、双源预设编排、GitHub 纯净下载、两阶段安全契约与检索用法 | 首次使用 `etpl`、配置本地/GitHub 模板或排查冲突时 |
| [.dev-tools/README.md](./.dev-tools/README.md) | 开发工具与验证原子总索引：静态门禁、密钥扫描、测试数据生成器、沙箱消费与可复现构建验证 | 执行静态门禁、生成测试数据、跑全量验证或自测工具链时 |
| [eucli-cli.json](./eucli-cli.json) | `eucli-cli` 发布通道清单 | 本地打包或接入发布流水线时 |
| [eucli-run.json](./eucli-run.json) | 原子验证动作与分层组合编排（`verify-fast` / `verify-all`） | 执行本地构建或自动化验收时 |

## 发布（Release）

- **默认方式（云端发布）**：在 GitHub Actions 手动触发 [`.github/workflows/release.yml`](./.github/workflows/release.yml)（或命令行执行 `gh workflow run release.yml -f dry_run=true` 预演、`gh workflow run release.yml` 正式发布）。底层调用 Layer-2 领域发布仓 `eucli-projects/eucli-cli-release-workflows/.github/workflows/release-cli.yml@main`（运行时动态拼接 Layer-1 纯核 `eucli-projects/release-workflows`），构建产物后发布到本仓 GitHub Releases 并原子更新 `eucli-projects/eucli-cli-release` 的 `catalog.json`；组织公开仓自动继承 `INDEX_REPO_TOKEN`。
- **可选方式（本地发布）**：仅在明确要求本地执行时，使用同一套零依赖 Layer-2 领域引擎 `eucli-projects/eucli-cli-release-workflows`（`node <eucli-cli-release-workflows>/bin/cli-release.mjs --core <release-workflows> --repo . ...`，运行时拼接 Layer-1 纯核 `eucli-projects/release-workflows`），不使用已退役的旧版外部发布 CLI。
