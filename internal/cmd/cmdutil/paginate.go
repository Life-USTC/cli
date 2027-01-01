package cmdutil

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"
)

// AddPaginateFlag exposes the common opt-in for server-paged lists.
func AddPaginateFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("paginate", false, "Read multiple pages from page 1. With --limit, stop after that many results")
}

func Paginating(cmd *cobra.Command) bool {
	value, _ := cmd.Flags().GetBool("paginate")
	return value
}

// ValidatePaginate checks the flags whose meaning differs on a multi-page read.
func ValidatePaginate(cmd *cobra.Command, limit int) error {
	if !Paginating(cmd) {
		return nil
	}
	if cmd.Flags().Changed("page") {
		return errors.New("--paginate cannot be combined with --page")
	}
	if cmd.Flags().Changed("limit") && limit < 1 {
		return errors.New("--limit must be positive with --paginate")
	}
	return nil
}

// PageReader is a read-only operation on a page. Zero page and size leave the
// server defaults intact on the single-page code path.
type PageReader func(ctx context.Context, page, pageSize int) (any, error)

type PageOptions struct {
	Path, Key, IdentityKey string
	PageSize, MaxPage      int
	Limit                  int
}

// ReadPaginatedList combines pages into one result. It preserves the total
// number of matches in a capped read. A failed read emits no partial results.
func ReadPaginatedList(ctx context.Context, read PageReader, opts PageOptions) (ListResult, error) {
	size := opts.PageSize
	if opts.Limit > 0 {
		size = min(size, opts.Limit)
	}
	if size < 1 || opts.MaxPage < 1 {
		return ListResult{}, errors.New("invalid pagination configuration")
	}
	var actualPageSize int
	readPage := func(page int) (any, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		doc, err := read(ctx, page, size)
		if err != nil {
			return nil, err
		}
		pg := AsMap(AsMap(doc)["pagination"])
		number, hasPage := integer(pg["page"])
		pageSize, hasPageSize := integer(pg["pageSize"])
		if !hasPage || number != page || !hasPageSize || pageSize < 1 || pageSize > size ||
			(actualPageSize != 0 && pageSize != actualPageSize) {
			return nil, fmt.Errorf("%s returned inconsistent page metadata", opts.Path)
		}
		actualPageSize = pageSize
		rows, hasRows := AsMap(doc)[opts.Key].([]any)
		if !hasRows || len(rows) > pageSize || len(toRows(rows)) != len(rows) {
			return nil, fmt.Errorf("%s returned an invalid page of results", opts.Path)
		}
		return doc, nil
	}
	first, err := readPage(1)
	if err != nil {
		return ListResult{}, err
	}
	opts.PageSize = actualPageSize
	rows, err := collectPages(first, readPage, opts, true)
	if err != nil {
		return ListResult{}, err
	}
	total, _, err := pagination(first)
	if err != nil {
		return ListResult{}, err
	}
	raw := WithListRows(first, opts.Key, rows, total, 1)
	pg := AsMap(AsMap(raw)["pagination"])
	combinedSize := len(rows)
	if combinedSize == 0 {
		combinedSize = actualPageSize
	}
	pg["pageSize"] = combinedSize
	pg["totalPages"] = max(1, pageCount(total, combinedSize))
	return ListResult{Raw: raw, Rows: rows, Total: total, Page: 1, Key: opts.Key}, nil
}

func pageCount(total, pageSize int) int {
	if total == 0 {
		return 0
	}
	return 1 + (total-1)/pageSize
}
