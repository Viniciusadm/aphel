package organizations

import (
	"aphel/access"
	"aphel/change"
	"aphel/module"
)

const (
	Key    = "organizations"
	Record = "organizations.organization"

	Read    access.Permission = "organizations.read"
	Create  access.Permission = "organizations.create"
	Update  access.Permission = "organizations.update"
	Delete  access.Permission = "organizations.delete"
	Export  access.Permission = "organizations.export"
	Archive access.Permission = "organizations.archive"
)

var Contract = module.Contract{Name: Key, Version: "1.0.0", Keys: []module.ContractKey{
	{Key: Record, Kind: module.ReferenceKey, Description: "An organization record"},
}}

var Resource = change.PublicResource{Key: Record, Schema: "CompanyResponse"}
