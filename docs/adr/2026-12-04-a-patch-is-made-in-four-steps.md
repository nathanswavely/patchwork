# A patch is made in four steps

**Status:** accepted, 2026-12-04. Applies docs/adr/029 (the block drafter),
docs/adr/039 (setup reuses the creation form), docs/adr/082 (where a patch
is) and the fork from
docs/adr/2026-09-18-trust-has-a-scope-and-a-suggestion-carries-its-calendar.md.

## Context

The create form had grown to about fifteen decisions on one scroll: name,
description and the AI question; address, map and timezone; website, tags,
nonprofit and the AI-work question; the tile and motif; the lining; a
sentence on defaults; the membership policy; the governance template. On a
phone the tile alone was a screen and a half, so it sat in a fold.

Drafting a block was kept out of creation on purpose, so setup would not be
derailed, and lived only in Patch Settings → Appearance. Drafting turned out
to be one of the things people enjoy, and worth offering at the moment a
patch is made, as long as it stays a detour from the defaults.

Three ways to add it to the one-page form were drawn: tabs inside the fold
(the drafter in the middle of the form, two and a half screens on a phone),
a drawer opened from the fold, and a prompt after creation (drafting later
rather than at creation). All three answered a narrower question than the
one the form was asking.

## Decision

**Creation runs over four steps, after the existing "Is this your patch to
run?" question: About, Where, Appearance, How it's run.** Every field keeps
its words; only the grouping changed.

- **About:** name, description, the AI question, website, tags, nonprofit,
  the AI-work question. In setup, the locked patch address.
- **Where:** address, map marker, timezone (creation only, as before).
- **Appearance:** *Use a preset* or *Design your own*. A preset is already
  picked at random, so Next asks nothing of someone who does not care.
  Design your own is `BlockDrafter`, unchanged, starting in the fabrics of
  the preset on screen. Switching back to a preset keeps the drafted block
  until the page is left; whichever is selected at Create is saved.
- **How it's run:** the governance template, then the membership policy,
  then the defaults sentence and the lining, then Create.

**One request, at the end.** Nothing is sent until Create, so a person who
stops at step two leaves no half-made patch. A drafted block is inline data
on `appearance` (docs/adr/029), so `POST /api/v1/nodes` already took it.
Setup still activates through the claim and saves the fields with one
`PATCH`, as docs/adr/039 has it.

**Each step is in the browser history** (`?step=N`). On a phone the back
gesture is how people go back; without an entry it would leave the page and
lose everything typed. Back and the gesture are the same move. The step bar
links back to passed steps only. Nothing is stored, so a reload or a pasted
step address starts again at step one.

**Each step checks its own fields on Next, and Create checks all of them
again in order**, returning to the step that holds a problem, because the
back gesture can leave a step after its field was emptied.

**The template comes before the policy.** In setup the template seeds the
policy, and an answer should not sit above the question that moves it. A
test said the opposite and checked it against markup that never existed, so
it held whichever way the form was ordered; it now checks this order.

**No review screen.** The step bar already goes back; a summary would be a
fifth step that mostly repeats the other four.

**The step bar is Liquid Textile's `lt-steps`**, added there first
(liquid-textile#10) rather than written here: `aria-current="step"` is its
only state, and under 32rem of its own width the other steps drop their
words and keep their bars. On a phone Back and Next ride in `lt-action-bar`,
which carries the tile on the Appearance step so a fabric picked off the
wall shows where it was picked.

## Consequences

- Patch Settings → Appearance is unchanged and remains where an existing
  tile is changed. The tile drawing that was pasted into three pages is one
  `TilePreview` component, and the tile choice's payload is
  `lib/tileChoice.js`.
- `BundlePicker` and `MapLocationPicker` were built for pages with no form
  around them; their buttons now say `type="button"`. Inside the steps a
  fabric pick submitted the form.
- The e2e specs that open the form click through the steps.

## Revisit when

- A step grows a required field that depends on another step's answer. The
  per-step check assumes each step can be judged alone.
- People ask to resume a half-made patch. That needs storage this design
  deliberately does not have.
