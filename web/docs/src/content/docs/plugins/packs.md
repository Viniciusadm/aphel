---
title: Plugin packs
description: "Ship a whole system as one .aphelpack file: plugins in dependency order, the native modules they need, configuration packages, settings and suggested roles, under one consent."
sidebar:
  order: 56
---

A plugin pack bundles several plugins in one file, like a modpack. The administrator sends one `.aphelpack`, reviews one consent screen and Aphel installs every plugin in the order their dependencies need. Use a pack when a system is made of plugins that work together, such as a point of sale with its catalog, payments, fiscal documents and printing.

A pack can also turn on native modules and apply [configuration packages](/_aphel/docs/admin/config-packages/), so one file sets up a vertical on top of a blueprint: install Aphel with a blueprint (or blank), then send the pack. Aphel itself knows nothing about the plugins of a pack.

After installing, the plugins stay grouped under the pack name on the plugins screen. Each plugin can still be enabled, disabled, configured or uninstalled on its own.

## Source layout

A pack is described by a `pack.toml` next to the plugin folders it points to:

```toml
key = "ludovico"
name = "Ludovico: day pass e lanchonete"
version = "1.0.0"
description = "Register, menu, day pass with gate, fiscal receipt and printing."
role_presets = ["caixa", "portaria", "gerente_loja"]

[[plugins]]
path = "../pos"
[plugins.settings]
accept_terminal = true

[[plugins]]
path = "../retail_catalog"
```

