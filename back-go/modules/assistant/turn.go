package assistant

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"aphel/access"
	"aphel/clock"
	"aphel/contracts/ai"
	"aphel/jobs"
	"aphel/module"
	"aphel/organization"
)

const (
	longestReply  = 3_500
	longestAudio  = 5
	confirmPrefix = "assistant:ok:"
	cancelPrefix  = "assistant:no:"
	audioMark     = "[audio]"
	usualLocale   = "pt-BR"
)

var (
	newCommands   = []string{"/novo", "/new", "/reset"}
	leaveCommands = []string{"/sair", "/logout", "/desvincular", "/unlink"}
	helpCommands  = []string{"/ajuda", "/help", "/start"}
)

type turn struct {
	*update
	service telegram
	phrases *phrases
	locale  string
	link    *link
}

func answerUpdate(ctx context.Context, job jobs.Reserved) error {
	var received any
	if err := job.Read(&received); err != nil {
		return nil
	}
	asked := readUpdate(mapIn(received))
	if asked == nil {
		return nil
	}
	ctx = access.With(ctx, access.System().ActingAs(actorKind, key))
	token, err := connectedToken(ctx)
	if err != nil || token == nil {
		return err
	}
	locale := usualLocale
	if profile, err := organization.Find(ctx); err == nil {
		locale = profile.Locale
	}
	return (&turn{update: asked, service: telegram{telegramAddress, *token}, phrases: phrasesIn(locale), locale: locale}).handle(ctx)
}

func (t *turn) say(ctx context.Context, body string) error {
	for _, part := range split(body, longestReply) {
		if err := t.service.send(ctx, t.chat, part); err != nil {
			return err
		}
	}
	return nil
}

func (t *turn) tell(ctx context.Context, body string) error {
	if err := addLine(ctx, t.link.ID, false, body, clock.Now()); err != nil {
		return err
	}
	return t.say(ctx, body)
}

func (t *turn) handle(ctx context.Context) (err error) {
	if t.pressed != nil {
		t.service.acknowledge(ctx, t.chat, t.pressed)
	}
	code, attempted := startCode(t.text)
	if code != "" {
		return t.connect(ctx, code)
	}
	if t.link, err = linkOfChat(ctx, t.chat); err != nil {
		return err
	}
	if t.link == nil {
		if attempted {
			return t.say(ctx, t.phrases.invalidCode)
		}
		return t.say(ctx, t.phrases.notLinked)
	}
	if handled, err := t.obey(ctx, commandIn(t.text)); handled || err != nil {
		return err
	}
	scope, err := t.personScope(ctx)
	if err != nil {
		return err
	}
	if scope == nil {
		return t.say(ctx, t.phrases.accessOff)
	}
	return t.attend(access.With(ctx, scope))
}

func (t *turn) connect(ctx context.Context, code string) error {
	now := clock.Now()
	user, err := takeCode(ctx, hashOf(code), now)
	if err != nil {
		return err
	}
	if user == nil {
		return t.say(ctx, t.phrases.invalidCode)
	}
	if err := saveLink(ctx, *user, t.chat, t.chatName, now); err != nil {
		return err
	}
	name, err := nameOf(ctx, *user)
	if err != nil {
		return err
	}
	return t.say(ctx, strings.ReplaceAll(t.phrases.welcome, "{name}", strings.TrimSpace(name)))
}

func (t *turn) obey(ctx context.Context, command string) (bool, error) {
	switch {
	case slices.Contains(newCommands, command):
		if err := cancelProposals(ctx, t.link.ID); err != nil {
			return true, err
		}
		if err := restartContext(ctx, t.link.ID, clock.Now()); err != nil {
			return true, err
		}
		return true, t.say(ctx, t.phrases.restarted)
	case slices.Contains(leaveCommands, command):
		if _, err := deleteLink(ctx, t.link.ID, t.link.User); err != nil {
			return true, err
		}
		return true, t.say(ctx, t.phrases.unlinked)
	case slices.Contains(helpCommands, command):
		return true, t.say(ctx, t.phrases.help)
	}
	return false, nil
}

func (t *turn) personScope(ctx context.Context) (*access.Scope, error) {
	app, err := module.From(ctx)
	if err != nil {
		return nil, err
	}
	scope, err := app.LoadScope(ctx, t.link.User)
	if err != nil || scope == nil || !scope.Has(use) {
		return nil, err
	}
	return scope, nil
}

