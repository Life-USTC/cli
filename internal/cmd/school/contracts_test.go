package school

import (
	"context"
	"strconv"
	"testing"

	"github.com/Life-USTC/CLI/internal/api"
	"github.com/Life-USTC/CLI/internal/cmd/cmdutil"
	ustcschool "github.com/Life-USTC/CLI/internal/school"
	"github.com/Life-USTC/CLI/internal/specification"
	schoolsync "github.com/Life-USTC/client-core/school/sync"
)

func TestSpecSchoolCompleteSemesters(t *testing.T) {
	t.Run("school.cli-complete-semesters", func(t *testing.T) { specification.Run(t, acceptanceAdapter) })
}
func TestSpecSchoolExistingHomework(t *testing.T) {
	t.Run("school.cli-existing-homework", func(t *testing.T) { specification.Run(t, acceptanceAdapter) })
}
func acceptanceAdapter(t *testing.T, in specification.Input) specification.Observation {
	client, err := api.NewTypedClient(in.ServerURL, true)
	if err != nil {
		return specification.Observation{Err: err}
	}
	ctx := context.Background()
	synchronizer := schoolsync.New(client.Client, nil)
	if in.Action == "school-semesters" {
		rows, err := synchronizer.ListSemesters(ctx)
		if err != nil {
			return specification.Observation{Err: err}
		}
		selected, parseErr := strconv.Atoi(in.Value)
		if parseErr != nil {
			return specification.Observation{Err: parseErr}
		}
		id, _, _ := schoolsync.MatchSemester(rows, ustcschool.Semester{ID: selected})
		return specification.Observation{
			Data:     map[string]any{"data": cmdutil.RowsAsAny(rows), "pagination": map[string]any{"total": len(rows)}},
			Identity: id,
		}
	}
	section, err := synchronizer.OpenSectionHomework(ctx, map[string]any{"id": 7})
	if err != nil {
		return specification.Observation{Err: err}
	}
	result, err := section.Sync(ctx, ustcschool.HomeworkItem{Title: "Assignment " + in.Value, EndAt: "2030-09-30T00:00:00Z", Status: "submitted"}, false)
	id, _ := result.LifeHomework["id"].(string)
	return specification.Observation{Data: result, Err: err, Identity: id, Completed: result.Completion, Action: result.Action, CompletionAction: result.CompletionAction}
}
