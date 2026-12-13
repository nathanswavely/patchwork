import { fold } from './textMatch.js';

/**
 * WorkspaceSearch props, continued from the component's own comment.
 *
   * Search scope, for a context whose search may start narrower than its
   * whole corpus (discovery opened from My Quilt):
   *  - scopeLabel: the name of the narrower place being searched, or null.
   *    Set, a line stands with the field, "Searching in" and a chip naming
   *    the place with an X on it: under the field in the mobile takeover,
   *    at the head of the dropdown in the bar, which then opens on focus.
   *    Null draws nothing, so a search opened from the whole quilt looks as
   *    it always did. The chip is one place, so another quilt is another
   *    label and needs no second design.
   *  - onClearScope: the X. The caller drops the scope and hands back the
   *    wider provider and search; a new provider is fetched again, and an
   *    answer is only ever shown under the search function that asked.
   *  - widerLabel: what the search becomes without the chip. A query that
   *    matches nothing in the scope offers it as the bottom row, query
   *    kept, in place of the suggest row: "not in My Quilt" is not yet
   *    "not here".
   *  - emptyLabel / scopedPlaceholder: the no-matches line and the field's
   *    placeholder while scoped.
   *  - onOpen: called as the dropdown goes from closed to open, which is
   *    where the caller sets the scope from wherever the person stands.
   *
   * Picker extras, for callers choosing a thing rather than going to it:
   *  - onSelect: replaces navigation — the chosen item is handed back
   *    instead of being followed. An item may also carry disabled:true,
   *    which shows it and refuses it (a patch that isn't accepting event
   *    suggestions is worth seeing; silence would read as "not here").
   *  - alwaysSuggest: keeps the bottom row on screen even when results
   *    exist. Discovery deliberately hides it until a query matches
   *    nothing — there, it is how someone learns their group isn't here —
   *    but a picker whose whole job is choosing a patch should always
   *    offer making one.
   *  - variant="picker": a form field in a page rather than the bar's
   *    search — rectangular, no magnifying glass, no '/' badge, and a
   *    dropdown free to be wider than the field it hangs off. The bar's
   *    posture assumes a 420px field: pinned to a narrow one, the flex
   *    row collapses every result's name to an ellipsis and leaves only
   *    its description showing.
   *  - matchField: pins the dropdown to the field's own width instead of
   *    letting it grow past one edge. The widening above assumes free room
   *    beside the field; inside a scrolling box — a modal, a panel — there
   *    is none, and the overflow is clipped rather than overlaid, because
   *    `overflow-y: auto` computes `overflow-x` to `auto` too. Pass it
   *    wherever an ancestor scrolls, and give the field the room instead.
   *  - browse: opens on the corpus itself, before anything is typed, so
   *    focusing the field shows what there is to choose from. Search must
   *    not do this — the whole quilt dumped under the bar is noise — but a
   *    picker standing in for a <select> must: someone with three patches to
   *    choose between should not have to guess a name to see the three. The
   *    bottom suggest/action rows still wait for a query; they answer "not
   *    here", which an untyped corpus hasn't been asked yet.
   *  - inputId: puts an id on the field so a form's <label for> can name it.
   *    The bar's search is its own landmark and needs none; a picker sitting
   *    in a labelled form row is a form control like any other.
   *  - shortcut={false}: gives up the '/' focus key. Several pickers on a
   *    page would otherwise all bind it and fight over the global bar's.
   *    Implied by variant="picker" — a slash shortcut into one of nine
   *    fields on a page means nothing.
 */

// The local corpus's matches for a typed query, merged with the server's
// matches for exactly that query, in the caller's group order.
export function matchResults(trimmed, items, search, remote, typeOrder) {
  // Diacritic-folded match: "tornado" finds Tornādo Tornädo. The server's
  // matches are its own (search.go says what LIKE folds and what it does
  // not), so they are not filtered a second time here.
  const q = fold(trimmed);
  const local = (items || []).filter(i =>
    fold(i.label).includes(q) || fold(i.sublabel).includes(q)
  );
  const fromServer = search && remote.q === trimmed && remote.by === search ? remote.items : [];
  const merged = [...fromServer, ...local];
  if (typeOrder) {
    const rank = (t) => {
      const i = typeOrder.indexOf(t);
      return i < 0 ? typeOrder.length : i;
    };
    merged.sort((a, b) => rank(a.type) - rank(b.type));
  }
  return merged.slice(0, 12);
}

// Grouped for display, preserving result order within groups.
export function groupByType(results) {
  const groups = new Map();
  for (const r of results) {
    if (!groups.has(r.type)) groups.set(r.type, []);
    groups.get(r.type).push(r);
  }
  return [...groups.entries()];
}
