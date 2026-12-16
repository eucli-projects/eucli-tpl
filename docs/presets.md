> 归属：[文档总索引](./README.md)

# 双源预设编排与安全写入（`presets`）

`etpl` 中所有预设完全平级（名称规则：`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`），不支持预设嵌套预设；每个预设直接包含一条或多条源条目（`entries`）。

---

## 一、条目结构

### 1. 本地路径条目（`sourceType: "local"`）

- `source`：本地文件或目录路径（保存时自动规范化为绝对路径）。
- `kind`：`file` 或 `dir`（命令行快捷登记时如源已存在会自动探测）。
- `dest`：落盘到目标目录内的相对路径（文件默认取源文件名，目录默认 `.`）。
- `exclude` / `useDefaultExcludes`：目录扫描排除模式（默认启用 `.git`、`.hg`、`.svn`、`.DS_Store`、`Thumbs.db`）。

### 2. GitHub 纯净源码条目（`sourceType: "github"`）

- `repo`：严格 `owner/repo` 格式（不带协议头与 `.git` 后缀）。
- `ref`：可选分支名、标签名或提交 SHA（留空则取仓库默认分支）。
- `subPath`：仓库内正斜杠相对路径（`kind: file` 必填；`kind: dir` 留空表示下载整仓）。
- `kind`：`file` 或 `dir`（命令行省略时默认 `dir`）。
- `dest`：目标相对路径（文件默认取 `subPath` 末段文件名，目录默认 `.`）。

---

## 二、标准命令行写入与多形态输入

统一通过命令行写入，由程序校验后原子落盘并自动同步派生索引 `index.json`：

- **新建或覆写单条目预设**：`etpl preset set <名称> --source <PATH>` 或 `--github <owner/repo> [--ref ...] [--subpath ...] [--kind file|dir]`
- **追加混编条目**：`etpl preset add-entry <名称> (--source ... | --github ...)`，轻松把多个本地模板与多个 GitHub 模板收进同一预设
- **结构化 JSON 导入**：`etpl preset set <名称> --spec-file preset.json`（路径传 `-` 走标准输入，严禁未知字段）
- **安全写入选项**：支持 `--expected-version N` 乐观锁防并发覆盖、`--dry-run` 预演校验与 `--allow-missing-source` 预登记暂未就绪的本地路径
