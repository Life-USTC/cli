# Life@USTC CLI

在终端查校车、看课表、管理待办。查询结果可以输出为 JSON，也可以用内置的 jq 筛选。

[下载适合你系统的版本](https://github.com/Life-USTC/cli/releases)，或用 Go 1.26 及以上版本安装。

```sh
go install github.com/Life-USTC/CLI/cmd/life-ustc@main
```

安装后，先查一次校车时刻表，无需登录。想查课表时，可以直接用中文搜索命令。

```sh
life-ustc catalog bus
life-ustc help search 课表
```
