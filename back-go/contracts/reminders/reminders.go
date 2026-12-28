package reminders

import (
	"aphel/module"
)

const (
	KeyList   = "reminders.list"
	KeyCreate = "reminders.create"
	KeyDelete = "reminders.delete"
)

var Contract = module.Contract{Name: "reminders", Version: "1.0.0", Keys: []module.ContractKey{
	{Key: KeyList, Kind: module.OperationKey, Description: "Reminders of the acting user sorted by remind_at (needs a user actor): { status?, record_type?, record_id?, page?, per_page? } -> { data, total }"},
	{Key: KeyCreate, Kind: module.OperationKey, Description: "Create a reminder for the acting user (needs a user actor): { remind_at, note?, record_type?, record_id? }"},
	{Key: KeyDelete, Kind: module.OperationKey, Description: "Delete a reminder of the acting user (needs a user actor): { id }"},
}}
