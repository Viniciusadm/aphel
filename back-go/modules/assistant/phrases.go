package assistant

import "strings"

type phrases struct {
	welcome         string
	invalidCode     string
	notLinked       string
	accessOff       string
	unlinked        string
	restarted       string
	help            string
	confirm         string
	cancel          string
	cancelled       string
	expired         string
	done            string
	failed          string
	unavailable     string
	busy            string
	yes             string
	no              string
	empty           string
	changeRecord    string
	runTool         string
	askConfirmation string
	textOnly        string
	textOrAudioOnly string
	audioFailed     string
	audioTooLong    string
}

var portuguese = &phrases{
	welcome:         "Pronto, {name}. Pode perguntar ou pedir alterações nos dados do Aphel. Envie /ajuda para ver como funciona.",
	invalidCode:     "Esse código não vale mais. Gere outro em Minha conta → Assistente e abra o link de novo.",
	notLinked:       "Esta conta ainda não está ligada a ninguém no Aphel. Para usar, abra o Aphel em Minha conta → Assistente e toque em Vincular Telegram.",
	accessOff:       "Seu acesso ao assistente está desligado. Peça ao administrador do Aphel.",
	unlinked:        "Esta conta foi desligada do seu usuário no Aphel.",
	restarted:       "Certo, começando do zero.",
	help:            "Pergunte em português, como faria a um colega: \"qual a data base da Padaria Central?\" ou \"marca vale-transporte na Padaria Central\". Eu só vejo e altero o que você pode ver e alterar no Aphel, e sempre peço confirmação antes de gravar.\n\n/novo começa uma conversa nova\n/sair desliga esta conta do seu usuário",
	confirm:         "Confirmar",
	cancel:          "Cancelar",
	cancelled:       "Cancelado, nada foi alterado.",
	expired:         "Essa confirmação venceu. Peça de novo se ainda quiser a alteração.",
	done:            "Feito.",
	failed:          "Não deu para gravar: {error}",
	unavailable:     "Não consegui responder agora ({error}). Tente de novo em instantes.",
	busy:            "Precisei de passos demais para responder. Tente perguntar de um jeito mais direto.",
	yes:             "Sim",
	no:              "Não",
	empty:           "vazio",
	changeRecord:    "Alterar {record}:",
	runTool:         "Executar \"{tool}\":",
	askConfirmation: "Confirma?",
	textOnly:        "Por enquanto eu só entendo mensagens de texto.",
	textOrAudioOnly: "Eu entendo mensagens de texto e de áudio.",
	audioFailed:     "Não consegui entender o áudio. Tente de novo ou escreva a mensagem.",
	audioTooLong:    "Esse áudio é longo demais. Mande um de até {minutes} minutos ou escreva a mensagem.",
}

var english = &phrases{
	welcome:         "All set, {name}. Ask questions or ask for changes to Aphel data. Send /help to see how it works.",
	invalidCode:     "That code is no longer valid. Create another one in My account → Assistant and open the link again.",
	notLinked:       "This account is not linked to anyone in Aphel yet. To use it, open Aphel in My account → Assistant and choose Link Telegram.",
	accessOff:       "Your access to the assistant is turned off. Ask your Aphel administrator.",
	unlinked:        "This account was unlinked from your Aphel user.",
	restarted:       "Sure, starting over.",
	help:            "Ask the way you would ask a colleague: \"what is Acme's base month?\" or \"mark transport voucher on Acme\". I only see and change what you can see and change in Aphel, and I always ask before saving.\n\n/new starts a new conversation\n/logout unlinks this account from your user",
	confirm:         "Confirm",
	cancel:          "Cancel",
	cancelled:       "Cancelled, nothing changed.",
	expired:         "That confirmation expired. Ask again if you still want the change.",
	done:            "Done.",
	failed:          "Could not save: {error}",
	unavailable:     "I could not answer right now ({error}). Try again in a moment.",
	busy:            "That took too many steps. Try asking more directly.",
	yes:             "Yes",
	no:              "No",
	empty:           "empty",
	changeRecord:    "Change {record}:",
	runTool:         "Run \"{tool}\":",
	askConfirmation: "Confirm?",
	textOnly:        "For now I only understand text messages.",
	textOrAudioOnly: "I understand text and voice messages.",
	audioFailed:     "I could not understand the audio. Try again or type the message.",
	audioTooLong:    "That audio is too long. Send one of up to {minutes} minutes or type the message.",
}

func phrasesIn(locale string) *phrases {
	if strings.HasPrefix(locale, "en") {
		return english
	}
	return portuguese
}
