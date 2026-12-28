package privacy

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"log/slog"

	"aphel/change"
	"aphel/clock"
	"aphel/files"
	"aphel/payload"
	"aphel/record"
	"aphel/records"
)

const (
	packageFormat   = "aphel.privacy_export.v1"
	packageData     = "dados.json"
	packageFolder   = "anexos"
	mostAttachments = 256 << 20
)

type packedAttachment struct {
	ID        string  `json:"id"`
	FileName  string  `json:"file_name"`
	Type      string  `json:"mime_type"`
	Size      int64   `json:"size"`
	CreatedAt string  `json:"created_at"`
	Path      *string `json:"path"`
	Omitted   bool    `json:"omitted_by_size_limit"`
}

type packedRecord struct {
	RecordType  string             `json:"record_type"`
	ID          string             `json:"id"`
	Fields      record.Values      `json:"fields"`
	Custom      record.Values      `json:"custom_fields"`
	Attachments []packedAttachment `json:"attachments"`
}

type packedSubject struct {
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

type packed struct {
	Format      string           `json:"format"`
	RequestID   string           `json:"request_id"`
	GeneratedAt string           `json:"generated_at"`
	Subject     packedSubject    `json:"subject"`
	Records     []packedRecord   `json:"records"`
	Sources     map[string][]any `json:"sources"`
	External    map[string]any   `json:"external"`
}

type archive struct {
	content bytes.Buffer
	writer  *zip.Writer
}

func newArchive() *archive {
	started := &archive{}
	started.writer = zip.NewWriter(&started.content)
	return started
}

func (a *archive) add(path string, content []byte) error {
	header := &zip.FileHeader{Name: path, Method: zip.Deflate}
	header.SetMode(0o600)
	entry, err := a.writer.CreateHeader(header)
	if err == nil {
		_, err = entry.Write(content)
	}
	return err
}

func (a *archive) addAttachments(ctx context.Context, attached []shownAttachment, sum *report) (map[change.Ref][]packedAttachment, error) {
	packed, archived := map[change.Ref][]packedAttachment{}, int64(0)
	for index := range attached {
		one := &attached[index]
		sum.Attachments++
		added := packedAttachment{ID: one.ID, FileName: one.FileName, Type: one.Type, Size: one.Size, CreatedAt: clock.Offset(one.CreatedAt.Time)}
		if added.Omitted = archived+one.Size > mostAttachments; !added.Omitted {
			content, err := one.file().Read(ctx)
			if err != nil {
				slog.WarnContext(ctx, "an attachment could not be read for a privacy export", "attachment_id", one.ID, "error", err)
			} else {
				path := packageFolder + "/" + one.ID + "-" + files.TidyName(one.FileName)
				if err := a.add(path, content); err != nil {
					return nil, err
				}
				archived += int64(len(content))
				sum.Files++
				added.Path = &path
			}
		}
		subject := change.Ref{Type: one.Record.RecordType, ID: one.Record.ID}
		packed[subject] = append(packed[subject], added)
	}
	return packed, nil
}

func packedValues(entity *record.Entity, inspected *records.Inspected) record.Values {
	values := inspected.Values
	if entity.ArchivedColumn != "" {
		values[entity.ArchivedColumn] = clock.OptionalExact(inspected.ArchivedAt)
	}
	if entity.DeletedColumn != "" {
		values[entity.DeletedColumn] = clock.OptionalExact(inspected.DeletedAt)
	}
	return values
}

func (s *stored) pack(ctx context.Context, attached map[change.Ref][]packedAttachment, sum *report) ([]packedRecord, error) {
	found := []packedRecord{}
	for _, subject := range s.Targets.records {
		entity, inspected, err := look(ctx, subject)
		if err != nil {
			return nil, err
		}
		if inspected == nil {
			sum.Skipped++
			continue
		}
		sum.Records++
		found = append(found, packedRecord{
			RecordType: subject.Type, ID: subject.ID, Fields: packedValues(entity, inspected), Custom: inspected.Custom,
			Attachments: append([]packedAttachment{}, attached[subject]...),
		})
	}
	return found, nil
}

func (s *stored) export(ctx context.Context) (*outcome, error) {
	sum, built := newReport(), newArchive()
	sources, err := available(ctx)
	if err != nil {
		return nil, err
	}
	document := packed{Format: packageFormat, RequestID: s.ID, Subject: packedSubject{string(s.SubjectKind), s.SubjectLabel}, Sources: map[string][]any{}}
	for _, source := range sources {
		snapshot, err := snapshotOf(ctx, source, &s.Targets)
		if err != nil {
			return nil, err
		}
		sum.SourceItems[source.Key] = len(snapshot.Data)
		document.Sources[source.Key] = append([]any{}, snapshot.Data...)
	}
	attached, err := attachmentsOf(ctx, s.Targets.records)
	if err != nil {
		return nil, err
	}
	packed, err := built.addAttachments(ctx, attached, sum)
	if err != nil {
		return nil, err
	}
	if document.Records, err = s.pack(ctx, packed, sum); err != nil {
		return nil, err
	}
	if document.External, err = s.runExternal(ctx, sum); err != nil {
		return nil, err
	}
	now := clock.Now()
	document.GeneratedAt = clock.Offset(now)
	var sorted any
	if err := payload.Convert(document, &sorted); err != nil {
		return nil, err
	}
	var data bytes.Buffer
	encoder := json.NewEncoder(&data)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(sorted); err != nil {
		return nil, err
	}
	if err := built.add(packageData, bytes.TrimSuffix(data.Bytes(), []byte("\n"))); err != nil {
		return nil, err
	}
	if err := built.writer.Close(); err != nil {
		return nil, err
	}
	file, err := files.Put(ctx, "dados-titular-"+now.Format("20060102-150405")+".zip", "application/zip", built.content.Bytes())
	return &outcome{report: sum, file: file}, err
}
