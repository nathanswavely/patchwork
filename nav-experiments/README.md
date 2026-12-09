# The quilt's name in the bar: options (GitHub issue 571)

**Temporary. Remove this whole directory before merge.** Nothing here is
shipped: each option is a stylesheet that `shoot.js` injects into the running
app, so the app's source carries no switch.

Measured on the quilt home with the instance name swapped in by the script.
"Cut" is how many pixels of the name do not fit. Before this branch the bar
carried a "+" when signed in; that is the first column.

| Name | Width | Who | Before | This branch (no "+") |
|---|---|---|---|---|
| Lancaster Patchwork | 390 | signed in | cut 2px | whole |
| Lancaster Patchwork | 360 | signed in | cut 32px | whole |
| Lancaster Patchwork | 390 | signed out | cut 36px | cut 36px |
| Lancaster Patchwork | 360 | signed out | cut 66px | cut 66px |
| Lancaster Arts Patchwork | 390 | signed in | cut 46px | whole |
| Lancaster Arts Patchwork | 360 | signed in | cut 76px | cut 24px |
| Lancaster Arts Patchwork | 390 | signed out | cut 80px | cut 80px |
| Lancaster Arts Patchwork | 360 | signed out | cut 110px | cut 110px |

Removing the "+" fixes every signed-in case but the long name at 360px. It
does nothing signed out, where there never was a "+": the name shares the
bar with the display button and Sign Up.

## Options (one PNG each, same eight cases)

| Option | What it does under 480px | Still cut |
|---|---|---|
| A, smaller type | 16.8px to 14px, tighter padding | signed out: short name at 360 (20px), long name at 390 (26px) and 360 (56px) |
| B, two lines | the name wraps to two lines at 15.2px when it does not fit; one line when it does | nothing |
| C, no icon | drops the quilt's icon from the switcher | every signed-out case (8 to 82px) |
| D, display button leaves the bar | signed out, the display menu moves elsewhere | signed out: short name at 360 (26px), long name at 390 and 360; long name signed in at 360 |
| E, no icon and smaller type | C and A together | long name signed out at 360 (30px) |

Trade-offs:

- **A** keeps the bar as it is and helps, but fixes only "Lancaster
  Patchwork" at 390 signed out. The wordmark at 14px is close to body size
  and stops reading as the quilt's name.
- **B** is the only one that shows the whole name in all eight cases, and it
  keeps the icon and the type close to full size. It costs a second line in
  a 56px bar (it fits: two lines are 34px), and the name sits differently
  signed out (two lines) and signed in (one), so it shifts when somebody
  signs in. A name too long for two lines would still be cut.
- **C** loses the quilt's own mark on the screen where it is the only
  branding, and is not enough alone.
- **D** fixes the live quilt's name at 390 signed out with no change to the
  name itself, but the display menu needs another home for signed-out
  readers (docs/adr/112 put it in the avatar's slot so it would not move at
  sign-up), and 360px is still cut.
- **E** is whole for the live name everywhere and for the seed's name except
  360 signed out, at the cost of both the icon and the size.

Re-run: start the app on http://127.0.0.1:8080 from a `-dev-sessions` seed,
then `node nav-experiments/shoot.js`.

## Also here

`label-sheet-390.png` and `label-sheet-360.png`: the Label sheet the mobile
quilt's info button opens, after its sentence was removed and the About link
added. Screenshots only, for the report; remove with the rest.
