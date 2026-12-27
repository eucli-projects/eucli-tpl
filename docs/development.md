> 归属：[文档总索引](./README.md)

# 构建与验证（`development`）

本仓库采用纯标准库 Go 实现，零第三方依赖，离线即可完成编译、静态治理与全量验证。全部底层验证原子与上层薄封装编排统一收口在 [eucli-run.json](../eucli-run.json)，开发期验证套件见 [.dev-tools/README.md](../.dev-tools/README.md)。

## 环境要求

- Go 1.24 及以上（当前开发基线为 Go 1.27）
- 静态门禁依赖本机 `golangci-lint`（v2）、`gitleaks`（v8+）与 `edm`

## 分层验证入口

| 层次 | 动作名 | 覆盖内容 |
| --- | --- | --- |
| 静态门禁 | `verify-static` | `gofmt` / `go build` / `go vet` / `golangci-lint`（根仓与 `.dev-tools`）、`gitleaks` 三模式脱敏密钥扫描、`edm` 一跳文档体检、`verify-ssot`、`verify-lint-baseline`、`verify-timeout-baseline`（`AP-01`）及 `verify-test-system`（含 `SIZE-01`、`CI-01`/`CI-02` 与 `TPL-01`） |
| 单元与契约 | `verify-unit` | 核心包单元测试（含模拟 GitHub 服务器单文件/归档/鉴权/安全解包）、CLI 版本/发布清单契约测试、属性/模糊测试与 `.dev-tools` 全套自测 |
| 实机与沙箱（默认云端 CI） | `verify-instances` / `verify-instances-local` | `verify-instances` 默认经 `.dev-tools/cmd/ci-route` 路由到双平台云端 CI；离线本机跑黑盒 CLI E2E、隔离探针、测试数据沙箱消费、可复现构建、性能基准与按仓占位入口请用 `verify-instances-local` |
| 快速闭环（本机秒跑） | `verify-fast` | `verify-static` + `verify-unit` |
| 全量交付验收（默认云端 CI） | `verify-all` / `verify-all-local` | `verify-all` 默认经 `ci-route` 接管/触发云端双平台 CI（未推送时明确拦截提示）；离线本机全量运行请用 `verify-all-local` |

## 常用直调命令

- **正式可复现编译（Windows）**：`go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o dist/etpl.exe ./cmd/etpl`
- **正式可复现编译（Linux）**：`CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o dist/etpl ./cmd/etpl`
- **跨平台统一动作执行器**：`go -C .dev-tools run ./cmd/run-actions --root .. verify-fast`（离线全量 `verify-all-local`；已推送分支直接 `verify-all` 路由云端 CI）
- **单元测试与黑盒 E2E**：`go test -count=1 ./...`
- **性能基准采样**：`go test -run NONE -bench . -benchmem ./tests/...`
- **文档一跳与严格体检（直调）**：`edm check --mode source --strict .`（对应 `eucli-run.json` 的 `doc-check` 与 `atom-doc-check` 动作）
- **测试数据生成清单**：`go -C .dev-tools run ./cmd/eucli-testdata list`

## 跨平台与云端 CI

- 本工具支持 Windows（`windows-x86_64`）与 Linux（`linux-x86_64` / `linux-aarch64`）三平台运行与构建；数据目录文件锁与目标路径合法性校验在非 Windows 上采用 `flock` 与 POSIX 路径规则。
- 仓库通过 [`.github/workflows/ci.yml`](../.github/workflows/ci.yml)（忽略仓内非内嵌 `**/*.md`，但放行内嵌进二进制的 `docs/*.md`）在 GitHub Actions 运行 `ubuntu-latest` + `windows-latest` 双平台全量验证（统一经 `run-actions` 执行 `verify-all-local`，叠加 Linux 竞态单测），并在通过后构建三平台正式二进制；独立文档门禁 [`.github/workflows/doc-check.yml`](../.github/workflows/doc-check.yml) 调用 `eucli-projects/eucli-doc-manager/.github/workflows/reusable-doc-check.yml@main` 守护每次推送与 PR。
- 查看云端 CI 请使用低频命令：`eucli-run run eucli-tpl ci-status` 或 `eucli-run run eucli-tpl ci-watch -- <run-id>`。

## 发布（Release）

- **默认方式（云端发布）**：在 GitHub Actions 手动触发 [`.github/workflows/release.yml`](../.github/workflows/release.yml)（例如 `gh workflow run release.yml -f dry_run=true` 预演，`gh workflow run release.yml` 正式发布）。底层调用 Layer-2 领域发布仓 `eucli-projects/eucli-cli-release-workflows/.github/workflows/release-cli.yml@main`（运行时动态拼接 Layer-1 纯核 `eucli-projects/release-workflows`），成品发布到本仓 GitHub Releases 并原子更新 `eucli-projects/eucli-cli-release` 的 `catalog.json`；组织公开仓自动继承 `INDEX_REPO_TOKEN`。
- **可选方式（本地发布）**：仅在明确要求本地执行时，使用同一套零依赖 Layer-2 领域引擎 `eucli-projects/eucli-cli-release-workflows`（`node <eucli-cli-release-workflows>/bin/cli-release.mjs --core <release-workflows> --repo . ...`，运行时拼接 Layer-1 纯核 `eucli-projects/release-workflows`），不使用已退役的旧版外部发布 CLI。
