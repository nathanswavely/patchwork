package handler

import (
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
	"github.com/patchwork-toolkit/patchwork/internal/settings"
)

// Quilt settings (docs/adr/014): community identity — name, description,
// icon — is database state editable by the instance admin; deployment
// concerns stay in patchwork.yaml.

// isJSONNull reports whether a raw field was sent as the literal null,
// which every override on this endpoint reads as "clear this and let
// patchwork.yaml speak again".
func isJSONNull(raw json.RawMessage) bool {
	return strings.TrimSpace(string(raw)) == "null"
}

// iconState describes the effective quilt icon for API responses: the
// design that is being served, and whether an admin drafted it or the
// quilt was assigned one (docs/adr/043).
type iconState struct {
	Chosen bool       `json:"chosen"`
	Design iconDesign `json:"design"`
}

func currentIconState(db *database.DB, cfg *config.Config) iconState {
	if raw, ok := settings.Get(db, settings.KeyIconDesign); ok && raw != "" {
		if d, valid := parseIconDesign(raw); valid {
			return iconState{Chosen: true, Design: d}
		}
	}
	return iconState{Design: iconDesign{
		Block:  startersByKey[assignedStarter(settings.EffectiveName(db, cfg))],
		Bundle: defaultBundle(cfg.Branding.Color),
	}}
}

// AdminGetSettings handles GET /api/v1/admin/settings.
func AdminGetSettings(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, nameOverridden := settings.Get(db, settings.KeyName)
		_, descOverridden := settings.Get(db, settings.KeyDescription)
		hideAmended, _ := settings.Get(db, settings.KeyHideAmendedLinings)
		_, tzOverridden := settings.Get(db, settings.KeyTimezone)

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]interface{}{
			"name":                   settings.EffectiveName(db, cfg),
			"description":            settings.EffectiveDescription(db, cfg),
			"domain":                 cfg.Instance.Domain,
			"name_overridden":        nameOverridden,
			"description_overridden": descOverridden,
			"hide_amended_linings":   hideAmended == "true",
			// Where this quilt keeps time (docs/adr/045) — the rung an
			// event's zone falls through to when neither it nor its patch
			// names one. Editable here because getting it wrong shows up
			// as every event being hours off, and that should not wait on
			// a redeploy.
			"timezone":            settings.EffectiveTimezone(db),
			"timezone_overridden": tzOverridden,
			"timezone_configured": cfg.Timezone(),
			"icon":                currentIconState(db, cfg),
			"icon_starters":       starters,
			// Visitor counting (docs/adr/2026-09-18-counting-visitors-without-watching-anyone.md).
			// Off until an admin turns it on; the privacy policy says which.
			"usage_stats": settings.UsageStatsEnabled(db),
			// Whether posts are asked if AI made them
			// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
			"ai_disclosure": settings.AIDisclosure(db),
			// New accounts by invitation only
			// (docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md).
			"invite_only": settings.InviteOnly(db),
			// The patch newcomers are offered, and whether they are being
			// offered it (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md).
			"home_patch": adminHomePatch(db),
			// Checking for a newer release once a day
			// (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md).
			// Off until an admin turns it on.
			"update_check": settings.UpdateCheckEnabled(db),
		})
	}
}

