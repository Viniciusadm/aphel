## What changes

<!-- Summary of the change and its motivation. Reference the issue: "Closes #123". -->

## Type

- [ ] `feat`: new feature
- [ ] `fix`: bug fix
- [ ] `chore`: maintenance, documentation, build or refactoring

## How to test

<!-- Steps for the reviewer to verify the change. -->

1.

## Screenshots

<!-- For visual changes: before and after, on desktop and mobile. Delete the section if it does not apply. -->

## Checklist

- [ ] `make lint` passes locally (and `make probe` after changes to access filters, hook order, the entity registry, operations or event actors)
- [ ] Behaviour that needs a database was checked by hand on a throwaway instance, if applicable
- [ ] Code in English, UI texts via i18n in pt-BR and en, no explanatory comments
- [ ] Business mutations publish an event and write audit in the same transaction
- [ ] New or changed routes have a `utoipa` annotation; `back/openapi.json` and `web/src/api/schema.d.ts` regenerated
- [ ] Database changes rewrite the schema for fresh installs, in the migrations of the table owner
- [ ] Documentation updated (`web/docs/src/content/docs`, `README.md`, `back/README.md`), if applicable
