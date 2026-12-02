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

## Keeping extensions working

- Declare the contract you depend on in `uses.required` so the extending plugin is refused when the extended one is missing (`plugin_contract_unavailable`).
- While an enabled plugin uses one of your extension points, a new version that drops it, disabling or uninstalling fails with `409 plugin_has_dependents`.
- Inside one major version of your contract (`pos@1`) only add points; rename or remove them in `pos@2`.
