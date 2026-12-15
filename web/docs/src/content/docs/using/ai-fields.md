---
title: AI fields and review
description: Fields the AI fills from what people wrote, the confidence threshold, the review queue, accepting and dismissing values, and correction examples that teach the AI.
sidebar:
  order: 9.1
---

With the `ai` module, the AI fills some fields of a record from what people wrote: the subject and description, or the message that opened the record. On a ticket it picks the service, the priority and the team, and finds the requester and the company by a document number, email or phone written in the text. Each value comes with a confidence. Above the field's minimum confidence the value is saved; below it, the value waits in **Revisão da IA** for a person. For how this fits with the copilot, the agents and the knowledge base, see [AI in Aphel](/_aphel/docs/using/ai-overview/).

The AI does not learn by itself. When someone corrects a value the AI filled, the correction becomes an example. Once a reviewer approves it, the AI sees it in the next classifications.

## Availability

| Area | Module | Permission |
| --- | --- | --- |
| **Campos preenchidos pela IA** block in the record's **IA** tab, accept and dismiss | `ai` | edit access to the record |
| **Revisão da IA** queue and correction examples | `ai` | `ai_fields.review` for examples |
| **Integrações › Inteligência artificial › Classificação** | `ai` | `ai_fields.manage` |

The AI needs a model for its tasks in **Integrações › Inteligência artificial › Conexão**. Without one, records are created normally and nothing is filled.

## What the AI fills on tickets

The `tickets` module suggests five fields. They show in **Integrações › Inteligência artificial › Classificação** as **Sugerido pelo módulo**.

| Field | How to fill | Minimum confidence | What the AI looks at |
| --- | --- | --- | --- |
| Service | Classificar | 75% | The description and **Instruções para a IA** of each service |
| Priority | Classificar | 70% | Urgency in the text: urgent only when work is stopped or something is due today |
| Team | Classificar | 75% | The team responsible for the chosen service, or the team whose name fits best |
| Requester | Achar pessoa ou empresa | 90% | A personal document number (CPF), email or phone in the text |
| Company | Achar pessoa ou empresa | 90% | A company document number (CNPJ) in the text |

The options of a **Classificar** field come from the records it points to, not from a fixed list. To make the AI pick a service better, improve the service itself: its **Descrição** and **Instruções para a IA** in the service catalog.

The AI runs in the background right after the record is created, so the values show up a few seconds later. The AI only fills empty fields: what a person or the form already filled stays as it is.

## On the record

Open the record's **IA** tab. The **Campos preenchidos pela IA** block sits below the copilot and appears once the AI worked on a field of the record; people without access to the copilot still see it.

**Preencher campos vazios com IA** asks the AI to fill the empty fields now. When the record has PDF or image attachments, a dialog lets you check up to 5 of them for the AI to read along with the text, such as the documents of an admission. Reading files needs a model with the **Arquivos** capability routed to the task (Claude and GPT-4o mini have it in the ready-made providers); plugins and automations send the same files with `file_ids` in the `ai_fields.fill` operation. The file contents are not kept in the AI call log, only their size.

The block lists each value the AI worked on, with its state and confidence:

| State | Meaning |
| --- | --- |
| Preenchido | Confidence was above the minimum; the value was saved. |
| Para revisar | Confidence was below the minimum; the value was not saved and waits for a person. |
| Aceito | Someone accepted the suggestion; the value was saved. |
| Corrigido | Someone changed a value the AI had filled. |
| Dispensado | Someone discarded the suggestion. |
| Não encontrado | The AI found no value in the text (for example, no document number). |
| Substituído | A newer run replaced this one. |

- **Aceitar** saves a suggested value on the record.
- **Dispensar** discards the suggestion and leaves the field as it is.
- **Preencher campos vazios com IA** runs the AI again for the empty fields, for example after the requester sent more details.

Changes made by the AI appear in the record history with the AI as the author and a note with the model, the confidence and the reason.

## The review queue

Open **Revisão da IA** in the main menu. Besides the tabs of other modules (agent actions waiting for approval, requests without a contact, messages sorted out by triage), it has two tabs for the AI fields. The menu shows how many items need someone: agent actions for you, requests without a contact and uncertain values.

### Valores incertos

Values the AI was not sure about, grouped by record: one card per record with its title, **O que a IA leu** (the text the AI used, with **Ver tudo** for long texts) and one line per uncertain field. Each line shows what the AI suggests, **Por quê** (its reason) and how sure it was against the level it needs to fill the field on its own. Then:

- **Usar "…"** puts the suggestion on the record.
- **Escolher outro** opens the field right there; saving puts the right value on the record and the correction teaches the AI (it shows up in **Correções**).
- **Ignorar** leaves the field as it is.

When the AI found no value, the field opens already. **Abrir registro** opens the whole record. The list only shows records you can see. Values that another screen already reviews, such as the category of received messages in the triage tabs, are not listed here.

A good routine: whoever triages the queue opens it a few times a day, uses what is right and chooses the right value for the rest.

### Correções

When someone changes a value the AI filled, the correction shows up here as **Pendentes**. Corrections made in the triage tabs arrive here too, already approved. Each example shows the **Texto analisado**, what **A IA escolheu** and the **Valor certo**.

1. Read the text and check the correction makes sense. A correction made by mistake teaches the AI the wrong thing.
2. Optionally write an **Orientação para a IA**: the rule behind the correction, for example *"segunda via sempre é Financeiro"*. Select **Salvar orientação**.
3. Select **Aprovar** or **Rejeitar**.

Approved examples move to **Aprovados** and go into the next classifications of that field: the AI receives the examples most similar to the new text, with their guidance. Rejected examples move to **Rejeitados** and are never used. Each change creates a new version of the example; if someone else changed it while you were reviewing, the list refreshes and you review it again.

Only corrections of values the AI chose become examples. Filling an empty field by hand does not.

## Settings: Classificação

**Integrações › Inteligência artificial › Classificação** lists every field the AI fills, marked **Sugerido pelo módulo**, **Ajustado** or **Desligado**, with its minimum confidence.

To change a field or add a new one (**Novo campo**):

1. Choose the **Tipo de registro** and the **Campo**.
2. Choose **Como preencher**:
   - **Classificar**: pick one option of a list field or one record of a reference field (service, team).
   - **Copiar do texto**: copy a value written in the text, such as a contract number or a date.
   - **Achar pessoa ou empresa**: find a person or company by document number, email or phone.
3. Write the **Instruções para a IA**. They go to the AI with the field's options and the approved examples.
4. Set the **Confiança mínima (%)**, from 0 to 100. Below it the value is not saved and goes to review. Higher means fewer mistakes and more work in the queue.
5. Turn **Ligado** on or off, and select **Salvar**.

**Voltar ao padrão** undoes your changes to a field suggested by a module. **Remover** deletes a field you added.
