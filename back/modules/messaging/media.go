package messaging

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/messaging"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/jobs"
	"aphel/mailtext"
	"aphel/module"
	"aphel/transcription"
)

const (
	mediaAttempts   = 5
	mostAttachments = 50
	longestType     = 127
	longestFilename = 255
	longestRef      = 500

	stored  = "stored"
	removed = "removed"
	done    = "done"
)

var extensions = map[string]string{
	"audio/ogg": "ogg", "audio/mpeg": "mp3", "audio/mp4": "m4a", "audio/aac": "m4a", "audio/wav": "wav", "audio/x-wav": "wav", "image/jpeg": "jpg", "image/png": "png",
	"image/webp": "webp", "video/mp4": "mp4", "application/pdf": "pdf",
}

func shortened(written *string, most int) *string {
	if written == nil {
		return nil
	}
	cut := mailtext.Truncate(*written, most)
	return &cut
}

func attachmentsFrom(messageID string, given []messaging.Attachment) []*attachment {
	now, items := clock.Now(), make([]*attachment, 0, len(given))
	for _, item := range given[:min(len(given), mostAttachments)] {
		added := &attachment{
			id: clock.NewID(), messageID: messageID, kind: item.Kind, mimeType: shortened(item.MimeType, longestType), filename: shortened(item.Filename, longestFilename),
			mediaRef: shortened(item.MediaRef, longestRef), status: statusPending, createdAt: now,
		}
		if !slices.Contains([]string{"image", "audio", "video", "document", "sticker", "voice"}, item.Kind) {
			added.kind = "document"
		}
		if item.FileID != nil {
			if id, valid := clock.ParseID(*item.FileID); valid {
				added.fileID = &id
			}
		}
		items = append(items, added)
	}
	return items
}

func keepAttachments(ctx context.Context, tx *database.Tx, messageID string, given []messaging.Attachment, fetch bool) error {
	if len(given) == 0 {
		return nil
	}
	if err := insertAttachments(ctx, tx, attachmentsFrom(messageID, given)); err != nil || !fetch {
		return err
	}
	_, err := jobs.Enqueue(ctx, tx, jobs.Job{Kind: mediaKind, Payload: messageJob{messageID}, MaxAttempts: mediaAttempts})
	return err
}

type mediaWork struct {
	message    *message
	own        *channel
	transcribe bool
	keepAudio  bool
}

func fetchMedia(ctx context.Context, job jobs.Reserved) error {
	wanted, err := jobTarget(job, "message_id", func(read *messageJob) string { return read.MessageID })
	if err != nil {
		return err
	}
	return fetchPending(ctx, wanted.MessageID, job.Attempt >= job.MaxAttempts)
}

func fetchPending(ctx context.Context, messageID string, last bool) error {
	work := &mediaWork{}
	var err error
	if work.message, err = storedMessage(ctx, messageID); err != nil || work.message == nil {
		return err
	}
	attached, err := attachmentsOf(ctx, messageID)
	if err != nil {
		return err
	}
	attached = slices.DeleteFunc(attached, func(item *attachment) bool { return item.status != statusPending })
	if len(attached) == 0 {
		return nil
	}
	if work.own, err = findChannel(ctx, work.message.channelID); err != nil || work.own == nil {
		return err
	}
	settings, err := module.SettingsOf(ctx, moduleKey)
	if err != nil {
		return err
	}
	work.transcribe, work.keepAudio = settings.Flag(settingTranscribe), settings.Flag(settingKeepAudio)
	var retry error
	for _, item := range attached {
		untouched := *item
		failure := work.process(ctx, item)
		if failure == nil {
			continue
		}
		if !last {
			retry = failure
			continue
		}
		untouched.status, untouched.problem = failed, optional(mailtext.Truncate(failure.Error(), longestProblem))
		if err := transact(ctx, func(ctx context.Context, tx *database.Tx) error { return saveAttachment(ctx, tx, &untouched) }); err != nil {
			return err
		}
	}
	return retry
}

func (a *attachment) audible() bool {
	return a.kind == "audio" || a.kind == "voice" || a.mimeType != nil && strings.HasPrefix(*a.mimeType, "audio/")
}

