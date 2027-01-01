package cmdutil

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/output"
)

// The academic catalog bounds both page numbers and page sizes.
const (
	CatalogMaxPage     = 100
	CatalogMaxPageSize = 100
)

// AddLocaleFlag allows callers to choose localized names without changing the server default.
func AddLocaleFlag(cmd *cobra.Command) {
	cmd.Flags().String("locale", "", "Language for catalog labels (zh-cn or en-us)")
	_ = cmd.RegisterFlagCompletionFunc("locale", func(_ *cobra.Command, _ []string, prefix string) ([]string, cobra.ShellCompDirective) {
		choices := []string{"zh-cn\tSimplified Chinese", "en-us\tEnglish"}
		return FilterCompletions(choices, strings.ToLower(prefix), "Use --locale with zh-cn or en-us."), cobra.ShellCompDirectiveNoFileComp
	})
}

// SelectedLocale validates the distinct locale enum generated for each operation.
// A missing flag leaves the query parameter unset.
func SelectedLocale[T interface {
	~string
	Valid() bool
}](cmd *cobra.Command) (*T, error) {
	if !cmd.Flags().Changed("locale") {
		return nil, nil
	}
	value, err := cmd.Flags().GetString("locale")
	if err != nil {
		return nil, err
	}
	locale := T(strings.ToLower(strings.TrimSpace(value)))
	if !locale.Valid() {
		return nil, fmt.Errorf("--locale must be zh-cn or en-us")
	}
	return &locale, nil
}

// ParseCatalogID validates a required identifier before a route is selected.
func ParseCatalogID(label, value string) (int64, error) {
	id, err := strconv.ParseUint(strings.TrimSpace(value), 10, 31)
	if err != nil || id == 0 {
		return 0, fmt.Errorf("%s must be a decimal integer between 1 and 2147483647", label)
	}
	return int64(id), nil
}

// CatalogID is an optional ID flag. An explicit empty value is invalid.
type CatalogID int64

func (id *CatalogID) Set(value string) error {
	v, err := ParseCatalogID("ID", value)
	if err != nil {
		return err
	}
	*id = CatalogID(v)
	return nil
}

func (CatalogID) Type() string { return "id" }

func (id CatalogID) String() string {
	if id == 0 {
		return ""
	}
	return strconv.FormatInt(int64(id), 10)
}

func (id CatalogID) Optional() *int64 {
	if id == 0 {
		return nil
	}
	value := int64(id)
	return &value
}

// RelatedSectionColumns keeps the ID accepted by section get next to the
// internal ID needed by community and homework commands.
func RelatedSectionColumns(extra ...output.Column) []output.Column {
	return append([]output.Column{
		{Header: "JW ID", Key: "jwId"},
		{Header: "Internal ID", Key: "id"},
		{Header: "Code", Key: "code"},
	}, extra...)
}

// OpenCatalogSelection keeps the current command's locale and the decimal ID
// shown in the table. JSON numbers above six digits can otherwise use exponents.
func OpenCatalogSelection(cmd *cobra.Command, key string, view func(*cobra.Command, string) error) func(map[string]any) error {
	return func(row map[string]any) error {
		return view(cmd, output.FormatCellPlain(row[key]))
	}
}

// OutputCatalogRows keeps lookup IDs and names intact when a table would clip them.
func OutputCatalogRows(list ListResult, columns []output.Column) error {
	return output.OutputListWithFallback(list.Raw, list.Rows, columns, list.Total, list.Page, func() {
		pairs := make([]output.KVPair, len(columns))
		for i, row := range list.Rows {
			if i > 0 {
				fmt.Println()
			}
			for j, column := range columns {
				pairs[j] = output.KVPair{Key: column.Header, Value: output.Resolve(row, column.Key)}
			}
			output.WrappedKV(pairs, "")
		}
	})
}

// CatalogListOptions is shared by the course, section and teacher lists.
type CatalogListOptions struct {
	Search                     string
	Page, Limit                int
	Paginate                   bool
	interactive, noInteractive bool
}

func (opts *CatalogListOptions) AddFlags(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringVarP(&opts.Search, "search", "s", "", "Search by keyword or a single character in the name")
	AddCatalogPageFlags(cmd, &opts.Page, &opts.Limit)
	AddPaginateFlag(cmd)
	flags.BoolVarP(&opts.interactive, "interactive", "i", false, "Open the interactive search form")
	flags.BoolVar(&opts.noInteractive, "no-interactive", false, "Skip the interactive search form")
}

// AddCatalogPageFlags leaves paging to the server until a flag is supplied.
// The Go zero value is invalid on the wire, so omit it from both help formats.
func AddCatalogPageFlags(cmd *cobra.Command, page, limit *int) {
	flags := cmd.Flags()
	flags.IntVarP(page, "page", "p", 0, fmt.Sprintf("Page number (1-%d)", CatalogMaxPage))
	flags.IntVarP(limit, "limit", "L", 0, fmt.Sprintf("Results per page (1-%d)", CatalogMaxPageSize))
	flags.Lookup("page").DefValue = ""
	flags.Lookup("limit").DefValue = ""
}

func ValidateCatalogPage(cmd *cobra.Command, page, limit int) error {
	if Paginating(cmd) {
		return ValidatePaginate(cmd, limit)
	}
	if cmd.Flags().Changed("page") && (page < 1 || page > CatalogMaxPage) {
		return fmt.Errorf("--page must be between 1 and %d", CatalogMaxPage)
	}
	if cmd.Flags().Changed("limit") && (limit < 1 || limit > CatalogMaxPageSize) {
		return fmt.Errorf("--limit must be between 1 and %d", CatalogMaxPageSize)
	}
	return nil
}

func (opts CatalogListOptions) UseInteractive(cmd *cobra.Command) (bool, error) {
	if err := ValidateCatalogPage(cmd, opts.Page, opts.Limit); err != nil {
		return false, err
	}
	if Paginating(cmd) && opts.interactive {
		return false, errors.New("--paginate cannot be combined with --interactive")
	}
	return ShouldUseInteractive(cmd, opts.interactive, opts.noInteractive)
}

// ReadCatalogList shares single-page and opt-in multi-page behavior.
func ReadCatalogList(ctx context.Context, read PageReader, path string, paginate bool, page, limit int) (ListResult, error) {
	if paginate {
		return ReadPaginatedList(ctx, read, PageOptions{
			Path: path, Key: "data", IdentityKey: "id",
			PageSize: CatalogMaxPageSize, MaxPage: CatalogMaxPage, Limit: limit,
		})
	}
	data, err := read(ctx, page, limit)
	if err != nil {
		return ListResult{}, err
	}
	return NewListResult(data, "data").FinalizeServerSide(limit), nil
}

// SearchFilters uses the narrower name filter for a single UTF-16 code unit.
// The catalog requires at least two for general keyword search.
func (opts CatalogListOptions) SearchFilters() (search, name *string) {
	keyword := strings.TrimSpace(opts.Search)
	if keyword == "" {
		return nil, nil
	}
	if TrimmedUTF16Length(keyword) == 1 {
		return nil, &keyword
	}
	return &keyword, nil
}
