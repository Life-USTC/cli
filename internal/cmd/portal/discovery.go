package portal

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"

	"github.com/Life-USTC/CLI/internal/output"
	api "github.com/Life-USTC/client-core/school/portal"
	"github.com/spf13/cobra"
)

type listing struct {
	Name          string `json:"name"`
	Command       string `json:"command"`
	Description   string `json:"description"`
	RequiresLogin bool   `json:"requiresLogin"`
}

func matches(args []string, text string) bool {
	return len(args) == 0 || strings.Contains(strings.ToLower(text), strings.ToLower(args[0]))
}

func newListCmd() *cobra.Command {
	return &cobra.Command{
		Use: "list [keyword]", Aliases: []string{"ls"}, Short: "按命令名、操作名或关键词查找可执行的查询（离线）",
		Args: cobra.MaximumNArgs(1), ValidArgsFunction: cobra.NoFileCompletions,
		Annotations: map[string]string{"jsonFields": "name,command,description,requiresLogin", "jsonArray": "true"},
		Example: `  life-ustc portal list 教室
  life-ustc portal list --jq '.[] | select(.requiresLogin == false) | .command'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			all := make([]listing, 0, len(contracts()))
			var rows []map[string]any
			for _, t := range topics {
				for _, a := range t.actions {
					c := contracts()[a.operation]
					path := "portal " + t.name + " " + a.verb
					if !matches(args, path+" "+c.Name+" "+c.Description) {
						continue
					}
					all = append(all, listing{c.Name, "life-ustc " + path, c.Description, !publicQuery(c.Name)})
					access := "登录"
					if publicQuery(c.Name) {
						access = "公开"
					}
					rows = append(rows, map[string]any{"path": path, "description": c.Description, "access": access})
				}
			}
			if output.IsJSON() {
				return output.JSONTo(cmd.OutOrStdout(), all)
			}
			output.TableTo(cmd.OutOrStdout(), rows, []output.Column{{Header: "COMMAND", Key: "path"}, {Header: "ACCESS", Key: "access"}, {Header: "DESCRIPTION", Key: "description"}}, "No matching queries.")
			return nil
		},
	}
}

func newFeaturesCmd() *cobra.Command {
	return &cobra.Command{
		Use: "features [keyword]", Short: "查看学校服务入口和已支持的查询范围（离线）",
		Args: cobra.MaximumNArgs(1), ValidArgsFunction: cobra.NoFileCompletions,
		Annotations: map[string]string{"jsonFields": "section,name,coverage,operations", "jsonArray": "true"},
		Example:     "  life-ustc portal features 班车",
		RunE: func(cmd *cobra.Command, args []string) error {
			selected := []api.Feature{}
			var rows []map[string]any
			for _, f := range api.Features() {
				ops := strings.Join(f.Operations, ", ")
				if !matches(args, f.Section+" "+f.Name+" "+ops) {
					continue
				}
				selected = append(selected, f)
				rows = append(rows, map[string]any{"section": f.Section, "name": f.Name, "coverage": f.Coverage, "operations": ops})
			}
			if output.IsJSON() {
				return output.JSONTo(cmd.OutOrStdout(), selected)
			}
			output.TableTo(cmd.OutOrStdout(), rows, []output.Column{{Header: "SECTION", Key: "section"}, {Header: "SERVICE", Key: "name"}, {Header: "COVERAGE", Key: "coverage"}, {Header: "OPERATIONS", Key: "operations"}}, "No matching features.")
			return nil
		},
	}
}

func completeOperations(_ *cobra.Command, args []string, prefix string) ([]string, cobra.ShellCompDirective) {
	var candidates []string
	if len(args) == 0 {
		for _, name := range slices.Sorted(maps.Keys(contracts())) {
			if strings.HasPrefix(name, prefix) {
				candidates = append(candidates, name+"\t"+contracts()[name].Description)
			}
		}
	}
	return candidates, cobra.ShellCompDirectiveNoFileComp
}

func newSchemaCmd() *cobra.Command {
	return &cobra.Command{
		Use: "schema [operation]", Short: "导出输入与输出 JSON Schema（离线）",
		Args: cobra.MaximumNArgs(1), ValidArgsFunction: completeOperations,
		Annotations: map[string]string{"jsonFields": "name,description,input,output"},
		Example: `  life-ustc portal schema teaching.rooms
  life-ustc portal schema young.ended --jq '.output.properties.items.items.properties | keys'`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				c, ok := contracts()[args[0]]
				if !ok {
					return api.ErrOperation
				}
				return output.JSONTo(cmd.OutOrStdout(), c)
			}
			all := make([]api.Contract, 0, len(contracts()))
			for _, name := range slices.Sorted(maps.Keys(contracts())) {
				all = append(all, contracts()[name])
			}
			return output.JSONTo(cmd.OutOrStdout(), all)
		},
	}
}

func newAPICmd() *cobra.Command {
	var role string
	cmd := &cobra.Command{
		Use: "api <operation> [json-object|-]", Aliases: []string{"call"}, Short: "用原始操作名调用并返回 JSON",
		Args: cobra.RangeArgs(1, 2), ValidArgsFunction: completeOperations,
		Example: `  life-ustc portal api home.services
  printf '%s\n' '{"page":1,"pageSize":5}' | life-ustc portal api young.ended -`,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, ok := contracts()[args[0]]
			if !ok {
				return api.ErrOperation
			}
			data := []byte("{}")
			if len(args) == 2 {
				const maxInput = 64 << 10
				data = []byte(args[1])
				if args[1] == "-" {
					var err error
					data, err = io.ReadAll(io.LimitReader(cmd.InOrStdin(), maxInput+1))
					if err != nil {
						return errors.New("cannot read query input")
					}
				}
				if len(data) > maxInput {
					return fmt.Errorf("%w: maximum input is 64 KiB", api.ErrInput)
				}
			}
			var input map[string]any
			schema, err := c.Input.Resolve(nil)
			if err != nil {
				return err
			}
			if json.Unmarshal(data, &input) != nil || input == nil || schema.Validate(input) != nil {
				return fmt.Errorf("%w. See life-ustc portal schema %s", api.ErrInput, c.Name)
			}
			return runQuery(cmd, c, role, data, true)
		},
	}
	identityFlag(cmd, &role)
	return cmd
}
