package guest

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"aphel/access"
	"aphel/change"
	"aphel/clock"
	"aphel/contracts/notifications"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/modules/wasm_runtime/catalog"
	"aphel/modules/wasm_runtime/manifest"
	"aphel/payload"
	"aphel/tenant"
)

const (
	codeEventUndeclared  = "plugin_event_not_declared"
	codeNoticeUndeclared = "plugin_notification_not_declared"
	codeNoticeInvalid    = "plugin_notification_invalid"
	codeRecipientInvalid = "plugin_notification_recipient_invalid"
	longestTitle         = 200
	longestBody          = 2000
	longestLink          = 500
	largestEmission      = 64 << 10
)

func NoticeKind(plugin, name string) string { return plugin + "_" + name }

func declaresNotification(plugin *catalog.Plugin, name string) bool {
	return slices.ContainsFunc(plugin.Manifest.Notifications, func(known manifest.Notification) bool { return known.Name == name })
}

func declaredEmit(plugin *catalog.Plugin, name string) *manifest.Emit {
	at := slices.IndexFunc(plugin.Manifest.Emits, func(known manifest.Emit) bool { return known.Name == name })
	if at < 0 {
		return nil
	}
	return &plugin.Manifest.Emits[at]
}

func tidied(written *string) *string {
	if written == nil {
		return nil
	}
	text := strings.TrimSpace(*written)
	if text == "" {
		return nil
	}
	return &text
}

func (n *Notification) subject() (*change.Ref, error) {
	switch {
	case n.RecordType == nil && n.RecordID == nil:
		return nil, nil
	case n.RecordType == nil || n.RecordID == nil:
		return nil, fault.New(fault.Validation, codeNoticeInvalid, "record-type and record-id must be sent together")
	}
	subject, err := files.ParseRecord(*n.RecordType, *n.RecordID)
	return &subject, err
}

func (n *Notification) intent(kind string) (*notifications.Intent, error) {
	refuse := func(format string, arguments ...any) error {
		return fault.Newf(fault.Validation, codeNoticeInvalid, format, arguments...)
	}
	intent := &notifications.Intent{Kind: kind, Recipient: n.Recipient, Title: strings.TrimSpace(n.Title), Body: tidied(n.Body), Link: n.Link}
	if intent.Title == "" || utf8.RuneCountInString(intent.Title) > longestTitle {
		return nil, refuse("the title must have 1 to %d characters", longestTitle)
	}
	if intent.Body != nil && utf8.RuneCountInString(*intent.Body) > longestBody {
		return nil, refuse("the body must have up to %d characters", longestBody)
	}
	if n.Link != nil && (!strings.HasPrefix(*n.Link, "/") || strings.HasPrefix(*n.Link, "//") || len(*n.Link) > longestLink) {
		return nil, refuse("the link must be a path inside Aphel, such as /deals/<id>")
	}
	var data any
	if payload.Decode([]byte(n.Data), &data) != nil {
		return nil, refuse("data-json must be valid JSON")
	}
	intent.Data, _ = data.(map[string]any)
	subject, err := n.subject()
	intent.Record = subject
	return intent, err
}

func notify(ctx context.Context, plugin *catalog.Plugin, wanted *Notification) error {
	if !declaresNotification(plugin, wanted.Kind) {
		return fault.Newf(fault.NotFound, codeNoticeUndeclared, "the plugin %s does not declare the notification %s", plugin.Key, wanted.Kind)
	}
	kind := NoticeKind(plugin.Key, wanted.Kind)
	if known, err := notifications.FindKind(ctx, kind); err != nil {
		return err
	} else if known == nil {
		return fault.New(fault.Unavailable, codeNoticeUndeclared, "the notification kind is not loaded yet")
	}
	intent, err := wanted.intent(kind)
	if err != nil {
		return err
	}
	if err := checkRecipient(ctx, intent); err != nil {
		return err
	}
	key := plugin.Key + ":" + wanted.Kind + ":" + wanted.Recipient + ":" + clock.NewID()
	if wanted.DedupeKey != nil {
		key = *wanted.DedupeKey
	}
	intent.DedupeKey = "plugin:" + plugin.Key + ":" + key
	scope, err := access.From(ctx)
	if err != nil {
		return err
	}
	if !scope.IsSystem() && scope.Plugin() == "" {
		intent.ActorID = &scope.UserID
	}
	_, err = notifications.Dispatch(ctx, *intent)
	return err
}

func checkRecipient(ctx context.Context, intent *notifications.Intent) error {
	if intent.Recipient == "" {
		return fault.New(fault.Validation, codeRecipientInvalid, "the recipient must be a user id")
	}
	directory, err := notifications.FindDirectory(ctx)
	if err != nil {
		return err
	}
	if known, err := directory.Recipient(ctx, intent.Recipient); err != nil {
		return err
	} else if known == nil {
		return fault.New(fault.Validation, codeRecipientInvalid, "the recipient is not an active user")
	}
	if intent.Record == nil {
		return nil
	}
	reads, err := directory.CanRead(ctx, intent.Recipient, *intent.Record)
	if err == nil && !reads {
		err = fault.New(fault.Forbidden, "plugin_notification_record_not_readable", "the recipient cannot read the record of the notification")
	}
	return err
}

func (c *call) notify(ctx context.Context, wanted Notification) (nothing, error) {
	return nothing{}, notify(ctx, c.plugin, &wanted)
}

func (c *call) emit(ctx context.Context, name string, kind, id *string, written string) (nothing, error) {
	return nothing{}, emit(ctx, c.plugin, name, kind, id, written)
}

func emit(ctx context.Context, plugin *catalog.Plugin, name string, kind, id *string, written string) error {
	declared := declaredEmit(plugin, name)
	if declared == nil {
		return fault.Newf(fault.NotFound, codeEventUndeclared, "the plugin does not declare the event %s in [[emits]]", name)
	}
	if len(written) > largestEmission {
		return invalid("the event payload exceeds %d bytes", largestEmission)
	}
	parsed, err := parse(written)
	if err != nil {
		return err
	}
	if _, isObject := parsed.(map[string]any); !isObject {
		return invalid("the event payload must be a JSON object")
	}
	subject, err := emissionSubject(ctx, declared, kind, id)
	if err != nil {
		return err
	}
	db, err := tenant.DB(ctx)
	if err != nil {
		return err
	}
	return db.Transaction(ctx, func(ctx context.Context, tx *database.Tx) error {
		return change.Record(ctx, tx, change.Mutation{Record: subject, Type: plugin.Manifest.EventType(name), Payload: json.RawMessage(written)})
	})
}

func emissionSubject(ctx context.Context, declared *manifest.Emit, kind, id *string) (*change.Ref, error) {
	switch {
	case kind == nil && id == nil:
		return nil, nil
	case kind == nil || id == nil:
		return nil, invalid("record_type and record_id go together")
	case len(declared.RecordTypes) > 0 && !slices.Contains(declared.RecordTypes, *kind):
		return nil, invalid("the event %s is not declared for %s", declared.Name, *kind)
	}
	if _, err := existing(ctx, *kind, *id); err != nil {
		return nil, err
	}
	subject, err := files.ParseRecord(*kind, *id)
	return &subject, err
}
