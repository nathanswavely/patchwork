package handler

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"log"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// UpdateNode handles PATCH /api/v1/nodes/{slug}.
func UpdateNode(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Check permissions: admin on node or global admin.
		if user.Role != "admin" && !userHasNodeRole(db, user.ID, nodeID, "admin") {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}

		var req map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		allowedFields := map[string]bool{
			"name": true, "description": true,
			"latitude": true, "longitude": true, "address": true,
			"timezone": true,
			"website":  true, "links": true, "visibility": true,
			"appearance": true, "accept_event_suggestions": true,
			"notice_posting": true, "notice_replies_default": true,
			"public_member_list":       true,
			"public_governance_record": true,
			"image_url":                true, "image_alt": true,
			"moved_to": true, "founded_at": true,
			"nonprofit": true,
			"ai_use":    true, "image_ai": true, "ai_work": true,
			"added_by_hidden": true,
		}

		// The address, asked first so a refused one refuses the whole edit
		// (docs/adr/2026-12-07-a-patch-can-change-its-address.md).
		newSlug, slugStatus, slugMsg := slugChangeFor(db, nodeID, slug, req)
		if slugStatus != 0 {
			writeJSONError(w, slugStatus, slugMsg)
			return
		}

		// When the group started (docs/adr/098). A date, never in the
		// future: it caps the voting tenure a patch may require, so a date
		// ahead of today would ask nothing of anyone until it arrived. ""
		// clears it back to "started with its row".
		if raw, present := req["founded_at"]; present {
			v, _ := raw.(string)
			if v = strings.TrimSpace(v); v == "" {
				req["founded_at"] = nil
			} else if msg := validateFoundedAt(v); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			} else {
				req["founded_at"] = v
			}
		}

		// The moved-to pointer (docs/adr/090). Checked here, at the one write
		// path a patch has, because it renders as an href on the patch's own
		// page and on its card — the rule events.event_url follows
		// (docs/adr/079), plus the clause that a new home cannot be this
		// quilt. "" clears the pointer: a move called off is a move undone.
		// Website and links render as hrefs too, and are checked the same
		// way (node_links.go). A wrong shape is refused, never skipped: the
		// links column used to store whatever JSON it was sent.
		if raw, present := req["website"]; present {
			v, ok := raw.(string)
			if !ok && raw != nil {
				writeJSONError(w, http.StatusBadRequest, "website must be a link")
				return
			}
			v, msg := normalizeLinkURL(v)
			if msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			req["website"] = v
		}
		if raw, present := req["links"]; present {
			links, msg := nodeLinksFromJSON(raw)
			if msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			req["links"] = links
		}

		if raw, present := req["moved_to"]; present {
			v, _ := raw.(string)
			if msg := validateMovedTo(v); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			if v = strings.TrimSpace(v); v == "" {
				req["moved_to"] = nil
			} else {
				req["moved_to"] = v
			}
		}

		// Where this patch keeps time (docs/adr/045). Every event it hosts
		// inherits it unless the event says otherwise, and a zoneless feed
		// it attaches is read in it — so a name that doesn't resolve would
		// quietly move a whole calendar. "" clears it back to inheriting
		// the instance's.
		//
		// Changing it changes what every inheriting event *says*, and that
		// is never done in silence: see node_timezone.go, and the 409
		// below.
		var zonePlan *zoneChange
		if raw, present := req["timezone"]; present {
			tz, _ := raw.(string)
			tz = strings.TrimSpace(tz)
			if tz != "" && !settings.ValidTimezone(tz) {
				writeJSONError(w, http.StatusBadRequest, settings.BadTimezoneMessage)
				return
			}

			var storedZone string
			if err := db.QueryRow(`SELECT COALESCE(timezone,'') FROM nodes WHERE id = ?`, nodeID).Scan(&storedZone); err != nil && err != sql.ErrNoRows {
				log.Printf("update node: read stored timezone for %s: %v", nodeID, err)
				http.Error(w, `{"error":"failed to update node"}`, http.StatusInternalServerError)
				return
			}
			if strings.TrimSpace(storedZone) != tz {
				plan, err := planZoneChange(db, nodeID, storedZone, tz)
				if err != nil {
					http.Error(w, `{"error":"failed to read this patch's calendar"}`, http.StatusInternalServerError)
					return
				}
				if plan != nil {
					mode, _ := req["timezone_events"].(string)
					mode = strings.TrimSpace(mode)
					if mode != zoneKeepClock && mode != zoneKeepInstant {
						// Do not guess. The two answers move twenty people
						// to the wrong day in opposite directions, and only
						// the person who typed the times knows which one
						// they meant.
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusConflict)
						subject := "events follow"
						if plan.EventsAffected == 1 {
							subject = "event follows"
						}
						if err := json.NewEncoder(w).Encode(map[string]interface{}{
							"error": fmt.Sprintf(
								"%d %s this patch's timezone and would read as a different time. Say whether to keep their clock times or leave them where they are.",
								plan.EventsAffected, subject),
							"code":            "timezone_events_undecided",
							"from":            plan.From,
							"to":              plan.To,
							"events_affected": plan.EventsAffected,
							"choices":         []string{zoneKeepClock, zoneKeepInstant},
						}); err != nil {
							log.Printf("update node: writing the answer: %v", err)
						}
						return
					}
					plan.Mode = mode
					zonePlan = plan
				}
			}

			if tz == "" {
				req["timezone"] = nil
			} else {
				req["timezone"] = tz
			}
		}

		// Same for visibility, which is editable here and CHECK-constrained
		// like the rest. membership_policy is not in allowedFields, so it has
		// no equivalent on this path.
		if raw, present := req["visibility"]; present {
			v, _ := raw.(string)
			if !oneOf(v, nodeVisibilities) {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("visibility must be one of %s",
					strings.Join(nodeVisibilities, ", ")))
				return
			}
		}

		// The noticeboard's posting policy (docs/adr/081): checked here so a
		// bad value is a 400, not the CHECK constraint's 500.
		if raw, present := req["notice_posting"]; present {
			v, _ := raw.(string)
			if v != "admins" && v != "members" {
				http.Error(w, `{"error":"notice_posting must be admins or members"}`, http.StatusBadRequest)
				return
			}
		}
		if raw, present := req["notice_replies_default"]; present {
			if _, isBool := raw.(bool); !isBool {
				http.Error(w, `{"error":"notice_replies_default must be true or false"}`, http.StatusBadRequest)
				return
			}
		}
		// Whether AI made the description and the image
		// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md). Absent
		// keeps the stored answer. A cleared image takes its answer with it,
		// so no label is left standing on a picture that is gone.
		aiFields := []string{"ai_use", "image_ai"}
		if raw, present := req["image_url"]; present {
			if u, _ := raw.(string); strings.TrimSpace(u) == "" {
				req["image_ai"] = nil
				aiFields = aiFields[:1]
			}
		}
		for _, field := range aiFields {
			if msg := checkPatchedAIAnswer(db, field, req); msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
		}
		// Whether the patch's work relies heavily on AI: true, false, or null
		// for not stated. An unclaimed patch carries no declaration
		// (docs/adr/039 holds it carries no governance either); the claim
		// is where it is first asked. A change is audited on its own line
		// below, so a patch cannot quietly drop the badge.
		var aiWorkBefore *bool
		aiWorkChanged := false
		if raw, present := req["ai_work"]; present {
			if _, isBool := raw.(bool); raw != nil && !isBool {
				http.Error(w, `{"error":"ai_work must be true, false or null"}`, http.StatusBadRequest)
				return
			}
			var status string
			if err := db.QueryRow("SELECT status, ai_work FROM nodes WHERE id = ?", nodeID).Scan(&status, &aiWorkBefore); err != nil {
				http.Error(w, `{"error":"failed to read node"}`, http.StatusInternalServerError)
				return
			}
			if status == "unclaimed" {
				http.Error(w, `{"error":"an unclaimed patch carries no AI work declaration; whoever claims it answers"}`, http.StatusBadRequest)
				return
			}
			after, _ := raw.(bool)
			aiWorkChanged = (aiWorkBefore == nil) != (raw == nil) || (aiWorkBefore != nil && raw != nil && *aiWorkBefore != after)
		}
		// Whether the patch's adder is named on their own profile
		// (docs/adr/2026-12-05-credit-is-for-adding-never-for-owning.md,
		// decision 6). The owner's to refuse, so it is a plain setting under
		// this handler's gate. Omitted means unchanged: the settings form
		// spreads the node back into a wholesale PATCH. Nobody is notified;
		// the change is audited on its own line below, like ai_work.
		var addedByHiddenBefore bool
		addedByHiddenChanged := false
		if raw, present := req["added_by_hidden"]; present {
			after, isBool := raw.(bool)
			if !isBool {
				http.Error(w, `{"error":"added_by_hidden must be true or false"}`, http.StatusBadRequest)
				return
			}
			var status string
			if err := db.QueryRow("SELECT status, added_by_hidden FROM nodes WHERE id = ?", nodeID).Scan(&status, &addedByHiddenBefore); err != nil {
				http.Error(w, `{"error":"failed to read node"}`, http.StatusInternalServerError)
				return
			}
			// Refused while nobody runs the patch, as ai_work is: the
			// choice is the owner's, and whoever else may edit an unclaimed
			// listing must not be able to take a person's credit away.
			if status == "unclaimed" && after != addedByHiddenBefore {
				http.Error(w, `{"error":"an unclaimed patch has no owner to hide who added it"}`, http.StatusBadRequest)
				return
			}
			addedByHiddenChanged = addedByHiddenBefore != after
		}
		// Whether the organisation says it is a nonprofit (#448): a bool, so
		// a stray string is a 400 rather than the CHECK constraint's 500.
		if raw, present := req["nonprofit"]; present {
			if _, isBool := raw.(bool); !isBool {
				http.Error(w, `{"error":"nonprofit must be true or false"}`, http.StatusBadRequest)
				return
			}
		}

		// Who appears in the public member list (docs/adr/095). Checked here
		// for the same reason notice_posting is — a bad value should be a
		// 400 and not the CHECK constraint's 500 — and this is the only
		// write path, so this is the only place it can be checked.
		if raw, present := req["public_member_list"]; present {
			v, _ := raw.(string)
			if !oneOf(v, publicMemberListStates) {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("public_member_list must be one of %s",
					strings.Join(publicMemberListStates, ", ")))
				return
			}
		}

		// The sibling control, checked in the same place and for the same
		// reason (docs/adr/2026-09-18-the-default-should-match-the-assumption.md).
		if raw, present := req["public_governance_record"]; present {
			v, _ := raw.(string)
			if !oneOf(v, publicGovernanceRecordStates) {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("public_governance_record must be one of %s",
					strings.Join(publicGovernanceRecordStates, ", ")))
				return
			}
		}

		if msg := checkPatchedImage(db, "nodes", nodeID, req); msg != "" {
			writeJSONError(w, http.StatusBadRequest, msg)
			return
		}

		var setClauses []string
		var args []interface{}
		tagsUpdated := false
		for field, val := range req {
			// tags live in node_tags, not a nodes column. Validate against
			// the vocabulary and replace the set; array order is the stored
			// (priority) order. Instance admins pass the permission check
			// above by design — they may seed any patch's tags, and a patch
			// admin's later edit simply wins (docs/adr/021).
			if field == "tags" {
				rawList, ok := val.([]interface{})
				if !ok {
					http.Error(w, `{"error":"tags must be an array of tag names"}`, http.StatusBadRequest)
					return
				}
				names := make([]string, 0, len(rawList))
				for _, rv := range rawList {
					name, ok := rv.(string)
					if !ok {
						http.Error(w, `{"error":"tags must be an array of tag names"}`, http.StatusBadRequest)
						return
					}
					names = append(names, name)
				}
				tagIDs, unknownTag := resolveTagIDs(db, names)
				if unknownTag != "" {
					writeJSONError(w, http.StatusBadRequest, "unknown tag: "+unknownTag)
					return
				}
				// Scoped to approved tags, so this wholesale replace cannot
				// delete a suggestion the form never knew about
				// (docs/adr/114).
				if err := setNodeTags(db, nodeID, tagIDs); err != nil {
					http.Error(w, `{"error":"failed to update tags"}`, http.StatusInternalServerError)
					return
				}
				tagsUpdated = true
				continue
			}
			if field == "suggest_tags" {
				rawList, ok := val.([]interface{})
				if !ok {
					http.Error(w, `{"error":"suggest_tags must be an array of tag names"}`, http.StatusBadRequest)
					return
				}
				names := make([]string, 0, len(rawList))
				for _, rv := range rawList {
					name, ok := rv.(string)
					if !ok {
						http.Error(w, `{"error":"suggest_tags must be an array of tag names"}`, http.StatusBadRequest)
						return
					}
					names = append(names, name)
				}
				coined, serr := suggestTagsForNode(db, nodeID, user.ID, names)
				if serr != "" {
					writeJSONError(w, http.StatusBadRequest, serr)
					return
				}
				if coined > 0 {
					notifyAdminsOfTagSuggestion(strings.Join(names, ", "), user.ID)
				}
				tagsUpdated = true
				continue
			}
			if !allowedFields[field] {
				continue
			}
			// links is stored as a JSON string in the DB
			if field == "links" {
				linksBytes, err := json.Marshal(val)
				if err != nil {
					continue
				}
				setClauses = append(setClauses, field+" = ?")
				args = append(args, string(linksBytes))
				continue
			}
			// latitude/longitude drive the map marker. A number in range sets
			// the position; an explicit null clears it (unset position = off
			// the map — there is no show_on_map flag). Out-of-range or
			// non-numeric values are rejected, not stored.
			if field == "latitude" || field == "longitude" {
				coord, err := validateCoordinate(field, val)
				if err != nil {
					writeJSONError(w, http.StatusBadRequest, err.Error())
					return
				}
				setClauses = append(setClauses, field+" = ?")
				args = append(args, coord)
				continue
			}
			// appearance is shape-validated and stored as canonical JSON
			// (or NULL when cleared back to unset).
			if field == "appearance" {
				apStr, err := normalizeAppearance(val)
				if err != nil {
					writeJSONError(w, http.StatusBadRequest, err.Error())
					return
				}
				setClauses = append(setClauses, field+" = ?")
				args = append(args, apStr)
				continue
			}
			setClauses = append(setClauses, field+" = ?")
			args = append(args, val)
		}

		if len(setClauses) == 0 && !tagsUpdated && newSlug == "" {
			http.Error(w, `{"error":"no valid fields to update"}`, http.StatusBadRequest)
			return
		}

		setClauses = append(setClauses, "updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now')")
		args = append(args, nodeID)

		_, err := db.Exec(
			fmt.Sprintf("UPDATE nodes SET %s WHERE id = ?", strings.Join(setClauses, ", ")),
			args...,
		)
		if err != nil {
			http.Error(w, `{"error":"failed to update node"}`, http.StatusInternalServerError)
			return
		}

		if newSlug != "" && !changeNodeSlug(w, r, db, user, nodeID, slug, newSlug) {
			return
		}

		// The events move only once the patch's own row says where it
		// keeps time — see applyZoneChange on which half-state is
		// survivable.
		if zonePlan != nil {
			if err := applyZoneChange(db, zonePlan); err != nil {
				http.Error(w, `{"error":"the timezone saved, but this patch's events could not be moved"}`, http.StatusInternalServerError)
				return
			}
		}

		// Which settings this edit touched, by name.
		//
		// This logged a literal "{}" and the comment three lines down already
		// said what that costs: the entry "cannot tell a patch that renamed
		// itself from one that moved four rehearsals by five hours". The bill
		// came due when the September migration retracted public_member_list
		// on every patch. Its own note accepts that some patches had chosen
		// `everyone` deliberately and are being overridden, says they "cannot
		// be identified: node.update is audited with an empty '{}' detail",
		// and hands the telling to the operator — who had no way to produce
		// the list, because this line had thrown it away.
		//
		// Field names only, never values. The question is which control moved,
		// and the values here run to whole descriptions and appearance blobs;
		// an audit row is not the place to copy them. Sorted so two edits of
		// the same fields read the same.
		without := actingWithoutRole(db, user, nodeID)
		auth.LogAuditEventJSON(db, user.ID, "node.update", "node", nodeID,
			reachDetail(changedFields(req, allowedFields), without), clientIP(r))
		if aiWorkChanged {
			auth.LogAuditEventJSON(db, user.ID, "node.ai_work_set", "node", nodeID,
				reachDetail(map[string]any{"from": aiWorkBefore, "to": req["ai_work"]}, without), clientIP(r))
		}
		if addedByHiddenChanged {
			auth.LogAuditEventJSON(db, user.ID, "node.added_by_hidden_set", "node", nodeID,
				reachDetail(map[string]any{"from": addedByHiddenBefore, "to": req["added_by_hidden"]}, without), clientIP(r))
		}
		if zonePlan != nil {
			// Its own entry, because "node.update" with an empty detail
			// blob cannot tell a patch that renamed itself from one that
			// moved four rehearsals by five hours.
			auth.LogAuditEventJSON(db, user.ID, "node.timezone", "node", nodeID, reachDetail(map[string]any{
				"from": zonePlan.From, "to": zonePlan.To, "mode": zonePlan.Mode,
				"events_affected": zonePlan.EventsAffected, "events_moved": zonePlan.EventsMoved,
			}, without), clientIP(r))
		}

		var n model.Node
		var linksJSON, fpJSON, gcJSON, apJSON string
		if err := db.QueryRow(
			`SELECT id, owner_id, name, slug, description, latitude, longitude, address, COALESCE(timezone,'') AS timezone, website, COALESCE(image_url,''), COALESCE(image_alt,''), COALESCE(links,'[]'), COALESCE(follower_permissions,'{}'), COALESCE(governance_config,'{}'), visibility, membership_policy, COALESCE(appearance,''), notice_posting, notice_replies_default, COALESCE(moved_to,''), founded_at, nonprofit, ai_use, image_ai, ai_work, created_at, updated_at
			 FROM nodes WHERE id = ?`, nodeID,
		).Scan(&n.ID, &n.OwnerID, &n.Name, &n.Slug, &n.Description, &n.Latitude, &n.Longitude, &n.Address, &n.Timezone, &n.Website, &n.ImageURL, &n.ImageAlt, &linksJSON, &fpJSON, &gcJSON, &n.Visibility, &n.MembershipPolicy, &apJSON, &n.NoticePosting, &n.NoticeRepliesDefault, &n.MovedTo, &n.FoundedAt, &n.Nonprofit, &n.AIUse, &n.ImageAI, &n.AIWork, &n.CreatedAt, &n.UpdatedAt); err != nil {
			// The change is already saved; answering 500 would say it was not.
			log.Printf("update node %s: read the node back: %v", nodeID, err)
			n.ID = nodeID
		}
		scanNodeLinks(linksJSON, &n)
		scanFollowerPermissions(fpJSON, &n)
		scanGovernanceConfig(gcJSON, &n)
		scanAppearance(apJSON, &n)
		n.Tags = nodeTagNames(db, nodeID)
		n.PendingTags = nodePendingTagNames(db, nodeID)

		w.Header().Set("Content-Type", "application/json")
		if zonePlan == nil {
			if err := json.NewEncoder(w).Encode(n); err != nil {
				log.Printf("update node: writing the answer: %v", err)
			}
			return
		}
		// The node stays at the top level — every existing caller decodes
		// it straight into a Node — and the report rides alongside it, so
		// the page that asked the question can say what the answer did.
		body, err := json.Marshal(n)
		if err != nil {
			if err := json.NewEncoder(w).Encode(n); err != nil {
				log.Printf("update node: writing the answer: %v", err)
			}
			return
		}
		var merged map[string]json.RawMessage
		if err := json.Unmarshal(body, &merged); err != nil {
			if err := json.NewEncoder(w).Encode(n); err != nil {
				log.Printf("update node: writing the answer: %v", err)
			}
			return
		}
		if raw, err := json.Marshal(zonePlan); err == nil {
			merged["timezone_change"] = raw
		}
		if err := json.NewEncoder(w).Encode(merged); err != nil {
			log.Printf("update node: writing the answer: %v", err)
		}
	}
}

