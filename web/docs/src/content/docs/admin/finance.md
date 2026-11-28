---
title: Finance
description: Receivables and payables of companies and people, partial payments, recurring monthly billing from company fields, overdue notices, totals per month and the company's charges in the customer area.
sidebar:
  order: 12
---

The `finance` module keeps what the organization has to receive and to pay. **Financeiro** in the menu shows the totals of the year by due date (receivable, received, overdue, payable, paid) and the entries, with the presets **A receber**, **Atrasados**, **A pagar**, **Pagos** and **Todos**; every list has the usual filters, views and export.

## Entries

A **Lançamento financeiro** has a description, its direction (receivable or payable), who it is with (a company, a person, or a supplier typed in **Fornecedor ou outro**), the amount, the due date and, optionally, the month it refers to, a category, an account and a document number. Its status is kept by Aphel:

| Status | When |
| --- | --- |
| Em aberto | Created, nothing paid |
| Pago em parte | Some payments, not the whole amount |
| Pago | The amount is settled; **Pago em** is the date of the last payment |
| Cancelado | Cancelled without payments |

**Atrasado** marks entries past their due date and not paid. Every day at 6:30 the module marks the new ones and publishes `finance_entry.overdue`; automations use it as the trigger **Lançamento financeiro atrasado**, on the company or person of the entry, for example to email or message the client.

On an entry, **Registrar pagamento** records a full or partial payment (amount, date, method and a note). A payment that passes the open balance is refused. The **Pagamentos** section lists them, and each can be reversed. An entry can be cancelled only while it has no payments. Payments publish `finance_entry.payment_received` and, when settled, `finance_entry.paid` (triggers **Pagamento registrado** and **Lançamento financeiro pago**).

Recording and cancelling need `finance.manage` (administrators); seeing needs `finance.read` (administrators and managers). Plugins record payments with the operation `finance.record_payment`.

## Recurring billing

Settings, **Cobranças recorrentes** creates monthly receivables for every company that has an amount in a field: by default **Honorários mensais** (`honorarios`) with the due day of **Dia de vencimento dos honorários** (`dia_vencimento`), the fields of the accounting firm package. Each one is created a few days before its due date (10 by default), once per company and month, with the plan's category and account. Changing the company's fee changes the next months.

**Contas financeiras** and **Categorias financeiras** are in Settings too.

## Bank slips and Pix

Charges are made by billing plugins that contribute to `finance.payment_provider`. With one installed, **Gerar cobrança** on an open receivable asks the plugin for a bank slip or Pix (`op` = `create_charge`, with the entry, the amount, the due date and the payer), and keeps the link and the code on the entry. The plugin reports the payment with the `finance.charge_paid` operation (`{ reference, amount, paid_on?, method?, event_id? }`), which only the plugin of that provider may call and which ignores a repeated `event_id`.

## Service invoices

With the `fiscal_emissor` plugin, the fee of a receivable becomes an NFS-e issued by the firm to the entry's company: on the entry (**Nota fiscal**) or automatically when the recurring charge is created or paid. See [Invoices (Emissor)](/_aphel/docs/admin/integrations/#invoices-emissor).

## Customer area

The **Financeiro** section of the [customer area](/_aphel/docs/admin/customer-area/) (role `financeiro`, or `admin`) lists the company's receivables of the last twelve months and those still open, with the payment link and the copy-and-paste code when there is a charge.
