package root

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Life-USTC/CLI/internal/output"
	"github.com/spf13/cobra"
)

type commandMatch struct {
	Command string   `json:"command"`
	Summary string   `json:"summary"`
	Aliases []string `json:"aliases,omitempty"`
}

// Portal help already provides Chinese names. Add common Chinese search
// terms for features with English help.
var searchKeywords = map[string]string{
	"account":                                "账号 登录 授权 权限",
	"auth":                                   "登录 会话 授权",
	"completion":                             "补全 自动补全",
	"portal auth":                            "门户登录 校方登录 门户授权 身份",
	"catalog bus":                            "班车 校车 时刻表 班车时刻 校车时刻",
	"catalog course":                         "课程 公开课程",
	"catalog section":                        "教学班 开课 班号 教室",
	"catalog semester":                       "学期",
	"catalog teacher":                        "教师 老师",
	"catalog schedule":                       "课表 排课",
	"catalog young-event":                    "第二课堂 活动 报名",
	"catalog young-organizer":                "第二课堂 主办方",
	"catalog publication":                    "新闻 资讯 公告 通知",
	"catalog room":                           "教室 地图",
	"catalog weather":                        "天气 预警",
	"catalog link":                           "校园 网站 链接",
	"workspace overview":                     "工作台 概览",
	"workspace bus-preferences":              "班车 校车 偏好 班车偏好 校车偏好",
	"workspace calendar":                     "日历 日程 订阅",
	"workspace schedule":                     "个人课表 我的课表",
	"workspace exam":                         "考试 考务",
	"workspace todo":                         "待办 任务",
	"workspace homework":                     "作业",
	"workspace saved-item":                   "收藏 书签",
	"workspace subscription":                 "订阅 选课 教学班",
	"workspace young-event-subscription":     "第二课堂 活动 订阅",
	"workspace young-organizer-subscription": "第二课堂 主办方 关注",
	"workspace young-notification":           "第二课堂 通知 提醒",
	"workspace link-pin":                     "网站 链接 置顶",
	"workspace upload":                       "上传 下载 附件 文件",
	"workspace school curriculum":            "学校 本科 研究生 课表 教务",
	"workspace school sync":                  "同步 课表 教务",
	"workspace school homework sync":         "同步 作业 教务",
	"workspace school score":                 "成绩 分数 教务",
	"workspace school exam":                  "考试 教务",
	"workspace school homework":              "作业 教务",
	"community comment":                      "社区 评论 回复",
	"community description":                  "社区 描述",
	"community section-homework":             "教学班 作业",
	"portal academic scores":                 "成绩 分数 教务",
	"portal academic schedule":               "课表 教务",
	"portal bus":                             "班车 校车 时刻表 班车时刻 校车时刻",
	"doctor":                                 "诊断 安装 版本 路径 PATH",
	"sync":                                   "同步 导入",
	"sync curriculum":                        "课表 教务",
	"sync homework":                          "作业 教务",
}

