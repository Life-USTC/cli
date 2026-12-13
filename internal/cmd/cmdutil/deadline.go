package cmdutil

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/timeutil"
)

// DeadlineRange uses the same inclusive start and exclusive end as the Todo API.
type DeadlineRange struct {
	After  *time.Time
	Before *time.Time
}

func AddDeadlineFlags(cmd *cobra.Command) {
	cmd.Flags().String("after", "", "Due on or after a Shanghai date (YYYY-MM-DD) or RFC3339 instant")
	cmd.Flags().String("before", "", "Due through a Shanghai date (YYYY-MM-DD) or strictly before an RFC3339 instant")
}

func ReadDeadlineRange(cmd *cobra.Command) (DeadlineRange, error) {
	read := func(name string) (*time.Time, error) {
		if !cmd.Flags().Changed(name) {
			return nil, nil
		}
		raw, err := cmd.Flags().GetString(name)
		if err != nil {
			return nil, err
		}
		t, err := timeutil.ParseDeadlineBound(raw, name == "before")
		if err != nil {
			return nil, fmt.Errorf("invalid --%s date: %w", name, err)
		}
		return &t, nil
	}
	after, err := read("after")
	if err != nil {
		return DeadlineRange{}, err
	}
	before, err := read("before")
	if err != nil {
		return DeadlineRange{}, err
	}
	if after != nil && before != nil && !after.Before(*before) {
		return DeadlineRange{}, fmt.Errorf("empty deadline range: check --after and --before")
	}
	return DeadlineRange{After: after, Before: before}, nil
}
