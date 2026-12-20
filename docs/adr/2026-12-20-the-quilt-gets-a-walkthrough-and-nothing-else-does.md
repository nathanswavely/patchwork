# The quilt gets a walkthrough, and nothing else does

Date: 2026-12-20. Status: **accepted**; implemented. Decided by the owner
in a question-by-question review, from three sketches. Amends docs/adr/040
("panel, not wizard", and the intro card's full form); applies
docs/adr/068 (no feature tours) and
docs/adr/2026-12-11-the-quilt-draws-lean.md.

## Context

The feedback testers gave most often was that they did not understand the
quilt. They read it as a map of businesses, then found an artist on it and
could not say what they were looking at. The intro card answered a
different question (what this site is, and that nobody has to join), from
a corner of the screen, in prose about something it did not point at.

docs/adr/040 rules that training is carried by the interface itself and
that nothing blocks: "panel, not wizard". That holds wherever a label can
do the work. Events, Discover and a patch's page say what they are. The
quilt is the one screen whose meaning is not in any label on it: why a
square is a square and why two squares touch cannot be read off the page.

## Decision

1. **The quilt has a walkthrough: three cards, each pointing at the thing
   it describes on the real quilt.** A patch; two patches side by side;
   the switch between views. It says what a patch is, why patches sit
   together, and where the map and the list are. It explains the quilt and nothing else.
2. **No other page gets one.** A stop per page is the feature tour
   docs/adr/068 describes, which grows a section per release. A page that
   needs explaining is fixed in its own labels and empty states, as
   docs/adr/040 says.
3. **It shows the first time a browser opens the quilt, signed in or
   not**, and never over a page somebody was sent to. The flag is one
   unscoped key in the browser, as the intro card's is. It can be seen
   again from "How the quilt works": in the info sheet on a phone and the
   attribution strip on a wide screen.
4. **Every card can be skipped**, by its Skip, by Escape, or by a tap
   anywhere off the card. Skipping counts as seen.
5. **What it says is true of a quilt with no members yet.** "Patches pull
   closer to each other when they share people, events, and tags" is the
   placement affinity (`internal/handler/tree.go`) in a reader's words. An
   earlier draft said "share members"; on the reference quilt 112 of 132
   patches were unclaimed and three had more than one member, so a reader
   who checked would have found the sentence false.
6. **The intro card's full form is retired.** Two greetings in a row is
   one too many, the pitch it carried is the About page's to make, and
   Sign Up is in the bar. The one-line strip remains on every signed-out
   page except the quilt.
7. **It costs the quilt nothing.** One component and no library. It reads
   the position of elements already in the page once per card and draws
   one box whose shadow is the dimming. Nothing runs per frame, the quilt
   is not redrawn, and `QuiltCanvas.svelte` does not know it exists. Where
   it cannot find two patches side by side it shows nothing and tries
   again on the next visit.

## Considered and not chosen

- **Slides before the app.** They explain the quilt with a drawing of one
  while hiding the real one.
- **Hints as you go**, one after each action. Nothing blocks, but the
  second hint waits on a tap that the confused reader is the least likely
  to make.
- **A stop on Events and Discover.** Decision 2.

## Consequences

- This is the one place the app briefly takes the screen to explain
  itself. A second one needs a record of its own that says why a label
  could not do it.
- The cards make claims about the product. A change to what places
  patches (`tree.go`) changes card 2 in the same pull request, and one
  that made an address required would change card 1.
- A phone on a quilt with no published Label has no info button
  (docs/adr/023), so no way to see it again there.