func (w *mediaWork) fetch(ctx context.Context, item *attachment) (*messaging.MediaFile, error) {
	if item.fileID != nil {
		file, err := files.Find(ctx, *item.fileID)
		if err != nil {
			return nil, err
		}
		if file == nil {
			return nil, fault.New(fault.Validation, "", "the attached file does not exist")
		}
		content, err := file.Read(ctx)
		return &messaging.MediaFile{MimeType: file.Type, Filename: &file.Name, Bytes: content}, err
	}
	if item.mediaRef == nil {
		return nil, fault.New(fault.Validation, "", "the attachment has no media")
	}
	connection, err := w.own.connection(ctx)
	if err != nil {
		return nil, err
	}
	provider, err := w.own.provider()
	if err != nil {
		return nil, err
	}
	if provider.FetchMedia == nil {
		return nil, fault.New(fault.Unavailable, messaging.CodeMediaUnsupported, "this channel does not download media")
	}
	media, err := provider.FetchMedia(ctx, connection, *item.mediaRef)
	var problem *messaging.Failure
	if errors.As(err, &problem) {
		err = fault.New(fault.Unavailable, problem.Code, problem.Message)
	}
	return media, err
}

func (w *mediaWork) process(ctx context.Context, item *attachment) error {
	media, err := w.fetch(ctx, item)
	if err != nil {
		return err
	}
	kind := media.MimeType
	if item.mimeType != nil {
		kind = *item.mimeType
	}
	name := item.filename
	if name == nil {
		name = media.Filename
	}
	if name == nil {
		base, _, _ := strings.Cut(kind, ";")
		extension := extensions[strings.TrimSpace(base)]
		if extension == "" {
			extension = "bin"
		}
		written := fmt.Sprintf("%s-%s.%s", item.kind, strings.ReplaceAll(w.message.id, "-", ""), extension)
		name = &written
	}
	audible := item.audible()
	size := int64(len(media.Bytes))
	item.size, item.mimeType, item.filename, item.status = &size, shortened(&kind, longestType), shortened(name, longestFilename), stored
	if err := w.keep(ctx, item, kind, *name, media.Bytes); err != nil {
		return err
	}
	if !audible || !w.transcribe {
		return nil
	}
	if _, err := ai.FindGateway(ctx); err != nil {
		return nil
	}
	return w.transcript(ctx, item, ai.Audio{Content: media.Bytes, Type: kind, Name: *name})
}

func (w *mediaWork) keep(ctx context.Context, item *attachment, kind, name string, content []byte) error {
	if item.fileID != nil {
		return transact(ctx, func(ctx context.Context, tx *database.Tx) error { return saveAttachment(ctx, tx, item) })
	}
	file, err := files.Put(ctx, name, kind, content)
	if err != nil {
		return err
	}
	owner := w.own.createdBy
	if w.own.actingUser != nil {
		owner = *w.own.actingUser
	}
	file.UploadedBy, item.fileID = &files.User{ID: owner}, &file.ID
	err = transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := files.Register(ctx, tx, file); err != nil {
			return err
		}
		return saveAttachment(ctx, tx, item)
	})
	if err != nil {
		files.Discard(ctx, file)
	}
	return err
}

func (w *mediaWork) transcript(ctx context.Context, item *attachment, audio ai.Audio) error {
	options := transcription.Options()
	options.Record, options.Correlation = &change.Ref{Type: "messaging.conversation", ID: w.message.conversationID}, w.message.id
	heard, failure := transcription.Transcribe(ctx, options, audio)
	state, released := done, ""
	if failure != nil {
		state = failed
		item.problem = optional(mailtext.Truncate("transcription: "+failure.Error(), longestProblem))
	} else {
		item.transcript = &heard
		if !w.keepAudio {
			released, item.fileID, item.status = *item.fileID, nil, removed
		}
	}
	item.transcriptStatus = &state
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := saveAttachment(ctx, tx, item); err != nil {
			return err
		}
		if released != "" {
			if err := files.DeleteUnreferenced(ctx, tx, []string{released}); err != nil {
				return err
			}
		}
		if heard == "" || strings.TrimSpace(w.message.body) != "" {
			return nil
		}
		return fillBody(ctx, tx, w.message.id, heard)
	})
}
