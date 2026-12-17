---
title: What the AI knows
description: One place to see, teach, correct and test everything the AI uses to decide.
---

**O que a IA sabe**, in the main menu next to **Revisão da IA**, shows everything the AI uses to decide. It needs the `ai_knowledge.teach` permission, given to administrators, managers and members by default. Anyone with it can teach, and what they teach is in effect from the next decision.

## The four kinds

| Kind | Answers | Where it is kept |
| --- | --- | --- |
| **Regra** | How to act? ("Never promise a deadline") | Here |
| **Procedimento** | How is it done? What do we answer? | [Knowledge base](/_aphel/docs/using/knowledge-base/) |
| **Serviço** | What kind of request is this? | Service catalog |
| **Exemplo** | How was it decided before? | Approved corrections of the [AI fields](/_aphel/docs/using/ai-fields/) |

Nothing is copied: the screen gathers the items and **Abrir** takes you to where each one is kept. The instructions of AI fields and agents and the blocked senders are listed too.

## Where a rule applies

A rule applies to **all AI**, to one **agent**, to one **service** (on the records of that service) or to one **AI task**, such as sorting received messages. When two rules disagree, the more specific one wins: agent, then service, then task, then all AI. Every AI task receives the rules that fit it, up to 6,000 characters; when there are more, the oldest general ones are left out.

## Teaching

**Ensinar a IA** is on this screen, on the **IA** tab of a record, in what agents handed to the team, and where a person rejects an action of an agent.

1. Write it in your own words.
2. The AI says whether it is a rule, a procedure or a new service, and where it applies, and warns about rules that already say the same or the opposite.
3. Check, adjust and save. A rule for all AI says so on the button.

Without AI, **Escrever sem a IA** opens the form directly. Administrators are notified of each rule taught, changed or removed by someone else. Text from customers, emails and files never becomes a rule by itself.

## Checking

- **Testar**: paste a message and see what the AI would decide, with how sure it is, the rules that apply and similar procedures. Nothing is created or sent. It makes one AI call.
- **Precisa de atenção**: repeated rules, rules not used in 30 days, rules whose agent or service no longer exists, and what agents could not resolve in the last 30 days. **Procurar** asks the AI for rules that disagree.
- **Mudanças**: who taught, changed or removed each rule. **Desfazer** brings back what was there before the latest change of a rule.
- On a record, **O que a IA usou aqui** lists the rules, procedures, service and examples behind its decisions.
