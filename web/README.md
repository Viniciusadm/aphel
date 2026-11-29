# Aphel Web

Aphel's frontend: React 19 + TypeScript + Vite 8, Tailwind CSS v4, in-house components on top of Radix (shadcn style), React Router 7, TanStack Query 5, react-hook-form + zod and i18next (pt-BR default).

The build (`web/dist`) is embedded in the backend binary via `rust-embed`. In development, Vite proxies `/api`, `/_aphel` and `/p/` to `http://127.0.0.1:3001`.

## Scripts

| Script | What it does |
| --- | --- |
| `npm run dev` | Vite development server with a proxy to the backend |
| `npm run build` | Typecheck (`tsc -b`), production build in `dist/` and the documentation site |
| `npm run preview` | Serves the build locally |
| `npm run lint` | oxlint and the module text check |
| `npm run typecheck` | `tsc -b --noEmit` |
| `npm run i18n:types` | Regenerates the i18n key types after adding or moving JSON files |
| `npm run docs:dev` | Documentation site (Astro) on port 4321 |
| `npm run api:types` | Generates `src/api/schema.d.ts` from the backend's OpenAPI |

### API types

`npm run api:types` runs `scripts/generate-api-types.mjs`, which tries, in this order:

1. `http://127.0.0.1:3001/api/openapi.json` (can be overridden with `APHEL_OPENAPI_URL`);
2. the `../back/openapi.json` file, if it exists.

It also accepts an explicit path: `npm run api:types -- path/to/openapi.json`.

`openapi-typescript` 7 depends on the TypeScript 5 JavaScript API, which does not exist in the TypeScript 7 used by the project. That is why it is isolated in `scripts/api-types/` (with its own `typescript@5` and lockfile), installed automatically by the script on the first run.

## Structure

```text
src/
  app/                 application shell: providers, routes, layout, session, theme
  kernel/              web module system (modules, widgets, keybindings, setup)
  modules/<key>/       web modules: screens and translations of each module
  features/<feature>/  platform screens (auth, settings, records, setup, system, ...)
  components/          ui/ (base components), fields, feedback, auth, markdown
  sdk/                 public web SDK and design tokens
  console/             operator console of multi-company installations
  api/                 single access point to the API (client, errors, generated schema.d.ts)
  i18n/                platform translations in <locale>/<namespace>.json (pt-BR default, en)
  lib/                 utilities
scripts/               Node scripts (API types, i18n types, module text check, PWA)
docs/                  public documentation site
```

There are no automated test suites: validate with `npm run lint` and `npm run typecheck`.

## Conventions

- Code in English; UI texts only through i18n (`useTranslation('<namespace>')`). The key types come from `src/i18n/i18next.d.ts`.
- HTTP calls only through `src/api` (`api.get/post/put/patch/delete` or `apiRequest`). Errors arrive as `ApiError` (`status`, `code`, `message`, `details`).
- Base UI components live in `src/components/ui`; combine classes with `cn()` from `src/lib/utils.ts`.
- The `@/` alias points to `src/`.

## Theme

- Design tokens live in `src/sdk/tokens.css` (`:root`, plus a `[data-theme='dark']` set); components take colors, radii, heights and shadows from them.
- The app currently applies the light theme only (`APP_THEME` in `src/lib/theme.ts`).
