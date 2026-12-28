package site

import "aphel/module"

type Invitation struct {
	Email    string  `json:"email"`
	Name     string  `json:"name"`
	PersonID *string `json:"person_id"`
	Title    *string `json:"title"`
	Message  *string `json:"message"`
}

type Invited struct {
	CustomerID string `json:"customer_id"`
	Email      string `json:"email"`
	Sent       bool   `json:"sent"`
}

var InviteCustomer = module.Operation[Invitation, Invited]{Key: "site.customers.invite"}
