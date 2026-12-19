# Contributing to Nezia

Thank you for your interest in Nezia! We welcome contributions from the community to make this VPN management suite even better.

Nezia is a [uv](https://docs.astral.sh/uv/) workspace with three members:
`packages/nezia-core` (shared config, logging, i18n), `services/api` (FastAPI
backend, package `nezia_api`) and `services/bot` (aiogram bot, package
`nezia_bot`). See the [Development Guide](docs/how-to/development.md) to get set up.

---

## 🌍 Localization (i18n)

Nezia uses **Mozilla Fluent (.ftl)** for internationalization. To add a new language or improve existing translations:

1.  **Locate the files**: Translations live in `services/bot/src/nezia_bot/locales/{lang_code}/messages.ftl`.
2.  **Create a new locale**:
    *   Create a folder named with the ISO code of the language (e.g. `es` for Spanish).
    *   Copy `messages.ftl` from the `en` folder into your new folder.
3.  **Translate**: Translate the values while keeping variable placeholders (e.g. `{ $id }`) intact. Fluent keys use underscores (`user_start_hello`), never hyphens.
4.  **Register the locale**: The bot detects the user's language from Telegram automatically; new locale folders are picked up from the `locales/` directory.

### Best Practices for Fluent

*   Use clear and concise language.
*   Preserve HTML tags (e.g. `<b>`, `<code>`) for consistent UI.
*   Test the layout in Telegram to ensure strings are not too long.

---

## 💻 Development Workflow

1.  **Proposal First**: Before making significant changes, open an issue or discuss your plan.
2.  **Standards**:
    *   Code comments: **English**.
    *   Commit messages: **Conventional Commits** (e.g. `feat(bot): add ShadowSocks support`) — required, since releases are cut by python-semantic-release.
    *   Quality gate: run `uv run pre-commit run --all-files` and `uv run pytest` before submitting a PR.
3.  **Tests First**: Any new feature or bug fix should include corresponding tests in `services/api/tests/` or `services/bot/tests/`.

---

## 🛠 Project Layout

*   `packages/nezia-core/`: shared config, logging, i18n (`nezia_core`).
*   `services/api/`: FastAPI application, models, routers, Alembic (`nezia_api`).
*   `services/bot/`: aiogram 3.x bot (`nezia_bot`).
*   `docs/`: documentation (English is the source of truth).

---

## ⚖️ Code of Conduct

Be respectful to other maintainers and contributors. Our goal is to build a high-quality Open Source tool for privacy and freedom.
