package homework

import (
	"context"
	"net/url"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/cmd/youngutil"
	"github.com/Life-USTC/client-core/server/openapi"
)

const homeworkPageSize = 50

// Local homework filters and picking operate on the complete server collection.
func fetchAllHomeworks(ctx context.Context, client *api.TypedClient, sectionID *int64, includeDeleted *openapi.CommunitySectionHomeworkListParamsIncludeDeleted) (any, error) {
	path := "/api/workspace/homeworks"
	if sectionID != nil {
		path = "/api/community/section-homeworks"
	}
	return youngutil.FetchAllPages(ctx, func(ctx context.Context, query url.Values) (any, error) {
		page, err := cmdutil.Int64PtrIfSet(query.Get("page"))
		if err != nil {
			return nil, err
		}
		pageSize, err := cmdutil.Int64PtrIfSet(query.Get("pageSize"))
		if err != nil {
			return nil, err
		}
		if sectionID != nil {
			return api.ParseResponse[openapi.HomeworksListResponseSchema](client.CommunitySectionHomeworkList(ctx, &openapi.CommunitySectionHomeworkListParams{SectionId: sectionID, IncludeDeleted: includeDeleted, Page: page, PageSize: pageSize}))
		}
		return api.ParseResponse[openapi.SubscribedHomeworksResponseSchema](client.GetSubscribedHomeworks(ctx, &openapi.GetSubscribedHomeworksParams{Page: page, PageSize: pageSize}))
	}, path, url.Values{}, "data", homeworkPageSize, "id")
}

// After filtering, the combined server response no longer describes the
// requested window. Recompute its metadata, including an empty first page.
func homeworkListPage(data any, opts myHomeworkListOpts) (cmdutil.ListResult, error) {
	list := cmdutil.NewListResult(data, "data")
	rows := filterHomeworkRows(list.Rows, opts)
	list, err := list.WithRows(rows, len(rows), 1).FinalizeClientSide(opts.page, opts.limit)
	if err != nil {
		return cmdutil.ListResult{}, err
	}
	size := opts.limit
	if size == 0 {
		size = list.Total
		if size == 0 {
			size = homeworkPageSize
		}
	}
	if pg := cmdutil.AsMap(cmdutil.AsMap(list.Raw)["pagination"]); pg != nil {
		pg["pageSize"] = size
		// The server reports one page for zero rows. Avoid adding size to
		// total, since local limits can be as large as MaxInt.
		pg["totalPages"] = 1 + max(0, list.Total-1)/size
	}
	return list, nil
}
