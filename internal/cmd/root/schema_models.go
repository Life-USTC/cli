package root

import (
	"reflect"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/Life-USTC/client-core/school"
	schoolsync "github.com/Life-USTC/client-core/school/sync"
	"github.com/Life-USTC/client-core/server/openapi"
)

type sessionOutput struct {
	Server          string `json:"server"`
	Authenticated   bool   `json:"authenticated"`
	Expired         *bool  `json:"expired,omitempty"`
	Scope           string `json:"scope,omitempty"`
	HasRefreshToken *bool  `json:"hasRefreshToken,omitempty"`
}

type logoutOutput struct {
	Server  string `json:"server"`
	Removed bool   `json:"removed"`
}

type tokenOutput struct {
	AccessToken string `json:"accessToken"`
}

type downloadOutput struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

type schoolCurriculumOutput struct {
	Semester school.Semester         `json:"semester"`
	Items    []school.CurriculumItem `json:"items"`
}

// The CLI normalizes both Todo server response versions to a single envelope.
// Pagination is present only for applicable reads, including bounded reads
// and legacy list slicing.
type todoListOutput struct {
	openapi.TodosListResponseSchema0
	Pagination *pageOutput `json:"pagination,omitempty"`
}

type subscribedScheduleOutput struct {
	openapi.SubscribedSchedulesResponseSchema
	Pagination *pageOutput `json:"pagination,omitempty"`
}

type pageOutput struct {
	Page       int `json:"page,omitempty"`
	PageSize   int `json:"pageSize,omitempty"`
	Total      int `json:"total,omitempty"`
	TotalPages int `json:"totalPages,omitempty"`
}

// Both contracts recursively contain children of their own type. Represent
// the recursive collections with references so JSON Schema can terminate.
var recursiveOutputTypes = []reflect.Type{
	reflect.TypeFor[openapi.UnderscoreUnderscoreSchema8](),
	reflect.TypeFor[schoolsync.HomeworkResult](),
}

var commandOutputSpecs = makeOutputSpecs()

