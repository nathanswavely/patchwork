# An email wears the patch's block

Status: accepted

## Context

Notification emails did not look like they came from the quilt. The sender
was a bare address, the subject put the patch's name in brackets and then
said it again in the title, the button was a purple the app uses nowhere,
and nothing in the message was drawn the way the quilt draws anything. The
footer told every recipient they were a member of the patch, including
followers and people mailed about no patch at all.

Two layouts were mocked up: the quilt's icon heading every email, or the
patch's own block heading it with the quilt signing off at the foot. The
maintainer chose the second.

## Decision

- **The patch leads.** An email about a patch is headed by that patch's
  block and name; the quilt's icon and name sit at the foot beside the
  link to notification settings. An email about no patch is headed by the
  quilt's icon and name instead.
- **The block is served as a PNG.** Mail clients run no script and most
  refuse SVG, so `GET /api/v1/nodes/{slug}/tile.png` and
  `GET /api/v1/instance/icon.png` draw in Go (`internal/handler/tile_png.go`)
  with the standard library alone. The patch route answers for exactly the
  patches `GET /api/v1/nodes/{slug}` answers for, a private one included,
  because the block is what its page already shows. Nothing is stored.
- **One Pinwheel, not two.** The curated blocks and palettes reach Go as
  `internal/handler/tile_blocks.json`, generated from the frontend's own
  renderers by `web/src/test/the-server-draws-the-same-blocks.test.js`,
  which fails when the file is stale. The rule for which block, rotation
  and fabrics a patch gets is ported by hand and pinned to the frontend's
  answers by `TestTheServerPicksTheBlockTheQuiltPicks`. The viewer's muted
  color mode (docs/adr/112) does not apply: an email has no viewer setting.
- **One template.** `internal/mail.Build` writes the whole message: the
  quilt's name before a bare sender address, an encoded subject, a Date and
  Message-ID, and a text part beside the HTML one. Its colors are Liquid
  Textile's light token values written out, as the events embed does.
- **The subject names the patch once.** The bracketed patch name is added
  only when the title does not already contain it.

## Not done here

The sign-in link, patch invitations, intro emails, the claim email and the
account notices are still built where they were, mostly as plain text.
They can move onto `mail.Build` one at a time; the sign-in link lives in
`internal/auth` and is a pull request of its own.

The picture a mail app shows beside the sender is not something the
message controls. It needs BIMI: an enforced DMARC policy and a paid mark
certificate, and not every client shows it then.
