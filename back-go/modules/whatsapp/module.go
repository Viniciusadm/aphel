package whatsapp

import (
	"aphel/contracts/messaging"
	"aphel/module"
)

var Module = module.Module{
	Key:         messaging.WhatsApp,
	Name:        "WhatsApp",
	Description: "WhatsApp channel for the inbox through Meta's official Cloud API: messages, files, buttons, lists, approved templates and delivery status",
	Requires:    []string{"messaging"},
	Contracts:   []module.Contract{messaging.Contract},
	Extensions:  []any{newChannel()},
}