func makeOutputSpecs() map[string]outputSpec {
	m := make(map[string]outputSpec)
	bind := func(spec outputSpec, paths ...string) {
		for _, path := range paths {
			if _, duplicate := m[path]; duplicate {
				panic("duplicate output declaration for " + path)
			}
			m[path] = spec
		}
	}

	bind(outputOf[openapi.MetadataResponseSchema](""), "catalog metadata")
	semesters := outputOf[openapi.PaginatedSemesterResponseSchema]("data")
	semesters.adjust = func(s *jsonschema.Schema) { dateOnlySemester(s.Properties["data"].Items) }
	bind(semesters, "catalog semester", "catalog semester list")
	semester := outputOf[openapi.SemesterSchema]("")
	semester.adjust = dateOnlySemester
	bind(semester, "catalog semester current")
	bind(outputOf[openapi.PaginatedCourseResponseSchema]("data"), "catalog course", "catalog course list")
	bind(outputOf[openapi.CourseDetailSchema](""), "catalog course get")
	bind(outputOf[openapi.PaginatedSectionResponseSchema]("data"), "catalog section", "catalog section list")
	bind(outputOf[openapi.SectionDetailSchema](""), "catalog section get")
	schedules := outputOf[openapi.SectionSchedulesReadResponseSchema1]("data")
	schedules.alternatives = []reflect.Type{reflect.TypeFor[openapi.SectionSchedulesReadResponseSchema0]()}
	schedules.adjust = func(s *jsonschema.Schema) {
		if s.Items == nil {
			s = s.Properties["data"]
		}
		normalizedWeekday(s.Items)
	}
	bind(schedules, "catalog section schedules")
	bind(outputOf[openapi.MatchSectionCodesResponseSchema]("sections"), "catalog section match")
	bind(outputOf[downloadOutput](""), "catalog section calendar", "workspace upload download")
	bind(outputOf[openapi.PaginatedTeacherResponseSchema]("data"), "catalog teacher", "catalog teacher list")
	bind(outputOf[openapi.TeacherDetailSchema](""), "catalog teacher get")
	bind(scheduleOutputOf[openapi.PaginatedScheduleResponseSchema]("data"), "catalog schedule", "catalog schedule list")
	bind(outputOf[openapi.BusCalendarResponseSchema]("trips"), "catalog bus", "catalog bus timetable")
	bind(outputOf[openapi.BusCalendarNextResponseSchema](""), "catalog bus next")
	bind(modelField[openapi.BusCalendarResponseSchema]("Campuses"), "catalog bus campuses")
	bind(outputOf[openapi.CatalogLinkListResponseSchema]("links"), "catalog link")
	bind(outputOf[openapi.PaginatedYoungEventResponseSchema]("data"),
		"catalog young-event", "catalog young-event list", "catalog young-event date day", "catalog young-event date week", "catalog young-event date month")
	event := outputOf[openapi.YoungEventDetailSchema]("")
	event.alternatives = []reflect.Type{reflect.TypeFor[openapi.YoungEventStructuredDetailSchema]()}
	bind(event, "catalog young-event get")
	bind(outputOf[openapi.PaginatedYoungOrganizerResponseSchema]("data"), "catalog young-organizer", "catalog young-organizer list")
	bind(outputOf[openapi.YoungOrganizerSummarySchema](""), "catalog young-organizer get")
	bind(outputOf[openapi.WeatherSnapshotResponseSchema](""), "catalog weather")
	bind(outputOf[openapi.RoomMapResponseSchema](""), "catalog room map")
	bind(outputOf[openapi.PublicPublicationsResponseSchema]("data"), "catalog publication", "catalog publication list")
	bind(outputOf[openapi.PublicPublicationDetailSchema](""), "catalog publication get")

	bind(outputOf[openapi.CompactOverviewResponseSchema](""), "workspace overview")
	bind(outputOf[openapi.FavoritePage]("data"), "workspace saved-item list")
	bind(outputOf[openapi.FavoriteState](""), "workspace saved-item get", "workspace saved-item add", "workspace saved-item remove")
	bind(outputOf[openapi.CurrentCalendarSubscriptionResponseSchema](""),
		"workspace calendar feed", "workspace calendar export", "workspace subscription", "workspace subscription list")
	bind(outputOf[openapi.PersonalCalendarPageSchema]("data"), "workspace calendar events")
	bind(scheduleOutputOf[subscribedScheduleOutput]("schedules"), "workspace schedule")
	bind(outputOf[openapi.SubscribedExamsResponseSchema]("data"), "workspace exam")
	bind(outputOf[todoListOutput]("todos"), "workspace todo", "workspace todo list")
	bind(outputOf[openapi.TodoItemSchema](""), "workspace todo get")
	bind(outputOf[openapi.TodoUpdateResponseSchema](""), "workspace todo update")
	bind(outputOf[openapi.TodoCompletionBatchResponseSchema](""), "workspace todo complete", "workspace todo reopen")
	bind(outputOf[openapi.SubscribedHomeworksResponseSchema]("data"), "workspace homework", "workspace homework list")
	bind(outputOf[openapi.HomeworkCompletionBatchResponseSchema](""), "workspace homework complete", "workspace homework reopen")
	bind(outputOf[openapi.CalendarSubscriptionQueryResponseSchema]("sections"), "workspace subscription preview")
	bind(outputOf[openapi.CalendarSubscriptionBatchResponseSchema]("sections"),
		"workspace subscription add", "workspace subscription remove", "workspace subscription import")
	bind(outputOf[openapi.SubscriptionKindUpdateResponseSchema](""), "workspace subscription kind")
	bind(outputOf[openapi.YoungEventSubscriptionListSchema]("data"), "workspace young-event-subscription list")
	bind(outputOf[openapi.YoungEventSubscriptionStateSchema](""), "workspace young-event-subscription get", "workspace young-event-subscription set")
	bind(outputOf[openapi.YoungOrganizerSubscriptionListSchema]("data"), "workspace young-organizer-subscription list")
	bind(outputOf[openapi.YoungOrganizerSubscriptionStateSchema](""), "workspace young-organizer-subscription get", "workspace young-organizer-subscription set")
	bind(outputOf[openapi.YoungNotificationListSchema]("data"), "workspace young-notification list")
	bind(outputOf[openapi.YoungNotificationReadSchema](""), "workspace young-notification read")
	bind(modelField[openapi.BusPreferenceResponseSchema]("Preference"), "workspace bus-preferences get", "workspace bus-preferences set")
	bind(outputOf[openapi.WorkspaceLinkPinResponseSchema](""), "workspace link-pin list", "workspace link-pin pin", "workspace link-pin unpin")
	bind(outputOf[openapi.UploadsListResponseSchema]("data"), "workspace upload", "workspace upload list")
	bind(outputOf[openapi.UploadCompleteResponseSchema](""), "workspace upload create")
	bind(outputOf[openapi.UploadRenameResponseSchema](""), "workspace upload rename")
	bind(outputOf[openapi.UploadDeleteResponseSchema](""), "workspace upload delete")
	bind(outputOf[[]school.Semester](""), "workspace school semesters")
	bind(outputOf[schoolCurriculumOutput]("items"), "workspace school curriculum")
	bind(outputOf[[]school.ExamItem](""), "workspace school exam")
	bind(outputOf[school.ScoreReport]("items"), "workspace school score")
	bind(outputOf[[]school.HomeworkItem](""), "workspace school homework")
	bind(outputOf[schoolsync.CurriculumResult](""), "workspace school sync", "sync curriculum")
	bind(outputOf[schoolsync.HomeworkResult](""), "workspace school homework sync", "sync homework")

	bind(outputOf[openapi.MeResponseSchema](""), "account profile")
	bind(outputOf[openapi.AccountClientActivityResponseSchema]("items"), "account client activity")
	bind(outputOf[sessionOutput](""), "account session")
	bind(outputOf[logoutOutput](""), "account logout")
	bind(outputOf[tokenOutput](""), "account token")

	bind(outputOf[openapi.CommentsListResponseSchema]("data"), "community comment list")
	bind(outputOf[openapi.CommentThreadResponseSchema]("thread"), "community comment get")
	bind(outputOf[openapi.CommentRepliesResponseSchema]("thread"), "community comment replies")
	bind(outputOf[openapi.IdResponseSchema](""), "workspace todo create", "community comment create")
	bind(outputOf[openapi.SuccessResponseSchema](""), "workspace todo delete", "community comment react", "community section-homework delete")
	bind(outputOf[openapi.CommentUpdateResponseSchema](""), "community comment update")
	bind(outputOf[openapi.CommentBatchDeleteResponseSchema](""), "community comment delete")
	bind(outputOf[openapi.DescriptionsResponseSchema](""), "community description get")
	bind(outputOf[openapi.DescriptionUpsertResponseSchema](""), "community description set")
	bind(outputOf[openapi.PublicUserProfileResponseSchema](""), "community user get")
	bind(outputOf[openapi.HomeworksListResponseSchema]("data"), "community section-homework list")
	bind(outputOf[openapi.HomeworkCreateResponseSchema](""), "community section-homework create")
	bind(outputOf[openapi.HomeworkUpdateResponseSchema](""), "community section-homework update")
	return m
}

func dateOnlySemester(s *jsonschema.Schema) {
	s.Properties["startDate"].Format = "date"
	s.Properties["endDate"].Format = "date"
}

func normalizedWeekday(row *jsonschema.Schema) {
	// A weekday outside the displayed 1-7 range retains its original type.
	row.Properties["weekday"] = &jsonschema.Schema{Types: []string{"integer", "string"}}
}

func scheduleOutputOf[T any](items string) outputSpec {
	s := outputOf[T](items)
	s.adjust = func(schema *jsonschema.Schema) {
		row := schema.Properties[items].Items
		normalizedWeekday(row)
		row.Properties["timeRange"] = &jsonschema.Schema{Type: "string"}
	}
	return s
}
