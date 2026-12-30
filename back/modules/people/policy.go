package people

import "aphel/contracts/imports"

var importPolicy = imports.Policy{
	Excluded: []string{"created_by", "created_at", "updated_at", "last_contacted_at", "last_email_received_at", "last_email_sent_at", "interaction_count", "last_contacted_by"},
	Aliases: map[string][]string{
		"name":                {"nome completo", "full name", "contato", "nome do contato"},
		"first_name":          {"nome", "primeiro nome", "first name"},
		"last_name":           {"sobrenome", "ultimo nome", "last name"},
		"email":               {"e mail", "email", "mail", "endereco de e mail", "endereco de email", "correio eletronico"},
		"phone":               {"telefone", "fone", "tel", "telefone fixo", "phone"},
		"mobile":              {"celular", "cel", "whatsapp", "telefone celular", "mobile"},
		"job_title":           {"cargo", "funcao", "job title"},
		"company_id":          {"empresa", "companhia", "organizacao", "company", "razao social", "nome da empresa", "cliente"},
		"owner_id":            {"responsavel", "dono", "proprietario", "vendedor", "owner", "email do responsavel", "e mail do responsavel"},
		"address_street":      {"endereco", "logradouro", "rua", "avenida"},
		"address_number":      {"numero", "n", "no"},
		"address_complement":  {"complemento"},
		"address_district":    {"bairro"},
		"address_city":        {"cidade", "municipio"},
		"address_state":       {"estado", "uf"},
		"address_postal_code": {"cep", "codigo postal"},
		"address_country":     {"pais"},
		"source":              {"origem", "fonte", "canal"},
		"notes":               {"observacoes", "observacao", "obs", "notas", "comentarios"},
		"tax_id":              {"cpf", "documento", "cpf do contato"},
	},
}
