---
title: Knowledge base
description: Internal articles written by teams, drafts and publication, versions, search by words or by meaning, and how the AI uses published articles.
sidebar:
  order: 9.2
---

The **Base de conhecimento** (`knowledge` module) holds the procedures and answers the team uses every day: how to issue a duplicate invoice, what to check before resetting a password, which documents a request needs. People search it while handling a ticket, and the AI copilot and the bots consult it to suggest answers.

## Availability

| Action | Permission |
| --- | --- |
| Read and search articles | `knowledge.article.read` |
| Create articles | `knowledge.article.create` |
| Edit drafts | `knowledge.article.update`, and being in the article's responsible team |
| Publish and withdraw | `knowledge.publish` |

Open **Base de conhecimento** in the main menu, or press `g` then `b`.

## Search

Type the question in **Buscar na base** the way you would ask a colleague, for example *"como emitir a segunda via"*. The results show each article's title and the passage that answers best.

The search first looks **by meaning**: it finds articles that talk about the same thing even with other words (*"boleto atrasado"* finds an article titled *"Segunda via de cobrança"*). When search by meaning is not available or finds nothing, it falls back to **search by words**: articles that contain every word of the question, or, when none does, the articles that contain the most words of four letters or more. The label above the results says which one was used: **Busca por significado** or **Busca por palavras**.

Search by meaning needs a model on the **Embeddings** line of **Integrações › Inteligência artificial › Conexão**. Only published articles are found by meaning, and only published articles reach the AI.

## Write an article

1. Select **Novo artigo**, write the **Título** and select **Criar**. The article opens as a **Rascunho**.
2. Fill in:
   - **Resumo**: one or two sentences. It shows in search and helps the AI choose the article.
   - **Conteúdo**: the procedure itself, with headings, lists, links and images.
   - **Equipe responsável**: the team that maintains the article. Only that team edits it; everyone with read access reads it.
3. Select **Salvar rascunho**. Saving does not change what readers and the AI see.
4. Select **Publicar** when it is ready.

Tips for articles the AI uses well: one subject per article, a title that says what it solves, the steps in order, and the exceptions written out (*"if the invoice is more than 60 days late, pass to Finance"*).

## Publish, change and withdraw

| State | Meaning |
| --- | --- |
| Rascunho | Never published. Search by meaning and the AI do not use it. |
| Publicado | Live: found by search by meaning and used by the AI. |
| Alterações não publicadas | Published, with draft changes not yet live. The AI keeps using the published version. |
| Aguardando aprovação | Publication was requested and waits for an approver. |
| Retirado | Taken out of circulation; search by meaning and the AI stop using it. |

- **Publicar** puts the current draft live. If your organization requires approval to publish articles, the article shows **Aguardando aprovação** until someone approves it.
- To change a published article, edit it and save the draft; the AI keeps the published version until you select **Publicar** again.
- **Retirar** takes the article out of search by meaning and out of the AI. The content is kept and can be published again.

## Versions

**Versões** lists every published version, with what changed in the title, summary, content and team. **Restaurar no rascunho** copies an old version into the draft; it only goes live when you publish again.

## How the AI uses the base

The copilot and the bot agents search the base through the **Busca na base de conhecimento** tool. They get the most relevant passages of published articles and use them in their suggestions. Keep articles short and current: a wrong article becomes a wrong suggestion. See [AI copilot and agents](/_aphel/docs/using/ai-agents/) and [AI in Aphel](/_aphel/docs/using/ai-overview/).
