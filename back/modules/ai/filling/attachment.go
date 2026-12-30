package filling

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"aphel/change"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/files"
)

const (
	codeNotAttached = "ai_fields_file_not_attached"
	codeUnsupported = "ai_fields_file_unsupported"
	mostFiles       = 5
	largestFile     = 10 << 20
)

func notAttached() error {
	return fault.New(fault.NotFound, codeNotAttached, "the file is not attached to this record")
}

func fileIDs(written []string) ([]string, error) {
	if len(written) > mostFiles {
		return nil, fault.New(fault.Validation, codeUnsupported, fmt.Sprintf("send at most %d files", mostFiles))
	}
	ids := make([]string, len(written))
	for index, id := range written {
		known, valid := clock.ParseID(strings.TrimSpace(id))
		if !valid {
			return nil, notAttached()
		}
		ids[index] = known
	}
	return ids, nil
}

func readFiles(ctx context.Context, subject change.Ref, ids []string) (contents []ai.Content, names []string, err error) {
	if _, err := fileIDs(ids); err != nil {
		return nil, nil, err
	}
	for _, id := range ids {
		if attached, err := files.AttachedRecords(ctx, id); err != nil || !slices.Contains(attached, subject) {
			return nil, nil, notAttached()
		}
		file, err := files.Readable(ctx, id)
		if err != nil {
			return nil, nil, err
		}
		kind, _, _ := strings.Cut(file.Type, ";")
		if kind = strings.ToLower(strings.TrimSpace(kind)); !slices.Contains(ai.FileTypes, kind) {
			return nil, nil, fault.New(fault.Validation, codeUnsupported, file.Name+" cannot be read by the AI; use PDF, PNG, JPEG, WebP or GIF")
		}
		if file.Size > largestFile {
			return nil, nil, fault.New(fault.Validation, codeUnsupported, file.Name+" is larger than 10 MB")
		}
		content, err := file.Read(ctx)
		if err != nil {
			return nil, nil, err
		}
		contents, names = append(contents, ai.FileContent(kind, &file.Name, content)), append(names, file.Name)
	}
	return contents, names, nil
}