func (t *turn) attend(ctx context.Context) error {
	tools, err := openToolbox(ctx, t.locale)
	if err != nil {
		return err
	}
	if t.pressed != nil {
		answer, err := t.decide(ctx, tools)
		if err != nil || answer == "" {
			return err
		}
		return t.tell(ctx, answer)
	}
	body := t.text
	if t.audio != nil {
		heard, refusal := t.hear(ctx)
		if refusal != "" {
			return t.say(ctx, refusal)
		}
		body = audioMark + " " + strings.TrimPrefix(body+"\n"+heard, "\n")
	}
	if body == "" {
		if transcribes(ctx) {
			return t.say(ctx, t.phrases.textOrAudioOnly)
		}
		return t.say(ctx, t.phrases.textOnly)
	}
	if err := cancelProposals(ctx, t.link.ID); err != nil {
		return err
	}
	if err := addLine(ctx, t.link.ID, true, body, clock.Now()); err != nil {
		return err
	}
	t.service.typing(ctx, t.chat)
	return t.converse(ctx, tools)
}

func transcribes(ctx context.Context) bool {
	models, err := ai.FindGateway(ctx)
	if err != nil {
		return false
	}
	routed, err := models.Routed(ctx, ai.TranscribeTask)
	return err == nil && routed
}

func (t *turn) hear(ctx context.Context) (heard, refusal string) {
	if !transcribes(ctx) {
		return "", t.phrases.textOnly
	}
	if t.audio.seconds > longestAudio*60 || t.audio.size > largestAudio {
		return "", strings.ReplaceAll(t.phrases.audioTooLong, "{minutes}", strconv.Itoa(longestAudio))
	}
	t.service.typing(ctx, t.chat)
	heard, err := t.transcribe(ctx)
	if err != nil {
		slog.WarnContext(ctx, "assistant could not transcribe a voice message", "error", err)
	}
	if heard == "" {
		return "", t.phrases.audioFailed
	}
	return heard, ""
}

func (t *turn) transcribe(ctx context.Context) (string, error) {
	content, err := t.service.download(ctx, t.audio.file)
	if err != nil {
		return "", err
	}
	models, err := ai.FindGateway(ctx)
	if err != nil {
		return "", err
	}
	transcript, err := models.Transcribe(ctx, ai.Options{Task: ai.TranscribeTask, Correlation: t.link.ID}, ai.Audio{
		Content: content, Type: t.audio.kind, Name: t.audio.name, Language: ai.SpokenLanguage(t.locale),
	})
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(transcript.Text), nil
}

func (t *turn) decide(ctx context.Context, tools *toolbox) (string, error) {
	status := pendingDone
	written, chosen := strings.CutPrefix(t.pressed.data, confirmPrefix)
	if !chosen {
		status = pendingCancelled
		if written, chosen = strings.CutPrefix(t.pressed.data, cancelPrefix); !chosen {
			return "", nil
		}
	}
	id, valid := clock.ParseID(written)
	if !valid {
		return t.phrases.expired, nil
	}
	made, err := settle(ctx, id, t.link.ID, status, clock.Now())
	switch {
	case err != nil:
		return "", err
	case made == nil:
		return t.phrases.expired, nil
	case status == pendingCancelled:
		return t.phrases.cancelled, nil
	}
	if err := tools.execute(ctx, made.tool, made.input); err != nil {
		slog.InfoContext(ctx, "assistant change refused", "tool", made.tool, "error", err)
		return strings.ReplaceAll(t.phrases.failed, "{error}", ai.Explain(err)), nil
	}
	return t.phrases.done, nil
}

func split(body string, most int) []string {
	var parts []string
	var current []rune
	for _, line := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		letters := []rune(strings.TrimSuffix(line, "\r"))
		if len(current) > 0 && len(current)+len(letters)+1 > most {
			parts, current = append(parts, string(current)), nil
		}
		if len(current) > 0 {
			current = append(current, '\n')
		}
		current = append(current, letters...)
		for len(current) > most {
			parts, current = append(parts, string(current[:most])), current[most:]
		}
	}
	if strings.TrimSpace(string(current)) != "" {
		parts = append(parts, string(current))
	}
	return parts
}