func newHelpSearch() *cobra.Command {
	return &cobra.Command{
		Use:               "search <keyword>...",
		Short:             "Find commands by name, topic, or previous command path",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: cobra.NoFileCompletions,
		Annotations:       map[string]string{"jsonFields": "command,summary,aliases", "jsonArray": "true"},
		Example: `  life-ustc help search 班车
  life-ustc help search 'bus preferences' --jq '.[].command'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			terms := strings.Fields(strings.ToLower(strings.Join(args, " ")))
			if len(terms) > 0 && terms[0] == cmd.Root().Name() {
				terms = terms[1:]
			}
			if len(terms) == 0 {
				return errors.New("enter a command name or topic to search")
			}
			matches := searchCommands(cmd.Root(), terms)
			if output.IsJSON() {
				return output.JSONTo(cmd.OutOrStdout(), matches)
			}
			rows := make([]map[string]any, 0, len(matches))
			for _, match := range matches {
				rows = append(rows, map[string]any{"command": match.Command, "summary": match.Summary})
			}
			output.TableTo(cmd.OutOrStdout(), rows, []output.Column{
				{Header: "COMMAND", Key: "command"}, {Header: "SUMMARY", Key: "summary"},
			}, "No matching commands.")
			return nil
		},
	}
}

func searchCommands(root *cobra.Command, terms []string) []commandMatch {
	matches := []commandMatch{}
	var visit func(*cobra.Command, string, string)
	visit = func(cmd *cobra.Command, path, inheritedKeywords string) {
		keywords := inheritedKeywords + " " + searchKeywords[path]
		for _, migration := range commandMigrations {
			if migration.targets[0] == path {
				keywords += " " + migration.from
			}
		}
		text := strings.ToLower(path + " " + strings.Join(cmd.Aliases, " ") +
			" " + cmd.Short + " " + cmd.Annotations["portalOperation"] + " " + keywords)
		if containsTerms(text, terms) {
			matches = append(matches, commandMatch{cmd.CommandPath(), cmd.Short, cmd.Aliases})
		}
		for _, child := range visibleChildCommands(cmd) {
			visit(child, path+" "+child.Name(), keywords)
		}
	}
	for _, cmd := range visibleChildCommands(root) {
		visit(cmd, cmd.Name(), "")
	}
	return matches
}

func containsTerms(text string, terms []string) bool {
	for _, term := range terms {
		if !strings.Contains(text, term) {
			return false
		}
	}
	return true
}

type commandTree struct {
	Name     string        `json:"name"`
	Command  string        `json:"command"`
	Summary  string        `json:"summary"`
	Aliases  []string      `json:"aliases,omitempty"`
	Commands []commandTree `json:"commands"`
}

func newHelpTree() *cobra.Command {
	return &cobra.Command{
		Use:               "tree [command]...",
		Short:             "Show the command tree or a selected branch",
		ValidArgsFunction: completeHelpPath,
		Annotations:       map[string]string{"jsonFields": "name,command,summary,aliases,commands"},
		Example: `  life-ustc help tree
  life-ustc help tree catalog bus
  life-ustc help tree portal --jq '.commands[].name'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			target, err := resolveHelpPath(cmd.Root(), args)
			if err != nil {
				return err
			}
			tree := buildCommandTree(target)
			if output.IsJSON() {
				return output.JSONTo(cmd.OutOrStdout(), tree)
			}
			if _, err := fmt.Fprintln(cmd.OutOrStdout(), tree.Command); err != nil {
				return err
			}
			return tree.writeChildren(cmd.OutOrStdout(), "")
		},
	}
}

func buildCommandTree(cmd *cobra.Command) commandTree {
	tree := commandTree{
		Name: cmd.Name(), Command: cmd.CommandPath(), Summary: cmd.Short,
		Aliases: cmd.Aliases, Commands: []commandTree{},
	}
	for _, child := range visibleChildCommands(cmd) {
		tree.Commands = append(tree.Commands, buildCommandTree(child))
	}
	return tree
}

func (tree commandTree) writeChildren(w io.Writer, prefix string) error {
	for i, child := range tree.Commands {
		branch, next := "├── ", "│   "
		if i == len(tree.Commands)-1 {
			branch, next = "└── ", "    "
		}
		if _, err := fmt.Fprintf(w, "%s%s%s\n", prefix, branch, child.Name); err != nil {
			return err
		}
		if err := child.writeChildren(w, prefix+next); err != nil {
			return err
		}
	}
	return nil
}

func completeHelpPath(cmd *cobra.Command, args []string, word string) ([]string, cobra.ShellCompDirective) {
	target, err := resolveHelpPath(cmd.Root(), args)
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var choices []string
	children := visibleChildCommands(target)
	if cmd.Name() == "help" && len(args) == 0 {
		children = append(visibleChildCommands(cmd), children...)
	}
	for _, child := range children {
		if strings.HasPrefix(child.Name(), word) {
			choices = append(choices, cobra.CompletionWithDesc(child.Name(), child.Short))
		}
	}
	return choices, cobra.ShellCompDirectiveNoFileComp
}
