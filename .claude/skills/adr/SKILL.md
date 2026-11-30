---
name: adr
description: Propose or record an architecture decision through a GitHub Discussion in the Proposals category, and write the accepted outcome into the living docs. Use when a material architectural choice (per AGENTS.md rule d) needs a decision, or when asked to "write an ADR", "propose a design" or "record this decision".
---

New decisions are not written as ADRs any more. `docs/decisions/` is a frozen
archive: read it as history, never add a file there, and code comments may keep
citing `ADR-NNNN`. A decision now has three stages.

## 1. Propose (Discussions › Proposals)

Open a discussion in the **Proposals** category using
`.github/DISCUSSION_TEMPLATE/proposals.yml`:

- **Problem**, with evidence (code paths, issues).
- **Constraints**: existing behaviour in the living docs, security rules.
- **Options**: two or more, each with trade-offs, plus "do nothing".
- **Recommendation**: the option you would pick and why.
- **Decisions needed** from the Human: the exact questions.
- **Affected topic docs**: which files under `docs/` change.

Then stop and wait. Only the Human accepts or declines a proposal, in the
discussion. Do not decide architecture unilaterally and do not start
implementation on a proposal that is not accepted. (Discussions has three categories: Announcements for
releases, Q&A for questions, Proposals for designs; only Proposals asks for acceptance.)

## 2. Accept (Feature issue)

An accepted proposal becomes a Feature issue (see the `plan` skill) whose
"Proposed solution" links the discussion. Record the Human's answers there.

## 3. Land (living docs)

The implementing PR updates the relevant topic doc under `docs/` (index:
`docs/README.md`) so it states the decision as current behaviour. The doc is
the durable record; the discussion keeps the reasoning. Mention the discussion
number in the doc only if the history helps a reader.
