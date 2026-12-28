package identity

import (
	"time"

	"aphel/mail"
)

const (
	verifyPath = "/verify-email"
	resetPath  = "/reset-password"
	acceptPath = "/accept-invitation"

	securityPath = "/settings/security"
)

var saoPaulo = zone("America/Sao_Paulo")

func zone(name string) *time.Location {
	found, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return found
}

func verificationLetter(to User, link string, locale mail.Locale) mail.Letter {
	return mail.Letter{
		Name:    to.DisplayName,
		Subject: locale.Pick("Confirme seu e-mail no {app}", "Confirm your email on {app}"),
		Paragraphs: []string{
			locale.Pick("Falta pouco para começar a usar o {app}.", "You are almost ready to start using {app}."),
			locale.Pick("Confirme que este endereço de e-mail é seu clicando no botão abaixo. O link vale por 48 horas.",
				"Confirm that this email address is yours by clicking the button below. The link is valid for 48 hours."),
		},
		Action: locale.Pick("Confirmar e-mail", "Confirm email"),
		Link:   link,
		Footer: locale.Pick("Se você não criou uma conta no {app}, ignore esta mensagem.", "If you did not create an account on {app}, ignore this message."),
	}
}

func resetLetter(to User, link string, locale mail.Locale) mail.Letter {
	return mail.Letter{
		Name:    to.DisplayName,
		Subject: locale.Pick("Redefinição de senha do {app}", "Reset your {app} password"),
		Paragraphs: []string{
			locale.Pick("Recebemos um pedido para redefinir a senha da sua conta.", "We received a request to reset the password of your account."),
			locale.Pick("Clique no botão abaixo para escolher uma nova senha. O link vale por 1 hora e só pode ser usado uma vez.",
				"Click the button below to choose a new password. The link is valid for 1 hour and can be used only once."),
		},
		Action: locale.Pick("Redefinir senha", "Reset password"),
		Link:   link,
		Footer: locale.Pick("Se você não pediu a redefinição, ignore esta mensagem; sua senha continua a mesma.",
			"If you did not ask for a reset, ignore this message; your password stays the same."),
	}
}

func invitationLetter(inviter, organization, link string, locale mail.Locale) mail.Letter {
	return mail.Letter{
		Subject: locale.Pick("Convite para "+organization+" no {app}", "Invitation to "+organization+" on {app}"),
		Paragraphs: []string{
			locale.Pick(inviter+" convidou você para participar de "+organization+" no {app}.", inviter+" invited you to join "+organization+" on {app}."),
			locale.Pick("Clique no botão abaixo para aceitar o convite. O link vale por 7 dias.", "Click the button below to accept the invitation. The link is valid for 7 days."),
		},
		Action: locale.Pick("Aceitar convite", "Accept invitation"),
		Link:   link,
		Footer: locale.Pick("Se você não esperava este convite, ignore esta mensagem.", "If you were not expecting this invitation, ignore this message."),
	}
}

type noticeText struct{ subject, opening, closing [2]string }

var noticeTexts = map[string]noticeText{
	newDeviceNotice: {
		subject: [2]string{"Novo acesso à sua conta do {app}", "New sign-in to your {app} account"},
		opening: [2]string{"Sua conta do {app} foi acessada a partir de um dispositivo ou rede que não reconhecemos.",
			"Your {app} account was accessed from a device or network we do not recognize."},
		closing: [2]string{"Se foi você, nada precisa ser feito. Se não reconhece este acesso, troque sua senha e encerre as sessões que não são suas.",
			"If it was you, there is nothing to do. If you do not recognize this sign-in, change your password and end the sessions that are not yours."},
	},
	passwordChanged: {
		subject: [2]string{"Sua senha do {app} foi alterada", "Your {app} password was changed"},
		opening: [2]string{"A senha da sua conta do {app} acabou de ser alterada.", "The password of your {app} account was just changed."},
		closing: [2]string{"Se foi você, nada precisa ser feito. Se não reconhece esta alteração, redefina sua senha imediatamente pela opção \"Esqueci minha senha\" e fale com o administrador da sua organização.",
			"If it was you, there is nothing to do. If you do not recognize this change, reset your password right away with \"Forgot my password\" and notify the administrator of your organization."},
	},
	emailChanged: {
		subject: [2]string{"O e-mail da sua conta do {app} foi alterado", "The email of your {app} account was changed"},
		opening: [2]string{"O e-mail da sua conta do {app} foi trocado para {email} por um administrador da sua organização. A partir de agora, use esse endereço para entrar.",
			"The email of your {app} account was changed to {email} by an administrator of your organization. From now on, sign in with that address."},
		closing: [2]string{"Se você não pediu essa troca, fale com o administrador da sua organização imediatamente.",
			"If you did not ask for this change, notify the administrator of your organization right away."},
	},
	twoFactorEnabled: {
		subject: [2]string{"Verificação em duas etapas ativada no {app}", "Two-step verification turned on in {app}"},
		opening: [2]string{"A verificação em duas etapas foi ativada na sua conta do {app}. A partir de agora, além da senha, será pedido um código do seu aplicativo autenticador.",
			"Two-step verification was turned on for your {app} account. From now on, besides the password, you will be asked for a code from your authenticator app."},
		closing: [2]string{"Se não foi você, troque sua senha e encerre as sessões que não são suas.",
			"If it was not you, change your password and end the sessions that are not yours."},
	},
	twoFactorDisabled: {
		subject: [2]string{"Verificação em duas etapas desativada no {app}", "Two-step verification turned off in {app}"},
		opening: [2]string{"A verificação em duas etapas foi desativada na sua conta do {app}. O acesso agora pede apenas a senha.",
			"Two-step verification was turned off for your {app} account. Signing in now asks only for the password."},
		closing: [2]string{"Se não foi você, troque sua senha, encerre as sessões que não são suas e ative a verificação em duas etapas de novo.",
			"If it was not you, change your password, end the sessions that are not yours and turn two-step verification on again."},
	},
}
