package cli

import (
	"fmt"

	euclitpl "eucli-tpl"
	"eucli-tpl/internal/exitcode"
)

func (e *runtimeEnv) runHelp(args []string) int {
	if len(args) == 0 {
		e.out(rootHelp())
		return exitcode.OK
	}
	return e.showCommandHelp(args[0], args[1:])
}

func (e *runtimeEnv) showCommandHelp(cmd string, _ []string) int {
	switch cmd {
	case "help":
		e.out(rootHelp())
	case "apply":
		e.out(applyHelp())
	case "preset":
		e.out(presetHelp())
	case "config":
		e.out(configHelp())
	case "guide":
		e.out(guideHelp())
	case "version":
		e.out(versionHelp())
	default:
		return e.fail(exitcode.InvalidArg(fmt.Sprintf("未知命令 %q（运行 `etpl --help` 查看可用命令）", cmd)))
	}
	return exitcode.OK
}

func rootHelp() string {
	return fmt.Sprintf(`etpl %s - 指针式模板预设安全实例化 CLI（eucli-tpl）

用法:
  etpl [全局选项] <命令> [子命令] [参数...]

命令:
  apply     写前全量严检，按具名预设将源模板读出并写入指定目标目录
  preset    管理模板预设指针清单（list / show / set / patch / add-entry / remove-entry / remove / validate）
  config    管理全局便携配置与默认排除规则（show / set / reset）
  guide     阅读内嵌多主题体系指南与安全落盘契约（无参数列目录 / <主题名> / all）
  version   输出当前版本号
  help      查看命令操作手册

全局选项:
  --data-dir <DIR>  覆盖便携数据目录（默认 <exe目录>/etpl-data，也可用 ETPL_DATA_DIR）
  --json            以结构化 JSON 输出结果与错误
  -v, --version     输出版本号
  -h, --help        显示帮助信息

退出码:
  0  成功
  1  通用/内部 I/O 错误（INTERNAL_ERROR）
  2  参数或合法性错误（INVALID_ARGUMENT / VALIDATION_FAILED / TARGET_INVALID / SOURCE_TARGET_OVERLAP）
  3  配置或数据目录错误（DATA_DIR_INVALID / CONFIG_INVALID）
  4  源模板异常或超限（SOURCE_INVALID / SOURCE_READ_FAILED / SOURCE_LIMIT_EXCEEDED）
  5  目标预设或源路径不存在（PRESET_NOT_FOUND / SOURCE_NOT_FOUND / GUIDE_NOT_FOUND）
  6  冲突拦截（TARGET_CONFLICT / PLAN_CONFLICT / VERSION_CONFLICT / PRESET_IN_USE）

查看详情:
  etpl help <命令>    例如  etpl help apply
  etpl guide          查看指针心智、两阶段预检与零覆盖契约
`, euclitpl.Version())
}

func applyHelp() string {
	return `etpl apply - 按具名预设严格预检并将源模板写入指定目录

用法:
  etpl apply <预设名> --to <目标目录> [选项]

选项:
  --to <DIR>                         必填：显式指定目标输出目录
  --on-conflict <fail|skip|overwrite>
                                     同名文件冲突策略（默认 fail：发现任一冲突立即拒写且零改动）
  --dry-run                          执行完整阶段 1 预检并展示写入计划，零落盘
  --json                             输出结构化 JSON

示例:
  etpl apply repo-skeleton --to E:\work\new-repo --dry-run
  etpl apply repo-skeleton --to E:\work\new-repo
  etpl apply repo-skeleton --to E:\work\existing-repo --on-conflict skip
`
}

func presetHelp() string {
	return `etpl preset - 管理模板预设指针清单（只记路径指针，绝不囤积副本）

用法:
  etpl preset list [--tag <TAG>] [--json]
  etpl preset show <名称> [--resolved] [--json]
  etpl preset set <名称> (--file <PATH|-> | 快捷参数...) [--expected-version N] [--allow-missing-source] [--dry-run] [--json]
  etpl preset patch <名称> [增量参数...] [--expected-version N] [--dry-run] [--json]
  etpl preset add-entry <名称> --source <PATH> [条目参数...] [--expected-version N] [--allow-missing-source] [--dry-run] [--json]
  etpl preset remove-entry <名称> --entry-id <ID> [--expected-version N] [--dry-run] [--json]
  etpl preset remove <名称> [--expected-version N] [--force] [--dry-run] [--json]
  etpl preset validate [<名称> | --all] [--json]

set 快捷参数（整包覆写，与 --file 互斥；单值参数禁止重复传入）:
  --source <PATH>            指向源文件或源目录的路径（自动规范化为绝对路径）
  --kind <file|dir>          源类型（省略时根据本地路径自动探测；注：--file JSON 内 entries[].kind 必填）
  --dest <RELPATH>           映射到目标目录内的相对路径（文件默认取源文件名，目录默认 .）
  --entry-id <ID>            条目自定义标识
  --exclude <PATTERN>        目录扫描附加排除模式（可重复）
  --no-default-excludes      禁用全局默认排除规则（.git / .DS_Store 等）
  --include <预设名>          引用子预设组合复用（可重复）
  --desc <TEXT>              预设简介
  --tag <TAG>                预设标签（可重复）

通用寄存器选项（同时适用 --file 与快捷参数）:
  --allow-missing-source     登记时允许源路径暂不存在（apply 时仍强制校验）

patch 增量参数（仅修改元信息/标签/组合引用，保留现有条目）:
  --desc <TEXT>              更新预设简介
  --add-tag <TAG>            追加标签（可重复）
  --remove-tag <TAG>         移除标签（可重复）
  --add-include <预设名>     追加引用子预设（可重复）
  --remove-include <预设名>  移除引用子预设（可重复）

示例:
  etpl preset set git-base --source E:\templates\base\.gitattributes
  etpl preset add-entry git-base --source E:\templates\base\.editorconfig --entry-id editorconfig
  etpl preset set full-repo --file preset.json
  etpl preset validate --all
`
}

func configHelp() string {
	return `etpl config - 管理便携全局配置与安全护栏

用法:
  etpl config show [--json]
  etpl config set [选项] [--expected-version N] [--dry-run] [--json]
  etpl config reset --yes [--expected-version N] [--dry-run] [--json]

set 选项:
  --max-files <N>               单次实例化的最大文件数上限（默认 5000）
  --max-total-bytes <N>         单次实例化的最大总字节数上限（默认 104857600）
  --default-exclude <PATTERN>   重置并设置全局默认排除列表（可重复）
  --clear-default-excludes      清空全局默认排除列表

示例:
  etpl config show
  etpl config set --max-files 10000 --expected-version 0
  etpl config reset --dry-run
`
}

func guideHelp() string {
	return `etpl guide - 阅读内嵌多主题体系指南

用法:
  etpl guide [list | <主题名> | all] [--json]

可用主题:
  overview   体系概览与指针事实源心智
  presets    预设编排与排除规则
  safety     两阶段安全预检与零覆盖契约
  usage      日常使用与语义退出码
  all        一次输出全部主题全文
`
}

func versionHelp() string {
	return `etpl version - 输出版本号

用法:
  etpl version [--json]
  etpl --version
`
}
