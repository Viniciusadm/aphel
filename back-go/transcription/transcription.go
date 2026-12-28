package transcription

import (
	"context"
	"regexp"
	"strings"

	"aphel/contracts/ai"
	"aphel/fault"
	"aphel/files"
)

var languageCode = regexp.MustCompile(`^[a-z]{2}$`)

func Language(locale string) string {
	code, _, _ := strings.Cut(strings.ReplaceAll(locale, "_", "-"), "-")
	if code = strings.ToLower(strings.TrimSpace(code)); languageCode.MatchString(code) {
		return code
	}
	return ""
}

func Audible(kind string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(kind)), "audio/")
}

func Options() ai.Options { return ai.Options{Task: ai.TranscribeTask} }

func ReadFile(ctx context.Context, id string) (*ai.Audio, error) {
	file, err := files.Find(ctx, id)
	if err != nil {
		return nil, err
	}
	if file == nil {
		return nil, fault.New(fault.Validation, "", "the audio file does not exist")
	}
	content, err := file.Read(ctx)
	return &ai.Audio{Content: content, Type: file.Type, Name: file.Name}, err
}

func Transcribe(ctx context.Context, options ai.Options, audio ai.Audio) (string, error) {
	gateway, err := ai.FindGateway(ctx)
	if err != nil {
		return "", err
	}
	transcript, err := gateway.Transcribe(ctx, options, audio)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(transcript.Text), nil
}

func TranscribeFile(ctx context.Context, options ai.Options, id string) (string, error) {
	audio, err := ReadFile(ctx, id)
	if err != nil {
		return "", err
	}
	return Transcribe(ctx, options, *audio)
}