// DeleteNode handles DELETE /api/v1/nodes/{slug}.
func DeleteNode(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		slug := r.PathValue("slug")

		nodeID := NodeIDFromSlug(db, slug)
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}

		// Require admin role on node or global admin.
		if user.Role != "admin" && !userHasNodeRole(db, user.ID, nodeID, "admin") {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}

		// archived_from remembers what restore returns the patch to
		// (docs/adr/034); the RHS status reads the pre-update row.
		_, err := db.Exec("UPDATE nodes SET archived_from = status, status = 'archived', updated_at = strftime('%Y-%m-%dT%H:%M:%fZ', 'now') WHERE id = ?", nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to archive node"}`, http.StatusInternalServerError)
			return
		}

		auth.LogAuditEventJSON(db, user.ID, "node.delete", "node", nodeID,
			reachDetail(nil, actingWithoutRole(db, user, nodeID)), clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": "ok"}); err != nil {
			log.Printf("delete node: writing the answer: %v", err)
		}
	}
}

// changedFields is the JSON detail for a node.update audit entry: the
// allowed field names the request actually carried, sorted.
//
// Only allowed ones, because an unknown key is ignored by the update and
// recording it would claim an edit that never happened.
func changedFields(req map[string]interface{}, allowed map[string]bool) map[string]any {
	var names []string
	for k := range req {
		if allowed[k] {
			names = append(names, k)
		}
	}
	if len(names) == 0 {
		return nil
	}
	sort.Strings(names)
	return map[string]any{"fields": names}
}

