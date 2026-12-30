package sequences

import (
	"context"

	"aphel/module"
)

const CodeUnavailable = "sequence_enrollment_unavailable"

var Contract = module.Contract{Name: "sequences", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: "sequences.enrollment", Kind: module.ExtensionPointKey, Description: "Scoped sequence enrollment"},
}}

type EnrollmentSource string

const (
	Manual     EnrollmentSource = "manual"
	Bulk       EnrollmentSource = "bulk"
	Automation EnrollmentSource = "automation"
)

func (EnrollmentSource) Choices() []string {
	return []string{string(Manual), string(Bulk), string(Automation)}
}

type Enroll struct {
	SequenceID string
	ContactID  string
	RecordType *string
	MailboxID  *string
	Source     EnrollmentSource
	EnrollAs   *string
}

type Enrollment interface {
	Enroll(ctx context.Context, wanted Enroll) (string, error)
}

func Start(ctx context.Context, wanted Enroll) (string, error) {
	provider, err := module.Require[Enrollment](ctx, CodeUnavailable, "sequence enrollment is not enabled")
	if err != nil {
		return "", err
	}
	return provider.Enroll(ctx, wanted)
}
