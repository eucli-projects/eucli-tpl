package cli

import (
	"fmt"

	euclitpl "eucli-tpl"
)

func mainHelpText() string {
	return fmt.Sprintf(`etpl %s - 本地路径与 GitHub 纯净源码模板安全实例化 CLI（eucli-tpl）

用法:
  etpl [全局选项] <命令> [子命令] [参数...]

命令:
  apply     写前全量严检，按平级预设将本地或 GitHub 纯净源码安全落盘到目标目录
  portal    查看或编辑自定义顶层导读目录（show / set / clear）
  preset    管理平级双源预设（list / show / set / patch / add-entry / remove-entry / remove / validate）
  search    跨本地路径与 GitHub 仓库条目执行检索
  index     查看、校验或重建派生 JSON 索引（show / verify / rebuild）
  config    管理全局便携配置、安全上限与默认排除规则（show / set / reset）
  guide     阅读内嵌多主题体系指南（无参数列目录 / <主题名> / all）
  version   输出当前版本号
  help      查看命令操作手册

全局选项:
  --data-dir <DIR>  覆盖便携数据目录（默认 <exe目录>/etpl-data，也可用 ETPL_DATA_DIR）
  --json            以结构化 JSON 输出结果与错误
  -v, --version     输出版本号
  -h, --help        显示帮助信息

退出码:
  0  成功
  1  内部 I/O 错误（INTERNAL_ERROR）
  2  参数或路径非法（INVALID_ARGUMENT / VALIDATION_FAILED / TARGET_INVALID / SOURCE_TARGET_OVERLAP）
  3  配置、数据目录或索引错误（DATA_DIR_INVALID / CONFIG_INVALID / INDEX_OUT_OF_SYNC）
  4  源异常、下载失败、鉴权失败或超限（SOURCE_INVALID / GITHUB_AUTH_FAILED / GITHUB_FETCH_FAILED / SOURCE_LIMIT_EXCEEDED）
  5  目标预设或源路径不存在（PRESET_NOT_FOUND / SOURCE_NOT_FOUND / GUIDE_NOT_FOUND）
  6  冲突拦截（TARGET_CONFLICT / PLAN_CONFLICT / VERSION_CONFLICT）

查看详情:
  etpl help <命令>    例如  etpl help preset
  etpl portal         查看维护好的顶层模板导读目录
  etpl guide          查看指针心智、GitHub 纯净下载与两阶段安全契约
`, euclitpl.Version())
}

func helpFor(topic string) (string, bool) {
	switch topic {
	case "":
		return mainHelpText(), true
	case "apply":
		return `etpl apply - 写前严检并安全落盘模板预设

用法:
  etpl apply <预设名> --to <目标目录> [--on-conflict fail|skip|overwrite] [--dry-run] [--json]

说明:
  含 GitHub 条目时自动免 git clone 下载纯净文件或源码包至隔离临时区，与本地源一并
  进入阶段 1 全量预检（缺源、越界、重叠与已有文件冲突），全部通过后再阶段 2 干净落盘；
  默认零静默覆盖（--on-conflict fail），结束后自动清理临时区。
`, true
	case "portal":
		return `etpl portal - 管理自定义顶层导读目录

用法:
  etpl portal [show] [--raw] [--json]
  etpl portal set (--content <TEXT> | --content-file <PATH|-> | --spec-file <PATH|->) [--expected-version N] [--dry-run] [--json]
  etpl portal clear [--expected-version N] [--dry-run] [--json]
`, true
	case "preset":
		return `etpl preset - 管理平级双源模板预设（无嵌套，只记指针不囤副本）

用法:
  etpl preset list [--source-type local|github] [--tag <TAG>] [--json]
  etpl preset show <名称> [--json]
  etpl preset set <名称> (--spec-file <PATH|-> | --file <PATH|-> | 快捷参数...) [--expected-version N] [--allow-missing-source] [--dry-run] [--json]
  etpl preset patch <名称> [--desc <TEXT>] [--add-tag <T>] [--remove-tag <T>] [--expected-version N] [--dry-run] [--json]
  etpl preset add-entry <名称> (--source <PATH> | --github <owner/repo>) [条目参数...] [--expected-version N] [--allow-missing-source] [--dry-run] [--json]
  etpl preset remove-entry <名称> --entry-id <ID> [--expected-version N] [--dry-run] [--json]
  etpl preset remove <名称> [--expected-version N] [--dry-run] [--json]
  etpl preset validate [<名称> | --all] [--json]

本地条目参数:
  --source <PATH>        本地源文件或目录路径（自动规范化为绝对路径）
  --kind <file|dir>      本地源省略时自动探测

GitHub 纯净源参数（零 git clone，私有仓自动复用本机 gh 登录态）:
  --github <owner/repo>  GitHub 仓库标识（如 eucli-projects/templates）
  --ref <REF>            可选分支名、标签名或提交 SHA（默认仓库主分支）
  --subpath <PATH>       仓库内相对路径（--kind file 必填；--kind dir 留空表示整仓）
  --kind <file|dir>      条目类型（--github 省略时默认为 dir）

通用条目参数:
  --dest <RELPATH>       目标目录内相对落点（文件默认取源文件名，目录默认 .）
  --entry-id <ID>        条目自定义标识
  --exclude <PATTERN>    附加排除模式（可重复）
  --no-default-excludes  禁用全局默认排除规则
`, true
	case "search":
		return `etpl search - 跨本地路径与 GitHub 仓库条目检索预设

用法:
  etpl search <关键词> [--source-type local|github] [--tag <TAG>] [--case-sensitive] [--limit N] [--json]
`, true
	case "index":
		return `etpl index - 管理派生 JSON 索引（index.json）

用法:
  etpl index [show] [--json]
  etpl index verify [--json]
  etpl index rebuild [--json]
`, true
	case "config":
		return `etpl config - 管理全局便携配置与安全上限

用法:
  etpl config [show] [--json]
  etpl config set [--max-files N] [--max-total-bytes N] [--max-download-bytes N]
                  [--github-api-base URL] [--github-timeout-ms N]
                  [--add-exclude PAT] [--remove-exclude PAT] [--dry-run] [--json]
  etpl config reset [--dry-run] [--json]
`, true
	case "guide":
		return `etpl guide - 阅读内嵌多主题体系指南

用法:
  etpl guide [list | <主题名> | all] [--json]

可用主题:
  overview   体系概览（平级独立预设与指针事实源心智）
  presets    本地路径与 GitHub 源预设编排与安全写入
  github     GitHub 免克隆纯净下载与自动凭据探测机制
  safety     两阶段安全预检与默认零覆盖落盘契约
  usage      顶层导读、检索、索引维护与语义退出码
  all        一次输出全部主题全文
`, true
	default:
		return "", false
	}
}
