# Slices

In Orb's Go frontend, **one slice is one Go package** inside `pages/`, `widgets/`, `features/`, or `entities/`.

## Naming

- Use short, lowercase, single-word Go package names matching the domain concept (`home`, `session`, `skills`, `triggers`, `memory`, `settings`, `onboarding`, `orb`, `captions`, `composer`, `feed`, `sidebar`, `newtask`, `agent`).
- Avoid generic catch-all names (`common`, `misc`, `helpers`, `components`).

## Isolation

- Slices in the same layer do not import each other. For example, `widgets/feed` does not import `widgets/sidebar`, and `pages/home` does not import `pages/session`.
- When two pages or widgets need shared presentation logic for a domain concept, move it down to `entities/` (such as `entities/agent` or `entities/session`) or `shared/kit`.
- When a page triggers navigation to another page, pass a callback in `Props` (for example, `OpenSession func(domain.SessionID)` and `Navigate func(string)` from `ui/app`) rather than importing the target page.
- Exception to note: `pages/onboarding` is a standalone window mounted directly by `bootstrap`, not a route inside `ui/app`. Keep shared pieces between `pages/memory` and `pages/onboarding` either in a lower layer or explicitly scoped if reused.
