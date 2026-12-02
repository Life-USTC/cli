package school

import (
	"os"
	"strings"

	"github.com/Life-USTC/client-core/passport/chromium"
	"github.com/Life-USTC/client-core/school"
)

type (
	Client         = school.Client
	Credentials    = school.Credentials
	CurriculumItem = school.CurriculumItem
	HomeworkItem   = school.HomeworkItem
	Options        = school.Options
	Program        = school.Program
	Semester       = school.Semester
)

const (
	ProgramUndergraduate = school.ProgramUndergraduate
	ProgramGraduate      = school.ProgramGraduate
)

func NewClientWithOptions(creds Credentials, program Program, opts Options) *Client {
	if opts.OTPAuthenticator == nil && strings.TrimSpace(creds.TOTP) != "" {
		opts.OTPAuthenticator = chromium.Authenticator(os.Getenv("LIFE_USTC_CHROME"))
	}
	return school.NewClientWithOptions(creds, program, opts)
}

func IsNoLessonData(err error) bool {
	return school.IsNoLessonData(err)
}
