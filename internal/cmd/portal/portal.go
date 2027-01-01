// Package portal presents direct university queries without using a Life server account.
package portal

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	api "github.com/Life-USTC/client-core/school/portal"
	"github.com/spf13/cobra"
)

// Keep the terminal vocabulary separate from Core's stable operation names.
// An action can rename an operation without changing the JSON protocol.
type topic struct {
	name, summary, group string
	actions              []action
}
type action struct{ verb, operation string }

var topics = []topic{
	{"service", "办事大厅、收藏和办事指南", "life", []action{
		{"list", "home.services"}, {"search", "home.search"}, {"favorites", "home.favorites"},
		{"recommended", "home.recommendations"}, {"guides", "home.recommended-guides"}, {"processes", "home.processes"},
	}},
	{"me", "我的消息、待办、申请与一卡通摘要", "life", []action{
		{"messages", "my.messages"}, {"todos", "my.todos"}, {"applications", "my.applications"},
		{"calendar", "my.calendar"}, {"card", "my.card"}, {"library", "my.library"}, {"reservations", "my.reservations"},
	}},
	{"bus", "校园与各园区班车时刻", "life", []action{
		{"schedule", "bus.schedule"}, {"gaoxin", "bus.gaoxin"}, {"taihu", "bus.taihu"}, {"gjy", "bus.gjy"},
	}},
	{"library", "图书馆服务、开放时间与馆藏分布", "life", []action{
		{"hours", "library.hours"}, {"collections", "library.collections"}, {"services", "library.services"},
	}},
	{"activity", "第二课堂报名中和已截止的活动", "life", []action{
		{"list", "young.active"}, {"ended", "young.ended"},
	}},
	{"faq", "办事常见问题", "life", []action{{"categories", "help.categories"}, {"search", "help.search"}}},
	{"academic", "我的学期、课表、考试、成绩和作业", "study", []action{
		{"semesters", "academic.semesters"}, {"schedule", "academic.curriculum"}, {"exams", "academic.exams"},
		{"scores", "academic.scores"}, {"homework", "academic.homework"},
	}},
	{"teaching", "全校开课、教室、院系、校历与教务目录", "study", []action{
		{"semesters", "teaching.semesters"}, {"lessons", "teaching.lessons"}, {"rooms", "teaching.rooms"},
		{"departments", "teaching.departments"}, {"calendar", "teaching.calendar"}, {"directory", "teaching.directory"},
	}},
	{"graduate", "研究生事务指南和离校手续", "study", []action{{"guide", "graduate.guide"}, {"departure", "graduate.departure"}}},
	{"faculty", "教师主页", "study", []action{{"search", "faculty.search"}}},
	{"learn", "课程与学习资源", "study", []action{
		{"courses", "learn.courses"}, {"popular", "learn.popular"}, {"recommended", "learn.recommended"},
		{"categories", "learn.categories"}, {"zones", "learn.zones"}, {"zone-courses", "learn.zone-courses"}, {"banners", "learn.banners"},
	}},
	{"journal", "科大学报文章与专题", "study", []action{
		{"recommended", "journal.recommended"}, {"cited", "journal.cited"}, {"topics", "journal.topics"},
	}},
	{"news", "热点、公告与新闻详情", "info", []action{
		{"hot", "news.hot"}, {"notices", "news.notices"}, {"reports", "news.reports"},
		{"view", "news.detail"}, {"congress-types", "news.congress-types"},
	}},
	{"topic", "门户专题与关联服务", "info", []action{
		{"list", "home.topics"}, {"view", "home.topic-detail"}, {"services", "home.topic-services"},
	}},
	{"home", "门户首页、校园天气和快捷入口", "info", []action{
		{"weather", "home.weather"}, {"sections", "home.sections"}, {"navigation", "home.navigation"},
		{"shortcuts", "home.shortcuts"}, {"banners", "home.banners"},
	}},
	{"office", "学校会议安排", "info", []action{{"meetings", "office.meetings"}}},
	{"ai", "AI 中心的助手和分类", "info", []action{{"list", "ai.directory"}, {"tags", "ai.tags"}}},
	{"app", "移动门户版本与更新记录", "info", []action{{"versions", "portal.versions"}, {"releases", "portal.releases"}}},
}

// Schema generation is relatively expensive. Reuse read-only declarations
// across root construction, help, and shell completion within a process.
var contracts = sync.OnceValue(func() map[string]api.Contract {
	result := make(map[string]api.Contract)
	for _, op := range api.Operations() {
		c, err := op.Schema()
		if err != nil {
			panic(fmt.Sprintf("invalid portal contract %s: %v", op.Name, err))
		}
		result[op.Name] = c
	}
	return result
})

func fields(c api.Contract) []string {
	s := c.Output
	if s.Items != nil {
		s = s.Items
	}
	return slices.Sorted(maps.Keys(s.Properties))
}

func NewCmdPortal() *cobra.Command {
	cmd := &cobra.Command{
		Use: "portal <topic> <command>", Short: "Direct USTC services, teaching and personal records",
		Long: "直接查询中国科大门户与校方系统。先用 auth status 查看本地授权，用 list 查找命令。\n门户授权和 Life@USTC 服务器账号独立。",
		Example: `  life-ustc portal list 班车
  life-ustc portal service list --keyword 图书馆
  life-ustc portal academic scores --identity graduate
  life-ustc portal activity list --limit 5 --jq '.items[].name'`,
	}
	cmd.AddGroup(
		&cobra.Group{ID: "life", Title: "校园生活与办事"},
		&cobra.Group{ID: "study", Title: "教务与学习"},
		&cobra.Group{ID: "info", Title: "资讯与门户"},
		&cobra.Group{ID: "tools", Title: "授权、帮助与脚本"},
	)
	for _, t := range topics {
		sub := &cobra.Command{Use: t.name + " <command>", Short: t.summary, GroupID: t.group}
		for _, a := range t.actions {
			c, ok := contracts()[a.operation]
			if !ok {
				panic("missing portal operation " + a.operation)
			}
			leaf := newQuery(t.name, a, c)
			sub.AddCommand(leaf)
		}
		cmd.AddCommand(sub)
	}
	for _, tool := range []*cobra.Command{newAuthCmd(), newListCmd(), newFeaturesCmd(), newSchemaCmd(), newAPICmd()} {
		tool.GroupID = "tools"
		cmd.AddCommand(tool)
	}
	return cmd
}

func annotations(fields []string) map[string]string {
	a := map[string]string{"json-fields-argument": "true"}
	if len(fields) > 0 {
		a["jsonFields"] = strings.Join(fields, ",")
	}
	return a
}
