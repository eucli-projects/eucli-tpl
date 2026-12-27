> 归属：[开发工具总索引](../../README.md)

# `verify-testdata`：`eucli-tpl` 测试数据与端到端消费验收原子

在独立临时沙箱中黑盒驱动 `eucli-testdata` 与真实编译的 `etpl` 二进制，核验同种子双次生成确定性、本地与模拟 GitHub 混编落盘、冲突零覆盖（退出码 6）、缺源报错（退出码 5）、批量压力样本校验、非法/未标记路径拒绝保护、`clean` 安全回收及运行前后源码树零污染。

## 调用方式

完整参数见 `go -C .dev-tools run ./cmd/verify-testdata --help`。
