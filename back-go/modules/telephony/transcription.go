package telephony

import (
	"context"
	"log/slog"
	"time"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/contracts/tasks"
	"aphel/contracts/telephony"
	"aphel/database"
	"aphel/fault"
	"aphel/files"
	"aphel/jobs"
	"aphel/module"
	"aphel/text"
	"aphel/transcription"
)

const (
	transcribeJob = "telephony.transcribe"

	attempts         = 5
	longestPublished = 2000

	pending = "pending"
	done    = "done"
	failed  = "failed"
	skipped = "skipped"
)

type transcript struct {
	text   *string
	status string
	at     *time.Time
	keep   bool
}

type transcribeWork struct {
	TaskID string `json:"activity_id"`
}

func scheduleTranscription(ctx context.Context, tx *database.Tx, id string, before, now *string) error {
	if now == nil || before != nil && *before == *now {
		return nil
	}
	settings, err := module.SettingsOf(ctx, key)
	if err != nil {
		return err
	}
	if _, err := ai.FindGateway(ctx); err != nil || !settings.Flag(settingTranscribe) {
		return markTranscript(ctx, tx, id, skipped)
	}
	if err := markTranscript(ctx, tx, id, pending); err != nil {
		return err
	}
	_, err = jobs.Enqueue(ctx, tx, jobs.Job{
		Kind: transcribeJob, Payload: transcribeWork{id}, MaxAttempts: attempts, UniqueKey: transcribeJob + ":" + id + ":" + *now,
	})
	return err
}

func transcribe(ctx context.Context, job jobs.Reserved) error {
	var work transcribeWork
	if err := job.Read(&work); err != nil {
		return err
	}
	id, valid := clock.ParseID(work.TaskID)
	if !valid {
		return fault.New(fault.Validation, "invalid_job_payload", "missing activity_id")
	}
	found, err := findCall(ctx, id)
	if err != nil || found == nil || found.transcriptStatus == nil || *found.transcriptStatus != pending {
		return err
	}
	if found.FileID == nil {
		return transact(ctx, func(ctx context.Context, tx *database.Tx) error { return markTranscript(ctx, tx, id, skipped) })
	}
	options := transcription.Options()
	options.Record, options.Correlation = &change.Ref{Type: tasks.Record, ID: id}, id
	heard, err := transcription.TranscribeFile(ctx, options, *found.FileID)
	if err == nil {
		return found.transcribed(ctx, heard)
	}
	if job.Attempt < job.MaxAttempts {
		return err
	}
	slog.WarnContext(ctx, "call transcription failed", "activity", id, "error", err)
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		return saveTranscript(ctx, tx, id, &transcript{status: failed, keep: true})
	})
}

func (c *call) transcribed(ctx context.Context, heard string) error {
	settings, err := module.SettingsOf(ctx, key)
	if err != nil {
		return err
	}
	keep := settings.Flag(settingKeepAudio)
	about := map[string]any{
		"activity_id": c.id, "call_id": c.CallID, "provider": c.Provider, "direction": c.Direction, "phone_number": c.Phone,
		"record_type": nil, "record_id": nil, "transcript": text.Cut(heard, longestPublished), "audio_kept": keep,
	}
	if transactions, err := tasks.FindTransactions(ctx); err != nil {
		return err
	} else if linked, err := transactions.Linked(ctx, c.id); err == nil && linked != nil {
		about["record_type"], about["record_id"] = linked.Type, linked.ID
	}
	now := clock.Now()
	return transact(ctx, func(ctx context.Context, tx *database.Tx) error {
		if err := saveTranscript(ctx, tx, c.id, &transcript{&heard, done, &now, keep}); err != nil {
			return err
		}
		if !keep {
			if err := files.DeleteUnreferenced(ctx, tx, []string{*c.FileID}); err != nil {
				return err
			}
		}
		return change.Record(ctx, tx, change.Mutation{
			Record: &change.Ref{Type: tasks.Record, ID: c.id}, Type: telephony.CallTranscribed, Payload: about,
			Changes: []change.Field{{Field: "transcript_status", Old: pending, New: done}},
		})
	})
}