// AdminUpdateSettings handles PATCH /api/v1/admin/settings.
func AdminUpdateSettings(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		adminUser := middleware.UserFromContext(r.Context())

		var req struct {
			// Name and Description carry the same three-way contract as
			// IconDesign: absent leaves the setting alone, a string sets the
			// override, and explicit null clears it so patchwork.yaml is
			// authoritative again. Raw so absent and null stay
			// distinguishable — a *string collapses them.
			Name        json.RawMessage `json:"name"`
			Description json.RawMessage `json:"description"`
			// IconDesign is a drafted block plus its fabrics; explicit
			// null clears it and the quilt goes back to an assigned block
			// (docs/adr/043). Raw so absent and null stay distinguishable.
			IconDesign json.RawMessage `json:"icon_design"`
			// Quilt policy: hide amended-lining patches from discovery for
			// everyone (docs/adr/037).
			HideAmendedLinings *bool `json:"hide_amended_linings"`
			// The quilt's zone (docs/adr/045). Empty string clears the
			// override and falls back to geographic.timezone.
			//
			// Changing it changes what every *inheriting* event on every
			// patch says, so it is never done in silence: see
			// instance_timezone.go, and the 409 below. TimezoneEvents is
			// the answer to that refusal.
			Timezone       *string `json:"timezone"`
			TimezoneEvents string  `json:"timezone_events"`
			// Count page views and daily visitors on the server
			// (docs/adr/2026-09-18-counting-visitors-without-watching-anyone.md).
			// Audited on its own line: turning it on is the one act here
			// that changes what the site keeps about people.
			UsageStats *bool `json:"usage_stats"`
			// "off", "optional" or "required"
			// (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
			// The AI page renders its disclosure paragraph from it.
			AIDisclosure *string `json:"ai_disclosure"`
			// Whether a new account needs an invite link
			// (docs/adr/2026-12-04-a-quilt-can-take-new-accounts-by-invitation-only.md).
			// Audited on its own line: it decides who can join the quilt.
			InviteOnly *bool `json:"invite_only"`
			// The home patch, by slug; "" clears it
			// (docs/adr/2026-12-09-a-quilt-can-name-one-patch-to-start-in.md).
			HomePatch *string `json:"home_patch"`
			// Fetch the release source's release.json once a day
			// (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md).
			// Audited on its own line: turning it on is the one act here
			// that makes the server call a machine nobody attached.
			UpdateCheck *bool `json:"update_check"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		// Refused before anything is written, so a bad mode never leaves
		// half a settings change behind.
		if req.AIDisclosure != nil && !settings.ValidAIDisclosure(*req.AIDisclosure) {
			http.Error(w, `{"error":"ai_disclosure must be off, optional or required"}`, http.StatusBadRequest)
			return
		}
		// Resolved and checked before anything is written, like the mode
		// above. A patch that would not be offered is refused with the
		// reason, so no setting is saved that silently does nothing.
		homePatchID := ""
		if req.HomePatch != nil {
			if slug := strings.TrimSpace(*req.HomePatch); slug != "" {
				if err := db.QueryRow("SELECT id FROM nodes WHERE slug = ? AND removed_at IS NULL", slug).Scan(&homePatchID); err != nil {
					writeJSONError(w, http.StatusBadRequest, "no patch has that address")
					return
				}
				if _, reason := homePatchReason(db, homePatchID); reason != "" {
					writeJSONError(w, http.StatusBadRequest, "Newcomers cannot be offered it: "+homePatchReasonText[reason]+".")
					return
				}
			}
		}

		if len(req.Name) > 0 {
			if isJSONNull(req.Name) {
				if err := settings.Unset(db, settings.KeyName); err != nil {
					http.Error(w, `{"error":"failed to reset the name"}`, http.StatusInternalServerError)
					return
				}
			} else {
				var raw string
				if err := json.Unmarshal(req.Name, &raw); err != nil {
					http.Error(w, `{"error":"invalid name"}`, http.StatusBadRequest)
					return
				}
				name := strings.TrimSpace(raw)
				if name == "" {
					http.Error(w, `{"error":"name cannot be empty"}`, http.StatusBadRequest)
					return
				}
				if len(name) > 100 {
					http.Error(w, `{"error":"name must be 100 characters or fewer"}`, http.StatusBadRequest)
					return
				}
				if err := settings.Set(db, settings.KeyName, name); err != nil {
					http.Error(w, `{"error":"failed to save name"}`, http.StatusInternalServerError)
					return
				}
			}
		}

		if len(req.Description) > 0 {
			// An empty description resets rather than storing "": Get already
			// treats a blank value as absent, so a stored empty string is a
			// row that claims an override the reader never sees.
			desc := ""
			if !isJSONNull(req.Description) {
				var raw string
				if err := json.Unmarshal(req.Description, &raw); err != nil {
					http.Error(w, `{"error":"invalid description"}`, http.StatusBadRequest)
					return
				}
				desc = strings.TrimSpace(raw)
			}
			if len(desc) > 500 {
				http.Error(w, `{"error":"description must be 500 characters or fewer"}`, http.StatusBadRequest)
				return
			}
			if desc == "" {
				if err := settings.Unset(db, settings.KeyDescription); err != nil {
					http.Error(w, `{"error":"failed to reset the description"}`, http.StatusInternalServerError)
					return
				}
			} else if err := settings.Set(db, settings.KeyDescription, desc); err != nil {
				http.Error(w, `{"error":"failed to save description"}`, http.StatusInternalServerError)
				return
			}
		}

		var zonePlan *zoneChange
		if req.Timezone != nil {
			tz := strings.TrimSpace(*req.Timezone)
			if tz != "" && !settings.ValidTimezone(tz) {
				writeJSONError(w, http.StatusBadRequest, settings.BadTimezoneMessage)
				return
			}

			// What the quilt reads in now, and what it would read in after.
			// Both resolved rather than compared as stored strings: clearing
			// an override that matches geographic.timezone changes nothing,
			// and asking a question with no consequences is how people learn
			// to click through the ones that have them (docs/adr/101).
			before := settings.EffectiveTimezone(db)
			after := settings.EffectiveTimezoneWith(tz)
			if before != after {
				plan, err := planInstanceZoneChange(db, before, after)
				if err != nil {
					http.Error(w, `{"error":"failed to read this quilt's calendars"}`, http.StatusInternalServerError)
					return
				}
				if plan != nil {
					mode := strings.TrimSpace(req.TimezoneEvents)
					if mode != zoneKeepClock && mode != zoneKeepInstant {
						// Do not guess, and do not guess on somebody else's
						// behalf least of all: these events belong to patches
						// whose admins are not in this room.
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusConflict)
						encodeJSON(w, map[string]interface{}{
							"error": fmt.Sprintf(
								"%d %s inherit this quilt's timezone and would read as a different time. Say whether to keep their clock times or leave them where they are.",
								plan.EventsAffected, zoneChangeSubject(plan)),
							"code":             "timezone_events_undecided",
							"from":             plan.From,
							"to":               plan.To,
							"events_affected":  plan.EventsAffected,
							"patches_affected": plan.PatchesAffected,
							"choices":          []string{zoneKeepClock, zoneKeepInstant},
						})
						return
					}
					plan.Mode = mode
					zonePlan = plan
				}
			}

			if tz == "" {
				if err := settings.Unset(db, settings.KeyTimezone); err != nil {
					http.Error(w, `{"error":"failed to clear the timezone"}`, http.StatusInternalServerError)
					return
				}
			} else if err := settings.Set(db, settings.KeyTimezone, tz); err != nil {
				http.Error(w, `{"error":"failed to save the timezone"}`, http.StatusInternalServerError)
				return
			}

			// After the setting is written, never before: of the two
			// half-states, a zone that saved with its events unmoved is one
			// somebody can still finish, and events re-anchored to a zone the
			// quilt does not keep is a calendar nobody can reason about.
			if zonePlan != nil {
				if err := applyZoneChange(db, zonePlan); err != nil {
					http.Error(w, `{"error":"the timezone was saved but its events could not all be moved"}`, http.StatusInternalServerError)
					return
				}
				auth.LogAuditEventJSON(db, adminUser.ID, "admin.instance_timezone_changed", "instance", "",
					map[string]any{
						"from":             zonePlan.From,
						"to":               zonePlan.To,
						"mode":             zonePlan.Mode,
						"events_affected":  zonePlan.EventsAffected,
						"patches_affected": zonePlan.PatchesAffected,
						"events_moved":     zonePlan.EventsMoved,
					}, clientIP(r))
			}
		}

		if len(req.IconDesign) > 0 {
			var decoded interface{}
			if err := json.Unmarshal(req.IconDesign, &decoded); err != nil {
				http.Error(w, `{"error":"invalid icon_design"}`, http.StatusBadRequest)
				return
			}
			if decoded == nil {
				if err := settings.Unset(db, settings.KeyIconDesign); err != nil {
					http.Error(w, `{"error":"failed to clear the icon"}`, http.StatusInternalServerError)
					return
				}
			} else {
				stored, err := normalizeIconDesign(decoded)
				if err != nil {
					writeJSONError(w, http.StatusBadRequest, err.Error())
					return
				}
				if err := settings.Set(db, settings.KeyIconDesign, stored); err != nil {
					http.Error(w, `{"error":"failed to save the icon"}`, http.StatusInternalServerError)
					return
				}
			}
		}

		if req.HideAmendedLinings != nil {
			v := "false"
			if *req.HideAmendedLinings {
				v = "true"
			}
			if err := settings.Set(db, settings.KeyHideAmendedLinings, v); err != nil {
				http.Error(w, `{"error":"failed to save policy"}`, http.StatusInternalServerError)
				return
			}
		}

		if req.UsageStats != nil {
			v := "false"
			if *req.UsageStats {
				v = "true"
			}
			if err := settings.Set(db, settings.KeyUsageStats, v); err != nil {
				http.Error(w, `{"error":"failed to save usage setting"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEvent(db, adminUser.ID, "admin.usage_stats_set", "instance", "", `{"enabled":`+v+`}`, clientIP(r))
		}

		if req.AIDisclosure != nil {
			if err := settings.Set(db, settings.KeyAIDisclosure, *req.AIDisclosure); err != nil {
				http.Error(w, `{"error":"failed to save the AI disclosure setting"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEventJSON(db, adminUser.ID, "admin.ai_disclosure_set", "instance", "",
				map[string]any{"mode": *req.AIDisclosure}, clientIP(r))
		}

		if req.InviteOnly != nil {
			v := "false"
			if *req.InviteOnly {
				v = "true"
			}
			if err := settings.Set(db, settings.KeyInviteOnly, v); err != nil {
				http.Error(w, `{"error":"failed to save the invitation setting"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEvent(db, adminUser.ID, "admin.invite_only_set", "instance", "", `{"enabled":`+v+`}`, clientIP(r))
		}

		if req.HomePatch != nil {
			var err error
			if homePatchID == "" {
				err = settings.Unset(db, settings.KeyHomePatch)
			} else {
				err = settings.Set(db, settings.KeyHomePatch, homePatchID)
			}
			if err != nil {
				http.Error(w, `{"error":"failed to save the home patch"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEventJSON(db, adminUser.ID, "admin.home_patch_set", "instance", "",
				map[string]any{"node_id": homePatchID}, clientIP(r))
		}

		if req.UpdateCheck != nil {
			v := "false"
			if *req.UpdateCheck {
				v = "true"
			}
			if err := settings.Set(db, settings.KeyUpdateCheck, v); err != nil {
				http.Error(w, `{"error":"failed to save the update check setting"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEvent(db, adminUser.ID, "admin.update_check_set", "instance", "", `{"enabled":`+v+`}`, clientIP(r))
			if *req.UpdateCheck {
				// Answer now, on this request: the admin turned it on to
				// find out, and the fetch gives up after ten seconds.
				CheckForUpdate(db, cfg, true)
			} else {
				forgetUpdateState(db)
			}
		}

		auth.LogAuditEvent(db, adminUser.ID, "admin.instance_settings_update", "instance", "", "{}", clientIP(r))

		_, nameOverridden := settings.Get(db, settings.KeyName)
		_, descOverridden := settings.Get(db, settings.KeyDescription)

		w.Header().Set("Content-Type", "application/json")
		resp := map[string]interface{}{
			"status":                 "ok",
			"name":                   settings.EffectiveName(db, cfg),
			"description":            settings.EffectiveDescription(db, cfg),
			"name_overridden":        nameOverridden,
			"description_overridden": descOverridden,
			"icon":                   currentIconState(db, cfg),
			"home_patch":             adminHomePatch(db),
		}
		// What was done, and to how many. The panel says it back rather than
		// leaving an admin who has just moved nine patches' calendars to
		// wonder whether it took (docs/adr/105).
		if zonePlan != nil {
			resp["timezone_change"] = zonePlan
		}
		encodeJSON(w, resp)
	}
}

// InstanceIcon handles GET /api/v1/instance/icon — the public quilt icon.
// Renders the drafted design to SVG (docs/adr/043); an instance that has
// not drafted one gets a starter block assigned from its name, so every
// quilt has an icon from first boot. Cross-quilt <img> loads need no
// CORS; the multi_quilt CORS middleware additionally covers fetch()
// consumers.
func InstanceIcon(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		svg := renderIconSVG(currentIconState(db, cfg).Design, cfg.Branding.Color)
		etag := fmt.Sprintf(`"quilt-%08x"`, crc32.ChecksumIEEE([]byte(svg)))
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		w.Header().Set("Cache-Control", "public, max-age=300")
		w.Header().Set("ETag", etag)
		if _, err := io.WriteString(w, svg); err != nil {
			log.Printf("settings: write instance icon: %v", err)
		}
	}
}

// AdminWipe handles POST /api/v1/admin/wipe — the danger zone.
// Erases every row of community data (docs/adr/014): patches, people,
// events, proposals, governance records, sessions — returning the
// deployment to first-run. The deployment itself (domain, config,
// container) survives. Requires the exact instance name as confirmation.
func AdminWipe(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		adminUser := middleware.UserFromContext(r.Context())

		var req struct {
			ConfirmName string `json:"confirm_name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		effectiveName := settings.EffectiveName(db, cfg)
		if req.ConfirmName != effectiveName {
			http.Error(w, `{"error":"confirmation name does not match the quilt name"}`, http.StatusBadRequest)
			return
		}

		// The audit log is wiped along with everything else, so the record
		// of who did this lives in the server log.
		log.Printf("DANGER: instance wipe requested by %s (id %s, ip %s) — erasing all community data",
			adminUser.Username, adminUser.ID, clientIP(r))

		if err := db.Wipe(r.Context()); err != nil {
			log.Printf("wipe failed: %v", err)
			http.Error(w, `{"error":"wipe failed, no data was deleted"}`, http.StatusInternalServerError)
			return
		}

		// Re-seed the sentinel system user (migration 015 created it and
		// migrations don't re-run): it owns unclaimed patches and the
		// bootstrap "first account becomes admin" rule already excludes it.
		if _, err := db.Exec(`INSERT OR IGNORE INTO users (id, username, display_name, role, bio, avatar_url)
			VALUES (?, '_system', 'Community', 'member', '', '')`, model.SystemUserID); err != nil {
			log.Printf("wipe: failed to re-seed system user: %v", err)
		}

		// Remove governance repos and re-initialize the instance baseline
		// so the running process matches a fresh boot. Best effort: the DB
		// wipe is already committed.
		dataDir := governance.GetDataDir()
		if dataDir != "" {
			if err := os.RemoveAll(filepath.Join(dataDir, "governance")); err != nil {
				log.Printf("wipe: failed to remove governance repos: %v", err)
			}
			if err := governance.InitInstanceRepo(dataDir); err != nil {
				log.Printf("wipe: failed to re-init instance governance repo: %v", err)
			}
		}

		log.Printf("wipe complete: instance is back to first-run — the next account created becomes the instance admin")

		w.Header().Set("Content-Type", "application/json")
		encodeJSON(w, map[string]string{"status": "ok"})
	}
}
