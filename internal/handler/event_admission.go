package handler

import "strings"

// Whether an event is a paid one
// (docs/adr/2026-12-09-an-event-may-say-it-is-paid.md).
//
// `events.admission` is "paid" or NULL, and NULL means nobody said. It
// never means free: there is no "free" value, by the owner's decision.
// A person states it or it stays unsaid: no parser, importer, upload or
// sync derives it from a title, a description, a link or a price. There is
// no amount and no currency. The column has no CHECK (see its migration),
// so this file is the one place the set of values is written, and every
// door that writes the column goes through it.

const badAdmissionMessage = "admission must be paid, or left out"

func validAdmission(v string) bool {
	return v == "paid"
}

// admissionAnswer reads an answer sent with a create: absent, null and ""
// are all "unsaid" and store NULL. ok is false for any other word.
func admissionAnswer(v *string) (value *string, ok bool) {
	if v == nil {
		return nil, true
	}
	s := strings.ToLower(strings.TrimSpace(*v))
	if s == "" {
		return nil, true
	}
	if !validAdmission(s) {
		return nil, false
	}
	return &s, true
}

// patchedAdmission reads an answer arriving in a partial PATCH and
// normalizes it in req, so the caller writes NULL rather than "". Absent
// leaves the stored answer alone; null or "" takes it back to unsaid,
// which is always allowed, since unsaid is an answer a person may give.
// It returns an error message, or "" when the field is absent or valid.
func patchedAdmission(req map[string]interface{}) string {
	raw, present := req["admission"]
	if !present {
		return ""
	}
	if raw == nil {
		return ""
	}
	s, isString := raw.(string)
	if !isString {
		return badAdmissionMessage
	}
	value, ok := admissionAnswer(&s)
	if !ok {
		return badAdmissionMessage
	}
	if value == nil {
		req["admission"] = nil
	} else {
		req["admission"] = *value
	}
	return ""
}