| Key | Type | Required | Meaning |
| --- | --- | --- | --- |
| `key` | string | yes | Lowercase key of up to 48 characters (letters, digits, `_`, `-`). Identifies the pack across versions. |
| `name` | string | yes | Name shown on the plugins screen, up to 120 characters. |
| `version` | string | yes | Semantic version of the pack. |
| `description` | string | no | Shown on the consent screen. |
| `role_presets` | array of strings | no | Role presets that come checked on the consent screen. Each must be declared by a plugin of the pack. |
| `plugins[].path` | string | yes in the source | Folder of the plugin, relative to `pack.toml`. A pack may have no plugins when it brings modules, configuration or resources. |
| `plugins[].settings` | table | no | Setting values for that plugin. Secrets are refused. |
| `requires_aphel` | string | no | Semantic version requirement for Aphel, such as `">=0.1.0"`. |
| `requires_modules` | array of strings | no | Native modules the pack needs, such as `["site", "publication"]`. Disabled ones are enabled with their dependencies, see [Requirements](#requirements). |
| `configuration` | array of strings | no | Folders of the pack with configuration packages, one `<locale>.json` per language (`en.json`, `pt-BR.json`), applied after the plugins. See [Configuration](#configuration). |
| `provision` | array of tables | no | Records and settings the pack creates after installing, see [Provisioning](#provisioning). |

The order of `[[plugins]]` does not matter. Aphel computes it.

## Building

```bash
aphel-plugin bundle plugins/ludovico-pack
```

`bundle` runs `build` and `pack` in every plugin folder and writes `<key>-<version>.aphelpack` next to `pack.toml` (or to `-o file.aphelpack`). The file is a zip with the final `pack.toml`, where each `path` became `file = "plugins/<key>-<version>.aphelplugin"`, and the plugin packages under `plugins/`.

## Install order

A plugin comes after another plugin of the pack when it:

- calls one of its operations (`operations`);
- listens to one of its events (`events = ["plugin.<key>.<name>"]`);
- requires a contract it provides (`[uses] required`);
- has a `record` field or a reference that targets one of its entities;
- picks a setting from one of its entities (`options_from`).

Plugins with no dependency between them are ordered by key. Two plugins that depend on each other fail with 422 `plugin_pack_dependency_cycle`. An operation that neither Aphel nor the pack offers fails with 422 `plugin_pack_missing_dependency`.

## What the administrator sees

Settings → Integrations → Plugins accepts `.aphelplugin` and `.aphelpack` files on the same button. For a pack the consent screen shows:

- every plugin in install order, marked **New**, **Upgrade** or **No change**;
- what each plugin asks for, the same list a single plugin shows;
- the settings the pack fills in;
- one admission for the integrated frontend code of the whole pack;
- one role checklist with the roles of every plugin, the pack's `role_presets` already checked.

Every plugin is validated before anything is installed. If one of them has a problem, the screen points to it and the install button stays disabled.

## Settings

Pack settings only fill settings that have no value yet. A value the administrator changed on the instance is never overwritten, not even by a newer version of the pack.

## Requirements

`requires_aphel` is checked before anything is installed: an older Aphel fails with 422 `plugin_pack_aphel_incompatible`. Each module in `requires_modules` must be part of the Aphel build, or the pack fails with 422 `plugin_pack_module_unavailable`. A required module that is built in but disabled is listed on the consent screen and enabled by the install, before the plugins, together with the modules it depends on (dependencies first). When a plugin of the pack declares entities, the module that administers objects (`objects`) is required too, and a pack with `configuration` requires `config_packages`, even if `requires_modules` does not list them.

## Configuration

Each folder in `configuration` holds one [configuration package](/_aphel/docs/admin/config-packages/) (`format = "aphel-config"`) per language:

```text
my-pack/
├── pack.toml          # configuration = ["config/payroll", "config/documents"]
└── config/
    ├── payroll/
    │   ├── en.json
    │   └── pt-BR.json
    └── documents/
        ├── en.json
        └── pt-BR.json
```

`aphel-plugin bundle` copies the JSON files of each folder into the `.aphelpack`. After the plugins went in, Aphel picks the file of the organization's language (then its base language, then `en`, then the first one) and applies it like an install from Settings, Configuration packages, so it may refer to the fields and entities of the pack's plugins. Each package is reported in `configuration` with `applied`, `failed` (with the error; `plugin_pack_configuration_invalid` lists the issues of the plan) or `skipped` (a plugin failed first). A failure makes the response 207; sending the pack again applies it again, and items that are already equal stay unchanged.

## Provisioning

A pack can create what its plugins need to be useful right away, such as a first blog and a menu link to it. Each `[[provision]]` describes one resource:

```toml
[[provision]]
key = "blog.blog_seed"
kind = "record"
target = "blog.blog"
mode = "seed"
unique = "path"
path_conflict = "suffix"
data = { name = "Blog", path = "blog", description = "News and articles." }

[[provision]]
key = "blog.menu"
kind = "site.link"
depends_on = ["blog.blog_seed"]
data = { id = "blog", label = "Blog", target = { provision = "blog.blog_seed", field = "id", prefix = "record:blog.blog:" } }
```

| Key | Type | Required | Meaning |
| --- | --- | --- | --- |
| `key` | string | yes | Unique key of the resource inside the pack. Aphel remembers what it created under this key. |
| `kind` | string | yes | What to create. `record` (module `wasm_runtime`) creates a record of `target`; `site.link` (module `site`) adds an item at the end of the site menu, with `id`, `label` and either `target` (a target such as `record:<record type>:<id>`, see [Site pages](/_aphel/docs/plugins/site-pages/#navigation-and-home-page)) or `url`; `site.home` (module `site`) points the site home page at `target` only when the organization has not chosen one, and never changes it afterwards; `site.redirect` (module `site`) sends visitors of `source_path` to `target` (a site path or a website, like a redirect added in Site → *Redirects*; `permanent` defaults to true), only when that old address does not redirect yet, and never recreates it once removed; `tagging.vocabulary` (module `tagging`) creates a vocabulary from `key`, `name`, `hierarchical` and `public`; `plugin.settings` (module `wasm_runtime`) fills settings of the installed plugin `target`, which may belong to another pack, with the values in `data`, only where the plugin has no value yet. |
| `target` | string | for `record` and `plugin.settings` | Entity key, such as `blog.blog`, or the plugin key. |
| `mode` | `seed` or `managed` | no | `seed` (default) creates the resource once and never touches it again. `managed` updates it when a newer pack changes `data`, unless an administrator changed or removed it. |
| `data` | table | yes | Field values. A value `{ provision = "<key>", field = "<field>", prefix = "..." }` takes a field of a resource created earlier in the pack, with an optional prefix. A value `{ installer = "id" }` or `{ installer = "name" }` takes the id or the name of the person who imports the pack; without a signed-in person (a system import) the resource fails with `plugin_pack_provision_reference`. |
| `depends_on` | array of strings | no | Resources that must be created first. Referenced resources must be listed here. |
| `unique` | string | no | Field that must be unique, such as an address. |
| `path_conflict` | `fail`, `suffix` or `adopt` | no | With `suffix`, a taken `unique` value gets `-2`, `-3` and so on instead of failing. With `adopt`, a record that already has the `unique` value becomes the pack's resource as it is, such as records an organization created before the pack existed. |

Resources are created after the plugins, in dependency order. The result of each one is reported with a status:

| Status | Meaning |
| --- | --- |
| `created` | Created by this install. |
| `updated` | A `managed` resource was updated to the new `data`. |
| `kept` | Already created by an earlier install and left as it is. |
| `adopted` | An existing record with the same `unique` value became the resource, unchanged (`path_conflict = "adopt"`). |
| `user_changed` | An administrator changed it, so the pack left it alone. |
| `removed` | An administrator deleted it, so the pack did not create it again. |
| `failed` | It could not be created; `error` says why. The install answers 207. |
| `skipped` | A resource it depends on failed. |

Sending the same pack again creates nothing twice. A resource that failed is retried on the next install. A `kind` that no enabled module provides fails with `plugin_pack_provisioner_unknown`, and a reference to a resource the pack does not create, or to a field it does not have, fails with `plugin_pack_provision_reference`.

## Upgrades

Send a newer version of the pack. Plugins whose package is identical to the installed one (same checksum) are skipped; the others are upgraded in order. A plugin installed by itself over a pack plugin leaves the pack.

If a plugin fails while installing, the following plugins are skipped and the screen lists what was installed. Fix the problem and send the pack again: the plugins that already went in are now unchanged and skipped, so the install continues from where it stopped.

## API

| Request | What it does |
| --- | --- |
| `POST /api/v1/wasm-runtime/packs?dry_run=true` | Multipart field `package`. Returns the pack, its plugins in order with `action`, `consent`, `error` and `settings`, the modules it will enable (`modules_to_enable`), the configuration packages (`configuration`) and the planned resources (`provisions`). Nothing is installed. |
| `POST /api/v1/wasm-runtime/packs` | Installs. `acknowledge_web_version=<pack version>` admits the frontend code of every plugin of the pack, `acknowledge_conflicts=true` acknowledges overlaps with plugins outside the pack and `role_presets` (comma separated) picks the roles. Returns `modules_enabled`, the status of every configuration package in `configuration` and of every resource in `provisions`. 201 when everything went in, 207 when a plugin, a configuration package or a resource failed. |
| `GET /api/v1/wasm-runtime/packs` | Installed packs and the plugins that belong to each. |

All of them need `system.manage`. Installing publishes `plugin.pack_installed` and one `plugin.installed` per plugin.

## Related pages

- [Packaging and installing](/_aphel/docs/plugins/packaging/)
- [Lifecycle](/_aphel/docs/plugins/lifecycle/)
- [Settings and secrets](/_aphel/docs/plugins/settings-and-secrets/)
