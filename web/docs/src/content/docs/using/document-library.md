---
title: Document library
description: Keep each company's and person's documents by type, recognized from their text or file name, with versions, validity and a queue for what needs a person.
sidebar:
  order: 10
---

The `document_library` module keeps the documents of each record (usually a company or a person) by **type**: tax clearance certificates, articles of association and their amendments, monthly payroll and tax slips. A file that arrives is recognized, matched to its owner, given a standard name and a validity, and the previous version is kept in the history. What cannot be recognized waits for a person in **Documentos pendentes**.

## The Documents tab

Records of a kind that has document types (for example companies) get a **Documentos** tab. It lists the types by group and, for each one, the document kept, its status (**Válido**, **Vencido**) and its dates; **Nenhum guardado** shows what is missing. Earlier versions open under the version count. Opening a document is recorded with who opened it.

**Enviar documento** uploads a file to the record. Leave the type on **Reconhecer pelo conteúdo** and the library reads it; choose a type, or open **Informar dados manualmente** to give the issue date, validity, month or number, when the file does not carry them (a scanned image, for example). A file uploaded on the record is always kept for that record, even if it is older than the current one.

## How a file is recognized

1. **Type.** The text of the PDF is read and compared with the rules of each active type, in order. Every required rule must appear in the text and, when the type has optional rules, at least one of them. Accents, case and hyphens do not matter. A rule can look anywhere, only in the first lines (header) or on a given line. When no rule matches, or the PDF has no text, the file name is tried: `type_IDENTIFIER.pdf`, such as `licensing_11222333000181.pdf`, `payroll_082026_11222333000181.pdf` or `contract_amendment_05_11222333000181.pdf`.
2. **Owner.** In this order: the record the file was uploaded on; the folder it came from (see **Company from the folder** in [Settings](#settings)); the CNPJ or CPF in the text (checked with its check digits; for types marked **Achar a empresa pela raiz do CNPJ**, the root goes to the headquarters); the identifier in the file name. Which identifiers exist, how month names and issue dates are written comes from plugins: documents of a country need an identity plugin for that country.
3. **Details.** The issue date, validity, month (competência), year and number are read with the type's patterns. When a type has no issue date pattern, the usual phrases of Brazilian certificates are tried ("emitida em", "expedição", "gerado em"…) and then the first date in the text.
4. **Validity.** **Lida do documento** uses the validity found in the text, or the issue date plus the days when it is missing; **Dias fixos** always adds the days to the issue date; **Sem validade** never expires.
5. **Name.** The type's file name pattern is filled in: `{DDMMAA}` validity (or issue) date, `{MMAAAA}` month, `{AAAA}` year, `{XX}` number with two digits, `{TAL}` number as written. The original extension is added when the pattern has none.

## Versions

Each type says how a new document relates to those already kept:

| Versions | A new document |
| --- | --- |
| O novo substitui o anterior | Replaces the current one (articles of association, tax clearance). |
| Um por número | Replaces only the one with the same number (amendment 04, installment plan PERT). |
| Um por competência | Replaces only the one of the same month (the August INSS slip). |

The replaced document stays in the history. The same content is never kept twice: sending it again answers with the document already kept. A file older than the current one (by issue date) goes to the pending list instead of replacing it, unless it was uploaded on the record.

## Pending documents

**Documentos pendentes** (needs `document_library.manage`) lists the files that need a person, with the reason:

| Reason | What to do |
| --- | --- |
| Tipo não reconhecido | No rule matched and the file name says nothing. Choose the type and the owner, and consider adding a rule to the type. |
| Empresa ou pessoa não encontrada | The type is known but the CNPJ, CPF or folder code matches no record. Choose the owner, or add the identifier to the record. |
| Faltam dados | The name needs a date, month or number that could not be read. Fill it in. |
| Mais antigo que o guardado | A newer version is kept. Keep it only if it is really the right document. |

Each entry shows the text read from the file, which is what the rules see. After changing types or rules, **Ler de novo com as regras atuais** reads every pending file again and keeps the ones that can now be placed.

**Guardar** opens the file's details, already filled with what was read, to confirm the type and the owner. **Descartar** leaves the file out of the library. The same file never creates two pending entries.

## Expiry

Every night the documents whose validity has passed become **Vencido** (`document.expired` event). The validity is a date field of the document, so an automation with the trigger **Data do registro** can warn the person responsible some days before, and reports can list what expires this month.

## Settings

**Configurações › Organização › Tipos de documento** (needs `document_library.manage`):

- **Types**: name, group, the kinds of record they are kept for, file name pattern, validity, versions, recognition rules and the patterns that read the details (regular expressions; the first group in parentheses is the value). **Testar com um PDF** shows what the type would do with a sample file (whether the rules match, the owner, the dates and the name) without keeping anything. A type with documents cannot be deleted; deactivate it instead.
- **Company from the folder**: for files from a [local connector](/_aphel/docs/admin/connectors/), the part of the folder path that identifies the owner and the record field that holds it. For example `(?:^|/)(?<value>\d{6})/` takes `000822` from `XML/000822/Importados/2026-08/nota.pdf`, and `(?:^|/)[^/]* - (?<value>\d+)(?:/|$)` takes `822` from `EMPRESAS/PADARIA CENTRAL - 822/`. Numbers match with or without leading zeros.

Types and folder rules travel in configuration packages (section `document_types`). The accounting firm plugin pack brings the federal and national types (certificates, including CNJ, CGU and TCU, company documents, payroll and federal tax slips); certificates of a state, layouts of an office's own reports and folder rules belong in that office's own pack. A package with folder rules replaces the whole list. Check the recognition rules of a type against a real file with **Testar com um PDF** before relying on it.

## Receiving files from folders

Point a watched folder of a [local connector](/_aphel/docs/admin/connectors/) at **Biblioteca de documentos**. Every new or changed file in it goes through the recognition above; the connector's file log shows **Aceito** with the name it was kept as, or **Pendente** with the reason.

## Permissions

| Permission | Allows |
| --- | --- |
| `document_library.read` | See the Documents tab of records the person can read, and open the documents. |
| `document_library.upload` | Upload documents to records the person can edit, and edit a document's validity, dates and notes. |
| `document_library.manage` | Manage types and folder rules, and handle pending documents. |

## Expected documents and situation

Mark a document type as **expected** when every record of its kinds should have one, and set how many days before expiry it should warn (30 by default). **Documentos obrigatórios** lists the records you can read against the expected types: missing, expired, 5 days or less, 15 days or less, expiring or up to date. The list can be narrowed to the records with something missing, expired or expiring.

When only some records need a type, choose in **Acompanhar em quais registros** a multiple choice field of the record (or a checkbox). With a multiple choice field, the type is tracked only on records where the option whose value is the type's key is chosen; with a checkbox, on records where it is checked. On other records the type is not warned about, not reported missing and not shown as a gap in **Documentos obrigatórios**, though documents already kept still appear. Plugins that fetch documents by themselves follow the same choice. A company field **Certidões acompanhadas** with one option per certificate type lets the office pick, company by company, which certificates it follows.

The daily check publishes `document.expiring` once when a document enters the warning window, `document.expired` when its validity passes and `document.missing` once for each record that lacks an expected type. All three are automation triggers, and documents are records automations can act on.

A different file with the same issue date as the one kept goes to the pending queue instead of replacing it.

## Customer area

A type can be limited to roles of the customer area, such as payroll only for the payroll role; the customer administrator always sees everything. Asking for a document that already has an open ticket returns that ticket. Each type says, under **Pedidos da área do cliente**, which user field of the record holds the person the ticket goes to (the record owner when the field is empty or none is chosen) and which service of the catalog the ticket gets, which also sets its team. The accounting firm blueprint uses the **Responsável no escritório** field.

## Downloads

**Downloads de documentos** (needs `document_library.manage`) lists who downloaded each document, in the app or in the customer area, when and from which IP address, filtered by company, person and period.
