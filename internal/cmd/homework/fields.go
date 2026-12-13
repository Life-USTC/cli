package homework

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	"github.com/Life-USTC/CLI/internal/timeutil"
)

type homeworkFields struct {
	title, description                          string
	publishedAt, submissionStart, submissionDue string
	major, requiresTeam                         bool
}

func (fields *homeworkFields) addFlags(cmd *cobra.Command) {
	flags := cmd.Flags()
	flags.StringVarP(&fields.title, "title", "t", "", "Title (up to 200 characters)")
	flags.StringVar(&fields.description, "description", "", "Description (up to 4000 characters)")
	flags.StringVar(&fields.publishedAt, "published-at", "", "Publish date or time")
	flags.StringVar(&fields.submissionStart, "submission-start", "", "Submission start (YYYY-MM-DD, Shanghai time or RFC3339)")
	flags.StringVar(&fields.submissionDue, "submission-due", "", "Submission deadline (YYYY-MM-DD, Shanghai time or RFC3339)")
	flags.BoolVar(&fields.major, "major", false, "Major assignment")
	flags.BoolVar(&fields.requiresTeam, "requires-team", false, "Requires a team submission")
}

func (fields *homeworkFields) validate(cmd *cobra.Command) error {
	fields.title = strings.TrimSpace(fields.title)
	fields.description = strings.TrimSpace(fields.description)
	if fields.title == "" && cmd.Flags().Changed("title") {
		return fmt.Errorf("--title cannot be blank")
	}
	if cmdutil.TrimmedUTF16Length(fields.title) > 200 {
		return fmt.Errorf("--title exceeds the 200-character limit")
	}
	if cmdutil.TrimmedUTF16Length(fields.description) > 4000 {
		return fmt.Errorf("--description exceeds the 4000-character limit")
	}
	var start, due *time.Time
	for _, field := range []struct {
		name  string
		value *string
	}{
		{"published-at", &fields.publishedAt},
		{"submission-start", &fields.submissionStart},
		{"submission-due", &fields.submissionDue},
	} {
		if *field.value == "" && !cmd.Flags().Changed(field.name) {
			continue
		}
		*field.value = strings.TrimSpace(*field.value)
		date, err := timeutil.ParseWriteDate(*field.value)
		if err != nil {
			return fmt.Errorf("invalid --%s (use YYYY-MM-DD, Shanghai local time, or RFC3339)", field.name)
		}
		switch field.name {
		case "submission-start":
			start = &date
		case "submission-due":
			due = &date
		}
	}
	if start != nil && due != nil && start.After(*due) {
		return fmt.Errorf("--submission-start cannot be later than --submission-due")
	}
	return nil
}

func unconfirmedHomework() error {
	return fmt.Errorf("the server did not confirm this change. Check your homework list before retrying")
}
