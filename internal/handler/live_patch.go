package handler

// onLivePatch is a WHERE clause tail that keeps a row only while the patch it
// belongs to is live: active or unclaimed, and not removed. nodeIDCol names
// the row's patch id as the surrounding query can, such as
// "governance_docs.node_id".
//
// A route that looks a thing up by its own id never passes through a slug,
// and every slug-based route already refuses an archived or removed patch
// (docs/adr/034). Without this, the id was a way around that refusal.
func onLivePatch(nodeIDCol string) string {
	return ` AND EXISTS (SELECT 1 FROM nodes lp WHERE lp.id = ` + nodeIDCol +
		` AND lp.status IN ('active','unclaimed') AND lp.removed_at IS NULL)`
}
