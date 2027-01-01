# Life@USTC CLI

在终端查中国科大校车、看课表、管理 [Life@USTC](https://life-ustc.tiankaima.dev) 待办。支持 JSON 输出和内置 jq 筛选。

[下载稳定版](https://github.com/Life-USTC/cli/releases)，或用 Go 1.26 及以上版本安装主分支。查校车无需登录。

```sh
go install github.com/Life-USTC/CLI/cmd/life-ustc@main
life-ustc catalog bus
life-ustc help search 课表
life-ustc --help
```

[Go SDK](https://github.com/Life-USTC/core-sdk) · [构建与测试](Makefile) · [MIT 许可证](LICENSE)
