# Life@USTC CLI

在终端查中国科大下一班校车、看课表、管理待办。`life-ustc` 既能访问
[Life@USTC](https://life-ustc.tiankaima.dev)，也能直连校方系统。
脚本可以用 JSON 和内置 jq 处理查询结果。要在 Go 程序里调用这些接口，见 [Client Core](https://github.com/Life-USTC/client-core)。

## 第一次使用

从 [Releases](https://github.com/Life-USTC/CLI/releases) 下载稳定版，或用 Go 1.26+ 安装主分支。
下面的示例对应主分支，已发布版本可能还没有部分命令。

```sh
go install github.com/Life-USTC/CLI/cmd/life-ustc@main
life-ustc --version
```

**查下一班校车，无需登录。** 先查站点编号，再用起点和终点编号查询。这里以东区到高新为例。

```sh
life-ustc catalog bus campuses
life-ustc catalog bus next --from 1 --to 6
```

直接运行 `life-ustc catalog bus` 可以看各线路的时刻表。

## 查个人数据

**Life@USTC 账号**用于个人课表、待办和收藏。按提示在浏览器授权。终端无法打开浏览器时，给登录命令加 `--device`。

```sh
life-ustc account login
life-ustc workspace todo list --pending --sort due
```

**校方门户**使用独立授权。已有门户令牌时，`portal auth login` 从环境变量 `USTC_PORTAL_TOKEN` 读取并保存授权。
本地授权工具也可以通过私有管道传入，详见 `life-ustc help portal auth login`。请勿将令牌写进命令参数或日志。

```sh
life-ustc portal auth login
life-ustc portal bus schedule
```

同时拥有两种授权后，可以预览将要同步到 Life@USTC 的课表或作业。

```sh
life-ustc sync curriculum --auth portal
life-ustc sync homework --auth portal
```

> 顶层 `sync` 加 `--apply` 才会写入。新建的教学班作业可能对其他成员可见。
> 旧入口 `workspace school sync` 和 `workspace school homework sync` 默认写入，预览时务必加 `--dry-run`。

## 找命令，写脚本

用中文关键词查命令，或按主题展开命令树。帮助和 Schema 均可离线查看。

```sh
life-ustc help search 班车
life-ustc help tree workspace
life-ustc help formatting
life-ustc schema workspace todo list
```

`--json` 可选取字段，`--jq` 可直接提取值。第一条打印当前学期名称，第二条返回个人待办数组。

```sh
life-ustc catalog semester current --jq .nameCn
life-ustc workspace todo list --pending --json id,title,completed
```

- **找不到命令**时运行 `life-ustc doctor` 检查版本和补全。如果连 `doctor` 也找不到，在 Bash 或 Zsh 里用 `type -a life-ustc` 检查 PATH 是否优先命中了旧版。
- **安装补全**前，用 `life-ustc help completion install` 查看当前 shell 的安装方法。
- **登录后仍无权限**时运行 `life-ustc auth status --check` 联网核验两种授权。若平台缺少权限，重新运行 `life-ustc account login` 授权。

## 参与开发

`make build` 构建客户端，`make lint` 检查代码，`make test` 运行竞态测试并验证[可执行需求](docs/specifications/contracts.json)。
修改场景时同步更新 [Schema](docs/specifications/contracts.schema.json) 和[测试适配器](internal/specification)。
提交后用 `make test SPEC_EVIDENCE_ARGS=--require-clean` 复现 CI 验收。

[MIT 许可证](LICENSE)
