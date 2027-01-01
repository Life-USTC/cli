# Life@USTC CLI

`life-ustc` 是 [Life@USTC](https://life-ustc.tiankaima.dev) 的命令行客户端。
查询公开目录用 `catalog`，管理自己的日程和待办用 `workspace`，直接查询中国科大各站点用
[`portal`](#直接查询校方系统)。前两者使用 [Life@USTC Server](https://github.com/Life-USTC/server)
的[接口和权限](https://github.com/Life-USTC/server/blob/main/docs/policies/interface-hierarchy.yaml)，
校方直连使用单独的门户授权。

## 安装与版本

从 [GitHub Releases](https://github.com/Life-USTC/CLI/releases) 下载发布包，或用 Go 安装最新稳定版。

```bash
go install github.com/Life-USTC/CLI/cmd/life-ustc@latest
life-ustc --version
life-ustc catalog bus --help
```

本文介绍当前源码。若版本为 `0.3.0`，校车帮助中只有 `timetable`，可用下方的[兼容查询](#兼容查询)。使用 Go 1.26 或更高版本可安装主分支。要复现某次开发构建，把 `@main` 换成 `@` 和该次提交的完整 SHA。尚未合并的功能需指定相应分支或提交。

```bash
go install github.com/Life-USTC/CLI/cmd/life-ustc@main
```

### 诊断版本与登录

命令找不到或登录后仍然无法查询时，先检查终端实际调用的版本。开发构建会显示提交号，本地有未提交改动时带 `-dirty` 后缀。`doctor` 汇总 PATH 中的副本、Client Core 版本、补全与两套授权。同一文件的符号链接只计为一份。

```bash
type -a life-ustc
life-ustc doctor
life-ustc auth status --check
```

`doctor` 和 `auth status` 默认离线，添加 `--check` 后联网核验授权，必要时续期。多个进程共用同一份平台登录时会协调续期。平台登录使用 `account login`，校方授权见[直接查询校方系统](#直接查询校方系统)。若提示单个校方服务拒绝访问或账号不可用，请核对教学身份和该站点的访问权限。

旧版 CLI 的登录可能仍能查询个人资料，却缺少收藏或第二课堂等权限。续期只延续原有授权。若 `life-ustc auth status --check` 显示缺失的权限，运行 `life-ustc account login --device` 核对并重新授权。每项校方检查最多等待一分钟，Blackboard 只检查日历目录访问权限。

### 安装命令补全

用 `life-ustc completion zsh` 查看补全脚本。只想为自己启用补全时，开发版支持 `life-ustc completion install --user -s zsh`。将 `zsh` 换成 `bash`、`fish` 或 `powershell` 即可指定其他终端。安装后重启对应的 shell，输入 `life-ustc cat`，按 Tab 补全为 `catalog`。

本地安装会在 Bash 的 `~/.bashrc`、Zsh 的 `.zshrc` 或 PowerShell 的启动文件中加入一段带标记的配置。Bash 登录设置保持不变。若登录时没有加载 `~/.bashrc`，请在 Bash 中运行 `source ~/.bashrc`。Fish 自动加载补全目录里的脚本。

省略 `--user` 时，Bash 和 Zsh 会优先使用可写的系统补全目录。已经手动配置过补全时，可以保留原配置，直接使用 `life-ustc completion <shell>` 生成脚本。

## 快速上手

下面两条公开查询无需登录，分别显示当前学期和学期内部编号（`id`）。开发版的 `catalog` 命令不会读取或刷新已保存的登录凭据。通用的 `api` 命令可能使用已保存的登录信息。

```bash
life-ustc catalog semester current
life-ustc api catalog/semesters/current --jq '.id'
```

查看个人待办前先登录。无浏览器环境可用 `life-ustc account login --device`。

```bash
life-ustc account login
life-ustc workspace todo --pending
```

用 `life-ustc account session` 查看当前服务器和登录状态。退出其他服务器时，使用 `life-ustc account logout --server https://example.com --json`。结果中的 `removed` 表示是否移除了该服务器的本地登录信息。

开发版的 `account session` 仅读取本地凭据。访问令牌即将到期时仍显示 `active (expires soon)`，需要登录的请求会尝试提前刷新。刷新服务暂时不可用时，请稍后重试。若提示登录失效，运行 `life-ustc account login`。若提示无法保存新凭据，先检查配置目录的写入权限，再重新登录。

`account token` 会输出访问令牌。加 `--json` 时仅返回 `accessToken` 字段。请勿把令牌写到日志或聊天记录。

客户端会在执行命令前检查 `--format`、`--jq` 和 `--template` 的语法。依赖返回值的筛选错误仍可能发生在请求完成后，重试写入前请先核对结果。

## 兼容查询

以下示例在 `v0.3.0` 和开发版均可使用。`api` 带 `-f` 时默认发送 POST 请求，查询时请明确写出 `-X GET`。

`v0.3.0` 的 `--day-type auto` 可能漏掉周末班次。先查校车站点编号，再用发车接口查询下一班。省略 `atTime` 使用当前时间，指定时间时请带上时区。

```bash
life-ustc api catalog/bus --jq '.campuses[] | [.id,.namePrimary]'
life-ustc api -X GET catalog/bus/next -f originCampusId=1 -f destinationCampusId=2 --jq '.nextDeparture'
life-ustc api -X GET catalog/bus/next -f originCampusId=1 -f destinationCampusId=2 -f atTime=2026-12-12T06:00:00+08:00 --jq '.nextDeparture'
```

教务校区和校车站点使用不同的编号。查询英文校区名称或教学班教室时，可直接读取服务端返回的字段。

```bash
life-ustc api -X GET catalog/metadata -f locale=en-us --jq '.campuses[] | [.id,.namePrimary]'
life-ustc api -X GET catalog/sections/178547 -f locale=en-us --jq '.schedules[] | [.id,.room.namePrimary]'
```

`v0.3.0` 的天气摘要未列出预警。可在 JSON 的 `alerts` 中查看预警，`current.temperature` 为 `null` 表示暂无实测气温，`0` 表示零摄氏度。

```bash
life-ustc catalog weather --location-key ustc-gaoxin --json
```

## 离线查询命令

`help` 可逐级查看子命令、别名、选项和示例。查询帮助无需登录，不会执行目标命令。`help <命令>` 和 `<命令> --help` 都支持 `--json` 和 `--jq`。

```bash
life-ustc help tree
life-ustc help tree workspace
life-ustc help search 班车
life-ustc schema workspace todo list
life-ustc help --jq '.commands[].name'
life-ustc help catalog bus next --jq '.flags[] | select(.required) | .name'
life-ustc workspace todo create --help --json
life-ustc workspace todo create --help --jq '.flags[].name'
```

`flags[].default` 是命令声明的默认值，`inherited` 标记继承的全局选项。未识别的帮助主题会返回非零退出码，并提示在哪一级查看可用命令。

### 常用查询与脚本

用 `help search` 搜索中文或英文关键词。输入旧命令（如 `life-ustc bus`）会提示当前入口。用别名保存常用命令和参数，调用时可以追加选项。别名保存在本地，请勿放入凭据。

保存别名时，带值的选项需同时给出参数。要临时覆盖已保存的 `--server` 等选项，请把新值写在别名后面。前置选项与保存的参数冲突时命令会停止。

```bash
life-ustc alias set buses catalog bus
life-ustc buses --json
life-ustc alias list
life-ustc alias delete buses
life-ustc catalog bus --web
```

带 `--web` 的查询可打开对应网页。脚本可用 `--no-input` 关闭交互，仍需显式提供写操作要求的确认选项。支持 `--paginate` 的列表从第一页连续读取，配合 `--limit` 限制总条数，不能同时指定 `--page`。

```bash
life-ustc catalog course list --paginate --limit 120 --no-input --jq '.data | length'
life-ustc help workspace todo list --jq '.jsonItemFields'
life-ustc workspace todo list --json id,title,completed
life-ustc workspace todo list --json id,title --template '{{range .}}{{println .title}}{{end}}'
```

`schema` 说明完整 JSON 的结构。帮助中的 `jsonFields` 表示顶层字段，`jsonItemFields` 表示列表中每条记录的字段。选取记录字段时输出数组，保留完整响应时仍可使用 `--jq '.todos[].title'`。字段选择后可以使用内置 jq 或 Go 文本模板，二者互斥。输入 `--json=` 或 `--jq` 后可按 Tab 查看候选字段。

## 命令域

| 域 | 能做什么 |
|----|----------|
| `catalog` | 公开事实：学期、课程、教学班、教师、课表、校车、校园链接、元数据、第二课堂活动与主办方、天气、教室地图、新闻公告 |
| `workspace` | 个人概览、完整个人日历 / iCal、课表、考试、待办 CRUD、作业完成态、个人收藏、班级身份、第二课堂活动提醒与主办方动态、提醒通知、校车偏好、链接置顶、上传 |
| `workspace school` | 直连校方站点：本科/研究生学期、课表、考试、成绩、作业，并可 `sync` 回 Life@USTC 订阅 |
| `portal` | 使用本机门户会话直接查校方数据，按主题提供只读查询、功能目录和 JSON Schema |
| `sync` | 预览课表和作业同步，加 `--apply` 应用变更 |
| `auth status` / `doctor` | 核验平台和门户授权、安装路径与补全 |
| `help` / `schema` / `alias` | 查看命令树、搜索主题、查询字段、管理本地别名 |
| `data collector` | 供采集程序通过标准输入输出生成校方请求描述、验证响应 |
| `community` | 评论（含反应）、描述、教学班作业、公开用户资料 |
| `account` | 登录 / 登出、session、token、资料、语言、当前客户端活动 |
| `api` | 对任意 REST 路径的逃生舱（适合脚本） |
| `config` / `completion` | 默认 server、教务程序偏好、shell 补全 |

交互终端下，裸的 `course` / `section` / `teacher` 列表会打开 TUI；加过滤或
`--no-interactive` 则输出表格。机器可读输出：`--json` / `--format json`，可用 `--jq`。

## 直接查询校方系统

先按用途定位命令。以下命令只读取本地定义，无需登录。

```bash
life-ustc portal --help
life-ustc portal list 班车
life-ustc portal features 教室
life-ustc help portal teaching rooms
life-ustc portal list --jq '.[] | select(.requiresLogin == false) | .command'
```

`list` 列出可执行的查询。`features` 还包括只有入口信息的服务，见 `coverage` 字段。
用 `portal auth status` 查看本机保存的授权，`portal auth whoami` 联网确认当前身份和可选身份。
旧版 `ustc-portal` 保存的授权可以直接使用。已有校方签发的门户令牌时，
运行 `life-ustc portal auth login` 从环境变量 `USTC_PORTAL_TOKEN` 验证并保存，
默认识别当前教学身份，也可用 `USTC_IDENTITY` 指定。授权工具可通过私有管道给
`portal auth login --stdin` 传入 JSON，必填 `token`，可选 `identity`。
勿把令牌放进命令行参数、历史或日志。

Linux 使用 `systemd-creds --user` 加密保存，macOS 和 Windows 使用系统凭据存储。
只在 Unix 系统上支持私有文件输入和 `USTC_PORTAL_SESSION_FILE`。在 Windows 上可用私有管道传给 `--stdin`，或使用上述环境变量登录。
后续查询可以清空上述环境变量，使用已保存的记录。`portal auth logout` 仅删除本机这份授权。
`account login` 和 `account logout` 只管理 Life@USTC 服务器会话。

| 想查什么 | 命令示例 |
| --- | --- |
| 办事服务、专题、常见问题 | `life-ustc portal service search --keyword 班车`、`portal topic list`、`portal faq categories` |
| 个人摘要 | `life-ustc portal me todos`、`portal me card`、`portal me messages` |
| 校园与园区班车 | `life-ustc portal bus schedule`、`portal bus gaoxin` |
| 全校开课与教室 | `life-ustc portal teaching semesters`、`portal teaching rooms --date 2027-03-15` |
| 个人教务与研究生服务 | `life-ustc portal academic semesters --identity graduate`、`portal graduate guide` |
| 第二课堂、资讯与周会 | `life-ustc portal activity list --limit 5`、`portal news notices`、`portal office meetings` |
| 其他资源 | `life-ustc portal library hours`、`portal faculty search --name 张`、`portal learn courses`、`portal journal topics`、`portal ai list` |

本研关联账号可用 `--identity graduate` 或 `--identity undergraduate` 仅指定一次查询的教学身份。
先用 `academic semesters` 查个人学期，再把对应的 `id` 用作 `academic schedule --semester-id`。
全校开课的 `teaching lessons` 使用 `teaching semesters` 返回的学期 ID。
显式配置的 `USTC_PORTAL_SESSION_FILE`、`USTC_IDENTITY` 或适用的 `USTC_YOUNG_TOKEN`
不会与保存的授权拼接，使用单次身份选项前请清除冲突配置。

### 字段、筛选与脚本

运行 `life-ustc help formatting` 查看输出说明。`--json` 返回完整结果，`--json=id,name` 或
`--fields id,name` 选择顶层字段。数组会逐项选取，分页对象保留选中的外层字段。
不接收位置参数的门户查询也支持 `--json id,name`。输入 `--fields` 或 `--json=` 后按 Tab
补全门户字段，逗号后继续补全。配置方法见[安装命令补全](#安装命令补全)。

`--jq` 使用内置 gojq，在选字段之后执行。字符串逐行输出，其他值输出 JSON。
大多数命令可简写为 `-q`。已用 `-q` 搜索的命令仍使用 `--jq` 筛选结果。

```bash
life-ustc help portal academic scores --jq '.jsonFields[]'
life-ustc portal academic scores --identity graduate --json courseName,score
life-ustc portal activity ended --limit 5 --json items --jq '.items[].name'
life-ustc portal service list --jq '.[].services[] | [.id,.name] | @tsv'
life-ustc portal schema teaching.lessons --jq '.input.required'
printf '%s\n' '{"page":1,"pageSize":5}' | life-ustc portal api young.ended -
```

旧的 `ustc-portal call` 可迁到 `life-ustc portal api` 或 `life-ustc portal call`。
两者按原操作名工作，默认返回 JSON，输入上限为 64 KiB。`portal schema` 省略操作名时导出全部契约。
顶层的 `life-ustc api` 仍然调用 Life@USTC 服务器。

### 采集管道

```bash
printf '%s\n' '{"operation":"catalog.semesters"}' | life-ustc data collector
```

`data collector` 实现 `ustc-passport collector` 的单次 JSON 管道协议。默认生成请求描述，
设置 `decision: true` 后校验调用方提供的响应。业务错误通过 `error` 和 `error_kind` 返回，
调用方须检查输出。该入口只收发固定结构的 JSON，HTTP 会话、增量缓存、覆盖检查和快照发布仍由采集程序管理。

## 从公开目录打开教学班

课程和教学班详情使用教务编号（`JW ID`，JSON 中的 `jwId`）。在 CLI 或 MCP 的公开查询结果中找到班号和学期，再复制对应的教学班 `jwId`。同一班号在不同学期可能对应不同的教学班。

```bash
life-ustc catalog section list --search 计算机视觉 --limit 3
life-ustc catalog section list --search 计算机视觉 --limit 3 --jq '.data[] | {code, jwId, semester: .semester.nameCn}'
```

例如，课程 `143129` 的教学班 `ATMS4003.01` 在两个学期的教务编号分别为 `173702` 和 `160888`。

```bash
life-ustc catalog course get 143129
life-ustc catalog section list --course-jw-id 143129
life-ustc catalog section list --jw-ids 173702,160888
life-ustc catalog section get 173702
life-ustc catalog section get 178547 --locale en-us
```

开发版的 `catalog semester list` 和 `current` 会同时显示学期教务编号（`JW ID`）和内部编号（`Internal ID`）。假设同一学期的 `jwId` 为 `461`、`id` 为 `17`，下面两种筛选方式等效。请替换为查询结果中的实际编号。查整学期的教学班索引时，路径里填学期教务编号。

```bash
life-ustc catalog semester current --jq '.jwId'
life-ustc catalog section list --semester-jw-id 461 --limit 3
life-ustc catalog section list --semester-id 17 --limit 3
life-ustc api catalog/semesters/461/section-index --jq '.sections[:3][] | {jwId, code}'
```

开发版的学期列表省略 `--page` 或 `--limit` 时沿用服务器默认值，指定时两者均为 1 到 100 的整数。`list` 和 `current` 遇到多余的位置参数会报错。教学班筛选的 `--ids`、`--course-id` 和 `--semester-id` 使用内部编号。`teacher get` 仍使用教师列表的 `ID`。

查课程、教师、教学班或课表时，可用 `--locale zh-cn` 或 `--locale en-us` 指定名称语言。不指定时沿用服务器默认语言。用 `catalog metadata` 查校区、课程类别等筛选条件的内部编号。

```bash
life-ustc catalog metadata --locale en-us --jq '.campuses[] | [.id, .namePrimary]'
life-ustc catalog course get 143129 --locale en-us
life-ustc catalog teacher -s 张 --limit 5 --locale zh-cn
```

课程、教学班或教师详情查不到时，终端会提示对应的 `list --search` 命令。用已知的名称或编号重新查找，再从结果选择正确条目。查教学班时同时核对班号和学期。

### 查上课日期和教室

在公共课表和个人课表里，`Section JW ID` 是教学班的教务编号。用它可以打开教学班详情或查看整学期的课表。`Meeting ID` 只标识其中一次课。只知道班号时，建议加日期范围，以免查到往年同班号的课程。`--section-id` 和 `--room-id` 使用内部编号。

```bash
life-ustc catalog schedule --section-code 210710.01 --date-from 2026-09-01 --date-to 2026-09-30
life-ustc catalog section get 178547
life-ustc catalog schedule --section-jw-id 178547 --limit 5
life-ustc catalog section schedules 178547
```

教学班详情按北京时间列出每次课的日期、时间和地点。临时指定的地点优先于教室名。旧版服务器若只返回 `Room ID`，可用上面的 `section schedules` 命令查教室名。`--json` 和 `--jq` 保留服务器返回的上课顺序。

登录后可用 `workspace schedule` 按开课时间筛选已收藏班级的课程，例如查指定周内所有上午开始的课。这里也支持 `--locale`。

```bash
life-ustc workspace schedule --date-from 2026-12-14 --date-to 2026-12-20 --start-to 11:59
```

### 其他常用命令

第二课堂的 `--active true` 筛选校方报名列表，`false` 筛选历史列表。活动时间和报名窗口按上海时间分开显示。`--time-basis registration` 按报名时间筛选，并把报名窗口排在前面。请在活动详情核对报名要求。按日、周或月查看活动时也可用 `--module` 和 `--activity-level`。

下载教学班日历或已上传的文件时，默认直接输出文件内容。用 `-o 文件名` 保存到本地，下载成功后才会替换已有文件。加 `--json` 查看保存路径和字节数，也可用 `--jq .path` 取路径。

开发版（不含 v0.3.0）上传成功后会同时显示存储键 `key` 和文件 ID `Upload ID`。重命名、下载和删除时请用文件 ID。登录后可用下面的命令上传一个非空文件并只输出 ID。需要完整回执时，将 `--jq '.upload.id'` 换成 `--json`。若无法确认上传结果，请先在同一服务器运行 `life-ustc workspace upload list` 核对，避免重复上传。

```bash
life-ustc workspace upload create notes.txt --jq '.upload.id'
```

登录支持浏览器 OAuth（PKCE）与设备码；默认 server 为生产站点，也可用
`--server` / `LIFE_USTC_SERVER` 指向其它实例。

常用公开与账户命令示例：

```bash
life-ustc catalog bus campuses
life-ustc catalog bus next --from 1 --to 2
life-ustc catalog bus timetable --day-type auto --from 1 --to 2
life-ustc catalog teacher -s 张 --limit 5
life-ustc catalog section calendar <jw-id> -o section.ics --json
life-ustc catalog link -q tushuguan --locale zh-cn
life-ustc catalog link --query library --locale en-us --jq '.links[].url'
life-ustc catalog young-event --active true --limit 20
life-ustc catalog young-event --module 智 --activity-level 校级 --limit 10
life-ustc catalog young-organizer list --search 学生会
life-ustc catalog young-event date week 2026-09-15
life-ustc workspace calendar events --date-from 2026-09-01 --date-to 2026-09-30
life-ustc workspace exam --date-from 2026-09-01 --date-to 2026-09-30
life-ustc workspace young-event-subscription set <young-id> --subscribed true --remind-start true
life-ustc catalog weather --location-key ustc-main
life-ustc catalog room map <room-code>
life-ustc catalog publication --type notice --limit 20
life-ustc workspace subscription kind <section-jw-id> teaching_assistant
life-ustc account client activity --limit 20
life-ustc community user get <username-or-id>
```

### 查找和管理个人收藏

开发版的 `workspace saved-item` 与网页各目录的「已收藏」和全局搜索的「已收藏」共用一份个人列表。也可用 `workspace saved` 或 `workspace favorites`。

- 收藏班级会把课表、考试和作业加入个人日程，按默认设置提醒。原来的班级身份会保留。
- 收藏活动后，有时间的活动会出现在日历中，默认开启报名、截止和开始提醒。再次收藏会保留已调整的提醒。
- 收藏主办方会收到新活动和更新。需要某场活动的日程和定时提醒时，单独收藏该活动。
- 课程、教师、文章和教室可收藏后查阅。网站置顶仍在链接目录中管理。

取消收藏会一并移除该项的日程和提醒。收藏和取消收藏都不会代办校方选课、退课或活动报名。

```bash
life-ustc workspace saved-item add room 3A204
life-ustc workspace saved-item get room 3A204
life-ustc workspace saved-item add section "$section_jw_id"
life-ustc workspace saved-item add event "$young_id"
life-ustc workspace saved-item add organizer "$organizer_id"
life-ustc workspace saved-item list --type organizer
life-ustc workspace saved-item list --type section --search IS3003
life-ustc workspace saved-item list --limit 20 --json
life-ustc workspace saved-item remove room 3A204
```

类型可选 `section`、`course`、`teacher`、`event`、`organizer`、`publication`、`room`。班级和课程使用教务编号（JW ID），其余类型依次使用教师 ID、Young ID、Organizer ID、文章 ID、教室代码。请复制完整的原始编号，保留主办方编号中的 `school:` 前缀和已有转义，命令会处理网址转义。列表的 `path` 可以直接拼接到当前服务器地址。不指定 `--page` 和 `--limit` 时自动翻页。

登录支持收藏的服务器时，CLI 会申请 `workspace.saved-item:write`（含读取）。班级另需 `workspace.subscription` 权限，活动与主办方另需 `workspace.young-subscription` 权限。已有令牌的权限保持不变，混合列表只统计可读的类型。需要新权限时请重新运行 `life-ustc account login`。

### 核对活动提醒

从活动列表复制 Young ID。以下命令先查看收藏状态，再关闭报名截止提醒。若尚未收藏，第二条命令会同时收藏该活动。

```bash
life-ustc workspace young-event-subscription get "$young_id"
life-ustc workspace young-event-subscription set "$young_id" --subscribed true --remind-deadline false
```

`--subscribed true` 和 `saved-item add event` 操作同一份收藏。修改已有收藏时，未指定的提醒保持原设置。

`--subscribed false` 会取消收藏并停用该活动的全部提醒。开发版会显示 `Inactive`。脚本请先判断 `.subscribed`，它为 `false` 时，查询返回的三个提醒值是下次收藏的默认值。保存结果无法确认时，请在同一服务器用 `get` 核对后再决定是否重试。

主办方也沿用原命令。`life-ustc workspace young-organizer-subscription set "$organizer_id" --subscribed true` 等同于收藏主办方，传 `--subscribed false` 即取消收藏。脚本仍可读取 `.subscribed`。

### 按课程号核对教学班

开发版可用 `--code` 保留课程号开头的零。先预览，再按班级选择。下面两个命令只查询，不会更改日程。`17` 是学期的内部编号，省略 `--semester-id` 时按当前学期查找。

```bash
life-ustc workspace subscription preview --code 022063 --semester-id 17
life-ustc workspace subscription preview 001101.02 --semester-id 17
```

`preview`、`add` 和 `remove` 会把纯数字位置参数当作教学班的 `Internal ID`。要按数字课程号操作，请加 `--code`，可重复指定。`import` 把每个参数都当作课程号或班级代码。`kind` 仍使用 `JW ID`。

按代码修改时，开发版先核对整批选择。每个代码都只对应一个有效教学班时，才会按预览中的内部编号提交。若课程开了多个班，请在预览中找到目标班级，再用 `workspace subscription add <内部编号>` 或 `remove <内部编号>`。`--json` 和 `--jq` 返回服务器回执，已匹配的编号在 `matchedSectionIds` 中。

发布版 `v0.3.0` 没有 `--code`，其 `import` 也会把纯数字当作内部编号。请先用包含小数点后班号的完整代码预览，再按预览中的 `ID` 添加或移除。

开发版的 `life-ustc workspace subscription list` 只显示已收藏的班级和查看日历链接的命令。用列表中的 `JW ID` 修改身份，编号必须是 `1` 到 `2147483647` 之间的十进制数字。如果无法确认保存结果，请先在同一服务器上重新查看列表，核对身份后再决定是否重试。

发布版 `v0.3.0` 的普通列表和两个版本的完整 JSON 都可能含私人 iCal 链接。只想分享班号和身份时，可用 `life-ustc workspace subscription list --jq '.subscription.sections[] | {code, kind}'`。

### 查找和置顶校园网站

开发版的 `catalog link` 显示完整网址和 `Slug`。公开搜索无需登录。登录后，复制对应的 `Slug` 即可置顶或取消置顶，例如图书馆的 `library`。

```bash
life-ustc catalog link -q tushuguan --locale zh-cn
life-ustc workspace link-pin list
life-ustc workspace link-pin pin library
life-ustc workspace link-pin unpin library
```

置顶列表按时间从早到晚排列。名额用完后，置顶新网站会替换最早的一项，重复置顶已有网站不会改变顺序。若无法确认保存结果，请在同一服务器上用 `workspace link-pin list` 核对后再决定是否重试。用 `--json` 查看完整结果，或用 `--jq '.pinnedSlugs[]'` 逐行提取置顶网站的标识。

### 搜索新闻与活动

用引号把多个关键词放在一起，最多可同时匹配六个不同的词。单独输入常用简称「计院」也能匹配「计算机学院」。新闻公告可按标题、摘要或来源网址搜索。第二课堂可按活动名称、地点或组织方搜索。

```bash
life-ustc catalog publication --query "计院 讲座" --limit 5
life-ustc catalog young-event --search "摄影 图书馆" --limit 5
```

在新闻公告列表中复制 `ID`，用 `catalog publication get <publication-id>` 打开详情。若只看指定来源，可重复使用 `--source` 或用逗号分隔多个来源编号。

开发版的公告详情会按原顺序列出文件名和完整的公开链接。可直接复制链接，命令不会自动下载附件。`--json` 和 `--jq` 保留服务器返回的原始路径。

### 从 Young 活动列表查看详情

活动详情使用列表中的 `Young ID`。以下命令在 `v0.3.0` 和开发版均可使用。它读取第一条活动的地点，列表为空时跳过详情查询。

```bash
id=$(life-ustc catalog young-event --limit 1 --jq '.data[0].youngId // empty')
if [ -n "$id" ]; then
  life-ustc catalog young-event get "$id" --jq '.location // "TBD"'
fi
```

开发版的终端详情优先读取结构化数据。`--json`、`--format json` 和 `--jq` 默认保留上游原始数据 `rawJson`，已有脚本可以继续使用。若只需要结构化字段，可在上一步取得编号后加上 `--structured`。旧服务器的结构化接口返回 404 时，开发版会改用原接口并从结果中移除 `rawJson`。

```bash
if [ -n "$id" ]; then
  life-ustc catalog young-event get "$id" --structured --json
fi
```

`v0.3.0` 不支持 `--structured`。可用 `life-ustc catalog young-event get --help` 检查当前版本支持的选项。

### Young 通知

登录后先查看未读通知，将要处理的那条通知的 `Notification ID` 保存到变量 `notification_id`。同一条通知中的 `Young ID` 是活动编号，`Organizer ID` 是主办方编号。

```bash
life-ustc workspace young-notification list --unread --limit 10
life-ustc workspace young-notification read "$notification_id" --json
```

若未收到对应编号的成功确认，先用 `life-ustc workspace young-notification list` 查看全部通知的已读状态。列表时间按北京时间显示，`--json` 和 `--jq` 保留原始时间戳。

### 待办、作业与脚本

先用 `life-ustc account login` 登录。日期可写为 `YYYY-MM-DD`，无时区的日期时间按上海时间解释。脚本中可直接使用带时区的时刻。

待办和作业的截止时间按上海时间显示。用日期筛选时，`--after` 和 `--before` 包含指定的整天。用带时区的时刻筛选时，包含起点，不含终点。`--json` 与 `--jq` 保留接口返回的时间戳。

```bash
life-ustc workspace todo list --pending --sort due --limit 10
life-ustc workspace homework list --after 2027-01-08 --before 2027-01-08
id=$(life-ustc workspace todo create --title "归还图书" --due 2027-01-08T18:00:00+08:00 --jq '.id') &&
  life-ustc workspace todo update "$id" --priority high --json
```

`workspace todo list` 默认列出全部符合筛选条件的待办。只看第二页可用 `life-ustc workspace todo list --pending --limit 20 --page 2`。指定 `--sort` 后，先对所有匹配的待办排序，再取指定页。脚本可从 `.todos` 读取当前结果，`.counts` 是全部待办的统计。

开发版支持 `life-ustc workspace todo get "$id"`。从列表复制待办 ID 或使用创建命令返回的 ID，即可单独查看这条待办的备注和截止时间，无需下载整个列表。`--json` 直接返回单条待办，`--jq '.content'` 提取备注。若无法查看，请确认当前账号，并在列表中核对 ID。发布版 `v0.3.0` 仍需通过列表查看待办。

开发版的 `workspace todo update` 只修改指定的字段。用 `life-ustc workspace todo update "$id" --clear-due` 移除截止时间，或用 `--clear-content` 清空描述。两者可以一起使用。更新时，`--due` 和 `--content` 不能留空，也不能与各自的清空选项一起使用。发布版 `v0.3.0` 不支持这两个清空选项。

开发版用 `--completed` 标记完成，用 `--completed=false` 或 `--not-completed` 恢复为未完成。省略这两个选项会保留原来的状态，`--not-completed=false` 也不会改变状态。如果服务器未确认同一条待办，命令会提示先核对列表再重试。

在终端里执行 `life-ustc workspace todo complete`，可以输入列表左侧的序号或粘贴 ID。直接按回车取消。作业和上传文件也使用相同的选择方式。若 ID 全是数字，请在命令里直接传入，例如 `life-ustc workspace todo complete <id>`。

执行 `life-ustc community section-homework create` 时，输入序号或列表中的教学班 ID。若两者指向不同的班级，命令会停止。可用 `life-ustc community section-homework create <section-id>` 明确指定教学班。创建待办或作业时，按回车可跳过选填项。在空白输入行按 Ctrl-D 取消整次创建。

待办和作业的创建、更新、完成、恢复和删除都支持 `--json` 与 `--jq`。作业可用 `life-ustc community section-homework update <homework-id> --description "补充要求"` 更新说明。脚本删除待办、作业、评论或上传文件时必须提供目标 ID 与 `--yes`。管道输入的 `y` 不会确认删除。

开发版的 `community section-homework update` 只修改指定的字段。例如，`life-ustc community section-homework update "$id" --clear-submission-due --requires-team=false` 移除截止时间并取消组队要求。用 `--clear-published-at` 移除发布日期，`--clear-submission-start` 移除提交开始时间，`--description ""` 清空说明。日期和对应的清空选项不能同时使用。只写日期表示当天 UTC 零点（北京时间 08:00），不带时区的日期时间按北京时间解析。

开发版支持用 `--major=false` 或 `--not-major` 取消大作业标记，用 `--requires-team=false` 或 `--no-team` 取消组队要求。给反向选项或清空选项加上 `=false` 会停用该选项。发布版 `v0.3.0` 请使用 `--not-major` 和 `--no-team`，移除日期请使用网页版。

批量操作保留每条结果，部分失败时退出码非零。可以用 `life-ustc workspace homework complete <homework-id> --jq '.results[] | select(.success == false) | .homeworkId'` 查看失败的作业。若回包缺失或输出筛选失败，请先查看列表确认结果再决定是否重试。

### 班级与课程评论

在 `catalog section get` 的结果中，`JW ID` 对应教学班，`Course JW ID` 对应整门课。下面两条命令分别查看「计算机视觉」某个班和这门课的讨论。

```bash
life-ustc community comment list --target-type section --section-jw-id 178547 --limit 10
life-ustc community comment list --target-type course --course-jw-id 139530 --limit 10
```

登录后可以在同一目标下回复。先从列表复制评论 ID，核对班级和可见范围，再运行命令。下面的回复仅登录用户可见。省略 `--parent-id` 会发布新评论，传入空值则停止操作。

```bash
life-ustc community comment create --target-type section --section-jw-id 178547 \
  --parent-id "$comment_id" --body "请问阅读材料在哪里？" --visibility logged_in_only
```

使用内部编号时，改用 `--target-id`。评价某位教师在特定班级的授课时，选择 `--target-type section-teacher`，配合 `--section-jw-id` 与 `--teacher-id`。若提交后未收到确认，先查看原讨论再决定是否重试。

### 共建简介

按教学班或课程的教务编号查看简介和修订记录。编辑前先核对目标，发布的简介和修订记录对其他人可见。

```bash
life-ustc community description get --target-type section --section-jw-id 178547
life-ustc community description get --target-type course --course-jw-id 139530 --jq '.description.content'
```

登录后可用 `community description set`，沿用相同的目标参数并加上 `--content`。每次只指定一个编号。已有内部编号时使用 `--target-id`。服务端先按 4,000 个 UTF-16 代码单元校验 Markdown，再去除首尾空白。传入空字符串或全空白内容会清空正文。

使用 `--json` 查看保存结果，`id` 是简介编号，`updated` 为 `true` 表示更新已有简介，为 `false` 表示首次创建。也可以用 `--jq '.id'` 获取编号。若结果无法确认，先重新查看简介和修订记录，再决定是否重试。

### 校车

校车站点编号与教务校区编号不同，请先用 `catalog bus campuses` 查看。
`catalog bus next` 按上车站和下车站查询，末班车后会显示下次发车的上海日期。
脚本可用 `--jq '.nextDeparture'`，没有班次时结果为 `null`。
`catalog bus timetable` 默认展示完整线路和所有运行日。指定 `--from` 或 `--to` 后，终端按所选站点显示上下车时刻，并按上车时间筛选班次。若同一班车在中途站前后有已知时刻，客户端用两者的中间时间估算，标注 `(estimated)`。无法估算的时刻显示为 `—`。JSON 保留原始线路和站点时刻。

用 `catalog bus timetable --date 2026-12-21 --from 7 --to 1` 查询指定上海日期的全天班次。
用 `--day-type auto` 查看参考时刻之后的实际班次。两种查询都会应用学校已发布的假期、调休和临时安排，显示新增班次、途经站和乘车说明。
`--date` 不能与 `--now` 或指定星期类型同时使用。`weekday`、`saturday`、`sunday`、`weekend` 用于预览常规时刻。
日期查询的 JSON 中，`service.status` 区分已排班、全部停运、尚未公布。个别线路停运时，可通过 `service.tables[].pattern` 的 `off` 和 `routeIds` 判断。跨日查询的 `nextService` 表示实际发车日。
`--now` 接受带时区的时间或上海日期，例如 `2026-12-12T23:50:00+08:00`。
默认只对参考日期对应的运行日类型过滤已发车班次，其他运行日保留完整时刻表。用 `--show-departed` 查看参考日已发车的班次。

`workspace bus-preferences set` 只修改提供的字段。未提供完整设置时，客户端先读取当前设置。读取失败就停止，不会覆盖已有偏好。用 `--raw-json` 时不要混用其他设置选项，显式传入 `null` 可清除一个站点。

```bash
life-ustc workspace bus-preferences set --show-departed --jq '.showDepartedTrips'
life-ustc workspace bus-preferences set --raw-json '{"preferredDestinationCampusId":null}' --json
life-ustc workspace bus-preferences get
```

客户端活动需要 `account.client-activity:read`，考试列表需要 `workspace.exam:read`。旧版本登录的用户需运行
`life-ustc account login` 重新授权，刷新旧 token 不会增加权限。

`workspace calendar events` 默认列出从上海今天起七天内的安排，包括从前一天延续到查询时段的考试和活动。
用 `--date-from` 和 `--date-to` 查询最多 366 天。只给日期时包含首尾两天，未指定时区的时间按上海时间解释。
考试显示 `TBD` 表示尚未公布时刻，`…–14:30` 表示只公布了结束时间。
脚本读取 `--json` 时，若 `hasTime` 为 `false`，`at` 只标识日期，不能当作零点开考。

日历里的待办有完整链接时，用同一账号在浏览器打开，即可查看对应条目，即使存在同名待办。
旧版服务未提供目标 ID 时，仍显示列表路径。`--json` 和 `--jq` 保留服务端返回的 `url` 与 `target`。

`workspace exam` 默认遍历所有分页，包含已收藏教学班的历史、跨学期及日期未知考试；
可用 `--semester-id`、`--date-from`、`--date-to` 筛选，或用
`--include-date-unknown=false` 排除日期未知考试。显式传入 `--page` 或 `--limit` 只取一页。
用 `--locale en-us` 或 `--locale zh-cn` 选择课程名称的语言。不指定时沿用服务器默认语言。
Young 活动的 `catalog young-event date day|week|month` 会遍历该范围的所有分页。
要订阅 iCal 日历，请使用 `life-ustc workspace calendar feed` 或 `life-ustc workspace calendar export`，将返回的私人链接导入日历应用。请勿公开该链接。

## 直连学校

先登录 Life@USTC，再选择校方授权。顶层 `sync` 默认只预览，确认后给相同命令加 `--apply` 才会写入。作业同步可能创建教学班内其他成员可见的作业。

```sh
life-ustc sync curriculum --auth portal
life-ustc sync homework --auth portal
```

`--auth portal` 使用已有的门户授权，可用 `--graduate` 或 `--undergraduate` 选择教学身份。`--auth passport` 使用学校 CAS 的密码登录。默认 `--auth auto` 按参数、环境和本地配置选择来源。若提示多个来源，请显式选择。旧的 `workspace school` 入口保留已有 Passport 配置的优先级。

使用 Passport 且校方要求动态口令时，Client Core
使用独立的 Chrome 或 Chromium 会话完成挑战。可以在本机环境配置 TOTP，并用
`LIFE_USTC_CHROME` 指定浏览器可执行文件。无需二次验证的请求仍使用 HTTP 会话。

先预览校方数据会同步到哪些 Life@USTC 学期和教学班。课表预览列出未匹配的班号和跳过的学期。作业预览分别列出拟创建的教学班作业和个人完成状态变更。教学班内其他成员可能看到新建的作业。

```sh
life-ustc workspace school sync --dry-run
life-ustc workspace school sync --apply
life-ustc workspace school homework sync --dry-run
life-ustc workspace school homework sync --apply
```

旧入口 `workspace school sync` 和 `workspace school homework sync` 默认应用变更。预览使用 `--dry-run` 或 `--apply=false`。应用时会重新匹配。作业同步的 `--semester-id` 使用 `workspace school semesters` 返回的校方编号，只用于按课程名称匹配时选择课表学期。具有明确教学班和学期的 Blackboard 作业按其记录匹配。

## OpenAPI 契约

CLI 使用 Client Core 的 Server OpenAPI 客户端。Client Core 固定 Server 提交和
OpenAPI SHA-256。CLI 的命令补全和可执行验收从同一版本的契约读取路径和模型。

## 可执行需求与测试证据

`docs/specifications/contracts.json` 是 CLI 需求的结构化入口；
`contracts.schema.json` 使用 JSON Schema 2020-12 校验封闭的场景与期望结构。
每条需求绑定一个唯一的原生 Go canonical 测试，测试下的场景由需求文档驱动。
新增或删除需求、场景时，需要同时更新 schema 的完整清单和对应执行适配器。
`rationale` 解释需求原因；可执行约束放在带类型的 `expectations` 中。

场景引用固定 OpenAPI 的 `operationId`；真实请求、成功及失败响应的 fixture
均对该来源校验。字段保留使用标准 JSON Pointer。适配器只执行生产代码并返回
观察结果，公共检查器逐项消费输入和期望，未消费字段直接失败。
`outputEmpty` 表示既没有标准输出，也没有适配器返回的数据。

运行完整验收：

```sh
make test
# 提交后，使用 CI 相同的干净工作区要求：
make test SPEC_EVIDENCE_ARGS=--require-clean
```

该命令运行未缓存的 `go test -race -count=1 -json ./...`，将原生通过事件与
每个场景的消费回执交叉核对。缺失、跳过、重复、未知场景、遗漏字段或过期来源
均无法通过。`artifacts/specifications/native-go.jsonl` 保存原始事件，
`coverage.json` 保存逐场景回执及本次运行 ID、代码提交、需求/schema/OpenAPI
哈希和上游提交。CI 上传这两个文件，并要求工作区干净；本地未提交验证会明确
记录 `workingTreeClean: false`，不能替代提交后的 CI 证据。

JSON Schema 校验使用 `santhosh-tekuri/jsonschema/v6`；OpenAPI 校验复用
`kin-openapi`，JSON Pointer 复用 `go-openapi/jsonpointer`。

## 权限与数据

管理功能仅支持站点管理员浏览器会话，请在 Web 管理页面操作。CLI 的 OAuth 授权不授予管理接口访问权。

公开考试数据中的 `monitors.jwId` 是监考人员的校方标识，用于关联和区分同名人员。CLI JSON 输出保留该标识。Young 活动详情包含报名范围、附件要求、联系人、线上会议信息和上游标识。脚本可按需选择[活动详情的输出字段](#从-young-活动列表查看详情)。

## 许可证

MIT
