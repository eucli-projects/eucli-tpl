> 归属：[开发工具总索引](../../README.md)

# `eucli-testdata`：`eucli-tpl` 业务测试数据生成器

按「必备基底 + 业务主题原子 + 自由预设」结构为 `etpl` 生成确定性双源测试数据（`base-minimal`、`mixed-github`、`bulk-random`、`conflict-sample`、`broken-source` 及 `minimal` / `showcase` / `stress` 预设），支持全新铺底、增量追加、重置与安全清理。

## 定位与禁区

- **负责**：仅向 `--out` 显式指定的外部目录写入数据；默认使用固定随机种子与固定基准时间戳保证跨机确定性复现；通过 `.eucli-testdata.json` 标记清单守护 `--reset` 与 `clean` 边界。
- **绝不负责**：向当前工作目录、源码仓库内部、盘符根目录、系统目录、用户主目录、`ETPL_DATA_DIR` 重叠路径或无合法标记的非空目录写入或删除任何文件。

## 调用方式

完整子命令与参数见 `go -C .dev-tools run ./cmd/eucli-testdata --help`；列出全部业务预设与主题：

```text
go -C .dev-tools run ./cmd/eucli-testdata list
```
