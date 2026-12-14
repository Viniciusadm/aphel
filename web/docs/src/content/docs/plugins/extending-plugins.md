---
title: Extending other plugins
description: Offer extension points from your plugin and build plugins that extend another one without touching its code.
sidebar:
  order: 19
---

A plugin can be extended by other plugins the same way built-in modules extend Aphel. The plugin being extended publishes its extension points in its manifest; the plugin that extends it uses only what was published. Together these points are the plugin's public contract, versioned with the contract it lists in `provides.contracts`.

| Extension point | The extended plugin | The extending plugin |
| --- | --- | --- |
| Hook | `[[hooks.declare]]`, fires it with `run-hook` | `[[hooks.subscribe]]`, answers in `on-hook` |
| Contribution point | `[[points]]`, reads them with `contributions` and calls them with `call-contribution` | `[[contribute]]`, answers in `on-contribution` |
| Extensible entity | `extensible = true` on `[[entities]]` | `[[fields]]` with the entity's record type |
| Screen slot | `[[slots]]`, renders `<Slot name=…>` | `app.slot(name, …)` in its web bundle |

## Hooks

The extended plugin declares the hook and fires it where the extension belongs:

```toml
[provides]
contracts = ["pos@1"]

[[hooks.declare]]
key = "pos.sale.closing"
description = "Runs before a sale is closed; throw to block it"
kind = "veto"
record_type = "pos.sale"
```

```js
ctx.runHook('pos.sale.closing', { type: 'pos.sale', id: sale.id }, { total: sale.total })
```

The extending plugin subscribes and answers:

```toml
[uses]
required = ["pos@1"]

[[hooks.subscribe]]
hook = "pos.sale.closing"
record_types = ["pos.sale"]
```

Details, limits and errors are in [Hooks your plugin offers](/_aphel/docs/plugins/hooks/#hooks-your-plugin-offers).

## Contribution points

A point lets several plugins add items the extended plugin lists and calls, such as payment methods in a point of sale:

```toml
[[points]]
key = "pos.payment_method"
description = "Payment methods offered at checkout"
data_schema = { type = "object", required = ["label"], properties = { label = { type = "string" } } }
input_schema = { type = "object", properties = { sale_id = { type = "string" }, amount = { type = "string" } } }
```

```js
for (const method of ctx.contributions('pos.payment_method')) {
  if (method.name === chosen) return ctx.callContribution('pos.payment_method', method, { sale_id, amount })
}
```

The extending plugin contributes:

```toml
[[contribute]]
point = "pos.payment_method"
name = "voucher"
data = { label = "Voucher" }
```

`data` is checked against `data_schema` when the contributing plugin is installed. Use `backend = false` on points that only need `data`.

## Extensible entities

An entity marked `extensible = true` accepts fields from other plugins:

```toml
[[entities]]
key = "sale"
label = "Sale"
label_plural = "Sales"
storage = "managed"
extensible = true
```

```toml
[[fields]]
record_type = "pos.sale"
key = "loyalty_card"
label = "Loyalty card"
type = "text"
```

The added fields are stored as custom fields of the record, so the extended plugin never needs a schema change. Both plugins read them in `custom_fields`, and the record screens show them with the other fields.

## Screen slots

The extended plugin declares `[[slots]]` and renders `<Slot>` where other plugins may add components; the extending plugin registers with `app.slot`. Typing and the warning for undeclared slots are in [Slots your plugin offers](/_aphel/docs/plugins/web-screens/#slots-your-plugin-offers).

## Screens that need another plugin's data

**Whoever has the data places the screen.** A screen must never break, show an error or sit empty because another plugin is missing, and a plugin never names another plugin in texts, routes, columns or settings.

- A screen that only shows the provider's data belongs to the provider: it registers its own record section (`app.recordSection`), page or menu. Example: the employees of a company come from the payroll system, so the payroll system's plugin adds the "Funcionários" section to the company, not the payroll office plugin.
- A screen of plugin A that needs plugin B's data inside it (a field, an option, a block) declares a place of its **own**, under its own key, and keeps working without anyone filling it. Plugin B **extends** A: it declares `[uses] optional = ["a@1"]` and fills A's places. A never names B; B knows A, as any extension knows what it extends. Example: `br_payroll` declares `br_payroll.employee_picker` and a backend point `br_payroll.payroll_system`; the payroll system's plugin fills both, and without it the entry form asks for the name by hand.
  - admin web: `useContractComponent(key, Fallback)` renders the extension's component or A's fallback (a manual field); `useHasContractComponent(key)` tells whether an option exists at all. The extension calls `app.provideComponent(key, Component)`. A keeps the prop types of its places in a `.d.ts` that extensions include;
  - customer area: `<PortalSlot>` from `@aphel/portal-ui`, see [Customer area](/_aphel/docs/admin/customer-area/#places-for-other-plugins);
  - backend: a point A declares (`[[points]]`) that the extension contributes to; A lists it with `ctx.contributions(point)` (empty means nobody extends it) and calls it with `ctx.call_contribution`. `ctx.has_contract` (JavaScript `ctx.hasContract`) answers the same question for a capability that several unrelated plugins can provide (`person_lookup@1`). Neither is used to hide A's own screens.
- A capability that any plugin may provide, with no single plugin to extend (looking up a person by CPF, charging on a card terminal), is a neutral contract with its own operations: the consumer declares it in `[uses] optional` and the operations in `optional_operations`.
- A plugin never calls another plugin's HTTP routes (`/v1/p/<other>`); it uses points, contributions or contract operations.

## Keeping extensions working

- Declare the contract you depend on in `uses.required` so the extending plugin is refused when the extended one is missing (`plugin_contract_unavailable`).
- While an enabled plugin uses one of your extension points, a new version that drops it, disabling or uninstalling fails with `409 plugin_has_dependents`.
- Inside one major version of your contract (`pos@1`) only add points; rename or remove them in `pos@2`.
