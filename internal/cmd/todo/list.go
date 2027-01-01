package todo

import (
	"context"
	"errors"
	"math"
	"strings"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/client-core/server/openapi"
)

const (
	todoPageSize = 100
	todoMaxPage  = 100000
)

// Server silently caps legacy Todo lists. Request one page for a bounded
// read, or collect the entire filtered set before sorting and picking.
func fetchTodoList(ctx context.Context, client *api.TypedClient, params openapi.ListTodosParams, opts todoListOpts) (cmdutil.ListResult, error) {
	single := !opts.paginate && opts.sort == "" && opts.limit > 0 && opts.limit <= todoPageSize && opts.page <= todoMaxPage
	page, size := 1, todoPageSize
	if single {
		page, size = max(opts.page, 1), opts.limit
	}
	capped := opts.paginate && opts.sort == "" && opts.limit > 0
	if capped {
		size = min(size, opts.limit)
	}

	seen := make(map[string]bool)
	read := func(n int) (any, error) {
		params.Page = cmdutil.Int64PtrIfPositive(n)
		params.PageSize = cmdutil.Int64PtrIfPositive(size)
		data, err := api.ParseResponse[openapi.TodosListResponseSchema](client.ListTodos(ctx, &params))
		if err != nil {
			return nil, err
		}
		doc := cmdutil.AsMap(data)
		rows, legacy := doc["todos"]
		if !legacy {
			rows = doc["data"]
		}
		items, ok := rows.([]any)
		if !ok || (legacy && n != page) {
			return nil, errors.New("invalid Todo response: expected a list")
		}
		if err := checkTodoRows(items, seen); err != nil {
			return nil, err
		}
		if legacy {
			return doc, nil
		}
		return doc, checkTodoPage(doc, n, size, len(items))
	}
	first, err := read(page)
	if err != nil {
		return cmdutil.ListResult{}, err
	}
	doc := cmdutil.AsMap(first)
	if _, legacy := doc["todos"]; legacy {
		if opts.paginate {
			return cmdutil.ListResult{}, errors.New("this server does not report Todo pagination")
		}
		// Older servers ignore pagination. Keep their original envelope.
		return applyTodoListOptions(cmdutil.NewListResult(doc, "todos"), opts)
	}

	// Preserve the CLI's .todos and .counts keys for JSON and jq scripts.
	list := cmdutil.NewListResult(doc, "data")
	list.Key = "todos"
	list.Raw = map[string]any{"counts": cmdutil.AsMap(doc["meta"])["counts"]}
	if single {
		return list.FinalizeServerSide(size), nil
	}
	if capped {
		list.Rows, err = cmdutil.CollectPagedRows(first, read, cmdutil.PageOptions{
			Path: "/api/workspace/todos", Key: "data", PageSize: size, MaxPage: todoMaxPage, Limit: opts.limit,
		})
	} else {
		list.Rows, err = cmdutil.CollectPages(first, read, "/api/workspace/todos", "data", size, "")
	}
	if err != nil {
		return cmdutil.ListResult{}, err
	}
	if capped {
		return list.FinalizeServerSide(opts.limit), nil
	}
	list.Page = 0
	return applyTodoListOptions(list, opts)
}

// Validate opaque task IDs even on single pages and legacy responses.
func checkTodoRows(rows []any, seen map[string]bool) error {
	for _, item := range rows {
		id, _ := cmdutil.AsMap(item)["id"].(string)
		if strings.TrimSpace(id) == "" {
			return errors.New("invalid Todo response: missing task ID")
		}
		if seen[id] {
			return errors.New("repeated task in Todo list: refresh the list and try again")
		}
		seen[id] = true
	}
	return nil
}

func checkTodoPage(doc map[string]any, page, size, received int) error {
	pg := cmdutil.AsMap(doc["pagination"])
	total, ok := pg["total"].(float64)
	if !ok || total < 0 || total != float64(int(total)) ||
		pg["page"] != float64(page) || pg["pageSize"] != float64(size) ||
		pg["totalPages"] != max(1.0, math.Ceil(total/float64(size))) ||
		received != max(0, min(size, int(total)-(page-1)*size)) {
		return errors.New("inconsistent Todo pagination: refresh the list and try again")
	}
	if cmdutil.AsMap(cmdutil.AsMap(doc["meta"])["counts"]) == nil {
		return errors.New("invalid Todo response: missing summary counts")
	}
	return nil
}
