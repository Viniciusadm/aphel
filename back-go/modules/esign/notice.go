package esign

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"aphel/access"
	"aphel/change"
	"aphel/contracts/documents"
	"aphel/database"
	"aphel/fault"
	"aphel/jobs"
	"aphel/module"
	"aphel/text"
)

const (
	mostReferences   = 20
	longestReference = 128
	longestEventID   = 200
	longestEvent     = 64

	resultApplied   = "applied"
	resultIgnored   = "ignored"
	resultDuplicate = "duplicate"
)

type noticeInput struct {
	EventID     string                `json:"event_id"`
	Event       string                `json:"event_name"`
	Kind        *documents.NoticeKind `json:"kind"`
	References  []string              `json:"references,default"`
	SignerEmail *string               `json:"signer_email"`
}

type noticeResult struct {
	Result string `json:"result"`
}

func contributedBy(ctx context.Context) ([]string, error) {
	execution := change.From(ctx).Execution
	if execution != nil && execution.ExecutorKind == change.PluginExecutor {
		known, err := providers(ctx)
		if err != nil {
			return nil, err
		}
		var keys []string
		for _, one := range known {
			if one.contribution.Source == execution.Executor {
				keys = append(keys, one.Key)
			}
		}
		if len(keys) > 0 {
			return keys, nil
		}
	}
	return nil, fault.New(fault.Forbidden, "esign_notice_not_allowed", "only the plugin of a signature provider can deliver its notices")
}

func (n *noticeInput) tidy() error {
	n.EventID, n.Event = strings.TrimSpace(n.EventID), text.Cut(strings.TrimSpace(n.Event), longestEvent)
	if n.EventID == "" || len(n.EventID) > longestEventID {
		return fault.New(fault.Validation, codeInvalid, "event_id must have between 1 and 200 characters")
	}
	var references []string
	for _, written := range n.References {
		if reference := strings.TrimSpace(written); reference != "" && len(reference) <= longestReference && len(references) < mostReferences {
			references = append(references, reference)
		}
	}
	n.References = references
	return nil
}

func (n *noticeInput) request(ctx context.Context, keys []string) (*request, error) {
	for _, name := range keys {
		if found, err := findByReference(ctx, name, n.References); err != nil || found != nil {
			return found, err
		}
	}
	return nil, nil
}

func notice(ctx context.Context, input noticeInput) (noticeResult, error) {
	keys, err := contributedBy(ctx)
	if err != nil {
		return noticeResult{}, err
	}
	if err := input.tidy(); err != nil {
		return noticeResult{}, err
	}
	found, err := input.request(ctx, keys)
	if err != nil || found == nil {
		return noticeResult{resultIgnored}, err
	}
	digest := sha256.Sum256([]byte(found.Provider + ":" + input.EventID))
	receipt := hex.EncodeToString(digest[:])
	if input.Kind == nil {
		return noticeResult{resultIgnored}, transact(ctx, func(ctx context.Context, tx *database.Tx) error {
			_, err := receive(ctx, tx, receipt, nil, input.Event)
			return err
		})
	}
	allowed, err := found.owner(ctx)
	if err != nil {
		return noticeResult{}, err
	}
	if allowed == nil {
		return noticeResult{}, fault.New(fault.Unavailable, "esign_owner_unavailable", "no active member can act on this signature request")
	}
	result, err := found.apply(allowed, &input, receipt)
	return noticeResult{result}, err
}

func (r *request) owner(ctx context.Context) (context.Context, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := app.LoadScope(ctx, r.CreatedBy)
	if err != nil {
		return nil, err
	}
	if scope != nil {
		return access.With(ctx, scope), nil
	}
	others, err := recentSenders(ctx)
	if err != nil {
		return nil, err
	}
	for _, other := range others {
		if other == r.CreatedBy {
			continue
		}
		if scope, err = app.LoadScope(ctx, other); err != nil {
			return nil, err
		}
		if scope != nil {
			return access.With(ctx, scope), nil
		}
	}
	return nil, nil
}

func (r *request) apply(ctx context.Context, input *noticeInput, receipt string) (result string, err error) {
	attaches := false
	if *input.Kind == documents.Completed {
		settings, err := module.SettingsOf(ctx, key)
		if err != nil {
			return "", err
		}
		attaches = settings.Flag(attachSetting)
	}
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		fresh, err := receive(ctx, tx, receipt, &r.ID, input.Event)
		if result = resultDuplicate; err != nil || !fresh {
			return err
		}
		result = resultIgnored
		current, err := lockRequest(ctx, tx, r.ID)
		if err != nil || current == nil {
			return err
		}
		if err := current.lockSigners(ctx, tx); err != nil {
			return err
		}
		previous := current.Status
		event, extra, err := current.follow(ctx, tx, input)
		if err != nil || event == "" {
			return err
		}
		result = resultApplied
		extra["provider_event"] = input.Event
		if err := current.announce(ctx, tx, event, extra, current.followed(previous, extra)); err != nil {
			return err
		}
		if !attaches || event != eventCompleted {
			return nil
		}
		_, err = jobs.Enqueue(ctx, tx, jobs.Job{Kind: attachJob, Payload: map[string]string{"request_id": r.ID}, UniqueKey: key + ".attach:" + r.ID})
		return err
	})
	return result, err
}

func (r *request) followed(previous string, extra map[string]any) []change.Field {
	changes := []change.Field{{Field: "request_id", Old: r.ID, New: r.ID}}
	if previous != r.Status {
		changes = append(changes, change.Field{Field: "status", Old: previous, New: r.Status})
	}
	if name, told := extra["signer_name"]; told {
		changes = append(changes, change.Field{Field: "signer", New: name})
	}
	return changes
}

func (r *request) follow(ctx context.Context, tx *database.Tx, input *noticeInput) (event string, extra map[string]any, err error) {
	extra = map[string]any{"source": "provider_webhook"}
	switch kind := *input.Kind; {
	case kind == documents.SignerSigned || kind == documents.SignerRefused:
		return r.answered(ctx, tx, kind, strings.ToLower(trimmed(input.SignerEmail)))
	case kind == documents.Completed && r.Status != statusCompleted:
		return eventCompleted, extra, r.move(ctx, tx, statusCompleted)
	case kind == documents.Cancelled && r.open():
		extra["source"] = "provider"
		return eventCancelled, extra, r.move(ctx, tx, statusCancelled)
	case kind == documents.Expired && r.open():
		return eventExpired, extra, r.move(ctx, tx, statusExpired)
	}
	return "", nil, nil
}

func (r *request) answered(ctx context.Context, tx *database.Tx, kind documents.NoticeKind, email string) (event string, extra map[string]any, err error) {
	at := slices.IndexFunc(r.Signers, func(one signer) bool { return email != "" && strings.EqualFold(one.Email, email) })
	if at < 0 || r.Signers[at].Status != signerPending {
		return "", nil, nil
	}
	one := &r.Signers[at]
	extra = map[string]any{"source": "provider_webhook", "signer_name": one.Name}
	if kind == documents.SignerSigned {
		return eventSigned, extra, one.move(ctx, tx, signerSigned)
	}
	if err := one.move(ctx, tx, signerRefused); err != nil || !r.open() {
		return eventRefused, extra, err
	}
	return eventRefused, extra, r.move(ctx, tx, statusRefused)
}
