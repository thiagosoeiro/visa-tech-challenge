# 0001. Record architecture decisions

- **Status:** Accepted
- **Date:** 2026-12-09

## Context

Some choices in this service shape everything built after them: the stack, the package layout, how money is represented, how idempotency is enforced. A reader who sees only the code cannot tell which of these were deliberate, which alternatives were weighed, or what would justify changing them. Recording every choice, on the other hand, buries the important ones in noise.

## Considered options

1. **No written records** — the code and commit messages are the only history. Cheap, but the reasoning behind non-obvious choices is lost, and commit messages are hard to find later.
2. **Full MADR or a design-doc process** — rich templates with many sections. Thorough, but heavy for a small service, so records tend to be skipped or padded.
3. **Lightweight MADR, kept only for significant decisions** — a short Markdown file per decision, with a fixed set of sections, versioned next to the code.

## Decision

Option 3. Each record lives in `docs/adr/` as `NNNN-kebab-case-title.md`, numbered in sequence, and follows [template.md](template.md): Status, Date, Context, Considered options, Decision, Consequences and When to revisit. The [index](README.md) lists every record with its status.

A decision gets an ADR only when it meets all three tests:

- **hard to reverse** — changing it later touches many files or migrates data;
- **surprising without context** — a competent reader would ask "why not the obvious way?";
- **a real trade-off** — at least one credible alternative was rejected for a reason.

Smaller trade-offs get a one-line `// Trade-off:` comment where they apply in the code.

Accepted records are not rewritten. A changed decision gets a new ADR that supersedes the old one, and the old one's status points to it.

## Consequences

- The reasoning behind the structural choices survives in the repository and can be reviewed in the same pull request as the code.
- Writing an ADR costs a few minutes, so it is reserved for decisions that pass the three tests; everything else stays in code comments.
- Records can go stale if a decision changes silently; reviewers check that a change contradicting an ADR comes with a superseding one.

## When to revisit

If the service grows into several teams or repositories and decisions start to span them, move to a shared decision log or a richer template.
