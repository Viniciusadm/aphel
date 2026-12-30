package notifications

import (
	_ "embed"
	"strings"
	"text/template"

	"aphel/mail"
)

type letter struct {
	Language, Header, Color, Greeting, Subject, Action, Link string
	Lines                                                    []string
	Footer, Adjust, AdjustLabel, AdjustLink, Signature       string
}

//go:embed letter.html
var pageSource string

var page = template.Must(template.New("letter").Funcs(template.FuncMap{"escape": mail.Escape}).Parse(strings.ReplaceAll(pageSource, "\n", "")))

func (l letter) message(to string) (mail.Message, error) {
	var content strings.Builder
	if err := page.Execute(&content, l); err != nil {
		return mail.Message{}, err
	}
	var text strings.Builder
	text.WriteString(l.Greeting + "\n\n" + l.Subject + ".\n\n")
	for _, line := range l.Lines {
		text.WriteString(line + "\n")
	}
	text.WriteString("\n" + l.Action + ": " + l.Link + "\n\n" + l.Footer + " " + l.Adjust + " " + l.AdjustLink + "\n\n" + l.Signature + "\n")
	return mail.Message{To: to, Subject: l.Subject, HTML: content.String(), Text: text.String()}, nil
}
