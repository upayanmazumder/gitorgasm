# Gitorgasm Design System (`DESIGN.md`)

> Authoritative visual, voice, layout, and motion guide for any engineer or AI agent working on **Gitorgasm**.
> Keep this document concise and prescriptive. Raw CSS values live in `web/src/styles/`; this file defines the **intent, rules, and guardrails**.

---

## 1. Brand Identity & Voice

Gitorgasm is a developer product for transparent, explainable GitHub organization activity scoring (contributors, repositories, teams).

- **Personality:** Bold, cheeky, unforgettable, and high-craft. **Never** corporate HR software.
- **Copywriting rules:**
  - Plain, sharp, scannable English. No AI-sounding filler, no enterprise jargon, no forced jokes (forced jokes read as cringe).
  - Be honest about what scores mean: scores summarize recorded GitHub activity (commits, PRs, reviews, issues, comments) — never claim they measure human worth or employee value.
  - Keep paragraphs tight (50–65 characters per line) and headlines punchy.

---

## 2. Color System — Sunbeam v2 (Marigold + Pure White / Obsidian)

Blue is retired as a primary brand color (allowed only as a quiet data/chart accent where contrast requires distinction). The identity is anchored by **vibrant marigold yellow (`#F6BC25`)** paired with crisp **pure white (`#FFFFFF`)** and **obsidian charcoal (`#090909` / `#1D1D19`)** across varied hues, saturations, and opacities.

### Target Palette (Starting Values — verify contrast on real components)

| Role | Light | Dark | Usage |
| --- | --- | --- | --- |
| Page background | `#FFFFFF` | `#090909` | Pure crisp white / obsidian black (never warm cream/beige `#FAF9F5` — cream reads as AI template) |
| Surface | `#FFFFFF` | `#1D1D19` | Elevated alternating editorial bands, panels, inputs, visual frames |
| Primary text | `#0A0A0A` | `#FFFFFF` | Headings and primary copy |
| Secondary text | `#52525B` | `#A1A1AA` | Subheadings, captions, metadata |
| Marigold action fill | `#F6BC25` | `#F6BC25` | Primary CTA fill, active highlights (always paired with `#0A0A0A` black text) |
| Soft yellow surface | `#FFF1BA` | `#38301A` | Subtle score highlights, callout tints |
| Hairline divider | `#E4E4E7` | `#262626` | Structural rules, section separators |
| Strong control border | `#18181B` | `#52525B` | Input & button outlines (`>= 3:1` contrast) |

### Anti-"Construction Tape" Rules
- **Never** combine pure `#000000`, neon `#FFFF00`, thick black borders, and all-caps condensed type.
- Reserve strong marigold for **three intentional roles**: (1) primary actions/CTAs, (2) highlighting score breakdowns, and (3) one bold closing band. Leave reading surfaces neutral so yellow hits hard.
- Never use yellow for body text on light surfaces. Preserve accessible semantic status colors (`success`, `destructive`, `warning`) and `>= 3:1` chart contrast.

---

## 3. Typography

Loaded once in `web/src/styles/fonts.ts` — do not add extra font families.

- **Display / Headings:** `Bricolage Grotesque` (tight tracking on large display sizes)
- **Body / UI / Tables:** `Instrument Sans` (use `tabular` numerals for all counts, scores, and timestamps)

| Role | Target Scale |
| --- | --- |
| Hero `h1` | `72–112px` desktop / `44–60px` mobile |
| Section `h2` | `44–72px` desktop |
| Feature card heading | `32–48px` |
| Lead copy | `18–22px` |
| Body copy | `16–18px` |

---

## 4. Surface Language & Layout Principles

- **No generic SaaS floating cards:** Retire uniform `rounded-2xl` bordered cards with identical drop shadows. Use full-bleed bands, crisp hairline dividers, generous whitespace, and sharp architectural framing.
- **Navigation (Landing):** Solid opaque `#090909` floating islands with crisp `1px` `#262622` framing (zero frosted glass blur), aligned to the shared `--landing-max-w` / `--landing-gutter` rail, and **hidden cleanly during sticky stacked-card sections** so the nav never overlaps stacked headings. Must include a Light/Dark/System theme toggle and reflect signed-in state accurately.
- **Hero (`scroll = 0`):** Always-dark (`#090909`) full-width (`100%`) left-aligned maximalist typographic poster stage across both Light and Dark site themes, with small ivory premise (`Commit count lies`) launching into full-width marigold (`#F6BC25`) `Bricolage Grotesque` (`but Gitorgasm doesn’t.`) via a masked 3D line unfold, prominent `60px` dual-arrow CTAs (`Try it free` by default, `Open dashboard` only after a confirmed session), a strict 6-token type scale (`--type-mega` through `--type-meta`) shared across every landing band, and two playful Gitorgasm hero cats (an ivory tuxedo cat leaping across the headline and a marigold tuxedo cat strolling the hero floor).
- **Responsive discipline:** Always test `1440×900`, `1366×650` (short laptop), `1280×800`, `1024×768`, and `390×844` (mobile). The single GPU-driven sticky card deck (`InteractiveDeck`) adapts strip and card heights cleanly across both phones and desktops and degrades to normal reading flow under `prefers-reduced-motion`.

