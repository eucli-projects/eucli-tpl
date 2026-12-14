> 归属：[文档总索引](./README.md)

# 预设编排与排除规则（`presets`）

预设是 `etpl` 的核心清单条目，描述“从哪些真实源文件/目录读取内容，映射到目标目录的哪些相对位置”。

---

## 一、预设数据结构

单条预设定义（通过 `etpl preset set <名称> --file <路径|->` 写入）：

```json
{
  "description": "标准仓库文档与基础配置骨架",
  "tags": ["repo", "bootstrap"],
  "includes": ["git-baseline"],
  "entries": [
    {
      "id": "readme-template",
      "kind": "file",
      "source": "E:/templates/standard-repo/README.md",
      "dest": "README.md"
    },
    {
      "id": "docs-tree",
      "kind": "dir",
      "source": "E:/templates/standard-repo/docs",
      "dest": "docs",
      "exclude": ["*.tmp", "drafts"],
      "useDefaultExcludes": true
    }
  ]
}
```

---

## 二、路径指针与 `dest` 映射规则

1. **源指针 `source`**：保存为规范化的绝对路径；JSON 文件（`--file`）中 `entries[].kind` 为必填字段（`file` 或 `dir`）。登记时默认立即检查路径是否存在及类型是否匹配（`--allow-missing-source` 同时适用 `--file` 与快捷模式）。
2. **文件条目（`kind: "file"`）**：
   - 省略 `dest` 时，默认落到 `<target-dir>/<源文件名>`。
   - 显式指定 `dest`（如 `docs/usage.md`）时，落到 `<target-dir>/docs/usage.md` 并自动补齐所需父目录（禁止以 `/` 或 `\` 结尾）。
3. **目录条目（`kind: "dir"`）**：
   - 省略 `dest` 或设为 `.` 时，把源目录内部所有子目录与文件直接铺入 `<target-dir>`。
   - 显式指定 `dest`（如 `docs`）时，铺入 `<target-dir>/docs/` 下，完整保留源目录内部层级（含空子目录）。
4. **相对路径与 Windows 安全规范**：`dest` 必须是相对路径，严禁绝对路径、驱动器盘符、`..` 越界穿越、控制字符、纯点段、尾随点或空格以及 Windows 保留设备名。

---

## 三、组合复用与排除规则

- **组合复用（`includes`）**：按深度优先展开子预设，自动去重菱形引用，检测到循环引用立即报错（退出码 `2`）。
- **默认安全排除**：扫描目录树时默认启用全局 `defaultExcludes`（内置 `.git`、`.hg`、`.svn`、`.DS_Store`、`Thumbs.db`），避免误将版本库元数据或系统垃圾文件写入新仓库。单条目可通过 `useDefaultExcludes: false` 关闭，也可叠加条目专属 `exclude` 匹配规则（支持按段名或相对路径 glob 匹配；Windows 下默认大小写不敏感）。

---

## 四、安全写入与引用保护

- **乐观锁**：每次变更预设递增版本号，传入 `--expected-version <N>` 防并发覆盖（冲突返回退出码 `6`）。
- **预演与校验**：`etpl preset set/remove --dry-run` 零落盘预演；`etpl preset validate --all` 实时核验所有源指针存活、类型一致、无环路且无计划内路径撞车。
- **引用保护**：删除仍被其他预设 `includes` 引用的子预设时默认拦截（退出码 `6`），需显式 `--force` 方可强制删除。
