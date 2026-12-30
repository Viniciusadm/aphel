package automations

type RunStatus string

const (
	running   RunStatus = "running"
	onHold    RunStatus = "waiting"
	succeeded RunStatus = "succeeded"
	failed    RunStatus = "failed"
	skipped   RunStatus = "skipped"
	cancelled RunStatus = "cancelled"
)

func (RunStatus) Choices() []string {
	return []string{string(running), string(onHold), string(succeeded), string(failed), string(skipped), string(cancelled)}
}

func (s RunStatus) open() bool { return s == running }

func (s RunStatus) finished() bool { return s != running && s != onHold }

type stepStatus string

const (
	stepSucceeded stepStatus = "succeeded"
	stepFailed    stepStatus = "failed"
	stepPlanned   stepStatus = "planned"
	stepWaiting   stepStatus = "waiting"
)

type Reason string

const (
	maxDepth            Reason = "max_depth"
	causationCycle      Reason = "causation_cycle"
	rateLimited         Reason = "rate_limited"
	recordNotFound      Reason = "record_not_found"
	recordNotAccessible Reason = "record_not_accessible"
	publisherGone       Reason = "publisher_unavailable"
	automationInactive  Reason = "automation_inactive"
	recordDeleted       Reason = "record_deleted"
	automationPaused    Reason = "automation_paused"
	versionPublished    Reason = "version_published"
)

func (r Reason) protects() bool { return r == maxDepth || r == causationCycle || r == rateLimited }
