package model

// The help a patch sets up
// (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
// docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).

// HelpArea is a named part of the ground a patch serves. A name on a list
// its admins write, never a shape.
type HelpArea struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// HelpQuestion is one of the questions a kind of help asks a person who
// wants to volunteer.
type HelpQuestion struct {
	ID       string `json:"id"`
	Prompt   string `json:"prompt"`
	Required bool   `json:"required"`
}

// HelpCoordinator is one person's grant on one kind of help. AllAreas covers
// every area and the requests that name none; otherwise AreaIDs lists the
// areas covered, in the admins' order. DisplayName is the name the person
// goes by in that patch.
type HelpCoordinator struct {
	UserID      string   `json:"user_id"`
	Username    string   `json:"username"`
	DisplayName string   `json:"display_name"`
	AllAreas    bool     `json:"all_areas"`
	AreaIDs     []string `json:"area_ids"`
}

// HelpKind is a named thing a patch offers, with its guidelines (the two
// texts its patch writes, one for a person asking and one for a person
// volunteering), its questions and its coordinators.
type HelpKind struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Active      bool   `json:"active"`
	// VolunteersAsk is whether a person may ask to volunteer for it, the
	// door a coordinator's yes answers (decision 4 of
	// docs/adr/2026-12-16-help-that-comes-round-again-is-matched-once.md).
	VolunteersAsk bool `json:"volunteers_ask"`
	// AsksFrom is who may ask this kind for help: "nobody" (the default) or
	// "members" (docs/adr/2026-11-11-a-patch-takes-requests-for-help-and-tells-each-side-what-is-known.md,
	// decision 6).
	AsksFrom            string            `json:"asks_from"`
	GuidelinesAsk       string            `json:"guidelines_ask"`
	GuidelinesVolunteer string            `json:"guidelines_volunteer"`
	Questions           []HelpQuestion    `json:"questions"`
	Coordinators        []HelpCoordinator `json:"coordinators"`
}