---

## 5. Motion & Scroll Rules

Follow `.agents/skills/animate/SKILL.md` for every animation decision.

- **Performance bar:** Must feel immediate and silky-smooth on standard laptops and phones. Zero WebGL background shaders (`SunbeamField`, `SpotlightPanel` are retired).
- **Approved motion stack:**
  - **Smooth scroll:** `lenis` (`lenis/react`) — **desktop wheel only**, disabled on touch devices and under `prefers-reduced-motion`, scoped to the landing page.
  - **Scroll choreography & UI transitions:** `motion` (`motion/react`) for the hero PiP-to-fullscreen demo expansion, subtle one-time 3D visual reveals, and future dashboard transitions.
  - **Stacked feature cards:** Pure CSS `position: sticky` with CSS custom property offsets (zero JS scroll loop).
- **GPU-only animation:** Animate `transform` and `opacity` only. Never animate layout properties (`width`, `height`, `top`, `left`) or trigger React state updates on every scroll frame.
- **Reduced motion (`prefers-reduced-motion: reduce`):** Structurally simplify the experience — disable Lenis, disable scroll-scrubbed expansion and 3D tilts, disable video autoplay, and render all sections in clean static reading order with manual Play controls.
- **Low-bandwidth / mobile video fallback:** Never block initial render on video bytes. Show a crisp static poster first; on mobile, data-saver mode, or blocked autoplay, render a clean full-width player with an explicit Play button.

---

## 6. Mascot & Brand Mark

- The legacy multi-pose geometric SVG cat (`HomeCats` 4-card gallery and clipped poses) is **retired** on the landing page.
- **Active landing cats (`WalkingCat`, `HeadlineCat`, `SleepingCat`):** Three cohesive editorial cats carrying Gitorgasm's signature tail-tip commit ring: a prominent marigold tuxedo stroller (`140×86px` desktop / `104×64px` mobile) on the hero floor (`walking-cat.tsx`), an ivory tuxedo jumper perched atop the hero headline (`headline-cat.tsx`), and a curled sleeping marigold cat resting on top of the monumental footer wordmark (`sleeping-cat.tsx`). All run on GPU-only transforms, pause offscreen via `IntersectionObserver`, and degrade cleanly to composed static poses under `prefers-reduced-motion`.

---

## 7. Token Architecture & Incremental Migration

The live Dashboard currently uses the legacy Sunbeam v1 navy/blue palette in `web/src/styles/tokens.css` (documented in `web/design-system.md`).

- **Zero-blast-radius rule:** Do **not** mutate global `web/src/styles/tokens.css` until Dashboard modernization (Phase 2 of the overall redesign) begins.
- **Landing sandbox:** Define Sunbeam v2 tokens scoped to `[data-surface="landing"]` (e.g. `web/src/styles/landing-tokens.css`), applied only on the `/` landing route. Once the landing page is complete and Dashboard modernization starts, promote these tokens globally and retire `web/design-system.md`.

---

## 8. Installed AI Skills & Reference Docs

When working on frontend, UI, or motion tasks in this repo, consult:
- `.agents/skills/animate/SKILL.md` — Motion decision tree, curves, GPU rules, reduced-motion
- `.agents/skills/frontend-design/SKILL.md` — Editorial craft, anti-generic layout & type
- `.agents/skills/react-best-practices/SKILL.md` — Next.js/React rendering & bundle performance
- `.agents/skills/web-design-guidelines/SKILL.md` — Accessibility, focus, touch targets, UX audit
- `LOCAL-LANDING-REDESIGN-PLAN.md` — Phased landing redesign roadmap, inspiration breakdowns, and engineering guardrails
- `LOCAL-UI-AUDIT-FINDINGS.md` — Concrete landing page bugs to resolve during the rebuild
