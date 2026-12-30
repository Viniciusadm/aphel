package notifications

import (
	"context"
	"fmt"
	"strings"

	"aphel/contracts/notifications"
	"aphel/fault"
	"aphel/jobs"
	"aphel/mail"
	"aphel/module"
	"aphel/organization"
)

func render(ctx context.Context, content *notifications.Localized, locale mail.Locale) (string, *string, error) {
	switch {
	case content.RecordType != nil:
		title, err := recordTypeLabel(ctx, *content.RecordType, locale)
		return title, nil, err
	case content.DefaultReminder:
		return locale.Pick("Lembrete", "Reminder"), nil, nil
	case content.Digest != nil:
		title, body := renderDigest(content.Digest, locale)
		return title, &body, nil
	}
	return "", nil, nil
}

func recordTypeLabel(ctx context.Context, kind string, locale mail.Locale) (string, error) {
	if kind == "automation" {
		return locale.Pick("Automações", "Automations"), nil
	}
	return notifications.RecordTypeLabel(ctx, kind, locale)
}

func renderDigest(digest *notifications.Digest, locale mail.Locale) (string, string) {
	title := fmt.Sprintf(locale.Pick("%d tarefas para hoje", "%d tasks for today"), digest.Count)
	if digest.Count == 1 {
		title = locale.Pick("1 tarefa para hoje", "1 task for today")
	}
	lines := append([]string{}, digest.Lines...)
	if digest.More > 0 {
		lines = append(lines, fmt.Sprintf(locale.Pick("e mais %d", "and %d more"), digest.More))
	}
	return title, strings.Join(lines, "\n")
}

type wording struct {
	view   *notifications.View
	locale mail.Locale
	texts  []*notifications.Texts
}

type localized = func(*notifications.View, mail.Locale) (string, bool)

func (w *wording) contributed(pick func(*notifications.Texts) localized) (string, bool) {
	for _, texts := range w.texts {
		if declared := pick(texts); declared != nil {
			if text, ok := declared(w.view, w.locale); ok {
				return text, true
			}
		}
	}
	return "", false
}

func (w *wording) headline() string {
	actor := w.locale.Pick("Alguém", "Someone")
	if w.view.Actor != nil && strings.TrimSpace(w.view.Actor.Name) != "" {
		actor = w.view.Actor.Name
	}
	for _, texts := range w.texts {
		if texts.Headline != nil {
			if text, ok := texts.Headline(w.view, actor, w.locale); ok {
				return text
			}
		}
	}
	switch w.view.Kind {
	case notifications.DailyDigest:
		return w.locale.Pick("Resumo das suas tarefas de hoje", "Summary of your tasks for today")
	case notifications.AutomationMessage, notifications.AutomationEmail:
		return w.view.Title
	case notifications.AutomationSkipped:
		return w.locale.Pick("Uma automação foi interrompida pela proteção contra ciclos", "An automation was stopped by the loop protection")
	}
	if title := w.view.Text("title"); title != "" {
		return title
	}
	return w.locale.Pick("Nova notificação", "New notification")
}

func (w *wording) lines() []string {
	var lines []string
	automated := w.view.Kind == notifications.AutomationMessage || w.view.Kind == notifications.AutomationEmail
	if notice, ok := w.contributed(func(texts *notifications.Texts) localized { return texts.Notice }); ok {
		lines = append(lines, notice)
	} else if strings.TrimSpace(w.view.Title) != "" && !automated {
		lines = append(lines, w.view.Title)
	}
	if w.view.Body != nil {
		for line := range strings.SplitSeq(*w.view.Body, "\n") {
			if line = strings.TrimSpace(line); line != "" {
				lines = append(lines, line)
			}
		}
	}
	return lines
}

func (w *wording) action(brand mail.Brand) string {
	if label, ok := w.contributed(func(texts *notifications.Texts) localized { return texts.ActionLabel }); ok {
		return label
	}
	if w.view.Kind == notifications.DailyDigest {
		return w.locale.Pick("Ver minhas tarefas", "See my tasks")
	}
	return brand.Apply(w.locale.Pick("Abrir no {app}", "Open in {app}"))
}

func (w *wording) path() string {
	if w.view.Link != nil {
		return *w.view.Link
	}
	for _, texts := range w.texts {
		if texts.DefaultPath != nil {
			if path, ok := texts.DefaultPath(w.view); ok {
				return path
			}
		}
	}
	switch w.view.Kind {
	case notifications.DailyDigest:
		return "/tasks"
	case notifications.AutomationSkipped:
		return "/settings/automations"
	}
	return "/"
}

func writeLetter(ctx context.Context, recipient *notifications.Recipient, view *notifications.View) (mail.Message, error) {
	brand, err := mail.BrandOf(ctx)
	if err != nil {
		return mail.Message{}, err
	}
	settings, err := organization.Configuration(ctx)
	if err != nil {
		return mail.Message{}, err
	}
	texts, err := module.Extensions[*notifications.Texts](ctx)
	if err != nil {
		return mail.Message{}, err
	}
	words := &wording{view, mail.LocaleOf(recipient.Locale), texts}
	locale := words.locale
	return letter{
		Language: locale.Tag(), Header: brand.Header(), Color: brand.Color, Greeting: locale.Greeting(recipient.Name),
		Subject: words.headline(), Lines: words.lines(), Action: words.action(brand), Link: settings.AppLink(words.path()),
		Footer: locale.Pick("Você recebe este e-mail pelas suas preferências de notificação.", "You receive this email because of your notification preferences."),
		Adjust: locale.Pick("Ajuste em:", "Change them at:"), AdjustLabel: locale.Pick("Ajustar preferências", "Change preferences"),
		AdjustLink: settings.AppLink("/settings/notifications"), Signature: brand.Signature(locale),
	}.message(recipient.Email)
}

func deliverEmail(ctx context.Context, job jobs.Reserved) error {
	found, err := jobNotification(ctx, job)
	if err != nil || found == nil || found.emailedAt != nil {
		return err
	}
	recipient, err := findRecipient(ctx, found.userID)
	if err != nil || recipient == nil {
		return err
	}
	message, err := writeLetter(ctx, recipient, &found.View)
	if err != nil {
		return err
	}
	if err := mail.Send(ctx, message); err != nil {
		if fault.Is(err, mail.CodeNotConfigured) {
			return nil
		}
		return err
	}
	return markEmailed(ctx, found.ID)
}
