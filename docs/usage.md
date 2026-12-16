> 归属：[文档总索引](./README.md)

# 顶层导读、检索、索引与语义退出码（`usage`）

---

## 一、自定义顶层导读（`portal`）

平级预设增多后，可用 `portal` 维护一份精简的手动总目录，作为人与 AI 的第一入口：

- `etpl portal`（或 `etpl portal show [--raw] [--json]`）：查看顶层导读。
- `etpl portal set (--content <TEXT> | --content-file <PATH|-> | --spec-file <PATH|->)`：更新导读（支持 `--expected-version` 与 `--dry-run`）。
- `etpl portal clear`：清空导读正文并推进版本号。

---

## 二、跨源检索（`search`）

`etpl search <关键词>` 同时检索预设名、简介、标签、本地源路径、目标路径与 GitHub 仓库/分支/子路径：

- 过滤选项：`--source-type local|github`、`--tag <TAG>`、`--case-sensitive`、`--limit N`、`--json`。

---

## 三、派生 JSON 索引维护

`index.json` 在每次命令行写入时自动同步，记录每个预设的本地与 GitHub 条目数及仓库摘要（不上 SQLite）：

- `etpl index show`：查看当前索引概览。
- `etpl index verify`：核对 `index.json` 是否与事实源完全一致，漂移时返回退出码 `3`。
- `etpl index rebuild`：从 `presets/*.json` 无损重建索引。

---

## 四、便携数据目录与语义退出码

数据目录优先级：`--data-dir <DIR>` > `ETPL_DATA_DIR` > `<可执行文件同目录>/etpl-data`（绝不依赖 CWD，显式覆盖非法时拒绝回退）。

| 退出码 | 语义 | 典型机器错误码 |
| --- | --- | --- |
| `0` | 成功 | — |
| `1` | 内部 I/O 错误 | `INTERNAL_ERROR` |
| `2` | 参数、路径或源目标重叠非法 | `INVALID_ARGUMENT`、`VALIDATION_FAILED`、`TARGET_INVALID`、`SOURCE_TARGET_OVERLAP` |
| `3` | 配置、数据目录或索引错误 | `DATA_DIR_INVALID`、`CONFIG_INVALID`、`INDEX_OUT_OF_SYNC` |
| `4` | 源异常、GitHub 下载/鉴权失败或超限 | `SOURCE_INVALID`、`GITHUB_AUTH_FAILED`、`GITHUB_FETCH_FAILED`、`SOURCE_LIMIT_EXCEEDED` |
| `5` | 预设、本地源或 GitHub 目标不存在 | `PRESET_NOT_FOUND`、`SOURCE_NOT_FOUND`、`GUIDE_NOT_FOUND` |
| `6` | 目标冲突、计划撞车或版本冲突 | `TARGET_CONFLICT`、`PLAN_CONFLICT`、`VERSION_CONFLICT` |
