# Coffin — Implementation Roadmap

| Phase | Goal | Status |
| --- | --- | --- |
| **Phase 0** | Complete technical, ACP, UI/UX, and security audit; baseline tests | Done (`docs/PRODUCT_AUDIT.md`) |
| **Phase 1** | Semantic design system, tokens, reusable Lipgloss/Gum component helpers | Done (`docs/DESIGN_SYSTEM.md`) |
| **Phase 2** | Core UX redesign: Launcher, Empty State, Conversation & expandable ToolCards, Permission Dialog, Command Palette, Session Browser, Composer & Mouse support | Done |
| **Phase 3** | Architecture refactoring (`internal/acp/`, `internal/tui/`), ACP lifecycle/security hardening, SQLite schema migration (search, archive, delete, auto-title) | Done (`docs/ARCHITECTURE.md`) |
| **Phase 4** | Productivity features: `/export`, `/copy`, `/tools`, `/doctor` & `coffin doctor`, enhanced agent discovery, prompt history collision fix | Done |
| **Phase 5** | Comprehensive test suite (unit, integration, TUI resize matrix, reliability), cross-platform builds, docs | Done (`docs/CHANGELOG.md`) |