// writeNodeNotFound answers a slug this endpoint will not serve.
//
// Still a 404, and still one for almost everybody: docs/adr/034 makes the
// refusal of an archived patch absolute on every slug route, and that does
// not change. What changes is what the patch's own admin is told.
//
// A printmaker archived a duplicate of her press by accident. A year later
// she found it in her personal export, still carrying an election, and every
// door she tried said the patch did not exist. She was its admin, and the
// only fact she needed was the one the product was withholding from the one
// person it could not be withheld from for anybody's protection: it is here,
// it is archived, and an instance admin is who brings it back.
//
// The extra field is only ever sent to an active admin of that patch or an
// instance admin, so a stranger probing slugs learns exactly what they
// learned before.
func writeNodeNotFound(db *database.DB, w http.ResponseWriter, viewer *model.User, slug string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotFound)

	if viewer != nil {
		var id, name string
		err := db.QueryRow(
			`SELECT id, name FROM nodes WHERE slug = ? AND status = 'archived' AND removed_at IS NULL`, slug,
		).Scan(&id, &name)
		if err == nil && (viewer.ActsAsInstanceAdmin() || userHasNodeRole(db, viewer.ID, id, "admin")) {
			if err := json.NewEncoder(w).Encode(map[string]interface{}{
				"error":    "patch archived",
				"archived": true,
				"name":     name,
			}); err != nil {
				log.Printf("node not found: writing the answer: %v", err)
			}
			return
		}
	}
	if err := json.NewEncoder(w).Encode(map[string]string{"error": "node not found"}); err != nil {
		log.Printf("node not found: writing the answer: %v", err)
	}
}
