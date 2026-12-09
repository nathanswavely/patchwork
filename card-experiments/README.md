# Card experiments (remove this folder before merge)

Screenshots for issue #572, the phone patch card's resting height. Taken
in headless Chromium with touch emulation at 390x844 and 360x740 against
the dev seed, with three patches edited: a six-paragraph description
(`long`), one line (`short`) and none (`none`). Not taken on a real iPhone.

- `before/` is main: `1-rest`, `2-extended`, `3-scrolled`, `4-back-at-rest`
  for each patch. In `*-long-1-rest` the card's top edge is above the
  screen.
- `after/` is this branch, same steps, plus the map view (`map-*`), a pull
  caught half way (`390-mid-drag`), a tap on Follow at rest while signed
  out (`390-follow-tapped-signed-out`) and the desktop panel
  (`desktop-1280`), which is unchanged.
- `scrim-options/` is the open question. `A` is a light scrim at rest that
  takes no touches (what the branch ships); `B` is no scrim at rest. Both
  use the full scrim once the card is pulled up, shown in
  `*-extended-full-scrim-both-options`.
- `capture.js` is the script that took them and made the assertions
  (`node capture.js <out-dir> <tag> [css-override]`, server on
  127.0.0.1:8080).
